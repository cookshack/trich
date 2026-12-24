#!/usr/bin/env bash
# Deterministic runner for host-wayland feature scripts in tests/NNN-*.sh.
#
# Usage: tests/run.sh [--list] [--only SPEC]... [--fast] [--with-toplevel]
#                     [--jobs N] [--timeout SEC] [--json PATH]
#   --list              list selected script names (one per line) and exit
#   --only SPEC         repeatable/comma-separated script name, stem, or prefix
#   --fast              skip scripts tagged with "# fast: 0" (slow/stress)
#   --with-toplevel     also include the host-wayland top-level suite cases
#                       (test-clipboard, test-saveas, split editops legacy/
#                       windowed, test-keys) in the same timed/timeout/JSON/
#                       parallel schedule
#   --jobs N            concurrent scripts (default: env TRICH_HOST_TEST_JOBS
#                       or auto min(nproc,4); explicit 1 = serial; explicit
#                       overrides win, e.g. --jobs 8 or jobs 2-3 under load)
#   --timeout SEC       per-script timeout in seconds (default
#                       $TRICH_HOST_TEST_TIMEOUT or 120)
#   --json PATH         write JSON summary (default $TRICH_HOST_TEST_JSON if set)
#
# Each selected script runs in its own process with its own temp/runtime dirs,
# Weston, service and cleanup trap (see tests/lib.sh). Logs are streamed to
# stdout as scripts finish; runner status/timing lines go to stderr. Failed or
# timed-out logs are preserved in the runner log directory printed at the end.

set -u
set -o pipefail

TESTS_DIR=$(CDPATH= cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
SCRIPT_DIR=$(CDPATH= cd -- "$TESTS_DIR/.." && pwd)

TIMEOUT_S="${TRICH_HOST_TEST_TIMEOUT:-120}"
JOBS="${TRICH_HOST_TEST_JOBS:-}"
JSON_PATH="${TRICH_HOST_TEST_JSON:-}"
FAST=0
LIST_ONLY=0
WITH_TOPLEVEL=0
ONLY_SPECS=()
# Keep the original CLI arguments for the heavy-lock re-exec: option parsing
# below shifts them away, and losing them would drop --with-toplevel/--fast/
# --jobs/--timeout/--json on standalone full runs that acquire the lock.
ORIG_ARGS=("$@")

usage() {
  cat <<'EOF'
Usage: test-headless.sh [options]

Runs every feature script under tests/NNN-*.sh in deterministic order.
No arguments = full suite. Each script owns its temp dir/runtime/Weston/service.

Options:
  --list              list selected script names (one per line) and exit
  --only SPEC         run only matching script name/stem/prefix; repeatable or
                      comma-separated (e.g. --only 010,097-yn-prompt)
  --fast              skip slow/stress scripts (tagged "# fast: 0")
  --with-toplevel     also schedule host-wayland top-level suite cases
                      (test-clipboard, test-saveas, editops legacy/windowed,
                      test-keys) in the runner
  --jobs N            run up to N scripts concurrently (default: auto =
                      min(nproc,4); env TRICH_HOST_TEST_JOBS; explicit
                      overrides win, e.g. 1 serial or 2-3 under load)
  --timeout SEC       per-script timeout in seconds (default: 120;
                      env TRICH_HOST_TEST_TIMEOUT)
  --json PATH         write JSON timing/status baseline (default: none;
                      env TRICH_HOST_TEST_JSON)
  -h, --help          show this help

Environment:
  TRICH_HOST_TEST_TIMEOUT  per-script timeout seconds (default 120)
  TRICH_HOST_TEST_JOBS     concurrent scripts (default auto min(nproc,4);
                          explicit overrides win; 1 gives serial)
  TRICH_HOST_TEST_JSON     JSON summary path if --json is not given
  TRICH_HOST_TEST_LOG_DIR  runner log dir (default: ${TMPDIR:-/tmp}/trich-wayland-runner.$$)
EOF
}

die_usage() {
  printf 'runner: %s\n' "$1" >&2
  printf 'runner: try --help for usage\n' >&2
  exit 2
}

need_arg() {
  [ "$#" -ge 2 ] || die_usage "missing argument for $1"
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --list)
      LIST_ONLY=1
      shift
      ;;
    --fast)
      FAST=1
      shift
      ;;
    --only)
      need_arg "$@"
      ONLY_SPECS+=("$2")
      shift 2
      ;;
    --only=*)
      ONLY_SPECS+=("${1#--only=}")
      shift
      ;;
    --with-toplevel|--toplevel)
      WITH_TOPLEVEL=1
      shift
      ;;
    --jobs)
      need_arg "$@"
      JOBS="$2"
      shift 2
      ;;
    --jobs=*)
      JOBS="${1#--jobs=}"
      shift
      ;;
    --timeout)
      need_arg "$@"
      TIMEOUT_S="$2"
      shift 2
      ;;
    --timeout=*)
      TIMEOUT_S="${1#--timeout=}"
      shift
      ;;
    --json)
      need_arg "$@"
      JSON_PATH="$2"
      shift 2
      ;;
    --json=*)
      JSON_PATH="${1#--json=}"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die_usage "unknown option: $1"
      ;;
  esac
done

case "$TIMEOUT_S" in
  ''|*[!0-9]*) die_usage "invalid timeout: $TIMEOUT_S (must be a positive integer seconds)" ;;
esac
[ "$TIMEOUT_S" -gt 0 ] || die_usage "invalid timeout: $TIMEOUT_S (must be > 0)"
if [ -z "$JOBS" ]; then
  JOBS=$(nproc 2>/dev/null || echo 4)
  case "$JOBS" in ''|*[!0-9]*) JOBS=4 ;; esac
  # Conservative direct-runner default: host timing scripts are stable at
  # bounded 4-way concurrency; explicit --jobs/env overrides are preserved.
  [ "$JOBS" -gt 4 ] && JOBS=4
  [ "$JOBS" -lt 1 ] && JOBS=1
fi
case "$JOBS" in
  ''|*[!0-9]*) die_usage "invalid jobs: $JOBS (must be a positive integer)" ;;
esac
[ "$JOBS" -gt 0 ] || die_usage "invalid jobs: $JOBS (must be > 0)"

REPO_ROOT_DIR=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
if [ "${TRICH_HEAVY_LOCK_HELD:-0}" != 1 ] && [ "$LIST_ONLY" = 0 ] && [ "${#ONLY_SPECS[@]}" = 0 ]; then
  exec "$REPO_ROOT_DIR/bin/with-heavy-lock" "$0" "${ORIG_ARGS[@]}"
fi

shopt -s nullglob
mapfile -t SCRIPT_FILES < <(
  for f in "$TESTS_DIR"/[0-9][0-9][0-9]-*.sh; do
    printf '%s\n' "$f"
  done | LC_ALL=C sort
)
shopt -u nullglob
[ "${#SCRIPT_FILES[@]}" -gt 0 ] || die_usage "no feature scripts found under $TESTS_DIR"

TOPLEVEL_FILES=()
if [ "$WITH_TOPLEVEL" = 1 ]; then
  for name in test-clipboard.sh test-saveas.sh test-editops-legacy.sh test-editops-windowed.sh test-keys.sh; do
    if [ ! -f "$SCRIPT_DIR/$name" ]; then
      die_usage "missing top-level host script: $SCRIPT_DIR/$name"
    fi
    TOPLEVEL_FILES+=("$SCRIPT_DIR/$name")
  done
fi

ALL_NAMES=()
declare -A PATH_BY_NAME=()
declare -A KIND_BY_NAME=()
declare -A FAST_BY_NAME=()
declare -A SERIAL_BY_NAME=()
declare -A WEIGHT_BY_NAME=()
for f in "${SCRIPT_FILES[@]}"; do
  name=$(basename -- "$f")
  ALL_NAMES+=("$name")
  PATH_BY_NAME["$name"]="$f"
  KIND_BY_NAME["$name"]="feature"
  if grep -qE '^# fast:[[:space:]]*0([[:space:]]|$)' "$f"; then
    FAST_BY_NAME["$name"]=0
  else
    FAST_BY_NAME["$name"]=1
  fi
  if grep -qE '^# serial:[[:space:]]*1([[:space:]]|$)' "$f"; then
    SERIAL_BY_NAME["$name"]=1
  else
    SERIAL_BY_NAME["$name"]=0
  fi
done
for f in "${TOPLEVEL_FILES[@]}"; do
  name=$(basename -- "$f")
  ALL_NAMES+=("$name")
  PATH_BY_NAME["$name"]="$f"
  KIND_BY_NAME["$name"]="toplevel"
  if grep -qE '^# fast:[[:space:]]*0([[:space:]]|$)' "$f"; then
    FAST_BY_NAME["$name"]=0
  else
    FAST_BY_NAME["$name"]=1
  fi
  if grep -qE '^# serial:[[:space:]]*1([[:space:]]|$)' "$f"; then
    SERIAL_BY_NAME["$name"]=1
  else
    SERIAL_BY_NAME["$name"]=0
  fi
done

for name in "${ALL_NAMES[@]}"; do
  f="${PATH_BY_NAME[$name]}"
  w=$(sed -n 's/^# weight:[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$f" | head -n 1)
  if ! [[ "$w" =~ ^[0-9]+$ ]]; then
    w=$(wc -l < "$f" 2>/dev/null || echo 100)
    w="${w//[!0-9]/}"
    [ -n "$w" ] || w=100
  fi
  WEIGHT_BY_NAME["$name"]="$w"
done

ONLY_TOKENS=()
for spec in "${ONLY_SPECS[@]}"; do
  IFS=',' read -r -a parts <<< "$spec"
  for p in "${parts[@]}"; do
    [ -n "$p" ] && ONLY_TOKENS+=("$p")
  done
done

declare -a MATCHED=()
for _ in "${ALL_NAMES[@]}"; do MATCHED+=(0); done
UNKNOWN_TOKENS=()
for raw in "${ONLY_TOKENS[@]}"; do
  norm="${raw#./}"
  norm="${norm#tests/}"
  stem="${norm%.sh}"
  found=0
  for i in "${!ALL_NAMES[@]}"; do
    name="${ALL_NAMES[$i]}"
    if [ "$name" = "$norm" ] || [ "${name%.sh}" = "$stem" ] || \
       [[ "$name" = "$stem"* ]] || [[ "${name%.sh}" = "$stem"* ]]; then
      MATCHED[$i]=1
      found=1
    fi
  done
  [ "$found" -eq 1 ] || UNKNOWN_TOKENS+=("$raw")
done
if [ "${#UNKNOWN_TOKENS[@]}" -gt 0 ]; then
  printf 'runner: unknown --only selector(s): %s\n' "${UNKNOWN_TOKENS[*]}" >&2
  printf 'runner: use --list to see script names\n' >&2
  exit 2
fi

SELECTED=()
SKIPPED=()
if [ "${#ONLY_TOKENS[@]}" -gt 0 ]; then
  only_active=1
else
  only_active=0
fi
for i in "${!ALL_NAMES[@]}"; do
  name="${ALL_NAMES[$i]}"
  want=1
  if [ "$only_active" -eq 1 ] && [ "${MATCHED[$i]}" -eq 0 ]; then
    want=0
  fi
  if [ "$FAST" -eq 1 ] && [ "${FAST_BY_NAME[$name]}" -eq 0 ]; then
    want=0
  fi
  if [ "$want" -eq 1 ]; then
    SELECTED+=("$name")
  else
    SKIPPED+=("$name")
  fi
done

if [ "${#SELECTED[@]}" -eq 0 ]; then
  printf 'runner: no scripts selected (skipped %s: %s)\n' \
    "${#SKIPPED[@]}" "${SKIPPED[*]:-}" >&2
  exit 2
fi

if [ "$LIST_ONLY" -eq 1 ]; then
  printf '%s\n' "${SELECTED[@]}"
  exit 0
fi

LOG_DIR="${TRICH_HOST_TEST_LOG_DIR:-${TMPDIR:-/tmp}/trich-wayland-runner.$$}"
mkdir -p "$LOG_DIR"
chmod 700 "$LOG_DIR" 2>/dev/null || true
RESULTS_FILE="$LOG_DIR/results.tsv"
: >"$RESULTS_FILE"

SHARED_WL_PID=""
SHARED_WL_SOCKET=""
stop_shared_weston() {
  if [ -n "${SHARED_WL_PID:-}" ]; then
    kill -TERM -"$SHARED_WL_PID" 2>/dev/null || kill -TERM "$SHARED_WL_PID" 2>/dev/null || true
    i=0
    while kill -0 "$SHARED_WL_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    kill -KILL -"$SHARED_WL_PID" 2>/dev/null || kill -KILL "$SHARED_WL_PID" 2>/dev/null || true
    wait "$SHARED_WL_PID" 2>/dev/null || true
    SHARED_WL_PID=""
  fi
}
trap stop_shared_weston EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Prebuild shared non-C test prerequisites once before parallel jobs so a cold
# checkout cannot race multiple scripts on the Go wrapper's on-demand build.
if [ -x "$REPO_ROOT_DIR/logic-go/trich-service" ]; then
  (cd "$SCRIPT_DIR" && "$REPO_ROOT_DIR/logic-go/trich-service" --help >/dev/null 2>&1) || true
fi
if [ -f "$SCRIPT_DIR/Makefile" ] && { [ ! -x "$SCRIPT_DIR/build/ppm-check" ] || [ ! -x "$SCRIPT_DIR/build/host-unit-tests" ]; }; then
  (cd "$SCRIPT_DIR" && make -s build/ppm-check build/host-unit-tests >/dev/null 2>&1) || true
fi

# One shared headless Weston for every script in this runner invocation cuts
# per-script compositor startup/teardown (~65 startups) while keeping each
# script's TMP/service runtime private. Scripts see it through a private
# symlink to wayland-test and fall back to a private Weston if the socket is
# absent; TRICH_HOST_TEST_PRIVATE_WESTON=1 forces the old per-script mode.
if [ "${TRICH_HOST_TEST_PRIVATE_WESTON:-0}" != 1 ]; then
  SHARED_WL_DIR="$LOG_DIR/wl"
  mkdir -p "$SHARED_WL_DIR"
  chmod 700 "$SHARED_WL_DIR" 2>/dev/null || true
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$SHARED_WL_DIR" setsid weston \
      --backend=headless-backend.so \
      --socket=wayland-test \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$LOG_DIR/weston.log" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$SHARED_WL_DIR" weston \
      --backend=headless-backend.so \
      --socket=wayland-test \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$LOG_DIR/weston.log" >/dev/null 2>&1 &
  fi
  SHARED_WL_PID=$!
  i=0
  while [ ! -S "$SHARED_WL_DIR/wayland-test" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$SHARED_WL_PID" 2>/dev/null; then
      break
    fi
    sleep 0.02
    i=$((i + 1))
  done
  if [ -S "$SHARED_WL_DIR/wayland-test" ]; then
    SHARED_WL_SOCKET="$SHARED_WL_DIR/wayland-test"
    export TRICH_HOST_TEST_WAYLAND_SOCKET="$SHARED_WL_SOCKET"
    printf 'runner: shared headless weston ready\n' >&2
  else
    printf 'runner: shared weston unavailable; scripts use private westons\n' >&2
    cat "$LOG_DIR/weston.log" >&2 || true
    kill -TERM "$SHARED_WL_PID" 2>/dev/null || true
    wait "$SHARED_WL_PID" 2>/dev/null || true
    SHARED_WL_PID=""
  fi
fi

if [ "$FAST" -eq 1 ]; then fast_label=yes; else fast_label=no; fi
if [ "$WITH_TOPLEVEL" -eq 1 ]; then top_label=yes; else top_label=no; fi
printf 'runner: selected %s script(s), skipped %s script(s), jobs=%s, timeout=%ss, fast=%s, with-toplevel=%s\n' \
  "${#SELECTED[@]}" "${#SKIPPED[@]}" "$JOBS" "$TIMEOUT_S" "$fast_label" "$top_label" >&2
printf 'runner: selected: %s\n' "${SELECTED[*]}" >&2
if [ "${#SKIPPED[@]}" -gt 0 ]; then
  printf 'runner: skipped: %s\n' "${SKIPPED[*]}" >&2
fi

declare -A RES_STATUS=()
declare -A RES_WALL=()
declare -A RES_EXIT=()
declare -A RES_KIND=()
for name in "${SELECTED[@]}"; do
  RES_STATUS["$name"]="not_run"
  RES_WALL["$name"]=0
  RES_EXIT["$name"]="null"
  RES_KIND["$name"]="${KIND_BY_NAME[$name]:-feature}"
done

run_job() {
  local name="$1"
  local script="${PATH_BY_NAME[$name]}"
  local log="$LOG_DIR/$name.log"
  local meta="$LOG_DIR/$name.meta"
  local start_ms end_ms wall_ms rc status

  start_ms=$(date +%s%3N)
  # Feature scripts reuse the runner's shared headless Weston. Top-level
  # scripts keep a fresh private Weston per script (still parallel-safe) so
  # clipboard/raw-key/host-state suites never inherit compositor state from
  # the long feature pass.
  if [ "${KIND_BY_NAME[$name]:-feature}" = toplevel ]; then
    TRICH_HOST_TEST_WAYLAND_SOCKET= timeout --kill-after=5 "$TIMEOUT_S" "$script" >"$log" 2>&1
  else
    timeout --kill-after=5 "$TIMEOUT_S" "$script" >"$log" 2>&1
  fi
  rc=$?
  end_ms=$(date +%s%3N)
  wall_ms=$(( end_ms - start_ms ))
  if [ "$rc" -eq 0 ]; then
    status=pass
  elif [ "$rc" -eq 124 ] || [ "$rc" -eq 137 ]; then
    status=timeout
  else
    status=fail
  fi
  printf '%s\t%s\t%s\n' "$status" "$wall_ms" "$rc" >"$meta.tmp"
  mv "$meta.tmp" "$meta"
}

TOTAL_START_MS=$(date +%s%3N)
declare -a PENDING=()
# Schedule serial jobs first (they run alone), then longest-weighted jobs first
# so slow scripts overlap instead of forming a tail.  SELECTED/list/JSON order
# stays deterministic (sorted by name).
while IFS=$'\t' read -r _first _w name; do
  [ -n "$name" ] || continue
  PENDING+=("$name")
done < <(
  for name in "${SELECTED[@]}"; do
    s_first=0
    [ "${SERIAL_BY_NAME[$name]}" -eq 1 ] && s_first=1
    printf '%s\t%s\t%s\n' "$s_first" "${WEIGHT_BY_NAME[$name]:-100}" "$name"
  done | LC_ALL=C sort -t $'\t' -k1,1nr -k2,2nr -k3,3
)
declare -a ACTIVE_PIDS=()
declare -A PID_NAME=()
FAILED=0
FIRST_FAIL_NAME=""
FIRST_FAIL_STATUS=""
FIRST_FAIL_EXIT=""
FIRST_FAIL_WALL=""

while [ "${#PENDING[@]}" -gt 0 ] || [ "${#ACTIVE_PIDS[@]}" -gt 0 ]; do
  while [ "$FAILED" -eq 0 ] && [ "${#PENDING[@]}" -gt 0 ]; do
    [ "${#ACTIVE_PIDS[@]}" -lt "$JOBS" ] || break
    name="${PENDING[0]}"
    if [ "${SERIAL_BY_NAME[$name]}" -eq 1 ] && [ "${#ACTIVE_PIDS[@]}" -gt 0 ]; then
      break
    fi
    PENDING=("${PENDING[@]:1}")
    run_job "$name" &
    pid=$!
    ACTIVE_PIDS+=("$pid")
    PID_NAME["$pid"]="$name"
    if [ "${SERIAL_BY_NAME[$name]}" -eq 1 ]; then
      break
    fi
  done

  if [ "${#ACTIVE_PIDS[@]}" -eq 0 ]; then
    break
  fi

  done_pid=""
  wait -n -p done_pid "${ACTIVE_PIDS[@]}" 2>/dev/null || true
  name="${PID_NAME[$done_pid]:-}"
  new_active=()
  for p in "${ACTIVE_PIDS[@]}"; do
    [ "$p" = "$done_pid" ] || new_active+=("$p")
  done
  ACTIVE_PIDS=("${new_active[@]}")
  if [ -n "$done_pid" ]; then
    unset 'PID_NAME[$done_pid]'
  fi
  [ -n "$name" ] || continue

  meta="$LOG_DIR/$name.meta"
  if [ -f "$meta" ]; then
    IFS=$'\t' read -r status wall_ms rc <"$meta"
  else
    status=fail
    wall_ms=0
    rc=1
  fi
  RES_STATUS["$name"]="$status"
  RES_WALL["$name"]="$wall_ms"
  RES_EXIT["$name"]="$rc"
  log="$LOG_DIR/$name.log"
  if [ -f "$log" ]; then
    cat "$log"
  fi
  printf 'runner: %s %s wall_ms=%s exit=%s\n' \
    "$(printf '%s' "$status" | tr '[:lower:]' '[:upper:]')" \
    "$name" "$wall_ms" "$rc" >&2
  if [ "$status" != pass ] && [ "$FAILED" -eq 0 ]; then
    FAILED=1
    FIRST_FAIL_NAME="$name"
    FIRST_FAIL_STATUS="$status"
    FIRST_FAIL_EXIT="$rc"
    FIRST_FAIL_WALL="$wall_ms"
  fi
done

TOTAL_END_MS=$(date +%s%3N)
TOTAL_WALL_MS=$(( TOTAL_END_MS - TOTAL_START_MS ))

for name in "${SELECTED[@]}"; do
  printf '%s\t%s\t%s\t%s\t%s\n' \
    "$name" "${RES_STATUS[$name]}" "${RES_WALL[$name]}" "${RES_EXIT[$name]}" "${RES_KIND[$name]}" \
    >>"$RESULTS_FILE"
done

printf 'runner: total wall_ms=%s (selected=%s skipped=%s jobs=%s timeout=%ss)\n' \
  "$TOTAL_WALL_MS" "${#SELECTED[@]}" "${#SKIPPED[@]}" "$JOBS" "$TIMEOUT_S" >&2
printf 'runner: slowest-first:\n' >&2
while IFS=$'\t' read -r name status wall rc kind; do
  printf '  wall_ms=%s status=%s exit=%s kind=%s %s\n' "$wall" "$status" "$rc" "$kind" "$name" >&2
done < <(LC_ALL=C sort -t $'\t' -k3,3nr -k1,1 "$RESULTS_FILE")

if [ -n "$JSON_PATH" ]; then
  mkdir -p -- "$(dirname -- "$JSON_PATH")"
  RESULTS_FILE="$RESULTS_FILE" JSON_PATH="$JSON_PATH" \
  TOTAL_WALL_MS="$TOTAL_WALL_MS" JOBS="$JOBS" TIMEOUT_S="$TIMEOUT_S" \
  FAST="$FAST" WITH_TOPLEVEL="$WITH_TOPLEVEL" \
  SELECTED_COUNT="${#SELECTED[@]}" SKIPPED_COUNT="${#SKIPPED[@]}" \
  SKIPPED_NAMES="${SKIPPED[*]:-}" node <<'NODE'
const fs = require('fs')
const rows = fs.readFileSync(process.env.RESULTS_FILE, 'utf8')
  .trim().split('\n').filter(Boolean).map((line) => {
    const [ name, status, wall, rc, kind ] = line.split('\t')
    return {
      name,
      kind: kind || 'feature',
      status,
      wall_ms: Number(wall),
      exit_code: rc === 'null' ? null : Number(rc)
    }
  })
const slowest = rows
  .filter((r) => r.status !== 'not_run')
  .slice()
  .sort((a, b) => b.wall_ms - a.wall_ms || a.name.localeCompare(b.name))
const skipped = process.env.SKIPPED_NAMES ? process.env.SKIPPED_NAMES.split(' ') : []
const features = rows.filter((r) => r.kind === 'feature')
const toplevel = rows.filter((r) => r.kind === 'toplevel')
const data = {
  schema: 'trich-host-tests/v1',
  timestamp: new Date().toISOString(),
  total_wall_ms: Number(process.env.TOTAL_WALL_MS),
  jobs: Number(process.env.JOBS),
  timeout_s: Number(process.env.TIMEOUT_S),
  fast: process.env.FAST === '1',
  with_toplevel: process.env.WITH_TOPLEVEL === '1',
  selected: Number(process.env.SELECTED_COUNT),
  feature_selected: features.length,
  toplevel_selected: toplevel.length,
  skipped: Number(process.env.SKIPPED_COUNT),
  skipped_scripts: skipped,
  scripts: rows,
  slowest: slowest.map((r) => r.name)
}
fs.writeFileSync(process.env.JSON_PATH, JSON.stringify(data, null, 2) + '\n')
NODE
  status=$?
  if [ "$status" -ne 0 ]; then
    printf 'runner: failed to write JSON %s\n' "$JSON_PATH" >&2
    exit 2
  fi
fi

if [ "$FAILED" -eq 1 ]; then
  stop_shared_weston
  printf 'runner: FAIL first failure: %s status=%s exit=%s wall_ms=%s log=%s\n' \
    "$FIRST_FAIL_NAME" "$FIRST_FAIL_STATUS" "$FIRST_FAIL_EXIT" \
    "$FIRST_FAIL_WALL" "$LOG_DIR/$FIRST_FAIL_NAME.log" >&2
  printf 'runner: logs preserved in %s\n' "$LOG_DIR" >&2
  exit 1
fi

stop_shared_weston
rm -rf -- "$LOG_DIR"
exit 0
