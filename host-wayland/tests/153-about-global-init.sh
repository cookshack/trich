#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 108/153. Focused About -> Global Init link/path metadata.
# Covers launcher/JS config-home rules (XDG_CONFIG_HOME absolute, HOME/.config
# fallback, relative/unsafe fallback, lexical normalization, unavailable),
# clickable file link open-file request, missing-target safe error, cursor
# hover, dark/light/scale PPM link styling and token/profile-secret non-leak.
GI_DIR="$TMP/gi-global"
GI_RUNTIME="$GI_DIR/runtime"
GI_WORK="$GI_DIR/work"
GI_SOCK="$GI_RUNTIME/context.sock"
GI_TOKEN="$GI_RUNTIME/token"
GI_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
GI_XDG="$GI_DIR/xdg"
GI_HOME="$GI_DIR/home"
GI_GLOBAL="$GI_XDG/trich/init.json"
GI_MISS_XDG="$GI_DIR/missing-xdg"
GI_MISS_GLOBAL="$GI_MISS_XDG/trich/init.json"
GI_CFG="$GI_DIR/profile.json"
GI_SECRET="GI_ABOUT_SECRET_108_VALUE"
mkdir -p "$GI_RUNTIME" "$GI_WORK" "$GI_XDG/trich" "$GI_HOME/.config/trich"
chmod 700 "$GI_RUNTIME" "$GI_XDG" "$GI_XDG/trich" "$GI_HOME"
printf 'alpha\n' >"$GI_WORK/a.txt"
printf '{"schema":"trich-init-input/v1"}\n' >"$GI_GLOBAL"
chmod 600 "$GI_GLOBAL"
cat >"$GI_CFG" <<JSON
{"schema":"trich-init/v1","profile":"GlobalInit","options":{"auth.secret":"$GI_SECRET"},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$GI_CFG"

"$GO_WRAPPER" --service socket --runtime-dir "$GI_RUNTIME" \
  --work "$GI_WORK" --context-id ctx-host-gi --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$GI_FIXTURE" \
  >"$GI_DIR/svc.out" 2>"$GI_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$GI_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$GI_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$GI_SOCK" ] || { cat "$GI_DIR/svc.err" >&2; exit 1; }
GI_TOKEN_VALUE=$(cat "$GI_TOKEN")

cat >"$GI_DIR/probe.txt" <<'SCRIPT'
focus a.txt
key C-h
key a
about status
about bottom
about status
about close
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$GI_XDG/" \
  timeout 35 "$BIN" \
  --socket "$GI_SOCK" --token-file "$GI_TOKEN" --role edit \
  --work "$GI_WORK" --profile-config "$GI_CFG" \
  --exit-after-ready --script "$GI_DIR/probe.txt" \
  --width 800 --height 400 >"$GI_DIR/probe.out" 2>"$GI_DIR/probe.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 153 probe host rc=$rc" >&2
  cat "$GI_DIR/probe.out" "$GI_DIR/probe.err" >&2 || true
  exit 1
}
grep -Fq "info about_line index=21 text=\"  Global Init: $GI_GLOBAL\" source=key" "$GI_DIR/probe.out" || {
  echo "test: 153 XDG global init row wrong/missing" >&2
  grep 'about_line' "$GI_DIR/probe.out" >&2 || true
  exit 1
}

# Derive scaled pointer coordinates for the Global Init row from the probe.
node - "$GI_DIR/probe.out" "$GI_DIR/click-script.txt" <<'NODE'
const fs = require('fs')
const [ outFile, scriptFile ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vps = [ ...text.matchAll(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)$/gm) ]
if (!vps.length) throw new Error('missing viewport geometry')
const vp = vps[vps.length - 1]
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=1$/gm) ]
if (!panes.length) throw new Error('missing active pane geometry')
const p = panes[panes.length - 1]
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const px = Number(p[1])
const py = Number(p[2])
const prows = Number(p[4])
const vprows = Number(p[6])
const hasTabs = prows > 1 && vprows < prows ? 1 : 0
const x0 = 8 * scale + px * cell
const textX0 = x0 + 4 * scale
const xAtCol = col => (textX0 + (col + 0.5) * cell) / scale
const aboutMap = new Map()
for (const m of text.matchAll(/^info about_line index=(\d+) text="(.*)" source=key$/gm))
  aboutMap.set(Number(m[1]), m[2])
let idx = -1, txt = ''
for (const [ i, t ] of aboutMap) {
  if (t.startsWith('  Global Init: ')) { idx = i; txt = t; break }
}
if (idx < 0) throw new Error('missing Global Init row')
const lineCount = aboutMap.size
const rows = vprows
const scroll = Math.max(0, lineCount - rows)
const pathStart = txt.indexOf(': ') + 2
const yAtLine = i => (top + (py + hasTabs + (i - scroll) + 0.5) * lineH) / scale
const f = n => n.toFixed(3)
const script = [
  'focus a.txt',
  'key C-h',
  'key a',
  'about bottom',
  'cursor-probe ' + f(xAtCol(4)) + ' ' + f(yAtLine(idx)),
  'cursor-probe ' + f(xAtCol(pathStart + 2)) + ' ' + f(yAtLine(idx)),
  'click-at ' + f(xAtCol(pathStart + 2)) + ' ' + f(yAtLine(idx)),
  'about status'
]
fs.writeFileSync(scriptFile, script.join('\n') + '\n')
NODE

# XDG_CONFIG_HOME path: trailing slash normalizes to the launcher path; label
# hover is default, path hover pointer, click sends open-file replace:true.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$GI_XDG/" \
  timeout 35 "$BIN" \
  --socket "$GI_SOCK" --token-file "$GI_TOKEN" --role edit \
  --work "$GI_WORK" --profile-config "$GI_CFG" \
  --exit-after-ready --script "$GI_DIR/click-script.txt" \
  --ppm "$GI_DIR/xdg-click.ppm" --width 800 --height 400 \
  >"$GI_DIR/xdg-click.out" 2>"$GI_DIR/xdg-click.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 153 XDG click host rc=$rc" >&2
  cat "$GI_DIR/xdg-click.out" "$GI_DIR/xdg-click.err" >&2 || true
  exit 1
}
grep -Fq "info about_line index=21 text=\"  Global Init: $GI_GLOBAL\" source=key" "$GI_DIR/xdg-click.out" || {
  echo "test: 153 XDG row not at normalized path" >&2
  grep 'about_line' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=default .* source=probe ' "$GI_DIR/xdg-click.out" || {
  echo "test: 153 Global Init label cursor not default" >&2
  grep 'host_cursor' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}
grep -q '^info host_cursor kind=pointer .* source=probe ' "$GI_DIR/xdg-click.out" || {
  echo "test: 153 Global Init link cursor not pointer" >&2
  grep 'host_cursor' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}
grep -Fq "info about_link action=select source=pointer region=link target=global_init kind=file line=21 path=\"$GI_GLOBAL\" ok=1 response_ok=1 code=" "$GI_DIR/xdg-click.out" || {
  echo "test: 153 Global Init link select missing" >&2
  grep 'about_link' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}
grep -q '^info window_request .* op=open-file ' "$GI_DIR/xdg-click.out" || {
  echo "test: 153 Global Init open-file request missing" >&2
  grep 'window_request' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}
grep -Fq "fields=\"path\":\"$GI_GLOBAL\",\"line\":1,\"col\":1,\"replace\":true" "$GI_DIR/xdg-click.out" || {
  echo "test: 153 Global Init open-file fields missing" >&2
  grep 'window_request' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}
grep -q '^info about_status active=0 ' "$GI_DIR/xdg-click.out" || {
  echo "test: 153 About did not hand off after Global Init open" >&2
  grep 'about_status' "$GI_DIR/xdg-click.out" >&2 || true
  exit 1
}

# Missing file: resolved path still shown/clickable; structured OS error/yell
# and About stays active/usable.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test XDG_CONFIG_HOME="$GI_MISS_XDG" \
  timeout 35 "$BIN" \
  --socket "$GI_SOCK" --token-file "$GI_TOKEN" --role edit \
  --work "$GI_WORK" --profile-config "$GI_CFG" \
  --exit-after-ready --script "$GI_DIR/click-script.txt" \
  --ppm "$GI_DIR/missing.ppm" --width 800 --height 400 \
  >"$GI_DIR/missing.out" 2>"$GI_DIR/missing.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 153 missing host rc=$rc" >&2
  cat "$GI_DIR/missing.out" "$GI_DIR/missing.err" >&2 || true
  exit 1
}
grep -Fq "info about_line index=21 text=\"  Global Init: $GI_MISS_GLOBAL\" source=key" "$GI_DIR/missing.out" || {
  echo "test: 153 missing Global Init path row not shown" >&2
  grep 'about_line' "$GI_DIR/missing.out" >&2 || true
  exit 1
}
grep -Fq "info about_link action=select source=pointer region=link target=global_init kind=file line=21 path=\"$GI_MISS_GLOBAL\" ok=0 response_ok=0 code=event_failed" "$GI_DIR/missing.out" || {
  echo "test: 153 missing Global Init click not structured denial" >&2
  grep 'about_link' "$GI_DIR/missing.out" >&2 || true
  exit 1
}
grep -q '^info host_yell .*op=open-file .*code=event_failed ' "$GI_DIR/missing.out" || {
  echo "test: 153 missing Global Init click missing yell" >&2
  grep 'host_yell' "$GI_DIR/missing.out" >&2 || true
  exit 1
}
grep -q '^info about_status active=1 .*source=script$' "$GI_DIR/missing.out" || {
  echo "test: 153 missing Global Init left About unusable" >&2
  grep 'about_status' "$GI_DIR/missing.out" >&2 || true
  exit 1
}

# Core/no-service path resolution variants (HOME fallback, unsafe/relative
# XDG fallback, lexical normalization, unavailable).
cat >"$GI_DIR/core-script.txt" <<'SCRIPT'
key C-h
key a
about bottom
about status
about close
SCRIPT
core_run() {
  name=$1
  shift
  set +e
  env "$@" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --exit-after-ready --text "global init $name" \
    --script "$GI_DIR/core-script.txt" \
    --width 800 --height 400 \
    >"$GI_DIR/$name.out" 2>"$GI_DIR/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 153 core $name rc=$rc" >&2
    cat "$GI_DIR/$name.out" "$GI_DIR/$name.err" >&2 || true
    exit 1
  }
}
core_run home-fallback -u XDG_CONFIG_HOME HOME="$GI_HOME"
grep -Fq "info about_line index=20 text=\"  Global Init: $GI_HOME/.config/trich/init.json\" source=key" "$GI_DIR/home-fallback.out" || {
  echo "test: 153 HOME fallback path wrong" >&2
  grep 'about_line' "$GI_DIR/home-fallback.out" >&2 || true
  exit 1
}
core_run xdg-relative XDG_CONFIG_HOME="." HOME="$GI_HOME"
grep -Fq "info about_line index=20 text=\"  Global Init: $GI_HOME/.config/trich/init.json\" source=key" "$GI_DIR/xdg-relative.out" || {
  echo "test: 153 relative XDG did not fall back to HOME" >&2
  grep 'about_line' "$GI_DIR/xdg-relative.out" >&2 || true
  exit 1
}
core_run xdg-empty XDG_CONFIG_HOME= HOME="$GI_HOME"
grep -Fq "info about_line index=20 text=\"  Global Init: $GI_HOME/.config/trich/init.json\" source=key" "$GI_DIR/xdg-empty.out" || {
  echo "test: 153 empty XDG did not fall back to HOME" >&2
  grep 'about_line' "$GI_DIR/xdg-empty.out" >&2 || true
  exit 1
}
core_run xdg-clean XDG_CONFIG_HOME="$GI_DIR/other/../xdg/./" HOME="$GI_HOME"
grep -Fq "info about_line index=20 text=\"  Global Init: $GI_GLOBAL\" source=key" "$GI_DIR/xdg-clean.out" || {
  echo "test: 153 XDG lexical normalization wrong" >&2
  grep 'about_line' "$GI_DIR/xdg-clean.out" >&2 || true
  exit 1
}
core_run unavailable XDG_CONFIG_HOME="relative-xdg" HOME="relative-home"
grep -Fq 'info about_line index=20 text="  Global Init: (unavailable)" source=key' "$GI_DIR/unavailable.out" || {
  echo "test: 153 invalid HOME/XDG did not show unavailable" >&2
  grep 'about_line' "$GI_DIR/unavailable.out" >&2 || true
  exit 1
}
core_run unset-env -u XDG_CONFIG_HOME -u HOME
grep -Fq 'info about_line index=20 text="  Global Init: (unavailable)" source=key' "$GI_DIR/unset-env.out" || {
  echo "test: 153 unset HOME/XDG did not show unavailable" >&2
  grep 'about_line' "$GI_DIR/unset-env.out" >&2 || true
  exit 1
}

# Dark/light/scale PPM: the Global Init path row paints in dir_link violet.
cat >"$GI_DIR/ppm-script.txt" <<'SCRIPT'
key C-h
key a
about bottom
about status
SCRIPT
set +e
env XDG_CONFIG_HOME="$GI_XDG" HOME="$GI_HOME" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --exit-after-ready --theme dark --text "global init dark" \
  --script "$GI_DIR/ppm-script.txt" --ppm "$GI_DIR/dark.ppm" \
  --width 800 --height 400 >"$GI_DIR/dark.out" 2>"$GI_DIR/dark.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 153 dark host rc=$rc" >&2
  cat "$GI_DIR/dark.out" "$GI_DIR/dark.err" >&2 || true
  exit 1
}
set +e
env XDG_CONFIG_HOME="$GI_XDG" HOME="$GI_HOME" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --exit-after-ready --theme light --text "global init light" \
  --script "$GI_DIR/ppm-script.txt" --ppm "$GI_DIR/light.ppm" \
  --width 800 --height 400 >"$GI_DIR/light.out" 2>"$GI_DIR/light.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 153 light host rc=$rc" >&2
  cat "$GI_DIR/light.out" "$GI_DIR/light.err" >&2 || true
  exit 1
}
if cmp -s "$GI_DIR/dark.ppm" "$GI_DIR/light.ppm"; then
  echo "test: 153 dark/light PPM identical" >&2; exit 1
fi
check_ppm_ink "$GI_DIR/dark.ppm" 800 400 100
check_ppm_ink "$GI_DIR/light.ppm" 800 400 100

# scale=2 under a second headless weston (logical 800x400 -> 1600x800 PPM).
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-gi2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$GI_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-gi2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$GI_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-gi2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$GI_DIR/weston-s2.log" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-gi2" ] || { cat "$GI_DIR/weston-s2.log" >&2; exit 1; }
set +e
env XDG_CONFIG_HOME="$GI_XDG" HOME="$GI_HOME" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-gi2 \
  timeout 30 "$BIN" --exit-after-ready --theme dark --text "global init scale" \
  --script "$GI_DIR/ppm-script.txt" --ppm "$GI_DIR/scale.ppm" \
  --width 800 --height 400 >"$GI_DIR/scale.out" 2>"$GI_DIR/scale.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 153 scale host rc=$rc" >&2
  cat "$GI_DIR/scale.out" "$GI_DIR/scale.err" >&2 || true
  exit 1
}
grep -q '^info viewport .* scale=2 ' "$GI_DIR/scale.out" || {
  echo "test: 153 scale=2 viewport missing" >&2; exit 1
}
check_ppm_ink "$GI_DIR/scale.ppm" 1600 800 100

# Verify the Global Init row itself contains dir_link violet pixels in each
# dark/light/scale frame, not just any link elsewhere in the body.
node - "$GI_DIR" "$GI_GLOBAL" <<'NODE'
const fs = require('fs')
const [ dir, globalPath ] = process.argv.slice(2)
function fail(msg) { console.error('test: 153 ' + msg); process.exit(1) }
function parsePpm(file) {
  const b = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < b.length && b[pos] <= 32) pos++
    const s = pos
    while (pos < b.length && b[pos] > 32) pos++
    return b.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), maxv = Number(tok())
  if (maxv !== 255) fail('bad PPM maxval ' + file)
  if (b[pos] === 13 && b[pos + 1] === 10) pos += 2
  else if (b[pos] <= 32) pos++
  return { w, h, data: b.subarray(pos) }
}
for (const [ name, scale ] of [ [ 'dark', 1 ], [ 'light', 1 ], [ 'scale', 2 ] ]) {
  const out = fs.readFileSync(dir + '/' + name + '.out', 'utf8')
  const vps = [ ...out.matchAll(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)$/gm) ]
  if (!vps.length) fail(name + ' missing viewport')
  const vp = vps[vps.length - 1]
  if (Number(vp[3]) !== scale) fail(name + ' viewport scale mismatch')
  let idx = -1
  for (const m of out.matchAll(/^info about_line index=(\d+) text="(.*)" source=key$/gm)) {
    if (m[2] === '  Global Init: ' + globalPath) idx = Number(m[1])
  }
  if (idx < 0) fail(name + ' missing Global Init about_line')
  const statuses = [ ...out.matchAll(/^info about_status active=1 .*scroll=(\d+) rows=(\d+)/gm) ]
  if (!statuses.length) fail(name + ' missing active about_status')
  const st = statuses[statuses.length - 1]
  const scroll = Number(st[1]), rows = Number(st[2])
  const row = idx - scroll
  if (row < 0 || row >= rows) fail(name + ' Global Init row offscreen')
  const lineH = Number(vp[5]), top = Number(vp[6])
  const ppm = parsePpm(dir + '/' + name + '.ppm')
  if (ppm.w !== 800 * scale || ppm.h !== 400 * scale)
    fail(name + ' PPM dims ' + ppm.w + 'x' + ppm.h)
  // 127 per-pane modelines reserve one row above About content.
  const y0 = top + (1 + row) * lineH
  const y1 = Math.min(ppm.h, y0 + lineH)
  let violet = 0
  for (let y = Math.max(0, y0); y < y1; y++)
    for (let x = 0; x < ppm.w; x++) {
      const i = (y * ppm.w + x) * 3
      if (ppm.data[i] === 0x6c && ppm.data[i + 1] === 0x71 && ppm.data[i + 2] === 0xc4)
        violet++
    }
  if (violet < 20) fail(name + ' Global Init row violet pixels=' + violet)
  console.log('  ' + name + ' Global Init link violet pixels=' + violet)
}
NODE

# Token/profile-secret non-leak across logs, PPMs and service output.
for f in "$GI_DIR"/*.out "$GI_DIR"/*.err "$GI_DIR"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$GI_TOKEN_VALUE" "$f"; then
    echo "test: 153 capability token leaked into $f" >&2; exit 1
  fi
  if grep -Fq "$GI_SECRET" "$f"; then
    echo "test: 153 profile secret leaked into $f" >&2; exit 1
  fi
done
if grep -aFq "$GI_TOKEN_VALUE" "$GI_DIR"/*.ppm 2>/dev/null; then
  echo "test: 153 capability token leaked into PPM" >&2; exit 1
fi
if grep -aFq "$GI_SECRET" "$GI_DIR"/*.ppm 2>/dev/null; then
  echo "test: 153 profile secret leaked into PPM" >&2; exit 1
fi

kill -0 "$SVC_PID" 2>/dev/null || { echo "test: 153 service died" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$GI_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$GI_SOCK" --token-file "$GI_TOKEN" --role command \
  --session ses_gi_quit <"$GI_DIR/quit.jsonl" >"$GI_DIR/quit.out" 2>"$GI_DIR/quit.err"
set +e; wait "$SVC_PID"; rc=$?; set -e; SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 153 quit rc=$rc" >&2; exit 1; }

echo "test: PASS 108/153 About Global Init path resolution/link/PPM"
