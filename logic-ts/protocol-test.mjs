#!/usr/bin/env node

// M2-T3 protocol acceptance test (Node stdlib only; test harness only).
// Drives trich-service-ts --protocol stdio across the baseline scenarios and
// checks: workspace bytes, canonical .state/.frame byte-identical to direct
// scenario mode (and to the C baseline when available), point offsets,
// structured error probes, continued session liveness, contract check.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { parseSexpr } from '../contracts/sexpr.mjs'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')
const wrapper = Path.join(logicDir, 'trich-service-ts')
const tsBin = Process.argv[2] ? Path.resolve(Process.argv[2]) : wrapper
const cBin = Process.argv[3] ? Path.resolve(Process.argv[3]) : null

function fail(message) {
  throw new Error(message)
}

function headOf(node) {
  if (node && node.kind == 'list' && node.items.length > 0 &&
      node.items[0].kind == 'atom')
    return node.items[0].value
  return null
}

function fieldValue(record, fieldHead) {
  for (const item of record.items)
    if (item.kind == 'list' && headOf(item) == fieldHead)
      return item.items[1]
  return null
}

function scalar(node) {
  if (!node)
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

function runDirect(binary, scenarioPath, work, prefix) {
  const statePath = prefix + '.state'
  const framePath = prefix + '.frame'
  const tracePath = prefix + '.trace'
  const res = spawnSync(binary, [
    'run', scenarioPath,
    '--work', work,
    '--state', statePath,
    '--frame', framePath,
    '--trace', tracePath,
  ], { encoding: 'utf8' })

  if (res.error)
    fail('direct scenario failed to start (' + binary + '): ' + res.error.message)
  if (res.status != 0)
    fail('direct scenario exited ' + res.status +
         (res.stderr ? ': ' + res.stderr.trim() : ''))
  return {
    state: Fs.readFileSync(statePath, 'utf8'),
    frame: Fs.readFileSync(framePath, 'utf8'),
    trace: Fs.readFileSync(tracePath, 'utf8'),
  }
}

function runProtocol(binary, work, lines) {
  const input = lines.map(l => typeof l == 'string' ? l : JSON.stringify(l)).join('\n') + '\n'
  const res = spawnSync(binary, [ '--protocol', 'stdio', '--work', work ], {
    input,
    encoding: 'utf8',
  })

  if (res.error)
    fail('protocol failed to start (' + binary + '): ' + res.error.message)
  if (res.status != 0)
    fail('protocol exited ' + res.status + (res.stderr ? ': ' + res.stderr.trim() : ''))
  if (res.stderr && res.stderr.length > 0)
    fail('protocol wrote unexpected stderr: ' + res.stderr.trim())
  if (res.stdout.length > 0 && res.stdout[res.stdout.length - 1] != '\n')
    fail('protocol output missing final newline')
  const outLines = res.stdout.split('\n')

  if (outLines[outLines.length - 1] == '')
    outLines.pop()
  if (outLines.length != lines.length)
    fail('protocol response count want ' + lines.length + ', got ' + outLines.length)
  return outLines.map((line, i) => {
    try {
      const v = JSON.parse(line)

      if (!v || typeof v != 'object' || Array.isArray(v))
        fail('response ' + i + ' is not a JSON object')
      return v
    }
    catch (e) {
      fail('response ' + i + ' is not valid JSON: ' + String(e.message || e))
    }
  })
}

function contractCheck(statePath, framePath) {
  const check = spawnSync(Process.execPath, [ contractScript, 'check', statePath, framePath ], {
    encoding: 'utf8',
  })

  if (check.error)
    fail('contract check failed to start: ' + check.error.message)
  if (check.status != 0)
    fail('trich-contract.mjs check exited ' + check.status +
         (check.stderr ? ': ' + check.stderr.trim() : ''))
  return check.stdout.trim()
}

function main() {
  if (Fs.existsSync(tsBin) == 0)
    fail('missing TS backend wrapper: ' + tsBin)
  if (cBin != null && Fs.existsSync(cBin) == 0)
    fail('missing C baseline binary: ' + cBin)

  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m2-t3-protocol-'))
  let failures = 0

  const sessions = [
    {
      name: 'open-edit-save',
      scenario: Path.join(repoRoot, 'scenarios', 'open-edit-save.scn'),
      fixtures: { 'a.txt': 'alpha\n' },
      requests: [
        { op: 'open', path: 'a.txt' },
        { op: 'apply', event: [ 'key', 'A->' ] },
        { op: 'apply', event: [ 'type', 'beta\n' ] },
        { op: 'apply', event: [ 'key', 'C-x C-s' ] },
        { op: 'save' },
        { op: 'state' },
        { op: 'invalid-op' },
        'not json',
        { op: 'apply', event: [ 'bogus-event' ] },
        { op: 'save', path: 5 },
        { op: 'state' },
      ],
      okIdx: [ 0, 1, 2, 3, 4 ],
      stateIdx: [ 5, 10 ],
      errorIdx: [ 6, 7, 8, 9 ],
      files: { 'a.txt': 'alpha\nbeta\n' },
      point: 11,
    },
    {
      name: 'search-forward',
      scenario: Path.join(repoRoot, 'host-wayland', 'search-forward.scn'),
      fixtures: { 'search.txt': 'one\ntwo\nthree\nfour\n' },
      requests: [
        { op: 'open', path: 'search.txt' },
        { op: 'apply', event: [ 'key', 'C-s' ] },
        { op: 'apply', event: [ 'type', 'three' ] },
        { op: 'apply', event: [ 'resize', 0, 2 ] },
        { op: 'state' },
      ],
      okIdx: [ 0, 1, 2 ],
      stateIdx: [ 4 ],
      errorIdx: [ 3 ],
      files: { 'search.txt': 'one\ntwo\nthree\nfour\n' },
      point: 13,
    },
    {
      name: 'events-all',
      scenario: Path.join(repoRoot, 'scenarios', 'examples', 'events-all.scn'),
      fixtures: { 'note.txt': 'one\n' },
      requests: [
        { op: 'open', path: 'note.txt' },
        { op: 'apply', event: [ 'key', 'A->' ] },
        { op: 'apply', event: [ 'type', 'two\n' ] },
        { op: 'apply', event: [ 'command', 'buffer start' ] },
        { op: 'apply', event: [ 'type', '> ' ] },
        { op: 'apply', event: [ 'resize', 60, 20 ] },
        { op: 'apply', event: [ 'inject', 'shell', 'sh-1', 'build ok\n' ] },
        { op: 'apply', event: [ 'inject', 'lsp', 'lsp-1', 'textDocument/publishDiagnostics', '{"uri":"file://note.txt","diagnostics":[]}' ] },
        { op: 'apply', event: [ 'save', 'note.txt' ] },
        { op: 'state' },
      ],
      okIdx: [ 0, 1, 2, 3, 4, 5, 6, 7, 8 ],
      stateIdx: [ 9 ],
      errorIdx: [],
      files: { 'note.txt': '> one\ntwo\n' },
      point: 2,
    },
  ]

  try {
    for (const s of sessions) {
      const base = Path.join(tempRoot, s.name)

      Fs.mkdirSync(base, { recursive: true })
      const protoWork = Path.join(base, 'proto-work')
      const directTsWork = Path.join(base, 'direct-ts-work')
      const directCWork = Path.join(base, 'direct-c-work')

      for (const w of [ protoWork, directTsWork, directCWork ])
        Fs.mkdirSync(w, { recursive: true })
      for (const rel of Object.keys(s.fixtures)) {
        Fs.writeFileSync(Path.join(protoWork, rel), s.fixtures[rel], 'utf8')
      }
      const directTs = runDirect(tsBin, s.scenario, directTsWork, Path.join(base, 'direct-ts'))
      const directC = cBin != null ? runDirect(cBin, s.scenario, directCWork, Path.join(base, 'direct-c')) : null

      if (directC != null && directTs.state != directC.state)
        fail(s.name + ': direct TS .state differs from C baseline .state')
      if (directC != null && directTs.frame != directC.frame)
        fail(s.name + ': direct TS .frame differs from C baseline .frame')
      if (directC != null && directTs.trace != directC.trace)
        fail(s.name + ': direct TS .trace differs from C baseline .trace')

      const responses = runProtocol(tsBin, protoWork, s.requests)

      for (const idx of s.okIdx)
        if (responses[idx].ok !== true)
          fail(s.name + ': request ' + idx + ' expected ok=true, got ' + JSON.stringify(responses[idx]))
      for (const idx of s.errorIdx) {
        const r = responses[idx]

        if (r.ok !== false || typeof r.error != 'string' || r.error.length == 0)
          fail(s.name + ': error probe ' + idx + ' did not return structured error: ' + JSON.stringify(r))
      }
      const stateTexts = s.stateIdx.map(idx => responses[idx].state)
      const frameTexts = s.stateIdx.map(idx => responses[idx].frame)

      for (let i = 0; i < stateTexts.length; i++) {
        if (typeof stateTexts[i] != 'string' || typeof frameTexts[i] != 'string')
          fail(s.name + ': state response missing string state/frame')
        if (stateTexts[i] !== directTs.state)
          fail(s.name + ': protocol .state differs from direct TS scenario .state')
        if (frameTexts[i] !== directTs.frame)
          fail(s.name + ': protocol .frame differs from direct TS scenario .frame')
        if (directC != null && stateTexts[i] !== directC.state)
          fail(s.name + ': protocol .state differs from C baseline scenario .state')
        if (directC != null && frameTexts[i] !== directC.frame)
          fail(s.name + ': protocol .frame differs from C baseline scenario .frame')
      }
      for (let i = 1; i < stateTexts.length; i++) {
        if (stateTexts[i] !== stateTexts[0] || frameTexts[i] !== frameTexts[0])
          fail(s.name + ': state changed across error probes')
      }

      for (const rel of Object.keys(s.files)) {
        const want = Buffer.from(s.files[rel], 'utf8')
        const got = Fs.readFileSync(Path.join(protoWork, rel))
        const directGot = Fs.readFileSync(Path.join(directTsWork, rel))

        if (got.equals(want) == 0)
          fail(s.name + ': protocol workspace ' + rel + ' bytes differ')
        if (got.equals(directGot) == 0)
          fail(s.name + ': protocol workspace ' + rel + ' bytes differ from direct')
        if (directC != null) {
          const cGot = Fs.readFileSync(Path.join(directCWork, rel))

          if (got.equals(cGot) == 0)
            fail(s.name + ': protocol workspace ' + rel + ' bytes differ from C baseline')
        }
      }

      const point = statePoint(stateTexts[0])

      if (point != s.point)
        fail(s.name + ': point want ' + s.point + ', got ' + point)

      const pstate = Path.join(base, 'protocol.state')
      const pframe = Path.join(base, 'protocol.frame')

      Fs.writeFileSync(pstate, stateTexts[0], 'utf8')
      Fs.writeFileSync(pframe, frameTexts[0], 'utf8')
      contractCheck(pstate, pframe)

      console.log('PASS protocol ' + s.name +
                  ' requests=' + s.requests.length +
                  ' state_bytes=' + Buffer.byteLength(stateTexts[0], 'utf8') +
                  ' frame_bytes=' + Buffer.byteLength(frameTexts[0], 'utf8') +
                  ' point=' + point +
                  ' errors=' + s.errorIdx.length)
    }
    console.log('PASS protocol-test sessions=' + sessions.length)
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  main()
}
catch (err) {
  console.error('protocol-test: FAIL ' + String(err?.message || err))
  Process.exit(1)
}
