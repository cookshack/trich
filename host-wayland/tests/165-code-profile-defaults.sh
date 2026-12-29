#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 165. Profile/global Code provider/model/variant options seed new-session
#      defaults (Electron Bred code.provider.agent / code.model.agent /
#      code.variant.agent) without adding model fields when no options exist.
CP_DIR="$TMP/code-profile"
CP_RUNTIME="$CP_DIR/runtime"
CP_WORK="$CP_DIR/work"
CP_SOCK="$CP_RUNTIME/context.sock"
CP_TOKEN="$CP_RUNTIME/token"
CP_CFG="$CP_DIR/profile-config.json"
mkdir -p "$CP_RUNTIME" "$CP_WORK" "$CP_DIR/steps"
chmod 700 "$CP_RUNTIME"
printf 'hello\n' >"$CP_WORK/note.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$CP_RUNTIME" --work "$CP_WORK" \
  --context-id ctx-code-profile --role command --subscribe-queue 8 \
  --response-queue 64 --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$CP_DIR/svc.out" 2>"$CP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$CP_SOCK" ] && [ "$i" -lt 250 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$CP_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$CP_SOCK" ] || { cat "$CP_DIR/svc.err" >&2; exit 1; }
CP_TOKEN_VALUE=$(cat "$CP_TOKEN")

cat >"$CP_CFG" <<EOF
{"schema":"trich-init/v1","profile":"Main","init_file":"$CP_DIR/init.json","options":{"code.provider.agent":"anthropic","code.model.agent":"claude-sonnet-4","code.variant.agent":"high"},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
EOF
chmod 600 "$CP_CFG"

cat >"$CP_DIR/script.txt" <<'SCRIPT'
code-new Profile default
code-config status
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
  --socket "$CP_SOCK" --token-file "$CP_TOKEN" --role edit \
  --work "$CP_WORK" --profile-config "$CP_CFG" --exit-after-ready \
  --script "$CP_DIR/script.txt" --ppm-step-dir "$CP_DIR/steps" \
  --ppm "$CP_DIR/run.ppm" --width 800 --height 400 \
  >"$CP_DIR/run.out" 2>"$CP_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 165 host rc=$rc" >&2
  cat "$CP_DIR/run.out" "$CP_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^info window_request .*op=code-session .*fields="action":"create","title":"Profile default","agent":"planner","model":"claude-sonnet-4","provider":"anthropic","variant":"high"' "$CP_DIR/run.out" || {
  echo "test: 165 profile Code model defaults missing from code-session request" >&2
  grep 'op=code-session' "$CP_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info host_code_config action=status .*ok=1 response_ok=1 .*model=claude-sonnet-4 provider=anthropic variant=high' "$CP_DIR/run.out" || {
  echo "test: 165 focused Code session did not use profile model defaults" >&2
  grep 'host_code_config action=status' "$CP_DIR/run.out" >&2 || true
  exit 1
}
grep -q '^info service_session .*model=claude-sonnet-4 provider=anthropic variant=high' "$CP_DIR/run.out" || {
  echo "test: 165 service session model fields missing" >&2
  grep 'service_session' "$CP_DIR/run.out" >&2 || true
  exit 1
}
echo "test: PASS 165 Code profile provider/model/variant defaults"
