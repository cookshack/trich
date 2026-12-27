# 189 — Restart/re-attach history pagination + pending Code scroll preservation

Status: implemented 2026-12-27 on branch `agent/trich-history-split-fix` in
worktree `trich`: owner feedback that prompts sent in a long Code session
disappeared after restart (appearing reset to an earlier place) and that
splitting a pane with the Code buffer active seemed to lose messages.
Root causes:
- HTTP opencode adapter `collectHistoryEvents` fetched `/session/<id>/message`
  with `limit=100&order=asc` and never followed `cursor.next`; opencode caps a
  page at 200, so sessions over 100 messages reattached with only the oldest
  100 messages and dropped all newer prompts/replies (the stale prompt_last
  confirmed this).
- Restored pending external views were clamped against their 2-row placeholder
  transcript, discarding the saved pane scroll before async history replay and
  pinning at the bottom instead.
Changes:
- `internal/opencodehttp`: paginate `/message` (`limit=200` + opaque
  `cursor.next`, up to 64 pages/12,800 messages, dedupe by id, stop on
  empty/repeated cursor); added `TestHTTPAdapterHistoryPagination`.
- `restore.go`: preserve bounded saved scroll for pending external views instead
  of clamping against placeholder rows.
- `views.go`: skip Code follow-bottom seeding while a restored view is pending;
  after reattach settles seed pin from the saved scroll vs real transcript.
- Added `logic-go/history_split_restore_test.go` covering Code split transcript
  preservation/follow-bottom across vertical+horizontal duplicate panes and
  pending-restore scroll preservation.
Priority: p1
Area: Go opencode history reattach / restore scroll / Code split follow
Verified against: main `9586b86` (2026-12-27)
Touches: `logic-go/{internal/opencodehttp/opencode_http.go,internal/opencodehttp/opencode_http_test.go,restore.go,views.go,history_split_restore_test.go,README.md}`; `host-wayland/README.md`.

## Verification

- `go test ./internal/opencodehttp` PASS (including new pagination test)
- `go test .` PASS (23s; includes new split/restore tests)
- `node logic-go/opencode-event-fidelity-check.mjs` PASS
- `node logic-go/opencode-http-edge-check.mjs` PASS
- Real opencode API probe: `/message?limit=200&order=asc` then
  `&cursor=<cursor.next>` returned remaining newer messages; `limit=100`
  returned only the oldest 100 while the live session had 175+ messages.
