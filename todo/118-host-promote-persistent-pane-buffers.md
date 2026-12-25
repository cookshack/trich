# 118 — Host promotion of built-in surfaces to persistent buffers (About, Options, Samples, Man, Buffers, Describe, Messages, VC)

Status: queued: blocked — **Hard dep: 098** (logic-go persistent view/buffer model/protocol contract) must land or its contract be agreed before launch; host-only slice split from 098; 106/111/127/064/070 merged baselines; no active workers; no active 118 worker
Priority: p1
Area: host-wayland special-view lifecycle / buffer-list + focus flows / render/
input/tests
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_special_views.c,host_internal.h,
host_commands.c,host_input.c,host_render.c,host_prompts.c,host_assist.c,
wayland-host.c,README.md,tests/*.sh,new focused tests}`; additive
`agent-cli/` docs/demos only if new buffer/ring ops become public.
No logic-go production changes (098 owns them), no launcher/bench changes and
no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** **098** (service persistent buffer/view model and protocol/restore contract; do not launch until 098 lands or lead approves a named contract). **Hard file conflicts:** queued **108** (About global config link) edits the same `host_special_views.c` About fields/locations/link functions and tests — true same-area conflict; serialize (118 owns buffer structure, 108 adds link row/field) or lead named split. **Split required (named sections):** live **104** hint/footer text removal across host_special_views/render/prompts/assist; live **107** host_input/render; live **109** pointer/PRIMARY input/commands; live **110** Assist link/pinned footer geometry; live **117** host_render/internal/wayland pane chrome; live **119** scroll/input; live **122** tab-bar/commands/input; merged **124** palette/theme baseline; live **103/105** VC host_special_views/commands/input/service-client hunks — named function/hunk ownership or serialize; merged **064** (`1ae4c41` host_special_views Options overlay/host_commands/internal/tests163), **070** (`42a7704` host_special_views pointer parity/host_render overlays/tests164), **099/101/106/111/116/120/121/125/126/127** baselines preserve behavior.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test numbering/PPM/test hunk merges; lead integrates docs. **Parallel-safe with:** none guaranteed until **098** lands; 098 is a prerequisite, not parallel; after 098, **113** test runner production files disjoint (docs/timing only) and host-only cards with named splits/avoidance. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go service split, 040 cached async VC snapshot, About/Options/Man/Samples link->open/restore semantics, 075 path-attempt policy, security/redaction, per-pane modelines/geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
