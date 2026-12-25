#!/bin/sh
# weight: 5000 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# Host feedback acceptance pass:
#  1) no 28px custom top bar (content starts at row 0), tab-strip drag affordance;
#  2) local C-x C-c exits the host while the service survives;
#  3) Trich-like C-x C-j parent sends one combined open-dir + reveal;
#  4) Dir > viewport selection follows viewport for n/p/select/reveal (legacy +
#     windowed) without redundant host view-scroll;
#  5) close tab command closes only the tab; C-x k is close buffer (covered in
#     the close-buffer section), C-x C-p prev/next-tab command, A-1..A-9 select tabs,
#     command table entries, empty+last-tab 0-tab close/bar safety, modified close safety.
FB_DIR="$TMP/hostfb"
FB_RUNTIME="$FB_DIR/runtime"
FB_WORK="$FB_DIR/work"
FB_SOCK="$FB_RUNTIME/context.sock"
FB_TOKEN="$FB_RUNTIME/token"
FB_FIXTURE="$FB_DIR/empty.events.jsonl"
mkdir -p "$FB_RUNTIME" "$FB_WORK/sub" "$FB_WORK/many"
chmod 700 "$FB_RUNTIME"
printf '{"type":"server.connected","data":{}}\n' >"$FB_FIXTURE"
printf 'package parser\n' >"$FB_WORK/parser.go"
printf 'notes\n' >"$FB_WORK/notes.txt"
printf 'package sub\n' >"$FB_WORK/sub/util.go"
i=0
while [ "$i" -le 120 ]; do
  printf 'f%03d\n' "$i" >"$FB_WORK/many/$(printf 'f%03d.txt' "$i")"
  i=$((i + 1))
done

"$GO_WRAPPER" --service socket --runtime-dir "$FB_RUNTIME" \
  --work "$FB_WORK" --context-id ctx-host-fb --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$FB_FIXTURE" \
  >"$FB_DIR/svc.out" 2>"$FB_DIR/svc.err" &
FB_PID=$!
i=0
while [ ! -S "$FB_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$FB_PID" 2>/dev/null; then
    echo "test: host feedback service exited early" >&2
    cat "$FB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FB_SOCK" ] || {
  echo "test: host feedback service socket missing" >&2
  cat "$FB_DIR/svc.err" >&2 || true
  exit 1
}
FB_TOKEN_VALUE=$(cat "$FB_TOKEN")

run_fb_host_at() {
  fb_sock=$1
  fb_token=$2
  fb_name=$3
  fb_role=$4
  shift 4
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --socket "$fb_sock" --token-file "$fb_token" \
    --role "$fb_role" --width 800 --height 400 "$@" \
    >"$FB_DIR/$fb_name.out" 2>"$FB_DIR/$fb_name.err"
  fb_rc=$?
  set -e
  if [ "$fb_rc" -ne 0 ]; then
    echo "test: host feedback $fb_name exited $fb_rc" >&2
    cat "$FB_DIR/$fb_name.out" "$FB_DIR/$fb_name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$FB_DIR/$fb_name.err" || {
    echo "test: host feedback $fb_name missing ready stage" >&2
    cat "$FB_DIR/$fb_name.err" >&2 || true
    exit 1
  }
}
run_fb_host() {
  fb_name=$1
  shift
  run_fb_host_at "$FB_SOCK" "$FB_TOKEN" "$fb_name" edit "$@"
}

# ---- 1. C-x C-c exits the host locally; the service/socket/token survive.
cat >"$FB_DIR/exit-editable.txt" <<'EOF'
open-file notes.txt 1 1
key C-x
key C-c
EOF
run_fb_host exit-editable --script "$FB_DIR/exit-editable.txt"
cat >"$FB_DIR/exit-dir.txt" <<'EOF'
open-dir .
key C-x
key C-c
EOF
run_fb_host exit-dir --script "$FB_DIR/exit-dir.txt"
cat >"$FB_DIR/exit-ro.txt" <<'EOF'
key C-x
key C-c
EOF
run_fb_host_at "$FB_SOCK" "$FB_TOKEN" exit-ro read-only \
  --script "$FB_DIR/exit-ro.txt"
run_fb_host exit-sendkey --send-key C-x --send-key C-c
for fb_name in exit-editable exit-dir exit-ro exit-sendkey; do
  [ "$(grep -c '^info host_exit reason=key seq="C-x C-c"$' "$FB_DIR/$fb_name.out")" -eq 1 ] || {
    echo "test: host feedback $fb_name missing host_exit log" >&2
    grep '^info host_exit ' "$FB_DIR/$fb_name.out" >&2 || true
    cat "$FB_DIR/$fb_name.out" >&2 || true
    exit 1
  }
  if grep -q '^info host_detach ' "$FB_DIR/$fb_name.out"; then
    echo "test: host feedback $fb_name detached instead of exiting on C-x C-c" >&2
    exit 1
  fi
  if grep -q 'read_only_view' "$FB_DIR/$fb_name.out"; then
    echo "test: host feedback $fb_name C-x C-c reached read_only_view" >&2
    grep 'read_only_view' "$FB_DIR/$fb_name.out" >&2 || true
    exit 1
  fi
  if [ "$fb_name" != exit-ro ] && grep -q 'capability_denied\|response_ok=0' "$FB_DIR/$fb_name.out"; then
    echo "test: host feedback $fb_name C-x C-c fell through to service key" >&2
    grep 'capability_denied\|response_ok=0' "$FB_DIR/$fb_name.out" >&2 || true
    exit 1
  fi
  if grep -q 'window_event type=apply .*event=\["key","C-[xc]"\]' "$FB_DIR/$fb_name.out"; then
    echo "test: host feedback $fb_name sent C-x/C-c service key event" >&2
    grep 'window_event type=apply' "$FB_DIR/$fb_name.out" >&2 || true
    exit 1
  fi
  kill -0 "$FB_PID" 2>/dev/null || {
    echo "test: host feedback service died after $fb_name" >&2
    exit 1
  }
  [ -S "$FB_SOCK" ] && [ -f "$FB_TOKEN" ] || {
    echo "test: host feedback service socket/token removed after $fb_name" >&2
    exit 1
  }
done
grep -q '^info script_step index=3 .*active_kind=editable active_title="notes.txt"' "$FB_DIR/exit-editable.out" || {
  echo "test: host feedback exit-editable did not exit from editable" >&2
  grep '^info script_step ' "$FB_DIR/exit-editable.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=3 .*active_kind=listing active_title="Dir '"$FB_WORK"'"' "$FB_DIR/exit-dir.out" || {
  echo "test: host feedback exit-dir did not exit from Dir" >&2
  grep '^info script_step ' "$FB_DIR/exit-dir.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=2 .*active_kind=listing' "$FB_DIR/exit-ro.out" || {
  echo "test: host feedback exit-ro did not preserve listing focus" >&2
  grep '^info script_step ' "$FB_DIR/exit-ro.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info service_response .*code=capability_denied' "$FB_DIR/exit-ro.out")" -eq 1 ] || {
  echo "test: host feedback exit-ro sent an unexpected service request" >&2
  grep '^info service_response ' "$FB_DIR/exit-ro.out" >&2 || true
  exit 1
}
grep -q '^info window_event type=resize ' "$FB_DIR/exit-ro.out" || {
  echo "test: host feedback exit-ro missing initial resize event" >&2
  exit 1
}
run_fb_host reattach --exit-after-ready --ppm "$FB_DIR/reattach.ppm"
check_ppm_ink "$FB_DIR/reattach.ppm" 800 400 100
node - "$FB_DIR/reattach.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(msg) { console.error('test: host feedback viewport ' + msg); process.exit(1) }
const vp = lines.filter(l => l.startsWith('info viewport ')).pop()
if (!vp) fail('missing viewport log')
const m = vp.match(/cols=(\d+) rows=(\d+) scale=(\d+) cell=[0-9.]+ line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!m) fail('malformed viewport log: ' + vp)
const rows = Number(m[2]), scale = Number(m[3]), lineH = Number(m[4]), contentTop = Number(m[5]), statusTop = Number(m[6])
if (contentTop !== lineH) fail('content_top not top bar height: ' + vp)
if (statusTop !== 400 * scale) fail('status_top not H: ' + vp)
if (rows !== Math.floor((statusTop - contentTop) / lineH)) fail('rows not height minus top bar: ' + vp)
console.log('  host feedback viewport top minibuffer content_top=' + contentTop + ' rows=' + rows + ' PASS')
NODE
run_fb_host send-quit --exit-after-ready --send-quit --ppm "$FB_DIR/send-quit.ppm"
grep -q 'window_event type=apply .*event=\["command","quit"\]' "$FB_DIR/send-quit.out" || {
  echo "test: host feedback --send-quit did not send command quit" >&2
  grep 'window_event type=apply' "$FB_DIR/send-quit.out" >&2 || true
  exit 1
}
if grep -q '^info host_exit reason=key' "$FB_DIR/send-quit.out"; then
  echo "test: host feedback --send-quit unexpectedly used key exit path" >&2
  exit 1
fi
check_ppm_ink "$FB_DIR/send-quit.ppm" 800 400 100
kill -0 "$FB_PID" 2>/dev/null || {
  echo "test: host feedback service died after --send-quit" >&2
  exit 1
}

# Code surface C-x C-c on a fixture service with Code main/sub views.
FBC_DIR="$FB_DIR/code"
FBC_RUNTIME="$FBC_DIR/runtime"
FBC_WORK="$FBC_DIR/work"
FBC_SOCK="$FBC_RUNTIME/context.sock"
FBC_TOKEN="$FBC_RUNTIME/token"
mkdir -p "$FBC_RUNTIME" "$FBC_WORK"
chmod 700 "$FBC_RUNTIME"
printf 'package parser\n' >"$FBC_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$FBC_RUNTIME" \
  --work "$FBC_WORK" --context-id ctx-host-fb-code --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$FBC_DIR/svc.out" 2>"$FBC_DIR/svc.err" &
FBC_PID=$!
i=0
while [ ! -S "$FBC_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$FBC_PID" 2>/dev/null; then
    echo "test: host feedback Code service exited early" >&2
    cat "$FBC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FBC_SOCK" ] || {
  echo "test: host feedback Code service socket missing" >&2
  cat "$FBC_DIR/svc.err" >&2 || true
  exit 1
}
cat >"$FBC_DIR/exit-code.txt" <<'EOF'
focus ses_main
key C-x
key C-c
key y
EOF
run_fb_host_at "$FBC_SOCK" "$FBC_TOKEN" exit-code edit \
  --script "$FBC_DIR/exit-code.txt"
[ "$(grep -c '^info host_exit reason=key seq="C-x C-c"$' "$FB_DIR/exit-code.out")" -eq 1 ] || {
  echo "test: host feedback Code C-x C-c missing host_exit" >&2
  cat "$FB_DIR/exit-code.out" >&2 || true
  exit 1
}
grep -q '^info host_quit action=open kind=quit-busy .*source=key state=prompting' "$FB_DIR/exit-code.out" || {
  echo "test: host feedback Code C-x C-c missing busy agent prompt" >&2
  grep 'host_quit' "$FB_DIR/exit-code.out" >&2 || true
  exit 1
}
grep -q '^info script_step index=4 .*active_kind=external-stream active_title="Code: Fix parser"' "$FB_DIR/exit-code.out" || {
  echo "test: host feedback Code C-x C-c did not exit from Code" >&2
  grep '^info script_step ' "$FB_DIR/exit-code.out" >&2 || true
  exit 1
}
if grep -q 'window_event type=apply .*event=\["key","C-[xc]"\]\|^info host_detach ' "$FB_DIR/exit-code.out"; then
  echo "test: host feedback Code C-x C-c fell through or detached" >&2
  exit 1
fi
kill -0 "$FBC_PID" 2>/dev/null || {
  echo "test: host feedback Code service died after C-x C-c" >&2
  exit 1
}
run_fb_host_at "$FBC_SOCK" "$FBC_TOKEN" code-reattach edit \
  --exit-after-ready --ppm "$FBC_DIR/code-reattach.ppm"
check_ppm_ink "$FBC_DIR/code-reattach.ppm" 800 400 100
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$FBC_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$FBC_SOCK" --token-file "$FBC_TOKEN" --role command \
  --session ses_fb_code_quit <"$FBC_DIR/quit.jsonl" \
  >"$FBC_DIR/quit.out" 2>"$FBC_DIR/quit.err"
set +e
wait "$FBC_PID"
fb_qrc=$?
set -e
FBC_PID=""
[ "$fb_qrc" -eq 0 ] || {
  echo "test: host feedback Code service quit exit $fb_qrc" >&2
  exit 1
}
[ ! -e "$FBC_SOCK" ] && [ ! -e "$FBC_TOKEN" ] || {
  echo "test: host feedback Code service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host feedback C-x C-c local exit editable/Dir/Code/read-only/send-key/--send-quit"

# ---- 2. Trich-like C-x C-j parent: one combined open-dir + reveal request.
cat >"$FB_DIR/parent.txt" <<'EOF'
open-file sub/util.go 1 1
key C-x C-j
key C-x C-j
open-dir .
key C-x C-j
EOF
run_fb_host parent --exit-after-ready --script "$FB_DIR/parent.txt"
if grep -q 'response_ok=0' "$FB_DIR/parent.out"; then
  echo "test: host feedback parent script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$FB_DIR/parent.out" >&2 || true
  exit 1
fi
FB_WORK="$FB_WORK" node - "$FB_DIR/parent.out" <<'NODE'
const fs = require('fs')
const Path = require('path')
const work = process.env.FB_WORK
const parent = Path.dirname(work)
const escWork = work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const escParent = parent.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const steps = []
let pending = { reqs: [], listings: [] }
for (const l of lines) {
  if (l.startsWith('info window_request ')) pending.reqs.push(l)
  else if (l.startsWith('info service_listing ')) pending.listings.push(l)
  else if (l.startsWith('info script_step ')) {
    const m = l.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line: l, ...pending }
      pending = { reqs: [], listings: [] }
    }
  }
}
function fail(msg) { console.error('test: host feedback parent ' + msg); process.exit(1) }
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-6)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
one(steps[2].reqs, new RegExp('op=open-dir .*fields="path":"' + escWork + '/sub","replace":true,"reveal":"' + escWork + '/sub/util\\.go"$'), 'editable combined open-dir reveal')
none(steps[2].reqs, /op=dir .*"action":"reveal"/, 'editable no fallback reveal')
if (!steps[2].listings.some(l => l.includes(' path=' + work + '/sub ') && l.includes(' selection=' + work + '/sub/util.go ')))
  fail('editable parent reveal did not select sub/util.go')
if (!steps[2].line.includes('active_kind=listing active_title="Dir ' + work + '/sub"'))
  fail('editable parent did not open Dir sub')
one(steps[3].reqs, new RegExp('op=open-dir .*fields="path":"' + escWork + '","replace":true,"reveal":"' + escWork + '/sub"$'), 'Dir sub combined parent reveal')
none(steps[3].reqs, /op=dir .*"action":"reveal"/, 'Dir sub no fallback reveal')
if (!steps[3].listings.some(l => l.includes(' path=' + work + ' ') && l.includes(' selection=' + work + '/sub ')))
  fail('Dir sub parent reveal did not select sub in root')
if (!steps[3].line.includes('active_kind=listing active_title="Dir ' + work + '"'))
  fail('Dir sub parent did not open work root')
one(steps[5].reqs, new RegExp('op=open-dir .*fields="path":"' + escParent + '","replace":true,"reveal":"' + escWork + '"$'), 'Dir root parent open-dir parent')
none(steps[5].reqs, /op=dir .*"action":"reveal"/, 'Dir root parent no fallback reveal')
if (!steps[5].line.includes('active_kind=listing active_title="Dir ' + parent + '"'))
  fail('Dir root parent did not open parent directory')
console.log('  host feedback parent combined open-dir+reveal assertions PASS')
NODE

# ---- 3. Dir > viewport selection follows viewport for n/p/select/reveal.
cat >"$FB_DIR/prep-dir-follow.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"open-dir","path":"many","base":"workspace"}}
{"op":"raw","request":{"op":"dir","action":"sort","value":"name"}}
{"op":"raw","request":{"op":"dir","action":"select","index":39}}
{"op":"raw","request":{"op":"view-scroll","y":0}}
EOF
cat >"$FB_DIR/dir-follow.txt" <<'EOF'
key n
key p
dir select 9
key p
key n
dir reveal many/f110.txt
EOF
for fb_mode in legacy windowed; do
  if [ "$fb_mode" = windowed ]; then fb_mode_arg=--windowed-view; else fb_mode_arg=; fi
  node "$AGENT_CLI" --socket "$FB_SOCK" --token-file "$FB_TOKEN" --role command \
    --session "ses_fb_follow_$fb_mode" <"$FB_DIR/prep-dir-follow.jsonl" \
    >"$FB_DIR/prep-follow-$fb_mode.out" 2>"$FB_DIR/prep-follow-$fb_mode.err"
  grep -q '"ok":true' "$FB_DIR/prep-follow-$fb_mode.out" || {
    echo "test: host feedback follow prep $fb_mode failed" >&2
    cat "$FB_DIR/prep-follow-$fb_mode.out" "$FB_DIR/prep-follow-$fb_mode.err" >&2 || true
    exit 1
  }
  mkdir -p "$FB_DIR/follow-$fb_mode-steps"
  # shellcheck disable=SC2086
  run_fb_host "follow-$fb_mode" --exit-after-ready $fb_mode_arg \
    --script "$FB_DIR/dir-follow.txt" \
    --ppm-step-dir "$FB_DIR/follow-$fb_mode-steps" \
    --ppm "$FB_DIR/follow-$fb_mode.ppm"
  if grep -q 'response_ok=0' "$FB_DIR/follow-$fb_mode.out"; then
    echo "test: host feedback follow $fb_mode rejected an action" >&2
    grep 'script_step .*response_ok=0' "$FB_DIR/follow-$fb_mode.out" >&2 || true
    exit 1
  fi
done
FB_DIR="$FB_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.FB_DIR
function fail(msg) { console.error('test: host feedback follow ' + msg); process.exit(1) }
function readPPM(file) {
  const buf = fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  return { w, h, data: buf.subarray(pos) }
}
function countColor(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === color[0] && im.data[i + 1] === color[1] &&
          im.data[i + 2] === color[2]) n++
    }
  return n
}
const expect = [
  { n: 1, sel: 'many/f040.txt' },
  { n: 2, sel: 'many/f039.txt' },
  { n: 3, sel: 'many/f009.txt' },
  { n: 4, sel: 'many/f008.txt' },
  { n: 5, sel: 'many/f009.txt' },
  { n: 6, sel: 'many/f110.txt' },
]
for (const mode of [ 'legacy', 'windowed' ]) {
  const out = fs.readFileSync(path.join(dir, 'follow-' + mode + '.out'), 'utf8')
  const lines = out.split('\n')
  if (lines.some(l => l.startsWith('info window_request ') && /op=view-scroll/.test(l)))
    fail(mode + ' sent redundant host view-scroll request')
  const steps = []
  let pending = { panes: [], listings: [] }
  for (const l of lines) {
    if (l.startsWith('info service_pane ')) pending.panes.push(l)
    else if (l.startsWith('info service_listing ')) pending.listings.push(l)
    else if (l.startsWith('info script_step ')) {
      const m = l.match(/index=(\d+)/)
      if (m) {
        steps[Number(m[1])] = { line: l, ...pending }
        pending = { panes: [], listings: [] }
      }
    }
  }
  for (const exp of expect) {
    const st = steps[exp.n]
    if (!st || !/response_ok=1 /.test(st.line))
      fail(mode + ' step ' + exp.n + ' response_ok mismatch')
    const pane = st.panes[st.panes.length - 1] || ''
    const m = pane.match(/pane=(\S+) first_line=(\d+) .*scroll_y=(\d+) .*rows=(\d+)/)
    if (!m) fail(mode + ' step ' + exp.n + ' pane line missing: ' + pane)
    const first = Number(m[2]), scrollY = Number(m[3]), rows = Number(m[4])
    if (first !== scrollY)
      fail(mode + ' step ' + exp.n + ' first_line/scroll_y differ: ' + first + '/' + scrollY)
    if (first <= 0)
      fail(mode + ' step ' + exp.n + ' viewport did not follow selection: first_line=' + first)
    const listing = st.listings.filter(l => l.includes('path=many')).slice(-1)[0] || ''
    if (!listing.includes('selection=' + exp.sel + ' '))
      fail(mode + ' step ' + exp.n + ' selection wrong: ' + listing)
    const cursor = Number((listing.match(/ cursor=(\d+)/) || [])[1])
    const contentRows = rows
    if (cursor < first || cursor >= first + contentRows)
      fail(mode + ' step ' + exp.n + ' cursor ' + cursor + ' outside viewport [' +
        first + ',' + (first + contentRows) + ')')
    const im = readPPM(path.join(dir, 'follow-' + mode + '-steps',
      'step-' + String(exp.n).padStart(2, '0') + '.ppm'))
    const selFill = countColor(im, [ 8, 62, 85 ], 0, 0, im.w, im.h - 20)
    if (selFill < 1000)
      fail(mode + ' step ' + exp.n + ' selected row fill missing from PPM: ' + selFill)
  }
  console.log('  host feedback Dir viewport follow ' + mode + ' n/p/select/reveal/PPM PASS')
}
NODE
check_ppm_ink "$FB_DIR/follow-legacy.ppm" 800 400 100
check_ppm_ink "$FB_DIR/follow-windowed.ppm" 800 400 100
echo "test: PASS host feedback parent reveal + Dir scroll follow legacy/windowed"

# ---- 4. Tab keymap/commands/empty-close/last-tab 0-tab/bar safety (legacy +
# windowed) on a fresh empty-fixture service.
FBT_DIR="$FB_DIR/tabs"
FBT_RUNTIME="$FBT_DIR/runtime"
FBT_SOCK="$FBT_RUNTIME/context.sock"
FBT_TOKEN="$FBT_RUNTIME/token"
mkdir -p "$FBT_RUNTIME"
chmod 700 "$FBT_RUNTIME"
"$GO_WRAPPER" --service socket --runtime-dir "$FBT_RUNTIME" \
  --work "$FB_WORK" --context-id ctx-host-fb-tabs --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$FB_FIXTURE" \
  >"$FBT_DIR/svc.out" 2>"$FBT_DIR/svc.err" &
FBT_PID=$!
i=0
while [ ! -S "$FBT_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$FBT_PID" 2>/dev/null; then
    echo "test: host feedback tabs service exited early" >&2
    cat "$FBT_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FBT_SOCK" ] || {
  echo "test: host feedback tabs service socket missing" >&2
  cat "$FBT_DIR/svc.err" >&2 || true
  exit 1
}
FBT_TOKEN_VALUE=$(cat "$FBT_TOKEN")

cat >"$FBT_DIR/tabs-legacy.txt" <<'EOF'
command run close tab
key C-x C-p
command run next tab
key A-1
command run close tab
open-file parser.go 1 1
open-file notes.txt 1 1
open-file sub/util.go 1 1
key A-1
key A-2
key A-9
key C-x C-p
command run next tab
command run switch to tab 3
key A-x
text previous tab
key Enter
command run next tab
command run previous tab
command run close tab
command run close tab
command run close tab
command run close tab
click active 0 0
scroll 1
open-dir .
open-file notes.txt 1 1
text MOD
command run close tab
pane split vertical
open-file sub/util.go 1 1
command run close tab
command run close tab
command run close tab
command run close tab
scroll 1
key A-1
open-dir .
EOF
run_fb_host_at "$FBT_SOCK" "$FBT_TOKEN" tabs-legacy edit \
  --exit-after-ready --script "$FBT_DIR/tabs-legacy.txt" \
  --ppm-step-dir "$FBT_DIR/tabs-legacy-steps" \
  --ppm "$FBT_DIR/tabs-legacy.ppm"
if grep -q 'response_ok=0' "$FB_DIR/tabs-legacy.out"; then
  echo "test: host feedback tabs legacy rejected an action" >&2
  grep 'script_step .*response_ok=0' "$FB_DIR/tabs-legacy.out" >&2 || true
  cat "$FB_DIR/tabs-legacy.out" >&2 || true
  exit 1
fi
[ "$(cat "$FB_WORK/notes.txt")" = "notes" ] || {
  echo "test: host feedback closing modified editable changed workspace bytes" >&2
  od -An -tc "$FB_WORK/notes.txt" >&2 || true
  exit 1
}
kill -0 "$FBT_PID" 2>/dev/null || {
  echo "test: host feedback legacy tabs service died before cleanup" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$FBT_DIR/quit-legacy.jsonl"
node "$AGENT_CLI" --socket "$FBT_SOCK" --token-file "$FBT_TOKEN" --role command \
  --session ses_fb_tabs_quit_legacy <"$FBT_DIR/quit-legacy.jsonl" \
  >"$FBT_DIR/quit-legacy.out" 2>"$FBT_DIR/quit-legacy.err"
set +e
wait "$FBT_PID"
fb_tlrc=$?
set -e
FBT_PID=""
[ "$fb_tlrc" -eq 0 ] || {
  echo "test: host feedback legacy tabs service quit exit $fb_tlrc" >&2
  cat "$FBT_DIR/quit-legacy.out" "$FBT_DIR/quit-legacy.err" "$FBT_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$FBT_SOCK" ] && [ ! -e "$FBT_TOKEN" ] || {
  echo "test: host feedback legacy tabs service cleanup incomplete" >&2
  exit 1
}
# Fresh service for windowed-view + pointer tab-strip scripts (the legacy
# service already exercised last-tab close to 0-tab hidden-bar state).
FBT2_RUNTIME="$FBT_DIR/runtime2"
FBT2_SOCK="$FBT2_RUNTIME/context.sock"
FBT2_TOKEN="$FBT2_RUNTIME/token"
mkdir -p "$FBT2_RUNTIME"
chmod 700 "$FBT2_RUNTIME"
"$GO_WRAPPER" --service socket --runtime-dir "$FBT2_RUNTIME" \
  --work "$FB_WORK" --context-id ctx-host-fb-tabs2 --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$FB_FIXTURE" \
  >"$FBT_DIR/svc2.out" 2>"$FBT_DIR/svc2.err" &
FBT2_PID=$!
i=0
while [ ! -S "$FBT2_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$FBT2_PID" 2>/dev/null; then
    echo "test: host feedback windowed service exited early" >&2
    cat "$FBT_DIR/svc2.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FBT2_SOCK" ] || {
  echo "test: host feedback windowed service socket missing" >&2
  cat "$FBT_DIR/svc2.err" >&2 || true
  exit 1
}
FBT2_TOKEN_VALUE=$(cat "$FBT2_TOKEN")

cat >"$FBT_DIR/tabs-windowed.txt" <<'EOF'
open-dir .
command run close tab
command run close tab
open-file parser.go 1 1
open-file notes.txt 1 1
key A-2
key A-3
key C-x C-p
command run next tab
command run close tab
command run close tab
command run close tab
open-dir .
EOF
run_fb_host_at "$FBT2_SOCK" "$FBT2_TOKEN" tabs-windowed edit \
  --exit-after-ready --windowed-view \
  --script "$FBT_DIR/tabs-windowed.txt" \
  --ppm-step-dir "$FBT_DIR/tabs-windowed-steps" \
  --ppm "$FBT_DIR/tabs-windowed.ppm"
if grep -q 'response_ok=0' "$FB_DIR/tabs-windowed.out"; then
  echo "test: host feedback tabs windowed rejected an action" >&2
  grep 'script_step .*response_ok=0' "$FB_DIR/tabs-windowed.out" >&2 || true
  cat "$FB_DIR/tabs-windowed.out" >&2 || true
  exit 1
fi
grep -q '^info service_window mode=windowed schema=2 view_only=1$' "$FB_DIR/tabs-windowed.out" || {
  echo "test: host feedback tabs windowed negotiation missing" >&2
  exit 1
}
cat >"$FBT_DIR/pointer-tabs.txt" <<'EOF'
open-file parser.go 1 1
open-file notes.txt 1 1
open-file sub/util.go 1 1
click-tab 1
command run close tab
command run close tab
click-strip
command run close tab
EOF
run_fb_host_at "$FBT2_SOCK" "$FBT2_TOKEN" pointer-tabs edit \
  --exit-after-ready --script "$FBT_DIR/pointer-tabs.txt"
grep -q 'info window_request .*op=tab .*fields="action":"select","tab_id":"tab-[0-9]*"$' "$FB_DIR/pointer-tabs.out" || {
  echo "test: host feedback tab-bar click did not select tab" >&2
  grep 'window_request' "$FB_DIR/pointer-tabs.out" >&2 || true
  exit 1
}
grep -q 'info script_step .*command=click-strip .*response_ok=1 ' "$FB_DIR/pointer-tabs.out" || {
  echo "test: host feedback empty tab-bar click was not a safe no-op" >&2
  grep 'script_step.*click-strip' "$FB_DIR/pointer-tabs.out" >&2 || true
  exit 1
}

FB_WORK="$FB_WORK" FBT_DIR="$FB_DIR" node <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.FBT_DIR
const work = process.env.FB_WORK
function fail(msg) { console.error('test: host feedback tabs ' + msg); process.exit(1) }
function parse(file) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let pending = { reqs: [], tabs: [], bars: [], cmds: [], prompts: [], results: [], layouts: [], panes: [], events: [] }
  for (const l of lines) {
    if (l.startsWith('info window_request ')) pending.reqs.push(l)
    else if (l.startsWith('info host_tab_action ')) pending.tabs.push(l)
    else if (l.startsWith('info host_tab_bar ')) pending.bars.push(l)
    else if (l.startsWith('info host_command kind=')) pending.cmds.push(l)
    else if (l.startsWith('info host_prompt ')) pending.prompts.push(l)
    else if (l.startsWith('info host_prompt_result ')) pending.results.push(l)
    else if (l.startsWith('info service_layout ')) pending.layouts.push(l)
    else if (l.startsWith('info service_pane ')) pending.panes.push(l)
    else if (l.startsWith('info service_response ')) pending.events.push(l)
    else if (l.startsWith('info script_step ')) {
      const m = l.match(/index=(\d+)/)
      if (m) {
        steps[Number(m[1])] = { line: l, ...pending }
        pending = { reqs: [], tabs: [], bars: [], cmds: [], prompts: [], results: [], layouts: [], panes: [], events: [] }
      }
    }
  }
  return { lines, steps }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function req(n, st, re, desc) { one(st.reqs, re, desc || ('step ' + n + ' request')) }
function tabLog(n, st, re, desc) { one(st.tabs, re, desc || ('step ' + n + ' tab action')) }
function seqOf(st) {
  const m = st.line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
{
  const { steps } = parse(path.join(dir, 'tabs-legacy.out'))
  function dirLine(n, desc) {
    if (!steps[n] || !steps[n].line.includes('active_kind=listing active_title="Dir ' + work + '"'))
      fail(desc + ': ' + (steps[n] ? steps[n].line : 'missing step ' + n))
  }
  for (let n = 1; n <= 38; n++)
    if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
      fail('legacy step ' + n + ' response_ok mismatch')
  // Hidden startup Dir/tab_bar_hidden: tab commands are safe no-ops with no
  // request/seq change until another tab reveals the bar.
  none(steps[1].reqs, /op=tab /, 'hidden startup close no request')
  tabLog(1, steps[1], /^info host_tab_action action=close ok=0 reason=tab_bar_hidden no_mutation=1$/, 'hidden startup close no-op')
  one(steps[1].bars, /^info host_tab_bar event=no_tab action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'hidden startup close bar log')
  one(steps[1].cmds, /host_command kind=execute command="close tab" source=direct context=service ok=0 result=noop/, 'hidden startup close command noop')
  none(steps[2].reqs, /op=tab /, 'hidden prev no request')
  tabLog(2, steps[2], /^info host_tab_action action=prev ok=0 reason=tab_bar_hidden no_mutation=1$/, 'hidden prev no-op')
  one(steps[2].bars, /^info host_tab_bar event=no_tab action=prev visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'hidden prev bar log')
  none(steps[3].reqs, /op=tab /, 'hidden next no request')
  tabLog(3, steps[3], /^info host_tab_action action=next ok=0 reason=tab_bar_hidden no_mutation=1$/, 'hidden next no-op')
  one(steps[3].bars, /^info host_tab_bar event=no_tab action=next visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'hidden next bar log')
  one(steps[3].cmds, /host_command kind=execute command="next tab" source=direct context=service ok=0 result=noop/, 'hidden next tab command noop')
  none(steps[4].reqs, /op=tab /, 'hidden switch no request')
  tabLog(4, steps[4], /^info host_tab_action action=switch index=1 ok=0 reason=tab_bar_hidden no_mutation=1$/, 'hidden switch no-op')
  if (seqOf(steps[4]) !== seqOf(steps[3]))
    fail('hidden switch changed seq')
  none(steps[5].reqs, /op=tab /, 'hidden close tab command no request')
  tabLog(5, steps[5], /^info host_tab_action action=close ok=0 reason=tab_bar_hidden no_mutation=1$/, 'hidden close tab command no-op')
  one(steps[5].cmds, /host_command kind=execute command="close tab" source=direct context=service ok=0 result=noop/, 'hidden close tab command noop')
  if (seqOf(steps[5]) !== seqOf(steps[4]))
    fail('hidden close tab command changed seq')

  // Opening files reveals the bar with Dir as tab 1; all numbering includes it.
  const sel9 = steps[9].reqs.find(l => /op=tab .*"action":"select","tab_id":"tab-[0-9]+"/.test(l)) || ''
  if (!sel9) fail('legacy A-1 did not send tab select tab_id')
  dirLine(9, 'legacy A-1 did not select tab 1 Dir')
  const sel10 = steps[10].reqs.find(l => /op=tab .*"action":"select","tab_id":"tab-[0-9]+"/.test(l)) || ''
  if (!sel10) fail('legacy A-2 did not send tab select tab_id')
  if (!/active_title="parser\.go"/.test(steps[10].line))
    fail('legacy A-2 did not select tab 2 parser.go')
  none(steps[11].reqs, /op=tab /, 'legacy A-9 out of range no request')
  if (seqOf(steps[11]) !== seqOf(steps[10]))
    fail('legacy A-9 changed seq')
  tabLog(11, steps[11], /^info host_tab_action action=switch index=9 ok=0 reason=out_of_range no_mutation=1$/, 'A-9 out of range log')
  if (!/active_title="parser\.go"/.test(steps[11].line))
    fail('legacy A-9 changed active tab')
  req(12, steps[12], /op=tab .*fields="action":"prev"$/, 'C-x C-p prev tab')
  tabLog(12, steps[12], /host_tab_action action=prev ok=1 .*view=view-\d+/, 'prev tab log')
  dirLine(12, 'legacy C-x C-p did not select previous Dir tab')
  req(13, steps[13], /op=tab .*fields="action":"next"$/, 'next tab command')
  if (!/active_title="parser\.go"/.test(steps[13].line))
    fail('legacy next tab command did not select parser.go')
  req(14, steps[14], /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'command switch to tab 3 request')
  one(steps[14].cmds, /host_command kind=execute command="switch to tab 3" source=direct context=service ok=1 result=ok/, 'switch to tab 3 command')
  if (!/active_title="notes\.txt"/.test(steps[14].line))
    fail('legacy switch to tab 3 did not select notes.txt')
  one(steps[15].prompts, /host_prompt active=1 kind=execute/, 'A-x execute prompt open')
  one(steps[17].cmds, /host_command kind=execute command="previous tab" source=prompt context=service ok=1 result=ok/, 'execute overlay previous tab command')
  req(17, steps[17], /op=tab .*fields="action":"prev"$/, 'execute overlay previous tab request')
  if (!/active_title="parser\.go"/.test(steps[17].line))
    fail('overlay previous tab did not select parser.go')
  one(steps[18].cmds, /host_command kind=execute command="next tab" source=direct context=service ok=1 result=ok/, 'next tab command')
  req(18, steps[18], /op=tab .*fields="action":"next"$/, 'next tab command request')
  if (!/active_title="notes\.txt"/.test(steps[18].line))
    fail('next tab command did not select notes.txt')
  one(steps[19].cmds, /host_command kind=execute command="previous tab" source=direct context=service ok=1 result=ok/, 'previous tab command')
  if (!/active_title="parser\.go"/.test(steps[19].line))
    fail('previous tab command did not select parser.go')
  one(steps[20].cmds, /host_command kind=execute command="close tab" source=direct context=service ok=1 result=ok/, 'close tab command')
  req(20, steps[20], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close tab command request')
  if (!/active_title="notes\.txt"/.test(steps[20].line))
    fail('close tab command did not activate notes.txt')
  req(21, steps[21], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close tab command active tab')
  if (!/active_title="sub\/util\.go"/.test(steps[21].line))
    fail('close tab command did not activate util.go')
  req(22, steps[22], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close util tab request')
  dirLine(22, 'closing util tab did not return to Dir')
  one(steps[22].bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=0$/, 'sole visible Dir bar stays visible')
  req(23, steps[23], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close Dir last visible request')
  tabLog(23, steps[23], /^info host_tab_action action=close ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'last visible close ok log')
  one(steps[23].bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'last visible close hidden bar retains live tab')
  if (seqOf(steps[23]) !== seqOf(steps[22]) + 1)
    fail('last visible close did not bump seq: ' + seqOf(steps[22]) + '->' + seqOf(steps[23]))
  if (!/panes=1 /.test(steps[23].line) || !steps[23].line.includes('active_title="Dir ' + work + '"'))
    fail('last visible close did not retain live Dir hidden tab: ' + steps[23].line)
  none(steps[24].reqs, /./, 'hidden live pointer click no request')
  req(25, steps[25], /op=view-scroll .*"pane":"pane-[0-9]+","dy":1$/, 'hidden live Dir pane scroll request safe')
  req(26, steps[26], /op=open-dir .*fields="path":"\."$/, 'open dir in hidden live area')
  dirLine(26, 'open-dir after hidden close did not activate Dir')
  if (!/active_kind=editable active_title="notes\.txt"/.test(steps[27].line))
    fail('open notes after hidden close did not activate notes.txt')
  if (fs.readFileSync(path.join(process.env.FB_WORK, 'notes.txt'), 'utf8') !== 'notes\n')
    fail('modified buffer unexpectedly changed workspace before close')
  req(29, steps[29], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close modified editable request')
  dirLine(29, 'closing modified notes did not return to Dir')
  req(30, steps[30], /op=pane .*fields="action":"split","orientation":"vertical"$/, 'split pane for area tab isolation')
  if (!/panes=2 /.test(steps[30].line))
    fail('split did not create 2 panes')
  if (!/active_kind=editable active_title="sub\/util\.go"/.test(steps[31].line))
    fail('open util in new area tab failed')
  dirLine(32, 'closing util area tab did not return to split Dir')
  if (!/panes=2 /.test(steps[32].line))
    fail('closing util area tab lost split Dir panes')
  req(33, steps[33], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close Dir split visible tab')
  tabLog(33, steps[33], /^info host_tab_action action=close ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'close Dir split tab log')
  one(steps[33].bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=2 tab_bar_hidden=1$/, 'Dir split hidden bar retains live tab')
  if (!/panes=2 /.test(steps[33].line) || !steps[33].line.includes('active_title="Dir ' + work + '"'))
    fail('closing Dir split last visible did not retain hidden live Dir: ' + steps[33].line)
  none(steps[34].reqs, /op=tab /, 'hidden-bar close no request')
  tabLog(34, steps[34], /^info host_tab_action action=close ok=0 reason=tab_bar_hidden no_mutation=1$/, 'hidden-bar close no-op log')
  one(steps[34].bars, /^info host_tab_bar event=no_tab action=close visible=0 tabs=1 active_tab_index=0 panes=2 tab_bar_hidden=1$/, 'hidden-bar close bar log')
  if (seqOf(steps[34]) !== seqOf(steps[33]))
    fail('hidden-bar close changed seq')
  one(steps[35].cmds, /host_command kind=execute command="close tab" source=direct context=service ok=0 result=noop/, 'hidden-bar close tab command noop')
  none(steps[35].reqs, /op=tab /, 'hidden-bar close tab command no request')
  if (seqOf(steps[35]) !== seqOf(steps[34]))
    fail('hidden-bar close tab command changed seq')
  req(36, steps[36], /op=view-scroll .*"pane":"pane-[0-9]+","dy":1$/, 'hidden live pane scroll after Dir close')
  none(steps[37].reqs, /op=tab /, 'A-1 on hidden live area no request')
  tabLog(37, steps[37], /^info host_tab_action action=switch index=1 ok=0 reason=tab_bar_hidden no_mutation=1$/, 'A-1 on hidden live area log')
  if (seqOf(steps[37]) !== seqOf(steps[36]))
    fail('A-1 on hidden live area changed seq')
  req(38, steps[38], /op=open-dir .*fields="path":"\."$/, 'open dir after area tab hidden close')
  dirLine(38, 'open-dir after area tab hidden close failed')
  console.log('  host feedback tab keymap/commands/hidden/tabless/split/modified-close legacy assertions PASS')
}
{
  const { steps } = parse(path.join(dir, 'tabs-windowed.out'))
  function dirLine(n, desc) {
    if (!steps[n] || !steps[n].line.includes('active_kind=listing active_title="Dir ' + work + '"'))
      fail(desc + ': ' + (steps[n] ? steps[n].line : 'missing step ' + n))
  }
  for (let n = 1; n <= 13; n++)
    if (!steps[n] || !/response_ok=1 /.test(steps[n].line))
      fail('windowed step ' + n + ' response_ok mismatch')
  req(1, steps[1], /op=open-dir .*fields="path":"\."$/, 'windowed fresh open-dir')
  dirLine(1, 'windowed fresh open-dir did not activate Dir')
  for (const [n, seqBase] of [[2, 1], [3, 1]]) {
    none(steps[n].reqs, /op=tab /, 'windowed hidden close no request step ' + n)
    tabLog(n, steps[n], /^info host_tab_action action=close ok=0 reason=tab_bar_hidden no_mutation=1$/, 'windowed hidden close no-op step ' + n)
    one(steps[n].bars, /^info host_tab_bar event=no_tab action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'windowed hidden close bar log step ' + n)
    one(steps[n].cmds, /host_command kind=execute command="close tab" source=direct context=service ok=0 result=noop/, 'windowed hidden close command noop step ' + n)
    if (seqOf(steps[n]) !== seqOf(steps[1]))
      fail('windowed hidden close step ' + n + ' changed seq')
  }
  req(4, steps[4], /op=open-file .*fields="path":"parser\.go"/, 'windowed open parser from hidden Dir')
  if (!/active_kind=editable active_title="parser\.go"/.test(steps[4].line))
    fail('windowed open parser did not activate parser: ' + steps[4].line)
  if (!/active_kind=editable active_title="notes\.txt"/.test(steps[5].line))
    fail('windowed open notes did not activate notes: ' + steps[5].line)
  req(6, steps[6], /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'windowed A-2 select')
  if (!/active_title="parser\.go"/.test(steps[6].line))
    fail('windowed A-2 did not select parser.go')
  req(7, steps[7], /op=tab .*fields="action":"select","tab_id":"tab-[0-9]+"$/, 'windowed A-3 select')
  if (!/active_title="notes\.txt"/.test(steps[7].line))
    fail('windowed A-3 did not select notes.txt')
  req(8, steps[8], /op=tab .*fields="action":"prev"$/, 'windowed C-x C-p')
  if (!/active_title="parser\.go"/.test(steps[8].line))
    fail('windowed C-x C-p did not select parser.go')
  req(9, steps[9], /op=tab .*fields="action":"next"$/, 'windowed next tab command')
  if (!/active_title="notes\.txt"/.test(steps[9].line))
    fail('windowed next tab command did not select notes.txt')
  req(10, steps[10], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'windowed close notes')
  if (!/active_title="parser\.go"/.test(steps[10].line))
    fail('windowed closing notes did not return to parser.go')
  req(11, steps[11], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'windowed close parser')
  dirLine(11, 'windowed closing parser did not return to sole visible Dir')
  one(steps[11].bars, /^info host_tab_bar event=ok action=close visible=1 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=0$/, 'windowed sole visible Dir bar log')
  req(12, steps[12], /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'windowed close Dir last visible')
  tabLog(12, steps[12], /^info host_tab_action action=close ok=1 pane=pane-\d+ view=view-\d+ no_mutation=0$/, 'windowed last visible close log')
  one(steps[12].bars, /^info host_tab_bar event=ok action=close visible=0 tabs=1 active_tab_index=0 panes=1 tab_bar_hidden=1$/, 'windowed hidden bar retains live Dir')
  dirLine(12, 'windowed last visible close did not retain live Dir')
  if (seqOf(steps[12]) !== seqOf(steps[11]) + 1)
    fail('windowed last visible close did not bump seq')
  req(13, steps[13], /op=open-dir .*fields="path":"\."$/, 'windowed open-dir after hidden close')
  dirLine(13, 'windowed open-dir after hidden close failed')
  console.log('  host feedback tab keymap/hidden-tabless windowed assertions PASS')
}
NODE
check_ppm_ink "$FBT_DIR/tabs-legacy.ppm" 800 400 100
check_ppm_ink "$FBT_DIR/tabs-windowed.ppm" 800 400 100
kill -0 "$FBT2_PID" 2>/dev/null || {
  echo "test: host feedback windowed service died" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$FBT_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$FBT2_SOCK" --token-file "$FBT2_TOKEN" --role command \
  --session ses_fb_tabs_quit <"$FBT_DIR/quit.jsonl" \
  >"$FBT_DIR/quit.out" 2>"$FBT_DIR/quit.err"
set +e
wait "$FBT2_PID"
fb_tqrc=$?
set -e
FBT2_PID=""
[ "$fb_tqrc" -eq 0 ] || {
  echo "test: host feedback windowed service quit exit $fb_tqrc" >&2
  exit 1
}
[ ! -e "$FBT2_SOCK" ] && [ ! -e "$FBT2_TOKEN" ] || {
  echo "test: host feedback windowed service cleanup incomplete" >&2
  exit 1
}
for fb_f in "$FB_DIR"/*.out "$FB_DIR"/*.err "$FBT_DIR"/*.out \
  "$FBT_DIR"/*.err "$FBT_DIR"/svc.* "$FBT_DIR"/svc2.*; do
  [ -f "$fb_f" ] || continue
  if grep -Fq "$FBT_TOKEN_VALUE" "$fb_f" || grep -Fq "$FBT2_TOKEN_VALUE" "$fb_f"; then
    echo "test: host feedback tabs capability token leaked into $fb_f" >&2
    exit 1
  fi
done
echo "test: PASS host feedback tab keymap/commands/empty+last-tab 0-tab/bar+split+modified close legacy/windowed"

# FB service cleanup/token non-leak.
kill -0 "$FB_PID" 2>/dev/null || {
  echo "test: host feedback service died before cleanup" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$FB_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$FB_SOCK" --token-file "$FB_TOKEN" --role command \
  --session ses_fb_quit <"$FB_DIR/quit.jsonl" \
  >"$FB_DIR/quit.out" 2>"$FB_DIR/quit.err"
set +e
wait "$FB_PID"
fb_rc=$?
set -e
FB_PID=""
[ "$fb_rc" -eq 0 ] || {
  echo "test: host feedback service quit exit $fb_rc" >&2
  cat "$FB_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$FB_SOCK" ] && [ ! -e "$FB_TOKEN" ] || {
  echo "test: host feedback service cleanup incomplete" >&2
  exit 1
}
for fb_f in "$FB_DIR"/*.out "$FB_DIR"/*.err "$FB_DIR"/svc.* \
  "$FB_DIR"/tabs/*.out "$FB_DIR"/tabs/*.err "$FB_DIR"/tabs/svc.*; do
  [ -f "$fb_f" ] || continue
  if grep -Fq "$FB_TOKEN_VALUE" "$fb_f"; then
    echo "test: host feedback capability token leaked into $fb_f" >&2
    exit 1
  fi
done
# Close buffer parity: C-x k runs `close buffer` (remove buffer + all views,
# not just tab); dirty prompt y/n/Esc/save failure; scratch direct; split
# multi-view close; close tab still only tab; key metadata/describe-key/A-x;
# non-editable safety; PPM/token non-leak.
CB_DIR="$FB_DIR/closebuf"
CB_RUNTIME="$CB_DIR/runtime"
CB_WORK="$CB_DIR/work"
CB_SOCK="$CB_RUNTIME/context.sock"
CB_TOKEN="$CB_RUNTIME/token"
CB_FIXTURE="$CB_DIR/empty.events.jsonl"
mkdir -p "$CB_RUNTIME" "$CB_WORK" "$CB_DIR/dirty-steps"
chmod 700 "$CB_RUNTIME"
printf '{"type":"server.connected","data":{}}\n' >"$CB_FIXTURE"
printf 'alpha\n' >"$CB_WORK/alpha.txt"
printf 'beta\n' >"$CB_WORK/beta.txt"
printf 'gamma\n' >"$CB_WORK/gamma.txt"
printf 'dirty\n' >"$CB_WORK/dirty.txt"
printf 'ro\n' >"$CB_WORK/readonly.txt"
chmod 444 "$CB_WORK/readonly.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$CB_RUNTIME" \
  --work "$CB_WORK" --context-id ctx-host-closebuf --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CB_FIXTURE" \
  >"$CB_DIR/svc.out" 2>"$CB_DIR/svc.err" &
CB_PID=$!
i=0
while [ ! -S "$CB_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$CB_PID" 2>/dev/null; then
    echo "test: close-buffer service exited early" >&2
    cat "$CB_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CB_SOCK" ] || {
  echo "test: close-buffer service socket missing" >&2
  cat "$CB_DIR/svc.err" >&2 || true
  exit 1
}
CB_TOKEN_VALUE=$(cat "$CB_TOKEN")

cat >"$CB_DIR/clean.txt" <<'EOF'
command list
open-file alpha.txt 1 1
open-file beta.txt 1 1
command run close tab
buffers open
buffers status
buffers close
focus beta.txt
key C-x k
buffers open
buffers status
buffers close
key C-x b
buffers status
key Escape
key C-h k
key C-x
key k
key A-x
text close buffer
key Escape
key A-x
key C-x
key k
command run buffers
key C-x
key k
key C-h s
key C-x
key k
EOF
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CB_SOCK" --token-file "$CB_TOKEN" \
  --role edit --exit-after-ready --script "$CB_DIR/clean.txt" \
  --ppm "$CB_DIR/clean.ppm" --width 800 --height 400 \
  >"$CB_DIR/clean.out" 2>"$CB_DIR/clean.err"
if grep -q '^info service_response .*ok=0' "$CB_DIR/clean.out"; then
  echo "test: close-buffer clean script saw failed service response" >&2
  grep '^info service_response .*ok=0' "$CB_DIR/clean.out" >&2 || true
  exit 1
fi

cat >"$CB_DIR/dirty.txt" <<'EOF'
open-file dirty.txt 1 1
text DIRTY
key C-x k
key Escape
key C-x k
key y
open-file dirty.txt 1 1
text NOPE
key C-x k
key n
open-file readonly.txt 1 1
text RO
key C-x k
key y
key C-x k
key n
EOF
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CB_SOCK" --token-file "$CB_TOKEN" \
  --role edit --exit-after-ready --script "$CB_DIR/dirty.txt" \
  --ppm-step-dir "$CB_DIR/dirty-steps" --ppm "$CB_DIR/dirty.ppm" \
  --width 800 --height 400 >"$CB_DIR/dirty.out" 2>"$CB_DIR/dirty.err"

cat >"$CB_DIR/split.txt" <<'EOF'
open-file beta.txt 1 1
pane split vertical
open-file alpha.txt 1 1
focus beta.txt
key C-x k
buffers open
buffers status
buffers close
open-dir .
key C-x k
EOF
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CB_SOCK" --token-file "$CB_TOKEN" \
  --role edit --exit-after-ready --script "$CB_DIR/split.txt" \
  --ppm "$CB_DIR/split.ppm" --width 800 --height 400 \
  >"$CB_DIR/split.out" 2>"$CB_DIR/split.err"

CS_RUNTIME="$CB_DIR/scratch-runtime"
CS_SOCK="$CS_RUNTIME/context.sock"
CS_TOKEN="$CS_RUNTIME/token"
mkdir -p "$CS_RUNTIME"
chmod 700 "$CS_RUNTIME"
"$GO_WRAPPER" --service socket --runtime-dir "$CS_RUNTIME" \
  --work "$CB_WORK" --context-id ctx-host-closebuf-scratch --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$CB_FIXTURE" \
  >"$CB_DIR/scratch-svc.out" 2>"$CB_DIR/scratch-svc.err" &
CS_PID=$!
i=0
while [ ! -S "$CS_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$CS_PID" 2>/dev/null; then
    echo "test: close-buffer scratch service exited early" >&2
    cat "$CB_DIR/scratch-svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$CS_SOCK" ] || {
  echo "test: close-buffer scratch service socket missing" >&2
  cat "$CB_DIR/scratch-svc.err" >&2 || true
  exit 1
}
CS_TOKEN_VALUE=$(cat "$CS_TOKEN")
cat >"$CB_DIR/scratch.txt" <<'EOF'
open-file gamma.txt 1 1
key C-x k
key C-x k
EOF
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CS_SOCK" --token-file "$CS_TOKEN" \
  --role edit --exit-after-ready --script "$CB_DIR/scratch.txt" \
  --ppm "$CB_DIR/scratch.ppm" --width 800 --height 400 \
  >"$CB_DIR/scratch.out" 2>"$CB_DIR/scratch.err"

cat "$CB_WORK/dirty.txt" | grep -Fxq 'DIRTYdirty' || {
  echo "test: close-buffer dirty y did not save buffer before closing" >&2
  od -An -tc "$CB_WORK/dirty.txt" >&2 || true
  exit 1
}
grep -Fxq 'ro' "$CB_WORK/readonly.txt" || {
  echo "test: close-buffer readonly save failure changed workspace file" >&2
  od -An -tc "$CB_WORK/readonly.txt" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog active=1 kind=close-buffer .*inline=1 .*bold=1 .*selected=yes selection=0 .*key_hints=y/n/c source=render$' "$CB_DIR/dirty.out" || {
  echo "test: close-buffer inline y/n prompt evidence missing" >&2
  grep 'host_prompt_dialog' "$CB_DIR/dirty.out" | tail -10 >&2 || true
  exit 1
}
if grep -q '^info host_status .*Host prompt \[close-buffer\]' "$CB_DIR/dirty.out"; then
  echo "test: close-buffer inline prompt duplicated in top bar" >&2
  grep 'host_status\|close-buffer' "$CB_DIR/dirty.out" | tail -20 >&2 || true
  exit 1
fi
grep -q '^info host_yell source=service op=save .*code=event_failed' "$CB_DIR/dirty.out" || {
  echo "test: close-buffer save failure yellow message missing" >&2
  grep '^info host_yell ' "$CB_DIR/dirty.out" | tail -10 >&2 || true
  exit 1
}
check_ppm_ink "$CB_DIR/clean.ppm" 800 400 100
check_ppm_ink "$CB_DIR/dirty.ppm" 800 400 100
check_ppm_ink "$CB_DIR/dirty-steps/step-03.ppm" 800 400 100
check_ppm_ink "$CB_DIR/split.ppm" 800 400 100
check_ppm_ink "$CB_DIR/scratch.ppm" 800 400 100

CB_DIR="$CB_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.CB_DIR
function fail(msg) { console.error('test: close-buffer ' + msg); process.exit(1) }
function parse(file) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let pending = blank()
  function blank() {
    return { reqs: [], events: [], prompts: [], results: [], commands: [], list: [], items: [], dialogs: [], closeLogs: [], describe: [], overlays: [], statuses: [], tab: [], bars: [] }
  }
  for (const line of lines) {
    if (line.startsWith('info window_request ')) pending.reqs.push(line)
    else if (line.startsWith('info window_event ')) pending.events.push(line)
    else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
    else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
    else if (line.startsWith('info host_command kind=')) pending.commands.push(line)
    else if (line.startsWith('info host_command_list ')) pending.list.push(line)
    else if (line.startsWith('info buffers_item ')) pending.items.push(line)
    else if (line.startsWith('info host_prompt_dialog ')) pending.dialogs.push(line)
    else if (line.startsWith('info host_close_buffer ')) pending.closeLogs.push(line)
    else if (line.startsWith('info describe_key ')) pending.describe.push(line)
    else if (line.startsWith('info execute_overlay ')) pending.overlays.push(line)
    else if (line.startsWith('info buffer_status ') || line.startsWith('info host_status ')) pending.statuses.push(line)
    else if (line.startsWith('info host_tab_action ')) pending.tab.push(line)
    else if (line.startsWith('info host_tab_bar ')) pending.bars.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        steps[ Number(m[ 1 ]) ] = { line, ...pending }
        pending = blank()
      }
    }
  }
  return { lines, steps }
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function step(steps, n, file) {
  if (!steps[ n ]) fail(file + ' missing step ' + n)
  return steps[ n ]
}
function focusOf(st) {
  const m = st.line.match(/ focus=(\S*)/)
  return m ? m[1] : ''
}
function seqOf(st) {
  const m = st.line.match(/ seq=(\d+)/)
  return m ? Number(m[1]) : -1
}
{
  const { lines, steps } = parse(dir + '/clean.out')
  one(step(steps, 1, 'clean').list.map(l => l), / name="close buffer" key="C-x k" contexts=service description="Close active buffer" modes=editable,dir$/, 'close buffer command metadata')
  one(step(steps, 1, 'clean').list.map(l => l), / name="close tab" key="" contexts=service description="Close active tab" modes=global$/, 'close tab unbound metadata')
  const alphaView = focusOf(step(steps, 2, 'clean'))
  const betaView = focusOf(step(steps, 3, 'clean'))
  if (!alphaView || !betaView || alphaView === betaView) fail('clean missing view ids')
  one(step(steps, 4, 'clean').reqs, /op=tab .*fields="action":"close","tab_id":"tab-[0-9]+"$/, 'close tab closes tab only request')
  none(step(steps, 4, 'clean').reqs, /op=close-buffer /, 'close tab no close-buffer request')
  if (!/active_title="alpha\.txt"/.test(step(steps, 4, 'clean').line))
    fail('close tab did not return to alpha.txt: ' + step(steps, 4, 'clean').line)
  none(step(steps, 6, 'clean').items, new RegExp('view="' + betaView + '"'), 'close tab removed closed tab view from MRU list')
  one(step(steps, 6, 'clean').items, new RegExp('view="' + alphaView + '" kind=editable'), 'buffers list missing alpha')
  if (!/active_title="beta\.txt"/.test(step(steps, 8, 'clean').line))
    fail('close tab deleted beta buffer instead of only tab: ' + step(steps, 8, 'clean').line)
  one(step(steps, 9, 'clean').reqs, new RegExp('op=close-buffer .*fields="view":"' + betaView + '"$'), 'C-x k close-buffer request')
  one(step(steps, 9, 'clean').closeLogs, /phase=close .*ok=1 response_ok=1 /, 'close buffer success log')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 9, 'clean').line))
    fail('clean close buffer did not activate Dir fallback: ' + step(steps, 9, 'clean').line)
  none(step(steps, 11, 'clean').items, new RegExp('view="' + betaView + '"'), 'closed beta still listed in buffers')
  one(step(steps, 11, 'clean').items, new RegExp('view="' + alphaView + '" kind=editable'), 'fallback alpha missing from buffers')
  none(step(steps, 14, 'clean').items, new RegExp('view="' + betaView + '"'), 'C-x b lists closed beta')
  one(step(steps, 16, 'clean').prompts, /host_prompt active=1 kind=describe-key .*event=open/, 'describe-key prompt open')
  one(step(steps, 18, 'clean').describe, /describe_key key="C-x k" command="close buffer" desc="Close active buffer" context="service" mode=dir found=1$/, 'describe-key C-x k close buffer')
  one(step(steps, 20, 'clean').overlays, /execute_overlay active=1 kind=execute needle="close buffer" count=1 selection=0 command="close buffer" results="close buffer" .*mode=dir$/, 'A-x close buffer overlay')
  none(step(steps, 21, 'clean').reqs, /op=close-buffer /, 'A-x cancel no close-buffer request')
  none(step(steps, 21, 'clean').events, /./, 'A-x cancel no event')
  one(step(steps, 22, 'clean').overlays, /execute_overlay active=1 kind=execute .* event=open/, 'A-x reopen before C-x k')
  one(step(steps, 24, 'clean').prompts, /^info host_prompt active=1 kind=execute .* event=cancel$/, 'C-x k closes A-x execute prompt')
  one(step(steps, 24, 'clean').results, /host_prompt_result kind=execute action=cancel/, 'C-x k A-x cancel result')
  one(step(steps, 24, 'clean').closeLogs, /phase=close source=key action=close choice=none view=prompt path="execute" ok=1 response_ok=1 code=closed_prompt /, 'C-x k prompt close log')
  none(step(steps, 24, 'clean').reqs, /op=close-buffer /, 'C-x k on A-x sent close-buffer')
  one(step(steps, 27, 'clean').closeLogs, /phase=close source=key action=close choice=none view=special path="buffers" ok=1 response_ok=1 code=closed_special /, 'C-x k closes Buffers special buffer')
  one(step(steps, 27, 'clean').reqs, /op=close-buffer .*fields="view":"view-[0-9]+"$/, 'C-x k on Buffers normal close-buffer')
  one(step(steps, 30, 'clean').closeLogs, /phase=close source=key action=close choice=none view=special path="messages" ok=1 response_ok=1 code=closed_special /, 'C-x k closes Messages special buffer')
  one(step(steps, 30, 'clean').reqs, /op=close-buffer .*fields="view":"view-[0-9]+"$/, 'C-x k on Messages normal close-buffer')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 30, 'clean').line))
    fail('C-x k on special buffers changed active buffer: ' + step(steps, 30, 'clean').line)
  console.log('  close-buffer clean/close-tab/buffers/key-meta/describe/A-x/prompt-special assertions PASS')
}
{
  const { lines, steps } = parse(dir + '/dirty.out')
  const dirtyView = focusOf(step(steps, 1, 'dirty'))
  const dirtySeq = seqOf(step(steps, 1, 'dirty'))
  if (!dirtyView) fail('dirty missing view id')
  one(step(steps, 3, 'dirty').prompts, /host_prompt active=1 kind=close-buffer target=dirty\.txt .*event=open/, 'dirty prompt open')
  one(step(steps, 3, 'dirty').closeLogs, /phase=prompt source=key action=prompt choice= view=\S+ path="dirty\.txt" ok=1 response_ok=0 code= focus=\S+ pane=\S+ seq=\d+ no_mutation=1$/, 'dirty prompt close log')
  none(step(steps, 3, 'dirty').reqs, /op=(save|close-buffer) /, 'dirty prompt open no request')
  one(step(steps, 3, 'dirty').dialogs, /host_prompt_dialog active=1 kind=close-buffer .*inline=1 .*selected=yes selection=0 .*key_hints=y\/n\/c source=render$/, 'dirty inline dialog render')
  none(step(steps, 3, 'dirty').statuses, /Host prompt \[close-buffer\]/, 'dirty inline prompt duplicated in top status')
  one(step(steps, 4, 'dirty').prompts, /host_prompt active=1 kind=close-buffer .*event=cancel/, 'dirty Escape cancel prompt')
  one(step(steps, 4, 'dirty').results, /host_prompt_result kind=close-buffer action=cancel choice=(no|cancel) ok=1 result=cancel no_mutation=1/, 'dirty Escape cancel result')
  none(step(steps, 4, 'dirty').reqs, /op=(save|close-buffer) /, 'dirty Escape no request')
  if (seqOf(step(steps, 4, 'dirty')) !== seqOf(step(steps, 3, 'dirty')))
    fail('dirty Escape changed seq')
  if (!/active_title="dirty\.txt"/.test(step(steps, 4, 'dirty').line))
    fail('dirty Escape lost buffer')
  one(step(steps, 6, 'dirty').reqs, /op=save /, 'dirty y save request')
  one(step(steps, 6, 'dirty').reqs, new RegExp('op=close-buffer .*fields="view":"' + dirtyView + '"$'), 'dirty y close request')
  one(step(steps, 6, 'dirty').closeLogs, /phase=save .*choice=yes .*ok=1 response_ok=1 /, 'dirty y save log')
  one(step(steps, 6, 'dirty').closeLogs, /phase=close .*choice=yes .*ok=1 response_ok=1 /, 'dirty y close log')
  one(step(steps, 6, 'dirty').results, /host_prompt_result kind=close-buffer action=submit choice=yes ok=1 result=save_close/, 'dirty y prompt result')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 6, 'dirty').line))
    fail('dirty y close did not land on Dir fallback: ' + step(steps, 6, 'dirty').line)
  one(step(steps, 9, 'dirty').prompts, /host_prompt active=1 kind=close-buffer target=dirty\.txt/, 'dirty n prompt open')
  one(step(steps, 10, 'dirty').reqs, /op=close-buffer /, 'dirty n close request')
  none(step(steps, 10, 'dirty').reqs, /op=save /, 'dirty n no save request')
  one(step(steps, 10, 'dirty').results, /host_prompt_result kind=close-buffer action=submit choice=no ok=1 result=discard/, 'dirty n discard result')
  one(step(steps, 10, 'dirty').closeLogs, /phase=close .*choice=no .*ok=1 response_ok=1 /, 'dirty n close log')
  one(step(steps, 13, 'dirty').prompts, /host_prompt active=1 kind=close-buffer target=readonly\.txt/, 'readonly dirty prompt open')
  one(step(steps, 14, 'dirty').reqs, /op=save /, 'readonly y save request')
  none(step(steps, 14, 'dirty').reqs, /op=close-buffer /, 'readonly save failure must not close')
  one(step(steps, 14, 'dirty').results, /host_prompt_result kind=close-buffer action=submit choice=yes ok=0 result=save_failed response_ok=0 code=event_failed/, 'readonly save failure result')
  if (!/active_title="readonly\.txt"/.test(step(steps, 14, 'dirty').line))
    fail('readonly save failure lost buffer: ' + step(steps, 14, 'dirty').line)
  one(step(steps, 15, 'dirty').prompts, /host_prompt active=1 kind=close-buffer target=readonly\.txt/, 'readonly discard prompt open')
  one(step(steps, 16, 'dirty').reqs, /op=close-buffer /, 'readonly n discard close request')
  none(step(steps, 16, 'dirty').reqs, /op=save /, 'readonly n discard no save request')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 16, 'dirty').line))
    fail('readonly n discard did not close to Dir: ' + step(steps, 16, 'dirty').line)
  if (seqOf(step(steps, 16, 'dirty')) <= dirtySeq)
    fail('dirty flow did not advance seq')
  console.log('  close-buffer dirty y/n/Esc/save-failure assertions PASS')
}
{
  const { lines, steps } = parse(dir + '/split.out')
  const betaView = focusOf(step(steps, 1, 'split'))
  const alphaView = focusOf(step(steps, 3, 'split'))
  if (!betaView || !alphaView || betaView === alphaView) fail('split missing view ids')
  if (!/panes=2 /.test(step(steps, 2, 'split').line))
    fail('split did not create 2 panes')
  if (!/active_title="beta\.txt"/.test(step(steps, 4, 'split').line))
    fail('focus beta did not activate beta: ' + step(steps, 4, 'split').line)
  one(step(steps, 5, 'split').reqs, new RegExp('op=close-buffer .*fields="view":"' + betaView + '"$'), 'split close-buffer request')
  one(step(steps, 5, 'split').closeLogs, /phase=close .*ok=1 response_ok=1 /, 'split close success log')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 5, 'split').line) ||
      !/panes=1 /.test(step(steps, 5, 'split').line))
    fail('split close buffer did not drop all-closed tab and fall back to Dir: ' + step(steps, 5, 'split').line)
  none(step(steps, 7, 'split').items, new RegExp('view="' + betaView + '"'), 'split closed beta still listed')
  one(step(steps, 7, 'split').items, new RegExp('view="' + alphaView + '" kind=editable'), 'split fallback alpha missing')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 9, 'split').line))
    fail('open-dir before Dir C-x k failed')
  const dirView = focusOf(step(steps, 9, 'split'))
  if (!dirView || dirView === alphaView || dirView === betaView) fail('Dir view id missing')
  one(step(steps, 10, 'split').reqs, new RegExp('op=close-buffer .*fields="view":"' + dirView + '"$'), 'C-x k on Dir close-buffer request')
  one(step(steps, 10, 'split').closeLogs, /phase=close .*ok=1 response_ok=1 /, 'C-x k on Dir close success log')
  one(step(steps, 10, 'split').commands, /host_command kind=execute command="close buffer" source=key context=service ok=1 result=ok .*mode=dir$/, 'C-x k on Dir close command ok')
  if (!/active_kind=editable active_title="alpha\.txt"/.test(step(steps, 10, 'split').line) ||
      !/panes=1 /.test(step(steps, 10, 'split').line))
    fail('C-x k on Dir did not close Dir tab and fall back to alpha: ' + step(steps, 10, 'split').line)
  console.log('  close-buffer split/multi-view + Dir close assertions PASS')
}
{
  const { lines, steps } = parse(dir + '/scratch.out')
  const gammaView = focusOf(step(steps, 1, 'scratch'))
  if (!gammaView) fail('scratch missing gamma view id')
  one(step(steps, 2, 'scratch').reqs, new RegExp('op=close-buffer .*fields="view":"' + gammaView + '"$'), 'gamma close request')
  one(step(steps, 2, 'scratch').closeLogs, /phase=close .*ok=1 response_ok=1 /, 'gamma close log')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 2, 'scratch').line))
    fail('gamma close did not fall back to startup Dir: ' + step(steps, 2, 'scratch').line)
  const dirView = focusOf(step(steps, 2, 'scratch'))
  if (!dirView || dirView === gammaView) fail('startup Dir fallback view id wrong: ' + dirView)
  one(step(steps, 3, 'scratch').reqs, new RegExp('op=close-buffer .*fields="view":"' + dirView + '"$'), 'last buffer close request')
  one(step(steps, 3, 'scratch').closeLogs, /phase=close .*ok=0 response_ok=0 code=event_failed .*no_mutation=1$/, 'last buffer refusal log')
  none(step(steps, 3, 'scratch').prompts, /host_prompt active=1 kind=close-buffer /, 'last buffer close must not prompt')
  if (!/active_kind=listing active_title="Dir [^"]*"/.test(step(steps, 3, 'scratch').line) ||
      focusOf(step(steps, 3, 'scratch')) !== dirView)
    fail('last buffer refusal mutated layout: ' + step(steps, 3, 'scratch').line)
  if (seqOf(step(steps, 3, 'scratch')) !== seqOf(step(steps, 2, 'scratch')))
    fail('last buffer refusal bumped seq: ' + seqOf(step(steps, 2, 'scratch')) + '->' + seqOf(step(steps, 3, 'scratch')))
  console.log('  close-buffer gamma fallback/startup-Dir last-buffer refusal assertions PASS')
}
NODE

# Live function-key F8 profile binding + C-h k describe-key capture on the
# close-buffer service fixture (real rawkey evdev keycode 66 / F8).
cat >"$CB_DIR/fn-profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"CloseFKeys","options":{},"commands":[],"bindings":[{"key":"F8","command":"shell command in buffer"}],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$CB_DIR/fn-profile.json"
cat >"$CB_DIR/fn-keys.txt" <<'EOF'
open-file alpha.txt 1 1
rawkey 66 down
rawkey 66 up
key Escape
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 66 down
rawkey 66 up
rawkey 29 down
rawkey 35 down
rawkey 35 up
rawkey 29 up
rawkey 37 down
rawkey 37 up
rawkey 60 down
rawkey 60 up
EOF
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$CB_SOCK" --token-file "$CB_TOKEN" \
  --role edit --exit-after-ready --script "$CB_DIR/fn-keys.txt" \
  --profile-config "$CB_DIR/fn-profile.json" --ppm "$CB_DIR/fn-keys.ppm" \
  --width 800 --height 400 >"$CB_DIR/fn-keys.out" 2>"$CB_DIR/fn-keys.err"
grep -q '^stage ready ' "$CB_DIR/fn-keys.err" || {
  echo "test: close-buffer fn-keys host not ready" >&2
  cat "$CB_DIR/fn-keys.err" >&2 || true
  exit 1
}
grep -q '^info profile_config loaded=1 profile=CloseFKeys places=0 roots=0 commands=0 bindings=1 warnings=0 font_size_applied=0$' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer fn-keys profile config summary missing" >&2
  grep 'profile_config' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 keysym_name=F8 text=(none) state=pressed repeat=0 composing=0 ctrl=0 alt=0 shift=0 token=F8 modifier=0 pending=(none)$' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer rawkey F8 did not tokenize token=F8" >&2
  grep '^key source=' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
grep -q '^info profile_binding key="F8" command="shell command in buffer" source=key$' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer F8 profile binding did not dispatch" >&2
  grep 'profile_binding' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=shell .* event=open$' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer F8 did not open shell command prompt" >&2
  grep 'host_prompt' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="F8" command="shell command in buffer" desc="Prompt for a shell command and run it in a buffer" context="service" mode=editable found=1$' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer C-h k real F8 describe report missing" >&2
  grep 'describe_key' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="F2" command="" desc="" context="service" mode=editable found=0$' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer C-h k unbound F2 describe report missing" >&2
  grep 'describe_key' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
grep -q 'host_status text=".*\[describe_key: F2 -> unbound\]"' \
  "$CB_DIR/fn-keys.out" || {
  echo "test: close-buffer unbound F-key status missing" >&2
  grep 'host_status.*describe_key' "$CB_DIR/fn-keys.out" >&2 || true
  exit 1
}
check_ppm_ink "$CB_DIR/fn-keys.ppm" 800 400 100
echo "test: PASS close-buffer live F8 profile binding + C-h k describe-key capture"

for cb_f in "$CB_DIR"/*.out "$CB_DIR"/*.err "$CB_DIR"/svc.* "$CB_DIR"/scratch-svc.* "$CB_DIR"/*.ppm "$CB_DIR"/dirty-steps/*.ppm; do
  [ -f "$cb_f" ] || continue
  if grep -Fq "$CB_TOKEN_VALUE" "$cb_f" || grep -Fq "$CS_TOKEN_VALUE" "$cb_f"; then
    echo "test: close-buffer capability token leaked into $cb_f" >&2
    exit 1
  fi
done
kill -0 "$CS_PID" 2>/dev/null || {
  echo "test: close-buffer scratch service died before cleanup" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$CB_DIR/scratch-quit.jsonl"
node "$AGENT_CLI" --socket "$CS_SOCK" --token-file "$CS_TOKEN" --role command \
  --session ses_closebuf_scratch_quit <"$CB_DIR/scratch-quit.jsonl" \
  >"$CB_DIR/scratch-quit.out" 2>"$CB_DIR/scratch-quit.err"
set +e
wait "$CS_PID"
cs_qrc=$?
set -e
CS_PID=""
[ "$cs_qrc" -eq 0 ] || {
  echo "test: close-buffer scratch service quit exit $cs_qrc" >&2
  cat "$CB_DIR/scratch-svc.err" >&2 || true
  exit 1
}
[ ! -e "$CS_SOCK" ] && [ ! -e "$CS_TOKEN" ] || {
  echo "test: close-buffer scratch service cleanup incomplete" >&2
  exit 1
}
kill -0 "$CB_PID" 2>/dev/null || {
  echo "test: close-buffer service died before cleanup" >&2
  exit 1
}
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$CB_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$CB_SOCK" --token-file "$CB_TOKEN" --role command \
  --session ses_closebuf_quit <"$CB_DIR/quit.jsonl" \
  >"$CB_DIR/quit.out" 2>"$CB_DIR/quit.err"
set +e
wait "$CB_PID"
cb_qrc=$?
set -e
CB_PID=""
[ "$cb_qrc" -eq 0 ] || {
  echo "test: close-buffer service quit exit $cb_qrc" >&2
  cat "$CB_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$CB_SOCK" ] && [ ! -e "$CB_TOKEN" ] || {
  echo "test: close-buffer service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host close buffer C-x k/close-tab/dirty-prompt/scratch/split/PPM"

"$SCRIPT_DIR/test-buffer-keys.sh"

