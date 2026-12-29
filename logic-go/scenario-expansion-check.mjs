#!/usr/bin/env node
// M6-T12 scenario expansion parity/contracts check.
// Compiles the C baseline into a temp dir, runs C and Go on existing + new
// scenarios, and requires byte-identical outputs, workspace, contract checks,
// and temp cleanup. Node stdlib only.

import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { spawnSync } from './test-spawn.mjs'

const scriptDir = path.dirname(fileURLToPath(import.meta.url))
const repoRoot = path.resolve(scriptDir, '..')
const contract = path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const sliceDir = path.join(repoRoot, 'slice')

function fail(message)
{
  throw new Error(message)
}

function preview(buf)
{
  const text = buf.toString('utf8').replace(/\n/g, '\\n').replace(/\r/g, '\\r')

  return text.length > 200 ? text.slice(0, 200) + '...' : text
}

function compareBytes(label, left, right)
{
  if (Buffer.compare(left, right) != 0)
    fail(label + ' differs (C ' + left.length + ' bytes vs Go ' + right.length +
      ' bytes): C="' + preview(left) + '" Go="' + preview(right) + '"')
}

function compareFile(label, leftPath, rightPath)
{
  let left
  let right

  try
  {
    left = fs.readFileSync(leftPath)
  }
  catch (e)
  {
    fail(label + ' missing C output ' + leftPath + ': ' + e.message)
  }

  try
  {
    right = fs.readFileSync(rightPath)
  }
  catch (e)
  {
    fail(label + ' missing Go output ' + rightPath + ': ' + e.message)
  }

  compareBytes(label, left, right)
}

function compareDirs(label, leftRoot, rightRoot, rel)
{
  const leftDir = rel ? path.join(leftRoot, rel) : leftRoot
  const rightDir = rel ? path.join(rightRoot, rel) : rightRoot
  let leftEntries
  let rightEntries

  try
  {
    leftEntries = fs.readdirSync(leftDir, { withFileTypes: true })
      .sort((a, b) => a.name.localeCompare(b.name))
  }
  catch (e)
  {
    fail(label + ' cannot read C workspace dir ' + leftDir + ': ' + e.message)
  }

  try
  {
    rightEntries = fs.readdirSync(rightDir, { withFileTypes: true })
      .sort((a, b) => a.name.localeCompare(b.name))
  }
  catch (e)
  {
    fail(label + ' cannot read Go workspace dir ' + rightDir + ': ' + e.message)
  }

  if (leftEntries.length != rightEntries.length)
    fail(label + ' workspace entry count differs at ' + (rel || '.') +
      ': C=' + leftEntries.length + ' Go=' + rightEntries.length)

  for (let i = 0; i < leftEntries.length; i++)
  {
    const le = leftEntries[i]
    const re = rightEntries[i]

    if (le.name != re.name)
      fail(label + ' workspace entries differ at ' + (rel || '.') +
        ': C="' + le.name + '" Go="' + re.name + '"')

    const childRel = rel ? path.join(rel, le.name) : le.name

    if (le.isDirectory() != re.isDirectory())
      fail(label + ' workspace entry kind differs at ' + childRel)

    if (le.isDirectory())
      compareDirs(label, leftRoot, rightRoot, childRel)
    else if (le.isFile())
    {
      const left = fs.readFileSync(path.join(leftRoot, childRel))
      const right = fs.readFileSync(path.join(rightRoot, childRel))

      compareBytes(label + ' workspace file ' + childRel, left, right)
    }
    else
      fail(label + ' unsupported workspace entry kind at ' + childRel)
  }
}

function runProcess(label, bin, args, opts)
{
  const res = spawnSync(bin, args, Object.assign({ cwd: repoRoot }, opts || { }))

  if (res.error)
    fail(label + ' could not run ' + bin + ': ' + res.error.message)
  if (res.signal)
    fail(label + ' killed by signal ' + res.signal)

  return res
}

function resolveServiceBinary(arg)
{
  const candidates = []

  if (path.isAbsolute(arg))
    candidates.push(arg)
  else
  {
    candidates.push(path.resolve(process.cwd(), arg))
    candidates.push(path.resolve(repoRoot, arg))
    candidates.push(path.resolve(scriptDir, arg))
  }

  for (const candidate of candidates)
  {
    try
    {
      fs.accessSync(candidate, fs.constants.X_OK)

      if (fs.statSync(candidate).isFile())
        return candidate
    }
    catch (e)
    {
      // try next candidate
    }
  }

  fail('service binary not found or not executable: ' + arg)
}

function compileBaseline(tmp)
{
  const provided = process.env.TRICH_C_BIN
  if (provided && fs.existsSync(provided))
    return provided
  const cc = process.env.CC || 'cc'
  const cbin = path.join(tmp, 'trich-slice-c')
  const sources = [
    'trich_slice.c',
    'sexpr.c',
    'scenario.c',
    'protocol.c',
    'cli.c',
  ].map(name => path.join(sliceDir, name))
  const args = [
    '-O0',
    '-std=c11',
    '-Wall',
    '-Wextra',
    '-D_POSIX_C_SOURCE=200809L',
    '-o',
    cbin,
    ...sources,
  ]
  const res = runProcess('compile C baseline', cc, args, { encoding: 'utf8' })

  if (res.status != 0)
    fail('compile C baseline failed exit=' + res.status + ': ' + (res.stderr || res.stdout))

  fs.accessSync(cbin, fs.constants.X_OK)

  return cbin
}

function contractCheck(label, files)
{
  const res = spawnSync(process.execPath, [ contract, 'check', ...files ], {
    cwd: repoRoot,
    encoding: 'utf8',
  })

  if (res.error)
    fail(label + ' contract check could not run: ' + res.error.message)
  if (res.status != 0)
    fail(label + ' contract check failed exit=' + res.status + ': ' +
      (res.stderr || res.stdout || '').trim())
}

function runScenarioCase(label, bin, scn, caseDir, tag)
{
  const work = path.join(caseDir, tag + 'work')
  const state = path.join(caseDir, tag + '.state')
  const frame = path.join(caseDir, tag + '.frame')
  const trace = path.join(caseDir, tag + '.trace')

  fs.mkdirSync(work, { recursive: true })

  const res = runProcess(label + ' ' + tag + ' run', bin, [
    'run',
    scn,
    '--work',
    work,
    '--state',
    state,
    '--frame',
    frame,
    '--trace',
    trace,
  ])

  return {
    status: res.status,
    stdout: res.stdout,
    stderr: res.stderr,
    work,
    state,
    frame,
    trace,
  }
}

function checkSuccessScenario(name, scn, cbin, gobin, tmp)
{
  const caseDir = path.join(tmp, 'scenario-' + name)

  fs.mkdirSync(caseDir, { recursive: true })

  const c = runScenarioCase(name, cbin, scn, caseDir, 'c')
  const g = runScenarioCase(name, gobin, scn, caseDir, 'g')

  if (c.status != 0)
    fail(name + ': C baseline exited ' + c.status + ': ' + preview(c.stderr))
  if (g.status != c.status)
    fail(name + ': exit code want ' + c.status + ', got ' + g.status)

  compareBytes(name + ' stdout', c.stdout, g.stdout)
  compareBytes(name + ' stderr', c.stderr, g.stderr)
  compareFile(name + ' .state', c.state, g.state)
  compareFile(name + ' .frame', c.frame, g.frame)
  compareFile(name + ' .trace', c.trace, g.trace)
  compareDirs(name, c.work, g.work, '')

  // Ensure both sides actually produced all three artifacts.
  for (const artifact of [ c.state, c.frame, c.trace, g.state, g.frame, g.trace ])
  {
    if (fs.existsSync(artifact) == false)
      fail(name + ': missing artifact ' + artifact)
  }

  contractCheck(name, [ g.state, g.frame, g.trace ])
  console.log('PASS ' + name + ': C/Go byte-parity, workspace, contracts (' +
    preview(g.stdout).trim() + ')')
}

function checkFailureParity(name, scn, cbin, gobin, tmp)
{
  const caseDir = path.join(tmp, 'fail-' + name)

  fs.mkdirSync(caseDir, { recursive: true })

  const c = runScenarioCase(name, cbin, scn, caseDir, 'c')
  const g = runScenarioCase(name, gobin, scn, caseDir, 'g')

  if (c.status == 0)
    fail(name + ': expected nonzero baseline exit')
  if (g.status != c.status)
    fail(name + ': failure exit code want ' + c.status + ', got ' + g.status)

  compareBytes(name + ' stdout', c.stdout, g.stdout)
  compareBytes(name + ' stderr', c.stderr, g.stderr)

  for (const [ label, left, right ] of [
    [ '.state', c.state, g.state ],
    [ '.frame', c.frame, g.frame ],
    [ '.trace', c.trace, g.trace ],
  ])
  {
    const leftExists = fs.existsSync(left)
    const rightExists = fs.existsSync(right)

    if (leftExists != rightExists)
      fail(name + ': ' + label + ' presence differs (C=' + leftExists +
        ' Go=' + rightExists + ')')
    if (leftExists)
      compareFile(name + ' ' + label, left, right)
  }

  compareDirs(name, c.work, g.work, '')
  console.log('PASS fail-' + name + ': exit=' + g.status + ' parity')
}

function listTempWorkspaces()
{
  const base = '/tmp/opencode'

  if (fs.existsSync(base) == false)
    return [ ]

  // Scenario runs without --work create random `trich-slice-XXXXXX` temp
  // workspaces; other concurrent checks own `trich-service-*` roots and clean
  // up their own paths, so exclude those from the scenario-leak snapshot.
  return fs.readdirSync(base, { withFileTypes: true })
    .filter(entry => entry.isDirectory() && entry.name.startsWith('trich-slice-') &&
      entry.name.startsWith('trich-service-') == false)
    .map(entry => entry.name)
    .sort()
}

function checkTempCleanup(gobin, tmp)
{
  const before = listTempWorkspaces()
  const state = path.join(tmp, 'tmpw.state')
  const frame = path.join(tmp, 'tmpw.frame')
  const trace = path.join(tmp, 'tmpw.trace')
  const scn = path.join(repoRoot, 'scenarios', 'open-edit-save.scn')
  const res = runProcess('temp cleanup run', gobin, [
    'run',
    scn,
    '--state',
    state,
    '--frame',
    frame,
    '--trace',
    trace,
  ], { encoding: 'utf8' })

  if (res.status != 0)
    fail('temp cleanup run: Go exited ' + res.status + ': ' + res.stderr)

  const after = listTempWorkspaces()

  if (before.join('\n') != after.join('\n'))
    fail('temporary workspace leaked: before=[' + before.join(',') +
      '] after=[' + after.join(',') + ']')

  console.log('PASS temp-workspace-cleanup: no trich-slice-* dirs left behind')
}

function usage()
{
  process.stderr.write('usage: scenario-expansion-check.mjs <service-binary>\n')
}

function main()
{
  const arg = process.argv[2]

  if (!arg || arg == '--help' || arg == '-h')
  {
    usage()
    process.exit(arg ? 0 : 2)
  }

  const gobin = resolveServiceBinary(arg)
  const tmpBase = process.env.TRICH_TEST_TMP || '/tmp/opencode'

  fs.mkdirSync(tmpBase, { recursive: true })

  const tmp = fs.mkdtempSync(path.join(tmpBase, 'trich-scenario-expansion-'))
  const scenarios = [
    { name: 'open-edit-save', path: path.join(repoRoot, 'scenarios', 'open-edit-save.scn') },
    { name: 'search-forward', path: path.join(repoRoot, 'host-wayland', 'search-forward.scn') },
    { name: 'events-all', path: path.join(repoRoot, 'scenarios', 'examples', 'events-all.scn') },
    { name: 'edit-undo-mark', path: path.join(repoRoot, 'scenarios', 'examples', 'edit-undo-mark.scn') },
    { name: 'multi-buffer', path: path.join(repoRoot, 'scenarios', 'examples', 'multi-buffer.scn') },
    { name: 'prompt-cancel', path: path.join(repoRoot, 'scenarios', 'examples', 'prompt-cancel.scn') },
    { name: 'newline-indent', path: path.join(repoRoot, 'scenarios', 'examples', 'newline-indent.scn') },
    { name: 'dabbrev-complete', path: path.join(repoRoot, 'scenarios', 'examples', 'dabbrev-complete.scn') },
    { name: 'set-selection', path: path.join(repoRoot, 'scenarios', 'examples', 'set-selection.scn') },
    { name: 'open-line', path: path.join(repoRoot, 'scenarios', 'examples', 'open-line.scn') },
    { name: 'sort-lines', path: path.join(repoRoot, 'scenarios', 'examples', 'sort-lines.scn') },
    { name: 'overwrite-mode', path: path.join(repoRoot, 'scenarios', 'examples', 'overwrite-mode.scn') },
  ]
  const failures = [
    { name: 'bad-scn', path: path.join(repoRoot, 'scenarios', 'malformed', 'bad.scn') },
    { name: 'bad-syntax', path: path.join(repoRoot, 'scenarios', 'malformed', 'bad-syntax.state') },
  ]
  let error = null

  try
  {
    for (const item of [ ...scenarios, ...failures ])
    {
      if (fs.existsSync(item.path) == false)
        fail('missing scenario file ' + item.path)
    }

    contractCheck('scenario fixtures', scenarios.map(item => item.path))

    const cbin = compileBaseline(tmp)

    for (const item of scenarios)
      checkSuccessScenario(item.name, item.path, cbin, gobin, tmp)

    for (const item of failures)
      checkFailureParity(item.name, item.path, cbin, gobin, tmp)

    checkTempCleanup(gobin, tmp)
  }
  catch (e)
  {
    error = e
  }
  finally
  {
    try
    {
      fs.rmSync(tmp, { recursive: true, force: true })
    }
    catch (e)
    {
      if (error == null)
        error = new Error('temp cleanup failed: ' + e.message)
    }
  }

  if (fs.existsSync(tmp))
  {
    if (error == null)
      error = new Error('temp directory leaked: ' + tmp)
  }

  if (error != null)
  {
    process.stderr.write('scenario-expansion-check: FAIL ' + error.message + '\n')
    process.exit(1)
  }

  process.stdout.write('PASS scenario-expansion-check: ' + scenarios.length +
    ' scenarios + ' + failures.length + ' failure-parity + contracts + temp cleanup\n')
  process.exit(0)
}

main()
