#!/usr/bin/env bash
# M7-T17 deterministic benchmark wrapper (generates fixtures and results/bench.*).
set -euo pipefail
cd "$(dirname "$0")"
make -s build/syntax-pilot
exec python3 bench.py "$@"
