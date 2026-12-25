# 163 — Assist sidebar visibility/width restored across launcher restart

Status: done 2026-12-25 — merged `d8b2e4c` (rebased 5651227/23a4c8a/e032a54 onto 738b423): profile StoreWindow additive assist/assist_width bounded validation + Node store mirror parity, launcher bridge read/save safe 0600 owner-checked seed before host spawn, hidden/auto fallback on absent/invalid, exit-after-ready seeds/loads without overwriting saved state, bridge cleanup, multi-profile/global fallback, no canonical .state/.frame/.trace changes; new focused `tests/189-assist-restart.sh` real launcher+host+service restart evidence (`host_assist_state loaded=1 assist=1 width=26`, visible geometry/PPM, toggle-off, old-state fallback, redaction). Worker gates: go test ./internal/launcher . PASS, profile-store/profile/profile-e2e/trich-check PASS, focused 116/083 + 189 twice PASS, shellcheck PASS, full host blocked by pre-existing 078 no-tab baseline. Lead post-rebase launcher + profile store tests PASS, canonical rebuilt fresh, tiers manifest 189 updated (205/155). Residual: test numbered 189 (163 card title collides with existing 163 test); 157 191 test renumber requested; 078 full host baseline pending 157.
Priority: p1
Area: launcher window-state persistence / profile store / host Assist state bridge
Verified against: main `1ff9bb6` (2026-12-25; planner sync #81; 156 done `419d7ff`, 113 done `bb5e1c0`; in flight 155/157; owner-feedback 161-168 ready; includes merged 107 `0221e7e`, 129/154/160 bases)
Touches: `logic-go/{profile_store.go,profile_store_test.go,internal/launcher/profile_state.go,internal/launcher/service.go,internal/launcher/commands.go if bridge seeding,internal/launcher/launcher_test.go,internal/launcher/global_init_test.go,README.md}`; `host-wayland/{host_assist.c only if bridge load compatibility,host_internal.h if needed,README.md,tests/116-assist-sidebar.sh,tests/083-m8-window-state.sh,new focused launcher persistence test}`; optional `bin/README.md`; no option-schema/theme/benchmark changes; no canonical `.state`/`.frame`/`.trace` changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live; **166** (tilde paths) also edits `logic-go/{current_dir.go,current_dir_test.go,...}` — different Go files, production-disjoint (only docs/test-numbering coordination); merged **156** (`419d7ff`) no-tabs logic baseline preserve-only; **161/162/164/165/167/168** host render/input/prompts/commands production-disjoint (163 owns `host_assist.c` bridge load only if needed + launcher/profile store); **155/157** host input/render/commands production-disjoint; merged **107** baseline preserve-only; merged **113** (`bb5e1c0`) runner baseline preserve-only. **Split required:** if 163 touches `host-wayland/host_assist.c`, it owns only state load/validate bridge keys, not summary/draw/scroll functions; coordinate with any future Assist card. **Doc-only coordination:** README/window-state schema docs/test numbering; lead integrates docs. **Parallel-safe with:** **161**, **162**, **164**, **165**, **166**, **167**, **168** (production files disjoint); merged **113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, 0600/symlink/owner/size safe window-state bridge checks, security/redaction (no raw env/secret values in state/logs), 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner workflow: closing a session with the Assist sidebar open and relaunching should bring the same sidebar back (visibility and width), just like other saved window state. Today the real launcher path drops it, even though the host's own bridge writer/loader supports `assist`/`assist_width`.

## Current state

- Host side already has `trich-window-state/v1` additive keys `"assist":true|false` and `"assist_width":N`: `host_write_window_state()` writes them (`host-wayland/host_platform.c:1799-1810`), `host_assist_state_load()` reads/validates them into `h->assist.enabled/width` (`host_assist.c:4693-4739`), and 116 tests host-only persistence using a single stable `--window-state-file` path. Assist visibility is layout-derived from `enabled` (`host_assist_layout`, `a->visible = 1` when enabled and width fits).
- Real launcher path loses the keys: `logic-go/internal/launcher/service.go` `readBridgeState()` (~1835-2088) parses only width/height/maximized/fullscreen/size_px/theme/options/option_changes and `bridgeState`/`savedWindow`/`logic.StoreWindow` (`logic-go/profile_store.go:66-...`, `profile_state.go:296-321`) have no assist fields; `saveProfileWindowState()` (~2123-2178) never persists Assist. On restart `commands.go:590-606` deletes the bridge file before spawn and `buildHostArgs()` only passes a fresh `--window-state-file` path; nothing seeds the saved bridge state, so `host_assist_state_load()` sees "not found" and Assist is hidden. (Window-state bridge is removed after each exit by `syncWindowStateBridge`/`removeBridgeFile`.)
- Need additive, bounded, validated persistence in profile window store + bridge startup seeding; keep host canonical state untouched and old state files (no assist fields) defaulting hidden/auto.

## Requirements

- Persist Assist `enabled/visible` and requested `width` (0/auto or bounded `HOST_ASSIST_MAX_COLS` range; reject non-int/negative/oversized safely with warning) through the launcher/profile window state on exit when the host bridge reports them; keep the existing host bridge schema additive and backward compatible.
- On startup/restart seed the host bridge file (or equivalent additive host state path) with saved window state including `assist`/`assist_width` after safe 0600/owner checks, so `host_assist_state_load()` restores Assist open/width before first frame; remove/cleanup bridge as today on exit. Explicit `--exit-after-ready`/test modes must not overwrite saved state; old/missing state defaults Assist hidden with auto width; invalid bridge fields warn and fall back without breaking launch.
- Handle toggle/width changes during a session (host already writes bridge on toggle/width; launcher saves final state on exit), launcher restart/auto-restart loop, multi-profile isolation (profile store per profile/global fallback consistent with existing window state/options), and never leak raw paths/env/secrets in state/logs.
- Tests: Go store round-trip/sanitize/migration tests; launcher bridge read/save/seed tests with assist true/false/width/absent/invalid; host/launcher end-to-end test (or extend 116/083) proving toggle Assist on -> exit -> relaunch -> host loads `assist=1` and sidebar visible/width restored; old state fallback.

## Acceptance

- `go test ./internal/launcher ./...` (package tests) PASS; focused `tests/116-assist-sidebar.sh`/`083-m8-window-state.sh`/new test PASS twice; host `make -C host-wayland check` affected tests PASS; `bin/trich-check.sh`/launcher checks PASS if touched; evidence logs for saved state, seeded bridge, `host_assist_state loaded=1 assist=1 width=...`, sidebar visible PPM/geometry after relaunch; no canonical state changes; redaction/non-leak checks pass.
- Report branch, commits, exact commands/results, evidence, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-163"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-163-assist-persist "$WT" main`
  (reuse/reset if it exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Coordinate docs/tests with active 155/156 and sibling cards; keep named ownership.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, log evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
