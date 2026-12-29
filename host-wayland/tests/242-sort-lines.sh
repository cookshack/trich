#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 241. GAP-06 native line sorting commands: Bred `sort buffer lines` and
# `sort lines` equivalents through the editable service core, host registry,
# A-x/profile/script paths, trailing newline/empty line/duplicate/CRLF/region
# orientation/empty-region fallback, undo/redo, no-op, Dir/Code safety,
# PPM, and token/secret non-leak.
SL_DIR="$TMP/sort241"
SL_RUNTIME="$SL_DIR/runtime"
SL_WORK="$SL_DIR/work"
SL_SOCK="$SL_RUNTIME/context.sock"
SL_TOKEN="$SL_RUNTIME/token"
SL_CFG="$SL_DIR/profile-config.json"
SL_MARKER="SORT241_SECRET_LINE"
mkdir -p "$SL_RUNTIME" "$SL_WORK" "$SL_DIR/steps"
chmod 700 "$SL_RUNTIME"

printf 'c\na\nb\n' >"$SL_WORK/whole.txt"
printf 'b\na' >"$SL_WORK/notrail.txt"
printf 'b\na\nb\n\na\n' >"$SL_WORK/dups.txt"
printf 'z\nc\nb\na\ny\n' >"$SL_WORK/region.txt"
printf 'z\nc\nb\na\ny\n' >"$SL_WORK/regionrev.txt"
printf 'c\nb\na\n' >"$SL_WORK/fallback.txt"
printf 'c\nb\na\n' >"$SL_WORK/emptyregion.txt"
printf 'c\nb\na\n' >"$SL_WORK/undo.txt"
printf 'a\nb\n' >"$SL_WORK/noop.txt"
printf 'b\r\na\r\n' >"$SL_WORK/crlf.txt"
printf 'b\na\n' >"$SL_WORK/secret.txt"

cat >"$SL_CFG" <<'JSON'
{"schema":"trich-init/v1","profile":"SortLines","options":{},"commands":[],"bindings":[{"key":"z","command":"sort buffer lines"},{"key":"x","command":"sort lines"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$SL_CFG"

"$GO_WRAPPER" --service socket --runtime-dir "$SL_RUNTIME" \
  --work "$SL_WORK" --context-id ctx-host-sort-lines --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$SL_DIR/svc.out" 2>"$SL_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SL_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: sort lines service exited early" >&2
    cat "$SL_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SL_SOCK" ] || {
  echo "test: sort lines socket missing" >&2
  cat "$SL_DIR/svc.err" >&2 || true
  exit 1
}

run_sort_host() {
  name=$1
  script=$2
  out="$SL_DIR/$name.out"
  err="$SL_DIR/$name.err"
  set +e
  TRICH_SECRET_TOKEN="sort241-token-$SL_MARKER" \
    API_KEY="sort241-api-$SL_MARKER" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$SL_SOCK" --token-file "$SL_TOKEN" --role edit \
    --work "$SL_WORK" --profile-config "$SL_CFG" \
    --exit-after-ready --script "$script" \
    --ppm "$SL_DIR/$name.ppm" --width 800 --height 400 \
    >"$out" 2>"$err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: sort lines host $name exited $rc" >&2
    cat "$out" "$err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$err" || {
    echo "test: sort lines host $name missing ready stage" >&2
    cat "$err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$out"; then
    echo "test: sort lines host $name saw failed response_ok=0" >&2
    grep 'script_step .*response_ok=0' "$out" >&2 || true
    exit 1
  fi
}

cat >"$SL_DIR/main.txt" <<'SCRIPT'
command list
open-file whole.txt 1 1
key z
key C-x C-s
open-file notrail.txt 1 1
key A-x
text sort buffer lines
key Enter
key C-x C-s
open-file dups.txt 1 1
command run sort buffer lines
key C-x C-s
open-file region.txt 1 1
point 2
key C-space
point 8
sort-lines
key C-x C-s
open-file regionrev.txt 1 1
point 8
key C-space
point 2
command run sort lines
key C-x C-s
open-file fallback.txt 1 1
command run sort lines
key C-x C-s
open-file emptyregion.txt 1 1
point 2
key C-space
command run sort lines
key C-x C-s
open-file undo.txt 1 1
command run sort buffer lines
command run undo
command run redo
key C-x C-s
open-file noop.txt 1 1
point 0
key C-space
point 4
command run sort lines
key C-x C-s
open-file crlf.txt 1 1
command run sort buffer lines
key C-x C-s
open-file secret.txt 1 1
sort-buffer-lines
key C-x C-s
SCRIPT
run_sort_host main "$SL_DIR/main.txt"

node - "$SL_DIR/main.out" "$SL_WORK" "$SL_DIR/main.ppm" "$SL_MARKER" <<'NODE'
const Fs = require('fs')
const [ out, work, ppm, marker ] = process.argv.slice(2)
const lines = Fs.readFileSync(out, 'utf8').split('\n')
const text = Fs.readFileSync(out, 'utf8')
function fail(msg) { console.error('test: sort lines ' + msg); process.exit(1) }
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
for (const name of [ 'sort buffer lines', 'sort lines' ]) {
  one(new RegExp(' host_command_list index=\\d+ name="' + name +
      '" key="" contexts=service description="[^"]+" modes=editable$'),
      'command-list ' + name)
}
one(/^info profile_binding key="z" command="sort buffer lines" source=key$/, 'z profile binding')
one(/^info host_command kind=execute command="sort buffer lines" source=key context=service ok=1 result=ok/, 'profile key sort buffer lines')
one(/^info host_command kind=execute command="sort buffer lines" source=prompt context=service ok=1 result=ok/, 'A-x sort buffer lines')
one(/^info host_command kind=execute command="sort lines" source=direct context=service ok=1 result=ok/, 'command run sort lines')
one(/^info edit_command command="sort lines" source=script ok=1 response_ok=1/, 'sort-lines script hook')
one(/^info edit_command command="sort buffer lines" source=script ok=1 response_ok=1/, 'sort-buffer-lines script hook')
one(/^info window_event .*event=\["command","sort buffer lines"\]/, 'sort buffer lines apply event')
one(/^info window_event .*event=\["command","sort lines"\]/, 'sort lines apply event')
one(/^info window_event .*event=\["command","undo"\]/, 'undo apply event')
one(/^info window_event .*event=\["command","redo"\]/, 'redo apply event')
if (lines.some(l => /buffer=noop\.txt.*modified=1/.test(l)))
  fail('no-op sort marked noop.txt modified')
wantFile('whole.txt', 'a\nb\nc\n')
wantFile('notrail.txt', 'a\nb')
wantFile('dups.txt', '\na\na\nb\nb\n')
wantFile('region.txt', 'z\na\nb\nc\ny\n')
wantFile('regionrev.txt', 'z\na\nb\nc\ny\n')
wantFile('fallback.txt', 'a\nb\nc\n')
wantFile('emptyregion.txt', 'a\nb\nc\n')
wantFile('undo.txt', 'a\nb\nc\n')
wantFile('noop.txt', 'a\nb\n')
wantFile('crlf.txt', 'a\r\nb\r\n')
wantFile('secret.txt', 'a\nb\n')
if (text.includes('sort241-token-')) fail('token leaked into host log')
if (text.includes('sort241-api-')) fail('API key leaked into host log')
if (text.includes(marker)) fail('secret marker leaked into host log')
if (!Fs.existsSync(ppm) || Fs.statSync(ppm).size === 0) fail('missing PPM')
console.log('  sort lines registry/A-x/profile/script/bytes/no-op/secret PASS')
NODE

find "$SL_WORK" -type f -exec sha256sum {} + | LC_ALL=C sort >"$SL_DIR/before-safety.sha"
cat >"$SL_DIR/safety.txt" <<'SCRIPT'
open-dir .
sort-lines
sort-buffer-lines
command run sort lines
command run sort buffer lines
focus ses_main
sort-lines
sort-buffer-lines
command run sort lines
command run sort buffer lines
SCRIPT
run_sort_host safety "$SL_DIR/safety.txt"
find "$SL_WORK" -type f -exec sha256sum {} + | LC_ALL=C sort >"$SL_DIR/after-safety.sha"
cmp -s "$SL_DIR/before-safety.sha" "$SL_DIR/after-safety.sha" || {
  echo "test: sort lines non-editable safety mutated workspace" >&2
  exit 1
}
node - "$SL_DIR/safety.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: sort lines safety ' + msg); process.exit(1) }
const guards = lines.filter(l => /^info edit_command command="sort (buffer )?lines" source=script ok=0 reason=not_editable no_mutation=1$/.test(l))
if (guards.length < 4) fail('missing not_editable guards count=' + guards.length)
const mismatches = lines.filter(l => /^info host_command kind=execute command="sort (buffer )?lines" source=direct context=service ok=0 result=context_mismatch/.test(l))
if (mismatches.length < 4) fail('missing context mismatch count=' + mismatches.length)
if (lines.some(l => /^info edit_command command="sort (buffer )?lines".*ok=1/.test(l)))
  fail('non-editable surface executed sort command')
if (lines.some(l => /^info host_command kind=execute command="sort (buffer )?lines" .* ok=1 result=ok/.test(l)))
  fail('non-editable surface ran sort host command')
if (lines.some(l => /^info window_event .*event=\["command","sort (buffer )?lines"\]/.test(l)))
  fail('non-editable surface leaked sort apply event')
console.log('  sort lines Dir/Code non-editable guards/context PASS')
NODE

[ -s "$SL_DIR/main.ppm" ] || {
  echo "test: sort lines PPM missing" >&2
  exit 1
}
check_ppm_ink "$SL_DIR/main.ppm" 800 400 100
[ -s "$SL_DIR/safety.ppm" ] || {
  echo "test: sort lines safety PPM missing" >&2
  exit 1
}
check_ppm_ink "$SL_DIR/safety.ppm" 800 400 50

cat >"$SL_DIR/quit.jsonl" <<'JSON'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
JSON
node "$AGENT_CLI" --socket "$SL_SOCK" --token-file "$SL_TOKEN" --role command \
  --session ses_sl_quit <"$SL_DIR/quit.jsonl" \
  >"$SL_DIR/quit.out" 2>"$SL_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: sort lines service quit exit $rc" >&2
  cat "$SL_DIR/svc.err" >&2 || true
  exit 1
}
echo "test: PASS 242 native sort buffer lines / sort lines (GAP-06)"
