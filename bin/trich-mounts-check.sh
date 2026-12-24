#!/usr/bin/env bash
# Deterministic check for trich-mounts: frozen oracle parity, CLI wiring,
# extras sources, init.mjs literal extraction, path safety, error exits, and
# secret non-leak/read-only behavior. The legacy js/main-code-mounts.mjs module
# is only read with --legacy-oracle (compare) or --update-oracle (re-record).
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
CLI="$HERE/trich-mounts"
MJS="$HERE/trich-mounts.mjs"
REPO_ROOT=$(cd -- "$HERE/.." && pwd)
ROOT=$REPO_ROOT
ELECTRON_ROOT="${TRICH_ELECTRON_ROOT:-$HOME/src/bred}"
export TRICH_ELECTRON_ROOT="$ELECTRON_ROOT"
ORACLE="$ELECTRON_ROOT/js/main-code-mounts.mjs"
ORACLE_FIXTURE="$HERE/fixtures/trich-mounts-oracle.json"
ORACLE_HELPER="$HERE/trich-mounts-oracle-fixture.mjs"
ORACLE_MODE=frozen

for arg in "$@"; do
  case "$arg" in
    --legacy-oracle) ORACLE_MODE=legacy ;;
    --update-oracle) ORACLE_MODE=update ;;
    -h|--help)
      echo "usage: trich-mounts-check.sh [--legacy-oracle|--update-oracle]"
      exit 0
      ;;
    *) echo "trich-mounts-check.sh: unknown option: $arg" >&2; exit 2 ;;
  esac
done

unset TRICH_MOUNTS_EXTRA

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-mounts-test.$$"
FX="$TMP/fx"
OUT="$TMP/out"
H="$FX/home"
W="$H/src/trich"
H2="$FX/home2"
W2="$H2/work"
D="$FX/data"
A="$FX/auth/auth.json"
WT="$FX/worktrees/run-1"
SENTINEL="trich-mounts-sentinel-$$-do-not-leak"

cleanup() {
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

mkdir -p "$TMP" "$FX" "$OUT"
chmod 700 "$TMP" "$FX" "$OUT"

[ -x "$CLI" ] || fail "missing executable $CLI"
[ -f "$MJS" ] || fail "missing $MJS"
[ -f "$ORACLE_HELPER" ] || fail "missing oracle fixture helper $ORACLE_HELPER"
[ -f "$ORACLE_FIXTURE" ] || [ "$ORACLE_MODE" = update ] || fail "missing frozen oracle fixture $ORACLE_FIXTURE"
if [ "$ORACLE_MODE" != frozen ]; then
  [ -f "$ORACLE" ] || fail "missing legacy oracle $ORACLE"
fi

bash -n "$CLI" || fail "bash -n $CLI failed"
node --check "$MJS" || fail "node --check $MJS failed"
pass "syntax (bash -n wrapper, node --check module)"

"$CLI" --help > "$OUT/help.txt" 2> "$OUT/help.err"
[ ! -s "$OUT/help.err" ] || fail "--help wrote stderr"
grep -q 'usage: trich-mounts' "$OUT/help.txt" || fail "--help missing usage"
grep -q 'candidates' "$OUT/help.txt" || fail "--help missing candidates"
grep -q -- '--extra-init' "$OUT/help.txt" || fail "--help missing --extra-init"
grep -q -- '--selected' "$OUT/help.txt" || fail "--help missing --selected"
pass "--help"

# Fixture tree: all builtins except ~/src/uoc, plus extras and infra files.
mkdir -p \
  "$H/fresh/main" "$H/src/review" "$H/src/review2" "$H/src/trich" \
  "$H/src/bin" "$H/src/conventions" "$H/sessions" \
  "$H/alts/main/openvas/plugins" "$H/alts/main/gvm/cert-data" \
  "$H/alts/main/gvm/scap-data" "$H/alts/main/gvm/data-objects/gvmd/22.04" \
  "$H/src/opencode" "$H/src/sync" "$H/src/infra" "$H/4" "$H/src/extra-ro" \
  "$H/src/fn-extra" "$H/src/decoy-cond" "$H/src/decoy-else" "$H/src/decoy-ternary" \
  "$H/src/decoy-never" "$H/src/decoy-fn" "$H/src/decoy-early" "$H/src/decoy-dead" \
  "$H/src/conflict-a" "$H/src/conflict-b" \
  "$H/.config/opencode" "$W/agents" "$D" "$WT" "$FX/auth" "$H2" "$W2"

printf '{"provider":{"key":"%s"}}\n' "$SENTINEL" > "$A"
printf '{"theme":"dark","secret":"%s"}\n' "$SENTINEL" > "$H/.config/opencode/opencode.json"
printf '# %s\n' "$SENTINEL" > "$H/.gitignore"
printf '{"state":"%s"}\n' "$SENTINEL" > "$D/state.json"

cat > "$FX/extras.json" <<'EOF'
[
  "~/src/sync",
  { "path": "~/src/infra", "value": 0, "ro": 1 },
  { "path": "~/4", "value": 0 },
  { "path": "~/src/extra-ro", "ro": 1 },
  { "path": "~/src/trich" }
]
EOF

cat > "$FX/selected.json" <<'EOF'
[ "~/src/sync", "~/4" ]
EOF

cat > "$FX/selected-object.json" <<'EOF'
{ "selected": [ "~/src/sync" ] }
EOF

cat > "$FX/init.mjs" <<EOF
import * as Opt from '../../js/opt.mjs'

// comment $SENTINEL
const decoy = "Opt.set('code.mounts.extra', [ '~/decoy-string' ])"
process.exit(97)
Opt.set('code.mounts.extra', [
  '~/src/sync',
  { path: '~/4', value: 0 },
  { path: '~/src/infra', value: 0, ro: 1 },
  { path: '~/src/opencode', ro: 0, value: 0 },
  { path: '~/missing-extra' },
])
EOF

cat > "$FX/init-declare.mjs" <<'EOF'
Opt.declare('code.mounts.extra', 'array', [
  '~/src/sync',
  { path: '~/src/infra', ro: 1, value: 0 },
])
EOF

cat > "$FX/init-nonliteral.mjs" <<EOF
// $SENTINEL
Opt.set('code.mounts.extra', makeList())
EOF

cat > "$FX/init-empty.mjs" <<EOF
// no assignment $SENTINEL
Opt.set('some.other.option', [ '~/not-mounts' ])
EOF

cat > "$FX/init-tricky.mjs" <<'EOF'
// Opt.set('code.mounts.extra', [ '~/comment-decoy' ])
const re = /Opt\.set\('code.mounts.extra', \[ '~regex-decoy' \]\)/
const tpl = `hello ${1 + 1}`
const quoted = "Opt.set('code.mounts.extra', [ '~/string-decoy' ])"
Opt.set('code.mounts.extra', [ '~/src/sync' ])
EOF

cat > "$FX/init-conditional.mjs" <<'EOF'
import * as Opt from '../../js/opt.mjs'

if (false)
  Opt.set('code.mounts.extra', [ '~/src/decoy-cond' ])
if (process.env.NOPE)
  Opt.set('code.mounts.extra', [ '~/src/decoy-cond' ])
else
  Opt.set('code.mounts.extra', [ '~/src/decoy-else' ])
EOF

cat > "$FX/init-fn.mjs" <<'EOF'
import * as Opt from '../../js/opt.mjs'

export
function init
()
{
  Opt.set('ruler.col', 80)
  Opt.set('code.mounts.extra', [ '~/src/fn-extra' ])
}
EOF

cat > "$FX/init-fn-conditional.mjs" <<'EOF'
export function init()
{
  if (false)
    Opt.set('code.mounts.extra', [ '~/src/decoy-fn' ])
}
EOF

cat > "$FX/init-early.mjs" <<'EOF'
export function init()
{
  if (process.env.NOPE)
    return
  Opt.set('code.mounts.extra', [ '~/src/decoy-early' ])
}
EOF

cat > "$FX/init-ternary.mjs" <<'EOF'
const flag = false
const value = flag ? Opt.set('code.mounts.extra', [ '~/src/decoy-ternary' ]) : null
EOF

cat > "$FX/init-never.mjs" <<'EOF'
function never()
{
  Opt.set('code.mounts.extra', [ '~/src/decoy-never' ])
}
EOF

cat > "$FX/init-dead.mjs" <<'EOF'
throw new Error('stops before assignment')
Opt.set('code.mounts.extra', [ '~/src/decoy-dead' ])
EOF

cat > "$FX/init-conflict.mjs" <<'EOF'
Opt.set('code.mounts.extra', [ '~/src/conflict-a' ])
Opt.set('code.mounts.extra', [ '~/src/conflict-b' ])
EOF

printf '[\n  "~/src/fn-extra"\n]\n' > "$FX/hardlink-source.json"
ln "$FX/hardlink-source.json" "$FX/hardlink-input.json"
ln "$A" "$FX/auth-hardlink.json"
ln -s "$FX/extras.json" "$FX/extras-symlink.json"
ln -s "$A" "$FX/auth-symlink.json"
printf '["%s"]\0' "$SENTINEL" > "$FX/binary.json"
printf '["\377\376%s"]' "$SENTINEL" > "$FX/invalid-utf8.json"
printf '{"secret":"%s"' "$SENTINEL" > "$FX/bad-json-file.json"
{
  printf '["%s",' "$SENTINEL"
  dd if=/dev/zero bs=1048576 count=2 2>/dev/null | tr '\0' ' '
  printf ']\n'
} > "$FX/oversized.json"
printf '[]\n' > "$FX/unsafe-mode.json"
chmod 666 "$FX/unsafe-mode.json"

snapshot_fx() {
  (
    cd "$FX"
    find . -printf 'ENTRY %p %y %s\n' | sort
    find . -type f -exec sha256sum {} + | sort
  )
}

snapshot_fx > "$OUT/tree-before.txt"

# Pure function parity against the frozen oracle fixture (or legacy module).
cat > "$TMP/parity.mjs" <<'EOF'
import Assert from 'node:assert/strict'
import { pathToFileURL } from 'node:url'

const ours = await import(pathToFileURL(process.argv[2]).href)
const { loadOracle } = await import(pathToFileURL(process.env.ORACLE_HELPER).href)
const oracle = await loadOracle({
  mode: process.env.ORACLE_MODE,
  legacyPath: process.env.ORACLE,
  fixturePath: process.env.ORACLE_FIXTURE,
  tokens: undefined,
  env: process.env,
})
const { deepStrictEqual, equal, ok } = Assert

const home = '/h'
const h = p => home + p
const all = () => 1
const fixtures = [
  { name: 'empty extras all exists', workingDir: '/w', home, exists: all,
    added: undefined, selected: null, dataDir: '/d', authPath: '/a' },
  { name: 'empty extras explicit empty selection', workingDir: '/w', home, exists: all,
    added: [], selected: [], dataDir: '/d', authPath: '/a' },
  { name: 'path strings and missing dirs', workingDir: '/w', home,
    exists: p => p == h('/src/sync') ? 0 : 1,
    added: [ '~/src/sync', '~/src/infra', '~' ], selected: null,
    dataDir: '/d', authPath: '/a' },
  { name: 'ro/value defaults and zero entries', workingDir: '/w', home, exists: all,
    added: [ { path: '~/4', value: 0 },
             { path: '~/src/infra', value: 0, ro: 1 },
             { path: '~/src/sync', ro: 1 },
             { path: '~/src/def', value: null },
             '~/src/bare' ],
    selected: null, dataDir: '/d', authPath: '/a' },
  { name: 'explicit selection includes zero entries and ro builtin', workingDir: '/w', home, exists: all,
    added: [ { path: '~/4', value: 0 },
             { path: '~/src/infra', value: 0, ro: 1 },
             { path: '~/src/sync', ro: 1 } ],
    selected: [ h('/4'), h('/src/opencode'), h('/src/infra'), h('/src/sync') ],
    dataDir: '/d', authPath: '/a' },
  { name: 'dedupe builtin wins and earlier extra wins', workingDir: '/w', home, exists: all,
    added: [ '~/src/opencode', { path: '~/src/opencode', ro: 0, value: 0 },
             '~/src/sync', { path: '~/src/sync/', ro: 1, value: 0 },
             '/abs/plain/' ],
    selected: null, dataDir: '/d', authPath: '/a' },
  { name: 'tilde home and trailing slashes', workingDir: '/w/', home, exists: all,
    added: [ '~', '~/tilde-dir/', '/abs/other/' ],
    selected: [ h('/tilde-dir'), h('/abs/other') ],
    dataDir: '/d', authPath: '/a' },
  { name: 'missing paths skipped', workingDir: '/w', home,
    exists: p => p.includes('missing') ? 0 : 1,
    added: [ '~/missing', { path: '~/src/sync' } ], selected: null,
    dataDir: '/d', authPath: '/a' },
  { name: 'workingDir excluded from builtin and extras', workingDir: h('/src/trich'), home, exists: all,
    added: [ '~/src/trich', { path: '~/src/trich/', ro: 1 } ],
    selected: [ h('/src/trich') ], dataDir: '/d', authPath: '/a' },
  { name: 'workingDir equals extra sync', workingDir: h('/src/sync'), home, exists: all,
    added: [ '~/src/sync', '~/4' ],
    selected: [ h('/src/sync'), h('/4') ], dataDir: '/d', authPath: '/a' },
  { name: 'invalid extra entries ignored like oracle', workingDir: '/w', home, exists: all,
    added: [ null, 123, { path: 5 }, { path: '~/src/sync', ro: 1, value: 0 } ],
    selected: null, dataDir: '/d', authPath: '/a' },
  { name: 'config agents gitignore present', workingDir: '/w', home, exists: all,
    added: [ '~/src/sync' ], selected: null,
    dataDir: '/d', authPath: '/a', worktreeDir: '/wt' },
  { name: 'config agents gitignore absent', workingDir: '/w', home,
    exists: p => (p == h('/.config/opencode/opencode.json')
                  || p == '/w/agents' || p == h('/.gitignore')) ? 0 : 1,
    added: [ '~/src/sync' ], selected: null,
    dataDir: '/d', authPath: '/a', worktreeDir: '/wt' },
  { name: 'worktreeDir set', workingDir: '/w', home, exists: all,
    added: [], selected: [], dataDir: '/d', authPath: '/a', worktreeDir: '/wt' },
  { name: 'worktreeDir empty', workingDir: '/w', home, exists: all,
    added: [], selected: [], dataDir: '/d', authPath: '/a', worktreeDir: '' },
]

equal(ours.containerHome(), oracle.containerHome())
equal(ours.containerAuthPath(), oracle.containerAuthPath())
equal(ours.worktreeRoot('/h/', 'run-1'), oracle.worktreeRoot('/h', 'run-1'))
equal(ours.worktreeRoot('/h', 'run-1'), oracle.worktreeRoot('/h', 'run-1'))

const builtins = ours.builtin(home)
equal(builtins.length, 13)
equal(builtins.filter(m => m.ro == 0 && m.value == 1).length, 8)
equal(builtins.filter(m => m.ro == 1 && m.value == 1).length, 5)

let comparisons = 0
for (const fx of fixtures) {
  const expBuiltin = oracle.candidateList(fx.workingDir, fx.home, fx.exists, fx.added)
  const gotBuiltin = ours.candidateList(fx.workingDir, fx.home, fx.exists, fx.added)
  deepStrictEqual(gotBuiltin, expBuiltin, fx.name + ': candidateList')
  comparisons += 1

  for (const selected of [ fx.selected, null, [] ]) {
    const expCand = oracle.candidateList(fx.workingDir, fx.home, fx.exists, fx.added)
    const gotCand = ours.candidateList(fx.workingDir, fx.home, fx.exists, fx.added)
    deepStrictEqual(gotCand, expCand, fx.name + ': candidateList selected-state')
    equal(JSON.stringify(ours.defaultSelection(gotCand)),
          JSON.stringify(expCand.filter(c => c.value == null || c.value).map(c => c.path)),
          fx.name + ': defaultSelection')
    comparisons += 1

    const expRefs = oracle.references(selected, fx.workingDir, fx.home, fx.exists, fx.added)
    const gotRefs = ours.references(selected, fx.workingDir, fx.home, fx.exists, fx.added)
    deepStrictEqual(gotRefs, expRefs, fx.name + ': references')
    equal(JSON.stringify(gotRefs), JSON.stringify(expRefs), fx.name + ': references key order')
    comparisons += 1

    const expArgs = oracle.argList(fx.workingDir, fx.dataDir, fx.authPath, selected,
                                   fx.home, fx.exists, fx.worktreeDir, fx.added)
    const gotArgs = ours.argList(fx.workingDir, fx.dataDir, fx.authPath, selected,
                                 fx.home, fx.exists, fx.worktreeDir, fx.added)
    deepStrictEqual(gotArgs, expArgs, fx.name + ': argList')
    equal(JSON.stringify(gotArgs), JSON.stringify(expArgs), fx.name + ': argList order')
    comparisons += 1

    const mounts = ours.mountList(fx.workingDir, fx.dataDir, fx.authPath, selected,
                                  fx.home, fx.exists, fx.worktreeDir, fx.added)
    deepStrictEqual(mounts.flatMap(m => [ '-v', m.arg ]), expArgs,
                    fx.name + ': mountList args')
    for (const m of mounts) {
      ok(m.ro == 0 || m.ro == 1, fx.name + ': mount ro is 0/1')
      ok(typeof m.src == 'string' && m.src.length > 0, fx.name + ': mount src')
      ok(typeof m.dest == 'string' && m.dest.length > 0, fx.name + ': mount dest')
      equal(m.arg, m.src + ':' + m.dest + (m.ro ? ':ro' : ''), fx.name + ': mount arg')
    }
    comparisons += 1
  }
}

// Direct extractor checks: only a literal array, never executes code.
const initText = `
import * as Opt from '../../js/opt.mjs'
// Opt.set('code.mounts.extra', [ '~/comment-decoy' ])
const decoy = "Opt.set('code.mounts.extra', [ '~/string-decoy' ])"
process.exit(97)
Opt.set('code.mounts.extra', [ '~/src/sync', { path: '~/4', value: 0, ro: 1 } ])
`
deepStrictEqual(ours.extractInitExtras(initText),
                [ '~/src/sync', { path: '~/4', value: 0, ro: 1 } ])
deepStrictEqual(ours.extractInitExtras("Opt.set('some.other', [ '~/x' ])"), [])
deepStrictEqual(ours.extractInitExtras("Opt.declare('code.mounts.extra', 'array', [ '~/declared' ])"),
                [ '~/declared' ])
deepStrictEqual(ours.extractInitExtras(`
export
function init
()
{
  Opt.set('ruler.col', 80)
  Opt.set('code.mounts.extra', [ '~/src/sync' ])
}
`), [ '~/src/sync' ])
for (const [ name, src ] of [
  [ 'if false', "if (false) Opt.set('code.mounts.extra', [ '~/if-false' ])" ],
  [ 'if block', "if (flag) { Opt.set('code.mounts.extra', [ '~/if-block' ]) }" ],
  [ 'if else', "if (flag) { Opt.set('code.mounts.extra', [ '~/if-a' ]) } else { Opt.set('code.mounts.extra', [ '~/if-b' ]) }" ],
  [ 'ternary', "const v = flag ? Opt.set('code.mounts.extra', [ '~/ternary' ]) : null" ],
  [ 'never called', "function never() { Opt.set('code.mounts.extra', [ '~/never' ]) }" ],
  [ 'arrow', "const f = () => { Opt.set('code.mounts.extra', [ '~/arrow' ]) }" ],
  [ 'nested block', "{ Opt.set('code.mounts.extra', [ '~/block' ]) }" ],
  [ 'loop', "for (let i = 0; i < 1; i++) Opt.set('code.mounts.extra', [ '~/loop' ])" ],
  [ 'try catch', "try { Opt.set('code.mounts.extra', [ '~/try' ]) } catch {}" ],
  [ 'exported init conditional', "export function init() { if (false) Opt.set('code.mounts.extra', [ '~/fn-if' ]) }" ],
  [ 'exported init early return', "export function init() { if (flag) return; Opt.set('code.mounts.extra', [ '~/early' ]) }" ],
  [ 'exported init throw', "export function init() { throw new Error('x'); Opt.set('code.mounts.extra', [ '~/throw' ]) }" ],
  [ 'module throw', "throw new Error('x')\nOpt.set('code.mounts.extra', [ '~/module-throw' ])" ],
  [ 'conflicting', "Opt.set('code.mounts.extra', [ '~/c1' ])\nOpt.set('code.mounts.extra', [ '~/c2' ])" ],
]) {
  deepStrictEqual(ours.extractInitExtras(src), [], 'ignored init assignment: ' + name)
  const detail = ours.extractInitExtrasDetailed(src)

  ok(detail.extras.length == 0, name + ': extras empty')
  ok(detail.warnings.length > 0, name + ': warning emitted')
}
deepStrictEqual(ours.extractInitExtras(
  "Opt.set('code.mounts.extra', [ '~/same' ])\nOpt.set('code.mounts.extra', [ '~/same' ])"),
  [ '~/same' ])
let threw = false
try {
  ours.extractInitExtras("Opt.set('code.mounts.extra', makeList())")
}
catch {
  threw = true
}
ok(threw, 'non-literal init assignment must throw')
comparisons += 4

console.log('parity ok (' + fixtures.length + ' fixtures, ' + comparisons + ' comparisons)')
EOF

env ORACLE="$ORACLE" ORACLE_FIXTURE="$ORACLE_FIXTURE" ORACLE_HELPER="$ORACLE_HELPER" ORACLE_MODE="$ORACLE_MODE" \
  FX="$FX" H="$H" W="$W" D="$D" A="$A" WT="$WT" H2="$H2" W2="$W2" ROOT="$ROOT" ELECTRON_ROOT="$ELECTRON_ROOT" TMP="$TMP" OUT="$OUT" \
  node "$TMP/parity.mjs" "$MJS" > "$OUT/parity.txt" 2> "$OUT/parity.err" || {
  cat "$OUT/parity.err" >&2 || true
  fail "oracle parity"
}
cat "$OUT/parity.txt"
if [ "$ORACLE_MODE" = frozen ]; then
  pass "frozen oracle parity (candidateList/references/argList/mountList/order)"
else
  pass "legacy Electron oracle parity (candidateList/references/argList/mountList/order)"
fi

# Helper: run a CLI command that must exit 2 with empty stdout and a message.
ERROR_COUNT=0
expect_exit2() {
  name=$1
  shift
  set +e
  "$@" > "$OUT/err-$name.out" 2> "$OUT/err-$name.err"
  code=$?
  set -e
  [ "$code" -eq 2 ] || fail "$name exit $code (want 2)"
  [ -s "$OUT/err-$name.err" ] || fail "$name wrote no stderr"
  [ ! -s "$OUT/err-$name.out" ] || fail "$name wrote stdout on error"
  if grep -qF "$SENTINEL" "$OUT/err-$name.err"; then
    fail "$name leaked sentinel to stderr"
  fi
  ERROR_COUNT=$((ERROR_COUNT + 1))
}

# CLI candidates: --extra-file, trailing slashes, JSON + human, determinism.
"$CLI" candidates --work "$W/" --home "$H/" --extra-file "$FX/extras.json" --json \
  > "$OUT/cand.json" 2> "$OUT/cand.err"
[ ! -s "$OUT/cand.err" ] || fail "candidates wrote stderr"
"$CLI" candidates --work "$W/" --home "$H/" --extra-file "$FX/extras.json" --json \
  > "$OUT/cand2.json"
cmp -s "$OUT/cand.json" "$OUT/cand2.json" || fail "candidates JSON not deterministic"
"$CLI" candidates --work "$W/" --home "$H/" --extra-file "$FX/extras.json" \
  > "$OUT/cand.human"
grep -q 'candidate ' "$OUT/cand.human" || fail "candidates human missing lines"
grep -q 'default ' "$OUT/cand.human" || fail "candidates human missing default"
if grep -qF "$W" "$OUT/cand.human"; then
  fail "workingDir appeared as candidate in human output"
fi
pass "candidates CLI JSON/human deterministic"

# CLI env extras and explicit-flag precedence.
TRICH_MOUNTS_EXTRA='[{"path":"~/src/sync","value":0},{"path":"~/src/infra","ro":1}]' \
  "$CLI" candidates --work "$W" --home "$H" --json > "$OUT/cand-env.json"
TRICH_MOUNTS_EXTRA='not-json' \
  "$CLI" candidates --work "$W" --home "$H" --extra-json '[]' --json \
  > "$OUT/cand-env-ignored.json"
set +e
TRICH_MOUNTS_EXTRA='not-json' "$CLI" candidates --work "$W" --home "$H" --json \
  > "$OUT/env-bad.out" 2> "$OUT/env-bad.err"
env_bad_code=$?
set -e
[ "$env_bad_code" -eq 2 ] || fail "invalid TRICH_MOUNTS_EXTRA exit $env_bad_code (want 2)"
pass "extras from env and explicit flag precedence"

# CLI init.mjs literal extractor.
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init.mjs" --json \
  > "$OUT/cand-init.json"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-declare.mjs" --json \
  > "$OUT/cand-init-declare.json"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-empty.mjs" --json \
  > "$OUT/cand-init-empty.json"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-tricky.mjs" --json \
  > "$OUT/cand-init-tricky.json"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-fn.mjs" --json \
  > "$OUT/cand-init-fn.json" 2> "$OUT/cand-init-fn.err"
[ ! -s "$OUT/cand-init-fn.err" ] || fail "valid init function wrote stderr"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-conditional.mjs" --json \
  > "$OUT/cand-init-conditional.json" 2> "$OUT/cand-init-conditional.err"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-fn-conditional.mjs" --json \
  > "$OUT/cand-init-fn-conditional.json" 2> "$OUT/cand-init-fn-conditional.err"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-early.mjs" --json \
  > "$OUT/cand-init-early.json" 2> "$OUT/cand-init-early.err"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-ternary.mjs" --json \
  > "$OUT/cand-init-ternary.json" 2> "$OUT/cand-init-ternary.err"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-never.mjs" --json \
  > "$OUT/cand-init-never.json" 2> "$OUT/cand-init-never.err"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-dead.mjs" --json \
  > "$OUT/cand-init-dead.json" 2> "$OUT/cand-init-dead.err"
"$CLI" candidates --work "$W" --home "$H" --extra-init "$FX/init-conflict.mjs" --json \
  > "$OUT/cand-init-conflict.json" 2> "$OUT/cand-init-conflict.err"
grep -q 'ignored' "$OUT/cand-init-conditional.err" || fail "conditional init warning missing"
grep -q 'conflicting' "$OUT/cand-init-conflict.err" || fail "conflicting init warning missing"
pass "init.mjs literal array extraction (Opt.set/Opt.declare, no execution)"

# CLI references: default, inline selected JSON, selected file, determinism.
SEL_INLINE=$(printf '["%s/4","%s/src/opencode","%s/src/infra"]' "$H" "$H" "$H")
"$CLI" references --work "$W" --home "$H" --extra-file "$FX/extras.json" --json \
  > "$OUT/refs-default.json" 2> "$OUT/refs-default.err"
[ ! -s "$OUT/refs-default.err" ] || fail "references wrote stderr"
"$CLI" references --work "$W" --home "$H" --extra-file "$FX/extras.json" --json \
  > "$OUT/refs-default2.json"
cmp -s "$OUT/refs-default.json" "$OUT/refs-default2.json" \
  || fail "references JSON not deterministic"
"$CLI" references --work "$W" --home "$H" --extra-file "$FX/extras.json" \
  --selected "$SEL_INLINE" --json > "$OUT/refs-inline.json"
"$CLI" references --work "$W" --home "$H" --extra-file "$FX/extras.json" \
  --selected "$FX/selected.json" --json > "$OUT/refs-file.json"
"$CLI" references --work "$W" --home "$H" --extra-file "$FX/extras.json" \
  > "$OUT/refs.human"
grep -q 'reference ' "$OUT/refs.human" || fail "references human missing lines"
pass "references CLI selected JSON/file/default"

# CLI mounts/args: structured mounts, exact -v args, determinism, human.
"$CLI" mounts --work "$W" --home "$H" --data-dir "$D" --auth-path "$A" \
  --worktree-dir "$WT" --extra-file "$FX/extras.json" \
  --selected "$SEL_INLINE" --json > "$OUT/mounts.json" 2> "$OUT/mounts.err"
[ ! -s "$OUT/mounts.err" ] || fail "mounts wrote stderr"
"$CLI" mounts --work "$W" --home "$H" --data-dir "$D" --auth-path "$A" \
  --worktree-dir "$WT" --extra-file "$FX/extras.json" \
  --selected "$SEL_INLINE" --json > "$OUT/mounts2.json"
cmp -s "$OUT/mounts.json" "$OUT/mounts2.json" || fail "mounts JSON not deterministic"
"$CLI" mounts --work "$W" --home "$H" --data-dir "$D" --auth-path "$A" \
  --worktree-dir "$WT" --extra-file "$FX/extras.json" \
  --selected "$SEL_INLINE" > "$OUT/mounts.human"
"$CLI" args --work "$W" --home "$H" --data-dir "$D" --auth-path "$A" \
  --worktree-dir "$WT" --extra-file "$FX/extras.json" \
  --selected "$SEL_INLINE" --json > "$OUT/args.json"
"$CLI" args --work "$W" --home "$H" --data-dir "$D" --auth-path "$A" \
  --worktree-dir "$WT" --extra-file "$FX/extras.json" \
  --selected "$SEL_INLINE" > "$OUT/args.human"
"$CLI" mounts --work "$W" --home "$H" --data-dir "$D" --auth-path "$A" \
  --worktree-dir "$WT" --extra-file "$FX/extras.json" \
  --selected '[]' --json > "$OUT/mounts-empty.json"
"$CLI" mounts --work "$W2" --home "$H2" --data-dir "$D" --auth-path "$A" --json \
  > "$OUT/mounts-h2.json"
"$CLI" mounts --work "$W" --home "$H" --auth-path "$A" --json \
  > "$OUT/mounts-defaultdata.json"
"$CLI" mounts --work "$W" --home "$H" --json > "$OUT/mounts-defaults.json"
pass "mounts/args CLI JSON/human deterministic"

# CLI errors and path safety.
expect_exit2 missing-work "$CLI" candidates --home "$H"
expect_exit2 missing-work-value "$CLI" candidates --work
expect_exit2 unknown-command "$CLI" bogus --work "$W"
expect_exit2 unknown-option "$CLI" candidates --bogus
expect_exit2 relative-work "$CLI" candidates --work relative --home "$H"
expect_exit2 relative-home "$CLI" candidates --work "$W" --home relative
expect_exit2 root-work "$CLI" candidates --work / --home "$H"
expect_exit2 colon-work "$CLI" candidates --work "$FX/a:b" --home "$H"
expect_exit2 newline-work "$CLI" candidates --work "$FX/a"$'\n'"b" --home "$H"
expect_exit2 relative-extra-json "$CLI" candidates --work "$W" --home "$H" \
  --extra-json '[{"path":"relative/extra"}]'
expect_exit2 colon-extra-json "$CLI" candidates --work "$W" --home "$H" \
  --extra-json '[{"path":"/tmp/a:b"}]'
expect_exit2 bad-extra-json "$CLI" candidates --work "$W" --home "$H" \
  --extra-json "[$SENTINEL"
expect_exit2 extra-json-not-array "$CLI" candidates --work "$W" --home "$H" \
  --extra-json '{"path":"~/src/sync"}'
expect_exit2 bad-extra-entry "$CLI" candidates --work "$W" --home "$H" \
  --extra-json '[123]'
expect_exit2 missing-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/nope.json"
expect_exit2 dir-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX"
expect_exit2 nonliteral-init "$CLI" candidates --work "$W" --home "$H" \
  --extra-init "$FX/init-nonliteral.mjs"
expect_exit2 missing-init "$CLI" candidates --work "$W" --home "$H" \
  --extra-init "$FX/nope.mjs"
expect_exit2 bad-selected-json "$CLI" references --work "$W" --home "$H" \
  --selected "[$SENTINEL"
expect_exit2 selected-not-array "$CLI" references --work "$W" --home "$H" \
  --selected "$FX/selected-object.json"
expect_exit2 selected-non-string "$CLI" references --work "$W" --home "$H" \
  --selected '[123]'
expect_exit2 selected-relative "$CLI" references --work "$W" --home "$H" \
  --selected '["relative/path"]'
expect_exit2 selected-missing-file "$CLI" references --work "$W" --home "$H" \
  --selected "$FX/nope-sel.json"
expect_exit2 auth-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --auth-path "$A" --extra-file "$A"
expect_exit2 auth-extra-init "$CLI" candidates --work "$W" --home "$H" \
  --auth-path "$A" --extra-init "$A"
expect_exit2 auth-selected-file "$CLI" references --work "$W" --home "$H" \
  --auth-path "$A" --selected "$A"
expect_exit2 relative-data-dir "$CLI" mounts --work "$W" --home "$H" \
  --data-dir relative/data
expect_exit2 relative-auth-path "$CLI" mounts --work "$W" --home "$H" \
  --data-dir "$D" --auth-path relative/auth
expect_exit2 relative-worktree-dir "$CLI" mounts --work "$W" --home "$H" \
  --data-dir "$D" --auth-path "$A" --worktree-dir relative/wt
expect_exit2 missing-selected-value "$CLI" references --work "$W" --home "$H" \
  --selected
expect_exit2 symlink-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/extras-symlink.json"
expect_exit2 symlink-auth-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --auth-path "$A" --extra-file "$FX/auth-symlink.json"
expect_exit2 hardlink-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/hardlink-input.json"
expect_exit2 auth-hardlink-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --auth-path "$A" --extra-file "$FX/auth-hardlink.json"
expect_exit2 unsafe-mode-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/unsafe-mode.json"
expect_exit2 oversized-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/oversized.json"
expect_exit2 binary-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/binary.json"
expect_exit2 invalid-utf8-extra-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/invalid-utf8.json"
expect_exit2 bad-json-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-file "$FX/bad-json-file.json"
expect_exit2 symlink-selected-file "$CLI" references --work "$W" --home "$H" \
  --selected "$FX/extras-symlink.json"
expect_exit2 symlink-init-file "$CLI" candidates --work "$W" --home "$H" \
  --extra-init "$FX/extras-symlink.json"

grep -q 'literal' "$OUT/err-nonliteral-init.err" || fail "nonliteral init message not actionable"
grep -q ':' "$OUT/err-colon-work.err" || fail "colon path message not actionable"
grep -q 'absolute' "$OUT/err-relative-work.err" || fail "relative path message not actionable"
grep -q 'auth path' "$OUT/err-auth-extra-file.err" || fail "auth guard message missing"
grep -q 'symlink' "$OUT/err-symlink-extra-file.err" || fail "symlink refusal message missing"
grep -q 'hardlink' "$OUT/err-hardlink-extra-file.err" || fail "hardlink refusal message missing"
grep -q 'auth path' "$OUT/err-auth-hardlink-extra-file.err" || fail "auth hardlink message missing"
grep -q 'mode' "$OUT/err-unsafe-mode-extra-file.err" || fail "unsafe mode message missing"
grep -q 'too large' "$OUT/err-oversized-extra-file.err" || fail "oversize message missing"
grep -q 'binary' "$OUT/err-binary-extra-file.err" || fail "binary refusal message missing"
grep -q 'UTF-8' "$OUT/err-invalid-utf8-extra-file.err" || fail "utf8 refusal message missing"
pass "CLI errors/path safety exit 2 ($ERROR_COUNT cases)"

# Validate CLI outputs against the frozen oracle and fixture expectations.
cat > "$TMP/verify-cli.mjs" <<'EOF'
import Assert from 'node:assert/strict'
import Fs from 'node:fs'
import Path from 'node:path'
import { pathToFileURL } from 'node:url'

const env = process.env
const { deepStrictEqual, equal, ok } = Assert
const { loadOracle } = await import(pathToFileURL(env.ORACLE_HELPER).href)
const oracle = await loadOracle({
  mode: env.ORACLE_MODE,
  legacyPath: env.ORACLE,
  fixturePath: env.ORACLE_FIXTURE,
  tokens: undefined,
  env,
})
const exists = Fs.existsSync
const H = env.H, W = env.W, D = env.D, A = env.A, WT = env.WT
const H2 = env.H2, W2 = env.W2, OUT = env.OUT
const read = name => Fs.readFileSync(Path.join(OUT, name), 'utf8')
const readJson = name => JSON.parse(read(name))
const extras = JSON.parse(Fs.readFileSync(Path.join(env.FX, 'extras.json'), 'utf8'))
const selInline = [ H + '/4', H + '/src/opencode', H + '/src/infra' ]

function checkNoSentinel(name) {
  const raw = read(name)

  if (raw.includes(env.SENTINEL))
    throw new Error('sentinel leaked in ' + name)
}

checkNoSentinel('cand.json')
checkNoSentinel('cand.human')
checkNoSentinel('cand-init.json')
checkNoSentinel('refs-default.json')
checkNoSentinel('refs-inline.json')
checkNoSentinel('refs-file.json')
checkNoSentinel('mounts.json')
checkNoSentinel('mounts.human')
checkNoSentinel('args.json')
checkNoSentinel('args.human')

// candidates
const cand = readJson('cand.json')

equal(cand.schema, 'trich-mounts/v1')
equal(cand.command, 'candidates')
equal(cand.home, H)
equal(cand.workingDir, W)
deepStrictEqual(cand.candidates, oracle.candidateList(W, H, exists, extras))
deepStrictEqual(cand.defaultSelection,
                cand.candidates.filter(c => c.value == null || c.value).map(c => c.path))
ok(cand.candidates.some(c => c.path == H + '/4' && c.value == 0 && c.label == '~/4'), 'extra value0')
ok(cand.candidates.some(c => c.path == H + '/src/infra' && c.ro == 1 && c.value == 0), 'extra ro/value0')
ok(cand.candidates.some(c => c.path == H + '/src/opencode' && c.ro == 1 && c.value == 1), 'builtin ro')
ok(cand.candidates.every(c => c.path != W), 'workingDir excluded from candidates')
ok(cand.candidates.every(c => c.path != H + '/src/uoc'), 'missing builtin excluded')
ok(cand.defaultSelection.includes(H + '/src/sync'), 'default includes value1')
ok(cand.defaultSelection.includes(H + '/4') == false, 'default excludes value0')

const candEnv = readJson('cand-env.json')
const envExtras = [ { path: '~/src/sync', value: 0 }, { path: '~/src/infra', ro: 1 } ]

deepStrictEqual(candEnv.candidates, oracle.candidateList(W, H, exists, envExtras))
ok(candEnv.candidates.some(c => c.path == H + '/src/sync' && c.value == 0), 'env sync value0')
ok(candEnv.candidates.some(c => c.path == H + '/src/infra' && c.ro == 1 && c.value == 1), 'env infra')

const candEnvIgnored = readJson('cand-env-ignored.json')

deepStrictEqual(candEnvIgnored.candidates, oracle.candidateList(W, H, exists, []))
ok(candEnvIgnored.candidates.some(c => c.path == H + '/src/sync') == false, 'explicit flag ignores env')

// init.mjs extractor
const initExtras = [ '~/src/sync',
                     { path: '~/4', value: 0 },
                     { path: '~/src/infra', value: 0, ro: 1 },
                     { path: '~/src/opencode', ro: 0, value: 0 },
                     { path: '~/missing-extra' } ]

const candInit = readJson('cand-init.json')

deepStrictEqual(candInit.candidates, oracle.candidateList(W, H, exists, initExtras))
ok(candInit.candidates.some(c => c.path == H + '/src/opencode' && c.ro == 1 && c.value == 1),
   'builtin wins dedupe over init extra')
ok(candInit.candidates.some(c => c.path == H + '/src/infra' && c.ro == 1 && c.value == 0),
   'init extra flags')
ok(candInit.candidates.some(c => c.path == H + '/missing-extra') == false,
   'missing init extra skipped')

const candDeclare = readJson('cand-init-declare.json')

deepStrictEqual(candDeclare.candidates,
                oracle.candidateList(W, H, exists,
                                     [ '~/src/sync', { path: '~/src/infra', ro: 1, value: 0 } ]))

const candInitEmpty = readJson('cand-init-empty.json')

deepStrictEqual(candInitEmpty.candidates, oracle.candidateList(W, H, exists, []))

const candInitTricky = readJson('cand-init-tricky.json')

deepStrictEqual(candInitTricky.candidates,
                oracle.candidateList(W, H, exists, [ '~/src/sync' ]))
ok(candInitTricky.candidates.some(c => c.path.endsWith('-decoy')) == false,
   'init decoys ignored')

const candInitFn = readJson('cand-init-fn.json')

deepStrictEqual(candInitFn.candidates,
                oracle.candidateList(W, H, exists, [ '~/src/fn-extra' ]))
ok(candInitFn.candidates.some(c => c.path == H + '/src/fn-extra'), 'exported init function extra')

for (const name of [ 'conditional', 'fn-conditional', 'early', 'ternary', 'never', 'dead', 'conflict' ]) {
  const out = readJson('cand-init-' + name + '.json')

  deepStrictEqual(out.candidates, oracle.candidateList(W, H, exists, []),
                  'unsafe/ignored init fixture must have no extras: ' + name)
  ok(out.candidates.every(c => c.path.includes('decoy') == false), name + ': no decoy candidate')
  ok(read('cand-init-' + name + '.err').includes('ignored'), name + ': warning emitted')
}
ok(read('cand-init-conflict.err').includes('conflicting'), 'conflict warning names conflict')

// references
const refsDefault = readJson('refs-default.json')

equal(refsDefault.command, 'references')
equal(refsDefault.selected, null)
deepStrictEqual(refsDefault.references,
                oracle.references(null, W, H, exists, extras))
equal(JSON.stringify(refsDefault.references),
      JSON.stringify(oracle.references(null, W, H, exists, extras)))
ok(refsDefault.references['src-sync'].description.startsWith('Writable'), 'default sync ref')
ok(refsDefault.references['src-opencode'].description.startsWith('Read-only'), 'builtin ro ref')
ok(refsDefault.references['src-trich'] == undefined, 'workingDir excluded from refs')
ok(refsDefault.references['src-infra'] == undefined, 'value0 entry skipped by default')
ok(refsDefault.references['4'] == undefined, 'value0 4 skipped by default')

const refsInline = readJson('refs-inline.json')

deepStrictEqual(refsInline.selected, selInline)
deepStrictEqual(refsInline.references,
                oracle.references(selInline, W, H, exists, extras))
ok(refsInline.references['4'].path == H + '/4', 'selected value0 4 ref')
ok(refsInline.references['src-infra'].description.startsWith('Read-only'),
   'selected ro value0 ref')
ok(refsInline.references['src-opencode'].description.startsWith('Read-only'),
   'selected builtin ro ref')
ok(refsInline.references['src-sync'] == undefined, 'unselected ref omitted')

const refsFile = readJson('refs-file.json')
const selFile = [ H + '/src/sync', H + '/4' ]

deepStrictEqual(refsFile.selected, selFile)
deepStrictEqual(refsFile.references,
                oracle.references(selFile, W, H, exists, extras))
ok(refsFile.references['src-sync'] != null && refsFile.references['4'] != null,
   'selected file refs')

// mounts
const mounts = readJson('mounts.json')
const expArgs = oracle.argList(W, D, A, selInline, H, exists, WT, extras)

equal(mounts.schema, 'trich-mounts/v1')
equal(mounts.command, 'mounts')
equal(mounts.home, H)
equal(mounts.workingDir, W)
equal(mounts.dataDir, D)
equal(mounts.authPath, A)
equal(mounts.worktreeDir, WT)
deepStrictEqual(mounts.selected, selInline)
deepStrictEqual(mounts.args, expArgs)
equal(JSON.stringify(mounts.args), JSON.stringify(expArgs))
equal(mounts.mounts.length * 2, mounts.args.length)
deepStrictEqual(mounts.mounts.flatMap(m => [ '-v', m.arg ]), mounts.args)
for (const m of mounts.mounts) {
  ok(m.ro == 0 || m.ro == 1, 'structured mount ro')
  equal(m.arg, m.src + ':' + m.dest + (m.ro ? ':ro' : ''), 'structured mount arg')
}
deepStrictEqual(mounts.mounts[0], { src: W, dest: W, ro: 0, arg: W + ':' + W })
ok(mounts.mounts.filter(m => m.src == W && m.dest == W).length == 1,
   'workingDir mounted once')
ok(mounts.mounts.some(m => m.src == D
                           && m.dest == '/home/matt/.local/share/opencode'
                           && m.ro == 0), 'private dataDir mount')
ok(mounts.mounts.some(m => m.src == A
                           && m.dest == '/home/matt/.local/share/opencode/auth.json'
                           && m.ro == 1), 'auth path mount ro')
ok(mounts.mounts.some(m => m.src == H + '/.gitignore'
                           && m.dest == '/home/matt/.gitignore'
                           && m.ro == 1), 'gitignore mount ro')
ok(mounts.mounts.some(m => m.src == WT && m.dest == WT && m.ro == 0),
   'worktreeDir rw same path')
ok(mounts.mounts.some(m => m.src == H + '/.config/opencode/opencode.json'
                           && m.dest == '/home/matt/.config/opencode/opencode.json'
                           && m.ro == 1), 'config mount ro')
ok(mounts.mounts.some(m => m.src == W + '/agents'
                           && m.dest == '/home/matt/.config/opencode/agent'
                           && m.ro == 1), 'agents mount ro')
const infNames = [ H + '/.gitignore', D, A, WT,
                   H + '/.config/opencode/opencode.json', W + '/agents' ].map(src => {
                     const m = mounts.mounts.find(x => x.src == src)

                     if (m == null)
                       throw new Error('missing infra mount ' + src)
                     return mounts.args.indexOf(m.arg)
                   })

for (let i = 1; i < infNames.length; i++)
  ok(infNames[ i - 1 ] < infNames[ i ], 'infra mount order')
ok(mounts.mounts.some(m => m.src == H + '/4' && m.dest == H + '/4' && m.ro == 0),
   'selected value0 4 mount')
ok(mounts.mounts.some(m => m.src == H + '/src/infra' && m.ro == 1), 'selected ro mount')
ok(mounts.mounts.some(m => m.src == H + '/src/opencode' && m.ro == 1), 'builtin ro mount')
ok(mounts.mounts.some(m => m.src == H + '/src/sync') == false, 'unselected sync omitted')
ok(mounts.mounts.some(m => m.src == H + '/src/review') == false, 'unselected builtin omitted')

const argsCmd = readJson('args.json')

equal(argsCmd.command, 'args')
deepStrictEqual(argsCmd.args, mounts.args)
deepStrictEqual(argsCmd.mounts, mounts.mounts)
equal(read('args.human'), mounts.args.map(a => a + '\n').join(''))
ok(read('mounts.human').includes('mount ' + W + ' -> ' + W + ' ro=0'),
   'mounts human workspace line')
ok(read('mounts.human').includes('-> /home/matt/.local/share/opencode/auth.json ro=1'),
   'mounts human auth line')

const empty = readJson('mounts-empty.json')

deepStrictEqual(empty.args,
                oracle.argList(W, D, A, [], H, exists, WT, extras))
ok(empty.mounts.some(m => m.src == H + '/src/opencode') == false,
   'empty explicit selection has no extras')

const h2 = readJson('mounts-h2.json')
const h2Args = oracle.argList(W2, D, A, null, H2, exists, undefined, [])

deepStrictEqual(h2.args, h2Args)
ok(h2.mounts.some(m => m.src == H2 + '/.config/opencode/opencode.json') == false,
   'missing config omitted')
ok(h2.mounts.some(m => m.src == W2 + '/agents') == false, 'missing agents omitted')
ok(h2.mounts.some(m => m.src == H2 + '/.gitignore' && m.dest == '/home/matt/.gitignore'
                         && m.ro == 1), 'gitignore matches unconditional oracle mount')

let version
try {
  version = JSON.parse(Fs.readFileSync(
    Path.join(env.ELECTRON_ROOT, 'ext/code/lib/opencode/version.json'), 'utf8')).version
}
catch {
  version = JSON.parse(Fs.readFileSync(
    Path.join(env.ELECTRON_ROOT, 'ext/code/package.json'), 'utf8')).dependencies['@opencode/client']
}
ok(typeof version == 'string' && version.length > 0, 'resolved OpenCode version')
const defaultData = H + '/.local/state/trich/code-data-' + version + W
const defaultAuth = H + '/.local/share/opencode/auth.json'
const defaultDataOut = readJson('mounts-defaultdata.json')

equal(defaultDataOut.dataDir, defaultData)
deepStrictEqual(defaultDataOut.args,
                oracle.argList(W, defaultData, A, null, H, exists, undefined, []))

const defaultsOut = readJson('mounts-defaults.json')

equal(defaultsOut.dataDir, defaultData)
equal(defaultsOut.authPath, defaultAuth)
deepStrictEqual(defaultsOut.args,
                oracle.argList(W, defaultData, defaultAuth, null, H, exists, undefined, []))
ok(defaultsOut.mounts.some(m => m.src == defaultAuth
                                && m.dest == '/home/matt/.local/share/opencode/auth.json'
                                && m.ro == 1), 'default auth path mount')
console.log('cli validation ok')
EOF

env ORACLE="$ORACLE" ORACLE_FIXTURE="$ORACLE_FIXTURE" ORACLE_HELPER="$ORACLE_HELPER" ORACLE_MODE="$ORACLE_MODE" \
  FX="$FX" H="$H" W="$W" D="$D" A="$A" WT="$WT" H2="$H2" W2="$W2" \
  OUT="$OUT" ROOT="$ROOT" ELECTRON_ROOT="$ELECTRON_ROOT" SENTINEL="$SENTINEL" TMP="$TMP" \
  node "$TMP/verify-cli.mjs" > "$OUT/verify.txt" 2> "$OUT/verify.err" || {
    cat "$OUT/verify.err" >&2 || true
    fail "CLI output validation against oracle"
  }
cat "$OUT/verify.txt"
if [ "$ORACLE_MODE" = frozen ]; then
  pass "CLI outputs match frozen oracle and fixture expectations"
else
  pass "CLI outputs match legacy Electron oracle and fixture expectations"
fi

# Secret non-leak across every command output file.
for f in "$OUT"/*; do
  [ -f "$f" ] || continue
  if grep -qF "$SENTINEL" "$f"; then
    fail "sentinel leaked in $(basename "$f")"
  fi
done
pass "no secret/auth/config content emitted"

# Read-only verification of the whole fixture tree.
snapshot_fx > "$OUT/tree-after.txt"
if ! cmp -s "$OUT/tree-before.txt" "$OUT/tree-after.txt"; then
  diff -u "$OUT/tree-before.txt" "$OUT/tree-after.txt" >&2 || true
  fail "CLI modified fixture tree"
fi
grep -qF "$SENTINEL" "$A" || fail "auth fixture content changed"
grep -qF "$SENTINEL" "$H/.config/opencode/opencode.json" || fail "config fixture content changed"
pass "read-only fixture tree"

echo "check: ALL PASS"
