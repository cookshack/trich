// Minimal S-expression reader/printer for the trich text contracts.
// No dependencies outside Node stdlib. Positions are 1-based line/column.

export function atom(value) {
  return { kind: 'atom', value, line: 0, col: 0 }
}

export function str(value) {
  return { kind: 'string', value, line: 0, col: 0 }
}

export function list(items) {
  return { kind: 'list', items, line: 0, col: 0 }
}

export class ParseError extends Error {
  constructor(message, code, line, col) {
    super(message)
    this.name = 'ParseError'
    this.code = code
    this.line = line
    this.col = col
  }
}

export function parseSexpr(source) {
  let i = 0
  let line = 1
  let col = 1

  const pos = () => ({ line, col })

  const peek = () => source[i]

  const advance = () => {
    const ch = source[i]

    i++

    if (ch == '\n')
    {
      line++
      col = 1
    }
    else
      col++

    return ch
  }

  const skipTrivia = () => {
    for (;;)
    {
      const ch = peek()

      if (ch === undefined)
        return

      if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n')
      {
        advance()
        continue
      }

      if (ch == ';')
      {
        while (peek() !== undefined && peek() != '\n')
          advance()
        continue
      }

      return
    }
  }

  const readString = start => {
    advance() // opening quote

    let out = ''

    for (;;)
    {
      const ch = peek()

      if (ch === undefined)
        throw new ParseError('unterminated string literal', 'E_PARSE_STRING_EOF', start.line, start.col)

      if (ch == '\n' || ch == '\r')
        throw new ParseError('raw newline in string; use \\n escape', 'E_PARSE_STRING_NEWLINE', line, col)

      if (ch == '"')
      {
        advance()
        return out
      }

      if (ch != '\\')
      {
        out += advance()
        continue
      }

      const escPos = pos()

      advance()

      const esc = peek()

      if (esc === undefined)
        throw new ParseError('unterminated escape in string', 'E_PARSE_STRING_EOF', escPos.line, escPos.col)

      advance()

      if (esc == 'n')
        out += '\n'
      else if (esc == 'r')
        out += '\r'
      else if (esc == 't')
        out += '\t'
      else if (esc == '\\')
        out += '\\'
      else if (esc == '"')
        out += '"'
      else if (esc == 'u')
      {
        let hex = ''

        for (let n = 0; n < 4; n++)
        {
          const h = peek()

          if (h === undefined || /^[0-9a-fA-F]$/.test(h) == false)
            throw new ParseError('invalid \\uXXXX escape', 'E_PARSE_ESCAPE', escPos.line, escPos.col)

          hex += advance()
        }

        out += String.fromCharCode(parseInt(hex, 16))
      }
      else
        throw new ParseError('unknown string escape \\' + esc, 'E_PARSE_ESCAPE', escPos.line, escPos.col)
    }
  }

  const readAtom = () => {
    let out = ''

    while (peek() !== undefined)
    {
      const ch = peek()

      if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '(' || ch == ')' || ch == '"' || ch == ';')
        break

      out += advance()
    }

    return out
  }

  const readValue = () => {
    skipTrivia()

    const ch = peek()

    if (ch === undefined)
      return null

    const start = pos()

    if (ch == '(')
    {
      advance()

      const items = []

      for (;;)
      {
        skipTrivia()

        const next = peek()

        if (next === undefined)
          throw new ParseError('unexpected end of file inside list', 'E_PARSE_UNEXPECTED_EOF', start.line, start.col)

        if (next == ')')
        {
          advance()
          return { kind: 'list', items, line: start.line, col: start.col }
        }

        const value = readValue()

        if (value === null)
          throw new ParseError('unexpected end of file inside list', 'E_PARSE_UNEXPECTED_EOF', start.line, start.col)

        items.push(value)
      }
    }

    if (ch == ')')
      throw new ParseError('unexpected )', 'E_PARSE_UNEXPECTED_CLOSE', start.line, start.col)

    if (ch == '"')
    {
      const value = readString(start)

      return { kind: 'string', value, line: start.line, col: start.col }
    }

    const value = readAtom()

    if (value === '')
      throw new ParseError('unexpected character ' + JSON.stringify(ch), 'E_PARSE_UNEXPECTED_CHAR', start.line, start.col)

    return { kind: 'atom', value, line: start.line, col: start.col }
  }

  const forms = []

  for (;;)
  {
    const value = readValue()

    if (value === null)
      break

    forms.push(value)
  }

  return forms
}

const ATOM_RE = /^[^\s()";]+$/

function escapeString(value) {
  let out = '"'

  for (const ch of value)
  {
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
    else if (ch.codePointAt(0) < 0x20)
      out += '\\u' + ch.codePointAt(0).toString(16).padStart(4, '0')
    else
      out += ch
  }

  return out + '"'
}

export function renderFlat(node) {
  if (node.kind == 'string')
    return escapeString(node.value)

  if (node.kind == 'atom')
  {
    if (node.value === '' || ATOM_RE.test(node.value) == false)
      return escapeString(node.value)

    return node.value
  }

  return '(' + node.items.map(renderFlat).join(' ') + ')'
}

function hasListChild(node) {
  if (node.kind != 'list')
    return false

  return node.items.some(item => item.kind == 'list')
}

function printLines(node, indent, forceExpand, maxWidth) {
  const pad = ' '.repeat(indent)

  if (node.kind != 'list')
    return [ pad + renderFlat(node) ]

  const flat = renderFlat(node)

  if (forceExpand == false && (hasListChild(node) == false || flat.length + indent <= maxWidth))
    return [ pad + flat ]

  const items = node.items

  if (items.length == 0)
    return [ pad + '()' ]

  let prefix = ''

  let index = 0

  while (index < items.length && items[index].kind != 'list')
  {
    prefix += (index == 0 ? '' : ' ') + renderFlat(items[index])
    index++
  }

  if (prefix === '')
  {
    prefix = renderFlat(items[0])
    index = 1
  }

  const lines = [ pad + '(' + prefix ]

  for (; index < items.length; index++)
    lines.push(...printLines(items[index], indent + 2, false, maxWidth))

  lines.push(pad + ')')

  return lines
}

export function formatSexpr(node, opts = {}) {
  const maxWidth = opts.maxWidth || 72

  return printLines(node, 0, true, maxWidth).join('\n') + '\n'
}
