# 004 — Goto line (`A-g l` / `goto line`)

Status: done — merged on main as `696aaac72` (globalkeys: `C-o`, `A-g` goto d/e/h/l, goto line).
Priority: p1
Area: editor
Verified against: main `696aaac72` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
Conflicts: host-wayland.c; note the active lead worker extending the `A-g`
prefix (goto logic-go/home/definition/shrug). Rebase on that work and preserve its
keys; if 001/002 landed, edit the prompt/command module and matching
`tests/*.sh`.

## Goal

Electron Bred has `A-g l` / `goto line`, prompting for a 1-based line number
and moving the cursor to the start of that line (centering the viewport).
Native has no goto-line command or prompt.

Oracle:
- `js/ed.mjs:363-386` `initGotoLine`: `Prompt.ask({text:'goto line:', hist})`,
  parses `parseInt(text)`, non-number reports `Must be a number` and does not
  move; `Backend.vgotoLine(view, num)`; adds to per-command history.
- `js/wode.mjs:384-396` `vgotoLine`: 1-indexed, clamps `<1` to 1 and `>last`
  to last line, sets bep to `doc.line(num).from` (start of line), reveal 2
  (center).
- `js/ed.mjs:1852` `Em.on('A-g l', 'goto line', mo)`.

Native references (current `main`):
- Transient prompt framework: `HostPrompt` fields, `host_prompt_open`,
  `host_prompt_key`, `host_prompt_submit`, prompt kinds in
  `host_prompt_status_text`; prompt cursor editing already exists.
- Editable point/motion: `host_service_edit_point_state`, service
  `set-point`/`view-point`/`view-range`, `host_service_cursor_display_col`,
  `host_scroll_page_key`/`HostPageTarget` for centered reveal; core mode
  `slice_command`/`host_core_log_apply` and `host_apply_key_seq`
  (`A-g` prefix/pending handling in `handle_key_event` and `host_apply_key_seq`).
- `format_alt_token` handles `A-` letters; `A-g l` needs `g` as a pending
  prefix (Electron has `A-g d/e/h` too; coordinate with the active A-g work).

## Requirements

- Add `goto line` command in `host_commands[]` with key `A-g l` and
  `A-g` prefix handling that composes `A-g l` from real key events, script
  `key`, and `--send-key`; preserve `A-g d`, `A-g e`, `A-g h` and any other
  active A-g bindings.
- Add host transient prompt kind (e.g. `goto-line`) with title/status like
  `goto line:`, editable text/cursor, Enter submit, Escape/C-g cancel (no
  movement/request). Empty/non-numeric input must not move the cursor and must
  report a clear non-secret error/status; leading/trailing spaces and a
  trailing junk/negative behavior should follow Electron `parseInt` semantics
  where reasonable, or document an explicit sane rule. Clamp `<1` and `>line
  count` to valid bounds. In decimal/UTF-8/invalid lines, clamp using the
  actual line count.
- On submit, move the focused editable service view's point to the start of
  the requested line and reveal/center it (matching Electron reveal=2 as close
  as existing scroll helpers allow). Work in legacy and `--windowed-view`
  modes: do not fail when only a bounded window is cached (use `view-point`/
  `view-range` or full entry text as available). Reject/no-op on Dir, Code,
  Output, read-only, or no focus with structured log/no mutation/seq bump.
- Core standalone mode: add the equivalent command handling if the core
  already exposes viewport/line motion; otherwise log/return a clear
  unsupported/no-op and say so in the report (service mode is the owner path).
- Add script hooks if useful for deterministic tests (e.g. `goto-line open/
  submit/cancel`), keeping arguments redacted in `script_step` logs.
- Update README keyboard/command docs.

## Acceptance

- Headless Weston tests (in the current test script layout) cover:
  - `A-g l` opens prompt; typing `1`, middle line, last line moves point to
    the line-start byte offset and scrolls/centers as expected;
  - `0`, negative, and `>last` clamp (or exact Electron rule documented);
  - empty/alpha input leaves point/state/file unchanged and does not hang;
  - Escape/C-g cancel sends no set-point/no seq bump;
  - Dir/Code/read-only contexts do nothing and preserve canonical state;
  - legacy + `--windowed-view` (if that mode is exercised nearby) and token
    non-leak.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern); canonical scenario
  `.state/.frame/.trace` parity unchanged.
- Report branch, hash, commands/results, log/PPM evidence, and any deviation
  from Electron (`parseInt`, core mode).

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-004"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-004-goto-line "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
