#!/usr/bin/env bash
# Deterministic check for trich-contexts: live/stale/stopped/invalid runtime
# classification, bounded symlink-safe scanning, URL/token redaction,
# --live filtering, deterministic sort, JSON schema, read-only behavior,
# nonexistent roots, exit codes, managed profile-config/mounts metadata safety
# (valid/symlink/non-owned/unsafe-mode/corrupt, no value/secret leak), and
# opencode mount/privacy summary counts without leaking credential values.
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
CLI="$HERE/trich-contexts"
MJS="$HERE/trich-contexts.mjs"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-contexts-test.$$"
TROOT="$TMP/root"
LIVE="$TROOT/session"
STALE="$TROOT/old"
STOPPED="$TROOT/stopped"
SYMLINKED="$TROOT/link-runtime"
BAD_SOCK="$TROOT/bad-socket"
SYMLINK_ART="$TROOT/symlink-artifact"
UNOWNED="$TROOT/unowned"
NOT_RUNTIME="$TROOT/not-a-runtime"
FIXTURE="$TROOT/fixture.events.jsonl"
SENTINEL="trich-contexts-token-sentinel-$$-do-not-leak"
METASECRET="trich-contexts-opencode-secret-$$-do-not-leak"
MANAGEDSECRET="trich-contexts-managed-secret-$$-do-not-leak"
SERVER_PID=""
UNOWNED_TESTED=0
MANAGED_UNOWNED_TESTED=0

cleanup() {
  if [ -n "${SERVER_PID:-}" ]; then
    kill -9 "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
    SERVER_PID=""
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

[ -x "$CLI" ] || fail "missing executable $CLI"
[ -f "$MJS" ] || fail "missing $MJS"
sh -n "$CLI" || fail "trich-contexts wrapper shell syntax"
if grep -Eq 'exec[[:space:]]+node|node[[:space:]].*trich-contexts\.mjs' "$CLI"; then
  fail "trich-contexts wrapper still invokes node"
fi
node --check "$MJS" || fail "node --check $MJS failed"

mkdir -p "$TROOT"
chmod 700 "$TMP" "$TROOT"

cat > "$TMP/socket-server.mjs" <<'EOF'
import Net from 'node:net'

const idx = process.argv.indexOf('--socket')
const socketPath = idx >= 0 ? process.argv[ idx + 1 ] : process.argv[ 2 ]
const server = Net.createServer(sock => {
  sock.on('error', () => {})
})
server.on('error', err => {
  console.error(err.message)
  process.exit(1)
})
server.listen(socketPath, () => {
  console.log('ready ' + socketPath)
})
process.on('SIGTERM', () => server.close(() => process.exit(0)))
EOF

cat > "$TMP/snapshot.mjs" <<'EOF'
import Crypto from 'node:crypto'
import Fs from 'node:fs'
import Path from 'node:path'

const root = process.argv[ 2 ]
const lines = []

function walk(dir, rel) {
  const names = Fs.readdirSync(dir).sort()
  for (const name of names) {
    const p = Path.join(dir, name)
    const r = rel.length ? rel + '/' + name : name
    const st = Fs.lstatSync(p)
    const mode = (st.mode & 0o7777).toString(8).padStart(4, '0')
    if (st.isDirectory()) {
      lines.push('D ' + r + ' mode=' + mode + ' uid=' + st.uid + ' mtimeMs=' + st.mtimeMs)
      walk(p, r)
      continue
    }
    let kind = 'O'
    let extra = ''
    if (st.isSymbolicLink()) {
      kind = 'L'
      extra = ' target=' + Fs.readlinkSync(p)
    }
    else if (st.isFile()) {
      kind = 'F'
      if (name !== 'token')
        extra = ' hash=' + Crypto.createHash('sha256').update(Fs.readFileSync(p)).digest('hex')
    }
    else if (st.isSocket()) {
      kind = 'S'
    }
    lines.push(kind + ' ' + r + ' mode=' + mode + ' uid=' + st.uid
               + ' size=' + st.size + ' ino=' + st.ino + ' mtimeMs=' + st.mtimeMs + extra)
  }
}
walk(root, '')
process.stdout.write(lines.join('\n') + '\n')
EOF

start_live_service() {
  # Match a trich-service socket service cmdline while actually running a
  # tiny Node Unix socket listener, so pid identity verification is exercised.
  bash -c 'exec -a trich-service "$1" "$2" --service socket --runtime-dir "$3" --socket "$4"' \
    _ "$(command -v node)" "$TMP/socket-server.mjs" "$LIVE" "$LIVE/context.sock" \
    >"$TMP/live-server.out" 2>"$TMP/live-server.err" &
  SERVER_PID=$!
  i=0
  while [ ! -S "$LIVE/context.sock" ] && [ "$i" -lt 100 ]; do
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      cat "$TMP/live-server.err" >&2 || true
      fail "live socket server exited before creating socket"
    fi
    sleep 0.05
    i=$((i + 1))
  done
  [ -S "$LIVE/context.sock" ] || fail "live socket was not created"
  chmod 600 "$LIVE/context.sock"
}

# (a) live runtime matching trich layout.
mkdir -m 700 "$LIVE"
printf '%s' "$SENTINEL" > "$LIVE/token"
chmod 600 "$LIVE/token"
printf '{"version":1,"context_id":"live-ctx"}\n' > "$LIVE/restore.json"
chmod 600 "$LIVE/restore.json"
printf 'trich-slice: info socket=%s runtime_dir=%s\n' "$LIVE/context.sock" "$LIVE" > "$LIVE/service.log"
chmod 600 "$LIVE/service.log"
printf '{"events":[]}\n' > "$FIXTURE"
chmod 600 "$FIXTURE"
RT="$LIVE" FIX="$FIXTURE" node <<'EOF' > "$LIVE/service.argv"
const rt = process.env.RT
const fix = process.env.FIX
console.log(JSON.stringify([
  '/home/matt/src/trich/logic-go/trich-service',
  '--service', 'socket',
  '--runtime-dir', rt,
  '--role', 'command',
  '--context-id', 'live-ctx',
  '--restore-file', rt + '/restore.json',
  '--opencode-fixture', fix,
]))
EOF
chmod 600 "$LIVE/service.argv"
start_live_service
printf '%s\n' "$SERVER_PID" > "$LIVE/service.pid"
chmod 600 "$LIVE/service.pid"

# (b) stale socket/pid leftovers (also an http-opencode URL/token-env case).
mkdir -m 700 "$STALE"
node "$TMP/socket-server.mjs" "$STALE/context.sock" >"$TMP/stale-server.out" 2>"$TMP/stale-server.err" &
STALE_PID=$!
i=0
while [ ! -S "$STALE/context.sock" ] && [ "$i" -lt 100 ]; do
  sleep 0.05
  i=$((i + 1))
done
[ -S "$STALE/context.sock" ] || fail "stale socket was not created"
chmod 600 "$STALE/context.sock"
kill -9 "$STALE_PID" 2>/dev/null || true
wait "$STALE_PID" 2>/dev/null || true
[ -S "$STALE/context.sock" ] || fail "stale socket did not remain after kill"
printf '9999999\n' > "$STALE/service.pid"
chmod 600 "$STALE/service.pid"
printf '{"version":1,"context_id":"stale-ctx"}\n' > "$STALE/restore.json"
chmod 600 "$STALE/restore.json"
printf 'old log line\n' > "$STALE/service.log"
chmod 600 "$STALE/service.log"
RT="$STALE" SENTINEL="$SENTINEL" node <<'EOF' > "$STALE/service.argv"
const rt = process.env.RT
console.log(JSON.stringify([
  '/home/matt/src/trich/logic-go/trich-service',
  '--service', 'socket',
  '--runtime-dir', rt,
  '--role', 'command',
  '--context-id', 'stale-ctx',
  '--restore-file', rt + '/restore.json',
  '--opencode-url', 'http://alice:' + process.env.SENTINEL + '@127.0.0.1:4096/session',
  '--opencode-token-env', 'TRICH_OPENCODE_TOKEN',
]))
EOF
chmod 600 "$STALE/service.argv"

# (c) stopped runtime with restore/log only.
mkdir -m 700 "$STOPPED"
printf '{"version":1,"context_id":"stopped-ctx"}\n' > "$STOPPED/restore.json"
chmod 600 "$STOPPED/restore.json"
printf 'stopped log line\n' > "$STOPPED/service.log"
chmod 600 "$STOPPED/service.log"

# Per-buffer opencode metadata and sentinel files for live runtime.
printf '%s' "$METASECRET" > "$TMP/auth-sentinel.json"
chmod 600 "$TMP/auth-sentinel.json"
mkdir -m 700 "$LIVE/opencode"
mkdir -m 700 "$LIVE/opencode/buffers"
mkdir -m 700 "$LIVE/opencode/buffers/live-buf"
printf '%s' "$METASECRET" > "$LIVE/opencode/buffers/live-buf/password"
chmod 600 "$LIVE/opencode/buffers/live-buf/password"
printf '%s' "$METASECRET" > "$LIVE/opencode/buffers/live-buf/auth.json"
chmod 600 "$LIVE/opencode/buffers/live-buf/auth.json"
printf '%s' "$METASECRET" > "$LIVE/opencode/buffers/live-buf/opencode.log"
chmod 600 "$LIVE/opencode/buffers/live-buf/opencode.log"
D="$LIVE/opencode/buffers/live-buf" AUTH="$TMP/auth-sentinel.json" node <<'EOF' > "$LIVE/opencode/buffers/live-buf/server.json"
const d = process.env.D
console.log(JSON.stringify({
  schema: 'trich-opencode-buffer/v1',
  url: 'http://127.0.0.1:4096',
  port: 4096,
  pid: 12345,
  container: 'trich-opencode-live-ctx-live-buf-abc123',
  container_id: 'livecontainerid123',
  runtime: 'docker',
  context: 'live-ctx',
  work: '/work/live-project',
  worktree: '/home/matt/worktrees/live-ws',
  worktree_dir: '/home/matt/worktrees/live-ws',
  data_dir: d + '/data',
  auth_path: process.env.AUTH,
  home: '/home/matt',
  buffer_id: 'live-buf',
  buffer: 'live-buf',
  workspace_id: 'live-ws',
  workspace: 'live-ws',
  image: 'opencode-bred',
  version: '1.2.3',
  mounts: [ { path: '/work/live-extra', ro: 1 }, { path: '/work/live-project', ro: 0 } ],
  selected_mounts: [ '/work/live-extra', '/work/live-project' ],
  password_file: d + '/password',
  auth_mount_ro: true,
  auth_mount_deny: true,
}, null, 2))
EOF
chmod 600 "$LIVE/opencode/buffers/live-buf/server.json"

# Valid managed runtime profile-config.json and opencode-mounts-extra.json for
# live runtime; option/mount entry values include a sentinel that must never be
# read into output.
SECRET="$MANAGEDSECRET" node <<'EOF' > "$LIVE/profile-config.json"
console.log(JSON.stringify({
  schema: 'trich-init/v1',
  profile: 'Main',
  init_file: '/home/matt/.config/trich/profile/Main/init.json',
  options: {
    'core.fontSize': 19,
    'auth.secret': process.env.SECRET,
  },
  commands: [ { name: 'go alpha', kind: 'go', path: 'a.txt' } ],
  bindings: [
    { key: 'C-c a', command: 'go alpha' },
    { key: 'C-c n', command: 'go notes' },
  ],
  places: [ { name: 'Notes', path: 'notes' } ],
  roots: [ '/work/live-project', '/work/' + process.env.SECRET ],
  warnings: [ { code: 'init_missing' } ],
}, null, 2))
EOF
chmod 600 "$LIVE/profile-config.json"
SECRET="$MANAGEDSECRET" node <<'EOF' > "$LIVE/opencode-mounts-extra.json"
console.log(JSON.stringify([
  '~/src/extra-str',
  { path: '/work/' + process.env.SECRET + '-disabled', value: 0 },
  { path: '/work/' + process.env.SECRET + '-ro', ro: 1, value: 1 },
  { path: '/work/disabled-ro-' + process.env.SECRET, ro: true, value: 0 },
], null, 2))
EOF
chmod 600 "$LIVE/opencode-mounts-extra.json"

# Per-buffer opencode metadata and legacy metadata for stopped runtime.
mkdir -m 700 "$STOPPED/opencode"
mkdir -m 700 "$STOPPED/opencode/buffers"
printf '%s' "$METASECRET" > "$STOPPED/opencode/password"
chmod 600 "$STOPPED/opencode/password"
mkdir -m 700 "$STOPPED/opencode/buffers/valid-buf"
printf '%s' "$METASECRET" > "$STOPPED/opencode/buffers/valid-buf/password"
chmod 600 "$STOPPED/opencode/buffers/valid-buf/password"
printf '%s' "$METASECRET" > "$STOPPED/opencode/buffers/valid-buf/password.env"
chmod 600 "$STOPPED/opencode/buffers/valid-buf/password.env"
printf '%s' "$METASECRET" > "$STOPPED/opencode/buffers/valid-buf/auth-placeholder.json"
chmod 600 "$STOPPED/opencode/buffers/valid-buf/auth-placeholder.json"
D="$STOPPED/opencode/buffers/valid-buf" SECRET="$METASECRET" \
  AUTH="$TMP/auth-sentinel.json" node <<'EOF' > "$STOPPED/opencode/buffers/valid-buf/server.json"
const d = process.env.D
console.log(JSON.stringify({
  schema: 'trich-opencode-buffer/v1',
  url: 'http://127.0.0.1:4096',
  port: 4096,
  pid: 12346,
  container: 'trich-opencode-stopped-ctx-valid-buf-abc123',
  container_id: 'stoppedcontainerid456',
  runtime: 'docker',
  context: 'stopped-ctx',
  work: '/work/stopped-project',
  worktree: '/home/matt/worktrees/stopped-ws',
  worktree_dir: '/home/matt/worktrees/stopped-ws',
  data_dir: d + '/data',
  auth_path: process.env.AUTH,
  home: '/home/matt',
  buffer_id: 'valid-buf',
  buffer: 'valid-buf',
  workspace_id: 'ws-1',
  workspace: 'ws-1',
  image: 'opencode-bred',
  version: '1.2.3',
  mounts: [ { path: '/work/stopped-extra', ro: 1 }, { path: '/work/stopped-project', ro: 0 } ],
  selected_mounts: [ '/work/stopped-extra', '/work/stopped-project' ],
  password_file: d + '/password',
  secret_payload: process.env.SECRET,
}, null, 2))
EOF
chmod 600 "$STOPPED/opencode/buffers/valid-buf/server.json"

mkdir -m 700 "$STOPPED/opencode/buffers/malformed-json"
printf '{"broken": "%s"' "$METASECRET" > "$STOPPED/opencode/buffers/malformed-json/server.json"
chmod 600 "$STOPPED/opencode/buffers/malformed-json/server.json"

mkdir -m 700 "$STOPPED/opencode/buffers/wrong-mode"
printf '{"schema":"trich-opencode-buffer/v1","url":"http://127.0.0.1:4096","port":4096,"pid":1,"container":"wrong-mode-container","runtime":"docker","work":"/work/x","context":"ctx","image":"img","version":"1","buffer_id":"wrong-mode","workspace_id":"wrong-mode"}\n' \
  > "$STOPPED/opencode/buffers/wrong-mode/server.json"
chmod 644 "$STOPPED/opencode/buffers/wrong-mode/server.json"

mkdir -m 755 "$STOPPED/opencode/buffers/wrong-dir-mode"
printf '{"schema":"trich-opencode-buffer/v1","url":"http://127.0.0.1:4096","port":4096,"pid":1,"container":"wrong-dir-container","runtime":"docker","work":"/work/x","context":"ctx","image":"img","version":"1","buffer_id":"wrong-dir-mode","workspace_id":"wrong-dir-mode"}\n' \
  > "$STOPPED/opencode/buffers/wrong-dir-mode/server.json"
chmod 600 "$STOPPED/opencode/buffers/wrong-dir-mode/server.json"

mkdir -m 700 "$STOPPED/opencode/buffers/too-large"
node -e 'process.stdout.write("x".repeat(65537))' > "$STOPPED/opencode/buffers/too-large/server.json"
chmod 600 "$STOPPED/opencode/buffers/too-large/server.json"

mkdir -m 700 "$STOPPED/opencode/buffers/missing-meta"

ln -s "$STOPPED/opencode/buffers/valid-buf" "$STOPPED/opencode/buffers/bad-link"
mkdir -m 700 "$STOPPED/opencode/buffers/symlink-meta"
ln -s "$STOPPED/opencode/buffers/valid-buf/server.json" "$STOPPED/opencode/buffers/symlink-meta/server.json"

SECRET="$METASECRET" node <<'EOF' > "$STOPPED/opencode/server.json"
console.log(JSON.stringify({
  url: 'http://127.0.0.1:4097',
  port: 4097,
  pid: 12347,
  container: 'trich-opencode-stopped-ctx-legacy-abc',
  runtime: 'podman',
  work: '/work/stopped-project',
  context: 'stopped-ctx',
  image: 'opencode-bred',
  version: '0.9.0',
  secret_payload: process.env.SECRET,
}, null, 2))
EOF
chmod 600 "$STOPPED/opencode/server.json"

# Managed-file unsafe/corrupt diagnostics without mutating runtime state.
# Stopped: profile-config symlink (target contains sentinel, must not be read)
# and mounts-config unsafe mode 0644 (content contains sentinel, must not read).
SECRET="$MANAGEDSECRET" node <<'EOF' > "$TMP/profile-symlink-target.json"
console.log(JSON.stringify({
  schema: 'trich-init/v1',
  profile: 'Main',
  options: { 'auth.secret': process.env.SECRET },
  commands: [],
  bindings: [],
  places: [],
  roots: [],
  warnings: [],
}))
EOF
chmod 600 "$TMP/profile-symlink-target.json"
ln -s "$TMP/profile-symlink-target.json" "$STOPPED/profile-config.json"
printf '[ "/work/%s" ]\n' "$MANAGEDSECRET" > "$STOPPED/opencode-mounts-extra.json"
chmod 644 "$STOPPED/opencode-mounts-extra.json"

# (d) symlink and bad/non-owned-style entries.
ln -s "$LIVE" "$SYMLINKED"

mkdir -m 700 "$BAD_SOCK"
printf 'not a socket\n' > "$BAD_SOCK/context.sock"
chmod 600 "$BAD_SOCK/context.sock"
printf '[ "/work/%s" ]\n' "$MANAGEDSECRET" > "$BAD_SOCK/opencode-mounts-extra.json"
chmod 600 "$BAD_SOCK/opencode-mounts-extra.json"
if chown 65534 "$BAD_SOCK/opencode-mounts-extra.json" 2>/dev/null; then
  MANAGED_UNOWNED_TESTED=1
else
  rm -f "$BAD_SOCK/opencode-mounts-extra.json"
fi

mkdir -m 700 "$SYMLINK_ART"
ln -s "$LIVE/context.sock" "$SYMLINK_ART/context.sock"
ln -s "$LIVE/token" "$SYMLINK_ART/token"
printf '{"version":1}\n' > "$SYMLINK_ART/restore.json"
chmod 600 "$SYMLINK_ART/restore.json"
printf '{"schema":"trich-init/v1","options":{"x":"%s"' "$MANAGEDSECRET" \
  > "$SYMLINK_ART/profile-config.json"
chmod 600 "$SYMLINK_ART/profile-config.json"

mkdir -m 700 "$NOT_RUNTIME"
printf 'not a runtime\n' > "$NOT_RUNTIME/notes.txt"

mkdir -m 700 "$UNOWNED"
printf '{"version":1}\n' > "$UNOWNED/restore.json"
chmod 600 "$UNOWNED/restore.json"
if chown 65534 "$UNOWNED" 2>/dev/null; then
  UNOWNED_TESTED=1
else
  rm -rf "$UNOWNED"
fi

# --help documents additive managed/profile/mount/privacy diagnostics.
"$CLI" --help > "$TMP/help.out" 2>"$TMP/help.err"
[ ! -s "$TMP/help.err" ] || fail "--help wrote stderr: $(cat "$TMP/help.err")"
grep -qF 'profile-config.json' "$TMP/help.out" || fail "--help missing managed profile config"
grep -qF 'opencode-mounts-extra.json' "$TMP/help.out" || fail "--help missing managed mounts config"
grep -qF 'auth mount ro/deny' "$TMP/help.out" || fail "--help missing privacy diagnostics"
pass "--help documents managed profile/mount/privacy diagnostics"

# Wrapper must exec the Go binary without spawning Node or the reference mjs.
[ -x "$HERE/../logic-go/.build/trich-contexts" ] || fail "trich-contexts wrapper did not build/exec Go binary"
FAKE_NODE_DIR="$TMP/fake-node-bin"
NODE_MARKER="$TMP/contexts-node-was-spawned"
mkdir -p "$FAKE_NODE_DIR"
cat > "$FAKE_NODE_DIR/node" <<'EOF'
#!/bin/sh
printf 'spawned\n' >> "$NODE_MARKER"
exit 99
EOF
chmod +x "$FAKE_NODE_DIR/node"
PATH="$FAKE_NODE_DIR:$PATH" NODE_MARKER="$NODE_MARKER" "$CLI" --help > "$TMP/help-nonode.out" 2>"$TMP/help-nonode.err" \
  || fail "trich-contexts wrapper failed without node"
[ ! -e "$NODE_MARKER" ] || fail "trich-contexts wrapper spawned Node"
[ ! -s "$TMP/help-nonode.err" ] || fail "no-node --help wrote stderr: $(cat "$TMP/help-nonode.err")"
cmp -s "$TMP/help.out" "$TMP/help-nonode.out" || fail "no-node --help output differs"
pass "Go CLI wrapper execs .build/trich-contexts without Node"

# Snapshot the whole tree before any CLI invocation for the read-only test.
node "$TMP/snapshot.mjs" "$TROOT" > "$TMP/snap-before.txt"

# Full JSON scan.
TRICH_OPENCODE_TOKEN="$SENTINEL" "$CLI" --root "$TROOT" --json > "$TMP/full.json" 2>"$TMP/full.err"
[ ! -s "$TMP/full.err" ] || fail "full JSON scan wrote stderr: $(cat "$TMP/full.err")"
if grep -qF "$SENTINEL" "$TMP/full.json"; then
  fail "token sentinel leaked in JSON output"
fi

JSON_OUT="$TMP/full.json" TROOT="$TROOT" LIVE="$LIVE" STALE="$STALE" STOPPED="$STOPPED" \
  SYMLINKED="$SYMLINKED" BAD_SOCK="$BAD_SOCK" SYMLINK_ART="$SYMLINK_ART" \
  UNOWNED="$UNOWNED" UNOWNED_TESTED="$UNOWNED_TESTED" \
  MANAGED_UNOWNED_TESTED="$MANAGED_UNOWNED_TESTED" LIVE_PID="$SERVER_PID" \
  FIXTURE="$FIXTURE" SENTINEL="$SENTINEL" METASECRET="$METASECRET" \
  MANAGEDSECRET="$MANAGEDSECRET" TMP="$TMP" node <<'EOF'
import Fs from 'node:fs'

const json = JSON.parse(Fs.readFileSync(process.env.JSON_OUT, 'utf8'))
const env = process.env
function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}
function byPath(p) {
  const r = json.runtimes.find(x => x.path === p)
  assert(r != null, 'missing runtime ' + p)
  return r
}

assert(json.schema === 'trich-contexts/v1', 'schema mismatch')
assert(json.mode === 'root', 'mode mismatch')
assert(Array.isArray(json.roots) && json.roots.length === 1 && json.roots[0] === env.TROOT, 'roots mismatch')
assert(json.liveOnly === false, 'liveOnly mismatch')
assert(Array.isArray(json.runtimes), 'runtimes is not an array')

const expectedCount = 6 + (env.UNOWNED_TESTED === '1' ? 1 : 0)
assert(json.runtimes.length === expectedCount,
       'expected ' + expectedCount + ' runtimes, got ' + json.runtimes.length)
for (let i = 1; i < json.runtimes.length; i++) {
  assert(json.runtimes[i - 1].path < json.runtimes[i].path, 'runtimes not sorted by path')
}
const keys = [ 'path', 'state', 'invalidReasons', 'pid', 'pidVerified', 'pidNote',
               'work', 'contextId', 'restore', 'log', 'token', 'adapter',
               'opencodeUrl', 'opencodeTokenEnv', 'fixture', 'profileConfig',
               'mountsConfig', 'opencode' ]
for (const r of json.runtimes) {
  for (const k of keys)
    assert(k in r, 'missing field ' + k + ' on ' + r.path)
  for (const m of [ r.restore, r.log ])
    for (const k of [ 'path', 'exists', 'regular', 'bytes', 'mtime', 'mode' ])
      assert(k in m, 'missing file meta field ' + k + ' on ' + r.path)
  for (const k of [ 'path', 'exists', 'regular', 'mode' ])
    assert(k in r.token, 'missing token meta field ' + k + ' on ' + r.path)
  assert(!('content' in r.token) && !('text' in r.token), 'token metadata must not include contents')
  for (const k of [ 'path', 'exists', 'regular', 'bytes', 'mtime', 'mode', 'owned',
                    'symlink', 'unsafe', 'state', 'issues' ]) {
    assert(k in r.profileConfig, 'missing profileConfig field ' + k + ' on ' + r.path)
    assert(k in r.mountsConfig, 'missing mountsConfig field ' + k + ' on ' + r.path)
  }
  for (const k of [ 'schema', 'profile', 'counts' ])
    assert(k in r.profileConfig, 'missing profileConfig field ' + k + ' on ' + r.path)
  for (const k of [ 'count', 'valid', 'invalid', 'disabled', 'readOnly' ])
    assert(k in r.mountsConfig, 'missing mountsConfig field ' + k + ' on ' + r.path)
  const oc = r.opencode
  assert(oc != null && typeof oc === 'object', 'missing opencode object on ' + r.path)
  for (const k of [ 'path', 'exists', 'regular', 'mode', 'owned', 'valid',
                    'invalidReasons', 'buffersDir', 'buffers', 'legacy', 'summary' ])
    assert(k in oc, 'missing opencode field ' + k + ' on ' + r.path)
  for (const k of [ 'path', 'exists', 'regular', 'mode', 'owned', 'truncated' ])
    assert(k in oc.buffersDir, 'missing buffersDir field ' + k + ' on ' + r.path)
  for (const k of [ 'buffers', 'valid', 'invalid', 'legacy', 'mounts', 'privacy' ])
    assert(k in oc.summary, 'missing opencode summary field ' + k + ' on ' + r.path)
  for (const k of [ 'selected', 'total', 'read_only', 'writable' ])
    assert(k in oc.summary.mounts, 'missing opencode mounts summary field ' + k + ' on ' + r.path)
  for (const k of [ 'auth_path_present', 'auth_mount_ro', 'auth_mount_ro_false',
                    'auth_mount_ro_unknown', 'auth_mount_deny', 'auth_mount_deny_false',
                    'auth_mount_deny_unknown', 'container_names', 'container_ids' ])
    assert(k in oc.summary.privacy, 'missing opencode privacy summary field ' + k + ' on ' + r.path)
  assert(oc.summary.buffers === oc.buffers.length, 'opencode buffer count mismatch on ' + r.path)
  assert(oc.summary.valid + oc.summary.invalid === oc.buffers.length,
         'opencode valid/invalid mismatch on ' + r.path)
  for (const b of oc.buffers) {
    for (const k of [ 'selected_mounts', 'mounts', 'read_only_mounts', 'writable_mounts',
                      'auth_path_present', 'auth_mount_ro', 'auth_mount_deny',
                      'container_name_bounded', 'container_id_bounded' ])
      assert(k in b.privacy, 'missing buffer privacy field ' + k + ' on ' + r.path)
  }
}

const live = byPath(env.LIVE)
assert(live.state === 'live', 'live state: ' + live.state)
assert(live.pid === Number(env.LIVE_PID), 'live pid mismatch')
assert(live.pidVerified === true, 'live pid not verified')
assert(live.pidNote === 'verified', 'live pidNote: ' + live.pidNote)
assert(live.work === null, 'live work: ' + live.work)
assert(live.contextId === 'live-ctx', 'live context: ' + live.contextId)
assert(live.adapter === 'fixture', 'live adapter: ' + live.adapter)
assert(live.fixture === env.FIXTURE, 'live fixture: ' + live.fixture)
assert(live.opencodeUrl === null, 'live opencodeUrl should be null')
assert(live.opencodeTokenEnv === null, 'live token env should be null')
assert(live.restore.path === env.LIVE + '/restore.json', 'live restore path')
assert(live.restore.exists === true && live.restore.regular === true, 'live restore exists')
assert(live.restore.bytes > 0 && live.restore.mode === '0600', 'live restore meta')
assert(typeof live.restore.mtime === 'string' && /^\d{4}-\d{2}-\d{2}T/.test(live.restore.mtime), 'live restore mtime')
assert(live.log.path === env.LIVE + '/service.log', 'live log path')
assert(live.log.exists === true && live.log.regular === true, 'live log exists')
assert(live.log.bytes > 0 && live.log.mode === '0600', 'live log meta')
assert(live.token.exists === true && live.token.regular === true && live.token.mode === '0600', 'live token meta')
assert(live.invalidReasons.length === 0, 'live invalid reasons')

const livePc = live.profileConfig
assert(livePc.path === env.LIVE + '/profile-config.json', 'live profile-config path')
assert(livePc.exists === true && livePc.regular === true && livePc.mode === '0600'
       && livePc.owned === true && livePc.symlink === false && livePc.unsafe === false
       && livePc.state === 'ok' && livePc.issues.length === 0, 'live profile-config meta')
assert(livePc.bytes > 0 && typeof livePc.mtime === 'string', 'live profile-config bytes/mtime')
assert(livePc.schema === 'trich-init/v1' && livePc.profile === 'Main', 'live profile-config schema/profile')
assert(livePc.counts.options === 2 && livePc.counts.commands === 1
       && livePc.counts.bindings === 2 && livePc.counts.places === 1
       && livePc.counts.roots === 2 && livePc.counts.warnings === 1,
       'live profile-config counts: ' + JSON.stringify(livePc.counts))
const liveMc = live.mountsConfig
assert(liveMc.path === env.LIVE + '/opencode-mounts-extra.json', 'live mounts-config path')
assert(liveMc.exists === true && liveMc.regular === true && liveMc.mode === '0600'
       && liveMc.owned === true && liveMc.symlink === false && liveMc.unsafe === false
       && liveMc.state === 'ok' && liveMc.issues.length === 0, 'live mounts-config meta')
assert(liveMc.count === 4 && liveMc.valid === 4 && liveMc.invalid === 0
       && liveMc.disabled === 2 && liveMc.readOnly === 2,
       'live mounts-config counts: ' + JSON.stringify(liveMc))

const liveOc = live.opencode
assert(liveOc.exists === true && liveOc.valid === true && liveOc.mode === '0700', 'live opencode root')
assert(liveOc.buffersDir.exists === true && liveOc.buffersDir.mode === '0700', 'live buffers dir')
assert(liveOc.summary.buffers === 1 && liveOc.summary.valid === 1
       && liveOc.summary.invalid === 0 && liveOc.summary.legacy === 0, 'live opencode summary')
assert(liveOc.summary.mounts.selected === 2 && liveOc.summary.mounts.total === 2
       && liveOc.summary.mounts.read_only === 1 && liveOc.summary.mounts.writable === 1,
       'live opencode mounts summary: ' + JSON.stringify(liveOc.summary.mounts))
assert(liveOc.summary.privacy.auth_path_present === 1
       && liveOc.summary.privacy.auth_mount_ro === 1
       && liveOc.summary.privacy.auth_mount_ro_false === 0
       && liveOc.summary.privacy.auth_mount_ro_unknown === 0
       && liveOc.summary.privacy.auth_mount_deny === 1
       && liveOc.summary.privacy.auth_mount_deny_false === 0
       && liveOc.summary.privacy.auth_mount_deny_unknown === 0
       && liveOc.summary.privacy.container_names === 1
       && liveOc.summary.privacy.container_ids === 1,
       'live opencode privacy summary: ' + JSON.stringify(liveOc.summary.privacy))
assert(liveOc.legacy === null, 'live legacy should be null')
const liveBuf = liveOc.buffers[0]
assert(liveBuf.buffer_id === 'live-buf', 'live buffer id')
assert(liveBuf.workspace_id === 'live-ws' && liveBuf.context === 'live-ctx', 'live buffer ids/context')
assert(liveBuf.valid === true && liveBuf.invalidReasons.length === 0, 'live buffer valid')
assert(liveBuf.server.exists === true && liveBuf.server.regular === true
       && liveBuf.server.mode === '0600' && liveBuf.server.owned === true
       && liveBuf.server.valid === true, 'live buffer server file meta')
assert(liveBuf.server.url === 'http://127.0.0.1:4096' && liveBuf.server.port === 4096, 'live buffer url/port')
assert(liveBuf.server.pid === 12345, 'live buffer pid')
assert(liveBuf.server.container === 'trich-opencode-live-ctx-live-buf-abc123', 'live buffer container')
assert(liveBuf.server.container_id === 'livecontainerid123', 'live buffer container id')
assert(liveBuf.server.runtime === 'docker' && liveBuf.server.image === 'opencode-bred', 'live buffer runtime/image')
assert(liveBuf.server.work === '/work/live-project', 'live buffer work')
assert(liveBuf.server.worktree === '/home/matt/worktrees/live-ws'
       && liveBuf.server.worktree_dir === '/home/matt/worktrees/live-ws', 'live buffer worktree')
assert(liveBuf.server.auth_path === env.TMP + '/auth-sentinel.json', 'live buffer auth_path')
assert(liveBuf.server.password_file === env.LIVE + '/opencode/buffers/live-buf/password',
       'live buffer password_file path only')
assert(liveBuf.mounts.length === 2 && liveBuf.selected_mounts.length === 2, 'live buffer mount counts')
assert(liveBuf.mounts[0].path === '/work/live-extra' && liveBuf.mounts[0].ro === 1, 'live mount 0')
assert(liveBuf.mounts[1].path === '/work/live-project' && liveBuf.mounts[1].ro === 0, 'live mount 1')
assert(liveBuf.selected_mounts[0] === '/work/live-extra'
       && liveBuf.selected_mounts[1] === '/work/live-project', 'live selected mounts')
assert(liveBuf.privacy.selected_mounts === 2 && liveBuf.privacy.mounts === 2
       && liveBuf.privacy.read_only_mounts === 1 && liveBuf.privacy.writable_mounts === 1
       && liveBuf.privacy.auth_path_present === true
       && liveBuf.privacy.auth_mount_ro === true
       && liveBuf.privacy.auth_mount_deny === true
       && liveBuf.privacy.container_name_bounded === true
       && liveBuf.privacy.container_id_bounded === true,
       'live buffer privacy: ' + JSON.stringify(liveBuf.privacy))
assert(!('auth_mount_ro' in liveBuf.server) && !('auth_mount_deny' in liveBuf.server),
       'privacy flags should only be summarized, not copied into server fields')

const stale = byPath(env.STALE)
assert(stale.state === 'stale', 'stale state: ' + stale.state)
assert(stale.adapter === 'http-opencode', 'stale adapter: ' + stale.adapter)
assert(stale.work === null, 'stale work: ' + stale.work)
assert(stale.contextId === 'stale-ctx', 'stale context: ' + stale.contextId)
assert(stale.opencodeTokenEnv === 'TRICH_OPENCODE_TOKEN', 'stale token env name')
assert(stale.opencodeUrl != null && stale.opencodeUrl.includes('redacted@127.0.0.1:4096'), 'stale URL redaction: ' + stale.opencodeUrl)
assert(!stale.opencodeUrl.includes(env.SENTINEL), 'stale URL leaked sentinel')
assert(!stale.opencodeUrl.includes('alice'), 'stale URL leaked userinfo')
assert(stale.fixture === null, 'stale fixture should be null')
assert(stale.restore.exists === true && stale.restore.mode === '0600', 'stale restore meta')
assert(stale.log.exists === true && stale.log.mode === '0600', 'stale log meta')
assert(stale.pid === 9999999 && stale.pidVerified === false, 'stale pid')
assert(stale.pidNote.startsWith('unverified:'), 'stale pidNote: ' + stale.pidNote)
assert(stale.invalidReasons.length === 0, 'stale invalid reasons')
assert(stale.opencode.exists === false && stale.opencode.valid === true, 'stale opencode absent')
assert(stale.opencode.buffers.length === 0 && stale.opencode.legacy === null, 'stale opencode empty')
assert(stale.opencode.summary.buffers === 0 && stale.opencode.summary.valid === 0
       && stale.opencode.summary.invalid === 0 && stale.opencode.summary.legacy === 0,
       'stale opencode summary')
assert(stale.profileConfig.state === 'absent' && stale.profileConfig.exists === false
       && stale.mountsConfig.state === 'absent' && stale.mountsConfig.exists === false,
       'stale managed files absent')

const stopped = byPath(env.STOPPED)
assert(stopped.state === 'stopped', 'stopped state: ' + stopped.state)
assert(stopped.pid === null && stopped.pidNote === 'absent', 'stopped pid')
assert(stopped.work === null && stopped.contextId === null, 'stopped work/context')
assert(stopped.adapter === 'none', 'stopped adapter: ' + stopped.adapter)
assert(stopped.fixture === null && stopped.opencodeUrl === null && stopped.opencodeTokenEnv === null, 'stopped adapter fields')
assert(stopped.restore.exists === true && stopped.restore.regular === true && stopped.restore.bytes > 0 && stopped.restore.mode === '0600', 'stopped restore meta')
assert(stopped.log.exists === true && stopped.log.regular === true && stopped.log.bytes > 0 && stopped.log.mode === '0600', 'stopped log meta')
assert(stopped.token.exists === false, 'stopped token should be absent')
assert(stopped.invalidReasons.length === 0, 'stopped invalid reasons')
const stoppedPc = stopped.profileConfig
assert(stoppedPc.path === env.STOPPED + '/profile-config.json', 'stopped profile-config path')
assert(stoppedPc.exists === true && stoppedPc.regular === false
       && stoppedPc.symlink === true && stoppedPc.unsafe === true
       && stoppedPc.state === 'unsafe' && stoppedPc.profile === null
       && stoppedPc.schema === null && stoppedPc.counts === null,
       'stopped profile-config symlink diagnostic')
assert(stoppedPc.issues.some(r => r.includes('symlink')), 'stopped profile-config symlink issue')
const stoppedMc = stopped.mountsConfig
assert(stoppedMc.path === env.STOPPED + '/opencode-mounts-extra.json', 'stopped mounts-config path')
assert(stoppedMc.exists === true && stoppedMc.regular === true && stoppedMc.mode === '0644'
       && stoppedMc.owned === true && stoppedMc.symlink === false && stoppedMc.unsafe === true
       && stoppedMc.state === 'unsafe' && stoppedMc.count === null
       && stoppedMc.valid === null, 'stopped mounts-config unsafe-mode diagnostic')
assert(stoppedMc.issues.some(r => r.includes('permissions are unsafe')),
       'stopped mounts-config unsafe issue')

const oc = stopped.opencode
assert(oc.exists === true && oc.valid === true && oc.mode === '0700', 'stopped opencode root')
assert(oc.buffersDir.exists === true && oc.buffersDir.mode === '0700', 'stopped buffers dir')
assert(oc.summary.buffers === 8 && oc.summary.valid === 1
       && oc.summary.invalid === 7 && oc.summary.legacy === 1,
       'stopped opencode summary: ' + JSON.stringify(oc.summary))
assert(oc.summary.mounts.selected === 2 && oc.summary.mounts.total === 2
       && oc.summary.mounts.read_only === 1 && oc.summary.mounts.writable === 1,
       'stopped opencode mounts summary: ' + JSON.stringify(oc.summary.mounts))
assert(oc.summary.privacy.auth_path_present === 1
       && oc.summary.privacy.auth_mount_ro === 0
       && oc.summary.privacy.auth_mount_ro_false === 0
       && oc.summary.privacy.auth_mount_ro_unknown === 1
       && oc.summary.privacy.auth_mount_deny === 0
       && oc.summary.privacy.auth_mount_deny_false === 0
       && oc.summary.privacy.auth_mount_deny_unknown === 1
       && oc.summary.privacy.container_names === 1
       && oc.summary.privacy.container_ids === 1,
       'stopped opencode privacy summary: ' + JSON.stringify(oc.summary.privacy))
assert(oc.buffers.map(b => b.buffer_id).join(',')
       === 'bad-link,malformed-json,missing-meta,symlink-meta,too-large,valid-buf,wrong-dir-mode,wrong-mode',
       'stopped buffer sort: ' + oc.buffers.map(b => b.buffer_id).join(','))
function sbuf(id) {
  const b = oc.buffers.find(x => x.buffer_id === id)
  assert(b != null, 'missing buffer ' + id)
  return b
}
const validBuf = sbuf('valid-buf')
assert(validBuf.valid === true && validBuf.invalidReasons.length === 0, 'valid-buf valid')
assert(validBuf.workspace_id === 'ws-1' && validBuf.context === 'stopped-ctx', 'valid-buf ids/context')
assert(validBuf.server.exists === true && validBuf.server.regular === true
       && validBuf.server.mode === '0600' && validBuf.server.owned === true
       && validBuf.server.valid === true && validBuf.server.mode === '0600', 'valid-buf server meta')
assert(validBuf.server.schema === 'trich-opencode-buffer/v1', 'valid-buf schema')
assert(validBuf.server.container === 'trich-opencode-stopped-ctx-valid-buf-abc123', 'valid-buf container')
assert(validBuf.server.container_id === 'stoppedcontainerid456', 'valid-buf container id')
assert(validBuf.server.runtime === 'docker' && validBuf.server.image === 'opencode-bred', 'valid-buf runtime/image')
assert(validBuf.server.work === '/work/stopped-project', 'valid-buf work')
assert(validBuf.server.buffer_id === 'valid-buf' && validBuf.server.workspace_id === 'ws-1', 'valid-buf server ids')
assert(validBuf.server.password_file === env.STOPPED + '/opencode/buffers/valid-buf/password', 'valid-buf password_file')
assert(!('secret_payload' in validBuf.server), 'unknown metadata field leaked')
assert(validBuf.mounts.length === 2 && validBuf.selected_mounts.length === 2, 'valid-buf mount counts')
assert(validBuf.privacy.selected_mounts === 2 && validBuf.privacy.mounts === 2
       && validBuf.privacy.read_only_mounts === 1 && validBuf.privacy.writable_mounts === 1
       && validBuf.privacy.auth_path_present === true
       && validBuf.privacy.auth_mount_ro === null
       && validBuf.privacy.auth_mount_deny === null
       && validBuf.privacy.container_name_bounded === true
       && validBuf.privacy.container_id_bounded === true,
       'valid-buf privacy: ' + JSON.stringify(validBuf.privacy))

const malformed = sbuf('malformed-json')
assert(malformed.valid === false && malformed.server.valid === false, 'malformed invalid')
assert(malformed.server.exists === true && malformed.server.regular === true
       && malformed.server.mode === '0600', 'malformed server meta')
assert(malformed.invalidReasons.some(r => r.includes('invalid JSON')), 'malformed JSON reason')
assert(malformed.server.container === null && malformed.mounts.length === 0, 'malformed no fields')
assert(malformed.privacy.selected_mounts === 0 && malformed.privacy.mounts === 0
       && malformed.privacy.auth_mount_ro === null && malformed.privacy.auth_mount_deny === null
       && malformed.privacy.container_name_bounded === false
       && malformed.privacy.container_id_bounded === false, 'malformed privacy skipped')

const wrongMode = sbuf('wrong-mode')
assert(wrongMode.valid === false && wrongMode.server.valid === false, 'wrong-mode invalid')
assert(wrongMode.server.exists === true && wrongMode.server.mode === '0644', 'wrong-mode file meta')
assert(wrongMode.invalidReasons.some(r => r.includes('group/other')), 'wrong-mode reason')
assert(wrongMode.server.container === null, 'wrong-mode metadata must not be read')

const wrongDir = sbuf('wrong-dir-mode')
assert(wrongDir.valid === false && wrongDir.server.valid === false, 'wrong-dir-mode invalid')
assert(wrongDir.invalidReasons.some(r => r.includes('directory permissions must be 0700')), 'wrong-dir-mode reason')
assert(wrongDir.server.container === null, 'wrong-dir-mode metadata must not be read')

const tooLarge = sbuf('too-large')
assert(tooLarge.valid === false && tooLarge.server.valid === false, 'too-large invalid')
assert(tooLarge.server.bytes === 65537, 'too-large bytes: ' + tooLarge.server.bytes)
assert(tooLarge.invalidReasons.some(r => r.includes('too large')), 'too-large reason')
assert(tooLarge.server.container === null, 'too-large metadata must not be read')

const badLink = sbuf('bad-link')
assert(badLink.valid === false && badLink.invalidReasons.some(r => r.includes('symlink')), 'bad-link invalid')

const symMeta = sbuf('symlink-meta')
assert(symMeta.valid === false && symMeta.server.exists === true, 'symlink-meta invalid')
assert(symMeta.invalidReasons.some(r => r.includes('server.json is a symlink')), 'symlink-meta reason')
assert(symMeta.server.container === null, 'symlink-meta must not follow metadata')

const missingMeta = sbuf('missing-meta')
assert(missingMeta.valid === false && missingMeta.server.exists === false, 'missing-meta invalid')
assert(missingMeta.invalidReasons.some(r => r.includes('server.json is missing')), 'missing-meta reason')

const legacy = oc.legacy
assert(legacy != null && legacy.valid === true && legacy.invalidReasons.length === 0, 'legacy valid')
assert(legacy.path === env.STOPPED + '/opencode/server.json', 'legacy path')
assert(legacy.server.exists === true && legacy.server.regular === true
       && legacy.server.mode === '0600' && legacy.server.owned === true, 'legacy server meta')
assert(legacy.server.url === 'http://127.0.0.1:4097' && legacy.server.port === 4097, 'legacy url/port')
assert(legacy.server.container === 'trich-opencode-stopped-ctx-legacy-abc', 'legacy container')
assert(legacy.server.runtime === 'podman', 'legacy runtime')
assert(legacy.server.work === '/work/stopped-project' && legacy.server.context === 'stopped-ctx', 'legacy work/context')
assert(legacy.server.image === 'opencode-bred' && legacy.server.version === '0.9.0', 'legacy image/version')
assert(!('secret_payload' in legacy.server), 'unknown legacy metadata field leaked')
assert(legacy.mounts.length === 0 && legacy.selected_mounts.length === 0, 'legacy mounts empty')
assert(legacy.privacy.selected_mounts === 0 && legacy.privacy.mounts === 0
       && legacy.privacy.auth_path_present === false
       && legacy.privacy.auth_mount_ro === null
       && legacy.privacy.auth_mount_deny === null
       && legacy.privacy.container_name_bounded === true
       && legacy.privacy.container_id_bounded === false, 'legacy privacy summary')

const linked = byPath(env.SYMLINKED)
assert(linked.state === 'invalid', 'link-runtime state: ' + linked.state)
assert(linked.invalidReasons.some(r => r.includes('symlink')), 'link-runtime reason')
assert(linked.work === null && linked.contextId === null && linked.adapter === 'none', 'link-runtime must not follow target')
assert(linked.fixture === null && linked.restore.exists === false && linked.log.exists === false, 'link-runtime metadata must not be read')

const badSock = byPath(env.BAD_SOCK)
assert(badSock.state === 'invalid', 'bad-socket state: ' + badSock.state)
assert(badSock.invalidReasons.includes('context.sock is not a socket'), 'bad-socket reason: ' + badSock.invalidReasons.join('; '))
assert(badSock.pid === null && badSock.adapter === 'none', 'bad-socket fields')
if (env.MANAGED_UNOWNED_TESTED === '1') {
  assert(badSock.mountsConfig.exists === true && badSock.mountsConfig.owned === false
         && badSock.mountsConfig.unsafe === true && badSock.mountsConfig.state === 'unsafe'
         && badSock.mountsConfig.count === null,
         'non-owned managed mounts-config diagnostic')
  assert(badSock.mountsConfig.issues.some(r => r.includes('not owned')),
         'non-owned managed mounts-config issue')
} else {
  assert(badSock.mountsConfig.state === 'absent' && badSock.mountsConfig.exists === false,
         'managed unowned test removed file')
}

const symArt = byPath(env.SYMLINK_ART)
assert(symArt.state === 'invalid', 'symlink-artifact state: ' + symArt.state)
assert(symArt.invalidReasons.includes('context.sock is a symlink'), 'symlink-artifact socket reason')
assert(symArt.invalidReasons.includes('token is a symlink'), 'symlink-artifact token reason')
assert(symArt.profileConfig.exists === true && symArt.profileConfig.regular === true
       && symArt.profileConfig.mode === '0600' && symArt.profileConfig.owned === true
       && symArt.profileConfig.symlink === false && symArt.profileConfig.unsafe === false
       && symArt.profileConfig.state === 'corrupt' && symArt.profileConfig.profile === null
       && symArt.profileConfig.counts === null, 'corrupt managed profile-config diagnostic')
assert(symArt.profileConfig.issues.some(r => r.includes('not valid JSON')),
       'corrupt managed profile-config issue')

if (env.UNOWNED_TESTED === '1') {
  const unowned = byPath(env.UNOWNED)
  assert(unowned.state === 'invalid', 'unowned state: ' + unowned.state)
  assert(unowned.invalidReasons.some(r => r.includes('not owned')), 'unowned reason')
}
const notRuntime = json.runtimes.find(r => r.path === env.NOT_RUNTIME || r.path.endsWith('/not-a-runtime'))
assert(notRuntime == null, 'not-a-runtime should be ignored')

const raw = Fs.readFileSync(process.env.JSON_OUT, 'utf8')
assert(!raw.includes(env.SENTINEL), 'sentinel leaked in JSON')
assert(!raw.includes(env.METASECRET), 'opencode secret sentinel leaked in JSON')
assert(!raw.includes(env.MANAGEDSECRET), 'managed option/mount value sentinel leaked in JSON')
assert(!raw.includes('wrong-mode-container'), 'wrong-mode metadata content leaked in JSON')
assert(!raw.includes('wrong-dir-container'), 'wrong-dir-mode metadata content leaked in JSON')
console.log('json validation ok')
EOF
pass "full JSON schema/fields/redaction/sort/invalid classification"

# Full human scan.
TRICH_OPENCODE_TOKEN="$SENTINEL" "$CLI" --root "$TROOT" > "$TMP/full.human" 2>"$TMP/full-human.err"
[ ! -s "$TMP/full-human.err" ] || fail "full human scan wrote stderr: $(cat "$TMP/full-human.err")"
if grep -qF "$SENTINEL" "$TMP/full.human"; then
  fail "token sentinel leaked in human output"
fi

HUMAN_OUT="$TMP/full.human" JSON_OUT="$TMP/full.json" SENTINEL="$SENTINEL" \
  METASECRET="$METASECRET" MANAGEDSECRET="$MANAGEDSECRET" STOPPED="$STOPPED" \
  LIVE="$LIVE" node <<'EOF'
import Fs from 'node:fs'
const human = Fs.readFileSync(process.env.HUMAN_OUT, 'utf8')
const json = JSON.parse(Fs.readFileSync(process.env.JSON_OUT, 'utf8'))
function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}
assert(!human.includes(process.env.SENTINEL), 'sentinel leaked in human')
assert(!human.includes(process.env.METASECRET), 'opencode secret sentinel leaked in human')
assert(!human.includes(process.env.MANAGEDSECRET), 'managed option/mount value sentinel leaked in human')
assert(!human.includes('wrong-mode-container'), 'wrong-mode metadata leaked in human')
assert(!human.includes('wrong-dir-container'), 'wrong-dir-mode metadata leaked in human')
assert(human.includes('state: live'), 'human missing live state')
assert(human.includes('work: -'), 'human missing live work placeholder')
assert(human.includes('context: live-ctx'), 'human missing live context')
assert(human.includes('adapter: fixture'), 'human missing fixture adapter')
assert(human.includes('opencode-url: http://redacted@127.0.0.1:4096/session'), 'human missing redacted URL')
assert(human.includes('opencode-token-env: TRICH_OPENCODE_TOKEN'), 'human missing token env name')
assert(human.includes('state: stale'), 'human missing stale state')
assert(human.includes('state: stopped'), 'human missing stopped state')
assert(human.includes('state: invalid'), 'human missing invalid state')
assert(human.includes('invalid:'), 'human missing invalid reasons')
assert(human.includes('profile-config: ' + process.env.LIVE + '/profile-config.json '
                      + 'exists=yes regular=yes mode=0600 owned=yes symlink=no unsafe=no state=ok '
                      + 'profile=Main options=2 commands=1 bindings=2 places=1 roots=2 warnings=1'),
       'human missing live profile-config line')
assert(human.includes('mounts-config: ' + process.env.LIVE + '/opencode-mounts-extra.json '
                      + 'exists=yes regular=yes mode=0600 owned=yes symlink=no unsafe=no state=ok '
                      + 'count=4 valid=4 invalid=0 disabled=2 read-only=2'),
       'human missing live mounts-config line')
assert(human.includes('profile-config: ' + process.env.STOPPED + '/profile-config.json '
                      + 'exists=yes regular=no mode=') && human.includes(' symlink=yes unsafe=yes state=unsafe'),
       'human missing stopped profile-config symlink line')
assert(human.includes('profile-config issues: profile-config.json path is a symlink'),
       'human missing stopped profile-config symlink issue')
assert(human.includes('mounts-config: ' + process.env.STOPPED + '/opencode-mounts-extra.json '
                      + 'exists=yes regular=yes mode=0644 owned=yes symlink=no unsafe=yes state=unsafe'),
       'human missing stopped mounts-config unsafe line')
assert(human.includes('mounts-config issues: opencode-mounts-extra.json permissions are unsafe (got 0644)'),
       'human missing stopped mounts-config unsafe issue')
assert(human.includes('opencode buffers: 1 (valid 1, invalid 0)'), 'human missing live opencode summary')
assert(human.includes('opencode buffers: 8 (valid 1, invalid 7)'), 'human missing stopped opencode summary')
assert(human.includes('opencode mounts: selected=2 total=2 read-only=1 writable=1'),
       'human missing opencode mounts summary')
assert(human.includes('opencode privacy: auth-path=1 auth-ro=1/0 unknown auth-deny=1/0 unknown '
                      + 'containers=1 container-ids=1'),
       'human missing live opencode privacy summary')
assert(human.includes('opencode buffer valid-buf valid=yes workspace=ws-1 context=stopped-ctx '
                      + 'container=trich-opencode-stopped-ctx-valid-buf-abc123 runtime=docker mounts=2 selected=2 '
                      + 'read-only=1 auth-path=yes auth-ro=unknown auth-deny=unknown'),
       'human missing valid-buf line')
assert(human.includes('opencode buffer malformed-json valid=no'), 'human missing malformed buffer line')
assert(human.includes('opencode legacy: ' + process.env.STOPPED + '/opencode/server.json '
                      + 'valid=yes container=trich-opencode-stopped-ctx-legacy-abc runtime=podman '
                      + 'read-only=0 auth-path=no auth-ro=unknown auth-deny=unknown'),
       'human missing legacy line')
assert(human.includes('opencode buffer live-buf valid=yes'), 'human missing live-buf line')
const humanPaths = human.split('\n')
  .filter(line => line.startsWith('runtime '))
  .map(line => line.slice('runtime '.length))
const jsonPaths = json.runtimes.map(r => r.path)
assert(JSON.stringify(humanPaths) === JSON.stringify(jsonPaths), 'human order does not match sorted JSON order')
console.log('human validation ok')
EOF
pass "human output redaction/fields/sorted order"

# Determinism: repeated runs byte-identical.
"$CLI" --root "$TROOT" --json > "$TMP/full2.json"
"$CLI" --root "$TROOT" > "$TMP/full2.human"
cmp -s "$TMP/full.json" "$TMP/full2.json" || fail "JSON output not deterministic"
cmp -s "$TMP/full.human" "$TMP/full2.human" || fail "human output not deterministic"
pass "deterministic sorted output"

# --live filter.
"$CLI" --root "$TROOT" --live --json > "$TMP/live.json"
"$CLI" --root "$TROOT" --live > "$TMP/live.human"
LIVE_OUT="$TMP/live.json" LIVE="$LIVE" SENTINEL="$SENTINEL" \
  METASECRET="$METASECRET" MANAGEDSECRET="$MANAGEDSECRET" node <<'EOF'
import Fs from 'node:fs'
const json = JSON.parse(Fs.readFileSync(process.env.LIVE_OUT, 'utf8'))
function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}
assert(json.schema === 'trich-contexts/v1', 'live schema')
assert(json.liveOnly === true, 'liveOnly flag')
assert(json.runtimes.length === 1, 'expected one live runtime, got ' + json.runtimes.length)
assert(json.runtimes[0].path === process.env.LIVE, 'live path')
assert(json.runtimes[0].state === 'live', 'live state')
assert(json.runtimes[0].profileConfig.state === 'ok'
       && json.runtimes[0].profileConfig.profile === 'Main', 'live profile-config summary')
assert(json.runtimes[0].mountsConfig.state === 'ok'
       && json.runtimes[0].mountsConfig.valid === 4, 'live mounts-config summary')
assert(json.runtimes[0].opencode.exists === true, 'live opencode absent')
assert(json.runtimes[0].opencode.summary.buffers === 1, 'live opencode buffer count')
assert(json.runtimes[0].opencode.buffers[0].buffer_id === 'live-buf', 'live opencode buffer id')
assert(json.runtimes[0].opencode.summary.mounts.selected === 2, 'live opencode selected mounts summary')
assert(json.runtimes[0].opencode.summary.privacy.auth_mount_ro === 1
       && json.runtimes[0].opencode.summary.privacy.auth_mount_deny === 1,
       'live opencode privacy flags')
EOF
if grep -qF "$SENTINEL" "$TMP/live.json" "$TMP/live.human"; then
  fail "token sentinel leaked in --live output"
fi
if grep -qF "$METASECRET" "$TMP/live.json" "$TMP/live.human"; then
  fail "opencode secret sentinel leaked in --live output"
fi
if grep -qF "$MANAGEDSECRET" "$TMP/live.json" "$TMP/live.human"; then
  fail "managed option/mount value sentinel leaked in --live output"
fi
grep -qF "runtime $LIVE" "$TMP/live.human" || fail "--live human missing live runtime"
grep -qF "opencode buffer live-buf valid=yes" "$TMP/live.human" \
  || fail "--live human missing opencode buffer line"
if grep -qF "runtime $STALE" "$TMP/live.human"; then
  fail "--live human included stale runtime"
fi
pass "--live filter"

# --runtime single runtime mode.
"$CLI" --runtime "$STOPPED" --json > "$TMP/one.json"
ONE_OUT="$TMP/one.json" STOPPED="$STOPPED" node <<'EOF'
import Fs from 'node:fs'
const json = JSON.parse(Fs.readFileSync(process.env.ONE_OUT, 'utf8'))
function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}
assert(json.schema === 'trich-contexts/v1', 'runtime schema')
assert(json.mode === 'runtime', 'runtime mode')
assert(json.roots.length === 1 && json.roots[0] === process.env.STOPPED, 'runtime roots')
assert(json.runtimes.length === 1 && json.runtimes[0].path === process.env.STOPPED, 'runtime list')
assert(json.runtimes[0].state === 'stopped', 'runtime state')
assert(json.runtimes[0].opencode.summary.buffers === 8
       && json.runtimes[0].opencode.summary.valid === 1
       && json.runtimes[0].opencode.summary.invalid === 7
       && json.runtimes[0].opencode.summary.legacy === 1, 'runtime stopped opencode summary')
assert(json.runtimes[0].opencode.legacy != null && json.runtimes[0].opencode.legacy.valid === true,
       'runtime stopped legacy')
assert(json.runtimes[0].opencode.buffers.some(b => b.buffer_id === 'valid-buf' && b.valid === true),
       'runtime stopped valid-buf')
assert(json.runtimes[0].profileConfig.state === 'unsafe'
       && json.runtimes[0].profileConfig.symlink === true
       && json.runtimes[0].mountsConfig.state === 'unsafe'
       && json.runtimes[0].mountsConfig.mode === '0644',
       'runtime stopped managed diagnostics')
EOF
"$CLI" --runtime "$STOPPED" > "$TMP/one.human"
grep -qF "opencode buffers: 8 (valid 1, invalid 7)" "$TMP/one.human" \
  || fail "--runtime human missing opencode summary"
if grep -qF "$MANAGEDSECRET" "$TMP/one.json" "$TMP/one.human"; then
  fail "managed value sentinel leaked in --runtime output"
fi
"$CLI" --runtime "$LIVE" --live --json > "$TMP/one-live.json"
ONE_LIVE_OUT="$TMP/one-live.json" LIVE="$LIVE" node <<'EOF'
import Fs from 'node:fs'
const json = JSON.parse(Fs.readFileSync(process.env.ONE_LIVE_OUT, 'utf8'))
function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}
assert(json.mode === 'runtime' && json.liveOnly === true, 'runtime live mode')
assert(json.runtimes.length === 1 && json.runtimes[0].path === process.env.LIVE, 'runtime live path')
assert(json.runtimes[0].state === 'live', 'runtime live state')
assert(json.runtimes[0].opencode.summary.buffers === 1
       && json.runtimes[0].opencode.buffers[0].buffer_id === 'live-buf',
       'runtime live opencode inventory')
EOF
pass "--runtime single runtime"

# Nonexistent root/runtime are graceful empty successes.
"$CLI" --root "$TMP/missing-root" --json > "$TMP/missing.json"
MISSING_OUT="$TMP/missing.json" MISSING="$TMP/missing-root" node <<'EOF'
import Fs from 'node:fs'
const json = JSON.parse(Fs.readFileSync(process.env.MISSING_OUT, 'utf8'))
function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}
assert(json.schema === 'trich-contexts/v1', 'missing schema')
assert(json.roots.length === 1 && json.roots[0] === process.env.MISSING, 'missing roots')
assert(json.runtimes.length === 0, 'missing root should be empty')
EOF
"$CLI" --root "$TMP/missing-root" > "$TMP/missing.human"
grep -qF 'no runtimes found' "$TMP/missing.human" || fail "missing root human message"
"$CLI" --runtime "$TMP/missing-runtime" --json > "$TMP/missing-rt.json"
MISSING_RT_OUT="$TMP/missing-rt.json" node <<'EOF'
import Fs from 'node:fs'
const json = JSON.parse(Fs.readFileSync(process.env.MISSING_RT_OUT, 'utf8'))
if (json.runtimes.length !== 0)
  throw new Error('missing runtime should be empty')
EOF
pass "nonexistent root/runtime graceful"

# Invalid arguments and fatal path errors.
set +e
"$CLI" --root >/dev/null 2>"$TMP/e1.txt"
s1=$?
"$CLI" --root "$TROOT" --runtime "$LIVE" >/dev/null 2>"$TMP/e2.txt"
s2=$?
"$CLI" --bogus >/dev/null 2>"$TMP/e3.txt"
s3=$?
ln -s "$TROOT" "$TMP/root-link"
"$CLI" --root "$TMP/root-link" --json >/dev/null 2>"$TMP/e4.txt"
s4=$?
set -e
[ "$s1" -eq 2 ] || fail "missing --root value exit $s1 (want 2)"
[ "$s2" -eq 2 ] || fail "--root/--runtime conflict exit $s2 (want 2)"
[ "$s3" -eq 2 ] || fail "unknown option exit $s3 (want 2)"
[ "$s4" -eq 1 ] || fail "symlink root exit $s4 (want 1)"
pass "exit codes (2 invalid args, 1 fatal path, 0 success)"

# Read-only behavior: tree snapshot unchanged and live service untouched.
node "$TMP/snapshot.mjs" "$TROOT" > "$TMP/snap-after.txt"
cmp -s "$TMP/snap-before.txt" "$TMP/snap-after.txt" || {
  diff -u "$TMP/snap-before.txt" "$TMP/snap-after.txt" >&2 || true
  fail "scan modified the scanned tree"
}
kill -0 "$SERVER_PID" 2>/dev/null || fail "scan disturbed live service process"
pass "read-only scan (tree snapshot unchanged, live process alive)"

if [ "$UNOWNED_TESTED" = "1" ]; then
  pass "non-owned runtime directory classified invalid"
else
  pass "non-owned runtime directory check skipped (requires chown privilege); symlink/bad-type invalid cases covered"
fi
if [ "$MANAGED_UNOWNED_TESTED" = "1" ]; then
  pass "non-owned managed mounts config classified unsafe"
else
  pass "non-owned managed file check skipped (requires chown privilege); managed symlink/mode/corrupt cases covered"
fi

echo "check: ALL PASS"
