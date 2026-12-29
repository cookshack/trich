#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 112. Code transcript pointer rows/actions:
#   click maps pane geometry to ServiceRow and selects via code-row row_id with
#   source=pointer; header/blank/no-row clicks consume with no mutation; cursor
#   is hand over actionable rows/chips and default over non-action code content,
#   header and blank; action chips on the
#   selected row activate specific actions (question Skip cancel, permission
#   once/always/reject, focus/action_index open-file exact line); double-click
#   activates once without double-activation; keyboard row keys still work.
C112_DIR="$TMP/codeclick"
C112_RUNTIME="$C112_DIR/runtime"
C112_WORK="$C112_DIR/work"
C112_SOCK="$C112_RUNTIME/context.sock"
C112_TOKEN="$C112_RUNTIME/token"
C112_FIXTURE="$SCRIPT_DIR/m6-row.events.jsonl"
mkdir -p "$C112_RUNTIME" "$C112_WORK"
chmod 700 "$C112_RUNTIME"
i=1
while [ "$i" -le 30 ]; do
  printf 'line %d\n' "$i"
  i=$((i + 1))
done >"$C112_WORK/parser.go"
cp "$C112_WORK/parser.go" "$C112_DIR/parser.before"
"$GO_WRAPPER" --service socket --runtime-dir "$C112_RUNTIME" \
  --work "$C112_WORK" --context-id ctx-host-codeclick --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$C112_FIXTURE" \
  >"$C112_DIR/svc.out" 2>"$C112_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$C112_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: codeclick service exited early" >&2
    cat "$C112_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C112_SOCK" ] || {
  echo "test: codeclick context socket did not appear" >&2
  cat "$C112_DIR/svc.err" >&2 || true
  exit 1
}
C112_TOKEN_VALUE=$(cat "$C112_TOKEN")
# Tabs were removed (156/157): service state is already single-area; no
# legacy op=tab prep is needed or accepted.

run_c112_host() {
  name=$1
  script=$2
  shift 2
  mkdir -p "$C112_DIR/$name-steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --socket "$C112_SOCK" --token-file "$C112_TOKEN" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$C112_DIR/$name-steps" --ppm "$C112_DIR/$name.ppm" \
    --width 800 --height 600 "$@" \
    >"$C112_DIR/$name.out" 2>"$C112_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: codeclick host $name exited $rc" >&2
    cat "$C112_DIR/$name.out" "$C112_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$C112_DIR/$name.err" || {
    echo "test: codeclick host $name missing ready stage" >&2
    cat "$C112_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$C112_DIR/$name.out"; then
    echo "test: codeclick host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$C112_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$C112_DIR/$name.out"; then
    echo "test: codeclick host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$C112_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Probe pane/viewport geometry once, then generate pointer scripts from it.
printf 'focus ses_main\n' >"$C112_DIR/probe.txt"
run_c112_host probe "$C112_DIR/probe.txt" --no-syntax
node - "$C112_DIR/probe.out" "$C112_DIR" <<'NODE'
const fs = require('fs')
const Path = require('path')
const [ outFile, dir ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp)
  throw new Error('missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) viewport_cols=(\d+) viewport_row_span=(\d+) active=(\d+)/gm) ]
const activePanes = panes.filter(x => x[8] === '1')
const p = activePanes[activePanes.length - 1] || panes[panes.length - 1]
if (!p)
  throw new Error('missing active pane geometry')
const flm = p[0].match(/first_line=(-?\d+)/)
const firstLine = flm ? Number(flm[1]) : 0
const vrow = (r) => r - firstLine
const px = Number(p[1])
const py = Number(p[2])
const pcols = Number(p[3])
const prows = Number(p[4])
const vprows = Number(p[6])
const hasTabs = prows > 1 && vprows < prows ? 1 : 0
// Non-interactive question-text row (transcript question detail) behaves like blank.
const blankRow = vrow(13)
const margin = 8 * scale
const x0 = margin + px * cell
// Code transcript text inset: box inset 2 + role border 3 + inner pad 8.
const textX0 = x0 + 13 * scale
const xAt = (col) => (textX0 + (col + 0.5) * cell) / scale
const yAt = (row) => (top + (py + hasTabs + row + 0.5) * lineH) / scale
const headerX = (x0 + (pcols - 6) * cell) / scale
const tabX = (textX0 + 4.5 * cell) / scale
const headerY = (top + 0.5 * lineH) / scale
const f = (n) => n.toFixed(3)
const write = (name, lines) => fs.writeFileSync(Path.join(dir, name), lines.join('\n') + '\n')

write('script-a.txt', [
  'focus ses_main',
  'click-at ' + f(headerX) + ' ' + f(headerY),
  'focus ses_main',
  'click active ' + blankRow + ' 1',
  'click-at ' + f(xAt(1)) + ' ' + f(yAt(blankRow)),
  'cursor-probe ' + f(xAt(1)) + ' ' + f(yAt(0)),
  'cursor-probe ' + f(tabX) + ' ' + f(headerY),
  'cursor-probe ' + f(xAt(1)) + ' ' + f(yAt(blankRow)),
  'click active ' + vrow(6) + ' 1',
  'cursor-probe ' + f(xAt(1)) + ' ' + f(yAt(vrow(6))),
  'click active ' + vrow(8) + ' 1',
  'key ]',
  'key [',
])
write('script-b.txt', [
  'focus ses_main',
  'click active ' + vrow(11) + ' 1',
  'click active ' + vrow(11) + ' 38',
  // Cancelled question record part inserts 6 transcript rows before permissions.
  'click active ' + vrow(16) + ' 1',
  'click active ' + vrow(16) + ' 60',
  'click active ' + vrow(15) + ' 1',
  'click active ' + vrow(15) + ' 50',
  'click active ' + vrow(14) + ' 1',
  'click active ' + vrow(14) + ' 42',
  'click active ' + vrow(7) + ' 1',
  'click active ' + vrow(14) + ' 1',
  'click active ' + vrow(14) + ' 2',
])
write('script-c.txt', [
  'focus ses_main',
  'double-click-at ' + f(xAt(1)) + ' ' + f(yAt(vrow(6))),
  'focus ses_sub',
  'click active 3 1',
  'double-click-at ' + f(xAt(1)) + ' ' + f(yAt(3)),
  'click active 3 40',
])
write('script-d.txt', [
  'focus ses_main',
  'click active ' + vrow(5) + ' 1',
  'cursor-probe ' + f(xAt(1)) + ' ' + f(yAt(vrow(5))),
])
NODE

run_c112_host a "$C112_DIR/script-a.txt" --no-syntax
node - "$C112_DIR/a.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], pointers: [], cursors: [], rows: [], rrows: [], responses: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info code_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], pointers: [], cursors: [], rows: [], rrows: [], responses: [] }
    }
  }
}
function fail(msg) { console.error('test: codeclick A ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 13; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Area tab-bar/blank/no-row clicks are consumed with no code-row request/mutation.
none(step(2).reqs, /op=code-row /, 'step 2')
if (step(2).pointers.length) fail('step 2 area-tab-bar click reached code pointer: ' + JSON.stringify(step(2).pointers))
if (step(3).pointers.length) fail('step 3 focus restore reached code pointer: ' + JSON.stringify(step(3).pointers))
for (const n of [ 4, 5 ]) {
  none(step(n).reqs, /op=code-row /, 'step ' + n)
  one(step(n).pointers, /^info code_pointer action=noop source=pointer view=view-1 pane=pane-0 row=-?\d+ row_id="[^"]*" click=1 action_index=-1 op="" reason=(header|no_row|question_block) no_mutation=1$/, 'step ' + n)
}
// Cursor probe: hand over actionable rows and clickable tab-strip/rows, default over blank.
one(step(6).cursors, /^info host_cursor kind=pointer .* source=probe /, 'step 6')
one(step(7).cursors, /^info host_cursor kind=pointer .* source=probe /, 'step 7')
one(step(8).cursors, /^info host_cursor kind=default .* source=probe /, 'step 8')
one(step(10).cursors, /^info host_cursor kind=pointer .* source=probe /, 'step 10')
// Single click selects by row_id with source=pointer, moving the highlight.
one(step(9).reqs, /op=code-row .*fields="action":"select","row_id":"part:call_diff:diff:5"$/, 'step 9')
one(step(9).pointers, /^info code_pointer action=select source=pointer view=view-1 pane=pane-0 row=6 row_id="part:call_diff:diff:5" click=1 /, 'step 9')
one(step(9).rrows, /action=select row=6 row_id=part:call_diff:diff:5 row_kind=diff-add/, 'step 9')
one(step(9).rows, /row=6 row_id=part:call_diff:diff:5 kind=diff-add .*selected=1/, 'step 9')
one(step(11).reqs, /op=code-row .*fields="action":"select","row_id":"permission:perm_1"$/, 'step 11')
one(step(11).pointers, /^info code_pointer action=select source=pointer .* row=8 row_id="permission:perm_1" /, 'step 11')
one(step(11).rrows, /action=select row=8 row_id=permission:perm_1 row_kind=permission/, 'step 11')
// Keyboard row navigation remains unchanged after pointer selection.
one(step(12).reqs, /op=code-row .*fields="action":"move","delta":1$/, 'step 12')
one(step(12).rrows, /action=move row=9 row_id=permission:perm_2 row_kind=permission/, 'step 12')
one(step(13).reqs, /op=code-row .*fields="action":"move","delta":-1$/, 'step 13')
one(step(13).rrows, /action=move row=8 row_id=permission:perm_1 row_kind=permission/, 'step 13')
NODE
for f in 01 02 09 11 12 13; do
  check_ppm_ink "$C112_DIR/a-steps/step-$f.ppm" 800 600 50
done
if cmp -s "$C112_DIR/a-steps/step-08.ppm" "$C112_DIR/a-steps/step-09.ppm"; then
  echo "test: codeclick A row select PPM did not change" >&2
  exit 1
fi
if cmp -s "$C112_DIR/a-steps/step-10.ppm" "$C112_DIR/a-steps/step-11.ppm"; then
  echo "test: codeclick A second row select PPM did not change" >&2
  exit 1
fi
if cmp -s "$C112_DIR/a-steps/step-11.ppm" "$C112_DIR/a-steps/step-12.ppm"; then
  echo "test: codeclick A pointer-to-keyboard selection PPM did not change" >&2
  exit 1
fi
if grep '^info code_pointer action=select ' "$C112_DIR/a.out" | grep -vq 'source=pointer'; then
  echo "test: codeclick A selection log missing source=pointer" >&2
  exit 1
fi
echo "test: PASS 112 code pointer select/no-op/cursor/keyboard/PPM"

run_c112_host b "$C112_DIR/script-b.txt" --no-syntax
node - "$C112_DIR/b.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], pointers: [], rrows: [], rows: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info code_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info service_row ')) pending.rows.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], pointers: [], rrows: [], rows: [] }
    }
  }
}
function fail(msg) { console.error('test: codeclick B ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 12; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Question row Skip chip sends the existing code-question cancel path.
one(step(2).reqs, /op=code-row .*fields="action":"select","row_id":"question:form_1"$/, 'step 2')
one(step(2).pointers, /^info code_pointer action=select source=pointer .* row=11 row_id="question:form_1" /, 'step 2')
one(step(3).pointers, /^info code_pointer action=activate source=pointer .* row=11 row_id="question:form_1" .* action_index=0 op="code-question" /, 'step 3')
one(step(3).reqs, /op=code-question .*fields="session":"ses_main","form_id":"form_1","cancel":true$/, 'step 3')
none(step(3).reqs, /op=code-row /, 'step 3')
// Permission action chips select non-primary actions and send code-permission.
one(step(4).reqs, /op=code-row .*fields="action":"select","row_id":"permission:perm_3"$/, 'step 4')
one(step(5).pointers, /^info code_pointer action=activate source=pointer .* row=16 row_id="permission:perm_3" .* action_index=2 op="code-permission" /, 'step 5')
one(step(5).reqs, /op=code-permission .*fields="session":"ses_main","request_id":"perm_3","decision":"reject"$/, 'step 5')
one(step(6).reqs, /op=code-row .*fields="action":"select","row_id":"permission:perm_2"$/, 'step 6')
one(step(7).pointers, /^info code_pointer action=activate source=pointer .* row=15 row_id="permission:perm_2" .* action_index=1 op="code-permission" /, 'step 7')
one(step(7).reqs, /op=code-permission .*fields="session":"ses_main","request_id":"perm_2","decision":"always"$/, 'step 7')
one(step(8).reqs, /op=code-row .*fields="action":"select","row_id":"permission:perm_1"$/, 'step 8')
one(step(9).pointers, /^info code_pointer action=activate source=pointer .* row=14 row_id="permission:perm_1" .* action_index=0 op="code-permission" /, 'step 9')
one(step(9).reqs, /op=code-permission .*fields="session":"ses_main","request_id":"perm_1","decision":"once"$/, 'step 9')
// Move selection off the auto-clamped question row, then select it by click
// and click it again to run code-row activate once (focus fallback, no
// code-question request).
one(step(10).reqs, /op=code-row .*fields="action":"select","row_id":"part:call_diff:out"$/, 'step 10')
one(step(11).reqs, /op=code-row .*fields="action":"select","row_id":"question:form_2"$/, 'step 11')
one(step(12).reqs, /op=code-row .*fields="action":"activate"$/, 'step 12')
none(step(12).reqs, /op=code-question /, 'step 12')
one(step(12).rrows, /session=ses_main action=activate row=14 row_id=question:form_2 row_kind=question row_action=focus .*focus=view-1/, 'step 12')
NODE
for f in 01 02 03 05 07 09 11 12; do
  check_ppm_ink "$C112_DIR/b-steps/step-$f.ppm" 800 600 50
done
if cmp -s "$C112_DIR/b-steps/step-01.ppm" "$C112_DIR/b-steps/step-02.ppm"; then
  echo "test: codeclick B question selection PPM did not change" >&2
  exit 1
fi
if cmp -s "$C112_DIR/b-steps/step-02.ppm" "$C112_DIR/b-steps/step-03.ppm"; then
  echo "test: codeclick B question Skip removal PPM did not change" >&2
  exit 1
fi
if cmp -s "$C112_DIR/b-steps/step-04.ppm" "$C112_DIR/b-steps/step-05.ppm"; then
  echo "test: codeclick B permission click PPM did not change" >&2
  exit 1
fi
echo "test: PASS 112 code question/permission action chips"

run_c112_host c "$C112_DIR/script-c.txt" --no-syntax
node - "$C112_DIR/c.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], pointers: [], rrows: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info code_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], pointers: [], rrows: [] }
    }
  }
}
function fail(msg) { console.error('test: codeclick C ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function count(list, re) { return list.filter(l => re.test(l)).length }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
for (let n = 1; n <= 6; n++) {
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
}
// Double-click unselected diff row selects then activates open-file exactly once.
if (count(step(2).reqs, /op=code-row /) !== 2)
  fail('step 2 expected select+activate exactly 2 code-row requests: ' + JSON.stringify(step(2).reqs))
one(step(2).reqs, /op=code-row .*fields="action":"select","row_id":"part:call_diff:diff:5"$/, 'step 2')
one(step(2).reqs, /op=code-row .*fields="action":"activate"$/, 'step 2')
if (count(step(2).rrows, /action=activate /) !== 1)
  fail('step 2 double-click activated more than once: ' + JSON.stringify(step(2).rrows))
one(step(2).rrows, /action=activate row=6 row_id=part:call_diff:diff:5 row_kind=diff-add row_action=open-file path="parser.go" line=25 col=1 focus=view-3 opened_view_id=view-3 point_line=24 point_col=0/, 'step 2')
if (!/focus=view-3 .*active_kind=editable active_title="parser.go"/.test(step(2).line))
  fail('step 2 did not focus parser.go: ' + step(2).line)
// Subagent tool-error row: double-click selected row activates focus once, and
// the second click of the double-click is consumed as a no-op.
one(step(4).reqs, /op=code-row .*fields="action":"select","row_id":"part:call_sub_err:tool-error"$/, 'step 4')
if (count(step(5).reqs, /op=code-row /) !== 1)
  fail('step 5 expected exactly 1 code-row request: ' + JSON.stringify(step(5).reqs))
one(step(5).reqs, /op=code-row .*fields="action":"activate"$/, 'step 5')
if (count(step(5).rrows, /action=activate /) !== 1)
  fail('step 5 double-click on selected row activated more than once: ' + JSON.stringify(step(5).rrows))
one(step(5).rrows, /action=activate row=3 row_id=part:call_sub_err:tool-error row_kind=tool-error row_action=focus .*focus=view-2/, 'step 5')
one(step(5).pointers, /^info code_pointer action=noop source=pointer .* reason=double_click_consumed no_mutation=1$/, 'step 5')
none(step(5).reqs, /op=code-permission |op=code-question |op=open-file /, 'step 5')
// Clicking the rendered Focus session chip activates action_index 0 via
// code-row activate, using the same focus path.
one(step(6).pointers, /^info code_pointer action=activate source=pointer .* row=3 row_id="part:call_sub_err:tool-error" .* action_index=0 op="focus" /, 'step 6')
one(step(6).reqs, /op=code-row .*fields="action":"activate","row_id":"part:call_sub_err:tool-error","action_index":0$/, 'step 6')
one(step(6).rrows, /action=activate row=3 row_id=part:call_sub_err:tool-error row_kind=tool-error row_action=focus .*focus=view-2/, 'step 6')
NODE
for f in 01 02 03 04 05 06; do
  check_ppm_ink "$C112_DIR/c-steps/step-$f.ppm" 800 600 50
done
if cmp -s "$C112_DIR/c-steps/step-01.ppm" "$C112_DIR/c-steps/step-02.ppm"; then
  echo "test: codeclick C double-click activate open PPM did not change" >&2
  exit 1
fi
if cmp -s "$C112_DIR/c-steps/step-02.ppm" "$C112_DIR/c-steps/step-03.ppm"; then
  echo "test: codeclick C focus subagent PPM did not change" >&2
  exit 1
fi
if cmp -s "$C112_DIR/c-steps/step-03.ppm" "$C112_DIR/c-steps/step-04.ppm"; then
  echo "test: codeclick C tool-error selection PPM did not change" >&2
  exit 1
fi
echo "test: PASS 112 code double-click/action_index/focus no-double-activation"

# Windowed view negotiation keeps the same Code pointer row mapping.
run_c112_host d "$C112_DIR/script-d.txt" --no-syntax --windowed-view
node - "$C112_DIR/d.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], pointers: [], cursors: [], rrows: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info code_pointer ')) pending.pointers.push(line)
  else if (line.startsWith('info host_cursor ')) pending.cursors.push(line)
  else if (line.startsWith('info service_response_row ')) pending.rrows.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], pointers: [], cursors: [], rrows: [] }
    }
  }
}
function fail(msg) { console.error('test: codeclick D ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-4)))
}
for (let n = 1; n <= 3; n++)
  if (!/response_ok=1 /.test(step(n).line))
    fail('step ' + n + ' response_ok mismatch: ' + step(n).line)
one(step(2).reqs, /op=code-row .*fields="action":"select","row_id":"part:call_diff:diff:4"$/, 'step 2')
one(step(2).pointers, /^info code_pointer action=select source=pointer view=view-1 pane=pane-0 row=5 row_id="part:call_diff:diff:4" /, 'step 2')
one(step(2).rrows, /action=select row=5 row_id=part:call_diff:diff:4 row_kind=diff-del/, 'step 2')
one(step(3).cursors, /^info host_cursor kind=pointer .* source=probe /, 'step 3')
NODE
check_ppm_ink "$C112_DIR/d-steps/step-02.ppm" 800 600 50
if cmp -s "$C112_DIR/d-steps/step-01.ppm" "$C112_DIR/d-steps/step-02.ppm"; then
  echo "test: codeclick D windowed row select PPM did not change" >&2
  exit 1
fi
echo "test: PASS 112 code windowed view pointer select"

if ! cmp -s "$C112_WORK/parser.go" "$C112_DIR/parser.before"; then
  echo "test: codeclick open-file activation mutated parser.go" >&2
  diff -u "$C112_DIR/parser.before" "$C112_WORK/parser.go" >&2 || true
  exit 1
fi
if grep -Fq "$C112_TOKEN_VALUE" "$C112_DIR"/*.out "$C112_DIR"/*.err \
   "$C112_DIR"/svc.* "$C112_WORK/parser.go" 2>/dev/null; then
  echo "test: codeclick capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: codeclick context died after host detach" >&2; exit 1; }
cat >"$C112_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$C112_SOCK" --token-file "$C112_TOKEN" --role command \
  --session ses_c112_quit <"$C112_DIR/quit.jsonl" \
  >"$C112_DIR/quit.out" 2>"$C112_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: codeclick service quit exit want 0 got $rc" >&2
  cat "$C112_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$C112_SOCK" ] && [ ! -e "$C112_TOKEN" ] || {
  echo "test: codeclick service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS 112 Code clickable rows/action chips/cursor/double-click/PPM under Weston"

# Unknown/new action ops in a service payload no-op safely with a bounded log
# and no window request (small fake service with one future-op action row).
C112_FAKE_DIR="$C112_DIR/fake"
C112_FAKE_SOCK="$C112_FAKE_DIR/context.sock"
C112_FAKE_TOKEN="$C112_FAKE_DIR/token"
C112_FAKE_LOG="$C112_FAKE_DIR/requests.jsonl"
mkdir -p "$C112_FAKE_DIR"
printf 'fake-token-codeclick-0123456789\n' >"$C112_FAKE_TOKEN"
chmod 600 "$C112_FAKE_TOKEN"
cat >"$C112_FAKE_DIR/fake-service.mjs" <<'EOF'
import Net from 'node:net'
import Fs from 'node:fs'
const [ sock, tokenFile, logFile ] = process.argv.slice(2)
try { Fs.unlinkSync(sock) } catch {}
const log = Fs.createWriteStream(logFile, { flags: 'a' })
function respond(s, obj) { s.write(JSON.stringify(obj) + '\n') }
function codeView() {
  const text = 'Unknown action row'
  const rows = [ {
    row: 0, id: 'row-a', kind: 'tool', text,
    cells: [ { text, kind: 'tool', x: 0, cols: text.length } ],
    actions: [ { op: 'future-op', label: 'Future' } ],
  } ]
  return {
    seq: 1, size: { cols: 80, rows: 20 },
    buffer: { name: 'Code: Unknown', modified: 0, point: 0 },
    point: { offset: 0, line: 0, col: 0 }, cursor: { x: 0, y: 0 },
    visible_lines: [ text ], view_schema: 1,
    layout: { active_pane: 'pane-0', focus: 'view-0',
      tabs: [ { id: 'tab-0', view: 'view-0', title: 'Code: Unknown', kind: 'external-stream' } ],
      active_tab: 'tab-0', active_tab_index: 0,
      root: {
        kind: 'pane', id: 'pane-0', rect: { x: 0, y: 1, cols: 80, rows: 19 },
        view: 'view-0', scroll: { x: 0, y: 0 },
        viewport: { cols: 80, rows: 19, first_line: 0 }
      } },
    views: [ {
      id: 'view-0', kind: 'external-stream', surface: 'code-session',
      title: 'Code: Unknown', editable: false, line_count: 1, lines: [ text ],
      rows, cursor: { kind: 'row', row: 0, row_id: 'row-a' },
      selection: { kind: 'row', row: 0, row_id: 'row-a' },
      external: { session_id: 'ses_fake', status: 'idle', lane: 'main', lane_kind: 'main' },
      actions: [],
    } ],
    domain: { attention: [], sessions: [] },
  }
}
const server = Net.createServer((s) => {
  let buf = ''
  s.on('data', (chunk) => {
    buf += chunk.toString('utf8')
    for (;;) {
      const nl = buf.indexOf('\n')
      if (nl < 0) break
      const line = buf.slice(0, nl)
      buf = buf.slice(nl + 1)
      if (!line.trim()) continue
      const req = JSON.parse(line)
      log.write(JSON.stringify({ op: req.op, id: req.id }) + '\n')
      const base = { v: 1, id: req.id, type: 'response', ok: true }
      if (req.op === 'hello') {
        const token = Fs.readFileSync(tokenFile, 'utf8').trim()
        if (req.token !== token) {
          respond(s, { ...base, ok: false, code: 'bad_token', error: 'denied' })
          continue
        }
        respond(s, { ...base, protocol: 'trich-context', protocol_version: 1,
          capabilities: [ 'hello', 'view', 'state', 'frame', 'subscribe' ],
          view_schema: 1 })
      } else if (req.op === 'view') {
        respond(s, { ...base, view: codeView() })
      } else if (req.op === 'subscribe') {
        respond(s, { ...base, subscriber: 'sub-0', seq: 1 })
      } else {
        respond(s, { ...base, seq: 1 })
      }
    }
  })
  s.on('error', () => {})
})
server.listen(sock, () => { Fs.chmodSync(sock, 0o600) })
process.on('SIGTERM', () => {
  server.close()
  try { Fs.unlinkSync(sock) } catch {}
  process.exit(0)
})
EOF
printf 'click active 0 23\n' >"$C112_FAKE_DIR/script.txt"
node "$C112_FAKE_DIR/fake-service.mjs" "$C112_FAKE_SOCK" "$C112_FAKE_TOKEN" \
  "$C112_FAKE_LOG" >"$C112_FAKE_DIR/svc.out" 2>"$C112_FAKE_DIR/svc.err" &
C112_FAKE_PID=$!
i=0
while [ ! -S "$C112_FAKE_SOCK" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$C112_FAKE_SOCK" ] || {
  echo "test: codeclick fake service socket did not appear" >&2
  cat "$C112_FAKE_DIR/svc.err" >&2 || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
  --socket "$C112_FAKE_SOCK" --token-file "$C112_FAKE_TOKEN" --role edit \
  --exit-after-ready --script "$C112_FAKE_DIR/script.txt" \
  --ppm "$C112_FAKE_DIR/fake.ppm" --width 800 --height 400 --no-syntax \
  >"$C112_FAKE_DIR/host.out" 2>"$C112_FAKE_DIR/host.err"
frc=$?
set -e
kill -TERM "$C112_FAKE_PID" 2>/dev/null || true
wait "$C112_FAKE_PID" 2>/dev/null || true
if [ "$frc" -ne 0 ]; then
  echo "test: codeclick unknown-action host exited $frc" >&2
  cat "$C112_FAKE_DIR/host.out" "$C112_FAKE_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^info code_pointer action=noop source=pointer view=view-0 pane=pane-0 row=0 row_id="row-a" click=1 action_index=0 op="future-op" reason=unknown_action no_mutation=1$' \
  "$C112_FAKE_DIR/host.out" || {
  echo "test: codeclick unknown action no-op log missing/mismatch" >&2
  grep '^info code_pointer ' "$C112_FAKE_DIR/host.out" >&2 || true
  cat "$C112_FAKE_DIR/host.out" >&2 || true
  exit 1
}
if grep -q 'op=code-row\|"op":"code-row"\|"op":"code-permission"\|"op":"code-question"\|"op":"open-file"' \
   "$C112_FAKE_DIR/host.out" "$C112_FAKE_LOG"; then
  echo "test: codeclick unknown action sent a mutating request" >&2
  cat "$C112_FAKE_DIR/host.out" "$C112_FAKE_LOG" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$C112_FAKE_DIR/host.out"; then
  echo "test: codeclick unknown action saw failed service response" >&2
  grep '^info service_response .*ok=0' "$C112_FAKE_DIR/host.out" >&2 || true
  exit 1
fi
echo "test: PASS 112 code unknown action op no-op/no-mutation"
