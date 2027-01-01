#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

# Use the real default line-height so the scaled prompt has room to grow.
TRICH_LINE_HEIGHT=1.5
export TRICH_LINE_HEIGHT
. "$(dirname "$0")/lib.sh"

# 283. Search-bar prompt polish: larger prompt text (scaled within the modeline
# row), prompt-coloured underline like other prompts (prompt_border normally,
# SYN_ERROR orange on failed search), and failed search keeps highlights on
# visible matches instead of clearing them.

D283="$TMP/searchbar-style"
D283_RT="$D283/runtime"
D283_WORK="$D283/work"
D283_SOCK="$D283_RT/context.sock"
D283_TOKEN="$D283_RT/token"
D283_STEPS="$D283/steps"
mkdir -p "$D283_RT" "$D283_WORK" "$D283_STEPS"
chmod 700 "$D283_RT"
printf 'alpha\n' >"$D283_WORK/alpha.txt"
printf 'beta\n' >"$D283_WORK/beta.txt"
printf 'delta\n' >"$D283_WORK/delta.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$D283_RT" --work "$D283_WORK" \
  --context-id ctx-host-283-searchbar-style --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$D283/svc.out" 2>"$D283/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D283_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 283: service exited early" >&2
    cat "$D283/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D283_SOCK" ] || {
  echo "test 283: service socket missing" >&2
  cat "$D283/svc.err" >&2 || true
  exit 1
}
D283_TOKEN_VALUE=$(cat "$D283_TOKEN")

cat >"$D283/script.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1
open-file delta.txt 1 1
buffers open
key Home
key C-s
text ta.txt
view-search status
key C-s
key C-s
view-search status
key C-s
view-search status
key C-g
view-search status
key C-s
text zzznomatch
view-search status
key C-g
buffers select alpha.txt
key C-s
text alpha
view-search status
key C-s
view-search status
key C-g
view-search status
SCRIPT

set +e
HOME="$D283_WORK" TRICH_SECRET_TOKEN="$D283_TOKEN_VALUE" \
  API_KEY="$D283_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$D283_SOCK" --token-file "$D283_TOKEN" --role edit \
  --work "$D283_WORK" --exit-after-ready --script "$D283/script.txt" \
  --ppm-step-dir "$D283_STEPS" --ppm "$D283/final.ppm" \
  --width 800 --height 400 --no-syntax --theme dark \
  >"$D283/host.out" 2>"$D283/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 283: host exited $rc" >&2
  cat "$D283/host.out" "$D283/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D283/host.err" || {
  echo "test 283: host missing ready stage" >&2
  cat "$D283/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D283/host.out"; then
  echo "test 283: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D283/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D283/host.out"; then
  echo "test 283: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D283/host.out" >&2 || true
  exit 1
fi

D283_FULL="$D283/full-steps"
mkdir -p "$D283_FULL"
set +e
HOME="$D283_WORK" TRICH_SECRET_TOKEN="$D283_TOKEN_VALUE" \
  API_KEY="$D283_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$D283_SOCK" --token-file "$D283_TOKEN" --role edit \
  --work "$D283_WORK" --exit-after-ready --script "$D283/script.txt" \
  --ppm-step-dir "$D283_FULL" --ppm "$D283/full.ppm" \
  --width 800 --height 400 --no-syntax --theme dark --full-redraw \
  >"$D283/full.out" 2>"$D283/full.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 283: full-redraw host exited $rc" >&2
  cat "$D283/full.out" "$D283/full.err" >&2 || true
  exit 1
fi
if ! grep -q '^info redraw .* full=0 ' "$D283/host.out"; then
  echo "test 283: partial redraw not used in normal run" >&2
  exit 1
fi
for f in "$D283_STEPS"/step-*.ppm; do
  b=$(basename "$f")
  if ! cmp -s "$f" "$D283_FULL/$b"; then
    echo "test 283: partial vs full redraw differs at $b" >&2
    exit 1
  fi
done
export D283 D283_STEPS
node - "$D283/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { bar: [], vs: [] }
for (const line of lines) {
  if (line.startsWith('info host_search_bar active=1 ')) pending.bar.push(line)
  else if (line.startsWith('info view_search_status ')) pending.vs.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { bar: [], vs: [] }
    }
  }
}
function fail(msg) { console.error('test: 283 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function vs(n) {
  const list = step(n).vs.filter(l => l.startsWith('info view_search_status '))
  if (!list.length) fail('missing view_search_status step ' + n)
  const l = list[list.length - 1]
  const m = l.match(/ active=(\d+) .*have_match=(\d+) failed=(\d+) /)
  return { active: +m[1], have: +m[2], failed: +m[3], line: l }
}
function bar(n) {
  let list = []
  for (let i = n; i >= 1 && !list.length; i--)
    list = (steps[i] ? steps[i].bar : []).filter(l => l.startsWith('info host_search_bar active=1 '))
  if (!list.length) fail('missing active search bar log up to step ' + n)
  const l = list[list.length - 1]
  const m = l.match(/ prompt_scale=([0-9.]+) underline_h=(\d+) pane=-?\d+ x=(-?\d+) y=(-?\d+) w=(\d+) h=(\d+) /)
  if (!m) fail('bad search bar log: ' + l)
  const f = l.match(/ failed=(\d+) /)
  return { scale: +m[1], ul: +m[2], x: +m[3], y: +m[4], w: +m[5], h: +m[6],
           failed: f ? +f[1] : -1, line: l }
}
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  tok(); const w = +tok(), h = +tok(); tok(); p++
  return { w, h, d: b.subarray(p) }
}
const stepsDir = process.env.D283_STEPS
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [im.d[i], im.d[i + 1], im.d[i + 2]]
}
function same(c, rgb) { return c[0] === rgb[0] && c[1] === rgb[1] && c[2] === rgb[2] }
function countColor(im, rgb, x0, y0, x1, y1) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++)
      if (same(px(im, x, y), rgb)) n++
  return n
}

// Step 8 is the successful match frame; step 11 is failed at end; step 18 is
// the no-match failed frame.
const okVs = vs(8)
if (!okVs.active || !okVs.have || okVs.failed) fail('normal search state wrong: ' + okVs.line)
const okBar = bar(8)
if (!(okBar.scale > 1.1)) fail('prompt text is not scaled up: ' + okBar.line)
if (okBar.ul < 1) fail('prompt underline height missing: ' + okBar.line)
if (okBar.failed !== 0) fail('normal bar marked failed: ' + okBar.line)

const okIm = readPPM(stepsDir + '/step-08.ppm')
const promptBlue = [0x26, 0x8b, 0xd2]
const synOrange = [0xdc, 0x32, 0x2f]
// underline spans the entire bar width in the prompt colour
for (let x = okBar.x; x < okBar.x + okBar.w; x++) {
  const c = px(okIm, x, okBar.y + okBar.h - 1)
  if (!same(c, promptBlue))
    fail('normal search underline not prompt_border at x=' + x + ' got ' + c)
}
// query glyph ink exists in the text area above the underline in prompt color
const barTextInk = countColor(okIm, promptBlue, okBar.x + okBar.ul * 4,
                              okBar.y, okBar.x + okBar.w,
                              okBar.y + okBar.h - okBar.ul)
if (barTextInk < 20) fail('scaled prompt query ink missing in bar: ' + barTextInk)

const endVs = vs(11)
if (endVs.active !== 1 || endVs.have !== 0 || endVs.failed !== 1)
  fail('failed-end state wrong: ' + endVs.line)
const endBar = bar(11)
if (endBar.failed !== 1) fail('failed bar not marked failed: ' + endBar.line)
const endIm = readPPM(stepsDir + '/step-11.ppm')
for (let x = endBar.x; x < endBar.x + endBar.w; x++) {
  const c = px(endIm, x, endBar.y + endBar.h - 1)
  if (!same(c, synOrange))
    fail('failed search underline not SYN_ERROR at x=' + x + ' got ' + c)
}
// Failed search keeps the prompt_border highlight on the visible match row.
const contentY0 = endBar.y + endBar.h
const kept = countColor(endIm, promptBlue, endBar.x, contentY0,
                        endBar.x + endBar.w, 400 - 24)
if (kept < 100) fail('visible match highlight vanished on failed search: ' + kept + ' px')

const noVs = vs(18)
if (noVs.active !== 1 || noVs.have !== 0 || noVs.failed !== 1)
  fail('no-match failed state wrong: ' + noVs.line)
const noIm = readPPM(stepsDir + '/step-18.ppm')
const none = countColor(noIm, promptBlue, okBar.x, contentY0,
                        okBar.x + okBar.w, 400 - 24)
if (kept <= none + 100)
  fail('failed highlight retention not visible vs no-match (kept ' + kept + ', none ' + none + ')')
// 19-27 same-row origin: search alpha at alpha's own row, C-s fails at end,
// C-g restores the same selection/scroll and must clear the prompt row.
{
  const end27 = vs(27)
  if (end27.active !== 0) fail('C-g did not close same-row failed search: ' + end27.line)
  const v25 = vs(25)
  if (v25.failed !== 1) fail('same-row C-s expected failed end: ' + v25.line)
  const cancelIm = readPPM(stepsDir + '/step-27.ppm')
  let underlineLeft = 0
  for (let x = endBar.x; x < endBar.x + endBar.w; x++) {
    const c = px(cancelIm, x, endBar.y + endBar.h - 1)
    if (same(c, promptBlue) || same(c, synOrange)) underlineLeft++
  }
  if (underlineLeft > endBar.w / 2)
    fail('prompt underline remained after C-g cancel: ' + underlineLeft + ' px')
}
console.log('  search bar style/highlight assertions PASS')
NODE
printf '%s\n' 'test: PASS search prompt scaling + prompt-colour underline + failed-search highlight retention'
