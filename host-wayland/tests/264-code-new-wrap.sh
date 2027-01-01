#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 264. New Code Session builtin draft/title prompt soft-wraps long input lines
# at the pane input display width: wrapped visual rows grow the input as much
# as the pane allows (no fixed 8-row cap), scrolling follows the visual cursor,
# stored draft text and newline structure stay unchanged, and PageUp/PageDown
# page by visual rows.
P264_DIR="$TMP/code-new-wrap264"
P264_RT="$P264_DIR/runtime"
P264_WORK="$P264_DIR/work"
P264_SOCK="$P264_RT/context.sock"
P264_TOKEN="$P264_RT/token"
P264_STEPS="$P264_DIR/steps"
mkdir -p "$P264_RT" "$P264_WORK" "$P264_STEPS"
chmod 700 "$P264_RT"
printf 'package parser\n' >"$P264_WORK/parser.go"

"$GO_WRAPPER" --service socket --runtime-dir "$P264_RT" --work "$P264_WORK" \
  --context-id ctx-host-prompt264 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$P264_DIR/svc.out" 2>"$P264_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$P264_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 264 service exited early" >&2
    cat "$P264_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$P264_SOCK" ] || {
  echo "test: 264 socket service did not appear" >&2
  cat "$P264_DIR/svc.err" >&2 || true
  exit 1
}
P264_TOKEN_VALUE=$(cat "$P264_TOKEN")

L1="LONG1-$(printf 'A%.0s' $(seq 1 1700))"
L2="LONG2-$(printf 'B%.0s' $(seq 1 300))"
cat >"$P264_DIR/steps.txt" <<EOF
focus ses_main
key N
text $L1
key A-j
text $L2
key Home
key Page_Down
key Page_Up
key Escape
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$P264_SOCK" --token-file "$P264_TOKEN" \
  --role edit --work "$P264_WORK" --no-syntax --exit-after-ready \
  --script "$P264_DIR/steps.txt" --width 800 --height 400 \
  --ppm-step-dir "$P264_STEPS" --ppm "$P264_DIR/run.ppm" \
  >"$P264_DIR/run.out" 2>"$P264_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 264 host exited $rc" >&2
  cat "$P264_DIR/run.out" "$P264_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$P264_DIR/run.err" || {
  echo "test: 264 host missing ready stage" >&2
  cat "$P264_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$P264_DIR/run.out"; then
  echo "test: 264 host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$P264_DIR/run.out" >&2 || true
  exit 1
fi

printf '%s\n' '{"id":"v","op":"view"}' >"$P264_DIR/q.jsonl"
"$AGENT_CLI" --socket "$P264_SOCK" --token-file "$P264_TOKEN" \
  --role command --session ses_wrap264_query <"$P264_DIR/q.jsonl" \
  >"$P264_DIR/q.out" 2>"$P264_DIR/q.err"

node - "$P264_DIR/run.out" "$P264_DIR/q.out" "$L1" "$L2" <<'NODE'
const fs = require('fs')
const [ outFile, queryFile, L1, L2 ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
function fail(m) { console.error('test: 264 ' + m); process.exit(1) }
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=(-?[0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
const steps = {}
let pending = { panels: [], pages: [], codeNew: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_prompt_page ')) pending.pages.push(line)
  else if (line.startsWith('info code_new ')) pending.codeNew.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) { steps[Number(m[1])] = { ...pending }; pending = { panels: [], pages: [], codeNew: [] } }
  }
}
function step(n) { if (!steps[n]) fail('missing step ' + n); return steps[n] }
function panelOf(n) {
  const p = step(n).panels.filter(l => l.includes('kind=code-new ')).pop()
  if (!p) fail('missing code-new panel at step ' + n + ': ' + JSON.stringify(step(n).panels))
  return p
}
const p2 = panelOf(2), p3 = panelOf(3), p5 = panelOf(5)
const p6 = panelOf(6), p7 = panelOf(7), p8 = panelOf(8)
const cols = field(p2, 'input_cols')
const maxRows = field(p2, 'input_max_rows')
if (!(cols > 20 && maxRows > 8 && field(p2, 'input_rows') === 1 &&
      field(p2, 'wrap_rows') === 1 && field(p2, 'input_scroll') === 0))
  fail('code-new empty input geometry mismatch: ' + p2)
const rows1 = Math.ceil(L1.length / cols)
const rows2 = Math.ceil(L2.length / cols)
const total = rows1 + rows2
if (!(rows1 > maxRows && total > maxRows))
  fail('test text not wide enough for wrap scroll: cols=' + cols +
       ' rows1=' + rows1 + ' total=' + total + ' max=' + maxRows)
const vis1 = Math.min(rows1, maxRows)
if (!(field(p3, 'input_rows') === vis1 && field(p3, 'wrap_rows') === rows1 &&
      field(p3, 'input_cols') === cols && field(p3, 'input_line') === rows1 - 1 &&
      field(p3, 'input_scroll') === rows1 - vis1))
  fail('single long line wrap mismatch: ' + p3 + ' want rows=' + vis1 +
       ' cols=' + cols)
const visT = Math.min(total, maxRows)
if (!(field(p5, 'input_rows') === visT && field(p5, 'wrap_rows') === total &&
      field(p5, 'input_line') === total - 1 &&
      field(p5, 'input_scroll') === total - visT))
  fail('multiline wrap mismatch: ' + p5 + ' want total=' + total +
       ' rows=' + visT)
if (!(field(p6, 'input_rows') === visT && field(p6, 'wrap_rows') === total &&
      field(p6, 'input_line') === 0 && field(p6, 'input_scroll') === 0))
  fail('Home wrapped viewport mismatch: ' + p6)
const page = visT > 1 ? visT - 1 : 1
const pageScroll = Math.min(page, total - visT)
if (!(field(p7, 'input_rows') === visT && field(p7, 'wrap_rows') === total &&
      field(p7, 'input_line') === page &&
      field(p7, 'input_scroll') === pageScroll))
  fail('PageDown wrapped viewport mismatch: ' + p7 + ' want scroll=' + pageScroll +
       ' line=' + page)
if (!(field(p8, 'input_rows') === visT && field(p8, 'wrap_rows') === total &&
      field(p8, 'input_line') === 0 && field(p8, 'input_scroll') === 0))
  fail('PageUp wrapped viewport mismatch: ' + p8)
const pg7 = step(7).pages.find(l => l.includes('seq=Page_Down '))
if (!pg7 || !pg7.includes('kind=code-new ') || !pg7.includes('moved=1 ') ||
    field(pg7, 'from_line') !== 0 || field(pg7, 'to_line') !== page ||
    field(pg7, 'page') !== page || field(pg7, 'wrap_rows') !== total)
  fail('code-new wrapped PageDown log mismatch: ' + JSON.stringify(step(7).pages))
const q = fs.readFileSync(queryFile, 'utf8').trim().split('\n').map(l => JSON.parse(l))
const vres = q.find(x => x.id === 'v')
if (!vres || !vres.ok) fail('service view query failed')
const cns = vres.view.views.filter(e => e.kind === 'builtin' && e.surface === 'code-new')
if (cns.length !== 1) fail('code-new view count=' + cns.length + ' want 1')
if (cns[0].builtin.draft !== L1 + '\n' + L2)
  fail('stored draft changed by display wrapping')
console.log('  code-new draft wrap rows/scroll/page/stored-text PASS')
NODE

if grep -Fq "$P264_TOKEN_VALUE" "$P264_DIR"/*.out "$P264_DIR"/*.err \
     "$P264_DIR"/svc.out "$P264_DIR"/svc.err; then
  echo "test: 264 host/service log leaked token" >&2
  exit 1
fi

echo "test: PASS code-new prompt wrapping"
