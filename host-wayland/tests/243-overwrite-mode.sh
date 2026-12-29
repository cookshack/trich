#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 243. GAP-07 native overwrite mode (`toggle overwrite` / Insert): command
# registry/A-x/profile/script/describe-key/rawkey Insert, per-buffer transient
# mode and buffer/split behavior, typing/selection/undo, Dir/Code/read-only
# safety, restore non-persistence (Go unit), core+service parity, PPM and
# token/secret non-leak.
OW_DIR="$TMP/overwrite243"
OW_RUNTIME="$OW_DIR/runtime"
OW_WORK="$OW_DIR/work"
OW_SOCK="$OW_RUNTIME/context.sock"
OW_TOKEN="$OW_RUNTIME/token"
OW_CFG="$OW_DIR/profile-config.json"
OW_MARKER="OVERWRITE243_SECRET_LINE"
mkdir -p "$OW_RUNTIME" "$OW_WORK" "$OW_DIR/steps"
chmod 700 "$OW_RUNTIME"

printf 'abcdef\n' >"$OW_WORK/a.txt"
printf 'xyz\n' >"$OW_WORK/b.txt"
printf 'hello world\n' >"$OW_WORK/sel.txt"
printf 'abcdef\n' >"$OW_WORK/undo.txt"
printf 'abcd\n' >"$OW_WORK/prof.txt"
printf 'abcdef\n' >"$OW_WORK/split.txt"
printf 'abcdef\n' >"$OW_WORK/core.txt"
printf 'secret %s\n' "$OW_MARKER" >"$OW_WORK/secret.txt"

cat >"$OW_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"Overwrite","options":{},"commands":[],"bindings":[{"key":"z","command":"toggle overwrite"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$OW_CFG"

# Core/slice mode: Insert key, command toggles, typing overwrite/insert and save.
cat >"$OW_DIR/core.script" <<'SCRIPT'
key Insert
text X
text Y
command run toggle overwrite
text Z
key Insert
text R
key C-x C-s
SCRIPT
set +e
TRICH_SECRET_TOKEN="ow243-token-$OW_MARKER" API_KEY="ow243-api-$OW_MARKER" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --exit-after-ready --script "$OW_DIR/core.script" \
  --ppm "$OW_DIR/core.ppm" --width 800 --height 400 "$OW_WORK/core.txt" \
  >"$OW_DIR/core.out" 2>"$OW_DIR/core.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: overwrite core host exited $rc" >&2
  cat "$OW_DIR/core.out" "$OW_DIR/core.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$OW_DIR/core.err" || {
  echo "test: overwrite core host missing ready stage" >&2
  cat "$OW_DIR/core.err" >&2 || true
  exit 1
}
[ "$(cat "$OW_WORK/core.txt")" = "$(printf 'XYZRdef\n')" ] || {
  echo "test: overwrite core.txt mismatch" >&2
  od -An -tc "$OW_WORK/core.txt" >&2 || true
  exit 1
}
grep -q '^info core input=key command="toggle overwrite" ok=1 ' "$OW_DIR/core.out" || {
  echo "test: core Insert did not toggle overwrite" >&2
  grep '^info core input=' "$OW_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info core_overwrite overwrite=1 source=key$' "$OW_DIR/core.out" || {
  echo "test: core overwrite on log missing" >&2
  grep 'core_overwrite' "$OW_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info core_overwrite overwrite=0 source=command$' "$OW_DIR/core.out" || {
  echo "test: core overwrite off log missing" >&2
  grep 'core_overwrite' "$OW_DIR/core.out" >&2 || true
  exit 1
}
grep -q '^info core input=command command="toggle overwrite" ok=1 ' "$OW_DIR/core.out" || {
  echo "test: core command toggle overwrite missing" >&2
  grep '^info core input=' "$OW_DIR/core.out" >&2 || true
  exit 1
}
if grep -Eq "ow243-token-|ow243-api-|$OW_MARKER" "$OW_DIR/core.out"; then
  echo "test: overwrite core leaked token/secret" >&2
  exit 1
fi

"$GO_WRAPPER" --service socket --runtime-dir "$OW_RUNTIME" \
  --work "$OW_WORK" --context-id ctx-host-overwrite --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$OW_DIR/svc.out" 2>"$OW_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OW_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: overwrite service exited early" >&2
    cat "$OW_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OW_SOCK" ] || {
  echo "test: overwrite socket missing" >&2
  cat "$OW_DIR/svc.err" >&2 || true
  exit 1
}

run_ow_host() {
  name=$1
  script=$2
  out="$OW_DIR/$name.out"
  err="$OW_DIR/$name.err"
  set +e
  TRICH_SECRET_TOKEN="ow243-token-$OW_MARKER" \
    API_KEY="ow243-api-$OW_MARKER" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$OW_SOCK" --token-file "$OW_TOKEN" --role edit \
    --work "$OW_WORK" --profile-config "$OW_CFG" \
    --exit-after-ready --script "$script" \
    --ppm "$OW_DIR/$name.ppm" --width 800 --height 400 \
    >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: overwrite host $name exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$err" || {
    echo "test: overwrite host $name missing ready stage" >&2
    cat "$err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$out"; then
    echo "test: overwrite host $name saw failed response_ok=0" >&2
    grep 'script_step .*response_ok=0' "$out" >&2 || true
    exit 1
  fi
}

cat >"$OW_DIR/main.txt" <<'SCRIPT'
command list
open-file a.txt 1 1
key C-h k
key Insert
describe-key close
key A-x
text toggle overwrite
key Enter
text X
key C-x C-s
rawkey 110 down
rawkey 110 up
text I
key C-x C-s
rawkey 110 down
rawkey 110 up
point 0
text Y
key C-x C-s
open-file b.txt 1 1
text Q
key C-x C-s
open-file a.txt 1 1
point 0
text R
key C-x C-s
open-file sel.txt 1 1
command run toggle overwrite
point 0
key C-space
point 5
text S
key C-x C-s
open-file undo.txt 1 1
command run toggle overwrite
text XY
command run undo
command run redo
key C-x C-s
open-file prof.txt 1 1
point 0
key z
text Z
toggle-overwrite
text P
toggle-overwrite
point 0
text K
key C-x C-s
open-file split.txt 1 1
command run toggle overwrite
pane split vertical
pane focus pane-1
key Insert
text X
key C-x C-s
SCRIPT
run_ow_host main "$OW_DIR/main.txt"

node - "$OW_DIR/main.out" "$OW_WORK" "$OW_DIR/main.ppm" "$OW_MARKER" <<'NODE'
const Fs = require('fs')
const [ out, work, ppm, marker ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const text = Fs.readFileSync(out, 'utf8')
function fail(msg) { console.error('test: overwrite ' + msg); process.exit(1) }
function one(re, desc) {
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
function wantFile(name, expected) {
  const got = Fs.readFileSync(work + '/' + name)
  const want = Buffer.from(expected, 'utf8')
  if (!got.equals(want))
    fail(name + ' bytes=' + JSON.stringify(got.toString('utf8')) +
      ' want=' + JSON.stringify(expected))
}
one(/ host_command_list index=\d+ name="toggle overwrite" key="Insert" contexts=service,core description="[^"]+" modes=editable$/,
  'command-list toggle overwrite')
one(/^info describe_key key="Insert" command="toggle overwrite" .*mode=editable found=1$/,
  'describe-key Insert')
one(/^info host_command kind=execute command="toggle overwrite" source=prompt context=service ok=1 result=ok/,
  'A-x toggle overwrite')
one(/^info profile_binding key="z" command="toggle overwrite" source=key$/,
  'profile binding z')
one(/^info host_command kind=execute command="toggle overwrite" source=key context=service ok=1 result=ok/,
  'profile key toggle overwrite')
one(/^info edit_command command="toggle overwrite" source=script ok=1 response_ok=1/,
  'script hook toggle-overwrite')
one(/^info window_event .*event=\["command","toggle overwrite"\]/, 'command apply event')
one(/^info window_event .*event=\["key","Insert"\]/, 'Insert key apply event')
one(/^info window_event .*event=\["key","rawkey"\]|^key source=wayland .*token=Insert /,
  'rawkey Insert tokenization')
one(/^info service_surface .*buffer=a\.txt .*overwrite=1/, 'service_surface overwrite on')
one(/^info service_view .*overwrite=1/, 'service_view overwrite on')
one(/^info service_surface .*buffer=split\.txt .*overwrite=0/, 'service_surface split overwrite off')
wantFile('a.txt', 'RIbcdef\n')
wantFile('b.txt', 'Qxyz\n')
wantFile('sel.txt', 'S world\n')
wantFile('undo.txt', 'XYcdef\n')
wantFile('prof.txt', 'KPbcd\n')
wantFile('split.txt', 'Xabcdef\n')
if (text.includes('ow243-token-')) fail('token leaked into host log')
if (text.includes('ow243-api-')) fail('API key leaked into host log')
if (text.includes(marker)) fail('secret marker leaked into host log')
if (!Fs.existsSync(ppm) || Fs.statSync(ppm).size === 0) fail('missing PPM')
console.log('  overwrite registry/A-x/profile/script/rawkey/bytes/metadata/no-op/secret PASS')
NODE

find "$OW_WORK" -type f -exec sha256sum {} + | LC_ALL=C sort >"$OW_DIR/before-safety.sha"
cat >"$OW_DIR/safety.txt" <<'SCRIPT'
open-dir .
toggle-overwrite
command run toggle overwrite
key Insert
focus ses_main
toggle-overwrite
command run toggle overwrite
key Insert
SCRIPT
run_ow_host safety "$OW_DIR/safety.txt"
find "$OW_WORK" -type f -exec sha256sum {} + | LC_ALL=C sort >"$OW_DIR/after-safety.sha"
cmp -s "$OW_DIR/before-safety.sha" "$OW_DIR/after-safety.sha" || {
  echo "test: overwrite non-editable safety mutated workspace" >&2
  exit 1
}
node - "$OW_DIR/safety.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: overwrite safety ' + msg); process.exit(1) }
const guards = lines.filter(l => /^info edit_command command="toggle overwrite" source=script ok=0 reason=not_editable no_mutation=1$/.test(l))
if (guards.length < 2) fail('missing not_editable guards count=' + guards.length)
const mismatches = lines.filter(l => /^info host_command kind=execute command="toggle overwrite" source=direct context=service ok=0 result=context_mismatch/.test(l))
if (mismatches.length < 2) fail('missing context mismatch count=' + mismatches.length)
if (lines.some(l => /^info edit_command command="toggle overwrite".*ok=1/.test(l)))
  fail('non-editable surface executed toggle overwrite')
if (lines.some(l => /^info host_command kind=execute command="toggle overwrite" .* ok=1 result=ok/.test(l)))
  fail('non-editable surface ran toggle overwrite host command')
if (lines.some(l => /^info window_event .*event=\["(command|key)","(toggle overwrite|Insert)"\]/.test(l)))
  fail('non-editable surface leaked toggle overwrite apply event')
console.log('  overwrite Dir/Code non-editable guards/context PASS')
NODE

[ -s "$OW_DIR/main.ppm" ] || {
  echo "test: overwrite PPM missing" >&2
  exit 1
}
check_ppm_ink "$OW_DIR/main.ppm" 800 400 100
[ -s "$OW_DIR/safety.ppm" ] || {
  echo "test: overwrite safety PPM missing" >&2
  exit 1
}
check_ppm_ink "$OW_DIR/safety.ppm" 800 400 50

cat >"$OW_DIR/quit.jsonl" <<'JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSON
node "$AGENT_CLI" --socket "$OW_SOCK" --token-file "$OW_TOKEN" --role command \
  --session ses_ow_quit <"$OW_DIR/quit.jsonl" \
  >"$OW_DIR/quit.out" 2>"$OW_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: overwrite service quit exit $rc" >&2
  cat "$OW_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS 243 native overwrite mode (GAP-07)"
