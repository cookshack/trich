# 158 — `A-,` / `A-.` top/bottom of pane missing in Dir buffers

Status: done 2026-12-25 — merged `5b44ace` (rebased `fec2976`+`9e1f745` + `5b44ace` adapting `tests/182-dir-pane-edges.sh` to close Describe Key view after 131): Dir support for `top of pane`/`bottom of pane` (`A-,`/`A-.`) selecting visible first/last real Dir listing row excluding pinned path header, scroll/first_line preservation, long/windowed/scrolled/filtered/sorted/marked listings, command table/A-x/describe-key/profile/script/rawkey paths, `@samples`/`@home`, split focus isolation, tiny/empty/no-match no-ops, read-only capability_denied no mutation/seq bump, fixed header pixel stability, token/path non-leak; host_commands Dir surfaces + host_render Dir edge helper/logs; updated `tests/107-pane-edges.sh`, `tests/081-m8-command-filter.sh`, `test-keys.sh`, `tests/182-dir-pane-edges.sh`, README/TEST-COVERAGE. Gates: worker focused twice PASS, full host 121/121 PASS 168.4s, host-unit 675/0 pre-rebase; lead post-rebase focused 182/107/081/072/117/129 PASS 6/6 8.56s + test-keys PASS; main focused 178/180/182/107/081 PASS + host-unit 810/0. Residual: only focused visible-row selection semantics; no production logic-go changes (existing dir select).
Priority: p1
Area: host Dir pane-edge command/key dispatch + visible-row target selection / tests+docs
Verified against: main `91d975a` (2026-12-25; planner sync #72; 131/134/137/149/158/159 merged; 150/151/160 WIP; 152 branch base; 153-157 queued)
Touches: `host-wayland/{host_commands.c,host_input.c,host_special_views.c if shared Dir helpers,host_render.c if Dir visible-row helper,host_internal.h,README.md,TEST-COVERAGE.md,tests/107-pane-edges.sh,tests/072-m7-dir-keys.sh,test-keys.sh,new/extended Dir pane-edge test,affected Dir/PPM tests}`; `logic-go/{dir.go,dir_*test.go,PROTOCOL.md only if additive row selection needed; existing dir action select/move should suffice}`; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **107** pane edges editable/core + `host_pane_edge_action`, **072/072** Dir keymap, **127/161** per-pane modelines, **116/129/142/143/144?** Dir header/modeline/mkdir/sort work pending/active, **124** baseline; merged **129** host modeline/Dir header shares `host_commands.c`/`host_render.c`/Dir tests/README; 158 owns `host_cmd_pane_edge`/Dir pane-edge target helper and command metadata; 129 owns Dir header/modeline/close — named function/hunk/test split or serialize; merged **130** logic Dir viewport/scroll metadata may affect visible row/content-row math (`logic-go/views.go`, pure virtual/content rows) — coordinate/additive named hunk split or serialize; **142/143/144** logic Dir mkdir/sort/size highlight share Dir tests/PROTOCOL; 158 should reuse existing `dir select index`/content_rows contracts, named split if logic changed; in-flight **132/133** Markdown disk/popup share host render/input/tests in other functions; named split; **138/139/143-157** host input/commands/render/README tests share other functions — named ownership or serialize; **098/113/135/156** logic slices production-disjoint except named dir/view tests/docs; **113** runner files disjoint. **Split required (named sections):** active **129** Dir header/modeline geometry, **130** Dir viewport `content_rows` — 158 owns pane edge row index computation from host visible Dir region (respecting 129/130 geometry helpers), named function/hunk split or serialize; host **142/143/144** Dir logic/test docs named split; **156/157** remove tabs affects pane content geometry/tab bar row (must use no-tab/hidden-bar geometry consistently if landed; coordinate); **150/152/155** output/pane geometry not Dir; host cards named splits. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), logic-only cards **098/132/135** with named splits, Dir logic cards 140/142/143 with named dir tests only; host cards only with named function/test-hunk splits or after serializing (129/130/132/133 merged baselines). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction, 107 pane-edge scroll-preserving semantics for editable/core (keep passed tests), Dir marks/sort/filter/history/header behavior, 124 palette baseline, 127/129/130 pending geometry, 156/157 tabs removal compatibility, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing top/bottom of pane in Dir bufs".
`top of pane` (`A-,`) and `bottom of pane` (`A-.`) exist in Trich's
command table and work for editable/core buffers (todo 107), but registry
surfaces exclude Dir, `host_cmd_pane_edge` requires
`host_command_service_editable`, and `host_pane_edge_action` rejects Dir;
pressing `A-,`/`A-.` in a Dir buffer is context_mismatch/no-op. Electron
Bred Dir mode binds `A-,`→topLine, `A-.`→lastVisibleLine (`js/dir.mjs:
1255-1266, 220-272`): it moves the Dir selection/cursor to the first/last
visible `.dir-name` row in the listing viewport (excluding pinned path
header `.dir-h`), leaving scroll position unchanged, with empty/no-row safe
no-op. Add Dir support matching Bred and existing 107 scroll-preserving
contract.

## Current state

- Host command `top of pane`/`bottom of pane` (`host_commands.c:8018-8020,
  8446-8448`): key `A-.`/`A-,`, `HOST_CTX_BOTH`, handler
  `host_cmd_pane_edge` arg top/bottom, surfaces
  `(HOST_SURF_EDITABLE | HOST_SURF_CORE)` — no `HOST_SURF_DIR`; modes text
  report editable/core (107 README 5231-5285).
- `host_cmd_pane_edge` (`host_commands.c:7132-7146`): if `h->svc` calls
  `host_command_service_editable(h)` (false on Dir/Code/output) → returns
  `HOST_CMD_CONTEXT` no request; else `host_pane_edge_action(h, bottom,
  src, key)` (`host_commands.c` around 4300? search; currently computes
  editable pane `first_line`/visible content rows, `set-point`, suppresses
  reveal and preserves scroll; Dir/Code/output explicitly logged as
  `/reason=not_editable/` no-ops and README 5270 states Dir/Code/Output
  return context_mismatch). Key routing in `host_input.c:3519-3538` maps
  `A-,`/`M-,`/`A-.`/`M-.` to `host_execute_named` so registry surface check
  governs; script hooks `top-of-pane`/`bottom-of-pane`/profile/A-x/describe
  tests 107.
- Dir service/view state: `ServiceViewEntry` Dir has `listing_cursor`,
  listing rows/entries/window, `listing_entries`, `listing_entries_start`,
  `p->first_line` viewport, `viewport.content_rows` (host pane content rows
  already exclude pane modeline row; pinned Dir path header consumes first
  content row in renderer; `host_pane_content_rows_for`/Dir header geometry
  helpers, `host_dir_click_target`/rows mapping), service `dir` op actions
  `move` (delta), `select` (`index`/`row`, clamps and publishes seq),
  `open`/`navigate` etc (`logic-go/dir.go:3198-3234`); scroll reveal math
  includes pinned header; tests 107/072/117/129 handle Dir. Bred Dir
  `topLine(v, skipScroll)`/`lastVisibleLine(v, skipScroll)` find first/last
  `.dir-name` row whose rect is within `.dir-w` scroll box (1px slop) and
  call `put(v, el, skipScroll)`; Dir calls without skipScroll from command
  bindings (`Em.on('A-,','top of pane','Dir')` etc) — selected row already
  visible so view remains scrolled; pinned `.dir-h` not selectable; empty
  Dir no selection/no-op.
- Existing 107 tests assert Dir/Code/read-only no-ops (`107-pane-edges.sh`
  etc) must update Dir expectations intentionally; README 5231-5285 update;
  command metadata/describe-key modes should list `editable,dir,core`/Dir
  surface; rawkey/A-x/profile/script tests.

## Requirements

1. **Register Dir support in command/key path.** Add Dir surface/mode to
   `top of pane` and `bottom of pane` command entries (keep editable/core;
   metadata/describe-key/A-x/profile/script work in Dir; update README and
   tests). `host_cmd_pane_edge` routes Dir focused views to a Dir
   implementation instead of `host_command_service_editable` rejection;
   preserve editable/core behavior and scroll-preserving semantics exactly
   (107 tests); read-only role: selection-only target should be allowed/
   same as existing Dir move/select (no buffer mutation; edit-role is
   service role for dir op though read-only service rejects dir ops? check
   075/role rules for `dir select`; if read-only role denies dir select,
   produce documented capability_denied/no mutation consistent with Dir
   keys; likely Dir view itself is read-only role view but navigation maybe
   allowed? service role edit-only dir op; follow existing Dir key behavior
   role checks, test). A-,/A-. with prompt/overlay open follows existing
   prefix/prompt precedence; non-Dir surfaces unchanged.
2. **Dir visible first/last row selection, scroll-preserving.** Implement
   Dir target computation using actual host/service visible Dir listing
   region: derive currently visible row range from focused pane geometry
   (modeline row excluded; pinned Dir path header row excluded; tab bar row
   if 156/157 not landed/hidden-bar; inline prompt/confirm shift as
   applicable; `p->first_line`/scroll offset; visible content rows; filtered/
   sorted/windowed listing row count and `listing_entries_start` window
   base; clamp rows > count; empty listing no-op). Top targets first
   visible real row (not pinned header), bottom targets last visible real
   row; for partially visible/scroll-clipped rows choose fully/last visible
   per Bred visible rect semantics (document boundary); ensure cursor/
   selection moves to that row via service `dir action:"select" index` or
   `move` delta equivalent (compute absolute index from service rows/window;
   no new protocol unless necessary; if additive dir top/bottom action in
   130/flight files avoid; prefer existing select), sets selection/status/
   modeline/log, **does not change `p->first_line`/scroll_y/scroll_x unless
   target row would be offscreen due to stale/mismatch (target is visible by
   definition; suppress reveal/scroll like editable pane edge)**, preserves
   marks/sort/filter/header/history. Empty Dir (0 entries), tiny pane with no
   visible rows, filtered no-match, `@samples`/`@home` aliases, large
   windowed Dir (entries_window/start), split focused pane vs other pane,
   hidden-tab/no-tab geometry: deterministic no-op/edge clamp with log no
   mutation; selection stays valid; pointer/hit row mapping unchanged.
   Additive log `host_pane_edge action=top|bottom key=... source=...
   context=service mode=dir ... line/target_line/rows/entries/visible_start/
   visible_end/first_line/first_line_after/scroll_x... moved=... response_ok`
   including Dir fields (`index`/`target_index`/`entries`/`empty` etc), no
   row text/path/secret leaks beyond existing policy; update describe-key
   metadata/modes and README.
3. **Tests/docs/non-negotiables.** Extend `tests/107-pane-edges.sh`
   (currently asserts Dir no-op) with Dir fixture long listing + varied
   sort/filter/long names/empty dir/aliases, scrolled via Space/Backspace/
   `scroll`, windowed/legacy mode, rawkey/script/profile/A-x/command paths:
   `A-,` selects first visible row and scroll/first_line unchanged; `A-.`
   selects last visible row and scroll unchanged; top/bottom on unscrolled
   dir selects first/last overall; partially visible rows/empty dir/tiny
   pane/filter/sort/marks/dir header pinned; selection/status/modeline/PPM;
   read-only/Code/output/editable regression; split pane focus; tests 072/
   117/129 Dir keys not broken; update README pane-edge section (Dir now
   supported, Code/output remain no-op unless later cards) and
   TEST-COVERAGE; add focused Dir pane-edge test or extend 107. Preserve
   C host + Go logic service split (host computes/reuses service select;
   no logic prod changes unless unavoidable additive op with named split),
   canonical contracts, 075 path-attempt policy, role/capability checks,
   redaction, 107 scroll-preserving editable/core behavior, Dir marks/
   sort/filter/history/header/current_dir, 124 palette baseline,
   127/129/130/156/157 pending geometry/splits via named ownership; no
   option-schema/theme/benchmark changes; no `LEDGER.md`/`STATUS.md`/
   `DECISIONS.md` edits.

## Acceptance

- Focused Dir pane-edge test + `tests/107-pane-edges.sh`,
  `tests/072-m7-dir-keys.sh`, affected Dir/modeline/PPM tests and
  `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS twice
  focused and once full (document unrelated flake rerun); Go tests PASS if
  service touched; docs updated.
- Evidence: Dir `A-,`/`A-.`/command/profile/script/A-x/describe-key map to
  top/bottom of pane; first/last visible Dir row selected with pinned header/
  filter/sort/long/empty/windowed/aliases/tiny/split cases; scroll/first_line
  unchanged; PPM/status/logs reflect cursor/selection; read-only/other
  surfaces/editable regression pass; no secret/path leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-158"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-158-dir-pane-edges "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  active 129/130/132/133 and cards 140/142/143/144/156/157. Commit WIP after
  each compiling milestone; report branch, hashes, tests, results, PPM/log
  evidence, residual risks.
