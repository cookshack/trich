#!/bin/sh
# M5-T6 owner real-display M5 cockpit dogfood helper (run on the host's g/h
# Wayland session, NOT in the container). Uses the current WAYLAND_DISPLAY and
# XDG_RUNTIME_DIR; never starts headless Weston and never mounts the host
# Wayland socket into a container.
#
# It drives one native context service + one real Wayland window (1000x600
# logical) through the merged M5 cockpit with the M5 fixture:
#   1. attention list/next/prev/focus, quick permission + question
#      (code-answer/code-cancel-question), diff open-file/code-open jump/edit/
#      save, host open-file prompt create/edit/save, Dir file ops/marks/reveal
#      and split layout.
#   2. live Dir watcher (--dir-watch-interval 50): external create/delete
#      without explicit refresh, Dir keys n/p/reveal, marks/revision/
#      invalidation=watch preserved, PPM evidence.
#   3. restore-save of Dir marks/Code refs/layout, service restart with delayed
#      reattach, pending first frame, async Code/subagent reattach + attention,
#      post-attach attention/steer/edit/save and open-file-new.
#
# Logs and PPMs are written under ${TRICH_M5_OWNER_OUT:-$REPO/out/
# m5-owner-live}; the workspace/runtime live in a temp dir removed on exit.
# PPM checks are scale-aware (logical 1000x600 times the Wayland output scale).
# The capability token is never printed.
#
# Owner manual visual/scale/seat checklist after PASS:
#   - PPMs are 1000x600 at output scale 1, 2000x1200 at scale 2 (or the host
#     output's actual integer scale) and render Code main/subagent tabs, diff
#     rows, host prompt, Dir marks/selection, split panes and restored buffers
#     legibly at the host DPI.
#   - On the real seat try keyboard focus/typing/Enter/Escape, pointer
#     click/select/wheel, touch (g), frameless drag/resize/close, and mixed-DPI
#     output moves; report any display/scale/seat/focus bug with the logs/PPMs.
set -eu

DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$DIR/.." && pwd)
REPO=$REPO_ROOT
BIN="$REPO_ROOT/host-wayland/trich-host"
WRAPPER="$REPO_ROOT/logic-go/trich-service"
AGENT_CLI="$REPO_ROOT/agent-cli/agent-cli.mjs"
FIXTURE="$DIR/fixtures/m5-cockpit.events.jsonl"
export PATH="/home/matt/tools/m2/go/bin:$PATH"

if [ -z "${WAYLAND_DISPLAY:-}" ]; then
  echo "owner-live: WAYLAND_DISPLAY is not set. Run this on the host's Wayland display session (g/h), not in the container." >&2
  exit 2
fi
if [ -z "${XDG_RUNTIME_DIR:-}" ] || [ ! -S "$XDG_RUNTIME_DIR/$WAYLAND_DISPLAY" ]; then
  echo "owner-live: Wayland socket $XDG_RUNTIME_DIR/$WAYLAND_DISPLAY not found (WAYLAND_DISPLAY=$WAYLAND_DISPLAY)." >&2
  echo "Start a terminal in the host Wayland session or set XDG_RUNTIME_DIR/WAYLAND_DISPLAY appropriately." >&2
  exit 2
fi

# Make is incremental and rebuilds the host when M5 sources changed, so a stale
# host-wayland binary from an earlier checkout does not silently run. Build the
# Go service too when a toolchain is available; the wrapper rebuilds on demand
# otherwise and a fresh container-built binary runs on a host without Go.
make -C "$REPO_ROOT/host-wayland" -j"${TRICH_BUILD_JOBS:-4}" >/dev/null
if command -v go >/dev/null 2>&1; then
  make -C "$REPO_ROOT/logic-go" build >/dev/null
fi

# Default output lives under the repo's gitignored out/ so the container/agent
# can read the host g/h run at the same shared path (override TRICH_M5_OWNER_OUT).
OUT="${TRICH_M5_OWNER_OUT:-$REPO/out/m5-owner-live}"
TMP="$OUT/tmp.$$"
WORK="$TMP/work"
RUNTIME="$TMP/runtime"
RUNTIME2="$TMP/runtime2"
RESTORE="$TMP/restore.json"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
STEPS1="$OUT/steps1"
STEPS2A="$OUT/steps2a"
STEPS2B="$OUT/steps2b"
SVC_PID=""
LIVE_PID=""

cleanup() {
  if [ -n "${LIVE_PID:-}" ]; then
    kill -TERM "$LIVE_PID" 2>/dev/null || true
    wait "$LIVE_PID" 2>/dev/null || true
    LIVE_PID=""
  fi
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

fail() {
  echo "owner-live: FAIL $*" >&2
  echo "owner-live: logs in $OUT" >&2
  exit 1
}

assert_log() {
  file=$1
  pattern=$2
  msg=$3
  if ! grep -q -- "$pattern" "$file"; then
    cat "$file" >&2 || true
    fail "$msg"
  fi
}

assert_file_has() {
  file=$1
  needle=$2
  msg=$3
  if ! grep -Fq -- "$needle" "$file" 2>/dev/null; then
    cat "$file" >&2 || true
    fail "$msg"
  fi
}

check_ppm_ink() {
  ppm=$1
  min=${2:-100}
  [ -s "$ppm" ] || fail "missing PPM $ppm"
  if ! PPM_FILE="$ppm" PPM_MIN="$min" PPM_W=1000 PPM_H=600 node <<'NODE'
const fs = require('fs')
const b = fs.readFileSync(process.env.PPM_FILE)
const lw = Number(process.env.PPM_W), lh = Number(process.env.PPM_H), min = Number(process.env.PPM_MIN)
let p = 0
function tok() { while (p < b.length && b[p] <= 32) p++; const s = p; while (p < b.length && b[p] > 32) p++; return b.toString('ascii', s, p) }
if (tok() !== 'P6') { console.error('owner-live: not P6 ' + process.env.PPM_FILE); process.exit(1) }
const w = Number(tok()), h = Number(tok())
if (!Number.isFinite(w) || !Number.isFinite(h) || w < lw || h < lh || w * lh !== h * lw) {
  console.error('owner-live: PPM ' + w + 'x' + h + ' not logical ' + lw + 'x' + lh + ' at integer scale: ' + process.env.PPM_FILE)
  process.exit(1)
}
if (Number(tok()) !== 255) { console.error('owner-live: PPM maxval'); process.exit(1) }
if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
const d = b.subarray(p)
if (d.length !== w * h * 3) { console.error('owner-live: PPM data length mismatch ' + process.env.PPM_FILE); process.exit(1) }
const s = w / lw
let ink = 0
for (let y = 0; y < h - Math.round(20 * s); y++)
  for (let x = 0; x < w; x++) {
    const i = (y * w + x) * 3
    if (d[i] !== 30 || d[i + 1] !== 30 || d[i + 2] !== 30) ink++
  }
if (ink < min) { console.error('owner-live: low ink ' + ink + ' < ' + min + ' in ' + process.env.PPM_FILE); process.exit(1) }
NODE
  then
    fail "invalid/blank PPM $ppm"
  fi
}

check_ppm_changed() {
  a=$1
  b=$2
  msg=$3
  [ -s "$a" ] && [ -s "$b" ] || fail "missing PPM for change check ($msg)"
  if ! PPM_A="$a" PPM_B="$b" node <<'NODE'
const fs = require('fs')
function parse(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() { while (p < b.length && b[p] <= 32) p++; const s = p; while (p < b.length && b[p] > 32) p++; return b.toString('ascii', s, p) }
  if (tok() !== 'P6') process.exit(2)
  const w = Number(tok()), h = Number(tok())
  if (!Number.isFinite(w) || !Number.isFinite(h)) process.exit(2)
  if (Number(tok()) !== 255) process.exit(2)
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  const d = b.subarray(p)
  if (d.length !== w * h * 3) process.exit(2)
  return { w, h, d }
}
const a = parse(process.env.PPM_A), b = parse(process.env.PPM_B)
if (a.w !== b.w || a.h !== b.h) process.exit(3)
let changed = 0
for (let i = 0; i < a.d.length; i += 3)
  if (a.d[i] !== b.d[i] || a.d[i + 1] !== b.d[i + 1] || a.d[i + 2] !== b.d[i + 2]) changed++
if (changed === 0) { console.error('owner-live: PPM frames unchanged ' + process.env.PPM_A + ' ' + process.env.PPM_B); process.exit(1) }
NODE
  then
    fail "$msg"
  fi
}

check_no_token() {
  token=$1
  label=$2
  shift 2
  if grep -Fq -- "$token" "$@" 2>/dev/null; then
    fail "$label capability token leaked into logs/workspace/restore"
  fi
}

verify_listing_delta() {
  out=$1
  delta=$2
  label=$3
  if ! OUT_FILE="$out" DELTA="$delta" LABEL="$label" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.OUT_FILE, 'utf8').split('\n')
  .filter(l => l.startsWith('info service_listing ') && l.includes('path=. '))
if (lines.length < 2) {
  console.error('owner-live: missing path=. listing lines for ' + process.env.LABEL)
  process.exit(1)
}
const num = (l, k) => { const m = l.match(new RegExp(' ' + k + '=([0-9]+)')); return m ? Number(m[1]) : -1 }
const str = (l, k) => { const m = l.match(new RegExp(' ' + k + '=(\\S*)')); return m ? m[1] : '' }
const a = lines[0], b = lines[lines.length - 1]
const delta = Number(process.env.DELTA)
if (num(b, 'entries') !== num(a, 'entries') + delta) {
  console.error('owner-live: watcher ' + process.env.LABEL + ' entries ' + num(a, 'entries') + ' -> ' + num(b, 'entries'))
  process.exit(1)
}
if (!(num(b, 'revision') > num(a, 'revision'))) {
  console.error('owner-live: watcher ' + process.env.LABEL + ' revision did not increase')
  process.exit(1)
}
if (str(b, 'invalidation') !== 'watch') {
  console.error('owner-live: watcher ' + process.env.LABEL + ' invalidation=' + str(b, 'invalidation'))
  process.exit(1)
}
if (str(a, 'marks').split(',').indexOf('parser.go') < 0 ||
    str(b, 'marks').split(',').indexOf('parser.go') < 0) {
  console.error('owner-live: watcher ' + process.env.LABEL + ' lost parser.go mark: ' + str(a, 'marks') + ' -> ' + str(b, 'marks'))
  process.exit(1)
}
console.log('owner-live: watcher ' + process.env.LABEL + ' entries ' + num(a, 'entries') + '->' + num(b, 'entries') +
  ' revision ' + num(a, 'revision') + '->' + num(b, 'revision') + ' invalidation=watch marks=' + str(b, 'marks'))
NODE
  then
    fail "$label watcher listing mismatch"
  fi
}

start_service() {
  runtime=$1
  sock=$2
  prefix=$3
  shift 3
  "$WRAPPER" --service socket --runtime-dir "$runtime" --work "$WORK" \
    --context-id ctx-m5-owner --role command --subscribe-queue 8 --response-queue 64 \
    --dir-watch-interval 50 --opencode-fixture "$FIXTURE" --restore-file "$RESTORE" \
    "$@" >"$OUT/$prefix.out" 2>"$OUT/$prefix.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 100 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      cat "$OUT/$prefix.err" >&2 || true
      fail "service exited early ($prefix)"
    fi
    sleep 0.05
    i=$((i + 1))
  done
  [ -S "$sock" ] || { cat "$OUT/$prefix.err" >&2 || true; fail "service socket missing ($prefix)"; }
}

run_host() {
  name=$1
  script=$2
  steps=${3:-}
  set -- --socket "$SOCK" --token-file "$TOKEN" --role edit --exit-after-ready \
    --work "$WORK" --script "$script" --width 1000 --height 600 --ppm "$OUT/$name.ppm"
  if [ -n "$steps" ]; then
    set -- "$@" --ppm-step-dir "$steps"
  fi
  set +e
  XDG_RUNTIME_DIR="$XDG_RUNTIME_DIR" WAYLAND_DISPLAY="$WAYLAND_DISPLAY" \
    timeout 30 "$BIN" "$@" >"$OUT/$name.out" 2>"$OUT/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    cat "$OUT/$name.out" "$OUT/$name.err" >&2 || true
    fail "host $name exited $rc"
  fi
  if ! grep -q '^stage ready ' "$OUT/$name.err"; then
    cat "$OUT/$name.err" >&2 || true
    fail "host $name missing ready"
  fi
  if grep -q 'response_ok=0' "$OUT/$name.out"; then
    grep 'script_step .*response_ok=0' "$OUT/$name.out" >&2 || true
    fail "host $name rejected a script action"
  fi
}

start_live_host() {
  name=$1
  script=$2
  steps=$3
  last=$4
  set -- --socket "$SOCK" --token-file "$TOKEN" --role edit \
    --exit-on-external-update --ppm-final --script "$script" \
    --ppm-step-dir "$steps" --ppm "$OUT/$name.ppm" --width 1000 --height 600
  XDG_RUNTIME_DIR="$XDG_RUNTIME_DIR" WAYLAND_DISPLAY="$WAYLAND_DISPLAY" \
    timeout 20 "$BIN" "$@" >"$OUT/$name.out" 2>"$OUT/$name.err" &
  LIVE_PID=$!
  i=0
  while :; do
    if ! kill -0 "$LIVE_PID" 2>/dev/null; then
      cat "$OUT/$name.out" "$OUT/$name.err" >&2 || true
      LIVE_PID=""
      fail "live host $name exited before attach/script"
    fi
    if grep -q '^stage ready ' "$OUT/$name.err" 2>/dev/null &&
       grep -q "^info script_step index=$last " "$OUT/$name.out" 2>/dev/null; then
      break
    fi
    if [ "$i" -ge 200 ]; then
      kill -TERM "$LIVE_PID" 2>/dev/null || true
      wait "$LIVE_PID" 2>/dev/null || true
      LIVE_PID=""
      cat "$OUT/$name.out" "$OUT/$name.err" >&2 || true
      fail "timed out starting live host $name"
    fi
    sleep 0.05
    i=$((i + 1))
  done
}

finish_live_host() {
  name=$1
  set +e
  wait "$LIVE_PID"
  rc=$?
  set -e
  LIVE_PID=""
  if [ "$rc" -ne 0 ]; then
    cat "$OUT/$name.out" "$OUT/$name.err" >&2 || true
    fail "live host $name exited $rc"
  fi
  if ! grep -q '^stage ready ' "$OUT/$name.err"; then
    cat "$OUT/$name.err" >&2 || true
    fail "live host $name missing ready"
  fi
  if grep -q 'response_ok=0' "$OUT/$name.out"; then
    grep 'script_step .*response_ok=0' "$OUT/$name.out" >&2 || true
    fail "live host $name rejected a script action"
  fi
}

mkdir -p "$OUT" "$RUNTIME" "$RUNTIME2" "$WORK/sub"
rm -rf "$STEPS1" "$STEPS2A" "$STEPS2B"
mkdir -p "$STEPS1" "$STEPS2A" "$STEPS2B"
chmod 700 "$RUNTIME" "$RUNTIME2"
cat >"$WORK/parser.go" <<'EOF'
package parser

func parse() {
	return "bad"
}

func format() {
	return "old"
}
EOF
printf 'one\ntwo\nthree\n' >"$WORK/notes.txt"
printf 'package sub\n' >"$WORK/sub/util.go"

start_service "$RUNTIME" "$SOCK" service1

# ---- Phase 1: attention, quick permission/question, diff open-file +
# code-open jump/edit/save, host prompt open-file create/edit/save, Dir file
# ops/marks/clear-marks/reveal, split layout. ----
cat >"$TMP/script1.txt" <<'EOS'
attention list
attention next
attention prev
attention next
attention focus perm_1
code-answer ses_main once
code-cancel-question ses_main
attention list
attention list
focus ses_main
code-open ses_main current
text // m5 owner
save
focus ses_main
key C-x C-f
text owner-new.txy
key Backspace
text t
key Enter
text // created by owner prompt
save
open-dir .
dir mark parser.go
dir clear-marks
dir mark parser.go
dir mkdir m5dir
dir create m5file.txt hello owner
dir copy m5file.txt m5copy.txt
dir rename m5copy.txt m5renamed.txt
dir delete m5renamed.txt
dir create m5dir/nested.txt nested
dir copy m5file.txt m5dir/copied.txt recursive
dir rename m5dir/copied.txt m5dir/renamed.txt
dir delete m5dir/renamed.txt
dir delete m5dir/nested.txt
dir mkdir m5dir-empty
dir delete m5dir
dir delete m5dir-empty
dir reveal sub
dir mark util.go
dir up
dir reveal parser.go
dir sort size
dir sort name
pane split vertical .
focus ses_main
EOS
run_host owner-phase1 "$TMP/script1.txt" "$STEPS1"

assert_log "$OUT/owner-phase1.out" '^info service_layout schema=1 .*active_title="Code: Fix parser"' "Code main layout not rendered"
assert_log "$OUT/owner-phase1.out" '^info service_external .*session=ses_main .*lane=main .*status=busy .*surface=code-session' "main Code identity missing"
assert_log "$OUT/owner-phase1.out" '^info service_external .*session=ses_sub .*parent=ses_main .*lane=subagent .*surface=code-subagent' "subagent view missing"
assert_log "$OUT/owner-phase1.out" '^info service_domain attention=2 sessions=2 permission=1 question=1 tool_error=0 error=0' "initial attention counts not 2 (pending permission/question)"
assert_log "$OUT/owner-phase1.out" '^info service_domain .*attention=0 ' "attention count not reduced to 0 after quick permission/question"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=attention prev .*focus=view-[0-9]*' "attention prev did not focus owning main view"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=attention next .*focus=view-[0-9]*' "attention next did not focus owning main view"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=attention focus perm_1 ' "attention focus perm_1 step missing"
assert_log "$OUT/owner-phase1.out" '^info window_request .*op=code-permission .*"session":"ses_main".*"decision":"once"' "quick permission answer request missing"
assert_log "$OUT/owner-phase1.out" '^info window_request .*op=code-question .*"session":"ses_main".*"cancel":true' "quick question cancel request missing"
assert_log "$OUT/owner-phase1.out" '^info service_action view=view-0 op=open-file path=parser.go line=2' "diff open-file action missing"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=code-open ses_main current .*active_title="parser.go"' "diff code-open jump failed"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=save .*active_title="parser.go"' "parser.go save step missing"
assert_log "$OUT/owner-phase1.out" '^info host_prompt active=1 kind=open-file .*event=open' "host open-file prompt open log missing"
assert_log "$OUT/owner-phase1.out" '^info host_prompt_suggest kind=open-file ' "host open-file prompt suggestion log missing"
assert_log "$OUT/owner-phase1.out" '^info host_prompt active=1 kind=open-file .*text="owner-new.txt" event=submit' "host open-file prompt edit/submit text mismatch"
assert_log "$OUT/owner-phase1.out" '^info window_request .*op=open-file .*"path":"owner-new.txt".*"create":true.*"replace":true' "host prompt open-file create:true/replace:true request missing"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=save .*active_title="owner-new.txt"' "host-created file edit/save step failed"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=dir clear-marks .*response_ok=1' "dir clear-marks failed"
assert_log "$OUT/owner-phase1.out" '^info service_listing .*marks=.*parser.go' "Dir marks missing parser.go"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=dir reveal parser.go .*active_title="Dir \."' "Dir reveal parser.go failed"
assert_log "$OUT/owner-phase1.out" 'script_step .*command=pane split vertical \. .*panes=2' "split layout with Dir failed"

assert_file_has "$WORK/parser.go" '// m5 owner' "Code diff jump edit/save did not write parser.go"
[ "$(cat "$WORK/owner-new.txt" 2>/dev/null)" = '// created by owner prompt' ] || fail "host prompt open-file create/edit/save content mismatch"
[ "$(cat "$WORK/m5file.txt" 2>/dev/null)" = 'hello owner' ] || fail "dir create m5file.txt content mismatch"
[ -f "$WORK/m5file.txt" ] || fail "dir create m5file.txt missing"
[ ! -e "$WORK/m5renamed.txt" ] || fail "dir delete/rename m5renamed.txt not applied"
[ ! -e "$WORK/m5dir" ] || fail "dir recursive cleanup/delete m5dir not applied"
[ ! -e "$WORK/m5dir-empty" ] || fail "dir delete m5dir-empty not applied"

check_ppm_ink "$STEPS1/step-11.ppm" 100
check_ppm_ink "$STEPS1/step-15.ppm" 100
check_ppm_ink "$STEPS1/step-20.ppm" 100
check_ppm_ink "$STEPS1/step-45.ppm" 100
check_ppm_ink "$OUT/owner-phase1.ppm" 100
check_ppm_changed "$STEPS1/step-10.ppm" "$STEPS1/step-11.ppm" "Code main vs parser.go jump PPM unchanged"
check_ppm_changed "$STEPS1/step-14.ppm" "$STEPS1/step-15.ppm" "host prompt open PPM unchanged"
check_ppm_changed "$STEPS1/step-44.ppm" "$STEPS1/step-45.ppm" "Dir reveal vs split PPM unchanged"
echo "owner-live: PASS phase1 attention/quick permission+question/diff open/host prompt create/edit/save/Dir ops+marks+reveal/split"

# ---- Phase 2: live Dir watcher (--dir-watch-interval 50), external create/
# delete without explicit refresh; Dir keys n/p/reveal; PPM evidence. ----
cat >"$TMP/watch-create-script.txt" <<'EOS'
focus .
key n
key p
dir reveal parser.go
EOS
start_live_host watch-create "$TMP/watch-create-script.txt" "$STEPS2A" 4
printf 'live-watch\n' >"$WORK/watched.txt"
finish_live_host watch-create
assert_log "$OUT/watch-create.out" '^info service_event .*audit_source=dir-watch audit_actor=watcher' "watcher create event missing"
assert_log "$OUT/watch-create.out" '^info host_detach reason=external_update' "watcher create host did not detach on external update"
assert_log "$OUT/watch-create.out" '^info window_request .*op=dir .*"action":"move","delta":1' "Dir key n move request missing"
assert_log "$OUT/watch-create.out" '^info window_request .*op=dir .*"action":"move","delta":-1' "Dir key p move request missing"
assert_log "$OUT/watch-create.out" '^info window_request .*op=dir .*"action":"reveal","path":"parser.go"' "Dir reveal parser.go request missing"
if grep -q 'window_request .*op=dir .*"action":"refresh"' "$OUT/watch-create.out"; then
  fail "watcher create used explicit dir refresh"
fi
verify_listing_delta "$OUT/watch-create.out" 1 create

cat >"$TMP/watch-delete-script.txt" <<'EOS'
focus .
EOS
start_live_host watch-delete "$TMP/watch-delete-script.txt" "$STEPS2B" 1
rm -f "$WORK/watched.txt"
finish_live_host watch-delete
assert_log "$OUT/watch-delete.out" '^info service_event .*audit_source=dir-watch audit_actor=watcher' "watcher delete event missing"
assert_log "$OUT/watch-delete.out" '^info host_detach reason=external_update' "watcher delete host did not detach on external update"
assert_log "$OUT/watch-delete.out" '^info service_listing .*marks=.*parser.go' "watcher delete lost Dir marks"
if grep -q 'window_request .*op=dir .*"action":"refresh"' "$OUT/watch-delete.out"; then
  fail "watcher delete used explicit dir refresh"
fi
verify_listing_delta "$OUT/watch-delete.out" -1 delete
check_ppm_ink "$STEPS2A/step-04.ppm" 100
check_ppm_ink "$OUT/watch-create.ppm" 100
check_ppm_ink "$STEPS2B/step-01.ppm" 100
check_ppm_ink "$OUT/watch-delete.ppm" 100
check_ppm_changed "$STEPS2A/step-04.ppm" "$OUT/watch-create.ppm" "watcher create baseline vs watched PPM unchanged"
check_ppm_changed "$STEPS2B/step-01.ppm" "$OUT/watch-delete.ppm" "watcher delete baseline vs watched PPM unchanged"
check_ppm_changed "$OUT/watch-create.ppm" "$OUT/watch-delete.ppm" "watcher create vs delete PPM unchanged"
echo "owner-live: PASS phase2 live watcher create/delete without refresh + Dir keys n/p/reveal + marks/revision/invalidation=watch"

# Token must not appear in logs/workspace before restore-save.
TOKEN_VALUE=$(cat "$TOKEN")
check_no_token "$TOKEN_VALUE" "phase1/2" "$OUT"/*.out "$OUT"/*.err \
  "$WORK/parser.go" "$WORK/notes.txt" "$WORK/owner-new.txt" "$WORK/m5file.txt"

# ---- Phase 3: restore-save Dir marks/Code refs/layout, restart with delayed
# reattach, pending first frame, async Code/subagent reattach + attention,
# post-attach attention/steer/edit/save, open-file-new. ----
cat >"$TMP/savequit.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command --session ses_m5_owner_save \
  <"$TMP/savequit.jsonl" >"$OUT/savequit.out" 2>"$OUT/savequit.err" || { cat "$OUT/savequit.out" "$OUT/savequit.err" >&2; fail "restore-save/quit failed"; }
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || fail "service quit exit $rc"
[ -s "$RESTORE" ] || fail "restore file missing"
[ "$(stat -c %a "$RESTORE")" = 600 ] || fail "restore file mode not 600"
[ ! -e "$SOCK" ] && [ ! -e "$TOKEN" ] || fail "first service cleanup incomplete"
check_no_token "$TOKEN_VALUE" "first" "$OUT"/*.out "$OUT"/*.err "$RESTORE" \
  "$WORK/parser.go" "$WORK/notes.txt" "$WORK/owner-new.txt" "$WORK/m5file.txt"
assert_file_has "$RESTORE" 'Fix parser' "restore missing Code session ref"
assert_file_has "$RESTORE" 'parser.go' "restore missing Dir marks/file ref"
assert_log "$RESTORE" '"kind": "split"' "restore missing split layout"

SOCK2="$RUNTIME2/context.sock"
TOKEN2="$RUNTIME2/token"
SOCK="$SOCK2"
TOKEN="$TOKEN2"
start_service "$RUNTIME2" "$SOCK2" service2 --opencode-reattach-delay 1000 --opencode-reattach-timeout 5000

cat >"$TMP/pre.txt" <<'EOS'
focus ses_main
EOS
run_host restore-pending "$TMP/pre.txt"
assert_log "$OUT/restore-pending.out" '^info service_external .*session=ses_main .*reattach=pending' "restored Code main not pending"
assert_log "$OUT/restore-pending.out" '^info service_external .*session=ses_sub .*reattach=pending' "restored subagent not pending"
assert_log "$OUT/restore-pending.out" '^info service_layout .*panes=2' "restored split layout missing"
assert_log "$OUT/restore-pending.out" '^info service_listing .*marks=.*parser.go' "restored Dir marks missing"
assert_log "$OUT/restore-pending.out" '^info service_surface .*buffer=owner-new.txt' "restored owner-new.txt buffer missing"
sleep 1.5

cat >"$TMP/post.txt" <<'EOS'
attention next
attention prev
focus ses_main
code-steer ses_main after m5 owner restore
focus .
dir reveal parser.go
open-file-new restored-new.txt
text // restored m5 owner
save
focus ses_main
EOS
run_host restore-attached "$TMP/post.txt"
assert_log "$OUT/restore-attached.out" '^info service_external .*session=ses_main .*reattach=attached' "main Code reattach did not attach"
assert_log "$OUT/restore-attached.out" '^info service_external .*session=ses_sub .*reattach=attached' "subagent reattach did not attach"
assert_log "$OUT/restore-attached.out" '^info service_domain .*attention=[1-9]' "restored Code attention missing after reattach"
assert_log "$OUT/restore-attached.out" '^info service_layout .*panes=2' "post-reattach layout not restored"
assert_log "$OUT/restore-attached.out" '^info service_listing .*marks=.*parser.go' "post-reattach Dir marks lost"
assert_log "$OUT/restore-attached.out" '^info window_request .*op=attention .*"action":"next"' "post-reattach attention next request missing"
assert_log "$OUT/restore-attached.out" '^info window_request .*op=attention .*"action":"prev"' "post-reattach attention prev request missing"
assert_log "$OUT/restore-attached.out" '^info window_request .*op=code-steer .*"session":"ses_main","text":"after m5 owner restore"' "post-reattach steer missing"
assert_log "$OUT/restore-attached.out" 'script_step .*command=open-file-new restored-new.txt .*active_title="restored-new.txt"' "open-file-new restored-new.txt failed"
assert_file_has "$WORK/restored-new.txt" '// restored m5 owner' "post-reattach file edit/save failed"
check_ppm_ink "$OUT/restore-pending.ppm" 100
check_ppm_ink "$OUT/restore-attached.ppm" 100
check_ppm_changed "$OUT/restore-pending.ppm" "$OUT/restore-attached.ppm" "restored pending vs attached PPM unchanged"

TOKEN2_VALUE=$(cat "$TOKEN2")
check_no_token "$TOKEN2_VALUE" "second" "$OUT"/*.out "$OUT"/*.err "$RESTORE" \
  "$WORK/parser.go" "$WORK/notes.txt" "$WORK/owner-new.txt" "$WORK/m5file.txt" "$WORK/restored-new.txt"
check_no_token "$TOKEN_VALUE" "first-final" "$OUT"/*.out "$OUT"/*.err "$RESTORE" \
  "$WORK/parser.go" "$WORK/notes.txt" "$WORK/owner-new.txt" "$WORK/m5file.txt" "$WORK/restored-new.txt"

cat >"$TMP/quit2.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK2" --token-file "$TOKEN2" --role command --session ses_m5_owner_quit \
  <"$TMP/quit2.jsonl" >"$OUT/quit2.out" 2>"$OUT/quit2.err" || { cat "$OUT/quit2.out" "$OUT/quit2.err" >&2; fail "second service quit failed"; }
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || fail "second service exit $rc"
[ ! -e "$SOCK2" ] && [ ! -e "$TOKEN2" ] || fail "second service cleanup incomplete"
assert_file_has "$OUT/quit2.out" '"adapter":"fake-opencode"' "lifecycle status missing adapter"
check_no_token "$TOKEN2_VALUE" "second-final" "$OUT"/*.out "$OUT"/*.err "$RESTORE" \
  "$WORK/parser.go" "$WORK/notes.txt" "$WORK/owner-new.txt" "$WORK/m5file.txt" "$WORK/restored-new.txt"
check_no_token "$TOKEN_VALUE" "first-final" "$OUT"/*.out "$OUT"/*.err "$RESTORE" \
  "$WORK/parser.go" "$WORK/notes.txt" "$WORK/owner-new.txt" "$WORK/m5file.txt" "$WORK/restored-new.txt"

echo "owner-live: PASS phase3 restore-save Dir marks/Code attention/layout + restart pending/async reattach + post-attach attention/steer/edit/save"
echo "owner-live: PASS real Wayland display M5 cockpit workflow"
echo "owner-live: inspect $OUT/owner-phase1.ppm $OUT/watch-create.ppm $OUT/watch-delete.ppm $OUT/restore-pending.ppm $OUT/restore-attached.ppm and logs in $OUT"
echo "owner-live: visual/scale/seat checklist is in the header of m5/owner-live.sh"
