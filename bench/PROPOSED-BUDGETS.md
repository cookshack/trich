# Performance budgets (M1/M3) — approved initial gates

Approved by the owner on 2026-12-19 as initial gates (DECISIONS.md D12 / Q1);
re-baseline M1 cold/warm/restore on the real display host once M1 runs and
tighten or adjust then. Derived from the M0-T2 baseline in
`results/baseline.json` (2026-12-19, 8-CPU headless container; see
`BASELINE.md` for context and blocked items).

## Proposed targets

| Area | Metric | Proposed budget | Measured baseline / rationale |
| --- | --- | --- | --- |
| M1 cold | native host + minimal logic first present (`--exit-after-ready`, same marker harness), median of 5 runs after 1 warmup, idle host | **≤ 50 ms median, ≤ 80 ms max** | Trivial spawn floor median 6.9 ms; Electron Bred cold Ready median 305 ms (max 521 ms). "Low tens of ms" vision goal; leaves room above the ~7 ms spawn floor for window + shaped text + first frame. |
| M1 loop | incremental host build wall time | **≤ 2.0 s wall, ≤ 4.0 s CPU** per iteration (median of 3 after 1 warmup) | Matches M1 gate "rebuild/test < 2 s"; 8 CPUs should not be saturated. Existing JS `npm run check` reference is 11.2 s wall / 16.4 s CPU / 1113 MiB peak RSS, showing why a small native loop is required. |
| M1 loop | logic/scenario test command wall time | **≤ 1.0 s wall, ≤ 2.0 s CPU** per iteration | Headless deterministic scenarios are intended to be fast feedback; separate from host build so neither hides the other. |
| M1 host load | 3 synthetic parallel jobs (nice 10, 2 s) | **host busy ≤ 60%** on 8 CPUs; **aggregate job RSS ≤ 512 MiB**; interactive cold startup median under load **≤ 2× idle median** | Baseline: host busy 44.9%, aggregate job RSS 253.8 MiB, monitor overhead included; leaves headroom for other owner/agent activity. Cap remains 3 jobs by default. |
| M3 warm | native warm-template start (`native-warm` hook, same first-present marker), median of 5 after 1 warmup | **≤ 15 ms median, ≤ 25 ms max** | Template fork/worker should approach the ~7 ms spawn floor; must be ≥2× faster than the M1 cold median and must never be reported as cold. Re-baseline after M1 host measurements. |
| M3 restore | restored first usable frame with buffers/layout restored | **≤ 100 ms median** | Restore is measured separately from warm/cold; first usable frame should stay bounded well below Electron's cold baseline. |
| M3 restore | full agent/opencode reattach | **≤ 2.0 s median after first frame; must not block first frame** | Socket/docker reattach is asynchronous; measure separately from restored-frame time and record together in the restore result. |
| All | correctness/leakage | No secrets/credentials in snapshots, traces, frames, or restore files; no host stall while 3 agents build/test | Existing project gates; budget checks must not weaken them. |

## Suggested `DECISIONS.md` Q1 text

> Q1 (resolved): Cold native first present ≤ 50 ms median / ≤ 80 ms max;
> incremental host rebuild ≤ 2 s wall / ≤ 4 s CPU and scenario test ≤ 1 s wall;
> M3 warm-template start ≤ 15 ms median / ≤ 25 ms max; restore first usable
> frame ≤ 100 ms and full agent reattach ≤ 2 s without blocking the frame.
> Host load with 3 nice-10 synthetic jobs: ≤ 60% busy on 8 CPUs, aggregate job
> RSS ≤ 512 MiB, interactive cold median ≤ 2× idle. Cold, warm, and restore are
> always reported separately (D9).

## Suggested `STATUS.md` table values

- Startup: cold (Electron baseline) — Ready median 305.0 ms, max 521.0 ms;
  peak RSS median 483.7 MiB (headless container, 5 runs).
- Startup: warm template — blocked (M3 not implemented); budget proposed
  ≤ 15 ms median.
- Startup: restore/reattach — blocked (M3 not implemented); budget proposed
  ≤ 100 ms first frame / ≤ 2 s reattach.
- Rebuild/test loop — native layers not built (blocked); baseline loop runner
  available; reference JS check 11.2 s wall / 16.4 s CPU (not a native target).
- Host CPU/RSS during 3 parallel synthetic jobs — 44.9% busy, 253.8 MiB
  aggregate job RSS, 6.1 s job CPU over 2.07 s wall (nice 10, 8 CPUs).

## Launcher startup (historical todo 029 Node launcher; headless Weston, informational)

> **Superseded for the current Go/declarative launcher by the todo 086
> proposal below.** This table preserves the todo 029/046/056 Node-launcher
> budget and measurements at `89f6584d3`; 085 retired the Node launcher.

Measured by `node bench/bench.mjs launcher` and documented in
`LAUNCHER.md`: daily `trich` spawn → host first `stage ready`, 5 runs
after 1 warmup, isolated temp runtime/work/profile, headless Weston on the
8-vCPU dev container; cold, warm/reuse, and restore reported separately and
direct host startup kept separate (D9). Proposed targets, not gates in
`make check`:

| Area | Metric | Proposed budget | Measured after (todo 029; re-measured clean in todo 046/056 on merged commit `89f6584d3`) |
| --- | --- | --- | --- |
| Launcher startup | cold, warm/reuse, restore end-to-end | **≤ 250 ms median, ≤ 400 ms max** each | 82.5 / 80.9 / 85.6 ms median; 96.7 / 81.4 / 87.7 ms max |
| Launcher fast path (informational) | no-op host freshness check; service probes on reuse; CLI/node startup | build_host median ≤ 25 ms; exactly 1 probe; cli_ready median ≤ 130 ms | build_host 3.9–4.6 ms; 1 probe; cli_ready 38.5–49.6 ms (max 64.2) |

Rationale: Node process startup + CLI/profile module parsing dominates
~38–50 ms; cold Go service start adds ~12 ms and host ready adds ~2–5 ms
(separate host-ready medians 3.1 / 2.5 / 4.0 ms for cold/warm/restore).
Shared-host load spikes are common (measurements recorded loadavg ~2.2–3.0),
so leave headroom while catching regressions of the ~81–86 ms current medians.
The artifacts record clean `meta.gitHead`/`meta.gitStatus` at merged commit
`89f6584d3` reachable from `main`; `check-launcher-provenance.mjs` validates
that provenance and that the measured launcher/bench code matches the commit.
Exact before/after stage tables, raw JSON paths, and residual risks are in
`LAUNCHER.md`.

## Launcher/init startup after Go + declarative switch (owner-ratified 2026-12-23; headless Weston, informational)

Measured by `node bench/init-config-startup.mjs` (clean baseline
Node launcher at `git-archive 6a9050315` vs Go launcher at clean `6f1a8fdae`)
and documented in `INIT-CONFIG.md`: daily launcher spawn → host first
`stage ready`, 5 runs after 1 warmup per cold/warm-reuse/restore, isolated
temp dirs, headless Weston on the shared 8-vCPU container; owner shape is the
actual 22 `go` / 9 `bind` / 10 keyed `place` (no options/commands/roots);
equivalent declarative `init.json` yields the same effective config; 10x large
is 240/260/110/20 + 40 options/8 roots. **Owner-ratified 2026-12-23 as
proposed for opt-in tracking, not gates in `make check` or hooks; revisit and
consider tightening the push after 048 and phase-3 (089–091) settle.**

| Area | Metric | Ratified budget | Measured after (todo 086, clean `6f1a8fdae`; before Node at `6a9050315`) |
| --- | --- | --- | --- |
| Launcher (Go + declarative init) | cold, warm/reuse, restore end-to-end for absent, owner legacy `.mjs`, owner declarative `init.json`, large 10x | **≤ 150 ms median, ≤ 250 ms max** each | after worst median 99.6 ms (owner-declarative restore), worst max 111.8 ms (owner-declarative restore); absent 35.6–51.3 med, owner-legacy 35.0–86.5, declarative 37.0–99.6, large 46.5–85.3; before Node 146.6–245.2 med, max 288.9 |
| Launcher fast path (informational) | Go wrapper/CLI startup (`cli_ready`); profile-store read (`profile_state`); declarative parse/build/persist (`profile_config`); transient config write; steady writes; cold service/host stages | `cli_ready` ≤15 ms; `profile_state` ≤10 ms owner/absent, ≤25 ms large; `profile_config` ≤5 ms absent/legacy, ≤15 ms owner declarative, ≤50 ms large; `profile_config_write` ≤2 ms; zero steady-state profile-store writes; cold `service_ready` ≤30 ms; host ready ≤10 ms | `cli_ready` 0.1–0.4 ms (before 42–63); `profile_state` 0.1–2.9 owner/absent, 7.3–13.9 large (before 84–100); `profile_config` 0.2–0.4 absent/legacy, 2.6–6.5 owner declarative, 26.5–35.5 large (before 1.4–1.6 absent, 12–13.2 owner legacy/declarative, 36.8–41.5 large); `profile_config_write` 0.1–0.2 ms; second launch zero writes all variants (5/5); cold `service_ready` 16.6–17.4 ms; host ready 2.4–5.9 ms |
| Launcher/init provenance | committed `init-config-startup-before/after`, forward artifacts | clean reachable main ancestor (HEAD pre-merge), clean status, loadavg, measured harness code match, path/token/typed audit, fixture counts/parity/legacy warning/zero-write assertions | validated by `check-launcher-provenance.mjs`, `check-perf-provenance.mjs`, `perf-gate-selftest.mjs` (42/42) |

Rationale: 085's provisional ≤60 ms median / ≤120 ms max and ≤2 ms
`profile_config` targets were below fresh measured declarative costs on this
shared container (owner-declarative cold/restore medians 93.8/99.6 ms; stage
`profile_config` 2.6–6.5 ms owner / 26.5–35.5 ms large; large first-write
persistence still only +7 ms owner / +20 ms large versus the old SQLite cliff).
The ratified 150/250 ms end-to-end budget is tightened from the old Node
250/400 ms target, still catches a Node bootstrap return (Node medians
146.6–245.2, max 288.9 in the same run), and leaves headroom for shared-host
marker jitter (our absent cold max 111 ms while stage sum ~29 ms). D12
direct-host budgets remain unchanged (`m5/perf.mjs` standalone pinned CPU-0
PASS: cold first frame 12.100 ms, warm 7.482 ms, restore 20.685 ms; unpinned
standalone warm 22.128 ms failed the unchanged ≤15 ms budget under host load —
recorded raw, no gate change). Revisit/tighten after 048 and phase-3
(089–091) land and are remeasured.

## D12 Go build-loop anchor scope (lead decision, todo 057)

Lead/owner decision recorded 2026-12-22 (todo 057): the default D12 Go
build-loop anchor **remains the package-isolated HTTP/SSE adapter**
(`internal/opencodehttp/opencode_http.go`), and splitting the large root
`logic` service package is **deferred** (serialized behind active logic-go
work, notably todo 075, and a behavior-sensitive refactor). This is an
explicit scope decision, not a silent anchor move: `build-loop.mjs` now
measures and reports **both** the gated adapter anchor and the informational
root-service package (`views.go`) on every run (console, `meta`, `config`,
`commands.go_root_build`, `go_root.d12_reference`), and
`check-build-provenance.mjs` asserts committed artifacts keep the documented
anchor and root reporting. **D12 gate values stay unchanged: ≤2000 ms wall /
≤4000 ms CPU.**

Clean post-split measurement (same command/flags/GOCACHE/temp-snapshot method,
warmup 1 + median of 3, no overrides; `build-loop-current.json` /
`build-loop-032.json`):

| Go incremental source | Role | Median wall / CPU | D12 reference (≤2000/≤4000 ms) |
| --- | --- | ---: | --- |
| `internal/opencodehttp/opencode_http.go` | gated default anchor | 1270 / 2350 ms (1430/2840, 1000/2050, 1270/2350) | **PASS** |
| `views.go` (root service package) | informational, not gated | **4650 / 15680 ms** (4670/15680, 4650/15970, 4480/15380) | above reference, reported |

Rationale: the adapter edit rebuilds only `internal/opencodehttp` + the thin
`cmd/trich-service` command + link and stays inside D12; a root package edit
still recompiles the large root `logic` package and links, exceeding the
reference by ~3.7× wall / ~6.7× CPU. Completing the root split is deferred while
logic-go is actively serialized; the default gate still measures a real
package-isolated Go service path, while always reporting the root number keeps
the gap visible and prevents future anchor movement without an explicit
decision. Copying this scope decision into `DECISIONS.md`/`STATUS.md` is left
to the lead (workers do not edit them).

## Approval notes

- Owner ratified the D9 Go/declarative launcher/init budgets on 2026-12-23 as
  proposed (≤150 ms median / ≤250 ms max end-to-end across absent/owner-legacy/
  owner-declarative/10x large cold/warm/restore; informational stage targets
  above), opt-in tracking only. Revisit the push after 048 and phase-3
  (089–091) settle.
- Approve or adjust the M1 cold target after M0-T3 host spike data exists; the
  50 ms / 80 ms numbers are deliberately consistent with "low tens of ms" and
  should be re-checked on the real display host.
- Approve the M3 warm/restore numbers as initial gates; they are expected to be
  tightened after the first M1/M3 measurements on the daily-driver machine.
- `bench.mjs` is the single measurement protocol for all of the above; keep
  cold, warm, restore, loop, and host-load results in separate sections.

## Test gate tiers — proposed opt-in targets (todo 091; informational)

Proposed for lead tracking, not default `make check`/hooks wall-clock gates:

| Tier | Scope | Proposed target | Measured (merged main with 089/090/091, 8 vCPU, heavy lock) |
| --- | --- | --- | --- |
| fast worker gate | host runner-native fast 65/73, logic-go `--fast` 26/54, m5 `--tier fast` 4/11 | **<=30 s** median/max, stretch lower | **24.75 s** wall PASS on clean `85928272c` (lock_wait 46 ms; loadavg 2.42/2.18/2.09 -> 4.13/2.64/2.25; host 22.85 s / logic 12.20 s / m5 1.59 s concurrent); cold-build first run 32.99 s (build 11.39 s); earlier ff520e6ad 23.08 s |
| full gate | all host 73 (68 feature + 5 top-level), all 54 logic stages, full m5 stages (2 replaced by orchestrator logic/host) | **<=2 min**, stretch <=90 s | **112.09 s** wall PASS on clean `85928272c` (lock_wait 51 ms; logic 38.44 s + host 57.40 s concurrent, m5 53.94 s exclusive; loadavg 3.80/2.60/2.24 -> 3.96/3.14/2.49); <=120 s met, <=90 s stretch limited by host+m5 sequential cost; earlier ff520e6ad 103.24 s |

Coverage-count and timing regression enforcement is opt-in via
`perf-gate.mjs --baseline/--current` on `trich-test-gate/v1` artifacts with
generous env-overridable thresholds (`TRICH_PERF_GATE_PCT`,
`TRICH_PERF_GATE_FLOOR_MS`, `TRICH_PERF_GATE_CPU_FLOOR_MS`,
`TRICH_PERF_GATE_STAGE_PCT`, `TRICH_PERF_GATE_STAGE_FLOOR_MS`); coverage-count
drops and unexpected skips fail structurally. Lock policy: full = exclusive
outer heavy lock; fast = fast-gate lock + shared heavy lock, with `lock_wait_ms`
reported separately.
