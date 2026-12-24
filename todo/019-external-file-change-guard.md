# 019 — External file-change detection, modified-on-disk indicator, and save conflict guard

Status: done — merged on main as `8112caa58`.
Priority: p1
Area: editor files / service watcher / host status
Verified against: main `696aaac72` (2026-12-21)
Touches: `logic-go/{service.go,views.go,save.go,saveas.go,restore.go,main.go,PROTOCOL.md,*_test.go,*check.mjs}`;
`host-wayland/{service-client.c,service-client.h,wayland-host.c,test-headless.sh,test-keys.sh,test-saveas.sh,README.md}`;
`bin/{trich*,trich-check.sh}` if a watcher interval/service option must be forwarded.
Conflicts: `logic-go` service/views/save serialize with 011/012/020/021;
`host-wayland` serialize with all host cards and active UI work. Keep
`.state`/`.frame`/`.trace` canonical contracts unchanged (new state is runtime
view metadata); don't edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Dir listings have a bounded live filesystem watcher (`logic-go/dir_watch.go`,
`scanDirWatcher` ticker, baseline signatures), but open editable file buffers
are never watched. The service tracks buffer text/point/mark/modified only;
`Buffer.Name` is the workspace-relative path, and `save.go` resolves/writes the
target atomically (with symlink/confine checks) but never compares the current
disk file against what the buffer last loaded/saved. A stale editable buffer
can therefore silently overwrite changes written by an agent or another process.

Electron Bred oracle:
- `js/wode-view.mjs` records `buf.stat` when opening a file; `js/wode-watch.mjs`
  watches each path via main `file.watch` (`js/main-file.mjs`), reference-counts
  watchers per path across buffers, unwatches the last user, ignores a change
  whose `stat.mtimeMs` equals the buffer's own stat, and otherwise sets
  `buf.modifiedOnDisk = 1` (every buffer sharing that path).
- `js/buf.mjs` shows a `Buffer modified on disk` banner with `Revert` /
  `Overwrite` buttons when `modifiedOnDisk` is set.
- `js/ed.mjs` `cmdSave` stats the file before saving; if the buffer stat is
  older than the disk stat it asks `File has changed on disk. Overwrite?` and
  only writes on yes; missing disk file is treated as new file. Dirty `revert`
  asks `Buffer is modified. Discard changes?` first; clean revert reloads.

Native already has `revert buffer` (`C-c A-r`) with a dirty prompt
(`revert-buffer` y/n kind in host) and save/save-as commands; it just lacks
detection and the save-time conflict check.

## Requirements

- Service watcher + state (`logic-go`):
  - Track a per-editable-buffer file baseline on open/save/save-as/revert
    (at least path, exists, mtime, size; content hash optional) using the same
    workspace confinement rules as save/open. Do not persist baselines or
    `modified_on_disk` into canonical `.state`/`.frame`/`.trace`; it is runtime
    view/status metadata (restore should re-stat/recompute safely).
  - Add a bounded background poll scan for open editable buffers (reuse the
    existing service ticker/worker architecture; e.g. `file_watch.go` or extend
    `dir_watch.go` without touching Dir semantics). Stat each unique path at
    most once per tick; default interval modest (e.g. 500–1000 ms), configurable
    via a service option such as `--file-watch-interval MS` with `0` disabling
    (useful for deterministic tests/benchmarks), and forward the option through
    `trich` if it exposes service passthrough options. No recursive scans,
    no work when no editable file buffers are open; no log spam on every tick.
  - Detect external change when stat differs from the baseline (mtime/size) and
    the change is not our own save (update baseline immediately after a
    successful save/save-as/revert so same-process writes do not flag). Mark
    affected buffers/views with an additive view field (for example
    `modified_on_disk: true` on editable `view` entries/surface metadata and
    `domain.files` if appropriate), publish a normal state/view update, and log
    a bounded safe event (buffer name/path already logged by existing surfaces;
    no file contents/secrets/tokens). Clear the flag when baseline is updated by
    successful save (including overwrite), save-as, revert, or file returns to
    baseline? (explicitly define and document). Handle deleted files and
    recreated files without crashing; multiple buffers/views for the same path
    all get flagged (or share baseline per path).
  - Save conflict guard: on `save` (apply/save op), compare current disk state
    to the buffer's baseline before writing. If disk changed externally since
    baseline (and the caller did not opt into overwrite), reject without
    writing/touching the file, returning a structured error/code (for example
    `file_changed_on_disk` with safe metadata) and no buffer mutation/seq
    corruption. Add an additive opt-in field/path (for example
    `"overwrite":true` on save request/command or a retry op) so the host can
    confirm and retry. Missing target/recreated target follows Electron/documented
    policy (recreate safely or require confirm; tests pin it). Keep existing
    default save behavior/tests unchanged when disk has not changed; keep
    symlink/confine/atomic-write/fsync guarantees intact.
  - `revert-buffer`: keep existing dirty confirmation flow; on success reload
    external bytes, update baseline, clear `modified_on_disk`, preserve
    confinement/C-bound checks; file missing/deleted inode error structured.
  - Restore/reattach compatibility: old restore files without fields load;
    flags are not stale forever (re-stat after load); modified buffer text
    restore remains safe; no secrets in restore/logs.
- Host UI (`host-wayland`):
  - Parse additive `modified_on_disk` in `service-client.h/.c`; log it
    additively in `service_surface`/`service_view`/status without breaking
    existing log parsers.
  - Show a clear, low-noise indicator when the focused editable buffer is
    modified on disk (for example status/modeline `[disk]`/`modified on disk`
    and/or a small non-modal banner in the pane, avoiding overlap with inline
    y/n prompts and active UI-clutter work). Keep text/PPM/token non-leak
    checks.
  - Save flow: when `C-x C-s`/`save` returns `file_changed_on_disk`, open the
    existing y/n inline confirmation prompt with message `File has changed on
    disk. Overwrite?`; `y`/Enter retries save with overwrite enabled, then
    clears the indicator on success; `n`/Esc/C-g cancels with no write and no
    flag loss. Add script/test support for the two-step save prompt. Save-as
    overwrite confirmation behavior stays intact.
  - `revert buffer`/`C-c A-r` works from the indicator state, asks dirty
    confirmation when modified, and clears the indicator after reload. A clean
    buffer with external changes must not silently discard edits on save.
  - Optional if simple: clicking the indicator/banner can run revert or save
    (coordinate with 017 if pointer overlay work lands); do not require new
    mouse handling for acceptance.
- Tests:
  - Go unit tests with temp workspace + deterministic scan/tick hook (avoid
    timing flakes where possible): clean external change flags view;
    dirty external change flags view; same-process save/save-as/revert does not
    flag; second external change after save re-flags; deleted/recreated file;
    multiple buffers same path; save rejects stale buffer without overwrite and
    leaves external bytes intact; save with overwrite succeeds/clears flag;
    revert reloads/clears; disabled interval/0 no scans; bounded/open-buffer
    scope; restore old/new compatibility; symlink/confine errors unchanged;
    view/log/contract checks green.
  - Host headless/fixture tests: parse/render/status indicator; C-x C-s conflict
    opens y/n prompt, n cancels/no request retry, y sends overwrite save and
    updates state; dirty revert prompt path; PPM/status evidence; log parsers
    and existing saveas/save/edit tests green.
  - Update `PROTOCOL.md`/README for additive fields, option and save-conflict
    semantics.

## Acceptance

- `cd logic-go && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 go test ./...`
  passes; run `logic-go/test.sh` (or the relevant save/restore/
  protocol checks if a full run is too long) and report exact commands.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-saveas.sh`, `test-keys.sh`).
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  real-editor/real-filesystem limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-019"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-019-file-watch "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
