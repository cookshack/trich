#!/usr/bin/env bash
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
BIN="$HERE/trich-init"
MOD="$HERE/trich-init.mjs"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-init-check.$$"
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

render_last() {
  echo "--- stdout" >&2
  cat "$LAST_OUT" >&2 || true
  echo "--- stderr" >&2
  cat "$LAST_ERR" >&2 || true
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
    render_last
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
    fail "$label (missing [$needle])"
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

assert_empty() {
  label=$1
  file=$2
  if [ -s "$file" ]; then
    render_last
    fail "$label (expected empty file $file)"
  fi
}

tree_snapshot() {
  (cd "$1" && find . -printf '%y %m %s %T@ %P\n' | LC_ALL=C sort)
}

write_init() {
  path=$1
  mkdir -p "$(dirname -- "$path")"
  cat >"$path"
  chmod 600 "$path"
}

node --check "$MOD"
bash -n "$BIN" "$0"
pass "syntax"

# ---------------------------------------------------------------------------
# help and CLI argument errors
# ---------------------------------------------------------------------------

expect_ok "help --help" "$BIN" --help
assert_contains "help usage" "$LAST_OUT" 'usage: trich-init'
assert_contains "help schema" "$LAST_OUT" 'trich-init/v1'
assert_contains "help option profile" "$LAST_OUT" '--profile NAME'
assert_contains "help option profile-dir" "$LAST_OUT" '--profile-dir DIR'
assert_contains "help option init" "$LAST_OUT" '--init FILE'
assert_contains "help option json" "$LAST_OUT" '--json'
assert_contains "help option quiet" "$LAST_OUT" '--quiet'
assert_contains "help option check" "$LAST_OUT" '--check'
for needle in 'Opt.set' 'go(' 'bind(' 'Em.on' 'place(' 'Place.add' 'Cmd.add' 'Pane.open' 'root(' 'init_missing' 'unsupported_command' 'trich-init/v1'; do
  assert_contains "help documents $needle" "$LAST_OUT" "$needle"
done
expect_ok "help -h" "$BIN" -h
expect_ok "help positional" "$BIN" help
expect_ok "help ignores invalid profile" "$BIN" --profile bad --help
expect_exit 2 "unknown option" "$BIN" --no-such-option
assert_contains "unknown option human error" "$LAST_ERR" 'trich-init: error: invalid_arguments'
assert_contains "unknown option try help" "$LAST_ERR" 'try --help'
expect_exit 2 "unknown option json" "$BIN" --json --no-such-option
assert_contains "unknown option structured error" "$LAST_ERR" '"code":"invalid_arguments"'
assert_contains "unknown option structured schema" "$LAST_ERR" '"schema":"trich-init/v1"'
assert_empty "unknown option stdout" "$LAST_OUT"
expect_exit 2 "missing profile value" "$BIN" --profile
expect_exit 2 "missing profile-dir value" "$BIN" --profile-dir
expect_exit 2 "missing init value" "$BIN" --init
expect_exit 2 "unexpected positional" "$BIN" extra
expect_exit 2 "unexpected positional after --" "$BIN" -- extra
expect_exit 2 "help with extra positional" "$BIN" help extra
expect_exit 2 "double json form" "$BIN" --json=1

for bad in main MAIN Main1 A aa Main- " Main" Main_ Aaa1 ""; do
  expect_exit 2 "reject invalid profile [$bad]" "$BIN" --profile "$bad" --json
  assert_contains "invalid profile code [$bad]" "$LAST_ERR" '"code":"invalid_profile"'
done
expect_exit 2 "reject empty profile-dir" "$BIN" --profile-dir "" --json
assert_contains "empty profile-dir code" "$LAST_ERR" '"code":"invalid_profile_dir"'
expect_exit 2 "reject empty init path" "$BIN" --init "" --json
assert_contains "empty init path code" "$LAST_ERR" '"code":"invalid_init_path"'

SECRET_CLI='SECRET_CLI_SENTINEL'
expect_exit 2 "reject newline in profile-dir" "$BIN" --profile-dir "bad
$SECRET_CLI" --json
assert_contains "newline profile-dir code" "$LAST_ERR" '"code":"invalid_profile_dir"'
assert_not_contains "newline profile-dir stdout leak" "$LAST_OUT" "$SECRET_CLI"
assert_not_contains "newline profile-dir stderr leak" "$LAST_ERR" "$SECRET_CLI"
expect_exit 2 "reject tab in init path" "$BIN" --init "bad	$SECRET_CLI" --json
assert_contains "tab init path code" "$LAST_ERR" '"code":"invalid_init_path"'
assert_not_contains "tab init path stdout leak" "$LAST_OUT" "$SECRET_CLI"
assert_not_contains "tab init path stderr leak" "$LAST_ERR" "$SECRET_CLI"
pass "help and CLI argument errors"

# ---------------------------------------------------------------------------
# missing init, defaults, profile dir overrides, no writes
# ---------------------------------------------------------------------------

MISS="$TMP/missing"
MISS_HOME="$MISS/home"
MISS_XDG="$MISS/xdg"
mkdir -p "$MISS_HOME"
export MISS_JSON="$MISS/missing.json"
export MISS_HOME MISS_XDG

expect_ok "missing init json" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --json
cp "$LAST_OUT" "$MISS_JSON"
[ ! -e "$MISS_XDG" ] || fail "missing init created XDG tree"
[ ! -e "$MISS_HOME/.config" ] || fail "missing init created home config"
node --input-type=module -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.MISS_JSON, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
const keys = Object.keys(data).join(",")
if (keys !== "bindings,commands,init_file,options,places,profile,roots,schema,warnings") fail("top-level keys " + keys)
if (data.schema !== "trich-init/v1") fail("schema")
if (data.profile !== "Main") fail("profile")
if (data.init_file !== process.env.MISS_XDG + "/trich/profile/Main/init.mjs") fail("init_file")
if (JSON.stringify(data.options) !== "{}") fail("options")
for (const f of [ "commands", "bindings", "places", "roots" ]) if (JSON.stringify(data[f]) !== "[]") fail(f)
if (JSON.stringify(data.warnings) !== "[{\"code\":\"init_missing\"}]") fail("warnings")
' || fail "missing init json contract"

expect_ok "missing init human" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN"
assert_contains "missing human profile" "$LAST_OUT" 'profile: Main'
assert_contains "missing human init" "$LAST_OUT" "init: $MISS_XDG/trich/profile/Main/init.mjs"
assert_contains "missing human options count" "$LAST_OUT" 'options: 0'
assert_contains "missing human commands count" "$LAST_OUT" 'commands: 0'
assert_contains "missing human binding count" "$LAST_OUT" 'bindings: 0'
assert_contains "missing human places count" "$LAST_OUT" 'places: 0'
assert_contains "missing human roots count" "$LAST_OUT" 'roots: 0'
assert_contains "missing human warning" "$LAST_OUT" 'warning: init_missing'
assert_empty "missing human no stderr" "$LAST_ERR"

expect_ok "missing init quiet" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --quiet
assert_empty "quiet suppresses human stdout" "$LAST_OUT"
assert_empty "quiet no stderr" "$LAST_ERR"
expect_ok "missing init check json" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --check --json
cmp -s "$MISS_JSON" "$LAST_OUT" || fail "missing --check json differs"
[ ! -e "$MISS_XDG" ] || fail "missing --check created XDG tree"

expect_ok "missing --init override" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --profile-dir "$MISS/newprofile" --init "$MISS/no-init.mjs" --json
assert_contains "missing init override warning" "$LAST_OUT" '{"code":"init_missing"}'
[ ! -e "$MISS/newprofile" ] || fail "missing --init created profile dir"

expect_ok "named profile missing init" env -u TRICH_NATIVE_PROFILE_DIR HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --profile Work --json
assert_contains "named profile init path" "$LAST_OUT" '"init_file":"'$MISS_XDG'/trich/profile/Work/init.mjs"'
[ ! -e "$MISS_XDG" ] || fail "named missing created XDG tree"

expect_ok "home fallback missing init" env -u TRICH_NATIVE_PROFILE_DIR -u XDG_CONFIG_HOME HOME="$MISS_HOME" "$BIN" --json
assert_contains "home fallback init path" "$LAST_OUT" '"init_file":"'$MISS_HOME'/.config/trich/profile/Main/init.mjs"'
[ ! -e "$MISS_HOME/.config" ] || fail "home fallback created config dir"

expect_ok "empty TRICH_NATIVE_PROFILE_DIR falls back" env TRICH_NATIVE_PROFILE_DIR="" HOME="$MISS_HOME" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --json
assert_contains "empty env falls back path" "$LAST_OUT" '"init_file":"'$MISS_XDG'/trich/profile/Main/init.mjs"'
[ ! -e "$MISS_XDG" ] || fail "empty env fallback created tree"
pass "missing init and defaults"

ENV_DIR="$TMP/envprof"
ARG_DIR="$TMP/argprof"
mkdir -m 700 -p "$ENV_DIR" "$ARG_DIR"
write_init "$ENV_DIR/init.mjs" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('source.opt', 'env')
}
INIT_EOF
write_init "$ARG_DIR/init.mjs" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('source.opt', 'arg')
}
INIT_EOF

export ENV_DIR ARG_DIR T_HOME="$TMP/home" T_XDG="$TMP/xdg"
mkdir -p "$T_HOME" "$T_XDG"

expect_ok "env profile dir override" env -u XDG_CONFIG_HOME HOME="$T_HOME" TRICH_NATIVE_PROFILE_DIR="$ENV_DIR" "$BIN" --json
assert_contains "env profile init path" "$LAST_OUT" '"init_file":"'$ENV_DIR'/init.mjs"'
assert_contains "env profile option" "$LAST_OUT" '"source.opt":"env"'
[ ! -e "$ENV_DIR/profile.db" ] || fail "env profile db created"
[ ! -e "$ENV_DIR/profile.db-wal" ] || fail "env profile db wal created"

expect_ok "arg profile-dir overrides env" env -u XDG_CONFIG_HOME HOME="$T_HOME" TRICH_NATIVE_PROFILE_DIR="$ENV_DIR" "$BIN" --profile-dir "$ARG_DIR" --json
assert_contains "arg profile init path" "$LAST_OUT" '"init_file":"'$ARG_DIR'/init.mjs"'
assert_contains "arg profile option" "$LAST_OUT" '"source.opt":"arg"'
[ ! -e "$ARG_DIR/profile.db" ] || fail "arg profile db created"

expect_ok "equals form profile-dir" env -u XDG_CONFIG_HOME HOME="$T_HOME" TRICH_NATIVE_PROFILE_DIR="$ENV_DIR" "$BIN" "--profile-dir=$ARG_DIR" --json
assert_contains "equals profile init path" "$LAST_OUT" '"init_file":"'$ARG_DIR'/init.mjs"'

expect_ok "profile name with env dir uses env dir" env -u XDG_CONFIG_HOME HOME="$T_HOME" TRICH_NATIVE_PROFILE_DIR="$ENV_DIR" "$BIN" --profile Work --json
assert_contains "env dir profile field" "$LAST_OUT" '"profile":"Work"'
assert_contains "env dir init path" "$LAST_OUT" '"init_file":"'$ENV_DIR'/init.mjs"'
[ ! -e "$T_HOME/.config" ] || fail "env override created home config"
[ ! -e "$T_XDG/trich" ] || fail "env override created XDG tree"
pass "profile dir env/arg precedence"

# ---------------------------------------------------------------------------
# user-like init fixture, options, commands, bindings, places, paths, roots
# ---------------------------------------------------------------------------

PROF_DIR="$T_XDG/trich/profile/Main"
mkdir -p "$PROF_DIR" "$T_HOME/src/trich/css" "$T_HOME/src/infra" "$T_HOME/src/sync" "$T_HOME/foo" "$T_HOME/src" "$T_HOME/4"
chmod 700 "$PROF_DIR"
printf 'READ_ONLY_PROFILE_DB\n' >"$PROF_DIR/profile.db"
chmod 600 "$PROF_DIR/profile.db"
printf 'readme\n' >"$T_HOME/src/trich/README.md"
chmod 600 "$T_HOME/src/trich/README.md"

write_init "$PROF_DIR/init.mjs" <<'INIT_EOF'
export function init(api) {
  const { Opt, go, bind, place, Em, Place, Cmd, Pane, root } = api

  const mounts = [ { path: '~/4', value: 0 }, { path: '~/src/infra', value: 0 }, { path: '~/src/sync' } ]
  Opt.set('code.mounts.extra', mounts)
  mounts.push({ path: '~/mutated' })
  Opt.set('z.opt', 1)
  Opt.set('a.opt', { z: 9, a: 1 })
  Opt.set('a.opt', { z: 10, a: 2 })

  go('C-c d', 'go dot', '~/src/trich')
  go('A-g c', 'go config', ':foo')
  go('A-g 0', 'go tmp', '/tmp/')
  go('C-c ;', 'go css', '~/src/trich/css/')
  go('C-x C-f', 'go readme', '~/src/trich/README.md')
  go('A-%', 'go homefoo', 'home:foo')
  go('F8', 'go f8', '~')
  go('C-c C', 'go upper', '~/src/sync')

  go('C-c o', 'go replace', '~/src/trich')
  go('A-g r', 'go replace', ':foo')
  bind('C-c o', 'go replace')

  bind('C-c b', 'goto line')
  Em.on('C-c e', 'go dot')
  bind('C-c e', 'go config')

  go('  C-c   q  ', 'go spaces', '~/src')

  place('Mark', '~/src/trich', 'C-c m')
  Place.add('Other', ':foo')

  Cmd.add('go cmd dot', () => Pane.open('~/src/trich'))
  bind('C-c z', 'go cmd dot')

  root('~/src')
  go('F9', 'go missing', '~/missing/thing')
}
INIT_EOF

SNAPSHOT_BEFORE=$(tree_snapshot "$T_XDG")
export CHECK_JSON="$TMP/user.json"
expect_ok "user-like init json" env -u TRICH_NATIVE_PROFILE_DIR HOME="$T_HOME" XDG_CONFIG_HOME="$T_XDG" "$BIN" --json
cp "$LAST_OUT" "$CHECK_JSON"
assert_empty "user-like init no stderr" "$LAST_ERR"
expect_ok "user-like init json deterministic" env -u TRICH_NATIVE_PROFILE_DIR HOME="$T_HOME" XDG_CONFIG_HOME="$T_XDG" "$BIN" --json
cmp -s "$CHECK_JSON" "$LAST_OUT" || fail "user-like json changed between runs"
expect_ok "user-like init check json" env -u TRICH_NATIVE_PROFILE_DIR HOME="$T_HOME" XDG_CONFIG_HOME="$T_XDG" "$BIN" --check --json
cmp -s "$CHECK_JSON" "$LAST_OUT" || fail "user-like --check json differs"
expect_ok "user-like init json quiet" env -u TRICH_NATIVE_PROFILE_DIR HOME="$T_HOME" XDG_CONFIG_HOME="$T_XDG" "$BIN" --json --quiet
cmp -s "$CHECK_JSON" "$LAST_OUT" || fail "user-like --json --quiet differs"
SNAPSHOT_AFTER=$(tree_snapshot "$T_XDG")
assert_eq "user-like init made no writes" "$SNAPSHOT_AFTER" "$SNAPSHOT_BEFORE"
[ ! -e "$PROF_DIR/profile.db-wal" ] || fail "profile db wal created"
assert_eq "existing profile db untouched" "$(cat "$PROF_DIR/profile.db")" 'READ_ONLY_PROFILE_DB'

export T_HOME T_XDG TMP
node --input-type=module -e '
import Fs from "node:fs"
import Path from "node:path"
const data = JSON.parse(Fs.readFileSync(process.env.CHECK_JSON, "utf8"))
const home = process.env.T_HOME
const fail = m => { console.error("assert: " + m); process.exit(1) }
const cmp = (a, b) => a < b ? -1 : a > b ? 1 : 0
const rp = p => Fs.realpathSync(p)

function checkKeys(v, label) {
  if (Array.isArray(v)) {
    v.forEach((item, i) => checkKeys(item, label + "[" + i + "]"))
    return
  }
  if (v === null || typeof v !== "object") return
  const keys = Object.keys(v)
  const sorted = [ ...keys ].sort(cmp)
  if (keys.join("\0") !== sorted.join("\0")) fail("unsorted object keys at " + label + ": " + keys.join(","))
  for (const k of keys) checkKeys(v[k], label + "." + k)
}
checkKeys(data, "root")
const topKeys = Object.keys(data).join(",")
if (topKeys !== "bindings,commands,init_file,options,places,profile,roots,schema,warnings") fail("top keys " + topKeys)
if (data.schema !== "trich-init/v1") fail("schema")
if (data.profile !== "Main") fail("profile")
if (data.init_file !== Path.join(process.env.T_XDG, "trich/profile/Main/init.mjs")) fail("init_file")

if (Object.keys(data.options).join(",") !== "a.opt,code.mounts.extra,z.opt") fail("option key order")
if (JSON.stringify(data.options["code.mounts.extra"]) !== JSON.stringify([
  { path: "~/4", value: 0 },
  { path: "~/src/infra", value: 0 },
  { path: "~/src/sync" }
])) fail("code.mounts.extra deep clone/order")
if (JSON.stringify(data.options["a.opt"]) !== "{\"a\":2,\"z\":10}") fail("a.opt last wins/order")
if (data.options["z.opt"] !== 1) fail("z.opt")

const cmds = Object.fromEntries(data.commands.map(c => [ c.name, c ]))
if (data.commands.length !== 13) fail("command count " + data.commands.length)
for (let i = 1; i < data.commands.length; i++) if (cmp(data.commands[i-1].name, data.commands[i].name) >= 0) fail("commands sorted")
for (const c of data.commands) {
  const ck = Object.keys(c).join(",")
  if (ck !== "description,key,kind,name,path,place,resolved_path") fail("command keys " + ck)
  if (c.kind !== "go") fail("command kind")
}
const dot = cmds["go dot"]
if (dot.key !== "C-c d" || dot.path !== "~/src/trich" || dot.resolved_path !== rp(home + "/src/trich") ||
    dot.description !== "Open ~/src/trich" || dot.place !== false) fail("go dot")
const config = cmds["go config"]
if (config.key !== "A-g c" || config.path !== ":foo" || config.resolved_path !== rp(home + "/foo") ||
    config.description !== "Open :foo") fail("go config")
const tmpc = cmds["go tmp"]
if (tmpc.key !== "A-g 0" || tmpc.path !== "/tmp/" || tmpc.resolved_path !== rp("/tmp") ||
    tmpc.description !== "Open /tmp/") fail("go tmp")
const css = cmds["go css"]
if (css.key !== "C-c ;" || css.path !== "~/src/trich/css/" || css.resolved_path !== rp(home + "/src/trich/css")) fail("go css")
const readme = cmds["go readme"]
if (readme.key !== "C-x C-f" || readme.resolved_path !== rp(home + "/src/trich/README.md")) fail("go readme")
const homefoo = cmds["go homefoo"]
if (homefoo.key !== "A-%" || homefoo.path !== "home:foo" || homefoo.resolved_path !== rp(home + "/foo")) fail("go homefoo")
const f8 = cmds["go f8"]
if (f8.key !== "F8" || f8.path !== "~" || f8.resolved_path !== rp(home)) fail("go f8")
const upper = cmds["go upper"]
if (upper.key !== "C-c C" || upper.resolved_path !== rp(home + "/src/sync")) fail("go upper")
const replace = cmds["go replace"]
if (replace.key !== "A-g r" || replace.path !== ":foo" || replace.resolved_path !== rp(home + "/foo") ||
    replace.description !== "Open :foo") fail("go replace last wins")
const spaces = cmds["go spaces"]
if (spaces.key !== "C-c q" || spaces.path !== "~/src") fail("go spaces normalization")
const mark = cmds["go mark"]
if (mark.key !== "C-c m" || mark.place !== true || mark.resolved_path !== rp(home + "/src/trich") ||
    mark.description !== "Open ~/src/trich") fail("go mark place")
const cmdDot = cmds["go cmd dot"]
if (cmdDot.key !== null || cmdDot.place !== false || cmdDot.path !== "~/src/trich" ||
    cmdDot.resolved_path !== rp(home + "/src/trich") || cmdDot.description !== "Open ~/src/trich") fail("go cmd dot")
const missing = cmds["go missing"]
if (missing.key !== "F9" || missing.resolved_path !== Path.join(home, "missing", "thing")) fail("go missing")

const binds = Object.fromEntries(data.bindings.map(b => [ b.key, b.command ]))
if (data.bindings.length !== 16) fail("binding count " + data.bindings.length)
for (let i = 1; i < data.bindings.length; i++) if (cmp(data.bindings[i-1].key, data.bindings[i].key) >= 0) fail("bindings sorted")
for (const b of data.bindings) if (Object.keys(b).join(",") !== "command,key") fail("binding keys")
const expectedBinds = {
  "A-%": "go homefoo",
  "A-g 0": "go tmp",
  "A-g c": "go config",
  "A-g r": "go replace",
  "C-c ;": "go css",
  "C-c C": "go upper",
  "C-c b": "goto line",
  "C-c d": "go dot",
  "C-c e": "go config",
  "C-c m": "go mark",
  "C-c o": "go replace",
  "C-c q": "go spaces",
  "C-c z": "go cmd dot",
  "C-x C-f": "go readme",
  "F8": "go f8",
  "F9": "go missing"
}
for (const k of Object.keys(expectedBinds)) if (binds[k] !== expectedBinds[k]) fail("binding " + k)
if (Object.keys(binds).length !== Object.keys(expectedBinds).length) fail("binding key set")

if (data.places.length !== 2) fail("place count")
for (let i = 1; i < data.places.length; i++) if (cmp(data.places[i-1].name, data.places[i].name) >= 0) fail("places sorted")
for (const p of data.places) if (Object.keys(p).join(",") !== "name,path,resolved_path") fail("place keys")
if (data.places[0].name !== "Mark" || data.places[0].path !== "~/src/trich" ||
    data.places[0].resolved_path !== rp(home + "/src/trich")) fail("place Mark")
if (data.places[1].name !== "Other" || data.places[1].path !== ":foo" ||
    data.places[1].resolved_path !== rp(home + "/foo")) fail("place Other")

const expectedRoots = [
  "/tmp",
  rp(home),
  rp(home + "/foo"),
  rp(home + "/src"),
  rp(home + "/src/trich"),
  rp(home + "/src/trich/css"),
  rp(home + "/src/sync"),
  Path.join(home, "missing")
].sort(cmp)
if (JSON.stringify(data.roots) !== JSON.stringify(expectedRoots)) fail("roots " + JSON.stringify(data.roots) + " != " + JSON.stringify(expectedRoots))
if (data.roots.includes("/")) fail("root slash included")

if (JSON.stringify(data.warnings) !== "[{\"code\":\"path_missing\"}]") fail("warnings " + JSON.stringify(data.warnings))

const raw = Fs.readFileSync(process.env.CHECK_JSON, "utf8")
if (raw.indexOf("\"options\":") < 0 || raw.indexOf("\"schema\":\"trich-init/v1\"") < 0) fail("raw json")
' || fail "user-like init json contract"

expect_ok "user-like init human" env -u TRICH_NATIVE_PROFILE_DIR HOME="$T_HOME" XDG_CONFIG_HOME="$T_XDG" "$BIN"
assert_contains "human profile" "$LAST_OUT" 'profile: Main'
assert_contains "human init" "$LAST_OUT" 'init: '$PROF_DIR'/init.mjs'
assert_contains "human options" "$LAST_OUT" 'options: 3'
assert_contains "human commands" "$LAST_OUT" 'commands: 13'
assert_contains "human bindings" "$LAST_OUT" 'bindings: 16'
assert_contains "human places" "$LAST_OUT" 'places: 2'
assert_contains "human roots" "$LAST_OUT" 'roots: 8'
assert_contains "human warning" "$LAST_OUT" 'warning: path_missing'
assert_empty "user-like human no stderr" "$LAST_ERR"

expect_ok "user-like init quiet" env -u TRICH_NATIVE_PROFILE_DIR HOME="$T_HOME" XDG_CONFIG_HOME="$T_XDG" "$BIN" --quiet
assert_empty "user-like quiet stdout" "$LAST_OUT"
assert_empty "user-like quiet stderr" "$LAST_ERR"
assert_eq "user-like quiet made no writes" "$(tree_snapshot "$T_XDG")" "$SNAPSHOT_BEFORE"
pass "user-like init config"

# ---------------------------------------------------------------------------
# function-key grammar parity: F1-F24 plus C-/A-/C-A- prefixes accepted,
# lowercase/malformed spellings rejected
# ---------------------------------------------------------------------------

FKEY="$TMP/fkey"
FKEY_HOME="$FKEY/home"
FKEY_XDG="$FKEY/xdg"
mkdir -p "$FKEY_HOME"
FKEY_INIT="$TMP/fkey-init.mjs"
write_init "$FKEY_INIT" <<'INIT_EOF'
export function init({ go, bind }) {
  for (let i = 1; i <= 24; i++) {
    const key = 'F' + i
    go(key, 'go f' + i, '~')
    bind('C-' + key, 'go f' + i)
    bind('A-' + key, 'go f' + i)
    bind('C-A-' + key, 'go f' + i)
  }
}
INIT_EOF
expect_ok "function-key grammar fixture" env -u TRICH_NATIVE_PROFILE_DIR HOME="$FKEY_HOME" XDG_CONFIG_HOME="$FKEY_XDG" "$BIN" --init "$FKEY_INIT" --json
FKEY_JSON="$TMP/fkey.json"
cp "$LAST_OUT" "$FKEY_JSON"
expect_ok "function-key grammar fixture deterministic" env -u TRICH_NATIVE_PROFILE_DIR HOME="$FKEY_HOME" XDG_CONFIG_HOME="$FKEY_XDG" "$BIN" --init "$FKEY_INIT" --json
cmp -s "$FKEY_JSON" "$LAST_OUT" || fail "function-key grammar json changed between runs"
[ ! -e "$FKEY_XDG" ] || fail "function-key grammar created XDG tree"
FKEY_JSON="$FKEY_JSON" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.FKEY_JSON, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.schema !== "trich-init/v1") fail("schema")
if (d.commands.length !== 24) fail("command count " + d.commands.length)
if (d.bindings.length !== 96) fail("binding count " + d.bindings.length)
const ck = new Map(d.commands.map(c => [ c.name, c.key ]))
const b = new Map(d.bindings.map(x => [ x.key, x.command ]))
for (let i = 1; i <= 24; i++) {
  const fn = "F" + i
  if (ck.get("go f" + i) !== fn) fail("command key " + fn + " -> " + ck.get("go f" + i))
  for (const p of [ "", "C-", "A-", "C-A-" ]) {
    if (b.get(p + fn) !== "go f" + i) fail("binding " + p + fn + " -> " + b.get(p + fn))
  }
}
if (d.warnings.length !== 0) fail("warnings " + JSON.stringify(d.warnings))
' || fail "function-key grammar fixture contract"
pass "function-key grammar F1-F24 + C-/A-/C-A-"

# ---------------------------------------------------------------------------
# --init override and default export
# ---------------------------------------------------------------------------

DEF="$TMP/def"
DEF_HOME="$DEF/home"
DEF_XDG="$DEF/xdg"
mkdir -p "$DEF_HOME"
DEF_INIT="$TMP/custom-default.mjs"
write_init "$DEF_INIT" <<'INIT_EOF'
export default function (api) {
  api.Opt.set('default.export', true)
  api.go('C-c y', 'go custom', '~/src')
}
INIT_EOF
export DEF_HOME DEF_XDG DEF_INIT
expect_ok "default export with --init" env -u TRICH_NATIVE_PROFILE_DIR HOME="$DEF_HOME" XDG_CONFIG_HOME="$DEF_XDG" "$BIN" --init "$DEF_INIT" --json
assert_contains "default export option" "$LAST_OUT" '"default.export":true'
assert_contains "default export init_file" "$LAST_OUT" '"init_file":"'$DEF_INIT'"'
assert_contains "default export command" "$LAST_OUT" '"name":"go custom"'
assert_contains "default export missing path warning" "$LAST_OUT" '{"code":"path_missing"}'
[ ! -e "$DEF_XDG" ] || fail "--init created XDG tree"
expect_ok "equals form --init" env -u TRICH_NATIVE_PROFILE_DIR HOME="$DEF_HOME" XDG_CONFIG_HOME="$DEF_XDG" "$BIN" "--init=$DEF_INIT" --json
assert_contains "equals --init init_file" "$LAST_OUT" '"init_file":"'$DEF_INIT'"'
pass "--init override and default export"

# ---------------------------------------------------------------------------
# validation, syntax, runtime, security errors and no secret leaks
# ---------------------------------------------------------------------------

ERR="$TMP/err"
ERR_HOME="$ERR/home"
ERR_XDG="$ERR/xdg"
mkdir -p "$ERR_HOME/.secrets" "$ERR_XDG" "$ERR_HOME/src"
chmod 700 "$ERR_HOME/.secrets"
printf '{"token":"SECRET_AUTH_SENTINEL"}\n' >"$ERR_HOME/.secrets/trich.json"
chmod 000 "$ERR_HOME/.secrets/trich.json"
export ERR_HOME ERR_XDG

run_err() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" XDG_CONFIG_HOME="$ERR_XDG" "$BIN" --init "$1" --json
}

expect_error() {
  file=$1
  want=$2
  code=$3
  label=$4
  expect_exit "$want" "$label" run_err "$file"
  assert_empty "$label stdout" "$LAST_OUT"
  assert_contains "$label code" "$LAST_ERR" "\"code\":\"$code\""
  assert_not_contains "$label stdout auth leak" "$LAST_OUT" 'SECRET_AUTH_SENTINEL'
  assert_not_contains "$label stderr auth leak" "$LAST_ERR" 'SECRET_AUTH_SENTINEL'
  assert_not_contains "$label stdout sentinel leak" "$LAST_OUT" 'SECRET_'
  assert_not_contains "$label stderr sentinel leak" "$LAST_ERR" 'SECRET_'
  assert_not_contains "$label stdout secret leak" "$LAST_OUT" 'secret'
}

SYNTAX="$ERR/syntax.mjs"
write_init "$SYNTAX" <<'INIT_EOF'
export function init(api) {
  const secret = 'SECRET_SYNTAX_SENTINEL'
  return (
}
INIT_EOF
expect_error "$SYNTAX" 2 init_syntax_error "syntax error"

TOP_THROW="$ERR/top-throw.mjs"
write_init "$TOP_THROW" <<'INIT_EOF'
throw new Error('SECRET_TOP_SENTINEL')
export function init() {}
INIT_EOF
expect_error "$TOP_THROW" 1 init_load_error "top-level throw"

INIT_THROW="$ERR/init-throw.mjs"
write_init "$INIT_THROW" <<'INIT_EOF'
export function init() {
  throw new Error('SECRET_INIT_SENTINEL')
}
INIT_EOF
expect_error "$INIT_THROW" 1 init_runtime_error "init throw"

ASYNC_THROW="$ERR/async-throw.mjs"
write_init "$ASYNC_THROW" <<'INIT_EOF'
export async function init() {
  await Promise.resolve()
  throw new Error('SECRET_ASYNC_SENTINEL')
}
INIT_EOF
expect_error "$ASYNC_THROW" 1 init_runtime_error "async init throw"

BAD_EXPORT="$ERR/bad-export.mjs"
write_init "$BAD_EXPORT" <<'INIT_EOF'
export const init = 1
INIT_EOF
expect_error "$BAD_EXPORT" 2 init_export_invalid "named init not function"

BAD_DEFAULT="$ERR/bad-default.mjs"
write_init "$BAD_DEFAULT" <<'INIT_EOF'
export default 42
INIT_EOF
expect_error "$BAD_DEFAULT" 2 init_export_invalid "default export not function"

NO_EXPORT="$ERR/no-export.mjs"
write_init "$NO_EXPORT" <<'INIT_EOF'
export const helper = 1
INIT_EOF
expect_ok "module without init export" run_err "$NO_EXPORT"
assert_contains "no export warning" "$LAST_OUT" '{"code":"init_export_missing"}'
assert_contains "no export empty commands" "$LAST_OUT" '"commands":[]'
assert_contains "no export empty options" "$LAST_OUT" '"options":{}'
assert_empty "no export no stderr" "$LAST_ERR"

BAD_OPT_NAME="$ERR/bad-opt-name.mjs"
write_init "$BAD_OPT_NAME" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('bad name SECRET_OPTNAME_SENTINEL', 1)
}
INIT_EOF
expect_error "$BAD_OPT_NAME" 2 invalid_option_name "invalid option name"

BAD_OPT_VALUE="$ERR/bad-opt-value.mjs"
write_init "$BAD_OPT_VALUE" <<'INIT_EOF'
export function init({ Opt }) {
  const value = { x: 'SECRET_OPTVALUE_SENTINEL' }
  value.self = value
  Opt.set('ok.key', value)
}
INIT_EOF
expect_error "$BAD_OPT_VALUE" 2 invalid_option_value "cyclic option value"

BAD_OPT_UNDEF="$ERR/bad-opt-undef.mjs"
write_init "$BAD_OPT_UNDEF" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.key', { a: undefined, b: 'SECRET_UNDEF_SENTINEL' })
}
INIT_EOF
expect_error "$BAD_OPT_UNDEF" 2 invalid_option_value "undefined option value"

BAD_OPT_NAN="$ERR/bad-opt-nan.mjs"
write_init "$BAD_OPT_NAN" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.key', Number.NaN)
}
INIT_EOF
expect_error "$BAD_OPT_NAN" 2 invalid_option_value "non-finite option value"

BAD_KEY="$ERR/bad-key.mjs"
write_init "$BAD_KEY" <<'INIT_EOF'
export function init({ go }) {
  go('C-c\u0000SECRET_KEY_SENTINEL', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY" 2 invalid_key "NUL in key"

BAD_KEY_TOKEN="$ERR/bad-key-token.mjs"
write_init "$BAD_KEY_TOKEN" <<'INIT_EOF'
export function init({ go }) {
  go('C-c SECRET-KEY-TOKEN', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_TOKEN" 2 invalid_key "invalid key token"

BAD_KEY_NEWLINE="$ERR/bad-key-newline.mjs"
write_init "$BAD_KEY_NEWLINE" <<'INIT_EOF'
export function init({ go }) {
  go('C-c\nSECRET_KEY_NL', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_NEWLINE" 2 invalid_key "newline in key"

BAD_KEY_LOWER_F8="$ERR/bad-key-lower-f8.mjs"
write_init "$BAD_KEY_LOWER_F8" <<'INIT_EOF'
export function init({ go }) {
  go('f8', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_LOWER_F8" 2 invalid_key "lowercase f8 rejected"

BAD_KEY_LOWER_PREFIX="$ERR/bad-key-lower-prefix.mjs"
write_init "$BAD_KEY_LOWER_PREFIX" <<'INIT_EOF'
export function init({ go }) {
  go('C-f8', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_LOWER_PREFIX" 2 invalid_key "lowercase prefixed f8 rejected"

BAD_KEY_M_F8="$ERR/bad-key-m-f8.mjs"
write_init "$BAD_KEY_M_F8" <<'INIT_EOF'
export function init({ bind }) {
  bind('M-F8', 'go bad')
}
INIT_EOF
expect_error "$BAD_KEY_M_F8" 2 invalid_key "M- F8 alias rejected"

BAD_KEY_F25="$ERR/bad-key-f25.mjs"
write_init "$BAD_KEY_F25" <<'INIT_EOF'
export function init({ go }) {
  go('F25', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_F25" 2 invalid_key "F25 out of range rejected"

BAD_KEY_F0="$ERR/bad-key-f0.mjs"
write_init "$BAD_KEY_F0" <<'INIT_EOF'
export function init({ go }) {
  go('F0', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_F0" 2 invalid_key "F0 rejected"

BAD_KEY_DOUBLE_DASH="$ERR/bad-key-double-dash.mjs"
write_init "$BAD_KEY_DOUBLE_DASH" <<'INIT_EOF'
export function init({ go }) {
  go('C--F8', 'go bad', '~/src')
}
INIT_EOF
expect_error "$BAD_KEY_DOUBLE_DASH" 2 invalid_key "C--F8 rejected"

BAD_CMD="$ERR/bad-command.mjs"
write_init "$BAD_CMD" <<'INIT_EOF'
export function init({ go }) {
  go('C-c x', 'bad\nSECRET_CMD_SENTINEL', '~/src')
}
INIT_EOF
expect_error "$BAD_CMD" 2 invalid_command "control in command name"

BAD_CMD_EMPTY="$ERR/bad-command-empty.mjs"
write_init "$BAD_CMD_EMPTY" <<'INIT_EOF'
export function init({ bind }) {
  bind('C-c x', '')
}
INIT_EOF
expect_error "$BAD_CMD_EMPTY" 2 invalid_command "empty bound command"

BAD_PLACE="$ERR/bad-place.mjs"
write_init "$BAD_PLACE" <<'INIT_EOF'
export function init({ place }) {
  place('', '~/src')
}
INIT_EOF
expect_error "$BAD_PLACE" 2 invalid_place "empty place name"

BAD_PATH_REL="$ERR/bad-path-rel.mjs"
write_init "$BAD_PATH_REL" <<'INIT_EOF'
export function init({ go }) {
  go('C-c x', 'go bad', 'relative/SECRET_PATH_SENTINEL')
}
INIT_EOF
expect_error "$BAD_PATH_REL" 2 invalid_path "relative path"

BAD_PATH_TILDE="$ERR/bad-path-tilde.mjs"
write_init "$BAD_PATH_TILDE" <<'INIT_EOF'
export function init({ go }) {
  go('C-c x', 'go bad', '~user/SECRET_TILDE_SENTINEL')
}
INIT_EOF
expect_error "$BAD_PATH_TILDE" 2 invalid_path "tilde-user path"

BAD_PATH_NUL="$ERR/bad-path-nul.mjs"
write_init "$BAD_PATH_NUL" <<'INIT_EOF'
export function init({ go }) {
  go('C-c x', 'go bad', '~/bad\u0000SECRET_PATH_NUL')
}
INIT_EOF
expect_error "$BAD_PATH_NUL" 2 invalid_path "NUL path"

BAD_PATH_NEWLINE="$ERR/bad-path-newline.mjs"
write_init "$BAD_PATH_NEWLINE" <<'INIT_EOF'
export function init({ go }) {
  go('C-c x', 'go bad', '~/bad\nSECRET_PATH_NL')
}
INIT_EOF
expect_error "$BAD_PATH_NEWLINE" 2 invalid_path "newline path"

BAD_PATH_ROOT="$ERR/bad-path-root.mjs"
write_init "$BAD_PATH_ROOT" <<'INIT_EOF'
export function init({ go }) {
  go('C-c x', 'go bad', '/')
}
INIT_EOF
expect_error "$BAD_PATH_ROOT" 2 invalid_path "go root path"

BAD_ROOT_SLASH="$ERR/bad-root-slash.mjs"
write_init "$BAD_ROOT_SLASH" <<'INIT_EOF'
export function init({ root }) {
  root('/')
}
INIT_EOF
expect_error "$BAD_ROOT_SLASH" 2 invalid_root "root slash"

printf 'file\n' >"$ERR_HOME/src/file.txt"
chmod 600 "$ERR_HOME/src/file.txt"
BAD_ROOT_FILE="$ERR/bad-root-file.mjs"
write_init "$BAD_ROOT_FILE" <<'INIT_EOF'
export function init({ root }) {
  root('~/src/file.txt')
}
INIT_EOF
expect_error "$BAD_ROOT_FILE" 2 invalid_root "root existing file"

PANE_DIRECT="$ERR/pane-direct.mjs"
write_init "$PANE_DIRECT" <<'INIT_EOF'
export function init({ Pane }) {
  Pane.open('~/src')
}
INIT_EOF
expect_error "$PANE_DIRECT" 2 pane_open_unavailable "Pane.open outside Cmd.add"

BAD_CMD_FN="$ERR/bad-cmd-fn.mjs"
write_init "$BAD_CMD_FN" <<'INIT_EOF'
export function init({ Cmd }) {
  Cmd.add('bad', 42)
}
INIT_EOF
expect_error "$BAD_CMD_FN" 2 invalid_command "Cmd.add non-function"

UNSUPPORTED="$ERR/unsupported.mjs"
write_init "$UNSUPPORTED" <<'INIT_EOF'
export function init(api) {
  const { Opt, Cmd, Pane } = api
  Cmd.add('ret', () => 42)
  Cmd.add('zero', () => 0)
  Cmd.add('twice', () => { Pane.open('~/src'); Pane.open('~/src') })
  Cmd.add('throws', () => { throw new Error('SECRET_CB_SENTINEL') })
  Cmd.add('side', () => { Opt.set('side.opt', 'SECRET_SIDE_SENTINEL'); return Pane.open('~/src') })
  Cmd.add('nested', () => { Cmd.add('inner', () => Pane.open('~/src')); return undefined })
  Cmd.add('good', () => Pane.open('~/src'))
}
INIT_EOF
expect_ok "unsupported Cmd.add callbacks warn and skip" run_err "$UNSUPPORTED"
assert_contains "unsupported warning" "$LAST_OUT" '{"code":"unsupported_command"}'
assert_contains "unsupported skips commands" "$LAST_OUT" '"name":"good"'
assert_not_contains "unsupported ret skipped" "$LAST_OUT" '"name":"ret"'
assert_not_contains "unsupported zero skipped" "$LAST_OUT" '"name":"zero"'
assert_not_contains "unsupported twice skipped" "$LAST_OUT" '"name":"twice"'
assert_not_contains "unsupported throws skipped" "$LAST_OUT" '"name":"throws"'
assert_not_contains "unsupported side skipped" "$LAST_OUT" '"name":"side"'
assert_not_contains "unsupported nested skipped" "$LAST_OUT" '"name":"nested"'
assert_not_contains "unsupported inner skipped" "$LAST_OUT" '"name":"inner"'
assert_not_contains "unsupported side opt rolled back" "$LAST_OUT" 'side.opt'
assert_not_contains "unsupported stdout sentinel" "$LAST_OUT" 'SECRET_'
assert_not_contains "unsupported stderr sentinel" "$LAST_ERR" 'SECRET_'
assert_empty "unsupported no stderr" "$LAST_ERR"

SYMLINK_REAL="$TMP/err/symlink-real.mjs"
write_init "$SYMLINK_REAL" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.opt', true)
}
INIT_EOF
SYMLINK_INIT="$TMP/err/symlink-init.mjs"
ln -s "$SYMLINK_REAL" "$SYMLINK_INIT"
expect_error "$SYMLINK_INIT" 2 init_symlink "symlink init file"

MODE_INIT="$TMP/err/world-writable.mjs"
write_init "$MODE_INIT" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.opt', true)
}
INIT_EOF
chmod 666 "$MODE_INIT"
expect_error "$MODE_INIT" 2 init_unsafe_permissions "group/other writable init file"

expect_exit 2 "directory as init file" run_err "$ERR"
assert_empty "directory init stdout" "$LAST_OUT"
assert_contains "directory init code" "$LAST_ERR" '"code":"init_not_regular"'

SYM_PROFILE_REAL="$TMP/symprof-real"
mkdir -m 700 -p "$SYM_PROFILE_REAL"
write_init "$SYM_PROFILE_REAL/init.mjs" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.opt', true)
}
INIT_EOF
SYM_XDG="$TMP/symxdg"
SYM_PROFILE_PARENT="$SYM_XDG/trich/profile"
mkdir -p "$SYM_PROFILE_PARENT"
ln -s "$SYM_PROFILE_REAL" "$SYM_PROFILE_PARENT/Main"
expect_exit 2 "symlink profile dir" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" XDG_CONFIG_HOME="$SYM_XDG" "$BIN" --json
assert_empty "symlink profile dir stdout" "$LAST_OUT"
assert_contains "symlink profile dir code" "$LAST_ERR" '"code":"invalid_profile_dir"'
[ ! -e "$SYM_PROFILE_REAL/profile.db" ] || fail "symlink profile created db"

INSEC_XDG="$TMP/insecxdg"
INSEC_PROFILE="$INSEC_XDG/trich/profile/Main"
mkdir -p "$INSEC_PROFILE"
write_init "$INSEC_PROFILE/init.mjs" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.opt', true)
}
INIT_EOF
chmod 777 "$INSEC_PROFILE"
expect_exit 2 "writable profile dir" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" XDG_CONFIG_HOME="$INSEC_XDG" "$BIN" --json
assert_empty "writable profile dir stdout" "$LAST_OUT"
assert_contains "writable profile dir code" "$LAST_ERR" '"code":"invalid_profile_dir"'

# Auth file is unreadable to us (000) and contains a sentinel; no config path
# reads it, so both missing-init and valid-init succeed without the sentinel.
AUTH_OK="$TMP/err/auth-ok.mjs"
write_init "$AUTH_OK" <<'INIT_EOF'
export function init({ Opt }) {
  Opt.set('ok.opt', true)
}
INIT_EOF
expect_ok "no auth file read with valid init" run_err "$AUTH_OK"
assert_contains "auth-ok option" "$LAST_OUT" '"ok.opt":true'
assert_not_contains "auth-ok stdout auth leak" "$LAST_OUT" 'SECRET_AUTH_SENTINEL'
assert_not_contains "auth-ok stderr auth leak" "$LAST_ERR" 'SECRET_AUTH_SENTINEL'
expect_ok "no auth file read with missing init" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" XDG_CONFIG_HOME="$ERR_XDG" "$BIN" --json
assert_contains "auth-missing warning" "$LAST_OUT" '{"code":"init_missing"}'
assert_not_contains "auth-missing stdout auth leak" "$LAST_OUT" 'SECRET_AUTH_SENTINEL'
assert_not_contains "auth-missing stderr auth leak" "$LAST_ERR" 'SECRET_AUTH_SENTINEL'

# --check validates errors without writing.
SYNTAX_CHECK="$ERR/syntax-check.mjs"
write_init "$SYNTAX_CHECK" <<'INIT_EOF'
export function init( {
INIT_EOF
expect_exit 2 "syntax error with --check" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" XDG_CONFIG_HOME="$ERR_XDG" "$BIN" --init "$SYNTAX_CHECK" --check --json
assert_empty "syntax check stdout" "$LAST_OUT"
assert_contains "syntax check code" "$LAST_ERR" '"code":"init_syntax_error"'
pass "validation, syntax, runtime, security and secret isolation"

echo "check: ALL PASS"
