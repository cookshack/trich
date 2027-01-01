#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 286. Code Prompt/Steer panels reserve real transcript rows; the pane
# scrollbar must live in that same visible viewport instead of running under
# the prompt panel. Covers rendered track/arrow geometry above the panel
# (including multiline growth), scrollbar thumb/track hit-testing with the
# reserved rows (max/arrow actions), prompt-strip clicks not captured by the
# scrollbar, and close restoring the full-height bar. Token/log checks hold.
CS_DIR="$TMP/code-prompt-scrollbar"
CS_RUNTIME="$CS_DIR/runtime"
CS_WORK="$CS_DIR/work"
CS_SOCK="$CS_RUNTIME/context.sock"
CS_TOKEN="$CS_RUNTIME/token"
CS_STEPS="$CS_DIR/steps"
mkdir -p "$CS_RUNTIME" "$CS_WORK" "$CS_STEPS"
chmod 700 "$CS_RUNTIME"
printf '{"type":"server.connected","data":{}}\n' >"$CS_DIR/empty.events.jsonl"

"$GO_WRAPPER" --service socket --runtime-dir "$CS_RUNTIME" \
  --work "$CS_WORK" --context-id ctx-code-prompt-scrollbar --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CS_DIR/svc.out" 2>"$CS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CS_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 286 service exited early" >&2
    cat "$CS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CS_SOCK" ] || {
  echo "test: 286 socket service did not appear" >&2
  cat "$CS_DIR/svc.err" >&2 || true
  exit 1
}

cat >"$CS_DIR/script.txt" <<'EOS'
focus ses_main
key Enter
pointer-down 784 45
pointer-up 784 45
pointer-down 784 149
pointer-up 784 149
pointer-down 784 180
pointer-up 784 180
key A-j
text second line
pointer-down 784 45
pointer-up 784 45
pointer-down 784 130
pointer-up 784 130
key Escape
EOS

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${CS_WL_DISPLAY:-wayland-test}" \
  timeout 45 "$BIN" --socket "$CS_SOCK" --token-file "$CS_TOKEN" \
  --role edit --work "$CS_WORK" --no-syntax --exit-after-ready \
  --script "$CS_DIR/script.txt" --width 800 --height 200 \
  --ppm-step-dir "$CS_STEPS" --ppm "$CS_DIR/frame.ppm" \
  >"$CS_DIR/host.out" 2>"$CS_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 286 host exited $rc" >&2
  cat "$CS_DIR/host.out" "$CS_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CS_DIR/host.err" || {
  echo "test: 286 host missing ready stage" >&2
  cat "$CS_DIR/host.err" >&2 || true
  exit 1
}

export CS_DIR CS_STEPS CS_TOKEN
node - "$CS_DIR/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 286 ' + m); process.exit(1) }
function has(step, re, m) {
  if (!step.logs.some(l => re.test(l)))
    fail(m + ' missing ' + re + ' in ' +
      JSON.stringify(step.logs.filter(l => /scrollbar|prompt|click|pane/.test(l)).slice(-10)))
}
function none(step, re, m) {
  if (step.logs.some(l => re.test(l))) fail(m + ' unexpected ' + re)
}
const steps = []
let bucket = []
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    steps.push({ index: Number(m[1]), line: l, logs: bucket })
    bucket = []
  } else bucket.push(l)
}
function findStep(sub, start) {
  for (let i = start || 0; i < steps.length; i++)
    if (steps[i].line.includes('command=' + sub)) return i
  return -1
}
function stepEnv(sub, start, label) {
  const i = findStep(sub, start)
  if (i < 0) fail('missing step ' + (label || sub))
  return { idx: i, step: steps[i] }
}
function num(step, re, name) {
  const l = step.logs.find(x => re.test(x))
  if (!l) fail('missing log for ' + name)
  const m = l.match(re)
  return Number(m[1])
}
function ppmPath(step) {
  return process.env.CS_STEPS + '/step-' +
    String(step.index).padStart(2, '0') + '.ppm'
}
function readPpm(path) {
  const buf = fs.readFileSync(path)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad ppm magic ' + path)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad ppm max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(img, x, y) {
  const i = (y * img.w + x) * 3
  return [ img.data[i], img.data[i + 1], img.data[i + 2] ]
}
function same(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
// Locate the pane's vertical scrollbar gutter from the frame and count ink in
// the bottom two arrow-button rows just above the prompt panel top. A bar
// still spanning the full pane hides its bottom arrows under the panel; a bar
// ending at the reserved content bottom keeps arrow ink there.
function bottomArrowInk(img, panelY) {
  const pageBg = px(img, img.w - 1, 100)
  let xr = -1
  for (let x = img.w - 1; x >= 0; x--) {
    if (!same(px(img, x, 100), pageBg)) { xr = x; break }
  }
  if (xr < 0) fail('scrollbar gutter missing from frame')
  // Row 100 is inside the track (between the arrow buttons and clear of the
  // thumb) for the open/top/multiline/closed frames used below.
  const scanY = 100
  const track = px(img, xr, scanY)
  let xl = xr
  while (xl > 0 && same(px(img, xl - 1, scanY), track) && xr - (xl - 1) < 32)
    xl--
  let ink = 0
  for (let y = panelY - 14; y < panelY; y++)
    for (let x = xl + 3; x < xr - 2; x++)
      if (!same(px(img, x, y), track)) ink++
  return ink
}

// ---- prompt open: reserved rows and scrollbar viewport --------------------
const open = stepEnv('key Enter', 0, 'Code prompt open')
has(open.step, /^info host_prompt_panel .*kind=code-prompt .* y=152 .* inset=2 content_rows=6 /,
    'open panel geometry')
has(open.step, /^info service_pane .* first_line=20 /,
    'transcript scrolled by reserved rows')
const panelY = num(open.step, /^info host_prompt_panel .* y=(\d+) /, 'panel y')
if (panelY !== 152) fail('expected prompt panel top y=152, got ' + panelY)

// Top arrow click must use the reserved visible rows: transcript total is 26
// (18 top line + 8 legacy viewport rows), so max scroll with 6 visible rows is
// 20, not 18 from an unadjusted hit-test viewport.
const top1 = stepEnv('pointer-down 784 45', 0, 'top arrow click')
has(top1.step, /^info host_scrollbar action=top source=pointer axis=y target=pane pane=pane-0 pos=0 old=20 max=20 moved=1$/,
    'top arrow hit/scroll with reserved viewport')
const frameTop1 = readPpm(ppmPath(top1.step))
if (bottomArrowInk(frameTop1, panelY) <= 0)
  fail('scrollbar bottom arrow ink missing above prompt panel at y=' + panelY)

// Bottom double-arrow click just above the panel scrolls back to the true end
// and reports the reserved max (20). Before the viewport fix this point was
// track/overscroll and the bottom arrow sat hidden under the panel.
const bottom1 = stepEnv('pointer-down 784 149', 0, 'bottom arrow click')
has(bottom1.step, /^info host_scrollbar action=bottom source=pointer axis=y target=pane pane=pane-0 pos=20 old=0 max=20 moved=1$/,
    'bottom arrow hit/scroll above prompt')

// A click inside the prompt strip (input row at y=180, same right-edge x) must
// reach the prompt, never the scrollbar that used to extend under the panel.
const promptClick = stepEnv('pointer-down 784 180', 0, 'prompt input click')
has(promptClick.step, /^info prompt_pointer kind=code-prompt action=cursor source=pointer .* reason=input /,
    'prompt input cursor placement')
none(promptClick.step, /^info (host_scrollbar|scrollbar_drag) /,
     'prompt strip captured scrollbar')

// ---- multiline prompt growth moves the bar end and hit viewport ------------
const grow = stepEnv('key A-j', 0, 'multiline prompt')
has(grow.step, /^info host_prompt_panel .*kind=code-prompt .* y=133 .* inset=3 content_rows=5 /,
    'multiline panel geometry')
const panelY2 = num(grow.step, /^info host_prompt_panel .* y=(\d+) /,
                    'multiline panel y')
if (panelY2 !== 133) fail('expected multiline panel top y=133, got ' + panelY2)

const top2 = stepEnv('pointer-down 784 45', top1.idx + 1, 'multiline top arrow')
has(top2.step, /^info host_scrollbar action=top source=pointer axis=y target=pane pane=pane-0 pos=0 old=21 max=21 moved=1$/,
    'multiline top arrow uses grown reserved rows')
const frameTop2 = readPpm(ppmPath(top2.step))
if (bottomArrowInk(frameTop2, panelY2) <= 0)
  fail('scrollbar bottom arrow ink missing above grown prompt panel at y=' + panelY2)

const bottom2 = stepEnv('pointer-down 784 130', 0, 'multiline bottom arrow')
has(bottom2.step, /^info host_scrollbar action=bottom source=pointer axis=y target=pane pane=pane-0 pos=21 old=0 max=21 moved=1$/,
    'multiline bottom arrow hit/scroll')

// ---- close restores the full-height bar ------------------------------------
const closed = stepEnv('key Escape', 0, 'prompt close')
has(closed.step, /^info service_pane .* first_line=18 /, 'close restores transcript')
none(closed.step, /^info host_prompt_panel /, 'panel cleared on close')
const closedFrame = readPpm(ppmPath(closed.step))
const closedArrow = bottomArrowInk(closedFrame, 190)
if (closedArrow <= 0)
  fail('closed pane scrollbar bottom arrow missing at pane bottom')

const token = fs.readFileSync(process.env.CS_TOKEN, 'utf8').trim()
if (token && lines.some(l => l.includes(token)))
  fail('log leaked capability token')
console.log('  Code prompt scrollbar viewport/hit/arrow/multiline assertions PASS')
NODE

echo "test: PASS 286 Code prompt scrollbar stays above prompt (viewport/arrow/hit/multiline/close)"
