#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Windowed v2 Dir listing coverage: bounded listing.entries aligned to the
# active viewport window plus additive totals/hidden/backup/kind counts,
# service_listing logs/status/empty-dir/rich columns, and row actions
# (open file/dir, chmod, link, touch, mark/toggle-marks, create file, up/back)
# on windowed rows while selection metadata stays available offscreen.
DW_DIR="$TMP/dir-windowed"
DW_RUNTIME="$DW_DIR/runtime"
DW_WORK="$DW_DIR/work"
DW_SOCK="$DW_RUNTIME/context.sock"
DW_TOKEN="$DW_RUNTIME/token"
DW_STEPS="$DW_DIR/steps"
mkdir -p "$DW_RUNTIME" "$DW_WORK/sub" "$DW_STEPS"
chmod 700 "$DW_RUNTIME"
printf 'visible\n' >"$DW_WORK/visible.txt"
printf 'old\n' >"$DW_WORK/old.txt"
printf 'hidden\n' >"$DW_WORK/.hidden.txt"
printf 'backup\n' >"$DW_WORK/backup~"
printf 'inner\n' >"$DW_WORK/sub/inner.txt"
for i in $(seq -w 0 159); do
  printf 'f%s\n' "$i" >"$DW_WORK/f$i.txt"
done
chmod 0644 "$DW_WORK/visible.txt" "$DW_WORK/old.txt"
touch -t 202001010000 "$DW_WORK/visible.txt" "$DW_WORK/old.txt" "$DW_WORK/sub"
"$GO_WRAPPER" --service socket --runtime-dir "$DW_RUNTIME" \
  --work "$DW_WORK" --context-id ctx-host-dir-windowed --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$DW_DIR/svc.out" 2>"$DW_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$DW_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: Dir windowed socket service exited early" >&2
    cat "$DW_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$DW_SOCK" ] || {
  echo "test: Dir windowed context socket did not appear" >&2
  cat "$DW_DIR/svc.err" >&2 || true
  exit 1
}
DW_TOKEN_VALUE=$(cat "$DW_TOKEN")

cat >"$DW_DIR/actions.txt" <<ACTIONS
open-dir .
dir sort name-desc
dir show-hidden
dir show-backups
dir reveal $DW_WORK/visible.txt
key m
key U
dir reveal $DW_WORK/visible.txt
key T
key M
keys C-a C-k
text 0600
key Enter
dir reveal $DW_WORK/old.txt
key l
text wlink.txt
key Enter
command run create file
text wnew.txt
key Enter
dir reveal $DW_WORK/sub
key ^
dir back
dir up
dir reveal $DW_WORK/visible.txt
key m
key t
key U
dir reveal $DW_WORK/visible.txt
key Enter
ACTIONS

run_dw_host() {
  name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 40 "$BIN" --socket "$DW_SOCK" --token-file "$DW_TOKEN" \
    --role edit --work "$DW_WORK" --windowed-view --exit-after-ready \
    --width 800 --height 400 "$@" \
    >"$DW_DIR/$name.out" 2>"$DW_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: Dir windowed host $name exited $rc" >&2
    cat "$DW_DIR/$name.out" "$DW_DIR/$name.err" >&2 || true
    tail -30 "$DW_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$DW_DIR/$name.err" || {
    echo "test: Dir windowed host $name missing ready stage" >&2
    cat "$DW_DIR/$name.err" >&2 || true
    exit 1
  }
}

run_dw_host actions --script "$DW_DIR/actions.txt" \
  --ppm-step-dir "$DW_STEPS" --ppm "$DW_DIR/actions.ppm"
cat >"$DW_DIR/frame.txt" <<FRAME
open-dir .
dir sort name-desc
dir show-hidden
dir show-backups
dir reveal $DW_WORK/visible.txt
FRAME
run_dw_host frame --script "$DW_DIR/frame.txt" --ppm "$DW_DIR/frame.ppm"

DW_DIR="$DW_DIR" DW_WORK="$DW_WORK" node - "$DW_DIR/actions.out" "$DW_DIR/frame.out" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.DW_DIR
const work = process.env.DW_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
function fail(msg) { console.error('test: Dir windowed ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
const actionLines = Fs.readFileSync(Path.join(dir, 'actions.out'), 'utf8').split('\n')
const frameLines = Fs.readFileSync(Path.join(dir, 'frame.out'), 'utf8').split('\n')

// No rejected host action/request across the windowed Dir action script.
const badSteps = actionLines.filter(l => l.startsWith('info script_step ') && /response_ok=0 /.test(l))
check(badSteps.length === 0, 'rejected action step: ' + JSON.stringify(badSteps.slice(0, 3)))
check(!actionLines.some(l => l.startsWith('info service_response ') && / ok=0 /.test(l)),
  'rejected service response in actions run')

// Windowed listing logs carry full entries total + bounded window subset and
// full hidden/backup counts even when hidden/backup entries are offscreen.
const listings = frameLines.filter(l => l.startsWith('info service_listing view=') &&
  l.includes(' path=' + work + ' ') && / has_window=1 /.test(l))
check(listings.length > 0, 'no active windowed frame service_listing log')
const shown = listings.find(l => / show_hidden=1 show_backups=1 /.test(l))
check(shown, 'no active listing with hidden+backups shown: ' + JSON.stringify(listings.slice(-3)))
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]*)'))
  return m ? m[1] : ''
}
const expectedEntries = Fs.readdirSync(work).length
check(field(shown, 'entries') === String(expectedEntries),
  'full entries count mismatch want ' + expectedEntries + ': ' + shown)
const winEntries = Number(field(shown, 'entries_window'))
check(Number.isInteger(winEntries) && winEntries > 0 && winEntries < 50,
  'windowed listing entries not bounded: ' + shown)
check(winEntries < Number(field(shown, 'entries')), 'entries_window covers full listing: ' + shown)
check(field(shown, 'hidden') === '1', 'hidden count not preserved in windowed listing: ' + shown)
check(field(shown, 'backup') === '1', 'backup count not preserved in windowed listing: ' + shown)
check(field(shown, 'window_start_line') === '0', 'window start mismatch: ' + shown)
check(Number(field(shown, 'line_count')) === expectedEntries, 'listing line_count mismatch: ' + shown)
check(shown.includes(' selection=' + work + '/visible.txt '), 'selection metadata mismatch: ' + shown)

// Rich Dir actions on windowed rows.
function req(re, desc) {
  if (!actionLines.some(l => l.startsWith('info window_request ') && re.test(l)))
    fail(desc + ' request missing')
}
req(/"action":"sort","value":"name-desc"/, 'sort')
req(/"action":"show-hidden"/, 'show-hidden')
req(/"action":"show-backups"/, 'show-backups')
req(new RegExp('"action":"touch","path":"' + wesc + '/visible\\.txt","view":"view-\\d+"'), 'touch selected')
req(new RegExp('"action":"chmod".*"path":"' + wesc + '/visible\\.txt".*"mode":"0600"'), 'chmod')
req(new RegExp('"action":"link","target":"' + wesc + '/old\\.txt","to":"wlink\\.txt","view":"view-\\d+"'), 'link')
req(/"action":"create","name":"wnew\.txt"/, 'create file')
req(/"action":"up"/, 'up')
req(/"action":"back"/, 'back')
req(/"action":"open"/, 'open file')
req(/"action":"mark"/, 'mark')
const toggleMarks = actionLines.filter(l => l.startsWith('info window_request ') &&
  /op=dir .*"action":"mark"/.test(l))
check(toggleMarks.length > 2 && toggleMarks.length <= 50,
  'windowed viewport mark toggle count unexpected: ' + toggleMarks.length)
const frame = actionLines.filter(l => l.startsWith('info script_step '))
check(frame.some(l => l.includes('active_kind=editable') && l.includes('active_title="' + work + '/visible.txt"')),
  'windowed Enter did not open selected file')
check(frame.some(l => l.includes('active_title="Dir ' + work + '/sub"')), 'windowed dir open did not enter sub')
check(frame.some(l => l.includes('active_title="Dir ' + work + '"')), 'windowed Dir did not return to root')

// Filesystem effects.
const mode = p => Fs.statSync(Path.join(work, p)).mode & 0o777
check(mode('visible.txt') === 0o600, 'chmod mode mismatch: ' + mode('visible.txt').toString(8))
check(Fs.readFileSync(Path.join(work, 'visible.txt'), 'utf8') === 'visible\n', 'chmod changed content')
check(Fs.lstatSync(Path.join(work, 'wlink.txt')).isSymbolicLink(), 'link not created')
check(Fs.readlinkSync(Path.join(work, 'wlink.txt')) === 'old.txt', 'link target mismatch')
check(Fs.existsSync(Path.join(work, 'wnew.txt')), 'create file missing')
const recent = Date.now() - 3600 * 1000
check(Fs.statSync(Path.join(work, 'visible.txt')).mtimeMs > recent, 'touch did not update mtime')

// Rich Dir columns render (mode/user/group/size/date/name metadata area has
// ink) and selection is highlighted in the windowed frame.
const buf = Fs.readFileSync(Path.join(dir, 'frame.ppm'))
let pos = 0
function tok() {
  while (pos < buf.length && buf[pos] <= 32) pos++
  const s = pos
  while (pos < buf.length && buf[pos] > 32) pos++
  return buf.toString('ascii', s, pos)
}
check(tok() === 'P6', 'bad PPM magic')
const w = Number(tok()), h = Number(tok()), max = Number(tok())
check(max === 255, 'bad PPM max')
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const data = buf.subarray(pos)
function count(x0, y0, x1, y1, pred) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(w, x1); x++) {
      const i = (y * w + x) * 3
      if (pred(data[i], data[i + 1], data[i + 2])) n++
    }
  return n
}
const rowH = 20
const metaInk = count(20, 30, Math.min(w, 460), Math.min(h - 30, 30 + 12 * rowH),
  (r, g, b) => !(Math.abs(r - 30) <= 2 && Math.abs(g - 30) <= 2 && Math.abs(b - 30) <= 2) &&
               !(Math.abs(r - 8) <= 2 && Math.abs(g - 62) <= 2 && Math.abs(b - 85) <= 2))
check(metaInk > 500, 'windowed rich Dir metadata/name ink missing: ' + metaInk)
const selFill = count(0, 0, w, h - 20,
  (r, g, b) => Math.abs(r - 8) <= 2 && Math.abs(g - 62) <= 2 && Math.abs(b - 85) <= 2)
check(selFill > 1000, 'windowed Dir selected-row fill missing: ' + selFill)

// Token non-leak in host output/logs; absolute work path is only expected in
// explicit title/listing/session disclosures, never in stderr logs.
const token = Fs.readFileSync(Path.join(dir, 'runtime', 'token'), 'utf8').trim()
for (const name of [ 'actions.out', 'actions.err', 'frame.out', 'frame.err' ]) {
  const t = Fs.readFileSync(Path.join(dir, name), 'utf8')
  check(!t.includes(token), 'token leaked into ' + name)
  if (name.endsWith('.err')) check(!t.includes(work), 'work path leaked into ' + name)
}
console.log('  windowed Dir listing entries=' + field(shown, 'entries') +
  ' entries_window=' + winEntries + ' hidden=' + field(shown, 'hidden') +
  ' backup=' + field(shown, 'backup') +
  ' actions/rich-columns/PPM/logs PASS')
NODE

# Empty directory in windowed mode still reports zero total entries and the
# host renders the empty-directory placeholder without a bogus window subset.
mkdir -p "$DW_WORK/emptydir"
cat >"$DW_DIR/empty.txt" <<'EMPTY'
open-dir emptydir
EMPTY
run_dw_host empty --script "$DW_DIR/empty.txt" --ppm "$DW_DIR/empty.ppm"
DW_DIR="$DW_DIR" DW_WORK="$DW_WORK" node - "$DW_DIR/empty.out" <<'NODE'
const Fs = require('fs')
const out = Fs.readFileSync(process.argv[2], 'utf8')
const work = process.env.DW_WORK
function fail(m) { console.error('test: Dir windowed ' + m); process.exit(1) }
const lines = out.split('\n').filter(l => l.startsWith('info service_listing view=') && / path=([^ ]*\/)?emptydir /.test(l))
if (!lines.length) fail('empty dir service_listing missing')
const last = lines[lines.length - 1]
if (!/ entries=0 /.test(last)) fail('empty dir entries total nonzero: ' + last)
if (!/ entries_window=0 /.test(last)) fail('empty dir window entries nonzero: ' + last)
if (!/ line_count=1 /.test(last)) fail('empty dir line_count mismatch: ' + last)
console.log('  windowed empty Dir entries=0 entries_window=0 empty placeholder PASS')
NODE

echo "test: PASS windowed Dir bounded entries/rich columns/actions/logs under Weston"
