// Electron wrapper that boots the unmodified Electron Bred app, runs one oracle
// scenario via the real renderer/main IPC path, and writes a sanitized result.
//
// The wrapper is copied into a temporary app directory by run.mjs. Electron
// treats that directory as the app path, so the wrapper sets the real Trich
// checkout as the app path before importing js/main.mjs (which is otherwise
// untouched).

import { app } from 'electron'
import Fs from 'node:fs'
import Path from 'node:path'
import Url from 'node:url'

const root = process.env.TRICH_ORACLE_ROOT
const workspace = process.env.TRICH_ORACLE_WORKSPACE
const resultFile = process.env.TRICH_ORACLE_RESULT
const scenarioFile = process.env.TRICH_ORACLE_SCENARIO_JSON
const profile = process.env.TRICH_ORACLE_PROFILE || 'Oracle'
const timeoutMs = Number(process.env.TRICH_ORACLE_TIMEOUT_MS || 30000)
const haveTags = process.env.TRICH_ORACLE_HAVE_TAGS == '1'
const scenario = JSON.parse(Fs.readFileSync(scenarioFile, 'utf8'))

let win, finished

function sleep
(ms) {
  return new Promise(r => setTimeout(r, ms))
}

function log
(msg) {
  process.stderr.write('trich-oracle: ' + msg + '\n')
}

function writeResult
(obj) {
  Fs.writeFileSync(resultFile, JSON.stringify(obj, null, 2) + '\n')
}

function fail
(err) {
  if (finished)
    return
  finished = 1
  log(err?.stack || String(err))
  try {
    writeResult({ error: String(err?.message || err) })
  }
  catch (err2) {
    log('writeResult failed: ' + err2.message)
  }
  app.exit(1)
}

function succeed
(result) {
  if (finished)
    return
  finished = 1
  try {
    writeResult(result)
  }
  catch (err) {
    log('writeResult failed: ' + err.message)
    app.exit(1)
    return
  }
  app.exit(0)
}

process.on('uncaughtException', err => fail(err))
process.on('unhandledRejection', err => fail(err))

app.setAppPath(root)

// Electron flags (headless ozone, no-sandbox, ...) are parsed before this
// script runs. Trich's own Commander parser sees only the flags it knows.
process.argv = [ process.argv[0],
                 root,
                 '--profile', profile,
                 '--skip-init',
                 '--backend', 'codemirror',
                 '--bounds', '0,0,1200,800' ]

function inRenderer
(fn, ...args) {
  let src, label, ms

  src = '(' + fn.toString() + ').apply(null, ' + JSON.stringify(args) + ')'
  label = (fn.name || 'anonymous') + (args.length ? ' ' + JSON.stringify(args).slice(0, 160) : '')
  ms = Math.max(1000, Math.min(4000, timeoutMs))
  return new Promise((resolve, reject) => {
    let done, timer

    done = 0
    timer = setTimeout(() => {
                         if (done)
                           return
                         done = 1
                         reject(new Error('executeJavaScript timeout after ' + ms + 'ms: ' + label))
                       }, ms)
    Promise.resolve(win.webContents.executeJavaScript(src, true))
      .then(v => {
              if (done)
                return
              done = 1
              clearTimeout(timer)
              resolve(v)
            },
            err => {
              if (done)
                return
              done = 1
              clearTimeout(timer)
              reject(err)
            })
  })
}

function parseKeys
(text) {
  let tokens, out

  tokens = String(text || '').trim().split(/\s+/).filter(t => t.length)
  out = []
  tokens.forEach(token => {
                     let k, ctrl, alt

                     k = token
                     ctrl = 0
                     alt = 0
                     while (k.startsWith('C-') && (k.length > 2)) {
                       ctrl = 1
                       k = k.slice(2)
                     }
                     while (k.startsWith('A-') && (k.length > 2)) {
                       alt = 1
                       k = k.slice(2)
                     }
                     out.push({ key: k, code: keyCode(k), ctrlKey: ctrl, altKey: alt })
                   })
  return out
}

function keyCode
(key) {
  if (/^[a-zA-Z]$/.test(key))
    return 'Key' + key.toUpperCase()
  if (/^[0-9]$/.test(key))
    return 'Digit' + key
  if (key == ' ')
    return 'Space'
  return key
}

function typeKeys
(text) {
  let out

  out = []
  for (let ch of String(text || '')) {
    if (ch == '\n')
      out.push({ key: 'Enter', code: 'Enter', ctrlKey: 0, altKey: 0 })
    else if (ch == '\t')
      out.push({ key: 'Tab', code: 'Tab', ctrlKey: 0, altKey: 0 })
    else if (ch != '\r')
      out.push({ key: ch, code: keyCode(ch), ctrlKey: 0, altKey: 0 })
  }
  return out
}

// Self-contained renderer helpers. Each is stringified and evaluated in the
// page, so it must not reference anything from this module.

function sendKeys
(seq) {
  let handler, ev

  for (let spec of seq) {
    ev = new globalThis.KeyboardEvent('keydown',
                                      { key: spec.key,
                                        code: spec.code,
                                        ctrlKey: !!spec.ctrlKey,
                                        altKey: !!spec.altKey,
                                        bubbles: true,
                                        cancelable: true })
    handler = globalThis.onkeydown
    if (handler)
      handler.call(globalThis, ev)
  }
  return 1
}

function runCommand
(name) {
  let b, p

  b = globalThis.trich
  p = b.Pane.current()
  b.Cmd.run(name, p?.buf, 1, undefined)
  return 1
}

function openPath
(abs) {
  globalThis.trich.Pane.open(abs, 1, () => {})
  return 1
}

function rendererReady
(opts) {
  let b, msgs, ready, backend, core, tags

  b = globalThis.trich
  if ((b == null) || (b.Mess == null) || (b.Ed == null) || (b.Win == null) || (b.Pane == null))
    return '{"ok":0}'
  msgs = b.Mess.messages()
  ready = !!msgs.find(m => m.text == 'Ready!')
  backend = !!b.Ed.Backend
  core = !!(b.Ext?.get?.('core'))
  if (opts.haveTags)
    tags = !!(b.Ed.ctags && (b.Ed.ctags.length > 0))
  else
    tags = msgs.some(m => (m.text || '').startsWith('Failed to load TAGS'))
  return JSON.stringify({ ok: ready && backend && core && tags ? 1 : 0,
                          ready,
                          backend,
                          core,
                          tags,
                          doc: globalThis.document.readyState })
}

function messageCount
() {
  return globalThis.trich?.Mess?.messages()?.length ?? -1
}

function settleFrame
() {
  return new Promise(r => {
    if (globalThis.requestAnimationFrame)
      globalThis.requestAnimationFrame(() => setTimeout(() => r(1), 0))
    else
      setTimeout(() => r(1), 0)
  })
}

function probeBuffer
(cond) {
  let b, p, buf, v, got, ok

  b = globalThis.trich
  p = b.Pane?.current?.()
  buf = p?.buf
  v = p?.view
  got = { path: buf?.path ?? null,
          name: buf?.name ?? null,
          mode: buf?.mode?.key ?? null,
          modified: buf?.modified ?? null,
          hasEd: !!v?.ed,
          ready: v?.ed ? (v.ready ? 1 : 0) : null,
          text: null }
  ok = !!buf
  if (cond.path != undefined) {
    let want, have

    want = String(cond.path).replace(/\/+$/, '')
    have = String(buf?.path || '').replace(/\/+$/, '')
    if (want != have)
      ok = 0
  }
  if ((cond.name != undefined) && (buf?.name != cond.name))
    ok = 0
  if ((cond.mode != undefined) && (buf?.mode?.key != cond.mode))
    ok = 0
  if ((cond.modified != undefined) && (buf?.modified != cond.modified))
    ok = 0
  if (cond.hasEd != undefined) {
    if (!!v?.ed != !!cond.hasEd)
      ok = 0
  }
  if (cond.ready != undefined) {
    let ready

    ready = v?.ed ? (v.ready ? 1 : 0) : 1
    if (ready != (cond.ready ? 1 : 0))
      ok = 0
  }
  if (cond.text != undefined) {
    let vv, text

    vv = buf?.views?.find(v2 => v2.ed)
    text = null
    if (vv)
      try {
        text = vv.ed.state.doc.toString()
      }
      catch {
      }
    got.text = text
    if (text != cond.text)
      ok = 0
  }
  return JSON.stringify({ ok: ok ? 1 : 0, got })
}

function probePrompt
(cond) {
  let b, p, sel, name, ok

  b = globalThis.trich
  p = b.Pane?.current?.()
  sel = globalThis.document.querySelector('.trich-open-under-f.selected')
  name = sel?.dataset?.name ?? null
  ok = !!(p && (p.buf?.mode?.key == 'open') && name && ((cond.name == undefined) || (name == cond.name)))
  return JSON.stringify({ ok: ok ? 1 : 0,
                          got: { bufferMode: p?.buf?.mode?.key ?? null,
                                 selected: name } })
}

function probeEcho
(cond) {
  let echo, ok

  echo = globalThis.trich.Win.current()?.echo?.innerText ?? ''
  ok = 1
  if (cond.equals != undefined)
    ok = echo == cond.equals
  if (cond.contains != undefined)
    ok = ok && echo.includes(cond.contains)
  return JSON.stringify({ ok: ok ? 1 : 0, got: echo })
}

function captureState
() {
  let b, win, p, area, tab

  b = globalThis.trich
  win = b.Win.current()
  area = win.main
  tab = b.Tab.current(area)
  p = b.Pane.current()

  function bufInfo
  (buf) {
    let v, text, hasEd

    v = buf?.views?.find(v2 => v2.ed)
    hasEd = !!v
    text = null
    if (v)
      try {
        text = v.ed.state.doc.toString()
      }
      catch {
      }
    return { name: buf?.name ?? null,
             mode: buf?.mode?.key ?? null,
             dir: buf?.dir ?? null,
             file: buf?.file ?? null,
             path: buf?.path ?? null,
             modified: buf?.modified ?? null,
             fileType: buf?.fileType ?? null,
             text }
  }

  function pointInfo
  (view) {
    let state, head, line

    if (view?.ed?.state) {
      state = view.ed.state
      head = state.selection.main.head
      line = state.doc.lineAt(head)
      return { line: line.number,
               col: (head - line.from) + 1,
               offset: head,
               lineText: line.text }
    }
    return null
  }

  function layoutFrame
  (label, fr) {
    let cls

    cls = fr.el.classList
    return { label,
             width: Number(fr.el.dataset.width),
             current: cls.contains('current') ? 1 : 0,
             retracted: cls.contains('retracted') ? 1 : 0,
             panes: fr.panes.map(pa => {
                                   return { buffer: pa.buf?.name ?? null,
                                            mode: pa.buf?.mode?.key ?? null,
                                            dir: pa.dir ?? null,
                                            path: pa.buf?.path ?? null,
                                            modified: pa.buf?.modified ?? null }
                                 }) }
  }

  let dirSelected, search, searchEcho, buffers, layout

  dirSelected = null
  if (p?.buf?.mode?.key == 'dir')
    try {
      dirSelected = p.buf.vars('dir').current?.dataset?.name || null
    }
    catch {
    }

  search = null
  searchEcho = globalThis.document.querySelector('.trich-search-w .mini-echo')
  if (searchEcho)
    search = { needle: searchEcho.innerText,
               failed: searchEcho.classList.contains('mini-search-fail') ? 1 : 0 }

  buffers = b.Buf.shared().buffers.filter(x => x?.name).map(bufInfo)
  buffers.sort((a, c) => (String(a.name) + '\0' + String(a.mode)).localeCompare(String(c.name) + '\0' + String(c.mode)))

  layout = []
  if (tab) {
    layout.push(layoutFrame('left', tab.frameLeft))
    layout.push(layoutFrame('main', tab.frame1))
    tab.framesRight.forEach((fr, i) => layout.push(layoutFrame('right' + i, fr)))
  }

  return JSON.stringify({
    cwd: { dirname: b.Loc.iwd().dirname,
           path: b.Loc.iwd().path },
    current: { buffer: bufInfo(p?.buf),
               dir: p?.dir ?? null,
               point: pointInfo(p?.view),
               dirSelected },
    buffers,
    layout,
    echo: win.echo?.innerText ?? '',
    search
  })
}

function buildFrameText
() {
  let b, win, tab, lines

  b = globalThis.trich
  win = b.Win.current()
  tab = b.Tab.current(win.main)
  lines = []

  lines.push('== top ==')
  lines.push('echo: ' + (win.echo?.innerText || ''))
  {
    let searchEcho

    searchEcho = globalThis.document.querySelector('.trich-search-w .mini-echo')
    if (searchEcho)
      lines.push('search: ' + searchEcho.innerText + (searchEcho.classList.contains('mini-search-fail') ? ' (no match)' : ''))
  }
  lines.push('== tab ==')
  lines.push('name: ' + (tab?.name ?? ''))

  function frameText
  (label, fr) {
    let el, cls

    if (!fr)
      return
    el = fr.el
    cls = el.classList
    lines.push('== frame ' + label +
               ' (width=' + (el.dataset.width ?? '') +
               (cls.contains('current') ? ', current' : '') +
               (cls.contains('retracted') ? ', retracted' : '') + ') ==')
    for (let pa of fr.panes) {
      let buf, mode, name, modified, v

      buf = pa.buf
      mode = buf?.mode?.key ?? ''
      name = buf?.name ?? ''
      modified = buf?.modified ? 1 : 0
      v = pa.view
      lines.push('pane buffer=' + (name || '<empty>') +
                 ' mode=' + (mode || '<empty>') +
                 ' modified=' + modified)
      if (v?.ed) {
        let text

        text = v.ed.contentDOM.innerText.replace(/\r\n/g, '\n')
        if (text.length)
          text.split('\n').forEach(l => lines.push('| ' + l))
        else
          lines.push('| <empty>')
      }
      else if (mode == 'dir') {
        let names, current

        names = [ ...pa.ele.querySelectorAll('.dir-name') ].map(e => e.dataset.name || e.innerText)
        lines.push('dir: ' + names.join(' '))
        current = ''
        try {
          current = buf?.vars?.('dir')?.current?.dataset?.name || ''
        }
        catch {
        }
        if (current)
          lines.push('selected: ' + current)
      }
      else if (mode == 'messages')
        lines.push('<messages omitted>')
      else {
        let text

        text = (pa.ele?.innerText || '').replace(/\r\n/g, '\n').replace(/[ \t]+$/gm, '').trim()
        if (text.length)
          text.split('\n').forEach(l => lines.push('| ' + l))
        else
          lines.push('| <empty>')
      }
    }
  }

  frameText('left', tab?.frameLeft)
  frameText('main', tab?.frame1)
  ;(tab?.framesRight || []).forEach((fr, i) => frameText('right' + i, fr))
  return lines.join('\n') + '\n'
}

function sanitize
(value) {
  let pairs

  pairs = [ [ workspace, '<WORKSPACE>' ],
            [ process.env.TRICH_ORACLE_HOME, '<HOME>' ],
            [ process.env.TRICH_ORACLE_CONFIG, '<CONFIG>' ],
            [ process.env.TRICH_ORACLE_RUN, '<RUN>' ],
            [ process.env.TRICH_ORACLE_TEMP, '<TMP>' ],
            [ root, '<REPO>' ] ]
    .filter(pair => pair[0] && (pair[0].length > 1))
    .sort((a, b) => b[0].length - a[0].length)

  function str
  (s) {
    let out

    out = s.replace(/\r\n/g, '\n')
    pairs.forEach(([from, to]) => out = out.split(from).join(to))
    return out
  }

  function walk
  (v) {
    if (typeof v == 'string')
      return str(v)
    if (Array.isArray(v))
      return v.map(walk)
    if (v && (typeof v == 'object')) {
      let out

      out = {}
      Object.keys(v).forEach(k => out[ k ] = walk(v[ k ]))
      return out
    }
    return v
  }

  return walk(value)
}

function readFiles
() {
  let names, out

  names = [ ...new Set([ ...(scenario.collect || []), ...Object.keys(scenario.files || {}) ]) ].sort()
  out = {}
  names.forEach(rel => {
                 let abs, stat

                 abs = Path.resolve(workspace, rel)
                 try {
                   stat = Fs.statSync(abs)
                   out[ rel ] = stat.isFile() ? Fs.readFileSync(abs, 'utf8') : null
                 }
                 catch {
                   out[ rel ] = null
                 }
               })
  return out
}

function checkExpect
(expect, result) {
  let state

  if (!expect)
    return

  function same
  (a, b) {
    return JSON.stringify(a) == JSON.stringify(b)
  }

  function check
  (label, got, want) {
    if (same(got, want) == 0)
      throw new Error('expect ' + label + ': got ' + JSON.stringify(got) + ' want ' + JSON.stringify(want))
  }

  state = result.state
  if (expect.current)
    Object.keys(expect.current).forEach(k => check('current.' + k, state.current.buffer?.[k], expect.current[ k ]))
  if (expect.point)
    Object.keys(expect.point).forEach(k => check('point.' + k, state.current.point?.[k], expect.point[ k ]))
  if (expect.echo != undefined)
    check('echo', state.echo, expect.echo)
  if (expect.search)
    Object.keys(expect.search).forEach(k => check('search.' + k, state.search?.[k], expect.search[ k ]))
  if (expect.files)
    Object.keys(expect.files).forEach(rel => check('files.' + rel, state.files?.[rel], expect.files[ rel ]))
}

async function waitStartup
() {
  let started, lastCount, quietSince, res, quietStart

  started = Date.now()
  while ((Date.now() - started) < timeoutMs) {
    res = JSON.parse(await inRenderer(rendererReady, { haveTags }))
    if (res.ok)
      break
    await sleep(50)
  }
  if ((Date.now() - started) >= timeoutMs)
    throw new Error('startup timeout: ' + JSON.stringify(res))
  log('startup ready ' + JSON.stringify(res))

  // Let the deferred startup imports/extensions settle so no late Message.yell
  // overwrites the echo after the scenario begins.
  lastCount = -1
  quietSince = Date.now()
  quietStart = quietSince
  while (((Date.now() - quietSince) < 150) && ((Date.now() - quietStart) < 3000)) {
    let count

    count = await inRenderer(messageCount)
    if (count != lastCount) {
      log('message count ' + lastCount + ' -> ' + count)
      lastCount = count
      quietSince = Date.now()
    }
    await sleep(25)
  }
  await inRenderer(settleFrame)
  log('startup settled bounds=' + JSON.stringify(win.getContentBounds()) +
      ' view=' + await inRenderer(() => JSON.stringify({ iw: globalThis.innerWidth,
                                                         ih: globalThis.innerHeight,
                                                         vis: globalThis.document.visibilityState })))
}

async function waitStep
(cond, stepIndex) {
  let kind, started, limit

  kind = cond.wait
  limit = cond.timeout || 5000
  started = Date.now()

  if (kind == 'file')
    return await waitFile(cond, limit)

  while ((Date.now() - started) < limit) {
    let res

    if (kind == 'buffer') {
      let c

      c = { ...cond }
      delete c.wait
      delete c.timeout
      if (c.path != undefined)
        c.path = Path.isAbsolute(c.path) ? c.path : Path.resolve(workspace, c.path)
      log('probe buffer ' + JSON.stringify(c))
      res = JSON.parse(await inRenderer(probeBuffer, c))
    }
    else if (kind == 'prompt') {
      let c

      c = { ...cond }
      delete c.wait
      delete c.timeout
      res = JSON.parse(await inRenderer(probePrompt, c))
    }
    else if (kind == 'echo') {
      let c

      c = { ...cond }
      delete c.wait
      delete c.timeout
      res = JSON.parse(await inRenderer(probeEcho, c))
    }
    else
      throw new Error('step ' + (stepIndex + 1) + ': unknown wait: ' + kind)

    log('probe result ' + JSON.stringify(res))
    if (res.ok)
      return
    await sleep(25)
  }
  throw new Error('step ' + (stepIndex + 1) + ': wait timeout: ' + JSON.stringify(cond))
}

async function waitFile
(cond, limit) {
  let abs, started

  abs = Path.resolve(workspace, cond.path)
  started = Date.now()
  while ((Date.now() - started) < limit) {
    let text

    text = Fs.existsSync(abs) ? Fs.readFileSync(abs, 'utf8') : null
    if (text == cond.text)
      return
    await sleep(25)
  }
  throw new Error('file wait timeout: ' + cond.path)
}

async function runScenario
() {
  let files, frameText, raw, result, state

  await waitStartup()
  log('running ' + scenario.name)
  for (let i = 0; i < (scenario.steps || []).length; i++) {
    let step

    step = scenario.steps[ i ]
    log('step ' + (i + 1) + ' ' + JSON.stringify(step))
    if (step.wait)
      await waitStep(step, i)
    else if (step.event == 'key')
      await inRenderer(sendKeys, parseKeys(step.keys))
    else if (step.event == 'type') {
      // Send one key at a time so async prompt refreshes (e.g. the open-file
      // directory listing) can settle between characters instead of racing.
      for (let key of typeKeys(step.text)) {
        await inRenderer(sendKeys, [ key ])
        await sleep(step.keyDelay ?? 20)
      }
    }
    else if (step.event == 'command')
      await inRenderer(runCommand, step.name)
    else if (step.event == 'open') {
      let abs

      abs = Path.isAbsolute(step.path) ? step.path : Path.resolve(workspace, step.path)
      await inRenderer(openPath, abs)
    }
    else
      throw new Error('step ' + (i + 1) + ': unknown event: ' + JSON.stringify(step))
    await sleep(25)
  }

  await sleep(50)
  raw = JSON.parse(await inRenderer(captureState))
  raw.files = readFiles()
  state = sanitize(raw)
  frameText = sanitize(await inRenderer(buildFrameText))
  result = { scenario: scenario.name,
             state,
             frameText }
  checkExpect(scenario.expect, result)
  return result
}

function onWindow
(w) {
  w.webContents.on('console-message', ev => {
    let lvl, msg, names

    names = [ 'verbose', 'info', 'warning', 'error' ]
    lvl = ev?.level
    if (typeof lvl == 'number')
      lvl = names[ lvl ] || String(lvl)
    msg = ev?.message ?? ''
    if ((lvl == 'error') || (lvl == 'warning'))
      log('renderer ' + lvl + ': ' + String(msg).slice(0, 2000))
  })
  w.webContents.on('render-process-gone', (ev, details) => fail(new Error('renderer gone: ' + JSON.stringify(details))))
  w.webContents.on('did-fail-load', (ev, code, desc) => fail(new Error('did-fail-load: ' + code + ' ' + desc)))
  w.webContents.once('did-finish-load', () => {
    let url

    url = w.webContents.getURL()
    if (url.startsWith('data:'))
      return
    if (win)
      return
    win = w
    log('did-finish-load bounds=' + JSON.stringify(w.getContentBounds()))
    if (w.isVisible() == 0)
      w.show()
    runScenario().then(succeed, fail)
  })
}

app.on('browser-window-created', (e, w) => {
                                       onWindow(w)
                                     })

try {
  await import(Url.pathToFileURL(Path.join(root, 'js', 'main.mjs')).href)
}
catch (err) {
  fail(err)
}
