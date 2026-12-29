#!/bin/sh
# weight: 3000
set -eu

. "$(dirname "$0")/lib.sh"

# 236. GAP-09 native Cuts/kill-list view: shared service kill ring newest-first
# listing, open/reuse/refresh/bury, Enter and click insertion into the target
# editable buffer without mutating the ring, Missing cut on empty/absent
# selection, C-c C-r binding, logs/PPM and token/secret non-leak.

CUTS_DIR="$TMP/cuts236"
CUTS_WORK="$CUTS_DIR/work"
SECRET="CUTS_FILE_SECRET_236"
mkdir -p "$CUTS_WORK"
printf 'alpha one\n' >"$CUTS_WORK/a.txt"
printf 'beta two\n' >"$CUTS_WORK/b.txt"
printf 'target %s\n' "$SECRET" >"$CUTS_WORK/c.txt"
printf 'four\n' >"$CUTS_WORK/d.txt"
printf 'empty target\n' >"$CUTS_WORK/e.txt"
printf 'gamma three\n' >"$CUTS_WORK/f.txt"
printf 'five\n' >"$CUTS_WORK/g.txt"
printf 'six\n' >"$CUTS_WORK/h.txt"

fail() { echo "test: 238 cuts $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }
not_fixed() { if grep -qF -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

start_service() {
  name=$1
  d="$CUTS_DIR/$name"
  mkdir -p "$d/runtime" "$d/steps"
  chmod 700 "$d/runtime"
  "$GO_WRAPPER" --service socket --runtime-dir "$d/runtime" \
    --work "$CUTS_WORK" --context-id "ctx-236-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    >"$d/svc.out" 2>"$d/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 238 service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 238 service $name socket missing" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
}

stop_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_host() {
  name=$1
  script=$2
  shift 2
  d="$CUTS_DIR/$name"
  start_service "$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
    --socket "$d/runtime/context.sock" --token-file "$d/runtime/token" \
    --role edit --exit-after-ready --script "$script" \
    --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  stop_service
  if [ "$rc" -ne 0 ]; then
    echo "test: 238 host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 238 host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$d/host.out"; then
    echo "test: 238 host $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$d/host.out" >&2 || true
    exit 1
  fi
}

run_core() {
  name=$1
  script=$2
  d="$CUTS_DIR/$name"
  mkdir -p "$d/steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${WL_DISPLAY:-wayland-test}" \
    timeout 55 "$BIN" --exit-after-ready --text "core alpha" \
    --script "$script" --ppm "$d/final.ppm" \
    --width 800 --height 400 --no-syntax \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 238 core host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 238 core host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

cat >"$CUTS_DIR/main.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-k
open-file b.txt 1 1
key C-a
key C-k
open-file c.txt 1 1
key C-c
key C-r
cuts status
command list
command run cuts
cuts status
key g
cuts status
key Down
key Up
key Enter
key C-x C-s
open-file d.txt 1 1
key C-c C-r
cuts status
click-at 120 65
key C-x C-s
open-file h.txt 1 1
key C-y
key C-x C-s
open-file f.txt 1 1
key C-k
open-file g.txt 1 1
key C-c C-r
cuts status
key g
cuts status
cuts list
key Enter
key C-x C-s
SCRIPT
run_host main "$CUTS_DIR/main.txt" --theme dark

M="$CUTS_DIR/main/host.out"
# Open/reuse/refresh/status logging (never cut contents).
has_re "$M" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 truncated=0 source=key no_mutation=1$' "C-c C-r opens Cuts newest-first"
has_re "$M" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=1 reused=1 refreshed=1 truncated=0 source=direct no_mutation=1$' "cuts command reuses/refreshes view"
has_re "$M" '^info cuts_status active=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=1 truncated=0 source=script$' "cuts status after reuse"
has_re "$M" '^info cuts_item index=0 bytes=8 truncated=0$' "newest cut metadata"
has_re "$M" '^info cuts_item index=1 bytes=9 truncated=0$' "older cut metadata"
has_re "$M" '^info cuts_refresh ok=1 pane=pane-[0-9]+ mode_key=cuts count=2 total_bytes=17 selection=0 scroll=0 rows=[0-9]+ generation=2 truncated=0 source=key no_mutation=1$' "g refreshes Cuts"
has_re "$M" '^info cuts_select action=select ok=1 index=1 old=0 count=2 scroll=0 source=key no_mutation=1$' "Down selects second cut"
has_re "$M" '^info cuts_select action=select ok=1 index=0 old=1 count=2 scroll=0 source=key no_mutation=1$' "Up selects first cut"
has_re "$M" '^info cuts_close action=bury pane=pane-[0-9]+ mode_key=cuts count=2 selection=0 scroll=0 generation=2 source=key$' "Enter buries Cuts after insert"
has_re "$M" '^info cuts_insert action=insert ok=1 index=0 bytes=8 source=key focus=[^ ]+ seq=[0-9]+ code= result=ok no_mutation=0$' "Enter inserts selected cut"
has_re "$M" '^info cuts_insert action=insert ok=1 index=1 bytes=9 source=pointer focus=[^ ]+ seq=[0-9]+ code= result=ok no_mutation=0$' "click inserts clicked cut"
has_re "$M" '^info cuts_select action=select ok=1 index=1 old=0 count=2 scroll=0 source=pointer no_mutation=1$' "click selects clicked row"
has_re "$M" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=3 total_bytes=28 selection=0 scroll=0 rows=[0-9]+ generation=[0-9]+ reused=1 refreshed=0 truncated=0 source=key no_mutation=1$' "reopen after new cut newest-first"
has_re "$M" '^info cuts_refresh ok=1 pane=pane-[0-9]+ mode_key=cuts count=3 total_bytes=28 selection=0 scroll=0 rows=[0-9]+ generation=[0-9]+ truncated=0 source=key no_mutation=1$' "g refreshes after new cut"
has_re "$M" '^info cuts_item index=0 bytes=11 truncated=0$' "newest cut item after refresh"
[ "$(cat "$CUTS_WORK/c.txt")" = "beta twotarget $SECRET" ] || fail "Enter insert target mismatch: $(cat "$CUTS_WORK/c.txt")"
[ "$(cat "$CUTS_WORK/d.txt")" = "alpha onefour" ] || fail "click insert target mismatch: $(cat "$CUTS_WORK/d.txt")"
[ "$(cat "$CUTS_WORK/h.txt")" = "beta twosix" ] || fail "yank head changed after Cuts inserts: $(cat "$CUTS_WORK/h.txt")"
[ "$(cat "$CUTS_WORK/g.txt")" = "gamma threefive" ] || fail "refresh/new cut insert mismatch: $(cat "$CUTS_WORK/g.txt")"
[ -s "$CUTS_DIR/main/final.ppm" ] || fail "main PPM missing"
check_ppm_ink "$CUTS_DIR/main/final.ppm" 800 400 100
[ -s "$CUTS_DIR/main/steps/step-08.ppm" ] || fail "cuts open step PPM missing"
check_ppm_ink "$CUTS_DIR/main/steps/step-08.ppm" 800 400 100

# Empty Cuts/missing selection/cancel: open empty cuts, Enter and command run
# insert cut report Missing cut without burying or mutating target, Escape
# closes the view, and select out-of-range is a safe no-op.
cat >"$CUTS_DIR/empty.txt" <<'SCRIPT'
open-file e.txt 1 1
command run insert cut
key C-c C-r
cuts status
command run insert cut
key Enter
cuts status
cuts select 99
key Escape
cuts status
key Escape
SCRIPT
run_host empty "$CUTS_DIR/empty.txt"
E="$CUTS_DIR/empty/host.out"
has_re "$E" '^info host_command kind=execute command="insert cut" source=direct context=service ok=0 result=context_mismatch' "insert cut outside Cuts context mismatch"
has_re "$E" '^info cuts_open ok=1 active=1 pane=pane-[0-9]+ mode_key=cuts count=0 total_bytes=0 selection=-1 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 truncated=0 source=key no_mutation=1$' "Cuts opens empty"
has_re "$E" '^info cuts_status active=1 pane=pane-[0-9]+ mode_key=cuts count=0 total_bytes=0 selection=-1 scroll=0 rows=[0-9]+ generation=0 truncated=0 source=script$' "empty Cuts status"
has_re "$E" '^info host_yell source=direct .* text="Missing cut"$' "empty command reports Missing cut"
has_re "$E" '^info cuts_insert action=insert ok=0 index=-1 bytes=0 result=noop reason=missing_cut count=0 source=direct no_mutation=1$' "empty command missing cut log"
has_re "$E" '^info host_yell source=key .* text="Missing cut"$' "empty Enter reports Missing cut"
has_re "$E" '^info cuts_insert action=insert ok=0 index=-1 bytes=0 result=noop reason=missing_cut count=0 source=key no_mutation=1$' "empty Enter missing cut log"
has_re "$E" '^info cuts_select action=select ok=0 index=99 old=-1 count=0 reason=out_of_range source=script no_mutation=1$' "select out of range no-op"
has_re "$E" '^info cuts_close action=close pane=pane-[0-9]+ mode_key=cuts count=0 selection=-1 scroll=0 generation=0 source=key$' "Escape closes Cuts"
has_re "$E" '^info cuts_status active=0 pane= mode_key=cuts count=0 total_bytes=0 selection=-1 scroll=0 rows=[0-9]+ generation=0 source=script$' "closed Cuts status"
[ "$(cat "$CUTS_WORK/e.txt")" = "empty target" ] || fail "missing cut mutated target"

cat >"$CUTS_DIR/core.txt" <<'SCRIPT'
key C-k
key C-c C-r
cuts status
cuts list
key g
key Enter
SCRIPT
run_core core "$CUTS_DIR/core.txt"
C="$CUTS_DIR/core/host.out"
has_re "$C" '^info cuts_open ok=1 active=1 pane=- mode_key=cuts count=1 total_bytes=10 selection=0 scroll=0 rows=[0-9]+ generation=0 reused=0 refreshed=0 truncated=0 source=key no_mutation=1$' "core Cuts opens with kill ring"
has_re "$C" '^info cuts_refresh ok=1 pane=- mode_key=cuts count=1 total_bytes=10 selection=0 scroll=0 rows=[0-9]+ generation=1 truncated=0 source=key no_mutation=1$' "core g refreshes Cuts"
has_re "$C" '^info cuts_insert action=insert ok=1 index=0 bytes=10 source=key result=ok no_mutation=0$' "core Enter inserts cut"
has_re "$C" '^info core input=command command="insert" ok=1 .*' "core insert applied via slice command"
[ -s "$CUTS_DIR/core/final.ppm" ] || fail "core PPM missing"
check_ppm_ink "$CUTS_DIR/core/final.ppm" 800 400 100

# Service ops on main scenario are bounded to open-file/cuts/apply(insert-cut)
# + save; no Cuts open/refresh/select mutates context seq via service ops.
node - "$M" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const ops = []
for (const line of lines) {
  if (!line.startsWith('info window_request ')) continue
  const m = line.match(/ op=([^ ]+) /)
  ops.push(m ? m[1] : '')
}
const allowed = new Set(['open-file', 'cuts', 'insert-cut', 'save'])
const bad = ops.filter(op => !allowed.has(op))
if (bad.length) {
  console.error('test: 238 unexpected service ops: ' + JSON.stringify(bad))
  process.exit(1)
}
if (ops.filter(op => op === 'cuts').length < 3) {
  console.error('test: 238 cuts list fetch missing: ' + JSON.stringify(ops))
  process.exit(1)
}
if (ops.filter(op => op === 'insert-cut').length !== 3) {
  console.error('test: 238 insert-cut count mismatch: ' + JSON.stringify(ops))
  process.exit(1)
}
NODE

# Command registry keybindings and profile surface.
has_re "$M" 'name="cuts" key="C-c C-r" contexts=service,core .*modes=global' "cuts command registry entry"
has_re "$M" 'name="insert cut" key="Enter" contexts=service,core .*modes=cuts' "insert cut command registry entry"

# No cut text in Cuts-specific logs, no service token/secret in logs/frames.
if grep -E '^info (cuts_|cuts |service_cuts|host_command .*(cuts|insert cut))' "$M" |
   grep -Eq -- 'alpha one|beta two'; then
  fail "cut content leaked into Cuts log lines"
fi
if grep -E '^info (cuts_|cuts |service_cuts|host_command .*(cuts|insert cut))' "$E" |
   grep -Fq -- "$SECRET"; then
  fail "secret leaked into Cuts log lines"
fi
for rtok in "$CUTS_DIR/main/runtime/token" "$CUTS_DIR/empty/runtime/token"; do
  [ -f "$rtok" ] || continue
  secret=$(cat "$rtok")
  for f in "$CUTS_DIR/main/host.out" "$CUTS_DIR/main/host.err" \
           "$CUTS_DIR/main/final.ppm" "$CUTS_DIR/main/steps/step-08.ppm" \
           "$CUTS_DIR/empty/host.out" "$CUTS_DIR/empty/host.err"; do
    [ -f "$f" ] || continue
    if grep -aFq -- "$secret" "$f"; then
      fail "token leaked into $f"
    fi
  done
done
if grep -aFq -- "$SECRET" "$CUTS_DIR/main/final.ppm" ||
   grep -aFq -- "$SECRET" "$CUTS_DIR/main/steps/step-08.ppm"; then
  fail "file secret leaked into Cuts PPM"
fi
