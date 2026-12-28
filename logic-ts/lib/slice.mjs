// Headless slice editor core: direct port of slice/trich_slice.c.
// Buffer text is stored as byte arrays so point/mark offsets are byte offsets
// identical to the C implementation.

import { readFileAbs, writeFileAbs, strerror } from './fs.mjs'
import {
  utf8Encode, utf8Decode, utf8NextPos, utf8PrevPos, insertBytes,
  deleteBytes,
} from './utf8.mjs'
import { sxHead, sxIsString } from './sexpr.mjs'

function valString(s) {
  return { kind: 'string', s: s == null ? '' : String(s) }
}

function valAtom(s) {
  return { kind: 'atom', s: s == null ? '' : String(s) }
}

function valInt(n) {
  return { kind: 'int', i: n }
}

function valueEqual(a, b) {
  if (a.kind != b.kind)
    return false
  if (a.kind == 'int')
    return a.i == b.i
  return (a.s == null ? '' : a.s) == (b.s == null ? '' : b.s)
}

function truncateBytesStr(str, maxBytes) {
  const bytes = utf8Encode(str)

  if (bytes.length <= maxBytes)
    return String(str)
  return utf8Decode(bytes, 0, maxBytes)
}

function newResult() {
  return { ok: 1, error: '', command: 'none', effects: [], diffs: [] }
}

function setCommand(res, name) {
  res.command = truncateBytesStr(name == null ? '' : String(name), 63)
}

function failResult(res, message) {
  res.ok = 0
  res.error = truncateBytesStr(message == null ? '' : String(message), 255)
}

function addEffect(res, name) {
  if (res.effects.length >= 12)
    return null
  const e = { name: truncateBytesStr(name, 47), args: [] }

  res.effects.push(e)
  return e
}

function effectArg(e, v) {
  if (e != null && e.args.length < 6)
    e.args.push(v)
}

function addDiff(res, key, oldv, newv) {
  if (valueEqual(oldv, newv))
    return
  if (res.diffs.length >= 32)
    return
  res.diffs.push({ key: truncateBytesStr(key, 191), oldv: oldv, newv: newv })
}

// ---------------------------------------------------------------------------
// Path validation

function isAlphaCode(ch) {
  return (ch >= 65 && ch <= 90) || (ch >= 97 && ch <= 122)
}

export function safeRelPath(p) {
  if (typeof p != 'string' || p.length == 0 || p[0] == '/')
    return false
  let s = 0

  while (s < p.length) {
    const seg = s

    while (s < p.length && p[s] != '/')
      s++
    if (s - seg == 2 && p[seg] == '.' && p[seg + 1] == '.')
      return false
    if (s < p.length && p[s] == '/')
      s++
  }
  return true
}

function coreRelPathOk(p) {
  if (typeof p != 'string' || p.length == 0 || p[0] == '/')
    return false
  if (p.length >= 2 && isAlphaCode(p.charCodeAt(0)) && p[1] == ':')
    return false
  return safeRelPath(p)
}

// ---------------------------------------------------------------------------
// Event parser (mirrors scenario.c slice_event_from_node)

export function parseDecimalInt(s) {
  if (typeof s != 'string')
    return null
  let i = 0

  while (i < s.length && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' ||
                          s[i] == '\r' || s[i] == '\v' || s[i] == '\f'))
    i++
  let sign = 1

  if (i < s.length && (s[i] == '+' || s[i] == '-')) {
    if (s[i] == '-')
      sign = -1
    i++
  }
  const digitStart = i

  while (i < s.length && s[i] >= '0' && s[i] <= '9')
    i++
  if (i == digitStart || i != s.length)
    return null
  const n = sign * Number(s.slice(digitStart, i))

  if (!Number.isFinite(n) || n > 9223372036854775807 ||
      n < -9223372036854775808)
    return null
  return n
}

function parseIntNode(node) {
  if (node == null || node.kind != 'atom')
    return null
  const n = parseDecimalInt(node.value)

  if (n == null)
    return null
  // C stores the parsed long in an int.
  return (n | 0)
}

export function eventFromNode(node) {
  if (node == null || node.kind != 'list')
    return { ok: false, error: 'event must be a list' }
  const head = sxHead(node)

  if (head == null)
    return { ok: false, error: 'event list is empty' }
  const items = node.items
  const ev = {
    type: '', s1: null, s2: null, s3: null, s4: null,
    i1: 0, i2: 0, args: [], argc: 0,
  }

  if (head == 'key') {
    if (items.length != 2 || !sxIsString(items[1]))
      return { ok: false, error: 'key form is (key "<seq>")' }
    ev.type = 'key'
    ev.s1 = items[1].value
    return { ok: true, event: ev }
  }
  if (head == 'type') {
    if (items.length != 2 || !sxIsString(items[1]))
      return { ok: false, error: 'type form is (type "<text>")' }
    ev.type = 'type'
    ev.s1 = items[1].value
    return { ok: true, event: ev }
  }
  if (head == 'open') {
    if (items.length != 2 || !sxIsString(items[1]) ||
        !safeRelPath(items[1].value))
      return { ok: false, error: 'open form needs a relative path string' }
    ev.type = 'open'
    ev.s1 = items[1].value
    return { ok: true, event: ev }
  }
  if (head == 'save') {
    if (items.length != 1 && items.length != 2)
      return { ok: false, error: 'save form is (save ["<path>"])' }
    if (items.length == 2 &&
        (!sxIsString(items[1]) || !safeRelPath(items[1].value)))
      return { ok: false, error: 'save path must be a relative path string' }
    ev.type = 'save'
    ev.s1 = items.length == 2 ? items[1].value : null
    return { ok: true, event: ev }
  }
  if (head == 'resize') {
    if (items.length != 3)
      return { ok: false, error: 'resize form is (resize <cols> <rows>)' }
    const i1 = parseIntNode(items[1])
    const i2 = parseIntNode(items[2])

    if (i1 == null || i2 == null || i1 < 1 || i2 < 1)
      return { ok: false, error: 'resize form is (resize <cols> <rows>)' }
    ev.type = 'resize'
    ev.i1 = i1
    ev.i2 = i2
    return { ok: true, event: ev }
  }
  if (head == 'inject') {
    if (items.length < 4 || items[1].kind != 'atom')
      return { ok: false, error: 'inject form is (inject shell|lsp ...)' }
    ev.type = 'inject'
    ev.s1 = items[1].value
    if (ev.s1 == 'shell') {
      if (items.length != 4 || !sxIsString(items[2]) || !sxIsString(items[3]))
        return { ok: false, error: 'inject shell form is (shell "<id>" "<text>")' }
      ev.s2 = items[2].value
      ev.s3 = items[3].value
      return { ok: true, event: ev }
    }
    if (ev.s1 == 'lsp') {
      if (items.length != 5 || !sxIsString(items[2]) ||
          !sxIsString(items[3]) || !sxIsString(items[4]))
        return { ok: false, error: 'inject lsp form is (lsp "<id>" "<method>" "<json>")' }
      ev.s2 = items[2].value
      ev.s3 = items[3].value
      ev.s4 = items[4].value
      return { ok: true, event: ev }
    }
    return { ok: false, error: 'inject kind must be shell or lsp' }
  }
  if (head == 'command') {
    if (items.length < 2 || !sxIsString(items[1]))
      return { ok: false, error: 'command form is (command "<name>" [args...])' }
    ev.type = 'command'
    ev.s1 = items[1].value
    const argc = items.length - 2

    if (argc > 4)
      return { ok: false, error: 'command has too many args (max 4)' }
    ev.argc = argc
    for (let i = 0; i < argc; i++) {
      const a = items[i + 2]

      if (a.kind != 'atom' && a.kind != 'string')
        return { ok: false, error: 'command args must be strings or integers' }
      ev.args.push(a.value)
    }
    return { ok: true, event: ev }
  }
  return { ok: false, error: 'unknown event ' + head }
}

// ---------------------------------------------------------------------------
// Core

function isSpaceChar(ch) {
  return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

function splitTokens(seq) {
  const toks = []
  const s = seq == null ? '' : String(seq)
  let i = 0

  while (i < s.length && toks.length < 8) {
    while (i < s.length && isSpaceChar(s[i]))
      i++
    if (i >= s.length)
      break
    let tok = ''

    while (i < s.length && !isSpaceChar(s[i])) {
      if (tok.length + 1 < 64)
        tok += s[i]
      i++
    }
    toks.push(tok)
  }
  return toks
}

function isPrintableKey(tok) {
  if (tok == null || tok.length != 1)
    return false
  const c = tok.charCodeAt(0)

  return c >= 32 && c < 127
}

export class SliceCore {
  constructor(workRoot) {
    this.workRoot = (workRoot != null && workRoot !== '') ? String(workRoot) : null
    this.buffers = []
    this.current = -1
    this.nextId = 1
    this.cols = 80
    this.rows = 24
    this.echo = ''
    this.promptActive = 0
    this.promptKind = 'minibuffer'
    this.promptText = ''
    this.searchActive = 0
    this.searchFailed = 0
    this.searchOrigin = 0
    this.quit = 0
  }

  curBuf() {
    if (this.current < 0 || this.current >= this.buffers.length)
      return null
    return this.buffers[this.current]
  }

  findBuffer(name) {
    for (let i = 0; i < this.buffers.length; i++)
      if (this.buffers[i].name == name)
        return i
    return -1
  }

  createBuffer(name, bytes) {
    if (this.buffers.length >= 32)
      return null
    const b = {
      name: String(name),
      text: bytes.slice(),
      point: 0,
      hasMark: 0,
      mark: 0,
      modified: 0,
      id: this.nextId++,
      mode: 'text',
      undo: [],
      redo: [],
    }

    this.buffers.push(b)
    return b
  }

  joinPath(rel) {
    if (this.workRoot == null || this.workRoot === '')
      return rel
    return this.workRoot + '/' + rel
  }

  readFileRel(rel) {
    return readFileAbs(this.joinPath(rel))
  }

  writeFileRel(rel, bytes) {
    return writeFileAbs(this.joinPath(rel), bytes)
  }
}

function pushSnapshot(stack, b) {
  if (stack.length >= 256)
    stack.shift()
  stack.push({
    text: b.text.slice(),
    point: b.point,
    modified: b.modified,
    hasMark: b.hasMark,
    mark: b.mark,
  })
}

function pushUndo(b) {
  pushSnapshot(b.undo, b)
  b.redo.length = 0
}

function openInto(core, path, res) {
  if (!coreRelPathOk(path)) {
    failResult(res, 'invalid open path: ' + (path == null ? '(null)' : path))
    return 0
  }
  const hadCurrent = core.curBuf() != null
  const oldcur = hadCurrent ? core.curBuf().name : ''
  const idx = core.findBuffer(path)

  if (idx >= 0) {
    const e = addEffect(res, 'switch-buffer')

    if (e != null)
      effectArg(e, valString(path))
    core.current = idx
  }
  else {
    const text = core.readFileRel(path)

    if (text == null) {
      failResult(res, 'open path ' + path + ' has no file in workspace')
      return 0
    }
    const b = core.createBuffer(path, text)

    if (b == null) {
      failResult(res, 'too many open buffers')
      return 0
    }
    core.current = core.buffers.length - 1
    const e = addEffect(res, 'open-buffer')

    if (e != null)
      effectArg(e, valString(path))
    addDiff(res, 'buffer.' + path + '.exists', valAtom('nil'), valInt(1))
    addDiff(res, 'buffer.' + path + '.text', valAtom('nil'), valString(utf8Decode(b.text)))
    addDiff(res, 'buffer.' + path + '.modified', valAtom('nil'), valInt(0))
    addDiff(res, 'buffer.' + path + '.point', valAtom('nil'), valInt(0))
  }
  if (hadCurrent && oldcur == path)
    ; // same buffer switched: no current-buffer diff
  else if (hadCurrent)
    addDiff(res, 'current-buffer', valString(oldcur), valString(path))
  else
    addDiff(res, 'current-buffer', valAtom('nil'), valString(path))
  core.searchActive = 0
  core.searchFailed = 0
  return 1
}

function saveInto(core, targetArg, res) {
  const b = core.curBuf()

  if (b == null) {
    failResult(res, 'save needs an open buffer')
    return 0
  }
  const target = (targetArg != null && targetArg !== '') ? String(targetArg) : b.name

  if (!coreRelPathOk(target)) {
    failResult(res, 'invalid save path: ' + target)
    return 0
  }
  const oldDisk = core.readFileRel(target)
  const oldModified = b.modified
  const w = core.writeFileRel(target, b.text)

  if (!w.ok) {
    failResult(res, 'cannot write ' + target + ': ' + strerror(w.errno))
    return 0
  }
  const e = addEffect(res, 'save')

  if (e != null) {
    effectArg(e, valString(target))
    effectArg(e, valString(b.name))
  }
  if (oldDisk != null)
    addDiff(res, 'file.' + target + '.text', valString(utf8Decode(oldDisk)), valString(utf8Decode(b.text)))
  else
    addDiff(res, 'file.' + target + '.text', valAtom('nil'), valString(utf8Decode(b.text)))
  addDiff(res, 'buffer.' + b.name + '.modified', valInt(oldModified), valInt(0))
  b.modified = 0
  echoSet(core, 'Saved', res)
  return 1
}

function requireBuffer(core, res) {
  if (core.curBuf() == null) {
    failResult(res, 'event needs an open buffer')
    return 0
  }
  return 1
}

function lineStartPos(b, pos) {
  const len = b.text.length

  if (pos > len)
    pos = len
  if (pos == 0)
    return 0
  let i = pos

  while (i > 0) {
    if (b.text[i - 1] == 10)
      return i
    i--
  }
  return 0
}

function lineEndPos(b, pos) {
  let i = pos
  const len = b.text.length

  if (i > len)
    i = len
  while (i < len && b.text[i] != 10)
    i++
  return i
}

function nextLinePos(b, pos) {
  const len = b.text.length
  const start = lineStartPos(b, pos)
  const end = lineEndPos(b, pos)
  const col = pos - start

  if (end >= len)
    return len
  const nextStart = end + 1
  let nextEnd = nextStart

  while (nextEnd < len && b.text[nextEnd] != 10)
    nextEnd++
  if (nextStart + col > nextEnd)
    return nextEnd
  return nextStart + col
}

function prevLinePos(b, pos) {
  const start = lineStartPos(b, pos)
  const col = pos - start

  if (start == 0)
    return 0
  const prevEnd = start - 1
  const prevStart = lineStartPos(b, prevEnd)
  let target = prevStart + col

  if (target > prevEnd)
    target = prevEnd
  return target
}

function addMoveEffect(res, b, oldp, newp) {
  const e = addEffect(res, 'move-point')

  if (e != null) {
    effectArg(e, valString(b.name))
    effectArg(e, valInt(oldp))
    effectArg(e, valInt(newp))
  }
  addDiff(res, 'buffer.' + b.name + '.point', valInt(oldp), valInt(newp))
}

function moveTo(core, target, res) {
  const b = core.curBuf()
  const oldp = b.point

  if (target > b.text.length)
    target = b.text.length
  b.point = target
  addMoveEffect(res, b, oldp, target)
}

function insertTextCore(core, text, res) {
  const b = core.curBuf()
  const textStr = text == null ? '' : String(text)
  const bytes = utf8Encode(textStr)
  const add = bytes.length
  const oldp = b.point
  const oldmod = b.modified

  if (add == 0) {
    const e = addEffect(res, 'insert')

    if (e != null) {
      effectArg(e, valString(b.name))
      effectArg(e, valInt(oldp))
      effectArg(e, valString(''))
    }
    return
  }
  const oldtext = b.text.slice()

  pushUndo(b)
  b.text = insertBytes(b.text, oldp, bytes)
  b.point = oldp + add
  b.modified = 1
  {
    const e = addEffect(res, 'insert')

    if (e != null) {
      effectArg(e, valString(b.name))
      effectArg(e, valInt(oldp))
      effectArg(e, valString(textStr))
    }
    addDiff(res, 'buffer.' + b.name + '.text', valString(utf8Decode(oldtext)), valString(utf8Decode(b.text)))
    addDiff(res, 'buffer.' + b.name + '.point', valInt(oldp), valInt(b.point))
    addDiff(res, 'buffer.' + b.name + '.modified', valInt(oldmod), valInt(1))
  }
}

function deleteRange(core, start, end, res) {
  const b = core.curBuf()
  const oldp = b.point
  const oldmod = b.modified
  const len = b.text.length

  if (start > len)
    start = len
  if (end > len)
    end = len
  if (end < start)
    end = start
  const removed = b.text.slice(start, end)
  const removedLen = end - start
  const oldtext = b.text.slice()
  const e = addEffect(res, 'delete')

  if (e != null) {
    effectArg(e, valString(b.name))
    effectArg(e, valInt(start))
    effectArg(e, valString(utf8Decode(removed)))
  }
  if (removedLen == 0)
    return
  pushUndo(b)
  b.text = deleteBytes(b.text, start, end)
  if (b.point > end)
    b.point -= removedLen
  else if (b.point > start)
    b.point = start
  b.modified = 1
  addDiff(res, 'buffer.' + b.name + '.text', valString(utf8Decode(oldtext)), valString(utf8Decode(b.text)))
  addDiff(res, 'buffer.' + b.name + '.point', valInt(oldp), valInt(b.point))
  addDiff(res, 'buffer.' + b.name + '.modified', valInt(oldmod), valInt(1))
}

function deleteBackward(core, res) {
  const b = core.curBuf()

  if (b.point == 0) {
    deleteRange(core, 0, 0, res)
    return
  }
  const start = utf8PrevPos(b.text, b.point)

  deleteRange(core, start, b.point, res)
}

function deleteForward(core, res) {
  const b = core.curBuf()
  const end = utf8NextPos(b.text, b.text.length, b.point)

  deleteRange(core, b.point, end, res)
}

function undoOrRedo(core, isRedo, res) {
  const b = core.curBuf()
  const from = isRedo ? b.redo : b.undo
  const to = isRedo ? b.undo : b.redo
  const e = addEffect(res, isRedo ? 'redo' : 'undo')

  if (e != null)
    effectArg(e, valString(b.name))
  if (from.length == 0) {
    const u = addEffect(res, isRedo ? 'no-redo' : 'no-undo')

    if (u != null)
      effectArg(u, valString(b.name))
    return
  }
  const oldtext = b.text.slice()
  const oldp = b.point
  const oldmod = b.modified

  pushSnapshot(to, b)
  const entry = from.pop()

  b.text = entry.text.slice()
  b.point = entry.point
  b.modified = entry.modified
  b.hasMark = entry.hasMark
  b.mark = entry.mark
  addDiff(res, 'buffer.' + b.name + '.text', valString(utf8Decode(oldtext)), valString(utf8Decode(b.text)))
  addDiff(res, 'buffer.' + b.name + '.point', valInt(oldp), valInt(b.point))
  addDiff(res, 'buffer.' + b.name + '.modified', valInt(oldmod), valInt(b.modified))
}

function setMarkCore(core, res) {
  const b = core.curBuf()
  const e = addEffect(res, 'set-mark')

  if (e != null) {
    effectArg(e, valString(b.name))
    effectArg(e, valInt(b.point))
  }
  if (b.hasMark)
    addDiff(res, 'buffer.' + b.name + '.mark', valInt(b.mark), valInt(b.point))
  else
    addDiff(res, 'buffer.' + b.name + '.mark', valAtom('nil'), valInt(b.point))
  b.hasMark = 1
  b.mark = b.point
}

function echoSet(core, value, res) {
  const old = core.echo
  const next = truncateBytesStr(value == null ? '' : String(value), 255)

  core.echo = next
  if (old != next)
    addDiff(res, 'echo', valString(old), valString(next))
}

// Isearch parity with Electron Bred: literal search folds ASCII case and
// never wraps past the buffer end.
function foldByte(b) {
  return b >= 65 && b <= 90 ? b + 32 : b
}

function bytesIndexOfFold(buf, needle, start) {
  if (start < 0)
    start = 0
  if (start > buf.length)
    start = buf.length
  if (needle.length == 0)
    return start
  for (let i = start; i + needle.length <= buf.length; i++) {
    let j = 0
    while (j < needle.length && foldByte(buf[i + j]) == foldByte(needle[j]))
      j++
    if (j == needle.length)
      return i
  }
  return -1
}

function computeSearch(core) {
  const b = core.curBuf()

  if (b == null)
    return
  const needle = utf8Encode(core.promptText)

  if (needle.length == 0) {
    b.point = core.searchOrigin <= b.text.length ? core.searchOrigin : b.text.length
    core.searchFailed = 0
    return
  }
  let found = bytesIndexOfFold(b.text, needle, core.searchOrigin)

  if (found < 0) {
    core.searchFailed = 1
    b.point = core.searchOrigin <= b.text.length ? core.searchOrigin : b.text.length
    return
  }
  core.searchFailed = 0
  b.point = found + needle.length
}

function searchStart(core, res) {
  const b = core.curBuf()
  const wasActive = core.promptActive
  const oldkind = core.promptKind
  const oldtext = core.promptText

  setCommand(res, 'search')
  core.searchOrigin = b.point
  core.searchActive = 1
  core.searchFailed = 0
  core.promptActive = 1
  core.promptKind = 'search'
  core.promptText = ''
  {
    const e = addEffect(res, 'search-start')

    if (e != null)
      effectArg(e, valString(b.name))
  }
  if (!wasActive)
    addDiff(res, 'prompt.active', valInt(0), valInt(1))
  if (oldkind != 'search')
    addDiff(res, 'prompt.kind', valString(oldkind), valString('search'))
  if (oldtext != '')
    addDiff(res, 'prompt.text', valString(oldtext), valString(''))
}

function searchUpdate(core, nextText, res) {
  const b = core.curBuf()
  const oldtext = core.promptText
  const oldp = b.point

  core.promptText = truncateBytesStr(nextText == null ? '' : String(nextText), 1023)
  computeSearch(core)
  {
    const e = addEffect(res, 'search')

    if (e != null)
      effectArg(e, valString(core.promptText))
  }
  addDiff(res, 'prompt.text', valString(oldtext), valString(core.promptText))
  addDiff(res, 'buffer.' + b.name + '.point', valInt(oldp), valInt(b.point))
  if (core.searchFailed)
    echoSet(core, 'Search failed', res)
}

function searchAcceptOrCancel(core, cancel, res) {
  const b = core.curBuf()
  const oldtext = core.promptText
  const oldp = b.point
  const wasActive = core.promptActive
  const oldkind = core.promptKind

  if (cancel)
    b.point = core.searchOrigin <= b.text.length ? core.searchOrigin : b.text.length
  setCommand(res, cancel ? 'search-cancel' : 'search-accept')
  {
    const e = addEffect(res, cancel ? 'search-cancel' : 'search-accept')

    if (e != null)
      effectArg(e, valString(core.promptText))
  }
  core.promptActive = 0
  core.searchActive = 0
  core.promptKind = 'minibuffer'
  core.promptText = ''
  if (wasActive)
    addDiff(res, 'prompt.active', valInt(1), valInt(0))
  if (oldkind != 'minibuffer')
    addDiff(res, 'prompt.kind', valString(oldkind), valString('minibuffer'))
  if (oldtext != '')
    addDiff(res, 'prompt.text', valString(oldtext), valString(''))
  if (cancel)
    addDiff(res, 'buffer.' + b.name + '.point', valInt(oldp), valInt(b.point))
}

function promptStartOpen(core, res) {
  const wasActive = core.promptActive
  const oldkind = core.promptKind
  const oldtext = core.promptText

  setCommand(res, 'prompt-open')
  core.promptActive = 1
  core.searchActive = 0
  core.promptKind = 'minibuffer'
  core.promptText = ''
  {
    const e = addEffect(res, 'prompt-open')

    if (e != null)
      effectArg(e, valAtom('minibuffer'))
  }
  if (!wasActive)
    addDiff(res, 'prompt.active', valInt(0), valInt(1))
  if (oldkind != 'minibuffer')
    addDiff(res, 'prompt.kind', valString(oldkind), valString('minibuffer'))
  if (oldtext != '')
    addDiff(res, 'prompt.text', valString(oldtext), valString(''))
}

function promptCancel(core, res) {
  const oldtext = core.promptText
  const wasActive = core.promptActive

  setCommand(res, 'prompt-cancel')
  {
    const e = addEffect(res, 'prompt-cancel')

    if (e != null)
      effectArg(e, valString(core.promptText))
  }
  core.promptActive = 0
  core.searchActive = 0
  core.promptKind = 'minibuffer'
  core.promptText = ''
  if (wasActive)
    addDiff(res, 'prompt.active', valInt(1), valInt(0))
  if (oldtext != '')
    addDiff(res, 'prompt.text', valString(oldtext), valString(''))
}

function promptInsert(core, text, res) {
  const insert = text == null ? '' : String(text)

  if (core.promptKind == 'search') {
    const next = truncateBytesStr(core.promptText + insert, 1023)

    setCommand(res, 'search-update')
    searchUpdate(core, next, res)
    return
  }
  const oldtext = core.promptText
  const next = truncateBytesStr(core.promptText + insert, 1023)

  core.promptText = next
  setCommand(res, 'prompt-insert')
  {
    const e = addEffect(res, 'prompt-insert')

    if (e != null)
      effectArg(e, valString(insert))
  }
  addDiff(res, 'prompt.text', valString(oldtext), valString(next))
}

function promptBackspace(core, res) {
  const bytes = utf8Encode(core.promptText)
  const prev = utf8PrevPos(bytes, bytes.length)

  if (core.promptKind == 'search') {
    const next = utf8Decode(bytes, 0, prev)

    setCommand(res, 'search-update')
    searchUpdate(core, next, res)
    return
  }
  const oldtext = core.promptText

  core.promptText = utf8Decode(bytes, 0, prev)
  setCommand(res, 'prompt-backspace')
  {
    const e = addEffect(res, 'prompt-backspace')

    if (e != null)
      effectArg(e, valString(''))
  }
  addDiff(res, 'prompt.text', valString(oldtext), valString(core.promptText))
}

function promptAccept(core, res) {
  const path = core.promptText
  const oldtext = core.promptText
  const wasActive = core.promptActive

  setCommand(res, 'prompt-accept')
  {
    const e = addEffect(res, 'prompt-accept')

    if (e != null)
      effectArg(e, valString(path))
  }
  core.promptActive = 0
  core.searchActive = 0
  core.promptKind = 'minibuffer'
  core.promptText = ''
  if (wasActive)
    addDiff(res, 'prompt.active', valInt(1), valInt(0))
  if (oldtext != '')
    addDiff(res, 'prompt.text', valString(oldtext), valString(''))
  if (path === '') {
    const e = addEffect(res, 'prompt-cancel')

    if (e != null)
      effectArg(e, valString(''))
    return
  }
  // Matches C: the return value of open_into is ignored; prompt_accept's
  // caller still reports the key event as handled.
  openInto(core, path, res)
}

function unboundKey(res, seq) {
  setCommand(res, 'none')
  const e = addEffect(res, 'unbound-key')

  if (e != null)
    effectArg(e, valString(seq == null ? '' : seq))
}

function handlePromptKey(core, seq, toks, ntok, res) {
  const t = ntok == 1 ? toks[0] : null

  if (ntok == 1 && (t == 'Enter' || t == 'RET' || t == 'Return' || t == 'C-m')) {
    if (core.promptKind == 'search')
      searchAcceptOrCancel(core, 0, res)
    else
      promptAccept(core, res)
    return 1
  }
  if (ntok == 1 && (t == 'C-g' || t == 'Escape' || t == 'Esc')) {
    if (core.promptKind == 'search')
      searchAcceptOrCancel(core, 1, res)
    else
      promptCancel(core, res)
    return 1
  }
  if (ntok == 1 && (t == 'Backspace' || t == 'BS')) {
    promptBackspace(core, res)
    return 1
  }
  if (ntok == 1 && isPrintableKey(t)) {
    promptInsert(core, t, res)
    return 1
  }
  unboundKey(res, seq)
  return 1
}

function handleKey(core, seq, res) {
  const toks = splitTokens(seq)
  const ntok = toks.length

  if (core.promptActive)
    return handlePromptKey(core, seq, toks, ntok, res)

  if (ntok == 2 && toks[0] == 'C-x') {
    const t1 = toks[1]

    if (t1 == 'C-s') {
      setCommand(res, 'save')
      return saveInto(core, null, res)
    }
    if (t1 == 'C-f') {
      promptStartOpen(core, res)
      return 1
    }
    if (t1 == 'u') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'undo')
      undoOrRedo(core, 0, res)
      return 1
    }
    if (t1 == 'C-r' || t1 == 'r') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'redo')
      undoOrRedo(core, 1, res)
      return 1
    }
    if (t1 == 'C-c') {
      setCommand(res, 'quit')
      const e = addEffect(res, 'quit')

      if (e != null)
        effectArg(e, valString(''))
      core.quit = 1
      return 1
    }
    unboundKey(res, seq)
    return 1
  }
  if (ntok == 1) {
    const t = toks[0]

    if (t == 'A->' || t == 'M->' || t == 'End') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'buffer end')
      moveTo(core, core.curBuf().text.length, res)
      return 1
    }
    if (t == 'A-<' || t == 'M-<' || t == 'Home') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'buffer start')
      moveTo(core, 0, res)
      return 1
    }
    if (t == 'C-f') {
      if (!requireBuffer(core, res))
        return 0
      const b = core.curBuf()

      setCommand(res, 'forward char')
      moveTo(core, utf8NextPos(b.text, b.text.length, b.point), res)
      return 1
    }
    if (t == 'C-b') {
      if (!requireBuffer(core, res))
        return 0
      const b = core.curBuf()

      setCommand(res, 'backward char')
      moveTo(core, utf8PrevPos(b.text, b.point), res)
      return 1
    }
    if (t == 'C-n') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'next line')
      moveTo(core, nextLinePos(core.curBuf(), core.curBuf().point), res)
      return 1
    }
    if (t == 'C-p') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'previous line')
      moveTo(core, prevLinePos(core.curBuf(), core.curBuf().point), res)
      return 1
    }
    if (t == 'C-a') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'line start')
      moveTo(core, lineStartPos(core.curBuf(), core.curBuf().point), res)
      return 1
    }
    if (t == 'C-e') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'line end')
      moveTo(core, lineEndPos(core.curBuf(), core.curBuf().point), res)
      return 1
    }
    if (t == 'C-d' || t == 'Delete') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'delete-char')
      deleteForward(core, res)
      return 1
    }
    if (t == 'Backspace' || t == 'BS') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'delete-backward')
      deleteBackward(core, res)
      return 1
    }
    if (t == 'Enter' || t == 'RET' || t == 'Return' || t == 'C-m') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'newline')
      insertTextCore(core, '\n', res)
      return 1
    }
    if (t == 'Tab' || t == 'C-i') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'insert-tab')
      insertTextCore(core, '\t', res)
      return 1
    }
    if (t == 'C-s') {
      if (!requireBuffer(core, res))
        return 0
      searchStart(core, res)
      return 1
    }
    if (t == 'C-space' || t == 'C-@' || t == 'M-@') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'set-mark')
      setMarkCore(core, res)
      return 1
    }
    if (t == 'C-/' || t == 'C-z') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'undo')
      undoOrRedo(core, 0, res)
      return 1
    }
    if (t == 'M-/') {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'redo')
      undoOrRedo(core, 1, res)
      return 1
    }
    if (t == 'C-g' || t == 'Escape' || t == 'Esc') {
      setCommand(res, 'keyboard-quit')
      const e = addEffect(res, 'keyboard-quit')

      if (e != null)
        effectArg(e, valString(''))
      if (core.echo != '')
        echoSet(core, '', res)
      return 1
    }
    if (isPrintableKey(t)) {
      if (!requireBuffer(core, res))
        return 0
      setCommand(res, 'insert')
      insertTextCore(core, t, res)
      return 1
    }
  }
  unboundKey(res, seq)
  return 1
}

function moveCommand(core, cmd, res) {
  const b = core.curBuf()
  let target = b.point

  if (cmd == 'buffer end')
    target = b.text.length
  else if (cmd == 'buffer start')
    target = 0
  else if (cmd == 'line start')
    target = lineStartPos(b, b.point)
  else if (cmd == 'line end')
    target = lineEndPos(b, b.point)
  else if (cmd == 'forward char')
    target = utf8NextPos(b.text, b.text.length, b.point)
  else if (cmd == 'backward char')
    target = utf8PrevPos(b.text, b.point)
  else if (cmd == 'next line')
    target = nextLinePos(b, b.point)
  else if (cmd == 'previous line')
    target = prevLinePos(b, b.point)
  moveTo(core, target, res)
}

function handleCommand(core, ev, res) {
  const cmd = ev.s1 != null ? ev.s1 : ''
  const arg0 = ev.argc > 0 ? ev.args[0] : null

  setCommand(res, cmd)
  if (cmd == 'save')
    return saveInto(core, arg0, res)
  if (cmd == 'open') {
    if (arg0 == null) {
      failResult(res, 'open command needs a path')
      return 0
    }
    return openInto(core, arg0, res)
  }
  if (cmd == 'line end' || cmd == 'line start' || cmd == 'buffer end' ||
      cmd == 'buffer start' || cmd == 'forward char' ||
      cmd == 'backward char' || cmd == 'next line' ||
      cmd == 'previous line') {
    if (!requireBuffer(core, res))
      return 0
    moveCommand(core, cmd, res)
    return 1
  }
  if (cmd == 'set-point') {
    if (!requireBuffer(core, res))
      return 0
    if (arg0 == null || arg0 === '') {
      failResult(res, 'set-point needs an offset')
      return 0
    }
    const target = parseDecimalInt(arg0)

    if (target == null || target < 0) {
      failResult(res, 'set-point offset must be a non-negative integer')
      return 0
    }
    moveTo(core, target, res)
    return 1
  }
  if (cmd == 'undo') {
    if (!requireBuffer(core, res))
      return 0
    undoOrRedo(core, 0, res)
    return 1
  }
  if (cmd == 'redo') {
    if (!requireBuffer(core, res))
      return 0
    undoOrRedo(core, 1, res)
    return 1
  }
  if (cmd == 'insert' || cmd == 'newline' || cmd == 'insert-tab') {
    if (!requireBuffer(core, res))
      return 0
    let text = arg0

    if (cmd == 'newline')
      text = '\n'
    else if (cmd == 'insert-tab')
      text = '\t'
    else if (text == null)
      text = ''
    insertTextCore(core, text, res)
    return 1
  }
  if (cmd == 'delete-backward') {
    if (!requireBuffer(core, res))
      return 0
    deleteBackward(core, res)
    return 1
  }
  if (cmd == 'delete-char') {
    if (!requireBuffer(core, res))
      return 0
    deleteForward(core, res)
    return 1
  }
  if (cmd == 'search') {
    if (!requireBuffer(core, res))
      return 0
    searchStart(core, res)
    return 1
  }
  if (cmd == 'prompt-open') {
    promptStartOpen(core, res)
    return 1
  }
  if (cmd == 'set-mark') {
    if (!requireBuffer(core, res))
      return 0
    setMarkCore(core, res)
    return 1
  }
  if (cmd == 'echo') {
    const e = addEffect(res, 'echo')

    if (e != null)
      effectArg(e, valString(arg0 == null ? '' : arg0))
    echoSet(core, arg0 == null ? '' : arg0, res)
    return 1
  }
  if (cmd == 'quit') {
    const e = addEffect(res, 'quit')

    if (e != null)
      effectArg(e, valString(''))
    core.quit = 1
    return 1
  }
  failResult(res, 'unsupported command: ' + cmd)
  return 0
}

export function applyEvent(core, event) {
  const res = newResult()
  let ok = 1

  res.ok = 1
  res.command = 'none'
  switch (event.type) {
  case 'open':
    setCommand(res, 'open')
    ok = openInto(core, event.s1 != null ? event.s1 : '', res)
    break
  case 'key':
    ok = handleKey(core, event.s1 != null ? event.s1 : '', res)
    break
  case 'type':
    if (core.promptActive) {
      promptInsert(core, event.s1 != null ? event.s1 : '', res)
      ok = 1
    }
    else if (!requireBuffer(core, res))
      ok = 0
    else {
      setCommand(res, 'insert')
      insertTextCore(core, event.s1 != null ? event.s1 : '', res)
    }
    break
  case 'save':
    setCommand(res, 'save')
    ok = saveInto(core, event.s1, res)
    break
  case 'resize':
    if (event.i1 < 1 || event.i2 < 1) {
      setCommand(res, 'resize')
      failResult(res, 'resize requires positive cols and rows')
      ok = 0
    }
    else {
      setCommand(res, 'resize')
      const oldSize = core.cols + 'x' + core.rows
      const newSize = event.i1 + 'x' + event.i2

      core.cols = event.i1
      core.rows = event.i2
      const e = addEffect(res, 'resize')

      if (e != null) {
        effectArg(e, valInt(event.i1))
        effectArg(e, valInt(event.i2))
      }
      addDiff(res, 'viewport.size', valString(oldSize), valString(newSize))
    }
    break
  case 'inject': {
    setCommand(res, 'inject')
    const e = addEffect(res, 'inject')

    if (e != null) {
      const kind = event.s1 != null ? event.s1 : ''
      const id = event.s2 != null ? event.s2 : ''

      effectArg(e, valString(kind))
      effectArg(e, valString(id))
      if (kind == 'lsp') {
        effectArg(e, valString(event.s3 != null ? event.s3 : ''))
        effectArg(e, valString(event.s4 != null ? event.s4 : ''))
      }
      else
        effectArg(e, valString(event.s3 != null ? event.s3 : ''))
    }
    break
  }
  case 'command':
    ok = handleCommand(core, event, res)
    break
  case 'quit': {
    setCommand(res, 'quit')
    const e = addEffect(res, 'quit')

    if (e != null)
      effectArg(e, valString(''))
    core.quit = 1
    break
  }
  }
  res.ok = ok ? 1 : 0
  return res
}
