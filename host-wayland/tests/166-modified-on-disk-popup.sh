#!/bin/sh
# weight: 5200 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 165. Todo 133 host-only prominent Bred-style "Buffer modified on disk"
#      popup/banner overlay for editable and rendered Markdown panes:
#      show/hide on flag transitions, geometry/draw/visual hash/partial+
#      full redraw parity, pointer button hit-testing/focus/precedence and
#      scale clipping, Revert/Overwrite/Reload actions with existing dirty
#      confirm/save-overwrite conflict safety (no source write for Markdown),
#      split pane independence, dark/light/modern/scale2/narrow/tiny/
#      windowed/hidden-tab PPMs, clean/from-buffer no-popup, safe bounded
#      host_disk_popup logs and token/source-content non-leak.

P_DIR="$TMP/popup133"
P_REAL="$P_DIR/real"
P_RUNTIME="$P_REAL/runtime"
P_WORK="$P_REAL/work"
P_SOCK="$P_RUNTIME/context.sock"
P_TOKEN="$P_RUNTIME/token"
P_SECRET="EDITABLE-DISK-SECRET-133-9c2f"
M_SECRET="MARKDOWN-SOURCE-SECRET-133-4b71"
mkdir -p "$P_RUNTIME" "$P_WORK" "$P_DIR/md"
chmod 700 "$P_RUNTIME"

printf 'alpha\n' >"$P_WORK/a.txt"
printf 'beta\n' >"$P_WORK/b.txt"

run_p_host() {
  p_name=$1
  p_script=$2
  shift 2
  p_out="$P_DIR/$p_name"
  mkdir -p "$p_out/steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${P_WAYLAND_DISPLAY:-wayland-test}" \
    timeout 60 "$BIN" --socket "$P_SOCK" --token-file "$P_TOKEN" \
    --role edit --work "$P_WORK" --exit-after-ready --script "$p_script" \
    --ppm-step-dir "$p_out/steps" --ppm "$p_out/final.ppm" \
    --width "${P_WIDTH:-800}" --height "${P_HEIGHT:-400}" \
    "$@" >"$p_out/host.out" 2>"$p_out/host.err"
  p_rc=$?
  set -e
  if [ "$p_rc" -ne 0 ]; then
    echo "test: 165 host $p_name exited $p_rc" >&2
    cat "$p_out/host.out" "$p_out/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$p_out/host.err" || {
    echo "test: 165 host $p_name missing ready stage" >&2
    cat "$p_out/host.err" >&2 || true
    exit 1
  }
}

start_real_service() {
  stop_real_service
  rm -f "$P_SOCK" "$P_TOKEN"
  "$GO_WRAPPER" --service socket --runtime-dir "$P_RUNTIME" \
    --work "$P_WORK" --context-id "ctx-host-165-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 50 \
    >"$P_REAL/svc.out" 2>"$P_REAL/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$P_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 165 real service exited early" >&2
      cat "$P_REAL/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$P_SOCK" ] || {
    echo "test: 165 real service socket missing" >&2
    cat "$P_REAL/svc.err" >&2 || true
    exit 1
  }
}

stop_real_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

wait_real_changed() {
  want=$1
  i=0
  while [ "$(grep -c 'info file_watch event=changed' "$P_REAL/svc.err" || true)" -lt "$want" ] \
      && [ "$i" -lt 160 ]; do
    sleep 0.05
    i=$((i + 1))
  done
  got=$(grep -c 'info file_watch event=changed' "$P_REAL/svc.err" || true)
  [ "$got" -ge "$want" ] || {
    echo "test: 165 watcher did not log changed event $want (got $got)" >&2
    cat "$P_REAL/svc.err" >&2 || true
    exit 1
  }
}

# Read popup geometry from the first host_disk_popup event=show log and emit
# logical (scale-divided) center coordinates for body/button clicks.
popup_coords() {
  out=$1
  which=$2
  node - "$out" "$which" <<'NODE'
const Fs = require('fs')
const [ file, which ] = process.argv.slice(2)
const lines = Fs.readFileSync(file, 'utf8').split('\n')
const show = lines.find(l => l.startsWith('info host_disk_popup event=show '))
if (!show) { console.error('test: 165 missing host_disk_popup show in ' + file); process.exit(1) }
const val = (k) => {
  const m = show.match(new RegExp(' ' + k + '=(-?\\d+)'))
  if (!m) { console.error('test: 165 popup show missing ' + k); process.exit(1) }
  return Number(m[1])
}
const scale = val('scale')
const x = val('x'), y = val('y'), w = val('w'), h = val('h')
let gx, gy, gw, gh
if (which === 'body') {
  const tx = val('text_x'), ty = val('text_y'), tw = val('text_w'), th = val('text_h')
  gx = tx + Math.min(tw / 2, w / 4); gy = ty + th / 2; gw = 0; gh = 0
} else if (which === 'revert' || which === 'overwrite' || which === 'reload') {
  const idx = which === 'revert' ? 0 : 1
  gx = val('btn' + idx + '_x'); gy = val('btn' + idx + '_y')
  gw = val('btn' + idx + '_w'); gh = val('btn' + idx + '_h')
} else {
  console.error('bad which ' + which); process.exit(1)
}
const cx = ((gx + gw / 2) / scale).toFixed(3)
const cy = ((gy + gh / 2) / scale).toFixed(3)
process.stdout.write(cx + ' ' + cy)
NODE
}

# PPM helper: verify the logged popup rectangle contains expected popup ink and
# that its fill/border colours differ by theme.
ppm_popup_check() {
  ppm=$1
  out=$2
  mode=${3:-present}
  node - "$ppm" "$out" "$mode" <<'NODE'
const Fs = require('fs')
const [ ppmFile, outFile, mode ] = process.argv.slice(2)
const b = Fs.readFileSync(ppmFile)
let p = 0
function tok() {
  while (p < b.length && b[p] <= 32) p++
  const s = p
  while (p < b.length && b[p] > 32) p++
  return b.toString('ascii', s, p)
}
if (tok() !== 'P6') throw new Error('bad PPM ' + ppmFile)
const w = Number(tok()), h = Number(tok())
tok()
p++
const lines = Fs.readFileSync(outFile, 'utf8').split('\n')
const show = lines.find(l => l.startsWith('info host_disk_popup event=show '))
if (!show) {
  if (mode === 'absent') process.exit(0)
  console.error('test: 165 PPM check missing show log'); process.exit(1)
}
const val = (k) => {
  const m = show && show.match(new RegExp(' ' + k + '=(-?\\d+)'))
  return m ? Number(m[1]) : null
}
if (!show) {
  if (mode === 'absent') process.exit(0)
  console.error('test: 165 PPM check missing show log'); process.exit(1)
}
const theme = (show.match(/ theme=(\S+) /) || [])[1] || 'dark'
const palette = {
  'dark': [ 132, 47, 50, 220, 50, 47 ],
  'solarized-dark': [ 132, 47, 50, 220, 50, 47 ],
  'light': [ 243, 187, 173, 220, 50, 47 ],
  'solarized-light': [ 243, 187, 173, 220, 50, 47 ],
  'modern-dark': [ 86, 28, 25, 255, 123, 114 ],
  'modern-light': [ 246, 228, 230, 207, 34, 46 ],
}[theme]
if (!palette) { console.error('test: 165 unknown theme ' + theme); process.exit(1) }
const x = val('x'), y = val('y'), bw = val('w'), bh = val('h')
if (x < 0 || y < 0 || x + bw > w || y + bh > h)
  { console.error('test: 165 popup rect outside PPM ' + [x,y,bw,bh,w,h]); process.exit(1) }
function rgbAt(xx, yy) {
  const i = p + (yy * w + xx) * 3
  return [ b[i], b[i+1], b[i+2] ]
}
function isRgb(a, r, g, b2) { return a[0] === r && a[1] === g && a[2] === b2 }
let bg = 0, accent = 0, colors = new Set()
for (let yy = y; yy < y + bh && yy < h; yy++) {
  for (let xx = x; xx < x + bw && xx < w; xx++) {
    const c = rgbAt(xx, yy)
    colors.add(c.join(','))
    if (isRgb(c, palette[0], palette[1], palette[2])) bg++
    if (isRgb(c, palette[3], palette[4], palette[5])) accent++
  }
}
if (mode === 'absent') {
  // No stale banner fill may remain in the old popup rect (accent red is also
  // used by the editable gutter line number, so only the unique fill colour
  // proves the banner was cleared).
  if (bg > 2) {
    console.error('test: 165 stale popup fill after hide: bg=' + bg
      + ' accent=' + accent + ' theme=' + theme + ' rect=' + [x,y,bw,bh])
    process.exit(1)
  }
  process.exit(0)
}
if (colors.size < 3 || bg < 50 || accent < 20) {
  console.error('test: 165 popup PPM region lacks banner fill/border/text: colors='
    + colors.size + ' bg=' + bg + ' accent=' + accent + ' rect=' + [x,y,bw,bh])
  process.exit(1)
}
NODE
}

# Markdown fake service: additive top-level ServiceViewEntry.modified_on_disk
# contract from companion 132 (no logic-go production edits here). Supports
# flagged/revert-clears, denied capability, clean/from-buffer, hidden tab bar.
cat >"$P_DIR/md/fake-service.mjs" <<'NODE'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, logFile, mode ] = process.argv.slice(2)
let flagged = mode === 'flagged' || mode === 'denied' || mode === 'hidden'
let revision = 1
let seq = 1
function mdView() {
  const hidden = mode === 'hidden'
  const lines = [
    '[link](https://example.invalid/x)',
    '',
    'Body text MARKDOWN-SOURCE-SECRET-133-4b71',
    'tail line'
  ]
  return {
    seq, size: { cols: 80, rows: 20 },
    buffer: { name: 'Rich: doc.md', modified: 0, point: 0 },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: lines, view_schema: 1,
    layout: {
      active_pane: 'pane-1', focus: 'view-1',
      tab_bar_hidden: hidden,
      tabs: [ { id: 'tab-1', view: 'view-1', title: 'Rich: doc.md', kind: 'markdown' } ],
      active_tab: 'tab-1', active_tab_index: 0,
      root: {
        kind: 'pane', id: 'pane-1',
        rect: { x: 0, y: hidden ? 0 : 1, cols: 80, rows: hidden ? 19 : 18 },
        view: 'view-1', scroll: { x: 0, y: 0 },
        viewport: { cols: 80, rows: hidden ? 18 : 17, first_line: 0 }
      }
    },
    views: [ {
      id: 'view-1', kind: 'markdown', surface: 'markdown', title: 'Rich: doc.md',
      editable: false, line_count: lines.length, content_revision: revision,
      lines, modified_on_disk: flagged,
      markdown: {
        source_path: 'docs/secret-source-name.md', source_name: 'secret-source-name.md',
        status: 'ok', reason: '', read_only: true, revision,
        line_count: lines.length, line_scales: [ 1, 1, 1, 1 ],
        spans: [], links: [ { line: 0, start: 0, end: 6, text: 'link',
          href: 'https://example.invalid/x', kind: 'external' } ],
        anchors: [], headings: [], code_blocks: [],
      },
      cursor: { kind: 'line', line: 0, col: 0 },
      selection: { kind: 'none' }, scroll: { x: 0, y: 0 },
      viewport: { cols: 80, rows: hidden ? 18 : 17, first_line: 0 },
      actions: [],
    } ],
    domain: { attention: [], sessions: [], files: [] },
  }
}
const log = Fs.createWriteStream(logFile, { flags: 'a' })
const server = Net.createServer((s) => {
  let buf = ''
  const respond = (obj) => { s.write(JSON.stringify(obj) + '\n') }
  s.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    for (;;) {
      const nl = buf.indexOf('\n'); if (nl < 0) break
      const line = buf.slice(0, nl); buf = buf.slice(nl + 1)
      if (!line.trim()) continue
      const req = JSON.parse(line)
      log.write(JSON.stringify({ op: req.op, action: req.action || '', id: req.id }) + '\n')
      const base = { v: 1, id: req.id, type: 'response', ok: true }
      if (req.op === 'hello') {
        const token = Fs.readFileSync(tokenFile, 'utf8').trim()
        if (req.token !== token) {
          respond({ ...base, ok: false, code: 'bad_token', error: 'denied' })
          continue
        }
        respond({ ...base, protocol: 'trich-context', protocol_version: 1,
          capabilities: [ 'hello', 'view', 'state', 'frame', 'subscribe' ], view_schema: 1 })
      } else if (req.op === 'view') {
        respond({ ...base, view: mdView() })
      } else if (req.op === 'subscribe') {
        respond({ ...base, subscriber: 'sub-0', seq })
      } else if (req.op === 'markdown' && (req.action === 'reload' || req.action === 'revert')) {
        if (mode === 'denied') {
          respond({ ...base, ok: false, code: 'capability_denied', error: 'denied',
            no_mutation: true })
          continue
        }
        flagged = false; revision++; seq++
        respond({ ...base, seq, action: req.action, view_id: 'view-1',
          path: 'docs/secret-source-name.md', reverted: true, reloaded: true,
          changed: true, status: 'ok', reason: '', line_count: 4,
          truncated: false, view: mdView() })
      } else {
        respond({ ...base, seq })
      }
    }
  })
  s.on('error', () => {})
})
server.listen(sock, () => { Fs.chmodSync(sock, 0o600) })
process.on('SIGTERM', () => {
  server.close()
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
})
NODE

MD_PID=""
start_fake_md() {
  name=$1
  mode=$2
  stop_fake_md
  d="$P_DIR/md/$name"
  rm -rf "$d"
  mkdir -p "$d/runtime" "$d/steps"
  chmod 700 "$d/runtime"
  printf 'md-token-165\n' >"$d/runtime/token"
  chmod 600 "$d/runtime/token"
  node "$P_DIR/md/fake-service.mjs" "$d/runtime/context.sock" \
    "$d/runtime/token" "$d/svc.log" "$mode" \
    >"$d/svc.out" 2>"$d/svc.err" &
  MD_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 250 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 165 fake markdown socket missing ($name)" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
}

stop_fake_md() {
  if [ -n "${MD_PID:-}" ]; then
    kill -TERM "$MD_PID" 2>/dev/null || true
    wait "$MD_PID" 2>/dev/null || true
    MD_PID=""
  fi
}

run_md_host() {
  name=$1
  script=$2
  shift 2
  d="$P_DIR/md/$name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${P_WAYLAND_DISPLAY:-wayland-test}" \
    timeout 50 "$BIN" --socket "$d/runtime/context.sock" \
    --token-file "$d/runtime/token" --role edit --exit-after-ready \
    --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width "${M_WIDTH:-800}" --height "${M_HEIGHT:-400}" \
    "$@" >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 165 markdown host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 165 markdown host $name missing ready" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

node_fail() {
  echo "test: 165 $1" >&2
  exit 1
}

# =========================================================================
# A. Real editable service: split panes, show/log/PPM, pointer precedence,
#    dirty revert confirm/cancel, overwrite conflict prompt, flag clear.
# =========================================================================
start_real_service
cat >"$P_DIR/prep.txt" <<'SCRIPT'
open-file a.txt 1 1
open-file b.txt 1 1 split vertical
SCRIPT
run_p_host prep "$P_DIR/prep.txt"
printf '%s\n' "B-EXTERNAL-$P_SECRET" >"$P_WORK/b.txt"
wait_real_changed 1

cat >"$P_DIR/probe.txt" <<'SCRIPT'
disk-popup status
SCRIPT
run_p_host probe "$P_DIR/probe.txt" --theme dark
PROBE_OUT="$P_DIR/probe/host.out"
grep -q '^info host_disk_popup event=show pane=pane-[0-9]* view=view-[0-9]* kind=editable buffer="b.txt" .*text="Buffer modified on disk" .*buttons=2 btn0=revert label0="Revert" .*btn1=overwrite label1="Overwrite"' \
  "$PROBE_OUT" || node_fail "editable popup show log missing"
grep -q '^info host_disk_popup_status active=1 .*kind=editable .*btn0=revert btn1=overwrite' \
  "$PROBE_OUT" || node_fail "editable disk-popup status missing"
if [ "$(grep -c '^info host_disk_popup event=show ' "$PROBE_OUT")" -ne 1 ]; then
  node_fail "clean split pane should not show popup"
fi
if grep -q 'host_disk_popup event=show .*buffer="a.txt"' "$PROBE_OUT"; then
  node_fail "clean pane a.txt showed popup"
fi
# Popup geometry is inside the owning split pane and below modeline/content top.
PROBE_OUT="$PROBE_OUT" node <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.env.PROBE_OUT, 'utf8').split('\n')
const show = lines.find(l => l.startsWith('info host_disk_popup event=show '))
const pane = lines.find(l => /^info service_pane .* active=1/.test(l))
if (!show || !pane) { console.error('test: 165 show/pane missing'); process.exit(1) }
const g = k => Number(show.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
const p = (k) => Number(pane.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
if (!(g('x') > 0 && g('w') > 0 && g('h') >= 19))
  { console.error('test: 165 editable popup geometry invalid ' + show); process.exit(1) }
if (!(g('y') >= g('content_y') && g('y') + g('h') <= g('content_y') + g('content_h')))
  { console.error('test: 165 editable popup outside content rect'); process.exit(1) }
if (!(g('btn0_x') >= g('x') && (g('btn1_x') + g('btn1_w')) <= g('x') + g('w')))
  { console.error('test: 165 editable popup buttons clipped wrong'); process.exit(1) }
console.log('  editable popup geometry pane_active=1 rect=' + g('x') + ',' + g('y')
  + ',' + g('w') + 'x' + g('h') + ' rows=' + g('rows'))
NODE
ppm_popup_check "$P_DIR/probe/final.ppm" "$PROBE_OUT" present

# Pointer click on popup body (over the content row) is consumed by the
# overlay: no underlying point/selection change, no link action. Button hover
# reports the pointer cursor; body hover stays default.
BODY_COORD=$(popup_coords "$PROBE_OUT" body)
REVERT_COORD=$(popup_coords "$PROBE_OUT" revert)
OVR_COORD=$(popup_coords "$PROBE_OUT" overwrite)
cat >"$P_DIR/body-click.txt" <<SCRIPT
cursor-probe $BODY_COORD
cursor-probe $REVERT_COORD
click-at $BODY_COORD
disk-popup status
SCRIPT
run_p_host body-click "$P_DIR/body-click.txt" --theme dark
grep -q '^info host_disk_popup event=pointer action=noop region=body ' \
  "$P_DIR/body-click/host.out" || node_fail "popup body click not consumed"
[ "$(grep -c '^info host_cursor kind=pointer ' "$P_DIR/body-click/host.out")" -eq 1 ] || \
  node_fail "popup button cursor not pointer"
case "$(grep '^info host_cursor ' "$P_DIR/body-click/host.out" | head -1)" in
  *kind=pointer*) node_fail "popup body cursor should not be pointer" ;;
esac
if grep -q 'script_step index=3 .*point_offset=[1-9]' "$P_DIR/body-click/host.out"; then
  node_fail "popup body click leaked to underlying buffer point"
fi
grep -q 'script_step index=4 command=disk-popup status .*active_title="b.txt"' \
  "$P_DIR/body-click/host.out" || node_fail "popup body click lost buffer focus"

# Popup Revert button: dirty confirm prompt/cancel safety preserved, then y
# confirms revert loading external bytes and clearing/hiding popup.
cat >"$P_DIR/revert-cancel.txt" <<SCRIPT
text X
click-at $REVERT_COORD
key Escape
disk-popup status
SCRIPT
run_p_host revert-cancel "$P_DIR/revert-cancel.txt" --theme dark
grep -q '^info host_prompt active=1 kind=revert-buffer .*target=b.txt' \
  "$P_DIR/revert-cancel/host.out" || node_fail "dirty revert confirm prompt missing"
grep -q 'host_prompt_result kind=revert-buffer action=cancel path="b.txt" ok=1 result=cancel' \
  "$P_DIR/revert-cancel/host.out" || node_fail "dirty revert cancel missing"
if grep -q 'window_request .*op=revert-buffer' "$P_DIR/revert-cancel/host.out"; then
  node_fail "canceled popup revert sent request"
fi
grep -q 'service_surface .*buffer=b.txt .*modified_on_disk=1' \
  "$P_DIR/revert-cancel/host.out" || node_fail "canceled popup revert lost flag"
[ "$(cat "$P_WORK/b.txt")" = "B-EXTERNAL-$P_SECRET" ] || node_fail "canceled popup revert wrote disk"
if grep -q 'host_disk_popup event=hide' "$P_DIR/revert-cancel/host.out"; then
  node_fail "canceled popup revert hid popup"
fi

cat >"$P_DIR/revert-submit.txt" <<SCRIPT
click-at $REVERT_COORD
key y
disk-popup status
SCRIPT
run_p_host revert-submit "$P_DIR/revert-submit.txt" --theme dark
grep -q '^info host_disk_popup action=revert kind=editable .*source=pointer ok=1 response_ok=1 prompt=1 code= result=confirm' \
  "$P_DIR/revert-submit/host.out" || node_fail "popup revert confirm action log missing"
grep -q 'window_request .*op=revert-buffer .*fields="view":"view-[0-9]*"' \
  "$P_DIR/revert-submit/host.out" || node_fail "popup revert request missing"
grep -q 'host_prompt_result kind=revert-buffer action=submit ok=1 response_ok=1 .*active_title="b.txt" modified=0' \
  "$P_DIR/revert-submit/host.out" || node_fail "dirty revert submit missing"
grep -q '^info host_disk_popup event=hide .*view=view-[0-9]* kind=editable buffer="b.txt" .*reason=cleared' \
  "$P_DIR/revert-submit/host.out" || node_fail "popup revert hide log missing"
grep -q '^info host_disk_popup_status active=0 ' \
  "$P_DIR/revert-submit/host.out" || node_fail "popup status not cleared after revert"
[ "$(cat "$P_WORK/b.txt")" = "B-EXTERNAL-$P_SECRET" ] || node_fail "popup revert wrote disk"
ppm_popup_check "$P_DIR/revert-submit/steps/step-02.ppm" "$P_DIR/revert-submit/host.out" absent

# Popup Overwrite button runs existing save path: file_changed_on_disk opens
# the inline overwrite prompt, y overwrites and clears flag/popup.
printf '%s\n' "B-OVERWRITE-$P_SECRET" >"$P_WORK/b.txt"
wait_real_changed 2
cat >"$P_DIR/overwrite.txt" <<SCRIPT
click-at $OVR_COORD
key y
disk-popup status
SCRIPT
run_p_host overwrite "$P_DIR/overwrite.txt" --theme dark
grep -q '^info host_disk_popup action=overwrite kind=editable .*source=pointer ok=1 response_ok=0 prompt=1 code=file_changed_on_disk result=confirm' \
  "$P_DIR/overwrite/host.out" || node_fail "popup overwrite confirm action missing"
grep -q '^info host_prompt active=1 kind=save-overwrite .*target=b.txt' \
  "$P_DIR/overwrite/host.out" || node_fail "popup overwrite conflict prompt missing"
grep -q 'host_save_conflict action=prompt source=pointer .*code=file_changed_on_disk overwrite_required=1' \
  "$P_DIR/overwrite/host.out" || node_fail "popup overwrite conflict log missing"
grep -q 'window_request .*op=save .*"path":"b.txt","overwrite":true' \
  "$P_DIR/overwrite/host.out" || node_fail "popup overwrite y retry missing"
grep -q 'host_prompt_result kind=save-overwrite action=submit path="b.txt" overwrite=1 ok=1 response_ok=1' \
  "$P_DIR/overwrite/host.out" || node_fail "popup overwrite submit missing"
grep -q '^info host_disk_popup event=hide .*kind=editable buffer="b.txt" .*reason=cleared' \
  "$P_DIR/overwrite/host.out" || node_fail "popup overwrite hide missing"
[ "$(cat "$P_WORK/b.txt")" = "B-EXTERNAL-$P_SECRET" ] || node_fail "popup overwrite disk mismatch"
ppm_popup_check "$P_DIR/overwrite/steps/step-02.ppm" "$P_DIR/overwrite/host.out" absent

# Clean buffer popup Revert runs direct revert-buffer, clears flag/hides popup.
printf '%s\n' "B-CLEAN-REVERT-$P_SECRET" >"$P_WORK/b.txt"
wait_real_changed 3
cat >"$P_DIR/clean-revert.txt" <<SCRIPT
click-at $REVERT_COORD
disk-popup status
SCRIPT
run_p_host clean-revert "$P_DIR/clean-revert.txt" --theme dark
grep -q '^info host_disk_popup action=revert kind=editable .*source=pointer ok=1 response_ok=1 prompt=0 code= result=reverted' \
  "$P_DIR/clean-revert/host.out" || node_fail "clean popup revert action log missing"
grep -q 'host_prompt_result kind=revert-buffer action=direct ok=1 response_ok=1 response_code= .*active_title="b.txt" modified=0' \
  "$P_DIR/clean-revert/host.out" || node_fail "clean popup revert direct path missing"
grep -q 'info service_text="B-CLEAN-REVERT-[^"]*\\n"' \
  "$P_DIR/clean-revert/host.out" || node_fail "clean popup revert reload bytes missing"
grep -q '^info host_disk_popup event=hide .*kind=editable buffer="b.txt" .*reason=cleared' \
  "$P_DIR/clean-revert/host.out" || node_fail "clean popup revert hide missing"
grep -q '^info host_disk_popup_status active=0 ' \
  "$P_DIR/clean-revert/host.out" || node_fail "clean popup revert status remained"
ppm_popup_check "$P_DIR/clean-revert/steps/step-01.ppm" "$P_DIR/clean-revert/host.out" absent
stop_real_service

# =========================================================================
# B. Real editable visual matrix: themes/scale/narrow/tiny/windowed and
#    partial vs full redraw parity (fresh flagged fixture per host run).
# =========================================================================
start_real_visual() {
  vis_name=$1
  stop_real_service
  v_runtime="$P_DIR/vis-$vis_name/runtime"
  if [ "$vis_name" = parity-partial ] || [ "$vis_name" = parity-full ]; then
    v_work="$P_DIR/vis-parity-work"
    rm -rf "$P_DIR/vis-$vis_name"
    mkdir -p "$v_runtime" "$v_work"
  else
    v_work="$P_DIR/vis-$vis_name/work"
    mkdir -p "$v_runtime" "$v_work"
  fi
  chmod 700 "$v_runtime"
  printf 'visual line one\nvisual line two\n' >"$v_work/v.txt"
  "$GO_WRAPPER" --service socket --runtime-dir "$v_runtime" \
    --work "$v_work" --context-id "ctx-host-165-vis-$vis_name-$$" \
    --role command --subscribe-queue 8 --response-queue 64 \
    --dir-watch-interval 0 --file-watch-interval 50 \
    >"$P_DIR/vis-$vis_name/svc.out" 2>"$P_DIR/vis-$vis_name/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$v_runtime/context.sock" ] && [ "$i" -lt 500 ]; do
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$v_runtime/context.sock" ] || node_fail "visual service $vis_name missing"
  printf 'open-file v.txt 1 1\n' >"$P_DIR/vis-$vis_name/prep.txt"
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 50 "$BIN" --socket "$v_runtime/context.sock" \
    --token-file "$v_runtime/token" --role edit --work "$v_work" \
    --exit-after-ready --script "$P_DIR/vis-$vis_name/prep.txt" \
    --ppm "$P_DIR/vis-$vis_name/prep.ppm" --width 800 --height 400 --theme dark \
    >"$P_DIR/vis-$vis_name/prep.out" 2>"$P_DIR/vis-$vis_name/prep.err"
  printf 'VISUAL-EXTERNAL-165\n' >"$v_work/v.txt"
  i=0
  while [ "$(grep -c 'info file_watch event=changed' "$P_DIR/vis-$vis_name/svc.err" || true)" -lt 1 ] \
      && [ "$i" -lt 160 ]; do
    sleep 0.05
    i=$((i + 1))
  done
  grep -q 'info file_watch event=changed' "$P_DIR/vis-$vis_name/svc.err" || \
    node_fail "visual service $vis_name watcher missed change"
}

run_vis_host() {
  vis_name=$1
  vis_script=$2
  shift 2
  v_dir="$P_DIR/vis-$vis_name"
  mkdir -p "$v_dir/host-steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${VIS_WAYLAND:-wayland-test}" \
    timeout 50 "$BIN" --socket "$v_dir/runtime/context.sock" \
    --token-file "$v_dir/runtime/token" --role edit --work "$v_dir/work" \
    --exit-after-ready --script "$vis_script" --ppm-step-dir "$v_dir/host-steps" \
    --ppm "$v_dir/host.ppm" --width "${VIS_WIDTH:-800}" --height "${VIS_HEIGHT:-400}" \
    "$@" >"$v_dir/host.out" 2>"$v_dir/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 165 visual host $vis_name exited $rc" >&2
    cat "$v_dir/host.out" "$v_dir/host.err" >&2 || true
    exit 1
  fi
}

printf 'disk-popup status\n' >"$P_DIR/vis-status.txt"
for vis_theme in dark light modern-dark modern-light; do
  start_real_visual "theme-$vis_theme"
  VIS_WIDTH=800 VIS_HEIGHT=400 run_vis_host "theme-$vis_theme" "$P_DIR/vis-status.txt" --theme "$vis_theme"
  vout="$P_DIR/vis-theme-$vis_theme/host.out"
  grep -q "^info host_disk_popup event=show .*kind=editable .*theme=$vis_theme scale=1 .*text=\"Buffer modified on disk\"" \
    "$vout" || node_fail "theme $vis_theme popup show missing"
  ppm_popup_check "$P_DIR/vis-theme-$vis_theme/host.ppm" "$vout" present
done

start_real_visual narrow
VIS_WIDTH=320 VIS_HEIGHT=260 run_vis_host narrow "$P_DIR/vis-status.txt" --theme dark
NOUT="$P_DIR/vis-narrow/host.out"
grep -q '^info host_disk_popup event=show .*kind=editable .*rows=2 ' "$NOUT" || \
  node_fail "narrow popup did not wrap to 2 rows"
NOUT="$NOUT" node <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.env.NOUT, 'utf8').split('\n')
const vp = lines.find(l => l.startsWith('info viewport '))
const s = lines.find(l => l.startsWith('info host_disk_popup event=show '))
const lh = Number((vp.match(/ line_h=(\d+)/) || [])[1])
const g = k => Number(s.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
if (!(g('x') >= 0 && g('x') + g('w') <= 320 && g('btn0_x') >= g('x')
  && g('btn1_x') + g('btn1_w') <= g('x') + g('w')))
  { console.error('test: 165 narrow popup clipped wrong: ' + s); process.exit(1) }
if (!(g('btn0_y') >= g('y') + lh && g('btn1_y') >= g('y') + lh))
  { console.error('test: 165 narrow buttons not on second row: ' + s); process.exit(1) }
console.log('  narrow popup rows=2 clipped geometry PASS')
NODE
check_ppm_ink "$P_DIR/vis-narrow/host.ppm" 320 260 60
ppm_popup_check "$P_DIR/vis-narrow/host.ppm" "$NOUT" present

start_real_visual tiny
VIS_WIDTH=240 VIS_HEIGHT=200 run_vis_host tiny "$P_DIR/vis-status.txt" --theme light
TOUT="$P_DIR/vis-tiny/host.out"
grep -q '^info host_disk_popup event=show .*kind=editable .*theme=light ' "$TOUT" || \
  node_fail "tiny popup show missing"
TOUT="$TOUT" node <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.env.TOUT, 'utf8').split('\n')
const s = lines.find(l => l.startsWith('info host_disk_popup event=show '))
const g = k => Number(s.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
if (!(g('x') >= 0 && g('x') + g('w') <= 240 && g('y') >= 0 && g('y') + g('h') <= 200))
  { console.error('test: 165 tiny popup outside window: ' + s); process.exit(1) }
if (!(g('btn0_w') > 0 && g('btn0_h') > 0 && g('btn1_w') > 0 && g('btn1_h') > 0))
  { console.error('test: 165 tiny popup has no button hit targets: ' + s); process.exit(1) }
console.log('  tiny popup clipped geometry/hit targets PASS')
NODE
check_ppm_ink "$P_DIR/vis-tiny/host.ppm" 240 200 40
ppm_popup_check "$P_DIR/vis-tiny/host.ppm" "$TOUT" present

start_real_visual windowed
VIS_WIDTH=800 VIS_HEIGHT=400 run_vis_host windowed "$P_DIR/vis-status.txt" --theme dark --windowed-view
WOUT="$P_DIR/vis-windowed/host.out"
grep -q '^info host_disk_popup event=show .*kind=editable .*theme=dark .*text="Buffer modified on disk"' \
  "$WOUT" || node_fail "windowed popup show missing"
grep -q '^info service_window mode=windowed schema=2' "$WOUT" || \
  node_fail "windowed negotiation missing"
ppm_popup_check "$P_DIR/vis-windowed/host.ppm" "$WOUT" present

# Partial/full redraw parity: dirty edits under the overlay in normal partial
# mode must produce byte-identical step and final PPMs to --full-redraw.
cat >"$P_DIR/vis-parity.txt" <<'SCRIPT'
key x
scroll 1
point 0
text Q
SCRIPT
start_real_visual parity-partial
VIS_WIDTH=800 VIS_HEIGHT=400 run_vis_host parity-partial "$P_DIR/vis-parity.txt" --theme dark
start_real_visual parity-full
VIS_WIDTH=800 VIS_HEIGHT=400 run_vis_host parity-full "$P_DIR/vis-parity.txt" --theme dark --full-redraw
PPART="$P_DIR/vis-parity-partial/host.out"
PFULL="$P_DIR/vis-parity-full/host.out"
grep -q '^info redraw .*full=0 ' "$PPART" || node_fail "popup partial redraw never used"
if grep -q '^info redraw .*full=0 ' "$PFULL"; then
  node_fail "--full-redraw emitted partial with popup"
fi
for ppm in "$P_DIR"/vis-parity-partial/host-steps/step-*.ppm; do
  base=$(basename "$ppm")
  cmp -s "$ppm" "$P_DIR/vis-parity-full/host-steps/$base" || \
    node_fail "popup partial/full step PPM differs: $base"
done
cmp -s "$P_DIR/vis-parity-partial/host.ppm" "$P_DIR/vis-parity-full/host.ppm" || \
  node_fail "popup partial/full final PPM differs"
# Popup logs include geometry/state hashes; partial/full show event both seen.
if ! grep -q '^info host_disk_popup event=show .*kind=editable ' "$PPART" || \
   ! grep -q '^info host_disk_popup event=show .*kind=editable ' "$PFULL"; then
  node_fail "popup parity missing show logs"
fi
echo "  popup partial/full redraw PPM parity PASS"
stop_real_service

# Scale=2 editable popup PPM + pointer hit-testing under private Weston.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$P_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$P_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || { cat "$P_DIR/weston-s2.log" >&2; exit 1; }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || { cat "$P_DIR/weston-s2.log" >&2; exit 1; }
start_real_visual scale2
VIS_WAYLAND=wayland-test-s2 VIS_WIDTH=800 VIS_HEIGHT=400 \
  run_vis_host scale2 "$P_DIR/vis-status.txt" --theme dark
SCOUT="$P_DIR/vis-scale2/host.out"
grep -q '^info host_disk_popup event=show .*kind=editable .*scale=2 ' "$SCOUT" || \
  node_fail "scale2 popup show missing"
SCOUT="$SCOUT" node <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.env.SCOUT, 'utf8').split('\n')
const vp = lines.find(l => l.startsWith('info viewport '))
const s = lines.find(l => l.startsWith('info host_disk_popup event=show '))
if (!vp || !s) { console.error('test: 165 scale2 viewport/show missing'); process.exit(1) }
const g = k => Number(s.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
if (!/ scale=2 /.test(vp)) { console.error('test: 165 scale2 viewport wrong'); process.exit(1) }
if (g('accent') !== 12 || g('btn0_h') < 30)
  { console.error('test: 165 scale2 popup did not scale: ' + s); process.exit(1) }
console.log('  scale2 popup geometry scale evidence PASS')
NODE
S2DIM=$(node - "$P_DIR/vis-scale2/host.ppm" <<'NODE'
const Fs = require('fs'); const b = Fs.readFileSync(process.argv[2]); let p = 0
function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
tok(); const w = Number(tok()), h = Number(tok()); tok()
process.stdout.write(w + 'x' + h)
NODE
)
case "$S2DIM" in
  1600x800) ;;
  *) node_fail "scale2 PPM dimensions unexpected: $S2DIM" ;;
esac
# Click popup body with logical coords derived from physical show geometry and
# verify the overlay still consumed it at scale2.
S2BODY=$(popup_coords "$SCOUT" body)
cat >"$P_DIR/vis-scale2-body.txt" <<SCRIPT
click-at $S2BODY
disk-popup status
SCRIPT
VIS_WAYLAND=wayland-test-s2 VIS_WIDTH=800 VIS_HEIGHT=400 \
  run_vis_host scale2 "$P_DIR/vis-scale2-body.txt" --theme dark
grep -q '^info host_disk_popup event=pointer action=noop region=body ' \
  "$P_DIR/vis-scale2/host.out" || node_fail "scale2 popup pointer hit missing"

# =========================================================================
# C. Rendered Markdown fake service scenarios (132 additive contract field):
#    show/PPM, pointer precedence over links, Revert/Reload clear, denied
#    read-only action safe, clean/from-buffer no popup, hidden tab bar.
# =========================================================================
start_fake_md probe flagged
printf 'disk-popup status\n' >"$P_DIR/md/status.txt"
run_md_host probe "$P_DIR/md/status.txt" --theme dark
MOUT="$P_DIR/md/probe/host.out"
grep -q '^info host_disk_popup event=show pane=pane-[0-9]* view=view-[0-9]* kind=markdown buffer="Rich: doc.md" .*text="Buffer modified on disk" .*buttons=2 btn0=revert label0="Revert" .*btn1=reload label1="Reload"' \
  "$MOUT" || node_fail "markdown popup show log missing"
grep -q '^info host_disk_popup_status active=1 .*kind=markdown .*btn0=revert btn1=reload' \
  "$MOUT" || node_fail "markdown disk-popup status missing"
if grep -q 'Overwrite\|op=save\|"overwrite"\|apply' "$MOUT"; then
  node_fail "markdown popup exposed write/overwrite path"
fi
ppm_popup_check "$P_DIR/md/probe/final.ppm" "$MOUT" present

MREV=$(popup_coords "$MOUT" revert)
MBODY=$(popup_coords "$MOUT" body)
# Pointer body click over the link row is consumed by popup (no markdown link).
start_fake_md md-revert flagged
cat >"$P_DIR/md/md-revert.txt" <<SCRIPT
click-at $MBODY
disk-popup status
click-at $MREV
disk-popup status
SCRIPT
run_md_host md-revert "$P_DIR/md/md-revert.txt" --theme dark
MREVOUT="$P_DIR/md/md-revert/host.out"
grep -q '^info host_disk_popup event=pointer action=noop region=body ' "$MREVOUT" || \
  node_fail "markdown popup body click not consumed"
if grep -q 'host_markdown_pointer action=select\|host_markdown_link action=open' "$MREVOUT"; then
  node_fail "markdown popup click leaked to underlying link"
fi
grep -q '^info host_markdown_action action=revert view=view-[0-9]* source=pointer ok=1 response_ok=1 code=' \
  "$MREVOUT" || node_fail "markdown popup revert action log missing"
grep -q '^info host_disk_popup action=revert kind=markdown .*source=pointer ok=1 response_ok=1 prompt=0 .*result=reloaded' \
  "$MREVOUT" || node_fail "markdown popup revert evidence missing"
grep -q '^info host_disk_popup event=hide .*kind=markdown .*reason=cleared' "$MREVOUT" || \
  node_fail "markdown popup revert hide missing"
grep -q '^info host_disk_popup_status active=0 ' "$MREVOUT" || \
  node_fail "markdown popup status remained after revert"
if grep -q 'window_request .*op=\(apply\|save\|save-as\) ' "$MREVOUT"; then
  node_fail "markdown popup revert sent write request"
fi
ppm_popup_check "$P_DIR/md/md-revert/steps/step-03.ppm" "$MREVOUT" absent

# Script hook Reload path: markdown action=reload clears popup.
start_fake_md md-reload flagged
cat >"$P_DIR/md/md-reload.txt" <<SCRIPT
disk-popup status
disk-popup reload
disk-popup status
SCRIPT
run_md_host md-reload "$P_DIR/md/md-reload.txt" --theme light
MRLOUT="$P_DIR/md/md-reload/host.out"
grep -q '^info host_markdown_action action=reload view=view-[0-9]* source=script ok=1 response_ok=1 code=' \
  "$MRLOUT" || node_fail "markdown popup reload action log missing"
grep -q '^info host_disk_popup action=reload kind=markdown .*source=script ok=1 response_ok=1 .*result=reloaded' \
  "$MRLOUT" || node_fail "markdown popup reload evidence missing"
grep -q '^info host_disk_popup event=hide .*kind=markdown .*reason=cleared' "$MRLOUT" || \
  node_fail "markdown popup reload hide missing"
grep -q '^info host_disk_popup_status active=0 ' "$MRLOUT" || \
  node_fail "markdown popup reload status remained"
if grep -q 'window_request .*op=\(apply\|save\|save-as\) ' "$MRLOUT"; then
  node_fail "markdown popup reload sent write request"
fi
ppm_popup_check "$P_DIR/md/md-reload/final.ppm" "$MRLOUT" absent

# Denied read-only markdown action is safe/structured and leaves popup visible.
start_fake_md md-denied denied
cat >"$P_DIR/md/md-denied.txt" <<SCRIPT
disk-popup reload
disk-popup status
SCRIPT
run_md_host md-denied "$P_DIR/md/md-denied.txt" --theme dark
MDENY="$P_DIR/md/md-denied/host.out"
grep -q 'service_response .*ok=0 .*code=capability_denied' "$MDENY" || \
  node_fail "markdown denied response missing"
grep -q '^info host_disk_popup action=reload kind=markdown .*source=script ok=0 response_ok=0 prompt=0 code=capability_denied result=denied' \
  "$MDENY" || node_fail "markdown denied popup action not structured"
if grep -q 'host_disk_popup event=hide' "$MDENY"; then
  node_fail "markdown denied action hid popup"
fi
grep -q '^info host_disk_popup_status active=1 ' "$MDENY" || \
  node_fail "markdown denied action dismissed popup"

# Clean/from-buffer markdown: flag absent/false -> no popup, no show log.
start_fake_md md-clean clean
run_md_host md-clean "$P_DIR/md/status.txt" --theme dark
MCLEAN="$P_DIR/md/md-clean/host.out"
grep -q '^info host_disk_popup_status active=0 ' "$MCLEAN" || \
  node_fail "clean markdown popup status not active=0"
if grep -q 'host_disk_popup event=show' "$MCLEAN"; then
  node_fail "clean/from-buffer markdown showed popup"
fi
ppm_popup_check "$P_DIR/md/md-clean/final.ppm" "$MCLEAN" absent

# Hidden tab bar (tab_bar_hidden=1, pane y=0) still renders popup inside pane.
start_fake_md md-hidden hidden
run_md_host md-hidden "$P_DIR/md/status.txt" --theme dark
MHIDE="$P_DIR/md/md-hidden/host.out"
grep -q '^info host_disk_popup event=show .*kind=markdown ' "$MHIDE" || \
  node_fail "hidden-tab markdown popup show missing"
grep -q '^info service_pane .* y=0 ' "$MHIDE" || \
  node_fail "hidden-tab pane geometry missing"
MHIDE="$MHIDE" node <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.env.MHIDE, 'utf8').split('\n')
const s = lines.find(l => l.startsWith('info host_disk_popup event=show '))
const p = lines.find(l => /^info service_pane .* y=0 /.test(l))
if (!s || !p) { console.error('test: 165 hidden-tab popup/pane missing'); process.exit(1) }
const g = k => Number(s.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
const content = (() => {
  const m = p.match(/ x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) /)
  return { x: +m[1], y: +m[2], cols: +m[3], rows: +m[4] }
})()
if (!(g('y') >= g('content_y') && g('x') >= 0))
  { console.error('test: 165 hidden-tab popup geometry invalid'); process.exit(1) }
console.log('  hidden-tab markdown popup pane y=0 geometry PASS')
NODE
check_ppm_ink "$P_DIR/md/md-hidden/final.ppm" 800 400 120
ppm_popup_check "$P_DIR/md/md-hidden/final.ppm" "$MHIDE" present

# Scale=2 markdown popup pointer click under private Weston.
start_fake_md md-scale2 flagged
MD_S2_DIR="$P_DIR/md/md-scale2"
mkdir -p "$MD_S2_DIR/s2-steps"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 \
  timeout 50 "$BIN" --socket "$MD_S2_DIR/runtime/context.sock" \
  --token-file "$MD_S2_DIR/runtime/token" --role edit --exit-after-ready \
  --script "$P_DIR/md/status.txt" --ppm-step-dir "$MD_S2_DIR/s2-steps" \
  --ppm "$MD_S2_DIR/s2.ppm" --width 800 --height 400 --theme dark \
  >"$MD_S2_DIR/s2.out" 2>"$MD_S2_DIR/s2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: 165 md scale2 host exited $rc" >&2; cat "$MD_S2_DIR/s2.out" "$MD_S2_DIR/s2.err" >&2; exit 1; }
grep -q '^info host_disk_popup event=show .*kind=markdown .*scale=2 ' "$MD_S2_DIR/s2.out" || \
  node_fail "markdown scale2 popup show missing"
MSC2=$(popup_coords "$MD_S2_DIR/s2.out" revert)
cat >"$P_DIR/md/md-scale2-click.txt" <<SCRIPT
click-at $MSC2
disk-popup status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-s2 \
  timeout 50 "$BIN" --socket "$MD_S2_DIR/runtime/context.sock" \
  --token-file "$MD_S2_DIR/runtime/token" --role edit --exit-after-ready \
  --script "$P_DIR/md/md-scale2-click.txt" --ppm "$MD_S2_DIR/click.ppm" \
  --width 800 --height 400 --theme dark \
  >"$MD_S2_DIR/click.out" 2>"$MD_S2_DIR/click.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: 165 md scale2 click host exited $rc" >&2; cat "$MD_S2_DIR/click.out" "$MD_S2_DIR/click.err" >&2; exit 1; }
grep -q '^info host_disk_popup action=revert kind=markdown .*source=pointer ok=1 response_ok=1 .*result=reloaded' \
  "$MD_S2_DIR/click.out" || node_fail "markdown scale2 popup revert hit missing"
grep -q '^info host_disk_popup event=hide .*kind=markdown .*reason=cleared' \
  "$MD_S2_DIR/click.out" || node_fail "markdown scale2 popup hide missing"

stop_fake_md

kill -TERM -"$WESTON2_PID" 2>/dev/null || kill -TERM "$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""

# =========================================================================
# D. Safe log + token/content/path non-leak checks.
# =========================================================================
for tokf in "$P_RUNTIME/token" "$P_DIR"/md/*/runtime/token \
            "$P_DIR"/vis-*/runtime/token; do
  [ -f "$tokf" ] || continue
  tok=$(cat "$tokf")
  if grep -Fq "$tok" "$P_DIR"/real/*.out "$P_DIR"/real/*.err \
     "$P_DIR"/vis-*/host.out "$P_DIR"/vis-*/host.err \
     "$P_DIR"/md/*/host.out "$P_DIR"/md/*/*.out 2>/dev/null; then
    node_fail "capability token leaked into host logs"
  fi
done
if grep -Fq "$P_SECRET" "$P_DIR"/real/*.out "$P_DIR"/real/*.err \
   "$P_DIR"/vis-*/host.out "$P_DIR"/vis-*/host.err \
   "$P_DIR"/md/*/host.out 2>/dev/null; then
  node_fail "editable source content leaked into host logs"
fi
if grep -Fq "$M_SECRET" "$P_DIR"/md/*/host.out "$P_DIR"/md/*/svc.err 2>/dev/null; then
  node_fail "markdown source content leaked into logs"
fi
if grep -E '^info host_disk_popup ' "$P_DIR"/md/*/host.out 2>/dev/null | \
   grep -Fq 'docs/secret-source-name.md'; then
  node_fail "markdown full source path leaked into host popup logs"
fi
# Sanity: the popup logs themselves are bounded and contain no raw content.
if grep -E '^info host_disk_popup ' "$P_DIR"/real/*.out "$P_DIR"/vis-*/host.out \
   "$P_DIR"/md/*/host.out 2>/dev/null | grep -Eq "$P_SECRET|$M_SECRET|Bearer |token="; then
  node_fail "host_disk_popup log leaked secret/token material"
fi

echo "test: PASS 165 modified-on-disk popup overlay editable+markdown geometry/draw/hit/actions/themes/parity/safe logs"
