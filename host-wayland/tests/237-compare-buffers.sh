#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 236. GAP-02 native buffer comparison (Bred js/compare.mjs equivalent):
# compare buffers picker/selection, identical message, unified diff rendering
# with hunk/source mapping, e/Enter/goto command to A and B lines, o other-pane
# split, cancel/missing/non-text/empty cases, no source mutation, PPM/ink,
# logs/token/secret non-leak.
CMP_DIR="$TMP/compare236"
CMP_WORK="$CMP_DIR/work"
CMP_SECRET="CMP_SECRET_LINE_8f3a"
mkdir -p "$CMP_WORK"
printf 'alpha\nbeta %s\ngamma\ndelta\nepsilon\n' "$CMP_SECRET" >"$CMP_WORK/a.txt"
printf 'alpha\nBETA\ngamma\ndelta\nepsilon\n' >"$CMP_WORK/b.txt"
printf 'alpha\nbeta %s\ngamma\ndelta\nepsilon\n' "$CMP_SECRET" >"$CMP_WORK/same.txt"
: >"$CMP_WORK/empty.txt"

COMPARE_PIDS=""
cleanup_compare_services() {
  for p in $COMPARE_PIDS; do
    kill -TERM "$p" 2>/dev/null || true
    wait "$p" 2>/dev/null || true
  done
  COMPARE_PIDS=""
}

run_cmp_scenario() {
  name=$1
  script=$2
  shift 2
  d="$CMP_DIR/$name"
  rt="$d/runtime"
  sock="$rt/context.sock"
  tok="$rt/token"
  mkdir -p "$rt" "$d/steps"
  chmod 700 "$rt"
  "$GO_WRAPPER" --service socket --runtime-dir "$rt" --work "$CMP_WORK" \
    --context-id "ctx-host-cmp-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$d/svc.out" 2>"$d/svc.err" &
  svc_pid=$!
  COMPARE_PIDS="$COMPARE_PIDS $svc_pid"
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 250 ]; do
    if ! kill -0 "$svc_pid" 2>/dev/null; then
      echo "test: 237 service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$sock" ] || {
    echo "test: 237 service $name socket missing" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$sock" --token-file "$tok" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  kill -TERM "$svc_pid" 2>/dev/null || true
  wait "$svc_pid" 2>/dev/null || true
  if [ "$rc" -ne 0 ]; then
    echo "test: 237 host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    cat "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 237 host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$d/host.out"; then
    echo "test: 237 host $name had a failed script response" >&2
    grep 'script_step .*response_ok=0' "$d/host.out" >&2 || true
    cat "$d/host.out" >&2 || true
    exit 1
  fi
}

fail() { echo "test: 237 $1" >&2; exit 1; }
log_has() { grep -q -- "$2" "$1" || fail "$3 (missing: $2)"; }

cat >"$CMP_DIR/main.txt" <<'SCRIPT'
command list
open-file a.txt 1 1
open-file b.txt 1 1
open-file a.txt 1 1
command run compare buffers
buffers status
text b.t
buffers status
key Backspace
key Backspace
key Backspace
buffers select b.txt
buffers activate
compare status
compare cursor 0
key e
open-file a.txt 1 1
compare open a.txt b.txt
compare cursor 5
command run compare goto
compare open a.txt b.txt
compare cursor 6
key Enter
compare open a.txt b.txt
compare cursor 7
key e
compare open a.txt b.txt
compare cursor 0
key e
SCRIPT
run_cmp_scenario main "$CMP_DIR/main.txt" --theme dark
M_OUT="$CMP_DIR/main/host.out"
log_has "$M_OUT" 'name="compare buffers" key="" contexts=service .*modes=global' "compare buffers command missing"
log_has "$M_OUT" 'name="compare goto" key="e" contexts=service .*modes=compare' "compare goto command missing"
log_has "$M_OUT" 'name="compare goto other pane" key="o" contexts=service .*modes=compare' "compare goto other pane command missing"
log_has "$M_OUT" '^info host_compare action=picker_open ok=1 a_view="view-[0-9]*" a_name=".*a\.txt" ' "compare picker open missing"
log_has "$M_OUT" '^info buffers_open ok=1 .* prompt_mode=1 compare_mode=1 ' "compare picker buffers mode missing"
log_has "$M_OUT" '^info host_ui_text kind=buffers-prompt text="Compare .*a\.txt with" source=render' "compare picker prompt row missing"
log_has "$M_OUT" '^info host_compare action=open ok=1 identical=0 changed=1 view="view-[0-9]*" a_view="view-[0-9]*" b_view="view-[0-9]*" line_count=[0-9]* hunk_count=1 ' "compare diff open missing"
log_has "$M_OUT" '^info host_compare action=goto ok=1 changed=1 other=0 side=a line=2 target_view="view-[0-9]*" target="view-[0-9]*" response_ok=1 .* source=direct' "compare goto A command missing"
log_has "$M_OUT" '^info host_compare action=goto ok=1 changed=1 other=0 side=b line=2 target_view="view-[0-9]*" target="view-[0-9]*" response_ok=1 .* source=key' "compare goto B Enter missing"
log_has "$M_OUT" '^info host_compare action=goto ok=1 changed=1 other=0 side=b line=3 target_view="view-[0-9]*" target="view-[0-9]*" response_ok=1 .* source=key' "compare goto context B line 3 missing"
log_has "$M_OUT" '^info host_compare action=goto ok=1 changed=0 other=0 side=- line=0 target_view="" .*message="No change on this line" no_mutation=1 source=key' "compare goto header no-change missing"
log_has "$M_OUT" '^info host_compare_status active=1 kind=compare '

node - "$CMP_DIR/main/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, logs: pending }
      pending = []
    }
  } else pending.push(line)
}
function fail(msg) { console.error('test: 237 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function active(n, re, desc) { if (!re.test(step(n).line)) fail(desc + ': ' + step(n).line) }
// 1: command list includes compare commands.
one(step(1).logs, /name="compare buffers"/, 'compare buffers command list')
// 2-5: open files and open compare picker from a.txt.
active(5, /active_kind=builtin active_title="Buffers"/, 'compare picker not active')
one(step(5).logs, /info host_compare action=picker_open ok=1 .*a_name=".*a\.txt"/, 'picker open log')
// 6-12: filter typing in picker, selection b.txt, activate.
one(step(6).logs, /info buffers_status active=1 .*prompt_mode=1|compare/, 'picker status')
one(step(12).logs, /info buffers_select .* action=select source=script/, 'picker select log')
active(13, /active_kind=compare active_title="Compare: a\.txt ↔ b\.txt"/, 'picker activate did not open compare view')
one(step(13).logs, /info host_compare action=open ok=1 identical=0 changed=1 .*hunk_count=1 /, 'picker compare open')
// 13: compare cursor 0 status log.
one(step(15).logs, /info host_compare action=cursor/, 'compare cursor log')
// 14-15: header no change stays compare view.
active(16, /active_kind=compare active_title="Compare: a\.txt ↔ b\.txt"/, 'header goto changed view')
one(step(16).logs, /info host_compare action=goto ok=1 changed=0 .*message="No change on this line" no_mutation=1/, 'header no-change log')
// 16-21: reopen compare, goto A via command run.
active(20, /active_kind=editable active_title=".*a\.txt".*cursor_line=1/, 'goto A did not land at line 2')
one(step(20).logs, /info host_compare action=goto ok=1 changed=1 other=0 side=a line=2 /, 'goto A log')
// 20-22: goto B via Enter.
active(23, /active_kind=editable active_title=".*b\.txt".*cursor_line=1/, 'goto B Enter did not land at line 2')
one(step(23).logs, /info host_compare action=goto ok=1 changed=1 other=0 side=b line=2 /, 'goto B log')
// 23-25: context row goto B line 3 via e.
active(26, /active_kind=editable active_title=".*b\.txt".*cursor_line=2/, 'goto context did not land at B line 3')
one(step(26).logs, /info host_compare action=goto ok=1 changed=1 other=0 side=b line=3 /, 'goto context log')
console.log('  compare picker/diff/goto assertions PASS')
NODE

cat >"$CMP_DIR/other.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1
open-file a.txt 1 1
compare open a.txt b.txt
compare cursor 5
key o
SCRIPT
run_cmp_scenario other "$CMP_DIR/other.txt" --theme dark
O_OUT="$CMP_DIR/other/host.out"
log_has "$O_OUT" '^info host_compare action=goto ok=1 changed=1 other=1 side=a line=2 .*response_ok=1 .*source=key' "compare goto other pane missing"
grep -q 'service_layout .*panes=2' "$O_OUT" || fail "compare goto other pane did not split"
node - "$O_OUT" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
let lastStep = ''
for (const l of lines) if (l.startsWith('info script_step ')) lastStep = l
if (!/active_kind=editable active_title=".*a\.txt".*cursor_line=1/.test(lastStep))
  { console.error('test: 237 other pane focus wrong: ' + lastStep); process.exit(1) }
if (!/panes=2/.test(lastStep))
  { console.error('test: 237 other pane panes not 2: ' + lastStep); process.exit(1) }
console.log('  compare goto other pane assertions PASS')
NODE

cat >"$CMP_DIR/misc.txt" <<'SCRIPT'
open-file same.txt 1 1
open-file a.txt 1 1
command run compare buffers
key Escape
buffers status
command run compare buffers
buffers select same.txt
buffers activate
open-file empty.txt 1 1
compare open empty.txt a.txt
compare status
open-dir .
command run compare buffers
SCRIPT
run_cmp_scenario misc "$CMP_DIR/misc.txt" --theme dark
X_OUT="$CMP_DIR/misc/host.out"
log_has "$X_OUT" '^info host_compare action=picker_cancel ok=1 source=key' "compare picker cancel missing"
log_has "$X_OUT" '^info host_compare action=open ok=1 identical=1 changed=0 .*message="Compare: buffers are identical" no_mutation=1 source=script' "compare identical message missing"
log_has "$X_OUT" '^info host_compare action=open ok=1 identical=0 changed=1 .* hunk_count=1 ' "compare empty-vs-a diff missing"
log_has "$X_OUT" '^info host_compare action=picker_open ok=0 active=0 reason=not_text_buffer source=direct' "compare non-text picker refusal missing"
log_has "$X_OUT" 'Compare: not a text buffer' "compare non-text yell missing"
node - "$X_OUT" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = []
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, logs: pending }; pending = [] }
  } else pending.push(l)
}
function fail(msg) { console.error('test: 237 ' + msg); process.exit(1) }
function active(n, re, desc) { if (!steps[n] || !re.test(steps[n].line)) fail(desc + ': ' + (steps[n] ? steps[n].line : 'missing')) }
active(4, /active_kind=editable active_title=".*a\.txt"/, 'cancel did not return to a.txt')
active(8, /active_kind=editable active_title=".*a\.txt"/, 'identical compare switched away from a.txt')
active(10, /active_kind=compare active_title="Compare: empty\.txt ↔ a\.txt"/, 'empty compare view missing')
active(13, /active_kind=listing active_title="Dir /, 'non-text compare from Dir left Dir')
console.log('  compare cancel/identical/empty/non-text assertions PASS')
NODE

# PPM evidence: compare view renders non-empty pixels distinct from source.
[ -s "$CMP_DIR/main/steps/step-12.ppm" ] || fail "compare PPM step-12 missing"
check_ppm_ink "$CMP_DIR/main/steps/step-12.ppm" 800 400 100
if cmp -s "$CMP_DIR/main/steps/step-02.ppm" "$CMP_DIR/main/steps/step-12.ppm"; then
  fail "compare PPM did not change from source buffer"
fi

# Source buffers are never mutated by compare open/goto.
printf 'alpha\nbeta %s\ngamma\ndelta\nepsilon\n' "$CMP_SECRET" >"$CMP_DIR/expect-a"
printf 'alpha\nBETA\ngamma\ndelta\nepsilon\n' >"$CMP_DIR/expect-b"
cmp -s "$CMP_WORK/a.txt" "$CMP_DIR/expect-a" || fail "compare mutated a.txt"
cmp -s "$CMP_WORK/b.txt" "$CMP_DIR/expect-b" || fail "compare mutated b.txt"
cmp -s "$CMP_WORK/same.txt" "$CMP_DIR/expect-a" || fail "compare mutated same.txt"

# Logs/token/content non-leak across all scenarios.
for d in "$CMP_DIR/main" "$CMP_DIR/other" "$CMP_DIR/misc"; do
  if grep -av '^info service_text=' "$d/host.out" | grep -Fq "$CMP_SECRET"; then
    fail "source content leaked into host logs ($d)"
  fi
  if grep -Fq "$CMP_SECRET" "$d/host.err" "$d/svc.out" "$d/svc.err"; then
    fail "source content leaked into logs ($d)"
  fi
  if [ -f "$d/runtime/token" ]; then
    secret=$(cat "$d/runtime/token")
    if grep -Fq "$secret" "$d/host.out" "$d/host.err" "$d/final.ppm" \
        "$d/svc.out" "$d/svc.err"; then
      fail "capability token leaked ($d)"
    fi
  fi
done

cleanup_compare_services
echo "test: PASS 237 compare buffers (picker/diff/goto/other pane/identical/cancel/empty/non-text)"
