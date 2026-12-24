#!/usr/bin/env node

// Focused bounded async VC/Git read service checks (todo 039): real git
// fixture repositories via stdio and Unix socket, info/status/log/diff modes,
// hunks/open_line, branch/HEAD/upstream/remote-without-URL summary, empty
// repo/non-git/binary/large/caps, read-only mutation denial, stale base_seq,
// timeout/cancel/concurrency, socket delivery/disconnect cleanup, and no
// token/secret/URL/stderr leakage.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

function fail(message) { throw new Error(message) }
function check(cond, message) { if (!cond) fail(message) }
function sleep(ms) { return new Promise(resolve => setTimeout(resolve, ms)) }
async function waitForFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs
  for (;;) {
    if (Fs.existsSync(path)) return
    if (Date.now() >= deadline) fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function git(dir, args) {
  const r = spawnSync('git', args, {
    cwd: dir, encoding: 'utf8',
    env: {
      ...Process.env,
      GIT_AUTHOR_NAME: 'VC Check', GIT_AUTHOR_EMAIL: 'vc@example.test',
      GIT_COMMITTER_NAME: 'VC Check', GIT_COMMITTER_EMAIL: 'vc@example.test',
      LC_ALL: 'C',
    },
  })
  if (r.error || r.status !== 0)
    fail('git ' + args.join(' ') + ' failed: ' + (r.error || r.stderr || r.stdout))
  return (r.stdout || '').trim()
}
function writeFile(dir, rel, data) {
  const full = Path.join(dir, rel)
  Fs.mkdirSync(Path.dirname(full), { recursive: true })
  Fs.writeFileSync(full, data)
}
function makeRepo(name, { empty = false } = {}) {
  const dir = Path.join(tmp, name)
  Fs.mkdirSync(dir, { recursive: true })
  git(dir, [ 'init', '-q', '-b', 'main' ])
  git(dir, [ 'config', 'user.name', 'VC Check' ])
  git(dir, [ 'config', 'user.email', 'vc@example.test' ])
  if (empty) return dir
  writeFile(dir, 'a.txt', 'original 01\noriginal 02\noriginal 03\noriginal 04\noriginal 05 SECRET_DELETED_TOKEN_XYZ\noriginal 06\noriginal 07\n')
  writeFile(dir, 'b.txt', 'alpha\nbeta\n')
  writeFile(dir, 'sub/c.txt', 'nested one\nnested two\n')
  writeFile(dir, 'bin.dat', 'abc\u0000def')
  git(dir, [ 'add', '.', '-A' ])
  git(dir, [ 'commit', '-q', '-m', 'initial commit' ])
  git(dir, [ 'remote', 'add', 'origin', 'https://user:SECRET_REMOTE_TOKEN@example.com/repo.git' ])
  return dir
}

class LineClient {
  constructor(child) {
    this.child = child
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.closed = false
    this.closeInfo = null
    child.stdout.setEncoding('utf8')
    child.stderr.setEncoding('utf8')
    child.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')
        if (nl < 0) break
        const raw = this.buffer.slice(0, nl)
        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '') continue
        let value
        try { value = JSON.parse(raw) }
        catch {
          for (const w of this.waiters.splice(0))
            w.reject(new Error('non-JSON service output: ' + raw.slice(0, 120)))
          continue
        }
        this.lines.push(value)
        this.pump()
      }
    })
    child.stderr.on('data', chunk => { this.stderr += chunk })
    child.on('exit', (code, signal) => {
      this.closed = true
      this.closeInfo = { code, signal }
      for (const w of this.waiters.splice(0))
        w.reject(new Error('service exited code=' + code + ' signal=' + signal +
                           ' stderr=' + this.stderr.slice(0, 200)))
    })
  }
  pump() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[i]
      const idx = this.lines.findIndex(w.pred)
      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)
        this.waiters.splice(i, 1)
        i--
        clearTimeout(w.timer)
        w.resolve(item)
      }
    }
  }
  waitFor(pred, description, timeoutMs = 10000) {
    const idx = this.lines.findIndex(pred)
    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)
      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred, resolve, reject,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)
          if (i >= 0) this.waiters.splice(i, 1)
          reject(new Error('timed out waiting for ' + description))
        }, timeoutMs),
      }
      this.waiters.push(w)
    })
  }
  request(obj, timeoutMs = 10000) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
    return this.waitFor(v => v && v.type == 'response' && v.id == obj.id,
                        'response ' + obj.id, timeoutMs)
  }
}

class StdioService {
  constructor(args, env = Process.env) {
    this.child = spawn(binary, [ '--protocol', 'stdio', '--protocol-version', '1',
                                 '--dir-watch-interval', '0', ...args ],
                       { stdio: [ 'pipe', 'pipe', 'pipe' ], env })
    this.client = new LineClient(this.child)
  }
  async hello(role) {
    const r = await this.client.request({
      v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role,
    })
    check(r.ok === true, 'hello failed: ' + JSON.stringify(r))
    return r
  }
  request(obj, timeoutMs) {
    return this.client.request({ v: 1, source: 'agent', actor: 'vc-check', ...obj }, timeoutMs)
  }
  async close() {
    this.child.stdin.end()
    const deadline = Date.now() + 5000
    while (!this.client.closed && Date.now() < deadline) await sleep(10)
    check(this.client.closed, 'stdio service did not exit on EOF')
    return this.client.closeInfo
  }
}

class SocketService {
  constructor(args, env = Process.env) {
    this.stderr = ''
    this.child = spawn(binary, [ '--service', 'socket', '--dir-watch-interval', '0', ...args ],
                       { stdio: [ 'ignore', 'pipe', 'pipe' ], env })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => { this.stderr += chunk })
    this.exitPromise = new Promise(resolve => {
      this.child.on('exit', (code, signal) => resolve({ code, signal }))
    })
  }
  async stop() {
    if (this.child.exitCode == null) this.child.kill('SIGTERM')
    const deadline = Date.now() + 3000
    while (this.child.exitCode == null && Date.now() < deadline) await sleep(10)
    if (this.child.exitCode == null) {
      this.child.kill('SIGKILL')
      return { code: null, signal: 'SIGKILL' }
    }
    return this.exitPromise
  }
}

class SocketClient {
  constructor(socketPath) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.closed = false
    this.socket = Net.createConnection({ path: socketPath })
    this.connected = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')
        if (nl < 0) break
        const raw = this.buffer.slice(0, nl)
        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '') continue
        this.lines.push(JSON.parse(raw))
        for (let i = 0; i < this.waiters.length; i++) {
          const w = this.waiters[i]
          const idx = this.lines.findIndex(w.pred)
          if (idx >= 0) {
            const [ item ] = this.lines.splice(idx, 1)
            this.waiters.splice(i, 1)
            i--
            clearTimeout(w.timer)
            w.resolve(item)
          }
        }
      }
    })
    this.socket.on('close', () => { this.closed = true })
    this.socket.on('error', () => {})
  }
  async connect() { await this.connected; return this }
  waitFor(pred, description, timeoutMs = 10000) {
    const idx = this.lines.findIndex(pred)
    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)
      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred, resolve, reject,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)
          if (i >= 0) this.waiters.splice(i, 1)
          reject(new Error('timed out waiting for ' + description))
        }, timeoutMs),
      }
      this.waiters.push(w)
    })
  }
  request(obj, timeoutMs = 10000) {
    this.socket.write(JSON.stringify(obj) + '\n')
    return this.waitFor(v => v && v.type == 'response' && v.id == obj.id,
                        'response ' + obj.id, timeoutMs)
  }
  destroy() { this.socket.destroy() }
}

const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tmp = Fs.mkdtempSync(Path.join(tmpBase, 'trich-vc-check-'))

try {
  const work = makeRepo('repo')
  writeFile(work, 'a.txt', 'original 01\noriginal 02\noriginal 03\noriginal 04\nchanged 05\noriginal 06\noriginal 07\n')
  writeFile(work, 'b.txt', 'alpha\nbeta changed staged\n')
  git(work, [ 'add', 'b.txt' ])
  writeFile(work, 'new.txt', 'new line one\nnew line two\n')
  writeFile(work, 'bin.dat', 'abc\u0000xyz')

  // Read-only stdio: info/status/log/diff allowed, mutation denied, stale
  // base_seq conflict, invalid requests without echo, non-leak.
  const ro = new StdioService([ '--work', work, '--role', 'read-only' ])
  const hello = await ro.hello('read-only')
  check(Array.isArray(hello.capabilities) && hello.capabilities.includes('vc') &&
        hello.capabilities.includes('vc-cancel'),
        'hello capabilities missing vc/vc-cancel')
  let r = await ro.request({ id: 'info', op: 'vc', action: 'info' })
  const infoRaw = JSON.stringify(r)
  check(r.ok === true && r.repository === true && r.branch === 'main' &&
        typeof r.head === 'string' && r.head.length >= 7 && r.detached === false &&
        r.no_head === false && r.dirty === true && r.remote === 'origin' &&
        r.seq === 0,
        'info mismatch: ' + infoRaw.slice(0, 400))
  for (const bad of [ 'SECRET_REMOTE_TOKEN', 'https://', 'user:',
                      'SECRET_DELETED_TOKEN_XYZ', 'repo.git' ])
    check(!infoRaw.includes(bad), 'info leaked ' + bad + ': ' + infoRaw)
  r = await ro.request({ id: 'status', op: 'vc', action: 'status' })
  check(r.ok === true && r.action === 'status' && r.branch === 'main' &&
        r.dirty === true && r.file_count === 4 && r.untracked_count === 1 &&
        r.conflicted_count === 0 && r.staged_count >= 1 && r.unstaged_count >= 2 &&
        Array.isArray(r.files) && r.files.some(f => f.path === 'a.txt' && f.state === 'unstaged') &&
        r.files.some(f => f.path === 'b.txt' && f.state === 'staged') &&
        r.files.some(f => f.path === 'new.txt' && f.state === 'untracked') &&
        r.files.some(f => f.path === 'bin.dat' && f.state === 'unstaged'),
        'status mismatch: ' + JSON.stringify(r).slice(0, 600))
  r = await ro.request({ id: 'log', op: 'vc', action: 'log', limit: 5 })
  check(r.ok === true && r.action === 'log' && r.commit_count === 1 &&
        r.commits.length === 1 && r.commits[0].subject === 'initial commit' &&
        r.commits[0].author === 'VC Check' && /^[0-9a-f]{7,}$/.test(r.commits[0].hash) &&
        r.limit === 5 && r.format === 'full' && r.log_lines.length > 1,
        'log mismatch: ' + JSON.stringify(r).slice(0, 400))
  r = await ro.request({ id: 'log-ro-search', op: 'vc', action: 'log',
    format: 'one-line', search: 'SECRET_DELETED_TOKEN_XYZ' })
  const logRoRaw = JSON.stringify(r)
  check(r.ok === true && r.action === 'log' && r.format === 'one-line' &&
        r.search === true && r.commit_count === 1 && r.log_lines.length === 1 &&
        r.seq === 0 && !logRoRaw.includes('SECRET_DELETED_TOKEN_XYZ') &&
        !logRoRaw.includes('SECRET_REMOTE_TOKEN') && !logRoRaw.includes('https://'),
        'read-only log search mismatch: ' + logRoRaw.slice(0, 400))
  r = await ro.request({ id: 'diff', op: 'vc', action: 'diff', path: 'a.txt', mode: 'head' })
  check(r.ok === true && r.action === 'diff' && r.path === 'a.txt' && r.mode === 'head' &&
        r.binary === false && r.large === false && r.truncated === false &&
        Array.isArray(r.lines) && Array.isArray(r.line_kinds) &&
        r.lines.length === r.line_kinds.length && r.line_count === r.lines.length &&
        Array.isArray(r.hunks) && r.hunks.length === 1 && r.hunk_count === 1 &&
        r.lines.some(l => l.includes('+changed 05')) &&
        r.lines.join('\n').includes('-original 05 SECRET_DELETED_TOKEN_XYZ') &&
        r.hunks[0].old_start >= 1 && r.hunks[0].new_start >= 1 &&
        r.hunks[0].open_line >= 1 && r.hunks[0].action === 'open-file' &&
        typeof r.limits.max_output_bytes === 'number',
        'diff mismatch: ' + JSON.stringify(r).slice(0, 600))
  // Diff line text is allowed in the structured response only; check no
  // token/URL leak anywhere.
  const diffRaw = JSON.stringify(r)
  check(!diffRaw.includes('SECRET_REMOTE_TOKEN') && !diffRaw.includes('https://'),
        'diff leaked remote URL: ' + diffRaw.slice(0, 300))
  r = await ro.request({ id: 'diff-unstaged', op: 'vc', action: 'diff', path: 'b.txt', mode: 'unstaged' })
  check(r.ok === true && r.empty === true, 'staged b unstaged diff should be empty')
  r = await ro.request({ id: 'diff-staged', op: 'vc', action: 'diff', path: 'b.txt', mode: 'staged' })
  check(r.ok === true && r.lines.join('\n').includes('+beta changed staged'),
        'staged b diff mismatch')
  r = await ro.request({ id: 'diff-untracked', op: 'vc', action: 'diff', path: 'new.txt' })
  check(r.ok === true && r.lines.join('\n').includes('+new line one'),
        'untracked diff mismatch')
  r = await ro.request({ id: 'diff-binary', op: 'vc', action: 'diff', path: 'bin.dat' })
  check(r.ok === true && r.binary === true && r.status === 'binary' &&
        r.lines.length === 0 && r.hunks.length === 0,
        'binary diff mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await ro.request({ id: 'nested', op: 'vc', action: 'status', path: 'sub/c.txt' })
  check(r.ok === true && r.branch === 'main', 'nested path status mismatch')
  const abs = Path.join(work, 'a.txt')
  r = await ro.request({ id: 'abs', op: 'vc', action: 'diff', path: abs })
  check(r.ok === true && r.path === abs && r.lines.join('\n').includes('+changed 05'),
        'absolute path diff mismatch')
  // Read-only mutation denial + edit-role mutation unsupported (no writes).
  r = await ro.request({ id: 'mut', op: 'vc', action: 'revert', path: 'a.txt' })
  check(r.ok === false && r.code === 'capability_denied' && r.no_mutation === true,
        'read-only mutation mismatch: ' + JSON.stringify(r))
  r = await ro.request({ id: 'stale', op: 'vc', action: 'info', base_seq: 5 })
  check(r.ok === false && r.code === 'conflict' && r.current_seq === 0,
        'stale base_seq mismatch: ' + JSON.stringify(r).slice(0, 200))
  for (const [ i, req ] of [
    { op: 'vc' }, { op: 'vc', action: 3 }, { op: 'vc', action: 'nope' },
    { op: 'vc', action: 'diff', mode: '--stat' },
    { op: 'vc', action: 'log', limit: 0 }, { op: 'vc', action: 'diff', timeout_ms: 0 },
    { op: 'vc', action: 'diff', path: 'bad\u0000name' },
  ].entries()) {
    r = await ro.request({ id: 'bad' + i, ...req })
    check(r.ok === false && [ 'invalid_request', 'invalid_path' ].includes(r.code),
          'invalid request ' + i + ' mismatch: ' + JSON.stringify(r))
    if (req.path)
      check(!JSON.stringify(r.error || '').includes('bad') && !String(r.error || '').includes('\u0000'),
            'invalid path error echoed input: ' + JSON.stringify(r))
  }
  r = await ro.request({ id: 'cancel-none', op: 'vc-cancel', vc_id: 'vc-9999' })
  check(r.ok === false && r.code === 'not_found', 'unknown vc-cancel mismatch')
  const v = await ro.request({ id: 'view', op: 'view' })
  check(v.ok === true && v.seq === 0, 'vc reads mutated view/seq')
  check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8').includes('changed 05'),
        'read-only vc read changed file')
  await ro.close()

  // Edit role: mutation unsupported, non-git, empty repo, caps, timeout/
  // cancel/bounds via fake slow git.
  const edit = new StdioService([ '--work', work, '--role', 'edit' ])
  await edit.hello('edit')
  r = await edit.request({ id: 'commit', op: 'vc', action: 'commit' })
  check(r.ok === false && r.code === 'unsupported' && r.no_mutation === true,
        'edit mutation mismatch: ' + JSON.stringify(r))
  const nogit = Fs.mkdtempSync(Path.join(tmp, 'nogit-'))
  writeFile(nogit, 'x.txt', 'x\n')
  r = await edit.request({ id: 'ng', op: 'vc', action: 'info', path: Path.join(nogit, 'x.txt') })
  check(r.ok === false && r.code === 'not_repository' && r.no_mutation === true &&
        !JSON.stringify(r).includes(nogit), 'non-git mismatch: ' + JSON.stringify(r))
  const empty = makeRepo('empty', { empty: true })
  writeFile(empty, 'first.txt', 'first line\nsecond line\n')
  r = await edit.request({ id: 'einfo', op: 'vc', action: 'info', path: Path.join(empty, 'first.txt') })
  check(r.ok === true && r.repository === true && r.no_head === true &&
        r.head === '' && r.branch === 'main' && r.dirty === true,
        'empty repo info mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await edit.request({ id: 'elog', op: 'vc', action: 'log', path: Path.join(empty, 'first.txt') })
  check(r.ok === true && r.status === 'no_head' && r.no_head === true && r.commit_count === 0,
        'empty repo log mismatch: ' + JSON.stringify(r))
  r = await edit.request({ id: 'ediff', op: 'vc', action: 'diff', path: Path.join(empty, 'first.txt') })
  check(r.ok === true && r.lines.join('\n').includes('+first line'), 'empty repo diff mismatch')
  // Large diff cap.
  writeFile(work, 'a.txt', Array.from({ length: 5200 }, (_, i) =>
    `line ${String(i).padStart(5, '0')} marker\n`).join(''))
  r = await edit.request({ id: 'caps', op: 'vc', action: 'diff', path: 'a.txt' })
  check(r.ok === true && r.truncated === true && r.lines.length <= 4000 &&
        r.line_count === r.lines.length && r.output_bytes <= (256 << 10) &&
        r.lines[r.lines.length - 1].includes('truncated') &&
        r.lines.every(l => Buffer.byteLength(l) <= 512),
        'diff caps mismatch: ' + JSON.stringify({ len: r.lines && r.lines.length,
          bytes: r.output_bytes, truncated: r.truncated }).slice(0, 300))
  await edit.close()

  // Todo 103: vc equal whole-tree/branch multi-file diff and show action.
  const tree = makeRepo('tree')
  writeFile(tree, 'a.txt', 'original 01\noriginal 02\nchanged tree a\n')
  writeFile(tree, 'b.txt', 'alpha\nbeta staged tree\n')
  git(tree, [ 'add', 'b.txt' ])
  writeFile(tree, 'new.txt', 'new untracked tree\n')
  writeFile(tree, 'big.log', ('tree-big-line\n').repeat(90000))
  const treeSvc = new StdioService([ '--work', tree, '--role', 'edit' ])
  await treeSvc.hello('edit')
  r = await treeSvc.request({ id: 'tree-equal', op: 'vc', action: 'diff',
    path: 'a.txt', scope: 'worktree' })
  const treeRaw = JSON.stringify(r)
  check(r.ok === true && r.action === 'diff' && r.scope === 'worktree' &&
        r.truncated === false && r.untracked_skipped === 1 &&
        Array.isArray(r.files) && r.file_count === 2 &&
        r.files.some(f => f.path === 'a.txt' && f.state === 'unstaged') &&
        !r.files.some(f => f.path === 'b.txt') &&
        r.files.some(f => f.path === 'new.txt' && f.untracked === true) &&
        !r.files.some(f => f.path === 'big.log') &&
        r.lines.join('\n').includes('+changed tree a') &&
        !r.lines.join('\n').includes('+beta staged tree') &&
        r.lines.join('\n').includes('+new untracked tree') &&
        r.lines.join('\n').includes('not showing 1 untracked file') &&
        !r.lines.join('\n').includes('tree-big-line') &&
        r.hunks.some(h => h.path === 'a.txt' && h.open_line >= 1) &&
        r.hunks.some(h => h.path === 'new.txt' && h.action === 'open-file') &&
        !treeRaw.includes('SECRET_REMOTE_TOKEN') && !treeRaw.includes('https://'),
        'worktree equal mismatch: ' + treeRaw.slice(0, 500))
  r = await treeSvc.request({ id: 'tree-file', op: 'vc', action: 'diff',
    path: 'a.txt', mode: 'head' })
  check(r.ok === true && r.scope === 'file' && r.file_count === 0 &&
        r.files.length === 0 && r.lines.join('\n').includes('+changed tree a') &&
        !r.lines.join('\n').includes('+new untracked tree'),
        'single-file scope shape mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await treeSvc.request({ id: 'tree-no-untracked', op: 'vc', action: 'diff',
    path: 'a.txt', scope: 'worktree', untracked: false })
  check(r.ok === true && r.untracked_skipped === 0 &&
        !r.lines.join('\n').includes('new.txt') &&
        !r.lines.join('\n').includes('+beta staged tree'),
        'untracked=false equal mismatch')
  // Apply hunk (todo Bred parity): worktree hunk is already on disk, so plain
  // apply reports already_applied; reverse apply reverts it in the worktree.
  r = await treeSvc.request({ id: 'apply-diff-a', op: 'vc', action: 'diff',
    path: 'a.txt', scope: 'worktree' })
  const applyHunks = (r.hunks || []).filter(h => h.path === 'a.txt')
  check(r.ok === true && applyHunks.length === 1,
        'apply fixture hunk missing: ' + JSON.stringify(r).slice(0, 300))
  r = await treeSvc.request({ id: 'apply-already', op: 'vc', action: 'apply',
    path: 'a.txt', scope: 'worktree', hunk: 0,
    old_start: applyHunks[0].old_start, new_start: applyHunks[0].new_start })
  check(r.ok === true && r.action === 'apply' && r.status === 'already_applied' &&
        r.applied === false, 'already applied mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await treeSvc.request({ id: 'apply-rev', op: 'vc', action: 'apply',
    path: 'a.txt', scope: 'worktree', hunk: 0, reverse: true,
    old_start: applyHunks[0].old_start, new_start: applyHunks[0].new_start })
  check(r.ok === true && r.action === 'apply' && r.status === 'ok' &&
        r.applied === true && r.reverse === true &&
        Fs.readFileSync(Path.join(tree, 'a.txt'), 'utf8').includes('original 03'),
        'reverse apply mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await treeSvc.request({ id: 'apply-ro', op: 'vc', action: 'apply',
    path: 'a.txt', scope: 'worktree', hunk: 0, old_start: 999 })
  check(r.ok === false && r.code === 'stale_hunk' && r.no_mutation === true,
        'stale apply mismatch: ' + JSON.stringify(r).slice(0, 300))
  // Dir/other repo active view selection without explicit path: open-dir on
  // another repo and query worktree equal via service default path.
  const repoB = makeRepo('repo-b')
  writeFile(repoB, 'a.txt', 'original 01\noriginal 02\nREPO_B_ACTIVE_CHANGE\n')
  let od = await treeSvc.request({ id: 'od-b', op: 'open-dir', path: repoB })
  check(od.ok === true, 'open-dir repo B failed: ' + JSON.stringify(od).slice(0, 200))
  r = await treeSvc.request({ id: 'tree-dir', op: 'vc', action: 'diff',
    scope: 'worktree' })
  check(r.ok === true && r.root === repoB &&
        r.lines.join('\n').includes('+REPO_B_ACTIVE_CHANGE') &&
        !r.lines.join('\n').includes('+changed tree a'),
        'Dir active repo worktree mismatch: ' + JSON.stringify(r).slice(0, 400))

  // Branch scope merge-base and index fallback.
  const branch = Fs.mkdtempSync(Path.join(tmp, 'branch-'))
  git(branch, [ 'init', '-q', '-b', 'main' ])
  git(branch, [ 'config', 'user.name', 'VC Check' ])
  git(branch, [ 'config', 'user.email', 'vc@example.test' ])
  writeFile(branch, 'a.txt', 'base\n')
  writeFile(branch, 'b.txt', 'b base\n')
  git(branch, [ 'add', '.' ])
  git(branch, [ 'commit', '-q', '-m', 'base' ])
  const base = git(branch, [ 'rev-parse', 'HEAD' ])
  writeFile(branch, 'a.txt', 'branch commit change\n')
  git(branch, [ 'commit', '-q', '-am', 'main commit' ])
  git(branch, [ 'update-ref', 'refs/remotes/origin/main', base ])
  writeFile(branch, 'b.txt', 'b worktree change\n')
  writeFile(branch, 'new.txt', 'branch untracked ignored\n')
  const branchSvc = new StdioService([ '--work', branch, '--role', 'edit' ])
  await branchSvc.hello('edit')
  r = await branchSvc.request({ id: 'branch-eq', op: 'vc', action: 'diff',
    scope: 'branch', path: 'a.txt' })
  check(r.ok === true && r.scope === 'branch' && r.base === base &&
        r.lines.join('\n').includes('+branch commit change') &&
        r.lines.join('\n').includes('+b worktree change') &&
        !r.lines.join('\n').includes('new.txt') &&
        r.hunks.some(h => h.path === 'a.txt'),
        'branch merge-base mismatch: ' + JSON.stringify(r).slice(0, 400))
  git(branch, [ 'update-ref', '-d', 'refs/remotes/origin/main' ])
  writeFile(branch, 'c.txt', 'c staged only\n')
  git(branch, [ 'add', 'c.txt' ])
  writeFile(branch, 'b.txt', 'b fallback worktree\n')
  r = await branchSvc.request({ id: 'branch-fb', op: 'vc', action: 'diff',
    scope: 'branch', path: 'a.txt' })
  check(r.ok === true && r.base === 'index' &&
        r.lines.join('\n').includes('+b fallback worktree') &&
        !r.lines.join('\n').includes('+c staged only'),
        'branch fallback mismatch: ' + JSON.stringify(r).slice(0, 400))

  // Show commit patch + boundary/error handling.
  const showRepo = makeRepo('show')
  writeFile(showRepo, 'a.txt', 'original 01\nsecond commit change\n')
  git(showRepo, [ 'commit', '-q', '-am', 'second commit SECRET_SHOW_SUBJECT' ])
  writeFile(showRepo, 'b.txt', 'alpha\nthird commit change\n')
  git(showRepo, [ 'commit', '-q', '-am', 'third commit' ])
  const showSvc = new StdioService([ '--work', showRepo, '--role', 'edit' ])
  await showSvc.hello('edit')
  r = await showSvc.request({ id: 'show-prev', op: 'vc', action: 'show',
    commit: 'HEAD~1', path: 'a.txt' })
  check(r.ok === true && r.action === 'show' && r.scope === 'commit' &&
        r.commit_short.length >= 7 && r.commit.length >= 7 &&
        r.lines.join('\n').includes('+second commit change') &&
        r.lines.join('\n').includes('SECRET_SHOW_SUBJECT') &&
        !r.lines.join('\n').includes('+third commit change') &&
        r.hunks.some(h => h.path === 'a.txt' && h.open_line >= 1) &&
        r.files.some(f => f.path === 'a.txt') && r.commit_count === 1,
        'show mismatch: ' + JSON.stringify(r).slice(0, 500))
  r = await showSvc.request({ id: 'show-missing', op: 'vc', action: 'show',
    commit: 'HEAD~99' })
  check(r.ok === false && r.code === 'not_found' && r.no_mutation === true &&
        !JSON.stringify(r).includes('HEAD~99') && !JSON.stringify(r).includes(showRepo),
        'show missing mismatch: ' + JSON.stringify(r))
  for (const [ i, req ] of [
    { op: 'vc', action: 'show', commit: '--stat' },
    { op: 'vc', action: 'show', commit: 'HEAD..HEAD~1' },
    { op: 'vc', action: 'diff', scope: 'bogus' },
    { op: 'vc', action: 'info', scope: 'worktree' },
    { op: 'vc', action: 'diff', commit: 'HEAD' },
  ].entries()) {
    r = await showSvc.request({ id: 'show-bad' + i, ...req })
    check(r.ok === false && r.code === 'invalid_request',
          'show bad ' + i + ' mismatch: ' + JSON.stringify(r))
  }
  await showSvc.close()
  await branchSvc.close()
  await treeSvc.close()

  // Todo 105: full vs one-line log, all commits >20, multiline body caps,
  // -S search variants, range, commit show from log, validation/no leak.
  const logRepo = makeRepo('logrepo')
  const pickaxeTerm = 'SECRET_PICKAXE_TERM_9f3a'
  for (let i = 2; i <= 55; i++) {
    let content = `line ${String(i).padStart(2, '0')}\n`
    if (i >= 20)
      content += pickaxeTerm + '\n'
    writeFile(logRepo, 'a.txt', content)
    if (i === 30)
      git(logRepo, [ 'commit', '-q', '-am', 'commit 30 SECRET_LOG_SUBJECT_105',
        '-m', 'body line one SECRET_LOG_BODY_105\nbody line two' ])
    else
      git(logRepo, [ 'commit', '-q', '-am', `commit ${i}` ])
  }
  const logSvc = new StdioService([ '--work', logRepo, '--role', 'edit' ])
  await logSvc.hello('edit')
  r = await logSvc.request({ id: 'log-full', op: 'vc', action: 'log' })
  let logRaw = JSON.stringify(r)
  check(r.ok === true && r.action === 'log' && r.format === 'full' &&
        r.limit === 0 && r.truncated === false && r.search === false &&
        r.commit_count === 55 && r.commits.length === 55 &&
        r.commits[0].subject === 'commit 55' && r.commits[54].subject === 'initial commit' &&
        /^[0-9a-f]{7,}$/.test(r.commits[0].hash) && r.commits[0].refs &&
        r.commits[0].author === 'VC Check' && r.commits[0].date.length > 0 &&
        r.commits[54].refs === undefined &&
        Array.isArray(r.log_lines) && r.log_lines.length > 55 &&
        r.log_line_count === r.log_lines.length && r.lines.length === r.log_lines.length &&
        r.line_kinds.length === r.log_lines.length &&
        r.log_lines[0].kind === 'commit-hash' && r.log_lines[0].commit === 0 &&
        r.log_lines.some(l => l.kind === 'refs' && l.text.includes('HEAD -> main')) &&
        r.log_lines.filter(l => l.kind === 'body').length >= 2 &&
        !logRaw.includes(pickaxeTerm) && !logRaw.includes('SECRET_REMOTE_TOKEN') &&
        !logRaw.includes('https://'),
        'full log mismatch: ' + logRaw.slice(0, 700))
  check(JSON.stringify(r.commits[25]).includes('body line one SECRET_LOG_BODY_105') &&
        JSON.stringify(r.commits[25]).includes('body line two'),
        'full log multiline body missing')
  r = await logSvc.request({ id: 'log-one', op: 'vc', action: 'log', format: 'one-line' })
  check(r.ok === true && r.format === 'one-line' && r.commit_count === 55 &&
        r.commits.length === 55 && r.log_lines.length === 55 &&
        r.log_lines.every((l, i) => l.kind === 'oneline' && l.commit === i) &&
        r.lines[0].includes('commit 55') && r.lines[0].startsWith(r.commits[0].hash) &&
        r.truncated === false, 'one-line log mismatch: ' + JSON.stringify(r).slice(0, 500))
  r = await logSvc.request({ id: 'log-limit', op: 'vc', action: 'log', limit: 7 })
  check(r.ok === true && r.limit === 7 && r.commit_count === 7 &&
        r.commits.length === 7 && r.truncated === true &&
        r.lines[r.lines.length - 1].includes('truncated') &&
        r.log_lines.length > 7, 'explicit limit log mismatch')
  r = await logSvc.request({ id: 'log-search-full', op: 'vc', action: 'log', search: pickaxeTerm })
  logRaw = JSON.stringify(r)
  check(r.ok === true && r.search === true && r.format === 'full' &&
        r.commit_count === 1 && r.commits[0].subject === 'commit 20' &&
        r.truncated === false && !logRaw.includes(pickaxeTerm) &&
        !logRaw.includes('SECRET_REMOTE_TOKEN') && !logRaw.includes('https://'),
        'full search log mismatch: ' + logRaw.slice(0, 500))
  r = await logSvc.request({ id: 'log-search-one', op: 'vc', action: 'log',
    format: 'one-line', search: pickaxeTerm })
  logRaw = JSON.stringify(r)
  check(r.ok === true && r.search === true && r.format === 'one-line' &&
        r.commit_count === 1 && r.log_lines.length === 1 &&
        r.log_lines[0].kind === 'oneline' && !logRaw.includes(pickaxeTerm),
        'one-line search log mismatch: ' + logRaw.slice(0, 400))
  r = await logSvc.request({ id: 'log-nohit', op: 'vc', action: 'log', search: 'NO_SUCH_TERM_105' })
  check(r.ok === true && r.search === true && r.commit_count === 0 &&
        r.empty === true && r.log_lines.length === 0 &&
        !JSON.stringify(r).includes('NO_SUCH_TERM_105'), 'no-hit search mismatch')
  r = await logSvc.request({ id: 'log-range', op: 'vc', action: 'log',
    range: 'HEAD~4..HEAD', format: 'one-line' })
  check(r.ok === true && r.range === 'HEAD~4..HEAD' && r.commit_count === 4 &&
        r.commits[0].subject === 'commit 55' && r.commits[3].subject === 'commit 52',
        'log range mismatch: ' + JSON.stringify(r).slice(0, 400))
  const logCommits = (await logSvc.request({ id: 'log-one2', op: 'vc', action: 'log', format: 'one-line' })).commits
  r = await logSvc.request({ id: 'log-show', op: 'vc', action: 'show',
    commit: logCommits[0].full_hash })
  check(r.ok === true && r.action === 'show' && r.scope === 'commit' &&
        r.lines.join('\n').includes('line 55') && r.commit_short.length >= 7,
        'show from one-line log hash mismatch')
  for (const [ i, req ] of [
    { op: 'vc', action: 'log', format: 'oneline' },
    { op: 'vc', action: 'log', format: 5 },
    { op: 'vc', action: 'diff', format: 'full' },
    { op: 'vc', action: 'log', search: '' },
    { op: 'vc', action: 'log', search: 'x'.repeat(129) },
    { op: 'vc', action: 'status', search: 'term' },
    { op: 'vc', action: 'log', range: 'HEAD..' },
    { op: 'vc', action: 'log', range: 'BADRANGE..x..y' },
    { op: 'vc', action: 'log', range: '--stat' },
    { op: 'vc', action: 'log' , limit: 0 },
    { op: 'vc', action: 'log', limit: 501 },
  ].entries()) {
    r = await logSvc.request({ id: 'log-bad' + i, ...req })
    check(r.ok === false && r.code === 'invalid_request' && r.no_mutation === true &&
          !JSON.stringify(r).includes('BADRANGE') && !JSON.stringify(r).includes('stat'),
          'log invalid ' + i + ' mismatch: ' + JSON.stringify(r))
  }
  const emptyLog = await (async () => {
    const emptyRepo = makeRepo('logempty', { empty: true })
    writeFile(emptyRepo, 'first.txt', 'first\n')
    const es = new StdioService([ '--work', emptyRepo, '--role', 'edit' ])
    await es.hello('edit')
    const er = await es.request({ id: 'elog', op: 'vc', action: 'log', format: 'one-line' })
    await es.close()
    return er
  })()
  check(emptyLog.ok === true && emptyLog.status === 'no_head' && emptyLog.format === 'one-line' &&
        emptyLog.commit_count === 0 && emptyLog.log_lines.length === 0,
        'empty repo one-line log mismatch')
  r = await logSvc.request({ id: 'log-view', op: 'view' })
  check(r.ok === true && r.seq === 0, 'log reads mutated seq')
  check(Fs.readFileSync(Path.join(logRepo, 'a.txt'), 'utf8').includes(pickaxeTerm),
        'log reads changed file')
  await logSvc.close()

  // Fake slow git: timeout/cancel/bounds/disconnect/shutdown.
  const realGit = spawnSync('sh', [ '-c', 'command -v git' ], { encoding: 'utf8' }).stdout.trim()
  const fakeBin = Path.join(tmp, 'bin')
  Fs.mkdirSync(fakeBin, { recursive: true })
  Fs.writeFileSync(Path.join(fakeBin, 'git'), `#!/bin/sh
for a in "$@"; do
  if [ "$a" = "log" ]; then sleep 5; exit 0; fi
done
exec ${realGit} "$@"
`, { mode: 0o755 })
  const fakeEnv = { ...Process.env, PATH: fakeBin + ':' + (Process.env.PATH || '') }
  const slow = new StdioService([ '--work', work, '--role', 'edit' ], fakeEnv)
  await slow.hello('edit')
  let start = Date.now()
  r = await slow.request({ id: 'timeout', op: 'vc', action: 'log', timeout_ms: 100 })
  check(r.ok === true && r.timed_out === true && r.status === 'timed_out' &&
        Date.now() - start < 2000, 'timeout mismatch: ' + JSON.stringify(r))
  slow.child.stdin.write(JSON.stringify({ v: 1, id: 'slow-cancel', op: 'vc',
    action: 'log', timeout_ms: 5000 }) + '\n')
  start = Date.now()
  r = await slow.request({ id: 'cancel', op: 'vc-cancel', request_id: 'slow-cancel' })
  check(r.ok === true && r.cancelled === true && r.cancelled_count === 1,
        'vc-cancel response mismatch: ' + JSON.stringify(r))
  const cancelled = await slow.client.waitFor(
    x => x && x.type == 'response' && x.id == 'slow-cancel', 'cancelled vc response')
  check(cancelled.ok === true && cancelled.cancelled === true &&
        cancelled.status === 'cancelled' && Date.now() - start < 2000,
        'cancelled response mismatch: ' + JSON.stringify(cancelled))
  for (let i = 0; i < 4; i++)
    slow.child.stdin.write(JSON.stringify({ v: 1, id: 'run' + i, op: 'vc',
      action: 'log', timeout_ms: 5000 }) + '\n')
  r = await slow.request({ id: 'over', op: 'vc', action: 'log' })
  check(r.ok === false && r.code === 'event_failed', 'over-bound response mismatch: ' + JSON.stringify(r))
  r = await slow.request({ id: 'cancel-all', op: 'vc-cancel' })
  check(r.ok === true && r.cancelled_count === 4, 'cancel-all mismatch: ' + JSON.stringify(r))
  for (let i = 0; i < 4; i++) {
    const done = await slow.client.waitFor(x => x && x.type == 'response' && x.id == 'run' + i,
                                           'run' + i)
    check(done.ok === true && done.cancelled === true && done.status === 'cancelled',
          'cancelled run mismatch: ' + JSON.stringify(done))
  }
  check(!slow.client.stderr.includes('SECRET'), 'slow service stderr leaked secret')
  await slow.close()

  // Socket transport: read-only vc allowed, token auth, async response,
  // disconnect cancels slow job and service survives for another client.
  const rt = Path.join(tmp, 'runtime')
  Fs.mkdirSync(rt, { recursive: true, mode: 0o700 })
  const sock = new SocketService([ '--runtime-dir', rt, '--work', work, '--role', 'edit' ], fakeEnv)
  await waitForFile(Path.join(rt, 'context.sock'))
  await waitForFile(Path.join(rt, 'token'))
  const token = Fs.readFileSync(Path.join(rt, 'token'), 'utf8').trim()
  let sc = await new SocketClient(Path.join(rt, 'context.sock')).connect()
  let hr = await sc.request({ v: 1, id: 'h', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role: 'read-only', token })
  check(hr.ok === true && hr.capabilities.includes('vc'), 'socket hello failed')
  r = await sc.request({ id: 'svc-info', op: 'vc', action: 'info' })
  check(r.ok === true && r.repository === true && r.branch === 'main' && r.seq === 0,
        'socket info mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(!JSON.stringify(r).includes(token), 'socket info leaked token')
  r = await sc.request({ id: 'sdiff', op: 'vc', action: 'diff', path: 'b.txt', mode: 'staged' })
  check(r.ok === true && r.lines.join('\n').includes('beta'), 'socket diff mismatch')
  sc.socket.write(JSON.stringify({ id: 'disc-slow', op: 'vc', action: 'log',
                                   timeout_ms: 5000 }) + '\n')
  await sleep(50)
  sc.destroy()
  await sleep(120)
  sc = await new SocketClient(Path.join(rt, 'context.sock')).connect()
  hr = await sc.request({ v: 1, id: 'h2', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role: 'read-only', token })
  check(hr.ok === true, 'service did not survive disconnected vc client')
  r = await sc.request({ id: 'alive', op: 'view' })
  check(r.ok === true && r.seq === 0, 'view after disconnect failed')
  check(!sock.stderr.includes(token), 'socket service stderr leaked token')
  sc.destroy()
  start = Date.now()
  const stopInfo = await sock.stop()
  check(stopInfo.code === 0 && Date.now() - start < 2500,
        'socket service shutdown mismatch: ' + JSON.stringify(stopInfo))

  console.log('vc-check: PASS')
}
finally {
  Fs.rmSync(tmp, { recursive: true, force: true })
}
