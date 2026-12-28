#!/bin/sh
# shellcheck disable=SC1091,SC2153
set -eu

. "$(dirname "$0")/lib.sh"

# 225. Bred occurrence highlighting parity in editable buffers:
# core.highlight.occurrences.enabled default true, wordAroundCursor default
# true (word at point highlighted), wholeWords false default (substring match
# in words), selection matches skip the selected range, false options disable,
# highlight occurrences / buffer highlight occurrences commands toggle/profile
# and per-buffer override, command list entries, and palette diff_add_bg
# (Solarized --clr-fill-aux) PPM evidence.
O_DIR="$TMP/occur225"
O_RUNTIME="$O_DIR/runtime"
O_WORK="$O_DIR/work"
O_SOCK="$O_RUNTIME/context.sock"
O_TOKEN="$O_RUNTIME/token"
O_STEPS="$O_DIR/steps"
mkdir -p "$O_RUNTIME" "$O_WORK" "$O_STEPS"
chmod 700 "$O_RUNTIME"
printf 'alpha beta alpha\nalpha alphabet\nbeta gamma\n' >"$O_WORK/occ.txt"
printf 'other buffer\n' >"$O_WORK/other.txt"
touch -t 202001010000.00 "$O_WORK/occ.txt" "$O_WORK/other.txt"

mkcfg() {
  cat >"$1" <<CFG
{"schema":"trich-init/v1","profile":"Occ","options":$2,"commands":[],"bindings":[],"places":[],"roots":["$O_WORK"],"warnings":[]}
CFG
  chmod 600 "$1"
}
O_CFG="$O_DIR/default.json"
O_CFG_WHOLE="$O_DIR/whole.json"
O_CFG_NOWORD="$O_DIR/noword.json"
O_CFG_OFF="$O_DIR/off.json"
mkcfg "$O_CFG" '{}'
mkcfg "$O_CFG_WHOLE" '{"core.highlight.occurrences.wholeWords":true}'
mkcfg "$O_CFG_NOWORD" '{"core.highlight.occurrences.wordAroundCursor":false}'
mkcfg "$O_CFG_OFF" '{"core.highlight.occurrences.enabled":false}'

"$GO_WRAPPER" --service socket --runtime-dir "$O_RUNTIME" --work "$O_WORK" \
  --context-id ctx-host-occur225 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$O_DIR/svc.out" 2>"$O_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$O_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$O_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$O_SOCK" ] || { cat "$O_DIR/svc.err" >&2; exit 1; }
O_TOKEN_VALUE=$(cat "$O_TOKEN")

cat >"$O_DIR/occ-check.mjs" <<'NODE'
import Fs from 'node:fs'
function fail(m) { console.error('test: 225 ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let pos = 0
  const tok = () => {
    while (pos < b.length && b[pos] <= 32) pos++
    const s = pos
    while (pos < b.length && b[pos] > 32) pos++
    return b.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (b[pos] === 13 && b[pos + 1] === 10) pos += 2
  else pos++
  return { w, h, data: b.subarray(pos) }
}
function countColor(file, rgb) {
  const im = readPPM(file)
  let n = 0
  for (let i = 0; i + 2 < im.data.length; i += 3)
    if (im.data[i] === rgb[0] && im.data[i + 1] === rgb[1] &&
        im.data[i + 2] === rgb[2]) n++
  return n
}
const [ cmd, ...args ] = process.argv.slice(2)
if (cmd === 'count') {
  const n = countColor(args[0], [ 0x10, 0x58, 0x5b ])
  if (args[1] === 'zero' && n !== 0) fail('expected no occurrence pixels, got ' + n)
  if (args[1] === 'some' && n < 100) fail('expected occurrence pixels, got ' + n)
  console.log('  occurrence highlight pixels=' + n)
}
else if (cmd === 'less') {
  const a = countColor(args[0], [ 0x10, 0x58, 0x5b ])
  const b = countColor(args[1], [ 0x10, 0x58, 0x5b ])
  if (!(a > b && b > 0)) fail('wholeWords did not reduce matches: default=' + a + ' whole=' + b)
  console.log('  wholeWords pixels default=' + a + ' whole=' + b)
}
else if (cmd === 'selection') {
  const a = countColor(args[0], [ 0x10, 0x58, 0x5b ])
  const b = countColor(args[1], [ 0x10, 0x58, 0x5b ])
  if (!(a > b && b > 0)) fail('selection match not reduced: default=' + a + ' selection=' + b)
  console.log('  selection pixels default=' + a + ' selection=' + b)
}
else fail('unknown check command ' + cmd)
NODE

run_host() {
  o_name=$1
  o_cfg=$2
  o_script=$3
  mkdir -p "$O_DIR/steps-$o_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$O_SOCK" --token-file "$O_TOKEN" --role edit \
    --work "$O_WORK" --profile-config "$o_cfg" --exit-after-ready \
    --script "$O_DIR/$o_script" --ppm-step-dir "$O_DIR/steps-$o_name" \
    --ppm "$O_DIR/$o_name.ppm" --width 800 --height 400 \
    >"$O_DIR/$o_name.out" 2>"$O_DIR/$o_name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 225 host $o_name rc=$rc" >&2
    cat "$O_DIR/$o_name.out" "$O_DIR/$o_name.err" >&2 || true
    exit 1
  }
  require_stage "$O_DIR/$o_name.err" ready
  if grep -q 'response_ok=0' "$O_DIR/$o_name.out"; then
    echo "test: 225 host $o_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$O_DIR/$o_name.out" >&2 || true
    exit 1
  fi
}

cat >"$O_DIR/open.txt" <<'SCRIPT'
open-file occ.txt 1 1
SCRIPT
run_host default "$O_CFG" open.txt
node "$O_DIR/occ-check.mjs" count "$O_DIR/default.ppm" some
run_host whole "$O_CFG_WHOLE" open.txt
node "$O_DIR/occ-check.mjs" less "$O_DIR/default.ppm" "$O_DIR/whole.ppm"
run_host noword "$O_CFG_NOWORD" open.txt
node "$O_DIR/occ-check.mjs" count "$O_DIR/noword.ppm" zero
run_host off "$O_CFG_OFF" open.txt
node "$O_DIR/occ-check.mjs" count "$O_DIR/off.ppm" zero

cat >"$O_DIR/sel.txt" <<'SCRIPT'
open-file occ.txt 1 1
point 0
key C-space
point 5
SCRIPT
run_host selection "$O_CFG" sel.txt
node "$O_DIR/occ-check.mjs" selection "$O_DIR/default.ppm" "$O_DIR/selection.ppm"

cat >"$O_DIR/toggle.txt" <<'SCRIPT'
open-file occ.txt 1 1
command list
command run highlight occurrences
SCRIPT
run_host toggle "$O_CFG" toggle.txt
grep -q '^info host_command_list .*name="highlight occurrences" ' "$O_DIR/toggle.out" || {
  echo "test: 225 highlight occurrences command list missing" >&2; exit 1; }
grep -q '^info host_command_list .*name="buffer highlight occurrences" ' "$O_DIR/toggle.out" || {
  echo "test: 225 buffer highlight occurrences command list missing" >&2; exit 1; }
grep -q '^info occurrence_command action=toggle scope=profile name="core.highlight.occurrences.enabled" enabled=0 ok=1' "$O_DIR/toggle.out" || {
  echo "test: 225 highlight occurrences toggle log missing" >&2
  grep 'occurrence_command' "$O_DIR/toggle.out" >&2 || true; exit 1; }
node "$O_DIR/occ-check.mjs" count "$O_DIR/toggle.ppm" zero

cat >"$O_DIR/bufoff.txt" <<'SCRIPT'
open-file occ.txt 1 1
command run buffer highlight occurrences
SCRIPT
run_host bufoff "$O_CFG" bufoff.txt
grep -q '^info occurrence_command action=buffer-toggle scope=buffer name="core.highlight.occurrences.enabled" enabled=0 ok=1' "$O_DIR/bufoff.out" || {
  echo "test: 225 buffer highlight occurrences toggle log missing" >&2
  grep 'occurrence_command' "$O_DIR/bufoff.out" >&2 || true; exit 1; }
node "$O_DIR/occ-check.mjs" count "$O_DIR/bufoff.ppm" zero

cat >"$O_DIR/bufon.txt" <<'SCRIPT'
open-file occ.txt 1 1
command run buffer highlight occurrences
SCRIPT
run_host bufon "$O_CFG_OFF" bufon.txt
grep -q '^info occurrence_command action=buffer-toggle scope=buffer name="core.highlight.occurrences.enabled" enabled=1 ok=1' "$O_DIR/bufon.out" || {
  echo "test: 225 buffer override on log missing" >&2
  grep 'occurrence_command' "$O_DIR/bufon.out" >&2 || true; exit 1; }
node "$O_DIR/occ-check.mjs" count "$O_DIR/bufon.ppm" some

cat >"$O_DIR/other.txt" <<'SCRIPT'
open-file other.txt 1 1
SCRIPT
run_host other "$O_CFG_OFF" other.txt
node "$O_DIR/occ-check.mjs" count "$O_DIR/other.ppm" zero

if grep -Fq "$O_TOKEN_VALUE" "$O_DIR"/*.out "$O_DIR"/*.err; then
  echo "test: 225 capability token leaked" >&2
  exit 1
fi

cat >"$O_DIR/quit.jsonl" <<'QUIT'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT
node "$AGENT_CLI" --socket "$O_SOCK" --token-file "$O_TOKEN" --role command \
  --session ses_occ_quit <"$O_DIR/quit.jsonl" \
  >"$O_DIR/quit.out" 2>"$O_DIR/quit.err" || true
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS occurrence highlighting options/commands/selection/palette"
