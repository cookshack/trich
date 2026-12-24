#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- pending key sequence display in the top bar ----------------
# While C-x/C-h/C-c/A-g/profile/Dir-s prefixes are unresolved the top bar
# shows the pending key token(s) in clean bracketed Trich status form, then
# clears immediately on resolution/cancel/focus/prompt/overlay changes.
# Covers script `key` steps, live rawkey modifier preservation, unbound
# shrug fallthrough, prompt/overlay precedence, PPM/no-stale-pixel evidence,
# core pending status logging, and token/absolute-path non-leak.
PD_DIR="$TMP/pending"
PD_RUNTIME="$PD_DIR/runtime"
PD_WORK="$PD_DIR/work"
PD_SOCK="$PD_RUNTIME/context.sock"
PD_TOKEN="$PD_RUNTIME/token"
PD_STEPS="$PD_DIR/steps"
PD_LIVE_STEPS="$PD_DIR/live-steps"
PD_CORE_STEPS="$PD_DIR/core-steps"
mkdir -p "$PD_RUNTIME" "$PD_WORK" "$PD_STEPS" "$PD_LIVE_STEPS" \
  "$PD_CORE_STEPS"
chmod 700 "$PD_RUNTIME"
printf 'edit\n' >"$PD_WORK/edit.txt"
printf 'alpha\n' >"$PD_WORK/a.txt"
printf 'beta\n' >"$PD_WORK/b.txt"
cat >"$PD_DIR/profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"Pending","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF
"$GO_WRAPPER" --service socket --runtime-dir "$PD_RUNTIME" \
  --work "$PD_WORK" --context-id ctx-host-pending --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$PD_DIR/svc.out" 2>"$PD_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PD_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: pending service exited early" >&2
    cat "$PD_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$PD_SOCK" ] || {
  echo "test: pending service socket missing" >&2
  cat "$PD_DIR/svc.err" >&2 || true
  exit 1
}
PD_TOKEN_VALUE=$(cat "$PD_TOKEN")

cat >"$PD_DIR/script.txt" <<'EOF'
open-file edit.txt 1 1
key C-x
key C-g
key C-x
key o
key C-h
key k
key Escape
key A-g
key l
key Escape
key C-x
key z
key A-g
key x
key C-x
key C-f
key C-h
key k
key Escape
command run buffers
key C-x
key Escape
key Escape
open-dir .
key s
key t
key C-x
key Escape
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$PD_SOCK" --token-file "$PD_TOKEN" --role edit \
  --work "$PD_WORK" --profile-config "$PD_DIR/profile.json" \
  --exit-after-ready --script "$PD_DIR/script.txt" \
  --ppm-step-dir "$PD_STEPS" --ppm "$PD_DIR/pending.ppm" \
  --width 800 --height 400 >"$PD_DIR/run.out" 2>"$PD_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: pending script host exited $rc" >&2
  cat "$PD_DIR/run.out" "$PD_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$PD_DIR/run.out"; then
  echo "test: pending script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$PD_DIR/run.out" >&2 || true
  exit 1
fi
node - "$PD_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
const shows = []
const clears = []
let pending = { statuses: [], pendings: [], keys: [] }
function blank() { return { statuses: [], pendings: [], keys: [] } }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info core pending=')) pending.pendings.push(line)
  else if (line.startsWith('key source=')) pending.keys.push(line)
  if (line.startsWith('info pending_sequence action=show ')) shows.push(line)
  if (line.startsWith('info pending_sequence action=clear ')) clears.push(line)
}
function fail(msg) { console.error('test: pending ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function status(n, re, desc) { has(step(n).statuses, re, 'step ' + n + ' ' + desc) }
function noStatus(n, re, desc) { none(step(n).statuses, re, 'step ' + n + ' ' + desc) }
function hasClear(n, seq, reason, desc) {
  const re = new RegExp('^info pending_sequence action=clear seq="' + seq + '" context=service reason=' + reason + '$')
  has(clears, re, desc)
}

// 2: C-x alone shows pending token and logs show/status.
status(2, /^info host_status text="status: edit\.txt .*\[C-x\]" theme=dark$/, 'C-x pending status')
has(step(2).pendings, /^info core pending=C-x$/, 'C-x pending core log')
has(shows, /^info pending_sequence action=show seq="C-x" context=service reason=prefix$/, 'C-x pending_sequence show log')
// 3: C-g cancels and clears the display; no stale token in status.
status(3, /^info host_status text="status: edit\.txt /, 'C-g restores clean status')
noStatus(3, /\[C-x\]/, 'C-g clears pending status')
hasClear(3, 'C-x', 'cancel', 'C-g pending clear log')
// 4-5: bound C-x o resolves and clears before the open-line edit result.
status(4, /\[C-x\]/, 'second C-x pending status')
noStatus(5, /\[C-x\]/, 'C-x o resolved clears pending')
hasClear(5, 'C-x', 'resolved', 'C-x o pending clear log')
// 6-7: C-h prefix then C-h k opens describe-key with no stale prefix.
status(6, /\[C-h\]/, 'C-h pending status')
has(step(7).statuses, /Host prompt \[describe-key\]/, 'C-h k opens describe-key')
noStatus(7, /\[C-h\]/, 'C-h k clears pending')
hasClear(7, 'C-h', 'resolved', 'C-h k pending clear log')
// 9-10: A-g prefix then A-g l opens goto-line prompt and clears.
status(9, /\[A-g\]/, 'A-g pending status')
has(step(10).statuses, /^info host_status text="status: edit\.txt /, 'A-g l goto-line status')
noStatus(10, /\[A-g\]/, 'A-g l clears pending')
hasClear(10, 'A-g', 'resolved', 'A-g l pending clear log')
// 12-13: unbound C-x z clears pending and shows the normal shrug instead.
status(12, /\[C-x\]/, 'C-x before unbound z')
has(step(13).statuses, /host_status text="¯/, 'C-x z shows shrug')
noStatus(13, /\[C-x\]/, 'C-x z no stuck pending')
hasClear(13, 'C-x', 'resolved', 'C-x z pending clear log')
// 14-15: unbound A-g x likewise.
status(14, /\[A-g\]/, 'A-g before unbound x')
has(step(15).statuses, /host_status text="¯/, 'A-g x shows shrug')
noStatus(15, /\[A-g\]/, 'A-g x no stuck pending')
// 17: C-x C-f prompt owns the bar and clears pending.
has(step(17).statuses, /Host prompt \[open-file\]/, 'C-x C-f opens prompt')
noStatus(17, /\[C-x\]/, 'C-x C-f prompt has no pending')
// 18: C-h typed while open-file prompt active is suppressed by prompt
// precedence, then 19 C-h k cancels open-file and opens describe-key.
status(18, /Host prompt \[open-file\]/, 'prompt owns bar while C-h pending')
noStatus(18, /\[C-h\]/, 'pending C-h hidden under prompt precedence')
hasClear(19, 'C-h', 'resolved', 'prompt C-h k pending clear')
has(step(19).statuses, /Host prompt \[describe-key\]/, 'prompt C-h k opens describe-key')
// 21-24: Buffers overlay precedence; C-x pending suppressed, Escape cancels
// pending first and second Escape closes overlay.
has(step(21).statuses, /^info host_status text="Buffers" theme=dark$/, 'Buffers overlay status')
status(22, /^info host_status text="Buffers" theme=dark$/, 'overlay owns bar while C-x pending')
noStatus(22, /\[C-x\]/, 'pending C-x hidden under overlay precedence')
hasClear(23, 'C-x', 'cancel', 'Escape clears pending under overlay')
has(step(24).statuses, /^info host_status text="status: edit\.txt .*" theme=dark$/, 'second Escape closes Buffers')
// 26-27: Dir s prefix shows [s], then s t resolves sort and clears.
status(26, /^info host_status text="status: Dir .*\[s\]" theme=dark$/, 'Dir s pending status')
has(step(26).pendings, /^info core pending=s$/, 'Dir s pending core log')
noStatus(27, /\[s\]/, 'Dir s t clears pending')
// 28-29: C-x in Dir cancels cleanly back to ordinary Dir status.
status(28, /\[C-x\]/, 'Dir C-x pending status')
noStatus(29, /\[C-x\]/, 'Dir C-x Escape clears pending')
console.log('  pending script key/precedence/shrug/cancel assertions PASS')
NODE

# PPM evidence: pending frame visibly differs from ordinary status; cancel
# restores identical pixels (no stale prefix), and Dir pending likewise.
check_ppm_ink "$PD_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$PD_STEPS/step-26.ppm" 800 400 100
if cmp -s "$PD_STEPS/step-01.ppm" "$PD_STEPS/step-02.ppm"; then
  echo "test: pending C-x did not visibly change the top bar frame" >&2
  exit 1
fi
if cmp -s "$PD_STEPS/step-01.ppm" "$PD_STEPS/step-03.ppm"; then
  : # identical is desired here
else
  echo "test: pending C-x cancel left stale pixels in frame" >&2
  exit 1
fi
if cmp -s "$PD_STEPS/step-25.ppm" "$PD_STEPS/step-26.ppm"; then
  echo "test: pending Dir s did not visibly change the top bar frame" >&2
  exit 1
fi
if cmp -s "$PD_STEPS/step-27.ppm" "$PD_STEPS/step-29.ppm"; then
  : # identical is desired after cancel back to same sorted Dir status
else
  echo "test: Dir pending C-x cancel left stale pixels in frame" >&2
  exit 1
fi

# Raw live key path: Ctrl+x pending stays displayed across releases and bare
# modifier presses, then C-x A-b resolves to Buffers and clears the prefix.
cat >"$PD_DIR/live.txt" <<'EOF'
open-file edit.txt 1 1
rawkey 29 down
rawkey 45 down
rawkey 45 up
rawkey 42 down
rawkey 42 up
rawkey 29 up
rawkey 56 down
rawkey 48 down
rawkey 48 up
rawkey 56 up
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$PD_SOCK" --token-file "$PD_TOKEN" --role edit \
  --work "$PD_WORK" --profile-config "$PD_DIR/profile.json" \
  --exit-after-ready --script "$PD_DIR/live.txt" \
  --ppm-step-dir "$PD_LIVE_STEPS" --ppm "$PD_DIR/live.ppm" \
  --width 800 --height 400 >"$PD_DIR/live.out" 2>"$PD_DIR/live.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: pending live host exited $rc" >&2
  cat "$PD_DIR/live.out" "$PD_DIR/live.err" >&2 || true
  exit 1
}
node - "$PD_DIR/live.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { statuses: [], keys: [], modifiers: [], buffers: [] }
function blank() { return { statuses: [], keys: [], modifiers: [], buffers: [] } }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('key source=wayland ')) pending.keys.push(line)
  else if (line.startsWith('info key_modifier ')) pending.modifiers.push(line)
  else if (line.startsWith('info buffers_open ')) pending.buffers.push(line)
}
function fail(msg) { console.error('test: pending live ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
has(step(2).keys, /^key source=wayland keycode=29 .*token=\(none\) modifier=1 pending=\(none\)$/, 'bare Ctrl press no token/pending')
has(step(3).keys, /^key source=wayland keycode=45 .*token=C-x .*pending=\(none\)$/, 'live C-x token')
has(step(3).statuses, /^info host_status text="status: edit\.txt .*\[C-x\]" theme=dark$/, 'live C-x pending visible')
for (const n of [4, 5, 6, 7, 8]) {
  has(step(n).statuses, /\[C-x\]/, 'pending preserved at step ' + n)
}
has(step(5).modifiers, /^info key_modifier keysym_name=Shift_L state=pressed pending=C-x preserved=1$/, 'Shift preserves pending display')
has(step(8).modifiers, /^info key_modifier keysym_name=Alt_L state=pressed pending=C-x preserved=1$/, 'Alt preserves pending display')
has(step(9).keys, /^key source=wayland keycode=48 .*token=A-b .*pending=C-x$/, 'live A-b completes C-x prefix')
has(step(9).buffers, /^info buffers_open .*source=key$/, 'live C-x A-b opens Buffers')
none(step(9).statuses, /\[C-x\]/, 'live resolution clears pending status')
has(step(9).statuses, /^info host_status text="Buffers" theme=dark$/, 'live resolution shows Buffers')
console.log('  pending live rawkey modifier/cancel-free resolution assertions PASS')
NODE
if cmp -s "$PD_LIVE_STEPS/step-01.ppm" "$PD_LIVE_STEPS/step-03.ppm"; then
  echo "test: live pending C-x did not visibly change top bar" >&2
  exit 1
fi
if cmp -s "$PD_LIVE_STEPS/step-01.ppm" "$PD_LIVE_STEPS/step-09.ppm"; then
  echo "test: live resolved frame did not change" >&2
  exit 1
fi
check_ppm_ink "$PD_LIVE_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$PD_LIVE_STEPS/step-09.ppm" 800 400 100

# Core (no-service) script path: pending prefix gets host_status log evidence
# and clears on cancel/unbound shrug.
cat >"$PD_DIR/core.txt" <<'EOF'
key C-x
key C-g
key A-g
key x
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --exit-after-ready --script "$PD_DIR/core.txt" \
  --ppm-step-dir "$PD_CORE_STEPS" --ppm "$PD_DIR/core.ppm" \
  --width 800 --height 400 >"$PD_DIR/core.out" 2>"$PD_DIR/core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: pending core host exited $rc" >&2
  cat "$PD_DIR/core.out" "$PD_DIR/core.err" >&2 || true
  exit 1
}
grep -q '^info host_status text="status: .*\[C-x\]" theme=dark$' "$PD_DIR/core.out" || {
  echo "test: pending core C-x status missing" >&2
  grep -E 'host_status|core pending|pending_sequence' "$PD_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=clear seq="C-x" context=core reason=cancel$' \
  "$PD_DIR/core.out" || {
  echo "test: pending core C-x cancel log missing" >&2
  grep -E 'pending_sequence|host_status' "$PD_DIR/core.out" >&2 || true
  exit 1
}
if grep -q '\[C-x\]' "$PD_DIR/core.out" && \
   grep -q '^info host_status text="status: .*\[C-x\]' "$PD_DIR/core.out"; then
  # Only the pending step itself may render [C-x]; later steps must not.
  [ "$(grep -c '^info host_status text="status: .*\[C-x\]' "$PD_DIR/core.out")" -eq 1 ] || {
    echo "test: core pending C-x left stale status" >&2
    grep 'host_status' "$PD_DIR/core.out" >&2 || true
    exit 1
  }
fi
check_ppm_ink "$PD_CORE_STEPS/step-01.ppm" 800 400 100

# Prompt/overlay precedence logs must not leak pending debug labels into
# visible status text and must never include tokens/absolute paths.
if grep -Eq '^info host_status text="[^"]*(pending=|key=|token=)' "$PD_DIR/run.out"; then
  echo "test: pending visible status leaked debug telemetry" >&2
  grep -E '^info host_status text="[^"]*(pending=|key=|token=)' "$PD_DIR/run.out" >&2 || true
  exit 1
fi
for f in "$PD_DIR"/run.out "$PD_DIR"/run.err "$PD_DIR"/live.out "$PD_DIR"/core.out \
         "$PD_DIR"/svc.out "$PD_DIR"/svc.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$PD_TOKEN_VALUE" "$f"; then
    echo "test: pending leaked capability token in $f" >&2
    exit 1
  fi
  case "$f" in
    *.err)
      if grep -Fq "$PD_WORK" "$f"; then
        echo "test: pending leaked absolute workspace path in stderr $f" >&2
        exit 1
      fi
      ;;
  esac
done
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$PD_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$PD_SOCK" --token-file "$PD_TOKEN" --role command \
  --session ses_pending_quit <"$PD_DIR/quit.jsonl" \
  >"$PD_DIR/quit.out" 2>"$PD_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: pending service quit rc=$rc" >&2; cat "$PD_DIR/svc.err" >&2 || true; exit 1; }
echo "test: PASS pending key sequence top-bar display (script/live/rawkey/modifier precedence/shrug/cancel/PPM/core/token)"

echo "test: ALL PASS"
