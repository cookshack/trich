# 006 — About buffer + describe command (`C-h a`, `C-h c`)

Status: done — merged on main as `61cfdf5e3`.
Priority: p2
Area: help / UI
Verified against: dc5e74666 (2026-12-21)
Touches: `host-wayland/{wayland-host.c,test-headless.sh,README.md}`
Conflicts: host-wayland.c; serialize on host-wayland.c. If 001/002 landed,
edit the special-view/command modules and matching `tests/*.sh`.

## Goal

Native has `C-h b` describe buffer, `C-h k` describe key, and `C-h u` man, but
no `about` buffer (`C-h a`/`C-h C-a`) and no `describe command` (`C-h c`).
Add both as native pane-local help views using the existing host special/help
patterns.

Oracle:
- `js/about.mjs:101-130` `initAbout`: `Cmd.add('about')` opens a `Buf.add('About', ...)`
  view in the current pane; `Em.on('C-h C-a', 'about')` and
  `Em.on('C-h a', 'about')`. It shows Trich name/version, runtime versions
  (Trich/Node/Electron/etc in Electron), locations (home/config/secrets/init/
  working dir/app dir/profile dir), and licence/CC0 text. Native should show
  truthful native equivalents, not fake Electron/Node values: host binary
  name/version (or build identity), protocol/adapters if available, profile
  name/options paths, work/workspace root, init file path, licence note
  referencing repo `COPYING`/NOTICE, and a short "Trich" description.
- `js/about.mjs:527-608` `initDescribeCmd`: `Cmd.add('describe command')`
  `Em.on('C-h c')`; opens an execute-style prompt (`Command to Describe`)
  listing commands; choosing one opens a `Describe Cmd` view showing
  Command/Mode/File/Line. Native equivalent: prompt/overlay picker over the
  existing `host_commands[]` registry using the A-x execute matching/order
  behavior, then a pane-local `Describe Cmd` help view showing canonical
  command name, description, key binding (native key or unbound), contexts
  (service/core/both) and applicable surfaces; include source file
  `wayland-host.c` (or new module) and a stable symbol/function name instead
  of unreliable line numbers if cheap; otherwise show Command/Keys/Description/
  Contexts only.
- Native references:
  - `HOST_SPECIAL_VIEW_*`, `HostSpecialView`, `host_special_*`,
    `host_describe_buffer_open`/`host_describe_key`,
    `host_open_describe_key`; these share pane-local special rendering/status/
    close/bury/scroll patterns (Options/Samples/Man are now normal buffers, but
    describe buffer/key remains a special view).
  - Execute overlay/prompt: `host_execute_open`, command matching/rank code
    around `host_command_matches_surface`/`host_execute_*`; command registry
    entries `host_commands[]` with name/description/key/contexts/surfaces.
  - Key handling: `C-h` is a pending prefix; add `C-h a`/`C-h C-a`/`C-h c`
    to `host_service_shortcut` and `host_apply_key_seq` (and ensure real key
    event path produces `C-h a`/`C-h c`); do not disturb `C-h b/k/u`.

## Requirements

- `about` command and `C-h a`, `C-h C-a` keys open/show a pane-local `About`
  help buffer (re-open reuses/focuses existing About view per pane or opens it
  in current pane; follow existing describe-buffer behavior). Show only
  public/non-secret native info; never display capability tokens, secrets
  file contents, provider tokens, or env values. Keep view closable/buryable
  with existing help keys; scrollable if it exceeds the pane.
- `describe command` command and `C-h c` key open a prompt/picker over all
  commands (respecting current focus/surface filtering if that is how A-x
  works; at least allow typing/selecting any registered command, Enter opens
  its Describe Cmd view, Escape/C-g cancels without changing state). Picker
  selection/typing can reuse the execute overlay or a new prompt kind; keep
  cursor editing/redaction behavior consistent with other prompts.
- Describe Cmd view renders command name, description, key(s)/alias, context,
  and surface applicability from the registry (and source file/function if
  implemented), with a back/close pattern matching describe buffer. Read-only
  outside service/core; no context mutation/seq bump on open/close/scroll.
- Include script hooks for deterministic tests if useful (`about open/status/
  close`, `describe-command open/...`), redacting arguments in logs. Keep
  canonical contracts/scenarios unchanged.
- Update README help/command docs.

## Acceptance

- Headless Weston tests cover: `C-h a` and `C-h C-a` open About, `C-h c`
  opens picker, selecting a command opens Describe Cmd with expected
  fields, Escape/C-g cancels picker with no mutation/seq bump, close/bury and
  reopen, scroll/PPM ink checks, service/Dir/Code/global contexts behave
  safely, token/secret non-leak.
- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern); canonical scenario
  parity unchanged.
- Report branch, commit hash, test commands/results, PPM/log evidence, any
  fields intentionally omitted versus Electron about/describe-command, and
  residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-006"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-006-about-describe "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
