# M6-T15 — Host Code row cursor/selection rendering, keys, and per-row action activation

Status: done
Owner: agent

## Goal

Expose M6-T4 service row selection/activation in the Wayland cockpit: parse
external cursor/selection and row kind/actions/cells, navigate/select rows,
render highlight/status, activate a row's action (diff row exact line), and
cover headlessly. Host stays a pure service client.

## Dependency

M6-T4 (`code-row` op + external row cursor/selection) is merged on main.

## File ownership

Edit only `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh}` + optional new fixture/script + append Evidence to this card. Do not edit logic-go/m4/m5/LEDGER/STATUS/DECISIONS/PROTOCOL/READMEs; lead integrates. (Serialize after M6-T14 host changes; lead ensures M6-T14 merged first.)

## Requirements

- `service-client` parses external view `cursor`/`selection` (`kind:"row"`,
  `row`, `row_id`, `items`) and row `kind`/`cells`/`actions`/`row_id` as needed;
  safe escaping/freeing; preserve existing M4/M5/M6 log lines/fields/order and
  append additive fields/log lines.
- Focused Code keys: add unused keys for row previous/next/select (e.g. `[`/`]`
  or documented choice) issuing `code-row` move/select with current base_seq/
  window audit; `Enter` activates the selected row via `code-row` activate
  when a row is selected/available (opening diff row at exact line/col), else
  keep existing surface `open-file`/action fallback; preserve j/k scroll and
  y/a/n/Esc permission/question keys. Log actionable requests/responses.
- Render/status: highlight selected external row/status shows row/row_id/
  action label; PPM ink/changed-frame evidence; script commands
  `code-row <move|select|activate> ...` deterministic for tests; keep existing
  `code-open`/script commands unchanged.
- Extend test-headless.sh: headless Weston M6 section for row move/select,
  diff-row activate exact line open/edit/save, permission/question/tool-error
  row activate focus/fallback, live update selection preservation/clamp,
  PPM/token checks; existing sections all PASS.

## Acceptance

`make -C host-wayland check` ALL PASS; `./m5/workflow-host.sh`
PASS. Report branch/commit hash, commands/results, keys/script syntax, limitations.

## Evidence

- Branch `agent/trich-m6t15`; implementation commit `499823b46` (M6-T15).
- Files changed: `host-wayland/service-client.h` /
  `service-client.c` (external view `rows` `row/id/kind/text/cells[{text,kind,
  x,cols}]/actions[{op,label,open-file path/line/col,focus session}]`,
  `cursor`/`selection` `kind/row/row_id/items`, deep free, additive
  `service_response_row` log after existing `service_response` while keeping
  existing log lines/fields/order); `host-wayland/wayland-host.c`
  (selected external row highlight, status adds `row=N row_id=... action="..."`
  for external-stream, additive `service_row_cursor`/`service_row` logs after
  existing external logs, focused-Code row keys and script `code-row`,
  `Enter` activates selected row via `code-row activate` when the selected row
  has an action else keeps surface `open-file` fallback; existing `code-open`
  and other script commands unchanged); `host-wayland/test-headless.sh`
  (new section 10 M6R); `host-wayland/m6-row.events.jsonl` (host
  fixture: multi-hunk diff rows exact new-file line 25, three permissions, two
  questions, subagent tool-error focus row).
- Focused-Code keys:
  - `[` previous row (`code-row` `action:"move",delta:-1`), `]` next row
    (`action:"move",delta:1`), `Space` select current row (`action:"select"`
    `row_id` when available else `index`), `Enter` activate selected row via
    `code-row` `action:"activate"` when the row has an action (diff opens exact
    `path/line/col`, permission/question/tool-error focus fallback); when no
    row action is available keeps existing surface `open-file`/action fallback
    (preserves M5 `Enter` on a user row). `j`/`k` scroll and `y`/`a`/`n`/
    `q`/`Escape` permission/question keys unchanged.
- Script syntax (deterministic, focused Code view unless script `focus` changes
  it): `code-row move <delta>` (`delta` signed, or `move delta <n>`),
  `code-row move index <n>`, `code-row select <index>|<row_id>` (also
  `select index <n>` / `select row_id <id>`), `code-row activate
  [<index>|<row_id>]`; all send `code-row` through the window request path
  (`source/actor:"window"`, current `base_seq`). Existing `code-open` unchanged.
- Verification in worktree (`export PATH=/home/matt/tools/m2/go/bin:$PATH`):
  - `make -C host-wayland check` -> `test: ALL PASS` twice
    consecutively (legacy, scenarios, M3/M5/M6/M6Q, new M6R A/B/live all PASS;
    M6R A PPM ink steps 01/02/08/09/10/11 = 40674/42079/42361/19044/19044/
    19044; B = 41024/32773/36514/36514; live = 37441/36003/35247/34736; changed
    frames pass for row move/select highlight, diff activate/edit, permission/
    question prompt, live preserve/clamp).
  - `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
    headless Weston workflow phases` (one earlier run hit the pre-existing
    dir-watch/base_seq `text` conflict in phase3; rerun PASS).
  - `make -C logic-go test` -> all 28 stages PASS (M6-T4 code-row,
    M6-T10 edge fixture, etc unchanged).
- M6R coverage: row move/select via `]`/`[`/`Space` and script `code-row`,
  diff-row activate exact line 25/col 1 then edit/save line 25 bytes, permission/
  question/tool-error row activate focus/fallback without adapter action,
  `j`/`k`/`y`/`a`/`n`/`q`/`Escape` preserved, external agent updates preserve
  selection by `row_id` when a preceding row is removed and clamp
  deterministically when the selected row is removed, PPM/changed-frame and
  token non-leak checks.
- Limitations: host remains a pure service client (no service/protocol changes);
  headless Weston still has no `wl_seat`, so script/key semantic handlers are
  exercised (same handlers as real keyboard tokens, with `[`/`]`/`Space`
  reachable via printable text -> focused-Code key path); `service_row` logs
  selected row only (other rows parse but are not individually logged); live
  update test uses agent socket `code-question` cancels as external updates
  (`audit_source=agent`) rather than an HTTP/SSE mock.
