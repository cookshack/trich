# 018 — Electron keymap parity: `C-x o` open line + `C-x d` open directory

Status: done — merged on main as `c9d96d5d1`.
Priority: p2
Area: editor keys / commands / Dir
Verified against: main `696aaac72` (2026-12-21; rechecked after `C-o`/goto-line globalkeys merge)
Touches: `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,README.md}`;
`logic-go/{core.go,editkeys.go,core_test.go,editops_test.go,*check.mjs}`;
`slice/trich_slice.c`; `scenarios/*` or contract/parity
tests if new core command is exercised.
Conflicts: host `wayland-host.c` serialize with host cards; logic-go/slice core
coordinate with 011/012 (and any active key-routing work, e.g. the globalkeys
port). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Current state

Electron oracle:
- `js/ed.mjs` adds `Cmd.add('open line', () => Backend.openLine(), mo)` and
  `Em.on('C-x o', 'open line', mo)`. `Backend.openLine` executes CodeMirror
  `splitLine` (`node_modules/@codemirror/commands`: replaces the selection with
  a line break and leaves the cursor on the line before the break; i.e. insert
  `\n` at point/selection and keep point before the inserted newline).
- `js/open.mjs`: `Cmd.add('open directory', () => openDir())`,
  `Cmd.add('dir', ...)`, with `Em.on('C-x d', 'open directory')` and
  `Em.on('C-x C-d', 'open directory')`; `openDir()` is `Prompt.dir(...)`.
- `js/bred.mjs`: `Em.on('C-x C-j', 'parent')`; `parent` opens the current
  buffer/Dir's parent Dir (native `host_service_parent_action`).
- Electron global `C-o` is `pane next or split` (`js/bred.mjs`), already the
  intended native `C-o` behavior (main/globalkeys branch adds/keeps
  `pane next or split` at `C-o`).

Native gaps/conflicts:
- No `open line` command or key exists in `logic-go/core.go`, `slice/trich_slice.c`,
  or host command registry; Enter always inserts a newline moving point after.
  `host_service_shortcut` intercepts `C-x o` and calls
  `host_service_pane_next_action` (also command table `pane next` is bound
  `C-x o`), so editable `C-x o` does not reach the core and Electron's
  `C-x o` open-line is missing.
- `host_service_shortcut` intercepts **both** `C-x d` and `C-x C-j` to
  `host_service_parent_action`, despite the command table listing `open dir`
  on `C-x d` (`host_cmd_open_dir` sends `open-dir` root directly). `C-x C-d`
  separately opens the `open-dir` prompt. Electron expects `C-x d` and
  `C-x C-d` both to open the directory prompt, and only `C-x C-j` to be parent.
  Existing M7-T5 tests/docs encode the old `C-x d` behavior and must be updated
  with the change.

## Requirements

- `open line` command + `C-x o`:
  - Implement `open line` in both Go core (`logic-go/core.go`) and C slice
    (`slice/trich_slice.c`) with identical semantics:
    - Replace the selection (or insert at point when empty) with one newline
      and leave point at the insertion offset / on the line before the break,
      matching CodeMirror `splitLine`.
    - Go through normal edit mutation/undo/modified/mark-mapping/effect/diff
      paths (`editkeys.go` helpers) so undo/redo, dirty flag, mark tracking,
      line starts, canonical `.state`/`.frame`/`.trace` output are correct;
      no-op/read-only/no-buffer errors match existing command conventions.
    - Add command dispatch (`open line` / alias `open-line` if conventional),
      key dispatch for `C-x o` in the C-x prefix switch, script/edit-op hook
      coverage, and C/Go scenario/parity tests for empty line, mid-line,
      selection replacement, end of buffer, undo/dirty/mark. Keep existing
      `C-x` bindings (`C-x t`, `C-x Tab`, undo/redo, save/open/quit) intact.
  - Host:
    - Remove the `C-x o` pane-next interception for editable views and route
      editable `C-x o` to the service/core so Go core performs `open line`
      (respect host pending prefix/prompt/list handling; don't swallow it).
    - Add `open line` to the host command registry with editable context,
      A-x execute, `C-h k` describe-key, profile bindings, and script hook.
    - Preserve `pane next` as a command (A-x/script) and keep `C-o` as
      Electron pane-next-or-split (`host_service_shortcut`/command registry,
      whichever is present when this lands; coordinate with globalkeys if not
      merged yet). For non-editable surfaces, make `C-x o` deterministic and
      documented (safe no-op/shrug or legacy pane-next only if deliberately
      decided; update old tests/README that assert `C-x o` pane next).
  - C-x d/open directory:
    - Change `host_service_shortcut` so `C-x d` and `C-x C-d` open the
      `open-dir` prompt (same path as current `C-x C-d`), while `C-x C-j`
      remains `parent`/`host_service_parent_action`. Add/rename command
      registry entry `open directory` bound `C-x d`/`C-x C-d` (or keep
      `open dir` workspace-root command separate with clear description/key;
      do not leave describe-key/command mismatch). Ensure prompt cancel/submit
      uses existing `open-dir` validation/recent/recents behavior and no
      direct service `open-dir` request occurs before prompt submit.
    - Update README M7-T5/command table notes and existing tests expecting
      `C-x d` parent/direct root; keep `C-x C-j` parent tests/combined reveal
      behavior intact.
- Tests:
  - Go/C core tests for `open line` semantics/undo/mark/dirty/contract parity.
  - Host `test-headless.sh` + `test-keys.sh`: C-x o editable sends open-line
    apply and does not focus/switch pane; A-x/describe-key/profile hook;
    C-o pane next/split still works; non-editable behavior documented/tested;
    C-x d/C-x C-d open prompt and submit/cancel; C-x C-j parent unchanged;
    existing command/Dir/options/man auto-close/precedence regressions.
  - Token non-leak/PPM/log checks green; update docs.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh` and `test-keys.sh`).
- If core/slice changed: `logic-go/test.sh` (or full Go tests +
  scenario/C-baseline parity/contract checks) passes; report exact commands.
- Report branch, commit hash, commands/results, log/PPM evidence, and any
  keymap decision/residual risk.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-018"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-018-open-line-dir-keys "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
