#!/usr/bin/env node

// Deterministic M8/S2 container mount privacy audit check.
// Covers per-buffer container command/manifest generation, selected extras
// with value:0/ro semantics, read-only auth.json + permission denies, invalid
// extra/mount config entries, symlink/hardlink/mode/binary rejection, and
// secret non-leak without requiring Docker/Podman.

import { spawnSync } from 'node:child_process'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'
import * as Oc from '../bin/trich-opencode.mjs'
import * as Mounts from '../bin/trich-mounts.mjs'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binDir = Path.resolve(logicDir, '..', 'bin')
const OC_BIN = Path.join(binDir, 'trich-opencode.mjs')
const MOUNTS_BIN = Path.join(binDir, 'trich-mounts.mjs')
const SECRET = 'CONTAINER_AUDIT_SECRET_4d9e'
const AUTH_CONTAINER_PATH = '/home/matt/.local/share/opencode/auth.json'

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function runCli(script, args) {
  return spawnSync(Process.execPath, [ script, ...args ], {
    encoding: 'utf8',
    timeout: 15000,
  })
}

function main() {
  const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
  const root = Fs.mkdtempSync(Path.join(tmpBase, 'trich-mount-audit-'))
  const home = Path.join(root, 'home')
  const work = Path.join(root, 'work')
  const data = Path.join(root, 'data')
  const wt = Path.join(root, 'worktree')
  const rt = Path.join(root, 'runtime')
  const auth = Path.join(home, '.local', 'share', 'opencode', 'auth.json')
  const extraOn = Path.join(home, 'src', 'extra-on')
  const extraOff = Path.join(home, 'src', 'extra-off')
  const extraRo = Path.join(home, 'src', 'extra-ro')
  const extraStr = Path.join(home, 'src', 'extra-str')
  const builtinRo = Path.join(home, 'src', 'opencode')

  try {
    for (const d of [ work, data, wt, extraOn, extraOff, extraRo, extraStr,
      builtinRo, Path.dirname(auth) ])
      Fs.mkdirSync(d, { recursive: true })
    Fs.writeFileSync(auth, JSON.stringify({
      test: { type: 'api', key: 'sk-' + SECRET },
      oauth: { type: 'oauth', access: 'oauth-' + SECRET },
    }) + '\n', { mode: 0o600 })

    const profileFile = Path.join(root, 'profile-mounts.json')
    const profileJson = [
      '~/src/extra-str',
      { path: '~/src/extra-off', value: 0 },
      { path: '~/src/extra-on', ro: 1, value: 1 },
      { path: '~/src/extra-ro', ro: true, value: 0 },
    ]
    Fs.writeFileSync(profileFile, JSON.stringify(profileJson) + '\n', { mode: 0o600 })
    Fs.chmodSync(profileFile, 0o600)

    const baseArgs = [
      '--buffer-id', 'buf-a', '--workspace-id', 'ws-a',
      '--runtime', rt, '--work', work, '--home', home,
      '--worktree-dir', wt, '--data-dir', data, '--auth-path', auth,
      '--extra-json', profileFile,
    ]
    const optsA = Oc.parseContainerArgs(baseArgs, 'ensure')

    check(optsA.added.length === 4, 'profile extra entries not parsed: ' +
      JSON.stringify(optsA.added))
    check(optsA.added[0] === '~/src/extra-str', 'string extra shape changed')
    check(optsA.added[1].value === 0 && optsA.added[1].ro === undefined,
      'value:0 not preserved: ' + JSON.stringify(optsA.added[1]))
    check(optsA.added[2].ro === 1 && optsA.added[2].value === 1,
      'ro/value normalization mismatch: ' + JSON.stringify(optsA.added[2]))
    check(optsA.added[3].ro === 1 && optsA.added[3].value === 0,
      'value:0/ro object mismatch: ' + JSON.stringify(optsA.added[3]))

    const selection = Oc.selectExtraMounts({
      home,
      work,
      added: optsA.added,
      selected: null,
    })
    const selectedPaths = selection.selected.map(m => m.path)

    check(selectedPaths.includes(extraStr), 'default extra string missing')
    check(selectedPaths.includes(extraOn), 'default extra on missing')
    check(selectedPaths.includes(extraOff) === false, 'value:0 extra mounted by default')
    check(selectedPaths.includes(extraRo) === false, 'value:0 ro extra mounted by default')
    const selOn = selection.selected.find(m => m.path === extraOn)
    check(selOn && selOn.ro === 1, 'ro extra lost ro flag')

    const config = Oc.buildBufferConfig({
      work,
      worktreeDir: wt,
      home,
      selectedMounts: selection.ordered,
    })
    const args = Oc.buildBufferRunArgs({
      name: Oc.expectedBufferContainerName(rt, 'ctx-audit', 'buf-a'),
      port: null,
      rhash: 'rhash-audit',
      context: 'ctx-audit',
      work,
      worktreeDir: wt,
      dataDir: data,
      authPath: auth,
      home,
      bufferId: 'buf-a',
      workspaceId: 'ws-a',
      selectedMounts: selection.ordered,
      config,
      tz: 'UTC',
      opencodeBin: null,
      image: 'opencode-bred',
    })
    const volumes = []

    for (let i = 0; i < args.length - 1; i++) {
      if (args[i] === '-v')
        volumes.push(args[i + 1])
    }
    check(volumes.includes(work + ':' + work), 'workspace rw mount missing')
    check(volumes.includes(extraOn + ':' + extraOn + ':ro'), 'selected ro extra mount missing')
    check(volumes.includes(extraStr + ':' + extraStr),
      'default string extra mount missing')
    check(volumes.some(v => v.startsWith(extraOff + ':') ||
      v.startsWith(extraRo + ':')) === false,
      'value:0 or unselected extra leaked into volumes: ' + volumes.join(','))
    check(volumes.includes(auth + ':' + AUTH_CONTAINER_PATH + ':ro'),
      'auth.json not mounted read-only at container auth path')
    check(volumes.some(v => v.startsWith(home + ':')) === false,
      'host home mounted into container: ' + volumes.join(','))
    check(volumes.every(v => v.split(':').length <= 3 &&
      (v.split(':').length === 2 || v.endsWith(':ro'))), 'ambiguous volume arg')
    check(config.permission.read[AUTH_CONTAINER_PATH] === 'deny',
      'auth read deny missing')
    check(config.permission.edit[AUTH_CONTAINER_PATH] === 'deny',
      'auth edit deny missing')
    for (const cmd of [ 'docker *', 'podman *', 'docker-compose *', 'nerdctl *' ])
      check(config.permission.bash[cmd] === 'deny', 'bash deny missing ' + cmd)
    const refPaths = Object.values(config.references).map(r => r.path)
    check(refPaths.includes(extraOn) && refPaths.includes(work) && refPaths.includes(wt),
      'selected references missing')
    check(refPaths.includes(extraOff) === false && refPaths.includes(extraRo) === false,
      'value:0 reference leaked into config')

    const joinedArgs = args.join('\n')
    const joinedConfig = JSON.stringify(config)
    check(joinedArgs.includes('OPENCODE_PASSWORD') === true, 'password env flag missing')
    check(joinedArgs.includes(SECRET) === false && joinedConfig.includes(SECRET) === false,
      'auth secret leaked into container argv/config')
    check(joinedArgs.split('\n').includes('-e') === true, 'env flag missing')
    const pwFlagIndex = args.findIndex((a, i) => a === '-e' && args[i + 1] === 'OPENCODE_PASSWORD')
    check(pwFlagIndex >= 0, 'OPENCODE_PASSWORD must be passed without a value')
    check(args.includes('trich.buffer=buf-a') && args.includes('trich.workspace=ws-a'),
      'per-buffer labels missing')
    check(args.indexOf('--memory') >= 0 && args[args.indexOf('--memory') + 1] === '8g' &&
      args.indexOf('--memory-swap') >= 0 && args[args.indexOf('--memory-swap') + 1] === '8g' &&
      args.indexOf('--pids-limit') >= 0 && args[args.indexOf('--pids-limit') + 1] === '4096',
      'container resource limits missing')

    const nameA = Oc.expectedBufferContainerName(rt, 'ctx-audit', 'buf-a')
    const nameB = Oc.expectedBufferContainerName(rt, 'ctx-audit', 'buf-b')
    check(nameA !== nameB, 'two Code buffers share a container name')

    // Explicit selection may mount value:0 entries while preserving ro.
    const explicit = Oc.parseContainerArgs([
      '--buffer-id', 'buf-b', '--workspace-id', 'ws-b',
      '--runtime', rt, '--work', work, '--home', home,
      '--auth-path', auth, '--extra-json', profileFile,
      '--selected', JSON.stringify([ extraOff, extraRo ]),
    ], 'ensure')
    const explicitSel = Oc.selectExtraMounts({
      home,
      work,
      added: explicit.added,
      selected: explicit.selected,
    })
    check(explicitSel.selected.length === 2, 'explicit selection count mismatch')
    const expOff = explicitSel.selected.find(m => m.path === extraOff)
    const expRo = explicitSel.selected.find(m => m.path === extraRo)
    check(expOff && expOff.ro === 0 && expRo && expRo.ro === 1,
      'explicit selection lost ro/value:0 semantics')

    // Profile file format parity with trich-mounts resolver.
    const mCands = runCli(MOUNTS_BIN, [
      'candidates', '--work', work, '--home', home, '--extra-file', profileFile, '--json',
    ])
    check(mCands.status === 0, 'trich-mounts rejected profile file: ' + mCands.stderr)
    const oCands = runCli(OC_BIN, [
      'candidates', '--work', work, '--home', home, '--extra-json', profileFile, '--json',
    ])
    check(oCands.status === 0, 'trich-opencode rejected profile file: ' + oCands.stderr)
    const mj = JSON.parse(mCands.stdout)
    const oj = JSON.parse(oCands.stdout)
    const want = [
      [ extraStr, 0, 1, true ],
      [ extraOff, 0, 0, false ],
      [ extraOn, 1, 1, true ],
      [ extraRo, 1, 0, false ],
    ]
    for (const j of [ mj, oj ]) {
      for (const [ p, ro, value, selected ] of want) {
        const c = j.candidates.find(x => x.path === p)
        check(c && c.ro === ro && c.value === value,
          'candidate ro/value mismatch for ' + p + ': ' + JSON.stringify(c))
        check(j.defaultSelection.includes(p) === selected,
          'defaultSelection mismatch for ' + p)
      }
      const built = Mounts.candidateList(work, home, Fs.existsSync, explicit.added)
      check(built.find(c => c.path === extraRo)?.ro === 1,
        'trich-mounts pure resolver lost ro')
    }
    const mList = Mounts.mountList(work, data, auth,
      [ extraOff, extraRo ], home, Fs.existsSync, wt, explicit.added)
    const mAuth = mList.find(m => m.dest === Mounts.containerAuthPath())
    check(mAuth && mAuth.ro === 1 && mAuth.src === auth,
      'trich-mounts auth mount not read-only')

    // Invalid extra entries fail with exit 2 and never echo values/secrets.
    const badInline = [
      [ 'bad-ro', JSON.stringify([ { path: extraOn, ro: SECRET } ]) ],
      [ 'bad-value', JSON.stringify([ { path: extraOn, value: SECRET } ]) ],
      [ 'null-ro', JSON.stringify([ { path: extraOn, ro: null } ]) ],
      [ 'relative', JSON.stringify([ 'relative/' + SECRET ]) ],
      [ 'colon', JSON.stringify([ '/tmp/a:' + SECRET ]) ],
      [ 'root', JSON.stringify([ '/' ]) ],
      [ 'too-many', JSON.stringify(Array.from({ length: 257 }, (_, i) =>
        { return extraOn + '-' + i })) ],
    ]
    for (const [ label, json ] of badInline) {
      const r = runCli(OC_BIN, [
        'ensure', '--buffer-id', 'buf-bad', '--workspace-id', 'ws-bad',
        '--runtime', rt, '--work', work, '--home', home,
        '--auth-path', auth, '--extra', json,
      ])
      check(r.status === 2, label + ' exit=' + r.status + ' stderr=' + r.stderr)
      check(r.stdout === '', label + ' wrote stdout on error')
      check(r.stderr.includes(SECRET) === false, label + ' leaked secret in error')
      const mr = runCli(MOUNTS_BIN, [
        'candidates', '--work', work, '--home', home, '--extra-json', json, '--json',
      ])
      check(mr.status === 2, 'trich-mounts ' + label + ' exit=' + mr.status)
      check(mr.stderr.includes(SECRET) === false, 'trich-mounts ' + label + ' leaked secret')
    }

    // File input safety: symlink, hardlink, unsafe mode, binary, bad JSON.
    const validFile = Path.join(root, 'valid-extra.json')
    Fs.writeFileSync(validFile, JSON.stringify([ { path: extraOn, ro: 1, value: 0 } ]) + '\n',
      { mode: 0o600 })
    const symlink = Path.join(root, 'symlink-extra.json')
    Fs.symlinkSync(validFile, symlink)
    const hardlink = Path.join(root, 'hardlink-extra.json')
    Fs.linkSync(validFile, hardlink)
    const unsafe = Path.join(root, 'unsafe-extra.json')
    Fs.writeFileSync(unsafe, '[]\n', { mode: 0o600 })
    Fs.chmodSync(unsafe, 0o666)
    const binary = Path.join(root, 'binary-extra.json')
    Fs.writeFileSync(binary, Buffer.from([ 0x5b, 0x00, 0x5d ]), { mode: 0o600 })
    const badJson = Path.join(root, 'bad-json-extra.json')
    Fs.writeFileSync(badJson, '["' + SECRET, { mode: 0o600 })
    for (const [ label, file ] of [
      [ 'symlink', symlink ],
      [ 'hardlink', hardlink ],
      [ 'unsafe-mode', unsafe ],
      [ 'binary', binary ],
      [ 'bad-json', badJson ],
    ]) {
      const r = runCli(OC_BIN, [
        'ensure', '--buffer-id', 'buf-bad', '--workspace-id', 'ws-bad',
        '--runtime', rt, '--work', work, '--home', home,
        '--auth-path', auth, '--extra-json', file,
      ])
      check(r.status === 2, 'file ' + label + ' exit=' + r.status + ' stderr=' + r.stderr)
      check(r.stderr.includes(SECRET) === false, 'file ' + label + ' leaked secret')
    }

    console.log('container-mount-audit-check: PASS per-buffer mounts/auth/privacy/config/errors')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

try {
  main()
}
catch (err) {
  console.error('container-mount-audit-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exitCode = 1
}
