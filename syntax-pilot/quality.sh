#!/usr/bin/env bash
# M7-T20 normalization/quality benchmark: regenerate results/quality.{json,txt}.
set -euo pipefail
cd "$(dirname "$0")"
make -s build/syntax-pilot
./quality.py
