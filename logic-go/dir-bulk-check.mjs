#!/usr/bin/env node

// M6-T5 Dir mark consistency + bulk marked ops acceptance check:
// rename/delete/copy mark maintenance, delete-marks/copy-marks success and
// structured denials, stale base_seq/marks no-op, read-only denial, marks
// survive watcher/restore, canonical state/frame unchanged, token/secret
// non-leak, clean shutdown.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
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

function raceTimeout(promise, ms, onTimeout) {
  let timer
  const deadline = new Promise((resolve, reject) => {
    timer = setTimeout(() => {
      if (typeof onTimeout == 'function') {
        try {
          onTimeout()
        }
        catch (err) {
          reject(err)
        }
      }
      else {
        resolve(onTimeout)
      }
    }, ms)
  })
  return Promise.race([ promise, deadline ]).finally(() => clearTimeout(timer))
}

async function waitForFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-bulk-' + name + '-'))
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing view ' + viewID + ': ' + JSON.stringify(response).slice(0, 300))
  return v.listing
}

function snapshotTree(root) {
  const out = []

  function walk(rel) {
    const full = rel ? Path.join(root, rel) : root
    let st

    try {
      st = Fs.lstatSync(full)
    }
    catch (err) {
      out.push(rel + ':missing')
      return
    }
    const kind = st.isSymbolicLink() ? 'l' : st.isDirectory() ? 'd' : 'f'
    let extra = ''

    if (kind === 'l')
      extra = Fs.readlinkSync(full)
    else if (kind === 'f')
      extra = (st.mode & 0o777) + ':' + Fs.readFileSync(full, 'utf8')
    out.push(rel + ':' + kind + ':' + extra)
    if (kind === 'd') {
      for (const name of Fs.readdirSync(full).sort())
        walk(rel ? rel + '/' + name : name)
    }
  }

  walk('')
  return out.join('\n')
}

class LineClient {
  constructor(streams) {
    this.lines = []
    this.events = []
    this.allRaw = []
    this.waiters = []
    this.buffer = ''
    this.fatal = null
    this.closed = false
    streams.stdout.setEncoding('utf8')
    streams.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.allRaw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(item)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(w => pred(w.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred: l => pred(l.value),
        rejectFatal: opts.rejectFatal === true,
        resolve: item => { clearTimeout(timer); resolve(item) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.sendRaw(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })

    return item.value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(
      v => v && v.type === 'event' && pred(v),
      description || 'event', timeoutMs, { rejectFatal: true })

    return item.value
  }
}

class StdioClient extends LineClient {
  constructor(args) {
    const child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })

    super({ stdout: child.stdout })
    this.child = child
    this.stderr = ''
    child.stderr.setEncoding('utf8')
    child.stderr.on('data', c => { this.stderr += c })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      child.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  sendRaw(text) {
    if (this.child.stdin.destroyed)
      throw new Error('stdio already closed')
    this.child.stdin.write(text)
  }

  endStdin() {
    this.child.stdin.end()
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer

    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('stdio: timeout waiting for exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return r
  }
}

class SocketClient extends LineClient {
  constructor(socketPath) {
    const holder = { stdout: { setEncoding() {}, on() {} } }

    super(holder)
    this.socket = Net.createConnection({ path: socketPath })
    this.buffer = ''
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.allRaw.push(raw)
        const value = JSON.parse(raw)
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
    this.socket.on('close', () => { this.closed = true; this.wake() })
    this.socket.on('error', () => { this.wake() })
    this.connectPromise = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
  }

  async connect() {
    await this.connectPromise
    return this
  }

  sendRaw(text) {
    this.socket.write(text)
  }

  destroy() {
    this.socket.destroy()
  }
}

function helloReq(role = 'edit', id = 'h') {
  return { v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role }
}

function sortedMarks(value) {
  return [ ...value ].sort().join(',')
}

async function testMarkConsistency(root) {
  const work = Path.join(root, 'work-mark')

  Fs.mkdirSync(Path.join(work, 'dir1', 'nested'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'copydir', 'sub'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'xdir'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'file.txt'), 'FILE\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'other.txt'), 'OTHER\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'copy-src.txt'), 'COPYS\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'dir1', 'child.txt'), 'CHILD\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'dir1', 'nested', 'deep.txt'), 'DEEP\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'copydir', 'a.txt'), 'A\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'copydir', 'sub', 'b.txt'), 'B\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'xdir', 'inner.txt'), 'X\n', 'utf8')
  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '0',
  ])

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'mark consistency hello failed')
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'mark consistency open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    r = await svc.request({ v: 1, id: 's0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame

    for (const [ id, path ] of [
      [ 'm1', 'file.txt' ],
      [ 'm2', 'dir1' ],
      [ 'm3', 'dir1/child.txt' ],
      [ 'm4', 'dir1/nested/deep.txt' ],
    ]) {
      r = await svc.request({ v: 1, id, op: 'dir', action: 'mark', path, base_seq: seq })
      check(r.ok === true && r.seq === seq + 1, id + ' mark failed: ' + JSON.stringify(r).slice(0, 300))
      seq = r.seq
    }
    check(sortedMarks(r.marks) === 'dir1,dir1/child.txt,dir1/nested/deep.txt,file.txt',
          'initial marks mismatch: ' + JSON.stringify(r.marks))

    // Rename directory remaps exact mark and descendant prefixes.
    r = await svc.request({ v: 1, id: 'rdir', op: 'dir', action: 'rename', from: 'dir1', to: 'dir2', base_seq: seq })
    check(r.ok === true && r.target === 'dir2' && r.seq === seq + 1 &&
          sortedMarks(r.marks) === 'dir2,dir2/child.txt,dir2/nested/deep.txt,file.txt',
          'directory rename did not remap marks: ' + JSON.stringify(r).slice(0, 400))
    check(!Fs.existsSync(Path.join(work, 'dir1')) &&
          Fs.readFileSync(Path.join(work, 'dir2', 'nested', 'deep.txt'), 'utf8') === 'DEEP\n',
          'directory rename filesystem mismatch')
    seq = r.seq

    // Rename file remaps only its exact mark.
    r = await svc.request({ v: 1, id: 'rfile', op: 'dir', action: 'rename', from: 'file.txt', to: 'renamed.txt', base_seq: seq })
    check(r.ok === true && r.target === 'renamed.txt' && r.seq === seq + 1 &&
          sortedMarks(r.marks) === 'dir2,dir2/child.txt,dir2/nested/deep.txt,renamed.txt',
          'file rename did not remap mark: ' + JSON.stringify(r.marks))
    seq = r.seq

    // Rename from one listing view remaps marks stored in another view too.
    r = await svc.request({ v: 1, id: 'odx', op: 'open-dir', base: 'workspace', path: 'xdir' })
    check(r.ok === true && r.view_id, 'open-dir xdir failed')
    const xID = r.view_id
    seq = r.seq
    r = await svc.request({ v: 1, id: 'mx', op: 'dir', view: xID, action: 'mark', path: 'inner.txt', base_seq: seq })
    check(r.ok === true && r.marks.join(',') === 'xdir/inner.txt', 'cross-view mark failed: ' + JSON.stringify(r.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'rx', op: 'dir', view: dirID, action: 'rename', from: 'xdir', to: 'ydir', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1, 'cross-view rename failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'vx', op: 'view' })
    check(viewListing(r, xID).marks.join(',') === 'ydir/inner.txt',
          'cross-view marks stale after rename: ' + JSON.stringify(viewListing(r, xID).marks))

    // Copy leaves source marks intact and does not mark destination copies.
    r = await svc.request({ v: 1, id: 'm5', op: 'dir', view: dirID, action: 'mark', path: 'copy-src.txt', base_seq: seq })
    check(r.ok === true, 'mark copy-src failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'm6', op: 'dir', view: dirID, action: 'mark', path: 'copydir', base_seq: seq })
    check(r.ok === true, 'mark copydir failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'm7', op: 'dir', view: dirID, action: 'mark', path: 'copydir/a.txt', base_seq: seq })
    check(r.ok === true, 'mark copydir/a.txt failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const beforeCopyMarks = sortedMarks(r.marks)

    r = await svc.request({ v: 1, id: 'cpf', op: 'dir', view: dirID, action: 'copy', from: 'copy-src.txt', to: 'copy-dst.txt', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          Fs.readFileSync(Path.join(work, 'copy-dst.txt'), 'utf8') === 'COPYS\n',
          'file copy failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    check(sortedMarks(r.marks) === beforeCopyMarks &&
          r.marks.includes('copy-src.txt') && r.marks.includes('copy-dst.txt') == false,
          'copy did not keep source marks/non-additive semantics: ' + JSON.stringify(r.marks))
    r = await svc.request({ v: 1, id: 'cpd', op: 'dir', view: dirID, action: 'copy', from: 'copydir', to: 'copydir2', recursive: true, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          Fs.readFileSync(Path.join(work, 'copydir2', 'sub', 'b.txt'), 'utf8') === 'B\n',
          'dir copy failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    check(sortedMarks(r.marks) === beforeCopyMarks &&
          r.marks.includes('copydir') && r.marks.includes('copydir/a.txt') &&
          r.marks.includes('copydir2') == false,
          'dir copy changed source marks: ' + JSON.stringify(r.marks))

    // Delete prunes exact and descendant marks.
    r = await svc.request({ v: 1, id: 'del-dir', op: 'dir', view: dirID, action: 'delete', path: 'dir2', recursive: true, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          r.marks.every(m => m !== 'dir2' && m.startsWith('dir2/') == false) &&
          r.marks.includes('renamed.txt'),
          'dir delete left stale marks: ' + JSON.stringify(r.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'del-file', op: 'dir', view: dirID, action: 'delete', path: 'renamed.txt', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.marks.includes('renamed.txt') == false,
          'file delete left stale mark: ' + JSON.stringify(r.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'del-copy', op: 'dir', view: dirID, action: 'delete', path: 'copydir', recursive: true, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 &&
          r.marks.join(',') === 'copy-src.txt',
          'dir delete did not prune descendant marks: ' + JSON.stringify(r.marks))
    seq = r.seq

    r = await svc.request({ v: 1, id: 's1', op: 'state' })
    check(r.state === state0 && r.frame === frame0 && r.seq === seq,
          'canonical state/frame changed by mark/rename/delete/copy ops')
    svc.endStdin()
    const exit = await svc.waitExit()

    check(exit.code === 0, 'mark consistency exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-bulk-check: PASS mark/rename/delete/copy maintenance incl descendant dirs/cross-view/non-additive copy')
}

async function testBulkOps(root) {
  const work = Path.join(root, 'work-bulk')
  const outside = Path.join(root, 'outside-bulk')

  Fs.mkdirSync(Path.join(work, 'dest'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'dest2'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'dest3'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'mdir'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'symdir'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'd1'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'd2'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'delroot', 'nested'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'emptydir'), { recursive: true })
  Fs.mkdirSync(Path.join(work, 'rodir'), { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'm1.txt'), 'ONE\n', 'utf8')
  Fs.chmodSync(Path.join(work, 'm1.txt'), 0o640)
  Fs.writeFileSync(Path.join(work, 'm2.txt'), 'TWO\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'm3.txt'), 'THREE\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'ok.txt'), 'OK\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'keep.txt'), 'KEEP\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'stale.txt'), 'STALE\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'mdir', 'inner.txt'), 'INNER\n', 'utf8')
  Fs.chmodSync(Path.join(work, 'mdir'), 0o750)
  Fs.writeFileSync(Path.join(work, 'd1', 'same.txt'), 'S1\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'd2', 'same.txt'), 'S2\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'delroot', 'inner.txt'), 'DELINNER\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'delroot', 'nested', 'deep.txt'), 'DELDEEP\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'rodir', 'rofile.txt'), 'RO\n', 'utf8')
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE-BULK-SECRET\n', 'utf8')
  Fs.symlinkSync('m1.txt', Path.join(work, 'internal-link'))
  Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'symdir', 'link'))
  Fs.symlinkSync(outside, Path.join(work, 'escape-link'))

  const svc = new StdioClient([
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '0',
  ])
  let reqCounter = 0

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'bulk hello failed')
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'bulk open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    r = await svc.request({ v: 1, id: 's0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame

    const getMarks = async () => {
      reqCounter++
      const res = await svc.request({ v: 1, id: 'marks' + reqCounter, op: 'view' })

      return viewListing(res, dirID).marks
    }
    const expectErr = async (id, fields, codes) => {
      const beforeSeq = seq
      const beforeWork = snapshotTree(work)
      const beforeOut = snapshotTree(outside)
      const beforeMarks = (await getMarks()).join(',')

      const res = await svc.request({ v: 1, id, op: 'dir', view: dirID, base_seq: seq, ...fields })

      check(res.ok === false && codes.includes(res.code),
            id + ' want code ' + codes.join('/') + ' got ' + JSON.stringify(res).slice(0, 400))
      check(res.seq === beforeSeq, id + ' error bumped seq')
      check(snapshotTree(work) === beforeWork, id + ' mutated workspace on error')
      check(snapshotTree(outside) === beforeOut, id + ' mutated outside on error')
      check((await getMarks()).join(',') === beforeMarks, id + ' changed marks on error')
      check(JSON.stringify(res).includes('OUTSIDE-BULK-SECRET') == false, id + ' leaked outside secret')
      return res
    }
    const okDir = async (id, fields) => {
      const before = seq
      const res = await svc.request({ v: 1, id, op: 'dir', view: dirID, base_seq: seq, ...fields })

      check(res.ok === true, id + ' failed: ' + JSON.stringify(res).slice(0, 400))
      check(res.seq === before + 1, id + ' did not bump seq exactly once: ' + before + ' -> ' + res.seq)
      seq = res.seq
      return res
    }
    const markPaths = async (id, paths) => {
      let res

      for (let i = 0; i < paths.length; i++)
        res = await okDir(id + '-' + i, { action: 'mark', path: paths[ i ] })
      return res
    }

    // Empty marks / unknown action / invalid args: structured errors, no mutation.
    await expectErr('empty-del', { action: 'delete-marks' }, [ 'invalid_request' ])
    await expectErr('empty-cp', { action: 'copy-marks', to: 'dest' }, [ 'invalid_request' ])
    await expectErr('unknown-action', { action: 'bogus-action' }, [ 'invalid_request' ])

    // copy-marks success: bytes/modes, source marks intact, destinations unmarked.
    await markPaths('mark-cp', [ 'm1.txt', 'm2.txt' ])
    r = await okDir('cp-ok', { action: 'copy-marks', to: 'dest' })
    check(r.action === 'copy-marks' && r.marks.join(',') === 'm1.txt,m2.txt',
          'copy-marks response mismatch: ' + JSON.stringify(r).slice(0, 300))
    check(Fs.readFileSync(Path.join(work, 'dest', 'm1.txt'), 'utf8') === 'ONE\n' &&
          (Fs.statSync(Path.join(work, 'dest', 'm1.txt')).mode & 0o777) === 0o640 &&
          Fs.readFileSync(Path.join(work, 'dest', 'm2.txt'), 'utf8') === 'TWO\n',
          'copy-marks file content/mode mismatch')
    check(Fs.existsSync(Path.join(work, 'm1.txt')) && Fs.existsSync(Path.join(work, 'm2.txt')),
          'copy-marks removed sources')
    check((await getMarks()).join(',') === 'm1.txt,m2.txt',
          'copy-marks changed source marks')
    await expectErr('cp-missing-to', { action: 'copy-marks' }, [ 'invalid_request' ])
    await expectErr('cp-bad-to-type', { action: 'copy-marks', to: 5 }, [ 'invalid_request' ])
    await expectErr('cp-rec-type', { action: 'copy-marks', to: 'dest', recursive: 'yes' }, [ 'invalid_request' ])
    await expectErr('cp-to-missing', { action: 'copy-marks', to: 'missing-dest' }, [ 'not_found', 'invalid_path' ])
    await expectErr('cp-to-file', { action: 'copy-marks', to: 'm1.txt' }, [ 'invalid_path' ])
    await expectErr('cp-to-trav', { action: 'copy-marks', to: '../missing-dest' }, [ 'not_found' ])
    await expectErr('cp-to-abs', { action: 'copy-marks', to: Path.join(outside, 'missing-abs') }, [ 'not_found' ])
    await expectErr('cp-to-nul', { action: 'copy-marks', to: 'bad\u0000dest' }, [ 'invalid_path' ])
    await expectErr('cp-to-symlink-parent', { action: 'copy-marks', to: 'escape-link/missing-sub' }, [ 'not_found' ])

    // Positive outside destinations by traversal, absolute path, and symlink dir.
    for (const name of [ 'bulk-trav', 'bulk-abs', 'sym-dest' ])
      Fs.mkdirSync(Path.join(outside, name), { recursive: true })
    for (const [ id, to ] of [
      [ 'cp-outside-trav', '../outside-bulk/bulk-trav' ],
      [ 'cp-outside-abs', Path.join(outside, 'bulk-abs') ],
      [ 'cp-outside-sym', 'escape-link/sym-dest' ],
    ]) {
      r = await okDir(id, { action: 'copy-marks', to })
      const baseName = id == 'cp-outside-trav' ? 'bulk-trav'
        : id == 'cp-outside-abs' ? 'bulk-abs' : 'sym-dest'

      check(Fs.readFileSync(Path.join(outside, baseName, 'm1.txt'), 'utf8') === 'ONE\n' &&
            Fs.readFileSync(Path.join(outside, baseName, 'm2.txt'), 'utf8') === 'TWO\n' &&
            r.marks.join(',') === 'm1.txt,m2.txt',
            id + ' outside copy mismatch')
    }

    // Directories require recursive:true.
    r = await markPaths('mark-cpdir', [ 'mdir' ])
    check(r.marks.join(',') === 'm1.txt,m2.txt,mdir', 'mark mdir order mismatch: ' + JSON.stringify(r.marks))
    await expectErr('cp-dir-norec', { action: 'copy-marks', to: 'dest2' }, [ 'invalid_request' ])
    r = await okDir('cp-dir-rec', { action: 'copy-marks', to: 'dest2', recursive: true })
    check(Fs.readFileSync(Path.join(work, 'dest2', 'mdir', 'inner.txt'), 'utf8') === 'INNER\n' &&
          (Fs.statSync(Path.join(work, 'dest2', 'mdir')).mode & 0o777) === 0o750 &&
          r.marks.includes('mdir') && r.marks.includes('dest/mdir') == false,
          'copy-marks recursive dir mismatch: ' + JSON.stringify(r).slice(0, 300))

    // Destination conflict prevalidates all marks: no partial copies.
    r = await okDir('clear-1', { action: 'clear-marks' })
    check(r.marks.length === 0, 'clear-1 failed')
    await markPaths('mark-conf', [ 'm2.txt', 'm3.txt' ])
    await expectErr('cp-conflict', { action: 'copy-marks', to: 'dest', recursive: true }, [ 'already_exists' ])
    check(!Fs.existsSync(Path.join(work, 'dest', 'm3.txt')) &&
          Fs.readFileSync(Path.join(work, 'dest', 'm2.txt'), 'utf8') === 'TWO\n',
          'copy-marks conflict produced partial copies')

    // Duplicate basenames conflict before copying.
    r = await okDir('clear-2', { action: 'clear-marks' })
    await markPaths('mark-dup', [ 'd1/same.txt', 'd2/same.txt' ])
    await expectErr('cp-dup-base', { action: 'copy-marks', to: 'dest' }, [ 'already_exists' ])
    check(!Fs.existsSync(Path.join(work, 'dest', 'same.txt')), 'duplicate basename copy created file')

    // Symlink source / symlink in source tree denied without mutation.
    r = await okDir('clear-3', { action: 'clear-marks' })
    await markPaths('mark-sym', [ 'internal-link' ])
    await expectErr('cp-sym-src', { action: 'copy-marks', to: 'dest' }, [ 'invalid_path' ])
    check(!Fs.existsSync(Path.join(work, 'dest', 'internal-link')), 'symlink source copied')
    r = await okDir('clear-4', { action: 'clear-marks' })
    await markPaths('mark-symdir', [ 'symdir' ])
    await expectErr('cp-sym-tree', { action: 'copy-marks', to: 'dest', recursive: true }, [ 'invalid_path' ])
    check(!Fs.existsSync(Path.join(work, 'dest', 'symdir')), 'symlink tree directory created')

    // Root/control mark paths are rejected; outside traversal/absolute marks
    // are attempted normally as path attempts.
    r = await okDir('clear-5', { action: 'clear-marks' })
    for (const [ id, path ] of [
      [ 'bad-mark-dot', '.' ],
      [ 'bad-mark-nul', 'bad\u0000name' ],
    ])
      await expectErr(id, { action: 'mark', path }, [ 'invalid_path' ])
    r = await okDir('good-mark-dotdot', { action: 'mark', path: '..' })
    check(r.marks.includes('..'), 'mark .. failed: ' + JSON.stringify(r.marks))
    r = await okDir('good-mark-trav', { action: 'mark', path: '../outside-bulk/secret.txt' })
    check(r.marks.includes('../outside-bulk/secret.txt'), 'mark outside traversal failed')
    r = await okDir('good-mark-abs', { action: 'mark', path: Path.join(outside, 'secret.txt') })
    check(r.marks.includes(Path.join(outside, 'secret.txt')), 'mark absolute outside failed')
    await okDir('clear-5b', { action: 'clear-marks' })

    // Stale base_seq denies both bulk actions with no mutation.
    await markPaths('mark-stale-seq', [ 'm1.txt' ])
    const staleSeq = seq - 1
    await expectErr('cp-stale-seq', { action: 'copy-marks', to: 'dest3', base_seq: staleSeq }, [ 'conflict' ])
    await expectErr('del-stale-seq', { action: 'delete-marks', recursive: true, base_seq: staleSeq }, [ 'conflict' ])
    check(!Fs.existsSync(Path.join(work, 'dest3', 'm1.txt')), 'stale copy-marks mutated destination')

    // Stale mark (externally deleted target) denies both bulk actions, no partial.
    await markPaths('mark-stale-target', [ 'stale.txt' ])
    Fs.rmSync(Path.join(work, 'stale.txt'))
    await expectErr('del-stale-mark', { action: 'delete-marks', recursive: true }, [ 'not_found' ])
    check(Fs.existsSync(Path.join(work, 'm1.txt')), 'delete-marks deleted other mark despite stale mark')
    await expectErr('cp-stale-mark', { action: 'copy-marks', to: 'dest3' }, [ 'not_found' ])
    check(!Fs.existsSync(Path.join(work, 'dest3', 'm1.txt')), 'copy-marks partially copied before stale mark error')
    await okDir('clear-stale', { action: 'clear-marks' })

    // Non-empty directory without recursive denies and prevalidates all marks.
    await markPaths('mark-nonempty', [ 'ok.txt', 'mdir' ])
    await expectErr('del-nonempty', { action: 'delete-marks' }, [ 'not_empty' ])
    check(Fs.existsSync(Path.join(work, 'ok.txt')) && Fs.existsSync(Path.join(work, 'mdir')),
          'delete-marks non-empty denial deleted files')
    await okDir('clear-nonempty', { action: 'clear-marks' })

    // Empty directory still requires recursive:true for delete-marks.
    await markPaths('mark-empty', [ 'emptydir' ])
    await expectErr('del-empty-norec', { action: 'delete-marks' }, [ 'invalid_request' ])
    await okDir('clear-empty', { action: 'clear-marks' })

    // delete-marks success prunes marked paths and descendant marks; seq++ once.
    await markPaths('mark-del', [ 'delroot', 'delroot/inner.txt' ])
    r = await okDir('del-ok', { action: 'delete-marks', recursive: true })
    check(r.action === 'delete-marks' && r.marks.length === 0,
          'delete-marks response mismatch: ' + JSON.stringify(r).slice(0, 300))
    check(!Fs.existsSync(Path.join(work, 'delroot')), 'delete-marks left filesystem entries')
    check(viewListing(r, dirID).cursor >= 0, 'delete-marks cursor not clamped')

    // Read-only role denies bulk actions with no mutation.
    const ro = new StdioClient([
      '--protocol', 'stdio', '--protocol-version', '1',
      '--work', work, '--role', 'read-only', '--dir-watch-interval', '0',
    ])

    try {
      let rr = await ro.request(helloReq('read-only', 'h-ro'))

      check(rr.ok === true && rr.context.role === 'read-only', 'read-only hello failed')
      const roSeq = rr.seq
      const roWork = snapshotTree(work)

      for (const [ id, fields ] of [
        [ 'ro-del-marks', { action: 'delete-marks', recursive: true } ],
        [ 'ro-cp-marks', { action: 'copy-marks', to: 'dest' } ],
      ]) {
        rr = await ro.request({ v: 1, id, op: 'dir', ...fields, base_seq: roSeq })
        check(rr.ok === false && rr.code === 'capability_denied' && rr.seq === roSeq,
              id + ' read-only denial mismatch: ' + JSON.stringify(rr).slice(0, 300))
        check(snapshotTree(work) === roWork, id + ' read-only denial mutated workspace')
      }
      ro.endStdin()
      const roExit = await ro.waitExit()

      check(roExit.code === 0, 'read-only exit want 0 got ' + JSON.stringify(roExit))
    }
    catch (err) {
      ro.child.kill('SIGKILL')
      throw err
    }

    // Filesystem permission denials for bulk copy/delete (skip if root).
    if (Process.getuid() !== 0) {
      Fs.chmodSync(Path.join(work, 'dest2'), 0o555)
      try {
        await markPaths('mark-ro-cp', [ 'keep.txt' ])
        await expectErr('cp-ro-dest', { action: 'copy-marks', to: 'dest2' }, [ 'event_failed' ])
        check(!Fs.existsSync(Path.join(work, 'dest2', 'keep.txt')), 'read-only dest copy created file')
        await okDir('clear-ro-cp', { action: 'clear-marks' })
      }
      finally {
        Fs.chmodSync(Path.join(work, 'dest2'), 0o755)
      }
      Fs.chmodSync(Path.join(work, 'rodir'), 0o555)
      try {
        await markPaths('mark-ro-del', [ 'rodir/rofile.txt' ])
        await expectErr('del-ro-parent', { action: 'delete-marks' }, [ 'event_failed' ])
        check(Fs.existsSync(Path.join(work, 'rodir', 'rofile.txt')), 'read-only parent delete removed file')
        await okDir('clear-ro-del', { action: 'clear-marks' })
      }
      finally {
        Fs.chmodSync(Path.join(work, 'rodir'), 0o755)
      }
    }

    r = await svc.request({ v: 1, id: 's1', op: 'state' })
    check(r.state === state0 && r.frame === frame0 && r.seq === seq,
          'canonical state/frame changed by bulk dir ops')
    check(JSON.stringify(svc.allRaw).includes('OUTSIDE-BULK-SECRET') == false &&
          svc.stderr.includes('OUTSIDE-BULK-SECRET') == false,
          'outside secret leaked in bulk responses/stderr')
    svc.endStdin()
    const exit = await svc.waitExit()

    check(exit.code === 0, 'bulk exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-bulk-check: PASS delete-marks/copy-marks success/conflict/non-empty/escape/symlink/root/stale/read-only/no-partial')
}

async function testWatcherRestore(root) {
  const work = Path.join(root, 'work-wr')
  const restoreFile = Path.join(root, 'restore-bulk.json')

  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'A\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'b.txt'), 'B\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'sub', 'c.txt'), 'C\n', 'utf8')
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command',
    '--dir-watch-interval', '50', '--restore-file', restoreFile,
  ]
  let svc = new StdioClient(args)

  try {
    let r = await svc.request(helloReq('command', 'h'))

    check(r.ok === true, 'watcher/restore hello failed')
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'watcher/restore open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    r = await svc.request({ v: 1, id: 'st0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame

    r = await svc.request({ v: 1, id: 'm1', op: 'dir', action: 'mark', path: 'a.txt', base_seq: seq })
    check(r.ok === true, 'mark a.txt failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'm2', op: 'dir', action: 'mark', path: 'sub/c.txt', base_seq: seq })
    check(r.ok === true && r.marks.join(',') === 'a.txt,sub/c.txt',
          'mark nested failed: ' + JSON.stringify(r.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'rs', op: 'restore-save' })
    check(r.ok === true && Fs.existsSync(restoreFile), 'restore-save failed: ' + JSON.stringify(r).slice(0, 300))
    const saved = JSON.parse(Fs.readFileSync(restoreFile, 'utf8'))
    const savedListing = saved.views.find(v => v.kind === 'listing').listing

    check(savedListing.marks.join(',') === 'a.txt,sub/c.txt',
          'restore file marks mismatch: ' + JSON.stringify(savedListing.marks))
    r = await svc.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true, 'first quit failed')
    let exit = await svc.waitExit()

    check(exit.code === 0, 'first watcher/restore exit want 0 got ' + JSON.stringify(exit))

    // Restart from restore: marks restored, watcher preserves them.
    svc = new StdioClient(args)
    r = await svc.request(helloReq('command', 'h2'))
    check(r.ok === true, 'restored hello failed')
    r = await svc.request({ v: 1, id: 'v0', op: 'view' })
    let listing = viewListing(r, dirID)

    check(listing.marks.join(',') === 'a.txt,sub/c.txt',
          'marks lost on restore: ' + JSON.stringify(listing.marks))
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'restored subscribe failed')
    Fs.writeFileSync(Path.join(work, 'd.txt'), 'D\n', 'utf8')
    let ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' && e.audit.actor === 'watcher', 'restored watch event')
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'a.txt,sub/c.txt' &&
          listing.entries.some(e => e.name === 'd.txt'),
          'watcher lost restored marks: ' + JSON.stringify(listing))
    seq = ev.seq

    // Rename after restore remaps marks, then watcher and another restore keep them.
    r = await svc.request({ v: 1, id: 'rsub', op: 'dir', view: dirID, action: 'rename', from: 'sub', to: 'sub2', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.marks.join(',') === 'a.txt,sub2/c.txt',
          'rename after restore did not remap marks: ' + JSON.stringify(r.marks))
    seq = r.seq
    Fs.writeFileSync(Path.join(work, 'e.txt'), 'E\n', 'utf8')
    ev = await svc.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'post-rename watch event')
    listing = viewListing(ev, dirID)
    check(listing.marks.join(',') === 'a.txt,sub2/c.txt' &&
          listing.entries.some(e => e.name === 'e.txt'),
          'watcher after rename lost marks: ' + JSON.stringify(listing))
    seq = ev.seq
    r = await svc.request({ v: 1, id: 'rs2', op: 'restore-save' })
    check(r.ok === true, 'second restore-save failed')
    r = await svc.request({ v: 1, id: 'q2', op: 'quit' })
    check(r.ok === true, 'second quit failed')
    exit = await svc.waitExit()
    check(exit.code === 0, 'second watcher/restore exit want 0 got ' + JSON.stringify(exit))

    svc = new StdioClient(args)
    r = await svc.request(helloReq('command', 'h3'))
    check(r.ok === true, 'third hello failed')
    r = await svc.request({ v: 1, id: 'v2', op: 'view' })
    listing = viewListing(r, dirID)
    check(listing.marks.join(',') === 'a.txt,sub2/c.txt',
          'remapped marks lost on second restore: ' + JSON.stringify(listing.marks))
    r = await svc.request({ v: 1, id: 'st1', op: 'state' })
    check(r.state === state0 && r.frame === frame0, 'canonical state/frame changed across restore')
    r = await svc.request({ v: 1, id: 'q3', op: 'quit' })
    check(r.ok === true, 'third quit failed')
    exit = await svc.waitExit()
    check(exit.code === 0, 'third watcher/restore exit want 0 got ' + JSON.stringify(exit))
  }
  catch (err) {
    if (svc)
      svc.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-bulk-check: PASS marks survive watcher/restore and post-rename restore')
}

async function startSocketService(root) {
  const base = Path.join(root, 'socket')
  const runtime = Path.join(base, 'runtime')
  const work = Path.join(base, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(Path.join(work, 'dest'), { recursive: true })
  Fs.writeFileSync(Path.join(work, 'secret.txt'), 'TOPSECRET-BULK-TOKEN\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'payload.txt'), 'PAYLOAD\n', 'utf8')
  const child = spawn(binary, [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', 'ctx-bulk', '--role', 'command', '--dir-watch-interval', '0',
  ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stderr = ''

  child.stderr.setEncoding('utf8')
  child.stderr.on('data', c => { stderr += c })
  let exitInfo = null
  const exitPromise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitInfo = { code, signal }
      resolve(exitInfo)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return {
    work, child, socketPath, token, stderr: () => stderr,
    exitPromise,
    exit: () => exitInfo,
  }
}

async function connectSocket(ctx, role, id) {
  const c = new SocketClient(ctx.socketPath)

  await c.connect()
  const res = await c.request({
    v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role, token: ctx.token,
  })

  check(res.ok === true, 'socket hello ' + role + ' failed: ' + JSON.stringify(res).slice(0, 300))
  return { c, res }
}

async function testSocketToken(root) {
  const ctx = await startSocketService(root)
  const clients = []

  try {
    const edit = await connectSocket(ctx, 'edit', 'h-edit')
    const cmd = await connectSocket(ctx, 'command', 'h-cmd')

    clients.push(edit.c, cmd.c)
    let seq = edit.res.seq
    let r = await edit.c.request({ v: 1, id: 's0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame

    r = await edit.c.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })
    check(r.ok === true && r.view_id, 'socket open-dir failed')
    const dirID = r.view_id

    seq = r.seq
    r = await edit.c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'socket subscribe failed')
    r = await edit.c.request({ v: 1, id: 'm1', op: 'dir', action: 'mark', path: 'secret.txt', base_seq: seq })
    check(r.ok === true, 'socket mark secret failed')
    seq = r.seq
    r = await edit.c.request({ v: 1, id: 'm2', op: 'dir', action: 'mark', path: 'payload.txt', base_seq: seq })
    check(r.ok === true, 'socket mark payload failed')
    seq = r.seq
    r = await edit.c.request({ v: 1, id: 'cp', op: 'dir', action: 'copy-marks', to: 'dest', base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.marks.join(',') === 'payload.txt,secret.txt',
          'socket copy-marks failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    const ev = await edit.c.waitEvent(e => e.seq === seq && e.type === 'event', 'socket bulk update event')

    check(viewListing(ev, dirID).marks.join(',') === 'payload.txt,secret.txt',
          'socket bulk event marks mismatch')
    r = await edit.c.request({ v: 1, id: 'del', op: 'dir', action: 'delete-marks', recursive: true, base_seq: seq })
    check(r.ok === true && r.seq === seq + 1 && r.marks.length === 0,
          'socket delete-marks failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    check(!Fs.existsSync(Path.join(ctx.work, 'secret.txt')) &&
          !Fs.existsSync(Path.join(ctx.work, 'payload.txt')) &&
          Fs.readFileSync(Path.join(ctx.work, 'dest', 'secret.txt'), 'utf8') === 'TOPSECRET-BULK-TOKEN\n',
          'socket bulk filesystem mismatch')
    r = await edit.c.request({ v: 1, id: 's1', op: 'state' })
    check(r.state === state0 && r.frame === frame0 && r.seq === seq,
          'socket canonical state/frame changed by bulk ops')

    r = await cmd.c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    const exit = await raceTimeout(ctx.exitPromise, 5000, () => fail('timeout waiting for socket shutdown'))

    check(exit.code === 0, 'socket exit want 0 got ' + JSON.stringify(exit))
    check(!Fs.existsSync(ctx.socketPath), 'socket not removed on clean quit')
    const allText = [
      ...edit.c.allRaw, ...cmd.c.allRaw, ctx.stderr(),
    ].join('\n')

    check(!allText.includes(ctx.token), 'capability token leaked in socket output/stderr')
    check(!allText.includes('TOPSECRET-BULK-TOKEN'), 'file content leaked in socket output/stderr')
  }
  catch (err) {
    for (const c of clients)
      c.destroy()
    if (ctx.exit() == null)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-bulk-check: PASS socket bulk ops/token+secret non-leak/clean quit')
}

async function main() {
  const root = tempRoot('all')

  try {
    check(Fs.existsSync(binary), 'service binary not found: ' + binary)
    await testMarkConsistency(root)
    await testBulkOps(root)
    await testWatcherRestore(root)
    await testSocketToken(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('dir-bulk-check: PASS all M6-T5 Dir mark/bulk acceptance checks')
}

main().catch(err => {
  console.error('dir-bulk-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
