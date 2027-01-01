#!/bin/sh
# shellcheck disable=SC1091
# weight: 900
set -eu

. "$(dirname "$0")/lib.sh"

# 285. View-search exit polish: a habitual non-search key such as C-f exits
# view search keeping the match without a missing-command shrug when the key is
# unbound in the underlying view; double C-s/C-r recalls the last accepted
# (non-empty) search term, skips the current match row in the recalled
# direction, and C-g cancel does not overwrite the remembered term.

D285="$TMP/view-search-exit-recall"
D285_RT="$D285/runtime"
D285_WORK="$D285/work"
D285_SOCK="$D285_RT/context.sock"
D285_TOKEN="$D285_RT/token"
D285_FIX="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$D285_RT" "$D285_WORK"
chmod 700 "$D285_RT"
printf 'alpha\n' >"$D285_WORK/alpha.txt"
printf 'beta\n' >"$D285_WORK/beta.txt"
printf 'delta\n' >"$D285_WORK/delta.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$D285_RT" --work "$D285_WORK" \
  --context-id ctx-host-285-view-exit-recall --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D285_FIX" \
  >"$D285/svc.out" 2>"$D285/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D285_SOCK" ] && [ "$i" -lt 600 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 285: service exited early" >&2
    cat "$D285/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D285_SOCK" ] || {
  echo "test 285: service socket missing" >&2
  cat "$D285/svc.err" >&2 || true
  exit 1
}
D285_TOKEN_VALUE=$(cat "$D285_TOKEN")

cat >"$D285/script.txt" <<'SCRIPT'
open-file alpha.txt 1 1
open-file beta.txt 1 1
open-file delta.txt 1 1
buffers open
key Home
key C-s
text ta.txt
view-search status
key C-f
view-search status
key C-s
key C-s
view-search status
key C-f
view-search status
key C-s
key C-s
view-search status
key C-g
view-search status
key C-s
text alpha
view-search status
key C-g
key C-s
key C-s
view-search status
key C-g
view-search status
focus ses_main
code-row select 0
key C-s
text parser
view-search wait 3000
view-search status
key C-f
view-search status
key C-s
key C-s
view-search wait 3000
view-search status
key C-g
view-search status
SCRIPT

set +e
HOME="$D285_WORK" TRICH_SECRET_TOKEN="$D285_TOKEN_VALUE" \
  API_KEY="$D285_TOKEN_VALUE" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$D285_SOCK" --token-file "$D285_TOKEN" --role edit \
  --work "$D285_WORK" --exit-after-ready --script "$D285/script.txt" \
  --width 800 --height 400 --no-syntax --theme dark \
  >"$D285/host.out" 2>"$D285/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test 285: host exited $rc" >&2
  cat "$D285/host.out" "$D285/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D285/host.err" || {
  echo "test 285: host missing ready stage" >&2
  cat "$D285/host.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$D285/host.out"; then
  echo "test 285: host rejected script action" >&2
  grep 'script_step .*response_ok=0' "$D285/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$D285/host.out"; then
  echo "test 285: host saw failed service response" >&2
  grep '^info service_response .*ok=0' "$D285/host.out" >&2 || true
  exit 1
fi
if grep -q '^info host_shrug ' "$D285/host.out"; then
  echo "test 285: search-exit C-f still shrugged" >&2
  grep '^info host_shrug ' "$D285/host.out" >&2 || true
  exit 1
fi
if grep -q 'zzznomatch\|SensitiveSecretValue' "$D285/host.out"; then
  echo "test 285: query text leaked" >&2
  exit 1
fi

export D285
node - "$D285/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = {}
let pending = { vs: [], va: [], ke: [], sel: [] }
for (const line of lines) {
  if (line.startsWith('info view_search_status ')) pending.vs.push(line)
  else if (line.startsWith('info view_search action=')) pending.va.push(line)
  else if (line.startsWith('info host_key_empty ')) pending.ke.push(line)
  else if (line.startsWith('info buffers_select ')) pending.sel.push(line)
  if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { vs: [], va: [], ke: [], sel: [] }
    }
  }
}
function fail(msg) { console.error('test: 285 ' + msg); process.exit(1) }
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function vs(n) {
  const list = step(n).vs.filter(l => l.startsWith('info view_search_status '))
  if (!list.length) fail('missing view_search_status step ' + n)
  const l = list[list.length - 1]
  const m = l.match(/ active=(\d+) scope=(\S+) query_len=(\d+) direction=(\w+) have_match=(\d+) failed=(\d+) match_row=(\d+) .*match_count=(\d+) .* selection=(-?\d+) origin=(-?\d+) /)
  if (!m) fail('bad view_search_status ' + l)
  return { active: +m[1], scope: m[2], qlen: +m[3], dir: m[4], have: +m[5], failed: +m[6], row: +m[7], count: +m[8], sel: +m[9], origin: +m[10], line: l }
}
function selection(n) {
  const list = step(n).sel.filter(l => l.startsWith('info buffers_select '))
  if (!list.length) return null
  const m = list[list.length - 1].match(/^info buffers_select index=(\d+) /)
  return m ? +m[1] : null
}

// 1-8 setup + first Buffers search match.
for (let n = 1; n <= 4; n++)
  if (!/response_ok=1 /.test(step(n).line)) fail('step ' + n + ' setup failed: ' + step(n).line)
const first = vs(8)
if (!first.active || first.qlen !== 6 || !first.have || first.failed)
  fail('first ta.txt search wrong: ' + first.line)
if (selection(7) !== first.row) fail('first search selection mismatch')

// 9 C-f exits search keeping the match without shrug; 10 status active=0.
if (vs(10).active !== 0) fail('C-f did not end Buffers search')
one(step(9).ke, /^info host_key_empty seq="C-f" .*reason=search_exit_noop$/, 'C-f quiet search exit')
if (step(9).va.some(l => /^info view_search action=(accept|cancel)/.test(l) && /action=cancel/.test(l)))
  fail('C-f cancelled instead of accepting/keeping search')

// 11-13 double C-s recalls ta.txt and skips the current match row to next.
{
  const rec = vs(13)
  if (!rec.active || rec.scope !== 'buffers' || rec.qlen !== 6 || !rec.have ||
      rec.failed || rec.dir !== 'forward')
    fail('double C-s recall wrong: ' + rec.line)
  if (rec.row <= first.row) fail('double C-s recall did not skip current row: ' + rec.line)
  one(step(12).va, /^info view_search action=recall scope=buffers .*query_len=6 /, 'recall log')
  if (rec.sel !== rec.row) fail('recalled search selection mismatch')
}

// 14 C-f exits second match quietly; 15-17 recalled C-s from last match stops
// at end (no wrap, failed bar, keeps last row) and C-g cancels.
{
  if (vs(15).active !== 0) fail('second C-f did not end search')
  const end = vs(18)
  if (!end.active || end.qlen !== 6 || end.have !== 0 || end.failed !== 1 ||
      end.count !== 2 || end.sel !== vs(13).row)
    fail('recalled C-s end stop wrong: ' + end.line)
  if (vs(20).active !== 0) fail('C-g did not close recalled end search')
}

// 20-27 cancel of a different query must not overwrite the remembered ta.txt;
// double C-s after cancel recalls the 6-char term again.
{
  const diff = vs(23)
  if (!diff.active || diff.qlen !== 5) fail('alpha query length wrong: ' + diff.line)
  const rec = vs(27)
  if (!rec.active || rec.qlen !== 6 || rec.scope !== 'buffers')
    fail('cancel overwrote last view-search term: ' + rec.line)
  if (vs(29).active !== 0) fail('C-g did not close second recall')
}

// 29-42 Code buffer: C-f exits quietly without shrug; double C-s recalls
// parser and skips origin row to a later match; C-g restores origin.
{
  const c0 = vs(35)
  if (!c0.active || c0.scope !== 'code' || !c0.have || c0.failed || c0.qlen !== 6)
    fail('code parser search wrong: ' + c0.line)
  if (vs(37).active !== 0) fail('code C-f did not exit search')
  one(step(36).ke, /^info host_key_empty seq="C-f" .*reason=search_exit_noop$/, 'code C-f quiet exit')
  const crec = vs(41)
  if (!crec.active || crec.scope !== 'code' || crec.qlen !== 6 || !crec.have ||
      crec.failed || crec.row <= c0.row)
    fail('code double C-s recall wrong: ' + crec.line)
  if (vs(43).active !== 0) fail('code C-g did not close recalled search')
}
console.log('  view-search exit/recall assertions PASS')
NODE
printf '%s\n' 'test: PASS view search C-f quiet exit + double C-s/C-r previous-term recall'
