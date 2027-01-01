#!/bin/sh
# weight: 5200
set -eu

# 202. Todo 173 native Test Buf (Bred Test Buffer equivalent):
# core/no-service host-local + service builtin `test-buf` titled `Test Buf`,
# all rich sections, interactions/geometry (hover circle, resize view-state
# box/clone, shared click/move toggle across split panes, clickable spans,
# design/yell/split/Dir nav, palette swatch columns, picker, alphabet, end),
# all 16 palettes/scale2/narrow/tiny/split/focus/theme switch/scroll/
# partial+full redraw/PPM/log redaction, no external assets/eval.

# shellcheck disable=SC1091
. "$(dirname "$0")/lib.sh"

TB_DIR="$TMP/test-buf"
TB_HOME="$TB_DIR/home"
SECRET="TB201_SECRET_5f3c"
WORK="$TB_DIR/work"
TB_FIX="$TB_DIR/empty.jsonl"
mkdir -p "$TB_HOME" "$WORK"
printf 'alpha line\n' >"$WORK/a.txt"
printf '{"type":"server.connected","data":{}}\n' >"$TB_FIX"

fail() {
  echo "test: 202 test-buf $*" >&2
  exit 1
}
must() {
  tb_file=$1
  tb_pat=$2
  tb_desc=$3
  grep -q -E -- "$tb_pat" "$tb_file" || {
    echo "test: 202 test-buf $tb_desc missing /$tb_pat/ in $tb_file" >&2
    grep -E '^info (test_buf|host_command|script_step|redraw|viewport|window_request|host_yell|execute_overlay)' "$tb_file" >&2 | tail -80 || true
    fail "$tb_desc"
  }
}
must_not() {
  tb_file=$1
  tb_pat=$2
  tb_desc=$3
  if grep -q -E -- "$tb_pat" "$tb_file"; then
    echo "test: 202 test-buf $tb_desc unexpected /$tb_pat/" >&2
    grep -E -- "$tb_pat" "$tb_file" >&2 | tail -40 || true
    fail "$tb_desc"
  fi
}

cat >"$TB_DIR/helper.mjs" <<'NODE'
import Fs from 'fs'
import Path from 'path'

function fail(msg) { console.error('test: 201 ' + msg); process.exit(1) }
function read(path) { return Fs.readFileSync(path, 'utf8') }
function kv(line) {
  const out = {}
  const re = /([A-Za-z0-9_]+)=("(?:[^"\\]|\\.)*"|[^\s]+)/g
  let m
  while ((m = re.exec(line))) {
    let v = m[2]
    if (v.startsWith('"')) {
      try { v = JSON.parse(v) } catch { v = v.slice(1, -1) }
    }
    out[m[1]] = v
  }
  return out
}
function numMap(o, keys) {
  const r = {}
  for (const k of keys) if (o[k] !== undefined) r[k] = Number(o[k])
  return r
}

function parseGeoms(text) {
  const byPane = {}
  const list = []
  const tokens = {}
  let cur = null
  for (const line of text.split('\n')) {
    if (line.startsWith('info test_buf_geometry ')) {
      const k = kv(line)
      cur = {
        pane: k.pane, x0: +k.x0, y0: +k.y0, x1: +k.x1,
        pane_x1: +k.pane_x1,
        content_y0: +k.content_y0, content_bottom: +k.content_bottom,
        cols: +k.cols, rows: +k.rows, cell: +k.cell, line_h: +k.line_h,
        scroll: +k.scroll, scale: +k.scale, targets: {}, sections: null,
        has_sb: +k.has_sb,
        sb: {
          x0: +k.sb_x0, y0: +k.sb_y0, x1: +k.sb_x1, y1: +k.sb_y1,
          track_y0: +k.sb_track_y0, track_y1: +k.sb_track_y1,
          thumb_y0: +k.sb_thumb_y0, thumb_y1: +k.sb_thumb_y1,
          total: +k.sb_total, visible: +k.sb_visible,
          max: +k.sb_max, pos: +k.sb_pos
        }
      }
      byPane[cur.pane] = cur
      list.push(cur)
    } else if (line.startsWith('info test_buf_sections ') && cur) {
      const k = kv(line)
      const s = {}
      for (const [key, val] of Object.entries(k)) {
        if (/^-?\d+$/.test(val)) s[key] = Number(val)
        else s[key] = val
      }
      cur.sections = s
    } else if (line.startsWith('info test_buf_target ') && cur) {
      const k = kv(line)
      cur.targets[k.name] = {
        row0: +k.row0, row1: +k.row1, col0: +k.col0, col1: +k.col1
      }
    } else if (line.startsWith('info test_buf_token ')) {
      const k = kv(line)
      tokens[+k.index] = {
        name: k.name, rgb: k.rgb.split(',').map(Number)
      }
    }
  }
  return { byPane, list, tokens }
}

function tokenRgb(tokens, name) {
  for (const t of Object.values(tokens))
    if (t.name === name) return t.rgb
  fail('missing native palette role ' + name)
}

function parseSteps(text) {
  const steps = {}
  let pending = []
  let max = 0
  for (const line of text.split('\n')) {
    if (line.startsWith('info script_step ')) {
      const k = kv(line)
      const n = Number(k.index)
      steps[n] = { line, pending, fields: k }
      if (n > max) max = n
      pending = []
    } else {
      pending.push(line)
    }
  }
  return { steps, max }
}

function stepScrolls(parsed) {
  const out = {}
  let cur = 0
  for (let i = 1; i <= parsed.max; i++) {
    const st = parsed.steps[i]
    if (st) {
      for (const l of st.pending) {
        if (l.startsWith('info test_buf_scroll ')) {
          const k = kv(l)
          if (k.scroll !== undefined) cur = Number(k.scroll)
        }
      }
    }
    out[i] = cur
  }
  return out
}

function ppmPath(dir, i) {
  return Path.join(dir, 'step-' + String(i).padStart(2, '0') + '.ppm')
}
function readPpm(path) {
  if (!Fs.existsSync(path)) fail('missing PPM ' + path)
  const buf = Fs.readFileSync(path)
  let pos = 0
  const ws = (c) => c === 32 || c === 9 || c === 10 || c === 13
  function token() {
    while (pos < buf.length && ws(buf[pos])) pos++
    const start = pos
    while (pos < buf.length && !ws(buf[pos])) pos++
    return buf.toString('latin1', start, pos)
  }
  if (token() !== 'P6') fail('bad PPM magic ' + path)
  const w = Number(token())
  const h = Number(token())
  if (Number(token()) !== 255) fail('bad PPM maxval ' + path)
  if (buf[pos] === 13) pos++
  if (buf[pos] === 10) pos++
  else pos++
  if (pos + w * h * 3 > buf.length) fail('truncated PPM ' + path)
  return { w, h, data: buf.subarray(pos, pos + w * h * 3), raw: buf }
}
function px(P, x, y, desc) {
  x = Math.floor(x)
  y = Math.floor(y)
  if (x < 0 || y < 0 || x >= P.w || y >= P.h)
    fail((desc || 'pixel') + ' out of bounds ' + x + ',' + y + ' in ' + P.w + 'x' + P.h)
  const i = (y * P.w + x) * 3
  return [P.data[i], P.data[i + 1], P.data[i + 2]]
}
function eqRgb(a, b) { return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] }
function checkPx(P, x, y, want, desc) {
  const got = px(P, x, y, desc)
  if (!eqRgb(got, want))
    fail(desc + ' pixel mismatch got ' + got.join(',') + ' want ' + want.join(',') +
      ' at ' + Math.floor(x) + ',' + Math.floor(y))
}
function inkCount(P, bg) {
  let n = 0
  for (let i = 0; i < P.data.length; i += 3) {
    if (P.data[i] !== bg[0] || P.data[i + 1] !== bg[1] || P.data[i + 2] !== bg[2])
      n++
  }
  return n
}
function mustRe(text, re, desc) {
  if (!re.test(text)) fail(desc + ' missing /' + re + '/')
}
function mustNotRe(text, re, desc) {
  if (re.test(text)) fail(desc + ' unexpected /' + re + '/')
}

function coords(g, t, scroll, clampVis, rowShift) {
  const sh = rowShift || 0
  let r = (t.row0 + t.row1) / 2 + sh
  if (clampVis) {
    const lo = scroll + 0.2
    const hi = scroll + g.rows - 0.2
    if (r < lo) r = lo
    if (r > hi) r = hi
    if (r < t.row0 + sh + 0.2) r = t.row0 + sh + 0.2
    if (r > t.row1 + sh - 0.2) r = t.row1 + sh - 0.2
  }
  const c = (t.col0 + t.col1) / 2
  return {
    x: g.x0 + c * g.cell,
    y: g.content_y0 + (r - scroll) * g.line_h
  }
}
function xy(s) { return Number(s).toFixed(2) }
function needTarget(g, name) {
  if (!g.targets[name]) fail('target ' + name + ' missing in geometry')
  return g.targets[name]
}
function sectionsNeed(g) {
  if (!g.sections) fail('sections log missing for pane ' + g.pane)
  return g.sections
}
function checkScrollbarGeom(g, label) {
  const sb = g.sb
  if (g.has_sb !== 1) fail(label + ' missing has_sb=1')
  if (sb.x1 !== g.pane_x1) fail(label + ' scrollbar not at pane right edge ' +
    sb.x1 + ' vs ' + g.pane_x1)
  if (sb.x0 !== g.x1) fail(label + ' content right ' + g.x1 +
    ' not clear of scrollbar ' + sb.x0)
  if (sb.x0 >= sb.x1) fail(label + ' empty scrollbar width')
  if (sb.y0 !== g.content_y0) fail(label + ' scrollbar top ' + sb.y0 +
    ' != content_y0 ' + g.content_y0)
  if (sb.y1 <= sb.y0) fail(label + ' scrollbar height invalid')
  if (!(sb.total > sb.visible) || sb.visible !== g.rows)
    fail(label + ' scrollbar total/visible mismatch total=' + sb.total +
      ' visible=' + sb.visible + ' rows=' + g.rows)
  if (sb.max !== sb.total - sb.visible)
    fail(label + ' scrollbar max mismatch ' + sb.max)
  if (sb.track_y1 <= sb.track_y0 || sb.thumb_y1 <= sb.thumb_y0)
    fail(label + ' scrollbar track/thumb invalid')
  if (sb.thumb_y0 < sb.track_y0 || sb.thumb_y1 > sb.track_y1)
    fail(label + ' scrollbar thumb outside track')
}
function sbThumb(g, scroll, scale) {
  const sb = g.sb
  const trackLen = sb.track_y1 - sb.track_y0
  let len = Math.floor(trackLen * sb.visible / sb.total)
  const minThumb = 20 * scale
  if (len < minThumb) len = minThumb
  if (len > trackLen) len = trackLen
  let pos = sb.track_y0
  if (sb.max > 0 && trackLen > len)
    pos = sb.track_y0 + Math.floor(scroll * (trackLen - len) / sb.max)
  return { y0: pos, y1: pos + len }
}
function checkScrollbarPixels(P, g, tokens, scale, scroll, label) {
  const sb = g.sb
  const xmid = Math.floor((sb.x0 + sb.x1) / 2)
  const statusBg = tokenRgb(tokens, 'status_bg')
  const dim = tokenRgb(tokens, 'text_dim')
  const th = sbThumb(g, scroll, scale)
  checkPx(P, xmid, sb.y0 + 4 * scale, dim, label + ' scrollbar arrow')
  checkPx(P, xmid, Math.floor((th.y0 + th.y1) / 2), dim, label + ' scrollbar thumb')
  let ty = Math.min(sb.track_y1 - 1, th.y1 + 2 * scale)
  if (ty >= th.y1 && ty < sb.track_y1)
    checkPx(P, xmid, ty, statusBg, label + ' scrollbar track')
}
function findModelineClose(text, surface) {
  const lines = text.split('\n')
  const line = lines.find(l => l.startsWith('info host_modeline surface=' + surface + ' '))
  if (!line) fail('missing host_modeline for ' + surface)
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const scale = Number((vp.match(/ scale=(\d+)/) || [])[1]) || 1
  const k = kv(line)
  return {
    x: (Number(k.close_x) + Number(k.close_w) / 2) / scale,
    y: (Number(k.close_y) + Number(k.close_h) / 2) / scale,
    close_present: Number(k.close_present),
    close_visible: Number(k.close_visible)
  }
}

// ---- generators -----------------------------------------------------------
function genCoreInt(probe, outScript, outJson) {
  const text = read(probe)
  const { byPane } = parseGeoms(text)
  const g = Object.values(byPane)[0]
  if (!g) fail('core probe missing geometry')
  const sec = sectionsNeed(g)
  const page = g.rows - 1
  const maxScroll = Math.max(0, sec.total_rows - g.rows)
  const rowShift = 2
  const s1 = Math.min(page, maxScroll)
  const s2 = Math.min(page * 2, maxScroll + rowShift)
  const lines = []
  const steps = {}
  function add(key, cmd) {
    lines.push(cmd)
    steps[key] = lines.length
  }
  const c = (name, sc, clamp, sh) => coords(g, needTarget(g, name), sc, clamp, sh || 0)
  add('ax', 'key A-x')
  add('axtext', 'text test buf')
  add('axenter', 'key Enter')
  {
    const p = c('circle', 0)
    add('hover', 'pointer-move ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('leave', 'pointer-leave')
  for (const [key, target] of [
    ['testbuf', 'intro-test-buf'], ['buffers', 'intro-buffers'],
    ['split', 'intro-split'], ['embeddedpanel', 'embedded-panel'],
    ['embeddedcode', 'embedded-code']
  ]) {
    const p = c(target, 0, true)
    add(key, 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('space1', 'key Space')
  {
    const h = c('resize-handle', s1)
    add('rdown', 'pointer-down ' + xy(h.x) + ' ' + xy(h.y))
    const nx = h.x + 3 * g.cell
    const ny = h.y + 2 * g.line_h
    add('rmove', 'pointer-move ' + xy(nx) + ' ' + xy(ny))
    add('rup', 'pointer-up ' + xy(nx) + ' ' + xy(ny))
  }
  {
    const p = c('move', s1, false, rowShift)
    add('move1', 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('movecmd', 'command run move')
  {
    const p = c('move', s1, false, rowShift)
    add('move2', 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('space2', 'key Space')
  for (const [key, target] of [
    ['yellw', 'yell-words-light'], ['yellb', 'yell-button-dark'],
    ['splitctl', 'split-control-light'], ['diricon', 'dir-icon-dark'],
    ['dirnav', 'dir-nav-light'], ['dirroot', 'dir-nav-root-dark']
  ]) {
    const p = c(target, s2, true, rowShift)
    add(key, 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('end', 'key End')
  add('home', 'key Home')
  {
    const sb = g.sb
    const cx = (sb.x0 + sb.x1) / 2
    const btn = sb.x1 - sb.x0
    const ty = (sb.thumb_y0 + sb.thumb_y1) / 2
    add('sbdown', 'click-at ' + xy(cx) + ' ' + xy(sb.y1 - 1.5 * btn))
    add('sbkey', 'key Down')
    add('sbdragdown', 'pointer-down ' + xy(cx) + ' ' + xy(ty))
    add('sbdragmove', 'pointer-move ' + xy(cx) + ' ' + xy(ty + 30))
    add('sbdragup', 'pointer-up ' + xy(cx) + ' ' + xy(ty + 30))
    add('sbhome', 'key Home')
    add('sbwheel', 'axis vertical 3')
    add('sbhome2', 'key Home')
  }
  add('escafter', 'key Escape')
  add('cgafter', 'key C-g')
  add('qafter', 'key q')
  add('reopenq', 'command run test buf')
  add('closek', 'key C-x k')
  add('reopen', 'command run test buf')
  add('bury', 'key C-x C-b')
  add('reopen2', 'command run test buf')
  add('cgafter2', 'key C-g')
  add('escafter2', 'key Escape')
  add('closek2', 'key C-x k')
  Fs.writeFileSync(outScript, lines.join('\n') + '\n')
  Fs.writeFileSync(outJson, JSON.stringify(steps, null, 2))
}

function valCoreInt(outFile, stepsDir, stepsJson) {
  const text = read(outFile)
  const { byPane, tokens } = parseGeoms(text)
  const g = Object.values(byPane)[0]
  if (!g) fail('core int missing geometry')
  const steps = JSON.parse(read(stepsJson))
  mustRe(text, /info test_buf_open ok=1 active=1/, 'testbuf open log')
  const open0 = (text.match(/info test_buf_open ok=1 .*refreshed=0/g) || []).length
  const open1 = (text.match(/info test_buf_open ok=1 .*refreshed=1/g) || []).length
  if (open0 !== 4 || open1 !== 1)
    fail('core int open refresh counts got refreshed0=' + open0 + ' refreshed1=' + open1)
  checkScrollbarGeom(g, 'core')
  mustRe(text, /info host_scrollbar action=line-down source=pointer axis=y target=builtin pane= .*moved=1/, 'core scrollbar line-down')
  mustRe(text, /info test_buf_scroll action=scroll pane=local delta=1 lines=\d+ .*moved=1 source=pointer/, 'core scrollbar scroll sync')
  mustRe(text, /info test_buf_scroll action=scroll pane=local delta=1 lines=\d+ .*source=key/, 'core scrollbar key sync')
  mustRe(text, /info scrollbar_drag action=start axis=y target=builtin/, 'core scrollbar drag start')
  mustRe(text, /info host_scrollbar action=drag source=pointer axis=y target=builtin .*moved=1/, 'core scrollbar drag')
  mustRe(text, /info test_buf_scroll action=scroll pane=local .*moved=1 source=axis/, 'core scrollbar wheel sync')
  mustNotRe(text, /info host_key_empty seq="q" source=key context=core surface=test-buf/, 'core q no longer shrugs')
  mustRe(text, /info test_buf_sections intro=1 circle=1 embedded=2 resize=1 move=1 icons=3 design=2 swatches=3 picker=3 alpha=26 end=1 emph=2 total_rows=101 .*swatches_stacked=0/, 'core sections log')
  mustRe(text, /info test_buf_target name=circle section=2/, 'circle target log')
  mustRe(text, /info test_buf_token index=32 name="syntax.error"/, 'token 32 log')
  mustRe(text, /info test_buf_theme name="Solarized Dark" family=solarized mode=dark/, 'core theme log')
  mustNotRe(text, /--(?:theme-)?clr-/, 'core native palette names')
  mustRe(text, /info test_buf_hover active=1 target=circle pane=/, 'hover circle log')
  mustRe(text, /info test_buf_hover active=0 target=none pane=- source=leave/, 'leave hover log')
  for (const [desc, re] of [
    ['embedded-panel action', /info test_buf_action action=embedded-panel target=embedded-panel/],
    ['embedded-code action', /info test_buf_action action=embedded-code target=embedded-code/],
    ['test-buf action', /info test_buf_action action=test-buf target=intro-test-buf/],
    ['buffers action', /info test_buf_action action=buffers target=intro-buffers/],
    ['split action', /info test_buf_action action=split target=/],
    ['move action', /info test_buf_action action=move target=move/],
    ['yell action', /info test_buf_action action=yell target=yell-/],
    ['dir-icon action', /info test_buf_action action=dir-icon target=dir-icon-dark/],
    ['dir-nav action', /info test_buf_action action=dir-nav target=dir-nav-light/],
    ['dir-root action', /info test_buf_action action=dir-nav target=dir-nav-root-dark/],
    ['resize start', /info test_buf_resize action=start pane=local w=50 h=4/],
    ['resize drag', /info test_buf_resize action=drag pane=local w=5[0-9] h=[56]/],
    ['resize end', /info test_buf_resize action=end pane=local w=5[0-9] h=[56] moved=1/],
    ['move right', /info test_buf_move active=1 move=right move_count=1 panes=\d+ ok=1 source=command/],
    ['move cmd left', /info test_buf_move active=1 move=left move_count=2 .*source=command/],
    ['move right2', /info test_buf_move active=1 move=right move_count=3 .*source=command/],
    ['yell1', /info host_yell/],
    ['close c-x k', /info test_buf_close action=close .*source=key/],
    ['bury c-x c-b', /info test_buf_close action=bury .*source=key/],
    ['scroll moved', /info test_buf_scroll action=scroll pane=local delta=\d+ lines=101 .*moved=1 source=key/],
    ['scroll end', /info test_buf_scroll action=scroll pane=local delta=2147483647 lines=103 scroll=84 /],
    ['scroll home', /info test_buf_scroll action=scroll pane=local delta=-2147483647 lines=103 scroll=0 /]
  ]) mustRe(text, re, desc)
  const yellN = (text.match(/info host_yell/g) || []).length
  if (yellN < 2) fail('core expected >=2 yell logs got ' + yellN)
  const closeN = (text.match(/info test_buf_close action=close/g) || []).length
  if (closeN !== 2) fail('core close count ' + closeN)
  const buryN = (text.match(/info test_buf_close action=bury/g) || []).length
  if (buryN !== 2) fail('core bury count ' + buryN)
  const firstClose = (text.match(/info test_buf_close [^\n]*/) || [''])[0]
  if (!/action=bury /.test(firstClose))
    fail('core Escape/C-g closed Test Buf before q bury: ' + firstClose)
  mustRe(text, /info test_buf_close action=bury .*source=key/, 'core q bury source=key')
  mustNotRe(text, /secret|SECRET|TB201_SECRET/i, 'core secret redaction')
  mustNotRe(text, /script_step .*response_ok=0/, 'core rejected script step')

  const sy3 = tokenRgb(tokens, 'syntax.string')
  const sy2 = tokenRgb(tokens, 'syntax.keyword')
  const bg = tokenRgb(tokens, 'background')
  const Popen = readPpm(ppmPath(stepsDir, steps.axenter))
  const Phover = readPpm(ppmPath(stepsDir, steps.hover))
  const Pleave = readPpm(ppmPath(stepsDir, steps.leave))
  const cp = coords(g, needTarget(g, 'circle'), 0, false)
  for (const [P, label] of [[Popen, 'open'], [Phover, 'hover'], [Pleave, 'leave']]) {
    if (P.w !== 800 || P.h !== 400) fail('core PPM dims ' + P.w + 'x' + P.h)
    if (inkCount(P, bg) < 200) fail('core PPM too empty ' + label)
  }
  checkPx(Popen, cp.x, cp.y, sy3, 'core circle normal fill')
  checkPx(Phover, cp.x, cp.y, sy2, 'core circle hover fill')
  checkPx(Pleave, cp.x, cp.y, sy3, 'core circle leave fill')
  checkScrollbarPixels(Popen, g, tokens, g.scale, 0, 'core')
  {
    const parsed = parseSteps(text)
    const scrolls = stepScrolls(parsed)
    const scSpace = scrolls[steps.space1]
    if (!(scSpace > 0)) fail('core space scroll not recorded')
    const Pscroll = readPpm(ppmPath(stepsDir, steps.space1))
    checkScrollbarPixels(Pscroll, g, tokens, g.scale, scSpace, 'core scrolled')
    const oldTh = sbThumb(g, 0, g.scale)
    const newTh = sbThumb(g, scSpace, g.scale)
    const xmid = Math.floor((g.sb.x0 + g.sb.x1) / 2)
    if (oldTh.y1 < newTh.y0 || oldTh.y0 > newTh.y1)
      checkPx(Pscroll, xmid, Math.floor((oldTh.y0 + oldTh.y1) / 2),
        tokenRgb(tokens, 'status_bg'), 'core scrollbar old thumb cleared')
  }
  const P1 = readPpm(ppmPath(stepsDir, steps.move1)).raw
  const P2 = readPpm(ppmPath(stepsDir, steps.movecmd)).raw
  const P3 = readPpm(ppmPath(stepsDir, steps.move2)).raw
  if (P1.equals(P2)) fail('move click right vs command left PPM identical')
  if (P2.equals(P3)) fail('move command left vs click right PPM identical')
  for (const key of ['end', 'yellw', 'yellb', 'dirroot']) {
    const P = readPpm(ppmPath(stepsDir, steps[key]))
    if (inkCount(P, bg) < 200) fail('core PPM too empty step ' + key)
  }
  console.log('  core interaction PPM/log checks PASS')
}

function genPaletteScript(outScript) {
  const lines = ['command run test buf']
  for (let i = 0; i < 10; i++) lines.push('key Space')
  lines.push('key End')
  lines.push('key Home')
  Fs.writeFileSync(outScript, lines.join('\n') + '\n')
}

function swatchSample(g, i, col, scroll) {
  const sec = sectionsNeed(g)
  const row = sec.design_row + 16 + i
  if (row < scroll || row >= scroll + g.rows) return null
  const cols = g.cols
  const colW = Math.floor(cols / 3)
  const colX = col * colW
  let colWUse = col === 2 ? cols - 2 * colW : colW
  if (colWUse < 1) colWUse = 1
  let swCols = colW >= 12 ? 2 : 1
  if (swCols > colWUse - 1) swCols = 1
  const sx = g.x0 + (colX + 1) * g.cell
  const sw = swCols * g.cell
  const sy = g.content_y0 + (row - scroll) * g.line_h + 2 * g.scale
  let sh = g.line_h - 4 * g.scale
  if (sh < 2) sh = 2
  return { x: Math.floor(sx + sw / 2), y: Math.floor(sy + sh / 2) }
}

function valPalette(outFile, stepsDir, theme, width, height) {
  const text = read(outFile)
  const { byPane, tokens } = parseGeoms(text)
  const g = Object.values(byPane)[0]
  if (!g) fail('palette ' + theme + ' missing geometry')
  const sec = sectionsNeed(g)
  if (sec.total_rows !== 101 || sec.swatches_stacked !== 0)
    fail('palette ' + theme + ' layout unexpected rows=' + sec.total_rows +
      ' stacked=' + sec.swatches_stacked)
  if (Object.keys(tokens).length !== 33)
    fail('palette ' + theme + ' token log count ' + Object.keys(tokens).length)
  const parsed = parseSteps(text)
  const scrolls = stepScrolls(parsed)
  const found = [new Set(), new Set(), new Set()]
  const bg = tokenRgb(tokens, 'background')
  checkScrollbarGeom(g, 'palette ' + theme)
  for (let i = 1; i <= parsed.max; i++) {
    const P = readPpm(ppmPath(stepsDir, i))
    const expectW = width * g.scale
    const expectH = height * g.scale
    if (P.w !== expectW || P.h !== expectH)
      fail('palette ' + theme + ' step ' + i + ' PPM dims ' + P.w + 'x' + P.h +
        ' want ' + expectW + 'x' + expectH)
    if (inkCount(P, bg) < 200)
      fail('palette ' + theme + ' step ' + i + ' PPM too empty')
    if (i === 1)
      checkScrollbarPixels(P, g, tokens, g.scale, scrolls[1] || 0,
        'palette ' + theme)
    const sc = scrolls[i]
    for (const col of [1, 2]) {
      for (let t = 0; t < 33; t++) {
        const pos = swatchSample(g, t, col, sc)
        if (!pos) continue
        checkPx(P, pos.x, pos.y, tokens[t].rgb,
          'palette ' + theme + ' col' + col + ' token' + t + ' (' + tokens[t].name + ')')
        found[col].add(t)
      }
    }
  }
  for (const col of [1, 2]) {
    if (found[col].size !== 33)
      fail('palette ' + theme + ' col' + col + ' only sampled ' + found[col].size + '/33 swatches')
  }
  mustRe(text, /info test_buf_open ok=1 active=1/, 'palette open')
  mustRe(text, new RegExp('info viewport .* scale=' + g.scale + ' '),
         'palette scale' + g.scale + ' viewport')
  mustNotRe(text, /secret|SECRET|TB201_SECRET/i, 'palette secret redaction')
  mustNotRe(text, /response_ok=0/, 'palette rejected step')
  console.log('  palette ' + theme + ' swatch/PPM checks PASS (33x2 swatches)')
}

function valNarrow(outFile, stepsDir, width, height, label) {
  const text = read(outFile)
  const { byPane, tokens } = parseGeoms(text)
  const g = Object.values(byPane)[0]
  if (!g) fail(label + ' missing geometry')
  const sec = sectionsNeed(g)
  if (sec.swatches_stacked !== 1)
    fail(label + ' expected stacked swatches cols=' + g.cols)
  if (g.cols >= 60) fail(label + ' expected narrow cols got ' + g.cols)
  const alphaCols = Math.max(1, Math.min(13, Math.floor(g.cols / 4)))
  const gridRows = Math.ceil(26 / alphaCols) * 2
  const expectedRows = 36 + (14 + 1 + (1 + 33) * 3) + 1 + 4 + 1 +
    (3 + gridRows) + 1 + 2
  if (sec.total_rows !== expectedRows)
    fail(label + ' expected stacked rows ' + expectedRows + ' got ' +
         sec.total_rows)
  if (Object.keys(tokens).length !== 33) fail(label + ' token count mismatch')
  mustRe(text, /info test_buf_open ok=1 active=1/, label + ' open')
  mustRe(text, /info test_buf_sections .*swatches_stacked=1/, label + ' sections')
  mustRe(text, /info test_buf_scroll action=scroll .*moved=1/, label + ' scroll')
  checkScrollbarGeom(g, label)
  const parsed = parseSteps(text)
  const bg = tokenRgb(tokens, 'background')
  for (let i = 1; i <= parsed.max; i++) {
    const P = readPpm(ppmPath(stepsDir, i))
    if (P.w !== width || P.h !== height)
      fail(label + ' step ' + i + ' PPM dims ' + P.w + 'x' + P.h)
    if (inkCount(P, bg) < 20) fail(label + ' step ' + i + ' PPM too empty')
  }
  mustNotRe(text, /secret|SECRET|TB201_SECRET/i, label + ' secret')
  mustNotRe(text, /response_ok=0/, label + ' rejected step')
  console.log('  ' + label + ' PPM/log checks PASS (cols=' + g.cols + ')')
}

// ---- service probes/generators -------------------------------------------
function onePaneGeom(text) {
  const { byPane, tokens } = parseGeoms(text)
  const g = Object.values(byPane)[0]
  if (!g) fail('missing service geometry')
  return { g, tokens }
}

function genSvcMain(probe, outScript, outJson) {
  const text = read(probe)
  const { g } = onePaneGeom(text)
  const sec = sectionsNeed(g)
  const page = g.rows - 1
  const maxScroll = Math.max(0, sec.total_rows - g.rows)
  const rowShift = 2
  const s1 = Math.min(page, maxScroll)
  const s2 = Math.min(page * 2, maxScroll + rowShift)
  const lines = []
  const steps = {}
  function add(key, cmd) { lines.push(cmd); steps[key] = lines.length }
  const c = (name, sc, clamp, sh) => coords(g, needTarget(g, name), sc, clamp, sh || 0)
  add('openfile', 'open-file a.txt 1 1')
  add('open', 'command run test buf')
  {
    const p = c('circle', 0)
    add('hover', 'pointer-move ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('leave', 'pointer-leave')
  for (const [key, target] of [
    ['reuse', 'intro-test-buf'], ['embeddedpanel', 'embedded-panel']
  ]) {
    const p = c(target, 0, true)
    add(key, 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  {
    const p = c('embedded-code', 0, true)
    add('embeddedcode', 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('space1', 'key Space')
  {
    const h = c('resize-handle', s1)
    add('rdown', 'pointer-down ' + xy(h.x) + ' ' + xy(h.y))
    const nx = h.x + 3 * g.cell
    const ny = h.y + 2 * g.line_h
    add('rmove', 'pointer-move ' + xy(nx) + ' ' + xy(ny))
    add('rup', 'pointer-up ' + xy(nx) + ' ' + xy(ny))
  }
  {
    const p = c('move', s1, false, rowShift)
    add('move1', 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('movecmd', 'command run move')
  {
    const p = c('move', s1, false, rowShift)
    add('move2', 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('space2', 'key Space')
  for (const [key, target] of [
    ['yellw', 'yell-words-light'], ['yellb', 'yell-button-dark']
  ]) {
    const p = c(target, s2, true, rowShift)
    add(key, 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  add('space3', 'key Space')
  add('space4', 'key Space')
  add('esc_active', 'key Escape')
  add('cg_active', 'key C-g')
  add('q_active', 'key q')
  add('reopen_q', 'command run test buf')
  add('bury', 'key C-x C-b')
  add('reopen1', 'command run test buf')
  add('esc2', 'key Escape')
  add('cg2', 'key C-g')
  add('closek', 'key C-x k')
  add('reopen2', 'command run test buf')
  add('cxb_out', 'key C-x b')
  add('cxb_select_a', 'buffers select a.txt')
  add('cxb_out_enter', 'key Enter')
  add('cxb_back', 'key C-x b')
  add('cxb_select_tb', 'buffers select Test Buf')
  add('cxb_back_enter', 'key Enter')
  add('buffers_key', 'key C-x A-b')
  add('buffers_select', 'buffers select Test Buf')
  add('buffers_activate', 'buffers activate')
  {
    const mc = findModelineClose(text, 'testbuf')
    if (mc.close_present !== 1 || mc.close_visible !== 1)
      fail('service probe modeline testbuf close not visible')
    add('mlclose', 'click-at ' + xy(mc.x) + ' ' + xy(mc.y))
  }
  add('reopen3', 'command run test buf')
  {
    const sb = g.sb
    const cx = (sb.x0 + sb.x1) / 2
    const btn = sb.x1 - sb.x0
    const ty = (sb.thumb_y0 + sb.thumb_y1) / 2
    add('sbdown', 'click-at ' + xy(cx) + ' ' + xy(sb.y1 - 1.5 * btn))
    add('sbkey', 'key Down')
    add('sbdragdown', 'pointer-down ' + xy(cx) + ' ' + xy(ty))
    add('sbdragmove', 'pointer-move ' + xy(cx) + ' ' + xy(ty + 30))
    add('sbdragup', 'pointer-up ' + xy(cx) + ' ' + xy(ty + 30))
    add('sbhome', 'key Home')
    add('sbwheel', 'axis vertical 3')
  }
  add('home_buffers', 'key Home')
  {
    const p = c('intro-buffers', 0, true)
    add('buffers', 'click-at ' + xy(p.x) + ' ' + xy(p.y))
  }
  Fs.writeFileSync(outScript, lines.join('\n') + '\n')
  Fs.writeFileSync(outJson, JSON.stringify(steps, null, 2))
}

function valSvcMain(outFile, stepsDir, stepsJson) {
  const text = read(outFile)
  const { byPane, tokens } = parseGeoms(text)
  const g = Object.values(byPane)[gPaneFromText(text)] || Object.values(byPane)[0]
  const steps = JSON.parse(read(stepsJson))
  mustRe(text, /info test_buf_open ok=1 active=1 pane=pane-0 lines=101 .*refreshed=0/, 'svc open fresh')
  mustRe(text, /info test_buf_open ok=1 active=1 pane=pane-0 lines=101 .*refreshed=1/, 'svc open reuse')
  mustRe(text, /info test_buf_close action=bury pane=pane-0/, 'svc bury')
  mustRe(text, /info test_buf_close action=close /, 'svc close')
  mustRe(text, /info test_buf_close action=close .*source=pointer/, 'svc modeline close')
  mustRe(text, /info window_request .*op=builtin .*"action":"open","surface":"test-buf"/, 'svc builtin open request')
  mustRe(text, /info host_command kind=execute command="buffers" source=pointer context=service ok=1/, 'svc buffers click')
  mustRe(text, /info test_buf_hover active=1 target=circle pane=pane-0/, 'svc hover circle')
  mustRe(text, /info test_buf_hover active=0 target=none pane=- source=leave/, 'svc hover leave')
  mustNotRe(text, /info host_key_empty seq="q" source=key context=service surface=test-buf/, 'svc q no longer shrugs')
  mustRe(text, /info test_buf_close action=bury .*source=key/, 'svc q bury source=key')
  mustRe(text, /info buffers_select .*kind=builtin mode=View/, 'svc buffers list builtin row')
  mustRe(text, /info buffers_select .*kind=editable mode=File/, 'svc C-x b select file row')
  mustRe(text, /info buffers_activate ok=1 action=activate .*kind=builtin mode=View/, 'svc buffers activate builtin')
  mustRe(text, /info buffers_activate ok=1 action=enter .*kind=editable mode=File/, 'svc C-x b switch to file')
  mustRe(text, /info buffers_activate ok=1 action=enter .*kind=builtin mode=View/, 'svc C-x b switch back Test Buf')
  mustRe(text, /info buffers_filter event=prompt active=1 .*source=key/, 'svc C-x b prompt')
  mustRe(text, /info host_modeline surface=testbuf .*focused=1/, 'svc modeline restored focus')
  mustRe(text, /info host_scrollbar action=line-down source=pointer axis=y target=builtin pane=pane-0 .*moved=1/, 'svc scrollbar line-down')
  mustRe(text, /info test_buf_scroll action=scroll pane=pane-0 delta=1 lines=\d+ .*moved=1 source=pointer/, 'svc scrollbar scroll sync')
  mustRe(text, /info test_buf_scroll action=scroll pane=pane-0 delta=1 lines=\d+ .*source=key/, 'svc scrollbar key sync')
  mustRe(text, /info scrollbar_drag action=start axis=y target=builtin pane=pane-0/, 'svc scrollbar drag start')
  mustRe(text, /info host_scrollbar action=drag source=pointer axis=y target=builtin pane=pane-0 .*moved=1/, 'svc scrollbar drag')
  mustRe(text, /info test_buf_scroll action=scroll pane=pane-0 .*moved=1 source=axis/, 'svc scrollbar wheel sync')
  for (const [desc, re] of [
    ['embedded-panel', /info test_buf_action action=embedded-panel target=embedded-panel pane=pane-0/],
    ['embedded-code', /info test_buf_action action=embedded-code target=embedded-code pane=pane-0/],
    ['test-buf', /info test_buf_action action=test-buf target=intro-test-buf pane=pane-0/],
    ['move', /info test_buf_action action=move target=move pane=pane-0/],
    ['yell', /info test_buf_action action=yell target=yell-/],
    ['buffers', /info test_buf_action action=buffers target=intro-buffers pane=pane-0/],
    ['resize start', /info test_buf_resize action=start pane=pane-0 w=50 h=4/],
    ['resize end', /info test_buf_resize action=end pane=pane-0 w=5[0-9] h=[56] moved=1/],
    ['move right', /info test_buf_move active=1 move=right move_count=1 panes=1 ok=1 source=command/],
    ['move cmd left', /info test_buf_move active=1 move=left move_count=2 panes=1 ok=1 source=command/],
    ['move right2', /info test_buf_move active=1 move=right move_count=3 panes=1 ok=1 source=command/],
    ['yell click', /info host_yell source=pointer/],
    ['scroll', /info test_buf_scroll action=scroll pane=pane-0 .*moved=1 source=key/]
  ]) mustRe(text, re, desc)
  const opens0 = (text.match(/info test_buf_open ok=1 .*refreshed=0/g) || []).length
  if (opens0 < 3) fail('svc main expected refreshed=0 >=3 got ' + opens0)
  const open1 = (text.match(/info test_buf_open ok=1 .*refreshed=1/g) || []).length
  if (open1 < 3) fail('svc main expected refreshed=1 >=3 got ' + open1)
  const closeN = (text.match(/info test_buf_close action=close .*source=(key|pointer)/g) || []).length
  if (closeN !== 2) fail('svc main explicit close count ' + closeN)
  const buryN = (text.match(/info test_buf_close action=bury/g) || []).length
  if (buryN !== 2) fail('svc main bury count ' + buryN)
  const firstClose = (text.match(/info test_buf_close [^\n]*/) || [''])[0]
  if (!/action=bury /.test(firstClose))
    fail('svc Escape/C-g closed Test Buf before q bury: ' + firstClose)
  checkScrollbarGeom(g, 'svc')
  mustNotRe(text, /secret|SECRET|TB201_SECRET/i, 'svc main secret')
  mustNotRe(text, /response_ok=0/, 'svc main rejected step')
  mustNotRe(text, /^info service_response .*ok=0/m, 'svc main service error')

  const bg = tokenRgb(tokens, 'background')
  const fill = tokenRgb(tokens, 'status_bg')
  const sy3 = tokenRgb(tokens, 'syntax.string')
  const sy2 = tokenRgb(tokens, 'syntax.keyword')
  const cp = coords(g, needTarget(g, 'circle'), 0, false)
  const Popen = readPpm(ppmPath(stepsDir, steps.open))
  const Phover = readPpm(ppmPath(stepsDir, steps.hover))
  const Pleave = readPpm(ppmPath(stepsDir, steps.leave))
  checkPx(Popen, cp.x, cp.y, sy3, 'svc circle normal')
  checkPx(Phover, cp.x, cp.y, sy2, 'svc circle hover')
  checkPx(Pleave, cp.x, cp.y, sy3, 'svc circle leave')
  checkScrollbarPixels(Popen, g, tokens, g.scale, 0, 'svc')
  {
    const parsed = parseSteps(text)
    const scrolls = stepScrolls(parsed)
    const scSpace = scrolls[steps.space1]
    if (!(scSpace > 0)) fail('svc space scroll not recorded')
    const Pscroll = readPpm(ppmPath(stepsDir, steps.space1))
    checkScrollbarPixels(Pscroll, g, tokens, g.scale, scSpace, 'svc scrolled')
  }
  const P1 = readPpm(ppmPath(stepsDir, steps.move1)).raw
  const P2 = readPpm(ppmPath(stepsDir, steps.movecmd)).raw
  const P3 = readPpm(ppmPath(stepsDir, steps.move2)).raw
  if (P1.equals(P2)) fail('svc move right vs left PPM identical')
  if (P2.equals(P3)) fail('svc move left vs right PPM identical')
  for (const key of ['open', 'hover', 'leave', 'move1', 'movecmd', 'move2']) {
    const P = readPpm(ppmPath(stepsDir, steps[key]))
    if (P.w !== 800 || P.h !== 400) fail('svc PPM dims ' + P.w + 'x' + P.h)
    if (inkCount(P, bg) < 200) fail('svc PPM too empty ' + key)
  }
  console.log('  service main lifecycle/click/PPM checks PASS')
}
function gPaneFromText(text) {
  const m = [...text.matchAll(/info test_buf_geometry pane=([^ ]+)/g)]
  return m.length ? m[m.length - 1][1] : ''
}

function genSvcClone(probe, outScript, outJson) {
  const text = read(probe)
  const { g } = onePaneGeom(text)
  const sec = sectionsNeed(g)
  const page = g.rows - 1
  const s1 = Math.min(page, Math.max(0, sec.total_rows - g.rows))
  const h = coords(g, needTarget(g, 'resize-handle'), s1, false)
  const nx = h.x + 2 * g.cell
  const ny = h.y + 1 * g.line_h
  const lines = [
    'command run test buf',
    'key Space',
    'pointer-down ' + xy(h.x) + ' ' + xy(h.y),
    'pointer-move ' + xy(nx) + ' ' + xy(ny),
    'pointer-up ' + xy(nx) + ' ' + xy(ny),
    'key Home',
    'command run split',
    'command run test buf'
  ]
  const steps = {}
  lines.forEach((_, i) => { steps['s' + (i + 1)] = i + 1 })
  Fs.writeFileSync(outScript, lines.join('\n') + '\n')
  Fs.writeFileSync(outJson, JSON.stringify(steps, null, 2))
}

function valSvcClone(outFile, stepsDir, stepsJson) {
  const text = read(outFile)
  const steps = JSON.parse(read(stepsJson))
  const m = text.match(/info test_buf_resize action=end pane=pane-0 w=(\d+) h=(\d+) moved=1/)
  if (!m) fail('svc clone resize end missing')
  const w = Number(m[1]), h = Number(m[2])
  if (w <= 50 || h <= 4) fail('svc clone resize did not grow w=' + w + ' h=' + h)
  const sections = [...text.matchAll(/info test_buf_sections .*resize_w=(\d+) resize_h=(\d+).*?pane/g)]
  const statuses = [...text.matchAll(/info test_buf_status active=1 pane=(\S+) cols=\d+ lines=\d+ .*resizes=(\d+)/g)]
  if (!statuses.some(s => Number(s[2]) === 2))
    fail('svc clone expected resizes=2 after split statuses=' + JSON.stringify(statuses.map(s => s[0])))
  const secLines = text.split('\n').filter(l => l.startsWith('info test_buf_sections '))
  const lastSec = secLines[secLines.length - 1]
  if (!lastSec) fail('svc clone missing sections')
  const sk = kv(lastSec)
  if (Number(sk.resize_w) !== w || Number(sk.resize_h) !== h)
    fail('svc clone split pane did not clone resize size got ' + sk.resize_w + 'x' + sk.resize_h + ' want ' + w + 'x' + h)
  mustRe(text, /info test_buf_open ok=1 .*refreshed=1/, 'svc clone reopen refreshed')
  mustRe(text, /info window_request .*op=pane .*"action":"split"/, 'svc clone split request')
  mustNotRe(text, /response_ok=0/, 'svc clone rejected')
  mustNotRe(text, /^info service_response .*ok=0/m, 'svc clone service error')
  const P = readPpm(ppmPath(stepsDir, steps.s8))
  if (P.w !== 800 || P.h !== 400) fail('svc clone PPM dims')
  console.log('  service clone resize=' + w + 'x' + h + ' resizes=2 PASS')
}

function genSvcSplit(probe, outScript, outJson) {
  const text = read(probe)
  const { byPane } = parseGeoms(text)
  const p0 = byPane['pane-0']
  const p1 = byPane['pane-1']
  if (!p0 || !p1) fail('split probe missing pane geometry')
  const sec0 = sectionsNeed(p0)
  const sec1 = sectionsNeed(p1)
  checkScrollbarGeom(p0, 'split pane0')
  checkScrollbarGeom(p1, 'split pane1')
  const max0 = Math.max(0, sec0.total_rows - p0.rows)
  const max1 = Math.max(0, sec1.total_rows - p1.rows)
  const page0 = p0.rows - 1
  const page1 = p1.rows - 1
  const sc0 = Math.min(page0 * 3, max0)
  const sc1 = Math.min(page1 * 3, max1)
  const m0 = coords(p0, needTarget(p0, 'move'), sc0, false)
  const m1 = coords(p1, needTarget(p1, 'move'), sc1, false)
  {
    const cols = p1.cols
    let outerW = cols - 4
    if (outerW > 44) outerW = 44
    if (outerW < 8) outerW = cols - 2 > 2 ? cols - 2 : cols
    if (outerW < 1) outerW = 1
    const outerX = Math.floor((cols - outerW) / 2)
    let innerW = outerW - 4
    if (innerW > 20) innerW = 20
    if (innerW < 8) innerW = outerW - 2 > 2 ? outerW - 2 : outerW
    if (innerW < 1) innerW = 1
    const rightX = outerX + outerW - 2 - innerW
    m1.x = p1.x0 + (rightX + innerW / 2) * p1.cell
  }
  const lines = [
    'command run test buf',
    'command run split',
    'key Space',
    'key Space',
    'key Space',
    'command run pane next',
    'key Space',
    'key Space',
    'key Space',
    'click-at ' + xy(m0.x) + ' ' + xy(m0.y),
    'command run pane next',
    'click-at ' + xy(m1.x) + ' ' + xy(m1.y)
  ]
  const steps = {}
  lines.forEach((_, i) => { steps['s' + (i + 1)] = i + 1 })
  Fs.writeFileSync(outScript, lines.join('\n') + '\n')
  Fs.writeFileSync(outJson, JSON.stringify({ steps, sc0, sc1 }, null, 2))
}

function valSvcSplit(outFile, stepsDir, stepsJson, probe) {
  const text = read(outFile)
  const probeText = read(probe)
  const probeGeoms = parseGeoms(probeText)
  const p0 = probeGeoms.byPane['pane-0']
  const p1 = probeGeoms.byPane['pane-1']
  const { tokens } = parseGeoms(text)
  const meta = JSON.parse(read(stepsJson))
  const steps = meta.steps
  const sc0 = meta.sc0, sc1 = meta.sc1
  mustRe(text, /info test_buf_move active=1 move=right move_count=1 panes=2 ok=1 source=command/, 'split move right')
  mustRe(text, /info test_buf_move active=1 move=left move_count=2 panes=2 ok=1 source=command/, 'split move left')
  mustRe(text, new RegExp('info test_buf_scroll action=scroll pane=pane-1 .* scroll=' + sc1 + ' '), 'split scroll pane1')
  mustRe(text, new RegExp('info test_buf_scroll action=scroll pane=pane-0 .* scroll=' + sc0 + ' '), 'split scroll pane0')
  mustRe(text, /info window_request .*op=pane .*"action":"split"/, 'split request')
  mustNotRe(text, /response_ok=0/, 'split rejected')
  mustNotRe(text, /^info service_response .*ok=0/m, 'split service error')
  const bg = tokenRgb(tokens, 'background')
  const fill = tokenRgb(tokens, 'status_bg')
  const moveRow = (p0.sections.move_row + 1) + 0.5 + 0.5 // inner box center row = move_row+1.5
  const rowAbs = p0.sections.move_row + 1.5
  function moveProbeX(g, side) {
    const cols = g.cols
    let outerW = cols - 4
    if (outerW > 44) outerW = 44
    if (outerW < 8) outerW = cols - 2 > 2 ? cols - 2 : cols
    const outerX = Math.floor((cols - outerW) / 2)
    let innerW = outerW - 4
    if (innerW > 20) innerW = 20
    if (innerW < 8) innerW = outerW - 2 > 2 ? outerW - 2 : outerW
    const leftInner = outerX + 2
    const rightInner = outerX + outerW - 2 - innerW
    const innerX = side === 'left' ? leftInner : rightInner
    return g.x0 + (innerX + 0.75) * g.cell
  }
  for (const [key, state] of [['s9', 'left'], ['s10', 'right'], ['s12', 'left']]) {
    const P = readPpm(ppmPath(stepsDir, steps[key]))
    for (const [g, sc, label] of [[p0, sc0, 'pane0'], [p1, sc1, 'pane1']]) {
      const y = g.content_y0 + (rowAbs - sc) * g.line_h
      const xLeft = moveProbeX(g, 'right') // left sample col = right inner's left? no use explicit
      const cols = g.cols
      let outerW = cols - 4
      if (outerW > 44) outerW = 44
      if (outerW < 8) outerW = cols - 2 > 2 ? cols - 2 : cols
      const outerX = Math.floor((cols - outerW) / 2)
      let innerW = outerW - 4
      if (innerW > 20) innerW = 20
      if (innerW < 8) innerW = outerW - 2 > 2 ? outerW - 2 : outerW
      const leftInner = outerX + 2
      const rightInner = outerX + outerW - 2 - innerW
      const leftSampleX = g.x0 + (leftInner + 0.75) * g.cell
      const rightSampleX = g.x0 + (rightInner + innerW - 0.75) * g.cell
      const wantLeft = state === 'left' ? bg : fill
      const wantRight = state === 'left' ? fill : bg
      checkPx(P, leftSampleX, y, wantLeft, 'split ' + label + ' ' + state + ' left')
      checkPx(P, rightSampleX, y, wantRight, 'split ' + label + ' ' + state + ' right')
      void xLeft
    }
  }
  const P = readPpm(ppmPath(stepsDir, steps.s10))
  if (P.w !== 800 || P.h !== 400) fail('split PPM dims')
  if (inkCount(P, bg) < 200) fail('split PPM too empty')
  // split PPM must differ from left-aligned state
  const PL = readPpm(ppmPath(stepsDir, steps.s9)).raw
  if (PL.equals(P.raw)) fail('split move right PPM identical to left')
  console.log('  service split shared move/clone PPM checks PASS')
}

function valDirect(outFile, stepsDir) {
  const text = read(outFile)
  const { byPane } = parseGeoms(text)
  const g = Object.values(byPane)[0]
  if (!g) fail('direct missing geometry')
  checkScrollbarGeom(g, 'direct')
  mustRe(text, /info host_modeline surface=testbuf .*label="Test Buf"/, 'direct title Test Buf')
  mustRe(text, /info test_buf_open ok=1 active=1/, 'direct open')
  mustRe(text, /info test_buf_close action=(bury|close) /, 'direct close/bury')
  const directBuryN = (text.match(/info test_buf_close action=bury/g) || []).length
  if (directBuryN < 2) fail('direct expected q + explicit bury count got ' + directBuryN)
  mustNotRe(text, /info host_key_empty seq="q" source=key context=service/, 'direct q no longer shrugs')
  mustRe(text, /active_title="Test Buf"/, 'direct active title')
  mustRe(text, /window_request .*op=builtin/, 'direct builtin op')
  mustNotRe(text, /secret|SECRET|TB201_SECRET/i, 'direct secret')
  mustNotRe(text, /response_ok=0/, 'direct rejected')
  console.log('  service direct title/lifecycle PASS')
}

const task = process.argv[2]
if (task === 'gen-core-int') genCoreInt(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'val-core-int') valCoreInt(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'gen-palette') genPaletteScript(process.argv[3])
else if (task === 'val-palette') valPalette(process.argv[3], process.argv[4], process.argv[5], Number(process.argv[6]), Number(process.argv[7]))
else if (task === 'val-narrow') valNarrow(process.argv[3], process.argv[4], Number(process.argv[5]), Number(process.argv[6]), process.argv[7])
else if (task === 'gen-svc-main') genSvcMain(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'val-svc-main') valSvcMain(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'gen-svc-clone') genSvcClone(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'val-svc-clone') valSvcClone(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'gen-svc-split') genSvcSplit(process.argv[3], process.argv[4], process.argv[5])
else if (task === 'val-svc-split') valSvcSplit(process.argv[3], process.argv[4], process.argv[5], process.argv[6])
else if (task === 'val-direct') valDirect(process.argv[3], process.argv[4])
else fail('unknown helper task ' + task)
NODE
HELPER="$TB_DIR/helper.mjs"

run_core() {
  rc_name=$1
  rc_script=$2
  rc_w=$3
  rc_h=$4
  rc_theme=$5
  shift 5
  mkdir -p "$TB_DIR/$rc_name/steps"
  set +e
  HOME="$TB_HOME" TRICH_SECRET_TOKEN="$SECRET" API_KEY="$SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${TB_DISPLAY:-wayland-test}" \
    timeout 50 "$BIN" --exit-after-ready --text "hello world" \
    --script "$rc_script" --ppm-step-dir "$TB_DIR/$rc_name/steps" \
    --ppm "$TB_DIR/$rc_name/final.ppm" --width "$rc_w" --height "$rc_h" \
    --theme "$rc_theme" "$@" >"$TB_DIR/$rc_name/out" 2>"$TB_DIR/$rc_name/err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 201 core $rc_name exited $rc" >&2
    cat "$TB_DIR/$rc_name/out" "$TB_DIR/$rc_name/err" >&2 || true
    fail "core $rc_name rc=$rc"
  fi
  grep -q '^stage ready ' "$TB_DIR/$rc_name/err" || {
    cat "$TB_DIR/$rc_name/err" >&2 || true
    fail "core $rc_name missing ready stage"
  }
}

start_svc() {
  ss_tag=$1
  SVC_DIR="$TB_DIR/svc-$ss_tag"
  mkdir -p "$SVC_DIR/runtime" "$SVC_DIR/work"
  chmod 700 "$SVC_DIR/runtime"
  printf 'alpha line\n' >"$SVC_DIR/work/a.txt"
  SVC_SOCK="$SVC_DIR/runtime/context.sock"
  SVC_TOKEN="$SVC_DIR/runtime/token"
  SVC_WORK="$SVC_DIR/work"
  HOME="$TB_HOME" TRICH_SECRET_TOKEN="$SECRET" API_KEY="$SECRET" \
    "$GO_WRAPPER" --service socket --runtime-dir "$SVC_DIR/runtime" \
    --work "$SVC_WORK" --context-id "ctx-tb201-$ss_tag-$$" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$TB_FIX" \
    >"$SVC_DIR/svc.out" 2>"$SVC_DIR/svc.err" &
  SVC_PID=$!
  ss_i=0
  while [ ! -S "$SVC_SOCK" ] && [ "$ss_i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      cat "$SVC_DIR/svc.err" >&2 || true
      fail "service $ss_tag exited early"
    fi
    sleep 0.02
    ss_i=$((ss_i + 1))
  done
  [ -S "$SVC_SOCK" ] || {
    cat "$SVC_DIR/svc.err" >&2 || true
    fail "service $ss_tag socket missing"
  }
}

stop_svc() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_svc_host() {
  sh_name=$1
  sh_script=$2
  sh_w=$3
  sh_h=$4
  sh_theme=$5
  shift 5
  mkdir -p "$TB_DIR/$sh_name/steps"
  set +e
  HOME="$TB_HOME" TRICH_SECRET_TOKEN="$SECRET" API_KEY="$SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 55 "$BIN" --socket "$SVC_SOCK" --token-file "$SVC_TOKEN" \
    --role edit --work "$SVC_WORK" --exit-after-ready \
    --script "$sh_script" --ppm-step-dir "$TB_DIR/$sh_name/steps" \
    --ppm "$TB_DIR/$sh_name/final.ppm" --width "$sh_w" --height "$sh_h" \
    --theme "$sh_theme" "$@" >"$TB_DIR/$sh_name/out" 2>"$TB_DIR/$sh_name/err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 201 service host $sh_name exited $rc" >&2
    cat "$TB_DIR/$sh_name/out" "$TB_DIR/$sh_name/err" >&2 || true
    tail -30 "$SVC_DIR/svc.err" >&2 || true
    fail "service host $sh_name rc=$rc"
  fi
  grep -q '^stage ready ' "$TB_DIR/$sh_name/err" || {
    cat "$TB_DIR/$sh_name/err" >&2 || true
    fail "service host $sh_name missing ready stage"
  }
  if grep -q 'script_step .*response_ok=0' "$TB_DIR/$sh_name/out"; then
    grep 'script_step .*response_ok=0' "$TB_DIR/$sh_name/out" >&2 || true
    fail "service host $sh_name rejected script action"
  fi
  if grep -q '^info service_response .*ok=0' "$TB_DIR/$sh_name/out"; then
    grep '^info service_response .*ok=0' "$TB_DIR/$sh_name/out" >&2 || true
    fail "service host $sh_name service error"
  fi
}

# =====================================================================
# 1. Core/no-service probe, layout, rich sections, interactions, PPM.
# =====================================================================
printf 'command run test buf\n' >"$TB_DIR/probe-core.txt"
run_core probe-core "$TB_DIR/probe-core.txt" 800 400 dark
node "$HELPER" gen-core-int "$TB_DIR/probe-core/out" \
  "$TB_DIR/script-core-int.txt" "$TB_DIR/core-int-steps.json"
run_core core-int "$TB_DIR/script-core-int.txt" 800 400 dark
node "$HELPER" val-core-int "$TB_DIR/core-int/out" \
  "$TB_DIR/core-int/steps" "$TB_DIR/core-int-steps.json"
must "$TB_DIR/core-int/out" 'info execute_overlay .*command="test buf"' 'A-x execute overlay test buf'
must "$TB_DIR/core-int/out" 'info host_command kind=execute command="test buf" source=prompt context=core ok=1' 'A-x run test buf'
must "$TB_DIR/core-int/out" 'info host_command kind=execute command="move" source=direct context=core ok=1' 'move command core ok'
must "$TB_DIR/core-int/out" 'info test_buf_open ok=1 active=1 .*source=prompt' 'A-x open source prompt'
must "$TB_DIR/core-int/out" 'info host_command kind=execute command="split" source=pointer context=core ok=0 result=context_mismatch' 'core split safe context noop'
must "$TB_DIR/core-int/out" 'info host_modeline surface=testbuf pane=.*mode_name=Test Buf' 'core modeline title'
must_not "$TB_DIR/core-int/out" 'TB201_SECRET' 'core log secret redaction'
must_not "$TB_DIR/core-int/out" 'API_KEY=' 'core log env redaction'
must_not "$TB_DIR/core-int/err" 'TB201_SECRET' 'core err secret redaction'

# =====================================================================
# 2. All 16 palettes: sections/native roles/swatch PPM pixel mapping + switch.
# =====================================================================
node "$HELPER" gen-palette "$TB_DIR/script-palette.txt"
for theme in dark light modern-dark modern-light \
    gruvbox-dark gruvbox-light catppuccin-mocha catppuccin-latte \
    nord-dark nord-light tokyo-night tokyo-day \
    kanagawa-wave kanagawa-lotus everforest-dark everforest-light; do
  case "$theme" in
    dark) tname="Solarized Dark" ;;
    light) tname="Solarized Light" ;;
    modern-dark) tname="Modern Dark" ;;
    modern-light) tname="Modern Light" ;;
    gruvbox-dark) tname="Gruvbox Dark" ;;
    gruvbox-light) tname="Gruvbox Light" ;;
    catppuccin-mocha) tname="Catppuccin Mocha" ;;
    catppuccin-latte) tname="Catppuccin Latte" ;;
    nord-dark) tname="Nord Dark" ;;
    nord-light) tname="Nord Light" ;;
    tokyo-night) tname="Tokyo Night" ;;
    tokyo-day) tname="Tokyo Day" ;;
    kanagawa-wave) tname="Kanagawa Wave" ;;
    kanagawa-lotus) tname="Kanagawa Lotus" ;;
    everforest-dark) tname="Everforest Dark" ;;
    everforest-light) tname="Everforest Light" ;;
  esac
  run_core "palette-$theme" "$TB_DIR/script-palette.txt" 800 400 "$theme"
  node "$HELPER" val-palette "$TB_DIR/palette-$theme/out" \
    "$TB_DIR/palette-$theme/steps" "$theme" 800 400
  must "$TB_DIR/palette-$theme/out" "info test_buf_theme name=\"$tname\"" "palette $theme theme log"
  must "$TB_DIR/palette-$theme/out" 'info test_buf_token index=0 name="background"' "palette $theme token 0 log"
  must "$TB_DIR/palette-$theme/out" 'info test_buf_token index=32 name="syntax.error"' "palette $theme token 32 log"
  must_not "$TB_DIR/palette-$theme/out" '--clr-' "palette $theme legacy clr label"
  must_not "$TB_DIR/palette-$theme/out" '--theme-clr-' "palette $theme legacy theme label"
  must_not "$TB_DIR/palette-$theme/out" 'TB201_SECRET' "palette $theme secret"
done
node - "$TB_DIR" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.argv[2]
const themes = ['dark', 'light', 'modern-dark', 'modern-light',
  'gruvbox-dark', 'gruvbox-light', 'catppuccin-mocha', 'catppuccin-latte',
  'nord-dark', 'nord-light', 'tokyo-night', 'tokyo-day',
  'kanagawa-wave', 'kanagawa-lotus', 'everforest-dark', 'everforest-light']
function fail(m) { console.error('test: 201 palette theme ' + m); process.exit(1) }
function tokens(theme) {
  const out = Fs.readFileSync(Path.join(dir, 'palette-' + theme, 'out'), 'utf8')
  const map = {}
  for (const l of out.split('\n')) {
    const m = l.match(/^info test_buf_token index=(\d+) name="([^"]+)" rgb=(\d+),(\d+),(\d+)/)
    if (m) map[Number(m[1])] = { name: m[2], rgb: [Number(m[3]), Number(m[4]), Number(m[5])] }
  }
  if (Object.keys(map).length !== 33) fail(theme + ' token count ' + Object.keys(map).length)
  if (map[0].name !== 'background' || map[32].name !== 'syntax.error')
    fail(theme + ' native palette role endpoints ' + map[0].name + '/' + map[32].name)
  for (let i = 0; i < 33; i++)
    if (/^--/.test(map[i].name)) fail(theme + ' legacy CSS label ' + map[i].name)
  return map
}
const t = {}
for (const th of themes) t[th] = tokens(th)
for (const pair of [['dark', 'light'], ['modern-dark', 'modern-light'],
  ['gruvbox-dark', 'gruvbox-light'], ['catppuccin-mocha', 'catppuccin-latte'],
  ['nord-dark', 'nord-light'], ['tokyo-night', 'tokyo-day'],
  ['kanagawa-wave', 'kanagawa-lotus'], ['everforest-dark', 'everforest-light'],
  ['dark', 'modern-dark'], ['modern-dark', 'gruvbox-dark'],
  ['gruvbox-dark', 'catppuccin-mocha'], ['catppuccin-mocha', 'nord-dark'],
  ['nord-dark', 'tokyo-night'], ['tokyo-night', 'kanagawa-wave'],
  ['kanagawa-wave', 'everforest-dark']]) {
  const a = t[pair[0]], b = t[pair[1]]
  let diff = 0
  for (let i = 0; i < 33; i++)
    if (a[i].rgb.join(',') !== b[i].rgb.join(',')) diff++
  if (diff === 0) fail(pair.join(' vs ') + ' token colors identical')
}
console.log('  sixteen palette token maps differ/PASS')
NODE

# =====================================================================
# 3. Narrow + tiny layouts (stacked swatches, clipped rich rendering).
# =====================================================================
cat >"$TB_DIR/script-narrow.txt" <<'EOF'
command run test buf
key Space
key Space
key Space
key End
key Home
EOF
run_core narrow "$TB_DIR/script-narrow.txt" 220 240 dark
node "$HELPER" val-narrow "$TB_DIR/narrow/out" "$TB_DIR/narrow/steps" 220 240 narrow
run_core tiny "$TB_DIR/script-narrow.txt" 120 100 dark
node "$HELPER" val-narrow "$TB_DIR/tiny/out" "$TB_DIR/tiny/steps" 120 100 tiny
must "$TB_DIR/narrow/out" 'info test_buf_sections .*swatches_stacked=1' 'narrow stacked swatches'
must "$TB_DIR/narrow/out" 'info test_buf_geometry .*cols=[0-9][0-9]* rows=' 'narrow geometry'
must_not "$TB_DIR/narrow/out" 'TB201_SECRET' 'narrow secret'

# =====================================================================
# 4. Partial vs full redraw flag parity (PPM step equality).
# =====================================================================
cat >"$TB_DIR/script-redraw.txt" <<'EOF'
command run test buf
key Space
key Home
key C-g
key Escape
text X
key C-x k
EOF
run_core redraw-normal "$TB_DIR/script-redraw.txt" 800 400 dark
run_core redraw-full "$TB_DIR/script-redraw.txt" 800 400 dark --full-redraw
for p in "$TB_DIR"/redraw-normal/steps/step-*.ppm; do
  base=$(basename "$p")
  cmp -s "$p" "$TB_DIR/redraw-full/steps/$base" || {
    echo "test: 201 redraw PPM mismatch $base" >&2
    fail "full-redraw parity $base"
  }
done
must "$TB_DIR/redraw-normal/out" '^info redraw ' 'normal redraw log'
must "$TB_DIR/redraw-full/out" '^info redraw .*full=1 ' 'full redraw log'
must "$TB_DIR/redraw-normal/out" '^info test_buf_close action=close ' 'redraw close log'
must_not "$TB_DIR/redraw-normal/out" 'TB201_SECRET' 'redraw secret'

# =====================================================================
# 5. scale=2 headless Weston parity (logical 800x400 -> PPM 1600x800).
# =====================================================================
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-tb2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$TB_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-tb2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$TB_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
s2_i=0
while [ ! -S "$RUNTIME/wayland-test-tb2" ] && [ "$s2_i" -lt 300 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    cat "$TB_DIR/weston-s2.log" >&2 || true
    fail "scale2 weston exited early"
  }
  sleep 0.02
  s2_i=$((s2_i + 1))
done
[ -S "$RUNTIME/wayland-test-tb2" ] || {
  cat "$TB_DIR/weston-s2.log" >&2 || true
  fail "scale2 weston socket missing"
}
TB_DISPLAY=wayland-test-tb2 run_core scale2 "$TB_DIR/script-palette.txt" 800 400 dark
node "$HELPER" val-palette "$TB_DIR/scale2/out" "$TB_DIR/scale2/steps" scale2 800 400
must "$TB_DIR/scale2/out" '^info viewport .* scale=2 ' 'scale2 viewport log'
must "$TB_DIR/scale2/out" '^info test_buf_geometry .*scale=2 ' 'scale2 geometry log'
must_not "$TB_DIR/scale2/out" 'TB201_SECRET' 'scale2 secret'

# =====================================================================
# 6. Service builtin lifecycle: open/reuse/split-less click/bury/close/ring.
# =====================================================================
start_svc main
printf 'command run test buf\nkey C-x k\n' >"$TB_DIR/probe-svc.txt"
run_svc_host probe-svc "$TB_DIR/probe-svc.txt" 800 400 dark
cp "$TB_DIR/probe-svc/out" "$TB_DIR/probe-svc.out"
node "$HELPER" gen-svc-main "$TB_DIR/probe-svc.out" \
  "$TB_DIR/script-svc-main.txt" "$TB_DIR/svc-main-steps.json"
run_svc_host svc-main "$TB_DIR/script-svc-main.txt" 800 400 dark
node "$HELPER" val-svc-main "$TB_DIR/svc-main/out" \
  "$TB_DIR/svc-main/steps" "$TB_DIR/svc-main-steps.json"
must "$TB_DIR/svc-main/out" 'info host_modeline surface=testbuf .*label="Test Buf"' 'service modeline title'
must "$TB_DIR/svc-main/out" 'info host_command kind=execute command="test buf" source=pointer context=service ok=1' 'service click test buf command'
must "$TB_DIR/svc-main/out" 'info test_buf_open ok=1 active=1 .*refreshed=1' 'service reuse singleton'
must "$TB_DIR/svc-main/out" 'info test_buf_close action=bury' 'service bury'
must "$TB_DIR/svc-main/out" 'info test_buf_close action=close' 'service close'
must "$TB_DIR/svc-main/out" 'info host_command kind=execute command="buffers" source=pointer context=service ok=1' 'service buffers click'
must_not "$TB_DIR/svc-main/out" 'TB201_SECRET' 'service main secret'
must_not "$TB_DIR/svc-main/out" '^info service_response .*ok=0' 'service main error'

# =====================================================================
# 7. Service split: shared move toggle across panes + resize clone.
# =====================================================================
stop_svc
start_svc splitprobe
cat >"$TB_DIR/probe-split.txt" <<'EOF'
command run test buf
command run split
command run test buf
command run pane next
command run test buf
EOF
run_svc_host probe-split "$TB_DIR/probe-split.txt" 800 400 dark
cp "$TB_DIR/probe-split/out" "$TB_DIR/probe-split.out"
stop_svc
start_svc split
node "$HELPER" gen-svc-split "$TB_DIR/probe-split.out" \
  "$TB_DIR/script-svc-split.txt" "$TB_DIR/svc-split-steps.json"
run_svc_host svc-split "$TB_DIR/script-svc-split.txt" 800 400 dark
node "$HELPER" val-svc-split "$TB_DIR/svc-split/out" \
  "$TB_DIR/svc-split/steps" "$TB_DIR/svc-split-steps.json" "$TB_DIR/probe-split.out"
must "$TB_DIR/svc-split/out" 'info test_buf_move .*panes=2' 'split shared move panes'
must "$TB_DIR/svc-split/out" 'info test_buf_scroll action=scroll pane=pane-0' 'split pane0 scroll'
must "$TB_DIR/svc-split/out" 'info test_buf_scroll action=scroll pane=pane-1' 'split pane1 scroll'
must "$TB_DIR/svc-split/out" 'info host_modeline surface=testbuf pane=pane-0' 'split modeline pane0'
must "$TB_DIR/svc-split/out" 'info host_modeline surface=testbuf pane=pane-1' 'split modeline pane1'
must_not "$TB_DIR/svc-split/out" 'TB201_SECRET' 'split secret'

# clone view-state resize across split (new pane starts from cloning pane size)
stop_svc
start_svc clone
node "$HELPER" gen-svc-clone "$TB_DIR/probe-svc.out" \
  "$TB_DIR/script-svc-clone.txt" "$TB_DIR/svc-clone-steps.json"
run_svc_host svc-clone "$TB_DIR/script-svc-clone.txt" 800 400 dark
node "$HELPER" val-svc-clone "$TB_DIR/svc-clone/out" \
  "$TB_DIR/svc-clone/steps" "$TB_DIR/svc-clone-steps.json"
must "$TB_DIR/svc-clone/out" 'info test_buf_status active=1 pane=pane-1 .*resizes=2' 'clone resizes count'
must "$TB_DIR/svc-clone/out" 'info window_request .*op=pane .*"action":"split"' 'clone split request'
must_not "$TB_DIR/svc-clone/out" 'TB201_SECRET' 'clone secret'

# =====================================================================
# 8. Direct service `builtin surface:"test-buf"` + reconnect persistence.
# =====================================================================
stop_svc
start_svc direct
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"builtin","surface":"test-buf"}}\n' \
  >"$TB_DIR/direct-open.jsonl"
node "$AGENT_CLI" --socket "$SVC_SOCK" --token-file "$SVC_TOKEN" \
  --role edit --session ses_tb201_direct <"$TB_DIR/direct-open.jsonl" \
  >"$TB_DIR/direct-open.out" 2>"$TB_DIR/direct-open.err"
grep -q '"ok":true' "$TB_DIR/direct-open.out" || {
  cat "$TB_DIR/direct-open.out" "$TB_DIR/direct-open.err" >&2 || true
  fail "direct service builtin open failed"
}
printf 'command run test buf\nkey Escape\nkey C-g\nkey q\ncommand run test buf\nkey C-x C-b\ncommand run test buf\n' >"$TB_DIR/script-direct1.txt"
run_svc_host direct1 "$TB_DIR/script-direct1.txt" 800 400 dark
node "$HELPER" val-direct "$TB_DIR/direct1/out" "$TB_DIR/direct1/steps"
must "$TB_DIR/direct1/out" 'info test_buf_open ok=1 active=1 .*refreshed=1' 'direct reuse open'
must "$TB_DIR/direct1/out" 'active_title="Test Buf"' 'direct active title step'
must "$TB_DIR/direct1/out" 'info test_buf_close action=bury' 'direct bury'
must "$TB_DIR/direct1/out" 'info test_buf_open ok=1 active=1 .*refreshed=1' 'direct reuse after bury'
# reconnect new host on same service: service builtin record persists (identity)
printf 'command run test buf\nkey C-x k\ncommand run test buf\n' >"$TB_DIR/script-direct2.txt"
run_svc_host direct2 "$TB_DIR/script-direct2.txt" 800 400 dark
must "$TB_DIR/direct2/out" 'info test_buf_open ok=1 active=1 .*refreshed=1' 'direct reconnect reuse'
must "$TB_DIR/direct2/out" 'info test_buf_close action=close' 'direct close'
must "$TB_DIR/direct2/out" 'info test_buf_open ok=1 active=1 .*refreshed=0' 'direct recreate after close'
must_not "$TB_DIR/direct2/out" 'TB201_SECRET' 'direct secret'
stop_svc

# =====================================================================
# 9. Shared host-rendered builtin scrollbar gap (About/Options core+service).
# =====================================================================
cat >"$TB_DIR/script-about-sb-core.txt" <<'EOF'
key C-h a
click-at 793 379
key Down
EOF
run_core about-sb-core "$TB_DIR/script-about-sb-core.txt" 800 400 dark
must "$TB_DIR/about-sb-core/out" 'info host_scrollbar action=line-down source=pointer axis=y target=builtin pane= .*pos=1 old=0 max=11 moved=1' 'core About scrollbar line-down'
must "$TB_DIR/about-sb-core/out" 'info about_scroll action=scroll delta=1 lines=30 scroll=1 old_scroll=0 rows=19 max_scroll=11 moved=1 source=pointer' 'core About scrollbar sync'
must "$TB_DIR/about-sb-core/out" 'info about_scroll action=scroll delta=1 lines=30 scroll=2 old_scroll=1 rows=19 max_scroll=11 moved=1 source=key' 'core About key sync'
must_not "$TB_DIR/about-sb-core/out" 'TB201_SECRET' 'core About scrollbar secret'

stop_svc
start_svc builtin-sb
cat >"$TB_DIR/script-builtin-sb.txt" <<'EOF'
key C-h a
click-at 782 379
key Down
key C-x k
EOF
run_svc_host builtin-sb "$TB_DIR/script-builtin-sb.txt" 800 400 dark
must "$TB_DIR/builtin-sb/out" 'info host_scrollbar action=line-down source=pointer axis=y target=builtin pane=pane-0 .*moved=1' 'service About scrollbar line-down'
must "$TB_DIR/builtin-sb/out" 'info about_scroll action=scroll delta=1 lines=31 scroll=1 old_scroll=0 rows=19 max_scroll=12 moved=1 source=pointer' 'service About scrollbar sync'
must "$TB_DIR/builtin-sb/out" 'info about_scroll action=scroll delta=1 lines=31 scroll=2 old_scroll=1 rows=19 max_scroll=12 moved=1 source=key' 'service About key sync'
must_not "$TB_DIR/builtin-sb/out" 'TB201_SECRET' 'service builtin scrollbar secret'
stop_svc

echo "test: PASS 202 test-buf rich native Test Buf"
