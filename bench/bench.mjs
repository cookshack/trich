#!/usr/bin/env node

// Benchmark harness for trich (M0-T2).
//
// Measures commands repeatedly and reports median/min/max wall time, optional
// marker time (eg exec -> first present / Ready!), sampled peak RSS and sampled
// process-tree CPU. Every metric is kept separate (D9): cold startup, warm
// startup, restore/reattach, rebuild/test loop, and host load under parallel
// synthetic jobs.
//
// The harness never fabricates a measurement. Presets whose implementation does
// not exist yet report `blocked` with the reason and the paths checked.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const toolUrl = Url.fileURLToPath(import.meta.url)
const benchDir = Path.dirname(toolUrl)
const harnessRoot = Path.dirname(benchDir)
const rootDir = Process.env.TRICH_BENCH_ROOT
                ? Path.resolve(Process.env.TRICH_BENCH_ROOT)
                : harnessRoot
const electronRoot = Process.env.TRICH_ELECTRON_ROOT
                     ? Path.resolve(Process.env.TRICH_ELECTRON_ROOT)
                     : Path.join(Os.homedir(), 'src', 'bred')
const electronBin = Path.join(electronRoot, 'node_modules', 'electron', 'dist', 'electron')
const argvFilter = Path.join(benchDir, 'electron-headless-argv.cjs')
const pageSize = 4096
const clockTicks = 100
const activeGroups = new Set()
const tempDirs = new Set()
const knownSecrets = []

let cleaned = 0

function round
(value, digits = 1) {
  let scale

  scale = 10 ** digits
  return Math.round(value * scale) / scale
}

function ms
(value) {
  return ((typeof value == 'number') && Number.isFinite(value)) ? round(value, 1) : null
}

function mib
(bytes) {
  return ((typeof bytes == 'number') && Number.isFinite(bytes)) ? round(bytes / 1048576, 1) : null
}

function sleep
(msToSleep) {
  return new Promise(resolve => setTimeout(resolve, msToSleep))
}

function cleanup
() {
  if (cleaned)
    return
  cleaned = 1
  for (let pid of activeGroups) {
    try {
      Process.kill(-pid, 'SIGKILL')
    }
    catch {
    }
  }
  for (let dir of tempDirs) {
    try {
      Fs.rmSync(dir, { recursive: true, force: true })
    }
    catch {
    }
  }
}

Process.on('exit', cleanup)
for (let sig of [ 'SIGINT', 'SIGTERM' ]) {
  Process.on(sig, () => {
                      cleanup()
                      Process.exit(128)
                    })
}

function killGroup
(pid, sig = 'SIGTERM') {
  try {
    Process.kill(-pid, sig)
  }
  catch {
    try {
      Process.kill(pid, sig)
    }
    catch {
    }
  }
}

function readCpuStat
() {
  try {
    let parts, nums, idle, total

    parts = Fs.readFileSync('/proc/stat', 'utf8').split('\n')[ 0 ].trim().split(/\s+/)
    if (parts[ 0 ] != 'cpu')
      return null
    nums = parts.slice(1).map(Number)
    idle = (nums[ 3 ] || 0) + (nums[ 4 ] || 0)
    total = nums.reduce((a, b) => a + (Number.isFinite(b) ? b : 0), 0)
    return { total, idle, busy: total - idle }
  }
  catch {
    return null
  }
}

function scanProcs
() {
  let map

  map = new Map()
  let names = []
  try {
    names = Fs.readdirSync('/proc')
  }
  catch {
    return map
  }
  for (let name of names) {
    let pid, text, close, fields

    if ((/^[0-9]+$/).test(name) == 0)
      continue
    pid = Number(name)
    try {
      text = Fs.readFileSync('/proc/' + name + '/stat', 'utf8')
    }
    catch {
      continue
    }
    close = text.lastIndexOf(')')
    if (close < 0)
      continue
    fields = text.slice(close + 2).trim().split(/\s+/)
    // After comm: [0]=state [1]=ppid [2]=pgrp ... [11]=utime [12]=stime ...
    // ... [21]=rss (pages).
    if (fields.length < 22)
      continue
    map.set(pid, { pid,
                   ppid: Number(fields[ 1 ]),
                   pgrp: Number(fields[ 2 ]),
                   utime: Number(fields[ 11 ]),
                   stime: Number(fields[ 12 ]),
                   rssBytes: Number(fields[ 21 ]) * pageSize })
  }
  return map
}

function treeForRoot
(rootPid, procs) {
  let tree, changed

  tree = new Set()
  if (procs.has(rootPid))
    tree.add(rootPid)
  for (let [ pid, p ] of procs)
    if (p.pgrp == rootPid)
      tree.add(pid)
  changed = 1
  while (changed) {
    changed = 0
    for (let [ pid, p ] of procs) {
      if ((tree.has(pid) == 0) && tree.has(p.ppid)) {
        tree.add(pid)
        changed = 1
      }
    }
  }
  return tree
}

function sampleRoot
(rootPid, procs, state) {
  let tree, rss

  tree = treeForRoot(rootPid, procs)
  rss = 0
  for (let pid of tree) {
    let p, ticks

    p = procs.get(pid)
    ticks = p.utime + p.stime
    rss += p.rssBytes
    if ((state.seenCpu.get(pid) || 0) < ticks)
      state.seenCpu.set(pid, ticks)
  }
  if (rss > state.peakRssBytes)
    state.peakRssBytes = rss
  state.lastRssBytes = rss
  return rss
}

function cpuMsOf
(state) {
  let ticks

  ticks = 0
  for (let value of state.seenCpu.values())
    ticks += value
  return ticks * 1000 / clockTicks
}

function cpuPercentOf
(cpuMsValue, wallMsValue) {
  if ((wallMsValue || 0) <= 0)
    return null
  return round(cpuMsValue / wallMsValue * 100, 1)
}

function makeState
() {
  return { seenCpu: new Map(), peakRssBytes: 0, lastRssBytes: 0 }
}

function makeTempRoot
(prefix) {
  let dir

  dir = Fs.mkdtempSync(Path.join(Os.tmpdir(), prefix))
  tempDirs.add(dir)
  return dir
}

function removeTempRoot
(dir) {
  if (dir == 0)
    return
  try {
    Fs.rmSync(dir, { recursive: true, force: true })
  }
  catch {
  }
  tempDirs.delete(dir)
}

function addNodeOptions
(env, extra) {
  let existing

  existing = env.NODE_OPTIONS || ''
  if (existing.length)
    return existing + ' ' + extra
  return extra
}

function setNice
(pid, nice) {
  if ((nice || 0) <= 0)
    return
  try {
    Os.setPriority(pid, nice)
  }
  catch {
  }
}

function tailLines
(lines, count = 12) {
  return lines.slice(-count).map(l => l.text)
}

function runOnce
(spec) {
  return new Promise(resolve => {
    let child, state, startedNs, lines, buffers, lineCount, markerMs, stopMs, stopReason,
        timedOut, spawnError, stopping, timeoutTimer, sampleTimer, termTimer, killTimer,
        finish, resolved, finishOnce

    state = makeState()
    lines = []
    buffers = { stdout: '', stderr: '' }
    lineCount = 0
    markerMs = null
    stopMs = null
    stopReason = null
    timedOut = 0
    spawnError = null
    stopping = 0
    resolved = 0
    startedNs = Process.hrtime.bigint()

    function elapsedMs
    () {
      return Number(Process.hrtime.bigint() - startedNs) / 1e6
    }

    function addLine
    (stream, text) {
      let elapsed, entry, action

      elapsed = elapsedMs()
      lineCount++
      if (lines.length < 500)
        lines.push({ stream, text, elapsed: ms(elapsed) })
      entry = { elapsedMs: elapsed }
      if (spec.onLine)
        action = spec.onLine(text, elapsed, entry)
      if (spec.markerRegex && markerMs == null && spec.markerRegex.test(text))
        markerMs = elapsed
      if ((markerMs == null) && (entry.markerMs != null))
        markerMs = entry.markerMs
      if ((action == 1) || (spec.stopRegex && spec.stopRegex.test(text))) {
        if (stopMs == null) {
          stopMs = elapsed
          stopReason = 'marker'
        }
        stopGroup()
      }
      else if (stopReason == null && entry.stop) {
        stopMs = elapsed
        stopReason = entry.stop
        stopGroup()
      }
    }

    function onData
    (stream, chunk) {
      let text, parts

      buffers[ stream ] += chunk.toString()
      parts = buffers[ stream ].split('\n')
      buffers[ stream ] = parts.pop()
      for (let part of parts)
        addLine(stream, part.replace(/\r$/, ''))
    }

    function sampleNow
    () {
      let procs

      if (child.pid == null)
        return
      procs = scanProcs()
      sampleRoot(child.pid, procs, state)
    }

    function stopGroup
    () {
      if (stopping || (child.pid == null))
        return
      stopping = 1
      sampleNow()
      if (stopReason == 'timeout') {
        killGroup(child.pid, 'SIGTERM')
        termTimer = setTimeout(() => {
                                    killGroup(child.pid, 'SIGKILL')
                                  }, spec.graceMs || 300)
        termTimer.unref()
      }
      else {
        // Marker stop is intentional teardown after the measurement; do not
        // let graceful shutdown delay the harness or leave child processes.
        killGroup(child.pid, 'SIGKILL')
      }
    }

    function clearTimers
    () {
      clearTimeout(timeoutTimer)
      clearTimeout(termTimer)
      clearTimeout(killTimer)
      clearInterval(sampleTimer)
    }

    function finishWith
    (record) {
      if (resolved)
        return
      resolved = 1
      clearTimers()
      if (child && (child.pid != null))
        activeGroups.delete(child.pid)
      resolve(record)
    }

    function settle
    (code, signal) {
      let wallMsValue, ok, error, requireMarker, markerMatched, stopMatched

      if (buffers.stdout.length)
        addLine('stdout', buffers.stdout.replace(/\r$/, ''))
      if (buffers.stderr.length)
        addLine('stderr', buffers.stderr.replace(/\r$/, ''))
      if (stopReason == 'timeout')
        wallMsValue = elapsedMs()
      else
        wallMsValue = elapsedMs()
      requireMarker = Boolean(spec.markerRegex || spec.stopRegex || spec.onLine)
      markerMatched = Boolean((markerMs != null) || (stopMs != null))
      stopMatched = Boolean((spec.stopRegex == null) || (stopMs != null))
      ok = 1
      error = null
      if (spawnError) {
        ok = 0
        error = 'spawn failed: ' + spawnError.message
      }
      else if (timedOut) {
        ok = 0
        error = 'timeout after ' + spec.timeoutMs + 'ms'
      }
      else if (requireMarker && (markerMatched == 0)) {
        ok = 0
        error = 'marker not seen before exit (code=' + code + ', signal=' + signal + ')'
      }
      else if (requireMarker && (stopMatched == 0)) {
        ok = 0
        error = 'stop marker not seen before exit (code=' + code + ', signal=' + signal + ')'
      }
      else if ((requireMarker == 0) && (spec.allowNonzero != 1) && (code != 0)) {
        ok = 0
        error = 'exit code ' + code
      }

      let record, extra

      record = { status: ok ? 'ok' : 'failed',
                 ok: ok,
                 error,
                 exitCode: code,
                 signal: signal || null,
                 timedOut: timedOut ? 1 : 0,
                 stopReason: stopReason || 'exit',
                 wallMs: ms(wallMsValue),
                 markerMs: ms(markerMs),
                 stopMs: ms(stopMs),
                 cpuMs: ms(cpuMsOf(state)),
                 cpuPct: null,
                 peakRssBytes: Math.round(state.peakRssBytes),
                 peakRssMiB: mib(state.peakRssBytes),
                 lineCount }
      record.cpuPct = cpuPercentOf(record.cpuMs, record.markerMs || record.wallMs)
      extra = spec.collect ? spec.collect() : null
      if (extra && (typeof extra == 'object'))
        Object.assign(record, extra)
      if (ok == 0)
        record.tail = tailLines(lines)
      finishWith(record)
    }

    finish = settle
    finishOnce = finish

    child = spawn(spec.command, spec.args,
                  { cwd: spec.cwd || rootDir,
                    env: spec.env || { ...Process.env },
                    detached: true,
                    stdio: [ 'ignore', 'pipe', 'pipe' ] })
    if (child.pid != null)
      activeGroups.add(child.pid)
    setNice(child.pid, spec.nice || 0)

    child.stdout.on('data', chunk => onData('stdout', chunk))
    child.stderr.on('data', chunk => onData('stderr', chunk))
    child.on('error', err => {
                 spawnError = err
                 clearTimers()
                 finishOnce(null, null)
               })
    child.on('close', (code, signal) => {
                 if (stopReason != null) {
                   // Ensure descendants in the group are gone before resolving.
                   killGroup(child.pid, 'SIGKILL')
                 }
                 finishOnce(code, signal)
               })

    timeoutTimer = setTimeout(() => {
                                        timedOut = 1
                                        if (stopReason == null)
                                          stopReason = 'timeout'
                                        stopGroup()
                                      }, spec.timeoutMs || 15000)
    sampleTimer = setInterval(() => {
                                        if (resolved == 0)
                                          sampleNow()
                                      }, spec.sampleMs || 50)
    // Capture a sample immediately after spawn, then let the loop run.
    setImmediate(() => {
                       if (resolved == 0) {
                         try {
                           sampleNow()
                         }
                         catch {
                         }
                       }
                     })
  })
}

function statsOf
(values) {
  let nums

  nums = values.filter(v => (typeof v == 'number') && Number.isFinite(v)).sort((a, b) => a - b)
  if (nums.length == 0)
    return null
  let mid, median

  mid = Math.floor(nums.length / 2)
  if ((nums.length % 2) == 0)
    median = (nums[ mid - 1 ] + nums[ mid ]) / 2
  else
    median = nums[ mid ]
  return { min: ms(nums[ 0 ]),
           median: ms(median),
           max: ms(nums[ nums.length - 1 ]),
           n: nums.length }
}

function summarizeRuns
(runs) {
  let okRuns, fields, summary

  okRuns = runs.filter(r => r.ok)
  fields = [ 'wallMs', 'markerMs', 'cpuMs', 'peakRssBytes' ]
  summary = { runs: runs.length, ok: okRuns.length, failed: runs.length - okRuns.length }
  for (let field of fields) {
    let values

    values = okRuns.map(r => r[ field ]).filter(v => typeof v == 'number')
    summary[ field ] = statsOf(values)
  }
  return summary
}

function formatValue
(field, value) {
  if (value == null)
    return '-'
  if (field == 'peakRssBytes')
    return mib(value) + ' MiB'
  if (field == 'cpuMs' || field == 'wallMs' || field == 'markerMs' || field == 'hostBusyPct')
    return value + (field == 'hostBusyPct' ? '%' : ' ms')
  return String(value)
}

function printableSummary
(summary, labelFor = {}) {
  let rows, keys

  keys = [ [ 'markerMs', labelFor.markerMs || 'marker ms' ],
           [ 'wallMs', 'wall ms' ],
           [ 'cpuMs', 'cpu ms' ],
           [ 'peakRssBytes', 'peak RSS' ] ]
  rows = []
  for (let [ key, label ] of keys) {
    let s

    s = summary[ key ]
    if (s == null)
      continue
    rows.push({ label,
                median: formatValue(key, s.median),
                min: formatValue(key, s.min),
                max: formatValue(key, s.max) })
  }
  return rows
}

function printResult
(result) {
  let rows

  console.log('\n' + result.name + (result.target ? ' [' + result.target + ']' : ''))
  console.log('  status: ' + result.status +
              '  runs: ' + (result.summary ? result.summary.ok + '/' + result.summary.runs : '-') +
              (result.reason ? '  reason: ' + result.reason : ''))
  if (result.summary) {
    rows = printableSummary(result.summary, result.labels || {})
    if ((result.target == 'host-load') && result.summary) {
      let m

      if (result.summary.hostBusyPct) {
        m = result.summary.hostBusyPct
        rows.push({ label: 'host busy %',
                    median: m.median + '%',
                    min: m.min + '%',
                    max: m.max + '%' })
      }
      if (result.summary.peakAggregateRssMiB) {
        m = result.summary.peakAggregateRssMiB
        rows.push({ label: 'job RSS',
                    median: m.median + ' MiB',
                    min: m.min + ' MiB',
                    max: m.max + ' MiB' })
      }
      if (result.summary.totalJobCpuMs) {
        m = result.summary.totalJobCpuMs
        rows.push({ label: 'job CPU',
                    median: m.median + ' ms',
                    min: m.min + ' ms',
                    max: m.max + ' ms' })
      }
    }
    if (rows.length) {
      console.log('  ' + 'metric'.padEnd(14) + 'median'.padStart(12) + 'min'.padStart(12) + 'max'.padStart(12))
      for (let row of rows)
        console.log('  ' + row.label.padEnd(14) + row.median.padStart(12) + row.min.padStart(12) + row.max.padStart(12))
    }
  }
  if (result.hostReady && result.hostReady.median != null) {
    const h = result.hostReady

    console.log('  host ready ms  median=' + h.median + ' min=' + h.min + ' max=' + h.max)
  }
  if (result.stageSummary && Object.keys(result.stageSummary).length) {
    console.log('  launcher stages: delta median/max ms, cumulative median ms')
    for (let [ name, st ] of Object.entries(result.stageSummary)) {
      const d = st.delta || {}
      const m = st.ms || {}

      console.log('    ' + name.padEnd(22) + String(d.median == null ? '-' : d.median).padStart(9) +
                  String(d.max == null ? '-' : d.max).padStart(9) +
                  String(m.median == null ? '-' : m.median).padStart(11))
    }
  }
  if (result.hostLoad && result.hostLoad.loadavgBefore) {
    console.log('  host loadavg: before=' + result.hostLoad.loadavgBefore.join('/') +
                ' after=' + result.hostLoad.loadavgAfter.join('/'))
  }
  if (result.note)
    console.log('  note: ' + result.note)
}

function machineContext
() {
  let cpuModel, memTotal, loadavg, gitHead, gitStatus

  cpuModel = null
  try {
    let line

    line = Fs.readFileSync('/proc/cpuinfo', 'utf8').split('\n').find(l => l.startsWith('model name'))
    if (line)
      cpuModel = line.split(':').slice(1).join(':').trim()
  }
  catch {
  }
  memTotal = null
  try {
    let m

    m = Fs.readFileSync('/proc/meminfo', 'utf8').match(/^MemTotal:\s+(\d+) kB/m)
    if (m)
      memTotal = Number(m[ 1 ]) * 1024
  }
  catch {
  }
  loadavg = Os.loadavg().map(v => round(v, 2))
  gitHead = null
  gitStatus = null
  const sourceCommit = (Process.env.TRICH_BENCH_SOURCE_COMMIT || '').trim()
  let sourceTree = null
  let harnessHead = null
  let harnessStatus = null
  try {
    let h, s

    if (sourceCommit.length) {
      const full = /^[0-9a-f]{40}$/.test(sourceCommit)
      const exists = spawnSync('git', [ '-C', harnessRoot, 'cat-file', '-e', sourceCommit + '^{commit}' ],
                               { encoding: 'utf8' })
      const mainReach = spawnSync('git', [ '-C', harnessRoot, 'merge-base', '--is-ancestor', sourceCommit, 'main' ],
                                  { encoding: 'utf8' })
      const treeDiff = spawnSync('git', [ '-C', harnessRoot, '--work-tree=' + rootDir,
                                          'diff', '--quiet', sourceCommit, '--', 'trich' ],
                                 { encoding: 'utf8' })
      if (!full || exists.status != 0 || mainReach.status != 0 || treeDiff.status != 0)
        throw new Error('invalid TRICH_BENCH_SOURCE_COMMIT/tree provenance (exists=' +
                        exists.status + ' main=' + mainReach.status + ' diff=' + treeDiff.status + ')')
      gitHead = sourceCommit
      gitStatus = 'clean'
      sourceTree = 'git-archive-verified'
      const hh = spawnSync('git', [ '-C', harnessRoot, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })
      const hs = spawnSync('git', [ '-C', harnessRoot, 'status', '--porcelain' ], { encoding: 'utf8' })
      if (hh.status == 0 && hh.stdout)
        harnessHead = hh.stdout.trim()
      if (hs.status == 0)
        harnessStatus = (hs.stdout || '').trim().length ? 'dirty' : 'clean'
    }
    else {
      h = spawnSync('git', [ '-C', rootDir, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })
      if ((h.status == 0) && h.stdout)
        gitHead = h.stdout.trim()
      s = spawnSync('git', [ '-C', rootDir, 'status', '--porcelain' ], { encoding: 'utf8' })
      if (s.status == 0)
        gitStatus = (s.stdout || '').trim().length ? 'dirty' : 'clean'
    }
  }
  catch (err) {
    if (sourceCommit.length)
      throw err
  }
  return { timestamp: new Date().toISOString(),
           hostname: Os.hostname(),
           platform: Os.platform(),
           release: Os.release(),
           arch: Os.arch(),
           cpus: Os.cpus().length,
           cpuModel,
           memTotalBytes: memTotal,
           loadavgAtStart: loadavg,
           node: Process.version,
           display: Process.env.DISPLAY ? 'set' : 'unset',
           wayland: Process.env.WAYLAND_DISPLAY ? 'set' : 'unset',
           headlessOzone: (Process.env.DISPLAY || Process.env.WAYLAND_DISPLAY) ? 0 : 1,
           gitHead,
           gitStatus,
           ...(sourceTree == null ? {} : { sourceTree, harnessHead, harnessStatus }) }
}

async function runSeries
(config) {
  let runs, i, total, result, record

  runs = []
  total = (config.warmup || 0) + config.runs
  for (i = 0; i < total; i++) {
    let warmup, label

    warmup = i < (config.warmup || 0)
    label = warmup ? 'warmup' : ('run ' + (i - (config.warmup || 0) + 1) + '/' + config.runs)
    if (config.verbose)
      console.error(config.name + ': ' + label)
    record = await runOnce(config.runSpec)
    record.warmup = warmup ? 1 : 0
    if (warmup == 0)
      runs.push(record)
    if (config.verbose && record.ok == 0)
      console.error(config.name + ': ' + label + ' failed: ' + record.error)
  }
  result = { name: config.name,
             target: config.target,
             status: 'ok',
             labels: config.labels || {},
             summary: summarizeRuns(runs),
             runs }
  if (runs.length == 0) {
    result.status = 'failed'
    result.reason = 'no runs'
  }
  else if (result.summary.ok == 0) {
    result.status = 'failed'
    result.reason = runs[ 0 ].error || 'all runs failed'
  }
  else if (result.summary.failed > 0) {
    result.status = 'partial'
    result.reason = result.summary.failed + ' run(s) failed'
  }
  if (config.note)
    result.note = config.note
  return result
}

function waitForFile
(path, timeoutMs) {
  const started = Date.now()

  return new Promise(resolve => {
    const tick = () => {
      if (Fs.existsSync(path))
        resolve(true)
      else if (Date.now() - started >= timeoutMs)
        resolve(false)
      else
        setTimeout(tick, 25)
    }

    tick()
  })
}

function waitChildExit
(child, timeoutMs) {
  return new Promise(resolve => {
    if (!child || child.exitCode != null || child.signalCode != null) {
      resolve(1)
      return
    }
    let done = 0
    const timer = setTimeout(() => {
      if (done)
        return
      done = 1
      resolve(0)
    }, timeoutMs)

    child.once('exit', () => {
      if (done)
        return
      done = 1
      clearTimeout(timer)
      resolve(1)
    })
  })
}

async function startBenchDisplay
(tempRoot, opts) {
  if (opts.useDisplay) {
    if (Process.env.WAYLAND_DISPLAY == null || Process.env.WAYLAND_DISPLAY.length == 0)
      throw new Error('--use-display requires WAYLAND_DISPLAY')
    return {
      env: { ...Process.env },
      meta: { mode: 'inherited',
              waylandDisplay: Process.env.WAYLAND_DISPLAY,
              xdgRuntimeDir: Process.env.XDG_RUNTIME_DIR || null },
      stop: async () => {},
    }
  }
  const runtime = Path.join(tempRoot, 'weston-runtime')
  const log = Path.join(tempRoot, 'weston.log')
  const socketName = 'wayland-bench'

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  // Spawn weston directly so detached's new process group is weston's own
  // group; wrapping it in setsid(1) makes setsid fork and leaves the real
  // compositor outside the group we later kill.
  const child = spawn('weston', [
    '--backend=headless-backend.so',
    '--socket=' + socketName,
    '--use-pixman',
    '--no-config',
    '--idle-time=0',
    '--width=1024',
    '--height=640',
    '--log=' + log,
  ], {
    env: { ...Process.env, XDG_RUNTIME_DIR: runtime },
    stdio: 'ignore',
    detached: true,
  })

  if (child.pid != null)
    activeGroups.add(child.pid)
  const sock = Path.join(runtime, socketName)
  const ready = await waitForFile(sock, 5000)

  if (ready == 0) {
    killGroup(child.pid, 'SIGKILL')
    throw new Error('headless weston socket did not appear: ' + sock)
  }
  // Let Weston finish compositor initialization before timing any client.
  await sleep(250)
  return {
    env: { ...Process.env,
           XDG_RUNTIME_DIR: runtime,
           WAYLAND_DISPLAY: socketName },
    meta: { mode: 'headless-weston', socket: socketName },
    stop: async () => {
      killGroup(child.pid, 'SIGTERM')
      await waitChildExit(child, 1500)
      killGroup(child.pid, 'SIGKILL')
      if (child.pid != null)
        activeGroups.delete(child.pid)
    },
  }
}

function launcherStageParser
(record, stopOnReady = true, onReady = null, onConfigWrite = null) {
  return (line, elapsed, entry) => {
    let m

    if (line.startsWith('trich: warning:')) {
      const codes = record.warningCodes || (record.warningCodes = [])
      const add = code => {
        if (codes.includes(code) == 0)
          codes.push(code)
      }

      if (/profile init uses deprecated init\.mjs/.test(line))
        add('legacy_init_mjs_deprecated')
      if ((m = line.match(/profile config warning: ([A-Za-z0-9_]+)/)))
        add(m[ 1 ])
      if ((m = line.match(/profile config unavailable \(([A-Za-z0-9_]+)\)/)))
        add('unavailable_' + m[ 1 ])
      if (/global option store unavailable/.test(line))
        add('global_option_store_unavailable')
      return 0
    }
    if ((m = line.match(/^trich: timing stage=([a-z_]+) ms=([0-9.]+) delta=([0-9.]+)(?: (.*))?$/))) {
      const detail = {}

      for (const key of [ 'rebuilt', 'live', 'started', 'code' ]) {
        const dm = (m[ 4 ] || '').match(new RegExp('(?:^|\\s)' + key + '=([^\\s]+)'))

        if (dm)
          detail[ key ] = dm[ 1 ].replace(/^"|"$/g, '')
      }
      record.stages = record.stages || {}
      record.stages[ m[ 1 ] ] = { ms: Number(m[ 2 ]), delta: Number(m[ 3 ]), ...detail }
      if (m[ 1 ] == 'profile_config_write' && onConfigWrite)
        onConfigWrite(record)
      return 0
    }
    if ((m = line.match(/^stage ready ms=([0-9.]+) /))) {
      record.hostReadyMs = Number(m[ 1 ])
      entry.markerMs = elapsed
      if (onReady)
        onReady(record)
      if (stopOnReady) {
        entry.stop = 'ready'
        return 1
      }
    }
    return 0
  }
}

function summarizeStages
(runs) {
  const order = []
  const values = {}

  for (const run of runs) {
    if (run.ok == 0 || run.stages == null)
      continue
    for (const name of Object.keys(run.stages)) {
      if (values[ name ] == null) {
        values[ name ] = { delta: [], ms: [] }
        order.push(name)
      }
      values[ name ].delta.push(run.stages[ name ].delta)
      values[ name ].ms.push(run.stages[ name ].ms)
    }
  }
  const out = {}

  for (const name of order)
    out[ name ] = { delta: statsOf(values[ name ].delta),
                    ms: statsOf(values[ name ].ms) }
  return out
}

function noteRuntimeSecret
(runtime, secrets) {
  try {
    const text = Fs.readFileSync(Path.join(runtime, 'token'), 'utf8').trim()

    if (text.length == 0)
      return
    if (secrets.includes(text) == 0)
      secrets.push(text)
    if (knownSecrets.includes(text) == 0)
      knownSecrets.push(text)
  }
  catch {
  }
}

function displayPath
(path) {
  let abs, rel

  if (path == null)
    return null
  abs = Path.resolve(rootDir, path)
  rel = Path.relative(rootDir, abs)
  if (rel.length > 0 && rel.startsWith('..') == 0 && Path.isAbsolute(rel) == 0)
    return rel.split(Path.sep).join('/')
  return Path.basename(abs)
}

function launcherTarget
(opts) {
  const launcher = opts.launcher || Path.join(rootDir, 'bin', 'trich')
  const rel = Path.relative(rootDir, Path.resolve(rootDir, launcher))
  const inside = rel.length > 0 && rel.startsWith('..') == 0 && Path.isAbsolute(rel) == 0

  return { variant: opts.launcherLabel || (inside ? 'current' : 'custom'),
           path: displayPath(launcher) }
}

function redactString
(text, secrets) {
  let out = text
  let found = 0

  for (const token of secrets) {
    if (token.length > 0 && out.includes(token)) {
      out = out.split(token).join('[redacted]')
      found += 1
    }
  }
  return { text: out, found }
}

function redactSecretsInPlace
(value, secrets) {
  let count = 0

  if (secrets.length == 0)
    return 0
  if (typeof value == 'string')
    return redactString(value, secrets).found
  if (Array.isArray(value)) {
    for (let i = 0; i < value.length; i++) {
      if (typeof value[ i ] == 'string') {
        let r

        r = redactString(value[ i ], secrets)
        value[ i ] = r.text
        count += r.found
      }
      else
        count += redactSecretsInPlace(value[ i ], secrets)
    }
    return count
  }
  if (value != null && typeof value == 'object') {
    for (const key of Object.keys(value)) {
      const keyResult = redactString(key, secrets)
      const child = value[ key ]

      if (keyResult.text != key) {
        delete value[ key ]
        value[ keyResult.text ] = child
      }
      count += keyResult.found
      if (typeof child == 'string') {
        const r = redactString(child, secrets)

        value[ keyResult.text ] = r.text
        count += r.found
      }
      else
        count += redactSecretsInPlace(child, secrets)
    }
  }
  return count
}

function stopLauncherService
(launcher, runtime, env, restoreFile = null, noRestoreSave = true) {
  const args = [ 'stop', '--runtime', runtime ]

  if (noRestoreSave)
    args.push('--no-restore-save')
  if (restoreFile != null)
    args.push('--restore-file', restoreFile)
  const r = spawnSync(launcher, args, { encoding: 'utf8', timeout: 5000, env })

  return r.status == 0
}

function seedLauncherProfile
(profileDir, env) {
  const bin = Path.join(rootDir, 'bin', 'trich-profile.mjs')
  const r = spawnSync(Process.execPath, [
    bin, '--profile', 'Main', '--profile-dir', profileDir,
    'window', 'set', '--width', '420', '--height', '200',
  ], { encoding: 'utf8', timeout: 5000, env })

  if (r.status != 0)
    throw new Error('cannot seed launcher profile: ' + ((r.stderr || '') + (r.stdout || '')).trim())
}

function profileStoreSignature
(profileDir) {
  const file = Path.join(profileDir, 'profile.json')

  try {
    const data = Fs.readFileSync(file)

    return { exists: 1, bytes: data.length,
             sha256: Crypto.createHash('sha256').update(data).digest('hex') }
  }
  catch {
    return { exists: 0, bytes: 0, sha256: null }
  }
}

function profileStoreChanged
(before, after) {
  return before.exists != after.exists || before.bytes != after.bytes ||
    before.sha256 != after.sha256
}

function safeProfileConfigSummary
(file) {
  let data

  try {
    data = Fs.readFileSync(file)
  }
  catch (err) {
    return { present: 0, bytes: 0,
             reason: err && err.code == 'ENOENT' ? 'missing' : 'unreadable' }
  }
  const out = { present: 1, bytes: data.length,
                sha256: Crypto.createHash('sha256').update(data).digest('hex') }
  let doc

  try {
    doc = JSON.parse(data.toString())
  }
  catch {
    out.parse_error = 1
    return out
  }
  const arrLen = v => Array.isArray(v) ? v.length : 0
  const mapLen = v => v != null && typeof v == 'object' && Array.isArray(v) == 0
                   ? Object.keys(v).length : 0
  const safeCode = c => typeof c == 'string' && /^[A-Za-z0-9_]+$/.test(c)
  const warnings = []

  if (Array.isArray(doc.warnings)) {
    for (const w of doc.warnings) {
      if (w && safeCode(w.code) && warnings.includes(w.code) == 0)
        warnings.push(w.code)
    }
  }
  const initBase = typeof doc.init_file == 'string' ? Path.basename(doc.init_file) : null

  out.schema = typeof doc.schema == 'string' && /^[a-z0-9\/-]+$/i.test(doc.schema)
               ? doc.schema : null
  out.profile = typeof doc.profile == 'string' && /^[A-Za-z]+$/.test(doc.profile)
                ? doc.profile : null
  out.init_file_basename = initBase && /^(?:init\.json|init\.mjs)$/.test(initBase)
                           ? initBase : null
  out.options = mapLen(doc.options)
  out.option_meta = mapLen(doc.option_meta)
  out.commands = arrLen(doc.commands)
  out.bindings = arrLen(doc.bindings)
  out.places = arrLen(doc.places)
  out.roots = arrLen(doc.roots)
  out.warnings = warnings.sort()
  return out
}

function summarizeProfileConfig
(runs) {
  const present = runs.filter(r => r.profileConfig && r.profileConfig.present == 1)
  const out = {
    present_runs: present.length,
    bytes: statsOf(present.map(r => r.profileConfig.bytes)),
    sha256: [ ...new Set(present.map(r => r.profileConfig.sha256).filter(Boolean)) ].sort(),
    warnings: [ ...new Set(present.flatMap(r => r.profileConfig.warnings || [])) ].sort(),
    init_file_basename: [ ...new Set(present.map(r => r.profileConfig.init_file_basename)
                                            .filter(Boolean)) ].sort(),
  }

  if (present.length) {
    const p = present[0].profileConfig

    out.schema = p.schema || null
    out.profile = p.profile || null
    out.options = p.options || 0
    out.option_meta = p.option_meta || 0
    out.commands = p.commands || 0
    out.bindings = p.bindings || 0
    out.places = p.places || 0
    out.roots = p.roots || 0
  }
  return out
}

function summarizeWarnings
(runs) {
  const counts = {}

  for (const r of runs) {
    for (const code of r.warningCodes || [])
      counts[code] = (counts[code] || 0) + 1
  }
  return { codes: Object.keys(counts).sort(), counts }
}

function resultHasSecret
(result, secrets) {
  if (secrets.length == 0)
    return false
  const text = JSON.stringify(result)

  return secrets.some(token => text.includes(token))
}

async function startupLauncher
(opts, scenario) {
  const launcher = opts.launcher || Path.join(rootDir, 'bin', 'trich')

  if (Fs.existsSync(launcher) == 0)
    return { name: opts.name || ('launcher-' + scenario),
             target: 'launcher-' + scenario,
             status: 'blocked',
             reason: 'missing launcher: ' + displayPath(launcher),
             runs: [] }
  const runs = opts.runs == null ? 5 : opts.runs
  const warmupCount = opts.warmup == null ? 1 : opts.warmup
  const timeoutMs = opts.timeout == null ? 30000 : opts.timeout
  const nice = opts.nice == null ? 10 : opts.nice
  const sampleMs = opts.sampleMs == null ? 50 : opts.sampleMs
  const tempRoot = makeTempRoot('trich-bench-launcher-')
  const display = await startBenchDisplay(tempRoot, opts)
  const configDir = Path.join(tempRoot, 'config')
  const homeDir = Path.join(tempRoot, 'home')
  const profileDir = Path.join(tempRoot, 'profile')
  const workDir = Path.join(tempRoot, 'work')
  const runtimeRoot = Path.join(tempRoot, 'runtime')
  const secrets = []
  const runRecords = []
  let warmRuntime = null

  Fs.mkdirSync(configDir, { recursive: true })
  Fs.mkdirSync(homeDir, { recursive: true })
  Fs.mkdirSync(workDir, { recursive: true })
  Fs.writeFileSync(Path.join(workDir, 'a.txt'), 'alpha\n')
  Fs.writeFileSync(Path.join(workDir, 'b.txt'), 'base-b\n')
  const baseEnv = { ...display.env,
                    XDG_CONFIG_HOME: configDir,
                    HOME: homeDir,
                    TRICH_NATIVE_TIMING: '1' }

  delete baseEnv.TRICH_NATIVE_PROFILE_DIR
  const baseArgs = [ '--work', workDir,
                     '--profile-dir', profileDir,
                     ...(opts.holdHost ? [] : [ '--exit-after-ready' ]),
                     '--width', '420', '--height', '200' ]
  let restoreFixture = null
  let restoreScript = null
  let setupError = null
  let profileInitInfo = { variant: 'absent', kind: null, basename: null,
                          bytes: 0, sha256: null }

  try {
    seedLauncherProfile(profileDir, baseEnv)
    if (opts.profileInit != null) {
      const src = Path.resolve(opts.profileInit)
      let st

      try {
        st = Fs.lstatSync(src)
      }
      catch (err) {
        throw new Error('cannot stat profile init: ' + String(err.code || err.message))
      }
      if (st.isFile() == 0 || st.isSymbolicLink())
        throw new Error('profile init must be a regular non-symlink file')
      const data = Fs.readFileSync(src)
      const basename = Path.basename(src)
      const kind = basename.endsWith('.json') ? 'init.json' : 'init.mjs'
      const dst = Path.join(profileDir, kind)

      Fs.writeFileSync(dst, data, { mode: 0o600 })
      Fs.chmodSync(dst, 0o600)
      profileInitInfo = {
        variant: opts.profileInitLabel || basename,
        kind,
        basename,
        bytes: data.length,
        sha256: Crypto.createHash('sha256').update(data).digest('hex'),
      }
    }
    if (scenario == 'restore') {
      restoreFixture = Path.join(tempRoot, 'restore-fixture.json')
      restoreScript = Path.join(workDir, 'restore-script.txt')
      Fs.writeFileSync(restoreScript,
        'open-file a.txt 1 1\ntext AAA\nsave\n' +
        'open-file b.txt 1 1 split vertical\ntext BBB\n')
      const fixtureRuntime = Path.join(runtimeRoot, 'fixture')
      const extra = {}
      const rec = await runOnce({
        command: launcher,
        args: [ '--runtime', fixtureRuntime, ...baseArgs,
                '--restore-file', restoreFixture, '--script', restoreScript ],
        cwd: rootDir,
        env: baseEnv,
        timeoutMs,
        nice,
        sampleMs,
        onLine: launcherStageParser(extra, false),
        collect: () => extra,
      })

      noteRuntimeSecret(fixtureRuntime, secrets)
      if (rec.ok == 0)
        throw new Error('restore fixture launch failed: ' + rec.error)
      if (stopLauncherService(launcher, fixtureRuntime, baseEnv, restoreFixture, false) == 0)
        throw new Error('restore fixture stop auto-save failed')
      if (Fs.existsSync(restoreFixture) == 0 || Fs.statSync(restoreFixture).size == 0)
        throw new Error('restore fixture was not written: ' + restoreFixture)
      baseArgs.push('--restore-file', restoreFixture)
    }
    if (scenario == 'warm') {
      warmRuntime = Path.join(runtimeRoot, 'warm')
      const extra = {}
      const rec = await runOnce({
        command: launcher,
        args: [ '--runtime', warmRuntime, ...baseArgs ],
        cwd: rootDir,
        env: baseEnv,
        timeoutMs,
        nice,
        sampleMs,
        onLine: launcherStageParser(extra),
        collect: () => extra,
      })

      if (rec.ok == 0)
        throw new Error('warm service setup failed: ' + rec.error)
    }
    const total = warmupCount + runs
    for (let i = 0; i < total; i++) {
      const warmup = i < warmupCount
      const runtime = scenario == 'warm'
                      ? warmRuntime
                      : Path.join(runtimeRoot, 'run-' + i)
      const extra = {}
      const env = { ...baseEnv }
      const loadBefore = Os.loadavg().map(v => round(v, 2))
      const cpuBefore = readCpuStat()
      const storeBefore = profileStoreSignature(profileDir)
      const captureProfileConfig = bucket => {
        if (bucket && bucket._profileConfig == null)
          bucket._profileConfig = safeProfileConfigSummary(Path.join(runtime, 'profile-config.json'))
      }

      if (opts.verbose)
        console.error((opts.name || ('launcher-' + scenario)) + ': ' +
                      (warmup ? 'warmup' : ('run ' + (i - warmupCount + 1) + '/' + runs)))
      const record = await runOnce({
        command: launcher,
        args: [ '--runtime', runtime, ...baseArgs ],
        cwd: rootDir,
        env,
        timeoutMs,
        nice,
        sampleMs,
        onLine: launcherStageParser(extra, true, captureProfileConfig, captureProfileConfig),
        collect: () => extra,
      })
      const cpuAfter = readCpuStat()
      const storeAfter = profileStoreSignature(profileDir)

      record.warmup = warmup ? 1 : 0
      record.loadavgBefore = loadBefore
      record.loadavgAfter = Os.loadavg().map(v => round(v, 2))
      record.hostBusyPct = null
      if (cpuBefore && cpuAfter) {
        const totalDelta = cpuAfter.total - cpuBefore.total
        const busyDelta = cpuAfter.busy - cpuBefore.busy

        if (totalDelta > 0)
          record.hostBusyPct = round(busyDelta / totalDelta * 100, 1)
      }
      record.profileStoreChanged = profileStoreChanged(storeBefore, storeAfter)
      record.profileStoreBytes = storeAfter.bytes
      record.profileConfig = opts.holdHost
        ? (extra._profileConfig || safeProfileConfigSummary(Path.join(runtime, 'profile-config.json')))
        : { present: 0, bytes: 0, reason: 'not-captured-exit-after-ready' }
      delete extra._profileConfig
      delete record._profileConfig
      noteRuntimeSecret(runtime, secrets)
      if (scenario != 'warm')
        stopLauncherService(launcher, runtime, baseEnv, restoreFixture, true)
      if (warmup == 0)
        runRecords.push(record)
      if (opts.verbose && record.ok == 0)
        console.error((opts.name || ('launcher-' + scenario)) + ': run failed: ' + record.error)
    }
  }
  catch (err) {
    setupError = err && err.message ? err.message : String(err)
  }
  finally {
    if (warmRuntime != null) {
      noteRuntimeSecret(warmRuntime, secrets)
      stopLauncherService(launcher, warmRuntime, baseEnv, null, true)
    }
    await display.stop()
    if (opts.keepTemp == 1)
      tempDirs.delete(tempRoot)
    else
      removeTempRoot(tempRoot)
  }
  const okRecords = runRecords.filter(r => r.ok)
  const result = {
    name: opts.name || ('launcher-' + scenario),
    target: 'launcher-' + scenario,
    status: 'ok',
    labels: { markerMs: 'ready ms' },
    summary: summarizeRuns(runRecords),
    hostReady: statsOf(okRecords.map(r => r.hostReadyMs)),
    stageSummary: summarizeStages(runRecords),
    warnings: summarizeWarnings(runRecords),
    profileConfigSummary: summarizeProfileConfig(runRecords),
    profileStoreSummary: {
      changed_runs: runRecords.filter(r => r.profileStoreChanged).length,
      zero_write_runs: runRecords.filter(r => r.profileStoreChanged == false).length,
      bytes: statsOf(runRecords.map(r => r.profileStoreBytes)),
    },
    runs: runRecords,
    config: { scenario,
              runs,
              warmup: warmupCount,
              timeoutMs,
              nice,
              sampleMs,
              width: 420,
              height: 200,
              launcher: launcherTarget(opts),
              profileInit: profileInitInfo,
              display: display.meta,
              keptTemp: opts.keepTemp ? tempRoot : null },
    hostLoad: { loadavgBefore: Os.loadavg().map(v => round(v, 2)),
                loadavgAfter: Os.loadavg().map(v => round(v, 2)) },
  }

  if (setupError != null) {
    result.status = 'failed'
    result.reason = setupError
  }
  else if (runRecords.length == 0) {
    result.status = 'failed'
    result.reason = 'no runs'
  }
  else if (result.summary.ok == 0) {
    result.status = 'failed'
    result.reason = runRecords[ 0 ].error || 'all runs failed'
  }
  else if (result.summary.failed > 0) {
    result.status = 'partial'
    result.reason = result.summary.failed + ' run(s) failed'
  }
  const redacted = redactSecretsInPlace(result, secrets)

  if (redacted > 0 || resultHasSecret(result, secrets)) {
    result.status = 'failed'
    result.reason = 'secret token leaked into benchmark result (redacted)'
    for (const run of result.runs)
      delete run.tail
  }
  result.note = 'launcher ' + scenario +
                ' end-to-end spawn-to-stage-ready; isolated runtime/work/profile; ' +
                'display=' + display.meta.mode
  return result
}

async function startupDirectHost
(opts) {
  const resolved = resolveNativeBin(opts.bin)

  if (resolved.bin == null)
    return { name: opts.name || 'direct-host',
             target: 'direct-host',
             status: 'blocked',
             reason: 'no native binary found; checked: '
                     + resolved.tried.map(displayPath).join(', '),
             runs: [] }
  const runs = opts.runs == null ? 5 : opts.runs
  const warmupCount = opts.warmup == null ? 1 : opts.warmup
  const tempRoot = makeTempRoot('trich-bench-direct-host-')
  const display = await startBenchDisplay(tempRoot, opts)
  let result

  try {
    result = await runSeries({
      name: opts.name || 'direct-host',
      target: 'direct-host',
      runs,
      warmup: warmupCount,
      verbose: opts.verbose,
      labels: { markerMs: 'ready ms' },
      runSpec: {
        command: resolved.bin,
        args: [ '--exit-after-ready', '--width', '420', '--height', '200' ],
        cwd: rootDir,
        env: { ...display.env, XDG_CONFIG_HOME: Path.join(tempRoot, 'config') },
        timeoutMs: opts.timeout == null ? 15000 : opts.timeout,
        nice: opts.nice == null ? 10 : opts.nice,
        sampleMs: opts.sampleMs == null ? 50 : opts.sampleMs,
        markerRegex: /^stage ready /,
        stopRegex: /^stage ready /,
      },
    })
  }
  finally {
    await display.stop()
    if (opts.keepTemp == 1)
      tempDirs.delete(tempRoot)
    else
      removeTempRoot(tempRoot)
  }
  result.config = { binary: displayPath(resolved.bin),
                    args: [ '--exit-after-ready', '--width', '420', '--height', '200' ],
                    display: display.meta }
  result.note = 'direct host spawn-to-stage-ready; separate from launcher paths (D9)'
  return result
}

function resolveNativeBin
(explicit) {
  let candidates

  if (explicit)
    return { bin: explicit, tried: [ explicit ] }
  if (Process.env.TRICH_NATIVE_BIN)
    return { bin: Process.env.TRICH_NATIVE_BIN, tried: [ Process.env.TRICH_NATIVE_BIN ] }
  candidates = [ 'host-wayland/trich-host',
                 'host/target/release/trich-host',
                 'host/target/release/trich',
                 'host/build/trich-host',
                 'host/trich-host' ].map(p => Path.join(rootDir, p))
  for (let p of candidates) {
    try {
      Fs.accessSync(p, Fs.constants.X_OK)
      return { bin: p, tried: candidates }
    }
    catch {
    }
  }
  return { bin: null, tried: candidates }
}

function electronConfig
(opts) {
  let headless, flags, env, extra, appDir, profileName

  appDir = opts.appDir || electronRoot
  profileName = opts.profile || 'NativeNextBench'
  extra = (Process.env.TRICH_BENCH_ARGS || '').split(/\s+/).filter(s => s.length)
  headless = opts.headless
  if (headless == null || headless == 'auto')
    headless = (Process.env.DISPLAY || Process.env.WAYLAND_DISPLAY) ? 0 : 1
  else
    headless = ((headless == '1') || (headless == 'on') || (headless == 'yes')) ? 1 : 0
  flags = []
  if (headless) {
    flags.push('--no-sandbox',
               '--ozone-platform=headless',
               '--disable-gpu',
               '--disable-dev-shm-usage',
               '--disable-software-rasterizer')
  }
  flags.push(...extra)
  env = { ...Process.env }
  if (headless) {
    if (Fs.existsSync(argvFilter) == 0)
      throw new Error('missing headless argv filter: ' + argvFilter)
    env.NODE_OPTIONS = addNodeOptions(env, '--require ' + argvFilter)
  }
  return { headless,
           bin: opts.electronBin || electronBin,
           args: [ ...flags,
                   appDir,
                   '--profile', profileName,
                   '--backend', 'codemirror',
                   '--skip-init' ],
           env }
}

function electronParser
(record) {
  return (line, elapsed, entry) => {
    let m, t

    if ((m = line.match(/^TRACE main ([^ ]+) (\d+)$/))) {
      record.main = record.main || {}
      record.main[ m[ 1 ] ] = Number(m[ 2 ])
      return 0
    }
    if ((m = line.match(/^RENDERER (\d+) (.*)$/))) {
      let at, msg

      at = Number(m[ 1 ])
      msg = m[ 2 ]
      if (msg == 'yell: Ready!') {
        record.rendererReadyAt = at
        entry.markerMs = elapsed
        entry.stop = 'ready'
        return 1
      }
      if (msg.indexOf('timing: ') == 0) {
        t = msg.match(/^timing: ([^:]+): (\d+)ms$/)
        if (t) {
          record.timing = record.timing || {}
          record.timing[ t[ 1 ] ] = Number(t[ 2 ])
        }
      }
    }
    return 0
  }
}

async function startupElectron
(opts) {
  let cfg, runs, i, total, record, tempRoot, result, configDir, warmupCount

  cfg = electronConfig(opts)
  if (Fs.existsSync(cfg.bin) == 0)
    return { name: opts.name || 'electron-bred-cold',
             target: 'electron-bred',
             status: 'blocked',
             reason: 'missing Electron binary: ' + cfg.bin,
             runs: [] }
  tempRoot = makeTempRoot('trich-bench-electron-')
  configDir = Path.join(tempRoot, 'config')
  Fs.mkdirSync(configDir, { recursive: true })
  runs = []
  warmupCount = opts.warmup == null ? 1 : opts.warmup
  total = warmupCount + opts.runs
  try {
    for (i = 0; i < total; i++) {
      let warmup, runtimeDir, env, runSpec, extraRecord

      warmup = i < warmupCount
      runtimeDir = Path.join(tempRoot, 'run-' + i)
      Fs.mkdirSync(runtimeDir, { recursive: true })
      env = { ...cfg.env,
              XDG_CONFIG_HOME: configDir,
              XDG_RUNTIME_DIR: runtimeDir,
              TRICH_TRACE: '1' }
      extraRecord = {}
      runSpec = { command: cfg.bin,
                  args: cfg.args,
                  cwd: electronRoot,
                  env,
                  timeoutMs: opts.timeout == null ? 15000 : opts.timeout,
                  nice: opts.nice == null ? 10 : opts.nice,
                  sampleMs: opts.sampleMs == null ? 50 : opts.sampleMs,
                  onLine: electronParser(extraRecord),
                  collect: () => extraRecord }
      if (opts.verbose)
        console.error((opts.name || 'electron-bred-cold') + ': ' + (warmup ? 'warmup' : ('run ' + (i - warmupCount + 1) + '/' + opts.runs)))
      record = await runOnce(runSpec)
      record.warmup = warmup ? 1 : 0
      if (warmup == 0)
        runs.push(record)
      if (opts.verbose && record.ok == 0)
        console.error((opts.name || 'electron-bred-cold') + ': run failed: ' + record.error)
      removeTempRoot(runtimeDir)
    }
  }
  finally {
    if (opts.keepTemp == 1)
      tempDirs.delete(tempRoot)
    else
      removeTempRoot(tempRoot)
  }
  result = { name: opts.name || 'electron-bred-cold',
             target: 'electron-bred',
             status: 'ok',
             labels: { markerMs: 'ready ms' },
             summary: summarizeRuns(runs),
             runs,
             config: { headless: cfg.headless,
                       runs: opts.runs,
                       warmup: warmupCount,
                       args: cfg.args,
                       keptTemp: opts.keepTemp ? tempRoot : null } }
  if (runs.length == 0) {
    result.status = 'failed'
    result.reason = 'no runs'
  }
  else if (result.summary.ok == 0) {
    result.status = 'failed'
    result.reason = runs[ 0 ].error || 'all runs failed'
  }
  else if (result.summary.failed > 0) {
    result.status = 'partial'
    result.reason = result.summary.failed + ' run(s) failed'
  }
  result.note = 'cold exec with warm profile config; headless ozone=' + cfg.headless
  return result
}

async function startupTrivial
(opts) {
  let command, args, result

  if (opts._ && opts._.length) {
    command = opts._[ 0 ]
    args = opts._.slice(1)
  }
  else {
    command = '/bin/true'
    args = []
  }
  result = await runSeries({ name: opts.name || 'trivial-process',
                             target: 'trivial',
                             runs: opts.runs == null ? 10 : opts.runs,
                             warmup: opts.warmup == null ? 0 : opts.warmup,
                             verbose: opts.verbose,
                             runSpec: { command,
                                        args,
                                        cwd: rootDir,
                                        timeoutMs: opts.timeout == null ? 5000 : opts.timeout,
                                        nice: opts.nice == null ? 0 : opts.nice,
                                        sampleMs: opts.sampleMs == null ? 50 : opts.sampleMs } })
  result.note = 'no-op process spawn floor: ' + command + (args.length ? ' ' + args.join(' ') : '')
  return result
}

async function startupNative
(opts, kind) {
  let resolved, marker, args, result, runSpec

  resolved = resolveNativeBin(opts.bin)
  if (kind != 'cold') {
    if ((opts._ == null) || (opts._.length == 0)) {
      return { name: opts.name || ('native-' + kind),
               target: 'native-' + kind,
               status: 'blocked',
               reason: 'native ' + kind + ' start is not implemented yet (M3). Pass `-- <command...>` or use `bench.mjs run` to measure a candidate command.',
               runs: [] }
    }
  }
  else if (resolved.bin == null) {
    return { name: opts.name || 'native-cold',
             target: 'native-cold',
             status: 'blocked',
             reason: 'no native binary found (M0-T3 spike not built yet); set --bin or TRICH_NATIVE_BIN. Checked: ' + resolved.tried.join(', '),
             runs: [] }
  }
  marker = opts.marker || '^(READY(\\s|$)|stage ready )'
  if (opts._ && opts._.length)
    args = opts._.slice()
  else if (kind == 'cold')
    args = [ '--exit-after-ready' ]
  else
    args = []
  runSpec = { command: (kind == 'cold') ? resolved.bin : opts._[ 0 ],
              args: (kind == 'cold') ? args : opts._.slice(1),
              cwd: rootDir,
              timeoutMs: opts.timeout == null ? 15000 : opts.timeout,
              nice: opts.nice == null ? 10 : opts.nice,
              sampleMs: opts.sampleMs == null ? 50 : opts.sampleMs,
              markerRegex: new RegExp(marker),
              stopRegex: opts.stopOn ? new RegExp(opts.stopOn) : new RegExp(marker) }
  if (kind != 'cold') {
    let found, cmdPath

    found = false
    cmdPath = Path.isAbsolute(runSpec.command) ? runSpec.command : Path.join(rootDir, runSpec.command)
    try {
      Fs.accessSync(cmdPath, Fs.constants.X_OK)
      found = true
    }
    catch {
    }
    if (found == 0) {
      try {
        let r

        r = spawnSync('which', [ runSpec.command ], { encoding: 'utf8' })
        if ((r.status == 0) && r.stdout.trim())
          found = true
      }
      catch {
      }
    }
    if (found == 0)
      return { name: opts.name || ('native-' + kind),
               target: 'native-' + kind,
               status: 'blocked',
               reason: 'command not found: ' + runSpec.command,
               runs: [] }
  }
  result = await runSeries({ name: opts.name || ('native-' + kind),
                             target: 'native-' + kind,
                             runs: opts.runs == null ? 5 : opts.runs,
                             warmup: opts.warmup == null ? 1 : opts.warmup,
                             verbose: opts.verbose,
                             labels: { markerMs: 'ready ms' },
                             runSpec })
  result.config = { marker, args: runSpec.args,
                    binary: (kind == 'cold') ? resolved.bin : runSpec.command }
  return result
}

async function runGeneric
(opts, mode) {
  let command, args, runs, warmup, name, result, marker, stopOn, allowNonzero

  command = opts._[ 0 ]
  args = opts._.slice(1)
  if (command == null)
    throw new Error('missing command after `--`')
  runs = opts.runs == null ? (mode == 'loop' ? 3 : 5) : opts.runs
  warmup = opts.warmup == null ? 0 : opts.warmup
  name = opts.name || (mode == 'loop' ? 'loop' : command)
  marker = opts.marker ? new RegExp(opts.marker) : null
  stopOn = opts.stopOn ? new RegExp(opts.stopOn) : null
  allowNonzero = opts['allow-nonzero'] ? 1 : 0
  result = await runSeries({ name,
                             target: mode,
                             runs,
                             warmup,
                             verbose: opts.verbose,
                             labels: marker ? { markerMs: 'marker ms' } : {},
                             runSpec: { command,
                                        args,
                                        cwd: opts.cwd || rootDir,
                                        timeoutMs: opts.timeout == null ? 120000 : opts.timeout,
                                        nice: opts.nice == null ? 10 : opts.nice,
                                        sampleMs: opts.sampleMs == null ? 100 : opts.sampleMs,
                                        markerRegex: marker,
                                        stopRegex: stopOn,
                                        allowNonzero } })
  result.config = { command, args, runs, warmup,
                    marker: opts.marker || null,
                    stopOn: opts.stopOn || null,
                    timeoutMs: opts.timeout == null ? 120000 : opts.timeout }
  return result
}

function syntheticJobSource
(durationMs) {
  return [ 'const duration = ' + durationMs + ';',
           'const end = Date.now() + duration;',
           'let x = 123456789;',
           'const sink = [];',
           'while (Date.now() < end) {',
           '  for (let i = 0; i < 50000; i++)',
           '    x = Math.imul(x ^ (x >>> 13), 1274126177) >>> 0;',
           '  if (sink.length < 256)',
           '    sink.push(new Float64Array(16384).fill(x));',
           '}',
           'process.stdout.write(x + "\\n");' ].join('\n')
}

async function hostLoadTrial
(opts, trial) {
  let jobs, durationMs, sampleMs, nice, cpuBefore, loadBefore, children,
      startedNs, sampleTimer, peakAggregateRssBytes, result, cpuAfter,
      loadAfter, wallMsValue, perJob, totalJobCpuMs, hostBusyPct

  jobs = opts.jobs
  durationMs = opts.durationMs
  sampleMs = opts.sampleMs == null ? 50 : opts.sampleMs
  nice = opts.nice == null ? 10 : opts.nice
  cpuBefore = readCpuStat()
  loadBefore = Os.loadavg()
  children = []
  peakAggregateRssBytes = 0
  startedNs = Process.hrtime.bigint()
  for (let i = 0; i < jobs; i++) {
    let child, state, deferred, jobInfo

    state = makeState()
    deferred = Promise.withResolvers()
    child = spawn(Process.execPath,
                  [ '--max-old-space-size=64', '-e', syntheticJobSource(durationMs) ],
                  { cwd: rootDir,
                    env: { ...Process.env, BENCH_JOB: String(i) },
                    detached: true,
                    stdio: [ 'ignore', 'pipe', 'pipe' ] })
    setNice(child.pid, nice)
    activeGroups.add(child.pid)
    jobInfo = { child, state, startMs: Date.now(), endMs: null,
                exitCode: null, signal: null, error: null,
                stdoutBytes: 0, stderr: '', done: deferred.promise }
    children.push(jobInfo)
    child.stdout.on('data', chunk => {
      jobInfo.stdoutBytes += chunk.length
    })
    child.stderr.on('data', chunk => {
      if (jobInfo.stderr.length < 2000)
        jobInfo.stderr += chunk.toString()
    })
    child.on('error', err => {
      jobInfo.error = err.message
      jobInfo.endMs = Date.now()
      activeGroups.delete(child.pid)
      deferred.resolve()
    })
    child.on('close', (code, signal) => {
      if (jobInfo.endMs == null)
        jobInfo.endMs = Date.now()
      jobInfo.exitCode = code
      jobInfo.signal = signal
      activeGroups.delete(child.pid)
      killGroup(child.pid, 'SIGKILL')
      deferred.resolve()
    })
  }
  function sample
  () {
    let procs, aggregate

    procs = scanProcs()
    aggregate = 0
    for (let jobInfo of children) {
      if (jobInfo.endMs == null)
        aggregate += sampleRoot(jobInfo.child.pid, procs, jobInfo.state)
    }
    if (aggregate > peakAggregateRssBytes)
      peakAggregateRssBytes = aggregate
  }
  sample()
  sampleTimer = setInterval(sample, sampleMs)
  try {
    await Promise.all(children.map(j => j.done))
  }
  finally {
    clearInterval(sampleTimer)
  }
  wallMsValue = Number(Process.hrtime.bigint() - startedNs) / 1e6
  cpuAfter = readCpuStat()
  loadAfter = Os.loadavg()
  perJob = []
  totalJobCpuMs = 0
  for (let i = 0; i < children.length; i++) {
    let jobInfo, jobWall, jobCpuMs, jobCpuPct, jobRss

    jobInfo = children[ i ]
    jobWall = (jobInfo.endMs != null) ? (jobInfo.endMs - jobInfo.startMs) : wallMsValue
    jobCpuMs = cpuMsOf(jobInfo.state)
    jobCpuPct = cpuPercentOf(jobCpuMs, jobWall)
    totalJobCpuMs += jobCpuMs
    jobRss = jobInfo.state.peakRssBytes
    perJob.push({ index: i,
                  wallMs: ms(jobWall),
                  cpuMs: ms(jobCpuMs),
                  cpuPct: jobCpuPct,
                  peakRssBytes: jobRss,
                  peakRssMiB: mib(jobRss),
                  exitCode: jobInfo.exitCode,
                  signal: jobInfo.signal || null,
                  error: jobInfo.error || null })
  }
  hostBusyPct = null
  if (cpuBefore && cpuAfter) {
    let totalDelta, busyDelta

    totalDelta = cpuAfter.total - cpuBefore.total
    busyDelta = cpuAfter.busy - cpuBefore.busy
    if (totalDelta > 0)
      hostBusyPct = round(busyDelta / totalDelta * 100, 1)
  }
  result = { trial,
             jobs,
             durationMs,
             wallMs: ms(wallMsValue),
             hostBusyPct,
             loadavgBefore: loadBefore.map(v => round(v, 2)),
             loadavgAfter: loadAfter.map(v => round(v, 2)),
             totalJobCpuMs: ms(totalJobCpuMs),
             aggregateJobCpuPct: cpuPercentOf(totalJobCpuMs, wallMsValue),
             peakAggregateRssBytes,
             peakAggregateRssMiB: mib(peakAggregateRssBytes),
             perJob }
  return result
}

async function hostLoad
(opts) {
  let trials, list, result, i, jobs, busyVals, rssVals, wallVals, cpuVals, sampleMs

  trials = opts.trials == null ? 1 : opts.trials
  jobs = opts.jobs == null ? 3 : opts.jobs
  sampleMs = opts.sampleMs == null ? 50 : opts.sampleMs
  if (jobs > 8)
    throw new Error('host-load jobs capped at 8 (default 3) to keep the host responsive')
  list = []
  for (i = 0; i < trials; i++) {
    if (opts.verbose)
      console.error('host-load: trial ' + (i + 1) + '/' + trials)
    list.push(await hostLoadTrial({ ...opts, jobs }, i + 1))
  }
  busyVals = list.map(t => t.hostBusyPct).filter(v => v != null)
  rssVals = list.map(t => t.peakAggregateRssMiB).filter(v => v != null)
  wallVals = list.map(t => t.wallMs).filter(v => v != null)
  cpuVals = list.map(t => t.totalJobCpuMs).filter(v => v != null)
  result = { name: opts.name || 'host-load',
             target: 'host-load',
             status: 'ok',
             runs: list.length,
             summary: { runs: list.length,
                        ok: list.length,
                        failed: 0,
                        hostBusyPct: statsOf(busyVals),
                        peakAggregateRssMiB: statsOf(rssVals),
                        wallMs: statsOf(wallVals),
                        totalJobCpuMs: statsOf(cpuVals) },
             trials: list,
             config: { jobs,
                       durationMs: opts.durationMs == null ? 2000 : opts.durationMs,
                       nice: opts.nice == null ? 10 : opts.nice,
                       sampleMs,
                       trials } }
  if (list.some(t => t.perJob.some(j => j.error || (j.exitCode != 0)))) {
    result.status = 'partial'
    result.reason = 'one or more synthetic jobs failed'
  }
  result.note = jobs + ' synthetic CPU/memory jobs run in parallel, nice ' + result.config.nice + '; host CPU from /proc/stat delta'
  return result
}

function parseOptions
(argv, spec, defaults = {}) {
  let opts, i

  opts = { ...defaults, _: [] }
  i = 0
  while (i < argv.length) {
    let a, eq, key, val, type

    a = argv[ i ]
    if (a == '--') {
      opts._.push(...argv.slice(i + 1))
      break
    }
    if (a.startsWith('--')) {
      eq = a.indexOf('=')
      if (eq >= 0) {
        key = a.slice(2, eq)
        val = a.slice(eq + 1)
      }
      else {
        key = a.slice(2)
        val = undefined
      }
      type = spec[ key ]
      if (type == null)
        throw new Error('unknown option: --' + key)
      if (type == 'bool') {
        opts[ key ] = 1
      }
      else if (type == 'list') {
        if (val == null) {
          i++
          val = argv[ i ]
        }
        if (val == null)
          throw new Error('missing value for --' + key)
        if (opts[ key ] == null)
          opts[ key ] = []
        opts[ key ].push(val)
      }
      else {
        if (val == null) {
          i++
          val = argv[ i ]
        }
        if (val == null)
          throw new Error('missing value for --' + key)
        opts[ key ] = val
      }
    }
    else {
      opts._.push(a)
    }
    i++
  }
  return opts
}

function intOpt
(opts, key, fallback) {
  if (opts[ key ] == null)
    return fallback
  let value

  value = Number(opts[ key ])
  if (Number.isFinite(value) == 0)
    throw new Error('--' + key + ' must be a number')
  return Math.round(value)
}

function usage
() {
  console.log(`Usage:
  node bench/bench.mjs startup --target <trivial|electron-bred|native|native-warm|native-restore|launcher-cold|launcher-warm|launcher-restore> [options] [-- args...]
  node bench/bench.mjs launcher [--runs N] [--use-display] [--json PATH]
  node bench/bench.mjs run --name NAME [options] -- <command...>
  node bench/bench.mjs loop --name NAME [options] -- <command...>
  node bench/bench.mjs host-load [--jobs N] [--duration-ms MS] [--trials N] [--json PATH]
  node bench/bench.mjs baseline [--electron-runs N] [--trivial-runs N] [--json PATH]

Common options:
  --runs N          measured repetitions (default 5; loop 3; trivial 10)
  --warmup N        unmeasured warmup repetitions (startup defaults 1)
  --timeout MS      per-run timeout in ms (default 15000 startup, 120000 run)
  --nice N          best-effort setpriority value (default 10; trivial 0)
  --sample-ms MS    /proc sampling interval (default 50 startup, 100 loops)
  --marker REGEX    record first matching line time (and require it)
  --stop-on REGEX   stop the process group when a line matches
  --json PATH       write structured JSON result
  --verbose         log warmup/run progress to stderr
  --keep-temp       keep isolated profile/temp dir (debugging)
  --use-display     launcher/direct-host: use inherited WAYLAND_DISPLAY instead of headless Weston
  --launcher PATH   launcher binary for launcher-* targets (default bin/trich)
  --launcher-label TEXT
                    provenance label for the measured launcher variant (recorded in result config)
  --profile-init FILE
                    copy FILE into the isolated launcher profile dir as init.mjs
                    (or init.json when FILE ends in .json) before runs; regular
                    non-symlink file, copied 0600; default absent
  --profile-init-label TEXT
                    label for the profile-init variant (recorded in result config)
  --hold-host       omit host --exit-after-ready so the killed-at-ready run leaves
                    its transient runtime/profile-config.json for payload capture

Launcher benchmark (daily bin/trich path):
  node bench/bench.mjs launcher --runs 5 --json PATH
  runs launcher-cold, launcher-warm, launcher-restore and direct-host separately;
  each uses isolated temp runtime/work/profile dirs and prints TRICH_NATIVE_TIMING
  stage deltas. Cold/warm/restore/direct-host are never combined (D9).
  Results record commit/status in meta and launcher variant/path in config; the
  harness redacts any runtime token from the whole result and refuses to write
  JSON containing a known token.

Electron cold startup in a display-less container uses Ozone headless plus
--require bench/electron-headless-argv.cjs via NODE_OPTIONS so the
Chromium-only switches do not reach Trich's Commander parser.`)
}

async function main
() {
  let argv, cmd, opts, result, meta, jsonPath

  argv = Process.argv.slice(2)
  if ((argv.length == 0) || [ '-h', '--help', 'help' ].includes(argv[ 0 ])) {
    usage()
    return
  }
  cmd = argv[ 0 ]
  meta = machineContext()
  if (cmd == 'startup') {
    let target

    opts = parseOptions(argv.slice(1),
                        { target: 'value', runs: 'value', warmup: 'value',
                          timeout: 'value', nice: 'value', 'sample-ms': 'value',
                          marker: 'value', 'stop-on': 'value', bin: 'value',
                          json: 'value', name: 'value', headless: 'value',
                          'electron-bin': 'value', 'app-dir': 'value',
                          profile: 'value', verbose: 'bool', 'keep-temp': 'bool',
                          'use-display': 'bool', launcher: 'value',
                          'launcher-label': 'value', 'profile-init': 'value',
                          'profile-init-label': 'value', 'hold-host': 'bool' })
    target = opts.target
    if (target == null)
      throw new Error('startup needs --target')
    opts.runs = intOpt(opts, 'runs', null)
    if (opts.runs == null) {
      if (target == 'trivial')
        opts.runs = 10
      else
        opts.runs = 5
    }
    if (opts.runs <= 0)
      throw new Error('--runs must be > 0')
    opts.warmup = intOpt(opts, 'warmup', null)
    opts.timeout = intOpt(opts, 'timeout', null)
    opts.nice = intOpt(opts, 'nice', null)
    opts.sampleMs = intOpt(opts, 'sample-ms', null)
    opts.stopOn = opts['stop-on']
    opts.keepTemp = opts['keep-temp'] ? 1 : 0
    opts.electronBin = opts['electron-bin']
    opts.appDir = opts['app-dir']
    opts.useDisplay = opts['use-display'] ? 1 : 0
    opts.launcher = opts.launcher
    opts.launcherLabel = opts['launcher-label']
    opts.profileInit = opts['profile-init']
    opts.profileInitLabel = opts['profile-init-label']
    opts.holdHost = opts['hold-host'] ? 1 : 0
    if (target == 'electron-bred')
      result = await startupElectron(opts)
    else if (target == 'trivial')
      result = await startupTrivial(opts)
    else if (target == 'native')
      result = await startupNative(opts, 'cold')
    else if ((target == 'native-warm') || (target == 'native-restore'))
      result = await startupNative(opts, target == 'native-warm' ? 'warm' : 'restore')
    else if (target == 'launcher-cold')
      result = await startupLauncher(opts, 'cold')
    else if (target == 'launcher-warm')
      result = await startupLauncher(opts, 'warm')
    else if (target == 'launcher-restore')
      result = await startupLauncher(opts, 'restore')
    else
      throw new Error('unknown startup target: ' + target)
    if (target.startsWith('launcher-')) {
      meta.launcherVariant = launcherTarget(opts).variant
      if (opts.profileInit != null)
        meta.profileInitVariant = opts.profileInitLabel || Path.basename(opts.profileInit)
    }
    result.meta = meta
    printResult(result)
    jsonPath = opts.json
  }
  else if (cmd == 'launcher') {
    opts = parseOptions(argv.slice(1),
                        { runs: 'value', warmup: 'value', timeout: 'value',
                          nice: 'value', 'sample-ms': 'value', json: 'value',
                          launcher: 'value', 'launcher-label': 'value',
                          'profile-init': 'value', 'profile-init-label': 'value',
                          'hold-host': 'bool',
                          bin: 'value', verbose: 'bool',
                          'keep-temp': 'bool', 'use-display': 'bool' })
    opts.runs = intOpt(opts, 'runs', 5)
    if (opts.runs <= 0)
      throw new Error('--runs must be > 0')
    opts.warmup = intOpt(opts, 'warmup', 1)
    if (opts.warmup < 0)
      throw new Error('--warmup must be >= 0')
    opts.timeout = intOpt(opts, 'timeout', null)
    opts.nice = intOpt(opts, 'nice', null)
    opts.sampleMs = intOpt(opts, 'sample-ms', null)
    opts.useDisplay = opts['use-display'] ? 1 : 0
    opts.keepTemp = opts['keep-temp'] ? 1 : 0
    opts.launcherLabel = opts['launcher-label']
    opts.profileInit = opts['profile-init']
    opts.profileInitLabel = opts['profile-init-label']
    opts.holdHost = opts['hold-host'] ? 1 : 0
    let sections

    meta.launcherVariant = launcherTarget(opts).variant
    if (opts.profileInit != null)
      meta.profileInitVariant = opts.profileInitLabel || Path.basename(opts.profileInit)
    sections = {}
    sections.direct_host = await startupDirectHost(opts)
    sections.launcher_cold = await startupLauncher(opts, 'cold')
    sections.launcher_warm = await startupLauncher(opts, 'warm')
    sections.launcher_restore = await startupLauncher(opts, 'restore')
    const launcherProfileInit = sections.launcher_cold && sections.launcher_cold.config &&
      sections.launcher_cold.config.profileInit
      ? sections.launcher_cold.config.profileInit
      : { variant: 'absent', kind: null, basename: null, bytes: 0, sha256: null }
    result = { tool: 'trich-bench',
               version: 1,
               command: 'launcher',
               meta,
               status: 'ok',
               config: { runs: opts.runs,
                         warmup: opts.warmup,
                         nice: opts.nice == null ? 10 : opts.nice,
                         useDisplay: opts.useDisplay ? 1 : 0,
                         launcher: launcherTarget(opts),
                         profileInit: launcherProfileInit },
               sections }
    for (let name of Object.keys(sections))
      printResult(sections[ name ])
    if (Object.values(sections).some(s => s.status == 'failed'))
      result.status = 'failed'
    else if (Object.values(sections).every(s => s.status == 'blocked'))
      result.status = 'blocked'
    jsonPath = opts.json
  }
  else if ((cmd == 'run') || (cmd == 'loop')) {
    let spec

    spec = { name: 'value', runs: 'value', warmup: 'value', timeout: 'value',
             nice: 'value', 'sample-ms': 'value', marker: 'value',
             'stop-on': 'value', json: 'value', cwd: 'value',
             verbose: 'bool', 'allow-nonzero': 'bool' }
    opts = parseOptions(argv.slice(1), spec)
    opts.runs = intOpt(opts, 'runs', null)
    if (opts.runs != null && opts.runs <= 0)
      throw new Error('--runs must be > 0')
    opts.warmup = intOpt(opts, 'warmup', null)
    opts.timeout = intOpt(opts, 'timeout', null)
    opts.nice = intOpt(opts, 'nice', null)
    opts.sampleMs = intOpt(opts, 'sample-ms', null)
    opts.stopOn = opts['stop-on']
    opts.allowNonzero = opts['allow-nonzero'] ? 1 : 0
    result = await runGeneric(opts, cmd)
    result.meta = meta
    printResult(result)
    jsonPath = opts.json
  }
  else if (cmd == 'host-load') {
    opts = parseOptions(argv.slice(1),
                        { jobs: 'value', 'duration-ms': 'value', trials: 'value',
                          nice: 'value', 'sample-ms': 'value', name: 'value',
                          json: 'value', verbose: 'bool' })
    opts.jobs = intOpt(opts, 'jobs', 3)
    opts.durationMs = intOpt(opts, 'duration-ms', 2000)
    if (opts.durationMs <= 0)
      throw new Error('--duration-ms must be > 0')
    opts.trials = intOpt(opts, 'trials', 1)
    if (opts.trials <= 0)
      throw new Error('--trials must be > 0')
    opts.nice = intOpt(opts, 'nice', 10)
    opts.sampleMs = intOpt(opts, 'sample-ms', 50)
    result = await hostLoad(opts)
    result.meta = meta
    printResult(result)
    for (let t of result.trials) {
      console.log('  trial ' + t.trial + ': host busy ' + t.hostBusyPct + '%  aggregate job RSS ' +
                  t.peakAggregateRssMiB + ' MiB  total job CPU ' + t.totalJobCpuMs + ' ms  wall ' +
                  t.wallMs + ' ms  loadavg ' + t.loadavgBefore.join('/') + ' -> ' + t.loadavgAfter.join('/'))
    }
    jsonPath = opts.json
  }
  else if (cmd == 'baseline') {
    let sections

    opts = parseOptions(argv.slice(1),
                        { 'electron-runs': 'value', 'trivial-runs': 'value',
                          'host-duration-ms': 'value', 'host-trials': 'value',
                          nice: 'value', 'skip-host-load': 'bool', verbose: 'bool',
                          json: 'value', out: 'value' })
    opts.electronRuns = intOpt(opts, 'electron-runs', 5)
    opts.trivialRuns = intOpt(opts, 'trivial-runs', 10)
    opts.hostDurationMs = intOpt(opts, 'host-duration-ms', 2000)
    opts.hostTrials = intOpt(opts, 'host-trials', 1)
    opts.nice = intOpt(opts, 'nice', 10)
    sections = {}
    sections.trivial = await startupTrivial({ runs: opts.trivialRuns,
                                              nice: 0,
                                              name: 'trivial-process' })
    sections.electron_cold = await startupElectron({ runs: opts.electronRuns,
                                                     warmup: 1,
                                                     nice: opts.nice,
                                                     name: 'electron-bred-cold' })
    let resolved

    resolved = resolveNativeBin(null)
    sections.native_cold = resolved.bin
      ? await startupNative({ runs: 5, warmup: 1, nice: opts.nice, bin: resolved.bin }, 'cold')
      : { name: 'native-cold', target: 'native-cold', status: 'blocked',
          reason: 'no native binary found (M0-T3 spike not built yet); checked ' + resolved.tried.join(', '),
          runs: [] }
    sections.native_warm = { name: 'native-warm', target: 'native-warm',
                             status: 'blocked',
                             reason: 'warm template start not implemented yet (M3)',
                             runs: [] }
    sections.native_restore = { name: 'native-restore', target: 'native-restore',
                                status: 'blocked',
                                reason: 'session restore/reattach not implemented yet (M3)',
                                runs: [] }
    sections.loop = { name: 'native-loop', target: 'loop', status: 'blocked',
                      reason: 'native host/logic layers do not exist yet; run `bench.mjs loop --name ... -- <build/test command>` when they do',
                      runs: [] }
    if (opts['skip-host-load'] == null) {
      sections.host_load = await hostLoad({ jobs: 3,
                                            durationMs: opts.hostDurationMs,
                                            trials: opts.hostTrials,
                                            nice: opts.nice,
                                            sampleMs: 50,
                                            name: 'host-load' })
    }
    result = { tool: 'trich-bench',
               version: 1,
               command: 'baseline',
               meta,
               status: 'ok',
               config: { electronRuns: opts.electronRuns,
                         trivialRuns: opts.trivialRuns,
                         hostDurationMs: opts.hostDurationMs,
                         hostTrials: opts.hostTrials,
                         nice: opts.nice },
               sections }
    for (let name of Object.keys(sections))
      printResult(sections[ name ])
    if (sections.electron_cold.status == 'failed')
      result.status = 'failed'
    jsonPath = opts.json || opts.out
  }
  else {
    throw new Error('unknown command: ' + cmd)
  }

  const globallyRedacted = redactSecretsInPlace(result, knownSecrets)

  if (globallyRedacted > 0) {
    result.status = 'failed'
    if (result.reason == null)
      result.reason = 'secret token leaked into benchmark result (redacted)'
    for (const section of Object.values(result.sections || {}))
      if (section.status == 'ok')
        section.status = 'failed'
  }
  if (jsonPath) {
    let out, text

    if (result.meta == null)
      result.meta = meta
    out = Path.resolve(Process.cwd(), jsonPath)
    text = JSON.stringify(result, null, 2) + '\n'
    if (knownSecrets.some(token => text.includes(token))) {
      Process.exitCode = 1
      throw new Error('refusing to write benchmark JSON containing secret token')
    }
    Fs.mkdirSync(Path.dirname(out), { recursive: true })
    Fs.writeFileSync(out, text)
    console.log('\nwrote ' + out)
  }
  if ((result.status == 'failed') || (result.status == 'blocked'))
    Process.exitCode = result.status == 'blocked' ? 2 : 1
}

main().catch(err => {
                console.error('bench: ' + (err && err.stack ? err.stack : String(err)))
                cleanup()
                Process.exitCode = 1
              })
