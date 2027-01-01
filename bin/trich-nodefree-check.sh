#!/usr/bin/env bash
# Focused Node-free regression for the daily host path. A failing fake `node`
# is placed first on PATH; launcher/service/host/opencode/wrapper/CLI paths
# must never invoke it (marker file stays absent).
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd -P -- "$HERE/.." && pwd)

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-nodefree-check.$$"
NODE_MARKER="$TMP/node-was-spawned"

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

cleanup() {
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

mkdir -p "$TMP"
chmod 700 "$TMP"

# Build/refresh production binaries before the fake node PATH is installed.
GO_BIN="${GO:-/home/matt/tools/m2/go/bin/go}"
if [ ! -x "$GO_BIN" ]; then
  GO_BIN=$(command -v go || true)
fi
if [ -n "$GO_BIN" ] && [ -x "$GO_BIN" ]; then
  (cd "$REPO_ROOT/logic-go" && make GO="$GO_BIN" build >/dev/null)
else
  for b in trich trich-service trich-opencode trich-profile trich-profile-config \
           trich-session trich-init trich-mounts trich-dev trich-serve \
           trich-contexts trich-build; do
    [ -x "$REPO_ROOT/logic-go/.build/$b" ] || fail "logic-go/.build/$b missing and no Go toolchain to build it"
  done
fi

HOST_BIN="$REPO_ROOT/host-wayland/trich-host"
HOST_SMOKE=1
if [ ! -x "$HOST_BIN" ]; then
  if ! make -C "$REPO_ROOT/host-wayland" -j"${TRICH_BUILD_JOBS:-4}" trich-host >/dev/null 2>&1; then
    HOST_SMOKE=0
    echo "check: SKIP host smoke (host-wayland/trich-host unavailable and could not be built)"
  fi
fi

FAKE_BIN="$TMP/fake-bin"
FAKE_DOCKER_BIN="$TMP/fake-docker-bin"
mkdir -p "$FAKE_BIN" "$FAKE_DOCKER_BIN" "$TMP/home" "$TMP/work" "$TMP/config" "$TMP/cache"
cat >"$FAKE_BIN/node" <<'NODE'
#!/bin/sh
printf 'spawned args=%s\n' "$*" >> "$NODE_MARKER"
exit 99
NODE
chmod +x "$FAKE_BIN/node"
cat >"$FAKE_DOCKER_BIN/docker" <<'DOCKER'
#!/bin/sh
printf '%s\n' "$*" >> "${FAKE_DOCKER_LOG:?}"
case "$1" in
  image|info|version|ps) exit 0 ;;
  *) echo "fake docker: $*" >&2; exit 1 ;;
esac
DOCKER
chmod +x "$FAKE_DOCKER_BIN/docker"

export NODE_MARKER
PATH="$FAKE_BIN:$PATH"
export PATH
export GO=/nonexistent/go
export HOME="$TMP/home"
export XDG_CONFIG_HOME="$TMP/config"
export XDG_CACHE_HOME="$TMP/cache"
unset WAYLAND_DISPLAY XDG_RUNTIME_DIR TRICH_NATIVE_PROFILE_DIR TRICH_OPENCODE_SUPERVISOR TRICH_PROFILE_NODE_CLI || true

# run_check LABEL ALLOWED_RC CMD...
run_check() {
  label=$1
  allowed=$2
  shift 2
  set +e
  timeout 15 "$@" >"$TMP/last.out" 2>"$TMP/last.err"
  rc=$?
  set -e
  case " $allowed " in
    *" $rc "*) ;;
    *)
      cat "$TMP/last.out" "$TMP/last.err" >&2 || true
      fail "$label exit $rc (want $allowed)"
      ;;
  esac
  if [ -e "$NODE_MARKER" ]; then
    fail "$label spawned fake Node: $(cat "$NODE_MARKER")"
  fi
  pass "$label"
}

LAUNCHER="$REPO_ROOT/bin/trich"
SERVICE="$REPO_ROOT/logic-go/trich-service"
OPENCODE="$REPO_ROOT/bin/trich-opencode"
RUNTIME="$TMP/runtime"
OC_RUNTIME="$TMP/oc-runtime"

# Launcher CLI paths that do not need a real display/service.
run_check "bin/trich --version" 0 "$LAUNCHER" --version
run_check "bin/trich --help" 0 "$LAUNCHER" --help
run_check "bin/trich doctor human" 0 "$LAUNCHER" doctor --runtime "$RUNTIME"
grep -Fq "[ok] Node: not required for the daily path" "$TMP/last.out" \
  || { cat "$TMP/last.out" >&2; fail "doctor human missing Node not-required line"; }
run_check "bin/trich doctor --json" 0 "$LAUNCHER" doctor --runtime "$RUNTIME" --json
grep -Fq '"schema": "trich-doctor/v0"' "$TMP/last.out" \
  || fail "doctor JSON missing trich-doctor/v0 schema"
grep -Fq '"cacheHygiene": {' "$TMP/last.out" \
  || fail "doctor JSON missing cacheHygiene"
if grep -Fq '"required": true' "$TMP/last.out"; then
  fail "doctor JSON still marks Node required"
fi
run_check "bin/trich status human (not running)" 1 "$LAUNCHER" status --runtime "$RUNTIME"
run_check "bin/trich status --json (not running)" 1 "$LAUNCHER" status --runtime "$RUNTIME" --json
[ ! -e "$RUNTIME" ] || fail "launcher status/doctor created runtime dir"

# Service CLI help/version.
run_check "trich-service --version" 0 "$SERVICE" --version
run_check "trich-service --help" 0 "$SERVICE" --help

# Native host help and headless fail-fast without display.
if [ "$HOST_SMOKE" = 1 ]; then
  run_check "trich-host --help" 0 "$HOST_BIN" --help
  TOKEN_FILE="$TMP/host-token"
  printf 'tok\n' >"$TOKEN_FILE"
  chmod 600 "$TOKEN_FILE"
  run_check "trich-host headless no-display fail-fast" 2 \
    env -u WAYLAND_DISPLAY -u XDG_RUNTIME_DIR \
    "$HOST_BIN" --exit-after-ready --socket "$TMP/nonexistent.sock" --token-file "$TOKEN_FILE"
fi

# Supervisor CLI: help, read-only status/candidates, metadata clean paths,
# and ensure with a fake docker that fails image build (no real Docker/Node).
run_check "trich-opencode --help" 0 "$OPENCODE" --help
run_check "trich-opencode buffer --help" 0 "$OPENCODE" buffer --help
run_check "trich-opencode candidates --json" 0 "$OPENCODE" candidates --cwd "$TMP/work" --json
run_check "trich-opencode status --json (stopped)" 1 "$OPENCODE" status --runtime "$OC_RUNTIME" --json
run_check "trich-opencode prune --json" 0 "$OPENCODE" prune --runtime "$OC_RUNTIME" --json
run_check "trich-opencode stop-all --json" 0 "$OPENCODE" stop-all --runtime "$OC_RUNTIME" --json
FAKE_DOCKER_LOG="$TMP/fake-docker.log"
run_check "trich-opencode ensure via fake docker" 1 \
  env PATH="$FAKE_DOCKER_BIN:$PATH" FAKE_DOCKER_LOG="$FAKE_DOCKER_LOG" \
  "$OPENCODE" ensure --runtime "$OC_RUNTIME" --buffer-id buf-nodefree \
  --cwd "$TMP/work" --home "$TMP/home" --json --runtime-kind docker
[ -s "$FAKE_DOCKER_LOG" ] || fail "trich-opencode ensure did not invoke fake docker"

# Remaining Go CLI wrappers.
for spec in \
  "trich-profile|0" \
  "trich-profile-config|0" \
  "trich-session|0" \
  "trich-init|0" \
  "trich-mounts|0" \
  "trich-dev|0" \
  "trich-serve|0 1" \
  "trich-contexts|0" \
  "trich-build|0"; do
  tool=${spec%%|*}
  allowed=${spec#*|}
  run_check "bin/$tool --help" "$allowed" "$REPO_ROOT/bin/$tool" --help
done

# Wrapper build-freshness paths in a sandbox (fake Go builds a tiny script;
# fake node still first on PATH).
FAKE_GO="$TMP/fake-go"
cat >"$FAKE_GO" <<'GO'
#!/bin/sh
if [ "$1" = "version" ]; then
  echo "go version go1.27.5 fake/linux/amd64"
  exit 0
fi
printf '%s\n' "$*" >> "${FAKE_GO_LOG:?}"
out=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-o" ]; then out=$a; fi
  prev=$a
done
[ -n "$out" ] || exit 91
cat >"$out" <<'INNER'
#!/bin/sh
printf 'rebuilt args=%s\n' "$*"
INNER
chmod +x "$out"
exit 0
GO
chmod +x "$FAKE_GO"

wrapper_sandbox() {
  name=$1
  wrapper_src=$2
  subcmd=$3
  sb="$TMP/wrapper-$name"
  mkdir -p "$sb/bin" "$sb/logic-go/cmd/$subcmd" "$sb/logic-go/.build"
  cp "$wrapper_src" "$sb/bin/$name"
  chmod +x "$sb/bin/$name"
  printf 'module trich\n\ngo 1.27\n' >"$sb/logic-go/go.mod"
  printf 'all:\n' >"$sb/logic-go/Makefile"
  printf 'package main\n' >"$sb/logic-go/cmd/$subcmd/main.go"
  find "$sb/logic-go" -type f -exec touch -d '2020-01-01 00:00:00 UTC' {} +
}
run_wrapper_rebuild() {
  label=$1
  sb=$2
  wrapper=$3
  shift 3
  log="$sb/go-build.log"
  set +e
  out=$(env GO="$FAKE_GO" FAKE_GO_LOG="$log" "$wrapper" "$@" 2>"$sb/stderr")
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || { cat "$sb/stderr" >&2 || true; fail "$label exit $rc"; }
  [ "$out" = "rebuilt args=$*" ] || fail "$label output: $out (want rebuilt args=$*)"
  [ "$(wc -l <"$log" | tr -d ' ')" = "1" ] || fail "$label fake Go build count != 1"
  if [ -e "$NODE_MARKER" ]; then
    fail "$label spawned fake Node: $(cat "$NODE_MARKER")"
  fi
  pass "$label rebuild without Node"
  # Fresh rebuilt binary execs directly without a second build or Node.
  out=$(env GO="$FAKE_GO" FAKE_GO_LOG="$log" "$wrapper" fresh)
  [ "$out" = "rebuilt args=fresh" ] || fail "$label fresh exec output: $out"
  [ "$(wc -l <"$log" | tr -d ' ')" = "1" ] || fail "$label fresh exec rebuilt again"
  if [ -e "$NODE_MARKER" ]; then
    fail "$label fresh exec spawned fake Node: $(cat "$NODE_MARKER")"
  fi
  pass "$label freshness exec without Node"
}

wrapper_sandbox trich "$LAUNCHER" trich
run_wrapper_rebuild "bin/trich wrapper" "$TMP/wrapper-trich" "$TMP/wrapper-trich/bin/trich" alpha "two words"
wrapper_sandbox trich-opencode "$OPENCODE" trich-opencode
run_wrapper_rebuild "bin/trich-opencode wrapper" "$TMP/wrapper-trich-opencode" "$TMP/wrapper-trich-opencode/bin/trich-opencode" --help

if [ -e "$NODE_MARKER" ]; then
  fail "fake node marker recorded: $(cat "$NODE_MARKER")"
fi
pass "fake node marker absent across all daily production paths"
echo "check: ALL PASS"
