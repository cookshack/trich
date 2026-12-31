#!/bin/sh
# Todo 131: host-only utility buffers — C-h k Describe Key buffer (with Bred
# `s` -> `source`) and ASCII table command/view. Focused E2E coverage.
set -eu

. "$(dirname "$0")/lib.sh"

D="$TMP/utility131"
mkdir -p "$D"
TOKEN="SUPER_SECRET_178_ALPHA"

fail() { echo "test: 131 utility $1" >&2; exit 1; }
has_re() { grep -Eq -- "$2" "$1" || fail "$3 (missing: $2)"; }
has_fixed() { grep -qF -- "$2" "$1" || fail "$3 (missing: $2)"; }
not_re() { if grep -Eq -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }
not_fixed() { if grep -qF -- "$2" "$1"; then fail "$3 (unexpected: $2)"; fi; }

# Start a private real-service fixture. Leaves SVC_PID for stop_service.
start_service() {
  name=$1
  d="$D/$name"
  mkdir -p "$d/runtime" "$d/work/host-wayland" "$d/steps"
  chmod 700 "$d/runtime"
  printf 'alpha TOKEN=%s\n' "$TOKEN" >"$d/work/a.txt"
  if [ "${2:-1}" = 1 ]; then
    printf '/* truthful source fixture for s -> source */\n' \
      >"$d/work/host-wayland/host_commands.c"
  else
    rm -f "$d/work/host-wayland/host_commands.c"
  fi
  : >"$d/opencode.events.jsonl"
  "$GO_WRAPPER" --service socket --runtime-dir "$d/runtime" \
    --work "$d/work" --context-id "ctx-131-$name" --role command \
    --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
    --opencode-fixture "$d/opencode.events.jsonl" \
    >"$d/svc.out" 2>"$d/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$d/runtime/context.sock" ] && [ "$i" -lt 300 ]; do
    kill -0 "$SVC_PID" 2>/dev/null || {
      echo "test: 131 utility service $name exited early" >&2
      cat "$d/svc.err" >&2 || true
      exit 1
    }
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$d/runtime/context.sock" ] || {
    echo "test: 131 utility service $name socket missing" >&2
    cat "$d/svc.err" >&2 || true
    exit 1
  }
}

stop_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

# run_service name script width height theme [extra host args...]
run_service() {
  name=$1; script=$2; width=$3; height=$4; theme=$5
  shift 5
  d="$D/$name"
  start_service "$name" "${RUN_SOURCE_FIXTURE:-1}"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 55 "$BIN" --socket "$d/runtime/context.sock" \
    --token-file "$d/runtime/token" --role edit \
    --exit-after-ready --script "$script" \
    --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width "$width" --height "$height" --theme "$theme" "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  stop_service
  if [ "$rc" -ne 0 ]; then
    echo "test: 131 utility host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" "$d/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 131 utility host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

# run_core name script width height theme [extra host args...]
run_core() {
  name=$1; script=$2; width=$3; height=$4; theme=$5
  shift 5
  d="$D/$name"
  mkdir -p "$d"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY="${WL_DISPLAY:-wayland-test}" \
    timeout 55 "$BIN" --exit-after-ready --text "core 131 utility" \
    --script "$script" --ppm-step-dir "$d/steps" --ppm "$d/final.ppm" \
    --width "$width" --height "$height" --theme "$theme" "$@" \
    >"$d/host.out" 2>"$d/host.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: 131 utility core host $name exited $rc" >&2
    cat "$d/host.out" "$d/host.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$d/host.err" || {
    echo "test: 131 utility core host $name missing ready stage" >&2
    cat "$d/host.err" >&2 || true
    exit 1
  }
}

check_ppm_dims() {
  node - "$1" "$2" "$3" <<'NODE'
const Fs = require('fs')
const b = Fs.readFileSync(process.argv[2])
let i = 0
const tok = []
while (tok.length < 4) {
  while (i < b.length && /\s/.test(String.fromCharCode(b[i]))) i++
  let s = ''
  while (i < b.length && !/\s/.test(String.fromCharCode(b[i]))) s += String.fromCharCode(b[i++])
  tok.push(s)
}
if (tok[0] !== 'P6' || Number(tok[1]) !== Number(process.argv[3]) ||
    Number(tok[2]) !== Number(process.argv[4])) {
  console.error('test: 131 bad PPM dims ' + tok.slice(0, 3).join(' ') + ' expected ' + process.argv[3] + 'x' + process.argv[4])
  process.exit(1)
}
NODE
}

check_safe_logs() {
  node - "$1" "$TOKEN" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const token = process.argv[3]
for (const line of lines) {
  if (!/^info (ascii_|describe_key|host_status)/.test(line)) continue
  if (line.includes(token)) {
    console.error('test: 131 token leaked in utility/status log: ' + line)
    process.exit(1)
  }
  for (const b of Buffer.from(line, 'utf8')) {
    if (b < 0x20 || b === 0x7f) {
      console.error('test: 131 raw control byte in utility/status log: ' + JSON.stringify(line))
      process.exit(1)
    }
  }
}
NODE
}

check_no_token_ppm() {
  if grep -aFq -- "$TOKEN" "$1"; then
    fail "token leaked into PPM $1"
  fi
}

step_idx() {
  awk -v pat="$1" -v want="${2:-1}" '$0 ~ pat { c++; if (c == want) { print NR; exit } }' "$3"
}

ppm_for_step() {
  sed -n "s/^info script_ppm step=$1 path=//p" "$2" | head -1
}

# =========================================================================
# A. Service context: ASCII lifecycle/table/reflow/scroll/bury/focus/split;
# Describe Key prompt/capture/unbound/source/close; A-x command discoverability.
# =========================================================================
S="$D/scripts"
mkdir -p "$S"
cat >"$S/main.txt" <<'SCRIPT'
open-file a.txt 1 1
command run ascii
ascii status
axis-source finger
axis vertical 8
pointer-move 785 100
pointer-down 785 224
pointer-up 785 224
pointer-down 785 45
pointer-up 785 45
command run ascii
key v
ascii status
key v
key g
command run refresh
key Down
key Page_Down
key End
key Home
key Up
axis-source finger
axis vertical 8
pointer-move 785 224
pointer-down 785 224
pointer-up 785 224
pointer-down 785 42
pointer-up 785 42
text X
ascii bury
ascii open
ascii status
command run frame split
ascii status
focus view-0
ascii status
focus view-1
ascii status
command run pane max
ascii status
ascii close
key C-h
key k
key Escape
describe-key open
describe-key cancel
describe-key open
describe-key key C-x C-b
describe-key status
key j
key Page_Down
key Home
key End
describe-key status
describe-key refresh
key q
describe-key status
describe-key open
describe-key key C-q
describe-key status
key s
describe-key status
key Escape
describe-key status
describe-key open
describe-key key C-x C-b
key s
describe-key status
describe-key close
key C-h
key k
key Escape
key A-x
text ascii
key Enter
ascii status
key q
ascii open
command run toggle verbose
ascii status
command run refresh
ascii close
command run ascii
SCRIPT
run_service main "$S/main.txt" 800 240 dark
M="$D/main/host.out"
[ "$(cat "$D/main/work/a.txt")" = "alpha TOKEN=$TOKEN" ] || fail "main a.txt mutated"
[ -f "$D/main/work/host-wayland/host_commands.c" ] || fail "main source fixture missing"
check_safe_logs "$M"
not_re "$M" '^info service_response .*ok=0' "main service error"

# ASCII default/reuse/verbose/g/refresh/scroll/read-only.
has_re "$M" '^info host_command kind=execute command="ascii" source=direct context=service ok=1 result=ok' "ascii direct command"
has_re "$M" '^info host_modeline surface=ascii .* mode_key=ascii mode_name=ASCII lang=- icon=text icon_kind=badge modified=0 disk=0 .* label="ASCII" dir="" ' "ascii modeline replaces underlying buffer items"
has_re "$M" '^info ascii_open ok=1 active=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=0 refreshed=0 generation=0 source=direct no_mutation=1$' "ascii initial open"
has_re "$M" '^info ascii_open ok=1 active=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=1 refreshed=1 generation=0 source=direct no_mutation=1$' "ascii reopen reuse"
has_re "$M" '^info ascii_toggle action=toggle-verbose pane=pane-[0-9]+ mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=key no_mutation=1$' "ascii v verbose on"
has_re "$M" '^info ascii_toggle action=toggle-verbose pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 generation=2 source=key no_mutation=1$' "ascii v verbose off"
has_re "$M" '^info ascii_refresh ok=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 generation=3 cache=killed rebuilt=1 source=key no_mutation=1$' "ascii g refresh"
has_re "$M" '^info ascii_refresh ok=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 generation=4 cache=killed rebuilt=1 source=direct no_mutation=1$' "ascii refresh command"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=1 lines=33 scroll=1 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=axis no_mutation=1$' "ascii wheel axis scroll"
has_re "$M" '^info host_scrollbar action=bottom source=pointer axis=y target=pane pane=pane-[0-9]+ pos=[0-9]+ old=1 max=[0-9]+ moved=1$' "ascii scrollbar bottom arrow"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=[0-9]+ lines=33 scroll=[0-9]+ old_scroll=1 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=pointer no_mutation=1$' "ascii scrollbar pointer scroll"
has_re "$M" '^info host_scrollbar action=top source=pointer axis=y target=pane pane=pane-[0-9]+ pos=0 old=[0-9]+ max=[0-9]+ moved=1$' "ascii scrollbar top arrow"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=-[0-9]+ lines=33 scroll=0 old_scroll=[0-9]+ rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=pointer no_mutation=1$' "ascii scrollbar pointer top"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=1 lines=33 scroll=1 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "ascii Down scroll"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=9 lines=33 scroll=10 old_scroll=1 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "ascii Page_Down scroll"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=2147483647 lines=33 scroll=[0-9]+ old_scroll=10 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "ascii End scroll"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=-2147483647 lines=33 scroll=0 old_scroll=[0-9]+ rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "ascii Home scroll"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=-1 lines=33 scroll=0 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=0 source=key no_mutation=1$' "ascii Up clamp"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=1 lines=33 scroll=1 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=axis no_mutation=1$' "ascii wheel axis scroll"
has_re "$M" '^info host_scrollbar action=bottom source=pointer axis=y target=pane pane=pane-[0-9]+ pos=[0-9]+ old=1 max=[0-9]+ moved=1$' "ascii scrollbar bottom click"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=[0-9]+ lines=33 scroll=[0-9]+ old_scroll=1 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=pointer no_mutation=1$' "ascii scrollbar pointer scroll"
has_re "$M" '^info host_scrollbar action=top source=pointer axis=y target=pane pane=pane-[0-9]+ pos=0 old=[0-9]+ max=[0-9]+ moved=1$' "ascii scrollbar top click"
has_re "$M" '^info ascii_scroll action=scroll pane=pane-[0-9]+ mode_key=ascii delta=-[0-9]+ lines=33 scroll=0 old_scroll=[0-9]+ rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=pointer no_mutation=1$' "ascii scrollbar top pointer scroll"
not_re "$M" '^info ascii_line .*verbose=0 .*C-@|^info ascii_line .*verbose=0 .*Start of Heading|^info ascii_line .*verbose=0 .*1000000' "ascii default hides verbose columns"
has_fixed "$M" 'info ascii_line index=0 verbose=0 group_cols=4 text="  D  H   O C      D  H   O C      D  H   O C      D  H   O C" source=direct' "ascii default header"
has_fixed "$M" 'info ascii_line index=1 verbose=0 group_cols=4 text="  0  0   0 NUL   32 20  40       64 40 100 @     96 60 140 `" source=direct' "ascii default row 0/32/64/96"
has_fixed "$M" 'info ascii_line index=32 verbose=0 group_cols=4 text=" 31 1f  37 US    63 3f  77 ?     95 5f 137 _    127 7f 177 DEL" source=direct' "ascii default row 127"
has_fixed "$M" 'info ascii_line index=0 verbose=1 group_cols=1 text="  D  H       B   O C   ctrl spec long" source=key' "ascii verbose header"
has_fixed "$M" 'info ascii_line index=1 verbose=1 group_cols=1 text="  0  0       0   0 NUL C-@ \\0 Null" source=key' "ascii verbose NUL row"
has_fixed "$M" 'info ascii_line index=8 verbose=1 group_cols=1 text="  7  7     111   7 BEL C-g \\a Bell" source=key' "ascii verbose BEL spec"
has_fixed "$M" 'info ascii_line index=28 verbose=1 group_cols=1 text=" 27 1b   11011  33 ESC C-[ \\e Escape" source=key' "ascii verbose ESC spec"
has_fixed "$M" 'info ascii_line index=32 verbose=1 group_cols=1 text=" 31 1f   11111  37 US  C-_    Unit Separator" source=key' "ascii verbose Unit Separator"
has_fixed "$M" 'info ascii_line index=67 verbose=1 group_cols=1 text=" 64 40 1000000 100 @" source=key' "ascii verbose printable @"
has_fixed "$M" 'info ascii_line index=131 verbose=1 group_cols=1 text="127 7f 1111111 177 DEL" source=key' "ascii verbose DEL"
# All 132 verbose rows were emitted for one block (4 blocks x 33 lines).
node - "$M" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const seen = new Set()
for (const line of lines) {
  const m = line.match(/^info ascii_line index=(\d+) verbose=1 group_cols=1 .* source=script$/)
  if (m) seen.add(Number(m[1]))
}
if (seen.size !== 132 || seen.has(undefined)) {
  console.error('test: 131 verbose ascii_line index count=' + seen.size + ' expected 132')
  process.exit(1)
}
for (let i = 0; i < 132; i++) if (!seen.has(i)) {
  console.error('test: 131 verbose ascii_line missing index ' + i)
  process.exit(1)
}
NODE
# ASCII read-only, bury/reopen preserving state, splits/focus/max reflow.
has_re "$M" '^info ascii_close action=bury pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 generation=4 source=script$' "ascii bury"
has_re "$M" '^info ascii_open ok=1 active=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=1 refreshed=0 generation=4 source=script no_mutation=1$' "ascii reopen after bury"
has_re "$M" '^info ascii_status active=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=66 scroll=0 rows=[0-9]+ group_cols=2 generation=4 source=script$' "ascii split/narrow status"
has_re "$M" '^info host_status text="ASCII" theme=dark$' "ascii status/modeline visible"
has_re "$M" '^info host_status text="status: Dir ' "focus away restores Dir status"
has_re "$M" '^info ascii_close action=close pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 generation=4 source=script$' "ascii close"
not_re "$M" '^info apply ' "ASCII read-only no apply"
# PPM evidence for default/verbose/scroll/describe views; token absent.
idx_default=$(step_idx '^command run ascii$' 1 "$S/main.txt")
idx_verbose=$(step_idx '^key v$' 1 "$S/main.txt")
idx_down=$(step_idx '^key Down$' 1 "$S/main.txt")
idx_page=$(step_idx '^key Page_Down$' 1 "$S/main.txt")
idx_describe=$(step_idx '^describe-key key C-x C-b$' 1 "$S/main.txt")
p_default=$(ppm_for_step "${idx_default:-0}" "$M")
p_verbose=$(ppm_for_step "${idx_verbose:-0}" "$M")
p_down=$(ppm_for_step "${idx_down:-0}" "$M")
p_page=$(ppm_for_step "${idx_page:-0}" "$M")
p_describe=$(ppm_for_step "${idx_describe:-0}" "$M")
for p in "$p_default" "$p_verbose" "$p_down" "$p_page" "$p_describe" "$D/main/final.ppm"; do
  [ -f "$p" ] || fail "missing PPM $p"
  check_ppm_ink "$p" 800 240 100
  check_ppm_dims "$p" 800 240
  check_no_token_ppm "$p"
done
if cmp -s "$p_default" "$p_verbose"; then fail "ASCII verbose PPM unchanged"; fi
if cmp -s "$p_down" "$p_page"; then fail "ASCII scroll PPM unchanged"; fi
if cmp -s "$p_default" "$p_describe"; then fail "Describe Key PPM matches ASCII PPM"; fi

# Describe Key prompt/cancel/capture/reuse/scroll/refresh/bury/unbound.
has_re "$M" '^info describe_key_prompt active=1 mode=editable context=service event=open$' "describe prompt open"
has_re "$M" '^info host_prompt active=1 kind=describe-key .*event=cancel$' "describe prompt Escape cancel"
has_re "$M" '^info describe_key key="C-x C-b" command="bury" desc="Bury current buffer and switch to next" context="service" mode=editable found=1$' "describe key report"
has_re "$M" '^info describe_key_view_open ok=1 active=1 pane=pane-[0-9]+ key="C-x C-b" command="bury" desc="Bury current buffer and switch to next" context=service mode=editable surface=global found=1 source_file="host-wayland/host_commands.c" source_line=unavailable source_available=1 s_binding=source reused=0 refreshed=0 lines=11 scroll=0 rows=[0-9]+ source=key no_mutation=1$' "describe view fields"
not_fixed "$M" 'info describe_key_line index=0 text="Describe Key"' "describe view has no in-body title"
has_fixed "$M" 'info describe_key_line index=0 text="Key: C-x C-b" source=key' "describe view key"
has_fixed "$M" 'info describe_key_line index=1 text="Command: bury" source=key' "describe view command"
has_fixed "$M" 'info describe_key_line index=2 text="Description: Bury current buffer and switch to next" source=key' "describe view description"
has_fixed "$M" 'info describe_key_line index=3 text="Found: yes" source=key' "describe view found"
has_fixed "$M" 'info describe_key_line index=4 text="Context: service" source=key' "describe view context"
has_fixed "$M" 'info describe_key_line index=5 text="Mode: editable" source=key' "describe view mode"
has_fixed "$M" 'info describe_key_line index=6 text="Surface: global" source=key' "describe view surface"
has_fixed "$M" 'info describe_key_line index=7 text="Source File: host-wayland/host_commands.c" source=key' "describe view source file"
has_fixed "$M" 'info describe_key_line index=8 text="Source Line: (unavailable)" source=key' "describe truthful unavailable line"
has_fixed "$M" 'info describe_key_line index=9 text="Source Symbol: host_commands[]" source=key' "describe view source symbol"
has_fixed "$M" 'info describe_key_line index=10 text="Binding s: source" source=key' "describe view s binding"
has_re "$M" '^info host_status text="Help: Describe Key  C-x C-b -> bury" theme=dark$' "describe view status"
not_re "$M" '\[describe_key:' "describe echo suffix removed"
has_re "$M" '^info describe_key_view_scroll action=scroll delta=1 lines=11 scroll=1 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "describe j scroll"
has_re "$M" '^info describe_key_view_scroll action=scroll delta=9 lines=11 scroll=1 old_scroll=1 rows=[0-9]+ max_scroll=1 moved=0 source=key no_mutation=1$' "describe Page_Down clamps at end"
has_re "$M" '^info describe_key_view_scroll action=scroll delta=-2147483647 lines=11 scroll=0 old_scroll=[0-9]+ rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "describe Home scroll"
has_re "$M" '^info describe_key_view_scroll action=scroll delta=2147483647 lines=11 scroll=[0-9]+ old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "describe End scroll"
has_re "$M" '^info describe_key_view_refresh ok=1 pane=pane-[0-9]+ key_len=7 command="bury" found=1 lines=11 scroll=[0-9]+ rows=[0-9]+ source=script no_mutation=1$' "describe refresh"
has_re "$M" '^info describe_key_view_close action=bury pane=pane-[0-9]+ key_len=7 command="bury" lines=11 scroll=[0-9]+ source=key$' "describe q bury"
has_re "$M" '^info describe_key_view_status active=0 pane= key="" command="" found=0 lines=0 scroll=0 rows=[0-9]+ source=script$' "describe status after bury"
# Reopen after bury reuses buffer state; unbound key still describes.
has_re "$M" '^info describe_key key="C-q" command="" desc="" context="service" mode=editable found=0$' "describe unbound report"
has_re "$M" '^info describe_key_view_open ok=1 active=1 pane=pane-[0-9]+ key="C-q" command="" desc="" context=service mode=editable surface= found=0 source_file="" source_line=unavailable source_available=0 s_binding=source reused=1 refreshed=0 lines=11 scroll=0 rows=[0-9]+ source=key no_mutation=1$' "describe unbound view reuse"
has_fixed "$M" 'info describe_key_line index=1 text="Command: (unbound)" source=key' "describe unbound command"
has_fixed "$M" 'info describe_key_line index=2 text="Description: (unavailable)" source=key' "describe unbound description"
has_fixed "$M" 'info describe_key_line index=3 text="Found: no" source=key' "describe unbound found"
has_fixed "$M" 'info describe_key_line index=7 text="Source File: (unavailable)" source=key' "describe unbound source file unavailable"
has_fixed "$M" 'info describe_key_line index=10 text="Binding s: source" source=key' "describe unbound s binding"
# s on unbound/missing source: safe no-op + status line; no open-file request.
has_re "$M" '^info describe_key_source action=source key="C-q" command="" file="" line=unavailable ok=0 result=noop reason=no_source source=key no_mutation=1$' "describe unbound s noop"
has_re "$M" '^info host_command kind=execute command="source" source=key context=service ok=0 result=noop response_ok=1 seq=[0-9]+ reason=noop mode=editable$' "source command noop log"
has_fixed "$M" 'info describe_key_line index=11 text="Status: Source unavailable" source=script' "describe missing source status line"
has_re "$M" '^info host_status text="Help: Describe Key  C-q -> unbound  Source unavailable" theme=dark$' "describe missing source status"
# s on bound built-in command: opens truthful source file via service open-file.
has_re "$M" '^info describe_key_source action=source key="C-x C-b" command="bury" file="host-wayland/host_commands.c" line=unavailable ok=1 response_ok=1 code=.* source=key' "describe s source open"
has_re "$M" '^info window_request .*op=open-file .*"path":"host-wayland/host_commands.c","line":1,"col":1,"replace":true$' "describe source open-file request"
has_re "$M" '^info host_command kind=execute command="source" source=key context=service ok=1 result=ok' "source command success upon key s"
has_fixed "$M" 'info describe_key_line index=11 text="Status: Opened source: host-wayland/host_commands.c" source=script' "describe source opened status line"
has_re "$M" '^info describe_key_view_close action=close pane=pane-[0-9]+ key_len=7 command="bury" lines=11 scroll=[0-9]+ source=script$' "describe close"
# A-x ascii discoverability/toggle verbose/refresh/close/final open.
has_re "$M" '^info host_command kind=execute command="ascii" source=prompt context=service ok=1 result=ok' "ascii A-x command"
has_re "$M" '^info ascii_open ok=1 active=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=0 refreshed=0 generation=0 source=prompt no_mutation=1$' "ascii A-x open"
has_re "$M" '^info ascii_close action=bury pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 generation=0 source=key$' "ascii q bury after A-x"
has_re "$M" '^info host_command kind=execute command="toggle verbose" source=direct context=service ok=1 result=ok' "toggle verbose command"
has_re "$M" '^info ascii_toggle action=toggle-verbose pane=pane-[0-9]+ mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=direct no_mutation=1$' "ascii toggle verbose direct"
has_re "$M" '^info host_command kind=execute command="refresh" source=direct context=service ok=1 result=ok' "refresh command"
has_re "$M" '^info ascii_refresh ok=1 pane=pane-[0-9]+ mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=2 cache=killed rebuilt=1 source=direct no_mutation=1$' "ascii refresh verbose"
has_re "$M" '^info ascii_close action=close pane=pane-[0-9]+ mode_key=ascii verbose=1 lines=132 scroll=0 generation=2 source=script$' "ascii close after refresh"
has_re "$M" '^info ascii_open ok=1 active=1 pane=pane-[0-9]+ mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=0 refreshed=0 generation=0 source=direct no_mutation=1$' "ascii reopen after close resets"
# View operations never mutate service state except the explicit user actions:
# initial open-file, split/focus/max requests, and s -> source open-file.
node - "$M" <<'NODE'
const Fs = require('fs')
const lines = Fs.readFileSync(process.argv[2], 'utf8').split('\n')
const reqs = []
for (const line of lines) {
  if (!line.startsWith('info window_request ')) continue
  const m = line.match(/ op=([^ ]+) /)
  reqs.push({ op: m ? m[1] : '', line })
}
const ops = reqs.map(r => r.op)
const want = ['open-file', 'pane', 'focus', 'focus', 'pane', 'open-file']
if (JSON.stringify(ops) !== JSON.stringify(want)) {
  console.error('test: 131 utility service request ops=' + JSON.stringify(ops) + ' expected ' + JSON.stringify(want))
  process.exit(1)
}
if (!reqs[5].line.includes('"path":"host-wayland/host_commands.c","line":1,"col":1,"replace":true')) {
  console.error('test: 131 source open-file request mismatch: ' + reqs[5].line)
  process.exit(1)
}
NODE

# =========================================================================
# B. Core context: ASCII + Describe Key + no-service source status.
# =========================================================================
cat >"$S/core.txt" <<'SCRIPT'
command run ascii
ascii status
key v
ascii status
key g
ascii close
key C-h
key k
key Escape
describe-key open
describe-key cancel
describe-key open
describe-key key C-x C-f
describe-key status
key j
key Page_Down
key End
describe-key refresh
key s
describe-key status
key q
describe-key status
SCRIPT
run_core core "$S/core.txt" 800 240 dark
C="$D/core/host.out"
check_safe_logs "$C"
has_re "$C" '^info host_command kind=execute command="ascii" source=direct context=core ok=1 result=ok response_ok=1 seq=0 reason=ok mode=core$' "core ascii command"
has_re "$C" '^info ascii_open ok=1 active=1 pane= mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=0 refreshed=0 generation=0 source=direct no_mutation=1$' "core ascii open"
has_re "$C" '^info ascii_toggle action=toggle-verbose pane= mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=key no_mutation=1$' "core ascii verbose"
has_re "$C" '^info ascii_refresh ok=1 pane= mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=2 cache=killed rebuilt=1 source=key no_mutation=1$' "core ascii refresh"
has_re "$C" '^info ascii_close action=close pane= mode_key=ascii verbose=1 lines=132 scroll=0 generation=2 source=script$' "core ascii close"
has_re "$C" '^info describe_key_prompt active=1 mode=core context=core event=open$' "core describe prompt"
has_re "$C" '^info host_prompt active=1 kind=describe-key .*event=cancel$' "core describe prompt cancel"
has_re "$C" '^info describe_key key="C-x C-f" command="open file" desc="Open file with path prompt" context="core" mode=core found=1$' "core describe report"
has_re "$C" '^info describe_key_view_open ok=1 active=1 pane= key="C-x C-f" command="open file" desc="Open file with path prompt" context=core mode=core surface=global found=1 source_file="host-wayland/host_commands.c" source_line=unavailable source_available=1 s_binding=source reused=0 refreshed=0 lines=11 scroll=0 rows=[0-9]+ source=key no_mutation=1$' "core describe view open"
has_fixed "$C" 'info describe_key_line index=0 text="Key: C-x C-f" source=key' "core describe key line"
has_fixed "$C" 'info describe_key_line index=1 text="Command: open file" source=key' "core describe command line"
has_fixed "$C" 'info describe_key_line index=3 text="Found: yes" source=key' "core describe found line"
has_fixed "$C" 'info describe_key_line index=4 text="Context: core" source=key' "core describe context line"
has_fixed "$C" 'info describe_key_line index=5 text="Mode: core" source=key' "core describe mode line"
has_fixed "$C" 'info describe_key_line index=10 text="Binding s: source" source=key' "core describe s binding"
has_re "$C" '^info host_status text="Help: Describe Key  C-x C-f -> open file" theme=dark$' "core describe status"
not_re "$C" '\[describe_key:' "core describe echo suffix removed"
has_re "$C" '^info describe_key_view_scroll action=scroll delta=1 lines=11 scroll=1 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "core describe j scroll"
has_re "$C" '^info describe_key_view_refresh ok=1 pane= key_len=7 command="open file" found=1 lines=11 scroll=[0-9]+ rows=[0-9]+ source=script no_mutation=1$' "core describe refresh"
has_re "$C" '^info describe_key_source action=source key="C-x C-f" command="open file" file="host-wayland/host_commands.c" line=unavailable ok=0 result=noop reason=no_service source=key no_mutation=1$' "core describe s no-service noop"
has_fixed "$C" 'info describe_key_line index=11 text="Status: Source unavailable (no service)" source=script' "core describe no-service status line"
has_re "$C" '^info describe_key_view_close action=bury pane= key_len=7 command="open file" lines=11 scroll=[0-9]+ source=key$' "core describe q bury"
has_re "$C" '^info describe_key_view_status active=0 pane= key="" command="" found=0 lines=0 scroll=0 rows=[0-9]+ source=script$' "core describe closed status"
not_re "$C" '^info core input=' "core utility no raw core input"
idx_core_desc=$(step_idx '^describe-key key C-x C-f$' 1 "$S/core.txt")
p_core_desc=$(ppm_for_step "${idx_core_desc:-0}" "$C")
[ -f "$p_core_desc" ] || fail "missing core describe PPM"
check_ppm_ink "$p_core_desc" 800 240 100
check_ppm_dims "$p_core_desc" 800 240
idx_core_ascii=$(step_idx '^key v$' 1 "$S/core.txt")
p_core_ascii=$(ppm_for_step "${idx_core_ascii:-0}" "$C")
[ -f "$p_core_ascii" ] || fail "missing core ASCII PPM"
check_ppm_ink "$p_core_ascii" 800 240 100

# Profile command has no host source metadata: s is a safe no-source no-op.
P="$D/profile"
mkdir -p "$P"
printf '/* profile source */\n' >"$P/src.c"
cat >"$P/cfg.json" <<JSON
{"schema":"trich-init/v1","profile":"P131","options":{},"commands":[{"name":"go src","kind":"go","key":"F6","description":"Open profile source","path":"src.c","resolved_path":"$P/src.c","place":false}],"bindings":[{"key":"F6","command":"go src"}],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$P/cfg.json"
cat >"$S/profile.txt" <<'SCRIPT'
describe-key open
describe-key key F6
describe-key status
key s
describe-key status
key q
SCRIPT
run_core profile "$S/profile.txt" 800 400 dark --profile-config "$P/cfg.json"
PR="$D/profile/host.out"
check_safe_logs "$PR"
has_re "$PR" '^info profile_config loaded=1 profile=P131 places=0 roots=0 commands=1 bindings=1 warnings=0 font_size_applied=0$' "profile config loaded"
has_re "$PR" '^info describe_key key="F6" command="go src" desc="Open profile source" context="core" mode=core found=1$' "profile describe report"
has_re "$PR" '^info describe_key_view_open ok=1 active=1 pane= key="F6" command="go src" desc="Open profile source" context=core mode=core surface=global found=1 source_file="" source_line=unavailable source_available=0 s_binding=source reused=0 refreshed=0 lines=11 scroll=0 rows=[0-9]+ source=key no_mutation=1$' "profile describe no source metadata"
has_fixed "$PR" 'info describe_key_line index=1 text="Command: go src" source=key' "profile describe command"
has_fixed "$PR" 'info describe_key_line index=7 text="Source File: (unavailable)" source=key' "profile describe source file unavailable"
has_fixed "$PR" 'info describe_key_line index=8 text="Source Line: (unavailable)" source=key' "profile describe line unavailable"
has_re "$PR" '^info describe_key_source action=source key="F6" command="go src" file="" line=unavailable ok=0 result=noop reason=no_source source=key no_mutation=1$' "profile source noop"
has_fixed "$PR" 'info describe_key_line index=11 text="Status: Source unavailable" source=script' "profile source status line"

# =========================================================================
# C. ASCII themes/scale/narrow PPM evidence (core, bounded reflow layout).
# =========================================================================
cat >"$S/theme.txt" <<'SCRIPT'
command run ascii
ascii status
key v
ascii status
key Page_Down
SCRIPT
for theme in dark light modern-dark; do
  run_core "theme-$theme" "$S/theme.txt" 800 400 "$theme"
  T="$D/theme-$theme/host.out"
  check_safe_logs "$T"
  has_re "$T" '^info ascii_open ok=1 active=1 pane= mode_key=ascii verbose=0 lines=33 scroll=0 rows=[0-9]+ group_cols=4 reused=0 refreshed=0 generation=0 source=direct no_mutation=1$' "theme $theme ascii default"
  has_re "$T" '^info host_modeline surface=ascii .* mode_key=ascii mode_name=ASCII lang=- icon=text icon_kind=badge modified=0 disk=0 .* label="ASCII" dir="" ' "theme $theme ascii modeline"
  has_re "$T" '^info ascii_toggle action=toggle-verbose pane= mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=key no_mutation=1$' "theme $theme ascii verbose"
  has_re "$T" '^info ascii_scroll action=scroll pane= mode_key=ascii delta=18 lines=132 scroll=18 old_scroll=0 rows=[0-9]+ max_scroll=[0-9]+ moved=1 source=key no_mutation=1$' "theme $theme ascii page scroll"
  p="$D/theme-$theme/final.ppm"
  check_ppm_ink "$p" 800 400 100
  check_ppm_dims "$p" 800 400
  check_no_token_ppm "$p"
done
if cmp -s "$D/theme-dark/final.ppm" "$D/theme-light/final.ppm"; then fail "dark/light ASCII PPM identical"; fi
if cmp -s "$D/theme-dark/final.ppm" "$D/theme-modern-dark/final.ppm"; then fail "dark/modern-dark ASCII PPM identical"; fi
if cmp -s "$D/theme-light/final.ppm" "$D/theme-modern-light/final.ppm"; then fail "light/modern-light ASCII PPM identical"; fi
node - "$D/theme-dark/final.ppm" <<'NODE'
const Fs = require('fs')
const b = Fs.readFileSync(process.argv[2])
let p = 0
const tok = []
while (tok.length < 4) {
  while (p < b.length && b[p] <= 32) p++
  const s = p
  while (p < b.length && b[p] > 32) p++
  tok.push(b.toString('ascii', s, p))
}
if (tok[0] !== 'P6') { console.error('test: 131 ASCII bad PPM'); process.exit(1) }
if (b[p] === 13 && b[p + 1] === 10) p += 2; else p++
let fill = 0
const targets = [[21, 65, 75], [39, 41, 45]]
for (let i = p; i + 2 < b.length; i += 3) {
  for (const t of targets) {
    if (Math.abs(b[i] - t[0]) <= 2 && Math.abs(b[i + 1] - t[1]) <= 2 &&
        Math.abs(b[i + 2] - t[2]) <= 2) { fill++; break }
  }
}
if (fill < 1000) {
  console.error('test: 131 ASCII status_bg header/separator fill missing: ' + fill)
  process.exit(1)
}
NODE

if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$RUNTIME" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$D/weston-s2.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$RUNTIME" weston \
    --backend=headless-backend.so --socket=wayland-test-s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$D/weston-s2.log" >/dev/null 2>&1 &
fi
WESTON2_PID=$!
i=0
while [ ! -S "$RUNTIME/wayland-test-s2" ] && [ "$i" -lt 250 ]; do
  kill -0 "$WESTON2_PID" 2>/dev/null || {
    cat "$D/weston-s2.log" >&2 || true
    fail "scale2 weston exited early"
  }
  sleep 0.02
  i=$((i + 1))
done
[ -S "$RUNTIME/wayland-test-s2" ] || fail "scale2 weston socket missing"
WL_DISPLAY=wayland-test-s2 run_core theme-scale2 "$S/theme.txt" 800 400 dark
SC="$D/theme-scale2/host.out"
check_safe_logs "$SC"
has_re "$SC" '^info viewport .* scale=2 ' "scale2 viewport"
has_re "$SC" '^info ascii_toggle action=toggle-verbose pane= mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=key no_mutation=1$' "scale2 ascii verbose"
p_scale="$D/theme-scale2/final.ppm"
check_ppm_ink "$p_scale" 1600 800 100
check_ppm_dims "$p_scale" 1600 800
check_no_token_ppm "$p_scale"
if cmp -s "$D/theme-dark/final.ppm" "$p_scale"; then fail "scale2 ASCII PPM identical to scale1"; fi

cat >"$S/narrow.txt" <<'SCRIPT'
command run ascii
ascii status
key v
ascii status
key v
ascii status
SCRIPT
run_core theme-narrow "$S/narrow.txt" 360 240 dark
N="$D/theme-narrow/host.out"
check_safe_logs "$N"
has_re "$N" '^info ascii_open ok=1 active=1 pane= mode_key=ascii verbose=0 lines=66 scroll=0 rows=[0-9]+ group_cols=2 reused=0 refreshed=0 generation=0 source=direct no_mutation=1$' "narrow default 2 groups"
has_re "$N" '^info ascii_status active=1 pane= mode_key=ascii verbose=0 lines=66 scroll=0 rows=[0-9]+ group_cols=2 generation=0 source=script$' "narrow default status"
has_re "$N" '^info ascii_toggle action=toggle-verbose pane= mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=key no_mutation=1$' "narrow verbose 1 group"
has_re "$N" '^info ascii_status active=1 pane= mode_key=ascii verbose=1 lines=132 scroll=0 rows=[0-9]+ group_cols=1 generation=1 source=script$' "narrow verbose status"
has_re "$N" '^info ascii_toggle action=toggle-verbose pane= mode_key=ascii verbose=0 lines=66 scroll=0 rows=[0-9]+ group_cols=2 generation=2 source=key no_mutation=1$' "narrow verbose off reflow"
p_narrow="$D/theme-narrow/final.ppm"
check_ppm_ink "$p_narrow" 360 240 100
check_ppm_dims "$p_narrow" 360 240
check_no_token_ppm "$p_narrow"

# =========================================================================
# D. Source-open failure/missing file remains safe no-op/status (no service error).
# =========================================================================
F="$D/missing"
# No host-wayland/host_commands.c in this workspace: built-in truthful path is
# requested, service reports failure, host logs status and no file mutation.
cat >"$S/missing.txt" <<'SCRIPT'
open-file a.txt 1 1
describe-key open
describe-key key C-x C-b
key s
describe-key status
key q
SCRIPT
RUN_SOURCE_FIXTURE=0 run_service missing "$S/missing.txt" 800 240 dark
MF="$D/missing/host.out"
check_safe_logs "$MF"
[ "$(cat "$D/missing/work/a.txt")" = "alpha TOKEN=$TOKEN" ] || fail "missing fixture a.txt mutated"
has_re "$MF" '^info describe_key_source action=source key="C-x C-b" command="bury" file="host-wayland/host_commands.c" line=unavailable ok=1 response_ok=0 code=.* source=key no_mutation=1$' "missing source open failure status"
has_fixed "$MF" 'info describe_key_line index=11 text="Status: Source open failed" source=script' "missing source failure status line"
has_re "$MF" '^info host_command kind=execute command="source" source=key context=service ok=0 result=noop' "missing source command noop"
has_re "$MF" '^info service_response .*ok=0' "missing source service failure response"
check_ppm_ink "$D/missing/final.ppm" 800 240 100
check_no_token_ppm "$D/missing/final.ppm"

echo "test: PASS todo 131 Describe Key buffer (s->source) + ASCII chart utility core/service/themes/scale/narrow"
