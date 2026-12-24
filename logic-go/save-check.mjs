#!/usr/bin/env node

// Regular editable buffer save audit check: atomic temp+fsync+rename with
// preserved modes, byte-exact CRLF/UTF-8/empty/unchanged saves, missing parent
// creation, binary guard, in-workspace symlink save, symlink-swap/escape
// rejection, failure safety/no temp leaks, permission failures, role and
// Dir/read-only-view gating, windowed content_revision/dirty/undo semantics,
// error sanitization, and no token/secret leak in responses or restore.

import { spawn } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] || Path.join(logicDir, '.build', 'trich-service'))
const tempPrefix = '.trich-save-'

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function modeOf(path) {
  return Fs.statSync(path).mode & 0o777
}

function tempRoot() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-save-check-'))
}

function assertNoTemps(root) {
  const walk = dir => {
    for (const entry of Fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.name.startsWith(tempPrefix) || entry.name.startsWith('.trich-restore-'))
        fail('temp file left behind: ' + Path.join(dir, entry.name))
      if (entry.isDirectory())
        walk(Path.join(dir, entry.name))
    }
  }
  if (Fs.existsSync(root))
    walk(root)
}

function writeFile(path, content, mode = 0o644) {
  Fs.writeFileSync(path, content)
  Fs.chmodSync(path, mode)
}

class Session {
  constructor(args, token) {
    this.token = token
    this.lines = []
    this.allRaw = ''
    this.stderr = ''
    this.buffer = ''
    this.waiters = []
    this.closed = false
    this.child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => {
      this.allRaw += chunk
      this.buffer += chunk
      for (;;) {
        const idx = this.buffer.indexOf('\n')

        if (idx < 0)
          break
        const raw = this.buffer.slice(0, idx).trim()

        this.buffer = this.buffer.slice(idx + 1)
        if (raw === '')
          continue
        const value = JSON.parse(raw)

        this.lines.push(value)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => { this.stderr += chunk })
    this.child.stdin.on('error', () => {})
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.closed = true
        this.wake()
        resolve({ code, signal })
      })
    })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const waiter = this.waiters[ i ]
      const found = this.lines.findIndex(waiter.pred)

      if (found >= 0) {
        const [ value ] = this.lines.splice(found, 1)

        this.waiters.splice(i, 1)
        i--
        waiter.resolve(value)
      }
      else if (this.closed) {
        this.waiters.splice(i, 1)
        i--
        waiter.reject(new Error('service closed: ' + this.stderr.trim()))
      }
    }
  }

  send(obj) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
  }

  waitFor(pred, desc, timeoutMs = 5000) {
    const found = this.lines.findIndex(pred)

    if (found >= 0)
      return Promise.resolve(this.lines.splice(found, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const waiter = { pred, resolve, reject }
      const timer = setTimeout(() => {
        const idx = this.waiters.indexOf(waiter)

        if (idx >= 0)
          this.waiters.splice(idx, 1)
        reject(new Error('timeout waiting for ' + desc))
      }, timeoutMs)

      this.waiters.push({
        pred,
        resolve: value => { clearTimeout(timer); resolve(value) },
        reject: err => { clearTimeout(timer); reject(err) },
      })
    })
  }

  async hello(role, extra = {}) {
    this.role = role
    this.send({
      v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role, token: this.token, ...extra,
    })
    const r = await this.waitFor(x => x.type === 'response' && x.id === 'hello', 'hello')

    check(r.ok === true, 'hello failed: ' + JSON.stringify(r))
    return r
  }

  async request(id, fields, timeoutMs = 5000) {
    this.send({ v: 1, id, ...fields })
    return this.waitFor(x => x.type === 'response' && x.id === id, id, timeoutMs)
  }

  async quit() {
    if (this.role === 'command') {
      this.send({ v: 1, id: 'quit', op: 'quit' })
      const r = await this.waitFor(x => x.type === 'response' && x.id === 'quit', 'quit')

      check(r.ok === true, 'quit failed: ' + JSON.stringify(r))
    }
    else {
      this.child.stdin.end()
    }
    const exit = await this.exitPromise

    check(exit.code === 0, 'service exit want 0 got ' + JSON.stringify(exit))
    this.assertNoLeaks()
  }

  assertNoLeaks() {
    check(this.allRaw.includes(this.token) === false, 'token leaked in service output')
    check(this.stderr.includes(this.token) === false, 'token leaked in service stderr')
  }
}

async function startService(root, name, { role = 'edit', token, extra = [], windowed = false } = {}) {
  const work = Path.join(root, name + '-work')

  Fs.mkdirSync(work, { recursive: true })
  const args = [ '--protocol', 'stdio', '--protocol-version', '1', '--work', work,
                 '--role', role, '--token-file', token.path, ...extra ]
  const s = new Session(args, token.value)

  await s.hello(role, windowed
    ? { capabilities: [ 'view-window-v1', 'view-only-events' ], view_schema: 2 }
    : {})
  return { s, work }
}

function activeEditable(view) {
  const focus = view.focus || ''
  const item = view.views.find(v => v.kind === 'editable' && (focus === '' || v.id === focus))

  check(item != null, 'no editable surface in view')
  return item
}

async function testAtomicAndBytes(root, token) {
  const { s, work } = await startService(root, 'bytes', { token })

  try {
    writeFile(Path.join(work, 'a.txt'), 'one\r\ntwo\r\n', 0o640)
    writeFile(Path.join(work, 'empty.txt'), '', 0o600)
    writeFile(Path.join(work, 'weird.bin'), Buffer.from([ 0x41, 0xff, 0x42, 0x00, 0x43, 0x0a ]), 0o600)

    let r = await s.request('open', { op: 'open-file', path: 'a.txt', base_seq: 0 })

    check(r.ok === true, 'open a.txt failed: ' + JSON.stringify(r))
    r = await s.request('type', { op: 'apply', event: [ 'type', 'café\r\n' ], base_seq: 1 })
    check(r.ok === true, 'type utf8/CRLF failed: ' + JSON.stringify(r))
    r = await s.request('save', { op: 'save', base_seq: 2 })
    check(r.ok === true && r.seq === 3 && r.view.buffer.modified === false &&
          r.view.echo === 'Saved', 'save a.txt failed: ' + JSON.stringify(r))
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'café\r\none\r\ntwo\r\n',
          'CRLF/UTF-8 save bytes mismatch')
    check(modeOf(Path.join(work, 'a.txt')) === 0o640, 'saved mode not preserved (want 0640)')
    assertNoTemps(work)

    // Nested new path creates parents and uses 0644.
    r = await s.request('save-new', { op: 'save', path: 'out/new.txt', base_seq: 3 })
    check(r.ok === true, 'nested save failed: ' + JSON.stringify(r))
    check(Fs.readFileSync(Path.join(work, 'out', 'new.txt'), 'utf8') === 'café\r\none\r\ntwo\r\n',
          'nested save bytes mismatch')
    check(modeOf(Path.join(work, 'out', 'new.txt')) === 0o644, 'new file mode want 0644')

    // Empty file save preserves empty bytes and mode; empty buffer to new path.
    r = await s.request('open-empty', { op: 'open-file', path: 'empty.txt', base_seq: 4 })
    check(r.ok === true, 'open empty failed')
    r = await s.request('save-empty', { op: 'save', base_seq: 5 })
    check(r.ok === true, 'save empty failed')
    check(Fs.readFileSync(Path.join(work, 'empty.txt')).length === 0 &&
          modeOf(Path.join(work, 'empty.txt')) === 0o600, 'empty save bytes/mode mismatch')
    r = await s.request('save-empty2', { op: 'save', path: 'empty2.txt', base_seq: 6 })
    check(r.ok === true, 'save empty new failed')
    check(Fs.statSync(Path.join(work, 'empty2.txt')).size === 0 &&
          modeOf(Path.join(work, 'empty2.txt')) === 0o644, 'empty new file mismatch')

    // Unchanged save of small invalid-UTF8/NUL .bin stays byte-exact and clears
    // modified without bumping seq more than once or creating temp files.
    const weird = Fs.readFileSync(Path.join(work, 'weird.bin'))
    r = await s.request('open-weird', { op: 'open-file', path: 'weird.bin', base_seq: 7 })
    check(r.ok === true, 'open weird.bin failed')
    r = await s.request('save-weird', { op: 'save', base_seq: 8 })
    check(r.ok === true && r.seq === 9 && r.view.buffer.modified === false,
          'unchanged weird save failed: ' + JSON.stringify(r))
    check(Fs.readFileSync(Path.join(work, 'weird.bin')).equals(weird),
          'unchanged weird bytes changed')
    check(modeOf(Path.join(work, 'weird.bin')) === 0o600, 'weird mode changed')
    assertNoTemps(work)
  }
  finally {
    await s.quit()
  }
  console.log('save-check: PASS atomic/mode/CRLF/UTF-8/empty/unchanged/no-temp')
}

async function testSymlinkBinaryFailureAndPrivacy(root, token) {
  const { s, work } = await startService(root, 'safety', { token })
  const outside = Path.join(root, 'safety-outside')

  Fs.mkdirSync(outside, { recursive: true })
  writeFile(Path.join(outside, 'secret.txt'), 'OUTSIDE-SAVE-SECRET\n', 0o600)
  writeFile(Path.join(work, 'inside.txt'), 'INSIDE\n', 0o600)
  writeFile(Path.join(work, 'swap.txt'), 'OLD\n', 0o640)
  writeFile(Path.join(work, 'image.png'), Buffer.from([ 0x89, 0x50, 0x4e, 0x47, 0x00, 0x00 ]), 0o644)
  writeFile(Path.join(work, 'big.bin'), Buffer.concat([ Buffer.from('HEAD\x00'), Buffer.alloc(70 << 10, 65) ]), 0o644)
  writeFile(Path.join(work, 'locked.txt'), 'ORIGINAL\n', 0o644)
  Fs.mkdirSync(Path.join(work, 'adir'), 0o755)
  Fs.symlinkSync('inside.txt', Path.join(work, 'inside-link'))
  Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'escape'))
  Fs.symlinkSync(Path.join(outside, 'new.txt'), Path.join(work, 'dangle-out'))

  try {
    // In-workspace symlink save updates target through link, keeps link/mode.
    let r = await s.request('open-link', { op: 'open-file', path: 'inside-link', base_seq: 0 })
    check(r.ok === true, 'open inside-link failed')
    r = await s.request('edit-link', { op: 'apply', event: [ 'type', 'ED:' ], base_seq: 1 })
    check(r.ok === true, 'edit inside-link failed')
    r = await s.request('save-link', { op: 'apply', event: [ 'key', 'C-x C-s' ], base_seq: 2 })
    check(r.ok === true, 'save inside-link failed: ' + JSON.stringify(r))
    check(Fs.readFileSync(Path.join(work, 'inside.txt'), 'utf8') === 'ED:INSIDE\n' &&
          Fs.lstatSync(Path.join(work, 'inside-link')).isSymbolicLink() &&
          Fs.readlinkSync(Path.join(work, 'inside-link')) === 'inside.txt' &&
          modeOf(Path.join(work, 'inside.txt')) === 0o600,
          'in-workspace symlink save did not update target/keep link/mode')

    // Swap a regular buffer path to an escaping symlink before save.
    r = await s.request('open-swap', { op: 'open-file', path: 'swap.txt', base_seq: 3 })
    check(r.ok === true, 'open swap.txt failed')
    r = await s.request('edit-swap', { op: 'apply', event: [ 'type', 'EDIT' ], base_seq: 4 })
    check(r.ok === true, 'edit swap.txt failed')
    Fs.rmSync(Path.join(work, 'swap.txt'))
    Fs.symlinkSync(Path.join(outside, 'secret.txt'), Path.join(work, 'swap.txt'))
    for (const [ id, fields ] of [
      [ 'swap-op', { op: 'save', base_seq: 5 } ],
      [ 'swap-key', { op: 'apply', event: [ 'key', 'C-x C-s' ], base_seq: 5 } ],
      [ 'swap-cmd', { op: 'apply', event: [ 'command', 'save' ], base_seq: 5 } ],
    ]) {
      r = await s.request(id, fields)
      check(r.ok === false && r.seq === 5, id + ' did not fail with no seq bump: ' + JSON.stringify(r))
    }
    check(Fs.readFileSync(Path.join(outside, 'secret.txt'), 'utf8') === 'OUTSIDE-SAVE-SECRET\n',
          'symlink swap modified outside target')
    check(!Fs.existsSync(Path.join(outside, 'new.txt')), 'dangling escape created outside file')
    check(s.lines.every(x => x.type !== 'response' || x.ok === false || x.id !== 'open-swap'),
          'unexpected successful swap response')

    // Binary guards.
    r = await s.request('open-bin-test', { op: 'open-file', path: 'locked.txt', base_seq: 5 })
    check(r.ok === true, 'open locked.txt failed')
    r = await s.request('edit-bin-test', { op: 'apply', event: [ 'type', 'Z' ], base_seq: 6 })
    check(r.ok === true, 'edit locked.txt failed')
    for (const path of [ 'image.png', 'new.png', 'big.bin' ]) {
      r = await s.request('bin-' + path, { op: 'save', path, base_seq: 7 })
      check(r.ok === false && r.code === 'binary_file' && r.seq === 7,
            'binary save ' + path + ' = ' + JSON.stringify(r))
      check(String(r.error || '').includes(work) === false &&
            String(r.error || '').includes('OUTSIDE-SAVE-SECRET') === false &&
            String(r.error || '').includes(tempPrefix) === false,
            'binary save error leaked path/content/temp: ' + r.error)
    }
    check(!Fs.existsSync(Path.join(work, 'new.png')), 'new.png created despite binary guard')
    r = await s.request('dir-save-target', { op: 'save', path: 'adir', base_seq: 7 })
    check(r.ok === false && r.code === 'event_failed' && r.seq === 7,
          'directory target save = ' + JSON.stringify(r))
    check(String(r.error || '').includes(work) === false &&
          String(r.error || '').includes(tempPrefix) === false,
          'directory save error leaked path/temp: ' + r.error)

    // Read-only target fails without changing bytes and leaves buffer dirty.
    if (Process.getuid && Process.getuid() !== 0) {
      Fs.chmodSync(Path.join(work, 'locked.txt'), 0o444)
      try {
        r = await s.request('save-locked', { op: 'save', base_seq: 7 })
        check(r.ok === false && r.code === 'event_failed' && r.seq === 7,
              'read-only save response = ' + JSON.stringify(r).slice(0, 300))
        const viewAfter = await s.request('view-after-locked', { op: 'view' })
        check(viewAfter.ok === true && viewAfter.view.buffer.modified === true &&
              viewAfter.view.buffer.text === 'ZORIGINAL\n',
              'read-only save mutated buffer state')
        check(Fs.readFileSync(Path.join(work, 'locked.txt'), 'utf8') === 'ORIGINAL\n' &&
              modeOf(Path.join(work, 'locked.txt')) === 0o444,
              'read-only save changed file/mode')
      }
      finally {
        Fs.chmodSync(Path.join(work, 'locked.txt'), 0o644)
      }
    }
    assertNoTemps(work)

    // Role and Dir/read-only-view gating.
    const ro = await startService(root, 'readonly', { token, role: 'read-only' })

    try {
      r = await ro.s.request('ro-save', { op: 'save', path: 'nope.txt', base_seq: 0 })
      check(r.ok === false && r.code === 'capability_denied' && r.seq === 0,
            'read-only save = ' + JSON.stringify(r))
      check(!Fs.existsSync(Path.join(ro.work, 'nope.txt')), 'read-only save wrote file')
    }
    finally {
      await ro.s.quit()
    }
    r = await s.request('open-dir', { op: 'open-dir', path: '.', base_seq: 7 })
    check(r.ok === true, 'open-dir failed')
    r = await s.request('dir-save', { op: 'save', path: 'dir-out.txt', base_seq: 8 })
    check(r.ok === false && r.code === 'read_only_view' && r.editable === false && r.seq === 8,
          'Dir save op = ' + JSON.stringify(r))
    r = await s.request('dir-key', { op: 'apply', event: [ 'key', 'C-x C-s' ], base_seq: 8 })
    check(r.ok === false && r.code === 'read_only_view' && r.editable === false && r.seq === 8,
          'Dir save key = ' + JSON.stringify(r))
    check(!Fs.existsSync(Path.join(work, 'dir-out.txt')), 'Dir save wrote file')

    // Token, absolute workspace path, outside secret, and temp names never
    // appear in service output.
    s.assertNoLeaks()
    check(s.allRaw.includes(work) === false, 'absolute workspace path leaked in output')
    check(s.allRaw.includes('OUTSIDE-SAVE-SECRET') === false, 'outside secret leaked in output')
    check(s.allRaw.includes(tempPrefix) === false, 'temp name leaked in output')
  }
  finally {
    await s.quit()
  }
  console.log('save-check: PASS symlink/binary/failure/privacy/role/Dir gating')
}

async function testWindowedRevisionAndRestore(root, token) {
  const { s, work } = await startService(root, 'windowed', { token, windowed: true })

  try {
    writeFile(Path.join(work, 'rev.txt'), 'abc\n', 0o600)
    let r = await s.request('open', { op: 'open-file', path: 'rev.txt', base_seq: 0 })

    check(r.ok === true, 'windowed open failed')
    r = await s.request('pt', { op: 'apply', event: [ 'command', 'set-point', '2' ], base_seq: 1 })
    check(r.ok === true, 'windowed set-point failed')
    r = await s.request('type', { op: 'apply', event: [ 'type', 'X' ], base_seq: 2 })
    check(r.ok === true, 'windowed edit failed')
    let act = activeEditable(r.view)
    const rev = act.window.content_revision

    check(act.window.dirty_from_line != null, 'edit did not set dirty_from_line')
    const point = r.view.buffer.point

    r = await s.request('save', { op: 'save', base_seq: 3 })
    check(r.ok === true, 'windowed save failed')
    act = activeEditable(r.view)
    check(act.window.content_revision === rev, 'save changed content_revision: ' + rev + ' -> ' +
          act.window.content_revision)
    check(!Object.hasOwn(act.window, 'dirty_from_line'), 'save did not clear dirty_from_line')
    check(r.view.buffer.modified === false && r.view.buffer.point === point &&
          r.view.echo === 'Saved', 'windowed save buffer state mismatch')
    check(Fs.readFileSync(Path.join(work, 'rev.txt'), 'utf8') === 'abXc\n',
          'windowed saved bytes mismatch')
    r = await s.request('undo', { op: 'apply', event: [ 'command', 'undo' ], base_seq: 4 })
    check(r.ok === true, 'undo after save failed: ' + JSON.stringify(r).slice(0, 200))
    const range = await s.request('undo-range', { op: 'view-range', start_line: 0, count: 4 })

    check(range.ok === true && range.lines[ 0 ] === 'abc', 'undo after save did not restore text')
    assertNoTemps(work)
  }
  finally {
    await s.quit()
  }

  // Command-role restore-save after saves: mode 0600 and no token/outside
  // secret/temp leakage.
  const restorePath = Path.join(root, 'restore.json')
  const { s: cmd, work: cwork } = await startService(root, 'restore', {
    role: 'command', token, extra: [ '--restore-file', restorePath ],
  })

  try {
    writeFile(Path.join(cwork, 'r.txt'), 'one\n', 0o640)
    let r = await cmd.request('open', { op: 'open-file', path: 'r.txt', base_seq: 0 })
    check(r.ok === true, 'restore open failed')
    r = await cmd.request('edit', { op: 'apply', event: [ 'type', 'TWO' ], base_seq: 1 })
    check(r.ok === true, 'restore edit failed')
    r = await cmd.request('save', { op: 'save', base_seq: 2 })
    check(r.ok === true, 'restore save failed')
    r = await cmd.request('restore', { op: 'restore-save' })
    check(r.ok === true, 'restore-save failed: ' + JSON.stringify(r))
    const text = Fs.readFileSync(restorePath, 'utf8')

    check(modeOf(restorePath) === 0o600, 'restore file mode want 0600')
    check(text.includes(token) === false && text.includes('OUTSIDE-SAVE-SECRET') === false,
          'restore file leaked token/outside secret')
    assertNoTemps(root)
  }
  finally {
    await cmd.quit()
  }
  console.log('save-check: PASS windowed content_revision/dirty/undo + restore privacy')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  const root = tempRoot()
  const tokenPath = Path.join(root, 'token')
  const tokenValue = 'save-check-token-0123456789abcdef0123456789abcdef'
  const token = { path: tokenPath, value: tokenValue }

  Fs.writeFileSync(tokenPath, tokenValue + '\n', { mode: 0o600 })
  Fs.chmodSync(tokenPath, 0o600)
  try {
    await testAtomicAndBytes(root, token)
    await testSymlinkBinaryFailureAndPrivacy(root, token)
    await testWindowedRevisionAndRestore(root, token)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('save-check: PASS all regular save audit checks')
}

main().catch(err => {
  console.error('save-check: FAIL ' + String(err?.message || err))
  Process.exit(1)
})
