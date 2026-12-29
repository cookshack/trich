#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# ---------------- native profile config integration ----------------
# Host consumes trich-init/v1 profile config: places/personal go commands
# (Dir navigation), bindings into keymap/command dispatch (including builtin
# bindings), core.fontSize precedence explicit --size > bridge > profile opt,
# and invalid config warning/fallback. Service runs without profile config
# here; launcher forwarding is pinned by trich-check.sh.
PC_DIR="$TMP/profile-config"
PC_RUNTIME="$PC_DIR/runtime"
PC_WORK="$PC_DIR/work"
PC_SOCK="$PC_RUNTIME/context.sock"
PC_TOKEN="$PC_RUNTIME/token"
PC_CFG="$PC_DIR/profile-config.json"
PC_BRIDGE="$PC_DIR/bridge.json"
PC_BAD="$PC_DIR/bad-profile-config.json"
PC_BAD_SECRET="PROFILE_CONFIG_BAD_SECRET_51b7"
mkdir -p "$PC_RUNTIME" "$PC_WORK/notes" "$PC_DIR/steps"
chmod 700 "$PC_RUNTIME"
printf 'alpha\n' >"$PC_WORK/a.txt"
printf 'note\n' >"$PC_WORK/notes/n.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$PC_RUNTIME" --work "$PC_WORK" \
  --context-id ctx-host-profile --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$PC_DIR/svc.out" 2>"$PC_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PC_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$PC_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i+1))
done
[ -S "$PC_SOCK" ] || { cat "$PC_DIR/svc.err" >&2; exit 1; }
PC_TOKEN_VALUE=$(cat "$PC_TOKEN")
cat >"$PC_CFG" <<EOF
{"schema":"trich-init/v1","profile":"Main","init_file":"$PC_DIR/init.json","options":{"core.fontSize":19,"auth.secret":"do-not-log"},"commands":[{"name":"go alpha","kind":"go","key":"C-c a","description":"Open alpha","path":"a.txt","resolved_path":"$PC_WORK/a.txt","place":false},{"name":"go notes","kind":"go","key":"C-c n","description":"Open notes","path":"notes","resolved_path":"$PC_WORK/notes","place":true}],"bindings":[{"key":"C-c a","command":"go alpha"},{"key":"C-c n","command":"go notes"},{"key":"C-c s","command":"save"}],"places":[{"name":"Notes","path":"notes","resolved_path":"$PC_WORK/notes"}],"roots":["$PC_WORK","$PC_WORK/notes"],"warnings":[]}
EOF
chmod 600 "$PC_CFG"
cat >"$PC_BAD" <<EOF
{"schema":"trich-init/v1","options":{"auth.secret":"$PC_BAD_SECRET"}
EOF
chmod 600 "$PC_BAD"
cat >"$PC_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
command list
command run go notes
focus a.txt
key C-c n
focus a.txt
describe-key open
describe-key key C-c n
describe-key close
open-file a.txt 1 1
text Z
key C-c s
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit \
  --work "$PC_WORK" --profile-config "$PC_CFG" --exit-after-ready \
  --script "$PC_DIR/script.txt" --ppm-step-dir "$PC_DIR/steps" \
  --ppm "$PC_DIR/run.ppm" --width 800 --height 400 \
  >"$PC_DIR/run.out" 2>"$PC_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: profile config host rc=$rc" >&2
  cat "$PC_DIR/run.out" "$PC_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^info profile_config loaded=1 profile=Main places=1 roots=2 commands=2 bindings=3 warnings=0 font_size_applied=1$' "$PC_DIR/run.out" || {
  echo "test: profile_config summary missing" >&2
  grep 'profile_config' "$PC_DIR/run.out" >&2 || true
  cat "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info text=.* size_px=19 ' "$PC_DIR/run.out" || {
  echo "test: profile core.fontSize not applied" >&2
  grep '^info text=' "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_command_list count=.*$' "$PC_DIR/run.out" || {
  echo "test: profile command list missing" >&2
  exit 1
}
grep -q '^info host_command_list index=[0-9]* name="go notes" key="C-c n" contexts=service,core description="Open notes" modes=global$' "$PC_DIR/run.out" || {
  echo "test: personal command not listed with binding key" >&2
  grep 'host_command_list.*go notes' "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info profile_binding key="C-c n" command="go notes" source=key$' "$PC_DIR/run.out" || {
  echo "test: personal binding dispatch log missing" >&2
  grep 'profile_binding' "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_profile_command name="go notes" kind=go action=open-dir target="notes" ok=1$' "$PC_DIR/run.out" || {
  echo "test: personal go place command did not navigate Dir" >&2
  grep 'host_profile_command' "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-dir .*fields="path":"notes","replace":true' "$PC_DIR/run.out" || {
  echo "test: place navigation did not send relative open-dir" >&2
  grep 'op=open-dir' "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="C-c n" command="go notes" .*found=1$' "$PC_DIR/run.out" || {
  echo "test: describe-key did not resolve personal binding" >&2
  grep 'describe_key' "$PC_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="save" source=key .*ok=1 ' "$PC_DIR/run.out" || {
  echo "test: personal binding to builtin save did not dispatch" >&2
  grep 'host_command .*command="save"' "$PC_DIR/run.out" >&2 || true
  exit 1
}
[ "$(cat "$PC_WORK/a.txt")" = "Zalpha" ] || {
  echo "test: bound save did not write a.txt" >&2
  cat "$PC_WORK/a.txt" >&2 || true
  exit 1
}
grep -q 'window_request .*op=save ' "$PC_DIR/run.out" || {
  echo "test: bind save did not send save request" >&2
  exit 1
}
check_ppm_ink "$PC_DIR/steps/step-01.ppm" 800 400 50

# Function-key F1-F24 profile config parity: real rawkey F8 dispatch to
# shell command in buffer, C-/A-/C-A- chord bindings, personal command key
# F12, script key equivalence, describe-key capture, and rejection of
# lowercase/malformed aliases (f8, C-f8, M-F8, F0, F08, F25, C--F8, c-F8).
PC_FN_SECRET="FNKEY_PROFILE_SECRET_6b3d"
printf 'fn\n' >"$PC_WORK/fn.txt"
PC_FN_CFG="$PC_DIR/fn-profile.json"
PC_FN_STEPS="$PC_DIR/fn-steps"
mkdir -p "$PC_FN_STEPS"
cat >"$PC_FN_CFG" <<EOF
{"schema":"trich-init/v1","profile":"FnBindings","init_file":"$PC_DIR/init.json","options":{"auth.secret":"$PC_FN_SECRET"},"commands":[{"name":"go fn","kind":"go","key":"F12","description":"Open fn file","path":"fn.txt","resolved_path":"$PC_WORK/fn.txt","place":false},{"name":"go bad","kind":"go","key":"f10","description":"Invalid lowercase key","path":"fn.txt","resolved_path":"$PC_WORK/fn.txt","place":false}],"bindings":[{"key":"F8","command":"shell command in buffer"},{"key":"F1","command":"shrug"},{"key":"F13","command":"shrug"},{"key":"F24","command":"shrug"},{"key":"C-F8","command":"shrug"},{"key":"A-F8","command":"shrug"},{"key":"C-A-F8","command":"shrug"},{"key":"f8","command":"save"},{"key":"F25","command":"save"},{"key":"F0","command":"save"},{"key":"F08","command":"save"},{"key":"M-F8","command":"save"},{"key":"C-f8","command":"save"},{"key":"C--F8","command":"save"},{"key":"c-F8","command":"save"}],"places":[],"roots":["$PC_WORK"],"warnings":[]}
EOF
chmod 600 "$PC_FN_CFG"
cat >"$PC_DIR/fn-script.txt" <<'SCRIPT'
command list
open-file fn.txt 1 1
rawkey 66 down
rawkey 66 up
key Escape
key F8
key Escape
rawkey 29 down
rawkey 66 down
rawkey 66 up
rawkey 29 up
rawkey 56 down
rawkey 66 down
rawkey 66 up
rawkey 56 up
rawkey 29 down
rawkey 56 down
rawkey 66 down
rawkey 66 up
rawkey 56 up
rawkey 29 up
key F1
key F13
key F24
key F12
focus fn.txt
describe-key open
rawkey 66 down
rawkey 66 up
describe-key open
describe-key key F8
describe-key open
describe-key key f8
describe-key open
describe-key key F2
describe-key open
describe-key key F25
describe-key open
describe-key key M-F8
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit \
  --work "$PC_WORK" --profile-config "$PC_FN_CFG" --exit-after-ready \
  --script "$PC_DIR/fn-script.txt" --ppm-step-dir "$PC_FN_STEPS" \
  --ppm "$PC_DIR/fn.ppm" --width 800 --height 400 \
  >"$PC_DIR/fn.out" 2>"$PC_DIR/fn.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: function-key profile host rc=$rc" >&2
  cat "$PC_DIR/fn.out" "$PC_DIR/fn.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$PC_DIR/fn.err" || {
  echo "test: function-key profile missing ready stage" >&2
  cat "$PC_DIR/fn.err" >&2 || true
  exit 1
}
if grep -q 'script_step .*response_ok=0' "$PC_DIR/fn.out"; then
  echo "test: function-key profile script rejected a step" >&2
  grep 'script_step .*response_ok=0' "$PC_DIR/fn.out" >&2 || true
  exit 1
fi
grep -q '^info profile_config loaded=1 profile=FnBindings places=0 roots=1 commands=1 bindings=8 warnings=0 font_size_applied=0$' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile config summary/parity count mismatch" >&2
  grep 'profile_config' "$PC_DIR/fn.out" >&2 || true
  cat "$PC_DIR/fn.out" >&2 || true
  exit 1
}
grep -q '^info host_command_list index=[0-9]* name="go fn" key="F12" contexts=service,core description="Open fn file" modes=global$' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile command key F12 not listed" >&2
  grep 'host_command_list.*go fn' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
if grep -q 'host_command_list.*go bad' "$PC_DIR/fn.out"; then
  echo "test: function-key profile loaded invalid lowercase command key f10" >&2
  grep 'host_command_list.*go bad' "$PC_DIR/fn.out" >&2 || true
  exit 1
fi
grep -q '^key source=wayland keycode=66 keysym_name=F8 text=(none) state=pressed repeat=0 composing=0 ctrl=0 alt=0 shift=0 token=F8 modifier=0 pending=(none)$' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile rawkey F8 token missing" >&2
  grep '^key source=' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 .* state=pressed .* ctrl=1 alt=0 shift=0 token=C-F8 ' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile C-F8 token missing" >&2
  grep '^key source=' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 .* state=pressed .* ctrl=0 alt=1 shift=0 token=A-F8 ' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile A-F8 token missing" >&2
  grep '^key source=' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
grep -q '^key source=wayland keycode=66 .* state=pressed .* ctrl=1 alt=1 shift=0 token=C-A-F8 ' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile C-A-F8 token missing" >&2
  grep '^key source=' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info profile_binding key="F8" command="shell command in buffer" source=key$' "$PC_DIR/fn.out" || true)" -eq 2 ] || {
  echo "test: function-key profile F8 raw/script binding dispatch count mismatch" >&2
  grep 'profile_binding' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
for fn_key in C-F8 A-F8 C-A-F8 F1 F13 F24; do
  grep -q "^info profile_binding key=\"$fn_key\" command=\"shrug\" source=key$" \
    "$PC_DIR/fn.out" || {
    echo "test: function-key profile binding $fn_key -> shrug missing" >&2
    grep 'profile_binding' "$PC_DIR/fn.out" >&2 || true
    exit 1
  }
done
grep -q '^info profile_binding key="F12" command="go fn" source=key$' "$PC_DIR/fn.out" || {
  echo "test: function-key profile F12 command binding dispatch missing" >&2
  grep 'profile_binding' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
grep -q '^info host_profile_command name="go fn" kind=go action=open-file target="fn.txt" ok=1$' \
  "$PC_DIR/fn.out" || {
  echo "test: function-key profile go fn target/action mismatch" >&2
  grep 'host_profile_command' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
[ "$(grep -c '^info describe_key key="F8" command="shell command in buffer" .* context="service" mode=editable found=1$' "$PC_DIR/fn.out" || true)" -eq 2 ] || {
  echo "test: function-key profile describe-key F8 raw/script count mismatch" >&2
  grep 'describe_key' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
for fn_bad in f8 F2 F25 M-F8; do
  grep -q "^info describe_key key=\"$fn_bad\" command=\"\" desc=\"\" context=\"service\" mode=editable found=0$" \
    "$PC_DIR/fn.out" || {
    echo "test: function-key profile describe-key invalid/unbound $fn_bad mismatch" >&2
    grep 'describe_key' "$PC_DIR/fn.out" >&2 || true
    exit 1
  }
done
if grep -Eq '^info profile_binding key="(f8|F25|F0|F08|M-F8|C-f8|C--F8|c-F8)"' "$PC_DIR/fn.out"; then
  echo "test: function-key profile dispatched an invalid F-key alias binding" >&2
  grep 'profile_binding' "$PC_DIR/fn.out" >&2 || true
  exit 1
fi
grep -q 'host_status text="Help: Describe Key  F8 -> shell command in buffer"' "$PC_DIR/fn.out" || {
  echo "test: function-key profile describe-key bound status missing" >&2
  grep 'host_status.*describe_key' "$PC_DIR/fn.out" >&2 || true
  exit 1
}
for fn_bad in f8 F2 F25 M-F8; do
  grep -q "host_status text=\"Help: Describe Key  $fn_bad -> unbound\"" "$PC_DIR/fn.out" || {
    echo "test: function-key profile unbound status $fn_bad missing" >&2
    grep 'host_status.*describe_key' "$PC_DIR/fn.out" >&2 || true
    exit 1
  }
done
if grep -Fq "$PC_FN_SECRET" "$PC_DIR/fn.out" "$PC_DIR/fn.err" \
    "$PC_DIR/fn.ppm" "$PC_FN_STEPS"/*.ppm; then
  echo "test: function-key profile leaked sensitive option value" >&2
  exit 1
fi
if grep -Fq "$PC_TOKEN_VALUE" "$PC_DIR/fn.out" "$PC_DIR/fn.err" "$PC_DIR/fn.ppm"; then
  echo "test: function-key profile leaked capability token" >&2
  exit 1
fi
check_ppm_ink "$PC_DIR/fn.ppm" 800 400 100
check_ppm_ink "$PC_FN_STEPS/step-03.ppm" 800 400 100
if cmp -s "$PC_FN_STEPS/step-02.ppm" "$PC_FN_STEPS/step-03.ppm"; then
  echo "test: function-key F8 shell prompt did not change rendered frame" >&2
  exit 1
fi
if cmp -s "$PC_FN_STEPS/step-03.ppm" "$PC_FN_STEPS/step-05.ppm"; then
  echo "test: function-key F8 shell prompt cancel did not change rendered frame" >&2
  exit 1
fi
echo "test: PASS function-key profile F8/chords/command-key/describe-key parity + invalid alias rejection"

# Profile go targets resolve relative to the active buffer current dir (todo
# 106), not the host --work root; two absolute targets under different bases
# must produce distinct correct relative requests.
PC_HOME="$PC_DIR/cwd-home"
PC_ROOT="$PC_DIR/cwd-root"
PC_CFG_CWD="$PC_DIR/profile-cwd.json"
mkdir -p "$PC_HOME/tmp" "$PC_ROOT/tmp"
cat >"$PC_CFG_CWD" <<EOF
{"schema":"trich-init/v1","profile":"Main","init_file":"$PC_DIR/init.json","options":{},"commands":[{"name":"go home tmp","kind":"go","key":"C-c t","description":"Open home tmp","path":":tmp/","resolved_path":"$PC_HOME/tmp","place":true},{"name":"go root tmp","kind":"go","key":"C-c T","description":"Open root tmp","path":"/tmp/","resolved_path":"$PC_ROOT/tmp","place":false}],"bindings":[{"key":"C-c t","command":"go home tmp"},{"key":"C-c T","command":"go root tmp"}],"places":[{"name":"home tmp","path":":tmp/","resolved_path":"$PC_HOME/tmp"}],"roots":["$PC_HOME","$PC_ROOT"],"warnings":[]}
EOF
chmod 600 "$PC_CFG_CWD"
cat >"$PC_DIR/cwd-script.txt" <<SCRIPT
open-dir $PC_HOME
key C-c t
key C-c T
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit --work "$PC_WORK" \
  --profile-config "$PC_CFG_CWD" --exit-after-ready --script "$PC_DIR/cwd-script.txt" \
  >"$PC_DIR/cwd.out" 2>"$PC_DIR/cwd.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: profile config active-cwd host rc=$rc" >&2
  cat "$PC_DIR/cwd.out" "$PC_DIR/cwd.err" >&2 || true
  exit 1
}
grep -q '^info host_profile_command name="go home tmp" kind=go action=open-dir target="tmp" ok=1$' "$PC_DIR/cwd.out" || {
  echo "test: profile go home tmp did not target active cwd tmp" >&2
  grep 'host_profile_command' "$PC_DIR/cwd.out" >&2 || true
  exit 1
}
grep -q '^info host_profile_command name="go root tmp" kind=go action=open-dir target="\.\./\.\./cwd-root/tmp" ok=1$' "$PC_DIR/cwd.out" || {
  echo "test: profile go root tmp did not target ../cwd-root/tmp from active cwd" >&2
  grep 'host_profile_command' "$PC_DIR/cwd.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-dir .*fields="path":"tmp","replace":true' "$PC_DIR/cwd.out" || {
  echo "test: profile go home tmp open-dir request missing active-relative path" >&2
  grep 'op=open-dir' "$PC_DIR/cwd.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-dir .*fields="path":"\.\./\.\./cwd-root/tmp","replace":true' "$PC_DIR/cwd.out" || {
  echo "test: profile go root tmp open-dir request missing active-relative path" >&2
  grep 'op=open-dir' "$PC_DIR/cwd.out" >&2 || true
  exit 1
}

# Explicit --size wins over profile option.
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit --work "$PC_WORK" \
  --profile-config "$PC_CFG" --size 24 --exit-after-ready \
  >"$PC_DIR/size-flag.out" 2>"$PC_DIR/size-flag.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$PC_DIR/size-flag.out" "$PC_DIR/size-flag.err" >&2; exit 1; }
grep -q '^info text=.* size_px=24 ' "$PC_DIR/size-flag.out" || {
  echo "test: explicit --size did not win over profile opt" >&2
  grep '^info text=' "$PC_DIR/size-flag.out" >&2 || true
  exit 1
}

# Existing bridge/window-state size wins over profile opt; explicit still wins.
cat >"$PC_BRIDGE" <<'EOF'
{"schema":"trich-window-state/v1","width":800,"height":400,"maximized":false,"fullscreen":false,"size_px":21}
EOF
chmod 600 "$PC_BRIDGE"
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit --work "$PC_WORK" \
  --profile-config "$PC_CFG" --window-state-file "$PC_BRIDGE" --exit-after-ready \
  >"$PC_DIR/bridge.out" 2>"$PC_DIR/bridge.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$PC_DIR/bridge.out" "$PC_DIR/bridge.err" >&2; exit 1; }
grep -q '^info profile_config bridge_font_size=21$' "$PC_DIR/bridge.out" || {
  echo "test: bridge size_px precedence not logged" >&2
  grep 'bridge_font' "$PC_DIR/bridge.out" >&2 || true
  exit 1
}
grep -q '^info text=.* size_px=21 ' "$PC_DIR/bridge.out" || {
  echo "test: bridge size did not win over profile opt" >&2
  grep '^info text=' "$PC_DIR/bridge.out" >&2 || true
  exit 1
}

# Invalid profile config warns and falls back (default size, no crash/leak).
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 25 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit --work "$PC_WORK" \
  --profile-config "$PC_BAD" --exit-after-ready \
  >"$PC_DIR/bad.out" 2>"$PC_DIR/bad.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat "$PC_DIR/bad.out" "$PC_DIR/bad.err" >&2; exit 1; }
grep -q '^info profile_config loaded=0 ' "$PC_DIR/bad.out" || {
  echo "test: invalid profile config fallback summary missing" >&2
  cat "$PC_DIR/bad.out" >&2 || true
  exit 1
}
grep -q 'host: warning: profile config unavailable (invalid JSON)' "$PC_DIR/bad.err" || {
  echo "test: invalid profile config warning missing" >&2
  cat "$PC_DIR/bad.err" >&2 || true
  exit 1
}
grep -q '^info text=.* size_px=16 ' "$PC_DIR/bad.out" || {
  echo "test: invalid profile config did not fall back to default font size" >&2
  grep '^info text=' "$PC_DIR/bad.out" >&2 || true
  exit 1
}
if grep -Fq "$PC_BAD_SECRET" "$PC_DIR/bad.out" "$PC_DIR/bad.err" "$PC_DIR/svc.out" "$PC_DIR/svc.err"; then
  echo "test: invalid profile config leaked secret" >&2
  exit 1
fi
if grep -Fq "$PC_TOKEN_VALUE" "$PC_DIR/run.out" "$PC_DIR/run.err" \
   "$PC_DIR/size-flag.out" "$PC_DIR/size-flag.err" \
   "$PC_DIR/bridge.out" "$PC_DIR/bridge.err" \
   "$PC_DIR/bad.out" "$PC_DIR/bad.err"; then
  echo "test: profile config test leaked capability token" >&2
  exit 1
fi

# Host-owned Options buffer: command/A-x/script open, sorted rows with
# effective builtins, bool/theme toggles, array/struct detail expand, g
# refresh, Escape close, secret redaction, and bridge changed-options map.
# The pane-local buffer / bury / Buffers-list / global-key coverage follows
# the original toggle/bridge run below.
PC_OPT_DIR="$PC_DIR/options"
PC_OPT_CFG="$PC_OPT_DIR/profile-config.json"
PC_OPT_BRIDGE="$PC_OPT_DIR/bridge.json"
PC_OPT_STEPS="$PC_OPT_DIR/steps"
PC_OPT_SECRET="OPTIONS_SECRET_9e4c2a"
mkdir -p "$PC_OPT_DIR" "$PC_OPT_STEPS"
cat >"$PC_OPT_CFG" <<EOF
{"schema":"trich-init/v1","profile":"Main","options":{"core.fontSize":19,"core.theme.mode":"light","core.throwOnWarn.enabled":false,"code.mounts.extra":["/mnt/a",{"path":"/mnt/b","ro":true}],"auth.secret":"$PC_OPT_SECRET","z.struct":{"alpha":1,"beta":"two"}},"commands":[],"bindings":[],"places":[],"roots":["$PC_WORK"],"warnings":[]}
EOF
chmod 600 "$PC_OPT_CFG"
cat >"$PC_OPT_DIR/script.txt" <<'SCRIPT'
key A-x
text options
key Enter
options status
key Escape
options status
command run options
options status
options list
options select core.throwOnWarn.enabled
key Enter
options select code.mounts.extra
key Enter
options select z.struct
key Enter
options select auth.secret
key g
options status
options select core.theme.mode
key Enter
key Escape
options status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit \
  --work "$PC_WORK" --profile-config "$PC_OPT_CFG" --exit-after-ready \
  --script "$PC_OPT_DIR/script.txt" --ppm-step-dir "$PC_OPT_STEPS" \
  --ppm "$PC_OPT_DIR/run.ppm" --width 800 --height 400 \
  --window-state-file "$PC_OPT_BRIDGE" \
  >"$PC_OPT_DIR/run.out" 2>"$PC_OPT_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: options overlay host rc=$rc" >&2
  cat "$PC_OPT_DIR/run.out" "$PC_OPT_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="options" source=prompt .*ok=1 ' "$PC_OPT_DIR/run.out" || {
  echo "test: options A-x command dispatch missing" >&2
  grep 'host_command .*command="options"' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_command kind=execute command="options" source=direct .*ok=1 ' "$PC_OPT_DIR/run.out" || {
  echo "test: options command-run dispatch missing" >&2
  grep 'host_command .*command="options"' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_open ok=1 active=1 count=8 selection=0 ' "$PC_OPT_DIR/run.out" || {
  echo "test: options_open missing/wrong" >&2
  grep 'options_open' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_status active=0 count=8 ' "$PC_OPT_DIR/run.out" || {
  echo "test: options Escape close missing" >&2
  grep 'options_status' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_toggle ok=1 action=toggle name="core.throwOnWarn.enabled" type=bool changed=1 source=key$' "$PC_OPT_DIR/run.out" || {
  echo "test: options bool toggle missing" >&2
  grep 'options_toggle' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_toggle ok=1 action=toggle name="core.theme.mode" type=str changed=1 source=key$' "$PC_OPT_DIR/run.out" || {
  echo "test: options theme toggle missing" >&2
  grep 'options_toggle' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_theme theme=dark source=options$' "$PC_OPT_DIR/run.out" || {
  echo "test: options theme toggle did not apply" >&2
  grep 'host_theme' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_detail ok=1 action=toggle_detail name="code.mounts.extra" type=array expanded=1 lines=[2-9][0-9]* sensitive=0 source=key$' "$PC_OPT_DIR/run.out" || {
  echo "test: options array detail expand missing" >&2
  grep 'options_detail' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_detail ok=1 action=toggle_detail name="z.struct" type=struct expanded=1 lines=[2-9][0-9]* sensitive=0 source=key$' "$PC_OPT_DIR/run.out" || {
  echo "test: options struct detail expand missing" >&2
  grep 'options_detail' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_refresh ok=1 count=8 selection=0 scroll=0 pending=1 truncated=0 source=key$' "$PC_OPT_DIR/run.out" || {
  echo "test: options g refresh missing" >&2
  grep 'options_refresh' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info options_close action=close count=8 ' "$PC_OPT_DIR/run.out" || {
  echo "test: options close log missing" >&2
  grep 'options_close' "$PC_OPT_DIR/run.out" >&2 || true
  exit 1
}
node - "$PC_OPT_DIR/run.out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
const items = lines.filter(l => l.startsWith('info options_item ')).map(l => {
  const m = l.match(/index=(\d+) name="([^"]*)" type=([^ ]+) expanded=(\d+) sensitive=(\d+)/)
  return m ? { index: Number(m[1]), name: m[2], type: m[3], sensitive: Number(m[5]) } : null
})
if (items.length < 8) {
  console.error('test: options list items missing')
  process.exit(1)
}
const first = items.slice(0, 8)
const names = first.map(i => i.name)
const sorted = names.slice().sort()
if (JSON.stringify(names) !== JSON.stringify(sorted) || new Set(names).size !== 8) {
  console.error('test: options rows not sorted: ' + JSON.stringify(names))
  process.exit(1)
}
const byName = Object.fromEntries(first.map(i => [i.name, i]))
for (const [ name, type ] of [
  [ 'auth.secret', 'str' ], [ 'code.mounts.extra', 'array' ],
  [ 'core.fontSize', 'int' ], [ 'core.search.files.recurse', 'bool' ],
  [ 'core.theme.mode', 'str' ], [ 'core.theme.palette', 'str' ],
  [ 'core.throwOnWarn.enabled', 'bool' ], [ 'z.struct', 'struct' ]
]) {
  if (!byName[name] || byName[name].type !== type) {
    console.error('test: option row type missing/wrong for ' + name)
    process.exit(1)
  }
}
if (byName['auth.secret'].sensitive !== 1) {
  console.error('test: sensitive option not marked')
  process.exit(1)
}
NODE
[ -f "$PC_OPT_BRIDGE" ] && [ "$(stat -c %a "$PC_OPT_BRIDGE")" = 600 ] || {
  echo "test: options bridge missing/mode" >&2
  exit 1
}
node - "$PC_OPT_BRIDGE" <<'NODE'
const fs = require('fs')
const j = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
if (j.schema !== 'trich-window-state/v1' || j.theme !== 'dark' || j.size_px !== 19)
  process.exit(1)
if (j.options !== undefined) {
  console.error('test: legacy bridge options map unexpectedly emitted')
  process.exit(1)
}
if (JSON.stringify(j.option_changes) !== JSON.stringify({
  'core.theme.mode': { scope: 'profile', value: 'dark' },
  'core.throwOnWarn.enabled': { scope: 'profile', value: true }
})) {
  console.error('test: unexpected bridge option_changes: ' + JSON.stringify(j.option_changes))
  process.exit(1)
}
NODE
check_ppm_ink "$PC_OPT_STEPS/step-04.ppm" 800 400 100
check_ppm_ink "$PC_OPT_STEPS/step-11.ppm" 800 400 100
if cmp -s "$PC_OPT_STEPS/step-10.ppm" "$PC_OPT_STEPS/step-11.ppm"; then
  echo "test: options bool toggle did not change PPM" >&2
  exit 1
fi
if cmp -s "$PC_OPT_STEPS/step-12.ppm" "$PC_OPT_STEPS/step-13.ppm"; then
  echo "test: options detail expand did not change PPM" >&2
  exit 1
fi
if grep -Fq "$PC_OPT_SECRET" "$PC_OPT_DIR/run.out" "$PC_OPT_DIR/run.err" \
    "$PC_OPT_BRIDGE" "$PC_DIR/svc.out" "$PC_DIR/svc.err"; then
  echo "test: options overlay leaked sensitive option value" >&2
  exit 1
fi
if grep -Fq "$PC_TOKEN_VALUE" "$PC_OPT_DIR/run.out" "$PC_OPT_DIR/run.err" \
    "$PC_OPT_BRIDGE"; then
  echo "test: options overlay leaked capability token" >&2
  exit 1
fi
# Pane-local Options singleton buffer: draws in the active pane, local
# movement/toggle/detail/refresh/close, q and C-x C-b bury leaving the
# previous/next service buffer visible, options reopens it, Buffers list
# pseudo_hook lists/opens Options, and global C-h k, C-x C-j, C-o, C-x A-b
# still route first instead of being swallowed by Options.
PC_OPT_LOCAL_STEPS="$PC_OPT_DIR/local-steps"
mkdir -p "$PC_OPT_LOCAL_STEPS"
cat >"$PC_OPT_DIR/local-script.txt" <<SCRIPT
open-file $PC_WORK/a.txt 1 1
open-file $PC_WORK/notes/n.txt 1 1
command run options
options status
key n
key p
key C-n
key C-p
key Home
key End
key g
options select core.throwOnWarn.enabled
key q
options status
command run options
options status
key C-x
key C-b
options status
command run options
key C-x
key A-b
buffers status
buffers select Options
buffers activate
options status
key C-h
key k
key C-x
key A-b
options status
key C-x
key C-j
options status
command run options
key C-o
options status
key C-o
options status
key C-x
key 1
options status
command run options
key Escape
options status
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role edit \
  --work "$PC_WORK" --profile-config "$PC_OPT_CFG" --exit-after-ready \
  --script "$PC_OPT_DIR/local-script.txt" \
  --ppm-step-dir "$PC_OPT_LOCAL_STEPS" --ppm "$PC_OPT_DIR/local.ppm" \
  --width 800 --height 400 \
  >"$PC_OPT_DIR/local.out" 2>"$PC_OPT_DIR/local.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: options local buffer host rc=$rc" >&2
  cat "$PC_OPT_DIR/local.out" "$PC_OPT_DIR/local.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$PC_OPT_DIR/local.out"; then
  echo "test: options local script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
fi
grep -q '^info options_open ok=1 active=1 count=8 .* pane=pane-[0-9]\+ source=command$' "$PC_OPT_DIR/local.out" || {
  echo "test: options local open/pane missing" >&2
  grep 'options_open' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info options_select .* action=next source=key$' "$PC_OPT_DIR/local.out" || {
  echo "test: options n/C-n movement missing" >&2
  grep 'options_select' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info options_select .* action=prev source=key$' "$PC_OPT_DIR/local.out" || {
  echo "test: options p/C-p movement missing" >&2
  grep 'options_select' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info options_refresh ok=1 count=8 .* source=key$' "$PC_OPT_DIR/local.out" || {
  echo "test: options local g refresh missing" >&2
  grep 'options_refresh' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info options_close action=bury count=8 selection=[0-9]\+ pane=pane-[0-9]\+ source=key$' "$PC_OPT_DIR/local.out" || {
  echo "test: options q/C-x C-b bury close missing" >&2
  grep 'options_close' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info host_bury action=bury source=key ok=1 result=ok ' "$PC_OPT_DIR/local.out" || {
  echo "test: options bury service ring action missing" >&2
  grep 'host_bury' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info buffers_item .* kind=builtin mode=View marker=none icon=V modified=0 selected=1 .*pseudo=0 name_len=7 path_len=0 .*' "$PC_OPT_DIR/local.out" || {
  echo "test: Buffers list missing selected Options builtin row" >&2
  grep 'buffers_item' "$PC_OPT_DIR/local.out" | tail -10 >&2 || true
  exit 1
}
grep -q '^info buffers_activate ok=1 action=activate .* view="view-[0-9]\+" kind=builtin mode=View .*op=\(tab\|focus\) response_ok=1 .* source=script$' "$PC_OPT_DIR/local.out" || {
  echo "test: Buffers list Options activation missing" >&2
  grep 'buffers_activate' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info options_status active=1 .* source=script$' "$PC_OPT_DIR/local.out" || {
  echo "test: Options not active after Buffers builtin activation" >&2
  grep 'options_status' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info describe_key key="C-x A-b" command="buffers" .*found=1$' "$PC_OPT_DIR/local.out" || {
  echo "test: C-h k describe-key swallowed by Options" >&2
  grep 'describe_key' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=open-dir .*fields="path":"\."' "$PC_OPT_DIR/local.out" || {
  echo "test: C-x C-j parent swallowed by Options" >&2
  grep 'window_request.*op=open-dir' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=pane .*fields="action":"split","orientation":"horizontal"' "$PC_OPT_DIR/local.out" || {
  echo "test: C-o pane next-or-split swallowed by Options" >&2
  grep 'window_request.*op=pane' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
options_service_closes=$(grep -c '^info options_close .*source=service$' "$PC_OPT_DIR/local.out" || true)
if [ "$options_service_closes" -ne 1 ]; then
  echo "test: expected only C-x C-j parent to auto-close Options, got $options_service_closes service closes" >&2
  grep 'options_close' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
fi
grep -q '^info options_status active=1 .* pane=pane-[0-9]\+ source=script$' "$PC_OPT_DIR/local.out" || {
  echo "test: Options split status missing" >&2
  grep 'options_status' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=focus .*fields="pane":"pane-[0-9]\+"' "$PC_OPT_DIR/local.out" || {
  echo "test: C-o did not focus next pane while Options split" >&2
  grep 'window_request.*op=focus' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
grep -q '^info options_close action=close count=8 selection=[0-9]\+ pane=pane-[0-9]\+ source=key$' "$PC_OPT_DIR/local.out" || {
  echo "test: Options Escape close missing" >&2
  grep 'options_close' "$PC_OPT_DIR/local.out" >&2 || true
  exit 1
}
if grep -Fq "$PC_OPT_SECRET" "$PC_OPT_DIR/local.out" "$PC_OPT_DIR/local.err"; then
  echo "test: options local buffer leaked sensitive option value" >&2
  exit 1
fi
if grep -Fq "$PC_TOKEN_VALUE" "$PC_OPT_DIR/local.out" "$PC_OPT_DIR/local.err" \
    "$PC_OPT_DIR/local.ppm"; then
  echo "test: options local buffer leaked capability token" >&2
  exit 1
fi
check_ppm_ink "$PC_OPT_LOCAL_STEPS/step-03.ppm" 800 400 100
check_ppm_halves_ink "$PC_OPT_LOCAL_STEPS/step-36.ppm" 800 400 1000
echo "test: PASS options buffer pane-local/movement/refresh/bury/rewake/Buffers-builtin/C-o-split/global-keys"
echo "test: PASS options overlay open/sorted/bool+theme toggle/detail/refresh/close/redaction/bridge"

kill -0 "$SVC_PID" 2>/dev/null || { echo "test: profile config service died" >&2; exit 1; }
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"quit"}}\n' >"$PC_DIR/quit.jsonl"
node "$AGENT_CLI" --socket "$PC_SOCK" --token-file "$PC_TOKEN" --role command \
  --session ses_profile_quit <"$PC_DIR/quit.jsonl" \
  >"$PC_DIR/quit.out" 2>"$PC_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || { echo "test: profile config service quit rc=$rc" >&2; exit 1; }
echo "test: PASS profile config host places/commands/bindings/font precedence/fallback"
