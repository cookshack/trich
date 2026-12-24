// Minimal JSON parser and response-string encoder matching protocol.c.
// Numbers keep their raw source text, as the C protocol uses the raw token as
// an S-expression atom (e.g. resize 60 20 or command set-point 0).

function jsonNew(kind) {
  if (kind == 'array')
    return { kind: 'array', items: [] }
  if (kind == 'object')
    return { kind: 'object', pairs: [] }
  return { kind: kind }
}

function jsonHex(ch) {
  if (ch >= 48 && ch <= 57)
    return ch - 48
  if (ch >= 97 && ch <= 102)
    return ch - 97 + 10
  if (ch >= 65 && ch <= 70)
    return ch - 65 + 10
  return -1
}

class JsonParser {
  constructor(text) {
    this.s = text
    this.len = text.length
    this.pos = 0
    this.err = ''
  }

  setErr(msg) {
    if (this.err.length == 0)
      this.err = msg
  }

  skipWs() {
    while (this.pos < this.len) {
      const ch = this.s[this.pos]

      if (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r')
        this.pos++
      else
        break
    }
  }

  parseHex4() {
    let cp = 0

    for (let i = 0; i < 4; i++) {
      if (this.pos >= this.len)
        return null
      const d = jsonHex(this.s.charCodeAt(this.pos))

      if (d < 0)
        return null
      cp = (cp << 4) | d
      this.pos++
    }
    return cp
  }

  parseStringRaw() {
    if (this.pos >= this.len || this.s[this.pos] != '"') {
      this.setErr('expected string')
      return null
    }
    this.pos++
    let out = ''

    for (;;) {
      if (this.pos >= this.len) {
        this.setErr('unterminated string')
        return null
      }
      const ch = this.s.charCodeAt(this.pos)

      this.pos++
      if (ch == 34)
        break
      if (ch == 92) {
        if (this.pos >= this.len) {
          this.setErr('unterminated escape')
          return null
        }
        const esc = this.s.charCodeAt(this.pos)

        this.pos++
        if (esc == 34)
          out += '"'
        else if (esc == 92)
          out += '\\'
        else if (esc == 47)
          out += '/'
        else if (esc == 98)
          out += '\b'
        else if (esc == 102)
          out += '\f'
        else if (esc == 110)
          out += '\n'
        else if (esc == 114)
          out += '\r'
        else if (esc == 116)
          out += '\t'
        else if (esc == 117) {
          let cp = this.parseHex4()

          if (cp == null) {
            this.setErr('invalid unicode escape')
            return null
          }
          if (cp >= 0xd800 && cp <= 0xdbff) {
            if (this.pos + 1 >= this.len || this.s[this.pos] != '\\' ||
                this.s[this.pos + 1] != 'u') {
              this.setErr('lone high surrogate')
              return null
            }
            this.pos += 2
            const lo = this.parseHex4()

            if (lo == null || lo < 0xdc00 || lo > 0xdfff) {
              this.setErr('invalid low surrogate')
              return null
            }
            cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
          }
          else if (cp >= 0xdc00 && cp <= 0xdfff) {
            this.setErr('lone low surrogate')
            return null
          }
          out += String.fromCodePoint(cp)
        }
        else {
          this.setErr('unknown string escape')
          return null
        }
        continue
      }
      if (ch < 0x20) {
        this.setErr('control character in string')
        return null
      }
      out += this.s[this.pos - 1]
    }
    return out
  }

  parseNumberRaw() {
    const start = this.pos

    if (this.pos < this.len && this.s[this.pos] == '-')
      this.pos++
    if (this.pos >= this.len || this.s[this.pos] < '0' || this.s[this.pos] > '9') {
      this.setErr('invalid number')
      return null
    }
    while (this.pos < this.len && this.s[this.pos] >= '0' && this.s[this.pos] <= '9')
      this.pos++
    if (this.pos < this.len && this.s[this.pos] == '.') {
      this.pos++
      if (this.pos >= this.len || this.s[this.pos] < '0' || this.s[this.pos] > '9') {
        this.setErr('invalid number')
        return null
      }
      while (this.pos < this.len && this.s[this.pos] >= '0' && this.s[this.pos] <= '9')
        this.pos++
    }
    if (this.pos < this.len && (this.s[this.pos] == 'e' || this.s[this.pos] == 'E')) {
      this.pos++
      if (this.pos < this.len && (this.s[this.pos] == '+' || this.s[this.pos] == '-'))
        this.pos++
      if (this.pos >= this.len || this.s[this.pos] < '0' || this.s[this.pos] > '9') {
        this.setErr('invalid number')
        return null
      }
      while (this.pos < this.len && this.s[this.pos] >= '0' && this.s[this.pos] <= '9')
        this.pos++
    }
    return this.s.slice(start, this.pos)
  }

  parseValue() {
    this.skipWs()
    if (this.pos >= this.len) {
      this.setErr('unexpected end of input')
      return null
    }
    const ch = this.s[this.pos]

    if (ch == '{') {
      const obj = jsonNew('object')

      this.pos++
      this.skipWs()
      if (this.pos < this.len && this.s[this.pos] == '}') {
        this.pos++
        return obj
      }
      for (;;) {
        this.skipWs()
        const key = this.parseStringRaw()

        if (key == null)
          return null
        this.skipWs()
        if (this.pos >= this.len || this.s[this.pos] != ':') {
          this.setErr("expected ':' after object key")
          return null
        }
        this.pos++
        const val = this.parseValue()

        if (val == null)
          return null
        obj.pairs.push({ key: key, val: val })
        this.skipWs()
        if (this.pos < this.len && this.s[this.pos] == ',') {
          this.pos++
          continue
        }
        if (this.pos < this.len && this.s[this.pos] == '}') {
          this.pos++
          return obj
        }
        this.setErr("expected ',' or '}' in object")
        return null
      }
    }
    if (ch == '[') {
      const arr = jsonNew('array')

      this.pos++
      this.skipWs()
      if (this.pos < this.len && this.s[this.pos] == ']') {
        this.pos++
        return arr
      }
      for (;;) {
        const item = this.parseValue()

        if (item == null)
          return null
        arr.items.push(item)
        this.skipWs()
        if (this.pos < this.len && this.s[this.pos] == ',') {
          this.pos++
          continue
        }
        if (this.pos < this.len && this.s[this.pos] == ']') {
          this.pos++
          return arr
        }
        this.setErr("expected ',' or ']' in array")
        return null
      }
    }
    if (ch == '"') {
      const s = this.parseStringRaw()

      if (s == null)
        return null
      return { kind: 'string', str: s }
    }
    if (ch == '-' || (ch >= '0' && ch <= '9')) {
      const raw = this.parseNumberRaw()

      if (raw == null)
        return null
      return { kind: 'number', raw: raw }
    }
    if (this.s.slice(this.pos, this.pos + 4) == 'true') {
      this.pos += 4
      return { kind: 'bool', boolean: 1 }
    }
    if (this.s.slice(this.pos, this.pos + 5) == 'false') {
      this.pos += 5
      return { kind: 'bool', boolean: 0 }
    }
    if (this.s.slice(this.pos, this.pos + 4) == 'null') {
      this.pos += 4
      return { kind: 'null' }
    }
    this.setErr('unexpected character')
    return null
  }
}

export function parseJsonText(text) {
  const p = new JsonParser(text)
  const v = p.parseValue()

  if (v == null)
    return { ok: false, error: p.err.length ? p.err : 'invalid json' }
  p.skipWs()
  if (p.pos != p.len)
    return { ok: false, error: 'trailing data after JSON value' }
  return { ok: true, val: v }
}

export function jsonGet(obj, key) {
  if (obj == null || obj.kind != 'object')
    return null
  for (let i = 0; i < obj.pairs.length; i++)
    if (obj.pairs[i].key == key)
      return obj.pairs[i].val
  return null
}

export function jsonString(s) {
  const str = s == null ? '' : String(s)
  let out = '"'

  for (let i = 0; i < str.length; i++) {
    const ch = str[i]
    const code = str.charCodeAt(i)

    if (ch == '"')
      out += '\\"'
    else if (ch == '\\')
      out += '\\\\'
    else if (ch == '\b')
      out += '\\b'
    else if (ch == '\f')
      out += '\\f'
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
