#!/usr/bin/env node

// M6-T6 editor keymap acceptance check (stdio v1 service + canonical v0
// scenario parity). Covers incremental search repeat/backward/no-wrap/case-fold/cancel/
// accept/add-word, search exit on normal keys/prefixes keeping the match
// point (C-f/C-b/C-n/C-a/Left/Delete/C-x prefix, safe unbound no-op), prompt
// cursor editing (Left/Right/Home/End/Delete/C-u/C-w) for open-file prompts,
// A-f/A-b word motion boundaries/punctuation,
// edit/save effects, canonical state/frame contract validity, and byte parity
// of existing fixtures against the C baseline. Node stdlib only.

import { spawn, spawnSync } from './test-spawn.mjs'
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
  constructor(args) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.fatal = null
    this.exited = null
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

async function openService(work) {
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work,
    '--context-id', 'ctx-editor-keymap',
    '--role', 'edit',
  ]
  const s = new StdioSession(args)
  let counter = 0
  const request = async (op, fields = {}) => {
    const id = 'r' + (++counter)

    return await s.request({ v: 1, id, op, ...fields })
  }
  const hello = await request('hello', {
    protocol: 'trich-context', protocol_version: 1, role: 'edit',
  })

  check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
  const apply = async (event) => {
    const r = await request('apply', { event })

    check(r.ok === true, 'apply ' + JSON.stringify(event) + ' failed: ' +
      JSON.stringify(r).slice(0, 350))
    return r
  }
  const setPoint = async (offset) => await apply([ 'command', 'set-point', offset ])
  const state = async () => await request('state')
  return { s, request, apply, setPoint, state }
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
  return Fs.mkdtempSync(Path.join(base, 'trich-editor-keymap-' + name + '-'))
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

async function testSearch(tempDir) {
  const work = Path.join(tempDir, 'search-work')

  Fs.mkdirSync(work, { recursive: true })
  const text = 'cat dog cat bird cat\n'

  Fs.writeFileSync(Path.join(work, 'search.txt'), text, 'utf8')
  Fs.writeFileSync(Path.join(work, 'lines.txt'), 'one\ncat dog\nfour\n', 'utf8')
  const svc = await openService(work)

  try {
    let r = await svc.request('open', { path: 'search.txt' })

    check(r.ok === true, 'open search.txt failed')
    // Forward incremental search + repeat without wrapping (Bred parity).
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === '', 'C-s did not start search')
    r = await svc.apply([ 'type', 'cat' ])
    check(r.view.prompt.text === 'cat' && r.view.point.offset === 3,
      'initial forward search point mismatch: ' + JSON.stringify(r.view.point))
    check(r.view.search && r.view.search.query === 'cat' &&
      r.view.search.has_match === true && r.view.search.failed === false &&
      r.view.search.backward === false && r.view.search.match_start === 0 &&
      r.view.search.match_end === 3,
      'initial search view match payload mismatch: ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.prompt.text === 'cat' && r.view.point.offset === 11,
      'C-s repeat forward mismatch: ' + JSON.stringify(r.view.point))
    check(r.view.search && r.view.search.match_start === 8 &&
      r.view.search.match_end === 11,
      'repeat search view match payload mismatch: ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.point.offset === 20, 'second C-s repeat mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.point.offset === 20 && r.view.prompt.active === true &&
      r.view.prompt.kind === 'search' && r.view.prompt.text === 'cat' &&
      r.view.search && r.view.search.failed === true &&
      r.view.search.has_match === false,
      'forward search no-wrap/failure mismatch: ' + JSON.stringify(r.view.point) +
      ' ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.point.offset === 20 && r.view.search &&
      r.view.search.failed === true && r.view.search.has_match === false,
      'forward search post-failure repeat mismatch: ' + JSON.stringify(r.view.point) +
      ' ' + JSON.stringify(r.view.search))
    const activeState = await svc.state()

    check(activeState.state.includes('(prompt (id 1) (kind "search") (text "cat") (active 1))'),
      'canonical state search prompt mismatch')
    r = await svc.apply([ 'key', 'C-g' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.prompt.text === '' && r.view.point.offset === 0 &&
      r.view.search === undefined,
      'C-g search cancel/restore mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))

    // Accept keeps the match point.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.point.offset === 11, 'pre-accept repeat mismatch')
    r = await svc.apply([ 'key', 'Enter' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.point.offset === 11, 'search Enter accept mismatch: ' +
      JSON.stringify(r.view.point))

    // C-r goes backward from the current match without wrapping.
    await svc.setPoint(20)
    r = await svc.apply([ 'key', 'C-r' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === '', 'bare C-r did not start backward search')
    r = await svc.apply([ 'type', 'cat' ])
    check(r.view.prompt.text === 'cat' && r.view.point.offset === 17,
      'backward initial search point mismatch: ' + JSON.stringify(r.view.point))
    check(r.view.search && r.view.search.backward === true &&
      r.view.search.match_start === 17 && r.view.search.match_end === 20,
      'backward search view match payload mismatch: ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'C-r' ])
    check(r.view.point.offset === 8, 'C-r repeat backward mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-r' ])
    check(r.view.point.offset === 0, 'second C-r repeat backward mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-r' ])
    check(r.view.prompt.active === true && r.view.prompt.text === 'cat' &&
      r.view.point.offset === 0 && r.view.search &&
      r.view.search.failed === true && r.view.search.has_match === false,
      'backward search no-wrap/failure mismatch: ' + JSON.stringify(r.view.point) +
      ' ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'Escape' ])
    check(r.view.prompt.active === false && r.view.point.offset === 20,
      'Escape search cancel/restore mismatch: ' + JSON.stringify(r.view.point))

    // Case-insensitive literal search (Bred folds case) + repeat.
    await svc.setPoint(0)
    r = await svc.apply([ 'key', 'C-s' ])
    r = await svc.apply([ 'type', 'CAT' ])
    check(r.view.prompt.text === 'CAT' && r.view.point.offset === 3 &&
      r.view.search && r.view.search.match_start === 0 &&
      r.view.search.match_end === 3 && r.view.search.failed === false,
      'case-insensitive search mismatch: ' + JSON.stringify(r.view.point) +
      ' ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.point.offset === 11 && r.view.search &&
      r.view.search.match_start === 8 && r.view.search.match_end === 11,
      'case-insensitive repeat mismatch: ' + JSON.stringify(r.view.point) +
      ' ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'Escape' ])
    check(r.view.point.offset === 0, 'case-insensitive cancel mismatch')

    // Two C-s in a row recalls the last completed search query (Bred
    // lastNeedle) and skips a match starting at the origin.
    r = await svc.apply([ 'key', 'C-s' ])
    r = await svc.apply([ 'key', 'C-s' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === 'cat' && r.view.point.offset === 11 &&
      r.view.search && r.view.search.match_start === 8 &&
      r.view.search.match_end === 11 && r.view.search.has_match === true,
      'double C-s previous-query recall mismatch: ' +
      JSON.stringify(r.view.prompt) + ' ' + JSON.stringify(r.view.point) +
      ' ' + JSON.stringify(r.view.search))
    r = await svc.apply([ 'key', 'Escape' ])
    check(r.view.point.offset === 0, 'double C-s cancel mismatch')

    // C-w adds the next word to the search query (case-insensitive).
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'CAT' ])
    r = await svc.apply([ 'key', 'C-w' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === 'cat dog' && r.view.point.offset === 7,
      'search C-w add word mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))
    // C-f ends search keeping the match point then runs forward once.
    r = await svc.apply([ 'key', 'C-f' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.prompt.text === '' && r.view.point.offset === 8 &&
      r.view.buffer.text === text,
      'C-f search exit/forward mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))

    // C-b ends search and runs backward from the current match point.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    r = await svc.apply([ 'key', 'C-b' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.point.offset === 2,
      'C-b search exit/backward mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))

    // C-n/C-a run normal editor movement after ending search.
    await svc.request('open', { path: 'lines.txt' })
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    r = await svc.apply([ 'key', 'C-n' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.point.offset === 15,
      'C-n search exit/next line mismatch: ' + JSON.stringify(r.view.point))
    await svc.request('open', { path: 'search.txt' })
    await svc.setPoint(8)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    r = await svc.apply([ 'key', 'C-a' ])
    check(r.view.prompt.active === false && r.view.point.offset === 0,
      'C-a search exit/line start mismatch: ' + JSON.stringify(r.view.point))

    // C-x C-f exits search keeping the match point and opens the normal
    // minibuffer prompt; C-g cancels that prompt without moving point.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    r = await svc.apply([ 'key', 'C-x C-f' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'minibuffer' &&
      r.view.prompt.text === '' && r.view.point.offset === 3,
      'C-x C-f search exit/open prompt mismatch: ' +
      JSON.stringify(r.view.prompt) + ' ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-g' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.point.offset === 3,
      'C-x C-f prompt cancel mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))

    // C-x C-s exits search and saves normally with point kept.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    r = await svc.apply([ 'key', 'C-x C-s' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.point.offset === 3 && r.view.echo === 'Saved' &&
      r.view.buffer.modified === false &&
      Fs.readFileSync(Path.join(work, 'search.txt'), 'utf8') === text,
      'C-x C-s search exit/save mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point) + ' echo=' + JSON.stringify(r.view.echo))

    // Keys with no normal binding (A-q) and C-u are consumed as safe no-ops:
    // the search query is not edited and search stays active.
    await svc.setPoint(0)
    r = await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'cat' ])
    const unboundEcho = r.view.echo
    for (const key of [ 'A-q', 'C-u' ]) {
      r = await svc.apply([ 'key', key ])
      check(r.ok === true && r.view.prompt.active === true &&
        r.view.prompt.kind === 'search' && r.view.prompt.text === 'cat' &&
        r.view.point.offset === 3 && r.view.echo === unboundEcho,
        key + ' search unbound no-op mismatch: ' + JSON.stringify(r.view.prompt) +
        ' ' + JSON.stringify(r.view.point) + ' echo=' + JSON.stringify(r.view.echo))
    }
    r = await svc.apply([ 'key', 'C-g' ])
    check(r.view.prompt.active === false && r.view.point.offset === 0,
      'unbound-key search cancel mismatch: ' + JSON.stringify(r.view.point))

    const finalState = await svc.state()

    contractCheck(tempDir, 'search', finalState)
    console.log('editor-keymap-check: PASS search repeat/backward/no-wrap/case-fold/recall/cancel/accept/add-word/exit')
  }
  finally {
    await closeService(svc)
  }
}

async function testPromptCursor(tempDir) {
  const work = Path.join(tempDir, 'prompt-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'start.txt'), 'start\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'open.txt'), 'opened\n', 'utf8')
  Fs.writeFileSync(Path.join(work, 'cursor.txt'), 'abcabc\n', 'utf8')
  const svc = await openService(work)

  try {
    await svc.request('open', { path: 'start.txt' })
    const base = await svc.state()
    const baseFrame = base.frame
    const basePoint = base.view.point.offset

    const promptText = async () => {
      const st = await svc.state()

      check(st.frame === baseFrame, 'prompt edit changed canonical frame')
      check(st.view.point.offset === basePoint, 'prompt edit changed buffer point')
      check(st.state.includes('(prompt (id 1) (kind "minibuffer") (text "' +
        st.view.prompt.text + '") (active 1))'),
        'canonical state prompt text mismatch: ' + st.view.prompt.text)
      return st.view.prompt.text
    }

    let r = await svc.apply([ 'key', 'C-x C-f' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'minibuffer' &&
      r.view.prompt.text === '', 'C-x C-f prompt open mismatch')
    let t = ''

    r = await svc.apply([ 'type', 'abd' ])
    t = await promptText()
    check(t === 'abd', 'prompt type mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'Left' ])
    r = await svc.apply([ 'type', 'c' ])
    t = await promptText()
    check(t === 'abcd', 'prompt Left+insert mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'Home' ])
    r = await svc.apply([ 'type', '>' ])
    t = await promptText()
    check(t === '>abcd', 'prompt Home+insert mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'End' ])
    r = await svc.apply([ 'type', '!' ])
    t = await promptText()
    check(t === '>abcd!', 'prompt End+insert mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'Left' ])
    r = await svc.apply([ 'key', 'Left' ])
    r = await svc.apply([ 'key', 'Delete' ])
    t = await promptText()
    check(t === '>abc!', 'prompt Delete forward mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'Backspace' ])
    t = await promptText()
    check(t === '>ab!', 'prompt Backspace at cursor mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'C-w' ])
    t = await promptText()
    check(t === '>!', 'prompt C-w kill previous word mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'C-a' ])
    r = await svc.apply([ 'key', 'C-k' ])
    t = await promptText()
    check(t === '', 'prompt C-a C-k clear mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'type', 'open.txt' ])
    t = await promptText()
    check(t === 'open.txt', 'prompt retype after clear mismatch: ' + JSON.stringify(t))
    r = await svc.apply([ 'key', 'Enter' ])
    check(r.view.prompt.active === false && r.view.buffer.name === 'open.txt' &&
      r.view.buffer.text === 'opened\n' && r.view.buffer.modified === false,
      'prompt Enter accept/did not open path: ' + JSON.stringify(r.view.buffer))

    // Search prompt normal keys now exit search (Trich parity) instead of
    // cursor-editing the search bar; Backspace/C-w stay search-local.
    await svc.request('open', { path: 'cursor.txt' })
    await svc.setPoint(0)
    r = await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'abc' ])
    check(r.ok === true, 'search prompt open failed')
    r = await svc.apply([ 'key', 'Left' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.prompt.text === '' && r.view.point.offset === 2,
      'search Left exit/backward mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))
    // Search-local Backspace removes the last needle rune and keeps search open.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'abc' ])
    r = await svc.apply([ 'key', 'Backspace' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === 'ab' && r.view.point.offset === 2,
      'search Backspace local mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'type', 'c' ])
    check(r.view.prompt.text === 'abc' && r.view.point.offset === 3,
      'search retype after Backspace mismatch: ' + JSON.stringify(r.view.prompt))
    // C-f ends search and moves forward from the match point.
    r = await svc.apply([ 'key', 'C-f' ])
    check(r.view.prompt.active === false && r.view.prompt.kind === 'minibuffer' &&
      r.view.prompt.text === '' && r.view.point.offset === 4,
      'search C-f exit/forward mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))
    // C-w adds the rest of the adjacent word to the query, then C-g restores origin.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'abc' ])
    r = await svc.apply([ 'key', 'C-w' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === 'abcabc' && r.view.point.offset === 6,
      'search C-w add word mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'C-g' ])
    check(r.view.prompt.active === false && r.view.point.offset === 0,
      'search C-w cancel mismatch: ' + JSON.stringify(r.view.point))
    // Unbound C-u is a consumed no-op, leaving the search query untouched.
    await svc.setPoint(0)
    await svc.apply([ 'key', 'C-s' ])
    await svc.apply([ 'type', 'abc' ])
    r = await svc.apply([ 'key', 'C-u' ])
    check(r.view.prompt.active === true && r.view.prompt.kind === 'search' &&
      r.view.prompt.text === 'abc' && r.view.point.offset === 3 &&
      r.view.echo === '',
      'search C-u no-op mismatch: ' + JSON.stringify(r.view.prompt) +
      ' ' + JSON.stringify(r.view.point) + ' echo=' + JSON.stringify(r.view.echo))
    r = await svc.apply([ 'key', 'Enter' ])
    check(r.view.prompt.active === false && r.view.point.offset === 3,
      'search prompt accept mismatch: ' + JSON.stringify(r.view.point))

    const finalState = await svc.state()

    contractCheck(tempDir, 'prompt', finalState)
    console.log('editor-keymap-check: PASS prompt cursor/editing/C-u/C-w (open) + search exit/local keys')
  }
  finally {
    await closeService(svc)
  }
}

async function testWordMotionAndSave(tempDir) {
  const work = Path.join(tempDir, 'word-work')

  Fs.mkdirSync(work, { recursive: true })
  const text = 'foo_bar$1  qux!! baz_2\n'

  Fs.writeFileSync(Path.join(work, 'word.txt'), text, 'utf8')
  Fs.writeFileSync(Path.join(work, 'uni.txt'), 'αβ_γ δ\n', 'utf8')
  const svc = await openService(work)

  try {
    let r = await svc.request('open', { path: 'word.txt' })

    check(r.ok === true, 'open word.txt failed')
    const endFirst = 9
    const endQux = text.indexOf('qux') + 3
    const endBaz = text.indexOf('baz_2') + 5
    const startQux = text.indexOf('qux')
    const startBaz = text.indexOf('baz_2')

    r = await svc.apply([ 'key', 'A-f' ])
    check(r.view.point.offset === endFirst, 'A-f first word end mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-f' ])
    check(r.view.point.offset === endQux, 'A-f punctuation/boundary mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-f' ])
    check(r.view.point.offset === endBaz, 'A-f second punctuation mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-f' ])
    check(r.view.point.offset === endBaz, 'A-f at end of buffer moved: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === startBaz, 'A-b word start mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === startQux, 'A-b punctuation skip mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === 0, 'A-b previous word mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === 0, 'A-b at start of buffer moved: ' + JSON.stringify(r.view.point))

    // A- aliases, mid-word, and punctuation-only positions.
    await svc.setPoint(5)
    r = await svc.apply([ 'key', 'A-f' ])
    check(r.view.point.offset === endFirst, 'A-f mid-word mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === 0, 'A-b mid-word mismatch: ' + JSON.stringify(r.view.point))
    await svc.setPoint(15)
    r = await svc.apply([ 'key', 'A-f' ])
    check(r.view.point.offset === endBaz, 'A-f from punctuation mismatch: ' + JSON.stringify(r.view.point))
    await svc.setPoint(15)
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === startQux, 'A-b from punctuation mismatch: ' + JSON.stringify(r.view.point))

    // Edit at word end and save, verifying file/echo/modified and contract.
    await svc.request('open', { path: 'word.txt' })
    await svc.setPoint(0)
    await svc.apply([ 'key', 'A-f' ])
    r = await svc.apply([ 'type', '!' ])
    const edited = 'foo_bar$1!  qux!! baz_2\n'

    check(r.view.buffer.text === edited && r.view.buffer.modified === true,
      'word edit buffer mismatch: ' + JSON.stringify(r.view.buffer))
    r = await svc.apply([ 'key', 'C-x C-s' ])
    check(r.view.echo === 'Saved' && r.view.buffer.modified === false,
      'save echo/modified mismatch: ' + JSON.stringify(r.view.echo) +
      ' ' + JSON.stringify(r.view.buffer.modified))
    check(Fs.readFileSync(Path.join(work, 'word.txt'), 'utf8') === edited,
      'saved word.txt content mismatch')
    const finalState = await svc.state()

    contractCheck(tempDir, 'word', finalState)

    // Unicode word tokens (UTF-8 byte positions).
    await svc.request('open', { path: 'uni.txt' })
    r = await svc.state()
    check(r.view.point.offset === 0, 'uni open point mismatch')
    r = await svc.apply([ 'key', 'A-f' ])
    const uniEnd = Buffer.byteLength('αβ_γ', 'utf8')

    check(r.view.point.offset === uniEnd, 'Unicode A-f mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-f' ])
    const uniEnd2 = Buffer.byteLength('αβ_γ δ', 'utf8')

    check(r.view.point.offset === uniEnd2, 'Unicode second A-f mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === Buffer.byteLength('αβ_γ ', 'utf8'),
      'Unicode A-b mismatch: ' + JSON.stringify(r.view.point))
    r = await svc.apply([ 'key', 'A-b' ])
    check(r.view.point.offset === 0, 'Unicode A-b to start mismatch: ' + JSON.stringify(r.view.point))

    console.log('editor-keymap-check: PASS A-f/A-b boundaries/punctuation/unicode + edit/save')
  }
  finally {
    await closeService(svc)
  }
}

function compileBaseline(tmp) {
  const provided = Process.env.TRICH_C_BIN
  if (provided && Fs.existsSync(provided))
    return provided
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
  console.log('editor-keymap-check: PASS canonical state/frame/trace/workspace parity on ' +
    scenarios.length + ' existing fixtures')
}

async function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const tempDir = tempRoot('main')

  try {
    await testSearch(tempDir)
    await testPromptCursor(tempDir)
    await testWordMotionAndSave(tempDir)
    testCanonicalParity(tempDir)
    console.log('editor-keymap-check: PASS all M6-T6 editor keymap checks')
  }
  finally {
    Fs.rmSync(tempDir, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('editor-keymap-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
