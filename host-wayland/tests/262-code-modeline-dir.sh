#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 262. Code / New Code modeline directory label is a clickable path like other
# modeline directories:
# - hovering a directory path token shows the redacted command overlay
#   "open link" (draw text carries the absolute target) and hand cursor;
# - clicking the token logs modeline_dir_click navigate and sends open-dir for
#   exactly that path (no focus-pane fallback), switching the pane to Dir;
# - the same works for a second Code session created from the work directory;
# - safe logs keep paths/tokens redacted.

D262="$TMP/code-ml-dir"
D262_HOME="$D262/home"
D262_WORK="$D262_HOME/proj"
D262_RT="$D262/runtime"
D262_SOCK="$D262_RT/context.sock"
D262_TOKEN="$D262_RT/token"
D262_SECRET="D262_CODE_DIR_SECRET_5d1e"
mkdir -p "$D262_RT" "$D262_WORK/sub"
chmod 700 "$D262_RT"
printf 'sub file\n' >"$D262_WORK/sub/x.txt"
printf 'note\n' >"$D262_WORK/note.txt"
printf '{"type":"server.connected","data":{}}\n' >"$D262/fixture.jsonl"

HOME="$D262_HOME" TRICH_SECRET_TOKEN="$D262_SECRET" API_KEY="$D262_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D262_RT" --work "$D262_WORK" \
  --context-id ctx-host-code-ml-dir --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D262/fixture.jsonl" \
  >"$D262/svc.out" 2>"$D262/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D262_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test 262: service exited early" >&2
    cat "$D262/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D262_SOCK" ] || {
  echo "test 262: service socket missing" >&2
  cat "$D262/svc.err" >&2 || true
  exit 1
}
D262_TOKEN_VALUE=$(cat "$D262_TOKEN")

run_host() {
  r_name=$1
  r_script=$2
  shift 2
  set +e
  HOME="$D262_HOME" TRICH_SECRET_TOKEN="$D262_SECRET" API_KEY="$D262_SECRET" \
    XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
    --socket "$D262_SOCK" --token-file "$D262_TOKEN" --role edit \
    --work "$D262_WORK" --exit-after-ready --script "$r_script" \
    --width 800 --height 400 --no-syntax "$@" \
    >"$D262/$r_name.out" 2>"$D262/$r_name.err"
  r_rc=$?
  set -e
  if [ "$r_rc" -ne 0 ]; then
    echo "test 262: host $r_name exited $r_rc" >&2
    cat "$D262/$r_name.out" "$D262/$r_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D262/$r_name.err" || {
    echo "test 262: host $r_name missing ready stage" >&2
    cat "$D262/$r_name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D262/$r_name.out"; then
    echo "test 262: host $r_name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$D262/$r_name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$D262/$r_name.out"; then
    echo "test 262: host $r_name saw failed service response" >&2
    grep '^info service_response .*ok=0' "$D262/$r_name.out" >&2 || true
    exit 1
  fi
}

cat >"$D262/probe.txt" <<'EOF'
open-dir .
command run code
key Enter
key Escape
pointer-move 10 10
EOF
run_host probe "$D262/probe.txt"
D262_LABEL="~/proj" node - "$D262/probe.out" "$D262/code.txt" "$D262/new.txt" <<'NODE'
const fs = require('fs')
const [ outFile, codeScript, newScript ] = process.argv.slice(2)
const text = fs.readFileSync(outFile, 'utf8')
function fail(m) { console.error('test 262 setup: ' + m); process.exit(1) }
const ml = text.split('\n').find(l => l.startsWith('info host_modeline ') &&
  / surface=code /.test(l) && / source=modeline$/.test(l))
if (!ml) fail('missing Code modeline geometry')
function kv(l, k) { const m = l.match(new RegExp(' ' + k + '=(-?[0-9.]+)')); return m ? Number(m[1]) : NaN }
function sv(l, k) { const m = l.match(new RegExp(' ' + k + '="([^"]*)"')); return m ? m[1] : '' }
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+)/)
if (!vp) fail('missing viewport')
const cell = Number(vp[4])
const dx = kv(ml, 'dir_x'), dy = kv(ml, 'dir_y'), dh = kv(ml, 'dir_h'), dw = kv(ml, 'dir_w')
if (!(dx > 0 && dw > 0 && dh > 0)) fail('Code modeline label path geometry missing: ' + ml)
const label = process.env.D262_LABEL
let col = 0, tokCol = -1, tokWidth = 0
for (let i = 0; i < label.length;) {
  if (label[i] === '/') { i++; col++; continue }
  let j = i
  while (j < label.length && label[j] !== '/') j++
  const name = label.slice(i, j)
  if (name === 'proj') { tokCol = col; tokWidth = j - i }
  col += j - i
  i = j
}
if (tokCol < 0) fail('proj token missing in label ' + label)
const x = (dx + (tokCol + tokWidth / 2) * cell).toFixed(3)
const y = (dy + dh / 2).toFixed(3)
fs.writeFileSync(codeScript, [
  'open-dir .',
  'command run code',
  'key Enter',
  'key Escape',
  'pointer-move ' + x + ' ' + y,
  'cursor-probe ' + x + ' ' + y,
  'click-at ' + x + ' ' + y,
].join('\n') + '\n')
fs.writeFileSync(newScript, [
  'open-dir .',
  'code-new Draft Dir',
  'pointer-move ' + x + ' ' + y,
  'cursor-probe ' + x + ' ' + y,
  'click-at ' + x + ' ' + y,
].join('\n') + '\n')
NODE
run_host code "$D262/code.txt"
run_host new "$D262/new.txt"
node - "$D262/code.out" "$D262/new.out" "$D262_WORK" "$D262_HOME" "$D262_SECRET" <<'NODE'
const fs = require('fs')
const [ codeFile, newFile, work, home, secret ] = process.argv.slice(2)
function fail(m) { console.error('test 262: ' + m); process.exit(1) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
function check(name, file) {
  const text = fs.readFileSync(file, 'utf8')
  const lines = text.split('\n')
  function has(re, what) { if (!lines.some(l => re.test(l))) fail(name + ' ' + what + ' missing') }
  function hasN(re, n, what) {
    const got = lines.filter(l => re.test(l)).length
    if (got !== n) fail(name + ' ' + what + ' expected ' + n + ' got ' + got)
  }
  has(/^info host_tooltip visible=1 kind=command text="open link" /,
      'code dir token hover open link command')
  has(/^info host_cursor kind=pointer .* source=probe /, 'hand cursor')
  if (lines.some(l => /^info host_tooltip .* text="focus pane"/.test(l)))
    fail(name + ' dir token hover showed focus pane')
  if (lines.some(l => /^info host_modeline_pointer action=/.test(l)))
    fail(name + ' dir token click fell through to modeline focus/noop')
  has(/^info host_modeline_dir_click action=navigate source=pointer pane=pane-[0-9]+ view="view-[0-9]+" segment=[0-9]+ label="proj" target_hash=[0-9a-f]+ path_len=[0-9]+ ok=1 response_ok=1 code= reason=$/,
      'dir segment navigate log')
  has(new RegExp('^info window_request .* op=open-dir .* fields="path":"' + esc(work) + '","replace":true$'),
      'open-dir request for clicked segment')
  const clickIdx = name === 'code' ? 7 : 5;
  has(new RegExp('^info script_step index=' + clickIdx + ' command=click-at .* active_kind=listing active_title="Dir /'),
      'clicked path switched pane to Dir')
  for (const l of lines) {
    if (!l.startsWith('info host_tooltip ')) continue
    if (l.includes(work) || l.includes(home) || l.includes(secret))
      fail(name + ' host_tooltip leaked path/secret: ' + l)
    if (/text="[^"]*\//.test(l))
      fail(name + ' host_tooltip text carried a path: ' + l)
  }
  if (text.includes(secret)) fail(name + ' output leaked secret')
}
check('code', codeFile)
check('new', newFile)
const codeText = fs.readFileSync(codeFile, 'utf8')
const newText = fs.readFileSync(newFile, 'utf8')
if (!/mode_key=code /.test(codeText)) fail('code run missing code modeline')
if (!/mode_key=code /.test(newText))
  fail('second Code run missing code modeline')
NODE
for f in "$D262"/*.out "$D262"/*.err "$D262"/svc.*; do
  [ -f "$f" ] || continue
  if grep -Fq "$D262_TOKEN_VALUE" "$f"; then
    echo "test 262: token leaked into $f" >&2
    exit 1
  fi
done
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS 262 Code/Code-new modeline dir label clickable paths open dirs"
