#!/bin/sh
# In-process/direct host harness + native PPM helper self-check (todo 089).
# Links host modules directly (no Weston/trich-host spawn per case) and
# validates pure logic/parser/metrics/escape/PPM-writer helpers; ppm-check is
# checked for exact success/failure behavior used by all feature scripts.
set -eu

cd "$(dirname "$0")/.."
if [ ! -x build/host-unit-tests ] || [ ! -x build/ppm-check ]; then
  make build/host-unit-tests build/ppm-check >/dev/null
fi
if [ "${TRICH_HOST_TEST_SELFTEST_INNER:-0}" != 1 ]; then
  ./build/host-unit-tests
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-unit.$$"
trap 'rm -rf "$TMP"' EXIT INT TERM
mkdir -p "$TMP"
printf 'P6\n4 4\n255\n' >"$TMP/a.ppm"
i=0
while [ "$i" -lt 16 ]; do
  printf '\036\036\036' >>"$TMP/a.ppm"
  i=$((i + 1))
done
printf '\377\000\000' | dd of="$TMP/a.ppm" bs=1 seek=15 conv=notrunc 2>/dev/null
./build/ppm-check ink "$TMP/a.ppm" 4 4 0 >/dev/null
./build/ppm-check halves "$TMP/a.ppm" 4 4 0 >/dev/null
if ./build/ppm-check ink "$TMP/a.ppm" 4 4 999 >/dev/null 2>&1; then
  echo "test: ppm-check accepted below-min ink" >&2
  exit 1
fi
if ./build/ppm-check ink "$TMP/missing.ppm" 4 4 0 >/dev/null 2>&1; then
  echo "test: ppm-check accepted missing file" >&2
  exit 1
fi

# Focused runner metadata/selection/JSON parity checks (skip in the nested
# runner invocation used to validate JSON/log lifecycle below).
if [ "${TRICH_HOST_TEST_SELFTEST_INNER:-0}" != 1 ]; then
  set -- tests/[0-9][0-9][0-9]-*.sh
  FEATURE_COUNT=$#
  LIST=$(./tests/run.sh --list)
  [ "$(printf '%s\n' "$LIST" | grep -c .)" -eq "$FEATURE_COUNT" ] || {
    echo "test: runner --list count mismatch (want $FEATURE_COUNT)" >&2
    exit 1
  }
  printf '%s\n' "$LIST" | grep -qx '005-host-inprocess.sh' || {
    echo "test: runner --list missing 005-host-inprocess.sh" >&2
    exit 1
  }
  LIST_FAST=$(./tests/run.sh --fast --list)
  [ "$(printf '%s\n' "$LIST_FAST" | grep -c .)" -eq $((FEATURE_COUNT - 4)) ] || {
    echo "test: runner --fast --list count mismatch" >&2
    exit 1
  }
  for skipped in 077-m7-windowed.sh 078-m7-tree-sitter.sh 101-messages.sh 186-spell-word-at-point.sh; do
    if printf '%s\n' "$LIST_FAST" | grep -qx "$skipped"; then
      echo "test: runner --fast --list included fast:0 script $skipped" >&2
      exit 1
    fi
  done
  LIST_TOP=$(./tests/run.sh --with-toplevel --list)
  [ "$(printf '%s\n' "$LIST_TOP" | grep -c .)" -eq $((FEATURE_COUNT + 5)) ] || {
    echo "test: runner --with-toplevel --list count mismatch" >&2
    exit 1
  }
  for top in test-clipboard.sh test-saveas.sh test-editops-legacy.sh test-editops-windowed.sh test-keys.sh; do
    printf '%s\n' "$LIST_TOP" | grep -qx "$top" || {
      echo "test: runner --with-toplevel --list missing $top" >&2
      exit 1
    }
  done
  ONLY_ONE=$(./tests/run.sh --only 005 --list)
  [ "$ONLY_ONE" = "005-host-inprocess.sh" ] || {
    echo "test: runner --only stem/prefix selection mismatch: $ONLY_ONE" >&2
    exit 1
  }
  if ./tests/run.sh --only no-such-script --list >/dev/null 2>&1; then
    echo "test: runner accepted unknown --only selector" >&2
    exit 1
  fi

  INNER_LOG="$TMP/inner-runner-log"
  INNER_JSON="$TMP/inner-runner.json"
  env -u TRICH_HOST_TEST_PRIVATE_WESTON \
    TRICH_HOST_TEST_SELFTEST_INNER=1 \
    TRICH_HOST_TEST_LOG_DIR="$INNER_LOG" \
    ./tests/run.sh --only 005,010 --jobs 2 --timeout 30 --retry 0 \
    --json "$INNER_JSON" >"$TMP/inner-runner.out" 2>"$TMP/inner-runner.err" || {
    cat "$TMP/inner-runner.out" "$TMP/inner-runner.err" >&2 || true
    echo "test: nested runner invocation failed" >&2
    exit 1
  }
  grep -q '^runner: shared headless weston ready$' "$TMP/inner-runner.err" || {
    cat "$TMP/inner-runner.err" >&2 || true
    echo "test: nested runner did not use shared headless weston" >&2
    exit 1
  }
  [ ! -e "$INNER_LOG" ] || {
    echo "test: runner left log dir after clean pass" >&2
    exit 1
  }
  node - "$INNER_JSON" "$FEATURE_COUNT" <<'NODE'
const fs = require('fs')
const data = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
const featureCount = Number(process.argv[3])
function fail(msg) { console.error('test: runner JSON ' + msg); process.exit(1) }
if (data.schema !== 'trich-host-tests/v1') fail('schema ' + data.schema)
if (data.selected !== 2 || data.feature_selected !== 2 ||
    data.toplevel_selected !== 0 || data.skipped !== featureCount - 2)
  fail('counts ' + JSON.stringify({ selected: data.selected,
    feature: data.feature_selected, toplevel: data.toplevel_selected,
    skipped: data.skipped }))
if (data.jobs !== 2 || data.timeout_s !== 30 || data.fast !== false ||
    data.with_toplevel !== false)
  fail('options metadata ' + JSON.stringify({ jobs: data.jobs,
    timeout: data.timeout_s, fast: data.fast, top: data.with_toplevel }))
if (!Array.isArray(data.scripts) || data.scripts.length !== 2)
  fail('scripts rows length')
const names = data.scripts.map((r) => r.name)
if (names[0] !== '005-host-inprocess.sh' || names[1] !== '010-core-host.sh')
  fail('deterministic row order ' + JSON.stringify(names))
for (const row of data.scripts) {
  if (row.kind !== 'feature' || row.status !== 'pass' ||
      row.exit_code !== 0 || !Number.isInteger(row.wall_ms) ||
      row.wall_ms <= 0 || 'retried' in row || 'attempts' in row)
    fail('row ' + JSON.stringify(row))
}
if (data.retried !== undefined || !Array.isArray(data.slowest) ||
    data.slowest.length !== 2 ||
    new Set(data.slowest).size !== 2 ||
    !data.slowest.every((n) => names.includes(n)))
  fail('retry/slowest metadata')
if (!Number.isInteger(data.total_wall_ms) || data.total_wall_ms <= 0 ||
    typeof data.timestamp !== 'string')
  fail('total/timestamp metadata')
NODE
fi

echo "test: PASS host in-process harness and native ppm-check"
