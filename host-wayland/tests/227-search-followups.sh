#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 227. Search/buffers follow-ups:
# - no Switch-to-Buffer or Search modeline duplication; editable modeline is
#   restored after opening a search result;
# - Bred search prompt titles (Search Buffers / Search lines / Search files
#   [recursively]);
# - Search Files header resolves "." to the actual home-shortened dir with
#   clickable path-element links (click opens that dir);
# - search result filenames home-shortened / query not leaked.
D="$TMP/search227"
HOME_DIR="$D/home"
WORK="$HOME_DIR/proj"
RT="$D/runtime"
SOCK="$RT/context.sock"
TOKEN="$RT/token"
STEPS="$D/steps"
mkdir -p "$RT" "$WORK/sub" "$STEPS"
chmod 700 "$RT"
printf 'alpha NEEDLE227\nsecond line\n' >"$WORK/a.txt"
printf 'beta needle227\n' >"$WORK/sub/b.txt"
WORK_REAL=$(CDPATH= cd -- "$WORK" && pwd -P)
"$GO_WRAPPER" --service socket --runtime-dir "$RT" --work "$WORK" \
  --context-id ctx-host-s227 --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 227 service exited early" >&2
    cat "$D/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$SOCK" ] || {
  echo "test: 227 context socket did not appear" >&2
  cat "$D/svc.err" >&2 || true
  exit 1
}
TOKEN_VALUE=$(cat "$TOKEN")

run_host() {
  name=$1
  script=$2
  set +e
  HOME="$HOME_DIR" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
    --socket "$SOCK" --token-file "$TOKEN" --role edit --work "$WORK" \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$STEPS" --ppm "$D/$name.ppm" \
    --width 800 --height 400 --no-syntax \
    >"$D/$name.out" 2>"$D/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 227 host $name exited $rc" >&2
    cat "$D/$name.out" "$D/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D/$name.err" || {
    echo "test: 227 host $name missing ready stage" >&2
    cat "$D/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'script_step .*response_ok=0' "$D/$name.out"; then
    echo "test: 227 host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$D/$name.out" >&2 || true
    exit 1
  fi
}

printf 'open-file a.txt 1 1\n' >"$D/probe.txt"
run_host probe "$D/probe.txt"

node - "$D/probe.out" "$D/script.txt" <<'NODE'
const fs = require('fs')
const [ out, script ] = process.argv.slice(2)
const text = fs.readFileSync(out, 'utf8')
const vp = text.match(/info viewport cols=(\d+) rows=(\d+) scale=(\d+) cell=([0-9.]+) line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vp) throw new Error('missing viewport geometry')
const scale = Number(vp[3])
const cell = Number(vp[4])
const lineH = Number(vp[5])
const top = Number(vp[6])
const panes = [ ...text.matchAll(/^info service_pane .* x=(-?\d+) y=(-?\d+) cols=(\d+) rows=(\d+) .* active=(\d+)/gm) ]
const active = panes.filter(p => p[5] === '1').pop() || panes.pop()
if (!active) throw new Error('missing active pane geometry')
const px = Number(active[1])
const py = Number(active[2])
const margin = 0 * scale
const x0 = margin + Math.round(px * cell)
// "Search files: NEEDLE227  in ~/proj": prefix width 14+9+5=28,
// path display "~/proj" token "proj" starts at column 2 -> header col 30.
const clickCol = 30
const x = (x0 + 4 * scale + (clickCol + 0.5) * cell) / scale
const y = (top + py * lineH + 0.5 * lineH) / scale
const f = n => n.toFixed(3)
const lines = [
  'open-file a.txt 1 1',
  'command run search buffers',
  'key Escape',
  'command run search lines',
  'key Escape',
  'command run search files',
  'key Escape',
  'command run search files recursively',
  'key Escape',
  'command run search files',
  'text NEEDLE227',
  'key Enter',
  'search wait 1000',
  'search status',
  'key Enter',
  'search status',
  'command run search buffers',
  'text NEEDLE227',
  'key Enter',
  'search wait 1000',
  'key Enter',
  'command run search files',
  'text NEEDLE227',
  'key Enter',
  'search wait 1000',
  'click-at ' + f(x) + ' ' + f(y),
]
fs.writeFileSync(script, lines.join('\n') + '\n')
NODE

run_host main "$D/script.txt"

if grep -E '^info (search_|host_prompt|host_status|host_ui_text|script_step|window_request)' \
    "$D/main.out" | grep -Fq "NEEDLE227"; then
  echo "test: 227 search query leaked into search/prompt logs" >&2
  exit 1
fi
if grep -Fq "$TOKEN_VALUE" "$D/main.out" "$D/main.err" "$D/main.ppm"; then
  echo "test: 227 capability token leaked" >&2
  exit 1
fi
node - "$D/main.out" "$WORK_REAL" <<'NODE'
const fs = require('fs')
const [ file, work ] = process.argv.slice(2)
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { panels: [], modelines: [], reqs: [], pathClicks: [], statuses: [], searches: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_panel ')) pending.panels.push(line)
  else if (line.startsWith('info host_modeline ')) pending.modelines.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info search_path_click ')) pending.pathClicks.push(line)
  else if (line.startsWith('info search_status ')) pending.searches.push(line)
  else if (line.startsWith('info host_status ')) pending.statuses.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { panels: [], modelines: [], reqs: [], pathClicks: [], statuses: [], searches: [] }
    }
  }
}
function fail(msg) { console.error('test: 227 ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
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
// Bred prompt titles for all search commands.
one(step(2).panels, /^info host_prompt_panel active=1 kind=search-query .* title="Search Buffers"/, 'Search Buffers prompt title')
one(step(4).panels, /^info host_prompt_panel active=1 kind=search-query .* title="Search lines"/, 'Search lines prompt title')
one(step(6).panels, /^info host_prompt_panel active=1 kind=search-query .* title="Search files"/, 'Search files prompt title')
one(step(8).panels, /^info host_prompt_panel active=1 kind=search-query .* title="Search files recursively"/, 'Search files recursively prompt title')
// Search result buffer has no duplicated modeline; opening result restores
// normal editable modeline (never stuck on Search Buffers/Search files).
if (!/active_kind=builtin active_title="Search"/.test(step(12).line))
  fail('search files result is not a builtin buffer: ' + step(12).line)
none(step(12).modelines, /label="(Search|Search Buffers|Search files|Search lines|Switch to Buffer)"/, 'hidden search result modeline')
one(step(12).modelines, /^info host_modeline surface=service .* mode_key=- .* label=""/, 'search result modeline hidden')
if (!/active_kind=editable active_title=".*a\.txt"/.test(step(15).line))
  fail('search files Enter did not open a.txt: ' + step(15).line)
one(step(15).modelines, /^info host_modeline surface=editable .* label="a\.txt" /, 'editable modeline restored after search open')
none(step(15).modelines, /label="(Search|Search Buffers|Search files|Search lines)"/, 'stale search modeline after open')
if (!/active_kind=editable active_title=".*a\.txt"/.test(step(21).line))
  fail('search buffers Enter did not open a.txt: ' + step(21).line)
one(step(21).modelines, /^info host_modeline surface=editable .* label="a\.txt" /, 'editable modeline restored after buffer search')
none(step(21).modelines, /label="(Search|Search Buffers|Search files|Search lines)"/, 'stale buffer-search modeline')
// Header path link: actual dir is resolved (~/proj display) and clicking the
// "proj" segment opens that absolute directory.
if (!/active_kind=builtin active_title="Search"/.test(step(25).line))
  fail('search files result missing before path click: ' + step(25).line)
one(step(26).pathClicks, /^info search_path_click action=navigate source=pointer target_hash=[0-9a-f]{16} path_len=\d+ ok=1 response_ok=1 code=$/, 'search header path link click')
one(step(26).reqs, new RegExp('op=open-dir .*"path":"' + work.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '"'), 'search header path opens actual dir')
if (!/active_kind=listing active_title="Dir .*proj"/.test(step(26).line))
  fail('search header path click did not open Dir: ' + step(26).line)
// No duplicated Switch-to-Buffer/Search modelines anywhere.
for (const l of lines) {
  if (l.startsWith('info host_modeline ') &&
      /label="(Switch to Buffer|Search Buffers|Search lines|Search files)/.test(l))
    fail('duplicated special modeline leaked: ' + l)
}
console.log('  search follow-up prompt/modeline/path/title assertions PASS')
NODE
check_ppm_ink "$STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$STEPS/step-25.ppm" 800 400 100
echo "test: PASS 227 search prompt titles/modeline suppression/header path links"
