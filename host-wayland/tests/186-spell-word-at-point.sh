#!/bin/sh
# weight: 7200 (runner scheduling hint; see tests/run.sh)
# fast: 0
set -eu

. "$(dirname "$0")/lib.sh"

# Todo 151: Bred Spell Check Word At Point parity. Real service E2E coverage:
# A-$ binding (script + real rawkey Alt+Shift+4 + profile + A-x), word-at-point
# extraction boundaries/UTF-8/tabs/long lines/empty/leading-space quirk, known
# OK vs frequency/ellipsis suggestion formatting, prompt Enter/Escape/empty/
# UTF-8/secret redaction, click command/pointer fallback, read-only Dir/Code/
# output/Markdown no-op yells, loading/unavailable/asset-missing states,
# bundled offline dictionary resolution, status/messages/PPM dark/light/
# modern/narrow/scale2 evidence, and token/buffer-content non-leak.

S="$TMP/spell151"
RT="$S/runtime"
WORK="$S/work"
SOCK="$RT/context.sock"
TOKEN="$RT/token"
FIXTURE="$S/fixture-dict.txt"
mkdir -p "$RT" "$WORK"
chmod 700 "$RT"

printf '{"type":"server.connected","data":{}}\n' >"$S/empty.events.jsonl"

# Line numbers (open-file is 1-based):
#  1 hello world      2 helo          3 HELLO          4 zzzzzz
#  5 hello, world     6 can't stop    7 foo-bar baz    8 hello  world
#  9 " foo"           10 hello<TAB>world               11 héllo world
# 12 300 x's          13 60 words + hello (hello col 301)
# 14 empty line       15 aaaa         16 token=SUPERSECRETABC
{
  printf 'hello world\n'
  printf 'helo\n'
  printf 'HELLO\n'
  printf 'zzzzzz\n'
  printf 'hello, world\n'
  printf "can't stop\n"
  printf 'foo-bar baz\n'
  printf 'hello  world\n'
  printf ' foo\n'
  printf 'hello\tworld\n'
  printf 'h\303\251llo world\n'
  i=0
  while [ "$i" -lt 300 ]; do
    printf 'x'
    i=$((i + 1))
  done
  printf '\n'
  i=0
  while [ "$i" -lt 60 ]; do
    printf 'word '
    i=$((i + 1))
  done
  printf 'hello\n'
  printf '\n'
  printf 'aaaa\n'
  printf 'token=SUPERSECRETABC\n'
} >"$WORK/spell.txt"
printf 'hello\n' >"$WORK/known.txt"
printf 'helo\n' >"$WORK/miss.txt"
printf 'hello world\n' >"$WORK/space.txt"
printf '# Title\n\nhello\n' >"$WORK/doc.md"

cat >"$FIXTURE" <<'EOF'
the 100000
hello 1000
help 500
hell 400
hellos 10
world 900
can't 300
don't 200
foo-bar 100
one 5000
aaa 10
aaaaa 9
aaab 8
aaac 7
aaad 6
aaae 5
aaaf 4
EOF

cat >"$S/profile.json" <<EOF
{"schema":"trich-init/v1","profile":"Spell151","options":{},"commands":[],"bindings":[{"key":"C-c s","command":"spell check word at point"}],"places":[],"roots":[],"warnings":[]}
EOF

"$GO_WRAPPER" --service socket --runtime-dir "$RT" \
  --work "$WORK" --context-id ctx-host-spell151 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S/empty.events.jsonl" \
  >"$S/svc.out" 2>"$S/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: spell service exited early" >&2
    cat "$S/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || {
  echo "test: spell service socket missing" >&2
  cat "$S/svc.err" >&2 || true
  exit 1
}
TOKEN_VALUE=$(cat "$TOKEN")

# run_spell NAME SCRIPT [host args...]
# Env knobs: SPELL_DICT (default fixture; "default" omits override),
# SPELL_LOADING=1 forced loading, SPELL_WL_DISPLAY alternate Weston socket.
run_spell() {
  name=$1
  script=$2
  shift 2
  d="$S/run-$name"
  mkdir -p "$d/steps"
  dict_arg="$FIXTURE"
  if [ "${SPELL_DICT:-}" = "default" ]; then
    dict_arg=""
  elif [ -n "${SPELL_DICT:-}" ]; then
    dict_arg="${SPELL_DICT}"
  fi
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${SPELL_WL_DISPLAY:-wayland-test}" \
    TRICH_SPELL_SYNC=1 TRICH_SPELL_DICTIONARY="$dict_arg" \
    TRICH_SPELL_LOADING="${SPELL_LOADING:-}" \
    timeout 55 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
    --role edit --work "$WORK" --exit-after-ready \
    --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    "$@" >"$d/out" 2>"$d/err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 151 spell $name exited $rc" >&2
    cat "$d/out" "$d/err" "$S/svc.err" >&2 || true
    exit 1
  fi
  require_stage "$d/err" ready
  if grep -q 'script_step .*response_ok=0' "$d/out"; then
    echo "test: 151 spell $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$d/out" >&2 || true
    exit 1
  fi
}

# ---------- 1. Main fixture behavior, prompt, click, surfaces, rawkey ------
cat >"$S/main.txt" <<'EOF'
open-file spell.txt 1 1
key A-$
command run spell check word at point
describe-key open
describe-key key A-$
describe-key open
open-file spell.txt 2 1
key A-$
command run spell check word at point
open-file spell.txt 3 1
command run spell check word at point
open-file spell.txt 4 1
key A-$
open-file spell.txt 1 6
command run spell check word at point
open-file spell.txt 1 7
command run spell check word at point
open-file spell.txt 1 12
command run spell check word at point
open-file spell.txt 8 8
command run spell check word at point
open-file spell.txt 8 6
command run spell check word at point
open-file spell.txt 9 3
command run spell check word at point
open-file spell.txt 10 1
command run spell check word at point
open-file spell.txt 11 2
command run spell check word at point
open-file spell.txt 11 7
command run spell check word at point
open-file spell.txt 12 1
command run spell check word at point
open-file spell.txt 13 301
command run spell check word at point
open-file spell.txt 14 1
key A-$
open-file spell.txt 15 1
key A-$
open-file spell.txt 16 1
key A-$
open-file spell.txt 5 1
command run spell check word at point
open-file spell.txt 6 1
command run spell check word at point
open-file spell.txt 7 1
command run spell check word at point
command run spell check word
text hello
key Enter
command run spell check word
text helo
key Enter
command run spell check word
text HeLLo
key Enter
command run spell check word
text SECRETWORD
key Escape
command run spell check word
key Enter
command run spell check word
text héllo
key Enter
command run spell check word
text token=SUPERSECRETABC
key Enter
open-file miss.txt 1 1
key A-x
text spell check word at point
key Enter
open-file space.txt 1 1
click active 0 7
command run spell check word at click
rawkey 56 down
rawkey 42 down
rawkey 5 down
rawkey 5 up
rawkey 42 up
rawkey 56 up
open-dir .
command run spell check word at point
key A-$
open-file miss.txt 1 1
command run code
command run spell check word at point
open-file doc.md 1 1
command run rich
command run spell check word at point
open-file miss.txt 1 1
command run compile
text printf hi
key Enter
command run spell check word at point
EOF
run_spell main "$S/main.txt" --width 800 --height 400
cp "$S/run-main/out" /tmp/opencode/151-main.out

# Secret/token non-leak across all host/helper/service logs and PPMs.
for f in "$S"/run-main/* "$S/runtime"/* "$S/svc.out" "$S/svc.err"; do
  [ -f "$f" ] || continue
  if grep -aFq 'SUPERSECRETABC' "$f"; then
    echo "test: 151 spell secret leaked into $f" >&2
    exit 1
  fi
done
if grep -aFq 'SECRETWORD' "$S/run-main/out" "$S/run-main/err" \
   "$S/run-main"/steps/*.ppm; then
  echo "test: 151 spell prompt secret leaked" >&2
  exit 1
fi
if grep -aFq "$TOKEN_VALUE" "$S/run-main/out" "$S/run-main/err" \
   "$S/run-main"/steps/*.ppm; then
  echo "test: 151 spell capability token leaked" >&2
  exit 1
fi

node - "$S/run-main/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 151 spell main ' + m); process.exit(1) }
function has(re, desc, min = 1) {
  const n = lines.filter(l => re.test(l)).length
  if (n < min) fail(desc + ' missing ' + re + ' count=' + n)
}
function none(re, desc) {
  const hit = lines.filter(l => re.test(l))
  if (hit.length) fail(desc + ' unexpected ' + JSON.stringify(hit.slice(0, 4)))
}
function count(re) { return lines.filter(l => re.test(l)).length }

has(/^info spell_loader state=ready words=17 bytes=/, 'fixture loader ready')
has(/^info host_command kind=execute command="spell check word at point" source=key context=service ok=1 result=ok /, 'A-$ key dispatch')
has(/^info host_command kind=execute command="spell check word at point" source=direct context=service ok=1 result=ok /, 'command dispatch')
has(/^info host_command kind=execute command="spell check word at point" source=prompt context=service ok=1 result=ok /, 'A-x prompt dispatch')
has(/^info describe_key key="A-\$" command="spell check word at point" desc="Check spelling of the word at point" context="service" mode=editable found=1$/, 'describe-key A-$')
has(/^info host_say source=spell context=service surface=editable mode=editable entries=\d+ text="OK"$/, 'known word say OK')
has(/^info host_yell source=spell .* hot_ms=5000 entries=\d+ text="hello \(OR  help hell hellos\)"$/, 'helo suggestion format/order')
has(/^info host_yell source=spell .* text="hello \(OR  hell hellos\)"$/, 'punctuation suggestion format')
has(/^info host_yell source=spell .* text="aaa \(OR  aaaaa aaab aaac aaad\.\.\.\)"$/, 'cap ellipsis format')
if (count(/^info host_yell source=spell .* text="\?\?"$/) < 7)
  fail('expected multiple ?? yells (unknown/no-word/empty/secret/read-only)')
has(/^info spell_check mode=at-point surface=editable context=service result=ok status=ok word_len=5 suggestions=0 alternatives=0 truncated=0 reason=- line=0 col=0 no_raw_word=1 source=key$/, 'known at-point log')
has(/^info spell_check mode=at-point surface=editable context=service result=ok status=suggestions word_len=4 suggestions=4 alternatives=3 truncated=0 reason=- line=1 col=0 no_raw_word=1 source=key$/, 'helo suggestion log')
has(/^info spell_check mode=at-point .* status=suggestions word_len=4 suggestions=7 alternatives=4 truncated=1 .*line=14 /, 'cap log')
has(/^info spell_check mode=at-point .* reason=no_word .*line=0 col=5 /, 'cursor on space no-word log')
has(/^info spell_check mode=at-point .* reason=no_word .*line=0 col=11 /, 'past EOL trailing space no-word log')
has(/^info spell_check mode=at-point .* word_len=5 .*line=0 col=6 /, 'next token world log')
has(/^info spell_check mode=at-point .* word_len=5 .*line=0 col=11 /, 'past EOL walks back last token log')
has(/^info spell_check mode=at-point .* status=ok word_len=5 .*line=1 col=0 /, 'case-insensitive HELLO log')
has(/^info spell_check mode=at-point .* word_len=5 .*line=7 col=7 /, 'double leading space token log')
has(/^info spell_check mode=at-point .* reason=no_word .*line=8 col=2 /, 'single leading space Bred quirk log')
has(/^info spell_check mode=at-point .* word_len=10 .*line=9 col=0 /, 'tab stays in token word_len log')
has(/^info spell_check mode=at-point .* word_len=6 .*line=10 col=1 /, 'UTF-8 token byte length log')
has(/^info spell_check mode=at-point .* status=ok word_len=1 .*line=10 col=6 /, 'UTF-8 following ascii token log')
has(/^info spell_check mode=at-point .* word_len=255 .*line=11 col=0 /, 'long token bounded 255 log')
has(/^info spell_check mode=at-point .* status=ok word_len=5 .*line=12 col=300 /, 'long line end hello log')
has(/^info spell_check mode=at-point .* reason=no_word .*line=13 col=0 /, 'empty line no-word log')
has(/^info spell_check mode=at-point .* status=ok word_len=5 .*line=4 col=0 /, 'punct hello, log')
has(/^info spell_check mode=at-point .* status=ok word_len=5 .*line=5 col=0 /, 'apostrophe can\'t log')
has(/^info spell_check mode=at-point .* status=ok word_len=7 .*line=6 col=0 /, 'hyphen foo-bar log')
has(/^info spell_check mode=at-point .* word_len=21 .*line=15 col=0 no_raw_word=1/, 'secret buffer word length only log')
// Prompt panel/editor/redaction/result assertions.
has(/^info host_ui_text kind=prompt-panel text="Check spelling of"$/, 'prompt panel title Check spelling of')
has(/^info host_prompt active=1 kind=spell-check target= session= text="" event=open$/, 'prompt open')
has(/^info host_prompt active=1 kind=spell-check .*text="<redacted>" event=edit$/, 'prompt edit redacted', 4)
has(/^info host_prompt active=1 kind=spell-check .*event=submit$/, 'prompt submit')
has(/^info host_prompt active=1 kind=spell-check .*event=cancel$/, 'prompt cancel')
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=ok word_len=5 suggestions=0 alternatives=0 truncated=0 no_raw_word=1$/, 'prompt hello result')
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=suggestions word_len=4 suggestions=4 alternatives=3 truncated=0 no_raw_word=1$/, 'prompt helo result')
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=unknown word_len=0 suggestions=0 alternatives=0 truncated=0 no_raw_word=1$/, 'prompt empty result')
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=suggestions word_len=6 suggestions=2 alternatives=1 truncated=0 no_raw_word=1$/, 'prompt UTF-8 result')
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=unknown word_len=21 suggestions=0 alternatives=0 truncated=0 no_raw_word=1$/, 'prompt secret result')
has(/^info host_prompt_result kind=spell-check action=cancel ok=1 source=prompt context=service result=cancel no_mutation=1 no_raw_word=1$/, 'prompt cancel result no mutation')
has(/^info host_prompt active=1 kind=spell-check .*text="<redacted>"/, 'prompt logs redacted')
none(/^info host_prompt .*text="SECRETWORD"|^info host_prompt .*text="token=SUPERSECRETABC"/, 'prompt raw secret leaked')
none(/^info script_step .*command=text SECRETWORD|^info script_step .*command=text token=/, 'script step raw secret leaked')
has(/^info script_step .*command=text <redacted> /, 'script step text redacted', 1)
// Prompt submits: OK, helo suggestion (twice: prompt + UTF-8), unknown.
has(/^info host_say source=spell .* text="OK"$/, 'prompt OK say', 2)
has(/^info host_yell source=spell .* text="hello \(OR  help hell hellos\)"$/, 'prompt helo yell', 2)
// Click and rawkey paths.
has(/^info selection action=click source=pointer .* line=0 col=7 /, 'pointer click moved point to world')
has(/^info spell_click surface=editable context=service context_menu=none fallback=point no_mutation=1 source=direct$/, 'click fallback log')
has(/^info spell_check mode=click surface=editable context=service result=ok status=ok word_len=5 .*line=0 col=6 .*source=direct$/, 'click command checked clicked word')
has(/^key source=wayland .*token=A-\$ /, 'rawkey Alt+Shift+4 token=A-$')
if (count(/^info host_command kind=execute command="spell check word at point" source=key .*result=ok /) < 2)
  fail('rawkey A-$ dispatch missing')
// Read-only Dir/Code/Markdown/output surfaces: noop + ??, no mutation.
has(/^info spell_check mode=at-point surface=dir context=service result=noop status=unknown word_len=0 .*reason=not_editable /, 'Dir noop')
has(/^info spell_check mode=at-point surface=code context=service result=noop status=unknown word_len=0 .*reason=not_editable /, 'Code noop')
has(/^info spell_check mode=at-point surface=markdown context=service result=noop status=unknown word_len=0 .*reason=not_editable /, 'Markdown noop')
has(/^info spell_check mode=at-point surface=output context=service result=noop status=unknown word_len=0 .*reason=not_editable /, 'Output noop')
if (count(/^info host_command kind=execute command="spell check word at point" source=key .*ok=0 result=noop /) < 1)
  fail('A-$ unbound surface noop dispatch missing')
none(/SUPERSECRETABC|SECRETWORD/, 'secret leaked in main out')
console.log('  spell151 main behavior/prompt/click/surfaces/rawkey assertions PASS')
NODE

# ---------- 2. Profile binding hook ----------
cat >"$S/profile.txt" <<'EOF'
open-file miss.txt 1 1
key C-c s
EOF
run_spell profile "$S/profile.txt" --width 800 --height 400 \
  --profile-config "$S/profile.json"
node - "$S/run-profile/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 151 spell profile ' + m); process.exit(1) }
function has(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
has(/^info profile_binding key="C-c s" command="spell check word at point" source=key$/, 'profile binding log')
has(/^info host_command kind=execute command="spell check word at point" source=key context=service ok=1 result=ok /, 'profile command dispatch')
has(/^info host_yell source=spell .* text="hello \(OR  help hell hellos\)"$/, 'profile spell result')
console.log('  spell151 profile binding assertions PASS')
NODE

# ---------- 3. Bundled default offline dictionary path ----------
cat >"$S/default.txt" <<'EOF'
open-file known.txt 1 1
key A-$
open-file miss.txt 1 1
key A-$
EOF
SPELL_DICT=default run_spell default "$S/default.txt" --width 800 --height 400
node - "$S/run-default/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 151 spell default ' + m); process.exit(1) }
function has(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
has(/^info spell_loader state=ready words=82765 bytes=1331885$/, 'bundled dictionary loaded')
has(/^info host_say source=spell .* text="OK"$/, 'real dictionary known word OK')
has(/^info spell_check mode=at-point .* status=suggestions .*word_len=4 .*line=0 col=0 /, 'real dictionary helo suggestions')
if (!lines.some(l => /^info host_yell source=spell .* text="hello/.test(l)))
  fail('real dictionary helo top suggestion not hello')
has(/^info spell_check mode=at-point .* status=ok .*word_len=5 .*line=0 col=0 /, 'real dictionary hello known')
console.log('  spell151 default bundled dictionary assertions PASS')
NODE

# ---------- 4. Loading state + missing dictionary graceful ----------
cat >"$S/loading.txt" <<'EOF'
open-file spell.txt 1 1
key A-$
open-file spell.txt 14 1
key A-$
command run spell check word
text hello
key Enter
open-file miss.txt 1 1
command run spell check word
text helo
key Enter
EOF
SPELL_LOADING=1 run_spell loading "$S/loading.txt" --width 800 --height 400
node - "$S/run-loading/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 151 spell loading ' + m); process.exit(1) }
function has(re, desc, min = 1) {
  const n = lines.filter(l => re.test(l)).length
  if (n < min) fail(desc + ' missing ' + re + ' count=' + n)
}
has(/^info spell_loader state=loading reason=forced_test$/, 'forced loading log')
has(/^info host_yell source=spell .* text="Spell checker still loading"$/, 'loading yell', 3)
has(/^info host_yell source=spell .* text="\?\?"$/, 'loading no word still ??')
has(/^info spell_check mode=at-point .* status=loading .*word_len=5 .*line=0 col=0 /, 'loading at-point log')
has(/^info spell_check mode=prompt .* status=loading .*reason=- /, 'loading prompt log', 2)
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=loading /, 'loading prompt result', 2)
console.log('  spell151 loading assertions PASS')
NODE

cat >"$S/missing.txt" <<'EOF'
open-file known.txt 1 1
key A-$
command run spell check word
text hello
key Enter
EOF
SPELL_DICT="$S/no-such-dictionary.txt" run_spell missing "$S/missing.txt" \
  --width 800 --height 400
node - "$S/run-missing/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 151 spell missing ' + m); process.exit(1) }
function has(re, desc, min = 1) {
  const n = lines.filter(l => re.test(l)).length
  if (n < min) fail(desc + ' missing ' + re + ' count=' + n)
}
has(/^info spell_loader state=error reason=missing$/, 'missing dictionary loader log')
has(/^info host_yell source=spell .* text="Spell checker unavailable"$/, 'unavailable yell', 2)
has(/^info spell_check mode=at-point .* status=unavailable .*reason=missing /, 'unavailable at-point log')
has(/^info spell_check mode=prompt .* status=unavailable .*reason=missing /, 'unavailable prompt log')
has(/^info host_prompt_result kind=spell-check action=submit ok=1 result=unavailable /, 'unavailable prompt result')
console.log('  spell151 unavailable assertions PASS')
NODE

# ---------- 5. Theme/narrow/scale2 status PPM evidence ----------
cat >"$S/ppm.txt" <<'EOF'
open-file miss.txt 1 1
key A-$
open-file known.txt 1 1
key A-$
EOF
for spec in dark:800:400:dark light:800:400:light modern:800:400:modern-dark \
            narrow:360:240:dark; do
  name=${spec%%:*}
  rest=${spec#*:}
  width=${rest%%:*}
  rest=${rest#*:}
  height=${rest%%:*}
  theme=${rest#*:}
  run_spell "ppm-$name" "$S/ppm.txt" --width "$width" --height "$height" \
    --theme "$theme"
  grep -q '^info host_yell source=spell ' "$S/run-ppm-$name/out" || {
    echo "test: 151 $name yell missing" >&2
    exit 1
  }
  grep -q '^info host_say source=spell ' "$S/run-ppm-$name/out" || {
    echo "test: 151 $name say missing" >&2
    exit 1
  }
  if cmp -s "$S/run-ppm-$name/steps/step-01.ppm" \
     "$S/run-ppm-$name/steps/step-02.ppm"; then
    echo "test: 151 $name yell PPM identical to baseline" >&2
    exit 1
  fi
  if cmp -s "$S/run-ppm-$name/steps/step-03.ppm" \
     "$S/run-ppm-$name/steps/step-04.ppm"; then
    echo "test: 151 $name say PPM identical to baseline" >&2
    exit 1
  fi
  if cmp -s "$S/run-ppm-$name/steps/step-02.ppm" \
     "$S/run-ppm-$name/steps/step-04.ppm"; then
    echo "test: 151 $name yell/say PPM identical" >&2
    exit 1
  fi
  check_ppm_ink "$S/run-ppm-$name/final.ppm" "$width" "$height" 50 >/dev/null
done
if cmp -s "$S/run-ppm-dark/final.ppm" "$S/run-ppm-light/final.ppm"; then
  echo "test: 151 dark/light PPM identical" >&2
  exit 1
fi
if cmp -s "$S/run-ppm-dark/final.ppm" "$S/run-ppm-modern/final.ppm"; then
  echo "test: 151 dark/modern PPM identical" >&2
  exit 1
fi
if [ "$(wc -c <"$S/run-ppm-dark/final.ppm")" = \
     "$(wc -c <"$S/run-ppm-narrow/final.ppm")" ]; then
  if cmp -s "$S/run-ppm-dark/final.ppm" "$S/run-ppm-narrow/final.ppm"; then
    echo "test: 151 narrow PPM identical to dark" >&2
    exit 1
  fi
fi
grep -q '^info viewport .* cols=2[0-9] ' "$S/run-ppm-narrow/out" || {
  echo "test: 151 narrow viewport not narrow" >&2
  grep '^info viewport' "$S/run-ppm-narrow/out" >&2 || true
  exit 1
}

# Scale=2 parity under a second headless Weston.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$S/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$S/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    cat "$S/weston-s2.log" >&2
    exit 1
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || {
  cat "$S/weston-s2.log" >&2
  exit 1
}
SPELL_WL_DISPLAY=wayland-test-s2 run_spell ppm-scale2 "$S/ppm.txt" \
  --width 800 --height 400 --theme dark
grep -q '^info viewport .* scale=2 ' "$S/run-ppm-scale2/out" || {
  echo "test: 151 scale2 viewport missing" >&2
  grep '^info viewport' "$S/run-ppm-scale2/out" >&2 || true
  exit 1
}
node - "$S/run-ppm-scale2/final.ppm" <<'NODE'
const fs = require('fs')
const b = fs.readFileSync(process.argv[2])
const s = b.subarray(0, 64).toString('ascii')
const m = s.match(/^P6\s+(\d+)\s+(\d+)\s+/)
if (!m || Number(m[1]) !== 1600 || Number(m[2]) !== 800) {
  console.error('test: 151 scale2 bad ppm ' + s.split('\n')[0])
  process.exit(1)
}
console.log('  spell151 scale2 PPM 1600x800 PASS')
NODE
if cmp -s "$S/run-ppm-scale2/steps/step-01.ppm" \
   "$S/run-ppm-scale2/steps/step-02.ppm"; then
  echo "test: 151 scale2 yell PPM identical to baseline" >&2
  exit 1
fi
if cmp -s "$S/run-ppm-scale2/steps/step-03.ppm" \
   "$S/run-ppm-scale2/steps/step-04.ppm"; then
  echo "test: 151 scale2 say PPM identical to baseline" >&2
  exit 1
fi
echo "test: 151 spell PPM dark/light/modern/narrow/scale2 PASS"

# Service cleanup.
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS todo 151 spell check word at point/prompt/click/dictionary/PPM"
