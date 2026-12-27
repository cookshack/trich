# 023 — Safe quit/restart/close guard: unsaved buffers and busy Code agents

Status: done — merged on main as `f6125674d` (safe quit/restart guard + save-all; 51/51 logic-go, 119-safe-quit twice PASS; worker cancelled at timeout before final report; full host suite not re-run to completion). Update 2026-12-27 (todo 190): busy-agent `quit-busy` prompt removed — service quit/close detaches and restart auto-saves restore + resumes containers, so only the dirty-buffer `quit-unsaved` prompt remains.
Priority: p1
Area: lifecycle / save safety / Code cockpit
Verified against: main `696aaac72` (2026-12-21)
Touches: `logic-go/{service.go,save.go,saveas.go,views.go,opencode.go,restore.go,PROTOCOL.md,*_test.go,*check.mjs}` as needed;
`host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh,test-keys.sh,test-saveas.sh,README.md}`.
Conflicts: host `wayland-host.c` serialize with other host cards; logic-go
service/views/save serialize with 011/012/019/020/021/024. Card 019 adds a
save-time disk conflict guard; integrate with its error code/overwrite confirm
if landed. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; keep canonical
`.state`/`.frame`/`.trace` contracts unchanged (any new view/protocol data is
additive runtime metadata).

## Current state

Native quits drop edits immediately with no guard:

- Host `host_cmd_quit` -> `host_apply_command(h,"quit",NULL)` -> `host_send_apply_json`
  sends `["command","quit"]`. Service `case "quit"` and `lifecycle action=quit`
  set `s.quitRequested = true`; the service loop returns 0 and all modified
  buffers are lost.
- Raw `C-q` in `handle_key_event` sets `h->running = 0`; a bare `Escape` with
  no prompt/overlay/list active also sets `h->running = 0`; titlebar close in
  `host_window_control_at`/window-control handling sets `h->running = 0`; xdg
  `toplevel_close` sets `closed=1; running=0`. `host_cmd_restart` calls
  `host_restart_request` immediately.
- `C-x k` is currently bound to `close tab` (card 024 covers close-buffer
  parity); closing a tab keeps the buffer/view record, so a hidden dirty buffer
  is still dropped on quit. There is no `save and exit`/`save and relaunch`.
- Host prompts (`host_prompt_open`, `host_prompt_confirm_key`,
  `host_prompt_is_yesno`, `host_confirm_dialog_message`) already provide
  inline y/n confirmation with `y`/`n`/Left/Right/Tab/Enter/Esc/C-g and logs.
  Host service domain parsing (`parse_view_domain`) parses `sessions` and
  `attention`, not `files`; `buildDomain` in `logic-go/views.go` does emit all
  editable views in `domain.files` with `path`, `view`, `modified`, `editable`
  and all external views in `domain.sessions` with status. Hidden views are
  still included because `buildDomain` iterates all `s.vm.views`.

Electron Bred oracle (`js/bred.mjs`, `ext/code/code.mjs`,
`ext/code/util.mjs`):

- `quitOrRestart(quit)` first calls `Ext.get('code').busyAgents()` ->
  `Buf.filter(b => b.mode?.key == 'code' && Util.isAgentBusy(b))` mapped to
  `[b.name, sessionTitle || agent]`. `Util.isAgentBusy` checks
  `state.busy || state.promptSent || state.turnActive` or any active subagent.
  If any are busy: `Prompt.yn('Agent is busy. Quit anyway?'` or
  `N agents are busy. Quit anyway?`, under list) -- No aborts; Yes continues.
- Then `mods = Buf.filter(b => b.file && b.modified)` mapped to
  `[name, path]`. If none: exit/relaunch. Otherwise
  `Prompt.yn('Save these files before quitting?'/restarting, under list)`:
  Yes -> `save and exit`/`save and relaunch` (`saveAndX` saves every modified
  file buffer, reports `N/M saves failed: ...` and does NOT exit if any save
  failed); No -> exit/relaunch anyway.
- `quitting`/`restarting` wording; `C-x C-c` and `C-x C-z` bound to `quit`.

## Requirements

- Service support (`logic-go`):
  - No change to direct service protocol `quit` / `lifecycle quit` semantics
    (socket/stdio clients and existing tests expect immediate shutdown). The
    guard is a host-level user action; service keeps responding to direct test
    quits.
  - Ensure the snapshot/domain reliably tells the host about every dirty
    file-backed editable buffer and every busy Code session, including hidden
    or buried buffers (not only active pane tabs), multiple views of the same
    buffer counted once, and subagent lanes. Extend host domain parsing for
    `domain.files` (bounded, safe names/paths, additive log fields) or add a
    small additive snapshot/lifecycle summary field if cleaner; do not expose
    buffer contents/secrets. `buildDomain` sessions already have status; treat
    `busy`/`running`/`retry` (and `prompt.active` if exposed) as busy
    consistently with `extSetBusy`/`extSetIdle` and Electron `isAgentBusy`.
  - Add a bounded service operation for saving all modified file-backed
    editable buffers (for example `save-all`, additive to `PROTOCOL.md`) used
    after the user chooses Save: iterate all dirty file buffers (including
    hidden tabs/tabs closed via close-tab), save each through the normal
    `save.go` confinement/atomic/fsync path with safe target resolution, update
    modified flags/baselines/state, and return structured results: counts,
    saved view/buffer names, failed names + safe short error/code (bounded; no
    text/secrets). Attempt all or stop deterministically and report every
    failure; failed saves must leave the buffer dirty and not report success.
    Handle zero-dirty as a no-op, no-buffer/read-only safely, and seq/state
    updates coherently. If card 019's `file_changed_on_disk` guard exists,
    surface its structured conflict for a file instead of silently overwriting
    (host may prompt overwrite per file or report failure; document behavior).
  - Keep restore/reattach old files compatible; no persisted quit state.
- Host quit guard (`trich-host`):
  - Route all user-initiated quit/restart paths through one confirmation flow:
    command `quit` (`C-x C-c`, and `C-x C-z` if added as Electron alias),
    command `restart`, titlebar/window-control close and restart, raw `C-q`,
    bare Escape quit behavior, and compositor/xdg `toplevel_close`. Do not set
    `running=0` until confirmation completes; clean states with no busy agents
    and no dirty file buffers must exit/restart immediately (preserving
    existing clean tests and `--send-quit` client test behavior). Direct
    service lifecycle quit remains untouched.
  - Prompt order matches Electron: busy Code agents first
    (`Agent is busy. Quit anyway?` / `N agents are busy. Quit anyway?`, with a
    bounded list of buffer names/session titles/agent labels), then dirty files
    (`Save these files before quitting?` / `...restarting?`, with a bounded
    list of names/paths). Reuse the existing inline yes/no dialog or extend it
    with a bounded list area; no overlap with active prompts/overlays and no
    numeric/telemetry clutter. Show clean, readable names/titles; escape control
    chars; truncate long lists with a `+N more` marker; never print file
    contents/secrets/tokens.
  - Semantics: busy prompt `n`/Esc/C-g cancels whole quit with no mutation;
    `y` proceeds to dirty check. Dirty prompt with `n` proceeds to quit/restart
    without saving (explicit discard confirmed); `y` runs save-all, and only
    when all saves succeed does host send/set quit/restart. On any save failure
    stay running (no close, no quit/restart) and report e.g.
    `N/M saves failed: name` via echo/yell/status bounded; keep dirty buffers
    intact. Cancel at any stage clears pending quit/restart state, returns to
    the editor, and a later `C-x C-c` starts the sequence fresh. Prompt
    logs `info host_prompt_dialog_*`/`host_quit_*` with kind/action/choice and
    state; existing y/n prompt tests stay green.
  - Dirty definition: modified editable file-backed buffer (core `Modified`
    true and a file target/name); do not prompt for non-file scratch buffers or
    non-editable views unless their own mode asks. Multiple views of one dirty
    buffer list/save once. Buffers hidden after closing a tab still count.
  - Restart path: after confirmation, call existing restart request logic
    (`host_restart_request`) with the same wording (`restarting`). If restart
    requests already trigger through a distinct path, guard that too.
  - Window close/toplevel close must remain in the Wayland loop while the
    prompt is active; second close requests must not bypass the prompt. Raw
    `C-q`/Escape when the guard prompt is open must follow prompt key semantics,
    not quit directly. Handle service unavailable/disconnected by exiting
    without hanging.
  - Optional if small: add `save and exit`/`save and relaunch` command registry
    entries mapping to the same save-all+quit/restart flow (Electron oracle);
    not required for acceptance.
- Tests:
  - Go unit/check tests: domain lists hidden dirty editable buffers and busy
    sessions/subagents; save-all saves multiple dirty buffers including a
    hidden/buried one, leaves clean buffers untouched, handles zero dirty,
    reports failure without marking failed buffer clean, respects workspace
    confinement/symlink/read-only and protocol seq; old/new restore
    compatibility; existing save tests green.
  - Host `test-headless.sh`/`test-keys.sh`/`test-saveas.sh`: clean quit exits
    immediately; dirty buffer `C-x C-c` opens `quit-unsaved` prompt, `n`
    cancels/does not save/does not exit, Esc cancels/state cleared, `y` saves
    all (including a second hidden/background dirty file) then exits with files
    containing edits; save failure keeps process running/echoes failure/does
    not exit; busy Code fixture session triggers busy prompt before unsaved
    prompt (`n` cancels, `y` proceeds); both prompts sequence; restart
    (`command restart` or control) prompts and logs restart; window-control
    close/toplevel close/raw `C-q`/Escape guard works or clean exits; prompt
    PPM/status/log evidence; token/secrets non-leak; existing `--send-quit`
    test still passes.
  - Update `PROTOCOL.md`/README for domain file parsing/additive save-all and
    quit prompt semantics.

## Acceptance

- `cd logic-go && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 go test ./...`
  passes; run relevant `logic-go/*check.mjs` or `test.sh` and report
  exact commands.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-keys.sh`, `test-saveas.sh`).
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  residual limitation (e.g. session busy status approximated from snapshot).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-023"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-023-safe-quit "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
