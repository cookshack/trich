#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 266. Bred-style Code-buffer context menu run actions: right-clicking a Code
# transcript row adds Run This Line, and clicking a rendered fenced code block
# or inline backtick keeps Run This Code, while a plain row only offers line
# actions. The clicked line/code runs through shell-run with the Code view cwd,
# other-pane placement splits and refocuses, and the Code prompt input is also
# an editable run target (run line extracts the prompt text). Direct key
# run-line dispatch on a Code view remains a context mismatch.

D266="$TMP/code-context-run"
D266_WORK="$D266/work"
D266_RT="$D266/runtime"
D266_SOCK="$D266_RT/context.sock"
D266_TOKEN="$D266_RT/token"
D266_FIX="$D266/code.events.jsonl"
D266_SECRET="CTX_RUN_SECRET_266_keep"
mkdir -p "$D266_RT" "$D266_WORK"
chmod 700 "$D266_RT"

cat >"$D266_FIX" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Run context","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"inbox_1","item":{"type":"user","payload":{"text":"user line"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"inbox_1"},"created":1700000000000}
{"type":"session.text.started","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0}}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"Here:\n\n```sh\nprintf 'CTX_CODE_OK\\n' > ctx-code.marker\nprintf 'CTX_LINE_OK\\n' > ctx-line.marker\n```\n\nRun `printf 'CTX_INLINE_OK\\n' > ctx-inline.marker` now.\n\nprintf 'CTX_PLAIN_OK\\n' > ctx-plain.marker\n"},"created":1700000000000}
{"type":"session.idle","data":{"sessionID":"ses_main"}}
FIX

HOME="$D266" TRICH_SECRET_TOKEN="$D266_SECRET" API_KEY="$D266_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D266_RT" \
  --work "$D266_WORK" --context-id ctx-code-context-run --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D266_FIX" \
  >"$D266/svc.out" 2>"$D266/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D266_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 266 service exited early" >&2
    cat "$D266/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D266_SOCK" ] || {
  echo "test: 266 service socket missing" >&2
  cat "$D266/svc.err" >&2 || true
  exit 1
}

run266_host() {
  h_name=$1
  h_script=$2
  shift 2
  set +e
  HOME="$D266" TRICH_SECRET_TOKEN="$D266_SECRET" API_KEY="$D266_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$D266_SOCK" --token-file "$D266_TOKEN" --role edit \
    --work "$D266_WORK" --exit-after-ready --script "$h_script" \
    --ppm "$D266/$h_name.ppm" --width 800 --height 400 --theme dark \
    --no-syntax "$@" >"$D266/$h_name.out" 2>"$D266/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 266 host $h_name exited $h_rc" >&2
    cat "$D266/$h_name.out" "$D266/$h_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D266/$h_name.err" || {
    echo "test: 266 host $h_name missing ready stage" >&2
    cat "$D266/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D266/$h_name.out"; then
    echo "test: 266 host $h_name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$D266/$h_name.out" >&2 || true
    exit 1
  fi
  if grep '^info service_response .*ok=0' "$D266/$h_name.out" | grep -v 'code=conflict' | grep -q .; then
    echo "test: 266 host $h_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$D266/$h_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D266/transcript.script" <<'SCRIPT'
focus ses_main
right-click-at 100 120
context-menu status
context-menu cancel
right-click-at 100 120
context-menu select 6
context-menu activate 6
shell-wait 5000
focus ses_main
right-click-at 100 177
context-menu status
context-menu cancel
right-click-at 100 177
context-menu select 6
context-menu activate 6
shell-wait 5000
focus ses_main
right-click-at 100 215
context-menu status
context-menu cancel
right-click-at 100 215
context-menu select 4
context-menu activate 4
shell-wait 5000
SCRIPT
run266_host transcript "$D266/transcript.script"

cat >"$D266/prompt.script" <<'SCRIPT'
focus ses_main
key Enter
text echo CTX_PROMPT_LINE_OK > ctx-prompt-line.marker
right-click-at 100 294
context-menu status
context-menu select 2
context-menu activate 2
shell-wait 5000
SCRIPT
run266_host prompt "$D266/prompt.script"

cat >"$D266/promptcode.script" <<'SCRIPT'
focus ses_main
key Escape
key Enter
key C-a
key C-k
text echo `echo CTX_PROMPT_CODE_OK > ctx-prompt-code.marker`
right-click-at 100 294
context-menu status
context-menu select 4
context-menu activate 4
shell-wait 5000
SCRIPT
run266_host promptcode "$D266/promptcode.script"

cat >"$D266/otherpane.script" <<'SCRIPT'
focus ses_main
right-click-at 100 120
context-menu select 7
context-menu activate 7
SCRIPT
run266_host otherpane "$D266/otherpane.script"

for m in ctx-code:CTX_CODE_OK ctx-line:CTX_LINE_OK ctx-inline:CTX_INLINE_OK \
         ctx-plain:CTX_PLAIN_OK ctx-prompt-line:CTX_PROMPT_LINE_OK \
         ctx-prompt-code:CTX_PROMPT_CODE_OK; do
  f=${m%%:*}
  want=${m#*:}
  w=0
  while [ ! -f "$D266_WORK/$f.marker" ] && [ "$w" -lt 200 ]; do
    sleep 0.02
    w=$((w + 1))
  done
  if ! grep -q "$want" "$D266_WORK/$f.marker" 2>/dev/null; then
    echo "test: 266 marker $f missing $want" >&2
    cat "$D266/transcript.out" "$D266/prompt.out" "$D266/otherpane.out" >&2 || true
    exit 1
  fi
done

D266_DIR="$D266" node - "$D266/transcript.out" "$D266/prompt.out" "$D266/promptcode.out" "$D266/otherpane.out" <<'NODE'
const fs = require('fs')
const [txFile, prFile, pcFile, opFile] = process.argv.slice(2)
function fail(m) { console.error('test: 266 ' + m); process.exit(1) }
function linesOf(f) { return fs.readFileSync(f, 'utf8').split('\n') }
function parsed(lines, prefix) {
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
function firstOpenItems(lines) {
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
const tx = linesOf(txFile)
const opens = parsed(tx, 'info host_context_menu event=open ')
if (opens.length !== 6) fail('transcript open count ' + opens.length)
if (opens.some(o => o.surface !== 'code' || o.target !== 'code')) fail('transcript open not Code target')
const codeOpen = opens[0]
if (codeOpen.click_line !== '4' || codeOpen.code_at_click !== '1') fail('fenced row click mapping ' + JSON.stringify(codeOpen))
if (codeOpen.items !== '17') fail('fenced row should have line+code items, got ' + codeOpen.items)
const inlineOpen = opens[2]
if (inlineOpen.click_line !== '7' || inlineOpen.code_at_click !== '1') fail('inline row click mapping ' + JSON.stringify(inlineOpen))
const plainOpen = opens[4]
if (plainOpen.click_line !== '9' || plainOpen.code_at_click !== '0') fail('plain row click mapping ' + JSON.stringify(plainOpen))
if (plainOpen.items !== '15') fail('plain row should have line-only items, got ' + plainOpen.items)

// Mode-specific items lead the Code menu: message Copy/View, then Prompt/
// Interrupt and the run actions before generic icons/clipboard/spell.
const firstItems = firstOpenItems(tx)
const wantFirst = [
  [ 0, 'Copy As Markdown', 'copy message' ],
  [ 1, 'View JSON', 'view message json' ],
  [ 2, 'Prompt', 'code prompt' ],
  [ 3, 'Interrupt', 'code interrupt' ],
  [ 4, 'Run This Line In Shell', 'run this line' ],
  [ 5, 'Run This Line In Other Pane', 'run this line in other pane' ],
  [ 6, 'Run This Code In Shell', 'run this code in shell' ],
  [ 7, 'Run This Code In Other Pane', 'run this code in other pane' ],
  [ 9, '⋀', 'parent' ],
  [ 10, '⟱', 'bury' ],
  [ 12, 'Cut', 'cut' ],
  [ 13, 'Copy', 'copy' ],
  [ 14, 'Paste', 'paste' ],
  [ 16, 'Spell Check Word', 'spell check word at click' ]
]
for (const [ idx, name, cmd ] of wantFirst) {
  if (!firstItems[idx] || firstItems[idx].name !== name || firstItems[idx].cmd !== cmd)
    fail('Code menu mode-first order mismatch at index ' + idx + ': ' + JSON.stringify(firstItems[idx]))
}
const pfirst = firstOpenItems(linesOf(prFile))
if (!pfirst[0] || pfirst[0].name !== 'Prompt' || pfirst[1].name !== 'Interrupt' ||
    pfirst[2].name !== 'Run This Line In Shell' || pfirst[3].name !== 'Run This Line In Other Pane')
  fail('prompt menu mode-first order mismatch: ' + JSON.stringify(pfirst.slice(0, 4)))
if (pfirst.some(i => i && (i.cmd === 'copy message' || i.cmd === 'view message json')))
  fail('prompt menu must not offer Code message Copy/View items: ' + JSON.stringify(pfirst))

const oddItems = parsed(tx, 'info host_context_menu_item event=open ')
if (!oddItems.some(i => i.name === 'Run This Line In Shell' && i.enabled === '1')) fail('run line item missing')
if (!oddItems.some(i => i.cmd === 'run this line in other pane' && i.enabled === '1')) fail('other-pane line item missing')
if (!oddItems.some(i => i.name === 'Run This Code In Shell' && i.cmd === 'run this code in shell' && i.enabled === '1')) fail('run code item missing')
if (!oddItems.some(i => i.name === 'Run This Code In Other Pane' && i.cmd === 'run this code in other pane' && i.enabled === '1')) fail('other-pane code item missing')

const runs = parsed(tx, 'info host_runline ')
if (runs.length !== 3) fail('expected 3 transcript run actions, got ' + runs.length)
if (runs[0].command_source !== 'code' || runs[0].line !== '4' || runs[0].col !== '9') fail('fenced code run log ' + JSON.stringify(runs[0]))
if (runs[0].ok !== '1' || runs[0].response_ok !== '1') fail('fenced code run failed ' + JSON.stringify(runs[0]))
if (runs[1].command_source !== 'code' || runs[1].line !== '7') fail('inline code run log ' + JSON.stringify(runs[1]))
if (runs[2].command_source !== 'line' || runs[2].line !== '9' || runs[2].col !== '-1') fail('plain line run log ' + JSON.stringify(runs[2]))
const opLines = linesOf(opFile)
const opRuns = parsed(opLines, 'info host_runline ')
if (!opRuns.length || opRuns[0].command_source !== 'code' ||
    opRuns[0].other_pane !== '1' || opRuns[0].split_ok !== '1')
  fail('other pane code run log ' + JSON.stringify(opRuns))
if (!opLines.some(l => /^info service_layout .*panes=2 /.test(l))) fail('other-pane run did not split pane')

const pcLines = linesOf(pcFile)
const pcOpens = parsed(pcLines, 'info host_context_menu event=open ')
if (!pcOpens.length) fail('prompt code open missing')
if (pcOpens[0].target !== 'code-prompt' || pcOpens[0].code_at_click !== '1' ||
    pcOpens[0].items !== '15')
  fail('prompt inline code menu mismatch ' + JSON.stringify(pcOpens[0]))
const pcRuns = parsed(pcLines, 'info host_runline ')
if (!pcRuns.length || pcRuns[0].command_source !== 'prompt-code' ||
    pcRuns[0].ok !== '1' || pcRuns[0].response_ok !== '1')
  fail('prompt code run log mismatch ' + JSON.stringify(pcRuns))

const all = tx.join('\n') + '\n' + fs.readFileSync(prFile, 'utf8') + '\n' +
  pcLines.join('\n') + '\n' + opLines.join('\n')
const secret = process.env.D266_SECRET || ''
const audit = all.split('\n').filter(l =>
  l.startsWith('info host_context_menu ') || l.startsWith('info host_context_menu_item ') ||
  l.startsWith('info host_runline ') || l.startsWith('info host_context_prompt_run '))
if (audit.some(l => l.includes('CTX_CODE_OK') || l.includes('CTX_INLINE_OK') ||
    l.includes('CTX_PLAIN_OK') || l.includes('CTX_PROMPT_LINE_OK') ||
    l.includes('CTX_PROMPT_CODE_OK')))
  fail('raw run command text leaked into context-menu/runline logs')
if (secret && all.includes(secret)) fail('token leaked into host logs')

const pr = linesOf(prFile)
const popens = parsed(pr, 'info host_context_menu event=open ')
if (!popens.length) fail('prompt open missing')
const po = popens[0]
if (po.target !== 'code-prompt' || po.surface !== 'code') fail('prompt target mismatch ' + JSON.stringify(po))
if (po.items !== '13') fail('prompt line-only item count ' + po.items)
const pruns = parsed(pr, 'info host_runline ')
if (!pruns.length || pruns[0].command_source !== 'prompt-line' ||
    pruns[0].ok !== '1' || pruns[0].response_ok !== '1')
  fail('prompt run log mismatch ' + JSON.stringify(pruns))
NODE

echo "test: PASS 266 Code-buffer context menu run line/code (transcript fenced/inline/plain, other pane, prompt target, cwd, redaction)"
