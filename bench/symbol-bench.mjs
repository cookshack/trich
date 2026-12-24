#!/usr/bin/env node

// Reproducible symbol-navigation benchmark (todo 070).
//
// Measures path-free/token-free numbers against the built Go service:
// - live pure-Go index cold build and cache warm start on a deterministic
//   multi-root fixture (two generated roots, 1000 source files total)
// - warm definition / references / workspace-symbol latencies
// - single-file incremental create/modify update
// - TAGS provider cold load, warm query, and invalidation on a large tag file
// - service RSS and CPU while idle and active, and startup cost with symbols
//   configured but unused (no cache directory/index work)
//
// Results carry clean git provenance, loadavg start/end and safe host context,
// with no absolute paths, query text, or secret/token values. Usage:
//   node bench/symbol-bench.mjs --json bench/results/symbol-bench.json
// Options: --bin PATH (default logic-go/.build/trich-service), --samples N
// (default 20), --startup-runs N (default 5), --json PATH.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.dirname(scriptDir)
const defaultBin = Path.join(repoRoot, 'logic-go', '.build', 'trich-service')
const genScript = Path.join(repoRoot, 'logic-go', 'fixtures', 'symbols', 'perf', 'gen.mjs')
const HZ = 100

function usage() {
  return `usage: node bench/symbol-bench.mjs [options]

  --bin PATH          built Go service binary (default logic-go/.build/trich-service)
  --samples N         warm query samples per metric (default 20)
  --startup-runs N    startup control/configured runs (default 5)
  --json PATH         write the result JSON (also prints summary)
  --help              show this help`
}

function parseArgs(argv) {
  const opts = { bin: defaultBin, samples: 20, startupRuns: 5, json: null }
  const harnessArgs = [ 'node bench/symbol-bench.mjs' ]

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a === '--help' || a === '-h') {
      opts.help = true
      continue
    }
    if (a === '--bin' || a === '--json') {
      const v = argv[++i]
      if (!v)
        throw new Error(a + ' needs a value')
      opts[a.slice(2)] = Path.resolve(v)
      harnessArgs.push(a, a === '--json' ? '<json>' : '<bin>')
      continue
    }
    if (a === '--samples' || a === '--startup-runs') {
      const v = argv[++i]
      const n = Number(v)
      if (!Number.isInteger(n) || n < 1)
        throw new Error(a + ' must be a positive integer')
      opts[a === '--samples' ? 'samples' : 'startupRuns'] = n
      harnessArgs.push(a, v)
      continue
    }
    throw new Error('unknown option: ' + a)
  }
  opts.harnessArgs = harnessArgs
  return opts
}

function nowMs() {
  return Number(Process.hrtime.bigint()) / 1e6
}
function round(v, digits = 3) {
  if (typeof v !== 'number' || !Number.isFinite(v))
    return 0
  const f = 10 ** digits
  return Math.round(v * f) / f
}
function percentile(sorted, p) {
  if (sorted.length === 0)
    return 0
  const idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil(p / 100 * sorted.length) - 1))
  return sorted[idx]
}
function latencySummary(values) {
  const xs = values.slice().sort((a, b) => a - b)
  return {
    n: xs.length,
    p50_ms: round(percentile(xs, 50)),
    p95_ms: round(percentile(xs, 95)),
    max_ms: round(xs[xs.length - 1] || 0),
  }
}
function median(values) {
  const xs = values.slice().sort((a, b) => a - b)
  if (xs.length === 0)
    return 0
  const mid = Math.floor(xs.length / 2)
  return round(xs.length % 2 ? xs[mid] : (xs[mid - 1] + xs[mid]) / 2)
}
function loadavg() {
  return Os.loadavg().map(v => round(v, 2))
}
function sanitizeText(s) {
  return String(s || '').replace(/[\/\\]/g, ' ').replace(/\s+/g, ' ').trim()
}
function procTicks(pid) {
  try {
    const raw = Fs.readFileSync(`/proc/${pid}/stat`, 'utf8')
    const rest = raw.slice(raw.lastIndexOf(')') + 2).split(/\s+/)
    return Number(rest[11]) + Number(rest[12])
  }
  catch {
    return null
  }
}
function procRssKb(pid) {
  try {
    const status = Fs.readFileSync(`/proc/${pid}/status`, 'utf8')
    const m = /^VmRSS:\s+(\d+)\s+kB/m.exec(status)
    return m ? Number(m[1]) : 0
  }
  catch {
    return 0
  }
}
function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}
function writeFile(p, text) {
  Fs.mkdirSync(Path.dirname(p), { recursive: true })
  Fs.writeFileSync(p, text, 'utf8')
}
function walkSize(dir) {
  let files = 0
  let bytes = 0
  for (const de of Fs.readdirSync(dir, { withFileTypes: true })) {
    const p = Path.join(dir, de.name)
    if (de.isDirectory()) {
      const sub = walkSize(p)
      files += sub.files
      bytes += sub.bytes
    }
    else {
      files++
      bytes += Fs.statSync(p).size
    }
  }
  return { files, bytes }
}

class ServiceClient {
  constructor(binary, args, env) {
    this.waiters = new Map()
    this.buffer = Buffer.alloc(0)
    this.nextId = 0
    this.closed = false
    this.exitInfo = null
    this.proc = spawn(binary, args, {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
      env: { ...Process.env, ...(env || {}) },
    })
    this.proc.stdout.on('data', chunk => {
      const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk)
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
          throw new Error('service emitted non-JSON output')
        }
        if (value && value.type === 'response' && this.waiters.has(value.id)) {
          const resolve = this.waiters.get(value.id)
          this.waiters.delete(value.id)
          resolve(value)
        }
      }
    })
    this.proc.stderr.on('data', () => {})
    this.proc.stdin.on('error', () => {})
    this.exitPromise = new Promise(resolve => {
      this.proc.on('close', (code, signal) => {
        this.closed = true
        this.exitInfo = { code, signal }
        for (const [ id, resolve ] of this.waiters) {
          this.waiters.delete(id)
          resolve({ v: 1, type: 'response', id, ok: false, code: 'closed' })
        }
        resolve(this.exitInfo)
      })
    })
  }
  request(obj, timeoutMs = 15000) {
    const id = obj.id === undefined ? 'r' + (++this.nextId) : obj.id
    obj.id = id
    if (this.closed)
      return Promise.reject(new Error('request on closed service'))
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
  async quitCleanly() {
    const q = await this.request({ id: 'quit', op: 'quit' })
    if (!q.ok)
      throw new Error('service quit failed')
    const ex = await this.waitExit()
    if (ex.code !== 0)
      throw new Error('service exit code ' + JSON.stringify(ex))
  }
  kill() {
    if (!this.exitInfo)
      this.proc.kill('SIGKILL')
  }
}

const tempBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
Fs.mkdirSync(tempBase, { recursive: true })
const tmpRoot = Fs.mkdtempSync(Path.join(tempBase, 'trich-symbol-bench-'))

function makeServiceFromBinary(binary, work, profilePath, contextID, cacheDir) {
  const runtime = Path.join(tmpRoot, 'runtime-' + contextID + '-' + Math.random().toString(16).slice(2, 10))
  const tokenPath = Path.join(runtime, 'token')
  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  const tokenValue = 'bench-token-' + contextID
  Fs.writeFileSync(tokenPath, tokenValue + '\n', { mode: 0o600 })
  const args = [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--context-id', contextID,
    '--dir-watch-interval', '0', '--file-watch-interval', '0',
    '--token-file', tokenPath,
  ]
  if (profilePath)
    args.push('--profile-config', profilePath)
  const client = new ServiceClient(binary, args, { XDG_CACHE_HOME: cacheDir })
  return { client, token: tokenValue, runtime }
}

async function hello(client, token) {
  const r = await client.request({
    v: 1, id: 'hello', op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role: 'command', token,
  })
  if (!r.ok)
    throw new Error('hello failed: ' + JSON.stringify(r).slice(0, 200))
  return r
}

function writeProfile(path, roots, options) {
  writeFile(path, JSON.stringify({
    schema: 'trich-init/v1', profile: 'SymbolBench', options: options || {},
    commands: [], bindings: [], places: [], roots: roots || [], warnings: [],
  }))
  Fs.chmodSync(path, 0o600)
}

async function timedRequest(client, req, timeoutMs) {
  const t0 = nowMs()
  const res = await client.request(req, timeoutMs)
  return { res, ms: nowMs() - t0 }
}

async function benchIndex(opts, fixture) {
  const { root0, root1, profilePath, cacheDir } = fixture
  const metrics = {}
  let client = null

  try {
    const started = makeServiceFromBinary(opts.bin, root0, profilePath, 'bench-index-cold', cacheDir)
    client = started.client
    await hello(client, started.token)

    // Cold build triggered by the first definition query (cache empty fresh).
    const cold = await timedRequest(client, {
      id: 'cold', op: 'definition', symbol: 'perf_fn_749', path: 'src/d00/f0.c',
    }, 20000)
    if (!cold.res.ok || cold.res.status !== 'ok' ||
        cold.res.candidates[0].path !== 'src/d09/f749.c')
      throw new Error('index cold query failed')
    metrics.cold_build_ms = round(cold.ms)
    metrics.cold_index_revision = cold.res.index_revision

    // Warmup then warm definition / references / workspace-symbol samples.
    for (let i = 0; i < 2; i++) {
      const w = await client.request({
        id: 'warmup-' + i, op: 'definition', symbol: 'perf_fn_749', path: 'src/d00/f0.c',
      })
      if (!w.ok || w.status !== 'ok')
        throw new Error('index warmup failed')
    }
    const defTimes = []
    const refTimes = []
    const wsTimes = []
    for (let i = 0; i < opts.samples; i++) {
      defTimes.push((await timedRequest(client, {
        id: 'def-' + i, op: 'definition', symbol: 'perf_fn_749', path: 'src/d00/f0.c',
      })).ms)
      const ref = await timedRequest(client, {
        id: 'ref-' + i, op: 'references', symbol: 'perf_fn_123', path: 'src/d00/f0.c', limit: 50,
      })
      if (!ref.res.ok || ref.res.status !== 'ok' || ref.res.candidates.length < 1)
        throw new Error('index references failed')
      refTimes.push(ref.ms)
      const ws = await timedRequest(client, {
        id: 'ws-' + i, op: 'workspace-symbol', query: 'perf_fn_123', limit: 50,
      })
      if (!ws.res.ok || ws.res.status !== 'ok' || ws.res.candidates.length < 2 ||
          ws.res.candidates[0].root_id !== 'root-0' || ws.res.candidates[1].root_id !== 'root-1')
        throw new Error('index workspace-symbol failed')
      wsTimes.push(ws.ms)
    }
    metrics.warm = {
      definition: latencySummary(defTimes),
      references: latencySummary(refTimes),
      workspace_symbol: latencySummary(wsTimes),
    }

    // Incremental single-file create/replace updates (p95 budget <=50 ms).
    const incTimes = []
    for (let i = 0; i < 5; i++) {
      const name = 'incremental_fn_' + i
      const file = Path.join(root0, 'src', 'd00', 'incremental.c')
      writeFile(file, `int ${name}(int z) {\n  return z + ${i};\n}\n`)
      const inc = await timedRequest(client, {
        id: 'inc-' + i, op: 'definition', symbol: name, path: 'src/d00/f0.c',
      })
      if (!inc.res.ok || inc.res.status !== 'ok' ||
          inc.res.candidates[0].path !== 'src/d00/incremental.c')
        throw new Error('incremental update query failed')
      incTimes.push(inc.ms)
    }
    metrics.incremental = latencySummary(incTimes)

    // RSS / CPU while idle, then while actively querying.
    await sleep(250)
    const idleTicks0 = procTicks(client.proc.pid)
    const idleT0 = nowMs()
    await sleep(500)
    const idleTicks1 = procTicks(client.proc.pid)
    const idleElapsed = nowMs() - idleT0
    const idleRss = procRssKb(client.proc.pid)
    metrics.idle = {
      rss_kb: idleRss,
      cpu_pct: idleTicks0 == null || idleTicks1 == null ? 0
        : round(((idleTicks1 - idleTicks0) / HZ) / (idleElapsed / 1000) * 100, 2),
    }
    const activeTicks0 = procTicks(client.proc.pid)
    const activeT0 = nowMs()
    for (let i = 0; i < 20; i++) {
      const r = await client.request({
        id: 'active-' + i, op: 'workspace-symbol', query: 'perf_fn_12', limit: 50,
      })
      if (!r.ok)
        throw new Error('active query failed')
    }
    const activeElapsed = nowMs() - activeT0
    const activeTicks1 = procTicks(client.proc.pid)
    metrics.active = {
      rss_kb: procRssKb(client.proc.pid),
      cpu_pct: activeTicks0 == null || activeTicks1 == null ? 0
        : round(((activeTicks1 - activeTicks0) / HZ) / (activeElapsed / 1000) * 100, 2),
      query_batch_ms: round(activeElapsed),
    }

    const st = await client.request({ id: 'status', op: 'lifecycle', action: 'status' })
    const si = st.symbol_index || {}
    metrics.index_stats = {
      active: si.active === true,
      files: si.files,
      symbols: si.symbols,
      bytes_scanned: si.bytes_scanned,
      cache_enabled: si.cache_enabled === true,
      cache_warm: si.cache_warm === true,
      revision: si.revision,
    }
    const withCache = await client.request({ id: 'ws2', op: 'workspace-symbol', query: 'perf_fn_749', limit: 5 })
    if (!withCache.ok || withCache.candidates[0].path !== 'src/d09/f749.c')
      throw new Error('cross-root workspace query failed')
    metrics.cross_root_candidates = withCache.candidate_count
    await client.quitCleanly()
    client = null

    // Cache artifact: owner-only file, size, warm start on a fresh service.
    const cacheDirPath = Path.join(cacheDir, 'trich', 'symbols')
    const entries = Fs.readdirSync(cacheDirPath)
    const cacheFile = Path.join(cacheDirPath, entries.find(n => n.endsWith('.json')))
    if (!cacheFile || !Fs.existsSync(cacheFile))
      throw new Error('cache file missing after cold index')
    const cacheStat = Fs.statSync(cacheFile)
    metrics.cache = {
      file_bytes: cacheStat.size,
      dir_mode_owner_only: (Fs.statSync(cacheDirPath).mode & 0o777) === 0o700,
      file_mode_owner_only: (cacheStat.mode & 0o777) === 0o600,
    }
    const warmStarted = makeServiceFromBinary(opts.bin, root0, profilePath, 'bench-index-cold', cacheDir)
    client = warmStarted.client
    await hello(client, warmStarted.token)
    const warmStart = await timedRequest(client, {
      id: 'cache-warm', op: 'definition', symbol: 'perf_fn_749', path: 'src/d00/f0.c',
    }, 20000)
    if (!warmStart.res.ok || warmStart.res.status !== 'ok' ||
        warmStart.res.candidates[0].path !== 'src/d09/f749.c')
      throw new Error('cache warm start query failed')
    metrics.cache.warm_start_ms = round(warmStart.ms)
    const stWarm = await client.request({ id: 'status-warm', op: 'lifecycle', action: 'status' })
    metrics.cache.warm_cache_used = !!(stWarm.symbol_index && stWarm.symbol_index.cache_warm)
    await client.quitCleanly()
    client = null
    return metrics
  }
  finally {
    if (client) client.kill()
  }
}

async function benchTags(opts) {
  const work = Path.join(tmpRoot, 'tags-work')
  const profilePath = Path.join(tmpRoot, 'tags-profile.json')
  const cacheDir = Path.join(tmpRoot, 'tags-cache')
  const entryCount = 50000
  const lines = [ 'export let tags = [' ]
  for (let i = 0; i < entryCount; i++)
    lines.push(`{"_type": "tag", "name": "sym_${i}", "path": "src/big.c", "pattern": "/^int sym_${i}(void) {$/", "kind": "function", "line": 1, "col": 5},`)
  lines.push('{"_type": "tag", "name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3},')
  lines.push(']', '')
  const tagsText = lines.join('\n')
  const tagsPath = Path.join(work, 'TAGS.mjs')
  writeFile(tagsPath, tagsText)
  writeFile(Path.join(work, 'src', 'a.c'), 'package main\n\nfunc alpha() {\n}\n')
  writeFile(Path.join(work, 'src', 'big.c'), 'int sym_0(void) {\n}\n')
  writeProfile(profilePath, [], { 'symbols.providers': [ 'tags' ] })
  let client = null
  try {
    const started = makeServiceFromBinary(opts.bin, work, profilePath, 'bench-tags', cacheDir)
    client = started.client
    await hello(client, started.token)
    const cold = await timedRequest(client, {
      id: 'tag-cold', op: 'definition', symbol: 'alpha', path: 'src/a.c',
    }, 15000)
    if (!cold.res.ok || cold.res.status !== 'ok' || cold.res.candidates[0].line !== 3)
      throw new Error('tags cold query failed')
    const warmTimes = []
    for (let i = 0; i < opts.samples; i++) {
      const w = await timedRequest(client, {
        id: 'tag-warm-' + i, op: 'definition', symbol: 'alpha', path: 'src/a.c',
      }, 10000)
      if (!w.res.ok || w.res.status !== 'ok')
        throw new Error('tags warm query failed')
      warmTimes.push(w.ms)
    }
    const rewrite = tagsText.replace(
      '"name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3',
      '"name": "alpha", "path": "src/a.c", "pattern": "/^func alpha() {$/", "kind": "function", "line": 4')
    writeFile(Path.join(work, 'src', 'a.c'), 'package main\n\n// shifted\nfunc alpha() {\n}\n')
    writeFile(tagsPath, rewrite + '// invalidation\n')
    const inv = await timedRequest(client, {
      id: 'tag-inv', op: 'definition', symbol: 'alpha', path: 'src/a.c',
    }, 15000)
    if (!inv.res.ok || inv.res.status !== 'ok' || inv.res.candidates[0].line !== 4)
      throw new Error('tags invalidation query failed')
    await client.quitCleanly()
    client = null
    return {
      tags_file_bytes: Buffer.byteLength(tagsText, 'utf8'),
      tags_entries: entryCount,
      cold_load_ms: round(cold.ms),
      warm: latencySummary(warmTimes),
      invalidation_ms: round(inv.ms),
      invalidation_line_ok: true,
    }
  }
  finally {
    if (client) client.kill()
  }
}

async function benchStartup(opts, fixture) {
  const runs = opts.startupRuns
  const plain = { spawnHello: [], view: [], rss: [] }
  const configured = { spawnHello: [], view: [], rss: [] }
  let configuredCacheCreated = false

  for (let i = 0; i < runs; i++) {
    for (const mode of [ 'plain', 'configured' ]) {
      const cacheDir = Path.join(tmpRoot, 'startup-cache-' + mode + '-' + i)
      const profile = mode === 'configured' ? fixture.profilePath : null
      const t0 = nowMs()
      const started = makeServiceFromBinary(opts.bin, fixture.root0, profile,
        'bench-startup-' + mode + '-' + i, cacheDir)
      const client = started.client
      try {
        await hello(client, started.token)
        const spawnHello = nowMs() - t0
        const view = await timedRequest(client, { id: 'view', op: 'view' })
        if (!view.res.ok)
          throw new Error('startup view failed')
        const rss = procRssKb(client.proc.pid)
        const target = mode === 'plain' ? plain : configured
        target.spawnHello.push(spawnHello)
        target.view.push(view.ms)
        target.rss.push(rss)
        if (mode === 'configured' &&
            Fs.existsSync(Path.join(cacheDir, 'trich', 'symbols')))
          configuredCacheCreated = true
        const st = await client.request({ id: 'status', op: 'lifecycle', action: 'status' })
        const si = st.symbol_index || {}
        if (mode === 'configured' && (si.active !== false || si.revision !== 0))
          throw new Error('configured-unused startup touched symbol index')
        await client.quitCleanly()
      }
      finally {
        client.kill()
      }
    }
  }
  const summarize = t => ({
    spawn_hello_ms: median(t.spawnHello),
    first_view_ms: median(t.view),
    rss_kb: median(t.rss),
  })
  return {
    unconfigured: summarize(plain),
    configured_unused: summarize(configured),
    configured_unused_cache_dir_created: configuredCacheCreated,
    configured_unused_index_untouched: true,
  }
}

function buildGates(metrics) {
  const def = metrics.index.warm.definition
  const ref = metrics.index.warm.references
  const ws = metrics.index.warm.workspace_symbol
  const tags = metrics.tags
  const startupDelta = metrics.startup.configured_unused.spawn_hello_ms -
    metrics.startup.unconfigured.spawn_hello_ms
  return {
    cold_index_ms_under_5000: metrics.index.cold_build_ms <= 5000,
    warm_definition_p50_under_10: def.p50_ms <= 10,
    warm_definition_p95_under_50: def.p95_ms <= 50,
    warm_definition_max_under_250: def.max_ms <= 250,
    references_p50_under_50: ref.p50_ms <= 50,
    references_p95_under_250: ref.p95_ms <= 250,
    references_max_under_1000: ref.max_ms <= 1000,
    workspace_p50_under_50: ws.p50_ms <= 50,
    workspace_p95_under_250: ws.p95_ms <= 250,
    workspace_max_under1000: ws.max_ms <= 1000,
    incremental_p95_under_50: metrics.index.incremental.p95_ms <= 50,
    cache_warm_under_500: metrics.index.cache.warm_start_ms <= 500,
    cache_owner_only: metrics.index.cache.dir_mode_owner_only &&
      metrics.index.cache.file_mode_owner_only,
    tags_cold_under_500: tags.cold_load_ms <= 500,
    tags_warm_p50_under_10: tags.warm.p50_ms <= 10,
    tags_warm_p95_under_20: tags.warm.p95_ms <= 20,
    tags_warm_max_under_100: tags.warm.max_ms <= 100,
    tags_invalidation_ok: tags.invalidation_line_ok,
    tags_invalidation_under_150: tags.invalidation_ms <= 150,
    idle_cpu_under_2pct: metrics.index.idle.cpu_pct <= 2,
    active_rss_under_256mib: metrics.index.active.rss_kb <= 256 * 1024,
    startup_cache_untouched: !metrics.startup.configured_unused_cache_dir_created,
    startup_delta_under_25ms: startupDelta <= 25,
  }
}

function gitClean() {
  const head = spawnSync('git', [ '-C', repoRoot, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })
  const status = spawnSync('git', [ '-C', repoRoot, 'status', '--porcelain' ], { encoding: 'utf8' })
  return {
    gitHead: head.status === 0 ? head.stdout.trim() : null,
    gitStatus: status.status === 0 && (status.stdout || '').trim().length === 0 ? 'clean' : 'dirty',
  }
}

async function main() {
  const opts = parseArgs(Process.argv.slice(2))
  if (opts.help) {
    console.log(usage())
    return
  }
  if (!Fs.existsSync(opts.bin))
    throw new Error('service binary missing (run make -C logic-go build)')
  const loadStart = loadavg()
  let cpuModel = null
  try {
    const line = Fs.readFileSync('/proc/cpuinfo', 'utf8').split('\n').find(l => l.startsWith('model name'))
    if (line)
      cpuModel = sanitizeText(line.split(':').slice(1).join(':'))
  }
  catch {
  }
  let memBytes = null
  try {
    const m = Fs.readFileSync('/proc/meminfo', 'utf8').match(/^MemTotal:\s+(\d+) kB/m)
    if (m)
      memBytes = Number(m[1]) * 1024
  }
  catch {
  }
  let result
  try {
    // Deterministic multi-root fixture: 750 files root-0 + 250 root-1 = 1000
    // source files (plus generated headers) from the committed perf generator.
    const root0 = Path.join(tmpRoot, 'gvmd')
    const root1 = Path.join(tmpRoot, 'gvm-libs')
    const g0 = spawnSync(Process.execPath, [ genScript, root0, '750' ], { encoding: 'utf8' })
    if (g0.status !== 0)
      throw new Error('fixture generator root0 failed')
    const g1 = spawnSync(Process.execPath, [ genScript, root1, '250' ], { encoding: 'utf8' })
    if (g1.status !== 0)
      throw new Error('fixture generator root1 failed')
    const s0 = walkSize(root0)
    const s1 = walkSize(root1)
    const profilePath = Path.join(tmpRoot, 'profile-multi.json')
    writeProfile(profilePath, [ root1 ], { 'symbols.cache.enabled': true })
    const fixture = { root0, root1, profilePath, cacheDir: Path.join(tmpRoot, 'cache-index') }
    const index = await benchIndex(opts, fixture)
    const tags = await benchTags(opts)
    const startup = await benchStartup(opts, fixture)
    const metrics = { index, tags, startup }
    metrics.gates = buildGates(metrics)
    result = {
      schema: 'trich-symbol-bench/v1',
      meta: {
        timestamp: new Date().toISOString(),
        platform: Os.platform(),
        release: Os.release(),
        arch: Os.arch(),
        cpus: Os.cpus().length,
        cpuModel,
        memBytes,
        node: Process.version,
        loadavgAtStart: loadStart,
        loadavgAtEnd: loadavg(),
        ...gitClean(),
        harnessArgs: opts.harnessArgs,
      },
      config: { samples: opts.samples, startupRuns: opts.startupRuns },
      fixture: {
        generator: 'logic-go/fixtures/symbols/perf/gen.mjs',
        root0SourceFiles: 750,
        root1SourceFiles: 250,
        totalSourceFiles: 1000,
        root0Bytes: s0.bytes,
        root1Bytes: s1.bytes,
        totalBytes: s0.bytes + s1.bytes,
        tagsEntries: tags.tags_entries,
        tagsBytes: tags.tags_file_bytes,
        deterministic: true,
      },
      commands: {
        generate: 'node logic-go/fixtures/symbols/perf/gen.mjs <tmp-root> <count>',
        bench: 'node bench/symbol-bench.mjs --json <json>',
        provenance: 'node bench/check-symbol-provenance.mjs',
      },
      metrics,
    }
  }
  finally {
    Fs.rmSync(tmpRoot, { recursive: true, force: true })
  }
  if (opts.json) {
    Fs.mkdirSync(Path.dirname(opts.json), { recursive: true })
    Fs.writeFileSync(opts.json, JSON.stringify(result, null, 2) + '\n')
    console.log('symbol-bench: json=' + opts.json)
  }
  const m = result.metrics
  console.log('symbol-bench: PASS fixture source_files=' + result.fixture.totalSourceFiles +
    ' bytes=' + result.fixture.totalBytes + ' tags_entries=' + result.fixture.tagsEntries)
  console.log('symbol-bench: index cold_build_ms=' + m.index.cold_build_ms +
    ' def_p50_ms=' + m.index.warm.definition.p50_ms + ' def_p95_ms=' + m.index.warm.definition.p95_ms +
    ' refs_p50_ms=' + m.index.warm.references.p50_ms + ' ws_p50_ms=' + m.index.warm.workspace_symbol.p50_ms +
    ' inc_p95_ms=' + m.index.incremental.p95_ms + ' cache_warm_ms=' + m.index.cache.warm_start_ms)
  console.log('symbol-bench: tags cold_load_ms=' + m.tags.cold_load_ms +
    ' warm_p50_ms=' + m.tags.warm.p50_ms + ' warm_p95_ms=' + m.tags.warm.p95_ms +
    ' invalidation_ms=' + m.tags.invalidation_ms)
  console.log('symbol-bench: service idle_cpu_pct=' + m.index.idle.cpu_pct +
    ' idle_rss_kb=' + m.index.idle.rss_kb + ' active_cpu_pct=' + m.index.active.cpu_pct +
    ' active_rss_kb=' + m.index.active.rss_kb +
    ' startup_spawn_hello_ms=' + m.startup.configured_unused.spawn_hello_ms +
    ' startup_plain_spawn_hello_ms=' + m.startup.unconfigured.spawn_hello_ms)
  const failedGates = Object.keys(m.gates).filter(k => !m.gates[k])
  if (failedGates.length > 0) {
    console.error('symbol-bench: FAIL gates ' + failedGates.join(','))
    Process.exitCode = 1
  }
  else {
    console.log('symbol-bench: PASS all budget gates (' + Object.keys(m.gates).length + ')')
  }
}

main().catch(err => {
  console.error('symbol-bench: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
