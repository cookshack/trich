#!/usr/bin/env node

// trich-serve - local runner service for the native host on the host display.
//
// The Code buf container has no Wayland display, and we deliberately do not
// give it the host's Wayland socket (and with it clipboard/selection access).
// This daemon runs on the host in the GNOME Wayland session, listens on a unix
// socket in gitignored out/, and runs a small fixed set of diagnostics and
// scenarios against the built native host, streaming output into job logs.
//
// Modeled on review/bin/e2e-serve: the socket is the grant (state dir 0700,
// socket 0600), jobs are serialised, and the last log line is `exit N`.
//
//   bin/trich-serve start        start detached (setsid, outlives the shell)
//   bin/trich-serve stop         stop it
//   bin/trich-serve status       is it running, and what has it done
//   bin/trich-serve logs [ID]    a job's log (default: the newest)
//   bin/trich-serve foreground   run it in this shell (debug)
//
//   bin/trich-ask startup --runs 5
//   bin/trich-ask scenario open-edit-save
//
// Socket lives at <root>/out/run/sock, with jobs under
// <root>/out/run/jobs/<id>/. The out/ directory is gitignored and
// shared through the repo mount, so the agent container reads results there;
// never mount the Wayland socket into the container.
//
// Endpoints (plain text, streamed a line at a time, verdict on the last line):
//
//   GET  /                 ok, pid, checkout root, wayland=yes|no, display
//   GET  /jobs             one line per job: id state exit seconds label
//   GET  /job/ID           the job's log so far (streams while it runs)
//   POST /startup          {"runs":5,"warmup":1,"stages":3,"checkout":"...","build":1}
//   POST /scenario         {"name":"open-edit-save"|"search-forward"|<path under trich>,
//                           "checkout":"...","width":800,"height":320,"build":1}
//   POST /render           {"file":"<under root/worktrees>"|"text":"...",
//                           "checkout":"...","width":800,"height":200,"build":1}
//   POST /stop             stop the daemon
//
// The daemon only spawns make, node (bench/contracts), and the built
// trich-host from the served checkout/worktree; there is no shell or
// arbitrary argv endpoint, no caller-supplied env, and no clipboard verb.

import { spawn, spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Http from 'node:http'
import Path from 'node:path'
import Process from 'node:process'
import { fileURLToPath } from 'node:url'

const HERE = Path.dirname(Fs.realpathSync(fileURLToPath(import.meta.url)))
const ROOT = Process.env.TRICH_RUN_ROOT
             ? Path.resolve(Process.env.TRICH_RUN_ROOT)
             : Path.resolve(HERE, '..')
const WORKTREE_ROOT = Process.env.BRED_WORKTREE_ROOT
                      ? Path.resolve(Process.env.BRED_WORKTREE_ROOT)
                      : '/home/matt/worktrees'
const STATE = Path.join(ROOT, 'out', 'run')
const SOCK = Path.join(STATE, 'sock')
const PIDFILE = Path.join(STATE, 'pid')
const JOBS = Path.join(STATE, 'jobs')
const LOGFILE = Path.join(STATE, 'daemon.log')

const queue = []
let busy = 0
let counter = 0
let activeChild = null
const jobs = new Map()

function stamp
() {
  let d, p

  d = new Date()
  p = (n) => String(n).padStart(2, '0')

  return d.getFullYear() + p(d.getMonth() + 1) + p(d.getDate()) + '-'
       + p(d.getHours()) + p(d.getMinutes()) + p(d.getSeconds())
}

function waylandState
() {
  let runtime, display, path, st

  runtime = Process.env.XDG_RUNTIME_DIR || ''
  display = Process.env.WAYLAND_DISPLAY || (runtime ? 'wayland-0' : '')
  if (display.length == 0)
    return { ok: 0, display: '' }
  if (display.startsWith('/'))
    path = display
  else if (runtime.length)
    path = Path.join(runtime, display)
  else
    return { ok: 0, display }
  try {
    st = Fs.statSync(path)
  }
  catch {
    return { ok: 0, display: path }
  }
  if (st.isSocket() == 0)
    return { ok: 0, display: path }
  return { ok: 1, display: path }
}

function killGroup
(child, sig) {
  if ((child == null) || (child.pid == null))
    return
  try {
    Process.kill(-child.pid, sig)
  }
  catch {
    try {
      child.kill(sig)
    }
    catch {
    }
  }
}

function newJob
(label, argv, run, checkout) {
  let id

  counter += 1
  id = 'job-' + stamp() + '-' + String(counter).padStart(2, '0')
  return { id,
           label,
           argv: argv || [],
           checkout: checkout || ROOT,
           state: 'queued',
           exit: null,
           started: Date.now() / 1000,
           ended: null,
           dir: Path.join(JOBS, id),
           log: Path.join(JOBS, id, 'log'),
           run }
}

function metaOf
(job) {
  return { id: job.id,
           label: job.label,
           argv: job.argv || [],
           checkout: job.checkout || ROOT,
           state: job.state,
           exit: job.exit,
           started: job.started,
           ended: job.ended }
}

function writeMeta
(job) {
  Fs.writeFileSync(Path.join(job.dir, 'meta.json'), JSON.stringify(metaOf(job), null, 1))
}

function appendLog
(job, text) {
  Fs.appendFileSync(job.log, text)
}

function summaryLog
(job, text) {
  appendLog(job, 'summary: ' + text + '\n')
}

async function runProcess
(job, argv, opts = {}) {
  return await new Promise(resolve => {
                     let child, timeoutMs, timedOut, resolved, timer, killTimer, partial, stdout, stderr

                     timeoutMs = opts.timeoutMs || 15000
                     timedOut = 0
                     resolved = 0
                     stdout = ''
                     stderr = ''
                     partial = { stdout: '', stderr: '' }

                     appendLog(job, '$ ' + argv.join(' ') + '\n')
                     try {
                       child = spawn(argv[ 0 ], argv.slice(1),
                                     { cwd: opts.cwd || ROOT,
                                       env: opts.env || Process.env,
                                       detached: true,
                                       stdio: [ 'ignore', 'pipe', 'pipe' ] })
                     }
                     catch (err) {
                       appendLog(job, 'exception: ' + err.message + '\n')
                       resolve({ code: 1, signal: null, stdout: '', stderr: '', timedOut: 0 })
                       return
                     }
                     activeChild = child

                     function take
                     (stream, chunk) {
                       let text, parts

                       text = chunk.toString('utf8')
                       if (stream == 'stdout')
                         stdout += text
                       else
                         stderr += text
                       partial[ stream ] += text
                       parts = partial[ stream ].split('\n')
                       partial[ stream ] = parts.pop()
                       for (let line of parts)
                         appendLog(job, line.replace(/\r$/, '') + '\n')
                     }

                     child.stdout.on('data', c => take('stdout', c))
                     child.stderr.on('data', c => take('stderr', c))

                     function finish
                     (code, signal) {
                       if (resolved)
                         return
                       resolved = 1
                       clearTimeout(timer)
                       clearTimeout(killTimer)
                       if (activeChild == child)
                         activeChild = null
                       for (let stream of [ 'stdout', 'stderr' ])
                         if (partial[ stream ].length)
                           appendLog(job, partial[ stream ].replace(/\r$/, '') + '\n')
                       resolve({ code: code == null ? 1 : code,
                                 signal: signal || null,
                                 stdout,
                                 stderr,
                                 timedOut })
                     }

                     child.on('error', err => {
                       appendLog(job, 'exception: ' + err.message + '\n')
                       finish(1, null)
                     })
                     child.on('close', (code, signal) => finish(code, signal))

                     timer = setTimeout(() => {
                       timedOut = 1
                       appendLog(job, 'timeout after ' + timeoutMs + 'ms: killing ' + argv[ 0 ] + '\n')
                       killGroup(child, 'SIGTERM')
                       killTimer = setTimeout(() => killGroup(child, 'SIGKILL'), 300)
                     }, timeoutMs)
                   })
}

async function runJob
(job) {
  job.state = 'running'
  writeMeta(job)
  appendLog(job, 'job ' + job.id + ' ' + job.label + '\n')
  try {
    job.exit = await job.run(job)
  }
  catch (err) {
    appendLog(job, 'exception: ' + (err && err.stack ? err.stack : String(err)) + '\n')
    job.exit = 1
  }
  if (job.exit == null)
    job.exit = 1
  appendLog(job, 'exit ' + job.exit + '\n')
  job.state = 'done'
  job.ended = Date.now() / 1000
  writeMeta(job)
}

function pump
() {
  let next

  if (busy)
    return
  next = queue.shift()
  if (next == undefined)
    return
  busy = 1
  runJob(next).then(() => {
                      busy = 0
                      pump()
                    })
}

function startJob
(label, argv, run, checkout) {
  let job

  job = newJob(label, argv, run, checkout)
  Fs.mkdirSync(job.dir, { recursive: true })
  Fs.writeFileSync(job.log, '')
  jobs.set(job.id, job)
  writeMeta(job)
  queue.push(job)
  pump()
  return job
}

// --- job helpers -----------------------------------------------------------

function intField
(body, key, fallback, min, max) {
  let value

  value = body[ key ]
  if (value == null)
    return fallback
  value = Number(value)
  if (Number.isFinite(value) == 0)
    return null
  value = Math.round(value)
  if ((value < min) || (value > max))
    return null
  return value
}

function buildFlag
(body) {
  if ((body.build === 0) || (body.build === false))
    return 0
  return 1
}

function allowedRoots
() {
  let roots

  roots = []
  try {
    roots.push(Fs.realpathSync(ROOT))
  }
  catch {
  }
  try {
    roots.push(Fs.realpathSync(WORKTREE_ROOT))
  }
  catch {
  }
  return roots
}

function isUnder
(path, roots) {
  for (let root of roots)
    if ((path == root) || path.startsWith(root + Path.sep))
      return 1
  return 0
}

function resolveCheckout
(body) {
  let requested, candidate, resolved, makefile

  requested = body.checkout || ROOT
  if (typeof requested != 'string')
    return { why: 'checkout must be a string' }
  candidate = Path.isAbsolute(requested) ? requested : Path.join(ROOT, requested)
  try {
    resolved = Fs.realpathSync(candidate)
  }
  catch {
    return { why: 'checkout not found: ' + requested }
  }
  if (isUnder(resolved, allowedRoots()) == 0)
    return { why: 'checkout must be under ' + ROOT + ' or ' + WORKTREE_ROOT }
  makefile = Path.join(resolved, 'host-wayland', 'Makefile')
  if (Fs.existsSync(makefile) == 0)
    return { why: 'not a trich checkout with host-wayland: ' + resolved }
  return { path: resolved }
}

async function makeHost
(job, checkout, build) {
  let hostDir, bin, t0, result

  hostDir = Path.join(checkout, 'host-wayland')
  bin = Path.join(hostDir, 'trich-host')
  if (build) {
    t0 = Date.now()
    result = await runProcess(job, [ 'make', '-C', hostDir ],
                              { cwd: checkout, timeoutMs: 120000 })
    if (result.code != 0) {
      summaryLog(job, 'build FAILED exit=' + result.code)
      return null
    }
    summaryLog(job, 'build ok ' + ((Date.now() - t0) / 1000).toFixed(2) + 's')
  }
  try {
    Fs.accessSync(bin, Fs.constants.X_OK)
  }
  catch {
    summaryLog(job, 'host binary missing: ' + bin)
    return null
  }
  return bin
}

function median
(values) {
  let nums, mid

  nums = values.filter(v => typeof v == 'number' && Number.isFinite(v)).sort((a, b) => a - b)
  if (nums.length == 0)
    return null
  mid = Math.floor(nums.length / 2)
  if (nums.length % 2)
    return nums[ mid ]
  return (nums[ mid - 1 ] + nums[ mid ]) / 2
}

function fmtMs
(value) {
  return value == null ? '-' : value.toFixed(1)
}

function parseStages
(stderr) {
  let map

  map = {}
  for (let line of stderr.split('\n')) {
    let match

    match = /^stage (\S+) ms=([0-9.]+) delta=([0-9.]+)$/.exec(line)
    if (match)
      map[ match[ 1 ] ] = { ms: Number(match[ 2 ]), delta: Number(match[ 3 ]) }
  }
  return map
}

function parseScale
(stdout) {
  let match

  match = /^info viewport .*?\bscale=(\d+)/m.exec(stdout)
  if (match)
    return Number(match[ 1 ])
  match = /\bscale=(\d+)/.exec(stdout)
  return match ? Number(match[ 1 ]) : 1
}

function checkPpm
(path, expectW, expectH) {
  let buf, pos, magic, w, h, mx, data, ink

  if (Fs.existsSync(path) == 0)
    return { ok: 0, why: 'PPM missing: ' + path, w: 0, h: 0, ink: 0, bytes: 0 }
  buf = Fs.readFileSync(path)
  pos = 0

  function tok
  () {
    let start

    while ((pos < buf.length)
           && (buf[ pos ] == 10 || buf[ pos ] == 13 || buf[ pos ] == 32 || buf[ pos ] == 9))
      pos++
    start = pos
    while ((pos < buf.length) && (buf[ pos ] > 32))
      pos++
    return buf.toString('ascii', start, pos)
  }

  magic = tok()
  w = Number(tok())
  h = Number(tok())
  mx = Number(tok())
  if ((magic != 'P6') || ((w > 0) == 0) || ((h > 0) == 0) || (mx != 255))
    return { ok: 0, why: 'bad PPM header', w, h, ink: 0, bytes: buf.length }
  if ((buf[ pos ] == 13) && (buf[ pos + 1 ] == 10))
    pos += 2
  else
    pos += 1
  data = buf.subarray(pos)
  if (data.length != w * h * 3)
    return { ok: 0,
             why: 'PPM payload length ' + data.length + ' != ' + (w * h * 3),
             w,
             h,
             ink: 0,
             bytes: buf.length }
  ink = 0
  for (let i = 0; i < data.length; i += 3)
    if ((data[ i ] != 30) || (data[ i + 1 ] != 30) || (data[ i + 2 ] != 30))
      ink++
  if ((expectW != null) && (w != expectW))
    return { ok: 0, why: 'PPM width ' + w + ' != ' + expectW, w, h, ink, bytes: buf.length }
  if ((expectH != null) && (h != expectH))
    return { ok: 0, why: 'PPM height ' + h + ' != ' + expectH, w, h, ink, bytes: buf.length }
  return { ok: 1, w, h, ink, bytes: buf.length }
}

const STAGE_KEYS = [ 'registry_roundtrip', 'configure_roundtrip',
                     'display_connect', 'fontconfig', 'freetype', 'shape',
                     'core_ready', 'window_configure', 'buffer_surface',
                     'present_submit', 'first_present', 'ready' ]

async function startupRun
(job, spec, checkout) {
  let bin, stageRuns, failed, stageFile, benchJson, benchOk, result

  bin = await makeHost(job, checkout, spec.build)
  if (bin == null)
    return 1
  stageRuns = []
  failed = 0
  for (let i = 1; i <= spec.stages; i++) {
    let stages, parts

    appendLog(job, '--- stage run ' + i + '/' + spec.stages + ' ---\n')
    result = await runProcess(job, [ bin, '--exit-after-ready' ],
                              { cwd: checkout, timeoutMs: 20000 })
    stages = parseStages(result.stderr)
    if ((result.code != 0) || (stages.ready == null)) {
      failed += 1
      summaryLog(job, 'stage-run ' + i + ' FAILED exit=' + result.code)
      continue
    }
    stageRuns.push(stages)
    parts = []
    for (let key of STAGE_KEYS)
      if (stages[ key ] != null)
        parts.push(key + '=' + fmtMs(key == 'ready' ? stages[ key ].ms : stages[ key ].delta))
    summaryLog(job, 'stage-run ' + i + ' (per-stage delta, ready cumulative): ' + parts.join(' '))
  }
  if (stageRuns.length) {
    let medians, parts

    medians = {}
    parts = []
    for (let key of STAGE_KEYS) {
      let values

      values = stageRuns.map(r => (r[ key ] ? (key == 'ready' ? r[ key ].ms : r[ key ].delta) : null))
                       .filter(v => v != null)
      medians[ key ] = median(values)
      if (medians[ key ] != null)
        parts.push(key + '=' + fmtMs(medians[ key ]))
    }
    stageFile = Path.join(job.dir, 'stages.json')
    Fs.writeFileSync(stageFile,
                    JSON.stringify({ runs: stageRuns.map(r => {
                                      let out

                                      out = {}
                                      for (let key of Object.keys(r))
                                        out[ key ] = { ms: r[ key ].ms, delta: r[ key ].delta }
                                      return out
                                    }),
                                     median: medians }, null, 2) + '\n')
    summaryLog(job, 'stage-median (per-stage delta, ready cumulative): ' + parts.join(' '))
    summaryLog(job, 'stages-json: ' + stageFile)
  }

  appendLog(job, '--- bench (runs=' + spec.runs + ' warmup=' + spec.warmup + ') ---\n')
  benchJson = Path.join(job.dir, 'bench.json')
  benchOk = 0
  result = await runProcess(job,
                            [ Process.execPath,
                              Path.join(checkout, 'bench', 'bench.mjs'),
                              'startup', '--target', 'native', '--bin', bin,
                              '--runs', String(spec.runs),
                              '--warmup', String(spec.warmup),
                              '--json', benchJson ],
                            { cwd: checkout,
                              timeoutMs: (spec.runs + spec.warmup) * 20000 + 15000 })
  if ((result.code == 0) && Fs.existsSync(benchJson)) {
    let parsed, summary, marker, wall, cpu, rss

    try {
      parsed = JSON.parse(Fs.readFileSync(benchJson, 'utf8'))
    }
    catch {
      parsed = null
    }
    if ((parsed != null) && (parsed.status == 'ok')) {
      benchOk = 1
      summary = parsed.summary || {}
      marker = summary.markerMs || {}
      wall = summary.wallMs || {}
      cpu = summary.cpuMs || {}
      rss = summary.peakRssBytes || {}
      summaryLog(job, 'bench status=' + parsed.status
           + ' runs=' + (summary.ok != null ? summary.ok : '-') + '/' + summary.runs
           + ' ready_ms med=' + fmtMs(marker.median) + ' min=' + fmtMs(marker.min)
           + ' max=' + fmtMs(marker.max)
           + ' wall_ms med=' + fmtMs(wall.median)
           + ' cpu_ms med=' + fmtMs(cpu.median)
           + ' rss_mib med=' + (rss.median != null ? (rss.median / 1048576).toFixed(1) : '-'))
      summaryLog(job, 'bench-json: ' + benchJson)
    }
  }
  if (benchOk == 0)
    summaryLog(job, 'bench FAILED or not ok')
  summaryLog(job, 'startup ' + ((failed == 0 && benchOk) ? 'PASS' : 'FAIL'))
  return (failed == 0 && benchOk) ? 0 : 1
}

function resolveScenario
(body, checkout) {
  let requested, nativeDir, candidate, resolved, label

  requested = body.name
  if (requested == null)
    requested = body.path
  if (requested == null)
    requested = 'open-edit-save'
  if (typeof requested != 'string')
    return { why: 'name/path must be a string' }
  if (requested == 'open-edit-save') {
    candidate = Path.join(checkout, 'scenarios', 'open-edit-save.scn')
  }
  else if (requested == 'search-forward') {
    candidate = Path.join(checkout, 'host-wayland', 'search-forward.scn')
  }
  else {
    try {
      nativeDir = Fs.realpathSync(checkout)
    }
    catch {
      return { why: 'checkout has no trich directory' }
    }
    candidate = Path.isAbsolute(requested) ? requested : Path.join(nativeDir, requested)
    try {
      resolved = Fs.realpathSync(candidate)
    }
    catch {
      return { why: 'scenario not found: ' + requested }
    }
    if ((resolved == nativeDir) || (resolved.startsWith(nativeDir + Path.sep) == 0))
      return { why: 'scenario must be under ' + nativeDir }
    if (resolved.endsWith('.scn') == 0)
      return { why: 'scenario must end in .scn' }
    candidate = resolved
  }
  if (Fs.existsSync(candidate) == 0)
    return { why: 'scenario not found: ' + candidate }
  label = Path.basename(candidate).replace(/\.scn$/, '')
  label = label.replace(/[^A-Za-z0-9_.-]/g, '_')
  return { scenarioPath: candidate, label }
}

async function scenarioRun
(job, spec, checkout) {
  let bin, work, state, frame, trace, ppm, result, pass, outLines, errLines,
      missing, frameLines, finalFrame, finalBufferInk, scale,
      ppmInfo, contractResult, required

  bin = await makeHost(job, checkout, spec.build)
  if (bin == null)
    return 1
  work = Path.join(job.dir, 'work')
  state = Path.join(job.dir, spec.label + '.state')
  frame = Path.join(job.dir, spec.label + '.frame')
  trace = Path.join(job.dir, spec.label + '.trace')
  ppm = Path.join(job.dir, spec.label + '.ppm')
  Fs.mkdirSync(work, { recursive: true })

  result = await runProcess(job,
                            [ bin, '--scenario', spec.scenarioPath,
                              '--work', work,
                              '--state', state, '--frame', frame, '--trace', trace,
                              '--ppm', ppm,
                              '--width', String(spec.width), '--height', String(spec.height) ],
                            { cwd: checkout, timeoutMs: 30000 })
  outLines = result.stdout.split('\n')
  errLines = result.stderr.split('\n')
  pass = (result.code == 0) ? 1 : 0
  if (outLines.some(l => /^PASS \S+/.test(l)) == 0) {
    pass = 0
    summaryLog(job, 'check FAILED: missing PASS line')
  }
  if (outLines.some(l => l.startsWith('info warning=frame_wait_timeout'))) {
    pass = 0
    summaryLog(job, 'check FAILED: frame_wait_timeout')
  }
  required = [ 'libs_loaded', 'display_connect', 'fontconfig', 'freetype', 'shape',
               'core_ready', 'window_configure', 'buffer_surface', 'first_present',
               'ready', 'scenario' ]
  missing = required.filter(s => errLines.some(l => l.startsWith('stage ' + s + ' ')) == 0)
  if (missing.length) {
    pass = 0
    summaryLog(job, 'check FAILED: missing stages ' + missing.join(','))
  }
  frameLines = outLines.filter(l => l.startsWith('info scenario_frame '))
  if (frameLines.length == 0) {
    pass = 0
    summaryLog(job, 'check FAILED: no rendered scenario frames')
  }
  if (frameLines.some(l => /buffer_ink_pixels=[1-9][0-9]*/.test(l)) == 0) {
    pass = 0
    summaryLog(job, 'check FAILED: rendered frames missing buffer ink')
  }
  finalFrame = frameLines.length ? frameLines[ frameLines.length - 1 ] : ''
  finalBufferInk = (/\bbuffer_ink_pixels=(\d+)/.exec(finalFrame) || [])[ 1 ] || '0'
  if (Number(finalBufferInk) <= 0) {
    pass = 0
    summaryLog(job, 'check FAILED: final buffer ink is 0')
  }
  scale = parseScale(result.stdout)
  ppmInfo = checkPpm(ppm, spec.width * scale, spec.height * scale)
  if (ppmInfo.ok == 0) {
    pass = 0
    summaryLog(job, 'check FAILED: ' + ppmInfo.why)
  }
  contractResult = await runProcess(job,
                                    [ Process.execPath,
                                      Path.join(checkout, 'contracts', 'trich-contract.mjs'),
                                      'check', state, frame, trace ],
                                    { cwd: checkout, timeoutMs: 15000 })
  if (contractResult.code != 0) {
    pass = 0
    summaryLog(job, 'check FAILED: contract validation exit=' + contractResult.code)
  }
  summaryLog(job, 'scenario ' + spec.label + ' ' + (pass ? 'PASS' : 'FAIL')
       + ' scale=' + scale + ' final_buffer_ink=' + finalBufferInk
       + ' frames=' + frameLines.length)
  summaryLog(job, 'state: ' + state)
  summaryLog(job, 'frame: ' + frame)
  summaryLog(job, 'trace: ' + trace)
  summaryLog(job, 'work: ' + work)
  if (finalFrame.length)
    summaryLog(job, 'final-frame: ' + finalFrame.trim())
  summaryLog(job, 'ppm: ' + ppm + ' ' + ppmInfo.w + 'x' + ppmInfo.h
       + ' bytes=' + ppmInfo.bytes + ' ink=' + ppmInfo.ink)
  summaryLog(job, 'contracts: ' + (contractResult.code == 0 ? 'ok' : 'FAILED'))
  return pass ? 0 : 1
}

async function renderRun
(job, spec, checkout) {
  let bin, ppm, argv, result, outLines, errLines, pass, surfaceLine,
      scale, ppmInfo, stages

  bin = await makeHost(job, checkout, spec.build)
  if (bin == null)
    return 1
  ppm = Path.join(job.dir, 'frame.ppm')
  argv = [ bin, '--exit-after-ready', '--ppm', ppm,
           '--width', String(spec.width), '--height', String(spec.height) ]
  if (spec.file)
    argv.push(spec.file)
  else
    argv.push('--text', spec.text)
  result = await runProcess(job, argv, { cwd: checkout, timeoutMs: 20000 })
  outLines = result.stdout.split('\n')
  errLines = result.stderr.split('\n')
  pass = (result.code == 0) ? 1 : 0
  stages = parseStages(result.stderr)
  if (stages.ready == null) {
    pass = 0
    summaryLog(job, 'check FAILED: missing stage ready')
  }
  surfaceLine = (outLines.find(l => l.startsWith('info surface=')) || '').trim()
  if (surfaceLine.length == 0) {
    pass = 0
    summaryLog(job, 'check FAILED: missing info surface line')
  }
  scale = parseScale(result.stdout)
  ppmInfo = checkPpm(ppm, spec.width * scale, spec.height * scale)
  if (ppmInfo.ok == 0) {
    pass = 0
    summaryLog(job, 'check FAILED: ' + ppmInfo.why)
  }
  summaryLog(job, 'render ' + (pass ? 'PASS' : 'FAIL') + ' scale=' + scale
       + ' ready_ms=' + fmtMs(stages.ready != null ? stages.ready.ms : null))
  if (surfaceLine.length)
    summaryLog(job, surfaceLine)
  summaryLog(job, 'ppm: ' + ppm + ' ' + ppmInfo.w + 'x' + ppmInfo.h
       + ' bytes=' + ppmInfo.bytes + ' ink=' + ppmInfo.ink)
  return pass ? 0 : 1
}

// --- endpoints ------------------------------------------------------------

function sendHead
(res) {
  res.writeHead(200, { 'content-type': 'text/plain; charset=utf-8',
                       'cache-control': 'no-store',
                       'connection': 'close' })
}

function sendLines
(res, lines) {
  sendHead(res)
  res.end(lines.map(l => l + '\n').join(''))
}

function sendVerdict
(res, lines, code) {
  sendHead(res)
  res.end(lines.concat([ 'exit ' + code ]).map(l => l + '\n').join(''))
}

function diskJobs
() {
  let list

  list = []
  if (Fs.existsSync(JOBS) == 0)
    return list
  for (let dir of Fs.readdirSync(JOBS).sort()) {
    let meta

    meta = Path.join(JOBS, dir, 'meta.json')
    if (Fs.existsSync(meta) == 0)
      continue
    try {
      list.push(JSON.parse(Fs.readFileSync(meta, 'utf8')))
    }
    catch {
    }
  }
  return list
}

function allJobs
() {
  let map

  map = new Map()
  for (let job of diskJobs())
    map.set(job.id, job)
  for (let job of jobs.values())
    map.set(job.id, job)
  return [ ...map.values() ].sort((a, b) => a.started - b.started)
}

function summaryOf
(job) {
  let secs, note

  secs = Math.round((job.ended || Date.now() / 1000) - job.started)
  note = job.exit == null ? '' : ' exit ' + job.exit
  return job.id + ' ' + job.state + note + ' ' + secs + 's ' + job.label
}

function streamJob
(res, job) {
  let offset, timer, done

  offset = 0
  done = 0
  sendHead(res)

  function tick
  () {
    let chunk

    if (done)
      return
    chunk = null
    try {
      chunk = Fs.readFileSync(job.log)
    }
    catch {
      return
    }
    if (chunk.length > offset) {
      if (res.destroyed == 0)
        res.write(chunk.subarray(offset))
      offset = chunk.length
    }
    if ((job.state == 'done') && (offset >= chunk.length)) {
      done = 1
      clearInterval(timer)
      res.end()
    }
  }

  timer = setInterval(tick, 100)
  res.on('close', () => {
    done = 1
    clearInterval(timer)
  })
  tick()
}

function streamStaticJob
(res, job) {
  if (Fs.existsSync(job.log) == 0) {
    sendLines(res, [ 'no such job' ])
    return
  }
  sendHead(res)
  res.end(Fs.readFileSync(job.log))
}

function readBody
(req) {
  return new Promise(resolve => {
                       let data

                       data = ''
                       req.on('data', c => { data += c })
                       req.on('end', () => {
                                          let body

                                          body = null
                                          try {
                                            body = JSON.parse(data || '{}')
                                          }
                                          catch {
                                            resolve(null)
                                            return
                                          }
                                          resolve(body)
                                       })
                     })
}

function badWayland
() {
  let wl

  wl = waylandState()
  if (wl.ok)
    return null
  return [ 'error: this daemon has no Wayland display, so it cannot run the host',
           'start it on the host in the GNOME Wayland session: cd ' + ROOT
           + ' && ./bin/trich-serve start' ]
}

async function handle
(req, res) {
  let path, body, wl, checkout, why, job

  path = (req.url || '/').split('?')[ 0 ].replace(/\/+$/, '') || '/'

  if (req.method == 'GET' && path == '/') {
    wl = waylandState()
    sendLines(res, [ 'ok pid=' + Process.pid + ' root=' + ROOT
                     + ' wayland=' + (wl.ok ? 'yes' : 'no')
                     + ' display=' + (wl.display || '-') ])
    return
  }

  if (req.method == 'GET' && path == '/jobs') {
    let list

    list = allJobs()
    if (list.length == 0)
      sendLines(res, [ '(no jobs)' ])
    else
      sendLines(res, list.map(summaryOf))
    return
  }

  if (req.method == 'GET' && path.startsWith('/job/')) {
    let id

    id = path.slice('/job/'.length)
    if (/^[A-Za-z0-9._-]+$/.test(id) == 0) {
      sendLines(res, [ 'no such job' ])
      return
    }
    job = jobs.get(id)
    if (job != undefined)
      streamJob(res, job)
    else
      streamStaticJob(res, { id, log: Path.join(JOBS, id, 'log') })
    return
  }

  if (req.method == 'POST' && path == '/stop') {
    sendLines(res, [ 'stopping pid ' + Process.pid ])
    setTimeout(() => Process.kill(Process.pid, 'SIGTERM'), 50).unref()
    return
  }

  if (req.method == 'POST' && [ '/startup', '/scenario', '/render' ].includes(path)) {
    body = await readBody(req)
    if (body == null) {
      sendVerdict(res, [ 'bad request: body is not JSON' ], 2)
      return
    }
    why = badWayland()
    if (why != null) {
      sendVerdict(res, why, 1)
      return
    }
    checkout = resolveCheckout(body)
    if (checkout.why) {
      sendVerdict(res, [ 'bad request: ' + checkout.why ], 2)
      return
    }
    if (path == '/startup') {
      let runs, warmup, stages, build, label

      runs = intField(body, 'runs', 5, 1, 50)
      warmup = intField(body, 'warmup', 1, 0, 20)
      stages = intField(body, 'stages', 3, 0, 20)
      if ((runs == null) || (warmup == null) || (stages == null)) {
        sendVerdict(res, [ 'bad request: runs 1..50, warmup 0..20, stages 0..20' ], 2)
        return
      }
      build = buildFlag(body)
      label = 'startup runs=' + runs + ' warmup=' + warmup + ' stages=' + stages
      job = startJob(label,
                     [ 'startup', '--runs', String(runs), '--warmup', String(warmup),
                       '--stages', String(stages) ],
                     (j) => startupRun(j, { runs, warmup, stages, build }, checkout.path),
                     checkout.path)
      streamJob(res, job)
      return
    }
    if (path == '/scenario') {
      let resolved, width, height, build, label

      resolved = resolveScenario(body, checkout.path)
      if (resolved.why) {
        sendVerdict(res, [ 'bad request: ' + resolved.why ], 2)
        return
      }
      width = intField(body, 'width', 800, 64, 4096)
      height = intField(body, 'height', 320, 32, 4096)
      if ((width == null) || (height == null)) {
        sendVerdict(res, [ 'bad request: width 64..4096, height 32..4096' ], 2)
        return
      }
      build = buildFlag(body)
      label = 'scenario ' + resolved.label
      job = startJob(label,
                     [ 'scenario', resolved.label ],
                     (j) => scenarioRun(j,
                                        { scenarioPath: resolved.scenarioPath,
                                          label: resolved.label,
                                          width,
                                          height,
                                          build },
                                        checkout.path),
                     checkout.path)
      streamJob(res, job)
      return
    }
    {
      let file, text, width, height, build, label

      file = null
      text = null
      if (body.file != null) {
        let candidate, resolved

        if (typeof body.file != 'string') {
          sendVerdict(res, [ 'bad request: file must be a string' ], 2)
          return
        }
        candidate = Path.isAbsolute(body.file) ? body.file : Path.join(checkout.path, body.file)
        try {
          resolved = Fs.realpathSync(candidate)
        }
        catch {
          sendVerdict(res, [ 'bad request: file not found: ' + body.file ], 2)
          return
        }
        if (isUnder(resolved, allowedRoots()) == 0) {
          sendVerdict(res, [ 'bad request: file must be under ' + ROOT + ' or ' + WORKTREE_ROOT ], 2)
          return
        }
        try {
          let st

          st = Fs.statSync(resolved)
          if ((st.isFile() == 0) || (st.size > 2 * 1024 * 1024)) {
            sendVerdict(res, [ 'bad request: file must be a regular file <= 2 MiB' ], 2)
            return
          }
        }
        catch {
          sendVerdict(res, [ 'bad request: cannot stat file' ], 2)
          return
        }
        file = resolved
        label = 'render file ' + Path.basename(resolved)
      }
      else if (body.text != null) {
        if ((typeof body.text != 'string') || (body.text.length > 16384)
            || body.text.includes('\0')) {
          sendVerdict(res, [ 'bad request: text must be a string <= 16384 chars without NUL' ], 2)
          return
        }
        text = body.text
        label = 'render text'
      }
      else {
        sendVerdict(res, [ 'bad request: /render needs file or text' ], 2)
        return
      }
      width = intField(body, 'width', 800, 64, 4096)
      height = intField(body, 'height', 200, 32, 4096)
      if ((width == null) || (height == null)) {
        sendVerdict(res, [ 'bad request: width 64..4096, height 32..4096' ], 2)
        return
      }
      build = buildFlag(body)
      job = startJob(label,
                     file != null ? [ 'render', '--file', file ] : [ 'render', '--text' ],
                     (j) => renderRun(j, { file, text, width, height, build }, checkout.path),
                     checkout.path)
      streamJob(res, job)
      return
    }
  }

  sendVerdict(res, [ 'not found: ' + req.method + ' ' + path ], 2)
}

// --- lifecycle ------------------------------------------------------------

function probe
() {
  return new Promise(resolve => {
                       let req, done

                       done = 0
                       let finish = (v) => {
                         if (done)
                           return
                         done = 1
                         resolve(v)
                       }

                       req = Http.request({ socketPath: SOCK,
                                            path: '/',
                                            method: 'GET',
                                            timeout: 2000 },
                                          res => {
                                            let data

                                            data = ''
                                            res.setEncoding('utf8')
                                            res.on('data', c => { data += c })
                                            res.on('end', () => {
                                                               let m

                                                               m = /^ok pid=(\d+) root=(.*?) wayland=(yes|no) display=(.*)$/m.exec(data)
                                                               finish(m ? { pid: Number(m[ 1 ]),
                                                                            root: m[ 2 ],
                                                                            wayland: m[ 3 ],
                                                                            display: m[ 4 ] == '-' ? '' : m[ 4 ] }
                                                                        : { pid: 0,
                                                                            root: '',
                                                                            wayland: 'unknown',
                                                                            display: '' })
                                                             })
                                          })
                       req.on('timeout', () => {
                                               req.destroy()
                                               finish(null)
                                             })
                       req.on('error', () => finish(null))
                       req.end()
                     })
}

function postStop
() {
  return new Promise(resolve => {
                       let req

                       req = Http.request({ socketPath: SOCK,
                                            path: '/stop',
                                            method: 'POST',
                                            timeout: 2000 },
                                          res => {
                                            res.resume()
                                            res.on('end', resolve)
                                          })
                       req.on('timeout', () => {
                                               req.destroy()
                                               resolve()
                                             })
                       req.on('error', () => resolve())
                       req.end('{}')
                     })
}

function serve
(detached) {
  let server, announce, wl

  Fs.mkdirSync(JOBS, { recursive: true })
  Fs.chmodSync(STATE, 0o700)
  wl = waylandState()
  if (detached)
    Fs.writeFileSync(PIDFILE, String(Process.pid))
  else if (Fs.existsSync(PIDFILE))
    Fs.unlinkSync(PIDFILE)

  server = Http.createServer((req, res) => {
                                           handle(req, res).catch(() => {
                                                                   try {
                                                                     res.destroy()
                                                                   }
                                                                   catch {
                                                                   }
                                                                 })
                                         })

  announce = () => {
    Fs.chmodSync(SOCK, 0o600)
    console.log('trich-serve listening on ' + SOCK + ' (pid ' + Process.pid
                + ', root ' + ROOT + ', wayland=' + (wl.ok ? 'yes' : 'no')
                + ', display=' + (wl.display || '-') + ')')
  }

  server.on('error', err => {
                           if ((err.code == 'EADDRINUSE') && Fs.existsSync(SOCK)) {
                             probe().then(info => {
                                                 if ((info != null) && (info.pid > 0)) {
                                                   console.log('already running, pid ' + info.pid
                                                               + ', wayland=' + info.wayland)
                                                   Process.exit(0)
                                                 }
                                                 try {
                                                   Fs.unlinkSync(SOCK)
                                                 }
                                                 catch {
                                                 }
                                                 server.listen(SOCK, announce)
                                               })
                             return
                           }
                           console.log('trich-serve: ' + err.message)
                           Process.exit(1)
                         })

  server.listen(SOCK, announce)

  let stop = () => {
    if (activeChild != null)
      killGroup(activeChild, 'SIGTERM')
    server.close(() => {
                   try {
                     Fs.unlinkSync(SOCK)
                   }
                   catch {
                   }
                   if (detached)
                     try {
                       Fs.unlinkSync(PIDFILE)
                     }
                     catch {
                     }
                   Process.exit(0)
                 })
    setTimeout(() => Process.exit(0), 500).unref()
  }
  Process.on('SIGTERM', stop)
  Process.on('SIGINT', stop)
}

async function startDetached
() {
  let info, wl, note, out, tries

  info = await probe()
  if ((info != null) && (info.pid > 0))
    return 'already running, pid ' + info.pid + ', wayland=' + info.wayland
  if (Fs.existsSync(SOCK)) {
    try {
      Fs.unlinkSync(SOCK)
    }
    catch {
    }
  }
  wl = waylandState()
  note = ''
  if (wl.ok == 0)
    note = ' (no Wayland display in this shell: jobs will be refused; start it from your GNOME Wayland session on the host)'
  out = Fs.openSync(LOGFILE, 'a')
  spawn(Process.execPath, [ Fs.realpathSync(fileURLToPath(import.meta.url)), '_serve' ],
        { cwd: ROOT,
          detached: true,
          stdio: [ 'ignore', out, out ] }).unref()
  // Wait for the detached daemon to bind and answer before returning, so a
  // client run right after `start` never races the socket creation.
  for (tries = 0; tries < 50; tries++) {
    await new Promise(r => setTimeout(r, 100))
    info = await probe()
    if ((info != null) && (info.pid > 0))
      return 'started, pid ' + info.pid + ', socket ' + SOCK
             + ', wayland=' + info.wayland
             + (info.display ? ' display=' + info.display : '') + note
  }
  return 'failed to start (see ' + LOGFILE + ')'
}

function statusLine
(job) {
  let note

  note = job.exit == null ? '' : ' exit ' + job.exit
  return '  ' + job.id + ' ' + job.state + note + ' ' + job.label
}

async function main
(argv) {
  let cmd

  Fs.mkdirSync(STATE, { recursive: true })
  cmd = argv[ 2 ] || 'foreground'

  switch (cmd) {
    case 'foreground':
      serve(false)
      return 0

    case '_serve':
      serve(true)
      return 0

    case 'start': {
      let line

      line = await startDetached()
      console.log(line)
      return line.startsWith('failed') ? 1 : 0
    }

    case 'stop': {
      let info, tries

      info = await probe()
      if ((info == null) || (info.pid == 0)) {
        try {
          Fs.unlinkSync(SOCK)
        }
        catch {
        }
        try {
          Fs.unlinkSync(PIDFILE)
        }
        catch {
        }
        console.log('not running')
        return 0
      }
      await postStop()
      for (tries = 0; tries < 50; tries += 1) {
        await new Promise(r => setTimeout(r, 100))
        if ((await probe()) == null) {
          console.log('stopped')
          return 0
        }
      }
      console.log('still running, pid ' + info.pid + ': stop it where it was started')
      return 1
    }

    case 'status': {
      let info

      info = await probe()
      console.log((info != null) && (info.pid > 0)
                  ? 'running, pid ' + info.pid + ', wayland=' + info.wayland
                    + ', display=' + (info.display || '-') + ', root=' + info.root
                  : 'not running (the user starts it on the host in a GNOME Wayland terminal: cd '
                    + ROOT + ' && ./bin/trich-serve start)')
      if (Fs.existsSync(JOBS))
        for (let job of diskJobs())
          console.log(statusLine(job))
      return (info != null) && (info.pid > 0) ? 0 : 1
    }

    case 'logs': {
      let id, path

      id = argv[ 3 ]
      if (id == undefined) {
        let dirs

        dirs = Fs.existsSync(JOBS) ? Fs.readdirSync(JOBS).sort() : []
        if (dirs.length == 0) {
          console.log('no jobs')
          return 1
        }
        id = dirs[ dirs.length - 1 ]
      }
      if (/^[A-Za-z0-9._-]+$/.test(id) == 0) {
        console.log('no such job: ' + id)
        return 1
      }
      path = Path.join(JOBS, id, 'log')
      if (Fs.existsSync(path) == 0) {
        console.log('no such job: ' + id)
        return 1
      }
      Process.stdout.write(Fs.readFileSync(path, 'utf8'))
      return 0
    }

    default:
      console.log('usage: trich-serve start|stop|status|logs [ID]|foreground')
      return 1
  }
}

Promise.resolve(main(Process.argv)).then(code => {
                                                if (typeof code == 'number')
                                                  Process.exitCode = code
                                              })
