#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 281. Options shows every schema-known option: static defaults arrive in
#      profile options and dynamic/default-less schema entries materialize
#      from option_meta (code.mounts.extra, symbols.lsp, symbols.lsp.enabled,
#      top.sort.direction), without duplicating host-derived built-ins.
OA_DIR="$TMP/options-all-known"
OA_RUNTIME="$OA_DIR/runtime"
OA_WORK="$OA_DIR/work"
OA_SOCK="$OA_RUNTIME/context.sock"
OA_TOKEN="$OA_RUNTIME/token"
OA_CFG="$OA_DIR/profile-config.json"
OA_STEPS="$OA_DIR/steps"
OA_SECRET="OPTION_ALL_KNOWN_SECRET_5d21"
mkdir -p "$OA_RUNTIME" "$OA_WORK" "$OA_STEPS"
chmod 700 "$OA_RUNTIME"
printf 'alpha\n' >"$OA_WORK/a.txt"

"$GO_WRAPPER" --service socket --runtime-dir "$OA_RUNTIME" --work "$OA_WORK" \
  --context-id ctx-host-option-all --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  >"$OA_DIR/svc.out" 2>"$OA_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$OA_SOCK" ] && [ "$i" -lt 300 ]; do
  kill -0 "$SVC_PID" 2>/dev/null || { cat "$OA_DIR/svc.err" >&2; exit 1; }
  sleep 0.02; i=$((i + 1))
done
[ -S "$OA_SOCK" ] || { cat "$OA_DIR/svc.err" >&2; exit 1; }
OA_TOKEN_VALUE=$(cat "$OA_TOKEN")

OA_CFG="$OA_CFG" OA_SECRET="$OA_SECRET" OA_ROOT="$ROOT" \
node --input-type=module - <<'NODE'
import Fs from 'node:fs'
const schemaMod = await import(process.env.OA_ROOT + '/bin/trich-option-schema.mjs')
const schema = schemaMod.OPTIONS_SCHEMA
const options = {}
const meta = {}
for (const [ key, spec ] of Object.entries(schema)) {
  if (!spec.dynamic && Object.hasOwn(spec, 'default'))
    options[ key ] = schemaMod.cloneJson(spec.default)
  const entry = {
    type: spec.type,
    source: 'default',
    shadowed: false,
    sensitive: false,
    layers: {},
  }
  if (Object.hasOwn(spec, 'default')) entry.default = schemaMod.cloneJson(spec.default)
  if (spec.dynamic) entry.dynamic = true
  if (spec.enum) entry.enum = spec.enum
  if (spec.items) entry.items = spec.items
  if (spec.min != null) entry.min = spec.min
  if (spec.max != null) entry.max = spec.max
  if (spec.valueType === 'str') entry.value_type = 'str'
  meta[ key ] = entry
}
options['auth.secret'] = process.env.OA_SECRET
meta['auth.secret'] = {
  type: 'str', source: 'profile', shadowed: false, sensitive: true,
  layers: { profile: true },
}
const cfg = {
  schema: 'trich-init/v1',
  profile: 'Main',
  options,
  option_meta: meta,
  commands: [],
  bindings: [],
  places: [],
  roots: [ process.env.OA_WORK || '' ],
  warnings: [],
}
Fs.writeFileSync(process.env.OA_CFG, JSON.stringify(cfg))
NODE
chmod 600 "$OA_CFG"

cat >"$OA_DIR/script.txt" <<'SCRIPT'
open-file a.txt 1 1
command run options
options status
options list
options select code.mounts.extra
key Enter
options select symbols.lsp
key Enter
options set code.mounts.extra [{"path":"/mnt/x","ro":true}]
options select code.mounts.extra
key Enter
options select symbols.lsp
key Enter
key Escape
SCRIPT

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 40 "$BIN" \
  --socket "$OA_SOCK" --token-file "$OA_TOKEN" --role edit \
  --work "$OA_WORK" --profile-config "$OA_CFG" --exit-after-ready \
  --script "$OA_DIR/script.txt" --ppm-step-dir "$OA_STEPS" \
  --ppm "$OA_DIR/run.ppm" --width 800 --height 400 \
  >"$OA_DIR/run.out" 2>"$OA_DIR/run.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: options all known host rc=$rc" >&2
  cat "$OA_DIR/run.out" "$OA_DIR/run.err" >&2 || true
  exit 1
}
grep -q '^stage ready ' "$OA_DIR/run.err" || {
  echo "test: options all known missing ready stage" >&2
  cat "$OA_DIR/run.err" >&2 || true
  exit 1
}

OA_DIR="$OA_DIR" OA_SECRET="$OA_SECRET" OA_ROOT="$ROOT" \
node --input-type=module - <<'NODE'
import Fs from 'node:fs'
import Path from 'node:path'
const schemaMod = await import(process.env.OA_ROOT + '/bin/trich-option-schema.mjs')
const schema = schemaMod.OPTIONS_SCHEMA
const dir = process.env.OA_DIR
const lines = Fs.readFileSync(Path.join(dir, 'run.out'), 'utf8').split('\n')
function fail(m) { console.error('test: options all known ' + m); process.exit(1) }
const items = lines
  .filter(l => l.startsWith('info options_item '))
  .map(l => {
    const name = /name="([^"]*)"/.exec(l)
    const type = /type=([^ ]*)/.exec(l)
    const source = /selected_scope=([^ ]*)/.exec(l)
    const scope = /target=([^ ]*)/.exec(l)
    return {
      line: l,
      name: name ? name[1] : '',
      type: type ? type[1] : '',
      source: source ? source[1] : '',
      scope: scope ? scope[1] : '',
    }
  })
if (items.length === 0) fail('no options rows logged')
const byName = new Map()
for (const item of items)
  byName.set(item.name, item)
for (const [ key, spec ] of Object.entries(schema)) {
  const row = byName.get(key)
  if (!row) fail('missing schema option row ' + key)
  if (row.type !== spec.type) fail('wrong type for ' + key + ': ' + row.type)
  if (![ 'default', 'profile', 'global', 'global_init', 'init' ].includes(row.source))
    fail('bad source for ' + key + ': ' + row.source)
}
for (const key of [ 'code.mounts.extra', 'symbols.lsp', 'symbols.lsp.enabled',
                    'top.sort.direction' ]) {
  const row = byName.get(key)
  if (!row) fail('missing meta-only row ' + key)
  if (row.source !== 'default') fail('meta-only row source not default: ' + key)
  if (row.scope !== 'profile') fail('meta-only row target not profile: ' + key)
}
if (!byName.has('core.search.files.recurse')) fail('missing host builtin row')
if (byName.get('core.search.files.recurse').type !== 'bool')
  fail('host builtin row wrong type')
if (!lines.some(l => /^info options_list active=1 count=\d+ selection=\d+ scroll=\d+ pending=\d+ truncated=0 /.test(l)))
  fail('options list not truncated=0')
if (!lines.some(l => /^info options_detail ok=1 action=toggle_detail name="code\.mounts\.extra" type=array expanded=1 /.test(l)))
  fail('code.mounts.extra did not expand')
if (!lines.some(l => /^info options_detail ok=1 action=toggle_detail name="symbols\.lsp" type=struct expanded=1 /.test(l)))
  fail('symbols.lsp did not expand')
if (!lines.some(l => /^info options_set ok=1 action=set name="code\.mounts\.extra" type=array scope=profile /.test(l)))
  fail('meta-only code.mounts.extra not settable')
if (lines.join('\n').includes(process.env.OA_SECRET))
  fail('option secret leaked to logs')
console.log('test: PASS options all known rows=' + items.length)
NODE
