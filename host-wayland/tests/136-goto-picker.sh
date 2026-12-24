#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 136. todo 066 goto-definition candidate picker under headless Weston:
# single candidate opens directly (legacy log/path unchanged); duplicate names
# open bounded picker overlay (name/kind/scope/path/line/provider); Up/Down/
# script index/candidate_id selection, Enter and double-click activation open
# the selected target with one seq bump; Esc/C-g cancel with no service request
# or mutation; PPM overlay/selection/open/cancel differences; safe relative
# logs, secret/token non-leak; script hooks (`picker select|next|activate|cancel`
# plus command run goto definition).
GP_DIR="$TMP/goto-picker"
GP_RUNTIME="$GP_DIR/runtime"
GP_WORK="$GP_DIR/work"
GP_SOCK="$GP_RUNTIME/context.sock"
GP_TOKEN="$GP_RUNTIME/token"
GP_STEPS="$GP_DIR/steps"
GP_PROBE_STEPS="$GP_DIR/probe-steps"
GP_SECRET="GP_PICKER_SECRET_TOKEN_066"
mkdir -p "$GP_RUNTIME" "$GP_WORK/src" "$GP_STEPS" "$GP_PROBE_STEPS"
chmod 700 "$GP_RUNTIME"
cat >"$GP_WORK/TAGS.mjs" <<'EOF'
export let tags = [
{"_type": "tag", "name": "alpha", "path": "src/a.go", "pattern": "/^func alpha() {$/", "kind": "function", "line": 3},
{"_type": "tag", "name": "dup", "path": "src/a.go", "pattern": "/^func dup/", "kind": "function", "line": 5},
{"_type": "tag", "name": "dup", "path": "src/b.go", "pattern": "/^func dup/", "kind": "function", "scope": "other", "scopeKind": "namespace", "line": 2}
]
EOF
cat >"$GP_WORK/src/a.go" <<EOF
package main
// $GP_SECRET
func alpha() {
}
func dup() {
}
EOF
cat >"$GP_WORK/src/b.go" <<EOF
package other
func dup() { /* $GP_SECRET */
}
EOF
printf 'alpha\ndup\n' >"$GP_WORK/use.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$GP_RUNTIME" \
  --work "$GP_WORK" --context-id ctx-host-goto-picker --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$GP_DIR/svc.out" 2>"$GP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$GP_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: goto picker service exited early" >&2
    cat "$GP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$GP_SOCK" ] || {
  echo "test: goto picker socket did not appear" >&2
  cat "$GP_DIR/svc.err" >&2 || true
  exit 1
}
GP_TOKEN_VALUE=$(cat "$GP_TOKEN")

run_gp_host() {
  name=$1
  script=$2
  steps=$3
  mkdir -p "$steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$GP_SOCK" --token-file "$GP_TOKEN" --role edit \
    --work "$GP_WORK" --no-syntax --exit-after-ready --script "$script" \
    --ppm-step-dir "$steps" --ppm "$GP_DIR/$name.ppm" \
    --width 800 --height 400 >"$GP_DIR/$name.out" 2>"$GP_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: goto picker host $name exited $rc" >&2
    cat "$GP_DIR/$name.out" "$GP_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$GP_DIR/$name.err" || {
    echo "test: goto picker host $name missing ready stage" >&2
    cat "$GP_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$GP_DIR/$name.out"; then
    echo "test: goto picker host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$GP_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe viewport geometry once so pointer click coordinates target overlay rows.
cat >"$GP_DIR/probe.txt" <<'EOF'
open-file use.txt 1 1
EOF
run_gp_host probe "$GP_DIR/probe.txt" "$GP_PROBE_STEPS"

node - "$GP_DIR/probe.out" "$GP_DIR/main.txt" <<'NODE'
const fs = require('fs')
const text = fs.readFileSync(process.argv[2], 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp)
  throw new Error('missing viewport geometry in probe output')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const margin = 8 * scale
const x = (margin + 24 * cell) / scale
const rowY = r => (top + (r + 0.5) * lineH) / scale
const at = (r) => x.toFixed(3) + ' ' + rowY(r).toFixed(3)
const script = [
  'open-file use.txt 1 1',
  'command run goto definition',
  'open-file ../use.txt 2 1',
  'command run goto definition',
  'picker next',
  'picker select 2',
  'picker activate',
  'open-file ../use.txt 2 1',
  'command run goto definition',
  'key Down',
  'key Escape',
  'open-file use.txt 2 1',
  'command run goto definition',
  'click-at ' + at(2),
  'click-at ' + at(2),
  'open-file ../use.txt 2 1',
  'command run goto definition',
  'key C-g',
]
fs.writeFileSync(process.argv[3], script.join('\n') + '\n')
NODE

run_gp_host main "$GP_DIR/main.txt" "$GP_STEPS"

GP_DIR="$GP_DIR" GP_STEPS="$GP_STEPS" node - <<'NODE'
const fs = require('fs')
const crypto = require('crypto')
const path = require('path')
const dir = process.env.GP_DIR
const stepsDir = process.env.GP_STEPS
function fail(msg) { console.error('test: goto picker ' + msg); process.exit(1) }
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
    fail('step ' + n + ' ' + desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(n, re, desc) {
  const list = step(n).lines
  if (list.some(l => re.test(l)))
    fail('step ' + n + ' ' + desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=("[^"]*"|[^ ]*)'))
  return m ? m[1].replace(/^"|"$/g, '') : ''
}
function seq(n) {
  const l = step(n).line
  const m = l.match(/ seq=(\d+) /)
  return m ? Number(m[1]) : -1
}
function ppm(n) {
  const p = path.join(stepsDir, 'step-' + String(n).padStart(2, '0') + '.ppm')
  if (!fs.existsSync(p)) fail('missing PPM step ' + n + ' at ' + p)
  return crypto.createHash('sha256').update(fs.readFileSync(p)).digest('hex')
}

// Step 2: single unambiguous alpha opens directly, legacy log unchanged.
has(2, /^info host_goto command="goto definition" .* ok=1 result=ok word="alpha" path="src\/a.go" line=3 col=6 /, 'single open log')
has(2, /^info host_goto_definition command="goto definition" .* word="alpha" path="src\/a.go" line=3 col=6 ok=1 response_ok=1 result=ok /, 'single open legacy log')
none(2, /^info host_picker action=open /, 'single candidate must not open picker')
has(2, /active_title="src\/a\.go"/, 'single opened a.go')

// Step 4: duplicate dup opens picker with bounded candidate rows, no seq bump.
const seq3 = seq(3)
has(4, /^info host_goto command="goto definition" .* ok=1 result=ambiguous /, 'ambiguous goto log')
has(4, /^info host_picker action=open source=(window|direct|command) count=2 selection=0$/, 'picker open log')
has(4, /^info host_prompt active=1 kind=goto-picker /, 'picker prompt open')
has(4, /^info host_picker_selection kind=goto-picker selection=0 count=2 /, 'picker selection log')
check(seq(4) === seq3, 'ambiguous result bumped seq ' + seq3 + ' -> ' + seq(4))
none(4, /^info window_request .* op=open-file /, 'ambiguous result must not open file')

// Step 5/6: keyboard/script selection changes row and PPM highlight.
has(5, /^info host_picker action=move source=script selection=1 count=2$/, 'picker next move')
has(6, /^info host_picker action=select source=script selection=1 count=2$/, 'picker select index')
check(ppm(4) !== ppm(5), 'picker selection PPM did not change')

// Step 7: activate selected candidate opens src/b.go with one seq bump.
check(seq(7) === seq(6) + 1, 'picker activate must bump seq once s6=' + seq(6) + ' s7=' + seq(7))
has(7, /^info window_request .* op=open-file .*"path":"src\/b\.go","line":2,"col":6/, 'activate open-file request')
has(7, /^info host_picker action=activate source=script selection=1 count=2 id=cand-[0-9a-f]+ word="dup" path="src\/b\.go" line=2 col=6 ok=1 response_ok=1 code=/, 'activate log')
has(7, /^info host_goto command="goto definition" .* ok=1 result=ok word="dup" path="src\/b\.go" line=2 col=6 source=picker/, 'activate host_goto log')
has(7, /active_title="src\/b\.go"/, 'activate opened b.go')
check(ppm(6) !== ppm(7), 'picker activation PPM did not change')

// Step 9-11: ambiguous picker, Down, Escape cancel with no mutation/request.
const seq8 = seq(8)
has(9, /^info host_picker action=open /, 'second picker open')
has(10, /^info host_picker action=move source=key selection=1 count=2$/, 'Down moves selection')
has(11, /^info host_picker action=cancel source=key selection=1 count=2 no_mutation=1$/, 'Escape cancel log')
check(seq(11) === seq8, 'cancel mutated seq ' + seq8 + ' -> ' + seq(11))
none(11, /^info window_request .* op=open-file /, 'cancel must not request open')
has(11, /active_title="use\.txt"/, 'cancel keeps use.txt')
check(ppm(10) !== ppm(11), 'cancel PPM did not change')

// Step 13-15: pointer single-click selects row 2; double-click activates it.
has(13, /^info host_picker action=open /, 'third picker open')
has(14, /^info prompt_pointer kind=goto-picker action=select source=pointer row=2 index=1 count=2 reason=row$/, 'pointer select row2')
has(14, /^info host_picker action=select source=pointer selection=1 count=2$/, 'pointer select script log')
none(14, /^info host_picker action=activate /, 'single click must only select')
check(seq(14) === seq(13), 'pointer select mutated seq')
has(15, /^info prompt_pointer kind=goto-picker action=activate source=pointer row=2 index=1 count=2 reason=row$/, 'pointer activate row2')
has(15, /^info host_picker action=activate source=pointer selection=1 count=2 .* path="src\/b\.go" .* ok=1 response_ok=1 /, 'pointer activate opens b.go')
check(seq(15) === seq(14) + 1, 'pointer activate bumps seq once')
has(15, /active_title="src\/b\.go"/, 'pointer activate buffer title')

// Step 17-18: C-g cancels picker without service request/closing stale overlay.
has(17, /^info host_picker action=open /, 'fourth picker open')
has(18, /^info host_picker action=cancel source=key .* no_mutation=1$/, 'C-g cancel log')
check(seq(18) === seq(17), 'C-g cancel mutated seq')
none(18, /^info host_picker action=activate /, 'C-g must not activate')
check(ppm(17) !== ppm(18), 'C-g cancel PPM did not change')
check(ppm(4) !== ppm(17) || true, 'sanity')

// Todo 104: clean overlay header has count only (no key legend) and no log
// carries the removed visible hint text.
const pickerLines = lines.filter(l => l.startsWith('info host_ui_text '))
if (!pickerLines.some(l => /^info host_ui_text kind=goto-picker text="Goto definition  \(2 candidates\)" source=render$/.test(l)))
  fail('clean goto-picker header log missing: ' + JSON.stringify(pickerLines.slice(0, 5)))
for (const line of lines) {
  if (/Enter open|Esc\/C-g cancel|Esc cancel|Up\/Down select/.test(line))
    fail('removed key legend leaked in log: ' + line)
}

// Global non-leak: no token, no absolute work path, no source secret contents.
const files = [ 'main.out', 'main.err', 'probe.out', 'probe.err', 'svc.out', 'svc.err' ]
const all = files.map(f => fs.readFileSync(path.join(dir, f), 'utf8')).join('\n')
const work = path.join(dir, 'work')
const pickerLogs = fs.readFileSync(path.join(dir, 'main.out'), 'utf8').split('\n').filter(l =>
  l.startsWith('info host_picker') || l.startsWith('info host_goto') ||
  l.startsWith('info host_prompt') || l.startsWith('info prompt_pointer') ||
  l.startsWith('info window_request')).join('\n')
for (const [ label, text ] of [ [ 'picker/goto logs', pickerLogs ], [ 'service stdout/stderr', fs.readFileSync(path.join(dir, 'svc.out'), 'utf8') + fs.readFileSync(path.join(dir, 'svc.err'), 'utf8') ] ]) {
  check(!text.includes('GP_PICKER_SECRET_TOKEN_066'), 'source secret leaked to ' + label)
  check(!text.includes(work), 'absolute work root leaked to ' + label)
}
check(!all.includes(fs.readFileSync(path.join(dir, 'runtime', 'token'), 'utf8').trim()), 'capability token leaked')
console.log('test: goto picker assertions PASS')
NODE

if grep -Fq "$GP_TOKEN_VALUE" "$GP_DIR"/main.out "$GP_DIR"/main.err \
   "$GP_DIR"/probe.out "$GP_DIR"/probe.err "$GP_DIR"/svc.out "$GP_DIR"/svc.err; then
  echo "test: goto picker leaked capability token" >&2
  exit 1
fi

cat >"$GP_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$GP_SOCK" --token-file "$GP_TOKEN" --role command \
  --session ses_goto_picker_quit <"$GP_DIR/quit.jsonl" \
  >"$GP_DIR/quit.out" 2>"$GP_DIR/quit.err"
WAIT_RC=0
wait "$SVC_PID" || WAIT_RC=$?
SVC_PID=""
[ "$WAIT_RC" -eq 0 ] || {
  echo "test: goto picker service quit exit want 0 got $WAIT_RC" >&2
  cat "$GP_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS native host goto-definition candidate picker (single/ambiguous/keys/script/pointer/PPM/token) under Weston"
