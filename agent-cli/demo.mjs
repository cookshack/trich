#!/usr/bin/env node

// Repeatable M3-T2 proof for the stdlib-only agent consumer CLI:
//   1. headless open/edit/search/save with no window running, contract-checked
//      state/frame, EOF closes cleanly;
//   2. stale base_seq conflict after a simulated source:"window" edit through
//      the same stdio service stream, no mutation/workspace write, re-read and
//      retry succeed; stale save conflict also leaves the workspace untouched;
//   3. quit command closes the session; CLI-level errors are machine-readable.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Readline from 'node:readline'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const contractPath = Path.resolve(scriptDir, '..', 'contracts', 'trich-contract.mjs')

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function nowMs() {
  return Number(Process.hrtime.bigint() / 1000000n)
}

function runContractCheck(statePath, framePath) {
  const r = spawnSync(Process.execPath, [ contractPath, 'check', statePath, framePath ],
                      { encoding: 'utf8' })

  if (r.error)
    fail('contract check spawn failed: ' + r.error.message)
  if (r.status !== 0)
    fail('contract check failed: ' + (r.stderr || r.stdout || '').trim())
}

class InteractiveCli {
  constructor(args, extraEnv = {}) {
    this.argv = args
    this.lines = []
    this.waiters = []
    this.buffer = ''
    this.stderr = ''
    this.child = spawn(Process.execPath, [ cliPath, ...args ], {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
      env: { ...Process.env, ...extraEnv },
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
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          for (const w of this.waiters.splice(0)) {
            clearTimeout(w.timer)
            w.reject(new Error('non-JSON CLI output: ' + raw.slice(0, 200)))
          }
          return
        }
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
    this.child.on('error', err => {
      for (const w of this.waiters.splice(0)) {
        clearTimeout(w.timer)
        w.reject(err)
      }
    })
  }

  waitLine(label) {
    return new Promise((resolve, reject) => {
      const w = {
        resolve,
        reject,
        timer: setTimeout(() => {
          const i = this.waiters.indexOf(w)

          if (i >= 0)
            this.waiters.splice(i, 1)
          reject(new Error('timeout waiting for response to ' + label))
        }, 15000),
      }

      this.waiters.push(w)
    })
  }

  send(cmd, label) {
    if (this.exitInfo)
      return Promise.reject(new Error('CLI already exited'))
    this.child.stdin.write(JSON.stringify(cmd) + '\n')
    return this.waitLine(label || JSON.stringify(cmd))
  }

  sendRaw(text, label) {
    if (this.exitInfo)
      return Promise.reject(new Error('CLI already exited'))
    this.child.stdin.write(text)
    return this.waitLine(label || text.trim())
  }

  async endInput() {
    this.child.stdin.end()
    return this.exitPromise
  }

  async waitExit() {
    return this.exitPromise
  }
}

function writeWorkspaceFile(work, name, text) {
  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, name), text, 'utf8')
}

function readWorkspaceFile(work, name) {
  return Fs.readFileSync(Path.join(work, name), 'utf8')
}

function showTranscript(label, steps) {
  console.log('')
  console.log('=== ' + label + ' ===')
  for (const step of steps)
    console.log('> ' + JSON.stringify(step.cmd) + '\n< ' + JSON.stringify(step.res))
}

async function scenarioHeadlessEdit(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'headless-work')

  writeWorkspaceFile(work, 'a.txt', 'alpha\n')
  const cli = new InteractiveCli([
    '--work', work,
    '--session', 'ses_m3t2_demo',
    '--context-id', 'ctx-m3t2',
  ])
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'hello' }, 'hello')

  check(r.ok === true && r.context && r.context.id === 'ctx-m3t2' &&
        r.context.role === 'edit' && r.protocol_version === 1, 'hello response mismatch')
  r = await step({ op: 'open', path: 'a.txt', base_seq: 0 }, 'open')
  check(r.ok === true && r.seq === 1 && r.view.buffer.name === 'a.txt' &&
        r.view.buffer.text === 'alpha\n' && r.view.buffer.modified === false,
        'open mismatch: ' + JSON.stringify(r).slice(0, 240))
  check(r.audit && r.audit.source === 'agent' && r.audit.actor === 'agent:ses_m3t2_demo',
        'agent audit metadata missing on open: ' + JSON.stringify(r.audit))

  r = await step({ op: 'key', keys: 'A->' }, 'key A->')
  check(r.ok === true && r.seq === 2 && r.view.point.offset === 6, 'key A-> mismatch')
  check(r.audit && r.audit.actor === 'agent:ses_m3t2_demo', 'audit missing on key')

  r = await step({ op: 'type', text: 'beta\n' }, 'type beta')
  check(r.ok === true && r.seq === 3 && r.view.buffer.text === 'alpha\nbeta\n' &&
        r.view.buffer.modified === true, 'type mismatch')
  check(readWorkspaceFile(work, 'a.txt') === 'alpha\n', 'unsaved type changed workspace')

  r = await step({ op: 'key', keys: 'A-<' }, 'key A-<')
  check(r.ok === true && r.seq === 4 && r.view.point.offset === 0, 'key A-< mismatch')

  r = await step({ op: 'search', text: 'beta' }, 'search beta')
  check(r.ok === true && r.seq === 6 && r.view.prompt.active === true &&
        r.view.prompt.kind === 'search' && r.view.prompt.text === 'beta' &&
        r.view.point.offset === 10, 'search mismatch: ' + JSON.stringify(r.view.prompt) +
        ' point=' + r.view.point.offset)
  check(r.audit && r.audit.actor === 'agent:ses_m3t2_demo', 'audit missing on search')

  r = await step({ op: 'key', keys: 'Enter' }, 'accept search')
  check(r.ok === true && r.seq === 7 && r.view.prompt.active === false &&
        r.view.point.offset === 10, 'search accept mismatch')

  r = await step({ op: 'save' }, 'save')
  check(r.ok === true && r.seq === 8 && r.view.buffer.modified === false &&
        r.view.echo === 'Saved', 'save mismatch')
  check(readWorkspaceFile(work, 'a.txt') === 'alpha\nbeta\n', 'saved workspace bytes mismatch')

  r = await step({ op: 'view' }, 'view')
  check(r.ok === true && r.seq === 8 && r.view.seq === 8 &&
        r.view.buffer.text === 'alpha\nbeta\n', 'view mismatch')

  r = await step({ op: 'state' }, 'state')
  check(r.ok === true && r.seq === 8 && r.view.seq === 8 &&
        typeof r.state === 'string' && typeof r.frame === 'string', 'state mismatch')
  const stateText = r.state
  const frameText = r.frame

  check(stateText.includes('alpha\\nbeta\\n') || stateText.includes('alpha\nbeta\n'),
        'state does not include saved buffer text')
  check(r.audit && r.audit.actor === 'agent:ses_m3t2_demo', 'audit missing on state')

  const statePath = Path.join(tempRoot, 'headless.state')
  const framePath = Path.join(tempRoot, 'headless.frame')

  Fs.writeFileSync(statePath, stateText, 'utf8')
  Fs.writeFileSync(framePath, frameText, 'utf8')
  runContractCheck(statePath, framePath)

  const exit = await cli.endInput()

  check(exit.code === 0, 'EOF exit code want 0 got ' + exit.code + ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(cli.lines.length === steps.length,
        'CLI output line count want ' + steps.length + ' got ' + cli.lines.length)

  showTranscript('headless edit/search/save (EOF closes service, exit 0)', steps)
  console.log('state/frame contract check: PASS')
  return nowMs() - started
}

async function scenarioConflict(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'conflict-work')

  writeWorkspaceFile(work, 'a.txt', 'alpha\n')
  const cli = new InteractiveCli([
    '--work', work,
    '--session', 'ses_m3t2_conflict',
    '--context-id', 'ctx-conflict',
  ])
  const steps = []

  async function step(cmd, label) {
    const res = await cli.send(cmd, label)

    steps.push({ cmd, res })
    return res
  }

  let r = await step({ op: 'open', path: 'a.txt', base_seq: 0 }, 'open')
  check(r.ok === true && r.seq === 1, 'open failed')
  r = await step({ op: 'view' }, 'view seq1')
  check(r.ok === true && r.seq === 1 && r.view.seq === 1, 'view seq1 failed')
  const agentSnapshot = r.view

  // Simulated user/window client on the same stdio stream, with explicit
  // source/actor audit metadata. raw does not advance the agent's tracked seq.
  r = await step({ op: 'raw', request: {
    op: 'apply',
    event: [ 'type', 'WINDOW' ],
    base_seq: 1,
    source: 'window',
    actor: 'window',
  } }, 'window edit')
  check(r.ok === true && r.seq === 2 && r.view.buffer.text === 'WINDOWalpha\n',
        'window edit mismatch: ' + JSON.stringify(r).slice(0, 240))
  check(r.audit && r.audit.source === 'window' && r.audit.actor === 'window',
        'window audit mismatch')
  check(readWorkspaceFile(work, 'a.txt') === 'alpha\n',
        'window edit unexpectedly wrote workspace')

  // The agent still holds snapshot seq=1; its mutation must carry base_seq=1
  // and be rejected cleanly with the current seq/state/frame/view snapshot.
  r = await step({ op: 'type', text: 'AGENT', base_seq: agentSnapshot.seq }, 'stale type')
  check(r.ok === false && r.code === 'conflict' && r.base_seq === 1 &&
        r.current_seq === 2 && r.seq === 2, 'stale type conflict mismatch: ' +
        JSON.stringify(r).slice(0, 240))
  check(typeof r.error === 'string' && r.error.includes('base_seq 1 is stale'),
        'conflict error message mismatch')
  check(typeof r.state === 'string' && typeof r.frame === 'string' &&
        r.view && r.view.seq === 2, 'conflict snapshot missing')
  check(r.view.buffer.text === 'WINDOWalpha\n' &&
        r.view.buffer.text.includes('AGENT') === false,
        'rejected stale type mutated buffer in conflict snapshot')
  check(readWorkspaceFile(work, 'a.txt') === 'alpha\n',
        'rejected stale type wrote workspace')

  // Auto base_seq also remains stale until the agent re-reads.
  r = await step({ op: 'type', text: 'AGENT' }, 'auto stale type')
  check(r.ok === false && r.code === 'conflict' && r.current_seq === 2,
        'auto stale type should conflict until re-read')

  // Re-read updates the agent snapshot; retry then succeeds.
  r = await step({ op: 'state' }, 're-read state')
  check(r.ok === true && r.seq === 2 && r.view.buffer.text === 'WINDOWalpha\n',
        're-read state mismatch')
  const conflictSnapshot = steps[ steps.length - 3 ].res

  check(conflictSnapshot.state === r.state && conflictSnapshot.frame === r.frame &&
        JSON.stringify(conflictSnapshot.view) === JSON.stringify(r.view),
        'conflict snapshot does not match canonical state at current seq')
  const readSeq2 = r

  r = await step({ op: 'type', text: '-AGENT' }, 'retry type')
  check(r.ok === true && r.seq === 3 &&
        r.view.buffer.text === 'WINDOW-AGENTalpha\n', 'retry type mismatch')
  r = await step({ op: 'save' }, 'save retry')
  check(r.ok === true && r.seq === 4, 'save retry failed')
  check(readWorkspaceFile(work, 'a.txt') === 'WINDOW-AGENTalpha\n',
        'save retry wrote wrong bytes')

  // Stale save conflict must not write the workspace; re-read/retry save does.
  r = await step({ op: 'view' }, 'view seq4')
  check(r.ok === true && r.seq === 4, 'view seq4 failed')
  r = await step({ op: 'raw', request: {
    op: 'apply',
    event: [ 'type', '+WIN2' ],
    base_seq: 4,
    source: 'window',
    actor: 'window',
  } }, 'window edit 2')
  check(r.ok === true && r.seq === 5 && r.view.buffer.text.includes('+WIN2'),
        'window edit 2 mismatch')
  check(readWorkspaceFile(work, 'a.txt') === 'WINDOW-AGENTalpha\n',
        'window edit 2 unexpectedly wrote workspace')

  r = await step({ op: 'save', base_seq: 4 }, 'stale save')
  check(r.ok === false && r.code === 'conflict' && r.base_seq === 4 &&
        r.current_seq === 5 && r.seq === 5, 'stale save conflict mismatch')
  check(readWorkspaceFile(work, 'a.txt') === 'WINDOW-AGENTalpha\n',
        'stale save conflict wrote workspace')
  const staleSaveConflict = r

  r = await step({ op: 'state' }, 're-read state seq5')
  check(r.ok === true && r.seq === 5, 're-read state seq5 failed')
  check(staleSaveConflict.state === r.state && staleSaveConflict.frame === r.frame &&
        JSON.stringify(staleSaveConflict.view) === JSON.stringify(r.view),
        'stale save conflict snapshot differs from state seq5')
  const bufferAfterWindow = r.view.buffer.text

  check(bufferAfterWindow.includes('+WIN2') && bufferAfterWindow.includes('WINDOW-AGENT'),
        'unexpected buffer after window edit 2')

  r = await step({ op: 'save' }, 'retry save')
  check(r.ok === true && r.seq === 6 && r.view.buffer.modified === false,
        'retry save failed')
  check(readWorkspaceFile(work, 'a.txt') === bufferAfterWindow,
        'retry save wrote wrong bytes')

  // quit applies the headless quit event and closes the session.
  r = await step({ op: 'quit' }, 'quit')
  check(r.ok === true && r.seq === 7, 'quit failed')
  const exit = await cli.waitExit()

  check(exit.code === 3, 'conflict script exit code want 3 got ' + exit.code +
        ' stderr=' + exit.stderr)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  check(readSeq2.ok === true, 'read seq2 check')

  showTranscript('conflict/re-read/retry (raw = simulated window client, exit 3)', steps)
  console.log('rejected mutations wrote nothing; workspace final bytes verified')
  return nowMs() - started
}

async function scenarioCliErrors(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'errors-work')

  writeWorkspaceFile(work, 'a.txt', 'alpha\n')
  const cli = new InteractiveCli([ '--work', work, '--session', 'ses_errors' ])
  const r1 = await cli.send({ op: 'bogus' }, 'unknown op')
  const r2 = await cli.send({ op: 'open' }, 'missing path')
  const r3 = await cli.sendRaw('not json\n', 'invalid json')

  const exit = await cli.endInput()

  check(r1.ok === false && r1.type === 'cli_error' && r1.code === 'cli_unknown_op',
        'unknown op error mismatch: ' + JSON.stringify(r1))
  check(r2.ok === false && r2.type === 'cli_error' && r2.code === 'cli_invalid_command',
        'missing path error mismatch: ' + JSON.stringify(r2))
  check(r3.ok === false && r3.type === 'cli_error' && r3.code === 'cli_invalid_json',
        'invalid json error mismatch: ' + JSON.stringify(r3))
  check(exit.code === 4, 'CLI error exit code want 4 got ' + exit.code)
  check(exit.stderr === '', 'unexpected CLI stderr: ' + exit.stderr)
  return nowMs() - started
}

async function scenarioEnvAudit(tempRoot) {
  const started = nowMs()
  const work = Path.join(tempRoot, 'env-work')

  writeWorkspaceFile(work, 'a.txt', 'alpha\n')
  const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')
  const args = [ '--work', work ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  const cli = new InteractiveCli(args, {
    TRICH_AGENT_SESSION: 'ses_from_env',
    TRICH_AGENT_SOURCE: 'agent-env',
  })
  const r = await cli.send({ op: 'open', path: 'a.txt', base_seq: 0 }, 'env open')

  check(r.ok === true && r.seq === 1, 'env audit open failed')
  check(r.audit && r.audit.source === 'agent-env' &&
        r.audit.actor === 'agent:ses_from_env',
        'env audit metadata mismatch: ' + JSON.stringify(r.audit))
  const exit = await cli.endInput()

  check(exit.code === 0 && exit.stderr === '', 'env audit exit mismatch')
  return nowMs() - started
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-cli-demo-'))

  try {
    const t1 = await scenarioHeadlessEdit(tempRoot)
    const t2 = await scenarioConflict(tempRoot)
    const t3 = await scenarioCliErrors(tempRoot)
    const t4 = await scenarioEnvAudit(tempRoot)

    console.log('')
    console.log('agent-cli demo: PASS')
    console.log('timing: headless=' + t1 + 'ms conflict=' + t2 +
                'ms cli-errors=' + t3 + 'ms env-bin=' + t4 + 'ms')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('agent-cli demo: FAIL ' + String(err && err.message || err))
  Process.exit(1)
}
