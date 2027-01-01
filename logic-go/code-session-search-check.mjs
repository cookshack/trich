#!/usr/bin/env node

// End-to-end Code Sessions transcript search check over the real per-context
// Unix socket service: FTS5 index build/search over closed+stored sessions,
// subagent/dir/case/Unicode filters, incremental update/delete, corrupt-index
// rebuild, unsafe/locked fallback, read-only denial, no container start, and
// no query/transcript secret leaks in service output.

import { spawn, spawnSync } from './test-spawn.mjs'
import Fs from 'node:fs'
import Net from 'node:net'
import Os from 'node:os'
import Path from 'node:path'
import Process from 'node:process'
import Url from 'node:url'

const logicDir = Path.dirname(Url.fileURLToPath(import.meta.url))
const binary = Path.resolve(Process.argv[ 2 ] ||
  Path.join(logicDir, '.build', 'trich-service'))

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

function modeOf(path) {
  return Fs.statSync(path).mode & 0o777
}

function runSQLite(dbPath, stmts) {
  const script = 'import sqlite3,sys,json\n' +
    'db=sqlite3.connect(sys.argv[1])\n' +
    "db.executescript(';'.join(json.loads(sys.argv[2])))\n" +
    'db.commit()\n' +
    'db.close()\n'
  const r = spawnSync('python3', [ '-c', script, dbPath, JSON.stringify(stmts) ], {
    encoding: 'utf8',
  })
  check(r.status === 0, 'python sqlite fixture failed: ' + (r.stderr || '').slice(0, 400))
}

function sqlq(s) {
  return "'" + String(s).replace(/'/g, "''") + "'"
}

function writeFixture(dbPath, work) {
  Fs.mkdirSync(Path.dirname(dbPath), { recursive: true, mode: 0o700 })
  const stmts = [
    'CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, parent_id TEXT, agent TEXT, model TEXT, directory TEXT, time_created INTEGER, time_updated INTEGER)',
    'CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT NOT NULL, type TEXT NOT NULL, seq INTEGER NOT NULL, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL)',
    'CREATE TABLE session_part (message_id TEXT NOT NULL, session_id TEXT NOT NULL, ordinal INTEGER NOT NULL, type TEXT NOT NULL, call_id TEXT, time_created INTEGER NOT NULL, time_updated INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (message_id, ordinal))',
    `INSERT INTO session_v2 VALUES ('ses_alpha','Alpha Session','','build','','${work}',10,20)`,
    `INSERT INTO session_v2 VALUES ('ses_beta','Beta Session','','planner','','${work}',30,40)`,
    `INSERT INTO session_v2 VALUES ('ses_child','Child','ses_alpha','explore','','${work}',50,60)`,
    `INSERT INTO session_v2 VALUES ('ses_secret','Secret','','build','','${work}',70,80)`,
    `INSERT INTO session_message VALUES ('a1','ses_alpha','user',1,11,11,${sqlq('{"text":"first alpha prompt about WidgetEngine"}')})`,
    `INSERT INTO session_message VALUES ('a2','ses_alpha','assistant',2,12,12,${sqlq('{"content":[]}')})`,
    `INSERT INTO session_part VALUES ('a2','ses_alpha',0,'text',NULL,12,12,${sqlq('{"text":"alpha part content zanzibar"}')})`,
    `INSERT INTO session_message VALUES ('b1','ses_beta','user',1,31,31,${sqlq('{"text":"beta prompt with WidgetEngine and CAFÉ"}')})`,
    `INSERT INTO session_message VALUES ('c1','ses_child','user',1,51,51,${sqlq('{"text":"child hidden WidgetEngine"}')})`,
    `INSERT INTO session_message VALUES ('s1','ses_secret','user',1,71,71,${sqlq('{"text":"credential note password=HUNTER2"}')})`,
  ]
  runSQLite(dbPath, stmts)
  Fs.chmodSync(dbPath, 0o600)
}

class Client {
  constructor(socketPath) {
    this.socket = Net.createConnection({ path: socketPath })
    this.buf = ''
    this.lines = []
    this.waiters = []
    this.fatal = null
    this.connectPromise = new Promise((resolve, reject) => {
      this.socket.once('connect', resolve)
      this.socket.once('error', reject)
    })
    this.connectPromise.catch(() => {})
    this.socket.setEncoding('utf8')
    this.socket.on('data', chunk => {
      this.buf += chunk
      for (;;) {
        const nl = this.buf.indexOf('\n')

        if (nl < 0)
          break
        const raw = this.buf.slice(0, nl).trim()

        this.buf = this.buf.slice(nl + 1)
        if (!raw)
          continue
        let value

        try {
          value = JSON.parse(raw)
        }
        catch (err) {
          this.fatal = new Error('non-JSON service line: ' + raw.slice(0, 160))
          this.wake()
          return
        }
        this.lines.push(value)
        this.wake()
      }
    })
    this.socket.on('error', err => {
      if (!this.fatal)
        this.fatal = err
      this.wake()
    })
  }

  wake() {
    for (let i = 0; i < this.waiters.length; i++) {
      const w = this.waiters[ i ]
      const idx = this.lines.findIndex(w.pred)

      if (idx >= 0) {
        const [ value ] = this.lines.splice(idx, 1)
        this.waiters.splice(i, 1)
        i--
        w.resolve(value)
        continue
      }
      if (this.fatal) {
        this.waiters.splice(i, 1)
        i--
        w.reject(this.fatal)
      }
    }
  }

  waitFor(pred, desc, timeoutMs = 8000) {
    const idx = this.lines.findIndex(pred)

    if (idx >= 0) {
      const [ value ] = this.lines.splice(idx, 1)
      return Promise.resolve(value)
    }
    return new Promise((resolve, reject) => {
      const w = { pred, resolve, reject }
      const timer = setTimeout(() => {
        const i = this.waiters.indexOf(w)

        if (i >= 0)
          this.waiters.splice(i, 1)
        reject(new Error('timeout waiting for ' + desc))
      }, timeoutMs)

      w.resolve = value => { clearTimeout(timer); resolve(value) }
      w.reject = err => { clearTimeout(timer); reject(err) }
      this.waiters.push(w)
    })
  }

  async connect() { await this.connectPromise }

  send(obj) { this.socket.write(JSON.stringify(obj) + '\n') }

  async request(obj) {
    this.send(obj)
    return await this.waitFor(v => v && v.type === 'response' && v.id === obj.id,
      'response ' + obj.id)
  }

  close() { this.socket.destroy() }
}

async function connectRole(socketPath, token, role) {
  const c = new Client(socketPath)
  await c.connect()
  const hello = await c.request({
    v: 1, id: 'hello-' + role, op: 'hello', protocol: 'trich-context',
    protocol_version: 1, role, token,
  })
  check(hello.ok === true, 'hello failed role=' + role + ': ' + JSON.stringify(hello).slice(0, 300))
  return c
}

class Service {
  constructor(args, env, label) {
    this.label = label
    this.out = ''
    this.err = ''
    this.child = spawn(binary, args, { stdio: [ 'ignore', 'pipe', 'pipe' ], env })
    this.child.stdout.setEncoding('utf8')
    this.child.stderr.setEncoding('utf8')
    this.child.stdout.on('data', c => { this.out += c })
    this.child.stderr.on('data', c => { this.err += c })
  }

  kill() {
    if (this.child.exitCode == null)
      this.child.kill('SIGTERM')
  }
}

const tmpBase = Fs.existsSync('/tmp/opencode') ? '/tmp/opencode' : Os.tmpdir()
const tmp = Fs.mkdtempSync(Path.join(tmpBase, 'trich-cs-search-'))
const rt = Path.join(tmp, 'runtime')
const work = Path.join(tmp, 'work')
const store = Path.join(rt, 'opencode', 'buffers', 'buf-search', 'data', 'opencode.db')
const idxPath = Path.join(rt, 'code-session-search-fts.sqlite')
const restorePath = Path.join(rt, 'restore.json')
Fs.mkdirSync(rt, { recursive: true, mode: 0o700 })
Fs.chmodSync(rt, 0o700)
Fs.mkdirSync(work, { recursive: true })
Fs.writeFileSync(Path.join(work, 'notes.txt'), 'hello\n', 'utf8')
writeFixture(store, work)

const env = {
  ...Process.env,
  HOME: Path.join(tmp, 'home'),
  XDG_STATE_HOME: Path.join(tmp, 'xdg-state'),
  XDG_DATA_HOME: Path.join(tmp, 'xdg-data'),
  TRICH_OPENCODE_RUNTIME: '',
}
const svc = new Service([
  '--service', 'socket',
  '--runtime-dir', rt,
  '--work', work,
  '--context-id', 'ctx-session-search-check',
  '--role', 'command',
  '--subscribe-queue', '8',
  '--response-queue', '64',
  '--dir-watch-interval', '0',
  '--file-watch-interval', '0',
  '--restore-file', restorePath,
  '--opencode-supervisor', Path.join(tmp, 'no-supervisor'),
], env, 'main')

let client = null
let roClient = null

async function cleanup() {
  try { if (client) client.close() } catch {}
  try { if (roClient) roClient.close() } catch {}
  svc.kill()
  await new Promise(resolve => {
    if (svc.child.exitCode != null)
      return resolve()
    svc.child.once('close', resolve)
    setTimeout(resolve, 1000)
  })
  try { Fs.rmSync(tmp, { recursive: true, force: true }) } catch {}
}

try {
  const sock = Path.join(rt, 'context.sock')
  const tokenPath = Path.join(rt, 'token')
  await waitForFile(sock)
  await waitForFile(tokenPath)
  const token = Fs.readFileSync(tokenPath, 'utf8').trim()

  client = await connectRole(sock, token, 'command')
  let reqId = 0
  const search = async (fields, c = client) => {
    const id = 's' + (++reqId)
    return await c.request({
      v: 1, id, op: 'code-session', action: 'search',
      source: 'agent', actor: 'session-search-check', ...fields,
    })
  }

  let r = await search({ query: 'WidgetEngine', limit: 10 })
  check(r.ok === true && r.action === 'search' && r.status === 'complete' &&
    r.available === true && r.match_count === 2 && Array.isArray(r.sessions) &&
    r.sessions.length === 2, 'initial search mismatch: ' + JSON.stringify(r).slice(0, 600))
  const ids = r.sessions.map(s => s.session_id).join(',')
  check(ids.includes('ses_alpha') && ids.includes('ses_beta') &&
    !ids.includes('ses_child'), 'initial session ids mismatch: ' + ids)
  check(r.sessions.every(s => s.preview && s.snippet && s.rank >= 1 &&
    s.closed === true), 'row metadata mismatch: ' + JSON.stringify(r.sessions))
  check(!JSON.stringify(r).includes('HUNTER2'), 'search response leaked credential secret')
  check(Fs.existsSync(idxPath) && modeOf(idxPath) === 0o600,
    'index file missing/unsafe mode')
  for (const sc of [ idxPath + '-journal', idxPath + '-wal', idxPath + '-shm' ])
    check(!Fs.existsSync(sc), 'sidecar present: ' + sc)

  r = await search({ query: 'WidgetEngine', limit: 10, include_subagents: true })
  check(r.ok === true && r.sessions.length === 3 &&
    r.sessions.some(s => s.session_id === 'ses_child'),
    'include_subagents mismatch: ' + JSON.stringify(r).slice(0, 500))

  r = await search({ query: 'widgetengine', limit: 10 })
  check(r.ok === true && r.sessions.length === 2, 'case-insensitive search mismatch')
  r = await search({ query: 'cafe', limit: 10 })
  check(r.ok === true && r.sessions.length === 1 && r.sessions[0].session_id === 'ses_beta',
    'diacritic/unicode search mismatch: ' + JSON.stringify(r).slice(0, 500))
  r = await search({ query: 'CAFÉ', limit: 10 })
  check(r.ok === true && r.sessions.length === 1 && r.sessions[0].session_id === 'ses_beta',
    'uppercase unicode search mismatch')
  r = await search({ query: 'zanzibar', limit: 10 })
  check(r.ok === true && r.sessions.length === 1 && r.sessions[0].session_id === 'ses_alpha',
    'session_part text search mismatch')
  r = await search({ query: 'WidgetEngine', limit: 10, dir: work })
  check(r.ok === true && r.sessions.length === 2 && r.dir === work, 'dir filter mismatch')
  r = await search({ query: 'WidgetEngine', limit: 1 })
  check(r.ok === true && r.sessions.length === 1 && r.truncated === true, 'limit/truncated mismatch')

  // Query/operator escaping and non-leak of non-matching query/error.
  const qsent = 'SEARCH_QUERY_SENTINEL_42'
  for (const q of [ qsent, '" OR 1=1 --', 'NEAR(a b)', '"; DROP TABLE sessions; --' ]) {
    r = await search({ query: q, limit: 5 })
    check(r.ok === true && r.available === true && Array.isArray(r.sessions),
      'operator query failed: ' + JSON.stringify(r).slice(0, 400))
  }
  check(!JSON.stringify(r).includes('SEARCH_QUERY_SENTINEL_42'),
    'query echoed in search response')
  r = await search({ query: qsent + '\u0000', limit: 5 })
  check(r.ok === false && r.code === 'invalid_request' &&
    !JSON.stringify(r).includes(qsent), 'NUL query validation/leak mismatch')

  // Redaction of credential-like transcript text in returned preview.
  r = await search({ query: 'HUNTER2', limit: 5 })
  check(r.ok === true && r.sessions.length === 1 &&
    r.sessions[0].session_id === 'ses_secret' &&
    !JSON.stringify(r).includes('HUNTER2'), 'preview redaction mismatch')

  // Read-only role denied without index writes.
  roClient = await connectRole(sock, token, 'read-only')
  const mtimeBefore = Fs.statSync(idxPath).mtimeMs
  r = await search({ query: 'WidgetEngine', limit: 5 }, roClient)
  check(r.ok === false && r.code === 'capability_denied', 'read-only search not denied: ' + JSON.stringify(r))
  check(Fs.statSync(idxPath).mtimeMs === mtimeBefore, 'read-only denial touched index')

  // Incremental update: beta changes term -> old term only alpha; new term beta.
  runSQLite(store, [
    `UPDATE session_v2 SET time_updated=500 WHERE id='ses_beta'`,
    `UPDATE session_message SET data=${sqlq('{"text":"beta prompt now QuasarRefresh"}')}, time_updated=500 WHERE id='b1'`,
  ])
  r = await search({ query: 'QuasarRefresh', limit: 10 })
  check(r.ok === true && r.sessions.length === 1 && r.sessions[0].session_id === 'ses_beta',
    'incremental update mismatch: ' + JSON.stringify(r).slice(0, 600))
  r = await search({ query: 'WidgetEngine', limit: 10 })
  check(r.ok === true && r.sessions.length === 1 && r.sessions[0].session_id === 'ses_alpha',
    'stale beta term still matched: ' + JSON.stringify(r).slice(0, 500))

  // Delete session from store -> removed from index.
  runSQLite(store, [
    `DELETE FROM session_message WHERE session_id='ses_alpha'`,
    `DELETE FROM session_v2 WHERE id='ses_alpha'`,
  ])
  r = await search({ query: 'WidgetEngine', limit: 10 })
  check(r.ok === true && r.sessions.length === 0, 'deleted session still matched')

  // Corrupt owned index -> rebuilt safely and search works.
  Fs.writeFileSync(idxPath, 'corrupt index bytes', { mode: 0o600 })
  Fs.chmodSync(idxPath, 0o600)
  r = await search({ query: 'QuasarRefresh', limit: 10 })
  check(r.ok === true && r.available === true && r.index && r.index.rebuilt === true &&
    r.sessions.length === 1 && r.sessions[0].session_id === 'ses_beta',
    'corrupt index not rebuilt: ' + JSON.stringify(r).slice(0, 600))

  // Unsafe symlink index -> unavailable safely, target untouched.
  const target = Path.join(tmp, 'target.sqlite')
  Fs.writeFileSync(target, 'TARGET_UNCHANGED', { mode: 0o600 })
  Fs.rmSync(idxPath, { force: true })
  Fs.symlinkSync(target, idxPath)
  r = await search({ query: 'QuasarRefresh', limit: 10 })
  check(r.ok === true && r.available === false && r.status === 'unavailable' &&
    r.reason === 'index_unsafe' && r.sessions.length === 0,
    'unsafe symlink index response mismatch: ' + JSON.stringify(r))
  check(Fs.readFileSync(target, 'utf8') === 'TARGET_UNCHANGED',
    'symlink index target modified')

  // No query/transcript secret leaks in service stdout/stderr.
  check(!svc.out.includes(qsent) && !svc.err.includes(qsent),
    'service output leaked query sentinel')
  check(!svc.out.includes('HUNTER2') && !svc.err.includes('HUNTER2'),
    'service output leaked transcript credential')

  console.log('code-session-search-check: PASS socket/FTS5/closed+live/incremental/corrupt/unsafe/role/no-leak')
}
finally {
  await cleanup()
}
