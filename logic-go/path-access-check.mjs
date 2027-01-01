#!/usr/bin/env node

// Path-access acceptance check (todo 075): app-level workspace confinement is
// removed. Accessible outside-workspace paths (absolute, `..`, symlink file and
// directory targets) are attempted by the service and follow normal OS
// semantics; OS-denied cases return structured errors with no mutation/partial
// writes. Covers open/open-file/save/save-as/revert-buffer/open-dir/dir
// mark-copy-delete-chmod-touch-link/reveal/watcher/shell cwd/workspace-search/
// goto-definition plus legacy v0 path attempts and token non-leak.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function snapshotTree(root) {
  const out = []

  function walk(dir, rel) {
    let entries

    try {
      entries = Fs.readdirSync(dir, { withFileTypes: true })
    }
    catch {
      return
    }
    entries.sort((a, b) => a.name < b.name ? -1 : a.name > b.name ? 1 : 0)
    for (const de of entries) {
      const p = Path.join(dir, de.name)
      const r = rel ? rel + '/' + de.name : de.name
      const st = Fs.lstatSync(p)

      if (st.isSymbolicLink())
        out.push(r + '|l|' + Fs.readlinkSync(p))
      else if (st.isDirectory()) {
        out.push(r + '|d|' + (st.mode & 0o7777).toString(8))
        walk(p, r)
      }
      else if (st.isFile()) {
        let body

        try {
          body = Fs.readFileSync(p).toString('base64')
        }
        catch {
          body = 'unreadable'
        }
        out.push(r + '|f|' + (st.mode & 0o7777).toString(8) + '|' + body)
      }
      else
        out.push(r + '|o')
    }
  }
  if (Fs.existsSync(root))
    walk(root, '')
  return out.join('\n')
}

class ServiceClient {
  constructor(args) {
    this.lines = []
    this.events = []
    this.allRaw = ''
    this.waiters = new Map()
    this.eventWaiters = []
    this.buffer = Buffer.alloc(0)
    this.nextId = 0
    this.stderr = ''
    this.stdoutText = ''
    this.closed = false
    this.exitInfo = null
    this.proc = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
    this.proc.stdout.on('data', chunk => {
      const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)
      const text = buf.toString('utf8')

      this.stdoutText += text
      this.allRaw += text
      this.buffer = Buffer.concat([ this.buffer, buf ])
      for (;;) {
        const nl = this.buffer.indexOf(10)

        if (nl < 0)
          break
        const line = this.buffer.subarray(0, nl).toString('utf8')

        this.buffer = this.buffer.subarray(nl + 1)
        let value

        try {
          value = JSON.parse(line)
        }
        catch {
          fail('service emitted non-JSON line: ' + line.slice(0, 200))
        }
        this.lines.push(value)
        if (value && value.type === 'event') {
          this.events.push(value)
          this.eventWaiters = this.eventWaiters.filter(w => {
            if (value.seq >= w.minSeq && w.pred(value)) {
              w.resolve(value)
              return false
            }
            return true
          })
        }
        if (value && value.type === 'response' && this.waiters.has(value.id)) {
          const resolve = this.waiters.get(value.id)

          this.waiters.delete(value.id)
          resolve(value)
        }
      }
    })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', c => { this.stderr += c })
    this.proc.stdin.on('error', () => {})
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.closed = true
        this.exitInfo = { code, signal }
        for (const [ id, resolve ] of this.waiters) {
          this.waiters.delete(id)
          resolve({ v: 1, type: 'response', id, ok: false, code: 'closed', error: 'service closed' })
        }
        resolve(this.exitInfo)
      })
    })
  }

  request(obj, timeoutMs = 5000) {
    const id = obj.id === undefined ? 'r' + (++this.nextId) : obj.id

    obj.id = id
    if (this.closed)
      fail('request on closed service: ' + obj.op)
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.waiters.delete(id)
        reject(new Error('timeout waiting for response id=' + id + ' op=' + obj.op))
      }, timeoutMs)

      this.waiters.set(id, res => {
        clearTimeout(timer)
        resolve(res)
      })
      this.proc.stdin.write(JSON.stringify(obj) + '\n')
    })
  }

  waitEvent(pred, minSeq, description, timeoutMs = 5000) {
    const existing = this.events.find(e => e.seq >= minSeq && pred(e))

    if (existing)
      return Promise.resolve(existing)
    return new Promise((resolve, reject) => {
      const w = { pred, minSeq, resolve }
      const timer = setTimeout(() => {
        this.eventWaiters = this.eventWaiters.filter(x => x !== w)
        reject(new Error('timeout waiting for ' + description))
      }, timeoutMs)

      w.resolve = e => { clearTimeout(timer); resolve(e) }
      this.eventWaiters.push(w)
    })
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer

    const info = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('timeout waiting for service exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return info
  }

  kill() {
    if (!this.exitInfo)
      this.proc.kill('SIGKILL')
  }
}

function tempRoot() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-path-access-check-'))
}

function helloReq(token, role = 'command') {
  return {
    v: 1,
    id: 'hello',
    op: 'hello',
    protocol: 'trich-context',
    protocol_version: 1,
    role,
    token,
  }
}

function writeFile(path, text) {
  Fs.mkdirSync(Path.dirname(path), { recursive: true })
  Fs.writeFileSync(path, text, 'utf8')
}

async function waitForExist(path, timeoutMs = 3000) {
  const deadline = Date.now() + timeoutMs

  while (Date.now() < deadline) {
    if (Fs.existsSync(path))
      return
    await sleep(20)
  }
  fail('timed out waiting for ' + path)
}

async function waitShellDone(client, viewID, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  while (Date.now() < deadline) {
    const res = await client.request({ v: 1, id: 'shell-view', op: 'view' })

    if (res && res.ok) {
      const entry = res.view && Array.isArray(res.view.views)
        ? res.view.views.find(v => v.id === viewID) : null

      if (entry && entry.output && entry.output.running === false)
        return typeof res.seq === 'number' ? res.seq : 0
    }
    await sleep(20)
  }
  fail('timed out waiting for shell view ' + viewID)
}

async function main() {
  const root = tempRoot()
  const work = Path.join(root, 'work')
  const outside = Path.join(root, 'outside')
  const runtime = Path.join(root, 'runtime')
  const tokenPath = Path.join(runtime, 'token')
  const token = 'tok-path-access-' + Process.pid + '-' + Date.now()
  const secret = 'OUTSIDE-PATH-SECRET\n'
  let client = null
  let watcher = null
  let rootReadOnly = null
  let absWatcher = null

  try {
    Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
    Fs.mkdirSync(Path.join(outside, 'outside-dir'), { recursive: true })
    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.writeFileSync(tokenPath, token + '\n', { mode: 0o600 })

    writeFile(Path.join(work, 'a.txt'), 'alpha\n')
    writeFile(Path.join(work, 'sub', 'inside.txt'), 'INSIDE\n')
    writeFile(Path.join(work, 'goto-use.txt'), 'outsideTag\n')
    writeFile(Path.join(work, 'goto-use-abs.txt'), 'absTag\n')
    writeFile(Path.join(work, 'goto-use-sym.txt'), 'symTag\n')
    writeFile(Path.join(work, 'goto-use-missing.txt'), 'missingTag\n')
    writeFile(Path.join(work, 'TAGS.mjs'), [
      'export let tags = [',
      '{"_type":"tag","name":"outsideTag","path":"../outside/secret.txt","pattern":"/^OUTSIDE-PATH-SECRET$/","kind":"variable"},',
      '{"_type":"tag","name":"absTag","path":' + JSON.stringify(Path.join(outside, 'outside-dir', 'deep.txt')) + ',"pattern":"/^DEEP-OUT$/","kind":"variable"},',
      '{"_type":"tag","name":"symTag","path":"link-out-file","pattern":"/^OUTSIDE-PATH-SECRET$/","kind":"variable"},',
      '{"_type":"tag","name":"missingTag","path":"../outside/missing-target.txt","pattern":"/^X$/","kind":"variable"}',
      ']',
      '',
    ].join('\n'))

    writeFile(Path.join(outside, 'secret.txt'), secret)
    writeFile(Path.join(outside, 'outside-dir', 'deep.txt'), 'DEEP-OUT\n')
    writeFile(Path.join(outside, 'mutable.txt'), 'MUTABLE\n')
    writeFile(Path.join(outside, 'saveas-sym.txt'), 'SAVEAS-SYM\n')
    writeFile(Path.join(outside, 'revert.txt'), 'ORIGINAL\n')
    writeFile(Path.join(outside, 'revert-trav.txt'), 'TRAV1\n')
    writeFile(Path.join(outside, 'revert-sym.txt'), 'SYM1\n')
    writeFile(Path.join(outside, 'default-save.txt'), 'OLD\n')
    writeFile(Path.join(outside, 'default-save-trav.txt'), 'OLD-TRAV\n')
    writeFile(Path.join(outside, 'chmod.txt'), 'CHMOD\n')
    writeFile(Path.join(outside, 'marks-src.txt'), 'MARKS\n')
    writeFile(Path.join(outside, 'search-dir', 'needle.txt'), 'NEEDLE\n')
    Fs.mkdirSync(Path.join(outside, 'marks-dest'), { recursive: true })
    Fs.mkdirSync(Path.join(outside, 'ops'), { recursive: true })

    Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'link-out-file'))
    Fs.symlinkSync(Path.join(outside, 'outside-dir'), Path.join(work, 'link-out-dir'))
    Fs.symlinkSync(Path.join(outside, 'mutable.txt'), Path.join(work, 'link-mut'))
    Fs.symlinkSync(Path.join(outside, 'saveas-sym.txt'), Path.join(work, 'link-saveas'))
    Fs.symlinkSync(Path.join(outside, 'revert-sym.txt'), Path.join(work, 'link-revert'))
    Fs.symlinkSync(Path.join(outside, 'outside-dir', 'new-target.txt'), Path.join(work, 'dangle-out'))
    Fs.symlinkSync('sub/inside.txt', Path.join(work, 'link-inside'))
    Fs.symlinkSync('link-out-dir', Path.join(work, 'link-out-dir-alias'))
    Fs.symlinkSync('loop', Path.join(work, 'loop'))
    Fs.symlinkSync(Path.join(outside, 'ops'), Path.join(work, 'del-link'))

    client = new ServiceClient([
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--role', 'command',
      '--context-id', 'ctx-path-access', '--dir-watch-interval', '0',
      '--token-file', tokenPath,
    ])
    let seq = 0

    function assertNoToken(value, label) {
      check(JSON.stringify(value).includes(token) === false, label + ': token leaked')
    }

    function assertNoSecretContent(res, label) {
      const text = JSON.stringify(res)

      check(text.includes('OUTSIDE-PATH-SECRET') === false,
            label + ': outside file content leaked in metadata response')
    }

    async function send(label, fields) {
      for (let attempt = 0; attempt < 4; attempt++) {
        const res = await client.request({
          v: 1, id: attempt === 0 ? label : label + '-retry' + attempt, base_seq: seq, ...fields,
        })

        if (res && res.ok === false && res.code === 'conflict' &&
            /base_seq .* stale/.test(res.error || '')) {
          const st = await client.request({ v: 1, id: 'sync-' + label, op: 'state' })

          if (st && st.ok !== false && typeof st.seq === 'number' && st.seq > seq)
            seq = st.seq
          continue
        }
        return res
      }
      fail(label + ': repeated stale base_seq conflicts')
    }

    async function reqOk(label, fields, opts = {}) {
      const before = seq
      const res = await send(label, fields)

      check(res && res.ok === true,
            label + ': expected success got ' + JSON.stringify(res).slice(0, 360))
      check(opts.stableSeq ? res.seq >= before : res.seq > before,
            label + ': success did not advance seq')
      assertNoToken(res, label)
      seq = res.seq
      return res
    }

    async function reqErr(label, fields, codes, opts = {}) {
      const beforeWork = opts.noMutation ? snapshotTree(work) : null
      const beforeOut = opts.noMutation ? snapshotTree(outside) : null
      const res = await send(label, fields)

      check(res && res.ok === false,
            label + ': expected structured error got ' + JSON.stringify(res).slice(0, 320))
      if (codes)
        check(codes.includes(res.code),
              label + ': code want ' + codes.join('|') + ' got ' + res.code +
              ' (' + JSON.stringify(res).slice(0, 300) + ')')
      // send() may resync `seq` after a background Dir/file watcher event
      // (conflict retry). The error response itself must not advance seq.
      check(res.seq === seq,
            label + ': error changed seq before=' + seq + ' res=' +
            JSON.stringify(res).slice(0, 260))
      check(!/escapes workspace/i.test(res.error || ''),
            label + ': old workspace-escape denial surfaced: ' + res.error)
      assertNoToken(res, label)
      if (opts.noMutation) {
        check(snapshotTree(work) === beforeWork, label + ': failing op mutated work')
        check(snapshotTree(outside) === beforeOut, label + ': failing op mutated outside')
      }
      seq = res.seq
      return res
    }

    const hello = await client.request(helloReq(token))

    check(hello.ok === true && hello.auth === 'token',
          'hello token auth failed: ' + JSON.stringify(hello).slice(0, 240))
    assertNoToken(hello, 'hello')
    seq = hello.seq

    // 1. open / open-file outside paths: traversal, absolute, symlink file+dir.
    for (const [ label, op, path, text ] of [
      [ 'open-trav', 'open', '../outside/secret.txt', secret ],
      [ 'open-abs', 'open', Path.join(outside, 'secret.txt'), secret ],
      [ 'open-sym-file', 'open', 'link-out-file', secret ],
      [ 'open-sym-dir', 'open', 'link-out-dir/deep.txt', 'DEEP-OUT\n' ],
      [ 'openfile-trav', 'open-file', '../outside/secret.txt', secret ],
      [ 'openfile-abs', 'open-file', Path.join(outside, 'outside-dir', 'deep.txt'), 'DEEP-OUT\n' ],
      [ 'openfile-sym-file', 'open-file', 'link-out-file', secret ],
      [ 'openfile-sym-dir', 'open-file', 'link-out-dir/deep.txt', 'DEEP-OUT\n' ],
    ]) {
      const res = await reqOk(label, { op, path, base: 'workspace' })

      check(res.view && res.view.buffer && res.view.buffer.text === text,
            label + ': buffer text mismatch')
    }
    {
      const res = await reqOk('openfile-create-sym', {
        op: 'open-file', base: 'workspace', path: 'link-out-dir/created-via-link.txt', create: true,
      })

      check(res.created === true &&
            Fs.readFileSync(Path.join(outside, 'outside-dir', 'created-via-link.txt'), 'utf8') === '',
            'open-file create through symlink dir failed')
    }
    await reqErr('open-missing-outside', { op: 'open', base: 'workspace', path: '../outside/missing.txt' },
                 [ 'event_failed', 'invalid_event' ], { noMutation: true })
    await reqErr('open-dir-as-file', { op: 'open', base: 'workspace', path: 'link-out-dir' },
                 [ 'event_failed' ], { noMutation: true })
    await reqErr('openfile-missing-outside', { op: 'open-file', base: 'workspace', path: '../outside/missing2.txt' },
                 [ 'event_failed' ], { noMutation: true })
    await reqErr('openfile-dir', { op: 'open-file', base: 'workspace', path: 'link-out-dir' },
                 [ 'event_failed' ], { noMutation: true })
    await reqErr('open-nul', { op: 'open', base: 'workspace', path: 'bad\u0000.txt' },
                 [ 'invalid_request', 'invalid_event' ], { noMutation: true })

    // 2. save / save-as / revert-buffer outside paths.
    {
      await reqOk('open-a', { op: 'open', base: 'workspace', path: 'a.txt' })
      await reqOk('edit-a', { op: 'apply', event: [ 'type', 'EDIT-' ] })
      await reqOk('save-trav', { op: 'save', base: 'workspace', path: '../outside/saved-trav.txt' })
      check(Fs.readFileSync(Path.join(root, 'outside', 'saved-trav.txt'), 'utf8') === 'EDIT-alpha\n',
            'save traversal content mismatch')
      await reqOk('save-abs', { op: 'save', base: 'workspace', path: Path.join(outside, 'saved-abs.txt') })
      check(Fs.readFileSync(Path.join(outside, 'saved-abs.txt'), 'utf8') === 'EDIT-alpha\n',
            'save absolute content mismatch')
      await reqOk('save-sym-file', { op: 'save', base: 'workspace', path: 'link-mut' })
      check(Fs.readFileSync(Path.join(outside, 'mutable.txt'), 'utf8') === 'EDIT-alpha\n' &&
            Fs.lstatSync(Path.join(work, 'link-mut')).isSymbolicLink(),
            'save through symlink file did not write OS target')
      await reqOk('save-sym-dir', { op: 'save', base: 'workspace', path: 'link-out-dir/saved-link.txt' })
      check(Fs.readFileSync(Path.join(outside, 'outside-dir', 'saved-link.txt'), 'utf8') === 'EDIT-alpha\n',
            'save through symlink dir did not write OS target')
      await reqOk('save-default-outside', { op: 'save', base: 'workspace', path: '../outside/default-save-trav.txt' })
      check(Fs.readFileSync(Path.join(outside, 'default-save-trav.txt'), 'utf8') === 'EDIT-alpha\n',
            'save default outside path mismatch')

      // Default save of a buffer whose own path is outside.
      await reqOk('open-outside-buffer', { op: 'open-file', base: 'workspace', path: '../outside/default-save.txt' })
      await reqOk('edit-outside-buffer', { op: 'apply', event: [ 'type', 'NEW-' ] })
      await reqOk('apply-default-save-outside', { op: 'apply', event: [ 'save' ] })
      check(Fs.readFileSync(Path.join(outside, 'default-save.txt'), 'utf8') === 'NEW-OLD\n',
            'default save of outside buffer did not update OS file')

      writeFile(Path.join(work, 'notdir.txt'), 'FILE\n')
      await reqErr('save-file-parent', { op: 'save', base: 'workspace', path: 'notdir.txt/x' },
                   [ 'event_failed', 'invalid_event' ], { noMutation: true })
      await reqErr('save-nul', { op: 'save', base: 'workspace', path: 'bad\u0000name' },
                   [ 'invalid_request', 'invalid_event' ], { noMutation: true })
    }
    {
      writeFile(Path.join(work, 'saveas-src.txt'), 'SAVEAS\n')
      await reqOk('open-a-sa', { op: 'open-file', base: 'workspace', path: 'saveas-src.txt' })
      await reqOk('saveas-trav', { op: 'save-as', base: 'workspace', path: '../outside/saveas-trav.txt' })
      check(Fs.readFileSync(Path.join(root, 'outside', 'saveas-trav.txt'), 'utf8') === 'SAVEAS\n',
            'save-as traversal content mismatch')
      await reqOk('saveas-abs', { op: 'save-as', base: 'workspace', path: Path.join(outside, 'saveas-abs.txt') })
      check(Fs.readFileSync(Path.join(outside, 'saveas-abs.txt'), 'utf8') === 'SAVEAS\n',
            'save-as absolute content mismatch')
      await reqOk('saveas-sym-file', { op: 'save-as', base: 'workspace', path: 'link-saveas', overwrite: true })
      check(Fs.readFileSync(Path.join(outside, 'saveas-sym.txt'), 'utf8') === 'SAVEAS\n' &&
            Fs.lstatSync(Path.join(work, 'link-saveas')).isSymbolicLink(),
            'save-as through symlink file did not update OS target')
      await reqOk('saveas-sym-dir', { op: 'save-as', base: 'workspace', path: 'link-out-dir/saveas-link.txt' })
      check(Fs.readFileSync(Path.join(outside, 'outside-dir', 'saveas-link.txt'), 'utf8') === 'SAVEAS\n',
            'save-as through symlink dir did not write OS target')
      await reqOk('saveas-dangle', { op: 'save-as', base: 'workspace', path: 'dangle-out', overwrite: true })
      check(Fs.readFileSync(Path.join(outside, 'outside-dir', 'new-target.txt'), 'utf8') === 'SAVEAS\n' &&
            Fs.lstatSync(Path.join(work, 'dangle-out')).isSymbolicLink(),
            'save-as through dangling symlink did not write OS target')
      await reqErr('saveas-directory', { op: 'save-as', base: 'workspace', path: 'sub', overwrite: true },
                   [ 'event_failed' ], { noMutation: true })
      await reqErr('saveas-missing-parent', { op: 'save-as', base: 'workspace', path: 'missingdir/x.txt', overwrite: true },
                   [ 'event_failed' ], { noMutation: true })
      await reqErr('saveas-loop', { op: 'save-as', base: 'workspace', path: 'loop', overwrite: true },
                   [ 'event_failed' ], { noMutation: true })
      await reqErr('saveas-nul', { op: 'save-as', base: 'workspace', path: 'bad\u0000name', overwrite: true },
                   [ 'invalid_request' ], { noMutation: true })
    }
    {
      await reqOk('open-revert', { op: 'open-file', base: 'workspace', path: '../outside/revert.txt' })
      await reqOk('edit-revert', { op: 'apply', event: [ 'type', 'CHANGED-' ] })
      writeFile(Path.join(outside, 'revert.txt'), 'DISK-CHANGED\n')
      let res = await reqOk('revert-trav', { op: 'revert-buffer' })

      check(res.view && res.view.buffer && res.view.buffer.text === 'DISK-CHANGED\n',
            'revert traversal did not reload outside file')
      await reqOk('open-revert-sym', { op: 'open-file', base: 'workspace', path: 'link-revert' })
      await reqOk('edit-revert-sym', { op: 'apply', event: [ 'type', 'CHANGED-' ] })
      writeFile(Path.join(outside, 'revert-sym.txt'), 'SYM2\n')
      res = await reqOk('revert-sym', { op: 'revert-buffer' })
      check(res.view && res.view.buffer && res.view.buffer.text === 'SYM2\n',
            'revert symlink did not reload outside file')
      await reqOk('open-revert-abs', { op: 'open-file', base: 'workspace', path: Path.join(outside, 'revert-trav.txt') })
      await reqOk('edit-revert-abs', { op: 'apply', event: [ 'type', 'CHANGED-' ] })
      writeFile(Path.join(outside, 'revert-trav.txt'), 'TRAV2\n')
      res = await reqOk('revert-abs', { op: 'revert-buffer' })
      check(res.view && res.view.buffer && res.view.buffer.text === 'TRAV2\n',
            'revert absolute did not reload outside file')

      writeFile(Path.join(outside, 'revert-gone.txt'), 'GONE\n')
      await reqOk('open-revert-gone', { op: 'open-file', base: 'workspace', path: '../outside/revert-gone.txt' })
      Fs.rmSync(Path.join(outside, 'revert-gone.txt'))
      await reqErr('revert-gone', { op: 'revert-buffer' }, null)
    }

    // 3. open-dir and Dir operations on outside paths/symlinks.
    let rootDirID
    {
      let r = await reqOk('open-root-dir', { op: 'open-dir', base: 'workspace', path: '.' })

      rootDirID = r.view_id
      for (const [ label, path, expectName ] of [
        [ 'od-trav', '../outside', 'secret.txt' ],
        [ 'od-abs', outside, 'secret.txt' ],
        [ 'od-sym', 'link-out-dir', 'deep.txt' ],
      ]) {
        r = await reqOk(label, { op: 'open-dir', base: 'workspace', path }, { noSecret: true })
        const listing = r.view.views.find(v => v.id === r.view_id).listing

        check(listing.entries.some(e => e.name === expectName),
              label + ': missing outside entry ' + expectName)
      }
      r = await reqOk('dir-up-root', { op: 'dir', view: rootDirID, action: 'up' })
      check(r.path === '..', 'up from base did not attempt parent: ' + JSON.stringify(r).slice(0, 240))
      r = await reqOk('dir-back-root', { op: 'dir', view: rootDirID, action: 'back' })
      check(r.path === '.', 'back to base failed: ' + JSON.stringify(r).slice(0, 240))
      await reqErr('od-missing', { op: 'open-dir', base: 'workspace', path: '../outside/missing' },
                   [ 'event_failed' ], { noMutation: true })
      await reqErr('od-file', { op: 'open-dir', base: 'workspace', path: 'a.txt' },
                   [ 'event_failed' ], { noMutation: true })
      await reqErr('od-loop', { op: 'open-dir', base: 'workspace', path: 'loop' },
                   [ 'event_failed' ], { noMutation: true })
    }
    {
      let r = await reqOk('dir-create-trav', {
        op: 'dir', view: rootDirID, action: 'create', name: '../outside-trav.txt', content: 'TRAV\n',
      })

      check(Fs.readFileSync(Path.join(root, 'outside-trav.txt'), 'utf8') === 'TRAV\n',
            'Dir create traversal content mismatch')
      await reqOk('dir-mkdir-abs', {
        op: 'dir', view: rootDirID, action: 'mkdir', path: Path.join(outside, 'made-dir'),
      })
      check(Fs.statSync(Path.join(outside, 'made-dir')).isDirectory(),
            'Dir mkdir absolute did not create outside dir')
      await reqOk('dir-create-abs', {
        op: 'dir', view: rootDirID, action: 'create',
        name: Path.join(outside, 'made-dir', 'abs.txt'), content: 'ABS\n',
      })
      check(Fs.readFileSync(Path.join(outside, 'made-dir', 'abs.txt'), 'utf8') === 'ABS\n',
            'Dir create absolute content mismatch')
      await reqOk('dir-create-sym-dir', {
        op: 'dir', view: rootDirID, action: 'create',
        name: 'link-out-dir/sym-created.txt', content: 'SYM\n',
      })
      check(Fs.readFileSync(Path.join(outside, 'outside-dir', 'sym-created.txt'), 'utf8') === 'SYM\n',
            'Dir create through symlink dir mismatch')
      await reqOk('dir-mkdir-sym-dir', {
        op: 'dir', view: rootDirID, action: 'mkdir', name: 'link-out-dir/sym-dir',
      })
      check(Fs.statSync(Path.join(outside, 'outside-dir', 'sym-dir')).isDirectory(),
            'Dir mkdir through symlink dir mismatch')
      await reqOk('dir-rename-outside', {
        op: 'dir', view: rootDirID, action: 'rename',
        from: '../outside/made-dir/abs.txt', to: '../outside/made-dir/renamed.txt',
      })
      check(!Fs.existsSync(Path.join(outside, 'made-dir', 'abs.txt')) &&
            Fs.readFileSync(Path.join(outside, 'made-dir', 'renamed.txt'), 'utf8') === 'ABS\n',
            'Dir rename outside mismatch')
      await reqOk('dir-copy-from-outside', {
        op: 'dir', view: rootDirID, action: 'copy',
        from: '../outside/secret.txt', to: 'stolen.txt',
      })
      check(Fs.readFileSync(Path.join(work, 'stolen.txt'), 'utf8') === secret,
            'Dir copy from outside mismatch')
      await reqOk('dir-copy-to-outside', {
        op: 'dir', view: rootDirID, action: 'copy',
        from: 'a.txt', to: '../outside/made-dir/copied.txt',
      })
      check(Fs.readFileSync(Path.join(outside, 'made-dir', 'copied.txt'), 'utf8') === 'alpha\n',
            'Dir copy to outside mismatch')
      await reqOk('dir-delete-outside', {
        op: 'dir', view: rootDirID, action: 'delete',
        path: '../outside/made-dir/copied.txt',
      })
      check(!Fs.existsSync(Path.join(outside, 'made-dir', 'copied.txt')),
            'Dir delete outside mismatch')
      await reqOk('dir-delete-symlink', {
        op: 'dir', view: rootDirID, action: 'delete', path: 'del-link',
      })
      check(!Fs.existsSync(Path.join(work, 'del-link')) &&
            Fs.statSync(Path.join(outside, 'ops')).isDirectory(),
            'Dir delete symlink did not remove only the link')

      // chmod/touch/link outside paths.
      const old = new Date(Date.now() - 2 * 3600 * 1000)

      Fs.utimesSync(Path.join(outside, 'chmod.txt'), old, old)
      r = await reqOk('dir-chmod-outside', {
        op: 'dir', view: rootDirID, action: 'chmod', path: '../outside/chmod.txt', mode: '0600',
      })
      check(r.mode === '0600' &&
            (Fs.statSync(Path.join(outside, 'chmod.txt')).mode & 0o777) === 0o600,
            'Dir chmod outside mismatch')
      await reqOk('dir-touch-outside', {
        op: 'dir', view: rootDirID, action: 'touch', path: 'link-out-dir/deep.txt',
      })
      check(Fs.statSync(Path.join(outside, 'outside-dir', 'deep.txt')).mtimeMs > Date.now() - 60000,
            'Dir touch through symlink dir mismatch')
      // Bred Dir.link resolves a relative destination against the target's
      // directory, so the link lands beside the outside target.
      await reqOk('dir-link-target-outside', {
        op: 'dir', view: rootDirID, action: 'link',
        target: '../outside/secret.txt', to: 'made-outside-link.txt',
      })
      check(Fs.lstatSync(Path.join(outside, 'made-outside-link.txt')).isSymbolicLink() &&
            Fs.readFileSync(Path.join(outside, 'made-outside-link.txt'), 'utf8') === secret,
            'Dir link target outside mismatch')
      await reqOk('dir-link-dest-outside', {
        op: 'dir', view: rootDirID, action: 'link',
        target: 'a.txt', to: '../outside/made-dir/link-to-a.txt',
      })
      check(Fs.lstatSync(Path.join(outside, 'made-dir', 'link-to-a.txt')).isSymbolicLink() &&
            Fs.readFileSync(Path.join(outside, 'made-dir', 'link-to-a.txt'), 'utf8') === 'alpha\n',
            'Dir link destination outside mismatch')

      // marks: outside traversal, symlink, absolute, copy-marks, delete-marks.
      r = await reqOk('dir-mark-trav', {
        op: 'dir', view: rootDirID, action: 'mark', path: '../outside/secret.txt',
      })
      check(r.marks.includes('../outside/secret.txt'), 'mark outside traversal failed')
      await reqOk('dir-mark-sym', {
        op: 'dir', view: rootDirID, action: 'mark', path: 'link-out-file',
      })
      r = await reqOk('dir-mark-abs', {
        op: 'dir', view: rootDirID, action: 'mark', path: Path.join(outside, 'marks-src.txt'),
      })
      check(r.marks.includes(Path.join(outside, 'marks-src.txt')), 'mark absolute outside failed')
      await reqOk('dir-clear-marks', { op: 'dir', view: rootDirID, action: 'clear-marks' })
      writeFile(Path.join(work, 'copy-mark.txt'), 'COPIED\n')
      await reqOk('dir-mark-copy-src', {
        op: 'dir', view: rootDirID, action: 'mark', path: 'copy-mark.txt',
      })
      await reqOk('dir-mark-copy-outside', {
        op: 'dir', view: rootDirID, action: 'mark', path: '../outside/marks-src.txt',
      })
      await reqOk('dir-copy-marks-outside', {
        op: 'dir', view: rootDirID, action: 'copy-marks', to: '../outside/marks-dest',
      })
      check(Fs.readFileSync(Path.join(outside, 'marks-dest', 'copy-mark.txt'), 'utf8') === 'COPIED\n' &&
            Fs.readFileSync(Path.join(outside, 'marks-dest', 'marks-src.txt'), 'utf8') === 'MARKS\n',
            'copy-marks outside destination mismatch')
      await reqOk('dir-clear-marks2', { op: 'dir', view: rootDirID, action: 'clear-marks' })
      await reqOk('dir-mark-delete-outside', {
        op: 'dir', view: rootDirID, action: 'mark', path: '../outside/marks-src.txt',
      })
      await reqOk('dir-delete-marks-outside', {
        op: 'dir', view: rootDirID, action: 'delete-marks', recursive: true,
      })
      check(!Fs.existsSync(Path.join(outside, 'marks-src.txt')),
            'delete-marks did not remove marked outside file')

      r = await reqOk('dir-reveal-outside', {
        op: 'dir', view: rootDirID, action: 'reveal', path: '../outside/secret.txt',
      })
      check(r.ok === true && (r.path === '../outside' || r.path === '../outside/secret.txt') &&
            typeof r.target === 'string' && r.target.endsWith('secret.txt'),
            'Dir reveal outside mismatch: ' + JSON.stringify(r).slice(0, 280))
    }
    {
      const base = await reqOk('open-base-dir-again', { op: 'open-dir', base: 'workspace', path: '.' })
      const baseDirID = base.view_id
      const badDirCases = [
        [ 'dir-create-missing-parent', { action: 'create', name: '../no-such-dir/x.txt' }, [ 'not_found' ] ],
        [ 'dir-mkdir-file-parent', { action: 'mkdir', name: Path.join(work, 'a.txt') + '/sub' }, [ 'invalid_path' ] ],
        [ 'dir-chmod-missing', { action: 'chmod', path: 'missing.txt', mode: '0600' }, [ 'not_found' ] ],
        [ 'dir-touch-loop', { action: 'touch', path: 'loop' }, [ 'event_failed' ] ],
        [ 'dir-delete-root', { action: 'delete', path: '.' }, [ 'invalid_path' ] ],
        [ 'dir-link-exists', { action: 'link', target: 'a.txt', to: 'a.txt' }, [ 'already_exists' ] ],
        [ 'dir-create-nul', { action: 'create', name: 'bad\u0000name' }, [ 'invalid_path' ] ],
      ]

      for (const [ label, fields, codes ] of badDirCases)
        await reqErr(label, { op: 'dir', view: baseDirID, ...fields }, codes, { noMutation: true })
      rootDirID = baseDirID
    }
    if (Process.getuid() !== 0) {
      Fs.mkdirSync(Path.join(outside, 'ro-dir'), { recursive: true })
      writeFile(Path.join(outside, 'ro-dir', 'kept.txt'), 'KEPT\n')
      writeFile(Path.join(outside, 'ro-file.txt'), 'RO\n')
      Fs.chmodSync(Path.join(outside, 'ro-dir'), 0o555)
      Fs.chmodSync(Path.join(outside, 'ro-file.txt'), 0o000)
      try {
        await reqErr('open-permission-denied', { op: 'open-file', base: 'workspace', path: '../outside/ro-file.txt' },
                     [ 'event_failed' ], { noMutation: true })
        await reqErr('dir-create-permission-denied', {
          op: 'dir', view: rootDirID, action: 'create', name: '../outside/ro-dir/new.txt',
        }, [ 'event_failed' ], { noMutation: true })
        await reqErr('dir-delete-permission-denied', {
          op: 'dir', view: rootDirID, action: 'delete', path: '../outside/ro-dir/kept.txt',
        }, [ 'event_failed' ], { noMutation: true })
      }
      finally {
        Fs.chmodSync(Path.join(outside, 'ro-dir'), 0o755)
        Fs.chmodSync(Path.join(outside, 'ro-file.txt'), 0o644)
      }
    }

    // 3b. Root `/` and absolute Dir paths: canonical entries/selection,
    //     readable title/status, root parent metadata, up/back history,
    //     refresh/reveal/marks, structured OS errors, read-only denial and
    //     absolute-path watcher canonical paths.
    let rootSlashID
    {
      let r = await reqOk('od-root-slash', { op: 'open-dir', base: 'workspace', path: '/' })

      rootSlashID = r.view_id
      check(r.path === '/', 'root open-dir path mismatch: ' + JSON.stringify(r).slice(0, 200))
      const view = r.view.views.find(v => v.id === rootSlashID)

      check(view && view.title === 'Dir /',
            'root open-dir title mismatch: ' + JSON.stringify(view && view.title))
      let listing = view.listing

      check(listing && listing.kind === 'dir' && listing.path === '/',
            'root listing path/kind mismatch: ' + JSON.stringify(listing).slice(0, 240))
      check(listing.parent === undefined || listing.parent === '',
            'root listing parent claims a workspace parent: ' + JSON.stringify(listing.parent))
      check(Array.isArray(listing.entries) && listing.entries.length > 0 &&
            listing.entries.some(e => e.name === 'tmp'),
            'root listing blank or missing /tmp: ' + JSON.stringify(listing.entries.slice(0, 4)))
      for (const e of listing.entries) {
        check(e.path === '/' + e.name && e.path.includes('//') === false,
              'root entry path not canonical: ' + JSON.stringify(e))
      }
      check(listing.selection && listing.selection.kind !== 'parent' &&
            listing.selection.path.startsWith('/') &&
            listing.selection.path.includes('//') === false,
            'root selection not canonical: ' + JSON.stringify(listing.selection))
      check(Array.isArray(view.rows) && view.rows.length === listing.entries.length &&
            view.rows.every(row => row.kind !== 'parent' &&
              !(row.text || '').includes('//') &&
              !row.cells.some(c => (c.text || '').includes('//'))),
            'root rows synthesized parent or non-canonical path: ' +
            JSON.stringify(view.rows && view.rows.slice(0, 3)))

      r = await reqOk('od-root-refresh', { op: 'dir', view: rootSlashID, action: 'refresh' })
      listing = r.view.views.find(v => v.id === rootSlashID).listing
      check(r.path === '/' && listing.path === '/' &&
            (listing.parent === undefined || listing.parent === '') &&
            listing.entries.length > 0 &&
            listing.entries.every(e => e.path === '/' + e.name && !e.path.includes('//')),
            'root refresh listing not canonical: ' + JSON.stringify(listing).slice(0, 260))

      r = await reqOk('od-root-up', { op: 'dir', view: rootSlashID, action: 'up' })
      check(r.path === '/', 'up at / did not stay at /: ' + JSON.stringify(r).slice(0, 220))
      listing = r.view.views.find(v => v.id === rootSlashID).listing
      check(listing.path === '/' &&
            (listing.parent === undefined || listing.parent === '') &&
            listing.entries.every(e => e.path === '/' + e.name && !e.path.includes('//')),
            'up at / listing mismatch: ' + JSON.stringify(listing).slice(0, 260))

      const tmpIdx = listing.entries.findIndex(e => e.name === 'tmp' && e.kind === 'dir')

      check(tmpIdx >= 0, 'root listing missing /tmp dir entry')
      r = await reqOk('od-root-select-tmp', { op: 'dir', view: rootSlashID, action: 'select', index: tmpIdx })
      r = await reqOk('od-root-enter-tmp', { op: 'dir', view: rootSlashID, action: 'enter' })
      check(r.path === '/tmp', 'enter /tmp path mismatch: ' + JSON.stringify(r).slice(0, 220))
      listing = r.view.views.find(v => v.id === rootSlashID).listing
      check(listing.path === '/tmp' && listing.parent === '/' &&
            listing.entries.length > 0 &&
            listing.entries.every(e => e.path === '/tmp/' + e.name && !e.path.includes('//')),
            'root child listing not canonical: ' + JSON.stringify(listing).slice(0, 260))
      check(listing.selection && listing.selection.path.startsWith('/') &&
            listing.selection.path.includes('//') === false,
            'root child selection not canonical: ' + JSON.stringify(listing.selection))

      r = await reqOk('od-root-back-tmp', { op: 'dir', view: rootSlashID, action: 'back' })
      check(r.path === '/', 'back from /tmp to / failed: ' + JSON.stringify(r).slice(0, 220))
      listing = r.view.views.find(v => v.id === rootSlashID).listing
      check(listing.path === '/' &&
            (listing.parent === undefined || listing.parent === '') &&
            listing.entries.every(e => e.path === '/' + e.name && !e.path.includes('//')),
            'back root listing not canonical: ' + JSON.stringify(listing).slice(0, 260))

      r = await reqOk('od-root-reselect-tmp', { op: 'dir', view: rootSlashID, action: 'select', index: tmpIdx })
      r = await reqOk('od-root-enter-tmp2', { op: 'dir', view: rootSlashID, action: 'enter' })
      check(r.path === '/tmp', 'second enter /tmp failed: ' + JSON.stringify(r).slice(0, 220))
      r = await reqOk('od-root-child-up', { op: 'dir', view: rootSlashID, action: 'up' })
      check(r.path === '/', 'up from /tmp to / failed: ' + JSON.stringify(r).slice(0, 220))
      r = await reqOk('od-root-back-tmp2', { op: 'dir', view: rootSlashID, action: 'back' })
      check(r.path === '/tmp', 'back from / to /tmp failed: ' + JSON.stringify(r).slice(0, 220))
      r = await reqOk('od-root-back-root2', { op: 'dir', view: rootSlashID, action: 'back' })
      check(r.path === '/', 'second back to / failed: ' + JSON.stringify(r).slice(0, 220))

      r = await reqOk('od-root-mark-abs', { op: 'dir', view: rootSlashID, action: 'mark', path: '/tmp' })
      check(Array.isArray(r.marks) && r.marks.includes('/tmp') &&
            r.marks.every(m => !m.includes('//')),
            'root absolute mark not canonical: ' + JSON.stringify(r.marks))
      await reqOk('od-root-clear-marks', { op: 'dir', view: rootSlashID, action: 'clear-marks' })

      const revealTarget = Path.join(outside, 'outside-dir', 'deep.txt')
      const revealDir = Path.join(outside, 'outside-dir')

      r = await reqOk('od-root-reveal-abs', { op: 'dir', view: rootSlashID, action: 'reveal', path: revealTarget })
      check(r.ok === true && r.path === revealDir && r.target === revealTarget,
            'root absolute reveal mismatch: ' + JSON.stringify(r).slice(0, 260))
      listing = r.view.views.find(v => v.id === rootSlashID).listing
      check(listing.path === revealDir &&
            listing.parent === Path.dirname(revealDir) &&
            listing.selection && listing.selection.path === revealTarget &&
            listing.entries.every(e => e.path === revealDir + '/' + e.name && !e.path.includes('//')),
            'root absolute reveal listing not canonical: ' + JSON.stringify(listing).slice(0, 300))

      await reqErr('od-root-missing', { op: 'open-dir', base: 'workspace', path: Path.join(root, 'no-such-root-dir') },
                   [ 'event_failed' ], { noMutation: true })
      await reqErr('od-root-file', { op: 'open-dir', base: 'workspace', path: Path.join(work, 'a.txt') },
                   [ 'event_failed' ], { noMutation: true })
      if (Process.getuid && Process.getuid() !== 0)
        await reqErr('od-root-denied', { op: 'open-dir', base: 'workspace', path: '/root' },
                     [ 'event_failed' ], { noMutation: true })

      r = await reqOk('od-root-slash-reopen', { op: 'open-dir', base: 'workspace', path: '/' })
      listing = r.view.views.find(v => v.id === r.view_id).listing
      check(r.path === '/' && listing.path === '/' &&
            (listing.parent === undefined || listing.parent === '') &&
            listing.entries.length > 0 &&
            listing.entries.every(e => e.path === '/' + e.name && !e.path.includes('//')),
            'root reopen listing not canonical: ' + JSON.stringify(listing).slice(0, 260))
    }
    {
      rootReadOnly = new ServiceClient([
        '--protocol', 'stdio', '--protocol-version', '1',
        '--work', work, '--role', 'read-only',
        '--context-id', 'ctx-path-root-readonly', '--dir-watch-interval', '0',
        '--token-file', tokenPath,
      ])
      const roHello = await rootReadOnly.request(helloReq(token, 'read-only'))

      check(roHello.ok === true && roHello.context && roHello.context.role === 'read-only',
            'root read-only hello failed: ' + JSON.stringify(roHello).slice(0, 200))
      const roRes = await rootReadOnly.request({
        v: 1, id: 'ro-open-root', op: 'open-dir', base: 'workspace', path: '/', base_seq: roHello.seq,
      })

      check(roRes.ok === false && roRes.code === 'capability_denied' && roRes.seq === roHello.seq,
            'root read-only open-dir denial mismatch: ' + JSON.stringify(roRes).slice(0, 240))
      assertNoToken(roRes, 'ro-open-root')
      rootReadOnly.proc.stdin.end()
      const roExit = await rootReadOnly.waitExit()

      check(roExit.code === 0, 'root read-only exit want 0 got ' + JSON.stringify(roExit))
      check(rootReadOnly.allRaw.includes(token) === false &&
            rootReadOnly.stderr.includes(token) === false,
            'root read-only token leaked')
      rootReadOnly = null
    }
    {
      const absWatchDir = Path.join(root, 'abs-watch')

      Fs.mkdirSync(absWatchDir, { recursive: true })
      writeFile(Path.join(absWatchDir, 'initial.txt'), 'W\n')
      absWatcher = new ServiceClient([
        '--protocol', 'stdio', '--protocol-version', '1',
        '--work', work, '--role', 'command',
        '--context-id', 'ctx-path-abs-watch', '--dir-watch-interval', '50',
        '--token-file', tokenPath,
      ])
      const ah = await absWatcher.request(helloReq(token))

      check(ah.ok === true, 'absolute watcher hello failed')
      let aseq = ah.seq
      const aod = await absWatcher.request({
        v: 1, id: 'abs-watch-open', op: 'open-dir', base: 'workspace', path: absWatchDir, base_seq: aseq,
      })

      check(aod.ok === true && aod.view_id, 'absolute watcher open-dir failed: ' +
            JSON.stringify(aod).slice(0, 240))
      const absViewID = aod.view_id
      let absListing = aod.view.views.find(v => v.id === absViewID).listing

      check(absListing.path === absWatchDir && absListing.parent === Path.dirname(absWatchDir) &&
            absListing.entries.some(e => e.name === 'initial.txt' &&
              e.path === Path.join(absWatchDir, 'initial.txt')) &&
            absListing.entries.every(e => e.path === Path.join(absWatchDir, e.name) &&
              !e.path.includes('//')),
            'absolute watcher initial listing not canonical: ' +
            JSON.stringify(absListing).slice(0, 280))
      aseq = aod.seq
      const sub = await absWatcher.request({ v: 1, id: 'abs-watch-sub', op: 'subscribe', since_seq: aseq })

      check(sub.ok === true, 'absolute watcher subscribe failed')
      writeFile(Path.join(absWatchDir, 'new-watch.txt'), 'NEW-WATCH\n')
      const ev = await absWatcher.waitEvent(e => {
        const v = e.view && e.view.views && e.view.views.find(x => x.id === absViewID)

        return v && v.listing &&
          v.listing.entries.some(x => x.name === 'new-watch.txt')
      }, aseq + 1, 'absolute dir watcher event')
      const wl = ev.view.views.find(v => v.id === absViewID).listing

      check(wl.path === absWatchDir &&
            wl.entries.every(e => e.path === Path.join(absWatchDir, e.name) &&
              !e.path.includes('//')) &&
            wl.selection && wl.selection.path.startsWith(absWatchDir) &&
            !wl.selection.path.includes('//'),
            'absolute watcher event listing not canonical: ' + JSON.stringify(wl).slice(0, 300))
      assertNoToken(ev, 'abs-watch-event')
      check(absWatcher.stdoutText.includes(token) === false &&
            absWatcher.stderr.includes(token) === false,
            'absolute watcher capability token leaked')
      const aq = await absWatcher.request({ v: 1, id: 'abs-watch-quit', op: 'quit' })

      check(aq.ok === true, 'absolute watcher quit failed')
      const aexit = await absWatcher.waitExit()

      check(aexit.code === 0, 'absolute watcher exit code ' + JSON.stringify(aexit))
      absWatcher = null
    }

    // 4. Shell cwd outside paths: per-buffer cwd model refuses all explicit
    // shell-run cwd overrides with structured no-mutation errors (aa0620d).
    {
      for (const [ label, cwd ] of [
        [ 'shell-cwd-trav', '../outside' ],
        [ 'shell-cwd-abs', Path.join(outside, 'outside-dir') ],
        [ 'shell-cwd-missing', '../outside/missing-dir' ],
        [ 'shell-cwd-file', 'a.txt' ],
        [ 'shell-cwd-nul', 'bad\u0000cwd' ],
      ]) {
        const r = await reqErr(label, {
          op: 'shell-run', surface: 'shell', command: 'pwd', cwd,
        }, [ 'invalid_request' ], { noMutation: true })
        check(r.no_mutation === true, label + ' missing no_mutation')
      }
      check(!Fs.existsSync(Path.join(outside, 'cwd-proof.txt')) &&
            !Fs.existsSync(Path.join(outside, 'outside-dir', 'cwd-abs-proof.txt')),
            'refused shell cwd override wrote outside files')
    }

    // 5. workspace-search outside paths.
    {
      let r = await reqOk('search-trav', {
        op: 'workspace-search', base: 'workspace', query: 'NEEDLE', path: '../outside/search-dir',
      }, { stableSeq: true })

      check(r.match_count === 1 && r.matches.some(m => m.path.endsWith('needle.txt')),
            'workspace-search traversal mismatch: ' + JSON.stringify(r).slice(0, 300))
      r = await reqOk('search-abs', {
        op: 'workspace-search', base: 'workspace', query: 'NEEDLE', path: Path.join(outside, 'search-dir'),
      }, { stableSeq: true })
      check(r.match_count === 1, 'workspace-search absolute mismatch')
      r = await reqOk('search-sym', {
        op: 'workspace-search', base: 'workspace', query: 'DEEP-OUT', path: 'link-out-dir',
      }, { stableSeq: true })
      check(r.match_count === 1 && r.matches.some(m => m.path.endsWith('deep.txt')),
            'workspace-search symlink mismatch: ' + JSON.stringify(r).slice(0, 300))
      await reqErr('search-missing', {
        op: 'workspace-search', base: 'workspace', query: 'NEEDLE', path: '../outside/missing-dir',
      }, [ 'not_found' ])
      await reqErr('search-file', {
        op: 'workspace-search', base: 'workspace', query: 'NEEDLE', path: 'a.txt',
      }, [ 'invalid_request' ])
      await reqErr('search-nul', {
        op: 'workspace-search', base: 'workspace', query: 'NEEDLE', path: 'bad\u0000path',
      }, [ 'invalid_path' ])
    }

    // 6. goto-definition outside tag targets.
    {
      let r = await reqOk('goto-open', {
        op: 'open-file', base: 'workspace', path: 'goto-use.txt', line: 1, col: 1,
      })

      r = await reqOk('goto-outside', { op: 'goto-definition' })
      check(r.path === '../outside/secret.txt' && r.line === 1 &&
            r.view && r.view.buffer && r.view.buffer.text === secret,
            'goto-definition traversal tag mismatch: ' + JSON.stringify(r).slice(0, 300))
      await reqOk('goto-open-abs', {
        op: 'open-file', base: 'workspace', path: 'goto-use-abs.txt', line: 1, col: 1,
      })
      r = await reqOk('goto-abs', { op: 'goto-definition' })
      check(r.path === Path.join(outside, 'outside-dir', 'deep.txt') &&
            r.view && r.view.buffer && r.view.buffer.text === 'DEEP-OUT\n',
            'goto-definition absolute tag mismatch')
      await reqOk('goto-open-sym', {
        op: 'open-file', base: 'workspace', path: 'goto-use-sym.txt', line: 1, col: 1,
      })
      r = await reqOk('goto-sym', { op: 'goto-definition' })
      check(r.path === 'link-out-file' && r.view && r.view.buffer &&
            r.view.buffer.text === secret,
            'goto-definition symlink tag mismatch')
      await reqOk('goto-open-missing', {
        op: 'open-file', base: 'workspace', path: 'goto-use-missing.txt', line: 1, col: 1,
      })
      await reqErr('goto-missing-target', { op: 'goto-definition' }, [ 'tag_unreadable' ])
    }

    // 7. Legacy v0 core path attempts use the same OS path policy.
    {
      const cp = spawnSync(binary, [ '--protocol', 'stdio', '--work', work ], {
        input: '{"op":"open","path":"link-out-file"}\n' +
               '{"op":"open","path":"../outside/secret.txt"}\n' +
               '{"op":"open","path":"link-inside"}\n' +
               '{"op":"open","path":"../outside/missing.txt"}\n',
        encoding: 'utf8',
      })
      const lines = cp.stdout.trim().split('\n').map(l => JSON.parse(l))

      check(cp.status === 0 && lines.length === 4, 'v0 path probe failed: ' + cp.stderr)
      check(lines[0].ok === true, 'v0 symlink outside open failed: ' + JSON.stringify(lines[0]))
      check(lines[1].ok === true, 'v0 traversal outside open failed: ' + JSON.stringify(lines[1]))
      check(lines[2].ok === true, 'v0 inside symlink open failed: ' + JSON.stringify(lines[2]))
      check(lines[3].ok === false && !/escapes workspace/.test(lines[3].error || ''),
            'v0 missing path error mismatch: ' + JSON.stringify(lines[3]))
    }

    // 8. Watcher follows an outside/symlinked Dir view.
    {
      const watchRoot = Path.join(root, 'watch')
      const watchWork = Path.join(Path.dirname(watchRoot), 'watch-work')
      const watchOutside = Path.join(Path.dirname(watchRoot), 'watch-outside')
      const watchRuntime = Path.join(watchRoot, 'runtime')
      const watchTokenPath = Path.join(watchRuntime, 'token')

      Fs.mkdirSync(watchWork, { recursive: true })
      Fs.mkdirSync(watchOutside, { recursive: true })
      Fs.mkdirSync(watchRuntime, { recursive: true, mode: 0o700 })
      Fs.chmodSync(watchRuntime, 0o700)
      Fs.writeFileSync(watchTokenPath, token + '\n', { mode: 0o600 })
      writeFile(Path.join(watchOutside, 'initial.txt'), 'W\n')
      Fs.symlinkSync(watchOutside, Path.join(watchWork, 'watch-link'))
      watcher = new ServiceClient([
        '--protocol', 'stdio', '--protocol-version', '1',
        '--work', watchWork, '--role', 'command',
        '--context-id', 'ctx-path-watch', '--dir-watch-interval', '50',
        '--token-file', watchTokenPath,
      ])
      const wh = await watcher.request(helloReq(token))

      check(wh.ok === true, 'watcher hello failed')
      let wseq = wh.seq
      const od = await watcher.request({
        v: 1, id: 'watch-open', op: 'open-dir', base: 'workspace', path: 'watch-link', base_seq: wseq,
      })

      check(od.ok === true && od.view_id, 'watcher open outside symlink failed')
      const viewID = od.view_id

      wseq = od.seq
      const sub = await watcher.request({ v: 1, id: 'watch-sub', op: 'subscribe', since_seq: wseq })

      check(sub.ok === true, 'watcher subscribe failed')
      Fs.writeFileSync(Path.join(watchOutside, 'new-watch.txt'), 'WATCH-NEW\n')
      const ev = await watcher.waitEvent(e => {
        const view = e.view && e.view.views && e.view.views.find(v => v.id === viewID)

        return view && view.listing &&
          view.listing.entries.some(x => x.name === 'new-watch.txt')
      }, wseq + 1, 'outside symlink dir watcher event')

      assertNoToken(ev, 'watch-event')
      check(ev.seq > wseq && !JSON.stringify(ev).includes('WATCH-NEW'),
            'watcher event content leaked or did not advance')
      const q = await watcher.request({ v: 1, id: 'watch-quit', op: 'quit' })

      check(q.ok === true, 'watcher quit failed')
      const wexit = await watcher.waitExit()

      check(wexit.code === 0, 'watcher exit code ' + JSON.stringify(wexit))
      watcher = null
    }

    // 9. Global token non-leak and clean shutdown.
    check(client.allRaw.includes(token) === false &&
          client.stdoutText.includes(token) === false &&
          client.stderr.includes(token) === false,
          'capability token leaked in service output')
    const beforeQuit = await client.request({ v: 1, id: 'final-state', op: 'state' })

    check(beforeQuit.ok === true && JSON.stringify(beforeQuit).includes(token) === false,
          'capability token leaked into state/frame/view')
    const quit = await client.request({ v: 1, id: 'quit', op: 'quit' })

    check(quit.ok === true, 'quit failed: ' + JSON.stringify(quit).slice(0, 200))
    const exit = await client.waitExit()

    check(exit.code === 0, 'service exit want 0 got ' + JSON.stringify(exit))
    client = null
    console.log('path-access-check: PASS outside path attempts (absolute, .., symlink file+dir) ' +
                'for open/open-file/save/save-as/revert/open-dir/dir mark-copy-delete-chmod-touch-' +
                'link-reveal/watcher/shell-cwd/search/goto-definition, root/absolute canonical ' +
                'Dir listing/navigation/back/up/reveal/marks/read-only/watcher, OS-denied no-mutation, ' +
                'legacy v0, token non-leak')
  }
  finally {
    if (rootReadOnly)
      rootReadOnly.kill()
    if (absWatcher)
      absWatcher.kill()
    if (watcher)
      watcher.kill()
    if (client)
      client.kill()
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('path-access-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
