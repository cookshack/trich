#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 245. Attention buffer Enter on a tool-error item focuses the owning Code view
# and reveals/selects the actual tool-error row instead of leaving the pane at
# the transcript end; row id targets the detail row and collapsed details open.
A245_DIR="$TMP/attention245"
A245_RT="$A245_DIR/runtime"
A245_WORK="$A245_DIR/work"
A245_SOCK="$A245_RT/context.sock"
A245_TOKEN="$A245_RT/token"
A245_FIXTURE="$A245_DIR/attention.events.jsonl"
A245_STEPS="$A245_DIR/steps"
mkdir -p "$A245_RT" "$A245_WORK" "$A245_STEPS"
chmod 700 "$A245_RT"
printf 'package parser\n' >"$A245_WORK/parser.go"
node - "$A245_FIXTURE" <<'NODE'
const fs = require('fs')
const before = Array.from({ length: 30 }, (_, i) => 'before line ' + i).join('\n')
const after = Array.from({ length: 30 }, (_, i) => 'after line ' + i).join('\n')
const events = [
  { type: 'server.connected', data: {} },
  { type: 'session.created', data: { sessionID: 'ses_main', title: 'Attention focus', agent: 'build' } },
  { type: 'session.execution.started', data: { sessionID: 'ses_main' } },
  { type: 'session.text.ended', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', ordinal: 0, text: before } },
  { type: 'session.tool.called', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', id: 'call_err', name: 'bash', input: { command: 'false' } } },
  { type: 'session.tool.failed', data: { sessionID: 'ses_main', assistantMessageID: 'msg_1', id: 'call_err', name: 'bash', content: [{ type: 'text', text: 'command failed' }], error: { message: 'exit 1' } } },
  { type: 'session.text.ended', data: { sessionID: 'ses_main', assistantMessageID: 'msg_2', ordinal: 0, text: after } },
  { type: 'session.execution.succeeded', data: { sessionID: 'ses_main' } },
]
fs.writeFileSync(process.argv[2], events.map(e => JSON.stringify(e)).join('\n') + '\n')
NODE
"$GO_WRAPPER" --service socket --runtime-dir "$A245_RT" --work "$A245_WORK" \
  --context-id ctx-host-attention245 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$A245_FIXTURE" \
  >"$A245_DIR/svc.out" 2>"$A245_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$A245_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 245 service exited early" >&2
    cat "$A245_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$A245_SOCK" ] || {
  echo "test: 245 socket service did not appear" >&2
  cat "$A245_DIR/svc.err" >&2 || true
  exit 1
}
A245_TOKEN_VALUE=$(cat "$A245_TOKEN")

cat >"$A245_DIR/script.txt" <<'EOF'
key C-x a
attention-buffer select tool-error
key Enter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$A245_SOCK" --token-file "$A245_TOKEN" \
  --role edit --work "$A245_WORK" --no-syntax --exit-after-ready \
  --script "$A245_DIR/script.txt" \
  --ppm-step-dir "$A245_STEPS" --ppm "$A245_DIR/final.ppm" \
  --width 800 --height 400 >"$A245_DIR/host.out" 2>"$A245_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 245 host exited $rc" >&2
  cat "$A245_DIR/host.out" "$A245_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$A245_DIR/host.err" || {
  echo "test: 245 host missing ready stage" >&2
  cat "$A245_DIR/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$A245_DIR/host.out"; then
  echo "test: 245 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$A245_DIR/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$A245_DIR/host.out"; then
  echo "test: 245 host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$A245_DIR/host.out" >&2 || true
  exit 1
fi
node - "$A245_DIR/host.out" "$A245_DIR/final.ppm" <<'NODE'
const fs = require('fs')
const [ outFile, ppmFile ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 245 ' + m); process.exit(1) }
const req = lines.find(l => /^info window_request .* op=attention .*"action":"focus","index":0/.test(l))
if (!req) fail('missing attention focus request: ' + JSON.stringify(lines.filter(l => l.includes('op=attention')).slice(-5)))
if (!lines.some(l => /^info attention_buffer_open ok=1 /.test(l)))
  fail('attention buffer did not open')
if (!lines.some(l => /^info attention_buffer_select .* kind=tool-error /.test(l)))
  fail('tool-error attention item not selected')
if (!lines.some(l => /^info attention_buffer_activate .* kind=tool-error .* ok=1 /.test(l)))
  fail('tool-error attention activation failed')
const rowCursors = lines.filter(l => /^info service_row_cursor /.test(l) &&
  /selection_row_id=part:call_err:tool-error /.test(l))
if (!rowCursors.length)
  fail('attention focus did not select tool-error Code row')
const selectedRows = lines.filter(l => /^info service_row /.test(l) &&
  /row_id=part:call_err:tool-error /.test(l) && /selected=1 /.test(l))
if (!selectedRows.length)
  fail('tool-error row not marked selected after focus')
const rm = selectedRows[selectedRows.length - 1].match(/ row=(-?\d+) /)
if (!rm) fail('selected row log missing row index')
const targetRow = Number(rm[1])
const panes = lines.filter(l => /^info service_pane /.test(l) &&
  / active=1$/.test(l))
if (!panes.length) fail('missing active pane geometry')
const pm = panes[panes.length - 1].match(/first_line=(-?\d+) .*rows=(\d+) .*viewport_row_span=(\d+)/)
if (!pm) fail('missing pane scroll geometry: ' + panes[panes.length - 1])
const first = Number(pm[1]), span = Number(pm[3])
if (!(first <= targetRow && targetRow < first + span))
  fail('tool-error row ' + targetRow + ' not visible in pane first_line=' + first + ' span=' + span)
if (!(first < targetRow))
  fail('pane did not reveal error row above first_line/follow-bottom: first=' +
       first + ' row=' + targetRow)
const d = fs.readFileSync(ppmFile)
if (d.toString('ascii', 0, 2) !== 'P6') fail('bad PPM')
console.log('  attention tool-error Enter reveals Code row PASS')
NODE

if grep -Fq "$A245_TOKEN_VALUE" "$A245_DIR"/*.out "$A245_DIR"/*.err \
   "$A245_DIR"/svc.* 2>/dev/null; then
  echo "test: 245 capability token leaked" >&2
  exit 1
fi
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' |
  node "$AGENT_CLI" --socket "$A245_SOCK" --token-file "$A245_TOKEN" \
    --role command --session ses_a245_quit \
    >"$A245_DIR/quit.out" 2>"$A245_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 245 service quit exit want 0 got $rc" >&2
  cat "$A245_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$A245_SOCK" ] && [ ! -e "$A245_TOKEN" ] || {
  echo "test: 245 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 245 attention Enter focuses and reveals tool-error Code row"
