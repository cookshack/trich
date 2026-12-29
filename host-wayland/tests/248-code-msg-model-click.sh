#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 248. A Code transcript metadata model label is clickable like Bred's
# `.code-msg-model[data-run="set code model"]`: clicking the assistant
# model+variant label opens the existing provider -> model -> variant picker
# for that Code session, without selecting the row. Cancel leaves the
# selection untouched; submit switches the session model and redraws the
# metadata/status. Timestamp metadata stays date-hover/select-only.
C248_DIR="$TMP/code248"
C248_RUNTIME="$C248_DIR/runtime"
C248_WORK="$C248_DIR/work"
C248_SOCK="$C248_RUNTIME/context.sock"
C248_TOKEN="$C248_RUNTIME/token"
C248_FIXTURE="$C248_DIR/code-meta.events.jsonl"
mkdir -p "$C248_RUNTIME" "$C248_WORK"
chmod 700 "$C248_RUNTIME"
printf 'package parser\n' >"$C248_WORK/parser.go"
cat >"$C248_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Meta model click","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":"Fix the parser bug"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}
{"type":"session.model.selected","data":{"sessionID":"ses_main","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Assistant reply"}}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX
( cd "$C248_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$C248_DIR/workspace.before"

"$GO_WRAPPER" --service socket --runtime-dir "$C248_RUNTIME" \
  --work "$C248_WORK" --context-id ctx-host-code248 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C248_FIXTURE" \
  >"$C248_DIR/svc.out" 2>"$C248_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C248_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 248 service exited early" >&2
    cat "$C248_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C248_SOCK" ] || {
  echo "test: 248 service socket missing" >&2
  cat "$C248_DIR/svc.err" >&2 || true
  exit 1
}
C248_TOKEN_VALUE=$(cat "$C248_TOKEN")
cat >"$C248_DIR/probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C248_SOCK" --token-file "$C248_TOKEN" --role edit \
  --exit-after-ready --script "$C248_DIR/probe.txt" \
  --ppm "$C248_DIR/probe.ppm" --width 800 --height 400 --no-syntax \
  >"$C248_DIR/probe.out" 2>"$C248_DIR/probe.err"
prc=$?
set -e
if [ "$prc" -ne 0 ]; then
  echo "test: 248 probe host exited $prc" >&2
  cat "$C248_DIR/probe.out" "$C248_DIR/probe.err" >&2 || true
  exit 1
fi
C248_TOKEN_VALUE="$C248_TOKEN_VALUE" node - "$C248_DIR/probe.out" \
  "$C248_DIR/script.txt" "$C248_DIR/geom.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('248 probe missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('248 probe missing active pane geometry')
const px = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const mlm = text.match(/^info host_modeline .* row_h=(\d+)/m)
const mlExtra = mlm ? Math.max(0, Number(mlm[1]) - lineH) : 0
const contentTopY = top + (py + hasChrome) * lineH + mlExtra
const margin = 8 * scale
const textX0 = margin + px * cell + 13 * scale
const textX1 = margin + (px + pcols) * cell
const metaScale = 0.9
const dateW = 8 * cell * metaScale
const rowY = (row) => (contentTopY + (row + 0.5) * lineH) / scale
const physX = (x) => x / scale
const f = (n) => n.toFixed(3)
const assistantDate = physX(textX0 + dateW * 0.5)
const modelStart = textX0 + dateW + 2 * cell
const assistantModel = physX(modelStart + 4 * cell)
const y = f(rowY(3))
const textY = f(rowY(2))
fs.writeFileSync(process.argv[3], [
  'focus ses_main',
  'pointer-move 10 10',
  'pointer-move ' + f(assistantModel) + ' ' + textY,
  'pointer-down ' + f(assistantModel) + ' ' + textY,
  'pointer-up ' + f(assistantModel) + ' ' + textY,
  'pointer-move ' + f(assistantModel) + ' ' + y,
  'pointer-down ' + f(assistantModel) + ' ' + y,
  'pointer-up ' + f(assistantModel) + ' ' + y,
  'key Escape',
  'pointer-move ' + f(assistantDate) + ' ' + y,
  'pointer-down ' + f(assistantDate) + ' ' + y,
  'pointer-up ' + f(assistantDate) + ' ' + y,
  'pointer-move ' + f(assistantModel) + ' ' + y,
  'pointer-down ' + f(assistantModel) + ' ' + y,
  'pointer-up ' + f(assistantModel) + ' ' + y,
  'key Up',
  'key Enter',
  'key Enter',
  'key Enter',
].join('\n') + '\n')
fs.writeFileSync(process.argv[4],
  'date=' + f(assistantDate) + ' model=' + f(assistantModel) +
  ' y=' + y + ' textX1=' + f(physX(textX1)) + '\n')
NODE

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C248_SOCK" --token-file "$C248_TOKEN" --role edit \
  --exit-after-ready --script "$C248_DIR/script.txt" \
  --ppm "$C248_DIR/main.ppm" --width 800 --height 400 --no-syntax \
  >"$C248_DIR/main.out" 2>"$C248_DIR/main.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 248 host exited $rc" >&2
  cat "$C248_DIR/main.out" "$C248_DIR/main.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$C248_DIR/main.out"; then
  echo "test: 248 host rejected an action" >&2
  grep 'response_ok=0' "$C248_DIR/main.out" >&2 || true
  exit 1
fi
if grep -Fq "$C248_TOKEN_VALUE" "$C248_DIR/main.out" "$C248_DIR/main.err" \
    "$C248_DIR/svc.out" "$C248_DIR/svc.err"; then
  echo "test: 248 capability token leaked in logs" >&2
  exit 1
fi

node - "$C248_DIR/main.out" "$C248_DIR/geom.txt" <<'NODE'
const fs = require('fs')
const [ outFile, geomFile ] = process.argv.slice(2)
const geom = fs.readFileSync(geomFile, 'utf8').trim()
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(msg) { console.error('test: 248 ' + msg + '\n  geom=' + geom); process.exit(1) }
function count(re) { return lines.filter(l => re.test(l)).length }
function one(re, desc) {
  const hits = lines.filter(l => re.test(l))
  if (!hits.length) fail(desc + ' missing ' + re + '\n  tail=' + JSON.stringify(lines.slice(-12)))
  return hits
}
if (count(/^info code_pointer action=activate .* row=3 .* op="model" /) !== 2)
  fail('expected exactly two metadata model activations (cancel + submit)')
if (lines.some(l => /^info code_pointer action=activate /.test(l) &&
    / op="model" /.test(l) && !/ row=3 /.test(l)))
  fail('ordinary transcript row opened the model picker')
if (count(/^info code_picker kind=code-model-picker stage=provider selection=1 count=2 selection_id=anthropic .* event=open$/) !== 2)
  fail('expected two model picker opens at the current anthropic provider; picker=' +
       JSON.stringify(lines.filter(l => /^info code_picker /.test(l))))
if (count(/^info host_prompt_result kind=code-model-picker action=cancel ok=1 result=cancel no_mutation=1/) !== 1)
  fail('expected one picker cancel without mutation')
if (count(/^info host_code_config action=model .* session=ses_main .* ok=1 response_ok=1 /) !== 1)
  fail('expected exactly one session model switch request (date click/cancel must not switch)')
if (count(/^info code_pointer action=select .* row=3 .* click=1 /) !== 1)
  fail('only the timestamp click should select the metadata row')
one(/^info code_picker kind=code-model-picker stage=provider selection=0 count=2 selection_id=openai .* event=edit$/,
  'picker provider move to openai')
one(/^info code_picker kind=code-model-picker stage=model selection=0 count=1 selection_id=gpt-5 .* event=edit$/,
  'picker model gpt-5')
one(/^info code_picker kind=code-model-picker stage=variant selection=0 count=3 selection_id=low .* event=edit$/,
  'picker variant low')
one(/^info host_prompt_result kind=code-model-picker action=submit provider=openai model=gpt-5 variant=low ok=1 response_ok=1 code=\s*$/,
  'picker submit openai/gpt-5 low')
one(/^info host_code_config action=model provider=openai model=gpt-5 variant=low session=ses_main source=prompt mode=code ok=1 response_ok=1 code= no_mutation=0$/,
  'code-config model switch')
one(/^info host_status text="status: Code: Meta model click  ses_main  idle  agent=build  model=openai\/gpt-5  variant=low"/,
  'status refreshed to openai/gpt-5 low')
NODE

( cd "$C248_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$C248_DIR/workspace.after"
if ! cmp -s "$C248_DIR/workspace.before" "$C248_DIR/workspace.after"; then
  echo "test: 248 workspace mutated" >&2
  diff -u "$C248_DIR/workspace.before" "$C248_DIR/workspace.after" >&2 || true
  exit 1
fi

echo "test: PASS 248 Code metadata model label click opens/stays scoped on the session picker"
