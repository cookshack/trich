#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 211. Editable shell/compile output end-line reveal: the trailing output
# footer is one extra content line after the final output line, and
# scroll/reveal clamping reserves that same row. Going to buffer end on a long
# output buffer keeps the point visible on the final line with the footer
# visible beneath it (no one-row off-view clamp).
C211_DIR="$TMP/out211"
C211_RT="$C211_DIR/runtime"
C211_WORK="$C211_DIR/work"
C211_SOCK="$C211_RT/context.sock"
C211_TOKEN="$C211_RT/token"
C211_STEPS="$C211_DIR/steps"
mkdir -p "$C211_RT" "$C211_WORK" "$C211_STEPS"
chmod 700 "$C211_RT"
printf 'alpha\n' >"$C211_WORK/a.txt"
printf '{"type":"server.connected","data":{}}\n' >"$C211_DIR/empty.events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$C211_RT" --work "$C211_WORK" \
  --context-id ctx-host-out211 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$C211_DIR/empty.events.jsonl" \
  >"$C211_DIR/svc.out" 2>"$C211_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C211_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 211 service exited early" >&2
    cat "$C211_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C211_SOCK" ] || {
  echo "test: 211 service socket missing" >&2
  cat "$C211_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$C211_DIR/script.txt" <<'EOF'
open-file a.txt 1 1
command run shell command in buffer
text seq 1 80
key Enter
shell-wait 5000
command run buffer end
assist status
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$C211_SOCK" --token-file "$C211_TOKEN" --role edit \
  --work "$C211_WORK" --windowed-view --no-syntax --exit-after-ready \
  --script "$C211_DIR/script.txt" --ppm "$C211_DIR/out.ppm" \
  --ppm-step-dir "$C211_STEPS" --width 800 --height 400 \
  >"$C211_DIR/out" 2>"$C211_DIR/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 211 host exited $rc" >&2
  cat "$C211_DIR/out" "$C211_DIR/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$C211_DIR/err" || {
  echo "test: 211 host missing ready stage" >&2
  cat "$C211_DIR/err" >&2 || true
  exit 1
}
node - "$C211_DIR/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 211 ' + m); process.exit(1) }
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const reveals = lines.filter(l => l.startsWith('info service_reveal kind=cursor ')).map(fields)
if (!reveals.length) fail('missing service_reveal cursor log')
const rv = reveals[reveals.length - 1]
const target = Number(rv.target), rows = Number(rv.rows), y = Number(rv.y)
if (!(target > 0 && rows > 1 && y > 0))
  fail('bad reveal fields: ' + JSON.stringify(rv))
const panes = lines.filter(l => l.startsWith('info service_pane ')).map(fields)
const pane = panes[panes.length - 1]
const first = Number(pane.first_line)
if (!(first <= target && target < first + rows))
  fail('buffer-end point hidden below output body: first_line=' + first +
    ' rows=' + rows + ' target=' + target + ' pane=' + JSON.stringify(pane))
if (first !== y)
  fail('service reveal clamp changed target y=' + y + ' to first_line=' + first)
const gutters = lines.filter(l => l.startsWith('info gutter surface=editable ')).map(fields)
const g = gutters[gutters.length - 1]
if (!g || Number(g.active_line) !== target)
  fail('output active_line mismatch: reveal target=' + target + ' gutter=' + JSON.stringify(g))
if (!g || Number(g.lines) <= target)
  fail('output line count mismatch: gutter=' + JSON.stringify(g))
const footer = lines.filter(l => l.startsWith('info host_output_footer ')).map(fields).pop()
if (!footer || footer.footer_visible !== '1')
  fail('output footer not visible during end reveal: ' + JSON.stringify(footer))
const scroll = lines.filter(l => l.startsWith('info window_request ') &&
  /op=view-scroll .*fields="pane":"pane-\d+","y":/.test(l)).pop()
if (!scroll) fail('missing absolute reveal view-scroll request')
console.log('  output editable end-line reveal/footer assertions PASS')
NODE
check_ppm_ink "$C211_DIR/out.ppm" 800 400 100
echo "test: PASS 211 output editable buffer end stays visible above footer"
