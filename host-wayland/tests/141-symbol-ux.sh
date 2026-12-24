#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 141. todo 068 symbol UX end-to-end under headless Weston: A-g d/goto
# definition candidate picker preview/split/history across gvmd+gvm-libs roots,
# workspace symbols prompt (typed filter -> async query, selection, activate,
# cancel, stale/timeout no-op) and find references bounded list jump/history
# (both commands unbound by default: A-g s/A-g r stay in the owner's A-g init
# namespace and shrug when unbound), cross-root editable open/save/restore,
# agent-cli semantic parity and read-only denial, clean/secret/token-free logs,
# PPM overlay checks.
SU_DIR="$TMP/symbol-ux"
SU_RUNTIME="$SU_DIR/runtime"
SU_RUNTIME2="$SU_DIR/runtime2"
SU_WORK="$SU_DIR/gvmd"
SU_LIBS="$SU_DIR/gvm-libs"
SU_CFG="$SU_DIR/profile-config.json"
SU_CFG_AG="$SU_DIR/profile-bindings.json"
SU_RESTORE="$SU_DIR/restore.json"
SU_SOCK="$SU_RUNTIME/context.sock"
SU_TOKEN="$SU_RUNTIME/token"
SU_STEPS="$SU_DIR/steps"
SU_QUERY_SECRET="SYMBOL_QUERY_SECRET_068"
SU_PROFILE_SECRET="SYMBOL_PROFILE_SECRET_068"
SU_SOURCE_SECRET="SYMBOL_SOURCE_SECRET_068"
mkdir -p "$SU_RUNTIME" "$SU_RUNTIME2" "$SU_DIR" "$SU_STEPS"
chmod 700 "$SU_RUNTIME" "$SU_RUNTIME2"
cp -R "$ROOT/logic-go/fixtures/symbols/gvmd-gvm-libs/gvmd" "$SU_WORK"
cp -R "$ROOT/logic-go/fixtures/symbols/gvmd-gvm-libs/gvm-libs" "$SU_LIBS"
# TAGS.mjs is git-ignored upstream; recreate the fixture tag file expected by
# the multi-root symbol scenario (matching expected-workspace-symbols.json).
cat >"$SU_WORK/TAGS.mjs" <<'TAGS'
export let tags = [
{"_type": "tag", "name": "foo", "path": "../gvm-libs/src/foo.c", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "foo", "path": "../gvm-libs/include/gvm/base/foo.h", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "dup_fn", "path": "src/local.c", "kind": "function", "line": 1, "col": 1},
{"_type": "tag", "name": "dup_fn", "path": "include/local_dup.h", "kind": "function", "line": 1, "col": 1},
{"_type": "tag", "name": "dup_fn", "path": "../gvm-libs/src/dup.c", "kind": "function", "line": 1, "col": 5},
{"_type": "tag", "name": "gvmd_callback", "path": "src/callback.c", "kind": "function", "line": 1, "col": 1},
{"_type": "tag", "name": "gvmd_callback", "path": "include/gvmd/callback.h", "kind": "function", "line": 1, "col": 1}
]
TAGS
cat >"$SU_LIBS/TAGS.mjs" <<'TAGS'
export let tags = [
{"_type": "tag", "name": "foo", "path": "src/foo.c", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "foo", "path": "include/gvm/base/foo.h", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "dup_fn", "path": "src/dup.c", "kind": "function", "line": 1, "col": 5}
]
TAGS
printf '// %s\nint untouched_secret(void) { return 0; }\n' "$SU_SOURCE_SECRET" \
  >"$SU_WORK/src/secret.c"
cat >"$SU_CFG" <<EOF
{"schema":"trich-init/v1","profile":"Symbols","options":{"auth.secret":"$SU_PROFILE_SECRET"},"commands":[],"bindings":[],"places":[],"roots":["$SU_LIBS"],"warnings":[]}
EOF
chmod 600 "$SU_CFG"
cat >"$SU_CFG_AG" <<EOF
{"schema":"trich-init/v1","profile":"SymbolsBindings","options":{"auth.secret":"$SU_PROFILE_SECRET"},"commands":[],"bindings":[{"key":"C-c w","command":"workspace symbols"},{"key":"C-c f","command":"find references"}],"places":[],"roots":["$SU_LIBS"],"warnings":[]}
EOF
chmod 600 "$SU_CFG_AG"

start_su_service() {
  name=$1
  runtime=$2
  log_prefix=$3
  extra=$4
  profile_args=""
  cid="ctx-symbol-ux-$name"
  if [ "$name" = "restored" ]; then
    cid="ctx-symbol-ux-main"
  fi
  if [ "$name" = "main" ] || [ "$name" = "restored" ]; then
    profile_args="--profile-config $SU_CFG"
  fi
  # shellcheck disable=SC2086
  XDG_CACHE_HOME="$SU_DIR/cache-$name" "$GO_WRAPPER" --service socket \
    --runtime-dir "$runtime" --work "$SU_WORK" $profile_args \
    --context-id "$cid" --role command --subscribe-queue 8 \
    --response-queue 64 --dir-watch-interval 0 --file-watch-interval 100 \
    $extra >"$SU_DIR/$log_prefix.out" 2>"$SU_DIR/$log_prefix.err" &
  SVC_PID=$!
  sock="$runtime/context.sock"
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: symbol-ux $name service exited early" >&2
      cat "$SU_DIR/$log_prefix.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$sock" ] || {
    echo "test: symbol-ux $name socket did not appear" >&2
    cat "$SU_DIR/$log_prefix.err" >&2 || true
    exit 1
  }
}

run_su_host() {
  name=$1
  script=$2
  steps=$3
  sock=$4
  token=$5
  profile=$6
  settle=$7
  mkdir -p "$steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    TRICH_HOST_TEST_STEP_SETTLE_MS="$settle" \
    timeout 60 "$BIN" --socket "$sock" --token-file "$token" --role edit \
    --work "$SU_WORK" --profile-config "$profile" --no-syntax \
    --exit-after-ready --script "$script" --ppm-step-dir "$steps" \
    --ppm "$SU_DIR/$name.ppm" --width 800 --height 400 \
    >"$SU_DIR/$name.out" 2>"$SU_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: symbol-ux host $name exited $rc" >&2
    cat "$SU_DIR/$name.out" "$SU_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$SU_DIR/$name.err" || {
    echo "test: symbol-ux host $name missing ready stage" >&2
    cat "$SU_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$SU_DIR/$name.out"; then
    echo "test: symbol-ux host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$SU_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---------- main multi-root host scenario ----------
SU_LIBS="$SU_LIBS" SU_WORK="$SU_WORK" node - "$SU_DIR/main.txt" <<'NODE'
const fs = require('fs')
const script = [
  'command list',
  'open-file ' + process.env.SU_WORK + '/src/main.c 4 3',
  'command run workspace symbols',
  'text foo',
  'workspace-symbol wait 5000',
  'workspace-symbol status',
  'symbols select 2',
  'workspace-symbol activate',
  'command run history back',
  'command run workspace symbols',
  'text dup_fn',
  'workspace-symbol wait 5000',
  'symbols select 3',
  'workspace-symbol activate',
  'command run history back',
  'command run goto definition',
  'text /* edited by symbol ux */',
  'save',
  'command run history back',
  'open-file ' + process.env.SU_WORK + '/src/main.c 5 3',
  'command run goto definition',
  'picker next',
  'picker select 3',
  'picker activate',
  'command run history back',
  'open-file ' + process.env.SU_WORK + '/src/main.c 5 3',
  'command run goto definition',
  'key Escape',
  'open-file ' + process.env.SU_WORK + '/src/main.c 4 3',
  'command run find references',
  'key Escape',
  'open-file ' + process.env.SU_WORK + '/src/main.c 4 3',
  'command run find references',
  'references wait 5000',
  'references status',
  'references activate',
  'references include-declaration on',
  'references run foo main.c',
  'references wait 5000',
  'references status',
  'references select 2',
  'references activate',
  'command run history back',
  'open-file ' + process.env.SU_WORK + '/src/main.c 4 3',
  'command run find references',
  'key Escape',
  'command run workspace symbols',
  'text foo',
  'workspace-symbol wait 5000',
  'symbols select 1',
  'workspace-symbol activate split',
  'pane close',
  'open-file ' + process.env.SU_LIBS + '/src/foo.c 1 1',
  'command run workspace symbols',
  'text SYMBOL_QUERY_SECRET_068',
  'workspace-symbol wait 5000',
  'workspace-symbol status',
  'workspace-symbol cancel',
  'open-file ' + process.env.SU_LIBS + '/src/foo.c 1 1',
  'describe-key open',
  'describe-key key A-g s',
  'describe-key open',
  'describe-key key A-g r',
  'describe-key open',
  'describe-key key A-g d',
  'describe-key open',
  'describe-key key A-g s',
  'describe-key open',
  'describe-key key A-g r',
  'key A-g',
  'key s',
  'key A-g',
  'key r',
  'describe-command view workspace symbols',
  'describe-command status',
  'describe-command view find references',
  'describe-command status',
  'describe-command close',
]
fs.writeFileSync(process.argv[2], script.join('\n') + '\n')
NODE

start_su_service main "$SU_RUNTIME" svc-main "--restore-file $SU_RESTORE"
SU_TOKEN_VALUE=$(cat "$SU_TOKEN")
run_su_host main "$SU_DIR/main.txt" "$SU_STEPS" "$SU_SOCK" "$SU_TOKEN" "$SU_CFG" 2

SU_DIR="$SU_DIR" SU_STEPS="$SU_STEPS" SU_WORK="$SU_WORK" SU_LIBS="$SU_LIBS" \
SU_TOKEN_VALUE="$SU_TOKEN_VALUE" SU_RESTORE="$SU_RESTORE" \
SU_QUERY_SECRET="$SU_QUERY_SECRET" SU_PROFILE_SECRET="$SU_PROFILE_SECRET" \
SU_SOURCE_SECRET="$SU_SOURCE_SECRET" node - <<'NODE'
const fs = require('fs')
const crypto = require('crypto')
const path = require('path')
const env = process.env
const dir = env.SU_DIR
const stepsDir = env.SU_STEPS
function fail(msg) { console.error('test: symbol-ux ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
const lines = fs.readFileSync(path.join(dir, 'main.out'), 'utf8').split('\n')
const steps = {}
let pending = { line: '', lines: [] }
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { ...pending, line, lines: [] }
      steps[Number(m[1])].lines = pending.lines.slice()
      pending = { line: '', lines: [] }
    }
  }
  pending.lines.push(line)
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function has(n, re, desc) {
  const list = step(n).lines
  if (!list.some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(n, re, desc) {
  const list = step(n).lines
  if (list.some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function hasIn(ns, re, desc) {
  for (const n of ns) {
    if (step(n).lines.some(l => re.test(l)))
      return
  }
  fail('steps ' + ns.join(',') + ' ' + desc + ' missing ' + re + ' in ' +
       JSON.stringify(ns.map(n => step(n).lines.slice(-6))))
}
function seq(n) {
  const m = step(n).line.match(/ seq=(\d+) /)
  return m ? Number(m[1]) : -1
}
function ppm(n) {
  const p = path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm')
  if (!fs.existsSync(p)) fail('missing PPM step ' + n + ' at ' + p)
  return crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex')
}
function stepOne(n, re, desc) {
  if (!re.test(step(n).line))
    fail('step ' + n + ' ' + desc + ' mismatch: ' + step(n).line)
}

// 1,61-65: commands/keys/describe-key registration (no collisions with Dir s etc).
// workspace symbols/find references stay registered but unbound by default so
// A-g s/A-g r remain free for the owner's own init bindings.
const lists = fs.readFileSync(path.join(dir, 'main.out'), 'utf8').split('\n')
  .filter(l => l.startsWith('info host_command_list '))
for (const [ name, key ] of [ [ 'workspace symbols', '' ],
  [ 'find references', '' ], [ 'goto definition', 'A-g d' ] ]) {
  check(lists.some(l => l.includes('name="' + name + '" key="' + key + '"')),
        'command list missing ' + name + ' key=' + key)
}
check(!lists.some(l => l.includes('key="A-g s"') || l.includes('key="A-g r"')),
      'command list must not register default A-g s/A-g r')
has(61, /^info describe_key key="A-g s" command="" desc="" .*found=0$/, 'describe-key A-g s unbound')
has(63, /^info describe_key key="A-g r" command="" desc="" .*found=0$/, 'describe-key A-g r unbound')
has(65, /^info describe_key key="A-g d" command="goto definition" .*found=1/, 'describe-key A-g d')
has(67, /^info describe_key key="A-g s" command="" desc="" .*found=0$/, 'describe-key A-g s unbound rerun')
has(69, /^info describe_key key="A-g r" command="" desc="" .*found=0$/, 'describe-key A-g r unbound rerun')
// 70-73: pending A-g prefix then s/r with no profile binding uses the normal
// unbound-key shrug path and never opens workspace symbols/references UI.
has(70, /^info pending_sequence action=show seq="A-g" context=service reason=prefix$/, 'pending A-g prefix show')
has(71, /^info host_key_empty seq="A-g s" source=key context=service .*reason=no_command$/, 'A-g s unbound shrug')
has(71, /^info host_shrug source=key seq="A-g s" context=service .*status=/, 'A-g s unbound shrug status')
none(71, /^info host_workspace_symbol action=open /, 'A-g s must not open workspace symbols')
none(71, /^info host_prompt active=1 kind=workspace-symbol/, 'A-g s must not open symbol prompt')
none(71, /^info window_(request|event) /, 'A-g s unbound no mutation')
has(72, /^info pending_sequence action=show seq="A-g" context=service reason=prefix$/, 'pending A-g prefix show 2')
has(73, /^info host_key_empty seq="A-g r" source=key context=service .*reason=no_command$/, 'A-g r unbound shrug')
has(73, /^info host_shrug source=key seq="A-g r" context=service .*status=/, 'A-g r unbound shrug status')
none(73, /^info host_references action=open /, 'A-g r must not open find references')
none(73, /^info window_(request|event) /, 'A-g r unbound no mutation')
check(seq(71) === seq(69) && seq(73) === seq(69), 'unbound A-g s/A-g r changed seq')
// 74-77: commands remain registered and describe as unbound via describe-command.
has(74, /^info describe_command_open ok=1 active=1 .*command="workspace symbols" .*source=script$/, 'describe workspace symbols command')
has(74, /^info describe_command_line index=\d+ text="Command: workspace symbols"/, 'workspace symbols command line')
has(74, /^info describe_command_line index=\d+ text="Keys: \(unbound\)"/, 'workspace symbols unbound key line')
has(74, /^info describe_command_line index=\d+ text="Contexts: service"/, 'workspace symbols contexts line')
has(75, /^info describe_command_status active=1 .*command="workspace symbols"/, 'workspace symbols describe status')
has(76, /^info describe_command_open ok=1 active=1 .*command="find references" .*source=script$/, 'describe find references command')
has(76, /^info describe_command_line index=\d+ text="Command: find references"/, 'find references command line')
has(76, /^info describe_command_line index=\d+ text="Keys: \(unbound\)"/, 'find references unbound key line')
has(76, /^info describe_command_line index=\d+ text="Contexts: service"/, 'find references contexts line')
has(77, /^info describe_command_status active=1 .*command="find references"/, 'find references describe status')

// 3-9: workspace-symbol prompt async query/filter/rows/selection/activate/back.
has(3, /^info host_workspace_symbol action=open source=direct /, 'workspace symbols opens prompt')
has(4, /^info host_workspace_symbol action=request id=w\d+ ok=1 query_len=3 limit=50 timeout_ms=5000 source=edit$/, 'typed filter sends bounded query')
has(4, /^info host_prompt active=1 kind=workspace-symbol .*text="<redacted>"/, 'query prompt redacted')
hasIn([4, 5, 6], /^info service_symbol_response id=w\d+ ok=1 .*status=ok candidate_count=2 shown=2 .* query_id=symbol-1 opened=0 code= index_revision=[1-9]/, 'workspace-symbol service response')
hasIn([4, 5, 6], /^info host_workspace_symbol action=result id=w\d+ status=ok candidate_count=2 shown=2 truncated=0 timed_out=0 cancelled=0 stale=0 .*index_revision=[1-9] /, 'workspace-symbol host result')
hasIn([5, 6], /^info host_symbol_wait kind=workspace-symbol ok=1 pending=0 timeout_ms=5000 source=script$/, 'workspace-symbol wait')
has(6, /^info host_workspace_symbol_status active=1 kind=workspace-symbol in_flight=0 pending=0 have_result=1 ok=1 status=ok candidate_count=2 shown=2 .* selection=0 query_len=3 query_set=1 limit=50 timeout_ms=5000 source=script$/, 'workspace-symbol status')
has(7, /^info host_symbol_select kind=workspace-symbol action=select index=1 count=2 source=script$/, 'workspace-symbol select row2')
const seq7 = seq(7)
has(8, /^info window_request .* op=open-file .*"path":"\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h","line":1,"col":5/, 'workspace-symbol activate cross-root declaration open-file')
has(8, /^info host_workspace_symbol action=activate source=script selection=1 count=2 id=cand-[0-9a-f]+ path="\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h" line=1 col=5 provider=index root_id=root-1 root_path="\.\.\/gvm-libs" split=0 ok=1 response_ok=1 code=/, 'workspace-symbol activate log')
stepOne(8, / seq=\d+ .*active_title="\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h"/, 'workspace-symbol opened cross-root editable')
check(seq(8) === seq7 + 1, 'workspace-symbol activate must bump seq once')
has(9, /op=history .*"action":"back"/, 'workspace-symbol history back request')
stepOne(9, /active_title="[^"]*main\.c"/, 'workspace-symbol history back returns origin')

// 10-15: duplicate workspace-symbol selection across roots, history back.
has(10, /^info host_workspace_symbol action=open /, 'workspace symbols reopen')
has(11, /^info host_workspace_symbol action=request id=w\d+ ok=1 query_len=6 /, 'dup_fn workspace-symbol request')
hasIn([11, 12], /^info host_workspace_symbol action=result id=w\d+ status=ok candidate_count=5 shown=5/, 'dup_fn workspace-symbol result row set')
has(13, /^info host_symbol_select kind=workspace-symbol action=select index=2 count=5/, 'dup_fn select cross-root row3')
has(14, /^info host_workspace_symbol action=activate source=script selection=2 count=5 .* path="\.\.\/gvm-libs\/src\/dup\.c" line=1 .* root_id=root-1 root_path="\.\.\/gvm-libs" .* ok=1 response_ok=1 code=/, 'dup_fn cross-root activate log')
stepOne(14, /active_title="\.\.\/gvm-libs\/src\/dup\.c"/, 'dup_fn cross-root opened editable')
stepOne(15, /active_title="[^"]*main\.c"/, 'dup_fn history back origin')

// 16-19: single goto definition cross-root direct + edit/save/history back.
has(16, /^info host_goto command="goto definition" .* ok=1 result=ok word="foo" path="\.\.\/gvm-libs\/src\/foo\.c" line=1 col=5 /, 'single goto cross-root log')
none(16, /^info host_picker action=open /, 'single goto must not open picker')
stepOne(16, /active_title="\.\.\/gvm-libs\/src\/foo\.c"/, 'single goto opened cross-root editable')
stepOne(17, /command=text \/\* edited by symbol ux \*\//, 'cross-root edit script step')
has(18, /op=save /, 'cross-root save request')
stepOne(19, /active_title="[^"]*main\.c"/, 'single goto history back returns origin')

// 20-28: duplicate definition picker preview/selection/activate/history + cancel.
has(20, /op=open-file .*"path":"[^"]*main\.c","line":5,"col":3/, 'open dup_fn point')
has(21, /^info host_goto command="goto definition" .* ok=1 result=ambiguous /, 'dup_fn goto ambiguous')
has(21, /^info host_picker action=open .* count=3 selection=0$/, 'dup_fn picker count 3')
has(21, /^info host_picker_preview event=open source=direct selection=0 count=3 id=cand-[0-9a-f]+ kind=function role=definition provider=index root_id=root-0 root_path="\." line=2 .* path="src\/local\.c"$/, 'goto picker preview root/kind/provider/location')
has(22, /^info host_picker action=move source=script selection=1 count=3$/, 'picker next key row')
has(22, /^info host_picker_preview event=move source=script selection=1 count=3 .*role=declaration .*root_path="\." line=3 .*path="include\/local_dup\.h"$/, 'picker preview updates with selection')
has(23, /^info host_picker action=select source=script selection=2 count=3$/, 'picker select cross-root row3')
const seq23 = seq(23)
has(24, /^info host_picker action=activate source=script selection=2 count=3 .* path="\.\.\/gvm-libs\/src\/dup\.c" line=1 col=5 ok=1 response_ok=1 code= split=0/, 'picker activate cross-root')
stepOne(24, /active_title="\.\.\/gvm-libs\/src\/dup\.c"/, 'picker activated cross-root editable')
check(seq(24) === seq23 + 1, 'picker activate must bump seq once')
stepOne(25, /active_title="[^"]*main\.c"/, 'goto definition history back returns origin')
const seq26 = seq(26)
has(27, /^info host_goto command="goto definition" .* ok=1 result=ambiguous /, 'pick cancel ambiguous')
has(28, /^info host_picker action=cancel source=key selection=0 count=3 no_mutation=1$/, 'picker Escape cancel')
check(seq(28) === seq26, 'picker Escape cancel bumped seq')
none(28, /^info window_request .* op=open-file /, 'picker cancel must not open-file')
stepOne(28, /active_title="[^"]*main\.c"/, 'picker cancel keeps origin')

// 29-36: references cancel Escape + find references at point list + activate.
has(30, /^info host_references action=request id=w\d+ ok=1 explicit=0 /, 'references cancel request')
has(31, /^info host_references action=cancel source=key .* no_mutation=1$/, 'references Escape cancel')
const seq29 = seq(29)
check(seq(31) === seq29, 'references Escape cancel bumped seq')
none(31, /^info window_request .* op=open-file /, 'references cancel must not open')
has(32, /op=open-file .*"path":"[^"]*main\.c","line":4,"col":3/, 'open foo call point')
has(33, /^info host_references action=open source=direct explicit=0 /, 'find references opens list')
has(33, /^info host_references action=request id=w\d+ ok=1 explicit=0 include_declaration=0 limit=50 timeout_ms=5000 source=direct$/, 'references request at point')
has(34, /^info host_symbol_wait kind=references-list ok=1 pending=0 timeout_ms=5000 source=script$/, 'references wait')
has(35, /^info host_references_status active=1 kind=references-list in_flight=0 pending=0 have_result=1 ok=1 status=ok candidate_count=1 shown=1 .*selection=0/, 'references status')
const seq35 = seq(35)
has(36, /^info host_references action=activate source=script selection=0 count=1 id=cand-[0-9a-f]+ path="[^"]*main\.c" line=4 col=3 provider=index root_id=root-0 root_path="\." split=0 ok=1 response_ok=1 code=/, 'references activate log')
check(seq(36) === seq35 + 1, 'references activate bumps seq once')

// 37-43: include_declaration bounded list, select cross-root declaration, jump/back.
has(37, /^info host_references action=option include_declaration=1 source=script$/, 'include declaration option')
has(38, /^info host_references action=request id=w\d+ ok=1 explicit=1 include_declaration=1 limit=50 timeout_ms=5000 source=script$/, 'references explicit request')
hasIn([38, 39, 40], /^info host_references action=result id=w\d+ status=ok candidate_count=3 shown=3/, 'references include_declaration result')
has(40, /^info host_references_status active=1 kind=references-list .* candidate_count=3 shown=3 .*selection=0/, 'references list status 3')
has(41, /^info host_symbol_select kind=references-list action=select index=1 count=3 source=script$/, 'references select row2')
has(42, /^info host_references action=activate source=script selection=1 count=3 .* path="\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h" line=1 col=5 .* root_id=root-1 root_path="\.\.\/gvm-libs" .*ok=1 response_ok=1 code=/, 'references cross-root jump log')
stepOne(42, /active_title="\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h"/, 'references cross-root jump opened')
stepOne(43, /active_title="[^"]*main\.c"/, 'references history back')

// 44-46: references cancel Escape no open/no mutation.
const seq44 = seq(44)
has(45, /^info host_references action=request id=w\d+ ok=1 explicit=0 /, 'references cancel request 2')
has(46, /^info host_references action=cancel source=key .* no_mutation=1$/, 'references Escape cancel 2')
check(seq(46) === seq44, 'references Escape cancel 2 bumped seq')
none(46, /^info window_request .* op=open-file /, 'references cancel 2 must not open')

// 47-52: workspace-symbol cross-root split open + pane close.
has(47, /^info host_workspace_symbol action=open /, 'split workspace symbols open')
has(48, /^info host_workspace_symbol action=request .* query_len=3 /, 'split query request')
hasIn([48, 49, 50], /^info host_workspace_symbol action=result id=w\d+ status=ok candidate_count=3 shown=3/, 'split query result')
has(50, /^info host_symbol_select kind=workspace-symbol action=select index=0 count=3/, 'split select rank1')
has(51, /^info window_request .* op=open-file .*"path":"\.\.\/gvm-libs\/src\/foo\.c","line":\d+,"col":\d+,"open_in":"split","orientation":"vertical"/, 'workspace-symbol split open-file request')
has(51, /^info host_workspace_symbol action=activate source=script selection=0 count=3 .* split=1 ok=1 response_ok=1 code=/, 'workspace-symbol split activate log')
stepOne(51, / panes=2 .*active_title="\.\.\/gvm-libs\/src\/foo\.c"/, 'workspace-symbol split two panes')
has(52, /op=pane .*"action":"close"/, 'pane close after split')
stepOne(52, / panes=1 /, 'pane close restored single pane')

// 53-59: secret query redaction + cancel no-mutation.
has(54, /^info host_workspace_symbol action=open /, 'secret query workspace open')
stepOne(55, /command=text <redacted>/, 'secret query script text redacted')
has(55, /^info host_workspace_symbol action=request id=w\d+ ok=1 query_len=23 /, 'secret query request bounded length only')
has(55, /^info host_prompt active=1 kind=workspace-symbol .*text="<redacted>"/, 'secret query prompt redacted')
hasIn([55, 56, 57], /^info host_workspace_symbol action=result id=w\d+ status=no_result candidate_count=0 shown=0/, 'secret query no_result')
has(57, /^info host_workspace_symbol_status active=1 kind=workspace-symbol .* status=no_result candidate_count=0 .* query_len=23 query_set=1/, 'secret query status no text')
const seq57 = seq(57)
has(58, /^info host_workspace_symbol action=cancel source=script .* no_mutation=1$/, 'workspace-symbol cancel')
check(seq(58) === seq57, 'workspace-symbol cancel bumped seq')

// PPM assertions for overlays/selection/activation.
function ink(n) {
  const p = path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm')
  check(fs.existsSync(p), 'missing PPM step ' + n)
  check(ppm(n) !== '')
}
for (const n of [ 5, 6, 7, 8, 21, 22, 23, 24, 33, 39, 40, 41, 42, 49, 50, 51 ]) ink(n)
check(ppm(5) !== ppm(7), 'workspace-symbol selection PPM did not change')
check(ppm(21) !== ppm(22), 'goto picker selection PPM did not change')
check(ppm(39) !== ppm(41), 'references selection PPM did not change')
check(ppm(5) !== ppm(8), 'workspace-symbol activation PPM did not change')
check(ppm(49) !== ppm(51), 'workspace-symbol split activation PPM did not change')
check(ppm(47) !== ppm(49), 'workspace-symbol overlay PPM did not change')

// Todo 104: clean symbol overlay headers (counts/states only, no key legends)
// and no removed hint text anywhere in visible status/header logs.
const uiTexts = lines.filter(l => l.startsWith('info host_ui_text '))
for (const re of [
  /^info host_ui_text kind=workspace-symbol text="Workspace symbols  \(2 symbols\)" source=render$/,
  /^info host_ui_text kind=workspace-symbol text="Workspace symbols  \(5 symbols\)" source=render$/,
  /^info host_ui_text kind=references text="References  \(1 results\)" source=render$/,
  /^info host_ui_text kind=references text="References  \(3 results\)" source=render$/,
  /^info host_ui_text kind=goto-picker text="Goto definition  \(3 candidates\)" source=render$/,
]) {
  check(uiTexts.some(l => re.test(l)), 'clean symbol header missing ' + re + ' in ' + JSON.stringify(uiTexts.slice(0, 12)))
}
for (const line of lines) {
  if (/Enter open|Esc\/C-g cancel|Esc cancel|Up\/Down select/.test(line))
    fail('removed symbol key legend leaked in log: ' + line)
}

// Global non-leak: no token, no absolute work/root path, no profile/source/query secrets.
const work = env.SU_WORK
const libs = env.SU_LIBS
const files = [ 'main.out', 'main.err', 'svc-main.out', 'svc-main.err' ]
const all = files.map(f => fs.readFileSync(path.join(dir, f), 'utf8')).join('\n')
for (const [ label, secret ] of [
  [ 'query secret', env.SU_QUERY_SECRET ],
  [ 'profile secret', env.SU_PROFILE_SECRET ],
  [ 'source secret', env.SU_SOURCE_SECRET ],
]) {
  check(!all.includes(secret), label + ' leaked into host/service logs')
}
check(!all.includes(env.SU_TOKEN_VALUE), 'capability token leaked into logs')
for (const f of [ 'main.err', 'svc-main.err' ]) {
  const t = fs.readFileSync(path.join(dir, f), 'utf8')
  check(!t.includes(work) && !t.includes(libs),
        'absolute workspace/root path leaked into stderr ' + f)
}
const newLogs = all.split('\n').filter(l =>
  l.startsWith('info host_workspace_symbol') || l.startsWith('info host_references') ||
  l.startsWith('info host_symbol_') || l.startsWith('info host_picker_preview'))
for (const l of newLogs)
  check(!l.includes(work) && !l.includes(libs),
        'absolute workspace/root path leaked into symbol protocol log: ' + l)
check(!newLogs.some(l => l.includes('SYMBOL_')) && !newLogs.some(l => l.includes('dup_fn')) &&
      !newLogs.some(l => l.includes('gvmd_callback')), 'symbol names/query leaked in new symbol logs')
const saved = fs.readFileSync(path.join(libs, 'src', 'foo.c'), 'utf8')
check(saved.includes('/* edited by symbol ux */') && saved.includes('int /* edited by symbol ux */foo(int x)'),
      'cross-root save did not write gvm-libs/src/foo.c: ' + saved.slice(0, 100))
console.log('test: symbol-ux host assertions PASS')
NODE

check_ppm_ink "$SU_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$SU_STEPS/step-21.ppm" 800 400 100
check_ppm_ink "$SU_STEPS/step-39.ppm" 800 400 100
check_ppm_ink "$SU_STEPS/step-51.ppm" 800 400 100
check_ppm_ink "$SU_DIR/main.ppm" 800 400 100

# ---------- symbol commands via profile bindings and A-x ----------
cat >"$SU_DIR/bindings.txt" <<SCRIPT
open-file $SU_WORK/src/main.c 4 3
key C-c
key w
key Escape
open-file $SU_WORK/src/main.c 4 3
key C-c
key f
key Escape
open-file $SU_WORK/src/main.c 4 3
key A-x
text workspace symbols
key Enter
key Escape
SCRIPT
run_su_host bindings "$SU_DIR/bindings.txt" "$SU_DIR/binding-steps" \
  "$SU_SOCK" "$SU_TOKEN" "$SU_CFG_AG" 2
SU_DIR="$SU_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.SU_DIR
const lines = fs.readFileSync(path.join(dir, 'bindings.out'), 'utf8').split('\n')
function fail(msg) { console.error('test: symbol-ux bindings ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
const steps = {}
let pending = []
for (const line of lines) {
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, lines: [] }
      steps[Number(m[1])].lines = pending.slice()
      pending = []
    }
  }
  pending.push(line)
}
function has(n, re, desc) {
  const list = (steps[n] || { lines: [] }).lines
  if (!list.some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(n, re, desc) {
  const list = (steps[n] || { lines: [] }).lines
  if (list.some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
check(lines.some(l => /^info profile_config loaded=1 profile=SymbolsBindings .*bindings=2 warnings=0/.test(l)),
      'symbol profile bindings fixture load')
// 2-4: C-c w profile binding still opens workspace symbols (command remains usable).
has(3, /^info profile_binding key="C-c w" command="workspace symbols" source=key$/, 'profile workspace symbols binding')
has(3, /^info host_command kind=execute command="workspace symbols" source=key context=service ok=1 result=ok /, 'profile workspace symbols registry')
has(3, /^info host_workspace_symbol action=open source=key /, 'profile workspace symbols opens prompt')
has(3, /^info host_prompt active=1 kind=workspace-symbol .*event=open$/, 'profile workspace symbols prompt open')
has(4, /^info host_workspace_symbol action=cancel source=key .*no_mutation=1$/, 'profile workspace symbols Escape cancel')
// 6-8: C-c f profile binding still opens find references bounded list.
has(7, /^info profile_binding key="C-c f" command="find references" source=key$/, 'profile find references binding')
has(7, /^info host_command kind=execute command="find references" source=key context=service ok=1 result=ok /, 'profile find references registry')
has(7, /^info host_references action=open source=key explicit=0 /, 'profile find references opens list')
has(8, /^info host_references action=cancel source=key .*no_mutation=1$/, 'profile find references Escape cancel')
// 10-13: A-x execute palette dispatches workspace symbols prompt.
has(10, /^info host_prompt active=1 kind=execute .*event=open$/, 'A-x execute prompt open')
has(12, /^info host_prompt_result kind=execute action=submit command="workspace symbols" ok=1 source=prompt context=service result=ok$/, 'A-x workspace symbols submit')
has(12, /^info host_command kind=execute command="workspace symbols" source=prompt context=service ok=1 result=ok /, 'A-x workspace symbols registry')
has(12, /^info host_workspace_symbol action=open source=prompt /, 'A-x workspace symbols opens prompt')
has(13, /^info host_workspace_symbol action=cancel source=key .*no_mutation=1$/, 'A-x workspace symbols Escape cancel')
console.log('test: symbol-ux profile/A-x command access assertions PASS')
NODE

# ---------- agent-cli socket parity + read-only denial + restore-save ----------
cat >"$SU_DIR/agent-edit.jsonl" <<JSONL
{"op":"hello"}
{"op":"open-file","path":"$SU_WORK/src/main.c","line":4,"col":3}
{"op":"symbol-at-point"}
{"op":"definition","symbol":"foo","path":"$SU_WORK/src/main.c"}
{"op":"definition","symbol":"dup_fn","path":"$SU_WORK/src/main.c"}
{"op":"references","symbol":"foo","path":"$SU_WORK/src/main.c"}
{"op":"references","symbol":"foo","path":"$SU_WORK/src/main.c","include_declaration":true}
{"op":"workspace-symbol","query":"foo"}
{"op":"workspace-symbol","query":"foo","kind":["function","declaration"],"root_id":"root-1","scope":"gvm","limit":1}
{"op":"symbol-cancel"}
JSONL
node "$AGENT_CLI" --socket "$SU_SOCK" --token-file "$SU_TOKEN" --role edit \
  --session ses_symbol_edit <"$SU_DIR/agent-edit.jsonl" \
  >"$SU_DIR/agent-edit.out" 2>"$SU_DIR/agent-edit.err"
cat >"$SU_DIR/agent-readonly.jsonl" <<JSONL
{"op":"hello"}
{"op":"symbol-at-point"}
{"op":"definition","symbol":"foo","path":"$SU_WORK/src/main.c"}
{"op":"references","symbol":"foo","path":"$SU_WORK/src/main.c"}
{"op":"workspace-symbol","query":"foo"}
{"op":"symbol-cancel"}
JSONL
set +e
node "$AGENT_CLI" --socket "$SU_SOCK" --token-file "$SU_TOKEN" --role read-only \
  --session ses_symbol_ro <"$SU_DIR/agent-readonly.jsonl" \
  >"$SU_DIR/agent-ro.out" 2>"$SU_DIR/agent-ro.err"
RO_RC=$?
set -e
[ "$RO_RC" -eq 3 ] || {
  echo "test: symbol-ux read-only agent-cli exit want 3 got $RO_RC" >&2
  cat "$SU_DIR/agent-ro.out" "$SU_DIR/agent-ro.err" >&2 || true
  exit 1
}

SU_DIR="$SU_DIR" SU_WORK="$SU_WORK" SU_LIBS="$SU_LIBS" \
SU_QUERY_SECRET="$SU_QUERY_SECRET" SU_PROFILE_SECRET="$SU_PROFILE_SECRET" \
SU_SOURCE_SECRET="$SU_SOURCE_SECRET" SU_TOKEN_VALUE="$SU_TOKEN_VALUE" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const env = process.env
const dir = env.SU_DIR
function fail(msg) { console.error('test: symbol-ux agent ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
function readLines(name) {
  return fs.readFileSync(path.join(dir, name), 'utf8').split('\n').filter(Boolean).map(l => JSON.parse(l))
}
const edit = readLines('agent-edit.out')
check(edit.length === 10, 'agent edit expected 10 lines got ' + edit.length)
check(edit[2].ok === true && edit[2].op === 'symbol-at-point' && edit[2].word === 'foo' &&
      edit[2].status === 'ok' && edit[2].candidates.some(c => c.path === '../gvm-libs/src/foo.c' &&
        c.root_id === 'root-1' && c.root_path === '../gvm-libs' && c.provider === 'index'),
      'agent symbol-at-point parity mismatch: ' + JSON.stringify(edit[2]).slice(0, 400))
check(edit[3].ok === true && edit[3].candidates.some(c => c.path === '../gvm-libs/src/foo.c') &&
      edit[3].candidates.some(c => c.path === '../gvm-libs/include/gvm/base/foo.h'),
      'agent definition parity mismatch')
check(edit[4].ok === true && edit[4].status === 'ok' && edit[4].candidates.length >= 2 &&
      edit[4].candidates.some(c => c.path === '../gvm-libs/src/dup.c') &&
      edit[4].candidates[0].path === 'src/local.c', 'agent dup_fn definition mismatch')
check(edit[5].ok === true && edit[5].candidates.length >= 1 &&
      edit[5].candidates.every(c => c.role === 'reference' && c.path.endsWith('main.c') && c.line === 4) &&
      edit[5].reference_count === edit[5].candidate_count,
      'agent references parity mismatch')
check(edit[6].ok === true && edit[6].candidates.length >= 3 &&
      edit[6].candidates.some(c => c.role === 'declaration'),
      'agent references include_declaration mismatch')
check(edit[7].ok === true && !('query' in edit[7]) &&
      edit[7].candidates.some(c => c.path === '../gvm-libs/src/foo.c'),
      'agent workspace-symbol parity mismatch')
check(edit[8].ok === true && edit[8].candidates.length === 1 &&
      edit[8].candidates[0].root_id === 'root-1' && edit[8].truncated === true,
      'agent workspace-symbol filter/limit mismatch ' + JSON.stringify(edit[8]).slice(0, 800))
check(edit[9].ok === true && edit[9].cancelled === false &&
      edit[9].cancelled_count === 0 && Array.isArray(edit[9].query_ids) &&
      edit[9].query_id === undefined, 'agent symbol-cancel mismatch')
const ro = readLines('agent-ro.out')
check(ro.length === 6, 'agent read-only expected 6 lines got ' + ro.length)
for (let i = 1; i < 6; i++)
  check(ro[i].ok === false && ro[i].code === 'capability_denied' &&
        ro[i].role === 'read-only' && typeof ro[i].op === 'string',
        'agent read-only denial mismatch ' + i + ': ' + JSON.stringify(ro[i]))
const agentAll = [ 'agent-edit.out', 'agent-edit.err', 'agent-ro.out', 'agent-ro.err' ]
  .map(f => fs.readFileSync(path.join(dir, f), 'utf8')).join('\n')
for (const [ label, secret ] of [
  [ 'query secret', env.SU_QUERY_SECRET ], [ 'profile secret', env.SU_PROFILE_SECRET ],
  [ 'source secret', env.SU_SOURCE_SECRET ], [ 'token', env.SU_TOKEN_VALUE ],
]) {
  check(!agentAll.includes(secret), label + ' leaked into agent-cli output')
}
console.log('test: symbol-ux agent parity/read-only assertions PASS')
NODE

cat >"$SU_DIR/restore-save.jsonl" <<'JSONL'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
JSONL
node "$AGENT_CLI" --socket "$SU_SOCK" --token-file "$SU_TOKEN" --role command \
  --session ses_symbol_restore <"$SU_DIR/restore-save.jsonl" \
  >"$SU_DIR/restore-save.out" 2>"$SU_DIR/restore-save.err"
grep -q '"ok":true' "$SU_DIR/restore-save.out" || {
  echo "test: symbol-ux restore-save failed" >&2
  cat "$SU_DIR/restore-save.out" "$SU_DIR/restore-save.err" >&2 || true
  exit 1
}
[ -s "$SU_RESTORE" ] || { echo "test: symbol-ux restore file missing" >&2; exit 1; }
SU_RESTORE="$SU_RESTORE" SU_WORK="$SU_WORK" SU_LIBS="$SU_LIBS" \
SU_PROFILE_SECRET="$SU_PROFILE_SECRET" SU_SOURCE_SECRET="$SU_SOURCE_SECRET" node - <<'NODE'
const fs = require('fs')
const env = process.env
const text = fs.readFileSync(env.SU_RESTORE, 'utf8')
function check(cond, msg) { if (!cond) { console.error('test: symbol-ux restore ' + msg); process.exit(1) } }
check(text.includes('../gvm-libs/src/foo.c') || text.includes('../gvm-libs/src/dup.c') ||
      text.includes(env.SU_LIBS + '/src/foo.c') || text.includes(env.SU_LIBS + '/src/dup.c'),
      'restore missing cross-root path: ' + text.slice(0, 400))
check(!text.includes(env.SU_PROFILE_SECRET) && !text.includes(env.SU_SOURCE_SECRET),
      'restore leaked profile/source secret')
console.log('test: symbol-ux restore file assertions PASS')
NODE

cat >"$SU_DIR/quit.jsonl" <<'JSONL'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSONL
node "$AGENT_CLI" --socket "$SU_SOCK" --token-file "$SU_TOKEN" --role command \
  --session ses_symbol_quit <"$SU_DIR/quit.jsonl" \
  >"$SU_DIR/quit.out" 2>"$SU_DIR/quit.err"
WAIT_RC=0
wait "$SVC_PID" || WAIT_RC=$?
SVC_PID=""
[ "$WAIT_RC" -eq 0 ] || {
  echo "test: symbol-ux main service quit exit want 0 got $WAIT_RC" >&2
  cat "$SU_DIR/svc-main.err" >&2 || true
  exit 1
}

# ---------- restored service reopens cross-root safe path ----------
cat >"$SU_DIR/restore.txt" <<'SCRIPT'
workspace-symbol status
SCRIPT
start_su_service restored "$SU_RUNTIME2" svc-restored "--restore-file $SU_RESTORE"
RESTORE_TOKEN="$SU_RUNTIME2/token"
run_su_host restored "$SU_DIR/restore.txt" "$SU_DIR/restored-steps" \
  "$SU_RUNTIME2/context.sock" "$RESTORE_TOKEN" "$SU_CFG" 2
SU_LIBS="$SU_LIBS" node - "$SU_DIR/restored.out" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const libs = process.env.SU_LIBS.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
if (!new RegExp('^info service_file index=\\d+ path="(?:\\.\\.\\/gvm-libs|' + libs + ')/src/foo\\.c" view=view-\\d+ modified=0 modified_on_disk=0 editable=1', 'm').test(text)) {
  console.error('test: symbol-ux restored cross-root file/view missing')
  console.error(text.split('\n').filter(l => l.includes('service_file') || l.includes('service_surface')).join('\n'))
  process.exit(1)
}
if (!/^info script_step index=1 .* views=5 /m.test(text)) {
  console.error('test: symbol-ux restored view count mismatch')
  process.exit(1)
}
if (!/^info host_workspace_symbol_status active=0/m.test(text)) {
  console.error('test: symbol-ux restored status missing')
  process.exit(1)
}
console.log('test: symbol-ux restored cross-root view PASS')
NODE
cat >"$SU_DIR/quit2.jsonl" <<'JSONL'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSONL
node "$AGENT_CLI" --socket "$SU_RUNTIME2/context.sock" --token-file "$RESTORE_TOKEN" \
  --role command --session ses_symbol_quit2 <"$SU_DIR/quit2.jsonl" \
  >"$SU_DIR/quit2.out" 2>"$SU_DIR/quit2.err"
WAIT_RC=0
wait "$SVC_PID" || WAIT_RC=$?
SVC_PID=""
[ "$WAIT_RC" -eq 0 ] || { echo "test: symbol-ux restored quit exit $WAIT_RC" >&2; exit 1; }

# ---------- cold service: timeout and key-Escape in-flight cancel/stale ----------
COLD_DIR="$SU_DIR/cold"
COLD_WORK="$COLD_DIR/work"
mkdir -p "$COLD_WORK/src" "$COLD_DIR"
i=0
while [ "$i" -lt 800 ]; do
  printf 'int cold_fn_%d(void) {\n  return %d;\n}\n' "$i" "$i" >"$COLD_WORK/src/f$i.c"
  i=$((i + 1))
done
cat >"$COLD_DIR/timeout.txt" <<'SCRIPT'
workspace-symbol timeout 1
workspace-symbol open
text cold_fn_799
workspace-symbol wait 1000
workspace-symbol status
SCRIPT
cat >"$COLD_DIR/cancel.txt" <<'SCRIPT'
command run workspace symbols
text cold_fn_799
key Escape
symbols wait 2000
symbols status
SCRIPT

run_cold_host() {
  name=$1
  script=$2
  runtime=$3
  cache=$4
  mkdir -p "$COLD_DIR/$name-steps" "$runtime" "$cache"
  chmod 700 "$runtime"
  XDG_CACHE_HOME="$cache" "$GO_WRAPPER" --service socket --runtime-dir "$runtime" \
    --work "$COLD_WORK" --context-id "ctx-symbol-cold-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 >"$COLD_DIR/svc-$name.out" 2>"$COLD_DIR/svc-$name.err" &
  cs_pid=$!
  j=0
  while [ ! -S "$runtime/context.sock" ] && [ "$j" -lt 500 ]; do
    if ! kill -0 "$cs_pid" 2>/dev/null; then
      cat "$COLD_DIR/svc-$name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    j=$((j + 1))
  done
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    TRICH_HOST_TEST_STEP_SETTLE_MS=0 \
    timeout 60 "$BIN" --socket "$runtime/context.sock" \
    --token-file "$runtime/token" --role edit --work "$COLD_WORK" \
    --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$COLD_DIR/$name-steps" \
    --ppm "$COLD_DIR/$name.ppm" --width 800 --height 400 \
    >"$COLD_DIR/$name.out" 2>"$COLD_DIR/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: symbol-ux cold host $name exited $rc" >&2
    cat "$COLD_DIR/$name.out" "$COLD_DIR/$name.err" >&2 || true
    exit 1
  }
  cat >"$COLD_DIR/quit-$name.jsonl" <<'JSONL'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSONL
  node "$AGENT_CLI" --socket "$runtime/context.sock" --token-file "$runtime/token" \
    --role command --session "ses_symbol_cold_$name" \
    <"$COLD_DIR/quit-$name.jsonl" >"$COLD_DIR/quit-$name.out" 2>"$COLD_DIR/quit-$name.err" || true
  wait "$cs_pid" || true
}

run_cold_host timeout "$COLD_DIR/timeout.txt" "$COLD_DIR/rt-timeout" "$COLD_DIR/cache-timeout"
COLD_DIR="$COLD_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.COLD_DIR
const lines = fs.readFileSync(path.join(dir, 'timeout.out'), 'utf8').split('\n')
function check(cond, msg) { if (!cond) { console.error('test: symbol-ux cold timeout ' + msg); process.exit(1) } }
function stepLine(n) {
  const l = lines.find(x => x.startsWith('info script_step index=' + n + ' '))
  if (!l) throw new Error('missing step ' + n)
  return l
}
const seq0 = Number(stepLine(1).match(/ seq=(\d+) /)[1])
const seq4 = Number(stepLine(4).match(/ seq=(\d+) /)[1])
check(seq0 === seq4, 'timed-out workspace-symbol query changed seq')
check(lines.some(l => /^info host_workspace_symbol action=result id=w\d+ status=timed_out .*timed_out=1 .*cancelled=0 stale=0/.test(l)),
      'workspace-symbol timeout result missing')
check(lines.some(l => /^info host_yell .* text="workspace symbols: timed out"/.test(l)),
      'timed-out no-op yell missing')
check(!lines.some(l => / op=open-file /.test(l)), 'timed-out workspace-symbol opened file')
console.log('test: symbol-ux cold timeout assertions PASS')
NODE

run_cold_host cancel "$COLD_DIR/cancel.txt" "$COLD_DIR/rt-cancel" "$COLD_DIR/cache-cancel"
COLD_DIR="$COLD_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.COLD_DIR
const lines = fs.readFileSync(path.join(dir, 'cancel.out'), 'utf8').split('\n')
function check(cond, msg) { if (!cond) { console.error('test: symbol-ux cold cancel ' + msg); process.exit(1) } }
function stepLine(n) {
  const l = lines.find(x => x.startsWith('info script_step index=' + n + ' '))
  if (!l) throw new Error('missing step ' + n)
  return l
}
const seq0 = Number(stepLine(1).match(/ seq=(\d+) /)[1])
const seq3 = Number(stepLine(3).match(/ seq=(\d+) /)[1])
const seq5 = Number(stepLine(5).match(/ seq=(\d+) /)[1])
check(seq0 === seq3 && seq3 === seq5, 'cancel workspace-symbol changed seq')
check(lines.some(l => /^info host_symbol_cancel kind=workspace-symbol id=w\d+ ok=1 source=key$/.test(l)),
      'key Escape symbol-cancel request missing')
check(lines.some(l => /^info host_workspace_symbol action=cancel source=key .*in_flight=1 no_mutation=1$/.test(l)),
      'workspace-symbol Escape cancel in_flight log missing: ' + lines.filter(l => l.includes('host_workspace_symbol')).join('\n'))
check(lines.some(l => /^info host_workspace_symbol_status active=0 kind= .*in_flight=0/.test(l)),
      'workspace-symbol post-cancel status missing')
check(!lines.some(l => / op=open-file /.test(l)), 'cancelled workspace-symbol opened file')
const stale = lines.some(l => /^info host_symbol_query action=stale /.test(l)) ||
              lines.some(l => /action=result .*status=cancelled|action=result .*cancelled=1/.test(l))
check(stale, 'stale/cancelled response handling missing')
console.log('test: symbol-ux cold cancel/stale assertions PASS')
NODE

echo "test: PASS native host symbol UX (workspace symbols/references/goto picker/history/cross-root/restore/agent parity/roles/cancel-timeout/PPM/token)"
