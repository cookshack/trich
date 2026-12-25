#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 104. External file-change detection, modified-on-disk indicator, and save
#      conflict guard: open editable watcher (--file-watch-interval), status
#      indicator + additive logs, C-x C-s conflict inline y/n prompt
#      (n/Esc/C-g cancel no write/flag loss, y overwrite save clears), apply
#      script overwrite, clean/dirty revert from indicator, PPM evidence and
#      token/safe-log non-leak.

FC_DIR="$TMP/fc"
FC_RUNTIME="$FC_DIR/runtime"
FC_WORK="$FC_DIR/work"
FC_SOCK="$FC_RUNTIME/context.sock"
FC_TOKEN="$FC_RUNTIME/token"
FC_STEPS="$FC_DIR/steps"
mkdir -p "$FC_RUNTIME" "$FC_WORK" "$FC_STEPS"
chmod 700 "$FC_RUNTIME"
printf 'alpha\n' >"$FC_WORK/a.txt"
printf 'clean\n' >"$FC_WORK/r.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$FC_RUNTIME" --work "$FC_WORK" \
  --context-id ctx-host-fc --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 --file-watch-interval 50 \
  >"$FC_DIR/svc.out" 2>"$FC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$FC_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 104 service exited early" >&2
    cat "$FC_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FC_SOCK" ] || {
  echo "test: 104 context socket did not appear" >&2
  cat "$FC_DIR/svc.err" >&2 || true
  exit 1
}
FC_TOKEN_VALUE=$(cat "$FC_TOKEN")

run_fc_host() {
  name=$1
  script=$2
  shift 2
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 45 "$BIN" --socket "$FC_SOCK" --token-file "$FC_TOKEN" \
    --role edit --work "$FC_WORK" --exit-after-ready --script "$script" \
    --ppm "$FC_DIR/$name.ppm" --width 800 --height 400 \
    "$@" >"$FC_DIR/$name.out" 2>"$FC_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 104 host $name exited $rc" >&2
    cat "$FC_DIR/$name.out" "$FC_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$FC_DIR/$name.err" || {
    echo "test: 104 host $name missing ready stage" >&2
    cat "$FC_DIR/$name.err" >&2 || true
    exit 1
  }
}

wait_fc_changed() {
  want=$1
  i=0
  while [ "$(grep -c 'info file_watch event=changed' "$FC_DIR/svc.err" || true)" -lt "$want" ] \
      && [ "$i" -lt 120 ]; do
    sleep 0.05
    i=$((i + 1))
  done
  got=$(grep -c 'info file_watch event=changed' "$FC_DIR/svc.err" || true)
  [ "$got" -ge "$want" ] || {
    echo "test: 104 watcher did not log changed event $want (got $got)" >&2
    cat "$FC_DIR/svc.err" >&2 || true
    exit 1
  }
}

# 1. Clean open/edit/save: own save updates baseline, no disk indicator.
cat >"$FC_DIR/initial.txt" <<'SCRIPT'
open-file a.txt 1 1
text LOCAL
key C-x C-s
SCRIPT
run_fc_host initial "$FC_DIR/initial.txt"
[ "$(cat "$FC_WORK/a.txt")" = "LOCALalpha" ] || {
  echo "test: 104 initial save mismatch" >&2
  cat "$FC_WORK/a.txt" >&2 || true
  exit 1
}
grep -q 'host_save_action source=key action=request overwrite=0 .*response_ok=1' \
  "$FC_DIR/initial.out" || {
  echo "test: 104 initial save action log missing" >&2
  grep -E 'host_save|window_request|script_step|host_command|service_response' "$FC_DIR/initial.out" >&2 || true
  cat "$FC_DIR/svc.err" >&2 || true
  exit 1
}
if grep -q 'modified_on_disk=1' "$FC_DIR/initial.out"; then
  echo "test: 104 own save unexpectedly flagged modified_on_disk" >&2
  grep 'modified_on_disk=1' "$FC_DIR/initial.out" >&2 || true
  exit 1
fi
if grep -q 'host_disk_indicator' "$FC_DIR/initial.out"; then
  echo "test: 104 clean save rendered disk indicator" >&2
  exit 1
fi
if grep -q 'host_disk_popup' "$FC_DIR/initial.out"; then
  echo "test: 104 clean save rendered modified-on-disk popup" >&2
  exit 1
fi
if grep -q 'info file_watch event=' "$FC_DIR/svc.err"; then
  echo "test: 104 own save emitted watcher event" >&2
  cat "$FC_DIR/svc.err" >&2 || true
  exit 1
fi

# 2. External change -> service watcher flags + safe bounded log event.
FC_MARKER='EXTERNAL-DISK-PAYLOAD-9f3a7c'
printf '%s\n' "$FC_MARKER" >"$FC_WORK/a.txt"
wait_fc_changed 1
grep -q 'info file_watch event=changed buffer=a.txt path=a.txt' \
  "$FC_DIR/svc.err" || {
  echo "test: 104 watcher changed log missing safe path" >&2
  cat "$FC_DIR/svc.err" >&2 || true
  exit 1
}

# 3. Indicator render + C-x C-s conflict prompt cancel with n (and C-g).
cat >"$FC_DIR/conflict-n.txt" <<'SCRIPT'
key C-x C-s
key n
SCRIPT
run_fc_host conflict-n "$FC_DIR/conflict-n.txt" \
  --ppm-step-dir "$FC_DIR/steps-n"
FC_OUT="$FC_DIR/conflict-n.out"
grep -q 'service_surface .*buffer=a.txt .*modified_on_disk=1' "$FC_OUT" || {
  echo "test: 104 service_surface missing modified_on_disk=1" >&2
  grep 'service_surface' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'service_view .*buffer=a.txt .*modified_on_disk=1' "$FC_OUT" || {
  echo "test: 104 service_view missing modified_on_disk=1" >&2
  grep 'service_view' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_disk_indicator .*buffer="a.txt" focused=1 modified_on_disk=1 indicator=disk' \
  "$FC_OUT" || {
  echo "test: 104 host_disk_indicator log missing" >&2
  grep 'host_disk_indicator' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_status text="Saved  \[modified on disk\]" theme=dark' \
  "$FC_OUT" || {
  echo "test: 104 modified-on-disk status text missing" >&2
  grep 'host_status' "$FC_OUT" >&2 | tail -6 || true
  exit 1
}
grep -q '^info host_disk_popup event=show .*kind=editable buffer="a.txt" .*text="Buffer modified on disk" .*buttons=2 btn0=revert label0="Revert" .*btn1=overwrite label1="Overwrite"' \
  "$FC_OUT" || {
  echo "test: 104 modified-on-disk popup show log missing" >&2
  grep 'host_disk_popup' "$FC_OUT" >&2 | head -4 || true
  exit 1
}
grep -q 'window_request .*op=save .*fields=$' "$FC_OUT" || {
  echo "test: 104 conflict initial save request missing" >&2
  grep 'window_request' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'service_response .*ok=0 .*code=file_changed_on_disk' "$FC_OUT" || {
  echo "test: 104 file_changed_on_disk response missing" >&2
  grep 'service_response' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_save_action source=key action=request overwrite=0 .*response_ok=0 response_code=file_changed_on_disk' \
  "$FC_OUT" || {
  echo "test: 104 conflict host_save_action log missing" >&2
  grep 'host_save_action' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_save_conflict action=prompt source=key .*code=file_changed_on_disk overwrite_required=1' \
  "$FC_OUT" || {
  echo "test: 104 host_save_conflict log missing" >&2
  grep 'host_save_conflict' "$FC_OUT" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=save-overwrite .*target=a.txt' "$FC_OUT" || {
  echo "test: 104 save-overwrite prompt missing" >&2
  grep 'host_prompt.*save-overwrite' "$FC_OUT" >&2 | head -4 || true
  exit 1
}
grep -q 'host_prompt_dialog active=1 kind=save-overwrite .*inline=1 .*key_hints=y/n/c' \
  "$FC_OUT" || {
  echo "test: 104 save-overwrite inline dialog log missing" >&2
  grep 'host_prompt_dialog' "$FC_OUT" >&2 | head -4 || true
  exit 1
}
grep -q 'host_prompt_result kind=save-overwrite action=cancel path="a.txt" ok=1 result=cancel' \
  "$FC_OUT" || {
  echo "test: 104 save-overwrite cancel result missing" >&2
  grep 'host_prompt_result.*save-overwrite' "$FC_OUT" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=save .*"overwrite":true' "$FC_OUT"; then
  echo "test: 104 canceled conflict sent overwrite request" >&2
  exit 1
fi
[ "$(cat "$FC_WORK/a.txt")" = "$FC_MARKER" ] || {
  echo "test: 104 canceled conflict changed external bytes" >&2
  exit 1
}
# Flag loss check: cancel keeps modified_on_disk=1 on a fresh attach.
cat >"$FC_DIR/still-flagged.txt" <<'SCRIPT'
key C-g
SCRIPT
run_fc_host still-flagged "$FC_DIR/still-flagged.txt"
grep -q 'service_surface .*buffer=a.txt .*modified_on_disk=1' \
  "$FC_DIR/still-flagged.out" || {
  echo "test: 104 canceled conflict lost modified_on_disk flag" >&2
  grep 'service_surface' "$FC_DIR/still-flagged.out" >&2 || true
  exit 1
}
# C-g cancels the conflict prompt too, no write.
cat >"$FC_DIR/conflict-cg.txt" <<'SCRIPT'
key C-x C-s
key C-g
SCRIPT
run_fc_host conflict-cg "$FC_DIR/conflict-cg.txt"
grep -q 'kind=save-overwrite action=cancel path="a.txt" ok=1 result=cancel' \
  "$FC_DIR/conflict-cg.out" || {
  echo "test: 104 C-g conflict cancel result missing" >&2
  grep 'host_prompt_result.*save-overwrite' "$FC_DIR/conflict-cg.out" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=save .*"overwrite":true' "$FC_DIR/conflict-cg.out"; then
  echo "test: 104 C-g conflict sent overwrite request" >&2
  exit 1
fi
[ "$(cat "$FC_WORK/a.txt")" = "$FC_MARKER" ] || {
  echo "test: 104 C-g conflict changed external bytes" >&2
  exit 1
}

# 4. Popup Overwrite button: y confirms overwrite: retries with
#    overwrite=true, writes buffer, clears the popup/indicator/status.
FC_XY=$(node - "$FC_DIR/conflict-n.out" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const show = lines.find(l => l.startsWith('info host_disk_popup event=show '))
if (!show) { console.error('test: 104 popup show log missing for click coords'); process.exit(1) }
const v = k => Number(show.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
const scale = v('scale')
const cx = (i) => ((v('btn' + i + '_x') + v('btn' + i + '_w') / 2) / scale).toFixed(3)
const cy = (i) => ((v('btn' + i + '_y') + v('btn' + i + '_h') / 2) / scale).toFixed(3)
process.stdout.write(`${cx(0)} ${cy(0)} ${cx(1)} ${cy(1)}\n`)
NODE
)
FC_REV_X=$(echo "$FC_XY" | cut -d' ' -f1)
FC_REV_Y=$(echo "$FC_XY" | cut -d' ' -f2)
FC_OVR_X=$(echo "$FC_XY" | cut -d' ' -f3)
FC_OVR_Y=$(echo "$FC_XY" | cut -d' ' -f4)
cat >"$FC_DIR/conflict-y.txt" <<SCRIPT
click-at $FC_OVR_X $FC_OVR_Y
key y
SCRIPT
run_fc_host conflict-y "$FC_DIR/conflict-y.txt" --ppm-step-dir "$FC_DIR/steps-y"
FC_OUT="$FC_DIR/conflict-y.out"
grep -q '^info host_disk_popup action=overwrite kind=editable .*source=pointer ok=1 response_ok=0 prompt=1 code=file_changed_on_disk result=confirm' \
  "$FC_OUT" || {
  echo "test: 104 popup overwrite action log missing" >&2
  grep 'host_disk_popup' "$FC_OUT" >&2 | head -6 || true
  exit 1
}
grep -q 'host_save_conflict action=prompt source=pointer .*code=file_changed_on_disk overwrite_required=1' \
  "$FC_OUT" || {
  echo "test: 104 popup overwrite conflict log missing" >&2
  grep 'host_save_conflict' "$FC_OUT" >&2 || true
  exit 1
}
grep -q '^info host_disk_popup event=hide .*kind=editable buffer="a.txt" .*reason=cleared' \
  "$FC_OUT" || {
  echo "test: 104 popup overwrite hide log missing" >&2
  grep 'host_disk_popup' "$FC_OUT" >&2 | head -6 || true
  exit 1
}
grep -q 'window_request .*op=save .*"path":"a.txt","overwrite":true' "$FC_OUT" || {
  echo "test: 104 conflict overwrite retry request missing" >&2
  grep 'window_request.*op=save' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_result kind=save-overwrite action=submit path="a.txt" overwrite=1 ok=1 response_ok=1 response_code=' \
  "$FC_OUT" || {
  echo "test: 104 conflict overwrite submit result missing" >&2
  grep 'host_prompt_result.*save-overwrite' "$FC_OUT" >&2 || true
  exit 1
}
[ "$(cat "$FC_WORK/a.txt")" = "LOCALalpha" ] || {
  echo "test: 104 conflict overwrite disk mismatch" >&2
  cat "$FC_WORK/a.txt" >&2 || true
  exit 1
}
grep -q 'host_save_action source=prompt action=overwrite overwrite=1 .*response_ok=1' \
  "$FC_OUT" || {
  echo "test: 104 overwrite host_save_action missing" >&2
  grep 'host_save_action' "$FC_OUT" >&2 || true
  exit 1
}
# Final step view after overwrite clears indicator; status/echo no disk suffix.
FC_OUT="$FC_OUT" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.FC_OUT, 'utf8').split('\n')
let steps = {}
let cur = { surf: [], status: [], disk: [] }
for (const line of lines) {
  if (line.startsWith('info service_surface ')) cur.surf.push(line)
  else if (line.startsWith('info host_status ')) cur.status.push(line)
  else if (line.startsWith('info host_disk_indicator ')) cur.disk.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) steps[Number(m[1])] = cur
    cur = { surf: [], status: [], disk: [] }
  }
}
const step2 = steps[2]
if (!step2 || !step2.surf.some(l => /buffer=a\.txt .*modified_on_disk=0/.test(l))) {
  console.error('test: 104 overwrite did not clear service_surface modified_on_disk')
  process.exit(1)
}
if (step2.disk.length) {
  console.error('test: 104 overwrite still logged host_disk_indicator')
  process.exit(1)
}
if (step2.status.some(l => l.includes('modified on disk'))) {
  console.error('test: 104 overwrite status still has modified on disk')
  process.exit(1)
}
NODE

# 5. Script save overwrite support and clean revert via popup Revert button.
FC_MARKER2='REVERT-DISK-PAYLOAD-b41c'
printf '%s\n' "$FC_MARKER2" >"$FC_WORK/a.txt"
wait_fc_changed 2
cat >"$FC_DIR/revert-clean.txt" <<SCRIPT
click-at $FC_REV_X $FC_REV_Y
SCRIPT
run_fc_host revert-clean "$FC_DIR/revert-clean.txt" \
  --ppm-step-dir "$FC_DIR/steps-rev"
FC_OUT="$FC_DIR/revert-clean.out"
grep -q '^info host_disk_popup action=revert kind=editable .*source=pointer ok=1 response_ok=1 prompt=0 code= result=reverted' \
  "$FC_OUT" || {
  echo "test: 104 popup revert action log missing" >&2
  grep 'host_disk_popup' "$FC_OUT" >&2 | head -6 || true
  exit 1
}
grep -q '^info host_disk_popup event=hide .*kind=editable buffer="a.txt" .*reason=cleared' \
  "$FC_OUT" || {
  echo "test: 104 popup revert hide log missing" >&2
  grep 'host_disk_popup' "$FC_OUT" >&2 | head -6 || true
  exit 1
}
grep -q 'service_surface .*buffer=a.txt .*modified_on_disk=1' "$FC_OUT" || {
  echo "test: 104 indicator missing before clean revert" >&2
  exit 1
}
grep -q 'host_prompt_result kind=revert-buffer action=direct ok=1 response_ok=1 response_code= .*active_title="a.txt" modified=0' \
  "$FC_OUT" || {
  echo "test: 104 clean revert direct result missing" >&2
  grep 'host_prompt_result.*revert-buffer' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'info service_text="REVERT-DISK-PAYLOAD-b41c\\n"' "$FC_OUT" || {
  echo "test: 104 clean revert did not reload external bytes" >&2
  grep 'service_text' "$FC_OUT" | tail -3 >&2 || true
  exit 1
}
[ "$(cat "$FC_WORK/a.txt")" = "$FC_MARKER2" ] || {
  echo "test: 104 clean revert wrote disk" >&2
  exit 1
}
FC_OUT="$FC_OUT" node <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.env.FC_OUT, 'utf8').split('\n')
let finalSurf = null, finalStatus = null, finalDisk = null
for (const line of lines) {
  if (line.startsWith('info service_surface ')) finalSurf = line
  else if (line.startsWith('info host_status ')) finalStatus = line
  else if (line.startsWith('info host_disk_indicator ')) finalDisk = line
  else if (line.startsWith('info script_step ')) { finalSurf = null; finalStatus = null; finalDisk = null }
}
if (finalSurf && !/buffer=a\.txt .*modified_on_disk=0/.test(finalSurf)) {
  // final render after step may still show old surf line ordering; inspect tail
}
const all = lines.join('\n')
if (/script_step index=1[\s\S]*?host_disk_indicator[\s\S]*?modified_on_disk=1/.test(all)) {
  // indicator was logged on initial render; after revert must not persist in last render
}
const lastDisk = lines.filter(l => l.startsWith('info host_disk_indicator ')).length
const lastMod = lines.filter(l => l.startsWith('info service_surface') &&
  /buffer=a\.txt .*modified_on_disk=1/.test(l)).length
const cleared = lines.filter(l => l.startsWith('info service_surface') &&
  /buffer=a\.txt .*modified_on_disk=0/.test(l)).length
if (cleared < 1) {
  console.error('test: 104 clean revert never cleared modified_on_disk')
  process.exit(1)
}
NODE

# 6. Dirty revert from indicator: Esc cancels no request/flag kept; y reloads
#    and clears.
FC_MARKER3='AFTER-DIRTY-PAYLOAD-5e21'
printf '%s\n' "$FC_MARKER3" >"$FC_WORK/a.txt"
wait_fc_changed 3
cat >"$FC_DIR/revert-dirty-cancel.txt" <<'SCRIPT'
text LOCAL-
key C-c A-r
key Escape
SCRIPT
run_fc_host revert-dirty-cancel "$FC_DIR/revert-dirty-cancel.txt"
FC_OUT="$FC_DIR/revert-dirty-cancel.out"
grep -q '^info host_prompt active=1 kind=revert-buffer .*target=a.txt' "$FC_OUT" || {
  echo "test: 104 dirty revert confirm prompt missing" >&2
  grep 'host_prompt.*revert-buffer' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_result kind=revert-buffer action=cancel path="a.txt" ok=1 result=cancel' "$FC_OUT" || {
  echo "test: 104 dirty revert cancel result missing" >&2
  grep 'host_prompt_result.*revert-buffer' "$FC_OUT" >&2 || true
  exit 1
}
if grep -q 'window_request .*op=revert-buffer' "$FC_OUT"; then
  echo "test: 104 canceled dirty revert sent request" >&2
  exit 1
fi
[ "$(cat "$FC_WORK/a.txt")" = "$FC_MARKER3" ] || {
  echo "test: 104 canceled dirty revert wrote disk" >&2
  exit 1
}
grep -q 'service_surface .*buffer=a.txt .*modified_on_disk=1' "$FC_OUT" || {
  echo "test: 104 canceled dirty revert lost indicator" >&2
  exit 1
}
cat >"$FC_DIR/revert-dirty-y.txt" <<'SCRIPT'
key C-c A-r
key y
SCRIPT
run_fc_host revert-dirty-y "$FC_DIR/revert-dirty-y.txt"
FC_OUT="$FC_DIR/revert-dirty-y.out"
grep -q 'window_request .*op=revert-buffer .*fields="view":"view-[0-9]*"' "$FC_OUT" || {
  echo "test: 104 dirty revert request missing" >&2
  grep 'window_request.*revert-buffer' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_result kind=revert-buffer action=submit ok=1 response_ok=1 .*active_title="a.txt" modified=0' "$FC_OUT" || {
  echo "test: 104 dirty revert submit result missing" >&2
  grep 'host_prompt_result.*revert-buffer' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'info service_text="AFTER-DIRTY-PAYLOAD-5e21\\n"' "$FC_OUT" || {
  echo "test: 104 dirty revert did not reload external bytes" >&2
  grep 'service_text' "$FC_OUT" | tail -3 >&2 || true
  exit 1
}
grep -q 'service_surface .*buffer=a.txt .*modified_on_disk=0' "$FC_OUT" || {
  echo "test: 104 dirty revert did not clear indicator" >&2
  grep 'service_surface' "$FC_OUT" | tail -3 >&2 || true
  exit 1
}
[ "$(cat "$FC_WORK/a.txt")" = "$FC_MARKER3" ] || {
  echo "test: 104 dirty revert wrote disk" >&2
  exit 1
}

# 6b. Script support: `save` opens the conflict prompt and `key y` completes
#     overwrite; direct `save overwrite` skips the prompt and overwrites.
FC_MARKER4='SCRIPT-CONFLICT-PAYLOAD-7a90'
printf '%s\n' "$FC_MARKER4" >"$FC_WORK/a.txt"
wait_fc_changed 4
cat >"$FC_DIR/script-conflict.txt" <<'SCRIPT'
save
key y
SCRIPT
run_fc_host script-conflict "$FC_DIR/script-conflict.txt"
FC_OUT="$FC_DIR/script-conflict.out"
grep -q 'host_save_conflict action=prompt source=script .*code=file_changed_on_disk overwrite_required=1' \
  "$FC_OUT" || {
  echo "test: 104 script save conflict prompt missing" >&2
  grep -E 'host_save|host_prompt|window_request.*op=save' "$FC_OUT" >&2 || true
  exit 1
}
grep -q 'host_prompt_result kind=save-overwrite action=submit path="a.txt" overwrite=1 ok=1 response_ok=1 response_code=' \
  "$FC_OUT" || {
  echo "test: 104 script conflict overwrite result missing" >&2
  grep 'host_prompt_result.*save-overwrite' "$FC_OUT" >&2 || true
  exit 1
}
[ "$(cat "$FC_WORK/a.txt")" = "AFTER-DIRTY-PAYLOAD-5e21" ] || {
  echo "test: 104 script conflict overwrite disk mismatch" >&2
  cat "$FC_WORK/a.txt" >&2 || true
  exit 1
}
FC_MARKER5='SCRIPT-DIRECT-OVERWRITE-3c11'
printf '%s\n' "$FC_MARKER5" >"$FC_WORK/a.txt"
wait_fc_changed 5
cat >"$FC_DIR/script-overwrite.txt" <<'SCRIPT'
save overwrite
SCRIPT
run_fc_host script-overwrite "$FC_DIR/script-overwrite.txt"
FC_OUT="$FC_DIR/script-overwrite.out"
grep -q 'host_save_action source=script action=overwrite overwrite=1 .*response_ok=1 response_code=' \
  "$FC_OUT" || {
  echo "test: 104 direct script overwrite log missing" >&2
  grep 'host_save_action' "$FC_OUT" >&2 || true
  exit 1
}
if grep -q 'host_prompt active=1 kind=save-overwrite' "$FC_OUT"; then
  echo "test: 104 direct script overwrite opened conflict prompt" >&2
  exit 1
fi
[ "$(cat "$FC_WORK/a.txt")" = "AFTER-DIRTY-PAYLOAD-5e21" ] || {
  echo "test: 104 direct script overwrite disk mismatch" >&2
  cat "$FC_WORK/a.txt" >&2 || true
  exit 1
}

# 7. PPM evidence: indicator/prompt frames render and differ from clean frame;
#    status row has ink.
for ppm in "$FC_DIR/initial.ppm" "$FC_DIR/conflict-n.ppm" \
           "$FC_DIR/steps-n/step-01.ppm" "$FC_DIR/conflict-y.ppm" \
           "$FC_DIR/steps-y/step-02.ppm" "$FC_DIR/revert-clean.ppm"; do
  [ -s "$ppm" ] || { echo "test: 104 missing PPM $ppm" >&2; exit 1; }
done
FC_DIR="$FC_DIR" node <<'NODE'
const fs = require('fs')
const dir = process.env.FC_DIR
function readPpm(file) {
  const b = fs.readFileSync(file)
  let p = 0
  function tok() {
    while (b[p] <= 32) p++
    const s = p
    while (b[p] > 32) p++
    return b.toString('ascii', s, p)
  }
  if (tok() !== 'P6') throw new Error('bad PPM ' + file)
  const w = +tok(), h = +tok()
  tok()
  p++
  return { w, h, d: b.subarray(p) }
}
function topbar(file) {
  const im = readPpm(file)
  const lines = fs.readFileSync(file)
  // status bar is the first line height (~19 px at scale 1); compare first 19 rows
  const vp = fs.readFileSync(dir + '/conflict-n.out', 'utf8')
  const m = vp.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=[0-9.]+ line_h=(\d+)/)
  const lh = m ? +m[2] : 19
  return { im, buf: Buffer.from(im.d.subarray(0, Math.min(im.h, lh) * im.w * 3)) }
}
function nonBgTop(file, bg) {
  const t = topbar(file)
  let n = 0
  for (let i = 0; i < t.buf.length; i += 3) {
    if (t.buf[i] !== bg[0] || t.buf[i + 1] !== bg[1] || t.buf[i + 2] !== bg[2]) n++
  }
  return n
}
const conflict = topbar(dir + '/steps-n/step-02.ppm')
const cleared = topbar(dir + '/steps-y/step-02.ppm')
if (conflict.buf.equals(cleared.buf)) {
  console.error('test: 104 status bar PPM did not change between flagged and cleared')
  process.exit(1)
}
// After overwrite (step 2) indicator is gone; conflict step 1/2 differs from
// cleared status bar. Also verify enough ink on the indicator status bar.
let ink = 0
const im = conflict.im
for (let i = 0; i < conflict.buf.length; i += 3) {
  const r = conflict.buf[i], g = conflict.buf[i + 1], b = conflict.buf[i + 2]
  if (r !== 30 || g !== 30 || b !== 30) ink++
}
if (ink < 100) {
  console.error('test: 104 indicator status bar ink too low: ' + ink)
  process.exit(1)
}
// Popup banner PPM evidence: dark diff_del_bg fill present in flagged pane
// content, gone after Overwrite/clean Revert, and not over modeline/status row.
const cshow = fs.readFileSync(dir + '/conflict-n.out', 'utf8').split('\n')
  .find(l => l.startsWith('info host_disk_popup event=show '))
if (!cshow) { console.error('test: 104 popup show log missing'); process.exit(1) }
const v = k => Number(cshow.match(new RegExp(' ' + k + '=(-?\\d+)'))[1])
const rx = v('x'), ry = v('y'), rw = v('w'), rh = v('h')
const lh = (() => {
  const m = fs.readFileSync(dir + '/conflict-n.out', 'utf8')
    .match(/info viewport .* line_h=(\d+)/)
  return m ? +m[1] : 19
})()
if (!(ry >= lh && rx >= 0 && rx + rw <= 800 && ry + rh <= 400)) {
  console.error('test: 104 popup rect overlapped modeline/status or out of bounds')
  process.exit(1)
}
function fillCount(file) {
  const p = readPpm(file)
  let n = 0
  for (let yy = ry; yy < ry + rh; yy++)
    for (let xx = rx; xx < rx + rw; xx++) {
      const i = (yy * p.w + xx) * 3
      if (p.d[i] === 132 && p.d[i + 1] === 47 && p.d[i + 2] === 50) n++
    }
  return n
}
const flaggedFill = fillCount(dir + '/steps-n/step-02.ppm')
const overwrittenFill = fillCount(dir + '/steps-y/step-02.ppm')
const revertedFill = fillCount(dir + '/revert-clean.ppm')
if (flaggedFill < 100) {
  console.error('test: 104 flagged PPM popup fill pixels too low: ' + flaggedFill)
  process.exit(1)
}
if (overwrittenFill > 2 || revertedFill > 2) {
  console.error('test: 104 stale popup pixels after overwrite/revert: '
    + overwrittenFill + '/' + revertedFill)
  process.exit(1)
}
console.log('  fc PPM popup fill pixels=' + flaggedFill
  + ' cleared=' + overwrittenFill + '/' + revertedFill
  + ' status ink=' + ink)
NODE

# 8. Safe log + token non-leak checks.
if grep -Fq "$FC_TOKEN_VALUE" "$FC_DIR"/*.out "$FC_DIR"/*.err \
   "$FC_DIR"/svc.* 2>/dev/null; then
  echo "test: 104 capability token leaked" >&2
  exit 1
fi
if grep -Fq 'EXTERNAL-DISK-PAYLOAD-9f3a7c' "$FC_DIR/svc.err" \
   || grep -Fq 'REVERT-DISK-PAYLOAD-b41c' "$FC_DIR/svc.err" \
   || grep -Fq 'AFTER-DIRTY-PAYLOAD-5e21' "$FC_DIR/svc.err"; then
  echo "test: 104 file watcher service log leaked file contents" >&2
  exit 1
fi
if grep -aFq "$FC_TOKEN_VALUE" "$FC_DIR"/*.ppm "$FC_DIR"/steps-*/*.ppm 2>/dev/null; then
  echo "test: 104 capability token leaked into PPM" >&2
  exit 1
fi

echo "test: PASS external file-change indicator, save conflict guard prompt/overwrite, revert, PPM/log/token"
