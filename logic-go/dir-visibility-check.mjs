#!/usr/bin/env node

// Dir hidden/backup visibility acceptance check (stdio + socket + agent-cli
// stdin): Electron-aligned defaults hide dotfiles and "~" backup names with
// entry-only rows (no synthetic ".." parent row), show-hidden/show-backups
// toggles and explicit show_hidden/show_backups request fields, listing/rows/
// cursor/selection/marks/reveal/sort/filter consistency, watcher filtering +
// hidden changes when enabled, restore save/load/validation roundtrip, role/
// stale/no-seq/no-mutation behavior, and token/secret non-leak. Node stdlib only.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[2] || Path.join(logicDir, '.build', 'trich-service'))
const agentCLI = Path.resolve(logicDir, '..', 'agent-cli', 'agent-cli.mjs')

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

function tempRoot(name) {
  const base = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()

  Fs.mkdirSync(base, { recursive: true })
  return Fs.mkdtempSync(Path.join(base, 'trich-dir-visibility-' + name + '-'))
}

function writeWork(work) {
  Fs.mkdirSync(Path.join(work, 'sub'), { recursive: true })
  Fs.mkdirSync(Path.join(work, '.hdir'), { recursive: true })
  const files = {
    'visible.txt': 'visible\n',
    'alpha.txt': 'alpha\n',
    '.hidden': 'VIS_HIDDEN_SECRET\n',
    'backup~': 'VIS_BACKUP_SECRET\n',
    '.both~': 'VIS_BOTH_SECRET\n',
    'sub/child.txt': 'child\n',
    'sub/.subhidden': 'sub hidden\n',
    'sub/backup2~': 'sub backup\n',
    '.hdir/secret.txt': 'hidden dir\n',
  }

  for (const [ name, text ] of Object.entries(files))
    Fs.writeFileSync(Path.join(work, name), text, 'utf8')
}

function viewListing(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v && v.listing, 'missing listing view ' + viewID + ': ' +
    JSON.stringify(response).slice(0, 300))
  return v.listing
}

function viewItem(response, viewID) {
  const v = response.view.views.find(x => x.id === viewID)

  check(v, 'missing view ' + viewID)
  return v
}

function entryNames(listing) {
  return listing.entries.map(e => e.name)
}

function hasEntry(listing, name) {
  return listing.entries.some(e => e.name === name)
}

function entry(listing, name) {
  const e = listing.entries.find(x => x.name === name)

  check(e, 'entry ' + name + ' missing from ' + entryNames(listing).join(','))
  return e
}

function rowNames(response, viewID) {
  return viewItem(response, viewID).rows.map(r => r.cells[0].text)
}

function assertListingRows(response, viewID, listing, label) {
  const rows = rowNames(response, viewID)
  const expectRows = listing.entries.map(e => e.name)

  check(rows.every(name => name !== '..'),
    label + ': synthesized parent row rows=' + rows.join(','))
  check(rows.length === expectRows.length,
    label + ': rows length ' + rows.length + ' want ' + expectRows.length +
    ' rows=' + rows.join(',') + ' entries=' + expectRows.join(','))
  check(rows.join(',') === expectRows.join(','),
    label + ': rows/entries mismatch rows=' + rows.join(',') +
    ' entries=' + expectRows.join(','))
}

function assertNoSecrets(raw, token, label) {
  const all = raw.join('\n')

  for (const secret of [ token, 'VIS_HIDDEN_SECRET', 'VIS_BACKUP_SECRET',
                         'VIS_BOTH_SECRET', 'VIS_BAD_VALUE' ]) {
    if (secret)
      check(all.includes(secret) == false, label + ': leaked ' + secret)
  }
}

class LineClient {
  constructor(streams) {
    this.lines = []
    this.events = []
    this.allRaw = []
    this.waiters = []
    this.buffer = ''
    this.fatal = null
    this.stderr = ''
    streams.stdout.setEncoding('utf8')
    streams.stdout.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.allRaw.push(raw)
        let value

        try {
          value = JSON.parse(raw)
        }
        catch {
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 200))
          this.wake()
          return
        }
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ item ] = this.lines.splice(idx, 1)

        this.waiters.splice(i, 1)
        i--
        w.resolve(item)
        continue
      }
      if (this.fatal && w.rejectFatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, description, timeoutMs = 5000, opts = {}) {
    const idx = this.lines.findIndex(w => pred(w.value))

    if (idx >= 0) {
      const [ item ] = this.lines.splice(idx, 1)

      return Promise.resolve(item)
    }
    return new Promise((resolve, reject) => {
      const w = {
        pred: l => pred(l.value),
        rejectFatal: opts.rejectFatal === true,
        resolve: item => { clearTimeout(timer); resolve(item) },
        reject: err => { clearTimeout(timer); reject(err) },
      }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + description))
      }, timeoutMs)

      this.waiters.push(w)
    })
  }

  send(obj) {
    this.sendRaw(JSON.stringify(obj) + '\n')
  }

  async request(obj, timeoutMs = 5000) {
    this.send(obj)
    const item = await this.waitFor(
      v => v && v.type === 'response' && v.id === obj.id,
      'response id=' + obj.id, timeoutMs, { rejectFatal: true })

    return item.value
  }

  async waitEvent(pred, description, timeoutMs = 5000) {
    const item = await this.waitFor(
      v => v && v.type === 'event' && pred(v),
      description || 'event', timeoutMs, { rejectFatal: true })

    return item.value
  }
}

class StdioClient extends LineClient {
  constructor(args) {
    const child = spawn(binary, args, { stdio: [ 'pipe', 'pipe', 'pipe' ] })

    super({ stdout: child.stdout })
    this.child = child
    child.stderr.setEncoding('utf8')
    child.stderr.on('data', c => { this.stderr += c })
    this.exitInfo = null
    this.exitPromise = new Promise(resolve => {
      child.on('close', (code, signal) => {
        this.exitInfo = { code, signal }
        resolve(this.exitInfo)
      })
    })
  }

  sendRaw(text) {
    if (this.child.stdin.destroyed)
      throw new Error('stdio already closed')
    this.child.stdin.write(text)
  }

  endStdin() {
    this.child.stdin.end()
  }

  async waitExit(timeoutMs = 5000) {
    if (this.exitInfo)
      return this.exitInfo
    let timer

    const r = await Promise.race([
      this.exitPromise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('stdio: timeout waiting for exit')), timeoutMs)
      }),
    ])

    clearTimeout(timer)
    return r
  }
}

class SocketClient extends LineClient {
  constructor(socketPath) {
    const socket = Net.createConnection({ path: socketPath })
    const holder = { setEncoding() {}, on() {} }

    super({ stdout: holder })
    this.socket = socket
    this.buffer = ''
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      this.buffer += chunk
      for (;;) {
        const nl = this.buffer.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buffer.slice(0, nl)

        this.buffer = this.buffer.slice(nl + 1)
        if (raw.trim() == '')
          continue
        this.allRaw.push(raw)
        const value = JSON.parse(raw)
        const item = { raw, value }

        this.lines.push(item)
        if (value && value.type === 'event')
          this.events.push(value)
        this.wake()
      }
    })
    this.socket.on('close', () => { this.wake() })
    this.socket.on('error', () => { this.wake() })
    this.connectPromise = new Promise((resolve, reject) => {
      socket.once('connect', resolve)
      socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
  }

  async connect() {
    await this.connectPromise
    return this
  }

  sendRaw(text) {
    this.socket.write(text)
  }

  destroy() {
    this.socket.destroy()
  }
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

function helloReq(role = 'command', id = 'h', extra = {}) {
  return { v: 1, id, op: 'hello', protocol: 'trich-context',
           protocol_version: 1, role, ...extra }
}

function stdioArgs(work, extra = []) {
  return [
    '--protocol', 'stdio', '--protocol-version', '1',
    '--work', work, '--role', 'command', '--dir-watch-interval', '0',
    ...extra,
  ]
}

async function testStdioVisibility(root) {
  const work = Path.join(root, 'stdio-work')
  const restorePath = Path.join(root, 'stdio-restore.json')
  const contextID = 'ctx-dir-vis-stdio'

  writeWork(work)
  const svc = new StdioClient(stdioArgs(work, [
    '--context-id', contextID, '--restore-file', restorePath,
  ]))

  try {
    let r = await svc.request(helloReq('command'))

    check(r.ok === true, 'stdio hello failed: ' + JSON.stringify(r).slice(0, 300))
    let seq = r.seq
    r = await svc.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.', base_seq: seq })
    check(r.ok === true, 'open-dir default failed: ' + JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let listing = viewListing(r, dirID)
    seq = r.seq
    check(listing.show_hidden === false && listing.show_backups === false,
      'default visibility flags mismatch: ' + JSON.stringify(listing))
    check(hasEntry(listing, '.hidden') == false &&
          hasEntry(listing, 'backup~') == false &&
          hasEntry(listing, '.both~') == false &&
          hasEntry(listing, '.hdir') == false &&
          hasEntry(listing, 'visible.txt') && hasEntry(listing, 'alpha.txt') &&
          hasEntry(listing, 'sub'),
          'default hidden/backup filter mismatch: ' + entryNames(listing).join(','))
    assertListingRows(r, dirID, listing, 'default')
    check(entry(listing, 'alpha.txt').hidden === false &&
          entry(listing, 'alpha.txt').backup === false,
          'visible entry flags mismatch')

    // Listings are entry-only and a synthetic parent row never appears.
    r = await svc.request({ v: 1, id: 'od-sub', op: 'open-dir', base: 'workspace', path: 'sub', base_seq: seq })
    check(r.ok === true, 'open-dir sub failed')
    const subID = r.view_id
    seq = r.seq
    listing = viewListing(r, subID)
    check(rowNames(r, subID).includes('child.txt') &&
          !rowNames(r, subID).includes('..') &&
          hasEntry(listing, '.subhidden') == false &&
          hasEntry(listing, 'backup2~') == false,
          'sub default listing/parent mismatch: ' + rowNames(r, subID).join(','))
    r = await svc.request({ v: 1, id: 'sub-hid', op: 'dir', view: subID,
                            action: 'show-hidden', base_seq: seq })
    check(r.ok === true && r.show_hidden === true && r.show_backups === false, 'sub show-hidden failed')
    seq = r.seq
    listing = viewListing(r, subID)
    check(rowNames(r, subID).includes('.subhidden') &&
          !rowNames(r, subID).includes('..') &&
          entry(listing, '.subhidden').hidden === true &&
          hasEntry(listing, 'backup2~') == false,
          'sub show-hidden mismatch: ' + entryNames(listing).join(','))
    r = await svc.request({ v: 1, id: 'sub-bak', op: 'dir', view: subID,
                            action: 'show-backups', base_seq: seq })
    check(r.ok === true && r.show_hidden === true && r.show_backups === true, 'sub show-backups failed')
    seq = r.seq
    listing = viewListing(r, subID)
    check(rowNames(r, subID).includes('backup2~') &&
          !rowNames(r, subID).includes('..') &&
          entry(listing, 'backup2~').backup === true,
          'sub show-backups mismatch')

    // Root show-hidden/show-backups toggles, explicit sets, flags, rows.
    r = await svc.request({ v: 1, id: 'hid-on', op: 'dir', view: dirID,
                            action: 'show-hidden', base_seq: seq })
    check(r.ok === true && r.show_hidden === true && r.show_backups === false, 'show-hidden failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(listing.show_hidden === true && listing.show_backups === false &&
          hasEntry(listing, '.hidden') && hasEntry(listing, '.hdir') &&
          entry(listing, '.hidden').hidden === true &&
          entry(listing, '.hidden').backup === false &&
          hasEntry(listing, 'backup~') == false &&
          hasEntry(listing, '.both~') == false,
          'show-hidden listing mismatch: ' + entryNames(listing).join(','))
    assertListingRows(r, dirID, listing, 'show-hidden')
    r = await svc.request({ v: 1, id: 'bak-on', op: 'dir', view: dirID,
                            action: 'show-backups', base_seq: seq })
    check(r.ok === true && r.show_hidden === true && r.show_backups === true, 'show-backups failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(hasEntry(listing, 'backup~') && entry(listing, 'backup~').backup === true &&
          entry(listing, 'backup~').hidden === false &&
          entry(listing, '.both~') && entry(listing, '.both~').hidden === true &&
          entry(listing, '.both~').backup === true,
          'show-backups listing mismatch: ' + entryNames(listing).join(','))
    assertListingRows(r, dirID, listing, 'show-backups')

    // Explicit booleans set instead of toggling; generic fields on refresh.
    r = await svc.request({ v: 1, id: 'set-flags', op: 'dir', view: dirID,
                            action: 'show-hidden', show_hidden: false,
                            show_backups: true, base_seq: seq })
    check(r.ok === true && r.show_hidden === false && r.show_backups === true, 'explicit flags set failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(hasEntry(listing, '.hidden') == false && hasEntry(listing, '.both~') == false &&
          hasEntry(listing, 'backup~'), 'explicit flags listing mismatch')
    r = await svc.request({ v: 1, id: 'refresh-flags', op: 'dir', view: dirID,
                            action: 'refresh', show_hidden: true, show_backups: false,
                            base_seq: seq })
    check(r.ok === true, 'refresh with flags failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(listing.show_hidden === true && listing.show_backups === false &&
          hasEntry(listing, '.hidden') && hasEntry(listing, 'backup~') == false,
          'refresh flags listing mismatch')

    // Filter/sort operate on the visible set.
    r = await svc.request({ v: 1, id: 'flt-hid', op: 'dir', view: dirID,
                            action: 'filter', value: 'hidden', base_seq: seq })
    check(r.ok === true, 'filter hidden failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(entryNames(listing).join(',') === '.hidden', 'filter hidden mismatch: ' + entryNames(listing).join(','))
    r = await svc.request({ v: 1, id: 'flt-off', op: 'dir', view: dirID,
                            action: 'show-hidden', show_hidden: false, base_seq: seq })
    check(r.ok === true, 'hide during filter failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(listing.entries.length === 0, 'hidden filter leaked while hidden off: ' + entryNames(listing).join(','))
    r = await svc.request({ v: 1, id: 'flt-clear', op: 'dir', view: dirID,
                            action: 'filter', value: '', base_seq: seq })
    check(r.ok === true, 'filter clear failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sort-all', op: 'dir', view: dirID,
                            action: 'sort', value: 'name-asc', show_hidden: true,
                            show_backups: true, base_seq: seq })
    check(r.ok === true, 'sort with flags failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(entryNames(listing).join(',') ===
          '.hdir,sub,.both~,.hidden,alpha.txt,backup~,visible.txt',
          'sort visible ordering mismatch: ' + entryNames(listing).join(','))
    assertListingRows(r, dirID, listing, 'sort-all')

    // Marks: hidden marks stay stored but are filtered from listing/response
    // while hidden is off, and return when shown.
    r = await svc.request({ v: 1, id: 'mark-hid', op: 'dir', view: dirID,
                            action: 'mark', path: '.hidden', base_seq: seq })
    check(r.ok === true && r.marks.includes('.hidden'), 'mark hidden failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'mark-vis', op: 'dir', view: dirID,
                            action: 'mark', path: 'visible.txt', base_seq: seq })
    check(r.ok === true, 'mark visible failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'mark-bak', op: 'dir', view: dirID,
                            action: 'mark', path: 'backup~', base_seq: seq })
    check(r.ok === true && r.marks.includes('backup~'), 'mark backup failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'hide-again', op: 'dir', view: dirID,
                            action: 'show-hidden', show_hidden: false, base_seq: seq })
    check(r.ok === true, 'hide after marks failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(listing.marks.includes('.hidden') == false &&
          listing.marks.includes('backup~') &&
          listing.marks.includes('visible.txt'),
          'filtered marks mismatch: ' + JSON.stringify(listing.marks))

    // Reveal hidden: not selected while hidden off, selected while shown.
    r = await svc.request({ v: 1, id: 'rev-off', op: 'dir', view: dirID,
                            action: 'reveal', path: '.hidden', base_seq: seq })
    check(r.ok === true, 'reveal hidden off failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(!listing.selection || listing.selection.path !== '.hidden',
      'reveal selected hidden entry while hidden off: ' + JSON.stringify(listing.selection))
    r = await svc.request({ v: 1, id: 'show-for-rev', op: 'dir', view: dirID,
                            action: 'show-hidden', base_seq: seq })
    check(r.ok === true, 'show for reveal failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'rev-on', op: 'dir', view: dirID,
                            action: 'reveal', path: '.hidden', base_seq: seq })
    check(r.ok === true, 'reveal hidden on failed')
    seq = r.seq
    listing = viewListing(r, dirID)
    check(listing.selection && listing.selection.path === '.hidden',
      'reveal hidden on selection mismatch: ' + JSON.stringify(listing.selection))

    // Reveal + selection safety on hide: select hidden row, hide, cursor/rows
    // and selection stay on visible entries.
    r = await svc.request({ v: 1, id: 'sub-sort', op: 'dir', view: subID,
                            action: 'sort', value: 'name-asc', show_hidden: true,
                            show_backups: true, base_seq: seq })
    check(r.ok === true, 'sub sort failed')
    seq = r.seq
    let rows = rowNames(r, subID)
    const hiddenIdx = rows.indexOf('.subhidden')

    check(hiddenIdx >= 0, 'sub hidden row missing: ' + rows.join(','))
    r = await svc.request({ v: 1, id: 'sub-sel-hid', op: 'dir', view: subID,
                            action: 'select', index: hiddenIdx, base_seq: seq })
    check(r.ok === true, 'select hidden row failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'sub-hide', op: 'dir', view: subID,
                            action: 'show-hidden', show_hidden: false, base_seq: seq })
    check(r.ok === true, 'sub hide failed')
    seq = r.seq
    listing = viewListing(r, subID)
    rows = rowNames(r, subID)
    check(listing.cursor >= 0 && listing.cursor < rows.length &&
          hasEntry(listing, '.subhidden') == false &&
          (!listing.selection || listing.selection.path !== 'sub/.subhidden') &&
          !rows.includes('..'),
          'hide selection/cursor/parent mismatch: cursor=' + listing.cursor +
          ' rows=' + rows.join(',') + ' sel=' + JSON.stringify(listing.selection))

    // open-dir request visibility flags + reveal on hidden.
    r = await svc.request({ v: 1, id: 'od-rev-off', op: 'open-dir', base: 'workspace', path: 'sub',
                            reveal: 'sub/.subhidden', show_hidden: false,
                            show_backups: false, base_seq: seq })
    check(r.ok === true && r.show_hidden === false && r.show_backups === false,
      'open-dir reveal flags off failed: ' + JSON.stringify(r).slice(0, 400))
    seq = r.seq
    listing = viewListing(r, subID)
    check(!listing.selection || listing.selection.path !== 'sub/.subhidden',
      'open-dir reveal selected hidden off: ' + JSON.stringify(listing.selection))
    r = await svc.request({ v: 1, id: 'od-rev-on', op: 'open-dir', base: 'workspace', path: 'sub',
                            reveal: 'sub/.subhidden', show_hidden: true,
                            show_backups: true, base_seq: seq })
    check(r.ok === true && r.show_hidden === true && r.show_backups === true,
      'open-dir reveal flags on failed')
    seq = r.seq
    listing = viewListing(r, subID)
    check(listing.selection && listing.selection.path === 'sub/.subhidden',
      'open-dir reveal on selection mismatch: ' + JSON.stringify(listing.selection))

    // Restore roundtrip preserves flags, visible entries, marks and selection.
    r = await svc.request({ v: 1, id: 'focus-dir', op: 'focus', view: dirID, base_seq: seq })
    check(r.ok === true, 'focus dir failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'dir-rev-hid', op: 'dir', view: dirID,
                            action: 'reveal', path: '.hidden', base_seq: seq })
    check(r.ok === true, 'dir reveal before save failed')
    seq = r.seq
    r = await svc.request({ v: 1, id: 'rs', op: 'restore-save' })
    check(r.ok === true, 'restore-save failed: ' + JSON.stringify(r).slice(0, 300))
    const restoreText = Fs.readFileSync(restorePath, 'utf8')
    const saved = JSON.parse(restoreText)
    const savedListingView = saved.views.find(v => v.kind === 'listing' &&
      v.listing && v.listing.path === '.')

    check(savedListingView && savedListingView.listing.show_hidden === true &&
          savedListingView.listing.show_backups === true &&
          savedListingView.listing.marks.includes('.hidden') &&
          savedListingView.listing.marks.includes('backup~'),
          'saved restore flags/marks mismatch: ' +
          JSON.stringify(savedListingView && savedListingView.listing).slice(0, 400))
    check(restoreText.includes(work) == false &&
          restoreText.includes('VIS_HIDDEN_SECRET') == false &&
          restoreText.includes('VIS_BACKUP_SECRET') == false,
          'restore file leaked workspace/secret content')

    r = await svc.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'stdio quit failed')
    let exit = await svc.waitExit()
    check(exit.code === 0, 'stdio exit want 0 got ' + JSON.stringify(exit))

    const restored = new StdioClient(stdioArgs(work, [
      '--context-id', contextID, '--restore-file', restorePath,
    ]))
    r = await restored.request(helloReq('command'))
    check(r.ok === true, 'restored hello failed')
    r = await restored.request({ v: 1, id: 'v', op: 'view' })
    listing = viewListing(r, dirID)
    check(listing.show_hidden === true && listing.show_backups === true &&
          hasEntry(listing, '.hidden') && hasEntry(listing, 'backup~') &&
          listing.marks.includes('.hidden') && listing.marks.includes('backup~') &&
          listing.selection && listing.selection.path === '.hidden',
          'restored listing visibility/marks/selection mismatch: ' +
          JSON.stringify(listing).slice(0, 400))
    r = await restored.request({ v: 1, id: 'q2', op: 'quit' })
    check(r.ok === true, 'restored quit failed')
    exit = await restored.waitExit()
    check(exit.code === 0, 'restored exit want 0 got ' + JSON.stringify(exit))
    assertNoSecrets(restored.allRaw, '', 'restored stdio')

    // Default/absent restore flags load as false and hide entries.
    const legacy = JSON.parse(restoreText)

    for (const v of legacy.views) {
      if (v.listing) {
        delete v.listing.show_hidden
        delete v.listing.show_backups
      }
    }
    const legacyPath = Path.join(root, 'stdio-restore-legacy.json')

    Fs.writeFileSync(legacyPath, JSON.stringify(legacy), 'utf8')
    const legacySvc = new StdioClient(stdioArgs(work, [
      '--context-id', contextID, '--restore-file', legacyPath,
    ]))

    r = await legacySvc.request(helloReq('command'))
    check(r.ok === true, 'legacy restore hello failed')
    r = await legacySvc.request({ v: 1, id: 'v', op: 'view' })
    listing = viewListing(r, dirID)
    check(listing.show_hidden === false && listing.show_backups === false &&
          hasEntry(listing, '.hidden') == false && hasEntry(listing, 'backup~') == false,
          'legacy default restore visibility mismatch: ' +
          JSON.stringify(listing).slice(0, 350))
    r = await legacySvc.request({ v: 1, id: 'q3', op: 'quit' })
    check(r.ok === true, 'legacy quit failed')
    exit = await legacySvc.waitExit()
    check(exit.code === 0, 'legacy exit want 0 got ' + JSON.stringify(exit))

    // Restore validation: non-boolean/unknown visibility fields reject the
    // file cleanly without echoing the bad value.
    for (const [ label, mutate ] of [
      [ 'bad-bool', text => text.replace('"show_hidden": true',
                                         '"show_hidden": "VIS_BAD_VALUE"') ],
      [ 'unknown', text => text.replace('"show_hidden": true',
                                        '"show_hidden": true, "show_secret": true') ],
    ]) {
      const badPath = Path.join(root, 'stdio-restore-' + label + '.json')

      Fs.writeFileSync(badPath, mutate(restoreText), 'utf8')
      const bad = spawnSync(binary, stdioArgs(work, [
        '--context-id', contextID, '--restore-file', badPath,
      ]), { encoding: 'utf8', input: '', timeout: 5000 })

      check(bad.status !== 0, label + ': invalid restore accepted (status=' + bad.status + ')')
      const out = (bad.stdout || '') + (bad.stderr || '')

      check(out.includes('VIS_BAD_VALUE') == false,
        label + ': restore error leaked bad value: ' + out.slice(0, 300))
    }
    assertNoSecrets(svc.allRaw, '', 'stdio visibility')
    check(svc.stderr.trim() === '', 'unexpected stdio stderr: ' + svc.stderr.trim())
  }
  catch (err) {
    try { svc.child.kill('SIGKILL') } catch {}
    throw err
  }
  console.log('dir-visibility-check: PASS stdio defaults/toggles/sort/filter/marks/reveal/entry-only/selection/restore')
}

async function startSocketService(root, name) {
  const base = Path.join(root, name)
  const runtime = Path.join(base, 'runtime')
  const work = Path.join(base, 'work')

  Fs.mkdirSync(runtime, { recursive: true, mode: 0o700 })
  Fs.chmodSync(runtime, 0o700)
  writeWork(work)
  const contextID = 'ctx-vis-' + name
  const child = spawn(binary, [
    '--service', 'socket', '--runtime-dir', runtime, '--work', work,
    '--context-id', contextID, '--role', 'command', '--dir-watch-interval', '50',
  ], { stdio: [ 'ignore', 'pipe', 'pipe' ] })
  let stderr = ''

  child.stderr.setEncoding('utf8')
  child.stderr.on('data', c => { stderr += c })
  const exitInfo = { info: null, promise: null }

  exitInfo.promise = new Promise(resolve => {
    child.on('close', (code, signal) => {
      exitInfo.info = { code, signal }
      resolve(exitInfo.info)
    })
  })
  const socketPath = Path.join(runtime, 'context.sock')
  const tokenPath = Path.join(runtime, 'token')

  await waitForFile(socketPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()
  return { runtime, work, child, socketPath, tokenPath, token, contextID,
           stderr: () => stderr, exitInfo }
}

async function connectSocket(ctx, role, id) {
  const c = new SocketClient(ctx.socketPath)

  await c.connect()
  const res = await c.request({
    v: 1, id, op: 'hello', protocol: 'trich-context', protocol_version: 1,
    role, token: ctx.token,
  })

  check(res.ok === true, 'socket hello ' + role + ' failed: ' + JSON.stringify(res).slice(0, 300))
  return { c, res }
}

async function testSocketVisibility(root) {
  const ctx = await startSocketService(root, 'socket')
  const clients = []
  let exitInfo = null

  try {
    const edit = await connectSocket(ctx, 'edit', 'h-edit')
    const ro = await connectSocket(ctx, 'read-only', 'h-ro')
    const cmd = await connectSocket(ctx, 'command', 'h-cmd')

    clients.push(edit.c, ro.c, cmd.c)
    let seq = edit.res.seq
    {
      const sv = await edit.c.request({ v: 1, id: 'startup-view', op: 'view' })
      const startup = sv && sv.view && sv.view.views &&
        sv.view.views.find(e => e.kind === 'listing' && e.listing)
      if (startup) {
        const seed = await edit.c.request({ v: 1, id: 'startup-seed', op: 'open-file', path: 'visible.txt' })
        check(seed.ok === true, 'startup seed open failed: ' + JSON.stringify(seed).slice(0, 200))
        if (seed.seq > seq) seq = seed.seq
        const cl = await edit.c.request({
          v: 1, id: 'startup-close', op: 'close-buffer', view: startup.id,
        })
        check(cl.ok === true, 'startup close failed: ' + JSON.stringify(cl).slice(0, 200))
        seq = cl.seq
      }
    }
    let r = await edit.c.request({ v: 1, id: 'od', op: 'open-dir', base: 'workspace', path: '.', base_seq: seq })

    check(r.ok === true, 'socket open-dir failed: ' + JSON.stringify(r).slice(0, 300))
    const dirID = r.view_id
    let listing = viewListing(r, dirID)

    seq = r.seq
    check(listing.show_hidden === false && listing.show_backups === false &&
          hasEntry(listing, '.hidden') == false && hasEntry(listing, 'backup~') == false,
          'socket default visibility mismatch')

    // Read-only show-hidden/backups denied with no seq/state change.
    for (const [ id, action ] of [ [ 'ro-hid', 'show-hidden' ], [ 'ro-bak', 'show-backups' ] ]) {
      r = await ro.c.request({ v: 1, id, op: 'dir', action, base_seq: seq })
      check(r.ok === false && r.code === 'capability_denied' && r.seq === seq,
        'socket read-only ' + action + ' mismatch: ' + JSON.stringify(r).slice(0, 300))
    }

    // Invalid flags and stale base_seq do not mutate flags/seq/revision.
    let rev = listing.revision
    r = await edit.c.request({ v: 1, id: 'bad-type', op: 'dir', view: dirID,
                               action: 'show-hidden', show_hidden: 'VIS_BAD_VALUE',
                               base_seq: seq })
    check(r.ok === false && r.code === 'invalid_request' && r.seq === seq,
      'socket invalid show_hidden mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await edit.c.request({ v: 1, id: 'stale', op: 'dir', view: dirID,
                               action: 'show-hidden', base_seq: seq - 1 })
    check(r.ok === false && r.code === 'conflict' && r.seq === seq,
      'socket stale show-hidden mismatch: ' + JSON.stringify(r).slice(0, 300))
    r = await edit.c.request({ v: 1, id: 'v-same', op: 'view' })
    listing = viewListing(r, dirID)
    check(listing.show_hidden === false && listing.show_backups === false &&
          listing.revision === rev, 'socket rejected ops mutated flags/revision')

    // Watcher ignores hidden/backup changes while filtered out.
    r = await edit.c.request({ v: 1, id: 'sub', op: 'subscribe', since_seq: seq })
    check(r.ok === true, 'socket subscribe failed')
    const beforeEvents = edit.c.events.length

    Fs.writeFileSync(Path.join(ctx.work, '.live-hidden'), 'VIS_HIDDEN_SECRET\n', 'utf8')
    Fs.writeFileSync(Path.join(ctx.work, 'live-backup~'), 'VIS_BACKUP_SECRET\n', 'utf8')
    await sleep(220)
    r = await edit.c.request({ v: 1, id: 'v-quiet', op: 'view' })
    check(r.seq === seq && edit.c.events.length === beforeEvents &&
          hasEntry(viewListing(r, dirID), '.live-hidden') == false &&
          hasEntry(viewListing(r, dirID), 'live-backup~') == false,
          'socket hidden watcher event was not suppressed')

    // Visible change still updates via watcher.
    Fs.writeFileSync(Path.join(ctx.work, 'live-visible.txt'), 'visible live\n', 'utf8')
    let ev = await edit.c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch', 'socket visible watcher event', 2500)

    check(viewListing(ev, dirID).entries.some(e => e.name === 'live-visible.txt'),
      'socket visible watcher update missing')
    seq = ev.seq

    // Show hidden through socket: immediate refresh sees previously hidden
    // changes and the watcher now reports hidden changes.
    r = await edit.c.request({ v: 1, id: 'hid-on', op: 'dir', view: dirID,
                               action: 'show-hidden', base_seq: seq })
    check(r.ok === true && r.show_hidden === true && r.seq === seq + 1 &&
          hasEntry(viewListing(r, dirID), '.live-hidden'),
          'socket show-hidden mismatch: ' + JSON.stringify(r).slice(0, 300))
    seq = r.seq
    r = await cmd.c.request({ v: 1, id: 'st', op: 'lifecycle', action: 'status' })
    check(r.ok === true && r.dir_watch && r.dir_watch.watched === 1,
      'socket lifecycle status mismatch')
    Fs.writeFileSync(Path.join(ctx.work, '.live-hidden'), 'changed hidden\n', 'utf8')
    ev = await edit.c.waitEvent(e => e.seq === seq + 1 && e.audit &&
      e.audit.source === 'dir-watch' &&
      e.view.views.some(v => v.id === dirID && v.listing &&
        v.listing.show_hidden === true &&
        v.listing.entries.some(x => x.name === '.live-hidden')),
      'socket hidden watcher event', 2500)
    seq = ev.seq
    r = await edit.c.request({ v: 1, id: 'bak-on', op: 'dir', view: dirID,
                               action: 'show-backups', base_seq: seq })
    check(r.ok === true && r.show_backups === true &&
          hasEntry(viewListing(r, dirID), 'live-backup~'),
          'socket show-backups mismatch')
    seq = r.seq

    // Clean shutdown and token/secret non-leak.
    r = await cmd.c.request({ v: 1, id: 'q', op: 'quit' })
    check(r.ok === true && r.quitting === true, 'socket quit failed')
    exitInfo = await raceTimeout(ctx.exitInfo.promise, 5000, () => fail('timeout waiting for socket shutdown'))
    check(exitInfo.code === 0, 'socket exit want 0 got ' + JSON.stringify(exitInfo))
    assertNoSecrets([ ...edit.c.allRaw, ...ro.c.allRaw, ...cmd.c.allRaw, ctx.stderr() ],
                    ctx.token, 'socket visibility')
  }
  catch (err) {
    for (const c of clients)
      c.destroy()
    if (!exitInfo)
      ctx.child.kill('SIGKILL')
    throw err
  }
  console.log('dir-visibility-check: PASS socket defaults/toggles/watcher/roles/stale/no-seq/token')
}

async function testAgentCLIStdin(root) {
  const work = Path.join(root, 'cli-work')
  const child = spawn(Process.execPath, [
    agentCLI, '--work', work, '--session', 'ses_dir_vis',
    '--context-id', 'ctx-dir-vis-cli', '--dir-watch-interval', '0',
    '--bin', binary,
  ], { stdio: [ 'pipe', 'pipe', 'pipe' ] })
  let buffer = ''
  let stderr = ''
  const lines = []
  const waiters = []

  writeWork(work)
  child.stdout.setEncoding('utf8')
  child.stdout.on('data', chunk => {
    buffer += chunk
    for (;;) {
      const nl = buffer.indexOf('\n')

      if (nl < 0)
        break
      const line = buffer.slice(0, nl)

      buffer = buffer.slice(nl + 1)
      if (line.trim() == '')
        continue
      const value = JSON.parse(line)

      lines.push(value)
      const w = waiters.shift()

      if (w)
        w(value)
    }
  })
  child.stderr.setEncoding('utf8')
  child.stderr.on('data', c => { stderr += c })
  const exitPromise = new Promise(resolve => {
    child.on('close', code => resolve({ code }))
  })
  const send = cmd => new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('timeout waiting for CLI ' + cmd.op)),
                              10000)

    waiters.push(v => { clearTimeout(timer); resolve(v) })
    child.stdin.write(JSON.stringify(cmd) + '\n')
  })
  let r = await send({ op: 'hello' })

  check(r.ok === true, 'cli hello failed')
  r = await send({ op: 'open-dir', base: 'workspace', path: '.' })
  check(r.ok === true, 'cli open-dir failed: ' + JSON.stringify(r).slice(0, 300))
  const dirID = r.view_id
  let listing = viewListing(r, dirID)

  check(listing.show_hidden === false && listing.show_backups === false &&
        hasEntry(listing, '.hidden') == false && hasEntry(listing, 'backup~') == false,
        'cli default visibility mismatch')
  r = await send({ op: 'dir', view: dirID, action: 'show-hidden' })
  check(r.ok === true && r.show_hidden === true &&
        hasEntry(viewListing(r, dirID), '.hidden'),
        'cli show-hidden mismatch')
  r = await send({ op: 'dir', view: dirID, action: 'show-backups' })
  check(r.ok === true && r.show_backups === true &&
        hasEntry(viewListing(r, dirID), 'backup~'),
        'cli show-backups mismatch')
  r = await send({ op: 'dir', view: dirID, action: 'show-hidden', show_hidden: false })
  check(r.ok === true && r.show_hidden === false &&
        hasEntry(viewListing(r, dirID), '.hidden') == false &&
        hasEntry(viewListing(r, dirID), 'backup~'),
        'cli explicit show_hidden false mismatch')
  const seqBeforeBad = r.seq

  r = await send({ op: 'dir', view: dirID, action: 'show-hidden', show_hidden: 'VIS_BAD_VALUE' })
  check(r.ok === false && r.type === 'cli_error' && r.code === 'cli_invalid_command',
        'cli invalid show_hidden mismatch: ' + JSON.stringify(r).slice(0, 300))
  r = await send({ op: 'open-dir', base: 'workspace', path: '.', show_hidden: true, show_backups: false })
  check(r.ok === true && r.show_hidden === true && r.show_backups === false &&
        hasEntry(viewListing(r, dirID), '.hidden') &&
        hasEntry(viewListing(r, dirID), 'backup~') == false,
        'cli open-dir flag pass-through mismatch: ' + JSON.stringify(r).slice(0, 300))
  child.stdin.end()
  const exit = await exitPromise

  check(exit.code === 4, 'cli exit want 4 (CLI validation error) got ' +
        JSON.stringify(exit) + ' stderr=' + stderr)
  check(stderr.trim() === '', 'unexpected cli stderr: ' + stderr.trim())
  assertNoSecrets([ ...lines.map(l => JSON.stringify(l)), stderr ],
                  '', 'agent-cli stdin')
  check(seqBeforeBad > 0, 'cli seq tracking missing')
  console.log('dir-visibility-check: PASS agent-cli stdin pass-through/toggles/validation/no-leak')
}

async function main() {
  const root = tempRoot('all')

  try {
    await testStdioVisibility(root)
    await testSocketVisibility(root)
    await testAgentCLIStdin(root)
  }
  finally {
    Fs.rmSync(root, { recursive: true, force: true })
  }
  console.log('dir-visibility-check: PASS all Dir hidden/backup visibility checks')
}

main().catch(err => {
  console.error('dir-visibility-check: FAIL ' + (err && err.stack ? err.stack : err))
  Process.exit(1)
})
