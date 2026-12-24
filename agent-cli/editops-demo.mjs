#!/usr/bin/env node

// Repeatable proof for semantic indentation/comment/whitespace editops in
// agent-cli: indent/unindent/rigid/untabify/comment/trailing/filter/trim,
// mark-region semantics, byte-exact save and single-step undo/redo, strict CLI
// argument validation, regex-error redaction, base_seq/audit handling,
// read-only denial, and the same commands over a real --runtime socket.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const wrapper = Path.resolve(scriptDir, '..', 'logic-go', 'trich-service')
const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (cond == false)
    fail(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function writeFile(work, name, text) {
  const full = Path.join(work, name)

  Fs.mkdirSync(Path.dirname(full), { recursive: true })
  Fs.writeFileSync(full, text, 'utf8')
}

function readFile(work, name) {
  return Fs.readFileSync(Path.join(work, name), 'utf8')
}

function binArgs(work, session, contextId, extra = []) {
  const args = [
    '--work', work,
    '--session', session,
    '--context-id', contextId,
    '--dir-watch-interval', '0',
    ...extra,
  ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  return args
}

function runCliSync(args, scriptText, env = Process.env) {
  const r = spawnSync(Process.execPath, [ cliPath, ...args ], {
    input: scriptText,
    encoding: 'utf8',
    env,
    timeout: 30000,
  })

  if (r.error)
    fail('agent-cli spawn failed: ' + r.error.message)
  const lines = r.stdout.trim() == '' ? []
    : r.stdout.trim().split('\n').map(l => JSON.parse(l))

  return { status: r.status, stdout: r.stdout, stderr: r.stderr, lines }
}

class InteractiveCli {
  constructor(args) {
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.child = spawn(Process.execPath, [ cliPath, ...args ], {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      this.child.on('close', (code, signal) => {
        this.exitInfo = { code, signal, stderr: this.stderr }
        for (const w of this.waiters.splice(0)) {
          clearTimeout(w.timer)
          w.reject(new Error('CLI exited before output: code=' + code +
                             ' signal=' + signal + ' stderr=' + this.stderr.trim()))
        }
        resolve(this.exitInfo)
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
        if (raw == '')
          continue
        const value = JSON.parse(raw)

        this.lines.push(value)
        const w = this.waiters.shift()

        if (w) {
          clearTimeout(w.timer)
          w.resolve(value)
        }
      }
    })
    this.child.stderr.setEncoding('utf8')
    this.child.stderr.on('data', chunk => {
      if (this.stderr.length < 65536)
        this.stderr += chunk
    })
  }

  send(cmd, label) {
    if (this.exitInfo)
      return Promise.reject(new Error('CLI already exited'))
    this.child.stdin.write(JSON.stringify(cmd) + '\n')
    return new Promise((resolve, reject) => {
      const w = {
        resolve,
        reject,
        timer: setTimeout(() => reject(new Error('timeout waiting for ' +
                                                 (label || JSON.stringify(cmd)))),
                          15000),
      }

      this.waiters.push(w)
    })
  }

  async endInput() {
    this.child.stdin.end()
    return this.exitPromise
  }
}

async function scenarioEditOpsStdio(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'editops-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'mixed.js', 'one\r\n\ttwo  \r\nthree\n')
  writeFile(work, 'region.txt', 'a\nb\n\nc\n')
  writeFile(work, 'ops.txt', '\tfoo\n  \tbar\r\n')
  writeFile(work, 'buffer.sh', 'x\ny\n')
  writeFile(work, 'rigid.txt', 'a\n\nb\n')
  writeFile(work, 'trim.txt', 'a  b   c\n')
  writeFile(work, 'filter.txt', 'a x\r\nb\r\nc x\r\n')
  writeFile(work, 'regex.txt', 'one\ntwo\nthree\n')
  writeFile(work, 'trail.txt', 'a  \r\nb\t \r\nc  \n')
  writeFile(work, 'trail2.txt', ' x \r\n')

  const cli = new InteractiveCli(binArgs(work, 'ses_editops',
                                         'ctx-editops'))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok == true && r.context.id == 'ctx-editops', 'hello mismatch')
  check(r.capabilities.includes('region-edit') &&
        r.capabilities.includes('kill-ring'), 'hello capabilities mismatch')

  // Indent/comment/flush on CRLF + mixed tabs; save and undo/redo byte-exact.
  r = await step({ op: 'open', path: 'mixed.js' }, 'open mixed.js')
  check(r.ok == true && r.view.buffer.text == 'one\r\n\ttwo  \r\nthree\n' &&
        r.audit && r.audit.source == 'agent' &&
        r.audit.actor == 'agent:ses_editops', 'open mixed.js mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 5 ] },
                 'mixed point line1')
  check(r.ok == true && r.view.point.offset == 5, 'mixed set-point mismatch')
  r = await step({ op: 'indent-line', id: 'indent-crlf' }, 'indent-line')
  check(r.ok == true && r.type == 'response' &&
        r.view.buffer.text == 'one\r\n  \ttwo  \r\nthree\n' &&
        r.view.buffer.modified == true &&
        r.audit && r.audit.source == 'agent' &&
        r.audit.actor == 'agent:ses_editops',
        'indent-line mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'comment-region', id: 'comment-line' },
                 'comment-region default')
  check(r.ok == true &&
        r.view.buffer.text == 'one\r\n  \t// two  \r\nthree\n',
        'comment-region mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'flush-trailing-whitespace', buffer: true,
                   id: 'flush-buffer' }, 'flush-trailing buffer')
  const expectedMixed = 'one\r\n  \t// two\r\nthree\n'

  check(r.ok == true && r.view.buffer.text == expectedMixed,
        'flush-trailing buffer mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'save' }, 'save mixed')
  check(r.ok == true && readFile(work, 'mixed.js') == expectedMixed,
        'save mixed bytes mismatch')
  for (let i = 0; i < 3; i++) {
    r = await step({ op: 'edit', event: [ 'command', 'undo' ] },
                   'undo mixed ' + i)
    check(r.ok == true, 'undo mixed failed ' + i)
  }
  check(r.view.buffer.text == 'one\r\n\ttwo  \r\nthree\n',
        'undo x3 mixed mismatch: ' + JSON.stringify(r.view.buffer))
  for (let i = 0; i < 3; i++) {
    r = await step({ op: 'edit', event: [ 'command', 'redo' ] },
                   'redo mixed ' + i)
    check(r.ok == true, 'redo mixed failed ' + i)
  }
  check(r.view.buffer.text == expectedMixed,
        'redo x3 mixed mismatch: ' + JSON.stringify(r.view.buffer))
  r = await step({ op: 'save' }, 'save mixed redo')
  check(r.ok == true && readFile(work, 'mixed.js') == expectedMixed,
        'redo save mixed bytes mismatch')

  // Mark region indent/unindent and comment aliases preserve the mark.
  r = await step({ op: 'open', path: 'region.txt' }, 'open region')
  check(r.ok == true && r.view.buffer.text == 'a\nb\n\nc\n',
        'open region mismatch')
  r = await step({ op: 'mark' }, 'region mark')
  check(r.ok == true && r.view.buffer.mark == 0, 'region mark mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 4 ] },
                 'region point')
  check(r.ok == true && r.view.point.offset == 4, 'region point mismatch')
  r = await step({ op: 'indent-region', width: 2 }, 'indent-region')
  check(r.ok == true && r.view.buffer.text == '  a\n  b\n\nc\n' &&
        r.view.buffer.mark != null,
        'indent-region mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'unindent-region' }, 'unindent-region')
  check(r.ok == true && r.view.buffer.text == 'a\nb\n\nc\n' &&
        r.view.buffer.mark != null,
        'unindent-region mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'comment-region', action: 'comment' },
                 'comment region')
  check(r.ok == true && r.view.buffer.text == '# a\n# b\n\nc\n',
        'comment region mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'uncomment-region' }, 'uncomment region')
  check(r.ok == true && r.view.buffer.text == 'a\nb\n\nc\n',
        'uncomment region mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'toggle-comment-region' }, 'toggle comment region')
  check(r.ok == true && r.view.buffer.text == '# a\n# b\n\nc\n',
        'toggle comment region mismatch')
  r = await step({ op: 'toggle-comment' }, 'toggle-comment alias')
  check(r.ok == true && r.view.buffer.text == 'a\nb\n\nc\n',
        'toggle-comment alias mismatch')
  r = await step({ op: 'comment-region', action: 'toggle' },
                 'comment-region toggle')
  check(r.ok == true && r.view.buffer.text == '# a\n# b\n\nc\n',
        'comment-region toggle mismatch')
  r = await step({ op: 'comment-region', action: 'uncomment' },
                 'comment-region uncomment')
  check(r.ok == true && r.view.buffer.text == 'a\nb\n\nc\n',
        'comment-region uncomment mismatch')
  r = await step({ op: 'uncomment' }, 'uncomment alias no-op')
  check(r.ok == true && r.view.buffer.text == 'a\nb\n\nc\n',
        'uncomment alias no-op mismatch')

  // untabify, buffer scope, rigid indentation and trim.
  r = await step({ op: 'open', path: 'ops.txt' }, 'open ops')
  check(r.ok == true && r.view.buffer.text == '\tfoo\n  \tbar\r\n',
        'open ops mismatch')
  r = await step({ op: 'untabify', width: 4 }, 'untabify 4')
  check(r.ok == true && r.view.buffer.text == '    foo\n    bar\r\n',
        'untabify 4 mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'edit', event: [ 'command', 'undo' ] }, 'undo untabify')
  check(r.ok == true && r.view.buffer.text == '\tfoo\n  \tbar\r\n',
        'undo untabify mismatch')

  r = await step({ op: 'open', path: 'buffer.sh' }, 'open buffer.sh')
  check(r.ok == true && r.view.buffer.text == 'x\ny\n',
        'open buffer.sh mismatch')
  r = await step({ op: 'indent-buffer', width: 2 }, 'indent-buffer')
  check(r.ok == true && r.view.buffer.text == '  x\n  y\n',
        'indent-buffer mismatch')
  r = await step({ op: 'unindent-buffer', width: 1 }, 'unindent-buffer')
  check(r.ok == true && r.view.buffer.text == ' x\n y\n',
        'unindent-buffer width 1 mismatch')
  r = await step({ op: 'indent-buffer', width: 'tabs' },
                 'indent-buffer tabs')
  check(r.ok == true && r.view.buffer.text == '\t x\n\t y\n',
        'indent-buffer tabs mismatch')
  r = await step({ op: 'unindent-buffer' }, 'unindent-buffer default')
  check(r.ok == true && r.view.buffer.text == ' x\n y\n',
        'unindent-buffer default mismatch')

  r = await step({ op: 'open', path: 'rigid.txt' }, 'open rigid')
  check(r.ok == true && r.view.buffer.text == 'a\n\nb\n',
        'open rigid mismatch')
  r = await step({ op: 'mark' }, 'rigid mark')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 4 ] },
                 'rigid point')
  check(r.ok == true && r.view.buffer.mark == 0 &&
        r.view.point.offset == 4, 'rigid mark/point mismatch')
  r = await step({ op: 'indent-rigidly', count: 3 }, 'indent-rigidly count')
  check(r.ok == true && r.view.buffer.text == '   a\n\n   b\n',
        'indent-rigidly mismatch: ' + JSON.stringify(r).slice(0, 300))

  r = await step({ op: 'open', path: 'trim.txt' }, 'open trim')
  check(r.ok == true && r.view.buffer.text == 'a  b   c\n',
        'open trim mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 2 ] },
                 'trim point')
  r = await step({ op: 'trim' }, 'trim')
  check(r.ok == true && r.view.buffer.text == 'ab   c\n' &&
        r.view.point.offset == 1,
        'trim mismatch: ' + JSON.stringify(r).slice(0, 300))

  // Literal/regex line filtering and aliases.
  r = await step({ op: 'open', path: 'filter.txt' }, 'open filter')
  check(r.ok == true && r.view.buffer.text == 'a x\r\nb\r\nc x\r\n',
        'open filter mismatch')
  r = await step({ op: 'keep-lines', pattern: ' x' }, 'keep-lines literal')
  check(r.ok == true && r.view.buffer.text == 'a x\r\nc x\r\n',
        'keep-lines literal mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'flush-lines', needle: 'a' }, 'flush-lines needle')
  check(r.ok == true && r.view.buffer.text == 'c x\r\n',
        'flush-lines needle mismatch')

  r = await step({ op: 'open', path: 'regex.txt' }, 'open regex')
  r = await step({ op: 'flush-lines', pattern: '^t', regex: true },
                 'flush-lines regex')
  check(r.ok == true && r.view.buffer.text == 'one\n',
        'flush-lines regex mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'undo' ] }, 'undo regex')
  check(r.ok == true && r.view.buffer.text == 'one\ntwo\nthree\n',
        'undo regex mismatch')
  r = await step({ op: 'keep-lines-regex', pattern: '^t' },
                 'keep-lines-regex alias')
  check(r.ok == true && r.view.buffer.text == 'two\nthree\n',
        'keep-lines-regex mismatch: ' + JSON.stringify(r).slice(0, 300))

  // Alias spellings for trailing whitespace.
  r = await step({ op: 'open', path: 'trail.txt' }, 'open trail alias')
  check(r.ok == true && r.view.buffer.text == 'a  \r\nb\t \r\nc  \n',
        'open trail alias mismatch')
  r = await step({ op: 'flush-trailing' }, 'flush-trailing alias')
  check(r.ok == true && r.view.buffer.text == 'a\r\nb\r\nc\n',
        'flush-trailing alias mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'open', path: 'trail2.txt' }, 'open trail all alias')
  check(r.ok == true && r.view.buffer.text == ' x \r\n',
        'open trail all mismatch')
  r = await step({ op: 'delete-trailing-whitespace', all: true },
                 'delete-trailing alias')
  check(r.ok == true && r.view.buffer.text == ' x\r\n',
        'delete-trailing alias mismatch: ' + JSON.stringify(r).slice(0, 300))

  const exit = await cli.endInput()

  check(exit.code == 0, 'editops exit want 0 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr == '', 'unexpected editops CLI stderr: ' + exit.stderr)
  check(cli.lines.length == steps.length, 'editops output line count mismatch')
  check(readFile(work, 'region.txt') == 'a\nb\n\nc\n',
        'unsaved region.txt changed on disk')
  console.log('editops-demo: PASS indent/comment/whitespace/filter commands, ' +
              'region mark, byte-exact save/undo/redo')
  return nowMs() - started
}

function scenarioValidation(tempRoot) {
  const work = Path.join(tempRoot, 'validation-work')
  const secretPattern = 'SECRET-REGEX-PATTERN'
  const longPattern = 'SECRET-LONG-PATTERN-' + 'x'.repeat(1025)

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'leak.txt', 'alpha\nbeta\n')

  const scriptLines = [
    { id: 'h', op: 'hello' },
    { id: 'v', op: 'view' },
    { id: 'o', op: 'open', path: 'leak.txt' },
    { id: 'okindent', op: 'indent-line' },
  ]
  const invalid = [
    [ 'indent-line unknown field', { op: 'indent-line', extra: 1 } ],
    [ 'indent-line width 0', { op: 'indent-line', width: 0 } ],
    [ 'indent-line width 17', { op: 'indent-line', width: 17 } ],
    [ 'indent-line width float', { op: 'indent-line', width: 1.5 } ],
    [ 'indent-line width bool', { op: 'indent-line', width: true } ],
    [ 'indent-line width secret', { op: 'indent-line', width: 'SECRET-WIDTH' } ],
    [ 'unindent-line width tabs', { op: 'unindent-line', width: 'tabs' } ],
    [ 'indent-buffer bad width', { op: 'indent-buffer', width: 'SECRET-WIDTH' } ],
    [ 'indent-rigidly both fields',
      { op: 'indent-rigidly', width: 2, count: 2 } ],
    [ 'indent-rigidly bad count', { op: 'indent-rigidly', count: 0 } ],
    [ 'indent-rigidly tabs', { op: 'indent-rigidly', width: 'tabs' } ],
    [ 'untabify width 99', { op: 'untabify', width: 99 } ],
    [ 'untabify width tabs', { op: 'untabify', width: 'tab' } ],
    [ 'comment-region action secret',
      { op: 'comment-region', action: 'SECRET-ACTION' } ],
    [ 'comment-region action type', { op: 'comment-region', action: 5 } ],
    [ 'comment-region unknown field',
      { op: 'comment-region', action: 'comment', extra: 'SECRET-EXTRA' } ],
    [ 'uncomment-region unknown field', { op: 'uncomment-region', extra: 1 } ],
    [ 'toggle-comment-region unknown field',
      { op: 'toggle-comment-region', action: 'comment' } ],
    [ 'flush-trailing buffer secret',
      { op: 'flush-trailing-whitespace', buffer: 'SECRET-BOOL' } ],
    [ 'flush-trailing all type',
      { op: 'flush-trailing-whitespace', all: 1 } ],
    [ 'flush-trailing conflict',
      { op: 'flush-trailing-whitespace', buffer: true, all: false } ],
    [ 'flush-trailing unknown field',
      { op: 'flush-trailing-whitespace', scope: 'buffer' } ],
    [ 'flush-lines missing pattern', { op: 'flush-lines' } ],
    [ 'flush-lines empty pattern', { op: 'flush-lines', pattern: '' } ],
    [ 'flush-lines pattern number', { op: 'flush-lines', pattern: 5 } ],
    [ 'flush-lines both aliases',
      { op: 'flush-lines', pattern: 'a', needle: 'b' } ],
    [ 'flush-lines pattern NUL', { op: 'flush-lines', pattern: 'a\u0000b' } ],
    [ 'flush-lines long pattern',
      { op: 'flush-lines', pattern: longPattern } ],
    [ 'flush-lines regex type',
      { op: 'flush-lines', pattern: 'x', regex: 'SECRET-REGEX' } ],
    [ 'flush-lines-regex false',
      { op: 'flush-lines-regex', pattern: 'x', regex: false } ],
    [ 'keep-lines missing pattern', { op: 'keep-lines' } ],
    [ 'keep-lines unknown field',
      { op: 'keep-lines', pattern: 'x', extra: true } ],
    [ 'trim unknown field', { op: 'trim', extra: 1 } ],
  ]

  for (const [ label, cmd ] of invalid)
    scriptLines.push({ ...cmd, id: label.replace(/ /g, '-'), _label: label })
  const invalidStart = scriptLines.length - invalid.length

  scriptLines.push({
    id: 'bad-regex',
    op: 'flush-lines',
    pattern: '[' + secretPattern,
    regex: true,
  })
  scriptLines.push({
    id: 'bad-regex-alias',
    op: 'keep-lines-regex',
    pattern: '(' + secretPattern,
  })
  const payload = scriptLines.map(c => {
    const copy = { ...c }

    delete copy._label
    return JSON.stringify(copy)
  }).join('\n') + '\n'
  const r = runCliSync(binArgs(work, 'ses_editops_val', 'ctx-editops-val'),
                       payload)

  check(r.status == 4, 'validation exit want 4 got ' + r.status +
        ' stderr=' + r.stderr + ' out=' + r.stdout.slice(0, 300))
  check(r.stderr == '', 'unexpected validation stderr: ' + r.stderr)
  check(r.lines.length == scriptLines.length, 'validation line count mismatch')
  const seqAfterOpen = r.lines[ 2 ].seq

  check(r.lines[ 3 ].ok == true && r.lines[ 3 ].seq > seqAfterOpen,
        'baseline indent failed')
  const lastOkSeq = r.lines[ 3 ].seq

  let leakOutput = r.stdout + '\n' + r.stderr

  for (let i = 0; i < invalid.length; i++) {
    const line = r.lines[ invalidStart + i ]
    const label = invalid[ i ][ 0 ]

    check(line.ok == false && line.type == 'cli_error' &&
          line.code == 'cli_invalid_command' && line.seq == lastOkSeq,
          label + ' mismatch: ' + JSON.stringify(line))
    check(JSON.stringify(line).includes('SECRET') == false,
          label + ' leaked input value')
    leakOutput += '\n' + JSON.stringify(line)
  }
  for (const [ idx, id ] of [ [ invalidStart + invalid.length, 'bad-regex' ],
                              [ invalidStart + invalid.length + 1,
                                'bad-regex-alias' ] ]) {
    const line = r.lines[ idx ]

    check(line.id == id && line.ok == false && line.type == 'response' &&
          line.code == 'event_failed' && line.error == 'invalid regex pattern' &&
          line.seq == lastOkSeq,
          id + ' redaction mismatch: ' + JSON.stringify(line))
  }
  check(leakOutput.includes(secretPattern) == false,
        'regex pattern leaked into validation output')
  check(leakOutput.includes('SECRET-WIDTH') == false &&
        leakOutput.includes('SECRET-ACTION') == false &&
        leakOutput.includes('SECRET-BOOL') == false &&
        leakOutput.includes('SECRET-REGEX') == false &&
        leakOutput.includes('SECRET-LONG-PATTERN') == false,
        'validation input value leaked into output')
  check(readFile(work, 'leak.txt') == 'alpha\nbeta\n',
        'validation mutated workspace')
  console.log('editops-demo: PASS strict CLI validation, redacted regex ' +
              'errors and no input/pattern leakage')
}

async function scenarioConflictAudit(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'conflict-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'conflict.txt', 'alpha\n')

  const cli = new InteractiveCli(binArgs(work, 'ses_editops_conflict',
                                         'ctx-editops-conflict'))
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok == true, 'conflict hello mismatch')
  r = await step({ op: 'open', path: 'conflict.txt' }, 'open conflict')
  check(r.ok == true && r.view.buffer.text == 'alpha\n' &&
        r.audit && r.audit.source == 'agent' &&
        r.audit.actor == 'agent:ses_editops_conflict',
        'conflict open mismatch')
  const openSeq = r.seq

  r = await step({ op: 'raw', request: {
    op: 'apply',
    event: [ 'type', 'W' ],
    base_seq: openSeq,
    source: 'window',
    actor: 'window',
  } }, 'window edit')
  check(r.ok == true && r.seq == openSeq + 1, 'window edit mismatch')
  r = await step({ op: 'indent-buffer', id: 'stale-indent' },
                 'stale indent')
  check(r.ok == false && r.code == 'conflict' &&
        r.base_seq == openSeq && r.current_seq == openSeq + 1 &&
        r.view && r.view.buffer.text == 'Walpha\n',
        'stale indent conflict mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(readFile(work, 'conflict.txt') == 'alpha\n',
        'conflict wrote workspace')
  r = await step({ op: 'state' }, 'state refresh')
  check(r.ok == true && r.seq == openSeq + 1, 'state refresh mismatch')
  r = await step({ op: 'indent-buffer', width: 2, id: 'retry-indent' },
                 'retry indent')
  check(r.ok == true && r.view.buffer.text == '  Walpha\n' &&
        r.audit && r.audit.source == 'agent' &&
        r.audit.actor == 'agent:ses_editops_conflict',
        'retry indent mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'save' }, 'save conflict')
  check(r.ok == true && readFile(work, 'conflict.txt') == '  Walpha\n',
        'save conflict mismatch')

  const exit = await cli.endInput()

  check(exit.code == 3, 'conflict exit want 3 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr == '', 'unexpected conflict CLI stderr: ' + exit.stderr)
  check(cli.lines.length == steps.length, 'conflict output line count mismatch')
  console.log('editops-demo: PASS stale base_seq conflict/re-read/retry and ' +
              'source/actor audit pass-through')
  return nowMs() - started
}

function scenarioReadOnly(tempRoot) {
  const work = Path.join(tempRoot, 'ro-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  const ops = [
    { id: 'r1', op: 'indent-line' },
    { id: 'r2', op: 'unindent-buffer' },
    { id: 'r3', op: 'indent-rigidly', width: 2 },
    { id: 'r4', op: 'untabify' },
    { id: 'r5', op: 'comment-region' },
    { id: 'r6', op: 'uncomment-region' },
    { id: 'r7', op: 'toggle-comment-region' },
    { id: 'r8', op: 'flush-trailing-whitespace', buffer: true },
    { id: 'r9', op: 'flush-lines', pattern: 'x' },
    { id: 'r10', op: 'keep-lines', pattern: 'x', regex: true },
    { id: 'r11', op: 'trim' },
  ]
  const script = [
    { id: 'h', op: 'hello' },
    { id: 'v', op: 'view' },
    ...ops,
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = runCliSync(binArgs(work, 'ses_editops_ro', 'ctx-editops-ro',
                               [ '--role', 'read-only' ]), script)

  check(r.status == 3, 'read-only exit want 3 got ' + r.status +
        ' stderr=' + r.stderr)
  check(r.stderr == '', 'unexpected read-only stderr: ' + r.stderr)
  check(r.lines[ 0 ].ok == true && r.lines[ 0 ].context.role == 'read-only',
        'read-only hello mismatch')
  const seq = r.lines[ 1 ].seq

  check(r.lines.length == ops.length + 2, 'read-only line count mismatch')
  for (let i = 0; i < ops.length; i++) {
    const line = r.lines[ i + 2 ]

    check(line.ok == false && line.code == 'capability_denied' &&
          line.seq == seq,
          'read-only denial ' + ops[ i ].id + ' mismatch: ' +
          JSON.stringify(line).slice(0, 300))
  }
  check(readFile(work, 'a.txt') == 'alpha\n', 'read-only changed workspace')
  console.log('editops-demo: PASS read-only denials for all semantic editops')
}

async function waitForFile(path, timeoutMs = 60000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() > deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

async function scenarioSocket(tempRoot) {
  const started = nowMs()
  const runtime = Path.join(tempRoot, 'socket-runtime')
  const work = Path.join(tempRoot, 'socket-work')
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const bin = Fs.existsSync(builtBin) ? builtBin : wrapper
  let proc = null

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'socket.txt', 'one  \ntwo  \n')

  try {
    proc = spawn(bin, [
      '--service', 'socket',
      '--runtime-dir', runtime,
      '--work', work,
      '--context-id', 'ctx-editops-socket',
      '--role', 'command',
      '--subscribe-queue', '4',
      '--response-queue', '64',
      '--dir-watch-interval', '0',
    ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
    let serviceOut = ''
    let serviceErr = ''

    proc.stdout.setEncoding('utf8')
    proc.stderr.setEncoding('utf8')
    proc.stdout.on('data', c => { serviceOut += c })
    proc.stderr.on('data', c => { serviceErr += c })
    const exitPromise = new Promise(resolve => {
      proc.on('close', (code, signal) => resolve({ code, signal }))
    })

    await waitForFile(socketPath)
    await waitForFile(tokenPath)
    const token = Fs.readFileSync(tokenPath, 'utf8').trim()

    check(token != '', 'socket token empty')
    const script = [
      { id: 'h', op: 'hello' },
      { id: 'o', op: 'open', path: 'socket.txt' },
      { id: 'm', op: 'mark' },
      { id: 'p', op: 'edit', event: [ 'command', 'set-point', 11 ] },
      { id: 'i', op: 'indent-region', width: 2 },
      { id: 'c', op: 'comment-region', action: 'comment' },
      { id: 'f', op: 'flush-trailing-whitespace', buffer: true },
      { id: 's', op: 'save' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const result = runCliSync([
      '--runtime', runtime, '--role', 'edit', '--session',
      'ses_editops_socket',
    ], script)

    check(result.status == 0, 'socket editops CLI exit want 0 got ' +
          result.status + ' stderr=' + result.stderr +
          ' out=' + result.stdout.slice(0, 400))
    check(result.stderr == '', 'unexpected socket editops stderr: ' +
          result.stderr)
    check(result.lines[ 0 ].ok == true &&
          result.lines[ 0 ].context.transport == 'socket',
          'socket hello mismatch')
    check(result.lines[ 4 ].ok == true &&
          result.lines[ 4 ].view.buffer.text == '  one  \n  two  \n',
          'socket indent-region mismatch')
    check(result.lines[ 5 ].ok == true &&
          result.lines[ 5 ].view.buffer.text == '  # one  \n  # two  \n',
          'socket comment-region mismatch')
    check(result.lines[ 6 ].ok == true &&
          result.lines[ 6 ].view.buffer.text == '  # one\n  # two\n',
          'socket flush-trailing mismatch')
    check(result.lines[ 7 ].ok == true &&
          result.lines[ 7 ].audit &&
          result.lines[ 7 ].audit.source == 'agent' &&
          result.lines[ 7 ].audit.actor == 'agent:ses_editops_socket' &&
          readFile(work, 'socket.txt') == '  # one\n  # two\n',
          'socket save/audit mismatch')
    check(result.stdout.includes(token) == false &&
          result.stderr.includes(token) == false,
          'socket token leaked into editops CLI output')

    const cmdScript = [
      { id: 'h', op: 'hello' },
      { id: 'l', op: 'raw', request: { op: 'lifecycle', action: 'status' } },
      { id: 'q', op: 'raw', request: { op: 'quit' } },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const cmd = runCliSync([ '--runtime', runtime, '--role', 'command' ],
                           cmdScript)

    check(cmd.status == 0, 'socket command exit want 0 got ' + cmd.status +
          ' stderr=' + cmd.stderr)
    check(cmd.lines[ 1 ].ok == true &&
          cmd.lines[ 1 ].lifecycle == 'running' &&
          cmd.lines[ 2 ].ok == true && cmd.lines[ 2 ].quitting == true,
          'socket lifecycle/quit mismatch')
    const exit = await exitPromise

    check(exit.code == 0, 'socket service exit want 0 got ' + exit.code +
          ' stderr=' + serviceErr)
    check(Fs.existsSync(socketPath) == false, 'socket not cleaned after quit')
    check(Fs.existsSync(tokenPath) == false, 'token not cleaned after quit')
    check(serviceOut.includes(token) == false &&
          serviceErr.includes(token) == false &&
          cmd.stdout.includes(token) == false,
          'socket token leaked into service/command output')
    console.log('editops-demo: PASS socket --runtime editops edit/save, ' +
                'audit, token non-leak and quit cleanup')
  }
  finally {
    if (proc && proc.exitCode == null)
      proc.kill('SIGKILL')
  }
  return nowMs() - started
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-editops-demo-'))

  try {
    const t1 = await scenarioEditOpsStdio(tempRoot)
    const tValStart = nowMs()

    scenarioValidation(tempRoot)
    const tVal = nowMs() - tValStart
    const tConflict = await scenarioConflictAudit(tempRoot)
    const tRoStart = nowMs()

    scenarioReadOnly(tempRoot)
    const tRo = nowMs() - tRoStart
    const tSock = await scenarioSocket(tempRoot)

    console.log('')
    console.log('agent-cli editops demo: PASS')
    console.log('timing: editops=' + t1 + 'ms validation=' + tVal +
                'ms conflict=' + tConflict + 'ms read-only=' + tRo +
                'ms socket=' + tSock + 'ms')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('agent-cli editops demo: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
