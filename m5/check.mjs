#!/usr/bin/env node

// M5-T4 regression / performance / scenario orchestrator gate.
//
// Stages (prints PASS/FAIL per stage; exits nonzero on any failure):
//   1. build: make -C logic-go build + host-wayland build
//   2. fixture: load m5/fixtures/m5-cockpit.events.jsonl with the current Go
//      service and verify main/subagent, multi-hunk diff, tool errors,
//      permission + form question
//   3. logic-go: make -C logic-go test (all stages)
//   4. agent-cli: node agent-cli/demo.mjs
//   5. agent-cli socket: node agent-cli/socket-demo.mjs
//   6. host-wayland: make -C host-wayland check
//   7. m4: node m4/check.mjs --with-real (real local opencode
//      v2.4.4 serve smoke; --skip-real keeps the deterministic M4 check but
//      omits --with-real)
//   8. contracts: run scenarios/open-edit-save.scn through Go and check/replay
//      with contracts/trich-contract.mjs
//   9. oracle: static validation of the committed legacy fixtures (the frozen
//      Electron Bred replay is opt-in via --legacy-oracle; --skip-oracle skips)
//  10. perf: node m5/perf.mjs (5-run cold/warm/restore budgets,
//      writes out/m5/perf.json)
//  11. workflow: ./m5/workflow-host.sh when M5-T1/T2 features are
//      present (or --with-workflow); otherwise SKIPPED with a note. --skip-
//      workflow always skips.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { ContextSession } from '../agent-cli/context-session.mjs'

const RAW_ARGV = Process.argv.slice(2)
const LOCK_BYPASS = RAW_ARGV.includes('--help') || RAW_ARGV.includes('-h') ||
  RAW_ARGV.includes('--list')

if ((Process.env.TRICH_HEAVY_LOCK_HELD || '') != '1' && !LOCK_BYPASS) {
  const script = Url.fileURLToPath(import.meta.url)
  const helper = Path.resolve(Path.dirname(script), '../bin/with-heavy-lock')
  const res = spawnSync(helper, [ Process.execPath, script, ...Process.argv.slice(2) ],
    { stdio: 'inherit' })

  if (res.error)
    throw res.error
  Process.exit(res.status == null ? 1 : res.status)
}

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(here, '..')
const logicDir = Path.join(repoRoot, 'logic-go')
const hostDir = Path.join(repoRoot, 'host-wayland')
const binary = Path.resolve(Process.env.TRICH_M5_BIN ||
  Path.join(logicDir, '.build', 'trich-service'))
const fixture = Path.join(here, 'fixtures', 'm5-cockpit.events.jsonl')
const contract = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const m4Check = Path.join(repoRoot, 'm4', 'check.mjs')
const oracleRun = Path.join(repoRoot, 'oracle', 'run.mjs')
const perfScript = Path.join(here, 'perf.mjs')
const workflowScript = Path.join(here, 'workflow-host.sh')
const scenario = Path.join(repoRoot, 'scenarios', 'open-edit-save.scn')
const argv = RAW_ARGV
const opts = {
  tier: 'full',
  skipOracle: argv.includes('--skip-oracle'),
  legacyOracle: argv.includes('--legacy-oracle'),
  skipReal: argv.includes('--skip-real'),
  withWorkflow: argv.includes('--with-workflow'),
  skipWorkflow: argv.includes('--skip-workflow'),
  skipLogic: argv.includes('--skip-logic'),
  skipHost: argv.includes('--skip-host'),
  deferQuietFile: null,
  list: argv.includes('--list'),
  help: argv.includes('--help') || argv.includes('-h'),
  json: null,
}

// Documented fast worker subset for m5/check (smoke only; full keeps every
// existing stage/assertion). test-gate.mjs runs the full host/logic suites as
// orchestrated stages and invokes m5/check with --skip-logic --skip-host full
// so there is no duplicate host/logic execution.
const M5_STAGES = [
  { name: 'build', tier: 'fast', desc: 'build logic-go + host-wayland prerequisites' },
  { name: 'fixture', tier: 'fast', desc: 'M5 cockpit fixture view/diff/attention assertions' },
  { name: 'logic-go-test', tier: 'full', desc: 'logic-go/test.sh full stage suite' },
  { name: 'agent-cli-demo', tier: 'fast', desc: 'agent-cli demo edit/search/save' },
  { name: 'agent-cli-socket-demo', tier: 'full', desc: 'agent-cli socket demo token/role/conflict' },
  { name: 'host-wayland-check', tier: 'full', desc: 'host-wayland make check full host suite' },
  { name: 'm4-check', tier: 'full', desc: 'm4 deterministic + real-smoke check' },
  { name: 'contracts', tier: 'fast', desc: 'scenario contract check/replay' },
  { name: 'oracle', tier: 'full', desc: 'oracle fixture static validation (legacy Electron opt-in)' },
  { name: 'm5-perf', tier: 'full', desc: 'm5 cold/warm/restore perf budgets' },
  { name: 'm5-workflow', tier: 'full', desc: 'm5 workflow-host.sh' },
]
const M5_STAGE_TIER = new Map(M5_STAGES.map(s => [ s.name, s.tier ]))

if (opts.help) {
  console.log(`usage: m5/check.mjs [options]

Options:
  --tier MODE          full (default) or fast (documented worker smoke subset:
                       build, fixture, agent-cli-demo, contracts; other stages
                       are recorded as explicit skips)
  --fast               alias for --tier fast
  --skip-oracle        skip oracle fixture validation
  --legacy-oracle      re-run the frozen legacy Electron Bred against fixtures
  --skip-real          pass m4/check.mjs without --with-real
  --with-workflow      force m5 workflow-host.sh
  --skip-workflow      skip m5 workflow-host.sh
  --skip-logic         skip logic-go-test (used by test-gate full orchestration)
  --skip-host          skip host-wayland-check (used by test-gate full orchestration)
  --defer-quiet-file PATH
                       run non-budget stages first, wait for PATH, then run
                       timing-sensitive m4-check/m5-perf (test-gate full overlap)
  --json PATH          write trich-m5-check/v1 timing/status JSON
  TRICH_M5_PERF_AFFINITY=CPULIST
                       optional Linux taskset affinity pin for m5-perf only
                       (environment control; recorded by capture tools)
  TRICH_M5_PERF_SETTLE_MS N
                       idle settle wait before m5-perf (default 20000; 0
                       disables; avoids measuring immediately after a
                       CPU-heavy host/logic stage)
  --list               list stage name, tier and description without locking
  -h, --help           show this help`)
  Process.exit(0)
}

if (opts.list) {
  for (const s of M5_STAGES)
    console.log(s.name + '\t' + s.tier + '\t' + s.desc)
  Process.exit(0)
}

for (let i = 0; i < argv.length; i++) {
  const a = argv[i]

  if (a == '--json') {
    const v = argv[++i]

    if (!v)
      throw new Error('--json needs a path')
    opts.json = Path.resolve(v)
    continue
  }
  if (a.startsWith('--json=')) {
    opts.json = Path.resolve(a.slice('--json='.length))
    continue
  }
  if (a == '--tier') {
    const v = argv[++i]

    if (v != 'fast' && v != 'full')
      throw new Error('--tier must be fast or full')
    opts.tier = v
    continue
  }
  if (a.startsWith('--tier=')) {
    const v = a.slice('--tier='.length)

    if (v != 'fast' && v != 'full')
      throw new Error('--tier must be fast or full')
    opts.tier = v
    continue
  }
  if (a == '--fast') {
    opts.tier = 'fast'
    continue
  }
  if (a == '--defer-quiet-file') {
    const v = argv[++i]

    if (!v)
      throw new Error('--defer-quiet-file needs a path')
    opts.deferQuietFile = Path.resolve(v)
    continue
  }
  if (a.startsWith('--defer-quiet-file=')) {
    opts.deferQuietFile = Path.resolve(a.slice('--defer-quiet-file='.length))
    continue
  }
  if ([ '--skip-oracle', '--legacy-oracle', '--skip-real', '--with-workflow', '--skip-workflow',
        '--skip-logic', '--skip-host' ].includes(a))
    continue
  throw new Error('unknown option: ' + a)
}

const fastTier = opts.tier == 'fast'
function tierSkip(stage) {
  if (fastTier && M5_STAGE_TIER.get(stage) != 'fast')
    return 'tier fast'
  return null
}

function check(cond, message) {
  if (!cond)
    throw new Error(message)
}

function baseEnv() {
  const env = { ...Process.env }
  const goBinDir = '/home/matt/tools/m2/go/bin'

  if (Fs.existsSync(Path.join(goBinDir, 'go')) &&
      !(env.PATH || '').split(':').includes(goBinDir))
    env.PATH = goBinDir + ':' + (env.PATH || '')
  return env
}

function runCmd(label, cmd, args, runOpts = {}) {
  const started = Date.now()
  const r = spawnSync(cmd, args, {
    cwd: repoRoot,
    env: { ...baseEnv(), ...(runOpts.env || {}) },
    encoding: 'utf8',
    timeout: runOpts.timeout || 300000,
    maxBuffer: 64 * 1024 * 1024,
  })

  if (r.error)
    throw new Error(label + ': spawn failed: ' + r.error.message)
  const out = r.stdout || ''
  const err = r.stderr || ''

  if (r.status != 0)
    throw new Error(label + ': command failed rc=' + r.status + '\n' +
      (out + err).trim().slice(-6000))
  if (runOpts.echo !== false) {
    if (out.trim())
      process.stdout.write(out.trimEnd() + '\n')
    if (err.trim())
      process.stderr.write(err.trimEnd() + '\n')
  }
  console.log('m5-check: PASS ' + label + ' (' + (Date.now() - started) + 'ms)')
}

async function checkFixture(tempRoot) {
  const work = Path.join(tempRoot, 'fixture-work')

  Fs.mkdirSync(work, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'parser.go'), 'package parser\n', 'utf8')
  const c = new ContextSession({
    bin: binary,
    cwd: work,
    args: [ '--service', 'stdio', '--role', 'command',
            '--opencode-fixture', fixture ],
  })

  try {
    await c.ready()
    const hello = await c.request({
      v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'command',
    })

    check(hello.ok === true, 'fixture hello failed: ' + JSON.stringify(hello).slice(0, 300))
    const r = await c.request({ v: 1, op: 'view' })

    check(r.ok === true, 'fixture view failed: ' + JSON.stringify(r).slice(0, 300))
    const views = r.view.views || []
    const main = views.find(v => v.kind == 'external-stream' && v.external &&
      v.external.session_id == 'ses_main')
    const sub = views.find(v => v.kind == 'external-stream' && v.external &&
      v.external.session_id == 'ses_sub')

    check(main && sub, 'fixture missing main/subagent Code views')
    check(sub.external.lane == 'subagent' && sub.external.parent_session_id == 'ses_main',
      'fixture subagent lane identity mismatch')
    const patch = main.external.parts.find(p => p.id == 'call_patch')

    check(patch && patch.status == 'completed' && Array.isArray(patch.diff) &&
      patch.diff.length == 11 &&
      patch.diff.filter(d => d.kind == 'add').length == 3 &&
      patch.diff.filter(d => d.kind == 'del').length == 2 &&
      patch.diff.filter(d => d.kind == 'context').length == 6 &&
      patch.path == 'parser.go' && patch.line == 2,
      'fixture multi-hunk edit diff mismatch: ' + JSON.stringify(patch).slice(0, 400))
    const err = main.external.parts.find(p => p.id == 'call_error')

    check(err && err.status == 'error' &&
      err.error == 'target snippet not found' &&
      err.path == 'parser.go' && err.line == 9,
      'fixture main tool error mismatch: ' + JSON.stringify(err).slice(0, 400))
    const subErr = sub.external.parts.find(p => p.id == 'call_sub_err')

    check(subErr && subErr.status == 'error' && subErr.error &&
      subErr.path == 'tests/missing_test.go',
      'fixture subagent tool error mismatch: ' + JSON.stringify(subErr).slice(0, 400))
    check(main.external.pending_permission &&
      main.external.pending_permission.id == 'perm_1' &&
      main.external.pending_question &&
      main.external.pending_question.id == 'form_1',
      'fixture missing pending permission/form question')
    const attention = r.view.domain && r.view.domain.attention || []

    check(attention.some(a => a.kind == 'permission' && a.id == 'perm_1') &&
      attention.some(a => a.kind == 'question' && a.id == 'form_1'),
      'fixture domain attention missing permission/question')
    const q = await c.request({ v: 1, op: 'quit' })

    check(q.ok === true, 'fixture quit failed')
    console.log('m5-check: PASS fixture load (' +
      views.length + ' views, multi-hunk diff=11 lines [3 add/2 del/6 context], ' +
      '2 tool errors, permission perm_1, form form_1)')
  }
  finally {
    await c.close().catch(() => {})
  }
}

function checkContracts(tempRoot) {
  const root = Path.join(tempRoot, 'contracts')
  const work = Path.join(root, 'work')
  const state = Path.join(root, 'open.state')
  const frame = Path.join(root, 'open.frame')
  const trace = Path.join(root, 'open.trace')

  Fs.mkdirSync(work, { recursive: true })
  runCmd('contracts: go scenario open-edit-save',
    binary, [ 'run', scenario, '--work', work,
              '--state', state, '--frame', frame, '--trace', trace ],
    { echo: false })
  runCmd('contracts: trich-contract check',
    Process.execPath, [ contract, 'check', scenario, state, frame, trace ],
    { echo: false })
  runCmd('contracts: trich-contract replay',
    Process.execPath, [ contract, 'replay', scenario ],
    { echo: true })
}

async function detectM5ServiceFeatures() {
  const work = Path.join(Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir(),
    'm5-detect-' + Process.pid + '-' + Date.now())

  Fs.mkdirSync(work, { recursive: true })
  const c = new ContextSession({
    bin: binary,
    cwd: work,
    args: [ '--service', 'stdio', '--role', 'command',
            '--opencode-fixture', fixture ],
  })

  try {
    await c.ready()
    const hello = await c.request({
      v: 1, op: 'hello', protocol: 'trich-context', protocol_version: 1,
      role: 'command',
    })
    const caps = hello.capabilities || []

    if (!caps.includes('dir-watch'))
      return { merged: false, reason: 'hello capabilities lack dir-watch (M5-T1)' }
    const att = await c.request({ v: 1, op: 'attention', action: 'list' })

    if (!att.ok)
      return { merged: false, reason: 'attention op not implemented (M5-T2): ' + att.code }
    const help = spawnSync(binary, [ '--help' ], { encoding: 'utf8' })

    if (/--dir-watch-interval/.test(help.stdout || ''))
      return { merged: true, reason: 'M5-T1/T2 service features present' }
    return { merged: false, reason: '--dir-watch-interval missing' }
  }
  catch (err) {
    return { merged: false, reason: String(err && err.message || err) }
  }
  finally {
    await c.close().catch(() => {})
    // stdio temp workspace is removed by the service on exit when omitted, but
    // make sure a created work dir is cleaned here.
    try { Fs.rmSync(work, { recursive: true, force: true }) } catch {}
  }
}

let activeStageStart = 0

async function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m5-check-'))
  const started = Date.now()
  const results = []

  activeStageStart = started

  const record = (name, pass, detail, wall_ms) => {
    results.push({ name, pass, detail, wall_ms })
    const status = pass === true ? 'PASS' : (pass === 'skip' ? 'SKIP' : 'FAIL')
    const line = 'm5-check: ' + status + ' stage ' + name + ' wall_ms=' + wall_ms

    if (pass === false)
      console.error(line + (detail ? ': ' + detail : ''))
    else
      console.log(line + (pass === 'skip' && detail ? ': ' + detail : ''))
  }

  const writeReport = () => {
    if (!opts.json)
      return
    const stages = results.map(r => ({
      name: r.name,
      status: r.pass === true ? 'pass' : (r.pass === 'skip' ? 'skip' : 'fail'),
      pass: r.pass,
      wall_ms: r.wall_ms
    }))
    const totalWall = Date.now() - started
    const skippedStages = stages.filter(s => s.status == 'skip').map(s => s.name)
    const data = {
      schema: 'trich-m5-check/v1',
      timestamp: new Date().toISOString(),
      tier: opts.tier,
      mode: opts.tier,
      total_wall_ms: totalWall,
      selected_count: stages.filter(s => s.status != 'skip').length,
      skipped_stage_count: skippedStages.length,
      skipped_stages: skippedStages,
      counts: {
        total: stages.length,
        pass: stages.filter(s => s.status == 'pass').length,
        skip: stages.filter(s => s.status == 'skip').length,
        fail: stages.filter(s => s.status == 'fail').length
      },
      stages,
      slowest: stages.slice()
        .sort((a, b) => b.wall_ms - a.wall_ms || a.name.localeCompare(b.name))
        .slice(0, 5)
        .map(s => s.name)
    }

    Fs.mkdirSync(Path.dirname(opts.json), { recursive: true })
    Fs.writeFileSync(opts.json, JSON.stringify(data, null, 2) + '\n')
  }

  const runStage = async (name, fn) => {
    const stageStart = Date.now()

    activeStageStart = stageStart
    try {
      const out = await fn()
      const wall = Date.now() - stageStart

      if (out && out.skip) {
        record(name, 'skip', out.reason, wall)
        return true
      }
      record(name, true, '', wall)
      return true
    }
    catch (err) {
      record(name, false, String(err && (err.stack || err.message) || err), Date.now() - stageStart)
      return false
    }
  }

  try {
    // Build is a prerequisite for every other stage.
    const buildStart = Date.now()

    try {
      console.log('m5-check: build logic-go')
      runCmd('build: logic-go', 'make', [ '-C', logicDir, 'build' ], { echo: false })
      console.log('m5-check: build host-wayland')
      runCmd('build: host-wayland', 'make', [ '-C', hostDir ], { echo: false })
      record('build', true, '', Date.now() - buildStart)
    }
    catch (err) {
      record('build', false, String(err && (err.stack || err.message) || err), Date.now() - buildStart)
      console.error('m5-check: FAIL build prerequisite failed; stopping')
      writeReport()
      process.exitCode = 1
      return
    }

    await runStage('fixture', async () => {
      await checkFixture(tempRoot)
      console.log('m5-check: PASS stage fixture wall_ms=' + (Date.now() - activeStageStart))
    })

    // Bounded nested concurrency (never above the 3-job host-load budget) cuts
    // the dominant logic/host stages while inheriting this runner's outer heavy
    // lock. Explicit HOST_TEST_JOBS/TRICH_HOST_TEST_JOBS/
    // TRICH_LOGIC_TEST_JOBS overrides win (including 1 for serial baselines).
    if (opts.skipLogic || fastTier) {
      record('logic-go-test', 'skip', opts.skipLogic ? '--skip-logic' : tierSkip('logic-go-test'), 0)
    }
    else {
      await runStage('logic-go-test', () =>
        runCmd('logic-go test', 'make', [ '-C', logicDir, 'test' ], {
          timeout: 300000,
          env: {
            TRICH_LOGIC_TEST_JOBS: Process.env.TRICH_LOGIC_TEST_JOBS || '3',
          },
        }))
    }

    await runStage('agent-cli-demo', () =>
      runCmd('agent-cli demo', Process.execPath,
        [ Path.join(repoRoot, 'agent-cli', 'demo.mjs') ]))

    if (fastTier) {
      record('agent-cli-socket-demo', 'skip', tierSkip('agent-cli-socket-demo'), 0)
    }
    else {
      await runStage('agent-cli-socket-demo', () =>
        runCmd('agent-cli socket demo', Process.execPath,
          [ Path.join(repoRoot, 'agent-cli', 'socket-demo.mjs') ]))
    }

    if (opts.skipHost || fastTier) {
      record('host-wayland-check', 'skip', opts.skipHost ? '--skip-host' : tierSkip('host-wayland-check'), 0)
    }
    else {
      await runStage('host-wayland-check', () =>
        runCmd('host-wayland check', 'make', [ '-C', hostDir, 'check' ], {
          timeout: 600000,
          env: {
            HOST_TEST_JOBS: Process.env.HOST_TEST_JOBS ||
              Process.env.TRICH_HOST_TEST_JOBS || '3',
          },
        }))
    }

    const runM4 = async () => {
      if (fastTier) {
        record('m4-check', 'skip', tierSkip('m4-check'), 0)
        return
      }
      await runStage('m4-check', () =>
        runCmd('m4 check' + (opts.skipReal ? ' (--skip-real)' : ' --with-real'),
          Process.execPath, opts.skipReal ? [ m4Check ] : [ m4Check, '--with-real' ],
          { timeout: 300000 }))
    }

    const runContracts = async () => {
      await runStage('contracts', async () => {
        checkContracts(tempRoot)
      })
    }

    const runOracle = async () => {
      if (opts.skipOracle || fastTier) {
        record('oracle', 'skip', opts.skipOracle ? '--skip-oracle' : tierSkip('oracle'), 0)
        return
      }
      if (opts.legacyOracle) {
        await runStage('oracle', () =>
          runCmd('oracle legacy Electron repeat 2', Process.execPath,
            [ oracleRun, '--legacy', '--repeat', '2' ], { timeout: 300000 }))
        return
      }
      await runStage('oracle', () =>
        runCmd('oracle fixture validation', Process.execPath, [ oracleRun ],
          { timeout: 60000 }))
    }

    const runPerf = async () => {
      if (fastTier) {
        record('m5-perf', 'skip', tierSkip('m5-perf'), 0)
        return
      }
      const perfAffinity = String(Process.env.TRICH_M5_PERF_AFFINITY || '').trim()
      const settleRaw = Process.env.TRICH_M5_PERF_SETTLE_MS
      const settleMs = settleRaw == null || settleRaw === ''
        ? 20000
        : Math.max(0, Number(settleRaw) || 0)

      if (settleMs > 0) {
        console.log('m5-check: settle wait ' + settleMs +
          'ms before m5-perf (timing-sensitive quiet-tail CPU settle)')
        await new Promise(resolve => setTimeout(resolve, settleMs))
      }

      await runStage('m5-perf', () => {
        if (Process.platform == 'linux' && perfAffinity.length > 0) {
          return runCmd('m5 perf (taskset -c ' + perfAffinity + ')',
            'taskset', [ '-c', perfAffinity, Process.execPath, perfScript ],
            { timeout: 180000 })
        }
        return runCmd('m5 perf', Process.execPath, [ perfScript ], { timeout: 180000 })
      })
    }

    const runWorkflow = async () => {
      if (fastTier) {
        record('m5-workflow', 'skip', tierSkip('m5-workflow'), 0)
        return
      }
      if (opts.skipWorkflow) {
        record('m5-workflow', 'skip', '--skip-workflow', 0)
        return
      }
      const detection = opts.withWorkflow
        ? { merged: true, reason: '--with-workflow' }
        : await detectM5ServiceFeatures()

      if (!detection.merged) {
        record('m5-workflow', 'skip',
          detection.reason + '; workflow-host.sh auto-runs after M5-T1/T2/T3 merge (or pass --with-workflow)', 0)
        return
      }
      await runStage('m5-workflow', () =>
        runCmd('m5 workflow-host.sh', workflowScript, [], { timeout: 300000 }))
    }

    if (opts.deferQuietFile) {
      // Full test-gate overlap: run non-budget stages while host/logic are
      // still active, then wait for the orchestrator's quiet-gate marker before
      // the timing-sensitive m4-check/m5-perf budget stages.
      const quietWaitStart = Date.now()

      await runContracts()
      await runWorkflow()
      if (!Fs.existsSync(opts.deferQuietFile)) {
        console.log('m5-check: waiting for quiet gate ' + opts.deferQuietFile)
        while (!Fs.existsSync(opts.deferQuietFile)) {
          if (Date.now() - quietWaitStart > 1800000)
            throw new Error('m5-check: timed out waiting for quiet gate ' + opts.deferQuietFile)
          await new Promise(resolve => setTimeout(resolve, 25))
        }
      }
      console.log('m5-check: quiet gate open after ' + (Date.now() - quietWaitStart) + 'ms')
      // Keep the timing-sensitive m5-perf budgets and m4-check in the quiet
      // tail; the default oracle check is static (Electron replay is opt-in
      // via --legacy-oracle and also runs here). Perf runs before m4 so the
      // real-smoke load cannot spill into its tight warm-first-frame budget.
      await runOracle()
      await runPerf()
      await runM4()
    }
    else {
      await runContracts()
      await runOracle()
      await runPerf()
      await runM4()
      await runWorkflow()
    }
  }
  finally {
    try { Fs.rmSync(tempRoot, { recursive: true, force: true }) } catch {}
  }

  const failed = results.filter(r => r.pass === false)
  const skipped = results.filter(r => r.pass === 'skip')

  for (const r of results)
    console.log('m5-check: ' + (r.pass === true ? 'PASS' : (r.pass === 'skip' ? 'SKIP' : 'FAIL')) +
      ' ' + r.name + ' wall_ms=' + r.wall_ms)
  writeReport()
  if (failed.length > 0) {
    console.error('m5-check: FAIL ' + failed.length + ' stage(s) failed (' +
      failed.map(r => r.name).join(', ') + ') in ' + (Date.now() - started) + 'ms')
    Process.exitCode = 1
    return
  }
  console.log('m5-check: PASS all runnable M5 gate stages in ' +
    (Date.now() - started) + 'ms' +
    (skipped.length ? ' (skipped: ' + skipped.map(r => r.name).join(', ') + ')' : ''))
}

main().catch(err => {
  console.error('m5-check: FAIL ' + String(err && (err.stack || err.message) || err))
  Process.exit(1)
})
