# 098 — Logic-go persistent buffer/view model for pane-filling built-in surfaces (About, Options, Samples, Man, Buffers, Describe, Messages, VC, top)

Status: queued: ready (service slice) — owner feedback 2026-12-24; service-owned persistent view/buffer model and protocol/restore contract for built-in pane-filling surfaces; host flows split to 118 (blocked on this contract); 111/106/102/112 merged; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 098 worker
Priority: p1
Area: layout / buffers / Go service view+ring/restore model
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `logic-go/{views.go,view_ops.go,service.go,restore.go,
PROTOCOL.md,*_test.go,*check.mjs,test.sh}`; additive
`agent-cli/` docs/demos only if new buffer/ring ops become public.
**Does not touch host-wayland** (host flows/tests are card 118). No launcher/
profile/container/bench behavior changes and no `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active **070** owns symbol-index/LSP service handlers in `service.go`/`symbol_index*.go`/`lsp*.go` (070 WIP also owns symbol overlays in `host_render.c`/`host_special_views.c`/tests164 — host production disjoint from 098 logic service; docs/fixtures only); 098 owns view-kind/ring/MRU/switch/bury/layout handlers and built-in view records — named function/hunk split in `service.go` or serialize. Active **064** host/proc/options/bench production files are disjoint from 098 logic service (README/PROTOCOL/test.sh docs only). Merged **111** (`751437f74`, restore salvage/startup), **106** (`3674d3a`, per-buffer cwd/path model), **102** (`759f9d19c`, dynamic buffers), **112** (`2afcc33`/`b5797be`, tier/capture baseline) are preserve-only baselines. **Split required:** active **064** WIP also edits `logic-go/restore.go`/`service.go` top-option plumbing — named function/hunk split vs 098 view/ring/restore handlers and 070 symbol handler or serialize; live 103/105 own VC diff/log handlers (`vc.go`/`service.go`); 098 owns view-kind/ring handlers and built-in view records — named function/hunk split or serialize; live 107 owns core/editkeys search state (disjoint production; only PROTOCOL/test docs); live 116/120/121/125/127 merged Dir/top/tab/display/modeline behavior preserve-only. **Doc-only coordination:** README/PROTOCOL/test.sh/*check.mjs/test numbering/canonical fixtures; lead integrates docs. **Parallel-safe with (disjoint production files):** host-only 104/108/109/110/117/119/122 (named host_render/internal split where needed), 113 (test runner files disjoint; docs/timing coordination), 124 (host/syntax/option fixtures; option-schema/fixture coordination with 064/124), 064 and 070 only with named `service.go`/`restore.go` function/hunk splits (064 top-option plumbing, 070 symbol/LSP handler, 098 view/ring/restore); 118 is dependent. **118** is the dependent host follow-up, not parallel. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve C host + Go logic service split, canonical v0/protocol/restore contracts, 075 path-attempt policy, role checks, and token/path/secret redaction. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Make every built-in surface that fills a pane a persistent, first-class service
buffer/view record: it appears in the buffer list/ring/MRU, participates in
bury/switch/reopen/close/split/tab lifecycle, survives another buffer replacing
or burying it, and follows an explicit restore policy. Host special-view UI,
click flows, and host tests are the separate host slice in card 118.

## Current state (verified on main `fb2d95e1c`)

- Electron Bred creates About/Options/Man/Samples/etc. as real `Buf`s in the
  shared buffer list/ring; following a path link opens/replaces the target
  while the built-in remains in the ring; `top`/processes is already a
  service-owned non-editable view in native (`views.go`
  `viewKindProcesses`, `surface:"top"`) with ring/layout/restore state.
- Native host specials (`host_special_views.c` `HostSpecialView` +
  `Host.special.kind` for BUFFERS/DESCRIBE/ABOUT/DESCRIBE_COMMAND/OPTIONS/MAN/
  MESSAGES/VC) are host-only singletons with a bounded host `special.panes[]`
  membership list; they never enter `ServiceView.ring`, `views.go` records, or
  service restore state. `host_buffers_collect()` only lists service
  `v->ring` entries plus a pseudo Options row.
- Service restore/PROTOCOL/canonical `.state`/`.frame`/`.trace` contracts live
  in `logic-go` and must remain backward-compatible/validated.

## Requirements

- Define and implement consistent service-owned buffer/view kinds/records for
  the pane-filling built-in surfaces currently represented by host specials:
  **About**, **Options**, **Samples**, **Man**, **Buffers list**, **Describe
  Buffer**, **Describe Cmd**, **Messages**, and **VC** (plus existing
  `top`/processes reference). Each has stable view/buffer identity,
  kind/surface/title/mode metadata, appears in `C-x A-b`/`C-x b` buffer-list
  data (service ring/listing), and uses the same ring/MRU order as
  bury/switch/top/switch commands.
- Lifecycle in the service model: re-running a built-in command/open request
  reuses/focuses an existing view and preserves per-view scroll/selection state
  rather than duplicating; opening another buffer/Dir replaces a pane but keeps
  the previous built-in in the ring; burying the replacement returns to the
  previous built-in; bury/switch/open/tab/focus/max/split/close of other views
  do not destroy built-in records; split exposes the same buffer in two panes
  with independent per-pane viewport state; close removes it from active pane
  and ring only via normal close semantics; non-dirty/read-only guards behave
  safely for built-ins. Define explicit reopen/reuse policy and compatibility
  with existing `bury`/`switch`/`C-x C-b`/`C-x k`/save-all/quit guards.
- Preserve the host + service split: service owns identity/layout/ring/switch/
  bury/restore and additive protocol operations; host-rendered content (About
  version/PID/locations, Options bridge/config, async Man/VC reads, etc.) stays
  host-rendered per service record (like processes/markdown) with no new
  Node/browser dependency in the service. Document additive protocol fields/
  ops in `PROTOCOL.md` and validate canonical contracts.
- Decide and document restore policy per built-in: persist safe view identity/
  read-only state where appropriate, or explicitly exclude transient content;
  never persist secrets/tokens/environment content or unbounded logs. Keep
  existing service read-only/no-mutation and async bounded-read behavior.
- Preserve global routing precedence, prompt/overlay precedence, 075 path
  policy, role/capability checks, redaction/non-leak, and canonical fixtures.
  Update `PROTOCOL.md`/logic-go README and focused logic-go tests; host wiring/
  tests are card 118's acceptance.

## Acceptance

- Logic-go view/ring/restore/check coverage proves: built-in view kinds/
  records exist for the listed surfaces; `top` and built-in records appear in
  ring/buffer-list data; open/focus reuse and per-pane state; bury/switch/
  replace/tab/split/close/quit lifecycle; About path-link replacement leaves
  About in ring and bury returns to it; explicit restore policy round-trips
  safely and rejects invalid/secret content; canonical v0 fixtures remain
  valid; no secret/token/path leaks.
- `make -C logic-go test` (and focused checks/test.sh as needed)
  passes; report branch, commit, exact tests/log evidence, protocol/restore
  additions, and residual limitations. Host E2E/PPM tests follow in 118.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-098"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-098-persistent-buffers "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or clearly sequenced commits); report branch,
  hash, tests/results, evidence, protocol/restore contract for 118, and
  residual limitations.
