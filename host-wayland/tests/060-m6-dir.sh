#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 7. M6-T3 host Dir filter/sort interactive UX: parse/log/render listing
#    sort/filter, focused-Dir `F` transient prompt (dir-filter) with preload,
#    edit/backspace/Enter/empty-clear/Escape cancel, `s s`/`s n` sort chords,
#    `dir filter`/`dir sort` script commands, status/log/listing/PPM evidence,
#    plus Dir tab folder-icon/log/label and icon-width pointer tab selection.
M6_DIR="$TMP/m6"
M6_RUNTIME="$M6_DIR/runtime"
M6_WORK="$M6_DIR/work"
M6_SOCK="$M6_RUNTIME/context.sock"
M6_TOKEN="$M6_RUNTIME/token"
M6_STEPS="$M6_DIR/steps"
M6_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$M6_RUNTIME" "$M6_WORK/sub" "$M6_STEPS"
chmod 700 "$M6_RUNTIME"
printf 'package parser\n\nfunc parse() {\n\treturn "bad"\n}\n' >"$M6_WORK/parser.go"
printf 'a\n' >"$M6_WORK/a.txt"
# Distinct size vs name ordering: size-asc interleaves parser.go before the
# larger b.txt, while name-asc keeps a.txt,b.txt,parser.go.
printf 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n' >"$M6_WORK/b.txt"
printf 'package sub\n' >"$M6_WORK/sub/util.go"
"$GO_WRAPPER" --service socket --runtime-dir "$M6_RUNTIME" --work "$M6_WORK" \
  --context-id ctx-host-m6 --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$M6_FIXTURE" \
  >"$M6_DIR/svc.out" 2>"$M6_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$M6_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: M6 socket service exited early" >&2
    cat "$M6_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$M6_SOCK" ] || {
  echo "test: M6 context socket did not appear" >&2
  cat "$M6_DIR/svc.err" >&2 || true
  exit 1
}
M6_TOKEN_VALUE=$(cat "$M6_TOKEN")

cat >"$M6_DIR/script.txt" <<EOF
open-dir .
focus $M6_WORK
key s s
key s n
key F
text txt
key Backspace
text t
key Enter
key F
key Backspace
key Backspace
key Backspace
key Enter
key F
text zzz
key Escape
dir filter parser
dir filter notes txt
key F
key Escape
dir filter
dir sort size
dir sort name
click-tab 1
click-tab 0
EOF
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$M6_SOCK" --token-file "$M6_TOKEN" --role edit \
  --exit-after-ready --script "$M6_DIR/script.txt" --ppm-step-dir "$M6_STEPS" \
  --ppm "$M6_DIR/m6.ppm" --width 800 --height 400 \
  >"$M6_DIR/m6.out" 2>"$M6_DIR/m6.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: M6 host exited $rc" >&2
  cat "$M6_DIR/m6.out" "$M6_DIR/m6.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$M6_DIR/m6.err" || {
  echo "test: M6 host missing ready stage" >&2
  cat "$M6_DIR/m6.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$M6_DIR/m6.out"; then
  echo "test: M6 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$M6_DIR/m6.out" >&2 || true
  cat "$M6_DIR/m6.out" >&2 || true
  exit 1
fi
if grep -q '"value":"zzz"' "$M6_DIR/m6.out"; then
  echo "test: M6 cancelled dir-filter still sent a request" >&2
  grep 'window_request .*op=dir' "$M6_DIR/m6.out" >&2 || true
  exit 1
fi
M6_WORK="$M6_WORK" node - "$M6_DIR/m6.out" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const work = process.env.M6_WORK
const wesc = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { reqs: [], prompts: [], listings: [], statuses: [] }
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = {
        line,
        reqs: pending.reqs,
        prompts: pending.prompts,
        listings: pending.listings,
        statuses: pending.statuses,
      }
      pending = { reqs: [], prompts: [], listings: [], statuses: [] }
    }
  }
}
function fail(msg) { console.error('test: M6 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function listing(n) {
  const ls = step(n).listings
  if (!ls.length) fail('step ' + n + ' has no service_listing line')
  const l = ls[ls.length - 1]
  const sort = (l.match(/ sort=([^ ]*) filter=/) || [])[1]
  const filter = (l.match(/ filter=(.*)$/) || [])[1]
  const entries = Number((l.match(/ entries=(\d+)/) || [])[1])
  const nlines = Number((l.match(/ lines=(\d+)/) || [])[1])
  return { sort, filter, entries, lines: nlines, raw: l }
}
function req(n, re) {
  if (!step(n).reqs.some(r => re.test(r)))
    fail('step ' + n + ' missing request ' + re + ' in ' + JSON.stringify(step(n).reqs))
}
function prompt(n, re) {
  if (!step(n).prompts.some(p => re.test(p)))
    fail('step ' + n + ' missing host_prompt ' + re + ' in ' + JSON.stringify(step(n).prompts))
}
function status(n, re) {
  if (!step(n).statuses.some(s => re.test(s)))
    fail('step ' + n + ' missing host_status ' + re + ' in ' + JSON.stringify(step(n).statuses))
}
function eq(got, want, msg) {
  if (got !== want)
    fail(msg + ': got ' + JSON.stringify(got) + ' want ' + JSON.stringify(want))
}
{
  const l = listing(1)
  eq(l.sort, 'time-desc', 'initial listing sort')
  eq(l.filter, '', 'initial listing filter')
  eq(l.entries, 4, 'initial listing entries')
  eq(l.lines, 4, 'initial listing lines')
  status(1, new RegExp('status: Dir ' + wesc))
}
req(3, /"action":"sort","value":"size","view":"view-\d+"/)
eq(listing(3).sort, 'size-asc', 'key s s sort size')
status(3, new RegExp('status: Dir ' + wesc))
req(4, /"action":"sort","value":"name","view":"view-\d+"/)
eq(listing(4).sort, 'name-asc', 'key s n sort back to name')
prompt(5, new RegExp('kind=dir-filter target=' + wesc + ' session= text="" event=open$'))
status(5, /Host prompt \[dir-filter\]/)
prompt(6, /kind=dir-filter .*text="txt" event=edit$/)
prompt(7, /kind=dir-filter .*text="tx" event=edit$/)
prompt(8, /kind=dir-filter .*text="txt" event=edit$/)
prompt(9, /kind=dir-filter .*text="txt" event=submit$/)
req(9, /"action":"filter","value":"txt","view":"view-\d+"/)
{
  const l = listing(9)
  eq(l.filter, 'txt', 'filter submit listing filter')
  eq(l.entries, 2, 'filter submit listing entries')
  eq(l.lines, 2, 'filter submit listing lines')
  eq(l.sort, 'name-asc', 'filter submit keeps sort')
}
status(9, new RegExp('status: Dir ' + wesc + '  Filter: txt'))
prompt(10, /kind=dir-filter .*text="txt" event=open$/)
prompt(11, /kind=dir-filter .*text="tx" event=edit$/)
prompt(12, /kind=dir-filter .*text="t" event=edit$/)
prompt(13, /kind=dir-filter .*text="" event=edit$/)
prompt(14, /kind=dir-filter .*text="" event=submit$/)
req(14, /"action":"filter","value":"","view":"view-\d+"/)
{
  const l = listing(14)
  eq(l.filter, '', 'empty filter submit clears listing filter')
  eq(l.entries, 4, 'empty filter submit entries')
  eq(l.lines, 4, 'empty filter submit lines')
}
status(14, new RegExp('^info host_status text="status: Dir ' + wesc + '" theme=dark$'))
prompt(15, /kind=dir-filter .*text="" event=open$/)
prompt(16, /kind=dir-filter .*text="zzz" event=edit$/)
prompt(17, /kind=dir-filter .*text="zzz" event=cancel$/)
if (step(17).reqs.some(r => /op=dir /.test(r)))
  fail('Escape cancel sent a dir request')
req(18, /"action":"filter","value":"parser"/)
{
  const l = listing(18)
  eq(l.filter, 'parser', 'script dir filter parser')
  eq(l.entries, 1, 'script dir filter parser entries')
  eq(l.lines, 1, 'script dir filter parser lines')
}
status(18, new RegExp('status: Dir ' + wesc + '  Filter: parser'))
req(19, /"action":"filter","value":"notes txt"/)
{
  const l = listing(19)
  eq(l.filter, 'notes txt', 'script dir filter multiword value')
  eq(l.entries, 0, 'script dir filter multiword entries')
  eq(l.lines, 1, 'script dir filter multiword empty line placeholder')
}
prompt(20, /kind=dir-filter .*text="notes txt" event=open$/)
prompt(21, /kind=dir-filter .*text="notes txt" event=cancel$/)
if (step(21).reqs.some(r => /op=dir /.test(r)))
  fail('Escape cancel on preloaded filter sent a dir request')
req(22, /"action":"filter","value":""/)
{
  const l = listing(22)
  eq(l.filter, '', 'script dir filter clears')
  eq(l.entries, 4, 'script dir filter clear entries')
  eq(l.lines, 4, 'script dir filter clear lines')
}
req(23, /"action":"sort","value":"size"/)
eq(listing(23).sort, 'size-asc', 'script dir sort size')
status(23, new RegExp('status: Dir ' + wesc))
req(24, /"action":"sort","value":"name"/)
eq(listing(24).sort, 'name-asc', 'script dir sort name')
status(24, new RegExp('status: Dir ' + wesc))
NODE
check_ppm_ink "$M6_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$M6_STEPS/step-05.ppm" 800 400 100
check_ppm_ink "$M6_STEPS/step-09.ppm" 800 400 100
check_ppm_ink "$M6_STEPS/step-18.ppm" 800 400 50
check_ppm_ink "$M6_STEPS/step-24.ppm" 800 400 100
check_ppm_ink "$M6_DIR/m6.ppm" 800 400 100
grep -q "^info host_dir_tab pane=pane-[0-9][0-9]* index=0 title=\"Dir $M6_WORK\" label=\"$M6_WORK\" icon=dir cells=[0-9][0-9]* active=1$" "$M6_DIR/m6.out" || {
  echo "test: M6 Dir tab icon/log missing" >&2
  grep 'host_dir_tab' "$M6_DIR/m6.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=25 .*command=click-tab 1 .*active_kind=external-stream' "$M6_DIR/m6.out" || {
  echo "test: M6 click-tab 1 did not select Code tab" >&2
  grep '^info script_step index=25' "$M6_DIR/m6.out" >&2 || true
  exit 1
}
grep -q "^info script_step index=26 .*command=click-tab 0 .*active_kind=listing active_title=\"Dir $M6_WORK\"" "$M6_DIR/m6.out" || {
  echo "test: M6 click-tab 0 did not select Dir tab (icon width geometry)" >&2
  grep '^info script_step index=26' "$M6_DIR/m6.out" >&2 || true
  exit 1
}
[ "$(grep -cE '^info window_request .*op=tab .*fields="action":"select",("tab_id":"tab-[0-9]+"|"view":"view-[0-9]+")' "$M6_DIR/m6.out")" -ge 2 ] || {
  echo "test: M6 Dir tab pointer select requests missing" >&2
  grep '^info window_request .*op=tab' "$M6_DIR/m6.out" >&2 || true
  exit 1
}
node - "$M6_DIR/m6.out" "$M6_STEPS/step-01.ppm" <<'NODE'
const fs = require('fs')
const out = fs.readFileSync(process.argv[2], 'utf8')
const vp = out.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) { console.error('test: M6 missing viewport'); process.exit(1) }
const scale = +vp[1], cell = +vp[2], lh = +vp[3], top = +vp[4]
const b = fs.readFileSync(process.argv[3])
let p = 0
function tok() { while (b[p] <= 32) p++; const s = p; while (b[p] > 32) p++; return b.toString('ascii', s, p) }
if (tok() !== 'P6') throw new Error('bad PPM')
const w = +tok(), h = +tok()
tok(); p++
const d = b.subarray(p)
const margin = 8 * scale, slot = Math.round(2 * cell)
const tabsX = margin + 4 * scale + slot
const contentX = tabsX + Math.round(cell)
const iconSlot = Math.round(2 * cell)
let icon = 0
for (let y = top; y < top + lh - 1; y++)
  for (let x = contentX; x < contentX + iconSlot && x < w; x++) {
    const i = (y * w + x) * 3
    if (d[i] !== 8 || d[i + 1] !== 62 || d[i + 2] !== 85) icon++
  }
if (icon <= 0) {
  console.error('test: M6 Dir tab folder icon pixels missing')
  process.exit(1)
}
console.log('  M6 Dir tab folder icon pixels=' + icon + ' PASS')
NODE
if cmp -s "$M6_STEPS/step-03.ppm" "$M6_STEPS/step-04.ppm"; then
  echo "test: M6 dir key s s/s n sort chord PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-04.ppm" "$M6_STEPS/step-05.ppm"; then
  echo "test: M6 dir-filter prompt open PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-05.ppm" "$M6_STEPS/step-06.ppm"; then
  echo "test: M6 dir-filter prompt edit PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-08.ppm" "$M6_STEPS/step-09.ppm"; then
  echo "test: M6 dir-filter submit PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-09.ppm" "$M6_STEPS/step-14.ppm"; then
  echo "test: M6 dir-filter empty clear PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-18.ppm" "$M6_STEPS/step-19.ppm"; then
  echo "test: M6 multiword filter PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-19.ppm" "$M6_STEPS/step-22.ppm"; then
  echo "test: M6 filter clear PPM did not change" >&2
  exit 1
fi
if cmp -s "$M6_STEPS/step-22.ppm" "$M6_STEPS/step-23.ppm"; then
  echo "test: M6 script sort size PPM did not change" >&2
  exit 1
fi
if grep -Fq "$M6_TOKEN_VALUE" "$M6_DIR"/*.out "$M6_DIR"/*.err \
   "$M6_DIR"/svc.* "$M6_WORK"/*.txt "$M6_WORK"/parser.go \
   "$M6_WORK"/sub/util.go 2>/dev/null; then
  echo "test: M6 capability token leaked into output/log/workspace" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: M6 context died after host detach" >&2; exit 1; }
cat >"$M6_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"lifecycle","action":"status"}}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$M6_SOCK" --token-file "$M6_TOKEN" --role command \
  --session ses_m6_quit <"$M6_DIR/quit.jsonl" \
  >"$M6_DIR/quit.out" 2>"$M6_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: M6 service quit exit want 0 got $rc" >&2; cat "$M6_DIR/svc.err" >&2 || true; exit 1; }
[ ! -e "$M6_SOCK" ] && [ ! -e "$M6_TOKEN" ] || { echo "test: M6 service cleanup incomplete" >&2; exit 1; }
grep -q '"adapter":"fake-opencode"' "$M6_DIR/quit.out" || {
  echo "test: M6 lifecycle status missing fixture adapter" >&2
  cat "$M6_DIR/quit.out" >&2 || true
  exit 1
}
echo "test: PASS M6 Dir filter/sort prompt/keys/script/status/PPM under Weston"

