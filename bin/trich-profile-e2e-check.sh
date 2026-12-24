#!/usr/bin/env bash
# Deterministic end-to-end acceptance check for native profile config/init,
# persisted mounts resolver semantics, Go service place-root Dir navigation,
# and optional launcher integration under private headless Weston.
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -- "$HERE/.." && pwd)
ROOT=$REPO_ROOT

PROFILE_CONFIG="$HERE/trich-profile-config"
PROFILE_CONFIG_MJS="$HERE/trich-profile-config.mjs"
PROFILE_INIT_MJS="$HERE/trich-init.mjs"
PROFILE_BIN="$HERE/trich-profile"
PROFILE_MJS="$HERE/trich-profile.mjs"
MOUNTS_BIN="$HERE/trich-mounts"
MOUNTS_MJS="$HERE/trich-mounts.mjs"
OPENCODE_BIN="$HERE/trich-opencode"
OPENCODE_MJS="$HERE/trich-opencode.mjs"
LAUNCHER="$HERE/trich"
SERVICE_WRAPPER="$REPO_ROOT/logic-go/trich-service"
AGENT_CLI="$REPO_ROOT/agent-cli/agent-cli.mjs"
HOST_DIR="$REPO_ROOT/host-wayland"
HOST_BIN="$HOST_DIR/trich-host"

cd "$ROOT"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
mkdir -p "$BASE_TMP"
TMP=$(mktemp -d "$BASE_TMP/trich-profile-e2e.XXXXXX")
chmod 700 "$TMP"

SVC_PID=""
SVC_RT=""
WESTON_PID=""
LAUNCHER_RUNTIMES=()

pass() {
  echo "check: PASS $*"
}

skip() {
  echo "check: SKIP $*"
}

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

assert_eq() {
  label=$1
  got=$2
  want=$3
  if [ "$got" != "$want" ]; then
    fail "$label (got [$got], want [$want])"
  fi
}

assert_contains() {
  label=$1
  file=$2
  needle=$3
  if ! grep -Fq -- "$needle" "$file" 2>/dev/null; then
    fail "$label (missing [$needle] in $file)"
  fi
}

assert_no_secret() {
  label=$1
  secret=$2
  shift 2
  for f in "$@"; do
    if [ -e "$f" ] && grep -Fq -- "$secret" "$f" 2>/dev/null; then
      fail "$label (leaked secret into $f)"
    fi
  done
}

stop_service() {
  if [ -z "${SVC_PID:-}" ]; then
    return 0
  fi
  pid=$SVC_PID
  SVC_PID=""
  kill -TERM "$pid" 2>/dev/null || true
  i=0
  while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 60 ]; do
    sleep 0.05
    i=$((i + 1))
  done
  if kill -0 "$pid" 2>/dev/null; then
    kill -KILL "$pid" 2>/dev/null || true
  fi
  wait "$pid" 2>/dev/null || true
}

cleanup() {
  stop_service
  for rt in ${LAUNCHER_RUNTIMES[@]+"${LAUNCHER_RUNTIMES[@]}"}; do
    env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
      "$LAUNCHER" stop --no-restore-save --runtime "$rt" >/dev/null 2>&1 || true
  done
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 30 ]; do
      sleep 0.1
      i=$((i + 1))
    done
    if kill -0 "$WESTON_PID" 2>/dev/null; then
      kill -KILL -"$WESTON_PID" 2>/dev/null || kill -KILL "$WESTON_PID" 2>/dev/null || true
    fi
    kill -KILL -"$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  chmod -R u+rwx "$TMP" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

# ---------------------------------------------------------------------------
# preflight: syntax and service build
# ---------------------------------------------------------------------------

node --check "$PROFILE_CONFIG_MJS"
node --check "$PROFILE_INIT_MJS"
node --check "$PROFILE_MJS"
node --check "$MOUNTS_MJS"
node --check "$OPENCODE_MJS"
sh -n "$LAUNCHER"
node --check "$AGENT_CLI"
bash -n "$PROFILE_CONFIG"
bash -n "$PROFILE_BIN"
bash -n "$MOUNTS_BIN"
bash -n "$OPENCODE_BIN"
bash -n "$0"
pass "syntax (node --check, bash -n)"

"$SERVICE_WRAPPER" --version >/dev/null \
  || fail "cannot build or run Go service binary"

# ---------------------------------------------------------------------------
# fixtures
# ---------------------------------------------------------------------------

H="$TMP/home"
XDG="$TMP/xdg"
PROFILE_DIR="$XDG/trich/profile/Main"
PLACE="$TMP/place"
WORK="$PLACE/work"
ROOT_BELOW="$WORK/nested"
OUTSIDE="$TMP/outside"

mkdir -p "$H/mounts/selected" "$H/mounts/ro" "$H/mounts/off" \
  "$H/places/homeplace" "$H/relplace" \
  "$WORK/sub" "$ROOT_BELOW/child" "$OUTSIDE"
mkdir -p "$XDG"
chmod 700 "$XDG"
printf 'place file\n' >"$PLACE/place.txt"
printf 'home place file\n' >"$H/places/homeplace/file.txt"
ln -s "$OUTSIDE" "$PLACE/escape-link"

CONFIG_SECRET='PROFILE_E2E_CONFIG_SECRET_7b3d9a'
INPUT_SECRET='PROFILE_E2E_INIT_INPUT_SECRET_4c8f1e'
ENV_SECRET='PROFILE_E2E_ENV_SECRET_2a6d5b'

mkdir -p "$PROFILE_DIR"
chmod 700 "$XDG/trich" "$PROFILE_DIR"
cat >"$PROFILE_DIR/init.mjs" <<EOF
export function init({ Opt, go, bind, place, Place, Cmd, Pane, root }) {
  Opt.set('core.fontSize', 19)
  Opt.set('auth.secret', '$CONFIG_SECRET')
  Opt.set('code.mounts.extra', [
    '~/mounts/selected',
    { path: '~/mounts/ro', ro: 1 },
    { path: '~/mounts/off', value: 0 }
  ])
  go('C-c g', 'go place file', '$PLACE/place.txt')
  go('C-c h', 'go home place', '~/places/homeplace/file.txt')
  bind('C-c b', 'goto line')
  place('HomePlace', '~/places/homeplace', 'C-c m')
  Place.add('RelPlace', ':relplace')
  Cmd.add('go rel cmd', () => Pane.open(':relplace'))
  bind('C-c z', 'go rel cmd')
  root('$PLACE')
  root('$ROOT_BELOW')
}
EOF
chmod 600 "$PROFILE_DIR/init.mjs"

profile_config_plain() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
    "$PROFILE_CONFIG" "$@"
}

# ---------------------------------------------------------------------------
# 1. profile config: init.mjs -> JSON store -> deterministic effective JSON
# ---------------------------------------------------------------------------

env -u TRICH_NATIVE_PROFILE_DIR -u TRICH_PROFILE_SECRET -u SECRET_TOKEN \
  HOME="$H" XDG_CONFIG_HOME="$XDG" \
  TRICH_PROFILE_SECRET="$ENV_SECRET" SECRET_TOKEN="$ENV_SECRET" \
  "$PROFILE_CONFIG" --json >"$TMP/config1.json" 2>"$TMP/config1.err" \
  || { cat "$TMP/config1.err" >&2 || true; fail "valid init config failed"; }
[ ! -s "$TMP/config1.err" ] || { cat "$TMP/config1.err" >&2; fail "valid init wrote stderr"; }
chmod 600 "$TMP/config1.json"

profile_config_plain --json >"$TMP/config2.json" 2>"$TMP/config2.err" \
  || { cat "$TMP/config2.err" >&2 || true; fail "second valid init config failed"; }
[ ! -s "$TMP/config2.err" ] || { cat "$TMP/config2.err" >&2; fail "second valid init wrote stderr"; }
cmp -s "$TMP/config1.json" "$TMP/config2.json" \
  || fail "trich-profile-config JSON changed between runs"

assert_eq "profile dir mode" "$(stat -c '%a' "$PROFILE_DIR")" "700"
assert_eq "profile db mode" "$(stat -c '%a' "$PROFILE_DIR/profile.json")" "600"
assert_eq "init.mjs mode" "$(stat -c '%a' "$PROFILE_DIR/init.mjs")" "600"

export DB_PATH="$PROFILE_DIR/profile.json"
export CONFIG1_JSON="$TMP/config1.json"
export FIXTURE_HOME="$H"
export FIXTURE_PLACE="$PLACE"
export FIXTURE_WORK="$WORK"
export FIXTURE_ROOT_BELOW="$ROOT_BELOW"
export FIXTURE_PROFILE_DIR="$PROFILE_DIR"
export FIXTURE_CONFIG_SECRET="$CONFIG_SECRET"
export FIXTURE_ENV_SECRET="$ENV_SECRET"

node --input-type=module - <<'NODE' || fail "profile config/store contract failed"
import Fs from 'node:fs'
import Path from 'node:path'

function fail(message) {
  console.error('assert: ' + message)
  process.exit(1)
}

function stable(value) {
  if (value === null || typeof value !== 'object')
    return JSON.stringify(value)
  if (Array.isArray(value))
    return '[' + value.map(stable).join(',') + ']'
  return '{' + Object.keys(value).sort()
    .map(key => JSON.stringify(key) + ':' + stable(value[key])).join(',') + '}'
}

function same(label, got, want) {
  const a = stable(got)
  const b = stable(want)
  if (a !== b)
    fail(label + ' got=' + a + ' want=' + b)
}

const home = Fs.realpathSync(process.env.FIXTURE_HOME)
const place = Fs.realpathSync(process.env.FIXTURE_PLACE)
const work = Fs.realpathSync(process.env.FIXTURE_WORK)
const rootBelow = Fs.realpathSync(process.env.FIXTURE_ROOT_BELOW)
const profileDir = Path.resolve(process.env.FIXTURE_PROFILE_DIR)
const cfg = JSON.parse(Fs.readFileSync(process.env.CONFIG1_JSON, 'utf8'))

if (cfg.schema !== 'trich-init/v1' || cfg.profile !== 'Main')
  fail('schema/profile')
if (cfg.init_file !== Path.join(profileDir, 'init.mjs'))
  fail('init_file=' + cfg.init_file)
if (cfg.init_file.startsWith('/home/matt/src/trich'))
  fail('init.mjs is not out-of-repo')
const mounts = [
  '~/mounts/selected',
  { path: '~/mounts/ro', ro: 1 },
  { path: '~/mounts/off', value: 0 },
]
if (cfg.options['core.fontSize'] !== 19)
  fail('core.fontSize=' + JSON.stringify(cfg.options['core.fontSize']))
same('options.code.mounts.extra', cfg.options['code.mounts.extra'], mounts)
if (cfg.options['auth.secret'] !== process.env.FIXTURE_CONFIG_SECRET)
  fail('auth.secret option missing')

same('places', cfg.places, [
  { name: 'HomePlace', path: '~/places/homeplace',
    resolved_path: Path.join(home, 'places/homeplace') },
  { name: 'RelPlace', path: ':relplace',
    resolved_path: Path.join(home, 'relplace') },
])
const cmds = Object.fromEntries(cfg.commands.map(c => [ c.name, c ]))
const wantCmds = {
  'go place file': {
    name: 'go place file', kind: 'go', key: 'C-c g',
    description: 'Open ' + place + '/place.txt', path: place + '/place.txt',
    resolved_path: Path.join(place, 'place.txt'), place: false,
  },
  'go home place': {
    name: 'go home place', kind: 'go', key: 'C-c h',
    description: 'Open ~/places/homeplace/file.txt',
    path: '~/places/homeplace/file.txt',
    resolved_path: Path.join(home, 'places/homeplace/file.txt'), place: false,
  },
  'go homeplace': {
    name: 'go homeplace', kind: 'go', key: 'C-c m',
    description: 'Open ~/places/homeplace',
    path: '~/places/homeplace',
    resolved_path: Path.join(home, 'places/homeplace'), place: true,
  },
  'go rel cmd': {
    name: 'go rel cmd', kind: 'go', key: null,
    description: 'Open :relplace', path: ':relplace',
    resolved_path: Path.join(home, 'relplace'), place: false,
  },
}
for (const name of Object.keys(wantCmds))
  same('command ' + name, cmds[name], wantCmds[name])
if (cfg.commands.length !== Object.keys(wantCmds).length)
  fail('unexpected command count ' + cfg.commands.length)

same('bindings', cfg.bindings, [
  { key: 'C-c b', command: 'goto line' },
  { key: 'C-c g', command: 'go place file' },
  { key: 'C-c h', command: 'go home place' },
  { key: 'C-c m', command: 'go homeplace' },
  { key: 'C-c z', command: 'go rel cmd' },
])
const wantRoots = [
  place,
  rootBelow,
  Path.join(home, 'places/homeplace'),
  Path.join(home, 'relplace'),
].sort()
same('roots', cfg.roots, wantRoots)
if (cfg.roots.includes(work))
  fail('workspace itself should not be a configured root')
same('warnings', cfg.warnings, [])

const doc = JSON.parse(Fs.readFileSync(process.env.DB_PATH, 'utf8'))
if (doc.schema !== 'trich-profile-store/v1' || doc.scope !== 'profile' || doc.profile !== 'Main')
  fail('profile store schema')
const opt = key => doc.opt[key]
if (opt('core.fontSize') !== 19)
  fail('store core.fontSize=' + JSON.stringify(opt('core.fontSize')))
same('store code.mounts.extra', opt('code.mounts.extra'), mounts)
if (opt('auth.secret') !== process.env.FIXTURE_CONFIG_SECRET)
  fail('store auth.secret')
if (!Object.hasOwn(doc.state, 'trich-profile-config/v1'))
  fail('store state config key missing')
const state = doc.state['trich-profile-config/v1']
if (Object.keys(state).sort().join(',') !== 'bindings,commands,places,roots')
  fail('state keys=' + Object.keys(state).join(','))
same('state commands', state.commands, cfg.commands)
same('state bindings', state.bindings, cfg.bindings)
same('state places', state.places, cfg.places)
same('state roots', state.roots, cfg.roots)
if (Fs.readFileSync(process.env.DB_PATH).includes(Buffer.from(process.env.FIXTURE_ENV_SECRET)))
  fail('environment secret persisted in profile store')
if (Fs.readFileSync(process.env.CONFIG1_JSON, 'utf8').includes(process.env.FIXTURE_ENV_SECRET))
  fail('environment secret printed in config JSON')
NODE

env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
  "$PROFILE_BIN" --profile Main get opt core.fontSize >"$TMP/profile-get.out" 2>"$TMP/profile-get.err" \
  || { cat "$TMP/profile-get.err" >&2 || true; fail "trich-profile get failed"; }
assert_eq "trich-profile persisted core.fontSize" "$(tr -d '\n' <"$TMP/profile-get.out")" "19"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
  "$PROFILE_BIN" --profile Main list opt --json >"$TMP/profile-list.out" 2>"$TMP/profile-list.err" \
  || { cat "$TMP/profile-list.err" >&2 || true; fail "trich-profile list failed"; }
export PROFILE_LIST_JSON="$TMP/profile-list.out"
node --input-type=module - <<'NODE' || fail "trich-profile list opt contract failed"
import Fs from 'node:fs'
const out = JSON.parse(Fs.readFileSync(process.env.PROFILE_LIST_JSON, 'utf8'))
const values = out.values || {}
const want = [
  '~/mounts/selected',
  { path: '~/mounts/ro', ro: 1 },
  { path: '~/mounts/off', value: 0 },
]
if (out.profile !== 'Main' || out.type !== 'opt')
  process.exit(1)
if (values['core.fontSize'] !== 19)
  process.exit(1)
if (JSON.stringify(values['code.mounts.extra']) !== JSON.stringify(want))
  process.exit(1)
NODE
assert_no_secret "profile config output" "$ENV_SECRET" \
  "$TMP/config1.json" "$TMP/config2.json" "$TMP/profile-get.out" "$TMP/profile-get.err" \
  "$TMP/profile-list.out" "$TMP/profile-list.err"

# invalid init: syntax error and runtime throw must fail safely without DB writes.
cp -p "$PROFILE_DIR/init.mjs" "$TMP/init-valid.mjs"
chmod 600 "$TMP/init-valid.mjs"
DB_HASH_BEFORE=$(sha256sum "$PROFILE_DIR/profile.json" | cut -d' ' -f1)

cat >"$PROFILE_DIR/init.mjs" <<EOF
export function init(api) {
  const secret = '$INPUT_SECRET'
  return (
}
EOF
chmod 600 "$PROFILE_DIR/init.mjs"
set +e
env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
  "$PROFILE_CONFIG" --json >"$TMP/bad-syntax.out" 2>"$TMP/bad-syntax.err"
rc=$?
set -e
assert_eq "syntax invalid init exit" "$rc" "2"
[ ! -s "$TMP/bad-syntax.out" ] || fail "syntax invalid init wrote stdout"
assert_contains "syntax invalid init code" "$TMP/bad-syntax.err" '"code":"init_syntax_error"'
assert_no_secret "syntax invalid init" "$INPUT_SECRET" \
  "$TMP/bad-syntax.out" "$TMP/bad-syntax.err"
assert_eq "syntax invalid init DB unchanged" \
  "$(sha256sum "$PROFILE_DIR/profile.json" | cut -d' ' -f1)" "$DB_HASH_BEFORE"

cat >"$PROFILE_DIR/init.mjs" <<EOF
export function init() {
  throw new Error('$INPUT_SECRET')
}
EOF
chmod 600 "$PROFILE_DIR/init.mjs"
set +e
env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
  "$PROFILE_CONFIG" --json >"$TMP/bad-runtime.out" 2>"$TMP/bad-runtime.err"
rc=$?
set -e
assert_eq "runtime invalid init exit" "$rc" "1"
[ ! -s "$TMP/bad-runtime.out" ] || fail "runtime invalid init wrote stdout"
assert_contains "runtime invalid init code" "$TMP/bad-runtime.err" '"code":"init_runtime_error"'
assert_no_secret "runtime invalid init" "$INPUT_SECRET" \
  "$TMP/bad-runtime.out" "$TMP/bad-runtime.err"
assert_eq "runtime invalid init DB unchanged" \
  "$(sha256sum "$PROFILE_DIR/profile.json" | cut -d' ' -f1)" "$DB_HASH_BEFORE"

# missing init: reload persisted store with init_missing warning, deterministically.
rm -f "$PROFILE_DIR/init.mjs"
profile_config_plain --json >"$TMP/reload1.json" 2>"$TMP/reload1.err" \
  || { cat "$TMP/reload1.err" >&2 || true; fail "missing init reload failed"; }
[ ! -s "$TMP/reload1.err" ] || { cat "$TMP/reload1.err" >&2; fail "missing init reload wrote stderr"; }
profile_config_plain --json >"$TMP/reload2.json" 2>"$TMP/reload2.err" \
  || { cat "$TMP/reload2.err" >&2 || true; fail "second missing init reload failed"; }
cmp -s "$TMP/reload1.json" "$TMP/reload2.json" \
  || fail "missing init reload JSON changed between runs"

export CONFIG_VALID="$TMP/config1.json"
export RELOAD_JSON="$TMP/reload1.json"
node --input-type=module - <<'NODE' || fail "missing init reload contract failed"
import Fs from 'node:fs'

function fail(message) {
  console.error('assert: ' + message)
  process.exit(1)
}

function stable(value) {
  if (value === null || typeof value !== 'object')
    return JSON.stringify(value)
  if (Array.isArray(value))
    return '[' + value.map(stable).join(',') + ']'
  return '{' + Object.keys(value).sort()
    .map(key => JSON.stringify(key) + ':' + stable(value[key])).join(',') + '}'
}

const a = JSON.parse(Fs.readFileSync(process.env.CONFIG_VALID, 'utf8'))
const b = JSON.parse(Fs.readFileSync(process.env.RELOAD_JSON, 'utf8'))
if (b.schema !== 'trich-init/v1' || b.profile !== 'Main')
  fail('schema/profile')
if (b.init_file !== a.init_file)
  fail('init_file changed')
for (const field of [ 'options', 'commands', 'bindings', 'places', 'roots' ]) {
  const got = stable(b[field])
  const want = stable(a[field])
  if (got !== want)
    fail('reload changed ' + field + ' got=' + got + ' want=' + want)
}
if (JSON.stringify(b.warnings) !== '[{"code":"init_missing"}]')
  fail('reload warnings=' + JSON.stringify(b.warnings))
NODE
assert_eq "missing init reload DB mode" "$(stat -c '%a' "$PROFILE_DIR/profile.json")" "600"

# restore the valid init for later launcher integration.
cp -p "$TMP/init-valid.mjs" "$PROFILE_DIR/init.mjs"
chmod 600 "$PROFILE_DIR/init.mjs"

pass "profile config init/JSON-store/0600/deterministic/secret-safe/invalid/missing-init"

# ---------------------------------------------------------------------------
# 2. persisted mounts -> real resolver parity and secret non-leak
# ---------------------------------------------------------------------------

MOUNTS_FILE="$TMP/persisted-mounts.json"
export MOUNTS_FILE
node --input-type=module - <<'NODE' || fail "cannot extract persisted mounts"
import Fs from 'node:fs'

const doc = JSON.parse(Fs.readFileSync(process.env.DB_PATH, 'utf8'))
if (!Object.hasOwn(doc.opt, 'code.mounts.extra')) {
  console.error('missing persisted code.mounts.extra')
  process.exit(1)
}
const parsed = doc.opt['code.mounts.extra']
Fs.writeFileSync(process.env.MOUNTS_FILE, JSON.stringify(parsed) + '\n', { mode: 0o600 })
Fs.chmodSync(process.env.MOUNTS_FILE, 0o600)
NODE
assert_eq "persisted mounts file mode" "$(stat -c '%a' "$MOUNTS_FILE")" "600"
assert_no_secret "persisted mounts file" "$CONFIG_SECRET" "$MOUNTS_FILE"

H_REAL=$(cd "$H" && pwd -P)
WORK_REAL=$(cd "$WORK" && pwd -P)

env -u TRICH_MOUNTS_EXTRA -u TRICH_OPENCODE_PASSWORD -u TRICH_OPENCODE_AUTH \
  "$OPENCODE_BIN" candidates --work "$WORK_REAL" --home "$H_REAL" \
  --extra-json "$MOUNTS_FILE" --json >"$TMP/opencode-candidates.json" 2>"$TMP/opencode-candidates.err" \
  || { cat "$TMP/opencode-candidates.err" >&2 || true; fail "trich-opencode candidates failed"; }
[ ! -s "$TMP/opencode-candidates.err" ] \
  || { cat "$TMP/opencode-candidates.err" >&2; fail "trich-opencode candidates wrote stderr"; }

env -u TRICH_MOUNTS_EXTRA -u TRICH_OPENCODE_PASSWORD -u TRICH_OPENCODE_AUTH \
  "$MOUNTS_BIN" candidates --work "$WORK_REAL" --home "$H_REAL" \
  --extra-file "$MOUNTS_FILE" --json >"$TMP/mounts-candidates.json" 2>"$TMP/mounts-candidates.err" \
  || { cat "$TMP/mounts-candidates.err" >&2 || true; fail "trich-mounts candidates failed"; }
[ ! -s "$TMP/mounts-candidates.err" ] \
  || { cat "$TMP/mounts-candidates.err" >&2; fail "trich-mounts candidates wrote stderr"; }

export OPENCODE_CANDIDATES="$TMP/opencode-candidates.json"
export MOUNTS_CANDIDATES="$TMP/mounts-candidates.json"
export RESOLVER_HOME="$H_REAL"
node --input-type=module - <<'NODE' || fail "mounts resolver parity/secret contract failed"
import Fs from 'node:fs'

function fail(message) {
  console.error('assert: ' + message)
  process.exit(1)
}

const home = process.env.RESOLVER_HOME
const want = [
  [ 'mounts/selected', 0, 1, true ],
  [ 'mounts/ro', 1, 1, true ],
  [ 'mounts/off', 0, 0, false ],
]
for (const [ envKey, schema ] of [
  [ 'OPENCODE_CANDIDATES', 'trich-opencode-candidates/v1' ],
  [ 'MOUNTS_CANDIDATES', 'trich-mounts/v1' ],
]) {
  const file = process.env[envKey]
  const out = JSON.parse(Fs.readFileSync(file, 'utf8'))
  if (out.schema !== schema)
    fail(envKey + ' schema=' + out.schema)
  for (const [ rel, ro, value, selected ] of want) {
    const path = home + '/' + rel
    const c = (out.candidates || []).find(x => x.path === path)
    if (!c || c.ro !== ro || c.value !== value)
      fail(envKey + ' bad candidate ' + path + ' ' + JSON.stringify(c))
    const inDefault = (out.defaultSelection || []).includes(path)
    if (inDefault !== selected)
      fail(envKey + ' bad defaultSelection for ' + path)
  }
}
NODE

assert_no_secret "mounts resolver output" "$CONFIG_SECRET" \
  "$TMP/opencode-candidates.json" "$TMP/opencode-candidates.err" \
  "$TMP/mounts-candidates.json" "$TMP/mounts-candidates.err"
assert_no_secret "mounts resolver env secret" "$ENV_SECRET" \
  "$TMP/opencode-candidates.json" "$TMP/opencode-candidates.err" \
  "$TMP/mounts-candidates.json" "$TMP/mounts-candidates.err"
pass "mounts resolver ro/value:0/secret non-leak"

# ---------------------------------------------------------------------------
# 3. Go service with emitted --profile-config: place-root Dir navigation
# ---------------------------------------------------------------------------

SVC_RT="$TMP/service-runtime"
SVC_LOG="$TMP/go-service.log"
mkdir -p "$SVC_RT"
chmod 700 "$SVC_RT"

env -u TRICH_NATIVE_PROFILE_DIR -u TRICH_PROFILE_SECRET -u SECRET_TOKEN \
  HOME="$H" XDG_CONFIG_HOME="$XDG" \
  "$SERVICE_WRAPPER" --service socket --runtime-dir "$SVC_RT" --work "$WORK" \
  --role command --dir-watch-interval 0 --profile-config "$TMP/config1.json" \
  >"$SVC_LOG" 2>&1 &
SVC_PID=$!

i=0
while :; do
  if [ -S "$SVC_RT/context.sock" ] && [ -f "$SVC_RT/token" ] \
      && grep -q 'trich-slice: info socket=' "$SVC_LOG" 2>/dev/null; then
    break
  fi
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    cat "$SVC_LOG" >&2 || true
    fail "Go service exited during startup"
  fi
  i=$((i + 1))
  if [ "$i" -ge 200 ]; then
    cat "$SVC_LOG" >&2 || true
    fail "Go service did not become ready"
  fi
  sleep 0.05
done
assert_eq "service token mode" "$(stat -c '%a' "$SVC_RT/token")" "600"
SVC_TOKEN=$(tr -d '\r\n' <"$SVC_RT/token")
[ -n "$SVC_TOKEN" ] || fail "empty service token"

cat >"$TMP/agent-service.jsonl" <<'EOF'
{"id":"open-work","op":"open-dir","path":"."}
{"id":"up-place","op":"dir","action":"up"}
{"id":"up-stop-a","op":"dir","action":"up"}
{"id":"up-stop-b","op":"dir","action":"up"}
{"id":"open-sub","op":"open-dir","path":"sub"}
{"id":"up-work","op":"dir","action":"up"}
{"id":"up-place-b","op":"dir","action":"up"}
{"id":"mkdir-root","op":"dir","action":"mkdir","name":"made-above-work"}
{"id":"create-root","op":"dir","action":"create","path":"file-above-work.txt","content":"ok\n"}
{"id":"escape-mkdir","op":"dir","action":"mkdir","path":"../escaped"}
{"id":"escape-link-create","op":"dir","action":"create","path":"escape-link/pwn.txt","content":"owned\n"}
{"id":"escape-abs","op":"open-dir","path":"/tmp"}
EOF

set +e
env -u TRICH_AGENT_RUNTIME -u TRICH_AGENT_SOCKET -u TRICH_AGENT_TOKEN_FILE \
  -u TRICH_AGENT_TOKEN_ENV -u TRICH_AGENT_TOKEN -u TRICH_NATIVE_PROFILE_DIR \
  -u TRICH_PROFILE_SECRET -u SECRET_TOKEN \
  HOME="$H" XDG_CONFIG_HOME="$XDG" \
  "$AGENT_CLI" --runtime "$SVC_RT" --role edit --session profile-e2e \
  --timeout 15000 "$TMP/agent-service.jsonl" \
  >"$TMP/agent-service.out" 2>"$TMP/agent-service.err"
AGENT_RC=$?
set -e
if [ "$AGENT_RC" -ne 3 ]; then
  cat "$TMP/agent-service.out" >&2 || true
  cat "$TMP/agent-service.err" >&2 || true
  cat "$SVC_LOG" >&2 || true
  fail "agent-cli exit $AGENT_RC != 3"
fi

export AGENT_OUT="$TMP/agent-service.out"
export SVC_FIXTURE_PLACE="$PLACE"
export SVC_FIXTURE_OUTSIDE="$OUTSIDE"
export SVC_FIXTURE_TMP="$TMP"
node --input-type=module - <<'NODE' || fail "service place-root Dir navigation contract failed"
import Fs from 'node:fs'

function fail(message) {
  console.error('assert: ' + message)
  process.exit(1)
}

const lines = Fs.readFileSync(process.env.AGENT_OUT, 'utf8')
  .split('\n')
  .filter(Boolean)
  .map((line, i) => {
    try {
      return JSON.parse(line)
    }
    catch {
      fail('non-JSON agent-cli output line ' + i)
    }
  })
const byId = new Map(lines.map(r => [ r.id, r ]))
const ids = [
  'open-work', 'up-place', 'up-stop-a', 'up-stop-b',
  'open-sub', 'up-work', 'up-place-b', 'mkdir-root', 'create-root',
  'escape-mkdir', 'escape-link-create', 'escape-abs',
]
for (const id of ids)
  if (!byId.has(id))
    fail('missing response ' + id)

function ok(id) {
  const r = byId.get(id)
  if (r.ok !== true)
    fail(id + ' not ok: ' + JSON.stringify(r).slice(0, 300))
  return r
}

function listingOf(r, label) {
  if (!r.view || !Array.isArray(r.view.views))
    fail(label + ' response missing view')
  const v = r.view.views.find(x => x.id === r.view_id)
  if (!v || !v.listing)
    fail(label + ' response missing listing view')
  return { view: v, listing: v.listing }
}

function hasParentRow(view) {
  return Array.isArray(view.rows) && view.rows.some(row => row.kind === 'parent')
}

let r = ok('open-work')
if (r.path !== '.')
  fail('open-work path=' + r.path)
let l = listingOf(r, 'open-work')
if (l.listing.path !== '.' || l.listing.parent !== '..')
  fail('open-work listing parent/path=' + JSON.stringify({ path: l.listing.path, parent: l.listing.parent }))
if (!hasParentRow(l.view))
  fail('open-work listing missing parent row at place root above work')

r = ok('up-place')
if (r.path !== '..')
  fail('up-place path=' + r.path)
l = listingOf(r, 'up-place')
if (l.listing.path !== '..')
  fail('up-place listing path=' + l.listing.path)
if (hasParentRow(l.view))
  fail('up-place listing still has parent row at root')

for (const id of [ 'up-stop-a', 'up-stop-b' ]) {
  r = ok(id)
  if (r.path !== '..')
    fail(id + ' climbed past configured root, path=' + r.path)
  l = listingOf(r, id)
  if (l.listing.path !== '..')
    fail(id + ' listing changed past configured root')
  if (hasParentRow(l.view))
    fail(id + ' listing still has parent row at root')
}

r = ok('open-sub')
if (r.path !== 'sub')
  fail('open-sub path=' + r.path)
l = listingOf(r, 'open-sub')
if (l.listing.path !== 'sub' || l.listing.parent !== '.')
  fail('open-sub listing parent/path mismatch')

r = ok('up-work')
if (r.path !== '.')
  fail('up-work path=' + r.path)
r = ok('up-place-b')
if (r.path !== '..')
  fail('up-place-b path=' + r.path)

r = ok('mkdir-root')
if (r.action !== 'mkdir' || r.target !== '../made-above-work' || r.path !== '..')
  fail('mkdir-root response=' + JSON.stringify({ action: r.action, target: r.target, path: r.path }))
if (!Fs.statSync(process.env.SVC_FIXTURE_PLACE + '/made-above-work').isDirectory())
  fail('mkdir-root did not create dir inside configured root above work')

r = ok('create-root')
if (r.action !== 'create' || r.target !== '../file-above-work.txt' || r.path !== '..')
  fail('create-root response=' + JSON.stringify({ action: r.action, target: r.target, path: r.path }))
if (Fs.readFileSync(process.env.SVC_FIXTURE_PLACE + '/file-above-work.txt', 'utf8') !== 'ok\n')
  fail('create-root did not write file inside configured root above work')

function rejected(id) {
  const rr = byId.get(id)
  if (rr.ok !== false)
    fail(id + ' unexpectedly succeeded')
  if (rr.code !== 'invalid_path' && rr.code !== 'event_failed')
    fail(id + ' code=' + rr.code)
  return rr
}

rejected('escape-mkdir')
if (Fs.existsSync(process.env.SVC_FIXTURE_TMP + '/escaped'))
  fail('escape-mkdir wrote outside configured roots')
rejected('escape-link-create')
if (Fs.existsSync(process.env.SVC_FIXTURE_OUTSIDE + '/pwn.txt'))
  fail('symlink escape create wrote outside configured roots')
rejected('escape-abs')
NODE

assert_no_secret "Go service config secret" "$CONFIG_SECRET" \
  "$SVC_LOG" "$TMP/agent-service.out" "$TMP/agent-service.err"
assert_no_secret "Go service token" "$SVC_TOKEN" \
  "$SVC_LOG" "$TMP/agent-service.out" "$TMP/agent-service.err"
assert_no_secret "Go service env secret" "$ENV_SECRET" \
  "$SVC_LOG" "$TMP/agent-service.out" "$TMP/agent-service.err"

stop_service
[ ! -e "$SVC_RT/context.sock" ] || fail "Go service left context.sock after stop"
assert_no_secret "Go service shutdown token" "$SVC_TOKEN" "$SVC_LOG"
assert_no_secret "Go service shutdown config secret" "$CONFIG_SECRET" "$SVC_LOG"
pass "Go service place-root Dir navigation/confinement/secret+token non-leak"

# ---------------------------------------------------------------------------
# 4. launcher integration under private headless Weston (optional)
# ---------------------------------------------------------------------------

run_launcher=1
if ! command -v weston >/dev/null 2>&1; then
  skip "launcher integration (weston not installed)"
  run_launcher=0
elif [ ! -x "$HOST_BIN" ]; then
  if ! make -C "$HOST_DIR" >"$TMP/host-build.log" 2>&1; then
    skip "launcher integration (host binary build unavailable)"
    run_launcher=0
  fi
fi

if [ "$run_launcher" -eq 1 ]; then
  [ -x "$HOST_BIN" ] || fail "host binary missing after build: $HOST_BIN"

  WL_RUNTIME="$TMP/weston-runtime"
  WESTON_SOCKET="wayland-profile-e2e"
  WESTON_LOG="$TMP/weston.log"
  mkdir -p "$WL_RUNTIME"
  chmod 700 "$WL_RUNTIME"
  if command -v setsid >/dev/null 2>&1; then
    XDG_RUNTIME_DIR="$WL_RUNTIME" setsid weston \
      --backend=headless-backend.so \
      --socket="$WESTON_SOCKET" \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$WESTON_LOG" >/dev/null 2>&1 &
  else
    XDG_RUNTIME_DIR="$WL_RUNTIME" weston \
      --backend=headless-backend.so \
      --socket="$WESTON_SOCKET" \
      --use-pixman \
      --idle-time=0 --no-config \
      --width=1024 --height=640 \
      --log="$WESTON_LOG" >/dev/null 2>&1 &
  fi
  WESTON_PID=$!
  i=0
  while [ ! -S "$WL_RUNTIME/$WESTON_SOCKET" ] && [ "$i" -lt 100 ]; do
    if ! kill -0 "$WESTON_PID" 2>/dev/null; then
      cat "$WESTON_LOG" >&2 || true
      fail "weston exited before creating socket"
    fi
    sleep 0.05
    i=$((i + 1))
  done
  if [ ! -S "$WL_RUNTIME/$WESTON_SOCKET" ]; then
    cat "$WESTON_LOG" >&2 || true
    fail "weston socket did not appear"
  fi

  # Fresh launcher profile: init.mjs only, no seeded DB, so host sees the
  # profile config core.fontSize directly (not just launcher saved zoom).
  LA_PROF="$TMP/launcher-profile"
  mkdir -p "$LA_PROF"
  chmod 700 "$LA_PROF"
  cp -p "$TMP/init-valid.mjs" "$LA_PROF/init.mjs"
  chmod 600 "$LA_PROF/init.mjs"

  LR1="$TMP/launcher-runtime"
  LAUNCHER_RUNTIMES+=("$LR1")
  LA_RUN1_OUT="$TMP/la-run1.out"
  LA_RUN1_ERR="$TMP/la-run1.err"
  LA_PROFILE_COPY="$TMP/la-runtime-profile-config.json"

  env -u TRICH_NATIVE_PROFILE_DIR -u TRICH_PROFILE_SECRET -u SECRET_TOKEN \
    HOME="$H" XDG_CONFIG_HOME="$XDG" GO=/nonexistent/go \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WESTON_SOCKET" \
    timeout 40 "$LAUNCHER" --profile Work --profile-dir "$LA_PROF" \
    --runtime "$LR1" --work "$WORK" --no-build --exit-after-ready \
    >"$LA_RUN1_OUT" 2>"$LA_RUN1_ERR" &
  LA_PID=$!

  profile_seen=0
  profile_mode=""
  i=0
  while [ "$i" -lt 500 ]; do
    if [ -f "$LR1/profile-config.json" ] && [ ! -L "$LR1/profile-config.json" ]; then
      cp "$LR1/profile-config.json" "$LA_PROFILE_COPY"
      profile_mode=$(stat -c '%a' "$LR1/profile-config.json")
      profile_seen=1
      break
    fi
    if ! kill -0 "$LA_PID" 2>/dev/null; then
      break
    fi
    sleep 0.01
    i=$((i + 1))
  done
  set +e
  wait "$LA_PID"
  LA_RC=$?
  set -e
  if [ "$LA_RC" -ne 0 ]; then
    cat "$LA_RUN1_OUT" >&2 || true
    cat "$LA_RUN1_ERR" >&2 || true
    cat "$LR1/host.log" >&2 2>/dev/null || true
    fail "launcher profile run exit $LA_RC != 0"
  fi
  [ "$profile_seen" -eq 1 ] \
    || fail "did not observe runtime profile-config.json during launch"
  assert_eq "runtime profile-config mode" "$profile_mode" "600"
  [ ! -e "$LR1/profile-config.json" ] \
    || fail "host exit left runtime profile-config.json"

  assert_contains "service.argv --profile-config" "$LR1/service.argv" '"--profile-config"'
  assert_contains "service.argv profile-config path" "$LR1/service.argv" "$LR1/profile-config.json"
  assert_contains "host.log --profile-config" "$LR1/host.log" '--profile-config'
  assert_contains "host.log profile-config path" "$LR1/host.log" "$LR1/profile-config.json"
  assert_contains "host.log --work" "$LR1/host.log" '--work'
  assert_contains "host.log profile config loaded" "$LR1/host.log" \
    'info profile_config loaded=1 profile=Work '
  assert_contains "host.log profile fontSize applied" "$LR1/host.log" 'font_size_applied=1'
  assert_contains "host.log profile fontSize 19" "$LR1/host.log" 'size_px=19'

  export LA_PROFILE_COPY
  export LA_CONFIG_SECRET="$CONFIG_SECRET"
  export LA_PROFILE_DIR="$LA_PROF"
  node --input-type=module - <<'NODE' || fail "runtime profile-config.json contract failed"
import Fs from 'node:fs'
import Path from 'node:path'

function fail(message) {
  console.error('assert: ' + message)
  process.exit(1)
}

const cfg = JSON.parse(Fs.readFileSync(process.env.LA_PROFILE_COPY, 'utf8'))
if (cfg.schema !== 'trich-init/v1' || cfg.profile !== 'Work')
  fail('schema/profile')
if (cfg.options['core.fontSize'] !== 19)
  fail('runtime core.fontSize')
const mounts = [
  '~/mounts/selected',
  { path: '~/mounts/ro', ro: 1 },
  { path: '~/mounts/off', value: 0 },
]
if (JSON.stringify(cfg.options['code.mounts.extra']) !== JSON.stringify(mounts))
  fail('runtime mounts')
if (cfg.options['auth.secret'] !== process.env.LA_CONFIG_SECRET)
  fail('runtime secret option')
if (!cfg.places.some(p => p.name === 'HomePlace') ||
    !cfg.places.some(p => p.name === 'RelPlace'))
  fail('runtime places')
if (!cfg.commands.some(c => c.name === 'go place file') ||
    !cfg.bindings.some(b => b.key === 'C-c z' && b.command === 'go rel cmd'))
  fail('runtime commands/bindings')
if (!cfg.roots.includes(Path.join(Fs.realpathSync(process.env.FIXTURE_PLACE))))
  fail('runtime roots missing place root')
NODE

  LA_TOKEN=$(tr -d '\r\n' <"$LR1/token")
  [ -n "$LA_TOKEN" ] || fail "empty launcher service token"
  assert_no_secret "launcher run config secret" "$CONFIG_SECRET" \
    "$LA_RUN1_OUT" "$LA_RUN1_ERR" "$LR1/service.argv" "$LR1/service.log" "$LR1/host.log"
  assert_no_secret "launcher run token" "$LA_TOKEN" \
    "$LA_RUN1_OUT" "$LA_RUN1_ERR" "$LR1/service.argv" "$LR1/service.log" "$LR1/host.log"
  assert_no_secret "launcher run env secret" "$ENV_SECRET" \
    "$LA_RUN1_OUT" "$LA_RUN1_ERR" "$LR1/service.argv" "$LR1/service.log" "$LR1/host.log"

  env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
    "$LAUNCHER" --profile Work --profile-dir "$LA_PROF" \
    status --runtime "$LR1" >"$TMP/la-status.out" 2>"$TMP/la-status.err" \
    || { cat "$TMP/la-status.out" "$TMP/la-status.err" >&2 || true; fail "launcher status failed"; }
  assert_no_secret "launcher status config secret" "$CONFIG_SECRET" \
    "$TMP/la-status.out" "$TMP/la-status.err"
  assert_no_secret "launcher status token" "$LA_TOKEN" \
    "$TMP/la-status.out" "$TMP/la-status.err"

  # Explicit --size overrides profile option core.fontSize. Use a fresh
  # runtime because the first launch seeded code.mounts.extra into the store
  # after its service started (the profile starts init-only, no DB).
  LR2="$TMP/launcher-runtime-explicit"
  LAUNCHER_RUNTIMES+=("$LR2")
  LA_RUN2_OUT="$TMP/la-run2.out"
  LA_RUN2_ERR="$TMP/la-run2.err"
  env -u TRICH_NATIVE_PROFILE_DIR -u TRICH_PROFILE_SECRET -u SECRET_TOKEN \
    HOME="$H" XDG_CONFIG_HOME="$XDG" GO=/nonexistent/go \
    XDG_RUNTIME_DIR="$WL_RUNTIME" WAYLAND_DISPLAY="$WESTON_SOCKET" \
    timeout 40 "$LAUNCHER" --profile Work --profile-dir "$LA_PROF" \
    --runtime "$LR2" --work "$WORK" --no-build --exit-after-ready --size 20 \
    >"$LA_RUN2_OUT" 2>"$LA_RUN2_ERR" \
    || {
      cat "$LA_RUN2_OUT" >&2 || true
      cat "$LA_RUN2_ERR" >&2 || true
      cat "$LR2/host.log" >&2 2>/dev/null || true
      fail "launcher explicit --size run failed"
    }
  [ ! -e "$LR2/profile-config.json" ] \
    || fail "explicit --size host exit left runtime profile-config.json"
  assert_contains "host.log explicit --size" "$LR2/host.log" '--size 20'
  assert_contains "host.log explicit size override" "$LR2/host.log" 'size_px=20'
  assert_contains "host.log explicit override profile loaded" "$LR2/host.log" \
    'info profile_config loaded=1 profile=Work '
  if grep -Fq 'font_size_applied=1' "$LR2/host.log"; then
    fail "explicit --size did not override profile fontSize (font_size_applied=1)"
  fi
  LA_TOKEN2=$(tr -d '\r\n' <"$LR2/token")
  [ -n "$LA_TOKEN2" ] || fail "empty explicit launcher service token"
  assert_no_secret "launcher explicit run config secret" "$CONFIG_SECRET" \
    "$LA_RUN2_OUT" "$LA_RUN2_ERR" "$LR2/service.argv" "$LR2/service.log" "$LR2/host.log"
  assert_no_secret "launcher explicit run token" "$LA_TOKEN2" \
    "$LA_RUN2_OUT" "$LA_RUN2_ERR" "$LR2/service.argv" "$LR2/service.log" "$LR2/host.log"

  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$XDG" \
    "$PROFILE_BIN" --profile Work --profile-dir "$LA_PROF" --json opt get core.fontSize \
    >"$TMP/la-zoom.json" 2>"$TMP/la-zoom.err" \
    || { cat "$TMP/la-zoom.err" >&2 || true; fail "launcher zoom read failed"; }
  export LA_ZOOM_JSON="$TMP/la-zoom.json"
  node --input-type=module - <<'NODE' || fail "explicit --size mutated persisted profile zoom"
import Fs from 'node:fs'
const out = JSON.parse(Fs.readFileSync(process.env.LA_ZOOM_JSON, 'utf8'))
if (out.value !== 19)
  process.exit(1)
NODE

  for rt in "$LR1" "$LR2"; do
    env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR timeout 15 \
      "$LAUNCHER" stop --no-restore-save --runtime "$rt" \
      >"$TMP/la-stop.out" 2>"$TMP/la-stop.err" \
      || { cat "$TMP/la-stop.out" "$TMP/la-stop.err" >&2 || true; fail "launcher stop failed for $rt"; }
    [ ! -e "$rt/profile-config.json" ] \
      || fail "launcher stop left runtime profile-config.json"
    assert_no_secret "launcher stop config secret" "$CONFIG_SECRET" \
      "$TMP/la-stop.out" "$TMP/la-stop.err"
    assert_no_secret "launcher stop token" "$LA_TOKEN" \
      "$TMP/la-stop.out" "$TMP/la-stop.err"
    assert_no_secret "launcher stop token 2" "$LA_TOKEN2" \
      "$TMP/la-stop.out" "$TMP/la-stop.err"
  done

  pass "launcher profile-config 0600/forward/cleanup/host fontSize/CLI override"
fi

echo "check: ALL PASS"
