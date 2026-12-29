#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- modified-buffer indication (Trich modeline save icon) ----------------
# Core: clean/modified/undo logs and topbar stays plain status text (no icon/[+]).
MODIND_CORE_TEXT="modind core 0123"
run_modind_core() {
  mi_name=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 20 "$BIN" \
    --text "$MODIND_CORE_TEXT" --exit-after-ready --width 800 --height 200 \
    --ppm "$TMP/modind-core-$mi_name.ppm" "$@" \
    >"$TMP/modind-core-$mi_name.out" 2>"$TMP/modind-core-$mi_name.err"
  mi_rc=$?
  set -e
  if [ "$mi_rc" -ne 0 ]; then
    echo "test: modind core $mi_name exited $mi_rc" >&2
    cat "$TMP/modind-core-$mi_name.out" "$TMP/modind-core-$mi_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$TMP/modind-core-$mi_name.err" || {
    echo "test: modind core $mi_name missing ready stage" >&2
    cat "$TMP/modind-core-$mi_name.err" >&2 || true
    exit 1
  }
}
run_modind_core clean
run_modind_core dirty --send-key x
run_modind_core undo --send-key x --send-key C-/
grep -q '^info host_modified_indicator surface=core pane= view= buffer="\*scratch\*" editable=1 modified=0 indicator=blank status_icon=0 focused=1$' "$TMP/modind-core-clean.out" || {
  echo "test: modind core clean indicator log missing" >&2
  grep 'host_modified_indicator' "$TMP/modind-core-clean.out" >&2 || true
  exit 1
}
grep -q '^info host_modified_indicator surface=core pane= view= buffer="\*scratch\*" editable=1 modified=1 indicator=save status_icon=0 focused=1$' "$TMP/modind-core-dirty.out" || {
  echo "test: modind core dirty indicator log missing" >&2
  grep 'host_modified_indicator' "$TMP/modind-core-dirty.out" >&2 || true
  exit 1
}
grep -q '^info host_modified_indicator surface=core pane= view= buffer="\*scratch\*" editable=1 modified=0 indicator=blank status_icon=0 focused=1$' "$TMP/modind-core-undo.out" || {
  echo "test: modind core undo indicator log missing" >&2
  grep 'host_modified_indicator' "$TMP/modind-core-undo.out" >&2 || true
  exit 1
}
if cmp -s "$TMP/modind-core-clean.ppm" "$TMP/modind-core-dirty.ppm"; then
  echo "test: modind core clean/dirty PPM identical" >&2
  exit 1
fi
if ! cmp -s "$TMP/modind-core-clean.ppm" "$TMP/modind-core-undo.ppm"; then
  echo "test: modind core undo did not restore clean frame" >&2
  exit 1
fi
MODIND_CORE_DIR="$TMP" node <<'NODE'
const fs = require('fs')
const dir = process.env.MODIND_CORE_DIR
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
function nonBg(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      if (im.d[i] !== bg[0] || im.d[i + 1] !== bg[1] || im.d[i + 2] !== bg[2]) n++
    }
  return n
}
function left(name, outFile) {
  const out = fs.readFileSync(outFile, 'utf8')
  const m = out.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  if (!m) throw new Error('missing viewport in ' + outFile)
  const scale = +m[1], cell = +m[2], top = +m[4]
  const im = readPPM(dir + '/modind-core-' + name + '.ppm')
  const margin = 8 * scale, width = Math.round(2 * cell)
  const rows = []
  for (let y = 0; y < top - 1; y++)
    rows.push(Buffer.from(im.d.subarray((y * im.w + margin) * 3,
                                       (y * im.w + margin + width) * 3)))
  return {
    bytes: Buffer.concat(rows),
    ink: nonBg(im, 0, 0, im.w, top - 1, [ 21, 65, 75 ])
  }
}
const clean = left('clean', dir + '/modind-core-clean.out')
const dirty = left('dirty', dir + '/modind-core-dirty.out')
const undo = left('undo', dir + '/modind-core-undo.out')
if (clean.ink <= 0) {
  console.error('test: modind core topbar status text missing')
  process.exit(1)
}
if (!clean.bytes.equals(dirty.bytes) || !clean.bytes.equals(undo.bytes)) {
  console.error('test: modind core topbar left status prefix changed on edit/undo (icon/[+] not removed)')
  process.exit(1)
}
console.log('  modind core PPM topbar starts with plain status text PASS')
NODE
echo "test: PASS modified-buffer indicator core clean/edit/undo log+PPM"

MODIND_DIR="$TMP/modind"
MODIND_RUNTIME="$MODIND_DIR/runtime"
MODIND_WORK="$MODIND_DIR/work"
MODIND_SOCK="$MODIND_RUNTIME/context.sock"
MODIND_TOKEN="$MODIND_RUNTIME/token"
MODIND_STEPS="$MODIND_DIR/steps"
mkdir -p "$MODIND_RUNTIME" "$MODIND_WORK" "$MODIND_STEPS"
chmod 700 "$MODIND_RUNTIME"
printf 'alpha\n' >"$MODIND_WORK/modind.txt"
printf '{"type":"server.connected","data":{}}\n' >"$MODIND_DIR/empty.events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$MODIND_RUNTIME" \
  --work "$MODIND_WORK" --context-id ctx-host-modind --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$MODIND_DIR/empty.events.jsonl" \
  >"$MODIND_DIR/svc.out" 2>"$MODIND_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MODIND_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: modind service exited early" >&2
    cat "$MODIND_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MODIND_SOCK" ] || {
  echo "test: modind service socket missing" >&2
  cat "$MODIND_DIR/svc.err" >&2 || true
  exit 1
}
MODIND_TOKEN_VALUE=$(cat "$MODIND_TOKEN")
cat >"$MODIND_DIR/script.txt" <<'EOF'
open-file modind.txt 1 1
text X
key C-x u
text X
save
text Y
save-as modind2.txt
text Z
revert-buffer
key Enter
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$MODIND_SOCK" --token-file "$MODIND_TOKEN" --role edit \
  --work "$MODIND_WORK" --exit-after-ready --script "$MODIND_DIR/script.txt" \
  --ppm-step-dir "$MODIND_STEPS" --ppm "$MODIND_DIR/modind.ppm" \
  --width 800 --height 400 >"$MODIND_DIR/run.out" 2>"$MODIND_DIR/run.err"
mi_rc=$?
set -e
if [ "$mi_rc" -ne 0 ]; then
  echo "test: modind host exited $mi_rc" >&2
  cat "$MODIND_DIR/run.out" "$MODIND_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$MODIND_DIR/run.err" || {
  echo "test: modind host missing ready stage" >&2
  cat "$MODIND_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$MODIND_DIR/run.out"; then
  echo "test: modind host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$MODIND_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$MODIND_DIR/run.out"; then
  echo "test: modind service error" >&2
  grep '^info service_response .*ok=0' "$MODIND_DIR/run.out" >&2 || true
  exit 1
fi
MODIND_DIR="$MODIND_DIR" MODIND_STEPS="$MODIND_STEPS" MODIND_WORK="$MODIND_WORK" node <<'NODE'
const fs = require('fs')
const dir = process.env.MODIND_DIR
const mod2Path = process.env.MODIND_WORK.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '/modind2\\.txt'
const stepsDir = process.env.MODIND_STEPS
const lines = fs.readFileSync(dir + '/run.out', 'utf8').split('\n')
const steps = {}
const blank = () => ({ indicators: [], surfaces: [], statuses: [] })
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info host_modified_indicator ')) pending.indicators.push(line)
  else if (line.startsWith('info service_surface ')) pending.surfaces.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: modind ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function lastIndicator(n) {
  const list = step(n).indicators
  if (!list.length) fail('step ' + n + ' missing host_modified_indicator')
  return list[list.length - 1]
}
function want(n, mod, ind, tab, status, buffer) {
  const line = lastIndicator(n)
  const re = new RegExp(' surface=service .*buffer="' +
    (buffer || 'modind\\.txt') + '" editable=1 modified=' + mod +
    ' indicator=' + ind + ' status_icon=' + status +
    ' focused=1$')
  if (!re.test(line)) fail('step ' + n + ' indicator mismatch: ' + line)
}
function surf(n, re, desc) {
  if (!step(n).surfaces.some(l => re.test(l)))
    fail(desc + ' missing in step ' + n + ': ' + JSON.stringify(step(n).surfaces))
}
function status(n, re, desc) {
  if (!step(n).statuses.some(l => re.test(l)))
    fail(desc + ' missing in step ' + n + ': ' + JSON.stringify(step(n).statuses))
}
want(1, 0, 'blank', 0, 0)
want(2, 1, 'save', 1, 0)
want(3, 0, 'blank', 0, 0)
want(4, 1, 'save', 1, 0)
want(5, 0, 'blank', 0, 0)
want(6, 1, 'save', 1, 0)
want(7, 0, 'blank', 0, 0, mod2Path)
want(8, 1, 'save', 1, 0, mod2Path)
want(9, 1, 'save', 1, 0, mod2Path)
want(10, 0, 'blank', 0, 0, mod2Path)
surf(1, /buffer=modind\.txt modified=0 /, 'clean open surface modified=0')
surf(2, /buffer=modind\.txt modified=1 /, 'edit surface modified=1')
surf(3, /buffer=modind\.txt modified=0 /, 'undo surface modified=0')
surf(5, /buffer=modind\.txt modified=0 /, 'save surface modified=0')
surf(7, new RegExp('buffer=' + mod2Path + ' modified=0 '), 'save-as surface modified=0')
surf(10, new RegExp('buffer=' + mod2Path + ' modified=0 '), 'revert surface modified=0')
status(1, /^info host_status text="status: modind\.txt" theme=dark$/, 'clean status no [+]')
status(2, /^info host_status text="status: modind\.txt" theme=dark$/, 'modified status no [+]')
status(5, /^info host_status text="Saved" theme=dark$/, 'save status clean no [+]')
// Todo 134: typing after save clears the transient Saved echo immediately
// (Bred Mess.echoMore) and returns to plain status without icon/[+].
status(6, /^info host_status text="status: modind\.txt" theme=dark$/, 'edit-after-save cleared echo no [+]')
status(8, /^info host_status text="status: .*modind2\.txt" theme=dark$/, 'edit-after-save-as cleared echo no [+]')
function readPPM(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
function nonBg(im, x0, y0, x1, y1, bg) {
  let n = 0
  for (let y = y0; y < y1; y++)
    for (let x = x0; x < x1; x++) {
      const i = (y * im.w + x) * 3
      if (im.d[i] !== bg[0] || im.d[i + 1] !== bg[1] || im.d[i + 2] !== bg[2]) n++
    }
  return n
}
const outText = fs.readFileSync(dir + '/run.out', 'utf8')
const vp = outText.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) fail('missing viewport line')
const scale = +vp[1], cell = +vp[2], lh = +vp[3], top = +vp[4], st = +vp[5]
// No area tab bar/save slot exists anymore (todo 157): top row belongs to the
// global status/echo top bar, never a tab row. The pane modeline save icon is
// still covered by host_modified_indicator/modeline tests.
function topbar(n) {
  const im = readPPM(stepsDir + '/step-' + String(n).padStart(2, '0') + '.ppm')
  return Buffer.from(im.d.subarray(0, top * im.w * 3))
}
if (!topbar(1).equals(topbar(2)) || !topbar(1).equals(topbar(3)))
  fail('topbar changed on edit/undo (status icon/[+] not removed)')
// Todo 134: Saved / Saved as echoes clear on next edit back to the plain
// status text, so the saved-echo topbar intentionally differs from the
// following edit; verify the cleared edit bar matches the plain status bar.
if (topbar(5).equals(topbar(6)))
  fail('edit-after-save kept transient Saved echo topbar')
if (topbar(7).equals(topbar(8)))
  fail('edit-after-save-as kept transient Saved-as echo topbar')
if (!topbar(6).equals(topbar(2)))
  fail('cleared edit-after-save topbar changed beyond plain status style')
if (fs.readFileSync(stepsDir + '/step-01.ppm').equals(
    fs.readFileSync(stepsDir + '/step-03.ppm')) === false)
  fail('undo did not restore clean step PPM')
console.log('  modind service no-tab topbar + plain status transitions PASS')
NODE
check_ppm_ink "$MODIND_DIR/modind.ppm" 800 400 100
check_ppm_ink "$MODIND_STEPS/step-02.ppm" 800 400 100
check_ppm_ink "$MODIND_STEPS/step-05.ppm" 800 400 100
kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: modind service died after host detach" >&2
  exit 1
}
cat >"$MODIND_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$MODIND_SOCK" --token-file "$MODIND_TOKEN" --role command \
  --session ses_modind_quit <"$MODIND_DIR/quit.jsonl" \
  >"$MODIND_DIR/quit.out" 2>"$MODIND_DIR/quit.err"
set +e
wait "$SVC_PID"
mi_rc=$?
set -e
SVC_PID=""
[ "$mi_rc" -eq 0 ] || {
  echo "test: modind service quit exit want 0 got $mi_rc" >&2
  cat "$MODIND_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$MODIND_SOCK" ] && [ ! -e "$MODIND_TOKEN" ] || {
  echo "test: modind service cleanup incomplete" >&2
  exit 1
}
if grep -Fq "$MODIND_TOKEN_VALUE" "$MODIND_DIR"/*.out "$MODIND_DIR"/*.err \
   "$MODIND_DIR"/svc.* "$MODIND_DIR"/quit.* "$MODIND_WORK"/* 2>/dev/null; then
  echo "test: modind capability token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -aFq "$MODIND_TOKEN_VALUE" "$MODIND_STEPS"/*.ppm "$MODIND_DIR/modind.ppm" \
   "$TMP"/modind-core-*.ppm 2>/dev/null; then
  echo "test: modind capability token leaked into PPM" >&2
  exit 1
fi
echo "test: PASS modified-buffer indicator service edit/undo/save/save-as/revert log+PPM"

# 15. C-g cancels every host prompt/overlay consistently: generic text
#     (open-file/open-dir), save-as, dirty-revert confirm, describe-key,
#     question-answer, session picker, open-recent and
#     execute; cancel logs, no request sent, status/PPM changes, token non-leak.
CG_DIR="$TMP/cg"
CG_RUNTIME="$CG_DIR/runtime"
CG_WORK="$CG_DIR/work"
CG_SOCK="$CG_RUNTIME/context.sock"
CG_TOKEN="$CG_RUNTIME/token"
CG_STEPS="$CG_DIR/steps"
CG_FIXTURE="$SCRIPT_DIR/m6-question.events.jsonl"
mkdir -p "$CG_RUNTIME" "$CG_WORK" "$CG_STEPS"
chmod 700 "$CG_RUNTIME"
printf 'package parser\n' >"$CG_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$CG_RUNTIME" --work "$CG_WORK" \
  --context-id ctx-host-cg --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$CG_FIXTURE" \
  >"$CG_DIR/svc.out" 2>"$CG_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CG_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: CG socket service exited early" >&2
    cat "$CG_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CG_SOCK" ] || {
  echo "test: CG context socket did not appear" >&2
  cat "$CG_DIR/svc.err" >&2 || true
  exit 1
}
CG_TOKEN_VALUE=$(cat "$CG_TOKEN")
cat >"$CG_DIR/script.txt" <<'EOF'
focus ses_q
command run answer question
text discard-question
key C-g
key C-x C-f
text cancel-open-file
key C-g
key C-x C-d
text cancel-open-dir
key C-g
open-file parser.go 1 1
key C-x C-w
key C-g
text dirty
key C-c A-r
key C-g
key C-h k
key C-g
key C-x l
key C-g
key C-x a
key C-g
command run open recent
key C-g
key A-x
text save
key C-g
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CG_SOCK" --token-file "$CG_TOKEN" --role edit \
  --exit-after-ready --script "$CG_DIR/script.txt" --ppm-step-dir "$CG_STEPS" \
  --ppm "$CG_DIR/cg.ppm" --width 800 --height 400 \
  >"$CG_DIR/run.out" 2>"$CG_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: CG host exited $rc" >&2
  cat "$CG_DIR/run.out" "$CG_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CG_DIR/run.err" || {
  echo "test: CG host missing ready stage" >&2
  cat "$CG_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$CG_DIR/run.out"; then
  echo "test: CG host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$CG_DIR/run.out" >&2 || true
  exit 1
fi
if grep -q '^info host_prompt_error ' "$CG_DIR/run.out"; then
  echo "test: CG host reported a prompt error" >&2
  grep '^info host_prompt_error ' "$CG_DIR/run.out" >&2 || true
  exit 1
fi
node - "$CG_DIR/run.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], results: [], statuses: [], reqs: [], errors: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = {
        line, prompts: pending.prompts, results: pending.results,
        statuses: pending.statuses, reqs: pending.reqs,
        errors: pending.errors,
      }
      pending = { prompts: [], results: [], statuses: [], reqs: [], errors: [] }
    }
  }
}
function fail(msg) { console.error('test: CG ' + msg); process.exit(1) }
const cases = [
  { step: 4, kind: 'question-answer', no: /op=code-question / },
  { step: 7, kind: 'open-file', no: /op=open-file / },
  { step: 10, kind: 'open-dir', no: /op=open-dir / },
  { step: 13, kind: 'save-as', no: /op=save-as / },
  { step: 16, kind: 'revert-buffer', no: /op=revert-buffer / },
  { step: 18, kind: 'describe-key' },
  { step: 20, kind: 'session-picker', no: /op=focus / },
  { step: 24, kind: 'open-recent' },
  { step: 27, kind: 'execute' },
]
for (const c of cases) {
  const s = steps[c.step]
  if (!s)
    fail('missing script step ' + c.step)
  const wanted = 'kind=' + c.kind + ' '
  if (!s.prompts.some(l => l.includes(wanted) && l.includes('event=cancel')))
    fail('step ' + c.step + ' missing cancel prompt for ' + c.kind + ': ' + JSON.stringify(s.prompts))
  if (c.no && s.reqs.some(l => c.no.test(l)))
    fail('step ' + c.step + ' cancel sent unexpected request: ' + JSON.stringify(s.reqs))
  if (!s.statuses.length || s.statuses.some(l => l.includes('Host prompt [')))
    fail('step ' + c.step + ' cancel status still shows prompt: ' + JSON.stringify(s.statuses))
  const prev = steps[c.step - 1]
  if (!prev || !prev.prompts.some(l => l.includes(wanted)))
    fail('step ' + (c.step - 1) + ' missing preceding prompt ' + c.kind)
}
if (!steps[13].results.some(l => l.includes('kind=save-as action=cancel path="parser.go" ok=1 result=cancel')))
  fail('save-as C-g missing host_prompt_result cancel: ' + JSON.stringify(steps[13].results))
if (!steps[16].results.some(l => l.includes('kind=revert-buffer action=cancel path="parser.go" ok=1 result=cancel')))
  fail('revert-buffer C-g missing host_prompt_result cancel: ' + JSON.stringify(steps[16].results))
if (!steps[27].results.some(l => l.includes('kind=execute action=cancel command="" ok=1 source=prompt context=service result=cancel')))
  fail('execute C-g missing host_prompt_result cancel: ' + JSON.stringify(steps[27].results))
// C-x a now opens the attention overview buffer; C-g closes it without an
// attention focus request or a prompt status.
if (!lines.some(l => /^info attention_buffer_open ok=1 /.test(l)))
  fail('attention buffer open log missing')
if (!lines.some(l => /^info attention_buffer_close action=close /.test(l)))
  fail('attention buffer close log missing')
if (!steps[22]) fail('missing attention close step 22')
if (steps[22].reqs.some(l => /op=attention /.test(l)))
  fail('attention C-g cancel sent attention request: ' + JSON.stringify(steps[22].reqs))
if (steps[22].prompts.length)
  fail('attention C-g cancel logged a prompt: ' + JSON.stringify(steps[22].prompts))
if (!steps[22].statuses.length || steps[22].statuses.some(l => l.includes('Host prompt [')))
  fail('attention close status still shows prompt: ' + JSON.stringify(steps[22].statuses))
NODE
for cg_step in 02 04 06 07 12 15 16 17 18 21 22 25 27; do
  check_ppm_ink "$CG_STEPS/step-$cg_step.ppm" 800 400 100
done
check_ppm_ink "$CG_DIR/cg.ppm" 800 400 100
for cg_pair in '02 04' '06 07' '15 16' '17 18'; do
  set -- $cg_pair
  if cmp -s "$CG_STEPS/step-$1.ppm" "$CG_STEPS/step-$2.ppm"; then
    echo "test: CG prompt open vs C-g cancel PPM unchanged ($1/$2)" >&2
    exit 1
  fi
done
if grep -Fq "$CG_TOKEN_VALUE" "$CG_DIR"/*.out "$CG_DIR"/*.err \
   "$CG_DIR"/svc.* "$CG_WORK/parser.go" 2>/dev/null; then
  echo "test: CG capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: CG context died after host detach" >&2; exit 1; }
cat >"$CG_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CG_SOCK" --token-file "$CG_TOKEN" --role command \
  --session ses_cg_quit <"$CG_DIR/quit.jsonl" \
  >"$CG_DIR/quit.out" 2>"$CG_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: CG service quit exit want 0 got $rc" >&2; cat "$CG_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$CG_SOCK" ] && [ ! -e "$CG_TOKEN" ] || { echo "test: CG service cleanup incomplete" >&2; exit 1; }
echo "test: PASS host C-g prompt/overlay cancel consistency (generic/confirm/describe/question/etc) + PPM/token under Weston"

