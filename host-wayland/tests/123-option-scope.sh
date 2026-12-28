#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- Options overlay scope markers / target layer / bridge ------
OS_DIR="$TMP/opt-scope"
OS_RUNTIME="$OS_DIR/runtime"
OS_WORK="$OS_DIR/work"
OS_SOCK="$OS_RUNTIME/context.sock"
OS_TOKEN="$OS_RUNTIME/token"
OS_CFG="$OS_DIR/profile-config.json"
OS_SECRET="OPTION_SCOPE_SECRET_7c91"
mkdir -p "$OS_RUNTIME" "$OS_WORK" "$OS_DIR/steps"
chmod 700 "$OS_RUNTIME"
printf 'alpha\n' >"$OS_WORK/a.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$OS_RUNTIME" --work "$OS_WORK" \
  --context-id ctx-host-option-scope --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$OS_DIR/svc.out" 2>"$OS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OS_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$OS_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$OS_SOCK" ] || { cat "$OS_DIR/svc.err" >&2; exit 1; }
OS_TOKEN_VALUE=$(cat "$OS_TOKEN")

cat >"$OS_CFG" <<EOF
{"schema":"trich-init/v1","profile":"Main","options":{"core.fontSize":18,"core.theme.mode":"light","core.throwOnWarn.enabled":true,"code.mounts.extra":["/mnt/a"],"auth.secret":"$OS_SECRET","minimap.enabled":true,"minimap.text.type":"characters","ruler.col":80},"option_meta":{"auth.secret":{"type":"str","source":"profile","shadowed":false,"sensitive":true,"layers":{"profile":true}},"code.mounts.extra":{"type":"array","default":[],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":["/mnt/a"]}},"core.fontSize":{"type":"int","min":6,"max":128,"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":18}},"core.theme.mode":{"type":"str","enum":["dark","light"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"light"}},"core.throwOnWarn.enabled":{"type":"bool","default":false,"source":"profile","shadowed":true,"sensitive":false,"layers":{"global":false,"profile":true}},"minimap.enabled":{"type":"bool","default":true,"source":"default","shadowed":false,"sensitive":false,"layers":{}},"minimap.text.type":{"type":"str","default":"blocks","enum":["blocks","characters"],"source":"global","shadowed":false,"sensitive":false,"layers":{"global":"characters"}},"ruler.col":{"type":"int","default":100,"source":"global","shadowed":false,"sensitive":false,"layers":{"global":80}}},"commands":[],"bindings":[],"places":[],"roots":["$OS_WORK"],"warnings":[]}
EOF
chmod 600 "$OS_CFG"

cat >"$OS_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
command list
command run options
options status
key t
options status
key t
options status
options select core.throwOnWarn.enabled
key Enter
options status
key d
options status
key t
options set minimap.enabled false
options status
options delete minimap.enabled
options status
key t
options select core.theme.mode
key Enter
options status
key t
options set core.theme.mode "light"
options status
options delete profile core.theme.mode
options status
options delete minimap.text.type
options status
key t
command run options global
options status
command run options profile
options status
options refresh
options status
key Escape
options status
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$OS_SOCK" --token-file "$OS_TOKEN" --role edit \
  --work "$OS_WORK" --profile-config "$OS_CFG" --exit-after-ready \
  --script "$OS_DIR/script.txt" --ppm-step-dir "$OS_DIR/steps" \
  --ppm "$OS_DIR/run.ppm" --width 800 --height 400 \
  >"$OS_DIR/run.out" 2>"$OS_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: option scope host rc=$rc" >&2
  cat "$OS_DIR/run.out" "$OS_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$OS_DIR/run.out"; then
  echo "test: option scope script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$OS_DIR/run.out" >&2 || true
  exit 1
fi

grep -q '^info host_command_list .*name="options global" ' "$OS_DIR/run.out" \
  || { echo "test: options global command missing" >&2; exit 1; }
grep -q '^info host_command_list .*name="options profile" ' "$OS_DIR/run.out" \
  || { echo "test: options profile command missing" >&2; exit 1; }
grep -q '^info options_open ok=1 active=1 .* target=profile pane=.* source=command$' \
  "$OS_DIR/run.out" || {
  echo "test: options scope open target missing" >&2
  grep 'options_open' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_scope ok=1 scope=global previous=profile active=1 source=key$' \
  "$OS_DIR/run.out" || {
  echo "test: options key t target toggle missing" >&2
  grep 'options_scope' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_item .* name="core.throwOnWarn.enabled" type=bool .*selected_scope=profile shadowed=1 target=profile ' \
  "$OS_DIR/run.out" || {
  echo "test: profile-shadowed scope marker missing" >&2
  grep 'options_item .*core.throwOnWarn' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_item .* name="minimap.enabled" type=bool .*selected_scope=default shadowed=0 ' \
  "$OS_DIR/run.out" || {
  echo "test: default scope marker missing" >&2
  grep 'options_item .*minimap.enabled' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_item .* name="ruler.col" type=int .*selected_scope=global shadowed=0 ' \
  "$OS_DIR/run.out" || {
  echo "test: global scope marker missing" >&2
  grep 'options_item .*ruler.col' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_toggle ok=1 action=toggle name="core.throwOnWarn.enabled" type=bool changed=1 source=key$' \
  "$OS_DIR/run.out" || {
  echo "test: profile bool toggle missing" >&2
  grep 'options_toggle' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_change action=set name="core.throwOnWarn.enabled" type=bool scope=profile .*effective_scope=profile shadowed=1' \
  "$OS_DIR/run.out" || {
  echo "test: profile bool change scope missing" >&2
  grep 'options_change' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_delete ok=1 action=delete name="core.throwOnWarn.enabled" type=bool scope=profile .*effective_scope=global .*changed=1 source=key$' \
  "$OS_DIR/run.out" || {
  echo "test: profile delete fallback to global missing" >&2
  grep 'options_delete' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_set ok=1 action=set name="minimap.enabled" type=bool scope=global .*effective_scope=global ' \
  "$OS_DIR/run.out" || {
  echo "test: script global set missing" >&2
  grep 'options_set' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_delete ok=1 action=delete name="minimap.enabled" type=bool scope=global .*effective_scope=default .*changed=1 source=script$' \
  "$OS_DIR/run.out" || {
  echo "test: global delete fallback to default missing" >&2
  grep 'options_delete' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=options$' "$OS_DIR/run.out" || {
  echo "test: profile theme toggle apply missing" >&2
  grep 'host_theme' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_set ok=1 action=set name="core.theme.mode" type=str scope=global .*effective_scope=profile .*changed=0' \
  "$OS_DIR/run.out" || {
  echo "test: global theme shadowed by profile missing" >&2
  grep 'options_set .*core.theme.mode' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_delete ok=1 action=delete name="core.theme.mode" type=str scope=profile .*effective_scope=global .*changed=1' \
  "$OS_DIR/run.out" || {
  echo "test: profile theme delete fallback to global theme missing" >&2
  grep 'options_delete .*core.theme.mode' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=light source=options$' "$OS_DIR/run.out" || {
  echo "test: global theme fallback did not apply host palette" >&2
  grep 'host_theme' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_delete ok=1 action=delete name="minimap.text.type" type=str scope=global .*effective_scope=default .*changed=1' \
  "$OS_DIR/run.out" || {
  echo "test: global enabled string delete fallback missing" >&2
  grep 'options_delete .*minimap.text.type' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_scope ok=1 scope=global previous=profile active=1 source=command$' \
  "$OS_DIR/run.out" || {
  echo "test: options global command scope missing" >&2
  grep 'options_scope' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_scope ok=1 scope=profile previous=global active=1 source=command$' \
  "$OS_DIR/run.out" || {
  echo "test: options profile command scope missing" >&2
  grep 'options_scope' "$OS_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_refresh ok=1 ' "$OS_DIR/run.out" \
  || { echo "test: options refresh missing" >&2; exit 1; }
grep -q '^info options_status active=0 count=10 ' "$OS_DIR/run.out" \
  || { echo "test: options Escape close missing" >&2; exit 1; }
grep -q '^info host_status text="Options" theme=' "$OS_DIR/run.out" \
  || { echo "test: clean Options status missing" >&2; exit 1; }

check_ppm_ink "$OS_DIR/steps/step-03.ppm" 800 400 100
node - "$OS_DIR/steps" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.argv[2]
const files = fs.readdirSync(dir).filter(f => /^step-\d+\.ppm$/.test(f)).sort()
if (files.length < 20) process.exit(1)
for (const f of files) {
  const b = fs.readFileSync(path.join(dir, f))
  if (b.length < 20 || b[0] !== 0x50 || b[1] !== 0x36) process.exit(1)
}
NODE

# ---- theme PPM parity (both directions apply to the Options frame) ----------
cat >"$OS_DIR/theme.txt" <<'SCRIPT'
open-file a.txt 1 1
command run options
options select core.theme.mode
key Enter
key Enter
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$OS_SOCK" --token-file "$OS_TOKEN" --role edit \
  --work "$OS_WORK" --profile-config "$OS_CFG" --exit-after-ready \
  --script "$OS_DIR/theme.txt" --ppm-step-dir "$OS_DIR/theme-steps" \
  --ppm "$OS_DIR/theme.ppm" --width 800 --height 400 \
  >"$OS_DIR/theme.out" 2>"$OS_DIR/theme.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$OS_DIR/theme.out" "$OS_DIR/theme.err" >&2; exit 1; }
check_ppm_ink "$OS_DIR/theme-steps/step-04.ppm" 800 400 100
check_ppm_ink "$OS_DIR/theme-steps/step-05.ppm" 800 400 100
if cmp -s "$OS_DIR/theme-steps/step-04.ppm" "$OS_DIR/theme-steps/step-05.ppm"; then
  echo "test: option scope light/dark theme PPM unchanged" >&2
  exit 1
fi
grep -q '^info host_theme theme=dark source=options$' "$OS_DIR/theme.out" \
  || { echo "test: dark theme PPM run missing" >&2; exit 1; }
grep -q '^info host_theme theme=light source=options$' "$OS_DIR/theme.out" \
  || { echo "test: light theme PPM run missing" >&2; exit 1; }

# ---- scope-aware bridge JSON shape and sorted/bounded encoding --------------
OS_BRIDGE="$OS_DIR/bridge.json"
cat >"$OS_DIR/bridge-script.txt" <<'SCRIPT'
open-file a.txt 1 1
command run options
options select core.throwOnWarn.enabled
key d
options set minimap.enabled false
options scope global
options set ruler.col 90
options delete minimap.text.type
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$OS_SOCK" --token-file "$OS_TOKEN" --role edit \
  --work "$OS_WORK" --profile-config "$OS_CFG" --exit-after-ready \
  --script "$OS_DIR/bridge-script.txt" --ppm "$OS_DIR/bridge.ppm" \
  --width 800 --height 400 --window-state-file "$OS_BRIDGE" \
  >"$OS_DIR/bridge.out" 2>"$OS_DIR/bridge.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$OS_DIR/bridge.out" "$OS_DIR/bridge.err" >&2; exit 1; }
if [ ! -f "$OS_BRIDGE" ] || [ "$(stat -c %a "$OS_BRIDGE")" != 600 ]; then
  echo "test: scope bridge missing/mode" >&2
  exit 1
fi
node - "$OS_BRIDGE" "$OS_SECRET" <<'NODE'
const fs = require('fs')
const raw = fs.readFileSync(process.argv[2], 'utf8')
const j = JSON.parse(raw)
if (j.schema !== 'trich-window-state/v1' || j.theme !== 'light') process.exit(1)
if (j.options !== undefined) process.exit(2)
const keys = Object.keys(j.option_changes || {})
if (keys.join(',') !== [...keys].sort().join(',')) process.exit(3)
const want = {
  'core.throwOnWarn.enabled': { scope: 'profile', delete: true },
  'minimap.enabled': { scope: 'profile', value: false },
  'minimap.text.type': { scope: 'global', delete: true },
  'ruler.col': { scope: 'global', value: 90 },
}
if (JSON.stringify(j.option_changes) !== JSON.stringify(want)) {
  console.error('unexpected option_changes: ' + JSON.stringify(j.option_changes))
  process.exit(4)
}
if (raw.includes(process.argv[3])) process.exit(5)
NODE

# ---- scale=2 parity under a second headless Weston -------------------------
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$OS_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$OS_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$OS_DIR/weston-s2.log" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || { cat "$OS_DIR/weston-s2.log" >&2; exit 1; }
cat >"$OS_DIR/scale.txt" <<'SCRIPT'
open-file a.txt 1 1
command run options
options status
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 timeout 40 "$BIN" \
  --socket "$OS_SOCK" --token-file "$OS_TOKEN" --role edit \
  --work "$OS_WORK" --profile-config "$OS_CFG" --exit-after-ready \
  --script "$OS_DIR/scale.txt" --ppm "$OS_DIR/scale.ppm" \
  --width 800 --height 400 \
  >"$OS_DIR/scale.out" 2>"$OS_DIR/scale.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$OS_DIR/scale.out" "$OS_DIR/scale.err" >&2; exit 1; }
grep -q '^info viewport .* scale=2 ' "$OS_DIR/scale.out" \
  || { echo "test: option scope scale=2 viewport missing" >&2; exit 1; }
grep -q '^info options_status active=1 .* target=profile .* source=script$' \
  "$OS_DIR/scale.out" || {
  echo "test: option scope scale=2 status missing" >&2
  grep 'options_status' "$OS_DIR/scale.out" >&2 || true
  exit 1
}
node - "$OS_DIR/scale.ppm" <<'NODE'
const fs = require('fs')
const b = fs.readFileSync(process.argv[2])
let pos = 0
function tok() {
  while (pos < b.length && b[pos] <= 32) pos++
  const s = pos
  while (pos < b.length && b[pos] > 32) pos++
  return b.toString('ascii', s, pos)
}
if (tok() !== 'P6') process.exit(1)
if (Number(tok()) !== 1600 || Number(tok()) !== 800 || Number(tok()) !== 255) process.exit(2)
if (b[pos] === 13 && b[pos + 1] === 10) pos += 2
else pos++
const d = b.subarray(pos)
if (d.length !== 1600 * 800 * 3) process.exit(3)
let ink = 0
for (let y = 0; y < 780; y++)
  for (let x = 0; x < 1600; x++) {
    const i = (y * 1600 + x) * 3
    if (d[i] !== 30 || d[i + 1] !== 30 || d[i + 2] !== 30) ink++
  }
if (ink < 100) process.exit(4)
NODE

# ---- bounded host bridge: oversized pending map rejects cleanly ------------
OS_BIG_CFG="$OS_DIR/big-config.json"
OS_BIG_SCRIPT="$OS_DIR/big-script.txt"
OS_BIG_BRIDGE="$OS_DIR/big-bridge.json"
OS_WORK="$OS_WORK" node - "$OS_BIG_CFG" "$OS_BIG_SCRIPT" <<'NODE'
const fs = require('fs')
const [ cfgPath, scriptPath ] = process.argv.slice(2)
const options = {}
const lines = [ 'open-file a.txt 1 1', 'command run options' ]
const big = 'x'.repeat(700)
for (let i = 0; i < 62; i++) {
  const key = 'big.key' + String(i).padStart(2, '0')
  options[key] = 'seed'
  lines.push('options set ' + key + ' "' + big + '"')
}
fs.writeFileSync(cfgPath, JSON.stringify({
  schema: 'trich-init/v1', profile: 'Main', options,
  commands: [], bindings: [], places: [], roots: [ process.env.OS_WORK || '.' ],
  warnings: [],
}) + '\n')
fs.writeFileSync(scriptPath, lines.join('\n') + '\n')
NODE
chmod 600 "$OS_BIG_CFG"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$OS_SOCK" --token-file "$OS_TOKEN" --role edit \
  --work "$OS_WORK" --profile-config "$OS_BIG_CFG" --exit-after-ready \
  --script "$OS_BIG_SCRIPT" --width 800 --height 400 \
  --window-state-file "$OS_BIG_BRIDGE" \
  >"$OS_DIR/big.out" 2>"$OS_DIR/big.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$OS_DIR/big.out" "$OS_DIR/big.err" >&2; exit 1; }
grep -q '^info options_bridge ok=0 reason=too_large source=window_state$' \
  "$OS_DIR/big.out" || {
  echo "test: oversized host options bridge rejection missing" >&2
  grep 'options_bridge' "$OS_DIR/big.out" | tail -5 >&2 || true
  exit 1
}
if [ -e "$OS_BIG_BRIDGE" ]; then
  node -e 'JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"))' "$OS_BIG_BRIDGE" \
    || { echo "test: oversized host bridge wrote partial JSON" >&2; exit 1; }
  echo "test: oversized host bridge left a file (expected absent)" >&2
  exit 1
fi

# ---- logs/secret/token non-leak -------------------------------------------
for f in "$OS_DIR/run.out" "$OS_DIR/run.err" "$OS_DIR/theme.out" "$OS_DIR/theme.err" \
         "$OS_DIR/bridge.out" "$OS_DIR/bridge.err" "$OS_DIR/scale.out" "$OS_DIR/scale.err" \
         "$OS_DIR/big.out" "$OS_DIR/big.err" "$OS_DIR/svc.out" "$OS_DIR/svc.err" \
         "$OS_DIR"/steps/step-03.ppm "$OS_DIR/theme-steps/step-04.ppm" \
         "$OS_DIR/scale.ppm"; do
  [ -e "$f" ] || continue
  if grep -Fq "$OS_SECRET" "$f"; then
    echo "test: option scope leaked sensitive option value into $f" >&2
    exit 1
  fi
  if grep -Fq "$OS_TOKEN_VALUE" "$f"; then
    echo "test: option scope leaked capability token into $f" >&2
    exit 1
  fi
done
echo "test: PASS option scope markers/target layer/set/delete/fallback/script/commands/theme/PPM/scale/bridge/boundedness/non-leak"
