# 098 — Logic-go persistent buffer/view model for pane-filling built-in surfaces (About, Options, Samples, Man, Buffers, Describe, Messages, VC, top)

Status: queued: ready (service slice) — owner feedback 2026-12-24; service-owned
persistent view/buffer model and protocol/restore contract for built-in
pane-filling surfaces, using `top` (processes view) as the reference. Host
special-view promotion/UI flows are split to card **118** (blocked on this
contract) so this logic-only slice can run beside host cards.
Priority: p1
Area: layout / buffers / Go service view+ring/restore model
Verified against: main `fb2d95e1c` (2026-12-24; 069 LSP merged `ccb8c9c89`;
100 merged `84662644a`; 102 merged `759f9d19c`; 099/101/111 active; 060/061/
062/067/068/076 merged; top processes view and host special views present)
Touches: `logic-go/{views.go,view_ops.go,service.go,restore.go,
PROTOCOL.md,*_test.go,*check.mjs,test.sh}`; additive
`agent-cli/` docs/demos only if new buffer/ring ops become public.
**Does not touch host-wayland** (host flows/tests are card 118). No launcher/
profile/container/bench behavior changes and no `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none isolated to this
slice; **split required** where same logic-go files are active/queued:
- active **111** owns restore load/validation/salvage/startup handlers in
  `restore.go`/`service.go`/`socket.go`; 098 owns new view-kind records, ring/
  MRU/switch/bury/layout handlers/fields and additive restore encoding for
  built-ins. Lead assigns these function/hunk ranges or waits for 111.
- queued **103/105** own VC diff/log request handlers and `vc.go`; 098 owns
  view-kind/ring handlers and built-in view records. Split `service.go`/
  `PROTOCOL.md` hunks or serialize.
- queued **106** owns per-buffer cwd fields/path resolution across views/dir/
  save/restore; 098 owns persistent built-in view identity/ring/restore model.
  Split `views.go`/`view_ops.go`/`service.go`/`restore.go` hunks or serialize.
- queued **107** owns core/editkeys search state; production files disjoint
  from 098 (only README/PROTOCOL/test.sh/test numbering coordination).
**Doc-only coordination:** README/PROTOCOL/test.sh/*check.mjs/test numbering
and canonical fixture updates; lead integrates doc hunks.
**Parallel-safe with (disjoint production files):** merged **099** (`14e3bfa26`) and **101**
(host-only); queued host-only **104, 108, 109, 110, 114, 115, 117** and
samples/content cards; **118** is the dependent host follow-up, not parallel.
Preserve the C host + Go logic service split, canonical v0/protocol/restore
contracts, 075 path-attempt policy, read-only role checks, and secret/token/
path redaction.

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
