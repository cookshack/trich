# 102 — Remove fixed 32-buffer cap from native service (dynamic buffer storage, restore/save-all support)

Status: done 2026-12-24 — merged `759f9d19c` (removed Go service `SLICE_MAX_BUFFERS=32`/createBuffer too-many-open-buffers cap; dynamic open 33/128+ via open/open-file current/split/create/Dir/agent/script, focus/switch/bury/close/reopen, apply/edit/point/line state; dynamic scenario `.state` all buffers + expectation cap 128->unbounded; restore validates dynamic buffers with separate `restoreMaxBuffers=4096` clear error before mutation preserving schema/duplicate/no-secret/atomic 0600/bounds; save-all attempts all dirty buffers, detail arrays independently capped `saveAllMaxResultItems=1024` with explicit `truncated:true` while total/saved/failed complete (omitted false <=32); PROTOCOL/README docs + legacy C baseline note; `dynamic_buffers_test.go` 33/128/dirty conflict/retry/1025/64-restore/4097 rejection/watcher-symbol coverage; lead gates: logic-go 60/60 PASS 32.1s + `go test . ./cmd/... ./internal/...` PASS (plain `./...` trips pre-existing C fixture package dirs under logic-go/fixtures/symbols/gvmd-gvm-libs; not a 102 regression), host check 86/86 PASS jobs4 80.7s unit 101/0; residual legacy C slice untouched <=32 canonical baseline, restore 4096/views 512/16MiB bounds, saveall arrays 1024 explicit truncated, symbol overlay snapshot 256-buffer bound)
opening more than 32 editable buffers; the cap is an inherited legacy C-slice
array limit, not a Go/native requirement.
Priority: p1
Area: logic-go buffer store / limits / restore / save-all / legacy parity
Verified against: main `782c9d443` (2026-12-24; `core.go` `SLICE_MAX_BUFFERS
= 32` + `createBuffer` cap, `restore.go` reject, `saveall.go` result caps,
`scenario.go` cap, `slice/trich_slice.c` static `buffers[32]`; 069 merged `ccb8c9c89`
worker)
Touches: `logic-go/{core.go,restore.go,scenario.go,saveall.go,view_ops.go,service.go,PROTOCOL.md,README.md,*_test.go,*check.mjs,test.sh}`;
`slice/trich_slice.c`/legacy C tests only if lead approves a legacy
parity change (otherwise preserve legacy C baseline as-is for <=32 canonical
fixtures). No host/launcher/opt/bench behavior changes; no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Done** — merged `759f9d19c`; no active conflicts remain.
Historical 069/098/106 conflict notes are stale/resolved; any follow-up should
be a new card. **Doc-only coordination:** README/PROTOCOL/test numbering and
legacy baseline note; preserve 075 path policy, roles/redaction, canonical v0
contracts and existing fixture outputs for <=32. Do not edit `LEDGER.md`/
`STATUS.md`/`DECISIONS.md`.

## Goal

Let the native service/open buffers exceed 32 files without an artificial
error. `SliceCore.Buffers` is already a Go slice (`[]*Buffer`), so the 32 cap
is only a carry-over from the legacy C slice's fixed `Buffer buffers[32]`
array; remove/raise that cap for the Go service and make restore, save-all,
scenario and checks handle large buffer counts with bounded result output.

## Current state (verified on main `782c9d443`)

- `logic-go/core.go:18` defines `SLICE_MAX_BUFFERS = 32`;
  `createBuffer()` returns nil when `len(core.Buffers) >= SLICE_MAX_BUFFERS`,
  and `openInto()` maps nil to `failResult(res, "too many open buffers")`
  (`core.go:511`, `:964`). `SliceCore.Buffers` is `[]*Buffer` dynamic storage,
  so the cap is not needed for the store itself.
- Legacy C slice `slice/trich_slice.c:14,61,482,605,666` uses
  `#define SLICE_MAX_BUFFERS 32` with fixed `Buffer buffers[SLICE_MAX_BUFFERS]`
  and the same error text; Go parity copied that limit.
- `logic-go/restore.go:1696` rejects restore payloads with
  `len(rf.Buffers) > SLICE_MAX_BUFFERS` (`restore has too many buffers`);
  `saveall.go:173-186` truncates `Failures`/`SavedNames`/`SavedViews`/
  `SavedItems` arrays at `SLICE_MAX_BUFFERS` (32) — which would silently drop
  result entries once >32 dirty buffers exist; `scenario.go:65-66` caps
  scenario buffers at 32. `view_ops.go` close/fallback logic and file watcher/
  symbol snapshot iterate `len(core.Buffers)` dynamically already.
- No PROTOCOL/README documents a 32-buffer client limit; opening files/buffers
  is expected to work like an editor (many open files) with normal resource
  bounds (text/undo byte cap, binary/large-file policy).

## Requirements

- Remove the Go service's artificial 32-buffer cap (`SLICE_MAX_BUFFERS` used as
  an open-buffer restriction; rename/replace with an explicit high/documented
  safety bound only if truly needed, or make it unbounded with normal memory
  /text/undo budgets). Opening more than 32 files (e.g. 33+/64+/128+ fixtures)
  must succeed for `open`, `open-file` current/split/create, existing Dir
  actions, agent/script requests, and `close-buffer`/bury/switch/restore.
  If a high safety cap is retained, make it documented/configurable and return
  a clear bounded structured error only at that safety bound; do not silently
  fail at desktop-reasonable counts.
- Make restore dynamic: validate/load restore snapshots with >32 buffers/
  views (keep validation bounds separate from buffer count; preserve no-token/
  no-secret/schema rules, atomic `0600`, duplicate IDs/current-buffer
  validation, and canonical v0 fixtures unchanged). Decide/report a high
  bounded restore payload safety limit if needed, documented and tested.
- Decouple save-all result array caps from the open-buffer limit: attempt all
  dirty buffers and report complete `total/saved/failed/names/views/items/
  failures` (bounded response policy documented; if output arrays are capped,
  expose explicit `truncated`/total counts rather than silently dropping at
  32; preserve per-buffer independent save/disk-conflict semantics).
- Scenario harness (`scenario.go`) and any test/check generators must handle
  >32 buffers for regression tests; keep legacy C slice behavior/canonical v0
  fixtures intact unless lead explicitly approves changing C parity (note in
  card/report if C baseline remains 32 and Go service differs beyond parity).
- Update `PROTOCOL.md`/`README.md` to state the actual bound/behavior; keep
  host buffer list windowed/bounded display caps (separate UI concern) and
  ensure it lists >32 buffers naturally via existing scroll/bounds.
- Regression tests: open 33/64/128 distinct files in one context; verify IDs/
  current/ring/views/line state; edit/save/dirty/save-all with >32 dirty
  files (including one failure) covers all; close-buffer/reopen; restore
  round-trip >32; file watcher/symbol index/service snapshot no crash/regression;
  no token/path leaks; existing <=32 canonical C/Go parity and all existing
  host/logic tests stay green.

## Acceptance

- `make -C logic-go test` + `go test ./...` (with new large-buffer
  tests/checks) and targeted `saveall`/`restore`/`core` checks pass; full
  host check / existing gates remain green.
- Report branch, commit, exact test results, threshold/behavior chosen,
  legacy C baseline decision, result truncation policy, and residual limits.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-102"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-102-buffer-cap "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
