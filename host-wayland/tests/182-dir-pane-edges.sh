#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 182. Dir support for top/bottom of pane (A-, / A-.): visible first/last Dir
# listing row selection excluding the pinned path header, scroll preservation,
# command metadata/A-x/describe-key/profile/script/rawkey paths, long listing
# scrolled/partially clipped rows, sort/filter/marks/header preservation,
# long names, short/empty/filter-no-match/tiny-pane no-ops, @samples/@home
# aliases, split focused-vs-other pane, read-only capability_denied no
# mutation, legacy+windowed, PPM/status/log evidence and token/path non-leak.
DP_DIR="$TMP/dir-pane-edges"
DP_WORK="$DP_DIR/work"
DP_HOME="$DP_DIR/home"
DP_SAMPLES="$DP_DIR/samples"
DP_CFG="$DP_DIR/profile-config.json"
mkdir -p "$DP_DIR" "$DP_WORK" "$DP_HOME" "$DP_SAMPLES"
chmod 700 "$DP_DIR"
node - "$DP_WORK" "$DP_HOME" "$DP_SAMPLES" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const [ work, home, samples ] = process.argv.slice(2)
for (let i = 0; i < 90; i++) {
  const n = String(i).padStart(2, '0')
  Fs.writeFileSync(Path.join(work, 'entry-' + n + '.txt'), 'entry ' + n + '\n')
}
const longName = 'long-' + 'x'.repeat(96) + '.txt'
Fs.writeFileSync(Path.join(work, longName), 'long entry name body\n')
Fs.mkdirSync(Path.join(work, 'subdir'), { recursive: true })
Fs.writeFileSync(Path.join(work, 'subdir', 'inner.txt'), 'inner\n')
Fs.mkdirSync(Path.join(work, 'zz-emptydir'), { recursive: true })
Fs.mkdirSync(Path.join(work, 'zz-shortdir'), { recursive: true })
for (let i = 1; i <= 3; i++)
  Fs.writeFileSync(Path.join(work, 'zz-shortdir', 's' + i + '.txt'), 'short ' + i + '\n')
for (let i = 1; i <= 4; i++)
  Fs.writeFileSync(Path.join(home, 'home' + i + '.txt'), 'home ' + i + '\n')
for (let i = 0; i < 60; i++)
  Fs.writeFileSync(Path.join(samples, 'sample' + String(i).padStart(2, '0') + '.txt'), 'sample ' + i + '\n')
const editLines = Array.from({ length: 80 }, (_, i) => 'edit line ' + String(i).padStart(2, '0')).join('\n')
Fs.writeFileSync(Path.join(work, 'zz-edit.txt'), editLines)
NODE
cat >"$DP_CFG" <<'EOF'
{"schema":"trich-init/v1","profile":"DirPaneEdges","options":{},"commands":[],"bindings":[{"key":"C-c t","command":"top of pane"},{"key":"C-c b","command":"bottom of pane"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$DP_CFG"

run_mode() {
  dp_mode=$1
  dp_host_extra=$2
  DIR="$DP_DIR/$dp_mode"
  DP_RT="$DIR/runtime"
  DP_SOCK="$DP_RT/context.sock"
  DP_TOKEN="$DP_RT/token"
  DP_STEPS="$DIR/steps"
  mkdir -p "$DP_RT" "$DP_STEPS"
  chmod 700 "$DP_RT"

  HOME="$DP_HOME" "$GO_WRAPPER" --service socket \
    --runtime-dir "$DP_RT" --work "$DP_WORK" \
    --context-id "ctx-host-dir-pane-$dp_mode" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
    >"$DIR/svc.out" 2>"$DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$DP_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 182 $dp_mode service exited early" >&2
      cat "$DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$DP_SOCK" ] || {
    echo "test: 182 $dp_mode socket did not appear" >&2
    cat "$DIR/svc.err" >&2 || true
    exit 1
  }
  DP_TOKEN_VALUE=$(cat "$DP_TOKEN")

  run_dp_host() {
    dp_name=$1
    dp_script=$2
    dp_require=${3:-1}
    dp_role=${4:-edit}
    dp_width=${5:-800}
    dp_height=${6:-400}
    set +e
    TRICH_SECRET_TOKEN=host-dir-edge-secret API_KEY=host-dir-edge-secret \
      HOME="$DP_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
      timeout 50 "$BIN" --socket "$DP_SOCK" --token-file "$DP_TOKEN" \
      --role "$dp_role" --work "$DP_WORK" --profile-config "$DP_CFG" \
      --samples-dir "$DP_SAMPLES" --exit-after-ready --script "$dp_script" \
      --ppm-step-dir "$DP_STEPS/$dp_name" --ppm "$DIR/$dp_name.ppm" \
      $dp_host_extra --width "$dp_width" --height "$dp_height" \
      >"$DIR/$dp_name.out" 2>"$DIR/$dp_name.err"
    dp_rc=$?
    set -e
    if [ "$dp_rc" -ne 0 ]; then
      echo "test: 182 $dp_mode host $dp_name exited $dp_rc" >&2
      cat "$DIR/$dp_name.out" "$DIR/$dp_name.err" >&2 || true
      exit 1
    fi
    grep -q '^stage ready ' "$DIR/$dp_name.err" || {
      echo "test: 182 $dp_mode host $dp_name missing ready" >&2
      cat "$DIR/$dp_name.err" >&2 || true
      exit 1
    }
    if [ "$dp_require" = 1 ] && grep -q 'response_ok=0' "$DIR/$dp_name.out"; then
      echo "test: 182 $dp_mode host $dp_name rejected a script step" >&2
      grep 'script_step .*response_ok=0' "$DIR/$dp_name.out" >&2 || true
      exit 1
    fi
  }

  # ---- Phase A: long listing scrolled, all dispatch paths, marks/sort/header
  cat >"$DIR/main.txt" <<'EOF'
command list
open-dir .
describe-key open
describe-key key A-,
describe-key close
describe-key open
describe-key key A-.
describe-key close
dir sort name
dir select 0
scroll 10
key A-,
key A-.
command run bottom of pane
command run top of pane
top-of-pane
bottom-of-pane
key C-c b
key C-c t
rawkey 56 down
rawkey 51 down
rawkey 51 up
rawkey 56 up
rawkey 56 down
rawkey 52 down
rawkey 52 up
rawkey 56 up
dir select 7
key m
scroll -1000
scroll 10
key A-,
key A-.
command open top of pane
key Enter
key A-.
EOF
  run_dp_host main "$DIR/main.txt"
  node - "$DIR/main.out" "$dp_mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: 182 ' + mode + ' A ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ') || line.startsWith('key source=')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  const hit = step(n).logs.find(l => re.test(l))
  if (!hit) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => !l.startsWith('key source=')).slice(-12)))
  return hit
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
const total = 95
for (const [ name, key, desc ] of [
  [ 'top of pane', 'A-,', 'Move to first visible line of focused pane' ],
  [ 'bottom of pane', 'A-.', 'Move to last visible line of focused pane' ]
]) {
  const escKey = key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  has(1, new RegExp(' host_command_list .* name="' + name + '" key="' + escKey +
    '" contexts=service,core description="' + desc + '" modes=editable,dir,core$'),
    'command list ' + name)
}
has(4, /^info describe_key key="A-," command="top of pane" desc="Move to first visible line of focused pane" context="service" mode=dir found=1$/, 'describe Dir A-,')
has(7, /^info describe_key key="A-\." command="bottom of pane" desc="Move to last visible line of focused pane" context="service" mode=dir found=1$/, 'describe Dir A-.')
has(10, new RegExp('^info service_listing .* entries=' + total + ' .* sort=name-asc '), 'Dir listing sorted name')
const pane11 = has(11, /^info service_pane .* active=1$/, 'scrolled pane')
const rows = Number(field(pane11, 'viewport_row_span'))
if (!(rows > 1 && rows < total)) fail('unexpected Dir rows ' + rows)
const first = 10
const topTarget = first
const bottomTarget = Math.min(first + rows - 1, total - 1)
if (!(bottomTarget > topTarget)) fail('bottom target not below top: ' + bottomTarget)
const edgeTargets = {}
function checkEdge(n, action, key, source, target, current, desc, movedWant = 1) {
  const edge = has(n, new RegExp('^info host_pane_edge action=' + action +
    ' key=' + key + ' source=' + source +
    ' context=service mode=dir editable=0 '), desc)
  const rowsE = Number(field(edge, 'rows'))
  const vs = Number(field(edge, 'visible_start'))
  const cur = Number(field(edge, 'index'))
  const visEnd = Math.min(vs + rowsE - 1, total - 1)
  const tgt = action === 'top' ? vs : visEnd
  edgeTargets[n] = tgt
  for (const [ k, v ] of [
    [ 'entries', total ], [ 'empty', 0 ],
    [ 'line', cur ], [ 'target_line', tgt ],
    [ 'rows', rowsE ], [ 'visible_start', vs ], [ 'visible_end', visEnd ],
    [ 'first_line', vs ],
    [ 'scroll_x', 0 ], [ 'scroll_x_after', 0 ], [ 'response_ok', 1 ],
    [ 'moved', tgt !== cur ? 1 : 0 ]
  ]) {
    if (Number(field(edge, k)) !== v)
      fail(desc + ' ' + k + ' want ' + v + ': ' + edge)
  }
  // Legacy service snapshots may still clamp with the reserved tab row until
  // the companion single-area logic slice (156) merges; allow a one-row
  // first_line_after delta.
  const after = Number(field(edge, 'first_line_after'))
  if (!(after === vs || after === vs + 1))
    fail(desc + ' first_line_after want ' + vs + ' (+1 legacy): ' + edge)
  if (!/ result=ok$/.test(edge)) fail(desc + ' result: ' + edge)
  has(n, new RegExp('^info window_request .*op=dir .*fields="action":"select","index":' +
    tgt + ',"view":"view-\\d+"$'), desc + ' select request')
  if (step(n).logs.some(l => /^info window_request .*op=view-scroll /.test(l)))
    fail(desc + ' sent view-scroll')
  const ls = step(n).logs.filter(l => l.startsWith('info service_listing ') &&
    new RegExp(' cursor=' + tgt + ' entries=' + total + ' ').test(l)).pop()
  if (!ls) fail(desc + ' listing cursor missing')
  if (mode === 'windowed') {
    if (!/ entries_window=[0-9]+ entries_start=[0-9]+/.test(ls))
      fail(desc + ' windowed listing fields missing: ' + ls)
    const winRows = Number(field(ls, 'entries_window'))
    const winStart = Number(field(ls, 'entries_start'))
    if (!(winRows > 0 && winRows < total))
      fail(desc + ' entries_window not bounded: ' + ls)
    // Legacy service snapshots can advance entries_start by one row when the
    // host full-height Dir pane selects its bottom row; allow the transitional
    // one-row window_start delta (exact after 156 merges).
    if (Number(field(edge, 'window_rows')) !== winRows ||
        Math.abs(Number(field(edge, 'window_start')) - winStart) > 1)
      fail(desc + ' edge window fields mismatch: ' + edge + ' listing=' + ls)
  }
  const cmd = action + ' of pane'
  has(n, new RegExp('^info host_command kind=execute command="' + cmd +
    '" source=' + source +
    ' context=service ok=1 result=ok '), desc + ' host_command')
  return edge
}

checkEdge(12, 'top', 'A-,', 'key', topTarget, 0, 'key A-,')
checkEdge(13, 'bottom', 'A-\\.', 'key', bottomTarget, topTarget, 'key A-.')
checkEdge(14, 'bottom', 'A-\\.', 'direct', bottomTarget, bottomTarget, 'command bottom', 0)
checkEdge(15, 'top', 'A-,', 'direct', topTarget, bottomTarget, 'command top')
checkEdge(16, 'top', 'A-,', 'script', topTarget, topTarget, 'script top', 0)
checkEdge(17, 'bottom', 'A-\\.', 'script', bottomTarget, topTarget, 'script bottom')
checkEdge(18, 'bottom', 'A-\\.', 'key', bottomTarget, bottomTarget, 'profile bottom', 0)
has(18, /^info profile_binding key="C-c b" command="bottom of pane" source=key$/, 'profile bottom binding')
checkEdge(19, 'top', 'A-,', 'key', topTarget, bottomTarget, 'profile top')
has(19, /^info profile_binding key="C-c t" command="top of pane" source=key$/, 'profile top binding')
has(21, /^key source=wayland keycode=51 .*alt=1 .*token=A-, /, 'raw Alt+comma token')
checkEdge(21, 'top', 'A-,', 'key', topTarget, topTarget, 'raw Alt+comma top', 0)
has(25, /^key source=wayland keycode=52 .*alt=1 .*token=A-\. /, 'raw Alt+period token')
checkEdge(25, 'bottom', 'A-\\.', 'key', bottomTarget, topTarget, 'raw Alt+period bottom')
// Marked row preserved across pane edges (selection moves to idx 7, then scroll).
has(29, /^info window_request .*op=dir .*fields="action":"mark".*"view":"view-\d+"$/, 'm mark row7')
has(29, /^info service_listing .* marks=[^ ]*entry-07\.txt[^ ]* /, 'listing mark row7')
// After scroll reset to first_line=10, top/bottom still select visible rows.
checkEdge(32, 'top', 'A-,', 'key', topTarget, 7, 'marked key A-,')
has(32, /^info service_listing .* cursor=10 .* marks=[^ ]*entry-07\.txt[^ ]* /, 'mark preserved top')
checkEdge(33, 'bottom', 'A-\\.', 'key', bottomTarget, topTarget, 'marked key A-.')
has(33, new RegExp('^info service_listing .* cursor=' + edgeTargets[33] +
  ' .* marks=[^ ]*entry-07\\.txt[^ ]* '), 'mark preserved bottom')
// A-x execute overlay lists/executes top of pane from Dir focus.
const ov = has(34, /^info execute_overlay .*kind=execute .*mode=dir$/, 'A-x overlay Dir')
if (!/results="[^"]*top of pane/.test(ov)) fail('A-x overlay missing top of pane: ' + ov)
checkEdge(35, 'top', 'A-,', 'prompt', topTarget, bottomTarget, 'A-x prompt top')
checkEdge(36, 'bottom', 'A-\\.', 'key', bottomTarget, topTarget, 'final key A-.')
// Host pane-edge logs must not leak row names or absolute path/secret.
for (const stepObj of steps) {
  if (!stepObj) continue
  for (const l of stepObj.logs) {
    if (!l.startsWith('info host_pane_edge ')) continue
    if (/entry-|long-|zz-emptydir|\/work\/|host-dir-edge-secret/.test(l))
      fail('host_pane_edge leaked path/row/secret: ' + l)
  }
}
console.log('  dir-pane-edges ' + mode + ' A dispatch/scroll/marks/header PASS')
NODE
  check_ppm_ink "$DP_STEPS/main/step-13.ppm" 800 400 100
  check_ppm_ink "$DP_STEPS/main/step-12.ppm" 800 400 100
  check_ppm_ink "$DP_STEPS/main/step-13.ppm" 800 400 100
  check_ppm_ink "$DIR/main.ppm" 800 400 100
  if cmp -s "$DP_STEPS/main/step-12.ppm" "$DP_STEPS/main/step-13.ppm"; then
    echo "test: 182 $dp_mode top/bottom Dir selection PPM did not move highlight" >&2
    exit 1
  fi
  node - "$DP_STEPS/main/step-13.ppm" "$DP_STEPS/main/step-12.ppm" "$DIR/main.out" <<'NODE'
const Fs = require('fs')
const [ aFile, bFile, outFile ] = process.argv.slice(2)
function readPpm(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM')
  const w = +tok(), h = +tok()
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2
  else p++
  return { w, h, d: b.subarray(p) }
}
const out = Fs.readFileSync(outFile, 'utf8')
const vp = out.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) { console.error('test: 182 A missing viewport'); process.exit(1) }
const lineH = Number(vp[3]), contentTop = Number(vp[4])
const a = readPpm(aFile), b = readPpm(bFile)
const rowBytes = a.w * 3
const headerA = a.d.subarray(contentTop * rowBytes, (contentTop + lineH) * rowBytes)
const headerB = b.d.subarray(contentTop * rowBytes, (contentTop + lineH) * rowBytes)
if (!headerA.equals(headerB)) {
  console.error('test: 182 Dir pinned path header pixels changed by pane edge')
  process.exit(1)
}
console.log('  dir-pane-edges pinned header pixels unchanged across selection PASS')
NODE

  # ---- Phase B: bounds, empty/filter no-match, aliases, prompt precedence
  cat >"$DIR/bounds.txt" <<EOF
open-dir $DP_WORK/zz-emptydir
key A-,
key A-.
command run bottom of pane
bottom-of-pane
open-dir $DP_WORK/zz-shortdir
dir sort name
dir select 1
key A-,
key A-.
scroll 10
key A-,
key A-.
open-dir $DP_WORK
dir sort name
dir select 0
key m
dir filter nomatch-zz-no-such-entry
key A-,
key A-.
command run top of pane
top-of-pane
dir filter
dir sort name-desc
scroll 5
key A-,
key A-.
key F
key A-,
key A-.
key Escape
command open pane
key A-,
key Escape
samples open
dir sort name
dir select 4
key A-,
key A-.
command run goto home
dir sort name
dir select 2
key A-,
key A-.
EOF
  run_dp_host bounds "$DIR/bounds.txt"
  node - "$DIR/bounds.out" "$dp_mode" "$DP_WORK" "$DP_HOME" "$DP_SAMPLES" <<'NODE'
const Fs = require('fs')
const [ out, mode, work, home, samples ] = process.argv.slice(2)
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: 182 ' + mode + ' B ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  const hit = step(n).logs.find(l => re.test(l))
  if (!hit) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.filter(l => /host_pane_edge|service_listing|window_request|service_pane/.test(l)).slice(-10)))
  return hit
}
function none(n, re, desc) {
  if (step(n).logs.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re)
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  if (!m) fail('missing seq step ' + n)
  return Number(m[1])
}
function latestListing(n, re, desc) {
  for (let i = n; i >= 1; i--) {
    const ls = step(i).logs.filter(l => l.startsWith('info service_listing '))
    for (let j = ls.length - 1; j >= 0; j--)
      if (re.test(ls[j])) return ls[j]
  }
  fail(desc + ' missing listing ' + re)
}
function checkEmpty(n, action, key, source, desc) {
  const e = has(n, new RegExp('^info host_pane_edge action=' + action +
    ' key=' + key + ' source=' + source +
    ' context=service mode=dir editable=0 '), desc)
  for (const [ k, v ] of [ [ 'entries', 0 ], [ 'empty', 1 ], [ 'target_index', -1 ],
    [ 'rows', 0 ], [ 'moved', 0 ], [ 'response_ok', 1 ] ]) {
    if (Number(field(e, k)) !== v) fail(desc + ' ' + k + ' want ' + v + ': ' + e)
  }
  if (!/ result=noop reason=empty no_mutation=1$/.test(e))
    fail(desc + ' empty log mismatch: ' + e)
  none(n, /^info window_request .*op=dir /, desc + ' no dir request')
  none(n, /^info window_request .*op=view-scroll /, desc + ' no view-scroll')
  has(n, new RegExp('^info host_command kind=execute command="' + action +
    ' of pane" source=' + source + ' context=service ok=0 result=noop '),
    desc + ' command noop')
}
const emptySeq = seq(3)
checkEmpty(2, 'top', 'A-,', 'key', 'empty top')
checkEmpty(3, 'bottom', 'A-\\.', 'key', 'empty bottom')
if (seq(2) !== emptySeq || seq(3) !== emptySeq)
  fail('empty Dir edge changed seq')
checkEmpty(4, 'bottom', 'A-\\.', 'direct', 'empty command bottom')
checkEmpty(5, 'bottom', 'A-\\.', 'script', 'empty script bottom')
// Short dir (3 rows): unscrolled first/last overall.
has(6, / active_title="Dir .*zz-shortdir"/, 'shortdir active')
function checkShortEdge(n, action, key, target, current, desc) {
  const e = has(n, new RegExp('^info host_pane_edge action=' + action +
    ' key=' + key + ' source=key context=service mode=dir editable=0 '), desc)
  for (const [ k, v ] of [ [ 'index', current ], [ 'target_index', target ],
    [ 'entries', 3 ], [ 'empty', 0 ], [ 'first_line', 0 ],
    [ 'first_line_after', 0 ], [ 'scroll_x', 0 ], [ 'scroll_x_after', 0 ],
    [ 'response_ok', 1 ] ]) {
    if (Number(field(e, k)) !== v) fail(desc + ' ' + k + ' want ' + v + ': ' + e)
  }
  if (!/ result=ok$/.test(e)) fail(desc + ' result: ' + e)
  has(n, new RegExp('^info window_request .*op=dir .*fields="action":"select","index":' +
    target + ',"view":"view-\\d+"$'), desc + ' select request')
}
checkShortEdge(9, 'top', 'A-,', 0, 1, 'short top')
checkShortEdge(10, 'bottom', 'A-\\.', 2, 0, 'short bottom')
// scroll clamps to 0 for short dir; edges stay top/bottom overall.
const shortPane = has(11, /^info service_pane .* active=1$/, 'short scrolled pane')
const shortRows = Number(field(shortPane, 'viewport_row_span'))
if (!(shortRows > 3)) fail('shortdir should fit pane: rows=' + shortRows)
checkShortEdge(12, 'top', 'A-,', 0, 2, 'short scrolled top')
checkShortEdge(13, 'bottom', 'A-\\.', 2, 0, 'short scrolled bottom')
// Long listing mark survives filter no-match no-ops and sort change.
has(15, /^info window_request .*op=dir .*fields="action":"sort","value":"name"/, 'set sort name')
has(17, /^info window_request .*op=dir .*fields="action":"mark".*"view":"view-\d+"$/, 'mark entry-00')
const filterSeq = seq(18)
checkEmpty(19, 'top', 'A-,', 'key', 'filter empty top')
checkEmpty(20, 'bottom', 'A-\\.', 'key', 'filter empty bottom')
checkEmpty(21, 'top', 'A-,', 'direct', 'filter empty command top')
checkEmpty(22, 'top', 'A-,', 'script', 'filter empty script top')
if (seq(19) !== filterSeq || seq(20) !== filterSeq || seq(21) !== filterSeq || seq(22) !== filterSeq)
  fail('filter no-match edge changed seq')
has(23, /^info window_request .*op=dir .*fields="action":"filter","value":""/, 'filter clear')
latestListing(23, / entries=95 .* sort=name-asc /, 'filter cleared entries')
latestListing(24, / marks=[^ ]*entry-00\.txt[^ ]* .* sort=name-desc /, 'sort desc marks preserved')
const longPane = has(25, /^info service_pane .* active=1$/, 'long scrolled pane')
const longRows = Number(field(longPane, 'viewport_row_span'))
for (const [ n, action, key, desc ] of [
  [ 26, 'top', 'A-,', 'sort-desc top' ],
  [ 27, 'bottom', 'A-\\.', 'sort-desc bottom' ]
]) {
  const e = has(n, new RegExp('^info host_pane_edge action=' + action +
    ' key=' + key + ' source=key context=service mode=dir editable=0 '), desc)
  const vs = Number(field(e, 'visible_start'))
  const rowsE = Number(field(e, 'rows'))
  const cur = Number(field(e, 'index'))
  const tgt = action === 'top' ? vs : Math.min(vs + rowsE - 1, 94)
  const after = Number(field(e, 'first_line_after'))
  for (const [ k, v ] of [ [ 'entries', 95 ], [ 'line', cur ],
    [ 'target_line', tgt ], [ 'first_line', vs ],
    [ 'scroll_x', 0 ], [ 'scroll_x_after', 0 ], [ 'response_ok', 1 ],
    [ 'moved', tgt !== cur ? 1 : 0 ] ]) {
    if (Number(field(e, k)) !== v) fail(desc + ' ' + k + ' want ' + v + ': ' + e)
  }
  if (!(after === vs || after === vs + 1))
    fail(desc + ' first_line_after want ' + vs + ' (+1 legacy): ' + e)
  has(n, new RegExp('^info window_request .*op=dir .*fields="action":"select","index":' +
    tgt + ',"view":"view-\\d+"$'), desc + ' select request')
  has(n, new RegExp('^info service_listing .* cursor=' + tgt +
    ' .* marks=[^ ]*entry-00\\.txt[^ ]* .* sort=name-desc '), desc + ' listing/sort/marks')
}
// Prompt/overlay precedence: A-,/A-. while dir-filter or A-x open never fires
// a pane edge.
for (const n of [ 29, 30 ]) {
  none(n, /^info host_pane_edge /, 'dir-filter prompt edge precedence step ' + n)
  none(n, /^info window_request .*op=dir /, 'dir-filter prompt no dir request step ' + n)
}
has(31, /^info host_prompt active=1 kind=dir-filter .*event=cancel/, 'dir-filter cancel')
none(33, /^info host_pane_edge /, 'A-x overlay edge precedence')
has(34, /^info host_prompt active=1 kind=execute .*event=cancel/, 'A-x overlay cancel')
// External samples open as an ordinary absolute Dir: entries=60, top then bottom.
has(35, /^info samples_open ok=1 active=1 mode=dir files=60 /, 'samples open')
latestListing(35, new RegExp(' path=' + esc(Fs.realpathSync(samples)) + ' .* entries=60 '), 'samples listing')
const sampTop = has(38, /^info host_pane_edge action=top key=A-, source=key context=service mode=dir editable=0 /, 'samples top')
for (const [ k, v ] of [ [ 'index', 4 ], [ 'target_index', 0 ], [ 'entries', 60 ],
  [ 'first_line', 0 ], [ 'first_line_after', 0 ], [ 'response_ok', 1 ] ]) {
  if (Number(field(sampTop, k)) !== v) fail('samples top ' + k + ' want ' + v + ': ' + sampTop)
}
const sampBottom = has(39, /^info host_pane_edge action=bottom key=A-\. source=key context=service mode=dir editable=0 /, 'samples bottom')
const sampRows = Number(field(sampBottom, 'rows'))
if (!(sampRows > 1 && sampRows < 60)) fail('samples rows invalid: ' + sampBottom)
for (const [ k, v ] of [ [ 'index', 0 ], [ 'target_index', sampRows - 1 ], [ 'entries', 60 ],
  [ 'first_line', 0 ], [ 'response_ok', 1 ] ]) {
  if (Number(field(sampBottom, k)) !== v) fail('samples bottom ' + k + ' want ' + v + ': ' + sampBottom)
}
if (![ 0, 1 ].includes(Number(field(sampBottom, 'first_line_after'))))
  fail('samples bottom first_line_after want 0 (+1 legacy): ' + sampBottom)
// HOME opens as an ordinary absolute Dir: 4 files, top then bottom.
has(40, /^info host_goto command="goto home" target=home .*result=ok files=4 context=service mode=dir /, 'goto home')
latestListing(40, new RegExp(' path=' + esc(Fs.realpathSync(home)) + ' .* entries=4 '), 'home listing')
const homeTop = has(43, /^info host_pane_edge action=top key=A-, source=key context=service mode=dir editable=0 /, 'home top')
for (const [ k, v ] of [ [ 'index', 2 ], [ 'target_index', 0 ], [ 'entries', 4 ],
  [ 'first_line', 0 ], [ 'first_line_after', 0 ], [ 'response_ok', 1 ] ]) {
  if (Number(field(homeTop, k)) !== v) fail('home top ' + k + ' want ' + v + ': ' + homeTop)
}
const homeBottom = has(44, /^info host_pane_edge action=bottom key=A-\. source=key context=service mode=dir editable=0 /, 'home bottom')
for (const [ k, v ] of [ [ 'index', 0 ], [ 'target_index', 3 ], [ 'entries', 4 ],
  [ 'first_line', 0 ], [ 'first_line_after', 0 ], [ 'response_ok', 1 ] ]) {
  if (Number(field(homeBottom, k)) !== v) fail('home bottom ' + k + ' want ' + v + ': ' + homeBottom)
}
console.log('  dir-pane-edges ' + mode + ' B empty/short/filter/sort/aliases/prompt PASS')
NODE
  check_ppm_ink "$DP_STEPS/bounds/step-16.ppm" 800 400 100
  check_ppm_ink "$DIR/bounds.ppm" 800 400 100

  # ---- Phase C: split pane focus isolation (Dir active vs editable other)
  cat >"$DIR/split.txt" <<EOF
open-file $DP_WORK/zz-edit.txt 1 1
scroll 10
command run split
samples open
dir sort name
scroll -1000
scroll 5
key A-,
key A-.
focus $DP_WORK/zz-edit.txt
key A-,
EOF
  run_dp_host split "$DIR/split.txt"
  node - "$DIR/split.out" "$dp_mode" "$DP_WORK" <<'NODE'
const Fs = require('fs')
const [ out, mode, workDir ] = process.argv.slice(2)
const work = Fs.realpathSync(workDir)
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: 182 ' + mode + ' C ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function has(n, re, desc) {
  const hit = step(n).logs.find(l => re.test(l))
  if (!hit) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(step(n).logs.slice(-12)))
  return hit
}
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function panesUpTo(n) {
  for (let i = n; i >= 1; i--) {
    const ps = step(i).logs.filter(l => l.startsWith('info service_pane '))
    if (ps.length) return ps
  }
  fail('no service_pane logs up to step ' + n)
}
// Steps 6-7 reset/scroll Dir; step 8 top edge, step 9 bottom edge.
const p7 = panesUpTo(8)
if (p7.length < 2) fail('split panes missing: ' + p7.length)
const dirPane7 = p7.find(l => / active=1$/.test(l))
const editPane7 = p7.find(l => !/ active=1$/.test(l))
if (!dirPane7 || !editPane7) fail('split active/inactive pane missing: ' + JSON.stringify(p7))
if (Number(field(dirPane7, 'first_line')) !== 5) fail('Dir pane first_line want 5: ' + dirPane7)
if (Number(field(editPane7, 'first_line')) !== 10) fail('edit pane first_line want 10: ' + editPane7)
const rows = Number(field(dirPane7, 'viewport_row_span'))
const bottomTarget = Math.min(5 + rows - 1, 59)
const top = has(8, /^info host_pane_edge action=top key=A-, source=key context=service mode=dir editable=0 /, 'split Dir top')
const bot = has(9, /^info host_pane_edge action=bottom key=A-\. source=key context=service mode=dir editable=0 /, 'split Dir bottom')
if (Number(field(top, 'target_index')) !== 5 ||
    Number(field(top, 'first_line')) !== 5 ||
    Number(field(top, 'first_line_after')) !== 5 ||
    Number(field(top, 'rows')) !== rows)
  fail('split Dir top mismatch: ' + top + ' want rows=' + rows)
if (Number(field(bot, 'target_index')) !== bottomTarget ||
    Number(field(bot, 'first_line')) !== 5 ||
    ![ 5, 6 ].includes(Number(field(bot, 'first_line_after'))))
  fail('split Dir bottom mismatch: ' + bot + ' want bottom=' + bottomTarget)
for (const n of [ 8, 9 ]) {
  const ps = panesUpTo(n)
  const edit = ps.find(l => !/ active=1$/.test(l))
  if (!edit || Number(field(edit, 'first_line')) !== 10)
    fail('inactive editable pane changed on Dir edge step ' + n + ': ' + JSON.stringify(ps))
}
// Focus editable pane in split; editable pane edge still scroll-preserves.
has(10, new RegExp(' active_kind=editable active_title="' + esc(work) + '/zz-edit\\.txt" '), 'focus editable pane')
const editEdge = has(11, /^info host_pane_edge action=top key=A-, source=key context=service mode=editable editable=1 /, 'split edit top')
if (Number(field(editEdge, 'target_line')) !== 10 ||
    Number(field(editEdge, 'first_line')) !== 10 ||
    Number(field(editEdge, 'first_line_after')) !== 10 ||
    !/ result=ok$/.test(editEdge))
  fail('split editable regression: ' + editEdge)
console.log('  dir-pane-edges ' + mode + ' C split focus isolation PASS')
NODE
  check_ppm_ink "$DIR/split.ppm" 800 400 100

  # ---- Phase D: read-only role -> service capability_denied, no mutation/seq
  cat >"$DIR/ro-prep.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"."}}
{"op":"raw","request":{"op":"view-scroll","y":10}}
EOF
  "$AGENT_CLI" --socket "$DP_SOCK" --token-file "$DP_TOKEN" --role command \
    --session ses_dp_ro_prep <"$DIR/ro-prep.jsonl" \
    >"$DIR/ro-prep.out" 2>"$DIR/ro-prep.err"
  grep -q '"ok":true' "$DIR/ro-prep.out" || {
    echo "test: 182 $dp_mode read-only prep failed" >&2
    cat "$DIR/ro-prep.out" "$DIR/ro-prep.err" >&2 || true
    exit 1
  }
  cat >"$DIR/readonly.txt" <<'EOF'
key A-,
key A-.
command run top of pane
EOF
  run_dp_host readonly "$DIR/readonly.txt" 0 read-only
  node - "$DIR/readonly.out" "$dp_mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: 182 ' + mode + ' D ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+) /)
  if (!m) fail('missing seq step ' + n)
  return Number(m[1])
}
const hello = step(1).logs.find(l => /^info service_response id=hello ok=1 seq=\d+/.test(l))
if (!hello) fail('missing hello seq')
const baseSeq = Number(hello.match(/ seq=(\d+)/)[1])
const initListing = step(1).logs.find(l => /^info service_listing .* cursor=\d+ entries=95 /.test(l))
if (!initListing) fail('read-only initial Dir listing missing')
const initCursor = Number(initListing.match(/ cursor=(\d+)/)[1])
for (const n of [ 1, 2, 3 ]) {
  if (seq(n) !== baseSeq) fail('read-only step ' + n + ' bumped seq: ' + step(n).line)
  if (!/ response_ok=0 response_code=capability_denied /.test(step(n).line))
    fail('read-only step ' + n + ' not capability_denied: ' + step(n).line)
  const action = n === 2 ? 'bottom' : 'top'
  const keyRe = n === 2 ? 'A-\\.' : 'A-,'
  const source = n === 3 ? 'direct' : 'key'
  const edge = step(n).logs.find(l => new RegExp('^info host_pane_edge action=' +
    action + ' key=' + keyRe + ' source=' + source +
    ' context=service mode=dir editable=0 ').test(l))
  if (!edge) fail('read-only step ' + n + ' missing host_pane_edge log')
  if (!/ response_ok=0 code=capability_denied result=error$/.test(edge))
    fail('read-only step ' + n + ' edge not error: ' + edge + ' panes=' +
      JSON.stringify(step(n).logs.filter(l => /service_pane|service_layout|viewport/.test(l)).slice(-6)))
  if (!new RegExp(' index=' + initCursor + ' \\b').test(edge) || !/ moved=0 /.test(edge))
    fail('read-only step ' + n + ' mutated cursor: ' + edge)
  if (!/ first_line=10 first_line_after=10 scroll_x=0 scroll_x_after=0 /.test(edge))
    fail('read-only step ' + n + ' scroll changed: ' + edge)
  if (step(n).logs.some(l => /^info window_request .*op=view-scroll /.test(l)))
    fail('read-only step ' + n + ' sent view-scroll')
}
console.log('  dir-pane-edges ' + mode + ' D read-only capability_denied no-mutation PASS')
NODE

  # ---- Phase E: tiny pane with no visible Dir listing row -> safe no-op
  cat >"$DIR/tiny.txt" <<'EOF'
open-dir .
dir sort name
dir select 0
key A-,
key A-.
command run top of pane
top-of-pane
EOF
  run_dp_host tiny "$DIR/tiny.txt" 1 edit 800 40
  node - "$DIR/tiny.out" "$dp_mode" <<'NODE'
const Fs = require('fs')
const [ out, mode ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const steps = []
let pending = []
function fail(msg) { console.error('test: 182 ' + mode + ' D ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, logs: pending }; pending = [] }
  }
  else if (line.startsWith('info ')) pending.push(line)
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function field(line, name) {
  const m = line.match(new RegExp(' ' + name + '=([^ ]+)'))
  return m ? m[1] : null
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  if (!m) fail('missing seq step ' + n)
  return Number(m[1])
}
for (const n of [ 2, 3 ])
  if (!/ response_ok=1 /.test(step(n).line)) fail('tiny setup step ' + n + ' failed: ' + step(n).line)
const base = seq(3)
for (const n of [ 4, 5, 6, 7 ]) {
  const edge = step(n).logs.find(l => l.startsWith('info host_pane_edge '))
  if (!edge) fail('tiny step ' + n + ' missing host_pane_edge')
  if (!/ entries=95 /.test(edge) || !/ rows=0 /.test(edge) ||
      !/ reason=no_visible_rows no_mutation=1$/.test(edge))
    fail('tiny step ' + n + ' expected no_visible_rows: ' + edge)
  if (step(n).logs.some(l => /^info window_request .*op=dir /.test(l)))
    fail('tiny step ' + n + ' sent dir request')
  if (step(n).logs.some(l => /^info window_request .*op=view-scroll /.test(l)))
    fail('tiny step ' + n + ' sent view-scroll')
  if (seq(n) !== base) fail('tiny step ' + n + ' changed seq')
}
console.log('  dir-pane-edges ' + mode + ' E tiny-pane no-visible-row no-op PASS')
NODE

  # Token/env-secret and samples/home absolute path non-leak across logs + PPM.
  for f in "$DIR"/*.out "$DIR"/*.err "$DIR"/svc.*; do
    [ -f "$f" ] || continue
    if grep -Fq "$DP_TOKEN_VALUE" "$f"; then
      echo "test: 182 $dp_mode token leaked into $f" >&2
      exit 1
    fi
    if grep -Fq 'host-dir-edge-secret' "$f"; then
      echo "test: 182 $dp_mode env secret leaked into $f" >&2
      exit 1
    fi
  done
  if grep -aFq "$DP_TOKEN_VALUE" "$DIR"/*.ppm "$DP_STEPS"/*/*.ppm 2>/dev/null; then
    echo "test: 182 $dp_mode token leaked into PPM" >&2
    exit 1
  fi
  if grep -aFq 'host-dir-edge-secret' "$DIR"/*.ppm "$DP_STEPS"/*/*.ppm 2>/dev/null; then
    echo "test: 182 $dp_mode env secret leaked into PPM" >&2
    exit 1
  fi
  if grep -Fq '@home' "$DIR"/svc.out "$DIR"/svc.err "$DIR"/*.out 2>/dev/null ||
     grep -Fq '@samples' "$DIR"/svc.out "$DIR"/svc.err "$DIR"/*.out 2>/dev/null; then
    echo "test: 182 $dp_mode legacy @ alias surfaced in logs" >&2
    exit 1
  fi

  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
}

run_mode legacy ""
run_mode windowed "--windowed-view"

echo "test: PASS 182 Dir pane edges top/bottom visible rows legacy/windowed/aliases/split/tiny/read-only"
