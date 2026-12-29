#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Pointer cursor kind selection + theme sizing/scale probes:
# window controls (incl. restart), scrollbar, clickable tabs, Dir cells,
# Options rows/details, editable text vs gutter/default, additive
# info host_cursor probe logs, XCURSOR_SIZE, and raster theme effective scale.
CUR_DIR="$TMP/cursor"
CUR_RUNTIME="$CUR_DIR/runtime"
CUR_WORK="$CUR_DIR/work"
CUR_SOCK="$CUR_RUNTIME/context.sock"
CUR_TOKEN="$CUR_RUNTIME/token"
CUR_THEME_ROOT="$CUR_DIR/icons"
CUR_HOME="$CUR_DIR/home"
mkdir -p "$CUR_RUNTIME" "$CUR_WORK" "$CUR_HOME/.config"
chmod 700 "$CUR_RUNTIME"
printf 'alpha\nbeta\ngamma\n' >"$CUR_WORK/a.txt"
i=1
while [ "$i" -le 80 ]; do
  printf 'scroll line %02d\n' "$i" >>"$CUR_WORK/long.txt"
  i=$((i + 1))
done
"$GO_WRAPPER" --service socket --runtime-dir "$CUR_RUNTIME" \
  --work "$CUR_WORK" --context-id ctx-host-cursor --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$CUR_DIR/svc.out" 2>"$CUR_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CUR_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$CUR_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$CUR_SOCK" ] || { cat "$CUR_DIR/svc.err" >&2; exit 1; }
cat >"$CUR_DIR/probe.txt" <<'SCRIPT'
cursor-probe 100 12
SCRIPT
run_cursor_host() {
  cursor_run_name=$1
  cursor_run_script=$2
  cursor_run_display=$3
  shift 3
  set +e
  env XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="$cursor_run_display" \
    HOME="$CUR_HOME" XDG_CONFIG_HOME="$CUR_HOME/.config" \
    XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
    XDG_CURRENT_DESKTOP= "$@" \
    timeout 30 "$BIN" --socket "$CUR_SOCK" --token-file "$CUR_TOKEN" --role edit \
    --exit-after-ready --script "$cursor_run_script" --width 800 --height 400 \
    >"$CUR_DIR/$cursor_run_name.out" 2>"$CUR_DIR/$cursor_run_name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: cursor $cursor_run_name host rc=$rc" >&2
    cat "$CUR_DIR/$cursor_run_name.out" "$CUR_DIR/$cursor_run_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$CUR_DIR/$cursor_run_name.out"; then
    echo "test: cursor $cursor_run_name script rejected an action" >&2
    grep 'script_step .*response_ok=0' "$CUR_DIR/$cursor_run_name.out" >&2 || true
    exit 1
  fi
}
cat >"$CUR_DIR/script.txt" <<'SCRIPT'
# Body/content probes include the pane top modeline/header row at content_top
# (no area tab bar; full-height panes start at y=19).
open-file a.txt 1 1
cursor-probe 100 50
cursor-probe 10 50
open-file long.txt 1 1
cursor-probe 30 28
cursor-probe 785 200
open-dir .
cursor-probe 25 60
cursor-probe 600 60
options open
cursor-probe 100 64
cursor-probe 100 45
options close
cursor-probe 708 12
cursor-probe 100 12
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XCURSOR_SIZE=24 \
  HOME="$CUR_HOME" XDG_CONFIG_HOME="$CUR_HOME/.config" \
  DBUS_SESSION_BUS_ADDRESS= XDG_CURRENT_DESKTOP= \
  timeout 35 "$BIN" --socket "$CUR_SOCK" --token-file "$CUR_TOKEN" --role edit \
  --exit-after-ready --script "$CUR_DIR/script.txt" --width 800 --height 400 \
  >"$CUR_DIR/run.out" 2>"$CUR_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: cursor probe host rc=$rc" >&2
  cat "$CUR_DIR/run.out" "$CUR_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$CUR_DIR/run.out"; then
  echo "test: cursor probe script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CUR_DIR/run.out" >&2 || true
  exit 1
fi
node - "$CUR_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const probes = lines.filter(l => l.startsWith('info host_cursor ') &&
  / source=probe /.test(l))
const want = [ 'text', 'default', 'pointer', 'pointer', 'pointer', 'pointer',
               'pointer', 'default', 'pointer', 'default' ]
if (probes.length !== want.length) {
  console.error('test: cursor probe count ' + probes.length + ' want ' + want.length)
  console.error(probes.join('\n'))
  process.exit(1)
}
for (let i = 0; i < want.length; i++) {
  const l = probes[i]
  if (!new RegExp('^info host_cursor kind=' + want[i] + ' size=24 scale=1 ').test(l)) {
    console.error('test: cursor probe ' + i + ' want kind=' + want[i] + ' got ' + l)
    process.exit(1)
  }
}
console.log('  cursor probe kinds PASS')
NODE
cat >"$CUR_DIR/size32.txt" <<'SCRIPT'
cursor-probe 100 12
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XCURSOR_SIZE=32 \
  HOME="$CUR_HOME" XDG_CONFIG_HOME="$CUR_HOME/.config" \
  DBUS_SESSION_BUS_ADDRESS= XDG_CURRENT_DESKTOP= \
  timeout 30 "$BIN" --socket "$CUR_SOCK" --token-file "$CUR_TOKEN" --role edit \
  --exit-after-ready --script "$CUR_DIR/size32.txt" --width 800 --height 400 \
  >"$CUR_DIR/size32.out" 2>"$CUR_DIR/size32.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: cursor size32 host rc=$rc" >&2
  cat "$CUR_DIR/size32.out" "$CUR_DIR/size32.err" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default size=32 scale=1 ' "$CUR_DIR/size32.out" || {
  echo "test: XCURSOR_SIZE=32 not honored by host_cursor" >&2
  grep 'host_cursor' "$CUR_DIR/size32.out" >&2 || true
  exit 1
}

# Craft Xcursor themes covering single-size, multi-size, small and odd-size
# raster images for effective scale / viewporter checks.
node - "$CUR_THEME_ROOT" <<'NODE'
const fs = require('fs')
const path = require('path')
const root = process.argv[2]
function chunk(w, h, hx, hy) {
  const b = Buffer.alloc(36 + w * h * 4)
  let o = 0
  const wu = v => { b.writeUInt32LE(v >>> 0, o); o += 4 }
  wu(36); wu(0xfffd0002); wu(Math.max(w, h)); wu(1)
  wu(w); wu(h); wu(hx); wu(hy); wu(50)
  return b
}
function xcursor(sizes) {
  const chunks = sizes.map(s => chunk(s[0], s[1], s[2], s[3]))
  const head = Buffer.alloc(16 + 12 * sizes.length)
  head.write('Xcur', 0, 'ascii')
  head.writeUInt32LE(16, 4)
  head.writeUInt32LE(0x10000, 8)
  head.writeUInt32LE(sizes.length, 12)
  let pos = head.length
  sizes.forEach((s, i) => {
    head.writeUInt32LE(0xfffd0002, 16 + 12 * i)
    head.writeUInt32LE(Math.max(s[0], s[1]), 20 + 12 * i)
    head.writeUInt32LE(pos, 24 + 12 * i)
    pos += chunks[i].length
  })
  return Buffer.concat([ head, ...chunks ])
}
function writeTheme(name, sizes) {
  const dir = path.join(root, name, 'cursors')
  fs.mkdirSync(dir, { recursive: true })
  const out = xcursor(sizes)
  for (const n of [ 'left_ptr', 'pointer', 'hand2', 'xterm' ])
    fs.writeFileSync(path.join(dir, n), out)
  fs.writeFileSync(path.join(root, name, 'index.theme'),
    '[Icon Theme]\nName=' + name + '\n')
}
writeTheme('testraster', [ [ 24, 24, 4, 4 ] ])
writeTheme('testmulti', [
  [ 24, 24, 4, 4 ], [ 48, 48, 8, 8 ], [ 72, 72, 12, 12 ],
])
writeTheme('testsmall', [ [ 16, 16, 2, 2 ] ])
writeTheme('testcfg', [ [ 36, 36, 11, 11 ] ])
NODE
# Desktop cursor size/theme resolution: env first, then common user config
# files, then bounded gsettings fallback; never log raw values.
CUR_HOME_GTK="$CUR_DIR/home-gtk"
mkdir -p "$CUR_HOME_GTK/.config/gtk-3.0"
cat >"$CUR_HOME_GTK/.config/gtk-3.0/settings.ini" <<'EOF'
[Settings]
gtk-cursor-theme-name=testcfg
gtk-cursor-theme-size=36
EOF
run_cursor_host cfg-gtk3 "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_HOME_GTK" XDG_CONFIG_HOME="$CUR_HOME_GTK/.config" \
  XCURSOR_PATH="$CUR_THEME_ROOT"
grep -q '^info host_cursor kind=default size=36 scale=1 buffer_scale=1 image=36x36 logical=36x36 hotspot=11,11 size_source=gtk3 theme_source=gtk3 viewport=0 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/cfg-gtk3.out" || {
  echo "test: GTK3 cursor size/theme config not honored" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-gtk3.out" >&2 || true
  exit 1
}

CUR_HOME_GTK4="$CUR_DIR/home-gtk4"
mkdir -p "$CUR_HOME_GTK4/.config/gtk-4.0"
cat >"$CUR_HOME_GTK4/.config/gtk-4.0/settings.ini" <<'EOF'
[Settings]
gtk-cursor-theme-size=36
gtk-cursor-theme-name=testcfg
EOF
run_cursor_host cfg-gtk4 "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_HOME_GTK4" XDG_CONFIG_HOME="$CUR_HOME_GTK4/.config" \
  XCURSOR_PATH="$CUR_THEME_ROOT"
grep -q '^info host_cursor kind=default size=36 scale=1 .* size_source=gtk4 theme_source=gtk4 ' \
  "$CUR_DIR/cfg-gtk4.out" || {
  echo "test: GTK4 cursor size/theme config not honored" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-gtk4.out" >&2 || true
  exit 1
}

CUR_HOME_XS="$CUR_DIR/home-xsettingsd"
mkdir -p "$CUR_HOME_XS/.config/xsettingsd"
cat >"$CUR_HOME_XS/.config/xsettingsd/xsettingsd.conf" <<'EOF'
Gtk/CursorThemeName "testcfg"
Gtk/CursorThemeSize 36
EOF
run_cursor_host cfg-xsettingsd "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_HOME_XS" XDG_CONFIG_HOME="$CUR_HOME_XS/.config" \
  XCURSOR_PATH="$CUR_THEME_ROOT"
grep -q '^info host_cursor kind=default size=36 scale=1 .* size_source=xsettingsd theme_source=xsettingsd ' \
  "$CUR_DIR/cfg-xsettingsd.out" || {
  echo "test: xsettingsd cursor size/theme config not honored" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-xsettingsd.out" >&2 || true
  exit 1
}

CUR_HOME_KDE="$CUR_DIR/home-kde"
mkdir -p "$CUR_HOME_KDE/.config"
cat >"$CUR_HOME_KDE/.config/kcminputrc" <<'EOF'
[Mouse]
CursorTheme=testcfg
CursorSize=36
EOF
run_cursor_host cfg-kde "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_HOME_KDE" XDG_CONFIG_HOME="$CUR_HOME_KDE/.config" \
  XCURSOR_PATH="$CUR_THEME_ROOT"
grep -q '^info host_cursor kind=default size=36 scale=1 .* size_source=kde theme_source=kde ' \
  "$CUR_DIR/cfg-kde.out" || {
  echo "test: KDE kcminputrc cursor size/theme not honored" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-kde.out" >&2 || true
  exit 1
}

CUR_HOME_XRES="$CUR_DIR/home-xresources"
mkdir -p "$CUR_HOME_XRES/.config"
cat >"$CUR_HOME_XRES/.Xresources" <<'EOF'
! cursor config
Xcursor.size: 36
Xcursor.theme: testcfg
EOF
run_cursor_host cfg-xresources "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_HOME_XRES" XDG_CONFIG_HOME="$CUR_HOME_XRES/.config" \
  XCURSOR_PATH="$CUR_THEME_ROOT"
grep -q '^info host_cursor kind=default size=36 scale=1 .* size_source=xresources theme_source=xresources ' \
  "$CUR_DIR/cfg-xresources.out" || {
  echo "test: Xresources cursor size/theme not honored" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-xresources.out" >&2 || true
  exit 1
}

# Env overrides config size/theme; 16px image upscaled through viewporter to
# logical 32px keeps exact desktop size/hotspot.
run_cursor_host cfg-env-override "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_HOME_GTK" XDG_CONFIG_HOME="$CUR_HOME_GTK/.config" \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_SIZE=32 XCURSOR_THEME=testsmall
grep -q '^info host_cursor kind=default size=32 scale=1 buffer_scale=1 image=16x16 logical=32x32 hotspot=4,4 size_source=env theme_source=env viewport=1 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/cfg-env-override.out" || {
  echo "test: env cursor size/theme override/viewporter upscale wrong" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-env-override.out" >&2 || true
  exit 1
}

# Smaller 16px-only theme at requested 24px scale 1: viewporter upscales to
# exact logical 24px and scales the hotspot proportionally.
run_cursor_host small-upscale "$CUR_DIR/probe.txt" wayland-test \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_SIZE=24 XCURSOR_THEME=testsmall
grep -q '^info host_cursor kind=default size=24 scale=1 buffer_scale=1 image=16x16 logical=24x24 hotspot=3,3 size_source=env theme_source=env viewport=1 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/small-upscale.out" || {
  echo "test: smaller theme image did not upscale to logical 24px" >&2
  grep 'host_cursor' "$CUR_DIR/small-upscale.out" >&2 || true
  exit 1
}

# Larger 36px-only theme at requested 24px scale 1: viewporter downscales to
# exact logical 24px instead of showing a 36px cursor.
run_cursor_host odd-downscale "$CUR_DIR/probe.txt" wayland-test \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_SIZE=24 XCURSOR_THEME=testcfg
grep -q '^info host_cursor kind=default size=24 scale=1 buffer_scale=1 image=36x36 logical=24x24 hotspot=7,7 size_source=env theme_source=env viewport=1 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/odd-downscale.out" || {
  echo "test: larger theme image did not downscale to logical 24px" >&2
  grep 'host_cursor' "$CUR_DIR/odd-downscale.out" >&2 || true
  exit 1
}

# gsettings fallback (shell-free bounded exec) when no env/config file exists.
CUR_GS_HOME="$CUR_DIR/home-gsettings"
mkdir -p "$CUR_GS_HOME/.config" "$CUR_DIR/fakebin" "$CUR_DIR/fakebin-slow"
cat >"$CUR_DIR/fakebin/gsettings" <<'EOF'
#!/bin/sh
case "$3" in
  cursor-size) printf '40\n' ;;
  cursor-theme) printf "'testcfg'\n" ;;
  *) exit 1 ;;
esac
EOF
cat >"$CUR_DIR/fakebin-slow/gsettings" <<'EOF'
#!/bin/sh
exec sleep 5
EOF
chmod +x "$CUR_DIR/fakebin/gsettings" "$CUR_DIR/fakebin-slow/gsettings"
run_cursor_host cfg-gsettings "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_GS_HOME" XDG_CONFIG_HOME="$CUR_GS_HOME/.config" \
  PATH="$CUR_DIR/fakebin:$PATH" DBUS_SESSION_BUS_ADDRESS=fake \
  XCURSOR_PATH="$CUR_THEME_ROOT"
grep -q '^info host_cursor kind=default size=40 scale=1 buffer_scale=1 image=36x36 logical=40x40 hotspot=12,12 size_source=gsettings theme_source=gsettings viewport=1 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/cfg-gsettings.out" || {
  echo "test: gsettings cursor size/theme fallback wrong" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-gsettings.out" >&2 || true
  exit 1
}
gs_start=$(date +%s%N)
run_cursor_host cfg-gsettings-timeout "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_GS_HOME" XDG_CONFIG_HOME="$CUR_GS_HOME/.config" \
  PATH="$CUR_DIR/fakebin-slow:$PATH" DBUS_SESSION_BUS_ADDRESS=fake
gs_end=$(date +%s%N)
gs_elapsed_ms=$(( (gs_end - gs_start) / 1000000 ))
[ "$gs_elapsed_ms" -lt 3000 ] || {
  echo "test: gsettings cursor fallback was not bounded (${gs_elapsed_ms}ms)" >&2
  exit 1
}
grep -q '^info host_cursor kind=default size=40 scale=1 .* size_source=cache theme_source=cache ' \
  "$CUR_DIR/cfg-gsettings-timeout.out" || {
  echo "test: gsettings timeout did not fall back to cached cursor config" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-gsettings-timeout.out" >&2 || true
  exit 1
}
CUR_GS_FRESH="$CUR_DIR/home-gsettings-fresh"
mkdir -p "$CUR_GS_FRESH/.config"
gs_start=$(date +%s%N)
run_cursor_host cfg-gsettings-timeout-fresh "$CUR_DIR/probe.txt" wayland-test \
  HOME="$CUR_GS_FRESH" XDG_CONFIG_HOME="$CUR_GS_FRESH/.config" \
  PATH="$CUR_DIR/fakebin-slow:$PATH" DBUS_SESSION_BUS_ADDRESS=fake
gs_end=$(date +%s%N)
gs_elapsed_ms=$(( (gs_end - gs_start) / 1000000 ))
[ "$gs_elapsed_ms" -lt 3000 ] || {
  echo "test: gsettings cursor fresh fallback was not bounded (${gs_elapsed_ms}ms)" >&2
  exit 1
}
grep -q '^info host_cursor kind=default size=24 scale=1 .* size_source=default theme_source=default ' \
  "$CUR_DIR/cfg-gsettings-timeout-fresh.out" || {
  echo "test: fresh gsettings timeout did not fall back to default size 24" >&2
  grep 'host_cursor' "$CUR_DIR/cfg-gsettings-timeout-fresh.out" >&2 || true
  exit 1
}
if grep -Fq 'testcfg' "$CUR_DIR/cfg-gsettings.out"; then
  echo "test: raw cursor theme config value leaked into logs" >&2
  exit 1
fi

if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-test-s2 \
    --scale=2 \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$CUR_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-test-s2 \
    --scale=2 \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$CUR_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    echo "test: scale2 weston exited early" >&2
    cat "$CUR_DIR/weston-s2.log" >&2 || true
    exit 1
  }
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || {
  echo "test: scale2 weston socket missing" >&2
  cat "$CUR_DIR/weston-s2.log" >&2 || true
  exit 1
}
cat >"$CUR_DIR/raster2.txt" <<'SCRIPT'
cursor-probe 100 12
cursor-probe 708 12
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 \
  HOME="$CUR_HOME" XDG_CONFIG_HOME="$CUR_HOME/.config" \
  DBUS_SESSION_BUS_ADDRESS= XDG_CURRENT_DESKTOP= \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_THEME=testraster XCURSOR_SIZE=24 \
  timeout 30 "$BIN" --socket "$CUR_SOCK" --token-file "$CUR_TOKEN" --role edit \
  --exit-after-ready --script "$CUR_DIR/raster2.txt" \
  --width 800 --height 400 >"$CUR_DIR/raster2.out" 2>"$CUR_DIR/raster2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: cursor raster scale2 host rc=$rc" >&2
  cat "$CUR_DIR/raster2.out" "$CUR_DIR/raster2.err" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default size=24 scale=2 buffer_scale=1 image=24x24 logical=24x24 hotspot=4,4 ' \
  "$CUR_DIR/raster2.out" || {
  echo "test: raster 24px theme at scale 2 did not keep logical 24px" >&2
  grep 'host_cursor' "$CUR_DIR/raster2.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer size=24 scale=2 buffer_scale=1 image=24x24 logical=24x24 hotspot=4,4 ' \
  "$CUR_DIR/raster2.out" || {
  echo "test: raster scale2 pointer shape/logical size wrong" >&2
  grep 'host_cursor' "$CUR_DIR/raster2.out" >&2 || true
  exit 1
}

# Multi-size theme at scale 2 must select the 48px image (not images[0]) with
# buffer_scale 2 and logical 24px.
cat >"$CUR_DIR/multi2.txt" <<'SCRIPT'
cursor-probe 100 12
cursor-probe 708 12
SCRIPT
run_cursor_host multi2 "$CUR_DIR/multi2.txt" wayland-test-s2 \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_THEME=testmulti XCURSOR_SIZE=24
grep -q '^info host_cursor kind=default size=24 scale=2 buffer_scale=2 image=48x48 logical=24x24 hotspot=4,4 size_source=env theme_source=env viewport=0 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/multi2.out" || {
  echo "test: multi-size theme scale2 default image/scale wrong" >&2
  grep 'host_cursor' "$CUR_DIR/multi2.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer size=24 scale=2 buffer_scale=2 image=48x48 logical=24x24 hotspot=4,4 size_source=env theme_source=env viewport=0 source=probe x=708.00 y=12.00$' \
  "$CUR_DIR/multi2.out" || {
  echo "test: multi-size theme scale2 pointer image/scale wrong" >&2
  grep 'host_cursor' "$CUR_DIR/multi2.out" >&2 || true
  exit 1
}
run_cursor_host small2 "$CUR_DIR/probe.txt" wayland-test-s2 \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_THEME=testsmall XCURSOR_SIZE=24
grep -q '^info host_cursor kind=default size=24 scale=2 buffer_scale=1 image=16x16 logical=24x24 hotspot=3,3 size_source=env theme_source=env viewport=1 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/small2.out" || {
  echo "test: smaller theme image at scale2 did not keep logical 24px" >&2
  grep 'host_cursor' "$CUR_DIR/small2.out" >&2 || true
  exit 1
}
kill -TERM -"$WESTON2_PID" 2>/dev/null || kill -TERM "$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""

# Scale 3 output: multi-size theme selects 72px image and keeps logical 24px.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so \
    --socket=wayland-test-s3 \
    --scale=3 \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$CUR_DIR/weston-s3.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so \
    --socket=wayland-test-s3 \
    --scale=3 \
    --use-pixman \
    --idle-time=0 --no-config \
    --width=1024 --height=640 \
    --log="$CUR_DIR/weston-s3.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s3" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    echo "test: scale3 weston exited early" >&2
    cat "$CUR_DIR/weston-s3.log" >&2 || true
    exit 1
  }
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s3" ] || {
  echo "test: scale3 weston socket missing" >&2
  cat "$CUR_DIR/weston-s3.log" >&2 || true
  exit 1
}
cat >"$CUR_DIR/multi3.txt" <<'SCRIPT'
cursor-probe 100 12
cursor-probe 708 12
SCRIPT
run_cursor_host multi3 "$CUR_DIR/multi3.txt" wayland-test-s3 \
  XCURSOR_PATH="$CUR_THEME_ROOT" XCURSOR_THEME=testmulti XCURSOR_SIZE=24
grep -q '^info host_cursor kind=default size=24 scale=3 buffer_scale=3 image=72x72 logical=24x24 hotspot=4,4 size_source=env theme_source=env viewport=0 source=probe x=100.00 y=12.00$' \
  "$CUR_DIR/multi3.out" || {
  echo "test: multi-size theme scale3 default image/scale wrong" >&2
  grep 'host_cursor' "$CUR_DIR/multi3.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer size=24 scale=3 buffer_scale=3 image=72x72 logical=24x24 hotspot=4,4 size_source=env theme_source=env viewport=0 source=probe x=708.00 y=12.00$' \
  "$CUR_DIR/multi3.out" || {
  echo "test: multi-size theme scale3 pointer image/scale wrong" >&2
  grep 'host_cursor' "$CUR_DIR/multi3.out" >&2 || true
  exit 1
}
kill -TERM -"$WESTON2_PID" 2>/dev/null || kill -TERM "$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS pointer cursor kinds/size/scale + config/gsettings + raster scale1/2/3 logical size"

