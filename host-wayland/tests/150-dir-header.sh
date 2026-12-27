#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Todo 116 (owner follow-up 2026-12-24): Dir entry-only listings (no synthetic
# ../ parent row) + Trich-style pinned clickable absolute-path header: Dir icon
# + link-colored absolute path segments (/ + every absolute prefix), header
# clicks navigate the Dir buffer to exact absolute targets (workspace base/sub/
# nested prefixes, filesystem root `/`), @samples alias same-path confined,
# clear-marks header control, row clicks below header, marks/selection/scroll/
# windowed bounds, no parent row anywhere, dark/light PPM header link color,
# token/absolute-samples non-leak.
DH_DIR="$TMP/dir-header"
DH_RUNTIME="$DH_DIR/runtime"
DH_WORK="$DH_DIR/work"
DH_SOCK="$DH_RUNTIME/context.sock"
DH_TOKEN="$DH_RUNTIME/token"
DH_STEPS_D="$DH_DIR/steps-dark"
DH_STEPS_W="$DH_DIR/steps-windowed"
DH_WIN_RUNTIME="$DH_DIR/win-runtime"
DH_WIN_SOCK="$DH_WIN_RUNTIME/context.sock"
DH_WIN_TOKEN="$DH_WIN_RUNTIME/token"
DH_SAMPLES_RT="$DH_DIR/samples-runtime"
DH_SAMPLES_WORK="$DH_DIR/samples-work"
DH_SAMPLES_DIR="$DH_DIR/samples-ext"
DH_SAMPLES_SOCK="$DH_SAMPLES_RT/context.sock"
DH_SAMPLES_TOKEN="$DH_SAMPLES_RT/token"
DH_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$DH_RUNTIME" "$DH_WORK/sub/deep" "$DH_WORK/lots" \
  "$DH_STEPS_D" "$DH_STEPS_W" "$DH_WIN_RUNTIME" "$DH_SAMPLES_RT" "$DH_SAMPLES_WORK" \
  "$DH_SAMPLES_DIR"
chmod 700 "$DH_RUNTIME" "$DH_WIN_RUNTIME" "$DH_SAMPLES_RT"
printf 'leaf\n' >"$DH_WORK/sub/deep/leaf.txt"
printf 'other\n' >"$DH_WORK/sub/other.txt"
printf 'alpha\n' >"$DH_WORK/alpha.txt"
printf 'beta\n' >"$DH_WORK/beta.txt"
i=0
while [ "$i" -lt 60 ]; do
  printf 'lot %s\n' "$i" >"$DH_WORK/lots/f$(printf '%03d' "$i").txt"
  i=$((i + 1))
done
printf 'package main\n' >"$DH_SAMPLES_DIR/go.go"

start_dh_service() {
  work=$1
  runtime=$2
  ctx=$3
  out=$4
  err=$5
  "$GO_WRAPPER" --service socket --runtime-dir "$runtime" \
    --work "$work" --context-id "$ctx" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$DH_FIXTURE" \
    >"$out" 2>"$err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$runtime/context.sock" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: dir-header service exited early" >&2
      cat "$err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$runtime/context.sock" ] || {
    echo "test: dir-header service socket did not appear" >&2
    cat "$err" >&2 || true
    exit 1
  }
}

stop_dh_service() {
  sock=$1
  tokenfile=$2
  out=$3
  err=$4
  tokenval=$5
  cat >"$DH_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
  node "$AGENT_CLI" --socket "$sock" --token-file "$tokenfile" --role command \
    --session ses_dh_quit <"$DH_DIR/quit.jsonl" \
    >"$out" 2>"$err"
  set +e
  wait "$SVC_PID"
  rc=$?
  set -e
  SVC_PID=""
  [ "$rc" -eq 0 ] || {
    echo "test: dir-header service quit exit want 0 got $rc" >&2
    cat "$err" >&2 || true
    exit 1
  }
  [ ! -e "$sock" ] && [ ! -e "$tokenfile" ] || {
    echo "test: dir-header service cleanup incomplete" >&2
    exit 1
  }
  if [ -n "$tokenval" ] &&
     grep -Fq "$tokenval" "$DH_DIR"/*.out "$DH_DIR"/*.err "$DH_WORK"/* "$DH_WORK"/sub/* \
       "$DH_WORK"/lots/* "$DH_SAMPLES_DIR"/* 2>/dev/null; then
    echo "test: dir-header capability token leaked" >&2
    exit 1
  fi
}

run_dh_host() {
  name=$1
  sock=$2
  tokenfile=$3
  work=$4
  script=$5
  steps=$6
  ppm=$7
  shift 7
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 40 "$BIN" --socket "$sock" --token-file "$tokenfile" --role edit \
    --work "$work" --exit-after-ready --script "$script" \
    --ppm-step-dir "$steps" --ppm "$ppm" \
    --width 800 --height 400 "$@" \
    >"$DH_DIR/$name.out" 2>"$DH_DIR/$name.err"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || {
    echo "test: dir-header host $name exited $rc" >&2
    cat "$DH_DIR/$name.out" "$DH_DIR/$name.err" >&2 || true
    exit 1
  }
  grep -q '^stage ready ' "$DH_DIR/$name.err" || {
    echo "test: dir-header host $name missing ready stage" >&2
    cat "$DH_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$DH_DIR/$name.out"; then
    echo "test: dir-header host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$DH_DIR/$name.out" >&2 || true
    exit 1
  fi
  if grep -q '^info service_response .*ok=0' "$DH_DIR/$name.out"; then
    echo "test: dir-header host $name saw a failed service response" >&2
    grep '^info service_response .*ok=0' "$DH_DIR/$name.out" >&2 || true
    exit 1
  fi
}

start_dh_service "$DH_WORK" "$DH_RUNTIME" ctx-host-dir-header \
  "$DH_DIR/svc.out" "$DH_DIR/svc.err"
DH_TOKEN_VALUE=$(cat "$DH_TOKEN")
DH_WORK_ABS=$(cd "$DH_WORK" && pwd -P)
DH_SUB_ABS=$(cd "$DH_WORK/sub" && pwd -P)
DH_DEEP_ABS=$(cd "$DH_WORK/sub/deep" && pwd -P)
DH_LOTS_ABS=$(cd "$DH_WORK/lots" && pwd -P)
dh_header_col() {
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
DH_COL_SUB_AT_DEEP=$(dh_header_col "$DH_DEEP_ABS" "$DH_SUB_ABS")
DH_COL_WORK_AT_SUB=$(dh_header_col "$DH_SUB_ABS" "$DH_WORK_ABS")
cat >"$DH_DIR/nav.txt" <<EOF
open-dir sub/deep
key s n
click active 0 $DH_COL_SUB_AT_DEEP
click active 0 $DH_COL_WORK_AT_SUB
dir back
click active 1 55
dir select 0
key m
click active 0 77
click active 0 3
dir back
open-dir $DH_LOTS_ABS
key s n
key Page_Down
click active 0 3
click active 0 77
EOF
cat >"$DH_DIR/light.txt" <<EOF
open-dir $DH_DEEP_ABS
EOF

run_dh_host dark "$DH_SOCK" "$DH_TOKEN" "$DH_WORK" \
  "$DH_DIR/nav.txt" "$DH_STEPS_D" "$DH_DIR/dark.ppm"
run_dh_host light "$DH_SOCK" "$DH_TOKEN" "$DH_WORK" \
  "$DH_DIR/light.txt" "$DH_DIR/light-steps" "$DH_DIR/light.ppm" --theme light

stop_dh_service "$DH_SOCK" "$DH_TOKEN" "$DH_DIR/quit.out" "$DH_DIR/quit.err" \
  "$DH_TOKEN_VALUE"

start_dh_service "$DH_WORK" "$DH_WIN_RUNTIME" ctx-host-dir-header-win \
  "$DH_DIR/windowed-svc.out" "$DH_DIR/windowed-svc.err"
DH_WINDOW_TOKEN_VALUE=$(cat "$DH_WIN_TOKEN")
run_dh_host windowed "$DH_WIN_SOCK" "$DH_WIN_TOKEN" "$DH_WORK" \
  "$DH_DIR/nav.txt" "$DH_STEPS_W" "$DH_DIR/windowed.ppm" --windowed-view

DH_DIR="$DH_DIR" DH_TOKEN_VALUE="$DH_WINDOW_TOKEN_VALUE" \
DH_WORK="$DH_WORK" DH_WORK_ABS="$DH_WORK_ABS" DH_SUB_ABS="$DH_SUB_ABS" \
DH_DEEP_ABS="$DH_DEEP_ABS" DH_LOTS_ABS="$DH_LOTS_ABS" \
DH_SAMPLES_DIR="$DH_SAMPLES_DIR" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.DH_DIR
const workAbs = process.env.DH_WORK_ABS
const subAbs = process.env.DH_SUB_ABS
const deepAbs = process.env.DH_DEEP_ABS
const lotsAbs = process.env.DH_LOTS_ABS
function fail(msg) { console.error('test: dir-header ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }

function parseSteps(file) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  const steps = {}
  const blank = () => ({
    reqs: [], listings: [], clicks: [], panes: [], lines: [], themes: [],
    modelines: [], headers: [],
  })
  let pending = blank()
  for (const line of lines) {
    if (line.startsWith('info window_request ')) pending.reqs.push(line)
    else if (line.startsWith('info service_listing ')) pending.listings.push(line)
    else if (line.startsWith('info dir_click ')) pending.clicks.push(line)
    else if (line.startsWith('info dir_header_click ')) pending.clicks.push(line)
    else if (line.startsWith('info service_pane ')) pending.panes.push(line)
    else if (line.startsWith('info host_theme ')) pending.themes.push(line)
    else if (line.startsWith('info host_modeline ')) pending.modelines.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        pending.lines.push(line)
        steps[Number(m[1])] = { line, ...pending }
        pending = blank()
      }
    }
  }
  return { lines, steps }
}
function stepOf(doc, n) {
  if (!doc.steps[n]) fail('missing script step ' + n)
  return doc.steps[n]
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
function lastListing(st) {
  return st.listings.length ? st.listings[st.listings.length - 1] : ''
}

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
  check(max === 255, 'bad PPM max ' + file)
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
function headerBand(file, outFile, theme) {
  const out = fs.readFileSync(outFile, 'utf8').split('\n')
  const vpLine = out.find(l => l.startsWith('info viewport ')) || ''
  const vm = vpLine.match(/^info viewport cols=(\d+) rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
  check(vm, 'missing viewport line in ' + outFile)
  const paneLine = out.find(l => /^info service_pane .* y=\d+ cols=/.test(l)) || ''
  const pm = paneLine.match(/ y=(\d+) cols=/)
  check(pm, 'missing service_pane y in ' + outFile)
  // Dir uses its pinned full-path header as the pane top line (no separate
  // modeline row), so the header row starts at the pane top (content_top + y).
  const contentTop = Number(vm[5]) + Number(pm[1]) * Number(vm[4])
  const lh = Number(vm[4])
  const im = readPPM(file)
  const link = [ 0x6c, 0x71, 0xc4 ]
  const bg = theme === 'light' ? [ 0xee, 0xe8, 0xd5 ] : [ 0x15, 0x41, 0x4b ]
  function countLink(im, color, x0, y0, x1, y1) {
    let n = 0
    for (let y = Math.max(0, Math.floor(y0)); y < Math.min(im.h, Math.ceil(y1)); y++) {
      for (let x = Math.max(0, Math.floor(x0)); x < Math.min(im.w, Math.ceil(x1)); x++) {
        const i = (y * im.w + x) * 3
        const r = im.data[i], g = im.data[i + 1], b = im.data[i + 2]
        if ((r === color[0] && g === color[1] && b === color[2]) ||
            (b > g + 25 && b > r + 25))
          n++
      }
    }
    return n
  }
  const linkPx = countLink(im, link, 0, contentTop, im.w, contentTop + lh)
  const bgPx = countColor(im, bg, 0, contentTop, im.w, contentTop + lh)
  check(linkPx > 0, 'header link-color pixels missing ' + theme + ': ' + linkPx)
  check(bgPx >= 800, 'header chrome background pixels missing ' + theme + ': ' + bgPx)
  return { linkPx, bgPx }
}

for (const mode of [ 'dark', 'windowed' ]) {
  const doc = parseSteps(path.join(dir, 'dark.out').replace('dark.out', mode + '.out'))
  check(doc.steps[1], mode + ' missing nav steps')
  const l1 = lastListing(stepOf(doc, 1))
  check(l1.includes(' path=' + deepAbs + ' ') && /entries=1 /.test(l1),
        mode + ' open-deep listing: ' + l1)
  if (mode === 'dark') {
    check(/ lines=1 /.test(l1), mode + ' deep legacy lines=1: ' + l1)
    check(l1.includes(' selection=' + deepAbs + '/leaf.txt '),
          mode + ' deep selection: ' + l1)
  } else {
    check(/ line_count=1 /.test(l1), mode + ' windowed line_count=1: ' + l1)
  }
  // Step 1 header is present but is not a listing row (entries/selection only).
  check(!/kind=parent/.test(l1) && !l1.includes('parent'), mode + ' listing parent metadata/row leak: ' + l1)

  // Step 3: click "sub" segment from absolute deep header -> absolute sub.
  {
    one(stepOf(doc, 3).clicks,
        new RegExp('^info dir_header_click action=navigate source=pointer .*label="sub" path="' + esc(subAbs) + '"$'),
        mode + ' header sub click log')
    one(stepOf(doc, 3).reqs,
        new RegExp('"action":"navigate","path":"' + esc(subAbs) + '"'),
        mode + ' header sub navigate request')
    check(stepOf(doc, 3).line.includes('active_title="Dir ' + subAbs + '"'),
          mode + ' sub active title: ' + stepOf(doc, 3).line)
    const l = lastListing(stepOf(doc, 3))
    check(l.includes(' path=' + subAbs + ' ') && /entries=2 /.test(l),
          mode + ' sub entries=2: ' + l)
    if (mode === 'dark') check(/ lines=2 /.test(l), mode + ' sub entry-only lines=2: ' + l)
    else check(/ line_count=2 /.test(l), mode + ' sub windowed line_count=2: ' + l)
    check(/ cursor=0 .*selection=/.test(l), mode + ' sub selection: ' + l)
    check(!l.includes('parent'), mode + ' sub listing parent leak: ' + l)
  }

  // Step 4: click workspace base segment from absolute sub header -> exact
  // absolute workout base path (not relative ".").
  {
    const label = path.basename(workAbs)
    one(stepOf(doc, 4).clicks,
        new RegExp('^info dir_header_click action=navigate source=pointer .*label="' + esc(label) + '" path="' + esc(workAbs) + '"$'),
        mode + ' header work-base click log')
    one(stepOf(doc, 4).reqs,
        new RegExp('"action":"navigate","path":"' + esc(workAbs) + '"'),
        mode + ' header work-base navigate request')
    check(stepOf(doc, 4).line.includes('active_title="Dir ' + workAbs + '"'),
          mode + ' work-base active title: ' + stepOf(doc, 4).line)
    const l = lastListing(stepOf(doc, 4))
    check(l.includes(' path=' + workAbs + ' ') && /entries=4 /.test(l),
          mode + ' work-base entries=4: ' + l)
    if (mode === 'dark') check(/ lines=4 /.test(l), mode + ' work-base entry-only lines=4: ' + l)
    else check(/ line_count=4 /.test(l), mode + ' work-base windowed line_count=4: ' + l)
    check(/ cursor=0 .*selection=/.test(l), mode + ' work-base selection: ' + l)
    check(!l.includes('parent'), mode + ' work-base listing parent leak: ' + l)
  }

  // Step 5: dir back returns to absolute sub.
  one(stepOf(doc, 5).reqs, /op=dir .*"action":"back"/, mode + ' back request')
  check(stepOf(doc, 5).line.includes('active_title="Dir ' + subAbs + '"'),
        mode + ' back returned sub: ' + stepOf(doc, 5).line)

  // Step 6: pointer row1 col55 below the header hits the first real entry row
  // (not header/parent row) and opens "deep" at its absolute path.
  one(stepOf(doc, 6).clicks, /^info dir_click action=open source=pointer .*line=0 col=55 .*name="deep" kind=dir/, mode + ' row click below header')
  one(stepOf(doc, 6).reqs, /op=dir .*"action":"select","index":0/, mode + ' row click select index0')
  one(stepOf(doc, 6).reqs, /op=dir .*"action":"open","replace":true/, mode + ' row click open request')
  check(stepOf(doc, 6).line.includes('active_title="Dir ' + deepAbs + '"'),
        mode + ' row click opened deep: ' + stepOf(doc, 6).line)

  // Step 8: mark selected entry; step 9: header clear-marks control clears
  // marks without triggering row click/open.
  one(stepOf(doc, 8).reqs, /op=dir .*"action":"mark"/, mode + ' m mark request')
  {
    const l = lastListing(stepOf(doc, 8))
    check(l.includes(' marks=' + deepAbs + '/leaf.txt '), mode + ' marked leaf: ' + l)
  }
  one(stepOf(doc, 9).clicks, /^info dir_header_click action=clear-marks source=pointer .*/, mode + ' clear marks header log')
  one(stepOf(doc, 9).reqs, /op=dir .*"action":"clear-marks"/, mode + ' clear marks request')
  none(stepOf(doc, 9).clicks, /^info dir_click /, mode + ' clear marks no row click')
  {
    const l = lastListing(stepOf(doc, 9))
    check(l.includes(' path=' + deepAbs + ' ') && / marks= /.test(l), mode + ' clear marks listing: ' + l)
  }
  // Dir top-line modeline-equivalent log: clear-marks icon presence is
  // conditional on marks (absent step 7, present after mark step 8, absent
  // after clear step 9); no separate Dir modeline row (modeline_rows=0).
  {
    const ml7 = stepOf(doc, 7).modelines.find(l => / surface=dir .* source=modeline$/.test(l)) || ''
    const ml8 = stepOf(doc, 8).modelines.find(l => / surface=dir .* source=modeline$/.test(l)) || ''
    const ml9 = stepOf(doc, 9).modelines.find(l => / surface=dir .* source=modeline$/.test(l)) || ''
    check(/ modeline_rows=0 /.test(ml7) && / row_y=19 row_h=21 /.test(ml7),
          mode + ' Dir top-line geometry/modeline_rows=0: ' + ml7)
    check(/ clear_icon=0 /.test(ml7), mode + ' no clear icon before marks: ' + ml7)
    check(/ clear_icon=1 /.test(ml8), mode + ' clear icon present with marks: ' + ml8)
    check(/ clear_icon=0 /.test(ml9), mode + ' clear icon gone after clear: ' + ml9)
  }

  // Step 10: click root "/" segment -> filesystem root "/"; step 11 back
  // returns to the absolute deep directory.
  one(stepOf(doc, 10).clicks, /^info dir_header_click action=navigate source=pointer .*label="\/" path="\/"$/, mode + ' header root click log')
  one(stepOf(doc, 10).reqs, /op=dir .*"action":"navigate","path":"\/"/, mode + ' header root navigate request')
  check(/active_title="Dir \/"/.test(stepOf(doc, 10).line), mode + ' root active title: ' + stepOf(doc, 10).line)
  {
    const l = lastListing(stepOf(doc, 10))
    check(/ path=\/ /.test(l), mode + ' root listing path: ' + l)
  }
  one(stepOf(doc, 11).reqs, /op=dir .*"action":"back"/, mode + ' dir back request')
  check(stepOf(doc, 11).line.includes('active_title="Dir ' + deepAbs + '"'),
        mode + ' back returned deep: ' + stepOf(doc, 11).line)

  // Steps 12-15: large absolute listing sorted, Page_Down scrolls rows; header
  // root segment remains pinned/clickable while first_line > 0 and returns "/".
  {
    const l12 = lastListing(stepOf(doc, 12))
    check(l12.includes(' path=' + lotsAbs + ' ') && /entries=60 /.test(l12), mode + ' lots entries=60: ' + l12)
    const l14 = lastListing(stepOf(doc, 14))
    check(l14.includes(' path=' + lotsAbs + ' '), mode + ' lots after page down: ' + l14)
    const cursor = Number(field(l14, 'cursor'))
    check(cursor > 0, mode + ' Page_Down cursor stayed 0')
    one(stepOf(doc, 14).reqs, /op=dir .*"action":"move","delta":/, mode + ' Page_Down dir move')
    one(stepOf(doc, 14).reqs, /op=view-scroll /, mode + ' Page_Down view-scroll')
    const pane = stepOf(doc, 14).panes[stepOf(doc, 14).panes.length - 1] || ''
    const first = Number(field(pane, 'first_line'))
    check(first > 0, mode + ' Page_Down pane first_line stayed 0: ' + pane)
    one(stepOf(doc, 15).clicks, /^info dir_header_click action=navigate source=pointer .*label="\/" path="\/"$/, mode + ' pinned header click after scroll')
    one(stepOf(doc, 15).reqs, /op=dir .*"action":"navigate","path":"\/"/, mode + ' pinned header navigate request')
    check(/active_title="Dir \/"/.test(stepOf(doc, 15).line), mode + ' pinned header returned root')
    // Step 16: clear-marks icon absent again after clear (clicking its old slot
    // is a safe header no-op, never a clear-marks request).
    none(stepOf(doc, 16).clicks, /^info dir_header_click action=clear-marks /,
         mode + ' no clear icon after clear')
    none(stepOf(doc, 16).reqs, /op=dir /, mode + ' absent clear icon no request')
    none(stepOf(doc, 16).clicks, /^info dir_click /,
         mode + ' absent clear icon no row click')
  }

  // No parent-row click/up/selection anywhere in this run.
  const all = fs.readFileSync(path.join(dir, mode + '.out'), 'utf8')
  check(!/info dir_click action=up/.test(all), mode + ' parent-row up click log present')
  check(!all.includes('..  parent'), mode + ' parent row text present')
  check(!all.includes('kind=parent'), mode + ' parent row kind present')
}
console.log('  dir-header workspace nav/header/row/marks/clear/scroll legacy+windowed assertions PASS')

// PPM header link color/chrome in dark + light themes, and pinned after scroll.
{
  const dark = headerBand(path.join(dir, 'dark.ppm'), path.join(dir, 'dark.out'), 'dark')
  const light = headerBand(path.join(dir, 'light.ppm'), path.join(dir, 'light.out'), 'light')
  const scroll = headerBand(path.join(dir, 'steps-dark', 'step-14.ppm'),
                            path.join(dir, 'dark.out'), 'dark')
  const lightDoc = parseSteps(path.join(dir, 'light.out'))
  one(lightDoc.lines, /^info host_theme theme=light source=flag$/, 'light theme flag log')
  check(dark.linkPx > 0 && light.linkPx >= 12 && scroll.linkPx >= 12,
        'header link pixels missing dark/light/scroll')
  console.log('  dir-header PPM link/chrome dark=' + dark.linkPx + '/' + dark.bgPx +
              ' light=' + light.linkPx + '/' + light.bgPx +
              ' scroll=' + scroll.linkPx + '/' + scroll.bgPx + ' PASS')
}
// Clear-marks icon pixels are conditional: absent at step 7 (no marks), link-
// colored tick pixels in the header clear-icon cell at step 8 (marked), gone
// at step 9 after the clear-marks click (workspace legacy + windowed).
{
  const link = [ 0x6c, 0x71, 0xc4 ]
  function clearIconPixels(ppmFile, outFile, mode) {
    const outLines = fs.readFileSync(outFile, 'utf8').split('\n')
    const vp = outLines.find(l => l.startsWith('info viewport ')) || ''
    const vm = vp.match(/^info viewport cols=(\d+) rows=\d+ scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
    check(vm, mode + ' missing viewport line')
    const scale = Number(vm[2]), cell = Number(vm[3]), lh = Number(vm[4])
    const pane = outLines.find(l => /^info service_pane .* y=\d+ cols=/.test(l)) || ''
    const pm = pane.match(/ y=(\d+) cols=/)
    check(pm, mode + ' missing service_pane y')
    const y0 = Number(vm[5]) + Number(pm[1]) * lh
    const x0 = (8 + 4) * scale + 76 * cell * scale
    const x1 = x0 + 2 * cell * scale
    const im = readPPM(ppmFile)
    return countColor(im, link, Math.floor(x0), y0 + 2, Math.ceil(x1), y0 + lh - 2)
  }
  for (const [mode, stepsName] of [ ['dark', 'steps-dark'], ['windowed', 'steps-windowed'] ]) {
    const outFile = path.join(dir, mode + '.out')
    const before = clearIconPixels(path.join(dir, stepsName, 'step-07.ppm'), outFile, mode)
    const marked = clearIconPixels(path.join(dir, stepsName, 'step-08.ppm'), outFile, mode)
    const after = clearIconPixels(path.join(dir, stepsName, 'step-09.ppm'), outFile, mode)
    check(before === 0, mode + ' clear icon pixels present without marks: ' + before)
    check(marked > 0, mode + ' clear icon pixels missing with marks: ' + marked)
    check(after === 0, mode + ' clear icon pixels remain after clear: ' + after)
    console.log('  dir-header clear-icon PPM ' + mode + ' before=' + before +
                ' marked=' + marked + ' after=' + after + ' PASS')
  }
}
const tok = process.env.DH_TOKEN_VALUE
if (tok) {
  for (const f of fs.readdirSync(dir)) {
    if (!/\.(out|err)$/.test(f)) continue
    if (fs.readFileSync(path.join(dir, f), 'utf8').includes(tok))
      fail('token leaked into ' + f)
  }
}
NODE

stop_dh_service "$DH_WIN_SOCK" "$DH_WIN_TOKEN" \
  "$DH_DIR/windowed-quit.out" "$DH_DIR/windowed-quit.err" \
  "$DH_WINDOW_TOKEN_VALUE"

# @samples alias Dir header: alias segment click stays confined/read-only,
# clear-marks control, no absolute samples path/token leak, header PPM visible.
start_dh_service "$DH_SAMPLES_WORK" "$DH_SAMPLES_RT" ctx-host-dir-header-samples \
  "$DH_DIR/samples-svc.out" "$DH_DIR/samples-svc.err"
DH_SAMPLES_TOKEN_VALUE=$(cat "$DH_SAMPLES_TOKEN")
cat >"$DH_DIR/samples.txt" <<'EOF'
samples open
samples status
click active 0 77
click active 0 3
click active 0 77
EOF
run_dh_host samples "$DH_SAMPLES_SOCK" "$DH_SAMPLES_TOKEN" "$DH_SAMPLES_WORK" \
  "$DH_DIR/samples.txt" "$DH_DIR/samples-steps" "$DH_DIR/samples.ppm" \
  --samples-dir "$DH_SAMPLES_DIR"

DH_DIR="$DH_DIR" DH_SAMPLES_DIR="$DH_SAMPLES_DIR" \
DH_SAMPLES_TOKEN_VALUE="$DH_SAMPLES_TOKEN_VALUE" node - <<'NODE'
const fs = require('fs')
const path = require('path')
const dir = process.env.DH_DIR
function fail(msg) { console.error('test: dir-header samples ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }
const out = fs.readFileSync(path.join(dir, 'samples.out'), 'utf8')
const lines = out.split('\n')
function has(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
function none(re, desc) { if (lines.some(l => re.test(l))) fail(desc + ' unexpected ' + re) }
has(/^info script_step index=1 .*active_kind=listing active_title="Dir samples"/, 'samples Dir active')
has(/^info service_listing .* path=@samples .*entries=1 /, 'samples alias listing')
has(/^info script_step index=4 .*active_kind=listing active_title="Dir samples"/, 'samples stays confined Dir samples')
has(/^info dir_header_click action=navigate source=pointer .*label="@samples" path="@samples"$/, 'samples alias header click')
has(/^info window_request .*op=dir .*fields="action":"navigate","path":"@samples"/, 'samples alias navigate same path')
// @samples alias marks are empty/read-only: the clear icon is absent both
// before and after alias navigation, so no clear-marks click/request fires.
none(/^info dir_header_click action=clear-marks /, 'samples no clear icon without marks')
none(/^info dir_click /, 'samples header click leaked row click')
none(/kind=parent/, 'samples parent row')
if (out.includes(process.env.DH_SAMPLES_DIR))
  fail('samples absolute path leaked into host output')
if (process.env.DH_SAMPLES_TOKEN_VALUE &&
    out.includes(process.env.DH_SAMPLES_TOKEN_VALUE))
  fail('samples token leaked into host output')
const err = fs.readFileSync(path.join(dir, 'samples.err'), 'utf8')
if (err.includes(process.env.DH_SAMPLES_DIR) ||
    (process.env.DH_SAMPLES_TOKEN_VALUE && err.includes(process.env.DH_SAMPLES_TOKEN_VALUE)))
  fail('samples absolute path/token leaked into host stderr')
console.log('  dir-header @samples alias header confined/read-only assertions PASS')
NODE
check_ppm_ink "$DH_DIR/samples.ppm" 800 400 100
if grep -Fq "$DH_SAMPLES_DIR" "$DH_DIR/samples.out" "$DH_DIR/samples.err" \
   "$DH_DIR/samples-svc.out" "$DH_DIR/samples-svc.err"; then
  echo "test: dir-header samples absolute path leaked" >&2
  exit 1
fi
stop_dh_service "$DH_SAMPLES_SOCK" "$DH_SAMPLES_TOKEN" \
  "$DH_DIR/samples-quit.out" "$DH_DIR/samples-quit.err" \
  "$DH_SAMPLES_TOKEN_VALUE"

check_ppm_ink "$DH_DIR/dark.ppm" 800 400 100
check_ppm_ink "$DH_DIR/windowed.ppm" 800 400 100
check_ppm_ink "$DH_DIR/light.ppm" 800 400 100
if find "$DH_WORK" -type f -printf '%P\n' | sort | grep -qv '^alpha\.txt$\|^beta\.txt$\|^sub/deep/leaf\.txt$\|^sub/other\.txt$\|^lots/f[0-9]*\.txt$'; then
  echo "test: dir-header changed workspace files" >&2
  exit 1
fi
echo "test: PASS Dir entry-only listing + clickable path header (workspace/root/sub/deep/@samples/clear-marks/scroll/windowed/theme PPM) under Weston"
