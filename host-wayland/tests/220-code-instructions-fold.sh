#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 220. Code instruction-updated notes fold behind a tool-style disclosure
# arrow: the folded summary stays one compact wrapped note, expanding shows
# wrapped detail rows, arrows/handles toggle details and neither summary nor
# details drive horizontal scrolling.
C220_DIR="$TMP/code220"
C220_RT="$C220_DIR/runtime"
C220_WORK="$C220_DIR/work"
C220_SOCK="$C220_RT/context.sock"
C220_TOKEN="$C220_RT/token"
C220_FIXTURE="$C220_DIR/instructions.events.jsonl"
C220_STEPS="$C220_DIR/steps"
mkdir -p "$C220_RT" "$C220_WORK" "$C220_STEPS"
chmod 700 "$C220_RT"
printf 'package parser\n' >"$C220_WORK/parser.go"
cat >"$C220_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Instructions fold","agent":"build"}}
{"type":"session.instructions.updated","data":{"sessionID":"ses_main","text":"guidance updated with a long explanation that must wrap across multiple rows so the instruction note never widens the code transcript or causes weird horizontal scrolling in the buffer guidance updated with more words after the clipped first two hundred runes","delta":{"AGENTS.md":true,"CLAUDE.md":true,"docs/RULES.md":true}},"created":1700000000000}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C220_RT" --work "$C220_WORK" \
  --context-id ctx-host-code220 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C220_FIXTURE" \
  >"$C220_DIR/svc.out" 2>"$C220_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C220_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 220 service exited early" >&2
    cat "$C220_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C220_SOCK" ] || {
  echo "test: 220 service socket missing" >&2
  cat "$C220_DIR/svc.err" >&2 || true
  exit 1
}
C220_TOKEN_VALUE=$(cat "$C220_TOKEN")
cat >"$C220_DIR/probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C220_SOCK" --token-file "$C220_TOKEN" --role edit \
  --exit-after-ready --script "$C220_DIR/probe.txt" \
  --ppm "$C220_DIR/probe.ppm" --width 800 --height 400 --no-syntax \
  >"$C220_DIR/probe.out" 2>"$C220_DIR/probe.err"
node - "$C220_DIR/probe.out" "$C220_DIR/script.txt" "$C220_DIR/geom.json" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile, geomFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+)/m)
if (!vp) throw new Error('220 probe missing viewport')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('220 probe missing active pane')
const px = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const margin = 0 * scale
const textX0 = margin + px * cell + 21 * scale
const rowY = r => (top + (py + hasChrome + r + 0.5) * lineH) / scale
const fx = n => (n / scale).toFixed(3)
const fy = n => (n / scale).toFixed(3)
const arrowX = fx(textX0 + 0.5 * cell)
const handleX = fx(textX0 + 6.5 * cell)
const restX = fx(textX0 + 30.5 * cell)
const noteY = fy(rowY(0) * scale)
fs.writeFileSync(scriptFile, [
  'focus ses_main',
  'pointer-move 10 10',
  'scroll-x 2',
  'cursor-probe ' + arrowX + ' ' + noteY,
  'cursor-probe ' + handleX + ' ' + noteY,
  'cursor-probe ' + restX + ' ' + noteY,
  'click-at ' + arrowX + ' ' + noteY,
  'scroll-x 2',
  'click-at ' + arrowX + ' ' + noteY,
  'pointer-move 10 10',
  'click-at ' + handleX + ' ' + noteY,
  'click-at ' + handleX + ' ' + noteY,
  'pointer-move 10 10',
].join('\n') + '\n')
fs.writeFileSync(geomFile, JSON.stringify({
  scale, cell, lineH, textX0, pcols,
  rowY0: Math.round(top + (py + hasChrome + 0) * lineH),
  rowY1: Math.round(top + (py + hasChrome + 1) * lineH),
}) + '\n')
NODE
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C220_SOCK" --token-file "$C220_TOKEN" --role edit \
  --exit-after-ready --script "$C220_DIR/script.txt" \
  --ppm-step-dir "$C220_STEPS" --ppm "$C220_DIR/final.ppm" \
  --width 800 --height 400 --no-syntax >"$C220_DIR/host.out" 2>"$C220_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 220 host exited $rc" >&2
  cat "$C220_DIR/host.out" "$C220_DIR/host.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$C220_DIR/host.out"; then
  echo "test: 220 host rejected script" >&2
  grep 'script_step .*response_ok=0' "$C220_DIR/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$C220_DIR/host.out"; then
  echo "test: 220 service response failed" >&2
  grep '^info service_response .*ok=0' "$C220_DIR/host.out" >&2 || true
  exit 1
fi
node - "$C220_DIR/host.out" "$C220_STEPS" "$C220_DIR/geom.json" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir, geomFile ] = process.argv.slice(2)
const geom = JSON.parse(fs.readFileSync(geomFile, 'utf8'))
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const fail = msg => { console.error('test: 220 ' + msg); process.exit(1) }
const steps = {}
for (const line of lines) {
  const m = line.match(/^info script_step index=(\d+)/)
  if (m) steps[Number(m[1])] = line
}
const step = n => { if (!steps[n]) fail('missing step ' + n); return steps[n] }
if (!/command=scroll-x 2 .* scroll_x=0 .* max_line_cols=\d+ /.test(step(3)))
  fail('folded instructions note caused horizontal scrolling: ' + step(3))
if (!/command=scroll-x 2 .* scroll_x=0 .* max_line_cols=\d+ /.test(step(8)))
  fail('expanded instructions details caused horizontal scrolling: ' + step(8))
const mc = n => {
  const m = step(n).match(/max_line_cols=(\d+)/)
  return m ? Number(m[1]) : -1
}
if (mc(3) > geom.pcols || mc(8) > geom.pcols)
  fail('instructions rows exceed pane columns: closed=' + mc(3) +
       ' open=' + mc(8) + ' cols=' + geom.pcols)
const toggles = lines.filter(l => /^info code_pointer action=toggle .* row=0 row_id="part:instructions:0" .* op="toggle-details"/.test(l))
if (toggles.length !== 4)
  fail('expected 4 instructions detail toggle clicks, got ' + toggles.length)
const reqs = lines.filter(l => /op=code-row .*"action":"toggle-details","row_id":"part:instructions:0"/.test(l))
if (reqs.length !== 4)
  fail('expected 4 toggle-details requests, got ' + reqs.length)
const cursors = lines.filter(l => /^info host_cursor .* source=probe /.test(l))
if (cursors.filter(l => / kind=pointer /.test(l)).length !== 2)
  fail('expected hand cursor on instructions arrow and leading phrase only: ' +
       JSON.stringify(cursors))
if (cursors.filter(l => / kind=default /.test(l)).length !== 1)
  fail('expected default cursor over remaining instructions label: ' +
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
const open1 = readPPM(Path.join(stepsDir, 'step-07.ppm'))
const openScroll = readPPM(Path.join(stepsDir, 'step-08.ppm'))
const closed1 = readPPM(Path.join(stepsDir, 'step-10.ppm'))
const open2 = readPPM(Path.join(stepsDir, 'step-11.ppm'))
const closed2 = readPPM(Path.join(stepsDir, 'step-13.ppm'))
if (Buffer.compare(open1.data, open2.data) !== 0)
  fail('arrow and handle open frames differ')
if (Buffer.compare(open1.data, openScroll.data) !== 0)
  fail('horizontal scroll changed the wrapped instructions frame')
if (Buffer.compare(baseline.data, closed1.data) !== 0 ||
    Buffer.compare(baseline.data, closed2.data) !== 0)
  fail('closing instructions details did not restore baseline frame')
if (Buffer.compare(baseline.data, open1.data) === 0)
  fail('expanding instructions details did not change frame')
const emph = [ 0xfd, 0xf6, 0xe3 ]
const primary = [ 0x93, 0xa1, 0xa1 ]
let arrowInk = 0, wordInk = 0, restInk = 0
for (let y = geom.rowY0; y < geom.rowY1; y++) {
  for (let x = Math.round(geom.textX0); x < Math.round(geom.textX0 + geom.cell); x++)
    if (same(at(baseline, x, y), emph)) arrowInk++
  for (let x = Math.round(geom.textX0 + 5 * geom.cell); x < Math.round(geom.textX0 + 24 * geom.cell); x++)
    if (same(at(baseline, x, y), emph)) wordInk++
  for (let x = Math.round(geom.textX0 + 26 * geom.cell); x < Math.round(geom.textX0 + 45 * geom.cell); x++)
    if (same(at(baseline, x, y), primary)) restInk++
}
if (arrowInk < 5) fail('instructions arrow glyph ink missing: ' + arrowInk)
if (wordInk < 10) fail('emphasised instructions label ink missing: ' + wordInk)
if (restInk < 5) fail('normal instructions file label ink missing: ' + restInk)
console.log('  Code instructions arrow/dropdown/wrap assertions PASS')
NODE
if grep -Fq "$C220_TOKEN_VALUE" "$C220_DIR"/*.out "$C220_DIR"/*.err \
   "$C220_DIR"/svc.* 2>/dev/null; then
  echo "test: 220 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$C220_SOCK" --token-file "$C220_TOKEN" \
    --role command --session ses_c220_quit \
    >"$C220_DIR/quit.out" 2>"$C220_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 220 service quit exit want 0 got $rc" >&2
  cat "$C220_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$C220_SOCK" ] && [ ! -e "$C220_TOKEN" ] || {
  echo "test: 220 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 220 Code instructions fold/dropdown/wrap"
