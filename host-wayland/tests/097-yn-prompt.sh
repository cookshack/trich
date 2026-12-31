#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 21. Native y/n confirmation inline prompt: Dir delete prompt renders as a
# Trich-like pane-top inline band (not a centered modal), shifts the pane
# buffer content down, lays the message text out first at left padding with
# lowercase yes/no/cancel buttons immediately after it on the same row (not
# pinned to the pane right edge), draws the message at 1.2x base (halfway
# between the 1x base and the previous 1.4x scale, same as button text) with bounded ellipsis
# truncation on narrow windows, shows first-letter emphasis and no extra
# key-hint line, preserves y/n/Left/Right/Tab/Enter/Esc/C-g semantics,
# supports pointer hover/click + gap hit-test + hand cursor, dark/light
# palette, additive dialog logs and PPM pane-top/shifted-content/text/selection
# checks, token non-leak.
YN_DIR="$TMP/ynprompt"
YN_RUNTIME="$YN_DIR/runtime"
YN_WORK="$YN_DIR/work"
YN_SOCK="$YN_RUNTIME/context.sock"
YN_TOKEN="$YN_RUNTIME/token"
YN_STEPS="$YN_DIR/steps"
YN_KEYS_STEPS="$YN_DIR/keys-steps"
YN_CLICK_YES_STEPS="$YN_DIR/click-yes-steps"
YN_CLICK_NO_STEPS="$YN_DIR/click-no-steps"
YN_CLICK_CANCEL_STEPS="$YN_DIR/click-cancel-steps"
YN_LIGHT_STEPS="$YN_DIR/light-steps"
mkdir -p "$YN_RUNTIME" "$YN_WORK"
chmod 700 "$YN_RUNTIME"
printf 'dialog\n' >"$YN_WORK/dialog-target.txt"
printf 'yes\n' >"$YN_WORK/yes-target.txt"
printf 'enter yes\n' >"$YN_WORK/enter-yes.txt"
printf 'no\n' >"$YN_WORK/no-target.txt"
printf 'click yes\n' >"$YN_WORK/click-yes.txt"
printf 'click no\n' >"$YN_WORK/click-no.txt"
printf 'click cancel\n' >"$YN_WORK/click-cancel.txt"
YN_LONG_NAME="long-abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz0123456789.txt"
printf 'long\n' >"$YN_WORK/$YN_LONG_NAME"
printf '{"type":"server.connected","data":{}}\n' >"$YN_DIR/events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$YN_RUNTIME" --work "$YN_WORK" \
  --context-id ctx-host-yn --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$YN_DIR/events.jsonl" \
  >"$YN_DIR/svc.out" 2>"$YN_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$YN_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: YN socket service exited early" >&2
    cat "$YN_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$YN_SOCK" ] || {
  echo "test: YN context socket did not appear" >&2
  cat "$YN_DIR/svc.err" >&2 || true
  exit 1
}
YN_TOKEN_VALUE=$(cat "$YN_TOKEN")

run_yn_host() {
  name=$1
  script=$2
  steps=$3
  mkdir -p "$steps"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 25 "$BIN" --socket "$YN_SOCK" --token-file "$YN_TOKEN" --role edit \
    --exit-after-ready --script "$script" --ppm-step-dir "$steps" \
    --ppm "$YN_DIR/$name.ppm" --width 800 --height 400 \
    >"$YN_DIR/$name.out" 2>"$YN_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: YN host $name exited $rc" >&2
    cat "$YN_DIR/$name.out" "$YN_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$YN_DIR/$name.err" || {
    echo "test: YN host $name missing ready stage" >&2
    cat "$YN_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$YN_DIR/$name.out"; then
    echo "test: YN host $name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$YN_DIR/$name.out" >&2 || true
    exit 1
  fi
}

# Keyboard selection + c cancel: prompt opens selected Yes; Right->No,
# Left->Yes, Tab cycles No/Cancel; c cancels without deleting.
cat >"$YN_DIR/dialog.txt" <<'EOF'
open-dir .
dir reveal dialog-target.txt
key d
key Right
key Left
key Tab
key Tab
key c
EOF
run_yn_host dialog "$YN_DIR/dialog.txt" "$YN_STEPS"
grep -q '^info host_prompt active=1 kind=dir-delete-confirm .*target=dialog-target.txt .*event=open$' "$YN_DIR/dialog.out" || {
  echo "test: YN Dir delete prompt open missing" >&2
  grep '^info host_prompt ' "$YN_DIR/dialog.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog active=1 kind=dir-delete-confirm theme=dark .*inline=1 .*bold=1 .*selected=yes selection=0 hover=none .*key_hints=y/n/c source=render$' "$YN_DIR/dialog.out" || {
  echo "test: YN inline prompt render log missing" >&2
  grep 'host_prompt_dialog' "$YN_DIR/dialog.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt_dialog_select active=1 kind=dir-delete-confirm selection=yes selected=0 source=key event=select$' "$YN_DIR/dialog.out")" -eq 1 ] || {
  echo "test: YN Left yes-selection logs mismatch" >&2
  grep 'host_prompt_dialog_select' "$YN_DIR/dialog.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt_dialog_select active=1 kind=dir-delete-confirm selection=no selected=1 source=key event=select$' "$YN_DIR/dialog.out")" -eq 2 ] || {
  echo "test: YN Right/Tab no-selection logs mismatch" >&2
  grep 'host_prompt_dialog_select' "$YN_DIR/dialog.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_prompt_dialog_select active=1 kind=dir-delete-confirm selection=cancel selected=2 source=key event=select$' "$YN_DIR/dialog.out")" -eq 1 ] || {
  echo "test: YN Tab cancel-selection log missing" >&2
  grep 'host_prompt_dialog_select' "$YN_DIR/dialog.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_action active=1 kind=dir-delete-confirm action=cancel choice=cancel selected=2 source=key$' "$YN_DIR/dialog.out" || {
  echo "test: YN c cancel action log missing" >&2
  grep 'host_prompt_dialog_action' "$YN_DIR/dialog.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt active=1 kind=dir-delete-confirm .*event=cancel$' "$YN_DIR/dialog.out" || {
  echo "test: YN c cancel prompt log missing" >&2
  exit 1
}
if grep -q 'window_request .*"action":"delete"' "$YN_DIR/dialog.out"; then
  echo "test: YN c cancel sent delete request" >&2
  exit 1
fi
[ -f "$YN_WORK/dialog-target.txt" ] || {
  echo "test: YN c cancel deleted target" >&2
  exit 1
}

# y confirms delete.
cat >"$YN_DIR/yes.txt" <<'EOF'
open-dir .
dir reveal yes-target.txt
key d
key y
EOF
run_yn_host yes "$YN_DIR/yes.txt" "$YN_DIR/yes-steps"
grep -q '^info host_prompt active=1 kind=dir-delete-confirm .*target=yes-target.txt .*event=submit$' "$YN_DIR/yes.out" || {
  echo "test: YN y confirm submit missing" >&2
  grep '^info host_prompt ' "$YN_DIR/yes.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=dir .*"action":"delete","path":"yes-target.txt"' "$YN_DIR/yes.out" || {
  echo "test: YN y confirm delete request missing" >&2
  exit 1
}
[ ! -e "$YN_WORK/yes-target.txt" ] || {
  echo "test: YN y confirm did not delete target" >&2
  exit 1
}

# Right+Enter cancels (highlight No), n cancels, Escape/C-g cancel,
# Tab cycles No/Cancel/Yes and Enter confirms.
cat >"$YN_DIR/keys.txt" <<'EOF'
open-dir .
dir reveal no-target.txt
key d
key Right
key Enter
open-dir .
dir reveal no-target.txt
key d
key n
open-dir .
dir reveal no-target.txt
key d
key Escape
open-dir .
dir reveal no-target.txt
key d
key C-g
open-dir .
dir reveal enter-yes.txt
key d
key Tab
key Tab
key Tab
key Enter
EOF
run_yn_host keys "$YN_DIR/keys.txt" "$YN_KEYS_STEPS"
[ -f "$YN_WORK/no-target.txt" ] || {
  echo "test: YN Enter-on-No/n/Escape/C-g deleted target" >&2
  exit 1
}
if grep -q 'window_request .*"action":"delete","path":"no-target.txt"' "$YN_DIR/keys.out"; then
  echo "test: YN cancel paths sent delete request" >&2
  exit 1
fi
[ ! -e "$YN_WORK/enter-yes.txt" ] || {
  echo "test: YN Tab-Tab-Tab+Enter did not confirm delete" >&2
  exit 1
}
grep -q 'window_request .*op=dir .*"action":"delete","path":"enter-yes.txt"' "$YN_DIR/keys.out" || {
  echo "test: YN Tab-Tab-Tab+Enter delete request missing" >&2
  exit 1
}
[ "$(grep -c '^info host_prompt active=1 kind=dir-delete-confirm .*event=cancel$' "$YN_DIR/keys.out")" -ge 4 ] || {
  echo "test: YN Right+Enter/n/Escape/C-g cancel prompt logs missing" >&2
  grep '^info host_prompt ' "$YN_DIR/keys.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_action active=1 kind=dir-delete-confirm action=cancel choice=cancel selected=0 source=key$' "$YN_DIR/keys.out" || {
  echo "test: YN Escape/C-g cancel choice log missing" >&2
  grep 'host_prompt_dialog_action' "$YN_DIR/keys.out" >&2 || true
  exit 1
}

# Generate pointer click/hover scripts from each target's own reported inline
# prompt geometry. Buttons follow the message text, so the coordinates depend
# on the prompt text (probe each target once first, then drive pointer steps).
node - "$YN_DIR" <<'NODE'
const fs = require('fs')
const dir = process.argv[2]
for (const name of [ 'click-yes', 'click-no', 'click-cancel' ]) {
  fs.writeFileSync(dir + '/probe-' + name + '.txt', [
    'open-dir .',
    'dir reveal ' + name + '.txt',
    'key d',
    'key n',
    '',
  ].join('\n'))
}
NODE
run_yn_host probe-click-yes "$YN_DIR/probe-click-yes.txt" "$YN_DIR/probe-yes-steps"
run_yn_host probe-click-no "$YN_DIR/probe-click-no.txt" "$YN_DIR/probe-no-steps"
run_yn_host probe-click-cancel "$YN_DIR/probe-click-cancel.txt" "$YN_DIR/probe-cancel-steps"
node - "$YN_DIR" <<'NODE'
const fs = require('fs')
const dir = process.argv[2]
function geom(name) {
  const lines = fs.readFileSync(dir + '/probe-' + name + '.out', 'utf8')
                      .split('\n')
  const vp = lines.find(l => l.startsWith('info viewport ')) || ''
  const scale = Number((vp.match(/ scale=(\d+)/) || [])[ 1 ] || 1)
  const line = lines.find(l => l.startsWith('info host_prompt_dialog ') &&
                              l.includes('kind=dir-delete-confirm '))
  if (!line) {
    console.error('test: YN missing host_prompt_dialog geometry for ' + name)
    process.exit(1)
  }
  function field(k) {
    const m = line.match(new RegExp('(?:^| )' + k + '=([0-9]+)(?: |$)'))
    if (!m) throw new Error('YN missing dialog field ' + k + ' for ' + name)
    return Number(m[ 1 ])
  }
  return { scale, line, field }
}
function center(g, prefix) {
  const x = g.field(prefix + '_x'), y = g.field(prefix + '_y')
  const w = g.field(prefix + '_w'), h = g.field(prefix + '_h')
  return [ ((x + w / 2) / g.scale).toFixed(2),
           ((y + h / 2) / g.scale).toFixed(2) ]
}
const yes = geom('click-yes'), no = geom('click-no')
const cancel = geom('click-cancel')
const [ ycx, ycy ] = center(yes, 'yes')
const [ ncx, ncy ] = center(no, 'no')
const [ ccx, ccy ] = center(cancel, 'cancel')
const yesX = no.field('yes_x'), msgEnd = no.field('message_x') + no.field('message_w')
const gap = yesX - msgEnd
if (gap <= 0) {
  console.error('test: YN no gap between message and yes button')
  process.exit(1)
}
const [ gcx, gcy ] = [ ((yesX - gap / 2) / no.scale).toFixed(2),
                       ((no.field('yes_y') + no.field('yes_h') / 2) /
                        no.scale).toFixed(2) ]
fs.writeFileSync(dir + '/click-yes.txt', [
  'open-dir .',
  'dir reveal click-yes.txt',
  'key d',
  'cursor-probe 20 300',
  'cursor-probe ' + ycx + ' ' + ycy,
  'click-at ' + ycx + ' ' + ycy,
  '',
].join('\n'))
fs.writeFileSync(dir + '/click-no.txt', [
  'open-dir .',
  'dir reveal click-no.txt',
  'key d',
  'cursor-probe 20 300',
  'cursor-probe ' + gcx + ' ' + gcy,
  'click-at ' + gcx + ' ' + gcy,
  'cursor-probe ' + ncx + ' ' + ncy,
  'click-at ' + ncx + ' ' + ncy,
  '',
].join('\n'))
fs.writeFileSync(dir + '/click-cancel.txt', [
  'open-dir .',
  'dir reveal click-cancel.txt',
  'key d',
  'cursor-probe 20 300',
  'cursor-probe ' + ccx + ' ' + ccy,
  'click-at ' + ccx + ' ' + ccy,
  '',
].join('\n'))
NODE
run_yn_host click-yes "$YN_DIR/click-yes.txt" "$YN_CLICK_YES_STEPS"
run_yn_host click-no "$YN_DIR/click-no.txt" "$YN_CLICK_NO_STEPS"
run_yn_host click-cancel "$YN_DIR/click-cancel.txt" "$YN_CLICK_CANCEL_STEPS"
grep -q '^info host_cursor kind=pointer .* source=probe .*$' "$YN_DIR/click-yes.out" || {
  echo "test: YN pointer cursor over Yes button missing" >&2
  grep 'host_cursor' "$YN_DIR/click-yes.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_hover active=1 kind=dir-delete-confirm hover=yes selected=0 source=probe event=hover$' "$YN_DIR/click-yes.out" || {
  echo "test: YN hover Yes log missing" >&2
  grep 'host_prompt_dialog_hover' "$YN_DIR/click-yes.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_hover active=1 kind=dir-delete-confirm hover=no selected=0 source=probe event=hover$' "$YN_DIR/click-no.out" || {
  echo "test: YN hover No log missing" >&2
  grep 'host_prompt_dialog_hover' "$YN_DIR/click-no.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_click active=1 kind=dir-delete-confirm hit=yes choice=yes selected=0 source=pointer ' "$YN_DIR/click-yes.out" || {
  echo "test: YN click Yes log missing" >&2
  grep 'host_prompt_dialog_click' "$YN_DIR/click-yes.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_click active=1 kind=dir-delete-confirm hit=no choice=no selected=0 source=pointer ' "$YN_DIR/click-no.out" || {
  echo "test: YN click No log missing" >&2
  grep 'host_prompt_dialog_click' "$YN_DIR/click-no.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_click active=1 kind=dir-delete-confirm hit=none choice=none selected=0 source=pointer ' "$YN_DIR/click-no.out" || {
  echo "test: YN click in message/button gap was not absorbed" >&2
  grep 'host_prompt_dialog_click' "$YN_DIR/click-no.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info host_cursor kind=default .* source=probe ' "$YN_DIR/click-no.out")" -ge 2 ] || {
  echo "test: YN gap probe did not keep default cursor" >&2
  grep 'host_cursor' "$YN_DIR/click-no.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_hover active=1 kind=dir-delete-confirm hover=cancel selected=0 source=probe event=hover$' "$YN_DIR/click-cancel.out" || {
  echo "test: YN hover Cancel log missing" >&2
  grep 'host_prompt_dialog_hover' "$YN_DIR/click-cancel.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog_click active=1 kind=dir-delete-confirm hit=cancel choice=cancel selected=0 source=pointer ' "$YN_DIR/click-cancel.out" || {
  echo "test: YN click Cancel log missing" >&2
  grep 'host_prompt_dialog_click' "$YN_DIR/click-cancel.out" >&2 || true
  exit 1
}
[ ! -e "$YN_WORK/click-yes.txt" ] || {
  echo "test: YN click Yes did not delete target" >&2
  exit 1
}
[ -f "$YN_WORK/click-no.txt" ] || {
  echo "test: YN click No deleted target" >&2
  exit 1
}
[ -f "$YN_WORK/click-cancel.txt" ] || {
  echo "test: YN click Cancel deleted target" >&2
  exit 1
}
grep -q 'window_request .*op=dir .*"action":"delete","path":"click-yes.txt"' "$YN_DIR/click-yes.out" || {
  echo "test: YN click Yes delete request missing" >&2
  exit 1
}
if grep -q 'window_request .*"action":"delete","path":"click-no.txt"' "$YN_DIR/click-no.out"; then
  echo "test: YN click No sent delete request" >&2
  exit 1
fi
if grep -q 'window_request .*"action":"delete","path":"click-cancel.txt"' "$YN_DIR/click-cancel.out"; then
  echo "test: YN click Cancel sent delete request" >&2
  exit 1
fi
if cmp -s "$YN_CLICK_NO_STEPS/step-07.ppm" "$YN_CLICK_NO_STEPS/step-06.ppm"; then
  echo "test: YN pointer hover No did not change dialog PPM" >&2
  exit 1
fi

# Light theme inline prompt: palette-aware band/selection/text colors.
cat >"$YN_DIR/light.txt" <<'EOF'
open-dir .
dir reveal no-target.txt
key d
key n
EOF
mkdir -p "$YN_LIGHT_STEPS"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$YN_SOCK" --token-file "$YN_TOKEN" --role edit \
  --theme light --exit-after-ready --script "$YN_DIR/light.txt" \
  --ppm-step-dir "$YN_LIGHT_STEPS" --ppm "$YN_DIR/light.ppm" \
  --width 800 --height 400 >"$YN_DIR/light.out" 2>"$YN_DIR/light.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: YN light host exited $rc" >&2
  cat "$YN_DIR/light.out" "$YN_DIR/light.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$YN_DIR/light.err" || {
  echo "test: YN light host missing ready stage" >&2
  exit 1
}
grep -q '^info host_prompt_dialog active=1 kind=dir-delete-confirm theme=light .*inline=1 ' "$YN_DIR/light.out" || {
  echo "test: YN light inline prompt log missing" >&2
  grep 'host_prompt_dialog' "$YN_DIR/light.out" >&2 || true
  exit 1
}
[ -f "$YN_WORK/no-target.txt" ] || {
  echo "test: YN light n cancel deleted target" >&2
  exit 1
}

# Small window + long path: inline prompt stays bounded/truncated safely.
cat >"$YN_DIR/small.txt" <<EOF
open-dir .
dir reveal $YN_LONG_NAME
key d
key n
EOF
mkdir -p "$YN_DIR/small-steps"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 25 "$BIN" --socket "$YN_SOCK" --token-file "$YN_TOKEN" --role edit \
  --exit-after-ready --script "$YN_DIR/small.txt" \
  --ppm-step-dir "$YN_DIR/small-steps" --ppm "$YN_DIR/small.ppm" \
  --width 320 --height 200 >"$YN_DIR/small.out" 2>"$YN_DIR/small.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: YN small host exited $rc" >&2
  cat "$YN_DIR/small.out" "$YN_DIR/small.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$YN_DIR/small.err" || {
  echo "test: YN small host missing ready stage" >&2
  exit 1
}
grep -q '^info host_prompt_dialog active=1 kind=dir-delete-confirm .*inline=1 .*message_lines=[1-6] ' "$YN_DIR/small.out" || {
  echo "test: YN small/long inline prompt render log missing" >&2
  grep 'host_prompt_dialog' "$YN_DIR/small.out" >&2 || true
  exit 1
}
grep -q '^info host_prompt_dialog active=1 kind=dir-delete-confirm .*truncated=1 ' "$YN_DIR/small.out" || {
  echo "test: YN long path did not truncate safely" >&2
  grep 'host_prompt_dialog' "$YN_DIR/small.out" >&2 || true
  exit 1
}
[ -f "$YN_WORK/$YN_LONG_NAME" ] || {
  echo "test: YN small n cancel deleted long target" >&2
  exit 1
}
node - "$YN_DIR/small.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const vp = lines.find(l => l.startsWith('info viewport ')) || ''
const vm = vp.match(/ line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
const dlg = lines.find(l => l.startsWith('info host_prompt_dialog ') &&
                            l.includes('kind=dir-delete-confirm '))
if (!vm || !dlg) { console.error('test: YN small missing viewport/dialog'); process.exit(1) }
function f(k) { const m = dlg.match(new RegExp('(?:^| )' + k + '=([0-9]+)(?: |$)')); return m ? +m[1] : NaN }
const x = f('prompt_x'), y = f('prompt_y'), w = f('prompt_w'), h = f('prompt_h')
const px = f('pane_x'), py = f('pane_y'), pw = f('pane_w')
const cy = f('content_y'), shift = f('content_shift')
if (!/ inline=1 /.test(dlg)) {
  console.error('test: YN small dialog not inline')
  process.exit(1)
}
if (!(x >= 0 && y >= +vm[2] && x + w <= 320 && y + h <= +vm[3])) {
  console.error('test: YN small inline prompt outside bounds ' + [ x, y, w, h, vm[2], vm[3] ].join(','))
  process.exit(1)
}
if (x !== px || y !== py || w !== pw) {
  console.error('test: YN small prompt not at pane top ' + [ x, y, w, px, py, pw ].join(','))
  process.exit(1)
}
if (shift < +vm[1] || cy !== y + h || shift !== cy - y) {
  console.error('test: YN small content shift mismatch ' + [ y, h, cy, shift, vm[1] ].join(','))
  process.exit(1)
}
if (f('message_lines') < 1 || f('message_lines') > 6) {
  console.error('test: YN small message line count invalid')
  process.exit(1)
}
const scale = +((vp.match(/ scale=(\d+)/) || [])[1] || 1)
const padX = f('pad_x'), padY = f('pad_y')
const msgX = f('message_x'), msgY = f('message_y')
const msgW = f('message_w'), msgH = f('message_h')
const msgLineH = f('message_line_h'), msgFont = f('message_font_px')
const btnFont = f('btn_font_px')
const yesX = f('yes_x'), yesY = f('yes_y'), yesW = f('yes_w'), yesH = f('yes_h')
const noX = f('no_x'), noY = f('no_y'), noW = f('no_w'), noH = f('no_h')
const cancelX = f('cancel_x'), cancelY = f('cancel_y')
const cancelW = f('cancel_w'), cancelH = f('cancel_h')
if (!/ message_scale=1\.2 bold=1 /.test(dlg) || msgFont !== btnFont) {
  console.error('test: YN small message scale mismatch')
  process.exit(1)
}
if (f('message_lines') !== 1 || msgH !== msgLineH || msgH < +vm[1]) {
  console.error('test: YN small single-line bounded message metrics invalid')
  process.exit(1)
}
if (f('truncated') !== 1) {
  console.error('test: YN small long message not truncated')
  process.exit(1)
}
if (msgX !== x + padX || msgW < 2 * +vm[1] || msgX + msgW >= yesX) {
  console.error('test: YN small message/button overlap or misalignment ' + [ msgX, msgW, yesX, padX ].join(','))
  process.exit(1)
}
const gap = yesX - (msgX + msgW)
if (gap < 4 * scale || gap > 20 * scale) {
  console.error('test: YN small Yes button not adjacent to message gap=' + gap)
  process.exit(1)
}
if (!(yesX < noX && noX < cancelX) ||
    noX - (yesX + yesW) < 2 * scale || noX - (yesX + yesW) > 20 * scale ||
    cancelX - (noX + noW) < 2 * scale || cancelX - (noX + noW) > 20 * scale) {
  console.error('test: YN small buttons not adjacent left-to-right')
  process.exit(1)
}
if (!(yesX >= x && yesX + yesW <= x + w && yesY >= y && yesY + yesH <= y + h &&
      noX >= x && noX + noW <= x + w && noY >= y && noY + noH <= y + h &&
      cancelX >= x && cancelX + cancelW <= x + w && cancelY >= y &&
      cancelY + cancelH <= y + h && cancelX + cancelW <= x + w - padX)) {
  console.error('test: YN small buttons outside padded inline band ' + [ x, y, w, h, yesX, noX, cancelX, padX ].join(','))
  process.exit(1)
}
if (msgX < x + padX || msgX + msgW > x + w - padX || msgY < y + padY ||
    msgY + msgH > y + h - padY) {
  console.error('test: YN small message outside padded inline band')
  process.exit(1)
}
NODE

# PPM pixel checks: inline pane-top band bounds/fill, bottom accent border,
# no modal box framing/centering, shifted pane content, large bold message ink,
# lowercase yes/no emphasized letter ink, selection highlight, hover, light.
YN_DIR="$YN_DIR" YN_STEPS="$YN_STEPS" YN_CLICK_NO_STEPS="$YN_CLICK_NO_STEPS" \
  YN_LIGHT_STEPS="$YN_LIGHT_STEPS" node <<'NODE'
const fs = require('fs')
const dir = process.env.YN_DIR
const steps = process.env.YN_STEPS
const clickNoSteps = process.env.YN_CLICK_NO_STEPS
const lightSteps = process.env.YN_LIGHT_STEPS
function fail(msg) { console.error('test: YN ' + msg); process.exit(1) }
function readPPM(file) {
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
  if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
  return { w, h, d: b.subarray(p) }
}
function px(im, x, y) {
  const i = (y * im.w + x) * 3
  return [ im.d[i], im.d[i + 1], im.d[i + 2] ]
}
function count(im, color, x0, y0, x1, y1) {
  let n = 0
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const q = px(im, x, y)
      if (q[0] === color[0] && q[1] === color[1] && q[2] === color[2]) n++
    }
  return n
}
function textBBox(im, color, x0, y0, x1, y1, tol) {
  const t = tol === undefined ? 6 : tol
  let n = 0, minx = 9999, miny = 9999, maxx = -1, maxy = -1
  for (let y = Math.max(0, y0); y < Math.min(im.h, y1); y++)
    for (let x = Math.max(0, x0); x < Math.min(im.w, x1); x++) {
      const q = px(im, x, y)
      if (Math.abs(q[0] - color[0]) <= t &&
          Math.abs(q[1] - color[1]) <= t &&
          Math.abs(q[2] - color[2]) <= t) {
        n++
        if (x < minx) minx = x
        if (x > maxx) maxx = x
        if (y < miny) miny = y
        if (y > maxy) maxy = y
      }
    }
  return { n, minx, miny, maxx, maxy, w: maxx >= minx ? maxx - minx + 1 : 0,
           h: maxy >= miny ? maxy - miny + 1 : 0 }
}
function field(line, name) {
  const m = line.match(new RegExp('(?:^| )' + name + '=([0-9]+)(?: |$)'))
  return m ? Number(m[ 1 ]) : NaN
}
function same(a, b) {
  return a.w === b.w && a.h === b.h && a.d.length === b.d.length &&
         Buffer.compare(a.d, b.d) === 0
}
const out = fs.readFileSync(dir + '/dialog.out', 'utf8').split('\n')
const vp = out.find(l => l.startsWith('info viewport ')) || ''
const vpm = vp.match(/info viewport cols=\d+ rows=\d+ scale=(\d+) cell=[0-9.]+ line_h=(\d+) content_top=(\d+) status_top=(\d+)/)
if (!vpm) fail('missing viewport line')
const scale = +vpm[ 1 ], lineH = +vpm[ 2 ], contentTop = +vpm[ 3 ], statusTop = +vpm[ 4 ]
const dlg = out.find(l => l.startsWith('info host_prompt_dialog ') &&
                          l.includes('kind=dir-delete-confirm ') &&
                          l.includes('theme=dark '))
if (!dlg) fail('missing dialog render log')
if (!/ inline=1 /.test(dlg)) fail('dialog log missing inline=1: ' + dlg)
const boxX = field(dlg, 'prompt_x'), boxY = field(dlg, 'prompt_y')
const boxW = field(dlg, 'prompt_w'), boxH = field(dlg, 'prompt_h')
const paneX = field(dlg, 'pane_x'), paneY = field(dlg, 'pane_y')
const paneW = field(dlg, 'pane_w'), contentY = field(dlg, 'content_y')
const shift = field(dlg, 'content_shift')
const yesX = field(dlg, 'yes_x'), yesY = field(dlg, 'yes_y')
const yesW = field(dlg, 'yes_w'), yesH = field(dlg, 'yes_h')
const noX = field(dlg, 'no_x'), noY = field(dlg, 'no_y')
const noW = field(dlg, 'no_w'), noH = field(dlg, 'no_h')
const cancelX = field(dlg, 'cancel_x'), cancelY = field(dlg, 'cancel_y')
const cancelW = field(dlg, 'cancel_w'), cancelH = field(dlg, 'cancel_h')
const msgX = field(dlg, 'message_x'), msgY = field(dlg, 'message_y')
const msgW = field(dlg, 'message_w'), msgH = field(dlg, 'message_h')
const msgLineH = field(dlg, 'message_line_h')
const msgLines = field(dlg, 'message_lines')
const padX = field(dlg, 'pad_x'), padY = field(dlg, 'pad_y')
const fontPx = field(dlg, 'message_font_px')
const btnFontPx = field(dlg, 'btn_font_px')
if (!/ message_scale=1\.2 bold=1 /.test(dlg) ||
    !/ key_hints=y\/n\/c /.test(dlg))
  fail('dialog log missing message/key fields: ' + dlg)
if (fontPx !== btnFontPx)
  fail('message font scale does not match button scale: ' +
       [ fontPx, btnFontPx ].join(','))
if (fontPx !== Math.round(16 * scale * 1.2))
  fail('message font not 1.2x base: ' +
       [ fontPx, Math.round(16 * scale * 1.2) ].join(','))
if (msgLines !== 1 || !(msgLineH > lineH && msgLineH < lineH * 2))
  fail('message line metrics mismatch: ' +
       [ msgLines, msgLineH, lineH ].join(','))
if (!(boxX >= 0 && boxY >= contentTop && boxX + boxW <= 800 &&
      boxY + boxH <= statusTop))
  fail('inline prompt outside window/content bounds: ' +
       [ boxX, boxY, boxW, boxH, contentTop, statusTop ].join(','))
if (boxX !== paneX || boxY !== paneY || boxW !== paneW)
  fail('prompt not at active pane top: ' +
       [ boxX, boxY, boxW, paneX, paneY, paneW ].join(','))
if (boxY > contentTop + lineH * 2)
  fail('prompt not at pane content top: ' + [ boxY, contentTop, lineH ].join(','))
if (msgY < boxY + 2 * scale || msgY + msgH > boxY + boxH - 2 * scale ||
    yesY < boxY + 2 * scale || yesY + yesH > boxY + boxH - 2 * scale)
  fail('inline prompt content missing compact vertical bounds')
if (shift < lineH || contentY !== boxY + boxH || shift !== contentY - boxY)
  fail('buffer content not shifted below prompt: ' +
       [ boxY, boxH, contentY, shift, lineH ].join(','))
if (Math.abs((boxY + boxH / 2) - (contentTop + statusTop) / 2) < lineH * 2)
  fail('prompt still vertically centered like a modal')
if (boxW < 500 * scale || boxH !== lineH * 2)
  fail('inline prompt band not compact two-row height: ' +
       [ boxW, boxH, lineH ].join(','))
if (msgX !== boxX + padX || msgW < 1 || msgX + msgW > yesX)
  fail('message not left-aligned before Yes button: ' +
       [ msgX, msgW, padX, boxX, yesX ].join(','))
if (yesX - (msgX + msgW) < 4 * scale ||
    yesX - (msgX + msgW) > 20 * scale)
  fail('Yes button not adjacent to message: ' +
       [ yesX, msgX, msgW ].join(','))
if (!(yesX < noX && noX < cancelX) ||
    noX - (yesX + yesW) < 2 * scale || noX - (yesX + yesW) > 20 * scale ||
    cancelX - (noX + noW) < 2 * scale || cancelX - (noX + noW) > 20 * scale)
  fail('buttons not adjacent left-to-right: ' +
       [ yesX, yesW, noX, noW, cancelX ].join(','))
if (cancelX + cancelW > boxX + boxW - padX)
  fail('buttons overflow inline prompt band right padding')
if (boxX + boxW - padX - (cancelX + cancelW) < 20 * scale)
  fail('buttons still pinned to pane right edge: ' +
       [ cancelX, cancelW, boxW, padX ].join(','))
if (msgH < lineH || msgH !== msgLines * msgLineH)
  fail('message height mismatch: ' + [ msgH, msgLines, msgLineH ].join(','))
if (padX < 8 * scale || padY < 3 * scale)
  fail('inline prompt padding too small')
if (yesW < 44 * scale || yesH < lineH ||
    noW < 44 * scale || noH < lineH ||
    cancelW < 60 * scale || cancelH < lineH)
  fail('dialog buttons not prominent: ' +
       [ yesW, yesH, noW, noH, cancelW, cancelH ].join(','))
if (!(yesX >= boxX && yesX + yesW <= boxX + boxW && yesY >= boxY &&
      yesY + yesH <= boxY + boxH && noX >= boxX && noX + noW <= boxX + boxW &&
      noY >= boxY && noY + noH <= boxY + boxH &&
      cancelX >= boxX && cancelX + cancelW <= boxX + boxW &&
      cancelY >= boxY && cancelY + cancelH <= boxY + boxH))
  fail('dialog buttons outside inline prompt band')
if (!/ selected=yes selection=0 /.test(dlg)) fail('default selection not Yes')

const backgroundDark = [ 0, 43, 54 ], borderBlue = [ 38, 139, 210 ]
const focusTopH = Math.max(1, Math.round(16 * 0.2 * scale))
const selectedDark = [ 8, 62, 85 ], textLight = [ 253, 246, 227 ]
const textPrimaryDark = [ 147, 161, 161 ]
const step = n => readPPM(steps + '/step-' + String(n).padStart(2, '0') + '.ppm')
const open = step(3), selNo = step(4), selYes = step(5), tabNo = step(6)
const tabCancel = step(7), canceled = step(8), baseline = step(2)
if (count(open, backgroundDark, boxX, boxY, boxX + boxW, boxY + boxH) <
    Math.round(boxW * boxH * 0.4))
  fail('inline prompt band fill missing')
if (count(open, borderBlue, boxX, boxY + boxH - 3 * scale,
          boxX + boxW, boxY + boxH) < boxW * scale)
  fail('inline prompt bottom accent border missing')
// 127 per-pane modelines reserve the top row of the pane; the focused-pane
// top bar stays at the pane's raw top (contentTop), above the modeline and
// above the inline prompt band that starts below the modeline.
if (count(open, borderBlue, boxX, contentTop, boxX + boxW,
          contentTop + focusTopH) < boxW * focusTopH * 0.9)
  fail('inline prompt erased focused pane top bar')
if (count(open, borderBlue, boxX, boxY + focusTopH, boxX + padX,
          boxY + focusTopH + 2 * scale) !== 0)
  fail('inline prompt still has a modal top border')
if (count(open, selectedDark, yesX, yesY, yesX + yesW, yesY + yesH) < 600)
  fail('selected yes fill missing')
if (count(open, selectedDark, noX, noY, noX + noW, noY + noH) !== 0)
  fail('unselected no has selected fill')
if (count(selNo, selectedDark, noX, noY, noX + noW, noY + noH) < 400 ||
    count(selNo, selectedDark, yesX, yesY, yesX + yesW, yesY + yesH) !== 0)
  fail('Right selection did not move highlight to no')
if (!same(open, selYes) || !same(selNo, tabNo))
  fail('Left/Tab selection PPM equality mismatch')
if (count(tabCancel, selectedDark, cancelX, cancelY, cancelX + cancelW,
          cancelY + cancelH) < 400 ||
    count(tabCancel, selectedDark, yesX, yesY, yesX + yesW, yesY + yesH) !== 0 ||
    count(tabCancel, selectedDark, noX, noY, noX + noW, noY + noH) !== 0)
  fail('Tab cancel selection did not highlight cancel')
if (!same(baseline, canceled))
  fail('n cancel did not restore baseline PPM')
const msgInk = textBBox(open, textLight, msgX, msgY, msgX + msgW, msgY + msgH)
if (msgInk.n < 150) fail('message text ink missing: ' + msgInk.n)
if (msgInk.h < Math.round(fontPx * 0.55) || msgInk.w < 60 * scale)
  fail('message text ink missing/too small: ' + JSON.stringify(msgInk))
if (msgInk.h > Math.round(fontPx * 1.05))
  fail('message text ink taller than confirm font: ' + JSON.stringify(msgInk))
if (msgInk.minx < msgX || msgInk.maxx >= msgX + msgW ||
    msgInk.miny < boxY || msgInk.maxy >= boxY + boxH)
  fail('message text escaped inline prompt band: ' + JSON.stringify(msgInk))
if (msgInk.maxx >= yesX)
  fail('message text overlaps Yes button: ' + [ msgInk.maxx, yesX ].join(','))
if (textBBox(open, textLight, yesX, yesY, yesX + yesW, yesY + yesH, 80).n < 4 ||
    textBBox(open, textLight, noX, noY, noX + noW, noY + noH, 80).n < 4 ||
    textBBox(open, textLight, cancelX, cancelY, cancelX + cancelW,
             cancelY + cancelH, 80).n < 4)
  fail('emphasized lowercase y/n/c letter ink missing')
if (textBBox(open, textPrimaryDark, yesX, yesY, yesX + yesW, yesY + yesH,
             40).n < 8 ||
    textBBox(open, textPrimaryDark, noX, noY, noX + noW, noY + noH, 40).n < 8 ||
    textBBox(open, textPrimaryDark, cancelX, cancelY, cancelX + cancelW,
             cancelY + cancelH, 40).n < 8)
  fail('lowercase yes/no/cancel remainder text ink missing')
if (same(open, step(2))) fail('inline prompt did not change PPM')

// Hover No fill (prompt_bg dark [8,64,72]) distinct from unselected status_bg.
// The click-no prompt uses a different target text, so its adjacent button
// coordinates come from its own dialog log.
const nout = fs.readFileSync(dir + '/click-no.out', 'utf8').split('\n')
const ndlg = nout.find(l => l.startsWith('info host_prompt_dialog ') &&
                            l.includes('kind=dir-delete-confirm ') &&
                            l.includes('theme=dark '))
if (!ndlg) fail('missing click-no dialog log')
const hnoX = field(ndlg, 'no_x'), hnoY = field(ndlg, 'no_y')
const hnoW = field(ndlg, 'no_w'), hnoH = field(ndlg, 'no_h')
const hoverNo = readPPM(clickNoSteps + '/step-07.ppm')
if (count(hoverNo, [ 8, 64, 72 ], hnoX, hnoY, hnoX + hnoW, hnoY + hnoH) < 200)
  fail('pointer hover did not highlight no button')

// Light theme colors: band background, blue accent border, selected fill and
// dark text, with no dark-theme leftovers.
const lout = fs.readFileSync(dir + '/light.out', 'utf8').split('\n')
const ldlg = lout.find(l => l.startsWith('info host_prompt_dialog ') &&
                            l.includes('kind=dir-delete-confirm ') &&
                            l.includes('theme=light ') &&
                            l.includes('inline=1 '))
if (!ldlg) fail('missing light dialog log')
const lx = field(ldlg, 'prompt_x'), ly = field(ldlg, 'prompt_y')
const lw = field(ldlg, 'prompt_w'), lh = field(ldlg, 'prompt_h')
const lyesX = field(ldlg, 'yes_x'), lyesY = field(ldlg, 'yes_y')
const lyesW = field(ldlg, 'yes_w'), lyesH = field(ldlg, 'yes_h')
const lmsgX = field(ldlg, 'message_x'), lmsgY = field(ldlg, 'message_y')
const lmsgW = field(ldlg, 'message_w'), lmsgH = field(ldlg, 'message_h')
const lightIm = readPPM(lightSteps + '/step-03.ppm')
const lightBackground = [ 253, 246, 227 ]
const lightSelected = [ 203, 225, 223 ]
const lightText = [ 0, 43, 54 ]
if (count(lightIm, lightBackground, lx, ly, lx + lw, ly + lh) <
    Math.round(lw * lh * 0.4))
  fail('light inline prompt band fill missing')
if (count(lightIm, borderBlue, lx, ly + lh - 3 * scale, lx + lw, ly + lh) <
    lw * scale)
  fail('light inline prompt blue accent missing')
if (count(lightIm, lightSelected, lyesX, lyesY, lyesX + lyesW, lyesY + lyesH) < 400)
  fail('light selected yes fill missing')
if (textBBox(lightIm, lightText, lmsgX, lmsgY, lmsgX + lmsgW, lmsgY + lmsgH).n < 150)
  fail('light inline dark message ink missing')
if (count(lightIm, selectedDark, lx, ly, lx + lw, ly + lh) !== 0 ||
    count(lightIm, [ 0, 43, 54 ], lx, ly, lx + lw, ly + lh) < 100)
  fail('light inline prompt contains dark-theme fill leftovers')
console.log('  ynprompt inline pane-top/shifted-buffer/lowercase-emph/selection/hover/light PPM PASS')
NODE
check_ppm_ink "$YN_DIR/dialog.ppm" 800 400 100
check_ppm_ink "$YN_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$YN_DIR/click-no.ppm" 800 400 100
check_ppm_ink "$YN_DIR/light.ppm" 800 400 100
check_ppm_ink "$YN_DIR/small-steps/step-03.ppm" 320 200 100
if grep -Fq "$YN_TOKEN_VALUE" "$YN_DIR"/*.out "$YN_DIR"/*.err \
   "$YN_DIR"/svc.* "$YN_WORK"/* 2>/dev/null; then
  echo "test: YN capability token leaked into output/log/workspace" >&2
  exit 1
fi
if grep -aFq "$YN_TOKEN_VALUE" "$YN_DIR"/*.ppm "$YN_DIR"/*-steps/*.ppm 2>/dev/null; then
  echo "test: YN capability token leaked into PPM" >&2
  exit 1
fi
kill -0 "$SVC_PID" 2>/dev/null || { echo "test: YN context died after host detach" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$YN_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$YN_SOCK" --token-file "$YN_TOKEN" --role command \
  --session ses_yn_quit <"$YN_DIR/quit.jsonl" \
  >"$YN_DIR/quit.out" 2>"$YN_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: YN service quit rc=$rc" >&2; cat "$YN_DIR/svc.err" >&2 || true; exit 1; }
echo "test: PASS native y/n confirmation inline prompt (Dir delete pane-top/shifted buffer/lowercase emphasized yes-no/keys/pointer/light/PPM/token)"

