#!/usr/bin/env bash
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
BIN="$HERE/trich-profile"
PROFILE_MOD="$HERE/trich-profile.mjs"
STORE_MOD="$HERE/trich-profile-store.mjs"
MIGRATE_MOD="$HERE/trich-profile-migrate.mjs"
CONFIG_BIN="$HERE/trich-profile-config"
LOGIC_GO=$(cd -- "$HERE/../logic-go" && pwd)
GO=${GO:-/home/matt/tools/m2/go/bin/go}
if [ ! -x "$GO" ]; then
  GO=$(command -v go || true)
fi
[ -n "$GO" ] || { echo "check: FAIL go toolchain not found" >&2; exit 1; }

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-profile-store-check.$$"
LAST_OUT="$TMP/last.out"
LAST_ERR="$TMP/last.err"

cleanup() {
  chmod -R u+rwx "$TMP" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT
mkdir -p "$TMP"
NO_NODE_PATH="$TMP/no-node-path"
mkdir -p "$NO_NODE_PATH"
no_node_env() {
  env -u TRICH_NATIVE_PROFILE_DIR PATH="$NO_NODE_PATH" TRICH_PROFILE_NODE_CLI="$TMP/no-node-cli" "$@"
}

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}
pass() {
  echo "check: PASS $*"
}
expect_exit() {
  want=$1
  label=$2
  shift 2
  set +e
  "$@" >"$LAST_OUT" 2>"$LAST_ERR"
  got=$?
  set -e
  if [ "$got" != "$want" ]; then
    echo "--- stdout" >&2
    cat "$LAST_OUT" >&2 || true
    echo "--- stderr" >&2
    cat "$LAST_ERR" >&2 || true
    fail "$label (expected exit $want, got $got)"
  fi
}
expect_ok() {
  label=$1
  shift
  expect_exit 0 "$label" "$@"
}
assert_eq() {
  label=$1
  got=$2
  want=$3
  [ "$got" = "$want" ] || fail "$label (got [$got], want [$want])"
}
assert_contains() {
  local label=$1 file=$2 needle=$3
  grep -Fq -- "$needle" "$file" || fail "$label (missing [$needle])"
}
assert_not_contains() {
  local label=$1 file=$2 needle=$3
  if grep -Fq -- "$needle" "$file"; then
    fail "$label (leaked [$needle])"
  fi
}
sha() {
  sha256sum "$1" | cut -d' ' -f1
}

node --check "$PROFILE_MOD"
node --check "$STORE_MOD"
node --check "$MIGRATE_MOD"
node --check "$HERE/trich-profile-config.mjs"
bash -n "$HERE/trich-profile" "$HERE/trich-profile-config" "$0"
pass "syntax"

if ! node -e "import('node:sqlite').then(() => process.exit(0)).catch(() => process.exit(1))" 2>/dev/null; then
  echo "check: SKIP node:sqlite unavailable (migration fixture requires Node 22.5+)"
  exit 0
fi

H="$TMP/home"
X="$TMP/xdg"
mkdir -p "$H" "$X"
cli() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" "$@"
}
config_cli() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$X" "$CONFIG_BIN" "$@"
}

# ---------------------------------------------------------------------------
# JSON store CLI semantics, permissions, deterministic schema, zero-write reads
# ---------------------------------------------------------------------------
expect_ok "fresh path" cli --profile Main path --json
PJSON="$LAST_OUT"
P="$X/trich/profile/Main"
PFILE="$P/profile.json"
[ -f "$PFILE" ] || fail "profile.json missing"
[ ! -e "$P/profile.db" ] || fail "legacy profile.db unexpectedly created"
assert_eq "profile dir mode" "$(stat -c '%a' "$P")" "700"
assert_eq "profile file mode" "$(stat -c '%a' "$PFILE")" "600"
assert_eq "profile file owner" "$(stat -c '%u' "$PFILE")" "$(id -u)"
[ -L "$PFILE" ] && fail "profile.json must not be symlink"
PJSON="$PJSON" P="$P" FILE="$PFILE" node --input-type=module <<'NODE' || fail "path json/schema contract"
import Fs from 'node:fs'
const out = JSON.parse(Fs.readFileSync(process.env.PJSON, 'utf8'))
if (out.profile !== 'Main' || out.dir !== process.env.P || out.db !== process.env.FILE) process.exit(1)
const doc = JSON.parse(Fs.readFileSync(process.env.FILE, 'utf8'))
if (doc.schema !== 'trich-profile-store/v1' || doc.scope !== 'profile' || doc.profile !== 'Main') process.exit(2)
if (doc.meta.schema_version !== '1' || doc.meta.profile_name !== 'Main') process.exit(3)
if (JSON.stringify(doc.opt) !== '{}' || JSON.stringify(doc.state) !== '{}' || doc.window !== null) process.exit(4)
for (const k of Object.keys(doc)) {
  if (![ 'schema', 'scope', 'profile', 'meta', 'opt', 'state', 'window', 'legacy' ].includes(k)) process.exit(5)
}
NODE

expect_ok "set opt" cli set opt core.fontSize 20
expect_ok "set state" cli set state mode '"normal"'
expect_ok "window set" cli window set '{"width":900,"height":600,"maximized":false,"fullscreen":true,"bounds":{"x":1,"y":2,"width":900,"height":600}}'
expect_ok "set opt nested" cli set opt code.mounts.extra '[{"path":"~/src","value":0}]'
hash_before=$(sha "$PFILE")
expect_ok "read opt" cli get opt core.fontSize
assert_eq "read opt value" "$(cat "$LAST_OUT")" "20"
expect_ok "list opt" cli list opt --json
expect_ok "window get" cli window --json
expect_ok "path no rewrite" cli path >/dev/null
expect_ok "profiles metadata" cli profiles --json
assert_eq "reads did not rewrite store" "$(sha "$PFILE")" "$hash_before"
assert_eq "store remains 0600" "$(stat -c '%a' "$PFILE")" "600"
[ ! -e "$PFILE.lock" ] || fail "read left lock file"
# schema rejects unknown root/version/profile mismatch without leaking values
cp "$PFILE" "$TMP/profile-valid.json"
SECRET='STORE_SECRET_SENTINEL_a81c2'
printf '{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":null,"extra":1,"leak":"%s"}' "$SECRET" >"$PFILE"
chmod 600 "$PFILE"
expect_exit 1 "unknown root field refused" cli get opt core.fontSize
assert_not_contains "unknown field no leak" "$LAST_ERR" "$SECRET"
printf '{"schema":"trich-profile-store/v2","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":null}' >"$PFILE"
chmod 600 "$PFILE"
expect_exit 1 "unsupported store schema refused" cli list opt
printf '{"schema":"trich-profile-store/v1","scope":"profile","profile":"Other","meta":{"schema_version":"1","profile_name":"Other"},"opt":{},"state":{},"window":null}' >"$PFILE"
chmod 600 "$PFILE"
expect_exit 1 "wrong profile store refused" cli list opt
printf 'not json %s' "$SECRET" >"$PFILE"
chmod 600 "$PFILE"
expect_exit 1 "corrupt store refused" cli get opt core.fontSize
assert_not_contains "corrupt store no leak" "$LAST_ERR" "$SECRET"
cp "$TMP/profile-valid.json" "$PFILE"
chmod 600 "$PFILE"
expect_ok "restored store reads" cli get opt core.fontSize
# bounds: huge value/key rejected before write, store unchanged
hash_before=$(sha "$PFILE")
PROFILE_MOD="$PROFILE_MOD" P="$P" node --input-type=module <<'NODE' || fail "store bounds module API failed"
import Assert from 'node:assert/strict'
import { pathToFileURL } from 'node:url'
const mod = await import(pathToFileURL(process.env.PROFILE_MOD).href)
const store = mod.openProfile({ name: 'Main', dir: process.env.P })
let deep = 'leaf'
for (let i = 0; i < 40; i++) deep = [ deep ]
for (const [ label, fn ] of [
  [ 'large string', () => store.setOpt('large', 'x'.repeat(mod.STORE_MAX_BYTES)) ],
  [ 'large key', () => store.setOpt('k'.repeat(300), 1) ],
  [ 'deep value', () => store.setOpt('deep', deep) ],
  [ 'bad state', () => store.setState('s'.repeat(300), 1) ]
]) {
  let threw = false
  try { fn() } catch (err) { threw = err && err.code === 2 }
  if (!threw) throw new Error(label + ' not refused with code 2')
}
store.close()
NODE
assert_eq "oversized value did not modify store" "$(sha "$PFILE")" "$hash_before"
expect_exit 2 "invalid window refused" cli window set '{"width":0,"height":10,"maximized":false,"fullscreen":false}'
assert_eq "invalid window did not modify store" "$(sha "$PFILE")" "$hash_before"
# stored window bounds:null is refused (Node rejects explicit null bounds)
printf '{"schema":"trich-profile-store/v1","scope":"profile","profile":"Main","meta":{"schema_version":"1","profile_name":"Main"},"opt":{},"state":{},"window":{"width":640,"height":480,"maximized":false,"fullscreen":false,"bounds":null}}' >"$PFILE"
chmod 600 "$PFILE"
expect_exit 1 "null window bounds refused" cli get opt core.fontSize
cp "$TMP/profile-valid.json" "$PFILE"
chmod 600 "$PFILE"
expect_ok "restored store after null bounds" cli get opt core.fontSize
# permissions, symlink, directory refusals
chmod 666 "$PFILE"
expect_exit 1 "writable profile store refused" cli get opt core.fontSize
chmod 600 "$PFILE"
TARGET="$TMP/store-target"
printf 'untouched' >"$TARGET"
chmod 600 "$TARGET"
SYMDIR="$TMP/sym-store"
mkdir -p "$SYMDIR"
chmod 700 "$SYMDIR"
mv "$PFILE" "$TMP/store-moved.json"
ln -s "$TARGET" "$PFILE"
expect_exit 1 "symlink profile store refused" cli get opt core.fontSize
assert_eq "symlink store target untouched" "$(cat "$TARGET")" "untouched"
rm -f "$PFILE"
mv "$TMP/store-moved.json" "$PFILE"
chmod 600 "$PFILE"
DIRSTORE="$TMP/dir-store"
mkdir -p "$DIRSTORE/profile.json"
chmod 700 "$DIRSTORE" "$DIRSTORE/profile.json"
expect_exit 1 "directory profile store refused" cli --profile-dir "$DIRSTORE" path
# stale lock and symlink lock
printf '2147483647\n' >"$PFILE.lock"
chmod 600 "$PFILE.lock"
expect_ok "stale lock broken by writer" cli set opt stale.ok true
[ ! -e "$PFILE.lock" ] || fail "stale lock not cleaned"
printf 'lock-target' >"$TARGET.lock"
chmod 600 "$TARGET.lock"
ln -s "$TARGET.lock" "$PFILE.lock"
expect_exit 1 "symlink lock refused" cli set opt lock.bad true
assert_eq "symlink lock target untouched" "$(cat "$TARGET.lock")" 'lock-target'
rm -f "$PFILE.lock"
rm -f "$TARGET.lock"
pass "JSON store schema/zero-write reads/bounds/security/lock"

# ---------------------------------------------------------------------------
# global store path/no-create/legacy detection
# ---------------------------------------------------------------------------
GX="$TMP/gxdg"
gcli() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GX" "$BIN" "$@"
}
GJSON="$GX/trich/global.json"
expect_ok "global path absent" gcli --global path
assert_eq "global path points to json" "$(cat "$LAST_OUT")" "$GJSON"
[ ! -e "$GX/trich" ] || fail "global path created dir"
expect_ok "global list absent" gcli --global list opt --json
assert_contains "global absent empty" "$LAST_OUT" '"values":{}'
[ ! -e "$GX/trich" ] || fail "global read created dir"
expect_ok "global set creates" gcli --global opt set core.fontSize 16
[ -f "$GJSON" ] || fail "global.json missing"
assert_eq "global dir mode" "$(stat -c '%a' "$GX/trich")" "700"
assert_eq "global file mode" "$(stat -c '%a' "$GJSON")" "600"
[ ! -e "$GX/trich/global.db" ] || fail "legacy global.db created"
expect_ok "global get" gcli --global opt get core.fontSize
assert_eq "global get value" "$(cat "$LAST_OUT")" "16"
GJSON="$GJSON" node --input-type=module <<'NODE' || fail "global JSON schema"
import Fs from 'node:fs'
const d = JSON.parse(Fs.readFileSync(process.env.GJSON, 'utf8'))
if (d.schema !== 'trich-profile-store/v1' || d.scope !== 'global' || d.meta.scope !== 'global') process.exit(1)
if (d.meta.schema_version !== '1' || d.opt['core.fontSize'] !== 16) process.exit(2)
if (Object.hasOwn(d, 'profile') || Object.hasOwn(d, 'state') || Object.hasOwn(d, 'window')) process.exit(3)
NODE
# legacy global.db is detected, never silently ignored or overwritten
GLEGACY="$TMP/glegacy-xdg"
mkdir -p "$GLEGACY/trich"
chmod 700 "$GLEGACY/trich"
printf 'legacy sqlite placeholder' >"$GLEGACY/trich/global.db"
chmod 600 "$GLEGACY/trich/global.db"
expect_exit 1 "legacy global requires migration" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GLEGACY" "$BIN" --global opt get core.fontSize
assert_contains "legacy global migration hint" "$LAST_ERR" 'migrate'
expect_ok "config legacy global warns" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GLEGACY" "$CONFIG_BIN" --profile-dir "$P" --no-write --json
assert_contains "legacy global warning code" "$LAST_OUT" 'global_store_invalid'
[ ! -e "$GLEGACY/trich/global.json" ] || fail "legacy global read created global.json"
# legacy profile.db is detected, never shadowed
PL="$TMP/legacy-only"
mkdir -p "$PL"
chmod 700 "$PL"
printf 'legacy sqlite placeholder' >"$PL/profile.db"
chmod 600 "$PL/profile.db"
expect_exit 1 "legacy profile requires migration" cli --profile-dir "$PL" path
assert_contains "legacy profile migration hint" "$LAST_ERR" 'migrate'
[ ! -e "$PL/profile.json" ] || fail "legacy profile open created profile.json"
expect_ok "no-write fresh profile creates nothing" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$TMP/nowrite-xdg" "$CONFIG_BIN" --no-write --json
[ ! -e "$TMP/nowrite-xdg" ] || fail "--no-write created profile/global stores"
# unsafe global parent directories are refused like Node requires, without
# reading values, modifying/tightening the dir, or creating lock/temp files.
GDIR_SECRET='GLOBAL_DIR_SECRET_SENTINEL_094'
GLOOSE_X="$TMP/gloose-xdg"
GLOOSE_DIR="$GLOOSE_X/trich"
mkdir -p "$GLOOSE_DIR"
chmod 700 "$GLOOSE_DIR"
printf '{"schema":"trich-profile-store/v1","scope":"global","meta":{"schema_version":"1","scope":"global"},"opt":{"test.secret":"%s"}}' "$GDIR_SECRET" >"$GLOOSE_DIR/global.json"
chmod 600 "$GLOOSE_DIR/global.json"
GLOOSE_HASH=$(sha "$GLOOSE_DIR/global.json")
chmod 755 "$GLOOSE_DIR"
expect_exit 1 "0755 global dir refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GLOOSE_X" "$BIN" --global opt get test.secret
assert_contains "0755 global dir warning" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "0755 global dir stderr no value leak" "$LAST_ERR" "$GDIR_SECRET"
assert_not_contains "0755 global dir stdout no value leak" "$LAST_OUT" "$GDIR_SECRET"
assert_eq "0755 global dir not tightened" "$(stat -c '%a' "$GLOOSE_DIR")" "755"
assert_eq "0755 global file unchanged" "$(sha "$GLOOSE_DIR/global.json")" "$GLOOSE_HASH"
expect_ok "config warns on 0755 global dir" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GLOOSE_X" "$CONFIG_BIN" --profile-dir "$P" --no-write --json
assert_contains "0755 global config warning" "$LAST_OUT" 'global_store_invalid'
chmod 777 "$GLOOSE_DIR"
expect_exit 1 "0777 global dir refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GLOOSE_X" "$BIN" --global opt get test.secret
assert_contains "0777 global dir warning" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "0777 global dir no value leak" "$LAST_ERR" "$GDIR_SECRET"
assert_eq "0777 global dir not tightened" "$(stat -c '%a' "$GLOOSE_DIR")" "777"
assert_eq "0777 global file unchanged" "$(sha "$GLOOSE_DIR/global.json")" "$GLOOSE_HASH"
chmod 700 "$GLOOSE_DIR"
expect_ok "restored 0700 global dir reads" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GLOOSE_X" "$BIN" --global opt get test.secret
assert_contains "restored global value" "$LAST_OUT" "$GDIR_SECRET"
[ ! -e "$GLOOSE_DIR/global.json.lock" ] || fail "global read left lock file"

GSYM_SECRET='GLOBAL_SYMLINK_SECRET_SENTINEL_094'
GSYM_X="$TMP/gsym-xdg"
GSYM_TARGET="$TMP/gsym-target"
mkdir -p "$GSYM_TARGET" "$GSYM_X"
chmod 700 "$GSYM_TARGET"
printf '{"schema":"trich-profile-store/v1","scope":"global","meta":{"schema_version":"1","scope":"global"},"opt":{"test.secret":"%s"}}' "$GSYM_SECRET" >"$GSYM_TARGET/global.json"
chmod 600 "$GSYM_TARGET/global.json"
GSYM_HASH=$(sha "$GSYM_TARGET/global.json")
ln -s "$GSYM_TARGET" "$GSYM_X/trich"
expect_exit 1 "symlink global dir refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GSYM_X" "$BIN" --global opt get test.secret
assert_contains "symlink global dir warning" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "symlink global dir stderr no value leak" "$LAST_ERR" "$GSYM_SECRET"
assert_not_contains "symlink global dir stdout no value leak" "$LAST_OUT" "$GSYM_SECRET"
assert_eq "symlink global target dir unchanged" "$(stat -c '%a' "$GSYM_TARGET")" "700"
assert_eq "symlink global target file unchanged" "$(sha "$GSYM_TARGET/global.json")" "$GSYM_HASH"
[ -L "$GSYM_X/trich" ] || fail "global dir symlink replaced"
[ ! -e "$GSYM_TARGET/global.json.lock" ] || fail "symlink global read left lock file"

GEMPTY_X="$TMP/gempty-xdg"
GEMPTY_DIR="$GEMPTY_X/trich"
mkdir -p "$GEMPTY_DIR"
chmod 755 "$GEMPTY_DIR"
expect_exit 1 "empty 0755 global dir refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GEMPTY_X" "$BIN" --global opt get core.fontSize
assert_contains "empty 0755 global dir warning" "$LAST_ERR" 'global_store_invalid'
assert_eq "empty 0755 global dir unchanged" "$(stat -c '%a' "$GEMPTY_DIR")" "755"
[ -z "$(ls -A "$GEMPTY_DIR")" ] || fail "empty unsafe global dir gained entries"

GBADLEG_X="$TMP/gbadleg-xdg"
GBADLEG_DIR="$GBADLEG_X/trich"
mkdir -p "$GBADLEG_DIR"
chmod 700 "$GBADLEG_DIR"
printf 'legacy sqlite placeholder' >"$GBADLEG_DIR/global.db"
chmod 600 "$GBADLEG_DIR/global.db"
GBADLEG_HASH=$(sha "$GBADLEG_DIR/global.db")
chmod 755 "$GBADLEG_DIR"
expect_exit 1 "0755 legacy global dir refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$H" XDG_CONFIG_HOME="$GBADLEG_X" "$BIN" --global opt get core.fontSize
assert_contains "0755 legacy global dir warning" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "0755 legacy global dir no migration bypass" "$LAST_ERR" 'migrate'
assert_eq "0755 legacy global dir not tightened" "$(stat -c '%a' "$GBADLEG_DIR")" "755"
assert_eq "0755 legacy global db unchanged" "$(sha "$GBADLEG_DIR/global.db")" "$GBADLEG_HASH"
[ ! -e "$GBADLEG_DIR/global.json" ] || fail "unsafe legacy global read created global.json"
pass "global store schema/no-create/legacy/dir-safety"

# ---------------------------------------------------------------------------
# concurrent writers: lock file serializes read-modify-write cycles
# ---------------------------------------------------------------------------
CONC="$TMP/conc"
PIDS=""
for worker in 1 2 3 4; do
  (
    i=1
    while [ "$i" -le 6 ]; do
      "$BIN" --profile-dir "$CONC" set opt "k${worker}_${i}" "$i" >/dev/null || exit 1
      "$BIN" --profile-dir "$CONC" get opt "k${worker}_${i}" >/dev/null || exit 1
      i=$((i + 1))
    done
  ) &
  PIDS="$PIDS $!"
done
for pid in $PIDS; do
  wait "$pid" || fail "concurrent writer failed"
done
expect_ok "concurrent list" "$BIN" --profile-dir "$CONC" list opt --json
CONC_JSON="$LAST_OUT" node --input-type=module <<'NODE' || fail "concurrent keys missing/lost"
import Fs from 'node:fs'
const d = JSON.parse(Fs.readFileSync(process.env.CONC_JSON, 'utf8'))
if (Object.keys(d.values).length !== 24) process.exit(1)
for (let w = 1; w <= 4; w++)
  for (let i = 1; i <= 6; i++)
    if (d.values['k' + w + '_' + i] !== i) process.exit(2)
NODE
[ ! -e "$CONC/profile.json.lock" ] || fail "concurrent writers left lock"
if find "$CONC" -name '.profile.json.tmp-*' | grep -q .; then
  fail "concurrent writers left temp files"
fi
pass "concurrent process writers (24 writes, no lost updates)"

# ---------------------------------------------------------------------------
# legacy SQLite fixture -> lossless migration (options/state/window/meta/
# mounts/global/extra tables+columns), idempotent, backup, CLI integration.
# All migrate assertions run with Node absent from PATH and a bogus
# TRICH_PROFILE_NODE_CLI to prove the native Go/cgo migration path.
# ---------------------------------------------------------------------------
MIG_H="$TMP/mig-home"
MIG_X="$TMP/mig-xdg"
MIG_PROF="$MIG_X/trich/profile/Main"
MIG_WORK="$MIG_X/trich/profile/Work"
MIG_GNATIVE="$MIG_X/trich"
mkdir -p "$MIG_H" "$MIG_PROF" "$MIG_WORK" "$MIG_GNATIVE"
chmod 700 "$MIG_X" "$MIG_PROF" "$MIG_WORK" "$MIG_GNATIVE"
MIG_SECRET='MIG_OPT_SECRET_SENTINEL_7d3e'
export MIG_SECRET
node --input-type=module - "$MIG_PROF/profile.db" "$MIG_WORK/profile.db" "$MIG_GNATIVE/global.db" <<'NODE'
import { DatabaseSync } from 'node:sqlite'
const secret = process.env.MIG_SECRET
function seedProfile(path, name) {
  const db = new DatabaseSync(path)
  db.exec(`
    CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
    CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL, extra TEXT);
    CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL);
    CREATE TABLE window (id INTEGER PRIMARY KEY CHECK (id = 1), width INTEGER NOT NULL, height INTEGER NOT NULL, maximized INTEGER NOT NULL, fullscreen INTEGER NOT NULL, bounds TEXT);
    CREATE TABLE urls (id INTEGER PRIMARY KEY, url TEXT NOT NULL UNIQUE, title TEXT);
    CREATE TABLE visits (id INTEGER PRIMARY KEY, url_id INTEGER NOT NULL, visited_at INTEGER NOT NULL);
    CREATE TABLE prompts (id INTEGER PRIMARY KEY, text TEXT NOT NULL, created_at INTEGER NOT NULL);
    CREATE TABLE hidden_notes (id INTEGER PRIMARY KEY, note TEXT);
  `)
  const meta = db.prepare('INSERT INTO meta(key,value) VALUES (?,?)')
  meta.run('schema_version', '1')
  meta.run('profile_name', name)
  meta.run('custom_meta', 'keep-me')
  meta.run('hidden_meta', 'hidden-value')
  const opt = db.prepare('INSERT INTO opt(key,value,extra) VALUES (?,?,?)')
  opt.run('core.fontSize', name === 'Main' ? '18' : '21', 'extra-col-' + name)
  opt.run('code.mounts.extra', '[{"path":"~/src","value":0},{"path":"/mnt/ro","ro":1}]', 'extra-mounts')
  opt.run('nested.option', '{"z":1,"a":[true,null,"x"]}', null)
  opt.run('auth.secret', JSON.stringify(secret), 'secret-extra')
  opt.run('core.theme.mode', '"light"', null)
  const state = db.prepare('INSERT INTO state(key,value) VALUES (?,?)')
  state.run('trich-profile-config/v1', JSON.stringify({
    commands: [ { name: 'go dot', kind: 'go', resolved_path: '/tmp' } ],
    bindings: [ { key: 'C-c b', command: 'goto line' } ],
    places: [ { name: 'Mark', path: '~/', resolved_path: '/tmp' } ],
    roots: [ '/tmp' ]
  }))
  state.run('selection', '{"line":4,"col":2}')
  db.prepare('INSERT INTO window(id,width,height,maximized,fullscreen,bounds) VALUES (1,1280,800,1,0,?)')
    .run('{"x":-10,"y":20,"width":1280,"height":800}')
  db.prepare('INSERT INTO urls(id,url,title) VALUES (1,?,?)').run('https://example.invalid/x', 'Example')
  db.prepare('INSERT INTO visits(id,url_id,visited_at) VALUES (1,1,123456)')
  db.prepare('INSERT INTO prompts(id,text,created_at) VALUES (1,?,987654)').run('hello prompt')
  db.prepare('INSERT INTO hidden_notes(id,note) VALUES (1,?)').run('hidden table data')
  db.close()
}
function seedGlobal(path) {
  const db = new DatabaseSync(path)
  db.exec(`
    CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
    CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL);
    CREATE TABLE hidden_global (id INTEGER PRIMARY KEY, data TEXT);
  `)
  db.prepare('INSERT INTO meta(key,value) VALUES (?,?)').run('schema_version', '1')
  db.prepare('INSERT INTO meta(key,value) VALUES (?,?)').run('scope', 'global')
  db.prepare('INSERT INTO opt(key,value) VALUES (?,?)').run('core.fontSize', '17')
  db.prepare('INSERT INTO opt(key,value) VALUES (?,?)').run('global.only', '{"from":"global"}')
  db.prepare('INSERT INTO opt(key,value) VALUES (?,?)').run('auth.secret', JSON.stringify(JSON.parse(process.env.MIG_SECRET ? JSON.stringify(process.env.MIG_SECRET) : '""')))
  db.prepare('INSERT INTO hidden_global(id,data) VALUES (1,?)').run('global-hidden')
  db.close()
}
seedProfile(process.argv[2], 'Main')
seedProfile(process.argv[3], 'Work')
seedGlobal(process.argv[4])
NODE
chmod 600 "$MIG_PROF/profile.db" "$MIG_WORK/profile.db" "$MIG_GNATIVE/global.db"
# Snapshot legacy data through node:sqlite for before/after lossless compare.
node --input-type=module - "$MIG_PROF/profile.db" "$MIG_WORK/profile.db" "$MIG_GNATIVE/global.db" "$TMP/legacy-snapshot.json" <<'NODE'
import Fs from 'node:fs'
import { DatabaseSync } from 'node:sqlite'
function snapProfile(path) {
  const db = new DatabaseSync(path, { readOnly: true })
  const meta = Object.fromEntries(db.prepare('SELECT key,value FROM meta').all().map(r => [ r.key, r.value ]))
  const opt = Object.fromEntries(db.prepare('SELECT key,value FROM opt ORDER BY key').all().map(r => [ r.key, JSON.parse(r.value) ]))
  const state = Object.fromEntries(db.prepare('SELECT key,value FROM state ORDER BY key').all().map(r => [ r.key, JSON.parse(r.value) ]))
  const w = db.prepare('SELECT width,height,maximized,fullscreen,bounds FROM window WHERE id=1').get()
  const window = w ? { width: w.width, height: w.height, maximized: w.maximized === 1, fullscreen: w.fullscreen === 1, bounds: JSON.parse(w.bounds) } : null
  const tables = {}
  for (const name of [ 'urls', 'visits', 'prompts', 'hidden_notes' ])
    tables[name] = db.prepare('SELECT * FROM ' + name).all()
  db.close()
  return { meta, opt, state, window, tables }
}
function snapGlobal(path) {
  const db = new DatabaseSync(path, { readOnly: true })
  const meta = Object.fromEntries(db.prepare('SELECT key,value FROM meta').all().map(r => [ r.key, r.value ]))
  const opt = Object.fromEntries(db.prepare('SELECT key,value FROM opt ORDER BY key').all().map(r => [ r.key, JSON.parse(r.value) ]))
  const hidden = db.prepare('SELECT * FROM hidden_global').all()
  db.close()
  return { meta, opt, hidden }
}
Fs.writeFileSync(process.argv[5], JSON.stringify({
  main: snapProfile(process.argv[2]),
  work: snapProfile(process.argv[3]),
  global: snapGlobal(process.argv[4])
}))
NODE
MAIN_HASH=$(sha "$MIG_PROF/profile.db")
expect_exit 0 "migrate one profile" no_node_env HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$BIN" --profile Main --profile-dir "$MIG_PROF" migrate --json
cp "$LAST_OUT" "$TMP/mig-main.json"
assert_not_contains "migration output no opt secret" "$TMP/mig-main.json" "$MIG_SECRET"
[ -f "$MIG_PROF/profile.json" ] || fail "migrated profile.json missing"
[ ! -e "$MIG_PROF/profile.db" ] || fail "legacy profile.db still active after migration"
[ -f "$MIG_PROF/profile.db.bak" ] || fail "legacy backup missing"
assert_eq "backup preserves legacy bytes" "$(sha "$MIG_PROF/profile.db.bak")" "$MAIN_HASH"
assert_eq "migrated profile json mode" "$(stat -c '%a' "$MIG_PROF/profile.json")" "600"
[ ! -e "$MIG_PROF/profile.json.lock" ] || fail "migration left lock file"
MIG_JSON_OUT="$TMP/mig-main.json" node --input-type=module <<'NODE' || fail "migrate json result schema"
import Fs from 'node:fs'
const d = JSON.parse(Fs.readFileSync(process.env.MIG_JSON_OUT, 'utf8'))
const r = d.results[0]
if (d.ok !== true || r.status !== 'migrated' || r.profile !== 'Main' || r.scope !== 'profile') process.exit(1)
if (!r.path.endsWith('/profile.json') || !r.backup.endsWith('/profile.db.bak')) process.exit(2)
if (r.counts.opt !== 5 || r.counts.state !== 2 || r.counts.window !== true) process.exit(3)
NODE
EXPECT_JSON="$MIG_PROF/profile.json" SNAP="$TMP/legacy-snapshot.json" node --input-type=module <<'NODE' || fail "migration lossless contract"
import Fs from 'node:fs'
import Assert from 'node:assert/strict'
const doc = JSON.parse(Fs.readFileSync(process.env.EXPECT_JSON, 'utf8'))
const snap = JSON.parse(Fs.readFileSync(process.env.SNAP, 'utf8')).main
Assert.equal(doc.schema, 'trich-profile-store/v1')
Assert.equal(doc.scope, 'profile')
Assert.equal(doc.profile, 'Main')
for (const [k, v] of Object.entries(snap.meta)) Assert.equal(doc.meta[k], v, 'meta ' + k)
Assert.equal(doc.meta.profile_name, 'Main')
Assert.equal(doc.meta.schema_version, '1')
Assert.deepEqual(doc.opt, snap.opt)
Assert.deepEqual(doc.state, snap.state)
Assert.deepEqual(doc.window, snap.window)
// Mounts/zoom/state preserved values
Assert.deepEqual(doc.opt['code.mounts.extra'], [ { path: '~/src', value: 0 }, { path: '/mnt/ro', ro: 1 } ])
Assert.equal(doc.opt['core.fontSize'], 18)
Assert.deepEqual(doc.state['trich-profile-config/v1'].commands[0], { name: 'go dot', kind: 'go', resolved_path: '/tmp' })
// Extra SQLite tables and extra core columns are preserved, not dropped.
const tables = doc.legacy.tables
Assert.deepEqual(tables.urls.rows, snap.tables.urls)
Assert.deepEqual(tables.visits.rows, snap.tables.visits)
Assert.deepEqual(tables.prompts.rows, snap.tables.prompts)
Assert.deepEqual(tables.hidden_notes.rows, snap.tables.hidden_notes)
Assert.ok(doc.legacy.core_extra.opt, 'extra opt columns preserved')
Assert.ok(doc.legacy.core_extra.opt.rows.some(r => r.extra === 'extra-col-Main'))
NODE
# CLI sees migrated values/window/state/options and merge config.
mcli() {
  no_node_env HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$BIN" "$@"
}
expect_ok "migrated profile opt get" mcli --profile Main opt get core.fontSize
assert_eq "migrated fontSize" "$(cat "$LAST_OUT")" "18"
expect_ok "migrated profile opt mounts" mcli --profile Main opt get code.mounts.extra
assert_eq "migrated mounts" "$(cat "$LAST_OUT")" '[{"path":"~/src","value":0},{"path":"/mnt/ro","ro":1}]'
expect_ok "migrated window" mcli --profile Main window --json
MIG_WIN="$LAST_OUT" node --input-type=module <<'NODE' || fail "migrated window via cli"
import Fs from 'node:fs'
const w = JSON.parse(Fs.readFileSync(process.env.MIG_WIN, 'utf8')).window
if (!w || w.width !== 1280 || w.height !== 800 || !w.maximized || w.fullscreen) process.exit(1)
if (!w.bounds || w.bounds.x !== -10 || w.bounds.y !== 20) process.exit(2)
NODE
# Idempotent rerun (valid JSON untouched, backup intact)
MIG_HASH=$(sha "$MIG_PROF/profile.json")
MIG_MTIME=$(stat -c '%Y' "$MIG_PROF/profile.json")
sleep 1
expect_exit 0 "migrate rerun idempotent" no_node_env HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$BIN" --profile Main --profile-dir "$MIG_PROF" migrate --json
assert_contains "rerun reports already_migrated" "$LAST_OUT" '"status":"already_migrated"'
assert_eq "rerun did not rewrite profile.json" "$(sha "$MIG_PROF/profile.json")" "$MIG_HASH"
assert_eq "rerun did not touch profile.json mtime" "$(stat -c '%Y' "$MIG_PROF/profile.json")" "$MIG_MTIME"
[ -f "$MIG_PROF/profile.db.bak" ] || fail "rerun removed backup"
# Migrate global and all remaining (Work)
expect_exit 0 "migrate global" no_node_env HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$BIN" --global migrate --json
assert_contains "global migration status" "$LAST_OUT" '"status":"migrated"'
[ -f "$MIG_GNATIVE/global.json" ] || fail "global.json missing"
[ -f "$MIG_GNATIVE/global.db.bak" ] || fail "global.db.bak missing"
assert_eq "global json mode" "$(stat -c '%a' "$MIG_GNATIVE/global.json")" "600"
GLOBAL_JSON="$MIG_GNATIVE/global.json" SNAP="$TMP/legacy-snapshot.json" node --input-type=module <<'NODE' || fail "global migration lossless"
import Fs from 'node:fs'
import Assert from 'node:assert/strict'
const doc = JSON.parse(Fs.readFileSync(process.env.GLOBAL_JSON, 'utf8'))
const snap = JSON.parse(Fs.readFileSync(process.env.SNAP, 'utf8')).global
Assert.equal(doc.schema, 'trich-profile-store/v1')
Assert.equal(doc.scope, 'global')
for (const [k, v] of Object.entries(snap.meta)) Assert.equal(doc.meta[k], v)
Assert.deepEqual(doc.opt, snap.opt)
Assert.deepEqual(doc.legacy.tables.hidden_global.rows, snap.hidden)
NODE
G_HASH=$(sha "$MIG_GNATIVE/global.json")
expect_exit 0 "global migrate rerun" no_node_env HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$BIN" migrate --global --json
assert_contains "global rerun already migrated" "$LAST_OUT" '"status":"already_migrated"'
assert_eq "global rerun untouched" "$(sha "$MIG_GNATIVE/global.json")" "$G_HASH"
expect_exit 0 "migrate all" no_node_env HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$BIN" migrate --json
assert_contains "migrate all work migrated" "$LAST_OUT" '"profile":"Work"'
assert_contains "migrate all main already" "$LAST_OUT" '"status":"already_migrated"'
[ -f "$MIG_WORK/profile.json" ] || fail "Work profile not migrated"
[ -f "$MIG_WORK/profile.db.bak" ] || fail "Work backup missing"
# Effective merged config: global < profile < defaults. Migrated legacy init
# state is preserved in the JSON store, but not applied without init.json.
expect_ok "config merged after migration" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$CONFIG_BIN" --profile Main --no-write --json
MIG_CFG="$LAST_OUT" MIG_SECRET="$MIG_SECRET" node --input-type=module <<'NODE' || fail "merged config after migration"
import Fs from 'node:fs'
const d = JSON.parse(Fs.readFileSync(process.env.MIG_CFG, 'utf8'))
if (d.options['core.fontSize'] !== 18) process.exit(1)
if (d.options['global.only'].from !== 'global') process.exit(2)
if (d.options['core.theme.mode'] !== 'light') process.exit(3)
if (d.options['code.mounts.extra'][0].path !== '~/src') process.exit(4)
if (d.commands.length !== 0) process.exit(5)
if (!d.warnings.some(w => w.code === 'init_missing')) process.exit(11)
if (d.option_meta['core.fontSize'].layers.global !== 17 || d.option_meta['core.fontSize'].layers.profile !== 18) process.exit(6)
if (d.option_meta['global.only'].source !== 'global' || d.option_meta['global.only'].shadowed !== false) process.exit(7)
if (JSON.stringify(d.option_meta).includes(process.env.MIG_SECRET)) process.exit(8)
if (!d.option_meta['auth.secret'] || d.option_meta['auth.secret'].sensitive !== true) process.exit(9)
const layers = d.option_meta['auth.secret'].layers
if (layers.profile !== true || layers.global !== true) process.exit(10)
NODE
# no-write and write launch keep migrated JSON valid / zero-write steady-state
CFG_HASH=$(sha "$MIG_PROF/profile.json")
expect_ok "post-migration no-write" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MIG_H" XDG_CONFIG_HOME="$MIG_X" "$CONFIG_BIN" --profile Main --no-write --json
assert_eq "post-migration no-write zero writes" "$(sha "$MIG_PROF/profile.json")" "$CFG_HASH"
# migrate on fresh empty tree creates nothing
EMPTY_X="$TMP/empty-xdg"
expect_exit 0 "migrate empty tree" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MIG_H" XDG_CONFIG_HOME="$EMPTY_X" "$BIN" migrate --json
[ ! -e "$EMPTY_X" ] || fail "migrate empty tree created state"
pass "lossless idempotent migration (profile/global, backup, extra tables/columns, CLI/config parity)"

# ---------------------------------------------------------------------------
# migration safe failures: corrupt/wrong-schema/mismatched/busy/symlink/mode/
# unsafe dir/backup conflict/existing corrupt json
# ---------------------------------------------------------------------------
seed_bad_profile() {
  dir=$1
  mode=${2:-good}
  mkdir -p "$dir"
  chmod 700 "$dir"
  node --input-type=module - "$dir/profile.db" "$mode" <<'NODE'
import { DatabaseSync } from 'node:sqlite'
const [ path, mode ] = process.argv.slice(2)
const db = new DatabaseSync(path)
db.exec('CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE window (id INTEGER PRIMARY KEY, width INTEGER NOT NULL, height INTEGER NOT NULL, maximized INTEGER NOT NULL, fullscreen INTEGER NOT NULL, bounds TEXT);')
db.prepare('INSERT INTO meta VALUES (?,?)').run('schema_version', mode === 'version' ? '2' : '1')
db.prepare('INSERT INTO meta VALUES (?,?)').run('profile_name', mode === 'name' ? 'Other' : 'Main')
db.prepare('INSERT INTO opt VALUES (?,?)').run('keep', mode === 'json' ? '{bad' : '1')
db.close()
NODE
  chmod 600 "$dir/profile.db"
}
BAD="$TMP/bad-corrupt"
mkdir -p "$BAD"
chmod 700 "$BAD"
printf 'corrupt legacy db without sqlite header SECRET_BAD_1' >"$BAD/profile.db"
chmod 600 "$BAD/profile.db"
BAD_HASH=$(sha "$BAD/profile.db")
expect_exit 1 "corrupt legacy refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$BAD" migrate
assert_not_contains "corrupt legacy no content leak" "$LAST_ERR" 'SECRET_BAD_1'
[ ! -e "$BAD/profile.json" ] || fail "corrupt legacy created json"
assert_eq "corrupt legacy db unchanged" "$(sha "$BAD/profile.db")" "$BAD_HASH"

for kind in version name json; do
  d="$TMP/bad-$kind"
  seed_bad_profile "$d" "$kind"
  expect_exit 1 "legacy $kind refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$d" migrate
  [ ! -e "$d/profile.json" ] || fail "legacy $kind refusal created json"
  [ -f "$d/profile.db" ] || fail "legacy $kind refusal removed db"
done

BUSY="$TMP/bad-busy"
seed_bad_profile "$BUSY"
: >"$BUSY/profile.db-wal"
chmod 600 "$BUSY/profile.db-wal"
expect_exit 1 "legacy busy sidecar refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$BUSY" migrate
[ ! -e "$BUSY/profile.json" ] || fail "busy legacy created json"
[ -f "$BUSY/profile.db" ] || fail "busy legacy removed db"

SYM="$TMP/bad-sym"
mkdir -p "$SYM"
chmod 700 "$SYM"
REAL="$TMP/bad-sym-real.db"
seed_bad_profile "$TMP/bad-sym-src"
mv "$TMP/bad-sym-src/profile.db" "$REAL"
chmod 600 "$REAL"
ln -s "$REAL" "$SYM/profile.db"
REAL_BEFORE=$(cat "$REAL" | sha256sum | cut -d' ' -f1)
expect_exit 1 "legacy symlink db refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$SYM" migrate
assert_contains "legacy symlink error" "$LAST_ERR" 'symlink'
[ ! -e "$SYM/profile.json" ] || fail "symlink legacy created json"
[ -L "$SYM/profile.db" ] || fail "symlink legacy removed link"

MODE="$TMP/bad-mode"
seed_bad_profile "$MODE"
chmod 666 "$MODE/profile.db"
expect_exit 1 "legacy writable db refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$MODE" migrate
assert_contains "legacy mode error" "$LAST_ERR" 'writable'
[ ! -e "$MODE/profile.json" ] || fail "writable legacy created json"

UNSAFE="$TMP/bad-dir"
seed_bad_profile "$UNSAFE"
chmod 777 "$UNSAFE"
expect_exit 1 "legacy unsafe dir refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$UNSAFE" migrate
[ ! -e "$UNSAFE/profile.json" ] || fail "unsafe dir legacy created json"
chmod 700 "$UNSAFE"

BACKUP="$TMP/bad-backup"
seed_bad_profile "$BACKUP"
printf 'existing backup' >"$BACKUP/profile.db.bak"
chmod 600 "$BACKUP/profile.db.bak"
expect_exit 1 "existing backup refused" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$BACKUP" migrate
[ ! -e "$BACKUP/profile.json" ] || fail "backup conflict created json"
assert_eq "existing backup preserved" "$(cat "$BACKUP/profile.db.bak")" 'existing backup'

EXIST="$TMP/bad-existing"
seed_bad_profile "$EXIST"
printf '{bad existing json' >"$EXIST/profile.json"
chmod 600 "$EXIST/profile.json"
expect_exit 1 "existing corrupt json blocks migration" no_node_env HOME="$H" XDG_CONFIG_HOME="$X" "$BIN" --profile-dir "$EXIST" migrate
assert_eq "existing corrupt json preserved" "$(cat "$EXIST/profile.json")" '{bad existing json'
[ -f "$EXIST/profile.db" ] || fail "corrupt json migration removed legacy db"
pass "migration safe failures (corrupt/schema/name/json/busy/symlink/mode/dir/backup/existing)"

# ---------------------------------------------------------------------------
# cross-language: Node writes -> Go stdlib-only (CGO_ENABLED=1 GOPROXY=off)
# reads/updates -> Node reads; Go unit tests cover missing/corrupt/permission/
# symlink/large-value/concurrency cases.
# ---------------------------------------------------------------------------
XL="$TMP/cross-profile"
expect_ok "cross seed opt" "$BIN" --profile Main --profile-dir "$XL" set --string opt node.seeded hello
expect_ok "cross seed window" "$BIN" --profile Main --profile-dir "$XL" window set '{"width":1024,"height":768,"maximized":true,"fullscreen":false}'
(
  cd "$LOGIC_GO"
  env TRICH_GO_STORE_CHECK_DIR="$XL" TRICH_GO_STORE_CHECK_PROFILE=Main \
    GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 \
    "$GO" test -count=1 -run '^TestProfileStoreCrossLanguage$' .
) || fail "Go cross-language read/write failed"
expect_ok "node reads Go opt" "$BIN" --profile Main --profile-dir "$XL" get opt go.wrote
XL_OUT="$LAST_OUT" node --input-type=module <<'NODE' || fail "Go-written opt value mismatch"
import Fs from 'node:fs'
const v = JSON.parse(Fs.readFileSync(process.env.XL_OUT, 'utf8'))
if (v.ok !== true || JSON.stringify(v.items) !== '["a","b"]') process.exit(1)
NODE
expect_ok "node reads Go number" "$BIN" --profile Main --profile-dir "$XL" get opt go.number
assert_eq "Go-written number" "$(cat "$LAST_OUT")" "42"
expect_ok "node reads Go state" "$BIN" --profile Main --profile-dir "$XL" get state go.state
assert_contains "Go-written state" "$LAST_OUT" '"from":"go"'
expect_ok "node reads Go window" "$BIN" --profile Main --profile-dir "$XL" window --json
XL_WIN="$LAST_OUT" node --input-type=module <<'NODE' || fail "Go-written window mismatch"
import Fs from 'node:fs'
const w = JSON.parse(Fs.readFileSync(process.env.XL_WIN, 'utf8')).window
if (!w || w.width !== 1280 || w.height !== 800 || w.maximized !== false || w.fullscreen !== true) process.exit(1)
if (!w.bounds || w.bounds.x !== 10 || w.bounds.y !== -20) process.exit(2)
NODE
assert_eq "cross profile json mode" "$(stat -c '%a' "$XL/profile.json")" "600"
(
  cd "$LOGIC_GO"
  GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 "$GO" test -count=1 -run 'TestProfileStoreLifecycle|TestGlobalStoreLifecycle|TestGlobalStoreDirectorySafety|TestProfileStoreSafetyAndBounds|TestProfileStoreStaleLockAndConcurrency' .
) || fail "Go store tests failed"
GOBIN="$TMP/trich-service-build"
(
  cd "$LOGIC_GO"
  GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 "$GO" build -o "$GOBIN" ./cmd/trich-service
) || fail "Go stdlib-only build failed"
[ -x "$GOBIN" ] || fail "Go build output missing"
pass "cross-language Node<->Go store roundtrip + focused Go stdlib-only build/tests"

# ---------------------------------------------------------------------------
# measurements (synthetic temp fixtures; printed only, not provenance)
# ---------------------------------------------------------------------------
MEAS_X="$TMP/measure-xdg"
MEAS_DIR="$TMP/measure-profile"
mkdir -p "$MEAS_DIR"
chmod 700 "$MEAS_DIR"
node --input-type=module - "$MEAS_DIR/profile.json" "$TMP/measure-legacy.db" "$HERE" <<'NODE'
import Fs from 'node:fs'
import { performance } from 'node:perf_hooks'
import { pathToFileURL } from 'node:url'
const [ storeFile, legacyFile, here ] = process.argv.slice(2)
const mod = await import(pathToFileURL(here + '/trich-profile-store.mjs').href)
const n = 200
const opt = {}
for (let i = 0; i < n; i++) opt['perf.opt' + String(i).padStart(4, '0')] = { i, s: 'value-' + i }
const state = { 'trich-profile-config/v1': { commands: Array.from({ length: 22 }, (_, i) => ({ name: 'go ' + i, kind: 'go', resolved_path: '/tmp' })), bindings: Array.from({ length: 9 }, (_, i) => ({ key: 'C-x ' + i, command: 'save' })), places: [], roots: ['/tmp'] } }
const doc = { schema: 'trich-profile-store/v1', scope: 'profile', profile: 'Main', meta: { schema_version: '1', profile_name: 'Main' }, opt, state, window: { width: 1280, height: 800, maximized: false, fullscreen: false } }
Fs.writeFileSync(storeFile, mod.serializeStoreDocument(doc, { scope: 'profile', profile: 'Main' }), { mode: 0o600 })
Fs.chmodSync(storeFile, 0o600)
// legacy SQLite fixture with same data
const sqlite = process.getBuiltinModule ? process.getBuiltinModule('node:sqlite') : await import('node:sqlite')
const { DatabaseSync } = sqlite
let db = new DatabaseSync(legacyFile)
db.exec('CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE opt (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE state (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE window (id INTEGER PRIMARY KEY, width INTEGER NOT NULL, height INTEGER NOT NULL, maximized INTEGER NOT NULL, fullscreen INTEGER NOT NULL, bounds TEXT);')
db.prepare('INSERT INTO meta VALUES (?,?)').run('schema_version', '1')
db.prepare('INSERT INTO meta VALUES (?,?)').run('profile_name', 'Main')
const ins = db.prepare('INSERT INTO opt VALUES (?,?)')
for (const k of Object.keys(opt)) ins.run(k, JSON.stringify(opt[k]))
for (const k of Object.keys(state)) db.prepare('INSERT INTO state VALUES (?,?)').run(k, JSON.stringify(state[k]))
db.prepare('INSERT INTO window VALUES (1,1280,800,0,0,NULL)').run()
db.close()
Fs.chmodSync(legacyFile, 0o600)
function median(samples) { samples.sort((a, b) => a - b); return samples[Math.floor(samples.length / 2)] }
const jsonReads = []
for (let i = 0; i < 31; i++) {
  const t = performance.now()
  const d = mod.readStoreDocument(storeFile, 'profile', 'Main')
  if (!d || Object.keys(d.opt).length !== n) throw new Error('json read mismatch')
  jsonReads.push(performance.now() - t)
}
const sqliteReads = []
for (let i = 0; i < 31; i++) {
  const t = performance.now()
  const d = new DatabaseSync(legacyFile, { readOnly: true })
  d.exec('PRAGMA query_only = ON')
  const rows = d.prepare('SELECT key,value FROM opt ORDER BY key').all()
  if (rows.length !== n) throw new Error('sqlite read mismatch')
  d.prepare('SELECT value FROM state WHERE key = ?').get('trich-profile-config/v1')
  d.prepare('SELECT width,height,maximized,fullscreen,bounds FROM window WHERE id=1').get()
  d.prepare('SELECT key,value FROM meta').all()
  d.close()
  sqliteReads.push(performance.now() - t)
}
// write cost: JSON atomic store write+lock vs per-opt SQLite fsync write
const jsonWrites = []
for (let i = 0; i < 11; i++) {
  const t = performance.now()
  mod.mutateStoreDocument(storeFile, 'profile', 'Main', (d) => { d.opt['perf.write'] = i; return { changed: true, doc: d } })
  jsonWrites.push(performance.now() - t)
}
const sqliteWrites = []
db = new DatabaseSync(legacyFile)
db.exec('PRAGMA busy_timeout = 5000')
for (let i = 0; i < 11; i++) {
  const t = performance.now()
  db.exec('BEGIN IMMEDIATE')
  db.prepare('INSERT INTO opt(key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value').run('perf.write', String(i))
  db.exec('COMMIT')
  sqliteWrites.push(performance.now() - t)
}
db.close()
const migrateStart = performance.now()
const { migrateProfileDir } = await import(pathToFileURL(here + '/trich-profile-migrate.mjs').href)
const migDir = Fs.mkdtempSync('/tmp/opencode/mig-measure-')
try {
  Fs.chmodSync(migDir, 0o700)
  Fs.copyFileSync(legacyFile, migDir + '/profile.db')
  Fs.chmodSync(migDir + '/profile.db', 0o600)
  const res = migrateProfileDir(migDir, 'Main')
  if (res.status !== 'migrated') throw new Error('migrate measure failed')
} finally {
  Fs.rmSync(migDir, { recursive: true, force: true })
}
const migrateMs = performance.now() - migrateStart
console.log('measure: ' + JSON.stringify({
  options: n,
  jsonReadMedianMs: +median(jsonReads).toFixed(3),
  sqliteReadMedianMs: +median(sqliteReads).toFixed(3),
  jsonAtomicWriteMedianMs: +median(jsonWrites).toFixed(3),
  sqliteFsyncWriteMedianMs: +median(sqliteWrites).toFixed(3),
  migrationOneTimeMs: +migrateMs.toFixed(3),
  storeBytes: Fs.statSync(storeFile).size
}))
NODE
pass "synthetic store/read-write/migration measurements printed"

echo "check: ALL PASS trich-profile-store"
