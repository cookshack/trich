#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 272. Code Overview `d` confirms then closes the Code buffer belonging to the
# selected row (live session row or attention row), keeping Code Overview open
# and restoring after the buffer closes. n/Escape cancel without mutation; the
# close-buffer request targets the selected row's view, never Code Overview.

D272="$TMP/overview-close-confirm"
D272_RT="$D272/runtime"
D272_WORK="$D272/work"
D272_SOCK="$D272_RT/context.sock"
D272_TOKEN="$D272_RT/token"
D272_FIX="$D272/sessions.events.jsonl"
mkdir -p "$D272_RT" "$D272_WORK"
chmod 700 "$D272_RT"
printf 'note\n' >"$D272_WORK/note.txt"
cp "$SCRIPT_DIR/m5-cockpit.events.jsonl" "$D272_FIX"

"$GO_WRAPPER" --service socket --runtime-dir "$D272_RT" --work "$D272_WORK" \
  --context-id ctx-host-272-overview-close --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D272_FIX" \
  >"$D272/svc.out" 2>"$D272/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D272_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 272 service exited early" >&2
    cat "$D272/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D272_SOCK" ] || {
  echo "test: 272 service socket missing" >&2
  cat "$D272/svc.err" >&2 || true
  exit 1
}
D272_TOKEN_VALUE=$(cat "$D272_TOKEN")

cat >"$D272/script.txt" <<'EOF'
key A-g o
attention-buffer status
attention-buffer select ses_main
key d
key n
attention-buffer status
key d
key Escape
attention-buffer status
attention-buffer select perm_sub
key d
key y
attention-buffer status
buffers status
attention-buffer select ses_main
key d
key Enter
attention-buffer status
buffers status
EOF

set +e
HOME="$D272_WORK" TRICH_SECRET_TOKEN="$D272_TOKEN_VALUE" \
  API_KEY="$D272_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$D272_SOCK" --token-file "$D272_TOKEN" --role edit \
  --work "$D272_WORK" --exit-after-ready --script "$D272/script.txt" \
  --width 800 --height 400 --no-syntax \
  >"$D272/host.out" 2>"$D272/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 272 host exited $rc" >&2
  cat "$D272/host.out" "$D272/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D272/host.err" || {
  echo "test: 272 host missing ready stage" >&2
  cat "$D272/host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$D272/host.out"; then
  echo "test: 272 host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D272/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D272/host.out"; then
  echo "test: 272 host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D272/host.out" >&2 || true
  exit 1
fi

node - "$D272/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { buffer: [], reqs: [], responses: [], prompts: [], dialog: [], items: [] }
for (const line of lines) {
  if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info buffers_')) pending.buffer.push(line)
  else if (line.startsWith('info host_close_buffer ')) pending.buffer.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_dialog')) pending.dialog.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { buffer: [], reqs: [], responses: [], prompts: [], dialog: [], items: [] }
    }
  }
}
function fail(msg) { console.error('test: 272 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 17; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Setup: Code Overview lists attention rows and the live main session row.
one(step(2).buffer, /^info attention_buffer_status active=1 .* total=5 .* source=script$/, 'overview lists attention')
// Select live session row, d opens confirm for that session's Code buffer.
one(step(3).buffer, /^info attention_buffer_select index=\d+ id=ses_main kind=session count=5 .* source=script$/, 'select session row')
one(step(4).buffer, /^info attention_buffer_close_confirm kind=code-overview-close-confirm row_kind=session id=ses_main view=\S+ ok=1 source=key$/, 'd confirm session buffer')
one(step(4).prompts, /^info host_prompt active=1 kind=code-overview-close-confirm target=Code: Fix parser .* event=open$/, 'session buffer confirm prompt')
none(step(4).reqs, /op=close-buffer/, 'd open confirm sends no close')
one(step(5).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=cancel choice=no selected=0 source=key$/, 'n cancels confirm')
none(step(5).reqs, /op=close-buffer/, 'n cancel sends no close')
one(step(6).buffer, /^info attention_buffer_status active=1 .* selection=\d+ .* source=script$/, 'n cancel keeps Code Overview open')
// Reopen confirm, Escape cancels with no mutation.
one(step(7).buffer, /^info attention_buffer_close_confirm kind=code-overview-close-confirm row_kind=session id=ses_main view=\S+ ok=1 source=key$/, 'd confirm session buffer again')
one(step(8).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=cancel choice=cancel selected=0 source=key$/, 'Escape cancels confirm')
none(step(8).reqs, /op=close-buffer/, 'Escape cancel sends no close')
one(step(9).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'Escape cancel keeps Code Overview open')
// Select attention row in subagent Code buffer, y closes that buffer only.
one(step(10).buffer, /^info attention_buffer_select index=\d+ id=perm_sub kind=permission count=5 .* source=script$/, 'select attention row')
one(step(11).buffer, /^info attention_buffer_close_confirm kind=code-overview-close-confirm row_kind=permission id=perm_sub view=\S+ ok=1 source=key$/, 'd confirm attention-row buffer')
one(step(11).prompts, /^info host_prompt active=1 kind=code-overview-close-confirm target=.+ event=open$/, 'attention-row buffer confirm prompt')
one(step(12).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=submit choice=yes selected=0 source=key$/, 'y submits confirm')
one(step(12).reqs, /^info window_request .* op=close-buffer .*fields="view":"view-2"$/, 'y closes selected attention view')
one(step(12).buffer, /^info host_close_buffer phase=close source=prompt action=close choice=yes view=view-2 .*ok=1 /, 'y close-buffer success log')
none(step(12).buffer, /^info attention_buffer_close action=close/, 'y does not close Code Overview')
one(step(13).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'Code Overview stays open after closing attention view')
// Buffers list keeps Code Overview and removes the closed view-2.
none(step(14).buffer, /^info buffers_item .*view="view-2"/, 'closed attention buffer removed from ring')
one(step(14).buffer, /^info buffers_item .*kind=builtin mode=View .*mode_key=attention /, 'Code Overview remains in ring')
// Select session row again; Enter (default Yes) closes view-1 only.
one(step(15).buffer, /^info attention_buffer_select index=\d+ id=ses_main kind=session .* source=script$/, 'select session row again')
one(step(16).buffer, /^info attention_buffer_close_confirm kind=code-overview-close-confirm row_kind=session id=ses_main view=\S+ ok=1 source=key$/, 'd confirm session buffer after attention close')
one(step(17).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=submit choice=yes selected=0 source=key$/, 'Enter submits default Yes')
one(step(17).reqs, /^info window_request .* op=close-buffer .*fields="view":"view-1"$/, 'Enter closes selected session view')
one(step(17).buffer, /^info host_close_buffer phase=close source=prompt action=close choice=yes view=view-1 .*ok=1 /, 'Enter close-buffer success log')
none(step(17).buffer, /^info attention_buffer_close action=close/, 'Enter does not close Code Overview')
one(step(18).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'Code Overview stays open after closing session buffer')
none(step(19).buffer, /^info buffers_item .*view="view-1"/, 'closed session buffer removed from ring')
one(step(19).buffer, /^info buffers_item .*kind=builtin mode=View .*mode_key=attention /, 'Code Overview still in ring at end')
console.log('  Code Overview d confirms selected-row buffer close PASS')
NODE

if grep -Fq "$D272_TOKEN_VALUE" "$D272/host.out" "$D272/host.err" \
   "$D272"/svc.* 2>/dev/null; then
  echo "test: 272 capability token leaked into output/log" >&2
  exit 1
fi
echo "test: PASS Code Overview d confirms selected-row buffer close"
