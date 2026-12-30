#!/bin/sh
# weight: 5000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 171 (todo 141): focused close-buffer availability/cleanup across all buffers.
# `close buffer` metadata is global/service+core; C-x k, A-x, `command run`,
# profile bindings and describe-key reach it on Code/container sessions,
# shell/compile output, top/processes, host prompts, persistent builtins, Dir,
# Markdown and editable buffers. Closing focused Code stops only its own
# container/supervisor entry, leaves other sessions alive, removes views from
# layout/ring, advances seq and falls back deterministically; area/window tabs
# were removed entirely (covered in 080/189 no-tab host). PPM ink and
# capability-token/supervisor-secret non-leak.
CB_DIR="$TMP/closeall"
CB_RUNTIME="$CB_DIR/runtime"
CB_WORK="$CB_DIR/work"
CB_SOCK="$CB_RUNTIME/context.sock"
CB_TOKEN="$CB_RUNTIME/token"
CB_FIXTURE="$CB_DIR/mounts-empty.json"
CB_SUP="$CB_DIR/fake-supervisor"
CB_SUPLOG="$CB_DIR/sup.log"
CB_PROFILE="$CB_DIR/profile.json"
CB_STEPS="$CB_DIR/steps"
CB_SECRET="CLOSEALL_SUPERVISOR_SECRET_141"
mkdir -p "$CB_RUNTIME" "$CB_WORK" "$CB_STEPS"
chmod 700 "$CB_RUNTIME"
printf 'alpha\n' >"$CB_WORK/a.txt"
printf 'beta\n' >"$CB_WORK/b.txt"
printf '# Sample\n\nclose all buffers\n' >"$CB_WORK/sample.md"
cat >"$CB_FIXTURE" <<'EOF'
{"candidates":[],"defaults":[]}
EOF
cat >"$CB_SUP" <<'EOF'
#!/usr/bin/env node
const Fs = require('fs')
const Path = require('path')
let input = ''
process.stdin.on('data', c => { input += c })
process.stdin.on('end', () => {
  let req = {}
  try { req = input.trim() ? JSON.parse(input) : {} } catch {}
  const log = process.env.CB_SUP_LOG
  if (log) {
    try {
      Fs.appendFileSync(log, JSON.stringify({
        argv: process.argv.slice(2),
        action: req.action || '',
        buffer_id: req.buffer_id || '',
      }) + '\n')
    } catch {}
  }
  const dir = process.env.CB_SUP_DIR
  const bufferId = req.buffer_id || 'buf'
  if (req.action === 'stop') {
    process.stdout.write(JSON.stringify({
      schema: 'trich-opencode-buffer/v1',
      action: 'stopped',
      ok: true,
      stopped: true,
      not_running: true,
      container: 'fake-container-' + bufferId,
      buffer_id: bufferId,
      workspace_id: req.workspace_id || '',
    }) + '\n')
    return
  }
  const metaDir = Path.join(dir, 'sup-' + bufferId)
  Fs.mkdirSync(metaDir, { recursive: true, mode: 0o700 })
  const pwFile = Path.join(metaDir, 'password')
  Fs.writeFileSync(pwFile, 'pw-' + bufferId, { mode: 0o600 })
  Fs.chmodSync(pwFile, 0o600)
  process.stdout.write(JSON.stringify({
    schema: 'trich-opencode-buffer/v1',
    action: 'started',
    ok: true,
    url: 'http://127.0.0.1:1/?token=CLOSEALL_SUPERVISOR_SECRET_141',
    password_file: pwFile,
    metadata_dir: metaDir,
    container: 'fake-container-' + bufferId,
    buffer_id: bufferId,
    workspace_id: req.workspace_id || '',
    context: req.context_id || '',
    work: req.work || '',
    mounts: req.mounts || [],
    mounts_hash: req.mounts_hash || '',
    image: req.image || '',
    runtime: 'docker',
    version: 'fake-1',
  }) + '\n')
})
EOF
chmod 755 "$CB_SUP"
: >"$CB_SUPLOG"
cat >"$CB_PROFILE" <<'EOF'
{"schema":"trich-init/v1","profile":"CloseAll","options":{},"commands":[],"bindings":[{"key":"C-c k","command":"close buffer"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$CB_PROFILE"

XDG_RUNTIME_DIR="$RUNTIME" CB_SUP_LOG="$CB_SUPLOG" CB_SUP_DIR="$CB_DIR" \
  "$GO_WRAPPER" --service socket --runtime-dir "$CB_RUNTIME" \
  --work "$CB_WORK" --context-id ctx-host-closeall --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-supervisor "$CB_SUP" --opencode-mounts-fixture "$CB_FIXTURE" \
  --opencode-container-timeout-ms 2000 \
  >"$CB_DIR/svc.out" 2>"$CB_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CB_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: close-all service exited early" >&2
    cat "$CB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CB_SOCK" ] || {
  echo "test: close-all service socket missing" >&2
  cat "$CB_DIR/svc.err" >&2 || true
  exit 1
}
CB_TOKEN_VALUE=$(cat "$CB_TOKEN")

cat >"$CB_DIR/script.txt" <<'EOF'
command list
open-file a.txt 1 1
open-file b.txt 1 1
command run code
text Keep One
key Enter
key N
text Close Two
key Enter
key C-x k
describe-key open
describe-key key C-x k
describe-key close
key A-x
text close buffer
key Enter
command run code
text Command Three
key Enter
command run close buffer
command run code
text Profile Four
key Enter
key C-c k
command run shell command in buffer
text printf 'output-close\n'
key Enter
shell-wait 5000
key C-x k
command run top
key C-x k
key A-x
text prompt-discard
command run close buffer
command run about
command run close buffer
open-markdown sample.md
key C-x k
open-dir .
key C-x k
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$CB_SOCK" --token-file "$CB_TOKEN" \
  --host-token-file "$CB_RUNTIME/host-token" --role edit \
  --work "$CB_WORK" --profile-config "$CB_PROFILE" \
  --exit-after-ready --script "$CB_DIR/script.txt" \
  --ppm-step-dir "$CB_STEPS" --ppm "$CB_DIR/closeall.ppm" \
  --width 800 --height 400 >"$CB_DIR/run.out" 2>"$CB_DIR/run.err"
CB_RC=$?
set -e
if [ "$CB_RC" -ne 0 ]; then
  echo "test: close-all host exited $CB_RC" >&2
  cat "$CB_DIR/run.out" "$CB_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CB_DIR/run.err" || {
  echo "test: close-all host missing ready stage" >&2
  cat "$CB_DIR/run.err" >&2 || true
  exit 1
}

# Wait for async ensure/stop supervisor invocations to be logged.
i=0
while [ "$(grep -c '"action":"stop"' "$CB_SUPLOG" 2>/dev/null || true)" -lt 4 ] && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done

CB_DIR="$CB_DIR" CB_WORK="$CB_WORK" CB_TOKEN_VALUE="$CB_TOKEN_VALUE" \
  CB_SECRET="$CB_SECRET" node <<'NODE'
const fs = require('fs')
const dir = process.env.CB_DIR
const work = process.env.CB_WORK
const token = process.env.CB_TOKEN_VALUE
const secret = process.env.CB_SECRET
function fail(msg) { console.error('test: close-all ' + msg); process.exit(1) }
const text = fs.readFileSync(dir + '/run.out', 'utf8')
const lines = text.split('\n')
const steps = []
let pending = blank()
function blank() {
  return { reqs: [], events: [], prompts: [], results: [], commands: [],
           list: [], closeLogs: [], describe: [], overlays: [], responses: [],
           statuses: [] }
}
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info window_event ')) pending.events.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
  else if (line.startsWith('info host_command_list ')) pending.list.push(line)
  else if (line.startsWith('info host_close_buffer ')) pending.closeLogs.push(line)
  else if (line.startsWith('info describe_key ')) pending.describe.push(line)
  else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
  else if (line.startsWith('info service_response ')) pending.responses.push(line)
  else if (line.startsWith('info host_status ') || line.startsWith('info buffer_status ')) pending.statuses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { line, ...pending }; pending = blank() }
  }
}
function step(n) { if (!steps[n]) fail('missing script step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-10)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function closeLog(list, re, desc) { one(list, re, desc) }

// Metadata: close buffer is global (all surfaces) and available in service+core.
one(step(1).list, / name="close buffer" key="C-x k" contexts=service,core description="Close active buffer" modes=global$/, 'close buffer global metadata')
none(step(1).list, / name="close buffer" .*modes=editable,dir$/, 'stale close buffer mode metadata')

// Step 10 closes Close Two Code via C-x k (Keep One survives).
one([step(10).line], /active_kind=external-stream/, 'step 10 after Code close active view')
one(step(10).reqs, /op=close-buffer .*fields="view":"view-[0-9]+"$/, 'C-x k on Code close-buffer request')
one(step(10).closeLogs, /phase=close .*source=key action=direct .*ok=1 response_ok=1 code= /, 'C-x k on Code close ok log')
one(step(10).responses, /ok=1 /, 'C-x k on Code service response ok')
// Close Two tab was dropped; fallback is Keep One Code (other session alive).
one(step(10).statuses, /Code: Keep One/, 'Code close fallback to surviving Code session')
none(step(10).closeLogs, /no_mutation=1/, 'Code close not a no-op')

// Steps 11-12: describe-key C-x k while focused on surviving Code session.
one(step(11).prompts, /host_prompt active=1 kind=describe-key .*event=open/, 'describe-key opens on Code')
one(step(12).describe, /describe_key key="C-x k" command="close buffer" desc="Close active buffer" context="service" mode=code found=1$/, 'describe-key C-x k close buffer on Code')

// Steps 14-16: A-x execute close buffer on Keep One Code closes it.
one(step(14).overlays, /execute_overlay active=1 kind=execute needle="" .*mode=code$/, 'A-x overlay on Code')
one(step(16).reqs, /op=close-buffer /, 'A-x close buffer on Code request')
one(step(16).closeLogs, /phase=close .*response_ok=1 .*code= /, 'A-x close buffer on Code ok')

// Steps 19-20 command run close buffer on Command Three Code.
one([step(19).line], /active_kind=external-stream active_title="Code: Command Three"/, 'Command Three Code active')
one(step(20).commands, /host_command kind=execute command="close buffer" source=direct context=service ok=1 result=ok .*mode=code$/, 'command run close buffer Code ok')
one(step(20).reqs, /op=close-buffer /, 'command run close buffer Code request')
one(step(20).closeLogs, /phase=close .*response_ok=1 .*code= /, 'command run close buffer Code log')

// Steps 23-24 profile binding C-c k dispatch to close buffer on Profile Four Code.
one([step(23).line], /active_kind=external-stream active_title="Code: Profile Four"/, 'Profile Four Code active')
one(step(24).commands, /host_command kind=execute command="close buffer" source=key context=service ok=1 result=ok .*mode=code$/, 'profile C-c k close buffer Code ok')
one(step(24).reqs, /op=close-buffer /, 'profile C-c k close buffer request')
one(step(24).closeLogs, /phase=close .*response_ok=1 .*code= /, 'profile C-c k close buffer log')

// Steps 28-29 C-x k on shell output view.
one([step(28).line], /active_kind=output /, 'shell output focused before close')
one(step(29).closeLogs, /phase=close .*source=key .*ok=1 response_ok=1 /, 'C-x k output close ok')
one(step(29).reqs, /op=close-buffer /, 'C-x k output close request')
one([steps[29].line], /active_kind=editable|active_kind=markdown|active_kind=listing|active_kind=external-stream/, 'output close deterministic fallback')

// Steps 30-31 C-x k on top/processes view.
one([step(30).line], /active_kind=processes /, 'top/processes focused before close')
one(step(31).closeLogs, /phase=close .*source=key .*ok=1 response_ok=1 /, 'C-x k top close ok')
one(step(31).reqs, /op=close-buffer /, 'C-x k top close request')
if (/active_kind=processes /.test(steps[31].line))
  fail('top/processes view remained focused after close: ' + steps[31].line)

// Steps 32-34: A-x prompt then command run close buffer cancels the
// buffer-owned prompt and closes its owner editable buffer (b.txt).
one(step(34).results, /host_prompt_result kind=execute action=cancel/, 'command close buffer cancels A-x prompt')
one(step(34).closeLogs, /phase=close .*source=direct action=direct choice=none view=view-[0-9]+ path="b\.txt" ok=1 response_ok=1 code= /, 'command close buffer owner buffer log')
one(step(34).reqs, /op=close-buffer .*fields="view":"view-[0-9]+"$/, 'closing prompt sent owner close-buffer')
one([step(34).line], /active_kind=editable active_title="a\.txt"/, 'C-x k owner close falls back to a.txt')

// Steps 35-36: command run close buffer on About builtin closes special via close-buffer.
one(step(36).closeLogs, /phase=close .*source=direct action=direct choice=none view=special path="about" ok=1 response_ok=1 code=closed_special /, 'command close buffer About special log')
one(step(36).reqs, /op=close-buffer /, 'command close buffer About close-buffer request')
none(step(36).closeLogs, /no_mutation=1/, 'About close not a no-op')

// Steps 37-38 C-x k on rendered Markdown; steps 39-40 C-x k on Dir.
one([step(37).line], /active_kind=markdown /, 'Markdown focused before close')
one(step(38).closeLogs, /phase=close .*source=key .*ok=1 response_ok=1 /, 'C-x k markdown close ok')
one([step(39).line], /active_kind=listing /, 'Dir focused before close')
one(step(40).closeLogs, /phase=close .*source=key .*ok=1 response_ok=1 /, 'C-x k Dir close ok')

// No token/secret leaks in any host output/log or step PPM text.
for (const leak of [token, secret]) {
  if (leak && text.includes(leak))
    fail('capability token/supervisor secret leaked in host output')
}
const harness = require('child_process')
// Supervisor log: 4 container creates, 4 stops, only our own buffers.
let sup = []
let stops = []
const stopDeadline = Date.now() + 2000
for (;;) {
  sup = fs.readFileSync(dir + '/sup.log', 'utf8').split('\n').filter(l => l.trim()).map(l => JSON.parse(l))
  stops = sup.filter(e => /^stop$/.test(e.argv[0] || '') || e.action === 'stop')
  if (stops.length >= 4 || Date.now() >= stopDeadline) break
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 20)
}
if (stops.length !== 4) fail('expected 4 supervisor stops got ' + stops.length + ': ' + JSON.stringify(sup))
if (stops.some(s => !s.buffer_id) || new Set(stops.map(s => s.buffer_id)).size !== 4)
  fail('supervisor stops not distinct containers: ' + JSON.stringify(stops))
const ensures = sup.filter(e => /^ensure$/.test(e.argv[0] || '') || e.action === 'ensure')
if (ensures.length < 1)
  fail('no container ensure request reached supervisor: ' + JSON.stringify(sup))
if (!fs.readFileSync(dir + '/sup.log', 'utf8').includes('--buffer-id'))
  fail('supervisor argv missing buffer id')
if (text.includes(secret) || fs.readFileSync(dir + '/sup.log', 'utf8').includes(secret))
  fail('supervisor secret leaked into logs')
// Code close-buffer evidence must not include the workspace path.
const closeLines = [10, 16, 20, 24].flatMap(n => step(n).closeLogs).join('\n')
if (closeLines.includes(work))
  fail('Code close-buffer log leaked workspace path')
// Second Code session survived first close before its own close: check close
// steps referenced distinct Code view ids.
const codeCloseReqs = [10, 16, 20, 24].map(n => (step(n).reqs.find(l => /op=close-buffer /.test(l)) || ''))
if (codeCloseReqs.some(l => !/fields="view":"view-[0-9]+"$/.test(l)))
  fail('missing Code close-buffer requests: ' + JSON.stringify(codeCloseReqs))
if (new Set(codeCloseReqs.map(l => (l.match(/"view":"([^"]+)"/) || [])[1])).size !== 4)
  fail('Code close-buffer requests did not target distinct views: ' + JSON.stringify(codeCloseReqs))
if (!lines.some(l => /^info service_layout .*active_kind=external-stream active_title="Code: Keep One"/.test(l)))
  fail('surviving Keep One Code session missing after Close Two close')
console.log('  close-all Code/container/output/top/prompt/special/Markdown/Dir assertions PASS')
NODE

grep -q '^info profile_binding key="C-c k" command="close buffer" source=key$' "$CB_DIR/run.out" || {
  echo "test: close-all profile binding dispatch missing" >&2
  grep 'profile_binding' "$CB_DIR/run.out" >&2 || true
  exit 1
}
unexpected=$(grep '^info host_yell \|no_mutation=1' "$CB_DIR/run.out" |
  grep -v '^info describe_key_view_open .* no_mutation=1$' || true)
if [ -n "$unexpected" ]; then
  echo "test: close-all unexpected no-op/yell in clean run" >&2
  printf '%s\n' "$unexpected" >&2
  exit 1
fi
check_ppm_ink "$CB_DIR/closeall.ppm" 800 400 100
check_ppm_ink "$CB_STEPS/step-10.ppm" 800 400 100
check_ppm_ink "$CB_STEPS/step-29.ppm" 800 400 100
check_ppm_ink "$CB_STEPS/step-31.ppm" 800 400 100

# capability token non-leak over all artifacts
for cb_f in "$CB_DIR"/*.out "$CB_DIR"/*.err "$CB_DIR"/svc.* "$CB_DIR"/sup.log; do
  [ -f "$cb_f" ] || continue
  if grep -Fq "$CB_TOKEN_VALUE" "$cb_f"; then
    echo "test: close-all capability token leaked into $cb_f" >&2
    exit 1
  fi
done

# Quit cleanup as in other host feature scripts.
cat >"$CB_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$CB_SOCK" --token-file "$CB_TOKEN" --role command \
  --session ses_171_quit <"$CB_DIR/quit.jsonl" >"$CB_DIR/quit.out" 2>"$CB_DIR/quit.err" || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS close buffer available/works in all buffers incl Code sessions"
