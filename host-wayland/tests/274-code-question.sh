#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 274. Bred `code question` command: mkdir -p ~/tmp/question, open a Code
# draft bound to that directory (or focus its existing Code draft/session),
# submit creates the session in that directory, second invocation reuses the
# existing view, and mkdir failures yell with no mutation.
CQ_DIR="$TMP/code-question"
CQ_RUNTIME="$CQ_DIR/runtime"
CQ_HOME="$CQ_DIR/home"
CQ_WORK="$CQ_DIR/work"
CQ_SOCK="$CQ_RUNTIME/context.sock"
CQ_TOKEN="$CQ_RUNTIME/token"
CQ_RESTORE="$CQ_DIR/restore.json"
CQ_STEPS="$CQ_DIR/steps"
CQ_FAIL_HOME="$CQ_DIR/failhome/home"
CQ_FAIL_STEPS="$CQ_DIR/fail-steps"
CQ_FIXTURE="$CQ_DIR/empty.events.jsonl"
mkdir -p "$CQ_RUNTIME" "$CQ_HOME" "$CQ_WORK" "$CQ_STEPS" \
  "$CQ_FAIL_HOME" "$CQ_FAIL_STEPS"
chmod 700 "$CQ_RUNTIME"
printf 'package main\n' >"$CQ_WORK/main.go"
printf 'x\n' >"$CQ_FAIL_HOME/tmp"
printf '{"type":"server.connected","data":{}}\n' >"$CQ_FIXTURE"

HOME="$CQ_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$CQ_RUNTIME" \
  --work "$CQ_WORK" --context-id ctx-host-code-question --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CQ_FIXTURE" --restore-file "$CQ_RESTORE" \
  >"$CQ_DIR/svc.out" 2>"$CQ_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CQ_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 274 service exited early" >&2
    cat "$CQ_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CQ_SOCK" ] || {
  echo "test: 274 service socket missing" >&2
  cat "$CQ_DIR/svc.err" >&2 || true
  exit 1
}
CQ_TOKEN_VALUE=$(cat "$CQ_TOKEN")

cat >"$CQ_DIR/script.txt" <<EOF
open-dir $CQ_WORK
command run code question
current-dir
command run code question
text quick question
key Enter
current-dir
command run code question
EOF
set +e
HOME="$CQ_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$CQ_SOCK" --token-file "$CQ_TOKEN" \
  --role edit --work "$CQ_WORK" --exit-after-ready \
  --script "$CQ_DIR/script.txt" --ppm-step-dir "$CQ_STEPS" \
  --ppm "$CQ_DIR/run.ppm" --width 800 --height 400 \
  >"$CQ_DIR/run.out" 2>"$CQ_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 274 host exited $rc" >&2
  cat "$CQ_DIR/run.out" "$CQ_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CQ_DIR/run.err" || {
  echo "test: 274 host missing ready stage" >&2
  cat "$CQ_DIR/run.out" "$CQ_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$CQ_DIR/run.out"; then
  echo "test: 274 script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CQ_DIR/run.out" >&2 || true
  exit 1
fi
[ -d "$CQ_HOME/tmp/question" ] || {
  echo "test: 274 ~/tmp/question was not created" >&2
  exit 1
}

CQ_DIR="$CQ_DIR" CQ_QUESTION_REAL=$(cd "$CQ_HOME/tmp/question" && pwd -P) \
  node <<'NODE'
const fs = require('fs')
const path = require('path')
const lines = fs.readFileSync(path.join(process.env.CQ_DIR, 'run.out'), 'utf8').split('\n')
const question = process.env.CQ_QUESTION_REAL
const steps = {}
let pending = { reqs: [], cmds: [], says: [], prompts: [], cds: [], newopens: [] }
function fail(msg) { console.error('test: 274 ' + msg); process.exit(1) }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_command kind=')) pending.cmds.push(line)
  else if (line.startsWith('info host_say ')) pending.says.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_current_dir kind=active ')) pending.cds.push(line)
  else if (line.startsWith('info code_new action=open ')) pending.newopens.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { reqs: [], cmds: [], says: [], prompts: [], cds: [], newopens: [] }
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function req(n, re, desc) {
  one(step(n).reqs, re, desc)
}
const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const qesc = esc(question)

// Step 2: `code question` creates the directory and opens a bound code-new draft.
one(step(2).cmds, /^info host_command kind=execute command="code question" source=direct context=service ok=1 result=ok /, 'code question command ok')
req(2, new RegExp('op=builtin .*fields="action":"open","surface":"code-new","dir":"' + qesc + '"'), 'code-new open bound to question dir')
one(step(2).prompts, /^info host_prompt active=1 kind=code-new .*text="" event=open$/, 'question draft prompt open')
one(step(2).newopens, /^info code_new action=open source=command view=view-[0-9]+ /, 'question draft open log')
none(step(2).reqs, /op=code-session /, 'question draft did not create session early')

// Step 3: active draft current dir is the question directory.
one(step(3).cds, new RegExp('current_dir="' + qesc + '"'), 'question draft current dir')

// Step 4: second `code question` focuses the existing draft, no duplicate open.
one(step(4).cmds, /^info host_command kind=execute command="code question" source=direct context=service ok=1 result=ok /, 'second code question command ok')
req(4, /op=focus .*"view":"view-[0-9]+"/, 'second invocation focuses existing draft')
one(step(4).says, /^info host_say .*text="Switched to Code buffer"$/, 'second invocation switch say')
none(step(4).reqs, /op=builtin .*"surface":"code-new"/, 'second invocation did not open another draft')
none(step(4).newopens, /./, 'second invocation no new code_new open')

// Steps 5-6: submit creates the session in question dir and sends first prompt.
one(step(5).prompts, /^info host_prompt active=1 kind=code-new .*text="quick question" event=edit$/, 'question text edit')
req(6, /op=code-session .*"action":"create","title":"quick question","agent":"planner"/, 'question session create')
req(6, /op=code-prompt .*"text":"quick question"/, 'question initial prompt')
one(step(7).cds, new RegExp('current_dir="' + qesc + '"'), 'created session current dir is question dir')

// Step 8: third `code question` focuses the existing Code session.
one(step(8).cmds, /^info host_command kind=execute command="code question" source=direct context=service ok=1 result=ok /, 'third code question command ok')
req(8, /op=focus .*"view":"view-[0-9]+"/, 'third invocation focuses existing session')
one(step(8).says, /^info host_say .*text="Switched to Code buffer"$/, 'third invocation switch say')
none(step(8).reqs, /op=builtin .*"surface":"code-new"/, 'third invocation did not open another draft')
none(step(8).reqs, /op=code-session /, 'third invocation did not create another session')

const builtins = lines.filter(l => /^info window_request .*op=builtin .*fields="action":"open","surface":"code-new"/.test(l))
if (builtins.length !== 1)
  fail('expected exactly 1 code-new draft open, got ' + builtins.length)
const creates = lines.filter(l => /^info window_request .*op=code-session /.test(l))
if (creates.length !== 1)
  fail('expected exactly 1 code-session create, got ' + creates.length)
const focus = lines.filter(l => /^info window_request .*op=focus /.test(l))
if (focus.length !== 2)
  fail('expected exactly 2 focus requests, got ' + focus.length)
console.log('  code question command/draft/focus/create assertions PASS')
NODE

cat >"$CQ_DIR/fail-script.txt" <<EOF
open-dir $CQ_WORK
command run code question
EOF
set +e
HOME="$CQ_FAIL_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CQ_SOCK" --token-file "$CQ_TOKEN" \
  --role edit --work "$CQ_WORK" --exit-after-ready \
  --script "$CQ_DIR/fail-script.txt" --ppm-step-dir "$CQ_FAIL_STEPS" \
  --ppm "$CQ_DIR/fail.ppm" --width 800 --height 400 \
  >"$CQ_DIR/fail.out" 2>"$CQ_DIR/fail.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 274 failure host exited $rc" >&2
  cat "$CQ_DIR/fail.out" "$CQ_DIR/fail.err" >&2 || true
  exit 1
fi
grep -q '^info host_yell source=.*text="code question: cannot create question directory"' "$CQ_DIR/fail.out" || {
  echo "test: 274 mkdir failure yell missing" >&2
  grep 'host_yell\|host_command' "$CQ_DIR/fail.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="code question" .*ok=0 result=error' "$CQ_DIR/fail.out" || {
  echo "test: 274 mkdir failure command did not fail" >&2
  grep 'host_command' "$CQ_DIR/fail.out" >&2 || true
  exit 1
}
if grep -q '^info window_request .*op=builtin .*surface":"code-new' "$CQ_DIR/fail.out"; then
  echo "test: 274 mkdir failure still opened a draft" >&2
  exit 1
fi
if grep -Fq "$CQ_TOKEN_VALUE" "$CQ_DIR"/*.out "$CQ_DIR"/*.err \
   "$CQ_DIR"/svc.* "$CQ_RESTORE" "$CQ_WORK"/main.go 2>/dev/null; then
  echo "test: 274 capability token leaked into output/log/workspace/restore" >&2
  exit 1
fi
cat >"$CQ_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CQ_SOCK" --token-file "$CQ_TOKEN" --role command \
  --session ses_cq_quit <"$CQ_DIR/quit.jsonl" \
  >"$CQ_DIR/quit.out" 2>"$CQ_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 274 service quit exit want 0 got $rc" >&2; cat "$CQ_DIR/svc.err" >&2 || true; exit 1; }

# Container-backed path: mount fetch and create resolve the question directory.
CQ2_DIR="$CQ_DIR/container"
CQ2_RUNTIME="$CQ2_DIR/runtime"
CQ2_HOME="$CQ2_DIR/home"
CQ2_WORK="$CQ2_DIR/work"
CQ2_STEPS="$CQ2_DIR/steps"
CQ2_SUP_LOG="$CQ2_DIR/sup.log"
CQ2_FIXTURE="$CQ2_DIR/mounts.json"
CQ2_SUP="$CQ2_DIR/fake-supervisor"
mkdir -p "$CQ2_RUNTIME" "$CQ2_HOME" "$CQ2_WORK" "$CQ2_STEPS"
chmod 700 "$CQ2_RUNTIME"
printf 'package main\n' >"$CQ2_WORK/main.go"
printf '{"candidates":[],"defaults":[]}\n' >"$CQ2_FIXTURE"
: >"$CQ2_SUP_LOG"
cat >"$CQ2_SUP" <<'EOF'
#!/usr/bin/env node
const Fs = require('fs')
const Path = require('path')
let input = ''
process.stdin.on('data', c => { input += c })
process.stdin.on('end', () => {
  let req = {}
  try { req = input.trim() ? JSON.parse(input) : {} } catch {}
  const log = process.env.FAKE_SUP_LOG
  if (log) {
    try {
      Fs.appendFileSync(log, JSON.stringify({ request: req }) + '\n')
    }
    catch {}
  }
  const dir = process.env.FAKE_SUP_DIR
  const bufferId = req.buffer_id || 'buf'
  const metaDir = Path.join(dir, 'sup-' + bufferId)
  Fs.mkdirSync(metaDir, { recursive: true, mode: 0o700 })
  const pwFile = Path.join(metaDir, 'password')
  Fs.writeFileSync(pwFile, 'pw-' + bufferId, { mode: 0o600 })
  Fs.chmodSync(pwFile, 0o600)
  process.stdout.write(JSON.stringify({
    schema: 'trich-opencode-buffer/v1',
    action: 'started',
    ok: true,
    url: 'http://127.0.0.1:1',
    password_file: pwFile,
    metadata_dir: metaDir,
    container: 'fake-container-' + bufferId,
    buffer_id: bufferId,
    work: req.work || '',
    mounts: req.mounts || [],
    mounts_hash: req.mounts_hash || '',
    image: req.image || '',
    runtime: 'docker',
    version: 'fake-1',
  }) + '\n')
})
EOF
chmod 755 "$CQ2_SUP"
CQ2_SOCK="$CQ2_RUNTIME/context.sock"
CQ2_TOKEN="$CQ2_RUNTIME/token"
HOME="$CQ2_HOME" XDG_RUNTIME_DIR="$RUNTIME" FAKE_SUP_LOG="$CQ2_SUP_LOG" \
  FAKE_SUP_DIR="$CQ2_DIR" "$GO_WRAPPER" --service socket \
  --runtime-dir "$CQ2_RUNTIME" --work "$CQ2_WORK" \
  --context-id ctx-host-code-question-container --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-supervisor "$CQ2_SUP" --opencode-mounts-fixture "$CQ2_FIXTURE" \
  --opencode-container-timeout-ms 1000 \
  >"$CQ2_DIR/svc.out" 2>"$CQ2_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CQ2_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 274 container service exited early" >&2
    cat "$CQ2_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CQ2_SOCK" ] || {
  echo "test: 274 container service socket missing" >&2
  cat "$CQ2_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$CQ2_DIR/script.txt" <<EOF
command run code question
text container question
key Enter
EOF
set +e
HOME="$CQ2_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$CQ2_SOCK" --token-file "$CQ2_TOKEN" \
  --role edit --work "$CQ2_WORK" --exit-after-ready \
  --script "$CQ2_DIR/script.txt" --ppm-step-dir "$CQ2_STEPS" \
  --ppm "$CQ2_DIR/run.ppm" --width 800 --height 400 \
  >"$CQ2_DIR/run.out" 2>"$CQ2_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 274 container host exited $rc" >&2
  cat "$CQ2_DIR/run.out" "$CQ2_DIR/run.err" >&2 || true
  exit 1
fi
[ -d "$CQ2_HOME/tmp/question" ] || {
  echo "test: 274 container ~/tmp/question was not created" >&2
  exit 1
}
CQ2_DIR="$CQ2_DIR" CQ2_QUESTION_REAL=$(cd "$CQ2_HOME/tmp/question" && pwd -P) \
  node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.CQ2_DIR
const question = process.env.CQ2_QUESTION_REAL
const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const qesc = esc(question)
const out = fs.readFileSync(path.join(dir, 'run.out'), 'utf8')
const mountReq = out.split('\n').find(l => l.startsWith('info window_request ') && /op=code-mounts /.test(l))
if (!mountReq || !mountReq.includes('"work":"' + question + '"')) {
  console.error('test: 274 container code-mounts work mismatch: ' + JSON.stringify(mountReq))
  process.exit(1)
}
const log = fs.readFileSync(path.join(dir, 'sup.log'), 'utf8').split('\n').filter(l => l.trim()).map(l => JSON.parse(l))
const ensures = log.filter(e => e.request && e.request.action === 'ensure')
if (ensures.length !== 1 || ensures[0].request.work !== question) {
  console.error('test: 274 container ensure work mismatch: ' + JSON.stringify(ensures))
  process.exit(1)
}
if (!out.includes('"action":"create","title":"container question","agent":"planner"'))
  console.error('test: 274 container create request missing')
else
  console.log('  code question container work/mount assertions PASS')
NODE
cat >"$CQ2_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CQ2_SOCK" --token-file "$CQ2_TOKEN" --role command \
  --session ses_cq2_quit <"$CQ2_DIR/quit.jsonl" \
  >"$CQ2_DIR/quit.out" 2>"$CQ2_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: 274 container service quit exit want 0 got $rc" >&2; cat "$CQ2_DIR/svc.err" >&2 || true; exit 1; }
echo "test: PASS 274 code question command/dir/reuse/failure"
