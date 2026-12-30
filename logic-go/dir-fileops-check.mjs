#!/usr/bin/env node

// Dir metadata/link file operation check: workspace-confined chmod (octal and
// coreutils-style symbolic modes), touch (existing file/dir utimes), and link
// (confined relative symlink creation). Covers watcher baseline/status, stale
// base_seq no-op, read-only denial, path/symlink escapes, invalid/control
// inputs, no state/seq bump on errors, and no capability-token/secret leaks.

import { spawn } from './test-spawn.mjs'
import Fs from 'node:fs'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'
import { ContextSession } from '../agent-cli/context-session.mjs'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))

function fail(message) {
  throw new Error(message)
}

function check(cond, message) {
  if (!cond)
    fail(message)
}

function sleep(ms) {
  return new Promise(resolve => setTimeout(resolve, ms))
}

function raceTimeout(promise, ms, onTimeout) {
  let timer
  const deadline = new Promise((resolve, reject) => {
    timer = setTimeout(() => {
      if (typeof onTimeout == 'function') {
        try {
          onTimeout()
        }
        catch (err) {
          reject(err)
        }
      }
      else {
        resolve(onTimeout)
      }
    }, ms)
  })
  return Promise.race([ promise, deadline ]).finally(() => clearTimeout(timer))
}

async function waitForFile(path, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs

  for (;;) {
    if (Fs.existsSync(path))
      return
    if (Date.now() >= deadline)
      fail('timed out waiting for ' + path)
    await sleep(10)
  }
}

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-fileops-' + name + '-'))
}

function listingOf(r, viewID) {
  const v = r.view && r.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing in view ' + viewID)
  return v.listing
}

function rowIndexOf(r, viewID, name) {
  const v = r.view && r.view.views.find(x => x.id === viewID)

  check(v && Array.isArray(v.rows), 'missing rows in view ' + viewID)
  return v.rows.findIndex(row => row.cells && row.cells[0] && row.cells[0].text === name)
}

function helloReq(role, id = 'h') {
  return { v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1, role }
}

function writeTree(work, outside) {
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.mkdirSync(outside, { recursive: true })
  Fs.writeFileSync(Path.join(work, 'a.txt'), 'alpha\n', 'utf8')
  Fs.chmodSync(Path.join(work, 'a.txt'), 0o644)
  Fs.writeFileSync(Path.join(work, 'b.txt'), 'bravo\n', 'utf8')
  Fs.chmodSync(Path.join(work, 'b.txt'), 0o600)
  Fs.writeFileSync(Path.join(work, 'sub', 'inner.txt'), 'inner\n', 'utf8')
  Fs.chmodSync(Path.join(work, 'sub'), 0o750)
  Fs.writeFileSync(Path.join(outside, 'secret.txt'), 'OUTSIDE_SECRET_FILEOPS\n', 'utf8')
  Fs.chmodSync(Path.join(outside, 'secret.txt'), 0o600)
  const links = {
    'escape-file': Path.join(outside, 'secret.txt'),
    'escape-dir': outside,
    'dangle': 'escape-dir/new.txt',
    'chain': 'dangle',
    'loop': 'loop',
    'in-file': 'a.txt',
    'in-dirlink': 'sub',
  }

  for (const [ name, target ] of Object.entries(links)) {
    const full = Path.join(work, name)

    Fs.rmSync(full, { force: true })
    Fs.symlinkSync(target, full)
  }
}

function snapshotTree(root) {
  const out = []

  function walk(rel) {
    const full = rel === '' ? root : Path.join(root, rel)
    const entries = Fs.readdirSync(full, { withFileTypes: true }).sort((a, b) =>
      a.name < b.name ? -1 : a.name > b.name ? 1 : 0)

    for (const e of entries) {
      const r = rel === '' ? e.name : rel + '/' + e.name
      const p = Path.join(root, r)
      const st = Fs.lstatSync(p)

      if (st.isSymbolicLink())
        out.push(r + '|l|' + Fs.readlinkSync(p))
      else if (st.isDirectory()) {
        out.push(r + '|d|' + (st.mode & 0o7777).toString(8))
        walk(r)
      }
      else if (st.isFile())
        out.push(r + '|f|' + (st.mode & 0o7777).toString(8) + '|' +
                 JSON.stringify(Fs.readFileSync(p, 'utf8')))
      else
        out.push(r + '|o|' + (st.mode & 0o7777).toString(8))
    }
  }
  walk('')
  return out.join('\n')
}

async function waitEvent(session, pred, description, timeoutMs = 5000) {
  const existing = session.events.find(pred)

  if (existing)
    return existing
  return new Promise((resolve, reject) => {
    let off = null
    const timer = setTimeout(() => {
      if (off)
        off()
      reject(new Error('timeout waiting for ' + description))
    }, timeoutMs)

    off = session.onEvent(ev => {
      if (pred(ev)) {
        clearTimeout(timer)
        off()
        resolve(ev)
      }
    })
  })
}

async function testStdioOps(root) {
  const work = Path.join(root, 'work')
  const outside = Path.join(root, 'outside')

  writeTree(work, outside)
  const session = new ContextSession({
    bin: binary,
    cwd: work,
    args: [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--role', 'command', '--dir-watch-interval', '50',
    ],
  })

  try {
    const hello = await session.request(helloReq('command'))

    check(hello.ok === true, 'hello failed: ' + JSON.stringify(hello).slice(0, 300))
    let r = await session.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.' })

    check(r.ok === true && r.view_id, 'open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let seq = r.seq
    r = await session.request({ v: 1, id: 'st0', op: 'lifecycle', action: 'status' })
    check(r.ok === true && r.dir_watch && r.dir_watch.enabled === true &&
          r.dir_watch.watched === 1, 'status dir_watch mismatch: ' + JSON.stringify(r.dir_watch))
    r = await session.request({ v: 1, id: 's0', op: 'state' })
    const state0 = r.state
    const frame0 = r.frame
    r = await session.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })

    check(r.ok === true && r.subscriber, 'subscribe failed')
    const secretToken = 'DIR_FILEOPS_FAKE_SECRET_TOKEN_7b2c'
    const expectErr = async (id, fields, code) => {
      const beforeSeq = seq
      const res = await session.request({ v: 1, id, op: 'dir', ...fields, base_seq: seq })

      check(res.ok === false && res.code === code,
            id + ' want code ' + code + ' got ' + JSON.stringify(res).slice(0, 300))
      check(res.seq === beforeSeq, id + ' error bumped seq')
    }

    // chmod octal + symbolic + in-workspace symlink target.
    r = await session.request({ v: 1, id: 'chmod-oct', op: 'dir', action: 'chmod',
                                path: 'a.txt', mode: '0600', base_seq: seq })
    check(r.ok === true && r.target === 'a.txt' && r.mode === '0600' &&
          r.seq === seq + 1 && (Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777) === 0o600 &&
          listingOf(r, dirID).selection && listingOf(r, dirID).selection.path === 'a.txt',
          'chmod octal mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    await waitEvent(session, e => e.seq === seq, 'chmod publish event')
    r = await session.request({ v: 1, id: 'chmod-sym', op: 'dir', action: 'chmod',
                                path: 'a.txt', mode: 'u+x,g-w,o-r', base_seq: seq })
    check(r.ok === true && r.mode === '0700' &&
          (Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777) === 0o700,
          'chmod symbolic mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'chmod-dir', op: 'dir', action: 'chmod',
                                path: 'sub', mode: '0750', base_seq: seq })
    check(r.ok === true && r.mode === '0750' &&
          (Fs.statSync(Path.join(work, 'sub')).mode & 0o777) === 0o750,
          'chmod dir mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'chmod-link', op: 'dir', action: 'chmod',
                                path: 'in-file', mode: '0640', base_seq: seq })
    check(r.ok === true && r.mode === '0640' &&
          (Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777) === 0o640 &&
          Fs.lstatSync(Path.join(work, 'in-file')).isSymbolicLink(),
          'chmod in-workspace symlink mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // touch existing file, directory, and in-workspace symlink target.
    const oldTimes = new Date(Date.now() - 2 * 3600 * 1000)

    Fs.utimesSync(Path.join(work, 'a.txt'), oldTimes, oldTimes)
    const contentBefore = Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8')
    const modeBefore = Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777

    r = await session.request({ v: 1, id: 'touch', op: 'dir', action: 'touch',
                                path: 'a.txt', base_seq: seq })
    check(r.ok === true && r.target === 'a.txt' && r.seq === seq + 1 &&
          Fs.statSync(Path.join(work, 'a.txt')).mtimeMs > Date.now() - 60000 &&
          Fs.readFileSync(Path.join(work, 'a.txt'), 'utf8') === contentBefore &&
          (Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777) === modeBefore,
          'touch mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    Fs.utimesSync(Path.join(work, 'sub'), oldTimes, oldTimes)
    r = await session.request({ v: 1, id: 'touch-dir', op: 'dir', action: 'touch',
                                path: 'sub', base_seq: seq })
    check(r.ok === true && Fs.statSync(Path.join(work, 'sub')).mtimeMs > Date.now() - 60000,
          'touch dir mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    Fs.utimesSync(Path.join(work, 'a.txt'), oldTimes, oldTimes)
    r = await session.request({ v: 1, id: 'touch-link', op: 'dir', action: 'touch',
                                path: 'in-file', base_seq: seq })
    check(r.ok === true && Fs.statSync(Path.join(work, 'a.txt')).mtimeMs > Date.now() - 60000,
          'touch symlink target mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // link creation (simple, nested relative target, from/to alias, selected target,
    // and confined dangling target).
    r = await session.request({ v: 1, id: 'link', op: 'dir', action: 'link',
                                target: 'a.txt', to: 'linked.txt', base_seq: seq })
    check(r.ok === true && r.target === 'linked.txt' && r.link_target === 'a.txt' &&
          r.seq === seq + 1 && Fs.lstatSync(Path.join(work, 'linked.txt')).isSymbolicLink() &&
          Fs.readlinkSync(Path.join(work, 'linked.txt')) === 'a.txt' &&
          Fs.readFileSync(Path.join(work, 'linked.txt'), 'utf8') === contentBefore,
          'link mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'link-nested', op: 'dir', action: 'link',
                                target: 'a.txt', to: 'sub/alink.txt', base_seq: seq })
    check(r.ok === true && Fs.readlinkSync(Path.join(work, 'sub', 'alink.txt')) === '../a.txt' &&
          Fs.readFileSync(Path.join(work, 'sub', 'alink.txt'), 'utf8') === contentBefore,
          'nested link mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'link-alias', op: 'dir', action: 'link',
                                from: 'a.txt', to: 'alias.txt', base_seq: seq })
    check(r.ok === true && r.link_target === 'a.txt' &&
          Fs.readlinkSync(Path.join(work, 'alias.txt')) === 'a.txt',
          'from/to link mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'link-dangle-ok', op: 'dir', action: 'link',
                                target: 'missing-target.txt', to: 'dangling.txt', base_seq: seq })
    check(r.ok === true && Fs.lstatSync(Path.join(work, 'dangling.txt')).isSymbolicLink() &&
          Fs.readlinkSync(Path.join(work, 'dangling.txt')) === 'missing-target.txt' &&
          Fs.existsSync(Path.join(work, 'dangling.txt')) === false,
          'confined dangling link mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'view-sel', op: 'view' })
    const bidx = rowIndexOf(r, dirID, 'b.txt')

    check(bidx >= 0, 'b.txt row missing')
    r = await session.request({ v: 1, id: 'sel-b', op: 'dir', action: 'select',
                                index: bidx, base_seq: seq })
    check(r.ok === true, 'select b.txt failed')
    seq = r.seq
    r = await session.request({ v: 1, id: 'link-selected', op: 'dir', action: 'link',
                                path: 'from-selected.txt', base_seq: seq })
    check(r.ok === true && r.link_target === 'b.txt' &&
          Fs.readlinkSync(Path.join(work, 'from-selected.txt')) === 'b.txt',
          'selected link mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq

    // Error paths: mode/path validation, OS-denied/missing inputs, control
    // values, and stale base_seq; OS-permitted outside paths are attempted.
    await expectErr('chmod-bad-mode', { action: 'chmod', path: 'a.txt', mode: 'u+q' }, 'invalid_request')
    await expectErr('chmod-bad-octal', { action: 'chmod', path: 'a.txt', mode: '088' }, 'invalid_request')
    await expectErr('chmod-ctrl-mode', { action: 'chmod', path: 'a.txt',
                                         mode: 'u+x,' + secretToken + '\u0000' }, 'invalid_request')
    await expectErr('chmod-missing-mode', { action: 'chmod', path: 'a.txt' }, 'invalid_request')
    await expectErr('chmod-missing-path', { action: 'chmod', path: 'missing.txt', mode: '0777' }, 'not_found')
    await expectErr('chmod-dangle', { action: 'chmod', path: 'dangle', mode: '0777' }, 'not_found')
    await expectErr('chmod-loop', { action: 'chmod', path: 'loop', mode: '0777' }, 'event_failed')
    await expectErr('chmod-root', { action: 'chmod', path: '.', mode: '0777' }, 'invalid_path')
    await expectErr('touch-missing', { action: 'touch', path: 'missing.txt' }, 'not_found')
    await expectErr('touch-dangle', { action: 'touch', path: 'dangle' }, 'not_found')
    await expectErr('touch-loop', { action: 'touch', path: 'loop' }, 'event_failed')
    await expectErr('touch-ctrl', { action: 'touch', path: 'bad\u0000' + secretToken }, 'invalid_path')
    await expectErr('touch-root', { action: 'touch', path: '.' }, 'invalid_path')
    await expectErr('link-exists', { action: 'link', target: 'a.txt', to: 'b.txt' }, 'already_exists')
    await expectErr('link-self', { action: 'link', target: 'a.txt', to: 'a.txt' }, 'already_exists')
    await expectErr('link-exists-dangling', { action: 'link', target: 'a.txt', to: 'dangling.txt' }, 'already_exists')
    await expectErr('link-dest-dangle', { action: 'link', target: 'a.txt', to: 'dangle' }, 'already_exists')
    await expectErr('link-dest-ctrl', { action: 'link', target: 'a.txt', to: 'bad\n' + secretToken }, 'invalid_path')
    await expectErr('link-dest-missing-parent', { action: 'link', target: 'a.txt', to: 'nodir/x10.txt' }, 'not_found')
    await expectErr('link-target-missing-parent', { action: 'link', target: 'nodir/target', to: 'x11.txt' }, 'not_found')
    await expectErr('link-no-dest', { action: 'link', target: 'a.txt' }, 'invalid_request')
    await expectErr('link-empty-dest', { action: 'link', path: '' }, 'invalid_request')

    const expectOk = async (id, fields) => {
      const before = seq
      const res = await session.request({ v: 1, id, op: 'dir', ...fields, base_seq: seq })

      check(res.ok === true && res.seq === before + 1,
            id + ' failed: ' + JSON.stringify(res).slice(0, 300))
      seq = res.seq
      return res
    }

    // Positive outside-workspace path attempts for chmod/touch/link.
    const oldOutsideTimes = new Date(Date.now() - 2 * 3600 * 1000)
    Fs.utimesSync(Path.join(outside, 'secret.txt'), oldOutsideTimes, oldOutsideTimes)
    for (const [ id, path ] of [
      [ 'chmod-escape-file', 'escape-file' ],
      [ 'chmod-escape-dir', 'escape-dir/secret.txt' ],
      [ 'chmod-traversal', '../outside/secret.txt' ],
      [ 'chmod-absolute', Path.join(outside, 'secret.txt') ],
    ]) {
      r = await expectOk(id, { action: 'chmod', path, mode: '0755' })
      check(r.mode === '0755', id + ' mode mismatch: ' + JSON.stringify(r))
    }
    check((Fs.statSync(Path.join(outside, 'secret.txt')).mode & 0o777) === 0o755,
          'chmod outside target mode not updated')
    for (const [ id, path ] of [
      [ 'touch-escape', 'escape-file' ],
      [ 'touch-escape-dir', 'escape-dir/secret.txt' ],
      [ 'touch-traversal', '../outside/secret.txt' ],
      [ 'touch-absolute', Path.join(outside, 'secret.txt') ],
    ])
      await expectOk(id, { action: 'touch', path })
    check(Fs.statSync(Path.join(outside, 'secret.txt')).mtimeMs > Date.now() - 60000,
          'touch outside target mtime not updated')
    for (const [ id, target, to, expectedDest ] of [
      [ 'link-target-escape', 'escape-file', 'x1.txt', Path.join(work, 'x1.txt') ],
      [ 'link-target-escape-dir', 'escape-dir/secret.txt', 'x2.txt',
        Path.join(outside, 'x2.txt') ],
      [ 'link-target-dangle', 'dangle', 'x3.txt', Path.join(work, 'x3.txt') ],
      [ 'link-target-loop', 'loop', 'x4.txt', Path.join(work, 'x4.txt') ],
      [ 'link-target-traversal', '../outside/secret.txt', 'x5.txt',
        Path.join(outside, 'x5.txt') ],
      [ 'link-target-absolute', Path.join(outside, 'secret.txt'), 'x6.txt',
        Path.join(outside, 'x6.txt') ],
    ]) {
      r = await expectOk(id, { action: 'link', target, to })
      check(Fs.lstatSync(expectedDest).isSymbolicLink(),
            id + ' symlink missing: ' + JSON.stringify(r))
    }
    check(Fs.readFileSync(Path.join(outside, 'x5.txt'), 'utf8') === 'OUTSIDE_SECRET_FILEOPS\n' &&
          Fs.readFileSync(Path.join(outside, 'x6.txt'), 'utf8') === 'OUTSIDE_SECRET_FILEOPS\n',
          'outside-target symlink content mismatch')
    for (const [ id, to ] of [
      [ 'link-dest-escape', 'escape-dir/x7.txt' ],
      [ 'link-dest-traversal', '../outside/x8.txt' ],
      [ 'link-dest-absolute', Path.join(outside, 'x9.txt') ],
    ]) {
      r = await expectOk(id, { action: 'link', target: 'a.txt', to })
      const dest = to.startsWith('/') ? to : to.startsWith('../')
        ? Path.join(outside, Path.basename(to))
        : (to.startsWith('escape-dir/') ? Path.join(outside, Path.basename(to)) : Path.join(work, to))

      check(Fs.lstatSync(dest).isSymbolicLink(),
            id + ' outside destination symlink missing')
      if (id === 'link-dest-escape')
        check(Fs.readlinkSync(dest) === '../a.txt',
              id + ' lexical relative destination target mismatch: ' +
              JSON.stringify(Fs.readlinkSync(dest)))
      else
        check(Fs.readFileSync(dest, 'utf8') === 'alpha\n',
              id + ' outside destination link mismatch')
    }

    const beforeStaleSeq = seq
    const beforeMode = Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777
    const beforeMtime = Fs.statSync(Path.join(work, 'a.txt')).mtimeMs
    r = await session.request({ v: 1, id: 'stale-chmod', op: 'dir', action: 'chmod',
                                path: 'a.txt', mode: '0777', base_seq: seq - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === beforeStaleSeq &&
          (Fs.statSync(Path.join(work, 'a.txt')).mode & 0o777) === beforeMode,
          'stale chmod mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await session.request({ v: 1, id: 'stale-touch', op: 'dir', action: 'touch',
                                path: 'a.txt', base_seq: seq - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === beforeStaleSeq &&
          Fs.statSync(Path.join(work, 'a.txt')).mtimeMs === beforeMtime,
          'stale touch mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await session.request({ v: 1, id: 'stale-link', op: 'dir', action: 'link',
                                target: 'a.txt', to: 'stale-link.txt', base_seq: seq - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === beforeStaleSeq &&
          Fs.existsSync(Path.join(work, 'stale-link.txt')) === false,
          'stale link mismatch: ' + JSON.stringify(r).slice(0, 300))

    // Outside target reflects the attempted chmod/touch; content/token not echoed.
    check((Fs.statSync(Path.join(outside, 'secret.txt')).mode & 0o777) === 0o755 &&
          Fs.readFileSync(Path.join(outside, 'secret.txt'), 'utf8') === 'OUTSIDE_SECRET_FILEOPS\n',
          'outside secret changed')
    const allRaw = session.events.map(e => JSON.stringify(e)).join('\n') + '\n' +
                   session.stderr + '\n' + JSON.stringify(hello)
    check(!allRaw.includes(secretToken), 'secret token echoed in events/hello')
    check(!allRaw.includes('OUTSIDE_SECRET_FILEOPS'), 'outside secret content leaked')

    // Watcher stays quiet after the action's own refresh baseline; status remains.
    await waitEvent(session, e => e.seq === seq, 'last action event')
    const quietEvents = session.events.length

    await sleep(260)
    r = await session.request({ v: 1, id: 'quiet-view', op: 'view' })
    check(r.seq === seq && session.events.length === quietEvents,
          'watcher emitted a duplicate event after action refresh: seq=' + r.seq +
          ' want=' + seq + ' events=' + session.events.length + ' want=' + quietEvents)
    r = await session.request({ v: 1, id: 'st1', op: 'lifecycle', action: 'status' })
    check(r.ok === true && r.dir_watch.watched === 1 && r.dir_watch.enabled === true,
          'watcher status changed after ops: ' + JSON.stringify(r.dir_watch))
    r = await session.request({ v: 1, id: 's1', op: 'state' })
    check(r.state === state0 && r.frame === frame0 && r.seq === seq,
          'canonical state/frame/seq changed by dir file ops')

    // Error responses never echo the secret sentinel/token.
    const maybe = await session.request({ v: 1, id: 'echo-probe', op: 'dir', action: 'chmod',
                                          path: 'a.txt', mode: 'u+x,' + secretToken + '\u0000',
                                          base_seq: seq })
    check(maybe.ok === false && !JSON.stringify(maybe).includes(secretToken),
          'error response echoed secret sentinel: ' + JSON.stringify(maybe))
  }
  finally {
    await session.close()
  }

  // Read-only role denial, no mutation/seq bump.
  const beforeWork = snapshotTree(work)
  const beforeOutside = snapshotTree(outside)
  const ro = new ContextSession({
    bin: binary,
    cwd: work,
    args: [
      '--protocol', 'stdio', '--protocol-version', '1',
      '--role', 'read-only', '--dir-watch-interval', '0',
    ],
  })

  try {
    let r = await ro.request(helloReq('read-only'))

    check(r.ok === true, 'read-only hello failed')
    const seq0 = r.seq
    for (const [ id, fields ] of [
      [ 'ro-chmod', { action: 'chmod', path: 'a.txt', mode: '0777' } ],
      [ 'ro-touch', { action: 'touch', path: 'a.txt' } ],
      [ 'ro-link', { action: 'link', target: 'a.txt', to: 'ro-link.txt' } ],
    ]) {
      r = await ro.request({ v: 1, id, op: 'dir', ...fields })
      check(r.ok === false && r.code === 'capability_denied' && r.seq === seq0,
            id + ' read-only denial mismatch: ' + JSON.stringify(r).slice(0, 300))
    }
    check(snapshotTree(work) === beforeWork && snapshotTree(outside) === beforeOutside,
          'read-only denial mutated tree')
  }
  finally {
    await ro.close()
  }
  console.log('dir-fileops-check: PASS stdio chmod/touch/link/watcher/errors/stale/read-only')
}

async function spawnSocketService(root, name) {
  const runtime = Path.join(root, 'rt-' + name)
  const work = Path.join(root, 'work-sock-' + name)
  const outside = Path.join(root, 'outside-sock-' + name)

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  writeTree(work, outside)
  const child = spawn(binary, [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', 'ctx-dir-fileops-sock', '--role', 'command',
    '--dir-watch-interval', '0',
  ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stderr = ''

  child.stderr.setEncoding('utf8')
  child.stderr.on('data', c => { stderr += c })
  const exitPromise = new Promise(resolve => {
    child.on('close', (code, signal) => resolve({ code, signal }))
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  return { runtime, work, outside, child, socketPath, tokenPath, token,
           stderr: () => stderr, exitPromise }
}

async function testSocketToken(root) {
  const ctx = await spawnSocketService(root, 'tok')
  const responses = []
  const events = []
  const session = new ContextSession({ socket: ctx.socketPath, token: ctx.token })
  let exitInfo = null

  try {
    await session.ready()
    const hello = await session.request(
      { id: 'h', op: 'hello', protocol: 'trich-context', protocol_version: 1,
        role: 'command', token: ctx.token })

    responses.push(hello)
    check(hello.ok === true, 'socket hello failed: ' + JSON.stringify(hello).slice(0, 300))
    const seq0 = hello.seq
    const off = session.onEvent(ev => events.push(ev))
    let r = await session.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.', base_seq: seq0 })
    let linkRes = null

    responses.push(r)
    check(r.ok === true && r.view_id, 'socket open-dir failed')
    const dirID = r.view_id
    let seq = r.seq
    r = await session.request({ v: 1, id: 'c', op: 'dir', action: 'chmod',
                                path: 'a.txt', mode: '0640', base_seq: seq })
    responses.push(r)
    check(r.ok === true && r.mode === '0640' && r.seq === seq + 1,
          'socket chmod failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 't', op: 'dir', action: 'touch',
                                path: 'a.txt', base_seq: seq })
    responses.push(r)
    check(r.ok === true && r.seq === seq + 1, 'socket touch failed')
    seq = r.seq
    r = await session.request({ v: 1, id: 'l', op: 'dir', action: 'link',
                                target: 'a.txt', to: 'sock-link.txt', base_seq: seq })
    responses.push(r)
    linkRes = r
    check(r.ok === true && r.link_target === 'a.txt' && r.seq === seq + 1,
          'socket link failed: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await session.request({ v: 1, id: 'ro-check', op: 'dir', action: 'chmod',
                                path: 'a.txt', mode: 'u+q', base_seq: seq })
    responses.push(r)
    check(r.ok === false && r.code === 'invalid_request' && r.seq === seq,
          'socket invalid mode mismatch')
    r = await session.request({ v: 1, id: 'st', op: 'lifecycle', action: 'status' })
    responses.push(r)
    check(r.ok === true, 'socket status failed')
    const all = JSON.stringify(responses) + JSON.stringify(events) + '\n' + ctx.stderr()

    check(!all.includes(ctx.token), 'capability token leaked in socket output/events')
    check(!all.includes('OUTSIDE_SECRET_FILEOPS'), 'outside secret leaked in socket output')
    check(linkRes && listingOf(linkRes, dirID).entries.some(e => e.name === 'sock-link.txt'),
          'socket link not listed')
    {
      const le = listingOf(linkRes, dirID).entries.find(e => e.name === 'sock-link.txt')

      check(le && le.link_target === 'a.txt' && le.link_broken !== true &&
            (le.mode & 0o170000) === 0o120000,
            'socket link metadata mismatch: ' + JSON.stringify(le))
    }
    r = await session.request({ v: 1, id: 'q', op: 'quit' })
    responses.push(r)
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    exitInfo = await raceTimeout(ctx.exitPromise, 5000, () => fail('timeout waiting for socket service exit'))
    check(exitInfo.code === 0, 'socket exit want 0 got ' + JSON.stringify(exitInfo))
    check(!Fs.existsSync(ctx.socketPath) && !Fs.existsSync(ctx.tokenPath),
          'socket cleanup left socket/token behind')
    off()
  }
  catch (err) {
    if (!exitInfo)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-fileops-check: PASS socket chmod/touch/link/token-leak/cleanup')
}

async function main() {
  const root = tempRoot('all')

  try {
    await testStdioOps(root)
    await testSocketToken(root)
    console.log('dir-fileops-check: PASS all')
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
}

main().catch(err => {
  console.error('dir-fileops-check: FAIL ' + (err && err.stack || err))
  Process.exit(1)
})
