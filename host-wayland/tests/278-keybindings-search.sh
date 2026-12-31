#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 278. General in-view C-s/C-r jump search also works in the Key Bindings
# buffer (C-h B / describe bindings): searches binding body rows, jumps scroll
# to the matching row, highlights it, stops at view ends without wrapping,
# C-r opens backward search, C-g restores origin scroll, and logs no query text.

D278="$TMP/keybindings-search"
D278_RT="$D278/runtime"
D278_WORK="$D278/work"
D278_SOCK="$D278_RT/context.sock"
D278_TOKEN="$D278_RT/token"
D278_STEPS="$D278/steps"
mkdir -p "$D278_RT" "$D278_WORK" "$D278_STEPS"
chmod 700 "$D278_RT"
printf 'alpha\n' >"$D278_WORK/a.txt"

# 26 custom bindings ensure the query row is well below the first body page.
python3 - "$D278/profile.json" <<'PY'
import json, sys, string
bs = []
for ch in string.ascii_lowercase[:-2]:
    bs.append({"key": "C-c " + ch, "command": "describe bindings"})
bs.append({"key": "C-c za", "command": "describe bindings"})
bs.append({"key": "C-c zb", "command": "describe bindings"})
bs.append({"key": "F8", "command": "describe bindings"})
json.dump({
    "schema": "trich-init/v1",
    "profile": "KeyBindingsSearch",
    "options": {},
    "commands": [],
    "bindings": bs,
    "places": [],
    "roots": [],
    "warnings": [],
}, open(sys.argv[1], "w"))
PY
chmod 600 "$D278/profile.json"

"$GO_WRAPPER" --service socket --runtime-dir "$D278_RT" --work "$D278_WORK" \
  --context-id ctx-host-278-kb-search --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$D278/svc.out" 2>"$D278/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D278_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 278: service exited early" >&2
    cat "$D278/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D278_SOCK" ] || {
  echo "test 278: service socket missing" >&2
  cat "$D278/svc.err" >&2 || true
  exit 1
}
D278_TOKEN_VALUE=$(cat "$D278_TOKEN")

cat >"$D278/script.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-h
key B
describe-bindings status
key C-s
text C-c z
view-search status
describe-bindings status
key C-g
view-search status
describe-bindings status
key C-s
text C-c z
view-search status
key C-s
view-search status
key C-s
view-search status
key C-r
view-search status
key Enter
view-search status
key End
describe-bindings status
key C-r
text C-c z
view-search status
describe-bindings status
key Escape
view-search status
describe-bindings status
key C-s
text zzznomatchzzz
view-search status
key Escape
view-search status
key C-s
text C-c a
view-search status
key C-g
view-search status
describe-bindings status
key C-r
text C-c a
view-search status
key C-g
view-search status
describe-bindings status
key Home
describe-bindings status
key C-s
text f8
view-search status
key C-g
key C-s
text F8
view-search status
key C-g
view-search status
describe-bindings page-down
describe-bindings status
key C-s
text F8
view-search status
key C-g
describe-bindings status
key C-r
text F8
view-search status
key Escape
view-search status
SCRIPT

set +e
HOME="$D278_WORK" TRICH_SECRET_TOKEN="$D278_TOKEN_VALUE" \
  API_KEY="$D278_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$D278_SOCK" --token-file "$D278_TOKEN" --role edit \
  --work "$D278_WORK" --profile-config "$D278/profile.json" \
  --exit-after-ready --script "$D278/script.txt" \
  --ppm-step-dir "$D278_STEPS" --ppm "$D278/final.ppm" \
  --width 800 --height 400 --no-syntax --theme dark \
  >"$D278/host.out" 2>"$D278/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 278: host exited $rc" >&2
  cat "$D278/host.out" "$D278/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D278/host.err" || {
  echo "test 278: host missing ready stage" >&2
  cat "$D278/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D278/host.out"; then
  echo "test 278: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D278/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D278/host.out"; then
  echo "test 278: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D278/host.out" >&2 || true
  exit 1
fi
if grep -Fq "$D278_TOKEN_VALUE" "$D278/host.out" "$D278/host.err" \
    "$D278/final.ppm" "$D278_STEPS"/*.ppm; then
  echo "test 278: leaked capability token" >&2
  exit 1
fi
if grep -q 'zzznomatchzzz' "$D278/host.out"; then
  echo "test 278: query text leaked into logs" >&2
  exit 1
fi
if grep '^info view_search ' "$D278/host.out" | grep -Fq 'C-c z'; then
  echo "test 278: matched query text leaked into view_search logs" >&2
  exit 1
fi

export D278 D278_STEPS
node - "$D278/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { vs: [], ds: [], scrolls: [], va: [] }
for (const line of lines) {
  if (line.startsWith('info view_search_status ')) pending.vs.push(line)
  else if (line.startsWith('info view_search action=')) pending.va.push(line)
  else if (line.startsWith('info describe_bindings_status ')) pending.ds.push(line)
  else if (line.startsWith('info describe_bindings_scroll ')) pending.scrolls.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { vs: [], ds: [], scrolls: [], va: [] }
    }
  }
}
function fail(msg) { console.error('test: 278 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function status(n) {
  const list = step(n).vs.filter(l => l.startsWith('info view_search_status '))
  if (!list.length) fail('missing view_search_status in step ' + n)
  return list[list.length - 1]
}
function match(n) {
  const l = status(n)
  const m = l.match(/ active=(\d+) scope=(\S+) query_len=(\d+) direction=(\w+) have_match=(\d+) failed=(\d+) match_row=(\d+) .*match_col=(\d+) match_count=(\d+) /)
  if (!m) fail('bad status ' + l)
  return { active: +m[1], scope: m[2], qlen: +m[3], dir: m[4], have: +m[5], failed: +m[6], row: +m[7], col: +m[8], count: +m[9], line: l }
}
function dbStatus(n) {
  const list = step(n).ds.filter(l => l.startsWith('info describe_bindings_status '))
  if (!list.length) fail('missing describe_bindings_status in step ' + n)
  const l = list[list.length - 1]
  const m = l.match(/ active=1 .* lines=(\d+) scroll=(\d+) rows=(\d+) /)
  if (!m) fail('bad describe_bindings_status ' + l)
  return { lines: +m[1], scroll: +m[2], rows: +m[3], line: l }
}

// 1-4 open file and Key Bindings.
for (let n = 1; n <= 4; n++)
  if (!/response_ok=1 /.test(step(n).line)) fail('step ' + n + ' setup failed: ' + step(n).line)
one(step(4).ds, /^info describe_bindings_status active=1 .* scroll=0 rows=/, 'key bindings open at top')

// 5-11 C-s searches Key Bindings rows, jumps scroll, highlights, C-g restores.
{
  one(step(5).va, /^info view_search action=open scope=keybindings active=1 .*source=key$/, 'keybindings search open')
  const m = match(7)
  if (m.active !== 1 || m.scope !== 'keybindings' || !m.have || m.failed ||
      m.count < 1 || m.row < 6)
    fail('keybindings match status wrong: ' + m.line)
  const s = dbStatus(8)
  if (s.scroll <= 0) fail('keybindings search did not scroll to matched row: ' + s.line)
  one(step(6).scrolls, /^info describe_bindings_scroll action=scroll .*moved=1 source=text$/, 'search scroll log')
  if (match(10).active !== 0) fail('C-g did not close keybindings search')
  const restored = dbStatus(11)
  if (restored.scroll !== 0) fail('C-g did not restore keybindings origin scroll 0: ' + restored.line)
  one(step(9).va, /^info view_search action=cancel scope=keybindings /, 'keybindings cancel log')
}

// 12-22 C-s repeat at last of two matches stops without wrap; C-r recovers; Enter accepts.
{
  const m1 = match(14)
  if (!m1.have || m1.failed || m1.count !== 2) fail('keybindings second search start wrong: ' + m1.line)
  const m2 = match(16)
  if (!m2.have || m2.failed || m2.row <= m1.row) fail('keybindings C-s next wrong: ' + m2.line)
  const end = match(18)
  if (end.active !== 1 || end.have !== 0 || end.failed !== 1 || end.row !== m2.row)
    fail('C-s past end did not stop at last match: ' + end.line)
  const back = match(20)
  if (!back.have || back.failed || back.row !== m1.row)
    fail('C-r recover after end stop wrong: ' + back.line)
  if (match(22).active !== 0) fail('Enter did not close keybindings search')
}

// 23-31 End origin; C-r opens backward search; Escape restores bottom scroll.
{
  const bottom = dbStatus(24)
  if (bottom.scroll <= 0) fail('End did not scroll keybindings to bottom: ' + bottom.line)
  const bwd = match(27)
  if (!bwd.active || !bwd.have || bwd.failed || bwd.dir !== 'backward' ||
      bwd.scope !== 'keybindings' || bwd.count !== 2)
    fail('C-r backward-open keybindings search wrong: ' + bwd.line)
  const s = dbStatus(28)
  if (s.scroll <= 0) fail('backward match did not keep/jump scrolled view: ' + s.line)
  if (match(30).active !== 0) fail('Escape did not cancel keybindings search')
  const restored = dbStatus(31)
  if (restored.scroll !== bottom.scroll)
    fail('Escape did not restore keybindings origin scroll ' + bottom.scroll + ': ' + restored.line)
}

// 32-36 no-match query reports failed; Escape cancels.
{
  const no = match(34)
  if (no.active !== 1 || no.scope !== 'keybindings' || no.have !== 0 ||
      no.failed !== 1 || no.count !== 0)
    fail('keybindings no-match status wrong: ' + no.line)
  if (match(36).active !== 0) fail('Escape did not close no-match keybindings search')
}

// 37-71 pane-edge origins: C-s starts at the top visible body row; C-r starts
// at the bottom visible body row; case-insensitive f8/F8 from top; mid-scroll
// C-s finds below the pane while C-r does not search past the pane bottom.
{
  const bottom = dbStatus(31)
  const failAbove = match(39)
  if (failAbove.active !== 1 || failAbove.have !== 0 || failAbove.failed !== 1)
    fail('C-s from bottom visible top should not find row above pane: ' + failAbove.line)
  if (match(41).active !== 0) fail('C-g did not close failed bottom C-s')
  if (dbStatus(42).scroll !== bottom.scroll)
    fail('C-g did not restore bottom scroll after failed C-s: ' + dbStatus(42).line)
  const backAbove = match(45)
  if (!backAbove.active || backAbove.scope !== 'keybindings' || !backAbove.have ||
      backAbove.failed || backAbove.dir !== 'backward')
    fail('C-r from bottom visible bottom did not find row above pane: ' + backAbove.line)
  if (match(47).active !== 0) fail('C-g did not close bottom C-r search')
  if (dbStatus(48).scroll !== bottom.scroll)
    fail('C-g did not restore bottom scroll after C-r: ' + dbStatus(48).line)
  if (dbStatus(50).scroll !== 0) fail('Home did not return keybindings to top: ' + dbStatus(50).line)
  const lower = match(53)
  const upper = match(57)
  if (!lower.active || lower.scope !== 'keybindings' || !lower.have ||
      lower.failed || lower.count !== 1 || lower.row < 6)
    fail('lowercase f8 did not match uppercase F8 binding: ' + lower.line)
  if (!upper.active || !upper.have || upper.failed || upper.count !== 1 ||
      upper.row !== lower.row)
    fail('uppercase F8 query did not match same row: ' + upper.line)
  if (match(59).active !== 0) fail('C-g did not close F8 search')
  const mid = dbStatus(61)
  const midTop = 6 + mid.scroll
  if (mid.scroll <= 0) fail('page-down did not scroll key bindings: ' + mid.line)
  const midDown = match(64)
  if (!midDown.active || !midDown.have || midDown.failed ||
      midDown.row < midTop)
    fail('C-s mid-scroll did not find row below visible top: ' + midDown.line)
  if (dbStatus(66).scroll !== mid.scroll)
    fail('C-g did not restore mid scroll after C-s: ' + dbStatus(66).line)
  const midUp = match(69)
  if (!midUp.active || midUp.have !== 0 || midUp.failed !== 1 ||
      midUp.dir !== 'backward')
    fail('C-r mid-scroll should stop at bottom visible row, not search past it: ' + midUp.line)
  if (match(71).active !== 0) fail('Escape did not close mid C-r search')
}

// Match framing draws prompt-border highlight pixels vs no-match frame.
{
  const stepsDir = process.env.D278_STEPS
  function readPPM(file) {
    const b = fs.readFileSync(file)
    let p = 0
    function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
    tok(); const w = +tok(), h = +tok(); tok(); p++
    return { w, h, d: b.subarray(p) }
  }
  function accent(file) {
    const im = readPPM(file)
    let n = 0
    for (let i = 0; i < im.d.length; i += 3)
      if (im.d[i] === 38 && im.d[i + 1] === 139 && im.d[i + 2] === 210) n++
    return n
  }
  const withMatch = accent(stepsDir + '/step-07.ppm')
  const noMatch = accent(stepsDir + '/step-34.ppm')
  if (withMatch <= noMatch + 100)
    fail('matched keybindings search did not draw prompt_border highlight (accent ' + withMatch + ' vs ' + noMatch + ')')
}
console.log('  keybindings search assertions PASS')
NODE
printf '%s\n' 'test: PASS Key Bindings buffer in-view C-s/C-r jump search + highlight + no-wrap'
