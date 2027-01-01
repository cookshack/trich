#!/usr/bin/env node

// Self-test for bench/gate-stats.mjs: synthetic trich-test-gate/v1 fixtures,
// statistic/failure/mixed-head/schema behavior. No heavy lock, no gate runs.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const script = Path.join(here, 'gate-stats.mjs')
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tempDir = Fs.mkdtempSync(Path.join(tmpBase, 'gate-stats-selftest-'))
let checks = 0
let failures = 0

function check(name, ok, detail) {
  checks++
  if (ok) {
    console.log('gate-stats-selftest: PASS ' + name)
    return
  }
  failures++
  console.log('gate-stats-selftest: FAIL ' + name + (detail ? ': ' + detail : ''))
}

function run(args) {
  const r = spawnSync(Process.execPath, [ script, ...args ], {
    encoding: 'utf8', maxBuffer: 8 * 1024 * 1024, timeout: 60000,
  })
  if (r.error)
    throw r.error
  return { status: r.status, stdout: r.stdout || '', stderr: r.stderr || '' }
}

function gate(mode, head, wallMs, ok, failedStage, stageCpu) {
  return {
    schema: 'trich-test-gate/v1',
    mode,
    ok: ok ? 1 : 0,
    failed_stage: failedStage,
    meta: {
      gitHead: head,
      elapsed_ms: wallMs,
      lock_wait_ms: 10,
      budget_met: wallMs <= (mode == 'fast' ? 30000 : 120000),
      budgets: {
        fast_target_wall_ms: 30000,
        fast_stretch_wall_ms: 15000,
        full_target_wall_ms: 120000,
        full_stretch_wall_ms: 90000,
      },
    },
    stages: (stageCpu || [ 100 ]).map((c, i) => ({ name: 'stage' + i, cpu_ms: c })),
  }
}

function writeJson(name, data) {
  const file = Path.join(tempDir, name)
  Fs.writeFileSync(file, JSON.stringify(data, null, 2) + '\n')
  return file
}

Process.on('exit', () => {
  try { Fs.rmSync(tempDir, { recursive: true, force: true }) } catch {}
})

{
  const files = [
    writeJson('p1.json', gate('fast', 'abc', 1000, true, null, [ 100, 20 ])),
    writeJson('p2.json', gate('fast', 'abc', 2000, true, null, [ 200, 40 ])),
    writeJson('p3.json', gate('fast', 'abc', 3000, true, null, [ 300, 60 ])),
  ]
  const out = Path.join(tempDir, 'stats.json')
  const r = run([ '--json', out, ...files ])
  const doc = JSON.parse(Fs.readFileSync(out, 'utf8'))
  const s = doc.modes.fast
  check('all-pass runs aggregate (exit 0)', r.status == 0 && doc.ok == 1,
    'status=' + r.status)
  check('wall p50/p95 linear interpolation',
    s.wall_ms.p50 == 2000 && s.wall_ms.p95 == 2900 &&
    s.wall_ms.min == 1000 && s.wall_ms.max == 3000,
    JSON.stringify(s.wall_ms))
  check('cpu sums stages and aggregates',
    s.cpu_ms.min == 120 && s.cpu_ms.p50 == 240 && s.cpu_ms.p95 == 348,
    JSON.stringify(s.cpu_ms))
  check('budget and head/run counts',
    s.runs == 3 && s.ok_runs == 3 && s.failed_runs == 0 &&
    s.heads_consistent == true && s.budget_met_runs == 3 &&
    s.budget_ms == 30000,
    JSON.stringify(s))
}

{
  const files = [
    writeJson('f1.json', gate('fast', 'abc', 1000, true, null)),
    writeJson('f2.json', gate('fast', 'abc', 2000, false, 'logic-go')),
  ]
  const r = run(files)
  check('failed run exits 1 and names stage',
    r.status == 1 && /mode=fast runs=2 ok=1 failed=1/.test(r.stdout) &&
    /failed_stages=logic-go/.test(r.stdout),
    'status=' + r.status + ' out=' + r.stdout)
}

{
  const files = [
    writeJson('h1.json', gate('fast', 'aaa', 1000, true, null)),
    writeJson('h2.json', gate('fast', 'bbb', 1000, true, null)),
  ]
  const r = run(files)
  check('mixed git heads rejected', r.status == 1 &&
    /heads_consistent=false/.test(r.stdout), 'status=' + r.status + ' out=' + r.stdout)
}

{
  const files = [
    writeJson('m1.json', gate('fast', 'abc', 1000, true, null)),
    writeJson('m2.json', gate('full', 'abc', 5000, true, null)),
  ]
  const out = Path.join(tempDir, 'modes.json')
  const r = run([ '--json=' + out, ...files ])
  const doc = JSON.parse(Fs.readFileSync(out, 'utf8'))
  check('modes grouped separately', r.status == 0 && doc.modes.fast.runs == 1 &&
    doc.modes.full.runs == 1, 'status=' + r.status)
}

{
  const bad = writeJson('bad.json', { schema: 'other/v1', mode: 'fast' })
  const r = run([ bad ])
  check('invalid schema exits 2', r.status == 2 && /trich-test-gate\/v1/.test(r.stderr),
    'status=' + r.status + ' err=' + r.stderr)
  const e = run([])
  check('missing inputs exits 2', e.status == 2, 'status=' + e.status)
  const h = run([ '--help' ])
  check('--help exits 0', h.status == 0 && /gate-stats\.mjs/.test(h.stdout),
    'status=' + h.status)
}

console.log('gate-stats-selftest: ' + (failures ? 'FAIL' : 'PASS') +
  ' checks=' + checks + ' failures=' + failures)
if (failures > 0)
  Process.exitCode = 1
