#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# C-h B / describe bindings: active key bindings for the current buffer
# (editable, Dir, Code, core) including profile bindings, read-only lifecycle.
DB_DIR="$TMP/db218"
DB_RUNTIME="$DB_DIR/runtime"
DB_WORK="$DB_DIR/work"
DB_SOCK="$DB_RUNTIME/context.sock"
DB_TOKEN="$DB_RUNTIME/token"
DB_STEPS="$DB_DIR/steps"
DB_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$DB_RUNTIME" "$DB_WORK" "$DB_STEPS"
chmod 700 "$DB_RUNTIME"
printf 'alpha\n' >"$DB_WORK/a.txt"
printf 'beta\n' >"$DB_WORK/b.txt"
printf 'gamma\n' >"$DB_WORK/c.txt"
cat >"$DB_DIR/profile.json" <<'JSON'
{"schema":"trich-init/v1","profile":"NativeProfile","options":{"core.fontSize":16,"core.theme.mode":"dark","auth.secret":"TOP_SECRET_VALUE"},"commands":[],"bindings":[{"key":"C-c t","command":"describe bindings"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$DB_DIR/profile.json"
"$GO_WRAPPER" --service socket --runtime-dir "$DB_RUNTIME" \
  --work "$DB_WORK" --context-id ctx-host-db218 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$DB_FIXTURE" \
  >"$DB_DIR/svc.out" 2>"$DB_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$DB_SOCK" ] && [ "$i" -lt 400 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$DB_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i+1))
done
[ -S "$DB_SOCK" ] || { cat "$DB_DIR/svc.err" >&2; exit 1; }
DB_TOKEN_VALUE=$(cat "$DB_TOKEN")

cat >"$DB_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-h
key B
describe-bindings status
describe-bindings page-down
describe-bindings top
describe-bindings refresh
key q
describe-bindings status
open-dir .
key C-h
key B
describe-bindings status
key Escape
focus ses_main
key C-h
key B
describe-bindings status
key C-x
key k
describe-bindings status
focus a.txt
key C-c
key t
describe-bindings status
key q
describe-bindings status
describe-bindings open
describe-bindings status
describe-bindings close
describe-bindings status
key C-h
key B
key C-x
key k
describe-bindings status
command list
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 55 "$BIN" \
  --socket "$DB_SOCK" --token-file "$DB_TOKEN" --role edit \
  --work "$DB_WORK" --profile-config "$DB_DIR/profile.json" \
  --exit-after-ready --script "$DB_DIR/script.txt" \
  --ppm-step-dir "$DB_STEPS" --ppm "$DB_DIR/db.ppm" \
  --width 800 --height 400 >"$DB_DIR/run.out" 2>"$DB_DIR/run.err"
rc=$?
set -e
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
if [ "$rc" -ne 0 ]; then
  echo "test: 218 host rc=$rc" >&2
  cat "$DB_DIR/run.out" "$DB_DIR/run.err" "$DB_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$DB_DIR/run.err" || {
  echo "test: 218 missing ready" >&2
  cat "$DB_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$DB_DIR/run.out"; then
  echo "test: 218 rejected script action" >&2
  grep 'script_step .*response_ok=0' "$DB_DIR/run.out" >&2 || true
  exit 1
fi

export DB_DIR DB_TOKEN_VALUE
node - "$DB_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = blank()
function blank() {
  return { opens: [], closes: [], statuses: [], lines: [], scrolls: [], refs: [], reqs: [], commands: [], list: [] }
}
function fail(msg) { console.error('test: 218 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info describe_bindings_open ')) pending.opens.push(line)
  else if (line.startsWith('info describe_bindings_close ')) pending.closes.push(line)
  else if (line.startsWith('info describe_bindings_status ')) pending.statuses.push(line)
  else if (line.startsWith('info describe_bindings_line ')) pending.lines.push(line)
  else if (line.startsWith('info describe_bindings_scroll ')) pending.scrolls.push(line)
  else if (line.startsWith('info describe_bindings_refresh ')) pending.refs.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    const n = m ? Number(m[1]) : -1
    steps[n] = { ...pending, line }
    pending = blank()
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-12)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function hasLine(st, re, desc) { one(st.lines, re, desc) }
function noLine(st, re, desc) { none(st.lines, re, desc) }
function hasKey(st, key, command, desc) {
  const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  hasLine(st, new RegExp('text="' + esc(key) + ' +' + esc(command) + ' '), desc || ('binding ' + key + ' -> ' + command))
}
function noKey(st, key, desc) {
  const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  noLine(st, new RegExp('text="' + esc(key) + ' +'), desc || ('no binding ' + key))
}
function lineIndex(st, re, desc) {
  const l = st.lines.find(m => re.test(m))
  if (!l) fail(desc + ' missing ' + re)
  const m = l.match(/index=(\d+) /)
  return m ? Number(m[1]) : -1
}
function rowIndex(st, key, command, desc) {
  const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return lineIndex(st, new RegExp('text="' + esc(key) + ' +' + esc(command) + ' '),
                   desc || ('binding ' + key + ' -> ' + command))
}

// 1-9: C-h B on editable a.txt shows editable + global bindings, read-only.
one(step(3).opens, /^info describe_bindings_open ok=1 active=1 pane=pane-[0-9]+ surface=editable buffer="a\.txt" lines=[0-9]+ scroll=0 rows=[0-9]+ refreshed=0 source=key$/, 'editable open')
one(step(4).statuses, /^info describe_bindings_status active=1 pane=pane-[0-9]+ surface=editable buffer="a\.txt" bindings=[0-9]+ lines=[0-9]+ scroll=0 rows=[0-9]+ source=script$/, 'editable status')
noLine(step(3), /text="Key Bindings"/, 'duplicate content heading')
hasLine(step(3), /text="Buffer: a\.txt"/, 'buffer field')
hasLine(step(3), /text="Surface: editable"/, 'surface field')
hasLine(step(3), /text="Context: service"/, 'context field')
hasLine(step(3), /text="Profile: NativeProfile"/, 'profile field')
hasKey(step(3), 'C-h B', 'describe bindings', 'C-h B listed')
hasKey(step(3), 'C-c t', 'describe bindings', 'profile binding listed')
hasKey(step(3), 'A-x', 'execute command', 'A-x execute key listed')
hasKey(step(3), 'C-x C-f', 'open file', 'editable global open file')
hasKey(step(3), 'A-f', 'word forward', 'A-f word forward key listed')
noKey(step(3), 'M-x', 'legacy M-x alias row omitted')
if (step(3).lines.some(l => /text="M-/.test(l)))
  fail('legacy M- alias rows present in editable bindings')
hasKey(step(3), 'C-w', 'cut', 'editable clipboard cut')
hasKey(step(3), 'C-f', 'forward', 'editable movement')
hasKey(step(3), 'C-x u', 'undo', 'editable undo')
noKey(step(3), 'q', 'editable q self-inserts, not bury')
noKey(step(3), 'm', 'Code key absent on editable')
noKey(step(3), 'n', 'new code session absent on editable')
noKey(step(3), 'N', 'uppercase new code session absent on editable')
noKey(step(3), 's n', 'Dir key absent on editable')
noKey(step(3), '<', 'vc previous commit absent on editable')
noKey(step(3), '>', 'vc next commit absent on editable')
noKey(step(3), 'a', 'vc apply hunk absent on editable')
hasLine(step(3), /text="KEY +COMMAND +DESCRIPTION"/, 'column header')
if (step(3).lines.some(l => /text=" /.test(l)))
  fail('legacy two-space row/header indent still present')
hasLine(step(3), /text="Mode"/, 'Mode section')
hasLine(step(3), /text="Profile"/, 'Profile section')
hasLine(step(3), /text="Global"/, 'Global section')
{
  const hdr = lineIndex(step(3), /text="KEY +COMMAND +DESCRIPTION"/, 'column header index')
  const mode = lineIndex(step(3), /text="Mode"/, 'Mode section index')
  const profile = lineIndex(step(3), /text="Profile"/, 'Profile section index')
  const global = lineIndex(step(3), /text="Global"/, 'Global section index')
  if (!(hdr < mode && mode < profile && profile < global))
    fail('section order wrong header/mode/profile/global: ' + [hdr, mode, profile, global])
  const modeRow = rowIndex(step(3), 'C-f', 'forward', 'mode row index')
  const profileRow = rowIndex(step(3), 'C-c t', 'describe bindings', 'profile row index')
  const globalRow = rowIndex(step(3), 'C-x C-f', 'open file', 'global row index')
  if (!(mode < modeRow && modeRow < profile))
    fail('mode row outside Mode section: ' + [mode, modeRow, profile])
  if (!(profile < profileRow && profileRow < global))
    fail('profile row outside Profile section: ' + [profile, profileRow, global])
  if (!(global < globalRow))
    fail('global row outside Global section: ' + [global, globalRow])
  const profileRows = step(3).lines.filter(l =>
    /text="C-c t +describe bindings /.test(l))
  if (profileRows.length !== 1)
    fail('profile binding duplicated across groups: ' + profileRows.length)
}
one(step(5).scrolls, /^info describe_bindings_scroll action=scroll delta=[0-9]+ lines=[0-9]+ scroll=[1-9][0-9]* old_scroll=0 .*moved=1 source=script$/, 'page-down scroll')
one(step(6).scrolls, /scroll=0 .*source=script$/, 'top resets scroll')
one(step(7).refs, /^info describe_bindings_refresh ok=1 pane=.* surface=editable buffer="a\.txt" lines=[0-9]+ scroll=0 rows=[0-9]+ source=script$/, 'refresh editable')
one(step(8).reqs, /op=bury /, 'editable q buries bindings view')
one(step(9).statuses, /^info describe_bindings_status active=0 /, 'closed after q')

// 10-14: Dir surface lists Dir bindings, not editable/Code bindings.
one(step(12).opens, /^info describe_bindings_open ok=1 active=1 pane=pane-[0-9]+ surface=dir buffer="Dir .*" lines=[0-9]+ scroll=0 rows=[0-9]+ refreshed=[01] source=key$/, 'dir open')
one(step(13).statuses, /^info describe_bindings_status active=1 pane=.* surface=dir /, 'dir status')
hasKey(step(12), 'n', 'dir next', 'Dir next key')
hasKey(step(12), 'Enter', 'dir enter', 'Dir enter key')
hasKey(step(12), 's n', 'dir sort name', 'Dir sort key')
hasKey(step(12), 'q', 'bury', 'Dir bury alias')
noKey(step(12), 'C-w', 'editable cut absent on Dir')
hasKey(step(12), 'm', 'dir mark', 'Dir mark key overrides same letter as Code')
noLine(step(12), /text="N .*new code session /, 'new code session absent on Dir')
one(step(14).closes, /^info describe_bindings_close action=close pane=.* surface=dir .*source=key/, 'Escape closes Dir bindings')
one(step(14).reqs, /op=close-buffer /, 'Escape close-buffer request')

// 15-21: Code surface lists Code bindings, not editable/Dir bindings.
one(step(17).opens, /^info describe_bindings_open ok=1 active=1 pane=.* surface=code buffer="Code: Fix parser" lines=[0-9]+ scroll=0 rows=[0-9]+ refreshed=[01] source=key$/, 'code open')
one(step(18).statuses, /^info describe_bindings_status active=1 pane=.* surface=code buffer="Code: Fix parser" /, 'code status')
hasKey(step(17), 'm', 'code main tab', 'Code main tab key')
hasKey(step(17), 's', 'skip question or stop', 'Code skip/stop key')
hasKey(step(17), 't', 'toggle thinking', 'Code thinking key')
hasKey(step(17), 'y', 'yes', 'Code yes key')
hasKey(step(17), 'N', 'new code session', 'Code new session key')
hasKey(step(17), 'A-g n', 'attention next', 'A-g n attention next on Code')
noKey(step(17), 'C-x n', 'attention next moved off C-x n')
noKey(step(17), 'C-x i', 'code interrupt moved off C-x i')
noKey(step(17), 'C-x >', 'attention prev unbound on Code')
noKey(step(17), 'n', 'lowercase n no longer new code session on Code')
noKey(step(17), 'no', 'removed no command not listed on Code')
hasKey(step(17), 'Enter', 'code prompt', 'Code Enter prompt key')
hasKey(step(17), 'Down', 'code scroll down', 'Code Down scroll alias')
hasKey(step(17), 'a', 'answer question', 'Code answer key overrides vc apply hunk')
noKey(step(17), '<', 'vc previous commit absent on Code')
noKey(step(17), '>', 'vc next commit absent on Code')
noKey(step(17), 'C-w', 'editable cut absent on Code')
if (step(17).lines.some(l => /text="M-/.test(l)))
  fail('legacy M- alias rows present in Code bindings')
noKey(step(17), 's n', 'Dir sort absent on Code')
one(step(20).reqs, /op=close-buffer /, 'C-x k close request')
one(step(20).closes, /^info describe_bindings_close action=close pane=.* surface=code .*source=key/, 'C-x k close log')
one(step(21).statuses, /^info describe_bindings_status active=0 /, 'closed after C-x k')

// 22-27: profile binding opens bindings for editable; q buries.
one(step(24).commands, /command="describe bindings" source=key context=service ok=1 result=ok/, 'profile binding command dispatch')
one(step(25).statuses, /^info describe_bindings_status active=1 pane=.* surface=editable buffer="a\.txt" /, 'profile binding opened editable')
hasKey(step(24), 'C-c t', 'describe bindings', 'profile binding key listed')
one(step(26).reqs, /op=bury /, 'profile-opened view q bury')
one(step(27).statuses, /^info describe_bindings_status active=0 /, 'profile-opened view closed')

// 28-35: script hooks open/status/close and C-h B reopen/C-x k close.
one(step(28).opens, /^info describe_bindings_open ok=1 active=1 pane=.* surface=editable buffer="a\.txt" .*source=script$/, 'script open')
one(step(29).statuses, /^info describe_bindings_status active=1 pane=.* surface=editable /, 'script status')
one(step(30).closes, /^info describe_bindings_close action=close pane=.* source=script/, 'script close')
one(step(31).statuses, /^info describe_bindings_status active=0 /, 'script closed status')
one(step(33).opens, /^info describe_bindings_open ok=1 active=1 pane=.* surface=editable .*source=key$/, 'reopen via C-h B')
one(step(36).statuses, /^info describe_bindings_status active=0 /, 'closed after C-x k reopen')

// Builtin lifecycle only; command list registry entry.
for (let n = 2; n <= 37; n++) {
  for (const r of step(n).reqs) {
    if (!/op=(builtin|view-scroll|close-buffer|bury|focus|open-dir) /.test(r))
      fail('step ' + n + ' unexpected request ' + r)
  }
}
one(step(37).list, / host_command_list .* name="describe bindings" key="C-h B" contexts=service,core description="Show active key bindings for current buffer" modes=global$/, 'command list describe bindings')
if (step(37).list.some(l => / name="no" /.test(l)))
  fail('removed no command still listed in command list')
const out = lines.join('\n')
if (out.includes(process.env.DB_TOKEN_VALUE) || out.includes('TOP_SECRET_VALUE'))
  fail('secret/token leaked into output')
console.log('  db218 service describe-bindings assertions PASS')
NODE

if grep -Fq "$DB_TOKEN_VALUE" "$DB_DIR"/*.out "$DB_DIR"/*.err "$DB_DIR"/svc.* "$DB_WORK"/* 2>/dev/null; then
  echo "test: 218 capability token leaked" >&2; exit 1
fi
if grep -aFq "$DB_TOKEN_VALUE" "$DB_STEPS"/*.ppm "$DB_DIR/db.ppm" 2>/dev/null; then
  echo "test: 218 capability token leaked into PPM" >&2; exit 1
fi
cmp -s "$DB_STEPS/step-02.ppm" "$DB_STEPS/step-03.ppm" && {
  echo "test: 218 C-h B open PPM unchanged" >&2; exit 1
}
cmp -s "$DB_STEPS/step-05.ppm" "$DB_STEPS/step-06.ppm" && {
  echo "test: 218 page-down/top PPM unchanged" >&2; exit 1
}

# Sticky header: page-down scrolls only the bindings body under the fixed
# metadata + column-header rows; pixels through the header band stay identical.
DB_DIR="$DB_DIR" DB_STEPS="$DB_STEPS" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
function fail(m) { console.error('test: 218 ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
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
const lines = Fs.readFileSync(Path.join(process.env.DB_DIR, 'run.out'), 'utf8').split('\n')
const vp = lines.find(l => /^info viewport cols=\d+ rows=\d+/.test(l))
const vpm = vp && vp.match(/ line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vpm) fail('viewport line_h/content_top missing')
const lineH = +vpm[1]
const modeline = lines.find(l => /^info host_modeline surface=describe-bindin /.test(l))
const mm = modeline && modeline.match(/ row_y=(\d+) row_h=(\d+) /)
if (!mm) fail('describe-bindings modeline geometry missing')
const contentY0 = +mm[1] + lineH
const pinnedBottom = contentY0 + 6 * lineH
const a = readPPM(Path.join(process.env.DB_STEPS, 'step-03.ppm'))
const b = readPPM(Path.join(process.env.DB_STEPS, 'step-05.ppm'))
if (a.w !== b.w || a.h !== b.h) fail('step PPM size mismatch')
let topDiff = 0
let bodyDiff = 0
let minTopY = a.h
for (let y = 0; y < a.h; y++) {
  for (let x = 0; x < a.w; x++) {
    const i = (y * a.w + x) * 3
    if (a.d[i] !== b.d[i] || a.d[i + 1] !== b.d[i + 1] ||
        a.d[i + 2] !== b.d[i + 2]) {
      if (y < pinnedBottom) { topDiff++; if (y < minTopY) minTopY = y }
      else bodyDiff++
    }
  }
}
if (topDiff !== 0)
  fail('page-down changed pinned metadata/header pixels: ' + topDiff +
       ' (pinnedBottom=' + pinnedBottom + ' minY=' + minTopY + ')')
if (bodyDiff <= 0)
  fail('page-down did not scroll bindings body pixels')
NODE

# Core/no-service: C-h B opens host-local bindings, lists core/editing keys,
# sends no service request, and closes with Escape/C-x k.
cat >"$DB_DIR/core-script.txt" <<'SCRIPT'
key C-h
key B
describe-bindings status
describe-bindings close
describe-bindings status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${WL_DISPLAY:-wayland-test}" timeout 30 "$BIN" \
  --exit-after-ready --text "core 218 bindings" \
  --script "$DB_DIR/core-script.txt" \
  --ppm "$DB_DIR/core.ppm" --width 800 --height 400 \
  >"$DB_DIR/core.out" 2>"$DB_DIR/core.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 218 core rc=$rc" >&2
  cat "$DB_DIR/core.out" "$DB_DIR/core.err" >&2 || true
  exit 1
fi
grep -q '^info describe_bindings_open ok=1 active=1 pane= surface=core buffer="\*scratch\*" .*source=key$' "$DB_DIR/core.out" || {
  echo "test: 218 core open missing" >&2; grep 'describe_bindings_open' "$DB_DIR/core.out" >&2; exit 1
}
grep -q '^info describe_bindings_status active=1 pane= surface=core ' "$DB_DIR/core.out" || {
  echo "test: 218 core status missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q 'info describe_bindings_line .*text="Context: core"' "$DB_DIR/core.out" || {
  echo "test: 218 core context missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q 'info describe_bindings_line .*text="C-x C-f  *open file  *Open file with path prompt"' "$DB_DIR/core.out" || {
  echo "test: 218 core open-file binding missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q 'info describe_bindings_line .*text="C-f  *forward  *Move point forward one character"' "$DB_DIR/core.out" || {
  echo "test: 218 core movement binding missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q 'info describe_bindings_line .*text="KEY  *COMMAND  *DESCRIPTION"' "$DB_DIR/core.out" || {
  echo "test: 218 core column header missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q 'info describe_bindings_line .*text="Mode"' "$DB_DIR/core.out" || {
  echo "test: 218 core Mode section missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q 'info describe_bindings_line .*text="Global"' "$DB_DIR/core.out" || {
  echo "test: 218 core Global section missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
if grep -q 'info describe_bindings_line .*text="Profile"' "$DB_DIR/core.out"; then
  echo "test: 218 core unexpected empty Profile section" >&2; cat "$DB_DIR/core.out" >&2; exit 1
fi
grep -q '^info describe_bindings_close action=close pane= surface=core .*source=script$' "$DB_DIR/core.out" || {
  echo "test: 218 core close missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
grep -q '^info describe_bindings_status active=0 ' "$DB_DIR/core.out" || {
  echo "test: 218 core closed status missing" >&2; cat "$DB_DIR/core.out" >&2; exit 1
}
if grep -q '^info window_request ' "$DB_DIR/core.out"; then
  echo "test: 218 core sent service request" >&2; cat "$DB_DIR/core.out" >&2; exit 1
fi

echo "test: PASS 218 C-h B describe bindings active key list service/core"
