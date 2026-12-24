# 003 — Add tab (`C-t` / `add tab`)

Status: done — merged on main as `b96e2b945`.
Priority: p1
Area: editor / layout
Verified against: dc5e74666 (2026-12-21)
Touches: `logic-go/{view_ops.go,views.go,restore.go}` (as needed),
new/updated logic-go tests, `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
Conflicts: host-wayland.c + layout; serialize on host-wayland.c; do not touch
the active C-x b switch-buffer worktree.
Note: if 001/002 have landed, put the host test in the appropriate
`host-wayland/tests/*.sh` file and edit the relevant module instead of the
monoliths.

## Goal

Electron Bred binds `C-t` to `add tab`, which opens a new tab in the current
tab area showing the current buffer. Native currently has no `add tab`
command/key; `C-x b` is being changed to Switch to Buffer, so do not reuse it.

Oracle:
- `js/bred.mjs:481-490` — `Cmd.add('add tab', ...)`: gets current pane buffer,
  `Tab.add(p.win.main)`, expands tabbar, gets the new tab's pane, `setBuf(buf)`.
- `js/bred.mjs:1452` — `Em.on('C-t', 'add tab')`.

Native references (current `main`):
- Service `tab` op in `logic-go/view_ops.go` `handleTab` supports only
  `select`, `next`, `prev`, `close`; `views.go` has `activateView`,
  `replaceActiveTab`, `splitPane`, pane/tab normalization, and MRU ring.
- Host command table in `wayland-host.c` `host_commands[]`; `host_service_tab_action`
  / `host_cmd_switch_tab` send `tab` requests; `host_apply_key_seq` routes keys;
  `format_ctrl_token`/key handling must recognize `C-t`.
- Tabs are `paneState.Tabs []string` view IDs; layout snapshot and restore
  (`restore.go`) serialize tabs by view id. Editable buffers currently have
  one service view per buffer (`byBufferID`), and splits reuse a view id.

## Requirements

- Add `add tab` command with key `C-t` (global/editable/Dir/Code applicable;
  surface filter matching Electron command scope, at least editable + Dir +
  Code/global) and include it in the A-x command UI/describe-key output.
- Add an additive service `tab` action (suggest `"add"` or equivalent) that
  creates a new tab in the active/target pane containing the current active
  view, makes it active, and publishes a normal snapshot/seq/audit. Repeated
  `C-t` must add more tabs deterministically. Empty pane/no active view should
  be a structured no-op/error without mutation/seq bump.
- Model duplicate view IDs in one pane's `Tabs` only as far as needed to
  represent duplicate tabs of the same buffer, or choose a cleaner service
  representation if you find one. Preserve shared editable buffer text/undo/
  unsaved state, Code/Dir view identity, MRU ring behavior, `next`/`prev`
  cycling, `A-1..A-9` selection, `C-x k` close-tab (closing one duplicate tab
  removes one tab and keeps the remaining one), pane split/max/close, and
  restore/round-trip. Audit `activateView`, `replaceActiveTab`, `normalizePaneActiveTab`,
  history push/removal, `paneContaining`, ring, snapshot/layout rendering,
  host tab-strip click/tab hit testing, and restore validation for assumptions
  that view IDs are unique per pane or per layout.
- Host tests must exercise `C-t` via key/script, verify a new tab appears in
  `service_layout`/tab strip PPM, buffer content/edits are shared, tabs can be
  switched/closed individually, and legacy + `--windowed-view` (if supported by
  the existing test helper) work. Keep canonical `.state/.frame/.trace`
  output unchanged for existing scenarios.
- Add a focused logic-go check (Go test or existing check script) for add/close/
  restore/duplicate-tab invariants and stale/read-only/no-active-tab errors.
- Update `README.md` keymap/command notes.

## Acceptance

- `make -C logic-go build` and the logic-go test gate pass
  (`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`,
  or the current `logic-go/test.sh` invocation).
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), with the focused new section +
  existing suite); report PPM/log evidence and exact commands.
- Existing canonical scenario/oracle parity remains unchanged.
- Report branch, commit hash, exact commands/results, any model limitation
  (e.g. duplicate tabs sharing view cursor/scroll), and residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-003"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-003-add-tab "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or logic-go + host split commits if your
  report explains the order) and report hash, tests, evidence, and risks.
