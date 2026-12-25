#!/bin/sh
# Headless host tests for compile/shell diagnostic navigation:
# next/previous error commands + output-mode keys n/p, A-x command and script
# hook, stop/skip semantics, open-file replace + point, Enter on diagnostic
# line, legacy + windowed reveal, role/context safety and token non-leak.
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

TMP="${TMPDIR:-/tmp}/trich-wayland-errnav.$$"
RUNTIME="$TMP/runtime"
WORK="$TMP/work"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
STEPS="$TMP/steps"
RESTORE="$TMP/restore.json"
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
# Files referenced by deterministic diagnostics.
{
  i=1
  while [ "$i" -le 40 ]; do
    if [ "$i" -eq 20 ] || [ "$i" -eq 35 ]; then
      printf 'var line%d = missing\n' "$i"
    else
      printf '// line %d\n' "$i"
    fi
    i=$((i + 1))
  done
} >"$WORK/main.go"
printf 'int main(){\n  return 0\n}\n' >"$WORK/sub/a.c"
printf 'package main\n' >"$WORK/real.go"

if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-errnav \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-errnav \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$TMP/weston.log" >/dev/null 2>&1 &
fi
WESTON_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-errnav" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$WESTON_PID" 2>/dev/null; then
    echo "test: errnav weston exited before creating socket" >&2
    cat "$TMP/weston.log" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-errnav" ] || {
  echo "test: errnav weston socket did not appear" >&2
  cat "$TMP/weston.log" >&2 || true
  exit 1
}

start_service() {
  "$GO_WRAPPER" --service socket --runtime-dir "$RUNTIME" \
    --work "$WORK" --context-id ctx-host-errnav --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --restore-file "$RESTORE" \
    >"$TMP/svc.out" 2>"$TMP/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: errnav service exited early" >&2
      cat "$TMP/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$SOCK" ] || {
    echo "test: errnav context socket did not appear" >&2
    cat "$TMP/svc.err" >&2 || true
    exit 1
  }
}

start_service
TOKEN_VALUE=$(cat "$TOKEN")

cat >"$TMP/script.txt" <<'EOF'
command list
command run compile
text echo main.go:20:3: error: first; echo sub/a.c:2:2: warning: second; echo missing.go:1:1: error: gone; echo real.go:1:1: warning: third
key Enter
shell-wait 5000
key n
output-error next view-1
output-error next view-1
output-error next view-1
output-error prev view-1
output-error prev view-1
output-error prev view-1
output-error line 2 view-1
output-error line 0 view-1
output-error line 3 view-1
command run compile
text printf clean
key Enter
shell-wait 5000
key n
key A-x
text next error
key Enter
command run compile
text echo main.go:20:3: error: first; echo sub/a.c:2:2: warning: second; echo missing.go:1:1: error: gone; echo real.go:1:1: warning: third
key Enter
shell-wait 5000
key A-x
text next error
key Enter
command run next error
open-dir
command run next error
command run compile
text echo main.go:20:3: error: first; echo sub/a.c:2:2: warning: second; echo missing.go:1:1: error: gone; echo real.go:1:1: warning: third
key Enter
shell-wait 5000
click active 4 2
key Enter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-errnav \
  timeout 60 "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
  --role edit --exit-after-ready --script "$TMP/script.txt" \
  --ppm-step-dir "$STEPS" --ppm "$TMP/errnav.ppm" \
  --width 800 --height 400 >"$TMP/run.out" 2>"$TMP/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: errnav host exited $rc" >&2
  cat "$TMP/run.out" "$TMP/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TMP/run.err" || {
  echo "test: errnav host missing ready stage" >&2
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
           hostouts: [], surfaces: [], reveals: [] }
}
function fail(m) { console.error('test: errnav ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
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
  else if (line.startsWith('info host_output ')) pending.hostouts.push(line)
  else if (line.startsWith('info service_surface ')) pending.surfaces.push(line)
  else if (line.startsWith('info service_reveal ')) pending.reveals.push(line)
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

// 1: output-mode next/previous error commands with Trich keys n/p.
const listLines = step(1).lists
one(listLines, / host_command_list .* name="next error" key="n" contexts=service .*modes=output$/, 'next error list entry')
one(listLines, / host_command_list .* name="previous error" key="p" contexts=service .*modes=output$/, 'previous error list entry')
// 4-5: compile output with 4 diagnostics, first parsed on completion.  The
// completion view update may be logged on the submit step or the shell-wait
// step depending on scheduler timing; accept either while checking the same
// metadata/status assertions.
one(step(4).reqs, /op=shell-run .*"surface":"compile".*"command":"echo main.go:20:3/, 'compile run request')
if (step(4).outputs.concat(step(5).outputs).some(l =>
      / service_output .*surface=compile .*diagnostic_count=4 diagnostic_index=-1 diagnostic_limit=64 diagnostics_truncated=0/.test(l)) === false)
  fail('compile diagnostics metadata missing ' + JSON.stringify(step(4).outputs.concat(step(5).outputs).slice(-12)))
one(step(5).statuses, /status: Compile:/, 'compile status diagnostics')

// 6: key n jumps to first diagnostic via shell-error + open-file replace.
one(step(6).reqs, /op=shell-error .*"action":"next","view":"view-1"/, 'key n shell-error request')
one(step(6).reqs, /op=open-file .*"path":"main.go","line":20,"col":3,"replace":true/, 'key n open-file replace')
one(step(6).hostouts, / action=next view=view-1 source=key .*status=selected .*count=4 index=0 skipped=0 .*path="main.go" line=20 col=3 severity=error message="first" output_line=1/, 'key n current diagnostic log')
one(step(6).hostouts, / action=open_error view=view-1 source=key ok=1 .*point_line=19 point_col=2/, 'key n open point log')
one(step(6).surfaces, / service_surface .*buffer=main.go .*point_line=19 point_col=2/, 'opened main.go point')
if (step(6).kind !== 'editable' || step(6).title !== 'main.go')
  fail('key n active mismatch: ' + step(6).kind + ' ' + step(6).title)

// 7: script hook next -> second diagnostic (warning) via explicit output view.
one(step(7).reqs, /op=shell-error .*"action":"next","view":"view-1"/, 'script next request')
one(step(7).reqs, /op=open-file .*"path":"sub\/a.c","line":2,"col":2,"replace":true/, 'script next open-file')
one(step(7).hostouts, / action=next view=view-1 source=script .*status=selected .*index=1 skipped=0 .*path="sub\/a.c" line=2 col=2 severity=warning message="second"/, 'script next diagnostic log')

// 8: skips missing.go to real.go (diagnostic index 3, skipped=1).
one(step(8).reqs, /op=open-file .*"path":"real.go","line":1,"col":1,"replace":true/, 'skip missing open-file')
one(step(8).hostouts, / action=next view=view-1 source=script .*status=selected .*index=3 skipped=1 .*path="real.go"/, 'skip missing log')
// 9: stop at end, nonfatal no open-file request.
one(step(9).reqs, /op=shell-error .*"action":"next","view":"view-1"/, 'end shell-error request')
none(step(9).reqs, /op=open-file/, 'end stop no open')
one(step(9).hostouts, / action=next view=view-1 source=script ok=1 status=end .*index=3 .*path="real.go"/, 'end stop log')
// 10: prev skips missing.go backward to sub/a.c.
one(step(10).reqs, /op=open-file .*"path":"sub\/a.c","line":2,"col":2,"replace":true/, 'prev skip missing open-file')
one(step(10).hostouts, / action=prev view=view-1 source=script .*status=selected .*index=1 skipped=1 .*path="sub\/a.c"/, 'prev skip log')
// 11: prev to main.go; 12: stop at start no open.
one(step(11).reqs, /op=open-file .*"path":"main.go","line":20,"col":3,"replace":true/, 'prev first open-file')
one(step(11).hostouts, / action=prev view=view-1 source=script .*status=selected .*index=0 skipped=0 .*path="main.go"/, 'prev first log')
one(step(12).hostouts, / action=prev view=view-1 source=script ok=1 status=start .*index=0 .*path="main.go"/, 'start stop log')
none(step(12).reqs, /op=open-file/, 'start stop no open')

// 13: line action on output diagnostic line (line 2 -> sub/a.c warning).
one(step(13).reqs, /op=shell-error .*"action":"line","view":"view-1","line":2/, 'line select request')
one(step(13).reqs, /op=open-file .*"path":"sub\/a.c","line":2,"col":2,"replace":true/, 'line select open-file')
one(step(13).hostouts, / action=line view=view-1 source=script .*status=selected .*index=1 .*path="sub\/a.c"/, 'line select log')
// 14: line with no diagnostic is nonfatal no-op; 15: missing path diagnostic.
one(step(14).hostouts, / action=line view=view-1 source=script ok=1 status=no_diagnostic_on_line /, 'clean line status')
none(step(14).reqs, /op=open-file/, 'clean line no open')
one(step(15).hostouts, / action=line view=view-1 source=script ok=1 status=missing_file .*path="missing.go" line=1 col=1/, 'missing line status')
none(step(15).reqs, /op=open-file/, 'missing line no open')

// 19-20: clean compile output has no errors; key n is a nonfatal no_errors noop.
one(step(18).outputs, / service_output .*surface=compile .*diagnostic_count=0 diagnostic_index=-1 diagnostic_limit=64/, 'clean output metadata')
one(step(20).hostouts, / action=next view=view-[0-9]+ source=key ok=1 status=no_errors .*count=0 index=-1/, 'key n no_errors')
none(step(20).reqs, /op=open-file/, 'no_errors no open')
// 21-23: A-x run of next error on clean output -> noop result, no open.
one(step(23).commands, / host_command kind=execute command="next error" .*result=noop /, 'A-x next error noop')
none(step(23).reqs, /op=open-file/, 'A-x clean no open')

// 28-30: A-x run of next error on fresh error output opens main.go.
one(step(30).commands, / host_command kind=execute command="next error" .*result=ok /, 'A-x next error ok')
one(step(30).reqs, /op=shell-error .*"action":"next"/, 'A-x shell-error request')
one(step(30).reqs, /op=open-file .*"path":"main.go","line":20,"col":3,"replace":true/, 'A-x open-file replace')
if (step(30).kind !== 'editable' || step(30).title !== 'main.go')
  fail('A-x open active mismatch: ' + step(30).kind + ' ' + step(30).title)
// 31: editable context rejects next error (no shell-error request).
one(step(31).commands, / host_command kind=execute command="next error" .*result=context_mismatch /, 'editable context mismatch')
none(step(31).reqs, /op=shell-error/, 'editable no shell-error')
// 32-33: Dir context rejects next error as well.
one(step(33).commands, / host_command kind=execute command="next error" .*result=context_mismatch /, 'dir context mismatch')
none(step(33).reqs, /op=shell-error/, 'dir no shell-error')

// 38-39: click an output diagnostic line then Enter jumps there.
one(step(38).hostouts, / action=cursor view=view-[0-9]+ line=4/, 'output click line cursor')
one(step(39).reqs, /op=shell-error .*"action":"line","view":"view-[0-9]+","line":4/, 'Enter line request')
one(step(39).reqs, /op=open-file .*"path":"real.go","line":1,"col":1,"replace":true/, 'Enter open-file replace')
one(step(39).hostouts, / action=line view=view-[0-9]+ source=key .*status=selected .*path="real.go"/, 'Enter line log')
one(step(39).hostouts, / action=open_error view=view-[0-9]+ source=key ok=1 .*point_line=0 point_col=0/, 'Enter open point log')

// Todo 152: diagnostics-bearing compile output keeps footer/modeline state.
const allFooters = steps.flatMap(st => st ? st.footers : [])
one(allFooters, /^info host_output_footer .*kind=compile state=busy running=1 .* footer_visible=1 .* footer_bg=1 footer_icon=wave footer_text="BUSY" .* modeline_busy="busy" /, 'compile diagnostics busy footer/modeline')
one(allFooters, /^info host_output_footer .*kind=compile state=exit running=0 exit_code=0 status=exited .* footer_visible=1 .* footer_bg=0 footer_icon=check footer_text="0" .* modeline_busy="exit 0" /, 'compile diagnostics exit0 footer/modeline')
console.log('  shell-errors legacy command/key/script/A-x/Enter/footer assertions PASS')
NODE

# Save restore via command role and verify no token/output/diagnostic metadata
# is persisted, then quit the service cleanly.
cat >"$TMP/restore.jsonl" <<'EOF'
{"op":"raw","request":{"op":"restore-save"}}
EOF
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  --session ses_err_restore <"$TMP/restore.jsonl" \
  >"$TMP/restore.out" 2>"$TMP/restore.err"
grep -q '"ok":true' "$TMP/restore.out" || {
  echo "test: errnav restore-save failed" >&2
  cat "$TMP/restore.out" "$TMP/restore.err" >&2 || true
  exit 1
}
if [ -f "$RESTORE" ]; then
  if grep -Fq "$TOKEN_VALUE" "$RESTORE"; then
    echo "test: errnav token leaked into restore file" >&2
    exit 1
  fi
  if grep -Fq 'error: first' "$RESTORE" || grep -Fq 'echo main.go' "$RESTORE"; then
    echo "test: errnav diagnostics/command leaked into restore file" >&2
    exit 1
  fi
fi

cat >"$TMP/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command \
  --session ses_err_quit <"$TMP/quit.jsonl" \
  >"$TMP/quit.out" 2>"$TMP/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: errnav quit rc=$rc" >&2; exit 1; }
[ ! -e "$SOCK" ] && [ ! -e "$TOKEN" ] || {
  echo "test: errnav service cleanup incomplete" >&2
  exit 1
}

# Token/secret must not leak into host/service logs, output, workspace files.
for f in "$TMP"/*.out "$TMP"/*.err "$TMP"/*.json "$WORK"/*.go "$WORK"/sub/*; do
  [ -f "$f" ] || continue
  if grep -Fq "$TOKEN_VALUE" "$f"; then
    echo "test: errnav capability token leaked into $f" >&2
    exit 1
  fi
done

# Phase 2: windowed view host mode, deep error line forces reveal/cursor scroll.
RUNTIME2="$TMP/runtime2"
SOCK2="$RUNTIME2/context.sock"
TOKEN2="$RUNTIME2/token"
STEPS2="$TMP/steps2"
mkdir -p "$RUNTIME2" "$STEPS2"
chmod 700 "$RUNTIME2"
RUNTIME="$RUNTIME2"
SOCK="$SOCK2"
TOKEN="$TOKEN2"
RESTORE="$TMP/restore2.json"
start_service
TOKEN_VALUE=$(cat "$TOKEN2")

cat >"$TMP/script-windowed.txt" <<'EOF'
command run compile
text echo main.go:35:4: error: deep
key Enter
shell-wait 5000
key n
EOF
set +e
XDG_RUNTIME_DIR="$TMP/runtime" WAYLAND_DISPLAY=wayland-errnav \
  timeout 45 "$BIN" --socket "$SOCK2" --token-file "$TOKEN2" \
  --role edit --exit-after-ready --windowed-view --script "$TMP/script-windowed.txt" \
  --ppm-step-dir "$STEPS2" \
  --width 800 --height 400 >"$TMP/run-windowed.out" 2>"$TMP/run-windowed.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: errnav windowed host exited $rc" >&2
  cat "$TMP/run-windowed.out" "$TMP/run-windowed.err" >&2 || true
  exit 1
fi

TMP="$TMP" node - "$TMP/run-windowed.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], hostouts: [], reveals: [], outputs: [], footers: [],
           windows: [], panes: [], surfaces: [] }
}
function fail(m) { console.error('test: errnav windowed ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_output ')) pending.hostouts.push(line)
  else if (line.startsWith('info service_reveal ')) pending.reveals.push(line)
  else if (line.startsWith('info service_output ')) pending.outputs.push(line)
  else if (line.startsWith('info host_output_footer ')) pending.footers.push(line)
  else if (line.startsWith('info service_window ')) pending.windows.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_surface ')) pending.surfaces.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const kind = line.match(/ active_kind=([^ ]*)/)
    const title = line.match(/ active_title="([^"]*)"/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line, kind: kind ? kind[1] : '',
                 title: title ? title[1] : '' }
    pending = blank()
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
one(step(3).outputs, / service_output .*surface=compile .*diagnostic_count=1 diagnostic_index=-1 diagnostic_limit=64/, 'windowed output diagnostics metadata')
one(step(3).windows, / service_window .*has_window=1 /, 'windowed output window metadata')
one(step(5).reqs, /op=shell-error .*"action":"next","view":"view-1"/, 'windowed shell-error request')
one(step(5).reqs, /op=open-file .*"path":"main.go","line":35,"col":4,"replace":true/, 'windowed open-file replace')
one(step(5).hostouts, / action=next view=view-1 source=key .*status=selected .*path="main.go" line=35 col=4/, 'windowed current diagnostic log')
one(step(5).hostouts, / action=open_error view=view-1 source=key ok=1 .*point_line=34 point_col=3/, 'windowed open point log')
one(step(5).reveals, / service_reveal kind=cursor .*target=34 .*first_line=0 /, 'windowed cursor reveal')
one(step(5).surfaces, / service_surface .*buffer=main.go .*point_line=34 point_col=3/, 'windowed main.go point')
if (step(5).kind !== 'editable' || step(5).title !== 'main.go')
  fail('windowed active mismatch: ' + step(5).kind + ' ' + step(5).title)
const wFooters = steps.flatMap(st => st ? st.footers : [])
one(wFooters, /^info host_output_footer .*kind=compile state=exit running=0 exit_code=0 status=exited .* footer_visible=1 .* footer_bg=0 footer_icon=check footer_text="0" .* modeline_busy="exit 0" /, 'windowed compile footer/modeline')
console.log('  shell-errors windowed key/open-file/reveal/footer assertions PASS')
NODE

for f in "$TMP"/run-windowed.out "$TMP"/run-windowed.err "$TMP"/svc.* "$WORK"/*.go "$WORK"/sub/*; do
  [ -f "$f" ] || continue
  if grep -Fq "$TOKEN_VALUE" "$f"; then
    echo "test: errnav windowed token leaked into $f" >&2
    exit 1
  fi
done

cat >"$TMP/quit2.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$SOCK2" --token-file "$TOKEN2" --role command \
  --session ses_err_quit2 <"$TMP/quit2.jsonl" \
  >"$TMP/quit2.out" 2>"$TMP/quit2.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: errnav windowed quit rc=$rc" >&2; exit 1; }
[ ! -e "$SOCK2" ] && [ ! -e "$TOKEN2" ] || {
  echo "test: errnav windowed service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host shell/compile diagnostic navigation under Weston (legacy + windowed)"
