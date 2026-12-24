#!/usr/bin/env node

// Repeatable focused proof for recent agent-cli feature support: editable
// mark/kill-ring/clipboard commands and payloads, save-as/revert-buffer,
// shell-run command_source line/region/code + shell-interrupt/errors, profile
// config stdio pass-through, strict CLI validation/read-only denials, and the
// same semantic commands over a real socket runtime.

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

function findOutput(view, viewId) {
  if (view == null || Array.isArray(view.views) == false)
    return null
  return view.views.find(v => v.id == viewId) || null
}

async function waitShellDone(cli, viewId, label) {
  const deadline = Date.now() + 5000

  for (;;) {
    const r = await cli.send({ op: 'view' }, label + ' poll')
    const entry = findOutput(r.view, viewId)

    if (entry && entry.output && entry.output.running == false)
      return entry
    if (Date.now() > deadline)
      fail('timeout waiting for shell output ' + viewId + ': ' +
           JSON.stringify(entry && entry.output))
    await sleep(20)
  }
}

async function scenarioEditingStdio(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'edit-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'edit.txt', 'alpha\nbeta\n')
  writeFile(work, 'roll.txt', 'AB\n')
  writeFile(work, 'mark.txt', 'abcdef\n')
  writeFile(work, 'paste.txt', 'hello\n')
  writeFile(work, 'save.txt', 'one\n')

  const cli = new InteractiveCli(binArgs(work, 'ses_feature_edit',
                                         'ctx-feature-edit'))
  const steps = []
  let leakText = ''

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok == true && r.context.id == 'ctx-feature-edit', 'hello mismatch')

  r = await step({ op: 'open', path: 'edit.txt' }, 'open edit.txt')
  check(r.ok == true && r.view.buffer.text == 'alpha\nbeta\n', 'open mismatch')
  r = await step({ op: 'mark', id: 'm1' }, 'mark')
  check(r.ok == true && r.view.buffer.mark == 0, 'mark set mismatch')
  r = await step({ id: 'p1', op: 'edit', event: [ 'command', 'set-point', 5 ] },
                 'set point 5')
  check(r.ok == true && r.view.point.offset == 5, 'set-point mismatch')
  r = await step({ op: 'copy', id: 'cp' }, 'copy')
  check(r.ok == true && r.clipboard && r.clipboard.action == 'copy' &&
        r.clipboard.text == 'alpha' && r.clipboard.bytes == 5 &&
        r.view.buffer.text == 'alpha\nbeta\n',
        'copy clipboard payload mismatch: ' + JSON.stringify(r.clipboard))
  r = await step({ op: 'cut', id: 'ct' }, 'cut')
  check(r.ok == true && r.clipboard && r.clipboard.action == 'cut' &&
        r.clipboard.text == 'alpha' && r.clipboard.bytes == 5 &&
        r.view.buffer.text == '\nbeta\n' && r.view.buffer.mark == null,
        'cut clipboard payload mismatch: ' + JSON.stringify(r.clipboard))
  r = await step({ op: 'paste', id: 'pa' }, 'paste')
  check(r.ok == true && r.view.buffer.text == 'alpha\nbeta\n',
        'paste mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 0 ] },
                 'yank point 0')
  r = await step({ op: 'yank', id: 'yk' }, 'yank alias')
  check(r.ok == true && r.clipboard == undefined &&
        r.view.buffer.text == 'alphaalpha\nbeta\n',
        'yank alias mismatch: ' + JSON.stringify(r.view.buffer))

  // Kill-line/coalescing and save exact bytes.
  r = await step({ op: 'open', path: 'roll.txt' }, 'open roll.txt')
  check(r.ok == true && r.view.buffer.text == 'AB\n', 'open roll mismatch')
  r = await step({ op: 'mark' }, 'roll mark 0')
  check(r.ok == true && r.view.buffer.mark == 0, 'roll mark 0 mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 1 ] }, 'roll point 1')
  r = await step({ op: 'copy' }, 'copy A')
  check(r.ok == true && r.clipboard && r.clipboard.text == 'A', 'copy A mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 1 ] }, 'roll point 1b')
  r = await step({ op: 'mark' }, 'roll mark 1')
  check(r.ok == true && r.view.buffer.mark == 1, 'roll mark 1 mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 2 ] }, 'roll point 2')
  r = await step({ op: 'copy' }, 'copy B')
  check(r.ok == true && r.clipboard && r.clipboard.text == 'B', 'copy B mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 0 ] }, 'roll point 0')
  r = await step({ op: 'yank' }, 'roll yank B')
  check(r.ok == true && r.view.buffer.text == 'BAB\n' &&
        r.view.point.offset == 1 && r.view.buffer.mark == 0,
        'yank B mismatch: ' + JSON.stringify(r.view.buffer))
  r = await step({ op: 'yank-roll' }, 'roll yank-roll')
  check(r.ok == true && r.view.buffer.text == 'AAB\n' &&
        r.view.point.offset == 1 && r.view.buffer.mark == 0,
        'yank-roll mismatch: ' + JSON.stringify(r.view.buffer))
  r = await step({ op: 'save' }, 'save roll')
  check(r.ok == true && readFile(work, 'roll.txt') == 'AAB\n',
        'roll saved bytes mismatch')

  // cut-line / kill-line aliases and marks.
  r = await step({ op: 'open', path: 'mark.txt' }, 'open mark.txt')
  check(r.ok == true && r.view.buffer.text == 'abcdef\n', 'open mark mismatch')
  r = await step({ op: 'mark' }, 'mark 0')
  check(r.ok == true && r.view.buffer.mark == 0, 'mark 0 mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 2 ] }, 'mark point 2')
  r = await step({ op: 'mark', action: 'toggle' }, 'toggle mark off')
  check(r.ok == true && r.view.buffer.mark == null, 'toggle mark off mismatch')
  r = await step({ op: 'mark-set' }, 'mark-set alias')
  check(r.ok == true && r.view.buffer.mark == 2, 'mark-set alias mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 4 ] }, 'mark point 4')
  r = await step({ op: 'mark-exchange' }, 'mark exchange')
  check(r.ok == true && r.view.point.offset == 2 && r.view.buffer.mark == 4,
        'mark exchange mismatch')
  r = await step({ op: 'unset-mark' }, 'unset mark')
  check(r.ok == true && r.view.buffer.mark == null, 'unset mark mismatch')
  r = await step({ op: 'toggle-mark' }, 'toggle-mark alias')
  check(r.ok == true && r.view.buffer.mark == 2, 'toggle-mark alias mismatch')
  r = await step({ op: 'region-edit', action: 'unset-mark' }, 'region-edit unset')
  check(r.ok == true && r.view.buffer.mark == null, 'region-edit unset mismatch')
  r = await step({ op: 'region-edit', action: 'set-mark' }, 'region-edit set')
  check(r.ok == true && r.view.buffer.mark == 2, 'region-edit set mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 4 ] },
                 'region-edit copy point 4')
  r = await step({ op: 'region-edit', action: 'copy' }, 'region-edit copy')
  check(r.ok == true && r.clipboard && r.clipboard.action == 'copy' &&
        r.clipboard.text == 'cd', 'region-edit copy mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 0 ] }, 'mark point 0')
  r = await step({ op: 'kill-line' }, 'kill-line alias')
  check(r.ok == true && r.clipboard && r.clipboard.action == 'cut-line' &&
        r.clipboard.text == 'abcdef' && r.view.buffer.text == '\n',
        'kill-line alias mismatch: ' + JSON.stringify(r.clipboard))
  r = await step({ op: 'paste-roll' }, 'paste-roll alias')
  check(r.ok == true, 'paste-roll alias failed')

  // yank-text / paste-text / region-edit yank-text.
  r = await step({ op: 'open', path: 'paste.txt' }, 'open paste.txt')
  check(r.ok == true && r.view.buffer.text == 'hello\n', 'open paste mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 0 ] }, 'paste point 0')
  r = await step({ op: 'yank-text', text: 'EXT' }, 'yank-text')
  check(r.ok == true && r.view.buffer.text == 'EXThello\n', 'yank-text mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 0 ] }, 'paste point 0b')
  r = await step({ op: 'paste-text', text: 'Y' }, 'paste-text alias')
  check(r.ok == true && r.view.buffer.text == 'YEXThello\n', 'paste-text mismatch')
  r = await step({ op: 'edit', event: [ 'command', 'set-point', 0 ] }, 'paste point 0c')
  r = await step({ op: 'region-edit', action: 'yank-text', text: 'Z' },
                 'region-edit yank-text')
  check(r.ok == true && r.view.buffer.text == 'ZYEXThello\n',
        'region-edit yank-text mismatch')

  // save-as / overwrite / revert-buffer with external disk change.
  r = await step({ op: 'open', path: 'save.txt' }, 'open save.txt')
  check(r.ok == true && r.view.buffer.text == 'one\n', 'open save mismatch')
  r = await step({ op: 'key', keys: 'A->' }, 'save point end')
  r = await step({ op: 'type', text: '-more' }, 'type -more')
  check(r.ok == true && r.view.buffer.text == 'one\n-more', 'type mismatch')
  r = await step({ op: 'save-as', path: 'copy.txt' }, 'save-as copy.txt')
  check(r.ok == true && r.path == 'copy.txt' && r.old_path == 'save.txt' &&
        r.created == true && r.overwritten == false &&
        r.view.buffer.name == 'copy.txt' &&
        readFile(work, 'copy.txt') == 'one\n-more' &&
        readFile(work, 'save.txt') == 'one\n',
        'save-as mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'save-as', path: 'copy.txt' }, 'save-as existing')
  check(r.ok == false && r.code == 'file_exists' && r.overwrite_required == true,
        'save-as existing not refused: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'save-as', path: 'copy.txt', overwrite: true },
                 'save-as overwrite')
  check(r.ok == true && r.overwritten == true && r.created == false,
        'save-as overwrite mismatch')
  r = await step({ op: 'type', text: '?' }, 'type modified')
  check(r.ok == true && r.view.buffer.modified == true, 'modified mismatch')
  Fs.writeFileSync(Path.join(work, 'copy.txt'), 'disk\n', 'utf8')
  r = await step({ op: 'revert-buffer' }, 'revert-buffer')
  check(r.ok == true && r.path == 'copy.txt' && r.reverted == true &&
        r.changed == true && r.discarded_modified == true &&
        r.view.buffer.text == 'disk\n' && r.view.buffer.modified == false &&
        r.view.echo == 'Reverted',
        'revert-buffer mismatch: ' + JSON.stringify(r).slice(0, 300))
  check(readFile(work, 'copy.txt') == 'disk\n', 'revert-buffer wrote disk')

  const lastOkSeq = r.seq

  // Strict CLI shape/field validation; errors never echo supplied text.
  for (const [ label, cmd ] of [
    [ 'copy unknown field', { op: 'copy', extra: 'SECRET-CLIP' } ],
    [ 'yank-text missing', { op: 'yank-text' } ],
    [ 'yank-text bad type', { op: 'yank-text', text: 5 } ],
    [ 'yank-text unknown field', { op: 'yank-text', text: 'LEAK-CLIP',
                                   extra: true } ],
    [ 'mark bad action type', { op: 'mark', action: 5 } ],
    [ 'mark bad action', { op: 'mark', action: 'bogus' } ],
    [ 'region-edit missing action', { op: 'region-edit' } ],
    [ 'region-edit yank-text missing text',
      { op: 'region-edit', action: 'yank-text' } ],
    [ 'region-edit text wrong action',
      { op: 'region-edit', action: 'copy', text: 'x' } ],
    [ 'paste-roll unknown field', { op: 'paste-roll', bogus: 1 } ],
  ]) {
    r = await step(cmd, label)
    check(r.ok == false && r.type == 'cli_error' &&
          r.code == 'cli_invalid_command' && r.seq == lastOkSeq,
          label + ' mismatch: ' + JSON.stringify(r))
    leakText += JSON.stringify(r) + '\n'
  }
  check(leakText.includes('SECRET-CLIP') == false &&
        leakText.includes('LEAK-CLIP') == false,
        'CLI error echoed clipboard/command text')

  const exit = await cli.endInput()

  check(exit.code == 4, 'editing exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr == '', 'unexpected editing CLI stderr: ' + exit.stderr)
  check(cli.lines.length == steps.length, 'editing output line count mismatch')
  check(leakText.includes('SECRET-CLIP') == false, 'secret clip leaked')
  check(readFile(work, 'edit.txt') == 'alpha\nbeta\n', 'edit.txt changed on disk')
  console.log('feature-demo: PASS editing/clipboard mark/copy/cut/paste/yank/' +
              'yank-roll/yank-text, save-as/revert (exit 4 for CLI errors)')
  return nowMs() - started
}

async function scenarioShellStdio(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'shell-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'runline/lines.sh',
            "printf 'line-ok\\n'\n" +
            "echo region-one; echo region-two\n" +
            '   \n' +
            'echo err-line; exit 7\n')
  writeFile(work, 'runline/notes.md',
            'before\n' +
            '```sh\n' +
            'echo code-one\n' +
            '# code comment\n' +
            "printf 'code-two\\n'\n" +
            '```\n' +
            'after\n' +
            "inline `printf 'inline-ok\\n'` end\n")

  const cli = new InteractiveCli(binArgs(work, 'ses_feature_shell',
                                         'ctx-feature-shell'))
  const steps = []
  let serviceErrorOutput = ''

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    if (res.ok == false)
      serviceErrorOutput += JSON.stringify(res) + '\n'
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok == true && r.capabilities.includes('shell-run') &&
        r.capabilities.includes('region-edit') &&
        r.capabilities.includes('kill-ring'),
        'hello capabilities mismatch')

  // command_source line.
  r = await step({ op: 'open-file', path: 'runline/lines.sh', line: 1, col: 1 },
                 'open lines line 1')
  check(r.ok == true, 'open-file lines failed')
  r = await step({ op: 'shell-run', surface: 'shell', command_source: 'line',
                   id: 'sline' }, 'shell-run line')
  check(r.ok == true && r.shell && r.shell.command == "printf 'line-ok\\n'" &&
        r.shell.cwd == 'runline' && r.shell.running == true &&
        typeof r.view_id == 'string',
        'shell-run line mismatch: ' + JSON.stringify(r).slice(0, 400))
  let out = await waitShellDone(cli, r.view_id, 'shell-run line')
  check(out.output.status == 'exited' && out.output.exit_code == 0 &&
        out.lines.join('\n').includes('line-ok'),
        'shell-run line output mismatch: ' + JSON.stringify(out).slice(0, 400))

  // command_source region.
  r = await step({ op: 'open-file', path: 'runline/lines.sh', line: 1, col: 1 },
                 'reopen lines')
  check(r.ok == true, 'reopen lines failed')
  r = await step({ op: 'shell-run', surface: 'shell', command_source: 'region',
                   start_line: 0, end_line: 1, id: 'sregion' },
                 'shell-run region')
  check(r.ok == true && r.shell &&
        r.shell.command == "printf 'line-ok\\n'\n" +
                           'echo region-one; echo region-two',
        'shell-run region mismatch: ' + JSON.stringify(r).slice(0, 400))
  out = await waitShellDone(cli, r.view_id, 'shell-run region')
  check(out.output.status == 'exited' && out.output.exit_code == 0 &&
        out.lines.join('\n').includes('region-two'),
        'shell-run region output mismatch')

  // command_source code (fenced + inline).
  r = await step({ op: 'open-file', path: 'runline/notes.md', line: 3, col: 1 },
                 'open notes fenced')
  check(r.ok == true, 'open notes failed')
  r = await step({ op: 'shell-run', surface: 'shell', command_source: 'code',
                   id: 'scode' }, 'shell-run code')
  check(r.ok == true && r.shell &&
        r.shell.command == "echo code-one\n# code comment\nprintf 'code-two\\n'",
        'shell-run code mismatch: ' + JSON.stringify(r).slice(0, 400))
  out = await waitShellDone(cli, r.view_id, 'shell-run code')
  check(out.output.status == 'exited' && out.output.exit_code == 0 &&
        out.lines.join('\n').includes('code-two'),
        'shell-run code output mismatch')
  r = await step({ op: 'open-file', path: 'runline/notes.md', line: 8, col: 10 },
                 'open notes inline')
  check(r.ok == true, 'open notes inline failed')
  r = await step({ op: 'shell-run', surface: 'shell', command_source: 'code',
                   id: 'sinline' }, 'shell-run inline code')
  check(r.ok == true && r.shell &&
        r.shell.command == "printf 'inline-ok\\n'",
        'shell-run inline mismatch: ' + JSON.stringify(r).slice(0, 400))
  out = await waitShellDone(cli, r.view_id, 'shell-run inline')
  check(out.lines.join('\n').includes('inline-ok'), 'inline output mismatch')

  // Rerun keeps the resolved command/output view.
  r = await step({ op: 'shell-run', action: 'rerun', view: out.id,
                   id: 'srerun' }, 'shell-run rerun')
  check(r.ok == true && r.rerun == true && r.view_id == out.id &&
        r.shell && r.shell.command == "printf 'inline-ok\\n'",
        'shell-run rerun mismatch: ' + JSON.stringify(r).slice(0, 400))
  out = await waitShellDone(cli, out.id, 'shell-run rerun')
  check(out.output.status == 'exited' && out.output.exit_code == 0,
        'rerun output mismatch')

  // shell-interrupt running command.
  r = await step({ op: 'shell-run', surface: 'shell', command: 'sleep 5',
                   timeout_ms: 5000, id: 'slong' }, 'shell-run sleep')
  check(r.ok == true && r.shell && r.shell.running == true,
        'long shell-run mismatch')
  const longView = r.view_id

  r = await step({ op: 'shell-interrupt', view: longView, id: 'sint' },
                 'shell-interrupt')
  check(r.ok == true && r.interrupted == true && r.view_id == longView,
        'shell-interrupt mismatch: ' + JSON.stringify(r).slice(0, 300))
  out = await waitShellDone(cli, longView, 'shell-interrupt')
  check(out.output.status == 'interrupted' && out.output.running == false,
        'interrupted output status mismatch: ' + JSON.stringify(out.output))

  // Service-side shell errors pass through with no command text in CLI error
  // output/stderr and no seq mutation.
  r = await step({ op: 'open-file', path: 'runline/lines.sh', line: 3, col: 1 },
                 'open blank line')
  check(r.ok == true, 'open blank line failed')
  const seqBeforeErrors = r.seq

  r = await step({ op: 'shell-run', surface: 'shell', command_source: 'line',
                   id: 'sblank' }, 'shell-run blank line')
  check(r.ok == false && r.type == 'response' && r.code == 'invalid_request' &&
        r.seq == seqBeforeErrors,
        'blank-line shell error mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'shell-run', surface: 'shell', command_source: 'region',
                   start_line: 1, end_line: 0, id: 'sbadrange' },
                 'shell-run bad range')
  check(r.ok == false && r.code == 'invalid_request' &&
        r.seq == seqBeforeErrors, 'bad-range shell error mismatch')
  r = await step({ op: 'shell-run', surface: 'shell', command: 'echo LEAK-CMD',
                   id: 'smissing' }, 'shell-run explicit')
  check(r.ok == true, 'explicit shell command failed')
  out = await waitShellDone(cli, r.view_id, 'shell-run explicit')
  const seqAfterExplicit = out ? (await cli.send({ op: 'view' }, 'view seq')).seq
    : 0

  r = await step({ op: 'shell-run', surface: 'nope', command: 'echo LEAK-CMD',
                   id: 'sbad' }, 'shell-run bad surface')
  check(r.ok == false && r.code == 'invalid_request' &&
        r.seq == seqAfterExplicit,
        'bad-surface shell error mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await step({ op: 'shell-run', surface: 'shell',
                   id: 'sbadtype', line: '1' }, 'shell-run bad type')
  check(r.ok == false && r.type == 'cli_error' &&
        r.code == 'cli_invalid_command', 'shell-run bad type mismatch')
  r = await step({ op: 'open-file', path: 'runline/lines.sh', line: 1, col: 1 },
                 'focus editable before interrupt')
  check(r.ok == true, 'refocus editable failed')
  r = await step({ op: 'shell-interrupt', id: 'snoout' }, 'shell-interrupt no view')
  check(r.ok == false && r.code == 'invalid_request',
        'shell-interrupt no-output mismatch: ' + JSON.stringify(r).slice(0, 300))

  const exit = await cli.endInput()

  check(exit.code == 4, 'shell exit want 4 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr == '', 'unexpected shell CLI stderr: ' + exit.stderr)
  check(serviceErrorOutput.includes('LEAK-CMD') == false &&
        exit.stderr.includes('LEAK-CMD') == false,
        'shell command text leaked into error output')
  check(cli.lines.length >= steps.length, 'shell output line count mismatch')
  console.log('feature-demo: PASS shell-run command_source line/region/code, ' +
              'rerun, shell-interrupt, errors without command leakage')
  return nowMs() - started
}

function scenarioReadOnly(tempRoot) {
  const work = Path.join(tempRoot, 'ro-work')

  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  const script = [
    { id: 'h', op: 'hello' },
    { id: 'v', op: 'view' },
    { id: 'm', op: 'mark' },
    { id: 'c', op: 'copy' },
    { id: 'y', op: 'yank-text', text: 'x' },
    { id: 's', op: 'shell-run', surface: 'shell', command: 'echo no' },
    { id: 'i', op: 'shell-interrupt' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = runCliSync(binArgs(work, 'ses_feature_ro', 'ctx-feature-ro',
                               [ '--role', 'read-only' ]), script)

  check(r.status == 3, 'read-only exit want 3 got ' + r.status +
        ' stderr=' + r.stderr)
  check(r.stderr == '', 'unexpected read-only stderr: ' + r.stderr)
  const seq = r.lines[ 1 ].seq

  check(r.lines[ 0 ].ok == true && r.lines[ 0 ].context.role == 'read-only',
        'read-only hello mismatch')
  for (const idx of [ 2, 3, 4, 5, 6 ]) {
    check(r.lines[ idx ].ok == false &&
          r.lines[ idx ].code == 'capability_denied' &&
          r.lines[ idx ].seq == seq,
          'read-only denial ' + idx + ' mismatch: ' +
          JSON.stringify(r.lines[ idx ]).slice(0, 300))
  }
  check(readFile(work, 'a.txt') == 'alpha\n', 'read-only changed workspace')
  console.log('feature-demo: PASS read-only denials for editing and shell commands')
}

function scenarioProfileStdio(tempRoot) {
  const root = Path.join(tempRoot, 'profile-root')
  const work = Path.join(root, 'work')
  const config = Path.join(tempRoot, 'profile.json')
  const badConfig = Path.join(tempRoot, 'profile-bad.json')
  const badSecret = 'PROFILE-CONFIG-SECRET'
  const optionSecret = 'PROFILE-OPTION-SECRET'

  Fs.mkdirSync(Path.join(root, 'sibling'), { recursive: true })
  Fs.mkdirSync(work, { recursive: true })
  writeFile(work, 'a.txt', 'alpha\n')
  Fs.writeFileSync(config, JSON.stringify({
    schema: 'trich-init/v1',
    profile: 'Demo',
    roots: [ root ],
    options: { SecretOption: optionSecret },
  }), { mode: 0o600 })
  Fs.chmodSync(config, 0o600)
  Fs.writeFileSync(badConfig,
                   '{"schema":"trich-init/v1","options":{"Secret":"' +
                   badSecret + '"', { mode: 0o600 })
  Fs.chmodSync(badConfig, 0o600)

  const restrictedScript = [
    { id: 'h', op: 'hello' },
    { id: 'o', op: 'open-dir', path: '..' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const restricted = runCliSync(binArgs(work, 'ses_profile_restricted',
                                        'ctx-profile-restricted'),
                                restrictedScript)

  // Todo 075 path policy: `..` is an OS path attempt, not an app-level
  // workspace-root rejection, even without profile config.
  check(restricted.status == 0, 'parent path attempt exit want 0 got ' +
        restricted.status + ' stderr=' + restricted.stderr)
  check(restricted.lines[ 1 ].ok == true &&
        restricted.lines[ 1 ].path == '..',
        'open-dir .. path attempt mismatch without profile config: ' +
        JSON.stringify(restricted.lines[ 1 ]).slice(0, 300))

  const allowedScript = [
    { id: 'h', op: 'hello' },
    { id: 'o', op: 'open-dir', path: '..' },
    { id: 'u', op: 'dir', action: 'up' },
  ].map(c => JSON.stringify(c)).join('\n') + '\n'
  const allowed = runCliSync(binArgs(work, 'ses_profile_allowed',
                                     'ctx-profile-allowed',
                                     [ '--profile-config', config ]),
                             allowedScript)

  check(allowed.status == 0, 'profile config CLI exit want 0 got ' +
        allowed.status + ' stderr=' + allowed.stderr +
        ' out=' + allowed.stdout.slice(0, 300))
  check(allowed.stderr == '', 'unexpected profile stderr: ' + allowed.stderr)
  check(allowed.lines[ 0 ].ok == true, 'profile hello failed')
  check(allowed.lines[ 1 ].ok == true && allowed.lines[ 1 ].path == '..',
        'profile open-dir .. mismatch: ' +
        JSON.stringify(allowed.lines[ 1 ]).slice(0, 300))
  check(allowed.lines[ 2 ].ok == true && allowed.lines[ 2 ].path == '../..',
        'profile dir up parent attempt mismatch: ' +
        JSON.stringify(allowed.lines[ 2 ]).slice(0, 300))
  check(allowed.stdout.includes(optionSecret) == false &&
        allowed.stderr.includes(optionSecret) == false,
        'profile option value leaked into CLI output')

  const bad = runCliSync(binArgs(work, 'ses_profile_bad', 'ctx-profile-bad',
                                 [ '--profile-config', badConfig ]),
                         JSON.stringify({ op: 'hello' }) + '\n')

  check(bad.status != 0, 'malformed profile config unexpectedly succeeded')
  check(bad.stdout.includes(badSecret) == false &&
        bad.stderr.includes(badSecret) == false,
        'malformed profile config content leaked into CLI output')

  const secretPath = Path.join(tempRoot, 'profile-secret-name.json')
  const conflict = runCliSync([
    '--runtime', Path.join(tempRoot, 'runtime'),
    '--profile-config', secretPath,
  ], '{}\n')

  check(conflict.status == 2 &&
        conflict.stderr.includes('--runtime cannot be combined with --profile-config'),
        'profile --runtime conflict mismatch: ' + conflict.stderr.slice(0, 300))
  check(conflict.stderr.includes(secretPath) == false,
        'profile path leaked into conflict usage error')

  const socketConflict = runCliSync([
    '--socket', Path.join(tempRoot, 'context.sock'),
    '--profile-config', config,
  ], '{}\n')

  check(socketConflict.status == 2 &&
        socketConflict.stderr.includes('--profile-config is stdio-only'),
        'profile --socket conflict mismatch: ' + socketConflict.stderr.slice(0, 300))

  const empty = runCliSync([ '--profile-config', '' ], '{}\n')

  check(empty.status == 2 &&
        empty.stderr.includes('--profile-config needs a non-empty path'),
        'empty profile path mismatch')

  console.log('feature-demo: PASS --profile-config stdio pass-through, ' +
              'parent path attempts, safe errors and option conflicts')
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
  Fs.mkdirSync(Path.join(work, 'runline'), { recursive: true })
  writeFile(work, 'edit.txt', 'alpha\nbeta\n')
  writeFile(work, 'runline/lines.sh', "printf 'socket-line\\n'\n")

  try {
    proc = spawn(bin, [
      '--service', 'socket',
      '--runtime-dir', runtime,
      '--work', work,
      '--context-id', 'ctx-feature-socket',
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
      { id: 'o', op: 'open', path: 'edit.txt' },
      { id: 'm', op: 'mark' },
      { id: 'p', op: 'edit', event: [ 'command', 'set-point', 5 ] },
      { id: 'c', op: 'copy' },
      { id: 'x', op: 'cut' },
      { id: 'y', op: 'paste' },
      { id: 'sa', op: 'save-as', path: 'copy.txt' },
      { id: 'f', op: 'open-file', path: 'runline/lines.sh', line: 1, col: 1 },
      { id: 's', op: 'shell-run', surface: 'shell',
        command_source: 'line' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const result = runCliSync([
      '--runtime', runtime, '--role', 'edit', '--session', 'ses_feature_sock',
    ], script)

    check(result.status == 0, 'socket edit CLI exit want 0 got ' +
          result.status + ' stderr=' + result.stderr +
          ' out=' + result.stdout.slice(0, 400))
    check(result.stderr == '', 'unexpected socket edit stderr: ' + result.stderr)
    check(result.lines[ 0 ].ok == true &&
          result.lines[ 0 ].context.transport == 'socket',
          'socket hello mismatch')
    check(result.lines[ 4 ].ok == true && result.lines[ 4 ].clipboard &&
          result.lines[ 4 ].clipboard.action == 'copy' &&
          result.lines[ 4 ].clipboard.text == 'alpha' &&
          result.lines[ 4 ].clipboard.bytes == 5,
          'socket copy clipboard mismatch')
    check(result.lines[ 5 ].ok == true && result.lines[ 5 ].clipboard &&
          result.lines[ 5 ].clipboard.action == 'cut' &&
          result.lines[ 5 ].clipboard.text == 'alpha',
          'socket cut clipboard mismatch')
    check(result.lines[ 6 ].ok == true &&
          result.lines[ 6 ].view.buffer.text == 'alpha\nbeta\n',
          'socket paste mismatch')
    check(result.lines[ 7 ].ok == true && result.lines[ 7 ].created == true &&
          readFile(work, 'copy.txt') == 'alpha\nbeta\n',
          'socket save-as mismatch')
    check(result.lines[ 9 ].ok == true && result.lines[ 9 ].shell &&
          result.lines[ 9 ].shell.command == "printf 'socket-line\\n'",
          'socket shell-run command_source mismatch: ' +
          JSON.stringify(result.lines[ 9 ]).slice(0, 400))
    check(result.stdout.includes(token) == false &&
          result.stderr.includes(token) == false,
          'socket token leaked into edit CLI output')

    const roScript = [
      { id: 'h', op: 'hello' },
      { id: 'v', op: 'view' },
      { id: 'm', op: 'mark' },
      { id: 'c', op: 'copy' },
      { id: 'y', op: 'yank-text', text: 'x' },
      { id: 's', op: 'shell-run', surface: 'shell', command: 'echo no' },
      { id: 'i', op: 'shell-interrupt' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const ro = runCliSync([
      '--runtime', runtime, '--role', 'read-only',
    ], roScript)

    check(ro.status == 3, 'socket read-only exit want 3 got ' + ro.status)
    const roSeq = ro.lines[ 1 ].seq

    for (const idx of [ 2, 3, 4, 5, 6 ]) {
      check(ro.lines[ idx ].ok == false &&
            ro.lines[ idx ].code == 'capability_denied' &&
            ro.lines[ idx ].seq == roSeq,
            'socket read-only denial ' + idx + ' mismatch: ' +
            JSON.stringify(ro.lines[ idx ]).slice(0, 300))
    }
    check(readFile(work, 'edit.txt') == 'alpha\nbeta\n',
          'socket read-only changed workspace')

    const cmdScript = [
      { id: 'h', op: 'hello' },
      { id: 'l', op: 'raw', request: { op: 'lifecycle', action: 'status' } },
      { id: 'q', op: 'raw', request: { op: 'quit' } },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const cmd = runCliSync([
      '--runtime', runtime, '--role', 'command',
    ], cmdScript)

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
    console.log('feature-demo: PASS socket --runtime editing/clipboard, ' +
                'shell command_source, read-only denial and quit cleanup')
  }
  finally {
    if (proc && proc.exitCode == null)
      proc.kill('SIGKILL')
  }
  return nowMs() - started
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-feature-demo-'))

  try {
    const t1 = await scenarioEditingStdio(tempRoot)
    const t2 = await scenarioShellStdio(tempRoot)
    const tRoStart = nowMs()

    scenarioReadOnly(tempRoot)
    const tRo = nowMs() - tRoStart
    const tProfStart = nowMs()

    scenarioProfileStdio(tempRoot)
    const tProf = nowMs() - tProfStart
    const tSock = await scenarioSocket(tempRoot)

    console.log('')
    console.log('agent-cli feature demo: PASS')
    console.log('timing: editing=' + t1 + 'ms shell=' + t2 +
                'ms read-only=' + tRo + 'ms profile=' + tProf +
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
  console.error('agent-cli feature demo: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
