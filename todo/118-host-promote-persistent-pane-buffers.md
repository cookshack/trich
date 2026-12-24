# 118 — Host promotion of built-in surfaces to persistent buffers (About, Options, Samples, Man, Buffers, Describe, Messages, VC)

Status: queued: blocked — **Hard dep: 098** (logic-go persistent view/buffer
model/protocol contract) must land or its contract be agreed before launch;
host-only slice split from 098 so the logic work can run beside host cards.
Priority: p1
Area: host-wayland special-view lifecycle / buffer-list + focus flows / render/
input/tests
Verified against: main `fb2d95e1c` (2026-12-24; native host specials are
host-only singletons in `host_special_views.c` `HostSpecialView`/`Host.special`;
`host_buffers_collect()` lists only service `v->ring` + pseudo Options row;
About path links send `open-dir`/`open-file` with `replace:true` and dismiss
the host special via `host_special_after_pane_request`/
`host_special_dismiss_active`; `host_service_bury_action` dismisses specials;
Electron Bred keeps About/Options/Man/Samples as real buffers in the shared
ring)
Touches: `host-wayland/{host_special_views.c,host_internal.h,
host_commands.c,host_input.c,host_render.c,host_prompts.c,host_assist.c,
wayland-host.c,README.md,tests/*.sh,new focused tests}`; additive
`agent-cli/` docs/demos only if new buffer/ring ops become public.
No logic-go production changes (098 owns them), no launcher/bench changes and
no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** **098** (service persistent buffer/view model and
protocol/restore contract; do not launch until 098 lands or lead approves a
named contract). **Hard file conflicts:** none isolated; **split required**
where shared host files overlap active/queued cards:
- merged **099** (`14e3bfa26`) owns top sort key handling/process command+input sections;
  118 owns special-view lifetime/buffer-list/About link/dismissal routing in
  `host_commands.c`/`host_input.c` (named function split) + doc README/test
  numbering.
- merged **101** (`f160d4391`) owns Man heading color draw/palette functions in
  `host_render.c`/`host_internal.h`; 118 owns special-view surface promotion/
  lifecycle rendering/routing (split `host_render.c`/`host_internal.h` hunks).
- queued **104** owns key-hint/legend/footer text removal across host_special_
  views/render/prompts/assist; 118 owns persistent buffer state/lifecycle/
  routing/render structure (split named sections or serialize).
- queued **106** owns per-buffer cwd/path resolution/Assist Dir footer data;
  118 owns built-in view promotion/lifecycle (split host commands/input/
  special_views/assist hunks or serialize).
- queued **108** adds the About global-config link in About
  `host_special_views.c`/tests; 118 owns About as a persistent buffer model/
  link->Dir->bury flow — same About fields/render/link functions expected:
  **hard file conflict with 108**; serialize 108 after/make 118 own buffer
  structure and 108 add its link field/row in a named split.
- queued **109** owns pointer/PRIMARY input+clipboard/prompt paste paths;
  118 owns special-view click/key routing (split `host_input.c`/prompts hunks).
- queued **110** owns Assist footer pin/link geometry/rendering; 118 owns
  special-view lifecycle/render (split `host_assist.c`/`host_input.c`/
  `host_render.c` partial hunks).
- queued **103/105** own VC diff/log service+host VC view/commands/keys; 118
  owns built-in view promotion/ring/About etc (split `host_vc.c`? 118 should
  not edit host_vc internals; split `host_commands.c`/`host_input.c`/
  `host_special_views.c` named sections or serialize).
- queued **115** owns symbol command table A-g default keys in
  `host_commands.c`/`host_input.c`/tests; 118 owns special-view lifecycle
  routing (named split or serialize).
- queued **116** owns Dir row/parent removal/path header in `host_render.c`/
  `host_commands.c`/`host_input.c`; 118 owns built-in buffer promotion/routing
  (split shared files or serialize); **117** owns pane focus top-bar chrome
  in `host_render.c`/`host_internal.h`; split or serialize.
**Doc-only coordination:** README/PROTOCOL/test numbering/host test hunk
merges; lead integrates docs. **Parallel-safe with:** **114** (sample content
and sample-specific tests/README docs disjoint; ensure test hunk coordination),
**098** is a prerequisite not parallel; host active cards require the named
splits above. Preserve existing About/Options/Man/Samples/Buffers/Describe/
Messages/VC behavior, keys/logs/read-only checks, async bounded reads,
prompt/overlay precedence, 075 path policy, dark/light palettes/geometry,
redaction/non-leak, and canonical fixtures. Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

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
