#!/bin/sh
# weight: 1200 (runner scheduling hint; see tests/run.sh)
set -eu

. "$(dirname "$0")/lib.sh"

# 162. Profile go/place target resolution follows the active buffer current
# directory (todo 106), not the host --work root: absolute resolved profile
# targets must produce distinct correct relative open-dir/open-file requests
# from a focused Dir outside --work (e.g. A-g t -> ~/tmp vs A-g T -> /tmp).
PG_DIR="$TMP/profile-go-cwd"
PG_RUNTIME="$PG_DIR/runtime"
PG_WORK="$PG_DIR/work"
PG_HOME="$PG_DIR/home"
PG_ROOT="$PG_DIR/root"
PG_SOCK="$PG_RUNTIME/context.sock"
PG_TOKEN="$PG_RUNTIME/token"
PG_CFG="$PG_DIR/profile-config.json"
mkdir -p "$PG_RUNTIME" "$PG_WORK" "$PG_HOME/tmp" "$PG_ROOT/tmp"
chmod 700 "$PG_RUNTIME"
printf 'alpha\n' >"$PG_WORK/a.txt"
printf 'home tmp\n' >"$PG_HOME/tmp/home.txt"
printf 'root tmp\n' >"$PG_ROOT/tmp/root.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$PG_RUNTIME" --work "$PG_WORK" \
  --context-id ctx-profile-go-cwd --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$PG_DIR/svc.out" 2>"$PG_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$PG_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$PG_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$PG_SOCK" ] || { cat "$PG_DIR/svc.err" >&2; exit 1; }
cat >"$PG_CFG" <<JSON
{"schema":"trich-init/v1","profile":"Main","init_file":"$PG_DIR/init.json","options":{},"commands":[{"name":"go home tmp","kind":"go","key":"C-c t","description":"Open home tmp","path":":tmp/","resolved_path":"$PG_HOME/tmp","place":true},{"name":"go root tmp","kind":"go","key":"C-c T","description":"Open root tmp","path":"/tmp/","resolved_path":"$PG_ROOT/tmp","place":false}],"bindings":[{"key":"C-c t","command":"go home tmp"},{"key":"C-c T","command":"go root tmp"}],"places":[{"name":"home tmp","path":":tmp/","resolved_path":"$PG_HOME/tmp"}],"roots":["$PG_HOME","$PG_ROOT"],"warnings":[]}
JSON
chmod 600 "$PG_CFG"
cat >"$PG_DIR/script.txt" <<SCRIPT
open-dir $PG_HOME
key C-c t
key C-c T
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$PG_SOCK" --token-file "$PG_TOKEN" --role edit \
  --work "$PG_WORK" --profile-config "$PG_CFG" --exit-after-ready \
  --script "$PG_DIR/script.txt" --width 800 --height 400 \
  >"$PG_DIR/run.out" 2>"$PG_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 162 profile go cwd host rc=$rc" >&2
  cat "$PG_DIR/run.out" "$PG_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^info host_profile_command name="go home tmp" kind=go action=open-dir target="tmp" ok=1$' "$PG_DIR/run.out" || {
  echo "test: 162 go home tmp target not relative to active Dir" >&2
  grep 'host_profile_command' "$PG_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_profile_command name="go root tmp" kind=go action=open-dir target="\.\./\.\./root/tmp" ok=1$' "$PG_DIR/run.out" || {
  echo "test: 162 go root tmp target not relative to active Dir" >&2
  grep 'host_profile_command' "$PG_DIR/run.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-dir .*fields="path":"tmp","replace":true' "$PG_DIR/run.out" || {
  echo "test: 162 go home tmp open-dir path mismatch" >&2
  grep 'op=open-dir' "$PG_DIR/run.out" >&2 || true
  exit 1
}
grep -q 'window_request .*op=open-dir .*fields="path":"\.\./\.\./root/tmp","replace":true' "$PG_DIR/run.out" || {
  echo "test: 162 go root tmp open-dir path mismatch" >&2
  grep 'op=open-dir' "$PG_DIR/run.out" >&2 || true
  exit 1
}
echo "test: PASS profile go targets resolve from active buffer cwd (todo 106)"
