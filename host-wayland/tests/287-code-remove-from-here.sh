#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 287. Bred-style Code message context menu Remove From Here: user message
# rows (content and meta) offer Remove From Here after Copy As Markdown/View
# JSON, disabled while busy; assistant rows do not offer it. Activating it asks
# for confirmation; no/Escape leaves the transcript untouched, yes removes the
# clicked prompt and everything after it (file changes kept) and reloads the
# transcript.

D287="$TMP/code-remove-here"
D287_WORK="$D287/work"
D287_RT="$D287/runtime"
D287_SOCK="$D287_RT/context.sock"
D287_FIX="$D287/code.events.jsonl"
D287_SECRET="CTX_REMOVE_SECRET_287_keep"
mkdir -p "$D287_RT" "$D287_WORK"
chmod 700 "$D287_RT"

cat >"$D287_FIX" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Remove from here","agent":"build"}}
{"type":"session.execution.started","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_1","item":{"type":"user","payload":{"text":"keep one"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_1"},"created":1700000000000}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_1","ordinal":0,"text":"keep reply"},"created":1700000000001}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_2","item":{"type":"user","payload":{"text":"drop two"}}},"created":1700000000010}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_2"},"created":1700000000010}
{"type":"session.text.ended","data":{"sessionID":"ses_main","assistantMessageID":"msg_2","ordinal":0,"text":"drop reply"},"created":1700000000011}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_main"}}
FIX

HOME="$D287" TRICH_SECRET_TOKEN="$D287_SECRET" API_KEY="$D287_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D287_RT" \
  --work "$D287_WORK" --context-id ctx-code-remove-here --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D287_FIX" \
  >"$D287/svc.out" 2>"$D287/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D287_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 287 service exited early" >&2
    cat "$D287/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D287_SOCK" ] || {
  echo "test: 287 service socket missing" >&2
  cat "$D287/svc.err" >&2 || true
  exit 1
}

run287_host() {
  h_name=$1
  h_script=$2
  h_home=${3:-$D287}
  h_sock=${4:-$D287_SOCK}
  h_work=${5:-$D287_WORK}
  h_outdir=${6:-$D287}
  set +e
  HOME="$h_home" TRICH_SECRET_TOKEN="$D287_SECRET" API_KEY="$D287_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$h_sock" --token-file "$h_home/runtime/token" --role edit \
    --work "$h_work" --exit-after-ready --script "$h_script" \
    --ppm "$h_outdir/$h_name.ppm" --width 800 --height 400 --theme dark \
    --no-syntax >"$h_outdir/$h_name.out" 2>"$h_outdir/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 287 host $h_name exited $h_rc" >&2
    cat "$h_outdir/$h_name.out" "$h_outdir/$h_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$h_outdir/$h_name.err" || {
    echo "test: 287 host $h_name missing ready stage" >&2
    cat "$h_outdir/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$h_outdir/$h_name.out"; then
    echo "test: 287 host $h_name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$h_outdir/$h_name.out" >&2 || true
    exit 1
  fi
  if grep '^info service_response .*ok=0' "$h_outdir/$h_name.out" | grep -v 'code=conflict' | grep -q .; then
    echo "test: 287 host $h_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$h_outdir/$h_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D287/pre.script" <<'SCRIPT'
focus ses_main
right-click-at 100 120
context-menu status
context-menu cancel
right-click-at 100 139
context-menu status
context-menu cancel
right-click-at 100 158
context-menu status
context-menu cancel
right-click-at 100 82
context-menu status
context-menu cancel
SCRIPT
run287_host pre "$D287/pre.script"

cat >"$D287/cancel.script" <<'SCRIPT'
focus ses_main
right-click-at 100 120
context-menu select 2
context-menu activate 2
key n
right-click-at 100 120
context-menu select 2
context-menu activate 2
key Escape
right-click-at 100 120
context-menu status
context-menu cancel
SCRIPT
run287_host cancel "$D287/cancel.script"

cat >"$D287/remove.script" <<'SCRIPT'
focus ses_main
right-click-at 100 120
context-menu select 2
context-menu activate 2
key y
SCRIPT
run287_host remove "$D287/remove.script"

cat >"$D287/after.script" <<'SCRIPT'
focus ses_main
right-click-at 100 44
context-menu status
context-menu cancel
right-click-at 100 120
context-menu status
context-menu cancel
SCRIPT
run287_host after "$D287/after.script"

# Second service in busy state: Remove From Here is present on a user message
# row but disabled while the agent is busy.
D287B="$TMP/code-remove-busy"
D287B_WORK="$D287B/work"
D287B_RT="$D287B/runtime"
D287B_SOCK="$D287B_RT/context.sock"
D287B_FIX="$D287B/code.events.jsonl"
mkdir -p "$D287B_RT" "$D287B_WORK"
chmod 700 "$D287B_RT"
cat >"$D287B_FIX" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_main","title":"Remove busy","agent":"build"}}
{"type":"session.inbox.enqueued","data":{"sessionID":"ses_main","inboxID":"msg_user_1","item":{"type":"user","payload":{"text":"busy prompt"}}},"created":1700000000000}
{"type":"session.inbox.delivered","data":{"sessionID":"ses_main","inboxID":"msg_user_1"},"created":1700000000000}
{"type":"session.status","data":{"sessionID":"ses_main","status":{"type":"busy"}}}
FIX
HOME="$D287B" TRICH_SECRET_TOKEN="$D287_SECRET" API_KEY="$D287_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D287B_RT" \
  --work "$D287B_WORK" --context-id ctx-code-remove-busy --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D287B_FIX" \
  >"$D287B/svc.out" 2>"$D287B/svc.err" &
SVCB_PID=$!
i=0
while [ ! -S "$D287B_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVCB_PID" 2>/dev/null; then
    echo "test: 287 busy service exited early" >&2
    cat "$D287B/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D287B_SOCK" ] || {
  echo "test: 287 busy service socket missing" >&2
  cat "$D287B/svc.err" >&2 || true
  exit 1
}
cat >"$D287B/busy.script" <<'SCRIPT'
focus ses_main
right-click-at 100 44
context-menu status
context-menu cancel
SCRIPT
run287_host busy "$D287B/busy.script" "$D287B" "$D287B_SOCK" "$D287B_WORK" "$D287B"

D287_SECRET="$D287_SECRET" D287_DIR="$D287" D287B_DIR="$D287B" node - <<'NODE'
const fs = require('fs')
const dir = process.env.D287_DIR
const dirB = process.env.D287B_DIR
function linesOf(p) { return fs.readFileSync(p, 'utf8').split('\n') }
function fail(m) { console.error('test: 287 ' + m); process.exit(1) }
function parseLine(l, prefix) {
  const o = { [prefix ? '_prefix' : '_x']: l }
  const body = prefix ? l.slice(prefix.length) : l
  for (const m of body.matchAll(/([A-Za-z_][A-Za-z0-9_]*)=("([^"]*)"|[^ ]*)/g))
    o[m[1]] = m[2].startsWith('"') ? m[3] : m[2]
  return o
}
function opensWithItems(file) {
  const opens = []
  let cur = null
  for (const l of linesOf(file)) {
    if (l.startsWith('info host_context_menu event=open ')) {
      cur = { open: parseLine(l, 'info host_context_menu event=open '), items: [] }
      opens.push(cur)
    } else if (l.startsWith('info host_context_menu_item event=open ')) {
      if (cur) cur.items.push(parseLine(l, 'info host_context_menu_item event=open '))
    } else if (l.startsWith('info host_context_menu event=')) {
      cur = null
    }
  }
  return opens
}
function findItem(open, name) {
  return open.items.find(i => i.name === name)
}
function requireLeadingUserItems(open, label) {
  if (!open.items[0] || open.items[0].name !== 'Copy As Markdown' ||
      open.items[0].cmd !== 'copy message' || open.items[0].enabled !== '1')
    fail(label + ' first item Copy As Markdown wrong: ' + JSON.stringify(open.items[0]))
  if (!open.items[1] || open.items[1].name !== 'View JSON' ||
      open.items[1].cmd !== 'view message json' || open.items[1].enabled !== '1')
    fail(label + ' second item View JSON wrong: ' + JSON.stringify(open.items[1]))
  if (!open.items[2] || open.items[2].name !== 'Remove From Here' ||
      open.items[2].cmd !== 'remove from here' || open.items[2].enabled !== '1')
    fail(label + ' third item Remove From Here wrong: ' + JSON.stringify(open.items[2]))
  if (!open.items[3] || open.items[3].name !== 'Prompt' ||
      !open.items[4] || open.items[4].name !== 'Interrupt')
    fail(label + ' Remove From Here should precede Prompt/Interrupt: ' +
         JSON.stringify(open.items.slice(0, 5)))
}
function requireAssistantItems(open, label) {
  if (findItem(open, 'Remove From Here'))
    fail(label + ' assistant row must not offer Remove From Here: ' +
         JSON.stringify(open.items.map(i => i.name)))
  if (!open.items[0] || open.items[0].name !== 'Copy As Markdown' ||
      !open.items[1] || open.items[1].name !== 'View JSON' ||
      !open.items[2] || open.items[2].name !== 'Prompt')
    fail(label + ' assistant menu leading items wrong: ' +
         JSON.stringify(open.items.slice(0, 4)))
}

// pre: user content line 4, user meta line 5 offer Remove; assistant rows (6,2) do not.
let f = dir + '/pre.out'
let opens = opensWithItems(f)
if (opens.length !== 4) fail('pre open count ' + opens.length)
if (opens[0].open.click_line !== '4' || opens[1].open.click_line !== '5' ||
    opens[2].open.click_line !== '6' || opens[3].open.click_line !== '2')
  fail('pre click lines unexpected: ' + JSON.stringify(opens.map(o => o.open.click_line)))
if (opens.some(o => o.open.target !== 'code' || o.open.message !== '1'))
  fail('pre target metadata mismatch: ' + JSON.stringify(opens.map(o => o.open.target)))
requireLeadingUserItems(opens[0], 'user content')
requireLeadingUserItems(opens[1], 'user meta')
requireAssistantItems(opens[2], 'assistant 2')
requireAssistantItems(opens[3], 'assistant 1')

// cancel: n and Escape close the confirm without requesting a revert; the row
// still offers Remove afterwards.
const cancelLines = linesOf(dir + '/cancel.out')
const confirms = cancelLines.filter(l => l.startsWith('info host_code_remove_confirm '))
if (confirms.length !== 2) fail('cancel confirm count ' + confirms.length)
for (const l of confirms) {
  const o = parseLine(l, 'info host_code_remove_confirm ')
  if (o.kind !== 'code-remove-confirm' || o.ok !== '1' || o.row !== '4' ||
      !o.view || o.view === '-')
    fail('confirm metadata wrong: ' + l)
}
const dialog = cancelLines.filter(l => l.startsWith('info host_prompt_dialog_action '))
if (!dialog.some(l => l.includes('kind=code-remove-confirm action=cancel choice=no ')))
  fail('n should cancel confirm with choice=no: ' + JSON.stringify(dialog))
if (!dialog.some(l => l.includes('kind=code-remove-confirm action=cancel choice=cancel ')))
  fail('Escape should cancel confirm with choice=cancel: ' + JSON.stringify(dialog))
if (cancelLines.some(l => l.startsWith('info host_code_message_remove ')))
  fail('cancelled confirm must not send remove request')
const cancelOpens = opensWithItems(dir + '/cancel.out')
if (cancelOpens.length !== 3) fail('cancel open count ' + cancelOpens.length)
requireLeadingUserItems(cancelOpens[2], 'unchanged after cancel')

// yes: confirmation wording, submit log, service action and Removed say.
const removeLines = linesOf(dir + '/remove.out')
const confs = removeLines.filter(l => l.startsWith('info host_code_remove_confirm '))
if (confs.length !== 1) fail('remove confirm count ' + confs.length)
const rem = removeLines.filter(l => l.startsWith('info host_code_message_remove '))
if (rem.length !== 1) fail('remove request log count ' + rem.length)
const ro = parseLine(rem[0], 'info host_code_message_remove ')
if (ro.action !== 'remove-from-here' || ro.row !== '4' ||
    ro.ok !== '1' || ro.response_ok !== '1' || ro.source !== 'prompt' ||
    ro.code !== '-')
  fail('remove host log mismatch: ' + rem[0])
const rr = removeLines.filter(l => l.startsWith('info host_prompt_result kind=code-remove-confirm '))
if (rr.length !== 1 || !rr[0].includes('action=submit choice=yes ok=1') ||
    !rr[0].includes('result=removed'))
  fail('remove prompt result log mismatch: ' + JSON.stringify(rr))
if (!removeLines.some(l => l.startsWith('info host_prompt_dialog_action ') &&
    l.includes('kind=code-remove-confirm action=submit choice=yes')))
  fail('y should submit confirm yes')
const says = removeLines.filter(l => l.startsWith('info host_say ') && l.includes('text="Removed"'))
if (says.length !== 1) fail('success should say Removed: ' + JSON.stringify(says))
if (removeLines.some(l => l.startsWith('info host_yell ') &&
    (l.includes('Agent is busy') || l.includes('Remove failed'))))
  fail('successful remove must not yell error: ' +
       JSON.stringify(removeLines.filter(l => l.startsWith('info host_yell '))))
if (!removeLines.some(l => l.startsWith('info service_response ') && l.includes('ok=1')))
  fail('remove service response missing')

// after: kept user1 row still offers Remove; the removed user2 row position now
// clamps to the remaining assistant meta row and no longer offers Remove.
const afterOpens = opensWithItems(dir + '/after.out')
if (afterOpens.length !== 2) fail('after open count ' + afterOpens.length)
if (afterOpens[0].open.click_line !== '0') fail('after kept row line mismatch: ' + afterOpens[0].open.click_line)
requireLeadingUserItems(afterOpens[0], 'kept prefix')
if (findItem(afterOpens[1], 'Remove From Here') ||
    findItem(afterOpens[1], 'Copy As Markdown'))
  fail('removed user2 row still present at old position: ' +
       JSON.stringify(afterOpens[1].open.click_line) + ' ' +
       JSON.stringify(afterOpens[1].items.map(i => i.name)))

// busy: item offered on user row but disabled.
const busyOpens = opensWithItems(dirB + '/busy.out')
if (busyOpens.length !== 1) fail('busy open count ' + busyOpens.length)
const busyRemove = findItem(busyOpens[0], 'Remove From Here')
if (!busyRemove || busyRemove.enabled !== '0' ||
    busyOpens[0].open.click_line !== '0')
  fail('busy Remove From Here should be present and disabled: ' +
       JSON.stringify(busyOpens[0].items.slice(0, 4)))
if (busyOpens[0].items[0].name !== 'Copy As Markdown' ||
    busyOpens[0].items[1].name !== 'View JSON')
  fail('busy menu leading items wrong: ' + JSON.stringify(busyOpens[0].items.slice(0, 4)))

// No secret or raw transcript content leaks into host logs.
const secret = process.env.D287_SECRET || ''
for (const file of ['pre', 'cancel', 'remove', 'after']) {
  const all = linesOf(dir + '/' + file + '.out').join('\n') +
              linesOf(dir + '/' + file + '.err').join('\n')
  if (secret && all.includes(secret)) fail('token leaked in ' + file)
  const newAudit = linesOf(dir + '/' + file + '.out').filter(l =>
    l.startsWith('info host_context_menu ') ||
    l.startsWith('info host_context_menu_item ') ||
    l.startsWith('info host_code_remove_confirm ') ||
    l.startsWith('info host_code_message_remove ') ||
    l.startsWith('info host_prompt_result kind=code-remove-confirm '))
  if (newAudit.some(l => l.includes('drop two') || l.includes('keep one') ||
      l.includes('keep reply') || l.includes('drop reply')))
    fail('transcript text leaked in new ' + file + ' logs: ' +
         JSON.stringify(newAudit.filter(l =>
           l.includes('drop two') || l.includes('keep one') ||
           l.includes('keep reply') || l.includes('drop reply')).slice(0, 5)))
}
const busyAll = linesOf(dirB + '/busy.out').join('\n')
if (secret && busyAll.includes(secret)) fail('token leaked in busy')
const busyAudit = linesOf(dirB + '/busy.out').filter(l =>
  l.startsWith('info host_context_menu ') ||
  l.startsWith('info host_context_menu_item ') ||
  l.startsWith('info host_code_remove_confirm '))
if (busyAudit.some(l => l.includes('busy prompt')))
  fail('transcript text leaked in busy menu logs')
NODE

echo "test: PASS 287 Code message context-menu Remove From Here (user-only item, confirm no/Escape/yes, transcript reload)"
