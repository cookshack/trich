#!/bin/sh
# shellcheck disable=SC1091,SC2153
set -eu

. "$(dirname "$0")/lib.sh"

# 230. Bred-style search presentation: icon search bar replacing the visible
# search status text, light highlight for all visible matches and strong
# inverse highlight for the current match, failed-search clearing, and
# clickable previous/next/cancel/done icons.
I_DIR="$TMP/search230"
I_RT="$I_DIR/runtime"
I_WORK="$I_DIR/work"
I_SOCK="$I_RT/context.sock"
I_TOKEN="$I_RT/token"
I_STEPS="$I_DIR/steps"
mkdir -p "$I_RT" "$I_WORK" "$I_STEPS"
chmod 700 "$I_RT"
printf 'cat dog cat bird cat\nsecond line\n' >"$I_WORK/search.txt"
touch -t 202001010000.00 "$I_WORK/search.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$I_RT" --work "$I_WORK" \
  --context-id ctx-host-i230 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$I_DIR/svc.out" 2>"$I_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$I_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 230 service exited early" >&2
    cat "$I_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$I_SOCK" ] || {
  echo "test: 230 context socket did not appear" >&2
  cat "$I_DIR/svc.err" >&2 || true
  exit 1
}
I_TOKEN_VALUE=$(cat "$I_TOKEN")

run_i230_host() {
  i_name=$1
  i_script=$2
  mkdir -p "$I_STEPS/$i_name"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
    --socket "$I_SOCK" --token-file "$I_TOKEN" --role edit \
    --exit-after-ready --script "$I_DIR/$i_script" \
    --ppm-step-dir "$I_STEPS/$i_name" --ppm "$I_DIR/$i_name.ppm" \
    --width 800 --height 400 --no-syntax \
    >"$I_DIR/$i_name.out" 2>"$I_DIR/$i_name.err"
  i_rc=$?
  set -e
  if [ "$i_rc" -ne 0 ]; then
    echo "test: 230 host $i_name exited $i_rc" >&2
    cat "$I_DIR/$i_name.out" "$I_DIR/$i_name.err" >&2 || true
    exit 1
  fi
  require_stage "$I_DIR/$i_name.err" ready
  if grep -q 'script_step .*response_ok=0' "$I_DIR/$i_name.out"; then
    echo "test: 230 host $i_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$I_DIR/$i_name.out" >&2 || true
    exit 1
  fi
}

cat >"$I_DIR/search.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text cat
key Escape
SCRIPT
run_i230_host search search.txt

cat >"$I_DIR/next.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text cat
key C-s
key Escape
SCRIPT
run_i230_host next next.txt

cat >"$I_DIR/fail.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text cat
text z
key Escape
SCRIPT
run_i230_host fail fail.txt

cat >"$I_DIR/ci.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text CAT
key Escape
SCRIPT
run_i230_host ci ci.txt

cat >"$I_DIR/nowrap.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text cat
key C-s
key C-s
key C-s
key Escape
SCRIPT
run_i230_host nowrap nowrap.txt

cat >"$I_DIR/prev.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text cat
key Enter
key C-s
key C-s
key Escape
SCRIPT
run_i230_host prev prev.txt

cat >"$I_DIR/back.txt" <<'SCRIPT'
open-file search.txt 1 1
key C-s
text cat
key C-r
key Escape
SCRIPT
run_i230_host back back.txt

grep -q '^info host_search_bar active=1 .* icon_count=4 .* query_len=3 query_cols=3 failed=0 has_match=1 match_start=0 match_end=3 backward=0 source=render$' \
  "$I_DIR/search.out" || {
  echo "test: 230 search bar geometry/match log missing (first match)" >&2
  grep 'host_search_bar' "$I_DIR/search.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar active=1 .* query_len=3 query_cols=3 failed=0 has_match=1 match_start=8 match_end=11 backward=0 source=render$' \
  "$I_DIR/next.out" || {
  echo "test: 230 next-match search bar log missing" >&2
  grep 'host_search_bar' "$I_DIR/next.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar active=1 .* query_len=4 query_cols=4 failed=1 has_match=0 .* source=render$' \
  "$I_DIR/fail.out" || {
  echo "test: 230 failed-search log missing" >&2
  grep 'host_search_bar' "$I_DIR/fail.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar active=1 .* query_len=3 query_cols=3 failed=0 has_match=1 match_start=0 match_end=3 backward=0 source=render$' \
  "$I_DIR/ci.out" || {
  echo "test: 230 case-insensitive search match log missing" >&2
  grep 'host_search_bar' "$I_DIR/ci.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar active=1 .* query_len=3 query_cols=3 failed=1 has_match=0 .* source=render$' \
  "$I_DIR/nowrap.out" || {
  echo "test: 230 no-wrap failed-search log missing" >&2
  grep 'host_search_bar' "$I_DIR/nowrap.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar active=1 .* query_len=3 query_cols=3 failed=0 has_match=1 match_start=8 match_end=11 backward=0 source=render$' \
  "$I_DIR/prev.out" || {
  echo "test: 230 double C-s previous-query search log missing" >&2
  grep 'host_search_bar' "$I_DIR/prev.out" >&2 || true
  exit 1
}
grep -q '^info host_status text="search forward: cat' "$I_DIR/search.out" || {
  echo "test: 230 forward search Bred-style status log missing" >&2
  grep '^info host_status ' "$I_DIR/search.out" >&2 || true
  exit 1
}
grep -q '^info host_status text="search backward: cat' "$I_DIR/back.out" || {
  echo "test: 230 backward search Bred-style status log missing" >&2
  grep '^info host_status ' "$I_DIR/back.out" >&2 || true
  exit 1
}
if grep -q 'I-search:' "$I_DIR"/*.out; then
  echo "test: 230 legacy I-search wording leaked" >&2
  grep 'I-search:' "$I_DIR"/*.out >&2 || true
  exit 1
fi
if cmp -s "$I_STEPS/search/step-03.ppm" "$I_STEPS/next/step-04.ppm"; then
  echo "test: 230 repeat search did not move the current-match highlight" >&2
  exit 1
fi

node - "$I_DIR" <<'NODE'
const Fs = require('fs')
const [ dir ] = process.argv.slice(2)
function fail(m) { console.error('test: 230 ' + m); process.exit(1) }
function readPPM(file) {
  const b = Fs.readFileSync(file)
  let pos = 0
  const tok = () => {
    while (pos < b.length && b[pos] <= 32) pos++
    const s = pos
    while (pos < b.length && b[pos] > 32) pos++
    return b.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (b[pos] === 13 && b[pos + 1] === 10) pos += 2
  else pos++
  return { w, h, data: b.subarray(pos) }
}
function countBand(im, y0, y1, rgb, x0, x1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++) {
    for (let x = Math.max(0, x0 || 0); x < Math.min(im.w, x1 || im.w); x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === rgb[0] && im.data[i + 1] === rgb[1] &&
          im.data[i + 2] === rgb[2]) n++
    }
  }
  return n
}
function geom(name) {
  const text = Fs.readFileSync(dir + '/' + name + '.out', 'utf8')
  const lines = text.split('\n').filter(l =>
    l.startsWith('info host_search_bar active=1 '))
  if (!lines.length) fail(name + ' missing host_search_bar active log')
  const line = lines[lines.length - 1]
  const get = re => {
    const m = line.match(re)
    if (!m) fail(name + ' host_search_bar field missing: ' + re + ' in ' + line)
    return Number(m[1])
  }
  return {
    line,
    x: get(/ x=(\d+) /), y: get(/ y=(\d+) /), w: get(/ w=(\d+) /),
    h: get(/ h=(\d+) /), line_h: get(/ line_h=(\d+) /),
    content_y: get(/ content_y=(\d+) /), icon_size: get(/ icon_size=(\d+) /),
    icon0: get(/ icon_x=(-?\d+),/), icon1: get(/ icon_x=-?\d+,(-?\d+),/),
    icon2: get(/ icon_x=-?\d+,-?\d+,(-?\d+),/),
    icon3: get(/ icon_x=-?\d+,-?\d+,-?\d+,(-?\d+)/),
    text_x: get(/ text_x=(\d+) /), text_w: get(/ text_w=(\d+) /),
    scale: get(/ scale=(\d+) /)
  }
}
const SELECTION = [ 0x08, 0x3e, 0x55 ]
const CURRENT = [ 0x26, 0x8b, 0xd2 ]
function checkHighlight(name, ppm, expectAll, expectCurrent) {
  const g = geom(name)
  const im = readPPM(dir + '/' + ppm)
  const bar = countBand(im, g.y, g.y + g.h, CURRENT)
  // The search bar covers the modeline row height (line_h + 2px); probe the
  // first content row below it so bar icons/query cannot be counted as
  // current-match background.
  const band0 = Math.max(g.content_y, g.y + g.h)
  const textX0 = g.x + 32
  const textX1 = g.x + g.w - 32
  const all = countBand(im, band0, band0 + g.line_h, SELECTION, textX0, textX1)
  const cur = countBand(im, band0, band0 + g.line_h, CURRENT, textX0, textX1)
  console.log('  ' + name + ': bar_blue=' + bar + ' all=' + all +
              ' current=' + cur)
  if (bar < 40) fail(name + ' search bar icons/query not rendered blue: ' + bar)
  if (expectAll && all < 40) fail(name + ' all-match highlight missing: ' + all)
  if (!expectAll && all !== 0) fail(name + ' all-match highlight not cleared: ' + all)
  if (expectCurrent && cur < 40) fail(name + ' current-match highlight missing: ' + cur)
  if (!expectCurrent && cur !== 0)
    fail(name + ' current-match highlight not cleared: ' + cur)
  if (!(g.icon0 < g.icon1 && g.icon1 < g.icon2 && g.icon2 < g.icon3 &&
        g.icon3 + g.icon_size <= g.text_x && g.text_x + g.text_w <= g.x + g.w))
    fail(name + ' search bar icon/text geometry invalid: ' + g.line)
}
checkHighlight('search', 'steps/search/step-03.ppm', true, true)
checkHighlight('next', 'steps/next/step-04.ppm', true, true)
checkHighlight('fail', 'steps/fail/step-04.ppm', false, false)
checkHighlight('ci', 'steps/ci/step-03.ppm', true, true)

// Generate a pointer script from the probe geometry: down/up/done/cancel icon
// centers at logical (unscaled) coordinates.
const g = geom('search')
const s = g.scale
const cy = ((g.y + g.h / 2) / s).toFixed(3)
const cx = i => ((g.icon0 + (g.icon1 - g.icon0) * i + g.icon_size / 2) / s)
  .toFixed(3)
const script = [
  'open-file search.txt 1 1',
  'key C-s',
  'text cat',
  'click-at ' + cx(1) + ' ' + cy,
  'click-at ' + cx(0) + ' ' + cy,
  'click-at ' + cx(3) + ' ' + cy,
  'key C-s',
  'text cat',
  'click-at ' + cx(2) + ' ' + cy
]
Fs.writeFileSync(dir + '/pointer.txt', script.join('\n') + '\n')
NODE

run_i230_host pointer pointer.txt
grep -q '^info host_search_bar_pointer action=next hit=down source=pointer ' \
  "$I_DIR/pointer.out" || {
  echo "test: 230 pointer next icon click missing" >&2
  grep 'host_search_bar_pointer' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar_pointer action=previous hit=up source=pointer ' \
  "$I_DIR/pointer.out" || {
  echo "test: 230 pointer previous icon click missing" >&2
  grep 'host_search_bar_pointer' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar_pointer action=done hit=done source=pointer ' \
  "$I_DIR/pointer.out" || {
  echo "test: 230 pointer done icon click missing" >&2
  grep 'host_search_bar_pointer' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar_pointer action=done key=Enter ok=1 source=pointer$' \
  "$I_DIR/pointer.out" || {
  echo "test: 230 pointer done key action missing" >&2
  grep 'host_search_bar_pointer' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar_pointer action=cancel hit=cancel source=pointer ' \
  "$I_DIR/pointer.out" || {
  echo "test: 230 pointer cancel icon click missing" >&2
  grep 'host_search_bar_pointer' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar_pointer action=cancel key=C-g ok=1 source=pointer$' \
  "$I_DIR/pointer.out" || {
  echo "test: 230 pointer cancel key action missing" >&2
  grep 'host_search_bar_pointer' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
grep -q '^info host_search_bar active=0 ' "$I_DIR/pointer.out" || {
  echo "test: 230 search bar inactive log after cancel missing" >&2
  grep 'host_search_bar' "$I_DIR/pointer.out" >&2 || true
  exit 1
}
if grep -Fq "$I_TOKEN_VALUE" "$I_DIR"/*.out "$I_DIR"/*.err "$I_DIR"/*.ppm; then
  echo "test: 230 capability token leaked" >&2
  exit 1
fi

cat >"$I_DIR/quit.jsonl" <<'QUIT'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
QUIT
node "$AGENT_CLI" --socket "$I_SOCK" --token-file "$I_TOKEN" --role command \
  --session ses_i230_quit <"$I_DIR/quit.jsonl" \
  >"$I_DIR/quit.out" 2>"$I_DIR/quit.err" || true
kill -TERM "$SVC_PID" 2>/dev/null || true
wait "$SVC_PID" 2>/dev/null || true
SVC_PID=""
echo "test: PASS Bred-style search bar icons + all/current match highlights + pointer actions"
