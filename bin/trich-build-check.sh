#!/usr/bin/env bash
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
BIN="$HERE/trich-build"
MOD="$HERE/trich-build.mjs"
REPO_ROOT=$(cd -- "$HERE/.." && pwd)
REAL_SERVICE_BIN="$REPO_ROOT/logic-go/.build/trich-service"
REAL_HOST_BIN="$REPO_ROOT/host-wayland/trich-host"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP="$BASE_TMP/trich-build-check.$$"
LAST_OUT="$TMP/last.out"
LAST_ERR="$TMP/last.err"

cleanup() {
  chmod -R u+rwx "$TMP" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

mkdir -p "$TMP"

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

expect_exit() {
  want=$1
  label=$2
  shift 2
  set +e
  "$@" >"$LAST_OUT" 2>"$LAST_ERR"
  got=$?
  set -e
  if [ "$got" != "$want" ]; then
    echo "--- stdout" >&2
    cat "$LAST_OUT" >&2 || true
    echo "--- stderr" >&2
    cat "$LAST_ERR" >&2 || true
    fail "$label (expected exit $want, got $got)"
  fi
}

expect_ok() {
  label=$1
  shift
  expect_exit 0 "$label" "$@"
}

assert_eq() {
  label=$1
  got=$2
  want=$3
  if [ "$got" != "$want" ]; then
    fail "$label (got [$got], want [$want])"
  fi
}

assert_contains() {
  label=$1
  file=$2
  needle=$3
  if ! grep -Fq -- "$needle" "$file"; then
    fail "$label"
  fi
}

assert_not_contains() {
  label=$1
  file=$2
  needle=$3
  if grep -Fq -- "$needle" "$file"; then
    fail "$label"
  fi
}

NODE=$(command -v node)
[ -n "$NODE" ] || fail "node not found"

node --check "$MOD"
sh -n "$BIN"
if grep -Eq 'exec[[:space:]]+node|node[[:space:]].*trich-build\.mjs' "$BIN"; then
  fail "trich-build wrapper still invokes node"
fi
bash -n "$BIN" "$0"
pass "syntax"

expect_ok "help --help" "$BIN" --help
assert_contains "help usage text" "$LAST_OUT" 'usage: trich-build'
assert_contains "help lists --service" "$LAST_OUT" '--service'
assert_contains "help lists --host" "$LAST_OUT" '--host'
assert_contains "help lists --check" "$LAST_OUT" '--check'
assert_contains "help lists --json" "$LAST_OUT" '--json'
assert_contains "help lists --quiet" "$LAST_OUT" '--quiet'
assert_contains "help names JSON schema" "$LAST_OUT" 'trich-build/v1'
assert_contains "help names exit codes" "$LAST_OUT" 'Exit codes'
expect_ok "help ignores other args" "$BIN" --bogus --help
expect_exit 2 "unknown option exits 2" "$BIN" --no-such-option
expect_exit 2 "unexpected argument exits 2" "$BIN" something
pass "help and argument validation"

# Wrapper must exec the Go binary without spawning Node or the reference mjs.
[ -x "$REPO_ROOT/logic-go/.build/trich-build" ] || fail "trich-build wrapper did not build/exec Go binary"
FAKE_NODE_DIR="$TMP/build-fake-node-bin"
NODE_MARKER="$TMP/build-node-was-spawned"
mkdir -p "$FAKE_NODE_DIR"
cat > "$FAKE_NODE_DIR/node" <<'EOF'
#!/bin/sh
printf 'spawned\n' >> "$NODE_MARKER"
exit 99
EOF
chmod +x "$FAKE_NODE_DIR/node"
expect_ok "help --help without node" env PATH="$FAKE_NODE_DIR:$PATH" NODE_MARKER="$NODE_MARKER" "$BIN" --help
[ ! -e "$NODE_MARKER" ] || fail "trich-build wrapper spawned Node"
pass "Go CLI wrapper execs .build/trich-build without Node"

seed_host_tree() {
  root=$1
  mkdir -p \
    "$root/host-wayland" \
    "$root/slice" \
    "$root/syntax/engine" \
    "$root/syntax/build" \
    "$root/syntax/queries" \
    "$root/syntax/vendor/tree-sitter/src" \
    "$root/syntax/vendor/tree-sitter-go/src" \
    "$root/syntax/vendor/tree-sitter-go/queries" \
    "$root/syntax/vendor/tree-sitter-xml/xml/src" \
    "$root/syntax/vendor/tree-sitter-xml/queries/xml" \
    "$root/protocols/stable/xdg-shell" \
    "$root/protocols/stable/viewporter"
  cat >"$root/host-wayland/Makefile" <<'EOF'
CC ?= cc
BUILD_DIR := build
CORE_DIR := ../slice
CORE_HEADERS := $(CORE_DIR)/trich_slice.h $(CORE_DIR)/sexpr.h \
	$(CORE_DIR)/scenario.h
CORE_OBJS := $(BUILD_DIR)/trich_slice.o $(BUILD_DIR)/sexpr.o \
	$(BUILD_DIR)/scenario.o
SYNTAX_DIR := ../syntax
SYNTAX_LIB := $(SYNTAX_DIR)/build/libtrich_syntax.a
SYNTAX_HEADERS := $(SYNTAX_DIR)/host_bridge.h $(SYNTAX_DIR)/engine/trich_syntax.h
WAYLAND_PROTOCOLS_DIR ?= /usr/share/wayland-protocols
XDG_SHELL_XML := $(WAYLAND_PROTOCOLS_DIR)/stable/xdg-shell/xdg-shell.xml
VIEWPORTER_XML := $(WAYLAND_PROTOCOLS_DIR)/stable/viewporter/viewporter.xml
BIN := trich-host
HOST_SOURCES := wayland-host.c host_platform.c host_render.c host_cache.c host_input.c \
	host_input_queue.c host_prompts.c host_special_views.c host_commands.c \
	host_clipboard.c host_latency.c host_assist.c
HOST_HEADERS := host_internal.h host_latency.h service-client.h
CLIENT_SOURCE := service-client.c
SYNTAX_DEPS := $(SYNTAX_DIR)/Makefile \
	$(SYNTAX_DIR)/host_bridge.c $(SYNTAX_DIR)/host_bridge.h \
	$(SYNTAX_DIR)/engine/trich_syntax.c $(SYNTAX_DIR)/engine/trich_syntax.h \
	$(SYNTAX_DIR)/engine/trich_syntax_internal.h \
	$(SYNTAX_DIR)/gen_queries.py \
	$(wildcard $(SYNTAX_DIR)/queries/*.scm) \
	$(wildcard $(SYNTAX_DIR)/vendor/*/queries/highlights.scm) \
	$(SYNTAX_DIR)/vendor/tree-sitter-xml/queries/xml/highlights.scm \
	$(SYNTAX_DIR)/vendor/tree-sitter/src/lib.c \
	$(wildcard $(SYNTAX_DIR)/vendor/tree-sitter-*/src/parser.c) \
	$(wildcard $(SYNTAX_DIR)/vendor/tree-sitter-*/src/scanner.c) \
	$(SYNTAX_DIR)/vendor/tree-sitter-xml/xml/src/parser.c \
	$(SYNTAX_DIR)/vendor/tree-sitter-xml/xml/src/scanner.c
all:
	@true
EOF
  for rel in \
    host-wayland/wayland-host.c \
    host-wayland/host_platform.c \
    host-wayland/host_render.c \
    host-wayland/host_cache.c \
    host-wayland/host_input.c \
    host-wayland/host_input_queue.c \
    host-wayland/host_prompts.c \
    host-wayland/host_special_views.c \
    host-wayland/host_commands.c \
    host-wayland/host_clipboard.c \
    host-wayland/host_latency.c \
    host-wayland/host_assist.c \
    host-wayland/host_internal.h \
    host-wayland/host_latency.h \
    host-wayland/service-client.h \
    host-wayland/service-client.c \
    slice/trich_slice.c \
    slice/sexpr.c \
    slice/scenario.c \
    slice/trich_slice.h \
    slice/sexpr.h \
    slice/scenario.h \
    syntax/Makefile \
    syntax/host_bridge.c \
    syntax/host_bridge.h \
    syntax/engine/trich_syntax.c \
    syntax/engine/trich_syntax.h \
    syntax/engine/trich_syntax_internal.h \
    syntax/gen_queries.py \
    syntax/queries/foo.scm \
    syntax/vendor/tree-sitter/src/lib.c \
    syntax/vendor/tree-sitter-go/queries/highlights.scm \
    syntax/vendor/tree-sitter-go/src/parser.c \
    syntax/vendor/tree-sitter-go/src/scanner.c \
    syntax/vendor/tree-sitter-xml/queries/xml/highlights.scm \
    syntax/vendor/tree-sitter-xml/xml/src/parser.c \
    syntax/vendor/tree-sitter-xml/xml/src/scanner.c
  do
    printf '/* fake */\n' >"$root/$rel"
  done
  printf '<protocol name="xdg_shell"/>\n' >"$root/protocols/stable/xdg-shell/xdg-shell.xml"
  printf '<protocol name="viewporter"/>\n' >"$root/protocols/stable/viewporter/viewporter.xml"
  printf 'fake archive\n' >"$root/syntax/build/libtrich_syntax.a"
}

seed_service_tree() {
  root=$1
  mkdir -p "$root/logic-go/.build"
  printf 'module trich-slice\n\ngo 1.23\n' >"$root/logic-go/go.mod"
  printf 'module fake\n' >"$root/logic-go/go.sum"
  printf 'all:\n\t@true\n' >"$root/logic-go/Makefile"
  printf 'package main\n' >"$root/logic-go/core.go"
  printf 'package main\n' >"$root/logic-go/core_test.go"
  mkdir -p "$root/logic-go/internal/opencodehttp"
  printf 'package opencodehttp\n' >"$root/logic-go/internal/opencodehttp/opencode_http.go"
}

# Isolated fake root for missing/stale/read-only/tooling failure tests.
FAKE="$TMP/fakeroot"
seed_host_tree "$FAKE"
seed_service_tree "$FAKE"

cli_fake() {
  env TRICH_BUILD_ROOT="$FAKE" WAYLAND_PROTOCOLS_DIR="$FAKE/protocols" "$BIN" "$@"
}

expect_exit 1 "fake missing check exits 1" cli_fake --check
assert_contains "missing reports service missing" "$LAST_OUT" 'service: missing'
assert_contains "missing reports host missing" "$LAST_OUT" 'host: missing'
assert_contains "missing reports exists=0" "$LAST_OUT" 'exists=0'
assert_contains "missing reports executable=0" "$LAST_OUT" 'executable=0'
[ ! -e "$FAKE/logic-go/.build/trich-service" ] || fail "check created service binary"
[ ! -e "$FAKE/host-wayland/trich-host" ] || fail "check created host binary"
[ ! -d "$FAKE/host-wayland/build" ] || fail "check created host build dir"

expect_exit 1 "fake missing json exits 1" cli_fake --check --json
cp "$LAST_OUT" "$TMP/missing.json"
FAKE_ROOT="$FAKE" JSON_FILE="$TMP/missing.json" "$NODE" -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.JSON_FILE, "utf8"))
const keys = Object.keys(data).sort().join(",")
if (keys !== "host,mode,ok,schema,service") process.exit(1)
if (data.schema !== "trich-build/v1" || data.mode !== "check" || data.ok !== false) process.exit(1)
const tkeys = "binary_mtime,build_key,executable,exists,fresh,newest_source,path,stale,why"
for (const k of [ "service", "host" ]) {
  const t = data[k]
  if (Object.keys(t).sort().join(",") !== tkeys) process.exit(1)
  if (t.exists !== false || t.executable !== false || t.fresh !== false || t.stale !== false) process.exit(1)
  if (t.binary_mtime !== null || t.build_key !== null) process.exit(1)
  if (typeof t.why !== "string" || !t.why.startsWith("missing:")) process.exit(1)
  if (typeof t.newest_source !== "string") process.exit(1)
  if (!t.path.startsWith(process.env.FAKE_ROOT)) process.exit(1)
}
' || fail "missing json schema/fields"
expect_exit 1 "missing json deterministic rerun" cli_fake --check --json
cmp -s "$TMP/missing.json" "$LAST_OUT" || fail "missing json not deterministic"

expect_exit 1 "service-only check reports only service" cli_fake --check --service --json
JSON_FILE="$LAST_OUT" "$NODE" -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.JSON_FILE, "utf8"))
if (data.host !== null || data.service === null) process.exit(1)
if (data.service.fresh !== false || data.ok !== false) process.exit(1)
' || fail "service-only json selection"

expect_exit 1 "quiet missing check exits 1 silently" cli_fake --check --quiet
assert_eq "quiet missing stdout empty" "$(cat "$LAST_OUT")" ""
assert_eq "quiet missing stderr empty" "$(cat "$LAST_ERR")" ""
pass "missing binaries and stable JSON schema"

# Stale binaries with newer sources (fake scripts stand in for binaries).
cat >"$FAKE/logic-go/.build/trich-service" <<'EOF'
#!/bin/sh
echo 'trich-service build_key=v1-fakekey protocol=1 warm_pool_protocol=1'
EOF
chmod +x "$FAKE/logic-go/.build/trich-service"
printf '#!/bin/sh\nexit 0\n' >"$FAKE/host-wayland/trich-host"
chmod +x "$FAKE/host-wayland/trich-host"
touch -d '2020-01-01 00:00:00 UTC' \
  "$FAKE/logic-go/.build/trich-service" "$FAKE/host-wayland/trich-host"
touch -d '2030-01-01 00:00:00 UTC' "$FAKE/logic-go/core.go"
touch -d '2030-01-01 00:00:00 UTC' "$FAKE/host-wayland/wayland-host.c"

expect_exit 1 "fake stale check exits 1" cli_fake --check
assert_contains "stale reports service stale" "$LAST_OUT" 'service: stale'
assert_contains "stale reports host stale" "$LAST_OUT" 'host: stale'
assert_contains "stale reports newest service source" "$LAST_OUT" "newest_source=$FAKE/logic-go/core.go"
assert_contains "stale reports newest host source" "$LAST_OUT" "newest_source=$FAKE/host-wayland/wayland-host.c"
assert_contains "service build_key from --version" "$LAST_OUT" 'build_key=v1-fakekey'

SHA_BEFORE=$(sha256sum \
  "$FAKE/logic-go/.build/trich-service" "$FAKE/host-wayland/trich-host" \
  "$FAKE/logic-go/core.go" "$FAKE/host-wayland/wayland-host.c")
MTIME_BEFORE=$(stat -c '%n %Y' \
  "$FAKE/logic-go/.build/trich-service" "$FAKE/host-wayland/trich-host" \
  "$FAKE/logic-go/core.go" "$FAKE/host-wayland/wayland-host.c")
printf 'auth-sentinel-do-not-print\n' >"$FAKE/service-token"
expect_exit 1 "fake stale json exits 1" cli_fake --check --json
SHA_AFTER=$(sha256sum \
  "$FAKE/logic-go/.build/trich-service" "$FAKE/host-wayland/trich-host" \
  "$FAKE/logic-go/core.go" "$FAKE/host-wayland/wayland-host.c")
MTIME_AFTER=$(stat -c '%n %Y' \
  "$FAKE/logic-go/.build/trich-service" "$FAKE/host-wayland/trich-host" \
  "$FAKE/logic-go/core.go" "$FAKE/host-wayland/wayland-host.c")
assert_eq "check leaves files byte-identical" "$SHA_AFTER" "$SHA_BEFORE"
assert_eq "check leaves mtimes unchanged" "$MTIME_AFTER" "$MTIME_BEFORE"
assert_not_contains "check does not leak auth sentinel stdout" "$LAST_OUT" 'auth-sentinel-do-not-print'
assert_not_contains "check does not leak auth sentinel stderr" "$LAST_ERR" 'auth-sentinel-do-not-print'
JSON_FILE="$LAST_OUT" "$NODE" -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.JSON_FILE, "utf8"))
const s = data.service
if (data.ok !== false || s.fresh !== false || s.stale !== true) process.exit(1)
if (s.exists !== true || s.executable !== true || s.build_key !== "v1-fakekey") process.exit(1)
if (!s.why.includes("core.go") || !s.newest_source.endsWith("/logic-go/core.go")) process.exit(1)
const h = data.host
if (h.fresh !== false || h.stale !== true || h.build_key !== null) process.exit(1)
if (!h.why.includes("wayland-host.c")) process.exit(1)
' || fail "stale json semantics"
rm -f "$FAKE/logic-go/core.go"
touch -d '2020-01-01 00:00:00 UTC' "$FAKE/logic-go/internal/opencodehttp/opencode_http.go"
touch -d '2031-01-01 00:00:00 UTC' "$FAKE/logic-go/internal/opencodehttp/opencode_http.go"
expect_exit 1 "subpackage stale check exits 1" cli_fake --check --service --json
assert_contains "subpackage stale names nested source" "$LAST_OUT" "$FAKE/logic-go/internal/opencodehttp/opencode_http.go"
printf 'package main\n' >"$FAKE/logic-go/core.go"
touch -d '2020-01-01 00:00:00 UTC' "$FAKE/logic-go/core.go" "$FAKE/logic-go/internal/opencodehttp/opencode_http.go"
pass "stale detection, build_key, read-only check, no auth leak"

# Host/service freshness derived from Makefile inputs in an isolated sandbox.
SANDBOX="$TMP/sandbox"
seed_host_tree "$SANDBOX"
seed_service_tree "$SANDBOX"
cat >"$SANDBOX/logic-go/.build/trich-service" <<'EOF'
#!/bin/sh
echo 'trich-service build_key=v1-sandbox protocol=1 warm_pool_protocol=1'
EOF
chmod +x "$SANDBOX/logic-go/.build/trich-service"
printf '#!/bin/sh\nexit 0\n' >"$SANDBOX/host-wayland/trich-host"
chmod +x "$SANDBOX/host-wayland/trich-host"

BASE_TS='2020-01-01 00:00:00 UTC'
ARCHIVE_TS='2021-01-01 00:00:00 UTC'
BIN_TS='2022-01-01 00:00:00 UTC'
NEW_TS='2030-01-01 00:00:00 UTC'

find "$SANDBOX/logic-go" "$SANDBOX/host-wayland" "$SANDBOX/slice" "$SANDBOX/syntax" "$SANDBOX/protocols" \
  -type f ! -path '*/logic-go/.build/*' ! -name trich-host -exec touch -d "$BASE_TS" {} +
touch -d "$ARCHIVE_TS" "$SANDBOX/syntax/build/libtrich_syntax.a"
touch -d "$BIN_TS" "$SANDBOX/logic-go/.build/trich-service" "$SANDBOX/host-wayland/trich-host"

cli_sandbox() {
  env TRICH_BUILD_ROOT="$SANDBOX" WAYLAND_PROTOCOLS_DIR="$SANDBOX/protocols" "$BIN" "$@"
}

restore_sandbox_file() {
  case "$1" in
    */syntax/build/libtrich_syntax.a) touch -d "$ARCHIVE_TS" "$1" ;;
    *) touch -d "$BASE_TS" "$1" ;;
  esac
}

SANDBOX_SNAP_BEFORE=$(
  find "$SANDBOX" -type f -print0 | sort -z | xargs -0 sha256sum
  find "$SANDBOX" -type f -printf '%p %T@\n' | sort
)
expect_ok "sandbox up-to-date all check" cli_sandbox --check
assert_contains "sandbox up-to-date service fresh" "$LAST_OUT" 'service: fresh'
assert_contains "sandbox up-to-date host fresh" "$LAST_OUT" 'host: fresh'
assert_contains "sandbox up-to-date service build_key" "$LAST_OUT" 'build_key=v1-sandbox'
expect_ok "sandbox up-to-date json check" cli_sandbox --check --json
JSON_FILE="$LAST_OUT" "$NODE" -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.JSON_FILE, "utf8"))
if (data.schema !== "trich-build/v1" || data.mode !== "check" || data.ok !== true) process.exit(1)
if (data.service === null || data.host === null) process.exit(1)
if (data.service.fresh !== true || data.service.stale !== false) process.exit(1)
if (data.host.fresh !== true || data.host.stale !== false) process.exit(1)
if (data.service.build_key !== "v1-sandbox") process.exit(1)
' || fail "sandbox fresh json semantics"
SANDBOX_SNAP_AFTER=$(
  find "$SANDBOX" -type f -print0 | sort -z | xargs -0 sha256sum
  find "$SANDBOX" -type f -printf '%p %T@\n' | sort
)
assert_eq "sandbox up-to-date check leaves files/mtimes unchanged" "$SANDBOX_SNAP_AFTER" "$SANDBOX_SNAP_BEFORE"

check_host_category() {
  label=$1
  target=$2
  touch -d "$NEW_TS" "$target"
  expect_exit 1 "sandbox host stale $label" cli_sandbox --check --host
  assert_contains "sandbox host stale status $label" "$LAST_OUT" 'host: stale'
  assert_contains "sandbox host stale newest $label" "$LAST_OUT" "newest_source=$target"
  assert_contains "sandbox host stale why $label" "$LAST_OUT" "source newer than binary: $target"
  restore_sandbox_file "$target"
  expect_ok "sandbox host fresh restored $label" cli_sandbox --check --host
  assert_contains "sandbox host fresh after restore $label" "$LAST_OUT" 'host: fresh'
}

check_host_category "wayland-host.c" "$SANDBOX/host-wayland/wayland-host.c"
check_host_category "split host .c" "$SANDBOX/host-wayland/host_render.c"
check_host_category "split host .h" "$SANDBOX/host-wayland/host_latency.h"
check_host_category "service-client.c" "$SANDBOX/host-wayland/service-client.c"
check_host_category "service-client.h" "$SANDBOX/host-wayland/service-client.h"
check_host_category "core source" "$SANDBOX/slice/sexpr.c"
check_host_category "core header" "$SANDBOX/slice/scenario.h"
check_host_category "syntax header" "$SANDBOX/syntax/host_bridge.h"
check_host_category "syntax dep" "$SANDBOX/syntax/host_bridge.c"
check_host_category "syntax wildcard dep" "$SANDBOX/syntax/queries/foo.scm"
check_host_category "syntax archive" "$SANDBOX/syntax/build/libtrich_syntax.a"
check_host_category "protocol XML xdg-shell" "$SANDBOX/protocols/stable/xdg-shell/xdg-shell.xml"
check_host_category "protocol XML viewporter" "$SANDBOX/protocols/stable/viewporter/viewporter.xml"
check_host_category "host Makefile" "$SANDBOX/host-wayland/Makefile"

touch -d "$BASE_TS" "$SANDBOX/syntax/build/libtrich_syntax.a"
touch -d "$ARCHIVE_TS" "$SANDBOX/syntax/host_bridge.c"
expect_exit 1 "sandbox syntax dep newer than archive" cli_sandbox --check --host
assert_contains "sandbox syntax dep/archive stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox syntax dep/archive names dep" "$LAST_OUT" \
  "syntax source newer than syntax archive: $SANDBOX/syntax/host_bridge.c"
restore_sandbox_file "$SANDBOX/syntax/host_bridge.c"
restore_sandbox_file "$SANDBOX/syntax/build/libtrich_syntax.a"
expect_ok "sandbox host fresh after syntax archive restore" cli_sandbox --check --host

mv "$SANDBOX/host-wayland/host_assist.c" "$TMP/host_assist.c.hidden"
expect_exit 1 "sandbox missing host module" cli_sandbox --check --host
assert_contains "sandbox missing host module stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox missing host module names path" "$LAST_OUT" \
  "missing or unreadable build input: $SANDBOX/host-wayland/host_assist.c"
mv "$TMP/host_assist.c.hidden" "$SANDBOX/host-wayland/host_assist.c"
expect_ok "sandbox host fresh after missing module restored" cli_sandbox --check --host

mv "$SANDBOX/syntax/build/libtrich_syntax.a" "$TMP/libtrich_syntax.a.hidden"
expect_exit 1 "sandbox missing syntax archive" cli_sandbox --check --host
assert_contains "sandbox missing syntax archive stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox missing syntax archive names path" "$LAST_OUT" \
  "missing or unreadable build input: $SANDBOX/syntax/build/libtrich_syntax.a"
mv "$TMP/libtrich_syntax.a.hidden" "$SANDBOX/syntax/build/libtrich_syntax.a"
expect_ok "sandbox host fresh after syntax archive restored" cli_sandbox --check --host

mv "$SANDBOX/protocols/stable/viewporter/viewporter.xml" "$TMP/viewporter.xml.hidden"
expect_exit 1 "sandbox missing protocol XML" cli_sandbox --check --host
assert_contains "sandbox missing protocol XML stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox missing protocol XML names path" "$LAST_OUT" \
  "missing or unreadable build input: $SANDBOX/protocols/stable/viewporter/viewporter.xml"
mv "$TMP/viewporter.xml.hidden" "$SANDBOX/protocols/stable/viewporter/viewporter.xml"
expect_ok "sandbox host fresh after protocol XML restored" cli_sandbox --check --host

mv "$SANDBOX/host-wayland/Makefile" "$TMP/host-Makefile.hidden"
expect_exit 1 "sandbox missing host Makefile" cli_sandbox --check --host
assert_contains "sandbox missing host Makefile stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox missing host Makefile names path" "$LAST_OUT" \
  "cannot read host build Makefile $SANDBOX/host-wayland/Makefile"
mv "$TMP/host-Makefile.hidden" "$SANDBOX/host-wayland/Makefile"
expect_ok "sandbox host fresh after Makefile restored" cli_sandbox --check --host

mv "$SANDBOX/syntax/host_bridge.h" "$TMP/host_bridge.h.hidden"
mkdir "$SANDBOX/syntax/host_bridge.h"
expect_exit 1 "sandbox non-regular syntax header" cli_sandbox --check --host
assert_contains "sandbox non-regular syntax header stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox non-regular syntax header names path" "$LAST_OUT" \
  "build input is not a regular file: $SANDBOX/syntax/host_bridge.h"
rmdir "$SANDBOX/syntax/host_bridge.h"
mv "$TMP/host_bridge.h.hidden" "$SANDBOX/syntax/host_bridge.h"
expect_ok "sandbox host fresh after syntax header restored" cli_sandbox --check --host

cp -p "$SANDBOX/host-wayland/Makefile" "$TMP/host-Makefile.good"
sed '/^HOST_HEADERS :=/d' "$TMP/host-Makefile.good" >"$SANDBOX/host-wayland/Makefile"
expect_exit 1 "sandbox Makefile missing variable" cli_sandbox --check --host
assert_contains "sandbox Makefile missing variable stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox Makefile missing variable names Makefile" "$LAST_OUT" \
  "$SANDBOX/host-wayland/Makefile"
assert_contains "sandbox Makefile missing variable names variable" "$LAST_OUT" 'HOST_HEADERS'
{ cat "$TMP/host-Makefile.good"; printf 'A := $(B)\nB := $(A)\nHOST_SOURCES := $(A)\n'; } \
  >"$SANDBOX/host-wayland/Makefile"
expect_exit 1 "sandbox Makefile recursive expansion" cli_sandbox --check --host
assert_contains "sandbox Makefile recursive expansion stale" "$LAST_OUT" 'host: stale'
assert_contains "sandbox Makefile recursive expansion bounded" "$LAST_OUT" 'too deep'
SHELL_MARKER="$TMP/makefile-shell-ran"
{ cat "$TMP/host-Makefile.good"; printf 'HOST_SOURCES := $(shell touch %s)\n' "$SHELL_MARKER"; } \
  >"$SANDBOX/host-wayland/Makefile"
expect_exit 1 "sandbox Makefile shell expression rejected" cli_sandbox --check --host
assert_contains "sandbox Makefile shell expression stale" "$LAST_OUT" 'host: stale'
[ ! -e "$SHELL_MARKER" ] || fail "Makefile shell expression was executed"
cp -p "$TMP/host-Makefile.good" "$SANDBOX/host-wayland/Makefile"
expect_ok "sandbox host fresh after Makefile restored" cli_sandbox --check --host

mv "$SANDBOX/logic-go/go.sum" "$TMP/sandbox-go.sum"
expect_ok "sandbox service fresh without optional go.sum" cli_sandbox --check --service
assert_contains "sandbox service fresh without go.sum status" "$LAST_OUT" 'service: fresh'
mv "$TMP/sandbox-go.sum" "$SANDBOX/logic-go/go.sum"

check_service_category() {
  label=$1
  target=$2
  touch -d "$NEW_TS" "$target"
  expect_exit 1 "sandbox service stale $label" cli_sandbox --check --service
  assert_contains "sandbox service stale status $label" "$LAST_OUT" 'service: stale'
  assert_contains "sandbox service stale newest $label" "$LAST_OUT" "newest_source=$target"
  assert_contains "sandbox service stale why $label" "$LAST_OUT" "source newer than binary: $target"
  assert_contains "sandbox service stale build_key $label" "$LAST_OUT" 'build_key=v1-sandbox'
  restore_sandbox_file "$target"
  expect_ok "sandbox service fresh restored $label" cli_sandbox --check --service
  assert_contains "sandbox service fresh restored status $label" "$LAST_OUT" 'service: fresh'
}

check_service_category "go.sum" "$SANDBOX/logic-go/go.sum"
check_service_category "go.mod" "$SANDBOX/logic-go/go.mod"
check_service_category "service Makefile" "$SANDBOX/logic-go/Makefile"
check_service_category "core.go" "$SANDBOX/logic-go/core.go"
# Test-only Go sources never make the service stale.
touch -d "$NEW_TS" "$SANDBOX/logic-go/core_test.go"
expect_ok "sandbox service fresh with newer test source" cli_sandbox --check --service
assert_contains "sandbox newer test source status" "$LAST_OUT" 'service: fresh'
restore_sandbox_file "$SANDBOX/logic-go/core_test.go"
expect_ok "sandbox service fresh after test source restored" cli_sandbox --check --service

mv "$SANDBOX/logic-go/go.mod" "$TMP/sandbox-go.mod"
expect_exit 1 "sandbox missing service go.mod" cli_sandbox --check --service
assert_contains "sandbox missing service go.mod stale" "$LAST_OUT" 'service: stale'
assert_contains "sandbox missing service go.mod names path" "$LAST_OUT" \
  "missing or unreadable service build input: $SANDBOX/logic-go/go.mod"
mv "$TMP/sandbox-go.mod" "$SANDBOX/logic-go/go.mod"
expect_ok "sandbox service fresh after go.mod restored" cli_sandbox --check --service

mv "$SANDBOX/logic-go/Makefile" "$TMP/sandbox-service-Makefile"
expect_exit 1 "sandbox missing service Makefile" cli_sandbox --check --service
assert_contains "sandbox missing service Makefile stale" "$LAST_OUT" 'service: stale'
assert_contains "sandbox missing service Makefile names path" "$LAST_OUT" \
  "missing or unreadable service build input: $SANDBOX/logic-go/Makefile"
mv "$TMP/sandbox-service-Makefile" "$SANDBOX/logic-go/Makefile"
expect_ok "sandbox service fresh after Makefile restored" cli_sandbox --check --service

MISSING_SERVICE_ROOT="$TMP/missing-service-root"
mkdir -p "$MISSING_SERVICE_ROOT"
expect_exit 1 "sandbox missing service dir" \
  env TRICH_BUILD_ROOT="$MISSING_SERVICE_ROOT" "$BIN" --check --service
assert_contains "sandbox missing service dir reports missing" "$LAST_OUT" 'service: missing'
assert_contains "sandbox missing service dir names path" "$LAST_OUT" \
  "$MISSING_SERVICE_ROOT/logic-go/.build/trich-service"
pass "derived host/service freshness, missing inputs, up-to-date no-op, protocol override"

# Missing toolchain and failed build reporting.
expect_exit 2 "bad GO override exits 2" \
  env TRICH_BUILD_ROOT="$FAKE" GO=/nonexistent/go "$BIN" --service
assert_contains "bad GO names GO and container" "$LAST_ERR" 'GO=/nonexistent/go'
assert_contains "bad GO names dev container" "$LAST_ERR" 'dev container'
assert_eq "bad GO keeps stdout empty" "$(cat "$LAST_OUT")" ""

mkdir -p "$TMP/empty-path"
expect_exit 2 "missing make exits 2" \
  env TRICH_BUILD_ROOT="$FAKE" PATH="$TMP/empty-path" "$NODE" "$MOD" --host
assert_contains "missing make names make and PATH" "$LAST_ERR" 'make'
assert_contains "missing make names PATH" "$LAST_ERR" 'PATH'

mkdir -p "$TMP/only-make"
ln -s "$(command -v make)" "$TMP/only-make/make"
expect_exit 2 "missing cc exits 2" \
  env TRICH_BUILD_ROOT="$FAKE" PATH="$TMP/only-make" "$NODE" "$MOD" --host
assert_contains "missing cc names C compiler" "$LAST_ERR" 'C compiler (cc)'

mkdir -p "$TMP/failbin"
cat >"$TMP/failbin/make" <<'EOF'
#!/bin/sh
echo 'stdout boom'
echo 'token=supersecret' >&2
echo 'fatal compile error' >&2
exit 3
EOF
chmod +x "$TMP/failbin/make"
expect_exit 3 "service build failure propagates exit 3" \
  env TRICH_BUILD_ROOT="$FAKE" PATH="$TMP/failbin:$PATH" "$BIN" --service --quiet
assert_contains "build failure includes stderr tail" "$LAST_ERR" 'fatal compile error'
assert_contains "build failure includes stdout tail" "$LAST_ERR" 'stdout boom'
assert_contains "build failure redacts token" "$LAST_ERR" 'token=[redacted]'
assert_not_contains "build failure hides secret" "$LAST_ERR" 'supersecret'
assert_eq "quiet failure stdout empty" "$(cat "$LAST_OUT")" ""

expect_exit 3 "host build failure propagates exit 3" \
  env TRICH_BUILD_ROOT="$FAKE" PATH="$TMP/failbin:$PATH" "$BIN" --host --quiet
assert_contains "host failure names host build" "$LAST_ERR" 'host build failed'
assert_contains "host failure includes tail" "$LAST_ERR" 'fatal compile error'
assert_not_contains "host failure hides secret" "$LAST_ERR" 'supersecret'
pass "toolchain errors and failure output tail/redaction"

# Real container toolchain and real worktree builds/checks.
REAL_GO=${GO:-/home/matt/tools/m2/go/bin/go}
if [ ! -x "$REAL_GO" ]; then
  REAL_GO=$(command -v go || true)
fi
[ -n "$REAL_GO" ] && [ -x "$REAL_GO" ] || fail "real build tests need a Go toolchain"
command -v make >/dev/null 2>&1 || fail "real build tests need make"
command -v cc >/dev/null 2>&1 || command -v gcc >/dev/null 2>&1 \
  || command -v clang >/dev/null 2>&1 || fail "real build tests need a C compiler"
command -v pkg-config >/dev/null 2>&1 || fail "real build tests need pkg-config"

expect_ok "real service build" env GO="$REAL_GO" "$BIN" --service
assert_contains "real service build prints ok" "$LAST_OUT" 'service: ok'
assert_contains "real service build prints path" "$LAST_OUT" "path=$REAL_SERVICE_BIN"
assert_contains "real service build prints build_key" "$LAST_OUT" 'build_key=v1-'
[ -x "$REAL_SERVICE_BIN" ] || fail "real service binary missing after build"

expect_ok "real host build" env GO="$REAL_GO" "$BIN" --host
assert_contains "real host build prints ok" "$LAST_OUT" 'host: ok'
assert_contains "real host build prints path" "$LAST_OUT" "path=$REAL_HOST_BIN"
[ -x "$REAL_HOST_BIN" ] || fail "real host binary missing after build"

expect_ok "real all build" env GO="$REAL_GO" "$BIN" --all
assert_contains "all build prints service" "$LAST_OUT" 'service: ok'
assert_contains "all build prints host" "$LAST_OUT" 'host: ok'

expect_ok "quiet all build" env GO="$REAL_GO" "$BIN" --all --quiet
assert_eq "quiet build stdout empty" "$(cat "$LAST_OUT")" ""
assert_eq "quiet build stderr empty" "$(cat "$LAST_ERR")" ""

expect_ok "real fresh check" "$BIN" --check
assert_contains "check reports service fresh" "$LAST_OUT" 'service: fresh'
assert_contains "check reports host fresh" "$LAST_OUT" 'host: fresh'
assert_contains "check reports service build_key" "$LAST_OUT" 'build_key=v1-'

expect_ok "real fresh check json" "$BIN" --check --json
cp "$LAST_OUT" "$TMP/fresh.json"
expect_ok "real fresh check json deterministic" "$BIN" --check --json
cmp -s "$TMP/fresh.json" "$LAST_OUT" || fail "fresh json not deterministic"
JSON_FILE="$TMP/fresh.json" "$NODE" -e '
import Fs from "node:fs"
const data = JSON.parse(Fs.readFileSync(process.env.JSON_FILE, "utf8"))
if (data.schema !== "trich-build/v1" || data.mode !== "check" || data.ok !== true) process.exit(1)
if (data.service === null || data.host === null) process.exit(1)
if (data.service.fresh !== true || data.service.stale !== false) process.exit(1)
if (data.host.fresh !== true || data.host.stale !== false) process.exit(1)
if (!/^v1-[0-9a-f]{24}$/.test(data.service.build_key)) process.exit(1)
if (data.host.build_key !== null) process.exit(1)
' || fail "fresh json schema/values"

expect_ok "real quiet fresh check" "$BIN" --check --quiet
assert_eq "quiet check stdout empty" "$(cat "$LAST_OUT")" ""

REAL_SHA_BEFORE=$(sha256sum "$REAL_SERVICE_BIN" "$REAL_HOST_BIN")
REAL_MTIME_BEFORE=$(stat -c '%n %Y' "$REAL_SERVICE_BIN" "$REAL_HOST_BIN")
expect_ok "read-only check after snapshots" "$BIN" --check --json
REAL_SHA_AFTER=$(sha256sum "$REAL_SERVICE_BIN" "$REAL_HOST_BIN")
REAL_MTIME_AFTER=$(stat -c '%n %Y' "$REAL_SERVICE_BIN" "$REAL_HOST_BIN")
assert_eq "real check leaves binaries byte-identical" "$REAL_SHA_AFTER" "$REAL_SHA_BEFORE"
assert_eq "real check leaves binary mtimes unchanged" "$REAL_MTIME_AFTER" "$REAL_MTIME_BEFORE"

# Make the real binaries older than their sources to exercise stale + rebuild.
touch -d '2020-01-01 00:00:00 UTC' "$REAL_SERVICE_BIN"
expect_exit 1 "real stale service check exits 1" "$BIN" --check --service
assert_contains "real check reports service stale" "$LAST_OUT" 'service: stale'
assert_contains "real check still reports service build_key" "$LAST_OUT" 'build_key=v1-'
expect_ok "real stale service rebuild" env GO="$REAL_GO" "$BIN" --service
expect_ok "real service fresh after rebuild" "$BIN" --check --service

touch -d '2020-01-01 00:00:00 UTC' "$REAL_HOST_BIN"
expect_exit 1 "real stale host check exits 1" "$BIN" --check --host
assert_contains "real check reports host stale" "$LAST_OUT" 'host: stale'
expect_ok "real stale host rebuild" env GO="$REAL_GO" "$BIN" --host
expect_ok "real host fresh after rebuild" "$BIN" --check --host

expect_ok "real final all fresh check" "$BIN" --check --all
assert_contains "final service fresh" "$LAST_OUT" 'service: fresh'
assert_contains "final host fresh" "$LAST_OUT" 'host: fresh'
pass "real container builds, stale detection/rebuild, freshness, read-only check"

# Canonical post-merge rebuild: Makefile-only timestamp changes still make
# binaries stale to --check, but plain host make reports up to date because
# the link target does not depend on its Makefile. trich-merge-build must force
# the rebuild and leave both targets fresh.
MERGE="$TMP/merge-root"
seed_host_tree "$MERGE"
seed_service_tree "$MERGE"
mkdir -p "$MERGE/bin"
cp "$HERE/trich-merge-build" "$MERGE/bin/trich-merge-build"
cp "$HERE/trich" "$MERGE/bin/trich"
cp "$BIN" "$MERGE/bin/trich-build"
cp "$MOD" "$MERGE/bin/trich-build.mjs"
cp "$REPO_ROOT/logic-go/.build/trich-build" "$MERGE/logic-go/.build/trich-build"
chmod +x "$MERGE/bin/trich-merge-build" "$MERGE/bin/trich" "$MERGE/bin/trich-build" \
  "$MERGE/logic-go/.build/trich-build"
cat >"$MERGE/logic-go/Makefile" <<'EOF'
OUT_DIR ?= .build
NON_TEST_SRC := $(shell find . -type f -name '*.go' ! -name '*_test.go' | LC_ALL=C sort)
all: build
build: $(OUT_DIR)/trich-service $(OUT_DIR)/trich
$(OUT_DIR)/trich-service: go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	@printf '#!/bin/sh\necho "trich-service build_key=v1-merge-fixture protocol=1 warm_pool_protocol=1"\n' > $@
	@chmod +x $@
$(OUT_DIR)/trich: go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	@printf '#!/bin/sh\necho "trich build_key=v1-merge-fixture protocol=1"\n' > $@
	@chmod +x $@
EOF
cat >>"$MERGE/host-wayland/Makefile" <<'EOF'
$(BIN): $(HOST_SOURCES) $(HOST_HEADERS) $(CLIENT_SOURCE)
	@printf '#!/bin/sh\nexit 0\n' > $@
	@chmod +x $@
EOF
cat >"$MERGE/logic-go/.build/trich-service" <<'EOF'
#!/bin/sh
echo 'trich-service build_key=v1-merge-fixture protocol=1 warm_pool_protocol=1'
EOF
printf '#!/bin/sh\nexit 0\n' >"$MERGE/logic-go/.build/trich"
printf '#!/bin/sh\nexit 0\n' >"$MERGE/host-wayland/trich-host"
chmod +x "$MERGE/logic-go/.build/trich-service" "$MERGE/logic-go/.build/trich" \
  "$MERGE/host-wayland/trich-host"

MERGE_BASE_TS='2019-01-01 00:00:00 UTC'
MERGE_ARCHIVE_TS='2020-01-01 00:00:00 UTC'
MERGE_BIN_TS='2021-01-01 00:00:00 UTC'
MERGE_MAKE_TS='2022-01-01 00:00:00 UTC'
find "$MERGE/logic-go" "$MERGE/host-wayland" "$MERGE/slice" "$MERGE/syntax" "$MERGE/protocols" \
  -type f ! -path "$MERGE/logic-go/.build/*" ! -name trich-host \
  -exec touch -d "$MERGE_BASE_TS" {} +
touch -d "$MERGE_ARCHIVE_TS" "$MERGE/syntax/build/libtrich_syntax.a"
touch -d "$MERGE_BIN_TS" "$MERGE/logic-go/.build/trich-service" \
  "$MERGE/logic-go/.build/trich" "$MERGE/host-wayland/trich-host"
touch -d "$MERGE_MAKE_TS" "$MERGE/logic-go/Makefile" "$MERGE/host-wayland/Makefile"
touch -d '2030-01-01 00:00:00 UTC' "$MERGE/logic-go/.build/trich-build"

cli_merge_check() {
  env TRICH_BUILD_ROOT="$MERGE" WAYLAND_PROTOCOLS_DIR="$MERGE/protocols" \
    "$MERGE/bin/trich-build" "$@"
}

expect_exit 1 "merge fixture stale check exits 1" cli_merge_check --check
assert_contains "merge fixture service stale on Makefile" "$LAST_OUT" 'service: stale'
assert_contains "merge fixture service newest is Makefile" "$LAST_OUT" \
  "newest_source=$MERGE/logic-go/Makefile"
assert_contains "merge fixture host stale on Makefile" "$LAST_OUT" 'host: stale'
assert_contains "merge fixture host newest is Makefile" "$LAST_OUT" \
  "newest_source=$MERGE/host-wayland/Makefile"

MERGE_HOST_BEFORE=$(stat -c '%Y' "$MERGE/host-wayland/trich-host")
expect_ok "merge fixture plain host make reports up to date" \
  make -C "$MERGE/host-wayland" trich-host
assert_contains "merge fixture plain host make is up to date" "$LAST_OUT" \
  "'trich-host' is up to date"
assert_eq "merge fixture plain host make leaves binary mtime" \
  "$(stat -c '%Y' "$MERGE/host-wayland/trich-host")" "$MERGE_HOST_BEFORE"

expect_ok "merge fixture Makefile-only rebuild succeeds" \
  env GO="$REAL_GO" WAYLAND_PROTOCOLS_DIR="$MERGE/protocols" \
    "$MERGE/bin/trich-merge-build"
assert_contains "merge fixture reports canonical binaries fresh" "$LAST_OUT" \
  "canonical binaries fresh ($MERGE)"
MERGE_HOST_AFTER=$(stat -c '%Y' "$MERGE/host-wayland/trich-host")
[ "$MERGE_HOST_AFTER" -gt "$MERGE_HOST_BEFORE" ] \
  || fail "merge fixture host binary mtime was not refreshed"
[ "$MERGE/host-wayland/trich-host" -nt "$MERGE/host-wayland/Makefile" ] \
  || fail "merge fixture host binary is still older than Makefile"
[ "$MERGE/logic-go/.build/trich-service" -nt "$MERGE/logic-go/Makefile" ] \
  || fail "merge fixture service binary is still older than Makefile"

expect_ok "merge fixture fresh check after rebuild" cli_merge_check --check
assert_contains "merge fixture service fresh after rebuild" "$LAST_OUT" 'service: fresh'
assert_contains "merge fixture host fresh after rebuild" "$LAST_OUT" 'host: fresh'

# Published generation: complete trio + manifest + active pointer, and the
# wrapper starts it even with no Go toolchain / newer sources.
GEN_ROOT="$MERGE/.build/trich-generations"
[ -f "$GEN_ROOT/active" ] || fail "merge fixture did not publish active generation"
ACTIVE_ID=$(tr -d '\r\n' <"$GEN_ROOT/active")
for f in trich trich-service trich-host manifest.json; do
  [ -e "$GEN_ROOT/$ACTIVE_ID/$f" ] || fail "active generation missing $f"
done
for f in trich trich-service trich-host; do
  [ -x "$GEN_ROOT/$ACTIVE_ID/$f" ] || fail "active generation $f not executable"
done
assert_contains "generation manifest schema" "$GEN_ROOT/$ACTIVE_ID/manifest.json" '"schema":"trich-generation/v1"'
assert_contains "generation manifest service build key" "$GEN_ROOT/$ACTIVE_ID/manifest.json" '"service_build_key":"v1-merge-fixture"'
expect_ok "merge fixture wrapper starts active generation without Go" \
  env GO=/nonexistent/go "$MERGE/bin/trich"

# A failed staged build must not replace the active complete generation or
# leave a partial staging directory behind.
ACTIVE_SHA_BEFORE=$(sha256sum "$GEN_ROOT/$ACTIVE_ID/trich-service" "$GEN_ROOT/$ACTIVE_ID/trich-host")
cp -p "$MERGE/host-wayland/Makefile" "$TMP/host-makefile.ok"
cat >"$MERGE/host-wayland/Makefile" <<'EOF'
BIN ?= trich-host
$(BIN):
	@echo "staged host build failure" >&2
	@exit 1
EOF
touch "$MERGE/host-wayland/wayland-host.c"
expect_exit 1 "merge fixture failed host build exits 1" \
  env GO="$REAL_GO" WAYLAND_PROTOCOLS_DIR="$MERGE/protocols" \
    "$MERGE/bin/trich-merge-build"
assert_contains "merge fixture failed build reports host failure" "$LAST_ERR" \
  "trich-merge-build: host-wayland build failed"
cp -p "$TMP/host-makefile.ok" "$MERGE/host-wayland/Makefile"
assert_eq "merge fixture failed build leaves active pointer unchanged" \
  "$(tr -d '\r\n' <"$GEN_ROOT/active")" "$ACTIVE_ID"
assert_eq "merge fixture failed build leaves active binaries unchanged" \
  "$(sha256sum "$GEN_ROOT/$ACTIVE_ID/trich-service" "$GEN_ROOT/$ACTIVE_ID/trich-host")" \
  "$ACTIVE_SHA_BEFORE"
for d in "$GEN_ROOT"/.staging-*; do [ -e "$d" ] && fail "merge fixture left staging directory after failure"; done
expect_ok "merge fixture wrapper still starts active generation after failed build" \
  env GO=/nonexistent/go "$MERGE/bin/trich"

# A corrupt/incomplete active generation falls back to the previous complete
# generation (and the wrapper reports which one it started).
cp -a "$GEN_ROOT/$ACTIVE_ID" "$MERGE/.build/trich-generations/gen-prev-fixture"
printf '%s\n' "$ACTIVE_ID" >"$GEN_ROOT/previous"
mkdir -p "$GEN_ROOT/gen-broken-fixture"
printf '#!/bin/sh\nexit 0\n' >"$GEN_ROOT/gen-broken-fixture/trich"
printf '#!/bin/sh\nexit 0\n' >"$GEN_ROOT/gen-broken-fixture/trich-service"
chmod +x "$GEN_ROOT/gen-broken-fixture/trich" "$GEN_ROOT/gen-broken-fixture/trich-service"
printf '%s\n' "gen-broken-fixture" >"$GEN_ROOT/active"
expect_ok "merge fixture wrapper falls back to previous generation" \
  env GO=/nonexistent/go "$MERGE/bin/trich"
assert_contains "merge fixture wrapper fallback warning" "$LAST_ERR" \
  "starting previous complete generation"
pass "merge-build forces Makefile-only rebuilds, publishes generations, and preserves active on failure"

echo "check: PASS all trich-build tests"
