#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 288. Toggling Code tool details must not reveal an unrelated selected row in
# windowed view: the viewport stays at the clicked panel instead of jumping.
D="$TMP/code288"
RT="$D/runtime"
WORK="$D/work"
SOCK="$RT/context.sock"
TOKEN="$RT/token"
FIX="$D/toggle.events.jsonl"
STEPS="$D/steps"
mkdir -p "$RT" "$WORK" "$STEPS"
chmod 700 "$RT"

node - "$FIX" <<'NODE'
const fs = require('fs')
const out = Array.from({ length: 10 }, (_, i) => 'tool out ' + i).join('\n')
const msg = Array.from({ length: 40 }, (_, i) => 'assistant line ' + i).join('\n')
const ev = [
  { type: 'server.connected', data: {} },
  { type: 'session.created', data: { sessionID: 'ses_main', title: 'Toggle scroll', agent: 'build' } },
  { type: 'session.inbox.enqueued', data: { sessionID: 'ses_main', inboxID: 'inbox_1', item: { type: 'user', payload: { text: 'hello' } } }, created: 1700000000000 },
  { type: 'session.inbox.delivered', data: { sessionID: 'ses_main', inboxID: 'inbox_1' }, created: 1700000000000 },
  { type: 'session.text.started', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', ordinal: 0 }, created: 1700000000000 },
  { type: 'session.text.ended', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', ordinal: 0, text: 'ok' }, created: 1700000000000 },
  { type: 'session.tool.input.started', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', id: 'call_1', name: 'bash' }, created: 1700000000000 },
  { type: 'session.tool.called', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', id: 'call_1', name: 'bash', input: { command: 'echo hi' } }, created: 1700000000000 },
  { type: 'session.tool.success', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', id: 'call_1', name: 'bash', content: [{ type: 'text', text: out }] }, created: 1700000000000 },
  { type: 'session.text.started', data: { sessionID: 'ses_main', assistantMessageID: 'msg_2', ordinal: 0 }, created: 1700000000000 },
  { type: 'session.text.ended', data: { sessionID: 'ses_main', assistantMessageID: 'msg_2', ordinal: 0, text: msg }, created: 1700000000000 },
  { type: 'session.idle', data: { sessionID: 'ses_main' } },
]
fs.writeFileSync(process.argv[2], ev.map(e => JSON.stringify(e)).join('\n') + '\n')
NODE

"$GO_WRAPPER" --service socket --runtime-dir "$RT" --work "$WORK" \
  --context-id ctx-host-code288 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$FIX" >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 288 service exited early" >&2
    cat "$D/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || { echo "test: 288 service socket missing" >&2; cat "$D/svc.err" >&2 || true; exit 1; }
TOKEN_VALUE=$(cat "$TOKEN")

cat >"$D/probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --windowed-view --socket "$SOCK" --token-file "$TOKEN" --role edit \
  --exit-after-ready --script "$D/probe.txt" --ppm "$D/probe.ppm" \
  --width 800 --height 400 --no-syntax >"$D/probe.out" 2>"$D/probe.err"
prc=$?
set -e
[ "$prc" -eq 0 ] || { echo "test: 288 probe exited $prc" >&2; cat "$D/probe.out" "$D/probe.err" >&2 || true; exit 1; }

node - "$D/probe.out" "$D/script.txt" <<'NODE'
const fs = require('fs')
const [outFile, scriptFile] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+)/m)
if (!vp) throw new Error('288 missing viewport')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5]), top = Number(vp[6])
const panes = [...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm)]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('288 missing active pane')
const px = Number(p[1]), py = Number(p[2]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const textX0 = px * cell + 21 * scale
const arrowX = ((textX0 + 0.5 * cell) / scale).toFixed(3)
const rowY = r => ((top + (py + hasChrome + r + 0.5) * lineH) / scale).toFixed(3)
fs.writeFileSync(scriptFile, [
  'focus ses_main',
  'pointer-move 10 10',
  'code-row select index 40',
  'scroll -999',
  'click-at ' + arrowX + ' ' + rowY(4),
  'click-at ' + arrowX + ' ' + rowY(4),
].join('\n') + '\n')
NODE

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --windowed-view --socket "$SOCK" --token-file "$TOKEN" --role edit \
  --exit-after-ready --script "$D/script.txt" \
  --ppm-step-dir "$STEPS" --ppm "$D/final.ppm" --width 800 --height 400 \
  --no-syntax >"$D/host.out" 2>"$D/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 288 host exited $rc" >&2
  cat "$D/host.out" "$D/host.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$D/host.out"; then
  echo "test: 288 host rejected script" >&2
  grep 'script_step .*response_ok=0' "$D/host.out" >&2 || true
  exit 1
fi
node - "$D/host.out" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const lines = text.split('\n')
const fail = msg => { console.error('test: 288 ' + msg); process.exit(1) }
const toggles = lines.filter(l => /^info code_pointer action=toggle .* row=4 .* op="toggle-details"/.test(l))
if (toggles.length !== 2) fail('expected 2 toggle-details clicks, got ' + toggles.length)
if (lines.some(l => /^info service_reveal kind=code /.test(l)))
  fail('toggle-details revealed a stale selected row: ' + lines.find(l => /^info service_reveal kind=code /.test(l)))
const layout = lines.filter(l => /^info service_layout /.test(l)).pop()
if (!layout || !/ scroll_y=0 /.test(layout))
  fail('viewport did not stay at top after toggle: ' + layout)
console.log('  Code toggle preserves scroll without revealing stale selection PASS')
NODE
if grep -Fq "$TOKEN_VALUE" "$D"/*.out "$D"/*.err "$D"/svc.* 2>/dev/null; then
  echo "test: 288 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" \
    --role command --session ses_c288_quit >/dev/null 2>&1 || true
set +e
wait "$SVC_PID"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: 288 service quit exit want 0 got $rc" >&2; cat "$D/svc.err" >&2 || true; exit 1; }
echo "test: PASS 288 Code toggle preserves scroll without revealing stale selection"
