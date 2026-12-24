# 048 — Make Trich-style per-buffer Code containers the default and wire host mount selection

Status: done: merged `f43c8e240` (rebased cleanly onto main; 3 original WIP commits preserved as `8cf181602`/`34b646b6e`/`f43c8e240`): Go default supervisor resolution + mount defaults/value/create_mode, host Code-new mount checklist + `129-code-mounts.sh`, launcher/default-supervisor checks, docs and legacy expectation updates. Gate on rebased branch: `go test ./...` PASS, per-buffer-container-check PASS, focused 129 x2 PASS, 101 x2 PASS; worker evidence logic 54/54 PASS, `trich-check.sh` ALL PASS. Full host check on old base hit pre-existing unrelated flaky 113/123/122; lead gate on merged main pending. Real Docker/provider M5-T5 remains owner/host blocked.
Priority: p1
Area: launcher/Go service container default + host Code-new mount selection UI
Verified against: main `43953c0c6` (2026-12-23; merged 033/082/075/088/083/084/085 `fdbc7a512`/086 `148865b85`/092 via 086; 048 active WIP `3ada77847` base `148865b85`; 094/089/090/095/096 ready; 043/057 merged)
Touches:
`logic-go/{container_supervisor.go,container_manager.go,view_ops.go,main.go,README.md,per-buffer-container-check.mjs,container_mount_test.go,test.sh}`,
`bin/{trich,trich-check.sh,README.md,trich-opencode.mjs}`
(if candidate/default fields need fixing), and
`host-wayland/{host_internal.h,host_prompts.c,host_commands.c,host_input.c,host_render.c,host_special_views.c,wayland-host.c,README.md,tests/*}`
for the Code-new mount checklist. No profile/opt-store changes.
Conflicts: **Hard deps:** none (075/033/082/083/084/085/086 are merged baselines).
**Hard file conflicts:** active 048 touches the host/logic-go/launcher files in `Touches`; cards that must edit the same files (087 host prompts/input/render/commands/tests, 089 host tests/README/Makefile, 090/094/095/096 logic-go/test.sh, README, bin wrapper/launcher files, 059/066-070/076-078 host/logic files) must wait for 048 to merge or get an explicit file split.
**Doc-only coordination:** shared host/logic-go/bin README wording and bench/docs references with 089/090/093/094/095/096 — not a launch blocker; lead integrates shared docs at merge.
Keep container mount selection (D25), server candidate/ro metadata, mount-ref/restore rules, and token/secret redaction intact. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner request / why

Owner tried the native Code UI, got `no opencode adapter configured for this
context`, and asked whether the agreed **Trich-style** model — agent running in
a container with access to specific dirs only — still exists or was lost. It
exists in the Dec-20 M8 backend/tooling (see D5/D6/D18, `DECISIONS.md`; commits
`3c9f8c3cc`, `c5174add1`, `78c34f74f`, `b63866607`, `52f0d642c`, `66abec418`,
`a9ef87ebf`, `3e92eb880`, `4201cf309`), but it is not wired into the normal
launch/host path, so the owner fell into the older static external-server path
(`--opencode-url`). This card makes the container/mount-selection path the
default Code flow and records it in D25.

Current state (verified on `d61bf5528`):

- **Implemented backend:** `bin/trich-opencode` supports per-buffer
  containers (`ensure`/`resume`/`candidates`/`prune`/`status`/`stop`, mount
  selection via `--selected`/`--extra-json`, private data/auth/config mounts);
  `trich-mounts.mjs` mirrors Electron `js/main-code-mounts.mjs` candidates
  (`code.mounts.extra` + builtins with `ro`/`value` and `defaultSelection`).
  Go `container_manager.go` + `container_supervisor.go` implement
  `code-mounts`, per-buffer `code-session create/close/attach`, dynamic
  `buf-<id>` adapters, mount validation/refs/hash, restore resume, and
  container stop; launcher reads profile `code.mounts.extra` into
  `opencode-mounts-extra.json` (`--opencode-mounts-extra`).
- **Activation gap (service/launcher):** `view_ops.go`
  `handleCodeSessionOp` chooses per-buffer container create (`wantDynamic`)
  only when no adapter selector was given, no static adapter is configured,
  and the supervisor is available. `container_supervisor.go`
  `resolveExecutableCandidates("trich-opencode")` only checks
  `filepath.Join(dir, "..", "bin", "trich-opencode")` relative to
  `os.Executable()`: the wrapper execs `logic-go/.build/trich-service`, so
  that resolves to `logic-go/bin/trich-opencode` (missing); the
  real helper is `bin/trich-opencode` (`../..`). `trich`
  only forwards `--opencode-supervisor` when explicitly supplied, and normal
  `PATH` has no `trich-opencode`. Thus a plain `./bin/trich`
  normally has no supervisor and never uses per-buffer containers.
  (`resolveMountsHelper` already checks both `..` and `../..`.)
- **Mount metadata/default gap:** `trich-opencode candidates --json` returns
  `candidates:[{path,label,ro,value}]` and `defaultSelection`; Go
  `mountCandidate`/`parseCandidateRaw` drops `value`, and `code-mounts`
  returns `candidates:[{path,label,ro}], defaults:[]` (tests currently assert
  `defaults.length === 0` and omitted-mount create yields `mounts_count:0`).
  Trich's starting-mount rule is candidates with `value != 0` start checked;
  `value:0` extras are offered but unticked.
- **Host gap:** `C-x n`/`new code session` opens the `code-new` prompt; submit
  in `host_prompts.c` and direct `host_cmd_code` in `host_commands.c` send
  `{"action":"create","title":...,"agent":...}` only. Host has no
  `code-mounts` request, candidate storage/toggle UI, or `mounts`/`work`
  fields on create. No mount-selection prompt exists in `host_prompts.c`/
  `host_render.c`/`host_input.c`.
- Static `--opencode-url`/fixture/manifest adapters remain supported as the
  explicit manual/test fallback (the older external-server model); container
  create must win for normal `code`/`C-x n` when no static adapter is
  explicitly configured.

## Requirements

1. **Default supervisor discovery/wiring (launcher + service):**
   - Fix Go supervisor lookup so a normal repo build automatically finds
     `bin/trich-opencode` from `.build/trich-service` (check the
     `../../bin` sibling like mounts-helper, keeping safe regular/no-symlink/
     executable verification); explicit `--opencode-supervisor` and
     `TRICH_OPENCODE_SUPERVISOR` still win. Optionally have `trich`
     resolve/pass the default helper path explicitly if needed for live reuse
     identity; either way plain `./bin/trich` on a host
     with Docker/Podman + `opencode-bred` image must make Code sessions use
     per-buffer containers without extra flags. Keep `--opencode-url`/fixture
     explicit precedence intact (docs: static server is manual/test fallback).
   - Do not silently fall back to static/no-adapter on container supervisor
     failure: surface structured `supervisor_unavailable`/`container_error`
     with no mutation (existing safety rules). Update `doctor`/status
     readiness to report supervisor helper presence/resolution (no secrets/
     values) and document default resolution + restart requirement for
     services started before the fix (launcher auto-upgrade/reuse must not
     confuse default resolution with explicit-flag mismatch).
   - Verify explicit `container: true` create still works and is refused when
     supervisor unavailable; preserve `code-mounts` read-only role/bounds/no-
     mutation behavior.

2. **Trich starting-mount semantics + candidate metadata:**
   - Carry candidate `value` (and `defaultSelection`) from trich-mounts/
     trich-opencode through Go `mountCandidate`/`code-mounts` (additive fields;
     keep existing `path`/`label`/`ro`/`work` fields/order compatible where
     possible). `code-mounts` must report whether default create will use the
     per-buffer container path (e.g. additive `create_mode`/`container` flag)
     so the host only shows the mount checklist for container-backed creates,
     not static adapters.
   - `code-session create` with `mounts` omitted/null selects the default
     candidates (`value != 0`, excluding workspace; still validated by server
     candidate list/ro metadata); explicit `mounts: []` selects none, and an
     explicit subset selects exactly that subset. Forged `ro` flags remain
     ignored (server metadata wins); mount-selection/ro/mount-ref/restore rules
     stay intact. Per owner direction 075, do not add or preserve app-level
     workspace path-confinement rejections; container mount selection (D25)
     remains the isolation control. Update `per-buffer-container-check.mjs`
     expectations and
     add cases for value 0/1 defaults, omitted vs empty vs subset, and
     restore/resume with default mounts.

3. **Host `code-new` mount checklist:**
   - When creating via the container path, fetch `code-mounts` candidates for
     the workspace and show a compact checklist in the `C-x n`/`new code
     session` prompt (and `code` direct-create path as appropriate):
     label/path rows (`~/...` labels, bounded/truncated), checked state from
     defaults/value, read-only marker for `ro`, navigation keys (arrows/j/k,
     Home/End/Page), Space/toggle key, title input remains editable, Enter
     confirms and creates with explicit selected `mounts` (+ title/agent/model
     defaults), Escape cancels with no request/container/state mutation. Clean
     visible UI (no debug prefixes), light/dark/scale/PPM parity, pointer/row
     click if practical. Preserve existing `code-new` behavior/scripts when a
     static adapter is configured or no candidates are available.
   - Handle `code-mounts` failure/empty candidates clearly without leaking
     values: do not create a container with silent wrong mounts; keep the
     prompt open/visible error or structured Yell, no state change. Long
     lists bounded/scrollable; never log candidate/selected paths beyond
     safe bounded logs if existing convention logs paths, never secrets.
   - Add deterministic script/command hooks for tests (e.g. `code-new` prompt
     mount list/toggle/select/confirm/cancel or `code-mounts` script step) and
     update command registry/describe-key/README. Ensure existing host tests
     that script `code-new title` with a static/fixture service still pass
     (or explicitly go through the container/mount fixture path).

4. **Tests / docs:**
   - Go: `per-buffer-container-check.mjs`, `container_mount_test.go`,
     `logic-go/test.sh`; add default supervisor resolution unit/check (temp
     helper layout mirroring `.build/../..`, explicit override precedence,
     invalid/symlink helper refusal) and default-mount cases above.
   - Launcher: `trich-check.sh` covers default launch/status/doctor
     resolution and reuse/restart behavior, static adapter precedence,
     token/secret non-leak; keep 029 fast-path/timing checks.
   - Host headless Weston (focused feature script twice + full
     `make -C host-wayland check` once): mount checklist
     render/navigation/toggle/confirm/cancel, defaults (value 0/1), ro marker,
     explicit selected mounts sent in `code-session` request, static/no-
     container fallback, error UX, PPM/theme/scale/partial redraw, logs
     non-leak, script hooks. Use existing fake supervisor/mounts fixture
     pattern from `per-buffer-container-check.mjs` where real Docker is not
     available (do not claim real container validation; M5-T5 remains host
     blocked).
   - Update `logic-go/README.md` (container_manager/supervisor and mount
     selection are currently under-documented), `bin/README.md` (default
     supervisor, `--opencode-url` as fallback), and `host-wayland/README.md`
     (Code-new checklist/keys/scripts).

## Acceptance

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  PASS (includes `per-buffer-container-check.mjs`).
- `bin/trich-check.sh` PASS.
- Focused host script(s) PASS twice; `make -C host-wayland check`
  PASS once (report runner timing/JSON path).
- Report branch, commit hash, exact commands/results, default-resolution
  evidence, mount default/selection/forged-ro cases, PPM/log non-leak
  evidence, and residual limitations (real Docker/provider validation remains
  M5-T5 owner/host blocked).

## Branch progress (WIP `3ada77847`, 2026-12-23)

- `f30bb97a5`: adds Go launcher `internal/launcher/supervisor.go` default supervisor candidate/readiness (`.build/../../bin/trich-opencode` relative to trich tree, explicit flag/env precedence, safe-helper validation, symlink/unavailable diagnostics), status/doctor supervisor reporting and `--opencode-supervisor` forwarding only for valid explicit/default (env suppresses forwarding/default; invalid default not forwarded); service-side `container_supervisor.go` executable candidate resolution and explicit broken-default failure; `container_manager.go` mount candidate `value` normalization (omitted=1, `value:0` unticked, invalid rejected), `parseRequestedMounts` omitted/null -> default candidates `value != 0` while explicit list subsets/ro preserved, `create_mode` container/unavailable; `container_mount_test.go` + `internal/launcher/launcher_test.go` coverage (default/env/flag/symlink supervisor, service args, mount defaults); expanded `per-buffer-container-check.mjs` (default layout supervisor discovery/capabilities/code-mounts/ensure injection/refusal, explicit override, candidate keys/defaults/create_mode, default-mount create counts, 075 symlink work).
- `ff00a4f70`: host Wayland Code-new mount checklist (window-only bounded state in `host_internal.h`, read-only `code-mounts` service request/response parsing in `service-client.c/.h`, checklist overlay/render/pointer/keyboard navigation/toggle/focus in `host_prompts.c`/`host_render.c`/`host_platform.c`/`host_input.c`/`host_commands.c`/`wayland-host.c`, `C-x n`/`code-mounts open|list|status|confirm|toggle|focus` script hooks, plain static/no-`code-containers` fallback, sanitized count-only logs); `tests/129-code-mounts.sh` headless coverage + `tests/101-messages.sh` update; `bin/trich-check.sh` default supervisor discovery/status/JSON/doctor/reuse-mismatch checks; bin/logic-go/host README docs.
- `3ada77847`: updates legacy no-adapter/code-mounts expectations for the new default-container behavior—`agent-cli/semantic-demo.mjs` expects candidate `value` field, defaults populated, `create_mode=unavailable`/`container=false` when no supervisor; `logic-go/code-session-check.mjs` passes an explicit missing `--opencode-supervisor` and expects `supervisor_unavailable` (not `code_unavailable`) with no state mutation; `host-wayland/tests/101-messages.sh` escapes regex metacharacters in supervisor_unavailable yell/status/messages expectations.
- Remaining: run full focused/Go/bin-check/host validation (129 + full host as feasible), fix any failures, final report; real Docker/provider M5-T5 remains owner/host blocked; serialize host test/docs overlap with queued 089/087 and logic-go/launcher overlap with ready 095/096/094/queued 090.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-048"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-048-container-default "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
