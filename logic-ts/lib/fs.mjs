// Filesystem and stdio helpers using only the QuickJS std/os modules.

import * as std from 'std'
import * as os from 'os'
import { utf8Encode } from './utf8.mjs'

export function strerror(err) {
  try {
    return std.strerror(err == null ? 1 : err)
  }
  catch (e) {
    return 'error ' + err
  }
}

function writeRaw(file, s) {
  const bytes = utf8Encode(s)

  if (bytes.length > 0) {
    const u8 = new Uint8Array(bytes)

    file.write(u8.buffer, 0, u8.length)
  }
  file.flush()
}

export function writeOut(s) {
  writeRaw(std.out, s)
}

export function writeErr(s) {
  writeRaw(std.err, s)
}

export function mkdirP(path) {
  if (path == null || path.length == 0)
    return
  for (let i = 1; i < path.length; i++) {
    if (path[i] == '/')
      os.mkdir(path.slice(0, i), 0o777)
  }
  os.mkdir(path, 0o777)
}

export function mkdirParentOf(file) {
  let slash = -1

  for (let i = file.length - 1; i >= 0; i--) {
    if (file[i] == '/') {
      slash = i
      break
    }
  }
  if (slash <= 0)
    return
  mkdirP(file.slice(0, slash))
}

export function readFileAbs(path) {
  const f = std.open(path, 'rb')

  if (f == null)
    return null
  const bytes = []
  let b

  for (;;) {
    b = f.getByte()
    if (b == -1)
      break
    bytes.push(b & 0xff)
  }
  const err = f.error ? f.error() : 0

  f.close()
  if (err)
    return null
  return bytes
}

export function readFileAbsErr(path) {
  const f = std.open(path, 'rb')

  if (f == null) {
    const st = os.stat(path)
    const err = st && st[1] ? st[1] : 1

    return { ok: false, errno: err }
  }
  const bytes = []
  let b

  for (;;) {
    b = f.getByte()
    if (b == -1)
      break
    bytes.push(b & 0xff)
  }
  const err = f.error ? f.error() : 0

  f.close()
  if (err) {
    const st = os.stat(path)
    const e = st && st[1] ? st[1] : 1

    return { ok: false, errno: e }
  }
  return { ok: true, bytes: bytes }
}

export function writeFileAbs(path, bytes) {
  mkdirParentOf(path)
  const f = std.open(path, 'wb')

  if (f == null) {
    const st = os.stat(path)
    return { ok: false, errno: st && st[1] ? st[1] : 1 }
  }
  let ok = true
  let errno = 0

  if (bytes.length > 0) {
    const u8 = new Uint8Array(bytes)
    const n = f.write(u8.buffer, 0, u8.length)

    if (n != bytes.length) {
      ok = false
      errno = 5
    }
  }
  if (f.close() != 0) {
    ok = false
    if (!errno)
      errno = 5
  }
  return { ok: ok, errno: errno }
}

export function removeTree(path) {
  const st = os.lstat(path)

  if (!st || st[1])
    return
  const mode = st[0].mode

  if ((mode & os.S_IFMT) == os.S_IFDIR) {
    const rd = os.readdir(path)

    if (rd && !rd[1] && rd[0]) {
      const entries = rd[0]

      for (let i = 0; i < entries.length; i++) {
        const name = entries[i]

        if (name == '.' || name == '..')
          continue
        removeTree(path + '/' + name)
      }
    }
    os.remove(path)
  }
  else
    os.remove(path)
}

function tryMakeTemp(base, pid) {
  for (let attempt = 0; attempt < 128; attempt++) {
    const frac = Math.floor(os.now() * 1000) % 1000000
    const candidate = base + '/trich-slice-' + pid.toString(36) + '-' +
                      attempt.toString(36) + '-' + frac.toString(36)
    const st = os.stat(candidate)

    if (st && !st[1])
      continue
    if (os.mkdir(candidate, 0o777) == 0)
      return candidate
  }
  return null
}

// Matches scenario.c slice_work_init(): a supplied directory is created (best
// effort) and kept; otherwise a temporary workspace is created and removed on
// cleanup.
export function workInit(workArg) {
  if (workArg != null) {
    mkdirP(workArg)
    return { ok: true, work: String(workArg), temp: 0 }
  }
  mkdirP('/tmp/opencode')
  const pid = os.getpid()
  let work = tryMakeTemp('/tmp/opencode', pid)

  if (work == null)
    work = tryMakeTemp('/tmp', pid)
  if (work == null)
    return { ok: false, errno: 13 }
  return { ok: true, work: work, temp: 1 }
}

export function workCleanup(work, temp) {
  if (temp && work != null)
    removeTree(work)
}
