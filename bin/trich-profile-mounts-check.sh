#!/usr/bin/env bash
# Deterministic launcher check for profile-backed container mounts:
# code.mounts.extra read from the SQLite profile store, validation/secret
# non-leak, explicit merge precedence, service argv forwarding, reuse match/
# live-refresh/reuse, restart/failed-start/stop cleanup, and real mounts
# resolver parity.
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -- "$HERE/.." && pwd)
ROOT=$REPO_ROOT
REAL_LAUNCHER="$HERE/trich"
LAUNCHER="$HERE/trich-test-shim.sh"
PROF_CLI="$HERE/trich-profile"
WRAPPER="$REPO_ROOT/logic-go/trich-service"
OPENCODE_MJS="$HERE/trich-opencode.mjs"
MOUNTS_MJS="$HERE/trich-mounts.mjs"
FIXTURE="$REPO_ROOT/logic-go/fixtures/opencode-session.events.jsonl"

cd "$ROOT"

# Ensure the service binary is prebuilt once; the sandbox binary is touched
# newer than sources so launcher preflight never needs Go.
"$WRAPPER" --version >/dev/null

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-profile-mounts-test.$$"
WL_RUNTIME="$TMP/wayland"
WL_PID=""
RUNTIMES=()
SB_LAUNCHER=""

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

cleanup() {
  for r in ${RUNTIMES[@]+"${RUNTIMES[@]}"}; do
    if [ -n "${SB_LAUNCHER:-}" ] && [ -x "$SB_LAUNCHER" ]; then
      env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
        "$SB_LAUNCHER" stop --no-restore-save --runtime "$r" >/dev/null 2>&1 || true
    fi
  done
  if [ -n "${WL_PID:-}" ]; then
    kill "$WL_PID" 2>/dev/null || true
    wait "$WL_PID" 2>/dev/null || true
    WL_PID=""
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

mkdir -p "$TMP" "$WL_RUNTIME"
chmod 700 "$TMP" "$WL_RUNTIME"

# Fake Wayland display socket: the launcher only verifies that the path is a
# socket; the fake host exits immediately without connecting.
node -e '
const net = require("net")
const srv = net.createServer(s => s.destroy())
srv.listen(process.argv[1])
' "$WL_RUNTIME/wayland-test" &
WL_PID=$!
i=0
while [ ! -S "$WL_RUNTIME/wayland-test" ] && [ "$i" -lt 60 ]; do
  sleep 0.05
  i=$((i + 1))
done
[ -S "$WL_RUNTIME/wayland-test" ] || fail "fake Wayland socket did not appear"

H="$TMP/home"
WORK="$TMP/work"
XDG="$TMP/xdg"
SECRET="PROFILE_MOUNTS_SECRET_9a4c2e7f"
mkdir -p "$H/.local/share/opencode" "$WORK" "$XDG"
mkdir -p "$H/src/extra-str" "$H/src/extra-off" "$H/src/extra-ro" \
  "$H/src/profile-only" "$H/src/explicit-only" "$H/src/shared" \
  "$H/src/$SECRET"
printf '{}\n' >"$H/.local/share/opencode/auth.json"
chmod 600 "$H/.local/share/opencode/auth.json"

SB="$TMP/sandbox"
SB_LAUNCHER="$SB/bin/trich"
SB_WRAPPER="$SB/logic-go/trich-service"
SB_BIN="$SB/logic-go/.build/trich-service"
mkdir -p "$SB/bin" "$SB/logic-go/.build" \
  "$SB/host-wayland"
cp "$REAL_LAUNCHER" "$SB_LAUNCHER.real"
cp "$LAUNCHER" "$SB_LAUNCHER"
cp "$HERE/trich-profile.mjs" "$SB/bin/trich-profile.mjs"
cp "$HERE/trich-profile-store.mjs" "$SB/bin/trich-profile-store.mjs"
cp "$HERE/trich-option-schema.mjs" "$SB/bin/trich-option-schema.mjs"
chmod +x "$SB_LAUNCHER"
cp "$REPO_ROOT/logic-go/Makefile" "$SB/logic-go/Makefile"
cp "$REPO_ROOT/logic-go/go.mod" "$SB/logic-go/go.mod"
if [ -f "$REPO_ROOT/logic-go/go.sum" ]; then
  cp "$REPO_ROOT/logic-go/go.sum" "$SB/logic-go/go.sum"
fi
mkdir -p "$SB/logic-go"
(cd "$REPO_ROOT/logic-go" && \
  find . -type f -name '*.go' -exec cp --parents -t "$SB/logic-go" -- {} +)
cp "$REPO_ROOT/logic-go/.build/trich-service" "$SB_BIN"
chmod +x "$SB_BIN"
cp "$REPO_ROOT/logic-go/.build/trich" "$SB/logic-go/.build/trich"
chmod +x "$SB/logic-go/.build/trich"
find "$SB" -type f -exec touch -d '2020-01-01 00:00:00 UTC' {} +
touch "$SB_BIN"
touch -d '2030-01-01 00:00:00 UTC' "$SB/logic-go/.build/trich"
cat >"$SB_WRAPPER" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -n "${FAKE_TRICH_SERVICE_ARGV_LOG:-}" ]; then
  printf '%s\n' "$@" >"$FAKE_TRICH_SERVICE_ARGV_LOG"
fi
if [ "${FAKE_TRICH_SERVICE_FAIL:-0}" = "1" ]; then
  echo "fake service failure" >&2
  exit 3
fi
new=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --opencode-supervisor|--opencode-runtime-kind|--opencode-image|--opencode-mounts-extra|--opencode-container-timeout-ms|--opencode-mounts-fixture)
      shift
      if [ "$#" -gt 0 ]; then shift; fi
      ;;
    *)
      new+=("$1")
      shift
      ;;
  esac
done
exec "${FAKE_TRICH_SERVICE_REAL_BIN:?}" "${new[@]}"
EOF
chmod +x "$SB_WRAPPER"
cat >"$SB/host-wayland/trich-host" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ -n "${FAKE_HOST_ARGV:-}" ]; then
  printf '%s\n' "$@" >"$FAKE_HOST_ARGV"
fi
exit 0
EOF
chmod +x "$SB/host-wayland/trich-host"

profile_set() {
  local name=$1
  local dir=$2
  local value=$3
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
    "$PROF_CLI" --profile "$name" --profile-dir "$dir" opt set code.mounts.extra "$value" \
    >/dev/null
}

HOST_LOG="$TMP/host-argv.txt"
SVC_LOG="$TMP/service-argv.txt"
launch() {
  local out=$1
  local err=$2
  shift 2
  rm -f "$HOST_LOG" "$SVC_LOG"
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
    FAKE_TRICH_SERVICE_REAL_BIN="$SB_BIN" \
    FAKE_TRICH_SERVICE_ARGV_LOG="$SVC_LOG" \
    FAKE_TRICH_SERVICE_FAIL="${FAKE_TRICH_SERVICE_FAIL:-0}" \
    FAKE_HOST_ARGV="$HOST_LOG" \
    GO=/nonexistent/go \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$SB_LAUNCHER" --no-build --exit-after-ready \
    --opencode-fixture "$FIXTURE" "$@" >"$out" 2>"$err"
}

argv_flag_value() {
  local file=$1
  local mode=$2
  local flag=$3
  node -e '
const fs = require("fs")
const file = process.argv[1]
const mode = process.argv[2]
const flag = process.argv[3]
const raw = fs.readFileSync(file, "utf8")
const args = mode === "status" ? JSON.parse(raw).argv
           : mode === "json" ? JSON.parse(raw)
           : raw.split("\n").filter((x, i, a) => i < a.length - 1 || x !== "")
let val = null
for (let i = 0; i + 1 < args.length; i++)
  if (args[i] === flag) val = args[i + 1]
if (val == null) process.exit(1)
process.stdout.write(val)
' "$file" "$mode" "$flag"
}

no_secret() {
  local leak_label=$1
  shift
  local f
  for f in "$@"; do
    [ -e "$f" ] || continue
    if grep -Fq -- "$SECRET" "$f" 2>/dev/null; then
      fail "$leak_label leaked profile mounts secret into $f"
    fi
  done
}

# 1. Help documents profile mounts, merge precedence, private file and cleanup.
"$SB_LAUNCHER" --help >"$TMP/help.out" 2>"$TMP/help.err"
[ ! -s "$TMP/help.err" ] || fail "--help wrote stderr"
grep -q 'code.mounts.extra' "$TMP/help.out" || fail "--help missing code.mounts.extra"
grep -q 'explicit CLI entries' "$TMP/help.out" || fail "--help missing explicit merge precedence"
grep -q 'opencode-mounts-extra.json' "$TMP/help.out" || fail "--help missing managed mounts file"
grep -q '0600' "$TMP/help.out" || fail "--help missing private file mode note"
pass "help documents profile mounts merge/precedence/private file"

# 2. Profile extras only: string/object/value:0/ro, private file, argv/log
#    non-leak, real resolver semantics, reuse match, live refresh, restart, stop.
PDIR1="$TMP/profile-one"
PROF1="[
  \"~/src/extra-str\",
  { \"path\": \"~/src/extra-off\", \"value\": 0 },
  { \"path\": \"~/src/extra-ro\", \"ro\": 1 },
  { \"path\": \"~/src/$SECRET\", \"ro\": 1, \"value\": 1 }
]"
profile_set Prof "$PDIR1" "$PROF1"
R1="$TMP/runtime-one"
RUNTIMES+=("$R1")
launch "$TMP/r1.out" "$TMP/r1.err" \
  --runtime "$R1" --cwd "$WORK" --profile Prof --profile-dir "$PDIR1" || {
  cat "$TMP/r1.out" "$TMP/r1.err" >&2 || true
  fail "profile mounts launch failed"
}
grep -q '^trich: started service pid=' "$TMP/r1.err" || fail "profile launch did not start service"
MANAGED1="$R1/opencode-mounts-extra.json"
[ -f "$MANAGED1" ] || fail "managed mounts file missing"
[ "$(stat -c %a "$MANAGED1")" = 600 ] || fail "managed mounts file mode != 600"
[ "$(argv_flag_value "$R1/service.argv" json --opencode-mounts-extra)" = "$MANAGED1" ] \
  || fail "service.argv missing managed --opencode-mounts-extra path"
[ "$(argv_flag_value "$SVC_LOG" lines --opencode-mounts-extra)" = "$MANAGED1" ] \
  || fail "forwarded service argv missing managed --opencode-mounts-extra path"
if grep -Fq -- "$SECRET" "$HOST_LOG"; then
  fail "profile mounts secret leaked into host argv"
fi
no_secret "launch output" "$TMP/r1.out" "$TMP/r1.err" "$HOST_LOG" \
  "$R1/service.argv" "$R1/service.log"
node - "$MANAGED1" <<'EOF' || { cat "$MANAGED1" >&2; fail "managed mounts file content invalid"; }
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
if (!Array.isArray(a) || a.length !== 4) process.exit(1)
if (a[0] !== "~/src/extra-str") process.exit(1)
if (!a[1] || a[1].path !== "~/src/extra-off" || a[1].value !== 0) process.exit(1)
if (!a[2] || a[2].path !== "~/src/extra-ro" || a[2].ro !== 1) process.exit(1)
if (!a[3] || typeof a[3].path !== "string" || a[3].ro !== 1 || a[3].value !== 1) process.exit(1)
EOF

set +e
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 10 "$SB_LAUNCHER" status \
  --runtime "$R1" --json >"$TMP/r1-status.json" 2>"$TMP/r1-status.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "status after profile mounts launch exit $rc != 0"
no_secret "status --json" "$TMP/r1-status.json" "$TMP/r1-status.err"
[ "$(argv_flag_value "$TMP/r1-status.json" status --opencode-mounts-extra)" = "$MANAGED1" ] \
  || fail "status argv missing managed --opencode-mounts-extra path"

node "$OPENCODE_MJS" candidates --cwd "$WORK" --home "$H" \
  --extra-json "$MANAGED1" --json >"$TMP/r1-opencode-cand.json" 2>"$TMP/r1-opencode-cand.err" \
  || { cat "$TMP/r1-opencode-cand.err" >&2 || true; fail "trich-opencode candidates rejected managed file"; }
node "$MOUNTS_MJS" candidates --cwd "$WORK" --home "$H" \
  --extra-file "$MANAGED1" --json >"$TMP/r1-mounts-cand.json" 2>"$TMP/r1-mounts-cand.err" \
  || { cat "$TMP/r1-mounts-cand.err" >&2 || true; fail "trich-mounts candidates rejected managed file"; }
node - "$TMP/r1-opencode-cand.json" "$TMP/r1-mounts-cand.json" "$H" "$SECRET" <<'EOF' \
  || fail "real mounts resolvers disagree on string/object/value:0/ro semantics"
const fs = require("fs")
const home = process.argv[4]
const secret = process.argv[5]
const want = [
  [ "src/extra-str", 0, 1, true ],
  [ "src/extra-off", 0, 0, false ],
  [ "src/extra-ro", 1, 1, true ],
  [ "src/" + secret, 1, 1, true ],
]
for (const file of process.argv.slice(2, 4)) {
  const j = JSON.parse(fs.readFileSync(file, "utf8"))
  for (const [ rel, ro, value, selected ] of want) {
    const p = home + "/" + rel
    const c = j.candidates.find(x => x.path === p)
    if (!c || c.ro !== ro || c.value !== value) {
      console.error(file + " bad candidate " + p + " " + JSON.stringify(c))
      process.exit(1)
    }
    if (j.defaultSelection.includes(p) !== selected) {
      console.error(file + " bad default selection " + p)
      process.exit(1)
    }
  }
}
EOF

PID1=$(cat "$R1/service.pid")
TOKEN1=$(cat "$R1/token")
ARGV1=$(cat "$R1/service.argv")
BEFORE1=$(cat "$MANAGED1")
before_files=$(cd "$R1" && ls -1A | sort | tr '\n' ' ')
launch "$TMP/r1-reuse.out" "$TMP/r1-reuse.err" \
  --runtime "$R1" --cwd "$WORK" --profile Prof --profile-dir "$PDIR1" || {
  cat "$TMP/r1-reuse.out" "$TMP/r1-reuse.err" >&2 || true
  fail "profile mounts reuse match failed"
}
grep -q "^trich: reusing service pid=$PID1 " "$TMP/r1-reuse.err" \
  || fail "profile mounts reuse match did not reuse live service"
[ ! -e "$SVC_LOG" ] || fail "profile mounts reuse match restarted service"
[ "$(cat "$R1/service.pid")" = "$PID1" ] || fail "profile mounts reuse changed pid"
[ "$(cat "$MANAGED1")" = "$BEFORE1" ] || fail "profile mounts reuse changed managed file"
[ "$(stat -c %a "$MANAGED1")" = 600 ] || fail "profile mounts reuse changed file mode"

# Profile config change while service is live -> reuse and refresh managed file
# for the service's per-request candidate reads (no restart/mismatch).
profile_set Prof "$PDIR1" "[ {\"path\": \"~/src/profile-only\"} ]"
launch "$TMP/r1-refresh.out" "$TMP/r1-refresh.err" \
  --runtime "$R1" --cwd "$WORK" --profile Prof --profile-dir "$PDIR1" || {
  cat "$TMP/r1-refresh.out" "$TMP/r1-refresh.err" >&2 || true
  fail "profile mounts live refresh launch failed"
}
grep -q "^trich: reusing service pid=$PID1 " "$TMP/r1-refresh.err" \
  || fail "profile mounts live refresh did not reuse live service"
no_secret "live refresh output" "$TMP/r1-refresh.out" "$TMP/r1-refresh.err"
[ ! -e "$SVC_LOG" ] || fail "profile mounts live refresh restarted service"
[ "$(cat "$R1/service.pid")" = "$PID1" ] || fail "profile mounts live refresh changed pid"
[ "$(cat "$R1/token")" = "$TOKEN1" ] || fail "profile mounts live refresh changed token"
[ "$(cat "$R1/service.argv")" = "$ARGV1" ] || fail "profile mounts live refresh changed argv"
node - "$MANAGED1" <<'EOF' || { cat "$MANAGED1" >&2; fail "live refresh managed file content invalid"; }
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
if (!Array.isArray(a) || a.length !== 1 || !a[0] || a[0].path !== "~/src/profile-only")
  process.exit(1)
EOF
after_files=$(cd "$R1" && ls -1A | sort | tr '\n' ' ')
[ "$after_files" = "$before_files" ] || fail "profile mounts live refresh changed runtime files"

# Restart with changed profile config replaces service and updates managed file.
launch "$TMP/r1-restart.out" "$TMP/r1-restart.err" \
  --restart --no-restore-save --runtime "$R1" --cwd "$WORK" \
  --profile Prof --profile-dir "$PDIR1" || {
  cat "$TMP/r1-restart.out" "$TMP/r1-restart.err" >&2 || true
  fail "profile mounts restart failed"
}
PID2=$(cat "$R1/service.pid")
[ "$PID2" != "$PID1" ] || fail "profile mounts restart kept old pid"
[ "$(argv_flag_value "$SVC_LOG" lines --opencode-mounts-extra)" = "$MANAGED1" ] \
  || fail "restart did not forward managed mounts path"
[ "$(stat -c %a "$MANAGED1")" = 600 ] || fail "restart managed mounts file mode != 600"
node - "$MANAGED1" <<'EOF' || { cat "$MANAGED1" >&2; fail "restart managed file content invalid"; }
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
if (!Array.isArray(a) || a.length !== 1 || !a[0] || a[0].path !== "~/src/profile-only")
  process.exit(1)
EOF
no_secret "restart output" "$TMP/r1-restart.out" "$TMP/r1-restart.err" \
  "$R1/service.argv" "$R1/service.log"

env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$SB_LAUNCHER" stop \
  --no-restore-save --runtime "$R1" >"$TMP/r1-stop.out" 2>"$TMP/r1-stop.err" \
  || { cat "$TMP/r1-stop.out" "$TMP/r1-stop.err" >&2 || true; fail "profile mounts stop failed"; }
grep -q "^stopped pid=$PID2 " "$TMP/r1-stop.out" || fail "profile mounts stop notice missing"
[ ! -e "$MANAGED1" ] || fail "stop left managed mounts file"
[ -f "$R1/service.log" ] || fail "stop removed service log"
no_secret "stop output" "$TMP/r1-stop.out" "$TMP/r1-stop.err"
pass "profile extras validation/file/argv/resolver/reuse live-refresh/restart/stop cleanup"

# 3. Explicit --opencode-mounts-extra merges with profile extras; explicit
#    wins on duplicate resolved path and explicit-only entries survive.
PDIR2="$TMP/profile-two"
profile_set Second "$PDIR2" "[
  \"~/src/profile-only\",
  { \"path\": \"~/src/shared\", \"ro\": 1, \"value\": 1 },
  \"~/src/extra-ro\"
]"
EXPLICIT="$TMP/explicit-mounts.json"
cat >"$EXPLICIT" <<'EOF'
[
  { "path": "~/src/shared", "ro": 0, "value": 0 },
  "~/src/explicit-only"
]
EOF
chmod 600 "$EXPLICIT"
R2="$TMP/runtime-two"
RUNTIMES+=("$R2")
launch "$TMP/r2.out" "$TMP/r2.err" \
  --runtime "$R2" --cwd "$WORK" --profile Second --profile-dir "$PDIR2" \
  --opencode-mounts-extra "$EXPLICIT" || {
  cat "$TMP/r2.out" "$TMP/r2.err" >&2 || true
  fail "profile+explicit merge launch failed"
}
MANAGED2="$R2/opencode-mounts-extra.json"
[ -f "$MANAGED2" ] || fail "merged managed mounts file missing"
[ "$(stat -c %a "$MANAGED2")" = 600 ] || fail "merged managed mounts file mode != 600"
[ "$(argv_flag_value "$R2/service.argv" json --opencode-mounts-extra)" = "$MANAGED2" ] \
  || fail "merged launch did not pass managed mounts path"
[ "$(argv_flag_value "$SVC_LOG" lines --opencode-mounts-extra)" = "$MANAGED2" ] \
  || fail "merged launch forwarded wrong mounts path"
node - "$MANAGED2" "$H/src/shared" "$H/src/explicit-only" "$H/src/profile-only" <<'EOF' \
  || { cat "$MANAGED2" >&2; fail "merged mounts content/precedence invalid"; }
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
if (!Array.isArray(a) || a.length !== 4) process.exit(1)
const paths = a.map(x => typeof x === "string" ? x : x.path)
const shared = a.filter(x => typeof x === "object" && x.path === "~/src/shared")
if (shared.length !== 1) process.exit(1)
if (shared[0].ro !== 0 || shared[0].value !== 0) process.exit(1)
if (!a.some(x => x === "~/src/explicit-only")) process.exit(1)
if (!paths.includes("~/src/profile-only") || !paths.includes("~/src/extra-ro")) process.exit(1)
if (a[0].path !== "~/src/shared" || a[1] !== "~/src/explicit-only") process.exit(1)
EOF
node "$MOUNTS_MJS" candidates --cwd "$WORK" --home "$H" \
  --extra-file "$MANAGED2" --json >"$TMP/r2-mounts-cand.json" 2>/dev/null \
  || fail "trich-mounts rejected merged file"
node - "$TMP/r2-mounts-cand.json" "$H/src/shared" <<'EOF' \
  || fail "merged resolver lost explicit precedence/value:0"
const fs = require("fs")
const j = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
const cs = j.candidates.filter(c => c.path === process.argv[3])
if (cs.length !== 1 || cs[0].ro !== 0 || cs[0].value !== 0) process.exit(1)
if (j.defaultSelection.includes(process.argv[3])) process.exit(1)
EOF
PID_R2=$(cat "$R2/service.pid")
launch "$TMP/r2-reuse.out" "$TMP/r2-reuse.err" \
  --runtime "$R2" --cwd "$WORK" --profile Second --profile-dir "$PDIR2" \
  --opencode-mounts-extra "$EXPLICIT" || fail "merged mounts reuse match failed"
grep -q "^trich: reusing service pid=$PID_R2 " "$TMP/r2-reuse.err" \
  || fail "merged mounts reuse match did not reuse"
[ ! -e "$SVC_LOG" ] || fail "merged mounts reuse match restarted service"
# Explicit file content change with the same path is picked up on reuse and
# refreshes the managed merge file.
printf '[\n  "~/src/explicit-only"\n]\n' >"$EXPLICIT"
chmod 600 "$EXPLICIT"
launch "$TMP/r2-refresh.out" "$TMP/r2-refresh.err" \
  --runtime "$R2" --cwd "$WORK" --profile Second --profile-dir "$PDIR2" \
  --opencode-mounts-extra "$EXPLICIT" || {
  cat "$TMP/r2-refresh.out" "$TMP/r2-refresh.err" >&2 || true
  fail "merged explicit live refresh failed"
}
grep -q "^trich: reusing service pid=$PID_R2 " "$TMP/r2-refresh.err" \
  || fail "merged explicit live refresh did not reuse"
[ "$(cat "$R2/service.pid")" = "$PID_R2" ] || fail "merged explicit live refresh changed pid"
[ ! -e "$SVC_LOG" ] || fail "merged explicit live refresh restarted service"
node - "$MANAGED2" "$H/src/shared" "$H/src/explicit-only" "$H/src/profile-only" <<'EOF' \
  || { cat "$MANAGED2" >&2; fail "merged explicit live refresh content invalid"; }
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
if (!Array.isArray(a) || a.length !== 4) process.exit(1)
const paths = a.map(x => typeof x === "string" ? x : x.path)
const shared = a.filter(x => typeof x === "object" && x.path === "~/src/shared")
if (shared.length !== 1) process.exit(1)
if (shared[0].ro !== 1 || shared[0].value !== 1) process.exit(1)
if (!a.some(x => x === "~/src/explicit-only")) process.exit(1)
if (!paths.includes("~/src/profile-only") || !paths.includes("~/src/extra-ro")) process.exit(1)
EOF
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$SB_LAUNCHER" stop \
  --no-restore-save --runtime "$R2" >/dev/null 2>&1 || true

# Explicit-only launch writes the merged empty managed file (stable service
# path) instead of passing the CLI file path through.
EXPLICIT_ONLY="$TMP/explicit-only.json"
printf '[]\n' >"$EXPLICIT_ONLY"
chmod 600 "$EXPLICIT_ONLY"
R3="$TMP/runtime-three"
RUNTIMES+=("$R3")
launch "$TMP/r3.out" "$TMP/r3.err" \
  --runtime "$R3" --cwd "$WORK" --opencode-mounts-extra "$EXPLICIT_ONLY" || {
  cat "$TMP/r3.out" "$TMP/r3.err" >&2 || true
  fail "explicit-only mounts launch failed"
}
[ "$(argv_flag_value "$R3/service.argv" json --opencode-mounts-extra)" = "$R3/opencode-mounts-extra.json" ] \
  || fail "explicit-only launch did not pass managed path"
[ -f "$R3/opencode-mounts-extra.json" ] || fail "explicit-only launch missing empty managed file"
[ "$(stat -c %a "$R3/opencode-mounts-extra.json")" = 600 ] \
  || fail "explicit-only managed file mode != 600"
env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 "$SB_LAUNCHER" stop \
  --no-restore-save --runtime "$R3" >/dev/null 2>&1 || true
pass "explicit/profile merge precedence, resolver semantics, live refresh, pass-through"

# 4. Invalid profile/global option entries are rejected by schema validation;
#    explicit file invalid/symlink still fails exit 2 before runtime creation,
#    without echoing entry values/secrets.
PDIR_BAD="$TMP/profile-bad"
check_bad_profile() {
  local label=$1
  local json=$2
  local pdir="$PDIR_BAD-$label"
  rm -rf "$pdir"
  set +e
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
    "$PROF_CLI" --profile Bad --profile-dir "$pdir" \
    opt set code.mounts.extra "$json" \
    >"$TMP/bad-cli-$label.out" 2>"$TMP/bad-cli-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/bad-cli-$label.out" "$TMP/bad-cli-$label.err" >&2 || true
    fail "invalid profile opt set [$label] exit $rc != 2"
  }
  grep -q 'option_value_invalid' "$TMP/bad-cli-$label.err" \
    || { cat "$TMP/bad-cli-$label.err" >&2 || true; fail "invalid profile opt set [$label] warning code missing"; }
  grep -q 'code.mounts.extra' "$TMP/bad-cli-$label.err" \
    || { cat "$TMP/bad-cli-$label.err" >&2 || true; fail "invalid profile opt set [$label] key missing"; }
  no_secret "invalid profile opt set [$label]" \
    "$TMP/bad-cli-$label.out" "$TMP/bad-cli-$label.err"
  set +e
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
    "$PROF_CLI" --global opt set code.mounts.extra "$json" \
    >"$TMP/bad-global-cli-$label.out" 2>"$TMP/bad-global-cli-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/bad-global-cli-$label.out" "$TMP/bad-global-cli-$label.err" >&2 || true
    fail "invalid global opt set [$label] exit $rc != 2"
  }
  grep -q 'option_value_invalid' "$TMP/bad-global-cli-$label.err" \
    || { cat "$TMP/bad-global-cli-$label.err" >&2 || true; fail "invalid global opt set [$label] warning code missing"; }
  no_secret "invalid global opt set [$label]" \
    "$TMP/bad-global-cli-$label.out" "$TMP/bad-global-cli-$label.err"
}
check_bad_profile nonarray "{\"secret\":\"$SECRET\"}"
check_bad_profile relative "\"relative/$SECRET\""
check_bad_profile colon "\"/tmp/a:b\""
check_bad_profile dotdot "\"/tmp/a/../$SECRET\""
check_bad_profile root "\"/\""
check_bad_profile object-path "{\"path\": 5, \"secret\": \"$SECRET\"}"
check_bad_profile bad-value "[{\"path\": \"/tmp/ok\", \"value\": \"$SECRET\"}]"
check_bad_profile bad-ro "[{\"path\": \"/tmp/ok\", \"ro\": \"$SECRET\"}]"
check_bad_profile array-entry "[[\"/tmp/ok\"], \"$SECRET\"]"
check_bad_profile null-entry "[null]"

# A pre-existing invalid stored layer value (bypassing CLI validation) is
# ignored by the merge with a generic warning and falls back to the default.
PDIR_SEEDED="$TMP/profile-seeded-bad"
profile_set Seeded "$PDIR_SEEDED" "[ \"~/src/extra-str\" ]"
node --input-type=module - "$PDIR_SEEDED/profile.json" "$SECRET" <<'NODE'
import Fs from 'node:fs'
const [ storePath, secret ] = process.argv.slice(2)
const doc = JSON.parse(Fs.readFileSync(storePath, 'utf8'))
doc.opt['code.mounts.extra'] = { secret }
Fs.writeFileSync(storePath, JSON.stringify(doc), { mode: 0o600 })
Fs.chmodSync(storePath, 0o600)
NODE
RT_SEED="$TMP/runtime-seeded-bad"
RUNTIMES+=("$RT_SEED")
launch "$TMP/seed-bad.out" "$TMP/seed-bad.err" \
  --runtime "$RT_SEED" --cwd "$WORK" --profile Seeded --profile-dir "$PDIR_SEEDED" || {
  cat "$TMP/seed-bad.out" "$TMP/seed-bad.err" >&2 || true
  fail "seeded invalid profile mounts launch failed"
}
grep -q 'option_value_invalid' "$TMP/seed-bad.out" "$TMP/seed-bad.err" \
  || { cat "$TMP/seed-bad.out" "$TMP/seed-bad.err" >&2 || true; fail "seeded invalid profile mounts warning missing"; }
[ -f "$RT_SEED/opencode-mounts-extra.json" ] \
  || fail "seeded invalid profile mounts launch missing empty managed file"
[ "$(stat -c %a "$RT_SEED/opencode-mounts-extra.json")" = 600 ] \
  || fail "seeded invalid profile mounts managed file mode != 600"
node - "$RT_SEED/opencode-mounts-extra.json" <<'EOF' \
  || fail "seeded invalid profile mounts managed file is not empty array"
const fs = require("fs")
const a = JSON.parse(fs.readFileSync(process.argv[2], "utf8"))
if (!Array.isArray(a) || a.length !== 0) process.exit(1)
EOF
[ "$(argv_flag_value "$SVC_LOG" lines --opencode-mounts-extra)" = "$RT_SEED/opencode-mounts-extra.json" ] \
  || fail "seeded invalid profile mounts service argv missing managed empty file"
if grep -q -- '--opencode-mounts-extra' "$HOST_LOG" 2>/dev/null; then
  fail "seeded invalid profile mounts leaked mounts flag to host argv"
fi
no_secret "seeded invalid profile mounts" \
  "$TMP/seed-bad.out" "$TMP/seed-bad.err" "$SVC_LOG" "$HOST_LOG" \
  "$RT_SEED/service.log" "$RT_SEED/service.argv"

PDIR_GOOD="$TMP/profile-good"
profile_set Good "$PDIR_GOOD" "[ \"~/src/extra-str\" ]"
BAD_EXPLICIT="$TMP/bad-explicit.json"
printf '{\"secret\":\"%s\"}\n' "$SECRET" >"$BAD_EXPLICIT"
chmod 600 "$BAD_EXPLICIT"
RT_BAD_EX="$TMP/bad-explicit-rt"
set +e
launch "$TMP/bad-ex.out" "$TMP/bad-ex.err" \
  --runtime "$RT_BAD_EX" --cwd "$WORK" --profile Good --profile-dir "$PDIR_GOOD" \
  --opencode-mounts-extra "$BAD_EXPLICIT"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "invalid explicit mounts exit $rc != 2"
grep -q 'invalid --opencode-mounts-extra' "$TMP/bad-ex.err" \
  || { cat "$TMP/bad-ex.err" >&2 || true; fail "invalid explicit mounts message missing"; }
[ ! -e "$RT_BAD_EX" ] || fail "invalid explicit mounts created runtime dir"
no_secret "invalid explicit mounts" "$TMP/bad-ex.out" "$TMP/bad-ex.err"

SYM_EXPLICIT="$TMP/symlink-explicit.json"
ln -s "$EXPLICIT_ONLY" "$SYM_EXPLICIT"
RT_SYM_EX="$TMP/symlink-explicit-rt"
set +e
launch "$TMP/sym-ex.out" "$TMP/sym-ex.err" \
  --runtime "$RT_SYM_EX" --cwd "$WORK" --profile Good --profile-dir "$PDIR_GOOD" \
  --opencode-mounts-extra "$SYM_EXPLICIT"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "symlink explicit mounts exit $rc != 2"
grep -q -- '--opencode-mounts-extra: not a regular file' "$TMP/sym-ex.err" \
  || { cat "$TMP/sym-ex.err" >&2 || true; fail "symlink explicit mounts message missing"; }
[ ! -e "$RT_SYM_EX" ] || fail "symlink explicit mounts created runtime dir"
pass "invalid profile entries and explicit files fail exit 2 with no secret leak"

# 5. Failed service start cleans up the managed mounts file (no transient left).
RT_FAIL="$TMP/runtime-fail"
RUNTIMES+=("$RT_FAIL")
set +e
FAKE_TRICH_SERVICE_FAIL=1 launch "$TMP/rfail.out" "$TMP/rfail.err" \
  --runtime "$RT_FAIL" --cwd "$WORK" --profile Good --profile-dir "$PDIR_GOOD"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "failed service start unexpectedly succeeded"
[ ! -e "$RT_FAIL/opencode-mounts-extra.json" ] \
  || fail "failed service start left managed mounts file"
no_secret "failed start output" "$TMP/rfail.out" "$TMP/rfail.err" "$RT_FAIL/service.log"
pass "failed service start removes managed mounts config"

echo "check: ALL PASS"
