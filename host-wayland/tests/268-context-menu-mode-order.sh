#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 268. Context-menu ordering invariant: items specific to the mode/surface of
# the clicked buffer always lead the menu. Editable code buffers put their
# Run This Line/Code actions before generic parent/bury, clipboard and spell
# entries; Dir keeps Edit/Open in Other Pane/Refresh first. This guards the
# documented mode-first rule in host_commands.c / DECISIONS.md.

D268="$TMP/context-menu-order"
D268_WORK="$D268/work"
D268_RT="$D268/runtime"
D268_SOCK="$D268_RT/context.sock"
D268_TOKEN="$D268_RT/token"
D268_FIX="$D268/empty.events.jsonl"
D268_SECRET="CTX_ORDER_SECRET_268_keep"
mkdir -p "$D268_RT" "$D268_WORK"
chmod 700 "$D268_RT"
printf 'printf ORDER_OK\nalpha two\n' >"$D268_WORK/a.txt"
printf '{"type":"server.connected","data":{}}\n' >"$D268_FIX"

HOME="$D268" TRICH_SECRET_TOKEN="$D268_SECRET" API_KEY="$D268_SECRET" \
  "$GO_WRAPPER" --service socket --runtime-dir "$D268_RT" \
  --work "$D268_WORK" --context-id ctx-context-menu-order --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$D268_FIX" \
  >"$D268/svc.out" 2>"$D268/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D268_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 268 service exited early" >&2
    cat "$D268/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D268_SOCK" ] || {
  echo "test: 268 service socket missing" >&2
  cat "$D268/svc.err" >&2 || true
  exit 1
}

cat >"$D268/script.txt" <<'SCRIPT'
open-file a.txt 1 1
right-click-at 60 60
context-menu status
context-menu cancel
open-dir .
right-click-at 60 60
context-menu status
context-menu cancel
SCRIPT

set +e
HOME="$D268" TRICH_SECRET_TOKEN="$D268_SECRET" API_KEY="$D268_SECRET" \
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 45 "$BIN" \
  --socket "$D268_SOCK" --token-file "$D268_TOKEN" --role edit \
  --work "$D268_WORK" --exit-after-ready --script "$D268/script.txt" \
  --ppm "$D268/final.ppm" --width 800 --height 400 --theme dark \
  --no-syntax >"$D268/out" 2>"$D268/err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: 268 host exited $rc" >&2
  cat "$D268/out" "$D268/err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D268/err" || {
  echo "test: 268 host missing ready stage" >&2
  cat "$D268/err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$D268/out"; then
  echo "test: 268 host rejected a script step" >&2
  grep 'response_ok=0' "$D268/out" >&2 || true
  exit 1
fi

D268_DIR="$D268" node - "$D268/out" <<'NODE'
const fs = require('fs')
const lines = fs.readFileSync(process.argv[2], 'utf8').split('\n')
function fail(m) { console.error('test: 268 ' + m); process.exit(1) }
function parsed(prefix) {
  const out = []
  for (const l of lines) {
    if (!l.startsWith(prefix)) continue
    const o = {}
    for (const m of l.slice(prefix.length).matchAll(/([A-Za-z_][A-Za-z0-9_]*)=("([^"]*)"|[^ ]*)/g))
      o[m[1]] = m[2].startsWith('"') ? m[3] : m[2]
    out.push(o)
  }
  return out
}
function firstOpenItems(wantSurface) {
  const items = []
  let seen = false
  for (const l of lines) {
    if (l.startsWith('info host_context_menu event=open ')) {
      if (seen) break
      if (wantSurface && !l.includes('surface=' + wantSurface + ' ')) continue
      seen = true
      continue
    }
    if (seen && l.startsWith('info host_context_menu_item event=open ')) {
      const o = {}
      for (const m of l.slice('info host_context_menu_item event=open '.length).matchAll(/([A-Za-z_][A-Za-z0-9_]*)=("([^"]*)"|[^ ]*)/g))
        o[m[1]] = m[2].startsWith('"') ? m[3] : m[2]
      items[Number(o.index)] = o
    }
  }
  return items
}
const opens = parsed('info host_context_menu event=open ')
if (opens.length !== 2) fail('open count ' + opens.length)
if (opens[0].surface !== 'editable' || opens[1].surface !== 'dir')
  fail('surfaces mismatch ' + JSON.stringify(opens.map(o => o.surface)))

// Editable: mode-specific run actions lead; generic entries follow.
const ed = firstOpenItems('editable')
const wantEd = [
  [0, 'Run This Line In Shell', 'run this line'],
  [1, 'Run This Line In Other Pane', 'run this line in other pane'],
  [3, '⋀', 'parent'],
  [4, '⟱', 'bury'],
  [6, 'Cut', 'cut'],
  [7, 'Copy', 'copy'],
  [8, 'Paste', 'paste'],
  [10, 'Spell Check Word', 'spell check word at click']
]
for (const [i, name, cmd] of wantEd) {
  if (!ed[i] || ed[i].name !== name || ed[i].cmd !== cmd)
    fail('editable mode-first order mismatch at ' + i + ': ' + JSON.stringify(ed[i]))
}

// Dir: Dir-mode actions lead ahead of generic icons/clipboard/spell.
const dir = firstOpenItems('dir')
const wantDir = [
  [0, 'Edit', 'dir edit'],
  [1, 'Open in Other Pane', 'dir open other pane'],
  [2, 'Refresh', 'dir refresh'],
  [4, '⋀', 'parent'],
  [5, '⟱', 'bury']
]
for (const [i, name, cmd] of wantDir) {
  if (!dir[i] || dir[i].name !== name || dir[i].cmd !== cmd)
    fail('Dir mode-first order mismatch at ' + i + ': ' + JSON.stringify(dir[i]))
}
if (dir[0].kind !== 'item' || dir[4].kind !== 'icon-parent')
  fail('Dir item kinds unexpected: ' + JSON.stringify(dir.slice(0, 6)))

const secret = process.env.D268_SECRET || ''
const all = lines.join('\n')
if (secret && all.includes(secret)) fail('token leaked into host logs')
NODE

echo "test: PASS 268 context-menu mode-specific items lead menu (editable/Dir order invariant)"
