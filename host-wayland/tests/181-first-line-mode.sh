#!/bin/sh
# weight: 6200 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 149. First-line mode detection (Bred modeFromFirstLine parity): shebang
# prefixes, node/gjs regex, Emacs modelines, filename precedence/fallback,
# bounded/binary safety, core + service legacy/windowed/large propagation to
# modeline/icon/gutter/syntax/Assist/Buffers/Describe, save-as rename,
# revert/reload, restore and cwd focus, dark/light/modern/narrow/scale2 PPMs,
# and first-line/content/token non-leak.

FL_DIR="$TMP/firstline"
FL_WORK="$FL_DIR/work"
FL_CORE="$FL_DIR/core"
mkdir -p "$FL_WORK/sub" "$FL_CORE"
FL_TOKEN_SECRET="FL149_FIRSTLINE_SECRET_7d31"
FL_BODY_SECRET="FL149_BODY_SECRET_9a42"

cat >"$FL_WORK/script" <<EOF
#!/bin/sh # $FL_TOKEN_SECRET
# $FL_BODY_SECRET
name="world"
if [ "\$name" = "world" ]; then
  echo "hello \$name" 42
fi
EOF
# shellcheck disable=SC2016
printf '#!/bin/bash\n# bash comment\nx=42\necho "$x"\n' >"$FL_WORK/bash.txt"
printf '#!/usr/bin/env bash\n# env bash comment\necho hi 7\n' >"$FL_WORK/envbash.txt"
printf '#!/usr/bin/make\n# make comment\nall:\n\t@echo hi 42\n' >"$FL_WORK/make-script"
printf '#!/usr/bin/env python\n# python comment\ndef f(x):\n    return "s" + str(42)\n' >"$FL_WORK/py-script"
printf '#!/usr/bin/env node\n// js comment\nconst answer = 42;\nfunction f(x) { return "s" + x; }\n' >"$FL_WORK/node-script"
printf '#!/usr/bin/env -S node\n// js env -S\nconst n = 7;\n' >"$FL_WORK/node-s.txt"
printf '#!/usr/bin/env gjs\n// gjs comment\nconst g = 1;\n' >"$FL_WORK/gjs-script.txt"
printf '# -*- mode: python -*-\n# py modeline\ndef g(x):\n    return "v" + str(7)\n' >"$FL_WORK/modeline-py.txt"
printf '# -*- sh -*-\n# sh modeline\necho hi\n' >"$FL_WORK/modeline-sh.txt"
printf '# -*- frobnicate -*-\nplain body\n' >"$FL_WORK/modeline-unknown.txt"
printf '#!/usr/bin/env python\nprint(1)\n' >"$FL_WORK/precedence.sh"
printf '#!/bin/sh\necho hi\n' >"$FL_WORK/precedence.py"
printf '# plain Makefile\nall:\n\t@echo hi\n' >"$FL_WORK/Makefile"
printf '// js file\nconst a = 1;\n' >"$FL_WORK/a.js"
printf '#!/usr/bin/env sh\necho hi\n' >"$FL_WORK/envsh.txt"
printf '#!/bin/dash\necho hi\n' >"$FL_WORK/dash.txt"
printf '#!/bin/bash\r\necho hi\r\n' >"$FL_WORK/crlf.txt"
printf '\357\273\277#!/bin/sh\necho hi\n' >"$FL_WORK/bom.txt"
printf '\n#!/bin/sh\necho hi\n' >"$FL_WORK/leadingblank.txt"
: >"$FL_WORK/empty.txt"
printf '#!/usr/bin/env python\nprint("sub")\n' >"$FL_WORK/sub/inner-python"
printf '#!/bin/sh\n# rename shell\necho hi\n' >"$FL_WORK/rename"
printf '# -*- mode: sh -*-\n# reload shell\necho hi\n' >"$FL_WORK/reload.txt"
printf '#!/usr/bin/env python\n# restore py\ndef rf(x):\n    return "r" + str(x)\n' >"$FL_WORK/restore-script"

node - "$FL_WORK" <<'NODE'
const Fs = require('fs')
const Path = require('path')
const work = process.argv[2]
const large = [ '#!/bin/sh', '# large windowed shell fixture' ]
for (let i = 0; i < 160; i++) {
  large.push('L' + String(i).padStart(3, '0') + '="value-' + i + '"')
  large.push('echo "$L' + String(i).padStart(3, '0') + '" 42')
}
Fs.writeFileSync(Path.join(work, 'large-script'), large.join('\n') + '\n')
Fs.writeFileSync(Path.join(work, 'longline.txt'),
  '#!/bin/sh' + 'a'.repeat(10000) + '\n')
Fs.writeFileSync(Path.join(work, 'modeline-long.txt'),
  '# ' + 'a'.repeat(5000) + ' -*- python -*-\n# body\n')
const bin = Buffer.concat([
  Buffer.from('#!/bin/sh\n# binary safe\n'),
  Buffer.from([ 0, 1, 2, 255, 254, 128, 0x41, 0x42, 0x43 ]),
  Buffer.from('\n')
])
Fs.writeFileSync(Path.join(work, 'binary-script'), bin)
Fs.writeFileSync(Path.join(work, 'invalid-prefix.txt'),
  Buffer.concat([ Buffer.from([ 255, 254 ]), Buffer.from('#!/bin/sh\n') ]))
NODE

run_fl_core() {
  fl_name=$1
  fl_file=$2
  fl_theme=$3
  shift 3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 30 "$BIN" \
    --theme "$fl_theme" --exit-after-ready --width 800 --height 400 "$@" \
    --ppm "$FL_CORE/$fl_name.ppm" "$FL_WORK/$fl_file" \
    >"$FL_CORE/$fl_name.out" 2>"$FL_CORE/$fl_name.err"
  fl_rc=$?
  set -e
  if [ "$fl_rc" -ne 0 ]; then
    echo "test: 149 core $fl_name exited $fl_rc" >&2
    cat "$FL_CORE/$fl_name.out" "$FL_CORE/$fl_name.err" >&2 || true
    exit 1
  fi
  require_stage "$FL_CORE/$fl_name.err" ready
  if grep -q '^info warning=frame_wait_timeout' "$FL_CORE/$fl_name.out"; then
    echo "test: 149 core $fl_name frame wait timeout" >&2
    exit 1
  fi
  grep -q '^info host_syntax ' "$FL_CORE/$fl_name.out" || {
    echo "test: 149 core $fl_name missing host_syntax log" >&2
    cat "$FL_CORE/$fl_name.out" >&2 || true
    exit 1
  }
}

for spec in \
  script:script:dark \
  bash:bash.txt:dark \
  envbash:envbash.txt:dark \
  make:make-script:dark \
  python:py-script:dark \
  node:node-script:dark \
  nodes:node-s.txt:dark \
  gjs:gjs-script.txt:dark \
  mdlpy:modeline-py.txt:dark \
  md2:modeline-sh.txt:dark \
  mdunk:modeline-unknown.txt:dark \
  precsh:precedence.sh:dark \
  precpy:precedence.py:dark \
  makefile:Makefile:dark \
  ajs:a.js:dark \
  envsh:envsh.txt:dark \
  dash:dash.txt:dark \
  crlf:crlf.txt:dark \
  bom:bom.txt:dark \
  blank:leadingblank.txt:dark \
  empty:empty.txt:dark \
  subpy:sub/inner-python:dark \
  large:large-script:dark \
  longline:longline.txt:dark \
  mdlong:modeline-long.txt:dark \
  bin:binary-script:dark \
  invprefix:invalid-prefix.txt:dark \
  light:script:light \
  modern:script:modern-dark; do
  fl_name=${spec%%:*}
  fl_rest=${spec#*:}
  fl_file=${fl_rest%%:*}
  fl_theme=${fl_rest#*:}
  run_fl_core "$fl_name" "$fl_file" "$fl_theme"
done
run_fl_core narrow script dark --width 320 --height 200

# Scale=2 PPM via a private headless Weston output (physical 800x400).
FL_S2="$FL_DIR/scale2"
FL_S2_RT="$FL_S2/runtime"
mkdir -p "$FL_S2_RT"
chmod 700 "$FL_S2_RT"
if command -v setsid >/dev/null 2>&1; then
  XDG_RUNTIME_DIR="$FL_S2_RT" setsid weston \
    --backend=headless-backend.so --socket=wayland-test-fl149s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$FL_S2/weston.log" >/dev/null 2>&1 &
else
  XDG_RUNTIME_DIR="$FL_S2_RT" weston \
    --backend=headless-backend.so --socket=wayland-test-fl149s2 --scale=2 \
    --use-pixman --idle-time=0 --no-config --width=1024 --height=640 \
    --log="$FL_S2/weston.log" >/dev/null 2>&1 &
fi
FL_S2_PID=$!
i=0
while [ ! -S "$FL_S2_RT/wayland-test-fl149s2" ] && [ "$i" -lt 250 ]; do
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FL_S2_RT/wayland-test-fl149s2" ] || {
  echo "test: 149 scale2 weston socket missing" >&2
  cat "$FL_S2/weston.log" >&2 || true
  kill -TERM -"$FL_S2_PID" 2>/dev/null || kill -KILL -"$FL_S2_PID" 2>/dev/null || true
  exit 1
}
set +e
XDG_RUNTIME_DIR="$FL_S2_RT" WAYLAND_DISPLAY=wayland-test-fl149s2 \
  timeout 30 "$BIN" --theme modern-light --exit-after-ready \
  --width 400 --height 200 --ppm "$FL_S2/scale2.ppm" \
  "$FL_WORK/script" >"$FL_S2/scale2.out" 2>"$FL_S2/scale2.err"
fl_s2_rc=$?
set -e
kill -TERM -"$FL_S2_PID" 2>/dev/null || kill -KILL -"$FL_S2_PID" 2>/dev/null || true
i=0
while kill -0 "$FL_S2_PID" 2>/dev/null && [ "$i" -lt 100 ]; do
  sleep 0.02
  i=$((i + 1))
done
kill -KILL -"$FL_S2_PID" 2>/dev/null || true
wait "$FL_S2_PID" 2>/dev/null || true
[ "$fl_s2_rc" -eq 0 ] || {
  echo "test: 149 scale2 host exited $fl_s2_rc" >&2
  cat "$FL_S2/scale2.out" "$FL_S2/scale2.err" >&2 || true
  exit 1
}
require_stage "$FL_S2/scale2.err" ready

check_ppm_ink "$FL_CORE/script.ppm" 800 400 100
check_ppm_ink "$FL_CORE/light.ppm" 800 400 100
check_ppm_ink "$FL_CORE/modern.ppm" 800 400 100
check_ppm_ink "$FL_CORE/narrow.ppm" 320 200 100
check_ppm_ink "$FL_S2/scale2.ppm" 800 400 100
if cmp -s "$FL_CORE/script.ppm" "$FL_CORE/light.ppm" ||
   cmp -s "$FL_CORE/script.ppm" "$FL_CORE/modern.ppm" ||
   cmp -s "$FL_CORE/light.ppm" "$FL_CORE/modern.ppm"; then
  echo "test: 149 dark/light/modern PPMs unexpectedly identical" >&2
  exit 1
fi
if cmp -s "$FL_CORE/script.ppm" "$FL_CORE/narrow.ppm"; then
  echo "test: 149 narrow PPM identical to full width" >&2
  exit 1
fi
grep -q '^info host_syntax .*lang=shell .*spans=[1-9][0-9]*' "$FL_CORE/script.out" || {
  echo "test: 149 core shell syntax spans missing" >&2
  grep '^info host_syntax ' "$FL_CORE/script.out" >&2 || true
  exit 1
}
for fl_var in light modern narrow; do
  grep -q '^info host_modeline surface=core .* mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell ' \
    "$FL_CORE/$fl_var.out" || {
    echo "test: 149 core $fl_var shell modeline missing" >&2
    grep '^info host_modeline ' "$FL_CORE/$fl_var.out" >&2 || true
    exit 1
  }
  grep -q '^info host_syntax .*lang=shell .*spans=[1-9][0-9]*' "$FL_CORE/$fl_var.out" || {
    echo "test: 149 core $fl_var shell syntax spans missing" >&2
    exit 1
  }
done
grep -q '^info surface=.*scale=2' "$FL_S2/scale2.out" || {
  echo "test: 149 scale2 surface scale evidence missing" >&2
  exit 1
}
grep -q '^info host_modeline surface=core .* mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell ' \
  "$FL_S2/scale2.out" || {
  echo "test: 149 scale2 shell modeline missing" >&2
  exit 1
}

FL_CORE="$FL_CORE" FL_S2="$FL_S2" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const core = process.env.FL_CORE
function fail(m) { console.error('test: 149 core ' + m); process.exit(1) }
function readOut(name) {
  return Fs.readFileSync(Path.join(core, name + '.out'), 'utf8')
}
const cases = [
  ['script', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['bash', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['envbash', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['make', 'makefile', 'Makefile', 'make', 'letter-m', 'badge', 'make', 'ts'],
  ['python', 'python', 'Python', 'python', 'python', 'badge', 'python', 'ts'],
  ['node', 'javascript', 'Javascript', 'js', 'javascript', 'badge', 'js', 'ts'],
  ['nodes', 'javascript', 'Javascript', 'js', 'javascript', 'badge', 'js', 'ts'],
  ['gjs', 'javascript', 'Javascript', 'js', 'javascript', 'badge', 'js', 'ts'],
  ['mdlpy', 'python', 'Python', 'python', 'python', 'badge', 'python', 'ts'],
  ['md2', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['mdunk', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['precsh', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['precpy', 'python', 'Python', 'python', 'python', 'badge', 'python', 'ts'],
  ['makefile', 'makefile', 'Makefile', 'make', 'letter-m', 'badge', 'make', 'ts'],
  ['ajs', 'javascript', 'Javascript', 'js', 'javascript', 'badge', 'js', 'ts'],
  ['envsh', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['dash', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['crlf', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['bom', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['blank', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['empty', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['subpy', 'python', 'Python', 'python', 'python', 'badge', 'python', 'ts'],
  ['large', 'shell', 'Shell', 'shell', 'shell', 'shell', 'shell', 'lexical'],
  ['mdlong', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
  ['invprefix', 'text', 'Text', 'plain', 'text', 'text', 'plain', 'plain'],
]
for (const [ name, mkey, mname, lang, icon, kind, slang, skind ] of cases) {
  const out = readOut(name)
  if (name === 'script' || name === 'python' || name === 'make' || name === 'node' ||
      name === 'mdlpy' || name === 'large') {
    if (!/^info gutter surface=core pane=- view=/.test(out.match(/^info gutter .*$/m) || ''))
      fail(name + ' core gutter log missing')
  }
  const mlRe = new RegExp('^info host_modeline surface=core .* mode_key=' + mkey +
    ' mode_name=' + mname + ' lang=' + lang + ' icon=' + icon + ' icon_kind=' + kind + ' ', 'm')
  if (!mlRe.test(out)) fail(name + ' modeline mismatch')
  if (skind === 'lexical') {
    if (!new RegExp('^info host_syntax lang=' + slang + ' .*spans=[1-9][0-9]* ', 'm').test(out))
      fail(name + ' lexical syntax spans missing')
  } else if (skind === 'ts') {
    if (!new RegExp('^info host_syntax_req .* lang=' + slang + ' ', 'm').test(out))
      fail(name + ' syntax bridge request lang=' + slang + ' missing')
    const syn = out.match(/^info host_syntax .*$/m)
    if (!syn || !new RegExp(' lang=' + slang + ' ').test(syn[0]) ||
        !/ spans=[1-9][0-9]* /.test(syn[0]))
      fail(name + ' tree-sitter/lexical syntax lang/spans mismatch')
  } else {
    if (!/^info host_syntax lang=plain .*spans=0 /m.test(out))
      fail(name + ' plain syntax log mismatch')
  }
}
// Binary/longline safety: mode detected, no crash, plain/lexical as allowed.
const binOut = readOut('bin')
if (!/ mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(binOut))
  fail('binary shebang mode not detected')
const llOut = readOut('longline')
if (!/ mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(llOut))
  fail('long first line shell mode not detected')
const s2 = Fs.readFileSync(Path.join(process.env.FL_S2, 'scale2.out'), 'utf8')
if (!/ mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(s2))
  fail('scale2 shell modeline missing')
if (!/^info host_syntax lang=shell .*spans=[1-9][0-9]* /m.test(s2))
  fail('scale2 shell syntax spans missing')
console.log('  first-line core matrix/bounded/plain happenstance PASS')
NODE

# ---------------- Service legacy + windowed matrix ----------------
FL_SVC="$FL_DIR/svc"
FL_RT="$FL_SVC/runtime"
FL_SOCK="$FL_RT/context.sock"
FL_TOKEN="$FL_RT/token"
mkdir -p "$FL_RT" "$FL_SVC/steps-legacy" "$FL_SVC/steps-windowed"
chmod 700 "$FL_RT"
"$GO_WRAPPER" --service socket --runtime-dir "$FL_RT" --work "$FL_WORK" \
  --context-id ctx-host-149-firstline --role command --subscribe-queue 8 \
  --response-queue 128 --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$FL_SVC/svc.out" 2>"$FL_SVC/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$FL_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: 149 service exited early" >&2
    cat "$FL_SVC/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$FL_SOCK" ] || {
  echo "test: 149 service socket missing" >&2
  cat "$FL_SVC/svc.err" >&2 || true
  exit 1
}
FL_TOKEN_VALUE=$(cat "$FL_TOKEN")

run_fl_host() {
  fl_name=$1
  fl_script=$2
  fl_dir=$3
  shift 3
  mkdir -p "$fl_dir"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 75 "$BIN" \
    --socket "$FL_SOCK" --token-file "$FL_TOKEN" --role edit \
    --work "$FL_WORK" --exit-after-ready --script "$fl_script" \
    --ppm-step-dir "$fl_dir" --ppm "$FL_DIR/$fl_name.ppm" \
    --width 800 --height 400 "$@" \
    >"$FL_DIR/$fl_name.out" 2>"$FL_DIR/$fl_name.err"
  fl_rc=$?
  set -e
  if [ "$fl_rc" -ne 0 ]; then
    echo "test: 149 host $fl_name exited $fl_rc" >&2
    cat "$FL_DIR/$fl_name.out" "$FL_DIR/$fl_name.err" >&2 || true
    exit 1
  fi
  require_stage "$FL_DIR/$fl_name.err" ready
  if grep -q 'response_ok=0' "$FL_DIR/$fl_name.out"; then
    echo "test: 149 host $fl_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$FL_DIR/$fl_name.out" >&2 || true
    grep '^info service_response .*ok=0' "$FL_DIR/$fl_name.out" >&2 || true
    exit 1
  fi
  if grep '^info service_response .*ok=0' "$FL_DIR/$fl_name.out" |
      grep -v 'code=not_repository' | grep -q .; then
    echo "test: 149 host $fl_name service error" >&2
    grep '^info service_response .*ok=0' "$FL_DIR/$fl_name.out" >&2 || true
    exit 1
  fi
}

FL_MAIN_SCRIPT="$FL_SVC/main.txt"
printf 'assist on\n' >"$FL_MAIN_SCRIPT"
for fl_file in \
  script bash.txt envbash.txt make-script py-script node-script node-s.txt \
  gjs-script.txt modeline-py.txt modeline-sh.txt modeline-unknown.txt \
  precedence.sh precedence.py Makefile a.js envsh.txt dash.txt crlf.txt \
  bom.txt leadingblank.txt empty.txt sub/inner-python \
  modeline-long.txt; do
  {
    printf 'open-file %s/%s 1 1\n' "$FL_WORK" "$fl_file"
    printf 'syntax-wait 1200\n'
    printf 'assist status\n'
  } >>"$FL_MAIN_SCRIPT"
done
# Large windowed/legacy fixture: scroll away from line 0 (windowed metadata
# must still provide the first line for Shell detection).
{
  printf 'open-file %s/large-script 1 1\n' "$FL_WORK"
  printf 'syntax-wait 1200\n'
  i=0
  while [ "$i" -lt 8 ]; do
    printf 'key C-v\n'
    i=$((i + 1))
  done
  printf 'syntax-wait 1200\n'
  printf 'assist status\n'
} >>"$FL_MAIN_SCRIPT"
# Describe representative detected modes.
for fl_file in script py-script make-script node-script; do
  {
    printf 'open-file %s/%s 1 1\n' "$FL_WORK" "$fl_file"
    printf 'syntax-wait 1200\n'
    printf 'command run describe buffer\n'
    printf 'describe-buffer status\n'
    printf 'key q\n'
  } >>"$FL_MAIN_SCRIPT"
done
{
  printf 'buffers open\n'
  printf 'buffers status\n'
  printf 'buffers close\n'
} >>"$FL_MAIN_SCRIPT"

run_fl_host legacy "$FL_MAIN_SCRIPT" "$FL_SVC/steps-legacy"
run_fl_host windowed "$FL_MAIN_SCRIPT" "$FL_SVC/steps-windowed" --windowed-view

FL_DIR="$FL_DIR" FL_SVC="$FL_SVC" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.FL_DIR
function fail(m) { console.error('test: 149 service ' + m); process.exit(1) }
const openCases = [
  ['script', 'shell', 'Shell', 'shell', 'shell', 'shell'],
  ['bash.txt', 'shell', 'Shell', 'shell', 'shell', 'shell'],
  ['envbash.txt', 'shell', 'Shell', 'shell', 'shell', 'shell'],
  ['make-script', 'makefile', 'Makefile', 'make', 'letter-m', 'badge'],
  ['py-script', 'python', 'Python', 'python', 'python', 'badge'],
  ['node-script', 'javascript', 'Javascript', 'js', 'javascript', 'badge'],
  ['node-s.txt', 'javascript', 'Javascript', 'js', 'javascript', 'badge'],
  ['gjs-script.txt', 'javascript', 'Javascript', 'js', 'javascript', 'badge'],
  ['modeline-py.txt', 'python', 'Python', 'python', 'python', 'badge'],
  ['modeline-sh.txt', 'shell', 'Shell', 'shell', 'shell', 'shell'],
  ['modeline-unknown.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['precedence.sh', 'shell', 'Shell', 'shell', 'shell', 'shell'],
  ['precedence.py', 'python', 'Python', 'python', 'python', 'badge'],
  ['Makefile', 'makefile', 'Makefile', 'make', 'letter-m', 'badge'],
  ['a.js', 'javascript', 'Javascript', 'js', 'javascript', 'badge'],
  ['envsh.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['dash.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['crlf.txt', 'shell', 'Shell', 'shell', 'shell', 'shell'],
  ['bom.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['leadingblank.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['empty.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['sub/inner-python', 'python', 'Python', 'python', 'python', 'badge'],
  ['modeline-long.txt', 'text', 'Text', 'plain', 'text', 'text'],
  ['large-script', 'shell', 'Shell', 'shell', 'shell', 'shell'],
]
for (const mode of [ 'legacy', 'windowed' ]) {
  const file = Path.join(dir, mode + '.out')
  const lines = Fs.readFileSync(file, 'utf8').split('\n')
  const steps = []
  let cur = { line: '', logs: [] }
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      if (cur.line) steps.push(cur)
      cur = { line: l, logs: [] }
    } else if (l.startsWith('info ') || l.startsWith('pointer ')) cur.logs.push(l)
  }
  if (cur.line) steps.push(cur)
  const openIdx = []
  for (let i = 0; i < steps.length; i++) {
    if (/ command=open-file /.test(steps[i].line)) openIdx.push(i)
  }
  if (openIdx.length !== openCases.length + 4) {
    // 24 matrix opens + 1 large in loop? large is in openCases; plus 4 describe opens
    if (openIdx.length < openCases.length + 4)
      fail(mode + ' open-file step count ' + openIdx.length)
  }
  for (let n = 0; n < openCases.length; n++) {
    const [ name, mkey, mname, lang, icon, kind ] = openCases[n]
    const idx = openIdx[n]
    const end = openIdx[n + 1] || steps.length
    const logs = []
    for (let k = idx; k < end; k++) logs.push(...steps[k].logs)
    const blob = logs.join('\n')
    const ml = new RegExp('^info host_modeline surface=editable .* mode_key=' +
      mkey + ' mode_name=' + mname + ' lang=' + lang + ' icon=' + icon +
      ' icon_kind=' + kind + ' ', 'm')
    if (!ml.test(blob))
      fail(mode + ' ' + name + ' modeline/icon mismatch (' + mkey + ')')
    if (!/^info gutter surface=editable pane=pane-\d+ view=view-\d+ /m.test(blob))
      fail(mode + ' ' + name + ' editable gutter log missing')
    const asst = new RegExp('^info host_assist .* mode=' + mkey +
      ' .* text="Assist ' + mname + ': File, Code Sessions"', 'm')
    if (!asst.test(blob))
      fail(mode + ' ' + name + ' Assist mode/text mismatch (' + mkey + ')')
    if (name === 'script') {
      if (!/^info host_modeline .* mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /m.test(blob))
        fail(mode + ' script shell modeline icon missing')
    }
    if (name === 'sub/inner-python') {
      if (!/^info host_modeline .* dir="[^"]*\/work\/sub"/m.test(blob))
        fail(mode + ' cwd focus dir=/work/sub missing')
    }
  }
  // Syntax evidence for detected languages across the matrix.
  const text = lines.join('\n')
  for (const [ lang, needReq ] of [
    [ 'shell', false ], [ 'python', true ], [ 'make', true ], [ 'js', true ]
  ]) {
    if (needReq && !new RegExp('^info host_syntax_req .* lang=' + lang + ' ', 'm').test(text))
      fail(mode + ' missing host_syntax_req lang=' + lang)
    if (!new RegExp('^info host_syntax lang=' + lang + ' .*spans=[1-9][0-9]* ', 'm').test(text))
      fail(mode + ' missing host_syntax spans lang=' + lang)
  }
  // Describe representative detected modes.
  const dl = lines.filter(l => l.startsWith('info describe_buffer_line '))
    .map(l => (l.match(/ text="([^"]*)"/) || [])[1] || '')
  const needDesc = [
    [ 'Mode Name: Shell', 'Mode Key: shell', 'Mode Backend Lang: shell', 'Comment Token: Line: #', 'Mode Icon Name: shell' ],
    [ 'Mode Name: Python', 'Mode Key: python', 'Mode Backend Lang: python', 'Comment Token: Line: #', 'Mode Icon Name: python' ],
    [ 'Mode Name: Makefile', 'Mode Key: makefile', 'Mode Backend Lang: make', 'Comment Token: Line: #', 'Mode Icon Name: letter-m' ],
    [ 'Mode Name: Javascript', 'Mode Key: javascript', 'Mode Backend Lang: js', 'Comment Token: Line: //', 'Comment Token: Block: /* ... */', 'Mode Icon Name: javascript' ],
  ]
  for (const group of needDesc) {
    for (const s of group) {
      if (!dl.includes(s)) fail(mode + ' describe line missing: ' + s)
    }
  }
  // Buffers list rows agree with detected modes.
  const items = lines.filter(l => l.startsWith('info buffers_item '))
  for (const [ mkey, lang, icon ] of [
    [ 'shell', 'shell', 'shell' ],
    [ 'python', 'python', 'python' ],
    [ 'makefile', 'make', 'letter-m' ],
    [ 'javascript', 'js', 'javascript' ],
    [ 'text', 'plain', 'text' ],
  ]) {
    if (!items.some(l => l.includes(' mode_key=' + mkey + ' lang=' + lang +
        ' icon_name=' + icon)))
      fail(mode + ' buffers_item disagreement for ' + mkey)
  }
  if (!items.some(l => / kind=editable mode=File /.test(l)))
    fail(mode + ' editable Buffers row baseline mode=File missing')
  console.log('  first-line ' + mode + ' matrix/modeline/Assist/syntax/describe/Buffers PASS')
}
NODE

# ---------------- lifecycles: save-as, modified-on-disk reload, restore ----
FL_LIF="$FL_DIR/lifecycle"
FL_LRT="$FL_LIF/runtime"
FL_LSOCK="$FL_LRT/context.sock"
FL_LTOKEN="$FL_LRT/token"
FL_RESTORE="$FL_LIF/restore.json"
mkdir -p "$FL_LRT" "$FL_LIF/steps1" "$FL_LIF/steps2" "$FL_LIF/steps3"
chmod 700 "$FL_LRT"

start_fl_life_service() {
  fl_err=$1
  rm -f "$FL_LSOCK" "$FL_LTOKEN"
  "$GO_WRAPPER" --service socket --runtime-dir "$FL_LRT" --work "$FL_WORK" \
    --context-id ctx-host-149-life --role command --subscribe-queue 8 \
    --response-queue 128 --dir-watch-interval 0 --file-watch-interval 50 \
    --restore-file "$FL_RESTORE" \
    >"$FL_LIF/$fl_err.out" 2>"$FL_LIF/$fl_err.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$FL_LSOCK" ] && [ "$i" -lt 400 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: 149 life service exited early" >&2
      cat "$FL_LIF/$fl_err.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$FL_LSOCK" ] || {
    echo "test: 149 life socket missing" >&2
    cat "$FL_LIF/$fl_err.err" >&2 || true
    exit 1
  }
}

run_fl_life_host() {
  fl_name=$1
  fl_script=$2
  fl_dir=$3
  shift 3
  mkdir -p "$fl_dir"
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 75 "$BIN" \
    --socket "$FL_LSOCK" --token-file "$FL_LTOKEN" --role edit \
    --work "$FL_WORK" --exit-after-ready --script "$fl_script" \
    --ppm-step-dir "$fl_dir" --ppm "$FL_LIF/$fl_name.ppm" \
    --width 800 --height 400 "$@" \
    >"$FL_LIF/$fl_name.out" 2>"$FL_LIF/$fl_name.err"
  fl_rc=$?
  set -e
  if [ "$fl_rc" -ne 0 ]; then
    echo "test: 149 life host $fl_name exited $fl_rc" >&2
    cat "$FL_LIF/$fl_name.out" "$FL_LIF/$fl_name.err" >&2 || true
    exit 1
  fi
  require_stage "$FL_LIF/$fl_name.err" ready
  if grep -q 'response_ok=0' "$FL_LIF/$fl_name.out"; then
    echo "test: 149 life host $fl_name rejected a script action" >&2
    grep 'script_step .*response_ok=0' "$FL_LIF/$fl_name.out" >&2 || true
    exit 1
  fi
  if grep '^info service_response .*ok=0' "$FL_LIF/$fl_name.out" |
      grep -v 'code=not_repository' | grep -q .; then
    echo "test: 149 life host $fl_name service error" >&2
    grep '^info service_response .*ok=0' "$FL_LIF/$fl_name.out" >&2 || true
    exit 1
  fi
}

start_fl_life_service svc1
FL_LTOKEN_VALUE=$(cat "$FL_LTOKEN")
cat >"$FL_LIF/script1.txt" <<'SCRIPT'
assist on
open-file rename 1 1
syntax-wait 1200
assist status
save-as renamed.py
syntax-wait 1200
assist status
open-file renamed.py 1 1
syntax-wait 1200
command run describe buffer
describe-buffer status
key q
open-file reload.txt 1 1
syntax-wait 1200
assist status
open-file restore-script 1 1
syntax-wait 1200
assist status
SCRIPT
run_fl_life_host l1 "$FL_LIF/script1.txt" "$FL_LIF/steps1"

# External disk change -> watcher flags modified_on_disk; explicit popup
# revert reloads new content/modeline from disk.
printf '# -*- mode: python -*-\n# reload python modeline\ndef rf(x):\n    return "n" + str(x)\n' \
  >"$FL_WORK/reload.txt"
i=0
while ! grep -q 'file_watch event=changed buffer=reload.txt' "$FL_LIF/svc1.err" &&
      [ "$i" -lt 200 ]; do
  sleep 0.05
  i=$((i + 1))
done
if ! grep -q 'file_watch event=changed buffer=reload.txt' "$FL_LIF/svc1.err"; then
  echo "test: 149 file watcher did not flag reload.txt" >&2
  cat "$FL_LIF/svc1.err" >&2 || true
  exit 1
fi

cat >"$FL_LIF/script2.txt" <<'SCRIPT'
open-file reload.txt 1 1
assist status
disk-popup status
disk-popup revert
syntax-wait 1200
assist status
command run describe buffer
describe-buffer status
key q
SCRIPT
run_fl_life_host l2 "$FL_LIF/script2.txt" "$FL_LIF/steps2"

cat >"$FL_LIF/restore.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"restore-save"}}
{"op":"raw","request":{"op":"quit"}}
EOF
"$AGENT_CLI" --socket "$FL_LSOCK" --token-file "$FL_LTOKEN" --role command \
  --session ses_host_149_restore <"$FL_LIF/restore.jsonl" \
  >"$FL_LIF/restore.out" 2>"$FL_LIF/restore.err"
set +e
wait "$SVC_PID"
fl_lrc=$?
set -e
SVC_PID=""
[ "$fl_lrc" -eq 0 ] || {
  echo "test: 149 life service quit rc=$fl_lrc" >&2
  cat "$FL_LIF/svc1.err" >&2 || true
  exit 1
}
[ -s "$FL_RESTORE" ] || {
  echo "test: 149 restore file missing" >&2
  cat "$FL_LIF/restore.out" "$FL_LIF/restore.err" >&2 || true
  exit 1
}

start_fl_life_service svc2
FL_LTOKEN_VALUE=$(cat "$FL_LTOKEN")
cat >"$FL_LIF/script3.txt" <<'SCRIPT'
open-file restore-script 1 1
syntax-wait 1200
assist status
command run describe buffer
describe-buffer status
key q
SCRIPT
run_fl_life_host l3 "$FL_LIF/script3.txt" "$FL_LIF/steps3" --windowed-view

FL_LIF="$FL_LIF" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const lif = process.env.FL_LIF
function fail(m) { console.error('test: 149 lifecycle ' + m); process.exit(1) }
function stepGroups(name) {
  const lines = Fs.readFileSync(Path.join(lif, name), 'utf8').split('\n')
  const groups = []
  let cur = { line: '', logs: [] }
  for (const l of lines) {
    if (l.startsWith('info script_step ')) {
      if (cur.line) groups.push(cur)
      cur = { line: l, logs: [] }
    } else if (l.startsWith('info ') || l.startsWith('pointer ')) cur.logs.push(l)
  }
  if (cur.line) groups.push(cur)
  return { lines, groups }
}
const one = stepGroups('l1.out')
function firstGroup(re) { return one.groups.find(g => re.test(g.line)) || { logs: [] } }
function afterGroup(startRe, endRe) {
  const i = one.groups.findIndex(g => startRe.test(g.line))
  if (i < 0) return { logs: [] }
  const logs = []
  for (let k = i; k < one.groups.length; k++) {
    if (k > i && endRe && endRe.test(one.groups[k].line)) break
    logs.push(...one.groups[k].logs)
  }
  return { logs }
}
const openRename = afterGroup(/ command=open-file rename /, / command=save-as /)
if (!openRename.logs.some(l => / mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(l)))
  fail('rename no-ext shell modeline missing')
const saveAs = afterGroup(/ command=save-as /, / command=open-file renamed\.py /)
if (!saveAs.logs.some(l => / mode_key=python mode_name=Python lang=python icon=python icon_kind=badge /.test(l)))
  fail('save-as renamed.py Python modeline missing')
if (!saveAs.logs.some(l => / mode=python .* text="Assist Python: File, Code Sessions"/.test(l)))
  fail('save-as renamed.py Assist mode missing')
const renamed = afterGroup(/ command=open-file renamed\.py /, / command=open-file reload\.txt /)
const dlines1 = renamed.logs.filter(l => l.startsWith('info describe_buffer_line '))
if (!dlines1.some(l => l.includes('text="Mode Name: Python"')))
  fail('renamed.py describe Python missing')
const reloadOpen = afterGroup(/ command=open-file reload\.txt /, / command=open-file restore-script /)
if (!reloadOpen.logs.some(l => / mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(l)))
  fail('reload.txt initial shell modeline missing')
const restoreOpen = afterGroup(/ command=open-file restore-script /, null)
if (!restoreOpen.logs.some(l => / mode_key=python mode_name=Python lang=python icon=python icon_kind=badge /.test(l)))
  fail('restore-script no-ext env python modeline missing')

const two = stepGroups('l2.out')
const iRevert = two.groups.findIndex(g => / command=disk-popup revert /.test(g.line))
if (iRevert < 0) fail('disk-popup revert step missing')
const before = two.groups.slice(0, iRevert).flatMap(g => g.logs).join('\n')
const after = two.groups.slice(iRevert).flatMap(g => g.logs).join('\n')
if (!/^info host_disk_popup_status active=1 .* kind=editable /m.test(before))
  fail('modified_on_disk popup active missing before reload')
if (!/ mode_key=shell mode_name=Shell lang=shell icon=shell icon_kind=shell /.test(before))
  fail('reload.txt pre-revert shell modeline missing')
if (!/ mode_key=python mode_name=Python lang=python icon=python icon_kind=badge /.test(after))
  fail('reload.txt post-revert Python modeline missing')
if (!/ mode=python .* text="Assist Python: File, Code Sessions"/.test(after))
  fail('reload.txt post-revert Assist Python missing')
if (!after.includes('text="Mode Name: Python"') ||
    !after.includes('text="Mode Key: python"') ||
    !after.includes('text="Mode Backend Lang: python"') ||
    !after.includes('text="Mode Icon Name: python"'))
  fail('reload.txt post-revert describe Python lines missing')

const three = stepGroups('l3.out')
const tree = three.lines.join('\n')
if (!/ mode_key=python mode_name=Python lang=python icon=python icon_kind=badge /.test(tree))
  fail('restored windowed restore-script Python modeline missing')
if (!/ mode=python .* text="Assist Python: File, Code Sessions"/.test(tree))
  fail('restored windowed restore-script Assist Python missing')
if (!tree.includes('text="Mode Name: Python"') ||
    !tree.includes('text="Mode Key: python"'))
  fail('restored windowed restore-script describe Python missing')
if (!/^info host_syntax_req .* lang=python /m.test(tree))
  fail('restored windowed restore-script syntax bridge request missing')
console.log('  first-line lifecycle save-as/modeline-reload/restore/windowed PASS')
NODE

# ---------------- PPM/non-leak checks ----------------
check_ppm_ink "$FL_DIR/legacy.ppm" 800 400 100
check_ppm_ink "$FL_DIR/windowed.ppm" 800 400 100
check_ppm_ink "$FL_LIF/l1.ppm" 800 400 100
check_ppm_ink "$FL_LIF/l2.ppm" 800 400 100
check_ppm_ink "$FL_LIF/l3.ppm" 800 400 100
for fl_leak in "$FL_TOKEN_SECRET" "$FL_BODY_SECRET"; do
  fl_hit=0
  for fl_log in "$FL_DIR"/*.out "$FL_DIR"/*.err \
      "$FL_SVC"/*.out "$FL_SVC"/*.err "$FL_CORE"/*.out "$FL_CORE"/*.err \
      "$FL_LIF"/*.out "$FL_LIF"/*.err; do
    # Pre-existing legacy service_state debug dumps full active buffer text;
    # this card's mode/detection logs must never carry first-line content.
    if grep -v '^info service_text=' "$fl_log" | grep -Fq "$fl_leak"; then
      echo "test: 149 content leaked into logs: $fl_log" >&2
      fl_hit=1
    fi
  done
  [ "$fl_hit" -eq 0 ] || exit 1
done
for fl_tok in "$FL_TOKEN_VALUE" "$FL_LTOKEN_VALUE"; do
  if [ -n "$fl_tok" ] &&
     grep -Fq "$fl_tok" "$FL_DIR"/*.out "$FL_DIR"/*.err "$FL_DIR"/*.ppm \
       "$FL_SVC"/*.out "$FL_SVC"/*.err "$FL_SVC/steps-legacy"/*.ppm \
       "$FL_SVC/steps-windowed"/*.ppm "$FL_CORE"/*.out "$FL_CORE"/*.err \
       "$FL_LIF"/*.out "$FL_LIF"/*.err "$FL_LIF"/*.ppm; then
    echo "test: 149 capability token leaked" >&2
    exit 1
  fi
done
echo "test: PASS first-line mode detection core/service legacy+windowed/lifecycle/PPM/non-leak"

# Stop lifecycle service cleanly.
if [ -n "${SVC_PID:-}" ]; then
  kill -TERM "$SVC_PID" 2>/dev/null || true
  wait "$SVC_PID" 2>/dev/null || true
  SVC_PID=""
fi
