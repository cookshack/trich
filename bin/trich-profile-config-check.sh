#!/usr/bin/env bash
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
BIN="$HERE/trich-profile-config"
MOD="$HERE/trich-profile-config.mjs"
PROFILE_BIN="$HERE/trich-profile"
INIT_MOD="$HERE/trich-init.mjs"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-profile-config-check.$$"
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

write_init() {
  path=$1
  mkdir -p "$(dirname -- "$path")"
  cat >"$path"
  chmod 600 "$path"
}

node --check "$MOD"
node --check "$INIT_MOD"
bash -n "$BIN" "$0"
pass "syntax"

# ---------------------------------------------------------------------------
# help and CLI errors
# ---------------------------------------------------------------------------

expect_ok "help --help" "$BIN" --help
assert_contains "help usage" "$LAST_OUT" 'usage: trich-profile-config'
assert_contains "help schema" "$LAST_OUT" 'trich-init/v1'
assert_contains "help profile" "$LAST_OUT" '--profile NAME'
assert_contains "help profile-dir" "$LAST_OUT" '--profile-dir DIR'
assert_contains "help json" "$LAST_OUT" '--json'
assert_contains "help no-write" "$LAST_OUT" '--no-write'
assert_contains "help storage opt" "$LAST_OUT" 'opt table'
assert_contains "help storage state" "$LAST_OUT" 'trich-profile-config/v1'
assert_contains "help missing init" "$LAST_OUT" 'init_missing'
assert_contains "help merge" "$LAST_OUT" 'merge/override'
expect_ok "help -h" "$BIN" -h
expect_ok "help positional" "$BIN" help
expect_ok "help ignores invalid profile" "$BIN" --profile bad --help
expect_exit 2 "unknown option" "$BIN" --no-such-option
assert_contains "unknown option error code" "$LAST_ERR" '"code":"invalid_arguments"'
assert_empty "unknown option stdout" "$LAST_OUT"
expect_exit 2 "missing profile value" "$BIN" --profile
expect_exit 2 "missing profile-dir value" "$BIN" --profile-dir
expect_exit 2 "unexpected positional" "$BIN" extra
expect_exit 2 "double json eq" "$BIN" --json=1
for bad in main MAIN Main1 A aa Main- " Main" Main_ Aaa1 ""; do
  expect_exit 2 "reject invalid profile [$bad]" "$BIN" --profile "$bad"
  assert_contains "invalid profile code [$bad]" "$LAST_ERR" '"code":"invalid_profile"'
done
SECRET_CLI='SECRET_CLI_SENTINEL'
expect_exit 2 "secret profile rejected" "$BIN" --profile "$SECRET_CLI"
assert_not_contains "secret profile stdout" "$LAST_OUT" "$SECRET_CLI"
assert_not_contains "secret profile stderr" "$LAST_ERR" "$SECRET_CLI"
NO_NODE_PATH="$TMP/no-node-path"
mkdir -p "$NO_NODE_PATH"
expect_ok "Go profile-config CLI runs without node on PATH" env PATH="$NO_NODE_PATH" "$BIN" --help
assert_contains "no-node help usage" "$LAST_OUT" 'usage: trich-profile-config'
pass "help and CLI argument errors"

# ---------------------------------------------------------------------------
# missing init: not an error, empty effective config, optional no-write
# ---------------------------------------------------------------------------

export HOME_DIR="$TMP/home"
export XDG_DIR="$TMP/xdg"
mkdir -p "$HOME_DIR" "$HOME_DIR/src/trich" "$HOME_DIR/src" "$HOME_DIR/foo"

cli_default() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$HOME_DIR" XDG_CONFIG_HOME="$XDG_DIR" "$BIN" "$@"
}

profile_cli() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$HOME_DIR" XDG_CONFIG_HOME="$XDG_DIR" "$PROFILE_BIN" "$@"
}

expect_ok "missing init config" cli_default --json
cp "$LAST_OUT" "$TMP/missing.json"
assert_empty "missing init no stderr" "$LAST_ERR"
export MISS_JSON="$TMP/missing.json" XDG_DIR
node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.MISS_JSON, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
const keys = Object.keys(d).join(",")
if (keys !== "bindings,commands,init_file,option_meta,options,places,profile,roots,schema,warnings") fail("keys " + keys)
if (d.schema !== "trich-init/v1" || d.profile !== "Main") fail("schema/profile")
if (d.init_file !== process.env.XDG_DIR + "/trich/profile/Main/init.json") fail("init_file " + d.init_file)
const optKeys = Object.keys(d.options)
if (optKeys.join(",") !== [...optKeys].sort().join(",")) fail("options keys not sorted")
for (const k of [ "core.fontSize", "core.theme.mode", "code.mounts.extra" ])
  if (d.options[k] !== undefined) fail("dynamic default materialized " + k)
if (d.options["minimap.enabled"] !== true || d.options["minimap.text.type"] !== "blocks"
    || d.options["ruler.col"] !== 100 || d.options["ruler.enabled"] !== true
    || d.options["core.throwOnWarn.enabled"] !== false
    || JSON.stringify(d.options["core.vc.github.pr.dirs"]) !== "{}"
    || d.options["code.agent"] !== "planner"
    || d.options["code.provider.agent"] !== "ollama"
    || d.options["code.model.agent"] !== "deepseek-v4.1-flash:1214"
    || d.options["code.variant.agent"] !== ""
    || d.options["code.thinking"] !== "mid"
    || d.options["query.search.url.prefix"] !== "https://google.com/search?q="
    || d.options["query.model.local"] !== "mistral"
    || d.options["top.intervalMs"] !== 1000
    || d.options["top.sort.field"] !== "cpu_pct"
    || d.options["top.commandMode"] !== "full"
    || d.options["top.showPerCpu"] !== true
    || d.options["top.showMemLines"] !== true
    || d.options["top.units"] !== "human"
    || JSON.stringify(d.options["top.hiddenColumns"]) !== "[]"
    || d.options["top.sort.direction"] !== undefined)
  fail("static defaults missing")
const metaKeys = Object.keys(d.option_meta || {})
if (metaKeys.join(",") !== [...metaKeys].sort().join(",")) fail("option_meta keys not sorted")
for (const k of [ "minimap.enabled", "core.fontSize", "core.theme.mode", "code.mounts.extra" ])
  if (!d.option_meta[k]) fail("option_meta missing " + k)
const mm = d.option_meta["minimap.enabled"]
if (mm.type !== "bool" || mm.default !== true || mm.source !== "default"
    || mm.shadowed !== false || mm.sensitive !== false
    || JSON.stringify(mm.layers) !== "{}") fail("static meta shape " + JSON.stringify(mm))
const re = d.option_meta["ruler.enabled"]
if (re.type !== "bool" || re.default !== true || re.source !== "default"
    || re.shadowed !== false || re.sensitive !== false
    || JSON.stringify(re.layers) !== "{}") fail("ruler enabled meta shape " + JSON.stringify(re))
const rc = d.option_meta["ruler.col"]
if (rc.type !== "int" || rc.default !== 100 || rc.source !== "default"
    || rc.shadowed !== false || rc.sensitive !== false
    || JSON.stringify(rc.layers) !== "{}") fail("ruler col meta shape " + JSON.stringify(rc))
const fsmeta = d.option_meta["core.fontSize"]
if (fsmeta.type !== "int" || fsmeta.min !== 6 || fsmeta.max !== 128
    || fsmeta.dynamic !== true || fsmeta.source !== "default"
    || fsmeta.default !== undefined) fail("font meta shape " + JSON.stringify(fsmeta))
const tm = d.option_meta["core.theme.mode"]
if (tm.type !== "str" || tm.dynamic !== true
    || JSON.stringify(tm.enum) !== JSON.stringify([ "dark", "light" ])
    || tm.source !== "default") fail("theme meta shape " + JSON.stringify(tm))
const mnt = d.option_meta["code.mounts.extra"]
if (mnt.type !== "array" || mnt.dynamic !== true
    || JSON.stringify(mnt.default) !== "[]") fail("mounts meta shape " + JSON.stringify(mnt))
const prd = d.option_meta["core.vc.github.pr.dirs"]
if (prd.type !== "struct" || prd.value_type !== "str"
    || JSON.stringify(prd.default) !== "{}") fail("pr dirs meta shape " + JSON.stringify(prd))
const tsi = d.option_meta["top.intervalMs"]
if (tsi.type !== "int" || tsi.min !== 100 || tsi.max !== 60000
    || tsi.default !== 1000 || tsi.source !== "default"
    || tsi.shadowed !== false) fail("top interval meta shape " + JSON.stringify(tsi))
const tsk = d.option_meta["top.sort.field"]
if (tsk.type !== "str" || tsk.default !== "cpu_pct" || !tsk.enum.includes("mem_pct")
    || !tsk.enum.includes("ref")) fail("top sort key meta shape " + JSON.stringify(tsk))
const tsd = d.option_meta["top.sort.direction"]
if (tsd.type !== "str" || tsd.dynamic !== true || tsd.default !== undefined
    || JSON.stringify(tsd.enum) !== JSON.stringify([ "asc", "desc" ]))
  fail("top sort direction meta shape " + JSON.stringify(tsd))
const thc = d.option_meta["top.hiddenColumns"]
if (thc.type !== "array" || JSON.stringify(thc.default) !== "[]"
    || !Array.isArray(thc.items) || !thc.items.includes("rss_bytes")
    || !thc.items.includes("ref")) fail("top hidden columns meta shape " + JSON.stringify(thc))
for (const f of [ "commands", "bindings", "places", "roots" ]) if (JSON.stringify(d[f]) !== "[]") fail(f)
if (JSON.stringify(d.warnings) !== "[{\"code\":\"init_missing\"}]") fail("warnings " + JSON.stringify(d.warnings))
' || fail "missing init contract"
expect_ok "missing init deterministic" cli_default --json
cmp -s "$TMP/missing.json" "$LAST_OUT" || fail "missing init output changed"
[ -f "$XDG_DIR/trich/profile/Main/profile.json" ] || fail "missing init did not open/create profile store"
assert_eq "profile dir mode" "$(stat -c '%a' "$XDG_DIR/trich/profile/Main")" "700"
assert_eq "profile db mode" "$(stat -c '%a' "$XDG_DIR/trich/profile/Main/profile.json")" "600"

MISS_XDG="$TMP/no-write-xdg"
expect_ok "no-write missing profile does not create store" env -u TRICH_NATIVE_PROFILE_DIR HOME="$HOME_DIR" XDG_CONFIG_HOME="$MISS_XDG" "$BIN" --no-write --json
assert_contains "no-write missing warning" "$LAST_OUT" '"warnings":[{"code":"init_missing"}]'
[ ! -e "$MISS_XDG/trich/profile/Main" ] || fail "no-write created profile dir"
pass "missing init and no-write"

# ---------------------------------------------------------------------------
# valid init.json -> JSON store persistence and deterministic effective config
# ---------------------------------------------------------------------------

PROF_DIR="$XDG_DIR/trich/profile/Main"
write_init "$PROF_DIR/init.json" <<'INIT_EOF'
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 14,
    "code.mounts.extra": [ { "path": "~/foo", "value": 0 }, { "path": "~/src" } ],
    "nested.opt": { "z": 9, "a": 1 }
  },
  "go": [ { "key": "C-c d", "name": "go dot", "path": "~/src/trich" } ],
  "bindings": [
    { "key": "C-c b", "command": "goto line" },
    { "key": "C-c z", "command": "go cmd dot" }
  ],
  "places": [
    { "name": "Mark", "path": "~/src/trich", "key": "C-c m" },
    { "name": "Other", "path": ":foo" }
  ],
  "commands": [ { "name": "go cmd dot", "path": "~/src/trich" } ],
  "roots": [ "~/src" ]
}
INIT_EOF

expect_ok "valid init config" cli_default --json
cp "$LAST_OUT" "$TMP/init1.json"
assert_empty "valid init no stderr" "$LAST_ERR"
expect_ok "valid init deterministic" cli_default --json
cmp -s "$TMP/init1.json" "$LAST_OUT" || fail "valid init output changed between runs"
expect_ok "save valid init config snapshot" cp "$TMP/init1.json" "$TMP/init-saved.json"

export INIT1_JSON="$TMP/init1.json" PROF_DIR HOME_DIR
node --input-type=module -e '
import Fs from "node:fs"
const fail = m => { console.error("assert: " + m); process.exit(1) }
const d = JSON.parse(Fs.readFileSync(process.env.INIT1_JSON, "utf8"))
const home = process.env.HOME_DIR
const rp = p => Fs.realpathSync(p)
if (d.schema !== "trich-init/v1" || d.profile !== "Main") fail("schema/profile")
if (d.init_file !== process.env.PROF_DIR + "/init.json") fail("init_file")
if (d.options["core.fontSize"] !== 14) fail("fontSize")
if (JSON.stringify(d.options["code.mounts.extra"]) !== JSON.stringify([ { path: "~/foo", value: 0 }, { path: "~/src" } ])) fail("mounts")
if (JSON.stringify(d.options["nested.opt"]) !== "{\"a\":1,\"z\":9}") fail("nested")
const cmds = Object.fromEntries(d.commands.map(c => [ c.name, c ]))
if (cmds["go dot"].resolved_path !== rp(home + "/src/trich")) fail("go dot")
if (cmds["go cmd dot"].key !== null) fail("cmd dot")
if (JSON.stringify(d.bindings) !== JSON.stringify([
  { command: "goto line", key: "C-c b" },
  { command: "go dot", key: "C-c d" },
  { command: "go mark", key: "C-c m" },
  { command: "go cmd dot", key: "C-c z" }
])) fail("bindings " + JSON.stringify(d.bindings))
if (JSON.stringify(d.places) !== JSON.stringify([
  { name: "Mark", path: "~/src/trich", resolved_path: rp(home + "/src/trich") },
  { name: "Other", path: ":foo", resolved_path: rp(home + "/foo") }
])) fail("places")
if (!d.roots.includes(rp(home + "/src")) || !d.roots.includes(rp(home + "/src/trich"))) fail("roots")
if (JSON.stringify(d.warnings) !== "[]") fail("warnings")

const doc = JSON.parse(Fs.readFileSync(process.env.PROF_DIR + "/profile.json", "utf8"))
if (doc.schema !== "trich-profile-store/v1" || doc.scope !== "profile" || doc.profile !== "Main")
  fail("profile store schema")
const opt = id => doc.opt[id]
if (opt("core.fontSize") !== 14) fail("store opt core.fontSize")
if (JSON.stringify(opt("code.mounts.extra")) !== JSON.stringify([ { path: "~/foo", value: 0 }, { path: "~/src" } ])) fail("store opt mounts")
if (!Object.hasOwn(doc.state, "trich-profile-config/v1")) fail("store state key missing")
const state = doc.state["trich-profile-config/v1"]
if (Object.keys(state).sort().join(",") !== "bindings,commands,places,roots") fail("state keys " + Object.keys(state).join(","))
if (!Array.isArray(state.commands) || state.commands.length !== 3) fail("state commands")
if (!Array.isArray(state.bindings) || state.bindings.length !== 4) fail("state bindings")
if (!Array.isArray(state.places) || state.places.length !== 2) fail("state places")
if (!Array.isArray(state.roots) || state.roots.length < 2) fail("state roots")
' || fail "init to store contract"

expect_ok "trich-profile reads persisted opt" profile_cli --profile Main get opt core.fontSize
assert_eq "trich-profile persisted opt value" "$(cat "$LAST_OUT")" "14"
expect_ok "trich-profile lists persisted opt keys" profile_cli --profile Main list opt --json
assert_contains "trich-profile opt key present" "$LAST_OUT" '"core.fontSize":14'
assert_contains "trich-profile opt mounts present" "$LAST_OUT" '"code.mounts.extra":[{"path":"~/foo","value":0},{"path":"~/src"}]'
pass "init.json to JSON store persistence"

# ---------------------------------------------------------------------------
# reload without init.json: persisted options remain, stale init state ignored
# ---------------------------------------------------------------------------

mv "$PROF_DIR/init.json" "$TMP/init-saved.json"
expect_ok "reload without init" cli_default --json
cp "$LAST_OUT" "$TMP/reload.json"
assert_empty "reload no stderr" "$LAST_ERR"
export RELOAD_JSON="$TMP/reload.json" INIT1_JSON="$TMP/init1.json"
node --input-type=module -e '
import Fs from "node:fs"
const fail = m => { console.error("assert: " + m); process.exit(1) }
const a = JSON.parse(Fs.readFileSync(process.env.INIT1_JSON, "utf8"))
const b = JSON.parse(Fs.readFileSync(process.env.RELOAD_JSON, "utf8"))
if (b.schema !== "trich-init/v1" || b.profile !== "Main") fail("schema/profile")
if (b.init_file !== a.init_file) fail("init_file changed")
if (JSON.stringify(b.options) !== JSON.stringify(a.options)) fail("reload changed options")
for (const field of [ "commands", "bindings", "places", "roots" ])
  if (JSON.stringify(b[field]) !== "[]") fail("reload reused stale init state " + field + ": " + JSON.stringify(b[field]))
if (JSON.stringify(b.warnings) !== "[{\"code\":\"init_missing\"}]") fail("reload warnings " + JSON.stringify(b.warnings))
' || fail "reload persisted config contract"
expect_ok "reload deterministic" cli_default --json
cmp -s "$TMP/reload.json" "$LAST_OUT" || fail "reload output changed"
pass "reload without init.json"

# ---------------------------------------------------------------------------
# merge/override behavior
# ---------------------------------------------------------------------------

WORK_DIR="$XDG_DIR/trich/profile/Work"
expect_ok "seed Work persisted opt" profile_cli --profile Work set opt core.fontSize 10
expect_ok "seed Work persisted option" profile_cli --profile Work set opt 'persisted.keep' '{"z":1,"a":2}'
expect_ok "seed Work mounts" profile_cli --profile Work set opt 'code.mounts.extra' '[{"path":"~/old"}]'
expect_ok "seed Work old state" profile_cli --profile Work set state trich-profile-config/v1 '{"commands":[{"name":"old"}],"bindings":[],"places":[],"roots":[]}'
write_init "$WORK_DIR/init.json" <<'INIT_EOF'
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 22,
    "code.mounts.extra": [ { "path": "~/new" } ],
    "new.option": true
  },
  "places": [ { "name": "NewPlace", "path": "~/src" } ]
}
INIT_EOF
expect_ok "merge init into Work" cli_default --profile Work --json
cp "$LAST_OUT" "$TMP/work1.json"
export WORK1_JSON="$TMP/work1.json" WORK_DIR
node --input-type=module -e '
import Fs from "node:fs"
const fail = m => { console.error("assert: " + m); process.exit(1) }
const d = JSON.parse(Fs.readFileSync(process.env.WORK1_JSON, "utf8"))
if (d.options["core.fontSize"] !== 22) fail("init did not override fontSize")
if (JSON.stringify(d.options["code.mounts.extra"]) !== "[{\"path\":\"~/new\"}]") fail("init did not override mounts")
if (d.options["new.option"] !== true) fail("init option not merged")
if (JSON.stringify(d.options["persisted.keep"]) !== "{\"a\":2,\"z\":1}") fail("unrelated persisted opt lost")
if (d.commands.length !== 0) fail("old commands not replaced")
if (JSON.stringify(d.places.map(p => p.name)) !== "[\"NewPlace\"]") fail("places not replaced")
const doc = JSON.parse(Fs.readFileSync(process.env.WORK_DIR + "/profile.json", "utf8"))
const keep = doc.opt["persisted.keep"]
const state = doc.state["trich-profile-config/v1"]
if (keep.a !== 2 || keep.z !== 1) fail("store persisted.keep")
if (state.commands.length !== 0 || state.places.length !== 1) fail("store state replacement")
' || fail "merge/override contract"

write_init "$WORK_DIR/init.json" <<'INIT_EOF'
{"schema":"trich-init-input/v1","options":{"core.fontSize":24}}
INIT_EOF
expect_ok "second init overrides" cli_default --profile Work --json
assert_contains "second init fontSize" "$LAST_OUT" '"core.fontSize":24'
assert_contains "second init kept persisted option" "$LAST_OUT" '"persisted.keep":{"a":2,"z":1}'
assert_contains "second init cleared places" "$LAST_OUT" '"places":[]'
pass "merge/override behavior"

# ---------------------------------------------------------------------------
# invalid init fails safely without changing persisted config
# ---------------------------------------------------------------------------

BAD_DIR="$XDG_DIR/trich/profile/Bad"
expect_ok "seed Bad option" profile_cli --profile Bad set opt keep '"original"'
SECRET='PROFILE_CONFIG_SECRET_SENTINEL_41f8'
write_init "$BAD_DIR/init.json" <<'INIT_EOF'
{"schema":"trich-init-input/v1","options":{"leaked":"PROFILE_CONFIG_SECRET_SENTINEL_41f8",}
INIT_EOF
expect_exit 2 "syntax error init" cli_default --profile Bad --json
assert_empty "syntax error stdout" "$LAST_OUT"
assert_contains "syntax error code" "$LAST_ERR" '"code":"invalid_init_json"'
assert_not_contains "syntax error secret stderr" "$LAST_ERR" "$SECRET"
expect_ok "persisted opt survives invalid init" profile_cli --profile Bad get opt keep
assert_eq "persisted opt unchanged" "$(cat "$LAST_OUT")" '"original"'

write_init "$BAD_DIR/init.json" <<'INIT_EOF'
{"schema":"wrong","options":{"leaked":"PROFILE_CONFIG_SECRET_SENTINEL_41f8"}}
INIT_EOF
expect_exit 2 "invalid schema init" cli_default --profile Bad --json
assert_empty "invalid schema stdout" "$LAST_OUT"
assert_contains "invalid schema code" "$LAST_ERR" '"code":"invalid_init_schema"'
assert_not_contains "invalid schema secret stdout" "$LAST_OUT" "$SECRET"
assert_not_contains "invalid schema secret stderr" "$LAST_ERR" "$SECRET"

REAL_INIT="$TMP/real-init.json"
write_init "$REAL_INIT" <<'INIT_EOF'
{"schema":"trich-init-input/v1","options":{"leaked.opt":true}}
INIT_EOF
rm -f "$BAD_DIR/init.json"
ln -s "$REAL_INIT" "$BAD_DIR/init.json"
expect_exit 2 "symlink init refused" cli_default --profile Bad --json
assert_contains "symlink init code" "$LAST_ERR" '"code":"init_symlink"'
expect_ok "symlink init did not write" profile_cli --profile Bad get opt keep
assert_eq "symlink persisted opt unchanged" "$(cat "$LAST_OUT")" '"original"'
pass "invalid init safe failure"

# ---------------------------------------------------------------------------
# global opt layer: merge precedence, delete/fallback, init override,
# invalid-global warning without values, no-write read-only, determinism.
# ---------------------------------------------------------------------------

CG_HOME="$TMP/cg-home"
CG_XDG="$TMP/cg-xdg"
mkdir -p "$CG_HOME"
cg_profile() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$CG_HOME" XDG_CONFIG_HOME="$CG_XDG" "$PROFILE_BIN" "$@"
}
cg_config() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$CG_HOME" XDG_CONFIG_HOME="$CG_XDG" "$BIN" "$@"
}
CG_GLOBAL="$CG_XDG/trich/global.json"
CG_PROF="$CG_XDG/trich/profile/Main"

# Absent global: no warning, no global store created, output deterministic.
expect_ok "global absent config" cg_config --json
assert_not_contains "absent global no warning" "$LAST_OUT" 'global_store_invalid'
cp "$LAST_OUT" "$TMP/cg-absent1.json"
expect_ok "global absent config deterministic" cg_config --json
cmp -s "$TMP/cg-absent1.json" "$LAST_OUT" || fail "global absent output changed"
[ ! -e "$CG_GLOBAL" ] || fail "config loader created absent global store"

# --no-write on a fresh profile creates neither profile nor global store.
CG_NOWRITE="$TMP/cg-nowrite-xdg"
expect_ok "no-write absent profile/global" env -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$CG_HOME" XDG_CONFIG_HOME="$CG_NOWRITE" "$BIN" --no-write --json
assert_contains "no-write warning init_missing" "$LAST_OUT" '"code":"init_missing"'
assert_not_contains "no-write no global warning" "$LAST_OUT" 'global_store_invalid'
[ ! -e "$CG_NOWRITE/trich" ] || fail "--no-write created profile/global root"

# Absent DB under an unsafe global directory warns generically, continues
# without the global layer, and never creates global.db.
CG_UNSAFE_XDG="$TMP/cg-unsafe-xdg"
CG_UNSAFE_DIR="$CG_UNSAFE_XDG/trich"
CG_UNSAFE_PROF="$TMP/cg-unsafe-prof"
mkdir -p "$CG_UNSAFE_DIR" "$CG_UNSAFE_PROF"
chmod 770 "$CG_UNSAFE_DIR"
expect_ok "cg unsafe seed profile" cg_profile --profile Main \
  --profile-dir "$CG_UNSAFE_PROF" opt set profile.only 1
cp "$CG_UNSAFE_PROF/profile.json" "$TMP/cg-unsafe-prof-before.db"
expect_ok "unsafe absent global warns generically" env -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$CG_HOME" XDG_CONFIG_HOME="$CG_UNSAFE_XDG" "$BIN" --profile Main \
  --profile-dir "$CG_UNSAFE_PROF" --no-write --json
CG_UNSAFE="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const raw = Fs.readFileSync(process.env.CG_UNSAFE, "utf8")
const d = JSON.parse(raw)
if (!d.warnings.some(w => w.code === "global_store_invalid")) process.exit(1)
if (d.options["profile.only"] !== 1) process.exit(2)
if (d.options["core.fontSize"] !== undefined) process.exit(3)
' || fail "unsafe absent global warning/fallback contract"
assert_not_contains "unsafe absent global no secret" "$LAST_ERR" 'CG_GLOBAL_OPT_SECRET_7b31'
[ ! -e "$CG_UNSAFE_DIR/global.json" ] || fail "no-write config created unsafe absent global"
assert_eq "unsafe absent global dir mode" "$(stat -c '%a' "$CG_UNSAFE_DIR")" "770"
cmp -s "$CG_UNSAFE_PROF/profile.json" "$TMP/cg-unsafe-prof-before.db" \
  || fail "no-write config modified profile db with unsafe absent global"

CG_SYM_XDG="$TMP/cg-sym-xdg"
CG_SYM_TARGET="$TMP/cg-sym-target"
mkdir -p "$CG_SYM_XDG" "$CG_SYM_TARGET"
chmod 700 "$CG_SYM_TARGET"
ln -s "$CG_SYM_TARGET" "$CG_SYM_XDG/trich"
expect_ok "symlink absent global warns generically" env -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$CG_HOME" XDG_CONFIG_HOME="$CG_SYM_XDG" "$BIN" --profile Main \
  --profile-dir "$CG_UNSAFE_PROF" --no-write --json
CG_SYM_OUT="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.CG_SYM_OUT, "utf8"))
if (!d.warnings.some(w => w.code === "global_store_invalid")) process.exit(1)
if (d.options["profile.only"] !== 1) process.exit(2)
' || fail "symlink absent global warning/fallback contract"
[ ! -e "$CG_SYM_TARGET/global.json" ] || fail "no-write config created symlink-target global"

CG_SAFE_XDG="$TMP/cg-safe-xdg"
mkdir -p "$CG_SAFE_XDG/trich"
chmod 700 "$CG_SAFE_XDG/trich"
expect_ok "safe absent-dir global no warning" env -u TRICH_NATIVE_PROFILE_DIR \
  HOME="$CG_HOME" XDG_CONFIG_HOME="$CG_SAFE_XDG" "$BIN" --profile Main \
  --profile-dir "$CG_UNSAFE_PROF" --no-write --json
assert_not_contains "safe absent-dir no global warning" "$LAST_OUT" 'global_store_invalid'
[ ! -e "$CG_SAFE_XDG/trich/global.json" ] \
  || fail "no-write config created safe absent global"

# Seed global and profile layers.
CG_SECRET='CG_GLOBAL_OPT_SECRET_7b31'
expect_ok "cg global fontSize" cg_profile --global opt set core.fontSize 18
expect_ok "cg global theme" cg_profile --global opt set core.theme.mode '"light"'
expect_ok "cg global mounts" cg_profile --global opt set code.mounts.extra '[{"path":"~/global"}]'
expect_ok "cg global shared" cg_profile --global opt set shared.key '"global"'
expect_ok "cg global only" cg_profile --global opt set global.only true
expect_ok "cg global secret" cg_profile --global --string opt set auth.secret "$CG_SECRET"
expect_ok "cg profile fontSize override" cg_profile opt set core.fontSize 21
expect_ok "cg profile shared override" cg_profile opt set shared.key '"profile"'
expect_ok "cg profile only" cg_profile opt set profile.only 1

expect_ok "global+profile merge" cg_config --no-write --json
cp "$LAST_OUT" "$TMP/cg-merge1.json"
expect_ok "global+profile merge deterministic" cg_config --no-write --json
cmp -s "$TMP/cg-merge1.json" "$LAST_OUT" || fail "global+profile output changed"
assert_not_contains "merge no global warning" "$LAST_OUT" 'global_store_invalid'
assert_empty "merge no stderr" "$LAST_ERR"
CG_MERGE="$LAST_OUT" CG_PROF="$CG_PROF" CG_GLOBAL="$CG_GLOBAL" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.CG_MERGE, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.options["core.fontSize"] !== 21) fail("profile did not win fontSize")
if (d.options["shared.key"] !== "profile") fail("profile did not win shared.key")
if (d.options["global.only"] !== true) fail("global.only missing")
if (d.options["profile.only"] !== 1) fail("profile.only missing")
if (d.options["core.theme.mode"] !== "light") fail("global theme missing")
if (JSON.stringify(d.options["code.mounts.extra"]) !== "[{\"path\":\"~/global\"}]") fail("global mounts")
if (d.options["auth.secret"] === undefined) fail("global option value not loaded")
const pdoc = JSON.parse(Fs.readFileSync(process.env.CG_PROF + "/profile.json", "utf8"))
const rows = Object.keys(pdoc.opt).sort()
if (rows.includes("global.only") || rows.includes("core.theme.mode") || rows.includes("code.mounts.extra"))
  fail("global options copied into profile store: " + rows.join(","))
if (!rows.includes("profile.only") || !rows.includes("core.fontSize")) fail("profile keys missing: " + rows.join(","))
' || fail "global+profile merge contract"

# Delete profile key -> falls back to global; delete global key -> gone.
expect_ok "delete profile shared key" cg_profile opt delete shared.key
expect_ok "delete profile fontSize" cg_profile opt delete core.fontSize
expect_ok "fallback after profile deletes" cg_config --no-write --json
CG_FALLBACK="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.CG_FALLBACK, "utf8"))
if (d.options["shared.key"] !== "global") process.exit(1)
if (d.options["core.fontSize"] !== 18) process.exit(1)
if (d.options["global.only"] !== true) process.exit(1)
' || fail "delete fallback to global failed"
expect_ok "delete global only key" cg_profile --global opt delete global.only
expect_ok "delete global shared key" cg_profile --global opt delete shared.key
expect_ok "fallback after global deletes" cg_config --no-write --json
CG_FALLBACK2="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.CG_FALLBACK2, "utf8"))
if (d.options["shared.key"] !== undefined) process.exit(1)
if (d.options["global.only"] !== undefined) process.exit(1)
if (d.options["core.fontSize"] !== 18) process.exit(1)
' || fail "delete global fallback failed"

# init.json still overrides both global and profile layers.
write_init "$CG_PROF/init.json" <<'INIT_EOF'
{"schema":"trich-init-input/v1","options":{"core.fontSize":23,"shared.key":"init","init.only":"yes"}}
INIT_EOF
expect_ok "init overrides global+profile" cg_config --json
CG_INIT="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.CG_INIT, "utf8"))
if (d.options["core.fontSize"] !== 23) process.exit(1)
if (d.options["shared.key"] !== "init") process.exit(1)
if (d.options["init.only"] !== "yes") process.exit(1)
if (d.options["core.theme.mode"] !== "light") process.exit(1)
' || fail "init did not override global+profile"
expect_ok "init persisted to profile only" cg_profile --profile Main opt get shared.key
assert_eq "profile has init override" "$(cat "$LAST_OUT")" '"init"'
expect_ok "global unchanged by init" cg_profile --global opt get core.theme.mode
assert_eq "global theme intact after init" "$(cat "$LAST_OUT")" '"light"'
expect_exit 1 "global shared stays deleted" cg_profile --global opt get shared.key
rm -f "$CG_PROF/init.json"

# Invalid/corrupt global store: generic warning code, no value leak, profile
# layer still works; --no-write leaves corrupt global and profile untouched.
cp "$CG_GLOBAL" "$TMP/cg-global-backup.db"
cp "$CG_PROF/profile.json" "$TMP/cg-profile-backup.db"
printf 'CORRUPT CG_GLOBAL_OPT_SECRET_7b31 bytes' >"$CG_GLOBAL"
chmod 600 "$CG_GLOBAL"
expect_ok "invalid global warns generically" cg_config --no-write --json
CG_BAD="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const raw = Fs.readFileSync(process.env.CG_BAD, "utf8")
const d = JSON.parse(raw)
if (raw.includes("CG_GLOBAL_OPT_SECRET_7b31")) process.exit(1)
if (!d.warnings.some(w => w.code === "global_store_invalid")) process.exit(1)
if (d.options["profile.only"] !== 1) process.exit(1)
if (d.options["core.theme.mode"] !== undefined) process.exit(1)
' || fail "invalid global warning/fallback contract"
assert_not_contains "invalid global no secret stderr" "$LAST_ERR" "$CG_SECRET"
assert_not_contains "invalid global no secret stdout" "$LAST_OUT" "$CG_SECRET"
cmp -s "$CG_GLOBAL" <(printf 'CORRUPT CG_GLOBAL_OPT_SECRET_7b31 bytes') \
  || fail "invalid global modified by no-write config"
expect_ok "invalid global save profile snapshot" cp "$CG_PROF/profile.json" "$TMP/cg-profile-after.db"
cmp -s "$TMP/cg-profile-backup.db" "$TMP/cg-profile-after.db" \
  || fail "no-write config modified profile db with invalid global"
cp "$TMP/cg-global-backup.db" "$CG_GLOBAL"
chmod 600 "$CG_GLOBAL"
expect_ok "restored global valid" cg_config --no-write --json
assert_not_contains "restored global no warning" "$LAST_OUT" 'global_store_invalid'
pass "global layer merge/fallback/warning/no-write/determinism"

# ---------------------------------------------------------------------------
# option schema: static/dynamic defaults, global/profile/init precedence,
# invalid known layer fallback + generic warning, option_meta deterministic
# shape, no value leaks.
# ---------------------------------------------------------------------------
SC_HOME="$TMP/sc-home"
SC_XDG="$TMP/sc-xdg"
mkdir -p "$SC_HOME"
sc_profile() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_HOME" XDG_CONFIG_HOME="$SC_XDG" "$PROFILE_BIN" "$@"
}
sc_config() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$SC_HOME" XDG_CONFIG_HOME="$SC_XDG" "$BIN" "$@"
}
SC_GLOBAL="$SC_XDG/trich/global.json"
SC_PROF="$SC_XDG/trich/profile/Main"

expect_ok "schema fresh defaults" sc_config --no-write --json
cp "$LAST_OUT" "$TMP/sc-fresh1.json"
expect_ok "schema fresh deterministic" sc_config --no-write --json
cmp -s "$TMP/sc-fresh1.json" "$LAST_OUT" || fail "schema fresh output changed"
[ ! -e "$SC_XDG/trich" ] || fail "schema --no-write created profile/global root"
assert_not_contains "schema fresh no warning" "$LAST_OUT" 'option_value_invalid'

expect_ok "schema seed global ruler" sc_profile --global opt set ruler.col 80
expect_ok "schema seed global ruler enabled" sc_profile --global opt set ruler.enabled false
expect_ok "schema seed global minimap" sc_profile --global opt set minimap.enabled false
expect_ok "schema seed profile ruler" sc_profile opt set ruler.col 90
expect_ok "schema seed profile ruler enabled" sc_profile opt set ruler.enabled true
expect_ok "schema seed profile minimap" sc_profile opt set minimap.enabled true
expect_ok "schema seed profile bool" sc_profile opt set core.throwOnWarn.enabled true
write_init "$SC_PROF/init.json" <<'INIT_EOF'
{"schema":"trich-init-input/v1","options":{"ruler.col":95}}
INIT_EOF
expect_ok "schema init precedence config" sc_config --json
SC_PREC="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_PREC, "utf8"))
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (d.options["ruler.col"] !== 95) fail("ruler init value")
const rm = d.option_meta["ruler.col"]
if (rm.source !== "init" || rm.shadowed !== true) fail("ruler meta source/shadow " + JSON.stringify(rm))
if (JSON.stringify(rm.layers) !== "{\"global\":80,\"init\":95}") fail("ruler layers " + JSON.stringify(rm.layers))
if (d.options["ruler.enabled"] !== true) fail("ruler enabled profile precedence")
const re = d.option_meta["ruler.enabled"]
if (re.type !== "bool" || re.source !== "profile" || re.shadowed !== true
    || re.layers.global !== false || re.layers.profile !== true)
  fail("ruler enabled meta " + JSON.stringify(re))
const mm = d.option_meta["minimap.enabled"]
if (mm.source !== "profile" || mm.shadowed !== true) fail("minimap profile shadow " + JSON.stringify(mm))
if (mm.layers.global !== false || mm.layers.profile !== true) fail("minimap layers")
if (mm.default !== true || mm.type !== "bool") fail("minimap default/type")
' || fail "schema precedence/meta contract"
rm -f "$SC_PROF/init.json"
expect_ok "schema after init removed" sc_config --no-write --json
SC_PREC2="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_PREC2, "utf8"))
if (d.options["ruler.col"] !== 95) process.exit(1)
const rm = d.option_meta["ruler.col"]
if (rm.source !== "profile" || rm.shadowed !== true || rm.layers.global !== 80 || rm.layers.profile !== 95) process.exit(2)
if (!d.warnings.some(w => w.code === "init_missing")) process.exit(3)
' || fail "schema persisted init value/meta contract"
expect_ok "schema delete profile ruler" sc_profile opt delete ruler.col
expect_ok "schema delete profile ruler enabled" sc_profile opt delete ruler.enabled
expect_ok "schema delete profile minimap" sc_profile opt delete minimap.enabled
expect_ok "schema global fallback" sc_config --no-write --json
SC_PREC3="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_PREC3, "utf8"))
if (d.options["ruler.col"] !== 80) process.exit(1)
const rm = d.option_meta["ruler.col"]
if (rm.source !== "global" || rm.shadowed !== false || rm.layers.global !== 80 || rm.layers.profile !== undefined) process.exit(2)
const mm = d.option_meta["minimap.enabled"]
if (mm.source !== "global" || mm.shadowed !== false || d.options["minimap.enabled"] !== false) process.exit(3)
if (d.options["ruler.enabled"] !== false) process.exit(4)
const re = d.option_meta["ruler.enabled"]
if (re.source !== "global" || re.shadowed !== false || re.layers.global !== false || re.layers.profile !== undefined) process.exit(5)
' || fail "schema global fallback contract"
expect_ok "schema delete global ruler" sc_profile --global opt delete ruler.col
expect_ok "schema delete global ruler enabled" sc_profile --global opt delete ruler.enabled
expect_ok "schema default fallback" sc_config --no-write --json
SC_PREC4="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.SC_PREC4, "utf8"))
if (d.options["ruler.col"] !== 100) process.exit(1)
const rm = d.option_meta["ruler.col"]
if (rm.source !== "default" || rm.shadowed !== false || Object.keys(rm.layers).length !== 0) process.exit(2)
if (d.options["ruler.enabled"] !== true) process.exit(3)
const re = d.option_meta["ruler.enabled"]
if (re.source !== "default" || re.shadowed !== false || Object.keys(re.layers).length !== 0) process.exit(4)
' || fail "schema default fallback contract"

# Invalid known layer values are skipped with generic warning and fallback.
SC_BAD_FONT='SC_BAD_FONT_SENTINEL_7a1'
SC_BAD_BOOL='SC_BAD_BOOL_SENTINEL_7a2'
SC_BAD_RULER='SC_BAD_RULER_SENTINEL_7a3'
expect_ok "schema seed profile font for invalid fallback" sc_profile opt set core.fontSize 20
expect_ok "schema restore global minimap for fallback" sc_profile --global opt set minimap.enabled false
node --input-type=module - "$SC_GLOBAL" "$SC_PROF/profile.json" "$SC_BAD_FONT" "$SC_BAD_BOOL" "$SC_BAD_RULER" <<'NODE' || fail "cannot inject invalid layer values"
import Fs from "node:fs"
const [ gpath, ppath, badFont, badBool, badRuler ] = process.argv.slice(2)
const g = JSON.parse(Fs.readFileSync(gpath, "utf8"))
g.opt["core.fontSize"] = badFont
g.opt["ruler.col"] = badRuler
Fs.writeFileSync(gpath, JSON.stringify(g), { mode: 0o600 })
Fs.chmodSync(gpath, 0o600)
const p = JSON.parse(Fs.readFileSync(ppath, "utf8"))
p.opt["minimap.enabled"] = badBool
p.opt["ruler.col"] = badRuler
Fs.writeFileSync(ppath, JSON.stringify(p), { mode: 0o600 })
Fs.chmodSync(ppath, 0o600)
NODE
expect_ok "schema invalid layer fallback" sc_config --no-write --json
SC_BAD="$LAST_OUT" SC_ERR="$LAST_ERR" SC_BAD_FONT="$SC_BAD_FONT" SC_BAD_BOOL="$SC_BAD_BOOL" SC_BAD_RULER="$SC_BAD_RULER" node --input-type=module -e '
import Fs from "node:fs"
const raw = Fs.readFileSync(process.env.SC_BAD, "utf8")
const err = Fs.readFileSync(process.env.SC_ERR, "utf8")
const d = JSON.parse(raw)
const fail = m => { console.error("assert: " + m); process.exit(1) }
for (const secret of [ process.env.SC_BAD_FONT, process.env.SC_BAD_BOOL, process.env.SC_BAD_RULER ])
  if (raw.includes(secret) || err.includes(secret)) fail("invalid value leaked")
if (!d.warnings.some(w => w.code === "option_value_invalid")) fail("missing warning code")
const codes = d.warnings.map(w => w.code)
if (codes.join(",") !== [...codes].sort().join(",") || new Set(codes).size !== codes.length) fail("warnings not sorted/unique")
if (d.options["core.fontSize"] !== 20) fail("font did not fall back to profile")
if (d.option_meta["core.fontSize"].source !== "profile") fail("font source")
if (d.option_meta["core.fontSize"].layers.global !== undefined) fail("invalid global font in layers")
if (d.options["minimap.enabled"] !== false) fail("minimap did not fall back to global")
if (d.option_meta["minimap.enabled"].source !== "global") fail("minimap source")
if (d.options["ruler.col"] !== 100) fail("ruler did not fall back to default")
if (d.option_meta["ruler.col"].source !== "default") fail("ruler source")
' || fail "schema invalid layer fallback/warning contract"

# Invalid init known value is ignored, falls back, warns, and is not persisted.
SC_INIT_SECRET='SC_INIT_BAD_THEME_SENTINEL_7a4'
write_init "$SC_PROF/init.json" <<'INIT_EOF'
{"schema":"trich-init-input/v1","options":{"core.theme.mode":"SC_INIT_BAD_THEME_SENTINEL_7a4","core.fontSize":22}}
INIT_EOF
expect_ok "schema invalid init value" sc_config --json
SC_INIT="$LAST_OUT" SC_INIT_SECRET="$SC_INIT_SECRET" SC_PROF="$SC_PROF" node --input-type=module -e '
import Fs from "node:fs"
const raw = Fs.readFileSync(process.env.SC_INIT, "utf8")
const d = JSON.parse(raw)
const fail = m => { console.error("assert: " + m); process.exit(1) }
if (raw.includes(process.env.SC_INIT_SECRET))
  fail("invalid init value leaked")
if (!d.warnings.some(w => w.code === "option_value_invalid")) fail("invalid init warning missing")
if (d.options["core.theme.mode"] !== undefined) fail("invalid init theme materialized")
if (d.options["core.fontSize"] !== 22) fail("valid init font not applied")
if (d.option_meta["core.fontSize"].source !== "init") fail("valid init font source")
const doc = JSON.parse(Fs.readFileSync(process.env.SC_PROF + "/profile.json", "utf8"))
const theme = doc.opt["core.theme.mode"]
const font = doc.opt["core.fontSize"]
if (theme !== undefined && String(theme).includes(process.env.SC_INIT_SECRET))
  fail("invalid init value persisted")
if (font !== 22) fail("valid init font not persisted")
' || fail "schema invalid init fallback contract"
assert_not_contains "schema invalid init stderr no secret" "$LAST_ERR" "$SC_INIT_SECRET"
rm -f "$SC_PROF/init.json"
pass "option schema defaults/precedence/invalid fallback/meta/no-leak"

# ---------------------------------------------------------------------------
# global declarative init: precedence, merge, security, warnings, no-persist,
# zero-write steady state
# ---------------------------------------------------------------------------
GI_HOME="$TMP/gi-home"
GI_XDG="$TMP/gi-xdg"
GI_PROF="$GI_XDG/trich/profile/Main"
GI_WORK="$TMP/gi-work1"
GI_WORK_OTHER="$TMP/gi-work2"
GI_WORK3="$TMP/gi-work3"
GI_SECRET='GI_SECRET_SENTINEL_7c01'
GI_PROFILE_SECRET='GI_PROFILE_SECRET_SENTINEL_7c02'
mkdir -p "$GI_HOME" "$GI_XDG/trich" "$GI_PROF" "$GI_WORK" "$GI_WORK_OTHER" "$GI_WORK3"
chmod 700 "$GI_HOME" "$GI_XDG" "$GI_XDG/trich" "$GI_PROF" "$GI_WORK" "$GI_WORK_OTHER" "$GI_WORK3"
gi_profile() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$GI_HOME" XDG_CONFIG_HOME="$GI_XDG" "$PROFILE_BIN" "$@"
}
gi_config() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$GI_HOME" XDG_CONFIG_HOME="$GI_XDG" "$BIN" "$@"
}
expect_ok "global init seed global store font" gi_profile --global opt set core.fontSize 14
expect_ok "global init seed global store theme" gi_profile --global opt set core.theme.mode '"dark"'
expect_ok "global init seed global store minimap" gi_profile --global opt set minimap.enabled false
expect_ok "global init seed profile minimap" gi_profile opt set minimap.enabled true
write_init "$GI_XDG/trich/init.json" <<JSON
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 16,
    "core.theme.mode": "light",
    "auth.secret": "$GI_SECRET",
    "global.only": "gi",
    "code.mounts.extra": [ { "path": "$GI_WORK", "value": 0 }, { "path": "$GI_WORK_OTHER", "ro": 1 } ]
  },
  "commands": [ { "name": "shared", "path": "$GI_WORK" }, { "name": "globalcmd", "path": "$GI_WORK" } ],
  "bindings": [ { "key": "C-g s", "command": "save" }, { "key": "C-g x", "command": "globalcmd" } ],
  "places": [ { "name": "Shared", "path": "$GI_WORK" }, { "name": "GlobalPlace", "path": "$GI_WORK" } ],
  "roots": [ "$GI_WORK", "$GI_WORK_OTHER" ]
}
JSON
write_init "$GI_PROF/init.json" <<JSON
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 18,
    "auth.secret": "$GI_PROFILE_SECRET",
    "profile.only": "p"
  },
  "commands": [ { "name": "shared", "path": "$GI_WORK3" } ],
  "bindings": [ { "key": "C-g s", "command": "save2" }, { "key": "C-g y", "command": "profilecmd" } ],
  "places": [ { "name": "Shared", "path": "$GI_WORK3" } ],
  "roots": [ "$GI_WORK", "$GI_WORK3" ]
}
JSON
expect_ok "global init config precedence" gi_config --json
cp "$LAST_OUT" "$TMP/gi-first.json"
GI_FIRST="$TMP/gi-first.json" GI_PROF="$GI_PROF" GI_SECRET="$GI_SECRET" \
GI_PROFILE_SECRET="$GI_PROFILE_SECRET" GI_WORK="$GI_WORK" GI_WORK_OTHER="$GI_WORK_OTHER" GI_WORK3="$GI_WORK3" \
node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GI_FIRST, "utf8"))
const raw = Fs.readFileSync(process.env.GI_FIRST, "utf8")
const fail = m => { console.error("assert: " + m); process.exit(1) }
const opt = d.options
if (opt["core.fontSize"] !== 18) fail("fontSize profile init precedence")
if (opt["core.theme.mode"] !== "light") fail("theme global_init precedence")
if (opt["minimap.enabled"] !== true) fail("minimap profile opt precedence")
if (opt["auth.secret"] !== process.env.GI_PROFILE_SECRET) fail("secret profile init precedence")
if (opt["global.only"] !== "gi" || opt["profile.only"] !== "p") fail("global/profile only options")
if (JSON.stringify(opt["code.mounts.extra"]) !== JSON.stringify([
  { path: process.env.GI_WORK, value: 0 },
  { path: process.env.GI_WORK_OTHER, ro: 1 }
])) fail("mounts from global init")
const fm = d.option_meta["core.fontSize"]
if (fm.source !== "init" || fm.shadowed !== true) fail("font meta source/shadow")
if (fm.layers.global !== 14 || fm.layers.global_init !== 16 || fm.layers.init !== 18) fail("font layers " + JSON.stringify(fm.layers))
const tm = d.option_meta["core.theme.mode"]
if (tm.source !== "global_init" || tm.shadowed !== true || tm.layers.global !== "dark" || tm.layers.global_init !== "light")
  fail("theme meta " + JSON.stringify(tm))
const mm = d.option_meta["minimap.enabled"]
if (mm.source !== "profile" || mm.shadowed !== true || mm.layers.global !== false || mm.layers.profile !== true)
  fail("minimap meta " + JSON.stringify(mm))
const sm = d.option_meta["auth.secret"]
if (sm.source !== "init" || sm.sensitive !== true || sm.layers.global_init !== true || sm.layers.init !== true)
  fail("secret meta " + JSON.stringify(sm))
if (JSON.stringify(sm).includes(process.env.GI_SECRET) || JSON.stringify(sm).includes(process.env.GI_PROFILE_SECRET))
  fail("secret leaked in option_meta")
if (raw.includes("GI_PROFILE_SECRET_SENTINEL") === false) fail("expected profile secret in options")
const cmds = Object.fromEntries(d.commands.map(c => [ c.name, c.path ]))
if (Object.keys(cmds).length !== 2 || cmds.shared !== process.env.GI_WORK3 || cmds.globalcmd !== process.env.GI_WORK)
  fail("command merge " + JSON.stringify(cmds))
const binds = Object.fromEntries(d.bindings.map(b => [ b.key, b.command ]))
if (Object.keys(binds).length !== 3 || binds["C-g s"] !== "save2" || binds["C-g x"] !== "globalcmd" || binds["C-g y"] !== "profilecmd")
  fail("binding merge " + JSON.stringify(binds))
const places = Object.fromEntries(d.places.map(p => [ p.name, p.path ]))
if (Object.keys(places).length !== 2 || places.Shared !== process.env.GI_WORK3 || places.GlobalPlace !== process.env.GI_WORK)
  fail("place merge " + JSON.stringify(places))
const roots = [ ...d.roots ].sort()
const wantRoots = [ process.env.GI_WORK, process.env.GI_WORK_OTHER, process.env.GI_WORK3 ].sort()
if (JSON.stringify(roots) !== JSON.stringify(wantRoots)) fail("roots union " + JSON.stringify(roots))
if (d.warnings.length !== 0) fail("unexpected warnings " + JSON.stringify(d.warnings))
const store = JSON.parse(Fs.readFileSync(process.env.GI_PROF + "/profile.json", "utf8"))
if (Object.hasOwn(store.opt, "global.only") || Object.hasOwn(store.opt, "core.theme.mode"))
  fail("global init option persisted " + JSON.stringify(store.opt))
if (store.opt["core.fontSize"] !== 18) fail("profile init font not persisted")
const st = store.state["trich-profile-config/v1"]
if (st.commands.length !== 1 || st.commands[0].name !== "shared" || st.commands[0].path !== process.env.GI_WORK3)
  fail("global command persisted " + JSON.stringify(st.commands))
if (st.bindings.length !== 2 || st.places.length !== 1) fail("global state persisted " + JSON.stringify(st))
if (JSON.stringify([ ...st.roots ].sort()) !== JSON.stringify([ process.env.GI_WORK, process.env.GI_WORK3 ].sort()))
  fail("global root persisted " + JSON.stringify(st.roots))
' || fail "global init precedence/merge/no-persist contract"

cp "$GI_PROF/profile.json" "$TMP/gi-profile-before.json"
GI_MTIME_BEFORE=$(stat -c '%y' "$GI_PROF/profile.json")
sleep 0.05
expect_ok "global init steady config" gi_config --json
cmp -s "$TMP/gi-first.json" "$LAST_OUT" || fail "global init steady output changed"
cmp -s "$TMP/gi-profile-before.json" "$GI_PROF/profile.json" || fail "global init steady wrote profile store"
[ "$(stat -c '%y' "$GI_PROF/profile.json")" = "$GI_MTIME_BEFORE" ] || fail "global init steady touched profile store mtime"

# Global init changes recompute effective config without touching profile store.
write_init "$GI_XDG/trich/init.json" <<JSON
{
  "schema": "trich-init-input/v1",
  "options": { "core.fontSize": 16, "auth.secret": "$GI_SECRET", "global.only": "gi2" },
  "commands": [ { "name": "shared", "path": "$GI_WORK" }, { "name": "globalcmd", "path": "$GI_WORK" } ],
  "bindings": [ { "key": "C-g x", "command": "globalcmd" } ],
  "places": [ { "name": "Shared", "path": "$GI_WORK" } ],
  "roots": [ "$GI_WORK", "$GI_WORK_OTHER" ]
}
JSON
expect_ok "global init changed config" gi_config --json
GI_CHANGED="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GI_CHANGED, "utf8"))
if (d.options["global.only"] !== "gi2") process.exit(1)
if (d.options["core.theme.mode"] !== "dark") process.exit(2)
if (d.options["core.fontSize"] !== 18) process.exit(3)
if (!d.commands.some(c => c.name === "globalcmd")) process.exit(4)
' || { cat "$LAST_OUT" >&2; fail "global init change not recomputed"; }
cmp -s "$TMP/gi-profile-before.json" "$GI_PROF/profile.json" || fail "global init change wrote profile store"
[ "$(stat -c '%y' "$GI_PROF/profile.json")" = "$GI_MTIME_BEFORE" ] || fail "global init change touched profile store mtime"

# Invalid/unsafe global init warns and continues without a global layer.
write_init "$GI_XDG/trich/init.json" <<JSON
{"schema":"trich-init-input/v1","options":{"auth.secret":"$GI_SECRET",}}
JSON
expect_ok "global init invalid continues" gi_config --no-write --json
GI_INVALID="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GI_INVALID, "utf8"))
if (!d.warnings.some(w => w.code === "global_init_invalid")) process.exit(1)
if (d.options["global.only"] !== undefined) process.exit(2)
if (d.options["core.fontSize"] !== 18) process.exit(3)
if (d.options["core.theme.mode"] !== "dark") process.exit(4)
' || { cat "$LAST_OUT" >&2; fail "invalid global init warning/fallback"; }
assert_not_contains "global init invalid no secret" "$LAST_OUT" "$GI_SECRET"
assert_not_contains "global init invalid no secret stderr" "$LAST_ERR" "$GI_SECRET"
cmp -s "$TMP/gi-profile-before.json" "$GI_PROF/profile.json" || fail "invalid global init wrote profile store"

write_init "$GI_XDG/trich/init.json" <<JSON
{"schema":"trich-init-input/v1","options":{"global.only":"gi"}}
JSON
chmod 755 "$GI_XDG/trich"
expect_ok "global init unsafe dir continues" gi_config --no-write --json
GI_UNSAFE_DIR="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GI_UNSAFE_DIR, "utf8"))
if (!d.warnings.some(w => w.code === "global_init_invalid")) process.exit(1)
if (d.options["global.only"] !== undefined) process.exit(2)
' || fail "unsafe global init dir warning/fallback"
chmod 700 "$GI_XDG/trich"
chmod 666 "$GI_XDG/trich/init.json"
expect_ok "global init unsafe file continues" gi_config --no-write --json
assert_contains "global init unsafe file warning" "$LAST_OUT" '"code":"global_init_invalid"'
chmod 600 "$GI_XDG/trich/init.json"
mv "$GI_XDG/trich/init.json" "$TMP/gi-init-target.json"
ln -s "$TMP/gi-init-target.json" "$GI_XDG/trich/init.json"
expect_ok "global init symlink accepted" gi_config --no-write --json
GI_SYMLINK="$LAST_OUT" node --input-type=module -e '
import Fs from "node:fs"
const d = JSON.parse(Fs.readFileSync(process.env.GI_SYMLINK, "utf8"))
if (d.warnings.some(w => w.code === "global_init_invalid")) process.exit(1)
if (d.options["global.only"] !== "gi") process.exit(2)
' || { cat "$LAST_OUT" >&2; fail "safe global init symlink not loaded"; }
chmod 666 "$TMP/gi-init-target.json"
expect_ok "global init unsafe symlink target continues" gi_config --no-write --json
assert_contains "global init unsafe symlink target warning" "$LAST_OUT" '"code":"global_init_invalid"'
chmod 600 "$TMP/gi-init-target.json"
rm -f "$GI_XDG/trich/init.json"
ln -s "$TMP/gi-missing-target.json" "$GI_XDG/trich/init.json"
expect_ok "global init dangling symlink continues" gi_config --no-write --json
assert_contains "global init dangling symlink warning" "$LAST_OUT" '"code":"global_init_invalid"'
rm -f "$GI_XDG/trich/init.json"
pass "global declarative init precedence/merge/security/no-persist/zero-write"

# ---------------------------------------------------------------------------
# secret isolation and module API
# ---------------------------------------------------------------------------

SECRET_OUT="$TMP/secret.out"
: > "$SECRET_OUT"
env TRICH_PROFILE_SECRET="$SECRET" SECRET_TOKEN="$SECRET" HOME="$HOME_DIR" XDG_CONFIG_HOME="$XDG_DIR" "$BIN" --profile Work --json >>"$SECRET_OUT"
if grep -q "$SECRET" "$SECRET_OUT"; then
  fail "environment secret printed"
fi
if grep -aq "$SECRET" "$WORK_DIR/profile.json"; then
  fail "environment secret persisted"
fi

export MOD_URL="$MOD" INIT_MOD_URL="$INIT_MOD" API_TMP="$TMP"
node --input-type=module -e '
import Fs from "node:fs"
import Path from "node:path"
import assert from "node:assert/strict"
import { pathToFileURL } from "node:url"

const mod = await import(pathToFileURL(process.env.MOD_URL).href)
const initMod = await import(pathToFileURL(process.env.INIT_MOD_URL).href)
assert.equal(mod.CONFIG_STATE_KEY, "trich-profile-config/v1")
const tmp = process.env.API_TMP
const xdg = Path.join(tmp, "api-gi-xdg")
const giDir = Path.join(xdg, "trich")
const giPath = Path.join(giDir, "init.json")
Fs.mkdirSync(giDir, { recursive: true, mode: 0o700 })
Fs.chmodSync(xdg, 0o700)
Fs.chmodSync(giDir, 0o700)
const giOptions = { profile: "Api", env: {}, home: tmp, xdgConfigHome: xdg }
let g = initMod.evaluateGlobalInit(giOptions)
assert.equal(g.state, "absent")
Fs.writeFileSync(giPath, "{bad\n", { mode: 0o600 })
g = initMod.evaluateGlobalInit(giOptions)
assert.equal(g.state, "invalid")
assert.equal(g.reason, "init file is not valid JSON")
Fs.chmodSync(giPath, 0o666)
g = initMod.evaluateGlobalInit(giOptions)
assert.equal(g.state, "unsafe")
assert.equal(g.reason, "global init config mode 666 is group/other writable (expected no group/other write)")
Fs.unlinkSync(giPath)
const danglingTarget = Path.join(tmp, "api-gi-missing.json")
Fs.symlinkSync(danglingTarget, giPath)
g = initMod.evaluateGlobalInit(giOptions)
assert.equal(g.state, "unsafe")
assert.equal(g.reason, "global init config symlink target is missing (link -> " + danglingTarget + ")")
Fs.unlinkSync(giPath)
const dir = Path.join(tmp, "api-profile")
Fs.mkdirSync(dir, { mode: 0o700 })
const initPath = Path.join(dir, "init.json")
const options = { profile: "Api", profileDir: dir, env: {}, home: tmp, xdgConfigHome: tmp }
Fs.writeFileSync(initPath, JSON.stringify({ schema: "trich-init-input/v1", options: { "api.opt": "one" } }) + "\n", { mode: 0o600 })
let r = await mod.loadProfileConfig(options)
assert.equal(r.schema, "trich-init/v1")
assert.equal(r.profile, "Api")
assert.equal(r.options["api.opt"], "one")
assert.equal(r.warnings.length, 0)

const missingDir = Path.join(tmp, "api-missing")
r = await mod.loadProfileConfig({ profile: "Main", profileDir: missingDir, env: {}, home: tmp, xdgConfigHome: tmp, write: false })
assert.equal(Fs.existsSync(missingDir), false)
assert.equal(r.warnings[0].code, "init_missing")
assert.equal(r.options["api.opt"], undefined)

Fs.writeFileSync(initPath, JSON.stringify({ schema: "trich-init-input/v1", options: { "api.opt": "two" } }) + "\n", { mode: 0o600 })
r = await mod.loadProfileConfig({ ...options, write: false })
assert.equal(r.options["api.opt"], "two")
const store = (await import(pathToFileURL(process.env.MOD_URL.replace(/trich-profile-config\.mjs$/, "trich-profile.mjs")).href)).openProfile({ name: "Api", dir })
assert.equal(store.getOpt("api.opt"), "one")
store.close()

Fs.unlinkSync(initPath)
r = await mod.loadProfileConfig(options)
assert.equal(r.options["api.opt"], "one")
assert.equal(r.warnings[0].code, "init_missing")
' || fail "module api contract"
pass "secret isolation and module API"

echo "check: ALL PASS"
