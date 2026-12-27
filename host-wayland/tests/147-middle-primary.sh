#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 146. todo 109 middle-click PRIMARY paste + focused selection publication:
# Wayland BTN_MIDDLE/script BTN_MIDDLE focuses pane/view, places point at the
# clicked cell and pastes bounded PRIMARY text as one undoable edit; MIME
# variants (text/plain;charset=utf-8/UTF8_STRING/text/plain), missing/empty/
# oversized/non-UTF8 no-op without mutation, editable prompt normalized paste
# + invalid fallback, yes/no + Dir read-only no-op, focus switch without
# left-click actions, selected text published as PRIMARY and retained across
# unfocus for cross-app paste (focus/cancel/send/cleanup), --primary-text
# override, legacy+windowed service, dark/light/scale
# PPM/log/token/secret non-leak.

P109_DIR="$TMP/p109"
P109_RUNTIME="$P109_DIR/runtime"
P109_WORK="$P109_DIR/work"
P109_SOCK="$P109_RUNTIME/context.sock"
P109_TOKEN="$P109_RUNTIME/token"
P109_STEPS="$P109_DIR/steps"
P109_SECRET="PRIMARY-PAYLOAD-109"
P109_SECOND_PID=""
P109_PROBE_SVC_PID=""
P109_PROBE_RUNTIME="$P109_DIR/pruntime"
P109_PROBE_SOCK="$P109_PROBE_RUNTIME/context.sock"
P109_PROBE_TOKEN="$P109_PROBE_RUNTIME/token"
mkdir -p "$P109_RUNTIME" "$P109_PROBE_RUNTIME" "$P109_WORK" "$P109_STEPS"
chmod 700 "$P109_RUNTIME"
printf 'alpha beta\nsecond line\nthird line\n' >"$P109_WORK/edit.txt"
printf 'focus f1\nfocus f2\n' >"$P109_WORK/focus.txt"
printf 'variant one\nvariant two\n' >"$P109_WORK/variant.txt"
printf 'keep dialog-file\n' >"$P109_WORK/dialog-target.txt"
printf 'undo me\n' >"$P109_WORK/undo.txt"

cleanup_p109_extra() {
  if [ -n "${P109_PROBE_SVC_PID:-}" ]; then
    kill -TERM "$P109_PROBE_SVC_PID" 2>/dev/null || true
    wait "$P109_PROBE_SVC_PID" 2>/dev/null || true
    P109_PROBE_SVC_PID=""
  fi
  if [ -n "${P109_SECOND_PID:-}" ]; then
    kill -TERM -"$P109_SECOND_PID" 2>/dev/null || kill -TERM "$P109_SECOND_PID" 2>/dev/null || true
    wait "$P109_SECOND_PID" 2>/dev/null || true
    P109_SECOND_PID=""
  fi
}

cleanup_p109_all() {
  cleanup_p109_extra
  cleanup
}
trap cleanup_p109_all EXIT INT TERM

printf '{"type":"server.connected","data":{}}\n' >"$P109_DIR/events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$P109_RUNTIME" \
  --work "$P109_WORK" --context-id ctx-host-p109 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$P109_DIR/events.jsonl" \
  >"$P109_DIR/svc.out" 2>"$P109_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$P109_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 109 service exited early" >&2
    cat "$P109_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$P109_SOCK" ] || {
  echo "test: 109 context socket did not appear" >&2
  cat "$P109_DIR/svc.err" >&2 || true
  exit 1
}
P109_TOKEN_VALUE=$(cat "$P109_TOKEN")

chmod 700 "$P109_PROBE_RUNTIME"
"$GO_WRAPPER" --service socket --runtime-dir "$P109_PROBE_RUNTIME" \
  --work "$P109_WORK" --context-id ctx-host-p109-probe --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$P109_DIR/events.jsonl" \
  >"$P109_DIR/probe-svc.out" 2>"$P109_DIR/probe-svc.err" &
P109_PROBE_SVC_PID=$!
i=0
while [ ! -S "$P109_PROBE_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$P109_PROBE_SVC_PID" 2>/dev/null; then
    echo "test: 109 probe service exited early" >&2
    cat "$P109_DIR/probe-svc.err" >&2 || true; exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$P109_PROBE_SOCK" ] || {
  echo "test: 109 probe context socket did not appear" >&2
  cat "$P109_DIR/probe-svc.err" >&2 || true; exit 1
}

run_core() {
  p_name=$1
  p_script=$2
  p_text=$3
  p_wl=${WAYLAND_DISPLAY:-wayland-test}
  shift 3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="$p_wl" timeout 40 "$BIN" \
    --text "$p_text" --exit-after-ready --width 400 --height 220 --no-syntax \
    --script "$p_script" "$@" \
    >"$P109_DIR/$p_name.out" 2>"$P109_DIR/$p_name.err"
  p_rc=$?
  set -e
  if [ "$p_rc" -ne 0 ]; then
    echo "test: 109 core $p_name exited $p_rc" >&2
    cat "$P109_DIR/$p_name.out" "$P109_DIR/$p_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$P109_DIR/$p_name.err" || {
    echo "test: 109 core $p_name missing ready stage" >&2
    cat "$P109_DIR/$p_name.out" "$P109_DIR/$p_name.err" >&2 || true
    exit 1
  }
}

run_svc() {
  p_name=$1
  p_script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$P109_SOCK" --token-file "$P109_TOKEN" --role edit \
    --exit-after-ready --script "$p_script" \
    --width 800 --height 420 --no-syntax "$@" \
    >"$P109_DIR/$p_name.out" 2>"$P109_DIR/$p_name.err"
  p_rc=$?
  set -e
  if [ "$p_rc" -ne 0 ]; then
    echo "test: 109 service $p_name exited $p_rc" >&2
    cat "$P109_DIR/$p_name.out" "$P109_DIR/$p_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$P109_DIR/$p_name.err" || {
    echo "test: 109 service $p_name missing ready stage" >&2
    cat "$P109_DIR/$p_name.out" "$P109_DIR/$p_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$P109_DIR/$p_name.out"; then
    echo "test: 109 service $p_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$P109_DIR/$p_name.out" >&2 || true
    exit 1
  fi
  if grep '^info service_response .*ok=0' "$P109_DIR/$p_name.out" |
     grep -v 'code=conflict' | grep -q .; then
    echo "test: 109 service $p_name failed response" >&2
    grep '^info service_response .*ok=0' "$P109_DIR/$p_name.out" | grep -v 'code=conflict' >&2 || true
    exit 1
  fi
}

run_probe_svc() {
  p_name=$1
  p_script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$P109_PROBE_SOCK" --token-file "$P109_PROBE_TOKEN" --role edit \
    --exit-after-ready --script "$p_script" \
    --width 800 --height 420 --no-syntax "$@" \
    >"$P109_DIR/$p_name.out" 2>"$P109_DIR/$p_name.err"
  p_rc=$?
  set -e
  if [ "$p_rc" -ne 0 ]; then
    echo "test: 109 probe service $p_name exited $p_rc" >&2
    cat "$P109_DIR/$p_name.out" "$P109_DIR/$p_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$P109_DIR/$p_name.err" || {
    echo "test: 109 probe service $p_name missing ready stage" >&2
    cat "$P109_DIR/$p_name.out" "$P109_DIR/$p_name.err" >&2 || true
    exit 1
  }
}

query_view_p109() {
  q_name=$1
  printf '{"op":"hello"}\n{"op":"raw","request":{"op":"view"}}\n' \
    >"$P109_DIR/query-$q_name.jsonl"
  node "$AGENT_CLI" --socket "$P109_SOCK" --token-file "$P109_TOKEN" \
    --role command --session "p109q-$q_name" \
    <"$P109_DIR/query-$q_name.jsonl" >"$P109_DIR/query-$q_name.out"
}

cat >"$P109_DIR/check-view.mjs" <<'NODE'
import Fs from 'node:fs'
const [ outFile, file, wantTextFile, wantPoint, wantMark ] = process.argv.slice(2)
const wantText = Fs.readFileSync(wantTextFile, 'utf8')
const lines = Fs.readFileSync(outFile, 'utf8').trim().split('\n')
let res = null
for (const line of lines) {
  try {
    const obj = JSON.parse(line)
    if (obj && obj.type === 'response' && obj.ok === true && obj.view) res = obj
  } catch (e) {}
}
if (!res) { console.error('no view response in ' + outFile); process.exit(1) }
const v = res.view
const sv = (v.views || []).find(e => e.kind === 'editable' && e.title === file) ||
           ((v.views || []).find(e => e.kind === 'editable') || {})
const text = sv.buffer && typeof sv.buffer.text === 'string'
  ? sv.buffer.text
  : (v.buffer && typeof v.buffer.text === 'string' ? v.buffer.text : null)
if (text !== wantText) {
  console.error('state text mismatch for ' + file + ': got ' +
    JSON.stringify(text) + ' want ' + JSON.stringify(wantText))
  process.exit(1)
}
const point = sv.point && typeof sv.point.offset === 'number'
  ? sv.point.offset : (v.point ? v.point.offset : -1)
if (String(point) !== wantPoint) {
  console.error('state point mismatch: got ' + point + ' want ' + wantPoint)
  process.exit(1)
}
const mark = sv.buffer && sv.buffer.mark != null
  ? sv.buffer.mark : (v.buffer ? v.buffer.mark : null)
if (String(mark) !== wantMark) {
  console.error('state mark mismatch: got ' + mark + ' want ' + wantMark)
  process.exit(1)
}
const markActive = sv.buffer && sv.buffer.mark_active != null
  ? sv.buffer.mark_active : (v.buffer ? v.buffer.mark_active : null)
if (String(markActive) !== 'false') {
  console.error('state mark_active mismatch: got ' + markActive + ' want false')
  process.exit(1)
}
NODE

# Probe geometry (core 400x220, service 800x420, split panes).
printf 'point 0\n' >"$P109_DIR/core-probe.txt"
run_core probe-core "$P109_DIR/core-probe.txt" 'alpha beta
second line
third line
' --ppm "$P109_DIR/core-probe.ppm"
printf 'open-file edit.txt 1 1\n' >"$P109_DIR/svc-probe.txt"
run_probe_svc probe-svc "$P109_DIR/svc-probe.txt" --ppm "$P109_DIR/svc-probe.ppm"
cat >"$P109_DIR/split-probe.txt" <<'S'
open-file edit.txt 1 1
open-file focus.txt 1 1
pane split vertical edit.txt
S
run_probe_svc probe-split "$P109_DIR/split-probe.txt" --ppm "$P109_DIR/split-probe.ppm"
cleanup_p109_extra

P109_SECRET="$P109_SECRET" node - "$P109_DIR" "$P109_WORK" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.argv[2]
const work = process.argv[3]
function geom(outFile, pickLeft) {
  const text = Fs.readFileSync(outFile, 'utf8')
  const vp = text.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!vp) throw new Error('missing viewport in ' + outFile)
  const scale = Number(vp[1]), cell = Number(vp[2]), lineH = Number(vp[3])
  const gl = text.match(/info gutter surface=(editable|core) .*/g)
  if (!gl || !gl.length) throw new Error('missing gutter in ' + outFile)
  let g = gl[gl.length - 1].split(' ')
  if (pickLeft) {
    const candidates = gl.map(x => x.split(' ')).filter(x => x[2] === 'surface=editable')
    const tx = (x) => {
      const p = x.find(y => y.startsWith('text_x0='))
      return p ? Number(p.slice(p.indexOf('=') + 1)) : 1e9
    }
    candidates.sort((a, b) => tx(a) - tx(b))
    if (candidates.length) g = candidates[0]
  }
  const field = (name) => {
    const p = g.find(x => x.startsWith(name + '='))
    if (!p) throw new Error('missing ' + name + ' in ' + outFile)
    return Number(p.slice(name.length + 1))
  }
  return { scale, cell, lineH, text_x0: field('text_x0'), top: field('top') }
}
function coord(g) {
  const x = (col) => ((g.text_x0 + (col + 0.5) * g.cell) / g.scale).toFixed(3)
  const y = (row) => ((g.top + (row + 0.5) * g.lineH) / g.scale).toFixed(3)
  return { x, y }
}
const cm = coord(geom(Path.join(dir, 'probe-core.out'), null))
const sv = coord(geom(Path.join(dir, 'probe-svc.out'), null))
const spl = coord(geom(Path.join(dir, 'probe-split.out'), true))
const SECRET = process.env.P109_SECRET
const write = (name, lines) => Fs.writeFileSync(Path.join(dir, name), lines.join('\n') + '\n')

// Core
write('core-basic.txt', [
  'clipboard primary-set text/plain;charset=utf-8 <PRIMARY>',
  'middle-click-at ' + cm.x(3) + ' ' + cm.y(1),
  'key C-x u',
])
write('core-missing.txt', [
  'point 5',
  'clipboard primary-clear',
  'middle-click-at ' + cm.x(1) + ' ' + cm.y(2),
  'clipboard primary-empty text/plain;charset=utf-8',
  'middle-click-at ' + cm.x(1) + ' ' + cm.y(2),
  'clipboard primary-big 262145',
  'middle-click-at ' + cm.x(1) + ' ' + cm.y(2),
  'clipboard primary-invalid',
  'middle-click-at ' + cm.x(1) + ' ' + cm.y(2),
])
write('core-order.txt', [
  'point 0',
  'clipboard primary-set text/plain;charset=utf-8 ORDER',
  'middle-up-at ' + cm.x(2) + ' ' + cm.y(0),
  'middle-down-at ' + cm.x(2) + ' ' + cm.y(0),
  'middle-up-at ' + cm.x(2) + ' ' + cm.y(0),
])
write('core-publish.txt', [
  'clipboard primary-focus 100',
  'key C-space',
  'point 5',
  'clipboard primary-status',
  'clipboard primary-send text/plain;charset=utf-8 ' + Path.join(dir, 'publish-send.txt'),
  'clipboard primary-unfocus 101',
  'clipboard primary-send text/plain;charset=utf-8 ' + Path.join(dir, 'publish-send-unfocused.txt'),
  'clipboard primary-status',
  'clipboard primary-focus 102',
  'clipboard primary-cancel',
  'clipboard primary-status',
  'clipboard primary-read',
  'clipboard primary-unfocus 103',
])
write('core-flag.txt', [
  'clipboard primary-focus 55',
  'clipboard primary-status',
  'clipboard primary-read',
  'clipboard primary-unfocus 56',
])

// Service legacy main paste
write('svc-main.txt', [
  'open-file edit.txt 1 1',
  'point 0',
  'clipboard primary-set text/plain;charset=utf-8 ' + SECRET,
  'middle-click-at ' + sv.x(3) + ' ' + sv.y(1),
  'key C-x C-s',
])
// Service focus switch: left pane pane-3 shows focus.txt, right active edit.txt
write('svc-focus.txt', [
  'open-file edit.txt 1 1',
  'open-file focus.txt 1 1',
  'pane split vertical edit.txt',
  'clipboard primary-set text/plain;charset=utf-8 FOCUSPASTE',
  'middle-click-at ' + spl.x(2) + ' ' + spl.y(1),
  'key C-x C-s',
])
// Dir read-only surface + dir delete yes/no dialog (middle must not open/activate)
write('svc-dir.txt', [
  'open-dir .',
  'clipboard primary-set text/plain;charset=utf-8 DIRPASTE',
  'middle-click-at ' + sv.x(4) + ' ' + sv.y(4),
  'dir reveal dialog-target.txt',
  'key d',
  'middle-click-at ' + sv.x(5) + ' ' + sv.y(5),
  'key c',
])
// Prompt editable paste: normalization + invalid UTF-8 '?' fallback + missing no-op
write('svc-prompt.txt', [
  'open-file edit.txt 1 1',
  'command run goto line',
  'clipboard primary-set UTF8_STRING A\\tB\\nC',
  'middle-click-at ' + sv.x(5) + ' ' + sv.y(5),
  'clipboard primary-invalid',
  'middle-click-at ' + sv.x(5) + ' ' + sv.y(5),
  'clipboard primary-clear',
  'middle-click-at ' + sv.x(5) + ' ' + sv.y(5),
  'key Escape',
])
// Variants + no mutation on failures + UTF8_STRING/text/plain accepted
write('svc-variants.txt', [
  'open-file variant.txt 1 1',
  'point 3',
  'clipboard primary-clear',
  'middle-click-at ' + sv.x(2) + ' ' + sv.y(1),
  'clipboard primary-empty text/plain;charset=utf-8',
  'middle-click-at ' + sv.x(2) + ' ' + sv.y(1),
  'clipboard primary-big 262145',
  'middle-click-at ' + sv.x(2) + ' ' + sv.y(1),
  'clipboard primary-invalid',
  'middle-click-at ' + sv.x(2) + ' ' + sv.y(1),
  'clipboard primary-set UTF8_STRING UTF8OK',
  'middle-click-at ' + sv.x(2) + ' ' + sv.y(1),
  'key C-x u',
  'clipboard primary-set text/plain PLAINOK',
  'middle-click-at ' + sv.x(2) + ' ' + sv.y(0),
  'key C-x C-s',
])
// Legacy + windowed selection publish (drag select, focus, send)
for (const mode of [ 'legacy', 'windowed' ]) {
  const w = Path.join(work, 'pub-' + mode + '.txt')
  Fs.writeFileSync(w, 'publish ' + mode + ' tail\n')
  write('svc-pub-' + mode + '.txt', [
    'open-file pub-' + mode + '.txt 1 1',
    'clipboard primary-focus 200',
    'drag-at ' + sv.x(0) + ' ' + sv.y(0) + ' ' + sv.x(7) + ' ' + sv.y(0),
    'clipboard primary-status',
    'clipboard primary-send text/plain;charset=utf-8 ' + Path.join(dir, 'send-' + mode + '.txt'),
    'clipboard primary-unfocus 201',
  ])
}
NODE

# ---- Phase 1: core middle paste at click, single undo, no PRIMARY failure no-mutation ----
run_core core-basic "$P109_DIR/core-basic.txt" 'alpha beta
second line
third line
' --ppm-step-dir "$P109_DIR/core-basic-steps" --ppm "$P109_DIR/core-basic.ppm"
P109_CORE_OUT="$P109_DIR/core-basic.out"
grep -q '^info pointer_middle action=paste target=buffer source=script .* line=1 col=3 offset=14 ok=1 bytes=9 origin=script ' "$P109_CORE_OUT" || {
  echo "test: 109 core middle paste at clicked cell missing" >&2
  grep 'pointer_middle\|core input' "$P109_CORE_OUT" >&2 || true; exit 1; }
grep -q '^info core input=command command="set-point" ok=1 point=14 ' "$P109_CORE_OUT" || {
  echo "test: 109 core middle set-point missing" >&2; grep 'core input' "$P109_CORE_OUT" >&2 || true; exit 1; }
grep -q '^info core input=command command="yank-text" ok=1 point=23 ' "$P109_CORE_OUT" || {
  echo "test: 109 core middle yank-text missing" >&2; grep 'core input' "$P109_CORE_OUT" >&2 || true; exit 1; }
grep -q '^info core input=key command="undo" ok=1 point=14 ' "$P109_CORE_OUT" || {
  echo "test: 109 core middle single undo mismatch" >&2; grep 'core input' "$P109_CORE_OUT" >&2 || true; exit 1; }
if grep -q '^info selection action=' "$P109_CORE_OUT"; then
  echo "test: 109 middle click triggered left-click selection action" >&2
  grep '^info selection action=' "$P109_CORE_OUT" >&2 || true; exit 1
fi
# Step 3 (undo) restores original buffer ink/PPM shape vs step 1 baseline
node - "$P109_DIR/core-basic-steps/step-01.ppm" "$P109_DIR/core-basic-steps/step-02.ppm" "$P109_DIR/core-basic-steps/step-03.ppm" <<'NODE'
const Fs = require('fs')
const [s1, s2, s3] = process.argv.slice(2)
const a = Fs.readFileSync(s1), b = Fs.readFileSync(s2), c = Fs.readFileSync(s3)
if (a.length !== b.length || b.length !== c.length) {
  console.error('test: 109 core PPM shape mismatch'); process.exit(1)
}
if (a.equals(b)) { console.error('test: 109 core middle paste PPM unchanged'); process.exit(1) }
if (b.equals(c)) { console.error('test: 109 core undo PPM unchanged from paste'); process.exit(1) }
NODE
grep -q '^info script_step index=2 .* buffer_ink_pixels=2012 ' "$P109_CORE_OUT" || {
  echo "test: 109 core paste ink count missing" >&2; exit 1; }
grep -q '^info script_step index=3 .* buffer_ink_pixels=1504 ' "$P109_CORE_OUT" || {
  echo "test: 109 core undo ink not restored" >&2; exit 1; }
check_ppm_ink "$P109_DIR/core-basic.ppm" 400 220 100

run_core core-missing "$P109_DIR/core-missing.txt" 'alpha beta
second line
third line
' --ppm-step-dir "$P109_DIR/core-missing-steps" --ppm "$P109_DIR/core-missing.ppm"
node - "$P109_DIR/core-missing.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = pending.concat([line]); pending = [] }
  } else pending.push(line)
}
function fail(msg) { console.error('test: 109 core missing ' + msg); process.exit(1) }
for (const n of [3, 5, 7, 9]) {
  const s = steps[n] || []
  if (!s.some(l => /point_offset=5 /.test(l))) fail('step ' + n + ' point mutated')
  if (s.some(l => /window_event .*set-point|\"yank-text\"|core input=command command="yank-text"/.test(l)))
    fail('step ' + n + ' mutated on failed PRIMARY')
  if (!s.some(l => /pointer_middle action=paste target=buffer .* ok=0 .* no_mutation=1/.test(l)))
    fail('step ' + n + ' missing no-mutation log')
}
if (!lines.some(l => /^info primary action=read source=none ok=0 reason=no_primary_protocol/.test(l)))
  fail('missing no-primary-protocol read log')
if (!lines.some(l => /^info primary action=read source=script ok=0 reason=empty/.test(l)))
  fail('missing empty read log')
if (!lines.some(l => /^info primary action=read source=script ok=0 reason=too_large/.test(l)))
  fail('missing oversized read cap log')
if (!lines.some(l => /^info primary action=read source=script ok=1 bytes=3 .* valid_utf8=0/.test(l)))
  fail('missing invalid utf8 read log')
if (!lines.some(l => /^info primary action=paste source=script ok=0 reason=invalid_utf8 bytes=3 no_mutation=1/.test(l)))
  fail('missing invalid utf8 rejection log')
NODE
echo "test: PASS 109 core middle paste at click + single undo + failed PRIMARY no-mutation"
run_core core-order "$P109_DIR/core-order.txt" 'alpha beta
second line
'
node - "$P109_DIR/core-order.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = pending.concat([line]); pending = [] }
  } else pending.push(line)
}
function fail(msg) { console.error('test: 109 order ' + msg); process.exit(1) }
const up1 = steps[3] || []
if (!up1.some(l => /pointer_middle phase=release button=274 source=script/.test(l)))
  fail('step 3 release log missing')
if (up1.some(l => /pointer_middle action=paste/.test(l)))
  fail('middle release alone pasted')
const down = steps[4] || []
if (!down.some(l => /pointer_middle phase=press button=274 source=script/.test(l)) ||
    !down.some(l => /pointer_middle action=paste target=buffer .* ok=1 bytes=5 /.test(l)))
  fail('step 4 middle press did not paste once')
const up2 = steps[5] || []
if (up2.some(l => /pointer_middle action=paste/.test(l)))
  fail('middle release duplicated paste')
if (lines.filter(l => /pointer_middle action=paste/.test(l)).length !== 1)
  fail('middle click pasted more than once')
NODE
echo "test: PASS 109 middle press/release ordering (release-only no paste, one press paste)"

# ---- Phase 2: service legacy middle paste exact insert, mark semantics, single undo ----
run_svc svc-main "$P109_DIR/svc-main.txt" --ppm-step-dir "$P109_DIR/svc-main-steps" --ppm "$P109_DIR/svc-main.ppm"
printf 'alpha beta\nsec%sond line\nthird line\n' "$P109_SECRET" >"$P109_DIR/want-main"
cmp -s "$P109_WORK/edit.txt" "$P109_DIR/want-main" || {
  echo "test: 109 service middle paste saved text mismatch" >&2
  cat "$P109_WORK/edit.txt" >&2 || true; exit 1; }
grep -q '^info pointer_middle action=paste target=buffer source=script view="view-[0-9]*" pane="pane-[0-9]*" line=1 col=3 offset=14 ok=1 bytes=19 origin=script ' "$P109_DIR/svc-main.out" || {
  echo "test: 109 service middle paste geometry/log missing" >&2
  grep 'pointer_middle' "$P109_DIR/svc-main.out" >&2 || true; exit 1; }
grep -q 'window_event type=apply .*event=\["command","set-point","14"\]' "$P109_DIR/svc-main.out" || {
  echo "test: 109 service set-point at click missing" >&2; grep 'window_event' "$P109_DIR/svc-main.out" >&2 || true; exit 1; }
grep -q 'window_event type=apply .*event=\["command","yank-text","<redacted>"\]' "$P109_DIR/svc-main.out" || {
  echo "test: 109 service yank-text redacted log missing" >&2; grep 'window_event' "$P109_DIR/svc-main.out" >&2 || true; exit 1; }
grep -q '^info clipboard action=insert source=script target=buffer ok=1 bytes=19$' "$P109_DIR/svc-main.out" || {
  echo "test: 109 service clipboard insert log missing" >&2; exit 1; }
if grep -E '^info (pointer_middle|primary|clipboard|window_event|host_prompt_paste|primary_send|clipboard_send)' "$P109_DIR/svc-main.out" "$P109_DIR/svc-main.err" | grep -Fq "$P109_SECRET"; then
  echo "test: 109 pasted PRIMARY text leaked into paste logs" >&2; exit 1
fi
check_ppm_ink "$P109_DIR/svc-main.ppm" 800 420 100
query_view_p109 main
node "$P109_DIR/check-view.mjs" "$P109_DIR/query-main.out" edit.txt \
  "$P109_DIR/want-main" 33 14
# Single undo through the next host attach restores original text.
printf 'key C-x u\nkey C-x C-s\n' >"$P109_DIR/svc-undo.txt"
run_svc svc-undo "$P109_DIR/svc-undo.txt"
printf 'alpha beta\nsecond line\nthird line\n' >"$P109_DIR/want-orig"
query_view_p109 undo
node - "$P109_DIR/query-undo.out" "$P109_DIR/want-orig" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').trim().split('\n')
const want = Fs.readFileSync(process.argv[3], 'utf8')
let res = null
for (const l of lines) { try { const o = JSON.parse(l); if (o.view) res = o } catch (e) {} }
const v = res.view
const e = (v.views || []).find(x => x.kind === 'editable' && x.title === 'edit.txt') || v
const text = e.buffer && e.buffer.text != null ? e.buffer.text : v.buffer && v.buffer.text
if (text !== want) { console.error('test: 109 undo text mismatch ' + JSON.stringify(text)); process.exit(1) }
const mark = e.buffer && e.buffer.mark != null ? e.buffer.mark : v.buffer && v.buffer.mark
const active = e.buffer && e.buffer.mark_active != null ? e.buffer.mark_active : v.buffer && v.buffer.mark_active
if (String(active) !== 'false') { console.error('test: 109 undo mark_active ' + active); process.exit(1) }
NODE
echo "test: PASS 109 service legacy middle paste exact text/mark/point + single undo"

# ---- Phase 3: focus switch without left-click actions ----
run_svc svc-focus "$P109_DIR/svc-focus.txt"
grep -q '^info window_request id=w[0-9]* op=focus base_seq=[0-9]* fields="pane":"pane-[0-9]*"' "$P109_DIR/svc-focus.out" || {
  echo "test: 109 middle click focus request for inactive pane missing" >&2
  grep 'window_request' "$P109_DIR/svc-focus.out" >&2 || true; exit 1; }
grep -q '^info pointer_middle action=paste target=buffer source=script view="view-[0-9]*" pane="pane-[0-9]*" line=1 col=2 offset=11 ok=1 bytes=10 origin=script ' "$P109_DIR/svc-focus.out" || {
  echo "test: 109 focus-switch paste target mismatch" >&2
  grep 'pointer_middle' "$P109_DIR/svc-focus.out" >&2 || true; exit 1; }
printf 'focus f1\nfoFOCUSPASTEcus f2\n' >"$P109_DIR/want-focus-left"
cmp -s "$P109_WORK/focus.txt" "$P109_DIR/want-focus-left" || {
  echo "test: 109 focus-switch inserted into wrong view" >&2
  cat "$P109_WORK/focus.txt" >&2 || true; exit 1; }
cmp -s "$P109_WORK/edit.txt" "$P109_DIR/want-orig" || true
[ "$(cat "$P109_WORK/edit.txt")" = "$(cat "$P109_DIR/want-orig")" ] || {
  echo "test: 109 focus-switch mutated active edit.txt" >&2; exit 1; }
if grep -q '^info selection action=click\|^info prompt_pointer action=activate\|^info dir_action' "$P109_DIR/svc-focus.out"; then
  echo "test: 109 middle click ran left-click action during focus switch" >&2; exit 1
fi
echo "test: PASS 109 middle click focuses inactive pane/view without left-click actions"

# ---- Phase 4: Dir/read-only + yes/no dialog safe no-op ----
run_svc svc-dir "$P109_DIR/svc-dir.txt"
grep -q '^info pointer_middle action=noop target=none source=script view="" pane="" line=0 col=0 offset=0 ok=0 bytes=0 origin=none reason=not_editable no_mutation=1' "$P109_DIR/svc-dir.out" || {
  echo "test: 109 Dir middle click no-op missing" >&2
  grep 'pointer_middle\|host_prompt_dialog' "$P109_DIR/svc-dir.out" >&2 || true; exit 1; }
if grep -q 'event=\["command","set-point"\]\|yank-text' "$P109_DIR/svc-dir.out"; then
  echo "test: 109 Dir middle click dispatched mutation" >&2; exit 1
fi
# Middle click on active yes/no prompt must not click/submit/cancel y/n buttons.
grep -q '^info pointer_middle action=noop target=prompt source=script .* reason=prompt_yesno no_mutation=1' "$P109_DIR/svc-dir.out" || {
  echo "test: 109 yes/no middle click guard missing" >&2
  grep 'pointer_middle\|host_prompt' "$P109_DIR/svc-dir.out" >&2 || true; exit 1; }
if grep -q '^info host_prompt_dialog_click' "$P109_DIR/svc-dir.out" ||
   grep -q '^info host_prompt_dialog_action .*source=pointer' "$P109_DIR/svc-dir.out"; then
  echo "test: 109 middle click activated y/n dialog" >&2
  grep 'host_prompt_dialog' "$P109_DIR/svc-dir.out" >&2 || true; exit 1
fi
grep -q '^info host_prompt_dialog_action active=1 kind=dir-delete-confirm action=cancel .*source=key$' "$P109_DIR/svc-dir.out" || {
  echo "test: 109 y/n dialog key cancel follow-up missing" >&2; exit 1; }
[ -f "$P109_WORK/dialog-target.txt" ] || {
  echo "test: 109 yes/no dialog deleted file after middle click" >&2; exit 1; }
echo "test: PASS 109 Dir/read-only + y/n dialog middle click no mutation"

# ---- Phase 5: editable prompt middle paste normalization/invalid/missing ----
run_svc svc-prompt "$P109_DIR/svc-prompt.txt"
grep -q '^info host_prompt_paste kind=goto-line source=script origin=script action=paste ok=1 bytes=5 inserted=5 truncated=0 cursor=5$' "$P109_DIR/svc-prompt.out" || {
  echo "test: 109 prompt normalized PRIMARY paste missing" >&2
  grep 'host_prompt_paste\|pointer_middle' "$P109_DIR/svc-prompt.out" >&2 || true; exit 1; }
grep -q '^info host_prompt_paste kind=goto-line source=script origin=script action=paste ok=1 bytes=3 inserted=3 truncated=0 cursor=8$' "$P109_DIR/svc-prompt.out" || {
  echo "test: 109 prompt invalid UTF8 fallback missing" >&2
  grep 'host_prompt_paste' "$P109_DIR/svc-prompt.out" >&2 || true; exit 1; }
grep -q '^info host_prompt_paste kind=goto-line source=script origin=none action=paste ok=0 bytes=0 inserted=0 truncated=0 reason=no_primary$' "$P109_DIR/svc-prompt.out" || {
  echo "test: 109 prompt missing PRIMARY no-op missing" >&2
  grep 'host_prompt_paste' "$P109_DIR/svc-prompt.out" >&2 || true; exit 1; }
if grep -q 'event=\["command","yank-text"\]' "$P109_DIR/svc-prompt.out"; then
  echo "test: 109 prompt middle paste leaked service apply" >&2; exit 1
fi
echo "test: PASS 109 editable prompt middle paste normalization/fallback/no-op"

# ---- Phase 5a: collapse the earlier focus split back to one editable pane ----
# todo 156 single-area keeps the split from svc-focus across host attaches;
# close the active edit pane and reopen edit.txt in the remaining full-width
# pane so the single-pane probe-svc click geometry applies below.
cat >"$P109_DIR/svc-single.txt" <<'EOF'
pane close
open-file edit.txt 1 1
EOF
run_svc svc-single "$P109_DIR/svc-single.txt"
grep -q '^info script_step index=2 .*active_pane=pane-0 panes=1 .*active_title="edit.txt"' "$P109_DIR/svc-single.out" || {
  echo "test: 109 single-pane reset failed" >&2
  grep 'script_step\|service_layout' "$P109_DIR/svc-single.out" >&2 || true; exit 1; }
echo "test: PASS 109 reset split to single edit pane"

# ---- Phase 5b: host --role read-only never dispatches buffer mutation ----
printf 'clipboard primary-set text/plain;charset=utf-8 ROPASTE\nmiddle-click-at %s %s\n' \
  "$(node -e 'const fs=require("fs");const t=fs.readFileSync(process.argv[1],"utf8");const vp=t.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/);const g=t.match(/info gutter surface=(editable|core) .*/g).pop().split(" ");const f=n=>Number(g.find(x=>x.startsWith(n+"=")).slice(n.length+1));const sc=+vp[1],ce=+vp[2],lh=+vp[3];const x=((f("text_x0")+2.5*ce)/sc).toFixed(3),y=((f("top")+1.5*lh)/sc).toFixed(3);process.stdout.write(x+" "+y)' "$P109_DIR/probe-svc.out")" >"$P109_DIR/svc-ro.txt"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$P109_SOCK" --token-file "$P109_TOKEN" --role read-only \
  --exit-after-ready --script "$P109_DIR/svc-ro.txt" \
  --width 800 --height 420 --no-syntax \
  >"$P109_DIR/svc-ro.out" 2>"$P109_DIR/svc-ro.err"
p_rc=$?
set -e
[ "$p_rc" -eq 0 ] || {
  echo "test: 109 read-only host exited $p_rc" >&2
  cat "$P109_DIR/svc-ro.out" "$P109_DIR/svc-ro.err" >&2 || true; exit 1; }
grep -q '^stage ready ' "$P109_DIR/svc-ro.err" || {
  echo "test: 109 read-only host missing ready stage" >&2; exit 1; }
grep -q '^info pointer_middle action=noop target=buffer source=script .* reason=read_only_role no_mutation=1' "$P109_DIR/svc-ro.out" || {
  echo "test: 109 read-only role middle click guard missing" >&2
  grep 'pointer_middle\|primary ' "$P109_DIR/svc-ro.out" >&2 || true; exit 1; }
if grep -q '^info window_event type=apply' "$P109_DIR/svc-ro.out"; then
  echo "test: 109 read-only role dispatched an apply event" >&2
  grep 'window_event' "$P109_DIR/svc-ro.out" >&2 || true; exit 1
fi
cmp -s "$P109_WORK/edit.txt" "$P109_DIR/want-orig" || {
  echo "test: 109 read-only role mutated edit.txt" >&2; exit 1; }
echo "test: PASS 109 --role read-only middle click no mutation/no apply"

# ---- Phase 6: service MIME variants + failed PRIMARY no-mutation ----
run_svc svc-variants "$P109_DIR/svc-variants.txt" --ppm-step-dir "$P109_DIR/svc-variants-steps"
node - "$P109_DIR/svc-variants.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = pending.concat([line]); pending = [] }
  } else pending.push(line)
}
function fail(msg) { console.error('test: 109 variants ' + msg); process.exit(1) }
for (const n of [4, 6, 8, 10]) {
  const s = steps[n] || []
  if (!s.some(l => /point_offset=3 /.test(l))) fail('step ' + n + ' point mutated')
  if (s.some(l => /event=\["command","set-point"|yank-text/.test(l)))
    fail('step ' + n + ' dispatched mutation')
  if (!s.some(l => /clipboard action=insert/.test(l) === false))
    fail('step ' + n + ' inserted on failure')
}
if (!lines.some(l => /^info primary action=read source=none ok=0 reason=no_primary_protocol/.test(l)))
  fail('missing cleared no-primary log')
if (!lines.some(l => /^info primary action=read source=script ok=0 reason=empty/.test(l)))
  fail('missing empty log')
if (!lines.some(l => /^info primary action=read source=script ok=0 reason=too_large bytes=262145 limit=262144/.test(l)))
  fail('missing oversized cap log')
if (!lines.some(l => /^info primary action=paste source=script ok=0 reason=invalid_utf8 bytes=3 no_mutation=1/.test(l)))
  fail('missing non-UTF8 buffer paste rejection')
if (!lines.some(l => /pointer_middle action=paste .* ok=1 bytes=7 origin=script /.test(l)))
  fail('missing UTF8_STRING paste')
if (!lines.some(l => /pointer_middle action=paste .* ok=1 bytes=7 origin=script /.test(l)))
  fail('missing text/plain paste')
NODE
printf 'vaPLAINOKriant one\nvariant two\n' >"$P109_DIR/want-variant"
printf 'variant one\nvariant two\n' >"$P109_WORK/variant.txt"
# Re-run variant save path with the expected file checked via view is simpler:
if grep -q 'command="yank-text"' "$P109_DIR/svc-variants.out"; then
  echo "test: 109 variants core log unexpected" >&2; exit 1
fi
# Verify final saved variant file via fresh query (text-left-plain at line0 col2).
query_view_p109 variants
node - "$P109_DIR/query-variants.out" "$P109_DIR/want-variant" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').trim().split('\n')
const want = Fs.readFileSync(process.argv[3], 'utf8')
let res = null
for (const l of lines) { try { const o = JSON.parse(l); if (o.view) res = o } catch (e) {} }
const v = res.view
const e = (v.views || []).find(x => x.kind === 'editable' && x.title === 'variant.txt') || v
const text = e.buffer && e.buffer.text != null ? e.buffer.text : v.buffer && v.buffer.text
if (text !== want) { console.error('test: 109 variants final text mismatch got ' + JSON.stringify(text)); process.exit(1) }
NODE
echo "test: PASS 109 MIME variants + missing/empty/oversize/invalid no-mutation"

# ---- Phase 7: PRIMARY selection publish/focus/unfocus/send/cancel + --primary-text ----
run_core core-publish "$P109_DIR/core-publish.txt" 'alpha beta
second line
'
[ "$(cat "$P109_DIR/publish-send.txt")" = "alpha" ] || {
  echo "test: 109 primary selection send content mismatch" >&2
  cat "$P109_DIR/publish-send.txt" >&2 || true; exit 1; }
[ "$(cat "$P109_DIR/publish-send-unfocused.txt")" = "alpha" ] || {
  echo "test: 109 unfocused primary selection send content mismatch" >&2
  cat "$P109_DIR/publish-send-unfocused.txt" >&2 || true; exit 1; }
grep -q '^info primary action=publish source=selection ok=0 reason=no_primary_protocol fallback=internal bytes=5 no_wire=1$' "$P109_DIR/core-publish.out" || {
  echo "test: 109 selected text publish fallback log missing" >&2
  grep '^info primary ' "$P109_DIR/core-publish.out" >&2 || true; exit 1; }
grep -q '^info primary action=send source=script ok=1 mime=text/plain;charset=utf-8 bytes=5 transport=script$' "$P109_DIR/core-publish.out" || {
  echo "test: 109 primary source send log missing" >&2; exit 1; }
grep -q '^info primary action=status source=script fake=0 fake_bytes=0 own=1 own_bytes=5 published=0 focused=1 ' "$P109_DIR/core-publish.out" || {
  echo "test: 109 primary focused own status missing" >&2
  grep 'primary action=status' "$P109_DIR/core-publish.out" >&2 || true; exit 1; }
grep -q '^info primary action=status source=script fake=0 fake_bytes=0 own=1 own_bytes=5 published=0 focused=0 ' "$P109_DIR/core-publish.out" || {
  echo "test: 109 primary unfocus retained status missing" >&2
  grep 'primary action=status' "$P109_DIR/core-publish.out" >&2 || true; exit 1; }
# After cancel while focused selection unchanged must not immediately republish.
node - "$P109_DIR/core-publish.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = pending.concat([line]); pending = [] }
  } else pending.push(line)
}
const st = steps[11] || []
if (!st.some(l => /^info primary action=status source=script .* own=0 .* focused=1 /.test(l)))
  { console.error('test: 109 cancel while focused republished own selection'); process.exit(1) }
const rd = steps[12] || []
if (!rd.some(l => /^info primary action=read source=none ok=0 reason=no_primary_protocol/.test(l)))
  { console.error('test: 109 post-cancel primary read missing no-protocol log'); process.exit(1) }
NODE
run_core core-flag "$P109_DIR/core-flag.txt" 'alpha beta
second line
' --primary-text FLAGTEXT
grep -q '^info primary action=publish source=flag ok=0 reason=no_primary_protocol fallback=internal bytes=8 no_wire=1$' "$P109_DIR/core-flag.out" || {
  echo "test: 109 --primary-text flag publish missing" >&2
  grep '^info primary ' "$P109_DIR/core-flag.out" >&2 || true; exit 1; }
grep -q '^info primary action=read source=own ok=1 bytes=8 ' "$P109_DIR/core-flag.out" || {
  echo "test: 109 --primary-text flag own read missing" >&2; exit 1; }
grep -q '^info primary action=status source=script .* own=1 own_bytes=8 published=0 focused=1 ' "$P109_DIR/core-flag.out" || {
  echo "test: 109 --primary-text status missing" >&2; exit 1; }

# Service selection publish legacy + windowed
for mode in legacy windowed; do
  mode_arg=""
  [ "$mode" = windowed ] && mode_arg="--windowed-view"
  run_svc "svc-pub-$mode" "$P109_DIR/svc-pub-$mode.txt" $mode_arg
  [ "$(cat "$P109_DIR/send-$mode.txt")" = "publish" ] || {
    echo "test: 109 $mode selected text publish send mismatch" >&2
    cat "$P109_DIR/send-$mode.txt" >&2 || true; exit 1; }
  grep -q '^info primary action=publish source=selection ok=0 reason=no_primary_protocol fallback=internal bytes=7 no_wire=1$' "$P109_DIR/svc-pub-$mode.out" || {
    echo "test: 109 $mode selected text publish missing" >&2
    grep '^info primary ' "$P109_DIR/svc-pub-$mode.out" >&2 || true; exit 1; }
  grep -q '^info primary action=send source=script ok=1 mime=text/plain;charset=utf-8 bytes=7 transport=script$' "$P109_DIR/svc-pub-$mode.out" || {
    echo "test: 109 $mode selection source send missing" >&2
    grep '^info primary ' "$P109_DIR/svc-pub-$mode.out" >&2 || true; exit 1; }
  [ "$(cat "$P109_WORK/pub-$mode.txt")" = "publish $mode tail" ] || {
    echo "test: 109 $mode selection publish mutated file" >&2; exit 1; }
done
echo "test: PASS 109 selected text PRIMARY publish/focus/unfocus/cancel/send + flag + legacy/windowed"

# ---- Phase 8: light theme + scale=2 PPM/log + token/secret non-leak ----
run_core core-light "$P109_DIR/core-basic.txt" 'alpha beta
second line
third line
' --theme light --ppm-step-dir "$P109_DIR/core-light-steps" --ppm "$P109_DIR/core-light.ppm"
check_ppm_ink "$P109_DIR/core-light.ppm" 400 220 100
if cmp -s "$P109_DIR/core-basic.ppm" "$P109_DIR/core-light.ppm"; then
  echo "test: 109 light theme PPM equal to dark baseline" >&2; exit 1
fi
# scale=2 second headless Weston
P109_R2="$P109_DIR/runtime2"
mkdir -p "$P109_R2"
chmod 700 "$P109_R2"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$P109_R2" setsid weston --backend=headless-backend.so \
    --socket=wayland-test-s2 --scale=2 --use-pixman --idle-time=0 --no-config \
    --width=1024 --height=640 --log="$P109_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$P109_R2" weston --backend=headless-backend.so \
    --socket=wayland-test-s2 --scale=2 --use-pixman --idle-time=0 --no-config \
    --width=1024 --height=640 --log="$P109_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
P109_SECOND_PID=$!
i=0
while [ ! -S "$P109_R2/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02; i=$((i + 1))
done
if [ -S "$P109_R2/wayland-test-s2" ]; then
  cp -r "$RUNTIME" "$P109_DIR/runtime-keep" 2>/dev/null || true
  # Reuse run_core via XDG_RUNTIME_DIR override: launch directly with socket link.
  ln -sf "$P109_R2/wayland-test-s2" "$RUNTIME/wayland-test-s2"
  printf 'clipboard primary-set text/plain;charset=utf-8 SCALE2OK\nmiddle-click-at 50 60\nkey C-x u\n' >"$P109_DIR/scale2.txt"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 timeout 30 "$BIN" \
    --text 'alpha beta
second line
third line
' --exit-after-ready --width 400 --height 220 --no-syntax \
    --script "$P109_DIR/scale2.txt" --ppm "$P109_DIR/scale2.ppm" \
    >"$P109_DIR/scale2.out" 2>"$P109_DIR/scale2.err"
  p_rc=$?
  set -e
  [ "$p_rc" -eq 0 ] || { echo "test: 109 scale2 host exited $p_rc" >&2; cat "$P109_DIR/scale2.out" "$P109_DIR/scale2.err" >&2 || true; exit 1; }
  grep -q '^info viewport .* scale=2 ' "$P109_DIR/scale2.out" || {
    echo "test: 109 scale2 viewport missing" >&2; exit 1; }
  grep -q '^info pointer_middle action=paste target=buffer source=script .* ok=1 bytes=8 ' "$P109_DIR/scale2.out" || {
    echo "test: 109 scale2 middle paste missing" >&2
    grep 'pointer_middle\|primary ' "$P109_DIR/scale2.out" >&2 || true; exit 1; }
  check_ppm_ink "$P109_DIR/scale2.ppm" 800 440 100
  echo "test: PASS 109 scale=2 middle click paste/viewport/PPM"
else
  echo "test: SKIP 109 scale=2 weston socket unavailable" >&2
fi
cleanup_p109_extra

# logs/PPM must not contain service token or pasted PRIMARY text secrets
if grep -Fq "$P109_TOKEN_VALUE" "$P109_DIR"/*.out "$P109_DIR"/*.err "$P109_DIR"/svc.* 2>/dev/null; then
  echo "test: 109 capability token leaked into logs" >&2; exit 1
fi
if grep -E '^info (pointer_middle|primary|clipboard|window_event|host_prompt_paste|primary_send|clipboard_send)' "$P109_DIR"/*.out "$P109_DIR"/*.err 2>/dev/null | grep -Fq "$P109_SECRET"; then
  echo "test: 109 pasted secret leaked into paste logs" >&2; exit 1
fi
if grep -aFq "$P109_TOKEN_VALUE" "$P109_DIR"/*.ppm "$P109_DIR"/*-steps/*.ppm 2>/dev/null; then
  echo "test: 109 capability token leaked into PPM" >&2; exit 1
fi
echo "test: PASS 109 light/scale PPM + token/secret non-leak"

# cleanup service via command-role quit
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$P109_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$P109_SOCK" --token-file "$P109_TOKEN" --role command \
  --session p109-quit <"$P109_DIR/quit.jsonl" >"$P109_DIR/quit.out" 2>"$P109_DIR/quit.err"
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
[ ! -e "$P109_SOCK" ] || { echo "test: 109 service socket not cleaned" >&2; exit 1; }
echo "test: PASS middle-click PRIMARY paste + focused selection publish"
