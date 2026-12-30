#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Local dabbrev completion A-/ / complete: command registry/A-x/describe-key,
# profile binding, script hooks, same-line/before/after/other-buffer search,
# cycling/duplicate-skip/exhaustion/word-empty echo, undo/mark/dirty, C-x C-r redo
# regression, non-editable Dir/Code/prompt safety, windowed view, PPM evidence,
# and token/env-secret non-leak.
DC_DIR="$TMP/dabbrev"
DC_RUNTIME="$DC_DIR/runtime"
DC_WORK="$DC_DIR/work"
DC_SOCK="$DC_RUNTIME/context.sock"
DC_TOKEN="$DC_RUNTIME/token"
DC_CFG="$DC_DIR/profile-config.json"
DC_STEPS="$DC_DIR/steps"
mkdir -p "$DC_RUNTIME" "$DC_WORK" "$DC_STEPS"
chmod 700 "$DC_RUNTIME"
printf 'foobar foo foobaz\nfoo\n' >"$DC_WORK/words.txt"
printf 'foo foobar' >"$DC_WORK/same.txt"
printf 'abc\n' >"$DC_WORK/empty.txt"
printf 'prefOne prefOne pref\n' >"$DC_WORK/other.txt"
printf 'pref\n' >"$DC_WORK/target.txt"
printf 'foobar foo\nfoo' >"$DC_WORK/mark.txt"
printf 'abc\n' >"$DC_WORK/redo.txt"
printf 'foobar foo\nfoo' >"$DC_WORK/prof.txt"
printf 'foobar foo\nfoo' >"$DC_WORK/menu.txt"
printf 'foobar foo\nfoo' >"$DC_WORK/hook.txt"
printf 'foobar foo\nfoo' >"$DC_WORK/ppm-base.txt"
printf 'foobar foo\nfoo' >"$DC_WORK/ppm-done.txt"
cat >"$DC_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"Dabbrev","options":{},"commands":[],"bindings":[{"key":"C-c c","command":"complete"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$DC_CFG"
"$GO_WRAPPER" --service socket --runtime-dir "$DC_RUNTIME" \
  --work "$DC_WORK" --context-id ctx-host-dabbrev --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$DC_DIR/svc.out" 2>"$DC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$DC_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: dabbrev socket service exited early" >&2
    cat "$DC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$DC_SOCK" ] || {
  echo "test: dabbrev context socket did not appear" >&2
  cat "$DC_DIR/svc.err" >&2 || true
  exit 1
}
DC_TOKEN_VALUE=$(cat "$DC_TOKEN")

cat >"$DC_DIR/script.txt" <<'SCRIPT'
command list
open-file words.txt 1 1
describe-key open
describe-key key A-/
describe-key open
describe-key key C-x C-r
describe-key close
point 21
key A-/
key A-/
key A-/
key C-x C-s
open-file same.txt 1 1
point 3
key A-/
key C-x C-s
open-file empty.txt 1 1
point 0
key A-/
key C-x C-s
open-file other.txt 1 1
open-file target.txt 1 1
point 4
key A-/
key A-/
key C-x C-s
open-file mark.txt 1 1
point 0
key C-space
point 14
key A-/
key C-x u
key C-x C-s
open-file redo.txt 1 1
text x
key C-x u
key C-x C-r
key C-x C-s
open-file prof.txt 1 1
point 14
key C-c c
key C-x C-s
open-file menu.txt 1 1
point 14
key A-x
text complete
key Enter
key C-x C-s
open-file hook.txt 1 1
point 14
complete
key C-x C-s
open-dir .
key A-/
focus ses_main
key A-/
open-file empty.txt 1 1
key C-x C-f
key A-/
key Escape
SCRIPT
run_dc_host() {
  name=$1
  script=$2
  shift 2
  set +e
  TRICH_SECRET_TOKEN=host-dabbrev-secret API_KEY=host-dabbrev-secret \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$DC_SOCK" --token-file "$DC_TOKEN" \
    --role edit --work "$DC_WORK" --profile-config "$DC_CFG" \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$DC_STEPS/$name" --ppm "$DC_DIR/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$DC_DIR/$name.out" 2>"$DC_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: dabbrev host $name exited $rc" >&2
    cat "$DC_DIR/$name.out" "$DC_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$DC_DIR/$name.err" || {
    echo "test: dabbrev host $name missing ready stage" >&2
    cat "$DC_DIR/$name.err" >&2 || true
    exit 1
  }
  if [ "${ALLOW_RESPONSE_ERROR:-0}" != 1 ] &&
     grep -q 'response_ok=0' "$DC_DIR/$name.out"; then
    echo "test: dabbrev host $name rejected a script step" >&2
    grep 'script_step .*response_ok=0' "$DC_DIR/$name.out" >&2 || true
    exit 1
  fi
}
run_dc_host main "$DC_DIR/script.txt"

[ "$(cat "$DC_WORK/words.txt")" = "$(printf 'foobar foo foobaz\nfoobar\n')" ] || {
  echo "test: dabbrev words.txt complete/cycle/exhaust mismatch" >&2
  cat "$DC_WORK/words.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/same.txt")" = "foobar foobar" ] || {
  echo "test: dabbrev same.txt after candidate mismatch" >&2
  cat "$DC_WORK/same.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/empty.txt")" = "$(printf 'abc\n')" ] || {
  echo "test: dabbrev empty.txt word-empty mutated file" >&2
  cat "$DC_WORK/empty.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/target.txt")" = "$(printf 'prefOne\n')" ] || {
  echo "test: dabbrev target.txt other-buffer mismatch" >&2
  cat "$DC_WORK/target.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/mark.txt")" = "$(printf 'foobar foo\nfoo')" ] || {
  echo "test: dabbrev mark.txt undo did not restore" >&2
  cat "$DC_WORK/mark.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/redo.txt")" = "$(printf 'xabc\n')" ] || {
  echo "test: dabbrev redo.txt C-x C-r redo mismatch" >&2
  cat "$DC_WORK/redo.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/prof.txt")" = "$(printf 'foobar foo\nfoobar')" ] || {
  echo "test: dabbrev prof.txt profile binding mismatch" >&2
  cat "$DC_WORK/prof.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/menu.txt")" = "$(printf 'foobar foo\nfoobar')" ] || {
  echo "test: dabbrev menu.txt A-x complete mismatch" >&2
  cat "$DC_WORK/menu.txt" >&2 || true
  exit 1
}
[ "$(cat "$DC_WORK/hook.txt")" = "$(printf 'foobar foo\nfoobar')" ] || {
  echo "test: dabbrev hook.txt script hook mismatch" >&2
  cat "$DC_WORK/hook.txt" >&2 || true
  exit 1
}

# Focused PPM before/after completion plus windowed-view basic completion.
cat >"$DC_DIR/ppm-base.txt" <<'SCRIPT'
open-file ppm-base.txt 1 1
point 14
SCRIPT
cat >"$DC_DIR/ppm-done.txt" <<'SCRIPT'
open-file ppm-done.txt 1 1
point 15
key A-/
SCRIPT
run_dc_host ppm-base "$DC_DIR/ppm-base.txt"
run_dc_host ppm-done "$DC_DIR/ppm-done.txt"
if cmp -s "$DC_DIR/ppm-base.ppm" "$DC_DIR/ppm-done.ppm"; then
  echo "test: dabbrev completion PPM unchanged" >&2
  exit 1
fi
check_ppm_ink "$DC_DIR/main.ppm" 800 400 100
check_ppm_ink "$DC_DIR/ppm-base.ppm" 800 400 100
check_ppm_ink "$DC_DIR/ppm-done.ppm" 800 400 100
cat >"$DC_DIR/windowed.txt" <<'SCRIPT'
open-file prof.txt 1 1
point 14
key A-/
key C-x C-s
SCRIPT
run_dc_host windowed "$DC_DIR/windowed.txt" --windowed-view
grep -q '^info edit_command command="complete" source=key key=A-/ ok=1 response_ok=1 ' \
  "$DC_DIR/windowed.out" || {
  echo "test: dabbrev windowed complete log missing" >&2
  grep -E 'edit_command|window_event|active_kind' "$DC_DIR/windowed.out" >&2 || true
  exit 1
}

DC_DIR="$DC_DIR" DC_WORK="$DC_WORK" DC_TOKEN_VALUE="$DC_TOKEN_VALUE" node - "$DC_DIR/main.out" <<'NODE'
const Fs = require('fs')
const file = process.argv[2]
const lines = Fs.readFileSync(file, 'utf8').split('\n')
const work = process.env.DC_WORK
function fail(m) { console.error('test: dabbrev ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.filter(l => /command|edit|describe|status|key_empty/.test(l)).slice(-14)))
}
one(lines, /^info host_command_list index=\d+ name="complete" key="A-\/" contexts=service description="[^"]+" modes=editable$/, 'command list complete')
one(lines, /^info describe_key key="A-\/" command="complete" .*mode=editable found=1$/, 'describe A-\/')
one(lines, /^info describe_key key="C-x C-r" command="redo" .*mode=editable found=1$/, 'describe C-x C-r redo')
one(lines, /^info edit_command command="complete" source=key key=A-\/ ok=1 response_ok=1/, 'A-\/ edit command')
one(lines, /^info window_event .*event=\["key","A-\/"\]/, 'A-\/ service key event')
one(lines, /^info edit_command command="complete" source=script .*ok=1 response_ok=1/, 'script hook complete')
one(lines, /^info profile_binding key="C-c c" command="complete" source=key$/, 'profile binding log')
one(lines, /^info host_command kind=execute command="complete" source=key context=service ok=1 result=ok/, 'profile execute complete')
one(lines, /^info host_command kind=execute command="complete" source=prompt context=service ok=1 result=ok/, 'A-x complete')
one(lines, /^info host_status text="That's all/, 'exhaustion echo status')
one(lines, /^info host_status text="word empty/, 'word empty echo status')
one(lines, /^info window_event .*event=\["key","C-x C-r"\]/, 'C-x C-r redo service key')
const guards = lines.filter(l => /^info edit_command command="complete" source=key key=A-\/ ok=0 reason=not_editable no_mutation=1$/.test(l))
if (guards.length < 2)
  fail('Dir/Code not_editable guards missing: ' + guards.length)
const dirStep = lines.find(l => l.includes('active_kind=listing active_title="Dir ' + work + '"'))
if (!dirStep) fail('Dir focus step missing')
const codeStep = lines.find(l => /active_kind=external-stream active_title="Code: Fix parser"/.test(l))
if (!codeStep) fail('Code focus step missing')
one(lines, /^info host_key_empty seq="A-\/" source=key context=service .*mode=editable reason=no_command$/, 'prompt A-\/ shrug')
const aSlashEvents = lines.filter(l => /^info window_event .*event=\["key","A-\/"\]/.test(l))
if (aSlashEvents.length !== 8)
  fail('A-\/ service key event count mismatch: ' + aSlashEvents.length)
const tok = process.env.DC_TOKEN_VALUE
if (tok) {
  for (const f of Fs.readdirSync(process.env.DC_DIR)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (Fs.readFileSync(process.env.DC_DIR + '/' + f, 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
console.log('  dabbrev command/A-\/describe-key/profile/script/cycle/guards assertions PASS')
NODE

for f in "$DC_DIR"/*.out "$DC_DIR"/*.err "$DC_DIR"/svc.* "$DC_WORK"/*; do
  [ -f "$f" ] || continue
  if grep -Fq "$DC_TOKEN_VALUE" "$f"; then
    echo "test: dabbrev capability token leaked into $f" >&2
    exit 1
  fi
  if grep -Fq 'host-dabbrev-secret' "$f"; then
    echo "test: dabbrev env secret leaked into $f" >&2
    exit 1
  fi
done
if grep -aFq "$DC_TOKEN_VALUE" "$DC_DIR"/*.ppm "$DC_STEPS"/*/*.ppm 2>/dev/null; then
  echo "test: dabbrev capability token leaked into PPM" >&2
  exit 1
fi

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: dabbrev context died after host detach" >&2
  exit 1
}
cat >"$DC_DIR/quit.jsonl" <<'QUIT_JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT_JSON
node "$AGENT_CLI" --socket "$DC_SOCK" --token-file "$DC_TOKEN" --role command \
  --session ses_dabbrev_quit <"$DC_DIR/quit.jsonl" \
  >"$DC_DIR/quit.out" 2>"$DC_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: dabbrev service quit rc=$rc" >&2
  exit 1
}
[ ! -e "$DC_SOCK" ] && [ ! -e "$DC_TOKEN" ] || {
  echo "test: dabbrev service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS dabbrev complete host parity"
