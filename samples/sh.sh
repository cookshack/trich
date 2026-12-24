#!/usr/bin/env bash
# Concise shell sample for the bundled samples Dir.
set -euo pipefail

name="${1:-Trich}"
count="${2:-3}"
files=()

greet() {
  local who="$1"
  local i
  for ((i = 1; i <= count; i++)); do
    printf 'hello, %s! (%d/%d)\n' "$who" "$i" "$count"
  done
}

for path in samples/*; do
  if [[ -f "$path" ]]; then
    files+=("${path##*/}")
  fi
done

greet "$name"
printf 'samples=%d\n' "${#files[@]}"
if command -v sort >/dev/null 2>&1; then
  printf '%s\n' "${files[@]}" | sort
fi
