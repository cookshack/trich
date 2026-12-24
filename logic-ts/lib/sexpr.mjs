// Minimal S-expression AST, parser, and canonical v0 printer matching
// slice/sexpr.c and contracts/sexpr.mjs.

import { utf8ByteLength } from './utf8.mjs'

export function sxAtom(value) {
  return { kind: 'atom', value: value == null ? '' : String(value), line: 0, col: 0 }
}

export function sxString(value) {
  return { kind: 'string', value: value == null ? '' : String(value), line: 0, col: 0 }
}

export function sxList() {
  return { kind: 'list', items: [], line: 0, col: 0 }
}

export function sxInt(value) {
  return sxAtom(String(value))
}

export function sxAppend(list, child) {
  if (list && list.kind == 'list')
    list.items.push(child)
}

export function sxAddAtom(list, value) {
  sxAppend(list, sxAtom(value))
}

export function sxAddString(list, value) {
  sxAppend(list, sxString(value))
}

export function sxAddInt(list, value) {
  sxAppend(list, sxInt(value))
}

export function sxIsList(node) {
  return node != null && node.kind == 'list'
}

export function sxIsAtom(node, value) {
  return node != null && node.kind == 'atom' && node.value == value
}

export function sxIsString(node) {
  return node != null && node.kind == 'string'
}

export function sxHead(node) {
  if (node == null || node.kind != 'list' || node.items.length == 0 ||
      node.items[0].kind != 'atom')
    return null
  return node.items[0].value
}

export function sxStringValue(node) {
  if (node == null || node.kind != 'string')
    return null
  return node.value
}

export function sxClone(node) {
  if (node == null)
    return null
  let copy

  if (node.kind == 'list') {
    copy = sxList()
    for (let i = 0; i < node.items.length; i++)
      sxAppend(copy, sxClone(node.items[i]))
  }
  else {
    copy = { kind: node.kind, value: node.value == null ? '' : node.value, line: 0, col: 0 }
  }
  copy.line = node.line
  copy.col = node.col
  return copy
}

// ---------------------------------------------------------------------------
// Parser (operates on a decoded UTF-8 JS string)

function hexDigit(ch) {
  if (ch >= 48 && ch <= 57)
    return ch - 48
  if (ch >= 97 && ch <= 102)
    return ch - 97 + 10
  if (ch >= 65 && ch <= 70)
    return ch - 65 + 10
  return -1
}

class Parser {
  constructor(src) {
    this.src = src
    this.len = src.length
    this.pos = 0
    this.line = 1
    this.col = 1
    this.err = null
    this.errLine = 1
    this.errCol = 1
  }

  setError(line, col, msg) {
    if (this.err == null) {
      this.err = msg
      this.errLine = line
      this.errCol = col
    }
  }

  peek() {
    if (this.pos >= this.len)
      return -1
    return this.src.charCodeAt(this.pos)
  }

  advance() {
    if (this.pos >= this.len)
      return -1
    const ch = this.src.charCodeAt(this.pos)

    this.pos++
    if (ch == 10) {
      this.line++
      this.col = 1
    }
    else
      this.col++
    return ch
  }

  skipTrivia() {
    for (;;) {
      const ch = this.peek()

      if (ch < 0)
        return
      if (ch == 32 || ch == 9 || ch == 13 || ch == 10) {
        this.advance()
        continue
      }
      if (ch == 59) {
        while (this.peek() >= 0 && this.peek() != 10)
          this.advance()
        continue
      }
      return
    }
  }

  parseString() {
    const startLine = this.line
    const startCol = this.col
    let buf = ''

    this.advance()
    for (;;) {
      const ch = this.peek()

      if (ch < 0) {
        this.setError(startLine, startCol, 'unterminated string literal')
        return null
      }
      if (ch == 10 || ch == 13) {
        this.setError(this.line, this.col, 'raw newline in string; use \\n escape')
        return null
      }
      if (ch == 34) {
        this.advance()
        break
      }
      if (ch != 92) {
        buf += this.src[this.pos]
        this.advance()
        continue
      }
      {
        const escLine = this.line
        const escCol = this.col

        this.advance()
        const esc = this.peek()

        if (esc < 0) {
          this.setError(escLine, escCol, 'unterminated escape in string')
          return null
        }
        this.advance()
        if (esc == 110)
          buf += '\n'
        else if (esc == 114)
          buf += '\r'
        else if (esc == 116)
          buf += '\t'
        else if (esc == 92)
          buf += '\\'
        else if (esc == 34)
          buf += '"'
        else if (esc == 117) {
          let cp = 0
          let ok = true

          for (let n = 0; n < 4; n++) {
            const h = this.peek()
            const d = hexDigit(h)

            if (h < 0 || d < 0) {
              this.setError(escLine, escCol, 'invalid \\uXXXX escape')
              ok = false
              break
            }
            this.advance()
            cp = (cp << 4) | d
          }
          if (!ok)
            return null
          if (cp >= 0xd800 && cp <= 0xdbff && this.peek() == 92 &&
              this.pos + 1 < this.len && this.src[this.pos + 1] == 'u') {
            const savePos = this.pos
            const saveLine = this.line
            const saveCol = this.col
            let lo = 0
            let loOk = true

            this.advance()
            this.advance()
            for (let n = 0; n < 4; n++) {
              const h = this.peek()
              const d = hexDigit(h)

              if (h < 0 || d < 0) {
                loOk = false
                break
              }
              this.advance()
              lo = (lo << 4) | d
            }
            if (loOk && lo >= 0xdc00 && lo <= 0xdfff)
              cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
            else {
              this.pos = savePos
              this.line = saveLine
              this.col = saveCol
            }
          }
          buf += String.fromCodePoint(cp)
        }
        else {
          this.setError(escLine, escCol, 'unknown string escape \\' + String.fromCharCode(esc))
          return null
        }
      }
    }
    const node = { kind: 'string', value: buf, line: startLine, col: startCol }

    return node
  }

  parseAtom() {
    const startLine = this.line
    const startCol = this.col
    let buf = ''

    while (this.peek() >= 0) {
      const ch = this.peek()

      if (ch == 32 || ch == 9 || ch == 13 || ch == 10 || ch == 40 ||
          ch == 41 || ch == 34 || ch == 59)
        break
      buf += this.src[this.pos]
      this.advance()
    }
    if (buf.length == 0) {
      this.setError(startLine, startCol, 'unexpected character')
      return null
    }
    return { kind: 'atom', value: buf, line: startLine, col: startCol }
  }

  parseValue() {
    this.skipTrivia()
    const ch = this.peek()

    if (ch < 0)
      return null
    const startLine = this.line
    const startCol = this.col

    if (ch == 40) {
      const list = sxList()

      list.line = startLine
      list.col = startCol
      this.advance()
      for (;;) {
        this.skipTrivia()
        const c = this.peek()

        if (c < 0) {
          this.setError(startLine, startCol, 'unexpected end of file inside list')
          return null
        }
        if (c == 41) {
          this.advance()
          return list
        }
        const child = this.parseValue()

        if (child == null)
          return null
        sxAppend(list, child)
      }
    }
    if (ch == 41) {
      this.setError(startLine, startCol, 'unexpected )')
      return null
    }
    if (ch == 34)
      return this.parseString()
    return this.parseAtom()
  }
}

export function parseSexprText(src) {
  const p = new Parser(src)
  const forms = []

  for (;;) {
    p.skipTrivia()
    if (p.peek() < 0)
      break
    const form = p.parseValue()

    if (form == null)
      break
    forms.push(form)
  }
  if (p.err != null)
    return { ok: false, error: p.err, line: p.errLine, col: p.errCol }
  return { ok: true, forms: forms, line: p.errLine, col: p.errCol }
}

// ---------------------------------------------------------------------------
// Canonical printer (matches sexpr.c print_lines exactly)

function atomIsBare(s) {
  if (s == null || s.length == 0)
    return false
  for (let i = 0; i < s.length; i++) {
    const ch = s[i]

    if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' ||
        ch == '(' || ch == ')' || ch == '"' || ch == ';')
      return false
  }
  return true
}

function escapedString(s) {
  const str = s == null ? '' : String(s)
  let out = '"'

  for (let i = 0; i < str.length; i++) {
    const ch = str[i]
    const code = str.charCodeAt(i)

    if (ch == '\\')
      out += '\\\\'
    else if (ch == '"')
      out += '\\"'
    else if (ch == '\n')
      out += '\\n'
    else if (ch == '\r')
      out += '\\r'
    else if (ch == '\t')
      out += '\\t'
    else if (code < 0x20)
      out += '\\u' + code.toString(16).padStart(4, '0')
    else
      out += ch
  }
  return out + '"'
}

function flatInto(node) {
  if (node == null)
    return ''
  if (node.kind == 'string')
    return escapedString(node.value)
  if (node.kind == 'atom') {
    if (atomIsBare(node.value))
      return node.value
    return escapedString(node.value)
  }
  let out = '('

  for (let i = 0; i < node.items.length; i++) {
    if (i > 0)
      out += ' '
    out += flatInto(node.items[i])
  }
  return out + ')'
}

function hasListChild(node) {
  if (node == null || node.kind != 'list')
    return false
  for (let i = 0; i < node.items.length; i++)
    if (node.items[i].kind == 'list')
      return true
  return false
}

function pad(n) {
  return ' '.repeat(n)
}

function printLines(out, node, indent, forceExpand) {
  if (node.kind != 'list') {
    out.push(pad(indent) + flatInto(node) + '\n')
    return
  }
  const flat = flatInto(node)

  if (!forceExpand &&
      (!hasListChild(node) || utf8ByteLength(flat) + indent <= 72)) {
    out.push(pad(indent) + flat + '\n')
    return
  }
  if (node.items.length == 0) {
    out.push(pad(indent) + '()\n')
    return
  }
  let index = 0
  let prefix = ''

  while (index < node.items.length && node.items[index].kind != 'list') {
    if (prefix.length > 0)
      prefix += ' '
    prefix += flatInto(node.items[index])
    index++
  }
  if (prefix.length == 0) {
    prefix = flatInto(node.items[0])
    index = 1
  }
  out.push(pad(indent) + '(' + prefix + '\n')
  for (let i = index; i < node.items.length; i++)
    printLines(out, node.items[i], indent + 2, false)
  out.push(pad(indent) + ')\n')
}

export function printCanonical(root) {
  const out = []

  printLines(out, root, 0, true)
  return out.join('')
}
