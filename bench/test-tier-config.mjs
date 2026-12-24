// Shared test-tier manifest loader, live discovery and coverage-parity
// validation for todo 091 (test-gate.mjs / test-coverage.mjs / selftests).
//
// The committed manifest `test-tiers.json` enumerates every host feature /
// top-level script, every logic-go stage, and every m5/check stage with its
// tier. Live discovery reads the runners/files themselves; validation fails
// loudly on any drift so a new/removed/renamed test can never be silently
// skipped by a stale tier list.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const here = Path.dirname(Url.fileURLToPath(import.meta.url))
export const repoRootDir = Path.resolve(here, '..')
export const manifestPath = Path.join(here, 'test-tiers.json')

export function readManifest(file = manifestPath) {
  return JSON.parse(Fs.readFileSync(file, 'utf8'))
}

function runHostList(repoRoot, args) {
  const runner = Path.join(repoRoot, 'host-wayland', 'tests', 'run.sh')
  const r = spawnSync('bash', [ runner, ...args, '--list' ], { encoding: 'utf8', timeout: 30000 })
  if (r.error || r.status != 0)
    throw new Error('host-wayland/tests/run.sh --list failed: ' +
      (r.error ? r.error.message : (r.stderr || '').trim()))
  return (r.stdout || '').split('\n').map(s => s.trim()).filter(Boolean)
}

export function discoverHost(repoRoot = repoRootDir) {
  const full = runHostList(repoRoot, [ '--with-toplevel' ])
  const features = full.filter(f => /^[0-9][0-9][0-9]-.*\.sh$/.test(f))
  const toplevel = full.filter(f => !/^[0-9][0-9][0-9]-.*\.sh$/.test(f))
  const fast = runHostList(repoRoot, [ '--fast' ])
  return { feature_scripts: features, toplevel_scripts: toplevel, fast_scripts: fast }
}

export function discoverLogic(repoRoot = repoRootDir) {
  const runner = Path.join(repoRoot, 'logic-go', 'test.sh')
  const r = spawnSync('bash', [ runner, '--list' ], { encoding: 'utf8', timeout: 30000 })
  if (r.error || r.status != 0)
    throw new Error('logic-go/test.sh --list failed: ' +
      (r.error ? r.error.message : (r.stderr || '').trim()))
  const stages = []
  for (const line of (r.stdout || '').split('\n')) {
    if (!line.trim())
      continue
    const [ seq, id, tier, name ] = line.split('\t')
    if (!seq || !id || !tier || !name)
      throw new Error('malformed logic-go --list row: ' + line)
    stages.push({ seq: Number(seq), id, tier, name })
  }
  return stages
}

export function discoverM5(repoRoot = repoRootDir) {
  const runner = Path.join(repoRoot, 'm5', 'check.mjs')
  const r = spawnSync(Process.execPath, [ runner, '--list' ], { encoding: 'utf8', timeout: 30000 })
  if (r.error || r.status != 0)
    throw new Error('m5/check.mjs --list failed: ' +
      (r.error ? r.error.message : (r.stderr || '').trim()))
  const stages = []
  for (const line of (r.stdout || '').split('\n')) {
    if (!line.trim())
      continue
    const [ name, tier, desc ] = line.split('\t')
    if (!name || !tier)
      throw new Error('malformed m5/check --list row: ' + line)
    stages.push({ name, tier, desc: desc || '' })
  }
  return stages
}

function sameArray(a, b) {
  return Array.isArray(a) && Array.isArray(b) && a.length == b.length &&
    a.every((v, i) => v === b[i])
}

function diffSets(expected, actual) {
  const e = new Set(expected)
  const a = new Set(actual)
  return {
    missing: expected.filter(x => !a.has(x)),
    extra: actual.filter(x => !e.has(x)),
  }
}

function checkList(errors, label, manifestList, liveList) {
  const d = diffSets(manifestList, liveList)
  if (d.missing.length)
    errors.push(label + ': live runner missing manifest entries: ' + d.missing.join(', '))
  if (d.extra.length)
    errors.push(label + ': live runner has unlisted entries (refresh test-tiers.json): ' + d.extra.join(', '))
  if (!sameArray(manifestList, liveList) && !d.missing.length && !d.extra.length)
    errors.push(label + ': order differs from manifest')
}

export function validateCoverage(manifest = readManifest(),
                                 live = {
                                   host: discoverHost(),
                                   logic: discoverLogic(),
                                   m5: discoverM5(),
                                 }) {
  const errors = []
  if (!manifest || manifest.schema != 'trich-test-tiers/v1')
    errors.push('manifest schema must be trich-test-tiers/v1')
  if (!manifest || !manifest.host || !manifest.logic_go || !manifest.m5 ||
      !manifest.orchestrator || !manifest.tiers)
    errors.push('manifest missing host/logic_go/m5/orchestrator/tiers sections')

  if (errors.length == 0) {
    // Host: full gate includes every feature + top-level script discovered.
    const mHost = manifest.host
    const liveFeatures = live.host.feature_scripts
    const liveToplevel = live.host.toplevel_scripts
    checkList(errors, 'host.feature_scripts', mHost.feature_scripts, liveFeatures)
    checkList(errors, 'host.toplevel_scripts', mHost.toplevel_scripts, liveToplevel)
    if (Array.isArray(live.host.fast_scripts))
      checkList(errors, 'host.fast_scripts', mHost.fast_scripts, live.host.fast_scripts)
    const fullHost = [ ...mHost.feature_scripts, ...mHost.toplevel_scripts ]
    const fastHost = mHost.fast_scripts
    if (!Array.isArray(fastHost) || fastHost.length == 0)
      errors.push('host.fast_scripts must be a non-empty documented subset')
    for (const name of fastHost) {
      if (!fullHost.includes(name))
        errors.push('host.fast_scripts entry not in full host set: ' + name)
    }
    if (new Set(fastHost).size != fastHost.length)
      errors.push('host.fast_scripts contains duplicates')
    if (mHost.fast_with_toplevel !== false &&
        fastHost.some(n => mHost.toplevel_scripts.includes(n)) &&
        mHost.fast_with_toplevel !== true)
      errors.push('host.fast_scripts includes top-level scripts but fast_with_toplevel is false')
    if (mHost.fast_with_toplevel === true && !fastHost.some(n => mHost.toplevel_scripts.includes(n)))
      errors.push('host.fast_with_toplevel is true but fast_scripts has no top-level scripts')
    const c = mHost.counts || {}
    if (c.feature != mHost.feature_scripts.length ||
        c.toplevel != mHost.toplevel_scripts.length ||
        c.full != fullHost.length ||
        c.fast != fastHost.length)
      errors.push('host.counts mismatch manifest lists')

    // Logic-go: full = all live stages; fast = manifest fast_stages subset.
    const mLogic = manifest.logic_go
    const liveSeq = live.logic.map(s => s.seq)
    if (!sameArray(liveSeq, Array.from({ length: live.logic.length }, (_, i) => i + 1)))
      errors.push('logic-go live stage sequence must be 1..' + live.logic.length)
    if (mLogic.stages.length != live.logic.length)
      errors.push('logic_go.stages count ' + mLogic.stages.length + ' != live ' + live.logic.length)
    for (let i = 0; i < Math.min(mLogic.stages.length, live.logic.length); i++) {
      const m = mLogic.stages[i]
      const l = live.logic[i]
      if (m.seq != l.seq || m.id != l.id || m.tier != l.tier || m.name != l.name)
        errors.push('logic_go stage ' + (i + 1) + ' differs from manifest (refresh test-tiers.json)')
    }
    const liveFast = live.logic.filter(s => s.tier == 'fast').map(s => s.seq)
    if (!sameArray(mLogic.fast_stages, liveFast))
      errors.push('logic_go.fast_stages differs from runner --list fast tier')
    if (live.logic.some(s => s.tier != 'fast' && s.tier != 'full'))
      errors.push('logic-go stage has unknown tier')
    for (const seq of mLogic.fast_stages) {
      if (!mLogic.stages.some(s => s.seq == seq && s.tier == 'fast'))
        errors.push('logic_go.fast_stages entry not a fast stage: ' + seq)
    }
    const lc = mLogic.counts || {}
    if (lc.total != live.logic.length || lc.full != live.logic.length ||
        lc.fast != liveFast.length)
      errors.push('logic_go.counts mismatch live stages')

    // m5/check stages: full = all stages; fast subset; full orchestrator
    // replaces explicit m5 skips with its own logic/host stages.
    const mM5 = manifest.m5
    const liveNames = live.m5.map(s => s.name)
    const mNames = mM5.stages.map(s => s.name)
    checkList(errors, 'm5.stages', mNames, liveNames)
    for (let i = 0; i < Math.min(mM5.stages.length, live.m5.length); i++) {
      const m = mM5.stages[i]
      const l = live.m5[i]
      if (m.name != l.name || m.tier != l.tier || m.desc != l.desc)
        errors.push('m5 stage ' + m.name + ' differs from manifest (refresh test-tiers.json)')
    }
    const liveM5Fast = live.m5.filter(s => s.tier == 'fast').map(s => s.name)
    if (!sameArray(mM5.fast_stages, liveM5Fast))
      errors.push('m5.fast_stages differs from runner --list fast tier')
    for (const name of mM5.fast_stages) {
      if (!mNames.includes(name))
        errors.push('m5.fast_stages entry not in full m5 stages: ' + name)
    }
    const mc = mM5.counts || {}
    if (mc.total != live.m5.length || mc.full != live.m5.length ||
        mc.fast != liveM5Fast.length)
      errors.push('m5.counts mismatch live stages')

    // Orchestrator selection/no-silent-skip parity.
    for (const tier of [ 'fast', 'full' ]) {
      const o = manifest.orchestrator[tier]
      if (!o || !sameArray(o.stages, [ 'build', 'logic-go', 'host-wayland', 'm5' ]))
        errors.push('orchestrator.' + tier + '.stages must be build,logic-go,host-wayland,m5')
    }
    const oFast = manifest.orchestrator.fast
    const oFull = manifest.orchestrator.full
    if (oFast.host_selection != 'manifest.host.fast_scripts')
      errors.push('orchestrator.fast host_selection mismatch')
    if (oFast.logic_mode != 'fast' || oFast.m5_tier != 'fast')
      errors.push('orchestrator.fast logic/m5 mode must be fast')
    const fastSkips = mM5.stages.filter(s => s.tier != 'fast').map(s => s.name)
    if (!sameArray(oFast.m5_skips, fastSkips))
      errors.push('orchestrator.fast.m5_skips must equal non-fast m5 stages')
    if (oFull.host_selection != 'all_with_toplevel' || oFull.logic_mode != 'full' ||
        oFull.m5_tier != 'full')
      errors.push('orchestrator.full must select all host/logic and full m5 tier')
    for (const name of oFull.m5_skips) {
      if (!mNames.includes(name))
        errors.push('orchestrator.full.m5_skips unknown stage: ' + name)
      const replaced = (oFull.replaces_m5_skips || {})[name]
      if (!replaced || !oFull.stages.includes(replaced))
        errors.push('orchestrator.full m5 skip ' + name + ' is not replaced by an orchestrator stage')
    }
    const fullExecuted = mM5.stages.filter(s => !oFull.m5_skips.includes(s.name)).map(s => s.name)
    for (const name of mNames) {
      if (!fullExecuted.includes(name) && !oFull.m5_skips.includes(name))
        errors.push('m5 stage unaccounted in full orchestration: ' + name)
    }
  }

  const host = manifest.host || {}
  const logic = manifest.logic_go || {}
  const m5 = manifest.m5 || {}
  const fullHostCount = (host.feature_scripts || []).length + (host.toplevel_scripts || []).length
  const counts = {
    host_full: fullHostCount,
    host_fast: (host.fast_scripts || []).length,
    logic_full: (logic.stages || []).length,
    logic_fast: (logic.fast_stages || []).length,
    m5_full: (m5.stages || []).length,
    m5_fast: (m5.fast_stages || []).length,
    full_total: fullHostCount + (logic.stages || []).length + (m5.stages || []).length,
    fast_total: (host.fast_scripts || []).length + (logic.fast_stages || []).length +
      (m5.fast_stages || []).length,
  }
  const fullSelections = {
    build: true,
    'logic-go': (logic.stages || []).map(s => s.seq),
    'host-wayland': [ ...(host.feature_scripts || []), ...(host.toplevel_scripts || []) ],
    m5: (m5.stages || []).filter(s => !((manifest.orchestrator || {}).full || { m5_skips: [] })
      .m5_skips.includes(s.name)).map(s => s.name),
  }
  const fastSelections = {
    build: true,
    'logic-go': logic.fast_stages || [],
    'host-wayland': host.fast_scripts || [],
    m5: m5.fast_stages || [],
  }
  return {
    schema: 'trich-test-coverage/v1',
    ok: errors.length == 0 ? 1 : 0,
    errors,
    counts,
    selections: { fast: fastSelections, full: fullSelections },
    skipped: {
      fast: {
        'host-wayland': [ ...(host.feature_scripts || []), ...(host.toplevel_scripts || []) ]
          .filter(n => !(host.fast_scripts || []).includes(n)),
        'logic-go': (logic.stages || []).filter(s => s.tier != 'fast').map(s => s.seq),
        m5: ((manifest.orchestrator || {}).fast || { m5_skips: [] }).m5_skips,
      },
      full: {
        'host-wayland': [],
        'logic-go': [],
        m5: ((manifest.orchestrator || {}).full || { m5_skips: [] }).m5_skips,
      },
    },
    full_replaced_m5_skips: ((manifest.orchestrator || {}).full || {}).replaces_m5_skips || {},
  }
}

export function markdownMatrix(manifest = readManifest(),
                               live = {
                                 host: discoverHost(),
                                 logic: discoverLogic(),
                                 m5: discoverM5(),
                               }) {
  const cov = validateCoverage(manifest, live)
  const lines = []
  lines.push('# Test tier coverage matrix (todo 091)')
  lines.push('')
  lines.push('Generated from `bench/test-tiers.json` + live runner discovery;')
  lines.push('regenerate with `node bench/test-coverage.mjs --matrix` and verify')
  lines.push('parity with `node bench/test-coverage.mjs` (CI/lead gate).')
  lines.push('')
  lines.push('## Counts')
  lines.push('')
  lines.push('| Component | Full | Fast worker subset |')
  lines.push('| --- | ---: | ---: |')
  lines.push('| host-wayland feature scripts | ' + manifest.host.feature_scripts.length + ' | ' +
    manifest.host.fast_scripts.filter(n => manifest.host.feature_scripts.includes(n)).length + ' |')
  lines.push('| host-wayland top-level scripts | ' + manifest.host.toplevel_scripts.length + ' | ' +
    manifest.host.fast_scripts.filter(n => manifest.host.toplevel_scripts.includes(n)).length + ' |')
  lines.push('| logic-go stages | ' + manifest.logic_go.stages.length + ' | ' +
    manifest.logic_go.fast_stages.length + ' |')
  lines.push('| m5/check stages | ' + manifest.m5.stages.length + ' | ' +
    manifest.m5.fast_stages.length + ' |')
  lines.push('| **total mapped entries** | **' + cov.counts.full_total + '** | **' +
    cov.counts.fast_total + '** |')
  lines.push('')
  lines.push('Coverage parity: ' + (cov.ok ? 'PASS' : 'FAIL: ' + cov.errors.join('; ')))
  lines.push('')
  lines.push('## Host-wayland scripts (`tests/NNN-*.sh` + top-level)')
  lines.push('')
  lines.push('| Kind | Script | Tier |')
  lines.push('| --- | --- | --- |')
  for (const name of [ ...manifest.host.feature_scripts, ...manifest.host.toplevel_scripts ]) {
    const kind = manifest.host.toplevel_scripts.includes(name) ? 'toplevel' : 'feature'
    const tier = manifest.host.fast_scripts.includes(name) ? 'fast+full' : 'full'
    lines.push('| ' + kind + ' | `' + name + '` | ' + tier + ' |')
  }
  lines.push('')
  lines.push('## Logic-go stages (`logic-go/test.sh --list`)')
  lines.push('')
  lines.push('| # | Stage id | Tier | Coverage |')
  lines.push('| ---: | --- | --- | --- |')
  for (const s of manifest.logic_go.stages)
    lines.push('| ' + s.seq + ' | `' + s.id + '` | ' + (s.tier == 'fast' ? 'fast+full' : 'full') +
      ' | ' + s.name + ' |')
  lines.push('')
  lines.push('## m5/check stages')
  lines.push('')
  lines.push('| Stage | Tier | Coverage |')
  lines.push('| --- | --- | --- |')
  for (const s of manifest.m5.stages)
    lines.push('| `' + s.name + '` | ' + (s.tier == 'fast' ? 'fast+full' : 'full') + ' | ' + s.desc + ' |')
  lines.push('')
  lines.push('Full orchestration runs host-wayland (all + top-level), logic-go (all ' +
    manifest.logic_go.stages.length + ') and')
  lines.push('m5/check `--skip-logic --skip-host`; the two skipped m5 stages are replaced by')
  lines.push('the orchestrator `logic-go` / `host-wayland` full stages (no silent skips).')
  lines.push('Fast orchestration overlaps manifest host fast scripts (' +
    manifest.host.fast_scripts.length + '/' + cov.counts.host_full + '), logic `--fast` (' +
    manifest.logic_go.fast_stages.length + '/' + manifest.logic_go.stages.length + '),')
  lines.push('and m5 `--tier fast` (' + manifest.m5.fast_stages.length + '/' +
    manifest.m5.stages.length + '); all other stages are listed under `skipped` in the')
  lines.push('gate JSON. Lock: full = exclusive outer heavy lock; fast = fast-gate lock +')
  lines.push('shared heavy lock (serialized fast, excludes/waits for full).')
  lines.push('')
  lines.push('## Commands, JSON and runbook (todo 091)')
  lines.push('')
  lines.push('```sh')
  lines.push('# Worker fast gate (documented subset; <=30s target, lock wait reported separately)')
  lines.push('node bench/test-gate.mjs --fast --json /tmp/opencode/test-gate-fast.json')
  lines.push('')
  lines.push('# Lead/round/landing full all-coverage gate (no silent skips; one outer heavy lock)')
  lines.push('node bench/test-gate.mjs --full --json /tmp/opencode/test-gate-full.json')
  lines.push('')
  lines.push('# Coverage parity (fails if any runner test/stage/tier drifts from manifest)')
  lines.push('node bench/test-coverage.mjs')
  lines.push('node bench/test-coverage.mjs --matrix')
  lines.push('node bench/test-gate-selftest.mjs')
  lines.push('')
  lines.push('# Opt-in timing/coverage regression comparison against committed baseline (not make check)')
  lines.push('node bench/perf-gate.mjs \\')
  lines.push('  --baseline bench/results/test-gate-fast-current.json \\')
  lines.push('  --current /tmp/opencode/test-gate-fast.json')
  lines.push('node bench/perf-gate.mjs \\')
  lines.push('  --baseline bench/results/test-gate-full-current.json \\')
  lines.push('  --current /tmp/opencode/test-gate-full.json')
  lines.push('```')
  lines.push('')
  lines.push('- Orchestrator stages: `build` prerequisite, then `logic-go` +')
  lines.push('  `host-wayland` concurrently within the CPU slot budget (`--jobs`, default 8;')
  lines.push('  `--host-jobs` fast 5 / full 4; `--logic-jobs` 3), then `m5`')
  lines.push('  (fast runs its lightweight stages concurrently; full overlaps non-timing')
  lines.push('  m5 stages after logic finishes, waits for host+logic to exit, then runs')
  lines.push('  oracle static validation, m5-perf and m4-check in the quiet tail).')
  lines.push('- JSON (`trich-test-gate/v1`) reports per-stage wall/cpu/peak RSS/status,')
  lines.push('  deterministic first failing stage + log excerpt, exact selected/skipped')
  lines.push('  lists, embedded path-free child timing summaries, coverage parity counts,')
  lines.push('  lock policy/wait and loadavg start/end/samples. Targets are informational')
  lines.push('  (no tight default wall-clock gate); `perf-gate.mjs` enforces opt-in')
  lines.push('  gross-regression and coverage-count invariants with env/flag overrides')
  lines.push('  (`TRICH_PERF_GATE_PCT`, `TRICH_PERF_GATE_FLOOR_MS`,')
  lines.push('  `TRICH_PERF_GATE_CPU_FLOOR_MS`, `TRICH_PERF_GATE_STAGE_PCT`,')
  lines.push('  `TRICH_PERF_GATE_STAGE_FLOOR_MS`).')
  lines.push('- Lock overrides: `TRICH_FAST_LOCK`, `TRICH_HEAVY_LOCK`,')
  lines.push('  `TRICH_TEST_GATE_NO_LOCK=1`/`--no-lock` (debug/isolated only). Nested host/')
  lines.push('  logic/m5 runners inherit `TRICH_HEAVY_LOCK_HELD=1`; full holds the single')
  lines.push('  exclusive outer lock; fast holds the exclusive fast-gate lock and a shared')
  lines.push('  lock on the common heavy lock (so fast+full never overlap or deadlock).')
  lines.push('- After adding/changing tests: refresh `test-tiers.json` + this matrix,')
  lines.push('  recapture clean baselines (`test-gate --fast`/`--full`, routine')
  lines.push('  `test-suite-capture.mjs` for host/logic/m5 artifacts) at a clean reachable')
  lines.push('  commit, then run `check-perf-provenance.mjs` and `perf-gate-selftest.mjs`.')
  lines.push('')
  lines.push('## Host 089 integration (applied on merged main)')
  lines.push('')
  lines.push('Host runner 089 `9c06aa535` is integrated: `discoverHost` now reads')
  lines.push('`run.sh --with-toplevel --list` / `--fast --list`; the current manifest has')
  lines.push(manifest.host.feature_scripts.length + ' feature + ' +
    manifest.host.toplevel_scripts.length + ' top-level full scripts and ' +
    manifest.host.fast_scripts.length + ' runner-native fast scripts')
  lines.push('(3 explicit `# fast: 0` skips: 077/078/101); `test-gate.mjs` invokes the')
  lines.push('runner-native `--fast` / `--with-toplevel` paths. Measured on merged main')
  lines.push('after 089 (8 vCPU, heavy lock, warm build): fast gate **23.08 s** wall')
  lines.push('(lock_wait 44 ms; host 22.14 s / logic 10.66 s / m5 1.98 s concurrently;')
  lines.push('loadavg 4.05/2.33/2.68 -> 4.64/2.60/2.77); full gate **103.24 s** wall')
  lines.push('(lock_wait 42 ms; logic 35.10 s + host 49.24 s concurrent, m5 52.98 s')
  lines.push('exclusive; loadavg 2.25/2.26/2.64 -> 2.36/2.55/2.72) — full <=120 s')
  lines.push('target met; <=90 s stretch still limited by host+m5 sequential cost.')
  lines.push('Cold-build fast gate was 32.99 s (build 11.39 s; target informational).')
  lines.push('The default m5 oracle stage now statically validates the committed')
  lines.push('fixtures without Electron; the frozen legacy Electron replay is opt-in')
  lines.push('via `--legacy-oracle` (requires prepared `node_modules`/`lib` assets).')
  lines.push('')
  lines.push('## m5/README integration (todo 091)')
  lines.push('')
  lines.push('`m5/README.md` now records: `check.mjs` supports `--list` (lock-free')
  lines.push('stage/tier listing), `--tier fast|full`/`--fast`, `--skip-logic`,')
  lines.push('`--skip-host`, and additive JSON fields `tier`/`selected_count`/')
  lines.push('`skipped_stages`; `test-gate.mjs` runs full host/logic itself and invokes')
  lines.push('`m5/check.mjs --skip-logic --skip-host` so those two stages are replaced,')
  lines.push('not silently skipped; existing `--skip-oracle`/`--skip-real`/')
  lines.push('`--with-workflow`/`--skip-workflow` semantics and stages are unchanged.')
  lines.push('')
  lines.push('## Direct runner concurrency defaults and timing-flake policy (todo 113)')
  lines.push('')
  lines.push('Direct runner defaults are conservative and have no hidden retry policy:')
  lines.push('')
  lines.push('- `host-wayland/tests/run.sh` / `make -C host-wayland check` auto jobs =')
  lines.push('  `min(nproc,4)` (was `min(nproc,8)`).')
  lines.push('- `logic-go/test.sh` / `make -C logic-go test` default `--jobs 3` (was 6).')
  lines.push('- Explicit `--jobs N`, `HOST_TEST_JOBS`, `TRICH_LOGIC_TEST_JOBS` (logic')
  lines.push('  1..8), `--fast`/`--only`/`--with-toplevel`/`--list`, timing JSON, stage/')
  lines.push('  script selections and counts are preserved. `bench/test-gate.mjs` explicit')
  lines.push('  jobs (host fast 5 / full 4, logic 3) and `m5/check.mjs` explicit host 3 /')
  lines.push('  logic 3 are unchanged, so coverage parity/tier membership is unchanged by')
  lines.push('  this card. No assertions or timing bounds were removed/relaxed; a failure is')
  lines.push('  reported on first run with its stage/script log (no silent retries).')
  lines.push('- Runbook under load: direct `make` runs are safe by default on a quiet host;')
  lines.push('  under sibling/heavy load set `HOST_TEST_JOBS=2`–`3` and/or')
  lines.push('  `TRICH_LOGIC_TEST_JOBS=2`, or run `node bench/test-gate.mjs --full` (one')
  lines.push('  outer heavy lock, explicit bounded jobs). Worker fast gate remains')
  lines.push('  `node bench/test-gate.mjs --fast`. Focused `--only` and `--list` host runs')
  lines.push('  remain lock-free; full direct runs still take the single outer heavy lock.')
  lines.push('- Reproducer evidence (2026-12-24, 8-vCPU container, `aa0620d` baseline vs')
  lines.push('  this change; logs kept under `/tmp/opencode/113-*`): quiet and 2-sibling')
  lines.push('  light focused test load direct `make check` runs were blocked before timing')
  lines.push('  measurement by deterministic `078` `last_pane` expectation (1/1 quiet, 1/1')
  lines.push('  load at both auto=8 and auto=4); direct `make test` was blocked by')
  lines.push('  deterministic stages 2 (symbol fixture candidates), 11 (socket-demo')
  lines.push('  expectation/seq) and 53 (`open-file large.txt` resolved as `big/large.txt`)')
  lines.push('  at both jobs=6 and jobs=3 (1/1 quiet, 1/1 load). Focused timing-sensitive')
  lines.push('  host `--only 088,118` passed 5/5 quiet and 5/5 under sibling load at')
  lines.push('  jobs=4; focused logic stage 54 passed 3/3 quiet and 3/3 load at jobs=3;')
  lines.push('  stages 17/25/60/53 and host 113 have pre-existing deterministic fixture/cwd')
  lines.push('  failures on `aa0620d`, so historical timing flake rates could not be')
  lines.push('  independently reproduced on this baseline.')
  lines.push('- Todo 112 phase-A coverage refresh note: current main now maps host')
  lines.push('  scripts 144–159 (no 154 on this base) and logic stage 55/120 prose in')
  lines.push('  `test-tiers.json`; coverage parity and `test-gate-selftest.mjs` expected')
  lines.push('  counts are refreshed to ' + cov.counts.full_total + '/' + cov.counts.fast_total +
    ' full/fast. Follow-up when they land:')
  lines.push('  154 `per-buffer-cwd` and 160 display-keys host tests are not present on')
  lines.push('  this base and must be added to the manifest/matrix with negative coverage')
  lines.push('  checks after the owning cards merge. Committed forward/latency/build/')
  lines.push('  launcher-level benchmark artifacts still predate the drained repo history')
  lines.push('  and stay stale/red until todo 112 phase-B recapture on a clean reachable')
  lines.push('  commit; provenance checks were not weakened or faked.')
  return lines.join('\n') + '\n'
}

export function formatList(manifest = readManifest()) {
  const lines = []
  for (const s of manifest.host.fast_scripts)
    lines.push('fast\thost-wayland\t' + s)
  for (const s of manifest.logic_go.stages.filter(x => x.tier == 'fast'))
    lines.push('fast\tlogic-go\tstage ' + s.seq)
  for (const s of manifest.logic_go.stages.filter(x => x.tier != 'fast'))
    lines.push('full\tlogic-go\tstage ' + s.seq)
  for (const s of manifest.m5.stages)
    lines.push((s.tier == 'fast' ? 'fast' : 'full') + '\tm5\t' + s.name)
  return lines.join('\n') + '\n'
}
