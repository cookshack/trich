#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 231. Profile binding surface scope: an optional surfaces[] list restricts a
# binding to named host surfaces (here processes q -> quit); prompts/overlays/
# editable buffers keep local keys, unscoped profile bindings stay global, and
# host quit leaves the context service alive for reattach.
SB_DIR="$TMP/profile-scoped-bindings"
SB_RUNTIME="$SB_DIR/runtime"
SB_WORK="$SB_DIR/work"
SB_SOCK="$SB_RUNTIME/context.sock"
SB_TOKEN="$SB_RUNTIME/token"
SB_HOSTTOKEN="$SB_RUNTIME/host-token"
SB_PROFILE="$SB_DIR/profile.json"
SB_PROC="$SB_DIR/procroot"
SB_SECRET="SCOPED_BINDING_SECRET_7d21"
mkdir -p "$SB_RUNTIME" "$SB_WORK"
chmod 700 "$SB_RUNTIME"
node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$SB_PROC" 8
printf 'note\n' >"$SB_WORK/note.txt"
cat >"$SB_PROFILE" <<'PEOF'
{"schema":"trich-init/v1","profile":"Monitor","options":{},"commands":[],"bindings":[{"key":"q","command":"quit","surfaces":["processes"]},{"key":"C-c t","command":"toggle theme"}],"places":[],"roots":[],"warnings":[]}
PEOF
chmod 600 "$SB_PROFILE"

"$GO_WRAPPER" --service socket --runtime-dir "$SB_RUNTIME" \
  --work "$SB_WORK" --context-id ctx-host-scoped-bindings --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --proc-root "$SB_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$SB_DIR/svc.out" 2>"$SB_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SB_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: scoped bindings service exited early" >&2
    cat "$SB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SB_SOCK" ] || {
  echo "test: scoped bindings context socket missing" >&2
  cat "$SB_DIR/svc.err" >&2 || true
  exit 1
}
[ -f "$SB_HOSTTOKEN" ] || {
  echo "test: scoped bindings host-token missing" >&2
  cat "$SB_DIR/svc.err" >&2 || true
  exit 1
}
SB_TOKEN_VALUE=$(cat "$SB_TOKEN")
SB_HOSTTOKEN_VALUE=$(cat "$SB_HOSTTOKEN")

run_sb_host() {
  name=$1
  script=$2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$SB_SOCK" --token-file "$SB_TOKEN" \
    --host-token-file "$SB_HOSTTOKEN" --role edit --work "$SB_WORK" \
    --profile-config "$SB_PROFILE" --exit-after-ready --windowed-view \
    --width 800 --height 400 --script "$script" \
    >"$SB_DIR/$name.out" 2>"$SB_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: scoped bindings host $name exited $rc" >&2
    cat "$SB_DIR/$name.out" "$SB_DIR/$name.err" >&2 || true
    tail -30 "$SB_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$SB_DIR/$name.err" || {
    echo "test: scoped bindings host $name missing ready stage" >&2
    cat "$SB_DIR/$name.err" >&2 || true
    exit 1
  }
}

# Processes primary surface: describe-key / describe-bindings resolve scoped q
# to quit, and q quits the host (service stays alive for the next scenario).
cat >"$SB_DIR/actions.txt" <<'XEOF'
command run top
top-tick
describe-key open
describe-key key q
describe-key close
command run describe bindings
describe-bindings status
describe-bindings close
key q
XEOF
run_sb_host actions "$SB_DIR/actions.txt"

# Live rawkey path uses a real key event for q on processes.
cat >"$SB_DIR/rawkey.txt" <<'XEOF'
command run top
top-tick
rawkey 16 down
rawkey 16 up
XEOF
run_sb_host rawkey "$SB_DIR/rawkey.txt"

# Overlay/prompt/editable precedence: detail overlay q closes the overlay, the
# filter prompt types q, unscoped C-c t still cancels a prompt and toggles the
# theme, and editable text inserts q without quitting.
cat >"$SB_DIR/nonquit.txt" <<'XEOF'
command run top
top-tick
top-detail
key q
command run top filter
text q
key C-c t
open-file note.txt 1 1
text q
key C-x C-s
XEOF
run_sb_host nonquit "$SB_DIR/nonquit.txt"

kill -0 "$SVC_PID" 2>/dev/null || {
  echo "test: scoped bindings service died after host quit" >&2
  exit 1
}
[ -S "$SB_SOCK" ] && [ -f "$SB_TOKEN" ] || {
  echo "test: scoped bindings service socket/token missing after host quit" >&2
  exit 1
}

SB_DIR="$SB_DIR" SB_TOKEN_VALUE="$SB_TOKEN_VALUE" \
SB_HOSTTOKEN_VALUE="$SB_HOSTTOKEN_VALUE" SB_SECRET="$SB_SECRET" node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.SB_DIR
function fail(m) { console.error('test: scoped bindings ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
const actions = Fs.readFileSync(Path.join(dir, 'actions.out'), 'utf8')
const rawkey = Fs.readFileSync(Path.join(dir, 'rawkey.out'), 'utf8')
const nonquit = Fs.readFileSync(Path.join(dir, 'nonquit.out'), 'utf8')
const actionsLines = actions.split('\n')
const rawkeyLines = rawkey.split('\n')

check(/^info describe_key key="q" command="quit" desc="Quit editor" context="service" mode=processes found=1$/m.test(actions),
  'describe-key q did not resolve scoped quit on processes')
check(/^info describe_bindings_status active=1 pane=\S+ surface=processes buffer="top" /m.test(actions),
  'describe bindings target processes missing')
check(actionsLines.some(l => /^info describe_bindings_line /.test(l) &&
  /text="\s*q\s+quit\s+Quit editor/.test(l)),
  'describe bindings did not list scoped q -> quit')
{
  const modeIdx = actionsLines.findIndex(l => /^info describe_bindings_line /.test(l) &&
    /text="Mode"/.test(l))
  const qIdx = actionsLines.findIndex(l => /^info describe_bindings_line /.test(l) &&
    /text="\s*q\s+quit\s+Quit editor/.test(l))
  const globalIdx = actionsLines.findIndex(l => /^info describe_bindings_line /.test(l) &&
    /text="Global"/.test(l))
  check(modeIdx >= 0, 'describe bindings Mode section missing')
  check(qIdx > modeIdx, 'scoped profile q -> quit outside Mode section')
  check(globalIdx < 0 || qIdx < globalIdx, 'scoped profile q -> quit after Global section')
  check(!actionsLines.some(l => /^info describe_bindings_line /.test(l) &&
    /text="Profile"/.test(l)), 'describe bindings Profile section still present')
  check(!actionsLines.some(l => /^info describe_bindings_line /.test(l) &&
    /text="q +bury /.test(l)),
    'mode q -> bury not overridden by scoped profile binding')
}
check(actionsLines.some(l => /^info profile_binding key="q" command="quit" source=key$/.test(l)),
  'actions q profile binding quit missing')
check(actionsLines.some(l => /^info host_command kind=execute command="quit" source=key context=service ok=1 result=ok /.test(l)),
  'actions q quit command missing')
check(actionsLines.some(l => /^info host_exit reason=key$/.test(l)),
  'actions q host exit missing')
check(!actionsLines.some(l => /^info host_bury /.test(l)),
  'actions scoped q unexpectedly ran bury')
check(!actionsLines.some(l => /command="quit app"/.test(l)),
  'actions scoped q unexpectedly requested quit app')

check(rawkeyLines.some(l => /^info profile_binding key="q" command="quit" source=key$/.test(l)),
  'rawkey q profile binding quit missing')
check(rawkeyLines.some(l => /^info host_exit reason=key$/.test(l)),
  'rawkey q host exit missing')
check(!rawkeyLines.some(l => /^info host_bury /.test(l)),
  'rawkey scoped q unexpectedly ran bury')

check(nonquit.includes('info host_processes_overlay action=detail-close source=key state=closed'),
  'detail overlay q did not close overlay')
check(/^info host_prompt_cursor active=1 kind=top-filter cursor=1 len=1 text="<redacted>" event=edit$/m.test(nonquit),
  'filter prompt did not accept q as text')
check(/^info profile_binding key="C-c t" command="toggle theme" source=key$/m.test(nonquit),
  'unscoped profile binding no longer global in prompt')
check(!/^info profile_binding key="q" /m.test(nonquit),
  'scoped q fired outside processes')
check(!/^info host_exit reason=key$/m.test(nonquit),
  'scoped q quit host from overlay/prompt/editable')
const note = Fs.readFileSync(Path.join(dir, 'work', 'note.txt'), 'utf8')
check(note.includes('q'), 'editable q was not inserted/saved: ' + JSON.stringify(note))

for (const [name, out] of [ [ 'actions', actions ], [ 'rawkey', rawkey ], [ 'nonquit', nonquit ] ]) {
  check(!out.includes(process.env.SB_TOKEN_VALUE), 'capability token leaked in ' + name)
  check(!out.includes(process.env.SB_HOSTTOKEN_VALUE), 'host token leaked in ' + name)
  check(!out.includes(process.env.SB_SECRET), 'secret leaked in ' + name)
}
console.log('  profile scoped binding q -> quit on processes / local precedence / service alive PASS')
NODE

kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""

echo "test: PASS 231 profile scoped bindings (surfaces, prompt/overlay precedence, quit leaves service)"
