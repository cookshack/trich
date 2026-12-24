#!/usr/bin/env node

// Repeatable M3-T3/launcher-runtime proof: headless context service matching
// the trich runtime layout (context.sock + token, both 0600), agent CLI
// connecting with --runtime DIR (and alias/env forms) with TRICH_AGENT_* unset,
// edit/search/save over the socket, token/socket safety errors, conflicting
// option rejection, token non-leak, and explicit command-role quit cleanup.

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
const contractPath = Path.resolve(scriptDir, '..', 'contracts', 'trich-contract.mjs')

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

async function waitForFile(path, timeoutMs = 60000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function cleanEnv(overrides = {}) {
  const env = {}

  for (const [ key, value ] of Object.entries(Process.env)) {
    if (key.startsWith('TRICH_AGENT_') == false)
      env[ key ] = value
  }
  return { ...env, ...overrides }
}

function writeFile(path, text, mode = 0o644) {
  Fs.writeFileSync(path, text, { mode })
  Fs.chmodSync(path, mode)
}

function runContractCheck(statePath, framePath) {
  const r = spawnSync(Process.execPath, [ contractPath, 'check', statePath, framePath ],
                      { encoding: 'utf8' })

  if (r.error)
    fail('contract check spawn failed: ' + r.error.message)
  if (r.status !== 0)
    fail('contract check failed: ' + (r.stderr || r.stdout || '').trim())
}

function runCli(args, scriptText, env) {
  const r = spawnSync(Process.execPath, [ cliPath, ...args ], {
    input: scriptText,
    encoding: 'utf8',
    env,
    timeout: 20000,
  })

  if (r.error)
    fail('agent-cli spawn failed: ' + r.error.message)
  const lines = r.stdout.trim() == '' ? []
    : r.stdout.trim().split('\n').map(l => JSON.parse(l))

  return { status: r.status, signal: r.signal, stdout: r.stdout, stderr: r.stderr, lines }
}

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-runtime-demo-'))
  const runtime = Path.join(tempRoot, 'runtime')
  const work = Path.join(tempRoot, 'work')
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')
  const bin = Fs.existsSync(builtBin) ? builtBin : wrapper
  let proc = null

  try {
    Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
    Fs.chmodSync(runtime, 0o700)
    Fs.mkdirSync(work, { recursive: true })
    writeFile(Path.join(work, 'a.txt'), 'alpha\n')

    const serviceArgs = [
      '--service', 'socket',
      '--runtime-dir', runtime,
      '--work', work,
      '--context-id', 'ctx-agent-cli-runtime',
      '--role', 'command',
      '--subscribe-queue', '4',
    ]
    proc = spawn(bin, serviceArgs, { stdio: [ 'ignore', 'pipe', 'pipe' ], env: Process.env })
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

    check(token != '', 'service token is empty')
    check((Fs.statSync(runtime).mode & 0o777) === 0o700, 'runtime dir mode wrong')
    check((Fs.statSync(socketPath).mode & 0o777) === 0o600, 'socket mode wrong')
    check((Fs.statSync(tokenPath).mode & 0o777) === 0o600, 'token mode wrong')

    const outputs = []

    function record(label, res) {
      outputs.push({ label, text: res.stdout + '\n' + res.stderr })
      return res
    }

    function checkNoLeak(label, res, extraValues = []) {
      const text = res.stdout + '\n' + res.stderr
      const secrets = [ token, ...extraValues ]

      for (const secret of secrets) {
        if (secret == '')
          continue
        check(text.includes(secret) == false,
              label + ': token value leaked into CLI output: ' + text.slice(0, 300))
      }
    }

    function expectUsageError(label, args, env, substrings) {
      const res = record(label, runCli(args, '{"op":"hello"}\n', env))

      check(res.status === 2, label + ': exit want 2 got ' + res.status +
            ' stderr=' + res.stderr.slice(0, 300))
      check(res.stdout == '', label + ': usage error wrote stdout: ' + res.stdout.slice(0, 200))
      check(res.stderr.includes('usage: agent-cli.mjs'),
            label + ': usage text missing: ' + res.stderr.slice(0, 300))
      for (const s of substrings)
        check(res.stderr.includes(s), label + ': stderr missing "' + s + '": ' +
              res.stderr.slice(0, 400))
      checkNoLeak(label, res)
      return res
    }

    // 1. --runtime connects through DIR/context.sock + DIR/token with all
    // TRICH_AGENT_* env vars unset; edit/search/save over the socket.
    const baseEnv = cleanEnv()
    const headlessScript = [
      { op: 'hello' },
      { op: 'open', path: 'a.txt' },
      { op: 'key', keys: 'A->' },
      { op: 'type', text: 'beta\n' },
      { op: 'search', text: 'beta' },
      { op: 'key', keys: 'Enter' },
      { op: 'save' },
      { op: 'view' },
      { op: 'state' },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const headless = record('runtime headless', runCli([
      '--runtime', runtime, '--role', 'edit', '--session', 'ses_runtime_demo',
    ], headlessScript, baseEnv))

    check(headless.status === 0, 'runtime CLI exit want 0 got ' + headless.status +
          ' stderr=' + headless.stderr + ' out=' + headless.stdout.slice(0, 400))
    check(headless.stderr === '', 'unexpected runtime CLI stderr: ' + headless.stderr)
    check(headless.lines.length === 9, 'headless line count want 9 got ' + headless.lines.length)
    const hHello = headless.lines[ 0 ]

    check(hHello.ok === true && hHello.context.id === 'ctx-agent-cli-runtime' &&
          hHello.context.role === 'edit' && hHello.context.transport === 'socket' &&
          hHello.auth === 'token', 'runtime hello mismatch: ' + JSON.stringify(hHello))
    const hSave = headless.lines[ 6 ]
    const hState = headless.lines[ 8 ]

    check(hSave.ok === true && hSave.seq === 7 && hSave.view.echo === 'Saved' &&
          hSave.audit && hSave.audit.actor === 'agent:ses_runtime_demo',
          'runtime save/audit mismatch: ' + JSON.stringify(hSave).slice(0, 220))
    check(hState.ok === true && hState.seq === 7 && hState.view.buffer.text === 'alpha\nbeta\n',
          'runtime state mismatch')
    check(Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === 'alpha\nbeta\n',
          'saved workspace bytes mismatch')
    checkNoLeak('runtime headless', headless)
    const statePath = Path.join(tempRoot, 'runtime.state')
    const framePath = Path.join(tempRoot, 'runtime.frame')

    Fs.writeFileSync(statePath, hState.state, 'utf8')
    Fs.writeFileSync(framePath, hState.frame, 'utf8')
    runContractCheck(statePath, framePath)
    console.log('runtime-demo: PASS --runtime edit/search/save with TRICH_AGENT_* unset ' +
                '(contract ok, seq=7)')

    // 2. Alias --runtime-dir and env TRICH_AGENT_RUNTIME resolve the same layout.
    const alias = record('runtime alias', runCli([
      '--runtime-dir', runtime, '--role', 'edit',
    ], JSON.stringify({ op: 'hello' }) + '\n' + JSON.stringify({ op: 'view' }) + '\n', baseEnv))

    check(alias.status === 0, '--runtime-dir exit want 0 got ' + alias.status +
          ' stderr=' + alias.stderr)
    check(alias.stderr === '', 'unexpected alias stderr: ' + alias.stderr)
    check(alias.lines.length === 2 && alias.lines[ 0 ].ok === true &&
          alias.lines[ 0 ].context.transport === 'socket' &&
          alias.lines[ 1 ].ok === true && alias.lines[ 1 ].seq === 7,
          '--runtime-dir hello/view mismatch')
    checkNoLeak('runtime alias', alias)

    const envRuntime = record('runtime env', runCli([
      '--role', 'edit',
    ], JSON.stringify({ op: 'hello' }) + '\n' + JSON.stringify({ op: 'view' }) + '\n',
    cleanEnv({ TRICH_AGENT_RUNTIME: runtime })))

    check(envRuntime.status === 0, 'TRICH_AGENT_RUNTIME exit want 0 got ' + envRuntime.status +
          ' stderr=' + envRuntime.stderr)
    check(envRuntime.stderr === '', 'unexpected env runtime stderr: ' + envRuntime.stderr)
    check(envRuntime.lines.length === 2 && envRuntime.lines[ 0 ].ok === true &&
          envRuntime.lines[ 0 ].context.transport === 'socket' &&
          envRuntime.lines[ 1 ].ok === true && envRuntime.lines[ 1 ].seq === 7,
          'TRICH_AGENT_RUNTIME hello/view mismatch')
    checkNoLeak('runtime env', envRuntime)
    console.log('runtime-demo: PASS --runtime-dir alias and TRICH_AGENT_RUNTIME env')

    // 3. Wrong token content: hello rejected cleanly, service stays alive.
    const wrongToken = 'runtime-demo-not-the-token'
    const originalToken = token

    writeFile(tokenPath, wrongToken + '\n', 0o600)
    const wrong = record('runtime wrong token', runCli([
      '--runtime', runtime, '--role', 'edit',
    ], JSON.stringify({ op: 'hello' }) + '\n', baseEnv))

    check(wrong.status === 2, 'wrong token exit want 2 got ' + wrong.status)
    check(wrong.lines.length === 1 && wrong.lines[ 0 ].ok === false &&
          wrong.lines[ 0 ].code === 'auth_failed' &&
          wrong.lines[ 0 ].view === undefined,
          'wrong token response mismatch: ' + JSON.stringify(wrong.lines[ 0 ]))
    check(proc.exitCode == null, 'service died after wrong token')
    checkNoLeak('runtime wrong token', wrong, [ wrongToken ])
    writeFile(tokenPath, originalToken + '\n', 0o600)
    console.log('runtime-demo: PASS wrong token rejected/closed, service alive')

    // 4. Token-file safety checks (group/other perms, symlink/non-regular,
    // missing) and missing socket/runtime errors are usage errors (exit 2),
    // never print token values.
    Fs.chmodSync(tokenPath, 0o644)
    expectUsageError('runtime token mode', [ '--runtime', runtime ],
                     baseEnv, [ 'permissions must not allow group/other access', '0600' ])
    Fs.chmodSync(tokenPath, 0o600)

    const realTokenPath = Path.join(tempRoot, 'token.real')

    Fs.renameSync(tokenPath, realTokenPath)
    Fs.symlinkSync(realTokenPath, tokenPath)
    expectUsageError('runtime token symlink', [ '--runtime', runtime ],
                     baseEnv, [ 'not a regular file' ])
    Fs.unlinkSync(tokenPath)
    Fs.renameSync(realTokenPath, tokenPath)

    const missingTokenPath = Path.join(tempRoot, 'token.missing')

    Fs.renameSync(tokenPath, missingTokenPath)
    expectUsageError('runtime token missing', [ '--runtime', runtime ],
                     baseEnv, [ 'runtime token file not found', tokenPath ])
    Fs.renameSync(missingTokenPath, tokenPath)

    const missingSocketPath = Path.join(tempRoot, 'context.sock.missing')

    Fs.renameSync(socketPath, missingSocketPath)
    expectUsageError('runtime socket missing', [ '--runtime', runtime ],
                     baseEnv, [ 'runtime socket not found', socketPath ])
    Fs.renameSync(missingSocketPath, socketPath)

    expectUsageError('runtime dir missing', [ '--runtime', Path.join(tempRoot, 'no-such-runtime') ],
                     baseEnv, [ 'runtime directory not found' ])
    expectUsageError('runtime path not dir', [ '--runtime', Path.join(work, 'a.txt') ],
                     baseEnv, [ 'runtime path is not a directory' ])

    // Restored layout still works after safety-check probes.
    const afterSafety = record('runtime after safety', runCli([
      '--runtime', runtime, '--role', 'edit',
    ], JSON.stringify({ op: 'hello' }) + '\n', baseEnv))

    check(afterSafety.status === 0 && afterSafety.lines[ 0 ].ok === true &&
          afterSafety.lines[ 0 ].context.transport === 'socket',
          'runtime did not recover after safety probes: ' + afterSafety.stderr)
    checkNoLeak('runtime after safety', afterSafety)
    console.log('runtime-demo: PASS token/socket/runtime safety errors and recovery')

    // 5. Conflicting/ambiguous combinations are rejected clearly, and secret
    // values from option/env tokens never leak.
    const secretToken = 'runtime-demo-secret-token-value'
    const secretEnvToken = 'runtime-demo-secret-env-token-value'
    const conflictCases = [
      {
        label: 'conflict socket flag',
        args: [ '--runtime', runtime, '--socket', socketPath ],
        env: baseEnv,
        subs: [ '--runtime cannot be combined with --socket' ],
      },
      {
        label: 'conflict token-file flag',
        args: [ '--runtime', runtime, '--token-file', tokenPath ],
        env: baseEnv,
        subs: [ '--runtime cannot be combined with --token-file' ],
      },
      {
        label: 'conflict token-env flag',
        args: [ '--runtime', runtime, '--token-env', 'RUNTIME_DEMO_TOKEN' ],
        env: cleanEnv({ RUNTIME_DEMO_TOKEN: secretEnvToken }),
        subs: [ '--runtime cannot be combined with --token-env' ],
      },
      {
        label: 'conflict TRICH_AGENT_TOKEN value',
        args: [ '--runtime', runtime ],
        env: cleanEnv({ TRICH_AGENT_TOKEN: secretToken }),
        subs: [ '--runtime cannot be combined with TRICH_AGENT_TOKEN' ],
      },
      {
        label: 'conflict TRICH_AGENT_SOCKET env',
        args: [ '--runtime', runtime ],
        env: cleanEnv({ TRICH_AGENT_SOCKET: socketPath }),
        subs: [ '--runtime cannot be combined with TRICH_AGENT_SOCKET' ],
      },
      {
        label: 'conflict TRICH_AGENT_TOKEN_FILE env',
        args: [ '--runtime', runtime ],
        env: cleanEnv({ TRICH_AGENT_TOKEN_FILE: tokenPath }),
        subs: [ '--runtime cannot be combined with TRICH_AGENT_TOKEN_FILE' ],
      },
      {
        label: 'conflict --work stdio-only',
        args: [ '--runtime', runtime, '--work', work ],
        env: baseEnv,
        subs: [ '--runtime cannot be combined with --work' ],
      },
    ]

    for (const c of conflictCases) {
      const res = expectUsageError(c.label, c.args, c.env, c.subs)

      checkNoLeak(c.label, res, [ secretToken, secretEnvToken ])
      check(res.stderr.includes(secretToken) == false &&
            res.stderr.includes(secretEnvToken) == false,
            c.label + ': secret value leaked')
    }
    console.log('runtime-demo: PASS conflicting option/env combinations rejected without leaks')

    // 6. Command role lifecycle status + explicit quit; service exits 0,
    // socket/token cleaned up, token absent from all CLI/service output.
    const cmdScript = [
      { op: 'hello' },
      { op: 'raw', request: { op: 'lifecycle', action: 'status' } },
      { op: 'raw', request: { op: 'quit' } },
    ].map(c => JSON.stringify(c)).join('\n') + '\n'
    const cmd = record('runtime command', runCli([
      '--runtime', runtime, '--role', 'command',
    ], cmdScript, baseEnv))

    check(cmd.status === 0, 'command CLI exit want 0 got ' + cmd.status +
          ' stderr=' + cmd.stderr + ' out=' + cmd.stdout.slice(0, 300))
    check(cmd.lines.length === 3 && cmd.lines[ 0 ].ok === true &&
          cmd.lines[ 0 ].context.role === 'command' &&
          cmd.lines[ 1 ].ok === true && cmd.lines[ 1 ].lifecycle === 'running' &&
          cmd.lines[ 1 ].seq === 7 &&
          cmd.lines[ 2 ].ok === true && cmd.lines[ 2 ].quitting === true,
          'command lifecycle/quit mismatch: ' + JSON.stringify(cmd.lines).slice(0, 500))
    checkNoLeak('runtime command', cmd)

    const exit = await exitPromise

    check(exit.code === 0, 'service exit code want 0 got ' + exit.code + ' stderr=' + serviceErr)
    check(Fs.existsSync(socketPath) == false, 'socket not cleaned after quit')
    check(Fs.existsSync(tokenPath) == false, 'auto token not cleaned after quit')
    for (const secret of [ token, wrongToken, secretToken, secretEnvToken ]) {
      if (secret == '')
        continue
      check(serviceOut.includes(secret) == false &&
            serviceErr.includes(secret) == false,
            'token/secret leaked into service output')
      for (const out of outputs)
        check(out.text.includes(secret) == false,
              'token/secret leaked into ' + out.label + ' output')
    }
    console.log('runtime-demo: PASS command lifecycle status + explicit quit cleanup')
    console.log('agent-cli runtime demo: PASS')
  }
  finally {
    if (proc && proc.exitCode == null)
      proc.kill('SIGKILL')
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('agent-cli runtime demo: FAIL ' + String(err && err.stack || err))
  Process.exit(1)
}
