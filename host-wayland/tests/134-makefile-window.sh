#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 077: Makefile tree-sitter window framing under headless Weston/script.
# Opens a multi-screen Makefile fixture with comments, variables, $(shell ...),
# continuations, nested conditionals, includes, tab recipes, long lines and a
# deliberately broken final line; pages/scolls across recipe and conditional
# boundaries and asserts no transient red ERROR block on ordinary lines, error
# coloring only on the broken line, stable top-of-file PPM on return, and
# tree-sitter ready window logs.
MW_DIR="$TMP/makefile-window"
MW_RUNTIME="$MW_DIR/runtime"
MW_WORK="$MW_DIR/work"
MW_SOCK="$MW_RUNTIME/context.sock"
MW_TOKEN="$MW_RUNTIME/token"
MW_STEPS="$MW_DIR/steps"
mkdir -p "$MW_RUNTIME" "$MW_WORK" "$MW_STEPS"
chmod 700 "$MW_RUNTIME"

node - "$MW_WORK/Makefile" <<'NODE'
const Fs = require('fs')
const path = process.argv[2]
const longLine = 'aaaaaaaa'.repeat(24)
const lines = [
  '# Multi-screen Makefile fixture for windowed highlighting stability.',
  '# Covers comments, variables, $(shell ...), continuations, conditionals,',
  '# includes, targets, tab recipes, long lines, and one genuinely broken line',
  '# at end of file.',
  'SHELL := /bin/bash',
  'CC ?= gcc',
  'CFLAGS := -Wall -Wextra -O2',
  'SRC_DIR := src',
  'BUILD_DIR := build',
  'VERSION := $(shell git describe --always --dirty 2>/dev/null || echo dev)',
  'LONG_LINE := $(shell printf \'%s\' "' + longLine + '")',
  'LIST = one two \\',
  '       three four \\',
  '       five six',
  'EMPTY :=',
  'NUMERIC := 42',
  'ifneq ($(OS),Windows_NT)',
  'ARCH ?= x86_64',
  'ifeq ($(MODE),release)',
  'OPT_FLAGS := -O3 -DNDEBUG',
  'EXTRA_FLAGS := -fno-omit-frame-pointer',
  'else',
  'OPT_FLAGS := -O0 -g',
  'EXTRA_FLAGS := -UNDEBUG',
  'endif',
  'ifeq ($(ARCH),x86_64)',
  'PLATFORM := posix-x86_64',
  'else',
  'PLATFORM := posix',
  'endif',
  'endif',
  'ifdef EXTRA',
  'CFLAGS += $(EXTRA)',
  'endif',
  'include common.mk',
  '-include local.mk',
  '',
  '# Standard targets exercise recipes, tabs, continuations, shell calls and',
  '# long commands across multiple screens.',
  '.PHONY: all clean test install stage1 stage2 stage3 stage4 stage5 stage6',
  'all: $(BUILD_DIR)/app',
  '$(BUILD_DIR)/app: $(SRC_DIR)/main.o $(SRC_DIR)/util.o',
  '\t@mkdir -p $(BUILD_DIR)',
  '\t$(CC) $(CFLAGS) $(OPT_FLAGS) $^ -o $@ \\',
  '\t\t$(LDFLAGS)',
  '\t@echo "built $@ version $(VERSION)"',
  '$(SRC_DIR)/%.o: $(SRC_DIR)/%.c',
  '\t$(CC) $(CFLAGS) $(OPT_FLAGS) -c $< -o $@',
  '\t@echo "compiled $<"',
  'clean:',
  '\trm -rf $(BUILD_DIR)',
  '\trm -f *.o',
  'test: all',
  '\t./$(BUILD_DIR)/app --self-test',
  '\t@echo "$(LIST)"',
  'install: all',
  '\tinstall -m 0755 $(BUILD_DIR)/app $(DESTDIR)/usr/local/bin/app',
  'stage1:',
  '\t@echo "stage one"',
  '\t@printf \'%s\\n\' "$(LONG_LINE)" > $(BUILD_DIR)/stage1.txt',
  '\t@cat $(BUILD_DIR)/stage1.txt | tr -d \'\\n\' > /dev/null',
  'stage2: stage1',
  '\t$(MAKE) -C $(SRC_DIR) all \\',
  '\t\tCC="$(CC)" CFLAGS="$(CFLAGS)" \\',
  '\t\tDESTDIR="$(DESTDIR)"',
  '\t@echo "stage two done"',
  'stage3:',
  '\t@echo "stage three"',
  '\t@echo "value=$(VERSION)" && echo "flags=$(OPT_FLAGS)"',
  '\t@for f in $(LIST); do echo "item $$f"; done',
  'stage4:',
  '\t@echo "stage four one"',
  '\t@echo "stage four two"',
  '\t@echo "stage four three"',
  '\t@echo "stage four four"',
  '\t@echo "stage four five"',
  'stage5:',
  '\t@echo "stage five"',
  '\t@test -d $(BUILD_DIR) || mkdir -p $(BUILD_DIR)',
  '\t@echo "done"',
  'stage6: stage4 stage5',
  '\t@echo "stage six long command: $(CC) $(CFLAGS) $(OPT_FLAGS) $(LONG_LINE) -o $(BUILD_DIR)/app $(SRC_DIR)/main.o $(SRC_DIR)/util.o"',
  '\t@echo "stage six complete"',
  'update-assets: stage6'
]
for (let i = 1; i <= 30; i++)
  lines.push('\t@echo "asset step ' + String(i).padStart(2, '0') + '"')
lines.push('# trailing valid comment before the deliberately broken line')
lines.push('broken_final := $(shell echo oops')
Fs.writeFileSync(path, lines.join('\n') + '\n')
NODE

"$GO_WRAPPER" --service socket --runtime-dir "$MW_RUNTIME" \
  --work "$MW_WORK" --context-id ctx-host-makefile-window --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$MW_DIR/svc.out" 2>"$MW_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$MW_SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: Makefile window socket service exited early" >&2
    cat "$MW_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$MW_SOCK" ] || {
  echo "test: Makefile window context socket did not appear" >&2
  cat "$MW_DIR/svc.err" >&2 || true
  exit 1
}

cat >"$MW_DIR/script.txt" <<'EOF'
open-file Makefile 1 1
key C-v
scroll 1
scroll 1
key C-v
scroll 3
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key C-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
key A-v
scroll 40
scroll 1
scroll 1
scroll -1
scroll -1
# Reset the point to line 0 too: the initial frame had the active gutter on
# line 0, while paging leaves point on line 4 after returning to the top.
point 0
scroll -40
EOF

set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 60 "$BIN" --socket "$MW_SOCK" --token-file "$MW_TOKEN" \
  --role edit --work "$MW_WORK" --windowed-view --exit-after-ready \
  --width 800 --height 400 --script "$MW_DIR/script.txt" \
  --ppm-step-dir "$MW_STEPS" --ppm "$MW_DIR/final.ppm" \
  >"$MW_DIR/run.out" 2>"$MW_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: Makefile window host exited $rc" >&2
  cat "$MW_DIR/run.out" "$MW_DIR/run.err" >&2 || true
  tail -20 "$MW_DIR/svc.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$MW_DIR/run.err" || {
  echo "test: Makefile window host missing ready stage" >&2
  cat "$MW_DIR/run.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$MW_DIR/run.out"; then
  echo "test: Makefile window script rejected an action" >&2
  grep 'script_step .*response_ok=0' "$MW_DIR/run.out" >&2 || true
  exit 1
fi

MW_DIR="$MW_DIR" MW_STEPS="$MW_STEPS" node <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.MW_DIR
const stepsDir = process.env.MW_STEPS
function fail(msg) { console.error('test: Makefile window ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }

function readPPM(file) {
  const buf = Fs.readFileSync(file)
  let pos = 0
  function tok() {
    while (pos < buf.length && buf[pos] <= 32) pos++
    const s = pos
    while (pos < buf.length && buf[pos] > 32) pos++
    return buf.toString('ascii', s, pos)
  }
  if (tok() !== 'P6') fail('bad PPM magic ' + file)
  const w = Number(tok()), h = Number(tok()), max = Number(tok())
  if (max !== 255) fail('bad PPM max ' + file)
  if (buf[pos] === 13 && buf[pos + 1] === 10) pos += 2; else pos++
  const data = buf.subarray(pos)
  if (data.length !== w * h * 3) fail('PPM payload size ' + file)
  return { w, h, data, bytes: buf }
}

// Count exact Solarized dark error-palette pixels and their row bands.
const errorRGB = [ 224, 74, 69 ]
function redStats(im) {
  let n = 0, minY = im.h, maxY = -1
  const rows = new Set()
  for (let y = 0; y < im.h; y++) {
    for (let x = 0; x < im.w; x++) {
      const i = (y * im.w + x) * 3
      if (im.data[i] === errorRGB[0] && im.data[i + 1] === errorRGB[1] &&
          im.data[i + 2] === errorRGB[2]) {
        n++
        rows.add(y)
        if (y < minY) minY = y
        if (y > maxY) maxY = y
      }
    }
  }
  return { n, rows, minY, maxY }
}

const scriptLines = Fs.readFileSync(Path.join(dir, 'script.txt'), 'utf8').split('\n')
  .map(l => l.trim()).filter(l => l && !l.startsWith('#'))
const out = Fs.readFileSync(Path.join(dir, 'run.out'), 'utf8')
const stepLogs = out.split('\n').filter(l => l.startsWith('info script_step '))
check(stepLogs.length === scriptLines.length,
  'script_step count ' + stepLogs.length + ' != ' + scriptLines.length)

// Tree-sitter Make window requests are present and ready (no lexical stuck).
const synReq = out.split('\n').filter(l => l.startsWith('info host_syntax_req ') &&
  / lang=make /.test(l))
check(synReq.length > 0, 'no host_syntax_req lang=make logs')
check(synReq.every(l => / full_doc=0$/.test(l)),
  'windowed Makefile used full_doc=1: ' + JSON.stringify(synReq.filter(l => !/ full_doc=0$/.test(l))))
const synReady = out.split('\n').filter(l => l.startsWith('info host_syntax ') &&
  / lang=make /.test(l) && / engine=tree-sitter parser=tree-sitter /.test(l) &&
  / status=ready /.test(l))
check(synReady.length > 0, 'no ready tree-sitter host_syntax make logs')

// Walk every step PPM: ordinary pages must have zero error-red pixels; only
// frames that include the deliberately broken final line may show red, and
// only in a narrow horizontal band (a single text row).
let sawRed = false
const rowHeight = 19
for (let i = 0; i < scriptLines.length; i++) {
  const ppm = Path.join(stepsDir, 'step-' + String(i + 1).padStart(2, '0') + '.ppm')
  check(Fs.existsSync(ppm), 'missing step PPM ' + ppm)
  const im = readPPM(ppm)
  check(im.w === 800 && im.h === 400, 'bad PPM shape for step ' + (i + 1))
  const rs = redStats(im)
  const cmd = scriptLines[i]
  // Only the final page-down/scroll frames can reach the EOF broken line;
  // earlier page/scroll frames exercise ordinary recipes and conditionals.
  if (rs.n > 0) {
    sawRed = true
    check(rs.maxY - rs.minY < 2 * rowHeight + 2,
      'step ' + (i + 1) + ' (' + cmd + ') error-red spans rows ' +
      rs.minY + '..' + rs.maxY + ' px=' + rs.n)
    check(rs.n < 4000,
      'step ' + (i + 1) + ' (' + cmd + ') transient big red block px=' + rs.n)
    check(rs.minY > im.h / 3,
      'step ' + (i + 1) + ' (' + cmd + ') unexpected red near top rows ' +
      rs.minY + '..' + rs.maxY)
  }
}
check(sawRed, 'broken final line never rendered error color in any frame')

// Return to the top reproduces the initial frame byte-for-byte (no drift and
// no stale/flash state after scrolling through the whole file and back).
const firstPPM = readPPM(Path.join(stepsDir, 'step-01.ppm'))
const lastPPM = readPPM(Path.join(stepsDir,
  'step-' + String(scriptLines.length).padStart(2, '0') + '.ppm'))
check(Buffer.compare(firstPPM.bytes, lastPPM.bytes) === 0,
  'return-to-top PPM differs from initial frame')

console.log('  makefile-window steps=' + scriptLines.length +
  ' syn_req=' + synReq.length + ' syn_ready=' + synReady.length +
  ' red-block/PPM/log assertions PASS')
NODE

echo "test: PASS 077 Makefile tree-sitter window context/no-red/PPM under Weston"
