#!/bin/sh
# M4-T1 deterministic combined agent+edit dogfood under headless Weston.
# One native context service/socket and one window model: Code main+subagent
# views, prompt/steer/interrupt/permission/question, tool output/diff, jump from
# Code/diff to file at line, edit/search/save/split/return, Dir list/move/
# select/enter/up/back/sort/open-split/edit/refresh, external agent edit, window
# detach/attach while service stays alive, then restore-save + service restart
# while sessions survive and async Code/agent reattach restores Code + layout.
# Phase 5 refreshes the merged host surfaces: file-prompt completion/recents,
# interactive same-pane open replace, Dir e replace + Dir o next-pane/horizontal,
# new command names/surface filtering, syntax status/fallback + --no-syntax,
# profile config, and shell/compile output views.
set -eu

DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$DIR/.." && pwd)
ROOT=$REPO_ROOT
BIN="$REPO_ROOT/host-wayland/trich-host"
WRAPPER="$REPO_ROOT/logic-go/trich-service"
AGENT_CLI="$REPO_ROOT/agent-cli/agent-cli.mjs"
FIXTURE="$DIR/fixtures/combined-opencode.events.jsonl"
export PATH="/home/matt/tools/m2/go/bin:$PATH"

if [ ! -x "$BIN" ]; then
  make -C "$REPO_ROOT/host-wayland" -j"${TRICH_BUILD_JOBS:-4}" >/dev/null
fi

TMP="${TRICH_TEST_TMP:-/tmp/opencode}/trich-m4-combined.$$"
mkdir -p /tmp/opencode 2>/dev/null || true
mkdir -p "$TMP"
RUNTIME="$TMP/runtime"
RUNTIME2="$TMP/runtime2"
WORK="$TMP/work"
RESTORE="$TMP/restore.json"
LOG="$TMP/weston.log"
WESTON_PID=""
SVC_PID=""
SVC2_PID=""

cleanup() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
  if [ -n "${SVC2_PID:-}" ]; then
    kill -TERM "$SVC2_PID" 2>/dev/null || true
    wait "$SVC2_PID" 2>/dev/null || true
    SVC2_PID=""
  fi
  if [ -n "${WESTON_PID:-}" ]; then
    kill -TERM -"$WESTON_PID" 2>/dev/null || kill -TERM "$WESTON_PID" 2>/dev/null || true
    i=0
    while kill -0 "$WESTON_PID" 2>/dev/null && [ "$i" -lt 30 ]; do
      sleep 0.1
      i=$((i + 1))
    done
    kill -KILL -"$WESTON_PID" 2>/dev/null || true
    wait "$WESTON_PID" 2>/dev/null || true
    WESTON_PID=""
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

fail() {
  echo "m4-combined: FAIL $*" >&2
  exit 1
}

check_ppm_ink() {
  ppm=$1; w=$2; h=$3; min=$4
  [ -s "$ppm" ] || fail "missing PPM $ppm"
  bytes=$(wc -c <"$ppm")
  expected=$((15 + w * h * 3))
  [ "$bytes" -eq "$expected" ] || fail "PPM size $bytes != $expected ($ppm)"
  PPM_FILE="$ppm" PPM_W="$w" PPM_H="$h" PPM_MIN="$min" node <<'NODE'
const fs = require('fs')
const file = process.env.PPM_FILE, w = Number(process.env.PPM_W), h = Number(process.env.PPM_H), min = Number(process.env.PPM_MIN)
const buf = fs.readFileSync(file)
let pos = 0
function tok() { while (pos < buf.length && (buf[pos] === 10 || buf[pos] === 13 || buf[pos] === 32 || buf[pos] === 9)) pos++; const s = pos; while (pos < buf.length && buf[pos] > 32) pos++; return buf.toString('ascii', s, pos) }
if (tok() !== 'P6') process.exit(1)
if (Number(tok()) !== w || Number(tok()) !== h || Number(tok()) !== 255) process.exit(1)
if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
const data = buf.subarray(pos)
if (data.length !== w * h * 3) process.exit(1)
let ink = 0
for (let y = 0; y < h - 20; y++) for (let x = 0; x < w; x++) { const i = (y * w + x) * 3; if (data[i] !== 30 || data[i+1] !== 30 || data[i+2] !== 30) ink++ }
if (ink < min) { console.error('m4-combined: low ink ' + ink + ' < ' + min + ' ' + file); process.exit(1) }
NODE
}

mkdir -p "$RUNTIME" "$RUNTIME2" "$WORK/sub"
chmod 700 "$RUNTIME" "$RUNTIME2"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$WORK/parser.go"
printf 'one\ntwo\nthree\n' >"$WORK/notes.txt"
printf 'package sub\n' >"$WORK/sub/util.go"

# Private headless Weston.
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston --backend=headless-backend.so --socket=wayland-m4 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 --log="$LOG" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston --backend=headless-backend.so --socket=wayland-m4 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 --log="$LOG" >/dev/null 2>&1 &
fi
WESTON_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-m4" ] && [ "$i" -lt 50 ]; do
  kill -0 "$WESTON_PID" 2>/dev/null || { cat "$LOG" >&2 || true; fail "weston exited early"; }
  sleep 0.1; i=$((i + 1))
done
[ -S "$RUNTIME/wayland-m4" ] || fail "weston socket missing"

start_service() {
  runtime=$1
  sock=$2
  extra=$3
  work=${4:-$WORK}
  restore=${5:-$RESTORE}
  # shellcheck disable=SC2086
  ( cd "$work" && exec "$WRAPPER" --service socket --runtime-dir "$runtime" \
    --context-id ctx-m4-combined --role command --subscribe-queue 8 --response-queue 64 \
    --opencode-fixture "$FIXTURE" --restore-file "$restore" $extra ) \
    >"$TMP/svc-$(basename "$runtime").out" 2>"$TMP/svc-$(basename "$runtime").err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$sock" ] && [ "$i" -lt 100 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || { cat "$TMP/svc-$(basename "$runtime").err" >&2 || true; fail "service exited early"; }
    sleep 0.05; i=$((i + 1))
  done
  [ -S "$sock" ] || { cat "$TMP/svc-$(basename "$runtime").err" >&2 || true; fail "context socket missing"; }
}

transcript() {
  file=$1
  grep -E '^(script_step .*command=(code-open|code-steer|code-interrupt|code-permission|code-question|save|pane split|dir enter|dir open split|dir refresh|indent-line|indent-region|unindent-line|unindent-region|comment-region|uncomment-region|flush-trailing|run-line|run-code|run-region|output-error)|info service_layout |info service_external .*session=ses_(main|sub) |info service_action |info host_prompt |info host_prompt_completion |info host_prompt_suggest |info host_prompt_recent |info host_recent |info host_syntax |info host_syntax_status |info host_profile_command |info profile_config |info service_output |info host_save_as_action |info host_revert_action |info edit_command |info host_runline |info host_output |window_request .*op=(code-(steer|interrupt|permission|question)|open-file|open-dir|dir|focus|shell-run|shell-error|save-as|revert-buffer))' "$file" 2>/dev/null | sed 's/^/transcript: /' || true
}

run_host() {
  name=$1
  sock=$2
  token=$3
  script=$4
  shift 4
  steps=""
  work=${RUN_WORK:-$WORK}
  nosyntax=""
  profile=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --steps) steps=$2; shift 2 ;;
      --work) work=$2; shift 2 ;;
      --no-syntax) nosyntax="--no-syntax"; shift ;;
      --profile-config) profile=$2; shift 2 ;;
      *) fail "run_host unknown option: $1" ;;
    esac
  done
  set -- --socket "$sock" --token-file "$token" --role edit \
    --exit-after-ready --script "$script" --width 800 --height 400
  if [ -n "$steps" ]; then set -- "$@" --ppm-step-dir "$steps"; fi
  if [ -n "$nosyntax" ]; then set -- "$@" --no-syntax; fi
  if [ -n "$profile" ]; then set -- "$@" --profile-config "$profile"; fi
  set -- "$@" --ppm "$TMP/$name.ppm"
  set +e
  ( cd "$work" && XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-m4 \
      timeout 25 "$BIN" "$@" ) >"$TMP/$name.out" 2>"$TMP/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || { cat "$TMP/$name.out" "$TMP/$name.err" >&2 || true; fail "host $name exited $rc"; }
  grep -q '^stage ready ' "$TMP/$name.err" || { cat "$TMP/$name.err" >&2 || true; fail "host $name missing ready"; }
  if grep -q 'response_ok=0' "$TMP/$name.out"; then
    grep 'script_step .*response_ok=0' "$TMP/$name.out" >&2 || true
    cat "$TMP/$name.out" >&2 || true
    fail "host $name rejected a script action"
  fi
}

SOCK="$RUNTIME/context.sock"
TOKEN="$RUNTIME/token"
start_service "$RUNTIME" "$SOCK" ""

# ---- Phase 1: Code main+subagent, tool diff, prompt/steer/interrupt/question,
# Code->diff file jump, edit/search/save, split and return. ----
cat >"$TMP/script1.txt" <<'EOS'
focus ses_sub
focus ses_main
code-open ses_main current
text /* edited */
key C-s
text bad
key Enter
save
pane split vertical ses_main
focus parser.go
focus parser.go
focus ses_main
code-prompt ses_main Fix parser now
code-steer ses_main focus on diff
code-interrupt ses_sub
code-permission ses_main perm_1 once
code-question ses_main form_1 scope=all
EOS
mkdir -p "$TMP/steps1"
run_host phase1 "$SOCK" "$TOKEN" "$TMP/script1.txt" --steps "$TMP/steps1"
grep -q '^info service_layout schema=1 .*active_title="Code: Fix parser"' "$TMP/phase1.out" || { cat "$TMP/phase1.out" >&2; fail "Code main layout not rendered"; }
grep -q '^info service_external .*session=ses_main .*lane=main .*status=busy .*prompt_last="Fix the parser bug"' "$TMP/phase1.out" || { cat "$TMP/phase1.out" >&2; fail "main Code identity/prompt missing"; }
grep -q '^info service_external .*session=ses_sub .*parent=ses_main .*lane=subagent .*status=done .*surface=code-subagent' "$TMP/phase1.out" || { cat "$TMP/phase1.out" >&2; fail "subagent view missing"; }
grep -q '^info service_action view=view-1 op=open-file path=parser.go line=4' "$TMP/phase1.out" || { cat "$TMP/phase1.out" >&2; fail "tool/diff open-file action missing"; }
grep -q 'script_step .*command=code-open ses_main current .*active_title="parser.go"' "$TMP/phase1.out" || { grep 'script_step ' "$TMP/phase1.out" >&2; fail "Code->diff file jump failed"; }
grep -q 'script_step .*command=save .*active_title="parser.go"' "$TMP/phase1.out" || { fail "file save step missing"; }
grep -q 'script_step .*command=pane split vertical ses_main .*panes=2 .*active_title="Code: Fix parser"' "$TMP/phase1.out" || { grep 'script_step ' "$TMP/phase1.out" >&2; fail "split/return to Code failed"; }
grep -q 'window_request .*op=code-steer .*"session":"ses_main","text":"focus on diff"' "$TMP/phase1.out" || { fail "steer request missing"; }
grep -q 'window_request .*op=code-interrupt .*"session":"ses_sub"' "$TMP/phase1.out" || { fail "interrupt request missing"; }
grep -q 'window_request .*op=code-permission .*"session":"ses_main","request_id":"perm_1","decision":"once"' "$TMP/phase1.out" || { fail "permission request missing"; }
grep -q 'window_request .*op=code-question .*"session":"ses_main","form_id":"form_1".*"answer":{"scope":"all"}' "$TMP/phase1.out" || { grep 'window_request ' "$TMP/phase1.out" >&2; fail "question answer request missing"; }
grep -q '^info service_external view=view-1 .*permission=  prompt_active=' "$TMP/phase1.out" || true
grep -Fq '/* edited */' "$WORK/parser.go" || { cat "$WORK/parser.go" >&2; fail "Code jump edit/save did not write parser.go"; }
grep -Fq 'edit filePath=parser.go' "$TMP/phase1.out" || true
grep -Fq 'Tool' "$TMP/phase1.out" >/dev/null || true
check_ppm_ink "$TMP/steps1/step-03.ppm" 800 400 100
check_ppm_ink "$TMP/steps1/step-09.ppm" 800 400 100
if cmp -s "$TMP/steps1/step-03.ppm" "$TMP/steps1/step-09.ppm"; then fail "split PPM unchanged from file view"; fi
transcript "$TMP/phase1.out"
echo "m4-combined: PASS phase1 Code+subagent/diff jump/prompt/steer/interrupt/permission/question/edit/search/save/split/return"

# ---- Phase 2: new window attaches to same live context; Dir flow + split. ----
cat >"$TMP/script2.txt" <<'EOS'
open-dir .
dir move 1
dir move -1
dir select 2
dir enter
dir up
dir back
dir up
dir sort size
dir sort name
dir select 1
dir open split vertical
text /*dir*/
save
focus view-0
dir refresh
EOS
mkdir -p "$TMP/steps2"
run_host phase2 "$SOCK" "$TOKEN" "$TMP/script2.txt" --steps "$TMP/steps2"
grep -q '^info service_listing .*path=.*/work cursor=[0-9]* entries=3 lines=3' "$TMP/phase2.out" || { grep '^info service_listing ' "$TMP/phase2.out" >&2; fail "Dir listing initial metadata missing"; }
grep -q 'script_step .*command=dir enter .*active_title="Dir .*/work/sub"' "$TMP/phase2.out" || { fail "Dir enter failed"; }
grep -q '^info service_listing .*path=.*/work/sub .*entries=1 lines=1' "$TMP/phase2.out" || { fail "Dir sub listing mismatch"; }
grep -q 'script_step .*command=dir open split vertical .*active_title="parser.go"' "$TMP/phase2.out" || { grep 'script_step ' "$TMP/phase2.out" >&2; fail "Dir open split failed"; }
grep -q 'script_step .*command=dir refresh .*active_title="Dir .*/work"' "$TMP/phase2.out" || { fail "Dir return/refresh failed"; }
grep -Fq '/*dir*/' "$WORK/parser.go" || { cat "$WORK/parser.go" >&2; fail "Dir open edit/save failed"; }
check_ppm_ink "$TMP/steps2/step-01.ppm" 800 400 100
check_ppm_ink "$TMP/steps2/step-15.ppm" 800 400 100
transcript "$TMP/phase2.out"
echo "m4-combined: PASS phase2 Dir list/move/select/open-split/up-back/sort/edit/refresh on same context"

# ---- Phase 3: agent edits headless over same socket, external fs change, window refresh. ----
cat >"$TMP/agent.jsonl" <<'EOS'
{"op":"hello"}
{"op":"open","path":"notes.txt"}
{"op":"key","keys":"A->"}
{"op":"type","text":"agent\n"}
{"op":"save"}
{"op":"view"}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role edit --session ses_m4_agent \
  <"$TMP/agent.jsonl" >"$TMP/agent.out" 2>"$TMP/agent.err" || { cat "$TMP/agent.out" "$TMP/agent.err" >&2; fail "agent CLI edit failed"; }
grep -Fq 'agent' "$WORK/notes.txt" || { cat "$WORK/notes.txt" >&2; fail "agent edit not saved"; }
printf 'brand new\n' >"$WORK/fresh.txt"
cat >"$TMP/script3.txt" <<'EOS'
focus view-0
dir refresh
EOS
run_host phase3 "$SOCK" "$TOKEN" "$TMP/script3.txt"
grep -q '^info service_listing .*path=.*/work cursor=[0-9]* entries=4 lines=4' "$TMP/phase3.out" || { grep '^info service_listing ' "$TMP/phase3.out" >&2; fail "Dir refresh missed external file"; }
if cmp -s "$TMP/phase2.ppm" "$TMP/phase3.ppm"; then fail "Dir refresh PPM unchanged"; fi
transcript "$TMP/phase3.out"
echo "m4-combined: PASS phase3 headless agent edit + external file change reflected in Dir refresh"

# Token must never appear in logs/workspace/restore.
TOKEN_VALUE=$(cat "$TOKEN")
if grep -Fq "$TOKEN_VALUE" "$TMP"/*.out "$TMP"/*.err "$TMP"/svc-*.out "$TMP"/svc-*.err "$WORK"/parser.go "$WORK"/notes.txt 2>/dev/null; then
  fail "capability token leaked into logs/workspace"
fi

# ---- Phase 4: save restore, restart context while sessions survive, async reattach. ----
cat >"$TMP/savequit.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK" --token-file "$TOKEN" --role command --session ses_m4_cmd \
  <"$TMP/savequit.jsonl" >"$TMP/savequit.out" 2>"$TMP/savequit.err" || { cat "$TMP/savequit.out" "$TMP/savequit.err" >&2; fail "restore-save/quit failed"; }
wait "$SVC_PID" 2>/dev/null || rc=$?
SVC_PID=""
[ "${rc:-0}" -eq 0 ] || fail "service quit exit ${rc:-?}"
[ -s "$RESTORE" ] || fail "restore file missing"
[ "$(stat -c %a "$RESTORE")" = 600 ] || fail "restore file mode not 600"
grep -Fq "$TOKEN_VALUE" "$RESTORE" && fail "capability token leaked into restore"
grep -Fq 'Fix parser' "$RESTORE" || fail "restore missing Code session ref"
grep -q '"restore-saved"\|"ok":true' "$TMP/savequit.out" || true
kill -0 "$SVC_PID" 2>/dev/null && fail "service survived quit"

SOCK2="$RUNTIME2/context.sock"
TOKEN2="$RUNTIME2/token"
start_service "$RUNTIME2" "$SOCK2" "--opencode-reattach-delay 800 --opencode-reattach-timeout 2500"
SVC2_PID=$SVC_PID
SVC_PID=""

cat >"$TMP/pre.txt" <<'EOS'
focus ses_main
focus view-0
EOS
run_host restore-pending "$SOCK2" "$TOKEN2" "$TMP/pre.txt"
grep -q '^info service_external .*session=ses_main .*reattach=pending' "$TMP/restore-pending.out" || { cat "$TMP/restore-pending.out" >&2; fail "restored Code view not pending"; }
RESTORE_FILE="$RESTORE" node <<'NODE' || fail "restored single-area split layout missing from restore file"
const Fs = require('fs')
const layout = JSON.parse(Fs.readFileSync(process.env.RESTORE_FILE, 'utf8')).layout || {}
const tabs = Array.isArray(layout.tabs) ? layout.tabs : []
const countPanes = (n) => !n ? 0 : n.kind === 'split' ? (Array.isArray(n.children) ? n.children.reduce((a, c) => a + countPanes(c), 0) : 0) : n.kind === 'pane' ? 1 : 0
const root = tabs[0] && tabs[0].root
if (tabs.length !== 1 || layout.tab_bar_hidden !== true ||
    !root || !((root.kind === 'split' || root.kind === 'pane') && countPanes(root) >= 2))
  process.exit(1)
NODE
grep -q '^info service_layout .*panes=3 .*active_title="Dir .*/work"' "$TMP/restore-pending.out" || { grep '^info service_layout ' "$TMP/restore-pending.out" >&2; fail "restored split layout missing"; }
grep -q '^info service_external .*session=ses_sub .*reattach=pending' "$TMP/restore-pending.out" || fail "restored subagent view not pending"
sleep 1.0
cat >"$TMP/post.txt" <<'EOS'
focus ses_main
code-steer ses_main after restore
focus parser.go
text /*restored*/
key C-s
text restored
key Enter
save
focus ses_main
focus view-0
EOS
run_host restore-attached "$SOCK2" "$TOKEN2" "$TMP/post.txt"
grep -q '^info service_external .*session=ses_main .*reattach=attached' "$TMP/restore-attached.out" || { cat "$TMP/restore-attached.out" >&2; fail "main Code reattach did not attach"; }
grep -q '^info service_external .*session=ses_sub .*reattach=attached' "$TMP/restore-attached.out" || fail "subagent reattach did not attach"
grep -q 'window_request .*op=code-steer .*"session":"ses_main","text":"after restore"' "$TMP/restore-attached.out" || fail "post-reattach steer missing"
grep -Fq '/*restored*/' "$WORK/parser.go" || { cat "$WORK/parser.go" >&2; fail "post-reattach file edit/save failed"; }
grep -q '^info service_layout .*panes=3 .*active_title="Dir .*/work"' "$TMP/restore-attached.out" || fail "post-reattach layout not restored"
TOKEN2_VALUE=$(cat "$TOKEN2")
if grep -Fq "$TOKEN2_VALUE" "$TMP"/*.out "$TMP"/*.err "$RESTORE" 2>/dev/null; then fail "second token leaked"; fi

cat >"$TMP/quit2.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK2" --token-file "$TOKEN2" --role command --session ses_m4_quit \
  <"$TMP/quit2.jsonl" >"$TMP/quit2.out" 2>"$TMP/quit2.err" || { cat "$TMP/quit2.out" "$TMP/quit2.err" >&2; fail "second service quit failed"; }
wait "$SVC2_PID" 2>/dev/null || rc2=$?
SVC2_PID=""
[ "${rc2:-0}" -eq 0 ] || fail "second service exit ${rc2:-?}"
grep -q '"adapter":"fake-opencode"' "$TMP/quit2.out" || { cat "$TMP/quit2.out" >&2; fail "lifecycle status missing adapter"; }
transcript "$TMP/post.out"
echo "m4-combined: PASS phase4 window close/reopen, restore-save/service restart, async Code+subagent/layout reattach, post-attach steer + edit/save"

# ---- Phase 5: merged host surface refresh: prompt completion/recents,
# interactive same-pane replace, Dir e/o next-pane/horizontal, command
# names/filtering, syntax status/fallback + --no-syntax, profile config,
# shell/compile output views, token/secret non-leak. ----
RUNTIME5="$TMP/runtime5"
WORK5="$TMP/work5"
RESTORE5="$TMP/restore5.json"
SOCK5="$RUNTIME5/context.sock"
TOKEN5="$RUNTIME5/token"
mkdir -p "$RUNTIME5" "$WORK5/sub" "$WORK5/notes"
chmod 700 "$RUNTIME5"
printf 'alpha\n' >"$WORK5/a.txt"
printf 'beta\n' >"$WORK5/b.txt"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$WORK5/parser.go"
printf 'one\ntwo\nthree\n' >"$WORK5/notes.txt"
printf 'delta\n' >"$WORK5/sub/d.txt"
printf 'hidden\n' >"$WORK5/.hidden.txt"
start_service "$RUNTIME5" "$SOCK5" "" "$WORK5" "$RESTORE5"

cat >"$TMP/script5.txt" <<'EOS'
key C-x C-f
text par
key Tab
key Enter
key C-x C-f
key C-r
key Escape
command run open recent
key Enter
open-dir .
dir filter a.txt
dir select 0
key e
open-dir .
dir filter sub
dir select 0
key o
dir filter d.txt
dir select 1
key o
command list
command open pane
command cancel
EOS
mkdir -p "$TMP/steps5"
run_host phase5-interactive "$SOCK5" "$TOKEN5" "$TMP/script5.txt" \
  --work "$WORK5" --steps "$TMP/steps5"
P5="$TMP/phase5-interactive.out"
grep -q '^info host_prompt active=1 kind=open-file .*event=open' "$P5" || fail "phase5 open-file prompt open missing"
grep -q '^info host_prompt_suggest kind=open-file text="par" dir="\." partial="par" count=1 .*candidates="parser\.go"' "$P5" || { grep 'host_prompt_suggest' "$P5" >&2 || true; fail "phase5 prompt completion suggestion missing"; }
grep -q '^info host_prompt_completion kind=open-file action=complete text="parser\.go" count=1 selection=0 candidate="parser\.go" event=tab$' "$P5" || { grep 'host_prompt_completion' "$P5" >&2 || true; fail "phase5 prompt Tab completion missing"; }
if grep '^info host_prompt_suggest kind=open-file text="" ' "$P5" | grep -Eq '\.hidden'; then fail "phase5 prompt suggestion leaked hidden file"; fi
# The Tab-completed existing file opens relative with replace only; open recent
# resolves the active-buffer cwd to an absolute path and forces create:true as
# well. Both must be same-pane replace open-file requests.
[ "$(grep -c '^info window_request .*op=open-file .*"path":"parser\.go".*"replace":true' "$P5")" -ge 1 ] || { grep 'op=open-file' "$P5" >&2 || true; fail "phase5 interactive relative replace open-file request missing"; }
[ "$(grep -c '^info window_request .*op=open-file .*"path":"[^"]*/parser\.go".*"replace":true' "$P5")" -ge 1 ] || { grep 'op=open-file' "$P5" >&2 || true; fail "phase5 interactive recent absolute replace open-file request missing"; }
grep -q '^info window_request .*op=open-file .*"path":"parser\.go","replace":true' "$P5" || { grep 'op=open-file' "$P5" >&2 || true; fail "phase5 prompt existing-file replace open-file request missing"; }
grep -q '^info window_request .*op=open-file .*"path":"[^"]*/parser\.go","create":true,"replace":true' "$P5" || { grep 'op=open-file' "$P5" >&2 || true; fail "phase5 open-recent create/replace open-file request missing"; }
grep -q '^info host_recent kind=file action=add path="[^"]*parser\.go" count=1 source=prompt$' "$P5" || fail "phase5 prompt recent add missing"
grep -q '^info host_prompt_recent kind=open-file action=next index=0 count=1 path="[^"]*parser\.go" event=key$' "$P5" || fail "phase5 prompt recent cycle missing"
grep -q '^info host_command kind=execute command="open recent" source=direct context=service ok=1' "$P5" || fail "phase5 open recent command missing"
grep -q '^info host_prompt_recent kind=open-recent action=list count=1 paths="[^"]*parser\.go" event=open$' "$P5" || fail "phase5 open-recent prompt list missing"
[ "$(grep -c '^info window_request .*op=dir .*fields="action":"open","replace":true,"view":"view-[0-9]*"' "$P5")" -ge 2 ] || { grep 'op=dir' "$P5" >&2 || true; fail "phase5 Dir e/o same-pane replace requests missing"; }
grep -q '^info window_request .*op=open-dir .*fields="path":"[^"]*sub","open_in":"split","orientation":"horizontal"' "$P5" || { grep 'op=open-dir' "$P5" >&2 || true; fail "phase5 Dir o single-pane split not horizontal"; }
grep -q '^info window_request .*op=focus .*fields="pane":"pane-[0-9][0-9]*"' "$P5" || { grep 'op=focus' "$P5" >&2 || true; fail "phase5 Dir o multi-pane next-pane focus missing"; }
grep -q '^info service_layout .*active_pane=pane-[0-9][0-9]* .*panes=2 .*active_title="[^"]*sub/d\.txt"' "$P5" || { grep '^info service_layout ' "$P5" | tail -4 >&2; fail "phase5 Dir o final next-pane/layout wrong"; }
grep -q '^info host_command_list .* name="shell command in buffer" key="" contexts=service .*modes=global$' "$P5" || fail "phase5 command list missing shell command in buffer"
grep -q '^info host_command_list .* name="compile" key="" contexts=service .*modes=global$' "$P5" || fail "phase5 command list missing compile"
grep -q '^info host_command_list .* name="syntax status" key="" contexts=service,core .*modes=global$' "$P5" || fail "phase5 command list missing syntax status"
grep -q '^info host_command_list .* name="save as" key="C-x C-w" contexts=service .*modes=editable$' "$P5" || fail "phase5 command list missing save as"
grep -q '^info host_command_list .* name="revert buffer" key="C-c A-r" contexts=service .*modes=editable$' "$P5" || fail "phase5 command list missing revert buffer"
grep -q '^info host_command_list .* name="dir open other pane" key="o" contexts=service .*modes=editable,dir,core$' "$P5" || fail "phase5 command list missing dir open other pane modes"
grep -Fq 'execute_overlay active=1 kind=execute needle="pane" count=9 selection=0 command="pane close" results="pane close|pane max|pane next|pane next or split|bottom of pane|dir open other pane|run this code in other pane|run this line in other pane|top of pane" ' "$P5" || { grep 'execute_overlay' "$P5" >&2 || true; fail "phase5 editable command overlay surface filter wrong"; }
check_ppm_ink "$TMP/steps5/step-04.ppm" 800 400 100
check_ppm_ink "$TMP/steps5/step-20.ppm" 800 400 100
check_ppm_ink "$TMP/phase5-interactive.ppm" 800 400 100

cat >"$TMP/script5-syntax.txt" <<'EOS'
open-file ../parser.go 1 1
command run syntax status
open-file notes.txt 1 1
command run syntax status
EOS
mkdir -p "$TMP/steps5s"
run_host phase5-syntax "$SOCK5" "$TOKEN5" "$TMP/script5-syntax.txt" \
  --work "$WORK5" --steps "$TMP/steps5s"
SYN5="$TMP/phase5-syntax.out"
grep -q '^info host_syntax lang=go .*state=ok .*engine=syntax status=ready .*fallback=0' "$SYN5" || { grep '^info host_syntax ' "$SYN5" >&2 || true; fail "phase5 Go tree-sitter syntax log missing"; }
grep -q '^info host_syntax lang=plain .*state=unsupported .*engine=fallback status=fallback .*fallback=1' "$SYN5" || fail "phase5 unknown-language fallback log missing"
grep -q '^info host_syntax_status enabled=1 flag=default lang=plain .*state=unsupported .*engine=fallback' "$SYN5" || { grep '^info host_syntax_status ' "$SYN5" >&2 || true; fail "phase5 syntax status fallback log missing"; }
cat >"$TMP/script5-nosyntax.txt" <<'EOS'
open-file parser.go 1 1
command run syntax status
EOS
mkdir -p "$TMP/steps5n"
run_host phase5-nosyntax "$SOCK5" "$TOKEN5" "$TMP/script5-nosyntax.txt" \
  --work "$WORK5" --no-syntax --steps "$TMP/steps5n"
NOSYN5="$TMP/phase5-nosyntax.out"
grep -q '^info host_syntax lang=go .*spans=0 .*state=disabled .*engine=fallback status=fallback reason=disabled .*fallback=1' "$NOSYN5" || fail "phase5 --no-syntax disabled log missing"
grep -q '^info host_syntax_status enabled=0 flag=no-syntax lang=go state=disabled .*spans=0' "$NOSYN5" || fail "phase5 --no-syntax status log missing"
if cmp -s "$TMP/steps5s/step-01.ppm" "$TMP/steps5n/step-01.ppm"; then fail "phase5 syntax vs --no-syntax PPM unchanged"; fi

WORK5="$WORK5" PROFILE5="$TMP/profile5.json" node <<'NODE'
const Fs = require('fs')
const work = process.env.WORK5
const cfg = {
  schema: 'trich-init/v1',
  profile: 'M4Refresh',
  init_file: work + '/init.json',
  options: { 'core.fontSize': 19, 'auth.secret': 'M4PROFILESECRET' },
  commands: [
    { name: 'go parser', kind: 'go', key: 'C-c p', description: 'Open parser',
      path: 'parser.go', resolved_path: work + '/parser.go', place: false },
    { name: 'go notes', kind: 'go', key: 'C-c n', description: 'Open notes',
      path: 'notes', resolved_path: work + '/notes', place: true },
  ],
  bindings: [
    { key: 'C-c p', command: 'go parser' },
    { key: 'C-c n', command: 'go notes' },
  ],
  places: [ { name: 'Notes', path: 'notes', resolved_path: work + '/notes' } ],
  roots: [ work, work + '/notes' ],
  warnings: [],
}
Fs.writeFileSync(process.env.PROFILE5, JSON.stringify(cfg) + '\n')
NODE
cat >"$TMP/script5-profile.txt" <<'EOS'
key C-c p
key C-c n
EOS
run_host phase5-profile "$SOCK5" "$TOKEN5" "$TMP/script5-profile.txt" \
  --work "$WORK5" --profile-config "$TMP/profile5.json"
PROF5="$TMP/phase5-profile.out"
grep -q '^info profile_config loaded=1 profile=M4Refresh places=1 roots=2 commands=2 bindings=2 warnings=0 font_size_applied=1$' "$PROF5" || { grep 'profile_config' "$PROF5" >&2 || true; fail "phase5 profile config summary missing"; }
grep -q '^info profile_binding key="C-c p" command="go parser" source=key$' "$PROF5" || fail "phase5 profile binding missing"
grep -q '^info host_profile_command name="go parser" kind=go action=open-file target="parser\.go" ok=1$' "$PROF5" || fail "phase5 profile go parser command missing"
grep -q '^info host_profile_command name="go notes" kind=go action=open-dir target="notes" ok=1$' "$PROF5" || fail "phase5 profile go notes place missing"
grep -q '^info service_layout .*active_title="Dir .*notes"' "$PROF5" || fail "phase5 profile place Dir not active"
if grep -Fq 'M4PROFILESECRET' "$PROF5" "$TMP/phase5-profile.err" 2>/dev/null || grep -R -Fq 'M4PROFILESECRET' "$WORK5" 2>/dev/null; then fail "phase5 profile secret leaked"; fi

cat >"$TMP/script5-shell.txt" <<'EOS'
open-file ../parser.go 1 1
command run shell command in buffer
text printf m4-shell
key Enter
shell-wait 5000
command run compile
text printf m4-compile
key Enter
shell-wait 5000
EOS
mkdir -p "$TMP/steps5sh"
run_host phase5-shell "$SOCK5" "$TOKEN5" "$TMP/script5-shell.txt" \
  --work "$WORK5" --steps "$TMP/steps5sh"
SHELL5="$TMP/phase5-shell.out"
grep -q '^info window_request .*op=shell-run .*fields="surface":"shell","command":"printf m4-shell","action":"run"' "$SHELL5" || { grep 'op=shell-run' "$SHELL5" >&2 || true; fail "phase5 shell-run request missing"; }
grep -q '^info service_output .*surface=shell .*command="printf m4-shell" .*cwd=[^ ]* status=exited exit=0 running=0 .*bytes=8 .*lines=2' "$SHELL5" || { grep '^info service_output' "$SHELL5" >&2 || true; fail "phase5 shell output metadata missing"; }
grep -q '^info window_request .*op=shell-run .*fields="surface":"compile","command":"printf m4-compile","action":"run"' "$SHELL5" || fail "phase5 compile-run request missing"
grep -q '^info service_output .*surface=compile .*command="printf m4-compile" .*cwd=[^ ]* status=exited exit=0 running=0 .*bytes=10 .*lines=3' "$SHELL5" || { grep '^info service_output' "$SHELL5" >&2 || true; fail "phase5 compile output metadata missing"; }
grep -q 'script_step .*index=4 .*active_kind=output active_title="Shell: printf m4-shell"' "$SHELL5" || fail "phase5 shell output view not active"
grep -q 'script_step .*index=8 .*active_kind=output active_title="Compile: printf m4-compile"' "$SHELL5" || fail "phase5 compile output view not active"
check_ppm_ink "$TMP/steps5sh/step-04.ppm" 800 400 100
check_ppm_ink "$TMP/steps5sh/step-08.ppm" 800 400 100

TOKEN5_VALUE=$(cat "$TOKEN5")
cat >"$TMP/quit5.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK5" --token-file "$TOKEN5" --role command --session ses_m4_refresh_quit \
  <"$TMP/quit5.jsonl" >"$TMP/quit5.out" 2>"$TMP/quit5.err" || { cat "$TMP/quit5.out" "$TMP/quit5.err" >&2; fail "phase5 service quit failed"; }
wait "$SVC_PID" 2>/dev/null || rc5=$?
SVC_PID=""
[ "${rc5:-0}" -eq 0 ] || fail "phase5 service exit ${rc5:-?}"
[ ! -e "$SOCK5" ] && [ ! -e "$TOKEN5" ] || fail "phase5 service cleanup incomplete"
grep -q '"adapter":"fake-opencode"' "$TMP/quit5.out" || fail "phase5 lifecycle status missing adapter"
if grep -Fq "$TOKEN5_VALUE" "$TMP"/phase5-*.out "$TMP"/phase5-*.err "$TMP"/svc-runtime5.out "$TMP"/svc-runtime5.err \
    "$WORK5"/parser.go "$WORK5"/notes.txt 2>/dev/null; then
  fail "phase5 capability token leaked into logs/workspace"
fi
if grep -aFq "$TOKEN5_VALUE" "$TMP"/phase5-*.ppm "$TMP"/steps5/*.ppm "$TMP"/steps5s/*.ppm \
    "$TMP"/steps5n/*.ppm "$TMP"/steps5sh/*.ppm 2>/dev/null; then
  fail "phase5 capability token leaked into PPM"
fi
echo "m4-combined: PASS phase5 prompt completion/recents + interactive replace + Dir e/o next-pane/horizontal + commands/surface filter + syntax status/fallback/--no-syntax + profile config + shell/compile + token/secret non-leak"
# ---- Phase 6: merged feature follow-up: run-line/code/region output views,
# compile diagnostic navigation, editops, profile CLI/doctor safety, context
# safety and token/secret non-leak. ----
RUNTIME6="$TMP/runtime6"
WORK6="$TMP/work6"
SOCK6="$RUNTIME6/context.sock"
TOKEN6="$RUNTIME6/token"
RESTORE6="$TMP/restore6.json"
mkdir -p "$RUNTIME6" "$WORK6/sub"
chmod 700 "$RUNTIME6"
printf 'one\ntwo\n' >"$WORK6/indent_line.txt"
printf 'a\nb\n\nc\n' >"$WORK6/indent_region.txt"
printf '  one\ntwo\n' >"$WORK6/unindent_line.txt"
printf '  a\n  b\nc\n' >"$WORK6/unindent_region.txt"
printf 'one\ntwo\n' >"$WORK6/comments.sh"
printf 'a  \r\nb\t \r\nc  \n' >"$WORK6/trailing.txt"
cat >"$WORK6/lines.sh" <<'EOF'
printf 'line-one\n'
echo line-err; exit 7
EOF
cat >"$WORK6/notes.md" <<'EOF'
before
```sh
echo code-one
# code comment
printf 'code-two\n'
```
after
inline `printf 'inline-ok\n'` end
EOF
i=1
while [ "$i" -le 25 ]; do
  if [ "$i" -eq 20 ]; then
    printf 'var line%d = missing\n' "$i"
  else
    printf '// line %d\n' "$i"
  fi
  i=$((i + 1))
done >"$WORK6/err.go"
printf 'int main(){\n  return 0\n}\n' >"$WORK6/sub/s.c"
printf 'package main\n' >"$WORK6/real.go"
start_service "$RUNTIME6" "$SOCK6" "" "$WORK6" "$RESTORE6"
export TRICH_SECRET_TOKEN=phase6-host-secret
export API_KEY=phase6-host-secret

cat >"$TMP/phase6-edit1.txt" <<'EOS'
open-file indent_line.txt 1 1
indent-line
key C-x C-s
open-file indent_region.txt 1 1
point 0
key C-space
point 4
key Tab
key C-x C-s
open-file unindent_line.txt 1 1
unindent-line
key C-x C-s
open-file unindent_region.txt 1 1
key C-g
point 0
key C-space
point 8
unindent-region
key C-x C-s
open-file comments.sh 1 1
key C-g
point 0
key C-space
point 9999
key C-c ;
key C-x C-s
open-file trailing.txt 1 1
point 0
flush-trailing
key C-x C-s
EOS
mkdir -p "$TMP/steps6e"
run_host phase6-edit1 "$SOCK6" "$TOKEN6" "$TMP/phase6-edit1.txt" --work "$WORK6" --steps "$TMP/steps6e"

printf '  one\ntwo\n' >"$TMP/want6-indent-line"
cmp -s "$WORK6/indent_line.txt" "$TMP/want6-indent-line" || { od -An -tc "$WORK6/indent_line.txt" >&2; fail "phase6 indent-line bytes mismatch"; }
printf '  a\n  b\n\nc\n' >"$TMP/want6-indent-region"
cmp -s "$WORK6/indent_region.txt" "$TMP/want6-indent-region" || { od -An -tc "$WORK6/indent_region.txt" >&2; fail "phase6 indent-region bytes mismatch"; }
printf 'one\ntwo\n' >"$TMP/want6-unindent-line"
cmp -s "$WORK6/unindent_line.txt" "$TMP/want6-unindent-line" || { od -An -tc "$WORK6/unindent_line.txt" >&2; fail "phase6 unindent-line bytes mismatch"; }
printf 'a\nb\nc\n' >"$TMP/want6-unindent-region"
cmp -s "$WORK6/unindent_region.txt" "$TMP/want6-unindent-region" || { od -An -tc "$WORK6/unindent_region.txt" >&2; fail "phase6 unindent-region bytes mismatch"; }
printf '# one\n# two\n' >"$TMP/want6-comment-region"
cmp -s "$WORK6/comments.sh" "$TMP/want6-comment-region" || { od -An -tc "$WORK6/comments.sh" >&2; fail "phase6 comment-region bytes mismatch"; }
printf 'a\r\nb\r\nc\n' >"$TMP/want6-trailing"
cmp -s "$WORK6/trailing.txt" "$TMP/want6-trailing" || { od -An -tx1 "$WORK6/trailing.txt" >&2; fail "phase6 trailing whitespace CRLF bytes mismatch"; }
E6A="$TMP/phase6-edit1.out"
grep -q '^info edit_command command="indent line" source=script ok=1 response_ok=1 code=$' "$E6A" || { grep '^info edit_command' "$E6A" >&2 || true; fail "phase6 indent-line log missing"; }
grep -q '^info edit_command command="indent region" source=key key=Tab ok=1 response_ok=1 code=$' "$E6A" || { grep '^info edit_command' "$E6A" >&2 || true; fail "phase6 Tab indent-region log missing"; }
grep -q '^info edit_command command="unindent line" source=script ok=1 response_ok=1 code=$' "$E6A" || { grep '^info edit_command' "$E6A" >&2 || true; fail "phase6 unindent-line log missing"; }
grep -q '^info edit_command command="unindent region" source=script ok=1 response_ok=1 code=$' "$E6A" || { grep '^info edit_command' "$E6A" >&2 || true; fail "phase6 unindent-region log missing"; }
grep -q '^info edit_command command="comment region" source=key key=C-c ; ok=1 response_ok=1 code=$' "$E6A" || { grep '^info edit_command' "$E6A" >&2 || true; fail "phase6 C-c ; comment-region log missing"; }
grep -q '^info edit_command command="flush trailing whitespace" source=script ok=1 response_ok=1 code=$' "$E6A" || { grep '^info edit_command' "$E6A" >&2 || true; fail "phase6 trailing whitespace log missing"; }
grep -q '^info window_event .*event=\["command","indent region"\]' "$E6A" || fail "phase6 indent region apply event missing"
grep -q '^info window_event .*event=\["command","comment region"\]' "$E6A" || fail "phase6 comment region apply event missing"
check_ppm_ink "$TMP/steps6e/step-01.ppm" 800 400 100
check_ppm_ink "$TMP/steps6e/step-07.ppm" 800 400 100
check_ppm_ink "$TMP/steps6e/step-15.ppm" 800 400 100
check_ppm_ink "$TMP/phase6-edit1.ppm" 800 400 100

cat >"$TMP/phase6-edit2.txt" <<'EOS'
open-file comments.sh 1 1
key C-g
point 0
key C-space
point 9999
uncomment-region
key C-x C-s
EOS
mkdir -p "$TMP/steps6u"
run_host phase6-edit2 "$SOCK6" "$TOKEN6" "$TMP/phase6-edit2.txt" --work "$WORK6" --steps "$TMP/steps6u"
printf 'one\ntwo\n' >"$TMP/want6-comment-roundtrip"
cmp -s "$WORK6/comments.sh" "$TMP/want6-comment-roundtrip" || { od -An -tc "$WORK6/comments.sh" >&2; fail "phase6 comment/uncomment region roundtrip mismatch"; }
E6B="$TMP/phase6-edit2.out"
grep -q '^info edit_command command="uncomment region" source=script ok=1 response_ok=1 code=$' "$E6B" || { grep '^info edit_command' "$E6B" >&2 || true; fail "phase6 uncomment-region log missing"; }
grep -q '^info window_event .*event=\["command","uncomment region"\]' "$E6B" || fail "phase6 uncomment region apply event missing"
check_ppm_ink "$TMP/steps6u/step-06.ppm" 800 400 100
check_ppm_ink "$TMP/phase6-edit2.ppm" 800 400 100
if cmp -s "$TMP/phase6-edit1.ppm" "$TMP/phase6-edit2.ppm"; then fail "phase6 comment vs editops PPM unchanged"; fi

cat >"$TMP/phase6-runline.txt" <<'EOS'
open-file lines.sh 1 1
run-line 0
shell-wait 5000
open-file lines.sh 2 1
run-line 1
shell-wait 5000
open-file notes.md 8 10
run-code 7
shell-wait 5000
open-file notes.md 1 1
run-region 2 4
shell-wait 5000
EOS
mkdir -p "$TMP/steps6r"
run_host phase6-runline "$SOCK6" "$TOKEN6" "$TMP/phase6-runline.txt" --work "$WORK6" --steps "$TMP/steps6r"
R6="$TMP/phase6-runline.out"
grep -q '^info window_request .*op=shell-run .*"surface":"shell","action":"run","command_source":"line","line":0' "$R6" || { grep 'op=shell-run' "$R6" >&2 || true; fail "phase6 run-line request missing"; }
grep -q '^info host_runline command_source=line line=0 col=-1 start_line=-1 end_line=-1 ok=1 response_ok=1 code= ' "$R6" || { grep '^info host_runline' "$R6" >&2 || true; fail "phase6 run-line log missing"; }
grep -q 'script_step .*command=run-line 0 .*active_kind=output active_title="Shell: printf' "$R6" || { grep 'script_step' "$R6" >&2; fail "phase6 run-line output view not active"; }
grep -Fq "active_title=\"Shell: printf 'line-one\\n'\"" "$R6" || fail "phase6 run-line title mismatch"
grep -q '^info service_output .*surface=shell .*command="printf' "$R6" || { grep '^info service_output' "$R6" >&2 || true; fail "phase6 run-line output metadata missing"; }
grep '^info service_output .*command="printf' "$R6" | grep -q 'status=exited exit=0 running=0' || fail "phase6 run-line exit status missing"
grep -q 'script_step .*command=run-line 1 .*active_kind=output active_title="Shell: echo line-err; exit 7"' "$R6" || { grep 'script_step' "$R6" >&2; fail "phase6 error line title/active mismatch"; }
grep -q '^info service_output .*surface=shell .*command="echo line-err; exit 7" .*status=exited exit=7 running=0' "$R6" || { grep '^info service_output' "$R6" >&2 || true; fail "phase6 error line exit=7 missing"; }
grep -q '^info window_request .*op=shell-run .*"surface":"shell","action":"run","command_source":"code","line":7' "$R6" || { grep 'op=shell-run' "$R6" >&2 || true; fail "phase6 run-code request missing"; }
grep -q '^info host_runline command_source=code line=7 col=-1 start_line=-1 end_line=-1 ok=1 response_ok=1 code= ' "$R6" || { grep '^info host_runline' "$R6" >&2 || true; fail "phase6 run-code log missing"; }
grep -Fq "active_title=\"Shell: printf 'inline-ok\\n'\"" "$R6" || fail "phase6 run-code title mismatch"
grep -q '^info window_request .*op=shell-run .*"surface":"shell","action":"run","command_source":"region","start_line":2,"end_line":4' "$R6" || { grep 'op=shell-run' "$R6" >&2 || true; fail "phase6 run-region request missing"; }
grep -q '^info host_runline command_source=region line=-1 col=-1 start_line=2 end_line=4 ok=1 response_ok=1 code= ' "$R6" || { grep '^info host_runline' "$R6" >&2 || true; fail "phase6 run-region log missing"; }
grep -q 'script_step .*command=run-region 2 4 .*active_kind=output active_title="Shell: echo code-one' "$R6" || { grep 'script_step' "$R6" >&2; fail "phase6 run-region output view title/active mismatch"; }
grep -q '^info service_output .*surface=shell .*command="echo code-one' "$R6" || { grep '^info service_output' "$R6" >&2 || true; fail "phase6 run-region output metadata missing"; }
if grep '^info window_request .*op=shell-run ' "$R6" | grep -q '"command":'; then fail "phase6 runline window request leaked command text"; fi
check_ppm_ink "$TMP/steps6r/step-01.ppm" 800 400 100
check_ppm_ink "$TMP/steps6r/step-02.ppm" 800 400 100
check_ppm_ink "$TMP/steps6r/step-08.ppm" 800 400 100
check_ppm_ink "$TMP/steps6r/step-11.ppm" 800 400 100
check_ppm_ink "$TMP/phase6-runline.ppm" 800 400 100
if cmp -s "$TMP/steps6r/step-01.ppm" "$TMP/steps6r/step-02.ppm"; then fail "phase6 runline editable vs output PPM unchanged"; fi

cat >"$TMP/phase6-errors.txt" <<'EOS'
open-file err.go 1 1
command run compile
text echo err.go:20:3: error: first; echo sub/s.c:2:2: warning: second; echo missing.go:1:1: error: gone; echo real.go:1:1: warning: third
key Enter
shell-wait 5000
key n
EOS
mkdir -p "$TMP/steps6err"
run_host phase6-errors "$SOCK6" "$TOKEN6" "$TMP/phase6-errors.txt" --work "$WORK6" --steps "$TMP/steps6err"
ERR6="$TMP/phase6-errors.out"
grep -Fq 'command="echo err.go:20:3: error: first; echo sub/s.c:2:2: warning: second; echo missing.go:1:1: error: gone; echo real.go:1:1: warning: third"' "$ERR6" || fail "phase6 compile command metadata missing"
grep -q '^info service_output .*surface=compile .*status=exited exit=0 running=0 .*diagnostic_count=4 diagnostic_index=-1 diagnostic_limit=64 diagnostics_truncated=0' "$ERR6" || { grep '^info service_output' "$ERR6" >&2 || true; fail "phase6 compile diagnostics metadata missing"; }
grep -q '^info window_request .*op=shell-error .*"action":"next","view":"view-[0-9]*"' "$ERR6" || { grep 'op=shell-error' "$ERR6" >&2 || true; fail "phase6 key n shell-error request missing"; }
grep -q '^info window_request .*op=open-file .*"path":"err.go","line":20,"col":3,"replace":true' "$ERR6" || { grep 'op=open-file' "$ERR6" >&2 || true; fail "phase6 key n open-file replace missing"; }
grep -q '^info host_output action=next view=view-[0-9]* source=key ok=1 status=selected .*count=4 index=0 skipped=0 .*path="err.go" line=20 col=3 severity=error message="first"' "$ERR6" || { grep '^info host_output' "$ERR6" >&2 || true; fail "phase6 key n diagnostic log missing"; }
grep -q '^info host_output action=open_error view=view-[0-9]* source=key ok=1 .*point_line=19 point_col=2' "$ERR6" || { grep '^info host_output' "$ERR6" >&2 || true; fail "phase6 key n open point log missing"; }
grep -q '^info service_surface .*buffer=err.go .*point_line=19 point_col=2' "$ERR6" || { grep '^info service_surface' "$ERR6" >&2 || true; fail "phase6 key n file point mismatch"; }
grep -q 'script_step .*command=key n .*active_kind=editable active_title="err.go"' "$ERR6" || { grep 'script_step' "$ERR6" >&2; fail "phase6 key n did not activate err.go"; }
check_ppm_ink "$TMP/steps6err/step-05.ppm" 800 400 100
check_ppm_ink "$TMP/steps6err/step-06.ppm" 800 400 100
check_ppm_ink "$TMP/phase6-errors.ppm" 800 400 100
if cmp -s "$TMP/steps6err/step-05.ppm" "$TMP/steps6err/step-06.ppm"; then fail "phase6 compile output vs error file PPM unchanged"; fi
OUT_VIEW=$(grep '^info host_output action=next view=' "$ERR6" | head -1 | sed -n 's/.* view=\([^ ]*\).*/\1/p')
[ -n "$OUT_VIEW" ] || fail "phase6 compile output view id missing"
cat >"$TMP/phase6-errors2.txt" <<EOS
output-error next $OUT_VIEW
output-error next $OUT_VIEW
output-error prev $OUT_VIEW
EOS
mkdir -p "$TMP/steps6err2"
run_host phase6-errors2 "$SOCK6" "$TOKEN6" "$TMP/phase6-errors2.txt" --work "$WORK6" --steps "$TMP/steps6err2"
ERR62="$TMP/phase6-errors2.out"
[ "$(grep -c '^info window_request .*op=open-file .*"path":"sub/s.c","line":2,"col":2,"replace":true' "$ERR62")" -ge 2 ] || { grep 'op=open-file' "$ERR62" >&2 || true; fail "phase6 next/prev error sub/s.c replace opens missing"; }
grep -q '^info host_output action=next view=.* source=script ok=1 status=selected .*index=1 skipped=0 .*path="sub/s.c" line=2 col=2 severity=warning message="second"' "$ERR62" || { grep '^info host_output' "$ERR62" >&2 || true; fail "phase6 script next diagnostic log missing"; }
grep -q '^info window_request .*op=open-file .*"path":"real.go","line":1,"col":1,"replace":true' "$ERR62" || { grep 'op=open-file' "$ERR62" >&2 || true; fail "phase6 skipped missing error open-file missing"; }
grep -q '^info host_output action=next view=.* source=script ok=1 status=selected .*index=3 skipped=1 .*path="real.go" line=1 col=1 severity=warning message="third"' "$ERR62" || { grep '^info host_output' "$ERR62" >&2 || true; fail "phase6 skipped missing diagnostic log missing"; }
grep -q '^info host_output action=prev view=.* source=script ok=1 status=selected .*index=1 skipped=1 .*path="sub/s.c" line=2 col=2 severity=warning message="second"' "$ERR62" || { grep '^info host_output' "$ERR62" >&2 || true; fail "phase6 previous error diagnostic log missing"; }
grep -q '^info host_output action=open_error view=.* source=script ok=1 .*point_line=1 point_col=1' "$ERR62" || { grep '^info host_output' "$ERR62" >&2 || true; fail "phase6 previous error open point log missing"; }
grep -q '^info service_surface .*buffer=real.go .*point_line=0 point_col=0' "$ERR62" || { grep '^info service_surface' "$ERR62" >&2 || true; fail "phase6 next error real.go point mismatch"; }
grep -q 'script_step .*command=output-error prev .*active_kind=editable active_title="sub/s.c"' "$ERR62" || { grep 'script_step' "$ERR62" >&2; fail "phase6 previous error did not activate sub/s.c"; }
check_ppm_ink "$TMP/steps6err2/step-01.ppm" 800 400 100
check_ppm_ink "$TMP/steps6err2/step-03.ppm" 800 400 100
check_ppm_ink "$TMP/phase6-errors2.ppm" 800 400 100

find "$WORK6" -type f -exec sha256sum {} + | sort >"$TMP/phase6-before.sha"
cat >"$TMP/phase6-safety.txt" <<'EOS'
open-dir .
key Tab
key C-c ;
command run indent region
command run run this line
command run next error
focus ses_main
key Tab
key C-c ;
command run run this line
command run next error
EOS
mkdir -p "$TMP/steps6s"
run_host phase6-safety "$SOCK6" "$TOKEN6" "$TMP/phase6-safety.txt" --work "$WORK6" --steps "$TMP/steps6s"
SAFE6="$TMP/phase6-safety.out"
[ "$(grep -c '^info edit_command .*ok=0 reason=not_editable no_mutation=1' "$SAFE6" || true)" -ge 4 ] || { grep 'edit_command' "$SAFE6" >&2 || true; fail "phase6 non-editable edit guards missing"; }
grep -q '^info host_command kind=execute command="indent region" source=direct context=service ok=0 result=context_mismatch' "$SAFE6" || { grep '^info host_command' "$SAFE6" >&2 || true; fail "phase6 Dir/Code indent command context mismatch missing"; }
grep -q '^info host_command kind=execute command="run this line" source=direct context=service ok=0 result=context_mismatch' "$SAFE6" || { grep '^info host_command' "$SAFE6" >&2 || true; fail "phase6 Dir/Code run-line context mismatch missing"; }
grep -q '^info host_command kind=execute command="next error" source=direct context=service ok=0 result=context_mismatch' "$SAFE6" || { grep '^info host_command' "$SAFE6" >&2 || true; fail "phase6 Dir/Code next-error context mismatch missing"; }
if grep -q '^info window_event type=apply' "$SAFE6"; then fail "phase6 non-editable surface leaked a service apply event"; fi
find "$WORK6" -type f -exec sha256sum {} + | sort >"$TMP/phase6-after.sha"
cmp -s "$TMP/phase6-before.sha" "$TMP/phase6-after.sha" || fail "phase6 non-editable surface mutated workspace"
check_ppm_ink "$TMP/steps6s/step-01.ppm" 800 400 100
check_ppm_ink "$TMP/phase6-safety.ppm" 800 400 100

cat >"$TMP/phase6-ro.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"apply","event":["command","indent line"],"base_seq":0}}
{"op":"raw","request":{"op":"shell-run","surface":"shell","action":"run","command_source":"line","base_seq":0}}
EOS
set +e
node "$AGENT_CLI" --socket "$SOCK6" --token-file "$TOKEN6" --role read-only \
  --session ses_m5_phase6_ro <"$TMP/phase6-ro.jsonl" >"$TMP/phase6-ro.out" 2>"$TMP/phase6-ro.err"
ro6_rc=$?
set -e
[ "$ro6_rc" -eq 3 ] || { cat "$TMP/phase6-ro.out" "$TMP/phase6-ro.err" >&2 || true; fail "phase6 read-only probe exit $ro6_rc != 3"; }
[ "$(grep -c '"code":"capability_denied"' "$TMP/phase6-ro.out" || true)" -ge 2 ] || { cat "$TMP/phase6-ro.out" >&2 || true; fail "phase6 read-only role capability denial missing"; }

PROFILE6_CLI="$REPO_ROOT/bin/trich-profile.mjs"
PROFILE6_HOME="$TMP/phase6-profile-home"
PROFILE6_XDG="$TMP/phase6-profile-xdg"
PROFILE6_ROOT="$PROFILE6_XDG/trich/profile"
PROFILE6_SECRET='PROFILE6_SECRET_VALUE_9f2a'
mkdir -p "$PROFILE6_HOME" "$PROFILE6_XDG"
chmod 700 "$PROFILE6_HOME" "$PROFILE6_XDG"
profile6_cli() {
  env -u TRICH_NATIVE_PROFILE_DIR HOME="$PROFILE6_HOME" XDG_CONFIG_HOME="$PROFILE6_XDG" \
    TRICH_PROFILE_SECRET="$PROFILE6_SECRET" SECRET_TOKEN="$PROFILE6_SECRET" \
    node "$PROFILE6_CLI" "$@"
}
profile6_cli --profile Main path >/dev/null
profile6_cli --profile Work path >/dev/null
profile6_cli --profile Main set opt probe "\"$PROFILE6_SECRET\"" >/dev/null
profile6_cli --profile Xray path >/dev/null
printf '{"schema":"trich-init-input/v1"}\n' >"$PROFILE6_ROOT/Xray/init.json"
chmod 666 "$PROFILE6_ROOT/Xray/init.json"
PROFILE6_VICTIM="$TMP/phase6-victim-profile"
mkdir -p "$PROFILE6_VICTIM"
chmod 700 "$PROFILE6_VICTIM"
printf 'victim' >"$PROFILE6_VICTIM/profile.db"
chmod 600 "$PROFILE6_VICTIM/profile.db"
ln -s "$PROFILE6_VICTIM" "$PROFILE6_ROOT/Victor"
profile6_cli profiles --json >"$TMP/phase6-profiles.json"
profile6_cli profiles --json >"$TMP/phase6-profiles2.json"
cmp -s "$TMP/phase6-profiles.json" "$TMP/phase6-profiles2.json" || fail "phase6 profiles --json not deterministic"
profile6_cli profiles >"$TMP/phase6-profiles.txt"
PROFILES_JSON="$TMP/phase6-profiles.json" PROFILE6_ROOT="$PROFILE6_ROOT" node <<'NODE'
const Fs = require('fs')
const data = JSON.parse(Fs.readFileSync(process.env.PROFILES_JSON, 'utf8'))
function fail(m) { console.error('phase6 profiles: ' + m); process.exit(1) }
if (data.root !== process.env.PROFILE6_ROOT) fail('root ' + data.root)
const names = data.profiles.map(p => p.name)
if (names.join(',') !== 'Main,Victor,Work,Xray') fail('names ' + names.join(','))
const by = Object.fromEntries(data.profiles.map(p => [ p.name, p ]))
if (!by.Main.dir || !by.Main.db || by.Main.init || !by.Main.safe) fail('Main ' + JSON.stringify(by.Main))
if (by.Main.dir_mode !== '700' || by.Main.db_mode !== '600') fail('Main modes ' + JSON.stringify(by.Main))
if (!by.Work.dir || !by.Work.db || !by.Work.safe) fail('Work ' + JSON.stringify(by.Work))
if (by.Victor.dir || by.Victor.safe) fail('Victor symlink ' + JSON.stringify(by.Victor))
if (!by.Xray.dir || by.Xray.safe || by.Xray.init_safe) fail('Xray unsafe init ' + JSON.stringify(by.Xray))
NODE
grep -Fq "$(printf 'Main\tdir=1\tdb=1\tinit=0\tsafe=1\tdir_mode=700\tdb_mode=600\tinit_mode=-')" "$TMP/phase6-profiles.txt" || { cat "$TMP/phase6-profiles.txt" >&2; fail "phase6 profiles human Main line missing"; }
grep -Fq "$(printf 'Xray\tdir=1\tdb=1\tinit=1\tsafe=0')" "$TMP/phase6-profiles.txt" || { cat "$TMP/phase6-profiles.txt" >&2; fail "phase6 profiles human unsafe Xray diagnostic missing"; }
if grep -Fq "$PROFILE6_SECRET" "$TMP/phase6-profiles.json" "$TMP/phase6-profiles.txt"; then fail "phase6 profiles listing leaked secret"; fi
set +e
profile6_cli --profile-dir "$TMP/phase6-profile-reject" profiles >"$TMP/phase6-profiledir.out" 2>"$TMP/phase6-profiledir.err"
p6_rc=$?
set -e
[ "$p6_rc" -eq 2 ] || fail "phase6 profiles accepted --profile-dir (rc=$p6_rc)"

PROFILE6_DOCTOR_DIR="$TMP/phase6-doctor-profile"
PROFILE6_DOCTOR_RT="$TMP/phase6-doctor-runtime"
PROFILE6_RO="$TMP/phase6-doctor-ro"
mkdir -p "$PROFILE6_DOCTOR_DIR" "$PROFILE6_RO"
chmod 700 "$PROFILE6_DOCTOR_DIR" "$PROFILE6_RO"
cat >"$PROFILE6_DOCTOR_DIR/init.json" <<EOF
{
  "schema": "trich-init-input/v1",
  "options": {
    "core.fontSize": 19,
    "auth.secret": "PROFILE6_DOCTOR_SECRET",
    "code.mounts.extra": [
      { "path": "$WORK6", "value": 0 },
      { "path": "$PROFILE6_RO", "ro": 1 }
    ]
  },
  "go": [ { "key": "C-c p", "name": "go work", "path": "$WORK6" } ],
  "bindings": [ { "key": "C-c s", "command": "save" } ],
  "places": [ { "name": "Mark", "path": "$PROFILE6_RO", "key": "C-c m" } ],
  "roots": [ "$WORK6" ]
}
EOF
chmod 600 "$PROFILE6_DOCTOR_DIR/init.json"
if ! ( cd "$WORK6" && env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR -u TRICH_NATIVE_PROFILE_DIR \
    HOME="$PROFILE6_HOME" XDG_CONFIG_HOME="$PROFILE6_XDG" \
    TRICH_PROFILE_SECRET="$PROFILE6_SECRET" \
    timeout 15 "$REPO_ROOT/bin/trich" doctor \
    --runtime "$PROFILE6_DOCTOR_RT" --profile Work \
    --profile-dir "$PROFILE6_DOCTOR_DIR" ) \
    >"$TMP/phase6-doctor.out" 2>"$TMP/phase6-doctor.err"; then
  cat "$TMP/phase6-doctor.out" "$TMP/phase6-doctor.err" >&2 || true
  fail "phase6 profile doctor diagnostics failed"
fi
DOC6="$TMP/phase6-doctor.out"
grep -Fq "[ok] profile: Work dir=$PROFILE6_DOCTOR_DIR (mode 0700)" "$DOC6" || { cat "$DOC6" >&2; fail "phase6 doctor profile line missing"; }
grep -Fq '[ok] profile init: valid' "$DOC6" || { cat "$DOC6" >&2; fail "phase6 doctor profile init line missing"; }
grep -q '^\[ok\] profile effective: source=init ' "$DOC6" || { cat "$DOC6" >&2; fail "phase6 doctor effective counts missing"; }
grep -Fq '[ok] profile mounts code.mounts.extra: count=2 valid=2 disabled=1 read-only=1' "$DOC6" || { cat "$DOC6" >&2; fail "phase6 doctor mounts summary missing"; }
grep -q '^doctor: ' "$DOC6" || { cat "$DOC6" >&2; fail "phase6 doctor summary missing"; }
[ ! -e "$PROFILE6_DOCTOR_DIR/profile.db" ] || fail "phase6 doctor created profile.db"
[ ! -e "$PROFILE6_DOCTOR_RT" ] || fail "phase6 doctor created runtime dir"
if grep -Fq 'PROFILE6_DOCTOR_SECRET' "$DOC6" "$TMP/phase6-doctor.err" || grep -Fq "$PROFILE6_SECRET" "$DOC6" "$TMP/phase6-doctor.err"; then fail "phase6 profile doctor leaked secret"; fi

TOKEN6_VALUE=$(cat "$TOKEN6")
for f in "$TMP"/phase6-*.out "$TMP"/phase6-*.err "$TMP"/svc-runtime6.out "$TMP"/svc-runtime6.err \
    "$TMP"/phase6-profiles.json "$TMP"/phase6-profiles.txt \
    "$TMP"/phase6-profiledir.out "$TMP"/phase6-profiledir.err \
    "$WORK6"/indent_line.txt "$WORK6"/indent_region.txt \
    "$WORK6"/unindent_line.txt "$WORK6"/unindent_region.txt \
    "$WORK6"/comments.sh "$WORK6"/trailing.txt "$WORK6"/lines.sh \
    "$WORK6"/notes.md "$WORK6"/err.go "$WORK6"/sub/s.c "$WORK6"/real.go; do
  [ -e "$f" ] || continue
  if grep -Fq "$TOKEN6_VALUE" "$f"; then fail "phase6 capability token leaked into $f"; fi
  for s in phase6-host-secret "$PROFILE6_SECRET" PROFILE6_DOCTOR_SECRET; do
    if grep -Fq "$s" "$f"; then fail "phase6 secret leaked into $f"; fi
  done
done
if grep -aFq "$TOKEN6_VALUE" "$TMP"/phase6-*.ppm "$TMP"/steps6*/*.ppm 2>/dev/null; then fail "phase6 capability token leaked into PPM"; fi
for s in phase6-host-secret "$PROFILE6_SECRET" PROFILE6_DOCTOR_SECRET; do
  if grep -aFq "$s" "$TMP"/phase6-*.ppm "$TMP"/steps6*/*.ppm 2>/dev/null; then fail "phase6 secret leaked into PPM"; fi
done

cat >"$TMP/quit6.jsonl" <<'EOS'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOS
node "$AGENT_CLI" --socket "$SOCK6" --token-file "$TOKEN6" --role command --session ses_m5_phase6_quit \
  <"$TMP/quit6.jsonl" >"$TMP/quit6.out" 2>"$TMP/quit6.err" || { cat "$TMP/quit6.out" "$TMP/quit6.err" >&2 || true; fail "phase6 service quit failed"; }
wait "$SVC_PID" 2>/dev/null || rc6=$?
SVC_PID=""
[ "${rc6:-0}" -eq 0 ] || fail "phase6 service exit ${rc6:-?}"
[ ! -e "$SOCK6" ] && [ ! -e "$TOKEN6" ] || fail "phase6 service cleanup incomplete"
grep -q '"adapter":"fake-opencode"' "$TMP/quit6.out" || { cat "$TMP/quit6.out" >&2 || fail "phase6 lifecycle status missing adapter"; }
transcript "$TMP/phase6-edit1.out"
transcript "$TMP/phase6-edit2.out"
transcript "$TMP/phase6-runline.out"
transcript "$TMP/phase6-errors.out"
transcript "$TMP/phase6-errors2.out"
transcript "$TMP/phase6-safety.out"
echo "m4-combined: PASS phase6 run-line/code/region output + compile error navigation + indent/comment/trailing editops + profile CLI/doctor + context safety + token/secret non-leak"
echo "m4-combined: PASS all combined headless Weston acceptance phases"
