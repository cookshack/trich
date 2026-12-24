#!/bin/bash
# Test-only shim translating legacy --work DIR to process cwd for trich-service.
case "$0" in */*) script_dir=${0%/*} ;; *) script_dir=. ;; esac
dir="${TRICH_TEST_REAL_SERVICE:-$(CDPATH= cd -- "$script_dir/../../logic-go" && pwd)/trich-service}"
args=()
cwd=""
i=1
while [ "$i" -le "$#" ]; do
  a="${!i}"
  if [ "$a" = "--work" ] && [ "$i" -lt "$#" ]; then
    i=$((i + 1)); cwd="${!i}"
  elif [[ "$a" == --work=* ]]; then
    cwd="${a#--work=}"
  else
    args+=("$a")
  fi
  i=$((i + 1))
done
if [ -n "$cwd" ]; then mkdir -p "$cwd" 2>/dev/null || true; cd "$cwd" || exit 1; fi
exec "$dir" "${args[@]}"
