#!/usr/bin/env node

// M2-T2 protocol check: drive scenarios through `--protocol stdio`, compare
// canonical .state/.frame and workspace bytes with direct scenario mode, check
// point/file values, verify structured error probes keep the session alive, and
// run the contract checker on the emitted state/frame text.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { parseSexpr } from '../contracts/sexpr.mjs'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

function fail(message) {
  throw new Error(message)
}

function headOf(node) {
  if (node && node.kind == 'list' && node.items.length > 0 && node.items[0].kind == 'atom')
    return node.items[0].value
  return null
}

function fieldValue(record, fieldHead) {
  for (const item of record.items) {
    if (item.kind == 'list' && headOf(item) == fieldHead)
      return item.items[1]
  }
  return null
}

function scalar(node) {
  if (node == null)
    return null
  if (node.kind == 'string')
    return node.value
  if (node.kind == 'atom') {
    if (node.value == 'nil' || node.value == 'none')
      return null
    if (/^(0|-?[1-9][0-9]*)$/.test(node.value))
      return Number(node.value)
    return node.value
  }
  return null
}

function statePoint(stateText) {
  const root = parseSexpr(stateText)[0]

  if (headOf(root) != 'state')
    fail('state text is not a (state ...) root')
  const pane = root.items.find(item => item.kind == 'list' && headOf(item) == 'pane')

  if (!pane)
    fail('state text has no pane record')
  return scalar(fieldValue(pane, 'point'))
}

function runProtocol(bin, work, requests) {
  const input = requests.map(r => JSON.stringify(r)).join('\n') + '\n'
  const res = spawnSync(bin, [ '--protocol', 'stdio', '--work', work ], {
    input,
    encoding: 'utf8',
  })

  if (res.error)
    fail('protocol failed to start: ' + res.error.message)
  if (res.status != 0)
    fail('protocol exited ' + res.status + (res.stderr ? ': ' + res.stderr.trim() : ''))
  const lines = res.stdout.split('\n')

  if (lines.length == 0 || lines[lines.length - 1] != '')
    fail('protocol output missing final newline')
  lines.pop()
  if (lines.length != requests.length)
    fail('protocol response count want ' + requests.length + ', got ' + lines.length +
         (res.stderr ? ': ' + res.stderr.trim() : ''))
  return lines.map((line, i) => {
    let value

    try {
      value = JSON.parse(line)
    }
    catch (err) {
      fail('response ' + i + ' is not valid JSON: ' + String(err.message || err))
    }
    if (!value || typeof value != 'object' || Array.isArray(value))
      fail('response ' + i + ' is not a JSON object')
    return value
  })
}

const cases = [
  {
    name: 'open-edit-save',
    scenario: Path.join(repoRoot, 'scenarios', 'open-edit-save.scn'),
    fixture: { path: 'a.txt', text: 'alpha\n' },
    requests: [
      { op: 'open', path: 'a.txt' },
      { op: 'apply', event: [ 'key', 'A->' ] },
      { op: 'apply', event: [ 'type', 'beta\n' ] },
      { op: 'apply', event: [ 'key', 'C-x C-s' ] },
      { op: 'save' },
      { op: 'state' },
      { op: 'invalid-op' },
      { op: 'apply', event: [ 'bogus', 'x' ] },
      { op: 'state' },
    ],
    errorProbes: [ 6, 7 ],
    expectedFile: 'alpha\nbeta\n',
    expectedPoint: 11,
  },
  {
    name: 'search-forward',
    scenario: Path.join(repoRoot, 'host-wayland', 'search-forward.scn'),
    fixture: { path: 'search.txt', text: 'one\ntwo\nthree\nfour\n' },
    requests: [
      { op: 'open', path: 'search.txt' },
      { op: 'apply', event: [ 'key', 'C-s' ] },
      { op: 'apply', event: [ 'type', 'three' ] },
      { op: 'state' },
      { op: 'apply', event: [ 'command', 'no-such-command' ] },
      { op: 'state' },
    ],
    errorProbes: [ 4 ],
    expectedFile: 'one\ntwo\nthree\nfour\n',
    expectedPoint: 13,
  },
]

function runCase(bin, tempRoot, c) {
  const directWork = Path.join(tempRoot, c.name + '-direct-work')
  const protocolWork = Path.join(tempRoot, c.name + '-protocol-work')
  const directState = Path.join(tempRoot, c.name + '-direct.state')
  const directFrame = Path.join(tempRoot, c.name + '-direct.frame')
  const directTrace = Path.join(tempRoot, c.name + '-direct.trace')
  const protoState = Path.join(tempRoot, c.name + '-protocol.state')
  const protoFrame = Path.join(tempRoot, c.name + '-protocol.frame')

  Fs.mkdirSync(directWork, { recursive: true })
  Fs.mkdirSync(protocolWork, { recursive: true })
  Fs.writeFileSync(Path.join(directWork, c.fixture.path), c.fixture.text, 'utf8')
  Fs.writeFileSync(Path.join(protocolWork, c.fixture.path), c.fixture.text, 'utf8')

  const direct = spawnSync(bin, [
    'run', c.scenario,
    '--work', directWork,
    '--state', directState,
    '--frame', directFrame,
    '--trace', directTrace,
  ], { encoding: 'utf8' })

  if (direct.error)
    fail(c.name + ': direct scenario failed to start: ' + direct.error.message)
  if (direct.status != 0)
    fail(c.name + ': direct scenario exited ' + direct.status + ': ' + direct.stderr.trim())

  const responses = runProtocol(bin, protocolWork, c.requests)
  const probeSet = new Set(c.errorProbes)

  for (let i = 0; i < responses.length; i++) {
    const res = responses[i]

    if (probeSet.has(i)) {
      if (res.ok !== false || typeof res.error != 'string' || res.error.length == 0)
        fail(c.name + ': error probe ' + i + ' did not report structured error')
    }
    else if (res.ok !== true)
      fail(c.name + ': request ' + i + ' (' + c.requests[i].op + ') failed: ' + JSON.stringify(res.error))
  }

  const stateIndices = []
  for (let i = 0; i < c.requests.length; i++)
    if (c.requests[i].op == 'state')
      stateIndices.push(i)
  if (stateIndices.length < 2)
    fail(c.name + ': needs at least two state requests')
  const firstState = responses[stateIndices[0]]
  const lastState = responses[stateIndices[stateIndices.length - 1]]

  if (typeof firstState.state != 'string' || typeof firstState.frame != 'string')
    fail(c.name + ': state response lacks string state/frame text')
  if (lastState.state !== firstState.state || lastState.frame !== firstState.frame)
    fail(c.name + ': state after error probe differs from first state response')

  Fs.writeFileSync(protoState, firstState.state, 'utf8')
  Fs.writeFileSync(protoFrame, firstState.frame, 'utf8')

  const directStateText = Fs.readFileSync(directState, 'utf8')
  const directFrameText = Fs.readFileSync(directFrame, 'utf8')

  if (firstState.state !== directStateText)
    fail(c.name + ': protocol .state differs from direct scenario .state')
  if (firstState.frame !== directFrameText)
    fail(c.name + ': protocol .frame differs from direct scenario .frame')

  const expectedBytes = Buffer.from(c.expectedFile, 'utf8')
  const directBytes = Fs.readFileSync(Path.join(directWork, c.fixture.path))
  const protoBytes = Fs.readFileSync(Path.join(protocolWork, c.fixture.path))

  if (!directBytes.equals(expectedBytes))
    fail(c.name + ': direct workspace file differs from expected')
  if (!protoBytes.equals(expectedBytes))
    fail(c.name + ': protocol workspace file differs from expected')
  if (!protoBytes.equals(directBytes))
    fail(c.name + ': protocol workspace file differs from direct')

  const directPoint = statePoint(directStateText)
  const protoPoint = statePoint(firstState.state)

  if (directPoint != c.expectedPoint)
    fail(c.name + ': direct point want ' + c.expectedPoint + ', got ' + directPoint)
  if (protoPoint != directPoint)
    fail(c.name + ': protocol point want ' + directPoint + ', got ' + protoPoint)

  const check = spawnSync(Process.execPath, [
    contractScript, 'check', protoState, protoFrame,
  ], { encoding: 'utf8' })

  if (check.error)
    fail(c.name + ': contract check failed to start: ' + check.error.message)
  if (check.status != 0)
    fail(c.name + ': contract check exited ' + check.status + ': ' + check.stderr.trim())

  console.log('PASS protocol-check ' + c.name)
  console.log('  protocol .state/.frame byte-identical to direct scenario')
  console.log('  workspace ' + c.fixture.path + ' bytes match expected and direct')
  console.log('  point == ' + protoPoint + ' (direct == ' + directPoint + ')')
  console.log('  error probes returned ok=false; process stayed alive through EOF')
  console.log('  trich-contract.mjs check protocol .state/.frame: PASS')
}

function main() {
  if (!Fs.existsSync(binary))
    fail('missing binary ' + binary + '; run make in trich first')
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-service-protocol-'))

  try {
    for (const c of cases)
      runCase(binary, tempRoot, c)
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  main()
}
catch (err) {
  console.error('protocol-check: FAIL ' + String(err?.message || err))
  Process.exit(1)
}
