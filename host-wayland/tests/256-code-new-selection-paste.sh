#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 256. Owner feedback: selecting text in a Code transcript, typing printable `N`
# through the text-input path to open the New Code session prompt must clear the
# old visual selection before the new frame (no stale coordinate highlight over
# the prompt placeholder), while keeping the copied text published as PRIMARY;
# middle-click PRIMARY paste in the focused code-new title then inserts it.
C256_DIR="$TMP/code-new-sel-paste"
C256_RUNTIME="$C256_DIR/runtime"
C256_WORK="$C256_DIR/work"
C256_SOCK="$C256_RUNTIME/context.sock"
C256_TOKEN="$C256_RUNTIME/token"
C256_FIXTURE="$C256_DIR/code.events.jsonl"
mkdir -p "$C256_RUNTIME" "$C256_WORK"
chmod 700 "$C256_RUNTIME"
printf 'package parser\n' >"$C256_WORK/parser.go"
cat >"$C256_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Selection paste","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":"Fix the parser bug"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Assistant reply"}}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX

"$GO_WRAPPER" --service socket --runtime-dir "$C256_RUNTIME" \
  --work "$C256_WORK" --context-id ctx-host-code256 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C256_FIXTURE" \
  >"$C256_DIR/svc.out" 2>"$C256_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C256_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 256 service exited early" >&2
    cat "$C256_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C256_SOCK" ] || {
  echo "test: 256 service socket missing" >&2
  cat "$C256_DIR/svc.err" >&2 || true
  exit 1
}
C256_TOKEN_VALUE=$(cat "$C256_TOKEN")

printf 'focus ses_main\n' >"$C256_DIR/probe.txt"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C256_SOCK" --token-file "$C256_TOKEN" --role edit \
  --exit-after-ready --script "$C256_DIR/probe.txt" \
  --ppm "$C256_DIR/probe.ppm" --width 800 --height 400 --no-syntax \
  >"$C256_DIR/probe.out" 2>"$C256_DIR/probe.err"
prc=$?
set -e
if [ "$prc" -ne 0 ]; then
  echo "test: 256 probe host exited $prc" >&2
  cat "$C256_DIR/probe.out" "$C256_DIR/probe.err" >&2 || true
  exit 1
fi
node - "$C256_DIR/probe.out" "$C256_DIR/script.txt" <<'NODE'
const Fs = require('fs')
const text = Fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('256 probe missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm)]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('256 probe missing active pane geometry')
const px = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const mlm = text.match(/^info host_modeline .* row_h=(\d+)/m)
const mlExtra = mlm ? Math.max(0, Number(mlm[1]) - lineH) : 0
const contentTopY = top + (py + hasChrome) * lineH + mlExtra
const margin = 0 * scale
const textX0 = margin + px * cell + 21 * scale
const phys = (v) => (v / scale).toFixed(3)
const rowY = (row) => phys(contentTopY + (row + 0.5) * lineH)
const selX1 = phys(textX0 + 2 * cell)
const selX2 = phys(textX0 + 12 * cell)
const selY = rowY(2)
// code-new renders the prompt meta row above the title input field.
const titleX = phys(margin + px * cell + 12 * cell)
const titleY = phys(contentTopY + 1.5 * lineH)
Fs.writeFileSync(process.argv[3], [
  'focus ses_main',
  'clipboard primary-focus 100',
  'drag-at ' + selX1 + ' ' + selY + ' ' + selX2 + ' ' + selY,
  'text N',
  'middle-click-at ' + titleX + ' ' + titleY,
].join('\n') + '\n')
NODE

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C256_SOCK" --token-file "$C256_TOKEN" --role edit \
  --exit-after-ready --script "$C256_DIR/script.txt" \
  --ppm "$C256_DIR/main.ppm" --width 800 --height 400 --no-syntax \
  >"$C256_DIR/main.out" 2>"$C256_DIR/main.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 256 host exited $rc" >&2
  cat "$C256_DIR/main.out" "$C256_DIR/main.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$C256_DIR/main.out"; then
  echo "test: 256 host rejected an action" >&2
  grep 'response_ok=0' "$C256_DIR/main.out" >&2 || true
  exit 1
fi
if grep -Fq "$C256_TOKEN_VALUE" "$C256_DIR/main.out" "$C256_DIR/main.err" \
    "$C256_DIR/svc.out" "$C256_DIR/svc.err"; then
  echo "test: 256 capability token leaked in logs" >&2
  exit 1
fi

node - "$C256_DIR/main.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 256 ' + msg + '\n  tail=' + JSON.stringify(lines.slice(-30))); process.exit(1) }
function one(re, desc) {
  const hits = lines.filter(l => re.test(l))
  if (!hits.length) fail(desc + ' missing ' + re)
  return hits
}
function count(re) { return lines.filter(l => re.test(l)).length }

const sel = one(/^info visual_selection action=select source=pointer reason=drag bytes=[1-9][0-9]* lines=[1-9][0-9]* truncated=0 text="/, 'Code transcript visual selection')
const selBytes = Number(sel[0].match(/ bytes=(\d+)/)[1])
one(/^info visual_selection action=clear reason=text_input$/, 'printable text input clears stale visual selection')
if (count(/^info visual_selection action=clear reason=/) < 1)
  fail('missing visual_selection clear log')
one(new RegExp('^info primary action=publish source=selection .*bytes=' + selBytes + ' .*no_wire=1$'), 'selected text published as PRIMARY')
one(/^info code_new action=open source=key view=view-[0-9]+ .*prompt=code-new /, 'text N opened New Code session prompt')
one(new RegExp('^info host_prompt_paste kind=code-new source=script origin=(own|primary) action=paste ok=1 bytes=' + selBytes + ' inserted=' + selBytes + ' truncated=0 cursor=' + selBytes + '$'), 'code-new title PRIMARY paste')
one(new RegExp('^info pointer_middle action=paste target=prompt source=script view="view-[0-9]+" pane="pane-[0-9]+" .* ok=1 bytes=0 origin=primary reason= no_mutation=0'), 'code-new prompt middle-click paste')
one(/^info host_prompt active=1 kind=code-new .*event=edit$/, 'code-new title text edited by paste')
if (lines.some(l => /^info pointer_middle action=noop .*reason=prompt_noop/.test(l)))
  fail('code-new middle click unexpectedly nooped')
// Stale selection must clear before the new-session prompt opens.
const clearIdx = lines.findIndex(l => l.startsWith('info visual_selection action=clear reason=text_input'))
const openIdx = lines.findIndex(l => /^info code_new action=open source=key /.test(l))
if (clearIdx < 0 || openIdx < 0 || clearIdx > openIdx)
  fail('visual selection clear was not before code-new prompt open')
console.log('  stale selection clear + PRIMARY retention + code-new middle paste assertions PASS')
NODE

echo "test: PASS 256 code-new prompt selection clear and middle-click PRIMARY paste"
