#!/usr/bin/env node

// Electron-Bred editor keys/commands acceptance check (stdio v1 service +
// canonical v0 scenario parity). Covers A-d/A-Delete, A-Backspace/A-BS,
// A-c/A-l/A-u, A-t, C-x t, A-= count region, C-A-a/C-A-e top-level moves,
// command equivalents, UTF-8 byte offsets, mark/undo/redo/dirty/save,
// windowed content_revision stability, read-only role and Dir read-only-view
// rejection with no seq bump, canonical contract checks, and C baseline byte
// parity for existing fixtures. Node stdlib only.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const providedCbin = Process.argv[3] ? Path.resolve(Process.argv[3]) : null
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const sliceDir = Path.join(repoRoot, 'slice')

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

class StdioSession {
  constructor(args, helloExtra = {}) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.helloExtra = helloExtra
    this.child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exited = { code, signal }
        resolve(this.exited)
        for (const w of this.waiters.splice(0))
          w.reject(new Error('session closed code=' + code + ' signal=' + signal +
            ' stderr=' + this.stderr.trim()))
      })
    })
    this.child.stdin.on('error', () => {})
    this.child.stdout.setEncoding('utf8')
    this.child.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.abort(new Error('non-JSON line: ' + raw.slice(0, 200)))
          return
        }
        this.lines.push(value)
        this.wake()
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', c => { this.stderr += c })
    this.child.on('error', err => this.abort(err))
  }

  abort(err) {
    if (this.fatal == null)
      this.fatal = err
    for (const w of this.waiters.splice(0))
      w.reject(err)
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ line ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(line)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 5000) {
    if (this.fatal)
      return Promise.reject(this.fatal)
    const idx = this.lines.findIndex(pred)

    if (idx >= 0)
      return Promise.resolve(this.lines.splice(idx, 1)[ 0 ])
    return new Promise((resolve, reject) => {
      const w = { pred, resolve: v => { clearTimeout(timer); resolve(v) },
                  reject: e => { clearTimeout(timer); reject(e) } }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc +
          ' buffered=' + this.lines.slice(0, 4).map(l => JSON.stringify(l).slice(0, 180)).join(' | ') +
          ' stderr=' + this.stderr.trim()))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.child.stdin.write(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    return await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs)
  }

  async close() {
    this.child.stdin.end()
    const r = await this.exitPromise

    check(r.code === 0, 'stdio session exit code=' + r.code + ' signal=' + r.signal +
      ' stderr=' + this.stderr.trim())
    check(this.stderr.trim() === '', 'unexpected stdio stderr: ' + this.stderr.trim())
    return r
  }
}

async function openService(work, opts = {}) {
  const role = opts.role || 'edit'
  const windowed = opts.windowed === true
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', opts.contextID || 'ctx-editkeys',
    '--role', role,
  ]
  const helloExtra = windowed
    ? { capabilities: [ 'view-window-v1', 'view-only-events' ], view_schema: 2 }
    : {}
  const s = new StdioSession(args, helloExtra)
  let counter = 0
  const request = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await request('hello', {
    protocol: 'trich-context', protocol_version: 1, role, ...helloExtra,
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  const svc = {
    s, request, role, windowed, seq: 0,
    async openFile(path) {
      const r = await request('open', { path, base_seq: svc.seq })

      check(r.ok === true, 'open ' + path + ' failed: ' + JSON.stringify(r).slice(0, 350))
      if (typeof r.seq === 'number')
        svc.seq = r.seq
      return r
    },
    async apply(event) {
      const r = await request('apply', { event, base_seq: svc.seq })

      check(r.ok === true, 'apply ' + JSON.stringify(event) + ' failed: ' +
        JSON.stringify(r).slice(0, 350))
      if (typeof r.seq === 'number')
        svc.seq = r.seq
      return r
    },
    async applyRaw(event) {
      return await request('apply', { event, base_seq: svc.seq })
    },
    async state() {
      return await request('state')
    },
    async view() {
      return await request('view')
    },
  }
  return svc
}

async function closeService(svc) {
  await svc.s.close().catch(() => {})
  if (svc.s.exited == null) {
    svc.s.child.kill('SIGKILL')
    await svc.s.exitPromise.catch(() => {})
  }
}

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-editkeys-check-' + name + '-'))
}

function writeFile(dir, name, text) {
  Fs.writeFileSync(Path.join(dir, name), text, 'utf8')
}

function activeEditable(view) {
  check(view != null && Array.isArray(view.views), 'view missing views: ' + JSON.stringify(view).slice(0, 200))
  const focus = view.focus || ''
  const item = view.views.find(v => v.kind === 'editable' && (focus === '' || v.id === focus))

  check(item != null, 'no focused editable surface in view')
  return item
}

function windowText(view) {
  const item = activeEditable(view)

  check(item.window != null && Array.isArray(item.window.lines),
    'windowed editable missing window lines')
  return item.window.lines.join('\n')
}

function windowRevision(view) {
  const item = activeEditable(view)

  check(item.window != null && typeof item.window.content_revision === 'number',
    'windowed editable missing content_revision')
  return item.window.content_revision
}

function contractCheck(tempDir, label, stateResp) {
  const statePath = Path.join(tempDir, label + '.state')
  const framePath = Path.join(tempDir, label + '.frame')

  Fs.writeFileSync(statePath, stateResp.state, 'utf8')
  Fs.writeFileSync(framePath, stateResp.frame, 'utf8')
  const r = spawnSync(Process.execPath, [ contractScript, 'check', statePath, framePath ], {
    cwd: repoRoot, encoding: 'utf8',
  })

  check(r.status === 0, label + ' canonical contract failed: ' + (r.stderr || r.stdout || '').trim())
}

function assertUTF8(text, label) {
  check(Buffer.from(text, 'utf8').toString('utf8') === text && !text.includes('\uFFFD'),
    label + ': invalid UTF-8 text ' + JSON.stringify(text))
}

async function testDeleteKeys(tempDir) {
  const work = Path.join(tempDir, 'delete-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'del.txt', 'one two three\n')
  writeFile(work, 'alias.txt', 'foo---bar baz\n')
  writeFile(work, 'alias2.txt', 'one two')
  writeFile(work, 'uni.txt', 'αβ γδ\n')
  const svc = await openService(work, { contextID: 'ctx-editkeys-delete' })

  try {
    let r = await svc.openFile('del.txt')

    check(r.view.buffer.text === 'one two three\n' && r.view.point.offset === 0,
      'delete open state mismatch')
    r = await svc.apply([ 'key', 'A-d' ])
    check(r.view.buffer.text === ' two three\n' && r.view.buffer.point === 0 &&
      r.view.buffer.modified === true, 'A-d state mismatch: ' + JSON.stringify(r.view.buffer))
    check(r.clipboard && r.clipboard.action === 'delete-word' &&
      r.clipboard.text === 'one' && r.clipboard.bytes === 3,
      'A-d clipboard mismatch: ' + JSON.stringify(r.clipboard))
    r = await svc.apply([ 'key', 'A-Delete' ])
    check(r.view.buffer.text === ' three\n' && r.clipboard.text === ' two' &&
      r.clipboard.action === 'delete-word', 'A-Delete alias mismatch: ' +
      JSON.stringify(r.view.buffer) + ' clipboard=' + JSON.stringify(r.clipboard))
    r = await svc.apply([ 'command', 'undo' ])
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.text === 'one two three\n' && r.view.buffer.modified === false &&
      r.view.buffer.point === 0, 'undo A-d/A-Delete mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'redo' ])
    check(r.view.buffer.text === ' two three\n' && r.view.buffer.modified === true,
      'redo A-d mismatch')
    await svc.apply([ 'command', 'undo' ])

    // A-Backspace/A-BS delete the previous word (and separators to point).
    await svc.apply([ 'command', 'set-point', 13 ])
    r = await svc.apply([ 'key', 'A-Backspace' ])
    check(r.view.buffer.text === 'one two \n' && r.view.buffer.point === 8 &&
      r.clipboard.action === 'delete-word' && r.clipboard.text === 'three',
      'A-Backspace mismatch: ' + JSON.stringify(r.view.buffer) + ' clipboard=' +
      JSON.stringify(r.clipboard))
    await svc.apply([ 'command', 'undo' ])
    await svc.openFile('alias.txt')
    await svc.apply([ 'command', 'set-point', 3 ])
    r = await svc.apply([ 'key', 'A-BS' ])
    check(r.view.buffer.text === '---bar baz\n' && r.clipboard.text === 'foo',
      'A-BS alias mismatch: ' + JSON.stringify(r.view.buffer) + ' clipboard=' +
      JSON.stringify(r.clipboard))
    await svc.openFile('alias2.txt')
    await svc.apply([ 'command', 'set-point', 4 ])
    r = await svc.apply([ 'key', 'M-Backspace' ])
    check(r.view.buffer.text === 'two' && r.view.buffer.point === 0 &&
      r.clipboard.text === 'one ', 'M-Backspace separator mismatch: ' +
      JSON.stringify(r.view.buffer) + ' clipboard=' + JSON.stringify(r.clipboard))

    // UTF-8 byte offsets and no split multi-byte runes.
    await svc.openFile('uni.txt')
    await svc.apply([ 'command', 'set-point', 5 ])
    r = await svc.apply([ 'key', 'A-d' ])
    check(r.view.buffer.text === 'αβ \n' && r.clipboard.text === 'γδ' &&
      r.clipboard.bytes === 4, 'Unicode A-d mismatch: ' + JSON.stringify(r.view.buffer) +
      ' clipboard=' + JSON.stringify(r.clipboard))
    assertUTF8(r.view.buffer.text, 'Unicode A-d')
    await svc.apply([ 'command', 'undo' ])
    await svc.apply([ 'command', 'set-point', 4 ])
    r = await svc.apply([ 'key', 'A-Backspace' ])
    check(r.view.buffer.text === ' γδ\n' && r.clipboard.text === 'αβ' &&
      r.clipboard.bytes === 4, 'Unicode A-Backspace mismatch: ' +
      JSON.stringify(r.view.buffer) + ' clipboard=' + JSON.stringify(r.clipboard))
    assertUTF8(r.view.buffer.text, 'Unicode A-Backspace')

    // Save/undo/redo byte exactness through service.
    await svc.openFile('del.txt')
    await svc.apply([ 'command', 'set-point', 0 ])
    await svc.apply([ 'key', 'A-d' ])
    await svc.apply([ 'command', 'set-point', 1 ])
    await svc.apply([ 'key', 'C-x t' ])
    r = await svc.apply([ 'key', 'C-x C-s' ])
    const saved = 't wo three\n'
    const savedText = r.view.buffer.text

    check(r.view.echo === 'Saved' && r.view.buffer.modified === false,
      'delete-key save mismatch: ' + JSON.stringify(r.view.echo) +
      ' modified=' + r.view.buffer.modified)
    check(Fs.readFileSync(Path.join(work, 'del.txt'), 'utf8') === saved &&
      savedText === saved, 'delete-key saved bytes mismatch: got=' +
      JSON.stringify(Fs.readFileSync(Path.join(work, 'del.txt'), 'utf8')) +
      ' view=' + JSON.stringify(savedText))
    r = await svc.apply([ 'command', 'undo' ])
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.text === 'one two three\n' && r.view.buffer.modified === false,
      'delete-key undo-all mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'redo' ])
    r = await svc.apply([ 'command', 'redo' ])
    check(r.view.buffer.text === savedText, 'delete-key redo-all mismatch')
    contractCheck(tempDir, 'delete', await svc.state())
    console.log('editkeys-check: PASS A-d/A-Delete/A-Backspace/A-BS clipboard/undo/redo/save/unicode')
  }
  finally {
    await closeService(svc)
  }
}

async function testCaseAndTransposeKeys(tempDir) {
  const work = Path.join(tempDir, 'case-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'case.txt', 'hello world\n')
  writeFile(work, 'dollar.txt', 'foo$bar\n')
  writeFile(work, 'uni.txt', 'über café\n')
  writeFile(work, 'mark.txt', 'İx yz\n')
  writeFile(work, 'trans.txt', 'foo bar baz\n')
  writeFile(work, 'comma.txt', 'one,two\n')
  writeFile(work, 'untrans.txt', 'αβ γδ\n')
  writeFile(work, 'chars.txt', 'abcd\n')
  writeFile(work, 'lines.txt', 'ab\ncd\n')
  writeFile(work, 'uchars.txt', 'αβ\n')
  writeFile(work, 'markchars.txt', 'ab\n')
  const svc = await openService(work, { contextID: 'ctx-editkeys-case' })

  try {
    await svc.openFile('case.txt')
    let r = await svc.apply([ 'key', 'A-c' ])

    check(r.view.buffer.text === 'Hello world\n' && r.view.buffer.point === 5 &&
      r.view.buffer.modified === true, 'A-c mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.text === 'hello world\n' && r.view.buffer.point === 0 &&
      r.view.buffer.modified === false, 'undo A-c mismatch')
    r = await svc.apply([ 'command', 'redo' ])
    check(r.view.buffer.text === 'Hello world\n' && r.view.buffer.point === 5,
      'redo A-c mismatch')
    r = await svc.apply([ 'key', 'A-c' ])
    check(r.view.buffer.text === 'Hello World\n' && r.view.buffer.point === 11,
      'A-c leading space group mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'set-point', 0 ])
    r = await svc.apply([ 'key', 'A-l' ])
    check(r.view.buffer.text === 'hello World\n' && r.view.buffer.point === 5,
      'A-l mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'set-point', 0 ])
    r = await svc.apply([ 'key', 'A-u' ])
    check(r.view.buffer.text === 'HELLO World\n' && r.view.buffer.point === 5,
      'A-u mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'set-point', 6 ])
    r = await svc.apply([ 'command', 'uppercase word' ])
    check(r.view.buffer.text === 'HELLO WORLD\n' && r.view.buffer.point === 11,
      'command uppercase mismatch: ' + JSON.stringify(r.view.buffer))

    // '$' is Other for CodeMirror-style group selection.
    await svc.openFile('dollar.txt')
    r = await svc.apply([ 'key', 'A-u' ])
    check(r.view.buffer.text === 'FOO$bar\n' && r.view.buffer.point === 3,
      'dollar group mismatch: ' + JSON.stringify(r.view.buffer))

    // Unicode case mapping and byte offsets.
    await svc.openFile('uni.txt')
    r = await svc.apply([ 'key', 'A-c' ])
    check(r.view.buffer.text === 'Über café\n' && r.view.buffer.point === 5,
      'Unicode A-c mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'set-point', 0 ])
    r = await svc.apply([ 'key', 'A-u' ])
    check(r.view.buffer.text === 'ÜBER café\n' && r.view.buffer.point === 5,
      'Unicode A-u mismatch: ' + JSON.stringify(r.view.buffer))
    assertUTF8(r.view.buffer.text, 'Unicode case')

    // Length-changing case maps active mark and undo restores it.
    await svc.openFile('mark.txt')
    await svc.apply([ 'command', 'set-point', 3 ])
    await svc.apply([ 'command', 'set-mark' ])
    await svc.apply([ 'command', 'set-point', 0 ])
    r = await svc.apply([ 'key', 'A-l' ])
    check(r.view.buffer.text === 'ix yz\n' && r.view.buffer.point === 2 &&
      r.view.buffer.mark === 2 && r.view.buffer.modified === true,
      'length-changing case mark mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.text === 'İx yz\n' && r.view.buffer.mark === 3 &&
      r.view.buffer.point === 0, 'undo length-changing case mismatch: ' +
      JSON.stringify(r.view.buffer))

    // Transpose words: punctuation, lines, unicode, no-op, undo/redo.
    await svc.openFile('trans.txt')
    await svc.apply([ 'command', 'set-point', 4 ])
    r = await svc.apply([ 'key', 'A-t' ])
    check(r.view.buffer.text === 'bar foo baz\n' && r.view.buffer.point === 7 &&
      r.view.buffer.modified === true, 'A-t mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.text === 'foo bar baz\n' && r.view.buffer.point === 4 &&
      r.view.buffer.modified === false, 'undo A-t mismatch')
    r = await svc.apply([ 'command', 'redo' ])
    check(r.view.buffer.text === 'bar foo baz\n' && r.view.buffer.point === 7,
      'redo A-t mismatch')
    await svc.openFile('comma.txt')
    await svc.apply([ 'command', 'set-point', 4 ])
    r = await svc.apply([ 'key', 'A-t' ])
    check(r.view.buffer.text === 'two,one\n' && r.view.buffer.point === 7,
      'A-t punctuation mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.openFile('untrans.txt')
    await svc.apply([ 'command', 'set-point', 5 ])
    r = await svc.apply([ 'key', 'A-t' ])
    check(r.view.buffer.text === 'γδ αβ\n' && r.view.buffer.point === 9,
      'Unicode A-t mismatch: ' + JSON.stringify(r.view.buffer))
    assertUTF8(r.view.buffer.text, 'Unicode A-t')

    // Transpose chars: normal, EOF/BOF no-op, line start/end, unicode.
    await svc.openFile('chars.txt')
    await svc.apply([ 'command', 'set-point', 2 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'acbd\n' && r.view.buffer.point === 3 &&
      r.view.buffer.modified === true, 'C-x t mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.text === 'abcd\n' && r.view.buffer.point === 2 &&
      r.view.buffer.modified === false, 'undo C-x t mismatch')
    r = await svc.apply([ 'command', 'redo' ])
    check(r.view.buffer.text === 'acbd\n' && r.view.buffer.point === 3,
      'redo C-x t mismatch')
    await svc.apply([ 'command', 'set-point', 0 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'acbd\n' && r.view.buffer.point === 0 &&
      r.view.buffer.modified === true, 'C-x t BOF no-op mismatch')
    await svc.apply([ 'command', 'set-point', 5 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'acbd\n' && r.view.buffer.point === 5,
      'C-x t EOF no-op mismatch')
    await svc.openFile('lines.txt')
    await svc.apply([ 'command', 'set-point', 2 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'a\nbcd\n' && r.view.buffer.point === 3,
      'C-x t line-end newline mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'undo' ])
    await svc.apply([ 'command', 'set-point', 3 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'abc\nd\n' && r.view.buffer.point === 4,
      'C-x t line-start newline mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.openFile('uchars.txt')
    await svc.apply([ 'command', 'set-point', 2 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'βα\n' && r.view.buffer.point === 4,
      'Unicode C-x t mismatch: ' + JSON.stringify(r.view.buffer))
    assertUTF8(r.view.buffer.text, 'Unicode C-x t')

    // Empty mark at point tracks transpose; a non-empty region is left alone.
    await svc.openFile('markchars.txt')
    await svc.apply([ 'command', 'set-point', 1 ])
    await svc.apply([ 'key', 'C-space' ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'ba\n' && r.view.buffer.point === 2 &&
      r.view.buffer.mark === 2 && r.view.buffer.modified === true,
      'C-x t empty mark mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'undo' ])
    await svc.apply([ 'command', 'unset-mark' ])
    await svc.apply([ 'command', 'set-point', 0 ])
    await svc.apply([ 'command', 'set-mark' ])
    await svc.apply([ 'command', 'set-point', 1 ])
    r = await svc.apply([ 'key', 'C-x t' ])
    check(r.view.buffer.text === 'ab\n' && r.view.buffer.point === 1 &&
      r.view.buffer.mark === 0 && r.view.buffer.modified === false,
      'C-x t non-empty region mismatch: ' + JSON.stringify(r.view.buffer))
    contractCheck(tempDir, 'case-transpose', await svc.state())
    console.log('editkeys-check: PASS A-c/A-l/A-u/A-t/C-x t groups/mark/unicode/undo/redo')
  }
  finally {
    await closeService(svc)
  }
}

async function testCountTopAndEquivalence(tempDir) {
  const work = Path.join(tempDir, 'count-top-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'count.txt', 'one two\nTHREE\n')
  writeFile(work, 'unicount.txt', 'αβ γ\n')
  writeFile(work, 'top.txt', 'def a\n  body\n\ndef b\n  body\n')
  writeFile(work, 'wode.txt', 'body\n  indented\n#if x\ntext\n')
  writeFile(work, 'crlf.txt', 'def a\r\n  body\r\ndef b\r\n')
  const svc = await openService(work, { contextID: 'ctx-editkeys-count' })

  try {
    await svc.openFile('count.txt')
    const baseState = await svc.state()
    let r = await svc.apply([ 'key', 'A-=' ])

    check(r.view.echo === 'Region has 0 lines, 0 words, 0 characters',
      'count no-mark echo mismatch: ' + JSON.stringify(r.view.echo))
    check(r.view.buffer.text === 'one two\nTHREE\n' && r.view.buffer.point === 0 &&
      r.view.buffer.modified === false, 'count no-mark mutated buffer')
    check((await svc.state()).state === baseState.state,
      'count no-mark changed canonical state')

    await svc.apply([ 'key', 'C-space' ])
    await svc.apply([ 'command', 'set-point', 7 ])
    const markedState = await svc.state()
    r = await svc.apply([ 'key', 'A-=' ])
    check(r.view.echo === 'Region has 1 lines, 2 words, 7 characters',
      'count region echo mismatch: ' + JSON.stringify(r.view.echo))
    check(r.view.buffer.text === 'one two\nTHREE\n' && r.view.buffer.point === 7 &&
      r.view.buffer.mark === 0 && r.view.buffer.modified === false,
      'count region mutated buffer: ' + JSON.stringify(r.view.buffer))
    check((await svc.state()).state === markedState.state,
      'count region changed canonical state')

    // Reversed region via mark-exchange gives identical counts.
    await svc.apply([ 'key', 'C-x C-x' ])
    r = await svc.apply([ 'key', 'A-=' ])
    check(r.view.echo === 'Region has 1 lines, 2 words, 7 characters' &&
      r.view.buffer.mark === 7 && r.view.buffer.point === 0,
      'reversed count mismatch: ' + JSON.stringify(r.view.buffer) + ' echo=' +
      JSON.stringify(r.view.echo))
    await svc.apply([ 'key', 'C-x C-x' ])
    await svc.apply([ 'command', 'set-point', 14 ])
    r = await svc.apply([ 'key', 'A-=' ])
    check(r.view.echo === 'Region has 3 lines, 3 words, 14 characters',
      'full-region count mismatch: ' + JSON.stringify(r.view.echo))
    check(r.view.buffer.modified === false, 'count full region marked modified')

    await svc.openFile('unicount.txt')
    await svc.apply([ 'key', 'C-space' ])
    await svc.apply([ 'command', 'set-point', 7 ])
    r = await svc.apply([ 'key', 'A-=' ])
    check(r.view.echo === 'Region has 1 lines, 2 words, 4 characters',
      'unicode count mismatch: ' + JSON.stringify(r.view.echo))
    await svc.apply([ 'command', 'set-point', 8 ])
    r = await svc.apply([ 'key', 'A-=' ])
    check(r.view.echo === 'Region has 2 lines, 2 words, 5 characters',
      'unicode full count mismatch: ' + JSON.stringify(r.view.echo))
    check(r.view.buffer.modified === false, 'unicode count marked modified')

    // Top-level start/end line heuristics + mark preserved + no undo/dirty.
    await svc.openFile('top.txt')
    const topState = await svc.state()
    await svc.apply([ 'command', 'set-point', 22 ])
    r = await svc.apply([ 'key', 'C-A-a' ])
    check(r.view.buffer.point === 14 && r.view.buffer.text === 'def a\n  body\n\ndef b\n  body\n' &&
      r.view.buffer.modified === false, 'C-A-a mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'set-point', 3 ])
    r = await svc.apply([ 'key', 'C-A-e' ])
    check(r.view.buffer.point === 14 && r.view.buffer.modified === false,
      'C-A-e mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'set-point', 22 ])
    await svc.apply([ 'key', 'C-space' ])
    await svc.apply([ 'command', 'set-point', 3 ])
    r = await svc.apply([ 'key', 'C-A-e' ])
    check(r.view.buffer.point === 14 && r.view.buffer.mark === 22 &&
      r.view.buffer.modified === false, 'C-A-e mark preservation mismatch: ' +
      JSON.stringify(r.view.buffer))
    check((await svc.state()).state !== topState.state, 'top-level state did not move point')
    r = await svc.apply([ 'command', 'undo' ])
    check(r.view.buffer.point === 14 && r.view.buffer.text === 'def a\n  body\n\ndef b\n  body\n',
      'top-level move created undo entry')

    await svc.openFile('wode.txt')
    await svc.apply([ 'command', 'set-point', 23 ])
    r = await svc.apply([ 'command', 'top level start', '#if' ])
    check(r.view.buffer.point === 0 && r.view.buffer.modified === false,
      'top-level extras mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.openFile('crlf.txt')
    await svc.apply([ 'command', 'set-point', 22 ])
    r = await svc.apply([ 'key', 'C-A-a' ])
    check(r.view.buffer.point === 15 && r.view.buffer.modified === false,
      'CRLF C-A-a mismatch: ' + JSON.stringify(r.view.buffer))
    await svc.apply([ 'command', 'set-point', 18 ])
    r = await svc.apply([ 'key', 'C-A-e' ])
    check(r.view.buffer.point === 22, 'CRLF C-A-e mismatch: ' +
      JSON.stringify(r.view.buffer))

    // Key/command equivalence across all new command names.
    const pairs = [
      [ 'A-d', 'delete next word', 'one two\n', 0 ],
      [ 'A-Backspace', 'delete previous word', 'one two\n', 7 ],
      [ 'A-c', 'capitalize word', 'hello world\n', 0 ],
      [ 'A-l', 'lowercase word', 'HELLO world\n', 0 ],
      [ 'A-u', 'uppercase word', 'hello world\n', 0 ],
      [ 'A-t', 'transpose words', 'foo bar\n', 4 ],
      [ 'C-x t', 'transpose chars', 'abcd\n', 2 ],
      [ 'A-=', 'count region', 'one two\n', 4 ],
      [ 'C-A-a', 'top level start', 'a\n  b\nc\n', 6 ],
      [ 'C-A-e', 'top level end', 'a\n  b\nc\n', 2 ],
    ]

    for (let i = 0; i < pairs.length; i++) {
      const [ key, cmd, text, pos ] = pairs[ i ]
      const kf = 'eq-key-' + i + '.txt'
      const cf = 'eq-cmd-' + i + '.txt'

      writeFile(work, kf, text)
      writeFile(work, cf, text)
      await svc.openFile(kf)
      await svc.apply([ 'command', 'set-point', pos ])
      await svc.apply([ 'key', 'C-space' ])
      const rk = await svc.apply([ 'key', key ])
      const kView = rk.view

      await svc.openFile(cf)
      await svc.apply([ 'command', 'set-point', pos ])
      await svc.apply([ 'key', 'C-space' ])
      const rc = await svc.apply([ 'command', cmd ])
      const cView = rc.view

      check(kView.buffer.text === cView.buffer.text &&
        kView.buffer.point === cView.buffer.point &&
        kView.buffer.mark === cView.buffer.mark &&
        kView.buffer.modified === cView.buffer.modified &&
        kView.echo === cView.echo &&
        JSON.stringify(rk.clipboard || null) === JSON.stringify(rc.clipboard || null),
        key + ' vs ' + cmd + ' diverged: key=' + JSON.stringify(kView.buffer) +
        ' cmd=' + JSON.stringify(cView.buffer) + ' echo=' + JSON.stringify(kView.echo) +
        '/' + JSON.stringify(cView.echo) + ' clip=' + JSON.stringify(rk.clipboard) +
        '/' + JSON.stringify(rc.clipboard))
    }
    contractCheck(tempDir, 'count-top', await svc.state())
    console.log('editkeys-check: PASS A-=/C-A-a/C-A-e non-mutating count/top-level + key/command equivalence')
  }
  finally {
    await closeService(svc)
  }
}

async function testWindowedRevision(tempDir) {
  const work = Path.join(tempDir, 'windowed-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'rev.txt', 'one two\n')
  const svc = await openService(work, { windowed: true, contextID: 'ctx-editkeys-windowed' })

  try {
    let r = await svc.openFile('rev.txt')

    const rev0 = windowRevision(r.view)

    check(windowText(r.view) === 'one two\n', 'windowed open text mismatch: ' +
      JSON.stringify(windowText(r.view)))
    r = await svc.apply([ 'key', 'A-d' ])
    const rev1 = windowRevision(r.view)

    check(rev1 > rev0 && windowText(r.view) === ' two\n' && r.view.buffer.modified === true,
      'windowed A-d mismatch: rev ' + rev0 + '->' + rev1 + ' text=' +
      JSON.stringify(windowText(r.view)))
    r = await svc.apply([ 'command', 'undo' ])
    const rev2 = windowRevision(r.view)

    check(rev2 > rev1 && windowText(r.view) === 'one two\n',
      'windowed undo mismatch: rev ' + rev1 + '->' + rev2)

    await svc.apply([ 'key', 'C-space' ])
    await svc.apply([ 'command', 'set-point', 3 ])
    r = await svc.apply([ 'key', 'A-=' ])
    check(r.view.echo === 'Region has 1 lines, 1 words, 3 characters' &&
      windowRevision(r.view) === rev2 && windowText(r.view) === 'one two\n',
      'windowed count changed revision/state: ' + JSON.stringify(r.view.echo) +
      ' rev=' + windowRevision(r.view) + ' want=' + rev2)
    r = await svc.apply([ 'key', 'C-A-a' ])
    check(r.view.buffer.point === 0 && windowRevision(r.view) === rev2,
      'windowed top-level move changed revision: ' + windowRevision(r.view) +
      ' want=' + rev2)

    r = await svc.apply([ 'key', 'A-c' ])
    const rev3 = windowRevision(r.view)

    check(rev3 > rev2 && windowText(r.view) === 'One two\n',
      'windowed A-c mismatch: rev ' + rev2 + '->' + rev3 + ' text=' +
      JSON.stringify(windowText(r.view)))
    r = await svc.apply([ 'key', 'C-x C-s' ])
    check(r.view.echo === 'Saved' && r.view.buffer.modified === false &&
      windowRevision(r.view) === rev3, 'windowed save mismatch: ' +
      JSON.stringify(r.view.echo) + ' rev=' + windowRevision(r.view) + ' want=' + rev3)
    check(Fs.readFileSync(Path.join(work, 'rev.txt'), 'utf8') === 'One two\n',
      'windowed saved bytes mismatch')
    contractCheck(tempDir, 'windowed', await svc.state())
    console.log('editkeys-check: PASS windowed content_revision stability + save/undo')
  }
  finally {
    await closeService(svc)
  }
}

async function testReadOnlyAndNonEditable(tempDir) {
  const work = Path.join(tempDir, 'role-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'ro.txt', 'one two\n')
  const keys = [
    'A-d', 'A-Delete', 'A-Backspace', 'A-BS', 'A-c', 'A-l', 'A-u', 'A-t',
    'C-x t', 'A-=', 'C-A-a', 'C-A-e',
  ]
  const cmds = [
    'delete next word', 'delete previous word', 'capitalize word',
    'lowercase word', 'uppercase word', 'transpose words',
    'transpose chars', 'count region', 'top level start', 'top level end',
  ]
  const editSvc = await openService(work, { contextID: 'ctx-editkeys-dir' })

  try {
    await editSvc.openFile('ro.txt')
    let r = await editSvc.request('open-dir', { path: '.', base_seq: editSvc.seq })

    check(r.ok === true, 'open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    if (typeof r.seq === 'number')
      editSvc.seq = r.seq
    const seq = editSvc.seq
    const beforeState = await editSvc.state()

    for (const event of [ ...keys.map(k => [ 'key', k ]),
                          ...cmds.map(c => [ 'command', c ]) ]) {
      r = await editSvc.request('apply', { event, base_seq: seq })

      check(r.ok === false && r.code === 'read_only_view' && r.seq === seq,
        'Dir focus allowed ' + JSON.stringify(event) + ': ' + JSON.stringify(r).slice(0, 300))
    }
    check((await editSvc.state()).state === beforeState.state,
      'Dir read-only rejections changed canonical state')
    check(Fs.readFileSync(Path.join(work, 'ro.txt'), 'utf8') === 'one two\n',
      'Dir read-only rejection changed file')
  }
  finally {
    await closeService(editSvc)
  }

  const roSvc = await openService(work, { role: 'read-only', contextID: 'ctx-editkeys-ro' })

  try {
    for (const event of [ ...keys.map(k => [ 'key', k ]),
                          ...cmds.map(c => [ 'command', c ]) ]) {
      const r = await roSvc.request('apply', { event, base_seq: 0 })

      check(r.ok === false && r.code === 'capability_denied' && r.seq === 0,
        'read-only role allowed ' + JSON.stringify(event) + ': ' + JSON.stringify(r).slice(0, 300))
    }
    check(Fs.readFileSync(Path.join(work, 'ro.txt'), 'utf8') === 'one two\n',
      'read-only role rejection changed file')
  }
  finally {
    await closeService(roSvc)
  }
  console.log('editkeys-check: PASS Dir read_only_view and read-only role capability_denied (no seq bump)')
}

function testAgentCLIEditKeys(tempDir) {
  const work = Path.join(tempDir, 'cli-work')
  const cli = Path.join(repoRoot, 'agent-cli', 'agent-cli.mjs')
  const run = commands => spawnSync(Process.execPath, [
    cli, '--work', work, '--bin', binary, '--session', 'ek-cli',
    '--context-id', 'ctx-editkeys-cli',
  ], {
    input: commands.map(c => JSON.stringify(c)).join('\n') + '\n',
    encoding: 'utf8',
  })

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'cli.txt', 'one two\n')
  writeFile(work, 'trans.txt', 'foo bar\n')
  writeFile(work, 'chars.txt', 'abcd\n')
  const commands = [
    { op: 'open', path: 'cli.txt' },
    { op: 'delete-next-word' },
    { op: 'key', keys: 'C-x u' },
    { op: 'capitalize-word' },
    { op: 'edit', event: [ 'command', 'undo' ] },
    { op: 'uppercase-word' },
    { op: 'edit', event: [ 'command', 'undo' ] },
    { op: 'key', keys: 'C-space' },
    { op: 'key', keys: 'A-f' },
    { op: 'count-region' },
    { op: 'top-level-start' },
    { op: 'edit', event: [ 'command', 'set-point', 4 ] },
    { op: 'transpose-words' },
    { op: 'open', path: 'trans.txt' },
    { op: 'edit', event: [ 'command', 'set-point', 4 ] },
    { op: 'transpose-words' },
    { op: 'open', path: 'chars.txt' },
    { op: 'edit', event: [ 'command', 'set-point', 2 ] },
    { op: 'transpose-chars' },
    { op: 'open', path: 'cli.txt' },
    { op: 'key', keys: 'A->' },
    { op: 'key', keys: 'C-b' },
    { op: 'delete-previous-word' },
  ]
  const r = run(commands)

  check(r.status === 0, 'agent-cli edit keys exited ' + r.status + ': ' +
    (r.stderr || r.stdout || '').slice(0, 400))
  const responses = r.stdout.trim().split('\n').map(l => JSON.parse(l))

  check(responses.length === commands.length,
    'agent-cli edit keys response count mismatch: ' + responses.length)
  for (const item of responses)
    check(item.ok === true && item.type === 'response',
      'agent-cli edit keys failed: ' + JSON.stringify(item).slice(0, 300))
  check(responses[ 1 ].clipboard && responses[ 1 ].clipboard.action === 'delete-word' &&
    responses[ 1 ].clipboard.text === 'one' &&
    responses[ 1 ].view.buffer.text === ' two\n',
    'agent-cli delete-next-word mismatch: ' + JSON.stringify(responses[ 1 ]).slice(0, 300))
  check(responses[ 9 ].view.echo === 'Region has 1 lines, 1 words, 3 characters',
    'agent-cli count-region echo mismatch: ' + JSON.stringify(responses[ 9 ].view.echo))
  check(responses[ 10 ].view.buffer.point === 0,
    'agent-cli top-level-start mismatch: ' + JSON.stringify(responses[ 10 ].view.buffer))
  check(responses[ 12 ].view.buffer.text === 'two one\n' &&
    responses[ 15 ].view.buffer.text === 'bar foo\n' &&
    responses[ 18 ].view.buffer.text === 'acbd\n',
    'agent-cli semantic edit commands text mismatch: ' +
    JSON.stringify([ responses[ 12 ].view.buffer, responses[ 15 ].view.buffer,
                     responses[ 18 ].view.buffer ]))
  check(responses[ 22 ].clipboard && responses[ 22 ].clipboard.text === 'one' &&
    responses[ 22 ].view.buffer.text === 'two \n',
    'agent-cli delete-previous-word mismatch: ' + JSON.stringify(responses[ 22 ]).slice(0, 300))

  const bad = run([ { op: 'transpose-chars', x: 1 } ])

  check(bad.status === 4 && bad.stdout.includes('cli_invalid_command'),
    'agent-cli semantic edit-key field validation mismatch: status=' +
    bad.status + ' out=' + bad.stdout.slice(0, 300))
  console.log('editkeys-check: PASS agent-cli semantic edit-key commands + validation')
}

function compileBaseline(tmp) {
  const cc = Process.env.CC || 'cc'
  const cbin = Path.join(tmp, 'trich-slice-c')
  const sources = [ 'trich_slice.c', 'sexpr.c', 'scenario.c', 'protocol.c', 'cli.c' ]
    .map(name => Path.join(sliceDir, name))
  const r = spawnSync(cc, [
    '-O0', '-std=c11', '-Wall', '-Wextra', '-D_POSIX_C_SOURCE=200809L',
    '-o', cbin, ...sources,
  ], { cwd: repoRoot, encoding: 'utf8' })

  if (r.error)
    fail('compile C baseline failed to start: ' + r.error.message)
  check(r.status === 0, 'compile C baseline failed: ' + (r.stderr || r.stdout || ''))
  return cbin
}

function compareDirs(label, leftRoot, rightRoot, rel = '') {
  const leftDir = rel ? Path.join(leftRoot, rel) : leftRoot
  const rightDir = rel ? Path.join(rightRoot, rel) : rightRoot
  const left = Fs.readdirSync(leftDir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))
  const right = Fs.readdirSync(rightDir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))

  check(left.length === right.length && left.every((e, i) => e.name === right[ i ].name),
    label + ' workspace entries differ at ' + (rel || '.'))
  for (const e of left) {
    const child = rel ? Path.join(rel, e.name) : e.name
    const lPath = Path.join(leftRoot, child)
    const rPath = Path.join(rightRoot, child)

    if (e.isDirectory())
      compareDirs(label, leftRoot, rightRoot, child)
    else
      check(Buffer.compare(Fs.readFileSync(lPath), Fs.readFileSync(rPath)) === 0,
        label + ' workspace file differs: ' + child)
  }
}

function compareScenario(tmp, cbin, name, scenarioPath) {
  const cwork = Path.join(tmp, 'parity-' + name + '-cwork')
  const gwork = Path.join(tmp, 'parity-' + name + '-gwork')

  Fs.mkdirSync(cwork, { recursive: true })
  Fs.mkdirSync(gwork, { recursive: true })
  const cPrefix = Path.join(tmp, 'parity-' + name + '-c')
  const gPrefix = Path.join(tmp, 'parity-' + name + '-g')
  const run = (bin, work, prefix) => spawnSync(bin, [
    'run', scenarioPath, '--work', work,
    '--state', prefix + '.state', '--frame', prefix + '.frame', '--trace', prefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })
  const c = run(cbin, cwork, cPrefix)
  const g = run(binary, gwork, gPrefix)

  check(c.status === 0, name + ': C baseline failed: ' + (c.stderr || c.stdout || ''))
  check(g.status === c.status, name + ': exit status differs: C=' + c.status + ' Go=' + g.status)
  check(c.stdout === g.stdout && c.stderr === g.stderr,
    name + ': stdout/stderr differs from C baseline')
  for (const ext of [ 'state', 'frame', 'trace' ])
    check(Buffer.compare(Fs.readFileSync(cPrefix + '.' + ext),
                         Fs.readFileSync(gPrefix + '.' + ext)) === 0,
      name + ': .' + ext + ' differs from C baseline')
  compareDirs(name, cwork, gwork)
  const contract = spawnSync(Process.execPath, [
    contractScript, 'check', gPrefix + '.state', gPrefix + '.frame', gPrefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })

  check(contract.status === 0, name + ': contract check failed: ' +
    (contract.stderr || contract.stdout || '').trim())
}

function testCanonicalParity(tempDir) {
  const tmp = Path.join(tempDir, 'parity')

  Fs.mkdirSync(tmp, { recursive: true })
  const cbin = providedCbin || compileBaseline(tmp)
  const scenarios = [
    [ 'open-edit-save', Path.join(repoRoot, 'scenarios', 'open-edit-save.scn') ],
    [ 'search-forward', Path.join(repoRoot, 'host-wayland', 'search-forward.scn') ],
    [ 'events-all', Path.join(repoRoot, 'scenarios', 'examples', 'events-all.scn') ],
    [ 'edit-undo-mark', Path.join(repoRoot, 'scenarios', 'examples', 'edit-undo-mark.scn') ],
    [ 'multi-buffer', Path.join(repoRoot, 'scenarios', 'examples', 'multi-buffer.scn') ],
    [ 'prompt-cancel', Path.join(repoRoot, 'scenarios', 'examples', 'prompt-cancel.scn') ],
  ]

  for (const [ name, scenarioPath ] of scenarios)
    compareScenario(tmp, cbin, name, scenarioPath)
  console.log('editkeys-check: PASS canonical state/frame/trace/workspace parity on ' +
    scenarios.length + ' existing fixtures')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make -C logic-go build')
  const root = tempRoot('keys')

  try {
    await testDeleteKeys(root)
    await testCaseAndTransposeKeys(root)
    await testCountTopAndEquivalence(root)
    await testWindowedRevision(root)
    await testReadOnlyAndNonEditable(root)
    testAgentCLIEditKeys(root)
    testCanonicalParity(root)
    console.log('editkeys-check: PASS all Electron-Bred edit keys/commands checks')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('editkeys-check: FAIL ' + (err && err.stack ? err.stack : String(err)))
  Process.exit(1)
})
