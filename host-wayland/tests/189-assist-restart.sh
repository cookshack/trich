#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 163 (file 189). Real launcher/profile window-state bridge persistence for Assist
# visibility and width across exit + relaunch: saved profile assist keys,
# seeded bridge loaded before first frame, restored visible geometry/PPM,
# exit-after-ready non-overwrite, toggle-off persistence, old-state fallback,
# bridge cleanup, 0600 state, and path/token non-leak.

AR_DIR="$TMP/assist-restart"
AR_WORK="$AR_DIR/work"
AR_SESS="$AR_DIR/session"
AR_PROF="$AR_DIR/profile/Assist"
AR_OLD="$AR_DIR/profile/Old"
AR_HIDDEN="$AR_DIR/profile/Hidden"
AR_HOME="$AR_DIR/home"
AR_XDG="$AR_DIR/xdg"
AR_LAUNCHER="$ROOT/bin/trich-test-shim.sh"
AR_PROF_CLI="$ROOT/bin/trich-profile"
mkdir -p "$AR_WORK" "$AR_HOME" "$AR_XDG"
printf 'package parser\n\nfunc parse() {\n\treturn 1\n}\n' >"$AR_WORK/parser.go"
printf 'notes\n' >"$AR_WORK/notes.txt"

# Ensure the worktree launcher/service wrappers are built from this checkout.
"$ROOT/bin/trich" --version >/dev/null
"$ROOT/logic-go/trich-service" --version >/dev/null

run_ar_launch() {
  name=$1
  profile=$2
  profdir=$3
  shift 3
  set +e
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$AR_HOME" XDG_CONFIG_HOME="$AR_XDG" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 \
    "$AR_LAUNCHER" --profile "$profile" --profile-dir "$profdir" \
    --runtime "$AR_SESS" --work "$AR_WORK" --no-build --verbose-log \
    --width 800 --height 400 \
    "$@" >"$AR_DIR/$name.out" 2>"$AR_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 163 launcher $name exited $rc" >&2
    cat "$AR_DIR/$name.out" "$AR_DIR/$name.err" >&2 || true
    exit 1
  fi
  if [ -f "$AR_SESS/service.pid" ]; then
    SVC_PID=$(cat "$AR_SESS/service.pid")
    export SVC_PID
  fi
  for bf in "$AR_SESS"/window-state.*.json; do
    [ ! -e "$bf" ] || {
      echo "test: 163 launcher $name left window state bridge $bf" >&2
      exit 1
    }
  done
}

# 1. Session 1: enable Assist, set width 26, quit cleanly (normal host exit).
cat >"$AR_DIR/save.txt" <<'SCRIPT'
open-file parser.go 1 1
assist on
assist width 26
assist status
command run quit
SCRIPT
run_ar_launch save Assist "$AR_PROF" --script "$AR_DIR/save.txt"
grep -q '^info host_assist .*event=width .*visible=1 enabled=1 narrow=0 width=26 ' \
  "$AR_DIR/save.out" || {
  echo "test: 163 assist width step missing" >&2
  grep 'host_assist' "$AR_DIR/save.out" >&2 || true
  exit 1
}
grep -q '^info host_exit reason=' "$AR_DIR/save.out" || {
  echo "test: 163 clean host quit missing" >&2
  tail -20 "$AR_DIR/save.out" >&2 || true
  exit 1
}
[ -f "$AR_PROF/profile.json" ] || {
  echo "test: 163 saved profile store missing" >&2
  exit 1
}
[ "$(stat -c %a "$AR_PROF/profile.json")" = 600 ] || {
  echo "test: 163 saved profile store mode != 600" >&2
  exit 1
}
SAVED_BEFORE=$(sha256sum "$AR_PROF/profile.json" | cut -d' ' -f1)
SAVED_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR HOME="$AR_HOME" XDG_CONFIG_HOME="$AR_XDG" \
  "$AR_PROF_CLI" --profile Assist --profile-dir "$AR_PROF" --json window)
printf '%s\n' "$SAVED_WIN" >"$AR_DIR/saved-window.json"
node - "$AR_DIR/saved-window.json" <<'NODE'
const fs = require('fs')
const w = JSON.parse(fs.readFileSync(process.argv[2], 'utf8')).window
if (!w || w.assist !== true || w.assist_width !== 26 || w.width !== 800 || w.height !== 400)
  throw new Error('saved assist window mismatch: ' + JSON.stringify(w))
console.log('  saved profile window assist=true assist_width=26 PASS')
NODE

# 2. Relaunch in --exit-after-ready mode: seeded bridge must load assist before
#    first frame; saved profile state must remain byte-identical.
cat >"$AR_DIR/restore.txt" <<'SCRIPT'
open-file parser.go 1 1
assist status
SCRIPT
run_ar_launch restore Assist "$AR_PROF" --exit-after-ready \
  --script "$AR_DIR/restore.txt" --ppm "$AR_DIR/restored.ppm"
grep -q '^info host_assist_state loaded=1 assist=1 width=26$' \
  "$AR_DIR/restore.out" || {
  echo "test: 163 restored host_assist_state missing" >&2
  grep 'host_assist' "$AR_DIR/restore.out" >&2 || true
  exit 1
}
grep -q '^info host_assist .*event=status .*visible=1 enabled=1 narrow=0 width=26 ' \
  "$AR_DIR/restore.out" || {
  echo "test: 163 restored visible assist status missing" >&2
  grep 'host_assist' "$AR_DIR/restore.out" >&2 || true
  exit 1
}
echo "  $(grep '^info host_assist_state ' "$AR_DIR/restore.out" | head -n 1)"
grep '^info host_assist .*event=status ' "$AR_DIR/restore.out" | tail -n 1 | \
  sed 's/ text=.*//; s/^/  /'
[ -f "$AR_DIR/restored.ppm" ] || {
  echo "test: 163 restored PPM missing" >&2
  exit 1
}
check_ppm_ink "$AR_DIR/restored.ppm" 800 400 50
node - "$AR_DIR/restore.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const line = lines.find(l => l.startsWith('info host_assist ') &&
  / event=status .* visible=1 enabled=1 narrow=0 width=26 /.test(l))
if (!line) { console.error('test: 163 restored geometry log missing'); process.exit(1) }
const f = Object.fromEntries([...line.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)]
  .map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
if (Number(f.sidebar_cols) !== 26 || Number(f.main_cols) <= 0 ||
    Number(f.x0) <= 0 || Number(f.x1) <= Number(f.x0) ||
    Number(f.x1) > 800 * Number(f.scale || 1)) {
  console.error('test: 163 restored sidebar geometry invalid: ' + line)
  process.exit(1)
}
console.log('  restored assist geometry visible=1 width=26 sidebar=26 separator=PASS')
NODE
SAVED_AFTER=$(sha256sum "$AR_PROF/profile.json" | cut -d' ' -f1)
[ "$SAVED_BEFORE" = "$SAVED_AFTER" ] || {
  echo "test: 163 exit-after-ready overwrote saved profile state" >&2
  exit 1
}
echo "test: 163 exit-after-ready seeded load/non-overwrite PASS"

# 3. Hidden baseline PPM for sidebar visibility comparison (fresh old-style
#    profile without assist keys): old state defaults hidden/auto.
env -u TRICH_NATIVE_PROFILE_DIR HOME="$AR_HOME" XDG_CONFIG_HOME="$AR_XDG" \
  "$AR_PROF_CLI" --profile Hidden --profile-dir "$AR_HIDDEN" \
  window set --width 800 --height 400 >/dev/null
run_ar_launch hidden Hidden "$AR_HIDDEN" --exit-after-ready \
  --script "$AR_DIR/restore.txt" --ppm "$AR_DIR/hidden.ppm"
grep -q '^info host_assist_state loaded=1 assist=0 width=0$' \
  "$AR_DIR/hidden.out" || {
  echo "test: 163 old-style hidden fallback state missing" >&2
  grep 'host_assist' "$AR_DIR/hidden.out" >&2 || true
  exit 1
}
grep -q '^info host_assist .*event=status .*visible=0 enabled=0 ' \
  "$AR_DIR/hidden.out" || {
  echo "test: 163 hidden fallback still showed assist" >&2
  grep 'host_assist' "$AR_DIR/hidden.out" >&2 || true
  exit 1
}
if cmp -s "$AR_DIR/restored.ppm" "$AR_DIR/hidden.ppm"; then
  echo "test: 163 restored sidebar PPM identical to hidden baseline" >&2
  exit 1
fi
echo "test: 163 restored visible PPM differs from hidden baseline PASS"

# 4. Toggle Assist off in a normal session: final disabled state persists, then
#    relaunch reports loaded=1 assist=0 width=26 hidden.
cat >"$AR_DIR/off.txt" <<'SCRIPT'
open-file parser.go 1 1
assist off
assist status
command run quit
SCRIPT
run_ar_launch off Assist "$AR_PROF" --script "$AR_DIR/off.txt"
OFF_WIN=$(env -u TRICH_NATIVE_PROFILE_DIR HOME="$AR_HOME" XDG_CONFIG_HOME="$AR_XDG" \
  "$AR_PROF_CLI" --profile Assist --profile-dir "$AR_PROF" --json window)
printf '%s\n' "$OFF_WIN" >"$AR_DIR/off-window.json"
node - "$AR_DIR/off-window.json" <<'NODE'
const fs = require('fs')
const w = JSON.parse(fs.readFileSync(process.argv[2], 'utf8')).window
if (!w || w.assist !== false || w.assist_width !== 26)
  throw new Error('disabled assist window mismatch: ' + JSON.stringify(w))
NODE
run_ar_launch off-restore Assist "$AR_PROF" --exit-after-ready \
  --script "$AR_DIR/restore.txt"
grep -q '^info host_assist_state loaded=1 assist=0 width=26$' \
  "$AR_DIR/off-restore.out" || {
  echo "test: 163 disabled assist state not restored" >&2
  grep 'host_assist' "$AR_DIR/off-restore.out" >&2 || true
  exit 1
}
grep -q '^info host_assist .*event=status .*visible=0 enabled=0 ' \
  "$AR_DIR/off-restore.out" || {
  echo "test: 163 disabled assist still visible" >&2
  grep 'host_assist' "$AR_DIR/off-restore.out" >&2 || true
  exit 1
}
echo "test: 163 toggle-off persistence PASS"

# 5. Saved state/log redaction: profile state has no raw paths; logs no token.
AR_TOKEN=""
[ ! -f "$AR_SESS/token" ] || AR_TOKEN=$(cat "$AR_SESS/token")
for f in "$AR_PROF/profile.json" "$AR_OLD/profile.json" "$AR_HIDDEN/profile.json"; do
  [ -f "$f" ] || continue
  if grep -Fq -- "$AR_DIR" "$f" || grep -Fq -- "$AR_WORK" "$f" || \
     grep -Fq -- "$AR_HOME" "$f"; then
    echo "test: 163 raw path leaked into saved state $f" >&2
    exit 1
  fi
  if [ -n "$AR_TOKEN" ] && grep -Fq -- "$AR_TOKEN" "$f"; then
    echo "test: 163 token leaked into saved state $f" >&2
    exit 1
  fi
done
for f in "$AR_DIR"/*.out "$AR_DIR"/*.err "$AR_SESS/host.log" \
         "$AR_SESS/service.log" "$AR_SESS/service.argv"; do
  [ -f "$f" ] || continue
  if [ -n "$AR_TOKEN" ] && grep -Fq -- "$AR_TOKEN" "$f"; then
    echo "test: 163 token leaked into $f" >&2
    exit 1
  fi
done
echo "test: 163 state path/log token redaction PASS"

echo "test: PASS Assist sidebar open/width restored through launcher restart"
echo "test: ALL PASS"
