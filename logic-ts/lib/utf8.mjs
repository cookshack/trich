// UTF-8 helpers for the QuickJS slice backend.
//
// Buffer text is kept as plain arrays of byte values so point/mark/line
// positions match the C slice's byte-offset semantics exactly. Event, JSON,
// S-expression and file-boundary strings are JS strings; these helpers convert
// between the two representations.

export function utf8Encode(str) {
  const s = str == null ? '' : String(str)
  const out = []

  for (let i = 0; i < s.length; i++) {
    const cp = s.codePointAt(i)

    if (cp > 0xffff)
      i++
    // Surrogateescape bytes (used for invalid UTF-8 round-tripping) map back
    // to their original raw byte.
    if (cp >= 0xdc80 && cp <= 0xdcff) {
      out.push(cp - 0xdc00)
    }
    else if (cp <= 0x7f)
      out.push(cp)
    else if (cp <= 0x7ff) {
      out.push(0xc0 | (cp >> 6))
      out.push(0x80 | (cp & 0x3f))
    }
    else if (cp <= 0xffff) {
      out.push(0xe0 | (cp >> 12))
      out.push(0x80 | ((cp >> 6) & 0x3f))
      out.push(0x80 | (cp & 0x3f))
    }
    else {
      out.push(0xf0 | (cp >> 18))
      out.push(0x80 | ((cp >> 12) & 0x3f))
      out.push(0x80 | ((cp >> 6) & 0x3f))
      out.push(0x80 | (cp & 0x3f))
    }
  }
  return out
}

export function utf8Decode(bytes, start, end) {
  const from = start == null ? 0 : start
  const to = end == null ? bytes.length : end
  let out = ''
  let i = from

  const isCont = b => (b & 0xc0) == 0x80

  while (i < to) {
    const b0 = bytes[i]
    let cp = 0
    let n = 0

    if (b0 < 0x80)
      cp = b0, n = 1
    else if (b0 >= 0xc2 && b0 <= 0xdf && i + 1 < to && isCont(bytes[i + 1]))
      cp = ((b0 & 0x1f) << 6) | (bytes[i + 1] & 0x3f), n = 2
    else if (b0 >= 0xe0 && b0 <= 0xef && i + 2 < to &&
             isCont(bytes[i + 1]) && isCont(bytes[i + 2])) {
      cp = ((b0 & 0x0f) << 12) | ((bytes[i + 1] & 0x3f) << 6) |
           (bytes[i + 2] & 0x3f)
      if (cp < 0x800)
        n = 0
      else
        n = 3
    }
    else if (b0 >= 0xf0 && b0 <= 0xf4 && i + 3 < to &&
             isCont(bytes[i + 1]) && isCont(bytes[i + 2]) &&
             isCont(bytes[i + 3])) {
      cp = ((b0 & 0x07) << 18) | ((bytes[i + 1] & 0x3f) << 12) |
           ((bytes[i + 2] & 0x3f) << 6) | (bytes[i + 3] & 0x3f)
      if (cp < 0x10000 || cp > 0x10ffff)
        n = 0
      else
        n = 4
    }
    if (n == 0) {
      out += String.fromCharCode(0xdc00 + b0)
      i++
      continue
    }
    out += String.fromCodePoint(cp)
    i += n
  }
  return out
}

export function utf8ByteLength(str) {
  return utf8Encode(str).length
}

export function utf8NextPos(bytes, len, pos) {
  if (pos >= len)
    return len
  pos++
  while (pos < len && (bytes[pos] & 0xc0) == 0x80)
    pos++
  return pos
}

export function utf8PrevPos(bytes, pos) {
  if (pos == 0)
    return 0
  pos--
  while (pos > 0 && (bytes[pos] & 0xc0) == 0x80)
    pos--
  return pos
}

export function insertBytes(bytes, at, ins) {
  return bytes.slice(0, at).concat(ins, bytes.slice(at))
}

export function deleteBytes(bytes, start, end) {
  return bytes.slice(0, start).concat(bytes.slice(end))
}

export function bytesEqual(a, b) {
  if (a.length != b.length)
    return 0
  for (let i = 0; i < a.length; i++)
    if (a[i] != b[i])
      return 0
  return 1
}

export function bytesIndexOf(hay, needle, from) {
  const start = from == null ? 0 : from

  if (needle.length == 0)
    return start <= hay.length ? start : hay.length
  if (start > hay.length || start + needle.length > hay.length)
    return -1
  for (let i = start; i + needle.length <= hay.length; i++) {
    let ok = 1

    for (let j = 0; j < needle.length; j++) {
      if (hay[i + j] != needle[j]) {
        ok = 0
        break
      }
    }
    if (ok)
      return i
  }
  return -1
}

export function bytesContains(hay, needle) {
  return bytesIndexOf(hay, needle, 0) >= 0 ? 1 : 0
}

export function compareStrBytes(a, b) {
  const ab = utf8Encode(a)
  const bb = utf8Encode(b)
  const n = ab.length < bb.length ? ab.length : bb.length

  for (let i = 0; i < n; i++) {
    if (ab[i] < bb[i])
      return -1
    if (ab[i] > bb[i])
      return 1
  }
  if (ab.length < bb.length)
    return -1
  if (ab.length > bb.length)
    return 1
  return 0
}
