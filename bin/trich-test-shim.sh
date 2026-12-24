#!/bin/bash
# Test-only shim translating legacy --work/--cwd DIR to process cwd for trich.
case "$0" in */*) script_dir=${0%/*} ;; *) script_dir=. ;; esac
dir=$(CDPATH= cd -- "$script_dir" && pwd)
if [ -x "$0.real" ]; then real="$0.real"; else real="${TRICH_TEST_REAL_LAUNCHER:-$dir/trich}"; fi
args=(); cwd=""; i=1
while [ "$i" -le "$#" ]; do
  a="${!i}"
  if { [ "$a" = "--work" ] || [ "$a" = "--cwd" ]; } && [ "$i" -lt "$#" ]; then
    i=$((i + 1)); cwd="${!i}"
  elif [[ "$a" == --work=* || "$a" == --cwd=* ]]; then
    cwd="${a#*=}"
  else args+=("$a"); fi
  i=$((i + 1))
done
if [ -n "$cwd" ]; then mkdir -p "$cwd" 2>/dev/null || true; cd "$cwd" || exit 1; fi
exec "$real" "${args[@]}"
