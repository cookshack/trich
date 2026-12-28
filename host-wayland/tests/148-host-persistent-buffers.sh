#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 144. Todo 118: service-backed persistent built-in pane buffers.
# Covers About/Options/Man/Buffers/Describe/Describe Cmd/Messages/VC (plus
# restored Samples and top) as shared ring/buffer-list records, singleton
# reuse/scroll preservation, About link->Dir->bury, split per-pane scroll,
# normal close-buffer/reopen identity, read-only/quit guards, dark/light PPM
# and token/secret non-leak.
PB_DIR="$TMP/persist"
PB_RUNTIME="$PB_DIR/runtime"
PB_WORK="$PB_DIR/work"
PB_SOCK="$PB_RUNTIME/context.sock"
PB_TOKEN="$PB_RUNTIME/token"
PB_CFG="$PB_DIR/profile.json"
PB_FAKEBIN="$PB_DIR/bin"
PB_SAMPLES="$PB_DIR/samples"
PB_STEPS="$PB_DIR/steps"
PB_SECRET="PERSIST_SECRET_118_VALUE"
mkdir -p "$PB_RUNTIME" "$PB_WORK" "$PB_FAKEBIN" "$PB_SAMPLES" "$PB_STEPS"
chmod 700 "$PB_RUNTIME"
printf 'alpha\n' >"$PB_WORK/a.txt"
printf 'beta\n' >"$PB_WORK/b.txt"
printf 'package main\n\nfunc main() {}\n' >"$PB_SAMPLES/go.go"
cat >"$PB_FAKEBIN/man" <<'SH'
#!/bin/sh
if [ "$1" = "-w" ]; then printf '/fake/man1/body.1.gz\n'; exit 0; fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - persistent buffer demo\n\nSEE ALSO\n       printf(3)\n'
SH
chmod +x "$PB_FAKEBIN/man"
cat >"$PB_CFG" <<JSON
{"schema":"trich-init/v1","profile":"Persist","options":{"auth.secret":"$PB_SECRET"},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$PB_CFG"
if command -v git >/dev/null 2>&1; then
  git -C "$PB_WORK" init -q -b main
  git -C "$PB_WORK" config user.name "Persist Host"
  git -C "$PB_WORK" config user.email "persist@example.test"
  git -C "$PB_WORK" add a.txt b.txt
  git -C "$PB_WORK" commit -q -m "initial"
  printf 'alpha changed\n' >"$PB_WORK/a.txt"
fi

start_pb_service() {
  name=$1
  : >"$PB_DIR/$name.svc.out"
  : >"$PB_DIR/$name.svc.err"
  PATH="$PB_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
    --runtime-dir "$PB_RUNTIME" --work "$PB_WORK" \
    --context-id "ctx-host-persist-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
    >"$PB_DIR/$name.svc.out" 2>"$PB_DIR/$name.svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$PB_SOCK" ] && [ "$i" -lt 400 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || { cat "$PB_DIR/$name.svc.err" >&2; exit 1; }
    sleep 0.02; i=$((i + 1))
  done
  [ -S "$PB_SOCK" ] || { cat "$PB_DIR/$name.svc.err" >&2; exit 1; }
  PB_TOKEN_VALUE=$(cat "$PB_TOKEN")
}

start_pb_service main

cat >"$PB_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1
key C-h
key a
about status
about page-down
about status
buffers open
buffers status
buffers select About
buffers status
key Escape
command run about
about status
key C-x
key C-b
about status
command run about
about status
about top
about status
key C-o
about bottom
about status
key C-o
about status
key C-o
about status
key C-x
key 0
key Escape
about status
command run about
about status
key Escape
command run options
options status
command run options
options status
man open body 1
man wait 5000
man status
command run describe buffer
describe-buffer status
describe-command view about
describe-command status
say PERSIST_TEST_MSG
messages open
messages status
vc open status
vc wait 5000
vc status
command run top
samples open
samples status
buffers open
buffers status
buffers filter builtin
buffers status
SCRIPT
set +e
PATH="$PB_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 50 "$BIN" --socket "$PB_SOCK" --token-file "$PB_TOKEN" --role edit \
  --host-token-file "$PB_RUNTIME/host-token" \
  --work "$PB_WORK" --profile-config "$PB_CFG" --samples-dir "$PB_SAMPLES" \
  --exit-after-ready --script "$PB_DIR/script.txt" \
  --ppm-step-dir "$PB_STEPS" --ppm "$PB_DIR/main.ppm" \
  --width 900 --height 420 >"$PB_DIR/main.out" 2>"$PB_DIR/main.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 144 main host rc=$rc" >&2
  cat "$PB_DIR/main.out" "$PB_DIR/main.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$PB_DIR/main.err" || {
  echo "test: 144 missing ready" >&2; cat "$PB_DIR/main.err" >&2; exit 1
}
if grep -q 'response_ok=0' "$PB_DIR/main.out"; then
  echo "test: 144 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$PB_DIR/main.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$PB_DIR/main.out"; then
  echo "test: 144 service error" >&2
  grep '^info service_response .*ok=0' "$PB_DIR/main.out" >&2 || true
  exit 1
fi

PB_DIR="$PB_DIR" PB_TOKEN_VALUE="$PB_TOKEN_VALUE" PB_SECRET="$PB_SECRET" \
node - "$PB_DIR/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
const builtinViews = []
const reqs = []
const items = []
const serviceBuiltin = []
let cur = blank()
function blank() {
  return {
    reqs: [], items: [], about: [], aboutOpen: [], aboutClose: [],
    options: [], optionsOpen: [], man: [], describe: [], dcmd: [],
    messages: [], vc: [], top: [], samples: [], buffers: [],
    buries: [], close: [], svc: []
  }
}
function fail(m) { console.error('test: 144 ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function kv(line, key) {
  const m = line.match(new RegExp('(?:^| )' + key + '=("[^"]*"|[^ ]+)'))
  return m ? m[1].replace(/^"|"$/g, '') : ''
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) { cur.reqs.push(line); reqs.push(line) }
  else if (line.startsWith('info service_builtin ')) {
    cur.svc.push(line); serviceBuiltin.push(line)
  }
  else if (line.startsWith('info buffers_item ')) { cur.items.push(line); items.push(line) }
  else if (line.startsWith('info about_status ')) cur.about.push(line)
  else if (line.startsWith('info about_open ')) cur.aboutOpen.push(line)
  else if (line.startsWith('info about_close ')) cur.aboutClose.push(line)
  else if (line.startsWith('info options_status ')) cur.options.push(line)
  else if (line.startsWith('info options_open ')) cur.optionsOpen.push(line)
  else if (line.startsWith('info man_status ')) cur.man.push(line)
  else if (line.startsWith('info describe_buffer_status ')) cur.describe.push(line)
  else if (line.startsWith('info describe_command_status ')) cur.dcmd.push(line)
  else if (line.startsWith('info messages_status ')) cur.messages.push(line)
  else if (line.startsWith('info vc_status ')) cur.vc.push(line)
  else if (line.startsWith('info host_bury ')) cur.buries.push(line)
  else if (line.startsWith('info host_close_buffer ')) cur.close.push(line)
  else if (line.startsWith('info host_top ')) cur.top.push(line)
  else if (line.startsWith('info samples_status ')) cur.samples.push(line)
  else if (line.startsWith('info buffers_status ')) cur.buffers.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      const n = Number(m[1])
      steps[n] = {
        ...cur, line,
        focus: kv(line, 'focus'),
        pane: kv(line, 'active_pane'),
        title: kv(line, 'active_title'),
        kind: kv(line, 'active_kind')
      }
      cur = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
// Every built-in surface is a service-owned read-only record with canonical
// metadata; Samples was opened via the direct service contract below.
for (const [ surface, title, policy ] of [
  [ 'about', 'About', 'identity' ],
  [ 'options', 'Options', 'identity' ],
  [ 'man', 'Man', 'cleared' ],
  [ 'buffers', 'Buffers', 'identity' ],
  [ 'describe', 'Describe Buffer', 'identity' ],
  [ 'describe-command', 'Describe Cmd', 'identity' ],
  [ 'messages', 'Messages', 'cleared' ],
  [ 'vc', 'VC', 'cleared' ],
]) {
  one(serviceBuiltin, new RegExp('^info service_builtin view=view-[0-9]+ kind=builtin surface=' + surface + ' title="' + title.replace(/ /g, ' ') + '" mode=read-only restore_policy=' + policy + ' editable=0'), 'service builtin ' + surface)
  one(reqs, new RegExp('^info window_request .* op=builtin .*fields="action":"(open|focus)","surface":"' + surface + '"'), 'host builtin open ' + surface)
}
// Builtin select payloads are redacted in logs (no cursor/selected/line_count).
for (const l of reqs) {
  if (/ op=builtin .*"action":"select"/.test(l))
    fail('builtin select fields not redacted: ' + l)
  if (/ op=builtin .*fields=<redacted>/.test(l)) { /* expected */ }
}
if (!reqs.some(l => / op=builtin .*fields=<redacted>/.test(l)))
  fail('missing redacted builtin select request log')
one(reqs, /^info window_request .* op=view-scroll /, 'builtin pane scroll request')

// About open + scroll, Buffers row/selection, singleton reopen, bury, split.
one(step(4).aboutOpen, /^info about_open ok=1 active=1 .*source=key$/, 'about open')
const aboutA = step(4).focus
if (!aboutA || !aboutA.startsWith('view-')) fail('about view id missing')
one(step(5).about, /^info about_status active=1 .*lines=31 scroll=0 rows=/, 'about top status')
one(step(7).about, /^info about_status active=1 .*lines=31 scroll=11 rows=20/, 'about scrolled status')
one(step(9).buffers, /^info buffers_status active=1 /, 'buffers list open')
one(step(9).items.map(l => l), /kind=builtin mode=View marker=none icon=V .*pseudo=0 name_len=7 path_len=0 .*/, 'buffers About builtin row')
one(step(11).buffers, / selected_kind=builtin selected_mode=View /, 'buffers selected builtin row')
one(step(12).reqs, /op=close-buffer .*fields="view":"view-[0-9]+"$/, 'buffers Escape close-buffer')
if (step(13).focus !== aboutA)
  fail('about reopen created duplicate view: ' + aboutA + ' -> ' + step(13).focus)
one(step(14).about, /^info about_status active=1 .*scroll=11 rows=20/, 'about reopen preserves scroll')
one(step(16).reqs, /op=bury /, 'about bury service request')
one(step(16).buries, /^info host_bury action=bury source=key ok=1 result=ok /, 'about host bury')
one(step(17).about, /^info about_status active=0 /, 'about inactive after bury')
if (step(18).focus !== aboutA)
  fail('about reopen after bury reused different id: ' + aboutA + ' -> ' + step(18).focus)
one(step(19).about, /^info about_status active=1 .*scroll=11 rows=20/, 'about reuse preserves scroll after bury')
one(step(20).reqs, /op=view-scroll /, 'about top scroll request')
one(step(21).about, /^info about_status active=1 .*scroll=0 rows=/, 'about top status')
one(step(22).reqs, /op=pane .*fields="action":"split","orientation":"horizontal"/, 'about split request')
const paneSplit = step(22).pane
one(step(24).about, new RegExp('^info about_status active=1 pane=' + paneSplit + ' lines=31 scroll=21 rows=10'), 'split pane scrolled')
const paneOther = step(25).pane
one(step(26).about, new RegExp('^info about_status active=1 pane=' + paneOther + ' lines=31 scroll=0 rows='), 'other split pane independent scroll')
one(step(28).about, new RegExp('^info about_status active=1 pane=' + paneSplit + ' lines=31 scroll=21 rows=10'), 'split pane scroll preserved')
one(step(30).reqs, /op=pane .*fields="action":"close"$/, 'split pane close request')
one(step(31).reqs, new RegExp('op=close-buffer .*fields="view":"' + aboutA + '"$'), 'about Escape normal close-buffer')
one(step(32).about, /^info about_status active=0 /, 'about closed after Escape')
if (!step(33).focus || step(33).focus === aboutA)
  fail('about reopen after close did not create fresh view: ' + aboutA + ' -> ' + step(33).focus)
const aboutB = step(33).focus
one(step(34).about, /^info about_status active=1 /, 'fresh about active')
one(step(35).reqs, new RegExp('op=close-buffer .*fields="view":"' + aboutB + '"$'), 'fresh about Escape close')

// Options reuse, Man/Describe/Describe Cmd/Messages/VC/top/Samples live.
one(step(37).options, /^info options_status active=1 /, 'options open')
if (!step(36).focus || step(36).focus !== step(39).focus)
  fail('options reopen did not reuse view')
one(step(39).options, /^info options_status active=1 /, 'options reused')
one(step(42).man, /^info man_status active=1 .*ok=1 status=ok lines=/, 'man open')
one(step(44).describe, /^info describe_buffer_status active=1 /, 'describe open')
one(step(46).dcmd, /^info describe_command_status active=1 /, 'describe-command open')
one(step(49).messages, /^info messages_status active=1 .*entries=[1-9]/, 'messages open')
one(step(52).vc, /^info vc_status active=1 .*have_result=1 /, 'vc open')
one([ step(53).line ], /active_kind=processes active_title="top"/, 'top open processes view')
one(step(55).samples, /^info samples_status active=1 mode=dir files=1 /, 'samples Dir command preserved')

// Final buffers list contains all live builtins, plus processes/Dir parity.
one(step(57).buffers, /^info buffers_status active=1 .* selected_kind=builtin /, 'buffers final active')
const builtinRows = step(59).items.filter(l => / kind=builtin mode=View /.test(l))
if (builtinRows.length < 7)
  fail('expected live builtin rows in filtered Buffers list, got ' + builtinRows.length)
one(step(59).items.map(l => l), /selected_kind=builtin|kind=builtin .*selected=1/, 'filtered builtin selection')
for (const l of step(59).items) {
  if (!/ kind=builtin /.test(l)) fail('builtin filter leaked non-builtin row: ' + l)
}
one([ step(53).line ], / panes=1 /, 'single pane view state')
one(step(57).buffers, / selected_kind=builtin /, 'Buffers selected row is builtin')
const outText = lines.join('\n')
if (outText.indexOf(process.env.PB_TOKEN_VALUE) >= 0)
  fail('capability token leaked into logs')
if (outText.indexOf(process.env.PB_SECRET) >= 0)
  fail('profile secret leaked into logs')
console.log('  persistent buffers service/ring/split/close assertions PASS')
NODE

check_ppm_ink "$PB_STEPS/step-05.ppm" 900 420 100
check_ppm_ink "$PB_STEPS/step-24.ppm" 900 420 100
check_ppm_ink "$PB_DIR/main.ppm" 900 420 100
if cmp -s "$PB_STEPS/step-05.ppm" "$PB_STEPS/step-07.ppm"; then
  echo "test: 144 about scroll PPM unchanged" >&2; exit 1
fi
if cmp -s "$PB_STEPS/step-22.ppm" "$PB_STEPS/step-23.ppm"; then
  echo "test: 144 split scroll PPM unchanged" >&2; exit 1
fi

# Dark/light theme PPM on persistent About.
cat >"$PB_DIR/theme.txt" <<'SCRIPT'
open-file a.txt 1 1
command run about
about top
about status
theme light
about status
theme dark
about status
SCRIPT
mkdir -p "$PB_DIR/theme-steps"
set +e
PATH="$PB_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$PB_SOCK" --token-file "$PB_TOKEN" --role edit \
  --work "$PB_WORK" --profile-config "$PB_CFG" --samples-dir "$PB_SAMPLES" \
  --exit-after-ready --script "$PB_DIR/theme.txt" \
  --ppm-step-dir "$PB_DIR/theme-steps" --ppm "$PB_DIR/theme.ppm" \
  --width 900 --height 420 >"$PB_DIR/theme.out" 2>"$PB_DIR/theme.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 144 theme host rc=$rc" >&2
  cat "$PB_DIR/theme.out" "$PB_DIR/theme.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$PB_DIR/theme.out"; then
  echo "test: 144 theme rejected action" >&2
  cat "$PB_DIR/theme.out" >&2; exit 1
fi
check_ppm_ink "$PB_DIR/theme-steps/step-05.ppm" 900 420 100
check_ppm_ink "$PB_DIR/theme-steps/step-07.ppm" 900 420 100
if cmp -s "$PB_DIR/theme-steps/step-05.ppm" "$PB_DIR/theme-steps/step-07.ppm"; then
  echo "test: 144 dark/light PPM identical" >&2; exit 1
fi
check_ppm_ink "$PB_DIR/theme.ppm" 900 420 100

# Restored/focused host-rendered Samples builtin record (direct service op).
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"builtin","surface":"samples"}}\n' \
  >"$PB_DIR/samples-open.jsonl"
node "$AGENT_CLI" --socket "$PB_SOCK" --token-file "$PB_TOKEN" --role edit \
  --session ses_samples_builtin <"$PB_DIR/samples-open.jsonl" \
  >"$PB_DIR/samples-open.out" 2>"$PB_DIR/samples-open.err"
cat >"$PB_DIR/samples-host.txt" <<'SCRIPT'
buffers open
buffers status
buffers filter samples
buffers status
key Escape
key C-x
key k
SCRIPT
set +e
PATH="$PB_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$PB_SOCK" --token-file "$PB_TOKEN" --role edit \
  --work "$PB_WORK" --profile-config "$PB_CFG" --samples-dir "$PB_SAMPLES" \
  --exit-after-ready --script "$PB_DIR/samples-host.txt" \
  --ppm "$PB_DIR/samples-builtin.ppm" --width 900 --height 420 \
  >"$PB_DIR/samples-host.out" 2>"$PB_DIR/samples-host.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 144 samples builtin host rc=$rc" >&2
  cat "$PB_DIR/samples-host.out" "$PB_DIR/samples-host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$PB_DIR/samples-host.out"; then
  echo "test: 144 samples builtin rejected action" >&2
  cat "$PB_DIR/samples-host.out" >&2; exit 1
fi
grep -q '^info service_builtin .* surface=samples title="Samples" mode=read-only restore_policy=identity editable=0' "$PB_DIR/samples-host.out" || {
  echo "test: 144 samples builtin record missing" >&2
  grep 'service_builtin\|buffers_item\|buffers_status' "$PB_DIR/samples-host.out" >&2 || true
  exit 1
}
grep -q '^info buffers_item .* kind=builtin mode=View .*selected=1 .* name_len=7 path_len=0 ' "$PB_DIR/samples-host.out" || {
  echo "test: 144 samples builtin row missing" >&2
  grep 'buffers_item\|buffers_status' "$PB_DIR/samples-host.out" >&2 || true
  exit 1
}
grep -q '^info buffers_status active=1 .* selected_kind=builtin selected_mode=View ' "$PB_DIR/samples-host.out" || {
  echo "test: 144 samples builtin filter selection missing" >&2
  grep 'buffers_status\|buffers_item' "$PB_DIR/samples-host.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=close-buffer .*fields="view":"view-[0-9]*"' "$PB_DIR/samples-host.out" || {
  echo "test: 144 samples builtin normal close missing" >&2
  grep 'window_request\|close_buffer' "$PB_DIR/samples-host.out" >&2 || true
  exit 1
}
check_ppm_ink "$PB_DIR/samples-builtin.ppm" 900 420 100

# Clean quit guard with only a read-only builtin focused: no dirty prompt.
for f in "$PB_DIR"/*.out "$PB_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$PB_TOKEN_VALUE" "$f"; then
    echo "test: 144 capability token leaked into $f" >&2; exit 1
  fi
  if grep -Fq "$PB_SECRET" "$f"; then
    echo "test: 144 profile secret leaked into $f" >&2; exit 1
  fi
done
if grep -aFq "$PB_TOKEN_VALUE" "$PB_DIR"/*.ppm "$PB_STEPS"/*.ppm \
   "$PB_DIR/theme-steps"/*.ppm "$PB_DIR/samples-builtin.ppm" 2>/dev/null; then
  echo "test: 144 capability token leaked into PPM" >&2; exit 1
fi

# Teardown main service cleanly via agent-cli.
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' \
  >"$PB_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$PB_SOCK" --token-file "$PB_TOKEN" --role command \
  --session ses_persist_quit <"$PB_DIR/quit.jsonl" \
  >"$PB_DIR/quit.out" 2>"$PB_DIR/quit.err"
set +e; wait "$SVC_PID"; rc=$?; set -e; SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 144 main service quit rc=$rc" >&2; exit 1; }

# Fresh service: clean quit with a builtin focused must not prompt.
printf '{"type":"server.connected","data":{}}\n' >"$PB_DIR/empty.jsonl"
QG_RT="$PB_DIR/guard-runtime"
QG_WORK="$PB_DIR/guard-work"
QG_SOCK="$QG_RT/context.sock"
QG_TOKEN="$QG_RT/token"
mkdir -p "$QG_RT" "$QG_WORK"
chmod 700 "$QG_RT"
printf 'guard\n' >"$QG_WORK/g.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$QG_RT" --work "$QG_WORK" \
  --context-id ctx-host-persist-guard --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$PB_DIR/empty.jsonl" \
  >"$PB_DIR/guard.svc.out" 2>"$PB_DIR/guard.svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$QG_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$PB_DIR/guard.svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$QG_SOCK" ] || { cat "$PB_DIR/guard.svc.err" >&2; exit 1; }
QG_TOKEN_VALUE=$(cat "$QG_TOKEN")
cat >"$PB_DIR/guard.txt" <<'SCRIPT'
command run about
about status
command run quit
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --socket "$QG_SOCK" --token-file "$QG_TOKEN" --role edit \
  --work "$QG_WORK" --exit-after-ready --script "$PB_DIR/guard.txt" \
  --width 900 --height 420 >"$PB_DIR/guard.out" 2>"$PB_DIR/guard.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 144 guard host rc=$rc" >&2
  cat "$PB_DIR/guard.out" "$PB_DIR/guard.err" >&2 || true
  exit 1
}
if grep -q '^info host_quit_prompt active=1\|^info host_quit action=open kind=' "$PB_DIR/guard.out"; then
  echo "test: 144 builtin quit unexpectedly prompted" >&2
  grep 'host_quit\|host_prompt' "$PB_DIR/guard.out" >&2 || true
  exit 1
fi
grep -q '^info about_status active=1 ' "$PB_DIR/guard.out" || {
  echo "test: 144 guard About missing" >&2; cat "$PB_DIR/guard.out" >&2; exit 1
}
kill -TERM "$SVC_PID" 2>/dev/null || true
set +e; wait "$SVC_PID" 2>/dev/null; set -e; SVC_PID=""
if grep -Fq "$QG_TOKEN_VALUE" "$PB_DIR/guard.out" "$PB_DIR/guard.err"; then
  echo "test: 144 guard token leaked" >&2; exit 1
fi

echo "test: PASS persistent builtin pane buffers (About/Options/Man/Buffers/Describe/Messages/VC/Samples/top, split/close/theme)"
