#!/bin/sh
# In-process/direct host harness + native PPM helper self-check (todo 089).
# Links host modules directly (no Weston/trich-host spawn per case) and
# validates pure logic/parser/metrics/escape/PPM-writer helpers; ppm-check is
# checked for exact success/failure behavior used by all feature scripts.
set -eu

cd "$(dirname "$0")/.."
if [ ! -x build/host-unit-tests ] || [ ! -x build/ppm-check ]; then
  make build/host-unit-tests build/ppm-check >/dev/null
fi
./build/host-unit-tests

TMP="${TMPDIR:-/tmp}/trich-wayland-unit.$$"
trap 'rm -rf "$TMP"' EXIT INT TERM
mkdir -p "$TMP"
printf 'P6\n4 4\n255\n' >"$TMP/a.ppm"
i=0
while [ "$i" -lt 16 ]; do
  printf '\036\036\036' >>"$TMP/a.ppm"
  i=$((i + 1))
done
printf '\377\000\000' | dd of="$TMP/a.ppm" bs=1 seek=15 conv=notrunc 2>/dev/null
./build/ppm-check ink "$TMP/a.ppm" 4 4 0 >/dev/null
./build/ppm-check halves "$TMP/a.ppm" 4 4 0 >/dev/null
if ./build/ppm-check ink "$TMP/a.ppm" 4 4 999 >/dev/null 2>&1; then
  echo "test: ppm-check accepted below-min ink" >&2
  exit 1
fi
if ./build/ppm-check ink "$TMP/missing.ppm" 4 4 0 >/dev/null 2>&1; then
  echo "test: ppm-check accepted missing file" >&2
  exit 1
fi
echo "test: PASS host in-process harness and native ppm-check"
