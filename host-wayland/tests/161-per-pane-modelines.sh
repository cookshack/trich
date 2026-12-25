#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 161. Per-buffer modelines belong at the top of each pane holding that buffer
# (todo 127): single/vertical/horizontal splits with distinct Dir/editable/
# Code/processes buffers, per-pane mode/save/modified/disk metadata, focus via
# modeline click, modeline/content hit boundaries, pane-local scroll/damage,
# dark/light/windowed/scale/tiny PPM parity, hidden-tab-bar geometry, partial/
# full redraw parity, and token non-leak.

M161_DIR="$TMP/modelines"
M161_W="$M161_DIR/work"
M161_RT="$M161_DIR/runtime"
M161_SOCK="$M161_RT/context.sock"
M161_TOKEN="$M161_RT/token"
M161_HOSTTOKEN="$M161_RT/host-token"
M161_PROC="$M161_DIR/proc"
M161_STEPS="$M161_DIR/steps"
mkdir -p "$M161_RT" "$M161_W/sub" "$M161_STEPS"
chmod 700 "$M161_RT"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$M161_PROC" 40
node - "$M161_W/alpha.txt" "$M161_W/beta.txt" <<'NODE'
const Fs = require('fs')
const [ a, b ] = process.argv.slice(2)
const al = []
for (let i = 0; i < 60; i++) al.push('alpha line ' + i + ' secret-free-content')
const bl = []
for (let i = 0; i < 20; i++) bl.push('beta line ' + i)
Fs.writeFileSync(a, al.join('\n') + '\n')
Fs.writeFileSync(b, bl.join('\n') + '\n')
NODE
printf 'sub one\n' >"$M161_W/sub/one.txt"
M161_SECRET="M161_SENTINEL_SECRET_7f3a"

"$GO_WRAPPER" --service socket --runtime-dir "$M161_RT" --work "$M161_W" \
  --context-id ctx-host-161-modelines --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --file-watch-interval 50 --proc-root "$M161_PROC" --proc-tick-ms 1000 \
  --proc-manual-tick --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$M161_DIR/svc.out" 2>"$M161_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M161_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 161 service exited early" >&2
    cat "$M161_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M161_SOCK" ] || {
  echo "test: 161 context socket missing" >&2
  cat "$M161_DIR/svc.err" >&2 || true
  exit 1
}
M161_TOKEN_VALUE=$(cat "$M161_TOKEN")

run_m161_host() {
  m_name=$1
  m_script=$2
  shift 2
  mkdir -p "$M161_STEPS/$m_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$M161_SOCK" --token-file "$M161_TOKEN" \
    --host-token-file "$M161_HOSTTOKEN" --role edit --work "$M161_W" \
    --exit-after-ready --script "$m_script" \
    --ppm-step-dir "$M161_STEPS/$m_name" --ppm "$M161_DIR/$m_name.ppm" \
    --width 800 --height 400 "$@" \
    >"$M161_DIR/$m_name.out" 2>"$M161_DIR/$m_name.err"
  m_rc=$?
  set -e
  if [ "$m_rc" -ne 0 ]; then
    echo "test: 161 host $m_name exited $m_rc" >&2
    cat "$M161_DIR/$m_name.out" "$M161_DIR/$m_name.err" >&2 || true
    tail -25 "$M161_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$M161_DIR/$m_name.err" || {
    echo "test: 161 host $m_name missing ready stage" >&2
    cat "$M161_DIR/$m_name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$M161_DIR/$m_name.out"; then
    echo "test: 161 host $m_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$M161_DIR/$m_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$M161_DIR/$m_name.out"; then
    echo "test: 161 host $m_name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$M161_DIR/$m_name.out" >&2 || true
    exit 1
  fi
}

# ---- 1. Probe layout: Dir + editable + Code + processes in 4 panes ----------
cat >"$M161_DIR/setup.txt" <<'SCRIPT'
open-file alpha.txt 1 1 split vertical
pane split vertical ses_main
top split horizontal
SCRIPT
run_m161_host setup "$M161_DIR/setup.txt"

M161_DIR="$M161_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const text = Fs.readFileSync(dir + '/setup.out', 'utf8')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
if (!vp) throw new Error('161 missing viewport')
const scale = Number(vp[3]), cell = Number(vp[4]), lineH = Number(vp[5])
const top = Number(vp[6])
const lines = text.split('\n')
const steps = []
let cur = { logs: [] }
for (const l of lines) {
  if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, logs: cur.logs }; cur = { logs: [] } }
  } else if (l.startsWith('info ') || l.startsWith('pointer ')) cur.logs.push(l)
}
if (!steps[1] || !steps[2] || !steps[3])
  throw new Error('161 setup steps missing')
const alphaId = (steps[1].line.match(/ active_pane=(pane-\d+)/) || [])[1]
const codeId = (steps[2].line.match(/ active_pane=(pane-\d+)/) || [])[1]
const procId = (steps[3].line.match(/ active_pane=(pane-\d+)/) || [])[1]
if (!alphaId || !codeId || !procId) throw new Error('161 setup pane ids missing')
const panes = {}
for (const l of steps[3].logs) {
  if (!l.startsWith('info service_pane ')) continue
  const m = l.match(/ pane=(pane-\d+) .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+)/)
  if (m) panes[m[1]] = { x: +m[2], y: +m[3], cols: +m[4], rows: +m[5] }
}
const dirId = Object.keys(panes).find(id => id !== alphaId && id !== codeId && id !== procId)
if (!dirId || !panes[alphaId] || !panes[codeId] || !panes[procId])
  throw new Error('161 setup pane geometry missing: ' + JSON.stringify({alphaId,dirId,codeId,procId,panes}))
const margin = 8 * scale
function modelineAt(p) {
  const x = (margin + (p.x + Math.min(p.cols, 6) * 0.5) * cell) / scale
  const y = (top + (p.y + 0.5) * lineH) / scale
  return 'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3)
}
function contentAt(p, row) {
  const x = (margin + (p.x + 4 + 2.5) * cell) / scale
  const y = (top + (p.y + 1 + row + 0.5) * lineH) / scale
  return x.toFixed(3) + ' ' + y.toFixed(3)
}
const meta = {
  scale, cell, lineH, top, margin,
  alphaId, dirId, codeId, procId,
  alphaLines: Fs.readFileSync(dir + '/work/alpha.txt', 'utf8').split('\n').length,
  panes,
  alphaMode: modelineAt(panes[alphaId]),
  dirMode: modelineAt(panes[dirId]),
  codeMode: modelineAt(panes[codeId]),
  procMode: modelineAt(panes[procId]),
  alphaContent: contentAt(panes[alphaId], 0),
  alphaContent2: contentAt(panes[alphaId], 1)
}
Fs.writeFileSync(dir + '/meta.json', JSON.stringify(meta, null, 2))
Fs.writeFileSync(dir + '/main.txt', [
  meta.alphaMode,                    // 1 focus editable via modeline
  meta.alphaMode,                    // 2 active modeline safe no-op
  'cursor-probe ' + meta.alphaMode.replace('click-at ', ''), // 3 pointer cursor over modeline
  'cursor-probe ' + meta.alphaContent, // 4 pointer cursor over editable content
  'key x',                           // 5 edit owned pane -> modified/save icon
  'key C-x u',                       // 6 undo -> clean
  'key x',                           // 7 edit again -> save icon
  'key C-x C-s',                     // 8 save -> clean
  'scroll 5',                        // 9 pane-local scroll
  'click-at ' + meta.alphaContent,   // 10 content click below modeline (set-point)
  meta.dirMode,                      // 11 focus Dir via modeline
  meta.alphaMode,                    // 12 focus editable via modeline
  meta.codeMode,                     // 13 focus Code via modeline
  meta.procMode,                     // 14 focus processes via modeline
  meta.alphaMode,                    // 15 focus editable
  'scroll -100',                     // 16 return scroll top
  'cursor-probe 0 0',                // 17 final frame for disk comparison
  'scroll 100000',                   // 18 editable bottom-end clamp reaches final line
  'scroll -100000',                  // 19 restore top scroll for disk comparison frame
].join('\n') + '\n')
NODE

run_m161_host main "$M161_DIR/main.txt" --ppm-step-dir "$M161_STEPS/main"

# ---- 2. Main assertions: per-pane modelines, focus, edit/save/scroll/damage -
M161_DIR="$M161_DIR" M161_TOKEN_VALUE="$M161_TOKEN_VALUE" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const meta = JSON.parse(Fs.readFileSync(dir + '/meta.json', 'utf8'))
const lines = Fs.readFileSync(dir + '/main.out', 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { modelines: [], pointers: [], mods: [], disks: [], reqs: [], lines: [],
           cursors: [], saves: [], panes: [], layouts: [], statuses: [],
           events: [] }
}
function fail(m) { console.error('test: 161 ' + m); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info host_modeline ')) pending.modelines.push(line)
  else if (line.startsWith('info host_modeline_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_modified_indicator ')) pending.mods.push(line)
  else if (line.startsWith('info host_disk_indicator ')) pending.disks.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info host_save_action ')) pending.saves.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info service_layout ')) pending.layouts.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { line, ...pending }
    pending = blank()
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l)).slice(0, 4)))
}
function fnum(line, key) {
  const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
function fstr(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]+)'))
  return m ? m[1] : ''
}
function modelineFor(n, pane) {
  const l = step(n).modelines.find(x => fstr(x, 'pane') === pane &&
                                         / source=modeline$/.test(x))
  if (!l) fail('step ' + n + ' missing pane modeline ' + pane)
  return l
}
function modFor(n, pane) {
  const list = step(n).mods.filter(x => fstr(x, 'pane') === pane)
  if (!list.length) fail('step ' + n + ' missing modified indicator ' + pane)
  return list[list.length - 1]
}
function checkPaneGeometry(n, pane, surface) {
  const l = modelineFor(n, pane)
  const id = fstr(l, 'pane')
  if (id !== pane) fail('wrong pane modeline ' + id + ' != ' + pane)
  if (surface && !new RegExp(' surface=' + surface + ' ').test(l))
    fail('pane ' + pane + ' surface want ' + surface + ': ' + l)
  const px = fnum(l, 'pane_x'), py = fnum(l, 'pane_y')
  const pw = fnum(l, 'pane_w'), ph = fnum(l, 'pane_h')
  const ry = fnum(l, 'row_y'), rh = fnum(l, 'row_h')
  if (!(pw > 0 && ph > 0 && rh > 0)) fail('bad pane geometry ' + l)
  if (ry !== py) fail('modeline row_y != pane_y: ' + l)
  if (Math.abs(rh - ph) > 0 && ph < rh) fail('modeline row taller than pane: ' + l)
  if (ry < meta.top) fail('modeline above content_top: ' + l)
  const ix = fnum(l, 'icon_x'), iw = fnum(l, 'icon_w')
  const sx = fnum(l, 'save_x'), sw = fnum(l, 'save_w')
  if (iw > 0 && (ix < px || ix + iw > px + pw + 0.01))
    fail('modeline icon overflows pane: ' + l)
  if (sw > 0 && (sx < px || sx + sw > px + pw + 0.01))
    fail('modeline save icon overflows pane: ' + l)
  if (fnum(l, 'clickable') !== 1) fail('per-pane modeline not clickable: ' + l)
  if (!/ source=modeline$/.test(l)) fail('modeline source wrong: ' + l)
  return l
}

// Step 1-2: clicking a pane modeline targets/focuses that pane; active clicks
// are safe no-ops with no set-point request.
one(step(1).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.alphaId + ' '), 'step1 modeline focus')
one(step(1).reqs, new RegExp('^info window_request .* op=focus .*"pane":"' + meta.alphaId + '"'), 'step1 focus request')
none(step(1).reqs, /op=apply .*set-point|op=view-scroll /, 'step1 modeline click no content action')
one(step(2).pointers, new RegExp('^info host_modeline_pointer action=noop pane=' + meta.alphaId + ' '), 'step2 active modeline noop')
none(step(2).reqs, /op=focus /, 'step2 active modeline no focus request')
none(step(2).reqs, /set-point/, 'step2 modeline no set-point')
one(step(1).layouts, new RegExp(' active_pane=' + meta.alphaId + ' '), 'step1 active pane alpha')
// All four panes hold distinct buffers/mode metadata simultaneously.
for (const [pane, surf] of [ [meta.alphaId, 'editable'], [meta.dirId, 'dir'],
                             [meta.codeId, 'code'], [meta.procId, 'processes'] ])
  checkPaneGeometry(1, pane, surf)
const roles = new Map()
for (const l of step(1).modelines) {
  if (!/ source=modeline$/.test(l)) continue
  const key = fstr(l, 'mode_key') + ':' + fstr(l, 'icon_kind')
  roles.set(fstr(l, 'pane'), key)
}
if (roles.get(meta.alphaId) !== 'text:text' ||
    roles.get(meta.dirId) !== 'dir:dir' ||
    roles.get(meta.codeId) !== 'code:robot' ||
    roles.get(meta.procId) !== 'top:text')
  fail('distinct per-pane mode metadata wrong: ' + JSON.stringify([...roles]))
// Stacked Code/processes panes have different modeline rows; side-by-side
// Dir/editable panes share row y but differ in pane x.
const aMl = modelineFor(1, meta.alphaId), dMl = modelineFor(1, meta.dirId)
const cMl = modelineFor(1, meta.codeId), pMl = modelineFor(1, meta.procId)
if (fnum(aMl, 'pane_y') !== fnum(dMl, 'pane_y') ||
    fnum(aMl, 'pane_x') === fnum(dMl, 'pane_x'))
  fail('vertical split modeline geometry wrong')
if (!(fnum(cMl, 'row_y') < fnum(pMl, 'row_y')) ||
    fnum(cMl, 'pane_x') !== fnum(pMl, 'pane_x'))
  fail('horizontal split modeline rows wrong')

// Steps 3-4: pointer cursor kind over modeline vs content row.
one(step(3).cursors, /^info host_cursor kind=pointer .* source=probe /, 'modeline cursor pointer')
one(step(4).cursors, /^info host_cursor kind=text .* source=probe /, 'content cursor text')

// Steps 5-8: edit/modified/save/undo indicators update only owning pane.
one(step(5).mods, new RegExp('surface=service pane=' + meta.alphaId + ' .*editable=1 modified=1 indicator=save tab_icon=[01] status_icon=0 focused=1$'), 'step5 alpha save indicator')
one(step(5).mods, new RegExp('surface=service pane=' + meta.dirId + ' .*modified=0 indicator=blank '), 'step5 dir clean')
checkPaneGeometry(5, meta.alphaId, 'editable')
one(step(5).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=1 disk=0 .* source=modeline$'), 'step5 alpha modified modeline')
one(step(5).modelines, new RegExp('surface=dir pane=' + meta.dirId + ' .* modified=0 .* source=modeline$'), 'step5 dir clean modeline')
one(step(5).modelines, new RegExp('surface=code pane=' + meta.codeId + ' .* modified=0 .* source=modeline$'), 'step5 code clean modeline')
one(step(5).modelines, new RegExp('surface=processes pane=' + meta.procId + ' .* modified=0 .* source=modeline$'), 'step5 top clean modeline')
one(step(6).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=0 disk=0 .* source=modeline$'), 'step6 undo clean modeline')
one(step(7).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=1 disk=0 .* source=modeline$'), 'step7 edit modified modeline')
one(step(8).saves, /^info host_save_action source=key action=request overwrite=0 .*response_ok=1/, 'step8 save action')
one(step(8).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=0 disk=0 .* source=modeline$'), 'step8 saved clean modeline')

// Step 9: pane-local scroll only alpha pane; request targets alpha pane.
one(step(9).reqs, new RegExp('op=view-scroll .*"pane":"' + meta.alphaId + '","dy":5'), 'step9 scroll request')
one(step(9).panes, new RegExp('pane=' + meta.alphaId + ' first_line=5 '), 'step9 alpha scrolled')
for (const p of [meta.dirId, meta.codeId, meta.procId])
  one(step(9).panes, new RegExp('pane=' + p + ' first_line=0 '), 'step9 other pane scroll unchanged')
// Step 10: clicking content below modeline still targets alpha pane content,
// not the modeline row; modeline click logs absent.
none(step(10).pointers, /host_modeline_pointer/, 'step10 content click modeline pointer')
one(step(10).events, /event=\["command","set-point","[0-9]+"\]/, 'step10 content click set-point event')

// Steps 11-15: modeline click focus round-trip across all four panes.
one(step(11).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.dirId + ' '), 'step11 dir modeline focus')
one(step(11).reqs, new RegExp('op=focus .*"pane":"' + meta.dirId + '"'), 'step11 dir focus request')
one(step(12).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.alphaId + ' '), 'step12 alpha modeline focus')
one(step(13).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.codeId + ' '), 'step13 code modeline focus')
one(step(14).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.procId + ' '), 'step14 top modeline focus')
one(step(15).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.alphaId + ' '), 'step15 alpha modeline focus again')
one(step(15).layouts, new RegExp(' active_pane=' + meta.alphaId + ' '), 'step15 alpha active again')
// Step 16 scroll back top; all four pane modelines remain present.
one(step(16).reqs, new RegExp('op=view-scroll .*"pane":"' + meta.alphaId + '","y":0|op=view-scroll .*"pane":"' + meta.alphaId + '","dy":-100'), 'step16 scroll top request')
one(step(16).panes, new RegExp('pane=' + meta.alphaId + ' first_line=0 '), 'step16 alpha scroll top')
// Step 18: explicit bottom-end scroll uses content rows below the pane
// modeline (raw pane rect rows minus one modeline row), so the final line is
// reachable; old raw-row clamping would stop one row short.
const alphaRawRows = meta.panes[meta.alphaId].rows
const alphaContentRows = alphaRawRows - 1
const alphaBottom = Math.max(0, meta.alphaLines - alphaContentRows)
const alphaOldBottom = Math.max(0, meta.alphaLines - alphaRawRows)
if (!(alphaBottom > alphaOldBottom))
  fail('step18 fixture cannot distinguish bottom clamp: ' + JSON.stringify({
    alphaLines: meta.alphaLines, alphaRawRows, alphaBottom, alphaOldBottom }))
one(step(18).reqs, new RegExp('op=view-scroll .*"pane":"' + meta.alphaId + '","dy":100000'), 'step18 bottom scroll request')
one(step(18).panes, new RegExp('pane=' + meta.alphaId + ' first_line=' + alphaBottom +
                               ' '), 'step18 editable bottom clamp reaches final line')
for (const p of [meta.dirId, meta.codeId, meta.procId])
  one(step(18).panes, new RegExp('pane=' + p + ' first_line=0 '), 'step18 other pane scroll unchanged')
one(step(19).panes, new RegExp('pane=' + meta.alphaId + ' first_line=0 '), 'step19 alpha scroll back to top')
for (const [pane, surf] of [ [meta.alphaId, 'editable'], [meta.dirId, 'dir'],
                             [meta.codeId, 'code'], [meta.procId, 'processes'] ])
  checkPaneGeometry(17, pane, surf)

// PPM damage: editing alpha changes alpha modeline/content but no other pane.
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok())
  tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function diffs(aFile, bFile) {
  const a = readPPM(aFile), b = readPPM(bFile)
  const out = []
  for (let y = 0; y < a.h; y++)
    for (let x = 0; x < a.w; x++) {
      const i = (y * a.w + x) * 3
      if (a.data[i] !== b.data[i] || a.data[i+1] !== b.data[i+1] ||
          a.data[i+2] !== b.data[i+2]) out.push([x, y])
    }
  return out
}
function inPane(px, py, pw, ph, x, y, scale) {
  const sx = x * scale, sy = y * scale
  return sx >= px && sx < px + pw && sy >= py && sy < py + ph
}
const alphaMl = checkPaneGeometry(17, meta.alphaId, 'editable')
const apx = fnum(alphaMl, 'pane_x'), apy = fnum(alphaMl, 'pane_y')
const apw = fnum(alphaMl, 'pane_w'), aph = fnum(alphaMl, 'pane_h')
const ary = fnum(alphaMl, 'row_y'), arh = fnum(alphaMl, 'row_h')
let d = diffs(dir + '/steps/main/step-04.ppm', dir + '/steps/main/step-05.ppm')
if (!d.length) fail('edit did not change PPM')
let inMl = 0
for (const [x, y] of d) {
  if (y < meta.top + meta.lineH) continue // global top bar/tab-bar save icon
  const sx = x * meta.scale, sy = y * meta.scale
  if (sy >= ary && sy < ary + arh && sx >= apx && sx < apx + apw) inMl++
  else if (!inPane(apx, apy, apw, aph, x, y, meta.scale))
    fail('edit changed PPM outside owning pane at ' + x + ',' + y)
}
if (!inMl) fail('edit did not draw save icon in owning modeline row')
// Scroll damage excludes the alpha modeline row (rows below own modeline only).
d = diffs(dir + '/steps/main/step-08.ppm', dir + '/steps/main/step-09.ppm')
if (!d.length) fail('scroll did not change PPM')
for (const [x, y] of d) {
  const sx = x * meta.scale, sy = y * meta.scale
  if (sy >= ary && sy < ary + arh)
    fail('pane scroll redrew modeline row at ' + x + ',' + y)
  if (!inPane(apx, apy, apw, aph, x, y, meta.scale))
    fail('pane scroll changed pixels outside owning pane at ' + x + ',' + y)
}
// Bottom-end scroll damage stays inside pane content and leaves modeline intact.
d = diffs(dir + '/steps/main/step-17.ppm', dir + '/steps/main/step-18.ppm')
if (!d.length) fail('bottom scroll did not change PPM')
for (const [x, y] of d) {
  const sx = x * meta.scale, sy = y * meta.scale
  if (sy >= ary && sy < ary + arh)
    fail('bottom scroll redrew modeline row at ' + x + ',' + y)
  if (!inPane(apx, apy, apw, aph, x, y, meta.scale))
    fail('bottom scroll changed pixels outside owning pane at ' + x + ',' + y)
}
console.log('  pane modelines/focus/edit/save/undo/scroll/damage PASS')
NODE

# ---- 3. External disk change: disk suffix+log only in owning pane ----------
printf '%s\n' "$M161_SECRET" >"$M161_W/alpha.txt"
i=0
while [ "$(grep -c 'info file_watch event=changed' "$M161_DIR/svc.err" || true)" -lt 1 ] && [ "$i" -lt 120 ]; do
  sleep 0.05
  i=$((i + 1))
done
[ "$(grep -c 'info file_watch event=changed' "$M161_DIR/svc.err" || true)" -ge 1 ] || {
  echo "test: 161 file watcher did not flag external change" >&2
  cat "$M161_DIR/svc.err" >&2 || true
  exit 1
}
printf 'cursor-probe 0 0\n' >"$M161_DIR/disk.txt"
run_m161_host disk "$M161_DIR/disk.txt"

M161_DIR="$M161_DIR" M161_TOKEN_VALUE="$M161_TOKEN_VALUE" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const meta = JSON.parse(Fs.readFileSync(dir + '/meta.json', 'utf8'))
const lines = Fs.readFileSync(dir + '/disk.out', 'utf8').split('\n')
const modelines = lines.filter(l => l.startsWith('info host_modeline '))
const disks = lines.filter(l => l.startsWith('info host_disk_indicator '))
function fail(m) { console.error('test: 161 disk ' + m); process.exit(1) }
function fnum(line, key) { const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function fstr(line, key) { const m = line.match(new RegExp(' ' + key + '=([^ ]+)')); return m ? m[1] : '' }
const alphaMl = modelines.find(l => fstr(l, 'pane') === meta.alphaId && / source=modeline$/.test(l))
if (!alphaMl) fail('missing alpha modeline')
if (!/ modified=0 disk=1 /.test(alphaMl)) fail('alpha modeline missing disk=1: ' + alphaMl)
for (const p of [meta.dirId, meta.codeId, meta.procId]) {
  const l = modelines.find(x => fstr(x, 'pane') === p && / source=modeline$/.test(x))
  if (!l) fail('missing modeline ' + p)
  if (!/ disk=0 /.test(l)) fail('non-owner pane got disk flag: ' + l)
}
if (!disks.some(l => new RegExp(' pane=' + meta.alphaId + ' .*modified_on_disk=1 indicator=disk').test(l)))
  fail('missing host_disk_indicator for owning pane')
if (disks.some(l => l.includes('pane=' + meta.dirId) || l.includes('pane=' + meta.codeId) ||
                     l.includes('pane=' + meta.procId)))
  fail('disk indicator leaked to other pane: ' + JSON.stringify(disks))
// Todo 133: owning pane also shows the prominent "Buffer modified on disk"
// popup overlay anchored in its content area below the modeline row.
const popups = lines.filter(l => l.startsWith('info host_disk_popup event=show '))
if (popups.length !== 1 ||
    !new RegExp(' pane=' + meta.alphaId + ' .*kind=editable .*text="Buffer modified on disk"'
      ).test(popups[0]))
  fail('owning pane modified-on-disk popup show missing/wrong: ' + JSON.stringify(popups))
const psx = fnum(popups[0], 'x'), psy = fnum(popups[0], 'y')
const psw = fnum(popups[0], 'w'), psh = fnum(popups[0], 'h')
function inPopup(sx, sy) {
  return sx >= psx && sx < psx + psw && sy >= psy && sy < psy + psh
}
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  tok(); const w = Number(tok()), h = Number(tok()); tok(); if (b[p] === 13 && b[p+1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
const a = readPPM(dir + '/steps/main/step-17.ppm')
const b = readPPM(dir + '/steps/disk/step-01.ppm')
const px = fnum(alphaMl, 'pane_x'), py = fnum(alphaMl, 'row_y')
const pw = fnum(alphaMl, 'pane_w'), rh = fnum(alphaMl, 'row_h')
const apane = meta.panes[meta.alphaId]
const ax0 = meta.margin + apane.x * meta.cell
const ax1 = meta.margin + (apane.x + apane.cols) * meta.cell
const ay0 = meta.top + apane.y * meta.lineH
const ay1 = meta.top + (apane.y + apane.rows) * meta.lineH
if (!(psx >= ax0 && psx + psw <= ax1 && psy >= py + rh && psy + psh <= ay1))
  fail('popup rect outside owning pane content: ' + JSON.stringify({ psx, psy, psw, psh, ax0, ax1, ay0, ay1, py, rh }))
function inModelineRow(sx, sy) {
  return sx >= px && sx < px + pw && sy >= py && sy < py + rh
}
let diff = 0
for (let y = 0; y < a.h; y++)
  for (let x = 0; x < a.w; x++) {
    const i = (y * a.w + x) * 3
    if (a.data[i] === b.data[i] && a.data[i+1] === b.data[i+1] && a.data[i+2] === b.data[i+2]) continue
    diff++
    const sx = x * meta.scale, sy = y * meta.scale
    if (sy < meta.top) continue // global top status keeps [modified on disk]
    if (!(sx >= ax0 && sx < ax1 && sy >= ay0 && sy < ay1))
      fail('disk change changed pixels outside owning pane at ' + x + ',' + y)
    if (!inModelineRow(sx, sy) && !inPopup(sx, sy))
      fail('disk change changed owning content outside popup at ' + x + ',' + y)
  }
if (!diff) fail('disk change did not visibly update owning modeline/popup')
console.log('  disk change indicator/suffix + popup only in owning pane PASS')
NODE

# ---- 4. Dark/light/windowed/narrow/tiny geometry + PPM evidence ------------
printf 'cursor-probe 0 0\n' >"$M161_DIR/static.txt"
run_m161_host light "$M161_DIR/static.txt" --theme light
run_m161_host windowed "$M161_DIR/static.txt" --windowed-view
run_m161_host tiny "$M161_DIR/static.txt" --width 240 --height 140
M161_DIR="$M161_DIR" M161_TOKEN_VALUE="$M161_TOKEN_VALUE" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const meta = JSON.parse(Fs.readFileSync(dir + '/meta.json', 'utf8'))
function fail(m) { console.error('test: 161 variants ' + m); process.exit(1) }
function fstr(line, key) { const m = line.match(new RegExp(' ' + key + '=([^ ]+)')); return m ? m[1] : '' }
function fnum(line, key) { const m = line.match(new RegExp(' ' + key + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function canReadPpm(file) {
  const b = Fs.readFileSync(file)
  if (b.subarray(0, 2).toString() !== 'P6') fail('bad ppm ' + file)
  return b.length > 100
}
for (const name of [ 'light', 'windowed', 'tiny' ]) {
  const text = Fs.readFileSync(dir + '/' + name + '.out', 'utf8')
  const mls = text.split('\n').filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
  if (mls.length < 4) fail(name + ' missing per-pane modelines: ' + mls.length)
  for (const pane of [meta.alphaId, meta.dirId, meta.codeId, meta.procId]) {
    const l = mls.find(x => fstr(x, 'pane') === pane)
    if (!l) fail(name + ' missing pane modeline ' + pane)
    if (fnum(l, 'clickable') !== 1) fail(name + ' pane modeline not clickable')
    if (!(fnum(l, 'pane_w') > 0 && fnum(l, 'row_h') > 0)) fail(name + ' bad geometry')
  }
  if (!canReadPpm(dir + '/' + name + '.ppm')) fail(name + ' ppm missing')
}
const light = Fs.readFileSync(dir + '/light.out', 'utf8')
if (!/info host_theme theme=light/.test(light)) fail('light theme log missing')
const win = Fs.readFileSync(dir + '/windowed.out', 'utf8')
if (!/info service_window |windowed|has_window=1/.test(win)) fail('windowed evidence missing')
// Existing 4-pane geometry remains identical across light/windowed; narrow
// panes keep every modeline row clipped to its pane width.
function geomMap(text) {
  const m = new Map()
  for (const l of text.split('\n')) {
    if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
    const pane = fstr(l, 'pane')
    m.set(pane, [fnum(l, 'pane_x'), fnum(l, 'pane_y'), fnum(l, 'pane_w'), fnum(l, 'pane_h')].join(','))
  }
  return m
}
if (JSON.stringify([...geomMap(light)]) !== JSON.stringify([...geomMap(win)]))
  fail('light/windowed per-pane modeline geometry diverged')
for (const l of Fs.readFileSync(dir + '/tiny.out', 'utf8').split('\n')) {
  if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
  const px = fnum(l, 'pane_x'), pw = fnum(l, 'pane_w')
  const ix = fnum(l, 'icon_x'), iw = fnum(l, 'icon_w')
  if (iw > 0 && (ix < px || ix + iw > px + pw + 0.01))
    fail('tiny pane modeline icon overflow: ' + l)
}
if (!canReadPpm(dir + '/light.ppm') || !canReadPpm(dir + '/windowed.ppm') ||
    !canReadPpm(dir + '/tiny.ppm'))
  fail('variant ppm missing')
console.log('  dark/light/windowed/narrow/tiny modeline geometry/PPM PASS')
NODE

# ---- 5. Blank-startup/hidden tab bar geometry + zero-tab hidden bar ---------
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
Z161_DIR="$M161_DIR/zero"
Z161_RT="$Z161_DIR/runtime"
Z161_WORK="$Z161_DIR/work"
mkdir -p "$Z161_RT" "$Z161_WORK"
chmod 700 "$Z161_RT"
printf 'z1\n' >"$Z161_WORK/note.txt"
printf '{"type":"server.connected","data":{}}\n' >"$Z161_DIR/empty.events"
"$GO_WRAPPER" --service socket --runtime-dir "$Z161_RT" --work "$Z161_WORK" \
  --context-id ctx-host-161-zero --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$Z161_DIR/empty.events" \
  >"$Z161_DIR/svc.out" 2>"$Z161_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$Z161_RT/context.sock" ] && [ "$i" -lt 500 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$Z161_RT/context.sock" ] || {
  echo "test: 161 zero-tab service missing" >&2
  cat "$Z161_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$M161_DIR/zero.txt" <<'SCRIPT'
command run close tab
key C-t
open-dir .
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$Z161_RT/context.sock" --token-file "$Z161_RT/token" \
  --host-token-file "$Z161_RT/host-token" --role edit --work "$Z161_WORK" \
  --exit-after-ready --script "$M161_DIR/zero.txt" --ppm "$M161_DIR/zero.ppm" \
  --width 800 --height 400 >"$M161_DIR/zero.out" 2>"$M161_DIR/zero.err"
Z161_RC=$?
set -e
[ "$Z161_RC" -eq 0 ] || {
  echo "test: 161 zero-tab host exited $Z161_RC" >&2
  cat "$M161_DIR/zero.out" "$M161_DIR/zero.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$M161_DIR/zero.err" || {
  echo "test: 161 zero-tab host missing ready" >&2
  exit 1
}
if grep -q 'response_ok=0' "$M161_DIR/zero.out"; then
  echo "test: 161 zero-tab host rejected action" >&2
  grep 'script_step .*response_ok=0' "$M161_DIR/zero.out" >&2 || true
  exit 1
fi
M161_DIR="$M161_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const text = Fs.readFileSync(dir + '/zero.out', 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: 161 zero-tab ' + m); process.exit(1) }
let hiddenPane = null, restoredPane = null, dirMl = null
for (const l of lines) {
  if (l.startsWith('info service_pane ') && / y=0 /.test(l) && / rows=19 /.test(l))
    hiddenPane = l
  if (l.startsWith('info service_pane ') && / y=1 /.test(l) && / rows=18 /.test(l))
    restoredPane = l
  if (l.startsWith('info host_modeline ') && / surface=dir .* source=modeline$/.test(l))
    dirMl = l
}
if (!hiddenPane) fail('hidden 0-tab pane y=0/full rows geometry missing')
if (!restoredPane) fail('reopened tab pane y=1 geometry missing')
if (!dirMl) fail('Dir modeline after reopen missing')
if (!/ pane_y=38 .* row_y=38 row_h=19 /.test(dirMl))
  fail('Dir modeline not below tab bar row: ' + dirMl)
console.log('  hidden tab bar/blank geometry PASS')
NODE

# Core blank startup (no tab bar): modeline at content_top row.
cat >"$M161_DIR/core-blank.txt" <<'SCRIPT'
cursor-probe 0 0
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --exit-after-ready --width 320 --height 180 --theme dark \
  --script "$M161_DIR/core-blank.txt" --ppm "$M161_DIR/core-blank.ppm" \
  >"$M161_DIR/core-blank.out" 2>"$M161_DIR/core-blank.err"
C161_RC=$?
set -e
[ "$C161_RC" -eq 0 ] || {
  echo "test: 161 core blank host exited $C161_RC" >&2
  cat "$M161_DIR/core-blank.out" "$M161_DIR/core-blank.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$M161_DIR/core-blank.err" || {
  echo "test: 161 core blank missing ready" >&2
  exit 1
}
grep -q '^info host_modeline surface=core pane=- .* clickable=0 .* source=modeline$' \
  "$M161_DIR/core-blank.out" || {
  echo "test: 161 core blank modeline missing" >&2
  grep 'host_modeline' "$M161_DIR/core-blank.out" >&2 || true
  exit 1
}
M161_DIR="$M161_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const text = Fs.readFileSync(dir + '/core-blank.out', 'utf8')
const vp = text.match(/^info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/m)
const ml = text.match(/^info host_modeline surface=core pane=- .* pane_y=(\d+) pane_w=(\d+) pane_h=(\d+) row_y=(\d+) row_h=(\d+)/m)
if (!vp || !ml) { console.error('test: 161 core blank geometry missing'); process.exit(1) }
if (Number(ml[1]) !== Number(vp[6]) || Number(ml[4]) !== Number(vp[6])) {
  console.error('test: 161 core modeline not at content_top/no tab bar: ' + ml[0]); process.exit(1)
}
if (Number(ml[5]) !== Number(vp[5])) { console.error('test: 161 core modeline height wrong'); process.exit(1) }
const b = Fs.readFileSync(dir + '/core-blank.ppm')
if (b.subarray(0, 2).toString() !== 'P6') { console.error('test: 161 core blank ppm bad'); process.exit(1) }
console.log('  core blank startup modeline at content_top (no tab bar) PASS')
NODE

# ---- 6. Partial vs full redraw parity with modeline dirtiness --------------
start_p161_parity() {
  p_name=$1
  p_rt="$M161_DIR/parity-$p_name/runtime"
  p_work="$M161_DIR/parity-work"
  mkdir -p "$p_rt" "$p_work"
  chmod 700 "$p_rt"
  printf 'a1\na2\na3\na4\na5\na6\na7\na8\n' >"$p_work/parity-a.txt"
  printf 'b1\nb2\nb3\nb4\nb5\nb6\n' >"$p_work/parity-b.txt"
  printf '{"type":"server.connected","data":{}}\n' >"$M161_DIR/parity-empty.events"
  "$GO_WRAPPER" --service socket --runtime-dir "$p_rt" --work "$p_work" \
    --context-id "ctx-host-161-$p_name-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$M161_DIR/parity-empty.events" \
    >"$M161_DIR/parity-$p_name/svc.out" 2>"$M161_DIR/parity-$p_name/svc.err" &
  P161_PID=$!
  i=0
  while [ ! -S "$p_rt/context.sock" ] && [ "$i" -lt 400 ]; do
    sleep 0.02; i=$((i + 1))
  done
  [ -S "$p_rt/context.sock" ] || { echo "test: 161 parity service $p_name missing" >&2; exit 1; }
}
stop_p161_parity() {
  if [ -n "${P161_PID:-}" ]; then
    kill -TERM "$P161_PID" 2>/dev/null || true
    wait "$P161_PID" 2>/dev/null || true
    P161_PID=""
  fi
}
run_p161_parity_host() {
  p_name=$1
  shift
  p_rt="$M161_DIR/parity-$p_name/runtime"
  p_work="$M161_DIR/parity-work"
  p_dir="$M161_DIR/parity-$p_name"
  mkdir -p "$p_dir/steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$p_rt/context.sock" --token-file "$p_rt/token" --role edit \
    --work "$p_work" --exit-after-ready --script "$p_dir/script.txt" \
    --ppm-step-dir "$p_dir/steps" --ppm "$p_dir/final.ppm" \
    --width 800 --height 360 "$@" >"$p_dir/host.out" 2>"$p_dir/host.err"
  p_rc=$?
  set -e
  [ "$p_rc" -eq 0 ] || {
    echo "test: 161 parity host $p_name exited $p_rc" >&2
    cat "$p_dir/host.out" "$p_dir/host.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$p_dir/host.err" || { echo "test: 161 parity $p_name ready missing" >&2; exit 1; }
  if grep -q 'response_ok=0' "$p_dir/host.out"; then
    echo "test: 161 parity $p_name rejected action" >&2
    grep 'script_step .*response_ok=0' "$p_dir/host.out" >&2 || true
    exit 1
  fi
}
cat >"$M161_DIR/parity-script.txt" <<'SCRIPT'
open-file parity-a.txt 1 1
open-file parity-b.txt 1 1 split vertical
key x
scroll 3
key C-x C-s
key C-/
SCRIPT
start_p161_parity partial
printf 'open-file parity-a.txt 1 1\nopen-file parity-b.txt 1 1 split vertical\nkey x\nscroll 3\nkey C-x C-s\nkey C-x u\n' >"$M161_DIR/parity-partial/script.txt"
run_p161_parity_host partial
stop_p161_parity
start_p161_parity full
printf 'open-file parity-a.txt 1 1\nopen-file parity-b.txt 1 1 split vertical\nkey x\nscroll 3\nkey C-x C-s\nkey C-x u\n' >"$M161_DIR/parity-full/script.txt"
run_p161_parity_host full --full-redraw
stop_p161_parity
if ! grep -q '^info redraw .*full=0 ' "$M161_DIR/parity-partial/host.out"; then
  echo "test: 161 partial redraw never used" >&2
  grep 'info redraw' "$M161_DIR/parity-partial/host.out" >&2 || true
  exit 1
fi
if grep -q '^info redraw .*full=0 ' "$M161_DIR/parity-full/host.out"; then
  echo "test: 161 --full-redraw emitted partial" >&2
  exit 1
fi
for ppm in "$M161_DIR"/parity-partial/steps/step-*.ppm; do
  base=$(basename "$ppm")
  if ! cmp -s "$ppm" "$M161_DIR/parity-full/steps/$base"; then
    echo "test: 161 partial/full PPM differs: $base" >&2
    exit 1
  fi
done
grep -q '^info host_modeline surface=editable .* modified=1 .* source=modeline$' \
  "$M161_DIR/parity-partial/host.out" || {
  echo "test: 161 parity modeline modified evidence missing" >&2
  exit 1
}
echo "  partial/full per-pane modeline redraw parity PASS"

# ---- 7. Scale=2 core PPM evidence (private headless Weston) -----------------
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m161s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M161_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-m161s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$M161_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
M161_W2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-m161s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-m161s2" ] || {
  echo "test: 161 scale2 weston socket missing" >&2
  cat "$M161_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$M161_W2_PID" 2>/dev/null || true
  kill -KILL -"$M161_W2_PID" 2>/dev/null || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-m161s2 timeout 25 "$BIN" \
  --exit-after-ready --width 400 --height 200 --theme light \
  --script "$M161_DIR/core-blank.txt" --ppm "$M161_DIR/scale2.ppm" \
  >"$M161_DIR/scale2.out" 2>"$M161_DIR/scale2.err"
C161_S2_RC=$?
set -e
kill -TERM -"$M161_W2_PID" 2>/dev/null || true
i=0
while kill -0 "$M161_W2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do sleep 0.02; i=$((i + 1)); done
kill -KILL -"$M161_W2_PID" 2>/dev/null || true
wait "$M161_W2_PID" 2>/dev/null || true
[ "$C161_S2_RC" -eq 0 ] || {
  echo "test: 161 scale2 host exited $C161_S2_RC" >&2
  cat "$M161_DIR/scale2.out" "$M161_DIR/scale2.err" >&2 || true
  exit 1
}
grep -q '^info host_modeline surface=core pane=- .* source=modeline$' "$M161_DIR/scale2.out" || {
  echo "test: 161 scale2 modeline missing" >&2
  exit 1
}
grep -q '^info surface=.*scale=2' "$M161_DIR/scale2.out" || {
  echo "test: 161 scale2 surface scale evidence missing" >&2
  grep 'info surface=' "$M161_DIR/scale2.out" >&2 || true
  exit 1
}
check_ppm_ink "$M161_DIR/scale2.ppm" 800 400 100

# ---- 8. Token/secret non-leak ----------------------------------------------
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
if grep -Fq "$M161_TOKEN_VALUE" "$M161_DIR"/*.out "$M161_DIR"/*.err \
    "$M161_DIR"/parity-*/host.out "$M161_DIR"/parity-*/host.err \
    "$M161_DIR"/parity-*/svc.* "$M161_W"/* 2>/dev/null; then
  echo "test: 161 capability token leaked" >&2
  exit 1
fi
if grep -aFq "$M161_TOKEN_VALUE" "$M161_DIR"/*.ppm "$M161_STEPS"/*/*.ppm \
    "$M161_DIR"/parity-*/steps/*.ppm 2>/dev/null; then
  echo "test: 161 capability token leaked into PPM" >&2
  exit 1
fi
if grep -Fq "$M161_SECRET" "$M161_DIR"/*.out "$M161_DIR"/*.err 2>/dev/null; then
  echo "test: 161 disk marker leaked into logs" >&2
  exit 1
fi
if [ -f "$M161_DIR/zero/runtime/token" ]; then
  ztok=$(cat "$M161_DIR/zero/runtime/token")
  if grep -Fq "$ztok" "$M161_DIR"/zero.out "$M161_DIR"/zero.err \
      "$M161_DIR"/zero/svc.* 2>/dev/null; then
    echo "test: 161 zero-tab capability token leaked" >&2
    exit 1
  fi
fi
echo "test: PASS per-pane modelines (todo 127)"
