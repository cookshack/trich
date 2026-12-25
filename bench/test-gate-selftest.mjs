#!/usr/bin/env node

// Self-test for todo 091 test-tier manifest/coverage/test-gate selection.
// Fast, no heavy lock, no full suites: validates the committed coverage matrix
// against live runner discovery, synthetic drift/coverage-drop negatives, and
// the orchestrator --list selection/skip plan for fast and full modes.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import {
  discoverHost, discoverLogic, discoverM5, repoRootDir, readManifest,
  validateCoverage,
} from './test-tier-config.mjs'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
const coverageScript = Path.join(here, 'test-coverage.mjs')
const gateScript = Path.join(here, 'test-gate.mjs')
const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tempDir = Fs.mkdtempSync(Path.join(tmpBase, 'test-gate-selftest-'))
let checks = 0
let failures = 0

function check(name, ok, detail) {
  checks++
  if (ok) {
    console.log('test-gate-selftest: PASS ' + name)
    return
  }
  failures++
  console.log('test-gate-selftest: FAIL ' + name + (detail ? ': ' + detail : ''))
}

function clone(v) {
  return JSON.parse(JSON.stringify(v))
}

function run(script, args) {
  const r = spawnSync(Process.execPath, [ script, ...args ], {
    encoding: 'utf8', maxBuffer: 16 * 1024 * 1024, timeout: 60000,
  })
  if (r.error)
    throw r.error
  return { status: r.status, stdout: r.stdout || '', stderr: r.stderr || '' }
}

Process.on('exit', () => {
  try { Fs.rmSync(tempDir, { recursive: true, force: true }) } catch {}
})

const manifest = readManifest()
const live = { host: discoverHost(), logic: discoverLogic(), m5: discoverM5() }

{
  const cov = validateCoverage(manifest, live)
  check('committed manifest matches live runners',
    cov.ok == 1 && cov.errors.length == 0,
    cov.errors.join('; '))
  check('coverage counts full=192 fast=143',
    cov.counts.full_total == 192 && cov.counts.fast_total == 143 &&
    cov.counts.host_full == 120 && cov.counts.host_fast == 112 &&
    cov.counts.logic_full == 61 && cov.counts.logic_fast == 27 &&
    cov.counts.m5_full == 11 && cov.counts.m5_fast == 4,
    JSON.stringify(cov.counts))
}

{
  const m = clone(manifest)
  m.host.fast_scripts = m.host.fast_scripts.slice(0, -1)
  const cov = validateCoverage(m, live)
  check('synthetic host fast subset drop fails parity',
    cov.ok == 0 && cov.errors.some(e => /host\.fast_scripts|host\.counts/.test(e)),
    cov.errors.join('; '))
}

{
  const m = clone(manifest)
  m.host.feature_scripts = m.host.feature_scripts.slice(0, -1)
  const cov = validateCoverage(m, live)
  check('synthetic missing host script fails parity',
    cov.ok == 0 && cov.errors.some(e => /live runner has unlisted entries/.test(e)),
    cov.errors.join('; '))
}

{
  const m = clone(manifest)
  m.logic_go.fast_stages = m.logic_go.fast_stages.slice(0, -1)
  const cov = validateCoverage(m, live)
  check('synthetic logic fast subset drift fails parity',
    cov.ok == 0 && cov.errors.some(e => /logic_go\.fast_stages/.test(e)),
    cov.errors.join('; '))
}

{
  const m = clone(manifest)
  m.logic_go.stages[0].tier = 'full'
  const cov = validateCoverage(m, live)
  check('synthetic logic stage tier/name drift fails parity',
    cov.ok == 0 && cov.errors.some(e => /logic_go stage 1 differs/.test(e)),
    cov.errors.join('; '))
}

{
  const m = clone(manifest)
  m.m5.fast_stages = m.m5.fast_stages.slice(0, -1)
  const cov = validateCoverage(m, live)
  check('synthetic m5 fast subset drift fails parity',
    cov.ok == 0 && cov.errors.some(e => /m5\.fast_stages/.test(e)),
    cov.errors.join('; '))
}

{
  const m = clone(manifest)
  delete m.orchestrator.full.replaces_m5_skips['logic-go-test']
  const cov = validateCoverage(m, live)
  check('synthetic unreplaced m5 full skip fails parity',
    cov.ok == 0 && cov.errors.some(e => /is not replaced by an orchestrator stage/.test(e)),
    cov.errors.join('; '))
}

{
  const covJson = Path.join(tempDir, 'coverage.json')
  const r = run(coverageScript, [ '--json', covJson ])
  const data = JSON.parse(Fs.readFileSync(covJson, 'utf8'))

  check('test-coverage CLI passes and writes JSON',
    r.status == 0 && /test-coverage: PASS full=192 fast=143/.test(r.stdout) &&
    data.ok == 1 && data.counts.full_total == 192,
    'status=' + r.status + ' out=' + r.stdout.slice(-200))
  const rm = run(coverageScript, [ '--matrix' ])
  check('test-coverage --matrix emits full matrix',
    rm.status == 0 && /# Test tier coverage matrix/.test(rm.stdout) &&
    /Coverage parity: PASS/.test(rm.stdout) &&
    (rm.stdout.match(/\| feature \|/g) || []).length == 115 &&
    (rm.stdout.match(/\| toplevel \|/g) || []).length == 5,
    'status=' + rm.status)
}

{
  const badManifest = clone(manifest)
  badManifest.host.fast_scripts = badManifest.host.fast_scripts.slice(0, -1)
  const mf = Path.join(tempDir, 'bad-tiers.json')
  Fs.writeFileSync(mf, JSON.stringify(badManifest, null, 2) + '\n')
  const r = run(coverageScript, [ '--manifest', mf ])
  check('test-coverage CLI fails synthetic drift',
    r.status == 1 && /test-coverage: FAIL/.test(r.stderr),
    'status=' + r.status)
}

{
  const rf = run(gateScript, [ '--fast', '--list' ])
  const jf = JSON.parse(rf.stdout)
  check('test-gate --fast --list plan',
    rf.status == 0 && jf.mode == 'fast' && jf.selected['host-wayland'].length == 112 &&
    jf.selected['logic-go'].length == 27 && jf.selected.m5.length == 4 &&
    jf.skipped_details.length == 8 + 34 + 7,
    'status=' + rf.status + ' out=' + rf.stdout.slice(0, 200))
  const rfull = run(gateScript, [ '--full', '--list' ])
  const jfull = JSON.parse(rfull.stdout)
  check('test-gate --full --list plan (no silent skips)',
    rfull.status == 0 && jfull.mode == 'full' &&
    jfull.selected['host-wayland'].length == 120 &&
    jfull.selected['logic-go'].length == 61 && jfull.selected.m5.length == 9 &&
    jfull.skipped['host-wayland'].length == 0 && jfull.skipped['logic-go'].length == 0 &&
    jfull.skipped.m5.length == 2 &&
    jfull.skipped_details.every(d => /replaced by orchestrator/.test(d.reason)),
    'status=' + rfull.status)
}

{
  const r = run(gateScript, [ '--fast', '--full', '--list' ])
  check('test-gate rejects --fast + --full', r.status == 2, 'status=' + r.status)
  const rh = run(gateScript, [ '--help' ])
  check('test-gate --help documents lock policy',
    rh.status == 0 && /fast-gate lock/.test(rh.stdout) && /shared with-heavy-lock/.test(rh.stdout),
    'status=' + rh.status)
}

console.log('test-gate-selftest: ' + (failures ? 'FAIL' : 'PASS') +
  ' checks=' + checks + ' failures=' + failures)
if (failures > 0)
  Process.exitCode = 1
