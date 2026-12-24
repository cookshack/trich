#!/usr/bin/env bash
# M7-T25 Solarized token palette proposal check (pilot; no host integration).
set -euo pipefail
cd "$(dirname "$0")"

TMP=build/palette-check
rm -rf "$TMP"
mkdir -p "$TMP"

python3 palette/palette.py --out results/palette.txt
test -s results/palette.txt
grep -q '^Summary: PASS$' results/palette.txt

# Negative control: a below-threshold color must be rejected.
python3 - <<'PY'
import json
import subprocess
from pathlib import Path

data = json.loads(Path('palette/solarized_tokens.json').read_text())
data['themes']['dark']['keyword']['color'] = '#303030'
bad = Path('build/palette-check/bad_palette.json')
bad.write_text(json.dumps(data))
out = Path('build/palette-check/bad_palette.txt')
p = subprocess.run(['python3', 'palette/palette.py', '--data', str(bad),
                    '--out', str(out), '--quiet'], capture_output=True, text=True)
assert p.returncode != 0, 'low-contrast palette was accepted'
assert 'below threshold' in p.stderr, p.stderr
assert not out.exists(), 'failed palette wrote output'
PY

echo 'palette_check: PASS'
