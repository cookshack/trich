#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 272. Code Overview `d` opens a y/n confirmation dialog ("Close Code Overview
# buffer?"); n/Escape cancel without mutating state or sending close-buffer,
# y/Enter confirm and close the Code Overview builtin buffer through the normal
# close-buffer path, returning focus to the underlying file buffer.

D272="$TMP/overview-close-confirm"
D272_RT="$D272/runtime"
D272_WORK="$D272/work"
D272_SOCK="$D272_RT/context.sock"
D272_TOKEN="$D272_RT/token"
D272_FIC="$D272/events.jsonl"
D272_STEPS="$D272/steps"
mkdir -p "$D272_RT" "$D272_WORK" "$D272_STEPS"
chmod 700 "$D272_RT"
printf 'note\n' >"$D272_WORK/note.txt"
printf '{"type":"server.connected","data":{}}\n' >"$D272_FIC"

"$GO_WRAPPER" --service socket --runtime-dir "$D272_RT" --work "$D272_WORK" \
  --context-id ctx-host-272-overview-close --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D272_FIC" \
  --opencode-supervisor "$D272/does-not-exist" \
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
open-file note.txt 1 1
command run code overview
attention-buffer status
key d
attention-buffer status
key n
attention-buffer status
key d
key Escape
attention-buffer status
key d
key y
attention-buffer status
command run code overview
key d
key Enter
attention-buffer status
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
let pending = { buffer: [], reqs: [], responses: [], prompts: [], dialog: [], focus: [], status: [] }
for (const line of lines) {
  if (line.startsWith('info attention_buffer_')) pending.buffer.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_dialog')) pending.dialog.push(line)
  else if (line.startsWith('info service_focus ')) pending.focus.push(line)
  else if (line.startsWith('info host_status ')) pending.status.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { buffer: [], reqs: [], responses: [], prompts: [], dialog: [], focus: [], status: [] }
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
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 17; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Setup: note file buffer open, Code Overview open on top.
one(step(3).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'baseline overview active')
// d opens the inline confirm; nothing closes yet.
one(step(4).buffer, /^info attention_buffer_close_confirm kind=code-overview-close-confirm ok=1 source=key$/, 'd close-confirm log')
one(step(4).prompts, /^info host_prompt active=1 kind=code-overview-close-confirm .* event=open$/, 'd opens confirm prompt')
one(step(4).dialog, /^info host_prompt_dialog active=1 kind=code-overview-close-confirm .*inline=1 .*selected=yes selection=0 .*key_hints=y\/n\/c source=render$/, 'confirm dialog render')
none(step(4).reqs, /op=close-buffer/, 'd open confirm sends no close')
none(step(4).buffer, /^info attention_buffer_close action=/, 'd open confirm does not close')
one(step(5).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'confirm keeps overview active')
// n cancels without closing.
one(step(6).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=cancel choice=no selected=0 source=key$/, 'n cancels confirm')
one(step(6).prompts, /^info host_prompt active=1 kind=code-overview-close-confirm .* event=cancel$/, 'n clears prompt')
none(step(6).reqs, /op=close-buffer/, 'n cancel sends no close')
one(step(7).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'n cancel keeps overview active')
// Escape cancels without closing.
one(step(9).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=cancel choice=cancel selected=0 source=key$/, 'Escape cancels confirm')
one(step(9).prompts, /^info host_prompt active=1 kind=code-overview-close-confirm .* event=cancel$/, 'Escape clears prompt')
none(step(9).reqs, /op=close-buffer/, 'Escape cancel sends no close')
one(step(10).buffer, /^info attention_buffer_status active=1 .* source=script$/, 'Escape cancel keeps overview active')
// y confirms and closes the Code Overview builtin buffer.
one(step(12).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=submit choice=yes selected=0 source=key$/, 'y submits confirm')
one(step(12).prompts, /^info host_prompt active=1 kind=code-overview-close-confirm .* event=submit$/, 'y clears prompt')
one(step(12).buffer, /^info attention_buffer_close action=close .* source=prompt$/, 'y closes overview buffer')
one(step(12).reqs, /^info window_request .* op=close-buffer .*fields="view":"[^"]+"$/, 'y sends close-buffer for overview')
one(step(12).responses, /^info service_response .*ok=1 /, 'y close-buffer response ok')
one(step(13).buffer, /^info attention_buffer_status active=0 .* source=script$/, 'overview closed after y')
// Reopening gets a fresh builtin record; Enter (default Yes) also closes it.
one(step(14).buffer, /^info attention_buffer_open ok=1 active=1 .* reused=0 source=command$/, 'reopen fresh overview after close')
one(step(15).buffer, /^info attention_buffer_close_confirm kind=code-overview-close-confirm ok=1 source=key$/, 'd close-confirm again')
one(step(16).dialog, /^info host_prompt_dialog_action active=1 kind=code-overview-close-confirm action=submit choice=yes selected=0 source=key$/, 'Enter submits default Yes')
one(step(16).buffer, /^info attention_buffer_close action=close .* source=prompt$/, 'Enter closes overview buffer')
one(step(16).reqs, /^info window_request .* op=close-buffer .*fields="view":"[^"]+"$/, 'Enter sends close-buffer for overview')
one(step(17).buffer, /^info attention_buffer_status active=0 .* source=script$/, 'overview closed after Enter')
// Underlying note file remains open and focused after close.
one(lines.map(l => l), /active_title="note\.txt"/, 'underlying note buffer restored')
console.log('  Code Overview d confirm y/n/Esc/Enter close PASS')
NODE

if grep -Fq "$D272_TOKEN_VALUE" "$D272/host.out" "$D272/host.err" \
   "$D272"/svc.* 2>/dev/null; then
  echo "test: 272 capability token leaked into output/log" >&2
  exit 1
fi
echo "test: PASS Code Overview d confirm then close"
