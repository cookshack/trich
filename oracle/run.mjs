#!/usr/bin/env node

// Oracle fixture driver.
//
//   node oracle/run.mjs [--only name] [--repeat N] [--list]
//   node oracle/run.mjs --legacy [--only name] [--repeat N]
//   node oracle/run.mjs --update [--only name] [--repeat N]
//
// Default mode validates the committed fixtures in
// oracle/fixtures/<name>.json against their scenarios without
// launching Electron. The legacy Electron Bred is frozen historical reference
// data: --legacy explicitly re-runs it to compare against the recorded
// fixtures, and --update re-records them from Electron. --repeat N is only
// meaningful with --legacy/--update (fresh profiles/workspaces per repeat).

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const oracleDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const root = Path.resolve(oracleDir, '..')
const electronRoot = Process.env.TRICH_ELECTRON_ROOT
                     ? Path.resolve(Process.env.TRICH_ELECTRON_ROOT)
                     : Path.join(Os.homedir(), 'src', 'bred')
const scenariosDir = Path.join(oracleDir, 'scenarios')
const fixturesDir = Path.join(oracleDir, 'fixtures')
const electronMain = Path.join(oracleDir, 'electron', 'main.mjs')
const electronBin = Path.join(electronRoot, 'node_modules', 'electron', 'dist', 'electron')

function parseArgs
(argv) {
  let opts

  opts = { update: 0, legacy: 0, only: [], repeat: 1, list: 0, timeout: 30000 }
  for (let i = 0; i < argv.length; i++) {
    let arg

    arg = argv[ i ]
    if (arg == '--legacy')
      opts.legacy = 1
    else if (arg == '--update') {
      opts.update = 1
      opts.legacy = 1
    }
    else if (arg == '--list')
      opts.list = 1
    else if (arg == '--only') {
      opts.only.push(...String(argv[ i + 1 ] || '').split(',').filter(s => s.length))
      i++
    }
    else if (arg == '--repeat') {
      opts.repeat = Math.max(1, Number(argv[ i + 1 ]) || 1)
      i++
    }
    else if (arg == '--timeout') {
      opts.timeout = Math.max(1000, Number(argv[ i + 1 ]) || opts.timeout)
      i++
    }
    else
      throw new Error('unknown argument: ' + arg)
  }
  return opts
}

function scenarioFiles
(opts) {
  let files

  files = Fs.readdirSync(scenariosDir)
    .filter(f => f.endsWith('.json'))
    .sort()
    .map(f => Path.join(scenariosDir, f))
  if (opts.only.length)
    files = files.filter(f => opts.only.includes(Path.basename(f, '.json')))
  return files
}

function headCommit
() {
  let res

  res = spawnSync('git', [ '-C', electronRoot, 'rev-parse', 'HEAD' ], { encoding: 'utf8' })
  if (res.status == 0)
    return res.stdout.trim()
  return ''
}

function mkdir
(dir, mode) {
  Fs.mkdirSync(dir, { recursive: true, mode })
}

function writeScenarioFiles
(workspace, scenario) {
  let dirs, files

  dirs = scenario.dirs || []
  files = scenario.files || {}
  dirs.forEach(rel => mkdir(Path.join(workspace, rel)))
  Object.keys(files).forEach(rel => {
                             let abs

                             abs = Path.join(workspace, rel)
                             mkdir(Path.dirname(abs))
                             Fs.writeFileSync(abs, String(files[ rel ]), 'utf8')
                           })
}

function copyWrapper
(appDir) {
  mkdir(appDir)
  Fs.copyFileSync(electronMain, Path.join(appDir, 'main.mjs'))
}

function rootVersion
() {
  try {
    return JSON.parse(Fs.readFileSync(Path.join(electronRoot, 'package.json'), 'utf8')).version || '0.0.0'
  }
  catch {
    return '0.0.0'
  }
}

function runOnce
(scenario, scenarioPath, opts) {
  let tempRoot, workspace, home, config, runDir, tmpDir, appDir, userData, resultFile, scenarioJson

  tempRoot = Fs.mkdtempSync(Path.join(Os.tmpdir(), 'trich-oracle-'))
  workspace = Path.join(tempRoot, 'work')
  home = Path.join(tempRoot, 'home')
  config = Path.join(tempRoot, 'config')
  runDir = Path.join(tempRoot, 'run')
  tmpDir = Path.join(tempRoot, 'tmp')
  appDir = Path.join(tempRoot, 'app')
  userData = Path.join(config, 'trich')
  resultFile = Path.join(tempRoot, 'result.json')
  scenarioJson = Path.join(tempRoot, 'scenario.json')

  try {
    [ workspace, home, config, runDir, tmpDir, appDir, userData ].forEach(d => mkdir(d))
    Fs.chmodSync(runDir, 0o700)
    writeScenarioFiles(workspace, scenario)
    copyWrapper(appDir)
    Fs.writeFileSync(Path.join(appDir, 'package.json'),
                     JSON.stringify({ name: 'trich',
                                      version: rootVersion(),
                                      main: 'main.mjs',
                                      type: 'module' }) + '\n')

    let head

    head = headCommit()
    if (head)
      Fs.writeFileSync(Path.join(userData, '.last-deps-check'), head)
    Fs.writeFileSync(scenarioJson, JSON.stringify(scenario))

    let env, args, res, rawResult

    env = { ...Process.env,
            HOME: home,
            XDG_CONFIG_HOME: config,
            XDG_RUNTIME_DIR: runDir,
            XDG_CACHE_HOME: Path.join(tempRoot, 'cache'),
            XDG_DATA_HOME: Path.join(tempRoot, 'data'),
            TZ: 'UTC',
            LANG: 'C.UTF-8',
            LC_ALL: 'C.UTF-8',
            TRICH_ORACLE_ROOT: electronRoot,
            TRICH_ORACLE_WORKSPACE: workspace,
            TRICH_ORACLE_HOME: home,
            TRICH_ORACLE_CONFIG: config,
            TRICH_ORACLE_RUN: runDir,
            TRICH_ORACLE_TEMP: tempRoot,
            TRICH_ORACLE_RESULT: resultFile,
            TRICH_ORACLE_SCENARIO_JSON: scenarioJson,
            TRICH_ORACLE_PROFILE: 'Oracle',
            TRICH_ORACLE_TIMEOUT_MS: String(opts.timeout),
            TRICH_ORACLE_HAVE_TAGS: Fs.existsSync(Path.join(electronRoot, 'TAGS.mjs')) ? '1' : '0' }
    delete env.TRICH_TRACE

    if (Fs.existsSync(electronBin) == 0)
      throw new Error('missing Electron binary: ' + electronBin)

    args = [ '--no-sandbox',
             '--disable-gpu',
             '--disable-dev-shm-usage',
             '--ozone-platform=headless',
             appDir ]
    res = spawnSync(electronBin, args,
                    { cwd: workspace,
                      env,
                      timeout: opts.timeout + 5000,
                      encoding: 'utf8',
                      maxBuffer: 32 * 1024 * 1024 })
    if (res.error)
      throw new Error('electron run failed: ' + res.error.message + tail(res))
    if (Fs.existsSync(resultFile) == 0)
      throw new Error('no result written (status=' + res.status + ' signal=' + res.signal + ')' + tail(res))
    rawResult = JSON.parse(Fs.readFileSync(resultFile, 'utf8'))
    if (rawResult.error)
      throw new Error('scenario error: ' + rawResult.error + tail(res))
    return rawResult
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

function tail
(res) {
  let stderr

  stderr = String(res.stderr || '')
    .split('\n')
    .filter(l => /dbus|object_proxy/.test(l) == 0)
    .join('\n')
    .trim()
    .split('\n')
    .slice(-40)
    .join('\n')
  return stderr.length ? '\n' + stderr : ''
}

function canonical
(obj) {
  return JSON.stringify(obj, null, 2) + '\n'
}

function verifyStaticFixture
(name, scenario) {
  let fixturePath, fixture

  fixturePath = Path.join(fixturesDir, name + '.json')
  if (!Fs.existsSync(fixturePath))
    throw new Error('missing fixture ' + Path.relative(root, fixturePath) + ' (legacy Electron --update records it)')
  fixture = JSON.parse(Fs.readFileSync(fixturePath, 'utf8'))
  if (fixture.scenario != name)
    throw new Error('fixture scenario ' + JSON.stringify(fixture.scenario) + ' != ' + JSON.stringify(name))
  if (!fixture.state || typeof fixture.state != 'object' || Array.isArray(fixture.state))
    throw new Error('fixture missing state object')
  if (typeof fixture.frameText != 'string' || fixture.frameText.length == 0)
    throw new Error('fixture missing frameText')
  if (!Array.isArray(fixture.state.buffers) || fixture.state.buffers.length == 0)
    throw new Error('fixture missing state.buffers')
  if (!fixture.state.current || typeof fixture.state.current != 'object')
    throw new Error('fixture missing state.current')
  if (!Array.isArray(scenario.steps) || scenario.steps.length == 0)
    throw new Error('scenario has no steps')
  if (!scenario.expect || typeof scenario.expect != 'object')
    throw new Error('scenario has no expect block')
  if (scenario.expect.current && scenario.expect.current.name &&
      fixture.state.current.buffer &&
      fixture.state.current.buffer.name != scenario.expect.current.name)
    throw new Error('fixture current buffer ' + JSON.stringify(fixture.state.current.buffer.name) +
      ' differs from scenario expect ' + JSON.stringify(scenario.expect.current.name))
  return fixture
}

function firstDiff
(want, got) {
  let a, b, i

  a = want.split('\n')
  b = got.split('\n')
  i = 0
  while ((i < a.length) && (i < b.length)) {
    if (a[ i ] != b[ i ])
      return 'line ' + (i + 1) + ':\n  want: ' + JSON.stringify(a[ i ]) + '\n  got:  ' + JSON.stringify(b[ i ])
    i++
  }
  if (a.length != b.length)
    return 'length differs: want ' + a.length + ' lines, got ' + b.length
  return ''
}

function main
() {
  let opts, files, failed, passed

  opts = parseArgs(Process.argv.slice(2))
  files = scenarioFiles(opts)
  if (opts.list) {
    files.forEach(f => console.log(Path.basename(f, '.json')))
    return
  }
  if (files.length == 0)
    throw new Error('no scenarios matched')

  failed = 0
  passed = 0
  files.forEach(file => {
                  let name

                  name = Path.basename(file, '.json')
                  try {
                    let scenario, outputs, text, fixture, want, diff

                    scenario = JSON.parse(Fs.readFileSync(file, 'utf8'))
                    if (scenario.name && (scenario.name != name))
                      throw new Error('scenario name ' + scenario.name + ' does not match file ' + name)
                    if (!opts.legacy) {
                      verifyStaticFixture(name, scenario)
                      console.log('PASS ' + name + ' (static fixture)')
                      passed++
                      return
                    }
                    outputs = []
                    for (let i = 0; i < opts.repeat; i++)
                      outputs.push(canonical(runOnce(scenario, file, opts)))
                    outputs.forEach((out, i) => {
                                     if ((out == outputs[ 0 ]) == 0)
                                       throw new Error('repeat ' + (i + 1) + ' differs from repeat 1\n' + firstDiff(outputs[ 0 ], out))
                                   })
                    text = outputs[ 0 ]
                    fixture = Path.join(fixturesDir, name + '.json')
                    if (opts.update) {
                      mkdir(fixturesDir)
                      Fs.writeFileSync(fixture, text)
                      console.log('UPDATE ' + name + ' (' + opts.repeat + ' run' + (opts.repeat == 1 ? '' : 's') + ')')
                    }
                    else {
                      if (Fs.existsSync(fixture) == 0)
                        throw new Error('missing fixture ' + Path.relative(root, fixture) + ' (run with --update)')
                      want = Fs.readFileSync(fixture, 'utf8')
                      diff = firstDiff(want, text)
                      if (diff.length)
                        throw new Error('fixture mismatch ' + Path.relative(root, fixture) + '\n' + diff)
                      console.log('PASS ' + name + ' (' + opts.repeat + ' run' + (opts.repeat == 1 ? '' : 's') + ')')
                    }
                    passed++
                  }
                  catch (err) {
                    failed++
                    console.error('FAIL ' + name)
                    console.error(String(err?.stack || err).split('\n').map(l => '  ' + l).join('\n'))
                  }
                })
  console.log('== ' + passed + ' passed, ' + failed + ' failed')
  if (failed)
    Process.exitCode = 1
}

try {
  main()
}
catch (err) {
  console.error('trich-oracle: ' + String(err?.stack || err))
  Process.exitCode = 2
}
