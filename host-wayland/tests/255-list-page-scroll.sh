#!/bin/sh
# weight: 1800
set -eu

. "$(dirname "$0")/lib.sh"

# 255. Page keys (Space/Page_Down, Backspace/Page_Up) scroll the viewport by a
# page and keep point/selection visible instead of moving point to the last
# line of the current page. Covered for multi-page Code Sessions and Buffers.

S_DIR="$TMP/list-page-scroll"
S_RUNTIME="$S_DIR/runtime"
S_WORK="$S_DIR/work"
S_SOCK="$S_RUNTIME/context.sock"
S_TOKEN="$S_RUNTIME/token"
S_FIXTURE="$S_DIR/empty.events.jsonl"
S_BIN="$S_DIR/bin"

mkdir -p "$S_RUNTIME" "$S_WORK" "$S_BIN"
chmod 700 "$S_RUNTIME"
: >"$S_FIXTURE"
i=1
while [ "$i" -le 14 ]; do
  printf 'line %02d\n' "$i" >"$S_WORK/f$(printf '%02d' "$i").txt"
  i=$((i + 1))
done
WORK_JSON=$(printf '%s' "$S_WORK" | sed 's/\\/\\\\/g; s/"/\\"/g')
node - "$S_RUNTIME/code-sessions-catalog.json" "$WORK_JSON" <<'NODE'
const fs = require('fs')
const [file, work] = process.argv.slice(2)
const entries = {}
for (let i = 1; i <= 24; i++) {
  const id = 'ses_page_' + String(i).padStart(2, '0')
  entries[id] = {
    session_id: id,
    lane: 'main',
    lane_kind: 'main',
    buffer_id: 'buf-page',
    workspace_id: 'buf-page',
    adapter_id: 'buf-page',
    adapter: 'opencode-page',
    work,
    title: 'Page session ' + i,
    agent: 'build',
    first_message: 'first ' + i,
    last_message: 'last ' + i,
    status: 'closed',
    closed: true,
    created_at: 100 + i,
    updated_at: 200 + i,
  }
}
fs.writeFileSync(file, JSON.stringify({
  schema: 'trich-code-session-catalog/v1',
  entries,
}, null, 2), { mode: 0o600 })
NODE
chmod 600 "$S_RUNTIME/code-sessions-catalog.json"

PATH="$S_BIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$S_RUNTIME" --work "$S_WORK" \
  --context-id ctx-list-page-scroll --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$S_FIXTURE" \
  --opencode-supervisor "$S_DIR/does-not-exist" \
  >"$S_DIR/svc.out" 2>"$S_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$S_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 255 service exited early" >&2
    cat "$S_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$S_SOCK" ] || {
  echo "test: 255 context socket did not appear" >&2
  cat "$S_DIR/svc.err" >&2 || true
  exit 1
}
S_TOKEN_VALUE=$(cat "$S_TOKEN")
cleanup() {
  kill "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
}
trap cleanup EXIT

{
  echo 'code-sessions open'
  echo 'code-sessions status'
  echo 'key Space'
  echo 'code-sessions status'
  echo 'key End'
  echo 'code-sessions status'
  echo 'key Up'
  echo 'code-sessions status'
  echo 'key Space'
  echo 'code-sessions status'
  echo 'key Home'
  echo 'code-sessions status'
  echo 'key Down'
  echo 'code-sessions status'
  echo 'key Backspace'
  echo 'code-sessions status'
  echo 'code-sessions close'
  i=1
  while [ "$i" -le 14 ]; do
    printf 'open-file f%02d.txt 1 1\n' "$i"
    i=$((i + 1))
  done
  echo 'buffers open'
  echo 'buffers status'
  echo 'key Space'
  echo 'buffers status'
  echo 'key End'
  echo 'buffers status'
  echo 'key Up'
  echo 'buffers status'
  echo 'key Space'
  echo 'buffers status'
  echo 'key Home'
  echo 'buffers status'
  echo 'key Down'
  echo 'buffers status'
  echo 'key Backspace'
  echo 'buffers status'
} >"$S_DIR/probe.txt"

set +e
TRICH_SECRET_TOKEN="$S_TOKEN_VALUE" XDG_RUNTIME_DIR="$RUNTIME" \
  PATH="$S_BIN:$PATH" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$S_SOCK" --token-file "$S_TOKEN" --role edit \
  --work "$S_WORK" --exit-after-ready --script "$S_DIR/probe.txt" \
  --ppm "$S_DIR/probe.ppm" --width 700 --height 180 \
  >"$S_DIR/probe.out" 2>"$S_DIR/probe.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 255 host exited $rc" >&2
  cat "$S_DIR/probe.out" "$S_DIR/probe.err" >&2 || true
  exit 1
fi

node - "$S_DIR/probe.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 255 ' + m); process.exit(1) }
const fields = l => Object.fromEntries(
  [...l.matchAll(/ (\w+)=("[^"]*"|[^ ]+)/g)].map(m => [m[1], m[2].replace(/^"|"$/g, '')]))

const csStatus = lines.filter(l => l.startsWith('info code_sessions_status ')).map(fields)
if (csStatus.length !== 8)
  fail('code_sessions status count unexpected: ' + JSON.stringify(csStatus))
const csBefore = csStatus[0], csAfter = csStatus[1]
if (csBefore.selection !== '0' || csBefore.scroll !== '0' ||
    Number(csBefore.total) < 24)
  fail('code_sessions initial page state unexpected: ' + JSON.stringify(csBefore))
if (!(Number(csAfter.scroll) > 0) ||
    Number(csAfter.selection) !== Number(csAfter.scroll))
  fail('code_sessions Space did not page viewport/keep point visible: ' +
       JSON.stringify(csAfter))
{
  const last = Number(csBefore.total) - 1
  const end = csStatus[2], up = csStatus[3], edgeDown = csStatus[4]
  const home = csStatus[5], down = csStatus[6], edgeUp = csStatus[7]
  if (Number(end.selection) !== last || !(Number(end.scroll) > 0))
    fail('code_sessions End not on last page: ' + JSON.stringify(end))
  if (Number(up.selection) !== last - 1 ||
      Number(up.scroll) !== Number(end.scroll))
    fail('code_sessions Up left last page unexpectedly: ' + JSON.stringify(up))
  if (Number(edgeDown.selection) !== last ||
      Number(edgeDown.scroll) !== Number(up.scroll))
    fail('code_sessions Space on last page did not select last row: ' +
         JSON.stringify(edgeDown))
  if (home.selection !== '0' || home.scroll !== '0')
    fail('code_sessions Home not first page: ' + JSON.stringify(home))
  if (down.selection !== '1' || down.scroll !== '0')
    fail('code_sessions Down on first page moved unexpectedly: ' + JSON.stringify(down))
  if (edgeUp.selection !== '0' || edgeUp.scroll !== '0')
    fail('code_sessions Backspace on first page did not select first row: ' +
         JSON.stringify(edgeUp))
}
if (!lines.some(l => /^info code_sessions_select .* action=page-down source=key$/.test(l)))
  fail('code_sessions page-down selection log missing')
if (!lines.some(l => /^info code_sessions_scroll .*moved=1 source=key$/.test(l)))
  fail('code_sessions page scroll moved log missing')

const bufStatus = lines.filter(l => l.startsWith('info buffers_status ')).map(fields)
if (bufStatus.length !== 8)
  fail('buffers status count unexpected: ' + JSON.stringify(bufStatus))
const bufBefore = bufStatus[0], bufAfter = bufStatus[1]
if (bufBefore.selection !== '0' || bufBefore.scroll !== '0' ||
    Number(bufBefore.total) <= Number(bufBefore.rows))
  fail('buffers initial page state not multi-page: ' + JSON.stringify(bufBefore))
if (!(Number(bufAfter.scroll) > 0) ||
    Number(bufAfter.selection) !== Number(bufAfter.scroll))
  fail('buffers Space did not page viewport/keep point visible: ' +
       JSON.stringify(bufAfter))
{
  const last = Number(bufBefore.total) - 1
  const end = bufStatus[2], up = bufStatus[3], edgeDown = bufStatus[4]
  const home = bufStatus[5], down = bufStatus[6], edgeUp = bufStatus[7]
  if (Number(end.selection) !== last || !(Number(end.scroll) > 0))
    fail('buffers End not on last page: ' + JSON.stringify(end))
  if (Number(up.selection) !== last - 1 ||
      Number(up.scroll) !== Number(end.scroll))
    fail('buffers Up left last page unexpectedly: ' + JSON.stringify(up))
  if (Number(edgeDown.selection) !== last ||
      Number(edgeDown.scroll) !== Number(up.scroll))
    fail('buffers Space on last page did not select last row: ' +
         JSON.stringify(edgeDown))
  if (home.selection !== '0' || home.scroll !== '0')
    fail('buffers Home not first page: ' + JSON.stringify(home))
  if (down.selection !== '1' || down.scroll !== '0')
    fail('buffers Down on first page moved unexpectedly: ' + JSON.stringify(down))
  if (edgeUp.selection !== '0' || edgeUp.scroll !== '0')
    fail('buffers Backspace on first page did not select first row: ' +
         JSON.stringify(edgeUp))
}
if (!lines.some(l => /^info buffers_select .* action=page-down source=key$/.test(l)))
  fail('buffers page-down selection log missing')
if (!lines.some(l => /^info buffers_scroll .*moved=1 source=key$/.test(l)))
  fail('buffers page scroll moved log missing')
console.log('  Code Sessions/Buffers Space page scroll + edge rows PASS')
NODE

if ! [ -s "$S_DIR/probe.ppm" ]; then
  echo "test: 255 missing PPM" >&2
  exit 1
fi
for f in "$S_DIR"/*.out "$S_DIR"/*.err; do
  [ -f "$f" ] || continue
  if grep -Fq "$S_TOKEN_VALUE" "$f"; then
    echo "test: 255 token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS list page scroll"
