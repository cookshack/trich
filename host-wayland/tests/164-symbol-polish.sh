#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 164. todo 070 symbol overlay polish: long symbol/path rune-boundary
# truncation with ellipsis, pointer click select/activate parity with keyboard,
# in-flight activation no-op "searching" messaging, references pointer parity,
# light theme + zoomed overlay rendering, clean logs/PPM and no leaks.
SP_DIR="$TMP/symbol-polish"
SP_RUNTIME="$SP_DIR/runtime"
SP_WORK="$SP_DIR/gvmd"
SP_LIBS="$SP_DIR/gvm-libs"
SP_CFG="$SP_DIR/profile-config.json"
SP_SOCK="$SP_RUNTIME/context.sock"
SP_TOKEN="$SP_RUNTIME/token"
SP_STEPS="$SP_DIR/steps"
SP_PROBE="$SP_DIR/probe-steps"
SP_SECRET="SYMBOL_POLISH_SECRET_070"
SP_LONG="extremely_long_symbol_name_for_overlay_truncation_polish_test_0123456789abcdef"
SP_LONGPATH="this_is_a_very_long_subdirectory_name_that_forces_the_overlay_row_to_truncate/very_long_module_name_for_overflow_testing.c"
mkdir -p "$SP_RUNTIME" "$SP_DIR" "$SP_STEPS" "$SP_PROBE"
chmod 700 "$SP_RUNTIME"
cp -R "$ROOT/logic-go/fixtures/symbols/gvmd-gvm-libs/gvmd" "$SP_WORK"
cp -R "$ROOT/logic-go/fixtures/symbols/gvmd-gvm-libs/gvm-libs" "$SP_LIBS"
# Long names + long paths in both roots force overlay truncation and ambiguous
# goto picker candidates.
mkdir -p "$SP_WORK/src/this_is_a_very_long_subdirectory_name_that_forces_the_overlay_row_to_truncate" \
  "$SP_LIBS/src/this_is_a_very_long_subdirectory_name_that_forces_the_overlay_row_to_truncate"
cat >"$SP_WORK/src/$SP_LONGPATH" <<EOF
int $SP_LONG(void) {
  return 0;
}
EOF
cat >"$SP_LIBS/src/$SP_LONGPATH" <<EOF
int $SP_LONG(void) {
  return 0;
}
EOF
printf '%s\n' "$SP_LONG" >"$SP_WORK/src/long_use.c"
cat >"$SP_WORK/TAGS.mjs" <<'TAGS'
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
cat >"$SP_LIBS/TAGS.mjs" <<'TAGS'
export let tags = [
{"_type": "tag", "name": "foo", "path": "src/foo.c", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "foo", "path": "include/gvm/base/foo.h", "kind": "function", "scope": "gvm", "scopeKind": "namespace", "line": 1, "col": 5},
{"_type": "tag", "name": "dup_fn", "path": "src/dup.c", "kind": "function", "line": 1, "col": 5}
]
TAGS
printf '// %s\nint untouched_secret(void) { return 0; }\n' "$SP_SECRET" >"$SP_WORK/src/secret.c"
cat >"$SP_CFG" <<EOF
{"schema":"trich-init/v1","profile":"SymbolPolish","options":{"auth.secret":"$SP_SECRET"},"commands":[],"bindings":[],"places":[],"roots":["$SP_LIBS"],"warnings":[]}
EOF
chmod 600 "$SP_CFG"

start_sp_service() {
  name=$1
  work=$2
  runtime=$3
  cache=$4
  cid=$5
  profile_args=""
  if [ "$name" = "main" ] || [ "$name" = "theme" ]; then
    profile_args="--profile-config $SP_CFG"
  fi
  # shellcheck disable=SC2086
  XDG_CACHE_HOME="$cache" "$GO_WRAPPER" --service socket --runtime-dir "$runtime" \
    --work "$work" $profile_args --context-id "$cid" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 100 >"$SP_DIR/svc-$name.out" 2>"$SP_DIR/svc-$name.err" &
  SVC_PID=$!
  sp_sock="$runtime/context.sock"
  i=0
  while [ ! -S "$sp_sock" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: symbol-polish $name service exited early" >&2
      cat "$SP_DIR/svc-$name.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$sp_sock" ] || {
    echo "test: symbol-polish $name socket did not appear" >&2
    cat "$SP_DIR/svc-$name.err" >&2 || true
    exit 1
  }
}

stop_sp_service() {
  name=$1
  runtime=$2
  sock="$runtime/context.sock"
  tokenf="$runtime/token"
  if [ -S "$sock" ] && [ -f "$tokenf" ]; then
    cat >"$SP_DIR/quit-$name.jsonl" <<'JSONL'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSONL
    node "$AGENT_CLI" --socket "$sock" --token-file "$tokenf" --role command \
      --session "ses_sp_$name" <"$SP_DIR/quit-$name.jsonl" \
      >"$SP_DIR/quit-$name.out" 2>"$SP_DIR/quit-$name.err" || true
  fi
  if [ -n "${SVC_PID:-}" ]; then
    wait "$SVC_PID" || true
  fi
  SVC_PID=""
}

run_sp_host() {
  name=$1
  script=$2
  steps=$3
  sock=$4
  token=$5
  settle=$6
  extra=$7
  host_work="$SP_WORK"
  profile_args="--profile-config $SP_CFG"
  if [ "$name" = "cold" ] || [ "$name" = "cold2" ]; then
    host_work="$COLD_WORK"
    profile_args=""
  fi
  mkdir -p "$steps"
  set +e
  # shellcheck disable=SC2086,SC2153
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    TRICH_HOST_TEST_STEP_SETTLE_MS="$settle" \
    timeout 60 "$BIN" --socket "$sock" --token-file "$token" --role edit \
    --work "$host_work" $profile_args --no-syntax --exit-after-ready \
    --script "$script" \
    --ppm-step-dir "$steps" --ppm "$SP_DIR/$name.ppm" \
    --width 800 --height 400 $extra \
    >"$SP_DIR/$name.out" 2>"$SP_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: symbol-polish host $name exited $rc" >&2
    cat "$SP_DIR/$name.out" "$SP_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$SP_DIR/$name.err" || {
    echo "test: symbol-polish host $name missing ready stage" >&2
    cat "$SP_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$SP_DIR/$name.out"; then
    echo "test: symbol-polish host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$SP_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# ---------- main multi-root service + pointer/keyboard/truncation scenario ----------
start_sp_service main "$SP_WORK" "$SP_RUNTIME" "$SP_DIR/cache-main" ctx-symbol-polish-main

cat >"$SP_DIR/probe.txt" <<SCRIPT
open-file $SP_WORK/src/main.c 1 1
SCRIPT
run_sp_host probe "$SP_DIR/probe.txt" "$SP_PROBE" "$SP_SOCK" "$SP_TOKEN" 0 ""

# Compute overlay row click coordinates from the rendered viewport geometry.
SP_DIR="$SP_DIR" SP_WORK="$SP_WORK" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.SP_DIR
const work = process.env.SP_WORK
const text = fs.readFileSync(path.join(dir, 'probe.out'), 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp)
  throw new Error('missing viewport geometry in probe output')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const margin = 0 * scale
const x = (margin + 28 * cell) / scale
const at = (r) => x.toFixed(3) + ' ' + ((top + (r + 0.5) * lineH) / scale).toFixed(3)
const main = work + '/src/main.c'
const longUse = work + '/src/long_use.c'
const script = [
  'open-file ' + main + ' 4 3',
  'command run workspace symbols',
  'text dup_fn',
  'workspace-symbol wait 5000',
  'workspace-symbol status',
  'click-at ' + at(3),
  'workspace-symbol status',
  'click-at ' + at(3),
  'workspace-symbol wait 5000',
  'command run history back',
  'open-file ' + main + ' 4 3',
  'command run workspace symbols',
  'text dup_fn',
  'workspace-symbol wait 5000',
  'key Down',
  'workspace-symbol status',
  'key Enter',
  'workspace-symbol wait 5000',
  'command run history back',
  'open-file ' + longUse + ' 1 8',
  'command run goto definition',
  'click-at ' + at(2),
  'click-at ' + at(2),
  'command run history back',
  'open-file ' + main + ' 4 3',
  'command run find references',
  'key Escape',
  'references include-declaration on',
  'references run foo ' + main,
  'references wait 5000',
  'references status',
  'click-at ' + at(2),
  'references status',
  'click-at ' + at(2),
  'references wait 5000',
  'command run history back',
  'open-file ' + main + ' 4 3',
  'command run find references',
  'references include-declaration on',
  'references run foo ' + main,
  'references wait 5000',
  'key Down',
  'key Enter',
  'references wait 5000',
  'command run history back',
]
fs.writeFileSync(path.join(dir, 'polish.txt'), script.join('\n') + '\n')
NODE

run_sp_host polish "$SP_DIR/polish.txt" "$SP_STEPS" "$SP_SOCK" "$SP_TOKEN" 2 ""

SP_DIR="$SP_DIR" SP_LONG="$SP_LONG" SP_LONGPATH="$SP_LONGPATH" node - <<'NODE'
const fs = require('fs')
const crypto = require('crypto')
const path = require('path')
const env = process.env
const dir = env.SP_DIR
function fail(msg) { console.error('test: symbol-polish ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
const allLines = () => fs.readFileSync(path.join(dir, 'polish.out'), 'utf8').split('\n')
function lineOf(n) {
  const l = allLines().find(x => x.startsWith('info script_step index=' + n + ' '))
  if (!l) fail('missing script step ' + n)
  return l
}
function stepLines(n) {
  const all = allLines()
  const start = all.findIndex(x => x.startsWith('info script_step index=' + n + ' '))
  if (start < 0) fail('missing step lines ' + n)
  let end = start + 1
  while (end < all.length && !all[end].startsWith('info script_step index=')) end++
  return all.slice(Math.max(0, start - 120), end)
}
function has(n, re, desc) {
  const list = stepLines(n)
  if (!list.some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-14)))
}
function hasIn(ns, re, desc) {
  for (const n of ns)
    if (stepLines(n).some(l => re.test(l))) return
  fail('steps ' + ns.join(',') + ' ' + desc + ' missing ' + re)
}
function seq(n) {
  const m = lineOf(n).match(/ seq=(\d+) /)
  return m ? Number(m[1]) : -1
}
function ppm(n) {
  const p = path.join(dir, 'steps', 'step-' + String(n).padStart(2, '0') + '.ppm')
  if (!fs.existsSync(p)) fail('missing PPM step ' + n)
  return crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex')
}

// 6-10: workspace-symbol pointer select (row index1) and click-again activate.
has(6, /^info prompt_pointer kind=workspace-symbol action=select source=pointer row=\d+ index=1 count=5 reason=row$/, 'workspace pointer select row2')
has(7, /^info host_workspace_symbol_status active=1 kind=workspace-symbol .* selection=1 .*source=script$/, 'workspace pointer selection status')
const seq7 = seq(7)
has(8, /^info prompt_pointer kind=workspace-symbol action=activate source=pointer row=\d+ index=1 count=5 reason=row$/, 'workspace pointer activate')
hasIn([8, 9], /^info host_workspace_symbol action=activate source=pointer selection=1 count=5 .* path="include\/local_dup\.h" .* ok=1 response_ok=1 code=/, 'workspace pointer activate local declaration')
hasIn([8, 9], /op=open-file .*"path":"include\/local_dup\.h"/, 'workspace pointer open-file request')
check(seq(8) === seq7 + 1, 'workspace pointer activation must bump seq once')
has(10, /op=history .*"action":"back"/, 'workspace pointer history back')

// 11-19: keyboard parity Down/Enter selects/activates same row index.
has(15, /^info host_symbol_select kind=workspace-symbol action=move index=1 count=5 source=key$/, 'workspace keyboard move row2')
has(16, /^info host_workspace_symbol_status active=1 kind=workspace-symbol .* selection=1 .*$/, 'workspace keyboard selection status')
hasIn([17, 18], /^info host_workspace_symbol action=activate source=key selection=1 count=5 .* path="include\/local_dup\.h" .* ok=1 response_ok=1 code=/, 'workspace keyboard activate same candidate')
hasIn([17, 18], /op=open-file .*"path":"include\/local_dup\.h"/, 'workspace keyboard open-file request')
has(19, /op=history .*"action":"back"/, 'workspace keyboard history back')

// 20-25: long-name/long-path goto picker pointer select/activate + history.
has(21, /^info host_picker action=open source=direct count=2 selection=0$/, 'long picker opens ambiguous count2')
has(21, /^info host_picker_preview .* root_id=root-0 .* path="src\/this_is_a_very_long_subdirectory_name.*very_long_module_name_for_overflow_testing\.c"$/, 'long picker preview root/local path')
has(22, /^info prompt_pointer kind=goto-picker action=select source=pointer row=\d+ index=1 count=2 reason=row$/, 'goto picker pointer select')
has(23, /^info prompt_pointer kind=goto-picker action=activate source=pointer row=\d+ index=1 count=2 reason=row$/, 'goto picker pointer activate')
hasIn([23, 24], /^info host_picker action=activate source=pointer selection=1 count=2 .*path="\.\.\/gvm-libs\/src\/this_is_a_very_long_subdirectory_name.*very_long_module_name_for_overflow_testing\.c"/, 'goto picker pointer cross-root long path')
hasIn([23, 24], /op=open-file .*"path":"\.\.\/gvm-libs\/src\/this_is_a_very_long_subdirectory_name.*very_long_module_name_for_overflow_testing\.c"/, 'goto picker opens cross-root long path')
has(25, /op=history .*"action":"back"/, 'long picker history back')

// 26-37: references list pointer select/activate parity.
has(28, /^info host_references action=option include_declaration=1 source=script$/, 'references include flag')
has(29, /^info host_references action=request .* explicit=1 include_declaration=1/, 'references explicit request')
hasIn([29, 30], /^info host_references action=result .* candidate_count=3 shown=3/, 'references result 3 rows')
has(31, /^info host_references_status active=1 kind=references-list .* candidate_count=3 shown=3 .* selection=0 .*$/, 'references initial status')
has(32, /^info prompt_pointer kind=references-list action=select source=pointer row=\d+ index=1 count=3 reason=row$/, 'references pointer select row2')
has(33, /^info host_references_status active=1 kind=references-list .* selection=1 .*$/, 'references pointer selection status')
has(34, /^info prompt_pointer kind=references-list action=activate source=pointer row=\d+ index=1 count=3 reason=row$/, 'references pointer activate')
hasIn([34, 35], /^info host_references action=activate source=pointer selection=1 count=3 .* path="\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h" .* ok=1 response_ok=1 code=/, 'references pointer activate cross-root')
has(36, /op=history .*"action":"back"/, 'references pointer history back')

// 37-45: references keyboard Down/Enter parity.
has(42, /^info host_symbol_select kind=references-list action=move index=1 count=3 source=key$/, 'references keyboard move')
hasIn([43, 44], /^info host_references action=activate source=key selection=1 count=3 .* path="\.\.\/gvm-libs\/include\/gvm\/base\/foo\.h" .* ok=1 response_ok=1 code=/, 'references keyboard activate same candidate')
has(45, /op=history .*"action":"back"/, 'references keyboard history back')

// Clean overlay headers + PPM ink/selection differences.
for (const re of [
  /^info host_ui_text kind=workspace-symbol text="Workspace symbols  \(5 symbols\)" source=render$/,
  /^info host_ui_text kind=references text="References  \(3 results\)" source=render$/,
  /^info host_ui_text kind=goto-picker text="Goto definition  \(2 candidates\)" source=render$/,
]) {
  check(allLines().some(l => re.test(l)), 'clean symbol header missing ' + re)
}
for (const l of allLines()) {
  if (/Enter open|Esc\/C-g cancel|Esc cancel|Up\/Down select/.test(l))
    fail('removed symbol key legend leaked: ' + l)
}
check(ppm(5) !== ppm(6), 'workspace pointer selection PPM unchanged')
check(ppm(6) !== ppm(8), 'workspace pointer activation PPM unchanged')
check(ppm(21) !== ppm(22), 'goto picker pointer selection PPM unchanged')
check(ppm(22) !== ppm(23), 'goto picker pointer activation PPM unchanged')
check(ppm(31) !== ppm(32), 'references pointer selection PPM unchanged')
check(ppm(32) !== ppm(34), 'references pointer activation PPM unchanged')

// No absolute path / secret / query token leakage in symbol logs or stderr.
const work = env.SP_DIR + '/gvmd'
const libs = env.SP_DIR + '/gvm-libs'
const files = [ 'polish.out', 'polish.err', 'svc-main.out', 'svc-main.err' ]
const all = files.map(f => fs.readFileSync(path.join(dir, f), 'utf8')).join('\n')
check(!all.includes(env.SP_SECRET), 'secret leaked')
const symLogs = all.split('\n').filter(l =>
  l.startsWith('info host_workspace_symbol') || l.startsWith('info host_references') ||
  l.startsWith('info host_symbol_') || l.startsWith('info host_picker_preview') ||
  l.startsWith('info prompt_pointer'))
for (const l of symLogs)
  check(!l.includes(work) && !l.includes(libs), 'absolute root leaked in symbol log: ' + l)
check(!symLogs.some(l => l.includes('dup_fn') || l.includes(env.SP_LONG)),
      'symbol name/query leaked in new symbol logs')
for (const f of [ 'polish.err', 'svc-main.err' ]) {
  const t = fs.readFileSync(path.join(dir, f), 'utf8')
  check(!t.includes(work) && !t.includes(libs), 'absolute root leaked in stderr ' + f)
}
console.log('test: symbol-polish main pointer/keyboard/truncation assertions PASS')
NODE

# ---------- light theme + zoomed overlay render ----------
cat >"$SP_DIR/theme.txt" <<SCRIPT
open-file $SP_WORK/src/main.c 4 3
command run workspace symbols
text dup_fn
workspace-symbol wait 5000
workspace-symbol status
key Escape
open-file $SP_WORK/src/long_use.c 1 8
command run goto definition
key Escape
open-file $SP_WORK/src/main.c 4 3
command run find references
references wait 5000
references status
key Escape
SCRIPT
run_sp_host theme "$SP_DIR/theme.txt" "$SP_DIR/theme-steps" "$SP_SOCK" "$SP_TOKEN" 2 "--theme light --size 20"
SP_DIR="$SP_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.SP_DIR
const lines = fs.readFileSync(path.join(dir, 'theme.out'), 'utf8').split('\n')
function fail(msg) { console.error('test: symbol-polish theme ' + msg); process.exit(1) }
const check = (c, m) => { if (!c) fail(m) }
check(lines.some(l => /^info host_theme theme=light source=flag$/.test(l)), 'light theme flag log missing')
check(lines.some(l => /^info host_ui_text kind=workspace-symbol text="Workspace symbols  \(5 symbols\)" source=render$/.test(l)),
      'light workspace header missing')
check(lines.some(l => /^info host_ui_text kind=references text="References  \(1 results\)" source=render$/.test(l)) ||
      lines.some(l => /^info host_ui_text kind=references text="References  \(2 results\)" source=render$/.test(l)),
      'light references header missing')
check(!lines.some(l => /^info script_step .* ok=0$/.test(l)), 'light theme script step failed')
for (const n of [ 4, 5, 8, 13 ]) {
  const p = path.join(dir, 'theme-steps', 'step-' + String(n).padStart(2, '0') + '.ppm')
  check(fs.existsSync(p) && fs.statSync(p).size > 1000, 'light theme PPM step missing ' + n)
}
const err = fs.readFileSync(path.join(dir, 'theme.err'), 'utf8')
check(!err.includes(process.env.SP_SECRET), 'light theme stderr leaked secret')
console.log('test: symbol-polish light-theme/zoom assertions PASS')
NODE

stop_sp_service main "$SP_RUNTIME"

# ---------- cold in-flight activation + references timeout no-op messages ----------
COLD_WORK="$SP_DIR/cold-work"
mkdir -p "$COLD_WORK/src"
i=0
while [ "$i" -lt 900 ]; do
  printf 'int cold_fn_%d(void) {\n  return %d;\n}\n' "$i" "$i" >"$COLD_WORK/src/f$i.c"
  i=$((i + 1))
done
COLD_RT="$SP_DIR/runtime-cold"
COLD_CACHE="$SP_DIR/cache-cold"
start_sp_service cold "$COLD_WORK" "$COLD_RT" "$COLD_CACHE" ctx-symbol-polish-cold
cat >"$SP_DIR/cold.txt" <<'SCRIPT'
workspace-symbol open
text cold_fn_899
key Enter
workspace-symbol wait 5000
workspace-symbol status
SCRIPT
run_sp_host cold "$SP_DIR/cold.txt" "$SP_DIR/cold-steps" "$COLD_RT/context.sock" "$COLD_RT/token" 0 ""
SP_DIR="$SP_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.SP_DIR
const lines = fs.readFileSync(path.join(dir, 'cold.out'), 'utf8').split('\n')
function fail(msg) { console.error('test: symbol-polish cold ' + msg); process.exit(1) }
const check = (c, m) => { if (!c) fail(m) }
function stepLine(n) {
  const l = lines.find(x => x.startsWith('info script_step index=' + n + ' '))
  if (!l) throw new Error('missing cold step ' + n)
  return l
}
const seq1 = Number(stepLine(1).match(/ seq=(\d+) /)[1])
check(lines.some(l => /^info host_workspace_symbol action=activate source=key selection=\d+ count=\d+ ok=0 response_ok=0 reason=searching no_mutation=1$/.test(l)),
      'in-flight workspace activate searching no-op missing')
check(lines.some(l => /^info host_yell .* text="workspace symbols: searching"$/.test(l)),
      'in-flight workspace searching yell missing')
check(lines.some(l => /^info host_symbol_wait kind=workspace-symbol ok=1 pending=0/.test(l)),
      'in-flight workspace wait did not complete')
check(!lines.some(l => / op=open-file /.test(l)), 'in-flight activate must not open')
const seq5 = Number(stepLine(5).match(/ seq=(\d+) /)[1])
check(seq1 === seq5, 'cold searching no-op changed seq')
console.log('test: symbol-polish in-flight searching message assertions PASS')
NODE
stop_sp_service cold "$COLD_RT"

COLD_RT2="$SP_DIR/runtime-cold2"
COLD_CACHE2="$SP_DIR/cache-cold2"
start_sp_service cold2 "$COLD_WORK" "$COLD_RT2" "$COLD_CACHE2" ctx-symbol-polish-cold2
cat >"$SP_DIR/cold-ref.txt" <<SCRIPT
references timeout 1
references run cold_fn_899 $COLD_WORK/src/f0.c
references wait 1000
references status
SCRIPT
run_sp_host cold2 "$SP_DIR/cold-ref.txt" "$SP_DIR/cold-ref-steps" "$COLD_RT2/context.sock" "$COLD_RT2/token" 0 ""
SP_DIR="$SP_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.SP_DIR
const lines = fs.readFileSync(path.join(dir, 'cold2.out'), 'utf8').split('\n')
function fail(msg) { console.error('test: symbol-polish cold-ref ' + msg); process.exit(1) }
const check = (c, m) => { if (!c) fail(m) }
function stepLine(n) {
  const l = lines.find(x => x.startsWith('info script_step index=' + n + ' '))
  if (!l) throw new Error('missing cold-ref step ' + n)
  return l
}
check(lines.some(l => /^info host_references action=result .* status=timed_out .*timed_out=1/.test(l)),
      'references timeout result missing: ' + lines.filter(l => l.includes('host_references')).join('\n'))
check(lines.some(l => /^info host_yell .* text="find references: timed out"$/.test(l)),
      'references timeout yell missing')
check(!lines.some(l => / op=open-file /.test(l)), 'timed-out references must not open')
const seq1 = Number(stepLine(1).match(/ seq=(\d+) /)[1])
const seq4 = Number(stepLine(4).match(/ seq=(\d+) /)[1])
check(seq1 === seq4, 'references timeout no-op changed seq')
console.log('test: symbol-polish references timeout message assertions PASS')
NODE
stop_sp_service cold2 "$COLD_RT2"

check_ppm_ink "$SP_STEPS/step-06.ppm" 800 400 100
check_ppm_ink "$SP_STEPS/step-22.ppm" 800 400 100
check_ppm_ink "$SP_STEPS/step-32.ppm" 800 400 100
check_ppm_ink "$SP_DIR/theme-steps/step-04.ppm" 800 400 100

echo "test: PASS native host symbol navigation polish (truncation/pointer parity/theme zoom/in-flight messages/PPM/no-leak)"
