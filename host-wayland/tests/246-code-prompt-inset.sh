#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 246. Focused Code prompt/steer reserves real layout rows instead of painting
# over the transcript. Opening the prompt shrinks the service transcript
# viewport so the newest message stays above the panel, multiline growth
# reserves more rows, and closing restores the full viewport. Prompt draft and
# canonical state contracts stay unchanged; no content/token leaks in logs.
CI_DIR="$TMP/code-prompt-inset"
CI_RUNTIME="$CI_DIR/runtime"
CI_WORK="$CI_DIR/work"
CI_SOCK="$CI_RUNTIME/context.sock"
CI_TOKEN="$CI_RUNTIME/token"
mkdir -p "$CI_RUNTIME" "$CI_WORK"
chmod 700 "$CI_RUNTIME"
printf '{"type":"server.connected","data":{}}\n' >"$CI_DIR/empty.events.jsonl"

"$GO_WRAPPER" --service socket --runtime-dir "$CI_RUNTIME" \
  --work "$CI_WORK" --context-id ctx-code-prompt-inset --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CI_DIR/svc.out" 2>"$CI_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CI_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 246 service exited early" >&2
    cat "$CI_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CI_SOCK" ] || {
  echo "test: 246 socket service did not appear" >&2
  cat "$CI_DIR/svc.err" >&2 || true
  exit 1
}

cat >"$CI_DIR/script.txt" <<'EOS'
focus ses_main
key Enter
text draft
key A-j
text second line
key Escape
EOS

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${CI_WL_DISPLAY:-wayland-test}" \
  timeout 40 "$BIN" --socket "$CI_SOCK" --token-file "$CI_TOKEN" \
  --role edit --work "$CI_WORK" --no-syntax --exit-after-ready \
  --script "$CI_DIR/script.txt" --width 800 --height 200 \
  >"$CI_DIR/host.out" 2>"$CI_DIR/host.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 246 host exited $rc" >&2
  cat "$CI_DIR/host.out" "$CI_DIR/host.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$CI_DIR/host.err" || {
  echo "test: 246 host missing ready stage" >&2
  cat "$CI_DIR/host.err" >&2 || true
  exit 1
}

CI_DIR="$CI_DIR" CI_TOKEN="$CI_TOKEN" node - "$CI_DIR/host.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 246 ' + m); process.exit(1) }
const insets = lines.filter(l => l.startsWith('info host_code_inset '))
const reqs = lines.filter(l => l.startsWith('info window_request ') && / op=view-inset /.test(l))
const panels = lines.filter(l => l.startsWith('info host_prompt_panel ') &&
  / kind=code-prompt /.test(l) && / title="Code Prompt"/.test(l))
const panes = lines.filter(l => l.startsWith('info service_pane ') && / pane=pane-0 /.test(l))
const viewport = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = viewport.match(/line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vm) fail('missing viewport geometry')
const lineH = Number(vm[1])
const fields = (l, name) => {
  const m = l.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[1]) : NaN
}
if (reqs.length !== 3)
  fail('expected 3 view-inset requests (open 2, multiline 3, close 0), got ' + JSON.stringify(reqs))
if (!/fields="pane":"pane-0","rows":2$/.test(reqs[0])) fail('open inset rows=2 missing: ' + reqs[0])
if (!/fields="pane":"pane-0","rows":3$/.test(reqs[1])) fail('multiline inset rows=3 missing: ' + reqs[1])
if (!/fields="pane":"pane-0","rows":0$/.test(reqs[2])) fail('close inset rows=0 missing: ' + reqs[2])
if (insets.length !== 3 ||
    !insets[0].includes('pane=pane-0 rows=2') ||
    !insets[1].includes('pane=pane-0 rows=3') ||
    !insets[2].includes('pane=pane-0 rows=0'))
  fail('host_code_inset transitions wrong: ' + JSON.stringify(insets))

const p2 = panels.find(l => / inset=2 content_rows=6 /.test(l))
const p3 = panels.find(l => / inset=3 content_rows=5 /.test(l))
if (!p2) fail('two-row prompt panel geometry missing: ' + JSON.stringify(panels))
if (!p3) fail('three-row multiline prompt panel geometry missing: ' + JSON.stringify(panels))
for (const [p, rows] of [[p2, 6], [p3, 5]]) {
  const cy = fields(p, 'content_y'), y = fields(p, 'y'), ch = fields(p, 'content_rows')
  if (ch !== rows) fail('content_rows mismatch: ' + p)
  if (Math.abs((cy + ch * lineH) - y) > 1)
    fail('transcript viewport does not end at prompt top: ' + p)
  if (!/ content_shift=0 /.test(p)) fail('Code prompt should reserve rows, not shift down: ' + p)
  if (!/ anchor=pane /.test(p)) fail('tall transcript prompt must pin pane bottom: ' + p)
}

// Service transcript scroll moves back by exactly the reserved rows: before the
// prompt the pane is bottom-pinned, after open +2 rows, after multiline +3,
// and after close it returns to the original bottom.
const starts = panes.map(l => fields(l, 'first_line')).filter(n => !Number.isNaN(n))
if (starts.length < 5) fail('missing service_pane checkpoints: ' + JSON.stringify(starts))
const before = starts[starts.length - 4]
const opened = starts[starts.length - 3]
const multiline = starts[starts.length - 2]
const closed = starts[starts.length - 1]
if (opened !== before + 2) fail(`open scroll ${opened} != before ${before}+2`)
if (multiline !== before + 3) fail(`multiline scroll ${multiline} != before ${before}+3`)
if (closed !== before) fail(`close scroll ${closed} != before ${before}`)

// Prompt draft survives multiline growth and closing cancels cleanly.
if (!lines.some(l => /^info host_prompt active=1 kind=code-prompt .*event=edit/.test(l)))
  fail('prompt edit event missing')
if (!lines.some(l => /^info host_prompt active=1 kind=code-prompt .*event=cancel/.test(l)))
  fail('prompt cancel event missing')
const token = fs.readFileSync(process.env.CI_TOKEN, 'utf8').trim()
if (token && lines.some(l => l.includes(token)))
  fail('log leaked capability token')
console.log('  Code prompt inset layout/scroll/close assertions PASS')
NODE

# Negotiated windowed view v2 follows the same effective viewport and clears
# the inset identically.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${CI_WL_DISPLAY:-wayland-test}" \
  timeout 40 "$BIN" --socket "$CI_SOCK" --token-file "$CI_TOKEN" \
  --role edit --work "$CI_WORK" --no-syntax --windowed-view --exit-after-ready \
  --script "$CI_DIR/script.txt" --width 800 --height 200 \
  >"$CI_DIR/host-windowed.out" 2>"$CI_DIR/host-windowed.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 246 windowed host exited $rc" >&2
  cat "$CI_DIR/host-windowed.out" "$CI_DIR/host-windowed.err" >&2 || true
  exit 1
}
grep -q 'op=view-inset .*fields="pane":"pane-0","rows":2$' "$CI_DIR/host-windowed.out" || {
  echo "test: 246 windowed open inset missing" >&2
  exit 1
}
grep -q 'op=view-inset .*fields="pane":"pane-0","rows":3$' "$CI_DIR/host-windowed.out" || {
  echo "test: 246 windowed multiline inset missing" >&2
  exit 1
}
grep -q 'op=view-inset .*fields="pane":"pane-0","rows":0$' "$CI_DIR/host-windowed.out" || {
  echo "test: 246 windowed close inset missing" >&2
  exit 1
}
grep -q '^info host_prompt_panel .*kind=code-prompt .*inset=2 content_rows=6 ' "$CI_DIR/host-windowed.out" || {
  echo "test: 246 windowed prompt geometry missing" >&2
  exit 1
}

echo "test: PASS 246 Code prompt reserves transcript rows (open/multiline/close/legacy/windowed)"
