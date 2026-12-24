#!/bin/sh
# weight: 3000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 110: additive interactive latency recorder (--latency-samples) and
# deterministic event-loop bench scheduler (--latency-bench) are off by default
# (stdout/PPM unchanged), emit compact JSONL without typed text/paths, count
# injected input + key-repeat events, and work in legacy and windowed modes.
L_DIR="$TMP/latency"
L_RUNTIME="$L_DIR/runtime"
L_WORK="$L_DIR/work"
L_SOCK="$L_RUNTIME/context.sock"
L_TOKEN="$L_RUNTIME/token"
L_HOME="$L_DIR/home"
mkdir -p "$L_RUNTIME" "$L_WORK" "$L_HOME/.config"
chmod 700 "$L_RUNTIME"
printf 'package lat\n\nfunc f() int {\n\treturn 1\n}\n' >"$L_WORK/file.go"
printf 'open-file file.go\n' >"$L_DIR/setup.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$L_RUNTIME" \
  --work "$L_WORK" --context-id ctx-host-latency --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$L_DIR/svc.out" 2>"$L_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$L_SOCK" ] && [ "$i" -lt 1500 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$L_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$L_SOCK" ] || {
  echo "test: latency context socket did not appear" >&2
  cat "$L_DIR/svc.err" >&2 || true
  exit 1
}

run_lat_host() {
  lname=$1
  shift
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    HOME="$L_HOME" XDG_CONFIG_HOME="$L_HOME/.config" \
    XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
    XDG_CURRENT_DESKTOP= \
    timeout 25 "$BIN" --socket "$L_SOCK" --token-file "$L_TOKEN" --role edit \
    --width 800 --height 400 "$@" \
    >"$L_DIR/$lname.out" 2>"$L_DIR/$lname.err"
}

# 1. Off-by-default: adding --latency-samples must not change stdout or PPM
# for the same deterministic standalone host run.
run_core_host() {
  cname=$1
  shift
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    HOME="$L_HOME" XDG_CONFIG_HOME="$L_HOME/.config" \
    XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
    XDG_CURRENT_DESKTOP= \
    timeout 20 "$BIN" --exit-after-ready --text 'latency smoke' \
    --width 800 --height 400 --ppm "$L_DIR/$cname.ppm" "$@" \
    >"$L_DIR/$cname.out" 2>"$L_DIR/$cname.err"
}
run_core_host off
run_core_host on --latency-samples "$L_DIR/on.jsonl"
sed 's#/off\.ppm#/X.ppm#' "$L_DIR/off.out" >"$L_DIR/off.norm"
sed 's#/on\.ppm#/X.ppm#' "$L_DIR/on.out" >"$L_DIR/on.norm"
cmp -s "$L_DIR/off.norm" "$L_DIR/on.norm" || {
  echo "test: --latency-samples changed stdout logs" >&2
  diff -u "$L_DIR/off.norm" "$L_DIR/on.norm" >&2 || true
  exit 1
}
cmp -s "$L_DIR/off.ppm" "$L_DIR/on.ppm" || {
  echo "test: --latency-samples changed rendered PPM" >&2
  exit 1
}
[ -s "$L_DIR/on.jsonl" ] || {
  echo "test: latency samples file missing/empty" >&2
  exit 1
}

# 2. Real event-loop bench scheduler: typing, held/repeat key, text, keyseq.
cat >"$L_DIR/bench.txt" <<'EOF'
10 text Q
10 text e
10 rawkey 30 down
900 rawkey 30 up
10 text SeCrEt
10 keyseq Backspace
220 finish
EOF
run_lat_host bench --script "$L_DIR/setup.txt" \
  --latency-samples "$L_DIR/bench.jsonl" --latency-bench "$L_DIR/bench.txt"
grep -q '^stage ready ' "$L_DIR/bench.err" || {
  echo "test: bench host missing ready stage" >&2
  cat "$L_DIR/bench.err" >&2 || true
  exit 1
}
grep -q '^info latency_bench_start ' "$L_DIR/bench.out" || {
  echo "test: bench host missing latency_bench_start marker" >&2
  cat "$L_DIR/bench.out" >&2 || true
  exit 1
}
grep -q '^info host_detach reason=latency_bench_done$' "$L_DIR/bench.out" || {
  echo "test: bench host did not finish event-loop bench" >&2
  tail -60 "$L_DIR/bench.out" >&2 || true
  exit 1
}
L_WORK="$L_WORK" L_SAMPLES="$L_DIR/bench.jsonl" L_TOKEN="$L_TOKEN" node <<'NODE'
const Fs = require('fs')
const work = process.env.L_WORK
const raw = Fs.readFileSync(process.env.L_SAMPLES, 'utf8')
const lines = raw.trim().split('\n').filter(Boolean).map((l) => JSON.parse(l))
const meta = lines.find((r) => r.kind === 'latency_meta')
const inputs = lines.filter((r) => r.kind === 'input')
const frames = lines.filter((r) => r.kind === 'frame')
function fail(msg) {
  console.error('test: latency samples: ' + msg)
  process.exit(1)
}
if (!meta || meta.schema !== 'trich-latency/v1')
  fail('missing/bad meta')
if (meta.mode !== 'legacy')
  fail('expected legacy mode, got ' + meta.mode)
if (meta.dropped_inputs !== 0 || meta.dropped_frames !== 0)
  fail('dropped samples: inputs=' + meta.dropped_inputs + ' frames=' + meta.dropped_frames)
if (meta.inputs !== inputs.length || meta.frames !== frames.length)
  fail('meta counts mismatch')
if (meta.width !== 800 || meta.height !== 400 || meta.buffer_width !== 800 || meta.buffer_height !== 400)
  fail('geometry mismatch ' + JSON.stringify(meta))
for (const key of [ 'frame_inflight_max', 'frames_inflight2', 'catchup_frames',
                    'catchup_bands', 'catchup_rows', 'parity_frames',
                    'parity_mismatch_pixels', 'parity_mismatch_rows',
                    'dispatch_polls', 'dispatch_zero_polls',
                    'resize_cancels', 'resize_cancel_callbacks',
                    'resize_cancel_max', 'host_cpu_ms' ]) {
  if (typeof meta[key] !== 'number')
    fail('meta missing additive ' + key + '=' + meta[key])
}
if (meta.parity_frames !== 0)
  fail('parity verification ran without --verify-frame-parity: ' + meta.parity_frames)
if (meta.parity_mismatch_pixels !== 0 || meta.parity_mismatch_rows !== 0)
  fail('unexpected parity mismatch')
if (meta.dispatch_polls < 1) fail('dispatch polls missing')
if (meta.host_cpu_ms < 0) fail('host_cpu_ms negative')
for (const f of frames) {
  for (const key of [ 'inflight', 'busy_buffers', 'catchup_full', 'catchup_bands',
                      'catchup_rows', 'damage_full', 'damage_rows',
                      'parity_pixels', 'parity_rows' ]) {
    if (typeof f[key] !== 'number')
      fail('frame seq=' + f.seq + ' missing additive ' + key)
  }
  if (f.inflight < 1 || f.inflight > 2)
    fail('frame seq=' + f.seq + ' bad inflight=' + f.inflight)
  if (f.parity_pixels !== -1 || f.parity_rows !== -1)
    fail('frame seq=' + f.seq + ' parity should be unverified (-1) without flag')
}
const bench = inputs.filter((r) => r.source === 'bench')
const script = inputs.filter((r) => r.source === 'script')
const repeats = inputs.filter((r) => r.source === 'repeat')
if (bench.length !== 6)
  fail('bench input count=' + bench.length + ' expected=6')
if (script.length < 1)
  fail('script input missing')
if (repeats.length < 2)
  fail('repeat input count=' + repeats.length + ' expected >=2')
if (bench.filter((r) => r.req === 'apply' && typeof r.svc_total_ms === 'number').length < 3)
  fail('missing service timing on apply inputs')
if (bench.filter((r) => typeof r.input_to_commit_ms === 'number').length < 1)
  fail('missing input_to_commit timing')
if (bench.filter((r) => typeof r.input_to_frame_ms === 'number').length < 1)
  fail('missing input_to_frame timing')
const needleList = [ work, 'file.go', 'SeCrEt', 'Q' ]
const token = Fs.existsSync(process.env.L_TOKEN)
  ? Fs.readFileSync(process.env.L_TOKEN, 'utf8').trim() : ''
if (token) needleList.push(token)
for (const needle of needleList) {
  if (raw.includes(needle))
    fail('sensitive value leaked into samples: ' + needle)
}
console.log('  legacy bench inputs=' + bench.length + ' repeats=' + repeats.length +
            ' frames=' + frames.length + ' ok')
NODE

# 3. Same bench in negotiated windowed view mode.
run_lat_host bench-win --windowed-view --script "$L_DIR/setup.txt" \
  --latency-samples "$L_DIR/bench-win.jsonl" --latency-bench "$L_DIR/bench.txt"
grep -q '^info host_detach reason=latency_bench_done$' "$L_DIR/bench-win.out" || {
  echo "test: windowed bench host did not finish" >&2
  tail -60 "$L_DIR/bench-win.out" >&2 || true
  exit 1
}
L_SAMPLES="$L_DIR/bench-win.jsonl" node <<'NODE'
const Fs = require('fs')
const raw = Fs.readFileSync(process.env.L_SAMPLES, 'utf8')
const lines = raw.trim().split('\n').filter(Boolean).map((l) => JSON.parse(l))
const meta = lines.find((r) => r.kind === 'latency_meta')
const inputs = lines.filter((r) => r.kind === 'input' && r.source === 'bench')
if (!meta || meta.mode !== 'windowed')
  console.error('test: windowed bench meta mode mismatch'),
  process.exit(1)
for (const key of [ 'frame_inflight_max', 'frames_inflight2', 'catchup_frames',
                    'catchup_bands', 'catchup_rows', 'parity_frames',
                    'parity_mismatch_pixels', 'parity_mismatch_rows',
                    'dispatch_polls', 'dispatch_zero_polls',
                    'resize_cancels', 'resize_cancel_callbacks',
                    'resize_cancel_max', 'host_cpu_ms' ])
  if (typeof meta[key] != 'number')
    console.error('test: windowed meta missing additive ' + key),
    process.exit(1)
if (meta.parity_frames !== 0 ||
    meta.parity_mismatch_pixels !== 0 || meta.parity_mismatch_rows !== 0)
  console.error('test: windowed unexpected parity counters'), process.exit(1)
if (meta.dropped_inputs !== 0 || meta.dropped_frames !== 0)
  console.error('test: windowed bench dropped samples'), process.exit(1)
if (inputs.length !== 6)
  console.error('test: windowed bench input count=' + inputs.length), process.exit(1)
console.log('  windowed bench inputs=' + inputs.length + ' ok')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS interactive latency samples off-by-default + bench/repeat/windowed"
