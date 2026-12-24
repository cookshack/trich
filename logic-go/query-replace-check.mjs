#!/usr/bin/env node

// M7-T4 native query-replace acceptance check (stdio v1 service + canonical v0
// scenario parity). Covers the A-%/M-% two-step prompt flow, y/Space replace,
// n/Delete/Enter skip, a/! replace-all, c/C-g/Escape cancel, empty search and
// no-match closing, zero-length deletion, replacement containing the search
// string, UTF-8 offsets/bytes, save/modified/point, stale base_seq, read-only
// denial, token non-leakage, and byte parity of existing fixtures vs the C
// baseline. Node stdlib only.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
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
  constructor(args, opts = {}) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
    this.child = spawn(binary, args, {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
      env: opts.env || Process.env,
    })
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
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', opts.contextID || 'ctx-query-replace',
    '--role', role,
  ]

  if (opts.tokenEnv)
    args.push('--token-env', opts.tokenEnv)
  const sessionOpts = {}

  if (opts.env)
    sessionOpts.env = { ...Process.env, ...opts.env }
  const s = new StdioSession(args, sessionOpts)
  let counter = 0
  const request = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const helloFields = {
    protocol: 'trich-context', protocol_version: 1, role,
  }

  if (opts.token)
    helloFields.token = opts.token
  const hello = await request('hello', helloFields)

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  const apply = async (event, extra = {}) => {
    const r = await request('apply', { event, ...extra })

    check(r.ok === true, 'apply ' + JSON.stringify(event) + ' failed: ' +
      JSON.stringify(r).slice(0, 350))
    return r
  }
  const setPoint = async (offset) => await apply([ 'command', 'set-point', offset ])
  const state = async () => await request('state')
  return { s, request, apply, setPoint, state, hello }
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
  return Fs.mkdtempSync(Path.join(base, 'trich-query-replace-' + name + '-'))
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

function assertPrompt(view, active, kind, text, label) {
  check(view.prompt.active === active && view.prompt.kind === kind &&
    view.prompt.text === text,
    label + ': prompt mismatch: ' + JSON.stringify(view.prompt))
  check(view.prompt.active === active,
    label + ': top-level prompt active mismatch')
}

function assertCanonicalPrompt(stateResp, active, kind, text, label) {
  const want = '(prompt (id 1) (kind "' + (active ? kind : 'minibuffer') +
    '") (text "' + (active ? text : '') + '") (active ' + (active ? 1 : 0) + '))'

  check(stateResp.state.includes(want),
    label + ': canonical state prompt missing ' + want +
    ' state=' + stateResp.state.slice(0, 400))
}

async function viewPrompt(svc) {
  const r = await svc.request('view')

  check(r.ok === true, 'view failed: ' + JSON.stringify(r).slice(0, 200))
  return r.view
}

async function startQr(svc, find, replace, key = 'A-%') {
  let r = await svc.apply([ 'key', key ])

  assertPrompt(r.view, true, 'query-replace-from', '', 'qr start ' + key)
  r = await svc.apply([ 'type', find ])
  assertPrompt(r.view, true, 'query-replace-from', find, 'qr type from')
  r = await svc.apply([ 'key', 'Enter' ])
  assertPrompt(r.view, true, 'query-replace-to', '', 'qr enter from')
  if (replace !== null) {
    r = await svc.apply([ 'type', replace ])
    assertPrompt(r.view, true, 'query-replace-to', replace, 'qr type to')
    r = await svc.apply([ 'key', 'Enter' ])
  }
  return r
}

async function testTwoStepReplaceOneSave(tempDir) {
  const work = Path.join(tempDir, 'flow-work')

  Fs.mkdirSync(work, { recursive: true })
  const original = 'foo bar foo baz foo\n'

  Fs.writeFileSync(Path.join(work, 'flow.txt'), original, 'utf8')
  const svc = await openService(work)

  try {
    let r = await svc.request('open', { path: 'flow.txt' })

    check(r.ok === true, 'open flow.txt failed')
    r = await svc.apply([ 'key', 'A-%' ])
    assertPrompt(r.view, true, 'query-replace-from', '', 'A-% start')
    let st = await svc.state()

    assertCanonicalPrompt(st, true, 'query-replace-from', '', 'A-% canonical')
    const vp = await viewPrompt(svc)

    assertPrompt(vp, true, 'query-replace-from', '', 'view A-% start')

    r = await svc.apply([ 'type', 'foo' ])
    assertPrompt(r.view, true, 'query-replace-from', 'foo', 'type search')
    check(r.view.buffer.text === original && r.view.buffer.modified === false &&
      r.view.point.offset === 0, 'typing search mutated buffer/point')

    r = await svc.apply([ 'key', 'Enter' ])
    assertPrompt(r.view, true, 'query-replace-to', '', 'Enter to replacement')
    st = await svc.state()
    assertCanonicalPrompt(st, true, 'query-replace-to', '', 'canonical to phase')

    r = await svc.apply([ 'type', 'qux' ])
    assertPrompt(r.view, true, 'query-replace-to', 'qux', 'type replacement')
    check(r.view.buffer.text === original && r.view.buffer.modified === false,
      'typing replacement mutated buffer')

    r = await svc.apply([ 'key', 'Enter' ])
    assertPrompt(r.view, true, 'query-replace', 'foo', 'Enter confirm')
    check(r.view.point.offset === 3, 'initial match point mismatch: ' +
      JSON.stringify(r.view.point))
    check(r.view.buffer.text === original && r.view.buffer.modified === false,
      'starting matches mutated buffer')
    st = await svc.state()
    assertCanonicalPrompt(st, true, 'query-replace', 'foo', 'canonical confirm')
    const confirmView = await viewPrompt(svc)

    assertPrompt(confirmView, true, 'query-replace', 'foo', 'view confirm')
    check(confirmView.buffer.modified === false && confirmView.point.offset === 3,
      'view confirm state mismatch')

    r = await svc.apply([ 'key', 'y' ])
    const afterY = 'qux bar foo baz foo\n'

    check(r.view.buffer.text === afterY && r.view.buffer.modified === true,
      'y replace mismatch: ' + JSON.stringify(r.view.buffer))
    check(r.view.point.offset === 11, 'y next-match point mismatch: ' +
      JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 'foo', 'after y')

    r = await svc.apply([ 'key', 'n' ])
    check(r.view.buffer.text === afterY && r.view.point.offset === 19,
      'n skip point mismatch: ' + JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 'foo', 'after n')

    r = await svc.apply([ 'key', 'Enter' ])
    check(r.view.point.offset === 19, 'Enter skip/end point mismatch: ' +
      JSON.stringify(r.view.point))
    assertPrompt(r.view, false, 'minibuffer', '', 'Enter final skip closes')
    check(r.view.buffer.text === afterY && r.view.buffer.modified === true,
      'skip changed text or modified')

    r = await svc.apply([ 'key', 'C-x C-s' ])
    check(r.view.echo === 'Saved' && r.view.buffer.modified === false,
      'save echo/modified mismatch: ' + JSON.stringify(r.view.echo) +
      ' ' + JSON.stringify(r.view.buffer.modified))
    check(Fs.readFileSync(Path.join(work, 'flow.txt'), 'utf8') === afterY,
      'saved flow.txt bytes mismatch')
    st = await svc.state()
    contractCheck(tempDir, 'flow', st)
    console.log('query-replace-check: PASS two-step flow/Enter/y/n/save/modified/point')
  }
  finally {
    await closeService(svc)
  }
}

async function testKeyVariants(tempDir) {
  const work = Path.join(tempDir, 'keys-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'space.txt'), 's s\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'delete.txt'), 'x x x\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'cg.txt'), 'z z z\n', 'utf8')
  const svc = await openService(work)

  try {
    await svc.request('open', { path: 'space.txt' })
    let r = await startQr(svc, 's', 't')

    assertPrompt(r.view, true, 'query-replace', 's', 'space confirm')
    check(r.view.point.offset === 1, 'space initial point mismatch')
    r = await svc.apply([ 'key', 'Space' ])
    check(r.view.buffer.text === 't s\n' && r.view.point.offset === 3 &&
      r.view.buffer.modified === true,
      'Space replace mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 's', 'after Space')
    r = await svc.apply([ 'key', 'c' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'c cancel')
    check(r.view.buffer.text === 't s\n' && r.view.point.offset === 3,
      'c cancel changed buffer/point: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))

    await svc.request('open', { path: 'delete.txt' })
    r = await startQr(svc, 'x', 'y')
    check(r.view.point.offset === 1, 'delete initial point mismatch')
    r = await svc.apply([ 'key', 'Delete' ])
    check(r.view.buffer.text === 'x x x\n' && r.view.point.offset === 3,
      'Delete skip mismatch: ' + JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 'x', 'after Delete')
    r = await svc.apply([ 'key', 'y' ])
    check(r.view.buffer.text === 'x y x\n' && r.view.point.offset === 5,
      'Delete then y mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'Escape' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'Escape cancel')
    check(r.view.buffer.text === 'x y x\n' && r.view.point.offset === 5,
      'Escape cancel changed buffer/point')

    await svc.request('open', { path: 'cg.txt' })
    r = await startQr(svc, 'z', 'k')
    r = await svc.apply([ 'key', 'y' ])
    check(r.view.buffer.text === 'k z z\n' && r.view.point.offset === 3,
      'cg pre-edit mismatch')
    r = await svc.apply([ 'key', 'C-g' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'C-g cancel confirm')
    check(r.view.buffer.text === 'k z z\n' && r.view.point.offset === 3,
      'C-g cancel lost prior edit or moved point')

    // Cancel during the from/to prompt phases; M-% alias starts the flow.
    r = await svc.apply([ 'key', 'M-%' ])
    assertPrompt(r.view, true, 'query-replace-from', '', 'M-% start')
    r = await svc.apply([ 'key', 'C-g' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'C-g from cancel')
    r = await svc.apply([ 'key', 'M-%' ])
    await svc.apply([ 'type', 'z' ])
    r = await svc.apply([ 'key', 'Enter' ])
    assertPrompt(r.view, true, 'query-replace-to', '', 'M-% to phase')
    r = await svc.apply([ 'key', 'Escape' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'Escape to cancel')
    check(r.view.buffer.text === 'k z z\n', 'cancel phases edited buffer')

    // Semantic command starts the same flow.
    r = await svc.apply([ 'command', 'query-replace' ])
    assertPrompt(r.view, true, 'query-replace-from', '', 'command query-replace')
    r = await svc.apply([ 'key', 'C-g' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'command cancel')

    const st = await svc.state()

    contractCheck(tempDir, 'keys', st)
    console.log('query-replace-check: PASS Space/Delete/Enter/c/C-g/Escape/M-%/command')
  }
  finally {
    await closeService(svc)
  }
}

async function testAllAndEdgeText(tempDir) {
  const work = Path.join(tempDir, 'edge-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'all.txt'), 'a b a b a\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'delete.txt'), 'a-b-a\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'contains.txt'), 'a a\n', 'utf8')
  // The ASCII padding keeps the canonical state buffer line over 72 bytes and
  // over 72 UTF-16 code units, so both formatters expand it identically.
  Fs.writeFileSync(Path.join(work, 'utf8.txt'), 'α-β-α-padding-text\n', 'utf8')
  const svc = await openService(work)

  try {
    // '!' replaces all remaining matches and ends.
    await svc.request('open', { path: 'all.txt' })
    let r = await startQr(svc, 'a', 'X')

    assertPrompt(r.view, true, 'query-replace', 'a', 'all confirm')
    r = await svc.apply([ 'key', '!' ])
    check(r.view.buffer.text === 'X b X b X\n' && r.view.point.offset === 9 &&
      r.view.buffer.modified === true,
      '! replace-all mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, false, 'minibuffer', '', '! closes')

    // Zero-length replacement deletes matches without looping.
    await svc.request('open', { path: 'delete.txt' })
    r = await startQr(svc, 'a', '')
    r = await svc.apply([ 'key', 'y' ])
    check(r.view.buffer.text === '-b-a\n' && r.view.point.offset === 4,
      'delete first mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 'a', 'delete after y')
    r = await svc.apply([ 'key', 'a' ])
    check(r.view.buffer.text === '-b-\n' && r.view.point.offset === 3 &&
      r.view.buffer.modified === true,
      'delete remainder via a mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, false, 'minibuffer', '', 'delete a closes')
    r = await svc.apply([ 'key', 'C-x C-s' ])
    check(r.view.echo === 'Saved' && r.view.buffer.modified === false,
      'delete save mismatch')
    check(Fs.readFileSync(Path.join(work, 'delete.txt'), 'utf8') === '-b-\n',
      'saved delete.txt bytes mismatch')

    // Replacement containing the search string advances past it (no loop).
    await svc.request('open', { path: 'contains.txt' })
    r = await startQr(svc, 'a', 'aa')
    r = await svc.apply([ 'key', 'y' ])
    check(r.view.buffer.text === 'aa a\n' && r.view.point.offset === 4,
      'contains first y mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 'a', 'contains after y')
    r = await svc.apply([ 'key', 'y' ])
    check(r.view.buffer.text === 'aa aa\n' && r.view.point.offset === 5 &&
      r.view.buffer.modified === true,
      'contains second y mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, false, 'minibuffer', '', 'contains closes')

    // UTF-8 search/replace keeps byte offsets and exact saved bytes.
    await svc.request('open', { path: 'utf8.txt' })
    r = await startQr(svc, 'α', 'Ω')
    check(r.view.prompt.text === 'α' && r.view.point.offset === 2,
      'utf8 prompt/initial match mismatch: ' + JSON.stringify(r.view.prompt) +
      ' point=' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'y' ])
    check(r.view.buffer.text === 'Ω-β-α-padding-text\n' && r.view.point.offset === 8,
      'utf8 y mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    assertPrompt(r.view, true, 'query-replace', 'α', 'utf8 after y')
    r = await svc.apply([ 'key', 'a' ])
    const utf8Expected = 'Ω-β-Ω-padding-text\n'

    check(r.view.buffer.text === utf8Expected && r.view.point.offset === 8,
      'utf8 a mismatch: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-x C-s' ])
    check(r.view.echo === 'Saved' && r.view.buffer.modified === false,
      'utf8 save mismatch')
    check(Buffer.compare(Fs.readFileSync(Path.join(work, 'utf8.txt')),
      Buffer.from(utf8Expected, 'utf8')) === 0,
      'saved utf8.txt bytes mismatch')

    const st = await svc.state()

    contractCheck(tempDir, 'edge', st)
    console.log('query-replace-check: PASS replace-all/deletion/contains/UTF-8/save')
  }
  finally {
    await closeService(svc)
  }
}

async function testEmptyAndNoMatch(tempDir) {
  const work = Path.join(tempDir, 'nomatch-work')

  Fs.mkdirSync(work, { recursive: true })
  const text = 'abc\n'

  Fs.writeFileSync(Path.join(work, 'nomatch.txt'), text, 'utf8')
  const svc = await openService(work)

  try {
    await svc.request('open', { path: 'nomatch.txt' })
    let r = await svc.apply([ 'key', 'A-%' ])

    assertPrompt(r.view, true, 'query-replace-from', '', 'empty start')
    r = await svc.apply([ 'key', 'Enter' ])
    assertPrompt(r.view, true, 'query-replace-from', '', 'empty search stays active')
    check(r.view.echo === 'Empty' && r.view.buffer.text === text &&
      r.view.buffer.modified === false && r.view.point.offset === 0,
      'empty search rejection mismatch: echo=' + JSON.stringify(r.view.echo) +
      ' buf=' + JSON.stringify(r.view.buffer) + ' point=' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-g' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'empty cancel')

    await svc.setPoint(2)
    r = await svc.apply([ 'key', 'A-%' ])
    await svc.apply([ 'type', 'zzz' ])
    r = await svc.apply([ 'key', 'Enter' ])
    assertPrompt(r.view, true, 'query-replace-to', '', 'nomatch to phase')
    r = await svc.apply([ 'type', 'Q' ])
    r = await svc.apply([ 'key', 'Enter' ])
    assertPrompt(r.view, false, 'minibuffer', '', 'no match closes')
    check(r.view.buffer.text === text && r.view.buffer.modified === false &&
      r.view.point.offset === 2,
      'no match edited buffer/point: ' + JSON.stringify(r.view.buffer) +
      ' point=' + JSON.stringify(r.view.point))
    check(r.view.echo === 'Search failed', 'no match echo mismatch: ' +
      JSON.stringify(r.view.echo))
    const st = await svc.state()

    contractCheck(tempDir, 'nomatch', st)
    console.log('query-replace-check: PASS empty search rejection and no-match close')
  }
  finally {
    await closeService(svc)
  }
}

async function testStaleBaseSeq(tempDir) {
  const work = Path.join(tempDir, 'stale-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'stale.txt'), 'one\n', 'utf8')
  const svc = await openService(work)

  try {
    const open = await svc.request('open', { path: 'stale.txt' })

    check(open.ok === true && open.seq >= 1, 'open for stale setup failed')
    const current = open.seq
    const conflict = await svc.request('apply', {
      event: [ 'key', 'A-%' ],
      base_seq: current - 1,
    })

    check(conflict.ok === false && conflict.code === 'conflict',
      'stale base_seq should conflict: ' + JSON.stringify(conflict).slice(0, 300))
    let st = await svc.state()

    check(!st.view.prompt.active && st.view.prompt.kind === 'minibuffer' &&
      st.view.buffer.text === 'one\n' && st.view.buffer.modified === false &&
      st.view.point.offset === 0,
      'stale base_seq mutated prompt/state: ' + JSON.stringify(st.view.prompt) +
      ' ' + JSON.stringify(st.view.buffer))
    check(Fs.readFileSync(Path.join(work, 'stale.txt'), 'utf8') === 'one\n',
      'stale base_seq changed file')

    const good = await svc.request('apply', {
      event: [ 'key', 'A-%' ],
      base_seq: current,
    })

    check(good.ok === true, 'matching base_seq should apply: ' +
      JSON.stringify(good).slice(0, 250))
    assertPrompt(good.view, true, 'query-replace-from', '', 'matching base_seq start')
    await svc.apply([ 'key', 'C-g' ])
    st = await svc.state()
    contractCheck(tempDir, 'stale', st)
    console.log('query-replace-check: PASS stale base_seq no mutation + matching seq applies')
  }
  finally {
    await closeService(svc)
  }
}

async function testReadOnly(tempDir) {
  const work = Path.join(tempDir, 'ro-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'ro.txt'), 'keep\n', 'utf8')
  const svc = await openService(work, { role: 'read-only', contextID: 'ctx-qr-ro' })

  try {
    let r = await svc.request('open', { path: 'ro.txt' })

    check(r.ok === false && r.code === 'capability_denied',
      'read-only open should be denied: ' + JSON.stringify(r).slice(0, 250))
    r = await svc.request('apply', { event: [ 'key', 'A-%' ] })
    check(r.ok === false && r.code === 'capability_denied',
      'read-only apply A-% should be denied: ' + JSON.stringify(r).slice(0, 250))
    r = await svc.request('apply', { event: [ 'command', 'query-replace' ] })
    check(r.ok === false && r.code === 'capability_denied',
      'read-only query-replace command should be denied')
    r = await svc.request('save', {})
    check(r.ok === false && r.code === 'capability_denied',
      'read-only save should be denied')
    const st = await svc.state()

    check(st.ok === true && !st.view.prompt.active &&
      st.view.prompt.kind === 'minibuffer' && st.view.buffer === null,
      'read-only state exposed a prompt or buffer: ' + JSON.stringify(st.view))
    check(Fs.readFileSync(Path.join(work, 'ro.txt'), 'utf8') === 'keep\n',
      'read-only denial changed file bytes')
    console.log('query-replace-check: PASS read-only denial/no mutation')
  }
  finally {
    await closeService(svc)
  }
}

async function testNoSecrets(tempDir) {
  const work = Path.join(tempDir, 'token-work')
  const token = 'qr-fake-secret-token-9f3a7c'

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'secret.txt'), 'visible\n', 'utf8')
  const svc = await openService(work, {
    contextID: 'ctx-qr-token',
    tokenEnv: 'TRICH_QR_CHECK_TOKEN',
    env: { TRICH_QR_CHECK_TOKEN: token },
    token,
  })

  try {
    check(!JSON.stringify(svc.hello).includes(token), 'hello response leaked token')
    await svc.request('open', { path: 'secret.txt' })
    const st = await svc.state()
    const vw = await svc.request('view')
    const r = await svc.apply([ 'key', 'A-%' ])
    const blob = JSON.stringify({ st, vw, r })

    check(!blob.includes(token), 'state/view/response leaked capability token')
    check(!fsHasString(tempDir, token), 'temp files leaked capability token')
    await svc.apply([ 'key', 'C-g' ])
    console.log('query-replace-check: PASS no secrets in responses/state/frame/view/files')
  }
  finally {
    await closeService(svc)
  }
}

function fsHasString(dir, needle) {
  for (const entry of Fs.readdirSync(dir, { withFileTypes: true })) {
    const full = Path.join(dir, entry.name)

    if (entry.isDirectory()) {
      if (fsHasString(full, needle))
        return true
      continue
    }
    if (entry.isFile() && Fs.readFileSync(full).includes(needle))
      return true
  }
  return false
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
    else {
      const lb = Fs.readFileSync(lPath)
      const rb = Fs.readFileSync(rPath)

      check(Buffer.compare(lb, rb) === 0, label + ' workspace file differs: ' + child)
    }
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
  for (const ext of [ 'state', 'frame', 'trace' ]) {
    const cb = Fs.readFileSync(cPrefix + '.' + ext)
    const gb = Fs.readFileSync(gPrefix + '.' + ext)

    check(Buffer.compare(cb, gb) === 0, name + ': .' + ext + ' differs from C baseline')
  }
  compareDirs(name, cwork, gwork)
  const contract = spawnSync(Process.execPath, [
    contractScript, 'check',
    gPrefix + '.state', gPrefix + '.frame', gPrefix + '.trace',
  ], { cwd: repoRoot, encoding: 'utf8' })

  check(contract.status === 0, name + ': contract check failed: ' +
    (contract.stderr || contract.stdout || '').trim())
}

function testCanonicalParity(tempDir) {
  const tmp = Path.join(tempDir, 'parity')

  Fs.mkdirSync(tmp, { recursive: true })
  const cbin = compileBaseline(tmp)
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
  console.log('query-replace-check: PASS canonical state/frame/trace parity on ' +
    scenarios.length + ' existing fixtures')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const tempDir = tempRoot('main')

  try {
    await testTwoStepReplaceOneSave(tempDir)
    await testKeyVariants(tempDir)
    await testAllAndEdgeText(tempDir)
    await testEmptyAndNoMatch(tempDir)
    await testStaleBaseSeq(tempDir)
    await testReadOnly(tempDir)
    await testNoSecrets(tempDir)
    testCanonicalParity(tempDir)
    console.log('query-replace-check: PASS all M7-T4 native query-replace checks')
  }
  finally {
    Fs.rmSync(tempDir, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('query-replace-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
