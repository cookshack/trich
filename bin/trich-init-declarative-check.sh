#!/usr/bin/env bash
# Focused check for todo 083: declarative profile init.json schema/loader,
# legacy init.mjs parity + conversion, security/validation bounds, precedence,
# batched persistence/zero-write second launch, profile management, read-only
# doctor, and synthetic temp-profile measurements.
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
INIT_BIN="$HERE/trich-init"
INIT_MOD="$HERE/trich-init.mjs"
CONFIG_BIN="$HERE/trich-profile-config"
CONFIG_MOD="$HERE/trich-profile-config.mjs"
PROFILE_BIN="$HERE/trich-profile"
PROFILE_MOD="$HERE/trich-profile.mjs"
LAUNCHER="$HERE/trich"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-init-declarative-check.$$"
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
    fail "$label (expected empty $file)"
  fi
}

write_json() {
  path=$1
  mkdir -p "$(dirname -- "$path")"
  cat >"$path"
  chmod 600 "$path"
}

tree_snapshot() {
  (cd "$1" && find . -printf '%y %m %s %T@ %P\n' | LC_ALL=C sort)
}

node --check "$INIT_MOD"
node --check "$CONFIG_MOD"
node --check "$PROFILE_MOD"
sh -n "$LAUNCHER"
bash -n "$INIT_BIN" "$CONFIG_BIN" "$PROFILE_BIN" "$0"
pass "syntax"

# ---------------------------------------------------------------------------
# help documents declarative schema, conflict policy and converter
# ---------------------------------------------------------------------------
expect_ok "trich-init help" "$INIT_BIN" --help
for needle in 'trich-init-input/v1' 'init.json' '--to-declarative' 'legacy_init_ignored' 'commands:' 'roots:' 'legacy init.mjs'; do
  assert_contains "trich-init help documents [$needle]" "$LAST_OUT" "$needle"
done
expect_ok "trich-profile-config help" "$CONFIG_BIN" --help
for needle in 'init.json' 'legacy_init_ignored' 'trich-init-input/v1' 'batched transaction'; do
  assert_contains "profile-config help documents [$needle]" "$LAST_OUT" "$needle"
done
pass "help docs"

# ---------------------------------------------------------------------------
# defaults, missing init, minimal init.json, no writes
# ---------------------------------------------------------------------------
BASE_HOME="$TMP/home"
BASE_XDG="$TMP/xdg"
mkdir -p "$BASE_HOME"
export BASE_HOME BASE_XDG
env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" XDG_CONFIG_HOME="$BASE_XDG" \
  "$INIT_BIN" --json >"$TMP/missing.json" 2>"$TMP/missing.err"
assert_empty "missing init stderr" "$TMP/missing.err"
MISS_JSON="$TMP/missing.json" BASE_XDG="$BASE_XDG" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.MISS_JSON, "utf8"))
if (d.init_file !== process.env.BASE_XDG + "/trich/profile/Main/init.mjs") process.exit(1)
if (JSON.stringify(d.warnings) !== "[{\"code\":\"init_missing\"}]") process.exit(2)
' || fail "missing init contract"
[ ! -e "$BASE_XDG" ] || fail "trich-init missing created XDG tree"

MIN_DIR="$TMP/min-profile"
mkdir -p "$MIN_DIR"
chmod 700 "$MIN_DIR"
MIN_BEFORE=$(tree_snapshot "$MIN_DIR")
write_json "$MIN_DIR/init.json" <<'JSON'
{"schema":"trich-init-input/v1"}
JSON
MIN_BEFORE=$(tree_snapshot "$MIN_DIR")
expect_ok "minimal declarative json" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" XDG_CONFIG_HOME="$BASE_XDG" \
  "$INIT_BIN" --profile-dir "$MIN_DIR" --json
MIN_OUT="$LAST_OUT" MIN_DIR="$MIN_DIR" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.MIN_OUT, "utf8"))
const fail = m => { console.error(m); process.exit(1) }
const keys = Object.keys(d).join(",")
if (keys !== "bindings,commands,init_file,options,places,profile,roots,schema,warnings") fail("keys " + keys)
if (d.schema !== "trich-init/v1") fail("schema")
if (d.init_file !== process.env.MIN_DIR + "/init.json") fail("init_file")
if (JSON.stringify(d.options) !== "{}" || d.commands.length || d.bindings.length || d.places.length || d.roots.length) fail("empty sections")
if (d.warnings.length !== 0) fail("warnings " + JSON.stringify(d.warnings))
' || fail "minimal declarative contract"
assert_eq "minimal declarative no writes" "$(tree_snapshot "$MIN_DIR")" "$MIN_BEFORE"
assert_empty "minimal declarative stderr" "$LAST_ERR"
pass "defaults and minimal declarative init.json"

# ---------------------------------------------------------------------------
# function-key grammar fixture: F1-F24 + C-/A-/C-A- prefixes accepted
# ---------------------------------------------------------------------------
FKEY_DIR="$TMP/fkey-profile"
mkdir -p "$FKEY_DIR"
chmod 700 "$FKEY_DIR"
node --input-type=module <<'NODE' | write_json "$FKEY_DIR/init.json"
const go = []
const bindings = []
for (let i = 1; i <= 24; i++) {
  const key = 'F' + i
  go.push({ key, name: 'go f' + i, path: '~' })
  for (const p of [ 'C-', 'A-', 'C-A-' ])
    bindings.push({ key: p + key, command: 'go f' + i })
}
process.stdout.write(JSON.stringify({ schema: 'trich-init-input/v1', go, bindings }))
NODE
expect_ok "function-key declarative grammar" env -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$BASE_HOME" XDG_CONFIG_HOME="$BASE_XDG" \
  "$INIT_BIN" --profile-dir "$FKEY_DIR" --json
FKEY_OUT="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.FKEY_OUT, "utf8"))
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
' || fail "function-key declarative grammar contract"
assert_empty "function-key declarative stderr" "$LAST_ERR"
pass "function-key declarative grammar F1-F24 + C-/A-/C-A-"

# ---------------------------------------------------------------------------
# scoped profile bindings: optional surfaces array validated/normalized and
# persisted through profile-config state without changing unscoped bindings.
# ---------------------------------------------------------------------------
SURF_DIR="$TMP/surf-profile"
SURF_XDG="$TMP/surf-xdg"
mkdir -p "$SURF_DIR"
chmod 700 "$SURF_DIR"
write_json "$SURF_DIR/init.json" <<'JSON'
{"schema":"trich-init-input/v1","bindings":[{"key":"q","command":"quit","surfaces":["processes","editable","processes"]},{"key":"C-c t","command":"toggle theme"}]}
JSON
expect_ok "scoped binding declarative" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" \
  XDG_CONFIG_HOME="$SURF_XDG" "$INIT_BIN" --profile-dir "$SURF_DIR" --json
SURF_OUT="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SURF_OUT, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.bindings.length !== 2) fail("binding count " + d.bindings.length)
const byKey = new Map(d.bindings.map(b => [ b.key, b ]))
const q = byKey.get("q")
if (!q || q.command !== "quit") fail("q binding " + JSON.stringify(q))
if (JSON.stringify(q.surfaces) !== "[\"editable\",\"processes\"]") fail("q surfaces " + JSON.stringify(q.surfaces))
const t = byKey.get("C-c t")
if (!t || t.command !== "toggle theme" || Object.hasOwn(t, "surfaces")) fail("unscoped binding " + JSON.stringify(t))
' || fail "scoped binding contract"
expect_ok "scoped binding profile-config write" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" \
  XDG_CONFIG_HOME="$SURF_XDG" "$CONFIG_BIN" --profile Main --profile-dir "$SURF_DIR" --json
SURF_CFG="$LAST_OUT" SURF_DB="$SURF_DIR/profile.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SURF_CFG, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
const q = d.bindings.find(b => b.key === "q")
if (!q || JSON.stringify(q.surfaces) !== "[\"editable\",\"processes\"]") fail("effective surfaces " + JSON.stringify(q))
const store = JSON.parse(Fs.readFileSync(process.env.SURF_DB, "utf8"))
const state = store.state["trich-profile-config/v1"]
const pq = state.bindings.find(b => b.key === "q")
if (!pq || JSON.stringify(pq.surfaces) !== "[\"editable\",\"processes\"]") fail("persisted surfaces " + JSON.stringify(pq))
const pt = state.bindings.find(b => b.key === "C-c t")
if (!pt || Object.hasOwn(pt, "surfaces")) fail("persisted unscoped binding " + JSON.stringify(pt))
' || fail "scoped binding persistence contract"
pass "scoped profile bindings normalize/persist through profile-config"

# ---------------------------------------------------------------------------
# parity fixture: owner-shape 22 go / 9 bind / 10 keyed place + options,
# Cmd.add open-path commands, explicit roots, missing path warning.
# ---------------------------------------------------------------------------
expr_home="$TMP/parity-home"
legacy_dir="$TMP/parity-legacy"
decl_dir="$TMP/parity-declarative"
mkdir -p "$expr_home/src" "$expr_home/places" "$legacy_dir" "$decl_dir"
chmod 700 "$legacy_dir" "$decl_dir"
for i in $(seq -w 0 21); do mkdir -p "$expr_home/src/repo$i"; done
for i in $(seq -w 0 9); do mkdir -p "$expr_home/places/p$i"; done
printf 'root file\n' >"$expr_home/rootfile"
chmod 600 "$expr_home/rootfile"

PARITY_HOME="$expr_home" LEGACY_DIR="$legacy_dir" DECL_DIR="$decl_dir" node --input-type=module <<'NODE'
import Fs from 'node:fs'
const home = process.env.PARITY_HOME
const legacyDir = process.env.LEGACY_DIR
const declDir = process.env.DECL_DIR
const letters = 'abcdefghijklmnopqrstuv'
const goEntries = []
let legacy = 'export function init(api) {\n'
legacy += '  const { Opt, go, bind, place, Em, Place, Cmd, Pane, root } = api\n'
legacy += '  Opt.set(\'core.fontSize\', 17)\n'
legacy += '  Opt.set(\'core.theme.mode\', \'light\')\n'
legacy += '  Opt.set(\'code.mounts.extra\', [ { path: \'~/src/repo00\', value: 0 }, { path: \'~/places/p00\', ro: 1 } ])\n'
legacy += '  const nested = { z: 9, a: [ 1, 2, 3 ] }\n'
legacy += '  Opt.set(\'fixture.nested\', nested)\n'
legacy += '  nested.a.push(4)\n'
legacy += '  Opt.set(\'fixture.dup\', { v: 1 })\n'
legacy += '  Opt.set(\'fixture.dup\', { v: 2 })\n'
for (let i = 0; i < 22; i++) {
  const nn = String(i).padStart(2, '0')
  const entry = { key: 'A-g ' + letters[i], name: 'go cmd ' + nn, path: '~/src/repo' + nn }
  goEntries.push(entry)
  legacy += `  go(${JSON.stringify(entry.key)}, ${JSON.stringify(entry.name)}, ${JSON.stringify(entry.path)})\n`
}
const bindings = []
bindings.push({ key: 'C-x a', command: 'go cmd extra 0' })
legacy += `  bind(${JSON.stringify('C-x a')}, ${JSON.stringify('go cmd extra 0')})\n`
for (let i = 1; i < 9; i++) {
  const entry = { key: 'C-x ' + letters[i], command: 'native command ' + i }
  bindings.push(entry)
  legacy += `  Em.on(${JSON.stringify(entry.key)}, ${JSON.stringify(entry.command)})\n`
}
const places = []
for (let i = 0; i < 10; i++) {
  const nn = String(i).padStart(2, '0')
  const entry = { name: 'Place ' + nn, path: '~/places/p' + nn, key: 'A-p ' + letters[i] }
  places.push(entry)
  legacy += `  place(${JSON.stringify(entry.name)}, ${JSON.stringify(entry.path)}, ${JSON.stringify(entry.key)})\n`
}
const commands = [
  { name: 'go cmd extra 0', path: '~/src/repo00' },
  { name: 'go cmd extra 1', path: '~/missing-file.txt' },
]
legacy += `  Cmd.add(${JSON.stringify(commands[0].name)}, () => Pane.open(${JSON.stringify(commands[0].path)}))\n`
legacy += `  Cmd.add(${JSON.stringify(commands[1].name)}, () => Pane.open(${JSON.stringify(commands[1].path)}))\n`
const roots = [ '~/src', '~/places' ]
legacy += `  root(${JSON.stringify(roots[0])})\n`
legacy += `  root(${JSON.stringify(roots[1])})\n`
legacy += '}\n'
Fs.writeFileSync(legacyDir + '/init.mjs', legacy, { mode: 0o600 })
const declarative = {
  schema: 'trich-init-input/v1',
  options: {
    'core.fontSize': 17,
    'core.theme.mode': 'light',
    'code.mounts.extra': [ { path: '~/src/repo00', value: 0 }, { path: '~/places/p00', ro: 1 } ],
    'fixture.nested': { z: 9, a: [ 1, 2, 3 ] },
    'fixture.dup': { v: 2 }
  },
  go: goEntries,
  bindings,
  places,
  commands,
  roots
}
Fs.writeFileSync(declDir + '/init.json', JSON.stringify(declarative), { mode: 0o600 })
NODE
# owner-shape synthetic source checks (counts only)
assert_eq "legacy fixture go count" "$(grep -c '^  go(' "$legacy_dir/init.mjs")" "22"
assert_eq "legacy fixture bind/Em.on count" "$(grep -cE '^  (bind|Em\.on)\(' "$legacy_dir/init.mjs")" "9"
assert_eq "legacy fixture place count" "$(grep -c '^  place(' "$legacy_dir/init.mjs")" "10"

env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$TMP/parity-xdg" \
  "$INIT_BIN" --profile-dir "$legacy_dir" --json >"$TMP/legacy-effective.json" 2>"$TMP/legacy.err"
assert_empty "legacy parity stderr" "$TMP/legacy.err"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$TMP/parity-xdg" \
  "$INIT_BIN" --profile-dir "$decl_dir" --json >"$TMP/decl-effective.json" 2>"$TMP/decl.err"
assert_empty "declarative parity stderr" "$TMP/decl.err"
PARITY_LEGACY="$TMP/legacy-effective.json" PARITY_DECL="$TMP/decl-effective.json" \
  LEGACY_DIR="$legacy_dir" DECL_DIR="$decl_dir" node --input-type=module -e '
import Fs from "node:fs"
const legacyRaw = Fs.readFileSync(process.env.PARITY_LEGACY, "utf8")
const declRaw = Fs.readFileSync(process.env.PARITY_DECL, "utf8")
const legacy = JSON.parse(legacyRaw)
const decl = JSON.parse(declRaw)
const fail = m => { console.error("assert: " + m); process.exit(1) }
const normalize = d => ({ ...d, init_file: "<source>" })
const stable = v => {
  if (v === null || typeof v !== "object") return JSON.stringify(v)
  if (Array.isArray(v)) return "[" + v.map(stable).join(",") + "]"
  return "{" + Object.keys(v).sort().map(k => JSON.stringify(k) + ":" + stable(v[k])).join(",") + "}"
}
if (stable(normalize(legacy)) !== stable(normalize(decl))) fail("effective config differs")
if (legacy.init_file !== process.env.LEGACY_DIR + "/init.mjs") fail("legacy init_file")
if (decl.init_file !== process.env.DECL_DIR + "/init.json") fail("decl init_file")
if (legacy.schema !== "trich-init/v1" || decl.schema !== "trich-init/v1") fail("schema")
if (legacy.commands.length !== 34 || decl.commands.length !== 34) fail("command count " + legacy.commands.length)
if (legacy.bindings.length !== 41 || decl.bindings.length !== 41) fail("binding count " + legacy.bindings.length)
if (legacy.places.length !== 10 || decl.places.length !== 10) fail("place count")
if (Object.keys(legacy.options).length !== 5 || Object.keys(decl.options).length !== 5) fail("option count")
if (legacy.options["fixture.dup"].v !== 2 || legacy.options["fixture.nested"].a.length !== 3) fail("option clone/last wins")
if (JSON.stringify(legacy.warnings) !== "[{\"code\":\"path_missing\"}]") fail("warnings " + JSON.stringify(legacy.warnings))
if (decl.warnings.length !== 1 || decl.warnings[0].code !== "path_missing") fail("decl warnings")
if (JSON.stringify(legacy.places) !== JSON.stringify(decl.places)) fail("places not identical")
' || fail "parity effective config contract"

# profile-config output parity (options, option_meta, commands, bindings,
# places, roots, warnings; only init_file source path differs).
PARITY_CONFIG_XDG="$TMP/parity-config-xdg"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$PARITY_CONFIG_XDG" \
  "$CONFIG_BIN" --profile-dir "$legacy_dir" --json >"$TMP/legacy-config.json" 2>"$TMP/legacy-config.err"
assert_empty "legacy profile-config stderr" "$TMP/legacy-config.err"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$PARITY_CONFIG_XDG" \
  "$CONFIG_BIN" --profile-dir "$decl_dir" --json >"$TMP/decl-config.json" 2>"$TMP/decl-config.err"
assert_empty "declarative profile-config stderr" "$TMP/decl-config.err"
PARITY_LEGACY="$TMP/legacy-config.json" PARITY_DECL="$TMP/decl-config.json" node --input-type=module -e '
import Fs from "node:fs"
const legacy = JSON.parse(Fs.readFileSync(process.env.PARITY_LEGACY, "utf8"))
const decl = JSON.parse(Fs.readFileSync(process.env.PARITY_DECL, "utf8"))
const stable = v => {
  if (v === null || typeof v !== "object") return JSON.stringify(v)
  if (Array.isArray(v)) return "[" + v.map(stable).join(",") + "]"
  return "{" + Object.keys(v).sort().map(k => JSON.stringify(k) + ":" + stable(v[k])).join(",") + "}"
}
legacy.init_file = "<source>"
decl.init_file = "<source>"
if (stable(legacy) !== stable(decl)) process.exit(1)
if (legacy.options["core.fontSize"] !== 17 || legacy.option_meta["core.fontSize"].source !== "init") process.exit(2)
' || fail "profile-config parity contract"
pass "owner-shape legacy/declarative parity"

# ---------------------------------------------------------------------------
# converter: owner fixture -> declarative JSON, reload parity, refusals
# ---------------------------------------------------------------------------
CONV_OUT="$TMP/converted-init.json"
expect_ok "convert owner-shape legacy fixture" env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" \
  XDG_CONFIG_HOME="$TMP/parity-xdg" "$INIT_BIN" --init "$legacy_dir/init.mjs" \
  --to-declarative "$CONV_OUT" --quiet
assert_eq "converted file mode" "$(stat -c '%a' "$CONV_OUT")" "600"
CONV_OUT="$CONV_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.CONV_OUT, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.schema !== "trich-init-input/v1") fail("schema")
if (!Array.isArray(d.go) || d.go.length !== 22) fail("go length " + (d.go && d.go.length))
if (!Array.isArray(d.places) || d.places.length !== 10 || d.places.some(p => typeof p.key !== "string")) fail("keyed places")
if (!Array.isArray(d.bindings) || d.bindings.length !== 41) fail("bindings length " + (d.bindings && d.bindings.length))
if (!Array.isArray(d.commands) || d.commands.length !== 2) fail("commands length")
if (Object.keys(d.options).length !== 5 || d.options["fixture.dup"].v !== 2) fail("options")
if (JSON.stringify(d.roots) !== JSON.stringify([ "~/src", "~/places" ])) fail("roots " + JSON.stringify(d.roots))
for (const key of Object.keys(d)) {
  if (![ "schema", "options", "go", "bindings", "places", "commands", "roots" ].includes(key))
    fail("unknown top key " + key)
}
' || fail "converted declarative shape"

CONV_DIR="$TMP/converted-profile"
mkdir -p "$CONV_DIR"
chmod 700 "$CONV_DIR"
cp "$CONV_OUT" "$CONV_DIR/init.json"
chmod 600 "$CONV_DIR/init.json"
env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$TMP/parity-xdg" \
  "$INIT_BIN" --profile-dir "$CONV_DIR" --json >"$TMP/converted-effective.json" 2>"$TMP/converted.err"
assert_empty "converted reload stderr" "$TMP/converted.err"
PARITY_LEGACY="$TMP/legacy-effective.json" PARITY_DECL="$TMP/converted-effective.json" node --input-type=module -e '
import Fs from "node:fs"
const legacy = JSON.parse(Fs.readFileSync(process.env.PARITY_LEGACY, "utf8"))
const decl = JSON.parse(Fs.readFileSync(process.env.PARITY_DECL, "utf8"))
const stable = v => {
  if (v === null || typeof v !== "object") return JSON.stringify(v)
  if (Array.isArray(v)) return "[" + v.map(stable).join(",") + "]"
  return "{" + Object.keys(v).sort().map(k => JSON.stringify(k) + ":" + stable(v[k])).join(",") + "}"
}
legacy.init_file = "<source>"
decl.init_file = "<source>"
if (stable(legacy) !== stable(decl)) process.exit(1)
' || fail "converted effective config differs from legacy"

expect_exit 2 "converter refuses overwrite" env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" \
  XDG_CONFIG_HOME="$TMP/parity-xdg" "$INIT_BIN" --json --init "$legacy_dir/init.mjs" \
  --to-declarative "$CONV_OUT"
assert_contains "converter overwrite code" "$LAST_ERR" '"code":"output_exists"'
expect_ok "converter stdout form" env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" \
  XDG_CONFIG_HOME="$TMP/parity-xdg" "$INIT_BIN" --init "$legacy_dir/init.mjs" \
  --to-declarative -
assert_empty "converter stdout no stderr" "$LAST_ERR"
cp "$LAST_OUT" "$TMP/converted-stdout.json"
node -e 'JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"))' "$TMP/converted-stdout.json" \
  || fail "converter stdout not pure JSON"
cmp -s "$CONV_OUT" "$TMP/converted-stdout.json" || fail "converter stdout differs"
expect_ok "converter existing legacy file shorthand" env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" \
  XDG_CONFIG_HOME="$TMP/parity-xdg" "$INIT_BIN" --to-declarative "$legacy_dir/init.mjs"
cmp -s "$CONV_OUT" "$LAST_OUT" || fail "converter legacy-file shorthand differs"
pass "converter owner-shape without loss"

# unsupported callback/dynamic pattern fails clearly before writing
UNSUP="$TMP/unsupported.mjs"
SECRET_UNSUP="CONV_SECRET_SENTINEL_92a1"
cat >"$UNSUP" <<EOF
export function init(api) {
  const secret = '$SECRET_UNSUP'
  api.Opt.set('keep.opt', 'ok')
  api.Cmd.add('dynamic', () => { const s = secret; void s })
}
EOF
chmod 600 "$UNSUP"
UNSUP_OUT="$TMP/unsupported-out.json"
expect_exit 2 "converter unsupported pattern" env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" \
  XDG_CONFIG_HOME="$TMP/parity-xdg" "$INIT_BIN" --json --init "$UNSUP" --to-declarative "$UNSUP_OUT"
assert_contains "converter unsupported code" "$LAST_ERR" '"code":"unsupported_init_pattern"'
assert_not_contains "converter unsupported no secret" "$LAST_ERR" "$SECRET_UNSUP"
assert_not_contains "converter unsupported stdout no secret" "$LAST_OUT" "$SECRET_UNSUP"
[ ! -e "$UNSUP_OUT" ] || fail "converter created output for unsupported pattern"
pass "converter rejects unsupported callbacks clearly"

# alias fixture: Place.add + Em.on convert/reload equivalently
ALIAS_DIR="$TMP/alias"
mkdir -p "$ALIAS_DIR"
chmod 700 "$ALIAS_DIR"
cat >"$ALIAS_DIR/init.mjs" <<'EOF'
export function init({ Opt, Place, Em, Cmd, Pane }) {
  Opt.set('alias.opt', true)
  Place.add('Alias', '~')
  Em.on('C-c e', 'go alias')
  Cmd.add('go open', () => Pane.open('~'))
}
EOF
chmod 600 "$ALIAS_DIR/init.mjs"
expect_ok "convert alias fixture" env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" \
  XDG_CONFIG_HOME="$TMP/parity-xdg" "$INIT_BIN" --init "$ALIAS_DIR/init.mjs" \
  --to-declarative "$ALIAS_DIR/init.json" --quiet
env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$TMP/parity-xdg" \
  "$INIT_BIN" --init "$ALIAS_DIR/init.mjs" --json >"$TMP/alias-legacy.json" 2>/dev/null
env -u TRICH_NATIVE_PROFILE_DIR HOME="$expr_home" XDG_CONFIG_HOME="$TMP/parity-xdg" \
  "$INIT_BIN" --init "$ALIAS_DIR/init.json" --json >"$TMP/alias-decl.json" 2>/dev/null
PARITY_LEGACY="$TMP/alias-legacy.json" PARITY_DECL="$TMP/alias-decl.json" node --input-type=module -e '
import Fs from "node:fs"
const a = JSON.parse(Fs.readFileSync(process.env.PARITY_LEGACY, "utf8"))
const b = JSON.parse(Fs.readFileSync(process.env.PARITY_DECL, "utf8"))
a.init_file = b.init_file = "<source>"
if (JSON.stringify(a) !== JSON.stringify(b)) process.exit(1)
if (a.places.length !== 1 || a.commands.length !== 1 || a.bindings.length !== 1) process.exit(2)
' || fail "alias fixture parity"
pass "converter alias constructs"

# ---------------------------------------------------------------------------
# validation, security, bounds failures (safe errors, no secret leaks)
# ---------------------------------------------------------------------------
ERR_HOME="$TMP/err-home"
ERR_XDG="$TMP/err-xdg"
ERR_DIR="$TMP/err-profile"
mkdir -p "$ERR_HOME" "$ERR_XDG" "$ERR_DIR"
chmod 700 "$ERR_DIR"
SECRET_ERR="DECL_SECRET_SENTINEL_5f21"

expect_decl_error() {
  label=$1
  want_exit=$2
  want_code=$3
  content=$4
  rm -f "$ERR_DIR/init.json"
  printf '%s' "$content" >"$ERR_DIR/init.json"
  chmod 600 "$ERR_DIR/init.json"
  expect_exit "$want_exit" "$label" env -u TRICH_NATIVE_PROFILE_DIR \
    HOME="$ERR_HOME" XDG_CONFIG_HOME="$ERR_XDG" "$INIT_BIN" --profile-dir "$ERR_DIR" --json
  assert_empty "$label stdout" "$LAST_OUT"
  assert_contains "$label code" "$LAST_ERR" "\"code\":\"$want_code\""
  assert_not_contains "$label stdout secret" "$LAST_OUT" "$SECRET_ERR"
  assert_not_contains "$label stderr secret" "$LAST_ERR" "$SECRET_ERR"
}

expect_decl_error "invalid json" 2 invalid_init_json "{\"schema\":\"trich-init-input/v1\",\"secret\":\"$SECRET_ERR\""
expect_decl_error "wrong schema" 2 invalid_init_schema "{\"schema\":\"trich-init-input/v2\",\"secret\":\"$SECRET_ERR\"}"
expect_decl_error "missing schema" 2 invalid_init_schema '{"options":{}}'
expect_decl_error "unknown top field" 2 invalid_init_field "{\"schema\":\"trich-init-input/v1\",\"resolved_path\":\"/tmp\",\"secret\":\"$SECRET_ERR\"}"
expect_decl_error "unknown entry field" 2 invalid_init_field '{"schema":"trich-init-input/v1","go":[{"key":"F1","name":"go x","path":"~","resolved_path":"/tmp"}]}'
expect_decl_error "missing entry field" 2 invalid_init_field '{"schema":"trich-init-input/v1","go":[{"key":"F1","name":"go x"}]}'
expect_decl_error "section wrong type" 2 invalid_init_config '{"schema":"trich-init-input/v1","go":{}}'
expect_decl_error "options wrong type" 2 invalid_init_config '{"schema":"trich-init-input/v1","options":[]}'
expect_decl_error "invalid option name" 2 invalid_option_name "{\"schema\":\"trich-init-input/v1\",\"options\":{\"bad name\":\"$SECRET_ERR\"}}"
expect_decl_error "invalid key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"C-c bad0","name":"go x","path":"~"}]}'
expect_decl_error "invalid lowercase f8 key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"f8","name":"go x","path":"~"}]}'
expect_decl_error "invalid C-f8 key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"C-f8","name":"go x","path":"~"}]}'
expect_decl_error "invalid M-F8 key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"M-F8","name":"go x","path":"~"}]}'
expect_decl_error "invalid F25 key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"F25","name":"go x","path":"~"}]}'
expect_decl_error "invalid F0 key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"F0","name":"go x","path":"~"}]}'
expect_decl_error "invalid C--F8 key" 2 invalid_key '{"schema":"trich-init-input/v1","go":[{"key":"C--F8","name":"go x","path":"~"}]}'
expect_decl_error "invalid binding lowercase f8 key" 2 invalid_key '{"schema":"trich-init-input/v1","bindings":[{"key":"f8","command":"save"}]}'
expect_decl_error "invalid binding surfaces type" 2 invalid_surfaces '{"schema":"trich-init-input/v1","bindings":[{"key":"q","command":"quit","surfaces":"processes"}]}'
expect_decl_error "invalid binding surfaces empty" 2 invalid_surfaces '{"schema":"trich-init-input/v1","bindings":[{"key":"q","command":"quit","surfaces":[]}]}'
expect_decl_error "invalid binding surface name" 2 invalid_surfaces '{"schema":"trich-init-input/v1","bindings":[{"key":"q","command":"quit","surfaces":["processes","bogus"]}]}'
expect_decl_error "invalid binding surface type" 2 invalid_surfaces '{"schema":"trich-init-input/v1","bindings":[{"key":"q","command":"quit","surfaces":[1]}]}'
expect_decl_error "invalid command name" 2 invalid_command '{"schema":"trich-init-input/v1","go":[{"key":"F1","name":" bad","path":"~"}]}'
expect_decl_error "invalid place name" 2 invalid_place '{"schema":"trich-init-input/v1","places":[{"name":"bad\u0001","path":"~"}]}'
expect_decl_error "invalid relative path" 2 invalid_path "{\"schema\":\"trich-init-input/v1\",\"go\":[{\"key\":\"F1\",\"name\":\"go x\",\"path\":\"relative/$SECRET_ERR\"}]}"
expect_decl_error "invalid root slash" 2 invalid_root '{"schema":"trich-init-input/v1","roots":["/"]}'
expect_decl_error "root existing file" 2 invalid_root "{\"schema\":\"trich-init-input/v1\",\"roots\":[\"$expr_home/rootfile\"]}"

node --input-type=module <<'NODE' >"$TMP/deep.json"
let value = 0
for (let i = 0; i < 66; i++) value = [ value ]
process.stdout.write(JSON.stringify({ schema: 'trich-init-input/v1', options: { 'deep.opt': value } }))
NODE
expect_decl_error "option depth bound" 2 invalid_option_value "$(cat "$TMP/deep.json")"

LARGE_COUNT_JSON="$TMP/large-count.json"
node --input-type=module -e '
import Fs from "node:fs"
const go = []
for (let i = 0; i < 1025; i++) go.push({ key: "F1", name: "go " + i, path: "~" })
Fs.writeFileSync(process.argv[1], JSON.stringify({ schema: "trich-init-input/v1", go }))
' "$LARGE_COUNT_JSON"
expect_decl_error "entry count bound" 2 init_config_too_large "$(cat "$LARGE_COUNT_JSON")"

LARGE_FILE_JSON="$TMP/large-file.json"
node --input-type=module -e '
import Fs from "node:fs"
Fs.writeFileSync(process.argv[1], "{\"schema\":\"trich-init-input/v1\",\"pad\":\"" + "x".repeat(1024 * 1024) + "\"}")
' "$LARGE_FILE_JSON"
rm -f "$ERR_DIR/init.json"
cp "$LARGE_FILE_JSON" "$ERR_DIR/init.json"
chmod 600 "$ERR_DIR/init.json"
expect_exit 2 "file size bound" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" \
  XDG_CONFIG_HOME="$ERR_XDG" "$INIT_BIN" --profile-dir "$ERR_DIR" --json
assert_contains "file size bound code" "$LAST_ERR" '"code":"init_file_too_large"'
assert_not_contains "file size bound stdout secret" "$LAST_OUT" "$SECRET_ERR"
assert_not_contains "file size bound stderr secret" "$LAST_ERR" "$SECRET_ERR"

rm -f "$ERR_DIR/init.json"
ln -s "$TMP/does-not-matter.json" "$ERR_DIR/init.json"
expect_exit 2 "symlink init.json refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" \
  XDG_CONFIG_HOME="$ERR_XDG" "$INIT_BIN" --profile-dir "$ERR_DIR" --json
assert_contains "symlink init.json code" "$LAST_ERR" '"code":"init_symlink"'
rm -f "$ERR_DIR/init.json"

write_json "$ERR_DIR/init.json" <<'JSON'
{"schema":"trich-init-input/v1"}
JSON
chmod 666 "$ERR_DIR/init.json"
expect_exit 2 "writable init.json refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" \
  XDG_CONFIG_HOME="$ERR_XDG" "$INIT_BIN" --profile-dir "$ERR_DIR" --json
assert_contains "writable init.json code" "$LAST_ERR" '"code":"init_unsafe_permissions"'
rm -f "$ERR_DIR/init.json"
mkdir "$ERR_DIR/init.json"
chmod 700 "$ERR_DIR/init.json"
expect_exit 2 "directory init.json refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" \
  XDG_CONFIG_HOME="$ERR_XDG" "$INIT_BIN" --profile-dir "$ERR_DIR" --json
assert_contains "directory init.json code" "$LAST_ERR" '"code":"init_not_regular"'
rmdir "$ERR_DIR/init.json"

UNSAFE_DIR="$TMP/unsafe-dir"
mkdir -p "$UNSAFE_DIR"
chmod 777 "$UNSAFE_DIR"
write_json "$UNSAFE_DIR/init.json" <<'JSON'
{"schema":"trich-init-input/v1"}
JSON
expect_exit 2 "unsafe profile dir refused" env -u TRICH_NATIVE_PROFILE_DIR HOME="$ERR_HOME" \
  XDG_CONFIG_HOME="$ERR_XDG" "$INIT_BIN" --profile-dir "$UNSAFE_DIR" --json
assert_contains "unsafe profile dir code" "$LAST_ERR" '"code":"invalid_profile_dir"'
pass "validation, security and bounds"

# invalid init.json fails before any profile store write / persisted state
BAD_WRITE_DIR="$TMP/bad-write"
mkdir -p "$BAD_WRITE_DIR"
chmod 700 "$BAD_WRITE_DIR"
expect_ok "seed bad-write profile option" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" \
  XDG_CONFIG_HOME="$TMP/bad-write-xdg" "$PROFILE_BIN" --profile Main \
  --profile-dir "$BAD_WRITE_DIR" opt set keep.opt '"original"'
expect_ok "seed bad-write profile state" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" \
  XDG_CONFIG_HOME="$TMP/bad-write-xdg" "$PROFILE_BIN" --profile Main \
  --profile-dir "$BAD_WRITE_DIR" set state trich-profile-config/v1 \
  '{"commands":[],"bindings":[],"places":[],"roots":[]}'
cp "$BAD_WRITE_DIR/profile.json" "$TMP/bad-write-before.db"
write_json "$BAD_WRITE_DIR/init.json" <<JSON
{"schema":"trich-init-input/v1","options":{"leaked.opt":"$SECRET_ERR"},"go":[{"key":"bad key","name":"go x","path":"~"}]}
JSON
expect_exit 2 "invalid init.json profile-config" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" \
  XDG_CONFIG_HOME="$TMP/bad-write-xdg" "$CONFIG_BIN" --profile Main \
  --profile-dir "$BAD_WRITE_DIR" --json
assert_contains "invalid init.json profile-config code" "$LAST_ERR" '"code":"invalid_key"'
assert_not_contains "invalid init.json profile-config no secret" "$LAST_ERR" "$SECRET_ERR"
assert_not_contains "invalid init.json profile-config stdout no secret" "$LAST_OUT" "$SECRET_ERR"
cmp -s "$BAD_WRITE_DIR/profile.json" "$TMP/bad-write-before.db" \
  || fail "invalid init.json modified profile store"
assert_contains "persisted option survives invalid init.json" \
  <(env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" XDG_CONFIG_HOME="$TMP/bad-write-xdg" \
    "$PROFILE_BIN" --profile Main --profile-dir "$BAD_WRITE_DIR" get opt keep.opt 2>/dev/null) '"original"'
pass "invalid declarative config fails before writes"

# conflict policy: init.json canonical, init.mjs ignored with warning and
# never evaluated; invalid init.json never falls back to init.mjs.
CONFLICT_DIR="$TMP/conflict"
mkdir -p "$CONFLICT_DIR"
chmod 700 "$CONFLICT_DIR"
SIDE_EFFECT="$TMP/legacy-side-effect"
cat >"$CONFLICT_DIR/init.mjs" <<EOF
import Fs from 'node:fs'
Fs.writeFileSync('$SIDE_EFFECT', 'executed')
throw new Error('$SECRET_ERR')
export function init({ Opt }) { Opt.set('from.legacy', '$SECRET_ERR') }
EOF
chmod 600 "$CONFLICT_DIR/init.mjs"
write_json "$CONFLICT_DIR/init.json" <<'JSON'
{"schema":"trich-init-input/v1","options":{"from.declarative":true}}
JSON
expect_ok "conflict declarative wins" env -u TRICH_NATIVE_PROFILE_DIR HOME="$BASE_HOME" \
  XDG_CONFIG_HOME="$TMP/conflict-xdg" "$CONFIG_BIN" --profile Main \
  --profile-dir "$CONFLICT_DIR" --json
assert_contains "conflict option applied" "$LAST_OUT" '"from.declarative":true'
assert_contains "conflict warning" "$LAST_OUT" '{"code":"legacy_init_ignored"}'
assert_not_contains "conflict legacy not applied" "$LAST_OUT" 'from.legacy'
assert_not_contains "conflict legacy secret not leaked" "$LAST_OUT" "$SECRET_ERR"
[ ! -e "$SIDE_EFFECT" ] || fail "legacy init.mjs was evaluated when init.json exists"
printf '{ invalid json' >"$CONFLICT_DIR/init.json"
chmod 600 "$CONFLICT_DIR/init.json"
cp "$CONFLICT_DIR/profile.json" "$TMP/conflict-before.db"
expect_exit 2 "invalid init.json no legacy fallback" env -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$BASE_HOME" XDG_CONFIG_HOME="$TMP/conflict-xdg" "$CONFIG_BIN" --profile Main \
  --profile-dir "$CONFLICT_DIR" --json
assert_contains "invalid init.json no fallback code" "$LAST_ERR" '"code":"invalid_init_json"'
cmp -s "$CONFLICT_DIR/profile.json" "$TMP/conflict-before.db" \
  || fail "invalid conflict init.json wrote store"
pass "conflict policy and no JS evaluation for declarative path"

# ---------------------------------------------------------------------------
# precedence, --no-write read-only, profile/global isolation, zero-write launch
# ---------------------------------------------------------------------------
PREC_HOME="$TMP/prec-home"
PREC_XDG="$TMP/prec-xdg"
PREC_PROF="$PREC_XDG/trich/profile/Main"
mkdir -p "$PREC_HOME"
prec_profile() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$PREC_HOME" XDG_CONFIG_HOME="$PREC_XDG" "$PROFILE_BIN" "$@"
}
prec_config() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$PREC_HOME" XDG_CONFIG_HOME="$PREC_XDG" "$CONFIG_BIN" "$@"
}
expect_ok "precedence global fontSize" prec_profile --global opt set core.fontSize 18
expect_ok "precedence global shared" prec_profile --global opt set --string shared.key global
expect_ok "precedence global only" prec_profile --global opt set global.only true
expect_ok "precedence profile fontSize" prec_profile opt set core.fontSize 21
expect_ok "precedence profile shared" prec_profile opt set --string shared.key profile
expect_ok "precedence profile only" prec_profile opt set profile.only 1
write_json "$PREC_PROF/init.json" <<'JSON'
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 23,
    "shared.key": "init",
    "init.only": "yes",
    "core.theme.mode": "light"
  }
}
JSON
PREC_GLOBAL_DB="$PREC_XDG/trich/global.json"
PREC_PROF_DB="$PREC_PROF/profile.json"
cp "$PREC_PROF_DB" "$TMP/prec-profile-before.db"
cp "$PREC_GLOBAL_DB" "$TMP/prec-global-before.db"
expect_ok "precedence no-write config" prec_config --no-write --json
cp "$LAST_OUT" "$TMP/prec-nowrite.json"
assert_empty "precedence no-write stderr" "$LAST_ERR"
cmp -s "$PREC_PROF_DB" "$TMP/prec-profile-before.db" || fail "--no-write modified profile db"
cmp -s "$PREC_GLOBAL_DB" "$TMP/prec-global-before.db" || fail "--no-write modified global db"
PREC_JSON="$TMP/prec-nowrite.json" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.PREC_JSON, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.options["core.fontSize"] !== 23) fail("font precedence")
if (d.options["shared.key"] !== "init") fail("shared precedence")
if (d.options["global.only"] !== true || d.options["profile.only"] !== 1) fail("other layers")
if (d.options["core.theme.mode"] !== "light") fail("theme option")
const fm = d.option_meta["core.fontSize"]
if (fm.source !== "init" || fm.shadowed !== true) fail("font meta " + JSON.stringify(fm))
if (JSON.stringify(fm.layers) !== "{\"global\":18,\"init\":23}") fail("font layers " + JSON.stringify(fm.layers))
if (d.option_meta["shared.key"].source !== "init") fail("shared source")
' || fail "precedence/no-write contract"

expect_ok "precedence write config" prec_config --json
cp "$LAST_OUT" "$TMP/prec-write1.json"
assert_contains "init persisted profile" <(prec_profile opt get core.fontSize) '23'
assert_contains "global untouched" <(prec_profile --global opt get shared.key) '"global"'
assert_not_contains "global not polluted by init.only" <(prec_profile --global opt list) 'init.only'
[ "$(cat "$PREC_XDG/trich/global.json" | wc -c)" -gt 0 ] || fail "global db missing"
cmp -s "$PREC_GLOBAL_DB" "$TMP/prec-global-before.db" || fail "write launch modified global db"

export PREC_PROF_DB PREC_GLOBAL_DB
node --input-type=module -e '
import Fs from "node:fs"
const out = {
  profile: { mtime: Fs.statSync(process.env.PREC_PROF_DB, { bigint: true }).mtimeNs.toString(),
             size: Fs.statSync(process.env.PREC_PROF_DB).size,
             hash: Fs.readFileSync(process.env.PREC_PROF_DB).toString("base64") },
  global: { mtime: Fs.statSync(process.env.PREC_GLOBAL_DB, { bigint: true }).mtimeNs.toString(),
            size: Fs.statSync(process.env.PREC_GLOBAL_DB).size,
            hash: Fs.readFileSync(process.env.PREC_GLOBAL_DB).toString("base64") }
}
Fs.writeFileSync(process.argv[1], JSON.stringify(out))
' "$TMP/prec-db-before.json"
sleep 0.05
expect_ok "precedence second launch" prec_config --json
cmp -s "$TMP/prec-write1.json" "$LAST_OUT" || fail "second launch config changed"
node --input-type=module -e '
import Fs from "node:fs"
const before = JSON.parse(Fs.readFileSync(process.argv[1], "utf8"))
const profile = { mtime: Fs.statSync(process.env.PREC_PROF_DB, { bigint: true }).mtimeNs.toString(),
                  size: Fs.statSync(process.env.PREC_PROF_DB).size,
                  hash: Fs.readFileSync(process.env.PREC_PROF_DB).toString("base64") }
const global = { mtime: Fs.statSync(process.env.PREC_GLOBAL_DB, { bigint: true }).mtimeNs.toString(),
                 size: Fs.statSync(process.env.PREC_GLOBAL_DB).size,
                 hash: Fs.readFileSync(process.env.PREC_GLOBAL_DB).toString("base64") }
if (JSON.stringify(before.profile) !== JSON.stringify(profile)) process.exit(1)
if (JSON.stringify(before.global) !== JSON.stringify(global)) process.exit(2)
' "$TMP/prec-db-before.json" || fail "unchanged launch modified JSON stores"
[ ! -e "$PREC_PROF_DB-wal" ] || fail "unchanged launch created temp/lock files"

FRESH_XDG="$TMP/fresh-no-write-xdg"
FRESH_DIR="$TMP/fresh-no-write-profile"
mkdir -p "$FRESH_DIR"
chmod 700 "$FRESH_DIR"
write_json "$FRESH_DIR/init.json" <<'JSON'
{"schema":"trich-init-input/v1","options":{"fresh.opt":1}}
JSON
FRESH_BEFORE=$(tree_snapshot "$FRESH_DIR")
expect_ok "fresh no-write declarative" env -u TRICH_NATIVE_PROFILE_DIR HOME="$PREC_HOME" \
  XDG_CONFIG_HOME="$FRESH_XDG" "$CONFIG_BIN" --profile Main --profile-dir "$FRESH_DIR" --no-write --json
assert_contains "fresh no-write option" "$LAST_OUT" '"fresh.opt":1'
[ ! -e "$FRESH_XDG/trich" ] || fail "fresh --no-write created global/profile root"
assert_eq "fresh no-write profile untouched" "$(tree_snapshot "$FRESH_DIR")" "$FRESH_BEFORE"
pass "precedence, --no-write isolation, zero-write second launch"

# ---------------------------------------------------------------------------
# store.setMany: one batch covers opt+state, prevalidates whole batch, no-op empty
# ---------------------------------------------------------------------------
BATCH_API="$TMP/batch-api"
mkdir -p "$BATCH_API"
chmod 700 "$BATCH_API"
PROFILE_MOD="$PROFILE_MOD" BATCH_API="$BATCH_API" node --input-type=module -e '
import Path from "node:path"
import { pathToFileURL } from "node:url"
const { openProfile } = await import(pathToFileURL(process.env.PROFILE_MOD).href)
const dir = process.env.BATCH_API
const store = openProfile({ name: "Main", dir, env: {}, home: dir, xdgConfigHome: dir })
const count = store.setMany({
  opt: [ { key: "batch.a", value: 1 }, { key: "batch.b", value: { z: 2 } } ],
  state: [ { key: "batch.state", value: { ok: true } } ]
})
if (count !== 3) throw new Error("batch count " + count)
if (store.getOpt("batch.a") !== 1 || store.getOpt("batch.b").z !== 2) throw new Error("opt batch")
if (store.getState("batch.state").ok !== true) throw new Error("state batch")
if (store.setMany({}) !== 0) throw new Error("empty batch wrote")
let rejected = false
try {
  store.setMany({ opt: [ { key: "batch.c", value: 3 }, { key: "bad\u0000key", value: 4 } ] })
} catch { rejected = true }
if (!rejected) throw new Error("invalid batch accepted")
if (store.getOpt("batch.c") !== undefined) throw new Error("invalid batch partially wrote")
store.close()
' || fail "setMany batch contract"
pass "store.setMany combined transaction and prevalidation"

# ---------------------------------------------------------------------------
# profile management: list/copy/delete recognize init.json
# ---------------------------------------------------------------------------
MGMT_XDG="$TMP/mgmt-xdg"
MGMT_ROOT="$MGMT_XDG/trich/profile"
MGMT_HOME="$TMP/mgmt-home"
mkdir -p "$MGMT_HOME"
mgmt() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$MGMT_HOME" XDG_CONFIG_HOME="$MGMT_XDG" "$PROFILE_BIN" "$@"
}
mgmt --profile Main path >/dev/null
write_json "$MGMT_ROOT/Main/init.json" <<'JSON'
{"schema":"trich-init-input/v1","options":{"mgmt.opt":1}}
JSON
expect_ok "profiles list init.json" mgmt profiles --json
MGMT_OUT="$LAST_OUT" MGMT_ROOT="$MGMT_ROOT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.MGMT_OUT, "utf8"))
const main = d.profiles.find(p => p.name === "Main")
if (!main || !main.init || !main.init_safe || main.init_mode !== "600" || !main.safe) process.exit(1)
' || fail "profiles init.json listing"
expect_ok "copy profile with init.json" mgmt copy Main Copyd
assert_contains "copy json init true" <(mgmt copy Main Copye --json) '"init":true'
[ -f "$MGMT_ROOT/Copyd/init.json" ] || fail "copy missed init.json"
assert_eq "copy init.json mode" "$(stat -c '%a' "$MGMT_ROOT/Copyd/init.json")" "600"
cmp -s "$MGMT_ROOT/Main/init.json" "$MGMT_ROOT/Copyd/init.json" || fail "copy init.json differs"
expect_ok "delete profile with init.json" mgmt delete Main --yes
[ ! -e "$MGMT_ROOT/Main" ] || fail "delete profile left init.json profile"
pass "profile management init.json"

# ---------------------------------------------------------------------------
# read-only doctor on init.json profile (counts/metadata only, no writes/leaks)
# ---------------------------------------------------------------------------
DOC_PROF="$TMP/doc-profile"
DOC_RT="$TMP/doc-runtime"
DOC_HOME="$TMP/doc-home"
DOC_XDG="$TMP/doc-xdg"
DOC_SECRET="DOC_SECRET_SENTINEL_7b62"
mkdir -p "$DOC_PROF" "$DOC_HOME"
chmod 700 "$DOC_PROF"
write_json "$DOC_PROF/init.json" <<JSON
{"schema":"trich-init-input/v1","options":{"doc.secret":"$DOC_SECRET","doc.opt":true},"go":[{"key":"F1","name":"go doc","path":"~"}]}
JSON
DOC_BEFORE=$(tree_snapshot "$DOC_PROF")
expect_ok "doctor declarative init" env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$DOC_HOME" XDG_CONFIG_HOME="$DOC_XDG" timeout 15 "$LAUNCHER" doctor \
  --profile Main --profile-dir "$DOC_PROF" --runtime "$DOC_RT"
assert_contains "doctor init.json path" "$LAST_OUT" "[ok] profile init: valid ($DOC_PROF/init.json; options=2 commands=1 bindings=1 places=0 roots=1 warnings=0)"
assert_not_contains "doctor no secret" "$LAST_OUT" "$DOC_SECRET"
assert_not_contains "doctor no secret stderr" "$LAST_ERR" "$DOC_SECRET"
[ ! -e "$DOC_PROF/profile.json" ] || fail "doctor created profile.json"
[ ! -e "$DOC_RT" ] || fail "doctor created runtime"
assert_eq "doctor init.json readonly" "$(tree_snapshot "$DOC_PROF")" "$DOC_BEFORE"
pass "doctor declarative init.json"

# ---------------------------------------------------------------------------
# concise measurement: synthetic temp fixture load, steady-state stage, and
# first-write many-options improvement (legacy init.mjs vs declarative init.json)
# ---------------------------------------------------------------------------
MEASURE_TMP="$TMP/measure"
mkdir -p "$MEASURE_TMP"
HERE="$HERE" CONFIG_MOD="$CONFIG_MOD" PROFILE_MOD="$PROFILE_MOD" MEASURE_TMP="$MEASURE_TMP" \
  node --input-type=module >"$TMP/measure.out" <<'NODE'
import Fs from 'node:fs'
import Path from 'node:path'
import { performance } from 'node:perf_hooks'
import { pathToFileURL } from 'node:url'
const { loadProfileConfig } = await import(pathToFileURL(process.env.CONFIG_MOD).href)
const { openProfile } = await import(pathToFileURL(process.env.PROFILE_MOD).href)
const tmp = process.env.MEASURE_TMP
const n = 200
const opts = {}
for (let i = 0; i < n; i++) opts['perf.opt' + String(i).padStart(4, '0')] = { i, s: 'value-' + i }
function makeLegacy(dir) {
  Fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
  let s = 'export function init({ Opt, go, bind, place, Cmd, Pane, root }) {\n'
  for (let i = 0; i < n; i++)
    s += `  Opt.set(${JSON.stringify('perf.opt' + String(i).padStart(4, '0'))}, ${JSON.stringify(opts['perf.opt' + String(i).padStart(4, '0')])})\n`
  for (let i = 0; i < 22; i++) s += `  go(${JSON.stringify('A-g ' + String.fromCharCode(97 + i))}, ${JSON.stringify('go cmd ' + i)}, "~")\n`
  for (let i = 0; i < 9; i++) s += `  bind(${JSON.stringify('C-x ' + String.fromCharCode(97 + i))}, "save")\n`
  for (let i = 0; i < 10; i++) s += `  place(${JSON.stringify('Place ' + i)}, "~", ${JSON.stringify('A-p ' + String.fromCharCode(97 + i))})\n`
  s += '}\n'
  Fs.writeFileSync(dir + '/init.mjs', s, { mode: 0o600 })
}
function makeDeclarative(dir) {
  Fs.mkdirSync(dir, { recursive: true, mode: 0o700 })
  const go = []
  for (let i = 0; i < 22; i++) go.push({ key: 'A-g ' + String.fromCharCode(97 + i), name: 'go cmd ' + i, path: '~' })
  const bindings = []
  for (let i = 0; i < 9; i++) bindings.push({ key: 'C-x ' + String.fromCharCode(97 + i), command: 'save' })
  const places = []
  for (let i = 0; i < 10; i++) places.push({ name: 'Place ' + i, path: '~', key: 'A-p ' + String.fromCharCode(97 + i) })
  Fs.writeFileSync(dir + '/init.json', JSON.stringify({ schema: 'trich-init-input/v1', options: opts, go, bindings, places }), { mode: 0o600 })
}
const common = { profile: 'Main', env: {}, home: tmp, xdgConfigHome: tmp }
async function measure(dir, kind) {
  let t = performance.now()
  const first = await loadProfileConfig({ ...common, profileDir: dir })
  const firstWriteMs = performance.now() - t
  if (Object.keys(first.options).length < n)
    throw new Error('first write persisted too few options')
  t = performance.now()
  await loadProfileConfig({ ...common, profileDir: dir })
  const steadyMs = performance.now() - t
  const samples = []
  for (let i = 0; i < 11; i++) {
    t = performance.now()
    await loadProfileConfig({ ...common, profileDir: dir, write: false })
    samples.push(performance.now() - t)
  }
  samples.sort((a, b) => a - b)
  const noWriteMs = samples[5]
  return { kind, firstWriteMs, steadyMs, noWriteMs }
}
const legacyDir = Path.join(tmp, 'legacy')
const declDir = Path.join(tmp, 'decl')
makeLegacy(legacyDir)
makeDeclarative(declDir)
const legacy = await measure(legacyDir, 'legacy-init.mjs')
const decl = await measure(declDir, 'declarative-init.json')
for (const [ dir, label ] of [ [ legacyDir, 'legacy' ], [ declDir, 'declarative' ] ]) {
  const check = openProfile({ ...common, dir })
  const optsCount = Object.keys(check.listOpt()).length
  const state = check.getState('trich-profile-config/v1')
  check.close()
  if (optsCount < n || !state || !Array.isArray(state.commands) || state.commands.length === 0)
    throw new Error(label + ' batch persisted options/state incorrectly')
}
const singleDir = Path.join(tmp, 'single')
Fs.mkdirSync(singleDir, { recursive: true, mode: 0o700 })
let t = performance.now()
const store = openProfile({ ...common, dir: singleDir })
for (let i = 0; i < n; i++)
  store.setOpt('perf.opt' + String(i).padStart(4, '0'), opts['perf.opt' + String(i).padStart(4, '0')])
store.close()
const perOptionMs = performance.now() - t
const report = { options: n, legacy, decl, perOptionMs }
console.log('measure: ' + JSON.stringify(report))
if (!(decl.firstWriteMs < perOptionMs / 3))
  throw new Error('declarative batched first write not materially faster: ' + decl.firstWriteMs + ' vs ' + perOptionMs)
if (!(legacy.firstWriteMs < perOptionMs / 3))
  throw new Error('legacy batched first write not materially faster: ' + legacy.firstWriteMs + ' vs ' + perOptionMs)
NODE
cat "$TMP/measure.out"
pass "synthetic temp-profile measurement"

echo "check: ALL PASS"
