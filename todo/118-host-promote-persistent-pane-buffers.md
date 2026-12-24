# 118 — Host promotion of built-in surfaces to persistent buffers (About, Options, Samples, Man, Buffers, Describe, Messages, VC)

Status: queued: blocked — **Hard dep: 098** (logic-go persistent view/buffer model/protocol contract) must land or its contract be agreed before launch; host-only slice split from 098; 106/111/127 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 118 worker
Priority: p1
Area: host-wayland special-view lifecycle / buffer-list + focus flows / render/
input/tests
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `host-wayland/{host_special_views.c,host_internal.h,
host_commands.c,host_input.c,host_render.c,host_prompts.c,host_assist.c,
wayland-host.c,README.md,tests/*.sh,new focused tests}`; additive
`agent-cli/` docs/demos only if new buffer/ring ops become public.
No logic-go production changes (098 owns them), no launcher/bench changes and
no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** **098** (service persistent buffer/view model and protocol/restore contract; do not launch until 098 lands or lead approves a named contract). **Hard file conflicts:** queued **108** (About global config link) edits the same `host_special_views.c` About fields/locations/link functions and tests — true same-area conflict; serialize (118 owns buffer structure, 108 adds link row/field) or lead named split. Active **064** options/opt/polish host_special_views/commands/input/render/tests sections and active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures; shared host files require named function/hunk split or serialize; 118 owns persistent built-in buffer lifecycle/dismissal/routing and special-view promotion — named function/hunk split with 064/070 or serialize. **Split required (named sections):** **104** hint/footer text removal across host_special_views/render/prompts/assist; **107** host_input/render; **109** pointer/PRIMARY input/commands; **110** Assist link/pinned footer geometry; **117** host_render/internal/wayland pane chrome; **119** scroll/input; **122** tab-bar/commands/input; **124** theme/palette/options UI; **103/105** VC host_special_views/commands/input/service-client hunks — named function/hunk ownership or serialize; merged **099/101/106/111/116/120/121/125/126/127** baselines preserve behavior (current-dir, modelines, hidden-tab, display keys, restore). **Doc-only coordination:** README/PROTOCOL/test numbering/PPM/test hunk merges; lead integrates docs. **Parallel-safe with:** none guaranteed until **098** lands; 098 is a prerequisite, not parallel; after 098, 113 test runner production files disjoint (docs/timing only) and host-only cards with named splits/avoidance. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve C host + Go service split, 040 cached async VC snapshot, About/Options/Man/Samples link->open/restore semantics, 075 path-attempt policy, security/redaction, per-pane modelines/geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Wire the host special-view surfaces to the logic-go persistent buffer/view
model from 098 so every pane-filling built-in behaves like a real Trich buffer
in the UI: it appears in the buffer list, survives bury/replace/switch/tab/
split, About links open Dir while About remains in the ring, and burying Dir
returns to About. `top`/processes remains the reference.

## Current state (verified on main `fb2d95e1c`)

- Host specials are host-only singletons: `HostSpecialView` + `Host.special`.
  kind for BUFFERS/DESCRIBE/ABOUT/DESCRIBE_COMMAND/OPTIONS/MAN/MESSAGES/VC with
  a bounded `special.panes[]` membership; never in `ServiceView.ring`,
  `views.go`, or service restore.
- `host_buffers_collect()` lists service `v->ring` plus
  `host_buffers_default_pseudo()` (pseudo Options row); real built-ins are
  absent/pseudo.
- About path link click (`host_about_open_link`) sends `open-dir`/`open-file`
  with `replace:true`; success calls
  `host_special_after_pane_request`/`host_special_dismiss_active` and About is
  gone. `host_service_bury_action()` dismisses active host special before
  service bury, so burying Dir cannot return to About.
- Electron Bred: `js/about.mjs` `Buf.add('About', ...)`; `C-x b`/`C-x A-b`
  lists it; burying/switching leaves it in ring; following path links replaces
  pane target while About stays in ring.

## Requirements

- Replace host-only singleton lifecycle with service-backed persistent buffer/
  view instances from 098: every listed built-in surface has a stable identity/
  kind/title/mode, appears in `C-x A-b`/`C-x b` Buffers list with truthful row,
  and follows the shared ring/MRU order for bury/switch/open/tab/split/close.
- Re-running a built-in command/key/script reuses/focuses the existing view
  and preserves scroll/selection instead of creating duplicates. Opening About
  then clicking a path link opens Dir in the pane while About remains in the
  ring (buried/previous); burying Dir returns to About (or next ring view) and
  About stays usable. Bury/switch/open other file/tab/focus/max/split/close of
  other views must not destroy built-ins; split gives each pane independent
  scroll/selection; close only through normal close semantics; quit/save-all
  guards treat built-ins as non-dirty/read-only safely.
- Keep host-rendered built-in content (About version/PID/locations, Options
  config bridge, Man/VC/Messages/Buffers/Describe behavior) per service view
  record without secrets/new Node/browser dependency; preserve existing About
  links, Options edits, Man/VC async bounded reads, Messages/Buffers/Describe
  keys/logs/read-only behavior except additive lifecycle ops from 098.
  Update `host-wayland/README.md`, host key/script logs, and focused tests
  (including buffer/bury/switch/About link->Dir->bury and PPM/dark-light).
- Preserve global routing precedence, prompt/overlay precedence, 075 path
  policy, role/capability checks, redaction/non-leak, and canonical fixtures.

## Acceptance

- New focused host tests + extended `tests/104-about-describe-command.sh`,
  buffer/bury/switch tests cover: About in buffer list; click Workspace Root
  link -> Dir; bury Dir -> About returns; switch/bury/cycle between About and
  other buffers; reopen reuses scroll; split/tab/per-pane state; Options/Man/
  Samples/Buffers/Describe/Messages/VC and `top` parity; close/quit guards;
  dark/light PPM and non-leak.
- Affected host scripts pass twice; full
  `make -C host-wayland check` passes; report branch, commit,
  exact tests/PPM/log evidence, host/service contract usage, and residual
  limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-118"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-118-host-persistent-buffers "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit (or clearly sequenced commits); report branch,
  hash, tests/results, PPM/log evidence, and residual limitations.
