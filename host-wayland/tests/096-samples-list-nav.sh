#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- samples: normal Dir view in current pane, editable files ----------------
SH_DIR="$TMP/samples-headless"
SH_RUNTIME="$SH_DIR/runtime"
SH_WORK="$SH_DIR/work"
SH_WORK_SAMPLES="$SH_WORK/samples"
SH_EXT_RUNTIME="$SH_DIR/ext-runtime"
SH_EXT_WORK="$SH_DIR/ext-work"
SH_EXT_SAMPLES="$SH_DIR/ext-samples"
SH_SOCK="$SH_RUNTIME/context.sock"
SH_TOKEN="$SH_RUNTIME/token"
mkdir -p "$SH_RUNTIME" "$SH_WORK_SAMPLES" "$SH_EXT_RUNTIME" "$SH_EXT_WORK" "$SH_EXT_SAMPLES"
chmod 700 "$SH_RUNTIME" "$SH_EXT_RUNTIME"
printf 'alpha\n' >"$SH_WORK/a.txt"
printf 'package main\n\nfunc main() {}\n' >"$SH_WORK_SAMPLES/go.go"
: >"$SH_DIR/empty.events.jsonl"
start_sh_service() {
  work=$1
  runtime=$2
  ctx=$3
  : >"$SH_DIR/svc.out"
  : >"$SH_DIR/svc.err"
  "$GO_WRAPPER" --service socket --runtime-dir "$runtime" \
    --work "$work" --context-id "$ctx" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$SH_DIR/empty.events.jsonl" \
    >>"$SH_DIR/svc.out" 2>>"$SH_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$runtime/context.sock" ] && [ "$i" -lt 300 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || { cat "$SH_DIR/svc.err" >&2; exit 1; }
    sleep 0.02; i=$((i + 1))
  done
  [ -S "$runtime/context.sock" ] || { cat "$SH_DIR/svc.err" >&2; exit 1; }
}
stop_sh_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

# A: samples directory inside the workspace keeps workspace-relative paths.
start_sh_service "$SH_WORK" "$SH_RUNTIME" ctx-samples-ws
cat >"$SH_DIR/ws.txt" <<'SCRIPT'
open-file a.txt 1 1
samples open
samples status
dir select 0
key Enter
samples status
text X
key C-x C-s
key C-x C-j
samples status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$SH_SOCK" --token-file "$SH_TOKEN" --role edit \
  --exit-after-ready --script "$SH_DIR/ws.txt" \
  --samples-dir "$SH_WORK_SAMPLES" \
  --ppm "$SH_DIR/ws.ppm" --width 800 --height 400 \
  >"$SH_DIR/ws.out" 2>"$SH_DIR/ws.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: samples ws host rc=$rc" >&2; cat "$SH_DIR/ws.out" "$SH_DIR/ws.err" >&2; exit 1; }
if grep -q 'response_ok=0' "$SH_DIR/ws.out" || grep -q '^info service_response .*ok=0' "$SH_DIR/ws.out"; then
  echo "test: samples ws rejected action" >&2
  grep -E 'response_ok=0|service_response .*ok=0' "$SH_DIR/ws.out" >&2 || true
  exit 1
fi
node - "$SH_DIR/ws.out" "$SH_WORK_SAMPLES" <<'NODE'
const Fs = require('fs')
const [ out, samplesDir ] = process.argv.slice(2)
const text = Fs.readFileSync(out, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: samples ws ' + m); process.exit(1) }
function one(re, desc) { if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re) }
one(/^info samples_open ok=1 active=1 mode=dir files=1 selection=0 source=script$/, 'workspace samples_open')
one(/^info service_listing .* path=samples cursor=0 entries=1 lines=1 .*/, 'workspace samples Dir')
one(/^info service_surface .* kind=editable surface=document buffer=samples\/go\.go modified=1 /, 'workspace sample editable modified')
one(/^info service_surface .* kind=editable surface=document buffer=samples\/go\.go modified=0 /, 'workspace sample editable saved')
one(/^info service_listing .* path=samples .* selection=samples\/go\.go /, 'workspace sample reveal selection')
one(/^info script_step .* command=samples open <redacted> .* active_kind=listing active_title="Dir samples" /, 'workspace samples active Dir')
one(/^info script_step .* command=key Enter .* active_kind=editable active_title="samples\/go\.go" /, 'workspace sample Enter editable')
one(/^info script_step .* command=key C-x C-j .* active_kind=listing active_title="Dir samples" /, 'workspace sample parent Dir')
if (text.includes(samplesDir))
  fail('workspace absolute samples path leaked')
if (Fs.readFileSync(samplesDir + '/go.go', 'utf8').startsWith('Xpackage main') == false)
  fail('workspace sample save did not update file')
console.log('  samples workspace-inside Dir/editable/parent assertions PASS')
NODE
stop_sh_service
if grep -Fq "$SH_DIR/svc" "$SH_DIR/ws.out" 2>/dev/null; then :; fi
if grep -Fq "$SH_WORK_SAMPLES" "$SH_DIR/svc.out" "$SH_DIR/svc.err" "$SH_DIR/ws.err"; then
  echo "test: samples ws absolute path leaked into logs" >&2
  exit 1
fi

# B: external samples dir uses bounded @samples alias, opens in current split pane.
printf 'alpha\n' >"$SH_EXT_WORK/a.txt"
printf 'beta\n' >"$SH_EXT_WORK/b.txt"
printf 'secret-ext-row\n' >"$SH_EXT_WORK/hidden.txt"
printf 'external-sample-body\n' >"$SH_EXT_SAMPLES/go.go"
printf '{\n  "long": "%s"\n}\n' "$(printf 'x%.0s' $(seq 1 300))" >"$SH_EXT_SAMPLES/json.json"
printf 'external-hidden-body\n' >"$SH_EXT_SAMPLES/.hidden.txt"
ln -s "$SH_EXT_WORK/hidden.txt" "$SH_EXT_SAMPLES/escape.txt"
start_sh_service "$SH_EXT_WORK" "$SH_EXT_RUNTIME" ctx-samples-ext
cp "$SH_EXT_RUNTIME/token" "$SH_DIR/ext-token"
cat >"$SH_DIR/ext.txt" <<'SCRIPT'
open-file a.txt 1 1
command run split
samples open
samples status
key C-h k
key q
key Escape
dir sort name
dir select 1
key Enter
samples status
text Y
key C-x C-s
key C-x C-j
samples status
key q
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 35 "$BIN" \
  --socket "$SH_EXT_RUNTIME/context.sock" --token-file "$SH_DIR/ext-token" --role edit \
  --exit-after-ready --script "$SH_DIR/ext.txt" \
  --samples-dir "$SH_EXT_SAMPLES" \
  --ppm "$SH_DIR/ext.ppm" --width 800 --height 400 \
  >"$SH_DIR/ext.out" 2>"$SH_DIR/ext.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { echo "test: samples ext host rc=$rc" >&2; cat "$SH_DIR/ext.out" "$SH_DIR/ext.err" >&2; exit 1; }
if grep -q 'response_ok=0' "$SH_DIR/ext.out" || grep -q '^info service_response .*ok=0' "$SH_DIR/ext.out"; then
  echo "test: samples ext rejected action" >&2
  grep -E 'response_ok=0|service_response .*ok=0' "$SH_DIR/ext.out" >&2 || true
  exit 1
fi
node - "$SH_DIR/ext.out" "$SH_EXT_SAMPLES" <<'NODE'
const Fs = require('fs')
const [ out, samplesDirArg ] = process.argv.slice(2)
const samplesDir = Fs.realpathSync(samplesDirArg)
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const text = Fs.readFileSync(out, 'utf8')
const lines = text.split('\n')
function fail(m) { console.error('test: samples ext ' + m); process.exit(1) }
function one(t, desc) {
  const re = t instanceof RegExp ? t : new RegExp(t)
  if (!lines.some(l => re.test(l))) fail(desc + ' missing ' + re)
}
const escDir = esc(samplesDir)
one(/^info samples_open ok=1 active=1 mode=dir files=3 selection=0 source=script$/, 'external samples_open')
one('^info service_listing .* path=' + escDir + ' cursor=0 entries=3 lines=3 .* sort=time-desc ', 'external samples Dir')
one(/^info script_step .* command=command run split .* panes=2 .* active_kind=editable active_title="a\.txt" /, 'split setup')
one(new RegExp('^info script_step .* command=samples open <redacted> .* panes=2 .* active_kind=listing active_title="Dir ' + escDir + '" '), 'external samples current split pane')
one(/^info describe_key key="q" command="bury" desc="Bury current buffer and switch to next" context="service" mode=dir found=1$/, 'external samples C-h k on Dir')
one(new RegExp('^info script_step .* command=key Enter .* panes=2 .* active_kind=editable active_title="' + escDir + '/go\\.go" '), 'external sample editable')
one(new RegExp('^info service_surface .* kind=editable surface=document buffer=' + escDir + '/go\\.go modified=1 '), 'external sample modified')
one(new RegExp('^info service_surface .* kind=editable surface=document buffer=' + escDir + '/go\\.go modified=0 '), 'external sample saved')
one(new RegExp('^info script_step .* command=key C-x C-j .* panes=2 .* active_kind=listing active_title="Dir ' + escDir + '" '), 'external sample parent Dir')
one(/^info host_bury action=bury source=key ok=1 result=ok /, 'external samples bury')
if (/samples_view|samples_select|samples_scroll|mode=picker|mode=viewer/.test(text))
  fail('legacy samples overlay log present')
if (text.includes('@samples'))
  fail('legacy @samples alias surfaced in output')
if (text.includes('external-hidden-body') || text.includes('secret-ext-row'))
  fail('external hidden/secret content leaked')
if (Fs.readFileSync(samplesDir + '/go.go', 'utf8').startsWith('Yexternal-sample-body') == false)
  fail('external sample save did not update file')
console.log('  samples external ordinary Dir/split/editable/keys/parent/bury assertions PASS')
NODE
check_ppm_ink "$SH_DIR/ext.ppm" 800 400 100
if grep -Fq '@samples' "$SH_DIR/ext.out" "$SH_DIR/ext.err" "$SH_DIR/svc.out" "$SH_DIR/svc.err"; then
  echo "test: samples ext legacy @samples alias surfaced in logs" >&2
  exit 1
fi
if grep -aFq "$(cat "$SH_DIR/ext-token")" "$SH_DIR/ext.out" "$SH_DIR/ext.err" \
    "$SH_DIR/svc.out" "$SH_DIR/svc.err" "$SH_DIR/ext.ppm" 2>/dev/null; then
  echo "test: samples ext capability token leaked" >&2
  exit 1
fi
stop_sh_service
echo "test: PASS samples Dir/editable/current-pane/split/global-keys/alias/redaction under Weston"

# ---------------- focused n/p list navigation parity ----------------
# Non-editable lists, pickers and overlays accept lowercase n/p for next/prev
# exactly like C-n/C-p, including plain Wayland text keypresses; editable
# prompt kinds (execute filter) keep typing n/p.
NAV_DIR="$TMP/navkeys"
NAV_RUNTIME="$NAV_DIR/runtime"
NAV_WORK="$NAV_DIR/work"
NAV_SAMPLES="$NAV_DIR/samples"
NAV_SOCK="$NAV_RUNTIME/context.sock"
NAV_TOKEN="$NAV_RUNTIME/token"
mkdir -p "$NAV_RUNTIME" "$NAV_WORK" "$NAV_SAMPLES"
chmod 700 "$NAV_RUNTIME"
printf 'first\nNAVNEEDLE alpha\nlast\n' >"$NAV_WORK/nav1.txt"
printf 'NAVNEEDLE beta\n' >"$NAV_WORK/nav2.txt"
printf 'top\nNAVNEEDLE gamma\nbottom\n' >"$NAV_WORK/nav3.txt"
for f in a b c; do
  i=1
  while [ "$i" -le 50 ]; do
    printf 'sample %s line %02d\n' "$f" "$i"
    i=$((i + 1))
  done >"$NAV_SAMPLES/$f.txt"
done
cat >"$NAV_DIR/profile.json" <<'EOF'
{"schema":"trich-init/v1","profile":"NavProfile","options":{"core.throwOnWarn.enabled":false},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$NAV_DIR/profile.json"
"$GO_WRAPPER" --service socket --runtime-dir "$NAV_RUNTIME" --work "$NAV_WORK" \
  --context-id ctx-host-navkeys --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$NAV_DIR/svc.out" 2>"$NAV_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$NAV_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$NAV_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$NAV_SOCK" ] || { cat "$NAV_DIR/svc.err" >&2; exit 1; }
NAV_TOKEN_VALUE=$(cat "$NAV_TOKEN")
cat >"$NAV_DIR/script.txt" <<'SCRIPT'
command run options
key C-n
key C-p
key n
key p
text n
text p
key Escape
search open literal
search query NAVNEEDLE
search submit
search wait 5000
key C-n
key C-p
key n
key p
text n
text p
search cancel
open-file nav1.txt 1 1
open-file nav2.txt 1 1
command run open recent
key C-n
key C-p
key n
key p
text n
text p
key Escape
command run describe buffer
key C-n
key C-p
key n
key p
text n
text p
key Escape
command open
text p
text a
text n
text e
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 50 "$BIN" \
  --socket "$NAV_SOCK" --token-file "$NAV_TOKEN" --role edit --work "$NAV_WORK" \
  --profile-config "$NAV_DIR/profile.json" --samples-dir "$NAV_SAMPLES" \
  --exit-after-ready --script "$NAV_DIR/script.txt" \
  --width 800 --height 400 >"$NAV_DIR/run.out" 2>"$NAV_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: navkeys host rc=$rc" >&2
  cat "$NAV_DIR/run.out" "$NAV_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$NAV_DIR/run.out"; then
  echo "test: navkeys script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$NAV_DIR/run.out" >&2 || true
  exit 1
fi
if grep -Fq "$NAV_TOKEN_VALUE" "$NAV_DIR/run.out" "$NAV_DIR/run.err"; then
  echo "test: navkeys leaked capability token" >&2
  exit 1
fi
node - "$NAV_DIR/run.out" <<'NODE'
const Fs = require('fs')
const file = process.argv[2]
const lines = Fs.readFileSync(file, 'utf8').split('\n')
function fail(m) { console.error('test: navkeys ' + m); process.exit(1) }
function checkMoves(label, prefix, re, count) {
  const got = lines.filter(l => l.startsWith(prefix) && !l.includes('action=list '))
  if (got.length !== count) {
    fail(label + ' expected ' + count + ' moves, got ' + got.length + ': ' + JSON.stringify(got))
  }
  for (let i = 0; i < got.length; i++) {
    const want = i % 2 === 0 ? 'next' : 'prev'
    const idx = i % 2 === 0 ? 1 : 0
    if (!re.test(got[i]) || !got[i].includes('action=' + want + ' ') ||
        !got[i].includes('index=' + idx + ' ') ||
        !got[i].includes('source=key') && !got[i].includes('event=key')) {
      fail(label + ' move ' + i + ' mismatch: ' + got[i])
    }
  }
}
checkMoves('options', 'info options_select ', /^info options_select index=[01] count=\d+ /, 6)
checkMoves('search results', 'info search_select ', /^info search_select action=(next|prev) index=[01] count=3 event=key$/, 6)
checkMoves('open-recent', 'info host_prompt_recent kind=open-recent action=',
  /^info host_prompt_recent kind=open-recent action=(next|prev) index=[01] count=2 /, 6)
const dscrolls = lines.filter(l => l.startsWith('info describe_buffer_scroll '))
if (dscrolls.length !== 6) fail('describe expected 6 scrolls, got ' + dscrolls.length)
for (let i = 0; i < dscrolls.length; i++) {
  const down = i % 2 === 0
  if (!dscrolls[i].includes('delta=' + (down ? 1 : -1) + ' ') ||
      !dscrolls[i].includes('source=key')) {
    fail('describe scroll ' + i + ' mismatch: ' + dscrolls[i])
  }
}
const overlays = lines.filter(l => l.startsWith('info execute_overlay '))
if (!overlays.length || !/needle="pane" count=[1-9]/.test(overlays[overlays.length - 1]))
  fail('execute prompt typing of n/p changed: ' + overlays.slice(-3).join(' | '))
console.log('  navkeys n/p parity assertions PASS')
NODE

printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$NAV_DIR/quit.jsonl"
"$AGENT_CLI" --socket "$NAV_SOCK" --token-file "$NAV_TOKEN" --role command \
  --session ses_navkeys_quit <"$NAV_DIR/quit.jsonl" \
  >"$NAV_DIR/quit.out" 2>"$NAV_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: navkeys service quit rc=$rc" >&2; exit 1; }
echo "test: PASS n/p list navigation parity (Options/search/open-recent/describe + prompt typing)"

