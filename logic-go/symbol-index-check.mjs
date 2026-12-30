#!/usr/bin/env node

// Live syntactic symbol index provider check (todo 067): multi-root C/Go/JS/
// Python index definitions/references/workspace-symbol, unsaved overlays,
// external create/modify/delete/rename, cache warm/corruption, TAGS fallback,
// role denial/path attempts, cancel/timeout, and cold/warm/incremental perf
// against the built Go service.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

function fail(message) {
  throw new Error(message)
}
function check(cond, message) {
  if (!cond)
    fail(message)
}

class ServiceClient {
  constructor(args, env) {
    this.waiters = new Map()
    this.buffer = Buffer.alloc(0)
    this.nextId = 0
    this.stderr = ''
    this.stdoutText = ''
    this.closed = false
    this.exitInfo = null
    this.proc = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ], env: { ...Process.env, ...(env || {}) } })
    this.proc.stdout.on('data', chunk => {
      const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)
      const text = buf.toString('utf8')

      this.stdoutText += text
      this.buffer = Buffer.concat([ this.buffer, buf ])
      for (;;) {
        const nl = this.buffer.indexOf(10)

        if (nl < 0)
          break
        const line = this.buffer.subarray(0, nl).toString('utf8')

        this.buffer = this.buffer.subarray(nl + 1)
        let value

        try {
          value = JSON.parse(line)
        }
        catch {
          fail('service emitted non-JSON line: ' + line.slice(0, 200))
        }
        if (value && value.type === 'response' && this.waiters.has(value.id)) {
          const resolve = this.waiters.get(value.id)

          this.waiters.delete(value.id)
          resolve(value)
        }
      }
    })
    this.proc.stderr.setEncoding('utf8')
    this.proc.stderr.on('data', c => { this.stderr += c })
    this.proc.stdin.on('error', () => {})
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.closed = true
        this.exitInfo = { code, signal }
        for (const [ id, resolve ] of this.waiters) {
          this.waiters.delete(id)
          resolve({ v: 1, type: 'response', id, ok: false, code: 'closed', error: 'service closed' })
        }
        resolve(this.exitInfo)
      })
    })
  }

  request(obj, timeoutMs = 10000) {
    const id = obj.id === undefined ? 'r' + (++this.nextId) : obj.id

    obj.id = id
    if (this.closed)
      fail('request on closed service: ' + obj.op)
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.waiters.delete(id)
        reject(new Error('timeout waiting for response id=' + id + ' op=' + obj.op))
      }, timeoutMs)

      this.waiters.set(id, res => {
        clearTimeout(timer)
        resolve(res)
      })
      this.proc.stdin.write(JSON.stringify(obj) + '\n')
    })
  }

  send(obj) {
    const id = obj.id === undefined ? 'r' + (++this.nextId) : obj.id

    obj.id = id
    this.proc.stdin.write(JSON.stringify(obj) + '\n')
    return id
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer
    const info = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('timeout waiting for service exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return info
  }

  kill() {
    if (!this.exitInfo)
      this.proc.kill('SIGKILL')
  }
}

function tempRoot() {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-symbol-index-check-'))
}

function writeFile(path, text) {
  Fs.mkdirSync(Path.dirname(path), { recursive: true })
  Fs.writeFileSync(path, text, 'utf8')
}

function copyDir(src, dst) {
  Fs.mkdirSync(dst, { recursive: true })
  for (const de of Fs.readdirSync(src, { withFileTypes: true })) {
    const s = Path.join(src, de.name)
    const d = Path.join(dst, de.name)

    if (de.isDirectory())
      copyDir(s, d)
    else
      Fs.copyFileSync(s, d)
  }
}

function helloReq(token, role = 'command') {
  return {
    v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role, token,
  }
}

function startService(root, work, profilePath, role, contextID, extraArgs, env) {
  const runtime = Path.join(root, 'runtime-' + contextID)
  const tokenPath = Path.join(runtime, 'token')
  const token = 'tok-index-' + contextID + '-' + Process.pid + '-' + Date.now()
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', role,
    '--context-id', contextID, '--dir-watch-interval', '0',
    '--token-file', tokenPath,
  ]

  if (profilePath)
    args.push('--profile-config', profilePath)
  if (extraArgs)
    args.push(...extraArgs)
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.writeFileSync(tokenPath, token + '\n', { mode: 0o600 })
  const client = new ServiceClient(args, env)

  return { client, token }
}

function noAbs(response, roots, label) {
  const text = JSON.stringify(response)

  for (const root of roots) {
    check(!text.includes(root), label + ': leaked absolute root path')
  }
}

function providerState(r, id) {
  const p = (r.providers || []).find(x => x.id === id)

  return p ? p.state + '/' + p.reason : 'missing'
}

function median(values) {
  const arr = values.slice().sort((a, b) => a - b)
  const mid = Math.floor(arr.length / 2)

  return arr.length % 2 ? arr[mid] : (arr[mid - 1] + arr[mid]) / 2
}

async function quitCleanly(client, label) {
  const q = await client.request({ id: 'quit-' + label, op: 'quit' })

  check(q.ok === true, label + ': quit failed')
  const ex = await client.waitExit()

  check(ex.code === 0, label + ': exit code ' + JSON.stringify(ex))
}

async function main() {
  const root = tempRoot()
  const fixture = Path.join(logicDir, 'fixtures', 'symbols', 'gvmd-gvm-libs')
  const work = Path.join(root, 'gvmd')
  const gvmLibs = Path.join(root, 'gvm-libs')
  const profilePath = Path.join(root, 'profile.json')
  const cacheDir = Path.join(root, 'cache')
  let client = null
  let roClient = null
  let perfClient = null
  let perfClient2 = null

  try {
    copyDir(Path.join(fixture, 'gvmd'), work)
    copyDir(Path.join(fixture, 'gvm-libs'), gvmLibs)
    writeFile(profilePath, JSON.stringify({
      schema: 'trich-init/v1', profile: 'Symbols',
      options: {}, commands: [], bindings: [], places: [],
      roots: [ gvmLibs ], warnings: [],
    }))

    const started = startService(root, work, profilePath, 'command', 'ctx-index-check', [ '--file-watch-interval', '100' ], { XDG_CACHE_HOME: cacheDir })
    client = started.client
    const token = started.token
    const h = await client.request(helloReq(token))

    check(h.ok === true, 'hello failed: ' + JSON.stringify(h))

    // 1. Multi-root gvmd+gvm-libs via live index (definitions/hover/refs/workspace).
    {
      const r = await client.request({ op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c' })

      check(r.ok === true && r.status === 'ok' && r.candidates.length === 2,
            'symbols-multiroot index foo query failed: ' + JSON.stringify(r).slice(0, 300))
      const def = r.candidates.find(c => c.path === '../gvm-libs/src/foo.c')
      const decl = r.candidates.find(c => c.path === '../gvm-libs/include/gvm/base/foo.h')

      check(def && decl && r.candidates[0].path === '../gvm-libs/src/foo.c',
            'symbols-multiroot index foo ranking failed')
      check(def.provider === 'index' && def.provider_detail === 'index:c' &&
            def.role === 'definition' && def.root_id === 'root-1' && def.root_path === '../gvm-libs' &&
            def.root_rel_path === 'src/foo.c', 'symbols-multiroot index foo metadata')
      check(r.index_revision >= 1 && providerState(r, 'index') === 'used/ok' &&
            providerState(r, 'tags') === 'skipped/higher_tier',
            'symbols-multiroot index provider states')
      noAbs(r, [ root ], 'index foo')
      const dup = await client.request({ op: 'definition', base: 'workspace', symbol: 'dup_fn', path: 'src/main.c' })

      check(dup.ok === true && dup.status === 'ok' && dup.candidates.length >= 2 &&
            dup.candidates[0].path === 'src/local.c', 'symbols-multiroot index dup_fn failed')
      check(dup.candidates.some(c => c.path === '../gvm-libs/src/dup.c'),
            'symbols-multiroot index cross-root duplicate missing')
      const cb = await client.request({ op: 'definition', base: 'workspace', symbol: 'gvmd_callback', path: '../gvm-libs/src/callback.c' })

      check(cb.ok === true && cb.candidates[0].path === 'src/callback.c' &&
            cb.candidates[0].root_id === 'root-0', 'symbols-multiroot index cross-root include')
      noAbs(cb, [ root ], 'index callback')
      const provs = r.providers.map(p => p.id)

      check(provs.join(',') === 'lsp,index,tags,fallback', 'symbols-multiroot provider order')
      console.log('symbol-index-check: PASS symbols-multiroot-gvmd-gvm-libs')
    }

    // 1b. Omnisearch handoff fixture contract: deterministic normalized
    // workspace-symbol candidates match the committed expected snapshot.
    {
      const expectedPath = Path.join(fixture, 'expected-workspace-symbols.json')
      const expected = JSON.parse(Fs.readFileSync(expectedPath, 'utf8'))
      const norm = (value) => {
        if (Array.isArray(value))
          return value.map(norm)
        if (value && typeof value === 'object') {
          const out = {}
          for (const key of Object.keys(value).sort())
            out[key] = norm(value[key])
          return out
        }
        return value
      }
      for (const eq of expected.queries) {
        const ws = await client.request({ id: 'omni-' + eq.query, op: 'workspace-symbol', query: eq.query, limit: 50 })

        check(ws.ok === true && ws.status === eq.status,
              'omnisearch fixture query ' + eq.query + ' status: ' + JSON.stringify(ws).slice(0, 300))
        check(!Object.prototype.hasOwnProperty.call(ws, 'query'),
              'omnisearch fixture query echoed: ' + eq.query)
        const gotCands = ws.candidates.map(c => norm(c))
        const wantCands = norm(eq.candidates)

        check(JSON.stringify(gotCands) === JSON.stringify(wantCands),
              'omnisearch fixture snapshot mismatch for ' + eq.query +
              '\nGOT ' + JSON.stringify(gotCands).slice(0, 1200) +
              '\nWANT ' + JSON.stringify(wantCands).slice(0, 1200))
        noAbs(ws, [ root ], 'omnisearch fixture ' + eq.query)
      }
      console.log('symbol-index-check: PASS symbols-omnisearch-fixture')
    }

    // 2. Unsaved buffer overlay + revert/close + references/workspace.
    {
      await client.request({ op: 'open-file', base: 'workspace', path: '../gvm-libs/src/foo.c', line: 1, col: 1 })
      const before = await client.request({ op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c' })

      let r = await client.request({ op: 'apply', event: [ 'command', 'set-point', '0' ] })

      check(r.ok === true, 'symbols-unsaved set-point failed')
      r = await client.request({ op: 'apply', event: [ 'type', '// unsaved line\n' ] })
      check(r.ok === true, 'symbols-unsaved insert failed: ' + JSON.stringify(r).slice(0, 200))
      const unsaved = await client.request({ op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c' })
      const udef = unsaved.candidates.find(c => c.path === '../gvm-libs/src/foo.c')

      check(udef && udef.line === 2 && udef.buffer === true,
            'symbols-unsaved definition did not move into overlay: ' + JSON.stringify(udef))
      check(unsaved.index_revision > before.index_revision,
            'symbols-unsaved index_revision did not advance')
      check(Fs.readFileSync(Path.join(gvmLibs, 'src', 'foo.c'), 'utf8').startsWith('int foo'),
            'symbols-unsaved query modified disk')
      const sap = await client.request({ op: 'open-file', base: 'workspace', path: 'src/main.c', line: 4, col: 3 })

      check(sap.ok === true, 'open main failed')
      const occ = await client.request({ op: 'symbol-at-point' })

      check(occ.ok === true && occ.word === 'foo' && occ.candidates.length > 0 &&
            occ.occurrence && occ.occurrence.kind === 'reference' && occ.occurrence.scope === 'use',
            'symbols-unsaved symbol-at-point occurrence: ' + JSON.stringify(occ).slice(0, 300))
      const focus = await client.request({ op: 'open-file', base: 'workspace', path: '../gvm-libs/src/foo.c', line: 1, col: 1 })

      check(focus.ok === true, 'symbols-unsaved refocus failed')
      let rv = await client.request({ op: 'revert-buffer' })

      check(rv.ok === true, 'symbols-unsaved revert failed: ' + JSON.stringify(rv).slice(0, 200))
      const reverted = await client.request({ op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c' })
      const rdef = reverted.candidates.find(c => c.path === '../gvm-libs/src/foo.c')

      check(rdef && rdef.line === 1, 'symbols-unsaved revert did not restore disk symbol: ' + JSON.stringify(rdef))
      const cl = await client.request({ op: 'close-buffer' })

      check(cl.ok === true, 'symbols-unsaved close failed')
      const closed = await client.request({ op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c' })
      const cdef = closed.candidates.find(c => c.path === '../gvm-libs/src/foo.c')

      check(cdef && cdef.line === 1 && cdef.buffer === false, 'symbols-unsaved close disk symbol')
      console.log('symbol-index-check: PASS symbols-unsaved-buffer')
    }
    {
      const refs = await client.request({ op: 'references', base: 'workspace', symbol: 'foo', path: 'src/main.c' })

      check(refs.ok === true && refs.status === 'ok' && refs.candidates.length === 1 &&
            refs.candidates[0].path === 'src/main.c' && refs.candidates[0].role === 'reference' &&
            refs.candidates[0].line === 4 && refs.reference_count === 1 &&
            typeof refs.files_scanned === 'number' && typeof refs.bytes_scanned === 'number',
            'symbols-references foo failed: ' + JSON.stringify(refs).slice(0, 300))
      const refsDecl = await client.request({
        op: 'references', base: 'workspace', symbol: 'foo', path: 'src/main.c', include_declaration: true,
      })

      check(refsDecl.ok === true && refsDecl.candidates.length >= 3 &&
            refsDecl.candidates.some(c => c.role === 'reference') &&
            refsDecl.candidates.some(c => c.role === 'definition'),
            'symbols-references include_declaration failed')
      const ws = await client.request({ op: 'workspace-symbol', query: 'foo' })

      check(ws.ok === true && ws.status === 'ok' && ws.candidates.length >= 2 &&
            ws.candidates.some(c => c.provider === 'index' && c.name === 'foo'),
            'symbols-references workspace-symbol failed: ' + JSON.stringify(ws).slice(0, 300))
      check(!Object.prototype.hasOwnProperty.call(ws, 'query'), 'workspace-symbol echoed query')
      noAbs(ws, [ root ], 'workspace-symbol')
      const wsf = await client.request({
        op: 'workspace-symbol', query: 'foo', kind: 'function', root_id: 'root-1',
        limit: 1,
      })

      check(wsf.ok === true && wsf.candidates.length === 1 &&
            wsf.candidates[0].root_id === 'root-1' && wsf.candidates[0].kind === 'function' &&
            wsf.truncated === true, 'workspace-symbol filters/limits failed: ' + JSON.stringify(wsf).slice(0, 600))
      const bad = await client.request({
        op: 'workspace-symbol', query: 'foo', path: 'src/main.c',
      })

      check(bad.ok === false && bad.code === 'invalid_request' && !JSON.stringify(bad).includes('foo'),
            'workspace-symbol position-field rejection/no-echo failed')
      const badRoot = await client.request({
        op: 'workspace-symbol', query: 'foo', root_id: 'root-99',
      })

      check(badRoot.ok === false && badRoot.code === 'invalid_request', 'workspace-symbol root rejection')
      console.log('symbol-index-check: PASS symbols-references-workspace')
    }

    // 3. External watcher/incremental create/modify/rename/delete + skip rules.
    {
      writeFile(Path.join(work, 'src', 'extra.c'), 'int extra_fn(void) {\n  return 0;\n}\n')
      let r = await client.request({ op: 'definition', base: 'workspace', symbol: 'extra_fn', path: 'src/main.c' })

      check(r.ok === true && r.status === 'ok' &&
            r.candidates.some(c => c.path === 'src/extra.c' && c.line === 1),
            'index external create failed: ' + JSON.stringify(r).slice(0, 300))
      const rev1 = r.index_revision
      writeFile(Path.join(work, 'src', 'extra.c'), '// moved\nint extra_fn(void) {\n  return 0;\n}\n')
      r = await client.request({ op: 'definition', base: 'workspace', symbol: 'extra_fn', path: 'src/main.c' })

      check(r.ok === true && r.candidates[0].path === 'src/extra.c' && r.candidates[0].line === 2 &&
            r.index_revision > rev1, 'index external modify failed')
      Fs.renameSync(Path.join(work, 'src', 'extra.c'), Path.join(work, 'src', 'renamed.c'))
      r = await client.request({ op: 'definition', base: 'workspace', symbol: 'extra_fn', path: 'src/main.c' })

      check(r.candidates.length === 1 && r.candidates[0].path === 'src/renamed.c',
            'index external rename failed: ' + JSON.stringify(r.candidates))
      Fs.rmSync(Path.join(work, 'src', 'renamed.c'))
      r = await client.request({ op: 'definition', base: 'workspace', symbol: 'extra_fn', path: 'src/main.c' })

      check(r.candidates.length === 0 && r.status === 'no_result', 'index external delete failed')
      // Unmodified open buffer refreshes from disk.
      await client.request({ op: 'open-file', base: 'workspace', path: '../gvm-libs/src/dup.c', line: 1, col: 1 })
      writeFile(Path.join(gvmLibs, 'src', 'dup.c'), '// disk line\nint dup_fn(int x) {\n  return x;\n}\n')
      r = await client.request({ op: 'definition', base: 'workspace', symbol: 'dup_fn', path: 'src/main.c' })
      const dep = r.candidates.find(c => c.path === '../gvm-libs/src/dup.c')

      check(dep && dep.line === 2 && dep.buffer === false,
            'unmodified open buffer did not refresh from disk: ' + JSON.stringify(dep))
      await client.request({ op: 'close-buffer' })
      // Skip rules: vendor/binary/large files are not indexed.
      writeFile(Path.join(work, 'vendor', 'vendored.c'), 'int vendored_fn(void) { return 0; }\n')
      writeFile(Path.join(work, 'src', 'blob.c'), 'int blob_fn(void) {\u0000 return 0; }\n')
      writeFile(Path.join(work, 'src', 'large.c'), 'int large_fn(void) { return 0; }\n' + 'x'.repeat(4 * 1024 * 1024 + 32))
      r = await client.request({ op: 'workspace-symbol', query: 'vendored_fn' })
      check(r.ok === true && r.candidates.length === 0, 'vendor skip failed')
      r = await client.request({ op: 'workspace-symbol', query: 'blob_fn' })
      check(r.ok === true && r.candidates.length === 0, 'binary skip failed')
      r = await client.request({ op: 'workspace-symbol', query: 'large_fn' })
      check(r.ok === true && r.candidates.length === 0, 'large skip failed')
      console.log('symbol-index-check: PASS symbols-index-incremental-watcher')
    }

    // 4. TAGS fallback for unsupported language (fresh service, index_revision 0).
    {
      const rsWork = Path.join(root, 'rs-work')

      writeFile(Path.join(rsWork, 'src', 'a.rs'), 'fn rust_helper() {}\n')
      writeFile(Path.join(rsWork, 'TAGS.mjs'), 'export let tags = [\n' +
        '{"name":"rust_helper","path":"src/a.rs","pattern":"/rust_helper/","kind":"function","line":1,"col":4}\n]\n')
      writeFile(Path.join(rsWork, 'use.rs'), 'rust_helper\n')
      const rsStarted = startService(root, rsWork, null, 'command', 'ctx-index-rs')
      const rs = rsStarted.client

      try {
        const rh = await rs.request(helloReq(rsStarted.token))

        check(rh.ok === true, 'rs hello failed')
        await rs.request({ op: 'open-file', base: 'workspace', path: 'use.rs', line: 1, col: 1 })
        const r = await rs.request({ op: 'goto-definition' })

        check(r.ok === true && r.provider === 'tags' && r.path === 'src/a.rs' &&
              r.index_revision === 0 &&
              providerState(r, 'index') === 'unsupported/language' &&
              providerState(r, 'tags') === 'used/ok',
              'symbols-tags-fallback legacy goto failed: ' + JSON.stringify(r).slice(0, 300))
        const ws = await rs.request({ op: 'workspace-symbol', query: 'rust_helper' })

        check(ws.ok === true && ws.candidates.length >= 1 &&
              ws.providers.find(p => p.id === 'tags').state === 'used',
              'symbols-tags-fallback workspace-symbol failed')
      }
      finally {
        await quitCleanly(rs, 'rs')
      }
      console.log('symbol-index-check: PASS symbols-tags-stale-index')
      console.log('symbol-index-check: PASS symbols-tags-fallback')
    }

    // 5. Outside-root attempts + security/role denial + no secret leaks.
    {
      const outside = Path.join(root, 'outside')
      const secret = 'SYMBOL_SECRET_067'

      writeFile(Path.join(outside, 'ext.c'), 'int ext_fn(void) {\n  return 0; // ' + secret + '\n}\n')
      let r = await client.request({ op: 'open-file', base: 'workspace', path: '../outside/ext.c', line: 1, col: 5 })

      check(r.ok === true, 'outside open attempt failed: ' + JSON.stringify(r).slice(0, 200))
      const sap = await client.request({ op: 'symbol-at-point' })

      check(sap.ok === true && sap.word === 'ext_fn' && sap.status === 'ok' &&
            sap.candidates[0].path === '../outside/ext.c' && sap.candidates[0].buffer === true,
            'outside overlay symbol-at-point failed: ' + JSON.stringify(sap).slice(0, 300))
      check(!JSON.stringify(sap).includes(secret), 'outside secret leaked')
      await client.request({ op: 'close-buffer' })
      r = await client.request({ op: 'definition', base: 'workspace', symbol: 'SECRET_SYMBOL_067!' })
      check(r.ok === false && r.code === 'invalid_request' && !JSON.stringify(r).includes('SECRET_SYMBOL'),
            'invalid symbol echoed')
      r = await client.request({ op: 'definition', base: 'workspace', symbol: 'foo', path: 'bad\u0000SECRET_PATH' })
      check(r.ok === false && r.code === 'invalid_path' && !JSON.stringify(r).includes('SECRET_PATH'),
            'invalid path echoed')
      // Read-only denial for every symbol op (no query_id/seq mutation).
      const roStarted = startService(root, work, profilePath, 'read-only', 'ctx-index-ro')

      roClient = roStarted.client
      const roH = await roClient.request(helloReq(roStarted.token, 'read-only'))

      check(roH.ok === true, 'ro hello failed')
      const seq0 = (await roClient.request({ id: 'ro-seq', op: 'state' })).seq

      for (const op of [ 'symbol-at-point', 'definition', 'references', 'workspace-symbol', 'symbol-cancel', 'goto-definition' ]) {
        const req = { id: 'ro-' + op, op }

        if (op === 'definition' || op === 'references')
          req.symbol = 'foo'
        if (op === 'workspace-symbol')
          req.query = 'foo'
        const d = await roClient.request(req)

        check(d.ok === false && d.code === 'capability_denied' && d.role === 'read-only' && d.op === op &&
              d.query_id === undefined, 'read-only denial ' + op + ': ' + JSON.stringify(d))
      }
      const seq1 = (await roClient.request({ id: 'ro-seq2', op: 'state' })).seq

      check(seq0 === seq1, 'read-only symbol ops mutated seq')
      check(!roClient.stdoutText.includes(roStarted.token) && !roClient.stderr.includes(roStarted.token),
            'read-only token leaked')
      roClient.kill()
      roClient = null
      console.log('symbol-index-check: PASS symbols-security-role')
      console.log('symbol-index-check: PASS symbols-legacy-goto-index')
    }

    // 6. Perf fixture: cold build, warm queries, references/workspace, incremental update.
    {
      const perfWork = Path.join(root, 'perf')
      const fileCount = 500
      const dirs = 10

      for (let i = 0; i < fileCount; i++) {
        const d = i % dirs
        let text = `#include "common.h"\nint fn_${i}(int x) {\n`
        if (i > 0)
          text += `  return fn_${i - 1}(x);\n`
        else
          text += '  return x;\n'
        text += '}\n'
        writeFile(Path.join(perfWork, 'src', `d${d}`, `f${i}.c`), text)
      }
      writeFile(Path.join(perfWork, 'include', 'common.h'), 'int fn_0(int x);\n')
      const perfCacheDir = Path.join(root, 'cache-perf')
      const pStarted = startService(root, perfWork, null, 'command', 'ctx-index-perf', [], { XDG_CACHE_HOME: perfCacheDir })

      perfClient = pStarted.client
      const ph = await perfClient.request(helloReq(pStarted.token))

      check(ph.ok === true, 'perf hello failed')
      const cold0 = Date.now()
      const cold = await perfClient.request({
        id: 'perf-cold', op: 'definition', base: 'workspace', symbol: `fn_${fileCount - 1}`, path: 'src/d0/f0.c',
      }, 15000)
      const coldWall = Date.now() - cold0

      check(cold.ok === true && cold.status === 'ok' &&
            cold.candidates[0].path === `src/d${(fileCount - 1) % dirs}/f${fileCount - 1}.c`,
            'perf cold query failed')
      const defTimes = []

      for (let i = 0; i < 20; i++) {
        const t0 = Date.now()
        const w = await perfClient.request({
          id: 'perf-def-' + i, op: 'definition', base: 'workspace', symbol: `fn_${fileCount - 1}`, path: 'src/d0/f0.c',
        }, 10000)

        check(w.ok === true && w.status === 'ok', 'perf warm definition failed')
        defTimes.push(Date.now() - t0)
      }
      const refTimes = []

      for (let i = 0; i < 10; i++) {
        const t0 = Date.now()
        const w = await perfClient.request({
          id: 'perf-ref-' + i, op: 'references', base: 'workspace', symbol: 'fn_0', path: 'src/d0/f0.c', limit: 50,
        }, 10000)

        check(w.ok === true, 'perf references failed')
        refTimes.push(Date.now() - t0)
      }
      const wsTimes = []

      for (let i = 0; i < 10; i++) {
        const t0 = Date.now()
        const w = await perfClient.request({
          id: 'perf-ws-' + i, op: 'workspace-symbol', query: 'fn_49', limit: 50,
        }, 10000)

        check(w.ok === true, 'perf workspace-symbol failed')
        wsTimes.push(Date.now() - t0)
      }
      const inc0 = Date.now()
      writeFile(Path.join(perfWork, 'src', 'd0', 'incremental.c'), 'int incremental_fn(int z) {\n  return z;\n}\n')
      const inc = await perfClient.request({
        id: 'perf-inc', op: 'definition', base: 'workspace', symbol: 'incremental_fn', path: 'src/d0/f0.c',
      }, 10000)
      const incWall = Date.now() - inc0

      check(inc.ok === true && inc.status === 'ok' && inc.candidates[0].path === 'src/d0/incremental.c',
            'perf incremental update failed')
      const defP50 = median(defTimes)
      const defMax = Math.max(...defTimes)
      const refP50 = median(refTimes)
      const refMax = Math.max(...refTimes)
      const wsP50 = median(wsTimes)
      const wsMax = Math.max(...wsTimes)
      const rssKb = (() => {
        try {
          const status = Fs.readFileSync(`/proc/${perfClient.proc.pid}/status`, 'utf8')
          const m = /VmRSS:\s+(\d+)/.exec(status)
          return m ? Number(m[1]) : -1
        }
        catch { return -1 }
      })()

      check(coldWall <= 5000, 'perf cold index build exceeded budget: ' + coldWall)
      check(defP50 <= 250 && defMax <= 1500 && refMax <= 3000 && wsMax <= 3000,
            `perf query budgets exceeded def p50=${defP50} max=${defMax} ref max=${refMax} ws max=${wsMax}`)
      check(incWall <= 1000, 'perf incremental update too slow: ' + incWall)
      console.log(`symbol-index-check: PASS symbols-perf files=${fileCount} cold_build_ms=${coldWall} ` +
        `def_p50_ms=${defP50} def_max_ms=${defMax} refs_p50_ms=${refP50} refs_max_ms=${refMax} ` +
        `workspace_p50_ms=${wsP50} workspace_max_ms=${wsMax} incremental_ms=${incWall} rss_kb=${rssKb}`)
      await quitCleanly(perfClient, 'perf1')
      perfClient = null

      // Cache file owner-only, secret/absolute-path free, schema/versioned.
      const symbolsCache = Path.join(perfCacheDir, 'trich', 'symbols')
      const cacheEntries = Fs.readdirSync(symbolsCache)

      check(cacheEntries.some(n => n.endsWith('.db')), 'cache file missing after first service')
      check((Fs.statSync(symbolsCache).mode & 0o777) === 0o700, 'cache dir mode not 0700')
      const cacheFile = Path.join(symbolsCache, cacheEntries.find(n => n.endsWith('.db')))

      check((Fs.statSync(cacheFile).mode & 0o777) === 0o600, 'cache file mode not 0600')
      const cacheRaw = Fs.readFileSync(cacheFile, 'utf8')
      check(cacheRaw.startsWith('SQLite format 3'), 'cache file is not SQLite')
      const { DatabaseSync } = await import('node:sqlite')
      const cacheDb = new DatabaseSync(cacheFile, { readOnly: true })
      const cacheMeta = Object.fromEntries(cacheDb.prepare('SELECT key, value FROM meta').all().map(r => [ r.key, r.value ]))
      const cacheEntriesRows = cacheDb.prepare('SELECT root_key, rel_path, path, content_sha256, payload FROM files').all()
      cacheDb.close()

      check(cacheMeta.schema === 'trich-symbol-cache' && cacheMeta.version === '2' &&
            cacheMeta.provider_version && cacheEntriesRows.length > 0,
            'cache schema/version malformed')
      check(!cacheRaw.includes(root) && !cacheRaw.includes('SYMBOL_SECRET'), 'cache leaked absolute path/secret')
      for (const ent of cacheEntriesRows) {
        check(/^[0-9a-f]{16}$/.test(ent.root_key) && !ent.path.startsWith('/') &&
              typeof ent.content_sha256 === 'string' && ent.content_sha256.length === 64 &&
              ent.payload && ent.payload.byteLength > 0,
              'cache entry unsafe: ' + JSON.stringify({ ...ent, payload: undefined }).slice(0, 120))
      }
      // Warm restart from cache: first query still fast/correct.
      const p2 = startService(root, perfWork, null, 'command', 'ctx-index-perf', [], { XDG_CACHE_HOME: perfCacheDir })

      perfClient2 = p2.client
      const p2h = await perfClient2.request(helloReq(p2.token))

      check(p2h.ok === true, 'perf warm hello failed')
      const warm0 = Date.now()
      const warm = await perfClient2.request({
        id: 'perf-cache-warm', op: 'definition', base: 'workspace', symbol: `fn_${fileCount - 1}`, path: 'src/d0/f0.c',
      }, 10000)
      const warmWall = Date.now() - warm0

      check(warm.ok === true && warm.status === 'ok', 'perf cache warm query failed')
      check(warmWall <= 2000, 'cache warm load too slow: ' + warmWall)
      await quitCleanly(perfClient2, 'perf2')
      perfClient2 = null
      // Corrupted cache still rebuilds cold and answers.
      Fs.writeFileSync(cacheFile, '{broken cache', { mode: 0o600 })
      const p3Started = startService(root, perfWork, null, 'command', 'ctx-index-perf', [], { XDG_CACHE_HOME: perfCacheDir })
      const p3 = p3Started.client

      try {
        check((await p3.request(helloReq(p3Started.token))).ok === true, 'perf corrupt hello failed')
        const r = await p3.request({ id: 'perf-corrupt', op: 'definition', base: 'workspace', symbol: `fn_${fileCount - 1}`, path: 'src/d0/f0.c' }, 15000)

        check(r.ok === true && r.status === 'ok', 'corrupt cache rebuild failed')
        const rebuiltRaw = Fs.readFileSync(cacheFile, 'utf8')
        check(rebuiltRaw.startsWith('SQLite format 3') && !rebuiltRaw.includes('broken cache'),
              'corrupt cache not replaced on rebuild')
        const rebuiltDb = new DatabaseSync(cacheFile, { readOnly: true })
        const rebuiltMeta = Object.fromEntries(rebuiltDb.prepare('SELECT key, value FROM meta').all().map(r => [ r.key, r.value ]))
        const rebuiltCount = rebuiltDb.prepare('SELECT COUNT(*) AS n FROM files').get().n
        rebuiltDb.close()
        check(rebuiltMeta.schema === 'trich-symbol-cache' && rebuiltMeta.version === '2' && rebuiltCount > 0,
              'corrupt cache rebuild schema malformed')
      }
      finally {
        await quitCleanly(p3, 'perf3')
      }
      console.log(`symbol-index-check: PASS symbols-cache-warm warm_load_ms=${warmWall}`)
      console.log('symbol-index-check: PASS symbols-perf-cache')

      // Cache disable option: in-memory only, no cache directory created, safe
      // additive lifecycle diagnostics expose counts/flags only (no paths/values).
      const cacheOffDir = Path.join(root, 'cache-disabled')
      const profileOfline = Path.join(root, 'profile-cache-disabled.json')
      const offSecret = 'CACHE_OPTION_SECRET_070'

      writeFile(profileOfline, JSON.stringify({
        schema: 'trich-init/v1', profile: 'Symbols', warnings: [],
        options: { 'symbols.cache.enabled': false, 'auth.secret': offSecret },
        commands: [], bindings: [], places: [], roots: [],
      }))
      const p4Started = startService(root, perfWork, profileOfline, 'command', 'ctx-index-perf-cacheoff', [], { XDG_CACHE_HOME: cacheOffDir })

      try {
        const p4 = p4Started.client

        check((await p4.request(helloReq(p4Started.token))).ok === true, 'cache-disabled hello failed')
        const r = await p4.request({
          id: 'cacheoff-def', op: 'definition', base: 'workspace', symbol: `fn_${fileCount - 1}`, path: 'src/d0/f0.c',
        }, 15000)

        check(r.ok === true && r.status === 'ok', 'cache-disabled query failed')
        const st = await p4.request({ id: 'cacheoff-status', op: 'lifecycle', action: 'status' })

        check(st.ok === true && st.symbol_index && st.symbol_index.cache_enabled === false &&
              st.symbol_index.active === true && st.symbol_index.files >= fileCount &&
              typeof st.symbol_index.revision === 'number', 'cache-disabled symbol_index lifecycle: ' + JSON.stringify(st.symbol_index))
        check(!JSON.stringify(st).includes(root) && !JSON.stringify(st).includes(offSecret) &&
              !p4.stderr.includes(root) && !p4.stderr.includes(offSecret),
              'cache-disabled lifecycle/status leaked path or option value')
        const q = await p4.request({ id: 'cacheoff-quit', op: 'quit' })

        check(q.ok === true, 'cache-disabled quit failed')
        const ex = await p4.waitExit()

        check(ex.code === 0, 'cache-disabled exit code')
      }
      finally {
        p4Started.client.kill()
      }
      check(!Fs.existsSync(cacheOffDir), 'cache disabled created cache directory')
      console.log('symbol-index-check: PASS symbols-cache-disable-lifecycle')
    }

    // 7. Async timeout/cancel/concurrency on a fresh cold large index.
    {
      const coldWork = Path.join(root, 'cold-work')

      for (let i = 0; i < 400; i++)
        writeFile(Path.join(coldWork, 'src', `d${i % 10}`, `f${i}.c`), `int cold_fn_${i}(void) {\n  return ${i};\n}\n`)
      const cStarted = startService(root, coldWork, null, 'command', 'ctx-index-cold')
      const c = cStarted.client

      try {
        check((await c.request(helloReq(cStarted.token))).ok === true, 'cold hello failed')
        const seq0 = (await c.request({ id: 'cold-seq', op: 'state' })).seq
        const tmo = await c.request({
          id: 'cold-tmo', op: 'definition', base: 'workspace', symbol: 'cold_fn_399', path: 'src/d0/f0.c',
          timeout_ms: 1, open: true,
        }, 10000)

        check(tmo.ok === true && tmo.status === 'timed_out' && tmo.timed_out === true &&
              tmo.opened === false && tmo.selected === null,
              'cold timeout response failed: ' + JSON.stringify(tmo).slice(0, 300))
        check((await c.request({ id: 'cold-seq2', op: 'state' })).seq === seq0,
              'timed-out index query mutated seq')
        // Cancel an in-flight cold query.
        const inflight = c.request({ id: 'cold-inflight', op: 'definition', base: 'workspace', symbol: 'cold_fn_399', path: 'src/d0/f0.c', timeout_ms: 30000, open: true })
        const cancel = await c.request({ id: 'cold-cancel', op: 'symbol-cancel', request_id: 'cold-inflight' })

        check(cancel.ok === true && cancel.cancelled === true && cancel.cancelled_count === 1,
              'cold cancel ack failed: ' + JSON.stringify(cancel))
        const cancelled = await inflight

        check(cancelled.status === 'cancelled' && cancelled.cancelled === true &&
              cancelled.opened === false && cancelled.candidates.length === 0,
              'cancelled index response failed: ' + JSON.stringify(cancelled).slice(0, 300))
        check((await c.request({ id: 'cold-seq3', op: 'state' })).seq === seq0,
              'cancelled index query mutated seq')
        // Concurrency limit: 4 running accepted, 5th synchronous event_failed no query_id.
        const pending = []

        for (let i = 0; i < 4; i++)
          pending.push(c.request({ id: 'conc-' + i, op: 'workspace-symbol', query: 'cold_fn', timeout_ms: 30000 }))
        const fifth = await c.request({ id: 'cold-fifth', op: 'workspace-symbol', query: 'cold_fn' })

        check(fifth.ok === false && fifth.code === 'event_failed' &&
              fifth.limit === 'symbol_queries' && fifth.max_concurrent === 4 &&
              fifth.query_id === undefined, '5th concurrent symbol query rejection')
        await c.request({ id: 'cold-cancel-all', op: 'symbol-cancel' })
        const all = await Promise.all(pending)

        check(all.every(r => r.ok === true && (r.status === 'cancelled' || r.status === 'ok')),
              'concurrent symbol query completion failed')
      }
      finally {
        await quitCleanly(c, 'cold')
      }
      console.log('symbol-index-check: PASS symbols-index-cancel-timeout')
    }

    // 8. Global token non-leak and clean shutdown of main service.
    check(!client.stdoutText.includes(token) && !client.stderr.includes(token),
          'capability token leaked in service output')
    await quitCleanly(client, 'main')
    client = null
    console.log('symbol-index-check: PASS all live-index provider checks')
  }
  finally {
    if (perfClient2)
      perfClient2.kill()
    if (perfClient)
      perfClient.kill()
    if (roClient)
      roClient.kill()
    if (client)
      client.kill()
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('symbol-index-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
