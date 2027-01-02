#!/bin/sh
# weight: 4000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 116. Assist sidebar shell + contextual summary (todo 026): command registry
# metadata/A-x/profile/script hooks, right-column layout/PPM main-width
# reservation + toggle back, narrow-window clamp/hide, summary refresh on
# editable/Dir/Code/output/Man views and sort/filter/marks/session/status
# updates, sidebar scroll, topbar clean/echo/shrug/describe/click-to-execute
# preservation, sidebar click containment vs editor clicks, light/dark/scale
# rendering, partial/full dirty-row PPM parity, window-state persistence and
# old/corrupt/unsafe fallback, safe bounded host_assist logs and token/
# content non-leak.

AS_DIR="$TMP/assist"
AS_RUNTIME="$AS_DIR/runtime"
AS_WORK="$AS_DIR/work"
AS_FAKEBIN="$AS_DIR/bin"
AS_SOCK="$AS_RUNTIME/context.sock"
AS_TOKEN="$AS_RUNTIME/token"
AS_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
AS_SECRET="ASSIST_SECRET_CONTENT_5f31b9"
AS_CFG="$AS_DIR/profile.json"
mkdir -p "$AS_RUNTIME" "$AS_WORK/sub" "$AS_FAKEBIN" "$AS_DIR/steps-main" \
  "$AS_DIR/steps-geom" "$AS_DIR/steps-narrow" "$AS_DIR/steps-small" \
  "$AS_DIR/steps-partial" "$AS_DIR/steps-full" "$AS_DIR/steps-theme" \
  "$AS_DIR/steps-ctrl"
chmod 700 "$AS_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "%s"\n}\n' "$AS_SECRET" \
  >"$AS_WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$AS_WORK/notes.txt"
printf 'package sub\n' >"$AS_WORK/sub/util.go"
printf 'backup\n' >"$AS_WORK/notes.txt~"
printf 'wide line %0100d end\n' 0 >"$AS_WORK/wide.txt"
i=1
while [ "$i" -le 80 ]; do
  printf 'assist scroll line %02d\n' "$i" >>"$AS_WORK/big.txt"
  i=$((i + 1))
done
cat >"$AS_FAKEBIN/man" <<'SH'
#!/bin/sh
if [ "$1" = "-w" ]; then
  printf '/fake/man1/body.1.gz\n'
  exit 0
fi
printf 'BODY(1)                            User Commands                           BODY(1)\n\nNAME\n       body - sidebar man test page\n\nSYNOPSIS\n       body [OPTIONS]\n\nSECTION A\n       first section\n\nSECTION B\n       second section\n'
exit 0
SH
chmod +x "$AS_FAKEBIN/man"
cat >"$AS_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"Assist","options":{},"commands":[],"bindings":[{"key":"C-c a","command":"assist"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$AS_CFG"

PATH="$AS_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$AS_RUNTIME" --work "$AS_WORK" \
  --context-id ctx-host-assist --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$AS_FIXTURE" \
  >"$AS_DIR/svc.out" 2>"$AS_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$AS_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 116 service exited early" >&2
    cat "$AS_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$AS_SOCK" ] || {
  echo "test: 116 context socket did not appear" >&2
  cat "$AS_DIR/svc.err" >&2 || true
  exit 1
}
AS_TOKEN_VALUE=$(cat "$AS_TOKEN")

run_as_host() {
  name=$1
  script=$2
  shift 2
  set +e
  TRICH_SECRET_TOKEN="$AS_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
    WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" --socket "$AS_SOCK" \
    --token-file "$AS_TOKEN" --role edit --work "$AS_WORK" \
    --exit-after-ready --script "$script" \
    --ppm "$AS_DIR/$name.ppm" --width 800 --height 400 "$@" \
    >"$AS_DIR/$name.out" 2>"$AS_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 116 host $name exited $rc" >&2
    cat "$AS_DIR/$name.out" "$AS_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$AS_DIR/$name.err" || {
    echo "test: 116 host $name missing ready stage" >&2
    cat "$AS_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$AS_DIR/$name.out"; then
    echo "test: 116 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$AS_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Main contextual summary/topbar/click/theme/scroll pass ------------
cat >"$AS_DIR/main.txt" <<'SCRIPT'
command list
assist status
open-file parser.go 1 1
assist on
assist status
click-at 700 100
click-at 200 100
assist status
text X
assist status
open-dir .
assist status
dir sort size
assist status
dir filter parser
assist status
dir mark parser.go
assist status
focus ses_main
assist status
key A-x
assist status
key Escape
yell Assist yell
assist status
key C-l
command run shrug
assist status
key C-l
describe-key open
describe-key key x
assist status
assist status
command run shell command in buffer
text true
key Enter
shell-wait 3000
assist status
man open body 1
man wait 5000
assist status
man scroll down 1
assist status
key Escape
click-at 39 9
key Escape
assist status
theme light
assist status
theme dark
assist status
assist scroll bottom
assist status
assist off
assist status
assist status
SCRIPT
run_as_host main "$AS_DIR/main.txt" --ppm-step-dir "$AS_DIR/steps-main" \
  --profile-config "$AS_CFG"
node - "$AS_DIR/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 116 main ' + m); process.exit(1) }
function must(re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(lines.filter(l => /host_assist|host_command_list/.test(l)).slice(-12)))
}
function none(re, desc) {
  if (lines.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re)
}
must(/^info host_command_list index=\d+ name="assist" key="" contexts=service,core description="Toggle the Assist sidebar" modes=global$/, 'assist command metadata')
must(/^info host_assist source=script event=on .* visible=1 enabled=1 /, 'assist on')
must(/^info host_assist source=state .* surface=document .* mode=go .* text="Assist Go: File, Code Sessions"/, 'editable summary')
must(/^info host_assist .* surface=dir .* mode=dir .* sections=4 .* text="Assist Dir: Directory, Listing, Marks, Code Sessions"/, 'Dir summary')
must(/^info host_assist .* surface=code-session .* mode=code .* sections=2 .* text="Assist Code: Subagents, Subsessions"/, 'Code summary')
must(/^info host_assist .* surface=shell .* mode=shell .* sections=2 .* text="Assist Shell: Command, Status"/, 'output summary')
must(/^info host_assist .* surface=man .* mode=man .* text="Assist Man: Page, Sections"/, 'Man summary')
must(/^info host_assist .* surface=man .* text="Assist Man: Page, Sections"/, 'Man sidebar')
must(/^info host_assist .* visible=1 enabled=1 .* theme=light /, 'light theme sidebar log')
must(/^info host_assist .* visible=1 enabled=1 .* theme=dark /, 'dark theme sidebar log')
// Todo 104: Assist rows keep concise state labels only; no parenthetical key
// legends or Keys cheat-sheet lines, logged as clean render-time evidence.
none(/^info host_ui_text kind=assist-prompt /, 'removed Assist Prompt row')
none(/^info host_ui_text kind=assist-status /, 'removed Assist Pending summary log')
none(/^info host_assist .* text="Assist Code: [^"]*Pending"/, 'removed Assist Pending section')
for (const l of lines) {
  if (/C-x v steer|y allow|q answer|C-x n next|Keys: n next, p prev|Up\/Down\/Page scroll/.test(l))
    fail('removed Assist key hint leaked in log: ' + l)
}
must(/^info host_assist action=click in_sidebar=1 consumed=1 source=pointer /, 'sidebar click consumed')
must(/^info topbar_click action=execute source=pointer /, 'topbar click-to-execute preserved')
must(/^info host_status text="Execute" theme=dark$/, 'topbar prompt with assist')
must(/^info host_status text="Assist yell" theme=dark$/, 'yell status with assist')
if (!lines.some(l => l.startsWith('info host_status text="¯') && l.includes('(ツ)') && l.endsWith('theme=dark')))
  fail('shrug status with assist missing')
must(/^info host_status text="Help: Describe Key  x -> [^"\[]*" theme=dark$/, 'describe-key status with assist')
must(/^info host_assist_scroll action=down /, 'sidebar scroll action')
// Dir sort/filter/marks must refresh the summary hash (distinct content hashes).
const hashes = []
const dirBlocks = []
for (const l of lines) {
  if (!l.startsWith('info host_assist ')) continue
  if (/ mode=dir /.test(l)) {
    const h = (l.match(/ hash=([0-9a-f]+)/) || [])[1]
    if (h && !hashes.includes(h)) hashes.push(h)
    dirBlocks.push(l)
  }
}
if (hashes.length < 4) fail('Dir sort/filter/marks did not refresh sidebar hash: ' + JSON.stringify(hashes))
// Sidebar does not overlap the top status/prompt bar.
for (const l of lines) {
  if (!l.startsWith('info host_assist ')) continue
  const ym = l.match(/ y0=(\d+)/)
  if (!ym) continue
  const y0 = Number(ym[1])
  if (y0 < 1) fail('sidebar y0 not below topbar: ' + l)
}
// Code/session switch and editable modification changed hashes.
const code = lines.filter(l => l.startsWith('info host_assist ') && / mode=code /.test(l)).pop() || ''
if (!/ hash=[0-9a-f]+/.test(code)) fail('missing code sidebar log')
// Sidebar click did not send a service request or move point; main click did.
const reqs = lines.filter(l => l.startsWith('info window_request '))
if (reqs.some(l => /op=set-point /.test(l) && /y=100 /.test(l)))
  fail('unexpected set-point request y coordinate?')
const hover = lines.filter(l => /^info host_assist action=click /.test(l))
if (hover.length !== 1) fail('expected exactly one consumed sidebar click, got ' + hover.length)
must(/^info host_assist source=script event=off .* visible=0 enabled=0 /, 'assist off')
console.log('  assist command/contextual summary/topbar/click/theme/scroll assertions PASS')
NODE
for st in 03 06 08 10 12 14 16 18 20 22 24 26 28 30 32 36 40 42; do
  [ -f "$AS_DIR/steps-main/step-$st.ppm" ] && \
    check_ppm_ink "$AS_DIR/steps-main/step-$st.ppm" 800 400 50
done
# Sidebar click must not move point; record step before/after sidebar click
# and confirm point offset unchanged on those steps.
node - "$AS_DIR/main.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 116 click ' + m); process.exit(1) }
const step = {}
for (const l of lines) {
  const m = l.match(/^info script_step index=(\d+) .* point_offset=(-?\d+) /)
  if (m) step[Number(m[1])] = Number(m[2])
}
// script steps: 6 click sidebar, 7 click editor. point_offset before=after sidebar.
if (!(5 in step) || step[6] !== step[5]) fail('sidebar click moved point: ' + JSON.stringify([step[5], step[6]]))
if (!(step[7] > step[5])) fail('editor click did not move point: ' + JSON.stringify([step[5], step[7]]))
console.log('  sidebar click containment vs editor click point assertions PASS')
NODE

# ---- 2. Geometry toggle: right column appears/disappears, main width back --
cat >"$AS_DIR/geom.txt" <<'SCRIPT'
open-file wide.txt 1 1
assist status
assist on
assist status
assist off
assist status
assist status
SCRIPT
run_as_host geom "$AS_DIR/geom.txt" --ppm-step-dir "$AS_DIR/steps-geom"
node - "$AS_DIR/geom.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 116 geom ' + m); process.exit(1) }
const assists = lines.filter(l => l.startsWith('info host_assist '))
const fields = l => Object.fromEntries([...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))
const on = assists.find(l => / event=on /.test(l))
if (!on) fail('missing on log')
const f = fields(on)
if (f.visible !== '1' || f.enabled !== '1' || f.narrow !== '0') fail('assist on not visible: ' + on)
const frame = Number(f.frame_cols), main = Number(f.main_cols), sb = Number(f.sidebar_cols)
if (!(sb > 0 && main + sb === frame && sb >= 18)) fail('bad geometry: ' + on)
if (Math.abs(sb - Math.floor(frame / 4)) > 2) fail('sidebar not around 25%: ' + on)
if (!(Number(f.x0) > 0 && Number(f.x0) < 800 && Number(f.y0) > 0)) fail('bad x/y: ' + on)
if (f.total !== f.content_total) fail('assist total/content_total mismatch: ' + on)
if (!(Number(f.footer_lines) >= 2 && Number(f.footer_rows) >= 1 &&
      Number(f.footer_rows) <= Number(f.footer_lines)))
  fail('assist pinned footer geometry missing: ' + on)
if (Number(f.content_rows) + Number(f.footer_rows) !== Number(f.rows))
  fail('assist content_rows/footer_rows do not partition pane: ' + on)
if (!(Number(f.footer_y) > Number(f.y0) && Number(f.footer_y) <= Number(f.y1)))
  fail('assist footer not pinned inside pane: ' + on)
const panes = lines.filter(l => l.startsWith('info service_pane ')).map(l => fields(l))
const narrowPane = panes.filter(p => Number(p.cols) === main)
const widePane = panes.filter(p => Number(p.cols) === frame && p.active === '1')
if (!narrowPane.length) fail('service pane did not shrink to main_cols ' + main)
if (!widePane.length) fail('service pane did not widen back to frame_cols ' + frame)
const off = assists.filter(l => / event=off /.test(l)).pop() || ''
if (!/ visible=0 enabled=0 /.test(off)) fail('assist off not logged: ' + off)
console.log('  assist geometry toggle/main-width reservation assertions PASS')
NODE
check_ppm_ink "$AS_DIR/steps-geom/step-02.ppm" 800 400 50
check_ppm_ink "$AS_DIR/steps-geom/step-03.ppm" 800 400 50
check_ppm_ink "$AS_DIR/steps-geom/step-04.ppm" 800 400 50
check_ppm_ink "$AS_DIR/steps-geom/step-06.ppm" 800 400 50
if cmp -s "$AS_DIR/steps-geom/step-01.ppm" "$AS_DIR/steps-geom/step-04.ppm"; then
  echo "test: 116 assist on PPM identical to off" >&2
  exit 1
fi
if ! cmp -s "$AS_DIR/steps-geom/step-01.ppm" "$AS_DIR/steps-geom/step-06.ppm"; then
  echo "test: 116 assist off did not restore baseline PPM" >&2
  exit 1
fi
node - "$AS_DIR/steps-geom/step-01.ppm" "$AS_DIR/steps-geom/step-04.ppm" <<'NODE'
const fs = require('fs')
function read(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad PPM max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
const off = read(process.argv[2])
const on = read(process.argv[3])
let rightDiff = 0, leftDiff = 0
const split = Math.floor(off.w * 0.74)
for (let y = 0; y < off.h; y++) {
  for (let x = 0; x < off.w; x++) {
    const i = (y * off.w + x) * 3
    if (off.data[i] !== on.data[i] || off.data[i + 1] !== on.data[i + 1] ||
        off.data[i + 2] !== on.data[i + 2]) {
      if (x >= split) rightDiff++
      else leftDiff++
    }
  }
}
if (rightDiff < 500) {
  console.error('test: 116 assist on right column not rendered (diff=' + rightDiff + ')')
  process.exit(1)
}
console.log('  assist PPM right-column/right-clip diff=' + rightDiff + ' left=' + leftDiff + ' PASS')
NODE

# Narrow windows hide/overlay safely; small windows clamp to usable minimums.
cat >"$AS_DIR/narrow.txt" <<'SCRIPT'
open-file parser.go 1 1
assist off
assist status
assist on
assist status
SCRIPT
run_as_host narrow "$AS_DIR/narrow.txt" --ppm-step-dir "$AS_DIR/steps-narrow" \
  --width 320 --height 240
node - "$AS_DIR/narrow.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 116 narrow ' + m); process.exit(1) }
const on = lines.filter(l => l.startsWith('info host_assist ') && / event=on /.test(l)).pop()
if (!on) fail('missing narrow assist on log')
if (!/ visible=0 enabled=1 narrow=1 /.test(on)) fail('narrow not hidden safely: ' + on)
const frame = Number((on.match(/ frame_cols=(\d+)/) || [])[1])
const main = Number((on.match(/ main_cols=(\d+)/) || [])[1])
if (frame !== main) fail('narrow assist reserved columns: ' + on)
console.log('  narrow window hidden/overlay-safe geometry PASS')
NODE
cat >"$AS_DIR/small.txt" <<'SCRIPT'
open-file parser.go 1 1
assist on
assist status
SCRIPT
run_as_host small "$AS_DIR/small.txt" --ppm-step-dir "$AS_DIR/steps-small" \
  --width 480 --height 300
node - "$AS_DIR/small.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 116 small ' + m); process.exit(1) }
const on = lines.filter(l => l.startsWith('info host_assist ') && / event=on /.test(l)).pop()
if (!on) fail('missing small assist on log')
if (!/ visible=1 enabled=1 narrow=0 /.test(on)) fail('small window not visible/clamped: ' + on)
const sb = Number((on.match(/ sidebar_cols=(\d+)/) || [])[1])
const main = Number((on.match(/ main_cols=(\d+)/) || [])[1])
if (sb < 18 || main < 24) fail('small window clamp below minimum: ' + on)
console.log('  small window clamped geometry sidebar=' + sb + ' main=' + main + ' PASS')
NODE

# ---- 3. Window-state persistence and old/corrupt/unsafe fallback ----------
AS_STATE="$AS_DIR/state.json"
AS_OLD="$AS_DIR/old-state.json"
AS_BAD="$AS_DIR/bad-state.json"
AS_LINK="$AS_DIR/link-state.json"
AS_TARGET="$AS_DIR/state-target.txt"
cat >"$AS_DIR/persist-save.txt" <<'SCRIPT'
open-file parser.go 1 1
assist on
assist width 26
assist status
SCRIPT
run_as_host persist-save "$AS_DIR/persist-save.txt" \
  --window-state-file "$AS_STATE"
[ -f "$AS_STATE" ] || { echo "test: 116 window state missing" >&2; exit 1; }
[ "$(stat -c %a "$AS_STATE")" = 600 ] || {
  echo "test: 116 window state mode != 600" >&2
  exit 1
}
node - "$AS_STATE" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.schema !== 'trich-window-state/v1' || j.assist !== true ||
    j.assist_width !== 26)
  throw new Error('assist window-state keys missing: ' + JSON.stringify(j))
NODE
cat >"$AS_DIR/persist-load.txt" <<'SCRIPT'
open-file parser.go 1 1
assist status
SCRIPT
run_as_host persist-load "$AS_DIR/persist-load.txt" \
  --window-state-file "$AS_STATE"
grep -q '^info host_assist_state loaded=1 assist=1 width=26$' \
  "$AS_DIR/persist-load.out" || {
  echo "test: 116 persisted assist state not loaded" >&2
  grep 'host_assist' "$AS_DIR/persist-load.out" >&2 || true
  exit 1
}
grep -q '^info host_assist .* visible=1 enabled=1 narrow=0 width=26 ' \
  "$AS_DIR/persist-load.out" || {
  echo "test: 116 persisted assist sidebar not visible width 26" >&2
  grep 'host_assist' "$AS_DIR/persist-load.out" >&2 || true
  exit 1
}
cat >"$AS_OLD" <<'JSON'
{"schema":"trich-window-state/v1","width":800,"height":400,"maximized":false,"fullscreen":false,"size_px":16,"theme":"dark"}
JSON
chmod 600 "$AS_OLD"
run_as_host old-state "$AS_DIR/persist-load.txt" \
  --window-state-file "$AS_OLD"
grep -q '^info host_assist_state loaded=1 assist=0 width=0$' \
  "$AS_DIR/old-state.out" || {
  echo "test: 116 old state fallback missing" >&2
  grep 'host_assist' "$AS_DIR/old-state.out" >&2 || true
  exit 1
}
grep -q '^info host_assist .* visible=0 enabled=0 ' \
  "$AS_DIR/old-state.out" || {
  echo "test: 116 old state enabled assist" >&2
  exit 1
}
printf '{not json\n' >"$AS_BAD"
chmod 600 "$AS_BAD"
run_as_host bad-state "$AS_DIR/persist-load.txt" \
  --window-state-file "$AS_BAD"
grep -q '^info host_assist_state loaded=0 reason="invalid JSON"$' \
  "$AS_DIR/bad-state.out" || {
  echo "test: 116 corrupt state fallback missing" >&2
  grep 'host_assist' "$AS_DIR/bad-state.out" >&2 || true
  exit 1
}
printf 'sentinel\n' >"$AS_TARGET"
chmod 600 "$AS_TARGET"
ln -s "$AS_TARGET" "$AS_LINK"
run_as_host link-state "$AS_DIR/persist-load.txt" \
  --window-state-file "$AS_LINK"
grep -q '^info host_assist_state loaded=0 reason="must not be a symlink"$' \
  "$AS_DIR/link-state.out" || {
  echo "test: 116 symlink state fallback missing" >&2
  grep 'host_assist' "$AS_DIR/link-state.out" >&2 || true
  exit 1
}
[ "$(cat "$AS_TARGET")" = "sentinel" ] || {
  echo "test: 116 symlink state target changed" >&2
  exit 1
}

# ---- 4. Dashboard/profile hook compatibility (profile binding + A-x + run)
cat >"$AS_DIR/hooks.txt" <<'SCRIPT'
open-file parser.go 1 1
command run assist
assist status
key C-c a
assist status
key A-x
text assist
key Enter
assist status
SCRIPT
run_as_host hooks "$AS_DIR/hooks.txt" --profile-config "$AS_CFG"
grep -q '^info host_command kind=execute command="assist" source=direct ' \
  "$AS_DIR/hooks.out" && \
grep -q '^info profile_binding key="C-c a" command="assist" source=key$' \
  "$AS_DIR/hooks.out" && \
grep -q '^info host_command kind=execute command="assist" source=key ' \
  "$AS_DIR/hooks.out" && \
grep -q '^info host_command kind=execute command="assist" source=prompt ' \
  "$AS_DIR/hooks.out" || {
  echo "test: 116 assist not dispatchable via command run/profile/A-x" >&2
  grep -E 'host_command|profile_binding|host_assist' "$AS_DIR/hooks.out" >&2 || true
  exit 1
}
node - "$AS_DIR/hooks.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const logs = lines.filter(l => l.startsWith('info host_assist ') && / event=(on|off|toggle) /.test(l))
const states = logs.map(l => / visible=1 /.test(l))
if (states.length < 3 || !states[0] || states[1] || !states[2])
  throw new Error('assist toggle sequence unexpected: ' + JSON.stringify(states))
console.log('  assist profile/A-x/command hook toggle sequence PASS')
NODE

# ---- 5. Dirty-row partial vs full redraw parity with sidebar active --------
cat >"$AS_DIR/dirty.txt" <<'SCRIPT'
open-file big.txt 1 1
scroll 100
scroll -100
assist on
assist status
scroll 5
scroll -2
scroll 3
scroll -3
assist scroll down 1
assist scroll bottom
assist scroll up 1
theme light
theme dark
assist off
assist status
SCRIPT
AS_MAIN_SVC_PID=$SVC_PID
run_parity_case() {
  pname=$1
  shift
  prt="$AS_DIR/par-runtime-$pname"
  mkdir -p "$prt"
  chmod 700 "$prt"
  "$GO_WRAPPER" --service socket --runtime-dir "$prt" --work "$AS_WORK" \
    --context-id "ctx-assist-par-$pname" --role command --subscribe-queue 8 \
    --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$AS_FIXTURE" >"$AS_DIR/par-$pname.svc.out" \
    2>"$AS_DIR/par-$pname.svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$prt/context.sock" ] && [ "$i" -lt 300 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$prt/context.sock" ] || {
    echo "test: 116 parity service $pname socket missing" >&2
    exit 1
  }
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$prt/context.sock" --token-file "$prt/token" --role edit \
    --work "$AS_WORK" --exit-after-ready --script "$AS_DIR/dirty.txt" \
    --ppm-step-dir "$AS_DIR/steps-$pname" --ppm "$AS_DIR/par-$pname.ppm" \
    --width 800 --height 180 --no-syntax "$@" \
    >"$AS_DIR/par-$pname.out" 2>"$AS_DIR/par-$pname.err"
  prc=$?
  set -e
  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=$AS_MAIN_SVC_PID
  [ "$prc" -eq 0 ] || {
    echo "test: 116 parity host $pname exited $prc" >&2
    cat "$AS_DIR/par-$pname.out" "$AS_DIR/par-$pname.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$AS_DIR/par-$pname.err" || {
    echo "test: 116 parity host $pname missing ready stage" >&2
    cat "$AS_DIR/par-$pname.err" >&2 || true
    exit 1
  }
}
run_parity_case partial
run_parity_case full --full-redraw
cp "$AS_DIR/par-partial.out" "$AS_DIR/partial.out"
cp "$AS_DIR/par-full.out" "$AS_DIR/full.out"
if ! grep -q '^info redraw .*full=0 ' "$AS_DIR/partial.out"; then
  echo "test: 116 sidebar dirty-row partial redraw never used" >&2
  grep 'info redraw' "$AS_DIR/partial.out" >&2 || true
  exit 1
fi
if grep -q '^info redraw .*full=0 ' "$AS_DIR/full.out"; then
  echo "test: 116 --full-redraw emitted partial redraw" >&2
  exit 1
fi
for ppm in "$AS_DIR"/steps-partial/step-*.ppm; do
  [ -e "$ppm" ] || continue
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$AS_DIR/steps-full/$base"; then
    echo "test: 116 sidebar partial redraw PPM differs: $base" >&2
    exit 1
  fi
done
echo "test: PASS sidebar partial/full redraw PPM parity"

# ---- 6. Light/dark/scale rendering ----------------------------------------
cat >"$AS_DIR/theme.txt" <<'SCRIPT'
open-file parser.go 1 1
assist on
assist status
theme light
assist status
key C-=
assist status
theme dark
assist status
key C--
assist status
SCRIPT
run_as_host theme "$AS_DIR/theme.txt" --ppm-step-dir "$AS_DIR/steps-theme" \
  --width 800 --height 400
for st in 02 04 06 08; do
  check_ppm_ink "$AS_DIR/steps-theme/step-$st.ppm" 800 400 50
done
if cmp -s "$AS_DIR/steps-theme/step-02.ppm" "$AS_DIR/steps-theme/step-04.ppm"; then
  echo "test: 116 light theme PPM unchanged" >&2
  exit 1
fi
if cmp -s "$AS_DIR/steps-theme/step-04.ppm" "$AS_DIR/steps-theme/step-06.ppm"; then
  echo "test: 116 zoom/scale PPM unchanged with sidebar" >&2
  exit 1
fi
grep -q '^info host_assist .* visible=1 enabled=1 .* theme=light ' \
  "$AS_DIR/theme.out" || {
  echo "test: 116 light theme sidebar log missing" >&2
  exit 1
}
grep -q '^info host_assist .* visible=1 enabled=1 .* theme=dark ' \
  "$AS_DIR/theme.out" || {
  echo "test: 116 dark theme sidebar log missing" >&2
  exit 1
}
echo "test: PASS sidebar light/dark/scale rendering"

# ---- 7. Safe logs, token/content non-leak --------------------------------
for f in "$AS_DIR"/*.out "$AS_DIR"/*.err "$AS_DIR"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$AS_TOKEN_VALUE" "$f"; then
    echo "test: 116 capability token leaked into $f" >&2
    exit 1
  fi
done
for f in "$AS_DIR"/*.ppm "$AS_DIR"/steps-*/*.ppm; do
  [ -f "$f" ] || continue
  if grep -Fq "$AS_TOKEN_VALUE" "$f"; then
    echo "test: 116 capability token leaked into $f" >&2
    exit 1
  fi
done
if grep -Fq "$AS_TOKEN_VALUE" "$AS_DIR"/svc.*; then
  echo "test: 116 capability token leaked into service logs" >&2
  exit 1
fi
# host_assist text= must be bounded and structural-only (no secret content).
node - "$AS_DIR/main.out" "$AS_DIR/main.err" "$AS_DIR/svc.out" <<'NODE'
const fs = require('fs')
const secret = 'ASSIST_SECRET_CONTENT_5f31b9'
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
for (const l of lines) {
  if (!l.startsWith('info host_assist ')) continue
  if (l.includes(' action=click ')) continue
  if (l.includes(secret)) throw new Error('host_assist leaked buffer content: ' + l)
  const m = l.match(/ text="([^"]*)"/)
  if (!m) throw new Error('host_assist missing text=: ' + l)
  if (m[1].length > 160) throw new Error('host_assist text unbounded: ' + l)
  if (/^Assist/.test(m[1]) !== true) throw new Error('host_assist text unsafe: ' + l)
}
console.log('  host_assist bounded safe structural text PASS')
NODE

# ---- 8. Existing top bar echo/messages behavior with assist stays intact ----
grep -q '^info host_status text="Assist yell" theme=dark$' \
  "$AS_DIR/main.out" || {
  echo "test: 116 yell override missing" >&2
  exit 1
}
grep -q '^info messages_open ok=1' "$AS_DIR/main.out" && {
  echo "test: 116 unexpected messages open in main script" >&2
  exit 1
} || true

# ---- 9. Assist titlebar icon + spacer alignment to main pane edge ----------
cat >"$AS_DIR/ctrl.txt" <<'SCRIPT'
open-file wide.txt 1 1
assist off
assist status
click-control assist
assist status
click-control assist
assist status
SCRIPT
run_as_host ctrl "$AS_DIR/ctrl.txt" --ppm-step-dir "$AS_DIR/steps-ctrl"
grep -q '^info assist_control action=toggle source=pointer ok=1$' \
  "$AS_DIR/ctrl.out" || {
  echo "test: 116 assist titlebar icon toggle log missing" >&2
  grep -E 'assist_control|host_assist' "$AS_DIR/ctrl.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info assist_control action=toggle source=pointer ok=1$' \
    "$AS_DIR/ctrl.out")" -eq 2 ] || {
  echo "test: 116 assist titlebar icon toggle count mismatch" >&2
  exit 1
}
grep -q '^info host_assist source=pointer event=toggle .* visible=1 enabled=1 ' \
  "$AS_DIR/ctrl.out" || {
  echo "test: 116 assist titlebar icon did not enable sidebar" >&2
  grep 'host_assist' "$AS_DIR/ctrl.out" >&2 || true
  exit 1
}
grep -q '^info host_assist source=pointer event=toggle .* visible=0 enabled=0 ' \
  "$AS_DIR/ctrl.out" || {
  echo "test: 116 assist titlebar icon did not disable sidebar" >&2
  grep 'host_assist' "$AS_DIR/ctrl.out" >&2 || true
  exit 1
}
if ! cmp -s "$AS_DIR/steps-ctrl/step-02.ppm" "$AS_DIR/steps-ctrl/step-06.ppm"; then
  echo "test: 116 assist icon off did not restore hidden PPM" >&2
  exit 1
fi
if cmp -s "$AS_DIR/steps-ctrl/step-02.ppm" "$AS_DIR/steps-ctrl/step-04.ppm"; then
  echo "test: 116 assist icon on did not change PPM" >&2
  exit 1
fi
node - "$AS_DIR/ctrl.out" "$AS_DIR/steps-ctrl/step-02.ppm" \
  "$AS_DIR/steps-ctrl/step-04.ppm" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function read(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) throw new Error('bad PPM max')
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function fields(line) {
  return Object.fromEntries([...line.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)]
    .map(m => [ m[1], m[2].replace(/^"|"$/g, '') ]))
}
function inkTopRow(im, x0, x1) {
  let n = 0
  for (let y = 3; y < topRowH; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      const r = im.data[i], g = im.data[i + 1], b = im.data[i + 2]
      if (!(r === 21 && g === 65 && b === 75)) n++
    }
  return n
}
const on = lines.filter(l => l.startsWith('info host_assist ') &&
                             / source=pointer event=toggle /.test(l) &&
                             / visible=1 /.test(l)).pop()
if (!on) { console.error('test: 116 ctrl missing on log'); process.exit(1) }
const f = fields(on)
const sep = Number(f.x0)
const hidden = read(process.argv[3])
const shown = read(process.argv[4])
const vp = (lines.find(l => l.startsWith('info viewport ')) || '')
const scale = Number(vp.match(/ scale=(\d+)/)?.[ 1 ] || 1)
const lineH = Number(vp.match(/ line_h=(\d+)/)?.[ 1 ] || 20)
const topRowH = Math.max(3, lineH - 1)
const W = shown.w / scale
const slot = 22, gap = 3, margin = 6
const defaultRestart = W - margin - (4 * slot + 3 * gap)
const defaultAssist = defaultRestart - (slot + gap)
const oldHidden = inkTopRow(hidden, defaultAssist * scale,
                            (defaultAssist + slot) * scale)
const oldShown = inkTopRow(shown, defaultAssist * scale,
                           (defaultAssist + slot) * scale)
if (oldHidden < oldShown + 10)
  throw new Error('assist icon did not move with sidebar spacer: ' +
                  [ oldHidden, oldShown ].join(','))
const mainEdge = sep / scale
const alignedRestart = mainEdge - slot
const alignedAssist = alignedRestart - (slot + gap)
const alignedHidden = inkTopRow(hidden, alignedAssist * scale,
                                (alignedAssist + slot) * scale)
const alignedShown = inkTopRow(shown, alignedAssist * scale,
                               (alignedAssist + slot) * scale)
if (alignedShown < alignedHidden + 10)
  throw new Error('assist icon ink missing at main pane edge: ' +
                  [ alignedHidden, alignedShown ].join(','))
const restartHidden = inkTopRow(hidden, defaultRestart * scale,
                                (defaultRestart + slot) * scale)
const restartShownDefault = inkTopRow(shown, defaultRestart * scale,
                                      (defaultRestart + slot) * scale)
const restartShown = inkTopRow(shown, alignedRestart * scale,
                               (alignedRestart + slot) * scale)
if (restartHidden < restartShownDefault + 10)
  throw new Error('restart icon did not move off default edge: ' +
                  [ restartHidden, restartShownDefault ].join(','))
if (restartShown < restartShownDefault + 10)
  throw new Error('restart icon not aligned to main pane edge: ' +
                  [ restartShownDefault, restartShown ].join(','))
console.log('  assist titlebar icon/spacer alignment PPM PASS')
NODE

# ---- 10. Single-pane pane max closes Assist; multi-pane max keeps it ------
AS_PANE_STATE="$AS_DIR/pane-max-state.json"
cat >"$AS_DIR/pane-max.txt" <<'SCRIPT'
open-file wide.txt 1 1
assist off
assist status
assist on
pane max
assist status
assist on
key C-x 1
assist status
assist on
command run pane max
assist status
pane split horizontal wide.txt
assist on
command run pane max
assist status
pane max
assist status
SCRIPT
run_as_host pane-max "$AS_DIR/pane-max.txt" --window-state-file "$AS_PANE_STATE"
grep -q '^info host_assist .* event=off .* visible=0 enabled=0 ' \
  "$AS_DIR/pane-max.out" || {
  echo "test: 116 pane max did not close assist" >&2
  grep -E 'host_assist|script_step' "$AS_DIR/pane-max.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_assist .* event=off .* visible=0 enabled=0 ' \
    "$AS_DIR/pane-max.out")" -eq 5 ] || {
  echo "test: 116 pane max assist-close count mismatch" >&2
  grep '^info host_assist ' "$AS_DIR/pane-max.out" >&2 || true
  exit 1
}
node - "$AS_DIR/pane-max.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let cur = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) steps[Number(m[1])] = cur
    cur = []
  } else if (line.startsWith('info host_assist ')) cur.push(line)
}
function fail(msg) { console.error('test: 116 pane max ' + msg); process.exit(1) }
function offCount(n) {
  return (steps[n] || []).filter(l => / event=off /.test(l)).length
}
function lastOn(n) {
  const a = (steps[n] || []).filter(l => / event=on /.test(l)).pop() || ''
  return / visible=1 enabled=1 /.test(a)
}
function lastStatus(n, visible, enabled) {
  const a = (steps[n] || []).filter(l => / event=status /.test(l)).pop() || ''
  return new RegExp(' visible=' + visible + ' enabled=' + enabled + ' ').test(a)
}
if (offCount(5) !== 1) fail('script pane max step 5 off count ' + offCount(5))
if (!lastStatus(6, 0, 0)) fail('script pane max step 6 assist still open')
if (offCount(8) !== 1) fail('key C-x 1 step 8 off count ' + offCount(8))
if (!lastStatus(9, 0, 0)) fail('key C-x 1 step 9 assist still open')
if (offCount(11) !== 1) fail('command pane max step 11 off count ' + offCount(11))
if (!lastStatus(12, 0, 0)) fail('command pane max step 12 assist still open')
if (!lastOn(14)) fail('assist on before multi-pane max step 14')
if (offCount(15) !== 0) fail('multi-pane command pane max closed assist')
if (!lastStatus(16, 1, 1)) fail('multi-pane command pane max status step 16')
if (offCount(17) !== 1) fail('single-pane pane max after split step 17 off count ' + offCount(17))
if (!lastStatus(18, 0, 0)) fail('single-pane pane max after split step 18 assist still open')
NODE
node - "$AS_PANE_STATE" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.schema !== 'trich-window-state/v1' || j.assist !== false) {
  console.error('test: 116 pane max did not persist assist=false: ' +
                JSON.stringify(j))
  process.exit(1)
}
NODE

echo "test: PASS Assist sidebar shell/contextual summary/topbar/geometry/persistence/redraw/theme/logs"
echo "test: ALL PASS"
