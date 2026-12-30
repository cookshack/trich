#!/usr/bin/env bash
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
BIN="$HERE/trich-profile"
MOD="$HERE/trich-profile.mjs"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-profile-check.$$"
LAST_OUT="$TMP/last.out"
LAST_ERR="$TMP/last.err"

cleanup() {
  chmod -R u+rwx "$TMP" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

mkdir -p "$TMP"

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
  if [ "$got" != "$want" ]; then
    fail "$label (got [$got], want [$want])"
  fi
}

assert_contains() {
  label=$1
  file=$2
  needle=$3
  if ! grep -Fq -- "$needle" "$file"; then
    fail "$label"
  fi
}

assert_not_contains() {
  label=$1
  file=$2
  needle=$3
  if grep -Fq -- "$needle" "$file"; then
    fail "$label (leaked [$needle])"
  fi
}

node --check "$MOD"
bash -n "$BIN" "$0"
pass "syntax"

expect_exit 0 "help --help" "$BIN" --help
assert_contains "help usage text" "$LAST_OUT" 'usage: trich-profile'
assert_contains "help mentions profile validation" "$LAST_OUT" '^[A-Z][a-z]+$'
expect_exit 0 "help command" "$BIN" help
expect_exit 0 "help ignores invalid profile" "$BIN" --profile bad --help
expect_exit 2 "no command exits 2" "$BIN"
expect_exit 2 "unknown command exits 2" "$BIN" no-such-command
expect_exit 2 "unknown option exits 2" "$BIN" --no-such-option path
NO_NODE_PATH="$TMP/no-node-path"
mkdir -p "$NO_NODE_PATH"
expect_ok "Go profile CLI runs without node on PATH" env PATH="$NO_NODE_PATH" "$BIN" --help
assert_contains "no-node help usage text" "$LAST_OUT" 'usage: trich-profile'
pass "help and exit codes"

export HOME_DIR="$TMP/home"
export XDG_DIR="$TMP/xdg"
mkdir -p "$HOME_DIR"
unset TRICH_NATIVE_PROFILE_DIR || true

cli_default() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$HOME_DIR" XDG_CONFIG_HOME="$XDG_DIR" "$BIN" "$@"
}

cli_home_only() {
  env -u TRICH_NATIVE_PROFILE_DIR -u XDG_CONFIG_HOME HOME="$HOME_DIR" "$BIN" "$@"
}

DEFAULT_DIR="$XDG_DIR/trich/profile/Main"
expect_ok "default path creates/returns profile dir" cli_default path
assert_eq "default path output" "$(cat "$LAST_OUT")" "$DEFAULT_DIR"
[ -d "$DEFAULT_DIR" ] || fail "profile dir missing"
[ -f "$DEFAULT_DIR/profile.json" ] || fail "profile db missing"
assert_eq "profile dir mode 0700" "$(stat -c '%a' "$DEFAULT_DIR")" "700"
assert_eq "profile dir owner" "$(stat -c '%u' "$DEFAULT_DIR")" "$(id -u)"
assert_eq "db file mode 0600" "$(stat -c '%a' "$DEFAULT_DIR/profile.json")" "600"
assert_eq "db file owner" "$(stat -c '%u' "$DEFAULT_DIR/profile.json")" "$(id -u)"
[ -L "$DEFAULT_DIR" ] && fail "profile dir must not be a symlink"
[ -L "$DEFAULT_DIR/profile.json" ] && fail "profile db must not be a symlink"

expect_ok "path json" cli_default path --json
cp "$LAST_OUT" "$TMP/path1.json"
expect_ok "path json deterministic" cli_default path --json
cmp -s "$TMP/path1.json" "$LAST_OUT" || fail "path json changed between runs"
PROFILE_JSON="$LAST_OUT" PROFILE_DIR="$DEFAULT_DIR" node --input-type=module -e '
import Fs from "node:fs"
const out = Fs.readFileSync(process.env.PROFILE_JSON, "utf8")
const data = JSON.parse(out)
if (data.profile !== "Main" || data.dir !== process.env.PROFILE_DIR ||
    data.db !== process.env.PROFILE_DIR + "/profile.json")
  process.exit(1)
if (out.indexOf("{\"db\":") !== 0)
  process.exit(1)
' || fail "path json schema/order"

expect_ok "home fallback path" cli_home_only path
assert_eq "home fallback output" "$(cat "$LAST_OUT")" "$HOME_DIR/.config/trich/profile/Main"

expect_ok "named profile path" cli_default --profile Work path
assert_eq "named profile output" "$(cat "$LAST_OUT")" "$XDG_DIR/trich/profile/Work"
[ -f "$XDG_DIR/trich/profile/Work/profile.json" ] || fail "named profile db missing"
pass "profile paths and secure modes"

for bad in main MAIN Main1 A aa Main- " Main" Main_ Aaa1; do
  expect_exit 2 "reject invalid profile [$bad]" cli_default --profile "$bad" path
done
expect_exit 2 "reject empty profile" cli_default --profile "" path
expect_exit 2 "reject profile with slash" cli_default --profile Main/Evil path
[ ! -e "$XDG_DIR/trich/profile/main" ] || fail "invalid profile created dir"
pass "profile name validation"

ENVPROF="$TMP/envprof"
ARGPROF="$TMP/argprof"
expect_ok "env profile dir override" env -u XDG_CONFIG_HOME HOME="$HOME_DIR" TRICH_NATIVE_PROFILE_DIR="$ENVPROF" "$BIN" path
assert_eq "env override output" "$(cat "$LAST_OUT")" "$ENVPROF"
[ -f "$ENVPROF/profile.json" ] || fail "env override db missing"
expect_ok "arg overrides env profile dir" env -u XDG_CONFIG_HOME HOME="$HOME_DIR" TRICH_NATIVE_PROFILE_DIR="$ENVPROF" "$BIN" --profile-dir "$ARGPROF" path
assert_eq "arg override output" "$(cat "$LAST_OUT")" "$ARGPROF"
[ -f "$ARGPROF/profile.json" ] || fail "arg override db missing"
assert_eq "arg override dir mode" "$(stat -c '%a' "$ARGPROF")" "700"
assert_eq "arg override db mode" "$(stat -c '%a' "$ARGPROF/profile.json")" "600"
expect_ok "equals form profile-dir" cli_default --profile-dir="$TMP/eqprof" path
assert_eq "equals form output" "$(cat "$LAST_OUT")" "$TMP/eqprof"
pass "profile dir overrides"

P="$XDG_DIR/trich/profile/Main"
DB="$P/profile.json"
expect_ok "set opt string" cli_default set opt theme '"dark"'
assert_eq "set opt output" "$(cat "$LAST_OUT")" "ok"
expect_ok "get opt string" cli_default get opt theme
assert_eq "get opt string output" "$(cat "$LAST_OUT")" '"dark"'
expect_ok "set opt object" cli_default set opt nested '{"b":2,"a":[1,true,null]}'
expect_ok "get opt object canonical" cli_default get opt nested
assert_eq "get opt canonical json" "$(cat "$LAST_OUT")" '{"a":[1,true,null],"b":2}'
expect_ok "set opt negative number" cli_default set opt neg -5
expect_ok "get opt negative number" cli_default get opt neg
assert_eq "negative json value" "$(cat "$LAST_OUT")" '-5'
expect_ok "set opt null" cli_default set opt nothing null
expect_ok "get opt null" cli_default get opt nothing
assert_eq "null json value" "$(cat "$LAST_OUT")" 'null'
expect_ok "set state" cli_default set state mode '"normal"'
expect_ok "get state across process" cli_default get state mode
assert_eq "state value" "$(cat "$LAST_OUT")" '"normal"'
expect_ok "set --string" cli_default set --string opt plain 'hello world'
expect_ok "get --string value" cli_default get opt plain
assert_eq "string value" "$(cat "$LAST_OUT")" '"hello world"'
expect_ok "set --string braces stays string" cli_default --string set opt literal '{bad'
expect_ok "get literal braces" cli_default get opt literal
assert_eq "literal braces value" "$(cat "$LAST_OUT")" '"{bad"'
pass "opt/state set get persistence"

expect_ok "get json envelope" cli_default get --json opt theme
cp "$LAST_OUT" "$TMP/get1.json"
expect_ok "get json deterministic" cli_default get --json opt theme
cmp -s "$TMP/get1.json" "$LAST_OUT" || fail "get --json not deterministic"
GET_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.GET_JSON, "utf8"))
if (data.profile !== "Main" || data.type !== "opt" || data.key !== "theme" || data.value !== "dark")
  process.exit(1)
' || fail "get json schema"

cli_default set opt zkey '"z"' >/dev/null
cli_default set opt akey '"a"' >/dev/null
expect_ok "list opt json" cli_default list opt --json
cp "$LAST_OUT" "$TMP/list1.json"
expect_ok "list opt json deterministic" cli_default list opt --json
cmp -s "$TMP/list1.json" "$LAST_OUT" || fail "list --json not deterministic"
LIST_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.LIST_JSON, "utf8"))
const keys = Object.keys(data.values)
if (data.profile !== "Main" || data.type !== "opt")
  process.exit(1)
if (keys.join(",") !== [...keys].sort().join(","))
  process.exit(1)
if (data.values.akey !== "a" || data.values.zkey !== "z")
  process.exit(1)
' || fail "list json sorted values"
expect_ok "list opt human" cli_default list opt
HUMAN_KEYS=$(awk -F '\t' '{print $1}' "$LAST_OUT")
SORTED_KEYS=$(printf '%s\n' "$HUMAN_KEYS" | LC_ALL=C sort)
assert_eq "list human sorted keys" "$HUMAN_KEYS" "$SORTED_KEYS"
expect_ok "opt alias set" cli_default opt set aliaskey '"alias"'
expect_ok "opt alias get" cli_default opt get aliaskey
assert_eq "opt alias value" "$(cat "$LAST_OUT")" '"alias"'
expect_ok "state alias list" cli_default state list --json
expect_ok "delete key" cli_default delete opt theme
assert_eq "delete output" "$(cat "$LAST_OUT")" "deleted"
expect_exit 1 "get deleted key exits 1" cli_default get opt theme
[ ! -s "$LAST_OUT" ] || fail "missing get must not print stdout"
expect_ok "delete absent idempotent" cli_default delete --json opt theme
DEL_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.DEL_JSON, "utf8"))
if (data.ok !== true || data.deleted !== false || data.key !== "theme")
  process.exit(1)
' || fail "delete absent json"
expect_ok "set keep" cli_default set opt keep '"original"'
expect_exit 2 "malformed json rejected" cli_default set opt keep '{bad'
[ ! -s "$LAST_OUT" ] || fail "malformed set printed stdout"
expect_ok "existing value survives malformed input" cli_default get opt keep
assert_eq "keep unchanged" "$(cat "$LAST_OUT")" '"original"'
expect_exit 2 "malformed state json rejected" cli_default set state broken '[1,2,'
expect_exit 1 "malformed state not stored" cli_default get state broken
expect_exit 2 "invalid json literal rejected" cli_default set opt bad undefined
expect_ok "list state human" cli_default state list
pass "list delete aliases malformed json"

expect_ok "window fresh get" cli_default window
assert_eq "window fresh human" "$(cat "$LAST_OUT")" "none"
expect_ok "window fresh json" cli_default window --json
WINDOW_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.WINDOW_JSON, "utf8"))
if (data.profile !== "Main" || data.window !== null)
  process.exit(1)
' || fail "window fresh json"
WIN='{"width":1280,"height":800,"maximized":true,"fullscreen":false,"bounds":{"x":-10,"y":20,"width":1280,"height":800}}'
expect_ok "window set json" cli_default window set "$WIN"
expect_ok "window get json" cli_default window get --json
WIN_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.WIN_JSON, "utf8"))
const w = data.window
if (w.width !== 1280 || w.height !== 800 || w.maximized !== true || w.fullscreen !== false)
  process.exit(1)
if (!w.bounds || w.bounds.x !== -10 || w.bounds.y !== 20 || w.bounds.width !== 1280 || w.bounds.height !== 800)
  process.exit(1)
' || fail "window json roundtrip"
cp "$LAST_OUT" "$TMP/win1.json"
expect_ok "window get json deterministic" cli_default window --json
cmp -s "$TMP/win1.json" "$LAST_OUT" || fail "window json not deterministic"
expect_ok "window set flags" cli_default window set --width 1024 --height 768 --maximized 0 --fullscreen 1
expect_ok "window get flags json" cli_default window --json
WIN_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const w = JSON.parse(Fs.readFileSync(process.env.WIN_JSON, "utf8")).window
if (w.width !== 1024 || w.height !== 768 || w.maximized !== false || w.fullscreen !== true || "bounds" in w)
  process.exit(1)
' || fail "window flags roundtrip"
expect_ok "window set flags defaults" cli_default window set --width 800 --height 600
expect_ok "window get defaults" cli_default window --json
WIN_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const w = JSON.parse(Fs.readFileSync(process.env.WIN_JSON, "utf8")).window
if (w.width !== 800 || w.height !== 600 || w.maximized !== false || w.fullscreen !== false)
  process.exit(1)
' || fail "window defaults"
expect_exit 2 "window width zero rejected" cli_default window set --width 0 --height 600
expect_exit 2 "window width negative rejected" cli_default window set --width -1 --height 600
expect_exit 2 "window width non-int rejected" cli_default window set --width 12x --height 600
expect_exit 2 "window height missing rejected" cli_default window set --width 800
expect_exit 2 "window maximized non-bool flag rejected" cli_default window set --width 800 --height 600 --maximized 2
expect_exit 2 "window fullscreen bad flag rejected" cli_default window set --width 800 --height 600 --fullscreen yes
expect_exit 2 "window missing field rejected" cli_default window set '{"width":800,"height":600}'
expect_exit 2 "window numeric bool rejected" cli_default window set '{"width":800,"height":600,"maximized":1,"fullscreen":false}'
expect_exit 2 "window string width rejected" cli_default window set '{"width":"800","height":600,"maximized":false,"fullscreen":false}'
expect_exit 2 "window extra field rejected" cli_default window set '{"width":800,"height":600,"maximized":false,"fullscreen":false,"x":1}'
expect_exit 2 "window bad bounds rejected" cli_default window set '{"width":800,"height":600,"maximized":false,"fullscreen":false,"bounds":{"x":0,"y":0,"width":0,"height":600}}'
expect_exit 2 "window bounds missing field rejected" cli_default window set '{"width":800,"height":600,"maximized":false,"fullscreen":false,"bounds":{"x":0,"y":0,"width":800}}'
expect_exit 2 "window malformed json rejected" cli_default window set '{bad'
expect_exit 2 "window flags with json rejected" cli_default window set --width 800 '{"width":800,"height":600,"maximized":false,"fullscreen":false}'
expect_exit 2 "window set no args rejected" cli_default window set
expect_ok "invalid window input did not clear state" cli_default window --json
WIN_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const w = JSON.parse(Fs.readFileSync(process.env.WIN_JSON, "utf8")).window
if (!w || w.width !== 800 || w.height !== 600)
  process.exit(1)
' || fail "window state corrupted by invalid input"
expect_ok "window human get" cli_default window
assert_eq "window human json" "$(cat "$LAST_OUT")" '{"fullscreen":false,"height":600,"maximized":false,"width":800}'
pass "window state validation and roundtrip"

P="$XDG_DIR/trich/profile/Main"
DB="$P/profile.json"
expect_ok "json store readback" env DB_PATH="$DB" node --input-type=module -e '
import Fs from "node:fs"
const doc = JSON.parse(Fs.readFileSync(process.env.DB_PATH, "utf8"))
if (doc.schema !== "trich-profile-store/v1" || doc.scope !== "profile" || doc.profile !== "Main")
  process.exit(1)
if (doc.meta.schema_version !== "1" || doc.meta.profile_name !== "Main")
  process.exit(1)
if (doc.opt.keep !== "original")
  process.exit(1)
const win = doc.window
if (!win || win.width !== 800 || win.height !== 600 || win.maximized !== false || win.fullscreen !== false)
  process.exit(1)
if (doc.state.mode !== "normal")
  process.exit(1)
' || fail "store schema/meta/content readback"

expect_ok "window clear" cli_default window clear
expect_ok "window get cleared json" cli_default window --json
WINDOW_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.WINDOW_JSON, "utf8"))
if (data.window !== null)
  process.exit(1)
' || fail "window clear did not clear"
expect_ok "window clear again" cli_default window clear --json
WINDOW_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.WINDOW_JSON, "utf8"))
if (data.cleared !== false)
  process.exit(1)
' || fail "window clear idempotent"
pass "JSON store readback and window clear"

LOOP_PROF="$TMP/api-profile"
expect_ok "module api" env MOD_URL="$MOD" API_DIR="$LOOP_PROF" API_TMP="$TMP" node --input-type=module -e '
import Fs from "node:fs"
import Path from "node:path"
import { pathToFileURL } from "node:url"
import assert from "node:assert/strict"

const mod = await import(pathToFileURL(process.env.MOD_URL).href)
const dir = process.env.API_DIR
const tmp = process.env.API_TMP

assert.equal(mod.SCHEMA_VERSION, 1)
assert.equal(mod.validateProfileName("Main"), "Main")
assert.throws(() => mod.validateProfileName("main"), err => err.code === 2)
assert.throws(() => mod.validateProfileName("Main1"), err => err.code === 2)
assert.equal(mod.profileRoot({ env: { XDG_CONFIG_HOME: "/x" } }), "/x/trich/profile")
assert.equal(mod.profileRoot({ env: {}, home: "/h" }), "/h/.config/trich/profile")
assert.equal(mod.profilePath("Main", { env: {}, home: "/h" }), "/h/.config/trich/profile/Main")
assert.deepEqual(mod.parseJson("{\"a\":1}"), { a: 1 })
assert.throws(() => mod.parseJson("{bad"), err => err.code === 2)
assert.throws(() => mod.parseJson(undefined), err => err.code === 2)
assert.equal(mod.serializeJson({ a: 1 }), "{\"a\":1}")
assert.throws(() => mod.serializeJson(undefined), err => err.code === 2)
assert.deepEqual(mod.validateWindowState({ width: 100, height: 200, maximized: false, fullscreen: true }),
  { width: 100, height: 200, maximized: false, fullscreen: true })
assert.throws(() => mod.validateWindowState({ width: 0, height: 200, maximized: false, fullscreen: false }), err => err.code === 2)
assert.throws(() => mod.validateWindowState({ width: 100, height: 200, maximized: 1, fullscreen: false }), err => err.code === 2)

let p = mod.openProfile({ name: "Main", dir, env: {} })
assert.equal(p.name, "Main")
assert.equal(p.dir, dir)
assert.equal(p.path, Path.join(dir, "profile.json"))
assert.equal(p.getOpt("missing"), undefined)
p.setOpt("obj", { z: 1, a: [ true, null ] })
assert.deepEqual(p.getOpt("obj"), { z: 1, a: [ true, null ] })
assert.deepEqual(p.listOpt(), { obj: { z: 1, a: [ true, null ] } })
assert.equal(p.deleteOpt("obj"), true)
assert.equal(p.deleteOpt("obj"), false)
p.setState("s", "v")
assert.equal(p.getState("s"), "v")
assert.equal(p.deleteState("s"), true)
assert.deepEqual(p.listState(), {})
assert.equal(p.getWindow(), null)
const w = { width: 640, height: 480, maximized: true, fullscreen: false, bounds: { x: -1, y: 2, width: 640, height: 480 } }
p.setWindow(w)
assert.deepEqual(p.getWindow(), w)
assert.equal(p.clearWindow(), true)
assert.equal(p.clearWindow(), false)
assert.equal(p.getWindow(), null)
assert.equal(p.getMeta("schema_version"), "1")
assert.equal(p.getMeta("profile_name"), "Main")
p.setMeta("custom", "raw")
assert.equal(p.getMeta("custom"), "raw")
p.setOpt("persist", { ok: true })
p.close()
p.close()
assert.throws(() => p.getOpt("persist"), err => err.code === 1)
assert.equal(Fs.statSync(dir).mode & 0o777, 0o700)
assert.equal(Fs.statSync(p.path).mode & 0o777, 0o600)

const reopened = mod.openProfile({ name: "Main", dir, env: {} })
assert.deepEqual(reopened.getOpt("persist"), { ok: true })
assert.throws(() => mod.openProfile({ name: "Work", dir, env: {} }), err => err.code === 1)
reopened.close()

const d1 = Path.join(tmp, "api-one")
const d2 = Path.join(tmp, "api-two")
const one = mod.openProfile({ name: "One", dir: d1, env: {} })
const two = mod.openProfile({ name: "Two", dir: d2, env: {} })
one.setOpt("k", 1)
two.setOpt("k", 2)
assert.equal(one.getOpt("k"), 1)
assert.equal(two.getOpt("k"), 2)
one.close()
two.close()
' || fail "module api contract"
pass "module api helpers"

BADPROF="$TMP/badprof"
mkdir -p "$BADPROF"
REALPROF="$TMP/realprof"
mkdir -p "$REALPROF"
ln -s "$REALPROF" "$BADPROF/linkdir"
expect_exit 1 "symlink profile dir refused" "$BIN" --profile-dir "$BADPROF/linkdir" path
assert_contains "symlink profile dir error" "$LAST_ERR" 'symlink'
[ ! -e "$REALPROF/profile.json" ] || fail "symlinked profile dir was used"
SYMDB="$TMP/symdbprof"
mkdir -p "$SYMDB"
TARGET="$TMP/db-target"
printf 'untouched' > "$TARGET"
ln -s "$TARGET" "$SYMDB/profile.json"
expect_exit 1 "symlink db refused" "$BIN" --profile-dir "$SYMDB" set opt a 1
assert_contains "symlink db error" "$LAST_ERR" 'symlink'
assert_eq "symlink db target unchanged" "$(cat "$TARGET")" "untouched"
DIRDB="$TMP/dirdbprof"
mkdir -p "$DIRDB/profile.json"
expect_exit 1 "db directory refused" "$BIN" --profile-dir "$DIRDB" path
MODEPROF="$TMP/modeprof"
expect_ok "seed mode profile" "$BIN" --profile-dir "$MODEPROF" set opt a 1
chmod 0777 "$MODEPROF"
expect_exit 1 "group/other writable dir refused" "$BIN" --profile-dir "$MODEPROF" get opt a
assert_contains "unsafe dir mode error" "$LAST_ERR" 'writable'
chmod 0700 "$MODEPROF"
chmod 0666 "$MODEPROF/profile.json"
expect_exit 1 "group/other writable db refused" "$BIN" --profile-dir "$MODEPROF" get opt a
assert_contains "unsafe db mode error" "$LAST_ERR" 'writable'
chmod 0600 "$MODEPROF/profile.json"
expect_ok "restored mode profile works" "$BIN" --profile-dir "$MODEPROF" get opt a
if [ "$(id -u)" = "0" ]; then
  OWNPROF="$TMP/ownprof"
  expect_ok "seed owner profile" "$BIN" --profile-dir "$OWNPROF" path
  chown 65534 "$OWNPROF"
  expect_exit 1 "wrong dir owner refused" "$BIN" --profile-dir "$OWNPROF" path
  chown 0 "$OWNPROF"
  chown 65534 "$OWNPROF/profile.json"
  expect_exit 1 "wrong db owner refused" "$BIN" --profile-dir "$OWNPROF" path
  chown 0 "$OWNPROF/profile.json"
fi
pass "symlink ownership and mode refusal"

CONC="$TMP/concprof"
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
  if ! wait "$pid"; then
    fail "concurrent writer failed"
  fi
done
expect_ok "concurrent list" "$BIN" --profile-dir "$CONC" list opt --json
CONC_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.CONC_JSON, "utf8"))
const keys = Object.keys(data.values)
if (keys.length !== 24)
  process.exit(1)
for (let w = 1; w <= 4; w++)
  for (let i = 1; i <= 6; i++)
    if (data.values["k" + w + "_" + i] !== i)
      process.exit(1)
' || fail "concurrent writes missing"

BUSY="$TMP/busyprof"
expect_ok "seed busy profile" "$BIN" --profile-dir "$BUSY" path
(
  LOCK_PATH="$BUSY/profile.json.lock" node --input-type=module -e '
import Fs from "node:fs"
const lock = process.env.LOCK_PATH
const fd = Fs.openSync(lock, Fs.constants.O_WRONLY | Fs.constants.O_CREAT | Fs.constants.O_EXCL, 0o600)
Fs.writeSync(fd, String(process.pid) + "\n")
Fs.closeSync(fd)
Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 500)
Fs.unlinkSync(lock)
' || exit 1
) &
HOLDER=$!
sleep 0.15
expect_ok "write waits for competing lock" "$BIN" --profile-dir "$BUSY" set opt waiter 2
if ! wait "$HOLDER"; then
  fail "lock holder failed"
fi
expect_ok "busy waiter value" "$BIN" --profile-dir "$BUSY" get opt waiter
assert_eq "waiter value" "$(cat "$LAST_OUT")" '2'
env STORE_PATH="$CONC/profile.json" node --input-type=module -e '
import Fs from "node:fs"
const doc = JSON.parse(Fs.readFileSync(process.env.STORE_PATH, "utf8"))
if (doc.schema !== "trich-profile-store/v1" || doc.scope !== "profile")
  process.exit(1)
if (Object.keys(doc.opt).length !== 24)
  process.exit(1)
' || fail "concurrent store integrity"
pass "concurrent processes and explicit lock contention"

SECRET="PROFILE_SECRET_SENTINEL_5a7c9e1b32d4"
SECRET2="ENV_TOKEN_SENTINEL_8f1e2d3c4b5a"
SECPROF="$TMP/secretprof"
SECOUT="$TMP/secret.out"
: > "$SECOUT"
env TRICH_PROFILE_SECRET="$SECRET" SECRET_TOKEN="$SECRET2" XDG_CONFIG_HOME="$XDG_DIR" HOME="$HOME_DIR" "$BIN" --profile-dir "$SECPROF" set opt visible '"ok"' >>"$SECOUT"
env TRICH_PROFILE_SECRET="$SECRET" SECRET_TOKEN="$SECRET2" XDG_CONFIG_HOME="$XDG_DIR" HOME="$HOME_DIR" "$BIN" --profile-dir "$SECPROF" get opt visible >>"$SECOUT"
env TRICH_PROFILE_SECRET="$SECRET" SECRET_TOKEN="$SECRET2" XDG_CONFIG_HOME="$XDG_DIR" HOME="$HOME_DIR" "$BIN" --profile-dir "$SECPROF" list opt >>"$SECOUT"
env TRICH_PROFILE_SECRET="$SECRET" SECRET_TOKEN="$SECRET2" XDG_CONFIG_HOME="$XDG_DIR" HOME="$HOME_DIR" "$BIN" --profile-dir "$SECPROF" window --json >>"$SECOUT"
env TRICH_PROFILE_SECRET="$SECRET" SECRET_TOKEN="$SECRET2" XDG_CONFIG_HOME="$XDG_DIR" HOME="$HOME_DIR" "$BIN" --profile-dir "$SECPROF" --help >>"$SECOUT"
if grep -q "$SECRET" "$SECOUT" || grep -q "$SECRET2" "$SECOUT"; then
  fail "environment secret printed"
fi
if grep -aq "$SECRET" "$SECPROF/profile.json" || grep -aq "$SECRET2" "$SECPROF/profile.json"; then
  fail "environment secret persisted"
fi
expect_exit 2 "malformed secret argv rejected" env TRICH_PROFILE_SECRET="$SECRET" "$BIN" --profile-dir "$SECPROF" set opt bad "{\"token\":\"$SECRET\""
if grep -q "$SECRET" "$LAST_ERR"; then
  fail "malformed value echoed secret"
fi
expect_exit 2 "invalid profile secret argv rejected" env TRICH_PROFILE_SECRET="$SECRET" "$BIN" --profile "$SECRET" path
if grep -q "$SECRET" "$LAST_ERR"; then
  fail "invalid profile echoed secret"
fi
expect_exit 2 "invalid window secret argv rejected" env TRICH_PROFILE_SECRET="$SECRET" "$BIN" --profile-dir "$SECPROF" window set "{\"width\":800,\"height\":600,\"maximized\":false,\"fullscreen\":false,\"token\":\"$SECRET\"}"
if grep -q "$SECRET" "$LAST_ERR"; then
  fail "invalid window echoed secret"
fi
if grep -aq "$SECRET" "$SECPROF/profile.json"; then
  fail "argv secret persisted unintentionally"
fi
pass "secret sentinel isolation"

# ---------------------------------------------------------------------------
# profile management: list/profiles, path --root, copy/clone, delete/remove
# ---------------------------------------------------------------------------

expect_ok "help lists profile management" "$BIN" --help
assert_contains "help profiles command" "$LAST_OUT" 'profiles'
assert_contains "help delete command" "$LAST_OUT" 'delete-profile'
assert_contains "help copy command" "$LAST_OUT" 'copy <source> <dest>'
assert_contains "help root flag" "$LAST_OUT" 'path --root'
assert_contains "help yes flag" "$LAST_OUT" '--yes'
assert_contains "help safety rules" "$LAST_OUT" 'safety rules'
assert_contains "help managed files" "$LAST_OUT" 'opencode-mounts-extra.json'
assert_contains "help exit codes" "$LAST_OUT" 'exit: 0 ok, 1 runtime/refused/safety error'

MGMT_HOME="$TMP/mgmt-home"
MGMT_XDG="$TMP/mgmt-xdg"
MGMT_ROOT="$MGMT_XDG/trich/profile"
mkdir -p "$MGMT_HOME"
mgmt_cli() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$MGMT_HOME" XDG_CONFIG_HOME="$MGMT_XDG" "$BIN" "$@"
}
mgmt_cli_secret() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$MGMT_HOME" XDG_CONFIG_HOME="$MGMT_XDG" \
    TRICH_PROFILE_SECRET="$MGMT_ENV_SECRET" SECRET_TOKEN="$MGMT_ENV_SECRET" "$BIN" "$@"
}

expect_ok "path --root before profile root exists" mgmt_cli path --root
assert_eq "path --root output" "$(cat "$LAST_OUT")" "$MGMT_ROOT"
[ ! -e "$MGMT_ROOT" ] || fail "path --root created profile root"
expect_ok "path --root json" mgmt_cli path --root --json
cp "$LAST_OUT" "$TMP/root1.json"
expect_ok "path --root json deterministic" mgmt_cli path --root --json
cmp -s "$TMP/root1.json" "$LAST_OUT" || fail "path --root json not deterministic"
ROOT_JSON="$LAST_OUT" MGMT_ROOT="$MGMT_ROOT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.ROOT_JSON, "utf8"))
if (data.root !== process.env.MGMT_ROOT || Object.keys(data).join(",") !== "root")
  process.exit(1)
' || fail "path --root json schema"
[ ! -e "$MGMT_ROOT" ] || fail "path --root --json created profile root"
pass "path --root listing root"

MGMT_SECRET="MGMT_SECRET_VALUE_7c1e9a4b2f"
MGMT_ENV_SECRET="MGMT_ENV_TOKEN_a3d8f6b1c9"
SECRET_INIT_SENTINEL="INIT_SECRET_SENTINEL_4b8e2f1a"

mgmt_cli --profile Alpha path >/dev/null
mgmt_cli --profile Main path >/dev/null
mgmt_cli --profile Work path >/dev/null
mgmt_cli_secret --profile Main set opt visible "\"$MGMT_SECRET\"" >/dev/null
cat >"$MGMT_ROOT/Main/init.json" <<EOF
{"schema":"trich-init-input/v1","comment":"$SECRET_INIT_SENTINEL"}
EOF
chmod 600 "$MGMT_ROOT/Main/init.json"

# managed mounts file is copied by nothing and deleted with the profile
printf '{}\n' >"$MGMT_ROOT/Main/opencode-mounts-extra.json"
chmod 600 "$MGMT_ROOT/Main/opencode-mounts-extra.json"

# incomplete, unsafe-mode, symlink and invalid-name entries
mkdir -p "$MGMT_ROOT/Uniform"
chmod 700 "$MGMT_ROOT/Uniform"

mgmt_cli --profile Xray path >/dev/null
printf '{"schema":"trich-init-input/v1"}\n' >"$MGMT_ROOT/Xray/init.json"
chmod 666 "$MGMT_ROOT/Xray/init.json"

mgmt_cli --profile Yankee path >/dev/null
chmod 666 "$MGMT_ROOT/Yankee/profile.json"

mgmt_cli --profile Zulu path >/dev/null
chmod 777 "$MGMT_ROOT/Zulu"

VICTIM_DIR="$TMP/victim-profile"
mkdir -p "$VICTIM_DIR"
printf 'victim' >"$VICTIM_DIR/profile.json"
ln -s "$VICTIM_DIR" "$MGMT_ROOT/Victor"
mkdir -p "$MGMT_ROOT/notvalid" "$MGMT_ROOT/Main1" "$MGMT_ROOT/Alpha2"
chmod 700 "$MGMT_ROOT/notvalid" "$MGMT_ROOT/Main1" "$MGMT_ROOT/Alpha2"

expect_ok "profiles json" mgmt_cli_secret profiles --json
cp "$LAST_OUT" "$TMP/profiles1.json"
expect_ok "profiles json deterministic" mgmt_cli profiles --json
cmp -s "$TMP/profiles1.json" "$LAST_OUT" || fail "profiles --json not deterministic"
if grep -q "$MGMT_SECRET" "$TMP/profiles1.json" || grep -q "$SECRET_INIT_SENTINEL" "$TMP/profiles1.json" || grep -q "$MGMT_ENV_SECRET" "$TMP/profiles1.json"; then
  fail "profiles json leaked secret"
fi
PROFILES_JSON="$TMP/profiles1.json" MGMT_ROOT="$MGMT_ROOT" node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.PROFILES_JSON, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (data.root !== process.env.MGMT_ROOT) fail("root " + data.root)
const names = data.profiles.map(p => p.name)
const want = [ "Alpha", "Main", "Uniform", "Victor", "Work", "Xray", "Yankee", "Zulu" ]
if (names.join(",") !== want.join(",")) fail("names " + names.join(","))
const by = Object.fromEntries(data.profiles.map(p => [ p.name, p ]))
const main = by.Main
if (!main.dir || !main.db || !main.init || !main.safe) fail("main presence/safe " + JSON.stringify(main))
if (main.dir_mode !== "700" || main.db_mode !== "600" || main.init_mode !== "600") fail("main modes")
if (!main.dir_safe || !main.db_safe || !main.init_safe) fail("main safe flags")
if (!by.Work.dir || !by.Work.db || by.Work.init || !by.Work.safe) fail("work")
if (!by.Uniform.dir || by.Uniform.db || by.Uniform.init) fail("uniform")
if (by.Victor.dir || by.Victor.safe) fail("victor symlink " + JSON.stringify(by.Victor))
if (by.Xray.init_safe || by.Xray.safe) fail("xray init safety " + JSON.stringify(by.Xray))
if (by.Yankee.db_safe || by.Yankee.safe) fail("yankee db safety " + JSON.stringify(by.Yankee))
if (!by.Zulu.dir || by.Zulu.dir_safe || by.Zulu.safe || by.Zulu.dir_mode !== "777") fail("zulu mode " + JSON.stringify(by.Zulu))
' || fail "profiles json schema"
expect_ok "profiles human" mgmt_cli_secret profiles
PROFILES_HUMAN="$LAST_OUT"
if grep -q "$MGMT_SECRET" "$LAST_OUT" || grep -q "$SECRET_INIT_SENTINEL" "$LAST_OUT" || grep -q "$MGMT_ENV_SECRET" "$LAST_OUT"; then
  fail "profiles human leaked secret"
fi
HUMAN_PROFILES=$(awk -F '\t' '{print $1}' "$LAST_OUT")
assert_eq "profiles human sorted" "$HUMAN_PROFILES" "$(printf '%s\n' "$HUMAN_PROFILES" | LC_ALL=C sort)"
assert_contains "profiles human dir/db flags" "$LAST_OUT" 'Main	dir=1	db=1	init=1	safe=1	dir_mode=700	db_mode=600	init_mode=600'
assert_contains "profiles human symlink unsafe" "$LAST_OUT" 'Victor	dir=0	db=0	init=0	safe=0'
for alias_cmd in "list" "list profiles" "list profile" "profile list" "list-profiles"; do
  # shellcheck disable=SC2086
  expect_ok "profiles alias [$alias_cmd]" mgmt_cli $alias_cmd --json
  cmp -s "$TMP/profiles1.json" "$LAST_OUT" || fail "profiles alias [$alias_cmd] differs"
done
expect_exit 2 "profiles rejects --profile-dir" mgmt_cli --profile-dir "$TMP/x" profiles
expect_exit 2 "profiles rejects --root" mgmt_cli profiles --root
pass "profiles listing presence modes and aliases"

# copy/clone copies DB + init with 0600 and refuses overwrite
expect_ok "copy profile" mgmt_cli_secret copy Main Bravo
assert_contains "copy output names" "$LAST_OUT" 'copied Main -> Bravo'
if grep -q "$MGMT_SECRET" "$LAST_OUT" || grep -q "$SECRET_INIT_SENTINEL" "$LAST_OUT" || grep -q "$MGMT_ENV_SECRET" "$LAST_OUT"; then
  fail "copy output leaked secret"
fi
[ -d "$MGMT_ROOT/Bravo" ] || fail "copy dest dir missing"
[ ! -L "$MGMT_ROOT/Bravo" ] || fail "copy dest dir symlink"
[ -f "$MGMT_ROOT/Bravo/profile.json" ] || fail "copy dest db missing"
[ ! -L "$MGMT_ROOT/Bravo/profile.json" ] || fail "copy dest db symlink"
[ -f "$MGMT_ROOT/Bravo/init.json" ] || fail "copy dest init missing"
[ ! -L "$MGMT_ROOT/Bravo/init.json" ] || fail "copy dest init symlink"
[ ! -e "$MGMT_ROOT/Bravo/opencode-mounts-extra.json" ] || fail "copy copied managed mounts file"
assert_eq "copy dest dir mode" "$(stat -c '%a' "$MGMT_ROOT/Bravo")" "700"
assert_eq "copy dest db mode" "$(stat -c '%a' "$MGMT_ROOT/Bravo/profile.json")" "600"
assert_eq "copy dest init mode" "$(stat -c '%a' "$MGMT_ROOT/Bravo/init.json")" "600"
assert_eq "copy dest dir owner" "$(stat -c '%u' "$MGMT_ROOT/Bravo")" "$(id -u)"
cmp -s "$MGMT_ROOT/Main/init.json" "$MGMT_ROOT/Bravo/init.json" || fail "copied init differs"
expect_ok "copied profile reads opt" mgmt_cli --profile Bravo get opt visible
assert_eq "copied profile value" "$(cat "$LAST_OUT")" "\"$MGMT_SECRET\""
expect_ok "source profile still reads opt" mgmt_cli --profile Main get opt visible
assert_eq "source profile value unchanged" "$(cat "$LAST_OUT")" "\"$MGMT_SECRET\""
env DB_PATH="$MGMT_ROOT/Bravo/profile.json" NAME="Bravo" node --input-type=module -e '
import Fs from "node:fs"
const doc = JSON.parse(Fs.readFileSync(process.env.DB_PATH, "utf8"))
if (doc.meta.schema_version !== "1" || doc.meta.profile_name !== process.env.NAME || doc.profile !== process.env.NAME)
  process.exit(1)
' || fail "copied store meta profile_name not updated"
env DB_PATH="$MGMT_ROOT/Main/profile.json" node --input-type=module -e '
import Fs from "node:fs"
const doc = JSON.parse(Fs.readFileSync(process.env.DB_PATH, "utf8"))
if (doc.meta.profile_name !== "Main" || doc.profile !== "Main")
  process.exit(1)
' || fail "source store meta profile_name changed"

expect_ok "copy profile json" mgmt_cli copy Bravo Charlie --json
copy_json_keys=$(node --input-type=module -e '
import Fs from "node:fs"
const t = Fs.readFileSync(process.argv[1], "utf8")
const d = JSON.parse(t)
if (d.ok !== true || d.from !== "Bravo" || d.to !== "Charlie" || d.db !== true || d.init !== true)
  process.exit(1)
console.log(Object.keys(d).join(","))
' "$LAST_OUT") || fail "copy json schema"
assert_eq "copy json sorted keys" "$copy_json_keys" "db,dir,from,init,ok,to"
assert_eq "copy json dir" "$(cat "$LAST_OUT" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>console.log(JSON.parse(s).dir))')" "$MGMT_ROOT/Charlie"

expect_ok "clone alias" mgmt_cli clone Main Delta
expect_ok "profile copy alias" mgmt_cli profile copy Main Echo
expect_ok "copy profile option alias" mgmt_cli --profile Main copy Foxtrot
expect_ok "copy-profile alias" mgmt_cli copy-profile Main Golf
expect_ok "clone-profile alias" mgmt_cli clone-profile Main Hotel
expect_ok "alias copied value" mgmt_cli --profile Hotel get opt visible
assert_eq "alias copied value content" "$(cat "$LAST_OUT")" "\"$MGMT_SECRET\""

# copy of profile without init.json works and copies DB only
expect_ok "copy profile without init" mgmt_cli copy Work Zebra
[ -f "$MGMT_ROOT/Zebra/profile.json" ] || fail "copy without init missing db"
[ ! -e "$MGMT_ROOT/Zebra/init.json" ] || fail "copy without init created init"
assert_eq "copy without init db mode" "$(stat -c '%a' "$MGMT_ROOT/Zebra/profile.json")" "600"

# overwrite refusals
expect_exit 1 "copy refuses existing dir" mgmt_cli copy Main Bravo
expect_ok "existing dest preserved" mgmt_cli --profile Bravo get opt visible
assert_eq "existing dest value preserved" "$(cat "$LAST_OUT")" "\"$MGMT_SECRET\""
printf 'regular-file-dest' >"$MGMT_ROOT/India"
chmod 600 "$MGMT_ROOT/India"
expect_exit 1 "copy refuses existing regular file" mgmt_cli copy Main India
assert_eq "existing regular file preserved" "$(cat "$MGMT_ROOT/India")" 'regular-file-dest'
ln -s "$TMP/no-such-copy-target" "$MGMT_ROOT/Juliet"
expect_exit 1 "copy refuses existing symlink" mgmt_cli copy Main Juliet
[ -L "$MGMT_ROOT/Juliet" ] || fail "copy removed existing symlink"
[ ! -e "$TMP/no-such-copy-target" ] || fail "copy wrote through dest symlink"

# copy refusals for bad source / names / unsafe sources
expect_exit 1 "copy nonexistent source" mgmt_cli copy Ghost Kilo
[ ! -e "$MGMT_ROOT/Kilo" ] || fail "copy nonexistent source created dest"
expect_exit 2 "copy invalid source name" mgmt_cli copy main Kilo
expect_exit 2 "copy invalid dest name" mgmt_cli copy Main main
expect_exit 2 "copy traversal dest name" mgmt_cli copy Main "../Escape"
expect_exit 2 "copy same profile refused" mgmt_cli copy Main Main
ln -s "$MGMT_ROOT/Main" "$MGMT_ROOT/Lima"
expect_exit 1 "copy symlink profile dir refused" mgmt_cli copy Lima Mike
[ ! -e "$MGMT_ROOT/Mike" ] || fail "copy symlink source created dest"
mgmt_cli --profile November path >/dev/null
chmod 666 "$MGMT_ROOT/November/profile.json"
expect_exit 1 "copy writable source db refused" mgmt_cli copy November Oscar
[ ! -e "$MGMT_ROOT/Oscar" ] || fail "copy unsafe db created dest"
chmod 600 "$MGMT_ROOT/November/profile.json"
mgmt_cli --profile Papa path >/dev/null
printf 'init-target' >"$TMP/copy-init-target"
chmod 600 "$TMP/copy-init-target"
ln -s "$TMP/copy-init-target" "$MGMT_ROOT/Papa/init.json"
expect_exit 1 "copy symlink source init refused" mgmt_cli copy Papa Quebec
[ ! -e "$MGMT_ROOT/Quebec" ] || fail "copy symlink init created dest"
assert_eq "symlink init target unchanged" "$(cat "$TMP/copy-init-target")" 'init-target'
mgmt_cli --profile Romeo path >/dev/null
chmod 777 "$MGMT_ROOT/Romeo"
expect_exit 1 "copy writable source dir refused" mgmt_cli copy Romeo Sierra
[ ! -e "$MGMT_ROOT/Sierra" ] || fail "copy unsafe dir created dest"
chmod 700 "$MGMT_ROOT/Romeo"
mgmt_cli --profile Tango path >/dev/null
: >"$MGMT_ROOT/Tango/profile.db-wal"
chmod 600 "$MGMT_ROOT/Tango/profile.db-wal"
expect_exit 1 "copy source with sidecar refused" mgmt_cli copy Tango Whiskey
[ ! -e "$MGMT_ROOT/Whiskey" ] || fail "copy sidecar source created dest"
pass "profile copy clone safety and overwrite refusal"

# delete/remove strict safety
expect_exit 2 "delete without confirmation refused" mgmt_cli delete-profile Work
[ -d "$MGMT_ROOT/Work" ] || fail "unconfirmed delete removed profile"
assert_contains "delete confirm error mentions --yes" "$LAST_ERR" '--yes'
expect_exit 2 "profile delete without confirmation refused" mgmt_cli profile delete Work

expect_ok "profile delete alias" mgmt_cli_secret profile delete Alpha --yes
assert_contains "profile delete output" "$LAST_OUT" 'deleted Alpha'
[ ! -e "$MGMT_ROOT/Alpha" ] || fail "profile delete left dir"
if grep -q "$MGMT_SECRET" "$LAST_OUT" || grep -q "$SECRET_INIT_SENTINEL" "$LAST_OUT" || grep -q "$MGMT_ENV_SECRET" "$LAST_OUT"; then
  fail "delete output leaked secret"
fi
expect_ok "delete-profile alias" mgmt_cli delete-profile Work --yes
[ ! -e "$MGMT_ROOT/Work" ] || fail "delete-profile left dir"
expect_ok "remove alias with force" mgmt_cli remove Charlie --force
[ ! -e "$MGMT_ROOT/Charlie" ] || fail "remove left dir"
expect_ok "delete profile alias" mgmt_cli delete profile Delta --yes
expect_ok "delete profile confirm alias" mgmt_cli delete Echo --confirm
expect_ok "delete profile short yes alias" mgmt_cli delete Foxtrot -y
expect_ok "delete profile option alias" mgmt_cli delete --profile Golf --yes
expect_ok "remove-profile alias" mgmt_cli remove-profile Hotel --yes
for gone in Alpha Work Charlie Delta Echo Foxtrot Golf Hotel; do
  [ ! -e "$MGMT_ROOT/$gone" ] || fail "delete alias left $gone"
done
[ -d "$MGMT_ROOT" ] || fail "delete removed profile root"

# delete JSON deterministic schema
mgmt_cli --profile Jsonprof path >/dev/null
expect_ok "delete profile json" mgmt_cli delete --json Jsonprof --yes
DEL_PROF_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const t = Fs.readFileSync(process.env.DEL_PROF_JSON, "utf8")
const d = JSON.parse(t)
if (d.deleted !== true || d.ok !== true || d.profile !== "Jsonprof")
  process.exit(1)
if (Object.keys(d).join(",") !== "deleted,ok,profile")
  process.exit(1)
' || fail "delete profile json schema"
[ ! -e "$MGMT_ROOT/Jsonprof" ] || fail "delete json left dir"

expect_exit 1 "delete nonexistent profile" mgmt_cli delete Ghost --yes
[ ! -s "$LAST_OUT" ] || fail "delete nonexistent printed stdout"
for bad in main MAIN Main1 "Main/Evil" "../Main" ""; do
  expect_exit 2 "delete invalid profile [$bad]" mgmt_cli delete "$bad" --yes
done
expect_exit 2 "delete rejects --profile-dir" mgmt_cli --profile-dir "$MGMT_ROOT/Main" delete Main --yes

# managed files and sidecars are removed
mgmt_cli --profile Managed path >/dev/null
printf '{"schema":"trich-init-input/v1"}\n' >"$MGMT_ROOT/Managed/init.json"
printf '{}\n' >"$MGMT_ROOT/Managed/opencode-mounts-extra.json"
for sidecar in profile.db-wal profile.db-shm profile.db-journal; do
  : >"$MGMT_ROOT/Managed/$sidecar"
  chmod 600 "$MGMT_ROOT/Managed/$sidecar"
done
chmod 600 "$MGMT_ROOT/Managed/init.json" "$MGMT_ROOT/Managed/opencode-mounts-extra.json"
expect_ok "delete profile with managed files" mgmt_cli delete Managed --yes
[ ! -e "$MGMT_ROOT/Managed" ] || fail "delete left managed profile"

# unexpected entries refuse deletion without deleting anything
mgmt_cli --profile Extra path >/dev/null
printf 'user notes' >"$MGMT_ROOT/Extra/notes.txt"
chmod 600 "$MGMT_ROOT/Extra/notes.txt"
expect_exit 1 "delete refuses unexpected entry" mgmt_cli delete Extra --yes
[ -f "$MGMT_ROOT/Extra/profile.json" ] || fail "refused delete removed db"
[ -f "$MGMT_ROOT/Extra/notes.txt" ] || fail "refused delete removed unexpected file"
assert_eq "unexpected file untouched" "$(cat "$MGMT_ROOT/Extra/notes.txt")" 'user notes'

# symlinks inside or as the profile dir refuse deletion
mgmt_cli --profile Symentry path >/dev/null
printf 'symlink-target' >"$TMP/delete-link-target"
chmod 600 "$TMP/delete-link-target"
ln -s "$TMP/delete-link-target" "$MGMT_ROOT/Symentry/opencode-mounts-extra.json"
expect_exit 1 "delete refuses symlink entry" mgmt_cli delete Symentry --yes
[ -f "$MGMT_ROOT/Symentry/profile.json" ] || fail "symlink refusal removed db"
[ -L "$MGMT_ROOT/Symentry/opencode-mounts-extra.json" ] || fail "symlink refusal removed symlink"
assert_eq "symlink entry target untouched" "$(cat "$TMP/delete-link-target")" 'symlink-target'
expect_exit 1 "delete symlink profile refused" mgmt_cli delete Victor --yes
[ -L "$MGMT_ROOT/Victor" ] || fail "delete removed symlink profile"
assert_eq "symlink profile target untouched" "$(cat "$VICTIM_DIR/profile.json")" 'victim'

# unsafe modes refuse deletion
expect_exit 1 "delete refuses writable dir" mgmt_cli delete Zulu --yes
[ -d "$MGMT_ROOT/Zulu" ] || fail "writable dir refusal removed dir"
expect_exit 1 "delete refuses writable db" mgmt_cli delete Yankee --yes
[ -f "$MGMT_ROOT/Yankee/profile.json" ] || fail "writable db refusal removed db"
expect_exit 1 "delete refuses writable init" mgmt_cli delete Xray --yes
[ -f "$MGMT_ROOT/Xray/init.json" ] || fail "writable init refusal removed init"
chmod 700 "$MGMT_ROOT/Zulu"
chmod 600 "$MGMT_ROOT/Yankee/profile.json"
chmod 600 "$MGMT_ROOT/Xray/init.json"
expect_ok "delete after mode restored" mgmt_cli delete Zulu --yes
expect_ok "delete db after mode restored" mgmt_cli delete Yankee --yes
expect_ok "delete init after mode restored" mgmt_cli delete Xray --yes
[ ! -e "$MGMT_ROOT/Zulu" ] || fail "restored dir not deleted"
expect_ok "delete empty profile dir" mgmt_cli delete Uniform --yes
[ ! -e "$MGMT_ROOT/Uniform" ] || fail "empty profile dir not deleted"

# foreign ownership refusal when running as root
if [ "$(id -u)" = "0" ]; then
  mgmt_cli --profile Owned path >/dev/null
  chown 65534 "$MGMT_ROOT/Owned"
  expect_exit 1 "delete refuses foreign-owned dir" mgmt_cli delete Owned --yes
  [ -d "$MGMT_ROOT/Owned" ] || fail "foreign-owned dir removed"
  chown 0 "$MGMT_ROOT/Owned"
  chown 65534 "$MGMT_ROOT/Owned/profile.json"
  expect_exit 1 "delete refuses foreign-owned db" mgmt_cli delete Owned --yes
  [ -f "$MGMT_ROOT/Owned/profile.json" ] || fail "foreign-owned db removed"
  chown 0 "$MGMT_ROOT/Owned/profile.json"
  expect_ok "delete owned profile after restore" mgmt_cli delete Owned --yes
fi

# unsafe / symlink profile root refused without touching targets
SYM_ROOT_XDG="$TMP/mgmt-sym-xdg"
SYM_ROOT_REAL="$TMP/mgmt-sym-real"
mkdir -p "$SYM_ROOT_XDG/trich" "$SYM_ROOT_REAL/Main"
printf 'root-victim' >"$SYM_ROOT_REAL/Main/profile.json"
ln -s "$SYM_ROOT_REAL" "$SYM_ROOT_XDG/trich/profile"
expect_exit 1 "profiles refuses symlink root" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MGMT_HOME" XDG_CONFIG_HOME="$SYM_ROOT_XDG" "$BIN" profiles --json
assert_contains "symlink root error" "$LAST_ERR" 'symlink'
expect_exit 1 "delete refuses symlink root" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MGMT_HOME" XDG_CONFIG_HOME="$SYM_ROOT_XDG" "$BIN" delete Main --yes
assert_eq "symlink root target untouched" "$(cat "$SYM_ROOT_REAL/Main/profile.json")" 'root-victim'

# secret/token non-leak across management paths
MGMT_SECOUT="$TMP/mgmt-secret.out"
: >"$MGMT_SECOUT"
mgmt_cli_secret path --root >>"$MGMT_SECOUT" 2>&1
mgmt_cli_secret profiles --json >>"$MGMT_SECOUT" 2>&1
mgmt_cli_secret copy Main Secretcopy >>"$MGMT_SECOUT" 2>&1
mgmt_cli_secret --profile Secretcopy get opt visible >>"$MGMT_SECOUT" 2>&1
mgmt_cli_secret delete Secretcopy --yes >>"$MGMT_SECOUT" 2>&1
if grep -q "$MGMT_ENV_SECRET" "$MGMT_SECOUT"; then
  fail "management environment secret printed"
fi
if grep -q "$SECRET_INIT_SENTINEL" "$MGMT_SECOUT"; then
  fail "management init secret printed"
fi
expect_exit 2 "invalid management profile secret not echoed" mgmt_cli_secret delete "$MGMT_ENV_SECRET" --yes
if grep -q "$MGMT_ENV_SECRET" "$LAST_ERR" || grep -q "$MGMT_ENV_SECRET" "$LAST_OUT"; then
  fail "invalid profile name echoed secret"
fi
expect_exit 2 "copy invalid secret name not echoed" mgmt_cli_secret copy "$MGMT_ENV_SECRET" "$MGMT_ENV_SECRET"
if grep -q "$MGMT_ENV_SECRET" "$LAST_ERR" || grep -q "$MGMT_ENV_SECRET" "$LAST_OUT"; then
  fail "invalid copy name echoed secret"
fi
pass "profile delete safety conflicts ownership and secret isolation"

# ---------------------------------------------------------------------------
# global opt store: path, no-create reads, set/get/list/delete, shared layer,
# profile exclusion, --global rejection matrix, safety refusals, non-leak.
# ---------------------------------------------------------------------------

G_HOME="$TMP/global-home"
G_XDG="$TMP/global-xdg"
mkdir -p "$G_HOME"
cli_g() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$G_HOME" XDG_CONFIG_HOME="$G_XDG" "$BIN" "$@"
}
G_DB="$G_XDG/trich/global.json"

# Missing global store: path and reads do not create dir/file.
expect_ok "global path" cli_g --global path
assert_eq "global path output" "$(cat "$LAST_OUT")" "$G_DB"
[ ! -e "$G_XDG/trich" ] || fail "global path created store dir"
expect_ok "global path json" cli_g --global path --json
PATH_JSON="$LAST_OUT" G_DB="$G_DB" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.PATH_JSON, "utf8"))
if (d.scope !== "global" || d.path !== process.env.G_DB) process.exit(1)
if (Object.keys(d).join(",") !== "path,scope") process.exit(1)
' || fail "global path json schema"
expect_ok "global list absent json" cli_g --global list opt --json
assert_contains "global list absent values" "$LAST_OUT" '"values":{}'
expect_exit 1 "global get absent" cli_g --global opt get core.fontSize
[ ! -s "$LAST_OUT" ] || fail "global get absent printed stdout"
expect_ok "global delete absent no-create" cli_g --global opt delete core.fontSize
assert_eq "global delete absent output" "$(cat "$LAST_OUT")" "absent"
[ ! -e "$G_XDG/trich" ] || fail "global reads created store dir"

# Absent DB under an unsafe parent directory: refuse generically, never create,
# and never print values. Group/other-writable (770) and symlink dirs.
G_UNSAFE_XDG="$TMP/global-unsafe-xdg"
G_UNSAFE_DIR="$G_UNSAFE_XDG/trich"
G_UNSAFE_DB="$G_UNSAFE_DIR/global.json"
mkdir -p "$G_UNSAFE_DIR"
chmod 770 "$G_UNSAFE_DIR"
G_ABSENT_SECRET='GLOBAL_ABSENT_SECRET_SENTINEL_8c41'
cli_g_unsafe() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$G_HOME" XDG_CONFIG_HOME="$G_UNSAFE_XDG" "$BIN" "$@"
}
expect_ok "global unsafe dir path" cli_g_unsafe --global path
assert_eq "global unsafe dir path output" "$(cat "$LAST_OUT")" "$G_UNSAFE_DB"
expect_exit 1 "group-writable absent-db dir get refused" cli_g_unsafe --global opt get core.fontSize
assert_contains "group-writable absent-db dir get warning" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "group-writable absent-db dir no secret stderr" "$LAST_ERR" "$G_ABSENT_SECRET"
[ ! -s "$LAST_OUT" ] || fail "group-writable absent-db dir get printed stdout"
expect_exit 1 "group-writable absent-db dir list refused" cli_g_unsafe --global opt list --json
assert_contains "group-writable absent-db dir list warning" "$LAST_ERR" 'global_store_invalid'
[ ! -s "$LAST_OUT" ] || fail "group-writable absent-db dir list printed stdout"
expect_exit 1 "group-writable absent-db dir delete refused" cli_g_unsafe --global opt delete core.fontSize
assert_contains "group-writable absent-db dir delete warning" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "group-writable absent-db dir delete not absent" "$LAST_OUT" 'absent'
expect_exit 1 "group-writable absent-db dir set refused" cli_g_unsafe --global opt set core.fontSize 18
[ ! -e "$G_UNSAFE_DB" ] || fail "unsafe global dir refusal created global.json"
assert_eq "unsafe global dir mode preserved" "$(stat -c '%a' "$G_UNSAFE_DIR")" "770"

G_SYM_XDG="$TMP/global-sym-xdg"
G_SYM_TARGET="$TMP/global-sym-target"
mkdir -p "$G_SYM_XDG" "$G_SYM_TARGET"
chmod 700 "$G_SYM_TARGET"
ln -s "$G_SYM_TARGET" "$G_SYM_XDG/trich"
cli_g_sym() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$G_HOME" XDG_CONFIG_HOME="$G_SYM_XDG" "$BIN" "$@"
}
expect_exit 1 "symlink absent-db dir get refused" cli_g_sym --global opt get core.fontSize
assert_contains "symlink absent-db dir get warning" "$LAST_ERR" 'global_store_invalid'
expect_exit 1 "symlink absent-db dir list refused" cli_g_sym --global opt list --json
assert_contains "symlink absent-db dir list warning" "$LAST_ERR" 'global_store_invalid'
expect_exit 1 "symlink absent-db dir delete refused" cli_g_sym --global opt delete core.fontSize
assert_contains "symlink absent-db dir delete warning" "$LAST_ERR" 'global_store_invalid'
expect_exit 1 "symlink absent-db dir set refused" cli_g_sym --global opt set core.fontSize 18
[ -L "$G_SYM_XDG/trich" ] || fail "symlink global dir refusal replaced link"
[ ! -e "$G_SYM_TARGET/global.json" ] || fail "symlink global dir refusal created target global.json"

# Existing safe 0700 directory with absent DB stays healthy absent/no-create.
G_SAFE_XDG="$TMP/global-safe-xdg"
mkdir -p "$G_SAFE_XDG/trich"
chmod 700 "$G_SAFE_XDG/trich"
cli_g_safe() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$G_HOME" XDG_CONFIG_HOME="$G_SAFE_XDG" "$BIN" "$@"
}
expect_ok "safe absent-db dir list" cli_g_safe --global opt list --json
assert_contains "safe absent-db dir list empty" "$LAST_OUT" '"values":{}'
assert_not_contains "safe absent-db dir no warning" "$LAST_ERR" 'global_store_invalid'
[ ! -e "$G_SAFE_XDG/trich/global.json" ] || fail "safe absent-db list created global.json"

# Home fallback path (no XDG).
expect_ok "global home fallback path" env -u TRICH_NATIVE_PROFILE_DIR -u XDG_CONFIG_HOME HOME="$G_HOME" "$BIN" --global path
assert_eq "global home fallback output" "$(cat "$LAST_OUT")" "$G_HOME/.config/trich/global.json"
[ ! -e "$G_HOME/.config/trich" ] || fail "global home path created store dir"

# set creates the store safely with dir 0700 and file 0600.
expect_ok "global set creates" cli_g --global opt set core.fontSize 18
assert_eq "global set output" "$(cat "$LAST_OUT")" "ok"
[ -d "$G_XDG/trich" ] || fail "global set missing dir"
[ -f "$G_DB" ] || fail "global set missing db"
assert_eq "global dir mode 0700" "$(stat -c '%a' "$G_XDG/trich")" "700"
assert_eq "global db mode 0600" "$(stat -c '%a' "$G_DB")" "600"
assert_eq "global dir owner" "$(stat -c '%u' "$G_XDG/trich")" "$(id -u)"
assert_eq "global db owner" "$(stat -c '%u' "$G_DB")" "$(id -u)"
[ -L "$G_DB" ] && fail "global db must not be a symlink"

expect_ok "global set nested" cli_g --global opt set code.mounts.extra '[{"path":"~/g","value":0}]'
expect_ok "global set string flag" cli_g --global --string opt set core.theme.mode light
expect_ok "global get string" cli_g --global opt get core.theme.mode
assert_eq "global get string value" "$(cat "$LAST_OUT")" '"light"'
expect_ok "global get object" cli_g --global get opt code.mounts.extra
assert_eq "global get object value" "$(cat "$LAST_OUT")" '[{"path":"~/g","value":0}]'
expect_ok "global get json" cli_g --global opt get --json core.fontSize
G_GET_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.G_GET_JSON, "utf8"))
if (d.scope !== "global" || d.type !== "opt" || d.key !== "core.fontSize" || d.value !== 18)
  process.exit(1)
if (Object.hasOwn(d, "profile")) process.exit(1)
' || fail "global get json schema"
expect_ok "global list json" cli_g --global opt list --json
cp "$LAST_OUT" "$TMP/global-list1.json"
expect_ok "global list json deterministic" cli_g --global opt list --json
cmp -s "$TMP/global-list1.json" "$LAST_OUT" || fail "global list json not deterministic"
G_LIST_JSON="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.G_LIST_JSON, "utf8"))
const keys = Object.keys(d.values)
if (d.scope !== "global" || d.type !== "opt") process.exit(1)
if (keys.join(",") !== [...keys].sort().join(",")) process.exit(1)
if (d.values["core.fontSize"] !== 18 || d.values["core.theme.mode"] !== "light") process.exit(1)
' || fail "global list json values"
expect_ok "global list human" cli_g --global list opt
assert_contains "global list human key" "$LAST_OUT" 'core.fontSize	18'
expect_ok "global opt alias set" cli_g --global opt set ruler.col 80
expect_ok "global delete" cli_g --global opt delete ruler.col
assert_eq "global delete output" "$(cat "$LAST_OUT")" "deleted"
expect_exit 1 "global get deleted" cli_g --global opt get ruler.col
expect_ok "global delete absent idempotent" cli_g --global delete --json opt ruler.col
assert_contains "global delete absent json" "$LAST_OUT" '"deleted":false'
expect_exit 2 "global malformed value rejected" cli_g --global opt set keep '{bad'
expect_ok "global existing survives malformed" cli_g --global opt get core.fontSize
assert_eq "global malformed kept value" "$(cat "$LAST_OUT")" "18"

# Two profiles share one global value; profile override wins locally; deleting
# the profile key leaves global intact for fallback.
expect_ok "profile A override" cli_g --profile Work opt set core.fontSize 21
expect_ok "profile A get" cli_g --profile Work opt get core.fontSize
assert_eq "profile A override value" "$(cat "$LAST_OUT")" "21"
expect_exit 1 "profile B has no override" cli_g --profile Home opt get core.fontSize
expect_ok "global still shared" cli_g --global opt get core.fontSize
assert_eq "global shared value" "$(cat "$LAST_OUT")" "18"
expect_ok "delete profile A override" cli_g --profile Work opt delete core.fontSize
expect_exit 1 "profile A override gone" cli_g --profile Work opt get core.fontSize
expect_ok "global remains after profile delete" cli_g --global opt get core.fontSize
assert_eq "global remains value" "$(cat "$LAST_OUT")" "18"
expect_ok "global list ignores profiles" cli_g --global list opt --json
G_LIST2="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.G_LIST2, "utf8"))
if (d.values.ruler) process.exit(1)
if (d.values["core.fontSize"] !== 18) process.exit(1)
' || fail "global list contaminated by profile"

# profiles/profile list never list the global store; management cannot touch it.
expect_ok "profiles excludes global" cli_g profiles --json
G_PROFILES="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.G_PROFILES, "utf8"))
const names = d.profiles.map(p => p.name)
if (names.includes("global") || names.includes("Global")) process.exit(1)
if (names.includes("Main")) process.exit(1)
if (!names.includes("Work") || !names.includes("Home")) process.exit(1)
' || fail "profiles listed global store"
expect_ok "profile list excludes global" cli_g profile list
if grep -Eq '(^|\t)Global([\t]|$)' "$LAST_OUT"; then
  fail "profile list human listed global"
fi
expect_exit 1 "cannot delete global as profile" cli_g delete Global --yes
[ -f "$G_DB" ] || fail "attempted profile delete removed global store"
expect_exit 1 "cannot copy global as profile" cli_g copy Global Beta
expect_exit 2 "global delete-profile rejected" cli_g --global delete-profile Work --yes
expect_exit 2 "global copy rejected" cli_g --global copy Work Home2

# --global argument rejection matrix.
expect_exit 2 "--global+--profile rejected" cli_g --global --profile Work opt list
expect_exit 2 "--global+--profile Main rejected" cli_g --global --profile Main opt list
expect_exit 2 "--global+--profile-dir rejected" cli_g --global --profile-dir "$TMP/p" opt list
expect_exit 2 "--global state list rejected" cli_g --global state list
expect_exit 2 "--global get state rejected" cli_g --global get state mode
expect_exit 2 "--global set state rejected" cli_g --global set state mode '"x"'
expect_exit 2 "--global delete state rejected" cli_g --global delete state mode
expect_exit 2 "--global profiles rejected" cli_g --global profiles
expect_exit 2 "--global profile list rejected" cli_g --global profile list
expect_exit 2 "--global list no type rejected" cli_g --global list
expect_exit 2 "--global list profiles rejected" cli_g --global list profiles
expect_exit 2 "--global window rejected" cli_g --global window
expect_exit 2 "--global path --root rejected" cli_g --global path --root
expect_exit 2 "--global no command rejected" cli_g --global

# Safety refusals: unsafe modes, symlink, corrupt db. Errors stay generic and
# never echo option values.
G_SECRET='GLOBAL_OPT_SECRET_SENTINEL_5f2d'
expect_ok "seed global secret" cli_g --global --string opt set auth.secret "$G_SECRET"
chmod 660 "$G_DB"
expect_exit 1 "group-writable global get refused" cli_g --global opt get auth.secret
assert_not_contains "unsafe global get no value" "$LAST_OUT" "$G_SECRET"
assert_not_contains "unsafe global get no value err" "$LAST_ERR" "$G_SECRET"
expect_exit 1 "group-writable global set refused" cli_g --global opt set core.fontSize 19
chmod 600 "$G_DB"
chmod 770 "$G_XDG/trich"
expect_exit 1 "group-writable global dir list refused" cli_g --global opt list
expect_exit 1 "group-writable global dir set refused" cli_g --global opt set core.fontSize 19
chmod 700 "$G_XDG/trich"
chmod 600 "$G_DB"
cp "$G_DB" "$TMP/global-target.db"
chmod 600 "$TMP/global-target.db"
rm -f "$G_DB"
ln -s "$TMP/global-target.db" "$G_DB"
expect_exit 1 "symlink global get refused" cli_g --global opt get core.fontSize
expect_exit 1 "symlink global set refused" cli_g --global opt set core.fontSize 19
assert_contains "symlink global error" "$LAST_ERR" 'symlink'
[ -L "$G_DB" ] || fail "symlink refusal replaced link"
rm -f "$G_DB"
cp "$TMP/global-target.db" "$G_DB"
chmod 600 "$G_DB"
printf 'corrupt GLOBAL_OPT_SECRET_SENTINEL_5f2d garbage' >"$G_DB"
chmod 600 "$G_DB"
expect_exit 1 "corrupt global get refused" cli_g --global opt list
assert_contains "corrupt global warning code" "$LAST_ERR" 'global_store_invalid'
assert_not_contains "corrupt global no value leak" "$LAST_ERR" "$G_SECRET"
assert_not_contains "corrupt global no value stdout" "$LAST_OUT" "$G_SECRET"
expect_exit 1 "corrupt global set refused" cli_g --global opt set core.fontSize 19
assert_not_contains "corrupt set no value leak" "$LAST_ERR" "$G_SECRET"
rm -f "$G_DB"
expect_ok "recreate global after corrupt removed" cli_g --global opt set core.fontSize 18
expect_ok "recreated global value" cli_g --global opt get core.fontSize
assert_eq "recreated global value check" "$(cat "$LAST_OUT")" "18"
pass "global opt store path, shared layer, rejection matrix, safety, non-leak"


# ---------------------------------------------------------------------------
# option schema: known option type/range/enum/array validation for profile and
# global opt set, unknown keys still allowed, --string/--json compatibility,
# structured non-zero errors with no value echo.
# ---------------------------------------------------------------------------
SCH_HOME="$TMP/schema-home"
SCH_XDG="$TMP/schema-xdg"
mkdir -p "$SCH_HOME"
sch_profile() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SCH_HOME" XDG_CONFIG_HOME="$SCH_XDG" "$BIN" "$@"
}
SCH_SECRET='SCHEMA_INVALID_SECRET_4a92'
expect_ok "schema valid fontSize profile" sch_profile opt set core.fontSize 18
expect_ok "schema valid fontSize global" sch_profile --global opt set core.fontSize 18
expect_ok "schema valid theme string profile" sch_profile --string opt set core.theme.mode light
expect_ok "schema valid theme json global" sch_profile --global opt set core.theme.mode '"dark"'
expect_ok "schema valid bool profile" sch_profile opt set core.throwOnWarn.enabled true
expect_ok "schema valid bool global" sch_profile --global opt set core.throwOnWarn.enabled false
expect_ok "schema valid minimap type" sch_profile opt set minimap.enabled false
expect_ok "schema valid minimap text" sch_profile --string opt set minimap.text.type characters
expect_ok "schema valid ruler" sch_profile opt set ruler.col 80
expect_ok "schema valid ruler enabled profile" sch_profile opt set ruler.enabled false
expect_ok "schema valid ruler enabled global" sch_profile --global opt set ruler.enabled true
expect_ok "schema valid pr dirs" sch_profile opt set core.vc.github.pr.dirs '{"o/r":"/tmp/p"}'
expect_ok "schema valid mounts" sch_profile opt set code.mounts.extra '["/mnt/a",{"path":"~/b","ro":1,"value":0}]'
expect_ok "schema valid agent" sch_profile --string opt set code.agent planner
expect_ok "schema valid provider agent" sch_profile --string opt set code.provider.agent builder
expect_ok "schema valid model agent" sch_profile --string opt set code.model.agent deepseek/test
expect_ok "schema valid variant agent" sch_profile --string opt set code.variant.agent fast
expect_ok "schema valid thinking" sch_profile --string opt set code.thinking full
expect_ok "schema valid query prefix" sch_profile --string opt set query.search.url.prefix 'https://x/?q='
expect_ok "schema valid query local" sch_profile --string opt set query.model.local tiny
expect_ok "schema valid top interval" sch_profile opt set top.intervalMs 500
expect_ok "schema valid top sort key" sch_profile --string opt set top.sort.field mem_pct
expect_ok "schema valid top sort dir" sch_profile --string opt set top.sort.direction asc
expect_ok "schema valid top command mode" sch_profile --string opt set top.commandMode comm
expect_ok "schema valid top show per cpu" sch_profile opt set top.showPerCpu false
expect_ok "schema valid top show mem lines" sch_profile opt set top.showMemLines false
expect_ok "schema valid top hidden columns" sch_profile opt set top.hiddenColumns '["rss_bytes","shr_bytes"]'
expect_ok "schema valid top units" sch_profile --string opt set top.units bytes
expect_ok "schema valid symbols cache" sch_profile opt set symbols.cache.enabled false
expect_ok "schema valid symbols providers" sch_profile opt set symbols.providers '["index","tags"]'
expect_ok "schema valid symbols lsp enabled" sch_profile opt set symbols.lsp.enabled true
expect_ok "schema valid symbols lsp struct" sch_profile opt set symbols.lsp '{"providers":["lsp"],"timeout_ms":500}'
expect_ok "schema symbols.order alias preserved" sch_profile opt set symbols.order '["tags"]'
expect_ok "schema unknown int allowed" sch_profile opt set custom.unknown 42
expect_ok "schema unknown object allowed" sch_profile --global opt set custom.global.unknown '{"a":[1,2]}'
expect_ok "schema unknown secret string allowed" sch_profile --string opt set auth.secret "$SCH_SECRET"
expect_ok "schema get unknown" sch_profile opt get custom.unknown
expect_ok "schema json envelope valid" sch_profile opt set --json core.fontSize 19
assert_contains "schema json value" "$LAST_OUT" '"value":19'

# shellcheck disable=SC2089
for bad_cmd in \
  'opt set core.fontSize "bad"' \
  'opt set core.fontSize 5' \
  'opt set core.fontSize 129' \
  'opt set core.fontSize 18.5' \
  '--string opt set core.fontSize 18' \
  'opt set core.theme.mode "plaid"' \
  'opt set core.throwOnWarn.enabled 1' \
  'opt set minimap.enabled "true"' \
  'opt set --string minimap.text.type simple' \
  'opt set ruler.col "80"' \
  'opt set ruler.enabled "true"' \
  'opt set core.vc.github.pr.dirs []' \
  'opt set core.vc.github.pr.dirs "{\"o/r\":7}"' \
  'opt set code.mounts.extra "not-array"' \
  'opt set code.mounts.extra [{"path":"relative"}]' \
  'opt set code.mounts.extra [{"path":"/ok","ro":2}]' \
  'opt set code.mounts.extra [{"path":"/"}]' \
  'opt set code.mounts.extra [{"path":"/tmp/.."}]' \
  'opt set code.agent 7' \
  'opt set code.provider.agent 7' \
  '--string opt set code.thinking bogus' \
  'opt set query.model.local false' \
  'opt set top.intervalMs 99' \
  'opt set top.intervalMs 60001' \
  'opt set top.intervalMs 500.5' \
  'opt set top.sort.field "not_a_key"' \
  '--string opt set top.sort.direction sideways' \
  '--string opt set top.commandMode raw' \
  'opt set top.showPerCpu 1' \
  'opt set top.showMemLines "true"' \
  'opt set top.hiddenColumns ["pid","bogus"]' \
  'opt set top.hiddenColumns "pid"' \
  '--string opt set top.units mib' \
  'opt set symbols.cache.enabled 1' \
  'opt set symbols.lsp.enabled "true"' \
  'opt set symbols.providers "lsp"' \
  'opt set symbols.lsp []'
do
  set +e
  # shellcheck disable=SC2086,SC2090
  sch_profile $bad_cmd >"$LAST_OUT" 2>"$LAST_ERR"
  got=$?
  set -e
  [ "$got" -ne 0 ] || fail "schema invalid profile [$bad_cmd] unexpectedly succeeded"
  assert_contains "schema invalid code [$bad_cmd]" "$LAST_ERR" 'option_value_invalid'
  assert_not_contains "schema invalid stdout [$bad_cmd]" "$LAST_OUT" "$SCH_SECRET"
done

# Global validation refuses before creating a missing store and never echoes.
SCH_G2_XDG="$TMP/schema-xdg-g2"
sch_global2() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SCH_HOME" XDG_CONFIG_HOME="$SCH_G2_XDG" "$BIN" --global "$@"
}
expect_exit 2 "schema invalid global fontSize" sch_global2 opt set core.fontSize '"'"$SCH_SECRET"'"'
assert_contains "schema invalid global code" "$LAST_ERR" 'option_value_invalid'
assert_not_contains "schema invalid global stderr no value" "$LAST_ERR" "$SCH_SECRET"
assert_not_contains "schema invalid global stdout no value" "$LAST_OUT" "$SCH_SECRET"
[ ! -s "$LAST_OUT" ] || fail "schema invalid global printed stdout"
[ ! -e "$SCH_G2_XDG/trich/global.json" ] || fail "schema invalid global set created global.json"
expect_exit 2 "schema invalid global enum" sch_global2 opt set core.theme.mode '"'"$SCH_SECRET"'"'
assert_not_contains "schema invalid global enum no value" "$LAST_ERR" "$SCH_SECRET"
expect_exit 2 "schema invalid global int type" sch_global2 opt set ruler.col '"80"'
assert_contains "schema invalid global int code" "$LAST_ERR" 'option_value_invalid'
expect_ok "schema valid global creates" sch_global2 opt set core.fontSize 20
expect_ok "schema invalid profile leaves value" sch_profile opt get core.fontSize
assert_eq "schema value preserved" "$(cat "$LAST_OUT")" "19"
expect_exit 2 "schema invalid profile secret value no leak" \
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SCH_HOME" XDG_CONFIG_HOME="$SCH_XDG" \
  "$BIN" opt set core.fontSize "\"$SCH_SECRET\""
assert_not_contains "schema secret no stderr leak" "$LAST_ERR" "$SCH_SECRET"
assert_not_contains "schema secret no stdout leak" "$LAST_OUT" "$SCH_SECRET"
pass "option schema validation profile/global, unknown keys, no value leak"

echo "check: PASS trich-profile"
