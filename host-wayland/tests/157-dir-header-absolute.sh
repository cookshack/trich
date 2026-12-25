#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Todo 116 follow-up (owner 2026-12-24): Dir header absolute path + every
# element clickable. Covers absolute workspace path segments (root `/`, first
# absolute component `/tmp`, workspace base, nested/current segment), exact
# absolute Dir navigation title/listing/row/history, long-path truncation +
# horizontal scroll with hit-testing mapped to the correct clipped segment,
# pinned root/blank no-op clicks, and token/workspace non-leak.
LA_DIR="$TMP/dir-header-abs"
LA_RUNTIME="$LA_DIR/runtime"
LA_WORK="$LA_DIR/work"
LA_SOCK="$LA_RUNTIME/context.sock"
LA_TOKEN="$LA_RUNTIME/token"
LA_STEPS="$LA_DIR/steps"
LA_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
LA_LONG_ROOT="$LA_WORK/alpha-section/beta-section/gamma-section/delta-section"
mkdir -p "$LA_RUNTIME" "$LA_WORK/sub/deep" "$LA_LONG_ROOT/terminal-dir" "$LA_STEPS"
chmod 700 "$LA_RUNTIME"
printf 'leaf\n' >"$LA_WORK/sub/deep/leaf.txt"
printf 'other\n' >"$LA_WORK/sub/other.txt"
printf 'terminal\n' >"$LA_LONG_ROOT/terminal-dir/end.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$LA_RUNTIME" \
  --work "$LA_WORK" --context-id ctx-host-dir-header-abs --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$LA_FIXTURE" \
  >"$LA_DIR/svc.out" 2>"$LA_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$LA_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: dir-header-abs service exited early" >&2
    cat "$LA_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$LA_SOCK" ] || {
  echo "test: dir-header-abs service socket did not appear" >&2
  cat "$LA_DIR/svc.err" >&2 || true
  exit 1
}
LA_TOKEN_VALUE=$(cat "$LA_TOKEN")

LA_WORK_ABS=$(cd "$LA_WORK" && pwd -P)
LA_SUB_ABS=$(cd "$LA_WORK/sub" && pwd -P)
LA_DEEP_ABS=$(cd "$LA_WORK/sub/deep" && pwd -P)
LA_LONG_ABS=$(cd "$LA_LONG_ROOT/terminal-dir" && pwd -P)
LA_MID_ABS=$(cd "$LA_LONG_ROOT" && pwd -P)
LA_REST=${LA_DEEP_ABS#/}
LA_FIRST_ABS="/${LA_REST%%/*}"

la_header_col() {
  node -e '
    const abs = process.argv[1], target = process.argv[2]
    const segs = [ [ "/", "/" ] ]
    let acc = ""
    if (abs !== "/") {
      for (const comp of abs.split("/").filter(Boolean)) {
        acc += "/" + comp
        segs.push([ comp, acc ])
      }
    }
    let col = 3
    for (let i = 0; i < segs.length; i++) {
      if (i > 0 && segs[i - 1][1] !== "/") col += 1
      const [ label, p ] = segs[i]
      if (p === target) { process.stdout.write(String(col)); process.exit(0) }
      col += [...label].length
    }
    console.error("no header segment " + target + " in " + abs)
    process.exit(1)
  ' "$1" "$2"
}
LA_COL_DEEP=$(la_header_col "$LA_DEEP_ABS" "$LA_DEEP_ABS")
LA_COL_ROOT=$(la_header_col "$LA_DEEP_ABS" "/")
LA_COL_FIRST=$(la_header_col "$LA_DEEP_ABS" "$LA_FIRST_ABS")
LA_COL_SUB=$(la_header_col "$LA_DEEP_ABS" "$LA_SUB_ABS")
LA_COL_WORK=$(la_header_col "$LA_SUB_ABS" "$LA_WORK_ABS")
# At width 800 the host content viewport is 81 cols; the close-x slot occupies
# the trailing 2 cells with a gap cell so the pinned path area ends at logical
# col 78 when no marks/clear icon are present. After scroll-to-x max the
# deepest segment ends exactly at that path limit, so the second-last clipped
# segment is clickable at path_limit - last - sep - offset.
LA_PATH_LIMIT=78
LA_LAST_LABEL=$(basename "$LA_LONG_ABS")
LA_MID_LABEL=$(basename "$LA_MID_ABS")
LA_MID_START=$((LA_PATH_LIMIT - ${#LA_LAST_LABEL} - 1 - ${#LA_MID_LABEL}))
LA_COL_MID_SCROLLED=$((LA_MID_START + ${#LA_MID_LABEL} / 2))

cat >"$LA_DIR/script.txt" <<EOF
open-dir $LA_DEEP_ABS
click active 0 $LA_COL_DEEP
click active 0 $LA_COL_ROOT
dir back
click active 0 $LA_COL_FIRST
dir back
click active 0 $LA_COL_SUB
click active 0 $LA_COL_WORK
dir back
dir back
open-dir $LA_LONG_ABS
scroll-to-x 999
click active 0 $LA_COL_MID_SCROLLED
scroll-to-x 0
click active 0 3
click active 0 8
dir back
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 45 "$BIN" --socket "$LA_SOCK" --token-file "$LA_TOKEN" --role edit \
  --work "$LA_WORK" --exit-after-ready --script "$LA_DIR/script.txt" \
  --ppm-step-dir "$LA_STEPS" --ppm "$LA_DIR/abs.ppm" \
  --width 800 --height 400 >"$LA_DIR/host.out" 2>"$LA_DIR/host.err"
LA_RC=$?
set -e
[ "$LA_RC" -eq 0 ] || {
  echo "test: dir-header-abs host exited $LA_RC" >&2
  cat "$LA_DIR/host.out" "$LA_DIR/host.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$LA_DIR/host.err" || {
  echo "test: dir-header-abs host missing ready stage" >&2
  cat "$LA_DIR/host.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$LA_DIR/host.out"; then
  echo "test: dir-header-abs host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$LA_DIR/host.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$LA_DIR/host.out"; then
  echo "test: dir-header-abs saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$LA_DIR/host.out" >&2 || true
  exit 1
fi

cat >"$LA_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$LA_SOCK" --token-file "$LA_TOKEN" --role command \
  --session ses_la_quit <"$LA_DIR/quit.jsonl" \
  >"$LA_DIR/quit.out" 2>"$LA_DIR/quit.err"
set +e
wait "$SVC_PID"
LA_QRC=$?
set -e
SVC_PID=""
[ "$LA_QRC" -eq 0 ] || {
  echo "test: dir-header-abs service quit exit want 0 got $LA_QRC" >&2
  cat "$LA_DIR/svc.err" >&2 || true
  exit 1
}

LA_DIR="$LA_DIR" LA_WORK_ABS="$LA_WORK_ABS" LA_SUB_ABS="$LA_SUB_ABS" \
LA_DEEP_ABS="$LA_DEEP_ABS" LA_LONG_ABS="$LA_LONG_ABS" LA_MID_ABS="$LA_MID_ABS" \
LA_FIRST_ABS="$LA_FIRST_ABS" LA_FIRST_LABEL="${LA_FIRST_ABS##*/}" \
LA_MID_LABEL="$LA_MID_LABEL" LA_TOKEN_VALUE="$LA_TOKEN_VALUE" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.LA_DIR
const workAbs = process.env.LA_WORK_ABS
const subAbs = process.env.LA_SUB_ABS
const deepAbs = process.env.LA_DEEP_ABS
const longAbs = process.env.LA_LONG_ABS
const midAbs = process.env.LA_MID_ABS
const firstAbs = process.env.LA_FIRST_ABS
const firstLabel = process.env.LA_FIRST_LABEL
const midLabel = process.env.LA_MID_LABEL
function fail(msg) { console.error('test: dir-header-abs ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }

const out = fs.readFileSync(path.join(dir, 'host.out'), 'utf8')
const lines = out.split('\n')
const steps = {}
const blank = () => ({
  reqs: [], listings: [], clicks: [], hscroll: [], panes: [], lines: [],
})
let pending = blank()
for (const line of lines) {
  if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info service_listing ')) pending.listings.push(line)
  else if (line.startsWith('info dir_header_click ')) pending.clicks.push(line)
  else if (line.startsWith('info host_hscroll ')) pending.hscroll.push(line)
  else if (line.startsWith('info service_pane ')) pending.panes.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      pending.lines.push(line)
      steps[Number(m[1])] = { line, ...pending }
      pending = blank()
    }
  }
}
function step(n) {
  if (!steps[n]) fail('missing script step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function field(line, key) {
  const m = line && line.match(new RegExp(' ' + key + '=([^ ]*)'))
  return m ? m[1] : ''
}
function lastListing(n) {
  const ls = step(n).listings
  if (!ls.length) fail('no service_listing at step ' + n)
  return ls[ls.length - 1]
}
function checkNav(n, label, target, title, listingPath) {
  const s = step(n)
  one(s.clicks, new RegExp('^info dir_header_click action=navigate source=pointer .*label="' + esc(label) +
      '" path="' + esc(target) + '"$'), 'step ' + n + ' header click log')
  one(s.reqs, new RegExp('op=dir .*"action":"navigate","path":"' + esc(target) + '"'),
      'step ' + n + ' navigate request')
  check(s.line.includes('active_title="Dir ' + title + '"'),
        'step ' + n + ' active title: ' + s.line)
  const l = lastListing(n)
  check(l.includes(' path=' + listingPath + ' '), 'step ' + n + ' listing path: ' + l)
  check(!l.includes('parent') && !l.includes('kind=parent'),
        'step ' + n + ' listing parent leak: ' + l)
}

// Step 2: clicking current deepest segment navigates same path (safe) and
// identifies the absolute target.
checkNav(2, 'deep', deepAbs, deepAbs, deepAbs)
// Step 3: root "/" segment -> filesystem root "/".
checkNav(3, '/', '/', '/', '/')
// Step 4 back from root -> absolute deep.
one(step(4).reqs, /op=dir .*"action":"back"/, 'step 4 back request')
check(step(4).line.includes('active_title="Dir ' + deepAbs + '"'),
      'step 4 back title: ' + step(4).line)
// Step 5: first absolute component (/tmp) segment -> exact absolute prefix.
checkNav(5, firstLabel, firstAbs, firstAbs, firstAbs)
// Step 6 back -> deep.
one(step(6).reqs, /op=dir .*"action":"back"/, 'step 6 back request')
check(step(6).line.includes('active_title="Dir ' + deepAbs + '"'),
      'step 6 back title: ' + step(6).line)
// Step 7: nested "sub" segment -> exact absolute subdirectory.
checkNav(7, 'sub', subAbs, subAbs, subAbs)
// Step 8: workspace base segment -> exact absolute work directory.
checkNav(8, path.basename(workAbs), workAbs, workAbs, workAbs)
// Steps 9-10: history back stays aligned to absolute paths.
one(step(9).reqs, /op=dir .*"action":"back"/, 'step 9 back request')
check(step(9).line.includes('active_title="Dir ' + subAbs + '"'),
      'step 9 back title: ' + step(9).line)
one(step(10).reqs, /op=dir .*"action":"back"/, 'step 10 back request')
check(step(10).line.includes('active_title="Dir ' + deepAbs + '"'),
      'step 10 back title: ' + step(10).line)

// Step 11: long absolute directory opens with its full absolute header path.
// Step 12: scroll-to-x clamps to header scroll max; the deep tail was clipped
// before scrolling and hit-testing maps the scrolled physical click to the
// second-last absolute segment.
{
  const l11 = lastListing(11)
  check(l11.includes(' path=' + longAbs + ' '), 'step 11 long listing path: ' + l11)
  check(step(11).line.includes('active_title="Dir ' + longAbs + '"'),
        'step 11 long active title: ' + step(11).line)
  one(step(12).hscroll, /^info host_hscroll action=scroll-to-x source=script .* moved=1 /,
      'step 12 scroll-to-x log')
  const hs = step(12).hscroll.find(l => l.startsWith('info host_hscroll action=scroll-to-x '))
  const maxX = Number(field(hs, 'max_x'))
  check(maxX > 20, 'step 12 header scroll max_x too small: ' + hs)
  check(Number(field(step(12).line, 'scroll_x')) === maxX,
        'step 12 scroll_x not at header max: ' + step(12).line)
  check(field(step(12).line, 'viewport_cols') === '81',
        'step 12 viewport cols mismatch: ' + step(12).line)
  one(step(13).clicks, new RegExp('^info dir_header_click action=navigate source=pointer .*scroll=' +
      maxX + ' segment=\\d+ label="' + esc(midLabel) + '" path="' + esc(midAbs) + '"$'),
      'step 13 scrolled segment click log')
  one(step(13).reqs, new RegExp('op=dir .*"action":"navigate","path":"' + esc(midAbs) + '"'),
      'step 13 scrolled segment navigate request')
  check(step(13).line.includes('active_title="Dir ' + midAbs + '"'),
        'step 13 scrolled target title: ' + step(13).line)
  const l13 = lastListing(13)
  check(l13.includes(' path=' + midAbs + ' '), 'step 13 scrolled target listing: ' + l13)
  none(step(13).clicks, /^info dir_click /, 'step 13 header click leaked row click')
  one(step(14).hscroll, /^info host_hscroll action=scroll-to-x source=script .* x=0 .* moved=1 /,
      'step 14 scroll reset log')
  check(Number(field(step(14).line, 'scroll_x')) === 0,
        'step 14 scroll_x not reset: ' + step(14).line)
}

// Step 15: pinned root segment -> "/"; step 16 blank header click is a safe
// no-op log with no request; step 17 back returns to the absolute mid dir.
checkNav(15, '/', '/', '/', '/')
one(step(16).clicks, /^info dir_header_click action=none source=pointer .*reason=no_segment$/,
    'step 16 blank header no-op log')
none(step(16).reqs, /op=dir /, 'step 16 blank header no request')
one(step(17).reqs, /op=dir .*"action":"back"/, 'step 17 back request')
check(step(17).line.includes('active_title="Dir ' + midAbs + '"'),
      'step 17 back title: ' + step(17).line)

// Token non-leak in host/service logs and no workspace file mutation.
const tok = process.env.LA_TOKEN_VALUE
if (tok) {
  for (const name of [ 'host.out', 'host.err', 'svc.out', 'svc.err' ]) {
    const f = path.join(dir, name)
    if (fs.existsSync(f) && fs.readFileSync(f, 'utf8').includes(tok))
      fail('token leaked into ' + name)
  }
}
const before = path.join(dir, 'steps', 'step-11.ppm')
const after = path.join(dir, 'steps', 'step-12.ppm')
check(fs.existsSync(before) && fs.existsSync(after), 'scroll PPM steps missing')
check(!fs.readFileSync(before).equals(fs.readFileSync(after)),
      'horizontal scroll did not change header PPM')
console.log('  dir-header absolute segment clicks + long-path scroll hit-testing assertions PASS')
NODE

check_ppm_ink "$LA_DIR/abs.ppm" 800 400 100
check_ppm_ink "$LA_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$LA_STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$LA_STEPS/step-13.ppm" 800 400 100
if find "$LA_WORK" -type f -printf '%P\n' | sort | grep -qv '^sub/deep/leaf\.txt$\|^sub/other\.txt$\|^alpha-section/beta-section/gamma-section/delta-section/terminal-dir/end\.txt$'; then
  echo "test: dir-header-abs changed workspace files" >&2
  exit 1
fi
echo "test: PASS Dir absolute-path header clicks/root/first/base/sub/deep/long-scroll/hit-testing/PPM under Weston"
