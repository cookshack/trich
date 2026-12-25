#!/bin/sh
# Headless host test for native run-this-line / run-code / run-region:
# command table + A-x contexts, Trich-like editable-only commands, current line
# (printf/comment/whitespace/error), fenced/inline code, explicit region and
# mark selection, script hooks, rerun/output status, and legacy + windowed
# service views with token/secret non-leak.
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

TMP="${TMPDIR:-/tmp}/trich-wayland-runline.$$"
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

mkdir -p "$TMP"
chmod 700 "$TMP"
WL_RUNTIME="$TMP/wl"
mkdir -p "$WL_RUNTIME"
chmod 700 "$WL_RUNTIME"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-runline \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$WL_RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-runline \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
fi
WESTON_PID=$!
i=0
while [ ! -S "$WL_RUNTIME/wayland-runline" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$WESTON_PID" 2>/dev/null; then
    echo "test: runline weston exited before creating socket" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
if [ ! -S "$WL_RUNTIME/wayland-runline" ]; then
  echo "test: runline weston socket did not appear" >&2
  cat "$TMP/weston.log" >&2 || true
  exit 1
fi

run_mode() {
  mode=$1
  host_extra=$2
  DIR="$TMP/$mode"
  RUNTIME="$DIR/runtime"
  WORK="$DIR/work"
  SOCK="$RUNTIME/context.sock"
  TOKEN="$RUNTIME/token"
  STEPS="$DIR/steps"
  mkdir -p "$RUNTIME" "$WORK" "$STEPS"
  chmod 700 "$RUNTIME"

  cat >"$WORK/lines.sh" <<'EOF'
printf 'line-one\n'
# comment line
   
echo line-err; exit 7
echo line-rerun
EOF
  cat >"$WORK/notes.md" <<'EOF'
before
```sh
echo code-one
# code comment
printf 'code-two\n'
```
after
inline `printf 'inline-ok\n'` end
EOF
  cat >"$WORK/sel.sh" <<'EOF'
printf 'sel-ok\n'
EOF
  cat >"$WORK/repeat.sh" <<'EOF'
printf 'repeat-line\n'
printf 'other-line\n'
EOF

  PATH=/home/matt/tools/m2/go/bin:$PATH "$GO_WRAPPER" --service socket \
    --runtime-dir "$RUNTIME" --work "$WORK" --context-id "ctx-runline-$mode" \
    --role command --subscribe-queue 8 --response-queue 64 \
    --dir-watch-interval 0 \
    >"$DIR/svc.out" 2>"$DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: runline $mode service exited early" >&2
      cat "$DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$SOCK" ] || {
    echo "test: runline $mode socket did not appear" >&2
    cat "$DIR/svc.err" >&2 || true
    exit 1
  }
  TOKEN_VALUE=$(cat "$TOKEN")

  cat >"$DIR/script.txt" <<'EOF'
command list
open-file lines.sh 1 1
command open run this line
command cancel
command open run this code
command cancel
command open run this region
command cancel
command run run this line
shell-wait 5000
open-file lines.sh 2 1
command run run this line
shell-wait 5000
open-file lines.sh 3 1
command run run this line
open-file lines.sh 4 1
command run run this line
shell-wait 5000
open-file notes.md 3 1
command run run this code in shell
shell-wait 5000
open-file notes.md 8 10
command run run this code in shell
shell-wait 5000
open-file notes.md 7 1
command run run this code in shell
open-file notes.md 1 1
run-region 2 4
shell-wait 5000
open-file sel.sh 1 1
key C-space
point 17
command run run this region in shell
shell-wait 5000
key g
shell-wait 5000
open-file lines.sh 1 1
run-line 0
shell-wait 5000
open-file notes.md 1 1
run-code 7
shell-wait 5000
open-file notes.md 1 1
run-code-region 2 4
shell-wait 5000
open-file lines.sh 1 1
command run run this region in shell
open-file repeat.sh 1 1
command run run this line
shell-wait 5000
key q
command run run this line
shell-wait 5000
key q
run-line 1
shell-wait 5000
EOF
  set +e
  TRICH_SECRET_TOKEN=host-runline-secret API_KEY=host-runline-secret \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY=wayland-runline \
    timeout 60 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
    --role edit --exit-after-ready --script "$DIR/script.txt" \
    $host_extra --ppm-step-dir "$STEPS" --ppm "$DIR/run.ppm" \
    --width 800 --height 400 >"$DIR/run.out" 2>"$DIR/run.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: runline $mode host exited $rc" >&2
    cat "$DIR/run.out" "$DIR/run.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$DIR/run.err" || {
    echo "test: runline $mode host missing ready stage" >&2
    cat "$DIR/run.err" >&2 || true
    exit 1
  }

  MODE="$mode" DIR="$DIR" node - "$DIR/run.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { commands: [], lists: [], outputs: [], footers: [], panes: [],
           reqs: [], overlays: [], runlines: [], prompts: [], results: [] }
}
function fail(m) { console.error('test: runline ' + process.env.MODE + ' ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (const line of lines) {
  if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.lists.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info host_runline ')) pending.runlines.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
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

// 1: command table entries are Trich-like editable-only service commands.
const listLines = step(1).lists
one(listLines, / host_command_list .* name="run this line" key="" contexts=service .*modes=editable$/, 'run this line list entry')
one(listLines, / host_command_list .* name="run this line in other pane" key="" contexts=service .*modes=editable$/, 'run this line other pane list entry')
one(listLines, / host_command_list .* name="run this code in shell" key="" contexts=service .*modes=editable$/, 'run this code list entry')
one(listLines, / host_command_list .* name="run this code in other pane" key="" contexts=service .*modes=editable$/, 'run this code other pane list entry')
one(listLines, / host_command_list .* name="run this region in shell" key="" contexts=service .*modes=editable$/, 'run this region list entry')
one(step(3).overlays, /execute_overlay .*needle="run this line" count=2 .*command="run this line" results="run this line\|run this line in other pane"/, 'run this line overlay')
one(step(5).overlays, /execute_overlay .*needle="run this code" count=2 .*command="run this code in other pane" results="run this code in other pane\|run this code in shell"/, 'run this code overlay')
one(step(7).overlays, /execute_overlay .*needle="run this region" count=1 .*command="run this region in shell"/, 'run this region overlay')

// 9-10: run this line runs the current line in source buffer cwd; command
// text is resolved service-side, never sent in the window request.
one(step(9).reqs, /op=shell-run .*"command_source":"line"/, 'run line request')
none(step(9).reqs, /"command":/, 'run line request leaked command text')
one(step(9).runlines, /info host_runline command_source=line line=-1 col=-1 .*ok=1 response_ok=1 code= /, 'run line log')
one(step(9).commands, /host_command kind=execute command="run this line" source=direct context=service ok=1 result=ok .*mode=editable$/, 'run line command log')
one([ step(9).line ], /active_kind=output /, 'run line focuses output')
if (step(9).title !== "Shell: printf 'line-one\\n'") fail('run line title=' + JSON.stringify(step(9).title))
one(step(9).outputs, / service_output .*kind=output surface=shell .*command="printf 'line-one/ , 'run line command metadata')
one(step(9).outputs.concat(step(10).outputs), / service_output .*cwd=[^ ]* status=exited exit=0 running=0 /, 'run line output status')
one([ step(10).line ], /active_kind=output /, 'run line stays output')

// 12-13: comment line is a valid shell command.
one(step(12).reqs, /op=shell-run .*"command_source":"line"/, 'comment line request')
if (step(12).title !== 'Shell: # comment line') fail('comment title=' + JSON.stringify(step(12).title))
one(step(12).outputs.concat(step(13).outputs), / service_output .*status=exited exit=0 running=0 /, 'comment status')

// 15: whitespace-only line rejected cleanly (failed, no view mutation).
one(step(15).commands, /host_command kind=execute command="run this line" source=direct context=service ok=0 result=error response_ok=0/, 'blank line command failed')
if (step(15).response_ok !== 0 || step(15).kind !== 'editable')
  fail('blank line left editable/response state: ' + step(15).line)

// 17-18: non-zero exit preserved in output view.
one(step(17).reqs, /op=shell-run .*"command_source":"line"/, 'error line request')
if (step(17).title !== 'Shell: echo line-err; exit 7') fail('error title=' + JSON.stringify(step(17).title))
one(step(17).outputs.concat(step(18).outputs), / service_output .*status=exited exit=7 running=0 /, 'error line status')

// 20-21: run this code in shell runs fenced Markdown content only.
one(step(20).reqs, /op=shell-run .*"command_source":"code"/, 'fenced code request')
one(step(20).outputs.concat(step(21).outputs), / service_output .*status=exited exit=0 running=0 /, 'fenced code status')
if (!/^Shell: echo code-one/.test(step(20).title))
  fail('fenced code title=' + JSON.stringify(step(20).title))

// 23-24: inline backtick code at cursor runs span content.
one(step(23).reqs, /op=shell-run .*"command_source":"code"/, 'inline code request')
if (step(23).title !== "Shell: printf 'inline-ok\\n'")
  fail('inline title=' + JSON.stringify(step(23).title))
one(step(23).outputs.concat(step(24).outputs), / service_output .*status=exited exit=0 running=0 /, 'inline code status')

// 26: plain text has no code at point.
one(step(26).commands, /host_command kind=execute command="run this code in shell" source=direct context=service ok=0 result=error response_ok=0/, 'no code command failed')
if (step(26).kind !== 'editable') fail('no code step left editable: ' + step(26).line)

// 28-29: explicit script range runs multiline region (comment and code).
one(step(28).reqs, /op=shell-run .*"command_source":"region".*"start_line":2,"end_line":4/, 'region range request')
one(step(28).outputs.concat(step(29).outputs), / service_output .*status=exited exit=0 running=0 /, 'region range status')

// 33-34: mark/point selection region run with no explicit range.
one(step(33).reqs, /op=shell-run .*"command_source":"region"/, 'mark region request')
none(step(33).reqs, /"start_line":/, 'mark region request sent range')
if (step(33).title !== "Shell: printf 'sel-ok\\n'")
  fail('mark region title=' + JSON.stringify(step(33).title))
one(step(33).outputs.concat(step(34).outputs), / service_output .*status=exited exit=0 running=0 /, 'mark region status')

// 35-36: g reruns same output view and reports status.
one(step(35).reqs, /op=shell-run .*"action":"rerun".*"view":"view-/, 'rerun request')
one(step(35).outputs.concat(step(36).outputs), / service_output .*status=exited exit=0 running=0 /, 'rerun status')

// 38-39: run-line script hook with explicit 0-based line.
one(step(38).reqs, /op=shell-run .*"command_source":"line","line":0/, 'run-line script request')
if (step(38).title !== "Shell: printf 'line-one\\n'")
  fail('run-line hook title=' + JSON.stringify(step(38).title))
one(step(38).outputs.concat(step(39).outputs), / service_output .*status=exited exit=0 running=0 /, 'run-line hook status')

// 41-42: run-code script hook with explicit line.
one(step(41).reqs, /op=shell-run .*"command_source":"code","line":7/, 'run-code script request')
if (step(41).title !== "Shell: printf 'inline-ok\\n'")
  fail('run-code hook title=' + JSON.stringify(step(41).title))
one(step(41).outputs.concat(step(42).outputs), / service_output .*status=exited exit=0 running=0 /, 'run-code hook status')

// 44-45: run-code-region script hook extracts fenced code from range.
one(step(44).reqs, /op=shell-run .*"command_source":"code".*"start_line":2,"end_line":4/, 'run-code-region request')
one(step(44).outputs.concat(step(45).outputs), / service_output .*status=exited exit=0 running=0 /, 'run-code-region status')

// 47: region command with no mark selection fails cleanly (still editable).
one(step(47).commands, /host_command kind=execute command="run this region in shell" source=direct context=service ok=0 result=error response_ok=0/, 'no-selection region failed')
if (step(47).kind !== 'editable') fail('no-selection region left editable: ' + step(47).line)

// 48-56 (todo 150): repeated Run This Line replaces the focused editable pane
// with no tab creep and reuses the matching output view; bury q returns to the
// source editable in the same pane so the next run stays in the same tab.
function runlineField(st, key) {
  const l = st.runlines.find(x => x.startsWith('info host_runline ')) || ''
  const m = l.match(new RegExp(' ' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
const repeatTabs = runlineField(step(49), 'tabs')
const firstRepeatView = runlineField(step(49), 'active_view')
if (!repeatTabs || repeatTabs === '0' || !firstRepeatView)
  fail('repeat runline log missing tabs/active_view: ' + JSON.stringify(step(49).runlines))
if (step(49).kind !== 'output' || step(49).title !== "Shell: printf 'repeat-line\\n'")
  fail('repeat first runline output mismatch: ' + step(49).kind + ' ' + step(49).title)
one(step(49).reqs, /op=shell-run .*"command_source":"line"/, 'repeat first request')
one([ step(50).line ], /active_kind=output active_title="Shell: printf 'repeat-line\\n'"/, 'repeat output active')
if (runlineField(step(52), 'tabs') !== repeatTabs ||
    runlineField(step(52), 'active_view') !== firstRepeatView)
  fail('repeated runline added tab or new view: step49=' +
       JSON.stringify({ tabs: repeatTabs, view: firstRepeatView }) +
       ' step52=' + JSON.stringify({ tabs: runlineField(step(52), 'tabs'), view: runlineField(step(52), 'active_view') }))
if (step(52).title !== "Shell: printf 'repeat-line\\n'")
  fail('reused runline output title mismatch: ' + step(52).title)
one([ step(53).line ], /active_kind=output active_title="Shell: printf 'repeat-line\\n'"/, 'reused output active')
if (runlineField(step(55), 'tabs') !== repeatTabs ||
    runlineField(step(55), 'active_view') === firstRepeatView ||
    !runlineField(step(55), 'active_view'))
  fail('different runline command added tab/reused old view: ' +
       JSON.stringify({ tabs: runlineField(step(55), 'tabs'), view: runlineField(step(55), 'active_view') }))
if (step(55).title !== "Shell: printf 'other-line\\n'")
  fail('different line title mismatch: ' + step(55).title)
one([ step(56).line ], /active_kind=output active_title="Shell: printf 'other-line\\n'"/, 'different line output active')
// Todo 152: runline/run-code/run-region output views carry busy/exit footer
// and modeline indicator in both legacy and windowed modes.
const allFooters = steps.flatMap(st => st ? st.footers : [])
one(allFooters, /^info host_output_footer .*kind=shell state=exit running=0 exit_code=0 status=exited .* footer_visible=1 .* footer_bg=0 footer_icon=check footer_text="0" .* modeline_busy="exit 0" /, 'runline exit 0 footer/modeline')
one(allFooters, /^info host_output_footer .*kind=shell state=exit running=0 exit_code=7 status=exited .* footer_visible=1 .* footer_bg=0 footer_icon=cross footer_text="7" .* modeline_busy="exit 7" /, 'runline exit 7 footer/modeline')

if (process.env.MODE === 'windowed') {
  const all = Fs.readFileSync(process.env.DIR + '/run.out', 'utf8')
  if (!all.includes('service_window mode=windowed'))
    fail('missing windowed service logs')
}
console.log('  runline ' + process.env.MODE + ' command/script/output assertions PASS')
NODE

  # Token and injected env secrets must not leak into logs/workspace/restore.
  for f in "$DIR"/*.out "$DIR"/*.err "$DIR"/svc.* "$WORK"/*; do
    [ -f "$f" ] || continue
    if grep -Fq "$TOKEN_VALUE" "$f"; then
      echo "test: runline $mode capability token leaked into $f" >&2
      exit 1
    fi
    if grep -Fq "host-runline-secret" "$f"; then
      echo "test: runline $mode env secret leaked into $f" >&2
      exit 1
    fi
  done

  kill -0 "$SVC_PID" 2>/dev/null || {
    echo "test: runline $mode context died after host detach" >&2
    exit 1
  }
  cat >"$DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
  node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
    --session "ses_runline_${mode}_quit" <"$DIR/quit.jsonl" \
    >"$DIR/quit.out" 2>"$DIR/quit.err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || { echo "test: runline $mode quit rc=$rc" >&2; exit 1; }
  [ ! -e "$SOCK" ] && [ ! -e "$TOKEN" ] || {
    echo "test: runline $mode service cleanup incomplete" >&2
    exit 1
  }
}

run_mode legacy ""
run_mode windowed "--windowed-view"
echo "test: PASS host run-this-line / run-code / run-region (legacy + windowed)"
