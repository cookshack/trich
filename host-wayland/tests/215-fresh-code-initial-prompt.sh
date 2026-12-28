#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 215. Fresh `code` prompt input is the first Code prompt (Bred fresh Code
# buffer behavior): submitting it creates the Code session with a bounded
# single-line Bred shortTitle and immediately sends the full (multiline/long)
# prompt via code-prompt, without reopening an empty prompt; `new code
# session` in an existing Code buffer also submits its entered prompt (while
# script `code-new <title>` stays title-only).
C215_DIR="$TMP/freshcode215"
C215_RT="$C215_DIR/runtime"
C215_WORK="$C215_DIR/work"
C215_SOCK="$C215_RT/context.sock"
C215_TOKEN="$C215_RT/token"
C215_FIXTURE="$C215_DIR/empty.events.jsonl"
C215_STEPS="$C215_DIR/steps"
mkdir -p "$C215_RT" "$C215_WORK" "$C215_STEPS"
chmod 700 "$C215_RT"
printf '{"type":"server.connected","data":{}}\n' >"$C215_FIXTURE"
LONG="This is a deliberately long initial Code prompt line that must stay a bounded single-line session title while the complete prompt text is delivered to the session"
cat >"$C215_DIR/script.txt" <<SCRIPT
open-dir $C215_WORK
command run code
text First line of   my   prompt
key A-j
text second line
key A-j
text $LONG
key Enter
command run new code session
text Title Only Session
key Enter
SCRIPT
"$GO_WRAPPER" --service socket --runtime-dir "$C215_RT" --work "$C215_WORK" \
  --context-id ctx-host-fresh215 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C215_FIXTURE" \
  >"$C215_DIR/svc.out" 2>"$C215_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C215_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 215 service exited early" >&2
    cat "$C215_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C215_SOCK" ] || {
  echo "test: 215 context socket missing" >&2
  cat "$C215_DIR/svc.err" >&2 || true
  exit 1
}
C215_TOKEN_VALUE=$(cat "$C215_TOKEN")
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$C215_SOCK" --token-file "$C215_TOKEN" --role edit \
  --work "$C215_WORK" --exit-after-ready --script "$C215_DIR/script.txt" \
  --ppm-step-dir "$C215_STEPS" --ppm "$C215_DIR/run.ppm" \
  --width 800 --height 400 --no-syntax \
  >"$C215_DIR/out" 2>"$C215_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 215 host exited $rc" >&2
  cat "$C215_DIR/out" "$C215_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C215_DIR/err" || {
  echo "test: 215 host missing ready stage" >&2
  cat "$C215_DIR/err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$C215_DIR/out"; then
  echo "test: 215 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$C215_DIR/out" >&2 || true
  cat "$C215_DIR/out" >&2 || true
  exit 1
fi
C215_DIR="$C215_DIR" LONG="$LONG" node - "$C215_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const fullPrompt = 'First line of   my   prompt\nsecond line\n' + process.env.LONG
const wantTitle = 'First line of my prompt'
const wantText = JSON.stringify(fullPrompt).slice(1, -1)
const creates = lines.filter(l => l.includes('op=code-session ') && l.includes('"action":"create"'))
const prompts = lines.filter(l => l.includes('op=code-prompt '))
function fail(m) { console.error('test: 215 ' + m); process.exit(1) }
const firstCreate = creates.find(l => l.includes('"title":"' + wantTitle + '"'))
if (!firstCreate)
  fail('fresh Code create missing bounded shortTitle title=' + wantTitle + ' creates=' + JSON.stringify(creates))
if (/\\n/.test(firstCreate) || firstCreate.length > 900)
  fail('fresh Code create title was not bounded single-line: ' + firstCreate)
const firstPrompt = prompts.find(l => l.includes('fields="session":"ses_created_1","text":"First line of   my   prompt\\nsecond line\\nThis is a deliberately'))
if (!firstPrompt)
  fail('fresh Code initial prompt missing multiline prefix: ' + JSON.stringify(prompts.slice(0, 4)).slice(0, 1200))
const bytes = Buffer.byteLength(fullPrompt, 'utf8')
if (!lines.some(l => new RegExp('^info host_code_initial_prompt action=send session=ses_created_[0-9]+ text_bytes=' + bytes + ' source=prompt ok=1 response_ok=1 code=$').test(l)))
  fail('missing host_code_initial_prompt send log/text_bytes=' + bytes)
if (!prompts[0] || !/fields="session":"ses_created_[0-9]+"/.test(prompts[0]))
  fail('first code-prompt did not target new session: ' + prompts[0])
const secondPrompt = prompts.find(l => /fields="session":"ses_created_[0-9]+","text":"Title Only Session"/.test(l))
if (!secondPrompt)
  fail('new code session input was not submitted as initial prompt: ' + JSON.stringify(prompts))
if (!creates.some(l => l.includes('"title":"Title Only Session"') && l.includes('"agent":"planner"')))
  fail('new code session create request missing')
console.log('  fresh Code prompt shortTitle/full prompt/no empty reopen assertions PASS')
NODE
if grep -Fq "$C215_TOKEN_VALUE" "$C215_DIR/out"; then
  echo "test: 215 token leaked in host output" >&2
  exit 1
fi
echo "test: PASS 215 fresh Code prompt creates session and sends initial prompt"
