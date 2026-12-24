# M2 bake-off harness (M2-T1)

`bakeoff.mjs` is the backend-agnostic comparison harness for the M2 logic-layer
bake-off. It treats the existing C slice (`slice/trich-slice`) as the
baseline, runs a candidate backend through the same scenarios and M2-T0 JSONL
stdio protocol, compares outputs byte-for-byte, validates contracts, and records
separate build/scenario/protocol measurements. Node standard library only; no
npm installs.

## Backend contract

Every M2 backend executable/wrapper `BACKEND` must support:

```sh
BACKEND run <scenario.scn> [--work DIR] [--state PATH] [--frame PATH] [--trace PATH]
BACKEND --protocol stdio [--work DIR]
```

- **Scenario mode** (`run`): same v0 scenario mode as `trich-slice`. Fixtures are
  written into `--work`, events applied, canonical `.state`/`.frame`/`.trace`
  written to the given paths (or defaults), stdout contains a `PASS ...` line
  on success, and exit status is `0` pass / `1` fail / `2` usage.
- **Protocol mode** (`--protocol stdio`): line-delimited JSON requests on stdin,
  exactly one JSON response object per line on stdout, EOF exits `0`. Ops are
  `open`, `apply`, `save`, `state`; errors are structured
  `{"ok":false,"error":"..."}` and the process stays alive for the next request;
  `state` returns the exact canonical `.state`/`.frame` text in string fields.
  See `slice/README.md` for the full request/event table.

The harness drives two protocol sessions:

1. `open-edit-save`: fixture `a.txt = "alpha\n"`; requests
   `open a.txt`, `apply ["key","A->"]`,
   `apply ["type","beta\n"]`, `apply ["key","C-x C-s"]`, `save`, `state`,
   `{"op":"invalid-op"}` (error probe), `state`. Workspace bytes, canonical
   `.state`/`.frame`, and final `point` are compared with the C direct-scenario
   outputs; the error probe must return `ok:false` and the second `state` must
   succeed and match the first.
2. `search-forward`: fixture `search.txt = "one\ntwo\nthree\nfour\n"`; requests
   `open search.txt`, `apply ["key","C-s"]`, `apply ["type","three"]`, `state`.
   Workspace bytes, `.state`/`.frame`, and point are compared with the C
   direct-scenario outputs.

## Usage

Build the C baseline first (or pass `--build-cmd`):

```sh
make -C slice
```

Full C baseline run (build timing + correctness + metrics, writes result JSON):

```sh
node m2/bakeoff.mjs --name c \
  --build-cmd 'make -C slice' \
  --clean-cmd 'make -C slice clean' \
  --json m2/results/c-baseline.json
```

Correctness-only quick check (no metric repetitions; build still measured if
`--build-cmd` is given):

```sh
node m2/bakeoff.mjs --skip-metrics
```

Scenario subset and protocol transcript:

```sh
node m2/bakeoff.mjs --scenario open-edit-save \
  --scenario search-forward --skip-metrics --transcript
```

Run a Go backend later (wrapper/binary path is executable; build command runs
from the repo root):

```sh
node m2/bakeoff.mjs --name go \
  --bin logic-go/trich-service \
  --build-cmd 'make -C logic-go' \
  --json m2/results/go.json
```

Run the TS/QuickJS wrapper later:

```sh
node m2/bakeoff.mjs --name ts \
  --bin logic-ts/trich-service-ts \
  --build-cmd 'make -C logic-ts' \
  --json m2/results/ts.json
```

Skip a clean target if the backend has only an incremental/no-op build command;
build timing then notes that measured builds are warm/incremental. Other
options: `--build-runs N` (default 3), `--build-warmup N` (default 1),
`--runs N`/`--warmup N` scenario metrics (default 5/1), `--protocol-runs
N`/`--protocol-warmup N` (default 5/1), `--timeout MS`, `--sample-ms MS`
(default 10 for `bench.mjs`), `--scenarios a,b`, `--artifacts DIR`,
`--skip-protocol`, `--verbose`, `--help`.

Default candidate is the C slice (`slice/trich-slice`). Candidate and
baseline binaries resolve absolute paths directly, otherwise relative to the
current directory if the path exists there, else relative to the repository
root.

## What is checked

For each selected scenario (`open-edit-save`, `search-forward`, `events-all` by
default), the harness runs the C baseline and candidate into isolated temporary
workspaces under `/tmp/opencode/trich-m2-bakeoff-*` and requires:

- exit status `0` and a line matching `^PASS` on stdout for both;
- byte-identical saved workspace files (every file under `--work`, relative
  path and bytes);
- byte-identical canonical `.state`, `.frame`, and `.trace` files;
- `node contracts/trich-contract.mjs check` PASS on the baseline's
  and candidate's `.state`/`.frame`/`.trace`.

Protocol correctness additionally requires the candidate's protocol session to
match the C direct-scenario workspace bytes, canonical `.state`/`.frame` bytes,
and final `point`, to return structured `ok:false` for the invalid op without
dying or changing state, and to pass `trich-contract.mjs check` on its protocol
`.state`/`.frame`.

Any failed check makes the harness exit `1` (usage errors exit `2`). On mismatch
the harness writes unified diffs to an artifact directory (default
`/tmp/opencode/trich-m2-bakeoff-fail-<stamp>-<pid>`, or `--artifacts DIR`),
records `diffPath` in the JSON, keeps the temporary run directory, and prints
the mismatch/diff paths in the human table.

## Result JSON shape

Top-level keys:

```jsonc
{
  "tool": "trich-m2-bakeoff",
  "version": 1,
  "meta": {
    "timestamp": "...", "hostname": "...", "platform": "...", "release": "...",
    "arch": "...", "cpus": 8, "cpuModel": "...", "memTotalBytes": 0,
    "loadavgAtStart": [ ... ], "loadavgAtEnd": [ ... ],
    "node": "v...", "gitHead": "...", "gitStatus": "clean|dirty",
    "durationMs": 0, "measurementNote": "...",
    // on failure only: "artifactsDir", "tempRoot"
  },
  "config": {
    "backend": { "name": "go", "bin": "/abs/...", "displayBin": "..." },
    "baseline": { "name": "c-baseline", "bin": "...", "displayBin": "slice/trich-slice" },
    "scenarios": [ { "name": "open-edit-save", "path": "scenarios/open-edit-save.scn" } ],
    "build": { "cleanCmd": "...|null", "buildCmd": "...|null", "runs": 3, "warmup": 1 },
    "measurement": { "scenarioRuns": 5, "scenarioWarmup": 1,
                     "protocolRuns": 5, "protocolWarmup": 1,
                     "timeoutMs": 15000, "sampleMs": 10,
                     "skipProtocol": 0, "skipMetrics": 0 }
  },
  "correctness": {
    "status": "pass|fail",
    "scenarios": {
      "<name>": {
        "status": "pass|fail",
        "baseline": { "exitCode": 0, "stdout": "PASS ...", "contractCheck": { "status": "pass" },
                      "state": { "exists": true, "bytes": 0, "sha256": "..." },
                      "frame": { ... }, "trace": { ... },
                      "workspace": [ { "path": "a.txt", "bytes": 0, "sha256": "..." } ] },
        "candidate": { /* same shape */ },
        "checks": { "baselinePass": true, "candidatePass": true, "candidateExitZero": true,
                    "candidatePassOutput": true, "baselineContract": true,
                    "candidateContract": true, "stateIdentical": true,
                    "frameIdentical": true, "traceIdentical": true,
                    "workspaceIdentical": true },
        "mismatches": [ /* kind/path/firstDiff/diffPath on failure */ ]
      }
    },
    "protocol": {
      "status": "pass|fail|skipped",
      "sessions": {
        "<name>": {
          "status": "pass|fail",
          "baselineDirect": { "state": {...}, "frame": {...}, "point": 11, "workspace": [...],
                              "contractCheck": {...} },
          "candidate": { "processOk": true, "exitCode": 0, "wallMs": 0,
                         "state": {...}, "frame": {...}, "point": 11,
                         "workspace": [...], "contractCheck": {...} },
          "checks": { "processOk": true, "responsesParsed": true, "allResponsesValid": true,
                      "baselineDirectPass": true, "baselineDirectContract": true,
                      "statePresent": true, "stayedAlive": true, "stateConsistent": true,
                      "stateIdentical": true, "frameIdentical": true,
                      "workspaceIdentical": true, "pointEqual": true,
                      "contractCheck": true },
          "transcript": [ { "index": 1, "request": { "op": "open", ... },
                            "roundTripMs": 0.3, "ok": true,
                            "errorProbe": 1, "error": "unknown op: ...",
                            "stateBytes": 0, "frameBytes": 0 } ],
          "mismatches": [ ... ]
        }
      }
    }
  },
  "metrics": {
    "build": {
      "status": "ok|failed|skipped",
      "cleanCmd": "...", "buildCmd": "...", "warmup": 1, "runs": 3,
      "warmupResults": [ ... ],
      "measurements": [ { "clean": { "wallMs": 0 }, "build": { "wallMs": 0 }, "totalMs": 0 } ],
      "summary": { "cleanMs": { "min": 0, "median": 0, "max": 0, "n": 3 },
                   "buildMs": { ... }, "totalMs": { ... } }
    },
    "scenario": {
      "status": "ok|failed|skipped",
      "scenarios": {
        "<name>": {
          "baseline": { "backendName": "c-baseline",
                        "method": "bench/bench.mjs run",
                        "summary": { "wallMs": {...}, "cpuMs": {...},
                                     "peakRssBytes": {...}, "peakRssMiB": {...} },
                        "runs": [ { "wallMs": 0, "cpuMs": 0, "peakRssMiB": 0, ... } ] },
          "candidate": { /* same shape */ }
        }
      }
    },
    "protocol": {
      "status": "ok|failed|skipped",
      "sessions": {
        "<name>": {
          "baseline": { "backendName": "c-baseline",
                        "summary": { "wallMs": {...}, "totalRoundTripMs": {...},
                                     "meanRoundTripMs": {...}, "maxRoundTripMs": {...},
                                     "spawnToFirstResponseMs": {...},
                                     "requestRoundTripMs": {...},
                                     "startupOverheadMs": {...} },
                        "runs": [ { "wallMs": 0, "roundTripsMs": [ ... ], ... } ],
                        "perRequest": [ { "index": 1, "request": {...},
                                          "roundTripMs": {...} } ] },
          "candidate": { /* same shape */ }
        }
      }
    }
  },
  "failedChecks": [ "..." ],
  "summary": { "status": "pass|fail", "correctness": "pass|fail",
               "build": "ok|failed|skipped",
               "scenarioMetrics": "ok|failed|skipped",
               "protocolMetrics": "ok|failed|skipped",
               "failedCheckCount": 0 }
}
```

## Measurement methodology and caveats

- **Build time**: `--clean-cmd` (if given) runs before each timed
  `--build-cmd` through `/bin/sh -c` from the repository root; clean and build
  wall times are recorded separately and `totalMs` spans clean then build. One
  warmup is excluded by default; three measured runs are reported as
  min/median/max. Without `--clean-cmd`, measured builds are incremental/warm
  after the warmup build, and the result notes that. Shell spawn (~1–3 ms) is
  included.
- **Scenario metrics**: measured through `bench/bench.mjs run`
  (`--runs`, `--warmup`, `--sample-ms`) so the existing process-tree `/proc`
  sampling and nice-10 methodology applies. Each scenario/role runs sequentially
  into its own workspace. The C slice finishes in ~6–15 ms, so CPU often reads
  `0 ms` (<10 ms tick resolution) and peak RSS often samples `0` when the
  process exits between samples; values are honest sampled observations, not
  fabricated. Use the wall time and the runs' max RSS as the useful signal for
  short-lived processes and re-run on a quiet host for final comparisons.
- **Protocol metrics**: measured directly in Node by spawning
  `BACKEND --protocol stdio --work DIR`, writing one JSONL request, waiting for
  its response line, and timing `write -> complete response line` per request;
  session wall time includes process spawn and teardown, and
  `spawnToFirstResponseMs` includes backend startup. Warmup and measured runs
  are separate, fixtures are re-seeded per run, and responses are validated.
- **Host load**: result `meta` records loadavg before/after, CPU model/count,
  memory, Node version, git head/status, and total duration. All measurements
  are sequential; do not run benchmark invocations concurrently. The committed
  C baseline notes container host load in `results/c-baseline.json`.
- **Determinism / isolation**: all scenario and protocol runs use fresh
  temporary directories under `/tmp/opencode/trich-m2-bakeoff-*`; pass runs remove
  them, failures keep them alongside the diff artifacts.

## C baseline

`results/c-baseline.json` is the measured C slice baseline from this container
(`node m2/bakeoff.mjs --name c --build-cmd 'make -C
slice' --clean-cmd 'make -C slice clean' --json
m2/results/c-baseline.json`). `slice/` is untouched and
consumed as-is; the build command only creates its gitignored binary/objects.
