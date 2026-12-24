#!/usr/bin/env node

// Optional real-server LSP smoke (todo 069), NOT part of the default headless
// test gate. Uses the locally provisioned clangd (`/usr/bin/clangd`, Debian
// clangd 14.0.6 here) through the same service/profile config path as the mock
// fixture:
//
//   make -C logic-go build
//   node logic-go/lsp-real-smoke.mjs
//
// The equivalent explicit config is a trich-init/v1 profile with
// options["symbols.lsp"] = {enabled:true, servers:[{id:"clangd",
// languages:["c"], command:"/usr/bin/clangd", args:["--log=error"],
// roots:["root-0"], init_timeout_ms:8000, request_timeout_ms:5000,
// idle_stop_ms:60000}]} passed as --profile-config FILE to a v1 service.

import { spawn } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const clangd = Process.argv[3] || '/usr/bin/clangd'

function fail(message) {
  throw new Error(message)
}
function check(cond, message) {
  if (!cond)
    fail(message)
}

if (!Fs.existsSync(clangd)) {
  console.error('lsp-real-smoke: SKIP clangd not present at ' + clangd)
  Process.exit(2)
}
if (!Fs.existsSync(binary)) {
  console.error('lsp-real-smoke: missing service binary ' + binary + ' (run make -C logic-go build)')
  Process.exit(2)
}

const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const root = Fs.mkdtempSync(Path.join(base, 'trich-lsp-real-smoke-'))

async function main() {
  const work = Path.join(root, 'work')
  const runtime = Path.join(root, 'runtime')
  const token = 'tok-lsp-real-smoke'

  Fs.mkdirSync(Path.join(work, 'src'), { recursive: true })
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.writeFileSync(Path.join(work, 'src', 'target.c'), 'int clangd_target(int x) {\n  return x + 1;\n}\n')
  Fs.writeFileSync(Path.join(work, 'src', 'main.c'), 'int clangd_target(int);\nint main(void) {\n  return clangd_target(2);\n}\n')
  Fs.writeFileSync(Path.join(runtime, 'token'), token + '\n', { mode: 0o600 })
  const profile = Path.join(root, 'profile.json')

  Fs.writeFileSync(profile, JSON.stringify({
    schema: 'trich-init/v1', profile: 'clangd', options: {
      'symbols.lsp': {
        enabled: true,
        servers: [ {
          id: 'clangd',
          languages: [ 'c' ],
          command: clangd,
          args: [ '--log=error' ],
          roots: [ 'root-0' ],
          init_timeout_ms: 8000,
          request_timeout_ms: 5000,
          idle_stop_ms: 60000,
        } ],
      },
    }, commands: [], bindings: [], places: [], roots: [], warnings: [],
  }))
  const proc = spawn(binary, [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--context-id', 'lsp-real-smoke',
    '--token-file', Path.join(runtime, 'token'), '--profile-config', profile,
    '--dir-watch-interval', '0', '--file-watch-interval', '0',
  ], { stdio: [ 'pipe', 'pipe', 'pipe' ] })
  let buffer = ''
  let stderr = ''
  const waiters = new Map()
  let n = 0
  const exited = new Promise(resolve => proc.on('close', resolve))

  proc.stdout.on('data', d => {
    buffer += d
    for (;;) {
      const i = buffer.indexOf('\n')

      if (i < 0)
        break
      const line = buffer.slice(0, i)

      buffer = buffer.slice(i + 1)
      const value = JSON.parse(line)

      if (value && value.type === 'response' && waiters.has(value.id)) {
        waiters.get(value.id)(value)
        waiters.delete(value.id)
      }
    }
  })
  proc.stderr.setEncoding('utf8')
  proc.stderr.on('data', c => { stderr += c })
  const req = (obj, ms = 15000) => new Promise((resolve, reject) => {
    const id = obj.id || 'r' + (++n)

    obj.id = id
    const timer = setTimeout(() => {
      waiters.delete(id)
      reject(new Error('timeout waiting for response id=' + id))
    }, ms)

    waiters.set(id, value => {
      clearTimeout(timer)
      resolve(value)
    })
    proc.stdin.write(JSON.stringify(obj) + '\n')
  })
  try {
    const hello = await req({
      v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
      protocol_version: 1, role: 'command', token,
    })

    check(hello.ok === true && hello.capabilities.includes('symbol-lsp'),
          'hello missing symbol-lsp: ' + JSON.stringify(hello).slice(0, 200))
    const open = await req({ id: 'open', op: 'open-file', path: 'src/main.c', line: 3, col: 10 })

    check(open.ok === true, 'open-file failed')
    const t0 = Number(Process.hrtime.bigint() / 1000000n)
    const def = await req({ id: 'def', op: 'definition', timeout_ms: 12000 }, 15000)
    const wall = Number(Process.hrtime.bigint() / 1000000n) - t0

    check(def.ok === true && def.status === 'ok' &&
          def.providers[0].id === 'lsp' && def.providers[0].state === 'used' &&
          Array.isArray(def.candidates) && def.candidates.length > 0 &&
          def.candidates.some(c => c.provider === 'lsp' && c.name === 'clangd_target' &&
                                   (c.path === 'src/target.c' || c.path === 'src/main.c')),
          'clangd definition failed: ' + JSON.stringify(def).slice(0, 300))
    const quit = await req({ id: 'quit', op: 'quit' })

    check(quit.ok === true, 'quit failed')
    await exited
    console.log('lsp-real-smoke: PASS clangd=' + clangd +
      ' definition_ms=' + wall + ' candidates=' + def.candidates.length +
      ' provider=' + def.providers[0].state + '/' + def.providers[0].reason)
    check(!stderr.includes(token) && !stderr.includes(root), 'service stderr leaked token/root path')
  }
  finally {
    try { proc.kill('SIGKILL') } catch {}
  }
}

main().then(() => {
  Fs.rmSync(root, { recursive: true, force: true })
}).catch(err => {
  try {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  catch {}
  console.error('lsp-real-smoke: FAIL ' + (err && err.message ? err.message : err))
  Process.exit(1)
})
