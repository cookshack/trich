#!/bin/sh
# M4-T1 owner real-display dogfood helper (run on the host's g/h Wayland
# session, NOT in the container). Uses the current WAYLAND_DISPLAY and
# XDG_RUNTIME_DIR; never starts headless Weston and never mounts the host
# Wayland socket into a container.
#
# It drives one native context service + one real Wayland window through the
# combined Code/subagent -> diff/open-file -> edit/search/save -> split/return
# -> Dir -> permission/question -> close/reopen/restart/reattach workflow,
# writes the host logs and a final PPM, and verifies the deterministic output
# and workspace bytes. Visual/scale/seat inspection checklist is in
# m4/README.md ("Owner real-display dogfood").
set -eu

DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$DIR/.." && pwd)
REPO=$REPO_ROOT
BIN="$REPO_ROOT/host-wayland/trich-host"
WRAPPER="$REPO_ROOT/logic-go/trich-service"
AGENT_CLI="$REPO_ROOT/agent-cli/agent-cli.mjs"
FIXTURE="$DIR/fixtures/combined-opencode.events.jsonl"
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
if ! command -v weston >/dev/null 2>&1; then
  : # weston not needed on the real display
fi
# Make is incremental and rebuilds the host when M4 sources changed, so a stale
# host-wayland binary from an earlier checkout does not silently run.
make -C "$REPO_ROOT/host-wayland" -j"${TRICH_BUILD_JOBS:-4}" >/dev/null

# Default output lives under the repo's gitignored out/ so the container/agent
# can read the host g/h run at the same shared path (override TRICH_M4_OWNER_OUT).
OUT="${TRICH_M4_OWNER_OUT:-$REPO/out/m4-owner-live}"
TMP="$OUT/tmp.$$"
WORK="$TMP/work"
RUNTIME="$TMP/runtime"
RESTORE="$TMP/restore.json"
SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
SVC_PID=""

cleanup() {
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

mkdir -p "$OUT" "$RUNTIME" "$WORK/sub"
chmod 700 "$RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$WORK/notes.txt"
printf 'package sub\n' >"$WORK/sub/util.go"

start_service() {
  runtime=$1
  "$WRAPPER" --service socket --runtime-dir "$runtime" --work "$WORK" \
    --context-id ctx-m4-owner --role command --subscribe-queue 8 --response-queue 64 \
    --opencode-fixture "$FIXTURE" --restore-file "$RESTORE" \
    >"$OUT/service.out" 2>"$OUT/service.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$runtime/context.sock" ] && [ "$i" -lt 100 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || { cat "$OUT/service.err" >&2 || true; fail "service exited early"; }
    sleep 0.05
    i=$((i + 1))
  done
  [ -S "$runtime/context.sock" ] || { cat "$OUT/service.err" >&2 || true; fail "service socket missing"; }
}

run_host() {
  name=$1
  script=$2
  set +e
  WAYLAND_DISPLAY="$WAYLAND_DISPLAY" "$BIN" --socket "$SOCK" --token-file "$TOKEN" \
    --role edit --exit-after-ready --work "$WORK" --script "$script" \
    --width 1000 --height 600 --ppm "$OUT/$name.ppm" \
    >"$OUT/$name.out" 2>"$OUT/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || { cat "$OUT/$name.out" "$OUT/$name.err" >&2 || true; fail "host $name exited $rc"; }
  grep -q '^stage ready ' "$OUT/$name.err" || { cat "$OUT/$name.err" >&2 || true; fail "host $name missing ready"; }
  if grep -q 'response_ok=0' "$OUT/$name.out"; then
    grep 'script_step .*response_ok=0' "$OUT/$name.out" >&2 || true
    fail "host $name rejected a script action"
  fi
}

start_service "$RUNTIME"
cat >"$TMP/script1.txt" <<'EOS'
focus ses_sub
focus ses_main
code-open ses_main current
text /* owner */
key C-s
text parse
key Enter
save
pane split vertical ses_main
focus parser.go
focus ses_main
code-prompt ses_main Fix parser now
code-steer ses_main focus on diff
code-interrupt ses_sub
code-permission ses_main perm_1 once
code-question ses_main form_1 scope=all
EOS
run_host owner-phase1 "$TMP/script1.txt"
grep -q '^info service_layout schema=1 .*active_title="Code: Fix parser"' "$OUT/owner-phase1.out" || fail "Code main layout not rendered"
grep -q '^info service_external .*session=ses_main .*lane=main .*status=busy .*prompt_last="Fix the parser bug"' "$OUT/owner-phase1.out" || fail "main Code identity missing"
grep -q '^info service_external .*session=ses_sub .*parent=ses_main .*lane=subagent .*status=done .*surface=code-subagent' "$OUT/owner-phase1.out" || fail "subagent view missing"
grep -q '^info service_action view=view-0 op=open-file path=parser.go line=4' "$OUT/owner-phase1.out" || fail "tool/diff open-file action missing"
grep -q 'script_step .*command=code-open ses_main current .*active_title="parser.go"' "$OUT/owner-phase1.out" || fail "Code->diff file jump failed"
grep -q 'script_step .*command=save .*active_title="parser.go"' "$OUT/owner-phase1.out" || fail "file save step missing"
grep -q 'script_step .*command=pane split vertical ses_main .*panes=2 .*active_title="Code: Fix parser"' "$OUT/owner-phase1.out" || fail "split/return to Code failed"
grep -q 'window_request .*op=code-question .*"session":"ses_main","form_id":"form_1".*"answer":{"scope":"all"}' "$OUT/owner-phase1.out" || fail "question answer request missing"
grep -Fq '/* owner */' "$WORK/parser.go" || fail "edit/save did not write parser.go"
[ -s "$OUT/owner-phase1.ppm" ] || fail "owner phase1 PPM missing"
check_ppm() {
  PPM_FILE=$1 node <<'NODE'
const fs = require('fs')
const b = fs.readFileSync(process.env.PPM_FILE)
let p = 0
function tok() { while (p < b.length && b[p] <= 32) p++; const s = p; while (p < b.length && b[p] > 32) p++; return b.toString('ascii', s, p) }
if (tok() !== 'P6') process.exit(1)
const w = Number(tok()), h = Number(tok())
if (Number(tok()) !== 255) process.exit(1)
// Buffer dimensions are logical 1000x600 times the Wayland output scale (1x, 2x, ...).
if (!Number.isFinite(w) || !Number.isFinite(h) || w < 1000 || h < 600 || w * 600 !== h * 1000) process.exit(1)
if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
const d = b.subarray(p)
if (d.length !== w * h * 3) process.exit(1)
const s = w / 1000
let ink = 0
for (let y = 0; y < h - Math.round(20 * s); y++) for (let x = 0; x < w; x++) { const i = (y * w + x) * 3; if (d[i] !== 30 || d[i+1] !== 30 || d[i+2] !== 30) ink++ }
if (ink < 100) process.exit(1)
NODE
}
check_ppm "$OUT/owner-phase1.ppm" || fail "owner phase1 PPM invalid/blank"

cat >"$TMP/script2.txt" <<'EOS'
open-dir .
dir move 1
dir move -1
dir select 0
dir enter
dir up
dir back
dir up
dir sort size
dir sort name
dir select 2
dir open split vertical
text /* owner-dir */
save
focus .
dir refresh
EOS
run_host owner-phase2 "$TMP/script2.txt"
grep -q '^info service_listing .*path=\. cursor=[0-9]* entries=3 lines=3' "$OUT/owner-phase2.out" || fail "Dir listing metadata missing"
grep -q 'script_step .*command=dir enter .*active_title="Dir sub"' "$OUT/owner-phase2.out" || fail "Dir enter failed"
grep -q 'script_step .*command=dir open split vertical .*active_title="parser.go"' "$OUT/owner-phase2.out" || fail "Dir open split failed"
grep -Fq '/* owner-dir */' "$WORK/parser.go" || fail "Dir edit/save failed"
check_ppm "$OUT/owner-phase2.ppm" || fail "owner phase2 PPM invalid/blank"

# Save restore, close the window, restart the context, reopen/reattach.
TOKEN_VALUE=$(cat "$TOKEN")
cat >"$TMP/savequit.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command --session ses_m4_owner_save \
  <"$TMP/savequit.jsonl" >"$OUT/savequit.out" 2>"$OUT/savequit.err" || { cat "$OUT/savequit.out" "$OUT/savequit.err" >&2; fail "restore-save/quit failed"; }
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
[ -s "$RESTORE" ] || fail "restore file missing"
[ "$(stat -c %a "$RESTORE")" = 600 ] || fail "restore file mode not 600"
if grep -Fq "$TOKEN_VALUE" "$OUT"/service.* "$OUT"/owner-*.out "$OUT"/owner-*.err "$RESTORE" 2>/dev/null; then
  fail "capability token leaked into logs/restore"
fi

RUNTIME2="$TMP/runtime2"
mkdir -p "$RUNTIME2"
chmod 700 "$RUNTIME2"
start_service "$RUNTIME2"
SOCK="$RUNTIME2/context.sock"
TOKEN="$RUNTIME2/token"
cat >"$TMP/post.txt" <<'EOS'
focus ses_main
code-steer ses_main after restore
focus parser.go
text /* owner-restored */
key C-s
text parse
key Enter
save
focus ses_main
EOS
run_host owner-post "$TMP/post.txt"
grep -q '^info service_external .*session=ses_main .*reattach=attached' "$OUT/owner-post.out" || fail "main Code reattach did not attach"
grep -q '^info service_external .*session=ses_sub .*reattach=attached' "$OUT/owner-post.out" || fail "subagent reattach did not attach"
grep -q 'window_request .*op=code-steer .*"session":"ses_main","text":"after restore"' "$OUT/owner-post.out" || fail "post-reattach steer missing"
grep -Fq '/* owner-restored */' "$WORK/parser.go" || fail "post-reattach edit/save failed"
check_ppm "$OUT/owner-post.ppm" || fail "owner post PPM invalid/blank"

TOKEN2_VALUE=$(cat "$TOKEN")
if grep -Fq "$TOKEN2_VALUE" "$OUT"/service.* "$OUT"/owner-*.out "$OUT"/owner-*.err "$RESTORE" 2>/dev/null; then
  fail "second capability token leaked into logs/restore"
fi
cat >"$TMP/quit.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command --session ses_m4_owner_quit \
  <"$TMP/quit.jsonl" >"$OUT/quit.out" 2>"$OUT/quit.err" || { cat "$OUT/quit.out" "$OUT/quit.err" >&2; fail "quit failed"; }
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "owner-live: PASS real Wayland display combined workflow"
echo "owner-live: inspect $OUT/owner-phase1.ppm $OUT/owner-phase2.ppm $OUT/owner-post.ppm and host logs in $OUT"
echo "owner-live: visual checklist also in m4/README.md (Owner real-display dogfood)"
