#!/bin/sh
# Headless host test for native shell command in buffer / compile:
# A-x command table + keys, command/compile prompts + history, output view
# rendering/scroll/title/status/exit, rerun/read-only/bury, and token non-leak.
set -eu

# Test-only host fast script steps (see tests/lib.sh).
export TRICH_HOST_TEST_FAST_STEPS="${TRICH_HOST_TEST_FAST_STEPS:-1}"

cd "$(dirname "$0")"
SCRIPT_DIR=$(pwd)
ROOT=$(cd .. && pwd)
BIN="$SCRIPT_DIR/tests/host-shim.sh"
GO_WRAPPER="$SCRIPT_DIR/tests/go-shim.sh"
AGENT_CLI="$SCRIPT_DIR/tests/agent-shim.mjs"

if [ ! -x "$BIN" ]; then
  make
fi

TMP="${TMPDIR:-/tmp}/trich-wayland-shell.$$"
RUNTIME="$TMP/runtime"
WORK="$TMP/work"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
STEPS="$TMP/steps"
WESTON_PID=""
SVC_PID=""

cleanup() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 150 ]; do
      sleep 0.02
      i=$((i + 1))
    done
    if kill -0 "$WESTON_PID" 2>/dev/null; then
      kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    fi
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  if [ "${KEEP_TMP:-0}" = 1 ]; then
    echo "test: kept $TMP" >&2
  else
    rm -rf "$TMP"
  fi
}
trap cleanup EXIT INT TERM

mkdir -p "$RUNTIME" "$WORK/sub" "$STEPS"
chmod 700 "$RUNTIME"
printf 'alpha\n' >"$WORK/sub/a.txt"
printf 'one\n' >"$WORK/run.txt"

if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-shell \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-shell \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
fi
WESTON_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-shell" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$WESTON_PID" 2>/dev/null; then
    echo "test: shell weston exited before creating socket" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
if [ ! -S "$RUNTIME/wayland-shell" ]; then
  echo "test: shell weston socket did not appear" >&2
  cat "$TMP/weston.log" >&2 || true
  exit 1
fi

"$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME" \
  --work "$WORK" --context-id ctx-host-shell --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$TMP/svc.out" 2>"$TMP/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: shell service exited early" >&2
    cat "$TMP/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || {
  echo "test: shell context socket did not appear" >&2
  cat "$TMP/svc.err" >&2 || true
  exit 1
}
TOKEN_VALUE=$(cat "$TOKEN")

cat >"$TMP/script.txt" <<'EOF'
command list
command open shell
command cancel
command open compile
command cancel
open-file sub/a.txt 1 1
command run shell command in buffer
text pwd; seq 1 60; printf 'err\n' >&2; exit 3
key Enter
shell-wait 5000
key Space
key Backspace
key g
shell-wait 5000
command run shell command in buffer
key Up
key Down
key Escape
command run compile
text printf compile-ok; exit 0
key Enter
shell-wait 5000
text Z
key q
key q
command run shell command in buffer
text sleep 5
key Enter
command run shell interrupt
shell-wait 5000
command run shell command in buffer
text printf repeat-shell-ok
key Enter
shell-wait 5000
command run shell command in buffer
text printf repeat-shell-ok
key Enter
shell-wait 5000
command run compile
text printf repeat-compile-ok
key Enter
shell-wait 5000
command run compile
text printf repeat-compile-ok
key Enter
shell-wait 5000
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-shell \
  timeout 45 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
  --role edit --exit-after-ready --script "$TMP/script.txt" \
  --ppm-step-dir "$STEPS" --ppm "$TMP/shell.ppm" \
  --width 800 --height 400 >"$TMP/run.out" 2>"$TMP/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: shell host exited $rc" >&2
  cat "$TMP/run.out" "$TMP/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TMP/run.err" || {
  echo "test: shell host missing ready stage" >&2
  cat "$TMP/run.err" >&2 || true
  exit 1
}

TMP="$TMP" node - "$TMP/run.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { prompts: [], results: [], commands: [], lists: [], outputs: [],
           footers: [], panes: [], reqs: [], overlays: [], statuses: [],
           keyEmpty: [], shrugs: [], responses: [], events: [] }
}
function fail(m) { console.error('test: shell ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.lists.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.keyEmpty.push(line)
  else if (line.startsWith('info host_shrug ')) pending.shrugs.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info service_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const kind = line.match(/ active_kind=([^ ]*)/)
    const title = line.match(/ active_title="([^"]*)"/)
    const ok = line.match(/ response_ok=(\d+)/)
    const code = line.match(/ response_code=([^ ]*)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line, kind: kind ? kind[1] : '',
                 title: title ? title[1] : '',
                 response_ok: ok ? Number(ok[1]) : -1,
                 response_code: code ? code[1] : '' }
    pending = blank()
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function seqOf(st) {
  const m = st.line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
function focusOf(st) {
  const m = st.line.match(/ focus=(\S*)/)
  return m ? m[1] : ''
}

// 1: command table includes native shell/compile + output commands/keys.
const listLines = step(1).lists
one(listLines, / host_command_list .* name="shell command in buffer" key="" contexts=service .*modes=global$/, 'shell command list entry')
one(listLines, / host_command_list .* name="compile" key="" contexts=service .*modes=global$/, 'compile list entry')
one(listLines, / host_command_list .* name="rerun command" key="g" contexts=service .*modes=output$/, 'rerun command list entry')
one(listLines, / host_command_list .* name="shell interrupt" key="" contexts=service .*modes=output$/, 'shell interrupt list entry')
one(listLines, / host_command_list .* name="output scroll down" key="Space" contexts=service .*modes=output$/, 'output scroll down list entry')
one(listLines, / host_command_list .* name="output scroll up" key="Backspace" contexts=service .*modes=output$/, 'output scroll up list entry')
// 2: A-x filter includes shell command; 4 includes compile.
one(step(2).overlays, /execute_overlay .*needle="shell" count=1 .*command="shell command in buffer"/, 'shell overlay filter')
one(step(4).overlays, /execute_overlay .*needle="compile" count=1 .*command="compile"/, 'compile overlay filter')

// 7-9: shell prompt opens, accepts text, runs in selected file dir, exits 3.
one(step(7).prompts, /^info host_prompt active=1 kind=shell .*event=open$/, 'shell prompt open')
one(step(8).prompts, /kind=shell .*event=edit/, 'shell prompt edit')
one(step(9).prompts, /kind=shell .*event=submit/, 'shell prompt submit')
one(step(9).reqs, /op=shell-run .*"surface":"shell".*"command":"pwd; seq 1 60/, 'shell-run request')
one([ step(9).line ], /active_kind=output active_title="Shell: pwd; seq 1 60/, 'shell output active')
if (step(9).kind !== 'output') fail('shell view kind ' + step(9).kind)
one(step(9).outputs, / service_output .*command="pwd; seq 1 60/, 'shell command metadata')
// 10: shell-wait completes the command and leaves output focused.
one([ ...step(9).outputs, ...step(10).outputs ], / service_output .*kind=output surface=shell .*cwd=[^ ]*sub status=exited exit=3 running=0 .*truncated=0 bytes=\d+ limit=65536 timeout_ms=30000 restored=0 lines=6[0-9] /, 'shell output metadata')
one([ step(10).line ], /active_kind=output active_title="Shell: pwd; seq 1 60/, 'shell output stays active')
// 11-12: scroll down/up keys update the service pane first_line.
one(step(11).reqs, /op=view-scroll .*"dy":/, 'Space scroll request')
one(step(11).panes, / service_pane .*first_line=[1-9]/, 'Space scroll first_line')
one(step(12).reqs, /op=view-scroll .*"dy":-/, 'Backspace scroll request')
// 13-14: g reruns command in same output view.
one(step(13).reqs, /op=shell-run .*"action":"rerun".*"view":"view-/, 'g rerun request')
one([ ...step(13).outputs, ...step(14).outputs ], / service_output .*status=exited exit=3 running=0 /, 'g rerun completed')

// 15-18: prompt history Up recalls previous shell command, Down restores draft.
one(step(15).prompts, /kind=shell .*event=open/, 'second shell prompt open')
one(step(16).prompts, /kind=shell .*text="pwd; seq 1 60/, 'Up history recall')
one(step(16).prompts, /kind=shell .*event=history/, 'Up history event')
one(step(17).prompts, /kind=shell .*text="" .*event=history/, 'Down history restore draft')
one(step(18).prompts, /kind=shell .*event=cancel/, 'history prompt cancel')

// 19-22: compile prompt + output view title/status/exit 0.
one(step(19).prompts, /kind=compile .*event=open/, 'compile prompt open')
one(step(20).prompts, /kind=compile .*event=edit/, 'compile prompt edit')
one(step(21).reqs, /op=shell-run .*"surface":"compile".*"command":"printf compile-ok/, 'compile-run request')
one([ step(21).line ], /active_kind=output active_title="Compile: printf compile-ok/, 'compile output focus')
one(step(21).outputs, / service_output .*surface=compile .*command="printf compile-ok/, 'compile command metadata')
one([ ...step(21).outputs, ...step(22).outputs ], / service_output .*surface=compile .*cwd=[^ ]*\/sub status=exited exit=0 running=0 .*limit=65536 timeout_ms=30000 restored=0 lines=3 /, 'compile output metadata')
one([ step(22).line ], /active_kind=output active_title="Compile: printf compile-ok/, 'compile output stays active')
// Prompt result logs for shell and compile.
one(step(9).results, /^info host_prompt_result kind=shell action=submit command="/, 'shell prompt result')
one(step(21).results, /^info host_prompt_result kind=compile action=submit command="printf compile-ok/, 'compile prompt result')

// 23: typing into read-only output view is rejected locally by the host:
// bounded host_key_empty (source=text) + shrug status, no service request/seq
// bump, output view stays active, and no buffer/file/output text changes.
one([ step(23).line ], /response_ok=1 response_code= active_kind=output active_title="Compile: printf compile-ok; exit 0"/, 'read-only output type rejected locally')
if (seqOf(step(23)) !== seqOf(step(22)))
  fail('read-only output type changed service seq: ' + seqOf(step(22)) + ' -> ' + seqOf(step(23)))
if (focusOf(step(23)) !== focusOf(step(22)))
  fail('read-only output type changed focus: ' + focusOf(step(22)) + ' -> ' + focusOf(step(23)))
one(step(23).keyEmpty, /^info host_key_empty seq="Z" source=text context=service surface=output mode=output reason=no_command$/, 'read-only output text key_empty')
one(step(23).shrugs, /^info host_shrug source=text seq="Z" context=service surface=output mode=output status=/, 'read-only output text shrug')
none(step(23).reqs, /./, 'read-only output type no window_request')
none(step(23).responses, /./, 'read-only output type no service_response')
none(step(23).events, /./, 'read-only output type no service_event')
none(step(23).outputs, /./, 'read-only output type no service_output change')
const SHRUG = '¯\\\\_(ツ)_/¯'
if (!step(23).statuses.some(l => l === 'info host_status text="' + SHRUG + '" theme=dark'))
  fail('read-only output type status not bounded shrug: ' + JSON.stringify(step(23).statuses))
none(step(23).statuses, /Host prompt|read_only_view|error/i, 'read-only output type status clean')
if (Fs.readFileSync(process.env.TMP + '/work/sub/a.txt', 'utf8') !== 'alpha\n')
  fail('read-only output type changed workspace file')
// 24-25: q buries compile output (revealing shell), second q returns to sub/a.txt.
one([ step(24).line ], /active_kind=output active_title="Shell: /, 'q reveals previous shell output')
if (step(25).kind !== 'editable' || step(25).title !== 'sub/a.txt')
  fail('second q bury did not return to editable: ' + step(25).kind + ' ' + step(25).title)
// 26-30: running shell command is interrupted from the command table.
one(step(28).reqs, /op=shell-run .*"surface":"shell".*"command":"sleep 5"/, 'sleep command request')
one([ step(28).line ], /active_kind=output active_title="Shell: sleep 5"/, 'sleep output running')
one(step(29).reqs, /op=shell-interrupt .*"view":"view-/, 'shell interrupt request')
one([ ...step(29).outputs, ...step(30).outputs ], / service_output .*surface=shell .*status=interrupted exit=-1 running=0 /, 'interrupted output metadata')
one([ step(30).line ], /active_kind=output active_title="Shell: sleep 5"/, 'interrupted output focus')

// 31-46: repeated shell/compile prompt commands replace the current pane with
// no tab creep and reuse the matching output view id (todo 150). The initial
// open-file created the only visible tab next to the startup Dir tab: tabs=2,
// active_tab_index=1, tab_bar_hidden=0.
function allViewIds(stepsList, cmd) {
  const ids = new Set()
  for (const st of stepsList)
    for (const l of st.outputs) {
      if (!l.includes('command="' + cmd + '"')) continue
      const m = l.match(/ service_output view=(\S+) /)
      if (m) ids.add(m[1])
    }
  return [ ...ids ]
}
const shellCmd = 'printf repeat-shell-ok'
const compileCmd = 'printf repeat-compile-ok'
const shellResult31 = step(33).results.find(l => l.includes('kind=shell')) || ''
const shellResult37 = step(37).results.find(l => l.includes('kind=shell')) || ''
const compileResult41 = step(41).results.find(l => l.includes('kind=compile')) || ''
const compileResult45 = step(45).results.find(l => l.includes('kind=compile')) || ''
one([ shellResult31 ], /^info host_prompt_result kind=shell action=submit command="printf repeat-shell-ok" ok=1 response_ok=1 code= tabs=2 active_tab_index=1 tab_bar_hidden=0 active_view=view-\d+$/, 'repeated shell submit log')
one([ shellResult37 ], /^info host_prompt_result kind=shell action=submit command="printf repeat-shell-ok" ok=1 response_ok=1 code= tabs=2 active_tab_index=1 tab_bar_hidden=0 active_view=view-\d+$/, 'second shell submit log')
one([ compileResult41 ], /^info host_prompt_result kind=compile action=submit command="printf repeat-compile-ok" ok=1 response_ok=1 code= tabs=2 active_tab_index=1 tab_bar_hidden=0 active_view=view-\d+$/, 'repeated compile submit log')
one([ compileResult45 ], /^info host_prompt_result kind=compile action=submit command="printf repeat-compile-ok" ok=1 response_ok=1 code= tabs=2 active_tab_index=1 tab_bar_hidden=0 active_view=view-\d+$/, 'second compile submit log')
const shellView31 = (shellResult31.match(/active_view=(view-\d+)/) || [])[1] || ''
const shellView37 = (shellResult37.match(/active_view=(view-\d+)/) || [])[1] || ''
const compileView41 = (compileResult41.match(/active_view=(view-\d+)/) || [])[1] || ''
const compileView45 = (compileResult45.match(/active_view=(view-\d+)/) || [])[1] || ''
if (!shellView31 || shellView31 !== shellView37)
  fail('repeated shell prompt did not reuse output view: ' + shellView31 + ' -> ' + shellView37)
if (!compileView41 || compileView41 !== compileView45)
  fail('repeated compile prompt did not reuse output view: ' + compileView41 + ' -> ' + compileView45)
if (compileView41 === shellView31)
  fail('compile and shell prompts shared an output view for same-shaped command')
const shellIds = allViewIds([ step(33), step(34), step(37), step(38) ], shellCmd)
const compileIds = allViewIds([ step(41), step(42), step(45), step(46) ], compileCmd)
if (shellIds.length !== 1 || shellIds[0] !== shellView31)
  fail('repeated shell prompt output view ids=' + JSON.stringify(shellIds))
if (compileIds.length !== 1 || compileIds[0] !== compileView41)
  fail('repeated compile prompt output view ids=' + JSON.stringify(compileIds))
const shellRepeatedOuts = step(33).outputs.concat(step(34).outputs,
  step(37).outputs, step(38).outputs)
  .filter(l => l.includes('command="' + shellCmd + '"'))
one(shellRepeatedOuts, / service_output .*surface=shell .*status=exited exit=0 running=0 /, 'repeated shell output completed')
const compileRepeatedOuts = step(41).outputs.concat(step(42).outputs,
  step(45).outputs, step(46).outputs)
  .filter(l => l.includes('command="' + compileCmd + '"'))
one(compileRepeatedOuts, / service_output .*surface=compile .*status=exited exit=0 running=0 /, 'repeated compile output completed')
console.log('  shell/compile host command/prompt/history/output/keys assertions PASS')
// Todo 152: shell/compile output views render bottom footer + modeline state.
const allFooters = steps.flatMap(st => st ? st.footers : [])
one(allFooters, /^info host_output_footer .*kind=shell state=busy running=1 exit_code=- status=running error="" footer_visible=1 .* footer_bg=1 footer_icon=wave footer_text="BUSY" .* modeline_busy="busy" /, 'shell busy footer/modeline')
one(allFooters, /^info host_output_footer .*kind=shell state=exit running=0 exit_code=3 status=exited .* footer_bg=0 footer_icon=cross footer_text="3" .* modeline_busy="exit 3" /, 'shell exit 3 footer/modeline')
one(allFooters, /^info host_output_footer .*kind=compile state=exit running=0 exit_code=0 status=exited .* footer_bg=0 footer_icon=check footer_text="0" .* modeline_busy="exit 0" /, 'compile exit 0 footer/modeline')
one(allFooters, /^info host_output_footer .*kind=shell state=exit running=0 exit_code=-1 status=interrupted .* footer_bg=0 footer_icon=cross footer_text="-1" .* modeline_busy="exit -1" /, 'shell interrupt footer/modeline')
console.log('  shell/compile host command/prompt/history/output/footer/keys assertions PASS')
NODE

# PPM frames rendered with output ink for first output and compile views.
for step in 10 22 23; do
  ppm="$STEPS/$(printf 'step-%02d.ppm' "$step")"
  [ -s "$ppm" ] || { echo "test: shell missing PPM $ppm" >&2; exit 1; }
  PPM_FILE="$ppm" node <<'NODE'
const Fs = require('fs')
const buf = Fs.readFileSync(process.env.PPM_FILE)
let pos = 0
function tok() {
  while (pos < buf.length && [ 10, 13, 32, 9 ].includes(buf[pos])) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
if (tok() !== 'P6') process.exit(1)
const w = Number(tok())
const h = Number(tok())
const mx = Number(tok())
if (w !== 800 || h !== 400 || mx !== 255) process.exit(1)
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2
else pos++
const data = buf.subarray(pos)
let ink = 0
for (let y = 20; y < h - 20; y++)
  for (let x = 0; x < w; x++) {
    const i = (y * w + x) * 3
    if (data[i] !== 30 || data[i + 1] !== 30 || data[i + 2] !== 30) ink++
  }
if (ink < 100) process.exit(1)
NODE
done

# Token must not leak into output/logs/workspace/restore.
for f in "$TMP"/*.out "$TMP"/*.err "$TMP"/svc.* "$WORK"/*.txt "$WORK"/sub/*; do
  [ -f "$f" ] || continue
  if grep -Fq "$TOKEN_VALUE" "$f"; then
    echo "test: shell capability token leaked into $f" >&2
    exit 1
  fi
done

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: shell context died after host detach" >&2
  exit 1
}
cat >"$TMP/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  --session ses_shell_quit <"$TMP/quit.jsonl" \
  >"$TMP/quit.out" 2>"$TMP/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: shell quit rc=$rc" >&2; exit 1; }
[ ! -e "$SOCK" ] && [ ! -e "$TOKEN" ] || {
  echo "test: shell service cleanup incomplete" >&2; exit 1
}
echo "test: PASS host shell command in buffer + compile under Weston"
