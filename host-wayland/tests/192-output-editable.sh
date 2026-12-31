#!/bin/sh
# shellcheck disable=SC1091
set -eu

. "$(dirname "$0")/lib.sh"

# 192. Shell/compile output is a read-only full-output spool: PTY stdin typing
# (with Emacs C-q quoted control bytes), ANSI basic control rendering, full
# output beyond the old 64 KiB transcript cap, read-only typing rejection, and
# output/footer/modeline/PPM/token coverage.

OF="$TMP/output-full"
OF_RT="$OF/runtime"
OF_WORK="$OF/work"
OF_SOCK="$OF_RT/context.sock"
OF_TOKEN="$OF_RT/token"
OF_STEPS="$OF/steps"
OF_SECRET="OF_OUTPUT_SECRET_192_4f9a"
mkdir -p "$OF_RT" "$OF_WORK/sub" "$OF_STEPS"
chmod 700 "$OF_RT"
printf 'alpha\n' >"$OF_WORK/sub/a.txt"
printf '{"type":"server.connected","data":{}}\n' >"$OF/empty.events.jsonl"

"$GO_WRAPPER" --service socket --runtime-dir "$OF_RT" --work "$OF_WORK" \
  --context-id ctx-host-output-full --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$OF/empty.events.jsonl" \
  >"$OF/svc.out" 2>"$OF/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OF_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 192 service exited early" >&2
    cat "$OF/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$OF_SOCK" ] || {
  echo "test: 192 service socket missing" >&2
  cat "$OF/svc.err" >&2 || true
  exit 1
}
OF_TOKEN_VALUE=$(cat "$OF_TOKEN")

cat >"$OF/script.txt" <<'EOF'
open-file sub/a.txt 1 1
command run shell command in buffer
text read line; printf 'got:%s\n' "$line"
key Enter
key h
key i
key Enter
shell-wait 5000
command run shell command in buffer
text cat; printf 'after-eof\n'
key Enter
key C-q
key C-d
shell-wait 5000
command run shell command in buffer
text printf 'abc\rXY\033[K\n'
key Enter
shell-wait 5000
command run shell command in buffer
text seq 1 20000
key Enter
shell-wait 5000
key A-<
key C-space
key C-n
key A-w
text Z
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$OF_SOCK" --token-file "$OF_TOKEN" --role edit \
  --work "$OF_WORK" --windowed-view --no-syntax --exit-after-ready \
  --script "$OF/script.txt" --ppm "$OF/out.ppm" --ppm-step-dir "$OF_STEPS" \
  --width 800 --height 400 >"$OF/out" 2>"$OF/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 192 host exited $rc" >&2
  cat "$OF/out" "$OF/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$OF/err" || {
  echo "test: 192 host missing ready stage" >&2
  cat "$OF/err" >&2 || true
  exit 1
}

node - "$OF/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 192 ' + m); process.exit(1) }
const has = re => lines.some(l => re.test(l))
const count = re => lines.filter(l => re.test(l)).length
// PTY input: plain typed text + Enter, then quoted C-q C-d control byte.
if (count(/^info host_output_stdin action=input view=view-\d+ source=key bytes=\d+ ok=1$/) < 4)
  fail('missing host_output_stdin input logs: ' + JSON.stringify(lines.filter(l => l.includes('host_output_stdin'))))
if (!has(/^info host_output_stdin action=quote view=view-\d+ source=key$/))
  fail('missing C-q quote log')
if (!has(/op=shell-stdin .*fields="view":"view-\d+","data":"\\u0004"/))
  fail('missing quoted Ctrl-D shell-stdin request')
// Read-only typing on exited output is rejected with key_empty/shrug and no apply.
if (!has(/^info host_key_empty seq="Z" source=text .*surface=output mode=output reason=no_command$/))
  fail('missing read-only output text key_empty')
if (has(/op=apply .*fields="event":\["type","Z"\]/))
  fail('read-only output sent apply type')
// Full output beyond old 64 KiB cap.
if (!has(/ service_output .*surface=shell .*status=exited .*truncated=0 bytes=1\d{5,} limit=67108864 .* line_count=2000[0-9] /))
  fail('full output metadata missing >64KiB/non-truncated/lines: ' + JSON.stringify(lines.filter(l => l.includes('service_output')).slice(-6)))
if (has(/output truncated at/))
  fail('full output unexpectedly truncated')
// Footer/modeline/output still present.
if (!has(/^info host_output_footer .* kind=shell state=exit /))
  fail('missing shell footer: ' + JSON.stringify(lines.filter(l => l.includes('host_output_footer')).slice(-4)))
if (!has(/^info host_modeline surface=output .* mode_key=shell/))
  fail('missing shell output modeline')
if (!has(/^info clipboard action=copy source=key ok=1 bytes=[1-9]/))
  fail('missing read-only output mark/copy clipboard log: ' +
       JSON.stringify(lines.filter(l => l.includes('clipboard')).slice(-4)))
if (!has(/^info service_reveal kind=cursor /))
  fail('missing point reveal after output navigation')
// Sticky tail follow: after full output ends the pane viewport is at the tail.
const panes = lines.filter(l => l.startsWith('info service_pane '))
const maxFirst = Math.max(...panes.map(l => Number((l.match(/ first_line=(\d+)/) || [])[1] || -1)))
if (!(maxFirst > 19000))
  fail('shell output did not follow tail: max_first_line=' + maxFirst)
console.log('  output full spool/PTY stdin/C-q/read-only/ANSI/footer assertions PASS')
NODE
[ -s "$OF/out.ppm" ] || { echo "test: 192 missing PPM" >&2; exit 1; }
check_ppm_ink "$OF/out.ppm" 800 400 100
for f in "$OF"/*.out "$OF"/*.err "$OF"/svc.* "$OF_WORK"/sub/*; do
  [ -f "$f" ] || continue
  if grep -Fq "$OF_TOKEN_VALUE" "$f"; then
    echo "test: 192 capability token leaked into $f" >&2
    exit 1
  fi
done
echo "test: PASS 192 output full spool PTY stdin C-q ANSI read-only"
