#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 251. Bred C-u universal argument across editable buffers/prompts:
# motion/word/line/delete/page/comment/indent/mark/self-insert/quoted insert,
# plus C-u C-space mark pop, C-u C-q quoted repeat, C-u C-x Tab indent rigidly,
# C-u C-c ; uncomment, C-u A-x delete word, C-u C-n Dir move.
CU_DIR="$TMP/cu-editor"
CU_RUNTIME="$CU_DIR/runtime"
CU_WORK="$CU_DIR/work"
CU_SOCK="$CU_RUNTIME/context.sock"
CU_TOKEN="$CU_RUNTIME/token"
mkdir -p "$CU_RUNTIME" "$CU_WORK" "$CU_DIR/steps"
chmod 700 "$CU_RUNTIME"
printf 'abcdefghij\n' >"$CU_WORK/fwd.txt"
printf 'abcdefghij\n' >"$CU_WORK/back.txt"
printf 'a b c d e f\n' >"$CU_WORK/wf.txt"
printf 'one two three four five\n' >"$CU_WORK/del.txt"
printf 'one two three four five\n' >"$CU_WORK/delback.txt"
printf 'abc\n' >"$CU_WORK/self.txt"
printf 'a\n' >"$CU_WORK/slash.txt"
printf 'a\n' >"$CU_WORK/space.txt"
printf 'a\n' >"$CU_WORK/brace.txt"
printf 'x\n' >"$CU_WORK/page.txt"
printf '# one\n# two\n' >"$CU_WORK/comment.sh"
printf 'one\ntwo\n' >"$CU_WORK/indent.txt"
printf 'abcdefghij\n' >"$CU_WORK/mark.txt"
printf 'one two three four\n' >"$CU_WORK/axdel.txt"
printf '\fpage one\n\fpage two\n\fpage three\nend\n' >"$CU_WORK/pages.txt"
printf 'l1\nl2\nl3\nl4\nl5\nl6\n' >"$CU_WORK/lines.txt"
printf 'l1\nl2\nl3\nl4\nl5\nl6\n' >"$CU_WORK/linesback.txt"
i=1
while [ "$i" -le 8 ]; do
  printf 'f%d\n' "$i" >"$CU_WORK/d$i.txt"
  i=$((i + 1))
done

"$GO_WRAPPER" --service socket --runtime-dir "$CU_RUNTIME" \
  --work "$CU_WORK" --context-id ctx-host-cu-editor --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CU_DIR/svc.out" 2>"$CU_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CU_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 251 service exited early" >&2
    cat "$CU_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CU_SOCK" ] || {
  echo "test: 251 service socket did not appear" >&2
  cat "$CU_DIR/svc.err" >&2 || true
  exit 1
}
CU_TOKEN_VALUE=$(cat "$CU_TOKEN")

run_cu_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 55 "$BIN" --socket "$CU_SOCK" --token-file "$CU_TOKEN" \
    --role edit --work "$CU_WORK" --no-syntax --exit-after-ready \
    --script "$script" --ppm-step-dir "$CU_DIR/steps" \
    --ppm "$CU_DIR/$name.ppm" "$@" \
    >"$CU_DIR/$name.out" 2>"$CU_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 251 host $name exited $rc" >&2
    cat "$CU_DIR/$name.out" "$CU_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$CU_DIR/$name.err" || {
    echo "test: 251 host $name missing ready stage" >&2
    cat "$CU_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$CU_DIR/$name.out"; then
    echo "test: 251 host $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$CU_DIR/$name.out" >&2 || true
    exit 1
  fi
}

cat >"$CU_DIR/editor.txt" <<'EOF'
open-file fwd.txt 1 1
point 0
key C-u
key C-f
text X
key C-x C-s
open-file back.txt 1 1
point 10
key C-u
key C-b
text X
key C-x C-s
open-file wf.txt 1 1
point 0
key C-u
key A-f
text X
key C-x C-s
open-file del.txt 1 1
point 0
key C-u
key A-d
key C-x C-s
open-file delback.txt 1 1
point 23
key C-u
key A-Backspace
key C-x C-s
open-file self.txt 1 1
point 0
key C-u
key x
key C-x C-s
open-file slash.txt 1 1
point 0
key C-u
key /
key C-x C-s
open-file space.txt 1 1
point 0
key C-u
key Space
key C-x C-s
open-file brace.txt 1 1
point 0
key C-u
key }
key C-x C-s
open-file comment.sh 1 1
point 0
keys C-u C-c ;
key C-x C-s
open-file indent.txt 1 1
point 0
keys C-u C-x Tab
key C-x C-s
open-file lines.txt 1 1
point 0
key C-u
key C-n
text X
key C-x C-s
open-file linesback.txt 1 1
point 12
key C-u
key C-p
text X
key C-x C-s
open-file pages.txt 1 1
point 0
keys C-u C-x ]
text P
key C-x C-s
open-file mark.txt 1 1
point 2
key C-space
point 9
key C-u
key C-space
text Y
key C-x C-s
open-file axdel.txt 1 1
point 0
key C-u
key A-x
text delete next word
key Enter
key C-x C-s
open-dir .
key C-u
key C-n
EOF
run_cu_host editor "$CU_DIR/editor.txt" --width 800 --height 400

[ "$(cat "$CU_WORK/fwd.txt")" = "abcdXefghij" ] || {
  echo "test: 251 C-u C-f did not move four chars" >&2
  cat "$CU_WORK/fwd.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/back.txt")" = "abcdefXghij" ] || {
  echo "test: 251 C-u C-b did not move four chars back" >&2
  cat "$CU_WORK/back.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/wf.txt")" = "a b c dX e f" ] || {
  echo "test: 251 C-u A-f did not move four words" >&2
  cat "$CU_WORK/wf.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/del.txt")" = " five" ] || {
  echo "test: 251 C-u A-d did not delete four words" >&2
  cat "$CU_WORK/del.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/delback.txt")" = "one " ] || {
  echo "test: 251 C-u A-Backspace did not delete four words back" >&2
  cat "$CU_WORK/delback.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/self.txt")" = "xxxxabc" ] || {
  echo "test: 251 C-u x self insert repeat failed" >&2
  cat "$CU_WORK/self.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/slash.txt")" = "////a" ] || {
  echo "test: 251 C-u / insert slash repeat failed" >&2
  cat "$CU_WORK/slash.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/space.txt")" = "    a" ] || {
  echo "test: 251 C-u Space self insert repeat failed" >&2
  cat "$CU_WORK/space.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/brace.txt")" = "}}}}a" ] || [ "$(cat "$CU_WORK/brace.txt")" = "}}}}a" ] || {
  echo "test: 251 C-u } self insert repeat failed" >&2
  cat "$CU_WORK/brace.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/comment.sh")" = "one
# two" ] || {
  echo "test: 251 C-u C-c ; did not uncomment line" >&2
  printf '%s\n' "$(cat "$CU_WORK/comment.sh")" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/indent.txt")" = "    one
two" ] || {
  echo "test: 251 C-u C-x Tab did not indent rigidly four spaces" >&2
  cat "$CU_WORK/indent.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/lines.txt")" = "l1
l2
l3
l4
Xl5
l6" ] || {
  echo "test: 251 C-u C-n did not move four lines" >&2
  cat "$CU_WORK/lines.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/linesback.txt")" = "Xl1
l2
l3
l4
l5
l6" ] || {
  echo "test: 251 C-u C-p did not move four lines back" >&2
  cat "$CU_WORK/linesback.txt" >&2 || true
  exit 1
}
PAGE_WANT=$(printf '\fpage one\n\fpage two\n\fpage three\nend\nP')
[ "$(cat "$CU_WORK/pages.txt")" = "$PAGE_WANT" ] || {
  echo "test: 251 C-u C-x ] page forward mismatch" >&2
  cat "$CU_WORK/pages.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/mark.txt")" = "abYcdefghij" ] || {
  echo "test: 251 C-u C-space mark pop did not move to mark" >&2
  cat "$CU_WORK/mark.txt" >&2 || true
  exit 1
}
[ "$(cat "$CU_WORK/axdel.txt")" = "" ] || {
  echo "test: 251 C-u A-x delete next word did not delete four words" >&2
  cat "$CU_WORK/axdel.txt" >&2 || true
  exit 1
}
grep -q '^info window_event .*event=\["key","C-f",4\]' "$CU_DIR/editor.out" || {
  echo "test: 251 editable C-u C-f key event arg=4 missing" >&2
  grep '^info window_event ' "$CU_DIR/editor.out" | tail -30 >&2 || true
  exit 1
}
grep -q '^info window_event .*event=\["command","comment region","uncomment"\]' "$CU_DIR/editor.out" || {
  echo "test: 251 C-u C-c ; uncomment command arg missing" >&2
  grep 'comment region' "$CU_DIR/editor.out" | tail -10 >&2 || true
  exit 1
}
grep -q '^info window_event .*event=\["command","indent rigidly","4"\]' "$CU_DIR/editor.out" || {
  echo "test: 251 C-u C-x Tab indent width arg missing" >&2
  grep 'indent rigidly' "$CU_DIR/editor.out" | tail -10 >&2 || true
  exit 1
}
grep -q '^info window_request .*op=dir .*"action":"move","delta":4' "$CU_DIR/editor.out" || {
  echo "test: 251 C-u C-n Dir move delta=4 missing" >&2
  grep '^info window_request .*op=dir' "$CU_DIR/editor.out" | tail -10 >&2 || true
  exit 1
}
grep -q '^info host_universal action=press arg=4 chain=1 source=key ' "$CU_DIR/editor.out" || {
  echo "test: 251 editable C-u universal log missing" >&2
  exit 1
}

cat >"$CU_DIR/prompt.txt" <<'EOF'
command run shell command in buffer
text abcdef
key Home
key C-u
key C-f
text X
keys C-a C-k
text one two three four five
key Home
key C-u
key A-d
keys C-a C-k
key C-u
key C-q
key z
keys C-a C-k
text alpha beta
key Home
key Right
key Right
key C-space
key End
key C-u
key C-space
text M
key Escape
EOF
run_cu_host prompt "$CU_DIR/prompt.txt" --width 800 --height 400

node - "$CU_DIR/prompt.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 251 prompt ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-14)))
}
const prompts = lines.filter(l => l.startsWith('info host_prompt '))
const universals = lines.filter(l => l.startsWith('info host_universal '))
one(universals, /^info host_universal action=press arg=4 chain=1 source=key command="universal argument"$/, 'prompt universal press')
one(prompts, /^info host_prompt active=1 kind=shell .*text="abcdXef" event=edit$/, 'prompt C-u C-f moved four chars')
one(prompts, /^info host_prompt active=1 kind=shell .*text=" five" event=edit$/, 'prompt C-u A-d deleted four words')
one(prompts, /^info host_prompt active=1 kind=shell .*text="zzzz" event=edit$/, 'prompt C-u C-q quoted repeat')
one(prompts, /^info host_prompt active=1 kind=shell .*text="alMpha beta" event=edit$/, 'prompt C-u C-space placed at popped mark')
one(prompts, /^info host_prompt active=1 kind=shell .*event=cancel$/, 'prompt cancel')
console.log('  prompt C-u motion/delete/quoted/mark assertions PASS')
NODE

[ -s "$CU_DIR/editor.ppm" ] || {
  echo "test: 251 editor PPM missing" >&2
  exit 1
}
check_ppm_ink "$CU_DIR/editor.ppm" 800 400 100

cat >"$CU_DIR/options.txt" <<'EOF'
open-file fwd.txt 1 1
options set ruler.enabled true
options set core.highlight.occurrences.enabled true
options close
key C-u
command run enable ruler
key C-u
command run buffer enable ruler
key C-u
command run highlight occurrences
key C-u
command run buffer highlight occurrences
key C-u
key C-u
command run enable ruler
key C-u
key C-u
command run highlight occurrences
EOF
run_cu_host options "$CU_DIR/options.txt" --width 800 --height 400
node - "$CU_DIR/options.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: 251 options ' + msg); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' +
         JSON.stringify(lines.filter(l => /ruler_command|occurrence_command|options_/.test(l)).slice(-16)))
}
one(/^info ruler_command action=set scope=profile name="ruler\.enabled" enabled=0 ok=1 /, 'C-u enable ruler disables')
one(/^info ruler_command action=buffer-set scope=buffer name="ruler\.enabled" enabled=0 ok=1 /, 'C-u buffer enable ruler disables')
one(/^info occurrence_command action=set scope=profile name="core\.highlight\.occurrences\.enabled" enabled=0 ok=1 /, 'C-u highlight occurrences disables')
one(/^info occurrence_command action=buffer-set scope=buffer name="core\.highlight\.occurrences\.enabled" enabled=0 ok=1 /, 'C-u buffer highlight occurrences disables')
one(/^info ruler_command action=set scope=profile name="ruler\.enabled" enabled=1 ok=1 /, 'C-u C-u enable ruler enables')
one(/^info occurrence_command action=set scope=profile name="core\.highlight\.occurrences\.enabled" enabled=1 ok=1 /, 'C-u C-u highlight occurrences enables')
console.log('  option enable C-u disable/enable assertions PASS')
NODE

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: 251 service died early" >&2
  exit 1
}
cat >"$CU_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CU_SOCK" --token-file "$CU_TOKEN" --role command \
  --session ses_cu_quit <"$CU_DIR/quit.jsonl" \
  >"$CU_DIR/quit.out" 2>"$CU_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 251 service quit exit want 0 got $rc" >&2
  cat "$CU_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS 251 C-u universal argument across editable buffers and prompts"
