// Canonical state/frame builders, expectation checks, and the v0 scenario
// runner. Mirrors slice/scenario.c.

import {
  readFileAbs, readFileAbsErr, writeFileAbs, mkdirParentOf, workInit,
  workCleanup, strerror, writeOut, writeErr,
} from './fs.mjs'
import {
  utf8Encode, utf8Decode, utf8NextPos, compareStrBytes, bytesEqual,
  bytesContains,
} from './utf8.mjs'
import {
  sxAtom, sxString, sxList, sxInt, sxAppend, sxAddAtom, sxAddString,
  sxAddInt, sxHead, sxIsAtom, sxIsString, sxIsList, sxClone, printCanonical,
  parseSexprText,
} from './sexpr.mjs'
import { SliceCore, applyEvent, eventFromNode, safeRelPath } from './slice.mjs'

function reportError(file, line, col, code, message) {
  writeErr(file + ':' + line + ':' + col + ': error[' + code + ']: ' + message + '\n')
}

function writeAstFile(path, root) {
  mkdirParentOf(path)
  const w = writeFileAbs(path, utf8Encode(printCanonical(root)))

  return w.ok ? 1 : 0
}

export function astToText(root) {
  return printCanonical(root)
}

// ---------------------------------------------------------------------------
// Canonical state builder

export function buildState(core) {
  const root = sxList()
  const nb = core.buffers.length
  const cur = core.current
  const cols = core.cols
  const rows = core.rows
  const paneH = rows > 1 ? rows - 1 : 1
  const order = []

  for (let i = 0; i < nb; i++)
    order.push(i)
  for (let i = 1; i < order.length; i++) {
    const key = order[i]
    let j = i - 1

    while (j >= 0 && compareStrBytes(core.buffers[order[j]].name,
                                    core.buffers[key].name) > 0) {
      order[j + 1] = order[j]
      j--
    }
    order[j + 1] = key
  }

  sxAddAtom(root, 'state')
  let rec = sxList()

  sxAddAtom(rec, 'version')
  sxAddInt(rec, 0)
  sxAppend(root, rec)

  for (let i = 0; i < order.length; i++) {
    const b = core.buffers[order[i]]

    rec = sxList()
    sxAddAtom(rec, 'buffer')
    sxAddString(rec, b.name)
    let f = sxList()

    sxAddAtom(f, 'id')
    sxAddInt(f, b.id)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'mode')
    sxAddString(f, b.mode)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'modified')
    sxAddInt(f, b.modified ? 1 : 0)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'text')
    sxAddString(f, utf8Decode(b.text))
    sxAppend(rec, f)
    sxAppend(root, rec)
  }

  rec = sxList()
  sxAddAtom(rec, 'tab')
  {
    const f = sxList()

    sxAddAtom(f, 'id')
    sxAddInt(f, 1)
    sxAppend(rec, f)
    const f2 = sxList()

    sxAddAtom(f2, 'active')
    sxAddInt(f2, 1)
    sxAppend(rec, f2)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'pane')
  {
    let f = sxList()

    sxAddAtom(f, 'id')
    sxAddInt(f, 1)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'tab')
    sxAddInt(f, 1)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'buffer')
    if (cur >= 0 && cur < nb)
      sxAddString(f, core.buffers[cur].name)
    else
      sxAddAtom(f, 'none')
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'active')
    sxAddInt(f, 1)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'point')
    const curBuf = core.curBuf()

    sxAddInt(f, curBuf ? curBuf.point : 0)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'mark')
    if (curBuf && curBuf.hasMark)
      sxAddInt(f, curBuf.mark)
    else
      sxAddAtom(f, 'nil')
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'scroll')
    sxAddInt(f, 0)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'rect')
    sxAddInt(f, 0)
    sxAddInt(f, 0)
    sxAddInt(f, cols)
    sxAddInt(f, paneH)
    sxAppend(rec, f)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'prompt')
  {
    let f = sxList()

    sxAddAtom(f, 'id')
    sxAddInt(f, 1)
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'kind')
    sxAddString(f, core.promptActive ? core.promptKind : 'minibuffer')
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'text')
    sxAddString(f, core.promptActive ? core.promptText : '')
    sxAppend(rec, f)
    f = sxList()
    sxAddAtom(f, 'active')
    sxAddInt(f, core.promptActive ? 1 : 0)
    sxAppend(rec, f)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'option')
  sxAddString(rec, 'mode-line')
  sxAddString(rec, '1')
  sxAppend(root, rec)
  rec = sxList()
  sxAddAtom(rec, 'option')
  sxAddString(rec, 'tab-width')
  sxAddString(rec, '4')
  sxAppend(root, rec)

  return root
}

// ---------------------------------------------------------------------------
// Canonical frame builder

function rowBuild(bytes, attr, cols) {
  const textBytes = []
  let count = 0
  let pos = 0

  while (pos < bytes.length && count < cols) {
    const next = utf8NextPos(bytes, bytes.length, pos)

    for (let k = pos; k < next; k++)
      textBytes.push(bytes[k])
    count++
    pos = next
  }
  while (count < cols) {
    textBytes.push(32)
    count++
  }
  let attrs = ''

  for (let i = 0; i < cols; i++)
    attrs += attr
  return { text: utf8Decode(textBytes), attrs: attrs }
}

function lineSlice(bytes, lineIndex) {
  let pos = 0
  let line = 0

  while (pos < bytes.length && line < lineIndex) {
    if (bytes[pos] == 10)
      line++
    pos++
  }
  if (line < lineIndex)
    return []
  let end = pos

  while (end < bytes.length && bytes[end] != 10)
    end++
  return bytes.slice(pos, end)
}

function cursorPosition(core, cols, bufferH) {
  if (core.current < 0 || core.current >= core.buffers.length)
    return [0, 0]
  const b = core.buffers[core.current]
  const len = b.text.length
  let point = b.point > len ? len : b.point
  let line = 0
  let lineStart = 0

  for (let p = 0; p < point; p++) {
    if (b.text[p] == 10) {
      line++
      lineStart = p + 1
    }
  }
  let p = lineStart
  let col = 0

  while (p < point && p < len) {
    p = utf8NextPos(b.text, len, p)
    col++
  }
  let y = line

  if (y >= bufferH)
    y = bufferH - 1
  if (y < 0)
    y = 0
  let x = col

  if (x >= cols)
    x = cols - 1
  if (x < 0)
    x = 0
  return [x, y]
}

export function buildFrame(core) {
  const root = sxList()
  const cols = core.cols
  const rows = core.rows
  const bufferH = rows > 1 ? rows - 1 : 1
  const statusY = rows > 1 ? rows - 1 : 0
  const curBuf = core.curBuf()
  const curName = curBuf ? curBuf.name : ''
  const haveBuf = core.current >= 0 && core.current < core.buffers.length ? 1 : 0
  let hitW = cols < 5 ? cols : 5
  let statusW = cols < 7 ? cols : 7

  if (hitW < 1)
    hitW = 1
  if (statusW < 1)
    statusW = 1
  const cxcy = cursorPosition(core, cols, bufferH)
  const cx = cxcy[0]
  const cy = cxcy[1]

  sxAddAtom(root, 'frame')
  let rec = sxList()

  sxAddAtom(rec, 'version')
  sxAddInt(rec, 0)
  sxAppend(root, rec)
  rec = sxList()
  sxAddAtom(rec, 'frame-id')
  sxAddInt(rec, 0)
  sxAppend(root, rec)
  rec = sxList()
  sxAddAtom(rec, 'size')
  sxAddInt(rec, cols)
  sxAddInt(rec, rows)
  sxAppend(root, rec)
  rec = sxList()
  sxAddAtom(rec, 'cursor')
  sxAddInt(rec, cx)
  sxAddInt(rec, cy)
  sxAppend(root, rec)
  rec = sxList()
  sxAddAtom(rec, 'scroll')
  sxAddInt(rec, 0)
  sxAddInt(rec, 0)
  sxAppend(root, rec)

  const styles = [
    { code: '0', name: 'default', fg: 'default', bg: 'default', flags: '-' },
    { code: '1', name: 'emph', fg: 'emph', bg: 'default', flags: '-' },
    { code: '2', name: 'status', fg: 'default', bg: 'fill', flags: '-' },
  ]

  for (let i = 0; i < styles.length; i++) {
    const s = styles[i]

    rec = sxList()
    sxAddAtom(rec, 'style')
    sxAddAtom(rec, s.code)
    sxAddString(rec, s.name)
    sxAddString(rec, s.fg)
    sxAddString(rec, s.bg)
    sxAddString(rec, s.flags)
    sxAppend(root, rec)
  }

  rec = sxList()
  sxAddAtom(rec, 'layout')
  sxAddAtom(rec, 'pane')
  sxAddInt(rec, 1)
  {
    const r = sxList()

    sxAddAtom(r, 'rect')
    sxAddInt(r, 0)
    sxAddInt(r, 0)
    sxAddInt(r, cols)
    sxAddInt(r, bufferH)
    sxAppend(rec, r)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'layout')
  sxAddAtom(rec, 'status')
  sxAddInt(rec, 0)
  {
    const r = sxList()

    sxAddAtom(r, 'rect')
    sxAddInt(r, 0)
    sxAddInt(r, statusY)
    sxAddInt(r, cols)
    sxAddInt(r, 1)
    sxAppend(rec, r)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'widget')
  sxAddInt(rec, 1)
  sxAddString(rec, haveBuf ? 'buffer:' + curName : 'buffer:empty')
  {
    const r = sxList()

    sxAddAtom(r, 'rect')
    sxAddInt(r, 0)
    sxAddInt(r, 0)
    sxAddInt(r, cols)
    sxAddInt(r, bufferH)
    sxAppend(rec, r)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'widget')
  sxAddInt(rec, 2)
  sxAddString(rec, 'status-line')
  {
    const r = sxList()

    sxAddAtom(r, 'rect')
    sxAddInt(r, 0)
    sxAddInt(r, statusY)
    sxAddInt(r, cols)
    sxAddInt(r, 1)
    sxAppend(rec, r)
  }
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'hit')
  sxAddInt(rec, 1)
  {
    const r = sxList()

    sxAddAtom(r, 'rect')
    sxAddInt(r, 0)
    sxAddInt(r, 0)
    sxAddInt(r, hitW)
    sxAddInt(r, 1)
    sxAppend(rec, r)
  }
  sxAddInt(rec, 1)
  sxAddString(rec, 'place-cursor')
  sxAddString(rec, haveBuf ? curName : '')
  sxAppend(root, rec)

  rec = sxList()
  sxAddAtom(rec, 'hit')
  sxAddInt(rec, 2)
  {
    const r = sxList()

    sxAddAtom(r, 'rect')
    sxAddInt(r, 0)
    sxAddInt(r, statusY)
    sxAddInt(r, statusW)
    sxAddInt(r, 1)
    sxAppend(rec, r)
  }
  sxAddInt(rec, 2)
  sxAddString(rec, 'run')
  sxAddString(rec, 'status')
  sxAppend(root, rec)

  for (let i = 0; i < rows; i++) {
    let row

    if (rows == 1 || i == statusY) {
      let status

      if (core.echo != '')
        status = 'echo: ' + core.echo
      else if (haveBuf)
        status = 'status: ' + curName
      else
        status = 'status: (no buffer)'
      row = rowBuild(utf8Encode(status), '2', cols)
    }
    else {
      let lineBytes = []

      if (haveBuf)
        lineBytes = lineSlice(curBuf.text, i)
      row = rowBuild(lineBytes, '0', cols)
    }
    rec = sxList()
    sxAddAtom(rec, 'row')
    sxAddInt(rec, i)
    sxAddString(rec, row.text)
    sxAddString(rec, row.attrs)
    sxAppend(root, rec)
  }

  return root
}

// ---------------------------------------------------------------------------
// Trace step builder

function valueNode(v) {
  if (v.kind == 'string')
    return sxString(v.s == null ? '' : v.s)
  if (v.kind == 'int')
    return sxInt(v.i)
  return sxAtom(v.s == null ? 'nil' : v.s)
}

function buildStep(seq, eventNode, res) {
  const step = sxList()

  sxAddAtom(step, 'step')
  let node = sxList()

  sxAddAtom(node, 'seq')
  sxAddInt(node, seq)
  sxAppend(step, node)

  node = sxList()
  sxAddAtom(node, 'input')
  if (eventNode != null)
    for (let i = 0; i < eventNode.items.length; i++)
      sxAppend(node, sxClone(eventNode.items[i]))
  sxAppend(step, node)

  node = sxList()
  sxAddAtom(node, 'command')
  sxAddString(node, res.command)
  sxAppend(step, node)

  for (let i = 0; i < res.effects.length; i++) {
    const e = res.effects[i]

    node = sxList()
    sxAddAtom(node, 'effect')
    sxAddString(node, e.name)
    for (let j = 0; j < e.args.length; j++)
      sxAppend(node, valueNode(e.args[j]))
    sxAppend(step, node)
  }
  for (let i = 0; i < res.diffs.length; i++) {
    const d = res.diffs[i]

    node = sxList()
    sxAddAtom(node, 'diff')
    sxAddString(node, d.key)
    sxAppend(node, valueNode(d.oldv))
    sxAppend(node, valueNode(d.newv))
    sxAppend(step, node)
  }
  return step
}

// ---------------------------------------------------------------------------
// Expectation evaluation

function escapePreviewStr(s) {
  let out = ''

  for (const ch of String(s == null ? '' : s)) {
    const cp = ch.codePointAt(0)

    if (ch == '\n')
      out += '\\n'
    else if (ch == '\r')
      out += '\\r'
    else if (ch == '\t')
      out += '\\t'
    else if (cp < 0x20)
      out += '\\u' + cp.toString(16).padStart(4, '0')
    else
      out += ch
  }
  return out
}

function checkPredicate(actualBytes, pred, allowExists, exists) {
  if (pred == null || pred.kind != 'list')
    return { valid: 0, ok: 0, detail: 'predicate must be a list' }
  const kind = sxHead(pred)

  if (kind == null)
    return { valid: 0, ok: 0, detail: 'predicate has no head' }
  if (allowExists && kind == 'exists') {
    if (!exists)
      return { valid: 1, ok: 0, detail: 'file does not exist' }
    return { valid: 1, ok: 1, detail: '' }
  }
  if (kind != 'contains' && kind != 'equals')
    return { valid: 0, ok: 0, detail: 'predicate must be contains or equals' }
  if (pred.items.length != 2 || !sxIsString(pred.items[1]))
    return { valid: 0, ok: 0, detail: 'predicate needs one string argument' }
  const expected = pred.items[1].value
  const expBytes = utf8Encode(expected)
  let ok

  if (kind == 'equals')
    ok = bytesEqual(actualBytes, expBytes) ? 1 : 0
  else
    ok = bytesContains(actualBytes, expBytes)
  if (!ok) {
    const preview = escapePreviewStr(utf8Decode(actualBytes))
    const want = escapePreviewStr(expected)

    return {
      valid: 1, ok: 0,
      detail: kind + ' check failed: expected "' + want + '", got "' + preview + '"',
    }
  }
  return { valid: 1, ok: 1, detail: '' }
}

function evaluateExpectation(core, work, node, file, result) {
  if (node == null || node.kind != 'list') {
    reportError(file, node ? node.line : 1, node ? node.col : 1,
                'REPLAY_EXPECT_FAILED', 'expectation must be a list')
    result.failCount++
    return 0
  }
  const head = sxHead(node)

  if (head == 'buffer') {
    if (node.items.length != 3 || !sxIsString(node.items[1])) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED',
                  'buffer expectation is (buffer "<name>" (contains|equals "<text>"))')
      result.failCount++
      return 0
    }
    const name = node.items[1].value
    let found = 0
    let actual = []

    for (let i = 0; i < core.buffers.length; i++) {
      if (core.buffers[i].name == name) {
        actual = core.buffers[i].text
        found = 1
        break
      }
    }
    if (!found) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED',
                  'buffer "' + name + '" is not open')
      result.failCount++
      return 0
    }
    const chk = checkPredicate(actual, node.items[2], 0, 1)

    if (!chk.valid) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED', chk.detail)
      result.failCount++
      return 0
    }
    if (!chk.ok) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED',
                  'buffer "' + name + '" ' + chk.detail)
      result.failCount++
      return 0
    }
    return 1
  }
  if (head == 'file') {
    if (node.items.length != 3 || !sxIsString(node.items[1]) ||
        !safeRelPath(node.items[1].value)) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED',
                  'file expectation is (file "<path>" (exists|contains|equals ...))')
      result.failCount++
      return 0
    }
    const path = node.items[1].value
    const full = work + '/' + path
    const bytes = readFileAbs(full)
    const exists = bytes != null ? 1 : 0
    const chk = checkPredicate(bytes != null ? bytes : [], node.items[2], 1, exists)

    if (!chk.valid) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED', chk.detail)
      result.failCount++
      return 0
    }
    if (!chk.ok) {
      reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED',
                  'file "' + path + '" ' + chk.detail)
      result.failCount++
      return 0
    }
    return 1
  }
  reportError(file, node.line, node.col, 'REPLAY_EXPECT_FAILED',
              'unknown expectation')
  result.failCount++
  return 0
}

// ---------------------------------------------------------------------------
// Scenario runner

function parseScenarioFile(path) {
  const read = readFileAbsErr(path)

  if (!read.ok)
    return {
      ok: false, error: 'cannot read ' + path + ': ' + strerror(read.errno),
      line: 1, col: 1,
    }
  const text = utf8Decode(read.bytes)
  const parsed = parseSexprText(text)

  if (!parsed.ok)
    return parsed
  return { ok: true, forms: parsed.forms }
}

export function runScenario(opt) {
  const scenarioPath = opt.scenarioPath
  const parsed = parseScenarioFile(scenarioPath)

  if (!parsed.ok) {
    reportError(scenarioPath, parsed.line, parsed.col, 'E_PARSE', parsed.error)
    return 1
  }
  const forms = parsed.forms

  if (forms.length != 1 || forms[0].kind != 'list' ||
      (sxHead(forms[0]) || '') != 'scenario') {
    reportError(scenarioPath, 1, 1, 'E_SCENARIO_SCHEMA',
                'expected one (scenario ...) root')
    return 1
  }
  const root = forms[0]

  if (root.items.length < 3 || !sxIsString(root.items[1]) ||
      !sxIsList(root.items[2]) || root.items[2].items.length != 2 ||
      !sxIsAtom(root.items[2].items[0], 'version') ||
      !sxIsAtom(root.items[2].items[1], '0')) {
    reportError(scenarioPath, root.line, root.col, 'E_SCENARIO_SCHEMA',
                'scenario must start with name and (version 0)')
    return 1
  }
  const name = root.items[1].value
  const w = workInit(opt.workArg)

  if (!w.ok) {
    writeErr('trich-slice: cannot create temp workspace: ' + strerror(w.errno) + '\n')
    return 1
  }
  const work = w.work
  const tempWork = w.temp
  const statePath = opt.stateArg != null ? opt.stateArg :
                    (opt.emitDefaults ? name + '.state' : null)
  const framePath = opt.frameArg != null ? opt.frameArg :
                    (opt.emitDefaults ? name + '.frame' : null)
  const tracePath = opt.traceArg != null ? opt.traceArg :
                    (opt.emitDefaults ? name + '.trace' : null)
  const core = new SliceCore(work)
  const expectNodes = []
  let traceRoot = null
  let seq = 0
  let eventCount = 0
  const result = { failCount: 0 }

  try {
    if (tracePath != null) {
      traceRoot = sxList()
      sxAddAtom(traceRoot, 'trace')
      const v = sxList()

      sxAddAtom(v, 'version')
      sxAddInt(v, 0)
      sxAppend(traceRoot, v)
      const s = sxList()

      sxAddAtom(s, 'scenario')
      sxAddString(s, name)
      sxAppend(traceRoot, s)
    }

    for (let i = 3; i < root.items.length; i++) {
      const rec = root.items[i]
      const head = sxHead(rec)

      if (head == null)
        continue
      if (head == 'description' || head == 'env')
        continue
      if (head == 'fixture') {
        if (rec.items.length != 4 || !sxIsAtom(rec.items[1], 'file') ||
            !sxIsString(rec.items[2]) || !sxIsString(rec.items[3])) {
          reportError(scenarioPath, rec.line, rec.col, 'E_SCENARIO_SCHEMA',
                      'fixture form is (fixture file "<path>" "<content>")')
          return 1
        }
        const rel = rec.items[2].value
        const content = rec.items[3].value

        if (!safeRelPath(rel)) {
          reportError(scenarioPath, rec.items[2].line, rec.items[2].col,
                      'E_SCENARIO_PATH',
                      'fixture path must be relative without ..')
          return 1
        }
        const full = work + '/' + rel
        const wr = writeFileAbs(full, utf8Encode(content))

        if (!wr.ok) {
          reportError(scenarioPath, rec.line, rec.col, 'E_IO',
                      'cannot write fixture file')
          return 1
        }
        continue
      }
      if (head == 'events') {
        for (let j = 1; j < rec.items.length; j++) {
          const evNode = rec.items[j]
          const evParsed = eventFromNode(evNode)

          if (!evParsed.ok) {
            reportError(scenarioPath, evNode.line, evNode.col,
                        'E_SCENARIO_EVENT', evParsed.error)
            return 1
          }
          seq++
          eventCount++
          const res = applyEvent(core, evParsed.event)

          if (!res.ok) {
            reportError(scenarioPath, evNode.line, evNode.col,
                        'REPLAY_EVENT_FAILED', res.error)
            return 1
          }
          if (traceRoot != null)
            sxAppend(traceRoot, buildStep(seq, evNode, res))
          if (core.quit)
            break
        }
        continue
      }
      if (head == 'expect') {
        for (let j = 1; j < rec.items.length; j++) {
          if (expectNodes.length < 128)
            expectNodes.push(rec.items[j])
        }
        continue
      }
    }

    if (tracePath != null && !writeAstFile(tracePath, traceRoot)) {
      reportError(scenarioPath, 1, 1, 'E_IO', 'cannot write trace file')
      return 1
    }
    if (statePath != null && !writeAstFile(statePath, buildState(core))) {
      reportError(scenarioPath, 1, 1, 'E_IO', 'cannot write state file')
      return 1
    }
    if (framePath != null && !writeAstFile(framePath, buildFrame(core))) {
      reportError(scenarioPath, 1, 1, 'E_IO', 'cannot write frame file')
      return 1
    }

    if (expectNodes.length == 0) {
      reportError(scenarioPath, root.line, root.col, 'E_SCENARIO_SCHEMA',
                  'missing expect section')
      return 1
    }
    for (let i = 0; i < expectNodes.length; i++)
      evaluateExpectation(core, work, expectNodes[i], scenarioPath, result)

    if (result.failCount == 0) {
      writeOut('PASS ' + name + ' events=' + eventCount +
               ' expectations=' + expectNodes.length + '\n')
      return 0
    }
    writeErr('FAIL ' + name + ' expectations_failed=' + result.failCount + '\n')
    return 1
  }
  finally {
    workCleanup(work, tempWork)
  }
}
