#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 205. Code transcript content scrolls as one pane-wide buffer when there is a
# long tool/command line; message rows, tool-head rows and long output rows all
# shift together, while metadata/status rows remain anchored.
C205_DIR="$TMP/code205"
C205_RT="$C205_DIR/runtime"
C205_WORK="$C205_DIR/work"
C205_SOCK="$C205_RT/context.sock"
C205_TOKEN="$C205_RT/token"
C205_FIXTURE="$C205_DIR/hscroll.events.jsonl"
C205_STEPS="$C205_DIR/steps"
mkdir -p "$C205_RT" "$C205_WORK" "$C205_STEPS"
chmod 700 "$C205_RT"
printf 'package parser\n' >"$C205_WORK/parser.go"
LONG_CMD=$(printf 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx')
cat >"$C205_FIXTURE" <<FIX
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"HScroll anchor","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":"First user message"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Assistant reply"}}
{"type":"session.tool.input.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_long","name":"bash"}}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_long","name":"bash","input":{"command":"echo $LONG_CMD"}}}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_long","name":"bash","content":[{"type":"text","text":"$LONG_CMD"}]}}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX
"$GO_WRAPPER" --service socket --runtime-dir "$C205_RT" --work "$C205_WORK" \
  --context-id ctx-host-code205 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C205_FIXTURE" \
  >"$C205_DIR/svc.out" 2>"$C205_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C205_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 205 service exited early" >&2
    cat "$C205_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C205_SOCK" ] || {
  echo "test: 205 service socket missing" >&2
  cat "$C205_DIR/svc.err" >&2 || true
  exit 1
}
C205_TOKEN_VALUE=$(cat "$C205_TOKEN")
cat >"$C205_DIR/script.txt" <<'EOS'
focus ses_main
pointer-move 10 10
scroll-x 2
drag-at 580 47 780 47
key A-w
EOS
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C205_SOCK" --token-file "$C205_TOKEN" --role edit \
  --exit-after-ready --script "$C205_DIR/script.txt" \
  --ppm-step-dir "$C205_STEPS" --ppm "$C205_DIR/final.ppm" \
  --width 800 --height 400 --no-syntax >"$C205_DIR/host.out" 2>"$C205_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 205 host exited $rc" >&2
  cat "$C205_DIR/host.out" "$C205_DIR/host.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$C205_DIR/host.out"; then
  echo "test: 205 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$C205_DIR/host.out" >&2 || true
  exit 1
fi
node - "$C205_DIR/host.out" "$C205_STEPS" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, stepsDir ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const steps = {}
let pending = { visuals: [], clips: [] }
for (const line of lines) {
  if (line.startsWith('info visual_selection ')) pending.visuals.push(line)
  else if (line.startsWith('info clipboard ')) pending.clips.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { visuals: [], clips: [] }
    }
  }
}
const fail = msg => { console.error('test: 205 ' + msg); process.exit(1) }
const step = n => { if (!steps[n]) fail('missing step ' + n); return steps[n] }
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+ scale=\d+ cell=/.test(l))
if (!vp) fail('missing viewport geometry')
const vpm = vp.match(/cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+)/)
const cell = Number(vpm[4]), lineH = Number(vpm[5]), top = Number(vpm[6])
const panes = lines.filter(l => /^info service_pane /.test(l))
const active = panes.reverse().find(l => / active=1$/.test(l))
if (!active) fail('missing active pane geometry')
const pm = active.match(/ x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+)/)
const px = Number(pm[1]), py = Number(pm[2]), prows = Number(pm[4]), vprows = Number(pm[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
if (!/command=pointer-move .* scroll_x=0 /.test(step(2).line))
  fail('baseline not at scroll_x=0: ' + step(2).line)
if (!/command=scroll-x 2 .* scroll_x=2 .* max_line_cols=1[0-9][0-9] /.test(step(3).line))
  fail('scroll-x 2 not applied to long tool row: ' + step(3).line)
if (!/command=drag-at .* response_ok=1 /.test(step(4).line))
  fail('visual drag failed after hscroll: ' + step(4).line)
if (!step(4).visuals.some(l => /action=select source=pointer reason=drag bytes=18 lines=1 truncated=0 text="First user message"$/.test(l)))
  fail('user message selection after hscroll missing/mangled: ' + JSON.stringify(step(4).visuals))
if (!step(5).clips.some(l => /action=copy source=key ok=1 bytes=18$/.test(l)))
  fail('A-w copy after hscroll failed: ' + JSON.stringify(step(5).clips))

function readPPM(file) {
  const d = fs.readFileSync(file)
  if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM ' + file)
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
const before = readPPM(Path.join(stepsDir, 'step-02.ppm'))
const after = readPPM(Path.join(stepsDir, 'step-03.ppm'))
const rowY = r => Math.round(top + (py + hasChrome + r) * lineH)
function rowCompare(a, b, row) {
  const y0 = rowY(row), y1 = y0 + lineH
  let diff = 0
  for (let y = y0; y < y1; y++) {
    for (let x = 0; x < a.w; x++) {
      const i = (y * a.w + x) * 3
      if (a.data[i] !== b.data[i] || a.data[i + 1] !== b.data[i + 1] ||
          a.data[i + 2] !== b.data[i + 2]) diff++
    }
  }
  return diff
}
// Rows: 0 user, 1 user-meta, 2 assistant text, 3 text-meta, 4 tool head,
// 5 long tool output, 6 status. Content rows scroll together; meta/status
// chrome stays anchored.
if (rowCompare(before, after, 0) === 0)
  fail('user message row stayed anchored under hscroll')
if (rowCompare(before, after, 2) === 0)
  fail('assistant message row stayed anchored under hscroll')
if (rowCompare(before, after, 4) === 0)
  fail('tool head row stayed anchored under hscroll')
if (rowCompare(before, after, 5) === 0)
  fail('long tool output row did not scroll horizontally')
if (rowCompare(before, after, 1) !== 0)
  fail('user meta row shifted under hscroll')
if (rowCompare(before, after, 6) !== 0)
  fail('status row shifted under hscroll')
console.log('  Code transcript rows scroll together under horizontal scroll PASS')
NODE
if grep -Fq "$C205_TOKEN_VALUE" "$C205_DIR"/*.out "$C205_DIR"/*.err \
   "$C205_DIR"/svc.* 2>/dev/null; then
  echo "test: 205 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$C205_SOCK" --token-file "$C205_TOKEN" \
    --role command --session ses_c205_quit \
    >"$C205_DIR/quit.out" 2>"$C205_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 205 service quit exit want 0 got $rc" >&2
  cat "$C205_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$C205_SOCK" ] && [ ! -e "$C205_TOKEN" ] || {
  echo "test: 205 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 205 Code transcript rows scroll together under horizontal scroll"
