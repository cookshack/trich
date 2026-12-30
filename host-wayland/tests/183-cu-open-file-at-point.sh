#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 183. Todo 159 Bred C-u universal argument for open file at point:
#   - C-u = 4 (C-u C-u = 16 does not enable atPoint), pending C-u/C-u C-x
#     display/cancel and consume/reset rules, C-u C-x C-f, C-u + command,
#     C-u + A-x execute open file, C-u + profile binding, prompt-local C-u
#     stays local, command/describe metadata.
#   - At-point U.urlAt parity: file:// absolute/URL-encoded %20, ~/ home,
#     / absolute, ANSI SGR strip, token start/space/end/middle punctuation,
#     relative/plain and https ignored, empty/space/oversized/NUL/invalid
#     UTF-8 safe, file://host pathname semantics, query stripped.
#   - Prompt ghost placeholder visible (dark/light/modern/narrow/scale2 PPM),
#     Enter opens exact path, edit/Tab/recents/descent/cancel unchanged,
#     normal C-x C-f blank, non-editable Dir safe, rawkey live C-u path,
#     logs/path/token non-leak, no-mutation on cancel.

CU_DIR="$TMP/cuopen"
CU_RUNTIME="$CU_DIR/runtime"
CU_WORK="$CU_DIR/work"
CU_HOME="$CU_DIR/home"
CU_SOCK="$CU_RUNTIME/context.sock"
CU_TOKEN="$CU_RUNTIME/token"
CU_STEPS="$CU_DIR/steps"
CU_RAW_STEPS="$CU_DIR/raw-steps"
CU_PAL_STEPS="$CU_DIR/pal-steps"
mkdir -p "$CU_RUNTIME" "$CU_WORK" "$CU_HOME" "$CU_STEPS" \
  "$CU_RAW_STEPS"
chmod 700 "$CU_RUNTIME"

node - "$CU_DIR" "$CU_WORK" "$CU_HOME" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.argv[2]
const work = process.argv[3]
const home = process.argv[4]

function write(p, data, mode) {
  fs.writeFileSync(p, data)
  if (mode) fs.chmodSync(p, mode)
}
write(path.join(work, 'plain.txt'), 'plain target\n')
write(path.join(work, 'space file.txt'), 'space target\n')
write(path.join(work, 'direct.txt'), 'direct target\n')
write(path.join(work, 'ansi.txt'), 'ansi target\n')
write(path.join(work, 'punct.txt'), 'punct target\n')
write(path.join(work, 'uni-é-文件.txt'), 'unicode target\n')
write(path.join(home, 'homefile.txt'), 'home target\n')

const longName = 'a'.repeat(3000) + '.txt'
const lines = [
  `open file://${work}/plain.txt end`,
  `open file://${work}/space%20file.txt end`,
  `open ~/homefile.txt end`,
  `open ${work}/direct.txt end`,
  `pre \x1b[31m${work}/ansi.txt\x1b[0m post`,
  `relative plain.txt here`,
  `visit https://example.com/path now`,
  ``,
  `open ${work}/direct.txt end`,
  `(${work}/punct.txt)`,
  `open ${work}/punct.txt, end`,
  `open ${work}/direct.txt end`,
  `open ${work}/direct.txt end`,
  `open ${work}/direct.txt end`,
  `open ${work}/uni-é-文件.txt end`,
  `open ${work}/${longName} end`,
  `open file:///tmp/bad%00name end`,
  `open file:///tmp/bad%FFname end`,
  `open file://localhost${work}/plain.txt end`,
  `open file://${work}/plain.txt?x=1 end`,
  `open ${work}/direct.txt`
]
const sourceText = lines.join('\n')
write(path.join(work, 'source.txt'), sourceText)

function byteOffset(lineIdx, charIdx) {
  let off = 0
  for (let i = 0; i < lineIdx; i++)
    off += Buffer.byteLength(lines[i], 'utf8') + 1
  off += Buffer.byteLength(lines[lineIdx].slice(0, charIdx), 'utf8')
  return off
}
function ci(lineIdx, needle, extra = 0) {
  const idx = lines[lineIdx].indexOf(needle)
  if (idx < 0) throw new Error('missing ' + needle + ' on line ' + lineIdx)
  return idx + extra
}

const script = []
const meta = { work, home, steps: {} }
let step = 0
function add(cmd) {
  script.push(cmd)
  return ++step
}
function start(name, lineIdx, charIdx) {
  const s = {}
  s.open = add(`open-file ${work}/source.txt 1 1`)
  s.point = add(`point ${byteOffset(lineIdx, charIdx)}`)
  meta.steps[name] = s
  return s
}
function splitCuf(s) {
  s.cu = add('key C-u')
  s.cx = add('key C-x')
  s.cf = add('key C-f')
}
function oneCuf(s) {
  s.cuf = add('key C-u C-x C-f')
}
function simple(name, lineIdx, charIdx, action, split = true) {
  const s = start(name, lineIdx, charIdx)
  if (split) splitCuf(s)
  else oneCuf(s)
  s.action = add(`key ${action}`)
}

simple('plain_url', 0, ci(0, '/plain.txt', 4), 'Enter')
simple('space_url', 1, ci(1, 'space%20file.txt', 5), 'Enter')
simple('tilde', 2, ci(2, '~/homefile.txt', 5), 'Enter')
simple('abs', 3, ci(3, '/direct.txt', 4), 'Enter')
simple('ansi', 4, ci(4, work + '/ansi.txt', 5), 'Enter')
simple('relative', 5, ci(5, 'plain.txt', 3), 'Escape')
simple('https', 6, ci(6, 'https://', 7), 'Escape')
simple('empty', 7, 0, 'Escape')
simple('space_cursor', 8, 4, 'Escape')
simple('punct_start', 9, ci(9, work + '/punct.txt', 4), 'Escape')
simple('punct_end', 10, ci(10, work + '/punct.txt', 4), 'Escape')
simple('token_start', 11, 5, 'Enter')
simple('token_last', 12, ci(12, ' end') - 1, 'Enter')
simple('token_mid', 13, 10, 'Enter', false)
simple('unicode', 14, ci(14, '文件'), 'Enter')
simple('oversized', 15, 22, 'Escape')
simple('nul', 16, ci(16, 'bad%00name', 4), 'Escape')
simple('badutf8', 17, ci(17, 'bad%FFname', 4), 'Escape')
simple('file_host', 18, ci(18, work + '/plain.txt', 5), 'Enter')
simple('file_query', 19, ci(19, work + '/plain.txt', 5), 'Enter')

{
  const s = start('normal_key', 0, ci(0, '/plain.txt', 4))
  s.cx = add('key C-x')
  s.cf = add('key C-f')
  s.action = add('key Escape')
}
{
  const s = start('double_cu', 0, ci(0, '/plain.txt', 4))
  s.cu1 = add('key C-u')
  s.cu2 = add('key C-u')
  s.cx = add('key C-x')
  s.cf = add('key C-f')
  s.action = add('key Escape')
}
{
  const s = start('cancel_cu_escape', 0, ci(0, '/plain.txt', 4))
  s.cu = add('key C-u')
  s.cancel = add('key Escape')
  s.cx = add('key C-x')
  s.cf = add('key C-f')
  s.action = add('key Escape')
}
{
  const s = start('cancel_cu_other', 0, ci(0, '/plain.txt', 4))
  s.cu = add('key C-u')
  s.cx = add('key C-x')
  s.bad = add('key z')
  s.cx2 = add('key C-x')
  s.cf2 = add('key C-f')
  s.action = add('key Escape')
}
{
  const s = start('cmd_after_cu', 0, ci(0, '/plain.txt', 4))
  s.cu = add('key C-u')
  s.cmd = add('command run open file')
  s.action = add('key Enter')
}
{
  const s = start('command_univ', 0, ci(0, '/plain.txt', 4))
  s.univ = add('command run universal argument')
  s.cmd = add('command run open file')
  s.action = add('key Enter')
}
{
  const s = start('ax_cancel', 0, ci(0, '/plain.txt', 4))
  s.cu = add('key C-u')
  s.ax = add('key A-x')
  s.cancel = add('key Escape')
  s.cx = add('key C-x')
  s.cf = add('key C-f')
  s.action = add('key Escape')
}
{
  const s = start('ax_open', 0, ci(0, '/plain.txt', 4))
  s.cu = add('key C-u')
  s.ax = add('key A-x')
  s.select = add('command select open file')
  s.submit = add('command submit')
  s.action = add('key Enter')
}
{
  const s = start('profile_open', 0, ci(0, '/plain.txt', 4))
  s.cu = add('key C-u')
  s.cc = add('key C-c')
  s.o = add('key o')
  s.action = add('key Enter')
}
{
  const s = start('prompt_cu_local', 0, ci(0, '/plain.txt', 4))
  s.cx = add('key C-x')
  s.cf = add('key C-f')
  s.text = add('text abc')
  s.cu = add('key C-u')
  s.clear = add('keys C-a C-k')
  s.action = add('key Escape')
}
{
  const s = {}
  s.open = add(`open-dir ${work}`)
  s.cu = add('key C-u')
  s.cx = add('key C-x')
  s.cf = add('key C-f')
  s.action = add('key Escape')
  meta.steps.non_editable_dir = s
}
{
  const s = start('describe_cu', 0, ci(0, '/plain.txt', 4))
  s.dopen = add('describe-key open')
  s.dkey = add('describe-key key C-u')
}
{
  const s = start('edit_tab', 0, ci(0, '/plain.txt', 4))
  splitCuf(s)
  s.text = add('text pla')
  s.tab = add('key Tab')
  s.escape = add('key Escape')
}

write(path.join(dir, 'script.txt'), script.join('\n') + '\n')
meta.lastStep = step
write(path.join(dir, 'meta.json'), JSON.stringify(meta, null, 2))

const rawScript = [
  `open-file ${work}/source.txt 1 1`,
  `point ${byteOffset(0, ci(0, '/plain.txt', 4))}`,
  'rawkey 29 down',
  'rawkey 22 down',
  'rawkey 22 up',
  'rawkey 29 up',
  'rawkey 29 down',
  'rawkey 45 down',
  'rawkey 45 up',
  'rawkey 29 up',
  'rawkey 29 down',
  'rawkey 33 down',
  'rawkey 33 up',
  'rawkey 29 up',
  'key Enter'
]
write(path.join(dir, 'raw.txt'), rawScript.join('\n') + '\n')

const palScript = [
  `open-file ${work}/source.txt 1 1`,
  `point ${byteOffset(0, ci(0, '/plain.txt', 4))}`,
  'key C-u',
  'key C-x',
  'key C-f',
  'key Escape'
]
write(path.join(dir, 'pal.txt'), palScript.join('\n') + '\n')
NODE

cat >"$CU_DIR/profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"CuOpenAtPoint","options":{},"commands":[],"bindings":[{"key":"C-c o","command":"open file"}],"places":[],"roots":[],"warnings":[]}
EOF

HOME="$CU_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$CU_RUNTIME" \
  --work "$CU_WORK" --context-id ctx-host-cu-open --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CU_DIR/svc.out" 2>"$CU_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CU_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 183 service exited early" >&2
    cat "$CU_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CU_SOCK" ] || {
  echo "test: 183 service socket did not appear" >&2
  cat "$CU_DIR/svc.err" >&2 || true
  exit 1
}
CU_TOKEN_VALUE=$(cat "$CU_TOKEN")

run_cu_host() {
  h_name=$1
  h_script=$2
  shift 2
  set +e
  HOME="$CU_HOME" XDG_RUNTIME_DIR="$RUNTIME" \
    WAYLAND_DISPLAY="${CU_WAYLAND_DISPLAY:-wayland-test}" \
    timeout 55 "$BIN" --socket "$CU_SOCK" --token-file "$CU_TOKEN" \
    --role edit --work "$CU_WORK" --profile-config "$CU_DIR/profile.json" \
    --exit-after-ready --script "$h_script" "$@" \
    >"$CU_DIR/$h_name.out" 2>"$CU_DIR/$h_name.err"
  h_rc=$?
  set -e
  if [ "$h_rc" -ne 0 ]; then
    echo "test: 183 host $h_name exited $h_rc" >&2
    cat "$CU_DIR/$h_name.out" "$CU_DIR/$h_name.err" >&2 || true
    tail -30 "$CU_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$CU_DIR/$h_name.err" || {
    echo "test: 183 host $h_name missing ready stage" >&2
    cat "$CU_DIR/$h_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$CU_DIR/$h_name.out"; then
    echo "test: 183 host $h_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$CU_DIR/$h_name.out" >&2 || true
    exit 1
  fi
}

run_cu_host main "$CU_DIR/script.txt" \
  --ppm-step-dir "$CU_STEPS" --ppm "$CU_DIR/main.ppm" \
  --width 800 --height 400

node - "$CU_DIR/main.out" "$CU_DIR/meta.json" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const meta = JSON.parse(fs.readFileSync(process.argv[3], 'utf8'))
const work = meta.work
const home = meta.home
const steps = {}
const all = { presses: [], openAt: [], promptOpen: [] }
let pending = blank()
function blank() {
  return { prompt: [], promptOpen: [], at: [], panels: [], reqs: [], results: [],
           errors: [], pendings: [], shows: [], clears: [], commands: [],
           universal: [], describe: [], suggests: [], bindings: [] }
}
for (const line of lines) {
  if (line.startsWith('info host_prompt ')) pending.prompt.push(line)
  else if (line.startsWith('info host_prompt_open ')) pending.promptOpen.push(line)
  else if (line.startsWith('info host_open_at_point ')) pending.at.push(line)
  else if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info core pending=')) pending.pendings.push(line)
  else if (line.startsWith('info pending_sequence action=show ')) pending.shows.push(line)
  else if (line.startsWith('info pending_sequence action=clear ')) pending.clears.push(line)
  else if (line.startsWith('info host_command kind=execute ')) pending.commands.push(line)
  else if (line.startsWith('info host_universal ')) pending.universal.push(line)
  else if (line.startsWith('info describe_key ')) pending.describe.push(line)
  else if (line.startsWith('info host_prompt_suggest ')) pending.suggests.push(line)
  else if (line.startsWith('info profile_binding ')) pending.bindings.push(line)
  if (line.startsWith('info host_universal ')) all.presses.push(line)
  if (line.startsWith('info host_open_at_point ')) all.openAt.push(line)
  if (line.startsWith('info host_prompt_open ')) all.promptOpen.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function fail(msg) { console.error('test: 183 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function has(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function at(s, re, desc) { has(step(s).at, re, desc) }
function pOpen(s, re, desc) { has(step(s).promptOpen, re, desc) }
function req(s, re, desc) { has(step(s).reqs, re, desc) }
function noReq(s, re, desc) { none(step(s).reqs, re, desc) }
function escPath(p) { return p.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }

// Command registry/describe metadata: universal argument key C-u metadata.
const cmdList = lines.filter(l => l.startsWith('info host_command_list '))
// No command list step in this script; describe-key proves binding + metadata.
const sDesc = meta.steps.describe_cu
has(step(sDesc.dkey).describe,
    /^info describe_key key="C-u" command="universal argument" desc="Prefix next command with universal argument, C-u = 4" context="service" mode=editable found=1$/,
    'describe-key C-u universal argument metadata')

// Pending C-u/C-u C-x/C-u C-x v? display and cancel.
const sp = meta.steps.plain_url
has(step(sp.cu).shows, /^info pending_sequence action=show seq="C-u" context=service reason=prefix$/, 'C-u pending show')
has(step(sp.cu).pendings, /^info core pending=C-u$/, 'C-u core pending')
has(step(sp.cx).shows, /^info pending_sequence action=show seq="C-u C-x" context=service reason=prefix$/, 'C-u C-x pending show')
has(step(sp.cx).pendings, /^info core pending=C-u C-x$/, 'C-u C-x core pending')

// 1. file:// absolute URL at point -> prompt ghost -> Enter opens exact path.
pOpen(sp.cf, new RegExp('^info host_prompt_open event=open kind=open-file source=key arg=4 at_point=1 found=1 protocol=file placeholder=1 placeholder_len=' + (work.length + 10) + ' no_mutation=1$'), 'plain host_prompt_open arg4')
at(sp.cf, /^info host_open_at_point event=detect source=key arg=4 found=1 protocol=file placeholder=1 path_len=\d+ reason=ok no_mutation=1$/, 'plain at-point detect')
has(step(sp.cf).prompt, /^info host_prompt active=1 kind=open-file .* text="" event=open$/, 'plain prompt opens empty text')
has(step(sp.cf).panels, /^info host_prompt_panel active=1 kind=open-file .* title="Open file"/, 'plain prompt panel')
has(step(sp.action).reqs, new RegExp('op=open-file .*"path":"' + escPath(work + '/plain.txt') + '","replace":true'), 'plain Enter request exact path')
none(step(sp.action).reqs, /"create":true/, 'plain existing no create')
has(step(sp.action).results, new RegExp('host_prompt_result kind=open-file action=submit path="' + escPath(work + '/plain.txt') + '" ok=1 response_ok=1 code=$'), 'plain result')
has([step(sp.action).line], new RegExp('active_kind=editable active_title="' + escPath(work + '/plain.txt') + '"'), 'plain active target')

// 2-5. URL-encoded space, ~/ home, absolute /, ANSI-colored path.
function expectEnter(name, expectedTitle, expectedPath) {
  const s = meta.steps[name]
  at(s.cf, /^info host_open_at_point .*source=key arg=4 found=1 protocol=file placeholder=1 .*reason=ok /, name + ' detect')
  req(s.action, new RegExp('op=open-file .*"path":"' + escPath(expectedPath) + '","replace":true'), name + ' request')
  none(step(s.action).reqs, /"create":true/, name + ' no create')
  has([step(s.action).line], new RegExp('active_kind=editable active_title="' + escPath(expectedPath) + '"'), name + ' active')
}
expectEnter('space_url', 'space file.txt', work + '/space file.txt')
expectEnter('tilde', 'homefile.txt', home + '/homefile.txt')
expectEnter('abs', 'direct.txt', work + '/direct.txt')
expectEnter('ansi', 'ansi.txt', work + '/ansi.txt')

// 6-9. relative/plain, https, empty line, cursor on space: no placeholder.
for (const [ name, reason, found, proto ] of [
  [ 'relative', 'no_url', 0, 'none' ],
  [ 'https', 'non_file_url', 1, 'https' ],
  [ 'empty', 'empty_line', 0, 'none' ],
  [ 'space_cursor', 'cursor_space', 0, 'none' ]
]) {
  const s = meta.steps[name]
  at(s.cf, new RegExp('^info host_open_at_point .*source=key arg=4 found=' + found + ' protocol=' + proto + ' placeholder=0 path_len=0 reason=' + reason + ' no_mutation=1$'), name + ' detect ' + reason)
  pOpen(s.cf, /^info host_prompt_open .*arg=4 at_point=1 found=[01] protocol=\S+ placeholder=0 placeholder_len=0 /, name + ' open blank')
  noReq(s.action, /op=open-file/, name + ' Enter-empty cancel no request')
  has(step(s.action).prompt, /^info host_prompt active=1 kind=open-file .* event=cancel$/, name + ' cancel')
}

// 10-11. Token punctuation boundaries: leading '(' -> no URL; trailing comma
// stays in the URL pathname token exactly like Bred urlAt.
{
  const s = meta.steps.punct_start
  at(s.cf, /^info host_open_at_point .*found=0 protocol=none placeholder=0 path_len=0 reason=no_url /, 'punct_start no_url')
  noReq(s.action, /op=open-file/, 'punct_start no request')
}
{
  const s = meta.steps.punct_end
  const wantLen = work.length + '/punct.txt,'.length
  at(s.cf, new RegExp('^info host_open_at_point .*found=1 protocol=file placeholder=1 path_len=' + wantLen + ' reason=ok '), 'punct_end includes comma')
  pOpen(s.cf, /^info host_prompt_open .*arg=4 at_point=1 found=1 protocol=file placeholder=1 /, 'punct_end placeholder')
  noReq(s.action, /op=open-file/, 'punct_end no request')
}

// 12-14. Token start/last/middle boundaries + combined C-u C-x C-f token.
expectEnter('token_start', 'direct.txt', work + '/direct.txt')
expectEnter('token_last', 'direct.txt', work + '/direct.txt')
has(step(meta.steps.token_mid.cuf).at, /^info host_open_at_point .*source=key arg=4 found=1 protocol=file placeholder=1 .*reason=ok /, 'combined C-u C-x C-f detect')
req(meta.steps.token_mid.action, new RegExp('op=open-file .*"path":"' + escPath(work + '/direct.txt') + '"'), 'combined token_mid opens direct')
expectEnter('unicode', 'uni-é-文件.txt', work + '/uni-é-文件.txt')

// 15-17. Oversized token, encoded NUL, invalid UTF-8 rejected safely.
for (const [ name, reason ] of [
  [ 'oversized', 'oversized' ],
  [ 'nul', 'invalid_path' ],
  [ 'badutf8', 'invalid_utf8' ]
]) {
  const s = meta.steps[name]
  at(s.cf, new RegExp('^info host_open_at_point .*found=1 protocol=file placeholder=0 path_len=0 reason=' + reason + ' no_mutation=1$'), name + ' safe reject ' + reason)
  pOpen(s.cf, /^info host_prompt_open .*arg=4 at_point=1 found=1 protocol=file placeholder=0 placeholder_len=0 /, name + ' blank placeholder')
  noReq(s.action, /op=open-file/, name + ' no request')
}

// 18-19. file://host ignored per Bred url.pathname; query stripped.
expectEnter('file_host', 'plain.txt', work + '/plain.txt')
expectEnter('file_query', 'plain.txt', work + '/plain.txt')

// 20. Normal C-x C-f without C-u stays blank arg=1.
{
  const s = meta.steps.normal_key
  pOpen(s.cf, /^info host_prompt_open event=open kind=open-file source=key arg=1 at_point=0 found=0 protocol=none placeholder=0 placeholder_len=0 /, 'normal C-x C-f blank')
  none(step(s.cf).at, /^info host_open_at_point /, 'normal C-x C-f no at-point log')
  has(step(s.cf).prompt, /^info host_prompt active=1 kind=open-file .* text="" event=open$/, 'normal blank prompt text')
  noReq(s.action, /op=open-file/, 'normal blank Enter cancel')
}

// 21. C-u C-u gives arg=16: atPoint predicate u == 4 false -> blank prompt.
{
  const s = meta.steps.double_cu
  has(step(s.cu1).universal, /^info host_universal action=press arg=4 chain=1 /, 'first C-u arg=4')
  has(step(s.cu2).universal, /^info host_universal action=press arg=16 chain=2 /, 'second C-u arg=16')
  has(step(s.cu2).shows, /^info pending_sequence action=show seq="C-u C-u" context=service reason=prefix$/, 'C-u C-u pending show')
  pOpen(s.cf, /^info host_prompt_open .*arg=16 at_point=0 found=0 protocol=none placeholder=0 /, 'C-u C-u no at-point')
  none(step(s.cf).at, /^info host_open_at_point /, 'C-u C-u no detect')
  noReq(s.action, /op=open-file/, 'C-u C-u blank cancel')
}

// 22-23. Cancel/consume: Escape and unbound C-u C-x z reset argument.
{
  const s = meta.steps.cancel_cu_escape
  has(step(s.cancel).clears, /^info pending_sequence action=clear seq="C-u" context=service reason=cancel$/, 'C-u Escape clear cancel')
  pOpen(s.cf, /^info host_prompt_open .*arg=1 at_point=0 /, 'C-u Escape resets arg')
  noReq(s.action, /op=open-file/, 'after cancel blank cancel')
}
{
  const s = meta.steps.cancel_cu_other
  has(step(s.bad).clears, /^info pending_sequence action=clear seq="C-u C-x" context=service reason=resolved$/, 'C-u C-x z resolves prefix')
  none(step(s.bad).shows, /^info pending_sequence action=show seq="C-u C-x z"/, 'unbound C-u C-x z no stuck show')
  pOpen(s.cf2, /^info host_prompt_open .*arg=1 at_point=0 /, 'C-u C-x z resets arg')
  noReq(s.action, /op=open-file/, 'after bad blank cancel')
}

// 24-25. C-u + command run open file and command run universal argument.
{
  const s = meta.steps.cmd_after_cu
  pOpen(s.cmd, /^info host_prompt_open .*kind=open-file source=command arg=4 at_point=1 found=1 protocol=file placeholder=1 /, 'script command after C-u at-point')
  has(step(s.cmd).commands, /^info host_command kind=execute command="open file" source=direct context=service ok=1 /, 'script open file command executes')
  req(s.action, new RegExp('op=open-file .*"path":"' + escPath(work + '/plain.txt') + '"'), 'script command C-u opens plain')
}
{
  const s = meta.steps.command_univ
  has(step(s.univ).commands, /^info host_command kind=execute command="universal argument" source=direct context=service ok=1 /, 'universal argument command executes')
  has(step(s.univ).universal, /^info host_universal action=press arg=4 chain=1 /, 'universal argument command arg=4')
  pOpen(s.cmd, /^info host_prompt_open .*kind=open-file source=command arg=4 at_point=1 found=1 protocol=file placeholder=1 /, 'command universal arg open at-point')
  req(s.action, new RegExp('op=open-file .*"path":"' + escPath(work + '/plain.txt') + '"'), 'command univ opens plain')
}

// 26-27. C-u A-x execute open file path and cancel reset.
{
  const s = meta.steps.ax_cancel
  has(step(s.ax).prompt, /^info host_prompt active=1 kind=execute .* event=open$/, 'C-u A-x opens execute')
  has(step(s.cancel).prompt, /^info host_prompt active=1 kind=execute .* event=cancel$/, 'C-u A-x Escape cancels execute')
  pOpen(s.cf, /^info host_prompt_open .*arg=1 at_point=0 /, 'A-x cancel resets universal arg')
  noReq(s.action, /op=open-file/, 'A-x cancel next blank cancel')
}
{
  const s = meta.steps.ax_open
  has(step(s.ax).prompt, /^info host_prompt active=1 kind=execute .* event=open$/, 'A-x open execute')
  pOpen(s.submit, /^info host_prompt_open .*kind=open-file source=command arg=4 at_point=1 found=1 protocol=file placeholder=1 /, 'A-x selected open file at-point')
  req(s.action, new RegExp('op=open-file .*"path":"' + escPath(work + '/plain.txt') + '"'), 'A-x open file Enter request')
}

// 28. C-u + profile binding C-c o open file.
{
  const s = meta.steps.profile_open
  has(step(s.o).commands, /^info host_command kind=execute command="open file" source=key /, 'profile binding open file command log')
  has(step(s.o).bindings, /^info profile_binding key="C-c o" command="open file" source=key$/, 'profile binding log')
  pOpen(s.o, /^info host_prompt_open .*kind=open-file source=key arg=4 at_point=1 found=1 protocol=file placeholder=1 /, 'profile C-u open at-point')
  req(s.action, new RegExp('op=open-file .*"path":"' + escPath(work + '/plain.txt') + '"'), 'profile C-u opens plain')
}

// 29. Prompt C-u is the Bred universal-argument prefix (does not clear typed
// text); the next prompt key consumes/resets it, and C-a C-k clears Bred-style.
{
  const s = meta.steps.prompt_cu_local
  has(step(s.text).prompt, /^info host_prompt active=1 kind=open-file .* text="abc" event=edit$/, 'prompt typed abc')
  has(step(s.cu).universal, /^info host_universal action=press arg=4 chain=1 source=key command="universal argument"$/, 'prompt C-u presses universal arg')
  has(step(s.cu).shows, /^info pending_sequence action=show seq="C-u" context=service reason=prefix$/, 'prompt C-u pending show')
  has(step(s.cu).prompt, /^info host_prompt active=1 kind=open-file .* text="abc"/, 'prompt C-u does not clear text')
  none(step(s.cu).prompt, /text="" event=edit/, 'prompt C-u did not clear')
  has(step(s.clear).prompt, /^info host_prompt active=1 kind=open-file .* text="" event=edit$/, 'prompt C-a C-k clears text')
  none(step(s.clear).universal, /^info host_universal /, 'prompt C-a C-k does not press universal arg')
  has(step(s.action).prompt, /^info host_prompt active=1 kind=open-file .* event=cancel$/, 'prompt Escape cancel after clear')
}

// 30. Non-editable Dir surface: opens normal blank prompt, no detection.
{
  const s = meta.steps.non_editable_dir
  pOpen(s.cf, /^info host_prompt_open .*source=key arg=4 at_point=1 found=0 protocol=none placeholder=0 placeholder_len=0 /, 'Dir non-editable blank prompt')
  at(s.cf, /^info host_open_at_point .*found=0 protocol=none placeholder=0 path_len=0 reason=non_editable no_mutation=1$/, 'Dir non_editable reason')
  noReq(s.action, /op=open-file/, 'Dir non-editable cancel no request')
}

// 31. Editing replaces/edits normally + Tab still completes; Escape cancels.
{
  const s = meta.steps.edit_tab
  pOpen(s.cf, /^info host_prompt_open .*arg=4 at_point=1 found=1 protocol=file placeholder=1 /, 'edit_tab at-point placeholder')
  has(step(s.text).prompt, /^info host_prompt active=1 kind=open-file .* text="pla" event=edit$/, 'edit text replaces ghost')
  has(step(s.text).suggests, /kind=open-file text="pla" dir="\." partial="pla" count=1 .*candidates="plain\.txt"/, 'edit suggestion uses workspace listing')
  has(step(s.tab).suggests, /kind=open-file text="plain\.txt" dir="\." partial="plain\.txt" count=1 .*candidates="plain\.txt".*event=complete$/, 'Tab completion still works')
  noReq(s.escape, /op=open-file/, 'edit_tab Escape no request')
}

// No open_at_point probe omitted earlier and every placeholder path stays out
// of host_open_at_point logs (no raw token/path/secret leak in additive logs).
if (lines.some(l => l.startsWith('info host_open_at_point ') && (l.includes(work) || l.includes(home))))
  fail('host_open_at_point log leaked raw path')
if (lines.some(l => l.startsWith('info host_universal ') && (l.includes(work) || l.includes(home))))
  fail('host_universal log leaked raw path')
console.log('  cu-open-file at-point/prefix/cancel/cmd/A-x/profile assertions PASS')
NODE

# Live rawkey path: C-u (Ctrl+u) C-x C-f -> placeholder -> Enter opens path.
run_cu_host raw "$CU_DIR/raw.txt" \
  --ppm-step-dir "$CU_RAW_STEPS" --ppm "$CU_DIR/raw.ppm" \
  --width 800 --height 400
grep -q '^info host_universal action=press arg=4 chain=1 source=key ' "$CU_DIR/raw.out" || {
  echo "test: 183 rawkey live C-u universal press missing" >&2
  grep -E 'host_universal|pending_sequence|host_open_at_point|host_prompt_open|key source=' "$CU_DIR/raw.out" | tail -30 >&2 || true
  exit 1
}
grep -q '^info host_open_at_point event=detect source=key arg=4 found=1 protocol=file placeholder=1 .* reason=ok ' "$CU_DIR/raw.out" || {
  echo "test: 183 rawkey live C-u C-x C-f at-point missing" >&2
  grep -E 'host_open_at_point|host_prompt_open|key source=' "$CU_DIR/raw.out" | tail -30 >&2 || true
  exit 1
}
grep -q '^info pending_sequence action=show seq="C-u" context=service reason=prefix$' "$CU_DIR/raw.out" || {
  echo "test: 183 rawkey live pending C-u show missing" >&2
  exit 1
}
grep -q "op=open-file .*\"path\":\"$CU_WORK/plain.txt\",\"replace\":true" "$CU_DIR/raw.out" || {
  echo "test: 183 rawkey live Enter did not open at-point plain.txt" >&2
  grep 'window_request' "$CU_DIR/raw.out" | tail -10 >&2 || true
  exit 1
}
echo "test: PASS rawkey live C-u C-x C-f at-point open"

# Prompt placeholder PPM evidence: normal blank open-file prompt vs C-u ghost
# must render differently; cancel restores baseline frame.
check_ppm_ink "$CU_STEPS/step-01.ppm" 800 400 100
NORMAL_STEP=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).steps.normal_key.cf)' "$CU_DIR/meta.json")
decode_step=$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1])).steps.plain_url.cf)' "$CU_DIR/meta.json")
NORMAL_PPM=$(printf '%s/step-%02d.ppm' "$CU_STEPS" "$NORMAL_STEP")
DECODE_PPM=$(printf '%s/step-%02d.ppm' "$CU_STEPS" "$decode_step")
check_ppm_ink "$NORMAL_PPM" 800 400 100
check_ppm_ink "$DECODE_PPM" 800 400 100
if cmp -s "$NORMAL_PPM" "$DECODE_PPM"; then
  echo "test: 183 C-u placeholder prompt PPM did not differ from blank prompt" >&2
  exit 1
fi
check_ppm_ink "$CU_DIR/main.ppm" 800 400 100

# Dark/light/modern/narrow/scale2 placeholder prompt panel PPM evidence.
run_cu_host pal-dark "$CU_DIR/pal.txt" \
  --ppm-step-dir "$CU_PAL_STEPS" --ppm "$CU_DIR/pal-dark.ppm" \
  --width 800 --height 400
run_cu_host pal-light "$CU_DIR/pal.txt" \
  --ppm-step-dir "$CU_DIR/light-steps" --ppm "$CU_DIR/pal-light.ppm" \
  --width 800 --height 400 --theme light
run_cu_host pal-modern-dark "$CU_DIR/pal.txt" \
  --ppm-step-dir "$CU_DIR/md-steps" --ppm "$CU_DIR/pal-modern-dark.ppm" \
  --width 800 --height 400 --theme modern-dark
run_cu_host pal-modern-light "$CU_DIR/pal.txt" \
  --ppm-step-dir "$CU_DIR/ml-steps" --ppm "$CU_DIR/pal-modern-light.ppm" \
  --width 800 --height 400 --theme modern-light
run_cu_host pal-narrow "$CU_DIR/pal.txt" \
  --ppm-step-dir "$CU_DIR/narrow-steps" --ppm "$CU_DIR/pal-narrow.ppm" \
  --width 390 --height 400
for name in dark light modern-dark modern-light narrow; do
  grep -q '^info host_open_at_point .*arg=4 found=1 protocol=file placeholder=1 ' \
    "$CU_DIR/pal-$name.out" || {
    echo "test: 183 palette $name missing at-point placeholder" >&2
    exit 1
  }
  grep -q '^info host_prompt_panel active=1 kind=open-file ' \
    "$CU_DIR/pal-$name.out" || {
    echo "test: 183 palette $name missing prompt panel" >&2
    exit 1
  }
done
check_ppm_ink "$CU_DIR/pal-dark.ppm" 800 400 100
check_ppm_ink "$CU_DIR/pal-light.ppm" 800 400 100
check_ppm_ink "$CU_DIR/pal-modern-dark.ppm" 800 400 100
check_ppm_ink "$CU_DIR/pal-modern-light.ppm" 800 400 100
check_ppm_ink "$CU_DIR/pal-narrow.ppm" 390 400 100
if cmp -s "$CU_DIR/pal-dark.ppm" "$CU_DIR/pal-light.ppm"; then
  echo "test: 183 dark/light placeholder PPM identical" >&2
  exit 1
fi
if cmp -s "$CU_DIR/pal-dark.ppm" "$CU_DIR/pal-modern-dark.ppm"; then
  echo "test: 183 dark/modern placeholder PPM identical" >&2
  exit 1
fi

# Scale=2 private headless Weston.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-cu2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$CU_DIR/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-cu2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$CU_DIR/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-cu2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-cu2" ] || {
  echo "test: 183 scale2 weston socket missing" >&2
  cat "$CU_DIR/weston-s2.log" >&2 || true
  exit 1
}
CU_WAYLAND_DISPLAY=wayland-test-cu2 run_cu_host pal-scale2 \
  "$CU_DIR/pal.txt" --ppm-step-dir "$CU_DIR/s2-steps" \
  --ppm "$CU_DIR/pal-scale2.ppm" --width 800 --height 400 \
  --theme modern-light
kill -TERM -"$WESTON2_PID" 2>/dev/null || true
i=0
while kill -0 "$WESTON2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done
kill -KILL -"$WESTON2_PID" 2>/dev/null || true
wait "$WESTON2_PID" 2>/dev/null || true
WESTON2_PID=""
grep -q '^info host_open_at_point .*arg=4 found=1 protocol=file placeholder=1 ' \
  "$CU_DIR/pal-scale2.out" || {
  echo "test: 183 scale2 missing at-point placeholder" >&2
  exit 1
}
check_ppm_ink "$CU_DIR/pal-scale2.ppm" 1600 800 100
echo "test: PASS C-u open-file placeholder PPM dark/light/modern/narrow/scale2"

# Cancel/no-mutation: every cancelled prompt produced no open-file request;
# workspace files unchanged except none (only existing files opened).
if find "$CU_WORK" -maxdepth 1 -type f -exec grep -Fq "$CU_TOKEN_VALUE" {} + 2>/dev/null ||
   grep -Fq "$CU_TOKEN_VALUE" "$CU_DIR"/*.out "$CU_DIR"/*.err \
     "$CU_DIR"/svc.* 2>/dev/null; then
  echo "test: 183 capability token leaked into output/log/workspace" >&2
  exit 1
fi
if [ -e "$CU_WORK/foo.txt" ] || [ -e "$CU_WORK/brandnew.txt" ]; then
  echo "test: 183 cancel/blank prompt created unexpected file" >&2
  exit 1
fi
echo "test: PASS host C-u universal argument open-file at-point"

cat >"$CU_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CU_SOCK" --token-file "$CU_TOKEN" --role command \
  --session ses_cu_quit <"$CU_DIR/quit.jsonl" \
  >"$CU_DIR/quit.out" 2>"$CU_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
if [ "$rc" -ne 0 ]; then
  echo "test: 183 service quit exit want 0 got $rc" >&2
  cat "$CU_DIR/svc.err" >&2 || true
  exit 1
fi
[ ! -e "$CU_SOCK" ] && [ ! -e "$CU_TOKEN" ] || {
  echo "test: 183 service cleanup incomplete" >&2
  exit 1
}
