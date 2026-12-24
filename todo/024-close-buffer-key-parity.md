# 024 — Close buffer parity: `C-x k` / `close buffer`, dirty save prompt, remove buffer and views

Status: done — merged on main as `5ad0affaa` (Dir close `bd93363b0`; prompt/special close `0b0d6ca87`).
Priority: p1
Area: editor lifecycle / keymap / tabs
Verified against: main `696aaac72` (2026-12-21)
Touches: `logic-go/{view_ops.go,views.go,core.go,service.go,restore.go,PROTOCOL.md,*_test.go,*check.mjs}`;
`host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,test-saveas.sh,README.md}`.
Conflicts: host `wayland-host.c` serialize with 013/014/017/018/022/023;
logic-go views/view_ops/save/restore serialize with 011/019/020/021/022/023.
Card 019's save-time disk conflict and card 023's quit guard should compose
with the close prompt. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`;
preserve canonical `.state`/`.frame`/`.trace` contracts.

## Current state

Native `C-x k` is bound to `close tab` (`host_commands` in `wayland-host.c`,
`host_cmd_close_tab`). `close tab` sends a `tab` op `action:"close"`;
`logic-go/view_ops.go` only removes the tab from the active pane's `Tabs` and
history/ring (if the view is in no pane), while explicitly keeping the view and
buffer record alive "so a later focus/open reactivates it at the front". There
is no `close buffer` command and no way to discard a buffer from the service.

Electron Bred oracle (`js/bred.mjs`, `js/buf.mjs`):

- `Em.on('C-x k', 'close buffer')`; `close tab` is a separate command (tab X
  click or `data-run="close tab"`) that closes only that tab.
- `Cmd.add('close buffer', ...)` resolves the current pane/buffer (or clicked
  pane). If `p.buf.file && p.buf.modified`, `Prompt.yn('Save buffer before
  closing?', { icon: 'save', nest: 1 })`: Yes -> save that buffer (`Cmd.runMo
  ('save','ed',1,{},err => { if (err) Mess.toss(err); p.buf.remove() })`);
  No -> `p.buf.remove()`; Esc cancels. Clean or non-file buffers remove
  directly.
- `Buf.remove` removes the buffer from `shared().buffers` and the MRU `ring`,
  picks the next buffer (`BufCommon.top() || Pane.bootBuf()`, an empty buffer
  when none), calls `pane.setBuf(buf)` for every pane holding that buffer
  (`Pane.forEach`), then runs mode `onRemove`/`onRemoves` callbacks. The buffer
  disappears from `C-x b`/buffers list and no dangling view remains.

## Requirements

- Service close-buffer (`logic-go`):
  - Add an additive service request/command for closing a view/buffer (for
    example window op `close-buffer` with optional `"view"`/target, default
    active view; or a validated action routed through `tab`/`buffer`; document
    in `PROTOCOL.md`). Validate the target exists; unknown/stale targets return
    a structured error with no mutation/seq change. Invalid shape/role returns
    existing structured errors. Response includes safe closed/fallback view ids
    and focus/pane info, publishes a normal snapshot with seq bump.
  - For an editable buffer: remove the buffer from `core.Buffers` (keep other
    buffers' IDs/text/undo/point/modified intact), adjust `core.Current`
    safely, remove every view record whose `BufferID` matches from `s.vm.views`,
    and remove those view IDs from every pane's `Tabs`, `History`,
    `ActiveTab`, active/focus and the global `Ring`. This must work when the
    same buffer is shown in multiple tabs/panes or is not currently focused
    (target by view id). If a pane becomes empty, choose a deterministic valid
    fallback (next existing live view in stable order/ring, or a fresh blank
    editable view/buffer if the last buffer closes, matching Electron's boot
    buffer intent) and never leave dangling IDs in layout/state/frame. Keep
    layout tree/other panes/sessions unaffected.
  - Non-editable service views (Code/Dir/output/Man/special): do not corrupt
    state or leak resources. Prefer closing the target view(s) with existing
    kind-appropriate teardown if clean within scope (e.g. code container cleanup
    per D18, Dir/output no owned external process) or return a structured
    `unsupported_view_kind` no-op with no mutation; document exactly what is
    supported. Acceptance requires editable file/scratch buffers; Code/Dir
    safety tests required either way.
  - Scratch/unnamed editable buffers close without save prompts; file-backed
    determination uses the same rules as save/open (no prompting for
    non-editable views). Read-only views/buffers still close safely without
    trying to save dirty state (if modified read-only cannot save, host prompt
    no/discard or structured failure; define/test).
  - Restore/protocol checks: after close, `restore-save`/state snapshots contain
    no closed buffer/view references; layout/restore validation passes; old
    restore files load; canonical `.state`/`.frame`/`.trace` keys remain
    compatible (snapshot naturally reflects removed buffers/views).
- Host command/prompt (`host-wayland`):
  - Add `close buffer` command with key `C-x k`, description, HOST_CTX_SERVICE
    (or both as supported), editable/surface filters consistent with commands;
    update `close tab` entry to drop the `C-x k` key (keep command + tab X
    click + existing `command run close tab`), so `C-h k C-x k` and A-x list
    report `close buffer`. Preserve tab X click closing a tab only.
  - `close buffer` resolves active editable entry/view (use tab id/view for
    active pane). If the target buffer is file-backed and `modified`, open
    existing inline y/n confirm kind `close-buffer` with message
    `Save buffer before closing?` and bounded file name/path target; `y`/Enter
    saves that specific view/buffer via existing save path (send target view
    if supported; otherwise focus/save safely) and closes only on save success;
    `n` closes discarding; Esc/C-g cancels with no request/mutation. On save
    failure or card 019 `file_changed_on_disk`, stay open with error (or route
    through the overwrite prompt if available) and do not close. Clean or
    scratch buffer closes directly without prompt. Log prompt kind/action/choice
    and close result with safe bounded fields; PPM evidence for prompt.
  - After successful close, active/focus/tabs/buffer list reflect fallback;
    clicking/typing still works; all existing save-as/revert/quit/close-tab
    flows keep working.
  - Add tests in `test-headless.sh`/`test-keys.sh`/`test-saveas.sh`:
    clean editable `C-x k` removes buffer (not just tab; `C-x b`/buffers no
    longer lists it, another buffer becomes active); split/multi-view same
    buffer closes all; `close tab` command/tab click still only closes tab and
    keeps buffer; dirty `C-x k` prompt `y` saves+closes, `n` closes without
    saving, Esc cancels/no request, save failure stays open/dirty; scratch
    closes direct; key metadata/describe-key/A-x shows close buffer on C-x k;
    PPM/token non-leak. Update existing tests that intentionally used
    `key C-x k` to close tabs (use `command run close tab`, tab X/script
    hook, or the supported close-tab path) and document the intentional keymap
    change in README.
  - Go/check tests: close buffer single/multiple views/panes/split, target
    inactive view, empty-pane fallback, last buffer fallback, other buffers
    intact, unknown/stale target no mutation, read-only, restore/state
    validation after close, protocol checks.

## Acceptance

- `cd logic-go && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 go test ./...`
  passes; run relevant `logic-go/*check.mjs` or `test.sh` and report
  exact commands.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-keys.sh`, `test-saveas.sh`).
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  residual limitation (e.g. non-editable view kind fallback).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-024"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-024-close-buffer "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
