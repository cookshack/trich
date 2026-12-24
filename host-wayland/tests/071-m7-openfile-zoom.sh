#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T2 service-mode C-x C-f consistency under headless Weston: Code and
# editable focused surfaces both open the host open-file prompt (never core
# minibuffer), create/open focuses editable, cursor editing works, Escape
# cancels without a request.
M7T2_DIR="$TMP/m7t2"
M7T2_RUNTIME="$M7T2_DIR/runtime"
M7T2_WORK="$M7T2_DIR/work"
M7T2_SOCK="$M7T2_RUNTIME/context.sock"
M7T2_TOKEN="$M7T2_RUNTIME/token"
M7T2_STEPS="$M7T2_DIR/steps"
M7T2_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M7T2_RUNTIME" "$M7T2_WORK" "$M7T2_STEPS"
chmod 700 "$M7T2_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7T2_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$M7T2_WORK/notes.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$M7T2_RUNTIME" --work "$M7T2_WORK" \
  --context-id ctx-host-m7t2 --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$M7T2_FIXTURE" \
  >"$M7T2_DIR/svc.out" 2>"$M7T2_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T2_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T2 socket service exited early" >&2
    cat "$M7T2_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T2_SOCK" ] || {
  echo "test: M7-T2 context socket did not appear" >&2
  cat "$M7T2_DIR/svc.err" >&2 || true
  exit 1
}
M7T2_TOKEN_VALUE=$(cat "$M7T2_TOKEN")
cat >"$M7T2_DIR/script.txt" <<'EOF'
key C-x C-f
text parser.go
key Enter
key C-x C-f
text t2new.txy
key Backspace
text t
key Enter
text created-m7t2
save
key C-x C-f
text cancel-me.txt
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M7T2_SOCK" --token-file "$M7T2_TOKEN" --role edit \
  --exit-after-ready --script "$M7T2_DIR/script.txt" --ppm-step-dir "$M7T2_STEPS" \
  --ppm "$M7T2_DIR/m7t2.ppm" --width 800 --height 400 \
  >"$M7T2_DIR/run.out" 2>"$M7T2_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T2 host exited $rc" >&2
  cat "$M7T2_DIR/run.out" "$M7T2_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T2_DIR/run.err" || {
  echo "test: M7-T2 host missing ready stage" >&2
  cat "$M7T2_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T2_DIR/run.out"; then
  echo "test: M7-T2 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7T2_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q 'minibuffer' "$M7T2_DIR/run.out"; then
  echo "test: M7-T2 service mode fell through to core minibuffer prompt" >&2
  grep -n 'minibuffer' "$M7T2_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q 'window_event type=apply .*C-x C-f' "$M7T2_DIR/run.out"; then
  echo "test: M7-T2 service mode forwarded C-x C-f to core" >&2
  grep 'window_event type=apply .*C-x C-f' "$M7T2_DIR/run.out" >&2 || true
  exit 1
fi
node - "$M7T2_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], reqs: [], applies: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event type=apply ')) pending.applies.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], reqs: [], applies: [] }
    }
  }
}
function fail(msg) { console.error('test: M7-T2 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
one(step(1).prompts, /^info host_prompt active=1 kind=open-file target= session= text="" event=open$/, 'step 1 Code C-x C-f prompt')
none(step(1).applies, /\[\"key\",\"C-x C-f\"\]/, 'step 1 forwarded key')
one(step(3).reqs, /op=open-file .*"path":"parser.go","replace":true/, 'step 3 open existing file')
if (!/active_kind=editable active_title="parser.go"/.test(step(3).line))
  fail('step 3 did not focus parser.go editable: ' + step(3).line)
one(step(4).prompts, /^info host_prompt active=1 kind=open-file target= session= text="" event=open$/, 'step 4 editable C-x C-f prompt')
none(step(4).applies, /C-x C-f/, 'step 4 editable forwarded key')
none(step(4).reqs, /op=open-file/, 'step 4 editable premature open request')
one(step(8).prompts, /^info host_prompt active=1 kind=open-file .*text="t2new.txt" event=submit$/, 'step 8 create submit')
one(step(8).reqs, /op=open-file .*"path":"t2new.txt","create":true/, 'step 8 create request')
if (!/active_kind=editable active_title="t2new.txt"/.test(step(8).line))
  fail('step 8 did not focus created editable: ' + step(8).line)
if (!/active_kind=editable active_title="t2new.txt"/.test(step(10).line))
  fail('step 10 save did not stay in editable: ' + step(10).line)
one(step(11).prompts, /^info host_prompt active=1 kind=open-file .*event=open$/, 'step 11 editable C-x C-f prompt 2')
none(step(11).applies, /C-x C-f/, 'step 11 editable forwarded key')
one(step(13).prompts, /^info host_prompt active=1 kind=open-file .*text="cancel-me.txt" event=cancel$/, 'step 13 Escape cancel')
none(step(13).reqs, /cancel-me\.txt/, 'step 13 cancelled open request')
NODE
[ -f "$M7T2_WORK/t2new.txt" ] || { echo "test: M7-T2 created file missing" >&2; exit 1; }
[ "$(cat "$M7T2_WORK/t2new.txt")" = "created-m7t2" ] || {
  echo "test: M7-T2 created file content mismatch" >&2
  cat "$M7T2_WORK/t2new.txt" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt active=1 kind=open-file .*event=open$' "$M7T2_DIR/run.out")" -eq 3 ] || {
  echo "test: M7-T2 host open-file prompt open count mismatch" >&2
  grep '^info host_prompt ' "$M7T2_DIR/run.out" >&2 || true
  exit 1
}
check_ppm_ink "$M7T2_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$M7T2_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$M7T2_DIR/m7t2.ppm" 800 400 100
if cmp -s "$M7T2_STEPS/step-03.ppm" "$M7T2_STEPS/step-04.ppm"; then
  echo "test: M7-T2 host open-file prompt open did not change frame" >&2
  exit 1
fi
if grep -Fq "$M7T2_TOKEN_VALUE" "$M7T2_DIR"/*.out "$M7T2_DIR"/*.err \
   "$M7T2_DIR"/svc.* "$M7T2_WORK"/* 2>/dev/null; then
  echo "test: M7-T2 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T2 context died after host run" >&2
  exit 1
}
cat >"$M7T2_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T2_SOCK" --token-file "$M7T2_TOKEN" --role command \
  --session ses_m7t2_quit <"$M7T2_DIR/quit.jsonl" \
  >"$M7T2_DIR/quit.out" 2>"$M7T2_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T2 service quit exit want 0 got $rc" >&2
  cat "$M7T2_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T2_SOCK" ] && [ ! -e "$M7T2_TOKEN" ] || {
  echo "test: M7-T2 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T2 service mode C-x C-f host open-file prompt consistency under Weston"

# M7-T3 host font zoom under headless Weston: C-= / C-+ zoom in, C-- zoom out,
# +/-1px default 16 clamped 6..128, FreeType/HarfBuzz metric rebuild,
# layout/service resize sync, PPM change and revert, prompt-active zoom,
# core and service modes, no crash.
M7T3_DIR="$TMP/m7t3"
M7T3_RUNTIME="$M7T3_DIR/runtime"
M7T3_WORK="$M7T3_DIR/work"
M7T3_SOCK="$M7T3_RUNTIME/context.sock"
M7T3_TOKEN="$M7T3_RUNTIME/token"
M7T3_STEPS="$M7T3_DIR/steps"
M7T3_STEPS_HI="$M7T3_DIR/steps-hi"
M7T3_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M7T3_RUNTIME" "$M7T3_WORK" "$M7T3_STEPS" "$M7T3_STEPS_HI"
chmod 700 "$M7T3_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M7T3_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M7T3_RUNTIME" --work "$M7T3_WORK" \
  --context-id ctx-host-m7t3 --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$M7T3_FIXTURE" \
  >"$M7T3_DIR/svc.out" 2>"$M7T3_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M7T3_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M7-T3 socket service exited early" >&2
    cat "$M7T3_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M7T3_SOCK" ] || {
  echo "test: M7-T3 context socket did not appear" >&2
  cat "$M7T3_DIR/svc.err" >&2 || true
  exit 1
}
M7T3_TOKEN_VALUE=$(cat "$M7T3_TOKEN")
cat >"$M7T3_DIR/zoom.txt" <<'EOF'
open-file parser.go 1 1
key C-=
key C-+
key C--
key C--
key C-x C-f
key C-=
key C--
key Escape
key C--
key C--
key C--
key C--
key C--
key C--
key C--
key C--
key C--
key C--
key C--
key C--
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$M7T3_SOCK" --token-file "$M7T3_TOKEN" --role edit \
  --exit-after-ready --script "$M7T3_DIR/zoom.txt" \
  --ppm-step-dir "$M7T3_STEPS" --ppm "$M7T3_DIR/zoom.ppm" \
  --width 800 --height 400 >"$M7T3_DIR/zoom.out" 2>"$M7T3_DIR/zoom.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T3 zoom host exited $rc" >&2
  cat "$M7T3_DIR/zoom.out" "$M7T3_DIR/zoom.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M7T3_DIR/zoom.err" || {
  echo "test: M7-T3 zoom host missing ready stage" >&2
  cat "$M7T3_DIR/zoom.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M7T3_DIR/zoom.out"; then
  echo "test: M7-T3 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M7T3_DIR/zoom.out" >&2 || true
  exit 1
fi
node - "$M7T3_DIR/zoom.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { zooms: [], prompts: [], statuses: [], reqs: [], resizes: [] }
for (const line of lines) {
  if (line.startsWith('info host_zoom ')) pending.zooms.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event type=resize ')) pending.resizes.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { zooms: [], prompts: [], statuses: [], reqs: [], resizes: [] }
    }
  }
}
function fail(msg) { console.error('test: M7-T3 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function expectZoom(n, size, clamped) {
  const z = step(n).zooms
  if (z.length !== 1)
    fail('step ' + n + ' expected 1 host_zoom got ' + JSON.stringify(z))
  if (!new RegExp('host_zoom size_px=' + size + ' .*clamped=' + clamped + ' ').test(z[0]))
    fail('step ' + n + ' zoom mismatch: ' + z[0])
}
expectZoom(2, 17, 0)
expectZoom(3, 18, 0)
expectZoom(4, 17, 0)
expectZoom(5, 16, 0)
expectZoom(7, 17, 0)
expectZoom(8, 16, 0)
if (step(7).prompts.length !== 0)
  fail('step 7 prompt-active zoom closed/modified host prompt: ' + JSON.stringify(step(7).prompts))
if (!step(7).statuses.some(l => /Host prompt \[open-file\]/.test(l)))
  fail('step 7 host open-file prompt not active during zoom: ' + JSON.stringify(step(7).statuses))
if (!/active=1 kind=open-file .*text="" event=open/.test(step(6).prompts.join(' ')))
  fail('step 6 host open-file prompt open missing: ' + JSON.stringify(step(6).prompts))
if (!step(9).prompts.some(l => /active=1 kind=open-file .*text="" event=cancel/.test(l)))
  fail('step 9 Escape cancel missing: ' + JSON.stringify(step(9).prompts))
if (!/host_zoom size_px=17 .*cell=([0-9.]+) line_h=([0-9]+)/.test(step(2).zooms[0]))
  fail('step 2 zoom metrics missing')
const m17 = step(2).zooms[0].match(/cell=([0-9.]+) line_h=([0-9]+)/)
const m16 = step(5).zooms[0].match(/cell=([0-9.]+) line_h=([0-9]+)/)
if (m17[1] === m16[1] || m17[2] === m16[2])
  fail('zoom metrics did not change 17 vs 16: ' + step(2).zooms[0] + ' / ' + step(5).zooms[0])
if (!step(2).resizes.some(l => /window_event type=resize /.test(l)))
  fail('step 2 zoom did not send service resize: ' + JSON.stringify(step(2).resizes))
for (let n = 10; n <= 21; n++) {
  const size = n <= 19 ? 16 - (n - 9) : 6
  const clamped = n >= 20 ? 1 : 0
  expectZoom(n, size, clamped)
}
NODE
grep -q 'window_event type=resize ' "$M7T3_DIR/zoom.out" || {
  echo "test: M7-T3 missing service resize event" >&2
  exit 1
}
check_ppm_ink "$M7T3_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$M7T3_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$M7T3_DIR/zoom.ppm" 800 400 100
if cmp -s "$M7T3_STEPS/step-01.ppm" "$M7T3_STEPS/step-02.ppm"; then
  echo "test: M7-T3 C-= zoom did not change rendered frame" >&2
  exit 1
fi
if ! cmp -s "$M7T3_STEPS/step-01.ppm" "$M7T3_STEPS/step-05.ppm"; then
  echo "test: M7-T3 zoom in/out did not revert frame to baseline" >&2
  exit 1
fi
if ! cmp -s "$M7T3_STEPS/step-20.ppm" "$M7T3_STEPS/step-21.ppm"; then
  echo "test: M7-T3 clamped lower-bound zoom changed frame" >&2
  exit 1
fi
cat >"$M7T3_DIR/zoom-hi.txt" <<'EOF'
key C-=
key C-=
key C-=
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$M7T3_SOCK" --token-file "$M7T3_TOKEN" --role edit \
  --size 126 --exit-after-ready --script "$M7T3_DIR/zoom-hi.txt" \
  --ppm-step-dir "$M7T3_STEPS_HI" --ppm "$M7T3_DIR/zoom-hi.ppm" \
  --width 800 --height 400 >"$M7T3_DIR/hi.out" 2>"$M7T3_DIR/hi.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M7-T3 upper-bound host exited $rc" >&2
  cat "$M7T3_DIR/hi.out" "$M7T3_DIR/hi.err" >&2 || true
  exit 1
fi
[ "$(grep -c '^info host_zoom size_px=127 .*clamped=0 ' "$M7T3_DIR/hi.out")" -eq 1 ] || {
  echo "test: M7-T3 upper zoom 126->127 mismatch" >&2
  grep '^info host_zoom ' "$M7T3_DIR/hi.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_zoom size_px=128 .*clamped=0 ' "$M7T3_DIR/hi.out")" -eq 1 ] || {
  echo "test: M7-T3 upper zoom 127->128 mismatch" >&2
  grep '^info host_zoom ' "$M7T3_DIR/hi.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_zoom size_px=128 .*clamped=1 ' "$M7T3_DIR/hi.out")" -eq 1 ] || {
  echo "test: M7-T3 upper clamp 128 mismatch" >&2
  grep '^info host_zoom ' "$M7T3_DIR/hi.out" >&2 || true
  exit 1
}
check_ppm_ink "$M7T3_STEPS_HI/step-01.ppm" 800 400 100
if cmp -s "$M7T3_STEPS_HI/step-01.ppm" "$M7T3_STEPS_HI/step-02.ppm"; then
  echo "test: M7-T3 upper-bound zoom did not change frame" >&2
  exit 1
fi
if ! cmp -s "$M7T3_STEPS_HI/step-02.ppm" "$M7T3_STEPS_HI/step-03.ppm"; then
  echo "test: M7-T3 clamped upper-bound zoom changed frame" >&2
  exit 1
fi
if grep -Fq "$M7T3_TOKEN_VALUE" "$M7T3_DIR"/*.out "$M7T3_DIR"/*.err \
   "$M7T3_DIR"/svc.* "$M7T3_WORK"/* 2>/dev/null; then
  echo "test: M7-T3 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: M7-T3 context died after host zoom runs" >&2
  exit 1
}

# Core mode zoom via repeated --send-key: C-= C-+ C-- C-- returns exactly to
# baseline, bounds clamp at 6 and 128, metrics/layout logs and PPM evidence.
CORE_BASE="$M7T3_DIR/core-base.ppm"
CORE_REVERT="$M7T3_DIR/core-revert.ppm"
CORE_MIN="$M7T3_DIR/core-min.ppm"
CORE_MAX="$M7T3_DIR/core-max.ppm"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --text "Zoom core test 0123" \
  --ppm "$CORE_BASE" --width 800 --height 400 \
  >"$M7T3_DIR/core-base.out" 2>"$M7T3_DIR/core-base.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T3 core baseline exited $rc" >&2
  cat "$M7T3_DIR/core-base.out" "$M7T3_DIR/core-base.err" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --text "Zoom core test 0123" \
  --send-key C-= --send-key C-+ --send-key C-- --send-key C-- \
  --ppm "$CORE_REVERT" --width 800 --height 400 \
  >"$M7T3_DIR/core-revert.out" 2>"$M7T3_DIR/core-revert.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T3 core zoom run exited $rc" >&2
  cat "$M7T3_DIR/core-revert.out" "$M7T3_DIR/core-revert.err" >&2 || true
  exit 1
}
cat >"$M7T3_DIR/core-revert.expect" <<'EOF'
info host_zoom size_px=17 offset=in delta=1 clamped=0
info host_zoom size_px=18 offset=in delta=1 clamped=0
info host_zoom size_px=17 offset=out delta=-1 clamped=0
info host_zoom size_px=16 offset=out delta=-1 clamped=0
EOF
sed -n 's/^\(info host_zoom size_px=[0-9]* offset=[a-z]* delta=-\?[0-9]* clamped=[0-9]\).*/\1/p' \
  "$M7T3_DIR/core-revert.out" >"$M7T3_DIR/core-revert.got"
if ! cmp -s "$M7T3_DIR/core-revert.expect" "$M7T3_DIR/core-revert.got"; then
  echo "test: M7-T3 core zoom sequence mismatch" >&2
  cat "$M7T3_DIR/core-revert.got" >&2 || true
  exit 1
fi
if ! cmp -s "$CORE_BASE" "$CORE_REVERT"; then
  echo "test: M7-T3 core zoom in/out did not revert PPM to baseline" >&2
  exit 1
fi
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --size 6 --text "Zoom core test 0123" \
  --send-key C-- --send-key C-- --ppm "$CORE_MIN" \
  --width 800 --height 400 >"$M7T3_DIR/core-min.out" 2>"$M7T3_DIR/core-min.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T3 core min clamp exited $rc" >&2
  cat "$M7T3_DIR/core-min.out" "$M7T3_DIR/core-min.err" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_zoom size_px=6 offset=out delta=-1 clamped=1 ' "$M7T3_DIR/core-min.out")" -eq 2 ] || {
  echo "test: M7-T3 core lower clamp mismatch" >&2
  grep '^info host_zoom ' "$M7T3_DIR/core-min.out" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 20 "$BIN" --exit-after-ready --size 128 --text "Zoom core test 0123" \
  --send-key C-= --send-key C-= --ppm "$CORE_MAX" \
  --width 800 --height 400 >"$M7T3_DIR/core-max.out" 2>"$M7T3_DIR/core-max.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: M7-T3 core max clamp exited $rc" >&2
  cat "$M7T3_DIR/core-max.out" "$M7T3_DIR/core-max.err" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_zoom size_px=128 offset=in delta=1 clamped=1 ' "$M7T3_DIR/core-max.out")" -eq 2 ] || {
  echo "test: M7-T3 core upper clamp mismatch" >&2
  grep '^info host_zoom ' "$M7T3_DIR/core-max.out" >&2 || true
  exit 1
}
check_ppm_ink "$CORE_BASE" 800 400 100
check_ppm_ink "$CORE_REVERT" 800 400 100
check_ppm_ink "$CORE_MIN" 800 400 100
check_ppm_ink "$CORE_MAX" 800 400 100

cat >"$M7T3_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M7T3_SOCK" --token-file "$M7T3_TOKEN" --role command \
  --session ses_m7t3_quit <"$M7T3_DIR/quit.jsonl" \
  >"$M7T3_DIR/quit.out" 2>"$M7T3_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: M7-T3 service quit exit want 0 got $rc" >&2
  cat "$M7T3_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$M7T3_SOCK" ] && [ ! -e "$M7T3_TOKEN" ] || {
  echo "test: M7-T3 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS M7-T3 host C-=/C-+/C-- font zoom service+core bounds/layout/revert under Weston"

