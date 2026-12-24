#!/usr/bin/env node

// M2-T0 protocol spike client: drive the open-edit-save scenario through
// `trich-slice --protocol stdio` and compare its workspace files and canonical
// .state/.frame output byte-for-byte with direct scenario mode.

import { spawn, spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

import { parseSexpr } from '../contracts/sexpr.mjs'

const sliceDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const repoRoot = Path.resolve(sliceDir, '..')
const binary = Path.join(sliceDir, 'trich-slice')
const scenarioPath = Path.join(repoRoot, 'scenarios', 'open-edit-save.scn')
const contractScript = Path.join(repoRoot, 'contracts', 'trich-contract.mjs')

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

function runProtocol(requests) {
  return new Promise((resolve, reject) => {
    const child = spawn(binary, [ '--protocol', 'stdio', '--work', protocolWork ], {
      stdio: [ 'pipe', 'pipe', 'pipe' ],
    })
    const transcript = []
    const responses = []
    let pending = ''
    let stderr = ''
    let index = 0

    child.stdin.on('error', () => {})
    child.stderr.setEncoding('utf8')
    child.stderr.on('data', chunk => { stderr += chunk })
    child.stdout.setEncoding('utf8')
    child.stdout.on('data', chunk => {
      pending += chunk
      for (;;) {
        const nl = pending.indexOf('\n')

        if (nl < 0)
          break
        const line = pending.slice(0, nl)

        pending = pending.slice(nl + 1)
        if (index >= requests.length) {
          reject(new Error('unexpected extra protocol response: ' + line))
          return
        }
        transcript.push({ request: requests[index], response: line })
        responses.push(line)
        index++
        if (index < requests.length)
          child.stdin.write(JSON.stringify(requests[index]) + '\n')
        else
          child.stdin.end()
      }
    })
    child.on('error', reject)
    child.on('close', code => {
      if (code != 0) {
        reject(new Error('protocol process exited ' + code + (stderr ? ': ' + stderr.trim() : '')))
        return
      }
      if (pending.trim() != '') {
        reject(new Error('protocol output missing final newline: ' + pending))
        return
      }
      if (responses.length != requests.length) {
        reject(new Error('protocol response count want ' + requests.length + ', got ' + responses.length +
                         (stderr ? ': ' + stderr.trim() : '')))
        return
      }
      resolve({ transcript, responses })
    })
    child.stdin.write(JSON.stringify(requests[0]) + '\n')
  })
}

function parseResponses(responses) {
  return responses.map((line, i) => {
    try {
      const value = JSON.parse(line)

      if (!value || typeof value != 'object' || Array.isArray(value))
        fail('response ' + i + ' is not a JSON object')
      return value
    }
    catch (err) {
      fail('response ' + i + ' is not valid JSON: ' + String(err.message || err))
    }
  })
}

let protocolWork = ''

async function main() {
  if (Fs.existsSync(binary) == 0)
    fail('missing ' + Path.relative(repoRoot, binary) + '; run make in slice first')

  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const tempRoot = Fs.mkdtempSync(Path.join(tmpBase, 'trich-slice-protocol-'))
  const directWork = Path.join(tempRoot, 'direct-work')
  const directState = Path.join(tempRoot, 'direct.state')
  const directFrame = Path.join(tempRoot, 'direct.frame')
  const directTrace = Path.join(tempRoot, 'direct.trace')
  const protoState = Path.join(tempRoot, 'protocol.state')
  const protoFrame = Path.join(tempRoot, 'protocol.frame')

  protocolWork = Path.join(tempRoot, 'protocol-work')
  try {
    Fs.mkdirSync(directWork, { recursive: true })
    Fs.mkdirSync(protocolWork, { recursive: true })
    Fs.writeFileSync(Path.join(directWork, 'a.txt'), 'alpha\n', 'utf8')
    Fs.writeFileSync(Path.join(protocolWork, 'a.txt'), 'alpha\n', 'utf8')

    const direct = spawnSync(binary, [
      'run', scenarioPath,
      '--work', directWork,
      '--state', directState,
      '--frame', directFrame,
      '--trace', directTrace,
    ], { encoding: 'utf8' })

    if (direct.error)
      fail('direct scenario failed to start: ' + direct.error.message)
    if (direct.status != 0) {
      if (direct.stdout)
        console.error(direct.stdout)
      if (direct.stderr)
        console.error(direct.stderr)
      fail('direct scenario exited ' + direct.status)
    }

    const requests = [
      { op: 'open', path: 'a.txt' },
      { op: 'apply', event: [ 'key', 'A->' ] },
      { op: 'apply', event: [ 'type', 'beta\n' ] },
      { op: 'apply', event: [ 'key', 'C-x C-s' ] },
      { op: 'save' },
      { op: 'state' },
      { op: 'invalid-op' },
      { op: 'state' },
    ]
    const { transcript, responses } = await runProtocol(requests)
    const parsed = parseResponses(responses)

    console.log('=== protocol transcript (JSONL requests/responses) ===')
    for (const entry of transcript)
      console.log('> ' + JSON.stringify(entry.request) + '\n< ' + entry.response)
    console.log('=== end transcript ===')

    for (let i = 0; i < parsed.length; i++) {
      const isErrorProbe = requests[i].op == 'invalid-op'
      const res = parsed[i]

      if (isErrorProbe) {
        if (res.ok !== false || typeof res.error != 'string' || res.error.length == 0)
          fail('error probe response ' + i + ' did not report structured error')
      }
      else if (res.ok !== true)
        fail('request ' + i + ' (' + requests[i].op + ') failed: ' + JSON.stringify(res.error))
    }

    const stateIdx = requests.findIndex(r => r.op == 'state')
    const stateRes = parsed[stateIdx]
    const lastStateRes = parsed[parsed.length - 1]

    if (typeof stateRes.state != 'string' || typeof stateRes.frame != 'string')
      fail('state response lacks string state/frame text')
    if (lastStateRes.state !== stateRes.state || lastStateRes.frame !== stateRes.frame)
      fail('state after error probe differs from first state response')

    Fs.writeFileSync(protoState, stateRes.state, 'utf8')
    Fs.writeFileSync(protoFrame, stateRes.frame, 'utf8')

    const directStateText = Fs.readFileSync(directState, 'utf8')
    const directFrameText = Fs.readFileSync(directFrame, 'utf8')
    const protoStateText = Fs.readFileSync(protoState, 'utf8')
    const protoFrameText = Fs.readFileSync(protoFrame, 'utf8')

    if (protoStateText !== directStateText)
      fail('protocol .state differs from direct scenario .state')
    if (protoFrameText !== directFrameText)
      fail('protocol .frame differs from direct scenario .frame')

    const expectedBytes = Buffer.from('alpha\nbeta\n', 'utf8')
    const directBytes = Fs.readFileSync(Path.join(directWork, 'a.txt'))
    const protoBytes = Fs.readFileSync(Path.join(protocolWork, 'a.txt'))

    if (directBytes.equals(expectedBytes) == 0)
      fail('direct workspace a.txt bytes differ from "alpha\\nbeta\\n"')
    if (protoBytes.equals(expectedBytes) == 0)
      fail('protocol workspace a.txt bytes differ from "alpha\\nbeta\\n"')
    if (protoBytes.equals(directBytes) == 0)
      fail('protocol workspace a.txt bytes differ from direct workspace a.txt')

    const directPoint = statePoint(directStateText)
    const protoPoint = statePoint(protoStateText)
    const expectedPoint = Buffer.byteLength('alpha\nbeta\n', 'utf8')

    if (directPoint != expectedPoint)
      fail('direct point want ' + expectedPoint + ', got ' + directPoint)
    if (protoPoint != directPoint)
      fail('protocol point want ' + directPoint + ', got ' + protoPoint)

    const check = spawnSync(Process.execPath, [
      contractScript, 'check', protoState, protoFrame,
    ], { encoding: 'utf8' })

    if (check.error)
      fail('contract check failed to start: ' + check.error.message)
    if (check.status != 0) {
      if (check.stdout)
        console.error(check.stdout)
      if (check.stderr)
        console.error(check.stderr)
      fail('trich-contract.mjs check exited ' + check.status)
    }
    for (const line of check.stdout.trim().split('\n'))
      if (line)
        console.log('contract check: ' + line)

    console.log('PASS protocol-client open-edit-save')
    console.log('  workspace a.txt bytes == direct == "alpha\\nbeta\\n" (' + protoBytes.length + ' bytes)')
    console.log('  protocol .state byte-identical to direct .state (' +
                Buffer.byteLength(protoStateText, 'utf8') + ' state bytes)')
    console.log('  protocol .frame byte-identical to direct .frame (' +
                Buffer.byteLength(protoFrameText, 'utf8') + ' frame bytes)')
    console.log('  point == ' + protoPoint + ' (direct point == ' + directPoint + ')')
    console.log('  error probe returned ok=false and process stayed alive for the next state request')
    console.log('  trich-contract.mjs check protocol .state/.frame: PASS')
  }
  finally {
    Fs.rmSync(tempRoot, { recursive: true, force: true })
  }
}

try {
  await main()
}
catch (err) {
  console.error('protocol-client: FAIL ' + String(err?.message || err))
  Process.exit(1)
}
