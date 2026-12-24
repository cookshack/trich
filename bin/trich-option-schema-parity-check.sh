#!/usr/bin/env bash
set -eu

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
LOGIC_GO=$(cd -- "$HERE/../logic-go" && pwd)
FIXTURES="$LOGIC_GO/fixtures"
SCHEMA_MOD="$HERE/trich-option-schema.mjs"
GO=${GO:-/home/matt/tools/m2/go/bin/go}
if [ ! -x "$GO" ]; then
  GO=$(command -v go || true)
fi
[ -n "$GO" ] || { echo "check: FAIL go toolchain not found" >&2; exit 1; }

node --check "$SCHEMA_MOD"
bash -n "$0"
pass() {
  echo "check: PASS $*"
}

SCHEMA_MOD="$SCHEMA_MOD" FIXTURES="$FIXTURES" node --input-type=module <<'NODE'
import Fs from 'node:fs'
import Assert from 'node:assert/strict'
import { pathToFileURL } from 'node:url'
const mod = await import(pathToFileURL(process.env.SCHEMA_MOD).href)
const manifest = JSON.parse(Fs.readFileSync(process.env.FIXTURES + '/option_schema_manifest.json', 'utf8'))
Assert.equal(manifest.version, mod.OPTION_SCHEMA_VERSION)
Assert.deepEqual(mod.OPTIONS_SCHEMA, manifest.options, 'OPTIONS_SCHEMA drift vs shared manifest')
const parity = JSON.parse(Fs.readFileSync(process.env.FIXTURES + '/option_schema_parity.json', 'utf8'))
Assert.equal(parity.version, mod.OPTION_SCHEMA_VERSION)
for (const c of parity.merge_cases) {
  const res = mod.mergeOptionLayers({ global: c.global, profile: c.profile, init: c.init })
  Assert.deepEqual({
    options: res.options,
    option_meta: res.option_meta,
    layers: res.layers,
    warnings: res.warnings
  }, c.expected, 'merge parity failed for ' + c.name)
}
Assert.ok(Array.isArray(parity.global_init_merge_cases), 'global_init merge cases missing')
Assert.ok(parity.global_init_merge_cases.length > 0, 'global_init merge cases empty')
for (const c of parity.global_init_merge_cases) {
  const res = mod.mergeOptionLayersWithGlobalInit({
    global: c.global,
    global_init: c.global_init,
    profile: c.profile,
    init: c.init
  })
  Assert.deepEqual({
    options: res.options,
    option_meta: res.option_meta,
    layers: res.layers,
    warnings: res.warnings
  }, c.expected, 'global_init merge parity failed for ' + c.name)
}
for (const c of parity.sanitize_cases) {
  Assert.deepEqual(mod.sanitizeOptionMeta(c.raw, c.options), c.expected, 'sanitize parity failed')
}
NODE
pass "Node option schema manifest/merge/sanitize fixture parity"

(
  cd "$LOGIC_GO"
  GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=0 "$GO" test -count=1 -run 'TestOptionSchema|TestValidateOptionValue' .
)
pass "Go stdlib option schema manifest/merge/sanitize parity (CGO_ENABLED=0 GOPROXY=off)"
echo "check: PASS option-schema parity"
