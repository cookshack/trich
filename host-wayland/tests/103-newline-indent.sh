#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Enter/newline editing parity: command registry/A-x/describe-key/profile,
# script hooks, Enter newline+indent, C-j/A-j plain new line, JsDoc/comment
# slash close, self-insert '}' indent, editable vs Dir/Code/prompt routing,
# PPM/token non-leak (legacy + windowed service hosts).
NI_DIR="$TMP/newline"
NI_RUNTIME="$NI_DIR/runtime"
NI_WORK="$NI_DIR/work"
NI_SOCK="$NI_RUNTIME/context.sock"
NI_TOKEN="$NI_RUNTIME/token"
NI_CFG="$NI_DIR/profile-config.json"
NI_STEPS="$NI_DIR/steps"
mkdir -p "$NI_RUNTIME" "$NI_WORK" "$NI_STEPS" "$NI_WORK/cmds"
chmod 700 "$NI_RUNTIME"
printf 'function f() {\n  foo();\n    \n}\n' >"$NI_WORK/a.js"
printf '/**\n * hi\n * ' >"$NI_WORK/doc.js"
printf '  x\r\ny\r\n' >"$NI_WORK/crlf.txt"
printf 'if (x) {' >"$NI_WORK/hook.js"
printf 'if (x) {' >"$NI_WORK/prof.js"
printf 'x\n' >"$NI_WORK/prof2.js"
printf '  x' >"$NI_WORK/menu.txt"
cat >"$NI_CFG" <<JSON
{"schema":"trich-init/v1","profile":"Newline","options":{},"commands":[{"name":"go commands","kind":"go","key":"C-c m","description":"Open cmds","path":"cmds","resolved_path":"$NI_WORK/cmds","place":false}],"bindings":[{"key":"C-c i","command":"new line and indent"},{"key":"C-c n","command":"new line"},{"key":"C-c m","command":"go commands"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$NI_CFG"

"$GO_WRAPPER" --service socket --runtime-dir "$NI_RUNTIME" \
  --work "$NI_WORK" --context-id ctx-host-newline --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$NI_DIR/svc.out" 2>"$NI_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$NI_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: newline socket service exited early" >&2
    cat "$NI_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$NI_SOCK" ] || {
  echo "test: newline context socket did not appear" >&2
  cat "$NI_DIR/svc.err" >&2 || true
  exit 1
}
NI_TOKEN_VALUE=$(cat "$NI_TOKEN")

cat >"$NI_DIR/script.txt" <<'SCRIPT'
command list
open-file a.js 1 1
describe-key open
describe-key key Enter
describe-key open
describe-key key C-j
describe-key open
describe-key key A-j
describe-key open
describe-key key /
describe-key open
describe-key key }
describe-key open
describe-key key C-m
describe-key close
point 28
key }
key C-j
key C-x C-s
open-file doc.js 1 1
key A->
text /
key C-x C-s
open-file crlf.txt 1 1
point 3
key Enter
key A-j
key C-x C-s
open-file hook.js 1 1
point 8
new-line-and-indent
self-insert-and-indent
insert-slash
new-line
key C-x C-s
open-file prof.js 1 1
point 8
key C-c i
key C-x C-s
open-file prof2.js 1 1
key A->
key C-c n
key C-x C-s
open-file menu.txt 1 1
key A->
key A-x
text new line and indent
key Enter
command run new line
key C-x C-s
SCRIPT
run_ni_host() {
  name=$1
  script=$2
  require_response=${3:-1}
  set +e
  TRICH_SECRET_TOKEN=host-newline-secret API_KEY=host-newline-secret \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$NI_SOCK" --token-file "$NI_TOKEN" \
    --role edit --work "$NI_WORK" --profile-config "$NI_CFG" \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$NI_STEPS/$name" --ppm "$NI_DIR/$name.ppm" \
    --width 800 --height 400 >"$NI_DIR/$name.out" 2>"$NI_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: newline host $name exited $rc" >&2
    cat "$NI_DIR/$name.out" "$NI_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$NI_DIR/$name.err" || {
    echo "test: newline host $name missing ready stage" >&2
    cat "$NI_DIR/$name.err" >&2 || true
    exit 1
  }
  if [ "$require_response" = 1 ] &&
     grep -q 'response_ok=0' "$NI_DIR/$name.out"; then
    echo "test: newline host $name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$NI_DIR/$name.out" >&2 || true
    exit 1
  fi
}
run_ni_host main "$NI_DIR/script.txt"

[ "$(cat "$NI_WORK/a.js")" = "$(printf 'function f() {\n  foo();\n}\n\n}\n')" ] || {
  echo "test: newline a.js self-insert/C-j/save mismatch" >&2
  cat "$NI_WORK/a.js" >&2 || true
  exit 1
}
[ "$(cat "$NI_WORK/doc.js")" = "$(printf '/**\n * hi\n */')" ] || {
  echo "test: newline doc.js slash close mismatch" >&2
  cat "$NI_WORK/doc.js" >&2 || true
  exit 1
}
printf '  x\r\n  \r\n\r\ny\r\n' >"$NI_DIR/want-crlf"
cmp -s "$NI_WORK/crlf.txt" "$NI_DIR/want-crlf" || {
  echo "test: newline crlf.txt Enter/A-j mismatch" >&2
  od -An -tx1 "$NI_WORK/crlf.txt" >&2 || true
  exit 1
}
[ "$(cat "$NI_WORK/hook.js")" = "$(printf 'if (x) {\n}/\n')" ] || {
  echo "test: newline script hooks mismatch" >&2
  cat "$NI_WORK/hook.js" >&2 || true
  exit 1
}
[ "$(cat "$NI_WORK/prof.js")" = "$(printf 'if (x) {\n  ')" ] || {
  echo "test: newline profile C-c i mismatch" >&2
  cat "$NI_WORK/prof.js" >&2 || true
  exit 1
}
[ "$(cat "$NI_WORK/prof2.js")" = "$(printf 'x\n\n')" ] || {
  echo "test: newline profile C-c n mismatch" >&2
  cat "$NI_WORK/prof2.js" >&2 || true
  exit 1
}
[ "$(cat "$NI_WORK/menu.txt")" = "$(printf '  x\n  \n')" ] || {
  echo "test: newline A-x/command run mismatch" >&2
  cat "$NI_WORK/menu.txt" >&2 || true
  exit 1
}

# Non-editable Dir/Code and prompt Enter routing: no editor newline command
# leaks, prompt Enter still accepts the path.
cat >"$NI_DIR/nonedit.txt" <<'SCRIPT'
open-dir .
key Enter
focus ses_main
key Enter
key Escape
key Enter
text line1
key A-j
text line2
key C-j
text line3
key Escape
key C-j
key A-j
key C-x C-f
text crlf.txt
key Enter
focus ses_main
key Enter
text draft
key C-c
key m
SCRIPT
run_ni_host nonedit "$NI_DIR/nonedit.txt" 0
if grep -Eq '^info edit_command command="(new line|new line and indent)"' "$NI_DIR/nonedit.out"; then
  echo "test: newline non-editable/prompt leaked editor newline command" >&2
  grep -E '^info edit_command ' "$NI_DIR/nonedit.out" >&2 || true
  exit 1
fi
if grep -Eq '^info window_event .*event=\["(key|command)","(new line|new line and indent)"\]' "$NI_DIR/nonedit.out"; then
  echo "test: newline non-editable leaked newline service event" >&2
  grep '^info window_event ' "$NI_DIR/nonedit.out" >&2 || true
  exit 1
fi

NI_DIR="$NI_DIR" node - "$NI_DIR/main.out" "$NI_DIR/nonedit.out" <<'NODE'
const Fs = require('fs')
const [ main, nonedit ] = process.argv.slice(2)
const lines = Fs.readFileSync(main, 'utf8').split('\n')
const non = Fs.readFileSync(nonedit, 'utf8').split('\n')
function fail(m) { console.error('test: newline ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re)
}
for (const [ name, key ] of [
  [ 'new line', 'C-j' ], [ 'new line and indent', 'Enter' ],
  [ 'insert /', '/' ], [ 'self insert and indent', '}' ]
]) {
  one(lines, new RegExp(' host_command_list index=\\d+ name="' + name +
    '" key="' + key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') +
    '" contexts=service description="[^"]+" modes=editable$'),
    'command list ' + name)
}
for (const [ key, cmd ] of [
  [ 'Enter', 'new line and indent' ], [ 'C-j', 'new line' ],
  [ 'A-j', 'new line' ], [ 'C-m', 'new line and indent' ],
  [ '/', 'insert /' ], [ '}', 'self insert and indent' ]
]) {
  one(lines, new RegExp('^info describe_key key="' +
    key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '" command="' + cmd +
    '" .*mode=editable found=1$'), 'describe ' + key)
}
for (const [ cmd, key ] of [
  [ 'new line and indent', 'Enter' ], [ 'new line', 'C-j' ],
  [ 'new line', 'A-j' ], [ 'self insert and indent', '}' ]
]) {
  one(lines, new RegExp('^info edit_command command="' + cmd +
    '" source=key key=' + key.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') +
    ' ok=1 response_ok=1'), 'edit command ' + cmd + ' key ' + key)
}
for (const cmd of [ 'new line and indent', 'self insert and indent',
                    'insert /', 'new line' ]) {
  one(lines, new RegExp('^info edit_command command="' + cmd +
    '" source=script .*ok=1 response_ok=1'), 'script hook ' + cmd)
}
one(lines, /^info profile_binding key="C-c i" command="new line and indent" source=key$/, 'profile binding C-c i')
one(lines, /^info host_command kind=execute command="new line and indent" source=key context=service ok=1 result=ok/, 'profile execute C-c i')
one(lines, /^info profile_binding key="C-c n" command="new line" source=key$/, 'profile binding C-c n')
one(lines, /^info host_command kind=execute command="new line" source=key context=service ok=1 result=ok/, 'profile execute C-c n')
one(lines, /^info host_command kind=execute command="new line and indent" source=prompt context=service ok=1 result=ok/, 'A-x new line and indent')
one(lines, /^info host_command kind=execute command="new line" source=direct context=service ok=1 result=ok/, 'command run new line')
one(lines, /^info script_step .* command=text \/ .* active_kind=editable active_title="doc\.js"/, 'slash text on editable')
one(non, /^info window_request .* op=dir .*"action":"open"/, 'Dir Enter routes to dir open')
one(non, /^info host_code_prompt action=open kind=code-prompt session=ses_main view=view-[0-9]+ source=key result=ok no_mutation=0$/, 'Code Enter opens code-prompt')
one(non, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=open$/, 'Code Enter prompt open')
one(non, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="" event=cancel$/, 'Code Enter prompt Escape cancel')
one(non, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="line1\\nline2\\nline3" event=edit$/, 'prompt A-j/C-j insert newline')
one(non, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="line1\\nline2\\nline3" event=cancel$/, 'prompt newline cancel keeps text')
const panels = non.filter(l => l.startsWith('info host_prompt_panel '))
one(panels, /^info host_prompt_panel active=1 kind=code-prompt .*header_rows=1 input_rows=3 under_rows=0 .*cursor=17 cursor_col=5 scroll_col=0 input_line=2 input_scroll=0 /, 'prompt A-j/C-j multiline panel grows and tracks cursor line')
one(non, /^info profile_binding key="C-c m" command="go commands" source=key$/, 'Code Prompt profile binding C-c m executes')
one(non, /^info host_prompt active=1 kind=code-prompt target=ses_main session=ses_main text="line1\\nline2\\nline3draft" event=cancel$/, 'Code Prompt C-c m cancels prompt with restored multiline draft')
one(non, /^info host_profile_command name="go commands" kind=go action=open-dir target="cmds" ok=1$/, 'Code Prompt C-c m opens profile go dir')
const nonLine = non
if (nonLine.some(l => /^info window_request .* op=open-file .*fields="path":"parser\.go"/.test(l)))
  fail('Code Enter sent row open-file request')
one(non, /^info host_key_empty seq="C-j" .*surface=code mode=code reason=no_command/, 'Code C-j stays unbound')
one(non, /^info host_key_empty seq="A-j" .*surface=code mode=code reason=no_command/, 'Code A-j stays unbound')
one(non, /^info host_prompt_result kind=open-file action=submit path="crlf\.txt" ok=1 response_ok=1/, 'prompt Enter accepts path')
one(non, /^info script_step .* command=key Enter .* active_kind=editable active_title="crlf\.txt"/, 'prompt Enter opens crlf.txt')
NODE

check_ppm_ink "$NI_DIR/main.ppm" 800 400 100
check_ppm_ink "$NI_DIR/nonedit.ppm" 800 400 100

for f in "$NI_DIR"/*.out "$NI_DIR"/*.err "$NI_DIR"/svc.* "$NI_WORK"/*; do
  [ -f "$f" ] || continue
  if grep -Fq "$NI_TOKEN_VALUE" "$f"; then
    echo "test: newline capability token leaked into $f" >&2
    exit 1
  fi
  if grep -Fq 'host-newline-secret' "$f"; then
    echo "test: newline env secret leaked into $f" >&2
    exit 1
  fi
done
if grep -aFq "$NI_TOKEN_VALUE" "$NI_DIR"/*.ppm "$NI_STEPS"/*/*.ppm 2>/dev/null; then
  echo "test: newline capability token leaked into PPM" >&2
  exit 1
fi

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: newline context died after host detach" >&2
  exit 1
}
cat >"$NI_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$NI_SOCK" --token-file "$NI_TOKEN" --role command \
  --session ses_newline_quit <"$NI_DIR/quit.jsonl" \
  >"$NI_DIR/quit.out" 2>"$NI_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: newline service quit rc=$rc" >&2
  exit 1
}
[ ! -e "$NI_SOCK" ] && [ ! -e "$NI_TOKEN" ] || {
  echo "test: newline service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS Enter/newline+indent/C-j/A-j/JsDoc/self-insert host parity"
