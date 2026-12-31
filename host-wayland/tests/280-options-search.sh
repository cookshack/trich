#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 280. General in-view C-s/C-r jump search in the Options buffer: searches
# option rows case-insensitively, moves the Options selection (and scroll),
# highlights matches, stops at first/last match without wrapping, C-r opens
# backward search from the selected row, cancel restores origin
# selection/scroll, and logs never contain query or sensitive values.

D280="$TMP/options-search"
D280_RT="$D280/runtime"
D280_WORK="$D280/work"
D280_SOCK="$D280_RT/context.sock"
D280_TOKEN="$D280_RT/token"
D280_STEPS="$D280/steps"
mkdir -p "$D280_RT" "$D280_WORK" "$D280_STEPS"
chmod 700 "$D280_RT"
printf 'alpha\n' >"$D280_WORK/a.txt"

node - "$D280/profile.json" "$D280_WORK" <<'NODE'
const fs = require('fs')
const out = process.argv[2]
const work = process.argv[3]
const options = {}
const meta = {}
function add(name, value, extra) {
  options[name] = value
  meta[name] = Object.assign({
    type: 'str',
    source: 'profile',
    shadowed: false,
    sensitive: false,
    layers: { profile: value },
  }, extra || {})
}
add('custom.alpha', 'Alpha')
add('custom.casetarget', 'CaseTargetValue')
add('custom.early-a', 'SharedTokenA')
add('custom.early-b', 'SharedTokenB')
add('custom.sensitive', 'SensitiveSecretValue', { sensitive: true })
for (let i = 0; i < 26; i++) {
  const n = String(i).padStart(2, '0')
  add('custom.opt' + n, 'Value ' + n)
}
add('custom.zeta', 'Zeta')
fs.writeFileSync(out, JSON.stringify({
  schema: 'trich-init/v1',
  profile: 'OptionsSearch',
  options,
  option_meta: meta,
  commands: [],
  bindings: [],
  places: [],
  roots: [work],
  warnings: [],
}))
NODE
chmod 600 "$D280/profile.json"

"$GO_WRAPPER" --service socket --runtime-dir "$D280_RT" --work "$D280_WORK" \
  --context-id ctx-host-280-options-search --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$D280/svc.out" 2>"$D280/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D280_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 280: service exited early" >&2
    cat "$D280/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D280_SOCK" ] || {
  echo "test 280: service socket missing" >&2
  cat "$D280/svc.err" >&2 || true
  exit 1
}
D280_TOKEN_VALUE=$(cat "$D280_TOKEN")

cat >"$D280/script.txt" <<'SCRIPT'
open-file a.txt 1 1
command run options
options status
options select custom.alpha
options status
key C-s
text casetargetvalue
view-search status
options status
key C-g
view-search status
options status
key C-s
text sharedtoken
view-search status
key C-s
view-search status
key C-s
view-search status
key C-r
view-search status
key C-r
view-search status
key Enter
view-search status
options select custom.zeta
options status
key C-r
text sharedtoken
view-search status
key Escape
view-search status
options status
options select custom.alpha
options status
key C-s
text opt20
view-search status
options status
key Escape
options status
key C-s
text zzznomatch
view-search status
key Escape
view-search status
SCRIPT

set +e
HOME="$D280_WORK" TRICH_SECRET_TOKEN="$D280_TOKEN_VALUE" \
  API_KEY="$D280_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$D280_SOCK" --token-file "$D280_TOKEN" --role edit \
  --work "$D280_WORK" --profile-config "$D280/profile.json" \
  --exit-after-ready --script "$D280/script.txt" \
  --ppm-step-dir "$D280_STEPS" --ppm "$D280/final.ppm" \
  --width 800 --height 400 --no-syntax --theme dark \
  >"$D280/host.out" 2>"$D280/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 280: host exited $rc" >&2
  cat "$D280/host.out" "$D280/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D280/host.err" || {
  echo "test 280: host missing ready stage" >&2
  cat "$D280/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D280/host.out"; then
  echo "test 280: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D280/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D280/host.out"; then
  echo "test 280: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D280/host.out" >&2 || true
  exit 1
fi
if grep -Fq "$D280_TOKEN_VALUE" "$D280/host.out" "$D280/host.err" \
    "$D280/final.ppm" "$D280_STEPS"/*.ppm; then
  echo "test 280: leaked capability token" >&2
  exit 1
fi
if grep -q 'zzznomatch\|SensitiveSecretValue' "$D280/host.out"; then
  echo "test 280: query or sensitive value leaked into logs" >&2
  exit 1
fi
if grep '^info view_search' "$D280/host.out" | grep -Eiq 'casetargetvalue|sharedtoken|opt20'; then
  echo "test 280: query text leaked into view_search logs" >&2
  exit 1
fi

export D280 D280_STEPS
node - "$D280/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { vs: [], os: [], osel: [], va: [] }
for (const line of lines) {
  if (line.startsWith('info view_search_status ')) pending.vs.push(line)
  else if (line.startsWith('info view_search action=')) pending.va.push(line)
  else if (line.startsWith('info options_status ')) pending.os.push(line)
  else if (line.startsWith('info options_select ')) pending.osel.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { vs: [], os: [], osel: [], va: [] }
    }
  }
}
function fail(msg) { console.error('test: 280 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function status(n) {
  const mlist = step(n).vs.filter(l => l.startsWith('info view_search_status '))
  if (!mlist.length) fail('missing view_search_status in step ' + n)
  const l = mlist[mlist.length - 1]
  const m = l.match(/ active=(\d+) scope=(\S+) query_len=(\d+) direction=(\w+) have_match=(\d+) failed=(\d+) match_row=(\d+) .*match_col=(\d+) match_count=(\d+) .* selection=(-?\d+) origin=(-?\d+) /)
  if (!m) fail('bad view_search_status ' + l)
  return { active: +m[1], scope: m[2], qlen: +m[3], dir: m[4], have: +m[5], failed: +m[6], row: +m[7], col: +m[8], count: +m[9], sel: +m[10], origin: +m[11], line: l }
}
function opt(n) {
  const list = step(n).os.filter(l => l.startsWith('info options_status '))
  if (!list.length) fail('missing options_status in step ' + n)
  const l = list[list.length - 1]
  const m = l.match(/ active=1 count=(\d+) selection=(\d+) selected_name="([^"]*)" .* scroll=(\d+) /)
  if (!m) fail('bad options_status ' + l)
  return { count: +m[1], sel: +m[2], name: m[3], scroll: +m[4], line: l }
}

// 1-4 setup + Options open.
for (let n = 1; n <= 3; n++)
  if (!/response_ok=1 /.test(step(n).line)) fail('step ' + n + ' setup failed: ' + step(n).line)
const initial = opt(3)
if (initial.count < 30) fail('Options fixture expected at least 30 rows, got ' + initial.count)

// 4 select origin alpha; 5 status; 6 C-s opens; 7 lowercase query matches uppercase value.
{
  if (opt(5).name !== 'custom.alpha') fail('origin select alpha failed: ' + opt(5).line)
  const origin = opt(5)
  one(step(6).va, /^info view_search action=open scope=options active=1 .*source=key$/, 'options search open')
  const m = status(8)
  if (!m.active || m.scope !== 'options' || !m.have || m.failed || m.count !== 1)
    fail('options casetarget match wrong: ' + m.line)
  const after = opt(9)
  if (after.sel !== m.row || after.name !== 'custom.casetarget')
    fail('options selection did not move to casetarget: ' + after.line)
  if (after.sel === origin.sel) fail('options casetarget selection unchanged')
  if (status(11).active !== 0) fail('C-g did not close options search')
  const restored = opt(12)
  if (restored.sel !== origin.sel || restored.scroll !== origin.scroll)
    fail('C-g did not restore options origin selection/scroll: ' + restored.line)
  one(step(10).va, /^info view_search action=cancel scope=options /, 'options cancel log')
}

// 13-25 sharedtoken matches two rows; C-s/C-r no-wrap stops; Enter accepts.
{
  const m = status(15)
  if (!m.have || m.failed || m.count !== 2) fail('sharedtoken expected 2 matches: ' + m.line)
  if (m.sel !== m.row) fail('sharedtoken initial selection mismatch')
  const next = status(17)
  if (!next.have || next.failed || next.row <= m.row) fail('options C-s next wrong: ' + next.line)
  const end = status(19)
  if (end.active !== 1 || end.have !== 0 || end.failed !== 1 || end.row !== next.row)
    fail('options C-s past end did not stop: ' + end.line)
  const back = status(21)
  if (!back.have || back.failed || back.row !== m.row) fail('options C-r recover wrong: ' + back.line)
  const front = status(23)
  if (front.have !== 0 || front.failed !== 1 || front.row !== m.row)
    fail('options C-r past start did not stop: ' + front.line)
  if (status(25).active !== 0) fail('Enter did not close options search')
}

// 26-33 select zeta/status; C-r opens backward and picks last sharedtoken row.
{
  const zeta = opt(27)
  if (zeta.name !== 'custom.zeta') fail('select zeta failed: ' + zeta.line)
  one(step(28).va, /^info view_search action=open scope=options active=1 .*direction=backward .*source=key$/, 'options C-r backward open')
  const bwd = status(30)
  if (!bwd.active || bwd.scope !== 'options' || !bwd.have || bwd.failed ||
      bwd.dir !== 'backward' || bwd.count !== 2 || bwd.row !== status(17).row)
    fail('options C-r backward-open wrong: ' + bwd.line)
  if (status(32).active !== 0) fail('Escape did not cancel backward options search')
  const restored = opt(33)
  if (restored.sel !== zeta.sel || restored.scroll !== zeta.scroll)
    fail('Escape did not restore zeta selection/scroll: ' + restored.line)
}

// 34-46 opt20 search from top scrolls and reveals; cancel restores; no-match.
{
  const origin = opt(35)
  if (origin.name !== 'custom.alpha') fail('re-select alpha failed: ' + origin.line)
  const m = status(38)
  if (!m.active || m.scope !== 'options' || !m.have || m.failed || m.count !== 1)
    fail('options opt20 match wrong: ' + m.line)
  const after = opt(39)
  if (after.sel !== m.row || after.name !== 'custom.opt20')
    fail('opt20 selection wrong: ' + after.line)
  if (after.scroll <= 0) fail('opt20 search did not scroll down: ' + after.line)
  const restored = opt(41)
  if (restored.sel !== origin.sel || restored.scroll !== origin.scroll)
    fail('Escape did not restore opt20 origin selection/scroll: ' + restored.line)
  const no = status(44)
  if (no.active !== 1 || no.scope !== 'options' || no.have !== 0 || no.failed !== 1 || no.count !== 0)
    fail('options no-match wrong: ' + no.line)
  if (status(46).active !== 0) fail('Escape did not close no-match options search')
}

// PPM highlight: step 8 (match) vs step 44 (no match) from the same top view.
{
  const stepsDir = process.env.D280_STEPS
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
  const withMatch = accent(stepsDir + '/step-08.ppm')
  const noMatch = accent(stepsDir + '/step-44.ppm')
  if (withMatch <= noMatch + 100)
    fail('options search did not draw prompt_border highlight (accent ' + withMatch + ' vs ' + noMatch + ')')
}
console.log('  options search assertions PASS')
NODE
printf '%s\n' 'test: PASS Options buffer in-view C-s/C-r jump search (case-insensitive, selection/scroll, no-wrap, highlight)'
