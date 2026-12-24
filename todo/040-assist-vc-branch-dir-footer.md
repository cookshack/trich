# 040 — Assist sidebar: VC branch/hash and bottom Dir line across modes

Status: done 2026-12-24 — merged `b59d2c3ca` (host cached async 039 VC info snapshot keyed by focus/target dir for editable parent/Dir listing/output cwd/workspace worktree, no host git/render path; Assist headingless VC footer before Dir with Branch/Head rows actionable to 039 VC viewer, loading/not-loaded/non-git/error `VC: -` fallback, bounded 128-byte branch/12-char head, results mirror into cache, `assist refresh`/`assist vc-wait` hooks; headingless Dir footer always last flat line with file/listing/cwd/workspace scopes bounded 180 cols + reserved footer budget/scroll reachability/safe click; preserved 027 sections/order/actions/scroll memory; README/TEST-COVERAGE + new `140-assist-vc.sh`; lead gates: focused `116`/`120`/`140` x2 PASS, full host 84/84 PASS 35.9s unit 101/0 after clean rerun past unrelated 113 hotpath flake (113 focused x2 PASS); residual trigger-based refresh not poll, one in-flight snapshot, logs lengths/booleans/FPS only, viewer state unchanged)
Priority: p2
Area: Assist sidebar extras / VC context / footer layout
Verified against: main `4b8eb60d3` (2026-12-23; 075/081/094 merged baseline; active 059 logic-go WIP `ebbaa6a4b`, active 036 host)
Touches: `host-wayland/{host_assist.c,host_internal.h,host_render.c,host_input.c,wayland-host.c,tests/116-assist-sidebar.sh,tests/120-assist-extras.sh,README.md}`;
plus additive VC snapshot fields in `logic-go/{vc.go,service.go,PROTOCOL.md}` (coordinate with card 039).
Conflicts: **Hard deps:** 039 (VC branch/hash snapshot and service cache) must land first; do not implement card 039's VC service here. **Hard file conflicts:** active 036 owns host render/input/trich-host/tests/README; active 059 owns logic-go service/PROTOCOL/README/test.sh if additive; wait/clear or assign explicit split; host_assist/render/input also serialize with all host cards. **Doc-only coordination:** shared host README/test numbering with host cards; no async git subprocess on render path (use 039 cached snapshot), preserve card 027 sections/actions and token/content redaction. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner feedback / current state

Owner feedback (2026-12-22): "assist branch name ... also missing assist dir
at the bottom" (with "missing all the vc stuff" alongside card 039).

Current native Assist sidebar (card 027):
- README says branch/hash was deliberately skipped: "Branch/hash is
  deliberately skipped (no async git/ subprocesses on the render/snapshot
  path); LSP signature/def/callers are out of scope for native."
- `host_assist.c` `assist_build_editable()` adds `File` (`Name`, `State`,
  `Line`), optional `Pages`, then a headingless `Dir: <dir>` row at the end
  of the editable build. Owner reports the Dir line is missing at the bottom
  in live use (likely rendering/window clipping, wrong placement relative to
  sections/actions, or absent in Dir/Code/Output builds); confirm and fix.
- There is no branch name/hash/VC status row in Assist; owner expects the
  Trich/VC assist context (branch name and likely dirty/ahead state or hash).
- The sidebar is a bounded line/section model (96 lines, 192-byte lines,
  section windows) displayed from `content_top` to `status_top`; an editable
  file with many Pages/sections can push the trailing Dir row out of the
  visible/scroll area or the footer may be clipped. Verify in live-sized and
  small windows.

## Requirements

- Ensure the bottom `Dir` line is present, readable, and reachable at the
  bottom of the Assist sidebar for editable buffers (and document/add the
  equivalent current-directory footer for Dir listings / Code workspace / Man
  as appropriate per mode):
  - Keep the headingless `Dir: <path>` row after the mode sections (true
    bottom footer, not buried/truncated by Pages or section windows); ensure
    it participates in line windowing/scroll and remains visible or reachable
    when content is taller than the sidebar, with bounded path display and
    clickable/action behavior if card 027 supports it (or safe no-op with
    hover/cursor consistency).
  - Audit cases where it disappears: Dir listing mode (should show listing
    path), Code/external (workspace/worktree dir if known), Man/special,
    small/narrow windows, scroll positions, partial redraw, theme/scale.
- Add VC branch context to Assist:
  - Show current branch name (and bounded hash/state, e.g. `Branch: main` or
    `VC: main`/detached/unborn) from card 039's VC snapshot/service cache,
    without synchronous git subprocesses on render/redraw; expose additive
    snapshot fields in the service/protocol or host cached state as needed.
  - Graceful non-git/error/not-loaded states (`VC: -`/omit cleanly), no remote
    URLs/credential material, bounded/escaped text; update section ordering
    and docs without breaking existing 027 sections/actions/scroll memory.
  - Add tests for branch/hash/dirty state updates on focus/refresh/VC changes,
    non-git fallback, bottom Dir row presence in all modes/small windows/scroll,
    PPM/hit/click and token/content non-leak.

## Acceptance

- `make -C host-wayland check` passes once; run
  `tests/116-assist-sidebar.sh` and `tests/120-assist-extras.sh` twice plus new
  assertions; coordinate/additive `logic-go` tests pass if protocol changes.
- Report branch, commit hash, exact commands/results, PPM/log evidence,
  section layout and residual limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-040"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-040-assist-vc "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Card 040 is blocked until card 039's VC snapshot/service cache lands; reuse
  its bounded cached branch/hash/dirty fields instead of adding a second git
  path or synchronous subprocess. Lead may explicitly split the Dir-footer-only
  portion if desired. Commit one native-only commit; report branch, hash,
  tests/results, evidence, and residual risks.
