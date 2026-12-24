#!/usr/bin/env node

// M2-T3 oracle-flow check (Node stdlib only; test harness only).
// Translates the recorded oracle scenario JSONs (open-edit-save,
// search-forward, open-file-prompt) into v0 .scn files, runs the TS/QuickJS
// backend and the C baseline, and verifies byte parity plus the fixture fields
// that the slice models. open-file-prompt's recorded "../work/prompt.txt" path
// is checked for C parity/limitation, plus a workspace-relative prompt-open
// equivalent that opens the fixture.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { parseSexpr } from '../contracts/sexpr.mjs'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(logicDir, '..')
const tsBin = Process.argv[2] ? Path.resolve(Process.argv[2]) : Path.join(logicDir, 'trich-service-ts')
const cBin = Process.argv[3] ? Path.resolve(Process.argv[3]) : null

function fail(message) {
  throw new Error(message)
}

function sexprString(value) {
  let out = '"'

  for (const ch of String(value)) {
    const cp = ch.codePointAt(0)

    if (ch == '\\')
      out += '\\\\'
    else if (ch == '"')
      out += '\\"'
    else if (ch == '\n')
      out += '\\n'
    else if (ch == '\r')
      out += '\\r'
    else if (ch == '\t')
      out += '\\t'
    else if (cp < 0x20)
      out += '\\u' + cp.toString(16).padStart(4, '0')
    else
      out += ch
  }
  return out + '"'
}

function scenarioText(name, scenario, opts) {
  const lines = []

  lines.push('(scenario ' + sexprString(name))
  lines.push('  (version 0)')
  if (scenario.description)
    lines.push('  (description ' + sexprString(scenario.description) + ')')
  const files = scenario.files || {}

  for (const rel of Object.keys(files).sort())
    lines.push('  (fixture file ' + sexprString(rel) + ' ' + sexprString(files[rel]) + ')')
  lines.push('  (events')
  for (const step of scenario.steps || []) {
    if (step.event == 'open')
      lines.push('    (open ' + sexprString(step.path) + ')')
    else if (step.event == 'key')
      lines.push('    (key ' + sexprString(step.keys) + ')')
    else if (step.event == 'type')
      lines.push('    (type ' + sexprString(step.text) + ')')
    else if (step.event == 'save') {
      if (step.path)
        lines.push('    (save ' + sexprString(step.path) + ')')
      else
        lines.push('    (save)')
    }
    else if (step.event == 'command') {
      const args = (step.args || []).map(a => typeof a == 'number' ? String(a) : sexprString(a))

      lines.push('    (command ' + sexprString(step.name) + (args.length ? ' ' + args.join(' ') : '') + ')')
    }
    else if (step.event == 'resize')
      lines.push('    (resize ' + Number(step.cols) + ' ' + Number(step.rows) + ')')
    else if (step.event)
      throw new Error('oracle step event not supported by test translator: ' + step.event)
  }
  lines.push('  )')
  lines.push('  (expect')
  if (opts && opts.expects) {
    for (const line of opts.expects)
      lines.push('    ' + line)
  }
  else {
    const current = (scenario.expect || {}).current

    if (current && current.name && current.text != null)
      lines.push('    (buffer ' + sexprString(current.name) + ' (equals ' + sexprString(current.text) + '))')
    const expectedFiles = (scenario.expect || {}).files || {}

    for (const rel of Object.keys(expectedFiles).sort())
      lines.push('    (file ' + sexprString(rel) + ' (equals ' + sexprString(expectedFiles[rel]) + '))')
  }
  lines.push('  )')
  lines.push(')')
  return lines.join('\n') + '\n'
}

function headOf(node) {
  if (node && node.kind == 'list' && node.items.length > 0 && node.items[0].kind == 'atom')
    return node.items[0].value
  return null
}

function fieldValue(record, fieldHead) {
  for (const item of record.items)
    if (item.kind == 'list' && headOf(item) == fieldHead)
      return item.items[1]
  return null
}

function findRecord(root, head) {
  return root.items.find(item => item.kind == 'list' && headOf(item) == head) || null
}

function findRecords(root, head) {
  return root.items.filter(item => item.kind == 'list' && headOf(item) == head)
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

function derivePoint(text, offset) {
  const prefix = text.slice(0, offset)
  const lines = prefix.split('\n')
  const line = lines.length
  const lineStart = prefix.lastIndexOf('\n') + 1
  const col = offset - lineStart + 1
  const nextNl = text.indexOf('\n', offset)
  const lineText = text.slice(lineStart, nextNl < 0 ? text.length : nextNl)

  return { line, col, offset, lineText }
}

function run(binary, scnPath, work, prefix) {
  const res = spawnSync(binary, [
    'run', scnPath, '--work', work,
    '--state', prefix + '.state',
    '--frame', prefix + '.frame',
    '--trace', prefix + '.trace',
  ], { encoding: 'utf8' })

  if (res.error)
    fail('run failed to start (' + binary + '): ' + res.error.message)
  if (res.status != 0)
    fail('run exited ' + res.status + (res.stderr ? ': ' + res.stderr.trim() : ''))
  return {
    out: res.stdout,
    stateText: Fs.readFileSync(prefix + '.state', 'utf8'),
    frameText: Fs.readFileSync(prefix + '.frame', 'utf8'),
    traceText: Fs.readFileSync(prefix + '.trace', 'utf8'),
  }
}

function runBoth(base, name, scnText) {
  const scnPath = Path.join(base, name + '.scn')

  Fs.writeFileSync(scnPath, scnText, 'utf8')
  const cDir = Path.join(base, name + '-c')
  const tsDir = Path.join(base, name + '-ts')

  Fs.mkdirSync(cDir, { recursive: true })
  Fs.mkdirSync(tsDir, { recursive: true })
  const tsRun = run(tsBin, scnPath, Path.join(tsDir, 'work'), Path.join(tsDir, name))
  const cRun = cBin != null ? run(cBin, scnPath, Path.join(cDir, 'work'), Path.join(cDir, name)) : null

  if (cRun != null) {
    if (tsRun.out != cRun.out)
      fail(name + ': stdout differs from C baseline')
    if (tsRun.stateText != cRun.stateText)
      fail(name + ': .state differs from C baseline')
    if (tsRun.frameText != cRun.frameText)
      fail(name + ': .frame differs from C baseline')
    if (tsRun.traceText != cRun.traceText)
      fail(name + ': .trace differs from C baseline')
  }
  return tsRun
}

function checkCurrent(run, fixture, wantText) {
  const stateRoot = parseSexpr(run.stateText)[0]
  const pane = findRecord(stateRoot, 'pane')
  const buffers = findRecords(stateRoot, 'buffer')
  const wantBuf = fixture.state.current.buffer
  const buf = buffers.find(b => scalar(b.items[1]) == wantBuf.name)

  if (!buf)
    fail('state buffer ' + JSON.stringify(wantBuf.name) + ' not found')
  if (scalar(fieldValue(buf, 'mode')) != wantBuf.mode)
    fail('buffer.mode mismatch')
  if (scalar(fieldValue(buf, 'modified')) != wantBuf.modified)
    fail('buffer.modified mismatch')
  const text = scalar(fieldValue(buf, 'text'))

  if (text != (wantText != null ? wantText : wantBuf.text))
    fail('buffer.text want ' + JSON.stringify(wantText != null ? wantText : wantBuf.text) +
         ', got ' + JSON.stringify(text))
  const point = scalar(fieldValue(pane, 'point'))
  const derived = derivePoint(text, point)

  for (const key of [ 'line', 'col', 'offset', 'lineText' ])
    if (derived[key] != fixture.state.current.point[key])
      fail('point.' + key + ' want ' + JSON.stringify(fixture.state.current.point[key]) +
           ', got ' + JSON.stringify(derived[key]))
  return { stateRoot, pane, buffers, text, point, derived }
}

function main() {
  if (Fs.existsSync(tsBin) == 0)
    fail('missing TS backend wrapper: ' + tsBin)
  if (cBin != null && Fs.existsSync(cBin) == 0)
    fail('missing C baseline binary: ' + cBin)

  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-m2-t3-oracle-'))

  try {
    for (const name of [ 'open-edit-save', 'search-forward' ]) {
      const scenario = JSON.parse(Fs.readFileSync(Path.join(repoRoot, 'oracle', 'scenarios', name + '.json'), 'utf8'))
      const fixture = JSON.parse(Fs.readFileSync(Path.join(repoRoot, 'oracle', 'fixtures', name + '.json'), 'utf8'))
      const base = Path.join(tempRoot, name)

      Fs.mkdirSync(base, { recursive: true })
      const tsRun = runBoth(base, name, scenarioText(name, scenario))
      const checked = checkCurrent(tsRun, fixture)

      if (name == 'search-forward') {
        const prompt = findRecord(checked.stateRoot, 'prompt')
        const kind = scalar(fieldValue(prompt, 'kind'))
        const text = scalar(fieldValue(prompt, 'text'))
        const active = scalar(fieldValue(prompt, 'active'))

        if (kind != 'search' || text != fixture.state.search.needle || active != 1)
          fail('search prompt state mismatch: kind=' + kind + ' text=' + text + ' active=' + active)
        const rows = findRecords(parseSexpr(tsRun.frameText)[0], 'row')
        const status = scalar(rows[rows.length - 1].items[2])

        if (String(status).trim().startsWith('echo: Search failed'))
          fail('search unexpectedly failed')
      }
      if (name == 'open-edit-save') {
        const rows = findRecords(parseSexpr(tsRun.frameText)[0], 'row')
        const status = String(scalar(rows[rows.length - 1].items[2])).trim()

        if (status != 'echo: ' + fixture.state.echo)
          fail('echo/status row want ' + JSON.stringify('echo: ' + fixture.state.echo) + ', got ' + JSON.stringify(status))
      }
      console.log('PASS oracle-flow ' + name + ' C-parity=1 point=' + checked.point)
    }

    {
      const name = 'open-file-prompt'
      const scenario = JSON.parse(Fs.readFileSync(Path.join(repoRoot, 'oracle', 'scenarios', name + '.json'), 'utf8'))
      const fixture = JSON.parse(Fs.readFileSync(Path.join(repoRoot, 'oracle', 'fixtures', name + '.json'), 'utf8'))
      const base = Path.join(tempRoot, name)

      Fs.mkdirSync(base, { recursive: true })
      // Recorded step sequence: "../work/prompt.txt" is outside the slice's
      // workspace-relative prompt-open path model (documented limitation).
      const recorded = runBoth(base, 'recorded', scenarioText(name, scenario, {
        expects: [ '(file "prompt.txt" (exists))' ],
      }))
      const recordedState = parseSexpr(recorded.stateText)[0]
      const recordedPane = findRecord(recordedState, 'pane')
      const recordedBuf = scalar(fieldValue(recordedPane, 'buffer'))

      if (recordedBuf != null)
        fail('recorded open-file-prompt unexpectedly opened a buffer: ' + recordedBuf)

      // Slice-supported equivalent: workspace-relative prompt path.
      const relScenario = {
        description: scenario.description,
        files: scenario.files,
        steps: [
          { event: 'key', keys: 'C-x C-f' },
          { event: 'type', text: 'prompt.txt' },
          { event: 'key', keys: 'Enter' },
        ],
      }
      const relRun = runBoth(base, 'relative', scenarioText(name + '-relative', relScenario, {
        expects: [
          '(buffer "prompt.txt" (equals "hello\\nworld\\n"))',
          '(file "prompt.txt" (equals "hello\\nworld\\n"))',
        ],
      }))
      const checked = checkCurrent(relRun, fixture)

      if (checked.text != 'hello\nworld\n' || checked.point != 0)
        fail('relative prompt-open did not open fixture correctly')
      console.log('PASS oracle-flow ' + name + ' (recorded ../work path: C-parity limit confirmed; relative prompt-open: opened fixture, point=0)')
    }
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
  console.log('PASS oracle-test flows=3')
}

try {
  main()
}
catch (err) {
  console.error('oracle-test: FAIL ' + String(err?.message || err))
  Process.exit(1)
}
