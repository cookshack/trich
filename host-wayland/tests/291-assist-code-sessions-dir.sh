#!/bin/sh
# weight: 1600
set -eu

. "$(dirname "$0")/lib.sh"

# 291. Assist Code Sessions are filtered to the buffer's current directory:
# Dir Assist uses the Dir buffer's listing/current dir; File Assist uses the
# opened file's directory. Sessions from other work dirs (including sessions
# absent because they belong to another dir) are not shown; an empty list
# renders the dim None row with no actions. Code Assist still omits the
# Code Sessions section. Both directions are covered by running a service
# rooted at the workspace and another rooted at its subdirectory.

T_DIR="$TMP/assist-code-sessions-dir"
T_FIXTURE="$T_DIR/events.jsonl"
T_SCRIPT_DIR="$T_DIR/steps"
mkdir -p "$T_DIR" "$T_SCRIPT_DIR"

cat >"$T_FIXTURE" <<'JSONL'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_root","title":"Root session","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_root"}}
JSONL

start_and_run() {
  label=$1
  work=$2
  runtime="$T_DIR/$label-runtime"
  sock="$runtime/context.sock"
  token="$runtime/token"
  script="$T_DIR/$label-script.txt"

  mkdir -p "$runtime"
  chmod 700 "$runtime"
  PATH="$PATH" "$GO_WRAPPER" --service socket \
    --runtime-dir "$runtime" --work "$work" \
    --context-id "ctx-assist-code-sessions-dir-$label" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$T_FIXTURE" \
    >"$T_DIR/$label-svc.out" 2>"$T_DIR/$label-svc.err" &
  svc_pid=$!
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 600 ]; do
    if ! kill -0 "$svc_pid" 2>/dev/null; then
      echo "test: 291 $label service exited early" >&2
      cat "$T_DIR/$label-svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$sock" ] || {
    echo "test: 291 $label service socket missing" >&2
    cat "$T_DIR/$label-svc.err" >&2 || true
    exit 1
  }
  token_value=$(cat "$token")
  set +e
  TRICH_SECRET_TOKEN="$token_value" XDG_RUNTIME_DIR="$RUNTIME" \
    PATH="$PATH" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$sock" --token-file "$token" --role edit --work "$work" \
    --exit-after-ready --script "$script" \
    --ppm "$T_DIR/$label.ppm" --width 800 --height 400 \
    >"$T_DIR/$label.out" 2>"$T_DIR/$label.err"
  rc=$?
  set -e
  kill -TERM "$svc_pid" 2>/dev/null || true
  wait "$svc_pid" 2>/dev/null || true
  if [ "$rc" -ne 0 ]; then
    echo "test: 291 $label host exited $rc" >&2
    cat "$T_DIR/$label.out" "$T_DIR/$label.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$T_DIR/$label.err" || {
    echo "test: 291 $label host missing ready stage" >&2
    cat "$T_DIR/$label.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$T_DIR/$label.out"; then
    echo "test: 291 $label rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$T_DIR/$label.out" >&2 || true
    exit 1
  fi
}

ROOT_WORK="$T_DIR/work-root"
SUB_WORK="$ROOT_WORK/sub"
mkdir -p "$SUB_WORK"
printf 'root notes\n' >"$ROOT_WORK/notes.txt"
printf 'sub notes\n' >"$SUB_WORK/inside.txt"

# ---- 1. Sessions belong to the workspace root -----------------------------
cat >"$T_DIR/root-script.txt" <<EOF
assist on
open-dir .
assist sections
open-dir sub
assist sections
open-file $ROOT_WORK/notes.txt 1 1
assist sections
assist row code-sessions 0
assist sections
open-file $SUB_WORK/inside.txt 1 1
assist sections
focus ses_root
assist sections
EOF
start_and_run root "$ROOT_WORK"

node - "$T_DIR/root.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 291 root ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const cs = lines.filter(l => l.startsWith('info host_assist_section ') &&
  / key=code-sessions /.test(l)).map(fields)
if (cs.length !== 4)
  fail('expected 4 code-sessions section logs, got ' + cs.length + ': ' + JSON.stringify(cs))
const expect = [
  { rows: '1', action_rows: '1', heading: 'Code Sessions' }, // Dir at root
  { rows: '1', action_rows: '0', heading: 'Code Sessions' }, // Dir in sub -> None
  { rows: '1', action_rows: '1', heading: 'Code Sessions' }, // File notes.txt (root)
  { rows: '1', action_rows: '0', heading: 'Code Sessions' }, // File sub/inside.txt
]
for (let i = 0; i < expect.length; i++) {
  const s = cs[i]
  for (const k of Object.keys(expect[i])) {
    if (s[k] !== expect[i][k])
      fail('code-sessions state ' + i + ' ' + k + ' mismatch: ' + JSON.stringify(s))
  }
  if (s.scrollbar !== '0') fail('single-row section unexpected scrollbar: ' + JSON.stringify(s))
}
if (!lines.some(l => /^info host_assist_action .* kind=session section=code-sessions row=0 .* target="ses_root" result=switched ok=1 no_mutation=0$/.test(l)))
  fail('file Assist session row click did not switch session')
if (!lines.some(l => /^info window_request .* op=focus .*fields="session":"ses_root"$/.test(l)))
  fail('file Assist session click did not request focus')
if (!lines.some(l => /^info host_assist .* surface=code-session .* mode=code .* sections=2 .* text="Assist Code: Subagents, Subsessions"/.test(l)))
  fail('Code Assist summary missing or unexpectedly gained Code Sessions')
if (lines.some(l => /^info host_assist .* surface=code-session .* sections=[3-9] /.test(l)))
  fail('Code Assist unexpectedly exported Code Sessions section')
console.log('  root service Dir/File filtering + file row click PASS')
NODE
check_ppm_ink "$T_DIR/root.ppm" 800 400 50

# ---- 2. Sessions belong to the workspace subdirectory ---------------------
cat >"$T_DIR/sub-script.txt" <<EOF
assist on
open-dir .
assist sections
open-dir ..
assist sections
open-file $ROOT_WORK/notes.txt 1 1
assist sections
open-file $SUB_WORK/inside.txt 1 1
assist sections
EOF
start_and_run sub "$SUB_WORK"

node - "$T_DIR/sub.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 291 sub ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const cs = lines.filter(l => l.startsWith('info host_assist_section ') &&
  / key=code-sessions /.test(l)).map(fields)
if (cs.length !== 4)
  fail('expected 4 code-sessions section logs, got ' + cs.length + ': ' + JSON.stringify(cs))
const actions = [ '1', '0', '0', '1' ]
for (let i = 0; i < actions.length; i++) {
  if (cs[i].rows !== '1' || cs[i].action_rows !== actions[i] ||
      cs[i].heading !== 'Code Sessions')
    fail('code-sessions state ' + i + ' mismatch: ' + JSON.stringify(cs[i]))
}
console.log('  sub-directory service Dir/File filtering PASS')
NODE
check_ppm_ink "$T_DIR/sub.ppm" 800 400 50

echo "test: PASS Assist Code Sessions current-dir filtering"
