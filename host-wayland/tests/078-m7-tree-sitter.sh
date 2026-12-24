#!/bin/sh
# fast: 0 (M7-T18 tree-sitter large-service/10MiB stress via test-syntax-host.sh; skipped only by --fast)
# serial: 1 (CPU/memory-heavy 10MiB tree-sitter + timing gates; run alone under parallel runner jobs)
set -eu

. "$(dirname "$0")/lib.sh"

# M7-T18 tree-sitter host integration (host_bridge + libtrich_syntax.a):
# Go/C/JSON highlighted frames/PPM palette change vs --no-syntax, broken/
# unterminated/random/oversize lexical fallback, large-file window request
# without full parse/blocking first frame, service stale revision/cancel and
# theme recolor without reparse (focused standalone script).
BIN="$BIN" ROOT="$ROOT" GO_WRAPPER="$GO_WRAPPER" AGENT_CLI="$AGENT_CLI" \
  TRICH_TEST_RUNTIME="$RUNTIME" TRICH_TEST_WAYLAND_DISPLAY=wayland-test \
  "$SCRIPT_DIR/test-syntax-host.sh"
