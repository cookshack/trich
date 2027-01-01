#!/bin/bash
set -euo pipefail

# Fast/only manifest: every stage still maps to an assertion group; --fast is a
# documented representative subset for worker gates (never used by full runs).
FAST_STAGES="1 2 3 5 6 7 8 10 12 15 22 26 27 33 34 40 42 43 45 46 47 48 50 51 52 54 57"

orig_args=("$@")
json_path=${TRICH_LOGIC_TEST_JSON:-}
# Conservative direct-runner default (todo 113): 3-way stage concurrency avoids
# timing flakes under sibling load; env/--jobs overrides are preserved (1..8).
jobs=${TRICH_LOGIC_TEST_JOBS:-3}
# Explicit reported retry policy for identified timing-sensitive stages
# (todo 113): only these stages are eligible; 0 disables. First-attempt
# failures stay in logs/JSON and deterministic failures still fail.
retry_max=${TRICH_LOGIC_TEST_RETRY:-2}
retry_stages=${TRICH_LOGIC_TEST_RETRY_STAGES:-17 25 53 54 60}
mode=full
only_spec=""
list_only=0
while [ "$#" -gt 0 ]; do
  case "$1" in
    --json)
      [ "$#" -ge 2 ] || { echo "test.sh: --json needs a path" >&2; exit 2; }
      json_path=$2
      shift 2
      ;;
    --json=*)
      json_path=${1#--json=}
      shift
      ;;
    --jobs)
      [ "$#" -ge 2 ] || { echo "test.sh: --jobs needs a value" >&2; exit 2; }
      jobs=$2
      shift 2
      ;;
    --jobs=*)
      jobs=${1#--jobs=}
      shift
      ;;
    --only)
      [ "$#" -ge 2 ] || { echo "test.sh: --only needs a stage list" >&2; exit 2; }
      only_spec=$2
      shift 2
      ;;
    --only=*)
      only_spec=${1#--only=}
      shift
      ;;
    --fast)
      mode=fast
      shift
      ;;
    --list)
      list_only=1
      shift
      ;;
    --retry)
      [ "$#" -ge 2 ] || { echo "test.sh: --retry needs a value" >&2; exit 2; }
      retry_max=$2
      shift 2
      ;;
    --retry=*)
      retry_max=${1#--retry=}
      shift
      ;;
    --retry-stages)
      [ "$#" -ge 2 ] || { echo "test.sh: --retry-stages needs a list" >&2; exit 2; }
      retry_stages=$2
      shift 2
      ;;
    --retry-stages=*)
      retry_stages=${1#--retry-stages=}
      shift
      ;;
    -h|--help)
      echo "usage: logic-go/test.sh [--json PATH] [--jobs N] [--fast] [--only LIST] [--list]"
      echo "  Optional per-stage timing JSON (also env TRICH_LOGIC_TEST_JSON)."
      echo "  --jobs N (env TRICH_LOGIC_TEST_JOBS, default 3, range 1..8): bounded"
      echo "  process/stage concurrency; 1 runs all 61 stages serially in order."
      echo "  Explicit --jobs/env overrides win; use 1-2 under heavy load."
      echo "  --retry N (env TRICH_LOGIC_TEST_RETRY, default 2, 0 disables):"
      echo "  retry a failed identified timing-sensitive stage up to N extra times;"
      echo "  first-attempt failures and retry counts/outcomes stay in logs/JSON."
      echo "  --retry-stages LIST (env TRICH_LOGIC_TEST_RETRY_STAGES, default"
      echo "  '17 25 53 54 60'): stage numbers eligible for reported retry."
      echo "  --fast: documented fast worker subset (does not replace full runs)."
      echo "  --only LIST: comma-separated stage numbers/ranges, e.g. 5,7,12-14."
      echo "  --list: print stage id, tier and name without running tests."
      exit 0
      ;;
    *)
      echo "test.sh: unknown option: $1" >&2
      exit 2
      ;;
  esac
done

if [ "$mode" = fast ] && [ -n "$only_spec" ]; then
  echo "test.sh: --fast and --only are mutually exclusive" >&2
  exit 2
fi
case "$jobs" in
  ''|*[!0-9]*) echo "test.sh: invalid --jobs: $jobs (must be 1..8)" >&2; exit 2 ;;
esac
if [ "$jobs" -lt 1 ] || [ "$jobs" -gt 8 ]; then
  echo "test.sh: invalid --jobs: $jobs (must be 1..8)" >&2
  exit 2
fi
# Bounded in-process root-test parallelism per shard: serial tests still run
# one at a time, while tests that explicitly call t.Parallel() may overlap up
# to this bound. jobs=1 keeps the historical fully serial path.
shard_parallel=${TRICH_LOGIC_TEST_SHARD_PARALLEL:-}
if [ -z "$shard_parallel" ]; then
  if [ "$jobs" -gt 1 ]; then
    shard_parallel=2
  else
    shard_parallel=1
  fi
fi
case "$shard_parallel" in
  ''|*[!0-9]*) echo "test.sh: invalid TRICH_LOGIC_TEST_SHARD_PARALLEL: $shard_parallel (must be 1..8)" >&2; exit 2 ;;
esac
if [ "$shard_parallel" -lt 1 ] || [ "$shard_parallel" -gt 8 ]; then
  echo "test.sh: invalid TRICH_LOGIC_TEST_SHARD_PARALLEL: $shard_parallel (must be 1..8)" >&2
  exit 2
fi
case "$retry_max" in
  ''|*[!0-9]*) echo "test.sh: invalid --retry: $retry_max (must be 0..10)" >&2; exit 2 ;;
esac
if [ "$retry_max" -gt 10 ]; then
  echo "test.sh: invalid --retry: $retry_max (must be 0..10)" >&2
  exit 2
fi
# Normalize retry stage list to space-separated integers and validate range.
RETRY_STAGE_MAP=" "
for tok in ${retry_stages//,/ }; do
  case "$tok" in
    ''|*[!0-9]*) echo "test.sh: invalid --retry-stages token: $tok" >&2; exit 2 ;;
  esac
  if [ "$tok" -lt 1 ] || [ "$tok" -gt 61 ]; then
    echo "test.sh: invalid --retry-stages stage: $tok (must be 1..61)" >&2
    exit 2
  fi
  RETRY_STAGE_MAP="$RETRY_STAGE_MAP$tok "
done

dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$dir/.." && pwd)
contract="$repo_root/contracts/trich-contract.mjs"
GO=${GO:-/home/matt/tools/m2/go/bin/go}
if [ ! -x "$GO" ]; then
  GO=$(command -v go)
fi

STAGE_IDS=(
  ""
  "1/40"
  "2/40"
  "3/40"
  "4/40"
  "5/40"
  "6/40"
  "7/40"
  "8/40"
  "9/40"
  "10/40"
  "11/40"
  "12/40"
  "13/40"
  "14/40"
  "15/40"
  "16/40"
  "17/40"
  "18/40"
  "19/40"
  "20/40"
  "21/40"
  "22/40"
  "23/40"
  "24/40"
  "25/40"
  "26/40"
  "27/40"
  "28/40"
  "29/40"
  "30/40"
  "31/40"
  "32/40"
  "33/40"
  "34/40"
  "35/40"
  "36/40"
  "37/40"
  "38/40"
  "39/40"
  "40/40"
  "41/40"
  "42/42"
  "43/43"
  "44/44"
  "45/45"
  "46/47"
  "47/47"
  "48/48"
  "49/49"
  "50/50"
  "51/51"
  "52/52"
  "53/53"
  "54/55"
  "55/55"
  "56/56"
  "57/57"
  "58/58"
  "59/59"
  "60/60"
  "61/61"
)
STAGE_NAMES=(
  ""
  "wrapper on-demand build"
  "Go unit tests (slow-subscriber nonblocking, view parity, audit sanitize)"
  "compile C baseline into temp dir (no writes under slice/)"
  "scenario parity vs C baseline + contract checks"
  "legacy v0 protocol sessions: direct-vs-protocol canonical output, file/point, error probes"
  "protocol v1 context service checks vs C baseline"
  "socket transport/auth/roles/multi-client/slow-subscriber/lifecycle checks"
  "legacy v0 raw protocol transcript parity vs C baseline"
  "oracle-flow fields (open-edit-save, search-forward, open-file-prompt)"
  "temp workspace cleanup"
  "agent CLI socket demo (headless edit/search/save, token/role, conflict)"
  "M3-T6 unified surfaces/layout/Code adapter/Dir checks"
  "M3-T5 restore/reattach schema, first frame, async Code/HTTP reattach, isolation, metrics"
  "M3-T4 version-keyed warm standby pool, isolation, fallback, cleanup, cold/warm/restore metrics"
  "M5-T1 live Dir watcher + file ops/marks/reveal checks"
  "M5-T2 Code/subagent attention + diff UX + open-file create checks"
  "M5-T7 protocol/socket/watcher/restore adversarial hardening + soak checks"
  "M6-T1 code-session create (fixture/HTTP/real-compatible, focus/seq/errors)"
  "M6-T12 expanded scenarios + C/Go byte-parity/contracts check"
  "M6-T10 edge fixture translation (two mains/streams/inbox/questions/restore)"
  "M6-T4 Code external-stream row cursor/selection/activation checks"
  "M6-T5 Dir mark consistency + bulk marked operations checks"
  "M6-T6 editor keymap search/prompt cursor/word motion checks"
  "M6-T7 restore attention cursor/scroll clamp/listing/fields/metadata checks"
  "M6-T8 Dir watcher pane-attached scope checks"
  "M6-T17 contracts validator bare (save) scenario/trace regression check"
  "todo 075 path-access checks for outside-workspace open/save + Dir listing/navigation + root/absolute canonical paths"
  "M6-T11 opencode HTTP/SSE adapter resilience edge checks"
  "M6-T19 agent CLI semantic code-row/code-session checks"
  "M6-T18 Dir watcher stale-mark pruning on out-of-band changes checks"
  "M6-T16 opencode event fidelity (info-only/option value/reattach settle/metadata) checks"
  "M6-T22 Code external row cursor/selection restore/reattach checks"
  "M7-T4 native query-replace (A-%) checks"
  "M7-T6 native Dir sort time/direction checks"
  "M7-T9 native pane close/max checks"
  "M7-T15 service large-file foundation checks"
  "M7-T16 windowed view v2 checks"
  "Dir default sort/navigation/scroll + large-tree watcher latency checks"
  "M8-T6 multi-adapter opencode manifest/routing/restore checks"
  "M8-T14 URL validation/redaction, discovery scope, metadata sanitization, restore/attention collisions"
  "native shell command in buffer / compile runner, roles, caps, timeout, restore, secrets"
  "S2/M8 per-buffer container mount privacy audit checks"
  "workspace-search service/agent-cli checks"
  "man page read service/socket/agent-cli checks"
  "regular editable buffer save audit checks"
  "Dir chmod/touch/link metadata and symlink file ops checks"
  "Dir hidden/backup visibility defaults/toggles/watcher/restore/agent-cli checks"
  "Electron-Bred edit keys/commands (A-d/A-Backspace/A-c/A-l/A-u/A-t/C-x t/A-=/C-A-a/C-A-e) checks"
  "opencode session discovery scope + explicit attach + sanitized diagnostics checks"
  "code-config agent/model catalogs, switching, status, create-with-model, restore + HTTP auth/redaction/errors checks"
  "service view snapshot hot path (long Code transcript, burst coalescing, inactive cache, revisions)"
  "native split pane resize ratios/addressing/clamp/close-split-max/restore checks"
  "service responsiveness under load (async large Dir nav/queue, watcher idle soak, concurrent Code stream, large-file open)"
  "focused duplicate-view targeting matrix (split duplication, removed-tab/history/scroll/pane close-max/attention/restore)"
  "todo 059/120 processes surface, procfs sampler, procps layout/cmdline top checks"
  "todo 066 tags++ provider: cached async multi-root symbol candidates, host picker service checks"
  "todo 039 bounded async VC/Git read service diff/status/log/hunks checks"
  "todo 067 live pure-Go syntactic symbol index provider, overlay/watcher/cache, references/workspace-symbol checks"
  "todo 076 native markdown parser/render/view/links/restore checks"
  "todo 069 opt-in LSP provider mock/security/fallback/lifecycle/perf checks"
  "todo 135 bounded host-window docker service op/security checks"
)

fast_contains() {
  case " $FAST_STAGES " in
    *" $1 "*) return 0 ;;
    *) return 1 ;;
  esac
}

if [ "$list_only" -eq 1 ]; then
  for seq in $(seq 1 61); do
    tier=full
    fast_contains "$seq" && tier=fast
    printf '%s\t%s\t%s\t%s\n' "$seq" "${STAGE_IDS[$seq]}" "$tier" "${STAGE_NAMES[$seq]}"
  done
  exit 0
fi

SELECTED=()
if [ "$mode" = fast ]; then
  for seq in $FAST_STAGES; do SELECTED+=("$seq"); done
elif [ -n "$only_spec" ]; then
  IFS=',' read -r -a __tokens <<<"$only_spec"
  for tok in "${__tokens[@]}"; do
    tok=${tok// /}
    [ -n "$tok" ] || continue
    case "$tok" in
      *-*)
        lo=${tok%-*}
        hi=${tok#*-}
        case "$lo$hi" in
          ''|*[!0-9]*) echo "test.sh: invalid --only token: $tok" >&2; exit 2 ;;
        esac
        if [ "$lo" -lt 1 ] || [ "$hi" -gt 61 ] || [ "$lo" -gt "$hi" ]; then
          echo "test.sh: --only range out of bounds: $tok" >&2; exit 2
        fi
        for ((seq = lo; seq <= hi; seq++)); do SELECTED+=("$seq"); done
        ;;
      *)
        case "$tok" in
          ''|*[!0-9]*) echo "test.sh: invalid --only token: $tok" >&2; exit 2 ;;
        esac
        if [ "$tok" -lt 1 ] || [ "$tok" -gt 61 ]; then
          echo "test.sh: --only stage out of bounds: $tok" >&2; exit 2
        fi
        SELECTED+=("$tok")
        ;;
    esac
  done
else
  for seq in $(seq 1 61); do SELECTED+=("$seq"); done
fi
# Deduplicate and restore ascending order while preserving selected set.
SEL_MAP=" "
for seq in "${SELECTED[@]}"; do SEL_MAP="$SEL_MAP$seq "; done
SELECTED=()
for seq in $(seq 1 61); do
  case "$SEL_MAP" in
    *" $seq "*) SELECTED+=("$seq") ;;
  esac
done
if [ "${#SELECTED[@]}" -eq 0 ]; then
  echo "test.sh: no stages selected" >&2
  exit 2
fi
selected_count=${#SELECTED[@]}
is_selected() {
  case "$SEL_MAP" in
    *" $1 "*) return 0 ;;
    *) return 1 ;;
  esac
}

if [ "${TRICH_HEAVY_LOCK_HELD:-0}" != 1 ]; then
  exec "$(CDPATH= cd -- "$dir/.." && pwd)/bin/with-heavy-lock" "$0" "${orig_args[@]}"
fi

tmp_base=${TRICH_TEST_TMP:-/tmp/opencode}
mkdir -p "$tmp_base"
tmp=$(mktemp -d "$tmp_base/trich-service-test-XXXXXX")
binary_cache="$tmp_base/trich-logic-go-test-binary-cache"
stages_dir="$tmp/stage-logs"
mkdir -p "$stages_dir"
gobin="$dir/.build/trich-service"
cbin="$tmp/trich-slice-c"
script_start_ms=$(date +%s%3N)
timing_written=0

ANY_FAIL=0
FAILED_SEQ=""
FAILED_SEQS=""
STAGE_BG_PIDS=()
flush_logs() {
  local i log
  for i in $(seq 1 61); do
    log="$stages_dir/$i.log"
    if [ -f "$log" ] && [ ! -e "$stages_dir/$i.printed" ]; then
      cat "$log"
      : >"$stages_dir/$i.printed"
    fi
  done
}

write_timing_json() {
  local rc=$1 stages_tsv total_ms now_ms
  [ "$timing_written" -eq 0 ] || return 0
  timing_written=1
  stages_tsv="$tmp/stages.tsv"
  : >"$stages_tsv"
  local seq meta id name wall status attempts retried first_status first_rc first_wall
  for seq in $(seq 1 61); do
    meta="$stages_dir/$seq.meta"
    [ -f "$meta" ] || continue
    attempts=1
    retried=0
    first_status="-"
    first_rc="-"
    first_wall=0
    IFS=$'\t' read -r id name wall status attempts retried first_status first_rc first_wall <"$meta"
    printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
      "$id" "$name" "$wall" "$status" "$attempts" "$retried" \
      "$first_status" "$first_rc" "$first_wall" >>"$stages_tsv"
  done
  now_ms=$(date +%s%3N)
  total_ms=$(( now_ms - script_start_ms ))
  [ "$total_ms" -ge 0 ] || total_ms=0
  STAGES_TSV="$stages_tsv" LOGIC_JSON_PATH="$json_path" \
  TOTAL_WALL_MS="$total_ms" STAGE_TOTAL=61 LOGIC_MODE="$mode" \
  LOGIC_JOBS="$jobs" LOGIC_SELECTED="$selected_count" node <<'NODE' || true
const fs = require('fs')
const raw = fs.readFileSync(process.env.STAGES_TSV, 'utf8').trim()
const rows = raw ? raw.split('\n').filter(Boolean).map((line) => {
  const [ id, name, wall, status, attempts, retried, firstStatus, firstRc, firstWall ] = line.split('\t')
  const row = { id, name, status, wall_ms: Number(wall) }
  if (retried === '1') {
    row.attempts = Number(attempts)
    row.retries = Number(attempts) - 1
    row.retried = true
    row.first_attempt = {
      status: firstStatus,
      exit_code: firstRc === '-' ? null : Number(firstRc),
      wall_ms: Number(firstWall)
    }
  }
  return row
}) : []
const total = Number(process.env.TOTAL_WALL_MS)
const slowest = rows.slice().sort((a, b) => b.wall_ms - a.wall_ms || a.id.localeCompare(b.id)).slice(0, 5)
const counts = {
  total: rows.length,
  pass: rows.filter((r) => r.status === 'pass').length,
  fail: rows.filter((r) => r.status === 'fail').length,
  unrun: Math.max(0, Number(process.env.STAGE_TOTAL) - rows.length)
}
const retriedRows = rows.filter((r) => r.retried === true)
const data = {
  schema: 'trich-logic-go-test/v1',
  timestamp: new Date().toISOString(),
  mode: process.env.LOGIC_MODE || 'full',
  jobs: Number(process.env.LOGIC_JOBS || 1),
  selected_count: Number(process.env.LOGIC_SELECTED || rows.length),
  total_wall_ms: total,
  counts,
  stages: rows,
  slowest: slowest.map((r) => ({ id: r.id, name: r.name, wall_ms: r.wall_ms, status: r.status }))
}
if (retriedRows.length > 0) {
  data.retried = retriedRows.length
  data.retried_stages = retriedRows.map((r) => r.id)
}
if (process.env.LOGIC_JSON_PATH) {
  fs.mkdirSync(require('path').dirname(process.env.LOGIC_JSON_PATH), { recursive: true })
  fs.writeFileSync(process.env.LOGIC_JSON_PATH, JSON.stringify(data, null, 2) + '\n')
}
console.error('test.sh: timing total_wall_ms=' + total + ' stages=' + counts.total +
  ' pass=' + counts.pass + ' fail=' + counts.fail + ' unrun=' + counts.unrun)
for (const r of slowest) {
  console.error('test.sh: slowest wall_ms=' + r.wall_ms + ' status=' + r.status +
    ' [' + r.id + '] ' + r.name)
}
for (const r of retriedRows) {
  console.error('test.sh: RETRY stage id=' + r.id + ' attempts=' + r.attempts +
    ' retries=' + r.retries +
    ' first_status=' + r.first_attempt.status +
    ' first_exit=' + r.first_attempt.exit_code +
    ' first_wall_ms=' + r.first_attempt.wall_ms + ' outcome=' + r.status)
}
NODE
}

cleanup() {
  local rc=$?
  local p
  for p in "${STAGE_BG_PIDS[@]}"; do
    kill -TERM "$p" 2>/dev/null || true
  done
  for p in "${STAGE_BG_PIDS[@]}"; do
    wait "$p" 2>/dev/null || true
  done
  STAGE_BG_PIDS=()
  write_timing_json "$rc"
  rm -rf "$tmp"
  return "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

fail() {
  echo "test.sh: FAIL $*" >&2
  exit 1
}

check_scenario() {
  local name="$1"
  local scn="$2"
  local case_dir="$tmp/scenario-$name"
  mkdir -p "$case_dir/cwork" "$case_dir/gwork"
  set +e
  (cd "$case_dir/cwork" && "$cbin" run "$scn" \
    --state "$case_dir/c.state" --frame "$case_dir/c.frame" --trace "$case_dir/c.trace") \
    >"$case_dir/c.out" 2>"$case_dir/c.err"
  local crc=$?
  (cd "$case_dir/gwork" && "$gobin" run "$scn" \
    --state "$case_dir/g.state" --frame "$case_dir/g.frame" --trace "$case_dir/g.trace") \
    >"$case_dir/g.out" 2>"$case_dir/g.err"
  local grc=$?
  set -e
  [ "$crc" = 0 ] || fail "$name: C baseline exited $crc: $(cat "$case_dir/c.err")"
  [ "$grc" = "$crc" ] || fail "$name: exit code want $crc, got $grc"
  cmp -s "$case_dir/c.out" "$case_dir/g.out" || fail "$name: stdout differs from C baseline"
  cmp -s "$case_dir/c.err" "$case_dir/g.err" || fail "$name: stderr differs from C baseline"
  local ext
  for ext in state frame trace; do
    cmp -s "$case_dir/c.$ext" "$case_dir/g.$ext" || fail "$name: .$ext differs from C baseline"
  done
  diff -ru "$case_dir/cwork" "$case_dir/gwork" >/dev/null || fail "$name: workspace differs from C baseline"
  if [ "$name" = open-edit-save ]; then
    printf 'alpha\nbeta\n' > "$tmp/expect-open"
    cmp -s "$case_dir/gwork/a.txt" "$tmp/expect-open" || fail "$name: saved a.txt bytes mismatch"
  fi
  if [ "$name" = events-all ]; then
    printf '> one\ntwo\n' > "$tmp/expect-all"
    cmp -s "$case_dir/gwork/note.txt" "$tmp/expect-all" || fail "$name: saved note.txt bytes mismatch"
  fi
  if [ "$name" = search-forward ]; then
    printf 'one\ntwo\nthree\nfour\n' > "$tmp/expect-search"
    cmp -s "$case_dir/gwork/search.txt" "$tmp/expect-search" || fail "$name: search.txt bytes changed"
  fi
  local check_out
  if ! check_out=$(node "$contract" check "$case_dir/g.state" "$case_dir/g.frame" "$case_dir/g.trace" 2>&1); then
    echo "$check_out" >&2
    fail "$name: contract check failed"
  fi
  echo "test.sh: PASS scenario byte-parity + contract check: $name ($(cat "$case_dir/g.out"))"
}

check_failure_parity() {
  local name="$1"
  local scn="$2"
  local case_dir="$tmp/fail-$name"
  mkdir -p "$case_dir/cwork" "$case_dir/gwork"
  set +e
  (cd "$case_dir/cwork" && "$cbin" run "$scn" \
    --state "$case_dir/c.state" --frame "$case_dir/c.frame" --trace "$case_dir/c.trace") \
    >"$case_dir/c.out" 2>"$case_dir/c.err"
  local crc=$?
  (cd "$case_dir/gwork" && "$gobin" run "$scn" \
    --state "$case_dir/g.state" --frame "$case_dir/g.frame" --trace "$case_dir/g.trace") \
    >"$case_dir/g.out" 2>"$case_dir/g.err"
  local grc=$?
  set -e
  [ "$crc" != 0 ] || fail "$name: expected nonzero baseline exit"
  [ "$grc" = "$crc" ] || fail "$name: exit code want $crc, got $grc"
  cmp -s "$case_dir/c.out" "$case_dir/g.out" || fail "$name: stdout differs from C baseline"
  cmp -s "$case_dir/c.err" "$case_dir/g.err" || fail "$name: stderr differs from C baseline"
  local ext
  for ext in state frame trace; do
    if [ -e "$case_dir/c.$ext" ] || [ -e "$case_dir/g.$ext" ]; then
      cmp -s "$case_dir/c.$ext" "$case_dir/g.$ext" || fail "$name: .$ext differs from C baseline"
    fi
  done
  echo "test.sh: PASS failure parity: $name (rc=$grc)"
}

stage_fn_1() {
"$dir/trich-service" --help >/dev/null
gobin="$dir/.build/trich-service"
[ -x "$gobin" ] || fail "wrapper did not build $gobin"
}

logic_test_binary_key() {
  ( cd "$dir" && {
      printf 'trich-logic-go-test-build-v1\n'
      GOTOOLCHAIN=local "$GO" env GOVERSION GOOS GOARCH 2>/dev/null || true
      printf 'cgo=%s cc=%s goflags=%s\n' "${CGO_ENABLED:-1}" "${CC:-cc}" "${GOFLAGS:-}"
      sha256sum go.mod
      find . -path './.build' -prune -o -type f -name '*.go' -print0 |
        LC_ALL=C sort -z | xargs -0 -r sha256sum
    } | sha256sum | cut -d' ' -f1 )
}

run_go_tests_sharded() {
  local gdir="$tmp/go-tests" shards=$jobs log testbin tests_list total_tests
  local sh t pattern started elapsed failed=0 pid need_build=0
  local pids=() sublog build_key cached_bin cache_tmp="" old="" times_file list_sha
  if [ "$jobs" -gt 1 ]; then
    shards=$((jobs + 3))
    [ "$shards" -le 8 ] || shards=8
  fi
  mkdir -p "$gdir" "$dir/.build"
  testbin="$dir/.build/logic-go.test"
  log="$gdir/build.log"
  if [ ! -x "$testbin" ]; then
    need_build=1
  elif [ -n "$(find "$dir" -path "$dir/.build" -prune -o -type f \( -name '*.go' -o -name go.mod \) -newer "$testbin" -print -quit)" ]; then
    need_build=1
  fi
  if [ "$need_build" -eq 1 ]; then
    build_key=$(logic_test_binary_key)
    cached_bin="$binary_cache/logic-go.test-$build_key"
    if [ -s "$cached_bin" ] && [ -x "$cached_bin" ] && \
       "$cached_bin" -test.list '^Test' >/dev/null 2>&1; then
      cp "$cached_bin" "$gdir/logic.test.reuse"
      chmod 0755 "$gdir/logic.test.reuse"
      mv -f "$gdir/logic.test.reuse" "$testbin"
      echo "go-test: reused cached test binary (key=$build_key)"
    else
      if ! (cd "$dir" && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 "$GO" test -c -o "$gdir/logic.test.build" .) >"$log" 2>&1; then
        echo "go-test: FAIL root test binary build"
        cat "$log"
        return 1
      fi
      mv "$gdir/logic.test.build" "$testbin"
      if mkdir -p "$binary_cache" 2>/dev/null; then
        cache_tmp=$(mktemp "$binary_cache/.logic-go.test.XXXXXX" 2>/dev/null || true)
        if [ -n "$cache_tmp" ] && cp "$testbin" "$cache_tmp" 2>/dev/null; then
          chmod 0755 "$cache_tmp"
          mv -f "$cache_tmp" "$cached_bin" 2>/dev/null || rm -f "$cache_tmp"
          while IFS= read -r old; do
            [ -n "$old" ] && rm -f "$old"
          done < <(ls -1t "$binary_cache"/logic-go.test-* 2>/dev/null | tail -n +9 || true)
        else
          [ -n "$cache_tmp" ] && rm -f "$cache_tmp"
        fi
      fi
    fi
  fi
  tests_list="$gdir/tests.txt"
  "$testbin" -test.list '^Test' 2>"$gdir/list.err" | grep '^Test' >"$tests_list" || true
  total_tests=$(wc -l <"$tests_list")
  if [ "$total_tests" -eq 0 ]; then
    echo "go-test: FAIL no tests listed"
    cat "$gdir/list.err" || true
    return 1
  fi
  list_sha=$(sha256sum "$tests_list" | cut -d' ' -f1)
  times_file="$dir/.build/logic-go.test.times.json"
  SHARDS_DIR="$gdir" TESTS_LIST="$tests_list" TESTS_LIST_SHA="$list_sha" \
  SHARD_COUNT="$shards" SHARD_PARALLEL="$shard_parallel" TIMES_PATH="$times_file" \
  node <<'NODE'
const fs = require('fs')
const path = require('path')
const tests = fs.readFileSync(process.env.TESTS_LIST, 'utf8').split('\n').filter(Boolean)
const shards = Number(process.env.SHARD_COUNT)
const par = Number(process.env.SHARD_PARALLEL)
const hash = process.env.TESTS_LIST_SHA
let times = {}
let parallel = {}
let source = 'round-robin'
try {
  const data = JSON.parse(fs.readFileSync(process.env.TIMES_PATH, 'utf8'))
  if (data && data.schema === 'trich-logic-go-test-times/v1' &&
      data.test_list_sha256 === hash && data.tests && typeof data.tests === 'object') {
    for (const [name, v] of Object.entries(data.tests)) {
      if (typeof v === 'number' && Number.isFinite(v) && v >= 0 && v <= 600) times[name] = v
    }
    if (Array.isArray(data.parallel)) {
      for (const name of data.parallel) if (typeof name === 'string') parallel[name] = true
    }
    if (Object.keys(times).length > 0) source = 'timing'
    else { times = {}; parallel = {} }
  }
} catch (_) { times = {}; parallel = {} }
const bins = []
for (let i = 0; i < shards; i++) bins.push({ names: [], serial: 0, parallel: 0 })
if (source === 'timing') {
  const DEFAULT = 0.05
  const items = tests.map((name) => {
    const known = Object.prototype.hasOwnProperty.call(times, name)
    const d = known ? Math.max(0, times[name]) : DEFAULT
    const p = parallel[name] === true
    return { name, d, p }
  })
  items.sort((a, b) => (b.d - a.d) || (a.name < b.name ? -1 : (a.name > b.name ? 1 : 0)))
  for (const it of items) {
    let best = 0
    let bestScore = Infinity
    for (let i = 0; i < shards; i++) {
      const b = bins[i]
      const ser = b.serial + (it.p ? 0 : it.d)
      const pl = b.parallel + (it.p ? it.d : 0)
      const score = ser + pl / par
      if (score < bestScore - 1e-9 || (Math.abs(score - bestScore) <= 1e-9 && i < best)) {
        bestScore = score
        best = i
      }
    }
    const b = bins[best]
    b.names.push(it.name)
    if (it.p) b.parallel += it.d
    else b.serial += it.d
  }
} else {
  tests.forEach((name, i) => bins[i % shards].names.push(name))
}
const sets = bins.map((b) => new Set(b.names))
for (let s = 0; s < shards; s++) {
  const lines = tests.filter((name) => sets[s].has(name))
  fs.writeFileSync(path.join(process.env.SHARDS_DIR, `shard-${s + 1}.txt`),
    lines.join('\n') + (lines.length ? '\n' : ''))
}
console.error('test.sh: go-test shard plan source=' + source + ' shards=' + shards +
  ' parallel=' + par + ' known=' + Object.keys(times).length + '/' + tests.length)
NODE
  sublog="$gdir/subpackages.log"
  ( cd "$dir" && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 "$GO" test -count=1 ./cmd/... ./internal/... ) >"$sublog" 2>&1 &
  pids+=("$!")
  started=$SECONDS
  for sh in $(seq 1 "$shards"); do
    [ -s "$gdir/shard-$sh.txt" ] || continue
    pattern=""
    while IFS= read -r t; do
      if [ -z "$pattern" ]; then pattern="$t"; else pattern="$pattern|$t"; fi
    done <"$gdir/shard-$sh.txt"
    (
      cd "$dir" && "$testbin" -test.count=1 -test.parallel="$shard_parallel" -test.timeout 240s -test.v -test.run "^($pattern)$" >"$gdir/shard-$sh.log" 2>&1
    ) &
    pids+=("$!")
  done
  for pid in "${pids[@]}"; do
    if ! wait "$pid"; then failed=1; fi
  done
  elapsed=$((SECONDS - started))
  if [ "$failed" -ne 0 ]; then
    echo "go-test: FAIL shards=$shards tests=$total_tests parallel=$shard_parallel elapsed=${elapsed}s"
    for sh in $(seq 1 "$shards"); do
      if [ -f "$gdir/shard-$sh.log" ] && grep -q '^FAIL$' "$gdir/shard-$sh.log"; then
        echo "--- go-test shard $sh failure log ---"
        cat "$gdir/shard-$sh.log"
      fi
    done
    echo "--- go-test subpackages log ---"
    cat "$sublog"
    return 1
  fi
  SHARDS_DIR="$gdir" TESTS_LIST="$tests_list" TESTS_LIST_SHA="$list_sha" \
  SHARD_COUNT="$shards" TIMES_PATH="$times_file" node <<'NODE' || echo "go-test: WARN could not record test timings" >&2
const fs = require('fs')
const path = require('path')
const shards = Number(process.env.SHARD_COUNT)
const tests = fs.readFileSync(process.env.TESTS_LIST, 'utf8').split('\n').filter(Boolean)
const allowed = new Set(tests)
const times = {}
const parallel = new Set()
for (let s = 1; s <= shards; s++) {
  const file = path.join(process.env.SHARDS_DIR, `shard-${s}.log`)
  if (!fs.existsSync(file)) continue
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    let m = /^--- (?:PASS|FAIL|SKIP): (\S+) \(([0-9.]+)s\)$/.exec(line)
    if (m && allowed.has(m[1])) {
      const elapsed = Number(m[2])
      if (Number.isFinite(elapsed) && elapsed >= 0 && elapsed <= 600) times[m[1]] = elapsed
      continue
    }
    m = /^=== PAUSE (\S+)$/.exec(line)
    if (m && allowed.has(m[1])) parallel.add(m[1])
  }
}
if (Object.keys(times).length === 0) process.exit(0)
const data = {
  schema: 'trich-logic-go-test-times/v1',
  updated: new Date().toISOString(),
  test_list_sha256: process.env.TESTS_LIST_SHA,
  tests: times,
  parallel: [...parallel].sort()
}
const target = process.env.TIMES_PATH
const tmp = target + '.tmp.' + process.pid
fs.writeFileSync(tmp, JSON.stringify(data, null, 2) + '\n')
fs.renameSync(tmp, target)
NODE
  echo "go-test: PASS tests=$total_tests shards=$shards parallel=$shard_parallel elapsed=${elapsed}s"
  cat "$sublog"
}

stage_fn_2() {
  run_go_tests_sharded
}

# Run a focused in-process Go assertion group (used by stages converted from
# standalone Node check scripts). Reuses the built test binary when fresh and
# falls back to `go test -run`; failures surface the focused test output.
run_go_group() {
  local pattern=$1 testbin="$dir/.build/logic-go.test"
  if [ -x "$testbin" ] && [ -z "$(find "$dir" -path "$dir/.build" -prune -o -type f \( -name '*.go' -o -name go.mod \) -newer "$testbin" -print -quit)" ]; then
    (cd "$dir" && "$testbin" -test.count=1 -test.timeout 120s -test.run "$pattern")
  else
    (cd "$dir" && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 "$GO" test -count=1 -timeout 120s -run "$pattern" .)
  fi
}

stage_fn_3() {
cc=${CC:-cc}
"$cc" -O0 -std=c11 -Wall -Wextra -D_POSIX_C_SOURCE=200809L \
  -o "$tmp/trich-slice-c" \
  "$repo_root/slice/trich_slice.c" \
  "$repo_root/slice/sexpr.c" \
  "$repo_root/slice/scenario.c" \
  "$repo_root/slice/protocol.c" \
  "$repo_root/slice/cli.c"
cbin="$tmp/trich-slice-c"
}

stage_fn_4() {
check_scenario open-edit-save "$repo_root/scenarios/open-edit-save.scn"
check_scenario search-forward "$repo_root/host-wayland/search-forward.scn"
check_scenario events-all "$repo_root/scenarios/examples/events-all.scn"
check_scenario newline-indent "$repo_root/scenarios/examples/newline-indent.scn"
check_scenario dabbrev-complete "$repo_root/scenarios/examples/dabbrev-complete.scn"
check_scenario set-selection "$repo_root/scenarios/examples/set-selection.scn"
check_scenario open-line "$repo_root/scenarios/examples/open-line.scn"
check_scenario sort-lines "$repo_root/scenarios/examples/sort-lines.scn"
check_scenario overwrite-mode "$repo_root/scenarios/examples/overwrite-mode.scn"
check_failure_parity bad-scn "$repo_root/scenarios/malformed/bad.scn"
check_failure_parity bad-syntax "$repo_root/scenarios/malformed/bad-syntax.state"
}

stage_fn_5() {
node "$dir/protocol-check.mjs" "$gobin"
}

stage_fn_6() {
node "$dir/protocol-v1-check.mjs" "$gobin" "$cbin"
}

stage_fn_7() {
node "$dir/socket-check.mjs" "$gobin"
}

stage_fn_8() {
mkdir -p "$tmp/proto/cwork/sub" "$tmp/proto/gwork/sub"
printf 'one\ntwo\nthree\nfour\n' > "$tmp/proto/cwork/sub/a.txt"
cp "$tmp/proto/cwork/sub/a.txt" "$tmp/proto/gwork/sub/a.txt"
cat > "$tmp/proto/requests.jsonl" <<'EOF'
{"op":"state"}
{"op":"open","path":"missing.txt"}
{"op":"open","path":"../sub/a.txt"}
{"op":"apply","event":["open"]}
{"op":"apply","event":["bogus","x"]}
{"op":"save"}
{"op":"open","path":"sub/a.txt"}
{"op":"apply","event":["key","C-s"]}
{"op":"apply","event":["type","three"]}
{"op":"state"}
{"op":"apply","event":["key","Backspace"]}
{"op":"apply","event":["key","C-g"]}
{"op":"apply","event":["command","set-mark"]}
{"op":"apply","event":["command","set-point",2]}
{"op":"apply","event":["key","C-d"]}
{"op":"apply","event":["key","Backspace"]}
{"op":"apply","event":["command","set-point",-1]}
{"op":"apply","event":["resize",40,10]}
{"op":"apply","event":["inject","shell","s1","build ok\n"]}
{"op":"apply","event":["inject","lsp","l1","m","{}"]}
{"op":"apply","event":["key","C-/"]}
{"op":"apply","event":["key","C-x C-r"]}
{"op":"apply","event":["key","C-x C-f"]}
{"op":"apply","event":["type","sub/a.txt"]}
{"op":"apply","event":["key","Enter"]}
{"op":"state"}
{"op":"save","path":"sub/saved.txt"}
{"op":"invalid-op"}
{"op":"apply","event":["command","frobnicate"]}
{"op":"state"}
{"op":"state"} trailing
not json
{"op":5}
{}
{"op":"state"}
EOF
set +e
(cd "$tmp/proto/cwork" && "$cbin" --protocol stdio < "$tmp/proto/requests.jsonl") \
  >"$tmp/proto/c.out" 2>"$tmp/proto/c.err"
crc=$?
(cd "$tmp/proto/gwork" && "$gobin" --protocol stdio < "$tmp/proto/requests.jsonl") \
  >"$tmp/proto/g.out" 2>"$tmp/proto/g.err"
grc=$?
set -e
[ "$crc" = 0 ] || fail "protocol C baseline exited $crc"
[ "$grc" = "$crc" ] || fail "protocol exit code want $crc, got $grc"
cmp -s "$tmp/proto/c.out" "$tmp/proto/g.out" || fail "protocol transcript differs from C baseline"
cmp -s "$tmp/proto/c.err" "$tmp/proto/g.err" || fail "protocol stderr differs from C baseline"
diff -ru "$tmp/proto/cwork" "$tmp/proto/gwork" >/dev/null || fail "protocol workspace differs from C baseline"
printf '{"op":"state"}\n' | "$gobin" --protocol stdio >/dev/null || fail "protocol without workspace flag failed"
echo "test.sh: PASS raw protocol parity vs C baseline ($(wc -l < "$tmp/proto/g.out") response lines)"
}

stage_fn_9() {
node "$dir/oracle-flow.mjs" "$gobin" >"$tmp/oracle-go.out"
node "$dir/oracle-flow.mjs" "$cbin" >"$tmp/oracle-c.out"
grep -v '^oracle-flow: PASS all ' "$tmp/oracle-go.out" > "$tmp/oracle-go.cmp"
grep -v '^oracle-flow: PASS all ' "$tmp/oracle-c.out" > "$tmp/oracle-c.cmp"
cmp -s "$tmp/oracle-go.cmp" "$tmp/oracle-c.cmp" || fail "oracle-flow fields differ from C baseline"
echo "test.sh: PASS oracle-flow fields vs C baseline (3 scenarios)"
}

stage_fn_10() {
before=$(find /tmp/opencode -maxdepth 1 -type d -name 'trich-slice-*' ! -name 'trich-service-*' 2>/dev/null | sort || true)
"$gobin" run "$repo_root/scenarios/open-edit-save.scn" \
  --state "$tmp/tmpw.state" --frame "$tmp/tmpw.frame" --trace "$tmp/tmpw.trace" >/dev/null
printf '{"op":"state"}\n' | "$gobin" --protocol stdio >/dev/null
after=$(find /tmp/opencode -maxdepth 1 -type d -name 'trich-slice-*' ! -name 'trich-service-*' 2>/dev/null | sort || true)
[ "$before" = "$after" ] || fail "temporary workspace was left behind"
echo "test.sh: PASS temp workspaces removed on exit"
}

stage_fn_11() {
node "$repo_root/agent-cli/socket-demo.mjs"
}

stage_fn_12() {
node "$dir/unified-check.mjs" "$gobin"
}

stage_fn_13() {
node "$dir/restore-check.mjs" "$gobin"
}

stage_fn_14() {
node "$dir/warm-check.mjs" "$gobin"
}

stage_fn_15() {
node "$dir/dir-check.mjs" "$gobin"
}

stage_fn_16() {
node "$dir/code-ux-check.mjs" "$gobin"
}

stage_fn_17() {
node "$dir/hardening-check.mjs" "$gobin"
}

stage_fn_18() {
node "$dir/code-session-check.mjs" "$gobin"
}

stage_fn_19() {
node "$dir/scenario-expansion-check.mjs" "$gobin"
}

stage_fn_20() {
node "$repo_root/m6/fixture-edge-check.mjs" "$gobin"
}

stage_fn_21() {
node "$dir/code-row-check.mjs" "$gobin"
}

stage_fn_22() {
node "$dir/dir-bulk-check.mjs" "$gobin"
}

stage_fn_23() {
node "$dir/editor-keymap-check.mjs" "$gobin"
}

stage_fn_24() {
node "$dir/restore-state-check.mjs" "$gobin"
}

stage_fn_25() {
node "$dir/dir-watch-scope-check.mjs" "$gobin"
}

stage_fn_26() {
node "$repo_root/contracts/validator-check.mjs"
}

stage_fn_27() {
node "$dir/path-access-check.mjs" "$gobin"
}

stage_fn_28() {
node "$dir/opencode-http-edge-check.mjs" "$gobin"
}

stage_fn_29() {
node "$repo_root/agent-cli/semantic-demo.mjs"
}

stage_fn_30() {
node "$dir/dir-watch-marks-check.mjs" "$gobin"
}

stage_fn_31() {
node "$dir/opencode-event-fidelity-check.mjs" "$gobin"
}

stage_fn_32() {
node "$dir/restore-row-check.mjs" "$gobin"
}

stage_fn_33() {
run_go_group '^TestQueryReplace'
}

stage_fn_34() {
node "$dir/dir-sort-check.mjs" "$gobin"
}

stage_fn_35() {
node "$dir/pane-close-check.mjs" "$gobin"
}

stage_fn_36() {
node "$dir/large-file-check.mjs" "$gobin"
}

stage_fn_37() {
node "$dir/windowed-view-check.mjs" "$gobin"
}

stage_fn_38() {
node "$dir/dir-latency-check.mjs" "$gobin"
}

stage_fn_39() {
node "$dir/multi-adapter-check.mjs" "$gobin"
}

stage_fn_40() {
node "$dir/audit-fixes-check.mjs" "$gobin"
}

stage_fn_41() {
node "$dir/shell-check.mjs" "$gobin"
}

stage_fn_42() {
node "$dir/container-mount-audit-check.mjs"
}

stage_fn_43() {
node "$dir/../agent-cli/workspace-search-demo.mjs"
}

stage_fn_44() {
node "$dir/man-check.mjs" "$gobin"
node "$repo_root/agent-cli/man-demo.mjs"
}

stage_fn_45() {
run_go_group '^(TestSave|TestRestoreKillRingClipboardNotPersistedOrLeaked)'
}

stage_fn_46() {
node "$dir/dir-fileops-check.mjs" "$gobin"
}

stage_fn_47() {
node "$dir/dir-visibility-check.mjs" "$gobin"
}

stage_fn_48() {
node "$dir/editkeys-check.mjs" "$gobin" "$cbin"
}

stage_fn_49() {
node "$dir/opencode-session-scope-check.mjs" "$gobin"
}

stage_fn_50() {
node "$dir/opencode-code-config-check.mjs" "$gobin"
}

stage_fn_51() {
node "$dir/snapshot-hotpath-check.mjs" "$gobin"
}

stage_fn_52() {
run_go_group '^TestPaneResizeAcceptance'
}

stage_fn_53() {
node "$dir/service-responsive-check.mjs" "$gobin"
}

stage_fn_54() {
run_go_group '^TestDuplicateViewMatrix'
}

stage_fn_55() {
node "$dir/processes-check.mjs" "$gobin"
}

stage_fn_56() {
node "$dir/symbols-check.mjs" "$gobin"
}

stage_fn_57() {
node "$dir/vc-check.mjs" "$gobin"
}

stage_fn_58() {
node "$dir/symbol-index-check.mjs" "$gobin"
}

stage_fn_59() {
run_go_group '^TestMarkdown'
}

stage_fn_60() {
node "$dir/symbol-lsp-check.mjs" "$gobin"
}

stage_fn_61() {
node "$dir/docker-check.mjs" "$gobin"
}

run_stage_task() {
  local seq=$1 fn=$2
  local id="${STAGE_IDS[$seq]}" name="${STAGE_NAMES[$seq]}"
  local start_ms end_ms wall_ms rc status log meta attempt_log
  local attempt=1 total_wall=0 first_status="" first_rc="" first_wall=""
  local retried=0 a
  log="$stages_dir/$seq.log"
  meta="$stages_dir/$seq.meta"
  while :; do
    attempt_log="$stages_dir/$seq.attempt$attempt.log"
    start_ms=$(date +%s%3N)
    set +e
    ( set -euo pipefail; "$fn" ) >"$attempt_log" 2>&1
    rc=$?
    set -e
    end_ms=$(date +%s%3N)
    wall_ms=$(( end_ms - start_ms ))
    [ "$wall_ms" -ge 0 ] || wall_ms=0
    total_wall=$(( total_wall + wall_ms ))
    if [ "$rc" -eq 0 ]; then
      status=pass
    else
      status=fail
    fi
    # Retry only identified timing-sensitive selected stages; record the first
    # failed attempt and keep its log in the combined stage log/JSON.
    if [ "$status" = fail ] && [ "$retry_max" -gt 0 ] && \
       [ "$attempt" -le "$retry_max" ]; then
      case "$RETRY_STAGE_MAP" in
        *" $seq "*) ;;
        *) break ;;
      esac
      if [ -z "$first_status" ]; then
        first_status="$status"
        first_rc="$rc"
        first_wall="$wall_ms"
      fi
      attempt=$((attempt + 1))
      retried=1
      continue
    fi
    break
  done
  printf '[%s] %s\n' "$id" "$name" >"$log"
  for ((a = 1; a <= attempt; a++)); do
    if [ "$attempt" -gt 1 ]; then
      if [ "$a" -eq 1 ]; then
        printf 'test.sh: === stage %s attempt %s/%s failed; retrying ===\n' \
          "$id" "$a" "$attempt" >>"$log"
      else
        printf 'test.sh: === stage %s attempt %s/%s ===\n' \
          "$id" "$a" "$attempt" >>"$log"
      fi
    fi
    cat "$stages_dir/$seq.attempt$a.log" >>"$log"
    rm -f "$stages_dir/$seq.attempt$a.log"
  done
  [ -n "$first_status" ] || { first_status="-"; first_rc="-"; first_wall=0; }
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$id" "$name" "$total_wall" "$status" "$attempt" "$retried" \
    "$first_status" "$first_rc" "$first_wall" >"$meta.tmp"
  mv "$meta.tmp" "$meta"
  printf '%s\n' "$rc" >"$meta.rc"
}

run_one() {
  local seq=$1
  if [ "$ANY_FAIL" -ne 0 ]; then
    return 0
  fi
  run_stage_task "$seq" "stage_fn_$seq"
  flush_logs
  if [ "$(cat "$stages_dir/$seq.meta.rc")" -ne 0 ]; then
    ANY_FAIL=1
    FAILED_SEQ=$seq
    FAILED_SEQS="$FAILED_SEQS $seq"
  fi
}

run_parallel() {
  local pending=("$@") active=() pid seq done_pid
  local -A PID_SEQ=()
  while [ "${#pending[@]}" -gt 0 ] || [ "${#active[@]}" -gt 0 ]; do
    while [ "$ANY_FAIL" -eq 0 ] && [ "${#pending[@]}" -gt 0 ] && [ "${#active[@]}" -lt "$jobs" ]; do
      seq="${pending[0]}"
      pending=("${pending[@]:1}")
      run_stage_task "$seq" "stage_fn_$seq" &
      pid=$!
      active+=("$pid")
      PID_SEQ["$pid"]="$seq"
    done
    STAGE_BG_PIDS=("${active[@]}")
    if [ "${#active[@]}" -eq 0 ]; then
      break
    fi
    done_pid=""
    wait -n -p done_pid "${active[@]}" 2>/dev/null || true
    seq="${PID_SEQ[$done_pid]:-}"
    active=()
    for pid in "${!PID_SEQ[@]}"; do
      [ "$pid" = "$done_pid" ] && continue
      active+=("$pid")
    done
    if [ -n "$done_pid" ]; then
      unset 'PID_SEQ[$done_pid]'
    fi
    if [ -n "$seq" ]; then
      if [ -f "$stages_dir/$seq.meta.rc" ] && [ "$(cat "$stages_dir/$seq.meta.rc")" -ne 0 ]; then
        if [ "$ANY_FAIL" -eq 0 ]; then
          ANY_FAIL=1
          FAILED_SEQ=$seq
        fi
        FAILED_SEQS="$FAILED_SEQS $seq"
      fi
    fi
  done
  STAGE_BG_PIDS=()
}

# Stage dependency/ordering classification:
# - 1 (wrapper build), 2 (sharded Go tests), 3 (C baseline), 26 (contracts) and
#   42 (container mount audit) are prerequisites/fast leaf checks and run as
#   one bounded phase; every later stage consumes the built Go/C binaries.
# - Scenarios run without a workspace flag use process cwd (legacy temp path removed)
#   workspaces; stages 10/19 snapshot only those while concurrent checks own
#   `trich-service-*` roots, so they no longer require a global barrier.
# - All remaining stages own per-stage temp dirs/runtime sockets and may run
#   with bounded jobs; longest stages are scheduled first.
# - # serial:14 warm standby pool asserts a 25 ms warm-under-3-job-load max;
#   it runs after the pool so its explicit 3-job load fixture is not disturbed
#   by sibling stages. Stages 13/37/38/53 retain their bounds under the pool
#   (jobs 1 remains the full serial order).
# - Stage 4/6/8/48 consume cbin from stage 3; stage 1/3 finish before the pool.
SERIAL_STAGES="14"
POOL_ORDER=(53 38 36 11 19 17 13 41 35 23 28 32 37 29 31 39 33 34 48 4 25 30 15 44 12 24 22 5 6 7 8 9 10 16 18 20 21 27 40 43 45 46 47 49 50 51 52 54 55 56 57 58 59 60 61)
# Share the C baseline compiled by stage 3 with scripts that compare against it
# (each still compiles its own copy for standalone runs when the env is absent).
export TRICH_C_BIN="$cbin"
if [ "$jobs" -eq 1 ]; then
  for seq in "${SELECTED[@]}"; do
    run_one "$seq"
  done
else
  phase0=()
  for seq in 1 3 26 42; do
    is_selected "$seq" && phase0+=("$seq")
  done
  if [ "${#phase0[@]}" -gt 0 ]; then
    run_parallel "${phase0[@]}"
    flush_logs
  fi
  if [ "$ANY_FAIL" -eq 0 ]; then
    pool=()
    if is_selected 2; then pool+=(2); fi
    for seq in "${POOL_ORDER[@]}"; do
      is_selected "$seq" || continue
      case " ${phase0[*]:-} " in *" $seq "*) continue ;; esac
      case " $SERIAL_STAGES " in *" $seq "*) continue ;; esac
      pool+=("$seq")
    done
    if [ "${#pool[@]}" -gt 0 ]; then
      run_parallel "${pool[@]}"
      flush_logs
    fi
  fi
  if [ "$ANY_FAIL" -eq 0 ]; then
    for seq in $SERIAL_STAGES; do
      is_selected "$seq" && run_one "$seq"
      flush_logs
    done
  fi
fi
flush_logs

if [ "$ANY_FAIL" -eq 0 ]; then
  for seq in "${SELECTED[@]}"; do
    if [ ! -f "$stages_dir/$seq.meta" ]; then
      echo "test.sh: FAIL internal scheduler error: selected stage $seq did not run" >&2
      ANY_FAIL=1
      FAILED_SEQ=$seq
      FAILED_SEQS="$FAILED_SEQS $seq"
    fi
  done
fi

if [ "$ANY_FAIL" -ne 0 ]; then
  for seq in $FAILED_SEQS; do
    [ -n "$seq" ] || continue
    echo "test.sh: FAIL stage seq=$seq id=${STAGE_IDS[$seq]} name=${STAGE_NAMES[$seq]} log=$stages_dir/$seq.log" >&2
    [ -f "$stages_dir/$seq.log" ] && cat "$stages_dir/$seq.log" >&2 || true
  done
  exit 1
fi
echo "PASS all M5-T1 Dir watcher/file-ops + M5-T2 attention/diff/Code UX + M5-T7 hardening/soak + M6-T1 code-session + M6-T12 scenario parity + M6-T10 edge fixture + M6-T4 code-row + M6-T5 dir-marks/bulk + M6-T6 editor-keymap + M6-T6b editkeys + M6-T7 restore-state + M6-T8 dir-watch-scope + M6-T17 contracts-validator + path-access + M6-T11 opencode-http-edge + M6-T19 agent-cli-semantic + M6-T18 dir-watch-marks + M6-T16 opencode-event-fidelity + M6-T22 restore-row + M7-T4 query-replace + M7-T6 dir-sort + M7-T9 pane-close + M7-T15 large-file + M7-T16 windowed-view + M3-T4 warm standby + M3-T5 restore/reattach + M3-T6 unified + M3-T3 socket/roles/agent-CLI tests + M8-T6 multi-adapter + M8-T14 audit fixes + opencode session scope/attach/diagnostics + Dir chmod/touch/link file ops + Dir hidden/backup visibility + view snapshot hot path external caches/coalescing + duplicate-view targeting matrix + service responsiveness under load + VC/Git read service (and M3-T1/M2-T2)"
