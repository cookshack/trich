# Launcher startup baseline and fast path (todo 029, historical Node launcher)

> **Status note (todo 086):** sections below preserve the historical todo
> 029/046/056 measurements of the retired Node launcher at `89f6584d3`.
> Todo 083/084 replaced init/store with declarative JSON + JSON store, and
> todo 085 retired the JS launcher: the daily `bin/trich` is
> now a thin POSIX no-Node wrapper exec'ing Go `.build/trich`. The
> launcher/profile-init before/after measurements after that switch, corrected
> owner-shape fixtures, component breakdown and updated D9 proposal are in
> `INIT-CONFIG.md` and `PROPOSED-BUDGETS.md`. Historical artifacts are preserved
> untouched; `check-launcher-provenance.mjs` verifies their recorded commits
> contain the Node-launcher era while validating the new Go/declarative
> `init-config-startup-before/after` artifacts against current measured code.

Historical todo 029 report:

This report measures the daily `bin/trich` path end to end:
process spawn → host first `stage ready` line, with the launcher's
`TRICH_NATIVE_TIMING=1` stage breakdown. Cold, warm/reuse, and restore are
reported separately (D9), and the direct `trich-host --exit-after-ready`
result is kept separate as the host-only reference. Results are committed at:

- `results/launcher-029-before.json` — pre-029 `trich` and
  `trich-profile.mjs` from main `5df10771c` in the documented sandbox below
- `results/launcher-029-after.json` — current launcher on the clean checkout
  measured at merged main commit
  `89f6584d378b2bf7fdc84267883f6654ec335736`

Both artifacts were produced from a clean checkout of that merged commit
(`meta.gitHead` is `89f6584d378b2bf7fdc84267883f6654ec335736` for both files,
reachable from `main`, and `meta.gitStatus` is `clean`), in chronological order
(before `2026-12-22T11:25:51Z`, after `2026-12-22T11:26:29Z`). The harness
records the measured launcher variant in `meta.launcherVariant` and in each
section's `config.launcher` (`{ variant, path }`): `baseline-5df10771c` for the
before run and `current` at `bin/trich` for the after run.
`direct_host.config.binary` is the repo-relative
`host-wayland/trich-host`; committed results contain no absolute
worktree/tool paths, and no runtime token appears anywhere in the JSON.

Both runs used the same prebuilt host and service binaries built from that
clean checkout (the sandbox symlinks its `host-wayland`, `slice`, `syntax`, and
`logic-go` trees), isolated temp runtime/work/profile directories per
scenario, and headless Weston (`weston --backend=headless-backend.so`). The
merged realpath/syntax archive fix is `242ef21c7` and is part of the current
launcher; the baseline sandbox uses the `5df10771c` launcher/profile pair
exactly as reproduced below, with the measured commit's
`trich-profile-config.mjs`/`trich-init.mjs`/`trich-session` helpers, so no dirty
worktree or uncommitted realpath patch is involved in either run. The
benchmark records host loadavg, CPU model, kernel, Node version, git head,
status, and launcher variant in each JSON.

Validate the committed provenance after checkout (reachable merged commit,
clean status, chronological timestamps, variants, path-free JSON, and that the
measured bench/launcher code still matches the recorded commit):

```sh
node bench/check-launcher-provenance.mjs
```

## Reproduce

After building the host/service (`make -C host-wayland` and
`make -C logic-go build`, or a checkout where they are current), run
from a clean checkout of the merged commit you want recorded (so
`meta.gitHead` is reachable from `main` and `meta.gitStatus` is `clean`):

```sh
node bench/bench.mjs launcher --runs 5 --warmup 1 \
  --json bench/results/launcher-029-after.json
```

The baseline result used the old `trich` and `trich-profile.mjs` from
`5df10771c` in a temp sandbox, with symlinks to the same host/slice/syntax/
logic-go trees and the worktree profile-config/init/session helpers. The
`--launcher-label` records that variant in `meta.launcherVariant` and
`config.launcher.variant`:

```sh
BASE=/tmp/opencode/baseline-029
WT=$PWD
mkdir -p "$BASE/bin"
git show 5df10771c:bin/trich > "$BASE/bin/trich"
git show 5df10771c:bin/trich-profile.mjs > "$BASE/bin/trich-profile.mjs"
chmod +x "$BASE/bin/trich"
cp bin/{trich-profile-config.mjs,trich-init.mjs,trich-session,trich-session.mjs} \
  "$BASE/bin/"
for d in host-wayland slice syntax logic-go; do
  ln -s "$WT/$d" "$BASE/$d"
done
node bench/bench.mjs launcher --runs 5 --warmup 1 \
  --launcher "$BASE/bin/trich" \
  --launcher-label baseline-5df10771c \
  --json bench/results/launcher-029-before.json
```

Direct host reference (separate target, D9):

```sh
node bench/bench.mjs startup --target native --runs 5 --warmup 1
```

## Baseline vs after (5 runs after 1 warmup, headless Weston)

| Scenario | Before median / max | After median / max | Delta median |
| --- | ---: | ---: | ---: |
| Direct host ready (`trich-host`, separate) | 31.7 / 35.6 ms | 35.4 / 38.1 ms | noise |
| Launcher cold (fresh runtime/service) | 84.7 / 87.6 ms | 82.5 / 96.7 ms | -2.2 ms |
| Launcher warm/reuse (existing service) | 87.5 / 88.3 ms | 80.9 / 81.4 ms | -6.6 ms |
| Launcher restore (saved restore file) | 90.9 / 104.0 ms | 85.6 / 87.7 ms | -5.3 ms\* |

\* The before and after runs were taken on the same clean checkout at merged
commit `89f6584d3` with other agents sharing the host (loadavg ~2.2–3.0 on
8 vCPUs; other active agent jobs caused one discarded after-run outlier pass
before the clean rerun recorded here). The before/after deltas are within
shared-host noise: the current launcher's Makefile-derived freshness check adds
~2–3 ms to `build_host`, while Node/module parse and profile-state timing moved
in its favour on this run. Absolute numbers are for relative tracking and noisy
outliers belong to the host, not the launcher.

Host ready ms (separate host-only marker within the launcher runs):
before/after medians were 3.0/3.1 ms cold, 3.2/2.5 ms warm, and 4.7/4.0 ms
restore. The direct-host ready median was 31.7 ms before and 35.4 ms after
(separate headless Weston start; D9 keeps this boundary separate).

## Per-stage breakdown (median delta ms / cumulative median ms)

Cold:

| Stage | Before delta | After delta | Before cum | After cum |
| --- | ---: | ---: | ---: | ---: |
| `cli_ready` (Node start + imports/parse) | 56.0 | 49.6 | 56.0 | 49.6 |
| `wayland_check` | 0.6 | 0.6 | 56.6 | 50.2 |
| `build_host` (Makefile-derived freshness, no-op) | 1.6 | 4.6 | 58.2 | 54.9 |
| `profile_state` (one store open/listOpt) | 1.9 | 2.6 | 60.2 | 57.5 |
| `mounts_config` | 0.1 | 0.1 | 60.3 | 57.6 |
| `service_probe` | 0.1 | 0.0 | 60.4 | 57.6 |
| `service_preflight` | 1.2 | 1.2 | 61.7 | 58.8 |
| `runtime_prepare` | 0.2 | 0.2 | 61.9 | 59.0 |
| `profile_config` | 0.5 | 0.6 | 62.4 | 59.6 |
| `service_ready` (service start) | 11.8 | 11.6 | 74.2 | 71.5 |
| `profile_config_write` | 0.1 | 0.1 | 74.3 | 71.6 |
| `host_spawn` | 0.1 | 0.1 | 74.4 | 71.7 |
| `host_exit` (after ready; not spawn→frame) | 7.7 | 8.2 | 82.2 | 79.5 |

Warm/reuse:

| Stage | Before delta | After delta | Before cum | After cum |
| --- | ---: | ---: | ---: | ---: |
| `cli_ready` | 52.5 | 38.5 | 52.5 | 38.5 |
| `wayland_check` | 0.7 | 0.6 | 53.2 | 39.1 |
| `build_host` (no-op) | 2.0 | 3.9 | 55.2 | 43.0 |
| `profile_state` | 2.3 | 3.2 | 57.5 | 46.2 |
| `mounts_config` | 0.1 | 0.1 | 57.7 | 46.3 |
| `service_probe` (single health probe) | 2.9 | 1.4 | 60.5 | 47.7 |
| `service_preflight` (skipped on reuse) | 0.0 | 0.0 | 60.6 | 47.7 |
| `runtime_prepare` | 0.1 | 0.1 | 60.7 | 47.8 |
| `profile_config` | 0.6 | 0.5 | 61.3 | 48.3 |
| `service_ready` (reuse attach) | 1.6 | 1.2 | 62.8 | 49.5 |
| `profile_config_write` | 0.1 | 0.0 | 62.9 | 49.5 |
| `host_spawn` | 0.2 | 0.1 | 63.1 | 49.7 |
| `host_exit` (after ready) | 10.6 | 8.4 | 73.1 | 58.4 |

Restore (stage deltas before → after): `cli_ready` 58.6 → 43.8,
`build_host` 1.7 → 4.2, `profile_state` 2.0 → 2.6, `service_ready` 12.3 →
11.9, `host_exit` 9.9 → 8.8; other stages ≤1.3 ms. `host_spawn` cumulative
median was 77.7 ms before vs 65.1 ms after.

## What changed

- `trich-profile.mjs` lazy-loads `node:sqlite` via `Process.getBuiltinModule`
  only when a profile store is opened (instead of a top-level `await import`),
  removing the SQLite module load from `cli_ready` for commands that do not
  need it and shortening it for launches.
- `loadLaunchProfileState()` opens the profile store once and uses
  `listOpt()` once for zoom/mounts/persisted options instead of repeated
  `getOpt()` queries.
- `initSchema()` skips the schema write transaction when the DB is already
  current, avoiding needless write work on every profile open.
- The service reuse health probe now starts before profile-state loading and
  runs concurrently with the non-mutating profile read; only one probe is
  performed and its result is shared with `ensureService` (no duplicate socket
  roundtrip on warm reuse).
- `hostBuildRequired()` derives its inputs from the host `Makefile`
  (`HOST_SOURCES`, `HOST_HEADERS`, `CLIENT_SOURCE`, `CORE_OBJS`,
  `CORE_HEADERS`, `SYNTAX_HEADERS`, `SYNTAX_DEPS`, `SYNTAX_LIB`, protocol
  XMLs, plus the Makefile itself), including all split `host_*.c`/`host_*.h`
  modules/headers, and handles missing/unreadable inputs by requesting a
  rebuild with the path in the reason. Protocol XML and syntax-archive stale
  reasons also include the full path. `serviceBinaryRebuild()` checks
  `logic-go/Makefile` and optional `go.sum` alongside `go.mod` and all `*.go` recursively.
- `trich-check.sh` adds startup-timing assertions (single service probe,
  no-op host build fast path, failing `make` ignored when current), a
  sandboxed host freshness regression that derives the dependency list
  independently with `make -p -n` and covers every category above (including
  `SYNTAX_DEPS`, `SYNTAX_LIB`, and protocol XMLs via a sandbox
  `WAYLAND_PROTOCOLS_DIR`), missing/unreadable input probes, and an equivalent
  service freshness sandbox regression covering `Makefile`, `go.mod`, optional
  `go.sum`, all `*.go` recursively, and missing/unreadable source-dir reasons.
- `bench.mjs` records commit/status and launcher variant/path provenance,
  emits repo-relative tool paths, and recursively redacts/checks the entire
  result for runtime tokens before writing JSON (refusing to write if a known
  token somehow remains).

## Remaining unavoidable cost and proposed budget

Dominant cost is Node process startup + module/CLI parse (`cli_ready`, ~38–50
ms on this shared 8-vCPU container at low load), followed by the cold Go
service start (~12 ms) and the host's own ready-to-frame work (~8–10 ms in
`host_exit`). Launcher work after `cli_ready` other than service start is
~21–22 ms cold/restore and ~11 ms on warm reuse (profile store/config,
make-derived freshness check, one health probe). The full Makefile-derived
freshness check adds ~2–3 ms to the no-op `build_host` stage compared with the
old launcher (1.6–2.0 ms → 3.9–4.6 ms). Node startup cannot be removed without
replacing the Node launcher; the two-roundtrip Wayland/service host startup is
intentionally out of scope for this card.

Historical todo 029 proposed launcher budget (Node era; superseded for the
Go/declarative launcher by the todo 086 proposal below and in
`PROPOSED-BUDGETS.md`; keep for history, do **not** add tight gates):

- Node-era headless-Weston `trich` cold, warm/reuse, and restore:
  **≤ 250 ms median, ≤ 400 ms max** over 5 runs after 1 warmup on the 8-vCPU
  dev container; report each scenario separately from the direct host result
  (D9).
- Node-era informational guard: no-op `build_host` median ≤ 25 ms, one
  `service_probe` on warm reuse, `cli_ready` median ≤ 130 ms.

## Todo 085/086 Go launcher + declarative init (current daily path)

The Node starter cost described above is gone: on clean `6f1a8fdae`, Go
launcher `cli_ready` is 0.1–0.4 ms (vs Node 42–63 ms) and launcher `--help`
startup is 9.15 ms median (direct Go binary `--version` 3.80 ms). The remaining
cold/restore cost is the Go service start (~17 ms), host ready (~2.4–5.9 ms),
and for declarative profile init the JSON parse/validate + config build/merge
(owner 2.6–6.5 ms median; 10x large 26.5–35.5 ms) plus profile-store read
(owner 0.9–2.9 ms; large 7.3–13.9 ms). Legacy `init.mjs` is unsupported: the
Node-free launcher ignores it as nonexistent (no evaluation, no warning, no
fallback, and the offline converter was removed). Historical 086 results below
still record the earlier warning/conversion behavior. See `INIT-CONFIG.md` for
full before/after tables, fixture correction (actual owner shape 22 go / 9 bind
/ 10 keyed place), historical parity/conversion, first-vs-second persistence,
and payload bytes.

Owner-ratified 2026-12-23 Go launcher/init budget (opt-in tracking, **no**
wall-clock gate in `make check`/hooks; revisit and consider tightening after
048 and phase-3 089–091 settle):

- absent, owner-shape legacy `.mjs`, equivalent declarative `init.json`, and
  10x large: cold, warm/reuse, and restore **≤ 150 ms median, ≤ 250 ms max**
  over 5 runs after 1 warmup on this shared 8-vCPU container (measured worst
  medians 99.6 ms / max 111.8 ms for declarative; tighter than the old Node
  250/400 ms budget, leaves shared-host marker-jitter headroom and catches a
  Node bootstrap return).
- informational stages: Go `cli_ready` ≤ 15 ms; `profile_state` ≤ 10 ms
  absent/owner / ≤ 25 ms large; `profile_config` ≤ 5 ms absent/legacy /
  ≤ 15 ms owner declarative / ≤ 50 ms large; `profile_config_write` ≤ 2 ms;
  zero steady-state profile-store writes; cold `service_ready` ≤ 30 ms; host
  stage ready ≤ 10 ms. Keep D12 direct-host budgets unchanged.

Residual risks: the Makefile parser supports the current variable/wildcard
syntax; any future unsupported construct makes the launcher conservatively
request a rebuild (safe, possibly slower on no-op launches) and is surfaced as
a doctor stale reason. Service freshness assumes the current Makefile inputs
(`go.mod`, `Makefile`, `go.sum` if present, all `*.go` recursively); there is no `go:embed`
today. Measurements are headless-Weston container numbers and exclude the
inherited real display; use `--use-display` for a real-display check. Token
values are never written to benchmark results; the harness reads `runtime/token`
only to redact/assert it is absent from the whole result JSON and stage logs.
