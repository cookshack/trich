#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 206. Code tool rows use a Bred-style disclosure arrow instead of the literal
# "Tool" prefix, emphasise the leading tool word, and toggle their output
# details by clicking the arrow or leading word.
C206_DIR="$TMP/code206"
C206_RT="$C206_DIR/runtime"
C206_WORK="$C206_DIR/work"
C206_SOCK="$C206_RT/context.sock"
C206_TOKEN="$C206_RT/token"
C206_FIXTURE="$C206_DIR/tools.events.jsonl"
C206_STEPS="$C206_DIR/steps"
mkdir -p "$C206_RT" "$C206_WORK" "$C206_STEPS"
chmod 700 "$C206_RT"
printf 'package parser\n' >"$C206_WORK/parser.go"
cat >"$C206_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Tool details","agent":"build"}}
{"type":"session.tool.input.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"bash"},"created":1700000000000}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"bash","input":{"command":"echo hi"}},"created":1700000000000}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"bash","content":[{"type":"text","text":"line one\nline two"}]},"created":1700000000000}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C206_RT" --work "$C206_WORK" \
  --context-id ctx-host-code206 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C206_FIXTURE" \
  >"$C206_DIR/svc.out" 2>"$C206_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C206_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 206 service exited early" >&2
    cat "$C206_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C206_SOCK" ] || {
  echo "test: 206 service socket missing" >&2
  cat "$C206_DIR/svc.err" >&2 || true
  exit 1
}
C206_TOKEN_VALUE=$(cat "$C206_TOKEN")
cat >"$C206_DIR/probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C206_SOCK" --token-file "$C206_TOKEN" --role edit \
  --exit-after-ready --script "$C206_DIR/probe.txt" \
  --ppm "$C206_DIR/probe.ppm" --width 800 --height 400 --no-syntax \
  >"$C206_DIR/probe.out" 2>"$C206_DIR/probe.err"
node - "$C206_DIR/probe.out" "$C206_DIR/script.txt" "$C206_DIR/geom.json" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile, geomFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) throw new Error('206 probe missing viewport')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('206 probe missing active pane')
const px = Number(p[1]), py = Number(p[2]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const margin = 0 * scale
const textX0 = margin + px * cell + 21 * scale
const rowY = r => (top + (py + hasChrome + r + 0.5) * lineH) / scale
const fx = n => (n / scale).toFixed(3)
const fy = n => (n / scale).toFixed(3)
const arrowX = fx(textX0 + 0.5 * cell)
const wordX = fx(textX0 + 3.5 * cell)
const toolY = fy(rowY(0) * scale)
fs.writeFileSync(scriptFile, [
  'focus ses_main',
  'pointer-move 10 10',
  'click-at ' + arrowX + ' ' + toolY,
  'click-at ' + arrowX + ' ' + toolY,
  'pointer-move 10 10',
  'click-at ' + wordX + ' ' + toolY,
  'click-at ' + wordX + ' ' + toolY,
  'pointer-move 10 10',
  'cursor-probe ' + arrowX + ' ' + toolY,
  'cursor-probe ' + wordX + ' ' + toolY,
  'cursor-probe ' + fx(textX0 + 9.5 * cell) + ' ' + toolY,
].join('\n') + '\n')
fs.writeFileSync(geomFile, JSON.stringify({
  scale, cell, lineH, textX0,
  rowY0: Math.round(top + (py + hasChrome + 0) * lineH),
  rowY1: Math.round(top + (py + hasChrome + 1) * lineH),
}) + '\n')
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C206_SOCK" --token-file "$C206_TOKEN" --role edit \
  --exit-after-ready --script "$C206_DIR/script.txt" \
  --ppm-step-dir "$C206_STEPS" --ppm "$C206_DIR/final.ppm" \
  --width 800 --height 400 --no-syntax >"$C206_DIR/host.out" 2>"$C206_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 206 host exited $rc" >&2
  cat "$C206_DIR/host.out" "$C206_DIR/host.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$C206_DIR/host.out"; then
  echo "test: 206 host rejected script" >&2
  grep 'script_step .*response_ok=0' "$C206_DIR/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$C206_DIR/host.out"; then
  echo "test: 206 service response failed" >&2
  grep '^info service_response .*ok=0' "$C206_DIR/host.out" >&2 || true
  exit 1
fi
node - "$C206_DIR/host.out" "$C206_STEPS" "$C206_DIR/geom.json" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, geomFile ] = process.argv.slice(2)
const geom = JSON.parse(fs.readFileSync(geomFile, 'utf8'))
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const fail = msg => { console.error('test: 206 ' + msg); process.exit(1) }
const toggles = lines.filter(l => /^info code_pointer action=toggle .* row=0 row_id="part:call_1" .* op="toggle-details"/.test(l))
if (toggles.length !== 4)
  fail('expected 4 tool detail toggle clicks, got ' + toggles.length)
const reqs = lines.filter(l => /op=code-row .*"action":"toggle-details","row_id":"part:call_1"/.test(l))
if (reqs.length !== 4)
  fail('expected 4 toggle-details requests, got ' + reqs.length)
const cursors = lines.filter(l => /^info host_cursor .* source=probe /.test(l))
if (cursors.filter(l => / kind=pointer /.test(l)).length !== 2)
  fail('expected hand cursor on tool arrow and leading word only: ' +
       JSON.stringify(cursors))
if (cursors.filter(l => / kind=default /.test(l)).length !== 1)
  fail('expected default cursor over remaining tool label: ' +
       JSON.stringify(cursors))
function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM magic ' + file)
  let pos = 3
  const tok = () => {
    while (pos < d.length && /\s/.test(String.fromCharCode(d[pos]))) pos++
    const s = pos
    while (pos < d.length && !/\s/.test(String.fromCharCode(d[pos]))) pos++
    return d.toString('ascii', s, pos)
  }
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max')
  pos++
  return { w, h, data: d.subarray(pos) }
}
function at(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
const same = (a, b) => a[0] === b[0] && a[1] === b[1] && a[2] === b[2]
const baseline = readPPM(Path.join(stepsDir, 'step-02.ppm'))
const closed1 = readPPM(Path.join(stepsDir, 'step-03.ppm'))
const reopened1 = readPPM(Path.join(stepsDir, 'step-05.ppm'))
const closed2 = readPPM(Path.join(stepsDir, 'step-06.ppm'))
const reopened2 = readPPM(Path.join(stepsDir, 'step-08.ppm'))
if (Buffer.compare(baseline.data, reopened1.data) !== 0 ||
    Buffer.compare(baseline.data, reopened2.data) !== 0)
  fail('reopening tool details did not restore baseline frame')
if (Buffer.compare(closed1.data, closed2.data) !== 0)
  fail('arrow/word collapse frames differ')
if (Buffer.compare(baseline.data, closed1.data) === 0)
  fail('collapsing tool details did not change frame')
const emph = [ 0xfd, 0xf6, 0xe3 ]
const primary = [ 0x93, 0xa1, 0xa1 ]
let arrowInk = 0, wordInk = 0, restInk = 0
for (let y = geom.rowY0; y < geom.rowY1; y++) {
  for (let x = Math.round(geom.textX0); x < Math.round(geom.textX0 + geom.cell); x++)
    if (same(at(baseline, x, y), emph)) arrowInk++
  for (let x = Math.round(geom.textX0 + 2 * geom.cell); x < Math.round(geom.textX0 + 6 * geom.cell); x++)
    if (same(at(baseline, x, y), emph)) wordInk++
  for (let x = Math.round(geom.textX0 + 7 * geom.cell); x < Math.round(geom.textX0 + 15 * geom.cell); x++)
    if (same(at(baseline, x, y), primary)) restInk++
}
if (arrowInk < 5) fail('tool arrow glyph ink missing: ' + arrowInk)
if (wordInk < 10) fail('emphasised first tool word ink missing: ' + wordInk)
if (restInk < 10) fail('normal tool label text ink missing: ' + restInk)
console.log('  Code tool arrow/dropdown/first-word emphasis assertions PASS')
NODE
if grep -Fq "$C206_TOKEN_VALUE" "$C206_DIR"/*.out "$C206_DIR"/*.err \
   "$C206_DIR"/svc.* 2>/dev/null; then
  echo "test: 206 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$C206_SOCK" --token-file "$C206_TOKEN" \
    --role command --session ses_c206_quit \
    >"$C206_DIR/quit.out" 2>"$C206_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 206 service quit exit want 0 got $rc" >&2
  cat "$C206_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$C206_SOCK" ] && [ ! -e "$C206_TOKEN" ] || {
  echo "test: 206 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 206 Code tool arrow/dropdown/first-word emphasis"
