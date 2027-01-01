#!/bin/bash
# Test-only shim translating legacy --work DIR to process cwd for the Go
# trich-agent-cli client (replaces agent-shim.mjs; no Node startup).
case "$0" in */*) script_dir=${0%/*} ;; *) script_dir=. ;; esac
root=$(CDPATH="" cd -- "$script_dir/../.." && pwd)
cli="$root/bin/trich-agent-cli"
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
exec "$cli" "${args[@]}"
