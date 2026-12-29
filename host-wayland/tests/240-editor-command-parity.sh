#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 240. Bred editor/keyboard command-registry parity (GAP-20): core/key
# motions, insert/delete, page-or-self-insert and self-insert commands work
# through command/A-x/profile bindings and are discoverable in command list.

EP_DIR="$TMP/editor-commands"
EP_RUNTIME="$EP_DIR/runtime"
EP_WORK="$EP_DIR/work"
EP_SOCK="$EP_RUNTIME/context.sock"
EP_TOKEN="$EP_RUNTIME/token"
EP_CFG="$EP_DIR/profile-config.json"
mkdir -p "$EP_RUNTIME" "$EP_WORK" "$EP_DIR/steps"
chmod 700 "$EP_RUNTIME"
i=1
: >"$EP_WORK/cmd.txt"
while [ "$i" -le 60 ]; do
  printf '%02d alpha beta\n' "$i" >>"$EP_WORK/cmd.txt"
  i=$((i + 1))
done
cat >"$EP_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"EditorCommands","options":{},"commands":[],"bindings":[{"key":"z","command":"self insert"},{"key":"q","command":"page forward or self insert"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$EP_CFG"
"$GO_WRAPPER" --service socket --runtime-dir "$EP_RUNTIME" \
  --work "$EP_WORK" --context-id ctx-host-editor-commands --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$EP_DIR/svc.out" 2>"$EP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$EP_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: editor commands service exited early" >&2
    cat "$EP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$EP_SOCK" ] || {
  echo "test: editor commands socket missing" >&2
  cat "$EP_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$EP_DIR/script.txt" <<'SCRIPT'
command list
open-file cmd.txt 1 1
point 0
command run line end
command run line start
command run forward
command run backward
command run word forward
command run word backward
command run next line
command run previous line
command run delete next char
command run delete previous char
key A-x
text line end
key Enter
key z
command run line end
key q
command run page forward
key q
command run page forward or self insert
command run page backward or self insert
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$EP_SOCK" --token-file "$EP_TOKEN" --role edit \
  --work "$EP_WORK" --profile-config "$EP_CFG" \
  --exit-after-ready --script "$EP_DIR/script.txt" \
  --ppm "$EP_DIR/final.ppm" --width 800 --height 400 \
  >"$EP_DIR/run.out" 2>"$EP_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: editor commands host exited $rc" >&2
  cat "$EP_DIR/run.out" "$EP_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$EP_DIR/run.err" || {
  echo "test: editor commands host missing ready stage" >&2
  cat "$EP_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$EP_DIR/run.out"; then
  echo "test: editor commands script step failed" >&2
  grep 'script_step .*response_ok=0' "$EP_DIR/run.out" >&2 || true
  exit 1
fi
node - "$EP_DIR/run.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: editor commands ' + msg); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
for (const [name, key] of [
  [ 'line end', 'C-e' ], [ 'line start', 'C-a' ],
  [ 'forward', 'C-f' ], [ 'backward', 'C-b' ],
  [ 'word forward', 'A-f' ], [ 'word backward', 'A-b' ],
  [ 'next line', 'C-n' ], [ 'previous line', 'C-p' ],
  [ 'delete next char', 'Delete' ], [ 'delete previous char', 'Backspace' ],
  [ 'self insert', '' ], [ 'page forward or self insert', '' ],
  [ 'page backward or self insert', '' ]
]) {
  one(new RegExp(' host_command_list index=\\d+ name="' + name +
      '" key="' + key + '" contexts=service,core description="[^"]+" modes='),
      'command-list ' + name)
}
for (const [hostCmd, coreCmd] of [
  [ 'line end', 'line end' ], [ 'line start', 'line start' ],
  [ 'forward', 'forward char' ], [ 'backward', 'backward char' ],
  [ 'word forward', 'word forward' ], [ 'word backward', 'word backward' ],
  [ 'next line', 'next line' ], [ 'previous line', 'previous line' ],
  [ 'delete next char', 'delete-char' ],
  [ 'delete previous char', 'delete-backward' ]
]) {
  one(new RegExp('^info host_command kind=execute command="' + hostCmd +
      '" source=direct context=service ok=1 result=ok'), hostCmd + ' command')
  one(new RegExp('^info window_event .*event=\\["command","' + coreCmd + '"'), coreCmd + ' edit')
}
one(/^info host_command kind=execute command="line end" source=prompt context=service ok=1 result=ok/, 'A-x line end')
one(/^info profile_binding key="z" command="self insert" source=key$/, 'z self insert binding')
one(/^info host_command kind=execute command="self insert" source=key context=service ok=1 result=ok/, 'self insert command')
one(/^info window_event .*event=\["command","insert","z"\]/, 'self insert z edit')
one(/^info profile_binding key="q" command="page forward or self insert" source=key$/, 'q page-or-self binding')
one(/^info host_command kind=execute command="page forward or self insert" source=key context=service ok=1 result=ok/, 'page-or-self key command')
one(/^info window_event .*event=\["command","insert","q"\]/, 'page-or-self self-insert branch')
one(/^info host_command kind=execute command="page forward or self insert" source=direct context=service ok=1 result=ok/, 'page-or-self direct command')
one(/^info host_command kind=execute command="page backward or self insert" source=direct context=service ok=1 result=ok/, 'page-backward-or-self direct command')
if (lines.filter(l => /^info window_event .*event=\["command","page forward"\]/.test(l)).length < 3)
  fail('page-or-self did not page forward after paging state')
one(/^info window_event .*event=\["command","page backward"\]/, 'page-or-self page backward')
console.log('  editor command registry/A-x/profile/self-insert/page-or-self assertions PASS')
NODE
[ -s "$EP_DIR/final.ppm" ] || {
  echo "test: editor commands PPM missing" >&2
  exit 1
}
check_ppm_ink "$EP_DIR/final.ppm" 800 400 100
cat >"$EP_DIR/quit.jsonl" <<'JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSON
node "$AGENT_CLI" --socket "$EP_SOCK" --token-file "$EP_TOKEN" --role command \
  --session ses_ep_quit <"$EP_DIR/quit.jsonl" \
  >"$EP_DIR/quit.out" 2>"$EP_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: editor commands service quit exit $rc" >&2
  cat "$EP_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS 240 editor command registry parity (moves/insert/delete/A-x/profile/page-or-self)"
