#!/bin/sh
# Headless Weston acceptance test aggregator for the direct Wayland host +
# slice core. Feature scripts live under tests/NNN-*.sh and share setup
# helpers via tests/lib.sh; tests/run.sh invokes them in deterministic order.
#
# Existing direct invocation `./test-headless.sh` (no args) still runs the full
# suite (all feature scripts, including slow/stress sections) and fails on the
# first failure with its output. `make check` schedules the top-level suite
# cases, with test-editops.sh split into independently scheduled legacy and
# windowed cases.
#
# Runner options (see tests/run.sh --help or README.md):
#   --list                 list selected feature scripts and exit
#   --only SPEC            run matching script name/stem/prefix (repeatable or
#                          comma-separated, e.g. --only 010,097-yn-prompt)
#   --fast                 skip slow/stress scripts tagged `# fast: 0`
#                          (default full run includes everything)
#   --jobs N               run N scripts concurrently (default auto
#                          min(nproc,4); env TRICH_HOST_TEST_JOBS; explicit
#                          overrides win, e.g. 1 = serial, 2-3 under load)
#   --timeout SEC          per-script timeout seconds (default 120; env
#                          TRICH_HOST_TEST_TIMEOUT)
#   --json PATH            write per-script status/wall_ms/exit JSON baseline
#                          (env TRICH_HOST_TEST_JSON)
#   --retry N              retry a failed identified timing-sensitive script up
#                          to N extra times (default 2; env TRICH_HOST_TEST_RETRY;
#                          0 disables; timeouts never retried; reported in
#                          logs/JSON with first-attempt failure retained)
#   --retry-specs SPEC     override retry-eligible script names/stems/prefixes
#                          (env TRICH_HOST_TEST_RETRY_SPECS; default 088/113/118)
#
# Per-script timing (`wall_ms`, slowest-first summary, total) is printed to
# stderr; timing JSON is for lead gates/baselines, not tight make-check
# assertions. Each script owns its temp/runtime dir, private Weston, services,
# and cleanup trap so --jobs stays isolated.
set -eu

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec "$HERE/tests/run.sh" "$@"
