#!/usr/bin/env bash
# Deterministic check for trich-opencode: fake docker/podman shims, local Basic
# auth /api/info + /api/credential responder, Trich-style run args/mounts/config,
# loopback port discovery, image ensure hook, auth wait + 409 credential reseed,
# secret non-leak, modes/security refusal, reuse/mismatch refusal, stale/foreign
# stop safety, status/logs JSON, native-bin URL/token env, exit/signal
# propagation, and cleanup. No real container runtime is required.
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -P -- "$HERE/.." && pwd)
LAUNCHER="$HERE/trich-opencode"
MJS="$HERE/trich-opencode.mjs"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-opencode-test.$$"

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

cleanup() {
  if [ -d "$TMP" ]; then
    node - "$TMP" <<'EOF' >/dev/null 2>&1 || true
const fs = require('fs')
const path = require('path')
const root = process.argv[2]
function kill(pid) {
  try { process.kill(pid, 'SIGTERM') } catch {}
}
function walk(dir, depth) {
  if (depth > 3) return
  let names
  try { names = fs.readdirSync(dir) } catch { return }
  for (const name of names) {
    const p = path.join(dir, name)
    let st
    try { st = fs.lstatSync(p) } catch { continue }
    if (st.isDirectory()) {
      walk(p, depth + 1)
      continue
    }
    if (name === 'containers.json') {
      try {
        const c = JSON.parse(fs.readFileSync(p, 'utf8'))
        for (const rec of Object.values(c || {}))
          if (rec && rec.pid) kill(rec.pid)
      } catch {}
    }
  }
}
walk(root, 0)
EOF
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

mkdir -p "$TMP"
chmod 700 "$TMP"

# Prefer the tiny compiled Go fake runtime/server helper (built on demand in
# $TMP) to avoid paying Node startup per simulated runtime call; fall back to
# the embedded Node implementation when no Go toolchain is available.
TRICH_CHECK_FAKE_BIN=""
go_bin=""
if [ -n "${GO:-}" ] && [ -x "${GO:-}" ]; then
  go_bin=$GO
elif [ -x /home/matt/tools/m2/go/bin/go ]; then
  go_bin=/home/matt/tools/m2/go/bin/go
elif command -v go >/dev/null 2>&1; then
  go_bin=$(command -v go)
fi
if [ -n "$go_bin" ] && [ -f "$HERE/trich-opencode-check-fake.go" ]; then
  if (cd "$HERE" && GO111MODULE=off GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 \
      timeout 30 "$go_bin" build -o "$TMP/fake-opencode-runtime" \
      "$HERE/trich-opencode-check-fake.go") >/dev/null 2>&1; then
    TRICH_CHECK_FAKE_BIN="$TMP/fake-opencode-runtime"
  fi
fi
[ -n "$TRICH_CHECK_FAKE_BIN" ] || TRICH_CHECK_FAKE_BIN=""
export TRICH_CHECK_FAKE_BIN

TRICH_CHECK_NODE="$(command -v node)"
[ -n "$TRICH_CHECK_NODE" ] || fail "node not found"
export TRICH_CHECK_NODE
export TRICH_CHECK_FAKE_RUNTIME="$TMP/fake-runtime.mjs"
export TRICH_CHECK_FAKE_SERVER="$TMP/fake-server.mjs"

HOME_FAKE="$TMP/home"
WORK="$TMP/work"
mkdir -p "$HOME_FAKE/.local/share/opencode" "$WORK"
chmod 700 "$HOME_FAKE" "$HOME_FAKE/.local/share/opencode"
cat >"$HOME_FAKE/.local/share/opencode/auth.json" <<'EOF'
{
  "test": {"type": "api", "key": "sk-test-secret-key-1"},
  "other": {"type": "api", "key": "sk-other-secret-key-2"},
  "oauth": {"type": "oauth", "access": "oauth-secret-ignore"}
}
EOF
chmod 600 "$HOME_FAKE/.local/share/opencode/auth.json"

cat >"$TRICH_CHECK_FAKE_SERVER" <<'EOF'
import Fs from 'node:fs'
import Http from 'node:http'
import Path from 'node:path'

const state = process.env.FAKE_SERVER_STATE
const name = process.env.FAKE_SERVER_NAME
const password = process.env.FAKE_SERVER_PASSWORD || ''
const port = Number(process.env.FAKE_SERVER_PORT || '0')
const infoFails = Number(process.env.FAKE_INFO_FAILS || '0')
const precred = process.env.FAKE_PREBUILT_CRED || ''
const credFile = Path.join(state, 'credentials-' + name + '.json')
const reqFile = Path.join(state, 'requests-' + name + '.jsonl')
const readyFile = Path.join(state, 'server-' + name + '.ready')
let creds = {}

try {
  creds = JSON.parse(Fs.readFileSync(credFile, 'utf8'))
} catch {
  creds = {}
}
for (const id of precred.split(',').map(s => s.trim()).filter(Boolean))
  creds[id] = { id, integrationID: 'test', label: 'API key', value: { type: 'key', key: 'old-key' } }
Fs.writeFileSync(credFile, JSON.stringify(creds), { mode: 0o600 })
let failLeft = Number.isFinite(infoFails) ? infoFails : 0
const expected = 'Basic ' + Buffer.from('opencode:' + password).toString('base64')

function saveCreds() {
  Fs.writeFileSync(credFile, JSON.stringify(creds), { mode: 0o600 })
}
function logReq(entry) {
  Fs.appendFileSync(reqFile, JSON.stringify(entry) + '\n', { mode: 0o600 })
}
function readBody(req) {
  return new Promise(resolve => {
    let data = ''

    req.on('data', c => {
      data += c.toString()
      if (data.length > 1024 * 1024)
        req.destroy()
    })
    req.on('end', () => resolve(data))
    req.on('error', () => resolve(data))
  })
}

const server = Http.createServer(async (req, res) => {
  const url = new URL(req.url, 'http://127.0.0.1')
  const authOk = (req.headers.authorization || '') === expected
  const send = (status, obj) => {
    const body = JSON.stringify(obj)

    res.writeHead(status, { 'content-type': 'application/json', 'content-length': Buffer.byteLength(body) })
    res.end(body)
  }
  const path = url.pathname
  let status = 404
  let entry = { method: req.method, path, authOk, status: null }

  if (authOk == false) {
    status = 401
    send(status, { error: 'unauthorized' })
  }
  else if (req.method == 'GET' && path == '/api/info') {
    if (failLeft > 0) {
      failLeft -= 1
      status = 503
      send(status, { error: 'starting' })
    }
    else {
      status = 200
      send(status, { version: '2.4.4' })
    }
  }
  else if (req.method == 'POST' && path == '/api/credential') {
    const raw = await readBody(req)
    let body = null

    try { body = JSON.parse(raw) } catch {}
    if (body && typeof body.id == 'string') {
      entry.id = body.id
      entry.integrationID = body.integrationID
      if (Object.prototype.hasOwnProperty.call(creds, body.id)) {
        status = 409
        send(status, { error: 'conflict' })
      }
      else {
        creds[body.id] = body
        saveCreds()
        status = 201
        send(status, { id: body.id })
      }
    }
    else {
      status = 400
      send(status, { error: 'bad request' })
    }
  }
  else if (req.method == 'DELETE' && path.startsWith('/api/credential/')) {
    const id = decodeURIComponent(path.slice('/api/credential/'.length))

    entry.id = id
    if (Object.prototype.hasOwnProperty.call(creds, id)) {
      delete creds[id]
      saveCreds()
    }
    status = 200
    send(status, { ok: true })
  }
  else {
    status = 404
    send(status, { error: 'not found' })
  }
  entry.status = status
  logReq(entry)
})

server.on('error', err => {
  console.error(err.message)
  process.exit(1)
})
server.listen(port, '127.0.0.1', () => {
  const addr = server.address()
  const tmp = readyFile + '.' + process.pid

  Fs.writeFileSync(tmp, JSON.stringify({ pid: process.pid, port: addr.port }), { mode: 0o600 })
  Fs.renameSync(tmp, readyFile)
})
const stop = () => {
  server.close(() => process.exit(0))
  setTimeout(() => process.exit(0), 300).unref()
}
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
EOF

cat >"$TRICH_CHECK_FAKE_RUNTIME" <<'EOF'
import { spawn } from 'node:child_process'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Path from 'node:path'

const kind = process.argv[2]
const args = process.argv.slice(3)
const state = process.env.FAKE_RUNTIME_STATE_DIR || '/tmp/trich-opencode-fake-state'

Fs.mkdirSync(state, { recursive: true, mode: 0o700 })
const callsFile = Path.join(state, 'calls.jsonl')
const containersFile = Path.join(state, 'containers.json')
const imagesFile = Path.join(state, 'images.json')

function appendCall() {
  Fs.appendFileSync(callsFile, JSON.stringify({ kind, argv: args }) + '\n', { mode: 0o600 })
}
function readJson(file, fallback) {
  try {
    return JSON.parse(Fs.readFileSync(file, 'utf8'))
  }
  catch {
    return fallback
  }
}
function writeJson(file, value) {
  const tmp = file + '.' + process.pid

  Fs.writeFileSync(tmp, JSON.stringify(value, null, 2) + '\n', { mode: 0o600 })
  Fs.renameSync(tmp, file)
}
function containers() {
  return readJson(containersFile, {})
}
function writeContainers(c) {
  writeJson(containersFile, c)
}
function images() {
  return readJson(imagesFile, [])
}
function fail(msg, code = 1) {
  process.stderr.write(msg + '\n')
  process.exit(code)
}
function sleep(ms) {
  return new Promise(r => setTimeout(r, ms))
}
async function main() {
  appendCall()
  if (args.length == 0)
    return
  const cmd = args[0]

  if (cmd == 'image' && args[1] == 'inspect') {
    const image = args[2]

    if (images().includes(image)) {
      process.stdout.write(JSON.stringify([{ RepoTags: [ image ] }]) + '\n')
      return
    }
    fail('Error: No such image: ' + image)
  }
  if (cmd == 'build') {
    if (process.env.FAKE_BUILD_FAIL == '1')
      fail('simulated image build failure', 42)
    let tag = null
    let context = null

    for (let i = 1; i < args.length; i++) {
      if (args[i] == '-t' && i + 1 < args.length) {
        tag = args[++i]
        continue
      }
      if (args[i].startsWith('-'))
        continue
      context = args[i]
    }
    if (tag == null || context == null)
      fail('fake build: missing -t or context', 2)
    const imgs = images()

    if (imgs.includes(tag) == false)
      imgs.push(tag)
    writeJson(imagesFile, imgs)
    process.stdout.write('fake build ' + tag + ' from ' + context + '\n')
    return
  }
  if (cmd == 'run') {
    const opts = { labels: {}, volumes: [], envSpec: [], entrypoint: null, init: false, rm: false, name: null, publish: null }
    let i = 1

    for (; i < args.length; i++) {
      const a = args[i]

      if (a == '-d' || a == '--detach')
        continue
      if (a == '--rm') {
        opts.rm = true
        continue
      }
      if (a == '--name') {
        opts.name = args[++i]
        continue
      }
      if (a == '-p' || a == '--publish') {
        opts.publish = args[++i]
        continue
      }
      if (a == '--label') {
        const kv = args[++i] || ''
        const idx = kv.indexOf('=')

        opts.labels[ idx < 0 ? kv : kv.slice(0, idx) ] = idx < 0 ? '' : kv.slice(idx + 1)
        continue
      }
      if (a == '-v' || a == '--volume') {
        opts.volumes.push(args[++i])
        continue
      }
      if (a == '-e' || a == '--env') {
        opts.envSpec.push(args[++i])
        continue
      }
      if (a == '--init') {
        opts.init = true
        continue
      }
      if (a == '--entrypoint') {
        opts.entrypoint = args[++i]
        continue
      }
      if (a == '--memory' || a == '--memory-swap' || a == '--pids-limit') {
        opts[ a.slice(2).replace(/-/g, '_') ] = args[++i]
        continue
      }
      if (a.startsWith('-'))
        fail('fake run: unsupported option ' + a, 2)
      opts.image = a
      opts.cmd = args.slice(i + 1)
      break
    }
    if (!opts.name || !opts.image || !opts.publish)
      fail('fake run: missing name/image/publish', 2)
    const cs = containers()

    if (Object.prototype.hasOwnProperty.call(cs, opts.name))
      fail('Error response from daemon: Conflict. The container name "/' + opts.name + '" is already in use', 125)
    const env = {}

    for (const spec of opts.envSpec) {
      const idx = spec.indexOf('=')

      if (idx >= 0)
        env[ spec.slice(0, idx) ] = spec.slice(idx + 1)
      else if (Object.prototype.hasOwnProperty.call(process.env, spec))
        env[ spec ] = process.env[ spec ]
      else
        env[ spec ] = ''
    }
    const parts = String(opts.publish).split(':')
    let hostPort = 0

    if (parts.length == 3 && parts[1] != '')
      hostPort = Number(parts[1])
    if (Number.isInteger(hostPort) == false || hostPort < 0)
      fail('fake run: bad publish ' + opts.publish, 2)
    const readyFile = Path.join(state, 'server-' + opts.name + '.ready')

    try { Fs.unlinkSync(readyFile) } catch {}
    const child = spawn(process.execPath, [ process.env.TRICH_CHECK_FAKE_SERVER ], {
      detached: true,
      stdio: 'ignore',
      env: {
        ...process.env,
        FAKE_SERVER_STATE: state,
        FAKE_SERVER_NAME: opts.name,
        FAKE_SERVER_PORT: String(hostPort),
        FAKE_SERVER_PASSWORD: env.OPENCODE_PASSWORD || '',
      },
    })
    let exited = false

    child.once('exit', () => { exited = true })
    child.unref()
    let ready = null
    const deadline = Date.now() + 5000

    while (Date.now() < deadline) {
      try {
        ready = JSON.parse(Fs.readFileSync(readyFile, 'utf8'))
        break
      }
      catch {
      }
      if (exited)
        fail('fake server exited before ready', 125)
      await sleep(50)
    }
    if (!ready)
      fail('fake server did not become ready', 125)
    const extraLog = process.env.FAKE_LOG_SECRET || ''
    const logs = 'fake-opencode listening\nsecret-check:' + (env.OPENCODE_PASSWORD || '') + '\n'
      + (extraLog ? 'custom-secret-check:' + extraLog + '\n' : '')

    cs[opts.name] = {
      name: opts.name,
      status: 'running',
      pid: ready.pid,
      port: ready.port,
      labels: opts.labels,
      volumes: opts.volumes,
      argv: args.slice(),
      env,
      image: opts.image,
      cmd: opts.cmd,
      entrypoint: opts.entrypoint,
      init: opts.init,
      publish: opts.publish,
      rm: opts.rm,
      logs,
      kind,
    }
    writeContainers(cs)
    process.stdout.write(Crypto.createHash('sha256').update(opts.name).digest('hex').slice(0, 12) + '\n')
    return
  }
  if (cmd == 'port') {
    const name = args[1]
    const rec = containers()[name]

    if (!rec || rec.status != 'running')
      fail('Error: No such container: ' + name)
    if (process.env.FAKE_BAD_PORT == '1')
      process.stdout.write('0.0.0.0:' + rec.port + '\n')
    else
      process.stdout.write('127.0.0.1:' + rec.port + '\n')
    return
  }
  if (cmd == 'inspect') {
    let format = ''
    let name = null

    for (let i = 1; i < args.length; i++) {
      if (args[i].startsWith('--format='))
        format = args[i].slice('--format='.length)
      else if (args[i] == '--format' || args[i] == '-f')
        format = args[++i] || ''
      else if (args[i].startsWith('-') == false)
        name = args[i]
    }
    const rec = name ? containers()[name] : null

    if (!rec)
      fail('Error: No such object: ' + name)
    if (format == '{{json .}}')
      process.stdout.write(JSON.stringify({
        State: { Status: rec.status, Pid: rec.pid },
        Config: { Labels: rec.labels || {} },
      }) + '\n')
    else if (format.includes('.State.Status'))
      process.stdout.write(rec.status + '\n')
    else if (format.includes('.State.Pid'))
      process.stdout.write(String(rec.pid) + '\n')
    else if (format.includes('.Config.Labels'))
      process.stdout.write(JSON.stringify(rec.labels || {}) + '\n')
    else
      fail('fake inspect: unsupported format ' + format, 2)
    return
  }
  if (cmd == 'logs') {
    const name = args[args.length - 1]
    const rec = containers()[name]

    if (!rec)
      fail('Error: No such container: ' + name)
    process.stdout.write(rec.logs || '')
    return
  }
  if (cmd == 'stop') {
    const name = args[args.length - 1]
    const cs = containers()
    const rec = cs[name]

    if (!rec)
      fail('Error: No such container: ' + name)
    try { process.kill(rec.pid, 'SIGTERM') } catch {}
    rec.status = 'exited'
    if (rec.rm)
      delete cs[name]
    writeContainers(cs)
    return
  }
  if (cmd == 'rm') {
    const name = args[args.length - 1]
    const force = args.includes('-f') || args.includes('--force')
    const cs = containers()
    const rec = cs[name]

    if (!rec) {
      if (force) return
      fail('Error: No such container: ' + name)
    }
    try { process.kill(rec.pid, 'SIGTERM') } catch {}
    delete cs[name]
    writeContainers(cs)
    return
  }
  if (cmd == 'ps') {
    const filters = []
    let all = false

    for (let i = 1; i < args.length; i++) {
      const a = args[i]

      if (a == '-a' || a == '--all') {
        all = true
        continue
      }
      if (a == '--filter' || a == '-f') {
        const kv = args[++i] || ''

        if (kv.startsWith('label='))
          filters.push(kv.slice('label='.length))
        continue
      }
      if (a.startsWith('--filter=')) {
        const kv = a.slice('--filter='.length)

        if (kv.startsWith('label='))
          filters.push(kv.slice('label='.length))
        continue
      }
      if (a == '--format' || a == '-f')
        i++
    }
    const cs = containers()
    const names = []

    for (const name of Object.keys(cs).sort()) {
      const rec = cs[name]

      if (all == false && rec.status != 'running')
        continue
      const labels = rec.labels || {}
      let matched = true

      for (const f of filters) {
        const idx = f.indexOf('=')

        if (idx < 0) {
          if (Object.prototype.hasOwnProperty.call(labels, f) == false)
            matched = false
        }
        else {
          const k = f.slice(0, idx)
          const v = f.slice(idx + 1)

          if (labels[k] !== v)
            matched = false
        }
      }
      if (matched)
        names.push(name)
    }
    process.stdout.write(names.length > 0 ? names.join('\n') + '\n' : '')
    return
  }
  fail('fake runtime: unsupported command ' + cmd, 2)
}
main().catch(err => {
  process.stderr.write(String(err && err.message || err) + '\n')
  process.exit(1)
})
EOF

cat >"$TMP/fake-native" <<'EOF'
#!/bin/bash
out="${FAKE_NATIVE_OUT:?FAKE_NATIVE_OUT required}"
{
  printf 'ENV %s\n' "${TRICH_OPENCODE_AUTH-}"
  printf 'HAS_PW %s\n' "$([ -n "${OPENCODE_PASSWORD-}" ] && echo yes || echo no)"
  for a in "$@"; do
    printf 'ARG %s\n' "$a"
  done
} > "$out"
if [ -n "${FAKE_NATIVE_WAIT:-}" ]; then
  trap 'printf term > "$FAKE_NATIVE_WAIT"; exit 143' TERM INT
  while :; do sleep 0.2; done
fi
exit "${FAKE_NATIVE_EXIT:-0}"
EOF
chmod +x "$TMP/fake-native"

# Fake runtime shims (docker and podman are the same Node script, selected by
# basename). Use absolute node path from TRICH_CHECK_NODE so PATH can be tight.
RUNDIR="$TMP/bin-docker"
PODDIR="$TMP/bin-podman"
MINBIN="$TMP/minbin"
mkdir -p "$RUNDIR" "$PODDIR" "$MINBIN"
cat >"$RUNDIR/docker" <<'EOF'
#!/bin/sh
if [ -n "${TRICH_CHECK_FAKE_BIN-}" ]; then
  exec "$TRICH_CHECK_FAKE_BIN" "${0##*/}" "$@"
fi
exec "$TRICH_CHECK_NODE" "$TRICH_CHECK_FAKE_RUNTIME" "${0##*/}" "$@"
EOF
cp "$RUNDIR/docker" "$PODDIR/podman"
chmod +x "$RUNDIR/docker" "$PODDIR/podman"
for cmd in bash env sh node dirname find touch; do
  p=$(command -v "$cmd" 2>/dev/null || true)
  if [ -n "$p" ]; then
    ln -sf "$p" "$MINBIN/$cmd"
  fi
done

export HOME="$HOME_FAKE"
export PATH="$RUNDIR:$PATH"

# 1. Static checks and --help.
node --check "$MJS" || fail "node --check failed"
bash -n "$LAUNCHER" || fail "bash -n wrapper failed"
bash -n "$REPO_ROOT/bin/oc-ensure" || fail "bash -n oc-ensure failed"
node --check "$REPO_ROOT/bin/trich-subsession.mjs" || fail "node --check trich-subsession.mjs failed"
node --check "$REPO_ROOT/bin/trich-subsession-lib.mjs" || fail "node --check trich-subsession-lib.mjs failed"
[ -x "$REPO_ROOT/bin/oc-ensure" ] || fail "missing executable bin/oc-ensure"
[ -f "$REPO_ROOT/docker/opencode/Dockerfile" ] || fail "missing docker/opencode/Dockerfile"
[ -f "$REPO_ROOT/docker/opencode/opencode-version.json" ] || fail "missing opencode-version.json"
grep -q '"version": "2.4.4"' "$REPO_ROOT/docker/opencode/opencode-version.json" \
  || fail "opencode-version.json version mismatch"
grep -qF 'COPY docker/opencode/opencode-version.json /tmp/opencode-version.json' \
  "$REPO_ROOT/docker/opencode/Dockerfile" || fail "Dockerfile does not read trich-owned opencode version"
grep -qF -- '--version "$OPENCODE_VERSION"' "$REPO_ROOT/docker/opencode/Dockerfile" \
  || fail "Dockerfile does not use opencode version file"
grep -qF 'COPY docker/opencode/bin /usr/local/bin' "$REPO_ROOT/docker/opencode/Dockerfile" \
  || fail "Dockerfile context-root bin copy missing"
grep -qF 'COPY --chown=matt:matt bin/trich-subsession.mjs bin/trich-subsession-lib.mjs /opt/trich/bin/' \
  "$REPO_ROOT/docker/opencode/Dockerfile" || fail "Dockerfile subsession copy missing"
grep -qF 'npm ci --prefix /opt/trich --omit=dev --ignore-scripts' \
  "$REPO_ROOT/docker/opencode/Dockerfile" || fail "Dockerfile npm ci missing"
grep -qF 'exec node /opt/trich/bin/trich-subsession.mjs' \
  "$REPO_ROOT/docker/opencode/bin/subsession" || fail "subsession wrapper path wrong"
if grep -RqF '/home/matt/src/bred' "$REPO_ROOT/docker/opencode" \
   "$REPO_ROOT/bin/trich-subsession.mjs" "$REPO_ROOT/bin/trich-subsession-lib.mjs" \
   "$REPO_ROOT/bin/oc-ensure"; then
  fail "dev image inputs still reference /home/matt/src/bred"
fi
node - "$REPO_ROOT/docker/opencode/package.json" "$REPO_ROOT/docker/opencode/package-lock.json" <<'EOF' || fail "opencode client npm pin invalid"
const fs = require('fs')
const [ pkgF, lockF ] = process.argv.slice(2)
const pkg = JSON.parse(fs.readFileSync(pkgF, 'utf8'))
const lock = JSON.parse(fs.readFileSync(lockF, 'utf8'))
if (pkg.dependencies?.['@opencode/client'] !== '2.4.4') process.exit(1)
if (lock.packages?.['node_modules/@opencode/client']?.version !== '2.4.4') process.exit(1)
if (!String(lock.packages['node_modules/@opencode/client'].integrity || '').startsWith('sha512-')) process.exit(1)
EOF
[ -f "$REPO_ROOT/.dockerignore" ] || fail "missing .dockerignore"
for pat in '*' '!docker' 'docker/*' '!docker/opencode' '!docker/opencode/**' \
           '!bin' 'bin/*' '!bin/trich-subsession.mjs' '!bin/trich-subsession-lib.mjs'; do
  grep -qxF -- "$pat" "$REPO_ROOT/.dockerignore" || fail ".dockerignore missing allowlist rule $pat"
done
if grep -Eq '^![^#]*(out|\.git|node_modules|\.local|restore\.json|package\.json)' "$REPO_ROOT/.dockerignore"; then
  fail ".dockerignore allowlists sensitive path"
fi
"$LAUNCHER" --help >"$TMP/help.out" || fail "--help exited nonzero"
grep -q '^usage: trich-opencode ' "$TMP/help.out" || fail "--help missing usage"
for opt in run status stop logs --runtime --cwd --context-id --port \
           --runtime-kind --image --native-bin --opencode-bin --json -n --help; do
  grep -q -- "$opt" "$TMP/help.out" || fail "--help missing $opt"
done
pass "--help + static syntax checks + Trich-owned image inputs/npm pin/.dockerignore allowlist"

# 2. Argument and runtime path validation (symlink, mode).
mkdir -p "$TMP/rt-link-target"
chmod 700 "$TMP/rt-link-target"
ln -s "$TMP/rt-link-target" "$TMP/rt-link"
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-sec" FAKE_NATIVE_OUT="$TMP/native-sec" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$TMP/rt-link" --cwd "$WORK" -- --exit-after-ready \
  >"$TMP/lnk.out" 2>"$TMP/lnk.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "symlink runtime accepted"
grep -qi 'symlink\|not a directory' "$TMP/lnk.err" || { cat "$TMP/lnk.err" >&2; fail "symlink runtime message missing"; }

mkdir -p "$TMP/rt-mode"
chmod 755 "$TMP/rt-mode"
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-sec" FAKE_NATIVE_OUT="$TMP/native-sec" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$TMP/rt-mode" --cwd "$WORK" -- --exit-after-ready \
  >"$TMP/mode.out" 2>"$TMP/mode.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "mode 0755 runtime exit $rc != 2"
grep -q '0700' "$TMP/mode.err" || fail "mode refusal message missing 0700"

set +e
"$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime-kind bogus >"$TMP/kind.out" 2>"$TMP/kind.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "bad --runtime-kind exit $rc != 2"
set +e
"$LAUNCHER" run --native-bin "$TMP/fake-native" --port 0 >"$TMP/portbad.out" 2>"$TMP/portbad.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "bad --port exit $rc != 2"
set +e
"$LAUNCHER" nope >"$TMP/cmd.out" 2>"$TMP/cmd.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "unknown command exit $rc != 2"
# No container runtime on PATH: actionable error, no runtime/state created.
set +e
HOME="$HOME_FAKE" PATH="$MINBIN" FAKE_RUNTIME_STATE_DIR="$TMP/state-noruntime" \
  FAKE_NATIVE_OUT="$TMP/native-noruntime" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$TMP/rt-noruntime" \
  --cwd "$WORK" --context-id ctx-nort -- --exit-after-ready \
  >"$TMP/noruntime.out" 2>"$TMP/noruntime.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "missing runtime unexpectedly succeeded"
grep -q 'no container runtime available' "$TMP/noruntime.err" || fail "missing runtime message missing"
grep -q 'docker\|podman' "$TMP/noruntime.err" || fail "missing runtime actionable hint"
[ ! -e "$TMP/rt-noruntime" ] || fail "missing runtime created runtime dir"
# status on a missing runtime is read-only/stopped (exit 1).
set +e
"$LAUNCHER" status --runtime "$TMP/rt-missing" >"$TMP/status-missing.out" 2>"$TMP/status-missing.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "missing runtime status exit $rc != 1"
grep -q '^not running ' "$TMP/status-missing.out" || fail "missing runtime status message"
[ ! -e "$TMP/rt-missing" ] || fail "status created missing runtime dir"
pass "argument errors + symlink/mode runtime refusal + missing runtime error"

# 3. Main run: docker auto, image ensure, Trich-style args/mounts/config,
#    loopback publish/port discovery, auth wait, credential 409 reseed,
#    fake native URL/token env, secret non-leak.
STATE1="$TMP/state1"
RT1="$TMP/rt1"
NATIVE1="$TMP/native1"
mkdir -p "$STATE1"
chmod 700 "$STATE1"
PASSWORD_FILE="$RT1/opencode/password"
SERVER_JSON="$RT1/opencode/server.json"
LOG_FILE="$RT1/opencode/opencode.log"

set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" FAKE_NATIVE_OUT="$NATIVE1" \
  FAKE_INFO_FAILS=2 FAKE_PREBUILT_CRED=cred_legacy_test \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT1" --cwd "$WORK" --context-id ctx-a -- --exit-after-ready --width 640 \
  >"$TMP/run1.out" 2>"$TMP/run1.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/run1.out" "$TMP/run1.err" >&2; fail "main run exit $rc"; }
grep -q '^trich-opencode: started container=' "$TMP/run1.err" || fail "started notice missing"
[ -d "$RT1" ] || fail "runtime dir missing"
[ "$(stat -c %a "$RT1")" = 700 ] || fail "runtime mode not 700"
[ -d "$RT1/opencode" ] || fail "metadata dir missing"
[ "$(stat -c %a "$RT1/opencode")" = 700 ] || fail "metadata dir mode not 700"
for f in server.json password opencode.log; do
  [ -f "$RT1/opencode/$f" ] || fail "missing metadata file $f"
  [ "$(stat -c %a "$RT1/opencode/$f")" = 600 ] || fail "$f mode not 600"
done
[ "$(stat -c %a "$RT1/opencode-data")" = 700 ] || fail "private data dir mode not 700"
PASSWORD=$(cat "$PASSWORD_FILE")
[ -n "$PASSWORD" ] || fail "password file empty"
BASIC=$(node -e 'process.stdout.write(Buffer.from("opencode:" + process.argv[1]).toString("base64"))' -- "$PASSWORD")
node - "$SERVER_JSON" "$PASSWORD" <<'EOF' || fail "server.json schema/secret check failed"
const fs = require('fs')
const [ file, password ] = process.argv.slice(2)
const raw = fs.readFileSync(file, 'utf8')
const m = JSON.parse(raw)
const fail = (msg) => { console.error(msg); process.exit(1) }
for (const k of [ 'url', 'port', 'pid', 'container', 'runtime', 'work', 'context', 'image', 'version' ])
  if (!(k in m)) fail('missing field ' + k)
if (m.runtime !== 'docker') fail('runtime != docker')
if (m.image !== 'trich-code') fail('image != trich-code')
if (m.version !== '2.4.4') fail('version != 2.4.4: ' + m.version)
if (m.context !== 'ctx-a') fail('context mismatch')
if (m.url !== 'http://127.0.0.1:' + m.port) fail('url not loopback/matching port')
if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(m.url)) fail('url not loopback')
if (typeof m.pid !== 'number' || m.pid <= 0) fail('pid invalid')
if (JSON.stringify(m).includes(password)) fail('password in server.json')
if (JSON.stringify(m).includes('sk-test-secret-key-1')) fail('auth key in server.json')
EOF

node - "$STATE1/calls.jsonl" "$RT1" "$WORK" "$HOME_FAKE" "$SERVER_JSON" "$PASSWORD" "$REPO_ROOT" <<'EOF' || fail "run args/mounts/config check failed"
const fs = require('fs')
const [ callsPath, rt, work, home, serverPath, password, repoRoot ] = process.argv.slice(2)
const calls = fs.readFileSync(callsPath, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const fail = (m) => { console.error(m); process.exit(1) }
const meta = JSON.parse(fs.readFileSync(serverPath, 'utf8'))
const runs = calls.filter(c => c.argv[0] === 'run')
if (runs.length !== 1) fail('expected 1 docker run call, got ' + runs.length)
const run = runs[0]
if (run.kind !== 'docker') fail('run kind != docker')
const args = run.argv
const joined = args.join('\n')
if (joined.includes(password)) fail('password leaked into docker argv')
if (joined.includes('sk-test-secret-key-1') || joined.includes('sk-other-secret-key-2')) fail('auth key leaked into argv')
if (!args.includes('-d') || !args.includes('--rm')) fail('missing -d/--rm')
const nameIdx = args.indexOf('--name')
if (nameIdx < 0 || args[nameIdx + 1] !== meta.container) fail('--name missing/mismatch')
const pubIdx = args.indexOf('-p')
if (pubIdx < 0 || args[pubIdx + 1] !== '127.0.0.1::4096') fail('loopback ephemeral publish missing: ' + args[pubIdx + 1])
const memIdx = args.indexOf('--memory')
if (memIdx < 0 || args[memIdx + 1] !== '8g') fail('--memory cap missing/mismatch')
if (args.indexOf('--memory-swap') < 0 || args[args.indexOf('--memory-swap') + 1] !== '8g') fail('--memory-swap cap missing/mismatch')
if (args.indexOf('--pids-limit') < 0 || args[args.indexOf('--pids-limit') + 1] !== '4096') fail('--pids-limit cap missing/mismatch')
const labels = {}
for (let i = 0; i < args.length; i++)
  if (args[i] === '--label') {
    const kv = args[i + 1] || ''
    const eq = kv.indexOf('=')
    labels[kv.slice(0, eq)] = kv.slice(eq + 1)
  }
for (const [ k, v ] of [ [ 'trich.opencode', '1' ], [ 'trich.code', '1' ], [ 'trich.component', 'opencode' ], [ 'trich.context', 'ctx-a' ], [ 'trich.work', work ] ])
  if (labels[k] !== v) fail('label ' + k + '=' + labels[k] + ' != ' + v)
if (!labels['trich.runtime'] || !/^[0-9a-f]{16}$/.test(labels['trich.runtime'])) fail('trich.runtime label missing/short')
if (!labels['trich.pid'] || !/^\d+$/.test(labels['trich.pid'])) fail('trich.pid label missing')
const vols = []
for (let i = 0; i < args.length; i++)
  if (args[i] === '-v') vols.push(args[i + 1])
if (!vols.includes(work + ':' + work) && !vols.includes(work + ':' + work + ':rw')) fail('same-path workspace rw mount missing: ' + vols.join(','))
if (vols.some(v => v.endsWith(':/work') || v.includes(':/work:'))) fail('workspace mounted at /work')
const wt = vols.find(v => v.includes(':' + home + '/worktrees/') || v.startsWith(home + '/worktrees/'))
if (!wt) fail('worktree root same-path mount missing')
const wtSrc = wt.split(':')[0]
if (wt !== wtSrc + ':' + wtSrc && wt !== wtSrc + ':' + wtSrc + ':rw') fail('worktree root not same-path rw: ' + wt)
if (!vols.includes(rt + '/opencode-data:/home/matt/.local/share/opencode') && !vols.includes(rt + '/opencode-data:/home/matt/.local/share/opencode:rw')) fail('private data dir mount missing/wrong')
if (!vols.includes(home + '/.local/share/opencode/auth.json:/home/matt/.local/share/opencode/auth.json:ro')) fail('auth.json ro mount missing/wrong')
const envs = []
for (let i = 0; i < args.length; i++)
  if (args[i] === '-e') envs.push(args[i + 1])
function envVal(key) {
  const found = envs.find(e => e === key || e.startsWith(key + '='))
  if (found === undefined) return undefined
  return found === key ? null : found.slice(key.length + 1)
}
if (envVal('BRED_WORKTREE_ROOT') !== wtSrc) fail('BRED_WORKTREE_ROOT mismatch')
if (envVal('BRED_WORKSPACE') !== 'ctx-a') fail('BRED_WORKSPACE mismatch')
if (envs.includes('EXA_API_KEY') == false) fail('EXA_API_KEY env not forwarded')
if (envVal('OPENCODE_WEBSEARCH_PROVIDER') !== 'exa') fail('websearch provider env wrong')
if (envVal('OPENCODE_ENABLE_EXA') !== 'true') fail('exa enable env wrong')
if (envVal('OPENCODE_LOG_LEVEL') !== 'DEBUG') fail('log level env wrong')
const pw = envs.find(e => e.startsWith('OPENCODE_PASSWORD'))
if (pw !== 'OPENCODE_PASSWORD') fail('OPENCODE_PASSWORD must be env-name-only (got ' + pw + ')')
const cfgRaw = envVal('OPENCODE_CONFIG_CONTENT')
if (!cfgRaw) fail('OPENCODE_CONFIG_CONTENT missing')
const cfg = JSON.parse(cfgRaw)
if (cfg.websearch?.provider !== 'exa') fail('config websearch provider')
if (cfg.permission?.read?.['/home/matt/.local/share/opencode/auth.json'] !== 'deny') fail('config auth read deny missing')
for (const b of [ 'docker *', 'podman *', 'docker-compose *', 'nerdctl *' ])
  if (cfg.permission?.bash?.[b] !== 'deny') fail('config bash deny missing ' + b)
if (!cfg.references || !cfg.references.workspace) fail('config references missing')
if (args.includes('--init')) fail('default image entrypoint run must not pass --init (double init)')
if (args.includes('--entrypoint')) fail('default image entrypoint run must not override --entrypoint')
const imageIdx = args.indexOf('trich-code')
if (imageIdx < 0) fail('image missing')
if (args.slice(imageIdx + 1).join(' ') !== 'serve --hostname=0.0.0.0 --port=4096') fail('serve args mismatch: ' + args.slice(imageIdx + 1).join(' '))
const imgs = calls.filter(c => c.argv[0] === 'image' || c.argv[0] === 'build')
if (!calls.some(c => c.argv[0] === 'image' && c.argv[1] === 'inspect' && c.argv[2] === 'trich-code')) fail('image inspect hook missing')
const b = calls.find(c => c.argv[0] === 'build')
if (!b) fail('image build ensure hook missing')
if (!b.argv.includes('-t') || b.argv[b.argv.indexOf('-t') + 1] !== 'trich-code') fail('build tag wrong')
const fIdx = b.argv.indexOf('-f')
if (fIdx < 0 || !b.argv[fIdx + 1].replace(/\/$/, '').endsWith('/docker/opencode/Dockerfile')) fail('build dockerfile wrong: ' + b.argv.slice(fIdx, fIdx + 2).join(' '))
if (b.argv[b.argv.length - 1].replace(/\/$/, '') !== repoRoot.replace(/\/$/, '')) fail('build context wrong: ' + b.argv[b.argv.length - 1] + ' != ' + repoRoot)
EOF

# The previous node block uses REQS_FILE only if set; inspect credential/request
# state separately with the container name.
CONTAINER1=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$SERVER_JSON")
node - "$STATE1" "$CONTAINER1" <<'EOF' || fail "credential seed / auth wait check failed"
const fs = require('fs')
const path = require('path')
const [ state, name ] = process.argv.slice(2)
const fail = (m) => { console.error(m); process.exit(1) }
const reqs = fs.readFileSync(path.join(state, 'requests-' + name + '.jsonl'), 'utf8')
  .trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const info = reqs.filter(r => r.path === '/api/info')
if (info.length < 3) fail('expected /api/info retries after 503, got ' + info.length)
if (!info.every(r => r.authOk === true)) fail('health check not Basic authenticated')
if (!info.some(r => r.status === 503) || info[info.length - 1].status !== 200) fail('/api/info wait/200 mismatch')
const creds = reqs.filter(r => r.path.startsWith('/api/credential'))
const testSeq = creds.filter(r => r.id === 'cred_legacy_test').map(r => r.method + ':' + r.status)
if (testSeq.join(',') !== 'POST:409,DELETE:200,POST:201') fail('409/delete/repost sequence wrong: ' + testSeq.join(','))
const other = creds.filter(r => r.id === 'cred_legacy_other').map(r => r.method + ':' + r.status)
if (other.join(',') !== 'POST:201') fail('other credential seed wrong: ' + other.join(','))
const stored = JSON.parse(fs.readFileSync(path.join(state, 'credentials-' + name + '.json'), 'utf8'))
if (stored.cred_legacy_test?.value?.key !== 'sk-test-secret-key-1') fail('test key not reseeded')
if (stored.cred_legacy_other?.value?.key !== 'sk-other-secret-key-2') fail('other key not seeded')
if (stored.cred_legacy_oauth) fail('oauth credential should not be seeded')
EOF

# Fake native-bin receives URL/token env only; no OPENCODE_PASSWORD in env.
node - "$NATIVE1" "$SERVER_JSON" "$PASSWORD" "$RT1" "$WORK" <<'EOF' || fail "native-bin args/env check failed"
const fs = require('fs')
const [ file, serverPath, password, rt, work ] = process.argv.slice(2)
const fail = (m) => { console.error(m); process.exit(1) }
const lines = fs.readFileSync(file, 'utf8').trim().split('\n')
const env = lines.find(l => l.startsWith('ENV '))?.slice(4)
const hasPw = lines.find(l => l.startsWith('HAS_PW '))?.slice(7)
const args = lines.filter(l => l.startsWith('ARG ')).map(l => l.slice(4))
const meta = JSON.parse(fs.readFileSync(serverPath, 'utf8'))
if (env !== 'opencode:' + password) fail('TRICH_OPENCODE_AUTH mismatch')
if (hasPw !== 'no') fail('OPENCODE_PASSWORD leaked into native env')
const expectPrefix = [ '--runtime', rt, '--cwd', work, '--opencode-url', meta.url, '--opencode-token-env', 'TRICH_OPENCODE_AUTH' ]
for (let i = 0; i < expectPrefix.length; i++)
  if (args[i] !== expectPrefix[i]) fail('native arg ' + i + ' mismatch: ' + args[i])
if (args.slice(expectPrefix.length).join(' ') !== '--exit-after-ready --width 640') fail('forwarded args mismatch: ' + args.join(' '))
EOF

# Secret non-leak across all launcher output/log/metadata.
assert_no_secrets() {
  label=$1
  shift
  for f in "$@"; do
    [ -e "$f" ] || continue
    if grep -Fq -- "$PASSWORD" "$f" 2>/dev/null; then fail "$label leaked password into $f"; fi
    if grep -Fq -- "opencode:$PASSWORD" "$f" 2>/dev/null; then fail "$label leaked auth env into $f"; fi
    if grep -Fq -- "$BASIC" "$f" 2>/dev/null; then fail "$label leaked Basic auth into $f"; fi
    if grep -Fq -- "sk-test-secret-key-1" "$f" 2>/dev/null; then fail "$label leaked test key into $f"; fi
    if grep -Fq -- "sk-other-secret-key-2" "$f" 2>/dev/null; then fail "$label leaked other key into $f"; fi
  done
}
assert_no_secrets "main run" "$TMP/run1.out" "$TMP/run1.err" "$SERVER_JSON" "$LOG_FILE"
grep -q 'secret-check:\[redacted\]' "$LOG_FILE" || fail "container log secret not redacted in opencode.log"

# Container survives host exit and remains running in fake state.
node - "$STATE1/containers.json" "$CONTAINER1" <<'EOF' || fail "container did not outlive host"
const fs = require('fs')
const [ file, name ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(file, 'utf8'))[name]
if (!c) process.exit(1)
if (c.status !== 'running') process.exit(1)
if (c.env.OPENCODE_PASSWORD === undefined) process.exit(1)
EOF
CONTAINER_PW=$(node -e 'const fs=require("fs");const [f,n]=process.argv.slice(1);process.stdout.write(JSON.parse(fs.readFileSync(f,"utf8"))[n].env.OPENCODE_PASSWORD)' "$STATE1/containers.json" "$CONTAINER1")
[ "$CONTAINER_PW" = "$PASSWORD" ] || fail "container env OPENCODE_PASSWORD != metadata password"
pass "main run: ensure hook, Trich args/mounts/config, auth wait, 409 seed, native env, non-leak"

# 4. Reuse live container with cwd-default work + explicit same; mismatches exit 2.
set +e
(
  cd "$WORK"
  FAKE_RUNTIME_STATE_DIR="$STATE1" FAKE_NATIVE_OUT="$NATIVE1" \
    "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT1" --context-id ctx-a -- --exit-after-ready \
    >"$TMP/reuse1.out" 2>"$TMP/reuse1.err"
)
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/reuse1.err" >&2; fail "reuse with cwd default work failed $rc"; }
grep -q '^trich-opencode: reusing container=' "$TMP/reuse1.err" || fail "reuse notice missing"
NEW_RUNS=$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE1/calls.jsonl")
[ "$NEW_RUNS" = 1 ] || fail "reuse started a second container"
assert_no_secrets "reuse" "$TMP/reuse1.out" "$TMP/reuse1.err" "$SERVER_JSON" "$LOG_FILE"

META_BEFORE=$(sha256sum "$SERVER_JSON" | awk '{print $1}')
PW_BEFORE=$(sha256sum "$PASSWORD_FILE" | awk '{print $1}')
mkdir -p "$TMP/work-other"
chmod 700 "$TMP/work-other"

check_mismatch() {
  label=$1
  shift
  set +e
  FAKE_RUNTIME_STATE_DIR="$STATE1" FAKE_NATIVE_OUT="$TMP/native-mismatch" \
    "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT1" --context-id ctx-a "$@" -- --exit-after-ready \
    >"$TMP/mm-$label.out" 2>"$TMP/mm-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || { cat "$TMP/mm-$label.err" >&2; fail "$label mismatch exit $rc != 2"; }
  grep -q 'refusing to reuse' "$TMP/mm-$label.err" || fail "$label mismatch missing refusal"
  grep -q -- '--runtime' "$TMP/mm-$label.err" || fail "$label mismatch missing --runtime hint"
  grep -q 'stop' "$TMP/mm-$label.err" || fail "$label mismatch missing stop hint"
  [ ! -e "$TMP/native-mismatch" ] || fail "$label mismatch launched native"
  [ "$(sha256sum "$SERVER_JSON" | awk '{print $1}')" = "$META_BEFORE" ] || fail "$label mismatch changed metadata"
  [ "$(sha256sum "$PASSWORD_FILE" | awk '{print $1}')" = "$PW_BEFORE" ] || fail "$label mismatch changed password"
  assert_no_secrets "$label mismatch" "$TMP/mm-$label.out" "$TMP/mm-$label.err"
}
check_mismatch work --cwd "$TMP/work-other"
check_mismatch image --cwd "$WORK" --image custom-image
check_mismatch port --cwd "$WORK" --port 4444
# Context mismatch needs a separate invocation with different context id.
set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" FAKE_NATIVE_OUT="$TMP/native-mismatch" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT1" --cwd "$WORK" --context-id ctx-b -- --exit-after-ready \
  >"$TMP/mm-context.out" 2>"$TMP/mm-context.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || { cat "$TMP/mm-context.err" >&2; fail "context mismatch exit $rc != 2"; }
grep -q 'context' "$TMP/mm-context.err" || fail "context mismatch message missing"
grep -Fq 'ctx-b' "$TMP/mm-context.err" || fail "context mismatch requested missing"
grep -Fq 'ctx-a' "$TMP/mm-context.err" || fail "context mismatch running missing"
[ ! -e "$TMP/native-mismatch" ] || fail "context mismatch launched native"
[ "$(sha256sum "$SERVER_JSON" | awk '{print $1}')" = "$META_BEFORE" ] || fail "context mismatch changed metadata"
assert_no_secrets "context mismatch" "$TMP/mm-context.out" "$TMP/mm-context.err"
# Runtime-kind mismatch (explicit podman while live is docker).
set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" FAKE_NATIVE_OUT="$TMP/native-mismatch" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT1" --cwd "$WORK" --context-id ctx-a --runtime-kind podman -- --exit-after-ready \
  >"$TMP/mm-rkind.out" 2>"$TMP/mm-rkind.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "runtime-kind mismatch exit $rc != 2"
grep -q 'runtime' "$TMP/mm-rkind.err" || fail "runtime-kind mismatch message missing"
[ ! -e "$TMP/native-mismatch" ] || fail "runtime-kind mismatch launched native"
pass "live reuse + work/context/image/port/runtime-kind mismatch refusal"

# 5. status + logs (human and JSON).
set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" status --runtime "$RT1" >"$TMP/status1.out" 2>"$TMP/status1.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/status1.out" "$TMP/status1.err" >&2; fail "status exit $rc != 0"; }
grep -q '^running ' "$TMP/status1.out" || fail "status human missing running"
grep -Fq "container=$CONTAINER1" "$TMP/status1.out" || fail "status container missing"
grep -q 'runtime=docker' "$TMP/status1.out" || fail "status runtime missing"
grep -q 'url=http://127.0.0.1:' "$TMP/status1.out" || fail "status url missing"
grep -q 'version=2.4.4' "$TMP/status1.out" || fail "status version missing"
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" status --runtime "$RT1" --json >"$TMP/status1.json" 2>"$TMP/status1.json.err" || fail "status --json failed"
node - "$TMP/status1.json" "$CONTAINER1" "$PASSWORD" "$WORK" <<'EOF' || fail "status --json schema invalid"
const fs = require('fs')
const [ file, name, password, work ] = process.argv.slice(2)
const raw = fs.readFileSync(file, 'utf8')
const j = JSON.parse(raw)
const fail = (m) => { console.error(m); process.exit(1) }
if (j.schema !== 'trich-opencode-status/v1') fail('schema')
if (j.state !== 'running' || j.running !== true || j.healthy !== true) fail('state')
if (j.container !== name) fail('container')
if (j.runtime !== 'docker') fail('runtime')
if (!/^http:\/\/127\.0\.0\.1:\d+$/.test(j.url)) fail('url not loopback')
if (typeof j.port !== 'number' || typeof j.pid !== 'number') fail('port/pid')
if (j.work !== work) fail('work')
if (j.context !== 'ctx-a' || j.image !== 'trich-code' || j.version !== '2.4.4') fail('fields')
if (raw.includes(password) || raw.includes('sk-test-secret-key-1')) fail('secret in status json')
EOF
tail -n 2 "$LOG_FILE" >"$TMP/log-tail-expected"
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" logs --runtime "$RT1" -n 2 >"$TMP/logs2.out" 2>"$TMP/logs2.err" || fail "logs -n 2 failed"
cmp -s "$TMP/logs2.out" "$TMP/log-tail-expected" || {
  diff -u "$TMP/log-tail-expected" "$TMP/logs2.out" >&2 || true
  fail "logs tail mismatch"
}
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" logs --runtime "$RT1" >"$TMP/logs-default.out" 2>"$TMP/logs-default.err" || fail "logs default failed"
[ -s "$TMP/logs-default.out" ] || fail "logs default empty"
assert_no_secrets "status/logs" "$TMP/status1.out" "$TMP/status1.err" "$TMP/status1.json" "$TMP/status1.json.err" "$TMP/logs2.out" "$TMP/logs-default.out"
pass "status human/JSON + logs tail + secret non-leak"

# 6. Stop: verifies labels, stops/removes, cleans metadata/password, keeps log.
set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" stop --runtime "$RT1" --json >"$TMP/stop1.json" 2>"$TMP/stop1.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/stop1.json" "$TMP/stop1.err" >&2; fail "stop exit $rc != 0"; }
node - "$TMP/stop1.json" "$CONTAINER1" "$PASSWORD" <<'EOF' || fail "stop --json schema invalid"
const fs = require('fs')
const [ file, name, password ] = process.argv.slice(2)
const raw = fs.readFileSync(file, 'utf8')
const j = JSON.parse(raw)
const fail = (m) => { console.error(m); process.exit(1) }
if (j.schema !== 'trich-opencode-stop/v1') fail('schema')
if (j.stopped !== true || j.not_running !== false) fail('stopped flags')
if (j.container !== name || j.runtime !== 'docker') fail('container/runtime')
if (!Array.isArray(j.cleaned) || !j.cleaned.includes('server.json') || !j.cleaned.includes('password')) fail('cleaned')
if (raw.includes(password) || raw.includes('sk-test-secret-key-1')) fail('secret in stop json')
EOF
[ ! -e "$SERVER_JSON" ] || fail "stop kept server.json"
[ ! -e "$PASSWORD_FILE" ] || fail "stop kept password"
[ -f "$LOG_FILE" ] || fail "stop removed log"
[ "$(stat -c %a "$LOG_FILE")" = 600 ] || fail "stop changed log mode"
node - "$STATE1/calls.jsonl" "$CONTAINER1" <<'EOF' || fail "stop did not invoke runtime stop/rm"
const fs = require('fs')
const [ callsPath, name ] = process.argv.slice(2)
const calls = fs.readFileSync(callsPath, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
if (!calls.some(c => c.argv[0] === 'stop' && c.argv[c.argv.length - 1] === name)) process.exit(1)
if (!calls.some(c => c.argv[0] === 'rm' && c.argv[c.argv.length - 1] === name)) process.exit(1)
EOF
node - "$STATE1/containers.json" "$CONTAINER1" <<'EOF' || fail "stop left container in fake state"
const fs = require('fs')
const [ file, name ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(file, 'utf8'))
if (Object.prototype.hasOwnProperty.call(c, name)) process.exit(1)
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" status --runtime "$RT1" >"$TMP/status-stopped.out" 2>"$TMP/status-stopped.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "status stopped exit $rc != 1"
grep -q '^not running ' "$TMP/status-stopped.out" || fail "status stopped message"
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" status --runtime "$RT1" --json >"$TMP/status-stopped.json" || true
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.state!=="stopped"||j.running!==false) process.exit(1)' "$TMP/status-stopped.json" || fail "status stopped json"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" stop --runtime "$RT1" >"$TMP/stop2.out" 2>"$TMP/stop2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "second stop not idempotent exit $rc"
grep -q '^not running ' "$TMP/stop2.out" || fail "second stop message"
FAKE_RUNTIME_STATE_DIR="$STATE1" "$LAUNCHER" logs --runtime "$RT1" -n 1 >"$TMP/logs-after-stop.out" || fail "logs after stop failed"
assert_no_secrets "stop" "$TMP/stop1.json" "$TMP/stop1.err" "$TMP/stop2.out" "$TMP/stop2.err" "$TMP/logs-after-stop.out" "$LOG_FILE"
pass "stop verification/cleanup/idempotence + status/logs after stop"

# 7. Stale cleanup: dead container metadata cleaned and replaced on run; stop on
#    stale metadata cleans without a container.
STATE2="$TMP/state2"
RT2="$TMP/rt2"
NATIVE2="$TMP/native2"
mkdir -p "$STATE2"
chmod 700 "$STATE2"
FAKE_RUNTIME_STATE_DIR="$STATE2" FAKE_NATIVE_OUT="$NATIVE2" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT2" --cwd "$WORK" --context-id ctx-stale -- --exit-after-ready \
  >"$TMP/stale-run1.out" 2>"$TMP/stale-run1.err" || fail "stale setup run failed"
CONTAINER2=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$RT2/opencode/server.json")
OLD_PW=$(cat "$RT2/opencode/password")
node - "$STATE2/containers.json" "$CONTAINER2" <<'EOF'
const fs = require('fs')
const [ file, name ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(file, 'utf8'))
const rec = c[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete c[name]
fs.writeFileSync(file, JSON.stringify(c, null, 2) + '\n')
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE2" FAKE_NATIVE_OUT="$NATIVE2" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT2" --cwd "$WORK" --context-id ctx-stale -- --exit-after-ready \
  >"$TMP/stale-run2.out" 2>"$TMP/stale-run2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/stale-run2.out" "$TMP/stale-run2.err" >&2; fail "stale replace run failed $rc"; }
NEW_PW=$(cat "$RT2/opencode/password")
[ "$NEW_PW" != "$OLD_PW" ] || fail "stale cleanup reused old password"
grep -q 'stale' "$RT2/opencode/opencode.log" || fail "stale cleanup not logged"
RUNS2=$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE2/calls.jsonl")
[ "$RUNS2" = 2 ] || fail "stale replace did not start new container"
FAKE_RUNTIME_STATE_DIR="$STATE2" "$LAUNCHER" stop --runtime "$RT2" >/dev/null || fail "stale replace stop failed"

STATE3="$TMP/state3"
RT3="$TMP/rt3"
NATIVE3="$TMP/native3"
mkdir -p "$STATE3"
chmod 700 "$STATE3"
FAKE_RUNTIME_STATE_DIR="$STATE3" FAKE_NATIVE_OUT="$NATIVE3" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT3" --cwd "$WORK" --context-id ctx-stale-stop -- --exit-after-ready \
  >/dev/null 2>&1 || fail "stale stop setup run failed"
CONTAINER3=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$RT3/opencode/server.json")
node - "$STATE3/containers.json" "$CONTAINER3" <<'EOF'
const fs = require('fs')
const [ file, name ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(file, 'utf8'))
const rec = c[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete c[name]
fs.writeFileSync(file, JSON.stringify(c, null, 2) + '\n')
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE3" "$LAUNCHER" status --runtime "$RT3" --json >"$TMP/stale-status.json" 2>"$TMP/stale-status.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "stale status exit $rc != 2"
node - "$TMP/stale-status.json" <<'EOF' || fail "stale status json invalid"
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.state !== 'stale' || j.running !== false || j.healthy !== false) process.exit(1)
if (!String(j.reason || '').includes('not present')) process.exit(1)
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE3" "$LAUNCHER" stop --runtime "$RT3" --json >"$TMP/stale-stop.json" 2>"$TMP/stale-stop.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "stale stop exit $rc != 0"
node - "$TMP/stale-stop.json" <<'EOF' || fail "stale stop json invalid"
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.stopped !== false || j.not_running !== true) process.exit(1)
if (!Array.isArray(j.cleaned) || !j.cleaned.includes('server.json')) process.exit(1)
EOF
[ ! -e "$RT3/opencode/server.json" ] || fail "stale stop kept server.json"
[ ! -e "$RT3/opencode/password" ] || fail "stale stop kept password"
[ -f "$RT3/opencode/opencode.log" ] || fail "stale stop removed log"
pass "stale metadata/container cleanup (run replace + stop)"

# 8. Foreign container refusal: stop and run must never stop/replace it.
STATE4="$TMP/state4"
RT4="$TMP/rt4"
mkdir -p "$STATE4" "$RT4/opencode"
chmod 700 "$STATE4" "$RT4" "$RT4/opencode"
CTX4=ctx-foreign
FOREIGN_NAME=$(node -e '
const crypto=require("crypto");
const [rt,ctx]=process.argv.slice(1);
const h=parseInt(crypto.createHash("sha256").update("trich-opencode-name:"+rt+"\0"+ctx).digest("hex").slice(0,8),16)%10000000;
process.stdout.write("trich-code-"+String(h).padStart(7,"0"))
' "$RT4" "$CTX4")
node - "$STATE4/containers.json" "$FOREIGN_NAME" <<'EOF'
const fs = require('fs')
const [ file, name ] = process.argv.slice(2)
const containers = {
  [name]: {
    name,
    status: 'running',
    pid: 999999,
    port: 45999,
    labels: { 'trich.opencode': '1', 'trich.runtime': 'wrong', 'trich.context': 'ctx-foreign', 'trich.work': '/tmp/foreign' },
    volumes: [],
    env: {},
    image: 'trich-code',
    cmd: [],
    entrypoint: null,
    publish: '127.0.0.1:0:4096',
    rm: true,
    logs: '',
    kind: 'docker',
  },
}
fs.writeFileSync(file, JSON.stringify(containers, null, 2) + '\n', { mode: 0o600 })
EOF
cat >"$RT4/opencode/server.json" <<EOF
{
  "url": "http://127.0.0.1:45999",
  "port": 45999,
  "pid": 999999,
  "container": "$FOREIGN_NAME",
  "runtime": "docker",
  "work": "$WORK",
  "context": "$CTX4",
  "image": "trich-code",
  "version": "2.4.4"
}
EOF
chmod 600 "$RT4/opencode/server.json"
printf 'secret-pass\n' >"$RT4/opencode/password"
chmod 600 "$RT4/opencode/password"
: >"$RT4/opencode/opencode.log"
chmod 600 "$RT4/opencode/opencode.log"
META4_BEFORE=$(sha256sum "$RT4/opencode/server.json" | awk '{print $1}')
set +e
FAKE_RUNTIME_STATE_DIR="$STATE4" "$LAUNCHER" stop --runtime "$RT4" >"$TMP/foreign-stop.out" 2>"$TMP/foreign-stop.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "foreign stop unexpectedly succeeded"
grep -qi 'refusing to stop\|foreign\|labels' "$TMP/foreign-stop.err" || {
  cat "$TMP/foreign-stop.err" >&2
  fail "foreign stop refusal message missing"
}
[ "$(sha256sum "$RT4/opencode/server.json" | awk '{print $1}')" = "$META4_BEFORE" ] || fail "foreign stop changed metadata"
[ -f "$RT4/opencode/password" ] || fail "foreign stop removed password"
node - "$STATE4/containers.json" "$FOREIGN_NAME" "$STATE4/calls.jsonl" <<'EOF' || fail "foreign stop touched foreign container/runtime"
const fs = require('fs')
const [ cfile, name, callsFile ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(cfile, 'utf8'))
if (!c[name]) process.exit(1)
const calls = fs.readFileSync(callsFile, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
if (calls.some(x => (x.argv[0] === 'stop' || x.argv[0] === 'rm') && x.argv.includes(name))) process.exit(1)
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE4" FAKE_NATIVE_OUT="$TMP/native-foreign" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT4" --cwd "$WORK" --context-id "$CTX4" -- --exit-after-ready \
  >"$TMP/foreign-run.out" 2>"$TMP/foreign-run.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "foreign run exit $rc != 2"
grep -qi 'foreign\|not owned' "$TMP/foreign-run.err" || fail "foreign run refusal message missing"
[ ! -e "$TMP/native-foreign" ] || fail "foreign run launched native"
node - "$STATE4/containers.json" "$FOREIGN_NAME" "$STATE4/calls.jsonl" <<'EOF' || fail "foreign run touched foreign container"
const fs = require('fs')
const [ cfile, name, callsFile ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(cfile, 'utf8'))
if (!c[name]) process.exit(1)
const calls = fs.readFileSync(callsFile, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
if (calls.some(x => (x.argv[0] === 'stop' || x.argv[0] === 'rm') && x.argv.includes(name))) process.exit(1)
if (calls.some(x => x.argv[0] === 'run')) process.exit(1)
EOF
pass "foreign container never stopped/replaced (stop + run refusal)"

# 9. Image ensure failure is actionable and creates no container/state.
STATE5="$TMP/state5"
RT5="$TMP/rt5"
mkdir -p "$STATE5"
chmod 700 "$STATE5"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE5" FAKE_NATIVE_OUT="$TMP/native5" FAKE_BUILD_FAIL=1 \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT5" --cwd "$WORK" --context-id ctx-buildfail -- --exit-after-ready \
  >"$TMP/buildfail.out" 2>"$TMP/buildfail.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "build failure unexpectedly succeeded"
grep -q 'image ensure failed' "$TMP/buildfail.err" || { cat "$TMP/buildfail.err" >&2; fail "image ensure failure message missing"; }
grep -q 'build with: bin/oc-ensure\|docker build' "$TMP/buildfail.err" || fail "image ensure build hint missing"
[ ! -e "$RT5" ] || fail "image ensure failure created runtime dir"
[ ! -e "$TMP/native5" ] || fail "image ensure failure launched native"
pass "image ensure failure actionable, no runtime/container created"

# 10. Podman auto detection + direct podman build fallback.
STATE6="$TMP/state6"
RT6="$TMP/rt6"
NATIVE6="$TMP/native6"
mkdir -p "$STATE6"
chmod 700 "$STATE6"
set +e
HOME="$HOME_FAKE" PATH="$PODDIR:$MINBIN" FAKE_RUNTIME_STATE_DIR="$STATE6" FAKE_NATIVE_OUT="$NATIVE6" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT6" --cwd "$WORK" --context-id ctx-podman -- --exit-after-ready \
  >"$TMP/podman-run.out" 2>"$TMP/podman-run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/podman-run.out" "$TMP/podman-run.err" >&2; fail "podman run failed $rc"; }
node - "$RT6/opencode/server.json" "$STATE6/calls.jsonl" <<'EOF' || fail "podman server/calls invalid"
const fs = require('fs')
const [ serverFile, callsFile ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(serverFile, 'utf8'))
if (meta.runtime !== 'podman') process.exit(1)
const calls = fs.readFileSync(callsFile, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
if (!calls.every(c => c.kind === 'podman')) process.exit(1)
if (!calls.some(c => c.argv[0] === 'build' && c.argv.includes('trich-code'))) process.exit(1)
const runs = calls.filter(c => c.argv[0] === 'run')
if (runs.length !== 1) process.exit(1)
if (runs[0].argv.includes('--init') || runs[0].argv.includes('--entrypoint')) process.exit(1)
EOF
POD_PW=$(cat "$RT6/opencode/password")
assert_no_secrets "podman run" "$TMP/podman-run.out" "$TMP/podman-run.err" "$RT6/opencode/server.json" "$RT6/opencode/opencode.log"
# Podman run's password is different; scan its own secret too.
scan_file_secret() {
  file=$1
  secret=$2
  if [ -e "$file" ] && grep -Fq -- "$secret" "$file" 2>/dev/null; then
    fail "podman password leaked into $file"
  fi
}
scan_file_secret "$TMP/podman-run.out" "$POD_PW"
scan_file_secret "$TMP/podman-run.err" "$POD_PW"
scan_file_secret "$RT6/opencode/server.json" "$POD_PW"
scan_file_secret "$RT6/opencode/opencode.log" "$POD_PW"
set +e
HOME="$HOME_FAKE" PATH="$PODDIR:$MINBIN" FAKE_RUNTIME_STATE_DIR="$STATE6" "$LAUNCHER" stop --runtime "$RT6" \
  >"$TMP/podman-stop.out" 2>"$TMP/podman-stop.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "podman stop failed $rc"
[ ! -e "$RT6/opencode/server.json" ] || fail "podman stop kept server.json"
pass "podman auto detection + direct build fallback + stop"

# 11. Custom image + --opencode-bin entrypoint override (ensure hook skipped).
STATE7="$TMP/state7"
RT7="$TMP/rt7"
NATIVE7="$TMP/native7"
mkdir -p "$STATE7"
chmod 700 "$STATE7"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE7" FAKE_NATIVE_OUT="$NATIVE7" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT7" --cwd "$WORK" --context-id ctx-custom \
  --image custom-opencode --opencode-bin /usr/local/bin/opencode-x -- --exit-after-ready \
  >"$TMP/custom-run.out" 2>"$TMP/custom-run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/custom-run.err" >&2; fail "custom image run failed $rc"; }
node - "$STATE7/calls.jsonl" <<'EOF' || fail "custom image args/ensure invalid"
const fs = require('fs')
const calls = fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const run = calls.find(c => c.argv[0] === 'run')
if (!run) process.exit(1)
const args = run.argv
const ei = args.indexOf('--entrypoint')
if (ei < 0 || args[ei + 1] !== '/usr/local/bin/opencode-x') process.exit(1)
if (args.filter(a => a === '--init').length !== 1) process.exit(1)
if (!args.includes('custom-opencode')) process.exit(1)
if (args[args.indexOf('custom-opencode') + 1] !== 'serve') process.exit(1)
if (calls.some(c => c.argv[0] === 'build' || (c.argv[0] === 'image' && c.argv[1] === 'inspect'))) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE7" "$LAUNCHER" stop --runtime "$RT7" >/dev/null || fail "custom stop failed"
pass "custom --image + --opencode-bin entrypoint override"

# 12. Fixed --port publish, bad non-loopback port refusal, exit propagation,
#     signal forwarding.
STATE8="$TMP/state8"
RT8="$TMP/rt8"
NATIVE8="$TMP/native8"
mkdir -p "$STATE8"
chmod 700 "$STATE8"
FIXPORT=$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{const p=s.address().port;s.close(()=>process.stdout.write(String(p)))})')
FAKE_RUNTIME_STATE_DIR="$STATE8" FAKE_NATIVE_OUT="$NATIVE8" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT8" --cwd "$WORK" --context-id ctx-port --port "$FIXPORT" -- --exit-after-ready \
  >"$TMP/port-run.out" 2>"$TMP/port-run.err" || fail "fixed port run failed"
node - "$STATE8/calls.jsonl" "$RT8/opencode/server.json" "$FIXPORT" <<'EOF' || fail "fixed port publish/discovery mismatch"
const fs = require('fs')
const [ callsFile, serverFile, port ] = process.argv.slice(2)
const calls = fs.readFileSync(callsFile, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const run = calls.find(c => c.argv[0] === 'run')
const pub = run.argv[run.argv.indexOf('-p') + 1]
if (pub !== '127.0.0.1:' + port + ':4096') process.exit(1)
const meta = JSON.parse(fs.readFileSync(serverFile, 'utf8'))
if (meta.port !== Number(port) || meta.url !== 'http://127.0.0.1:' + port) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE8" "$LAUNCHER" stop --runtime "$RT8" >/dev/null || fail "fixed port stop failed"

STATE9="$TMP/state9"
RT9="$TMP/rt9"
mkdir -p "$STATE9"
chmod 700 "$STATE9"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE9" FAKE_NATIVE_OUT="$TMP/native9" FAKE_BAD_PORT=1 \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT9" --cwd "$WORK" --context-id ctx-badport -- --exit-after-ready \
  >"$TMP/badport-run.out" 2>"$TMP/badport-run.err"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "non-loopback port binding accepted"
grep -q 'non-loopback' "$TMP/badport-run.err" || { cat "$TMP/badport-run.err" >&2; fail "non-loopback refusal message missing"; }
[ ! -e "$RT9/opencode/server.json" ] || fail "bad port left server.json"
node - "$STATE9/containers.json" <<'EOF' || fail "bad port left container"
const fs = require('fs')
const c = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (Object.keys(c).length !== 0) process.exit(1)
EOF
pass "fixed loopback --port + non-loopback port refusal/cleanup"

STATE10="$TMP/state10"
RT10="$TMP/rt10"
NATIVE10="$TMP/native10"
mkdir -p "$STATE10"
chmod 700 "$STATE10"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE10" FAKE_NATIVE_OUT="$NATIVE10" FAKE_NATIVE_EXIT=7 \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT10" --cwd "$WORK" --context-id ctx-exit -- --exit-after-ready \
  >"$TMP/exit-run.out" 2>"$TMP/exit-run.err"
rc=$?
set -e
[ "$rc" -eq 7 ] || fail "native exit propagation expected 7 got $rc"
[ -f "$RT10/opencode/server.json" ] || fail "non-zero native exit removed container metadata"
FAKE_RUNTIME_STATE_DIR="$STATE10" "$LAUNCHER" stop --runtime "$RT10" >/dev/null || fail "exit-test stop failed"

# Signal forwarding: fake native waits; SIGTERM to launcher reaches child.
STATE11="$TMP/state11"
RT11="$TMP/rt11"
NATIVE11="$TMP/native11"
WAITMARK="$TMP/native11.term"
mkdir -p "$STATE11"
chmod 700 "$STATE11"
FAKE_RUNTIME_STATE_DIR="$STATE11" FAKE_NATIVE_OUT="$NATIVE11" FAKE_NATIVE_WAIT="$WAITMARK" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT11" --cwd "$WORK" --context-id ctx-signal -- --exit-after-ready \
  >"$TMP/signal-run.out" 2>"$TMP/signal-run.err" &
SIG_PID=$!
i=0
while [ ! -f "$NATIVE11" ] && [ "$i" -lt 100 ]; do
  sleep 0.05
  i=$((i + 1))
done
[ -f "$NATIVE11" ] || { kill -KILL "$SIG_PID" 2>/dev/null || true; fail "signal fake native did not start"; }
kill -TERM "$SIG_PID" 2>/dev/null || true
set +e
wait "$SIG_PID"
rc=$?
set -e
[ "$rc" -ne 0 ] || fail "signal test native exit unexpectedly 0"
[ -f "$WAITMARK" ] || fail "SIGTERM was not forwarded to native child"
[ -f "$RT11/opencode/server.json" ] || fail "signal run removed container state"
FAKE_RUNTIME_STATE_DIR="$STATE11" "$LAUNCHER" stop --runtime "$RT11" >/dev/null || fail "signal-test stop failed"
pass "native exit propagation + signal forwarding + container survives"

# 13. Per-buffer containers: identity, Trich-style mount selection/privacy,
#     ensure JSON summary, per-buffer metadata/modes/passwords, two buffers.
STATE_B="$TMP/state-b"
RT_B="$TMP/rt-b"
mkdir -p "$STATE_B"
chmod 700 "$STATE_B"
WORK_A="$TMP/work-a"
WORK_B="$TMP/work-b"
EXTRA_A="$TMP/extra-a"
EXTRA_B="$TMP/extra-b"
EXTRA_RO="$TMP/extra-ro"
EXTRA_X="$TMP/extra-x"
WT_A="$TMP/wt-a"
DATA_A="$TMP/data-a"
AUTH_B="$HOME_FAKE/.local/share/opencode/auth.json"
mkdir -p "$WORK_A/agents" "$WORK_B" "$EXTRA_A" "$EXTRA_B" "$EXTRA_RO" "$EXTRA_X"
mkdir -p "$HOME_FAKE/.config/opencode"
printf '*\n' >"$HOME_FAKE/.gitignore"
printf '{}\n' >"$HOME_FAKE/.config/opencode/opencode.json"
chmod 600 "$HOME_FAKE/.gitignore" "$HOME_FAKE/.config/opencode/opencode.json"
EXTRA_A_JSON=$(node -e '
const [ a, ro, x, b ] = process.argv.slice(1)
process.stdout.write(JSON.stringify([
  { path: a, value: 1 },
  { path: ro, ro: true, value: 1 },
  { path: x, value: 0 },
  { path: b, value: 0 },
]))
' "$EXTRA_A" "$EXTRA_RO" "$EXTRA_X" "$EXTRA_B")
EXTRA_B_FILE="$TMP/extra-b.json"
node -e '
const fs = require("fs")
const [ f, a, b, ro, x ] = process.argv.slice(1)
fs.writeFileSync(f, JSON.stringify([
  { path: a, value: 1 },
  { path: b, value: 0 },
  { path: ro, ro: true, value: 0 },
  { path: x, value: 0 },
]) + "\n", { mode: 0o600 })
' "$EXTRA_B_FILE" "$EXTRA_A" "$EXTRA_B" "$EXTRA_RO" "$EXTRA_X"
SELECTED_B_FILE="$TMP/selected-b.json"
node -e '
const fs = require("fs")
const [ f, p ] = process.argv.slice(1)
fs.writeFileSync(f, JSON.stringify([ p ]) + "\n", { mode: 0o600 })
' "$SELECTED_B_FILE" "$EXTRA_B"
SELECTED_B_INLINE=$(cat "$SELECTED_B_FILE")

set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" \
  "$LAUNCHER" ensure --buffer-id buf-a --workspace-id ws-a --runtime "$RT_B" \
  --cwd "$WORK_A" --worktree-dir "$WT_A" --data-dir "$DATA_A" \
  --auth-path "$AUTH_B" --home "$HOME_FAKE" --opencode-bin /usr/local/bin/oc-a \
  --extra "$EXTRA_A_JSON" >"$TMP/ensure-a.json" 2>"$TMP/ensure-a.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/ensure-a.json" "$TMP/ensure-a.err" >&2; fail "ensure buffer A exit $rc"; }
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" \
  "$LAUNCHER" ensure --buffer-id buf-b --workspace-id ws-b --runtime "$RT_B" \
  --cwd "$WORK_B" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
  --extra-json "$EXTRA_B_FILE" --selected "$SELECTED_B_FILE" --json \
  >"$TMP/ensure-b.json" 2>"$TMP/ensure-b.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/ensure-b.json" "$TMP/ensure-b.err" >&2; fail "ensure buffer B exit $rc"; }

node - "$TMP/ensure-a.json" "$TMP/ensure-b.json" "$RT_B" "$WORK_A" "$WORK_B" \
  "$EXTRA_A" "$EXTRA_B" "$EXTRA_RO" "$EXTRA_X" "$WT_A" "$DATA_A" "$HOME_FAKE" "$STATE_B" <<'EOF' || fail "per-buffer ensure/mounts/config/argv check failed"
const fs = require('fs')
const path = require('path')
const [ eaF, ebF, rt, workA, workB, extraA, extraB, extraRo, extraX, wtA, dataA, home, state ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const readJson = f => JSON.parse(fs.readFileSync(f, 'utf8'))
const ea = readJson(eaF)
const eb = readJson(ebF)
const auth = path.join(home, '.local/share/opencode/auth.json')
const metaA = readJson(path.join(rt, 'opencode/buffers/buf-a/server.json'))
const metaB = readJson(path.join(rt, 'opencode/buffers/buf-b/server.json'))
const pwA = fs.readFileSync(path.join(rt, 'opencode/buffers/buf-a/password'), 'utf8').trim()
const pwB = fs.readFileSync(path.join(rt, 'opencode/buffers/buf-b/password'), 'utf8').trim()
const assert = (cond, msg) => { if (!cond) fail(msg) }

assert(ea.schema === 'trich-opencode-ensure/v1', 'A ensure schema')
assert(eb.schema === 'trich-opencode-ensure/v1', 'B ensure schema')
assert(ea.action === 'started' && eb.action === 'started', 'ensure action started')
assert(ea.buffer_id === 'buf-a' && ea.workspace_id === 'ws-a', 'A ensure identity')
assert(eb.buffer_id === 'buf-b' && eb.workspace_id === 'ws-b', 'B ensure identity')
assert(ea.work === workA && eb.work === workB, 'ensure work')
assert(ea.worktree === wtA, 'A explicit worktree')
assert(eb.worktree === path.join(home, 'worktrees', 'ws-b'), 'B default worktree: ' + eb.worktree)
assert(ea.metadata === path.join(rt, 'opencode/buffers/buf-a/server.json'), 'A ensure metadata path')
assert(eb.metadata === path.join(rt, 'opencode/buffers/buf-b/server.json'), 'B ensure metadata path')
assert(ea.metadata_dir === path.join(rt, 'opencode/buffers/buf-a'), 'A ensure metadata dir')
assert(ea.log === path.join(rt, 'opencode/buffers/buf-a/opencode.log'), 'A ensure log path')
assert(eb.log === path.join(rt, 'opencode/buffers/buf-b/opencode.log'), 'B ensure log path')
assert(ea.data_dir === dataA, 'A data dir')
assert(eb.data_dir === path.join(rt, 'opencode/buffers/buf-b/data'), 'B default data dir')
for (const e of [ ea, eb ]) {
  assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(e.url), 'ensure url loopback')
  assert(e.url === 'http://127.0.0.1:' + e.port, 'ensure url/port')
  assert(typeof e.container === 'string' && e.container.length > 0, 'ensure container')
  assert(typeof e.container_id === 'string' && e.container_id.length > 0, 'ensure container_id')
  assert(e.version === '2.4.4', 'ensure version')
  assert(e.running === true && e.healthy === true, 'ensure running/healthy')
  assert(e.metadata && e.log && e.log_path, 'ensure paths')
}
assert(ea.container !== eb.container, 'containers must be distinct')
assert(ea.port !== eb.port, 'ports must be distinct')
assert(pwA !== pwB, 'passwords must be distinct')
assert(ea.selected_mounts.includes(extraA), 'A selected extraA')
assert(ea.selected_mounts.includes(extraRo), 'A selected extraRo')
assert(ea.selected_mounts.includes(extraB) === false, 'A must not select extraB')
assert(ea.selected_mounts.includes(extraX) === false, 'A must not select extraX')
assert(JSON.stringify(eb.selected_mounts) === JSON.stringify([ extraB ]), 'B explicit selected override: ' + JSON.stringify(eb.selected_mounts))

for (const [ m, id, ws, work, wt, sel ] of [
  [ metaA, 'buf-a', 'ws-a', workA, wtA, [ [ extraA, 0 ], [ extraRo, 1 ] ] ],
  [ metaB, 'buf-b', 'ws-b', workB, path.join(home, 'worktrees', 'ws-b'), [ [ extraB, 0 ] ] ],
]) {
  const e = id === 'buf-a' ? ea : eb
  for (const k of [ 'url', 'port', 'pid', 'container', 'container_id', 'runtime', 'work', 'context', 'image', 'version', 'buffer_id', 'workspace_id', 'worktree', 'data_dir', 'auth_path', 'home', 'mounts' ])
    assert(k in m, 'server.json missing ' + k)
  assert(m.buffer_id === id && m.workspace_id === ws, 'meta identity')
  assert(m.work === work && m.worktree === wt, 'meta work/worktree')
  assert(m.runtime === 'docker' && m.image === 'trich-code', 'meta runtime/image')
  assert(m.version === '2.4.4', 'meta version')
  assert(m.url === 'http://127.0.0.1:' + m.port, 'meta url/port')
  assert(m.container === e.container && m.container_id === e.container_id, 'meta container matches ensure')
  assert(Array.isArray(m.mounts) && m.mounts.length === sel.length, 'meta mounts count')
  for (const [ p, ro ] of sel) {
    const got = m.mounts.find(x => x.path === p)
    assert(got && got.ro === ro, 'meta mount ' + p + ' ro=' + ro)
  }
  for (const p of [ extraA, extraB, extraRo, extraX ])
    if (sel.some(x => x[ 0 ] === p) === false)
      assert(m.mounts.some(x => x.path === p) === false, 'meta leaked unselected mount ' + p)
}

const cs = readJson(path.join(state, 'containers.json'))
const ca = cs[ ea.container ]
const cb = cs[ eb.container ]
assert(ca && cb && ca.status === 'running' && cb.status === 'running', 'containers running')
assert(ca.env.OPENCODE_PASSWORD === pwA && cb.env.OPENCODE_PASSWORD === pwB, 'container env password')
assert(ca.entrypoint === '/usr/local/bin/oc-a', 'A entrypoint override')
assert(ca.init === true, 'A entrypoint override has runtime --init reaping')
assert(cb.entrypoint === null, 'B entrypoint default')
assert(cb.init === false, 'B default image entrypoint has no double init')
assert(ca.labels[ 'trich.buffer' ] === 'buf-a' && ca.labels[ 'trich.workspace' ] === 'ws-a', 'A labels identity')
assert(ca.labels[ 'trich.context' ] === 'ctx' && ca.labels[ 'trich.work' ] === workA, 'A labels context/work')
assert(/^[0-9a-f]{16}$/.test(ca.labels[ 'trich.runtime' ]), 'A labels runtime')
assert(ca.labels[ 'trich.opencode' ] === '1' && ca.labels[ 'trich.code' ] === '1' && ca.labels[ 'trich.component' ] === 'opencode', 'A labels flags')
assert(cb.labels[ 'trich.buffer' ] === 'buf-b' && cb.labels[ 'trich.workspace' ] === 'ws-b', 'B labels identity')
assert(cb.labels[ 'trich.work' ] === workB && cb.labels[ 'trich.context' ] === 'ctx', 'B labels context/work')
assert(ca.cmd.join(' ') === 'serve --hostname=0.0.0.0 --port=4096', 'A serve args')
assert(cb.cmd.join(' ') === 'serve --hostname=0.0.0.0 --port=4096', 'B serve args')
assert(ca.env.BRED_WORKTREE_ROOT === wtA && ca.env.BRED_WORKSPACE === 'ws-a' && ca.env.TRICH_BUFFER_ID === 'buf-a', 'A env worktree/workspace/buffer')
assert(cb.env.BRED_WORKTREE_ROOT === path.join(home, 'worktrees', 'ws-b') && cb.env.BRED_WORKSPACE === 'ws-b' && cb.env.TRICH_BUFFER_ID === 'buf-b', 'B env worktree/workspace/buffer')

const expectVolsA = [
  workA + ':' + workA,
  extraA + ':' + extraA,
  extraRo + ':' + extraRo + ':ro',
  dataA + ':/home/matt/.local/share/opencode',
  auth + ':/home/matt/.local/share/opencode/auth.json:ro',
  home + '/.gitignore:/home/matt/.gitignore:ro',
  home + '/.config/opencode/opencode.json:/home/matt/.config/opencode/opencode.json:ro',
  workA + '/agents:/home/matt/.config/opencode/agent:ro',
  wtA + ':' + wtA,
]
for (const v of expectVolsA)
  assert(ca.volumes.includes(v), 'A missing volume ' + v + ' in ' + ca.volumes.join(','))
for (const v of ca.volumes) {
  assert(v.startsWith(extraB + ':') === false && v.includes(extraB + ':') === false, 'A leaked extraB mount ' + v)
  assert(v.startsWith(extraX + ':') === false && v.includes(extraX + ':') === false, 'A leaked extraX mount ' + v)
  assert(v.includes(workB) === false, 'A leaked workB mount ' + v)
}
const expectVolsB = [
  workB + ':' + workB,
  extraB + ':' + extraB,
  path.join(rt, 'opencode/buffers/buf-b/data') + ':/home/matt/.local/share/opencode',
  auth + ':/home/matt/.local/share/opencode/auth.json:ro',
  home + '/.gitignore:/home/matt/.gitignore:ro',
  home + '/.config/opencode/opencode.json:/home/matt/.config/opencode/opencode.json:ro',
  path.join(home, 'worktrees', 'ws-b') + ':' + path.join(home, 'worktrees', 'ws-b'),
]
for (const v of expectVolsB)
  assert(cb.volumes.includes(v), 'B missing volume ' + v + ' in ' + cb.volumes.join(','))
for (const v of cb.volumes) {
  assert(v.includes(extraA + ':') === false && v.includes(extraRo + ':') === false, 'B leaked A mounts ' + v)
  assert(v.includes(extraX + ':') === false, 'B leaked extraX mount ' + v)
  assert(v.includes(workA) === false, 'B leaked workA mount ' + v)
}

const cfgA = JSON.parse(ca.env.OPENCODE_CONFIG_CONTENT)
const cfgB = JSON.parse(cb.env.OPENCODE_CONFIG_CONTENT)
const refsA = JSON.stringify(cfgA.references)
const refsB = JSON.stringify(cfgB.references)
assert(refsA.includes(extraA) && refsA.includes(extraRo), 'A refs selected mounts')
assert(refsA.includes(extraB) === false && refsA.includes(extraX) === false, 'A refs leaked unselected')
assert(refsB.includes(extraB), 'B refs selected')
assert(refsB.includes(extraA) === false && refsB.includes(extraRo) === false && refsB.includes(extraX) === false, 'B refs leaked unselected')
for (const cfg of [ cfgA, cfgB ]) {
  assert(cfg.references.workspace && cfg.references.worktrees, 'refs workspace/worktrees')
  assert(cfg.permission.read[ '/home/matt/.local/share/opencode/auth.json' ] === 'deny', 'auth read deny')
  for (const b of [ 'docker *', 'podman *', 'docker-compose *', 'nerdctl *' ])
    assert(cfg.permission.bash[ b ] === 'deny', 'bash deny ' + b)
}

const calls = fs.readFileSync(path.join(state, 'calls.jsonl'), 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
for (const [ pw, e ] of [ [ pwA, ea ], [ pwB, eb ] ]) {
  const run = calls.find(c => c.argv[0] === 'run' && c.argv.includes(e.container))
  assert(run, 'missing run call for ' + e.container)
  const joined = run.argv.join('\n')
  assert(joined.includes(pw) === false, 'password leaked into argv')
  assert(joined.includes('sk-test-secret-key-1') === false, 'auth key leaked into argv')
  const pi = run.argv.indexOf('-e')
  let envNameOnly = false
  for (let i = 0; i < run.argv.length; i++)
    if (run.argv[i] === '-e' && run.argv[i + 1] === 'OPENCODE_PASSWORD')
      envNameOnly = true
  assert(envNameOnly, 'OPENCODE_PASSWORD must be env-name-only in argv')
  assert(pi >= 0, 'missing -e')
}
EOF

[ "$(stat -c %a "$RT_B")" = 700 ] || fail "per-buffer runtime mode"
for d in "$RT_B/opencode" "$RT_B/opencode/buffers" \
         "$RT_B/opencode/buffers/buf-a" "$RT_B/opencode/buffers/buf-b" \
         "$DATA_A" "$RT_B/opencode/buffers/buf-b/data" "$WT_A" "$HOME_FAKE/worktrees/ws-b"; do
  [ "$(stat -c %a "$d")" = 700 ] || fail "mode 700 expected: $d"
done
for id in buf-a buf-b; do
  for f in server.json password opencode.log; do
    p="$RT_B/opencode/buffers/$id/$f"
    [ -f "$p" ] || fail "missing per-buffer metadata $p"
    [ "$(stat -c %a "$p")" = 600 ] || fail "mode 600 expected: $p"
  done
done

PW_A=$(cat "$RT_B/opencode/buffers/buf-a/password")
PW_B=$(cat "$RT_B/opencode/buffers/buf-b/password")
BASIC_A=$(node -e 'process.stdout.write(Buffer.from("opencode:" + process.argv[1]).toString("base64"))' -- "$PW_A")
BASIC_B=$(node -e 'process.stdout.write(Buffer.from("opencode:" + process.argv[1]).toString("base64"))' -- "$PW_B")
CONTAINER_A=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/ensure-a.json")
CONTAINER_B=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/ensure-b.json")

scan_buf_secrets() {
  label=$1
  shift
  for f in "$@"; do
    [ -e "$f" ] || continue
    for pat in "$PW_A" "$PW_B" "opencode:$PW_A" "opencode:$PW_B" "$BASIC_A" "$BASIC_B" \
               "sk-test-secret-key-1" "sk-other-secret-key-2"; do
      if grep -Fq -- "$pat" "$f" 2>/dev/null; then
        fail "$label leaked secret into $f"
      fi
    done
    if grep -Fq -- 'Authorization' "$f" 2>/dev/null; then
      fail "$label leaked Authorization into $f"
    fi
  done
}
scan_buf_secrets "per-buffer ensure" "$TMP/ensure-a.json" "$TMP/ensure-a.err" \
  "$TMP/ensure-b.json" "$TMP/ensure-b.err" \
  "$RT_B/opencode/buffers/buf-a/server.json" "$RT_B/opencode/buffers/buf-b/server.json" \
  "$RT_B/opencode/buffers/buf-a/opencode.log" "$RT_B/opencode/buffers/buf-b/opencode.log" \
  "$STATE_B/calls.jsonl"
grep -q 'secret-check:\[redacted\]' "$RT_B/opencode/buffers/buf-a/opencode.log" || fail "A log secret not redacted"
grep -q 'secret-check:\[redacted\]' "$RT_B/opencode/buffers/buf-b/opencode.log" || fail "B log secret not redacted"
pass "per-buffer ensure: two containers, disjoint mounts/privacy, ro, selected default/override, config, metadata/modes, no secrets"

# 14. Per-buffer reuse (including inline --selected) + mismatch refusal.
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" \
  "$LAUNCHER" ensure --buffer-id buf-a --workspace-id ws-a --runtime "$RT_B" \
  --cwd "$WORK_A" --worktree-dir "$WT_A" --data-dir "$DATA_A" \
  --auth-path "$AUTH_B" --home "$HOME_FAKE" --opencode-bin /usr/local/bin/oc-a \
  --extra "$EXTRA_A_JSON" --json >"$TMP/reuse-a.json" 2>"$TMP/reuse-a.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/reuse-a.err" >&2; fail "per-buffer reuse A exit $rc"; }
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.action!=="reused"||j.container!==process.argv[2]) process.exit(1)' "$TMP/reuse-a.json" "$CONTAINER_A" || fail "A reuse action/container mismatch"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" \
  "$LAUNCHER" ensure --buffer-id buf-b --workspace-id ws-b --runtime "$RT_B" \
  --cwd "$WORK_B" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
  --extra-json "$EXTRA_B_FILE" --selected "$SELECTED_B_INLINE" --json \
  >"$TMP/reuse-b.json" 2>"$TMP/reuse-b.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/reuse-b.err" >&2; fail "per-buffer reuse B inline selected exit $rc"; }
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.action!=="reused") process.exit(1)' "$TMP/reuse-b.json" || fail "B inline selected reuse action"
RUNS_B=$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE_B/calls.jsonl")
[ "$RUNS_B" = 2 ] || fail "per-buffer reuse started extra containers: $RUNS_B"

META_A_FILE="$RT_B/opencode/buffers/buf-a/server.json"
PW_A_FILE="$RT_B/opencode/buffers/buf-a/password"
META_A_BEFORE=$(sha256sum "$META_A_FILE" | awk '{print $1}')
PW_A_BEFORE=$(sha256sum "$PW_A_FILE" | awk '{print $1}')
CALLS_A_BEFORE=$(wc -l <"$STATE_B/calls.jsonl")

check_buf_mismatch() {
  label=$1
  shift
  set +e
  FAKE_RUNTIME_STATE_DIR="$STATE_B" \
    "$LAUNCHER" ensure --buffer-id buf-a --workspace-id ws-a --runtime "$RT_B" \
    --cwd "$WORK_A" --worktree-dir "$WT_A" --data-dir "$DATA_A" \
    --auth-path "$AUTH_B" --home "$HOME_FAKE" --opencode-bin /usr/local/bin/oc-a \
    --extra "$EXTRA_A_JSON" "$@" --json \
    >"$TMP/buf-$label.out" 2>"$TMP/buf-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || { cat "$TMP/buf-$label.err" >&2; fail "$label mismatch exit $rc != 2"; }
  grep -q 'refusing to reuse' "$TMP/buf-$label.err" || fail "$label mismatch missing refusal"
  grep -q 'different' "$TMP/buf-$label.err" || fail "$label mismatch missing different"
  grep -q -- '--buffer-id' "$TMP/buf-$label.err" || fail "$label mismatch missing --buffer-id hint"
  [ "$(sha256sum "$META_A_FILE" | awk '{print $1}')" = "$META_A_BEFORE" ] || fail "$label mismatch changed metadata"
  [ "$(sha256sum "$PW_A_FILE" | awk '{print $1}')" = "$PW_A_BEFORE" ] || fail "$label mismatch changed password"
  [ "$(wc -l <"$STATE_B/calls.jsonl")" = "$CALLS_A_BEFORE" ] || fail "$label mismatch touched runtime"
  scan_buf_secrets "$label mismatch" "$TMP/buf-$label.out" "$TMP/buf-$label.err"
}
check_buf_mismatch work --cwd "$WORK_B"
check_buf_mismatch image --image custom-image-b
check_buf_mismatch mounts --selected "[\"$EXTRA_A\",\"$EXTRA_B\"]"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" \
  "$LAUNCHER" ensure --buffer-id buf-a --workspace-id ws-wrong --runtime "$RT_B" \
  --cwd "$WORK_A" --worktree-dir "$WT_A" --data-dir "$DATA_A" \
  --auth-path "$AUTH_B" --home "$HOME_FAKE" --extra "$EXTRA_A_JSON" --json \
  >"$TMP/buf-ws.out" 2>"$TMP/buf-ws.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "workspace mismatch exit $rc != 2"
grep -q 'different workspace' "$TMP/buf-ws.err" || fail "workspace mismatch message"
[ "$(sha256sum "$META_A_FILE" | awk '{print $1}')" = "$META_A_BEFORE" ] || fail "workspace mismatch changed metadata"
[ "$(wc -l <"$STATE_B/calls.jsonl")" = "$CALLS_A_BEFORE" ] || fail "workspace mismatch touched runtime"
node - "$STATE_B/containers.json" "$CONTAINER_A" "$CONTAINER_B" <<'EOF' || fail "mismatch disturbed live containers"
const fs = require('fs')
const [ f, a, b ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
if (!cs[a] || !cs[b] || cs[a].status !== 'running' || cs[b].status !== 'running') process.exit(1)
EOF
pass "per-buffer reuse match + work/image/mounts/workspace mismatch exit 2 untouched"

# 15. Per-buffer status/list/logs.
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" status --runtime "$RT_B" --buffer-id buf-a --json \
  >"$TMP/status-buf-a.json" 2>"$TMP/status-buf-a.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/status-buf-a.json" "$TMP/status-buf-a.err" >&2; fail "status buffer A exit $rc"; }
node - "$TMP/status-buf-a.json" "$CONTAINER_A" "$TMP/ensure-a.json" "$PW_A" <<'EOF' || fail "status buffer A JSON invalid"
const fs = require('fs')
const [ f, name, ensureF, pw ] = process.argv.slice(2)
const raw = fs.readFileSync(f, 'utf8')
const j = JSON.parse(raw)
const e = JSON.parse(fs.readFileSync(ensureF, 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
if (j.schema !== 'trich-opencode-status/v1') fail('schema')
if (j.state !== 'running' || j.running !== true || j.healthy !== true) fail('state')
if (j.buffer_id !== 'buf-a' || j.workspace_id !== 'ws-a') fail('identity')
if (j.container !== name || j.container_id !== e.container_id) fail('container')
if (j.url !== e.url || j.port !== e.port) fail('url/port')
if (j.worktree !== e.worktree || j.data_dir !== e.data_dir) fail('paths')
if (!Array.isArray(j.mounts) || j.mounts.length !== 2) fail('mounts')
if (raw.includes(pw) || raw.includes('sk-test-secret-key-1')) fail('secret in status json')
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" status --runtime "$RT_B" --all --json \
  >"$TMP/status-b-all.json" 2>"$TMP/status-b-all.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/status-b-all.json" "$TMP/status-b-all.err" >&2; fail "status --all exit $rc"; }
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" status --runtime "$RT_B" --json \
  >"$TMP/status-b-autolist.json" 2>"$TMP/status-b-autolist.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "status list auto exit $rc"
node - "$TMP/status-b-all.json" "$TMP/status-b-autolist.json" "$CONTAINER_A" "$CONTAINER_B" <<'EOF' || fail "status list JSON invalid"
const fs = require('fs')
const [ af, af2, a, b ] = process.argv.slice(2)
for (const f of [ af, af2 ]) {
  const j = JSON.parse(fs.readFileSync(f, 'utf8'))
  if (j.schema !== 'trich-opencode-status-all/v1') process.exit(1)
  if (!Array.isArray(j.buffers) || j.buffers.length !== 2) process.exit(1)
  const ids = j.buffers.map(x => x.buffer_id).sort().join(',')
  if (ids !== 'buf-a,buf-b') process.exit(1)
  if (!j.buffers.every(x => x.state === 'running' && x.running === true && x.healthy === true)) process.exit(1)
  const names = j.buffers.map(x => x.container).sort().join(',')
  if (names !== [ a, b ].sort().join(',')) process.exit(1)
}
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" status --runtime "$RT_B" --buffer-id buf-a >"$TMP/status-buf-a.txt" \
  || fail "status buffer A human failed"
grep -q '^running .*buffer=buf-a' "$TMP/status-buf-a.txt" || fail "status human buffer A line"
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" status --runtime "$RT_B" --workspace-id ws-b --json \
  >"$TMP/status-ws-b.json" || fail "status by workspace id failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.buffer_id!=="buf-b"||j.workspace_id!=="ws-b"||j.state!=="running") process.exit(1)' \
  "$TMP/status-ws-b.json" || fail "status by workspace id mismatch"

FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" logs --runtime "$RT_B" --buffer-id buf-a \
  >"$TMP/logbuf-a.out" 2>"$TMP/logbuf-a.err" || fail "logs buffer A failed"
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" logs --runtime "$RT_B" --buffer-id buf-b \
  >"$TMP/logbuf-b.out" 2>"$TMP/logbuf-b.err" || fail "logs buffer B failed"
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" logs --runtime "$RT_B" --workspace-id ws-b -n 1 \
  >"$TMP/logbuf-ws-b.out" || fail "logs by workspace id failed"
[ -s "$TMP/logbuf-ws-b.out" ] || fail "logs by workspace id empty"
grep -Fq "buffer=buf-a" "$TMP/logbuf-a.out" || fail "logs A missing start line"
grep -Fq "buffer=buf-b" "$TMP/logbuf-b.out" || fail "logs B missing start line"
if grep -Fq -- "$CONTAINER_B" "$TMP/logbuf-a.out"; then fail "logs A contains B container"; fi
if grep -Fq -- "$CONTAINER_A" "$TMP/logbuf-b.out"; then fail "logs B contains A container"; fi
LOG_B_LINES=$(wc -l <"$RT_B/opencode/buffers/buf-b/opencode.log")
tail -n 2 "$RT_B/opencode/buffers/buf-b/opencode.log" >"$TMP/logbuf-b-expected"
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" logs --runtime "$RT_B" --buffer-id buf-b -n 2 \
  >"$TMP/logbuf-b-2.out" || fail "logs B -n 2 failed"
cmp -s "$TMP/logbuf-b-expected" "$TMP/logbuf-b-2.out" || fail "logs B tail mismatch"
[ "$LOG_B_LINES" -ge 2 ] || fail "log B too short"
scan_buf_secrets "status/logs per-buffer" "$TMP/status-buf-a.json" "$TMP/status-buf-a.err" \
  "$TMP/status-b-all.json" "$TMP/status-b-all.err" "$TMP/status-buf-a.txt" \
  "$TMP/logbuf-a.out" "$TMP/logbuf-b.out" "$TMP/logbuf-b-2.out" \
  "$TMP/reuse-a.json" "$TMP/reuse-a.err" "$TMP/reuse-b.json" "$TMP/reuse-b.err"
pass "per-buffer status one/all JSON + logs per buffer + no secrets"

# 16. Per-buffer stop one leaves the other; stop --all/stop-all cleanup.
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" stop --runtime "$RT_B" \
  --buffer-id buf-a --workspace-id ws-a --json >"$TMP/stop-buf-a.json" 2>"$TMP/stop-buf-a.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/stop-buf-a.json" "$TMP/stop-buf-a.err" >&2; fail "stop buffer A exit $rc"; }
node - "$TMP/stop-buf-a.json" "$CONTAINER_A" "$PW_A" <<'EOF' || fail "stop buffer A JSON invalid"
const fs = require('fs')
const [ f, name, pw ] = process.argv.slice(2)
const raw = fs.readFileSync(f, 'utf8')
const j = JSON.parse(raw)
const fail = m => { console.error(m); process.exit(1) }
if (j.schema !== 'trich-opencode-stop/v1') fail('schema')
if (j.stopped !== true || j.not_running !== false) fail('stopped')
if (j.buffer_id !== 'buf-a' || j.container !== name) fail('identity')
if (!j.cleaned.includes('server.json') || !j.cleaned.includes('password')) fail('cleaned')
if (raw.includes(pw) || raw.includes('sk-test-secret-key-1')) fail('secret')
EOF
[ ! -e "$RT_B/opencode/buffers/buf-a/server.json" ] || fail "stop A kept server.json"
[ ! -e "$RT_B/opencode/buffers/buf-a/password" ] || fail "stop A kept password"
[ -f "$RT_B/opencode/buffers/buf-a/opencode.log" ] || fail "stop A removed log"
node - "$STATE_B/containers.json" "$CONTAINER_A" "$CONTAINER_B" <<'EOF' || fail "stop A did not leave B running"
const fs = require('fs')
const [ f, a, b ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
if (cs[a]) process.exit(1)
if (!cs[b] || cs[b].status !== 'running') process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" status --runtime "$RT_B" --buffer-id buf-b --json \
  >"$TMP/status-buf-b.json" || fail "buffer B status after stopping A failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.state!=="running"||j.healthy!==true) process.exit(1)' \
  "$TMP/status-buf-b.json" || fail "buffer B not healthy after stopping A"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" stop --runtime "$RT_B" --buffer-id buf-a --json \
  >"$TMP/stop-buf-a2.json" 2>"$TMP/stop-buf-a2.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || fail "second stop A not idempotent exit $rc"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.stopped!==false||j.not_running!==true) process.exit(1)' \
  "$TMP/stop-buf-a2.json" || fail "second stop A json"
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" logs --runtime "$RT_B" --buffer-id buf-a -n 1 \
  >"$TMP/logbuf-a-after.out" || fail "logs A after stop failed"
FAKE_RUNTIME_STATE_DIR="$STATE_B" "$LAUNCHER" stop --runtime "$RT_B" --all --json \
  >"$TMP/stop-all-b.json" 2>"$TMP/stop-all-b.err" || { cat "$TMP/stop-all-b.err" >&2; fail "stop --all failed"; }
node - "$TMP/stop-all-b.json" "$STATE_B/containers.json" "$RT_B" <<'EOF' || fail "stop --all invalid/left containers"
const fs = require('fs')
const [ f, cf, rt ] = process.argv.slice(2)
const raw = fs.readFileSync(f, 'utf8')
const j = JSON.parse(raw)
const fail = m => { console.error(m); process.exit(1) }
if (j.schema !== 'trich-opencode-stop-all/v1') fail('schema')
if (!Array.isArray(j.stopped) || j.stopped.length !== 1) fail('stopped count ' + JSON.stringify(j.stopped))
if (!Array.isArray(j.errors) || j.errors.length !== 0) fail('errors')
if (raw.includes('sk-test-secret-key-1')) fail('secret')
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (Object.keys(cs).length !== 0) fail('containers left: ' + Object.keys(cs).join(','))
for (const id of [ 'buf-a', 'buf-b' ]) {
  if (fs.existsSync(rt + '/opencode/buffers/' + id + '/server.json')) fail('meta left ' + id)
  if (fs.existsSync(rt + '/opencode/buffers/' + id + '/password')) fail('password left ' + id)
  if (!fs.existsSync(rt + '/opencode/buffers/' + id + '/opencode.log')) fail('log removed ' + id)
}
EOF
scan_buf_secrets "stop per-buffer" "$TMP/stop-buf-a.json" "$TMP/stop-buf-a.err" \
  "$TMP/stop-buf-a2.json" "$TMP/stop-buf-a2.err" "$TMP/stop-all-b.json" \
  "$TMP/stop-all-b.err" "$TMP/status-buf-b.json" "$TMP/logbuf-a-after.out"

# start/up alias + stop-all command cleanup.
STATE_D="$TMP/state-d"
RT_D="$TMP/rt-d"
mkdir -p "$STATE_D"
chmod 700 "$STATE_D"
FAKE_RUNTIME_STATE_DIR="$STATE_D" \
  "$LAUNCHER" up --buffer-id buf-u --workspace-id ws-u --runtime "$RT_D" \
  --cwd "$WORK_B" --auth-path "$AUTH_B" --home "$HOME_FAKE" --json \
  >"$TMP/up-d.json" 2>"$TMP/up-d.err" || { cat "$TMP/up-d.err" >&2; fail "up alias failed"; }
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.buffer_id!=="buf-u"||j.action!=="started") process.exit(1)' \
  "$TMP/up-d.json" || fail "up alias json"
FAKE_RUNTIME_STATE_DIR="$STATE_D" "$LAUNCHER" stop-all --runtime "$RT_D" --json \
  >"$TMP/stop-all-d.json" 2>"$TMP/stop-all-d.err" || { cat "$TMP/stop-all-d.err" >&2; fail "stop-all command failed"; }
node -e 'const fs=require("fs");const j=JSON.parse(fs.readFileSync(process.argv[1],"utf8"));const c=JSON.parse(fs.readFileSync(process.argv[2],"utf8"));if(j.stopped.length!==1||Object.keys(c).length!==0) process.exit(1)' \
  "$TMP/stop-all-d.json" "$STATE_D/containers.json" || fail "stop-all cleanup invalid"
[ ! -e "$RT_D/opencode/buffers/buf-u/server.json" ] || fail "stop-all kept server.json"
scan_buf_secrets "up/stop-all alias" "$TMP/up-d.json" "$TMP/up-d.err" "$TMP/stop-all-d.json" "$TMP/stop-all-d.err" \
  "$TMP/up-d.json" || fail "alias secret check"
pass "per-buffer stop one/all + stop-all + up alias cleanup"

# 17. Per-buffer stale cleanup, foreign refusal, invalid identity/mode refusals.
STATE_F="$TMP/state-f"
RT_F="$TMP/rt-f"
mkdir -p "$STATE_F"
chmod 700 "$STATE_F"
FAKE_RUNTIME_STATE_DIR="$STATE_F" \
  "$LAUNCHER" ensure --buffer-id buf-f --workspace-id ws-f --runtime "$RT_F" \
  --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" --json \
  >"$TMP/ensure-f.json" 2>"$TMP/ensure-f.err" || fail "foreign setup ensure failed"
CONTAINER_F=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/ensure-f.json")
node - "$STATE_F/containers.json" "$CONTAINER_F" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
cs[name].labels['trich.buffer'] = 'other-buffer'
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
META_F="$RT_F/opencode/buffers/buf-f/server.json"
PW_F_FILE="$RT_F/opencode/buffers/buf-f/password"
META_F_BEFORE=$(sha256sum "$META_F" | awk '{print $1}')
PW_F_BEFORE=$(sha256sum "$PW_F_FILE" | awk '{print $1}')
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_F" "$LAUNCHER" stop --runtime "$RT_F" --buffer-id buf-f --json \
  >"$TMP/foreign-buf-stop.json" 2>"$TMP/foreign-buf-stop.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "foreign per-buffer stop exit $rc != 2"
grep -qi 'foreign\|refusing to stop' "$TMP/foreign-buf-stop.err" || fail "foreign stop message"
[ "$(sha256sum "$META_F" | awk '{print $1}')" = "$META_F_BEFORE" ] || fail "foreign stop changed metadata"
[ "$(sha256sum "$PW_F_FILE" | awk '{print $1}')" = "$PW_F_BEFORE" ] || fail "foreign stop changed password"
node - "$STATE_F/containers.json" "$CONTAINER_F" "$STATE_F/calls.jsonl" <<'EOF' || fail "foreign stop touched container"
const fs = require('fs')
const [ cf, name, callsF ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[name] || cs[name].status !== 'running') process.exit(1)
const calls = fs.readFileSync(callsF, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
if (calls.some(c => (c.argv[0] === 'stop' || c.argv[0] === 'rm') && c.argv.includes(name))) process.exit(1)
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_F" \
  "$LAUNCHER" ensure --buffer-id buf-f --workspace-id ws-f --runtime "$RT_F" \
  --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" --json \
  >"$TMP/foreign-buf-ensure.json" 2>"$TMP/foreign-buf-ensure.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "foreign per-buffer ensure exit $rc != 2"
grep -qi 'foreign\|not owned' "$TMP/foreign-buf-ensure.err" || fail "foreign ensure message"
node - "$STATE_F/containers.json" "$CONTAINER_F" <<'EOF' || fail "foreign ensure touched container"
const fs = require('fs')
const [ cf, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[name] || cs[name].status !== 'running') process.exit(1)
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_F" "$LAUNCHER" stop-all --runtime "$RT_F" --json \
  >"$TMP/foreign-buf-stopall.json" 2>"$TMP/foreign-buf-stopall.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "foreign per-buffer stop-all exit $rc != 2"
node - "$STATE_F/containers.json" "$CONTAINER_F" "$META_F" "$PW_F_FILE" <<'EOF' || fail "foreign stop-all touched container/metadata"
const fs = require('fs')
const [ cf, name, meta, pw ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[name] || cs[name].status !== 'running') process.exit(1)
if (!fs.existsSync(meta) || !fs.existsSync(pw)) process.exit(1)
EOF
# Clean up foreign fixture manually (test cleanup only; launcher refused it).
node - "$STATE_F/containers.json" "$CONTAINER_F" <<'EOF'
const fs = require('fs')
const [ cf, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF

STATE_S="$TMP/state-s"
RT_S="$TMP/rt-s"
mkdir -p "$STATE_S"
chmod 700 "$STATE_S"
FAKE_RUNTIME_STATE_DIR="$STATE_S" \
  "$LAUNCHER" ensure --buffer-id buf-s --workspace-id ws-s --runtime "$RT_S" \
  --cwd "$WORK_B" --auth-path "$AUTH_B" --home "$HOME_FAKE" --json \
  >"$TMP/stale-buf1.json" 2>"$TMP/stale-buf1.err" || fail "stale buffer setup failed"
OLD_PW_S=$(cat "$RT_S/opencode/buffers/buf-s/password")
STALE_NAME_S=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/stale-buf1.json")
node - "$STATE_S/containers.json" "$STALE_NAME_S" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_S" \
  "$LAUNCHER" ensure --buffer-id buf-s --workspace-id ws-s --runtime "$RT_S" \
  --cwd "$WORK_B" --auth-path "$AUTH_B" --home "$HOME_FAKE" --json \
  >"$TMP/stale-buf2.json" 2>"$TMP/stale-buf2.err" || { cat "$TMP/stale-buf2.err" >&2; fail "stale buffer replace failed"; }
NEW_PW_S=$(cat "$RT_S/opencode/buffers/buf-s/password")
[ "$NEW_PW_S" != "$OLD_PW_S" ] || fail "stale buffer cleanup reused password"
grep -q 'stale' "$RT_S/opencode/buffers/buf-s/opencode.log" || fail "stale buffer cleanup not logged"
RUNS_S=$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE_S/calls.jsonl")
[ "$RUNS_S" = 2 ] || fail "stale buffer replace did not start new container: $RUNS_S"
STALE_NAME_S2=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/stale-buf2.json")
node - "$STATE_S/containers.json" "$STALE_NAME_S2" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_S" "$LAUNCHER" stop --runtime "$RT_S" --buffer-id buf-s --json \
  >"$TMP/stale-buf-stop.json" 2>"$TMP/stale-buf-stop.err" || fail "stale buffer stop failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")); if(j.stopped!==false||j.not_running!==true||!j.cleaned.includes("server.json")) process.exit(1)' \
  "$TMP/stale-buf-stop.json" || fail "stale buffer stop json"
[ ! -e "$RT_S/opencode/buffers/buf-s/server.json" ] || fail "stale buffer stop kept server.json"
[ ! -e "$RT_S/opencode/buffers/buf-s/password" ] || fail "stale buffer stop kept password"
[ -f "$RT_S/opencode/buffers/buf-s/opencode.log" ] || fail "stale buffer stop removed log"

set +e
"$LAUNCHER" ensure --buffer-id '../evil' --runtime "$TMP/rt-badid" --cwd "$WORK_A" \
  >"$TMP/badid.out" 2>"$TMP/badid.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "invalid buffer id exit $rc != 2"
grep -q 'buffer-id\|workspace-id' "$TMP/badid.err" || fail "invalid buffer id message"
[ ! -e "$TMP/rt-badid" ] || fail "invalid buffer id created runtime"
set +e
"$LAUNCHER" ensure --runtime "$TMP/rt-badid" --cwd "$WORK_A" >"$TMP/noid.out" 2>"$TMP/noid.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "missing ensure id exit $rc != 2"
grep -q 'buffer-id\|workspace-id' "$TMP/noid.err" || fail "missing ensure id message"
[ ! -e "$TMP/rt-badid" ] || fail "missing ensure id created runtime"
set +e
"$LAUNCHER" ensure --buffer-id buf-m --runtime "$TMP/rt-mode" --cwd "$WORK_A" \
  --auth-path "$AUTH_B" --home "$HOME_FAKE" >"$TMP/bufmode.out" 2>"$TMP/bufmode.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "per-buffer mode 0755 runtime exit $rc != 2"
grep -q '0700' "$TMP/bufmode.err" || fail "per-buffer mode refusal missing 0700"
RT_M="$TMP/rt-m"
mkdir -p "$RT_M/opencode/buffers/buf-m"
chmod 700 "$RT_M" "$RT_M/opencode" "$RT_M/opencode/buffers" "$RT_M/opencode/buffers/buf-m"
printf '{}\n' >"$RT_M/opencode/buffers/buf-m/server.json"
chmod 644 "$RT_M/opencode/buffers/buf-m/server.json"
set +e
"$LAUNCHER" status --runtime "$RT_M" --buffer-id buf-m --json >"$TMP/badmode.out" 2>"$TMP/badmode.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "metadata file 0644 accepted exit $rc"
grep -q 'permissions\|group/other' "$TMP/badmode.err" || fail "metadata mode refusal message"
ln -s "$RT_M/opencode/buffers/buf-m" "$RT_M/opencode/buffers/buf-link"
set +e
"$LAUNCHER" ensure --buffer-id buf-link --runtime "$RT_M" --cwd "$WORK_A" \
  --auth-path "$AUTH_B" --home "$HOME_FAKE" >"$TMP/buflink.out" 2>"$TMP/buflink.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "symlink metadata dir accepted exit $rc"
grep -qi 'symlink\|not a directory' "$TMP/buflink.err" || fail "symlink metadata refusal message"
pass "per-buffer stale cleanup/foreign refusal + identity/mode/symlink refusals"

# 18. Per-buffer run launches trich with buffer URL/token env only.
STATE_R="$TMP/state-r"
RT_R="$TMP/rt-r"
NATIVE_R="$TMP/native-r"
mkdir -p "$STATE_R"
chmod 700 "$STATE_R"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_R" FAKE_NATIVE_OUT="$NATIVE_R" \
  "$LAUNCHER" run --buffer-id buf-run --workspace-id ws-run --runtime "$RT_R" \
  --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
  --native-bin "$TMP/fake-native" --extra "$EXTRA_A_JSON" \
  -- --exit-after-ready --width 800 >"$TMP/runbuf.out" 2>"$TMP/runbuf.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$TMP/runbuf.out" "$TMP/runbuf.err" >&2; fail "per-buffer run exit $rc"; }
node - "$NATIVE_R" "$RT_R/opencode/buffers/buf-run/server.json" "$RT_R/opencode/buffers/buf-run/password" "$RT_R" "$WORK_A" <<'EOF' || fail "per-buffer native env/args invalid"
const fs = require('fs')
const [ file, serverFile, pwFile, rt, work ] = process.argv.slice(2)
const lines = fs.readFileSync(file, 'utf8').trim().split('\n')
const env = lines.find(l => l.startsWith('ENV '))?.slice(4)
const hasPw = lines.find(l => l.startsWith('HAS_PW '))?.slice(7)
const args = lines.filter(l => l.startsWith('ARG ')).map(l => l.slice(4))
const meta = JSON.parse(fs.readFileSync(serverFile, 'utf8'))
const pw = fs.readFileSync(pwFile, 'utf8').trim()
const fail = m => { console.error(m); process.exit(1) }
if (env !== 'opencode:' + pw) fail('auth env mismatch')
if (hasPw !== 'no') fail('OPENCODE_PASSWORD leaked into native env')
const expect = [ '--runtime', rt, '--cwd', work, '--opencode-url', meta.url, '--opencode-token-env', 'TRICH_OPENCODE_AUTH' ]
for (let i = 0; i < expect.length; i++)
  if (args[i] !== expect[i]) fail('native arg ' + i + ' mismatch: ' + args[i])
if (args.slice(expect.length).join(' ') !== '--exit-after-ready --width 800') fail('forwarded args mismatch')
EOF
scan_buf_secrets "per-buffer run" "$TMP/runbuf.out" "$TMP/runbuf.err" \
  "$RT_R/opencode/buffers/buf-run/server.json" "$RT_R/opencode/buffers/buf-run/opencode.log"
FAKE_RUNTIME_STATE_DIR="$STATE_R" "$LAUNCHER" stop --runtime "$RT_R" --buffer-id buf-run --json >/dev/null \
  || fail "per-buffer run stop failed"
pass "per-buffer run native-bin URL/token env + forwarded args + no secrets"

# 19. candidates: read-only Trich-style mount candidates + defaultSelection,
#     parity with trich-mounts.mjs, no runtime/container/auth/config reads.
HOME_CAND="$TMP/home-cand"
WORK_CAND="$HOME_CAND/src/trich"
mkdir -p "$HOME_CAND/fresh/main" "$HOME_CAND/src/review" "$HOME_CAND/src/trich" \
  "$HOME_CAND/src/opencode" "$HOME_CAND/alts/main/gvm/cert-data" \
  "$HOME_CAND/extra-1" "$HOME_CAND/extra-ro" "$HOME_CAND/extra-hidden"
chmod 700 "$HOME_CAND" "$HOME_CAND/fresh/main" "$HOME_CAND/src/review" \
  "$HOME_CAND/src/trich" "$HOME_CAND/src/opencode" \
  "$HOME_CAND/alts/main/gvm/cert-data" "$HOME_CAND/extra-1" \
  "$HOME_CAND/extra-ro" "$HOME_CAND/extra-hidden"
mkdir -p "$HOME_CAND/.local/share/opencode" "$HOME_CAND/.config/opencode"
printf '{"test":{"type":"api","key":"cand-secret-auth-key"}}\n' >"$HOME_CAND/.local/share/opencode/auth.json"
printf '{"cand-secret-config":"cand-config-ignore"}\n' >"$HOME_CAND/.config/opencode/opencode.json"
chmod 600 "$HOME_CAND/.local/share/opencode/auth.json" "$HOME_CAND/.config/opencode/opencode.json"
CAND_EXTRA_JSON=$(node -e '
const [ one, ro, hidden ] = process.argv.slice(1)
process.stdout.write(JSON.stringify([
  { path: one, value: 1 },
  { path: ro, ro: true, value: 1 },
  { path: hidden, value: 0 },
  { path: "/nonexistent/trich-candidates-extra", value: 1 },
]))
' "$HOME_CAND/extra-1" "$HOME_CAND/extra-ro" "$HOME_CAND/extra-hidden")
CAND_EXTRA_FILE="$TMP/cand-extra.json"
printf '%s\n' "$CAND_EXTRA_JSON" >"$CAND_EXTRA_FILE"
chmod 600 "$CAND_EXTRA_FILE"
FAKE_RUNTIME_STATE_DIR="$TMP/state-cand" \
  "$LAUNCHER" candidates --cwd "$WORK_CAND" --home "$HOME_CAND" \
  --extra "$CAND_EXTRA_JSON" --json >"$TMP/cand1.json" 2>"$TMP/cand1.err" \
  || { cat "$TMP/cand1.err" >&2; fail "candidates inline failed"; }
FAKE_RUNTIME_STATE_DIR="$TMP/state-cand" \
  "$LAUNCHER" candidates --cwd "$WORK_CAND" --home "$HOME_CAND" \
  --extra-json "$CAND_EXTRA_FILE" --json >"$TMP/cand2.json" 2>"$TMP/cand2.err" \
  || { cat "$TMP/cand2.err" >&2; fail "candidates file failed"; }
node "$HERE/trich-mounts.mjs" candidates --cwd "$WORK_CAND" --home "$HOME_CAND" \
  --extra "$CAND_EXTRA_JSON" --json >"$TMP/cand-mounts.json" 2>"$TMP/cand-mounts.err" \
  || { cat "$TMP/cand-mounts.err" >&2; fail "trich-mounts candidates failed"; }
node - "$TMP/cand1.json" "$TMP/cand2.json" "$TMP/cand-mounts.json" \
  "$HOME_CAND" "$WORK_CAND" "$HOME_CAND/extra-1" "$HOME_CAND/extra-ro" \
  "$HOME_CAND/extra-hidden" <<'EOF' || fail "candidates JSON/parity check failed"
const fs = require('fs')
const [ f1, f2, fm, home, work, extraOne, extraRo, extraHidden ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const read = f => JSON.parse(fs.readFileSync(f, 'utf8'))
const a = read(f1)
const b = read(f2)
const m = read(fm)
const assert = (c, msg) => { if (!c) fail(msg) }
assert(a.schema === 'trich-opencode-candidates/v1', 'schema')
assert(a.command === 'candidates', 'command')
assert(a.work === work, 'work ' + a.work + ' != ' + work)
assert(a.home === home, 'home')
assert(Array.isArray(a.candidates) && a.candidates.length > 0, 'candidates')
const paths = a.candidates.map(c => c.path)
assert(paths.includes(extraOne) && paths.includes(extraRo) && paths.includes(extraHidden), 'extras present')
assert(paths.includes(work) === false, 'work must be excluded from candidates')
assert(paths.includes('/nonexistent/trich-candidates-extra') === false, 'nonexistent extra must be excluded')
assert(paths.includes(home + '/src/trich') === false, 'work builtin excluded')
assert(paths.includes(home + '/fresh/main') && paths.includes(home + '/src/review'), 'builtin candidates')
const opencode = a.candidates.find(c => c.path === home + '/src/opencode')
assert(opencode && opencode.ro === 1 && opencode.label === '~/src/opencode', 'builtin ro/label')
const cert = a.candidates.find(c => c.path === home + '/alts/main/gvm/cert-data')
assert(cert && cert.ro === 1 && cert.label === '~/alts/main/gvm/cert-data', 'cert ro/label')
const one = a.candidates.find(c => c.path === extraOne)
const ro = a.candidates.find(c => c.path === extraRo)
const hidden = a.candidates.find(c => c.path === extraHidden)
assert(one && one.ro === 0 && one.value === 1, 'extra one')
assert(ro && ro.ro === 1 && ro.value === 1, 'extra ro')
assert(hidden && hidden.ro === 0 && hidden.value === 0, 'extra hidden')
assert(a.defaultSelection.includes(extraOne) && a.defaultSelection.includes(extraRo), 'default extras')
assert(a.defaultSelection.includes(extraHidden) === false, 'value 0 excluded default')
assert(a.defaultSelection.includes(home + '/src/opencode'), 'builtin default ro included')
assert(a.defaultSelection.includes(home + '/src/trich') === false, 'work excluded default')
assert(JSON.stringify(a.candidates) === JSON.stringify(b.candidates), 'extra JSON vs file mismatch')
assert(JSON.stringify(a.defaultSelection) === JSON.stringify(b.defaultSelection), 'defaultSelection file mismatch')
assert(Array.isArray(m.candidates), 'mounts candidates')
assert(JSON.stringify(a.candidates.map(c => ({ path: c.path, label: c.label, ro: c.ro, value: c.value })))
       === JSON.stringify(m.candidates.map(c => ({ path: c.path, label: c.label, ro: c.ro, value: c.value }))),
       'parity candidates with trich-mounts')
assert(JSON.stringify(a.defaultSelection) === JSON.stringify(m.defaultSelection),
       'parity defaultSelection with trich-mounts')
EOF
[ ! -e "$TMP/state-cand" ] || fail "candidates touched runtime/container state"
grep -Fq 'cand-secret-auth-key' "$TMP/cand1.json" "$TMP/cand1.err" "$TMP/cand2.json" "$TMP/cand2.err" \
  && fail "candidates leaked auth contents"
grep -Fq 'cand-config-ignore' "$TMP/cand1.json" "$TMP/cand1.err" && fail "candidates leaked config contents"
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-cand" "$LAUNCHER" candidates --home "$HOME_CAND" --json \
  >"$TMP/cand-nowork.out" 2>"$TMP/cand-nowork.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "candidates missing --cwd exit $rc != 2"
grep -q -- '--cwd' "$TMP/cand-nowork.err" || fail "candidates missing --cwd message"
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-cand" "$LAUNCHER" candidates \
  --cwd "$TMP/no-such-work-dir" --home "$HOME_CAND" --json \
  >"$TMP/cand-badwork.out" 2>"$TMP/cand-badwork.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "candidates bad --cwd exit $rc != 2"
[ ! -e "$TMP/state-cand" ] || fail "candidates error touched runtime state"
pass "candidates JSON/defaultSelection/extra/ro/exclusion + trich-mounts parity + no runtime/auth/config reads"

# 20. Saved spec completeness + resume: not_found/malformed/incomplete, running
#     reuse, mismatch/foreign refusal, stopped/removed restart exact spec, fresh
#     password/health/credential seed, password_file JSON, secret non-leak,
#     backward-compatible old metadata missing new optional fields.
STATE_RES="$TMP/state-resume"
RT_RES="$TMP/rt-resume"
WORK_RES="$TMP/work-resume"
EXTRA_RES_A="$TMP/extra-res-a"
EXTRA_RES_RO="$TMP/extra-res-ro"
EXTRA_RES_X="$TMP/extra-res-x"
EXTRA_RES_B="$TMP/extra-res-b"
WT_RES="$TMP/wt-resume"
DATA_RES="$TMP/data-resume"
mkdir -p "$STATE_RES" "$WORK_RES/agents" "$EXTRA_RES_A" "$EXTRA_RES_RO" \
  "$EXTRA_RES_X" "$EXTRA_RES_B"
chmod 700 "$STATE_RES" "$WORK_RES" "$WORK_RES/agents" "$EXTRA_RES_A" "$EXTRA_RES_RO" \
  "$EXTRA_RES_X" "$EXTRA_RES_B"
EXTRA_RES_JSON=$(node -e '
const [ a, ro, x ] = process.argv.slice(1)
process.stdout.write(JSON.stringify([
  { path: a, value: 1 },
  { path: ro, ro: true, value: 1 },
  { path: x, value: 0 },
]))
' "$EXTRA_RES_A" "$EXTRA_RES_RO" "$EXTRA_RES_X")
PORT_RES=$(node -e 'const net=require("net");const s=net.createServer();s.listen(0,"127.0.0.1",()=>{const p=s.address().port;s.close(()=>process.stdout.write(String(p)))})')
PORT_RES_BAD=$(node -e 'const p=Number(process.argv[1]);process.stdout.write(String(p==65535?65534:p+1))' "$PORT_RES")
AUTH_HASH_BEFORE=$(sha256sum "$AUTH_B" | awk '{print $1}')
FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
  "$LAUNCHER" ensure --buffer-id buf-res --workspace-id ws-res --context-id ctx-res \
  --runtime "$RT_RES" --cwd "$WORK_RES" --worktree-dir "$WT_RES" --data-dir "$DATA_RES" \
  --auth-path "$AUTH_B" --home "$HOME_FAKE" --image resume-image \
  --opencode-bin /usr/local/bin/oc-resume --runtime-kind docker --port "$PORT_RES" \
  --extra "$EXTRA_RES_JSON" --json >"$TMP/res-ensure.json" 2>"$TMP/res-ensure.err" \
  || { cat "$TMP/res-ensure.json" "$TMP/res-ensure.err" >&2; fail "resume setup ensure failed"; }
node - "$TMP/res-ensure.json" "$RT_RES" "$WORK_RES" "$EXTRA_RES_A" "$EXTRA_RES_RO" \
  "$EXTRA_RES_X" "$EXTRA_RES_B" "$WT_RES" "$DATA_RES" "$HOME_FAKE" "$AUTH_B" \
  "$PORT_RES" "$STATE_RES" <<'EOF' || fail "saved spec ensure JSON/server.json check failed"
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')
const [ jf, rt, work, extraA, extraRo, extraX, extraB, wt, data, home, auth, port, state ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const metaDir = path.join(rt, 'opencode/buffers/buf-res')
const meta = JSON.parse(fs.readFileSync(path.join(metaDir, 'server.json'), 'utf8'))
const rawMeta = JSON.stringify(meta)
const pwFile = path.join(metaDir, 'password')
const pw = fs.readFileSync(pwFile, 'utf8').trim()
const assert = (c, m) => { if (!c) fail(m) }
assert(j.schema === 'trich-opencode-ensure/v1', 'ensure schema')
assert(j.action === 'started', 'ensure action')
assert(j.password_file === pwFile, 'ensure password_file ' + j.password_file)
assert(fs.existsSync(j.password_file), 'password_file missing')
assert((fs.statSync(j.password_file).mode & 0o777) === 0o600, 'password_file mode')
assert(j.password_file.endsWith('/password'), 'password_file suffix')
assert(JSON.stringify(j).includes(pw) === false, 'ensure json leaked password')
assert(j.mounts.length === 2, 'ensure mounts count')
assert(meta.schema === 'trich-opencode-buffer/v1', 'meta schema')
for (const k of [ 'url', 'port', 'pid', 'container', 'container_id', 'runtime', 'runtime_kind',
                  'context', 'context_id', 'work', 'worktree', 'worktree_dir', 'data_dir',
                  'auth_path', 'home', 'buffer_id', 'buffer', 'workspace_id', 'workspace',
                  'image', 'opencode_bin', 'entrypoint', 'explicit_port', 'version',
                  'mounts', 'selected_mounts', 'mounts_canonical', 'mounts_hash' ])
  assert(k in meta, 'meta missing ' + k)
assert(meta.buffer_id === 'buf-res' && meta.buffer === 'buf-res', 'meta buffer')
assert(meta.workspace_id === 'ws-res' && meta.workspace === 'ws-res', 'meta workspace')
assert(meta.context === 'ctx-res' && meta.context_id === 'ctx-res', 'meta context')
assert(meta.work === work, 'meta work')
assert(meta.worktree === wt && meta.worktree_dir === wt, 'meta worktree')
assert(meta.data_dir === data, 'meta data_dir')
assert(meta.auth_path === auth, 'meta auth_path')
assert(meta.home === home, 'meta home')
assert(meta.image === 'resume-image', 'meta image')
assert(meta.runtime === 'docker' && meta.runtime_kind === 'docker', 'meta runtime')
assert(meta.opencode_bin === '/usr/local/bin/oc-resume' && meta.entrypoint === '/usr/local/bin/oc-resume', 'meta opencode_bin')
assert(meta.explicit_port === Number(port), 'meta explicit_port')
assert(meta.port === Number(port) && meta.url === 'http://127.0.0.1:' + port, 'meta port/url')
assert(meta.version === '2.4.4', 'meta version')
assert(typeof meta.container_id === 'string' && meta.container_id.length > 0, 'meta container_id')
const expectMounts = [ { path: extraA, ro: 0 }, { path: extraRo, ro: 1 } ]
  .sort((a, b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0)
assert(JSON.stringify(meta.mounts) === JSON.stringify(expectMounts), 'meta mounts ' + JSON.stringify(meta.mounts))
assert(JSON.stringify(meta.selected_mounts) === JSON.stringify(expectMounts.map(m => m.path)), 'meta selected_mounts')
const canonical = JSON.stringify(expectMounts)
assert(meta.mounts_canonical === canonical, 'meta mounts_canonical')
assert(meta.mounts_hash === crypto.createHash('sha256').update(canonical).digest('hex'), 'meta mounts_hash')
assert(rawMeta.includes(extraX) === false && rawMeta.includes(extraB) === false, 'meta leaked unselected mount')
assert(rawMeta.includes(pw) === false, 'server.json leaked password')
assert(rawMeta.includes('sk-test-secret-key-1') === false && rawMeta.includes('sk-other-secret-key-2') === false, 'server.json leaked auth key')
assert(rawMeta.includes('Authorization') === false, 'server.json Authorization')
const cs = JSON.parse(fs.readFileSync(path.join(state, 'containers.json'), 'utf8'))
const c = cs[meta.container]
assert(c && c.status === 'running', 'container running')
assert(c.env.OPENCODE_PASSWORD === pw, 'container env password')
assert(c.image === 'resume-image', 'container image')
assert(c.entrypoint === '/usr/local/bin/oc-resume', 'container entrypoint')
assert(c.init === true, 'container entrypoint override has runtime --init reaping')
assert(c.publish === '127.0.0.1:' + port + ':4096', 'container publish explicit port ' + c.publish)
assert(c.volumes.includes(work + ':' + work), 'volume work')
assert(c.volumes.includes(extraA + ':' + extraA), 'volume extraA')
assert(c.volumes.includes(extraRo + ':' + extraRo + ':ro'), 'volume extraRo ro')
assert(c.volumes.includes(data + ':/home/matt/.local/share/opencode'), 'volume data')
assert(c.volumes.includes(auth + ':/home/matt/.local/share/opencode/auth.json:ro'), 'volume auth ro')
assert(c.volumes.includes(home + '/.gitignore:/home/matt/.gitignore:ro'), 'volume gitignore ro')
assert(c.volumes.includes(home + '/.config/opencode/opencode.json:/home/matt/.config/opencode/opencode.json:ro'), 'volume config ro')
assert(c.volumes.includes(work + '/agents:/home/matt/.config/opencode/agent:ro'), 'volume agents ro')
assert(c.volumes.includes(wt + ':' + wt), 'volume worktree')
assert(c.volumes.length === 9, 'unexpected extra volume count ' + c.volumes.length + ': ' + c.volumes.join(','))
assert(c.volumes.join(',').includes(extraX) === false && c.volumes.join(',').includes(extraB) === false, 'container leaked unselected mount')
assert(JSON.stringify(j).includes(extraX) === false && JSON.stringify(j).includes(extraB) === false, 'ensure json leaked unselected mount')
EOF
PW_RES_1=$(cat "$RT_RES/opencode/buffers/buf-res/password")
grep -Fq -- "$PW_RES_1" "$TMP/res-ensure.json" "$TMP/res-ensure.err" "$RT_RES/opencode/buffers/buf-res/server.json" "$RT_RES/opencode/buffers/buf-res/opencode.log" \
  && fail "resume setup leaked password"
grep -Fq -- 'sk-test-secret-key-1' "$TMP/res-ensure.json" "$TMP/res-ensure.err" "$RT_RES/opencode/buffers/buf-res/server.json" "$RT_RES/opencode/buffers/buf-res/opencode.log" \
  && fail "resume setup leaked auth key"
[ "$(sha256sum "$AUTH_B" | awk '{print $1}')" = "$AUTH_HASH_BEFORE" ] || fail "resume setup modified host auth"
CONTAINER_RES=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/res-ensure.json")

# Missing metadata/runtime and incomplete spec => structured not_found, no mutation.
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-res-missing" \
  "$LAUNCHER" resume --runtime "$TMP/rt-resume-nope" --buffer-id buf-nope --json \
  >"$TMP/res-miss.out" 2>"$TMP/res-miss.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "resume missing runtime exit $rc != 1"
[ ! -e "$TMP/rt-resume-nope" ] || fail "resume missing runtime created runtime dir"
[ ! -e "$TMP/state-res-missing" ] || fail "resume missing runtime called runtime"
node - "$TMP/res-miss.out" "$TMP/res-miss.err" <<'EOF' || fail "resume missing metadata error JSON invalid"
const fs = require('fs')
const [ outF, errF ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const out = JSON.parse(fs.readFileSync(outF, 'utf8'))
const lines = fs.readFileSync(errF, 'utf8').trim().split('\n').filter(Boolean)
const err = JSON.parse(lines[lines.length - 1])
for (const j of [ out, err ]) {
  if (j.schema !== 'trich-opencode-error/v1') fail('schema')
  if (j.ok !== false || j.code !== 'not_found' || j.command !== 'resume') fail('code/fields')
  if (typeof j.message !== 'string' || j.message.length === 0) fail('message')
}
EOF
RT_RES_EMPTY="$TMP/rt-resume-empty"
mkdir -p "$RT_RES_EMPTY/opencode/buffers/buf-no-meta"
chmod 700 "$RT_RES_EMPTY" "$RT_RES_EMPTY/opencode" "$RT_RES_EMPTY/opencode/buffers" \
  "$RT_RES_EMPTY/opencode/buffers/buf-no-meta"
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-res-missing" \
  "$LAUNCHER" resume --runtime "$RT_RES_EMPTY" --buffer-id buf-no-meta --json \
  >"$TMP/res-nometa.out" 2>"$TMP/res-nometa.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "resume missing server.json exit $rc != 1"
node -e 'const fs=require("fs");const j=JSON.parse(fs.readFileSync(process.argv[1],"utf8"));if(j.code!=="not_found")process.exit(1)' \
  "$TMP/res-nometa.out" || fail "resume missing server.json code"
[ ! -e "$RT_RES_EMPTY/opencode/buffers/buf-no-meta/server.json" ] || fail "resume created server.json"
[ ! -e "$RT_RES_EMPTY/opencode/buffers/buf-no-meta/password" ] || fail "resume created password"
[ ! -e "$TMP/state-res-missing" ] || fail "resume missing metadata called runtime"

RT_RES_INC="$TMP/rt-resume-inc"
mkdir -p "$RT_RES_INC/opencode/buffers/buf-inc"
chmod 700 "$RT_RES_INC" "$RT_RES_INC/opencode" "$RT_RES_INC/opencode/buffers" "$RT_RES_INC/opencode/buffers/buf-inc"
node - "$RT_RES_INC/opencode/buffers/buf-inc/server.json" "$WORK_A" "$RT_RES_INC" <<'EOF'
const fs = require('fs')
const crypto = require('crypto')
const [ f, work, rt ] = process.argv.slice(2)
const owner = parseInt(crypto.createHash('sha256').update('trich-opencode-name:' + rt + '\0ctx').digest('hex').slice(0, 8), 16) % 10000000
const container = 'trich-code-' + String(owner).padStart(7, '0') + '-buf-inc'
fs.writeFileSync(f, JSON.stringify({
  url: 'http://127.0.0.1:45999', port: 45999, pid: 1,
  container, runtime: 'docker',
  work, context: 'ctx', image: 'trich-code', version: '2.4.4',
  buffer_id: 'buf-inc', workspace_id: 'ws-inc',
}, null, 2) + '\n', { mode: 0o600 })
EOF
INC_HASH=$(sha256sum "$RT_RES_INC/opencode/buffers/buf-inc/server.json" | awk '{print $1}')
set +e
FAKE_RUNTIME_STATE_DIR="$TMP/state-res-missing" \
  "$LAUNCHER" resume --runtime "$RT_RES_INC" --buffer-id buf-inc --json \
  >"$TMP/res-inc.out" 2>"$TMP/res-inc.err"
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "resume incomplete spec exit $rc != 1"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.code!=="not_found"||!j.message.includes("incomplete"))process.exit(1)' \
  "$TMP/res-inc.out" || fail "resume incomplete spec error JSON"
[ "$(sha256sum "$RT_RES_INC/opencode/buffers/buf-inc/server.json" | awk '{print $1}')" = "$INC_HASH" ] || fail "incomplete resume changed metadata"
[ ! -e "$TMP/state-res-missing" ] || fail "incomplete resume called runtime"

# Malformed/unsafe metadata (secret-like field / unsafe mount path) rejected.
RT_RES_BAD="$TMP/rt-resume-bad"
for bad in badsecret badmount; do
  mkdir -p "$RT_RES_BAD/opencode/buffers/buf-$bad"
  chmod 700 "$RT_RES_BAD" "$RT_RES_BAD/opencode" "$RT_RES_BAD/opencode/buffers" \
    "$RT_RES_BAD/opencode/buffers/buf-$bad"
done
node - "$RT_RES_BAD/opencode/buffers" "$WORK_A" "$RT_RES_BAD" <<'EOF'
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')
const [ base, work, rt ] = process.argv.slice(2)
const owner = parseInt(crypto.createHash('sha256').update('trich-opencode-name:' + rt + '\0ctx').digest('hex').slice(0, 8), 16) % 10000000
const mk = (id, extra) => {
  const mounts = [ { path: 'relative:bad', ro: 0 } ]
  const token = id.length <= 12 ? id : id.slice(0, 7) + '-' + crypto.createHash('sha256').update('trich-opencode-name-buffer:' + id).digest('hex').slice(0, 4)
  const meta = {
    url: 'http://127.0.0.1:45999', port: 45999, pid: 1,
    container: 'trich-code-' + String(owner).padStart(7, '0') + '-' + token, runtime: 'docker',
    work, context: 'ctx', image: 'trich-code', version: '2.4.4',
    buffer_id: id, workspace_id: 'ws-' + id,
    worktree: '/tmp/wt', data_dir: '/tmp/data', auth_path: '/tmp/auth', home: '/tmp',
    mounts, selected_mounts: [ 'relative:bad' ],
  }
  if (id === 'buf-badsecret') {
    delete meta.mounts
    delete meta.selected_mounts
    meta.password = 'do-not-store'
  }
  if (id === 'buf-badmount')
    meta.mounts = mounts
  Object.assign(meta, extra)
  const dir = path.join(base, id)
  fs.writeFileSync(path.join(dir, 'server.json'), JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
}
mk('buf-badsecret', {})
mk('buf-badmount', { mounts: [ { path: 'relative:bad', ro: 0 } ] })
EOF
for bad in badsecret badmount; do
  HASH_BAD=$(sha256sum "$RT_RES_BAD/opencode/buffers/buf-$bad/server.json" | awk '{print $1}')
  set +e
  FAKE_RUNTIME_STATE_DIR="$TMP/state-res-missing" \
    "$LAUNCHER" resume --runtime "$RT_RES_BAD" --buffer-id "buf-$bad" --json \
    >"$TMP/res-$bad.out" 2>"$TMP/res-$bad.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || fail "resume malformed $bad exit $rc != 2"
  node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.code!=="refused"||j.ok!==false)process.exit(1)' \
    "$TMP/res-$bad.out" || fail "resume malformed $bad JSON"
  [ "$(sha256sum "$RT_RES_BAD/opencode/buffers/buf-$bad/server.json" | awk '{print $1}')" = "$HASH_BAD" ] \
    || fail "resume malformed $bad changed metadata"
done
[ ! -e "$TMP/state-res-missing" ] || fail "malformed resume called runtime"
pass "resume missing/incomplete/malformed metadata errors: structured exit 1/2, no mutation"

# Running resume reuses saved spec without repeat flags; explicit matching ok.
CALLS_R1=$(wc -l <"$STATE_RES/calls.jsonl")
META_RES_FILE="$RT_RES/opencode/buffers/buf-res/server.json"
PW_RES_FILE="$RT_RES/opencode/buffers/buf-res/password"
META_RES_BEFORE_REUSE=$(sha256sum "$META_RES_FILE" | awk '{print $1}')
PW_RES_BEFORE_REUSE=$(sha256sum "$PW_RES_FILE" | awk '{print $1}')
FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
  "$LAUNCHER" resume --runtime "$RT_RES" --workspace-id ws-res --json \
  >"$TMP/res-reuse.json" 2>"$TMP/res-reuse.err" \
  || { cat "$TMP/res-reuse.json" "$TMP/res-reuse.err" >&2; fail "resume running reuse failed"; }
FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
  "$LAUNCHER" resume --runtime "$RT_RES" --buffer-id buf-res --cwd "$WORK_RES" \
  --extra "$EXTRA_RES_JSON" --json >"$TMP/res-reuse2.json" 2>"$TMP/res-reuse2.err" \
  || { cat "$TMP/res-reuse2.json" "$TMP/res-reuse2.err" >&2; fail "resume explicit matching reuse failed"; }
node - "$TMP/res-reuse.json" "$TMP/res-reuse2.json" "$CONTAINER_RES" "$PW_RES_FILE" \
  "$META_RES_FILE" "$STATE_RES" "$CALLS_R1" "$EXTRA_RES_A" "$EXTRA_RES_RO" <<'EOF' || fail "resume running reuse JSON/spec check failed"
const fs = require('fs')
const [ f1, f2, name, pwFile, metaFile, state, callsBefore, extraA, extraRo ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
for (const f of [ f1, f2 ]) {
  const raw = fs.readFileSync(f, 'utf8')
  const j = JSON.parse(raw)
  assert(j.schema === 'trich-opencode-ensure/v1', 'schema')
  assert(j.action === 'reused', 'action reused')
  assert(j.container === name, 'container')
  assert(j.password_file === pwFile, 'password_file')
  assert(j.runtime_kind === 'docker' && j.opencode_bin === '/usr/local/bin/oc-resume', 'spec summary fields')
  assert(typeof j.work === 'string' && j.work.length > 0, 'work')
  assert(raw.includes('sk-test-secret-key-1') === false, 'secret')
  assert(raw.includes(fs.readFileSync(pwFile, 'utf8').trim()) === false, 'password')
}
const meta = JSON.parse(fs.readFileSync(metaFile, 'utf8'))
assert(meta.mounts.length === 2, 'meta mounts count')
assert(meta.mounts.some(m => m.path === extraA && m.ro === 0), 'meta extraA')
assert(meta.mounts.some(m => m.path === extraRo && m.ro === 1), 'meta extraRo')
const calls = fs.readFileSync(require('path').join(state, 'calls.jsonl'), 'utf8')
  .trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const runs = calls.filter(c => c.argv[0] === 'run')
assert(runs.length === 1, 'reuse started extra container: ' + runs.length)
EOF
[ "$(sha256sum "$META_RES_FILE" | awk '{print $1}')" = "$META_RES_BEFORE_REUSE" ] || fail "resume reuse changed metadata"
[ "$(sha256sum "$PW_RES_FILE" | awk '{print $1}')" = "$PW_RES_BEFORE_REUSE" ] || fail "resume reuse changed password"
[ "$(sha256sum "$AUTH_B" | awk '{print $1}')" = "$AUTH_HASH_BEFORE" ] || fail "resume reuse modified host auth"
grep -Fq -- "$PW_RES_1" "$TMP/res-reuse.json" "$TMP/res-reuse.err" "$TMP/res-reuse2.json" "$TMP/res-reuse2.err" \
  && fail "resume reuse leaked password"
grep -Fq -- 'sk-test-secret-key-1' "$TMP/res-reuse.json" "$TMP/res-reuse.err" "$TMP/res-reuse2.json" "$TMP/res-reuse2.err" \
  && fail "resume reuse leaked auth key"

# Mismatch refusals exit 2, structured refused, untouched.
check_res_mismatch() {
  label=$1
  shift
  M_BEFORE=$(sha256sum "$META_RES_FILE" | awk '{print $1}')
  P_BEFORE=$(sha256sum "$PW_RES_FILE" | awk '{print $1}')
  C_BEFORE=$(wc -l <"$STATE_RES/calls.jsonl")
  set +e
  FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
    "$LAUNCHER" resume --runtime "$RT_RES" --buffer-id buf-res "$@" --json \
    >"$TMP/res-mm-$label.out" 2>"$TMP/res-mm-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || { cat "$TMP/res-mm-$label.out" "$TMP/res-mm-$label.err" >&2; fail "resume $label mismatch exit $rc != 2"; }
  grep -q 'mismatch' "$TMP/res-mm-$label.err" || fail "resume $label mismatch message"
  grep -q 'refusing to mutate' "$TMP/res-mm-$label.err" || fail "resume $label mismatch refusal"
  node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.code!=="refused"||j.ok!==false)process.exit(1)' \
    "$TMP/res-mm-$label.out" || fail "resume $label mismatch JSON"
  [ "$(sha256sum "$META_RES_FILE" | awk '{print $1}')" = "$M_BEFORE" ] || fail "resume $label mismatch changed metadata"
  [ "$(sha256sum "$PW_RES_FILE" | awk '{print $1}')" = "$P_BEFORE" ] || fail "resume $label mismatch changed password"
  [ "$(wc -l <"$STATE_RES/calls.jsonl")" = "$C_BEFORE" ] || fail "resume $label mismatch called runtime"
}
check_res_mismatch work --cwd "$WORK_B"
check_res_mismatch context --context-id ctx-other
check_res_mismatch mounts --extra "$EXTRA_RES_JSON" --selected "[\"$EXTRA_RES_B\"]"
check_res_mismatch workspace --workspace-id ws-other
check_res_mismatch port --port "$PORT_RES_BAD"
check_res_mismatch image --image other-image
check_res_mismatch runtime-kind --runtime-kind podman
check_res_mismatch opencode-bin --opencode-bin /usr/local/bin/other

# Foreign/mismatched container labels refusal exit 2 untouched.
node - "$STATE_RES/containers.json" "$CONTAINER_RES" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
cs[name].labels['trich.buffer'] = 'other-buffer'
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
M_BEFORE=$(sha256sum "$META_RES_FILE" | awk '{print $1}')
P_BEFORE=$(sha256sum "$PW_RES_FILE" | awk '{print $1}')
C_BEFORE=$(wc -l <"$STATE_RES/calls.jsonl")
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
  "$LAUNCHER" resume --runtime "$RT_RES" --buffer-id buf-res --json \
  >"$TMP/res-foreign.out" 2>"$TMP/res-foreign.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "resume foreign exit $rc != 2"
grep -qi 'foreign\|not owned' "$TMP/res-foreign.err" || fail "resume foreign message"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.code!=="refused")process.exit(1)' \
  "$TMP/res-foreign.out" || fail "resume foreign JSON"
[ "$(sha256sum "$META_RES_FILE" | awk '{print $1}')" = "$M_BEFORE" ] || fail "resume foreign changed metadata"
[ "$(sha256sum "$PW_RES_FILE" | awk '{print $1}')" = "$P_BEFORE" ] || fail "resume foreign changed password"
node - "$STATE_RES/calls.jsonl" "$C_BEFORE" "$CONTAINER_RES" <<'EOF' || fail "resume foreign touched container"
const fs = require('fs')
const [ f, before, name ] = process.argv.slice(2)
const calls = fs.readFileSync(f, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const fresh = calls.slice(Number(before))
for (const c of fresh) {
  if (c.argv[0] === 'run' || c.argv[0] === 'stop' || c.argv[0] === 'rm')
    if (c.argv.includes(name)) process.exit(1)
}
EOF
node - "$STATE_RES/containers.json" "$CONTAINER_RES" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
cs[name].labels['trich.buffer'] = 'buf-res'
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
pass "resume running reuse + work/context/mounts/workspace/port/image/runtime/entrypoint mismatch + foreign refusal untouched"

# Stopped/removed container restarts from exact saved spec with fresh password.
node - "$STATE_RES/containers.json" "$CONTAINER_RES" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) {
  try { process.kill(rec.pid, 'SIGTERM') } catch {}
  rec.status = 'exited'
}
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
sleep 0.2
FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
  "$LAUNCHER" resume --runtime "$RT_RES" --buffer-id buf-res --json \
  >"$TMP/res-started-stopped.json" 2>"$TMP/res-started-stopped.err" \
  || { cat "$TMP/res-started-stopped.json" "$TMP/res-started-stopped.err" >&2; fail "resume stopped restart failed"; }
PW_RES_2=$(cat "$PW_RES_FILE")
[ "$PW_RES_2" != "$PW_RES_1" ] || fail "resume stopped restart reused password"
node - "$TMP/res-started-stopped.json" "$STATE_RES" "$RT_RES" "$WORK_RES" "$EXTRA_RES_A" \
  "$EXTRA_RES_RO" "$EXTRA_RES_X" "$EXTRA_RES_B" "$WT_RES" "$DATA_RES" "$HOME_FAKE" \
  "$AUTH_B" "$PORT_RES" "$PW_RES_2" "$CONTAINER_RES" "$AUTH_HASH_BEFORE" <<'EOF' || fail "resume stopped restart spec/JSON check failed"
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')
const [ jf, state, rt, work, extraA, extraRo, extraX, extraB, wt, data, home, auth,
        port, pw, name, authHashBefore ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
const raw = fs.readFileSync(jf, 'utf8')
const j = JSON.parse(raw)
const pwFile = path.join(rt, 'opencode/buffers/buf-res/password')
assert(j.schema === 'trich-opencode-ensure/v1', 'schema')
assert(j.action === 'started', 'action started')
assert(j.container === name, 'container name')
assert(j.password_file === pwFile, 'password_file')
assert(j.password_file !== undefined && fs.existsSync(j.password_file), 'password_file exists')
assert((fs.statSync(pwFile).mode & 0o777) === 0o600, 'password mode')
assert(fs.readFileSync(pwFile, 'utf8').trim() === pw, 'password matches')
assert(raw.includes(pw) === false, 'json leaked password')
assert(raw.includes('sk-test-secret-key-1') === false, 'json leaked key')
const meta = JSON.parse(fs.readFileSync(path.join(rt, 'opencode/buffers/buf-res/server.json'), 'utf8'))
const rawMeta = JSON.stringify(meta)
assert(meta.action === undefined, 'meta action')
assert(meta.work === work, 'meta work')
assert(meta.worktree === wt && meta.worktree_dir === wt, 'meta worktree')
assert(meta.data_dir === data && meta.auth_path === auth && meta.home === home, 'meta dirs')
assert(meta.image === 'resume-image' && meta.runtime_kind === 'docker', 'meta image/runtime')
assert(meta.opencode_bin === '/usr/local/bin/oc-resume' && meta.entrypoint === '/usr/local/bin/oc-resume', 'meta entrypoint')
assert(meta.explicit_port === Number(port) && meta.port === Number(port), 'meta explicit port')
assert(meta.version === '2.4.4', 'meta version')
const expectMounts = [ { path: extraA, ro: 0 }, { path: extraRo, ro: 1 } ]
  .sort((a, b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0)
assert(JSON.stringify(meta.mounts) === JSON.stringify(expectMounts), 'meta mounts overlaps/unselected')
assert(JSON.stringify(meta.selected_mounts) === JSON.stringify(expectMounts.map(m => m.path)), 'selected mounts')
const canonical = JSON.stringify(expectMounts)
assert(meta.mounts_canonical === canonical, 'canonical')
assert(meta.mounts_hash === crypto.createHash('sha256').update(canonical).digest('hex'), 'hash')
assert(rawMeta.includes(extraX) === false && rawMeta.includes(extraB) === false, 'meta unselected')
assert(rawMeta.includes(pw) === false, 'server json password')
assert(rawMeta.includes('sk-test-secret-key-1') === false, 'server json key')
const cs = JSON.parse(fs.readFileSync(path.join(state, 'containers.json'), 'utf8'))
const c = cs[name]
assert(c && c.status === 'running', 'container running')
assert(c.env.OPENCODE_PASSWORD === pw, 'fresh password env')
assert(c.image === 'resume-image', 'image')
assert(c.entrypoint === '/usr/local/bin/oc-resume', 'entrypoint')
assert(c.init === true, 'restarted container entrypoint override has runtime --init reaping')
assert(c.publish === '127.0.0.1:' + port + ':4096', 'publish ' + c.publish)
assert(c.cmd.join(' ') === 'serve --hostname=0.0.0.0 --port=4096', 'cmd')
assert(c.labels['trich.buffer'] === 'buf-res' && c.labels['trich.workspace'] === 'ws-res', 'labels ids')
assert(c.labels['trich.context'] === 'ctx-res' && c.labels['trich.work'] === work, 'labels ctx/work')
const expected = [
  work + ':' + work,
  extraA + ':' + extraA,
  extraRo + ':' + extraRo + ':ro',
  data + ':/home/matt/.local/share/opencode',
  auth + ':/home/matt/.local/share/opencode/auth.json:ro',
  home + '/.gitignore:/home/matt/.gitignore:ro',
  wt + ':' + wt,
  home + '/.config/opencode/opencode.json:/home/matt/.config/opencode/opencode.json:ro',
  work + '/agents:/home/matt/.config/opencode/agent:ro',
]
for (const v of expected)
  assert(c.volumes.includes(v), 'missing volume ' + v)
assert(c.volumes.length === expected.length, 'volume count ' + c.volumes.length + ': ' + c.volumes.join(','))
for (const v of c.volumes) {
  assert(v.includes(extraX) === false && v.includes(extraB) === false, 'leaked unselected mount ' + v)
}
const credFile = path.join(state, 'credentials-' + name + '.json')
const stored = JSON.parse(fs.readFileSync(credFile, 'utf8'))
assert(stored.cred_legacy_test?.value?.key === 'sk-test-secret-key-1', 'credential test seed')
assert(stored.cred_legacy_other?.value?.key === 'sk-other-secret-key-2', 'credential other seed')
assert(fs.readFileSync(path.join(path.dirname(auth), 'auth.json'), 'utf8').includes('sk-test-secret-key-1'), 'auth intact')
const log = fs.readFileSync(path.join(rt, 'opencode/buffers/buf-res/opencode.log'), 'utf8')
assert(log.includes(pw) === false, 'log password')
assert(log.includes('sk-test-secret-key-1') === false, 'log key')
assert(/secret-check:\[redacted\]/.test(log), 'log redaction')
EOF
[ "$(sha256sum "$AUTH_B" | awk '{print $1}')" = "$AUTH_HASH_BEFORE" ] || fail "resume stopped restart modified host auth"
PW_RES_3=""
SCRIPT_SCAN_SECRETS_RES() {
  label=$1
  shift
  for f in "$@"; do
    [ -e "$f" ] || continue
    for pat in "$PW_RES_1" "$PW_RES_2" "$PW_RES_3" "opencode:$PW_RES_1" "opencode:$PW_RES_2" \
               "sk-test-secret-key-1" "sk-other-secret-key-2" "Authorization"; do
      [ -n "$pat" ] || continue
      if grep -Fq -- "$pat" "$f" 2>/dev/null; then
        fail "resume $label leaked secret into $f"
      fi
    done
  done
}
SCRIPT_SCAN_SECRETS_RES stopped "$TMP/res-started-stopped.json" "$TMP/res-started-stopped.err" \
  "$META_RES_FILE" "$RT_RES/opencode/buffers/buf-res/opencode.log"

# Removed container (absent) restarts again from saved spec, fresh password.
node - "$STATE_RES/containers.json" "$CONTAINER_RES" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
sleep 0.2
FAKE_RUNTIME_STATE_DIR="$STATE_RES" \
  "$LAUNCHER" resume --runtime "$RT_RES" --buffer-id buf-res --json \
  >"$TMP/res-started-absent.json" 2>"$TMP/res-started-absent.err" \
  || { cat "$TMP/res-started-absent.json" "$TMP/res-started-absent.err" >&2; fail "resume absent restart failed"; }
PW_RES_3=$(cat "$PW_RES_FILE")
[ "$PW_RES_3" != "$PW_RES_2" ] || fail "resume absent restart reused password"
node - "$TMP/res-started-absent.json" "$STATE_RES" "$CONTAINER_RES" "$RT_RES" "$PW_RES_3" \
  "$EXTRA_RES_A" "$EXTRA_RES_RO" "$EXTRA_RES_X" "$PORT_RES" <<'EOF' || fail "resume absent restart check failed"
const fs = require('fs')
const path = require('path')
const [ jf, state, name, rt, pw, extraA, extraRo, extraX, port ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
const raw = fs.readFileSync(jf, 'utf8')
const j = JSON.parse(raw)
assert(j.action === 'started' && j.container === name, 'started/container')
assert(j.password_file === path.join(rt, 'opencode/buffers/buf-res/password'), 'password_file')
assert(raw.includes(pw) === false, 'json password')
const cs = JSON.parse(fs.readFileSync(path.join(state, 'containers.json'), 'utf8'))
const c = cs[name]
assert(c && c.status === 'running' && c.env.OPENCODE_PASSWORD === pw, 'container running fresh pw')
assert(c.publish === '127.0.0.1:' + port + ':4096', 'publish')
assert(c.volumes.includes(extraA + ':' + extraA), 'volume A')
assert(c.volumes.includes(extraRo + ':' + extraRo + ':ro'), 'volume RO ro')
assert(c.volumes.includes(extraX) === false, 'unselected X mounted')
assert(c.entrypoint === '/usr/local/bin/oc-resume' && c.image === 'resume-image', 'image/entrypoint')
assert(c.init === true, 'resumed entrypoint container has runtime --init reaping')
const meta = JSON.parse(fs.readFileSync(path.join(rt, 'opencode/buffers/buf-res/server.json'), 'utf8'))
assert(meta.explicit_port === Number(port) && meta.port === Number(port), 'meta port')
assert(meta.mounts.length === 2, 'meta mounts')
assert(JSON.stringify(meta).includes(pw) === false, 'meta pw')
EOF
SCRIPT_SCAN_SECRETS_RES absent "$TMP/res-started-absent.json" "$TMP/res-started-absent.err" \
  "$META_RES_FILE" "$RT_RES/opencode/buffers/buf-res/opencode.log"
FAKE_RUNTIME_STATE_DIR="$STATE_RES" "$LAUNCHER" status --runtime "$RT_RES" --buffer-id buf-res --json \
  >"$TMP/res-status.json" 2>"$TMP/res-status.err" || fail "resume status failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.state!=="running"||j.healthy!==true||j.password_file!==process.argv[2])process.exit(1)' \
  "$TMP/res-status.json" "$PW_RES_FILE" || fail "resume status JSON"
SCRIPT_SCAN_SECRETS_RES status "$TMP/res-status.json" "$TMP/res-status.err"
SCRIPT_SCAN_SECRETS_RES reuse "$TMP/res-reuse.json" "$TMP/res-reuse.err" "$TMP/res-reuse2.json" "$TMP/res-reuse2.err"

# Backward-compatible read/resume of old server.json missing new optional fields.
STATE_OLD="$TMP/state-res-old"
RT_OLD="$TMP/rt-res-old"
mkdir -p "$STATE_OLD"
chmod 700 "$STATE_OLD"
FAKE_RUNTIME_STATE_DIR="$STATE_OLD" \
  "$LAUNCHER" ensure --buffer-id buf-old --workspace-id ws-old --runtime "$RT_OLD" \
  --cwd "$WORK_B" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
  --extra "$EXTRA_RES_JSON" --json >"$TMP/old-ensure.json" 2>"$TMP/old-ensure.err" \
  || { cat "$TMP/old-ensure.err" >&2; fail "old metadata setup ensure failed"; }
OLD_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/old-ensure.json")
OLD_PW=$(cat "$RT_OLD/opencode/buffers/buf-old/password")
node - "$RT_OLD/opencode/buffers/buf-old/server.json" "$STATE_OLD/containers.json" "$OLD_NAME" <<'EOF'
const fs = require('fs')
const [ metaF, stateF, name ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(metaF, 'utf8'))
for (const k of [ 'runtime_kind', 'context_id', 'opencode_bin', 'entrypoint', 'explicit_port',
                  'mounts_canonical', 'mounts_hash' ])
  delete meta[k]
fs.writeFileSync(metaF, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
const cs = JSON.parse(fs.readFileSync(stateF, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(stateF, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
sleep 0.2
FAKE_RUNTIME_STATE_DIR="$STATE_OLD" \
  "$LAUNCHER" resume --runtime "$RT_OLD" --buffer-id buf-old --json \
  >"$TMP/old-resume.json" 2>"$TMP/old-resume.err" \
  || { cat "$TMP/old-resume.json" "$TMP/old-resume.err" >&2; fail "backward-compatible resume failed"; }
OLD_PW2=$(cat "$RT_OLD/opencode/buffers/buf-old/password")
[ "$OLD_PW2" != "$OLD_PW" ] || fail "old metadata resume reused password"
node - "$TMP/old-resume.json" "$STATE_OLD" "$OLD_NAME" "$WORK_B" "$EXTRA_RES_A" \
  "$EXTRA_RES_RO" "$EXTRA_RES_X" "$RT_OLD" "$OLD_PW2" <<'EOF' || fail "backward-compatible resume spec check failed"
const fs = require('fs')
const path = require('path')
const [ jf, state, name, work, extraA, extraRo, extraX, rt, pw ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
const raw = fs.readFileSync(jf, 'utf8')
const j = JSON.parse(raw)
assert(j.action === 'started' && j.container === name, 'started')
assert(raw.includes(pw) === false, 'pw leak')
const cs = JSON.parse(fs.readFileSync(path.join(state, 'containers.json'), 'utf8'))
const c = cs[name]
assert(c && c.status === 'running' && c.env.OPENCODE_PASSWORD === pw, 'container')
assert(c.volumes.includes(work + ':' + work), 'work volume')
assert(c.volumes.includes(extraA + ':' + extraA), 'A volume')
assert(c.volumes.includes(extraRo + ':' + extraRo + ':ro'), 'RO volume')
assert(c.volumes.includes(extraX) === false, 'unselected X')
const meta = JSON.parse(fs.readFileSync(path.join(rt, 'opencode/buffers/buf-old/server.json'), 'utf8'))
assert(meta.runtime_kind === 'docker' && meta.opencode_bin === '' && meta.explicit_port === null, 'rewritten optional fields')
assert(meta.mounts_hash && meta.mounts_hash.length === 64, 'rewritten hash')
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_OLD" "$LAUNCHER" stop --runtime "$RT_OLD" --buffer-id buf-old --json \
  >/dev/null || fail "old resume stop failed"
FAKE_RUNTIME_STATE_DIR="$STATE_RES" "$LAUNCHER" stop --runtime "$RT_RES" --buffer-id buf-res --json \
  >/dev/null || fail "resume test stop failed"
pass "resume stopped/removed restart exact saved spec + fresh password/seed + backward-compatible old metadata"

# 21. prune: stale owned containers/metadata, orphan dirs (incl owned labels),
#     context filter, foreign/live refusal, safe missing/empty runtime, no secrets.
STATE_P="$TMP/state-prune"
RT_P="$TMP/rt-prune"
mkdir -p "$STATE_P"
chmod 700 "$STATE_P"
for spec in live stopped absent foreign; do
  FAKE_RUNTIME_STATE_DIR="$STATE_P" \
    "$LAUNCHER" ensure --buffer-id "buf-$spec" --workspace-id "ws-$spec" \
    --runtime "$RT_P" --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
    --image prune-image --json >"$TMP/prune-setup-$spec.json" 2>"$TMP/prune-setup-$spec.err" \
    || { cat "$TMP/prune-setup-$spec.err" >&2; fail "prune setup $spec failed"; }
done
P_CONTAINER_LIVE=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/prune-setup-live.json")
P_CONTAINER_STOPPED=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/prune-setup-stopped.json")
P_CONTAINER_ABSENT=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/prune-setup-absent.json")
P_CONTAINER_FOREIGN=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/prune-setup-foreign.json")
P_PW_LIVE=$(cat "$RT_P/opencode/buffers/buf-live/password")
P_PW_STOPPED=$(cat "$RT_P/opencode/buffers/buf-stopped/password")
P_PW_ABSENT=$(cat "$RT_P/opencode/buffers/buf-absent/password")
P_PW_FOREIGN=$(cat "$RT_P/opencode/buffers/buf-foreign/password")
node - "$STATE_P/containers.json" "$P_CONTAINER_STOPPED" "$P_CONTAINER_ABSENT" "$P_CONTAINER_FOREIGN" <<'EOF'
const fs = require('fs')
const [ f, stopped, absent, foreign ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
if (cs[stopped]) {
  try { process.kill(cs[stopped].pid, 'SIGTERM') } catch {}
  cs[stopped].status = 'exited'
}
if (cs[absent]) {
  try { process.kill(cs[absent].pid, 'SIGTERM') } catch {}
  delete cs[absent]
}
if (cs[foreign])
  cs[foreign].labels['trich.buffer'] = 'other-buffer'
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
P_META_LIVE="$RT_P/opencode/buffers/buf-live/server.json"
P_META_FOREIGN="$RT_P/opencode/buffers/buf-foreign/server.json"
P_META_STOPPED="$RT_P/opencode/buffers/buf-stopped/server.json"
P_META_ABSENT="$RT_P/opencode/buffers/buf-absent/server.json"
P_HASH_LIVE=$(sha256sum "$P_META_LIVE" | awk '{print $1}')
P_HASH_FOREIGN=$(sha256sum "$P_META_FOREIGN" | awk '{print $1}')
P_HASH_STOPPED=$(sha256sum "$P_META_STOPPED" | awk '{print $1}')
P_HASH_ABSENT=$(sha256sum "$P_META_ABSENT" | awk '{print $1}')
CALLS_P=$(wc -l <"$STATE_P/calls.jsonl")
# Context filter skips all buffers for another context, no runtime calls.
FAKE_RUNTIME_STATE_DIR="$STATE_P" "$LAUNCHER" prune --runtime "$RT_P" --context-id ctx-other --json \
  >"$TMP/prune-ctx.json" 2>"$TMP/prune-ctx.err" || fail "prune context filter failed"
node - "$TMP/prune-ctx.json" <<'EOF' || fail "prune context filter JSON"
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.schema !== 'trich-opencode-prune/v1') process.exit(1)
if (j.removed.length !== 0 || j.errors.length !== 0) process.exit(1)
if (j.skipped.length !== 4) process.exit(1)
if (j.skipped.some(s => s.reason !== 'context_mismatch')) process.exit(1)
EOF
[ "$(wc -l <"$STATE_P/calls.jsonl")" -ge "$CALLS_P" ] || fail "prune context filter lost calls"
node - "$STATE_P/calls.jsonl" "$CALLS_P" <<'EOF' || fail "prune context filter mutated runtime"
const fs = require('fs')
const [ f, before ] = process.argv.slice(2)
const calls = fs.readFileSync(f, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
for (const c of calls.slice(Number(before))) {
  if (c.argv[0] === 'run' || c.argv[0] === 'stop' || c.argv[0] === 'rm')
    process.exit(1)
}
EOF
[ "$(sha256sum "$P_META_LIVE" | awk '{print $1}')" = "$P_HASH_LIVE" ] || fail "prune context changed live metadata"
[ "$(sha256sum "$P_META_STOPPED" | awk '{print $1}')" = "$P_HASH_STOPPED" ] || fail "prune context changed stopped metadata"
[ "$(sha256sum "$P_META_ABSENT" | awk '{print $1}')" = "$P_HASH_ABSENT" ] || fail "prune context changed absent metadata"
[ "$(sha256sum "$P_META_FOREIGN" | awk '{print $1}')" = "$P_HASH_FOREIGN" ] || fail "prune context changed foreign metadata"

# Create orphan dirs: one with no container, one with an owned stopped container.
mkdir -p "$RT_P/opencode/buffers/buf-orphan" "$RT_P/opencode/buffers/buf-orph2"
chmod 700 "$RT_P/opencode/buffers/buf-orphan" "$RT_P/opencode/buffers/buf-orph2"
printf 'orphan-pass\n' >"$RT_P/opencode/buffers/buf-orphan/password"
printf 'orphan log\n' >"$RT_P/opencode/buffers/buf-orphan/opencode.log"
chmod 600 "$RT_P/opencode/buffers/buf-orphan/password" "$RT_P/opencode/buffers/buf-orphan/opencode.log"
RHASH_P=$(node -e 'const c=require("crypto");process.stdout.write(c.createHash("sha256").update("trich-opencode-runtime:"+process.argv[1]).digest("hex").slice(0,16))' "$RT_P")
P_ORPH2_NAME="trich-opencode-ctx-buf-orph2-deadbeef1234"
node - "$STATE_P/containers.json" "$P_ORPH2_NAME" "$RHASH_P" "$WORK_A" <<'EOF'
const fs = require('fs')
const [ f, name, rhash, work ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
cs[name] = {
  name,
  status: 'exited',
  pid: 999999,
  port: 45998,
  labels: {
    'trich.code': '1',
    'trich.opencode': '1',
    'trich.component': 'opencode',
    'trich.runtime': rhash,
    'trich.context': 'ctx',
    'trich.work': work,
    'trich.buffer': 'buf-orph2',
    'trich.workspace': 'ws-orph2',
  },
  volumes: [],
  env: {},
  image: 'prune-image',
  cmd: [ 'serve' ],
  entrypoint: null,
  publish: '127.0.0.1:0:4096',
  rm: true,
  logs: '',
  kind: 'docker',
}
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF

FAKE_RUNTIME_STATE_DIR="$STATE_P" "$LAUNCHER" prune --runtime "$RT_P" --json \
  >"$TMP/prune.json" 2>"$TMP/prune.err" || { cat "$TMP/prune.json" "$TMP/prune.err" >&2; fail "prune failed"; }
node - "$TMP/prune.json" "$STATE_P/containers.json" "$RT_P" "$P_CONTAINER_LIVE" \
  "$P_CONTAINER_STOPPED" "$P_CONTAINER_ABSENT" "$P_CONTAINER_FOREIGN" "$P_ORPH2_NAME" <<'EOF' || fail "prune JSON/state check failed"
const fs = require('fs')
const path = require('path')
const [ jf, stateF, rt, live, stopped, absent, foreign, orph2 ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
const raw = fs.readFileSync(jf, 'utf8')
const j = JSON.parse(raw)
assert(j.schema === 'trich-opencode-prune/v1', 'schema')
assert(Array.isArray(j.removed) && Array.isArray(j.skipped) && Array.isArray(j.errors), 'arrays')
assert(j.errors.length === 0, 'errors: ' + JSON.stringify(j.errors))
const removedContainer = j.removed.filter(x => x.kind === 'container')
const removedMeta = j.removed.filter(x => x.kind === 'metadata')
const removedDir = j.removed.filter(x => x.kind === 'dir')
assert(removedContainer.some(x => x.container === stopped && x.buffer_id === 'buf-stopped'), 'stopped container removed')
assert(removedContainer.some(x => x.container === orph2 && x.buffer_id === 'buf-orph2'), 'orphan owned container removed')
assert(removedContainer.some(x => x.container === live) === false, 'live container must not be removed')
assert(removedContainer.some(x => x.container === foreign) === false, 'foreign container must not be removed')
assert(removedMeta.some(x => x.buffer_id === 'buf-stopped' && x.cleaned.includes('server.json') && x.cleaned.includes('password')), 'stopped metadata cleaned')
assert(removedMeta.some(x => x.buffer_id === 'buf-absent' && x.cleaned.includes('server.json') && x.cleaned.includes('password')), 'absent metadata cleaned')
assert(removedMeta.some(x => x.buffer_id === 'buf-live') === false, 'live metadata must remain')
assert(removedMeta.some(x => x.buffer_id === 'buf-foreign') === false, 'foreign metadata must remain')
assert(removedDir.some(x => x.buffer_id === 'buf-orphan'), 'orphan dir removed')
assert(removedDir.some(x => x.buffer_id === 'buf-orph2'), 'orphan owned dir removed')
assert(j.skipped.some(x => x.buffer_id === 'buf-live' && x.reason === 'live'), 'live skipped')
assert(j.skipped.some(x => x.buffer_id === 'buf-foreign' && x.reason === 'foreign_or_mismatched_labels'), 'foreign skipped')
const cs = JSON.parse(fs.readFileSync(stateF, 'utf8'))
assert(cs[live] && cs[live].status === 'running', 'live container state')
assert(cs[foreign] && cs[foreign].status === 'running', 'foreign container state')
assert(cs[foreign].labels['trich.buffer'] === 'other-buffer', 'foreign labels untouched')
assert(cs[stopped] === undefined, 'stopped container left')
assert(cs[absent] === undefined, 'absent container appeared')
assert(cs[orph2] === undefined, 'orphan container left')
const base = path.join(rt, 'opencode/buffers')
assert(fs.existsSync(path.join(base, 'buf-live/server.json')), 'live metadata gone')
assert(fs.existsSync(path.join(base, 'buf-live/password')), 'live password gone')
assert(fs.existsSync(path.join(base, 'buf-foreign/server.json')), 'foreign metadata gone')
assert(fs.existsSync(path.join(base, 'buf-foreign/password')), 'foreign password gone')
assert(fs.existsSync(path.join(base, 'buf-stopped/server.json')) === false, 'stopped metadata left')
assert(fs.existsSync(path.join(base, 'buf-stopped/password')) === false, 'stopped password left')
assert(fs.existsSync(path.join(base, 'buf-stopped/opencode.log')), 'stopped log removed')
assert(fs.existsSync(path.join(base, 'buf-absent/server.json')) === false, 'absent metadata left')
assert(fs.existsSync(path.join(base, 'buf-absent/password')) === false, 'absent password left')
assert(fs.existsSync(path.join(base, 'buf-orphan')) === false, 'orphan dir left')
assert(fs.existsSync(path.join(base, 'buf-orph2')) === false, 'orphan owned dir left')
assert(raw.includes('orphan-pass') === false, 'orphan password leaked')
EOF
[ "$(sha256sum "$P_META_LIVE" | awk '{print $1}')" = "$P_HASH_LIVE" ] || fail "prune changed live metadata"
[ "$(sha256sum "$P_META_FOREIGN" | awk '{print $1}')" = "$P_HASH_FOREIGN" ] || fail "prune changed foreign metadata"
for pat in "$P_PW_LIVE" "$P_PW_STOPPED" "$P_PW_ABSENT" "$P_PW_FOREIGN" \
           "opencode:$P_PW_LIVE" "opencode:$P_PW_FOREIGN" \
           'sk-test-secret-key-1' 'sk-other-secret-key-2' 'Authorization'; do
  for f in "$TMP/prune.json" "$TMP/prune.err" "$P_META_LIVE" "$P_META_FOREIGN" \
           "$RT_P/opencode/buffers/buf-live/opencode.log" \
           "$RT_P/opencode/buffers/buf-foreign/opencode.log"; do
    if grep -Fq -- "$pat" "$f" 2>/dev/null; then
      fail "prune leaked secret into $f"
    fi
  done
done

# Safe on missing/empty runtime, no creation.
FAKE_RUNTIME_STATE_DIR="$TMP/state-prune-missing" \
  "$LAUNCHER" prune --runtime "$TMP/rt-prune-nope" --json >"$TMP/prune-missing.json" 2>"$TMP/prune-missing.err" \
  || fail "prune missing runtime failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.schema!=="trich-opencode-prune/v1"||j.removed.length||j.skipped.length||j.errors.length)process.exit(1)' \
  "$TMP/prune-missing.json" || fail "prune missing runtime JSON"
[ ! -e "$TMP/rt-prune-nope" ] || fail "prune missing runtime created dir"
[ ! -e "$TMP/state-prune-missing" ] || fail "prune missing runtime called runtime"
RT_P_EMPTY="$TMP/rt-prune-empty"
mkdir -p "$RT_P_EMPTY"
chmod 700 "$RT_P_EMPTY"
FAKE_RUNTIME_STATE_DIR="$TMP/state-prune-missing" \
  "$LAUNCHER" prune --runtime "$RT_P_EMPTY" --json >"$TMP/prune-empty.json" 2>"$TMP/prune-empty.err" \
  || fail "prune empty runtime failed"
[ "$(find "$RT_P_EMPTY" -mindepth 1 | wc -l)" -eq 0 ] || fail "prune empty runtime created files"
[ ! -e "$TMP/state-prune-missing" ] || fail "prune empty runtime called runtime"
# Cleanup prune fake containers for test hygiene.
node - "$STATE_P/containers.json" <<'EOF'
const fs = require('fs')
const [ f ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
for (const rec of Object.values(cs))
  try { process.kill(rec.pid, 'SIGTERM') } catch {}
fs.writeFileSync(f, '{}' + '\n', { mode: 0o600 })
EOF
pass "prune stale owned containers/metadata + orphan dirs + foreign/live refusal + context filter + safe empty/missing + no secrets"

# 22. buffer <subcommand> alias dispatch for all per-buffer/read-only commands.
STATE_A="$TMP/state-alias"
RT_A="$TMP/rt-alias"
mkdir -p "$STATE_A"
chmod 700 "$STATE_A"
FAKE_RUNTIME_STATE_DIR="$STATE_A" \
  "$LAUNCHER" buffer ensure --buffer-id buf-alias --workspace-id ws-alias \
  --runtime "$RT_A" --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
  --image alias-image --extra "$EXTRA_RES_JSON" --json \
  >"$TMP/alias-ensure.json" 2>"$TMP/alias-ensure.err" \
  || { cat "$TMP/alias-ensure.json" "$TMP/alias-ensure.err" >&2; fail "buffer ensure failed"; }
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.action!=="started"||j.buffer_id!=="buf-alias"||j.password_file!==process.argv[2])process.exit(1)' \
  "$TMP/alias-ensure.json" "$RT_A/opencode/buffers/buf-alias/password" \
  || fail "buffer ensure JSON"
ALIAS_PW=$(cat "$RT_A/opencode/buffers/buf-alias/password")
for sub in start up; do
  FAKE_RUNTIME_STATE_DIR="$STATE_A" \
    "$LAUNCHER" buffer "$sub" --buffer-id buf-alias --workspace-id ws-alias \
    --runtime "$RT_A" --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" \
    --image alias-image --extra "$EXTRA_RES_JSON" --json \
    >"$TMP/alias-$sub.json" 2>"$TMP/alias-$sub.err" \
    || { cat "$TMP/alias-$sub.err" >&2; fail "buffer $sub failed"; }
  node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.action!=="reused")process.exit(1)' \
    "$TMP/alias-$sub.json" || fail "buffer $sub JSON"
done
FAKE_RUNTIME_STATE_DIR="$STATE_A" \
  "$LAUNCHER" buffer resume --runtime "$RT_A" --workspace-id ws-alias --json \
  >"$TMP/alias-resume.json" 2>"$TMP/alias-resume.err" \
  || { cat "$TMP/alias-resume.json" "$TMP/alias-resume.err" >&2; fail "buffer resume failed"; }
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.action!=="reused"||j.password_file!==process.argv[2])process.exit(1)' \
  "$TMP/alias-resume.json" "$RT_A/opencode/buffers/buf-alias/password" \
  || fail "buffer resume JSON"
FAKE_RUNTIME_STATE_DIR="$STATE_A" "$LAUNCHER" buffer status --runtime "$RT_A" --buffer-id buf-alias --json \
  >"$TMP/alias-status.json" 2>"$TMP/alias-status.err" || fail "buffer status failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.state!=="running"||j.healthy!==true)process.exit(1)' \
  "$TMP/alias-status.json" || fail "buffer status JSON"
FAKE_RUNTIME_STATE_DIR="$STATE_A" "$LAUNCHER" buffer logs --runtime "$RT_A" --buffer-id buf-alias -n 50 \
  >"$TMP/alias-logs.out" 2>"$TMP/alias-logs.err" || fail "buffer logs failed"
grep -Fq 'buffer=buf-alias' "$TMP/alias-logs.out" || fail "buffer logs content"
FAKE_RUNTIME_STATE_DIR="$STATE_A" "$LAUNCHER" buffer candidates --cwd "$WORK_A" --home "$HOME_FAKE" --json \
  >"$TMP/alias-cand.json" 2>"$TMP/alias-cand.err" || fail "buffer candidates failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.schema!=="trich-opencode-candidates/v1")process.exit(1)' \
  "$TMP/alias-cand.json" || fail "buffer candidates JSON"
FAKE_RUNTIME_STATE_DIR="$STATE_A" "$LAUNCHER" buffer prune --runtime "$RT_A" --json \
  >"$TMP/alias-prune.json" 2>"$TMP/alias-prune.err" || fail "buffer prune failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.schema!=="trich-opencode-prune/v1"||j.removed.length||j.errors.length)process.exit(1)' \
  "$TMP/alias-prune.json" || fail "buffer prune did not keep live"
for pat in "$ALIAS_PW" "opencode:$ALIAS_PW" 'sk-test-secret-key-1' 'Authorization'; do
  for f in "$TMP/alias-ensure.json" "$TMP/alias-ensure.err" "$TMP/alias-start.json" \
           "$TMP/alias-start.err" "$TMP/alias-up.json" "$TMP/alias-up.err" \
           "$TMP/alias-resume.json" "$TMP/alias-resume.err" "$TMP/alias-status.json" \
           "$TMP/alias-status.err" "$TMP/alias-logs.out" "$TMP/alias-cand.json" \
           "$TMP/alias-prune.json" "$TMP/alias-prune.err" \
           "$RT_A/opencode/buffers/buf-alias/server.json" \
           "$RT_A/opencode/buffers/buf-alias/opencode.log"; do
    if grep -Fq -- "$pat" "$f" 2>/dev/null; then
      fail "buffer alias leaked secret into $f"
    fi
  done
done
FAKE_RUNTIME_STATE_DIR="$STATE_A" "$LAUNCHER" buffer stop --runtime "$RT_A" --buffer-id buf-alias --json \
  >"$TMP/alias-stop.json" 2>"$TMP/alias-stop.err" || fail "buffer stop failed"
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.stopped!==true)process.exit(1)' \
  "$TMP/alias-stop.json" || fail "buffer stop JSON"
set +e
"$LAUNCHER" buffer nope >"$TMP/alias-bad.out" 2>"$TMP/alias-bad.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "buffer unknown subcommand exit $rc != 2"
pass "buffer alias ensure/start/up/resume/status/logs/candidates/prune/stop + no secrets"

# 24. Hardening: strict selected allowlist, path/mount validation parity,
#     symlink/root/traversal/colon/control/overlap refusals, ro preservation.
STATE_H="$TMP/state-hard"
RT_H="$TMP/rt-hard"
HOME_H="$TMP/home-hard"
WORK_H="$HOME_H/work"
AUTH_H="$HOME_H/auth.json"
EXTRA_H="$HOME_H/extra-ok"
BUILTIN_RO="$HOME_H/src/opencode"
mkdir -p "$STATE_H" "$HOME_H" "$WORK_H" "$EXTRA_H" "$BUILTIN_RO"
printf '{"test":{"type":"api","key":"sk-hard-default-key"}}\n' >"$AUTH_H"
chmod 700 "$STATE_H" "$HOME_H" "$WORK_H" "$EXTRA_H" "$BUILTIN_RO"
chmod 600 "$AUTH_H"
CONTROL_PATH=$(node -e 'process.stdout.write(process.argv[1] + "/bad\u0001path")' "$TMP")
CONTROL_EXTRA_JSON="$TMP/hard-control-extra.json"
node - "$CONTROL_EXTRA_JSON" "$HOME_H" <<'EOF'
const fs = require('fs')
const [ f, home ] = process.argv.slice(2)
fs.writeFileSync(f, JSON.stringify([ home + '/bad\u0000path' ]) + '\n', { mode: 0o600 })
EOF
REAL_DIR_H="$TMP/hard-real-dir"
LINK_DIR_H="$TMP/hard-link-dir"
REAL_PARENT_H="$TMP/hard-parent-real"
LINK_PARENT_H="$TMP/hard-link-parent"
LINK_AUTH_H="$TMP/hard-link-auth.json"
LINK_HOME_H="$TMP/hard-link-home"
mkdir -p "$REAL_DIR_H" "$REAL_PARENT_H"
chmod 700 "$REAL_DIR_H" "$REAL_PARENT_H"
printf '{"test":{"type":"api","key":"sk-hard-parent"}}\n' >"$REAL_PARENT_H/auth.json"
chmod 600 "$REAL_PARENT_H/auth.json"
ln -sfn "$REAL_DIR_H" "$LINK_DIR_H"
ln -sfn "$REAL_PARENT_H" "$LINK_PARENT_H"
ln -sfn "$AUTH_H" "$LINK_AUTH_H"
ln -sfn "$HOME_H" "$LINK_HOME_H"
mkdir -p "$WORK_H/sub" "$TMP/ov-root/work" "$TMP/ov-wt" "$TMP/hard-auth-dir"
chmod 700 "$WORK_H/sub" "$TMP/ov-root" "$TMP/ov-root/work" "$TMP/ov-wt" "$TMP/hard-auth-dir"
printf '{}\n' >"$WORK_H/auth-inside.json"
chmod 600 "$WORK_H/auth-inside.json"
printf 'not-a-dir\n' >"$TMP/hard-work-file"
printf 'not-a-dir\n' >"$TMP/hard-data-file"
printf 'not-a-dir\n' >"$TMP/hard-extra-file"
chmod 600 "$TMP/hard-work-file" "$TMP/hard-data-file" "$TMP/hard-extra-file"

refuse_h() {
  label=$1
  shift
  set +e
  FAKE_RUNTIME_STATE_DIR="$STATE_H" "$LAUNCHER" "$@" \
    >"$TMP/h-$label.out" 2>"$TMP/h-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/h-$label.out" "$TMP/h-$label.err" >&2
    fail "hardening $label exit $rc != 2"
  }
}

BASE_H=(ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
        --cwd "$WORK_H" --home "$HOME_H" --auth-path "$AUTH_H")
# Selected privacy wall: only known Trich candidates; no arbitrary host paths.
refuse_h sel-home "${BASE_H[@]}" --selected '["/home/matt"]' --json
grep -Eqi 'known trich candidate|overlaps|refusing' "$TMP/h-sel-home.err" || fail "selected unknown message"
refuse_h sel-work "${BASE_H[@]}" --selected "[\"$WORK_H\"]" --json
grep -qi 'workspace\|known trich candidate\|overlap' "$TMP/h-sel-work.err" || fail "selected work message"
refuse_h sel-unknown "${BASE_H[@]}" --selected "[\"$EXTRA_H\"]" --json
grep -qi 'known trich candidate\|overlaps' "$TMP/h-sel-unknown.err" || fail "selected unknown extra message"
# nested/selected cwd-relative mount allowed (per-buffer cwd model): refuse_h sel-descendant "${BASE_H[@]}" --extra "[{\"path\":\"$WORK_H/sub\"}]" \
#   --selected "[\"$WORK_H/sub\"]" --json
# grep -qi 'overlap' "$TMP/h-sel-descendant.err" || fail "selected descendant overlap message"
# nested selected parent allowed: refuse_h sel-parent-extra "${BASE_H[@]}" --extra "[{\"path\":\"$HOME_H\",\"value\":1}]" --json
# grep -qi 'overlap' "$TMP/h-sel-parent-extra.err" || fail "selected parent extra overlap message"

# Colon, control/NUL, root, traversal refusals across fields/inputs.
refuse_h colon-work ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$TMP/work:bad" --home "$HOME_H" --auth-path "$AUTH_H" --json
grep -q "':'" "$TMP/h-colon-work.err" || fail "colon work message"
refuse_h colon-wt "${BASE_H[@]}" --worktree-dir "$TMP/wt:bad" --json
grep -q "':'" "$TMP/h-colon-wt.err" || fail "colon worktree message"
refuse_h colon-data "${BASE_H[@]}" --data-dir "$TMP/data:bad" --json
grep -q "':'" "$TMP/h-colon-data.err" || fail "colon data message"
refuse_h colon-auth "${BASE_H[@]}" --auth-path "$TMP/auth:bad" --json
grep -q "':'" "$TMP/h-colon-auth.err" || fail "colon auth message"
refuse_h colon-home ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$WORK_H" --home "$TMP/home:bad" --auth-path "$AUTH_H" --json
grep -q "':'" "$TMP/h-colon-home.err" || fail "colon home message"
refuse_h colon-extra "${BASE_H[@]}" --extra "[\"$TMP/extra:bad\"]" --json
grep -q "':'" "$TMP/h-colon-extra.err" || fail "colon extra message"
refuse_h colon-selected "${BASE_H[@]}" --extra "[\"$EXTRA_H\"]" \
  --selected "[\"$TMP/extra:bad\"]" --json
grep -q "':'" "$TMP/h-colon-selected.err" || fail "colon selected message"
refuse_h control-work ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$CONTROL_PATH" --home "$HOME_H" --auth-path "$AUTH_H" --json
grep -qi 'control' "$TMP/h-control-work.err" || fail "control work message"
refuse_h control-extra "${BASE_H[@]}" --extra-json "$CONTROL_EXTRA_JSON" --json
grep -qi 'control' "$TMP/h-control-extra.err" || fail "control extra message"
refuse_h root-work ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd / --home "$HOME_H" --auth-path "$AUTH_H" --json
grep -qi 'root' "$TMP/h-root-work.err" || fail "root work message"
refuse_h root-wt "${BASE_H[@]}" --worktree-dir / --json
grep -qi 'root' "$TMP/h-root-wt.err" || fail "root worktree message"
refuse_h root-data "${BASE_H[@]}" --data-dir / --json
grep -qi 'root' "$TMP/h-root-data.err" || fail "root data message"
refuse_h root-auth "${BASE_H[@]}" --auth-path / --json
grep -qi 'root' "$TMP/h-root-auth.err" || fail "root auth message"
refuse_h root-home ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$WORK_H" --home / --auth-path "$AUTH_H" --json
grep -qi 'root' "$TMP/h-root-home.err" || fail "root home message"
refuse_h root-extra "${BASE_H[@]}" --extra '["/"]' --json
grep -qi 'root' "$TMP/h-root-extra.err" || fail "root extra message"
refuse_h root-selected "${BASE_H[@]}" --extra "[\"$EXTRA_H\"]" --selected '["/"]' --json
grep -qi 'root' "$TMP/h-root-selected.err" || fail "root selected message"
refuse_h trav-work ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$WORK_H/../work" --home "$HOME_H" --auth-path "$AUTH_H" --json
grep -q '\.\.' "$TMP/h-trav-work.err" || fail "traversal work message"
refuse_h trav-wt "${BASE_H[@]}" --worktree-dir "$TMP/../wt" --json
grep -q '\.\.' "$TMP/h-trav-wt.err" || fail "traversal worktree message"
refuse_h trav-data "${BASE_H[@]}" --data-dir "$TMP/../data" --json
grep -q '\.\.' "$TMP/h-trav-data.err" || fail "traversal data message"
refuse_h trav-auth "${BASE_H[@]}" --auth-path "$AUTH_H/../auth.json" --json
grep -q '\.\.' "$TMP/h-trav-auth.err" || fail "traversal auth message"
refuse_h trav-extra "${BASE_H[@]}" --extra "[\"$HOME_H/../home-hard/extra-ok\"]" --json
grep -q '\.\.' "$TMP/h-trav-extra.err" || fail "traversal extra message"
refuse_h trav-selected "${BASE_H[@]}" --extra "[\"$EXTRA_H\"]" \
  --selected "[\"$HOME_H/../home-hard/extra-ok\"]" --json
grep -q '\.\.' "$TMP/h-trav-selected.err" || fail "traversal selected message"

# Symlink source and parent refusals.
refuse_h sym-work ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$LINK_DIR_H" --home "$HOME_H" --auth-path "$AUTH_H" --json
grep -qi 'symlink' "$TMP/h-sym-work.err" || fail "symlink work message"
refuse_h sym-wt "${BASE_H[@]}" --worktree-dir "$LINK_DIR_H/wt" --json
grep -qi 'symlink' "$TMP/h-sym-wt.err" || fail "symlink worktree parent message"
refuse_h sym-data "${BASE_H[@]}" --data-dir "$LINK_DIR_H/data" --json
grep -qi 'symlink' "$TMP/h-sym-data.err" || fail "symlink data parent message"
refuse_h sym-auth "${BASE_H[@]}" --auth-path "$LINK_AUTH_H" --json
grep -qi 'symlink' "$TMP/h-sym-auth.err" || fail "symlink auth message"
refuse_h sym-auth-parent "${BASE_H[@]}" --auth-path "$LINK_PARENT_H/auth.json" --json
grep -qi 'symlink' "$TMP/h-sym-auth-parent.err" || fail "symlink auth parent message"
refuse_h sym-home ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$WORK_H" --home "$LINK_HOME_H" --auth-path "$AUTH_H" --json
grep -qi 'symlink' "$TMP/h-sym-home.err" || fail "symlink home message"
refuse_h sym-extra "${BASE_H[@]}" --extra "[\"$LINK_DIR_H\"]" --json
grep -qi 'symlink' "$TMP/h-sym-extra.err" || fail "symlink extra message"
refuse_h sym-selected "${BASE_H[@]}" --extra "[\"$REAL_DIR_H\"]" \
  --selected "[\"$LINK_DIR_H\"]" --json
grep -qi 'symlink' "$TMP/h-sym-selected.err" || fail "symlink selected message"

# Existing path type mismatches refused.
refuse_h type-work ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
  --cwd "$TMP/hard-work-file" --home "$HOME_H" --auth-path "$AUTH_H" --json
grep -qi 'not a directory' "$TMP/h-type-work.err" || fail "work file type message"
refuse_h type-data "${BASE_H[@]}" --data-dir "$TMP/hard-data-file" --json
grep -qi 'not a directory' "$TMP/h-type-data.err" || fail "data file type message"
refuse_h type-auth "${BASE_H[@]}" --auth-path "$TMP/hard-auth-dir" --json
grep -qi 'not a regular file' "$TMP/h-type-auth.err" || fail "auth dir type message"
refuse_h type-extra "${BASE_H[@]}" --extra "[\"$TMP/hard-extra-file\"]" --json
grep -qi 'not a directory' "$TMP/h-type-extra.err" || fail "extra file type message"
refuse_h type-selected "${BASE_H[@]}" --selected "[\"$TMP/hard-extra-file\"]" --json
grep -qi 'not a directory' "$TMP/h-type-selected.err" || fail "selected file type message"
refuse_h type-wt "${BASE_H[@]}" --worktree-dir "$TMP/hard-extra-file" --json
grep -qi 'not a directory' "$TMP/h-type-wt.err" || fail "worktree file type message"

# Duplicate/overlapping mount destinations/sources refused.
refuse_h overlap-data "${BASE_H[@]}" --data-dir "$WORK_H" --json
grep -qi 'overlap\|duplicate' "$TMP/h-overlap-data.err" || fail "overlap data message"
refuse_h overlap-wt "${BASE_H[@]}" --worktree-dir "$WORK_H" --json
grep -qi 'overlap\|duplicate' "$TMP/h-overlap-wt.err" || fail "overlap worktree message"
# nested auth allowed: refuse_h overlap-auth "${BASE_H[@]}" --auth-path "$WORK_H/auth-inside.json" --json
# grep -qi 'overlap\|duplicate' "$TMP/h-overlap-auth.err" || fail "overlap auth message"
# nested worktree/data allowed: refuse_h overlap-wt-data "${BASE_H[@]}" --worktree-dir "$TMP/ov-wt" \
#   --data-dir "$TMP/ov-wt/data" --json
# grep -qi 'overlap\|duplicate' "$TMP/h-overlap-wt-data.err" || fail "overlap worktree/data message"
# nested worktree root allowed: refuse_h overlap-worktree-root ensure --buffer-id buf-hard --workspace-id ws-hard --runtime "$RT_H" \
#   --cwd "$TMP/ov-root/work" --worktree-dir "$TMP/ov-root" \
#   --home "$HOME_H" --auth-path "$AUTH_H" --json
# grep -qi 'overlap\|duplicate' "$TMP/h-overlap-worktree-root.err" || fail "overlap worktree root message"

# No refusal ran/created a container.
if [ -f "$STATE_H/containers.json" ]; then
  node - "$STATE_H/containers.json" <<'EOF' || fail "hardening refusal left container"
const fs = require('fs')
const c = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (Object.keys(c).length !== 0) process.exit(1)
EOF
fi
if [ -f "$STATE_H/calls.jsonl" ]; then
  RUNS_REFUSED=$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").filter(Boolean).map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE_H/calls.jsonl")
  [ "$RUNS_REFUSED" = 0 ] || fail "hardening refusals ran containers: $RUNS_REFUSED"
fi

# Explicit selection preserves builtin ro and mounts only selected candidates.
FAKE_RUNTIME_STATE_DIR="$STATE_H" "$LAUNCHER" "${BASE_H[@]}" \
  --selected "[\"$BUILTIN_RO\"]" --json >"$TMP/h-ok.json" 2>"$TMP/h-ok.err" \
  || { cat "$TMP/h-ok.json" "$TMP/h-ok.err" >&2; fail "hardening valid selected ensure failed"; }
node - "$TMP/h-ok.json" "$STATE_H/containers.json" "$RT_H/opencode/buffers/buf-hard/server.json" \
  "$WORK_H" "$BUILTIN_RO" "$AUTH_H" "$HOME_H" <<'EOF' || fail "hardening selected mount/privacy check failed"
const fs = require('fs')
const [ jf, cf, mf, work, ro, auth, home ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const c = cs[j.container]
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
const assert = (cond, msg) => { if (!cond) fail(msg) }
assert(c && c.status === 'running', 'container running')
assert(j.mounts.length === 1 && j.mounts[0].path === ro && j.mounts[0].ro === 1, 'selected ro mount meta: ' + JSON.stringify(j.mounts))
assert(meta.mounts.length === 1 && meta.mounts[0].path === ro && meta.mounts[0].ro === 1, 'meta mounts ro')
assert(c.volumes.includes(ro + ':' + ro + ':ro'), 'ro volume missing: ' + c.volumes.join(','))
assert(c.volumes.includes(work + ':' + work), 'work volume missing')
for (const v of c.volumes) {
  const parts = v.split(':')
  assert(parts.length === 2 || (parts.length === 3 && parts[2] === 'ro'), 'ambiguous volume ' + v)
  const src = parts[0]
  assert(src !== '/home/matt' && src.startsWith('/home/matt/') === false, 'arbitrary host mount leaked ' + v)
  assert(src.startsWith(work + '/') === false || src === work, 'unexpected nested work host mount ' + v)
  assert(v.includes(':bad') === false, 'bad mount leaked ' + v)
}
const cfg = JSON.parse(c.env.OPENCODE_CONFIG_CONTENT)
assert(cfg.references['src-opencode'] && cfg.references['src-opencode'].path === ro, 'config ref selected')
assert(JSON.stringify(cfg.references).includes('/home/matt') === false, 'config leaked arbitrary path')
for (const k of Object.keys(cfg.references))
  assert(k === 'workspace' || k === 'worktrees' || k === 'src-opencode', 'unexpected ref ' + k)
assert(JSON.stringify(meta).includes('/home/matt') === false, 'metadata leaked arbitrary path')
const runs = fs.readFileSync(cf.replace('containers.json', 'calls.jsonl'), 'utf8')
  .trim().split('\n').filter(Boolean).map(JSON.parse).filter(x => x.argv[0] === 'run')
assert(runs.length === 1, 'run count')
const joined = runs[0].argv.join('\n')
assert(joined.includes(':bad') === false && joined.includes('\u0000') === false, 'unsafe mount argv')
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_H" "$LAUNCHER" stop --runtime "$RT_H" --buffer-id buf-hard --json \
  >/dev/null || fail "hardening valid selected stop failed"
pass "hardening selected allowlist + colon/control/root/traversal/symlink/overlap refusals + ro preservation"

# Disabled extra candidates (value:0) are never mounted; stale symlink or non-dir
# paths in code.mounts.extra must not block candidates or Code container startup.
FAKE_RUNTIME_STATE_DIR="$STATE_H" "$LAUNCHER" candidates --cwd "$WORK_H" --home "$HOME_H" \
  --extra "[{\"path\":\"$LINK_DIR_H\",\"value\":0},{\"path\":\"$TMP/hard-extra-file\",\"value\":0}]" --json \
  >"$TMP/h-disabled-extra.json" 2>"$TMP/h-disabled-extra.err" \
  || { cat "$TMP/h-disabled-extra.json" "$TMP/h-disabled-extra.err" >&2; fail "disabled symlink extra candidates failed"; }
node - "$TMP/h-disabled-extra.json" "$LINK_DIR_H" "$TMP/hard-extra-file" <<'EOF' || fail "disabled symlink/non-dir candidate listed"
const fs = require('fs')
const [ f, link, file ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(f, 'utf8'))
const paths = (j.candidates || []).map(c => c.path)
if (paths.includes(link) || paths.includes(file)) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_H" "$LAUNCHER" ensure --buffer-id buf-disabled-extra \
  --workspace-id ws-disabled-extra --runtime "$RT_H" --cwd "$WORK_H" \
  --home "$HOME_H" --auth-path "$AUTH_H" \
  --extra "[{\"path\":\"$LINK_DIR_H\",\"value\":0}]" --json \
  >"$TMP/h-disabled-extra-ensure.json" 2>"$TMP/h-disabled-extra-ensure.err" \
  || { cat "$TMP/h-disabled-extra-ensure.json" "$TMP/h-disabled-extra-ensure.err" >&2; fail "disabled symlink extra blocked ensure"; }
node - "$TMP/h-disabled-extra-ensure.json" "$LINK_DIR_H" <<'EOF' || fail "disabled symlink extra leaked into ensure mounts"
const fs = require('fs')
const [ f, link ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(f, 'utf8'))
if (j.mounts.some ? j.mounts.some(m => m.path === link) : (j.mounts || []).includes(link)) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_H" "$LAUNCHER" stop --runtime "$RT_H" --buffer-id buf-disabled-extra --json \
  >/dev/null || fail "disabled symlink extra stop failed"
pass "disabled symlink/non-dir extra candidates ignored; enabled symlink still refused"

# 25. Hardening: worktree root mode parity (Trich 0755/0775 accepted,
#     launcher-created 0700, unsafe modes/symlinks/non-dirs refused).
STATE_W="$TMP/state-wt"
RT_W="$TMP/rt-wt"
HOME_W="$TMP/home-wt"
WORK_W="$HOME_W/work"
AUTH_W="$HOME_W/auth.json"
mkdir -p "$STATE_W" "$HOME_W" "$WORK_W"
printf '{"test":{"type":"api","key":"sk-wt-default"}}\n' >"$AUTH_W"
chmod 700 "$STATE_W" "$HOME_W" "$WORK_W"
chmod 600 "$AUTH_W"
WT_755="$TMP/wt-755"
WT_775="$TMP/wt-775"
WT_700="$TMP/wt-700"
WT_NEW="$TMP/wt-new"
WT_777="$TMP/wt-777"
WT_FILE="$TMP/wt-file"
WT_LINK="$TMP/wt-link"
mkdir -p "$WT_755" "$WT_775" "$WT_700" "$WT_777"
chmod 755 "$WT_755"
chmod 775 "$WT_775"
chmod 700 "$WT_700"
chmod 777 "$WT_777"
printf 'not-a-dir\n' >"$WT_FILE"
chmod 600 "$WT_FILE"
ln -sfn "$WT_755" "$WT_LINK"
for spec in "w755:$WT_755:755" "w775:$WT_775:775" "w700:$WT_700:700"; do
  id=${spec%%:*}
  rest=${spec#*:}
  wt=${rest%%:*}
  mode=${rest##*:}
  FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" ensure --buffer-id "buf-$id" \
    --workspace-id "ws-$id" --runtime "$RT_W" --cwd "$WORK_W" \
    --worktree-dir "$wt" --auth-path "$AUTH_W" --home "$HOME_W" --json \
    >"$TMP/wt-$id.json" 2>"$TMP/wt-$id.err" \
    || { cat "$TMP/wt-$id.err" >&2; fail "worktree mode $mode ensure failed"; }
  [ "$(stat -c %a "$wt")" = "$mode" ] || fail "existing worktree mode $mode changed"
  node - "$TMP/wt-$id.json" "$STATE_W/containers.json" "$wt" <<'EOF' || fail "worktree mode $mode mount check"
const fs = require('fs')
const [ jf, cf, wt ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const c = JSON.parse(fs.readFileSync(cf, 'utf8'))[j.container]
if (!c || !c.volumes.includes(wt + ':' + wt)) process.exit(1)
EOF
done
FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" ensure --buffer-id buf-wnew \
  --workspace-id ws-wnew --runtime "$RT_W" --cwd "$WORK_W" \
  --worktree-dir "$WT_NEW" --auth-path "$AUTH_W" --home "$HOME_W" --json \
  >"$TMP/wt-wnew.json" 2>"$TMP/wt-wnew.err" \
  || { cat "$TMP/wt-wnew.err" >&2; fail "new worktree root ensure failed"; }
[ "$(stat -c %a "$WT_NEW")" = 700 ] || fail "new worktree root must default to 0700"
# Resume a stopped/removed container with an existing 0755 Trich worktree root.
W755_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/wt-w755.json")
node - "$STATE_W/containers.json" "$W755_NAME" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
sleep 0.2
FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" resume --runtime "$RT_W" \
  --buffer-id buf-w755 --json >"$TMP/wt-resume.json" 2>"$TMP/wt-resume.err" \
  || { cat "$TMP/wt-resume.json" "$TMP/wt-resume.err" >&2; fail "resume with 0755 worktree root failed"; }
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));if(j.action!=="started"||j.worktree!==process.argv[2])process.exit(1)' \
  "$TMP/wt-resume.json" "$WT_755" || fail "resume 0755 worktree JSON"
[ "$(stat -c %a "$WT_755")" = 755 ] || fail "resume changed worktree mode"
CONTAINERS_W_BEFORE=$(node -e 'console.log(Object.keys(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"))).length)' "$STATE_W/containers.json")
RUNS_W_BEFORE=$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").filter(Boolean).map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE_W/calls.jsonl")
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" ensure --buffer-id buf-wlink \
  --workspace-id ws-wlink --runtime "$RT_W" --cwd "$WORK_W" \
  --worktree-dir "$WT_LINK" --auth-path "$AUTH_W" --home "$HOME_W" --json \
  >"$TMP/wt-link.out" 2>"$TMP/wt-link.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "symlink worktree root exit $rc != 2"
grep -qi 'symlink' "$TMP/wt-link.err" || fail "symlink worktree root message"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" ensure --buffer-id buf-w777 \
  --workspace-id ws-w777 --runtime "$RT_W" --cwd "$WORK_W" \
  --worktree-dir "$WT_777" --auth-path "$AUTH_W" --home "$HOME_W" --json \
  >"$TMP/wt-777.out" 2>"$TMP/wt-777.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "world-writable worktree root exit $rc != 2"
grep -qi 'permission' "$TMP/wt-777.err" || fail "world-writable worktree root message"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" ensure --buffer-id buf-wfile \
  --workspace-id ws-wfile --runtime "$RT_W" --cwd "$WORK_W" \
  --worktree-dir "$WT_FILE" --auth-path "$AUTH_W" --home "$HOME_W" --json \
  >"$TMP/wt-file.out" 2>"$TMP/wt-file.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "non-directory worktree root exit $rc != 2"
grep -qi 'not a directory' "$TMP/wt-file.err" || fail "non-directory worktree root message"
[ "$(node -e 'console.log(Object.keys(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"))).length)' "$STATE_W/containers.json")" = "$CONTAINERS_W_BEFORE" ] \
  || fail "refused worktree roots created containers"
[ "$(node -e 'const fs=require("fs");const l=fs.readFileSync(process.argv[1],"utf8").trim().split("\n").filter(Boolean).map(JSON.parse);console.log(l.filter(c=>c.argv[0]==="run").length)' "$STATE_W/calls.jsonl")" = "$RUNS_W_BEFORE" ] \
  || fail "refused worktree roots ran containers"
FAKE_RUNTIME_STATE_DIR="$STATE_W" "$LAUNCHER" stop-all --runtime "$RT_W" --json >/dev/null \
  || fail "worktree mode stop-all failed"
pass "hardening worktree root modes: 0755/0775/0700 accepted, new 0700, symlink/world-writable/file refused"

# 26. Hardening: stop/status mixed --all/id refusal, corrupt/orphan metadata
#     owned-label scans (never foreign), and custom auth redaction in
#     stop/stop-all/status/logs.
STATE_X="$TMP/state-meta"
RT_X="$TMP/rt-meta"
HOME_X="$TMP/home-meta"
WORK_X="$HOME_X/work"
AUTH_X="$HOME_X/auth.json"
CUSTOM_AUTH_X="$TMP/custom-auth-hard.json"
mkdir -p "$STATE_X" "$HOME_X" "$WORK_X"
printf '{"test":{"type":"api","key":"sk-meta-default"}}\n' >"$AUTH_X"
printf '{"custom":{"type":"api","key":"sk-custom-sentinel-9c1d"}}\n' >"$CUSTOM_AUTH_X"
chmod 700 "$STATE_X" "$HOME_X" "$WORK_X"
chmod 600 "$AUTH_X" "$CUSTOM_AUTH_X"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" ensure --buffer-id buf-mix \
  --workspace-id ws-mix --runtime "$RT_X" --cwd "$WORK_X" \
  --auth-path "$AUTH_X" --home "$HOME_X" --json \
  >"$TMP/mix-ensure.json" 2>"$TMP/mix-ensure.err" \
  || { cat "$TMP/mix-ensure.err" >&2; fail "mixed flag setup ensure failed"; }
MIX_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/mix-ensure.json")
MIX_META="$RT_X/opencode/buffers/buf-mix/server.json"
MIX_PW="$RT_X/opencode/buffers/buf-mix/password"
MIX_META_BEFORE=$(sha256sum "$MIX_META" | awk '{print $1}')
MIX_PW_BEFORE=$(sha256sum "$MIX_PW" | awk '{print $1}')
MIX_CALLS_BEFORE=$(wc -l <"$STATE_X/calls.jsonl")
refuse_x() {
  label=$1
  shift
  set +e
  FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" "$@" \
    >"$TMP/x-$label.out" 2>"$TMP/x-$label.err"
  rc=$?
  set -e
  [ "$rc" -eq 2 ] || {
    cat "$TMP/x-$label.out" "$TMP/x-$label.err" >&2
    fail "hardening meta $label exit $rc != 2"
  }
}
refuse_x stop-all-buf stop --runtime "$RT_X" --all --buffer-id buf-mix --json
grep -qi 'cannot be combined\|not valid' "$TMP/x-stop-all-buf.err" || fail "stop --all/--buffer-id message"
refuse_x stop-all-ws stop --runtime "$RT_X" --all --workspace-id ws-mix --json
grep -qi 'cannot be combined\|not valid' "$TMP/x-stop-all-ws.err" || fail "stop --all/--workspace-id message"
refuse_x status-all-buf status --runtime "$RT_X" --all --buffer-id buf-mix --json
grep -qi 'cannot be combined\|not valid' "$TMP/x-status-all-buf.err" || fail "status --all/--buffer-id message"
refuse_x status-all-ws status --runtime "$RT_X" --all --workspace-id ws-mix --json
grep -qi 'cannot be combined\|not valid' "$TMP/x-status-all-ws.err" || fail "status --all/--workspace-id message"
[ "$(wc -l <"$STATE_X/calls.jsonl")" = "$MIX_CALLS_BEFORE" ] || fail "mixed flags touched runtime"
[ "$(sha256sum "$MIX_META" | awk '{print $1}')" = "$MIX_META_BEFORE" ] || fail "mixed flags changed metadata"
[ "$(sha256sum "$MIX_PW" | awk '{print $1}')" = "$MIX_PW_BEFORE" ] || fail "mixed flags changed password"
node - "$STATE_X/containers.json" "$MIX_NAME" <<'EOF' || fail "mixed flags disturbed container"
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(f, 'utf8'))[name]
if (!c || c.status !== 'running') process.exit(1)
EOF
# Corrupt metadata: single stop reports structured refusal (no loop), stop-all cleans owned.
printf '{corrupt-json\n' >"$MIX_META"
chmod 600 "$MIX_META"
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" stop --runtime "$RT_X" --buffer-id buf-mix --json \
  >"$TMP/x-corrupt-single.out" 2>"$TMP/x-corrupt-single.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "corrupt metadata single stop exit $rc != 2"
grep -q 'stop-all' "$TMP/x-corrupt-single.err" || fail "corrupt metadata hint missing stop-all"
if grep -q 'run: trich-opencode stop --runtime' "$TMP/x-corrupt-single.err"; then
  fail "corrupt metadata single stop still gives stop loop hint"
fi
node - "$STATE_X/containers.json" "$MIX_NAME" "$MIX_META" <<'EOF' || fail "corrupt meta single stop touched state"
const fs = require('fs')
const [ cf, name, meta ] = process.argv.slice(2)
const c = JSON.parse(fs.readFileSync(cf, 'utf8'))[name]
if (!c || c.status !== 'running' || !fs.existsSync(meta)) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" stop-all --runtime "$RT_X" --json \
  >"$TMP/x-corrupt-all.json" 2>"$TMP/x-corrupt-all.err" \
  || { cat "$TMP/x-corrupt-all.json" "$TMP/x-corrupt-all.err" >&2; fail "stop-all corrupt metadata failed"; }
node - "$TMP/x-corrupt-all.json" "$STATE_X/containers.json" "$RT_X" "$MIX_NAME" <<'EOF' || fail "stop-all corrupt metadata cleanup invalid"
const fs = require('fs')
const [ jf, cf, rt, name ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const c = JSON.parse(fs.readFileSync(cf, 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
if (j.errors.length !== 0) fail('errors ' + JSON.stringify(j.errors))
if (!j.stopped.includes(name)) fail('not stopped ' + JSON.stringify(j.stopped))
if (c[name] !== undefined) fail('container left')
if (fs.existsSync(rt + '/opencode/buffers/buf-mix/server.json')) fail('server.json left')
if (fs.existsSync(rt + '/opencode/buffers/buf-mix/password')) fail('password left')
if (!fs.existsSync(rt + '/opencode/buffers/buf-mix/opencode.log')) fail('log removed')
EOF

# Missing metadata but owned labels: single stop scans and removes owned container.
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" ensure --buffer-id buf-orph \
  --workspace-id ws-orph --runtime "$RT_X" --cwd "$WORK_X" \
  --auth-path "$AUTH_X" --home "$HOME_X" --json \
  >"$TMP/orph-ensure.json" 2>"$TMP/orph-ensure.err" \
  || { cat "$TMP/orph-ensure.err" >&2; fail "orphan setup ensure failed"; }
ORPH_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/orph-ensure.json")
rm -f "$RT_X/opencode/buffers/buf-orph/server.json" "$RT_X/opencode/buffers/buf-orph/password"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" stop --runtime "$RT_X" \
  --buffer-id buf-orph --json >"$TMP/orph-stop.json" 2>"$TMP/orph-stop.err" \
  || { cat "$TMP/orph-stop.json" "$TMP/orph-stop.err" >&2; fail "missing metadata owned stop failed"; }
node - "$TMP/orph-stop.json" "$STATE_X/containers.json" "$ORPH_NAME" <<'EOF' || fail "missing metadata stop invalid"
const fs = require('fs')
const [ jf, cf, name ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const c = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (j.stopped !== true || j.container !== name) process.exit(1)
if (c[name] !== undefined) process.exit(1)
EOF

# Runtime-wide orphan container with metadata dir removed: stop-all scans owned labels.
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" ensure --buffer-id buf-od \
  --workspace-id ws-od --runtime "$RT_X" --cwd "$WORK_X" \
  --auth-path "$AUTH_X" --home "$HOME_X" --json \
  >"$TMP/od-ensure.json" 2>"$TMP/od-ensure.err" \
  || fail "orphan-dir setup ensure failed"
OD_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/od-ensure.json")
rm -rf "$RT_X/opencode/buffers/buf-od"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" stop-all --runtime "$RT_X" --json \
  >"$TMP/od-stopall.json" 2>"$TMP/od-stopall.err" \
  || { cat "$TMP/od-stopall.json" "$TMP/od-stopall.err" >&2; fail "orphan-dir stop-all failed"; }
node - "$TMP/od-stopall.json" "$STATE_X/containers.json" "$OD_NAME" <<'EOF' || fail "orphan-dir stop-all invalid"
const fs = require('fs')
const [ jf, cf, name ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const c = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!j.stopped.includes(name) || c[name] !== undefined) process.exit(1)
EOF

# Foreign/mismatched labels with missing metadata are refused and never stopped.
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" ensure --buffer-id buf-for \
  --workspace-id ws-for --runtime "$RT_X" --cwd "$WORK_X" \
  --auth-path "$AUTH_X" --home "$HOME_X" --json \
  >"$TMP/for-ensure.json" 2>"$TMP/for-ensure.err" \
  || fail "foreign-orphan setup ensure failed"
FOR_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/for-ensure.json")
rm -f "$RT_X/opencode/buffers/buf-for/server.json" "$RT_X/opencode/buffers/buf-for/password"
node - "$STATE_X/containers.json" "$FOR_NAME" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
cs[name].labels['trich.component'] = 'other-component'
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
refuse_x foreign-orphan-stop stop --runtime "$RT_X" --buffer-id buf-for --json
grep -qi 'foreign\|refus' "$TMP/x-foreign-orphan-stop.err" || fail "foreign orphan stop refusal message"
refuse_x foreign-orphan-stopall stop-all --runtime "$RT_X" --json
node - "$STATE_X/containers.json" "$FOR_NAME" <<'EOF' || fail "foreign orphan container touched"
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
if (!cs[name] || cs[name].status !== 'running') process.exit(1)
EOF
node - "$STATE_X/containers.json" "$FOR_NAME" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
rm -rf "$RT_X/opencode/buffers/buf-for"

# Legacy corrupt metadata: single stop refuses without loop; stop-all cleans owned legacy.
STATE_XL="$TMP/state-meta-legacy"
RT_XL="$TMP/rt-meta-legacy"
HOME_XL="$TMP/home-meta-legacy"
WORK_XL="$HOME_XL/work"
mkdir -p "$STATE_XL" "$HOME_XL/.local/share/opencode" "$WORK_XL"
printf '{"test":{"type":"api","key":"sk-legacy-meta"}}\n' >"$HOME_XL/.local/share/opencode/auth.json"
chmod 700 "$STATE_XL" "$HOME_XL" "$HOME_XL/.local/share/opencode" "$WORK_XL"
chmod 600 "$HOME_XL/.local/share/opencode/auth.json"
HOME="$HOME_XL" FAKE_RUNTIME_STATE_DIR="$STATE_XL" FAKE_NATIVE_OUT="$TMP/xl-native" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT_XL" \
  --cwd "$WORK_XL" -- --exit-after-ready >"$TMP/xl-run.out" 2>"$TMP/xl-run.err" \
  || { cat "$TMP/xl-run.err" >&2; fail "legacy corrupt metadata setup failed"; }
XL_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$RT_XL/opencode/server.json")
printf '{corrupt-legacy\n' >"$RT_XL/opencode/server.json"
chmod 600 "$RT_XL/opencode/server.json"
set +e
HOME="$HOME_XL" FAKE_RUNTIME_STATE_DIR="$STATE_XL" \
  "$LAUNCHER" stop --runtime "$RT_XL" --json >"$TMP/xl-stop.out" 2>"$TMP/xl-stop.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "legacy corrupt single stop exit $rc != 2"
grep -q 'stop-all' "$TMP/xl-stop.err" || fail "legacy corrupt hint missing stop-all"
HOME="$HOME_XL" FAKE_RUNTIME_STATE_DIR="$STATE_XL" \
  "$LAUNCHER" stop-all --runtime "$RT_XL" --json >"$TMP/xl-stopall.json" 2>"$TMP/xl-stopall.err" \
  || { cat "$TMP/xl-stopall.json" "$TMP/xl-stopall.err" >&2; fail "legacy corrupt stop-all failed"; }
node - "$TMP/xl-stopall.json" "$STATE_XL/containers.json" "$RT_XL" "$XL_NAME" <<'EOF' || fail "legacy corrupt stop-all cleanup invalid"
const fs = require('fs')
const [ jf, cf, rt, name ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const c = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (j.errors.length !== 0 || !j.stopped.includes(name)) process.exit(1)
if (c[name] !== undefined) process.exit(1)
if (fs.existsSync(rt + '/opencode/server.json')) process.exit(1)
if (fs.existsSync(rt + '/opencode/password')) process.exit(1)
if (!fs.existsSync(rt + '/opencode/opencode.log')) process.exit(1)
EOF

# Custom auth key redaction on ensure/logs/status/stop/stop-all.
CUSTOM_SENTINEL='sk-custom-sentinel-9c1d'
for id in c1 c2; do
  FAKE_RUNTIME_STATE_DIR="$STATE_X" FAKE_LOG_SECRET="$CUSTOM_SENTINEL" \
    "$LAUNCHER" ensure --buffer-id "buf-$id" --workspace-id "ws-$id" \
    --runtime "$RT_X" --cwd "$WORK_X" --auth-path "$CUSTOM_AUTH_X" --home "$HOME_X" --json \
    >"$TMP/custom-$id.json" 2>"$TMP/custom-$id.err" \
    || { cat "$TMP/custom-$id.json" "$TMP/custom-$id.err" >&2; fail "custom auth ensure $id failed"; }
done
grep -Fq -- "$CUSTOM_SENTINEL" "$TMP/custom-c1.json" "$TMP/custom-c1.err" "$TMP/custom-c2.json" "$TMP/custom-c2.err" \
  && fail "custom auth leaked in ensure output"
grep -Fq -- "$CUSTOM_SENTINEL" "$RT_X/opencode/buffers/buf-c1/server.json" "$RT_X/opencode/buffers/buf-c1/opencode.log" \
  && fail "custom auth leaked in ensure metadata/log"
grep -q 'custom-secret-check:\[redacted\]' "$RT_X/opencode/buffers/buf-c1/opencode.log" \
  || fail "custom auth container log not redacted at ensure"
# Inject a raw sentinel line in the log; logs/status must redact before printing.
printf 'raw-custom-secret:%s\n' "$CUSTOM_SENTINEL" >>"$RT_X/opencode/buffers/buf-c1/opencode.log"
chmod 600 "$RT_X/opencode/buffers/buf-c1/opencode.log"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" logs --runtime "$RT_X" --buffer-id buf-c1 -n 50 \
  >"$TMP/custom-logs.out" 2>"$TMP/custom-logs.err" || fail "custom auth logs failed"
grep -Fq -- "$CUSTOM_SENTINEL" "$TMP/custom-logs.out" "$TMP/custom-logs.err" \
  && fail "custom auth key leaked in logs output"
grep -q 'raw-custom-secret:\[redacted\]' "$TMP/custom-logs.out" || fail "custom auth logs not redacted"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" status --runtime "$RT_X" --buffer-id buf-c1 --json \
  >"$TMP/custom-status.json" 2>"$TMP/custom-status.err" || fail "custom auth status failed"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" status --runtime "$RT_X" --all --json \
  >"$TMP/custom-status-all.json" 2>"$TMP/custom-status-all.err" || fail "custom auth status --all failed"
grep -Fq -- "$CUSTOM_SENTINEL" "$TMP/custom-status.json" "$TMP/custom-status.err" \
  "$TMP/custom-status-all.json" "$TMP/custom-status-all.err" \
  && fail "custom auth key leaked in status output"
# Strip the injected raw line, then put the sentinel in the container logs for stop.
node - "$RT_X/opencode/buffers/buf-c1/opencode.log" "$CUSTOM_SENTINEL" <<'EOF'
const fs = require('fs')
const [ f, sentinel ] = process.argv.slice(2)
const lines = fs.readFileSync(f, 'utf8').split('\n').filter(l => l.includes(sentinel) === false)
fs.writeFileSync(f, lines.join('\n'), { mode: 0o600 })
EOF
chmod 600 "$RT_X/opencode/buffers/buf-c1/opencode.log"
C1_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/custom-c1.json")
C2_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/custom-c2.json")
node - "$STATE_X/containers.json" "$C1_NAME" "$C2_NAME" "$CUSTOM_SENTINEL" <<'EOF'
const fs = require('fs')
const [ f, c1, c2, sentinel ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
cs[c1].logs += 'stop-sentinel:' + sentinel + '\n'
cs[c2].logs += 'all-sentinel:' + sentinel + '\n'
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" stop --runtime "$RT_X" --buffer-id buf-c1 --json \
  >"$TMP/custom-stop.json" 2>"$TMP/custom-stop.err" || fail "custom auth stop failed"
grep -Fq -- "$CUSTOM_SENTINEL" "$TMP/custom-stop.json" "$TMP/custom-stop.err" \
  "$RT_X/opencode/buffers/buf-c1/opencode.log" \
  && fail "custom auth key leaked in stop output/log"
grep -q 'stop-sentinel:\[redacted\]' "$RT_X/opencode/buffers/buf-c1/opencode.log" \
  || fail "custom auth stop container log not redacted"
FAKE_RUNTIME_STATE_DIR="$STATE_X" "$LAUNCHER" stop --runtime "$RT_X" --all --json \
  >"$TMP/custom-stopall.json" 2>"$TMP/custom-stopall.err" || fail "custom auth stop-all failed"
grep -Fq -- "$CUSTOM_SENTINEL" "$TMP/custom-stopall.json" "$TMP/custom-stopall.err" \
  "$RT_X/opencode/buffers/buf-c1/opencode.log" "$RT_X/opencode/buffers/buf-c2/opencode.log" \
  && fail "custom auth key leaked in stop-all output/log"
grep -q 'all-sentinel:\[redacted\]' "$RT_X/opencode/buffers/buf-c2/opencode.log" \
  || fail "custom auth stop-all container log not redacted"
pass "hardening stop/status mixed flags + corrupt/orphan metadata owned-label cleanup + custom auth redaction"

# 27. Hardening: concurrent ensure serialization/lock, failure cleanup only
#     own container, absent/stopped stale mismatch starts, live mismatch refuses.
STATE_C="$TMP/state-conc"
RT_C="$TMP/rt-conc"
HOME_C="$TMP/home-conc"
WORK_CA="$HOME_C/work-a"
WORK_CB="$HOME_C/work-b"
AUTH_C="$HOME_C/auth.json"
mkdir -p "$STATE_C" "$HOME_C" "$WORK_CA" "$WORK_CB"
printf '{"test":{"type":"api","key":"sk-conc-default"}}\n' >"$AUTH_C"
chmod 700 "$STATE_C" "$HOME_C" "$WORK_CA" "$WORK_CB"
chmod 600 "$AUTH_C"
CONC_ARGS=(ensure --buffer-id buf-con --workspace-id ws-con --runtime "$RT_C" \
           --cwd "$WORK_CA" --auth-path "$AUTH_C" --home "$HOME_C" --json)
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_C" FAKE_INFO_FAILS=2 \
  "$LAUNCHER" "${CONC_ARGS[@]}" >"$TMP/conc-1.json" 2>"$TMP/conc-1.err" &
CONC_P1=$!
FAKE_RUNTIME_STATE_DIR="$STATE_C" FAKE_INFO_FAILS=2 \
  "$LAUNCHER" "${CONC_ARGS[@]}" >"$TMP/conc-2.json" 2>"$TMP/conc-2.err" &
CONC_P2=$!
wait "$CONC_P1"
CONC_RC1=$?
wait "$CONC_P2"
CONC_RC2=$?
set -e
[ "$CONC_RC1" -eq 0 ] && [ "$CONC_RC2" -eq 0 ] || {
  cat "$TMP/conc-1.json" "$TMP/conc-1.err" "$TMP/conc-2.json" "$TMP/conc-2.err" >&2
  fail "concurrent ensure exit $CONC_RC1/$CONC_RC2"
}
node - "$TMP/conc-1.json" "$TMP/conc-2.json" "$STATE_C/containers.json" \
  "$STATE_C/calls.jsonl" "$RT_C" <<'EOF' || fail "concurrent ensure invariant failed"
const fs = require('fs')
const [ f1, f2, cf, callsF, rt ] = process.argv.slice(2)
const j1 = JSON.parse(fs.readFileSync(f1, 'utf8'))
const j2 = JSON.parse(fs.readFileSync(f2, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
const actions = [ j1.action, j2.action ].sort().join(',')
assert(actions === 'reused,started', 'actions ' + actions)
assert(j1.container === j2.container && j1.url === j2.url && j1.port === j2.port, 'same container/url')
assert(j1.running && j1.healthy && j2.running && j2.healthy, 'both healthy')
assert(Object.keys(cs).length === 1, 'container count ' + Object.keys(cs).length)
assert(cs[j1.container] && cs[j1.container].status === 'running', 'container running')
const metaPath = rt + '/opencode/buffers/buf-con/server.json'
assert(fs.existsSync(metaPath), 'metadata missing')
const meta = JSON.parse(fs.readFileSync(metaPath, 'utf8'))
assert(meta.container === j1.container && meta.work === j1.work, 'metadata identity')
assert(fs.existsSync(rt + '/opencode/buffers/buf-con/password'), 'password missing')
const calls = fs.readFileSync(callsF, 'utf8').trim().split('\n').filter(Boolean).map(JSON.parse)
assert(calls.filter(c => c.argv[0] === 'run').length === 1, 'run count')
assert(fs.existsSync(rt + '/opencode/locks/buf-con.lock') === false, 'lock file left behind')
EOF
[ "$(stat -c %a "$RT_C/opencode/locks")" = 700 ] || fail "buffer lock dir mode not 700"

# Concurrent same-buffer different-work race: one wins, loser refuses mismatch,
# winner container/metadata never removed by the loser.
RACE_ARGS_A=(ensure --buffer-id buf-race --workspace-id ws-race --runtime "$RT_C" \
             --cwd "$WORK_CA" --auth-path "$AUTH_C" --home "$HOME_C" --json)
RACE_ARGS_B=(ensure --buffer-id buf-race --workspace-id ws-race --runtime "$RT_C" \
             --cwd "$WORK_CB" --auth-path "$AUTH_C" --home "$HOME_C" --json)
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_C" FAKE_INFO_FAILS=2 \
  "$LAUNCHER" "${RACE_ARGS_A[@]}" >"$TMP/race-a.json" 2>"$TMP/race-a.err" &
RACE_PA=$!
FAKE_RUNTIME_STATE_DIR="$STATE_C" FAKE_INFO_FAILS=2 \
  "$LAUNCHER" "${RACE_ARGS_B[@]}" >"$TMP/race-b.json" 2>"$TMP/race-b.err" &
RACE_PB=$!
wait "$RACE_PA"
RACE_RCA=$?
wait "$RACE_PB"
RACE_RCB=$?
set -e
if [ "$RACE_RCA" -eq 0 ] && [ "$RACE_RCB" -eq 2 ]; then
  RACE_WINNER="$TMP/race-a.json"
  RACE_WORK="$WORK_CA"
elif [ "$RACE_RCB" -eq 0 ] && [ "$RACE_RCA" -eq 2 ]; then
  RACE_WINNER="$TMP/race-b.json"
  RACE_WORK="$WORK_CB"
else
  cat "$TMP/race-a.json" "$TMP/race-a.err" "$TMP/race-b.json" "$TMP/race-b.err" >&2
  fail "concurrent mismatch race expected 0/2 got $RACE_RCA/$RACE_RCB"
fi
grep -qi 'different work\|refusing to reuse' "$TMP/race-a.err" "$TMP/race-b.err" || fail "race mismatch message"
node - "$RACE_WINNER" "$STATE_C/containers.json" "$RT_C" "$RACE_WORK" "$STATE_C/calls.jsonl" <<'EOF' || fail "race winner state invalid"
const fs = require('fs')
const [ jf, cf, rt, work, callsF ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const fail = m => { console.error(m); process.exit(1) }
if (j.action !== 'started' || j.work !== work) fail('winner action/work')
if (!cs[j.container] || cs[j.container].status !== 'running') fail('winner container missing')
if (cs[j.container].labels['trich.work'] !== work) fail('winner labels')
const meta = JSON.parse(fs.readFileSync(rt + '/opencode/buffers/buf-race/server.json', 'utf8'))
if (meta.container !== j.container || meta.work !== work) fail('winner metadata')
const calls = fs.readFileSync(callsF, 'utf8').trim().split('\n').filter(Boolean).map(JSON.parse)
const raceRuns = calls.filter(c => c.argv[0] === 'run' && c.argv.includes('trich.buffer=buf-race'))
if (raceRuns.length !== 1) fail('race run count ' + raceRuns.length)
EOF
# Failed health start cleans only its own container; other live containers survive.
FAKE_RUNTIME_STATE_DIR="$STATE_C" TRICH_OPENCODE_HEALTH_TIMEOUT_MS=300 FAKE_INFO_FAILS=9999 \
  "$LAUNCHER" ensure --buffer-id buf-fail --workspace-id ws-fail --runtime "$RT_C" \
  --cwd "$WORK_CA" --auth-path "$AUTH_C" --home "$HOME_C" --json \
  >"$TMP/fail-ensure.json" 2>"$TMP/fail-ensure.err" && fail "health-failing ensure unexpectedly succeeded" || true
node - "$STATE_C/containers.json" "$TMP/conc-1.json" "$RT_C" <<'EOF' || fail "failed ensure cleanup touched wrong state"
const fs = require('fs')
const [ cf, jf, rt ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
if (!cs[j.container] || cs[j.container].status !== 'running') process.exit(1)
if (Object.keys(cs).some(k => k.includes('buf-fail'))) process.exit(1)
if (fs.existsSync(rt + '/opencode/buffers/buf-fail/server.json')) process.exit(1)
if (fs.existsSync(rt + '/opencode/buffers/buf-fail/password')) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_C" "$LAUNCHER" stop --runtime "$RT_C" --all --json >/dev/null \
  || fail "concurrency fixture stop-all failed"

# Mismatch with absent/stopped stale container cleans stale metadata and starts new.
STATE_M="$TMP/state-mismatch"
RT_M="$TMP/rt-mismatch"
HOME_M="$TMP/home-mismatch"
WORK_MA="$HOME_M/work-a"
WORK_MB="$HOME_M/work-b"
AUTH_M="$HOME_M/auth.json"
mkdir -p "$STATE_M" "$HOME_M" "$WORK_MA" "$WORK_MB"
printf '{"test":{"type":"api","key":"sk-mis-default"}}\n' >"$AUTH_M"
chmod 700 "$STATE_M" "$HOME_M" "$WORK_MA" "$WORK_MB"
chmod 600 "$AUTH_M"
FAKE_RUNTIME_STATE_DIR="$STATE_M" "$LAUNCHER" ensure --buffer-id buf-abs \
  --workspace-id ws-abs --runtime "$RT_M" --cwd "$WORK_MA" \
  --auth-path "$AUTH_M" --home "$HOME_M" --json \
  >"$TMP/mis-abs1.json" 2>"$TMP/mis-abs1.err" \
  || { cat "$TMP/mis-abs1.err" >&2; fail "mismatch absent setup failed"; }
ABS_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/mis-abs1.json")
ABS_PW1=$(cat "$RT_M/opencode/buffers/buf-abs/password")
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_M" "$LAUNCHER" ensure --buffer-id buf-abs \
  --workspace-id ws-abs --runtime "$RT_M" --cwd "$WORK_MB" \
  --auth-path "$AUTH_M" --home "$HOME_M" --json \
  >"$TMP/mis-live.json" 2>"$TMP/mis-live.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "live mismatch absent fixture exit $rc != 2"
grep -qi 'different work\|refusing to reuse' "$TMP/mis-live.err" || fail "live mismatch message"
node - "$STATE_M/containers.json" "$ABS_NAME" "$RT_M/opencode/buffers/buf-abs/server.json" <<'EOF' || fail "live mismatch mutated state"
const fs = require('fs')
const [ cf, name, meta ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[name] || cs[name].status !== 'running' || cs[name].labels['trich.work'] === undefined) process.exit(1)
const m = JSON.parse(fs.readFileSync(meta, 'utf8'))
if (m.work === undefined) process.exit(1)
EOF
node - "$STATE_M/containers.json" "$ABS_NAME" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[name]
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
sleep 0.2
FAKE_RUNTIME_STATE_DIR="$STATE_M" "$LAUNCHER" ensure --buffer-id buf-abs \
  --workspace-id ws-abs --runtime "$RT_M" --cwd "$WORK_MB" --image image-b \
  --auth-path "$AUTH_M" --home "$HOME_M" --json \
  >"$TMP/mis-abs2.json" 2>"$TMP/mis-abs2.err" \
  || { cat "$TMP/mis-abs2.json" "$TMP/mis-abs2.err" >&2; fail "absent stale mismatch did not start new"; }
ABS_PW2=$(cat "$RT_M/opencode/buffers/buf-abs/password")
[ "$ABS_PW2" != "$ABS_PW1" ] || fail "absent stale mismatch reused password"
node - "$TMP/mis-abs2.json" "$STATE_M/containers.json" "$RT_M/opencode/buffers/buf-abs/server.json" \
  "$WORK_MB" <<'EOF' || fail "absent stale mismatch spec invalid"
const fs = require('fs')
const [ jf, cf, mf, workB ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
if (j.action !== 'started' || j.work !== workB || j.image !== 'image-b') process.exit(1)
if (meta.work !== workB || meta.image !== 'image-b') process.exit(1)
const c = cs[j.container]
if (!c || c.status !== 'running' || c.labels['trich.work'] !== workB || c.image !== 'image-b') process.exit(1)
EOF
# Stopped stale container with mismatched requested spec: remove stale owned, start new.
FAKE_RUNTIME_STATE_DIR="$STATE_M" "$LAUNCHER" ensure --buffer-id buf-stop \
  --workspace-id ws-stop --runtime "$RT_M" --cwd "$WORK_MA" \
  --auth-path "$AUTH_M" --home "$HOME_M" --json \
  >"$TMP/mis-stop1.json" 2>"$TMP/mis-stop1.err" \
  || fail "stopped mismatch setup failed"
STOP_NAME=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/mis-stop1.json")
STOP_PW1=$(cat "$RT_M/opencode/buffers/buf-stop/password")
node - "$STATE_M/containers.json" "$STOP_NAME" <<'EOF'
const fs = require('fs')
const [ f, name ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(f, 'utf8'))
const rec = cs[name]
if (rec) {
  try { process.kill(rec.pid, 'SIGTERM') } catch {}
  rec.status = 'exited'
}
fs.writeFileSync(f, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
sleep 0.2
FAKE_RUNTIME_STATE_DIR="$STATE_M" "$LAUNCHER" ensure --buffer-id buf-stop \
  --workspace-id ws-stop --runtime "$RT_M" --cwd "$WORK_MB" \
  --auth-path "$AUTH_M" --home "$HOME_M" --json \
  >"$TMP/mis-stop2.json" 2>"$TMP/mis-stop2.err" \
  || { cat "$TMP/mis-stop2.json" "$TMP/mis-stop2.err" >&2; fail "stopped stale mismatch did not start new"; }
STOP_PW2=$(cat "$RT_M/opencode/buffers/buf-stop/password")
[ "$STOP_PW2" != "$STOP_PW1" ] || fail "stopped stale mismatch reused password"
node - "$TMP/mis-stop2.json" "$STATE_M/containers.json" "$RT_M/opencode/buffers/buf-stop/server.json" \
  "$WORK_MB" <<'EOF' || fail "stopped stale mismatch spec invalid"
const fs = require('fs')
const [ jf, cf, mf, workB ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
if (j.action !== 'started' || j.work !== workB) process.exit(1)
if (meta.work !== workB) process.exit(1)
const c = cs[j.container]
if (!c || c.status !== 'running' || c.labels['trich.work'] !== workB) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_M" "$LAUNCHER" stop --runtime "$RT_M" --all --json >/dev/null \
  || fail "mismatch fixture stop-all failed"
pass "hardening concurrent ensure lock + race mismatch + created-only failure cleanup + absent/stopped stale mismatch starts"

# 28. Pre-compact legacy trich-opencode-* metadata names: existing buffer/server
#     containers remain valid for reuse/status/resume/stop/prune with label
#     checks; fresh starts upgrade to compact names; stale legacy containers
#     clean up; tampered/foreign legacy identity stays refused.
STATE_LN="$TMP/state-legacy-name"
RT_LN="$TMP/rt-legacy-name"
HOME_LN="$TMP/home-legacy-name"
WORK_LN="$HOME_LN/work"
AUTH_LN="$HOME_LN/.local/share/opencode/auth.json"
mkdir -p "$STATE_LN" "$HOME_LN/.local/share/opencode" "$WORK_LN"
printf '{"test":{"type":"api","key":"sk-legacy-name-key"}}\n' >"$AUTH_LN"
chmod 700 "$STATE_LN" "$HOME_LN" "$HOME_LN/.local/share" \
  "$HOME_LN/.local/share/opencode" "$WORK_LN"
chmod 600 "$AUTH_LN"
CTX_LN=ctx-legacy
BUF_LN=buf-legacy
WS_LN=ws-legacy
legacy_name() {
  node -e '
const crypto = require("crypto")
const [ mode, rt, ctx, buf ] = process.argv.slice(1)
const sanitize = s => {
  const t = String(s).replace(/[^A-Za-z0-9_.-]/g, "-").replace(/^[^A-Za-z0-9]+/, "").slice(0, 20)
  return t.length > 0 ? t : "ctx"
}
const sha = t => crypto.createHash("sha256").update(t).digest("hex")
if (mode === "server") {
  process.stdout.write("trich-opencode-" + sanitize(ctx) + "-"
    + sha("trich-opencode-name:" + rt + "\0" + ctx).slice(0, 12))
} else {
  process.stdout.write("trich-opencode-" + sanitize(ctx) + "-" + buf + "-"
    + sha("trich-opencode-name:" + rt + "\0" + ctx + "\0buffer\0" + buf).slice(0, 12))
}
' "$1" "$2" "$3" ${4:+"$4"}
}
LEGACY_LN=$(legacy_name buffer "$RT_LN" "$CTX_LN" "$BUF_LN")
LN_ENSURE=(ensure --buffer-id "$BUF_LN" --workspace-id "$WS_LN" --runtime "$RT_LN" \
  --context-id "$CTX_LN" --cwd "$WORK_LN" --auth-path "$AUTH_LN" --home "$HOME_LN" --json)
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-ensure1.json" 2>"$TMP/ln-ensure1.err" \
  || { cat "$TMP/ln-ensure1.json" "$TMP/ln-ensure1.err" >&2; fail "legacy-name setup ensure failed"; }
COMPACT_LN=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$TMP/ln-ensure1.json")
[ "$COMPACT_LN" != "$LEGACY_LN" ] || fail "compact and legacy container names collided"
case "$COMPACT_LN" in trich-code-*) ;; *) fail "compact container name missing prefix: $COMPACT_LN" ;; esac
case "$LEGACY_LN" in trich-opencode-*) ;; *) fail "legacy container name missing prefix: $LEGACY_LN" ;; esac
node - "$STATE_LN/containers.json" "$RT_LN/opencode/buffers/$BUF_LN/server.json" \
  "$COMPACT_LN" "$LEGACY_LN" <<'EOF' || fail "legacy buffer fixture rewrite failed"
const fs = require('fs')
const [ cf, mf, compact, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[compact]) process.exit(1)
cs[legacy] = cs[compact]
cs[legacy].name = legacy
delete cs[compact]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.container = legacy
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
CALLS_LN1=$(wc -l <"$STATE_LN/calls.jsonl")
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-reuse.json" 2>"$TMP/ln-reuse.err" \
  || { cat "$TMP/ln-reuse.json" "$TMP/ln-reuse.err" >&2; fail "legacy buffer ensure reuse failed"; }
node - "$TMP/ln-reuse.json" "$TMP/ln-reuse.err" "$LEGACY_LN" "$COMPACT_LN" \
  "$RT_LN/opencode/buffers/$BUF_LN/server.json" "$STATE_LN/containers.json" \
  "$STATE_LN/calls.jsonl" "$CALLS_LN1" <<'EOF' || fail "legacy buffer ensure reuse invalid"
const fs = require('fs')
const [ jf, ef, legacy, compact, mf, cf, callsF, before ] = process.argv.slice(2)
const fail = m => { console.error(m); process.exit(1) }
const assert = (c, m) => { if (!c) fail(m) }
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
assert(j.action === 'reused', 'action ' + j.action)
assert(j.container === legacy, 'container ' + j.container)
assert(fs.readFileSync(ef, 'utf8').includes(legacy), 'stderr missing reused legacy name')
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
assert(meta.container === legacy, 'metadata container changed: ' + meta.container)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
assert(cs[legacy] && cs[legacy].status === 'running', 'legacy container not running')
assert(!cs[compact], 'unexpected compact container')
const calls = fs.readFileSync(callsF, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
assert(!calls.slice(Number(before)).some(c => c.argv[0] === 'run'), 'legacy reuse started a container')
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" status --runtime "$RT_LN" \
  --buffer-id "$BUF_LN" --json >"$TMP/ln-status.json" 2>"$TMP/ln-status.err" \
  || { cat "$TMP/ln-status.json" "$TMP/ln-status.err" >&2; fail "legacy buffer status failed"; }
node - "$TMP/ln-status.json" "$LEGACY_LN" "$BUF_LN" "$WS_LN" <<'EOF' || fail "legacy buffer status invalid"
const fs = require('fs')
const [ jf, legacy, buf, ws ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
if (j.state !== 'running' || j.running !== true || j.healthy !== true) process.exit(1)
if (j.buffer_id !== buf || j.workspace_id !== ws || j.container !== legacy) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" resume --runtime "$RT_LN" \
  --buffer-id "$BUF_LN" --json >"$TMP/ln-resume.json" 2>"$TMP/ln-resume.err" \
  || { cat "$TMP/ln-resume.json" "$TMP/ln-resume.err" >&2; fail "legacy buffer resume reuse failed"; }
node - "$TMP/ln-resume.json" "$LEGACY_LN" <<'EOF' || fail "legacy buffer resume reuse invalid"
const fs = require('fs')
const [ jf, legacy ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
if (j.schema !== 'trich-opencode-ensure/v1' || j.action !== 'reused' || j.container !== legacy) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" prune --runtime "$RT_LN" \
  --context-id "$CTX_LN" --json >"$TMP/ln-prune.json" 2>"$TMP/ln-prune.err" \
  || { cat "$TMP/ln-prune.json" "$TMP/ln-prune.err" >&2; fail "legacy buffer live prune failed"; }
node - "$TMP/ln-prune.json" "$LEGACY_LN" "$BUF_LN" <<'EOF' || fail "legacy buffer live prune invalid"
const fs = require('fs')
const [ jf, legacy, buf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
if (j.schema !== 'trich-opencode-prune/v1' || j.errors.length !== 0) process.exit(1)
if (!j.skipped.some(x => x.buffer_id === buf && x.container === legacy && x.reason === 'live')) process.exit(1)
if (j.removed.some(x => x.container === legacy)) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" stop --runtime "$RT_LN" \
  --buffer-id "$BUF_LN" --json >"$TMP/ln-stop.json" 2>"$TMP/ln-stop.err" \
  || { cat "$TMP/ln-stop.json" "$TMP/ln-stop.err" >&2; fail "legacy buffer stop failed"; }
node - "$TMP/ln-stop.json" "$STATE_LN/containers.json" "$RT_LN" "$LEGACY_LN" \
  "$BUF_LN" <<'EOF' || fail "legacy buffer stop invalid"
const fs = require('fs')
const [ jf, cf, rt, legacy, buf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
if (j.stopped !== true || j.container !== legacy || j.buffer_id !== buf) process.exit(1)
if (j.runtime_dir !== rt) process.exit(1)
if (!j.cleaned.includes('server.json') || !j.cleaned.includes('password')) process.exit(1)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (cs[legacy]) process.exit(1)
if (fs.existsSync(rt + '/opencode/buffers/' + buf + '/server.json')) process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-fresh.json" 2>"$TMP/ln-fresh.err" \
  || { cat "$TMP/ln-fresh.json" "$TMP/ln-fresh.err" >&2; fail "legacy buffer fresh start failed"; }
node - "$TMP/ln-fresh.json" "$COMPACT_LN" "$LEGACY_LN" \
  "$RT_LN/opencode/buffers/$BUF_LN/server.json" "$STATE_LN/containers.json" <<'EOF' || fail "legacy buffer fresh start did not upgrade name"
const fs = require('fs')
const [ jf, compact, legacy, mf, cf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (j.action !== 'started' || j.container !== compact) process.exit(1)
if (meta.container !== compact || !cs[compact] || cs[legacy]) process.exit(1)
EOF
# Stale legacy metadata/container is cleaned and replaced with compact name.
node - "$STATE_LN/containers.json" "$RT_LN/opencode/buffers/$BUF_LN/server.json" \
  "$COMPACT_LN" "$LEGACY_LN" <<'EOF' || fail "legacy stale fixture rewrite failed"
const fs = require('fs')
const [ cf, mf, compact, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const rec = cs[compact]
if (!rec) process.exit(1)
try { process.kill(rec.pid, 'SIGTERM') } catch {}
cs[legacy] = rec
cs[legacy].name = legacy
cs[legacy].status = 'exited'
delete cs[compact]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.container = legacy
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-stale.json" 2>"$TMP/ln-stale.err" \
  || { cat "$TMP/ln-stale.json" "$TMP/ln-stale.err" >&2; fail "stale legacy metadata replace failed"; }
node - "$TMP/ln-stale.json" "$COMPACT_LN" "$LEGACY_LN" "$STATE_LN/containers.json" \
  "$RT_LN/opencode/buffers/$BUF_LN/server.json" <<'EOF' || fail "stale legacy metadata replace invalid"
const fs = require('fs')
const [ jf, compact, legacy, cf, mf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
if (j.action !== 'started' || j.container !== compact) process.exit(1)
if (!cs[compact] || cs[legacy] || meta.container !== compact) process.exit(1)
EOF
# Missing metadata with an owned stale legacy-name container: candidate cleanup
# removes the legacy container and starts compact.
node - "$STATE_LN/containers.json" "$COMPACT_LN" "$LEGACY_LN" <<'EOF' || fail "legacy orphan fixture rewrite failed"
const fs = require('fs')
const [ cf, compact, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const rec = cs[compact]
if (!rec) process.exit(1)
try { process.kill(rec.pid, 'SIGTERM') } catch {}
cs[legacy] = rec
cs[legacy].name = legacy
cs[legacy].status = 'exited'
delete cs[compact]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
rm -f "$RT_LN/opencode/buffers/$BUF_LN/server.json" "$RT_LN/opencode/buffers/$BUF_LN/password"
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-orphan.json" 2>"$TMP/ln-orphan.err" \
  || { cat "$TMP/ln-orphan.json" "$TMP/ln-orphan.err" >&2; fail "legacy orphan metadata missing replace failed"; }
node - "$TMP/ln-orphan.json" "$COMPACT_LN" "$LEGACY_LN" "$STATE_LN/containers.json" <<'EOF' || fail "legacy orphan metadata missing replace invalid"
const fs = require('fs')
const [ jf, compact, legacy, cf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (j.action !== 'started' || j.container !== compact) process.exit(1)
if (!cs[compact] || cs[legacy]) process.exit(1)
EOF
# Tampered legacy metadata name still refuses without runtime mutation.
LEGACY_BAD=$(legacy_name buffer "$RT_LN" "$CTX_LN" "buf-other")
META_LN="$RT_LN/opencode/buffers/$BUF_LN/server.json"
node - "$META_LN" "$LEGACY_BAD" <<'EOF'
const fs = require('fs')
const [ mf, bad ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.container = bad
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
META_LN_BAD_HASH=$(sha256sum "$META_LN" | awk '{print $1}')
CALLS_LN_BAD=$(wc -l <"$STATE_LN/calls.jsonl")
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-bad.out" 2>"$TMP/ln-bad.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "tampered legacy metadata exit $rc != 2"
grep -q 'does not match runtime/context/buffer container' "$TMP/ln-bad.err" \
  || fail "tampered legacy metadata refusal message"
grep -q 'refusing to reuse or stop' "$TMP/ln-bad.err" \
  || fail "tampered legacy metadata refusal hint"
[ "$(sha256sum "$META_LN" | awk '{print $1}')" = "$META_LN_BAD_HASH" ] \
  || fail "tampered legacy metadata changed"
[ "$(wc -l <"$STATE_LN/calls.jsonl")" = "$CALLS_LN_BAD" ] \
  || fail "tampered legacy metadata touched runtime"
# Restore valid compact metadata, then verify foreign labels on a valid legacy
# name are refused and never stopped.
node - "$META_LN" "$COMPACT_LN" <<'EOF'
const fs = require('fs')
const [ mf, compact ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.container = compact
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
node - "$STATE_LN/containers.json" "$META_LN" "$COMPACT_LN" "$LEGACY_LN" <<'EOF' || fail "foreign legacy fixture rewrite failed"
const fs = require('fs')
const [ cf, mf, compact, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[compact]) process.exit(1)
cs[legacy] = cs[compact]
cs[legacy].name = legacy
cs[legacy].labels['trich.runtime'] = 'foreign-runtime-hash'
delete cs[compact]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.container = legacy
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
set +e
FAKE_RUNTIME_STATE_DIR="$STATE_LN" "$LAUNCHER" "${LN_ENSURE[@]}" \
  >"$TMP/ln-foreign.out" 2>"$TMP/ln-foreign.err"
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "foreign legacy container exit $rc != 2"
grep -qi 'foreign\|not owned' "$TMP/ln-foreign.err" \
  || fail "foreign legacy container refusal message"
node - "$STATE_LN/containers.json" "$LEGACY_LN" <<'EOF' || fail "foreign legacy container touched"
const fs = require('fs')
const [ cf, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[legacy] || cs[legacy].status !== 'running') process.exit(1)
EOF
# Cleanup the deliberately foreign legacy fixture (test cleanup only).
node - "$STATE_LN/containers.json" "$LEGACY_LN" <<'EOF'
const fs = require('fs')
const [ cf, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
const rec = cs[legacy]
if (rec) try { process.kill(rec.pid, 'SIGTERM') } catch {}
delete cs[legacy]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
EOF
# Legacy runtime (non-buffer) server metadata reuse/status/stop.
STATE_LS="$TMP/state-legacy-server"
RT_LS="$TMP/rt-legacy-server"
mkdir -p "$STATE_LS"
chmod 700 "$STATE_LS"
LEGACY_LS=$(legacy_name server "$RT_LS" "$CTX_LN")
HOME="$HOME_LN" FAKE_RUNTIME_STATE_DIR="$STATE_LS" FAKE_NATIVE_OUT="$TMP/ls-native1" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT_LS" \
  --cwd "$WORK_LN" --context-id "$CTX_LN" -- --exit-after-ready \
  >"$TMP/ls-run1.out" 2>"$TMP/ls-run1.err" \
  || { cat "$TMP/ls-run1.out" "$TMP/ls-run1.err" >&2; fail "legacy server setup run failed"; }
COMPACT_LS=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$RT_LS/opencode/server.json")
node - "$STATE_LS/containers.json" "$RT_LS/opencode/server.json" "$COMPACT_LS" "$LEGACY_LS" <<'EOF' || fail "legacy server fixture rewrite failed"
const fs = require('fs')
const [ cf, mf, compact, legacy ] = process.argv.slice(2)
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (!cs[compact]) process.exit(1)
cs[legacy] = cs[compact]
cs[legacy].name = legacy
delete cs[compact]
fs.writeFileSync(cf, JSON.stringify(cs, null, 2) + '\n', { mode: 0o600 })
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.container = legacy
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
CALLS_LS=$(wc -l <"$STATE_LS/calls.jsonl")
HOME="$HOME_LN" FAKE_RUNTIME_STATE_DIR="$STATE_LS" FAKE_NATIVE_OUT="$TMP/ls-native2" \
  "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT_LS" \
  --cwd "$WORK_LN" --context-id "$CTX_LN" -- --exit-after-ready \
  >"$TMP/ls-run2.out" 2>"$TMP/ls-run2.err" \
  || { cat "$TMP/ls-run2.out" "$TMP/ls-run2.err" >&2; fail "legacy server reuse failed"; }
node - "$STATE_LS/calls.jsonl" "$CALLS_LS" "$RT_LS/opencode/server.json" \
  "$LEGACY_LS" "$TMP/ls-native2" <<'EOF' || fail "legacy server reuse invalid"
const fs = require('fs')
const [ callsF, before, mf, legacy, nativeOut ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
if (meta.container !== legacy) process.exit(1)
if (!fs.readFileSync(nativeOut, 'utf8').includes('ARG --runtime')) process.exit(1)
const calls = fs.readFileSync(callsF, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
if (calls.slice(Number(before)).some(c => c.argv[0] === 'run')) process.exit(1)
EOF
HOME="$HOME_LN" FAKE_RUNTIME_STATE_DIR="$STATE_LS" "$LAUNCHER" status --runtime "$RT_LS" --json \
  >"$TMP/ls-status.json" 2>"$TMP/ls-status.err" \
  || { cat "$TMP/ls-status.json" "$TMP/ls-status.err" >&2; fail "legacy server status failed"; }
node - "$TMP/ls-status.json" "$LEGACY_LS" <<'EOF' || fail "legacy server status invalid"
const fs = require('fs')
const [ jf, legacy ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
if (j.state !== 'running' || j.container !== legacy) process.exit(1)
EOF
HOME="$HOME_LN" FAKE_RUNTIME_STATE_DIR="$STATE_LS" "$LAUNCHER" stop --runtime "$RT_LS" --json \
  >"$TMP/ls-stop.json" 2>"$TMP/ls-stop.err" \
  || { cat "$TMP/ls-stop.json" "$TMP/ls-stop.err" >&2; fail "legacy server stop failed"; }
node - "$TMP/ls-stop.json" "$STATE_LS/containers.json" "$LEGACY_LS" <<'EOF' || fail "legacy server stop invalid"
const fs = require('fs')
const [ jf, cf, legacy ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (j.stopped !== true || j.container !== legacy || cs[legacy]) process.exit(1)
EOF
# Legacy opencode-bred image metadata remains reusable and migrates to
# trich-code on a fresh start.
STATE_LI="$TMP/state-legacy-image"
RT_LI="$TMP/rt-legacy-image"
BUF_LI=buf-legacy-image
mkdir -p "$STATE_LI"
chmod 700 "$STATE_LI"
LI_ENSURE=(ensure --buffer-id "$BUF_LI" --workspace-id ws-legacy-image \
  --runtime "$RT_LI" --context-id "$CTX_LN" --cwd "$WORK_LN" \
  --auth-path "$AUTH_LN" --home "$HOME_LN" --json)
FAKE_RUNTIME_STATE_DIR="$STATE_LI" "$LAUNCHER" "${LI_ENSURE[@]}" \
  >"$TMP/li-ensure1.json" 2>"$TMP/li-ensure1.err" \
  || { cat "$TMP/li-ensure1.json" "$TMP/li-ensure1.err" >&2; fail "legacy image setup ensure failed"; }
META_LI="$RT_LI/opencode/buffers/$BUF_LI/server.json"
node - "$META_LI" <<'EOF'
const fs = require('fs')
const [ mf ] = process.argv.slice(2)
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
meta.image = 'opencode-bred'
fs.writeFileSync(mf, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 })
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LI" "$LAUNCHER" "${LI_ENSURE[@]}" \
  >"$TMP/li-reuse.json" 2>"$TMP/li-reuse.err" \
  || { cat "$TMP/li-reuse.json" "$TMP/li-reuse.err" >&2; fail "legacy image reuse failed"; }
node - "$TMP/li-reuse.json" "$META_LI" <<'EOF' || fail "legacy image reuse invalid"
const fs = require('fs')
const [ jf, mf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
if (j.action !== 'reused' || j.image !== 'opencode-bred') process.exit(1)
if (meta.image !== 'opencode-bred') process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LI" "$LAUNCHER" stop --runtime "$RT_LI" \
  --buffer-id "$BUF_LI" --json >"$TMP/li-stop.json" 2>"$TMP/li-stop.err" \
  || { cat "$TMP/li-stop.json" "$TMP/li-stop.err" >&2; fail "legacy image stop failed"; }
FAKE_RUNTIME_STATE_DIR="$STATE_LI" "$LAUNCHER" "${LI_ENSURE[@]}" \
  >"$TMP/li-migrate.json" 2>"$TMP/li-migrate.err" \
  || { cat "$TMP/li-migrate.json" "$TMP/li-migrate.err" >&2; fail "legacy image migrate ensure failed"; }
node - "$TMP/li-migrate.json" "$META_LI" "$STATE_LI/containers.json" <<'EOF' || fail "legacy image did not migrate to trich-code"
const fs = require('fs')
const [ jf, mf, cf ] = process.argv.slice(2)
const j = JSON.parse(fs.readFileSync(jf, 'utf8'))
const meta = JSON.parse(fs.readFileSync(mf, 'utf8'))
const cs = JSON.parse(fs.readFileSync(cf, 'utf8'))
if (j.action !== 'started' || j.image !== 'trich-code') process.exit(1)
if (meta.image !== 'trich-code') process.exit(1)
const rec = cs[j.container]
if (!rec || rec.image !== 'trich-code') process.exit(1)
EOF
FAKE_RUNTIME_STATE_DIR="$STATE_LI" "$LAUNCHER" stop --runtime "$RT_LI" \
  --buffer-id "$BUF_LI" --json >/dev/null 2>&1 || fail "legacy image final stop failed"
pass "pre-compact legacy trich-opencode-* metadata reuse/status/resume/prune/stop + upgrade/stale cleanup + foreign/tampered refusal + legacy image alias migration"

# 23. Container memory/swap/PIDs env overrides for regular run and per-buffer
#     ensure: custom memory, swap defaulting to custom memory, explicit swap,
#     custom pids, and empty-value fallback to documented defaults.
run_limit_case() {
  label=$1
  mode=$2
  want_memory=$3
  want_swap=$4
  want_pids=$5
  shift 5
  d="$TMP/limits-$label"
  mkdir -p "$d/state"
  chmod 700 "$d/state"
  rt="$d/rt"
  if [ "$mode" = "run" ]; then
    set +e
    env -u TRICH_CODE_MEMORY -u TRICH_CODE_SWAP -u TRICH_CODE_PIDS \
      "$@" FAKE_RUNTIME_STATE_DIR="$d/state" FAKE_NATIVE_OUT="$d/native" \
      "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$rt" --cwd "$WORK" \
      --context-id "ctx-limits-$label" -- --exit-after-ready \
      >"$d/out" 2>"$d/err"
    rc=$?
    set -e
    [ "$rc" -eq 0 ] || { cat "$d/out" "$d/err" >&2; fail "$label limit run exit $rc"; }
    container=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$rt/opencode/server.json")
  else
    set +e
    env -u TRICH_CODE_MEMORY -u TRICH_CODE_SWAP -u TRICH_CODE_PIDS \
      "$@" FAKE_RUNTIME_STATE_DIR="$d/state" \
      "$LAUNCHER" ensure --buffer-id "buf-limits-$label" --workspace-id "ws-limits-$label" \
      --runtime "$rt" --cwd "$WORK_A" --auth-path "$AUTH_B" --home "$HOME_FAKE" --json \
      >"$d/ensure.json" 2>"$d/err"
    rc=$?
    set -e
    [ "$rc" -eq 0 ] || { cat "$d/ensure.json" "$d/err" >&2; fail "$label limit ensure exit $rc"; }
    container=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1],"utf8")).container)' "$d/ensure.json")
  fi
  node - "$d/state/calls.jsonl" "$container" "$want_memory" "$want_swap" "$want_pids" "$label" <<'EOF' || fail "container limit assertion failed"
const fs = require('fs')
const [ callsFile, container, wantMemory, wantSwap, wantPids, label ] = process.argv.slice(2)
const calls = fs.readFileSync(callsFile, 'utf8').trim().split('\n').filter(Boolean).map(l => JSON.parse(l))
const fail = m => { console.error(label + ': ' + m); process.exit(1) }
const runs = calls.filter(c => c.argv[0] === 'run')
if (runs.length !== 1) fail('expected 1 run call, got ' + runs.length)
const run = runs[0]
if (!run.argv.includes(container)) fail('run call missing container ' + container)
function val(flag) {
  const count = run.argv.filter(a => a === flag).length
  if (count !== 1) fail(flag + ' count ' + count)
  return run.argv[run.argv.indexOf(flag) + 1]
}
for (const [ flag, want ] of [
  [ '--memory', wantMemory ],
  [ '--memory-swap', wantSwap ],
  [ '--pids-limit', wantPids ],
]) {
  const got = val(flag)
  if (got !== want) fail(flag + ' expected ' + want + ' got ' + got)
}
EOF
  FAKE_RUNTIME_STATE_DIR="$d/state" "$LAUNCHER" stop --runtime "$rt" --all --json >/dev/null \
    || fail "$label limit stop failed"
}

run_limit_case regular-default run 8g 8g 4096
run_limit_case regular-memory run 6g 6g 2048 TRICH_CODE_MEMORY=6g TRICH_CODE_PIDS=2048
run_limit_case regular-swap run 3g 1g 4096 TRICH_CODE_MEMORY=3g TRICH_CODE_SWAP=1g TRICH_CODE_PIDS=
run_limit_case regular-empty run 8g 8g 4096 TRICH_CODE_MEMORY= TRICH_CODE_SWAP= TRICH_CODE_PIDS=
run_limit_case buffer-custom ensure 5g 2g 1024 TRICH_CODE_MEMORY=5g TRICH_CODE_SWAP=2g TRICH_CODE_PIDS=1024
run_limit_case buffer-default-swap ensure 7g 7g 4096 TRICH_CODE_MEMORY=7g TRICH_CODE_SWAP=
run_limit_case buffer-empty ensure 8g 8g 4096 TRICH_CODE_MEMORY= TRICH_CODE_SWAP= TRICH_CODE_PIDS=
pass "container limits: regular/per-buffer memory, swap fallback, pids, explicit swap, empty fallback"

# 24. Conditional real runtime smoke (opt-in; skipped when unavailable).
REAL_SMOKE="${TRICH_OPENCODE_REAL_SMOKE:-0}"
if [ "$REAL_SMOKE" = "1" ] && command -v docker >/dev/null 2>&1 \
   && docker image inspect trich-code >/dev/null 2>&1; then
  STATE_REAL="$TMP/state-real"
  RT_REAL="$TMP/rt-real"
  NATIVE_REAL="$TMP/native-real"
  mkdir -p "$STATE_REAL"
  chmod 700 "$STATE_REAL"
  FAKE_NATIVE_OUT="$NATIVE_REAL" "$LAUNCHER" run --native-bin "$TMP/fake-native" --runtime "$RT_REAL" --cwd "$WORK" \
    --context-id ctx-real -- --exit-after-ready >"$TMP/real.out" 2>"$TMP/real.err" \
    || { cat "$TMP/real.err" >&2; fail "real docker smoke failed"; }
  "$LAUNCHER" status --runtime "$RT_REAL" --json >"$TMP/real-status.json" \
    || fail "real status failed"
  "$LAUNCHER" stop --runtime "$RT_REAL" >/dev/null || fail "real stop failed"
  pass "conditional real docker smoke (trich-code)"
else
  pass "conditional real docker smoke skipped (opt-in TRICH_OPENCODE_REAL_SMOKE=1 + docker/trich-code needed)"
fi

echo "check: ALL PASS"
