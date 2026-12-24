#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 122: frame-pacing pipeline (todo 030/047). Up to two frame callbacks may be
# in flight (one per shm buffer) so an input response arriving while a frame is
# pending can present as soon as a buffer is free instead of always waiting a
# full extra frame period. Rapid typing/scroll/zoom/theme/split/overlay/prompt/
# resize transitions through the real event loop must still preserve input
# order, exact saved content, per-commit frame-done attribution, per-attach
# shm-buffer/canvas pixel parity (including busy-buffer catch-up damage), and
# partial-vs-full pixel parity under pipelined frames.

F_DIR="$TMP/frame-pacing"
mkdir -p "$F_DIR"

f_prepare_svc() {
  f_name=$1
  F_SVC_DIR="$F_DIR/$f_name"
  F_SVC_RUNTIME="$F_SVC_DIR/runtime"
  F_SVC_WORK="$F_SVC_DIR/work"
  F_SVC_SOCK="$F_SVC_RUNTIME/context.sock"
  F_SVC_TOKEN="$F_SVC_RUNTIME/token"
  mkdir -p "$F_SVC_RUNTIME" "$F_SVC_WORK" "$F_SVC_DIR/home/.config"
  chmod 700 "$F_SVC_RUNTIME"
  f_write_fixture
}

f_start_svc() {
  f_name=$1
  f_prepare_svc "$f_name"
  "$GO_WRAPPER" --service socket --runtime-dir "$F_SVC_RUNTIME" \
    --work "$F_SVC_WORK" --context-id "ctx-framepace-$f_name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --file-watch-interval 0 >"$F_SVC_DIR/svc.out" 2>"$F_SVC_DIR/svc.err" &
  SVC_PID=$!
  f_i=0
  while [ ! -S "$F_SVC_SOCK" ] && [ "$f_i" -lt 200 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: frame-pacing $f_name service exited early" >&2
      cat "$F_SVC_DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.05
    f_i=$((f_i + 1))
  done
  [ -S "$F_SVC_SOCK" ] || {
    echo "test: frame-pacing $f_name socket missing" >&2
    cat "$F_SVC_DIR/svc.err" >&2 || true
    exit 1
  }
}

f_stop_svc() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

f_write_fixture() {
  f_i=1
  printf 'base\n' >"$F_SVC_WORK/burst.txt"
  while [ "$f_i" -le 90 ]; do
    printf 'line %02d stable content\n' "$f_i" >>"$F_SVC_WORK/burst.txt"
    f_i=$((f_i + 1))
  done
}

f_check_file() {
  f_expect="$1"
  cp "$F_SVC_WORK/burst.txt" "$F_DIR/got.txt"
  printf '%s\n' "$f_expect" >"$F_DIR/expect-head"
  f_i=1
  while [ "$f_i" -le 90 ]; do
    printf 'line %02d stable content\n' "$f_i" >>"$F_DIR/expect-head"
    f_i=$((f_i + 1))
  done
  cmp -s "$F_DIR/got.txt" "$F_DIR/expect-head" || {
    echo "test: frame-pacing rapid typing/scroll lost/reordered input" >&2
    diff -u "$F_DIR/expect-head" "$F_DIR/got.txt" | head -40 >&2 || true
    exit 1
  }
}

f_write_bench() {
  cat >"$1" <<'BENCH'
0 text a
0 text b
0 text c
0 text d
0 text e
0 text f
0 text g
0 text h
0 text i
0 text j
0 text k
0 text l
0 text m
0 text n
0 text o
0 text p
0 text q
0 text r
0 text s
0 text t
0 keyseq Page_Down
0 keyseq Page_Down
0 keyseq Page_Up
0 keyseq C-x C-s
160 finish
BENCH
}

# Stress the pipeline with callbacks pending across rapid typing, scrolling,
# zoom, execute/theme prompt, options/describe-key/open-file overlays, splits,
# and compositor maximize/unmaximize resize (which triggers pending-callback
# buffer teardown/reallocation). 2 ms action spacing keeps updates inside the
# frame period so the second callback overlaps the first; the long finish tail
# measures host CPU while blocked on frame callbacks.
f_write_stress_bench() {
  cat >"$1" <<'BENCH'
0 text a
2 text b
2 text c
2 text d
2 text e
2 text f
2 text g
2 text h
2 text i
2 text j
2 text k
2 text l
2 text m
2 text n
2 text o
2 text p
2 text q
2 text r
2 text s
2 text t
2 keyseq Page_Down
2 keyseq Page_Down
2 keyseq Page_Up
2 keyseq C-=
2 keyseq C-=
2 keyseq C--
2 keyseq A-x
2 text light mode
2 keyseq Enter
2 keyseq A-x
2 text dark mode
2 keyseq Enter
2 keyseq A-x
2 text shrug
2 keyseq Enter
2 keyseq A-x
2 text options
2 keyseq Enter
2 keyseq Escape
2 keyseq C-h k
2 keyseq Escape
2 keyseq C-x C-f
2 keyseq Escape
2 keyseq C-x 2
2 keyseq C-x 3
2 keyseq C-x C-s
BENCH
  # Keep a visible unidirectional zoom redraw in flight around each
  # maximize/unmaximize request so the resulting configure reliably lands
  # with frame callbacks pending, regardless of shared-host scheduling.
  f_i=0
  while [ "$f_i" -lt 12 ]; do
    printf '2 keyseq C-=\n'
    f_i=$((f_i + 1))
  done >>"$1"
  cat >>"$1" <<'BENCH'
2 control-frame 2
120 keyseq C-=
BENCH
  f_i=1
  while [ "$f_i" -lt 12 ]; do
    printf '2 keyseq C-=\n'
    f_i=$((f_i + 1))
  done >>"$1"
  cat >>"$1" <<'BENCH'
180 keyseq Page_Down
BENCH
  f_i=0
  while [ "$f_i" -lt 12 ]; do
    printf '2 keyseq C--\n'
    f_i=$((f_i + 1))
  done >>"$1"
  cat >>"$1" <<'BENCH'
2 control-frame 2
120 keyseq C--
BENCH
  f_i=1
  while [ "$f_i" -lt 12 ]; do
    printf '2 keyseq C--\n'
    f_i=$((f_i + 1))
  done >>"$1"
  cat >>"$1" <<'BENCH'
350 finish
BENCH
}

f_write_setup() {
  cat >"$1" <<'SETUP'
open-file burst.txt 1 1
key C-e
SETUP
}

f_run_case() {
  f_case=$1
  f_mode=$2
  f_extra=${3:-}
  f_start_svc "$f_case"
  f_write_setup "$F_SVC_DIR/setup.txt"
  case "$f_case" in
    stress*) f_write_stress_bench "$F_SVC_DIR/bench.txt" ;;
    *) f_write_bench "$F_SVC_DIR/bench.txt" ;;
  esac
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    HOME="$F_SVC_DIR/home" XDG_CONFIG_HOME="$F_SVC_DIR/home/.config" \
    XCURSOR_SIZE= XCURSOR_THEME= DBUS_SESSION_BUS_ADDRESS= \
    XDG_CURRENT_DESKTOP= \
    timeout 35 "$BIN" --socket "$F_SVC_SOCK" --token-file "$F_SVC_TOKEN" \
    --role edit --width 800 --height 400 --quiet-log \
    --verify-frame-parity \
    --script "$F_SVC_DIR/setup.txt" \
    --latency-bench "$F_SVC_DIR/bench.txt" \
    --latency-samples "$F_SVC_DIR/latency.jsonl" \
    --ppm-final --ppm "$F_SVC_DIR/piped.ppm" \
    --ppm-step-dir "$F_SVC_DIR/steps" \
    $f_mode $f_extra \
    >"$F_SVC_DIR/$f_case.out" 2>"$F_SVC_DIR/$f_case.err"
  f_rc=$?
  set -e
  if [ "$f_rc" -ne 0 ]; then
    echo "test: frame-pacing $f_case host exited $f_rc" >&2
    tail -60 "$F_SVC_DIR/$f_case.out" "$F_SVC_DIR/$f_case.err" >&2 || true
    exit 1
  fi
  grep -q '^info host_detach reason=latency_bench_done$' "$F_SVC_DIR/$f_case.out" || {
    echo "test: frame-pacing $f_case did not finish event-loop bench" >&2
    tail -40 "$F_SVC_DIR/$f_case.out" >&2 || true
    exit 1
  }
  case "$f_case" in
    stress*)
      grep -q '^info toplevel_configure width=1024 height=[0-9][0-9]* maximized=1 ' "$F_SVC_DIR/$f_case.out" || {
        echo "test: frame-pacing $f_case maximize configure missing" >&2
        grep 'toplevel_configure' "$F_SVC_DIR/$f_case.out" >&2 || true
        exit 1
      }
      grep -q '^info toplevel_configure width=[0-9][0-9]* height=[0-9][0-9]* maximized=0 ' "$F_SVC_DIR/$f_case.out" || {
        echo "test: frame-pacing $f_case unmaximize configure missing" >&2
        grep 'toplevel_configure' "$F_SVC_DIR/$f_case.out" >&2 || true
        exit 1
      }
      ;;
  esac
  f_check_file 'baseabcdefghijklmnopqrst'
  f_case=$f_case F_MODE="$f_mode" F_SVC_DIR="$F_SVC_DIR" node <<'NODE'
const Fs = require('fs')
const dir = process.env.F_SVC_DIR
const name = process.env.f_case
const stress = name.startsWith('stress')
const fullRedraw = name.endsWith('-full')
const mode = process.env.F_MODE == '--windowed-view' ? 'windowed' : 'legacy'
function fail(msg) { console.error('test: frame-pacing ' + name + ' ' + msg); process.exit(1) }
const raw = Fs.readFileSync(dir + '/latency.jsonl', 'utf8')
const lines = raw.trim().split('\n').filter(Boolean).map((l) => JSON.parse(l))
const meta = lines.find((r) => r.kind == 'latency_meta')
const inputs = lines.filter((r) => r.kind == 'input')
const frames = lines.filter((r) => r.kind == 'frame')
if (!meta || meta.mode !== mode) fail('meta mode=' + (meta && meta.mode) + ' want ' + mode)
if (meta.dropped_inputs !== 0 || meta.dropped_frames !== 0)
  fail('dropped inputs=' + meta.dropped_inputs + ' frames=' + meta.dropped_frames)
if (meta.frames !== frames.length || meta.inputs !== inputs.length)
  fail('meta counts mismatch')
if (frames.length < 2) fail('too few frames=' + frames.length)
for (const key of [ 'frame_inflight_max', 'frames_inflight2', 'catchup_frames',
                    'catchup_bands', 'catchup_rows', 'parity_frames',
                    'parity_mismatch_pixels', 'parity_mismatch_rows',
                    'dispatch_polls', 'dispatch_zero_polls',
                    'resize_cancels', 'resize_cancel_callbacks',
                    'resize_cancel_max', 'host_cpu_ms' ]) {
  if (typeof meta[key] != 'number')
    fail('meta missing ' + key + '=' + meta[key])
}
if (meta.parity_frames != frames.length)
  fail('parity verified frames=' + meta.parity_frames + ' want=' + frames.length)
if (meta.parity_mismatch_pixels !== 0 || meta.parity_mismatch_rows !== 0)
  fail('buffer/canvas parity mismatch pixels=' + meta.parity_mismatch_pixels +
       ' rows=' + meta.parity_mismatch_rows)
// Input ordering: every scheduler action must appear exactly once, in order,
// with strictly increasing seq; never lost, duplicated, or reordered.
const benchLines = Fs.readFileSync(dir + '/bench.txt', 'utf8').trim().split('\n')
const expectedBench = []
for (const line of benchLines) {
  const parts = line.trim().split(/\s+/)
  const kind = parts[1]
  if (kind === 'finish') continue
  const event = kind === 'text' ? 'text'
    : (kind === 'keyseq' || kind === 'rawkey') ? 'key'
    : (kind === 'control-frame') ? 'control' : kind
  expectedBench.push(event)
}
const bench = inputs.filter((r) => r.source == 'bench')
const gotBench = bench.map((r) => r.event)
if (gotBench.length !== expectedBench.length ||
    gotBench.some((v, i) => v !== expectedBench[i]))
  fail('bench event order/count mismatch got=' + gotBench.length +
       ' want=' + expectedBench.length + ' firstDiff=' +
       gotBench.findIndex((v, i) => v !== expectedBench[i]))
let prevSeq = 0
for (const it of inputs) {
  if (!Number.isInteger(it.seq) || it.seq <= prevSeq)
    fail('input seq not strictly increasing seq=' + it.seq + ' prev=' + prevSeq)
  prevSeq = it.seq
}
const text = bench.filter((r) => r.event == 'text')
const wantText = stress ? 24 : 20
if (text.length !== wantText) fail('bench text inputs=' + text.length + ' expected=' + wantText)
for (const it of text) {
  const serviceText = typeof it.req === 'number' || typeof it.queue_ms === 'number'
  for (const key of [ 'render_ms', 'commit_ms',
                      'input_to_commit_ms', 'input_to_frame_ms' ]) {
    if (typeof it[key] != 'number')
      fail('text input seq=' + it.seq + ' missing ' + key)
  }
  if (serviceText) {
    for (const key of [ 'queue_ms', 'svc_rtt_ms', 'svc_view_ms',
                        'svc_total_ms', 'redraw_wait_ms' ]) {
      if (typeof it[key] != 'number')
        fail('text input seq=' + it.seq + ' missing ' + key)
    }
  }
  if (it.frame_wait_ms !== undefined) {
    if (typeof it.frame_wait_ms != 'number' || it.frame_wait_ms < 0 ||
        (serviceText && it.frame_wait_ms > it.redraw_wait_ms + 0.05))
      fail('text input seq=' + it.seq + ' bad frame_wait_ms=' + it.frame_wait_ms)
  }
  if (it.input_to_frame_ms < it.input_to_commit_ms)
    fail('text input seq=' + it.seq + ' frame before commit')
  if (serviceText && it.input_to_commit_ms + 0.05 < it.svc_total_ms + it.render_ms)
    fail('text input seq=' + it.seq + ' commit accounting inconsistent')
}
for (const it of bench) {
  if (it.event === 'control')
    continue
  if (typeof it.input_to_commit_ms != 'number' ||
      typeof it.input_to_frame_ms != 'number')
    fail('bench input seq=' + it.seq + ' event=' + it.event + ' missing commit/frame attribution')
}
let catchupSeen = 0
let inflight2Seen = 0
let prevFrameSeq = 0
for (const f of frames) {
  for (const key of [ 'inflight', 'busy_buffers', 'catchup_full', 'catchup_bands',
                      'catchup_rows', 'damage_full', 'damage_rows',
                      'parity_pixels', 'parity_rows' ]) {
    if (typeof f[key] != 'number')
      fail('frame seq=' + f.seq + ' missing ' + key + '=' + f[key])
  }
  if (!Number.isInteger(f.seq) || f.seq <= prevFrameSeq)
    fail('frame seq not strictly increasing seq=' + f.seq + ' prev=' + prevFrameSeq)
  prevFrameSeq = f.seq
  if (f.inflight < 1) fail('frame seq=' + f.seq + ' bad inflight=' + f.inflight)
  if (f.inflight > 2) fail('frame seq=' + f.seq + ' inflight=' + f.inflight + ' exceeds cap')
  if (f.busy_buffers < 0 || f.busy_buffers > 2)
    fail('frame seq=' + f.seq + ' bad busy_buffers=' + f.busy_buffers)
  if (f.damage_rows < 0 || f.damage_rows > meta.buffer_height)
    fail('frame seq=' + f.seq + ' bad damage_rows=' + f.damage_rows)
  if (f.parity_pixels !== 0 || f.parity_rows !== 0)
    fail('frame seq=' + f.seq + ' attach parity mismatch pixels=' + f.parity_pixels +
         ' rows=' + f.parity_rows)
  if (f.catchup_rows > 0) {
    catchupSeen++
    if (!f.catchup_full && f.catchup_bands < 1)
      fail('frame seq=' + f.seq + ' catch-up rows=' + f.catchup_rows + ' without bands')
    if (f.catchup_full && f.damage_full !== 1)
      fail('frame seq=' + f.seq + ' catch-up full rows=' + f.catchup_rows +
           ' without full damage')
    if (f.catchup_rows > f.damage_rows && f.damage_full !== 1)
      fail('frame seq=' + f.seq + ' catch-up rows=' + f.catchup_rows +
           ' exceed damage rows=' + f.damage_rows)
  }
  if (f.inflight >= 2) inflight2Seen++
}
if (meta.frame_inflight_max > 2)
  fail('frame inflight max=' + meta.frame_inflight_max + ' exceeded pipeline cap 2')
// Zero-timeout poll spinning while blocked must stay bounded relative to the
// actual work (bench inputs + frames), not fire continuously over the tail.
if (meta.dispatch_zero_polls > 4 * (inputs.length + frames.length + 16))
  fail('zero-timeout dispatch spin polls=' + meta.dispatch_zero_polls +
       ' total=' + meta.dispatch_polls + ' inputs=' + inputs.length +
       ' frames=' + frames.length)
if (stress) {
  if (frames.length < 5) fail('stress too few frames=' + frames.length)
  // Maximize and unmaximize configure the window while frame callbacks are
  // pending; at least one resize must tear down pending callbacks (and still
  // recover without stalling the pipeline or losing frame attribution).
  if (meta.resize_cancels < 1)
    fail('stress resize count=' + meta.resize_cancels + ' expected>=1')
  if (meta.resize_cancel_max < 1 || meta.resize_cancel_callbacks < 1)
    fail('stress never resized with a pending frame callback cancels=' +
         meta.resize_cancels + ' max=' + meta.resize_cancel_max +
         ' callbacks=' + meta.resize_cancel_callbacks)
  if (!fullRedraw) {
    if (inflight2Seen < 1)
      fail('stress never observed two frame callbacks in flight (max=' +
           meta.frame_inflight_max + ')')
    if (meta.frames_inflight2 < 1) fail('stress frames_inflight2=' + meta.frames_inflight2)
    if (meta.catchup_frames < 1 || meta.catchup_bands < 1 || meta.catchup_rows < 1)
      fail('stress no busy-buffer catch-up observed frames=' + meta.catchup_frames +
           ' bands=' + meta.catchup_bands + ' rows=' + meta.catchup_rows)
    if (catchupSeen < 1) fail('stress catch-up frame parity/damage not observed')
  }
  if (meta.bench_finish_ms - meta.bench_start_ms < 200)
    fail('stress bench tail too short for blocked CPU sample')
  // Blocked on frame callbacks for a long idle tail: a zero-timeout busy loop
  // would consume wall time as CPU (~elapsed). Keep a generous no-spin bound.
  if (meta.host_cpu_ms > meta.t_end_ms * 0.75 + 50)
    fail('host CPU spin while blocked cpu=' + meta.host_cpu_ms +
         'ms elapsed=' + meta.t_end_ms + 'ms')
}
if (frames.some((f) => f.inputs < 0))
  fail('bad frame input count')
for (const needle of [ 'burst.txt', dir, 'abcdefghijklmnopqrst' ]) {
  if (raw.includes(needle)) fail('sensitive value leaked into samples: ' + needle)
}
console.log('  frame-pacing ' + name + ' inputs=' + inputs.length +
            ' text=' + text.length + ' frames=' + frames.length +
            ' inflightMax=' + meta.frame_inflight_max +
            ' catchupFrames=' + meta.catchup_frames +
            ' catchupRows=' + meta.catchup_rows +
            ' resizeCancels=' + meta.resize_cancels +
            ' resizeMax=' + meta.resize_cancel_max +
            ' zeroPolls=' + meta.dispatch_zero_polls +
            ' polls=' + meta.dispatch_polls +
            ' cpuMs=' + meta.host_cpu_ms + '/' + meta.t_end_ms + ' ok')
NODE
}

f_run_case legacy '' ''
f_stop_svc
f_run_case legacy-full '' '--full-redraw'
f_stop_svc
cmp -s "$F_DIR/legacy/piped.ppm" "$F_DIR/legacy-full/piped.ppm" || {
  echo "test: frame-pacing pipelined event-loop partial PPM differs from full" >&2
  exit 1
}
f_run_case windowed '--windowed-view' ''
f_stop_svc
f_run_case windowed-full '--windowed-view' '--full-redraw'
f_stop_svc
cmp -s "$F_DIR/windowed/piped.ppm" "$F_DIR/windowed-full/piped.ppm" || {
  echo "test: frame-pacing windowed pipelined partial PPM differs from full" >&2
  exit 1
}
f_run_case stress '--windowed-view' ''
f_stop_svc
f_run_case stress-full '--windowed-view' '--full-redraw'
f_stop_svc
# The rapid stress actions intentionally interleave service scroll/split replies
# at sub-frame spacing, so their final viewport point can race differently by a
# few lines between runs; stale pixels/busy-buffer catch-up are instead proven
# per attach by --verify-frame-parity (parity_mismatch_*==0 above). The
# deterministic transition step-PPM partial-vs-full parity lives in
# 113-render-hotpath.sh.

# Setup-step PPMs (created while callbacks/resources initialise) must also
# match full redraw byte-for-byte for every mode, not only the final frame.
for f_pair in legacy:legacy-full windowed:windowed-full stress:stress-full; do
  f_p=${f_pair%%:*}
  f_f=${f_pair##*:}
  f_nstep=0
  for ppm in "$F_DIR/$f_p"/steps/step-*.ppm; do
    [ -e "$ppm" ] || continue
    base=$(basename "$ppm")
    fullppm="$F_DIR/$f_f/steps/$base"
    [ -s "$fullppm" ] || {
      echo "test: frame-pacing $f_f missing setup step $base" >&2
      exit 1
    }
    cmp -s "$ppm" "$fullppm" || {
      echo "test: frame-pacing $f_p setup step PPM differs from full redraw: $base" >&2
      exit 1
    }
    f_nstep=$((f_nstep + 1))
  done
  [ "$f_nstep" -ge 2 ] || {
    echo "test: frame-pacing $f_p too few setup step PPMs ($f_nstep)" >&2
    exit 1
  }
done

# Token non-leak across all services/logs.
for f_tok in "$F_DIR"/*/runtime/token; do
  [ -f "$f_tok" ] || continue
  f_tok_val=$(cat "$f_tok")
  for f_f in "$F_DIR"/*/*.out "$F_DIR"/*/*.err "$F_DIR"/*/svc.*; do
    [ -f "$f_f" ] || continue
    if grep -Fq "$f_tok_val" "$f_f" 2>/dev/null; then
      echo "test: frame-pacing token leaked into $f_f" >&2
      exit 1
    fi
  done
done

echo "test: PASS frame pacing pipeline (two in-flight callbacks, busy-buffer catch-up damage/parity, rapid transitions, PPM parity, no spin/leak)"
