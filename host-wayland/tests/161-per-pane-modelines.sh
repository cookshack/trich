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
const margin = 0 * scale
function modelineAt(p) {
  const x = (margin + (p.x + Math.min(p.cols, 6) * 0.5) * cell) / scale
  const y = (top + (p.y + 0.5) * lineH) / scale
  return 'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3)
}
function contentAt(p, row, modeline) {
  const x = (margin + (p.x + 4 + 2.5) * cell) / scale
  const y = (top + (p.y + (modeline ? 1 : 0) + row + 0.5) * lineH) / scale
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
  procContent: 'click-at ' + contentAt(panes[procId], 0, 0),
  alphaContent: contentAt(panes[alphaId], 0, 1),
  alphaContent2: contentAt(panes[alphaId], 1, 1)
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
  meta.procContent,                  // 14 focus processes via content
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
// Three panes hold mode metadata modelines; Top has no pane modeline because
// its procps summary line already starts with "top".
for (const [pane, surf] of [ [meta.alphaId, 'editable'], [meta.dirId, 'dir'],
                             [meta.codeId, 'code'] ])
  checkPaneGeometry(1, pane, surf)
none(step(1).modelines, new RegExp(' pane=' + meta.procId + ' '), 'top pane modeline should be omitted')
const roles = new Map()
for (const l of step(1).modelines) {
  if (!/ source=modeline$/.test(l)) continue
  const key = fstr(l, 'mode_key') + ':' + fstr(l, 'icon_kind')
  roles.set(fstr(l, 'pane'), key)
}
if (roles.get(meta.alphaId) !== 'text:text' ||
    roles.get(meta.dirId) !== 'dir:dir' ||
    roles.get(meta.codeId) !== 'code:robot')
  fail('distinct per-pane mode metadata wrong: ' + JSON.stringify([...roles]))
// Stacked Code/Top panes have different modeline rows; side-by-side
// Dir/editable panes share row y but differ in pane x.
const aMl = modelineFor(1, meta.alphaId), dMl = modelineFor(1, meta.dirId)
const cMl = modelineFor(1, meta.codeId)
if ((aMl.match(/ label="([^"]*)"/) || [])[1] !== 'alpha.txt')
  fail('editable left label must be basename only: ' + aMl)
if ((dMl.match(/ label="([^"]*)"/) || [])[1] !== '')
  fail('Dir top-line label changed: ' + dMl)
if ((cMl.match(/ label="([^"]*)"/) || [])[1] !== 'Fix parser')
  fail('Code label changed: ' + cMl)
if (fnum(aMl, 'pane_y') !== fnum(dMl, 'pane_y') ||
    fnum(aMl, 'pane_x') === fnum(dMl, 'pane_x'))
  fail('vertical split modeline geometry wrong')
if (!(meta.panes[meta.codeId].y < meta.panes[meta.procId].y) ||
    meta.panes[meta.codeId].x !== meta.panes[meta.procId].x)
  fail('horizontal split pane geometry wrong')

// Steps 3-4: pointer cursor kind over modeline vs content row.
one(step(3).cursors, /^info host_cursor kind=pointer .* source=probe /, 'modeline cursor pointer')
one(step(4).cursors, /^info host_cursor kind=text .* source=probe /, 'content cursor text')

// Steps 5-8: edit/modified/save/undo indicators update only owning pane.
one(step(5).mods, new RegExp('surface=service pane=' + meta.alphaId + ' .*editable=1 modified=1 indicator=save status_icon=0 focused=1$'), 'step5 alpha save indicator')
one(step(5).mods, new RegExp('surface=service pane=' + meta.dirId + ' .*modified=0 indicator=blank '), 'step5 dir clean')
checkPaneGeometry(5, meta.alphaId, 'editable')
one(step(5).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=1 disk=0 .* source=modeline$'), 'step5 alpha modified modeline')
one(step(5).modelines, new RegExp('surface=dir pane=' + meta.dirId + ' .* modified=0 .* source=modeline$'), 'step5 dir clean modeline')
one(step(5).modelines, new RegExp('surface=code pane=' + meta.codeId + ' .* modified=0 .* source=modeline$'), 'step5 code clean modeline')
none(step(5).modelines, new RegExp(' pane=' + meta.procId + ' '), 'step5 top pane modeline should be omitted')
one(step(6).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=0 disk=0 .* source=modeline$'), 'step6 undo clean modeline')
one(step(7).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=1 disk=0 .* source=modeline$'), 'step7 edit modified modeline')
one(step(8).saves, /^info host_save_action source=key action=request overwrite=0 .*response_ok=1/, 'step8 save action')
one(step(8).modelines, new RegExp('surface=editable pane=' + meta.alphaId + ' .* modified=0 disk=0 .* source=modeline$'), 'step8 saved clean modeline')

// Step 9: pane-local scroll only alpha pane; request targets alpha pane.
one(step(9).reqs, new RegExp('op=view-scroll .*"pane":"' + meta.alphaId + '","dy":5'), 'step9 scroll request')
one(step(9).panes, new RegExp('pane=' + meta.alphaId + ' first_line=5 '), 'step9 alpha scrolled')
function paneFirstLine(n, pane) {
  const l = step(n).panes.find(x => new RegExp(' pane=' + pane + ' ').test(x))
  if (!l) fail('step ' + n + ' missing pane ' + pane)
  return Number((l.match(/ first_line=(\d+) /) || [])[1])
}
for (const p of [meta.dirId, meta.codeId, meta.procId])
  if (paneFirstLine(9, p) !== paneFirstLine(1, p))
    fail('step9 other pane scroll changed ' + p + ': ' + paneFirstLine(1, p) + ' -> ' + paneFirstLine(9, p))
// Step 10: clicking content below modeline still targets alpha pane content,
// not the modeline row; modeline click logs absent.
none(step(10).pointers, /host_modeline_pointer/, 'step10 content click modeline pointer')
one(step(10).events, /event=\["command","set-point","[0-9]+"\]/, 'step10 content click set-point event')

// Steps 11-15: modeline click focus round-trip across all four panes.
one(step(11).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.dirId + ' '), 'step11 dir modeline focus')
one(step(11).reqs, new RegExp('op=focus .*"pane":"' + meta.dirId + '"'), 'step11 dir focus request')
one(step(12).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.alphaId + ' '), 'step12 alpha modeline focus')
one(step(13).pointers, new RegExp('^info host_modeline_pointer action=focus pane=' + meta.codeId + ' '), 'step13 code modeline focus')
one(step(14).reqs, new RegExp('op=focus .*"pane":"' + meta.procId + '"'), 'step14 top content focus request')
none(step(14).pointers, /host_modeline_pointer/, 'step14 top content focus not modeline')
one(step(14).layouts, new RegExp(' active_pane=' + meta.procId + ' '), 'step14 top active after focus')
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
// Legacy service snapshots still clamp with the reserved tab row until the
// companion single-area logic slice (156) merges; allow a one-row delta.
{
  const clamp = step(18).panes.find(l => new RegExp('pane=' + meta.alphaId + ' ').test(l)) || ''
  const first = Number((clamp.match(/ first_line=(\d+) /) || [])[1])
  if (!(first === alphaBottom || first === alphaBottom + 1))
    fail('step18 editable bottom clamp first_line=' + first + ' want ' + alphaBottom)
}
for (const p of [meta.dirId, meta.codeId, meta.procId])
  if (paneFirstLine(18, p) !== paneFirstLine(1, p))
    fail('step18 other pane scroll changed ' + p + ': ' + paneFirstLine(1, p) + ' -> ' + paneFirstLine(18, p))
one(step(19).panes, new RegExp('pane=' + meta.alphaId + ' first_line=0 '), 'step19 alpha scroll back to top')
for (const [pane, surf] of [ [meta.alphaId, 'editable'], [meta.dirId, 'dir'],
                             [meta.codeId, 'code'] ])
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
  if (y < meta.top) continue // global top status/echo bar above pane content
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
if ((alphaMl.match(/ label="([^"]*)"/) || [])[1] !== 'alpha.txt [disk]')
  fail('alpha disk modeline label must keep basename + [disk]: ' + alphaMl)
for (const p of [meta.dirId, meta.codeId]) {
  const l = modelines.find(x => fstr(x, 'pane') === p && / source=modeline$/.test(x))
  if (!l) fail('missing modeline ' + p)
  if (!/ disk=0 /.test(l)) fail('non-owner pane got disk flag: ' + l)
}
if (modelines.some(x => fstr(x, 'pane') === meta.procId))
  fail('top pane should have no modeline')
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
run_m161_host modern "$M161_DIR/static.txt" --theme modern-dark
run_m161_host narrow "$M161_DIR/static.txt" --width 120 --height 100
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
for (const name of [ 'light', 'windowed', 'tiny', 'modern', 'narrow' ]) {
  const text = Fs.readFileSync(dir + '/' + name + '.out', 'utf8')
  const mls = text.split('\n').filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l))
  if (mls.length < 3) fail(name + ' missing per-pane modelines: ' + mls.length)
  if (mls.some(x => fstr(x, 'pane') === meta.procId))
    fail(name + ' top pane should have no modeline')
  for (const pane of [meta.alphaId, meta.dirId, meta.codeId]) {
    const l = mls.find(x => fstr(x, 'pane') === pane)
    if (!l) fail(name + ' missing pane modeline ' + pane)
    if (fnum(l, 'clickable') !== 1) fail(name + ' pane modeline not clickable')
    if (!(fnum(l, 'pane_w') > 0 && fnum(l, 'row_h') > 0)) fail(name + ' bad geometry')
    const px = fnum(l, 'pane_x'), py = fnum(l, 'pane_y')
    const pw = fnum(l, 'pane_w'), ry = fnum(l, 'row_y'), rh = fnum(l, 'row_h')
    const cp = fnum(l, 'close_present'), cx = fnum(l, 'close_x')
    const cw = fnum(l, 'close_w'), cy = fnum(l, 'close_y'), ch = fnum(l, 'close_h')
    if (cp === 1) {
      if (!(cw > 0 && ch > 0 && cy === ry && ch === rh))
        fail(name + ' close slot row geometry wrong: ' + l)
      if (cx < px || cx + cw > px + pw + 0.01)
        fail(name + ' close slot overflow: ' + l)
    } else if (cp !== 0 || cw !== 0) {
      fail(name + ' hidden close slot must have zero geometry: ' + l)
    }
    const dw = fnum(l, 'dir_w'), dx = fnum(l, 'dir_x')
    if (dw > 0) {
      const right = cp === 1 ? cx : px + pw
      if (dx < px || dx + dw > right + 0.01)
        fail(name + ' dir region overlap/overflow: ' + l)
    }
    if (/ surface=dir /.test(l)) {
      if (fnum(l, 'modeline_rows') !== 0 || ry !== py)
        fail(name + ' Dir top-line geometry wrong: ' + l)
      if ((l.match(/ label="([^"]*)"/) || [])[1] !== '')
        fail(name + ' Dir top line drew a visible label: ' + l)
    }
    if (/ surface=editable /.test(l)) {
      const label = (l.match(/ label="([^"]*)"/) || [])[1] || ''
      if (/^(Text|Dir|Code|Rich|JavaScript|Go|CSS)[ :]/.test(label))
        fail(name + ' editable label has mode-name text: ' + l)
      if (label !== 'alpha.txt' && label !== 'alpha.txt [disk]')
        fail(name + ' editable label must be basename only: ' + l)
      if (name !== 'tiny' && name !== 'narrow' && !(/ dir_w=[1-9]/.test(l)))
        fail(name + ' editable dir missing: ' + l)
    }
  }
  if (!canReadPpm(dir + '/' + name + '.ppm')) fail(name + ' ppm missing')
}
const light = Fs.readFileSync(dir + '/light.out', 'utf8')
if (!/info host_theme theme=light/.test(light)) fail('light theme log missing')
const modern = Fs.readFileSync(dir + '/modern.out', 'utf8')
if (!/info host_theme theme=modern-dark/.test(modern)) fail('modern theme log missing')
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
    !canReadPpm(dir + '/tiny.ppm') || !canReadPpm(dir + '/modern.ppm') ||
    !canReadPpm(dir + '/narrow.ppm'))
  fail('variant ppm missing')
// Ultra-narrow 4-pane layout must hide non-overlapping close slots (no false
// close geometry) while keeping every pane's top line safely clipped.
let narrowHidden = 0
for (const l of Fs.readFileSync(dir + '/narrow.out', 'utf8').split('\n')) {
  if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
  const px = fnum(l, 'pane_x'), pw = fnum(l, 'pane_w')
  const cp = fnum(l, 'close_present'), cx = fnum(l, 'close_x')
  const cw = fnum(l, 'close_w')
  if (cp === 0) {
    narrowHidden++
    if (cw !== 0) fail('narrow hidden close slot has geometry: ' + l)
  } else if (cx < px || cx + cw > px + pw + 0.01) {
    fail('narrow close slot overflow: ' + l)
  }
}
if (!narrowHidden) fail('ultra-narrow layout did not hide any close slot')
console.log('  dark/light/windowed/narrow/tiny/modern modeline geometry/PPM PASS')
NODE

# ---- 4b. Per-pane close x across editable/Dir/Code/top (close precedence) ---
# Reuse the live 4-pane service (geometry from setup): close x on editable and
# Dir closes via normal close-buffer; Code/top close x sends the same normal
# close-buffer request for the owning pane's view (service may reject with
# unsupported_view_kind until the all-buffers logic slice; no host mutation/
# focus/no-op fallback).
M161_DIR="$M161_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const meta = JSON.parse(Fs.readFileSync(dir + '/meta.json', 'utf8'))
const text = Fs.readFileSync(dir + '/setup.out', 'utf8')
const lines = text.split('\n')
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/scale=(\d+)/) || [])[1]) || 1
const last = new Map()
for (const l of lines) {
  if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
  const pane = (l.match(/ pane=([^ ]+)/) || [])[1]
  const view = (l.match(/ view="([^"]+)"/) || [])[1] || ''
  const surface = (l.match(/ surface=([^ ]+)/) || [])[1]
  const cx = Number((l.match(/ close_x=(-?\d+)/) || [])[1])
  const cy = Number((l.match(/ close_y=(-?\d+)/) || [])[1])
  const cw = Number((l.match(/ close_w=(-?\d+)/) || [])[1])
  const ch = Number((l.match(/ close_h=(-?\d+)/) || [])[1])
  const cp = Number((l.match(/ close_present=(\d+)/) || [])[1])
  if (pane) last.set(pane, { pane, view, surface, cx, cy, cw, ch, cp })
}
const metaOut = {}
const script = []
for (const [name, pane] of [['alpha', meta.alphaId], ['dir', meta.dirId],
                             ['code', meta.codeId]]) {
  const g = last.get(pane)
  if (!g || g.cp !== 1 || !g.view || !(g.cw > 0))
    throw new Error('161 closex geometry missing for ' + name + ': ' + JSON.stringify(g))
  const x = (g.cx + g.cw / 2) / scale
  const y = (g.cy + g.ch / 2) / scale
  metaOut[name] = { ...g, click: 'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3) }
  script.push(metaOut[name].click)
}
Fs.writeFileSync(dir + '/closex.json', JSON.stringify(metaOut, null, 2))
script.push('cursor-probe 0 0')
Fs.writeFileSync(dir + '/closex.txt', script.join('\n') + '\n')
NODE
mkdir -p "$M161_DIR/closex"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$M161_SOCK" --token-file "$M161_TOKEN" \
  --host-token-file "$M161_HOSTTOKEN" --role edit --work "$M161_W" \
  --exit-after-ready --script "$M161_DIR/closex.txt" --ppm "$M161_DIR/closex.ppm" \
  --width 800 --height 400 >"$M161_DIR/closex.out" 2>"$M161_DIR/closex.err"
CLX_RC=$?
set -e
[ "$CLX_RC" -eq 0 ] || {
  echo "test: 161 closex host exited $CLX_RC" >&2
  cat "$M161_DIR/closex.out" "$M161_DIR/closex.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$M161_DIR/closex.err" || {
  echo "test: 161 closex missing ready" >&2
  exit 1
}
M161_DIR="$M161_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.M161_DIR
const meta = JSON.parse(Fs.readFileSync(dir + '/closex.json', 'utf8'))
const text = Fs.readFileSync(dir + '/closex.out', 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: 161 closex ' + m); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
function none(re, desc) {
  if (lines.some(l => re.test(l))) fail(desc + ' unexpected ' + re)
}
for (const name of ['alpha', 'dir', 'code']) {
  const m = meta[name]
  one(new RegExp('^info window_request .* op=close-buffer .*"view":"' + m.view + '"'), name + ' close-buffer request')
  one(new RegExp('^info host_close_buffer phase=close source=pointer action=close choice=none view=' + m.view + ' '), name + ' close log')
  one(new RegExp('^info host_close_buffer .* source=pointer action=close .* view=' + m.view + ''), name + ' pointer close target')
}
one(/^info host_close_buffer phase=close source=pointer action=close .* view=[^ ]+ .*response_ok=1 .*no_mutation=0/, 'editable/Dir close succeeded')
// Close hit takes precedence over modeline focus/no-op (no focus request or
// modeline pointer log from close clicks).
none(/^info host_modeline_pointer /, 'close click did not fall through to modeline focus/noop')
// Final service state after closes: alpha+Dir+Code closed (top stays active;
// Code close now also succeeds on the current all-buffers logic slice).
one(/^info service_layout .* views=2 .* active_kind=processes /, 'final service layout after closes')
const codeLog = lines.find(l => l.startsWith('info host_close_buffer ') &&
  new RegExp(' view=' + meta.code.view + ' ').test(l))
if (!codeLog) fail('Code close log missing')
if (meta.proc) fail('top pane should not have a close-x geometry entry')
console.log('  close x editable/Dir close + Code/top close-buffer requests/precedence PASS')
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
let noBarPane = null, dirMl = null, vp = null
for (const l of lines) {
  if (l.startsWith('info viewport ')) vp = l
  if (l.startsWith('info service_pane ') && / y=0 /.test(l) && / rows=20 /.test(l))
    noBarPane = l
  if (l.startsWith('info host_modeline ') && / surface=dir .* source=modeline$/.test(l))
    dirMl = l
}
if (!noBarPane) fail('no-tab pane y=0/full rows geometry missing')
if (lines.some(l => l.startsWith('info service_pane ') && / y=1 /.test(l)))
  fail('no-tab layout emitted a visible-tab y=1 pane')
if (lines.some(l => l.startsWith('info host_tab_bar ')))
  fail('no-tab layout emitted host_tab_bar log')
if (lines.some(l => /op=tab /.test(l)))
  fail('no-tab layout sent op=tab request')
if (!dirMl) fail('Dir modeline missing')
const topM = vp && vp.match(/ line_h=(\d+) content_top=(\d+) /)
if (!topM) fail('viewport missing')
const top = Number(topM[2]), lh = Number(topM[1])
const dirRowH = lh + 2
if (!new RegExp(' pane_y=' + top + ' .* row_y=' + top + ' row_h=' + dirRowH + ' ').test(dirMl))
  fail('Dir modeline not at content row 0: ' + dirMl)
console.log('  no-tab bar/blank geometry PASS')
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
if (Number(ml[5]) !== Number(vp[5]) + 2 * Number(vp[3])) { console.error('test: 161 core modeline height wrong'); process.exit(1) }
const b = Fs.readFileSync(dir + '/core-blank.ppm')
if (b.subarray(0, 2).toString() !== 'P6') { console.error('test: 161 core blank ppm bad'); process.exit(1) }
console.log('  core blank startup modeline at content_top (no tab bar) PASS')
NODE

# ---- 5a. Core/no-service host-local About close x --------------------------
cat >"$M161_DIR/core-about-probe.txt" <<'SCRIPT'
command run about
cursor-probe 0 0
SCRIPT
run_c161_core_about() {
  ca_name=$1
  ca_script=$2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
    --exit-after-ready --width 400 --height 200 --theme dark \
    --script "$ca_script" --ppm "$M161_DIR/core-about-$ca_name.ppm" \
    >"$M161_DIR/core-about-$ca_name.out" 2>"$M161_DIR/core-about-$ca_name.err"
  ca_rc=$?
  set -e
  [ "$ca_rc" -eq 0 ] || {
    echo "test: 161 core-about $ca_name host exited $ca_rc" >&2
    cat "$M161_DIR/core-about-$ca_name.out" "$M161_DIR/core-about-$ca_name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$M161_DIR/core-about-$ca_name.err" || {
    echo "test: 161 core-about $ca_name missing ready" >&2
    exit 1
  }
  if grep -q 'response_ok=0' "$M161_DIR/core-about-$ca_name.out"; then
    echo "test: 161 core-about $ca_name rejected action" >&2
    exit 1
  fi
}
run_c161_core_about probe "$M161_DIR/core-about-probe.txt"
M161_DIR="$M161_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.M161_DIR
const out = fs.readFileSync(path.join(dir, 'core-about-probe.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 161 core-about probe ' + m); process.exit(1) }
const vp = out.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/scale=(\d+)/) || [])[1]) || 1
const ml = out.filter(l => l.startsWith('info host_modeline surface=core ') &&
  / source=modeline$/.test(l)).pop() || ''
if (!ml) fail('core modeline missing')
if (!/ close_present=1 /.test(ml)) fail('core About close slot missing: ' + ml)
if (!/ dir=""/.test(ml)) fail('core About modeline kept cwd while special active: ' + ml)
if (/label="Text[ :]/.test(ml))
  fail('core About modeline leaked mode-name prefix: ' + ml)
const fnum = (l, k) => Number((l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')) || [])[1])
const cx = fnum(ml, 'close_x'), cy = fnum(ml, 'close_y')
const cw = fnum(ml, 'close_w'), ch = fnum(ml, 'close_h')
const x = (cx + cw / 2) / scale, y = (cy + ch / 2) / scale
fs.writeFileSync(path.join(dir, 'core-about-act.txt'), [
  'command run about',
  'cursor-probe ' + x.toFixed(3) + ' ' + y.toFixed(3),
  'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3),
  'cursor-probe 0 0',
].join('\n') + '\n')
NODE
run_c161_core_about act "$M161_DIR/core-about-act.txt"
grep -q '^info host_cursor kind=pointer .* source=probe ' "$M161_DIR/core-about-act.out" || {
  echo "test: 161 core-about close pointer cursor missing" >&2
  exit 1
}
grep -q '^info host_close_buffer phase=close source=pointer action=close choice=none view=special path="about" ok=1 response_ok=1 code=closed_special .*no_mutation=0$' \
  "$M161_DIR/core-about-act.out" || {
  echo "test: 161 core-about closed_special log missing" >&2
  grep 'host_close_buffer' "$M161_DIR/core-about-act.out" >&2 || true
  exit 1
}
grep -q '^info about_close action=close .* source=pointer$' "$M161_DIR/core-about-act.out" || {
  echo "test: 161 core-about about_close missing" >&2
  exit 1
}
if grep -q '^info host_modeline_pointer ' "$M161_DIR/core-about-act.out"; then
  echo "test: 161 core-about close fell through to modeline pointer" >&2
  exit 1
fi
check_ppm_ink "$M161_DIR/core-about-act.ppm" 400 200 100
echo "  core/no-service About close x fallback PASS"

# ---- 5b. Editable dir right-align/per-pane cwd + close-x/Dir focus/dirty prompt
ED_DIR="$M161_DIR/edml"
ED_HOME="$ED_DIR/home"
ED_WORK="$ED_HOME/proj"
ED_RT="$ED_DIR/runtime"
ED_STEPS_GEOM="$ED_DIR/steps-geom"
ED_STEPS_ACT="$ED_DIR/steps-act"
mkdir -p "$ED_RT" "$ED_WORK/sub" "$ED_WORK/moved" "$ED_WORK/docs" \
  "$ED_STEPS_GEOM" "$ED_STEPS_ACT"
chmod 700 "$ED_RT"
printf 'a1 secret-free\na2\na3\n' >"$ED_WORK/alpha.txt"
printf 'o1\no2\n' >"$ED_WORK/sub/one.txt"
printf '# note\n' >"$ED_WORK/docs/note.md"
printf '{"type":"server.connected","data":{}}\n' >"$ED_DIR/empty.events"
"$GO_WRAPPER" --service socket --runtime-dir "$ED_RT" --work "$ED_WORK" \
  --context-id ctx-host-161-edml --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$ED_DIR/empty.events" \
  >"$ED_DIR/svc.out" 2>"$ED_DIR/svc.err" &
ED_SVC_PID=$!
i=0
while [ ! -S "$ED_RT/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$ED_SVC_PID" 2>/dev/null; then
    echo "test: 161 edml service exited early" >&2
    cat "$ED_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$ED_RT/context.sock" ] || {
  echo "test: 161 edml service socket missing" >&2
  cat "$ED_DIR/svc.err" >&2 || true
  exit 1
}
ed_run_host() {
  ed_name=$1
  ed_script=$2
  shift 2
  ed_steps="$ED_DIR/steps-$ed_name"
  mkdir -p "$ed_steps"
  set +e
  HOME="$ED_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$ED_RT/context.sock" --token-file "$ED_RT/token" \
    --role edit --work "$ED_WORK" --exit-after-ready --script "$ed_script" \
    --ppm-step-dir "$ed_steps" --ppm "$ED_DIR/$ed_name.ppm" \
    --width 800 --height 400 "$@" >"$ED_DIR/$ed_name.out" 2>"$ED_DIR/$ed_name.err"
  ed_rc=$?
  set -e
  [ "$ed_rc" -eq 0 ] || {
    echo "test: 161 edml host $ed_name exited $ed_rc" >&2
    cat "$ED_DIR/$ed_name.out" "$ED_DIR/$ed_name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$ED_DIR/$ed_name.err" || {
    echo "test: 161 edml host $ed_name missing ready" >&2
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$ED_DIR/$ed_name.out"; then
    echo "test: 161 edml host $ed_name rejected action" >&2
    grep 'script_step .*response_ok=0' "$ED_DIR/$ed_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$ED_DIR/$ed_name.out"; then
    echo "test: 161 edml host $ed_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$ED_DIR/$ed_name.out" >&2 || true
    exit 1
  fi
}
cat >"$ED_DIR/geom.txt" <<'SCRIPT'
open-file alpha.txt 1 1 split vertical
open-file sub/one.txt 1 1 split horizontal
cursor-probe 0 0
SCRIPT
ed_run_host geom "$ED_DIR/geom.txt"
ED_DIR="$ED_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.ED_DIR
const out = fs.readFileSync(path.join(dir, 'geom.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 161 edml geom ' + m); process.exit(1) }
function fstr(l, k) {
  const m = l.match(new RegExp(' ' + k + '="([^"]*)"'))
  return m ? m[1] : ''
}
function fval(l, k) {
  const m = l.match(new RegExp(' ' + k + '=([^ ]+)'))
  return m ? m[1] : ''
}
function fnum(l, k) {
  const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)'))
  return m ? Number(m[1]) : NaN
}
const vp = out.find(l => l.startsWith('info viewport ')) || ''
const scale = Number(fnum(vp, 'scale')) || 1
const top = fnum(vp, 'content_top')
const last = new Map()
for (const l of out) {
  if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
  const pane = fval(l, 'pane')
  if (pane) last.set(pane, l)
}
if (last.size !== 3) fail('expected 3 panes, got ' + last.size)
const panes = []
for (const [pane, line] of last) {
  panes.push({ pane, line, surface: fval(line, 'surface'),
    view: fstr(line, 'view'), label: fstr(line, 'label'),
    dir: fstr(line, 'dir') })
}
const dirPane = panes.find(p => p.surface === 'dir')
const alpha = panes.find(p => p.label === 'alpha.txt')
const one = panes.find(p => p.label === 'one.txt')
if (!dirPane || !alpha || !one)
  fail('pane metadata missing: ' + JSON.stringify(panes.map(p => [p.surface, p.label, p.dir])))
for (const p of panes) {
  const l = p.line
  if (/^Text[ :]|^Dir[ :]|^Code[ :]|^Rich[ :]|^JavaScript[ :]|^Go[ :]|^CSS[ :]/.test(p.label))
    fail('visible label still has mode-name text: ' + p.label)
  if (fnum(l, 'close_present') !== 1 || !(fnum(l, 'close_w') > 0) ||
      !(fnum(l, 'close_h') > 0))
    fail('close slot missing on ' + p.surface)
  const px = fnum(l, 'pane_x'), pw = fnum(l, 'pane_w')
  const cx = fnum(l, 'close_x'), cw = fnum(l, 'close_w')
  if (cx < px || cx + cw > px + pw + 0.01)
    fail('close slot overflows pane ' + p.surface + ': ' + l)
}
if (fnum(dirPane.line, 'modeline_rows') !== 0)
  fail('Dir pane must have modeline_rows=0')
if (fnum(dirPane.line, 'row_y') !== fnum(dirPane.line, 'pane_y'))
  fail('Dir header row must be at pane top: ' + dirPane.line)
if (fnum(dirPane.line, 'body_rows') !==
    fnum(dirPane.line, 'content_rows') - 1)
  fail('Dir body rows must be content_rows minus header: ' + dirPane.line)
if (dirPane.label !== '' || dirPane.dir !== '' || fnum(dirPane.line, 'clear_icon') !== 0)
  fail('Dir top line should have no label/dir/clear icon without marks: ' + dirPane.line)
for (const p of [alpha, one]) {
  const l = p.line
  if (fnum(l, 'modeline_rows') !== 1 || fnum(l, 'content_rows') !== fnum(l, 'body_rows'))
    fail('editable modeline/content rows wrong: ' + l)
  if (!(fnum(l, 'dir_w') > 0) || !p.dir.startsWith('~/proj'))
    fail('editable modeline dir missing/home-shortened: ' + JSON.stringify(p))
  const dx = fnum(l, 'dir_x'), dw = fnum(l, 'dir_w')
  const cx = fnum(l, 'close_x')
  if (dx < fnum(l, 'pane_x') || dx + dw > cx + 0.01)
    fail('dir text overlaps left/close region: ' + l)
  const gap = cx - (dx + dw)
  if (gap < 1.5 * scale || gap > 2.5 * scale)
    fail('dir text not right-aligned before close slot gap=' + gap + ': ' + l)
}
if (alpha.dir !== '~/proj' || one.dir !== '~/proj/sub')
  fail('per-pane editable dirs wrong: alpha=' + alpha.dir + ' one=' + one.dir)
if (fnum(alpha.line, 'close_visible') !== 0 || fnum(dirPane.line, 'close_visible') !== 0)
  fail('non-focused non-hovered panes should hide close x')
if (fnum(one.line, 'focused') !== 1 || fnum(one.line, 'close_visible') !== 1)
  fail('focused pane must show close x: ' + one.line)
// PPM evidence: dir text pixels in both editable panes, close x pixels on
// focused pane only, hidden close slot has no icon pixels.
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') fail('bad ppm')
  const w = Number(tok()), h = Number(tok()); tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
function countNonBg(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = Math.max(0, Math.floor(y0)); y < Math.min(im.h, Math.ceil(y1)); y++)
    for (let x = Math.max(0, Math.floor(x0)); x < Math.min(im.w, Math.ceil(x1)); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] !== bg[0] || im.data[i + 1] !== bg[1] || im.data[i + 2] !== bg[2]) n++
    }
  return n
}
function countRGB(im, x0, y0, x1, y1, color) {
  let n = 0
  for (let y = Math.max(0, Math.floor(y0)); y < Math.min(im.h, Math.ceil(y1)); y++)
    for (let x = Math.max(0, Math.floor(x0)); x < Math.min(im.w, Math.ceil(x1)); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === color[0] && im.data[i + 1] === color[1] &&
          im.data[i + 2] === color[2]) n++
    }
  return n
}
const stepFiles = fs.readdirSync(path.join(dir, 'steps-geom')).filter(f => /^step-\d+\.ppm$/.test(f)).sort()
if (!stepFiles.length) fail('geom step PPMs missing')
const im = readPPM(path.join(dir, 'steps-geom', stepFiles[stepFiles.length - 1]))
const bg = [0x15, 0x41, 0x4b]
for (const p of [alpha, one]) {
  const l = p.line
  const n = countNonBg(im, fnum(l, 'dir_x'), fnum(l, 'dir_y') + 2,
                       fnum(l, 'dir_x') + fnum(l, 'dir_w'),
                       fnum(l, 'dir_y') + fnum(l, 'dir_h') - 2, bg)
  if (n <= 0) fail('dir region has no visible text pixels for ' + p.label)
}
{
  const l = one.line
  const n = countNonBg(im, fnum(l, 'close_x'), fnum(l, 'close_y') + 2,
                       fnum(l, 'close_x') + fnum(l, 'close_w'),
                       fnum(l, 'close_y') + fnum(l, 'close_h') - 2, bg)
  if (n <= 0) fail('focused close x icon has no pixels')
  // Todo 172: focused modeline close x is regular text_emph, never red
  // SYN_ERROR; no pane top row draws error-red close pixels.
  const emph = [0xfd, 0xf6, 0xe3], err = [0xdc, 0x32, 0x2f]
  const c = countRGB(im, fnum(l, 'close_x'), fnum(l, 'close_y') + 2,
                      fnum(l, 'close_x') + fnum(l, 'close_w'),
                      fnum(l, 'close_y') + fnum(l, 'close_h') - 2, emph)
  if (c <= 0) fail('focused close x is not regular text_emph colour: ' + l)
  if (countRGB(im, fnum(l, 'close_x'), fnum(l, 'close_y') + 2,
               fnum(l, 'close_x') + fnum(l, 'close_w'),
               fnum(l, 'close_y') + fnum(l, 'close_h') - 2, err) !== 0)
    fail('focused close x drew red SYN_ERROR pixels: ' + l)
  for (const p of [alpha, one, dirPane]) {
    const pl = p.line
    if (countRGB(im, fnum(pl, 'pane_x'), fnum(pl, 'row_y'),
                 fnum(pl, 'pane_x') + fnum(pl, 'pane_w'),
                 fnum(pl, 'row_y') + fnum(pl, 'row_h'), err) !== 0)
      fail('pane top row drew red SYN_ERROR pixels for ' + p.label + ': ' + pl)
  }
  const al = alpha.line
  const h = countNonBg(im, fnum(al, 'close_x'), fnum(al, 'close_y') + 2,
                       fnum(al, 'close_x') + fnum(al, 'close_w'),
                       fnum(al, 'close_y') + fnum(al, 'close_h') - 2, bg)
  if (h !== 0) fail('non-focused hidden close slot unexpectedly drew pixels: ' + h)
}
function clickAt(l) {
  const x = (fnum(l, 'close_x') + fnum(l, 'close_w') / 2) / scale
  const y = (fnum(l, 'close_y') + fnum(l, 'close_h') / 2) / scale
  return 'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3)
}
const meta = {
  scale, top,
  dir: { pane: dirPane.pane, view: dirPane.view, click: clickAt(dirPane.line) },
  alpha: { pane: alpha.pane, view: alpha.view, click: clickAt(alpha.line),
           pane_x: fnum(alpha.line, 'pane_x'), pane_y: fnum(alpha.line, 'pane_y'),
           pane_w: fnum(alpha.line, 'pane_w'), row_y: fnum(alpha.line, 'row_y'),
           row_h: fnum(alpha.line, 'row_h'),
           dir_x: fnum(alpha.line, 'dir_x'), dir_y: fnum(alpha.line, 'dir_y'),
           dir_w: fnum(alpha.line, 'dir_w'), dir_h: fnum(alpha.line, 'dir_h') },
  one: { pane: one.pane, view: one.view, click: clickAt(one.line),
         dir: one.dir, label: one.label },
}
fs.writeFileSync(path.join(dir, 'meta.json'), JSON.stringify(meta, null, 2))
fs.writeFileSync(path.join(dir, 'act.txt'), [
  'focus alpha.txt',
  'cursor-probe 0 0',
  'save-as moved/alpha-moved.txt',
  'cursor-probe 0 0',
  'key x',
  'cursor-probe ' + meta.alpha.click.replace('click-at ', ''),
  meta.alpha.click,
  'key n',
  'cursor-probe ' + meta.dir.click.replace('click-at ', ''),
  meta.dir.click,
  'cursor-probe 0 0',
].join('\n') + '\n')
console.log('  editable modeline dir right-align/home-short/per-pane cwd + close visibility PASS')
NODE
# Scale=2 + modern-light editable dir/close/Dir-topline geometry & PPM parity
printf 'cursor-probe 0 0\n' >"$ED_DIR/static.txt"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-m161ed2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$ED_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-m161ed2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$ED_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
ED_W2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-m161ed2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-m161ed2" ] || {
  echo "test: 161 edml scale2 weston socket missing" >&2
  cat "$ED_DIR/weston-s2.log" >&2 || true
  kill -TERM -"$ED_W2_PID" 2>/dev/null || true
  kill -KILL -"$ED_W2_PID" 2>/dev/null || true
  exit 1
}
set +e
HOME="$ED_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test-m161ed2 \
  timeout 25 "$BIN" --socket "$ED_RT/context.sock" --token-file "$ED_RT/token" \
  --role edit --work "$ED_WORK" --exit-after-ready --script "$ED_DIR/static.txt" \
  --ppm "$ED_DIR/scale2.ppm" --width 400 --height 200 --theme modern-light \
  >"$ED_DIR/scale2.out" 2>"$ED_DIR/scale2.err"
ED_S2_RC=$?
set -e
kill -TERM -"$ED_W2_PID" 2>/dev/null || true
i=0
while kill -0 "$ED_W2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do sleep 0.02; i=$((i + 1)); done
kill -KILL -"$ED_W2_PID" 2>/dev/null || true
wait "$ED_W2_PID" 2>/dev/null || true
[ "$ED_S2_RC" -eq 0 ] || {
  echo "test: 161 edml scale2 host exited $ED_S2_RC" >&2
  cat "$ED_DIR/scale2.out" "$ED_DIR/scale2.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$ED_DIR/scale2.err" || {
  echo "test: 161 edml scale2 missing ready" >&2
  exit 1
}
grep -q '^info surface=.*scale=2' "$ED_DIR/scale2.out" || {
  echo "test: 161 edml scale2 surface scale evidence missing" >&2
  exit 1
}
grep -q '^info host_theme theme=modern-light' "$ED_DIR/scale2.out" || {
  echo "test: 161 edml scale2 modern-light theme log missing" >&2
  exit 1
}
ED_DIR="$ED_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.ED_DIR
const out = fs.readFileSync(path.join(dir, 'scale2.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 161 edml scale2 ' + m); process.exit(1) }
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
const vp = out.find(l => l.startsWith('info viewport ')) || ''
const lineH = Number((vp.match(/ line_h=(\d+)/) || [])[1])
if (!(lineH > 0)) fail('scale2 viewport line_h missing')
const last = new Map()
for (const l of out) {
  if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
  const pane = (l.match(/ pane=([^ ]+)/) || [])[1]
  if (pane) last.set(pane, l)
}
if (last.size !== 3) fail('expected 3 scale2 panes, got ' + last.size)
let dirP = null, editable = 0
for (const l of last.values()) {
  const px = fnum(l, 'pane_x'), py = fnum(l, 'pane_y')
  const pw = fnum(l, 'pane_w'), ph = fnum(l, 'pane_h')
  const cx = fnum(l, 'close_x'), cy = fnum(l, 'close_y')
  const cw = fnum(l, 'close_w'), ch = fnum(l, 'close_h')
  if (fnum(l, 'close_present') !== 1 || !(cw > 0) || !(ch > 0))
    fail('scale2 close slot missing: ' + l)
  if (cx < px || cx + cw > px + pw + 0.01 || cy < py || cy + ch > py + ph + 0.01)
    fail('scale2 close slot overflow: ' + l)
  if (/ surface=dir /.test(l)) {
    dirP = l
    if (fnum(l, 'modeline_rows') !== 0 || fnum(l, 'row_y') !== py ||
        fnum(l, 'row_h') !== lineH + 4)
      fail('scale2 Dir top-line geometry wrong: ' + l)
    if (fstr(l, 'label') !== '') fail('scale2 Dir label not empty')
  }
  if (/ surface=editable /.test(l)) {
    editable++
    const label = fstr(l, 'label')
    if (/^(Text|Dir|Code|Rich)[ :]/.test(label))
      fail('scale2 editable label has mode-name prefix: ' + l)
    if (label !== 'alpha.txt' && label !== 'one.txt')
      fail('scale2 editable label must be basename only: ' + l)
    if (!(fnum(l, 'dir_w') > 0) || !fstr(l, 'dir').startsWith('~/proj'))
      fail('scale2 editable dir missing: ' + l)
    const dx = fnum(l, 'dir_x'), dw = fnum(l, 'dir_w')
    if (dx < px || dx + dw > cx + 0.01)
      fail('scale2 dir overlaps/overflows close slot: ' + l)
  }
}
if (!dirP || editable !== 2) fail('scale2 pane surfaces wrong')
console.log('  scale2/modern-light editable dir/close/Dir top-line geometry PASS')
NODE
check_ppm_ink "$ED_DIR/scale2.ppm" 800 400 100

ed_run_host act "$ED_DIR/act.txt"
ED_DIR="$ED_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.ED_DIR
const meta = JSON.parse(fs.readFileSync(path.join(dir, 'meta.json'), 'utf8'))
const lines = fs.readFileSync(path.join(dir, 'act.out'), 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { modelines: [], pointers: [], cursors: [], reqs: [], windows: [],
           prompts: [], results: [], closes: [], lines: [], layouts: [] }
}
function fail(m) { console.error('test: 161 edml act ' + m); process.exit(1) }
for (const l of lines) {
  if (l.startsWith('info host_modeline ')) pending.modelines.push(l)
  else if (l.startsWith('info host_modeline_pointer ')) pending.pointers.push(l)
  else if (l.startsWith('info host_cursor ')) pending.cursors.push(l)
  else if (l.startsWith('info window_request ')) pending.reqs.push(l)
  else if (l.startsWith('info window_event ')) pending.windows.push(l)
  else if (l.startsWith('info host_prompt ')) pending.prompts.push(l)
  else if (l.startsWith('info host_prompt_result ')) pending.results.push(l)
  else if (l.startsWith('info host_close_buffer ')) pending.closes.push(l)
  else if (l.startsWith('info service_layout ')) pending.layouts.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line: l, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re)
}
function fstr(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
function fnum(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function mlFor(n, pane) {
  const l = step(n).modelines.find(x => x.includes(' pane=' + pane + ' ') &&
                                        / source=modeline$/.test(x))
  if (!l) fail('step ' + n + ' missing modeline for ' + pane)
  return l
}
// Step 2/4: save-as updates only the owning editable pane dir/label; PPM diff
// stays in owning modeline row + global top status.
const a2 = mlFor(2, meta.alpha.pane), o2 = mlFor(2, meta.one.pane)
const a4 = mlFor(4, meta.alpha.pane), o4 = mlFor(4, meta.one.pane)
if (fstr(a2, 'dir') !== '~/proj') fail('baseline alpha dir wrong: ' + a2)
if (fstr(a4, 'dir') !== '~/proj/moved') fail('alpha dir did not update on save-as: ' + a4)
if (fstr(a4, 'label') !== 'alpha-moved.txt' ||
    /^Text[ :]/.test(fstr(a4, 'label')))
  fail('alpha label did not update to basename without mode-name text: ' + a4)
if (fstr(o2, 'dir') !== fstr(o4, 'dir') || fstr(o2, 'dir') !== '~/proj/sub')
  fail('other pane dir changed during alpha save-as: ' + o2 + ' | ' + o4)
if (fstr(o2, 'label') !== fstr(o4, 'label'))
  fail('other pane label changed during alpha save-as')
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
  tok(); const w = Number(tok()), h = Number(tok()); tok()
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, data: b.subarray(p) }
}
const p2 = readPPM(path.join(dir, 'steps-act', 'step-02.ppm'))
const p4 = readPPM(path.join(dir, 'steps-act', 'step-04.ppm'))
let diffMl = 0
for (let y = 0; y < p2.h; y++)
  for (let x = 0; x < p2.w; x++) {
    const i = (y * p2.w + x) * 3
    if (p2.data[i] === p4.data[i] && p2.data[i+1] === p4.data[i+1] &&
        p2.data[i+2] === p4.data[i+2]) continue
    if (y < meta.top) continue
    const sx = x * meta.scale, sy = y * meta.scale
    const inAlphaMl = sx >= meta.alpha.pane_x &&
        sx < meta.alpha.pane_x + meta.alpha.pane_w &&
        sy >= meta.alpha.row_y && sy < meta.alpha.row_y + meta.alpha.row_h
    if (!inAlphaMl) fail('save-as changed pixels outside owning modeline row at ' + x + ',' + y)
    if (sx >= meta.alpha.dir_x && sx < meta.alpha.dir_x + meta.alpha.dir_w)
      diffMl++
  }
if (!diffMl) fail('save-as did not visibly redraw owning dir region')
// Step 6: cursor over close x shows pointer; step 7 opens normal close-buffer
// prompt (no focus fallback, no close/save request while awaiting choice).
one(step(6).cursors, /^info host_cursor kind=pointer .*/, 'close x pointer cursor')
none(step(6).pointers, /host_modeline_pointer/, 'cursor over close x no modeline focus')
one(step(7).closes, new RegExp('^info host_close_buffer phase=prompt source=pointer action=prompt .*view=' + meta.alpha.view + ' '), 'prompt phase source pointer target alpha view')
one(step(7).prompts, new RegExp('^info host_prompt active=1 kind=close-buffer target=.*alpha-moved\\.txt .*event=open'), 'dirty close-buffer prompt open')
none(step(7).pointers, /host_modeline_pointer/, 'close x no modeline focus/noop fallback')
none(step(7).reqs, /op=(close-buffer|save) /, 'dirty prompt open sends no close/save')
one(step(7).results, /host_prompt_result kind=close-buffer action=prompt choice=none ok=1 result=awaiting_choice/, 'dirty prompt awaiting choice')
// Step 8: key n discards+closes the owning alpha view via close-buffer.
one(step(8).results, /host_prompt_result kind=close-buffer action=submit choice=no ok=1 result=discard/, 'dirty n discard result')
one(step(8).reqs, new RegExp('^info window_request .* op=close-buffer .*"view":"' + meta.alpha.view + '"'), 'dirty n close-buffer alpha view')
one(step(8).closes, new RegExp('^info host_close_buffer phase=close .*action=submit choice=no .*view=' + meta.alpha.view + ' .*response_ok=1'), 'dirty n close log')
// Step 9: hover over non-focused Dir top-line close slot shows it and pointer cursor.
one(step(9).cursors, /^info host_cursor kind=pointer .*/, 'Dir close hover pointer cursor')
one(step(9).modelines.filter(l => l.includes(' surface=dir ') && / source=modeline$/.test(l)),
    / close_visible=1 /, 'hovered Dir top-line close visible')
// Step 10: close x targets Dir header close slot -> normal close-buffer on Dir view.
none(step(10).pointers, /host_modeline_pointer/, 'Dir close no modeline focus/noop fallback')
one(step(10).reqs, new RegExp('^info window_request .* op=close-buffer .*"view":"' + meta.dir.view + '"'), 'Dir close-buffer request')
one(step(10).closes, new RegExp('^info host_close_buffer phase=close source=pointer action=close choice=none view=' + meta.dir.view + ' .*response_ok=1'), 'Dir close log')
// Step 11 final: Dir view gone, no false close requests elsewhere.
none(lines, /^info window_request .* op=close-tab /, 'close x never substitutes close tab')
const closeReqs = lines.filter(l => /^info window_request .* op=close-buffer /.test(l))
if (closeReqs.length !== 2 ||
    !closeReqs.some(l => l.includes('"view":"' + meta.alpha.view + '"')) ||
    !closeReqs.some(l => l.includes('"view":"' + meta.dir.view + '"')))
  fail('unexpected close-buffer requests: ' + JSON.stringify(closeReqs))
for (const l of step(11).modelines) {
  if (!/ source=modeline$/.test(l)) continue
  if (/ surface=dir /.test(l)) fail('Dir modeline row still present after close')
  if (fstr(l, 'view') === meta.alpha.view) fail('alpha view still present after close')
}
console.log('  save-as single-pane dir redraw + dirty close-x prompt/discard + Dir hover/close PASS')
NODE
kill -TERM "$ED_SVC_PID" 2>/dev/null || true
wait "$ED_SVC_PID" 2>/dev/null || true
ED_SVC_PID=""

# ---- 5c. Close x across Markdown/Rich, VC and host special built-in -------
CB_DIR="$M161_DIR/closebuf"
CB_WORK="$CB_DIR/work"
CB_RT="$CB_DIR/runtime"
mkdir -p "$CB_RT" "$CB_WORK/docs"
chmod 700 "$CB_RT"
printf 'alpha\n' >"$CB_WORK/a.txt"
printf '# note\n\ntext\n' >"$CB_WORK/docs/note.md"
git -C "$CB_WORK" init -q -b main
git -C "$CB_WORK" config user.name "Close Buf Test"
git -C "$CB_WORK" config user.email "close-buf@example.test"
git -C "$CB_WORK" add a.txt docs/note.md
git -C "$CB_WORK" commit -q -m "initial"
printf '{"type":"server.connected","data":{}}\n' >"$CB_DIR/empty.events"
"$GO_WRAPPER" --service socket --runtime-dir "$CB_RT" --work "$CB_WORK" \
  --context-id ctx-host-161-closebuf --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CB_DIR/empty.events" \
  >"$CB_DIR/svc.out" 2>"$CB_DIR/svc.err" &
CB_SVC_PID=$!
i=0
while [ ! -S "$CB_RT/context.sock" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$CB_SVC_PID" 2>/dev/null; then
    echo "test: 161 closebuf service exited early" >&2
    cat "$CB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CB_RT/context.sock" ] || {
  echo "test: 161 closebuf service socket missing" >&2
  cat "$CB_DIR/svc.err" >&2 || true
  exit 1
}
cb_run_host() {
  cb_name=$1
  cb_script=$2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$CB_RT/context.sock" --token-file "$CB_RT/token" --role edit \
    --work "$CB_WORK" --exit-after-ready --script "$cb_script" \
    --ppm "$CB_DIR/$cb_name.ppm" --width 800 --height 400 \
    >"$CB_DIR/$cb_name.out" 2>"$CB_DIR/$cb_name.err"
  cb_rc=$?
  set -e
  [ "$cb_rc" -eq 0 ] || {
    echo "test: 161 closebuf host $cb_name exited $cb_rc" >&2
    cat "$CB_DIR/$cb_name.out" "$CB_DIR/$cb_name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$CB_DIR/$cb_name.err" || {
    echo "test: 161 closebuf host $cb_name missing ready" >&2
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$CB_DIR/$cb_name.out"; then
    echo "test: 161 closebuf host $cb_name rejected action" >&2
    grep 'script_step .*response_ok=0' "$CB_DIR/$cb_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$CB_DIR/$cb_name.out"; then
    echo "test: 161 closebuf host $cb_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$CB_DIR/$cb_name.out" >&2 || true
    exit 1
  fi
}
cb_probe_close() {
  cb_target=$1
  cb_surface=$2
  cb_open_cmd=$3
  cat >"$CB_DIR/${cb_target}-probe.txt" <<EOF
$cb_open_cmd
EOF
  if [ "$cb_surface" = vc ]; then
    printf 'vc wait 5000\n' >>"$CB_DIR/${cb_target}-probe.txt"
  fi
  printf 'cursor-probe 0 0\n' >>"$CB_DIR/${cb_target}-probe.txt"
  cb_run_host "${cb_target}-probe" "$CB_DIR/${cb_target}-probe.txt"
  CB_DIR="$CB_DIR" CB_TARGET="$cb_target" CB_SURFACE="$cb_surface" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CB_DIR
const target = process.env.CB_TARGET
const surface = process.env.CB_SURFACE
const lines = fs.readFileSync(path.join(dir, target + '-probe.out'), 'utf8').split('\n')
function fail(m) { console.error('test: 161 closebuf probe ' + m); process.exit(1) }
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const scale = Number((vp.match(/scale=(\d+)/) || [])[1]) || 1
let best = null
for (const l of lines) {
  if (!l.startsWith('info host_modeline ') || !/ source=modeline$/.test(l)) continue
  if (!new RegExp(' surface=' + surface + ' ').test(l)) continue
  best = l
}
if (!best) fail('missing modeline surface=' + surface)
const fnum = (l, k) => Number((l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')) || [])[1])
const fstr = (l, k) => (l.match(new RegExp(' ' + k + '="([^"]*)"')) || [])[1] || ''
const view = fstr(best, 'view')
const cx = fnum(best, 'close_x'), cy = fnum(best, 'close_y')
const cw = fnum(best, 'close_w'), ch = fnum(best, 'close_h')
if (fnum(best, 'close_present') !== 1 || !(cw > 0) || !view)
  fail('close geometry missing for ' + surface + ': ' + best)
const x = (cx + cw / 2) / scale, y = (cy + ch / 2) / scale
const meta = { surface, view, label: fstr(best, 'label'),
               click: 'click-at ' + x.toFixed(3) + ' ' + y.toFixed(3) }
fs.writeFileSync(path.join(dir, target + '-meta.json'), JSON.stringify(meta, null, 2))
fs.writeFileSync(path.join(dir, target + '-close.txt'),
                 meta.click + '\ncursor-probe 0 0\n')
NODE
  cb_run_host "$cb_target-close" "$CB_DIR/${cb_target}-close.txt"
}
cb_probe_close markdown markdown "open-markdown docs/note.md"
cb_probe_close about about "command run about"
cb_probe_close vc vc "vc open info"
CB_DIR="$CB_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CB_DIR
const targets = ['markdown', 'about', 'vc']
const lines = []
const metas = {}
for (const t of targets) {
  metas[t] = JSON.parse(fs.readFileSync(path.join(dir, t + '-meta.json'), 'utf8'))
  lines.push(...fs.readFileSync(path.join(dir, t + '-probe.out'), 'utf8').split('\n'))
  lines.push(...fs.readFileSync(path.join(dir, t + '-close.out'), 'utf8').split('\n'))
}
function fail(m) { console.error('test: 161 closebuf ' + m); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
function none(list, re, desc) {
  if (list.some(l => re.test(l))) fail(desc + ' unexpected ' + re)
}
if (metas.markdown.label !== 'note.md')
  fail('Markdown visible label must strip Rich: mode prefix: ' + metas.markdown.label)
if (/^Rich[ :]|^View[ :]/.test(metas.about.label))
  fail('About label has mode-name prefix: ' + metas.about.label)
for (const t of targets) {
  const closeLines = fs.readFileSync(path.join(dir, t + '-close.out'), 'utf8').split('\n')
  const view = metas[t].view
  one(closeLines, new RegExp('^info window_request .* op=close-buffer .*"view":"' + view + '"'),
      t + ' close-buffer request')
  none(closeLines, /^info host_modeline_pointer /, t + ' close no focus fallback')
  none(closeLines, /op=close-tab /, t + ' close never uses close-tab')
  if (t === 'markdown') {
    one(closeLines, new RegExp('^info host_close_buffer phase=close source=pointer action=close choice=none view=' + view + ' .*response_ok=1 .*no_mutation=0'),
        'markdown close log')
  } else {
    one(closeLines, new RegExp('^info host_close_buffer phase=close source=pointer action=close choice=none view=special path="' + t + '" ok=1 response_ok=1 code=closed_special .*no_mutation=0'),
        t + ' special close log')
  }
  const lastMl = closeLines.filter(l => l.startsWith('info host_modeline ') && / source=modeline$/.test(l)).pop() || ''
  if (!/ surface=dir /.test(lastMl))
    fail(t + ' close did not fall back to Dir view: ' + lastMl)
}
// About/VC built-in close requests use the built-in view IDs parsed from logs.
one(lines, new RegExp('^info host_close_buffer .* view=special path="about" '), 'About closed_special')
one(lines, new RegExp('^info host_close_buffer .* view=special path="vc" '), 'VC closed_special')
console.log('  close x Markdown/Rich + About built-in + VC built-in normal close PASS')
NODE
kill -TERM "$CB_SVC_PID" 2>/dev/null || true
wait "$CB_SVC_PID" 2>/dev/null || true
CB_SVC_PID=""

# ---- 6. Partial vs full redraw parity with modeline dirtiness --------------
start_p161_parity() {
  p_name=$1
  p_rt="$M161_DIR/parity-$p_name/runtime"
  p_work="$M161_DIR/parity-work"
  mkdir -p "$p_rt" "$p_work/fixed"
  chmod 700 "$p_rt"
  printf 'a1\na2\na3\na4\na5\na6\na7\na8\n' >"$p_work/parity-a.txt"
  printf 'b1\nb2\nb3\nb4\nb5\nb6\n' >"$p_work/parity-b.txt"
  printf 'fixed\n' >"$p_work/fixed/p.txt"
  touch -t 202501010000 "$p_work/fixed/p.txt"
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
key C-x u
command run pane next
open-dir .
dir select 0
key m
command run dir clear marks
SCRIPT
PARITY_SCRIPT='open-file parity-a.txt 1 1\nopen-file parity-b.txt 1 1 split vertical\nkey x\nscroll 3\nkey C-x C-s\nkey C-x u\ncommand run pane next\nopen-dir fixed\ndir select 0\nkey m\ncommand run dir clear marks\n'
mkdir -p "$M161_DIR/parity-partial" "$M161_DIR/parity-full"
start_p161_parity partial
printf "$PARITY_SCRIPT" >"$M161_DIR/parity-partial/script.txt"
run_p161_parity_host partial
stop_p161_parity
start_p161_parity full
printf "$PARITY_SCRIPT" >"$M161_DIR/parity-full/script.txt"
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
TOKEN_LEAKS=$(find "$M161_DIR" -type f ! -path '*/runtime/*' -print0 2>/dev/null |
  xargs -0 grep -l -aF "$M161_TOKEN_VALUE" 2>/dev/null || true)
if [ -n "$TOKEN_LEAKS" ]; then
  echo "test: 161 capability token leaked: $TOKEN_LEAKS" >&2
  exit 1
fi
SECRET_LEAKS=$(find "$M161_DIR" -type f \( -name '*.out' -o -name '*.err' \) \
    ! -path '*/runtime/*' -print0 2>/dev/null |
  xargs -0 grep -l -aF "$M161_SECRET" 2>/dev/null || true)
if [ -n "$SECRET_LEAKS" ]; then
  echo "test: 161 disk marker leaked into logs: $SECRET_LEAKS" >&2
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
echo "test: PASS per-pane modelines + editable dir/close x/Dir top-line/clear icon (todo 127/129)"
