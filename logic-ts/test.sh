#!/usr/bin/env bash
# M2-T3 verification: QuickJS slice backend vs the C baseline, contract checks,
# and the M2-T0 stdio protocol acceptance test.
set -u

LOGIC_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(dirname "$LOGIC_DIR")
REPO_ROOT=$(dirname "$REPO_ROOT")
QJS=${QJS:-/home/matt/tools/m2/quickjs-2025-09-13/qjs}
CC=${CC:-cc}
TS_BIN="$LOGIC_DIR/trich-service-ts"
CONTRACT="$REPO_ROOT/contracts/trich-contract.mjs"

if [ ! -x "$QJS" ]; then
  echo "test.sh: QuickJS binary not found or not executable: $QJS (set QJS=/path/to/qjs)" >&2
  exit 2
fi
if ! command -v "$CC" >/dev/null 2>&1; then
  echo "test.sh: C compiler not found: $CC (set CC=...)" >&2
  exit 2
fi
if ! command -v node >/dev/null 2>&1; then
  echo "test.sh: node is required for contract/protocol test harness" >&2
  exit 2
fi

if [ -d /tmp/opencode ]; then
  TMP_BASE=/tmp/opencode
else
  TMP_BASE=${TMPDIR:-/tmp}
fi
TMP_ROOT=$(mktemp -d "$TMP_BASE/trich-m2-t3-test.XXXXXX")

cleanup() {
  case "$TMP_ROOT" in
    /tmp/opencode/trich-m2-t3-test.*|/tmp/trich-m2-t3-test.*)
      rm -rf -- "$TMP_ROOT"
      ;;
  esac
}
trap cleanup EXIT HUP INT TERM

C_BIN="$TMP_ROOT/trich-slice-c"
echo "== build C baseline into temp =="
if ! "$CC" -O0 -std=c11 -Wall -Wextra -D_POSIX_C_SOURCE=200809L \
    -o "$C_BIN" \
    "$REPO_ROOT/slice/trich_slice.c" \
    "$REPO_ROOT/slice/sexpr.c" \
    "$REPO_ROOT/slice/scenario.c" \
    "$REPO_ROOT/slice/protocol.c" \
    "$REPO_ROOT/slice/cli.c"; then
  echo "test.sh: failed to build C baseline" >&2
  exit 2
fi

failed=0
check_scenario() {
  local name=$1
  local scn=$2
  local dir="$TMP_ROOT/scn-$name"
  local crc=0 trc=0

  mkdir -p "$dir/c" "$dir/ts"
  mkdir -p "$dir/c/work" "$dir/ts/work"
  (cd "$dir/c/work" && "$C_BIN" run "$scn" \
    --state "$dir/c/$name.state" \
    --frame "$dir/c/$name.frame" \
    --trace "$dir/c/$name.trace") \
    >"$dir/c/out" 2>"$dir/c/err" || crc=$?
  (cd "$dir/ts/work" && "$TS_BIN" run "$scn" \
    --state "$dir/ts/$name.state" \
    --frame "$dir/ts/$name.frame" \
    --trace "$dir/ts/$name.trace") \
    >"$dir/ts/out" 2>"$dir/ts/err" || trc=$?

  if [ "$crc" != "$trc" ]; then
    echo "FAIL scenario $name: exit C=$crc TS=$trc" >&2
    failed=1
    return
  fi
  for part in out err "$name.state" "$name.frame" "$name.trace"; do
    if ! cmp -s "$dir/c/$part" "$dir/ts/$part"; then
      echo "FAIL scenario $name: $part differs from C baseline" >&2
      diff -u "$dir/c/$part" "$dir/ts/$part" | head -40 >&2
      failed=1
      return
    fi
  done
  if ! diff -ru "$dir/c/work" "$dir/ts/work" >"$dir/work.diff" 2>&1; then
    echo "FAIL scenario $name: saved workspace differs from C baseline" >&2
    head -40 "$dir/work.diff" >&2
    failed=1
    return
  fi
  if ! node "$CONTRACT" check "$dir/ts/$name.state" "$dir/ts/$name.frame" "$dir/ts/$name.trace" >"$dir/check.log" 2>&1; then
    echo "FAIL scenario $name: trich-contract.mjs check failed" >&2
    cat "$dir/check.log" >&2
    failed=1
    return
  fi
  echo "PASS scenario $name exit=$crc stdout='$(cat "$dir/ts/out")'"
  echo "     state/frame/trace/work byte-identical to C baseline; contract check PASS"
}

echo "== scenario parity vs C baseline =="
check_scenario open-edit-save "$REPO_ROOT/scenarios/open-edit-save.scn"
check_scenario search-forward "$REPO_ROOT/host-wayland/search-forward.scn"
check_scenario events-all "$REPO_ROOT/scenarios/examples/events-all.scn"

echo "== scenario failure parity =="
FAIL_SCN="$TMP_ROOT/failing.scn"
cat >"$FAIL_SCN" <<'EOF'
(scenario "failing"
  (version 0)
  (fixture file "a.txt" "alpha\n")
  (events (open "a.txt") (type "beta\n"))
  (expect (buffer "a.txt" (equals "wrong")))
)
EOF
mkdir -p "$TMP_ROOT/fail-c" "$TMP_ROOT/fail-ts"
crc=0; trc=0
mkdir -p "$TMP_ROOT/fail-c/work" "$TMP_ROOT/fail-ts/work"
(cd "$TMP_ROOT/fail-c/work" && "$C_BIN" run "$FAIL_SCN" \
  --state "$TMP_ROOT/fail-c/f.state" --frame "$TMP_ROOT/fail-c/f.frame" \
  --trace "$TMP_ROOT/fail-c/f.trace") >"$TMP_ROOT/fail-c/out" 2>"$TMP_ROOT/fail-c/err" || crc=$?
(cd "$TMP_ROOT/fail-ts/work" && "$TS_BIN" run "$FAIL_SCN" \
  --state "$TMP_ROOT/fail-ts/f.state" --frame "$TMP_ROOT/fail-ts/f.frame" \
  --trace "$TMP_ROOT/fail-ts/f.trace") >"$TMP_ROOT/fail-ts/out" 2>"$TMP_ROOT/fail-ts/err" || trc=$?
if [ "$crc" != "1" ] || [ "$trc" != "1" ] || ! cmp -s "$TMP_ROOT/fail-c/err" "$TMP_ROOT/fail-ts/err"; then
  echo "FAIL scenario failure parity (C=$crc TS=$trc)" >&2
  diff -u "$TMP_ROOT/fail-c/err" "$TMP_ROOT/fail-ts/err" >&2 || true
  failed=1
else
  echo "PASS scenario failure parity (exit=1, structured REPLAY_EXPECT_FAILED identical)"
fi

if [ "$failed" != 0 ]; then
  echo "FAIL test.sh scenario checks" >&2
  exit 1
fi

echo "== oracle flows =="
if ! node "$LOGIC_DIR/oracle-test.mjs" "$TS_BIN" "$C_BIN"; then
  echo "FAIL test.sh oracle checks" >&2
  exit 1
fi

echo "== protocol sessions =="
if ! node "$LOGIC_DIR/protocol-test.mjs" "$TS_BIN" "$C_BIN"; then
  echo "FAIL test.sh protocol checks" >&2
  exit 1
fi

echo "PASS trich-service-ts checks (3 scenarios + failure parity + 3 oracle flows + 3 protocol sessions)"
