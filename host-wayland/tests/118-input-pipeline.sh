#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 118: ordered non-blocking interactive input pipeline + conflict retry policy:
# rapid text/key burst through the real event loop (no lost/duplicate/reordered
# chars, exact point/undo/save), explicit save/quit/prompt/resize barriers,
# concurrent file-watcher seq churn retried/rebased without dropping input,
# Dir move/select during watcher churn, windowed conflict bounded payload,
# async-scroll regression, --script/--send-key sync compatibility, and
# service disconnect while queued input is outstanding.

"$GO_WRAPPER" --help >/dev/null

IP_DIR="$TMP/input-pipeline"
mkdir -p "$IP_DIR"

ip_start_svc() {
  ip_name=$1
  shift
  IP_SVC_DIR="$IP_DIR/$ip_name"
  IP_SVC_RUNTIME="$IP_SVC_DIR/runtime"
  IP_SVC_WORK="$IP_SVC_DIR/work"
  IP_SVC_SOCK="$IP_SVC_RUNTIME/context.sock"
  IP_SVC_TOKEN="$IP_SVC_RUNTIME/token"
  mkdir -p "$IP_SVC_RUNTIME" "$IP_SVC_WORK"
  chmod 700 "$IP_SVC_RUNTIME"
  "$GO_WRAPPER" --service socket --runtime-dir "$IP_SVC_RUNTIME" \
    --work "$IP_SVC_WORK" --context-id "ctx-ip-$ip_name" --role command \
    --subscribe-queue 8 --response-queue 64 "$@" \
    >"$IP_SVC_DIR/svc.out" 2>"$IP_SVC_DIR/svc.err" &
  SVC_PID=$!
  ip_i=0
  while [ ! -S "$IP_SVC_SOCK" ] && [ "$ip_i" -lt 200 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: input-pipeline $ip_name service exited early" >&2
      cat "$IP_SVC_DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.05
    ip_i=$((ip_i + 1))
  done
  [ -S "$IP_SVC_SOCK" ] || {
    echo "test: input-pipeline $ip_name socket missing" >&2
    cat "$IP_SVC_DIR/svc.err" >&2 || true
    exit 1
  }
  IP_SVC_TOKEN_VALUE=$(cat "$IP_SVC_TOKEN")
}

ip_stop_svc() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

ip_host() {
  ip_out=$1
  shift
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 30 "$BIN" --socket "$IP_SVC_SOCK" --token-file "$IP_SVC_TOKEN" \
    --role edit --width 800 --height 400 --verify-frame-parity "$@" \
    >"$IP_SVC_DIR/$ip_out.out" 2>"$IP_SVC_DIR/$ip_out.err"
  ip_rc=$?
  set -e
  if [ "$ip_rc" -ne 0 ]; then
    echo "test: input-pipeline host $ip_out exited $ip_rc" >&2
    cat "$IP_SVC_DIR/$ip_out.out" "$IP_SVC_DIR/$ip_out.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$IP_SVC_DIR/$ip_out.err" || {
    echo "test: input-pipeline host $ip_out missing ready stage" >&2
    cat "$IP_SVC_DIR/$ip_out.err" >&2 || true
    exit 1
  }
  if grep -q '^info warning=frame_parity_' "$IP_SVC_DIR/$ip_out.out"; then
    echo "test: input-pipeline host $ip_out buffer/canvas parity warning" >&2
    grep '^info warning=frame_parity_' "$IP_SVC_DIR/$ip_out.out" >&2 || true
    exit 1
  fi
}

ip_agent() {
  ip_role=$1
  ip_in=$2
  ip_out=$3
  node "$AGENT_CLI" --socket "$IP_SVC_SOCK" --token-file "$IP_SVC_TOKEN" \
    --role "$ip_role" --session "ses_ip_$ip_role" <"$ip_in" \
    >"$IP_SVC_DIR/$ip_out" 2>"$IP_SVC_DIR/$ip_out.err"
}

# ---- A. Legacy v1 rapid text burst + save barrier + undo/redo + latency ----
ip_start_svc burst --dir-watch-interval 0 --file-watch-interval 0
printf 'base\n' >"$IP_SVC_WORK/a.txt"
cat >"$IP_SVC_DIR/burst-setup.txt" <<'SETUP'
open-file a.txt 1 1
key A->
SETUP
{
  printf '0 text a\n'
  for ip_ch in b c d e f g h i j k l m n o p q r s t u v w x y z; do
    printf '0 text %s\n' "$ip_ch"
  done
  printf '0 keyseq C-x C-s\n'
  printf '80 finish\n'
} >"$IP_SVC_DIR/burst-bench.txt"
ip_host burst --script "$IP_SVC_DIR/burst-setup.txt" \
  --latency-bench "$IP_SVC_DIR/burst-bench.txt" \
  --latency-samples "$IP_SVC_DIR/burst-latency.jsonl"
grep -q '^info host_input_mode mode=async source=event_loop$' "$IP_SVC_DIR/burst.out" || {
  echo "test: input-pipeline missing async event-loop mode log" >&2
  grep 'host_input_mode' "$IP_SVC_DIR/burst.out" >&2 || true
  exit 1
}
grep -q '^info host_input_summary mode=async queued_max=[2-9][0-9]* ' "$IP_SVC_DIR/burst.out" || {
  echo "test: input-pipeline burst was not queued asynchronously" >&2
  grep 'host_input_summary' "$IP_SVC_DIR/burst.out" >&2 || true
  exit 1
}
if grep -q 'service_wait_timeout' "$IP_SVC_DIR/burst.out"; then
  echo "test: input-pipeline burst hit a service wait timeout" >&2
  grep 'service_wait_timeout' "$IP_SVC_DIR/burst.out" >&2 || true
  exit 1
fi
printf 'base\nabcdefghijklmnopqrstuvwxyz' >"$IP_SVC_DIR/burst-expect"
cmp -s "$IP_SVC_WORK/a.txt" "$IP_SVC_DIR/burst-expect" || {
  echo "test: input-pipeline burst save barrier wrote wrong file" >&2
  cat "$IP_SVC_WORK/a.txt" >&2 || true
  exit 1
}
cat >"$IP_SVC_DIR/burst-check.jsonl" <<'CHECK'
{"op":"hello"}
{"op":"raw","request":{"op":"view","id":"v0"}}
{"op":"raw","request":{"op":"apply","id":"u1","event":["key","C-/"]}}
{"op":"raw","request":{"op":"view","id":"v1"}}
{"op":"raw","request":{"op":"apply","id":"u2","event":["key","C-x C-r"]}}
{"op":"raw","request":{"op":"view","id":"v2"}}
CHECK
ip_agent edit "$IP_SVC_DIR/burst-check.jsonl" burst-check.out
IP_SVC_DIR="$IP_SVC_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.IP_SVC_DIR
function fail(msg) { console.error('test: input-pipeline burst ' + msg); process.exit(1) }
const res = Fs.readFileSync(dir + '/burst-check.out', 'utf8').trim().split('\n').map(l => JSON.parse(l))
const byId = Object.fromEntries(res.filter(o => o.type === 'response' && o.id)
  .map(o => [o.id, o]))
if (!byId.v0 || !byId.v1 || !byId.v2) fail('missing id view responses')
const text0 = byId.v0.view.buffer.text
const point0 = byId.v0.view.point.offset
const text1 = byId.v1.view.buffer.text
const text2 = byId.v2.view.buffer.text
const want = 'base\nabcdefghijklmnopqrstuvwxyz'
if (text0 !== want) fail('typed text mismatch: ' + JSON.stringify(text0))
if (point0 !== Buffer.byteLength(want)) fail('point mismatch: ' + point0 + ' want ' + Buffer.byteLength(want))
if (text1 !== 'base\nabcdefghijklmnopqrstuvwxy')
  fail('undo per-event grouping mismatch: ' + JSON.stringify(text1))
if (text2 !== want) fail('redo did not restore text: ' + JSON.stringify(text2))
const raw = Fs.readFileSync(dir + '/burst-latency.jsonl', 'utf8')
const lines = raw.trim().split('\n').map(l => JSON.parse(l))
const meta = lines.find(r => r.kind === 'latency_meta')
const frames = lines.filter(r => r.kind === 'frame')
if (!meta) fail('missing latency meta')
if (meta.dropped_inputs !== 0 || meta.dropped_frames !== 0)
  fail('dropped latency samples inputs=' + meta.dropped_inputs +
       ' frames=' + meta.dropped_frames)
if (meta.parity_frames !== frames.length ||
    meta.parity_mismatch_pixels !== 0 || meta.parity_mismatch_rows !== 0)
  fail('burst attach parity unchecked/mismatched frames=' + meta.parity_frames +
       ' want=' + frames.length + ' pixels=' + meta.parity_mismatch_pixels +
       ' rows=' + meta.parity_mismatch_rows)
const inputs = lines.filter(r => r.kind === 'input' && r.event === 'text')
if (inputs.length !== 26) fail('latency text inputs=' + inputs.length)
if (inputs.filter(r => typeof r.svc_total_ms === 'number' &&
                       typeof r.svc_rtt_ms === 'number').length < 20)
  fail('missing async svc timings in latency samples')
if (inputs.filter(r => typeof r.queue_ms === 'number' && r.queue_ms > 0).length < 10)
  fail('burst inputs were not queued/backpressured asynchronously')
if (raw.includes('abcdefghijklmnopqrstuvwxyz'))
  fail('typed text leaked into latency samples')
console.log('  input-pipeline burst inputs=' + inputs.length +
            ' queued=' + inputs.filter(r => r.queue_ms > 0).length + ' ok')
NODE
ip_stop_svc

# ---- B. Windowed v2 burst with continuous file-watcher seq churn ----
ip_start_svc churn --dir-watch-interval 0 --file-watch-interval 1
printf 'base\n' >"$IP_SVC_WORK/b.txt"
printf 'watched\n' >"$IP_SVC_WORK/watched.txt"
touch -d @1700000000 "$IP_SVC_WORK/watched.txt"
cat >"$IP_SVC_DIR/churn-setup.txt" <<'SETUP'
open-file b.txt 1 1
key A->
pane split horizontal
open-file watched.txt 1 1
focus b.txt
SETUP
{
  for ip_i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
    printf '5 text x\n'
  done
  printf '0 keyseq C-x C-s\n'
  printf '100 finish\n'
} >"$IP_SVC_DIR/churn-bench.txt"
cat >"$IP_SVC_DIR/touch-loop.mjs" <<'TOUCH'
import Fs from 'node:fs'
const file = process.argv[ 2 ]
const ready = process.argv[ 3 ]
const stop = process.argv[ 4 ]
const until = Date.now() + 15000
let i = 0
function tick() {
  if (Fs.existsSync(stop) || Date.now() > until)
    process.exit(0)
  i++
  // Toggle between the exact baseline mtime and a later mtime so the file
  // watcher transitions modified_on_disk false<->true on every tick and
  // publishes a fresh sequence while host input is in flight.
  const t = (i % 2) ? 1700000002 : 1700000000
  try { Fs.utimesSync(file, t, t) } catch {}
  if (i === 1)
    Fs.writeFileSync(ready, 'ready\n')
  setTimeout(tick, 1)
}
tick()
TOUCH
rm -f "$IP_SVC_DIR/touch-ready" "$IP_SVC_DIR/touch-stop"
node "$IP_SVC_DIR/touch-loop.mjs" "$IP_SVC_WORK/watched.txt" \
  "$IP_SVC_DIR/touch-ready" "$IP_SVC_DIR/touch-stop" >/dev/null 2>&1 &
IP_TOUCH_PID=$!
ip_i=0
while [ ! -e "$IP_SVC_DIR/touch-ready" ] && [ "$ip_i" -lt 500 ]; do
  kill -0 "$IP_TOUCH_PID" 2>/dev/null || break
  sleep 0.01
  ip_i=$((ip_i + 1))
done
[ -e "$IP_SVC_DIR/touch-ready" ] || {
  echo "test: input-pipeline churn touch loop did not start" >&2
  exit 1
}
ip_host churn --windowed-view --script "$IP_SVC_DIR/churn-setup.txt" \
  --latency-bench "$IP_SVC_DIR/churn-bench.txt"
: > "$IP_SVC_DIR/touch-stop"
wait "$IP_TOUCH_PID" 2>/dev/null || true
IP_TOUCH_PID=""
grep -q '^info service_window mode=windowed schema=2 view_only=1$' "$IP_SVC_DIR/churn.out" || {
  echo "test: input-pipeline churn not windowed v2" >&2
  grep 'service_window' "$IP_SVC_DIR/churn.out" >&2 || true
  exit 1
}
grep -q '^info host_input_summary mode=async ' "$IP_SVC_DIR/churn.out" || {
  echo "test: input-pipeline churn missing input summary" >&2
  exit 1
}
if ! grep -q 'conflicts=[1-9][0-9]*\|retries=[1-9][0-9]*\|fallbacks=[1-9][0-9]*' \
  "$IP_SVC_DIR/churn.out"; then
  echo "test: input-pipeline churn produced no conflict/retry evidence" >&2
  grep 'host_input_summary\|host_input_retry\|conflict_fallback' "$IP_SVC_DIR/churn.out" >&2 || true
  exit 1
fi
printf 'base\nxxxxxxxxxxxxxxxxxxxx' >"$IP_SVC_DIR/churn-expect"
cmp -s "$IP_SVC_WORK/b.txt" "$IP_SVC_DIR/churn-expect" || {
  echo "test: input-pipeline churn save lost/reordered chars" >&2
  cat "$IP_SVC_WORK/b.txt" >&2 || true
  exit 1
}
if grep -q 'service_wait_timeout' "$IP_SVC_DIR/churn.out"; then
  echo "test: input-pipeline churn hit a service wait timeout" >&2
  exit 1
fi
cat >"$IP_SVC_DIR/churn-check.jsonl" <<'CHECK'
{"op":"hello"}
{"op":"raw","request":{"op":"view","id":"v0"}}
CHECK
ip_agent edit "$IP_SVC_DIR/churn-check.jsonl" churn-check.out
IP_SVC_DIR="$IP_SVC_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.IP_SVC_DIR
function fail(msg) { console.error('test: input-pipeline churn ' + msg); process.exit(1) }
const res = Fs.readFileSync(dir + '/churn-check.out', 'utf8').trim().split('\n').map(l => JSON.parse(l))
const v = res.find(o => o.type === 'response' && o.id === 'v0').view
const buf = v.views.find(e => e.kind === 'editable' && e.buffer && e.buffer.name === 'b.txt')
const want = 'base\nxxxxxxxxxxxxxxxxxxxx'
if (!buf) fail('b.txt view missing after churn')
if (v.buffer.text !== want) fail('service text mismatch: ' + JSON.stringify(v.buffer.text))
if (v.point.offset !== Buffer.byteLength(want))
  fail('point mismatch: ' + v.point.offset)
const summary = Fs.readFileSync(dir + '/churn.out', 'utf8').split('\n')
  .find(l => l.startsWith('info host_input_summary '))
if (!summary) fail('missing summary')
console.log('  input-pipeline churn ' + summary.replace('info host_input_summary ', ''))
NODE
ip_stop_svc

# ---- C. Dir move/select during dir-watcher seq churn ----
ip_start_svc dirchurn --dir-watch-interval 2 --file-watch-interval 0
for ip_i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  printf 'n%s\n' "$ip_i" >"$IP_SVC_WORK/f$(printf '%02d' "$ip_i").txt"
done
printf 'z\n' >"$IP_SVC_WORK/z.txt"
cat >"$IP_SVC_DIR/dir-setup.txt" <<'SETUP'
open-dir .
dir sort name
SETUP
{
  printf '0 dir select 0\n'
  ip_i=1
  while [ "$ip_i" -le 40 ]; do
    printf '0 dir move 1\n'
    ip_i=$((ip_i + 1))
  done
  printf '0 dir select 0\n'
  ip_i=1
  while [ "$ip_i" -le 8 ]; do
    printf '0 dir move 1\n'
    ip_i=$((ip_i + 1))
  done
  printf '100 finish\n'
} >"$IP_SVC_DIR/dir-bench.txt"
cat >"$IP_SVC_DIR/touch-dir.mjs" <<'TOUCH'
import Fs from 'node:fs'
const file = process.argv[ 2 ]
const ready = process.argv[ 3 ]
const stop = process.argv[ 4 ]
const until = Date.now() + 15000
let i = 0
function tick() {
  if (Fs.existsSync(stop) || Date.now() > until)
    process.exit(0)
  i++
  // Toggle an extra directory entry so the dir watcher publishes a fresh
  // sequence while Dir move/select input is in flight.
  try {
    if (i % 2)
      Fs.writeFileSync(file, 'x\n')
    else
      Fs.unlinkSync(file)
  } catch {}
  if (i === 1)
    Fs.writeFileSync(ready, 'ready\n')
  setTimeout(tick, 1)
}
tick()
TOUCH
rm -f "$IP_SVC_DIR/touchdir-ready" "$IP_SVC_DIR/touchdir-stop"
node "$IP_SVC_DIR/touch-dir.mjs" "$IP_SVC_WORK/watch-toggle.txt" \
  "$IP_SVC_DIR/touchdir-ready" "$IP_SVC_DIR/touchdir-stop" >/dev/null 2>&1 &
IP_TOUCH_PID=$!
ip_i=0
while [ ! -e "$IP_SVC_DIR/touchdir-ready" ] && [ "$ip_i" -lt 500 ]; do
  kill -0 "$IP_TOUCH_PID" 2>/dev/null || break
  sleep 0.01
  ip_i=$((ip_i + 1))
done
[ -e "$IP_SVC_DIR/touchdir-ready" ] || {
  echo "test: input-pipeline dirchurn touch loop did not start" >&2
  exit 1
}
ip_host dirchurn --windowed-view --script "$IP_SVC_DIR/dir-setup.txt" \
  --latency-bench "$IP_SVC_DIR/dir-bench.txt"
: > "$IP_SVC_DIR/touchdir-stop"
wait "$IP_TOUCH_PID" 2>/dev/null || true
IP_TOUCH_PID=""
grep -q '^info host_input_summary mode=async ' "$IP_SVC_DIR/dirchurn.out" || {
  echo "test: input-pipeline dirchurn missing input summary" >&2
  exit 1
}
if ! grep -q 'conflicts=[1-9][0-9]*\|retries=[1-9][0-9]*\|fallbacks=[1-9][0-9]*' \
  "$IP_SVC_DIR/dirchurn.out"; then
  echo "test: input-pipeline dirchurn produced no conflict/retry evidence" >&2
  grep 'host_input_summary\|host_input_retry\|conflict_fallback' "$IP_SVC_DIR/dirchurn.out" >&2 || true
  grep 'service_event\|dir-watch\|open-dir\|window_request .*op=dir' "$IP_SVC_DIR/dirchurn.out" | head -20 >&2 || true
  cat "$IP_SVC_DIR/dirchurn.err" >&2 || true
  exit 1
fi
if grep -q 'service_wait_timeout' "$IP_SVC_DIR/dirchurn.out"; then
  echo "test: input-pipeline dirchurn hit a service wait timeout" >&2
  exit 1
fi
cat >"$IP_SVC_DIR/dir-check.jsonl" <<'CHECK'
{"op":"hello"}
{"op":"raw","request":{"op":"view","id":"v0"}}
CHECK
ip_agent edit "$IP_SVC_DIR/dir-check.jsonl" dir-check.out
IP_SVC_DIR="$IP_SVC_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.IP_SVC_DIR
function fail(msg) { console.error('test: input-pipeline dirchurn ' + msg); process.exit(1) }
const res = Fs.readFileSync(dir + '/dir-check.out', 'utf8').trim().split('\n').map(l => JSON.parse(l))
const v = res.find(o => o.type === 'response' && o.id === 'v0').view
const e = v.views.find(x => x.kind === 'listing')
if (!e) fail('listing view missing')
const cursor = e.listing ? e.listing.cursor : e.cursor
if (cursor !== 8) {
  const summary = Fs.readFileSync(dir + '/dirchurn.out', 'utf8').split('\n')
    .filter(l => l.startsWith('info host_input_') || l.includes('conflict'))
  console.error('test: input-pipeline dirchurn summary\n' + summary.join('\n'))
  fail('Dir move final cursor=' + cursor + ' want 8: ' +
       JSON.stringify({ cursor, listing: e.listing && e.listing.cursor, top: e.cursor }))
}
const wantName = 'f09.txt'
const sel = e.listing && e.listing.selection
if (sel && sel.name && sel.name !== wantName)
  fail('Dir selection name=' + sel.name + ' want ' + wantName)
console.log('  input-pipeline dirchurn cursor=' + cursor + ' ok')
NODE
ip_stop_svc

# ---- D. Host prompt submit + quit/close barrier ordering + sync send flags ----
ip_start_svc prompt --dir-watch-interval 0 --file-watch-interval 0
printf 'prompt-file\n' >"$IP_SVC_WORK/p.txt"
cat >"$IP_SVC_DIR/prompt-setup.txt" <<'SETUP'
open-file p.txt 1 1
SETUP
cat >"$IP_SVC_DIR/prompt-bench.txt" <<'BENCH'
0 text Q
0 keyseq C-x C-f
0 text p.txt
0 keyseq Enter
80 finish
BENCH
ip_host prompt --script "$IP_SVC_DIR/prompt-setup.txt" \
  --latency-bench "$IP_SVC_DIR/prompt-bench.txt"
grep -q '^info host_input_summary mode=async ' "$IP_SVC_DIR/prompt.out" || {
  echo "test: input-pipeline prompt missing summary" >&2
  exit 1
}
grep -q 'window_request .*op=open-file' "$IP_SVC_DIR/prompt.out" || {
  echo "test: input-pipeline prompt submit did not send open-file" >&2
  grep -E 'window_request|host_prompt' "$IP_SVC_DIR/prompt.out" | tail -10 >&2 || true
  exit 1
}
cat >"$IP_SVC_DIR/prompt-check.jsonl" <<'CHECK'
{"op":"hello"}
{"op":"raw","request":{"op":"view","id":"v0"}}
CHECK
ip_agent edit "$IP_SVC_DIR/prompt-check.jsonl" prompt-check.out
IP_SVC_DIR="$IP_SVC_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.IP_SVC_DIR
function fail(msg) { console.error('test: input-pipeline prompt ' + msg); process.exit(1) }
const res = Fs.readFileSync(dir + '/prompt-check.out', 'utf8').trim().split('\n').map(l => JSON.parse(l))
const v = res.find(o => o.type === 'response' && o.id === 'v0').view
if (!v.buffer || v.buffer.name !== 'p.txt')
  fail('prompt open-file did not focus p.txt: ' + JSON.stringify(v.buffer))
console.log('  input-pipeline prompt submit barrier ok')
NODE
# Host close/quit barrier drains queued text before exiting.
cat >"$IP_SVC_DIR/quit-bench.txt" <<'BENCH'
0 text z
0 text y
0 text x
0 keyseq C-x C-c
80 finish
BENCH
ip_host quit --script "$IP_SVC_DIR/prompt-setup.txt" \
  --latency-bench "$IP_SVC_DIR/quit-bench.txt"
grep -q '^info host_input_summary mode=async .*completed=[1-9]' "$IP_SVC_DIR/quit.out" || {
  echo "test: input-pipeline quit did not drain queued input" >&2
  grep 'host_input_summary' "$IP_SVC_DIR/quit.out" >&2 || true
  exit 1
}
ip_stop_svc
# Sync --send-key/--send-text path stays deterministic and does not enable async.
ip_start_svc syncsvc --dir-watch-interval 0 --file-watch-interval 0
printf 'sync\n' >"$IP_SVC_WORK/q.txt"
cat >"$IP_SVC_DIR/sync-open.jsonl" <<'CHECK'
{"op":"hello"}
{"op":"open","path":"q.txt"}
CHECK
ip_agent edit "$IP_SVC_DIR/sync-open.jsonl" sync-open.out
ip_host syncs --exit-after-ready --send-key 'A->' --send-text Z
if grep -q '^info host_input_mode mode=async' "$IP_SVC_DIR/syncs.out"; then
  echo "test: input-pipeline sync flags unexpectedly enabled async mode" >&2
  exit 1
fi
grep -q '^info window_event type=apply .*event=\["type","Z"\]' "$IP_SVC_DIR/syncs.out" || {
  echo "test: input-pipeline --send-text did not send sync apply" >&2
  exit 1
}
cat >"$IP_SVC_DIR/sync-check.jsonl" <<'CHECK'
{"op":"hello"}
{"op":"raw","request":{"op":"view","id":"v0"}}
CHECK
ip_agent edit "$IP_SVC_DIR/sync-check.jsonl" sync-check.out
IP_SVC_DIR="$IP_SVC_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.IP_SVC_DIR
function fail(msg) { console.error('test: input-pipeline sync ' + msg); process.exit(1) }
const res = Fs.readFileSync(dir + '/sync-check.out', 'utf8').trim().split('\n').map(l => JSON.parse(l))
const v = res.find(o => o.type === 'response' && o.id === 'v0').view
if (v.buffer.name !== 'q.txt' || v.buffer.text !== 'sync\nZ')
  fail('sync send flags text mismatch: ' + JSON.stringify(v.buffer))
console.log('  input-pipeline --send-key/--send-text sync ok')
NODE
ip_stop_svc

# ---- E. Service disconnect while queued input is outstanding ----
ip_start_svc disconnect --dir-watch-interval 0 --file-watch-interval 0
printf 'base\n' >"$IP_SVC_WORK/d.txt"
cat >"$IP_SVC_DIR/disc-setup.txt" <<'SETUP'
open-file d.txt 1 1
key A->
SETUP
{
  ip_i=1
  while [ "$ip_i" -le 40 ]; do
    printf '0 text q\n'
    ip_i=$((ip_i + 1))
  done
  printf '2000 finish\n'
} >"$IP_SVC_DIR/disc-bench.txt"
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 15 "$BIN" --socket "$IP_SVC_SOCK" --token-file "$IP_SVC_TOKEN" \
  --role edit --width 800 --height 400 --verify-frame-parity \
  --script "$IP_SVC_DIR/disc-setup.txt" \
  --latency-bench "$IP_SVC_DIR/disc-bench.txt" \
  >"$IP_SVC_DIR/disc.out" 2>"$IP_SVC_DIR/disc.err" &
IP_HOST_PID=$!
ip_i=0
while ! grep -Fq 'event=["type","q"]' "$IP_SVC_DIR/disc.out" 2>/dev/null; do
  if ! kill -0 "$IP_HOST_PID" 2>/dev/null; then
    echo "test: input-pipeline disconnect host exited before queued burst" >&2
    cat "$IP_SVC_DIR/disc.out" "$IP_SVC_DIR/disc.err" >&2 || true
    exit 1
  fi
  ip_i=$((ip_i + 1))
  if [ "$ip_i" -ge 300 ]; then
    echo "test: input-pipeline disconnect host never sent queued text" >&2
    kill -TERM "$IP_HOST_PID" 2>/dev/null || true
    exit 1
  fi
  sleep 0.01
done
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
set +e
wait "$IP_HOST_PID"
ip_disc_rc=$?
set -e
IP_HOST_PID=""
if [ "$ip_disc_rc" -eq 0 ]; then
  echo "test: input-pipeline disconnect host exited 0 after service closed" >&2
  exit 1
fi
grep -Eq '^info host_input_abort .*reason=(service_closed|send_failed)' "$IP_SVC_DIR/disc.out" || {
  echo "test: input-pipeline disconnect missing host_input_abort" >&2
  tail -20 "$IP_SVC_DIR/disc.out" >&2 || true
  exit 1
}
grep -q '^info host_input_summary mode=async .*dropped=[1-9]' "$IP_SVC_DIR/disc.out" || {
  echo "test: input-pipeline disconnect did not account for dropped queued input" >&2
  grep 'host_input_summary' "$IP_SVC_DIR/disc.out" >&2 || true
  exit 1
}
echo "  input-pipeline disconnect abort rc=$ip_disc_rc ok"

# Token non-leak across all input-pipeline services' outputs/workspace files.
for ip_tok in "$IP_DIR"/*/runtime/token; do
  [ -f "$ip_tok" ] || continue
  ip_tok_val=$(cat "$ip_tok")
  for ip_f in "$IP_DIR"/*/*.out "$IP_DIR"/*/*.err "$IP_DIR"/*/svc.* \
      "$IP_DIR"/*/*.jsonl; do
    [ -f "$ip_f" ] || continue
    if grep -Fq "$ip_tok_val" "$ip_f" 2>/dev/null; then
      echo "test: input-pipeline token leaked into $ip_f" >&2
      exit 1
    fi
  done
done

echo "test: PASS input pipeline async ordering/retry/windowed-dir-churn/prompt/quit/sync/disconnect under Weston"
