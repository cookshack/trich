#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- Electron-Bred edit keys/commands + profile bindings ----------------
EHK_DIR="$TMP/editkeys"
EHK_RUNTIME="$EHK_DIR/runtime"
EHK_WORK="$EHK_DIR/work"
EHK_SOCK="$EHK_RUNTIME/context.sock"
EHK_TOKEN="$EHK_RUNTIME/token"
EHK_CFG="$EHK_DIR/profile-config.json"
EHK_STEPS="$EHK_DIR/steps"
mkdir -p "$EHK_RUNTIME" "$EHK_WORK" "$EHK_STEPS"
chmod 700 "$EHK_RUNTIME"
printf 'one two three\n' >"$EHK_WORK/editkeys.txt"
printf 'hello world\n' >"$EHK_WORK/case.txt"
printf 'abcd\n' >"$EHK_WORK/chars.txt"
printf 'one two\nTHREE\n' >"$EHK_WORK/count.txt"
printf 'DELETESECRETCLIP two\n' >"$EHK_WORK/clip.txt"
printf 'def a\n  body\n\ndef b\n  body\n' >"$EHK_WORK/top.txt"
cat >"$EHK_CFG" <<'EOF'
{"schema":"trich-init/v1","profile":"EditKeys","options":{},"commands":[],"bindings":[{"key":"C-c e","command":"delete previous word"},{"key":"C-c g","command":"count region"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$EHK_CFG"
"$GO_WRAPPER" --service socket --runtime-dir "$EHK_RUNTIME" \
  --work "$EHK_WORK" --context-id ctx-host-editkeys --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$EHK_DIR/svc.out" 2>"$EHK_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$EHK_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: editkeys socket service exited early" >&2
    cat "$EHK_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$EHK_SOCK" ] || {
  echo "test: editkeys context socket did not appear" >&2
  cat "$EHK_DIR/svc.err" >&2 || true
  exit 1
}
EHK_TOKEN_VALUE=$(cat "$EHK_TOKEN")
cat >"$EHK_DIR/script.txt" <<'EOF'
command list
open-file editkeys.txt 1 1
key A-x
text delete next word
key Enter
key C-x u
open-file clip.txt 1 1
point 0
key A-d
open-file chars.txt 1 1
point 2
key C-x
key t
key C-x C-s
open-file editkeys.txt 1 1
point 13
key C-c e
key C-x C-s
point 0
key C-space
point 3
key C-c g
open-file count.txt 1 1
point 0
key C-space
point 7
key A-=
command run count region
open-dir .
key A-d
key A-Delete
key A-Backspace
key A-BS
key C-A-a
key A-=
command run delete next word
command run count region
command run top level end
focus ses_main
key A-d
key A-Delete
key A-Backspace
key A-BS
key C-A-a
key A-=
command run delete next word
command run count region
command run top level end
EOF
set +e
TRICH_SECRET_TOKEN=host-editkeys-secret API_KEY=host-editkeys-secret \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$EHK_SOCK" --token-file "$EHK_TOKEN" --role edit \
  --work "$EHK_WORK" --profile-config "$EHK_CFG" \
  --exit-after-ready --script "$EHK_DIR/script.txt" \
  --ppm-step-dir "$EHK_STEPS" --ppm "$EHK_DIR/editkeys.ppm" \
  --width 800 --height 400 >"$EHK_DIR/run.out" 2>"$EHK_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: editkeys host exited $rc" >&2
  cat "$EHK_DIR/run.out" "$EHK_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$EHK_DIR/run.err" || {
  echo "test: editkeys host missing ready stage" >&2
  cat "$EHK_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$EHK_DIR/run.out"; then
  echo "test: editkeys host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$EHK_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$EHK_DIR/run.out"; then
  echo "test: editkeys host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$EHK_DIR/run.out" >&2 || true
  exit 1
fi
[ "$(cat "$EHK_WORK/editkeys.txt")" = "one two " ] || {
  echo "test: editkeys profile delete previous word did not save" >&2
  cat "$EHK_WORK/editkeys.txt" >&2 || true
  exit 1
}
[ "$(cat "$EHK_WORK/chars.txt")" = "acbd" ] || {
  echo "test: editkeys pending C-x t did not save" >&2
  cat "$EHK_WORK/chars.txt" >&2 || true
  exit 1
}
[ "$(cat "$EHK_WORK/count.txt")" = "one two
THREE" ] || {
  echo "test: editkeys count region mutated file" >&2
  exit 1
}
[ "$(cat "$EHK_WORK/clip.txt")" = "DELETESECRETCLIP two" ] || {
  echo "test: editkeys delete-word mutated unsaved file" >&2
  exit 1
}
EHK_DIR="$EHK_DIR" EHK_WORK="$EHK_WORK" \
EHK_TOKEN_VALUE="$EHK_TOKEN_VALUE" node - "$EHK_DIR/run.out" <<'NODE'
const Fs = require('fs')
const file = process.argv[2]
const text = Fs.readFileSync(file, 'utf8')
const lines = text.split('\n')
const work = process.env.EHK_WORK
function fail(msg) { console.error('test: editkeys ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
one(lines, /^info profile_config loaded=1 profile=EditKeys places=0 roots=0 commands=0 bindings=2 warnings=0 font_size_applied=0$/, 'profile config load')
for (const [ name, key ] of [
  [ 'delete next word', 'A-d' ], [ 'delete previous word', 'A-Backspace' ],
  [ 'capitalize word', 'A-c' ], [ 'lowercase word', 'A-l' ],
  [ 'uppercase word', 'A-u' ], [ 'transpose words', 'A-t' ],
  [ 'transpose chars', 'C-x t' ], [ 'count region', 'A-=' ],
  [ 'top level start', 'C-A-a' ], [ 'top level end', 'C-A-e' ]
]) {
  one(lines, new RegExp(' host_command_list index=\\d+ name="' + name +
    '" key="' + key + '" contexts=service description="[^"]+" modes=editable$'),
    'command list ' + name)
}
one(lines, /^info host_command kind=execute command="delete next word" source=prompt context=service ok=1 result=ok/, 'A-x delete next word')
one(lines, /^info window_event .*event=\["command","delete next word"\]/, 'delete next word command event')
one(lines, /^info service_clipboard id=.* action=delete-word bytes=3$/, 'delete-word service clipboard')
one(lines, /^info service_clipboard id=.* action=delete-word bytes=16$/, 'delete-word clipboard secret length')
one(lines, /^info clipboard action=delete-word source=key ok=1 bytes=16$/, 'delete-word host clipboard')
one(lines, /^info clipboard_wayland action=write ok=0 reason=(no_seat|no_focus) fallback=internal bytes=16$/, 'delete-word publish fallback')
one(lines, /^info core pending=C-x$/, 'pending C-x')
one(lines, /^info window_event .*event=\["key","C-x t"\]/, 'C-x t key event')
one(lines, /^info edit_command command="transpose chars" source=key key=C-x t ok=1 response_ok=1/, 'C-x t edit command')
one(lines, /^info profile_binding key="C-c e" command="delete previous word" source=key$/, 'profile binding delete')
one(lines, /^info host_command kind=execute command="delete previous word" source=key context=service ok=1 result=ok/, 'profile delete command')
one(lines, /^info profile_binding key="C-c g" command="count region" source=key$/, 'profile binding count')
one(lines, /^info host_command kind=execute command="count region" source=key context=service ok=1 result=ok/, 'profile count command')
one(lines, /^info host_status text="Region has 1 lines, 2 words, 7 characters/, 'count echo status')
one(lines, /^info edit_command command="count region" source=key key=A-= ok=1 response_ok=1/, 'count key log')
one(lines, /^info window_event .*event=\["key","A-d"\]/, 'A-d editable key event')
const dirStep = lines.find(l => l.includes('active_kind=listing active_title="Dir ' + work + '"'))
if (!dirStep) fail('Dir focus step missing')
const codeStep = lines.find(l => /active_kind=external-stream active_title="Code: Fix parser"/.test(l))
if (!codeStep) fail('Code focus step missing')
const aD = lines.filter(l => /^info window_event .*event=\["key","A-d"\]/.test(l))
if (aD.length !== 1) fail('non-editable A-d leaked service event: ' + aD.length)
for (const key of [ 'A-Delete', 'A-Backspace', 'A-BS' ])
  if (lines.some(l => l.includes('window_event') && l.includes('["key","' + key + '"]')))
    fail('non-editable ' + key + ' leaked service event')
const guards = lines.filter(l => /^info clipboard action=delete-word key=.* source=key ok=0 reason=not_editable no_mutation=1$/.test(l))
if (guards.length < 8) fail('non-editable delete guards missing: ' + guards.length)
for (const cname of [ 'delete next word', 'count region', 'top level end' ]) {
  const re = new RegExp('^info host_command kind=execute command="' + cname + '" source=direct context=service ok=0 result=context_mismatch')
  const n = lines.filter(l => re.test(l)).length
  if (n < 2) fail('Dir/Code ' + cname + ' context mismatch missing: ' + n)
}
for (const l of lines) {
  if (/^info (clipboard|clipboard_wayland|service_clipboard|window_event)/.test(l) &&
      l.includes('DELETESECRETCLIP'))
    fail('buffer text leaked into clipboard/window log: ' + l)
}
const tok = process.env.EHK_TOKEN_VALUE
if (tok) {
  for (const f of Fs.readdirSync(process.env.EHK_DIR)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (Fs.readFileSync(process.env.EHK_DIR + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
console.log('  editkeys command/A-x/describe/pending-C-x-t/profile/clipboard/Dir-Code assertions PASS')
NODE
check_ppm_ink "$EHK_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$EHK_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$EHK_DIR/editkeys.ppm" 800 400 100
if cmp -s "$EHK_STEPS/step-02.ppm" "$EHK_STEPS/step-05.ppm"; then
  echo "test: editkeys A-x delete next word PPM unchanged" >&2
  exit 1
fi
if grep -Fq "$EHK_TOKEN_VALUE" "$EHK_DIR"/*.out "$EHK_DIR"/*.err \
   "$EHK_DIR"/svc.* "$EHK_WORK"/* 2>/dev/null; then
  echo "test: editkeys capability token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -aFq "$EHK_TOKEN_VALUE" "$EHK_STEPS"/*.ppm "$EHK_DIR/editkeys.ppm" 2>/dev/null; then
  echo "test: editkeys capability token leaked into PPM" >&2
  exit 1
fi
if grep -Fq 'host-editkeys-secret' "$EHK_DIR"/*.out "$EHK_DIR"/*.err \
   "$EHK_DIR"/svc.* "$EHK_WORK"/* "$EHK_DIR"/*.ppm "$EHK_STEPS"/*.ppm 2>/dev/null; then
  echo "test: editkeys env secret leaked" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: editkeys context died after host detach" >&2
  exit 1
}
cat >"$EHK_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$EHK_SOCK" --token-file "$EHK_TOKEN" --role command \
  --session ses_ehk_quit <"$EHK_DIR/quit.jsonl" \
  >"$EHK_DIR/quit.out" 2>"$EHK_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: editkeys service quit exit want 0 got $rc" >&2
  cat "$EHK_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$EHK_SOCK" ] && [ ! -e "$EHK_TOKEN" ] || {
  echo "test: editkeys service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS Electron edit keys/commands/profile bindings/clipboard/PPM/token under Weston"

