#!/usr/bin/env node

// M1-T4 oracle bridge: run the native slice core on the recorded M0-T1
// open-edit-save oracle scenario and compare the important fields against the
// recorded Electron fixture. See README.md for the fields intentionally not
// compared yet.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { parseSexpr } from '../contracts/sexpr.mjs'

const sliceDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(sliceDir, '..')
const binary = Path.join(sliceDir, 'trich-slice')
const scenarioPath = Path.join(repoRoot, 'oracle', 'scenarios', 'open-edit-save.json')
const fixturePath = Path.join(repoRoot, 'oracle', 'fixtures', 'open-edit-save.json')

function fail(message) {
  console.error('oracle-bridge: FAIL ' + message)
  Process.exit(1)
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

function scenarioText(name, scenario) {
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
      throw new Error('oracle step event not supported by bridge: ' + step.event)
  }
  lines.push('  )')
  lines.push('  (expect')
  const current = (scenario.expect || {}).current

  if (current && current.name && current.text != null)
    lines.push('    (buffer ' + sexprString(current.name) + ' (equals ' + sexprString(current.text) + '))')
  const expectedFiles = (scenario.expect || {}).files || {}

  for (const rel of Object.keys(expectedFiles).sort())
    lines.push('    (file ' + sexprString(rel) + ' (equals ' + sexprString(expectedFiles[rel]) + '))')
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
  for (const item of record.items) {
    if (item.kind == 'list' && headOf(item) == fieldHead)
      return item.items[1]
  }
  return null
}

function findRecord(root, head) {
  for (const item of root.items) {
    if (item.kind == 'list' && headOf(item) == head)
      return item
  }
  return null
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

function main() {
  if (Fs.existsSync(binary) == 0)
    fail('missing ' + Path.relative(repoRoot, binary) + '; run make in slice first')

  const scenario = JSON.parse(Fs.readFileSync(scenarioPath, 'utf8'))
  const fixture = JSON.parse(Fs.readFileSync(fixturePath, 'utf8'))
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-slice-oracle-'))
  const workDir = Path.join(tempRoot, 'work')
  const scnPath = Path.join(tempRoot, scenario.name + '.scn')
  const statePath = Path.join(tempRoot, scenario.name + '.state')
  const framePath = Path.join(tempRoot, scenario.name + '.frame')
  const tracePath = Path.join(tempRoot, scenario.name + '.trace')

  try {
    Fs.mkdirSync(workDir, { recursive: true })
    Fs.writeFileSync(scnPath, scenarioText(scenario.name, scenario), 'utf8')

    const res = spawnSync(binary, [
      'run', scnPath,
      '--work', workDir,
      '--state', statePath,
      '--frame', framePath,
      '--trace', tracePath,
    ], { encoding: 'utf8' })

    if (res.error)
      fail('native run failed to start: ' + res.error.message)
    if (res.status != 0) {
      console.error(res.stdout)
      console.error(res.stderr)
      fail('native run exited ' + res.status)
    }

    const stateRoot = parseSexpr(Fs.readFileSync(statePath, 'utf8'))[0]
    const frameRoot = parseSexpr(Fs.readFileSync(framePath, 'utf8'))[0]
    if (headOf(stateRoot) != 'state')
      fail('state output is not a (state ...) root')
    if (headOf(frameRoot) != 'frame')
      fail('frame output is not a (frame ...) root')

    const wantState = fixture.state
    const wantCurrent = wantState.current
    const wantBuf = wantCurrent.buffer
    const buffers = findRecords(stateRoot, 'buffer')
    const bufRecord = buffers.find(b => scalar(b.items[1]) == wantBuf.name)

    if (!bufRecord)
      fail('state buffer ' + JSON.stringify(wantBuf.name) + ' not found')

    const gotName = scalar(bufRecord.items[1])
    const gotMode = scalar(fieldValue(bufRecord, 'mode'))
    const gotModified = scalar(fieldValue(bufRecord, 'modified'))
    const gotText = scalar(fieldValue(bufRecord, 'text'))
    const pane = findRecord(stateRoot, 'pane')
    const gotPoint = scalar(fieldValue(pane, 'point'))

    if (gotName != wantBuf.name)
      fail('buffer.name want ' + JSON.stringify(wantBuf.name) + ', got ' + JSON.stringify(gotName))
    if (gotMode != wantBuf.mode)
      fail('buffer.mode want ' + JSON.stringify(wantBuf.mode) + ', got ' + JSON.stringify(gotMode))
    if (gotModified != wantBuf.modified)
      fail('buffer.modified want ' + wantBuf.modified + ', got ' + gotModified)
    if (gotText != wantBuf.text)
      fail('buffer.text want ' + JSON.stringify(wantBuf.text) + ', got ' + JSON.stringify(gotText))

    const wantPoint = wantCurrent.point
    const gotPointFull = derivePoint(gotText, gotPoint)

    for (const key of [ 'line', 'col', 'offset', 'lineText' ]) {
      if (gotPointFull[key] != wantPoint[key])
        fail('point.' + key + ' want ' + JSON.stringify(wantPoint[key]) + ', got ' + JSON.stringify(gotPointFull[key]))
    }

    const wantFiles = wantState.files || {}

    for (const rel of Object.keys(wantFiles).sort()) {
      const actual = Fs.readFileSync(Path.join(workDir, rel), 'utf8')

      if (actual != wantFiles[rel])
        fail('file ' + JSON.stringify(rel) + ' want ' + JSON.stringify(wantFiles[rel]) + ', got ' + JSON.stringify(actual))
    }

    const rows = findRecords(frameRoot, 'row')
    const statusRow = rows.find(r => scalar(r.items[1]) == rows.length - 1)
    const statusText = statusRow ? String(scalar(statusRow.items[2])).trim() : ''
    const wantEcho = wantState.echo

    if (wantEcho != null) {
      const prefix = wantEcho.length ? 'echo: ' : 'status: '

      if (statusText != prefix + wantEcho)
        fail('echo/status row want ' + JSON.stringify(prefix + wantEcho) + ', got ' + JSON.stringify(statusText))
    }

    console.log('oracle-bridge: PASS ' + scenario.name)
    console.log('  compared: buffer.name=' + JSON.stringify(gotName) +
                ' buffer.mode=' + JSON.stringify(gotMode) +
                ' buffer.modified=' + gotModified +
                ' buffer.text=' + JSON.stringify(gotText))
    console.log('  compared: point.offset=' + gotPointFull.offset +
                ' point.line=' + gotPointFull.line +
                ' point.col=' + gotPointFull.col +
                ' point.lineText=' + JSON.stringify(gotPointFull.lineText))
    for (const rel of Object.keys(wantFiles).sort())
      console.log('  compared: file.' + rel + '=' + JSON.stringify(wantFiles[rel]))
    if (wantEcho != null)
      console.log('  compared: echo=' + JSON.stringify(wantEcho) + ' (from frame status row)')
    console.log('  omitted: frameText/layout/other buffers (home, Messages, Welcome), search=null, cwd, dirs')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  main()
}
catch (err) {
  console.error('oracle-bridge: FAIL ' + String(err?.stack || err))
  Process.exit(1)
}
