# 135 — Logic-go Docker container service backend (`docker` list/details/stop contract)

Status: done 2026-12-25 — merged `e8320ea` (rebased WIP `b7ce3dc`+`d0364ce`+`e8320ea` onto 607e3f5): logic-go additive `docker` service backend with bounded off-loop async jobs (max 4) and exact argv-only runtime calls for list (`ps --no-trunc --format ...`), details (`ps --filter id=<ref> ...`), optional `cancel`, and stop contract/validation; stop deliberately deferred per owner-destructive-action gate as structured `capability_denied`/`policy:deferred`/`reason:owner_approval_required`/`stop_enabled:false`/`read_only:true`/`no_mutation:true` (no runtime process); strict container ref validation/injection denial, timeout/cancel/shutdown process-group kill, filtered non-secret child env, stdout 256KiB/stderr 8KiB caps/row/column sanitization/redaction, runtime auto docker→podman fallback/explicit no-fallback, runtime_unavailable/docker_unavailable/invalid_container/not_found/capability_denied/event_failed errors with no mutation/seq, capability/hello negotiation host-window only (roles/agent denied), no restore/state/log leaks; `docker.go`/`docker_test.go`/`docker-check.mjs`/fixtures/CONTRACT.md+contract-samples.jsonl/PROTOCOL/README + stage 61; gates: `TestDocker` PASS, `go test ./cmd/... ./internal/...` PASS, focused stage 61 `docker-check: PASS` twice, full `logic-go/test.sh --jobs 2` PASS 61/61 wall 86.371s; merged ff-only onto 607e3f5, canonical host/Go rebuilt, `bin/trich-build --check` fresh; bench/tiers refreshed for stage 61 (185 full/136 fast; host 105/113). Residual: stop deferred until owner approves destructive container-stop policy; no real Docker/podman smoke in container (fake runtime fixtures).
Priority: p1
Area: logic-go new Docker container service backend / runtime exec / capability+role security / PROTOCOL contract / fixtures+checks
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{docker.go or new docker_*.go,docker_*_test.go,service.go if op handlers/service state,cmd/trich-service/main.go if runtime flags,PROTOCOL.md,README.md,docker-check.mjs or check script,fixtures/docker/*,test.sh/test numbering only if stage added}`;
no host-wayland production edits (host UI slice is companion **136**); no launcher/bench/option-schema/theme-engine changes except existing runtime flags passthrough if need documented; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none — 135 (logic-go service slice) and **136** (host UI slice) are independently launchable split slices sharing additive `docker` op contract (list/details/stop actions/fields/errors/capability); lead integrates both for end-to-end Docker command. **Hard file conflicts:** none active; merged **048** default container supervisor/mounts, **097** tini, **074** container tests, **062/063** process attribution/safe-actions policy, **075** path policy, **112/064/070/124/127/106** are preserve-only baselines. **Split required (named sections):** live **098** owns view-kind/ring/service handlers in `service.go`/PROTOCOL/README; 135 owns additive `docker` op handler/service backend in new files plus named service.go dispatch hook; named function/hunk split or serialize; live **130** Dir viewport, **132** Markdown disk state, **103/105** VC handlers share `service.go`/PROTOCOL/test.sh only by registration/docs — 135 new docker.go/handler hunk named split; **107** core/editkeys disjoint; host cards **128/129/131/133/134/136/137** production-disjoint (136 additive contract coordination); **113** runner config docs/test numbering only. **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/checks/docs; lead integrates docs. **Parallel-safe with:** **136** (host production disjoint contract), **098** with named service.go dispatch hook/PROTOCOL split or serialize, **130/132** with named service.go/PROTOCOL split or serialize, host cards 128/129/131/133/134/137 production disjoint, **113** (runner production files disjoint; docs/test-numbering only). New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical additive PROTOCOL/restore/v0 contracts, 075 path-attempt policy, role/capability checks, secret/token/path/content non-leak, no shell injection/argv-only bounded exec, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing breds Docker cmd". Bred
`ext/docker/docker.mjs` runs argv-only `docker ps --no-trunc --format`/
`docker ps --filter id=`/`docker stop` and renders Docker Containers/Details
BUFFERS managed by host UI (card 136). Native keeps the Go service responsible
for execution/container discovery; this slice adds the bounded, secure
service backend contract for container list/details/stop so the host never
spawns docker/shell directly.

## Current state

- Bred Docker extension (`~/src/bred/ext/docker/docker.mjs`): commands
  `docker` (open/reuse `Docker Containers` view), `docker details` (click
  row), `refresh docker` (key `g`), `stop container` (key `s`/stop icon),
  `show details` (Enter), `show details other pane` (o). It runs:
  `docker ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'`,
  details `docker ps --no-trunc --filter id=<id> --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}\t{{.CreatedAt}}\t{{.Command}}'`,
  and `docker stop <id>`; formats ID 12-char, name, image short sha256,
  row `⏹` stop action, details labels ID/Name/Image/Status/Ports/Created/
  Command. It assumes `docker` on PATH via shell.runToString.
- Native service/launcher already manage per-buffer Code containers via
  `logic-go/{container_manager.go,container_supervisor.go,internal/launcher}`,
  with `--opencode-runtime-kind auto|docker|podman`, `--opencode-image`,
  docker/podman argv-only launch, doctor readiness checks, filtered env,
  timeouts/cleanup and mount security; there is **no** general `docker`
  container listing/details/stop service op, no host command/view (host UI
  owned by 136), and no `docker` PROTOCOL op. Existing security patterns:
  process ops 058/062/063 capability/role/visibility + safe-actions policy,
  container mounts/roles/token/path redaction, bounded async exec/cancel off
  serialized loop.
- Tests use fake docker/podman shims (`bin/trich-check.sh`,
  `bin/trich-opencode-check.sh`, `logic-go/per-buffer-container-check.mjs`)
  to validate argv/redaction without real Docker; new docker backend should
  similarly use deterministic fake runtime/fixture tests.

## Requirements

- Add additive `docker` service op/handler (new file `logic-go/docker.go`
  or equivalent, registered in service dispatch/version/capabilities/hello
  safely additive; PROTOCOL.md): actions `list` (default), `details` (safe
  bounded container id/ref), `stop` (safe container id/ref, edit/command role
  + explicit host-window action capability/policy per existing 063 safe-
  actions/owner decision; if owner policy not yet approved for destructive
  container stop, make stop structured `capability_denied`/deferred with no
  mutation and document lead/owner gate, while list/details work), optional
  refresh/timeout/cancel semantics. Use configured runtime kind (auto default
  docker→podman fallback if existing launcher/service config; explicit
  runtime validation), argv-only exec (`docker/podman ps --no-trunc --format`,
  details `--filter id=<validated-id>`, stop `<validated-id>`), filtered env,
  no shell, no user-supplied arbitrary docker args/filters/format, bounded
  timeout/process-group kill/cancel, bounded output/rows/column bytes, off
  serialized loop with bounded job cap, structured errors
  (`runtime_unavailable`, `docker_unavailable`, `invalid_request`,
  `invalid_container`, `not_found`, `stop_failed`, `capability_denied`,
  etc) and no mutation/seq on errors. Validate id/ref chars/length strictly
  to prevent argument injection; never log/return secrets, env, tokens,
  container environment, raw command/ports? (Bred shows Command/Ports in
  details; sanitize/truncate/bound, never secrets/tokens/credentials, no raw
  file contents). List fields id/name/image/status/ports/created/command
  bounded/sanitized per Bred details; Bred list includes ID/Name/Image;
  details ID/Name/Image/Status/Ports/CreatedAt/Command; allow image short
  sha256 formatting host-side or service fields; deterministic ordering.
  Capabilities/roles: host/command edit can list/details/stop (if approved);
  read-only maybe list/details allowed or denied per existing security
  baseline—choose consistent explicit PROTOCOL rule; agent/container clients
  denied host-wide container data by default per 058/063 security boundary
  unless lead approves additive capability; token/secret/token path
  redaction preserved; no restore persistence of container data.
- Optional runtime flags passthrough (`--docker-runtime-kind` or reuse
  existing service opencode runtime kind/auto) with safe parsing and docs;
  no dependency on real Docker in tests; deterministic fixture/fake runtime
  script/logs to assert exact argv/no shell/filtered env/timeout/cancel/
  redaction/truncation/role denials.
- Add `docker` check script/fixtures/Go tests in logic-go test suite
  (auto-discovered Go tests preferred; add stage/check docs if needed
  doc-only test.sh numbering coordination), update PROTOCOL/README docs
  (contract, security, roles, errors, bounds, examples; no secrets), verify
  `go test . ./cmd/... ./internal/...` PASS and logic-go test.sh focused/full
  PASS; coordinate host 136 additive contract fields/capabilities.
- Non-negotiables: preserve C host + Go logic service split, canonical
  additive contracts/v0, 075 path policy, roles/capabilities/redaction,
  existing container supervisor/mounts/launcher behavior, no shell/argv-only,
  no LEDGER/STATUS/DECISIONS edits.

## Acceptance

- Targeted Go tests (fake runtime fixtures: list/details/stop argv exact,
  filter validation/injection denial, stdout/stderr caps/truncation, timeout/
  cancel/process-group cleanup, runtime unavailable/fallback, role/
  capability denials, redaction/no secret/log content, no restore/state
  mutation) PASS; `go test . ./cmd/... ./internal/...` PASS; focused docker
  check/script PASS twice; full `logic-go/test.sh` (supported jobs) PASS once.
- Contract JSON/log samples for list/details/stop errors/denials, no secrets/
  tokens/env/raw content; PROTOCOL/README docs; host 136 contract note;
  existing per-buffer/container/launcher checks unchanged/green.
- Report branch, commit hash(es), exact commands/results, JSON/log evidence,
  docs updates, residual limitations (real Docker opt-in smoke if available
  documented separately). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-135"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-135-docker-backend "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit host-wayland production (136
  owns Docker UI). Respect named `service.go`/PROTOCOL splits with 098/130/132
  if active; coordinate contract with 136.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, JSON/log evidence, residual risks.
