# M5-T3 — Interactive host cockpit UX, actions, and navigation

Status: done
Owner: agent

## Goal

Make the real Wayland window a usable agent-cockpit + editor client for the M5
surfaces (not script-only): interactive keys/pointer/transient prompt for
Code/Dir actions, attention/diff/dir/watch rendering and status, Dir/editor
navigation, and headless Weston acceptance. Host is a pure client of the
context service (D17); the transient prompt is window UI only and never owns
context state.

## File ownership (disjoint worker scope)

Edit only:
- `host-wayland/wayland-host.c`
- `host-wayland/service-client.c`, `host-wayland/service-client.h`
- `host-wayland/test-headless.sh` (add M5 headless Weston section)
- optional new fixture/script files under `host-wayland/`

Do not edit `logic-go/`, `m4/`, `m5/`, or ledger/status/decisions files.

## Inputs already on main when you start

M5-T1 (`dir` watcher/ops/marks/reveal, `--dir-watch-interval`) and M5-T2
(`attention` op, attention domain items, diff line actions/stats, `open-file`
`create:true`) are merged. Use the existing M4 fixture
`m4/fixtures/combined-opencode.events.jsonl` or create a small host fixture.
Existing `make -C host-wayland check` and `m4/combined-host.sh` must keep
passing (existing log lines/fields preserved).

## Deliverables / interface

### Parsing/logging/rendering
- `service-client` parses additive fields: Dir `listing.revision`,
  `invalidation.{mode,revision}`, `marks`, `selection`; external
  `pending_question` id/title; `domain.attention` entries (`kind/id/session/
  view/action/message/title/row_id`) and `domain.sessions`; `open-file` action
  line already parsed; rows/actions only if needed for pointer actions.
- Keep existing `info service_layout`, `info service_listing`,
  `info service_external`, `info service_action`, `info service_surface` lines
  and field order/substrings intact (M4 greps depend on them); append new
  fields at the end (e.g. `attention=N`, `question=...`, listing
  `revision=... invalidation=... marks=...`) and add
  `info service_domain attention=N ...`.
- Status line shows attention/pending permission/question for Code views, Dir
  path/entries/cursor/revision/marks, host prompt when active. Highlight the
  selected Dir row and focused pane; keep PPM ink/visibility checks valid.

### Host transient prompt (window UI only)
- Host `prompt_active`/kind/target/session/text; typing/Backspace edit it,
  Enter submits the matching service request, Escape cancels; render/log
  `info host_prompt ...`. Kinds: `open-file` (`open-file` with `create:true`),
  `code-prompt`, `code-steer`, `dir-create`, `dir-mkdir`, `dir-rename`,
  `dir-copy`, `dir-delete-confirm` (y/Enter confirms; n/Esc cancels).
- Text input routes to the prompt while active; otherwise existing service
  apply text path.

### Service-mode keys (native cockpit; keep core/Electron editor bindings)
- Global `C-x` prefix (when service view focused; avoid core-bound combos):
  `C-x g` attention next, `C-x h` attention prev, `C-x d` open/reveal Dir for
  current editable file's directory (or `.`), `C-x 2` split vertical, `C-x 3`
  split horizontal, `C-x o` focus next pane, `C-x b` next tab, `C-x [` / `C-x ]`
  history back/forward, `C-x p` prompt code-prompt for focused/selected Code
  session, `C-x v` prompt code-steer, `C-x i` code-interrupt, and `C-x C-f`
  opens the host `open-file` prompt when focused view is not editable (editable
  views keep the existing core open-prompt apply path).
- Focused Dir: `j`/Down `dir move 1`, `k`/Up `dir move -1`, `Enter` `dir open`,
  `Backspace`/`h` `dir up`, `r` `dir refresh`, `Space` `dir mark`, `u`
  `dir clear-marks`, `c` prompt create, `m` prompt mkdir, `R` prompt rename
  (target = selected entry, prompt text = new name), `C` prompt copy, `x`/Delete
  delete-confirm prompt.
- Focused external Code: `j`/Down and `k`/Up scroll by 1, `Enter` open file
  from the view's open-file action when present, `y`/`a`/`n` answer pending
  permission `once`/`always`/`reject`, `Esc` cancels a pending question before
  falling back to existing exit behavior. Existing editable-view key behavior
  (core key/token apply) must stay unchanged.
- Pointer: clicking a Dir row selects that row (`dir select`), pane/tab clicks
  stay; clicking a pane focuses it as today. Log actionable requests.

### Script commands (for deterministic headless tests)
- `attention <next|prev|list|focus> [index|id|kind]`
- `dir mkdir <name>`, `dir create <name> [content...]`, `dir rename <from> <to>`,
  `dir delete <path> [recursive]`, `dir copy <from> <to> [recursive]`,
  `dir mark [path]`, `dir clear-marks`, `dir reveal <path>`
- `open-file-new <path> [line col open_in orientation]` (`create:true`)
- `code-answer <session> <once|always|reject>` (answer pending permission),
  `code-cancel-question <session>`
- Existing `code-open`, `code-question`, `dir`, etc. unchanged.
- Keep `script_step` logging; rejected service ops must still be visible.

### Acceptance / evidence
- Extend `host-wayland/test-headless.sh` with M5 section (headless Weston):
  attention next/prev focuses Code/subagent views; diff row/open-file jump and
  Code quick permission/question actions; host prompt open-file create/edit/
  save via `key`/`text`; Dir `dir create/mkdir/rename/copy/delete`, marks,
  reveal, live watcher refresh (`--dir-watch-interval 50`, external file
  created/deleted, no explicit refresh), Dir keys (`key j/k/Enter/...`), and
  PPM ink/changed-frame evidence; existing phases still pass.
- Run `make -C host-wayland check`, `./m4/combined-host.sh`,
  and report commit hash, commands/evidence, and limitations/real-display
  pending items.

## Evidence (2026-12-20)

Done: `host-wayland/wayland-host.c`, `service-client.{c,h}`,
`test-headless.sh`, `m5-cockpit.events.jsonl`. `make -C host-wayland
check` ALL PASS incl M5 attention/diff/quick actions/host prompts/keymap, Dir
file ops/marks/reveal, Dir keys/prompts, live watcher PPM evidence.
`m5/workflow-host.sh` PASS all 3 phases. Merged `7414d9f5a`..`7485f86c8`.
