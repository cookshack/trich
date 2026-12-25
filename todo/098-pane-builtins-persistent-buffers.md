# 098 — Logic-go persistent buffer/view model for pane-filling built-in surfaces (About, Options, Samples, Man, Buffers, Describe, Messages, VC, top)

Status: queued: ready (service slice) — owner feedback 2026-12-24; service-owned persistent view/buffer model and protocol/restore contract for built-in pane-filling surfaces; host flows split to 118 (blocked on this contract); 111/106/102/112/064/070 merged; no active workers; no active 098 worker
Priority: p1
Area: layout / buffers / Go service view+ring/restore model
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{views.go,view_ops.go,service.go,restore.go,
PROTOCOL.md,*_test.go,*check.mjs,test.sh}`; additive
`agent-cli/` docs/demos only if new buffer/ring ops become public.
**Does not touch host-wayland** (host flows/tests are card 118). No launcher/
profile/container/bench behavior changes and no `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated; merged **064** (`1ae4c41`, top-option/restore plumbing in `logic-go/{service.go,restore.go}`), **070** (`42a7704`, symbol/LSP `service.go` handler), **111** (`751437f74` restore salvage), **106** (`3674d3a` per-buffer cwd), **102** (`759f9d19c` dynamic buffers), **112** (`2afcc33`/`b5797be` tiers/capture) are preserve-only baselines. **Split required:** live **103/105** own VC handlers in `vc.go`/`service.go` — 098 owns view-kind/ring/MRU/switch/bury/layout handlers and built-in view records in `views.go`/`view_ops.go`/`service.go`/`restore.go`: named function/hunk split in `service.go`/PROTOCOL or serialize; live **107** owns core/editkeys search state (production disjoint; only PROTOCOL/test docs).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test.sh/*check.mjs/test numbering/canonical fixtures; lead integrates docs. **Parallel-safe with (disjoint production files):** live **103/105** with named `service.go`/PROTOCOL split; live **107** (core/editkeys vs service views/ring; PROTOCOL/test docs only), **113** (test runner files disjoint; docs/timing coordination), host-only **104/108/109/110/117/119/122** (named host_render/internal splits where needed), merged **124** (`9b339c1`/`6f90141` palette/theme/option-schema baseline; logic service separate) as preserve-only. **118** is the dependent host follow-up, not parallel. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical v0/protocol/restore contracts, 075 path-attempt policy, role checks, and token/path/secret redaction. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
