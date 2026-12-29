#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Focused startup latency + lazy/parallel cursor/gsettings benchmark:
# --exit-after-ready presents a frame without running cursor config/gsettings;
# gsettings size+theme queries run in parallel against one 1000ms deadline.
SL_DIR="$TMP/startup-latency"
SL_RUNTIME="$SL_DIR/runtime"
SL_WORK="$SL_DIR/work"
SL_HOME="$SL_DIR/home"
SL_SOCK="$SL_RUNTIME/context.sock"
SL_TOKEN="$SL_RUNTIME/token"
SL_THEMES="$SL_DIR/icons"
mkdir -p "$SL_RUNTIME" "$SL_WORK" "$SL_HOME/.config" "$SL_DIR/fakebin-delay"
chmod 700 "$SL_RUNTIME"
printf 'startup latency\n' >"$SL_WORK/a.txt"
node - "$SL_THEMES" <<'NODE'
const fs = require('fs')
const path = require('path')
const root = process.argv[2]
const dir = path.join(root, 'testcfg', 'cursors')
fs.mkdirSync(dir, { recursive: true })
function chunk(w, h, hx, hy) {
  const b = Buffer.alloc(36 + w * h * 4)
  let o = 0
  const wu = v => { b.writeUInt32LE(v >>> 0, o); o += 4 }
  wu(36); wu(0xfffd0002); wu(Math.max(w, h)); wu(1)
  wu(w); wu(h); wu(hx); wu(hy); wu(50)
  return b
}
const img = chunk(36, 36, 11, 11)
const head = Buffer.alloc(16 + 12)
head.write('Xcur', 0, 'ascii')
head.writeUInt32LE(16, 4)
head.writeUInt32LE(0x10000, 8)
head.writeUInt32LE(1, 12)
head.writeUInt32LE(0xfffd0002, 16)
head.writeUInt32LE(36, 20)
head.writeUInt32LE(28, 24)
const out = Buffer.concat([ head, img ])
for (const n of [ 'left_ptr', 'pointer', 'xterm' ])
  fs.writeFileSync(path.join(dir, n), out)
fs.writeFileSync(path.join(root, 'testcfg', 'index.theme'),
  '[Icon Theme]\nName=testcfg\n')
NODE
"$GO_WRAPPER" --service socket --runtime-dir "$SL_RUNTIME" \
  --work "$SL_WORK" --context-id ctx-host-startup --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$SL_DIR/svc.out" 2>"$SL_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SL_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$SL_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$SL_SOCK" ] || { cat "$SL_DIR/svc.err" >&2; exit 1; }

SL_READY=""
i=1
while [ "$i" -le 5 ]; do
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    HOME="$SL_HOME" XDG_CONFIG_HOME="$SL_HOME/.config" \
    XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
    XDG_CURRENT_DESKTOP= \
    timeout 30 "$BIN" --socket "$SL_SOCK" --token-file "$SL_TOKEN" --role edit \
    --exit-after-ready --width 800 --height 200 \
    >"$SL_DIR/ready-$i.out" 2>"$SL_DIR/ready-$i.err" || {
    echo "test: startup latency run $i host failed" >&2
    cat "$SL_DIR/ready-$i.out" "$SL_DIR/ready-$i.err" >&2 || true
    exit 1
  }
  for stage in libs_loaded display_connect fontconfig freetype shape \
               service_attach core_ready buffer_surface first_present ready; do
    require_stage "$SL_DIR/ready-$i.err" "$stage"
  done
  if grep -q '^info host_cursor_config ' "$SL_DIR/ready-$i.out"; then
    echo "test: startup exit-after-ready unexpectedly resolved cursor config" >&2
    exit 1
  fi
  ready_ms=$(sed -n 's/^stage ready ms=\([0-9.]*\) .*/\1/p' \
    "$SL_DIR/ready-$i.err" | head -n 1)
  SL_READY="$SL_READY$ready_ms
"
  i=$((i + 1))
done
SL_MEDIAN=$(printf '%s' "$SL_READY" | sed '/^$/d' | sort -n | awk '
  { a[NR] = $1 }
  END {
    if (NR % 2) print a[(NR + 1) / 2]
    else print (a[NR / 2] + a[NR / 2 + 1]) / 2
  }')
echo "  startup ready ms: $(printf '%s' "$SL_READY" | sed '/^$/d' | tr '\n' ' ')median=$SL_MEDIAN"
awk -v m="$SL_MEDIAN" 'BEGIN { exit !(m > 0 && m < 250) }' || {
  echo "test: startup ready median too slow (${SL_MEDIAN}ms >= 250ms)" >&2
  exit 1
}

# Delayed successful gsettings size+theme must complete in one overlapping
# delay (~200ms), not two sequential 200ms waits (~400ms).
cat >"$SL_DIR/fakebin-delay/gsettings" <<'EOF'
#!/bin/sh
sleep 0.2
case "$3" in
  cursor-size) printf '40\n' ;;
  cursor-theme) printf "'testcfg'\n" ;;
  *) exit 1 ;;
esac
EOF
chmod +x "$SL_DIR/fakebin-delay/gsettings"
cat >"$SL_DIR/probe.txt" <<'SCRIPT'
cursor-probe 100 12
SCRIPT
SL_DELAY_OUT="$SL_DIR/gsettings-delay.out"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  PATH="$SL_DIR/fakebin-delay:$PATH" DBUS_SESSION_BUS_ADDRESS=fake \
  HOME="$SL_HOME" XDG_CONFIG_HOME="$SL_HOME/.config" \
  XCURSOR_PATH="$SL_THEMES" \
  timeout 30 "$BIN" --socket "$SL_SOCK" --token-file "$SL_TOKEN" --role edit \
  --exit-after-ready --script "$SL_DIR/probe.txt" --width 800 --height 400 \
  >"$SL_DELAY_OUT" 2>"$SL_DIR/gsettings-delay.err" || {
  echo "test: gsettings parallel probe host failed" >&2
  cat "$SL_DELAY_OUT" "$SL_DIR/gsettings-delay.err" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default size=40 scale=1 .* size_source=gsettings theme_source=gsettings ' \
  "$SL_DELAY_OUT" || {
  echo "test: delayed gsettings cursor resolution wrong" >&2
  grep 'host_cursor' "$SL_DELAY_OUT" >&2 || true
  exit 1
}
grep -q '^info host_cursor_config .*gsettings_queries=2$' "$SL_DELAY_OUT" || {
  echo "test: delayed gsettings did not launch both queries" >&2
  grep 'host_cursor_config' "$SL_DELAY_OUT" >&2 || true
  exit 1
}
SL_GS_MS=$(sed -n 's/^info host_cursor_config ms=\([0-9.]*\) .*/\1/p' \
  "$SL_DELAY_OUT" | head -n 1)
echo "  cursor gsettings parallel ms=$SL_GS_MS"
awk -v m="$SL_GS_MS" 'BEGIN { exit !(m > 0 && m < 350) }' || {
  echo "test: gsettings size/theme queries not parallelized (${SL_GS_MS}ms)" >&2
  exit 1
}
if grep -Fq 'testcfg' "$SL_DELAY_OUT"; then
  echo "test: raw cursor theme value leaked in startup delay output" >&2
  exit 1
fi
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS startup latency/stage timings + lazy cursor/gsettings parallel bounded resolution"
