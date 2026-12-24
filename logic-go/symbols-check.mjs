#!/usr/bin/env node

// Layered symbol/tags provider check (todo 066): cached TAGS++ multi-root
// resolution, scope/kind/column accuracy, ranked candidates, ambiguity,
// stale invalidation, role denial, legacy goto-definition parity, and
// cold/warm/invalidation performance against the built Go service.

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
  constructor(args) {
    this.waiters = new Map()
    this.buffer = Buffer.alloc(0)
    this.nextId = 0
    this.stderr = ''
    this.stdoutText = ''
    this.closed = false
    this.exitInfo = null
    this.proc = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })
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
  return Fs.mkdtempSync(Path.join(base, 'trich-symbols-check-'))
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

function startService(root, work, profilePath, role, contextID) {
  const runtime = Path.join(root, 'runtime-' + contextID)
  const tokenPath = Path.join(runtime, 'token')
  const token = 'tok-symbols-' + contextID + '-' + Process.pid + '-' + Date.now()
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', role,
    '--context-id', contextID, '--dir-watch-interval', '0',
    '--token-file', tokenPath,
  ]

  if (profilePath)
    args.push('--profile-config', profilePath)
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  Fs.writeFileSync(tokenPath, token + '\n', { mode: 0o600 })
  const client = new ServiceClient(args)

  return { client, token }
}

function noAbs(response, roots, label) {
  const text = JSON.stringify(response)

  for (const root of roots) {
    check(!text.includes(root), label + ': leaked absolute root path')
  }
}

async function main() {
  const root = tempRoot()
  const fixture = Path.join(logicDir, 'fixtures', 'symbols', 'gvmd-gvm-libs')
  const work = Path.join(root, 'gvmd')
  const gvmLibs = Path.join(root, 'gvm-libs')
  const profilePath = Path.join(root, 'profile.json')
  let client = null
  let roClient = null
  let perfClient = null

  try {
    copyDir(Path.join(fixture, 'gvmd'), work)
    copyDir(Path.join(fixture, 'gvm-libs'), gvmLibs)
    writeFile(profilePath, JSON.stringify({
      schema: 'trich-init/v1', profile: 'Symbols',
      options: {}, commands: [], bindings: [], places: [],
      roots: [ gvmLibs ], warnings: [],
    }))

    const started = startService(root, work, profilePath, 'command', 'ctx-symbols-check')
    client = started.client
    const token = started.token
    let h = await client.request(helloReq(token))

    check(h.ok === true, 'hello failed: ' + JSON.stringify(h))

    // 1. Multi-root gvmd+gvm-libs: definition/declaration ranking, duplicates.
    {
      const r = await client.request({
        op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c',
      })

      check(r.ok === true && r.status === 'ok' && Array.isArray(r.candidates),
            'symbols-multiroot foo query failed: ' + JSON.stringify(r).slice(0, 200))
      const def = r.candidates.find(c => c.path === '../gvm-libs/src/foo.c')
      const decl = r.candidates.find(c => c.path === '../gvm-libs/include/gvm/base/foo.h')

      check(def && decl, 'symbols-multiroot foo candidates missing')
      check(def.root_id === 'root-1' && def.root_path === '../gvm-libs' &&
            def.root_rel_path === 'src/foo.c', 'foo definition root metadata')
      check(decl.role === 'declaration' && def.role === 'definition',
            'foo roles definition/declaration')
      check(r.candidates[0].path === '../gvm-libs/src/foo.c' && def.rank === 1,
            'foo definition must rank first')
      check(def.confidence > decl.confidence, 'foo definition confidence > declaration')
      noAbs(r, [ root ], 'multiroot foo')
      const dup = await client.request({
        op: 'definition', base: 'workspace', symbol: 'dup_fn', path: 'src/main.c',
      })

      check(dup.ok === true && dup.status === 'ok', 'dup_fn definition failed')
      const local = dup.candidates.find(c => c.path === 'src/local.c')
      const dep = dup.candidates.find(c => c.path === '../gvm-libs/src/dup.c')

      check(local && dep, 'dup_fn cross-root candidates missing')
      check(local.root_id === 'root-0' && local.root_path === '.', 'local root metadata')
      check(dep.root_id === 'root-1' && dep.root_path === '../gvm-libs', 'dep root metadata')
      check(dup.candidates[0].path === 'src/local.c', 'local dup_fn must rank first')
      const cb = await client.request({
        op: 'definition', base: 'workspace', symbol: 'gvmd_callback', path: '../gvm-libs/src/callback.c',
      })

      check(cb.ok === true && cb.candidates[0].path === 'src/callback.c' &&
            cb.candidates[0].root_id === 'root-0', 'cross-root include resolution')
      console.log('symbols-check: PASS symbols-multiroot-gvmd-gvm-libs')
    }

    // 2. Ambiguous duplicates: no silent first match; candidates preserved.
    {
      await client.request({
        op: 'open-file', base: 'workspace', path: 'src/main.c', line: 5, col: 3,
      })
      const before = await client.request({ id: 'amb-seq', op: 'state' })
      const r = await client.request({ id: 'amb', op: 'goto-definition' })

      check(r.ok === true && r.status === 'ambiguous' && r.ambiguous === true &&
            r.opened === false && Array.isArray(r.candidates) && r.candidates.length > 1 &&
            r.view === undefined, 'legacy ambiguous response mismatch: ' +
            JSON.stringify(r).slice(0, 300))
      const after = await client.request({ id: 'amb-seq2', op: 'state' })

      check(after.seq === before.seq, 'ambiguous goto bumped seq')
      const openReq = await client.request({
        op: 'definition', base: 'workspace', symbol: 'dup_fn', path: 'src/main.c', open: true,
      })

      check(openReq.ok === true && openReq.status === 'ambiguous' &&
            openReq.opened === false && openReq.selected === null,
            'open-aware ambiguous mismatch')
      const after2 = await client.request({ id: 'amb-seq3', op: 'state' })

      check(after2.seq === before.seq, 'ambiguous open-aware bumped seq')
      console.log('symbols-check: PASS symbols-ambiguous-picker')
    }

    // 3. Legacy goto-definition exact fields + single-target open.
    {
      writeFile(Path.join(work, 'use_alpha.txt'), 'alpha\n')
      await client.request({ op: 'open-file', base: 'workspace', path: 'use_alpha.txt', line: 1, col: 1 })
      const before = await client.request({ id: 'legacy-seq', op: 'state' })
      const r = await client.request({ id: 'legacy', op: 'goto-definition' })

      check(r.ok === true && r.word === 'alpha' && r.path === 'src/a.go' &&
            r.line === 3 && r.col === 6 && r.view && r.view_id &&
            r.tag && r.tag.name === 'alpha' && r.tag.path === 'src/a.go' &&
            r.point && typeof r.query_id === 'string' &&
            r.query_id.startsWith('symbol-') && r.status === 'ok',
            'legacy goto parity mismatch: ' + JSON.stringify(r).slice(0, 400))
      const after = await client.request({ id: 'legacy-seq2', op: 'state' })

      check(after.seq === before.seq + 1, 'legacy open must bump seq once')
      noAbs(r, [ root ], 'legacy goto')
      console.log('symbols-check: PASS symbols-legacy-goto')
    }

    // 4. Stale tag invalidation after tag/source rewrite.
    {
      writeFile(Path.join(gvmLibs, 'src', 'foo.c'), '\nint foo(int x) {\n  return x;\n}\n')
      const tagsPath = Path.join(gvmLibs, 'TAGS.mjs')
      const tags = Fs.readFileSync(tagsPath, 'utf8').replace(
        '{"_type": "tag", "name": "foo", "path": "src/foo.c", "pattern": "/^int foo(int x) {$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5}',
        '{"_type": "tag", "name": "foo", "path": "src/foo.c", "pattern": "/^int foo(int x) {$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 2, "col": 5}')

      writeFile(tagsPath, tags + '// rewritten\n')
      const gvmdTagsPath = Path.join(work, 'TAGS.mjs')
      writeFile(gvmdTagsPath, Fs.readFileSync(gvmdTagsPath, 'utf8').replaceAll(
        '"name": "foo", "path": "../gvm-libs/src/foo.c", "pattern": "/^int foo(int x) {$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5',
        '"name": "foo", "path": "../gvm-libs/src/foo.c", "pattern": "/^int foo(int x) {$/", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 2, "col": 5'))
      const r = await client.request({
        op: 'definition', base: 'workspace', symbol: 'foo', path: 'src/main.c',
      })

      check(r.ok === true && r.status === 'ok' &&
            r.candidates[0].path === '../gvm-libs/src/foo.c' &&
            r.candidates[0].line === 2 && r.candidates[0].col === 5,
            'stale tag invalidation mismatch: ' + JSON.stringify(r.candidates && r.candidates[0]))
      console.log('symbols-check: PASS symbols-tags-stale-index')
    }

    // 5. Role denial (read-only) for all symbol ops, no query id/seq mutation.
    {
      const roStarted = startService(root, work, profilePath, 'read-only', 'ctx-symbols-ro')

      roClient = roStarted.client
      const roToken = roStarted.token
      const roHello = await roClient.request(helloReq(roToken, 'read-only'))

      check(roHello.ok === true, 'read-only hello failed')
      const s0 = await roClient.request({ id: 'ro-seq', op: 'state' })

      for (const op of [ 'definition', 'symbol-at-point', 'symbol-cancel', 'goto-definition' ]) {
        const req = { id: 'ro-' + op, op }

        if (op === 'definition')
          req.symbol = 'alpha'
        const r = await roClient.request(req)

        check(r.ok === false && r.code === 'capability_denied' &&
              r.role === 'read-only' && r.op === op && r.query_id === undefined,
              'read-only denial mismatch for ' + op + ': ' + JSON.stringify(r))
      }
      const s1 = await roClient.request({ id: 'ro-seq2', op: 'state' })

      check(s0.seq === s1.seq, 'read-only symbol ops mutated seq')
      check(!roClient.stdoutText.includes(roToken) && !roClient.stderr.includes(roToken),
            'read-only token leaked')
      console.log('symbols-check: PASS symbols-security-role')
      roClient.kill()
      roClient = null
    }

    // 6. Large tag cache performance: cold load, warm query, invalidation.
    {
      const perfWork = Path.join(root, 'perf')
      const lines = [ 'export let tags = [' ]

      for (let i = 0; i < 55000; i++)
        lines.push(`{"_type": "tag", "name": "sym_${i}", "path": "src/big.c", "pattern": "/^int sym_${i}(void) {$/", "kind": "function", "line": 1, "col": 5},`)
      lines.push('{"_type": "tag", "name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3},')
      lines.push(']', '')
      const tagsPath = Path.join(perfWork, 'TAGS.mjs')
      const tagsText = lines.join('\n')

      writeFile(tagsPath, tagsText)
      writeFile(Path.join(perfWork, 'src', 'a.c'), 'package main\n\nfunc alpha() {\n}\n')
      writeFile(Path.join(perfWork, 'src', 'big.c'), 'int sym_0(void) {\n}\n')
      writeFile(Path.join(perfWork, 'use.txt'), 'alpha\n')
      const pStarted = startService(root, perfWork, null, 'command', 'ctx-symbols-perf')

      perfClient = pStarted.client
      const ph = await perfClient.request(helloReq(pStarted.token))

      check(ph.ok === true, 'perf hello failed')
      const cold0 = Date.now()
      const cold = await perfClient.request({
        id: 'perf-cold', op: 'definition', base: 'workspace', symbol: 'alpha', path: 'src/a.c',
      }, 10000)
      const coldWall = Date.now() - cold0

      check(cold.ok === true && cold.status === 'ok', 'perf cold query failed')
      let warmTotal = 0

      for (let i = 0; i < 12; i++) {
        const t0 = Date.now()
        const w = await perfClient.request({
          id: 'perf-warm-' + i, op: 'definition', base: 'workspace', symbol: 'alpha', path: 'src/a.c',
        }, 10000)

        warmTotal += Date.now() - t0
        check(w.ok === true && w.status === 'ok', 'perf warm query failed')
      }
      const warmAvg = warmTotal / 12
      const inv0 = Date.now()
      const invText = tagsText.replace(
        '"name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3',
        '"name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 4')
      writeFile(Path.join(perfWork, 'src', 'a.c'), 'package main\n\n// shifted\nfunc alpha() {\n}\n')
      writeFile(tagsPath, invText + '// rewritelarge\n')
      const inv = await perfClient.request({
        id: 'perf-inv', op: 'definition', base: 'workspace', symbol: 'alpha', path: 'src/a.c',
      }, 10000)
      const invWall = Date.now() - inv0

      check(inv.ok === true && inv.status === 'ok', 'perf invalidation query failed')
      check(inv.candidates[0].line === 4, 'perf invalidation did not update line: ' +
            JSON.stringify(inv.candidates[0]))
      check(coldWall < 2000, 'cold tag load too slow: ' + coldWall + 'ms')
      check(warmAvg < 100 && warmAvg * 3 < coldWall,
            'warm query not faster than cold load: cold=' + coldWall + ' warm=' + warmAvg)
      console.log(`symbols-check: PASS symbols-perf tag_bytes=${tagsText.length} cold_wall_ms=${coldWall} warm_avg_wall_ms=${warmAvg.toFixed(2)} invalidation_wall_ms=${invWall}`)
      console.log('symbols-check: PASS symbols-cache-warm')
      const q = await perfClient.request({ id: 'perf-quit', op: 'quit' })

      check(q.ok === true, 'perf quit failed')
      const ex = await perfClient.waitExit()

      check(ex.code === 0, 'perf exit code')
      perfClient = null
    }

    // 7. Global token non-leak and clean shutdown.
    check(!client.stdoutText.includes(token) && !client.stderr.includes(token),
          'capability token leaked in service output')
    const quit = await client.request({ id: 'quit', op: 'quit' })

    check(quit.ok === true, 'quit failed')
    const exit = await client.waitExit()

    check(exit.code === 0, 'service exit want 0 got ' + JSON.stringify(exit))
    client = null
    console.log('symbols-check: PASS all tags++ provider checks')
  }
  finally {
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
  console.error('symbols-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
