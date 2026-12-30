#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 8. M6-T2 host new Code session UX: window-owned `code-new` transient prompt
#    via Code-buffer `N` (and remapped `A-g n` attention next), script `code-new [title...]`, empty-title
#    service default, cancel no-request, service `code-session` create with
#    window audit/base_seq, focused/rendered new Code view + title + domain
#    session, optional code-prompt on the new session, unchanged workspace and
#    restore file, PPM ink/changed-frame, token non-leak.
M6N_DIR="$TMP/m6n"
M6N_RUNTIME="$M6N_DIR/runtime"
M6N_WORK="$M6N_DIR/work"
M6N_SOCK="$M6N_RUNTIME/context.sock"
M6N_TOKEN="$M6N_RUNTIME/token"
M6N_RESTORE="$M6N_DIR/restore.json"
M6N_STEPS="$M6N_DIR/steps"
M6N_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M6N_RUNTIME" "$M6N_WORK" "$M6N_STEPS"
chmod 700 "$M6N_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M6N_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M6N_WORK/notes.txt"
m6n_manifest() {
  (cd "$M6N_WORK" && find . -type f | LC_ALL=C sort | while IFS= read -r f; do
    sha256sum "$f"
  done)
}
m6n_manifest >"$M6N_DIR/workspace.before"
"$GO_WRAPPER" --service socket --runtime-dir "$M6N_RUNTIME" --work "$M6N_WORK" \
  --context-id ctx-host-m6n --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$M6N_FIXTURE" \
  --restore-file "$M6N_RESTORE" \
  >"$M6N_DIR/svc.out" 2>"$M6N_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6N_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6N socket service exited early" >&2
    cat "$M6N_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6N_SOCK" ] || {
  echo "test: M6N context socket did not appear" >&2
  cat "$M6N_DIR/svc.err" >&2 || true
  exit 1
}
M6N_TOKEN_VALUE=$(cat "$M6N_TOKEN")
cat >"$M6N_DIR/save.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
EOF
node "$AGENT_CLI" --socket "$M6N_SOCK" --token-file "$M6N_TOKEN" --role command \
  --session ses_m6n_save <"$M6N_DIR/save.jsonl" \
  >"$M6N_DIR/save.out" 2>"$M6N_DIR/save.err"
[ -s "$M6N_RESTORE" ] || {
  echo "test: M6N baseline restore-save missing" >&2
  cat "$M6N_DIR/save.out" "$M6N_DIR/save.err" >&2 || true
  exit 1
}
cp "$M6N_RESTORE" "$M6N_DIR/restore.before"
# Tabs were removed (156/157): service state is already single-area; no
# legacy op=tab prep is needed or accepted.

cat >"$M6N_DIR/script.txt" <<'EOF'
key N
focus ses_main
key N
text Key Session
key Backspace
text n
key Enter
key N
text discard-me
key Escape
key C-x k
code-new Script Session Title
code-new
key N
key Enter
key Enter
text prompt new session
key Enter
key A-g n
open-dir .
command run new code session
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6N_SOCK" --token-file "$M6N_TOKEN" --role edit \
  --exit-after-ready --script "$M6N_DIR/script.txt" --ppm-step-dir "$M6N_STEPS" \
  --ppm "$M6N_DIR/m6n.ppm" --width 800 --height 400 \
  >"$M6N_DIR/m6n.out" 2>"$M6N_DIR/m6n.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6N host exited $rc" >&2
  cat "$M6N_DIR/m6n.out" "$M6N_DIR/m6n.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6N_DIR/m6n.err" || {
  echo "test: M6N host missing ready stage" >&2
  cat "$M6N_DIR/m6n.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6N_DIR/m6n.out"; then
  echo "test: M6N host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6N_DIR/m6n.out" >&2 || true
  cat "$M6N_DIR/m6n.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6N_DIR/m6n.out"; then
  echo "test: M6N host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6N_DIR/m6n.out" >&2 || true
  cat "$M6N_DIR/m6n.out" >&2 || true
  exit 1
fi
if grep -Eq '^info window_request .*op=(code-session|close-buffer) .*discard-me' "$M6N_DIR/m6n.out"; then
  echo "test: M6N Escape code-new still sent a request" >&2
  grep -E 'window_request .*op=(code-session|close-buffer) .*discard-me' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
fi
creates=$(grep -c '^info window_request .*op=code-session ' "$M6N_DIR/m6n.out" || true)
if [ "$creates" -ne 4 ]; then
  echo "test: M6N expected 4 code-session requests got $creates" >&2
  grep 'window_request .*op=code-session' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
fi
grep -q '^info window_request .*op=code-session .*fields="action":"create","title":"Key Session","agent":"planner"$' "$M6N_DIR/m6n.out" || {
  echo "test: M6N key prompt code-session request missing/mismatch" >&2
  grep 'window_request .*op=code-session' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=code-session .*fields="action":"create","title":"Script Session Title","agent":"planner"$' "$M6N_DIR/m6n.out" || {
  echo "test: M6N script code-new titled request missing/mismatch" >&2
  grep 'window_request .*op=code-session' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=code-session .*fields="action":"create","agent":"planner"$' "$M6N_DIR/m6n.out" || {
  echo "test: M6N default code-new request missing/mismatch" >&2
  grep 'window_request .*op=code-session' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
for pair in 'view-[0-9][0-9]* ses_created_1' 'view-[0-9][0-9]* ses_created_3' 'view-[0-9][0-9]* ses_created_4' 'view-[0-9][0-9]* ses_created_5'; do
  set -- $pair
  grep -Eq "^info service_external view=$1 session=$2 parent= lane=main lane_kind=main status=idle .*surface=code-session" "$M6N_DIR/m6n.out" || {
    echo "test: M6N new Code view $1/$2 external log missing" >&2
    grep '^info service_external ' "$M6N_DIR/m6n.out" >&2 || true
    exit 1
  }
done
grep -q '^info service_layout .*focus=view-[0-9][0-9]* .*active_view=view-[0-9][0-9]* active_kind=external-stream active_title="Code: Key Session"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N key-created view layout/focus/title missing" >&2
  grep '^info service_layout ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_layout .*focus=view-[0-9][0-9]* .*active_view=view-[0-9][0-9]* active_kind=external-stream active_title="Code: Script Session Title"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N script-created view layout/focus/title missing" >&2
  grep '^info service_layout ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_layout .*focus=view-[0-9][0-9]* .*active_view=view-[0-9][0-9]* active_kind=external-stream active_title="Code: New session"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N default-title view layout/focus/title missing" >&2
  grep '^info service_layout ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_layout .*focus=view-[0-9][0-9]* .*active_view=view-[0-9][0-9]* active_kind=external-stream active_title="Code: Key Session"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N placeholder-submit view layout/focus/title missing" >&2
  grep '^info service_layout ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_session .*id=ses_created_1 parent= lane=main lane_kind=main .*view=view-[0-9][0-9]* title="Key Session"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N key-created domain session/title missing" >&2
  grep '^info service_session ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_session .*id=ses_created_3 parent= lane=main lane_kind=main .*view=view-[0-9][0-9]* title="Script Session Title"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N script-created domain session/title missing" >&2
  grep '^info service_session ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_session .*id=ses_created_4 parent= lane=main lane_kind=main .*view=view-[0-9][0-9]* title="New session"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N script default-title domain session missing" >&2
  grep '^info service_session ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_session .*id=ses_created_5 parent= lane=main lane_kind=main .*view=view-[0-9][0-9]* title="Key Session"' "$M6N_DIR/m6n.out" || {
  echo "test: M6N prompt placeholder-title domain session missing" >&2
  grep '^info service_session ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
grep -q '^info service_domain .*sessions=6' "$M6N_DIR/m6n.out" || {
  echo "test: M6N service_domain sessions count did not reach 6" >&2
  grep '^info service_domain ' "$M6N_DIR/m6n.out" >&2 || true
  exit 1
}
node - "$M6N_DIR/m6n.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], prompts: [], statuses: [], commands: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = {
        line,
        reqs: pending.reqs,
        prompts: pending.prompts,
        statuses: pending.statuses,
        commands: pending.commands,
      }
      pending = { reqs: [], prompts: [], statuses: [], commands: [] }
    }
  }
}
function fail(msg) { console.error('test: M6N ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function prompt(n, re) {
  if (!step(n).prompts.some(p => re.test(p)))
    fail('step ' + n + ' missing host_prompt ' + re + ' in ' + JSON.stringify(step(n).prompts))
}
function req(n, re) {
  if (!step(n).reqs.some(r => re.test(r)))
    fail('step ' + n + ' missing request ' + re + ' in ' + JSON.stringify(step(n).reqs))
}
function status(n, re) {
  if (!step(n).statuses.some(s => re.test(s)))
    fail('step ' + n + ' missing host_status ' + re + ' in ' + JSON.stringify(step(n).statuses))
}
function stepLine(n, re) {
  if (!re.test(step(n).line))
    fail('step ' + n + ' line mismatch ' + re + ': ' + step(n).line)
}
for (let n = 1; n <= 21; n++)
  stepLine(n, /response_ok=1 /)
if (step(1).prompts.length)
  fail('N outside Code buffer opened a prompt')
if (step(2).prompts.length)
  fail('focus ses_main unexpectedly opened a prompt')
prompt(3, /kind=code-new target= session= text="" event=open$/)
prompt(4, /kind=code-new .*text="Key Session" event=edit$/)
prompt(5, /kind=code-new .*text="Key Sessio" event=edit$/)
prompt(6, /kind=code-new .*text="Key Session" event=edit$/)
prompt(7, /kind=code-new .*text="Key Session" event=submit$/)
req(7, /op=code-session .*"action":"create","title":"Key Session","agent":"planner"/)
req(7, /op=code-prompt .*"session":"ses_created_1","text":"Key Session"/)
stepLine(7, /focus=view-[0-9][0-9]* .*active_kind=external-stream active_title="Code: Key Session"/)
prompt(8, /kind=code-new .*text="" event=open$/)
prompt(9, /kind=code-new .*text="discard-me" event=edit$/)
if (step(10).reqs.some(r => /op=code-session /.test(r)))
  fail('Escape cancel sent a code-session request')
if (step(10).prompts.some(p => /kind=code-new .* event=cancel$/.test(p)))
  fail('Escape no longer closes/discards New Code Session draft')
req(11, /op=close-buffer .*"view":"view-[0-9]+"/)
req(12, /op=code-session .*"action":"create","title":"Script Session Title","agent":"planner"/)
stepLine(12, /focus=view-[0-9]+ .*active_kind=external-stream active_title="Code: Script Session Title"/)
req(13, /op=code-session .*fields="action":"create","agent":"planner"$/)
stepLine(13, /focus=view-[0-9]+ .*active_kind=external-stream active_title="Code: New session"/)
prompt(14, /kind=code-new .*text="" event=open$/)
prompt(15, /kind=code-new .*text="Key Session" event=submit$/)
req(15, /op=code-session .*fields="action":"create","title":"Key Session","agent":"planner"$/)
req(15, /op=code-prompt .*"session":"ses_created_5","text":"Key Session"/)
stepLine(15, /focus=view-[0-9]+ .*active_kind=external-stream active_title="Code: Key Session"/)
prompt(16, /kind=code-prompt target=ses_created_5 session=ses_created_5 text="" event=open$/)
prompt(17, /kind=code-prompt .*text="prompt new session" event=edit$/)
prompt(18, /kind=code-prompt .*text="prompt new session" event=submit$/)
req(18, /op=code-prompt .*"session":"ses_created_5","text":"prompt new session"/)
stepLine(18, /response_ok=1 .*active_kind=external-stream active_title="Code: Key Session"/)
req(19, /op=attention .*fields="action":"next"/)
if (step(19).prompts.some(p => /kind=code-new /.test(p)))
  fail('A-g n attention next still opened code-new')
if (step(19).reqs.some(r => /op=code-session /.test(r)))
  fail('A-g n attention next sent code-session request')
if (step(21).prompts.some(p => /kind=code-new /.test(p)))
  fail('new code session command opened prompt outside Code buffer')
if (step(21).reqs.some(r => /op=code-session /.test(r)))
  fail('new code session command sent request outside Code buffer')
if (!step(21).commands.some(c => /host_command kind=execute command="new code session" source=direct context=service ok=0 result=context_mismatch /.test(c)))
  fail('new code session command outside Code was not context_mismatch: ' + JSON.stringify(step(21).commands))
NODE
m6n_manifest >"$M6N_DIR/workspace.after"
cmp -s "$M6N_DIR/workspace.before" "$M6N_DIR/workspace.after" || {
  echo "test: M6N code-new mutated workspace" >&2
  diff -u "$M6N_DIR/workspace.before" "$M6N_DIR/workspace.after" >&2 || true
  exit 1
}
cmp -s "$M6N_RESTORE" "$M6N_DIR/restore.before" || {
  echo "test: M6N code-new mutated restore file" >&2
  exit 1
}
check_ppm_ink "$M6N_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$M6N_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$M6N_STEPS/step-07.ppm" 800 400 100
check_ppm_ink "$M6N_STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$M6N_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$M6N_STEPS/step-19.ppm" 800 400 100
check_ppm_ink "$M6N_DIR/m6n.ppm" 800 400 100
if cmp -s "$M6N_STEPS/step-03.ppm" "$M6N_STEPS/step-04.ppm"; then
  echo "test: M6N code-new prompt edit PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6N_STEPS/step-06.ppm" "$M6N_STEPS/step-07.ppm"; then
  echo "test: M6N code-new key submit PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6N_STEPS/step-15.ppm" "$M6N_STEPS/step-16.ppm"; then
  echo "test: M6N code-prompt open on new session PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6N_STEPS/step-16.ppm" "$M6N_STEPS/step-17.ppm"; then
  echo "test: M6N code-prompt edit on new session PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6N_STEPS/step-14.ppm" "$M6N_STEPS/step-15.ppm"; then
  echo "test: M6N code-new empty-default submit PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6N_STEPS/step-17.ppm" "$M6N_STEPS/step-18.ppm"; then
  echo "test: M6N code-prompt on new session PPM did not change" >&2
  exit 1
fi
if grep -Fq "$M6N_TOKEN_VALUE" "$M6N_DIR"/*.out "$M6N_DIR"/*.err \
   "$M6N_DIR"/svc.* "$M6N_RESTORE" "$M6N_DIR/restore.before" \
   "$M6N_WORK"/parser.go "$M6N_WORK"/notes.txt 2>/dev/null; then
  echo "test: M6N capability token leaked into output/log/workspace/restore" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: M6N context died after host detach" >&2; exit 1; }
cat >"$M6N_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6N_SOCK" --token-file "$M6N_TOKEN" --role command \
  --session ses_m6n_quit <"$M6N_DIR/quit.jsonl" \
  >"$M6N_DIR/quit.out" 2>"$M6N_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M6N service quit exit want 0 got $rc" >&2; cat "$M6N_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$M6N_SOCK" ] && [ ! -e "$M6N_TOKEN" ] || { echo "test: M6N service cleanup incomplete" >&2; exit 1; }
grep -q '"adapter":"fake-opencode"' "$M6N_DIR/quit.out" || {
  echo "test: M6N lifecycle status missing fixture adapter" >&2
  cat "$M6N_DIR/quit.out" >&2 || true
  exit 1
}
echo "test: PASS M6 code-new host prompt/key-N/script/default/cancel/focus/domain/code-prompt/remapped-A-g-n-attention/PPM under Weston"


# 9. M6-T14 host question answer prompt, full question field parsing, and
#    prompt cursor editing across prompt kinds under headless Weston.
M6Q_DIR="$TMP/m6q"
M6Q_RUNTIME="$M6Q_DIR/runtime"
M6Q_WORK="$M6Q_DIR/work"
M6Q_SOCK="$M6Q_RUNTIME/context.sock"
M6Q_TOKEN="$M6Q_RUNTIME/token"
M6Q_STEPS="$M6Q_DIR/steps"
M6Q_FIXTURE="$SCRIPT_DIR/m6-question.events.jsonl"
mkdir -p "$M6Q_RUNTIME" "$M6Q_WORK" "$M6Q_STEPS"
chmod 700 "$M6Q_RUNTIME"
printf 'package parser\n' >"$M6Q_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M6Q_RUNTIME" --work "$M6Q_WORK" \
  --context-id ctx-host-m6q --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$M6Q_FIXTURE" \
  >"$M6Q_DIR/svc.out" 2>"$M6Q_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6Q_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6Q socket service exited early" >&2
    cat "$M6Q_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6Q_SOCK" ] || {
  echo "test: M6Q context socket did not appear" >&2
  cat "$M6Q_DIR/svc.err" >&2 || true
  exit 1
}
M6Q_TOKEN_VALUE=$(cat "$M6Q_TOKEN")

cat >"$M6Q_DIR/script.txt" <<'EOF'
focus ses_q
command run answer question
text Alx
key Left
key Delete
key Home
key Right
key End
key Backspace
text l
text l
key Enter
command run answer question
text Targets=Unit,E2E;Note=custom note
key Enter
command run answer question
text custom answer
key Enter
command run answer question
text discard me
key Escape
code-question-cancel ses_q form_4
code-question-answer ses_q form_5 scope=changed
code-cancel-question ses_q
focus ses_q
key C-x C-f
text abcd
key Left
text X
key Home
text >
key Right
text Z
key End
text !
key Left
key Left
key Delete
key Backspace
key A-Backspace
keys C-a C-k
text cursor.txt
key Enter
text opened-by-prompt
save
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6Q_SOCK" --token-file "$M6Q_TOKEN" --role edit \
  --exit-after-ready --script "$M6Q_DIR/script.txt" --ppm-step-dir "$M6Q_STEPS" \
  --ppm "$M6Q_DIR/m6q.ppm" --width 800 --height 400 \
  >"$M6Q_DIR/m6q.out" 2>"$M6Q_DIR/m6q.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6Q host exited $rc" >&2
  cat "$M6Q_DIR/m6q.out" "$M6Q_DIR/m6q.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6Q_DIR/m6q.err" || {
  echo "test: M6Q host missing ready stage" >&2
  cat "$M6Q_DIR/m6q.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6Q_DIR/m6q.out"; then
  echo "test: M6Q host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6Q_DIR/m6q.out" >&2 || true
  cat "$M6Q_DIR/m6q.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6Q_DIR/m6q.out"; then
  echo "test: M6Q host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6Q_DIR/m6q.out" >&2 || true
  cat "$M6Q_DIR/m6q.out" >&2 || true
  exit 1
fi
if grep -q '^info host_prompt_error ' "$M6Q_DIR/m6q.out"; then
  echo "test: M6Q host prompt reported a parse error" >&2
  grep '^info host_prompt_error ' "$M6Q_DIR/m6q.out" >&2 || true
  exit 1
fi
[ -f "$M6Q_WORK/cursor.txt" ] || { echo "test: M6Q open-file prompt did not create cursor.txt" >&2; exit 1; }
[ "$(cat "$M6Q_WORK/cursor.txt")" = "opened-by-prompt" ] || {
  echo "test: M6Q open-file prompt edit/save content mismatch" >&2
  cat "$M6Q_WORK/cursor.txt" >&2 || true
  exit 1
}
grep -q '^info service_external view=view-1 .*question=form_1 question_title="Choose scope" question_fields=1 question_options=2' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q service_external additive question field counts missing" >&2
  grep '^info service_external ' "$M6Q_DIR/m6q.out" | head -3 >&2 || true
  exit 1
}
grep -q '^info service_question view=view-1 session=ses_q id=form_1 pending=1 title="Choose scope" fields=1$' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q pending question parse/log missing" >&2
  grep '^info service_question ' "$M6Q_DIR/m6q.out" | head -10 >&2 || true
  exit 1
}
grep -q '^info service_question_field view=view-1 id=form_1 index=0 key=scope title="" header="Scope" question="Which files?" description="" custom=0 multiple=0 options=2$' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q question field parse/log mismatch" >&2
  grep '^info service_question_field ' "$M6Q_DIR/m6q.out" | head -10 >&2 || true
  exit 1
}
grep -q '^info service_question_option view=view-1 id=form_1 field=scope index=0 value="all" label="All" description="Everything"$' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q question option parse/log mismatch" >&2
  grep '^info service_question_option ' "$M6Q_DIR/m6q.out" | head -10 >&2 || true
  exit 1
}
grep -q '^info service_question_field view=view-1 id=form_2 index=0 key=Targets title="" header="Targets" question="Which targets?" description="" custom=1 multiple=1 options=2$' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q question.v2 multiselect/custom field parse mismatch" >&2
  grep '^info service_question_field .*id=form_2 ' "$M6Q_DIR/m6q.out" >&2 || true
  exit 1
}
grep -q '^info service_question_field view=view-1 id=form_2 index=1 key=Note title="" header="Note" question="Add a note?" description="" custom=1 multiple=0 options=0$' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q question.v2 note field parse mismatch" >&2
  grep '^info service_question_field .*id=form_2 ' "$M6Q_DIR/m6q.out" >&2 || true
  exit 1
}
grep -q '^info service_question_list view=view-1 session=ses_q count=6 ids=form_1,form_2,form_3,form_4,form_5,form_6$' "$M6Q_DIR/m6q.out" || {
  echo "test: M6Q questions list parse/log missing" >&2
  grep '^info service_question_list ' "$M6Q_DIR/m6q.out" | head -5 >&2 || true
  exit 1
}
node - "$M6Q_DIR/m6q.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], prompts: [], cursors: [], statuses: [], responses: [], results: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = {
        line,
        reqs: pending.reqs,
        prompts: pending.prompts,
        cursors: pending.cursors,
        statuses: pending.statuses,
        responses: pending.responses,
        results: pending.results,
      }
      pending = { reqs: [], prompts: [], cursors: [], statuses: [], responses: [], results: [] }
    }
  }
}
function fail(msg) { console.error('test: M6Q ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(lines, re) { return lines.some(l => re.test(l)) }
function prompt(n, event, text) {
  const re = new RegExp('event=' + event + '$')
  if (!step(n).prompts.some(l => l.includes('text="' + text + '"') && re.test(l)))
    fail('step ' + n + ' missing host_prompt text="' + text + '" event=' + event +
      ' in ' + JSON.stringify(step(n).prompts))
}
function cursor(n, pos, len) {
  const re = new RegExp('cursor=' + pos + ' len=' + len + ' ')
  if (!step(n).cursors.some(l => re.test(l)))
    fail('step ' + n + ' missing host_prompt_cursor cursor=' + pos + ' len=' + len +
      ' in ' + JSON.stringify(step(n).cursors))
}
function status(n, re) {
  if (!has(step(n).statuses, re))
    fail('step ' + n + ' missing host_status ' + re + ' in ' + JSON.stringify(step(n).statuses))
}
function req(n, re) {
  if (!has(step(n).reqs, re))
    fail('step ' + n + ' missing request ' + re + ' in ' + JSON.stringify(step(n).reqs))
}
function noReq(n, re) {
  if (has(step(n).reqs, re))
    fail('step ' + n + ' unexpected request ' + re + ' in ' + JSON.stringify(step(n).reqs))
}
function line(n, re) {
  if (!re.test(step(n).line))
    fail('step ' + n + ' line mismatch ' + re + ': ' + step(n).line)
}
function response(n, re) {
  if (!has(step(n).responses, re))
    fail('step ' + n + ' missing service_response ' + re + ' in ' + JSON.stringify(step(n).responses))
}
// question-answer prompt: single option with cursor editing
prompt(2, 'open', '')
cursor(2, 0, 0)
status(2, /Host prompt \[question-answer\]: form_1 -> /)
prompt(3, 'edit', 'Alx')
cursor(3, 3, 3)
prompt(4, 'edit', 'Alx')
cursor(4, 2, 3)
status(4, /Host prompt \[question-answer\]: form_1 -> Alx \[cursor=2\]"/)
prompt(5, 'edit', 'Al')
cursor(5, 2, 2)
prompt(6, 'edit', 'Al')
cursor(6, 0, 2)
status(6, /Host prompt \[question-answer\]: form_1 -> Al \[cursor=0\]"/)
prompt(7, 'edit', 'Al')
cursor(7, 1, 2)
prompt(8, 'edit', 'Al')
cursor(8, 2, 2)
prompt(9, 'edit', 'A')
cursor(9, 1, 1)
prompt(10, 'edit', 'Al')
cursor(10, 2, 2)
prompt(11, 'edit', 'All')
cursor(11, 3, 3)
prompt(12, 'submit', 'All')
req(12, /op=code-question .*"session":"ses_q","form_id":"form_1","answer":\{"scope":"all"\}/)
response(12, /^info service_response .*ok=1 /)
if (!has(step(12).results, /kind=question-answer action=submit ok=1 response_ok=1 code=$/))
  fail('step 12 missing host_prompt_result success: ' + JSON.stringify(step(12).results))
// question-answer prompt: multi-field/multi-select/custom via question.v2 shape
prompt(13, 'open', '')
cursor(13, 0, 0)
prompt(14, 'edit', 'Targets=Unit,E2E;Note=custom note')
cursor(14, 33, 33)
prompt(15, 'submit', 'Targets=Unit,E2E;Note=custom note')
req(15, /op=code-question .*"session":"ses_q","form_id":"form_2","answer":\{"Targets":\["Unit","E2E"\],"Note":"custom note"\}/)
response(15, /^info service_response .*ok=1 /)
// question-answer prompt: custom single field
prompt(16, 'open', '')
prompt(17, 'edit', 'custom answer')
prompt(18, 'submit', 'custom answer')
req(18, /op=code-question .*"session":"ses_q","form_id":"form_3","answer":\{"note":"custom answer"\}/)
// Escape cancels the window prompt without cancelling the service question
prompt(19, 'open', '')
prompt(20, 'edit', 'discard me')
prompt(21, 'cancel', 'discard me')
noReq(21, /op=code-question /)
// explicit answer/cancel script commands
req(22, /op=code-question .*"session":"ses_q","form_id":"form_4","cancel":true/)
response(22, /^info service_response .*ok=1 /)
req(23, /op=code-question .*"session":"ses_q","form_id":"form_5","answer":\{"scope":"changed"\}/)
response(23, /^info service_response .*ok=1 /)
req(24, /op=code-question .*"session":"ses_q","cancel":true/)
response(24, /^info service_response .*ok=1 /)
// open-file prompt: full cursor/edit key matrix
prompt(26, 'open', '')
cursor(26, 0, 0)
prompt(27, 'edit', 'abcd')
cursor(27, 4, 4)
prompt(28, 'edit', 'abcd')
cursor(28, 3, 4)
status(28, /Host prompt \[open-file\]: abcd \[cursor=3\]"/)
prompt(29, 'edit', 'abcXd')
cursor(29, 4, 5)
prompt(30, 'edit', 'abcXd')
cursor(30, 0, 5)
status(30, /Host prompt \[open-file\]: abcXd \[cursor=0\]"/)
prompt(31, 'edit', '>abcXd')
cursor(31, 1, 6)
prompt(32, 'edit', '>abcXd')
cursor(32, 2, 6)
prompt(33, 'edit', '>aZbcXd')
cursor(33, 3, 7)
prompt(34, 'edit', '>aZbcXd')
cursor(34, 7, 7)
prompt(35, 'edit', '>aZbcXd!')
cursor(35, 8, 8)
prompt(36, 'edit', '>aZbcXd!')
cursor(36, 7, 8)
status(36, /Host prompt \[open-file\]: >aZbcXd! \[cursor=7\]"/)
prompt(37, 'edit', '>aZbcXd!')
cursor(37, 6, 8)
prompt(38, 'edit', '>aZbcX!')
cursor(38, 6, 7)
prompt(39, 'edit', '>aZbc!')
cursor(39, 5, 6)
prompt(40, 'edit', '>!')
cursor(40, 1, 2)
status(40, /Host prompt \[open-file\]: >! \[cursor=1\]"/)
prompt(41, 'edit', '')
cursor(41, 0, 0)
prompt(42, 'edit', 'cursor.txt')
cursor(42, 10, 10)
prompt(43, 'submit', 'cursor.txt')
req(43, /op=open-file .*"path":"cursor.txt","create":true/)
response(43, /^info service_response .*ok=1 /)
line(43, /response_ok=1 .*active_kind=editable active_title="cursor.txt"/)
NODE
check_ppm_ink "$M6Q_STEPS/step-02.ppm" 800 400 50
check_ppm_ink "$M6Q_STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$M6Q_STEPS/step-15.ppm" 800 400 100
check_ppm_ink "$M6Q_STEPS/step-21.ppm" 800 400 100
check_ppm_ink "$M6Q_STEPS/step-36.ppm" 800 400 100
check_ppm_ink "$M6Q_STEPS/step-43.ppm" 800 400 100
check_ppm_ink "$M6Q_DIR/m6q.ppm" 800 400 100
if cmp -s "$M6Q_STEPS/step-01.ppm" "$M6Q_STEPS/step-02.ppm"; then
  echo "test: M6Q question prompt open PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6Q_STEPS/step-02.ppm" "$M6Q_STEPS/step-03.ppm"; then
  echo "test: M6Q question prompt edit PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6Q_STEPS/step-21.ppm" "$M6Q_STEPS/step-22.ppm"; then
  echo "test: M6Q question cancel prompt vs script cancel PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6Q_STEPS/step-42.ppm" "$M6Q_STEPS/step-43.ppm"; then
  echo "test: M6Q open-file prompt submit PPM did not change" >&2
  exit 1
fi
if grep -Fq "$M6Q_TOKEN_VALUE" "$M6Q_DIR"/*.out "$M6Q_DIR"/*.err \
   "$M6Q_DIR"/svc.* "$M6Q_WORK/cursor.txt" "$M6Q_WORK/parser.go" 2>/dev/null; then
  echo "test: M6Q capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: M6Q context died after host detach" >&2; exit 1; }
cat >"$M6Q_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6Q_SOCK" --token-file "$M6Q_TOKEN" --role command \
  --session ses_m6q_quit <"$M6Q_DIR/quit.jsonl" \
  >"$M6Q_DIR/quit.out" 2>"$M6Q_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M6Q service quit exit want 0 got $rc" >&2; cat "$M6Q_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$M6Q_SOCK" ] && [ ! -e "$M6Q_TOKEN" ] || { echo "test: M6Q service cleanup incomplete" >&2; exit 1; }
echo "test: PASS M6 host question fields/answer prompt (option/custom/multifield/multiselect)/cancel + prompt cursor editing + PPM under Weston"


# 10. M6-T15 host Code row cursor/selection rendering, keys/script commands,
#     per-row action activation (diff exact line, permission/question/tool-error
#     focus/fallback), preserved quick keys/scroll, and live selection
#     preservation/clamp under headless Weston.
M6R_DIR="$TMP/m6r"
M6R_RUNTIME="$M6R_DIR/runtime"
M6R_WORK="$M6R_DIR/work"
M6R_SOCK="$M6R_RUNTIME/context.sock"
M6R_TOKEN="$M6R_RUNTIME/token"
M6R_STEPS_A="$M6R_DIR/steps-a"
M6R_STEPS_B="$M6R_DIR/steps-b"
M6R_STEPS_LIVE="$M6R_DIR/steps-live"
M6R_FIXTURE="$SCRIPT_DIR/m6-row.events.jsonl"
mkdir -p "$M6R_RUNTIME" "$M6R_WORK" "$M6R_STEPS_A" "$M6R_STEPS_B" \
         "$M6R_STEPS_LIVE"
chmod 700 "$M6R_RUNTIME"
i=1
while [ "$i" -le 30 ]; do
  printf 'line %d\n' "$i"
  i=$((i + 1))
done >"$M6R_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M6R_RUNTIME" --work "$M6R_WORK" \
  --context-id ctx-host-m6r --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --opencode-fixture "$M6R_FIXTURE" \
  >"$M6R_DIR/svc.out" 2>"$M6R_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6R_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6R socket service exited early" >&2
    cat "$M6R_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6R_SOCK" ] || {
  echo "test: M6R context socket did not appear" >&2
  cat "$M6R_DIR/svc.err" >&2 || true
  exit 1
}
M6R_TOKEN_VALUE=$(cat "$M6R_TOKEN")

cat >"$M6R_DIR/script-a.txt" <<'EOF'
focus ses_main
key ]
key [
key ]
command run code row select
code-row move 2
code-row select 4
code-row select part:call_diff:diff:5
key Enter
key Escape
command run code row activate
scroll 7
text /*edited*/
save
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6R_SOCK" --token-file "$M6R_TOKEN" --role edit \
  --exit-after-ready --script "$M6R_DIR/script-a.txt" \
  --ppm-step-dir "$M6R_STEPS_A" --ppm "$M6R_DIR/m6r-a.ppm" \
  --width 800 --height 400 >"$M6R_DIR/a.out" 2>"$M6R_DIR/a.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6R host A exited $rc" >&2
  cat "$M6R_DIR/a.out" "$M6R_DIR/a.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6R_DIR/a.err" || {
  echo "test: M6R host A missing ready stage" >&2
  cat "$M6R_DIR/a.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6R_DIR/a.out"; then
  echo "test: M6R host A rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6R_DIR/a.out" >&2 || true
  cat "$M6R_DIR/a.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6R_DIR/a.out"; then
  echo "test: M6R host A saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6R_DIR/a.out" >&2 || true
  cat "$M6R_DIR/a.out" >&2 || true
  exit 1
fi
node - "$M6R_DIR/a.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], statuses: [], rows: [], cursors: [], rrows: [], responses: [], prompts: [], codePrompts: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_code_prompt ')) pending.codePrompts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], statuses: [], rows: [], cursors: [], rrows: [], responses: [], prompts: [], codePrompts: [] }
    }
  }
}
function fail(msg) { console.error('test: M6R-A ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function notOne(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function row(n, re) { one(step(n).rows, re, 'step ' + n + ' service_row') }
function status(n, re) { one(step(n).statuses, re, 'step ' + n + ' host_status') }
function req(n, re) { one(step(n).reqs, re, 'step ' + n + ' request') }
function rrow(n, re) { one(step(n).rrows, re, 'step ' + n + ' response_row') }
function prompt(n, re) { one(step(n).prompts, re, 'step ' + n + ' host_prompt') }
function codePrompt(n, re) { one(step(n).codePrompts, re, 'step ' + n + ' host_code_prompt') }
for (let n = 1; n <= 14; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
status(1, /status: Code: Row actions  ses_main/)
row(1, /^info service_row view=view-1 session=ses_main row=0 row_id=part:call_diff kind=tool cells=1 actions=1 selected=1 action_op=open-file label="Open parser.go at line 5"/)
req(2, /op=code-row base_seq=\d+ fields="action":"move","delta":1$/)
rrow(2, /action=move row=1 row_id=part:call_diff:diff:0 row_kind=diff-context/)
row(2, /row=1 row_id=part:call_diff:diff:0 kind=diff-context cells=1 actions=1 selected=1 action_op=open-file/)
if (!/active_title="Code: Row actions"/.test(step(2).line)) fail('step ' + 2 + ' active title mismatch: ' + step(2).line)
req(3, /op=code-row base_seq=\d+ fields="action":"move","delta":-1$/)
rrow(3, /action=move row=0 row_id=part:call_diff row_kind=tool/)
if (!/active_title="Code: Row actions"/.test(step(3).line)) fail('step ' + 3 + ' active title mismatch: ' + step(3).line)
req(4, /op=code-row base_seq=\d+ fields="action":"move","delta":1$/)
if (!/active_title="Code: Row actions"/.test(step(4).line)) fail('step ' + 4 + ' active title mismatch: ' + step(4).line)
req(5, /op=code-row base_seq=\d+ fields="action":"select","row_id":"part:call_diff:diff:0"$/)
rrow(5, /action=select row=1 row_id=part:call_diff:diff:0 row_kind=diff-context/)
req(6, /op=code-row base_seq=\d+ fields="action":"move","delta":2$/)
rrow(6, /action=move row=3 row_id=part:call_diff:diff:2 row_kind=diff-add/)
row(6, /row=3 row_id=part:call_diff:diff:2 kind=diff-add cells=1 actions=1 selected=1 action_op=open-file/)
req(7, /op=code-row base_seq=\d+ fields="action":"select","index":4$/)
rrow(7, /action=select row=4 row_id=part:call_diff:diff:3 row_kind=diff-context/)
row(7, /row=4 row_id=part:call_diff:diff:3 kind=diff-context cells=1 actions=1 selected=1 action_op=open-file/)
req(8, /op=code-row base_seq=\d+ fields="action":"select","row_id":"part:call_diff:diff:5"$/)
rrow(8, /action=select row=6 row_id=part:call_diff:diff:5 row_kind=diff-add/)
row(8, /row=6 row_id=part:call_diff:diff:5 kind=diff-add cells=1 actions=1 selected=1 action_op=open-file label="Open parser.go at line 25"/)
status(8, /status: Code: Row actions  ses_main/)
// Plain Enter opens a fresh Code prompt entry without row activation/open-file.
if (step(9).reqs.filter(l => !/ op=view-inset /.test(l)).length)
  fail('step 9 Enter prompt entry sent a request: ' + JSON.stringify(step(9).reqs))
notOne(step(9).reqs, /op=code-row |op=open-file /, 'step 9 Enter prompt entry')
prompt(9, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/)
codePrompt(9, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-1 source=key result=ok no_mutation=0$/)
// Escape cancels the Enter-opened prompt with no mutation/request.
if (step(10).reqs.filter(l => !/ op=view-inset /.test(l)).length)
  fail('step 10 Escape prompt cancel sent a request: ' + JSON.stringify(step(10).reqs))
prompt(10, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=cancel$/)
// Explicit `code row activate` command keeps exact-line diff activation.
req(11, /op=code-row base_seq=\d+ fields="action":"activate"$/)
notOne(step(11).reqs, /op=open-file /, 'step 11 command activate used code-row activate not surface fallback')
rrow(11, /action=activate row=6 row_id=part:call_diff:diff:5 row_kind=diff-add row_action=open-file path="parser.go" line=25 col=1 focus=view-[0-9][0-9]* opened_view_id=view-3 point_line=24 point_col=0/)
if (!/focus=view-[0-9][0-9]* .*active_kind=editable active_title="parser.go"/.test(step(11).line))
  fail('step 11 did not open parser.go: ' + step(11).line)
if (!/active_kind=editable active_title="parser.go"/.test(step(14).line))
  fail('step 14 save did not stay on parser.go: ' + step(14).line)
NODE
grep -q '^info service_response_row id=.* action=activate .*row_action=open-file path="parser.go" line=25 col=1 .*point_line=24 point_col=0' "$M6R_DIR/a.out" || {
  echo "test: M6R diff row activate exact line/col evidence missing" >&2
  grep '^info service_response_row ' "$M6R_DIR/a.out" >&2 || true
  exit 1
}
[ "$(sed -n '25p' "$M6R_WORK/parser.go")" = '/*edited*/line 25' ] || {
  echo "test: M6R diff activate edit/save line 25 mismatch" >&2
  sed -n '24,26p' "$M6R_WORK/parser.go" >&2 || true
  exit 1
}
[ "$(sed -n '24p' "$M6R_WORK/parser.go")" = 'line 24' ] || {
  echo "test: M6R diff activate touched wrong line" >&2
  exit 1
}
for f in 01 02 08 09 10 11 12 13 14; do
  check_ppm_ink "$M6R_STEPS_A/step-$f.ppm" 800 400 50
done
check_ppm_ink "$M6R_DIR/m6r-a.ppm" 800 400 50
# Code transcript opens bottom-anchored (first_line=4 at 20 rows/23 lines), so
# rows 0/1 are offscreen; key ] moves the selection without changing the
# viewport frame. The visible selection-highlight PPM delta is checked on the
# row4->row6 selections below.
if cmp -s "$M6R_STEPS_A/step-07.ppm" "$M6R_STEPS_A/step-08.ppm"; then
  echo "test: M6R row select diff PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_A/step-08.ppm" "$M6R_STEPS_A/step-09.ppm"; then
  echo "test: M6R Code Enter prompt open PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_A/step-09.ppm" "$M6R_STEPS_A/step-10.ppm"; then
  echo "test: M6R Code prompt cancel PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_A/step-10.ppm" "$M6R_STEPS_A/step-12.ppm"; then
  echo "test: M6R diff row activate open PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_A/step-11.ppm" "$M6R_STEPS_A/step-12.ppm"; then
  echo "test: M6R offscreen edit scroll PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_A/step-12.ppm" "$M6R_STEPS_A/step-13.ppm"; then
  echo "test: M6R diff row edit PPM did not change" >&2
  exit 1
fi

cat >"$M6R_DIR/script-b.txt" <<'EOF'
focus ses_main
code-row select permission:perm_1
command run code row activate
code-row select question:form_1
command run code row activate
focus ses_sub
code-row select part:call_sub_err:tool-error
command run code row activate
focus ses_main
key j
key k
key y
key a
command run permission reject
command run answer question
key Escape
key q
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6R_SOCK" --token-file "$M6R_TOKEN" --role edit \
  --exit-after-ready --script "$M6R_DIR/script-b.txt" \
  --ppm-step-dir "$M6R_STEPS_B" --ppm "$M6R_DIR/m6r-b.ppm" \
  --width 800 --height 400 >"$M6R_DIR/b.out" 2>"$M6R_DIR/b.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6R host B exited $rc" >&2
  cat "$M6R_DIR/b.out" "$M6R_DIR/b.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6R_DIR/b.err" || {
  echo "test: M6R host B missing ready stage" >&2
  cat "$M6R_DIR/b.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6R_DIR/b.out"; then
  echo "test: M6R host B rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6R_DIR/b.out" >&2 || true
  cat "$M6R_DIR/b.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6R_DIR/b.out"; then
  echo "test: M6R host B saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6R_DIR/b.out" >&2 || true
  cat "$M6R_DIR/b.out" >&2 || true
  exit 1
fi
node - "$M6R_DIR/b.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], statuses: [], rows: [], cursors: [], rrows: [], prompts: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], statuses: [], rows: [], cursors: [], rrows: [], prompts: [] }
    }
  }
}
function fail(msg) { console.error('test: M6R-B ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function notOne(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function req(n, re) { one(step(n).reqs, re, 'step ' + n + ' request') }
function rrow(n, re) { one(step(n).rrows, re, 'step ' + n + ' response_row') }
function row(n, re) { one(step(n).rows, re, 'step ' + n + ' service_row') }
function status(n, re) { one(step(n).statuses, re, 'step ' + n + ' host_status') }
function prompt(n, re) { one(step(n).prompts, re, 'step ' + n + ' host_prompt') }
for (let n = 1; n <= 16; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
req(2, /op=code-row .*fields="action":"select","row_id":"permission:perm_1"$/)
rrow(2, /session=ses_main action=select row=8 row_id=permission:perm_1 row_kind=permission/)
row(2, /row=8 row_id=permission:perm_1 kind=permission cells=1 actions=3 selected=1 action_op=code-permission label="Allow once"/)
if (!/active_title="Code: Row actions"/.test(step(2).line)) fail('step ' + 2 + ' active title mismatch: ' + step(2).line)
req(3, /op=code-row .*fields="action":"activate"$/)
notOne(step(3).reqs, /op=code-permission /, 'permission row activate command')
rrow(3, /session=ses_main action=activate row=8 row_id=permission:perm_1 row_kind=permission row_action=focus .*focus=view-1/)
if (!/active_title="Code: Row actions"/.test(step(3).line)) fail('step ' + 3 + ' active title mismatch: ' + step(3).line)
req(4, /op=code-row .*fields="action":"select","row_id":"question:form_1"$/)
rrow(4, /session=ses_main action=select row=11 row_id=question:form_1 row_kind=question/)
row(4, /row=11 row_id=question:form_1 kind=question cells=1 actions=1 selected=1 action_op=code-question label="Skip"/)
if (!/active_title="Code: Row actions"/.test(step(4).line)) fail('step ' + 4 + ' active title mismatch: ' + step(4).line)
req(5, /op=code-row .*fields="action":"activate"$/)
notOne(step(5).reqs, /op=code-question /, 'question row activate command')
rrow(5, /session=ses_main action=activate row=11 row_id=question:form_1 row_kind=question row_action=focus .*focus=view-1/)
status(5, /status: Code: Row actions  ses_main/)
if (!/focus=view-2 .*active_kind=external-stream active_title="Subsession: scan tests \(explore agent\)"/.test(step(6).line))
  fail('step 6 subagent focus mismatch: ' + step(6).line)
req(7, /op=code-row .*fields="action":"select","row_id":"part:call_sub_err:tool-error"$/)
rrow(7, /session=ses_sub action=select row=3 row_id=part:call_sub_err:tool-error row_kind=tool-error/)
row(7, /row=3 row_id=part:call_sub_err:tool-error kind=tool-error cells=1 actions=1 selected=1 action_op=focus label="Focus session"/)
status(7, /status: .*scan tests.*  ses_sub/)
req(8, /op=code-row .*fields="action":"activate"$/)
rrow(8, /session=ses_sub action=activate row=3 row_id=part:call_sub_err:tool-error row_kind=tool-error row_action=focus .*focus=view-2/)
if (!/focus=view-2 .*active_kind=external-stream active_title="Subsession: scan tests \(explore agent\)"/.test(step(8).line))
  fail('step 8 tool-error activate focus mismatch: ' + step(8).line)
req(10, /op=view-scroll .*fields="pane":"pane-0","dy":1$/)
req(11, /op=view-scroll .*fields="pane":"pane-0","dy":-1$/)
req(12, /op=code-permission .*"session":"ses_main","request_id":"perm_1","decision":"once"/)
if (!step(12).cursors.some(l => / selection_row_id=question:form_1 /.test(l)))
  fail('step 12 live permission removal did not preserve selected question row_id: ' +
    JSON.stringify(step(12).cursors.slice(-2)))
req(13, /op=code-permission .*"session":"ses_main","request_id":"perm_2","decision":"always"/)
req(14, /op=code-permission .*"session":"ses_main","request_id":"perm_3","decision":"reject"/)
status(14, /status: Code: Row actions  ses_main/)
NODE
grep -q '^info host_bury action=bury source=key ok=1 result=ok .*buried=view-1 focus=' "$M6R_DIR/b.out" || {
  echo "test: M6R Code q did not bury the Code buffer" >&2
  grep '^info host_bury ' "$M6R_DIR/b.out" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=code-question' "$M6R_DIR/b.out"; then
  echo "test: M6R q/Escape prompt cancel sent an unexpected service question request" >&2
  grep 'window_request .*op=code-question' "$M6R_DIR/b.out" >&2 || true
  exit 1
fi
grep -q '^info host_prompt active=1 kind=question-answer target=form_1 .*event=open$' "$M6R_DIR/b.out" || {
  echo "test: M6R q did not open question-answer prompt" >&2
  grep '^info host_prompt ' "$M6R_DIR/b.out" | tail -5 >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=question-answer target=form_1 .*text="" event=cancel$' "$M6R_DIR/b.out" || {
  echo "test: M6R Escape did not cancel host question prompt only" >&2
  grep '^info host_prompt ' "$M6R_DIR/b.out" | tail -5 >&2 || true
  exit 1
}
grep '^info service_external view=view-1 ' "$M6R_DIR/b.out" | tail -n 1 | \
  grep -q 'permission= prompt_active=1 .*question=form_1 question_title="Choose scope"' || {
  echo "test: M6R quick keys cleared permissions but lost pending question" >&2
  grep '^info service_external view=view-1 ' "$M6R_DIR/b.out" | tail -2 >&2 || true
  exit 1
}
for act in 'key y' 'key a' 'command run permission reject' 'command run answer question' 'key Escape' 'key q'; do
  grep -q "script_step .*command=$act .*response_ok=1" "$M6R_DIR/b.out" || {
    echo "test: M6R quick key step failed: $act" >&2
    grep 'script_step ' "$M6R_DIR/b.out" >&2 || true
    exit 1
  }
done
check_ppm_ink "$M6R_STEPS_B/step-02.ppm" 800 400 50
check_ppm_ink "$M6R_STEPS_B/step-07.ppm" 800 400 50
check_ppm_ink "$M6R_STEPS_B/step-15.ppm" 800 400 50
check_ppm_ink "$M6R_STEPS_B/step-16.ppm" 800 400 50
check_ppm_ink "$M6R_DIR/m6r-b.ppm" 800 400 50
if cmp -s "$M6R_STEPS_B/step-03.ppm" "$M6R_STEPS_B/step-04.ppm"; then
  echo "test: M6R permission->question row selection PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_B/step-06.ppm" "$M6R_STEPS_B/step-07.ppm"; then
  echo "test: M6R subagent tool-error row selection PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_B/step-16.ppm" "$M6R_STEPS_B/step-15.ppm"; then
  echo "test: M6R question prompt open PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_B/step-15.ppm" "$M6R_STEPS_B/step-16.ppm"; then
  echo "test: M6R question prompt cancel PPM did not change" >&2
  exit 1
fi

# Live external update: selection by row_id survives a row removed before it,
# then clamps deterministically when the selected row itself is removed.
cat >"$M6R_DIR/live-cancel-1.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"code-question","session":"ses_main","form_id":"form_1","cancel":true}}
EOF
cat >"$M6R_DIR/live-cancel-2.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"code-question","session":"ses_main","form_id":"form_2","cancel":true}}
EOF
run_m6r_live_cancel() {
  form=$1
  name=$2
  node "$AGENT_CLI" --socket "$M6R_SOCK" --token-file "$M6R_TOKEN" --role edit \
    --source agent --actor m6r-live --session "ses_m6r_$name" \
    <"$M6R_DIR/$name.jsonl" \
    >"$M6R_DIR/$name.out" 2>"$M6R_DIR/$name.err"
  grep -q '"ok":true' "$M6R_DIR/$name.out" || {
    echo "test: M6R live agent cancel $form failed" >&2
    cat "$M6R_DIR/$name.out" "$M6R_DIR/$name.err" >&2 || true
    exit 1
  }
}
wait_m6r_live_step() {
  want=$1
  tries=0
  while ! grep -q "^info script_step index=$want " "$M6R_DIR/live.out" 2>/dev/null; do
    if ! kill -0 "$HPID" 2>/dev/null; then
      echo "test: M6R live host exited before step $want" >&2
      cat "$M6R_DIR/live.out" "$M6R_DIR/live.err" >&2 || true
      exit 1
    fi
    tries=$((tries + 1))
    if [ "$tries" -ge 200 ]; then
      echo "test: M6R live host timed out waiting for step $want" >&2
      cat "$M6R_DIR/live.out" "$M6R_DIR/live.err" >&2 || true
      exit 1
    fi
    sleep 0.05
  done
}
mkfifo "$M6R_DIR/live.fifo"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$M6R_SOCK" --token-file "$M6R_TOKEN" --role edit \
  --exit-after-ready --script "$M6R_DIR/live.fifo" \
  --ppm-step-dir "$M6R_STEPS_LIVE" --ppm "$M6R_DIR/m6r-live.ppm" \
  --width 800 --height 400 \
  >"$M6R_DIR/live.out" 2>"$M6R_DIR/live.err" &
HPID=$!
HLIVE_PID=$HPID
exec 3<>"$M6R_DIR/live.fifo"
printf 'focus ses_main\ncode-row select status\n' >&3
wait_m6r_live_step 2
run_m6r_live_cancel form_1 live-cancel-1
printf 'key C-x\n' >&3
wait_m6r_live_step 3
printf 'key Escape\n' >&3
wait_m6r_live_step 4
printf 'code-row select question:form_2\n' >&3
wait_m6r_live_step 5
run_m6r_live_cancel form_2 live-cancel-2
printf 'key C-x\n' >&3
wait_m6r_live_step 6
printf 'key Escape\n' >&3
wait_m6r_live_step 7
exec 3>&-
set +e
wait "$HPID"
rc=$?
set -e
HPID=""
HLIVE_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: M6R live host exited $rc" >&2
  cat "$M6R_DIR/live.out" "$M6R_DIR/live.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6R_DIR/live.err" || {
  echo "test: M6R live host missing ready stage" >&2
  cat "$M6R_DIR/live.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6R_DIR/live.out"; then
  echo "test: M6R live host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6R_DIR/live.out" >&2 || true
  cat "$M6R_DIR/live.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$M6R_DIR/live.out"; then
  echo "test: M6R live host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$M6R_DIR/live.out" >&2 || true
  cat "$M6R_DIR/live.out" >&2 || true
  exit 1
fi
grep -q '^info service_event .*audit_source=agent audit_actor=m6r-live' "$M6R_DIR/live.out" || {
  echo "test: M6R live host did not receive external agent update" >&2
  grep '^info service_event ' "$M6R_DIR/live.out" | tail -5 >&2 || true
  exit 1
}
node - "$M6R_DIR/live.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], statuses: [], rows: [], cursors: [], rrows: [], events: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info service_row_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], statuses: [], rows: [], cursors: [], rrows: [], events: [] }
    }
  }
}
function fail(msg) { console.error('test: M6R-LIVE ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function req(n, re) { one(step(n).reqs, re, 'step ' + n + ' request') }
function rrow(n, re) { one(step(n).rrows, re, 'step ' + n + ' response_row') }
function status(n, re) { one(step(n).statuses, re, 'step ' + n + ' host_status') }
function cursor(n, re) { one(step(n).cursors, re, 'step ' + n + ' service_row_cursor') }
for (let n = 1; n <= 7; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
req(1, /op=focus /)
req(2, /op=code-row .*fields="action":"select","row_id":"status"$/)
rrow(2, /action=select row=19 row_id=status row_kind=status/)
if (!/active_title="Code: Row actions"/.test(step(2).line)) fail('step ' + 2 + ' active title mismatch: ' + step(2).line)
cursor(3, /view=view-1 .*cursor_row=19 cursor_row_id=status selection_kind=row selection_row=19 selection_row_id=status selection_items=1 selection_item="status" selected=19 rows=20$/)
if (!/active_title="Code: Row actions"/.test(step(3).line)) fail('step ' + 3 + ' active title mismatch: ' + step(3).line)
if (!/active_title="Code: Row actions"/.test(step(4).line)) fail('step ' + 4 + ' active title mismatch: ' + step(4).line)
req(5, /op=code-row .*fields="action":"select","row_id":"question:form_2"$/)
rrow(5, /action=select row=14 row_id=question:form_2 row_kind=question/)
status(5, /status: Code: Row actions  ses_main/)
cursor(6, /view=view-1 .*cursor_row=14 cursor_row_id=question-record:form_2 selection_kind=row selection_row=14 selection_row_id=question-record:form_2 selection_items=1 selection_item="question-record:form_2" selected=14 rows=20$/)
status(6, /status: Code: Row actions  ses_main/)
status(7, /status: Code: Row actions  ses_main/)
NODE
check_ppm_ink "$M6R_STEPS_LIVE/step-02.ppm" 800 400 50
check_ppm_ink "$M6R_STEPS_LIVE/step-03.ppm" 800 400 50
check_ppm_ink "$M6R_STEPS_LIVE/step-05.ppm" 800 400 50
check_ppm_ink "$M6R_STEPS_LIVE/step-06.ppm" 800 400 50
check_ppm_ink "$M6R_DIR/m6r-live.ppm" 800 400 50
if cmp -s "$M6R_STEPS_LIVE/step-02.ppm" "$M6R_STEPS_LIVE/step-03.ppm"; then
  echo "test: M6R live selection-preserve PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6R_STEPS_LIVE/step-05.ppm" "$M6R_STEPS_LIVE/step-06.ppm"; then
  echo "test: M6R live selection-clamp PPM did not change" >&2
  exit 1
fi
if grep -Fq "$M6R_TOKEN_VALUE" "$M6R_DIR"/*.out "$M6R_DIR"/*.err \
   "$M6R_DIR"/svc.* "$M6R_WORK/parser.go" 2>/dev/null; then
  echo "test: M6R capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: M6R context died after host detach" >&2; exit 1; }
cat >"$M6R_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6R_SOCK" --token-file "$M6R_TOKEN" --role command \
  --session ses_m6r_quit <"$M6R_DIR/quit.jsonl" \
  >"$M6R_DIR/quit.out" 2>"$M6R_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M6R service quit exit want 0 got $rc" >&2; cat "$M6R_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$M6R_SOCK" ] && [ ! -e "$M6R_TOKEN" ] || { echo "test: M6R service cleanup incomplete" >&2; exit 1; }
echo "test: PASS M6 host Code row move/select keys+script/diff exact-line activate+focused keys/live preserve-clamp/PPM under Weston"

