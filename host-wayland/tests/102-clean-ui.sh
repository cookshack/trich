#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- clean visible A-x/list UI regression (no telemetry) ----------
CL_DIR="$TMP/cleanui"
CL_RUNTIME="$CL_DIR/runtime"
CL_WORK="$CL_DIR/work"
CL_SOCK="$CL_RUNTIME/context.sock"
CL_TOKEN="$CL_RUNTIME/token"
CL_STEPS="$CL_DIR/steps"
mkdir -p "$CL_RUNTIME" "$CL_WORK" "$CL_STEPS"
chmod 700 "$CL_RUNTIME"
printf 'package parser\n' >"$CL_WORK/parser.go"
"$GO_WRAPPER" --service socket --runtime-dir "$CL_RUNTIME" --work "$CL_WORK" \
  --context-id ctx-host-cleanui --role command --subscribe-queue 8 \
  --response-queue 64 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CL_DIR/svc.out" 2>"$CL_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CL_SOCK" ] && [ "$i" -lt 250 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$CL_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$CL_SOCK" ] || { cat "$CL_DIR/svc.err" >&2; exit 1; }
CL_TOKEN_VALUE=$(cat "$CL_TOKEN")
cat >"$CL_DIR/script.txt" <<'SCRIPT'
open-file parser.go 1 1
focus ses_main
key A-x
text pane
key Escape
command run buffers
key Escape
command run options
key Escape
key C-x l
text 2
key Escape
key A-g o
key Escape
key A-g o
key Escape
command run open recent
key Escape
command run search files
text package
key Enter
search wait 5000
key Escape
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$CL_SOCK" --token-file "$CL_TOKEN" --role edit --work "$CL_WORK" \
  --exit-after-ready --script "$CL_DIR/script.txt" \
  --ppm-step-dir "$CL_STEPS" --ppm "$CL_DIR/clean.ppm" \
  --width 800 --height 400 >"$CL_DIR/run.out" 2>"$CL_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: cleanui host exited $rc" >&2
  cat "$CL_DIR/run.out" "$CL_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$CL_DIR/run.out"; then
  echo "test: cleanui script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$CL_DIR/run.out" >&2 || true
  exit 1
fi
if grep -Fq "$CL_TOKEN_VALUE" "$CL_DIR"/run.out "$CL_DIR"/run.err \
   "$CL_DIR"/svc.out "$CL_DIR"/svc.err "$CL_DIR"/clean.ppm; then
  echo "test: cleanui leaked capability token" >&2
  exit 1
fi
node - "$CL_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: cleanui ' + m); process.exit(1) }
const statuses = lines.filter(l => l.startsWith('info host_status '))
if (!statuses.length) fail('missing host_status evidence')
const telemetry = /\b(commands|selection|matches|shown|recents|count|scroll|total|filter|truncated|mode|case|path|sessions|active_session|active_index|attention|row|row_id|permission|question|attn)=/
for (const l of statuses) {
  if (telemetry.test(l))
    fail('diagnostic telemetry in visible status evidence: ' + l)
  if (/Host prompt \[execute\]:/.test(l))
    fail('old execute diagnostic prompt status: ' + l)
  if (/Enter open|Esc\/C-g cancel|Esc cancel|Up\/Down select|Enter select|n\/p hunk|C-x n next|C-x v steer/.test(l))
    fail('removed key hint/legend in visible status: ' + l)
}
for (const l of lines) {
  if (!/^info (host_ui_text|host_status|host_prompt_dialog|host_assist) /.test(l)) continue
  if (/Enter open|Esc\/C-g cancel|Esc cancel|Up\/Down select|Enter select|n\/p hunk|Tab: |Space: toggle|Enter: create|Esc: cancel|C-x n next|C-x v steer|y allow|q answer|Keys: n next|Up\/Down\/Page scroll|\(A-x options\)/.test(l))
    fail('removed visible key legend in render/log: ' + l)
}
const ui = lines.filter(l => l.startsWith('info host_ui_text '))
if (!ui.some(l => /^info host_ui_text kind=session-picker text="Sessions" source=render$/.test(l)))
  fail('clean session picker header missing')
if (!ui.some(l => /^info host_ui_text kind=attention text="Code Overview" source=render$/.test(l)))
  fail('clean Code Overview header missing')
function has(re, desc) {
  if (!statuses.some(l => re.test(l)))
    fail(desc + ' missing in ' + JSON.stringify(statuses.slice(-12)))
}
has(/^info host_status text="Execute: pane" theme=dark$/, 'clean A-x log-safe status')
has(/^info host_status text="Buffers" theme=dark$/, 'clean Buffers log-safe status')
has(/^info host_status text="Options" theme=dark$/, 'clean Options log-safe status')
const modelines = lines.filter(l => l.startsWith('info host_modeline '))
if (!modelines.some(l => / surface=execute .* mode_key=execute mode_name=Execute .* icon_kind=badge .* label="Execute" .* focused=1 /.test(l)))
  fail('Execute overlay modeline title missing')
if (!modelines.some(l => / surface=buffers .* mode_key=buffers mode_name=Buffers .* icon_kind=badge .* label="Buffers" /.test(l)))
  fail('Buffers modeline title/icon missing')
if (!modelines.some(l => / surface=options .* mode_key=options mode_name=Options .* icon=options icon_kind=options .* label="Options" /.test(l)))
  fail('Options modeline title/gear icon missing')
if (modelines.some(l => / surface=(buffers|options) .* mode_key=view mode_name=View /.test(l)))
  fail('builtin list/options still uses generic View modeline')
has(/^info host_status text="Host prompt \[session-picker\]: 2" theme=dark$/, 'clean session picker status')
has(/^info host_status text="Code Overview: 5 pending" theme=dark$/, 'clean Code Overview buffer status')
if (!lines.some(l => /^info host_command .*command="code overview" source=key context=service ok=1 /))
  fail('A-g o code overview command log missing')
if (lines.filter(l => /^info attention_buffer_open ok=1 /.test(l)).length < 2)
  fail('A-g o did not open Code Overview')
has(/^info host_status text="Host prompt \[open-recent\]/, 'clean open recent status')
has(/^info host_status text="Host prompt \[search-results\]: <redacted>  in \./, 'clean search results status')
console.log('  clean A-x/list visible status assertions PASS')
NODE
for cl_step in 04 06 08 11 16 20; do
  check_ppm_ink "$CL_STEPS/step-$cl_step.ppm" 800 400 50
done
check_ppm_ink "$CL_DIR/clean.ppm" 800 400 100
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$CL_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$CL_SOCK" --token-file "$CL_TOKEN" --role command \
  --session ses_cleanui_quit <"$CL_DIR/quit.jsonl" \
  >"$CL_DIR/quit.out" 2>"$CL_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: cleanui service quit rc=$rc" >&2; exit 1; }
echo "test: PASS clean A-x/list visible UI (no diagnostic telemetry/ordinals; status evidence; PPM)"

echo "test: ALL PASS"
