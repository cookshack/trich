#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 228. Prompt histories persist across host restarts in the per-profile
# hist.json store (Bred-style JSON, 0600): top filter, dir, shell, compile,
# search files, search lines, execute/cmd and file metadata/count logs; script
# hosts stay isolated unless --history-file is explicit.
HP_DIR="$TMP/prompt-history"
HP_RUNTIME="$HP_DIR/runtime"
HP_WORK="$HP_DIR/work"
HP_SOCK="$HP_RUNTIME/context.sock"
HP_TOKEN="$HP_RUNTIME/token"
HP_HOSTTOKEN="$HP_RUNTIME/host-token"
HP_PROC="$HP_DIR/procroot"
HP_PROFILE="$HP_DIR/profile.json"
HP_HIST="$HP_DIR/hist.json"
HP_SECRET="HIST_SECRET_9f3a"
mkdir -p "$HP_RUNTIME" "$HP_WORK" "$HP_DIR/steps"
chmod 700 "$HP_RUNTIME"
printf 'alpha needle\nbeta\n' >"$HP_WORK/alpha.txt"
printf 'old file\n' >"$HP_WORK/old.txt"
printf 'shell text\n' >"$HP_WORK/visible.txt"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$HP_PROC" 4
cat >"$HP_PROFILE" <<PROFILEEOF
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
PROFILEEOF

"$GO_WRAPPER" --service socket --runtime-dir "$HP_RUNTIME" \
  --work "$HP_WORK" --context-id ctx-host-prompt-history --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$HP_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$HP_DIR/svc.out" 2>"$HP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$HP_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: history service exited early" >&2
    cat "$HP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$HP_SOCK" ] || {
  echo "test: history context socket missing" >&2
  cat "$HP_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$HP_HOSTTOKEN" ] || {
  echo "test: history host-token missing" >&2
  cat "$HP_DIR/svc.err" >&2 || true
  exit 1
}
HP_TOKEN_VALUE=$(cat "$HP_TOKEN")

run_hp_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$HP_SOCK" --token-file "$HP_TOKEN" \
    --host-token-file "$HP_HOSTTOKEN" --role edit --work "$HP_WORK" \
    --profile-config "$HP_PROFILE" --exit-after-ready --windowed-view \
    --width 900 --height 450 --script "$script" "$@" \
    >"$HP_DIR/$name.out" 2>"$HP_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: history host $name exited $rc" >&2
    cat "$HP_DIR/$name.out" "$HP_DIR/$name.err" >&2 || true
    tail -30 "$HP_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$HP_DIR/$name.err" || {
    echo "test: history host $name missing ready stage" >&2
    cat "$HP_DIR/$name.err" >&2 || true
    exit 1
  }
}

# Run 1: write top + dir + execute(cmd) histories.
cat >"$HP_DIR/write1.txt" <<SCRIPTEOF
command run top
command run top filter
text proc-10
key Enter
top-clear-filter
open-dir .
dir reveal $HP_WORK/old.txt
key l
text oldlink.txt
key Enter
SCRIPTEOF
run_hp_host write1 "$HP_DIR/write1.txt" --history-file "$HP_HIST"

# Run 2: write shell + compile + search files/lines histories.
cat >"$HP_DIR/write2.txt" <<'SCRIPTEOF'
command run shell command in buffer
text printf shellhist
key Enter
shell-wait 3000
command run compile
text printf compilehist
key Enter
shell-wait 3000
command run search files
text alpha
key Enter
search wait 1000
key Escape
open-file alpha.txt 1 1
command run search lines
text alpha
key Enter
search wait 1000
key Escape
SCRIPTEOF
run_hp_host write2 "$HP_DIR/write2.txt" --history-file "$HP_HIST"

[ -s "$HP_HIST" ] || {
  echo "test: history store file missing" >&2
  exit 1
}
[ "$(stat -c '%a' "$HP_HIST")" = "600" ] || {
  echo "test: history store mode want 600 got $(stat -c '%a' "$HP_HIST")" >&2
  exit 1
}

# Run 3: recall every persisted history in a fresh host process.
cat >"$HP_DIR/read.txt" <<SCRIPTEOF
command run top
key /
key A-p
key Enter
key Escape
open-dir .
dir reveal $HP_WORK/old.txt
key l
key A-p
key Escape
command run shell command in buffer
key A-p
key Escape
command run compile
key A-p
key Escape
command run search files
key A-p
key Escape
open-file alpha.txt 1 1
command run search lines
key A-p
key Escape
SCRIPTEOF
run_hp_host read "$HP_DIR/read.txt" --history-file "$HP_HIST"

HP_DIR="$HP_DIR" HP_HIST="$HP_HIST" HP_SECRET="$HP_SECRET" \
HP_TOKEN_VALUE="$HP_TOKEN_VALUE" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.HP_DIR
const file = process.env.HP_HIST
function fail(m) { console.error('test: history ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const saved = JSON.parse(Fs.readFileSync(file, 'utf8'))
check(saved.version === 1 && saved.histories, 'store schema')
const h = saved.histories
check(Array.isArray(h.top) && h.top[0] === 'proc-10', 'top history persisted: ' + JSON.stringify(h.top))
check(Array.isArray(h.dir) && h.dir[0] === 'oldlink.txt', 'dir history persisted: ' + JSON.stringify(h.dir))
check(Array.isArray(h.shell) && h.shell[0] === 'printf shellhist', 'shell history persisted: ' + JSON.stringify(h.shell))
check(Array.isArray(h.compile) && h.compile[0] === 'printf compilehist', 'compile history persisted: ' + JSON.stringify(h.compile))
check(Array.isArray(h['search files']) && h['search files'][0] === 'alpha', 'search files history persisted: ' + JSON.stringify(h['search files']))
check(Array.isArray(h['search lines']) && h['search lines'][0] === 'alpha', 'search lines history persisted: ' + JSON.stringify(h['search lines']))
check(Array.isArray(h.cmd) && h.cmd.includes('top') && h.cmd.includes('top filter'),
  'execute/cmd history persisted: ' + JSON.stringify(h.cmd))
for (const k of [ 'top', 'dir', 'shell', 'compile', 'search files', 'search lines', 'cmd' ])
  check(Array.isArray(h[k]) && h[k].length > 0, 'missing history key ' + k)

const write1 = Fs.readFileSync(Path.join(dir, 'write1.out'), 'utf8')
const write2 = Fs.readFileSync(Path.join(dir, 'write2.out'), 'utf8')
const read = Fs.readFileSync(Path.join(dir, 'read.out'), 'utf8')
check(/host_prompt_history_file hist=store action=save count=[1-9]\d* ok=1/.test(write1), 'write1 save log')
check(/host_prompt_history_file hist=store action=save count=[1-9]\d* ok=1/.test(write2), 'write2 save log')
check(/host_prompt_history_file hist=store action=load count=[1-9]\d* ok=1/.test(write2), 'write2 load log')
check(/host_prompt_history_file hist=store action=load count=[1-9]\d* ok=1/.test(read), 'read load log')
// Recalls prove loaded histories drive real prompt history in the fresh host.
check(/host_prompt .*kind=top-filter .*event=history/.test(read), 'top history recall')
check(/service_processes .*filter_set=1 /.test(read), 'top history recall applied filter')
check(/host_prompt .*kind=dir-link .*text="oldlink\.txt" event=history/.test(read), 'dir history recall')
check(/host_prompt .*kind=shell .*text="printf shellhist" event=history/.test(read), 'shell history recall')
check(/host_prompt .*kind=compile .*text="printf compilehist" event=history/.test(read), 'compile history recall')
check(/search_history kind=files hist=search files action=prev index=0 count=1/.test(read), 'search files history recall')
check(/search_history kind=lines hist=search lines action=prev index=0 count=1/.test(read), 'search lines history recall')

// History file metadata logs only expose counts; prompt text stays out of store logs.
for (const [ name, out ] of [ [ 'write1', write1 ], [ 'write2', write2 ], [ 'read', read ] ]) {
  const storeLines = out.split('\n').filter(l => /^info host_prompt_history_file hist=store /.test(l))
  check(storeLines.length > 0, 'store log missing in ' + name)
  for (const l of storeLines)
    for (const secret of [ 'proc-10', 'oldlink.txt', 'printf shellhist', 'printf compilehist', 'alpha' ])
      check(!l.includes(secret), 'history text leaked in store log ' + name + ': ' + l)
}
// Missing-file first load logs ok=0, then saves; scripted runs without an
// explicit history file do not create a default store (isolation).
check(/host_prompt_history_file hist=store action=load count=0 ok=0/.test(write1), 'missing load log')
console.log('  prompt history persistence top/dir/shell/compile/search/cmd PASS')
NODE

# Scripted host without --history-file remains isolated and does not touch a
# default store; its in-window history still recalls.
cat >"$HP_DIR/isolated.txt" <<'SCRIPTEOF'
command run top
command run top filter
text iso-only
key Enter
top-clear-filter
command run top filter
key A-p
key Escape
SCRIPTEOF
run_hp_host isolated "$HP_DIR/isolated.txt"
node - "$HP_DIR/isolated.out" "$HP_DIR" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const out = Fs.readFileSync(process.argv[2], 'utf8')
const dir = process.argv[3]
function fail(m) { console.error('test: history isolated ' + m); process.exit(1) }
if (!/host_prompt .*kind=top-filter .*event=history/.test(out))
  fail('in-window history recall missing without store')
if (/host_prompt_history_file hist=store /.test(out))
  fail('scripted host unexpectedly persisted history without --history-file')
if (Fs.existsSync(Path.join(dir, 'hist.json')) &&
    Fs.readFileSync(Path.join(dir, 'hist.json'), 'utf8').includes('iso-only'))
  fail('isolated history leaked into shared store')
console.log('  scripted host history isolation PASS')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

echo "test: PASS prompt histories persist in hist.json across host restarts"
