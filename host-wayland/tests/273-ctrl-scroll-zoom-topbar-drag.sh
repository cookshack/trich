#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 273. Ctrl+vertical wheel/touchpad zooms in/out (axis-ctrl script override and
# live xkb Ctrl), never scrolls, maps wheel-up/zoom-in and wheel-down/zoom-out,
# clamps at 6..128, and keeps plain axis scrolling. Topbar left press+drag calls
# xdg_toplevel_move past threshold, while a threshold-level click still opens
# A-x execute; controls and window-edge resize keep precedence.
Z_DIR="$TMP/ctrl-zoom-drag"
Z_WORK="$Z_DIR/work"
Z_RT="$Z_DIR/rt"
Z_STEPS="$Z_DIR/steps"
mkdir -p "$Z_WORK" "$Z_RT" "$Z_STEPS"
chmod 700 "$Z_RT"
i=1
while [ "$i" -le 120 ]; do
  printf 'alpha line %03d xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\n' "$i" \
    >>"$Z_WORK/alpha.txt"
  i=$((i + 1))
done

"$GO_WRAPPER" --service socket --runtime-dir "$Z_RT" --work "$Z_WORK" \
  --context-id ctx-host-ctrl-zoom-drag --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
  >"$Z_DIR/svc.out" 2>"$Z_DIR/svc.err" &
SVC_PID=$!
i=0
while { [ ! -S "$Z_RT/context.sock" ] || [ ! -f "$Z_RT/token" ]; } && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 273 service exited early" >&2
    cat "$Z_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$Z_RT/context.sock" ] && [ -f "$Z_RT/token" ] || {
  echo "test: 273 socket/token missing" >&2
  cat "$Z_DIR/svc.err" >&2 || true
  exit 1
}
Z_TOKEN=$(cat "$Z_RT/token")

cat >"$Z_DIR/main.txt" <<'EOF'
open-file alpha.txt 1 1
axis-source wheel
axis-ctrl vertical -15
axis-ctrl vertical -15
axis-ctrl vertical 15
axis-ctrl vertical 15
axis vertical 15
axis-ctrl vertical 15
axis-ctrl horizontal 15
axis-source finger
axis-ctrl vertical -8
axis-source wheel
key C-=
key C--
axis vertical 15
rawkey 29 down
axis vertical 15
rawkey 29 up
axis vertical -15
pointer-down 200 10
pointer-move 260 40
pointer-up 260 40
pointer-down 220 10
pointer-move 222 10
pointer-up 222 10
key Escape
pointer-down 260 10
pointer-move 280 10
pointer-leave
pointer-up 280 10
pointer-down 240 10
pointer-leave
pointer-up 240 10
pointer-down 300 10
pointer-up 300 10
key Escape
click-at 200 2
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$Z_RT/context.sock" --token-file "$Z_RT/token" --role edit \
  --exit-after-ready --script "$Z_DIR/main.txt" \
  --ppm-step-dir "$Z_STEPS" --ppm "$Z_DIR/main.ppm" \
  --width 800 --height 400 >"$Z_DIR/main.out" 2>"$Z_DIR/main.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 273 main host exited $rc" >&2
  cat "$Z_DIR/main.out" "$Z_DIR/main.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$Z_DIR/main.err" || {
  echo "test: 273 main not ready" >&2
  cat "$Z_DIR/main.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$Z_DIR/main.out"; then
  echo "test: 273 rejected script action" >&2
  grep 'response_ok=0' "$Z_DIR/main.out" >&2 || true
  exit 1
fi

node - "$Z_DIR/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+) command=(.*?) seq=/)
    steps.push({ idx: m ? Number(m[1]) : steps.length + 1, cmd: m ? m[2] : '', logs: pending })
    pending = []
  } else pending.push(line)
}
function fail(msg) { console.error('test: 273 ' + msg); process.exit(1) }
function step(cmd, nth = 0) {
  const hits = steps.filter(s => s.cmd === cmd)
  if (nth < 0) nth = hits.length + nth
  if (!hits[nth]) fail('missing step ' + cmd + ' nth=' + nth)
  return hits[nth]
}
function has(stepObj, re, desc) {
  if (!stepObj.logs.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(stepObj.logs.slice(-16)))
}
function none(stepObj, re, desc) {
  if (stepObj.logs.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(stepObj.logs.filter(l => re.test(l))))
}
function zoom(stepObj, size, clamped = 0) {
  const zs = stepObj.logs.filter(l => l.startsWith('info host_zoom '))
  if (zs.length !== 1) fail('step ' + stepObj.idx + ' expected 1 host_zoom got ' + JSON.stringify(zs))
  if (!new RegExp('host_zoom size_px=' + size + ' .*clamped=' + clamped + ' ').test(zs[0]))
    fail('step ' + stepObj.idx + ' zoom mismatch: ' + zs[0])
  return zs[0]
}
const z = n => step('axis-ctrl vertical -15', n)
const zo = n => step('axis-ctrl vertical 15', n)
// Ctrl+wheel up/down changes size and never emits view-scroll.
zoom(z(0), 17)
zoom(z(1), 18)
zoom(zo(0), 17)
zoom(zo(1), 16)
none(z(0), /op=view-scroll /, 'ctrl zoom up no scroll')
none(z(1), /op=view-scroll /, 'ctrl zoom up2 no scroll')
none(zo(0), /op=view-scroll /, 'ctrl zoom down no scroll')
none(zo(1), /op=view-scroll /, 'ctrl zoom down2 no scroll')
// Plain wheel still scrolls.
has(step('axis vertical 15', 0), /op=view-scroll /, 'plain wheel scroll')
// Ctrl wheel out after scroll zooms without scrolling again.
zoom(zo(2), 15)
none(zo(2), /op=view-scroll /, 'ctrl zoom after plain scroll no scroll')
// Ctrl+horizontal axis does not zoom.
const h = step('axis-ctrl horizontal 15')
if (h.logs.some(l => l.startsWith('info host_zoom '))) fail('ctrl horizontal zoomed')
// Touchpad fractional source zoom.
zoom(step('axis-ctrl vertical -8'), 16)
// Keyboard zoom still works at same path.
zoom(step('key C-='), 17)
zoom(step('key C--'), 16)
// Live xkb Ctrl: rawkey 29 (Ctrl_L) down + wheel up zooms; after release wheel
// up scrolls instead and does not zoom.
has(step('rawkey 29 down'), /^key source=wayland keycode=29 .*ctrl=1 .*token=\(none\) /, 'rawkey ctrl press')
zoom(step('axis vertical 15', 2), 15, 0)
none(step('axis vertical 15', 2), /op=view-scroll /, 'live ctrl wheel no scroll')
none(step('axis vertical -15'), /host_zoom /, 'released ctrl wheel no zoom')
has(step('axis vertical -15'), /op=view-scroll /, 'released ctrl wheel scrolls')
// Topbar drag moves window past threshold and never opens execute.
const d1 = step('pointer-down 200 10')
none(d1, /^info topbar_click /, 'topbar press defers click')
has(step('pointer-move 260 40'), /^info control=move source=pointer (serial=0|ok=0 reason=no_seat)$/, 'topbar drag move')
none(step('pointer-up 260 40'), /^info topbar_click /, 'topbar drag release no click')
has(step('pointer-up 260 40'), /^info control=move_end source=pointer serial=0$/, 'topbar drag end log')
// Small jitter below threshold still clicks (from the press point).
const c1 = step('pointer-up 222 10')
has(c1, /^info topbar_click action=execute source=pointer x=220 y=10$/, 'sub-threshold click')
has(c1, /^info execute_overlay active=1 kind=execute /, 'sub-threshold click opens execute')
none(step('pointer-move 222 10'), /^info control=move /, 'sub-threshold no move')
// Pointer leave cancels a moved drag and a still-pending press separately.
has(step('pointer-move 280 10'), /^info control=move source=pointer /, 'drag before leave')
const ml = step('pointer-leave', 0)
has(ml, /^info control=move_cancel source=pointer serial=0 reason=leave$/, 'leave cancels active move')
none(step('pointer-up 280 10'), /^info topbar_click /, 'cancelled move no click')
has(step('pointer-leave', 1), /^info topbar_press action=cancel source=pointer reason=leave$/, 'leave cancels pending press')
none(step('pointer-up 240 10'), /^info topbar_click /, 'cancelled press no click')
none(step('pointer-up 240 10'), /^info execute_overlay /, 'cancelled press no overlay')
// Topbar press/release without drag still opens execute.
has(step('pointer-up 300 10'), /^info topbar_click action=execute source=pointer x=300 y=10$/, 'topbar click after drag')
// Resize edge band keeps precedence over topbar press.
const edge = step('click-at 200 2')
has(edge, /^info resize edges=1 /, 'edge resize precedence')
none(edge, /^info topbar_click /, 'edge resize no topbar click')
none(edge, /^info control=move /, 'edge resize no window move')
console.log('  ctrl-scroll zoom + topbar drag assertions PASS')
NODE

check_ppm_ink "$Z_STEPS/step-01.ppm" 800 400 100
if cmp -s "$Z_STEPS/step-01.ppm" "$Z_STEPS/step-03.ppm"; then
  echo "test: 273 ctrl wheel zoom in did not change frame" >&2
  exit 1
fi
if ! cmp -s "$Z_STEPS/step-01.ppm" "$Z_STEPS/step-06.ppm"; then
  echo "test: 273 ctrl wheel zoom in/out did not revert frame" >&2
  exit 1
fi
if cmp -s "$Z_STEPS/step-06.ppm" "$Z_STEPS/step-07.ppm"; then
  echo "test: 273 plain wheel scroll did not change frame" >&2
  exit 1
fi

# Core-mode live xkb Ctrl path, ctrl-horizontal no-op, bounds clamps.
cat >"$Z_DIR/core.txt" <<'EOF'
axis-source wheel
rawkey 29 down
axis vertical -15
rawkey 29 up
axis vertical 15
axis-ctrl horizontal 15
axis-ctrl vertical -15
axis-ctrl vertical 15
axis-ctrl vertical 15
axis-ctrl vertical 15
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --size 6 --exit-after-ready --text "Zoom axis core test 0123" \
  --script "$Z_DIR/core.txt" --ppm "$Z_DIR/core.ppm" \
  --width 800 --height 400 >"$Z_DIR/core.out" 2>"$Z_DIR/core.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 273 core host exited $rc" >&2
  cat "$Z_DIR/core.out" "$Z_DIR/core.err" >&2 || true
  exit 1
fi
node - "$Z_DIR/core.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+) command=(.*?) seq=/)
    steps.push({ idx: m ? Number(m[1]) : steps.length + 1, cmd: m ? m[2] : '', logs: pending })
    pending = []
  } else pending.push(line)
}
function fail(msg) { console.error('test: 273 core ' + msg); process.exit(1) }
function step(cmd, nth = 0) {
  const hits = steps.filter(s => s.cmd === cmd)
  if (!hits[nth]) fail('missing step ' + cmd)
  return hits[nth]
}
function zoom(stepObj, size, clamped) {
  const zs = stepObj.logs.filter(l => l.startsWith('info host_zoom '))
  if (zs.length !== 1) fail('expected 1 zoom got ' + JSON.stringify(zs))
  if (!new RegExp('host_zoom size_px=' + size + ' .*clamped=' + clamped + ' ').test(zs[0]))
    fail('zoom mismatch ' + zs[0])
}
zoom(step('axis vertical -15', 0), 7, 0)
zoom(step('axis-ctrl vertical -15'), 8, 0)
zoom(step('axis-ctrl vertical 15', 0), 7, 0)
zoom(step('axis-ctrl vertical 15', 1), 6, 0)
// Already at 6: wheel-down stays 6 with clamped=1.
zoom(step('axis-ctrl vertical 15', 2), 6, 1)
console.log('  core live Ctrl + bounds assertions PASS')
NODE

[ "$(grep -c '^info host_zoom ' "$Z_DIR/core.out")" -eq 5 ] || {
  echo "test: 273 core unexpected zoom count" >&2
  grep '^info host_zoom ' "$Z_DIR/core.out" >&2 || true
  exit 1
}
if grep -Fq "$Z_TOKEN" "$Z_DIR"/*.out "$Z_DIR"/*.err "$Z_DIR"/svc.* "$Z_WORK"/* 2>/dev/null; then
  echo "test: 273 capability token leaked" >&2
  exit 1
fi

cat >"$Z_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$Z_RT/context.sock" --token-file "$Z_RT/token" \
  --role command --session ses_273_quit <"$Z_DIR/quit.jsonl" \
  >"$Z_DIR/quit.out" 2>"$Z_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 273 service quit exit want 0 got $rc" >&2
  cat "$Z_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS 273 Ctrl+scroll zoom + topbar drag window move under Weston"
