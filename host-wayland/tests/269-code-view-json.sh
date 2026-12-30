#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 269. Bred-style Code message context menu Copy As Markdown / View JSON:
# right-clicking a Code transcript message row offers Copy As Markdown then
# View JSON at the top of the mode block. Copy puts the raw Markdown (hidden
# marks preserved) on the clipboard without switching buffers; View JSON opens
# a transient editable `code-msg-<id>.json` buffer containing the pretty JSON
# message (user or assistant + all message parts), and the scratch buffer/view
# is never persisted to restore or saved as a file.

D269="$TMP/code-view-json"
D269_WORK="$D269/work"
D269_RT="$D269/runtime"
D269_SOCK="$D269_RT/context.sock"
D269_TOKEN="$D269_RT/token"
D269_FIX="$D269/code.events.jsonl"
D269_SECRET="CTX_JSON_SECRET_269_keep"
mkdir -p "$D269_RT" "$D269_WORK"
chmod 700 "$D269_RT"

cat >"$D269_FIX" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"JSON view","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_1","item":{"type":"user","payload":{"text":"user asks JSON"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_1"},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"**assistant text body**"},"created":1700000000001}
{"type":"session.tool.called","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"read","input":{"filePath":"parser.go"}},"created":1700000000002}
{"type":"session.tool.success","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","id":"call_1","name":"read","content":[{"type":"text","text":"tool output body"}],"metadata":{"filePath":"parser.go"}},"created":1700000000002}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
FIX

HOME="$D269" TRICH_SECRET_TOKEN="$D269_SECRET" API_KEY="$D269_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D269_RT" \
  --work "$D269_WORK" --context-id ctx-code-view-json --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D269_FIX" \
  >"$D269/svc.out" 2>"$D269/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D269_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 269 service exited early" >&2
    cat "$D269/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D269_SOCK" ] || {
  echo "test: 269 service socket missing" >&2
  cat "$D269/svc.err" >&2 || true
  exit 1
}

cat >"$D269/script.txt" <<'SCRIPT'
focus ses_main
right-click-at 100 82
context-menu status
context-menu cancel
right-click-at 100 82
context-menu select 0
context-menu activate 0
right-click-at 100 82
context-menu select 1
context-menu activate 1
focus ses_main
right-click-at 100 44
context-menu status
context-menu cancel
right-click-at 100 44
context-menu select 0
context-menu activate 0
right-click-at 100 44
context-menu select 1
context-menu activate 1
focus ses_main
command run code prompt
middle-click-at 400 386
key Escape
SCRIPT

set +e
HOME="$D269" TRICH_SECRET_TOKEN="$D269_SECRET" API_KEY="$D269_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$D269_SOCK" --token-file "$D269_TOKEN" --role edit \
  --work "$D269_WORK" --exit-after-ready --script "$D269/script.txt" \
  --ppm "$D269/final.ppm" --width 800 --height 400 --theme dark \
  --no-syntax >"$D269/out" 2>"$D269/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 269 host exited $rc" >&2
  cat "$D269/out" "$D269/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D269/err" || {
  echo "test: 269 host missing ready stage" >&2
  cat "$D269/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D269/out"; then
  echo "test: 269 host rejected a script step" >&2
  grep 'script_step .*response_ok=0' "$D269/out" >&2 || true
  exit 1
fi
if grep '^info service_response .*ok=0' "$D269/out" | grep -v 'code=conflict' | grep -q .; then
  echo "test: 269 host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D269/out" >&2 || true
  exit 1
fi

D269_DIR="$D269" node - "$D269/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 269 ' + m); process.exit(1) }
function parsed(prefix) {
  const out = []
  for (const l of lines) {
    if (!l.startsWith(prefix)) continue
    const o = {}
    for (const m of l.slice(prefix.length).matchAll(/([A-Za-z_][A-Za-z0-9_]*)=("([^"]*)"|[^ ]*)/g))
      o[m[1]] = m[2].startsWith('"') ? m[3] : m[2]
    out.push(o)
  }
  return out
}
function firstOpenItems() {
  const items = []
  let seen = false
  for (const l of lines) {
    if (l.startsWith('info host_context_menu event=open ')) {
      if (seen) break
      seen = true
      continue
    }
    if (seen && l.startsWith('info host_context_menu_item event=open ')) {
      const o = {}
      for (const m of l.slice('info host_context_menu_item event=open '.length).matchAll(/([A-Za-z_][A-Za-z0-9_]*)=("([^"]*)"|[^ ]*)/g))
        o[m[1]] = m[2].startsWith('"') ? m[3] : m[2]
      items[Number(o.index)] = o
    }
  }
  return items
}
const opens = parsed('info host_context_menu event=open ')
if (opens.length !== 6) fail('open count ' + opens.length)
if (opens.some(o => o.surface !== 'code' || o.target !== 'code' || o.message !== '1'))
  fail('message target metadata mismatch: ' + JSON.stringify(opens))
const items = firstOpenItems()
if (!items[0] || items[0].name !== 'Copy As Markdown' || items[0].cmd !== 'copy message' ||
    items[0].enabled !== '1')
  fail('Copy As Markdown should lead Code message menu: ' + JSON.stringify(items[0]))
if (!items[1] || items[1].name !== 'View JSON' || items[1].cmd !== 'view message json' ||
    items[1].enabled !== '1')
  fail('View JSON should follow Copy As Markdown: ' + JSON.stringify(items[1]))
if (!items[2] || items[2].name !== 'Prompt' || !items[3] || items[3].name !== 'Interrupt')
  fail('message items should precede Prompt/Interrupt: ' + JSON.stringify(items.slice(0, 4)))

const acts = parsed('info host_context_menu event=action ')
if (acts.length !== 4 ||
    acts[0].name !== 'Copy As Markdown' || acts[0].cmd !== 'copy message' || acts[0].ok !== '1' ||
    acts[1].name !== 'View JSON' || acts[1].cmd !== 'view message json' || acts[1].ok !== '1' ||
    acts[2].name !== 'Copy As Markdown' || acts[2].cmd !== 'copy message' || acts[2].ok !== '1' ||
    acts[3].name !== 'View JSON' || acts[3].cmd !== 'view message json' || acts[3].ok !== '1')
  fail('message menu actions missing/out of order: ' + JSON.stringify(acts))

const copies = parsed('info host_code_message_copy ')
if (copies.length !== 2) fail('message copy host logs: ' + JSON.stringify(copies))
if (copies[0].action !== 'copy-markdown' || copies[0].row !== '2' ||
    copies[0].ok !== '1' || copies[0].response_ok !== '1' ||
    copies[0].copy_ok !== '1' || copies[0].bytes !== '23')
  fail('assistant copy markdown log mismatch: ' + JSON.stringify(copies[0]))
if (copies[1].action !== 'copy-markdown' || copies[1].row !== '0' ||
    copies[1].ok !== '1' || copies[1].response_ok !== '1' ||
    copies[1].copy_ok !== '1' || copies[1].bytes !== '14')
  fail('user copy markdown log mismatch: ' + JSON.stringify(copies[1]))
const clips = parsed('info clipboard action=copy-message ')
if (clips.length !== 2 || clips[0].bytes !== '23' || clips[1].bytes !== '14' ||
    clips.some(c => c.ok !== '1'))
  fail('copy markdown clipboard logs mismatch: ' + JSON.stringify(clips))
const sclips = parsed('info service_clipboard ')
if (sclips.length !== 2 || sclips.some(c => c.action !== 'copy-message') ||
    sclips[0].bytes !== '23' || sclips[1].bytes !== '14')
  fail('copy markdown service clipboard logs mismatch: ' + JSON.stringify(sclips))
const prim = parsed('info primary action=publish ').filter(p => p.source === 'copy-message')
if (prim.length !== 2 || prim[0].bytes !== '23' || prim[1].bytes !== '14' ||
    prim.some(p => p.ok !== '1' && !(p.fallback === 'internal' && p.no_wire === '1')))
  fail('copy markdown PRIMARY publish logs mismatch: ' +
       JSON.stringify(lines.filter(l => l.startsWith('info primary action='))))
const mpaste = parsed('info host_prompt_paste ').filter(p => p.source === 'script')
if (mpaste.length !== 1 || mpaste[0].kind !== 'code-prompt' ||
    mpaste[0].origin !== 'own' || mpaste[0].ok !== '1' ||
    mpaste[0].bytes !== '14' || mpaste[0].inserted !== '14')
  fail('middle-click paste after Copy As Markdown mismatch: ' +
       JSON.stringify(lines.filter(l => l.startsWith('info host_prompt_paste ') || l.startsWith('info pointer_middle '))))

const says = parsed('info host_say ')
if (says.filter(s => s.text === 'Copied as markdown').length !== 2)
  fail('copy markdown should use an ordinary host_say message: ' +
       JSON.stringify(lines.filter(l => l.includes('Copied as markdown'))))
if (lines.some(l => l.startsWith('info host_yell ') && l.includes('Copied as markdown')))
  fail('copy markdown must not yell: ' +
       JSON.stringify(lines.filter(l => l.includes('Copied as markdown'))))
const jsons = parsed('info host_code_message_json ')
if (jsons.length !== 2) fail('message json host logs: ' + JSON.stringify(jsons))
if (jsons[0].action !== 'view-json' || jsons[0].row !== '2' ||
    jsons[0].ok !== '1' || jsons[0].response_ok !== '1')
  fail('assistant view json log mismatch: ' + JSON.stringify(jsons[0]))
if (jsons[1].row !== '0' || jsons[1].ok !== '1' || jsons[1].response_ok !== '1')
  fail('user view json log mismatch: ' + JSON.stringify(jsons[1]))

// Activation focused a new editable JSON buffer titled after the message id;
// Copy As Markdown left the Code transcript active.
const allSteps = lines.filter(l => l.startsWith('info script_step ')).map(l => {
  const o = {}
  for (const m of l.matchAll(/([A-Za-z_][A-Za-z0-9_]*)=("([^"]*)"|[^ ]*)/g))
    o[m[1]] = m[2].startsWith('"') ? m[3] : m[2]
  return o
})
if (!allSteps[6] || allSteps[6].active_title !== 'Code: JSON view' ||
    allSteps[6].active_kind !== 'external-stream')
  fail('assistant copy markdown switched buffers: ' + JSON.stringify(allSteps[6]))
if (!allSteps[9] || allSteps[9].active_title !== 'code-msg-1.json' ||
    allSteps[9].active_kind !== 'editable')
  fail('assistant JSON buffer not focused: ' + JSON.stringify(allSteps[9]))
if (!allSteps[16] || allSteps[16].active_title !== 'Code: JSON view' ||
    allSteps[16].active_kind !== 'external-stream')
  fail('user copy markdown switched buffers: ' + JSON.stringify(allSteps[16]))
if (!allSteps[19] ||
    allSteps[19].active_title !== 'code-msg-user_1.json' ||
    allSteps[19].active_kind !== 'editable')
  fail('user JSON buffer not focused: ' + JSON.stringify(allSteps[19]))

const all = lines.join('\n')
const secret = process.env.D269_SECRET || ''
if (secret && all.includes(secret)) fail('token leaked into host logs')
const newAudit = lines.filter(l =>
  l.startsWith('info host_code_message_copy ') ||
  l.startsWith('info clipboard action=copy-message ') ||
  l.startsWith('info service_clipboard ') ||
  l.startsWith('info host_context_menu ') ||
  l.startsWith('info host_context_menu_item '))
if (newAudit.some(l => l.includes('assistant text body') || l.includes('user asks JSON')))
  fail('copied Markdown leaked into new context-menu/copy logs: ' +
       JSON.stringify(newAudit.filter(l => l.includes('assistant text body') || l.includes('user asks JSON')).slice(0, 5)))
NODE

echo "test: PASS 269 Code message context-menu Copy As Markdown/View JSON (assistant/user rows, leading items, clipboard mirror, scratch JSON buffer)"
