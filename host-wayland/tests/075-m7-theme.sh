#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T12 host light/dark theme: palette table, --theme flag (core+service),
# A-x light mode/dark mode/toggle theme commands, script theme dark|light|toggle,
# additive host_theme/host_status theme= and host_command logs, PPM probe
# pixels, light Dir selected/Code diff/Code selected state/host prompt/overlay/panes/
# split/zoom fills and readable ink, per-session only, token non-leak.
M7T12_DIR="$TMP/m7t12"
M7T12_RUNTIME="$M7T12_DIR/runtime"
M7T12_WORK="$M7T12_DIR/work"
M7T12_SOCK="$M7T12_RUNTIME/context.sock"
M7T12_TOKEN="$M7T12_RUNTIME/token"
M7T12_STEPS1="$M7T12_DIR/steps1"
M7T12_STEPS2="$M7T12_DIR/steps2"
M7T12_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M7T12_RUNTIME" "$M7T12_WORK/sub" "$M7T12_STEPS1" "$M7T12_STEPS2"
chmod 700 "$M7T12_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7T12_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M7T12_WORK/notes.txt"
printf 'package sub\n' >"$M7T12_WORK/sub/util.go"

# Core mode: default dark PPM probe, --theme light PPM probe, A-x commands.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 15 "$BIN" --exit-after-ready --width 800 --height 200 \
  --ppm "$M7T12_DIR/dark-core.ppm" \
  >"$M7T12_DIR/dark-core.out" 2>"$M7T12_DIR/dark-core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 dark core host exited $rc" >&2
  cat "$M7T12_DIR/dark-core.out" "$M7T12_DIR/dark-core.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=flag$' "$M7T12_DIR/dark-core.out" || {
  echo "test: M7-T12 dark core missing host_theme flag log" >&2
  cat "$M7T12_DIR/dark-core.out" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 15 "$BIN" --theme light --exit-after-ready --width 800 --height 200 \
  --ppm "$M7T12_DIR/light-core.ppm" \
  >"$M7T12_DIR/light-core.out" 2>"$M7T12_DIR/light-core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 light core host exited $rc" >&2
  cat "$M7T12_DIR/light-core.out" "$M7T12_DIR/light-core.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=light source=flag$' "$M7T12_DIR/light-core.out" || {
  echo "test: M7-T12 light core missing host_theme flag log" >&2
  cat "$M7T12_DIR/light-core.out" >&2 || true
  exit 1
}
if grep -q '^info warning=frame_wait_timeout' "$M7T12_DIR/light-core.out"; then
  echo "test: M7-T12 light core had frame wait timeout" >&2
  exit 1
fi
# A-x then "light mode" in core mode: command executes and PPM matches --theme light.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 200 \
  --send-key A-x --send-key l --send-key i --send-key g --send-key h \
  --send-key t --send-key Space --send-key m --send-key o --send-key d \
  --send-key e --send-key Enter --ppm "$M7T12_DIR/cmd-light-core.ppm" \
  >"$M7T12_DIR/cmd-light-core.out" 2>"$M7T12_DIR/cmd-light-core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 core light mode command host exited $rc" >&2
  cat "$M7T12_DIR/cmd-light-core.out" "$M7T12_DIR/cmd-light-core.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=flag$' "$M7T12_DIR/cmd-light-core.out" || {
  echo "test: M7-T12 core command missing initial dark theme log" >&2
  cat "$M7T12_DIR/cmd-light-core.out" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=light source=command$' "$M7T12_DIR/cmd-light-core.out" || {
  echo "test: M7-T12 core light mode command missing host_theme log" >&2
  cat "$M7T12_DIR/cmd-light-core.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="light mode" source=prompt context=core ok=1 result=ok' "$M7T12_DIR/cmd-light-core.out" || {
  echo "test: M7-T12 core light mode host_command log missing" >&2
  grep 'host_command' "$M7T12_DIR/cmd-light-core.out" >&2 || true
  exit 1
}
# A-x then "dark mode" reverts byte-equivalent to the default dark PPM.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --width 800 --height 200 \
  --send-key A-x --send-key d --send-key a --send-key r --send-key k \
  --send-key Space --send-key m --send-key o --send-key d --send-key e \
  --send-key Enter --ppm "$M7T12_DIR/cmd-dark-core.ppm" \
  >"$M7T12_DIR/cmd-dark-core.out" 2>"$M7T12_DIR/cmd-dark-core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 core dark mode command host exited $rc" >&2
  cat "$M7T12_DIR/cmd-dark-core.out" "$M7T12_DIR/cmd-dark-core.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=command$' "$M7T12_DIR/cmd-dark-core.out" || {
  echo "test: M7-T12 core dark mode command missing host_theme log" >&2
  cat "$M7T12_DIR/cmd-dark-core.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="dark mode" source=prompt context=core ok=1 result=ok' "$M7T12_DIR/cmd-dark-core.out" || {
  echo "test: M7-T12 core dark mode host_command log missing" >&2
  grep 'host_command' "$M7T12_DIR/cmd-dark-core.out" >&2 || true
  exit 1
}
if ! cmp -s "$M7T12_DIR/light-core.ppm" "$M7T12_DIR/cmd-light-core.ppm"; then
  echo "test: M7-T12 core A-x light mode PPM differs from --theme light" >&2
  exit 1
fi
if ! cmp -s "$M7T12_DIR/dark-core.ppm" "$M7T12_DIR/cmd-dark-core.ppm"; then
  echo "test: M7-T12 core A-x dark mode PPM differs from default dark" >&2
  exit 1
fi
if cmp -s "$M7T12_DIR/dark-core.ppm" "$M7T12_DIR/light-core.ppm"; then
  echo "test: M7-T12 light core PPM identical to dark" >&2
  exit 1
fi

# Service mode fixture.
"$GO_WRAPPER" --service socket --runtime-dir "$M7T12_RUNTIME" \
  --work "$M7T12_WORK" --context-id ctx-host-m7t12 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$M7T12_FIXTURE" \
  >"$M7T12_DIR/svc.out" 2>"$M7T12_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T12_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T12 socket service exited early" >&2
    cat "$M7T12_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T12_SOCK" ] || {
  echo "test: M7-T12 context socket did not appear" >&2
  cat "$M7T12_DIR/svc.err" >&2 || true
  exit 1
}
M7T12_TOKEN_VALUE=$(cat "$M7T12_TOKEN")

cat >"$M7T12_DIR/script1.txt" <<'EOF'
command list
command open light
command select light mode
command submit
theme dark
theme toggle
key A-x
text dark mode
key Enter
key A-x
text light mode
key Enter
key A-x
text toggle theme
key Enter
theme toggle
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$M7T12_SOCK" --token-file "$M7T12_TOKEN" --role edit \
  --exit-after-ready --script "$M7T12_DIR/script1.txt" \
  --ppm-step-dir "$M7T12_STEPS1" --ppm "$M7T12_DIR/script1.ppm" \
  --width 800 --height 400 >"$M7T12_DIR/script1.out" 2>"$M7T12_DIR/script1.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T12 script1 host exited $rc" >&2
  cat "$M7T12_DIR/script1.out" "$M7T12_DIR/script1.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T12_DIR/script1.err" || {
  echo "test: M7-T12 script1 missing ready stage" >&2
  cat "$M7T12_DIR/script1.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T12_DIR/script1.out"; then
  echo "test: M7-T12 script1 rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7T12_DIR/script1.out" >&2 || true
  cat "$M7T12_DIR/script1.out" >&2 || true
  exit 1
fi
M7T12_DIR="$M7T12_DIR" node - "$M7T12_DIR/script1.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const all = { themes: [], commands: [], statuses: [] }
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], prompts: [], results: [], commands: [], themes: [], list: [], overlays: [], statuses: [] }
}
function fail(msg) { console.error('test: M7-T12 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) {
    pending.commands.push(line)
    all.commands.push(line)
  }
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_theme ')) {
    pending.themes.push(line)
    all.themes.push(line)
  }
  else if (line.startsWith('info host_status ')) {
    pending.statuses.push(line)
    all.statuses.push(line)
  }
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[ Number(m[ 1 ]) ] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[ n ])
    fail('missing script step ' + n)
  return steps[ n ]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function seqOf(n) {
  const m = step(n).line.match(/ seq=(\d+)/)
  return m ? Number(m[ 1 ]) : -1
}
if (!all.themes.some(l => /^info host_theme theme=dark source=flag$/.test(l)))
  fail('startup default dark flag log missing')
const listLines = step(1).list
const names = listLines.filter(l => / host_command_list index=/.test(l)).map(l => (l.match(/ name="([^"]+)"/) || [])[ 1 ])
for (const name of [ 'light mode', 'dark mode', 'toggle theme' ])
  if (names.indexOf(name) < 0)
    fail('command list missing ' + name)
for (const name of [ 'light mode', 'dark mode', 'toggle theme' ]) {
  const l = names.find(x => x === name)
  const line = listLines.find(x => x.includes(' name="' + name + '"'))
  if (!l || !line || !/ key="" /.test(line) || !/contexts=service,core /.test(line) || !/description="[^"]+"/.test(line))
    fail('command metadata mismatch for ' + name + ': ' + line)
}
one(step(2).overlays, /execute_overlay active=1 kind=execute needle="light" count=1 selection=0 command="light mode" results="light mode"/, 'light filter overlay')
one(step(3).overlays, /execute_overlay active=1 kind=execute needle="light" count=1 selection=0 command="light mode"/, 'select light mode')
one(step(4).commands, /host_command kind=execute command="light mode" source=prompt context=service ok=1 result=ok/, 'light mode command log')
one(step(4).themes, /^info host_theme theme=light source=command$/, 'light mode command theme log')
one(step(4).statuses, /^info host_status text=".*" theme=light$/, 'status theme=light')
none(step(4).reqs, /./, 'light mode no service request')
none(step(4).events, /./, 'light mode no service event')
if (seqOf(4) !== seqOf(3))
  fail('light mode command changed service seq ' + seqOf(3) + ' -> ' + seqOf(4))
one(step(5).themes, /^info host_theme theme=dark source=script$/, 'script theme dark log')
none(step(5).reqs, /./, 'script theme dark no request')
none(step(5).events, /./, 'script theme dark no event')
if (seqOf(5) !== seqOf(4))
  fail('script theme dark changed service seq')
one(step(6).themes, /^info host_theme theme=light source=script$/, 'script theme toggle dark->light log')
none(step(6).reqs, /./, 'script theme toggle no request')
if (seqOf(6) !== seqOf(5))
  fail('script theme toggle changed service seq')
one(step(9).commands, /host_command kind=execute command="dark mode" source=prompt context=service ok=1 result=ok/, 'A-x dark mode command log')
one(step(9).themes, /^info host_theme theme=dark source=command$/, 'A-x dark mode theme log')
one(step(9).results, /host_prompt_result kind=execute action=submit command="dark mode" ok=1 source=prompt context=service result=ok/, 'dark mode submit result')
one(step(12).commands, /host_command kind=execute command="light mode" source=prompt context=service ok=1 result=ok/, 'A-x light mode command log')
one(step(12).themes, /^info host_theme theme=light source=command$/, 'A-x light mode theme log')
one(step(15).commands, /host_command kind=execute command="toggle theme" source=prompt context=service ok=1 result=ok/, 'A-x toggle theme command log')
one(step(15).themes, /^info host_theme theme=dark source=command$/, 'A-x toggle theme theme log')
one(step(16).themes, /^info host_theme theme=light source=script$/, 'script theme toggle dark->light log (end)')
one(all.statuses, /^info host_status text=".*" theme=light$/, 'global light status theme field')
one(all.statuses, /^info host_status text=".*" theme=dark$/, 'global dark status theme field')
console.log('  m7t12 service theme command/script/status assertions PASS')
NODE
for pair in "1 5" "1 9" "1 15" "4 6" "4 12" "4 16" "6 12" "15 1" "16 4"; do
  a=${pair% *}
  b=${pair#* }
  a_file=$(printf '%s/step-%02d.ppm' "$M7T12_STEPS1" "$a")
  b_file=$(printf '%s/step-%02d.ppm' "$M7T12_STEPS1" "$b")
  if ! cmp -s "$a_file" "$b_file"; then
    echo "test: M7-T12 theme PPM step $a != step $b" >&2
    exit 1
  fi
done
for pair in "1 4" "1 6" "1 12" "1 16" "4 5" "4 7" "4 9" "4 15" "6 5" "9 10" "12 9" "12 11" "16 15"; do
  a=${pair% *}
  b=${pair#* }
  a_file=$(printf '%s/step-%02d.ppm' "$M7T12_STEPS1" "$a")
  b_file=$(printf '%s/step-%02d.ppm' "$M7T12_STEPS1" "$b")
  if cmp -s "$a_file" "$b_file"; then
    echo "test: M7-T12 theme PPM step $a unexpectedly equals step $b" >&2
    exit 1
  fi
done
check_ppm_ink "$M7T12_STEPS1/step-01.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS1/step-04.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS1/step-07.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS1/step-09.ppm" 800 400 100
echo "test: PASS M7-T12 service theme commands/script/A-x/status/PPM toggles"

# Service mode dark vs --theme light PPM probes and light state palette tests.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$M7T12_SOCK" --token-file "$M7T12_TOKEN" --role edit \
  --exit-after-ready --ppm "$M7T12_DIR/service-dark.ppm" \
  --width 800 --height 400 >"$M7T12_DIR/service-dark.out" 2>"$M7T12_DIR/service-dark.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 service dark host exited $rc" >&2
  cat "$M7T12_DIR/service-dark.out" "$M7T12_DIR/service-dark.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=flag$' "$M7T12_DIR/service-dark.out" || {
  echo "test: M7-T12 service dark default flag theme missing (per-session toggle leaked?)" >&2
  cat "$M7T12_DIR/service-dark.out" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --socket "$M7T12_SOCK" --token-file "$M7T12_TOKEN" --role edit \
  --theme light --exit-after-ready --ppm "$M7T12_DIR/service-light-base.ppm" \
  --width 800 --height 400 >"$M7T12_DIR/service-light-base.out" 2>"$M7T12_DIR/service-light-base.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 service light host exited $rc" >&2
  cat "$M7T12_DIR/service-light-base.out" "$M7T12_DIR/service-light-base.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=light source=flag$' "$M7T12_DIR/service-light-base.out" || {
  echo "test: M7-T12 service light flag theme missing" >&2
  cat "$M7T12_DIR/service-light-base.out" >&2 || true
  exit 1
}
if cmp -s "$M7T12_DIR/service-dark.ppm" "$M7T12_DIR/service-light-base.ppm"; then
  echo "test: M7-T12 service light base PPM identical to dark" >&2
  exit 1
fi
cat >"$M7T12_DIR/script2.txt" <<'EOF'
open-dir .
focus view-0
key C-x C-f
key Escape
key A-x
key Escape
open-file parser.go 1 1
focus ses_main
code-row select 0
pane split vertical parser.go
key C-=
key C--
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 35 "$BIN" --socket "$M7T12_SOCK" --token-file "$M7T12_TOKEN" --role edit \
  --theme light --exit-after-ready --script "$M7T12_DIR/script2.txt" \
  --ppm-step-dir "$M7T12_STEPS2" --ppm "$M7T12_DIR/script2.ppm" \
  --width 800 --height 400 >"$M7T12_DIR/script2.out" 2>"$M7T12_DIR/script2.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T12 light states host exited $rc" >&2
  cat "$M7T12_DIR/script2.out" "$M7T12_DIR/script2.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T12_DIR/script2.err" || {
  echo "test: M7-T12 light states missing ready stage" >&2
  cat "$M7T12_DIR/script2.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T12_DIR/script2.out"; then
  echo "test: M7-T12 light states rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7T12_DIR/script2.out" >&2 || true
  cat "$M7T12_DIR/script2.out" >&2 || true
  exit 1
fi
grep -q '^info host_theme theme=light source=flag$' "$M7T12_DIR/script2.out" || {
  echo "test: M7-T12 light states flag theme missing" >&2
  cat "$M7T12_DIR/script2.out" >&2 || true
  exit 1
}
grep -q '^info host_zoom size_px=17 offset=in' "$M7T12_DIR/script2.out" || {
  echo "test: M7-T12 light zoom in log missing" >&2
  grep '^info host_zoom ' "$M7T12_DIR/script2.out" >&2 || true
  exit 1
}
grep -q '^info host_zoom size_px=16 offset=out' "$M7T12_DIR/script2.out" || {
  echo "test: M7-T12 light zoom out log missing" >&2
  grep '^info host_zoom ' "$M7T12_DIR/script2.out" >&2 || true
  exit 1
}
grep -q '^info host_status text=".*" theme=light$' "$M7T12_DIR/script2.out" || {
  echo "test: M7-T12 light states status theme missing" >&2
  exit 1
}
# Code diff rows should be visible at step 8 (focused Code main).
# Step 8 focus ses_main; step 9 code-row select 0; step 10 split; step 11 zoom in; step 12 zoom out.
if ! cmp -s "$M7T12_STEPS2/step-10.ppm" "$M7T12_STEPS2/step-12.ppm"; then
  echo "test: M7-T12 light zoom in/out did not restore split PPM" >&2
  exit 1
fi
if cmp -s "$M7T12_STEPS2/step-10.ppm" "$M7T12_STEPS2/step-11.ppm"; then
  echo "test: M7-T12 light zoom in did not change split PPM" >&2
  exit 1
fi
# Step 10 split PPM must not equal single-pane step 8 PPM.
if cmp -s "$M7T12_STEPS2/step-08.ppm" "$M7T12_STEPS2/step-10.ppm"; then
  echo "test: M7-T12 light split PPM unchanged" >&2
  exit 1
fi

# Pixel/color probes for dark/light core+service and light UI fills/ink.
M7T12_DIR="$M7T12_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M7T12_DIR
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad ppm magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.data[i], im.data[i + 1], im.data[i + 2] ]
}
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function fail(msg) { console.error('test: M7-T12 ' + msg); process.exit(1) }
function assertPx(im, x, y, want, label) {
  const got = px(im, x, y)
  if (!eq(got, want)) fail(label + ' pixel (' + x + ',' + y + ') want ' + want + ' got ' + got)
}
const darkBg = [ 0, 43, 54 ], darkBar = [ 21, 65, 75 ]
const oldDarkBg = [ 30, 30, 30 ], oldDarkBar = [ 40, 40, 40 ]
const lightBg = [ 253, 246, 227 ], lightFill = [ 238, 232, 213 ]
const lightText = [ 88, 110, 117 ], lightDim = [ 101, 123, 131 ]
const promptBg = [ 232, 234, 216 ], blue = [ 38, 139, 210 ],
  orange = [ 220, 50, 47 ], border = [ 101, 123, 131 ]
const selectBg = [ 203, 225, 223 ], diffAdd = [ 206, 219, 203 ], diffDel = [ 243, 187, 173 ]
const darkPrompt = [ 8, 64, 72 ], oldDarkPrompt = [ 50, 38, 34 ]

// Focused current-pane top nb0 bar probes: geometry comes from the renderer's
// viewport/service_pane logs so the bar is checked across the exact pane top
// edge in single-pane (core + service) and split layouts.
function fileLines(name) {
  return fs.readFileSync(path.join(dir, name), 'utf8').split('\n')
}
function parseViewport(name, label) {
  let vp = null
  for (const line of fileLines(name)) {
    const m = line.match(/^info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
    if (m)
      vp = { scale: Number(m[1]), cell: Number(m[2]), line_h: Number(m[3]),
             content_top: Number(m[4]), status_top: Number(m[5]) }
  }
  if (!vp) fail('missing viewport log for ' + label)
  return vp
}
function paneRect(vp, p) {
  const margin = 8 * vp.scale
  return {
    x0: margin + Math.round(p.x * vp.cell),
    x1: margin + Math.round((p.x + p.cols) * vp.cell),
    y0: vp.content_top + p.y * vp.line_h,
    y1: vp.content_top + (p.y + p.rows) * vp.line_h
  }
}
function parsePaneLine(line, label) {
  const m = line.match(/ pane=(\S+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) .* active=(\d+)$/)
  if (!m) fail('bad service_pane log for ' + label + ': ' + line)
  return { id: m[1], x: Number(m[2]), y: Number(m[3]), cols: Number(m[4]),
           rows: Number(m[5]), active: m[6] === '1' }
}
function lastActivePane(name, label) {
  const ps = fileLines(name)
    .filter(l => l.startsWith('info service_pane '))
    .map(l => parsePaneLine(l, label))
    .filter(p => p.active)
  if (!ps.length) fail('missing active service_pane log for ' + label)
  return ps[ps.length - 1]
}
function paneSnapshotsByStep(name) {
  const out = {}
  let pending = []
  for (const line of fileLines(name)) {
    if (line.startsWith('info service_pane '))
      pending.push(parsePaneLine(line, name))
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+) /)
      if (m) {
        if (pending.length) out[ Number(m[1]) ] = pending
        pending = []
      }
    }
  }
  return out
}
function focusTopHeight(vp) {
  return Math.max(1, Math.round(16 * 0.2 * vp.scale))
}
function assertFocusedTopBand(im, rect, vp, label) {
  const th = focusTopHeight(vp)
  for (let y = rect.y0; y < rect.y0 + th; y++)
    for (let x = rect.x0; x < rect.x1; x++) {
      const got = px(im, x, y)
      if (!eq(got, blue))
        fail(label + ' focused top bar missing at ' + x + ',' + y + ' want ' + blue + ' got ' + got)
    }
}
function countTopBand(im, rect, vp, color) {
  return count(im, color, rect.x0, rect.y0, rect.x1, rect.y0 + focusTopHeight(vp))
}
function assertCoreTopBar(im, vp, label) {
  const margin = 8 * vp.scale
  assertFocusedTopBand(im, { x0: margin, x1: im.w - margin, y0: vp.content_top },
                       vp, label)
}
function assertServiceTopBar(im, logName, label) {
  const vp = parseViewport(logName, label)
  const p = lastActivePane(logName, label)
  assertFocusedTopBand(im, paneRect(vp, p), vp, label)
}

const dc = readPPM(path.join(dir, 'dark-core.ppm'))
assertPx(dc, 795, 100, darkBg, 'dark core background')
assertPx(dc, 5, 5, darkBar, 'dark core top status bar')
assertPx(dc, 5, 100, darkBg, 'dark core content below top bar')
// The top status bar and per-pane modeline row draw plain/emphasis text
// using the active foreground; scan buffer content below both chrome rows
// for light-background leftovers so chrome ink is not misread.
// todo 167/169 draws the focused 0-based column indicator over the top-right
// content cell with emphasis foreground; require flush-left C0 and exclude
// that intentional overlay box from the background leftover scan.
const darkInd = fs.readFileSync(path.join(dir, 'dark-core.out'), 'utf8')
  .match(/^info host_column_indicator .* focused=1 visible=1 col=0 text="C0" .* x=(\d+) y=(\d+) w=(\d+) h=(\d+)/m)
if (!darkInd) fail('dark core column indicator missing 0-based C0')
const ix = Number(darkInd[1]), iy = Number(darkInd[2])
let darkLight = count(dc, lightBg, 0, 40, dc.w, dc.h)
darkLight -= count(dc, lightBg, ix, iy, ix + Number(darkInd[3]),
                   iy + Number(darkInd[4]))
if (darkLight !== 0)
  fail('dark core contains light background pixels')
if (count(dc, darkBar, 40, 40, dc.w, dc.h) > dc.w * 2)
  fail('dark core paints status bar outside top row')

const lc = readPPM(path.join(dir, 'light-core.ppm'))
assertPx(lc, 795, 100, lightBg, 'light core background')
assertPx(lc, 5, 5, lightFill, 'light core top status bar')
assertPx(lc, 5, 100, lightBg, 'light core content below top bar')
if (count(lc, oldDarkBg, 0, 0, lc.w, lc.h) !== 0)
  fail('light core contains dark (30,30,30) background leftovers')
if (count(lc, oldDarkBar, 0, 0, lc.w, lc.h) !== 0 ||
    count(lc, darkBar, 0, 0, lc.w, lc.h) !== 0)
  fail('light core contains dark bar leftovers')
if (count(lc, lightFill, 40, 40, lc.w, lc.h) > lc.w * 2)
  fail('light core paints status bar outside top row')
if (count(lc, lightText, 9, 20, lc.w - 9, lc.h - 10) < 40)
  fail('light core missing dark readable buffer text ink (base01)')
if (count(lc, lightDim, 0, 0, lc.w, 20) < 20)
  fail('light core missing dim status ink (base00)')
if (count(lc, orange, 0, 0, lc.w, lc.h) < 2)
  fail('light core missing orange cursor/active-line accent')
if (count(dc, orange, 0, 0, dc.w, dc.h) < 2)
  fail('dark core missing orange cursor/active-line accent')

const sd = readPPM(path.join(dir, 'service-dark.ppm'))
assertPx(sd, 795, 250, darkBg, 'service dark background')
assertPx(sd, 5, 5, darkBar, 'service dark top status bar')
assertPx(sd, 5, 100, darkBg, 'service dark content below top bar')
const sl = readPPM(path.join(dir, 'service-light-base.ppm'))
assertPx(sl, 795, 250, lightBg, 'service light background')
assertPx(sl, 5, 5, lightFill, 'service light top status bar')
assertPx(sl, 5, 100, lightBg, 'service light content below top bar')
if (count(sl, lightText, 0, 0, sl.w, sl.h) < 40)
  fail('service light missing base01 text ink')
if (count(sl, oldDarkBg, 0, 0, sl.w, sl.h) !== 0 ||
    count(sl, oldDarkBar, 0, 0, sl.w, sl.h) !== 0 ||
    count(sl, darkBar, 0, 0, sl.w, sl.h) !== 0)
  fail('service light contains dark leftovers')
assertCoreTopBar(dc, parseViewport('dark-core.out', 'dark core'), 'dark core')
assertCoreTopBar(lc, parseViewport('light-core.out', 'light core'), 'light core')
assertServiceTopBar(sd, 'service-dark.out', 'service dark')
assertServiceTopBar(sl, 'service-light-base.out', 'service light')

function step(n) { return readPPM(path.join(dir, 'steps2', 'step-' + String(n).padStart(2, '0') + '.ppm')) }
const dirShot = step(2)
if (count(dirShot, lightBg, 0, 0, dirShot.w, dirShot.h) < 20000)
  fail('light Dir shot lacks light background fill')
if (count(dirShot, selectBg, 0, 0, dirShot.w, dirShot.h) < 1000)
  fail('light Dir selected row fill missing')
if (count(dirShot, lightText, 0, 20, dirShot.w, dirShot.h) < 40)
  fail('light Dir focused text ink missing')
if (count(dirShot, oldDarkBg, 0, 0, dirShot.w, dirShot.h) !== 0 ||
    count(dirShot, oldDarkBar, 0, 0, dirShot.w, dirShot.h) !== 0 ||
    count(dirShot, darkBar, 0, 0, dirShot.w, dirShot.h) !== 0)
  fail('light Dir shot has dark leftovers')
if (count(dirShot, [ 56, 70, 86 ], 0, 0, dirShot.w, dirShot.h) !== 0 ||
    count(dirShot, [ 8, 62, 85 ], 0, 0, dirShot.w, dirShot.h) !== 0)
  fail('light Dir shot has dark selected-row color')

const promptShot = step(3)
assertPx(promptShot, 5, 5, promptBg, 'light prompt status background')
if (count(promptShot, promptBg, 0, 0, promptShot.w, 20) < 5000)
  fail('light host prompt background fill missing')
if (count(promptShot, blue, 0, 17, promptShot.w, 20) < 200)
  fail('light host prompt blue border missing')
if (count(promptShot, oldDarkPrompt, 0, 0, promptShot.w, promptShot.h) !== 0)
  fail('light prompt shot has dark overlay leftovers')

const overlayShot = step(5)
if (count(overlayShot, lightFill, 10, 21, 790, overlayShot.h) < 50000)
  fail('light execute overlay fill missing')
if (count(overlayShot, promptBg, 0, 0, overlayShot.w, overlayShot.h) !== 0)
  fail('light execute overlay has prompt-field background leftovers')
const typedOverlayShot = readPPM(path.join(dir, 'steps1', 'step-02.ppm'))
const typedOverlayLog = fileLines('script1.out')
  .find(l => l.startsWith('info execute_overlay ') && l.includes('needle="light" '))
if (!typedOverlayLog) fail('dark typed execute overlay log missing')
const typedOverlayGeom = typedOverlayLog.match(/ x=(\d+) y=(\d+) w=(\d+) h=(\d+)/)
if (!typedOverlayGeom) fail('dark typed execute overlay geometry missing')
const darkVp = parseViewport('script1.out', 'dark typed overlay')
const tox = Number(typedOverlayGeom[1]), toy = Number(typedOverlayGeom[2])
const tow = Number(typedOverlayGeom[3])
const darkText = [ 147, 161, 161 ]
if (count(typedOverlayShot, blue, tox + 2 * darkVp.scale,
          toy + 2 * darkVp.scale, tox + tow - 2 * darkVp.scale,
          toy + darkVp.line_h) < 10)
  fail('dark execute overlay inline matched text accent missing')
if (count(typedOverlayShot, darkText, tox + 2 * darkVp.scale,
          toy + 2 * darkVp.scale, tox + tow - 2 * darkVp.scale,
          toy + darkVp.line_h) < 10)
  fail('dark execute overlay normal command text missing')
if (count(overlayShot, blue, 0, 0, overlayShot.w, overlayShot.h) < 300)
  fail('light execute overlay blue border missing')
if (count(overlayShot, selectBg, 10, 21, 790, overlayShot.h) < 1000)
  fail('light execute overlay selected row fill missing')
if (count(overlayShot, oldDarkPrompt, 0, 0, overlayShot.w, overlayShot.h) !== 0)
  fail('light execute overlay has dark panel leftovers')

const codeShot = step(8)
if (count(codeShot, lightBg, 0, 0, codeShot.w, codeShot.h) < 20000)
  fail('light Code shot lacks light background')
if (count(codeShot, diffAdd, 0, 20, codeShot.w, codeShot.h) < 100)
  fail('light Code diff-add fill missing')
if (count(codeShot, diffDel, 0, 20, codeShot.w, codeShot.h) < 100)
  fail('light Code diff-del fill missing')
if (count(codeShot, lightText, 0, 20, codeShot.w, codeShot.h) < 40)
  fail('light Code text ink missing')

const selectedCodeShot = step(9)
// Code transcript row selection no longer paints a per-row background
// highlight (selection still drives action chips/metadata/keys); the Code
// shot must remain on the light palette with readable text.
if (count(selectedCodeShot, lightBg, 0, 0, selectedCodeShot.w, selectedCodeShot.h) < 20000)
  fail('light Code selected shot lacks light background')
if (count(selectedCodeShot, lightText, 0, 20, selectedCodeShot.w, selectedCodeShot.h) < 40)
  fail('light Code selected shot text ink missing')

const splitShot = step(10)
if (count(splitShot, border, 0, 20, splitShot.w, splitShot.h) < 100)
  fail('light split pane divider/border fill missing')
if (count(splitShot, blue, 0, 20, splitShot.w, splitShot.h) < 100)
  fail('light split focused pane border missing')
const splitVp = parseViewport('script2.out', 'light split')
const splitPanes = paneSnapshotsByStep('script2.out')[ 10 ] || []
if (splitPanes.length !== 2)
  fail('light split step10 expected two panes: ' + JSON.stringify(splitPanes))
const splitActive = splitPanes.find(p => p.active)
const splitInactive = splitPanes.find(p => !p.active)
if (!splitActive || !splitInactive)
  fail('light split step10 missing active/inactive pane')
assertFocusedTopBand(splitShot, paneRect(splitVp, splitActive), splitVp,
                     'light split active pane')
if (countTopBand(splitShot, paneRect(splitVp, splitInactive), splitVp, blue) !== 0)
  fail('light split unfocused pane has focused top bar blue pixels')
if (count(splitShot, lightBg, 0, 20, splitShot.w, splitShot.h) < 15000)
  fail('light split shot lacks light background')
if (count(splitShot, lightText, 0, 20, splitShot.w, splitShot.h) < 40)
  fail('light split shot text ink missing')
if (count(splitShot, oldDarkBg, 0, 0, splitShot.w, splitShot.h) !== 0 ||
    count(splitShot, oldDarkBar, 0, 0, splitShot.w, splitShot.h) !== 0 ||
    count(splitShot, darkBar, 0, 0, splitShot.w, splitShot.h) !== 0)
  fail('light split shot has dark leftovers')
console.log('  m7t12 palette PPM probes PASS')
NODE
check_ppm_ink "$M7T12_STEPS2/step-02.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS2/step-03.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS2/step-05.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS2/step-08.ppm" 800 400 100
check_ppm_ink "$M7T12_STEPS2/step-10.ppm" 800 400 100
echo "test: PASS M7-T12 light Dir/Code diff/selection/prompt/overlay/panes/split/zoom/PPM probes"

# Canonical v0 contracts are unaffected by --theme light (same state/frame/trace).
# Generate the default-theme open-edit-save baseline here so this script is
# standalone and has no dependency on another script's TMP files.
LIGHT_BASE_WORK="$M7T12_DIR/scn-base-work"
LIGHT_SCN_WORK="$M7T12_DIR/scn-work"
mkdir -p "$LIGHT_BASE_WORK" "$LIGHT_SCN_WORK"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --scenario "$OPEN_SCN" --work "$LIGHT_BASE_WORK" \
  --state "$M7T12_DIR/scn-base.state" --frame "$M7T12_DIR/scn-base.frame" \
  --trace "$M7T12_DIR/scn-base.trace" --ppm "$M7T12_DIR/scn-base.ppm" \
  --width 800 --height 320 >"$M7T12_DIR/scn-base.out" 2>"$M7T12_DIR/scn-base.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 baseline scenario host exited $rc" >&2
  cat "$M7T12_DIR/scn-base.out" "$M7T12_DIR/scn-base.err" >&2 || true
  exit 1
}
grep -q '^PASS open-edit-save ' "$M7T12_DIR/scn-base.out" || {
  echo "test: M7-T12 baseline scenario did not PASS" >&2
  cat "$M7T12_DIR/scn-base.out" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --theme light --scenario "$OPEN_SCN" --work "$LIGHT_SCN_WORK" \
  --state "$M7T12_DIR/scn.state" --frame "$M7T12_DIR/scn.frame" \
  --trace "$M7T12_DIR/scn.trace" --ppm "$M7T12_DIR/scn.ppm" \
  --width 800 --height 320 >"$M7T12_DIR/scn.out" 2>"$M7T12_DIR/scn.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 light scenario host exited $rc" >&2
  cat "$M7T12_DIR/scn.out" "$M7T12_DIR/scn.err" >&2 || true
  exit 1
}
grep -q '^PASS open-edit-save ' "$M7T12_DIR/scn.out" || {
  echo "test: M7-T12 light scenario did not PASS" >&2
  cat "$M7T12_DIR/scn.out" >&2 || true
  exit 1
}
if ! cmp -s "$M7T12_DIR/scn-base.state" "$M7T12_DIR/scn.state" ||
   ! cmp -s "$M7T12_DIR/scn-base.frame" "$M7T12_DIR/scn.frame" ||
   ! cmp -s "$M7T12_DIR/scn-base.trace" "$M7T12_DIR/scn.trace"; then
  echo "test: M7-T12 light scenario changed canonical v0 contracts" >&2
  exit 1
fi
node "$ROOT/contracts/trich-contract.mjs" check \
  "$M7T12_DIR/scn.state" "$M7T12_DIR/scn.frame" "$M7T12_DIR/scn.trace" >/dev/null
node - "$M7T12_DIR/scn.ppm" <<'NODE'
const fs = require('fs')
const buf = fs.readFileSync(process.argv[2])
let pos = 0
function tok() { while (buf[pos] <= 32) pos++; const s = pos; while (buf[pos] > 32) pos++; return buf.toString('ascii', s, pos) }
tok(); const w = Number(tok()), h = Number(tok()); tok()
pos += (buf[pos] === 13 ? 2 : 1)
const i = (100 * w + 795) * 3
const got = [ buf[pos + i], buf[pos + i + 1], buf[pos + i + 2] ]
if (got[0] !== 253 || got[1] !== 246 || got[2] !== 227)
  process.exit(1)
NODE
echo "test: PASS M7-T12 light scenario canonical v0 contracts unchanged + light PPM"

# Token must not appear in logs/output/workspace/contracts.
if grep -Fq "$M7T12_TOKEN_VALUE" "$M7T12_DIR"/*.out "$M7T12_DIR"/*.err \
   "$M7T12_DIR"/svc.* "$M7T12_WORK"/*.txt "$M7T12_WORK"/parser.go \
   "$M7T12_WORK"/sub/util.go "$M7T12_DIR"/scn.state \
   "$M7T12_DIR"/scn.frame "$M7T12_DIR"/scn.trace 2>/dev/null; then
  echo "test: M7-T12 capability token leaked into output/log/workspace/contracts" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T12 context died after host detach" >&2
  exit 1
}
cat >"$M7T12_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T12_SOCK" --token-file "$M7T12_TOKEN" --role command \
  --session ses_m7t12_quit <"$M7T12_DIR/quit.jsonl" \
  >"$M7T12_DIR/quit.out" 2>"$M7T12_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12 service quit exit want 0 got $rc" >&2
  cat "$M7T12_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T12_SOCK" ] && [ ! -e "$M7T12_TOKEN" ] || {
  echo "test: M7-T12 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T12 host light/dark theme palette/flag/commands/script/PPM/contracts/token under Weston"

# M7-T12b theme persistence: profile opt core.theme.mode applies when --theme
# is absent, explicit --theme still wins, and host exit bridge records theme.
cat >"$M7T12_DIR/theme-profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"Main","options":{"core.theme.mode":"light"}}
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --profile-config "$M7T12_DIR/theme-profile.json" --exit-after-ready \
  --width 800 --height 200 --ppm "$M7T12_DIR/profile-light.ppm" \
  >"$M7T12_DIR/profile-light.out" 2>"$M7T12_DIR/profile-light.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12b profile light host exited $rc" >&2
  cat "$M7T12_DIR/profile-light.out" "$M7T12_DIR/profile-light.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=light source=profile$' "$M7T12_DIR/profile-light.out" || {
  echo "test: M7-T12b profile theme not applied" >&2
  grep 'host_theme' "$M7T12_DIR/profile-light.out" >&2 || true
  exit 1
}
cmp -s "$M7T12_DIR/profile-light.ppm" "$M7T12_DIR/light-core.ppm" || {
  echo "test: M7-T12b profile light PPM differs from --theme light" >&2
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --profile-config "$M7T12_DIR/theme-profile.json" --theme dark --exit-after-ready \
  --width 800 --height 200 --ppm "$M7T12_DIR/profile-dark-override.ppm" \
  >"$M7T12_DIR/profile-dark-override.out" 2>"$M7T12_DIR/profile-dark-override.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12b explicit override host exited $rc" >&2
  cat "$M7T12_DIR/profile-dark-override.out" "$M7T12_DIR/profile-dark-override.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=flag$' "$M7T12_DIR/profile-dark-override.out" || {
  echo "test: M7-T12b explicit flag did not override profile theme" >&2
  grep 'host_theme' "$M7T12_DIR/profile-dark-override.out" >&2 || true
  exit 1
}
cmp -s "$M7T12_DIR/profile-dark-override.ppm" "$M7T12_DIR/dark-core.ppm" || {
  echo "test: M7-T12b explicit dark PPM differs from default dark" >&2
  exit 1
}
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  "$BIN" --send-key A-x --send-key l --send-key i --send-key g --send-key h \
  --send-key t --send-key Space --send-key m --send-key o --send-key d \
  --send-key e --send-key Enter \
  --window-state-file "$M7T12_DIR/theme-bridge.json" \
  --width 800 --height 200 >"$M7T12_DIR/theme-bridge.out" 2>"$M7T12_DIR/theme-bridge.err" &
HLIVE_PID=$!
i=0
while ! grep -q '^stage ready ' "$M7T12_DIR/theme-bridge.err" 2>/dev/null; do
  if [ "$i" -ge 100 ]; then
    kill -KILL "$HLIVE_PID" 2>/dev/null || true
    wait "$HLIVE_PID" 2>/dev/null || true
    HLIVE_PID=""
    echo "test: M7-T12b bridge host did not become ready" >&2
    cat "$M7T12_DIR/theme-bridge.out" "$M7T12_DIR/theme-bridge.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
kill -TERM "$HLIVE_PID" 2>/dev/null || {
  echo "test: M7-T12b could not SIGTERM bridge host" >&2
  exit 1
}
set +e
wait "$HLIVE_PID"
rc=$?
set -e
HLIVE_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T12b bridge host exited $rc" >&2
  cat "$M7T12_DIR/theme-bridge.out" "$M7T12_DIR/theme-bridge.err" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=light source=command$' "$M7T12_DIR/theme-bridge.out" || {
  echo "test: M7-T12b bridge theme switch log missing" >&2
  cat "$M7T12_DIR/theme-bridge.out" >&2 || true
  exit 1
}
node - "$M7T12_DIR/theme-bridge.json" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.schema !== 'trich-window-state/v1' || j.theme !== 'light')
  process.exit(1)
NODE
echo "test: PASS M7-T12b theme profile/flag/bridge persistence"

