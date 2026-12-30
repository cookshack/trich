#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 265. The centered model+variant label on the Code under-bar status row is
# clickable like the transcript metadata model label: hovering shows the
# `set code model` command overlay and hand cursor, clicking opens the
# provider -> model -> variant picker for that Code session without selecting
# the status row, cancel leaves state untouched, and submit switches the
# session model and refreshes both metadata/status. Dragging across the label
# still performs visual text selection (covered by 203).
C265_DIR="$TMP/code265"
C265_RUNTIME="$C265_DIR/runtime"
C265_WORK="$C265_DIR/work"
C265_SOCK="$C265_RUNTIME/context.sock"
C265_TOKEN="$C265_RUNTIME/token"
C265_FIXTURE="$C265_DIR/code-meta.events.jsonl"
mkdir -p "$C265_RUNTIME" "$C265_WORK"
chmod 700 "$C265_RUNTIME"
printf 'package parser\n' >"$C265_WORK/parser.go"
cat >"$C265_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Status model click","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":"Fix the parser bug"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}
{"type":"session.model.selected","data":{"sessionID":"ses_main","model":{"id":"claude-sonnet-4","providerID":"anthropic","variant":"high"}}}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Assistant reply"}}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX
( cd "$C265_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$C265_DIR/workspace.before"

"$GO_WRAPPER" --service socket --runtime-dir "$C265_RUNTIME" \
  --work "$C265_WORK" --context-id ctx-host-code265 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C265_FIXTURE" \
  >"$C265_DIR/svc.out" 2>"$C265_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C265_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 265 service exited early" >&2
    cat "$C265_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C265_SOCK" ] || {
  echo "test: 265 service socket missing" >&2
  cat "$C265_DIR/svc.err" >&2 || true
  exit 1
}
C265_TOKEN_VALUE=$(cat "$C265_TOKEN")
cat >"$C265_DIR/probe.txt" <<'EOS'
focus ses_main
pointer-move 10 10
EOS

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C265_SOCK" --token-file "$C265_TOKEN" --role edit \
  --exit-after-ready --script "$C265_DIR/probe.txt" \
  --ppm "$C265_DIR/probe.ppm" --width 800 --height 400 --no-syntax \
  >"$C265_DIR/probe.out" 2>"$C265_DIR/probe.err"
prc=$?
set -e
if [ "$prc" -ne 0 ]; then
  echo "test: 265 probe host exited $prc" >&2
  cat "$C265_DIR/probe.out" "$C265_DIR/probe.err" >&2 || true
  exit 1
fi
C265_TOKEN_VALUE="$C265_TOKEN_VALUE" node - "$C265_DIR/probe.out" \
  "$C265_DIR/script.txt" "$C265_DIR/geom.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('265 probe missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const p = panes.find(x => x[8] === '1') || panes[panes.length - 1]
if (!p) throw new Error('265 probe missing active pane geometry')
const px = Number(p[1]), py = Number(p[2]), pcols = Number(p[3]), prows = Number(p[4]), vprows = Number(p[6])
const hasChrome = prows > 1 && vprows < prows ? 1 : 0
const mlm = text.match(/^info host_modeline .* row_h=(\d+)/m)
const mlExtra = mlm ? Math.max(0, Number(mlm[1]) - lineH) : 0
const contentTopY = top + (py + hasChrome) * lineH + mlExtra
const margin = 0 * scale
const textX0 = margin + px * cell + 21 * scale
const textX1 = margin + (px + pcols) * cell
const x0PxS = Math.round(margin + px * cell)
// One user turn + one assistant reply: user, user-meta, text, text-meta,
// then the under-bar status row at index 4.
const statusRow = 4
const statusModelX0S = Math.round(x0PxS + (textX1 - x0PxS) / 2 - 10 * cell)
const statusModelX1S = Math.round(statusModelX0S + 20 * cell)
const statusModelX = (statusModelX0S + 10 * cell) / scale
const statusLeftX = (x0PxS + 2 * cell) / scale
const statusY = (contentTopY + (statusRow + 0.5) * lineH) / scale
const f = (n) => n.toFixed(3)
fs.writeFileSync(process.argv[3], [
  'focus ses_main',
  'pointer-move 10 10',
  'pointer-move ' + f(statusModelX) + ' ' + f(statusY),
  'cursor-probe ' + f(statusModelX) + ' ' + f(statusY),
  'pointer-down ' + f(statusModelX) + ' ' + f(statusY),
  'pointer-up ' + f(statusModelX) + ' ' + f(statusY),
  'key Escape',
  'pointer-move ' + f(statusLeftX) + ' ' + f(statusY),
  'pointer-move ' + f(statusModelX) + ' ' + f(statusY),
  'pointer-down ' + f(statusModelX) + ' ' + f(statusY),
  'pointer-up ' + f(statusModelX) + ' ' + f(statusY),
  'key Up',
  'key Enter',
  'key Enter',
  'key Enter',
].join('\n') + '\n')
fs.writeFileSync(process.argv[4],
  'statusModelX=' + f(statusModelX) + ' statusY=' + f(statusY) +
  ' statusLeftX=' + f(statusLeftX) +
  ' statusModelX0=' + statusModelX0S + ' statusModelX1=' + statusModelX1S +
  ' textX0=' + f(textX0) + ' textX1=' + f(textX1) + '\n')
NODE

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C265_SOCK" --token-file "$C265_TOKEN" --role edit \
  --exit-after-ready --script "$C265_DIR/script.txt" \
  --ppm "$C265_DIR/main.ppm" --width 800 --height 400 --no-syntax \
  >"$C265_DIR/main.out" 2>"$C265_DIR/main.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 265 host exited $rc" >&2
  cat "$C265_DIR/main.out" "$C265_DIR/main.err" >&2 || true
  exit 1
fi
if grep -q 'response_ok=0' "$C265_DIR/main.out"; then
  echo "test: 265 host rejected an action" >&2
  grep 'response_ok=0' "$C265_DIR/main.out" >&2 || true
  exit 1
fi
if grep -Fq "$C265_TOKEN_VALUE" "$C265_DIR/main.out" "$C265_DIR/main.err" \
    "$C265_DIR/svc.out" "$C265_DIR/svc.err"; then
  echo "test: 265 capability token leaked in logs" >&2
  exit 1
fi

node - "$C265_DIR/main.out" "$C265_DIR/geom.txt" <<'NODE'
const fs = require('fs')
const [ outFile, geomFile ] = process.argv.slice(2)
const geom = fs.readFileSync(geomFile, 'utf8').trim()
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(msg) { console.error('test: 265 ' + msg + '\n  geom=' + geom); process.exit(1) }
function count(re) { return lines.filter(l => re.test(l)).length }
function one(re, desc) {
  const hits = lines.filter(l => re.test(l))
  if (!hits.length) fail(desc + ' missing ' + re + '\n  tail=' + JSON.stringify(lines.slice(-16)))
  return hits
}
one(/^info host_tooltip visible=1 kind=command text="set code model" /,
  'status model hover command tooltip')
one(/^info host_cursor kind=pointer .* source=probe /,
  'status model hover pointer cursor')
if (count(/^info code_pointer action=activate .* row=4 .* op="model" /) !== 2)
  fail('expected exactly two status-row model activations (cancel + submit)')
if (lines.some(l => /^info code_pointer action=select /.test(l)))
  fail('status model click unexpectedly selected a Code row')
if (lines.some(l => /^info code_pointer action=activate /.test(l) &&
    / op="model" /.test(l) && !/ row=4 /.test(l)))
  fail('only the status-row model label should activate the picker')
if (count(/^info code_picker kind=code-model-picker stage=provider selection=1 count=2 selection_id=anthropic .* event=open$/) !== 2)
  fail('expected two model picker opens at the current anthropic provider; picker=' +
       JSON.stringify(lines.filter(l => /^info code_picker /.test(l))))
if (count(/^info host_prompt_result kind=code-model-picker action=cancel ok=1 result=cancel no_mutation=1/) !== 1)
  fail('expected one picker cancel without mutation')
if (count(/^info host_code_config action=model .* session=ses_main .* ok=1 response_ok=1 /) !== 1)
  fail('expected exactly one session model switch request')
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
one(/^info host_status text="status: Code: Status model click  ses_main  idle  agent=build  model=openai\/gpt-5  variant=low"/,
  'status refreshed to openai/gpt-5 low')
NODE

( cd "$C265_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
  sha256sum "$f"
done ) >"$C265_DIR/workspace.after"
if ! cmp -s "$C265_DIR/workspace.before" "$C265_DIR/workspace.after"; then
  echo "test: 265 workspace mutated" >&2
  diff -u "$C265_DIR/workspace.before" "$C265_DIR/workspace.after" >&2 || true
  exit 1
fi

echo "test: PASS 265 Code under-bar status model label click opens/stays scoped on the session picker"
