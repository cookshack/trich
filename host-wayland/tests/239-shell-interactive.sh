#!/bin/sh
# weight: 3000
set -eu

. "$(dirname "$0")/lib.sh"

# 239. GAP-03 native persistent interactive Shell buffer (Bred js/shell.mjs
# equivalent; JS eval split to a separate gap): open/reuse, command entry,
# streaming/async finish, cwd/exit/busy state, Up/Down/A-p/A-n history,
# previous/next/rerun/clear/interrupt/close, errors, token/env/secret/restore
# non-leak, and PPM ink evidence.

SHELL_DIR="$TMP/shell239"
SHELL_WORK="$SHELL_DIR/work"
SHELL_SECRET="HOSTSHELL_CONTENT_SECRET_239"
SHELL_ENV_SECRET="HOSTSHELL_ENV_SECRET_239"
mkdir -p "$SHELL_WORK/sub"
printf 'alpha\n' >"$SHELL_WORK/sub/a.txt"
printf 'root\n' >"$SHELL_WORK/root.txt"
printf 'content %s\n' "$SHELL_SECRET" >"$SHELL_WORK/secret.txt"

SHELL_PID=""
stop_service() {
  if [ -n "${SHELL_PID:-}" ]; then
    kill -TERM "$SHELL_PID" 2>/dev/null || true
    wait "$SHELL_PID" 2>/dev/null || true
    SHELL_PID=""
  fi
}

start_service() {
  name=$1
  d="$SHELL_DIR/$name"
  mkdir -p "$d/runtime" "$d/steps"
  chmod 700 "$d/runtime"
  TRICH_SECRET_TOKEN="$SHELL_ENV_SECRET" API_KEY="$SHELL_ENV_SECRET" \
    "$GO_WRAPPER" --service socket --runtime-dir "$d/runtime" \
    --work "$SHELL_WORK" --context-id "ctx-239-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --restore-file "$d/restore.json" \
    >"$d/svc.out" 2>"$d/svc.err" &
  SHELL_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SHELL_PID" 2>/dev/null; then
      echo "test: 239 service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 239 service $name socket missing" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
}

run_host() {
  name=$1
  script=$2
  shift 2
  d="$SHELL_DIR/$name"
  start_service "$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
    --socket "$d/runtime/context.sock" --token-file "$d/runtime/token" \
    --role edit --work "$SHELL_WORK" --exit-after-ready --script "$script" \
    --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 239 host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" "$d/svc.err" >&2 || true
    stop_service
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 239 host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    stop_service
    exit 1
  }
}

query_service() {
  name=$1
  req=$2
  out=$3
  d="$SHELL_DIR/$name"
  printf '%s\n' "$req" >"$d/query.jsonl"
  node "$AGENT_CLI" --socket "$d/runtime/context.sock" \
    --token-file "$d/runtime/token" --role command \
    --session "ses_239_$name" <"$d/query.jsonl" >"$out" 2>"$out.err"
}

fail() { echo "test: 239 $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
has_fixed() { grep -Fq -- "$2" "$1" || fail "$3 (missing: $2)"; }

# ---- live: open/reuse, typed entry, cwd, streaming, history keys/commands,
# ---- output transcript, env/secret/restore non-leak and PPM ink.
cat >"$SHELL_DIR/live.txt" <<'SCRIPT'
command list
open-file sub/a.txt 1 1
command run shell
text pwd
key Enter
shell wait-idle 5000
shell status
text cd ..
key Enter
shell wait-idle 5000
shell status
text printf 'start'; sleep 0.30; printf 'end'
key Enter
shell status
shell wait-idle 5000
shell status
text echo one
key Enter
shell wait-idle 5000
text echo two
key Enter
shell wait-idle 5000
key Up
key A-p
key Down
key A-n
text echo after-history
key Enter
shell wait-idle 5000
command run shell previous
command run shell next
text env
key Enter
shell wait-idle 5000
text cat secret.txt
key Enter
shell wait-idle 5000
command run shell
shell status
SCRIPT
run_host live "$SHELL_DIR/live.txt" --theme dark
L="$SHELL_DIR/live/host.out"

# Command registry includes interactive shell commands and existing scib.
has_re "$L" 'host_command_list .* name="shell" key="" contexts=service description="Open or reuse the persistent interactive Shell buffer" modes=global$' "shell command list"
has_re "$L" 'host_command_list .* name="shell run" key="" contexts=service .*modes=output$' "shell run command list"
has_re "$L" 'host_command_list .* name="shell previous" key="" contexts=service .*modes=output$' "shell previous command list"
has_re "$L" 'host_command_list .* name="shell next" key="" contexts=service .*modes=output$' "shell next command list"
has_re "$L" 'host_command_list .* name="shell clear" key="" contexts=service .*modes=output$' "shell clear command list"
has_re "$L" 'host_command_list .* name="shell command in buffer" key="" contexts=service .*modes=global$' "shell command in buffer preserved"
# shell-open request, prompt focus, cwd and metadata.
has_re "$L" 'window_request .*op=shell-open ' "shell-open request"
has_re "$L" 'host_shell action=open view=view-[0-9]+ ok=1 response_ok=1 code= interactive=1 running=1 busy=0 status=running exit_code=- command_exit_code=- cwd="sub" lines=1 direction=- source=direct no_mutation=0' "shell open cwd sub"
has_re "$L" 'service_output .*kind=output surface=shell .*cwd=sub status=running exit=- running=1 .*interactive=1 busy=0 command_exit_code=-' "interactive shell output metadata"
has_re "$L" 'host_output_footer .*footer_visible=0 .*interactive=1 ' "interactive shell has no duplicate busy footer"
has_re "$L" 'host_modeline surface=output .* label="Shell".* dir="/[^"]+"' "shell modeline dir is absolute"
# Buffer line typing + Enter derives command; output streams and finishes.
has_re "$L" 'window_event type=apply .*event=\["type","pwd"\]' "typed pwd into prompt line"
has_re "$L" 'host_shell action=enter view=view-[0-9]+ ok=1 response_ok=1 code= interactive=1 running=1 busy=[01] .*cwd="sub".*direction=- source=key' "Enter submits shell command"
has_re "$L" 'service_output .*status=running exit=- running=1 .*interactive=1 busy=0 .*command_exit_code=0' "finish state exit 0"
# cwd updates after cd ..
has_re "$L" 'host_shell action=enter .* interactive=1 running=1 busy=[01] .*source=key' "cd Enter submits"
has_re "$L" 'service_output .*cwd=\. status=running exit=- running=1 .*interactive=1 busy=0 command_exit_code=0' "cwd updated after cd"
# Streaming/asynchronous command: submit returns/logs busy, wait-idle finishes.
has_re "$L" 'host_shell action=status .*interactive=1 running=1 busy=1 .*source=script' "status sees busy command"
has_re "$L" 'service_output .*interactive=1 busy=1 command_exit_code=-' "streaming busy metadata"
has_re "$L" 'host_shell action=status .*interactive=1 running=1 busy=0 .*source=script' "status sees idle after finish"
# History keys/directions and commands.
has_re "$L" 'host_shell action=history .*direction=previous source=key' "Up history previous"
has_re "$L" 'host_shell action=history .*direction=next source=key' "Down history next"
has_re "$L" 'host_shell action=history .*direction=previous source=direct' "shell previous command"
has_re "$L" 'host_shell action=history .*direction=next source=direct' "shell next command"
# shell-open reuse returns the same singleton view id.
has_re "$L" 'host_shell action=open view=view-[0-9]+ ok=1 response_ok=1 code= interactive=1 running=1 busy=0 .*source=direct no_mutation=0' "shell open reuse live"
node - "$L" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
const ids = new Set()
const reqs = []
for (const l of lines) {
  if (l.startsWith('info host_shell action=open ')) {
    const m = l.match(/ view=(view-\d+)/)
    if (m) ids.add(m[1])
  }
  if (l.startsWith('info window_request ')) {
    const m = l.match(/ op=([^ ]+) /)
    if (m) reqs.push(m[1])
  }
}
if (ids.size !== 1) fail('shell view was not reused as one singleton: ' + JSON.stringify([...ids]))
for (const op of ['shell-open', 'shell-input']) {
  if (!reqs.includes(op)) fail('missing window_request op ' + op + ' in ' + JSON.stringify(reqs))
}
if (lines.some(l => l.includes('window_request') && l.includes('op=shell-input') && l.includes('"input"')))
  fail('shell-input explicit input leaked into window_request log')
console.log('  shell 239 singleton reuse/request assertions PASS')
NODE

# Inspect live service transcript + restore metadata before stopping service.
d="$SHELL_DIR/live"
query_service live '{"id":"v","op":"view"}' "$d/view.json"
query_service live '{"id":"rs","op":"restore-save"}' "$d/restore.out"
query_service live '{"id":"h","op":"hello"}' "$d/hello.json"
node - "$d/view.json" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').map(l => JSON.parse(l))
const res = lines.find(x => x.id === 'v')
if (!res || !res.ok) { console.error('test: 239 view query failed'); process.exit(1) }
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
const v = res.view
const entry = v.views.find(e => e.id === v.active_view)
if (!entry) fail('active interactive view missing')
if (entry.kind !== 'output' || entry.surface !== 'shell' || entry.title !== 'Shell' ||
    !entry.editable || !entry.output || entry.output.interactive !== true ||
    entry.output.running !== true || entry.output.busy === true ||
    entry.output.status !== 'running' || entry.output.cwd !== '.')
  fail('interactive view metadata mismatch: ' + JSON.stringify({k:entry.kind,s:entry.surface,t:entry.title,o:entry.output}))
const text = (entry.lines || []).join('\n')
for (const needle of [
  '$ pwd', '$ cd ..', '$ echo one', '$ echo two',
  '$ echo after-history', '$ env', '$ cat secret.txt'
]) {
  if (!text.includes(needle)) fail('transcript missing ' + JSON.stringify(needle) + ': ' + JSON.stringify(text.slice(0, 500)))
}
if (!text.includes('startend')) fail('streamed output missing start/end: ' + JSON.stringify(text.slice(-400)))
if (!text.includes('HOSTSHELL_CONTENT_SECRET_239')) fail('cat output missing')
if (text.includes('HOSTSHELL_ENV_SECRET_239')) fail('filtered env secret leaked into shell output')
if (!text.endsWith('$ ')) fail('final prompt missing: ' + JSON.stringify(text.slice(-60)))
console.log('  shell 239 transcript/history/cwd/streaming assertions PASS')
NODE
node - "$d/restore.json" <<'NODE'
const Fs = require('fs')
const raw = Fs.readFileSync(process.argv[2], 'utf8')
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
for (const bad of ['HOSTSHELL_CONTENT_SECRET_239', 'HOSTSHELL_ENV_SECRET_239',
                   'echo after-history', 'cat secret.txt', 'startend', 'pwd']) {
  if (raw.includes(bad)) fail('restore file leaked ' + JSON.stringify(bad))
}
const rf = JSON.parse(raw)
const out = rf.views.find(v => v.kind === 'output')
if (!out || !out.interactive || out.surface !== 'shell' || out.title !== 'Shell')
  fail('restore interactive marker missing: ' + JSON.stringify(out))
console.log('  shell 239 restore identity/non-persistence assertions PASS')
NODE
has_re "$d/hello.json" '"capabilities":\[.*"shell-open".*"shell-input"' "hello shell capabilities"

# PPM: shell transcript renders ink and changes from the source file frame.
[ -s "$d/steps/step-02.ppm" ] || fail "live step-02 PPM missing"
[ -s "$d/final.ppm" ] || fail "live final PPM missing"
check_ppm_ink "$d/final.ppm" 800 400 100
if cmp -s "$d/steps/step-02.ppm" "$d/final.ppm"; then
  fail "shell rendered frame did not change from source buffer"
fi

# Logs/restore/workspace/token/secret non-leak (explicit view response file
# contains displayed shell output and is intentionally excluded).
for f in "$d/host.out" "$d/host.err" "$d/svc.out" "$d/svc.err" \
         "$d/restore.json" "$SHELL_WORK/root.txt" "$SHELL_WORK/sub/a.txt"; do
  [ -f "$f" ] || continue
  if grep -Fq "$SHELL_SECRET" "$f"; then fail "shell output secret leaked into $f"; fi
  if grep -Fq "$SHELL_ENV_SECRET" "$f"; then fail "shell env secret leaked into $f"; fi
  if grep -Fq "$(cat "$d/runtime/token")" "$f"; then fail "shell capability token leaked into $f"; fi
done
[ "$(cat "$SHELL_WORK/secret.txt")" = "content $SHELL_SECRET" ] || fail "shell altered secret.txt"
stop_service

# ---- main: interactive-only commands context mismatch, clear, interrupt,
# ---- exit, g rerun, live shell-open reuse; clear/restart discards old text.
cat >"$SHELL_DIR/main.txt" <<'SCRIPT'
open-file sub/a.txt 1 1
command run shell clear
command run shell previous
command run shell next
command run shell
text echo before-clear
key Enter
shell wait-idle 5000
command run shell previous
command run shell next
shell status
command run shell clear
shell status
text sleep 5
key Enter
command run shell interrupt
shell wait-idle 5000
shell status
text echo survived
key Enter
shell wait-idle 5000
text exit 4
key Enter
shell wait-idle 5000
shell status
key g
shell wait-idle 5000
shell status
text echo rerun-ok
key Enter
shell wait-idle 5000
command run shell
shell status
SCRIPT
run_host main "$SHELL_DIR/main.txt" --theme dark
M="$SHELL_DIR/main/host.out"
has_re "$M" 'host_command kind=execute command="shell clear" source=direct context=service ok=0 result=context_mismatch' "shell clear context mismatch"
has_re "$M" 'host_command kind=execute command="shell previous" source=direct context=service ok=0 result=context_mismatch' "shell previous context mismatch"
has_re "$M" 'host_command kind=execute command="shell next" source=direct context=service ok=0 result=context_mismatch' "shell next context mismatch"
has_re "$M" 'host_shell action=clear .*ok=1 response_ok=1 .*lines=1 .*source=direct' "shell clear command"
has_re "$M" 'host_command kind=execute command="shell interrupt" source=direct context=service ok=1 result=ok' "shell interrupt command"
has_re "$M" 'service_output .*status=running exit=- running=1 .*interactive=1 busy=1 .*command_exit_code=-' "sleep busy before interrupt"
has_re "$M" 'service_output .*status=running exit=- running=1 .*interactive=1 busy=0 .*command_exit_code=130' "interrupted command exit 130 shell alive"
has_re "$M" 'service_output .*status=exited exit=4 running=0 .*interactive=1 busy=0 .*command_exit_code=4' "exit 4 metadata"
has_re "$M" 'host_output_footer .*kind=shell state=exit running=0 exit_code=4 status=exited .*footer_icon=cross footer_text="4" .*modeline_busy="exit 4".* interactive=1 busy=0' "exit 4 footer"
has_re "$M" 'host_shell action=rerun view=view-[0-9]+ ok=1 response_ok=1 code= interactive=1 running=1 busy=0 status=running exit_code=- command_exit_code=- cwd="sub" lines=1 direction=- source=key' "g rerun restarts shell"
has_re "$M" 'host_shell action=open view=view-[0-9]+ ok=1 response_ok=1 code= interactive=1 running=1 busy=0 .*source=direct no_mutation=0' "shell open reuse after rerun"
d="$SHELL_DIR/main"
query_service main '{"id":"v","op":"view"}' "$d/view.json"
query_service main '{"id":"rs","op":"restore-save"}' "$d/restore.out"
node - "$d/view.json" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').map(l => JSON.parse(l))
const res = lines.find(x => x.id === 'v')
const entry = res.view.views.find(e => e.id === res.view.active_view)
const text = (entry.lines || []).join('\n')
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
if (!text.includes('rerun-ok')) fail('rerun output missing: ' + JSON.stringify(text))
if (text.includes('before-clear') || text.includes('survived'))
  fail('rerun did not clear previous transcript: ' + JSON.stringify(text))
if (!text.endsWith('$ ')) fail('rerun final prompt missing: ' + JSON.stringify(text.slice(-60)))
console.log('  shell 239 clear/interrupt/exit/rerun transcript assertions PASS')
NODE
node - "$d/restore.json" <<'NODE'
const Fs = require('fs')
const raw = Fs.readFileSync(process.argv[2], 'utf8')
for (const bad of ['before-clear', 'survived', 'rerun-ok', 'HOSTSHELL_ENV_SECRET_239']) {
  if (raw.includes(bad)) { console.error('test: 239 main restore leaked ' + bad); process.exit(1) }
}
console.log('  shell 239 main restore non-persistence PASS')
NODE
for f in "$d/host.out" "$d/host.err" "$d/svc.out" "$d/svc.err" "$d/restore.json"; do
  [ -f "$f" ] || continue
  if grep -Fq "$SHELL_ENV_SECRET" "$f" || grep -Fq "$(cat "$d/runtime/token")" "$f"; then
    fail "main token/env secret leaked into $f"
  fi
done
stop_service

# ---- errors: exited process rejects input/typing, g/shell rerun recovers,
# ---- script hooks and blank Enter.
cat >"$SHELL_DIR/errors.txt" <<'SCRIPT'
open-file root.txt 1 1
command run shell
shell input echo via-script
shell wait-idle 5000
shell history previous
shell history next
shell input   
shell wait-idle 5000
text exit 5
key Enter
shell wait-idle 5000
shell status
key Enter
text echo blocked
key g
shell wait-idle 5000
shell status
text echo recovered
key Enter
shell wait-idle 5000
command run shell
shell status
SCRIPT
run_host errors "$SHELL_DIR/errors.txt" --theme dark
E="$SHELL_DIR/errors/host.out"
has_re "$E" 'host_shell action=enter .*busy=[01] .*direction=- source=script' "script shell input submits"
has_re "$E" 'host_shell action=history .*direction=previous source=script' "script history previous"
has_re "$E" 'host_shell action=history .*direction=next source=script' "script history next"
has_re "$E" 'service_output .*status=exited exit=5 running=0 .*interactive=1 busy=0 .*command_exit_code=5' "script exit 5 metadata"
has_re "$E" 'host_shell action=enter view=view-[0-9]+ ok=1 response_ok=0 code=event_failed .*status=exited exit_code=5 .*no_mutation=1' "Enter on exited shell rejected"
has_re "$E" 'host_output_footer .*kind=shell state=exit running=0 exit_code=5 status=exited .*footer_icon=cross footer_text="5" .*modeline_busy="exit 5".* interactive=1 busy=0' "exit 5 footer"
has_re "$E" 'service_response .*ok=0 .*code=event_failed' "typing on exited shell rejected"
has_re "$E" 'host_shell action=rerun .*interactive=1 running=1 busy=0 status=running exit_code=- command_exit_code=- .*source=key' "g rerun after exit 5"
has_re "$E" 'host_shell action=open .*interactive=1 running=1 busy=0 .*source=direct' "shell open after rerun reuses"
node - "$E" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
if (lines.some(l => l.includes('window_request') && l.includes('op=shell-input') && l.includes('via-script')))
  fail('script shell input text leaked into window_request log')
if (lines.some(l => l.includes('host_shell action=enter') && l.includes('via-script')))
  fail('script shell input text leaked into host_shell log')
console.log('  shell 239 error/validation assertions PASS')
NODE
d="$SHELL_DIR/errors"
query_service errors '{"id":"v","op":"view"}' "$d/view.json"
query_service errors '{"id":"rs","op":"restore-save"}' "$d/restore.out"
node - "$d/view.json" "$d/restore.json" <<'NODE'
const Fs = require('fs')
const res = Fs.readFileSync(process.argv[2], 'utf8').trim().split('\n')
  .map(l => JSON.parse(l)).find(x => x.id === 'v')
const entry = res.view.views.find(e => e.id === res.view.active_view)
const text = (entry.lines || []).join('\n')
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
if (!text.includes('$ echo recovered'))
  fail('errors transcript missing recovered: ' + JSON.stringify(text))
if (text.includes('$ echo blocked') || text.includes('$ echo via-script'))
  fail('blocked/pre-rerun command should have been cleared: ' + JSON.stringify(text))
const raw = Fs.readFileSync(process.argv[3], 'utf8')
for (const bad of ['via-script', 'echo blocked', 'recovered']) {
  if (raw.includes(bad)) fail('errors restore leaked ' + JSON.stringify(bad))
}
console.log('  shell 239 error transcript/restore non-persistence PASS')
NODE
for f in "$d/host.out" "$d/host.err" "$d/svc.out" "$d/svc.err" "$d/restore.json"; do
  [ -f "$f" ] || continue
  if grep -Fq "$SHELL_ENV_SECRET" "$f" || grep -Fq "$(cat "$d/runtime/token")" "$f"; then
    fail "errors token/env secret leaked into $f"
  fi
done
stop_service

# ---- close: close-buffer kills persistent shell view while keeping other
# ---- buffer; subsequent shell open creates a fresh singleton.
cat >"$SHELL_DIR/close.txt" <<'SCRIPT'
open-file root.txt 1 1
command run shell
shell status
text echo before-close
key Enter
shell wait-idle 5000
open-file root.txt 1 1
command run shell
shell status
key C-x k
shell status
command run shell
shell status
SCRIPT
run_host close "$SHELL_DIR/close.txt" --theme dark
C="$SHELL_DIR/close/host.out"
has_re "$C" 'host_shell_status active=1 kind=output .*source=script' "close status live"
has_re "$C" 'host_command kind=execute command="close buffer" source=key context=service ok=1 result=ok' "C-x k closes shell buffer"
has_re "$C" 'host_shell action=open .*interactive=1 running=1 busy=0 .*lines=[0-9]+ .*source=direct no_mutation=0' "close reuses before close"
has_re "$C" 'host_shell_status active=0 kind=[a-z-]+ .*source=script' "close status inactive"
node - "$C" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 239 ' + m); process.exit(1) }
const opens = lines.filter(l => l.startsWith('info host_shell action=open '))
const ids = opens.map(l => (l.match(/ view=(view-\d+)/) || [])[1]).filter(Boolean)
if (ids.length < 2) fail('missing close/open logs: ' + JSON.stringify(opens))
if (ids[0] !== ids[1]) fail('reuse before close changed view: ' + JSON.stringify(ids))
if (ids[2] && ids[2] === ids[0]) fail('fresh shell after close reused closed view id: ' + JSON.stringify(ids))
console.log('  shell 239 close/reopen singleton assertions PASS')
NODE
d="$SHELL_DIR/close"
for f in "$d/host.out" "$d/host.err" "$d/svc.out" "$d/svc.err"; do
  [ -f "$f" ] || continue
  if grep -Fq "$(cat "$d/runtime/token")" "$f"; then fail "close token leaked into $f"; fi
done
stop_service

echo "test: PASS 239 persistent interactive Shell buffer (open/reuse/entry/stream/cwd/history/clear/interrupt/exit/rerun/close/restore/secrets/PPM)"
