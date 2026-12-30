#!/bin/sh
# 155 color themes: modern palette family, shared UI/lexical/tree-sitter
# palette source, CLI/script/command/Options switching, profile/global
# precedence, logs/status/bridge compatibility, cache/redraw, per-session
# isolation, and modern-dark/modern-light PPM probes across host surfaces.
set -eu

. "$(dirname "$0")/lib.sh"

CT_DIR="$TMP/color-themes"
CT_RUNTIME="$CT_DIR/runtime"
CT_WORK="$CT_DIR/work"
CT_SOCK="$CT_RUNTIME/context.sock"
CT_TOKEN="$CT_RUNTIME/token"
CT_HOSTTOKEN="$CT_RUNTIME/host-token"
CT_STEPS="$CT_DIR/steps"
CT_FAKEBIN="$CT_DIR/bin"
CT_PROC="$CT_DIR/procroot"
CT_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
CT_CFG="$CT_DIR/profile.json"
mkdir -p "$CT_RUNTIME" "$CT_WORK/docs" "$CT_WORK/sub" "$CT_STEPS" \
  "$CT_FAKEBIN" "$CT_DIR/scripts" "$CT_DIR/core"
chmod 700 "$CT_RUNTIME"

cat >"$CT_WORK/parser.go" <<'EOF'
// parser comment line
package parser

import "fmt"

func parseValue(n int) string {
	// inner comment
	if n > 42 {
		return fmt.Sprintf("value %d", n)
	}
	return "none"
}
EOF
printf 'one\ntwo\nthree\n' >"$CT_WORK/notes.txt"
printf 'package sub\n' >"$CT_WORK/sub/util.go"
cat >"$CT_WORK/docs/sample.md" <<'EOF'
# Sample Heading

A **bold** _italic_ [link](https://example.invalid/x) and `inline` text.

## Section Two

```go
package main
// markdown code comment
func main() { println("markdown string") }
```
EOF

# Git repo for VC diff/log probes: commit a baseline then modify parser.go.
git -C "$CT_WORK" init -q -b main
git -C "$CT_WORK" config user.name "Color Host Test"
git -C "$CT_WORK" config user.email "color-host@example.test"
git -C "$CT_WORK" add parser.go notes.txt docs/sample.md sub/util.go
git -C "$CT_WORK" commit -q -m "initial commit for theme test"
cat >>"$CT_WORK/parser.go" <<'EOF'

func extraChange() int {
	return 7
}
EOF

cat >"$CT_FAKEBIN/man" <<'SH'
#!/bin/sh
if [ "$1" = "-w" ]; then
  printf '/fake/man1/body.1.gz\n'
  exit 0
fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - theme man page\n\nSYNOPSIS\n       body [OPTIONS]\n\nSECTION A\n       first section body text\n\nSEE ALSO\n       printf(3)\n'
exit 0
SH
chmod +x "$CT_FAKEBIN/man"

cat >"$CT_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"Modern","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$CT_CFG"

node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$CT_PROC" 60 \
  >/dev/null 2>&1 || true

# ---------- Core mode: --theme flag/aliases/unknown + PPMs + logs ----------
run_core() {
  name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --exit-after-ready --width 800 --height 200 \
    --ppm "$CT_DIR/core/$name.ppm" "$@" \
    >"$CT_DIR/core/$name.out" 2>"$CT_DIR/core/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 155 core $name exited $rc" >&2
    cat "$CT_DIR/core/$name.out" "$CT_DIR/core/$name.err" >&2 || true
    exit 1
  }
  require_stage "$CT_DIR/core/$name.err" ready
}

run_core default
run_core flag-dark --theme dark
run_core flag-light --theme light
run_core alias-solarized-dark --theme solarized-dark
run_core alias-solarized-light --theme solarized-light
run_core modern-dark --theme modern-dark
run_core modern-light --theme modern-light
run_core modern-dark-nosyntax --theme modern-dark --no-syntax "$CT_WORK/parser.go"
run_core modern-dark-syntax --theme modern-dark "$CT_WORK/parser.go"
for spec in \
  gruvbox-dark:gruvbox:dark gruvbox-light:gruvbox:light \
  catppuccin-mocha:catppuccin:dark catppuccin-latte:catppuccin:light \
  nord-dark:nord:dark nord-light:nord:light \
  tokyo-night:tokyo:dark tokyo-day:tokyo:light \
  kanagawa-wave:kanagawa:dark kanagawa-lotus:kanagawa:light \
  everforest-dark:everforest:dark everforest-light:everforest:light; do
  base=${spec%%:*}
  rest=${spec#*:}
  fam=${rest%%:*}
  mode=${rest#*:}
  run_core "ext-$base" --theme "$base"
  grep -q "^info host_theme theme=$base source=flag palette=$fam mode=$mode$" \
    "$CT_DIR/core/ext-$base.out" || {
      echo "test: 155 $base flag log missing" >&2
      cat "$CT_DIR/core/ext-$base.out" >&2
      exit 1
    }
done
run_core alias-catppuccin-dark --theme catppuccin-dark
grep -q '^info host_theme theme=catppuccin-mocha source=flag palette=catppuccin mode=dark$' \
  "$CT_DIR/core/alias-catppuccin-dark.out" || {
    echo "test: 155 catppuccin-dark generic alias log missing" >&2
    exit 1
  }
run_core alias-tokyo-light --theme tokyo-light
grep -q '^info host_theme theme=tokyo-day source=flag palette=tokyo mode=light$' \
  "$CT_DIR/core/alias-tokyo-light.out" || {
    echo "test: 155 tokyo-light generic alias log missing" >&2
    exit 1
  }

grep -q '^info host_theme theme=dark source=flag$' "$CT_DIR/core/default.out" || {
  echo "test: 155 default dark log missing" >&2
  cat "$CT_DIR/core/default.out" >&2
  exit 1
}
grep -q '^info host_theme theme=light source=flag$' "$CT_DIR/core/flag-light.out" || {
  echo "test: 155 light flag log missing" >&2
  exit 1
}
grep -q '^info host_theme theme=dark source=flag$' "$CT_DIR/core/alias-solarized-dark.out" || {
  echo "test: 155 solarized-dark alias log missing" >&2
  exit 1
}
grep -q '^info host_theme theme=light source=flag$' "$CT_DIR/core/alias-solarized-light.out" || {
  echo "test: 155 solarized-light alias log missing" >&2
  exit 1
}
grep -q '^info host_theme theme=modern-dark source=flag palette=modern mode=dark$' "$CT_DIR/core/modern-dark.out" || {
  echo "test: 155 modern-dark flag log missing" >&2
  cat "$CT_DIR/core/modern-dark.out" >&2
  exit 1
}
grep -q '^info host_theme theme=modern-light source=flag palette=modern mode=light$' "$CT_DIR/core/modern-light.out" || {
  echo "test: 155 modern-light flag log missing" >&2
  cat "$CT_DIR/core/modern-light.out" >&2
  exit 1
}

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 10 "$BIN" \
  --exit-after-ready --theme plaid \
  >"$CT_DIR/core/unknown.out" 2>"$CT_DIR/core/unknown.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || {
  echo "test: 155 unknown --theme exit want 2 got $rc" >&2
  cat "$CT_DIR/core/unknown.out" "$CT_DIR/core/unknown.err" >&2 || true
  exit 1
}
grep -q 'unsupported --theme: plaid' "$CT_DIR/core/unknown.err" || {
  echo "test: 155 unknown --theme error missing" >&2
  cat "$CT_DIR/core/unknown.err" >&2 || true
  exit 1
}

node - "$CT_DIR/core" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.argv[2]
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() { while (pos < buf.length && buf[pos] <= 32) pos++; const s = pos; while (pos < buf.length && buf[pos] > 32) pos++; return buf.toString('ascii', s, pos) }
  tok()
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad ppm max')
  pos += (buf[pos] === 13 ? 2 : 1)
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color, x0 = 0, y0 = 0, x1 = im.w, y1 = im.h) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function fail(m) { console.error('test: 155 core ' + m); process.exit(1) }
function same(a, b) { return fs.readFileSync(path.join(dir, a + '.ppm')).equals(fs.readFileSync(path.join(dir, b + '.ppm'))) }
const im = (n) => readPPM(path.join(dir, n + '.ppm'))
if (!same('default', 'flag-dark') || !same('default', 'alias-solarized-dark'))
  fail('default/solarized-dark alias PPM drift')
if (!same('flag-light', 'alias-solarized-light'))
  fail('light/solarized-light alias PPM drift')
if (same('default', 'flag-light') || same('default', 'modern-dark') ||
    same('modern-dark', 'modern-light'))
  fail('palette PPMs unexpectedly equal')
const dark = im('default'), light = im('flag-light')
const md = im('modern-dark'), ml = im('modern-light')
const oldBg = [ 0, 43, 54 ], oldLightBg = [ 253, 246, 227 ]
const modernDarkBg = [ 13, 17, 23 ], modernLightBg = [ 255, 255, 255 ]
const modernDarkBar = [ 39, 41, 45 ], modernLightBar = [ 234, 234, 234 ]
if (!eq(px(dark, 795, 100), oldBg) || !eq(px(light, 795, 100), oldLightBg))
  fail('Solarized background probes changed')
if (!eq(px(md, 795, 100), modernDarkBg) || !eq(px(md, 5, 5), modernDarkBar))
  fail('modern-dark background/top-bar probe mismatch')
if (!eq(px(ml, 795, 100), modernLightBg) || !eq(px(ml, 5, 5), modernLightBar))
  fail('modern-light background/top-bar probe mismatch')
if (count(ml, oldLightBg) !== 0 || count(ml, [ 253, 246, 227 ]) !== 0)
  fail('modern-light has cream Solarized leftovers')
const syn = im('modern-dark-syntax'), nosyn = im('modern-dark-nosyntax')
const kw = [ 255, 123, 114 ], str = [ 126, 231, 135 ]
if (count(syn, kw) <= 0 || count(syn, str) <= 0)
  fail('modern-dark editor missing tree-sitter keyword/string colors')
if (count(syn, kw) <= count(nosyn, kw))
  fail('--no-syntax did not remove modern keyword tokens')
if (count(nosyn, modernDarkBg) <= 0)
  fail('--no-syntax missing modern background')
const extraThemes = {
  'gruvbox-dark': [ [ 40, 40, 40 ], [ 60, 58, 53 ] ],
  'gruvbox-light': [ [ 251, 241, 199 ], [ 230, 221, 183 ] ],
  'catppuccin-mocha': [ [ 30, 30, 46 ], [ 53, 50, 60 ] ],
  'catppuccin-latte': [ [ 239, 241, 245 ], [ 219, 221, 225 ] ],
  'nord-dark': [ [ 46, 52, 64 ], [ 65, 69, 79 ] ],
  'nord-light': [ [ 236, 239, 244 ], [ 216, 219, 224 ] ],
  'tokyo-night': [ [ 26, 27, 38 ], [ 47, 48, 55 ] ],
  'tokyo-day': [ [ 225, 226, 231 ], [ 206, 207, 212 ] ],
  'kanagawa-wave': [ [ 31, 31, 40 ], [ 52, 51, 51 ] ],
  'kanagawa-lotus': [ [ 242, 236, 188 ], [ 222, 217, 173 ] ],
  'everforest-dark': [ [ 45, 53, 59 ], [ 65, 70, 71 ] ],
  'everforest-light': [ [ 243, 234, 211 ], [ 230, 222, 200 ] ],
}
for (const [ name, [ bg, bar ] ] of Object.entries(extraThemes)) {
  const it = im('ext-' + name)
  if (!eq(px(it, 795, 100), bg) || !eq(px(it, 5, 5), bar))
    fail(name + ' background/top-bar probe mismatch')
  if (count(it, bg) < 10000)
    fail(name + ' background missing')
}
console.log('  modern + extended palette core flag/alias/unknown/PPM probes PASS')
NODE

# ---------- Service fixture service (proc root, fixture, fake man) ----------
PATH="$CT_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$CT_RUNTIME" --work "$CT_WORK" \
  --context-id ctx-host-color-themes --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 0 --proc-root "$CT_PROC" --proc-tick-ms 1000 \
  --proc-manual-tick --opencode-fixture "$CT_FIXTURE" \
  >"$CT_DIR/svc.out" 2>"$CT_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CT_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 155 service exited early" >&2
    cat "$CT_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CT_SOCK" ] || {
  echo "test: 155 service socket did not appear" >&2
  cat "$CT_DIR/svc.err" >&2 || true
  exit 1
}
CT_TOKEN_VALUE=$(cat "$CT_TOKEN")
CT_HOSTTOKEN_VALUE=$(cat "$CT_HOSTTOKEN" 2>/dev/null || true)

run_svc() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$CT_STEPS/$name"
  set +e
  PATH="$CT_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" \
    WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$CT_SOCK" --token-file "$CT_TOKEN" \
    --host-token-file "$CT_HOSTTOKEN" --role edit \
    --work "$CT_WORK" --profile-config "$CT_CFG" --exit-after-ready \
    --script "$CT_DIR/scripts/$script.txt" \
    --ppm-step-dir "$CT_STEPS/$name" --ppm "$CT_DIR/$name.ppm" \
    --width 800 --height 400 "$@" \
    >"$CT_DIR/$name.out" 2>"$CT_DIR/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: 155 service $name exited $rc" >&2
    cat "$CT_DIR/$name.out" "$CT_DIR/$name.err" >&2 || true
    tail -30 "$CT_DIR/svc.err" >&2 || true
    exit 1
  }
  require_stage "$CT_DIR/$name.err" ready
  if grep -q 'script_step .*response_ok=0' "$CT_DIR/$name.out"; then
    echo "test: 155 service $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$CT_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Script theme switching + command palette filtering/execution.
cat >"$CT_DIR/scripts/switch.txt" <<'SCRIPT'
open-file parser.go 1 1
command list
theme modern-dark
theme toggle
theme solarized-light
theme toggle
theme modern-dark
key A-x
text modern theme
key Enter
key A-x
text next theme
key Enter
key A-x
text previous theme
key Enter
key A-x
text solarized theme
key Enter
key A-x
text light mode
key Enter
key A-x
text dark mode
key Enter
key A-x
text toggle theme
key Enter
key A-x
text light
key Enter
SCRIPT
run_svc switch switch --theme modern-light
grep -q '^info host_theme theme=modern-light source=flag palette=modern mode=light$' "$CT_DIR/switch.out" || {
  echo "test: 155 modern-light flag startup missing" >&2; cat "$CT_DIR/switch.out" >&2; exit 1
}
node - "$CT_DIR/switch.out" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: 155 switch ' + m); process.exit(1) }
const seqs = lines.filter(l => l.startsWith('info script_step ') || l.startsWith('info host_theme ') || l.startsWith('info execute_overlay '))
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
has(/^info host_theme theme=modern-light source=script palette=modern mode=light$/,
    'script modern-light')
has(/^info host_theme theme=modern-dark source=script palette=modern mode=dark$/,
    'script toggle modern light->dark')
has(/^info host_theme theme=light source=script$/,
    'script solarized-light legacy alias')
has(/^info host_theme theme=dark source=script$/,
    'script toggle solarized light->dark')
has(/^info host_theme theme=modern-dark source=command palette=modern mode=dark$/,
    'A-x modern theme command')
has(/^info host_theme theme=modern-light source=command palette=modern mode=light$/,
    'A-x next theme cycle')
has(/^info execute_overlay active=1 .*needle="modern theme".*command="modern theme" results="modern theme"/,
    'modern theme filter overlay')
const list = lines.filter(l => /^info host_command_list .* name="(modern|solarized|gruvbox|catppuccin|nord|tokyo|kanagawa|everforest|next|previous|toggle) theme"/.test(l))
if (list.length < 11)
  fail('command list missing palette switch commands: ' + JSON.stringify(list))
for (const fam of ['modern', 'solarized', 'gruvbox', 'catppuccin', 'nord', 'tokyo', 'kanagawa', 'everforest']) {
  if (!list.some(l => l.includes('name="' + fam + ' theme" ') && /key="" .*contexts=service,core /.test(l)))
    fail(fam + ' theme metadata wrong: ' + JSON.stringify(list))
}
if (!lines.some(l => /host_command kind=execute command="modern theme" source=prompt .*ok=1/.test(l)))
  fail('modern theme execution log missing')
has(/^info host_theme theme=dark source=command$/, 'A-x solarized theme family switch')
has(/^info host_theme theme=light source=command$/, 'A-x light mode in family')
has(/^info host_theme theme=dark source=command$/, 'A-x dark mode in family')
// Ensure the light filter still resolves unambiguously to light mode only.
const lightOverlay = lines.filter(l => /^info execute_overlay active=1 .*needle="light" /.test(l))
if (!lightOverlay.length || !lightOverlay.some(l => /command="light mode" results="light mode"/.test(l)))
  fail('light command filter changed: ' + JSON.stringify(lightOverlay))
console.log('  script/CLI/command palette palette switching logs PASS')
NODE

# Options overlay palette+mode toggle, logs, PPM redraw and bridge metadata.
cat >"$CT_DIR/scripts/options.txt" <<'SCRIPT'
open-file parser.go 1 1
command run options
options select core.theme.palette
key Enter
options status
options select core.theme.mode
key Enter
options status
options set core.theme.palette "solarized"
options status
options set core.theme.palette "modern"
options set core.theme.mode "dark"
options status
SCRIPT
run_svc options options --window-state-file "$CT_DIR/options-bridge.json"
node - "$CT_DIR/options.out" "$CT_DIR/options-bridge.json" <<'NODE'
const fs = require('fs')
const [ outFile, bridge ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 155 options ' + m); process.exit(1) }
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
has(/^info options_item .* name="core.theme.palette" type=str /, 'palette option row')
has(/^info options_toggle ok=1 action=toggle name="core.theme.palette" type=str changed=1 source=key$/,
    'palette toggle log')
has(/^info options_toggle ok=1 action=toggle name="core.theme.mode" type=str changed=1 source=key$/,
    'mode toggle log')
has(/^info host_theme theme=modern-dark source=options palette=modern mode=dark$/,
    'options palette modern apply')
has(/^info host_theme theme=modern-light source=options palette=modern mode=light$/,
    'options mode toggle within modern family')
has(/^info options_set ok=1 action=set name="core.theme.palette" type=str scope=profile .*changed=1 source=script$/,
    'script options set palette')
const j = JSON.parse(fs.readFileSync(bridge, 'utf8'))
if (j.schema !== 'trich-window-state/v1' || j.theme !== 'dark' || j.theme_palette !== 'modern')
  fail('bridge theme/theme_palette mismatch: ' + JSON.stringify(j))
if (!j.option_changes || j.option_changes['core.theme.palette']?.value !== 'modern')
  fail('bridge missing palette option change: ' + JSON.stringify(j.option_changes))
console.log('  options overlay palette/mode toggle + bridge PASS')
NODE

# Profile palette/mode startup + explicit flag override + global/profile layer fallback.
cat >"$CT_DIR/profile-modern.json" <<'JSON'
{"schema":"trich-init/v1","profile":"Modern","options":{"core.theme.palette":"modern","core.theme.mode":"light"},"option_meta":{"core.theme.palette":{"type":"str","enum":["solarized","modern","gruvbox","catppuccin","nord","tokyo","kanagawa","everforest"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"modern"}},"core.theme.mode":{"type":"str","enum":["dark","light"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"light"}}},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
cat >"$CT_DIR/profile-global.json" <<'JSON'
{"schema":"trich-init/v1","profile":"Modern","options":{"core.theme.palette":"solarized","core.theme.mode":"light"},"option_meta":{"core.theme.palette":{"type":"str","enum":["solarized","modern","gruvbox","catppuccin","nord","tokyo","kanagawa","everforest"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"global":"modern","profile":"solarized"}},"core.theme.mode":{"type":"str","enum":["dark","light"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"global":"light","profile":"light"}}},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$CT_DIR/profile-modern.json" "$CT_DIR/profile-global.json"
mkdir -p "$CT_DIR/scripts-p"
cp "$CT_DIR/scripts/options.txt" "$CT_DIR/scripts-p/" 2>/dev/null || true
cat >"$CT_DIR/scripts/pglobal.txt" <<'SCRIPT'
command run options
options select core.theme.palette
options status
options delete profile core.theme.palette
options status
SCRIPT

run_cfg() {
  name=$1
  cfg=$2
  script=${3:-}
  if [ "$#" -ge 3 ]; then
    shift 3
  fi
  if [ -n "$script" ]; then
    mkdir -p "$CT_STEPS/$name"
    set +e
    PATH="$CT_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
      --socket "$CT_SOCK" --token-file "$CT_TOKEN" \
      --host-token-file "$CT_HOSTTOKEN" --role edit \
      --work "$CT_WORK" --profile-config "$cfg" --exit-after-ready \
      --script "$CT_DIR/scripts/$script.txt" \
      --ppm-step-dir "$CT_STEPS/$name" \
      --ppm "$CT_DIR/$name.ppm" --width 800 --height 400 "$@" \
      >"$CT_DIR/$name.out" 2>"$CT_DIR/$name.err"
    rc=$?
    set -e
  else
    set +e
    PATH="$CT_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" \
      WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
      --socket "$CT_SOCK" --token-file "$CT_TOKEN" \
      --host-token-file "$CT_HOSTTOKEN" --role edit \
      --work "$CT_WORK" --profile-config "$cfg" --exit-after-ready \
      --ppm "$CT_DIR/$name.ppm" --width 800 --height 400 "$@" \
      >"$CT_DIR/$name.out" 2>"$CT_DIR/$name.err"
    rc=$?
    set -e
  fi
  [ "$rc" -eq 0 ] || {
    echo "test: 155 cfg $name exited $rc" >&2
    cat "$CT_DIR/$name.out" "$CT_DIR/$name.err" >&2 || true
    exit 1
  }
  require_stage "$CT_DIR/$name.err" ready
}
run_cfg profile-modern "$CT_DIR/profile-modern.json" ""
grep -q '^info host_theme theme=modern-light source=profile palette=modern mode=light$' "$CT_DIR/profile-modern.out" || {
  echo "test: 155 profile modern palette did not apply" >&2
  cat "$CT_DIR/profile-modern.out" >&2; exit 1
}
cat >"$CT_DIR/profile-gruvbox.json" <<'JSON'
{"schema":"trich-init/v1","profile":"Gruvbox","options":{"core.theme.palette":"gruvbox","core.theme.mode":"light"},"option_meta":{"core.theme.palette":{"type":"str","enum":["solarized","modern","gruvbox","catppuccin","nord","tokyo","kanagawa","everforest"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"gruvbox"}},"core.theme.mode":{"type":"str","enum":["dark","light"],"dynamic":true,"source":"profile","shadowed":false,"sensitive":false,"layers":{"profile":"light"}}},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$CT_DIR/profile-gruvbox.json"
run_cfg profile-gruvbox "$CT_DIR/profile-gruvbox.json" ""
grep -q '^info host_theme theme=gruvbox-light source=profile palette=gruvbox mode=light$' "$CT_DIR/profile-gruvbox.out" || {
  echo "test: 155 profile gruvbox palette did not apply" >&2
  cat "$CT_DIR/profile-gruvbox.out" >&2; exit 1
}
run_cfg profile-override "$CT_DIR/profile-modern.json" "" --theme solarized-dark
grep -q '^info host_theme theme=dark source=flag$' "$CT_DIR/profile-override.out" || {
  echo "test: 155 explicit --theme did not override profile palette" >&2
  cat "$CT_DIR/profile-override.out" >&2; exit 1
}
run_cfg pglobal "$CT_DIR/profile-global.json" pglobal
grep -q '^info host_theme theme=light source=profile$' "$CT_DIR/pglobal.out" || {
  echo "test: 155 profile-global startup missing solarized light" >&2
  cat "$CT_DIR/pglobal.out" >&2; exit 1
}
grep -q '^info host_theme theme=modern-light source=options palette=modern mode=light$' "$CT_DIR/pglobal.out" || {
  echo "test: 155 global palette fallback after profile delete missing" >&2
  grep 'host_theme\|options_delete\|options_select' "$CT_DIR/pglobal.out" >&2 || true
  exit 1
}
node - "$CT_DIR/pglobal.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
if (!lines.some(l => /^info options_delete ok=1 action=delete name="core.theme.palette" type=str scope=profile .*effective_scope=global .*changed=1/.test(l))) {
  console.error('test: 155 profile palette delete fallback log missing')
  console.error(lines.filter(l => /options_(delete|item|status)/.test(l)).slice(-12).join('\n'))
  process.exit(1)
}
NODE

# Per-session isolation: new host session stays Solarized dark after switches.
cat >"$CT_DIR/scripts/isolation.txt" <<'SCRIPT'
open-file parser.go 1 1
theme modern-light
SCRIPT
run_svc isolation isolation
run_cfg after-isolation "$CT_CFG" ""
grep -q '^info host_theme theme=dark source=flag$' "$CT_DIR/after-isolation.out" || {
  echo "test: 155 per-session palette toggle leaked into new host" >&2
  cat "$CT_DIR/after-isolation.out" >&2; exit 1
}

# ---------- Surface PPM probes (modern-dark and modern-light) -----------
# Each script exercises a focused host surface; Node checks modern palette
# colors in rendered PPM steps and absence of Solarized backgrounds.
write_scripts() {
  cat >"$CT_DIR/scripts/editor.txt" <<SCRIPT
open-file $CT_WORK/parser.go 1 1
SCRIPT
  cat >"$CT_DIR/scripts/dirpane.txt" <<SCRIPT
open-dir $CT_WORK
pane split vertical parser.go
key A-x
key Escape
key C-x C-f
key Escape
SCRIPT
  cat >"$CT_DIR/scripts/markdown.txt" <<SCRIPT
open-file $CT_WORK/docs/sample.md 1 1
key Enter
SCRIPT
  cat >"$CT_DIR/scripts/man.txt" <<'SCRIPT'
man query body 1
man submit
man wait 5000
SCRIPT
  cat >"$CT_DIR/scripts/code.txt" <<SCRIPT
open-file $CT_WORK/parser.go 1 1
focus ses_main
code-row select 0
SCRIPT
  cat >"$CT_DIR/scripts/vc.txt" <<SCRIPT
open-file $CT_WORK/parser.go 1 1
vc open diff
vc wait 5000
vc open log
vc wait 5000
SCRIPT
  cat >"$CT_DIR/scripts/top.txt" <<'SCRIPT'
command run top
SCRIPT
  cat >"$CT_DIR/scripts/assist.txt" <<SCRIPT
open-file $CT_WORK/parser.go 1 1
assist on
theme modern-light
SCRIPT
}
write_scripts
for surface in editor dirpane markdown man code vc top assist; do
  run_svc "s-${surface}-dark" "$surface" --theme modern-dark
  run_svc "s-${surface}-light" "$surface" --theme modern-light
done
run_svc "s-editor-dark-nosyntax" editor --theme modern-dark --no-syntax

grep -q '^info host_theme theme=modern-dark source=flag palette=modern mode=dark$' "$CT_DIR/s-editor-dark.out" || {
  echo "test: 155 surface dark startup missing" >&2; exit 1
}
grep -q '^info host_theme theme=modern-light source=flag palette=modern mode=light$' "$CT_DIR/s-editor-light.out" || {
  echo "test: 155 surface light startup missing" >&2; exit 1
}
node - "$CT_DIR" "$CT_STEPS" <<'NODE'
const fs = require('fs')
const path = require('path')
const [ dir, stepsRoot ] = process.argv.slice(2)
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() { while (pos < buf.length && buf[pos] <= 32) pos++; const s = pos; while (pos < buf.length && buf[pos] > 32) pos++; return buf.toString('ascii', s, pos) }
  if (tok() !== 'P6') throw new Error('bad ppm')
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  pos += (buf[pos] === 13 ? 2 : 1)
  return { w, h, data: buf.subarray(pos) }
}
function px(im, x, y) { const i = (y * im.w + x) * 3; return [ im.data[i], im.data[i + 1], im.data[i + 2] ] }
function eq(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function count(im, color) {
  let n = 0
  for (let y = 0; y < im.h; y++)
    for (let x = 0; x < im.w; x++)
      if (eq(px(im, x, y), color)) n++
  return n
}
function fail(m) { console.error('test: 155 surfaces ' + m); process.exit(1) }
function stepFiles(name) {
  const d = path.join(stepsRoot, name)
  if (!fs.existsSync(d)) fail('missing step dir ' + name)
  return fs.readdirSync(d).filter(f => /^step-\d+\.ppm$/.test(f)).sort()
    .map(f => ({ name: f, im: readPPM(path.join(d, f)) }))
}
function anyStep(name, fn) {
  const ss = stepFiles(name)
  if (!ss.length) fail('no PPM steps for ' + name)
  return ss.some(s => fn(s.im))
}
const pal = {
  dark: {
    bg: [ 13, 17, 23 ], bar: [ 39, 41, 45 ], text: [ 201, 209, 217 ],
    dim: [ 139, 148, 158 ], emph: [ 240, 246, 252 ], blue: [ 88, 166, 255 ],
    orange: [ 255, 166, 87 ],
    selected: [ 24, 57, 96 ], diffAddBg: [ 16, 55, 19 ], diffDelBg: [ 86, 28, 25 ],
    keyword: [ 255, 123, 114 ], string: [ 126, 231, 135 ], comment: [ 139, 148, 158 ],
    overlay: [ 39, 41, 45 ], prompt: [ 19, 41, 66 ], divider: [ 139, 148, 158 ],
  },
  light: {
    bg: [ 255, 255, 255 ], bar: [ 234, 234, 234 ], text: [ 36, 41, 47 ],
    dim: [ 87, 96, 106 ], emph: [ 31, 35, 40 ], blue: [ 9, 105, 218 ],
    orange: [ 188, 76, 0 ],
    selected: [ 209, 222, 238 ], diffAddBg: [ 210, 240, 219 ], diffDelBg: [ 246, 228, 230 ],
    keyword: [ 207, 34, 46 ], string: [ 17, 99, 41 ], comment: [ 87, 96, 106 ],
    overlay: [ 234, 234, 234 ], prompt: [ 233, 239, 246 ], divider: [ 87, 96, 106 ],
  },
}
const oldBg = [ 0, 43, 54 ], oldLightBg = [ 253, 246, 227 ]
function checkModern(name, theme, checks, description) {
  const p = pal[theme]
  const ss = stepFiles(name)
  let best = null
  for (const s of ss) {
    const im = s.im
    const m = {
      file: s.name,
      bg: count(im, p.bg),
      oldDark: count(im, oldBg),
      oldLight: count(im, oldLightBg),
      colors: checks.map(([ color ]) => count(im, color)),
      mins: checks.map(([ , min ]) => min),
    }
    const ok = m.bg >= 15000 && m.oldDark === 0 && m.oldLight === 0 &&
      m.colors.every((v, i) => v >= m.mins[i])
    if (ok) return
    if (!best || m.bg > best.bg) best = m
  }
  fail(description + ' (' + name + '/' + theme + ') probes missing steps=' +
    ss.length + ' best=' + JSON.stringify(best))
}
for (const theme of [ 'dark', 'light' ]) {
  const p = pal[theme]
  // Editor: tree-sitter keyword/string/comment + background/text/gutter +
  // cursor/active-line/current-gutter orange (todo 164).
  checkModern('s-editor-' + theme, theme, [
    [ p.keyword, 20 ], [ p.string, 20 ], [ p.comment, 20 ],
    [ p.bar, 1000 ], [ p.blue, 2 ], [ p.orange, 2 ],
  ], 'editor syntax/top bar/cursor orange')
  const synColor = (state, color) => Math.max(0, ...stepFiles(state).map(s => count(s.im, color)))
  const edSynKw = synColor('s-editor-dark', pal.dark.keyword)
  const edNoKw = synColor('s-editor-dark-nosyntax', pal.dark.keyword)
  if (edSynKw <= edNoKw)
    fail('--no-syntax did not remove modern keyword pixels syn=' + edSynKw +
      ' no=' + edNoKw +
      ' synSteps=' + JSON.stringify(stepFiles('s-editor-dark').map(s => [s.name, count(s.im, pal.dark.keyword), count(s.im, pal.dark.comment)])) +
      ' noSteps=' + JSON.stringify(stepFiles('s-editor-dark-nosyntax').map(s => [s.name, count(s.im, pal.dark.keyword), count(s.im, pal.dark.comment)])))
  if (synColor('s-editor-dark-nosyntax', pal.dark.bg) < 15000)
    fail('--no-syntax modern background missing')
  // Dir selected row + split pane focus top/divider + execute overlay + open prompt.
  checkModern('s-dirpane-' + theme, theme, [
    [ p.selected, 100 ], [ p.blue, 100 ], [ p.divider, 50 ],
  ], 'Dir selected row/split focus/divider')
  checkModern('s-dirpane-' + theme, theme, [
    [ p.overlay, 5000 ], [ p.prompt, 500 ], [ p.blue, 100 ],
  ], 'execute overlay')
  checkModern('s-dirpane-' + theme, theme, [
    [ p.prompt, 1000 ], [ p.blue, 100 ],
  ], 'open-file prompt')
  // Markdown rendered view.
  checkModern('s-markdown-' + theme, theme, [
    [ p.text, 20 ], [ p.emph, 20 ], [ p.blue, 2 ],
  ], 'markdown styles/links/code')
  // Man rendered view.
  checkModern('s-man-' + theme, theme, [
    [ p.text, 20 ], [ p.emph, 20 ], [ p.blue, 2 ],
  ], 'man headings/body/links')
  // Code diff rows (fixture Code session); row selection intentionally has no
  // per-row background highlight.
  checkModern('s-code-' + theme, theme, [
    [ p.diffAddBg, 20 ], [ p.diffDelBg, 20 ],
  ], 'Code diff add/del rows')
  // VC diff/log rows.
  checkModern('s-vc-' + theme, theme, [
    [ p.diffAddBg, 20 ], [ p.text, 20 ], [ p.bar, 1000 ],
  ], 'VC diff/log')
  // Top/processes surface.
  checkModern('s-top-' + theme, theme, [
    [ p.text, 20 ], [ p.bar, 1000 ], [ p.blue, 2 ],
  ], 'top/processes')
  // Assist sidebar + footer.
  checkModern('s-assist-' + theme, theme, [
    [ p.text, 20 ], [ p.bar, 1000 ], [ p.blue, 2 ],
  ], 'Assist sidebar/footer')
}
// Assist cache/hash invalidation across palette switch in one host run.
const assistOut = fs.readFileSync(path.join(dir, 's-assist-dark.out'), 'utf8').split('\n')
const assistLines = assistOut.filter(l => l.startsWith('info host_assist '))
if (!assistLines.some(l => / theme=modern-dark /.test(l)))
  fail('assist dark theme log missing')
if (!assistLines.some(l => / theme=modern-light /.test(l)))
  fail('assist theme switch log missing')
if (!assistLines.some(l => /dir_footer|footer_cells|footer_rows/.test(l)))
  fail('assist footer metadata missing')
const assistThemes = new Set(assistLines.filter(l => /visible=1 enabled=1/.test(l))
  .map(l => (l.match(/ theme=(modern-[a-z]+) /) || [])[1]).filter(Boolean))
if (assistThemes.size < 2)
  fail('assist log did not re-emit for both modern themes: ' +
    JSON.stringify([...assistThemes]))
const sharedHash = assistLines.filter(l => /visible=1 enabled=1/.test(l) &&
  / theme=modern-dark /.test(l)).map(l => (l.match(/hash=([0-9a-f]+)/) || [])[1])
if (!sharedHash.length)
  fail('assist hash metadata missing')
const switchOut = fs.readFileSync(path.join(dir, 'switch.out'), 'utf8').split('\n')
if (!switchOut.some(l => / theme=modern-light /.test(l)) &&
    !switchOut.some(l => / theme=modern-dark /.test(l)))
  fail('theme switch logs missing')
// Verify modern-switch PPM steps differ from Solarized steps in the switch run.
const swSteps = stepFiles('switch')
let sawModernOnly = false, sawSolarizedOnly = false
for (const s of swSteps) {
  if (count(s.im, pal.dark.bg) > 10000) sawModernOnly = true
  if (count(s.im, oldBg) > 10000) sawSolarizedOnly = true
}
if (!sawModernOnly || !sawSolarizedOnly)
  fail('switch run did not render both modern and Solarized backgrounds')
console.log('  modern-dark/light surface PPM + Assist cache/hash probes PASS')
NODE

# Token/secret non-leak over all outputs and workspace.
if grep -Fq "$CT_TOKEN_VALUE" "$CT_DIR"/*.out "$CT_DIR"/*.err \
   "$CT_DIR"/core/*.out "$CT_DIR"/core/*.err "$CT_WORK"/*.go \
   "$CT_WORK"/docs/sample.md 2>/dev/null; then
  echo "test: 155 capability token leaked into output/workspace" >&2
  exit 1
fi
if [ -n "$CT_HOSTTOKEN_VALUE" ] && grep -Fq "$CT_HOSTTOKEN_VALUE" \
   "$CT_DIR"/*.out "$CT_DIR"/*.err "$CT_DIR"/core/*.out "$CT_DIR"/core/*.err 2>/dev/null; then
  echo "test: 155 host token leaked into output" >&2
  exit 1
fi

# Clean service shutdown (no spawned processes left behind).
cat >"$CT_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CT_SOCK" --token-file "$CT_TOKEN" --role command \
  --session ses_ct155_quit <"$CT_DIR/quit.jsonl" \
  >"$CT_DIR/quit.out" 2>"$CT_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: 155 service quit exit want 0 got $rc" >&2
  cat "$CT_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$CT_SOCK" ] && [ ! -e "$CT_TOKEN" ] || {
  echo "test: 155 service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 155 color themes modern palette/switching/options/profile/PPM/logs/isolation"
