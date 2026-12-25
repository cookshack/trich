# 171 — Initial window presentation can look hung/blank until switching GNOME workspaces

Status: in flight: agent/trich-todo-171-initial-window WIP `2d4d49e` (2026-12-25; planner sync #91) — fix xdg configure ack gating and post-map first-expose present (`c5b6820`), add deterministic startup presentation test 200 and GNOME checklist (`2d4d49e`); 172 merged baseline `49c7234`.
Priority: p1
Area: Wayland host startup / first-frame commit-flush-configure/frame-callback presentation / GNOME workspace expose reliability
Verified against: main `c5a31e6` (2026-12-25; planner sync #91; 172 done `49c7234`; in flight 169 WIP `7edba53`, 171 WIP `2d4d49e`; 170 branch pre-created at base `922271a` no WIP; includes merged 155/156/157/161-168 baselines)
Touches: `host-wayland/{host_platform.c (window create/xdg configure ack/first present/damage/flush/frame callbacks/pending resize/first map),wayland-host.c (startup ordering around init_display/wait_configure/buffer_alloc/host_pump_service/first present/event loop),host_internal.h (startup/frame flags if needed),README.md,TEST-COVERAGE.md,new deterministic startup integration/stress test/script if feasible,affected startup/frame tests}`; `host_render.c` only if first-frame redraw/render scheduling requires named hunk (avoid other cards' functions); no logic-go service/PROTOCOL/option-schema/benchmark changes; no benchmark/latency optimization work.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; **169** (in flight WIP `7edba53`) shares `host_render.c` `host_column_indicator_*` only; **170** (in flight/pre-created base `922271a`) shares `host_render.c`/`host_input.c` modeline dir segments only. **Split required:** 171 owns `host_platform.c` startup/xdg configure/first-frame present/damage/flush/frame-callback code and `wayland-host.c` startup ordering (plus any minimal host_render redraw hook if needed, avoiding column/modeline functions); 169 owns column indicator geometry; 170 owns modeline dir segment render/hit/click; **172** merged (`49c7234`) close-x color baseline (including `draw_window_controls` color) preserve-only; coordinate named function/test-hunk ownership or serialize. Merged **157** no-tab host, **162** global keys, **167/168** overlays/close, **028-031/112** startup/latency baselines preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/startup docs; lead integrates docs. **Parallel-safe with:** **169** and **170** if 171 stays in host_platform.c/wayland-host.c and avoids host_render/host_input column/modeline functions; merged **155/156/157/161-168/172** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, roles/capabilities/redaction, 124 palette baseline, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback: on startup the initial window sometimes appears hung/not painted, but switching GNOME workspaces away and back makes the window appear. The initial map/first-frame presentation must reliably show the UI without needing a workspace switch or compositor re-expose, on GNOME/Wayland.

## Current state

- Startup path (`host-wayland/wayland-host.c` ~5880-6010): `host_profile_config_load`/bridge/assist load -> `init_display` (creates xdg surface/toplevel and initial `wl_surface_commit` in `host_platform.c:2944-2958`, configure roundtrip), `wait_configure` -> `buffer_alloc_all` -> layout -> `host_pump_service(h, HOST_SERVICE_WAIT_MS, 1)` -> `present_frame(h, 1, ...)` -> `host_apply_window_flags` -> input enable/bind -> `event_loop`.
- First present (`host_platform.c:3106` `present_frame_impl`): if `!h->mapped` it skips incoming configure dispatch, renders, attaches buffer, uses `wl_surface_damage_buffer` only when `compositor_version >= 4` else `wl_surface_damage`, allocates frame callback, `wl_surface_commit`, `wl_display_flush`, then unconditionally `wl_display_roundtrip` on first present and only afterwards sets `h->mapped = 1`; frame callbacks (`frame_done`) decrement `frame_pending`; later presents skip attach/commit when no frame damage/dirty rows; `present_sync`/event loop gate redraw on `frame_pending` and `redraw_needed`.
- `xdg_surface_configure` acks immediately and sets `configured_acked`; `toplevel_configure` updates size/state and only sets `pending_resize` when `h->mapped && size_changed`; same-size configure/re-expose (e.g. GNOME workspace switch) does not set redraw_needed/resize; `host_dispatch`/flush/roundtrip and compositor frame-callback delivery timing may leave the first frame/pending frame not presented until a later configure/expose/workspace switch. `host_input_enable`/seat binding/flush happen after first present. No deterministic test covers initial surface exposure/first-frame presentation ordering.
- Owner symptom reproduces on real GNOME Wayland: occasional hung/blank first display; switching workspaces away/back shows the window. Need reproduce with startup logs/timings (`info surface=`, `info toplevel_configure`, `frame_pending`, `present_submit`, `first_present`, flush/roundtrip errors) and fix root cause rather than masking.

## Requirements

- Diagnose and fix the initial presentation path so the first frame maps and paints reliably on GNOME/Wayland without requiring workspace switch/re-expose: audit xdg initial commit -> configure -> ack ordering, buffer attach/commit after ack, damage_buffer vs wl_surface_damage compatibility, wl_display_flush/roundtrip ordering and blocking, first-frame frame callbacks/frame_pending gating, `mapped`/`configured` flag timing, pending resize/first configure, post-map redraw/damage scheduling, and seat/input binding flush timing.
- Ensure a deterministic post-map presentation/redraw path (e.g. correct initial commit/flush order and/or explicit first-expose/frame-done redraw/re-damage/re-commit) so the initial frame cannot remain invisible until an external expose/workspace switch; preserve first-frame `info surface=`/timing marks/log sequence, window flags/maximize/fullscreen, resize/frame pacing, async scroll pipeline, and headless/scenario/exit-after-ready tests.
- Add deterministic regression coverage where headless Wayland fixtures can simulate configure/frame-callback/damage/expose ordering (or a focused stress/launch test asserting first commit/attach/flush/mapped/PPM/first-present logs and no stuck `frame_pending`); document a real GNOME repro/verification checklist (repeat launches, workspace switch check) and log evidence (bounded/safe, no token/secret leak).
- Avoid benchmark/latency optimization scope: correctness/reliability of initial display only; preserve 028/029/030/031/112 timing contracts/budgets unless a fix changes measured numbers (report).

## Acceptance

- New deterministic startup/presentation test/stress PASS twice; affected host tests/tests 083/window-state/startup/headless/scenario/test-headless and host-unit PASS; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); evidence logs showing first attach/commit/flush/roundtrip/configure/frame callback/present order and a post-map redraw/commit guarantee; report real GNOME verification steps/results, branch/commits, exact commands, residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-171"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-171-initial-window "$WT" main`
  (reuse/reset if exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_platform/host_render splits vs 169/170/172 if launched together; coordinate with lead. Reproduce/diagnose first, keep changes bounded to startup present correctness.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, startup logs/PPM evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #90 (merged to main).
