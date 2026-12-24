# M5-T2 — Code/subagent attention + diff UX and actions

Status: done
Owner: agent

## Goal

Grow the native agent cockpit surface from M4's basic Code/subagent views into a
usable attention/diff/action model: deterministic attention queue + navigation,
richer tool-error/diff rows and open-file actions, diff stats/hunk lines, and
new-file open for editing from Code/Dir. Code truth is opencode API/DB/events
(D18/D19); native UX is free to improve. Keep existing M4 behavior/fixtures
working.

## File ownership (disjoint worker scope)

Edit only:
- `logic-go/attention.go` (replace the foundation stub)
- `logic-go/opencode.go`
- `logic-go/view_ops.go`
- `logic-go/views.go`
- `logic-go/restore.go` (only if needed; keep restore additive/compatible)
- new `logic-go/code-ux-check.mjs`

Do not edit `logic-go/dir.go`, `service.go`, `socket.go`, `main.go`,
`host-wayland/`, `m4/`, `m5/`, `logic-go/test.sh`, or ledger/status/decisions
files; the lead integrates those. The foundation already registers the
`attention` op (edit role, `handleAttentionOp` in `attention.go`) and adds
`"attention"` to hello capabilities.

## Protocol / interface contract

### Attention model (`views.go` + `attention.go`)
- `domain.attention` entries are deterministic across all external views in
  creation order; per view order: permissions (in order) -> questions (in
  order) -> tool-error parts (part `status=="error"` or non-empty `error`, in
  part order) -> reattach error (`kind:"error"`). Include additive fields:
  `title` (view/session title), `row_id` (`permission:<id>`,
  `question:<id>`, `part:<id>`, `reattach-error`). Keep existing
  `kind/id/session/view/action/message` fields. Tool errors use
  `kind:"tool-error"`, `id:"tool:<partID>"`, `action:"open-file"` when the part
  has a path else `"focus"`, message from error/output, title from part/tool.
- `attention` op (edit role, precondition `base_seq`; no mutation on error):
  fields `action` (`next` default | `prev` | `focus` | `list`), optional `index`
  (non-negative int), `id`, `kind`.
  - `list`: non-mutating response with `attention` array and `total` (no seq
    bump), read-only clients can use `view` anyway.
  - `next`/`prev`: cycle deterministically through current attention list
    (wrap; start next=0/prev=last); focus owning view in its pane (activate
    tab/active pane/focus, push history same as focus op); seq++ + publish;
    response `ok`, `view`, `index`, `total`, `attention` item, `focus`,
    `view_id`.
  - `focus`: select by `index` (default 0), or `id` exact match, or `kind`
    first match; same focus/seq/publish/response.
  - Empty list for next/prev/focus returns structured error `no_attention`, no
    seq change. `list` with empty list is `ok:true`, `attention:[]`, `total:0`.
  - Track cursor in `viewManager` (non-persisted); clamp/recompute if list
    changes. Do not require restore schema changes; derived on reattach.

### Diff UX
- `externalDiffLine` gains additive `line` (new-file line) when parseable:
  parse `@@ -a,b +c,d @@` hunk headers; context increments line, add records
  then increments, del records current new line (do not increment). Lines
  before any hunk have line 0/omitted.
- Per-diff-row actions include `open-file` with `path` and the row's computed
  `line` (fallback part line or 1); tool row actions use part path/line. Surface
  `open-file` action remains (prefer the part with path; p.Line derived from
  input line else first diff hunk new line else 1).
- Tool part gains additive `additions`, `deletions`, `hunks` counts (omitempty
  if 0) computed from diff lines; tool row text keeps existing
  `Tool <name> [<status>]` prefix and may append a compact `(+N -M)` summary.
- Add error row/actions for tool-error parts (existing error output row stays);
  permission/question rows keep their action arrays/hit regions. External
  surface actions include pending permission/question actions and open-file.

### `open-file create` (editing from Code/Dir)
- `open-file` accepts optional `create:true` bool. Default behavior unchanged.
  With `create:true`: normalize workspace-relative path (same confinement),
  create the file with `O_EXCL` 0644 if missing (parent must exist; invalid/
  escape/dir path rejected with no write), then open/edit as usual; response
  includes `created:true|false`; stale `base_seq`/invalid args create nothing;
  sequential `seq++` exactly once on success. Existing missing-file error when
  `create` false/omitted stays compatible.

### Acceptance / evidence
- New `logic-go/code-ux-check.mjs` covering fixture + mock opencode v2 HTTP/SSE:
  attention list order (permission/question/tool-error/reattach error), next/
  prev wrap, focus index/id/kind, no_attention, read-only denial, stale
  base_seq no-op, error entries on subagent too; multi-hunk diff line mapping/
  row actions/diff stats/multi-line surface open action; tool error attention;
  `open-file create` new file edit/save + existing file + conflict no-write +
  escape rejection; canonical `.state`/`.frame` unchanged by Code ops; `view`
  JSON additive/backward-compatible (M4 fixture/mock tests still pass).
- Run `node logic-go/code-ux-check.mjs logic-go/.build/trich-service`,
  `make -C logic-go test`, and report commit hash, evidence, and
  limitations (real provider tool error/diff still fixture/mock blocked).

## Evidence (2026-12-20)

Done: `attention.go`/`opencode.go`/`view_ops.go`/`views.go` +
`code-ux-check.mjs` (5 sections PASS). `logic-go test` 16 stages PASS;
`m4/check.mjs --with-real` PASS. Integration fix `0f5e0cc07`: surface open-file
prefers last non-error path-bearing tool part; `open-file create` rejects
symlink-parent escapes (regression in `code-ux-check.mjs`). Merged `36584ae05`.
