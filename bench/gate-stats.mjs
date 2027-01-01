#!/usr/bin/env node

// Aggregate repeated trich-test-gate/v1 result JSONs into gate latency and
// failure statistics (bench/GATE.md). Usage:
//   node bench/gate-stats.mjs [--json PATH] FILE...
// Exit 0 = parsed and every mode has zero failed runs and one consistent git
// head; 1 = parsed but failures/head mismatch; 2 = usage/schema error.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'

function usage() {
  return 'usage: node bench/gate-stats.mjs [--json PATH] FILE...\n'
}

function parseArgs(argv) {
  const opts = { json: null, files: [] }
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i]
    if (a == '--help' || a == '-h') {
      Process.stdout.write(usage())
      Process.exit(0)
    }
    if (a == '--json') {
      if (i + 1 >= argv.length)
        throw new Error('--json requires a path')
      opts.json = Path.resolve(argv[++i])
      continue
    }
    if (a.startsWith('--json=')) {
      opts.json = Path.resolve(a.slice('--json='.length))
      continue
    }
    if (a.startsWith('-'))
      throw new Error('unknown option ' + a)
    opts.files.push(Path.resolve(a))
  }
  if (opts.files.length == 0)
    throw new Error('at least one result JSON is required')
  return opts
}

function round(v) {
  return Math.round(v * 1000) / 1000
}

export function percentile(sorted, p) {
  if (!sorted.length)
    return null
  if (sorted.length == 1)
    return sorted[0]
  const idx = (sorted.length - 1) * p
  const lo = Math.floor(idx)
  const hi = Math.ceil(idx)
  if (lo == hi)
    return sorted[lo]
  return round(sorted[lo] + (sorted[hi] - sorted[lo]) * (idx - lo))
}

function summary(values) {
  const sorted = values.slice().sort((a, b) => a - b)
  return {
    min: sorted[0],
    p50: percentile(sorted, 0.5),
    p95: percentile(sorted, 0.95),
    max: sorted[sorted.length - 1],
  }
}

function validateResult(data, file) {
  if (!data || typeof data != 'object')
    throw new Error(file + ': not a JSON object')
  if (data.schema != 'trich-test-gate/v1')
    throw new Error(file + ': schema is not trich-test-gate/v1')
  if (!['fast', 'full'].includes(data.mode))
    throw new Error(file + ': missing/invalid mode')
  if (!data.meta || typeof data.meta.elapsed_ms != 'number')
    throw new Error(file + ': missing meta.elapsed_ms')
  if (!Array.isArray(data.stages))
    throw new Error(file + ': missing stages array')
  if (![0, 1].includes(data.ok))
    throw new Error(file + ': missing/invalid ok')
}

function resultSummary(data) {
  let cpuMs = 0
  for (const s of data.stages)
    cpuMs += typeof s.cpu_ms == 'number' ? s.cpu_ms : 0
  return {
    mode: data.mode,
    ok: data.ok == 1,
    failedStage: data.failed_stage || null,
    gitHead: data.meta.gitHead || '',
    wallMs: data.meta.elapsed_ms,
    cpuMs: round(cpuMs),
    lockWaitMs: typeof data.meta.lock_wait_ms == 'number' ? data.meta.lock_wait_ms : 0,
    budgetMet: data.meta.budget_met === true,
    budgetMs: data.mode == 'fast'
      ? data.meta.budgets?.fast_target_wall_ms ?? null
      : data.meta.budgets?.full_target_wall_ms ?? null,
  }
}

function buildStats(rows) {
  const byMode = {}
  for (const r of rows) {
    const mode = byMode[r.mode] || (byMode[r.mode] = [])
    mode.push(r)
  }
  const out = {}
  for (const mode of Object.keys(byMode).sort()) {
    const rs = byMode[mode]
    const failed = rs.filter(r => !r.ok)
    const failureStages = {}
    for (const r of failed) {
      const name = r.failedStage || 'unknown'
      failureStages[name] = (failureStages[name] || 0) + 1
    }
    const heads = [ ...new Set(rs.map(r => r.gitHead)) ]
    const budgetKnown = rs.some(r => r.budgetMs != null)
    out[mode] = {
      runs: rs.length,
      ok_runs: rs.length - failed.length,
      failed_runs: failed.length,
      failure_stages: failureStages,
      failed_stage_names: Object.keys(failureStages).sort(),
      git_heads: heads,
      heads_consistent: heads.length <= 1,
      wall_ms: summary(rs.map(r => r.wallMs)),
      cpu_ms: summary(rs.map(r => r.cpuMs)),
      lock_wait_ms: summary(rs.map(r => r.lockWaitMs)),
      budget_ms: budgetKnown ? rs.map(r => r.budgetMs).find(v => v != null) : null,
      budget_met_runs: budgetKnown
        ? rs.filter(r => r.budgetMet).length
        : null,
    }
  }
  return out
}

function renderHuman(stats) {
  const lines = []
  for (const mode of Object.keys(stats)) {
    const s = stats[mode]
    lines.push('gate-stats: ' + (s.failed_runs == 0 && s.heads_consistent ? 'PASS' : 'FAIL') +
      ' mode=' + mode + ' runs=' + s.runs + ' ok=' + s.ok_runs +
      ' failed=' + s.failed_runs + ' heads_consistent=' + s.heads_consistent)
    lines.push('  wall_ms min=' + s.wall_ms.min + ' p50=' + s.wall_ms.p50 +
      ' p95=' + s.wall_ms.p95 + ' max=' + s.wall_ms.max)
    lines.push('  cpu_ms min=' + s.cpu_ms.min + ' p50=' + s.cpu_ms.p50 +
      ' p95=' + s.cpu_ms.p95 + ' max=' + s.cpu_ms.max)
    lines.push('  lock_wait_ms p50=' + s.lock_wait_ms.p50 +
      ' max=' + s.lock_wait_ms.max)
    if (s.budget_ms != null)
      lines.push('  budget target_ms=' + s.budget_ms + ' met=' +
        s.budget_met_runs + '/' + s.runs)
    if (s.failed_runs > 0)
      lines.push('  failed_stages=' + s.failed_stage_names.join(','))
    if (s.git_heads.length > 1)
      lines.push('  git_heads=' + s.git_heads.join(','))
  }
  return lines.join('\n') + '\n'
}

function main() {
  let opts
  try {
    opts = parseArgs(Process.argv.slice(2))
  }
  catch (err) {
    Process.stderr.write('gate-stats: ' + err.message + '\n' + usage())
    Process.exit(2)
  }
  const rows = []
  try {
    for (const file of opts.files) {
      const data = JSON.parse(Fs.readFileSync(file, 'utf8'))
      validateResult(data, Path.basename(file))
      rows.push(resultSummary(data))
    }
  }
  catch (err) {
    Process.stderr.write('gate-stats: ' + err.message + '\n')
    Process.exit(2)
  }
  const stats = buildStats(rows)
  for (const s of Object.values(stats)) {
    s.ok = s.failed_runs == 0 && s.heads_consistent ? 1 : 0
  }
  const allOk = Object.values(stats).every(s => s.ok == 1)
  const doc = {
    schema: 'trich-gate-stats/v1',
    timestamp: new Date().toISOString(),
    ok: allOk ? 1 : 0,
    modes: stats,
  }
  if (opts.json)
    Fs.writeFileSync(opts.json, JSON.stringify(doc, null, 2) + '\n')
  Process.stdout.write(renderHuman(stats))
  Process.exit(allOk ? 0 : 1)
}

if (Process.argv[1] && Path.resolve(Process.argv[1]) == Path.resolve(
  new URL(import.meta.url).pathname))
  main()
