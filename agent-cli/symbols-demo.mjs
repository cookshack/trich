#!/usr/bin/env node

// Focused agent-cli symbol semantic command proof (todo 068): symbol-at-point,
// definition (pure query/open/ambiguous/candidate_id), references, workspace-
// symbol (filters/limit/truncation/no query echo), symbol-cancel, structured
// JSON candidates/provenance, CLI validation, and read-only role denial.

import { spawnSync } from '../logic-go/test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const scriptDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const cliPath = Path.join(scriptDir, 'agent-cli.mjs')
const fixture = Path.resolve(scriptDir, '..', 'logic-go', 'fixtures', 'symbols',
                             'gvmd-gvm-libs')
const builtBin = Path.resolve(scriptDir, '..', 'logic-go', '.build', 'trich-service')

function check(cond, msg) {
  if (!cond)
    throw new Error(msg)
}

function copyDir(src, dst) {
  Fs.mkdirSync(dst, { recursive: true })
  for (const de of Fs.readdirSync(src, { withFileTypes: true })) {
    const s = Path.join(src, de.name)
    const d = Path.join(dst, de.name)

    if (de.isDirectory())
      copyDir(s, d)
    else
      Fs.copyFileSync(s, d)
  }
}

function write(work, rel, text) {
  const full = Path.join(work, rel)

  Fs.mkdirSync(Path.dirname(full), { recursive: true })
  Fs.writeFileSync(full, text, 'utf8')
}

function runCli(work, profile, commands, extra = []) {
  const args = [
    '--work', work,
    '--session', 'ses_symbols_demo',
    '--context-id', 'ctx-symbols-demo',
    '--profile-config', profile,
    '--dir-watch-interval', '0',
    ...extra,
  ]

  if (Fs.existsSync(builtBin))
    args.push('--bin', builtBin)
  const input = commands.map(c => JSON.stringify(c)).join('\n') + '\n'
  const r = spawnSync(Process.execPath, [ cliPath, ...args ],
                      { input, encoding: 'utf8', timeout: 30000 })
  const lines = (r.stdout || '').split('\n').filter(Boolean).map(l => JSON.parse(l))

  return { status: r.status, stderr: r.stderr || '', lines }
}

const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tmp = Fs.mkdtempSync(Path.join(tmpBase, 'trich-agent-symbols-demo-'))

try {
  const work = Path.join(tmp, 'gvmd')
  const gvmLibs = Path.join(tmp, 'gvm-libs')
  const profile = Path.join(tmp, 'profile.json')

  copyDir(Path.join(fixture, 'gvmd'), work)
  copyDir(Path.join(fixture, 'gvm-libs'), gvmLibs)
  Fs.writeFileSync(profile, JSON.stringify({
    schema: 'trich-init/v1', profile: 'Symbols', options: {}, commands: [],
    bindings: [], places: [], roots: [ gvmLibs ], warnings: [],
  }), 'utf8')
  Fs.chmodSync(profile, 0o600)

  let r = runCli(work, profile, [
    { op: 'hello' },
    { op: 'open-file', path: 'src/main.c', line: 4, col: 3 },
    { op: 'symbol-at-point' },
    { op: 'definition', symbol: 'foo', path: 'src/main.c' },
    { op: 'state' },
    { op: 'definition', symbol: 'dup_fn', path: 'src/main.c' },
    { op: 'definition', symbol: 'dup_fn', path: 'src/main.c', open: true },
    { op: 'definition', symbol: 'dup_fn', path: 'src/main.c', open: true,
      candidate_id: 'wrong-candidate' },
    { op: 'definition', symbol: 'dup_fn', path: 'src/main.c', open: true,
      candidate_id: '' },
    { op: 'definition', symbol: 'gvmd_callback',
      path: '../gvm-libs/src/callback.c' },
  ])

  check(r.lines.length === 10, 'expected 10 response lines got ' + r.lines.length)
  check(r.lines[2].ok === true && r.lines[2].op === 'symbol-at-point' &&
        r.lines[2].word === 'foo' && r.lines[2].status === 'ok' &&
        r.lines[2].candidates.length >= 2 &&
        r.lines[2].candidates.some(c => c.path === '../gvm-libs/src/foo.c' &&
          c.root_id === 'root-1' && c.root_path === '../gvm-libs' &&
          c.root_rel_path === 'src/foo.c' && c.provider === 'index' &&
          c.role === 'definition' && typeof c.id === 'string' &&
        typeof c.confidence === 'number' && c.rank >= 1),
        'symbol-at-point mismatch: ' + JSON.stringify(r.lines[2]).slice(0, 500))
  check(r.lines[2].providers.map(p => p.id).join(',') ===
        'lsp,index,tags,fallback' && r.lines[2].limits.max_candidate_count === 200,
        'symbol-at-point providers/limits mismatch')
  check(r.lines[2].revision !== null && r.lines[2].index_revision >= 1,
        'symbol-at-point revision metadata missing')
  check(r.lines[3].ok === true && r.lines[3].op === 'definition' &&
        r.lines[3].candidates.some(c => c.path === '../gvm-libs/src/foo.c'),
        'definition foo mismatch: ' + JSON.stringify(r.lines[3]).slice(0, 500))
  check(!JSON.stringify(r.lines[3]).includes(work), 'definition leaked absolute work path')
  const openSeq = r.lines[4].seq

  check(r.lines[5].ok === true && r.lines[5].status === 'ok' &&
        r.lines[5].candidates.length >= 2 &&
        r.lines[5].candidates[0].path === 'src/local.c' &&
        r.lines[5].candidates.some(c => c.path === '../gvm-libs/src/dup.c'),
        'dup_fn candidates mismatch: ' + JSON.stringify(r.lines[5]).slice(0, 500))
  check(r.lines[6].ok === true && r.lines[6].status === 'ambiguous' &&
        r.lines[6].opened === false && r.lines[6].selected === null &&
        r.lines[6].view === undefined && r.lines[6].candidate_count >= 2,
        'ambiguous definition mismatch: ' + JSON.stringify(r.lines[6]).slice(0, 500))
  check(r.lines[6].seq === openSeq, 'ambiguous definition bumped seq')
  check(r.lines[7].ok === false && r.lines[7].code === 'invalid_request' &&
        !JSON.stringify(r.lines[7]).includes('wrong-candidate'),
        'unknown candidate_id mismatch: ' + JSON.stringify(r.lines[7]).slice(0, 300))
  const dupId = r.lines[5].candidates.find(c => c.path === '../gvm-libs/src/dup.c').id
  const cross = r.lines[9]

  check(cross.ok === true && cross.candidates[0].path === 'src/callback.c' &&
        cross.candidates[0].root_id === 'root-0',
        'cross-root gvmd_callback mismatch: ' + JSON.stringify(cross).slice(0, 500))
  check(r.status === 3, 'expected exit 3 for service errors got ' + r.status)
  check(r.stderr === '', 'unexpected stderr: ' + r.stderr)

  // Pure open with candidate_id, references, workspace-symbol, cancel.
  r = runCli(work, profile, [
    { op: 'hello' },
    { op: 'definition', symbol: 'dup_fn', path: 'src/main.c' },
    { op: 'definition', symbol: 'dup_fn', path: 'src/main.c', open: true,
      candidate_id: dupId },
    { op: 'references', symbol: 'foo', path: 'src/main.c' },
    { op: 'references', symbol: 'foo', path: 'src/main.c',
      include_declaration: true },
    { op: 'workspace-symbol', query: 'foo' },
    { op: 'workspace-symbol', query: 'foo', kind: 'function',
      root_id: 'root-1', scope: 'gvm', limit: 1 },
    { op: 'workspace-symbol', query: 'foo', kind: [ 'function', 'variable' ] },
    { op: 'workspace-symbol', query: 'SECRET_QUERY_TOKEN_068' },
    { op: 'symbol-cancel' },
    { op: 'symbol-cancel', query_id: 'symbol-999' },
    { op: 'workspace-symbol', query: 'foo', path: 'src/main.c' },
    { op: 'workspace-symbol', query: 5 },
    { op: 'symbol-at-point', secret_field: 'SECRET_VALUE_068' },
    { op: 'definition', symbol: 'foo', open_in: 3 },
  ])

  check(r.lines.length === 15, 'expected 15 lines got ' + r.lines.length)
  const seq0 = r.lines[1].seq

  check(r.lines[2].ok === true && r.lines[2].opened === true &&
        r.lines[2].selected && r.lines[2].selected.path === '../gvm-libs/src/dup.c' &&
        r.lines[2].view_id && r.lines[2].seq === seq0 + 1 &&
        r.lines[2].open_in === 'current' && r.lines[2].orientation === 'vertical',
        'open candidate_id mismatch: ' + JSON.stringify(r.lines[2]).slice(0, 500))
  check(r.lines[3].ok === true && r.lines[3].candidates.length === 1 &&
        r.lines[3].candidates[0].role === 'reference' &&
        r.lines[3].candidates[0].path === 'src/main.c' &&
        r.lines[3].reference_count === 1 &&
        typeof r.lines[3].files_scanned === 'number' &&
        typeof r.lines[3].bytes_scanned === 'number',
        'references mismatch: ' + JSON.stringify(r.lines[3]).slice(0, 500))
  check(r.lines[4].ok === true && r.lines[4].candidates.length >= 3 &&
        r.lines[4].candidates.some(c => c.role === 'reference') &&
        r.lines[4].candidates.some(c => c.role === 'definition'),
        'references include_declaration mismatch')
  check(r.lines[5].ok === true && r.lines[5].op === 'workspace-symbol' &&
        !Object.prototype.hasOwnProperty.call(r.lines[5], 'query') &&
        r.lines[5].candidates.length >= 2 &&
        r.lines[5].candidates.some(c => c.provider === 'index' && c.name === 'foo'),
        'workspace-symbol mismatch: ' + JSON.stringify(r.lines[5]).slice(0, 500))
  check(r.lines[6].ok === true && r.lines[6].candidates.length === 1 &&
        r.lines[6].candidates[0].root_id === 'root-1' &&
        r.lines[6].candidates[0].kind === 'function' && r.lines[6].truncated === true,
        'workspace-symbol filter/limit mismatch: ' + JSON.stringify(r.lines[6]).slice(0, 400))
  check(r.lines[7].ok === true, 'workspace-symbol kind array failed')
  check(r.lines[8].ok === true && r.lines[8].candidates.length === 0,
        'secret query should be empty result')
  check(r.lines[9].ok === true && r.lines[9].cancelled === false &&
        r.lines[9].cancelled_count === 0 && Array.isArray(r.lines[9].query_ids) &&
        r.lines[9].query_id === undefined && r.lines[9].candidates === undefined,
        'symbol-cancel all mismatch: ' + JSON.stringify(r.lines[9]))
  check(r.lines[10].ok === false && r.lines[10].code === 'not_found',
        'symbol-cancel unknown mismatch: ' + JSON.stringify(r.lines[10]))
  check(r.lines[11].ok === false && r.lines[11].type === 'cli_error' &&
        r.lines[11].code === 'cli_invalid_command' &&
        !JSON.stringify(r.lines[11]).includes('SECRET_QUERY_TOKEN_068'),
        'workspace-symbol position rejection/leak: ' + JSON.stringify(r.lines[11]))
  check(r.lines[12].ok === false && r.lines[12].type === 'cli_error' &&
        r.lines[12].code === 'cli_invalid_command' &&
        !JSON.stringify(r.lines[12]).includes('5'),
        'workspace-symbol type validation mismatch')
  check(r.lines[13].ok === false && r.lines[13].type === 'cli_error' &&
        r.lines[13].code === 'cli_invalid_command' &&
        !JSON.stringify(r.lines[13]).includes('SECRET_VALUE_068'),
        'symbol-at-point unknown-field validation mismatch')
  check(r.lines[14].ok === false && r.lines[14].type === 'cli_error' &&
        r.lines[14].code === 'cli_invalid_command',
        'definition field type validation mismatch')
  check(r.lines[2].seq === seq0 + 1 && r.lines[14].seq === seq0 + 1,
        'read-only symbol queries changed seq')
  check(r.status === 4, 'expected exit 4 for validation/service errors got ' + r.status)
  check(r.stderr === '', 'unexpected stderr: ' + r.stderr)
  // No query text / symbolic input appears in CLI stdout errors or stderr.
  const errText = r.lines.filter(l => l.ok === false).map(l => JSON.stringify(l)).join('\n')

  check(!errText.includes('SECRET_QUERY_TOKEN_068') &&
        !errText.includes('SECRET_VALUE_068') && !r.stderr.includes('SECRET_'),
        'CLI errors leaked input values')

  // Read-only denial for all symbol semantic commands.
  r = runCli(work, profile, [
    { op: 'hello' },
    { op: 'symbol-at-point' },
    { op: 'definition', symbol: 'foo', path: 'src/main.c' },
    { op: 'references', symbol: 'foo', path: 'src/main.c' },
    { op: 'workspace-symbol', query: 'foo' },
    { op: 'symbol-cancel' },
  ], [ '--role', 'read-only' ])
  check(r.lines.length === 6, 'read-only expected 6 lines got ' + r.lines.length)
  for (let i = 1; i < 6; i++) {
    check(r.lines[i].ok === false && r.lines[i].code === 'capability_denied' &&
          r.lines[i].role === 'read-only' && typeof r.lines[i].op === 'string',
          'read-only denial mismatch ' + i + ': ' + JSON.stringify(r.lines[i]))
  }
  check(r.lines[5].seq === 0 || r.lines[5].seq === r.lines[1].seq,
        'read-only symbol denial changed seq')
  check(r.status === 3, 'read-only exit want 3 got ' + r.status)
  check(!JSON.stringify(r).includes(tmp), 'output leaked absolute temp root')
  check(r.stderr === '', 'unexpected read-only stderr: ' + r.stderr)

  console.log('agent-cli symbols demo: PASS symbol-at-point/definition/references/workspace-symbol/cancel/role')
}
finally {
  Fs.rmSync(tmp, { recursive: true, force: true })
}
