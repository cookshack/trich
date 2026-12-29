# Launcher/profile-init startup after the Go + declarative switch (todo 086)

> Note: legacy profile `init.mjs` support, its warning/fallback path, and the
> offline `trich-init --to-declarative` converter were removed after these 086
> measurements. `owner-legacy` rows and converter-parity checks in the
> historical artifacts/report below are preserved as historical records only.

> Note (todo 091 follow-up, 2026-12-23): the committed
> `results/init-config-startup-before.json` / `-after.json` artifacts were
> recaptured clean at reachable `85928272c` (baseline source still
> `git-archive 6a9050315`; `meta.harnessHead=85928272c`) after the headless
> Weston idle-time harness update. Fixture shape/parity/zero-write checks and
> `check-launcher-provenance.mjs` PASS; the 086 tables below remain historical
> reference numbers and the reproduction commands are unchanged apart from
> running from the clean capture commit.


Question: what does `<profile-dir>/init.json` (declarative, schema
`trich-init-input/v1`) or legacy `init.mjs` cost on the daily
`bin/trich` path after 083/084/085 replaced the Node launcher
and SQLite store, and what budgets/provenance should be committed? This report
replaces the unmerged `perf-init-config` investigation, whose synthetic
"representative" fixture was **not** actual owner shape and whose SQLite
first-write cliff no longer applies after 084.

## Fixture correction (important)

The earlier unmerged branch used a synthetic "representative" fixture of
5,078 B with 24 `go` / 26 `bind` / 11 `place` / 2 `Cmd.add` / 4 computed
`Opt.set` / 2 `root`. The actual owner `init.native.mjs` shape reported in the
card is **4,136 B with 22 literal `go`, 9 literal `bind`, 10 literal keyed
`place`, and 0 options/commands/roots/loops/imports**. Todo 086 uses that actual
owner shape as a generated synthetic fixture (no personal file/path/content is
read or recorded): 22 `go`, 9 `bind`, 10 keyed `place`, synthetic temp paths,
no `Opt.set`/`Cmd.add`/`root`/loops/imports. An equivalent declarative
`init.json` (`go` 22, `bindings` 9, `places` 10 with `key`) is generated from
the same data and verified to yield an identical effective config and equal
legacy->declarative conversion result. The 10x large declarative fixture has
240 `go` / 260 `bind` / 110 `place` (109 keyed) / 20 commands / 40 options
(4 known + 36 synthetic) / 8 roots. Results record only variant, basename,
bytes, sha256 and counts (never fixture contents or absolute paths).

## Method and run conditions

Harness: `bench/init-config-startup.mjs` (with
`bench.mjs --profile-init FILE` / `--profile-init-label TEXT` and
`--hold-host` for transient payload capture). Each variant runs the real daily
launcher through `bench.mjs launcher`: isolated temp runtime/work/profile
dirs, headless Weston, 5 runs after 1 warmup for cold/warm/restore separately
(D9), `TRICH_NATIVE_TIMING=1` stage deltas, host loadavg start/end, path/token-
free result metadata. The init fixture is copied into the isolated profile dir
as regular non-symlink 0600 `init.mjs` or `init.json` (inferred from `.json`
extension). Components: fresh-process launcher `--help` (wrapper) and direct
Go binary `--version`; isolated first-vs-second cold launch
(`bench.mjs startup --target launcher-cold --runs 2 --warmup 0 --hold-host`)
for first persistence vs zero-write steady state, payload bytes/counts/warnings;
legacy/declarative effective-config parity and converter round-trip.

Clean provenance (capture written outside the repo then copied, so both runs
recorded a clean tree):

- baseline: clean `git archive 6a9050315` export (full
  `6a905031511e6d8a8d689bea8635ee126bf83186`, parent of 085) built in a temp
  dir outside the repo, `meta.gitHead=6a9050315...`, `meta.gitStatus=clean`,
  `meta.sourceTree=git-archive-verified`; harness commit
  `6f1a8fdae1422cf7bcd7d41e48aeea86b5a40743` clean;
- after: clean Go-launcher commit
  `6f1a8fdae1422cf7bcd7d41e48aeea86b5a40743` (`6f1a8fdae`), measured harness
  code matches that commit;
- result files: `results/init-config-startup-before.json` and
  `results/init-config-startup-after.json`
  (`schema: trich-init-config-startup/v2`), validated by
  `check-launcher-provenance.mjs` and the path/token/typed-text audit in
  `check-perf-provenance.mjs`.

Machine/load: Linux x86_64, 8 vCPU Intel i7-8665U, Node v24.24.0, headless
Weston 10.0.1. Before loadavg `0.51/1.22/1.19` -> `1.14/1.23/1.20`; after
`1.14/1.23/1.20` -> `1.09/1.20/1.19`. Shared-host scheduling noise adds
~40–50 ms to some cold end-to-end markers while launcher stages total ~29 ms;
medians/max below are honest reported values, not stage sums.

Exact reproduction commands (build both trees first; from clean commit
`6f1a8fdae`, artifacts written to a temp dir then copied):

```sh
make -C host-wayland && make -C logic-go build

BASE=/tmp/opencode/baseline-086-6a9050315
rm -rf "$BASE" && mkdir -p "$BASE"
git archive 6a905031511e6d8a8d689bea8635ee126bf83186 trich | tar -x -C "$BASE"
make -C "$BASE/host-wayland"
make -C "$BASE/trich" build

node bench/init-config-startup.mjs --runs 5 --warmup 1 \
  --components-runs 5 --root "$BASE" \
  --source-commit 6a905031511e6d8a8d689bea8635ee126bf83186 \
  --launcher-label baseline-node-6a9050315 \
  --json /tmp/opencode/init-before.json

node bench/init-config-startup.mjs --runs 5 --warmup 1 \
  --components-runs 5 --launcher-label go-launcher-085 \
  --json /tmp/opencode/init-after.json

node bench/check-launcher-provenance.mjs
```

## End-to-end launcher (median / max ms, 5 runs after 1 warmup)

Before = Node launcher at `6a9050315`; after = Go launcher at `6f1a8fdae`.

| Variant | Scenario | Before median / max | After median / max |
| --- | --- | ---: | ---: |
| absent | cold | 190.5 / 199.1 | 51.3 / 111.0 |
| absent | warm | 146.6 / 189.4 | 35.6 / 36.5 |
| absent | restore | 188.7 / 202.3 | 48.1 / 88.4 |
| owner-legacy (`.mjs`) | cold | 193.7 / 210.4 | 86.5 / 103.8 |
| owner-legacy (`.mjs`) | warm | 185.3 / 188.7 | 35.0 / 35.3 |
| owner-legacy (`.mjs`) | restore | 195.6 / 238.6 | 48.8 / 91.6 |
| owner-declarative (`init.json`) | cold | 198.2 / 238.5 | 93.8 / 106.8 |
| owner-declarative (`init.json`) | warm | 186.4 / 187.3 | 37.0 / 38.1 |
| owner-declarative (`init.json`) | restore | 236.5 / 255.7 | 99.6 / 111.8 |
| large declarative (10x) | cold | 245.2 / 248.8 | 82.3 / 85.8 |
| large declarative (10x) | warm | 233.2 / 239.4 | 46.5 / 83.4 |
| large declarative (10x) | restore | 239.5 / 288.9 | 85.3 / 87.4 |

Direct host `stage ready` (separate target, D9): before 36.5 / 37.1 ms, after
37.2 / 49.9 ms — unchanged; D12 direct-host is kept separate from D9 launcher
budgets. `m5/perf.mjs` raw check on the after tree: standalone unpinned run
failed only the unchanged warm first-frame budget (22.128 ms median > 15 ms at
loadavg ~1.05/1.02/0.88); pinned `taskset -c 0` PASS (cold 12.100/28.844,
warm 7.482/7.682, restore first frame 20.685/37.771, full reattach
177.618 ms, loadavg ~1.18/1.47/1.27). No gate/budget was changed.

## Stage medians (median / max ms): before -> after

| Variant | Scenario | `cli_ready` | `profile_state` | `profile_config` | `profile_config_write` | `service_ready` | host ready |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| absent | cold | 52.1/60.7 -> 0.2/0.7 | 90.3/98.0 -> 0.3/0.8 | 1.5/1.6 -> 0.4/1.2 | 0.2/0.2 -> 0.1/0.2 | 13.1/24.3 -> 17.3/18.5 | 3.0/3.6 -> 4.2/4.9 |
| absent | warm | 42.3/46.2 -> 0.1/0.1 | 83.6/91.3 -> 0.2/0.2 | 1.4/1.6 -> 0.2/0.2 | 0.3/0.3 -> 0.1/0.1 | 1.3/1.4 -> 0.1/0.1 | 2.8/3.0 -> 2.4/2.5 |
| absent | restore | 55.4/66.9 -> 0.1/0.1 | 90.6/90.9 -> 0.2/0.3 | 1.6/1.7 -> 0.3/0.3 | 0.2/0.2 -> 0.1/0.2 | 23.3/23.9 -> 17.2/17.4 | 4.5/4.8 -> 5.5/7.0 |
| owner-legacy | cold | 58.6/66.7 -> 0.2/0.3 | 84.8/92.0 -> 0.3/0.6 | 12.0/12.5 -> 0.4/0.8 | 0.2/0.3 -> 0.1/0.2 | 23.0/23.7 -> 17.4/18.5 | 3.2/3.3 -> 3.9/4.1 |
| owner-legacy | warm | 42.8/43.9 -> 0.1/0.1 | 91.4/92.6 -> 0.1/0.2 | 13.2/21.2 -> 0.2/0.2 | 0.3/0.3 -> 0.1/0.1 | 1.3/1.7 -> 0.2/0.2 | 3.0/3.4 -> 2.5/3.2 |
| owner-legacy | restore | 51.6/61.9 -> 0.1/0.3 | 85.1/92.1 -> 0.2/0.3 | 13.2/20.1 -> 0.3/0.5 | 0.2/0.2 -> 0.1/0.1 | 22.9/23.1 -> 17.1/17.5 | 4.8/5.4 -> 5.5/5.9 |
| owner-declarative | cold | 54.1/57.5 -> 0.1/0.5 | 92.6/95.5 -> 1.5/5.1 | 12.6/15.4 -> 5.5/9.6 | 0.2/0.2 -> 0.1/0.2 | 23.0/23.2 -> 17.2/17.7 | 3.4/3.4 -> 3.5/4.0 |
| owner-declarative | warm | 44.8/48.5 -> 0.1/0.1 | 91.8/92.6 -> 0.9/1.2 | 13.1/13.7 -> 2.6/4.4 | 0.3/0.3 -> 0.1/0.1 | 1.3/1.5 -> 0.1/0.2 | 3.0/3.1 -> 3.0/3.8 |
| owner-declarative | restore | 49.4/66.8 -> 0.4/0.6 | 99.0/100.1 -> 2.9/4.9 | 12.8/14.7 -> 6.5/9.2 | 0.2/0.5 -> 0.1/0.1 | 22.8/30.7 -> 17.2/17.4 | 5.0/7.1 -> 5.2/6.2 |
| large declarative | cold | 63.0/73.1 -> 0.1/0.1 | 93.0/98.6 -> 10.3/16.0 | 36.8/45.0 -> 31.8/32.6 | 0.2/0.3 -> 0.1/0.1 | 21.6/22.6 -> 16.6/16.8 | 5.1/6.8 -> 4.9/5.2 |
| large declarative | warm | 41.6/47.6 -> 0.1/0.1 | 99.5/102.9 -> 7.3/11.4 | 39.3/50.8 -> 26.5/32.3 | 0.3/0.3 -> 0.1/0.2 | 1.2/1.3 -> 0.2/0.4 | 4.9/5.1 -> 4.7/5.2 |
| large declarative | restore | 55.8/67.3 -> 0.1/0.2 | 100.2/101.4 -> 13.9/15.2 | 41.5/57.2 -> 35.5/35.9 | 0.2/0.3 -> 0.1/0.2 | 21.8/22.6 -> 16.7/16.7 | 6.8/7.8 -> 5.9/6.0 |

The old Node launcher's `profile_state` read path paid ~84–100 ms on every
launch (including absent); the Go launcher's read fast path is 0.1–2.9 ms for
absent/owner and 7.3–13.9 ms for the 10x large profile store. Go launcher
`cli_ready` is ~0.1–0.4 ms vs Node's ~42–63 ms. Cold Go service start
(`service_ready`) is ~16.6–17.4 ms; host ready is ~2.4–5.9 ms. Restore still
pays a fresh service start (~17 ms) plus host restore (~5–6 ms).

## Component breakdown (5 isolated samples)

Launcher startup (fresh process spawn -> exit): baseline Node wrapper
`--help` median 45.62 ms (min 43.91, max 69.20); after Go wrapper `--help`
median 9.15 ms (min 8.91, max 11.27) and direct Go binary `--version` median
3.80 ms (min 3.58, max 4.35). The thin POSIX wrapper's freshness `find`/exec
overhead is ~5 ms.

Isolated first vs second cold launch (`profile_config` median ms; store
write/sha change; payload bytes/counts; warnings):

| Variant | Before pcfg1 / pcfg2 | After pcfg1 / pcfg2 | After first-write store change | After steady store change | After payload bytes / counts | Warnings |
| --- | ---: | ---: | --- | --- | --- | --- |
| absent | 1.23 / 1.38 | 0.74 / 0.25 | no | no | 2,224 B; opt 10, cmd/bind/place/root 0 | `init_missing` |
| owner-legacy (`init.mjs`) | 15.71 / 16.28 | 0.43 / 0.29 | no | no | 2,227 B; commands 0 (not evaluated) | `legacy_init_mjs` + deprecation |
| owner-declarative (`init.json`) | 15.49 / 12.20 | 10.91 / 3.80 | yes (5/5) | no (0/5) | 16,743 B; opt 10, commands 32, bindings 41, places 10, roots 22 | none |
| large declarative (10x) | 46.81 / 43.40 | 49.09 / 29.45 | yes (5/5) | no (0/5) | 123,881 B; opt 48, option_meta 49, commands 256, bindings 256, places 110, roots 82 | none |

- Steady-state second launch performs **zero profile-store writes** for every
  variant (`profile_store_changed_second` all 0; payload sha unchanged); first
  launch persists changed options/state in one batched atomic JSON store
  update. First-write extra is ~+7 ms owner and ~+20 ms large (median), not
  the old SQLite per-`Opt.set` +580 ms cliff.
- Legacy `.mjs` is **not evaluated** by the Node-free Go launcher: it emits
  `legacy_init_mjs` and the actionable `trich-init --init ... --to-declarative`
  warning, leaves persisted state unchanged (store_changed all 0), and writes
  only the empty/default profile config. The JS `trich-init` converter still
  evaluates the legacy file and produces an identical effective config.
- Parity: owner legacy `.mjs` and declarative `init.json` evaluate to equal
  options/commands/bindings/places/roots/warnings (`effective_equal=true`,
  converter round-trip equal; both 32 commands, 41 bindings, 10 places, 22
  roots).
- Large 10x note: the Go launcher's profile-config sanitizer caps
  commands/bindings arrays at 256 entries, so its emitted `profile-config.json`
  reports 256/256 (123,881 B) while the profile store persists the full state
  (168,027 B). Fixture counts remain 240 go / 260 bind / 110 place / 20 cmds /
  40 options / 8 roots; the cap is existing Go behavior, not a regression
  introduced by 086, and is recorded as a residual item.

## Budget assessment and owner-ratified D9 budgets (approved 2026-12-23, not gates)

085's provisional suggestions were launcher cold/warm/restore ≤60 ms median /
≤120 ms max, Go `cli_ready` ≤15 ms, declarative `profile_config` ≤2 ms. Fresh
honest measurements differ for declarative payloads and shared-host markers:

- overall after launcher medians: absent 35.6–51.3, owner-legacy 35.0–86.5,
  owner-declarative 37.0–99.6, large 46.5–85.3 ms; maxima
  36.5–111.8 ms (plus one absent cold 111 ms outlier). The ≤60/≤120 suggestion
  is too tight for declarative cold/restore medians (93.8/99.6 owner; 82.3/85.3
  large) and shared-host cold-marker jitter; it would flake on this container.
- declarative `profile_config` steady medians: owner 2.6 warm / 5.5 cold /
  6.5 restore (max 9.6), large 26.5 / 31.8 / 35.5 (max 35.9). ≤2 ms is not met
  and is below the measured JSON parse/validate + merge + config build cost.
- **owner-ratified 2026-12-23 D9 Go launcher/init targets** (opt-in tracking,
  **no** wall-clock gate in `make check`/hooks): launcher
  absent/owner-legacy/owner-declarative/large cold, warm/reuse, restore
  **≤150 ms median, ≤250 ms max** each; informational stages: Go `cli_ready`
  ≤15 ms; `profile_state` ≤10 ms owner/absent, ≤25 ms large; `profile_config`
  ≤5 ms absent/legacy, ≤15 ms owner declarative, ≤50 ms large;
  `profile_config_write` ≤2 ms; zero steady-state profile-store writes; cold
  `service_ready` ≤30 ms; host stage ready ≤10 ms. This is tighter than the old
  Node 250/400 ms budget (Node medians here 146.6–245.2, max 288.9), still
  catches a Node bootstrap return, and leaves shared-host headroom. D12
  direct-host budgets stay unchanged. Revisit and consider tightening after
  048 and phase-3 (089–091) settle.
- legacy `.mjs` should not be silently evaluated; keep the documented Node-free
  warning + converter path and the zero-write assertion.

Residual costs/risks: Go wrapper + binary startup ~9 ms (direct binary ~3.8 ms
+ ~5 ms POSIX freshness check); cold service start ~17 ms; host ready
~2.4–5.9 ms; declarative owner parse/build 2.6–6.5 ms plus profile-store read
0.9–2.9 ms; large parse/build 26.5–35.5 ms plus store read 7.3–13.9 ms; first
persistence adds ~7 ms owner / ~20 ms large; large arrays hit the existing
256-entry Go sanitizer cap; all numbers are headless shared-host container
measurements with loadavg recorded above. The old unmerged synthetic
"representative" numbers and SQLite cliff are superseded and must not be cited
as current measurements.

## Opt-in regression guard and fixture re-run (not a make check gate)

- Cheap deterministic guard (no timing thresholds): `node
  bench/check-launcher-provenance.mjs` validates the committed
  before/after init artifacts (clean reachable source/harness commits, fixture
  counts/shape, legacy/declarative parity + converter equality, legacy warning,
  zero-write steady state, payload bytes/counts, path/token/typed audit) and
  the historical launcher-029 provenance. `node
  bench/check-perf-provenance.mjs` covers the forward artifacts and
  audits every result JSON.
- Opt-in fixture re-run after changing launcher/init code: `node
  bench/init-config-startup.mjs --runs 3 --warmup 1
  --components-runs 3 --json /tmp/opencode/init-config-startup.json` (or
  `--skip-components` for end-to-end only). Compare cold/warm/restore and
  `profile_config` medians manually against this report/proposed budgets; no
  wall-clock assertion is added to the default suite, hooks, or `make check`.
  Use the exact baseline `git archive` + `--source-commit` recipe above when
  refreshing the Node-vs-Go comparison.
