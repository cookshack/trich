#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- native missing-command shrug parity ----------------
# Electron Bred shows U.shrug in the minibuffer/status when a complete key
# sequence has no command, and has a shrug command. Native host: shrug
# HostCommand (A-x/M-x/profile/command/describe-key/list), Dir/Code/list/
# overlay missing-key shrug, bound keys/typing unaffected, prompt/execute
# typing, pending C-x/C-c/A-g/s prefixes, status PPM/evidence, token non-leak.
SH_DIR="$TMP/shrug"
SH_RUNTIME="$SH_DIR/runtime"
SH_WORK="$SH_DIR/work"
SH_SOCK="$SH_RUNTIME/context.sock"
SH_TOKEN="$SH_RUNTIME/token"
SH_CFG="$SH_DIR/profile-config.json"
SH_STEPS="$SH_DIR/steps"
mkdir -p "$SH_RUNTIME" "$SH_WORK" "$SH_STEPS"
chmod 700 "$SH_RUNTIME"
printf 'edit\n' >"$SH_WORK/edit.txt"
printf 'alpha\n' >"$SH_WORK/a.txt"
cat >"$SH_CFG" <<'EOF'
{"schema":"trich-init/v1","profile":"Shrug","options":{},"commands":[],"bindings":[{"key":"C-c s","command":"shrug"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$SH_CFG"
"$GO_WRAPPER" --service socket --runtime-dir "$SH_RUNTIME" \
  --work "$SH_WORK" --context-id ctx-host-shrug --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$SH_DIR/svc.out" 2>"$SH_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SH_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: shrug socket service exited early" >&2
    cat "$SH_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SH_SOCK" ] || {
  echo "test: shrug context socket did not appear" >&2
  cat "$SH_DIR/svc.err" >&2 || true
  exit 1
}
SH_TOKEN_VALUE=$(cat "$SH_TOKEN")

cat >"$SH_DIR/script.txt" <<'EOF'
command list
open-file edit.txt 1 1
text v
key v
command run save
open-dir .
focus view-0
key v
key n
key s
key x
key C-x
key z
key A-g
key z
command run buffers
key z
key Escape
focus ses_main
key z
focus view-0
key C-x C-f
text v
key Escape
key A-x
text v
key Escape
key A-x
text shrug
key Enter
key M-x
text shrug
key Enter
command run shrug
describe-key open
describe-key key C-c s
key C-c s
focus view-0
key C-x C-f
text v
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$SH_SOCK" --token-file "$SH_TOKEN" --role edit \
  --work "$SH_WORK" --profile-config "$SH_CFG" \
  --exit-after-ready --script "$SH_DIR/script.txt" \
  --ppm-step-dir "$SH_STEPS" --ppm "$SH_DIR/shrug.ppm" \
  --width 800 --height 400 >"$SH_DIR/run.out" 2>"$SH_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: shrug host exited $rc" >&2
  cat "$SH_DIR/run.out" "$SH_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$SH_DIR/run.err" || {
  echo "test: shrug host missing ready stage" >&2
  cat "$SH_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$SH_DIR/run.out"; then
  echo "test: shrug host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$SH_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$SH_DIR/run.out"; then
  echo "test: shrug host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$SH_DIR/run.out" >&2 || true
  exit 1
fi
[ "$(cat "$SH_WORK/edit.txt")" = "vvedit" ] || {
  echo "test: shrug editable typing v did not insert: $(cat "$SH_WORK/edit.txt")" >&2
  cat "$SH_WORK/edit.txt" >&2 || true
  exit 1
}
node - "$SH_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = null
function blank() {
  return { reqs: [], events: [], statuses: [], keyEmpty: [], shrugs: [],
           commands: [], list: [], prompts: [], overlays: [], descs: [],
           pending: [], close: [], profile: [], results: [] }
}
pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keyEmpty.push(line)
  else if (line.startsWith('info host_shrug ')) pending.shrugs.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info describe_key ')) pending.descs.push(line)
  else if (line.startsWith('info core pending=')) pending.pending.push(line)
  else if (line.startsWith('info buffers_close ')) pending.close.push(line)
  else if (line.startsWith('info profile_binding ')) pending.profile.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
const SHRUG = '¯\\\\_(ツ)_/¯'
function fail(msg) { console.error('test: shrug ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function seqOf(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
function hasShrugStatus(n, desc) {
  if (!step(n).statuses.some(l => l.includes(SHRUG)))
    fail((desc || ('step ' + n)) + ' missing shrug host_status in ' + JSON.stringify(step(n).statuses.slice(-4)))
}
function noShrug(n, desc) {
  none(step(n).keyEmpty, /./, (desc || ('step ' + n)) + ' key_empty')
  none(step(n).shrugs, /./, (desc || ('step ' + n)) + ' host_shrug')
  none(step(n).statuses, new RegExp(SHRUG.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')), (desc || ('step ' + n)) + ' shrug status')
}

// Command registry entry: shrug is global both contexts, no default key.
one(step(1).list, /^info host_command_list index=\d+ name="shrug" key="" contexts=service,core description="Show the shrug in the status line" modes=global$/, 'shrug command list entry')

// Editable typing v still inserts (text + key paths), bound save works.
noShrug(3, 'editable text v')
noShrug(4, 'editable key v')
one([step(3).line], /active_title="edit\.txt"/, 'editable edit.txt active')
one(step(5).reqs, /op=save /, 'save after editable v typing')

// Dir v shrugs without a service request/seq bump; status shows shrug.
one(step(8).keyEmpty, /^info host_key_empty seq="v" source=key context=service surface=dir mode=dir reason=no_command$/, 'Dir v key_empty')
one(step(8).shrugs, /^info host_shrug source=key seq="v" context=service surface=dir mode=dir status=/, 'Dir v host_shrug')
hasShrugStatus(8, 'Dir v')
none(step(8).reqs, /./, 'Dir v no request')
none(step(8).events, /./, 'Dir v no service event')
if (seqOf(8) !== seqOf(7)) fail('Dir v changed service seq')

// Bound Dir n moves and does NOT shrug/status.
one(step(9).reqs, /op=dir .*"action":"move","delta":1/, 'Dir n move request')
noShrug(9, 'Dir n bound')
if (seqOf(9) === seqOf(8)) fail('Dir n did not bump seq')

// Pending prefixes resolve to missing commands: Dir s x, C-x z, A-g z.
one(step(12).pending, /^info core pending=C-x$/, 'C-x pending')
one(step(13).keyEmpty, /^info host_key_empty seq="C-x z" .*mode=dir reason=no_command$/, 'Dir C-x z key_empty')
one(step(14).pending, /^info core pending=A-g$/, 'A-g pending')
one(step(15).keyEmpty, /^info host_key_empty seq="A-g z" .*mode=dir reason=no_command$/, 'Dir A-g z key_empty')
one(step(11).keyEmpty, /^info host_key_empty seq="s x" .*mode=dir reason=no_command$/, 'Dir s x prefix key_empty')
none(step(11).reqs, /./, 'Dir s x no request')
none(step(13).reqs, /./, 'Dir C-x z no request')
none(step(15).reqs, /./, 'Dir A-g z no request')
hasShrugStatus(11, 'Dir s x')
hasShrugStatus(13, 'Dir C-x z')
hasShrugStatus(15, 'Dir A-g z')

// Buffers list overlay missing key x shrugs; Escape still closes.
one(step(16).commands, /host_command kind=execute command="buffers" source=direct .*ok=1/, 'buffers command open')
one(step(17).keyEmpty, /^info host_key_empty seq="z" .*reason=no_command$/, 'Buffers z key_empty')
hasShrugStatus(17, 'Buffers z')
none(step(17).events, /./, 'Buffers z no service event')
one(step(18).close, /^info buffers_close .*action=close|^info buffers_close /, 'Buffers Escape close')

// Code non-editable view missing key z shrugs without a service event.
one([step(19).line], /active_kind=external-stream/, 'Code view focused')
one(step(20).keyEmpty, /^info host_key_empty seq="z" source=key context=service surface=code mode=code reason=no_command$/, 'Code z key_empty')
hasShrugStatus(20, 'Code z')
none(step(20).events, /./, 'Code z no service event')

// Prompt text input typing v still inserts (not shrug); execute filter typing
// v filters (not shrug); Escape cancels.
one(step(23).prompts, /host_prompt active=1 kind=open-file .*text="v" event=edit$/, 'open-file prompt typed v')
noShrug(23, 'open-file prompt text v')
one(step(23).statuses, /Host prompt \[open-file\]: v/, 'open-file prompt status v')
one(step(24).prompts, /host_prompt active=1 kind=open-file .*event=cancel$/, 'open-file prompt cancel')
one(step(26).overlays, /execute_overlay .*kind=execute needle="v" .*event=edit/, 'execute overlay typed v')
noShrug(26, 'execute overlay text v')
one(step(26).statuses, /Execute: v/, 'execute overlay status v')
one(step(27).results, /host_prompt_result kind=execute action=cancel/, 'execute overlay cancel')

// A-x shrug / M-x shrug / command run shrug set shrug status + logs.
for (const [ n, src ] of [ [ 30, 'prompt' ], [ 33, 'prompt' ] ]) {
  one(step(n).overlays, /execute_overlay .*needle="shrug" count=1 selection=0 command="shrug"/, 'shrug overlay ' + n)
  one(step(n).commands, new RegExp('host_command kind=execute command="shrug" source=' + src + ' context=service ok=1 result=ok'), 'shrug command ' + n)
  one(step(n).shrugs, /^info host_shrug source=command seq="" context=service .*status=/, 'shrug log ' + n)
  hasShrugStatus(n, 'shrug command ' + n)
  none(step(n).reqs, /./, 'shrug command no request ' + n)
  none(step(n).events, /./, 'shrug command no service event ' + n)
}
one(step(34).commands, /host_command kind=execute command="shrug" source=direct context=service ok=1 result=ok/, 'command run shrug')
one(step(34).shrugs, /^info host_shrug source=command seq="" context=service .*status=/, 'command run shrug log')
hasShrugStatus(34, 'command run shrug')

// Profile binding + describe-key support (C-c s -> shrug).
one(step(35).prompts, /host_prompt active=1 kind=describe-key .*event=open$/, 'describe-key open')
one(step(36).descs, /^info describe_key key="C-c s" command="shrug" desc="Show the shrug in the status line" context="service" mode=dir found=1$/, 'describe-key shrug')
one(step(36).statuses, /\[describe_key: C-c s -> shrug\]/, 'describe-key shrug status')
one(step(37).profile, /^info profile_binding key="C-c s" command="shrug" source=key$/, 'profile binding shrug')
one(step(37).commands, /host_command kind=execute command="shrug" source=key context=service ok=1 result=ok/, 'profile shrug command')
one(step(37).shrugs, /^info host_shrug source=command seq="" context=service .*status=/, 'profile shrug log')
hasShrugStatus(37, 'profile shrug')

// After shrug, next key clears it and prompt typing v still inserts.
one(step(39).prompts, /host_prompt active=1 kind=open-file .*event=open$/, 'open-file after shrug')
one(step(40).prompts, /host_prompt active=1 kind=open-file .*text="v" event=edit$/, 'prompt v after shrug')
noShrug(40, 'prompt v after shrug')
one(step(40).statuses, /Host prompt \[open-file\]: v/, 'prompt status after shrug')
one(step(41).prompts, /host_prompt active=1 kind=open-file .*event=cancel$/, 'final prompt cancel')
console.log('  shrug command/status/evidence/prompt assertions PASS')
NODE
# Core slice unbound key (C-x z) shrugs/logs status; bound/editable x inserts.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --exit-after-ready --width 800 --height 400 --send-key C-x --send-key z \
  --ppm "$SH_DIR/core-shrug.ppm" \
  >"$SH_DIR/core-shrug.out" 2>"$SH_DIR/core-shrug.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: shrug core unbound key host exited $rc" >&2
  cat "$SH_DIR/core-shrug.out" "$SH_DIR/core-shrug.err" >&2 || true
  exit 1
}
grep -q '^info host_key_empty seq="C-x z" source=key context=core surface=core mode=core reason=no_command$' \
  "$SH_DIR/core-shrug.out" || {
  echo "test: shrug core unbound key_empty missing" >&2
  grep -E 'host_key_empty|host_shrug|host_status' "$SH_DIR/core-shrug.out" >&2 || true
  exit 1
}
grep -q '^info host_shrug source=key seq="C-x z" context=core surface=core mode=core status=' \
  "$SH_DIR/core-shrug.out" || {
  echo "test: shrug core unbound host_shrug missing" >&2
  grep -E 'host_key_empty|host_shrug|host_status' "$SH_DIR/core-shrug.out" >&2 || true
  exit 1
}
grep -Fq 'info host_status text="¯\\_(ツ)_/¯" theme=dark' \
  "$SH_DIR/core-shrug.out" || {
  echo "test: shrug core unbound status missing" >&2
  grep 'host_status' "$SH_DIR/core-shrug.out" >&2 || true
  exit 1
}
grep -Fq 'info glyph_fallback cp=U+30C4 source=builtin_tsu' \
  "$SH_DIR/core-shrug.out" || {
  echo "test: shrug core ツ builtin fallback not reported" >&2
  grep -E 'glyph_fallback|host_status' "$SH_DIR/core-shrug.out" >&2 || true
  exit 1
}
node - "$SH_DIR/core-shrug.out" "$SH_DIR/core-shrug.ppm" <<'NODE'
const fs = require('fs')
const out = fs.readFileSync(process.argv[2], 'utf8')
const ppm = fs.readFileSync(process.argv[3])
const vm = out.match(/^info viewport .*scale=([0-9]+) cell=([0-9.]+) line_h=([0-9]+)/m)
if (!vm) { console.error('test: shrug face missing viewport metrics'); process.exit(1) }
const scale = Number(vm[1])
const cell = Number(vm[2])
const lineH = Number(vm[3])
let pos = 0
function tok() {
  while (pos < ppm.length && [ 10, 13, 32, 9 ].includes(ppm[pos])) pos++
  const s = pos
  while (pos < ppm.length && ppm[pos] > 32) pos++
  return ppm.toString('ascii', s, pos)
}
if (tok() !== 'P6') { console.error('test: shrug face PPM magic'); process.exit(1) }
const w = Number(tok())
const h = Number(tok())
if (Number(tok()) !== 255) { console.error('test: shrug face PPM maxval'); process.exit(1) }
if (ppm[pos] === 13 && ppm[pos + 1] === 10) pos += 2
else pos++
const data = ppm.subarray(pos)
if (data.length !== w * h * 3) { console.error('test: shrug face PPM size'); process.exit(1) }
function rgb(x, y) {
  const i = (y * w + x) * 3
  return [ data[i], data[i + 1], data[i + 2] ]
}
const bg = rgb(w - 1, 1)
const borderRow = lineH - scale
const border = rgb(w - 1, borderRow)
const yellRed = [ 220, 50, 47 ]
const yellText = [ 253, 246, 227 ]
const normalBar = [ 21, 65, 75 ]
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function diff(a, b) { return Math.abs(a[0] - b[0]) + Math.abs(a[1] - b[1]) + Math.abs(a[2] - b[2]) }
let hotBar = 0, hotText = 0, normalInk = 0
for (let y = 0; y < borderRow; y++)
  for (let x = 0; x < w; x++) {
    if (same(rgb(x, y), yellRed)) hotBar++
    if (same(rgb(x, y), yellText)) hotText++
    if (same(rgb(x, y), normalBar)) normalInk++
  }
if (hotBar < 200 || hotBar >= 10000 || hotText < 20 || normalInk < 1000) {
  console.error('test: shrug status is not a text-sized hot yell: bar=' +
    hotBar + ' text=' + hotText + ' normal=' + normalInk)
  process.exit(1)
}
function ink(x, y) { return diff(rgb(x, y), yellRed) > 20 }
const tx = 8 * scale
function cellRange(col, width) {
  return [ Math.floor(tx + col * cell), Math.ceil(tx + (col + width) * cell) ]
}
function cellInk(col, width) {
  const [ x0, x1 ] = cellRange(col, width)
  let n = 0
  for (let y = 0; y < borderRow; y++)
    for (let x = x0; x < x1; x++)
      if (ink(x, y)) n++
  return n
}
// Normal status glyphs must keep rendering: ¯ \ ( ) / ¯ and _.
for (const [ col, ch ] of [ [ 0, '¯' ], [ 1, '\\' ], [ 3, '(' ], [ 6, ')' ], [ 8, '/' ], [ 9, '¯' ] ]) {
  if (cellInk(col, 1) < 4) {
    console.error('test: shrug status glyph ' + ch + ' missing ink in cell ' + col)
    process.exit(1)
  }
}
for (const col of [ 2, 7 ]) {
  const [ x0, x1 ] = cellRange(col, 1)
  let under = 0
  for (let y = borderRow; y < lineH; y++)
    for (let x = x0; x < x1; x++)
      if (diff(rgb(x, y), yellRed) > 5) under++
  if (under < 4) {
    console.error('test: shrug status underscore missing ink in cell ' + col)
    process.exit(1)
  }
}
// ツ (U+30C4, 2 cells) must not be .notdef tofu: two separated top strokes
// plus a long diagonal reaching the lower-left, all within the wide cell.
const [ fx0, fx1 ] = cellRange(4, 2)
let faceInk = 0
let minX = fx1, maxX = -1, minY = borderRow, maxY = -1
let maxTopRuns = 0
let bottomLeft = 0
for (let y = 0; y < borderRow; y++) {
  let runs = 0
  let inRun = false
  let rowInk = 0
  for (let x = fx0; x < fx1; x++) {
    const k = ink(x, y)
    if (k) {
      faceInk++
      rowInk++
      if (x < minX) minX = x
      if (x > maxX) maxX = x
      if (y < minY) minY = y
      if (y > maxY) maxY = y
      if (!inRun) { runs++; inRun = true }
      if (y >= Math.floor(borderRow * 2 / 3) && x < (fx0 + fx1) / 2) bottomLeft++
    }
    else
      inRun = false
  }
  if (y < borderRow / 2 && rowInk > 0 && runs > maxTopRuns) maxTopRuns = runs
}
const faceW = maxX - minX + 1
const faceH = maxY - minY + 1
if (faceInk < 30 || faceW < Math.floor(2 * cell * 0.5) ||
    faceH < Math.floor(lineH * 0.5) || maxTopRuns < 2 || bottomLeft < 4) {
  console.error('test: shrug ツ face not rendered as non-tofu glyph: ink=' +
    faceInk + ' w=' + faceW + ' h=' + faceH + ' topRuns=' + maxTopRuns +
    ' bottomLeft=' + bottomLeft)
  process.exit(1)
}
console.log('  shrug ツ fallback face ink=' + faceInk + ' runs=' + maxTopRuns +
            ' hotBar=' + hotBar + ' hotText=' + hotText +
            ' cell=' + cell + ' line_h=' + lineH)
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --exit-after-ready --width 800 --height 400 --send-key x \
  --ppm "$SH_DIR/core-bound.ppm" \
  >"$SH_DIR/core-bound.out" 2>"$SH_DIR/core-bound.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: shrug core bound key host exited $rc" >&2
  cat "$SH_DIR/core-bound.out" "$SH_DIR/core-bound.err" >&2 || true
  exit 1
}
if grep -q '^info host_key_empty\|^info host_shrug ' "$SH_DIR/core-bound.out"; then
  echo "test: shrug core bound key unexpectedly shrugged" >&2
  grep -E 'host_key_empty|host_shrug' "$SH_DIR/core-bound.out" >&2 || true
  exit 1
fi
grep -q '^info core input=key command="insert" ' "$SH_DIR/core-bound.out" || {
  echo "test: shrug core bound key did not insert" >&2
  grep 'core input' "$SH_DIR/core-bound.out" >&2 || true
  exit 1
}
check_ppm_ink "$SH_STEPS/step-07.ppm" 800 400 100
check_ppm_ink "$SH_STEPS/step-08.ppm" 800 400 100
check_ppm_ink "$SH_STEPS/step-34.ppm" 800 400 100
check_ppm_ink "$SH_DIR/shrug.ppm" 800 400 100
check_ppm_ink "$SH_DIR/core-shrug.ppm" 800 400 100
if cmp -s "$SH_DIR/core-bound.ppm" "$SH_DIR/core-shrug.ppm"; then
  echo "test: shrug core unbound status PPM identical to bound insert" >&2
  exit 1
fi
if cmp -s "$SH_STEPS/step-07.ppm" "$SH_STEPS/step-08.ppm"; then
  echo "test: shrug Dir v did not change rendered status frame (7 -> 8)" >&2
  exit 1
fi
if grep -Fq "$SH_TOKEN_VALUE" "$SH_DIR"/*.out "$SH_DIR"/*.err \
   "$SH_DIR"/svc.* "$SH_WORK"/* 2>/dev/null; then
  echo "test: shrug capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: shrug context died after host detach" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$SH_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$SH_SOCK" --token-file "$SH_TOKEN" --role command \
  --session ses_shrug_quit <"$SH_DIR/quit.jsonl" \
  >"$SH_DIR/quit.out" 2>"$SH_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: shrug service quit exit $rc" >&2
  cat "$SH_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS native missing-command shrug parity (Dir/Code/list/prefixes/command/A-x/M-x/profile/describe-key/prompt typing/status PPM/evidence/token)"

