#!/usr/bin/env node

// Focused agent-cli workspace-search semantic command proof.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')

function check(cond, msg) {
  if (!cond)
    throw new Error(msg)
}

function runCli(work, commands, extra = []) {
  const args = [
    '--work', work,
    '--session', 'ses_ws_demo',
    '--context-id', 'ctx-ws-demo',
    '--dir-watch-interval', '0',
    ...extra,
  ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  const input = commands.map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = spawnSync(Process.execPath, [ cliPath, ...args ], { input, encoding: 'utf8' })
  const lines = (r.stdout || '').split('\n').filter(Boolean).map(l => JSON.parse(l))

  return { status: r.status, stderr: r.stderr || '', lines }
}

function write(work, rel, text) {
  const full = Path.join(work, rel)

  Fs.mkdirSync(Path.dirname(full), { recursive: true })
  Fs.writeFileSync(full, text, 'utf8')
}

const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tmp = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-ws-demo-'))

try {
  const work = Path.join(tmp, 'work')

  write(work, 'a.txt', 'Alpha needle\n')
  write(work, 'sub/b.txt', 'beta Needle\n')

  let r = runCli(work, [
    { op: 'hello' },
    { op: 'workspace-search', query: 'needle' },
    { op: 'workspace-search', pattern: 'NEEDLE', subdir: 'sub', case_sensitive: false },
    { op: 'workspace-search', query: 'a.c', regex: true },
    { op: 'workspace-search', query: 'SECRET_PAT_[', regex: true },
    { op: 'workspace-search', query: 5 },
  ])

  check(r.lines.length === 6, 'expected 6 response lines got ' + r.lines.length)
  check(r.lines[1].ok === true && r.lines[1].match_count === 1 &&
        r.lines[1].matches[0].path === 'a.txt' && r.lines[1].mode === 'literal',
        'literal workspace-search mismatch: ' + JSON.stringify(r.lines[1]))
  check(r.lines[2].ok === true && r.lines[2].match_count === 1 &&
        r.lines[2].matches[0].path === 'sub/b.txt' &&
        r.lines[2].case_sensitive === false,
        'subdir workspace-search mismatch: ' + JSON.stringify(r.lines[2]))
  check(r.lines[3].ok === true && r.lines[3].match_count === 0,
        'regex workspace-search mismatch: ' + JSON.stringify(r.lines[3]))
  check(r.lines[4].ok === false && r.lines[4].code === 'invalid_request' &&
        !JSON.stringify(r.lines[4]).includes('SECRET_PAT_'),
        'bad regex leaked or wrong error: ' + JSON.stringify(r.lines[4]))
  check(r.lines[5].ok === false && r.lines[5].type === 'cli_error' &&
        r.lines[5].code === 'cli_invalid_command',
        'type validation mismatch: ' + JSON.stringify(r.lines[5]))
  check(r.status === 4, 'expected exit 4 got ' + r.status)
  check(r.stderr === '', 'unexpected stderr: ' + r.stderr)

  r = runCli(work, [
    { op: 'hello' },
    { op: 'workspace-search', query: 'needle' },
  ], [ '--role', 'read-only' ])
  check(r.lines.length === 2 && r.lines[1].ok === false &&
        r.lines[1].code === 'capability_denied',
        'read-only workspace-search not denied: ' + JSON.stringify(r.lines[1]))
  check(r.status === 3, 'read-only exit want 3 got ' + r.status)

  console.log('agent-cli workspace-search demo: PASS')
}
finally {
  Fs.rmSync(tmp, { recursive: true, force: true })
}
