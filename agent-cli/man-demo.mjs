#!/usr/bin/env node

// Focused agent-cli semantic man/man-cancel proof: installed man page read,
// plain text/sections/links, missing/unsafe/ambiguous structured errors with
// no path/input leakage, read-only role allowed, CLI type validation and help.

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
    '--session', 'ses_man_demo',
    '--context-id', 'ctx-man-demo',
    '--dir-watch-interval', '0',
    ...extra,
  ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  const input = commands.map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = spawnSync(Process.execPath, [ cliPath, ...args ], { input, encoding: 'utf8' })
  const lines = (r.stdout || '').split('\n').filter(Boolean).map(l => JSON.parse(l))

  return { status: r.status, stderr: r.stderr || '', stdout: r.stdout || '', lines }
}

function hasPathLeak(text) {
  return text.includes('/usr/share/man') || text.includes('/fake/man')
}

const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tmp = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-man-demo-'))

try {
  const work = Path.join(tmp, 'work')

  Fs.mkdirSync(work, { recursive: true })

  const help = spawnSync(Process.execPath, [ cliPath, '--help' ], { encoding: 'utf8' })

  check(help.status == 0 && help.stdout.includes('man     {page, section?') &&
        help.stdout.includes('man-cancel'), 'help missing man commands')

  const cmds = [
    { id: 'h', op: 'hello' },
    { id: 'm1', op: 'man', page: 'man', section: 1 },
    { id: 'm2', op: 'man', page: 'man' },
    { id: 'm3', op: 'man', page: 'test' },
    { id: 'miss', op: 'man', page: 'nonexistent_page_trich_xyz' },
    { id: 'unsafe', op: 'man', page: 'SECRET;$(id)' },
    { id: 'unsafe2', op: 'man', page: '-ls' },
    { id: 'sec', op: 'man', page: 'ls', section: '9' },
  ]
  const crypt = spawnSync('man', [ '-w', '-a', '--', 'crypt' ], { encoding: 'utf8' })
  const cryptPaths = crypt.status == 0 ? crypt.stdout.trim().split('\n').filter(Boolean) : []

  if (cryptPaths.length > 1) {
    const sec = cryptPaths[0].match(/\.([1-9][a-z]*)\.gz$/)

    cmds.push({ id: 'ambig', op: 'man', page: 'crypt' })
    if (sec)
      cmds.push({ id: 'ambig-ok', op: 'man', page: 'crypt', section: sec[1] })
  }

  const r = runCli(work, cmds)

  check(r.lines.length === cmds.length,
        'expected ' + cmds.length + ' lines got ' + r.lines.length)
  const byId = new Map(r.lines.map(l => [ l.id, l ]))
  const m1 = byId.get('m1')

  check(m1.ok === true && m1.status == 'ok' && m1.page == 'man' &&
        m1.section == '1' && m1.title != '' && m1.path.startsWith('/') &&
        m1.text.includes('NAME') && Array.isArray(m1.lines) &&
        m1.lines.join('\n') === m1.text && m1.line_count === m1.lines.length &&
        m1.sections.some(s => s.title == 'NAME') && Array.isArray(m1.links) &&
        m1.seq === 0,
        'semantic man read mismatch: ' + JSON.stringify(m1).slice(0, 400))
  const m2 = byId.get('m2')
  const m3 = byId.get('m3')

  check(m2.ok === true && m2.status == 'ok' && m2.section == '1',
        'sectionless man read mismatch: ' + JSON.stringify(m2).slice(0, 300))
  check(m3.ok === true && m3.page == 'test' && m3.status == 'ok',
        'test man page read mismatch: ' + JSON.stringify(m3).slice(0, 300))

  const miss = byId.get('miss')

  check(miss.ok === false && miss.code == 'not_found' &&
        hasPathLeak(JSON.stringify(miss)) == false,
        'missing page mismatch: ' + JSON.stringify(miss))
  const unsafe = byId.get('unsafe')

  check(unsafe.ok === false && unsafe.code == 'invalid_request' &&
        JSON.stringify(unsafe).includes('SECRET') == false &&
        hasPathLeak(JSON.stringify(unsafe)) == false,
        'unsafe page mismatch: ' + JSON.stringify(unsafe))
  const unsafe2 = byId.get('unsafe2')

  check(unsafe2.ok === false && unsafe2.code == 'invalid_request' &&
        JSON.stringify(unsafe2).includes('-ls') == false,
        'hyphen page mismatch: ' + JSON.stringify(unsafe2))
  const sec = byId.get('sec')

  check(sec.ok === false && sec.code == 'not_found',
        'missing section mismatch: ' + JSON.stringify(sec))

  if (cryptPaths.length > 1) {
    const ambig = byId.get('ambig')

    check(ambig && ambig.ok === false && ambig.code == 'man_ambiguous' &&
          Array.isArray(ambig.sections) && ambig.sections.length > 1 &&
          hasPathLeak(JSON.stringify(ambig)) == false,
          'ambiguous man mismatch: ' + JSON.stringify(ambig))
    const ambigOk = byId.get('ambig-ok')

    if (ambigOk)
      check(ambigOk.ok === true && ambigOk.status == 'ok' &&
            ambigOk.section === cmds.find(c => c.id == 'ambig-ok').section,
            'ambiguous section read mismatch: ' + JSON.stringify(ambigOk).slice(0, 300))
  }
  check(r.status === 3, 'expected service-error exit 3 got ' + r.status)
  check(r.stderr === '', 'unexpected stderr: ' + r.stderr)

  // CLI type validation for the semantic command.
  let bad = runCli(work, [ { id: 'h', op: 'hello' }, { id: 'bad', op: 'man', page: 7 } ])

  check(bad.lines.length === 2 && bad.lines[1].ok === false &&
        bad.lines[1].type === 'cli_error' &&
        bad.lines[1].code === 'cli_invalid_command' &&
        bad.status === 4,
        'type validation mismatch: ' + JSON.stringify(bad.lines))
  bad = runCli(work, [ { id: 'h', op: 'hello' },
                       { id: 'badsec', op: 'man', page: 'ls', section: true } ])
  check(bad.lines[1].ok === false && bad.lines[1].type === 'cli_error' &&
        bad.lines[1].code === 'cli_invalid_command',
        'section type validation mismatch: ' + JSON.stringify(bad.lines[1]))

  // Read-only role is allowed to read man pages (and cancel).
  const ro = runCli(work, [
    { id: 'h', op: 'hello' },
    { id: 'ro', op: 'man', page: 'man', section: 1 },
    { id: 'roc', op: 'man-cancel', man_id: 'man-9999' },
  ], [ '--role', 'read-only' ])

  check(ro.lines[1].ok === true && ro.lines[1].status == 'ok' &&
        ro.lines[1].seq === 0, 'read-only man read mismatch: ' + JSON.stringify(ro.lines[1]).slice(0, 300))
  check(ro.lines[2].ok === false && ro.lines[2].code == 'not_found',
        'read-only man-cancel mismatch: ' + JSON.stringify(ro.lines[2]))
  check(ro.status === 3, 'read-only service-error exit want 3 got ' + ro.status)
  check(ro.stderr === '', 'unexpected read-only stderr: ' + ro.stderr)

  console.log('agent-cli man demo: PASS')
}
finally {
  Fs.rmSync(tmp, { recursive: true, force: true })
}
