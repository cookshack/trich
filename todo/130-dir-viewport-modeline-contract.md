# 130 — Logic-go Dir pane viewport/scroll contract for top-line-as-modeline (`modeline_rows=0`)

Status: done 2026-12-25 — merged `e58b14f` (WIP 130 commits `16cc12a` + `e58b14f`: logic-go Dir panes emit additive `modeline_rows=0`/`content_rows=rows` (non-Dir 1/rows-1), surface-aware `paneTableRowsFor` Dir scroll/reveal/window math; pane_content_rows_test/parent_reveal/windowed-view-check/dir-latency checks + PROTOCOL/README; gates focused Go PASS, acceptance `go test . ./cmd/... ./internal/...` PASS, 6 focused logic checks PASS x2, `logic-go/test.sh --jobs 2` 60/60 PASS; branch `agent/trich-todo-130` merged ff-only; canonical rebuilt; host 129 consumes contract when merged).
Priority: p1
Area: logic-go layout/viewport additive metadata + Dir scroll/reveal/window math + PROTOCOL contract/tests
Verified against: main `fab8455` (2026-12-25; includes 124 palette/theme `9b339c1`/`6f90141`, 064 `1ae4c41`, 070 `42a7704`, 127 per-pane modelines `330c28c`, 106 cwd `3674d3a`, 116 Dir header `0f18f2d`, 112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{views.go,view_ops.go if Dir scroll/reveal/window math,
PROTOCOL.md,README.md,pane_content_rows_test.go,Dir scroll/window/reveal
checks,*_test.go,test.sh/test numbering only if a check stage is added}`;
no host-wayland production changes (host slice is companion **129**); no
launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/
`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none — 130 (logic-go service slice) and **129** New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize).
(host host-wayland slice) are independently launchable split slices sharing
an additive contract (`modeline_rows:0`/`content_rows:rows` for Dir panes;
non-Dir remains `modeline_rows:1`/`content_rows:rows-1`); lead integrates
both for end-to-end Dir scroll/layout parity. **Hard file conflicts:** none
active; merged **127** (`330c28c` per-pane modeline contract with fixed
modeline_rows=1/content_rows=rows-1 + Dir fixed path header subtraction),
**106** (`3674d3a` per-buffer cwd), **116** (`0f18f2d` Dir clickable path
header), **112/064/070** are preserve-only baselines. **Split required
(named sections):** live **098** owns view-kind/ring/MRU/built-in view
handlers and restore service handlers in `views.go`/`view_ops.go`/
`service.go`/`restore.go`/PROTOCOL — 130 owns only Dir pane viewport
metadata (`modeline_rows=0`/`content_rows=rows` for Dir surfaces) and Dir
scroll/reveal/window content-row math; named function/hunk split or
serialize; live **103/105** own VC handlers (`vc.go`/`service.go`) —
production disjoint (PROTOCOL/test docs only); live **107** core/editkeys
disjoint (docs only); **129** host files production-disjoint (additive
contract coordination only); **113** edits runner config/Makefile/test.sh
while 130 may add/reuse logic checks/tests (doc/test-numbering coordination;
do not edit runner behavior in 130). **Doc-only coordination:** README/
PROTOCOL/test.sh/test numbering/canonical fixtures/checks docs; lead
integrates docs. **Parallel-safe with:** **129** (host production disjoint;
contract coordination), **128** (host palette/active-line only), host-only
**104/108/109/110/117/119/122** (logic service production disjoint),
**113** (runner production files disjoint; docs/test-numbering only);
**098** only with named `views.go`/`view_ops.go`/PROTOCOL function/hunk
split (130 Dir viewport/scroll hunks vs 098 built-in view/ring handlers)
or serialize. Preserve C host + Go logic service split, canonical additive
PROTOCOL/restore/v0 contracts, 075 path-attempt policy, role/capability
checks, secret/token/path redaction, 127 per-pane modeline contract for
non-Dir, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25) says Dir should be like Electron Bred where the
full path name on the top line is the Dir modeline equivalent, and the
extra modeline row above Dir's path header must be removed. Host card 129
stops drawing a separate Dir modeline row and treats the Dir path header
row as the pane's top modeline-equivalent row. This logic-go slice makes the
service's additive pane viewport geometry and Dir scroll/reveal/window math
agree with that host layout so Dir entries use the row freed by removing
the modeline, without breaking non-Dir 127 modeline rows.

## Current state

- Todo 127 added additive per-pane viewport metadata in logic-go:
  `ServicePane`/viewport JSON `modeline_rows` + `content_rows`
  (`logic-go/views.go` `ModelineRows`/`ContentRows`), fixed
  `paneModelineRows = 1` and `content_rows = rows - 1` for every pane;
  `logic-go/pane_content_rows_test.go` asserts `modeline_rows == 1` and
  `content_rows == rawRows - 1` for editable, Dir, Code/processes and
  hidden-tab/empty panes (including explicit Dir test at line ~210).
  `logic-go/PROTOCOL.md` §view-scroll / viewport docs (~1254) say bounded
  `modeline_rows=1` plus `content_rows=rows-modeline_rows` for panes and
  scroll/reveal math uses per-pane content rows below the host-rendered top
  modeline row minus fixed pane chrome (Dir path header, processes header
  rows). Host `host_pane_modeline_rows` currently validates only
  `p->modeline_rows == HOST_PANE_MODELINE_ROWS` (1) and otherwise falls back
  to 1; host Dir rendering draws modeline row + pinned path header row
  (entries start below both), which owner feedback 129 removes in favor of
  the Dir header row as top line.
- With the host change: Dir panes have `modeline_rows=0` and
  `content_rows=rows` (raw `rect.rows`/`viewport.rows` stay unchanged), and
  the fixed Dir path header still consumes one content row, so visible
  listing rows = `rows - 1` (vs prior `rows - 2`); service Dir
  scroll/reveal/window/page math must subtract the fixed Dir header row
  but not a modeline row. Non-Dir panes keep `modeline_rows=1`/
  `content_rows=rows-1` exactly as 127/tests define.
- Dir path header semantics/click/hit/labels are host-owned (116 + host
  129); logic-go only reports viewport geometry and computes scroll/reveal/
  window ranges for listing rows. Canonical `.state`/`.frame`/restore
  contracts must remain additive-compatible (no breaking v0 changes).

## Requirements

- Emit additive Dir pane viewport metadata `modeline_rows: 0` and
  `content_rows: rows` for panes whose view surface is Dir (including
  `@samples`, root `/`, nested/absolute Dir views, split panes with Dir +
  non-Dir, hidden-tab/0-tab, windowed listings); keep `rect.rows` and
  `viewport.rows` raw meanings unchanged. Non-Dir panes (editable, Code,
  processes/top, Markdown/Rich, output, host built-ins) keep the existing
  127 `modeline_rows: 1`/`content_rows: rows - 1` behavior. Ensure bounds
  validation/partition rules are additive/bounded and host can accept
  Dir-specific `modeline_rows=0` (coordinate contract with host 129; host
  validates `modeline_rows==0 && content_rows==rows` for Dir).
- Update logic-go Dir scroll/reveal/window/page/bottom-end math so Dir
  content rows are `content_rows` / `rows` minus the fixed Dir path header
  row only (not an extra modeline row): `view-scroll`, reveal/select
  scrolling, windowed line counts, listing row window size/overscan, and
  page/bottom clamps must align so the final Dir entry is reachable and
  scroll max/response logs reflect one fewer chrome row than before for
  Dir panes. Preserve split-pane independence, hidden-tab/0-tab geometry,
  per-buffer cwd/listing path behavior, root/@samples semantics, and
  non-Dir slow-path/scroll behavior unchanged.
- Keep service responses additive/backward-compatible: no host-wayland
  edits, no changes to Dir listing data/rows/path header fields/click
  requests/marks ops, no restore/domain changes beyond none; canonical
  `.state`/`.frame`/`.trace` fixtures for non-Dir unchanged, Dir fixtures
  updated only for additive viewport metadata/scroll clamp where owner
  feedback intentionally changes the chrome row. Update `logic-go/PROTOCOL.md`
  (`view-scroll`/viewport modeline rows/content rows/scroll math, Dir fixed
  header exceptions) and `logic-go/README.md`; doc-only shared doc hunks
  coordinated with 129/098/113.
- Update/extend tests: `logic-go/pane_content_rows_test.go` (Dir panes
  `modeline_rows=0`/`content_rows=rows`, non-Dir still 1/rows-1, split/
  hidden-tab/windowed), Dir scroll/reveal/window/bottom-end checks synthetic
  + Go tests (including final row reachable with one fewer chrome row),
  `logic-go/check` scripts/fixtures/scenario expectations affected; keep
  `go test . ./cmd/... ./internal/...` and logic-go test.sh suite green;
  report exact commands/times. No host tests required here beyond contract
  coordination evidence with host 129.
- Non-negotiables: preserve C host + Go logic service split, canonical
  additive protocol/restore contracts, 075 path-attempt policy, role/
  capability checks, secret/token/path redaction, 127 per-pane modeline
  baseline for non-Dir, 106 cwd/116 header semantics; no launcher/bench/
  option-schema/theme changes; no edits to `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Acceptance

- Targeted Go tests (`go test` pane content rows/Dir scroll/reveal/window
  helpers) PASS; `go test . ./cmd/... ./internal/...` PASS; focused logic
  check/script coverage (Dir/list-view/scroll/viewport checks) PASS twice;
  full `logic-go/test.sh` (supported jobs) PASS once; report exact commands/
  times and any rerun.
- Contract evidence: JSON/log samples for split Dir+editable panes, hidden
  tab/Dir, @samples/root Dir, windowed Dir showing Dir `modeline_rows=0`/
  `content_rows=rows`, non-Dir `modeline_rows=1`/`content_rows=rows-1`,
  Dir scroll max/bottom-end final entry reachable matching host 129
  top-line-as-modeline geometry; PROTOCOL/README docs updates; non-Dir
  canonical fixtures unchanged except intentional Dir chrome-row delta;
  token/path non-leak.
- Report branch, commit hash(es), exact commands/results, contract JSON/log
  evidence, docs updates, residual limitations. Do not edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-130"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-130-dir-viewport-modeline "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit host-wayland production (129
  owns host modeline/Dir header/close/clear-marks/UI). Coordinate additive
  Dir `modeline_rows=0`/`content_rows=rows` contract with 129 and respect
  098's named `views.go`/`view_ops.go`/PROTOCOL split if active.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, contract samples, residual risks.
