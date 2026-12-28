#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 217. Code thinking mode survives restarts. Service restore persists each
# Code buffer's thinking mode (full/zen) and a fresh host attaching to a live
# service or to a restored service seeds its per-buffer cache from the service
# instead of pushing mid and clobbering saved modes.
C217_DIR="$TMP/code-thinking-restore"
C217_RT="$C217_DIR/runtime"
C217_WORK="$C217_DIR/work"
C217_SOCK="$C217_RT/context.sock"
C217_TOKEN="$C217_RT/token"
C217_STEPS="$C217_DIR/steps"
C217_RESTORE="$C217_DIR/restore.json"
C217_FIXTURE="$C217_DIR/thinking.events.jsonl"
mkdir -p "$C217_RT" "$C217_WORK" "$C217_STEPS"
chmod 700 "$C217_RT"
printf 'package parser\n' >"$C217_WORK/parser.go"
cat >"$C217_FIXTURE" <<'FIX'
{"type":"server.connected","data":{}}
{"type":"session.created","data":{"sessionID":"ses_a","title":"Agent A","agent":"build"}}
{"type":"session.created","data":{"sessionID":"ses_b","title":"Agent B","agent":"build"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_a"}}
{"type":"session.execution.succeeded","data":{"sessionID":"ses_b"}}
FIX

start_service() {
  "$GO_WRAPPER" --service socket --runtime-dir "$C217_RT" --work "$C217_WORK" \
    --context-id ctx-host-code-thinking-restore --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$C217_FIXTURE" \
    --opencode-reattach-delay 100 --opencode-reattach-timeout 2000 \
    --restore-file "$C217_RESTORE" >"$C217_DIR/$1.out" 2>"$C217_DIR/$1.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$C217_SOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 217 service exited early ($1)" >&2
      cat "$C217_DIR/$1.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$C217_SOCK" ] || {
    echo "test: 217 service socket missing ($1)" >&2
    cat "$C217_DIR/$1.err" >&2 || true
    exit 1
  }
}

query_status() {
  cat >"$C217_DIR/status.jsonl" <<'STATUS'
{"op":"hello"}
{"op":"raw","request":{"op":"code-config","action":"status","session":"ses_a"}}
{"op":"raw","request":{"op":"code-config","action":"status","session":"ses_b"}}
STATUS
  node "$AGENT_CLI" --socket "$C217_SOCK" --token-file "$C217_TOKEN" --role edit \
    --source agent --actor ct-status --session ses_ct_status \
    <"$C217_DIR/status.jsonl" >"$C217_DIR/$1.out" 2>"$C217_DIR/$1.err" || {
    echo "test: 217 status query failed ($1)" >&2
    cat "$C217_DIR/$1.out" "$C217_DIR/$1.err" >&2 || true
    exit 1
  }
  C217_DIR="$C217_DIR" node - "$1" <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.C217_DIR
const tag = process.argv[2]
const lines = fs.readFileSync(path.join(dir, tag + '.out'), 'utf8').split('\n')
  .filter(Boolean).map(l => { try { return JSON.parse(l) } catch { return null } })
  .filter(Boolean)
function modeFor(wantKey) {
  const found = lines.filter(o => JSON.stringify(o).includes('"thinking"') &&
                                  JSON.stringify(o).includes('"session_id":"ses_' + wantKey + '"'))
  if (found.length !== 1) {
    console.error('test: 217 status for ses_' + wantKey + ' not unique: ' + JSON.stringify(found))
    process.exit(1)
  }
  const m = JSON.stringify(found[0]).match(/"thinking":"(mid|full|zen)"/)
  if (!m) {
    console.error('test: 217 status missing thinking for ses_' + wantKey + ': ' + JSON.stringify(found[0]))
    process.exit(1)
  }
  return m[1]
}
const wantA = process.env.C217_WANT_A || 'full'
const wantB = process.env.C217_WANT_B || 'zen'
const a = modeFor('a')
const b = modeFor('b')
if (a !== wantA || b !== wantB) {
  console.error('test: 217 ' + tag + ' thinking mismatch: ses_a=' + a +
                ' (want ' + wantA + ') ses_b=' + b + ' (want ' + wantB + ')')
  process.exit(1)
}
NODE
}

run_host() {
  tag=$1
  script=$2
  set +e
  HOME="$C217_WORK" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 35 "$BIN" --socket "$C217_SOCK" --token-file "$C217_TOKEN" \
    --host-token-file "$C217_RT/host-token" --role edit --work "$C217_WORK" \
    --exit-after-ms 1200 --script "$script" \
    --ppm-step-dir "$C217_STEPS" --ppm "$C217_DIR/$tag.ppm" \
    --width 800 --height 400 --no-syntax \
    >"$C217_DIR/$tag.out" 2>"$C217_DIR/$tag.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 217 host $tag exited $rc" >&2
    cat "$C217_DIR/$tag.out" "$C217_DIR/$tag.err" >&2 || true
    exit 1
  fi
  require_stage "$C217_DIR/$tag.err" event_loop
  if grep -q 'response_ok=0' "$C217_DIR/$tag.out" "$C217_DIR/$tag.err"; then
    echo "test: 217 host $tag rejected an action" >&2
    grep 'response_ok=0' "$C217_DIR/$tag.out" "$C217_DIR/$tag.err" >&2 || true
    exit 1
  fi
}

start_service svc1
C217_TOKEN_VALUE=$(cat "$C217_TOKEN")
cat >"$C217_DIR/script1.txt" <<'SCRIPT'
focus ses_a
key t
focus ses_b
key t
key t
focus ses_a
SCRIPT
run_host hostA "$C217_DIR/script1.txt"
if grep -Fq "$C217_TOKEN_VALUE" "$C217_DIR/hostA.out" "$C217_DIR/hostA.err" \
    "$C217_DIR/svc1.out" "$C217_DIR/svc1.err"; then
  echo "test: 217 capability token leaked" >&2
  exit 1
fi
# Host-only restart: a fresh host attaches to the same live service. It must
# seed its per-buffer thinking cache from service view state and never send a
# mid/full/zen sync clobber for the saved buffers.
cat >"$C217_DIR/script2.txt" <<'SCRIPT'
focus ses_a
focus ses_b
focus ses_a
SCRIPT
run_host hostB "$C217_DIR/script2.txt"
if grep -Eq 'op=code-config .*"action":"thinking"' "$C217_DIR/hostB.out"; then
  echo "test: 217 fresh host clobbered live service thinking mode" >&2
  grep -E 'op=code-config .*"action":"thinking"' "$C217_DIR/hostB.out" >&2 || true
  exit 1
fi
query_status status_live

cat >"$C217_DIR/save.jsonl" <<'SAVE'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
SAVE
node "$AGENT_CLI" --socket "$C217_SOCK" --token-file "$C217_TOKEN" --role command \
  --session ses_ct_save <"$C217_DIR/save.jsonl" \
  >"$C217_DIR/save.out" 2>"$C217_DIR/save.err" || true
set +e
wait "$SVC_PID"
set -e
SVC_PID=""
[ -s "$C217_RESTORE" ] || {
  echo "test: 217 restore file missing" >&2
  cat "$C217_DIR/save.out" "$C217_DIR/save.err" >&2 || true
  exit 1
}
C217_RESTORE="$C217_RESTORE" node <<'NODE'
const fs = require('fs')
const doc = JSON.parse(fs.readFileSync(process.env.C217_RESTORE, 'utf8'))
const got = {}
for (const v of doc.views || []) {
  if (v.external) got[v.external.session_id] = v.external.thinking
}
if (got.ses_a !== 'full' || got.ses_b !== 'zen') {
  console.error('test: 217 restore file thinking mismatch: ' + JSON.stringify(got))
  process.exit(1)
}
NODE

# Full restart: service restores the per-buffer modes; status before and after
# a fresh host attaches keeps them, and the host sends no thinking clobber.
start_service svc2
C217_TOKEN_VALUE=$(cat "$C217_TOKEN")
query_status status_restored
sleep 0.3
run_host hostC "$C217_DIR/script2.txt"
if grep -Eq 'op=code-config .*"action":"thinking"' "$C217_DIR/hostC.out"; then
  echo "test: 217 host clobbered restored service thinking mode" >&2
  grep -E 'op=code-config .*"action":"thinking"' "$C217_DIR/hostC.out" >&2 || true
  exit 1
fi
if grep -Fq "$C217_TOKEN_VALUE" "$C217_DIR/hostC.out" "$C217_DIR/hostC.err" \
    "$C217_DIR/svc2.out" "$C217_DIR/svc2.err"; then
  echo "test: 217 capability token leaked after restart" >&2
  exit 1
fi
query_status status_after_host

cat >"$C217_DIR/quit.jsonl" <<'QUIT'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT
node "$AGENT_CLI" --socket "$C217_SOCK" --token-file "$C217_TOKEN" --role command \
  --session ses_ct_quit <"$C217_DIR/quit.jsonl" \
  >"$C217_DIR/quit.out" 2>"$C217_DIR/quit.err" || true
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS Code thinking survives host and service restarts"
