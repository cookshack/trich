#!/bin/sh
# weight: 4500 (runner scheduling hint)
set -eu

. "$(dirname "$0")/lib.sh"

# 160. Todo 125 uniform display/view-buffer loose standard: q bury, Space page
# down (except top main table where g/Space refresh), Backspace page up across top (main table, header geometry, boundaries,
# cursor/filter/sort preserved), Dir, Markdown, VC, Man, output, Samples,
# Options, Buffers, Describe Buffer, About, Describe Command, Messages; plus
# editable/prompt/y-n/overlay non-interference, PPM dark/light, and safe logs.

D_DIR="$TMP/display-keys"
D_RUNTIME="$D_DIR/runtime"
D_WORK="$D_DIR/work"
D_SOCK="$D_RUNTIME/context.sock"
D_TOKEN="$D_RUNTIME/token"
D_HOSTTOKEN="$D_RUNTIME/host-token"
D_STEPS="$D_DIR/steps"
D_FAKEBIN="$D_DIR/bin"
D_SAMPLES="$D_DIR/samples"
D_PROC="$D_DIR/procroot"
D_PROFILE="$D_DIR/profile.json"
D_SECRET="DISPLAY_KEYS_PROC_SECRET_DECOY"
mkdir -p "$D_RUNTIME" "$D_WORK/longdir" "$D_WORK/docs" "$D_STEPS" \
  "$D_FAKEBIN" "$D_SAMPLES"
chmod 700 "$D_RUNTIME"
: >"$D_DIR/empty.events.jsonl"

printf 'note body\n' >"$D_WORK/note.txt"
printf 'abc\n' >"$D_WORK/edit.txt"
printf 'delete me\n' >"$D_WORK/delete-me.txt"
i=1
while [ "$i" -le 45 ]; do
  printf 'entry %02d\n' "$i" >"$D_WORK/longdir/file-$(printf '%02d' "$i").txt"
  i=$((i + 1))
done
printf '# Long Markdown\n\n' >"$D_WORK/docs/long.md"
i=1
while [ "$i" -le 90 ]; do
  printf 'Paragraph %02d with [link](https://example.invalid/%02d) and text.\n\n' "$i" "$i" >>"$D_WORK/docs/long.md"
  i=$((i + 1))
done
i=1
: >"$D_WORK/vcfile.txt"
while [ "$i" -le 70 ]; do
  printf 'baseline vc line %02d\n' "$i" >>"$D_WORK/vcfile.txt"
  i=$((i + 1))
done
i=1
while [ "$i" -le 45 ]; do
  printf 'sample %02d\n' "$i" >"$D_SAMPLES/sample-$(printf '%02d' "$i").txt"
  i=$((i + 1))
done

cat >"$D_FAKEBIN/man" <<'MAN'
#!/bin/sh
isw=0
for a in "$@"; do
  [ "$a" = "-w" ] && isw=1
done
if [ "$isw" = 1 ]; then printf '/fake/man1/longpage.1.gz\n'; exit 0; fi
printf 'LONGPAGE(1)                      User Commands                     LONGPAGE(1)\n\n'
printf 'NAME\n       longpage - display keys man fixture\n\n'
i=1
while [ "$i" -le 40 ]; do
  printf 'SECTION %02d\n       body line %02d for paging and bury tests\n\n' "$i" "$i"
  i=$((i + 1))
done
MAN
chmod +x "$D_FAKEBIN/man"

cat >"$D_PROFILE" <<'JSON'
{"schema":"trich-init/v1","profile":"DisplayKeys","options":{"core.fontSize":16},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$D_PROFILE"

if command -v git >/dev/null 2>&1; then
  git -C "$D_WORK" init -q -b main
  git -C "$D_WORK" config user.name "Display Keys Test"
  git -C "$D_WORK" config user.email "display-keys@example.test"
  git -C "$D_WORK" add note.txt edit.txt delete-me.txt longdir docs vcfile.txt
  git -C "$D_WORK" commit -q -m "display keys baseline"
  i=1
  : >"$D_WORK/vcfile.txt"
  while [ "$i" -le 70 ]; do
    printf 'changed vc line %02d with display paging content\n' "$i" >>"$D_WORK/vcfile.txt"
    i=$((i + 1))
  done
else
  echo "test: 160 display keys requires git" >&2
  exit 1
fi

node "$ROOT/logic-go/fixtures/procfs/generate-large.mjs" "$D_PROC" 80

if ! command -v node >/dev/null 2>&1; then
  echo "test: 160 display keys requires node" >&2
  exit 1
fi

start_d_service() {
  : >"$D_DIR/svc.out"
  : >"$D_DIR/svc.err"
  PATH="$D_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
    --runtime-dir "$D_RUNTIME" --work "$D_WORK" \
    --context-id ctx-display-keys --role command \
    --profile-config "$D_PROFILE" \
    --subscribe-queue 8 --response-queue 64 \
    --dir-watch-interval 0 --file-watch-interval 0 \
    --proc-root "$D_PROC" --proc-tick-ms 1000 --proc-manual-tick \
    --opencode-fixture "$D_DIR/empty.events.jsonl" \
    >>"$D_DIR/svc.out" 2>>"$D_DIR/svc.err" &
  SVC_PID=$!
  i=0
  while [ ! -S "$D_SOCK" ] && [ "$i" -lt 500 ]; do
    if ! kill -0 "$SVC_PID" 2>/dev/null; then
      echo "test: display keys service exited early" >&2
      cat "$D_DIR/svc.err" >&2 || true
      exit 1
    fi
    sleep 0.02
    i=$((i + 1))
  done
  [ -S "$D_SOCK" ] || {
    echo "test: display keys socket missing" >&2
    cat "$D_DIR/svc.err" >&2 || true
    exit 1
  }
  D_TOKEN_VALUE=$(cat "$D_TOKEN")
}

stop_d_service() {
  if [ -n "${SVC_PID:-}" ]; then
    kill -TERM "$SVC_PID" 2>/dev/null || true
    wait "$SVC_PID" 2>/dev/null || true
    SVC_PID=""
  fi
}

run_d_host() {
  name=$1
  script=$2
  shift 2
  set +e
  PATH="$D_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" \
    WAYLAND_DISPLAY=wayland-test timeout 90 "$BIN" \
    --socket "$D_SOCK" --token-file "$D_TOKEN" \
    --host-token-file "$D_HOSTTOKEN" --role edit --work "$D_WORK" \
    --profile-config "$D_PROFILE" --samples-dir "$D_SAMPLES" \
    --exit-after-ready --windowed-view --script "$script" \
    --ppm-step-dir "$D_STEPS/$name" --ppm "$D_DIR/$name.ppm" "$@" \
    >"$D_DIR/$name.out" 2>"$D_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: display keys host $name exited $rc" >&2
    cat "$D_DIR/$name.out" "$D_DIR/$name.err" >&2 || true
    tail -30 "$D_DIR/svc.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$D_DIR/$name.err" || {
    echo "test: display keys host $name missing ready" >&2
    cat "$D_DIR/$name.err" >&2 || true
    exit 1
  }
  if grep -q 'response_ok=0' "$D_DIR/$name.out"; then
    echo "test: display keys host $name rejected script action" >&2
    grep 'script_step .*response_ok=0' "$D_DIR/$name.out" >&2 || true
    exit 1
  fi
}

start_d_service
MAIN_TOKEN_VALUE="$D_TOKEN_VALUE"
mkdir -p "$D_STEPS/main"
# Seed the persistent builtin Samples record through the documented service op.
printf '{"op":"hello"}\n{"op":"raw","request":{"op":"builtin","surface":"samples"}}\n' \
  >"$D_DIR/samples-open.jsonl"
"$AGENT_CLI" --socket "$D_SOCK" --token-file "$D_TOKEN" --role edit \
  --session ses_display_samples <"$D_DIR/samples-open.jsonl" \
  >"$D_DIR/samples-open.out" 2>"$D_DIR/samples-open.err"

cat >"$D_DIR/main.txt" <<'SCRIPT'
open-file note.txt 1 1
open-dir longdir
key Space
key Backspace
key q
command run top
top-tick
top-sort mem
top-filter proc-
top-select 5
key End
key Home
key Down
key Up
key C-n
key C-p
key j
key p
key g
key Space
key PageDown
key Backspace
SCRIPT
i=1
while [ "$i" -le 14 ]; do
  printf 'key PageDown\n' >>"$D_DIR/main.txt"
  i=$((i + 1))
done
i=1
while [ "$i" -le 14 ]; do
  printf 'key Backspace\n' >>"$D_DIR/main.txt"
  i=$((i + 1))
done
cat >>"$D_DIR/main.txt" <<'SCRIPT'
key PageDown
key Backspace
top-detail
key q
key q
open-markdown docs/long.md
key Space
key Backspace
key q
man open longpage
man wait 5000
key Space
key Backspace
key q
vc open diff
vc wait 5000
key Space
key Backspace
key q
command run shell command in buffer
text seq 1 80
key Enter
shell-wait 5000
key Space
key Backspace
key q
buffers open
buffers select Samples
buffers activate
key End
key Home
key n
key p
key Space
key Backspace
key q
key q
options open
key Space
key Backspace
key q
buffers open
key Space
key Backspace
key q
describe-buffer open
key Space
key Backspace
key q
about open
key Space
key Backspace
key q
command run test buf
key End
key Home
key Down
key Up
key Space
key Backspace
key q
SCRIPT
i=1
while [ "$i" -le 30 ]; do
  printf 'say display message line %02d\n' "$i" >>"$D_DIR/main.txt"
  i=$((i + 1))
done
cat >>"$D_DIR/main.txt" <<'SCRIPT'
messages open
key Home
key Space
key Backspace
key q
open-file edit.txt 1 1
key C-e
key Space
text Z
key Backspace
key Backspace
text Y
key C-x C-s
command run shell command in buffer
text echo
key Space
text hi
key Backspace
key Backspace
text o
key Escape
open-dir .
dir reveal delete-me.txt
key d
key Escape
key d
key y
SCRIPT
run_d_host main "$D_DIR/main.txt" --theme dark --size 16 --width 900 --height 440

# Buffer start/end bindings across every display/view surface: Home/A-< ->
# buffer start and End/A-> -> buffer end both as keys and as commands.
mkdir -p "$D_STEPS/edges"
cat >"$D_DIR/edges.txt" <<'SCRIPT'
open-file note.txt 1 1
command run top
top-tick
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
open-dir longdir
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
open-markdown docs/long.md
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
man open longpage
man wait 5000
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
vc open diff
vc wait 5000
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
command run shell command in buffer
text seq 1 80
key Enter
shell-wait 5000
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
buffers open
buffers select Samples
buffers activate
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
key q
options open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
buffers open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
describe-buffer open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
about open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
describe-command view about
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
command run test buf
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
ascii open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
ascii close
calendar open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
calendar close
command run cuts
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
cuts close
describe-key open
describe-key key q
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
describe-key close
SCRIPT
i=1
while [ "$i" -le 30 ]; do
  printf 'say edge message line %02d\n' "$i" >>"$D_DIR/edges.txt"
  i=$((i + 1))
done
cat >>"$D_DIR/edges.txt" <<'SCRIPT'
messages open
key End
key Home
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
key q
SCRIPT
run_d_host edges "$D_DIR/edges.txt" --theme dark --size 16 --width 900 --height 440

stop_d_service
# Separate fresh runtime/work/service for the single-buffer-top q no-op and
# small light window (no ring state carried over from the main matrix).
D_SMALL_RUNTIME="$D_DIR/small-runtime"
D_SMALL_WORK="$D_DIR/small-work"
D_SMALL_SOCK="$D_SMALL_RUNTIME/context.sock"
D_SMALL_TOKEN="$D_SMALL_RUNTIME/token"
D_SMALL_HOSTTOKEN="$D_SMALL_RUNTIME/host-token"
mkdir -p "$D_SMALL_RUNTIME" "$D_SMALL_WORK" "$D_STEPS/small"
chmod 700 "$D_SMALL_RUNTIME"
printf 'note body\n' >"$D_SMALL_WORK/note.txt"
PATH="$D_FAKEBIN:$PATH" "$GO_WRAPPER" --service socket \
  --runtime-dir "$D_SMALL_RUNTIME" --work "$D_SMALL_WORK" \
  --context-id ctx-display-keys-small --role command \
  --profile-config "$D_PROFILE" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --file-watch-interval 0 \
  --proc-root "$D_PROC" --proc-tick-ms 1000 --proc-manual-tick \
  --opencode-fixture "$D_DIR/empty.events.jsonl" \
  >"$D_DIR/small.svc.out" 2>"$D_DIR/small.svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D_SMALL_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: display keys small service exited early" >&2
    cat "$D_DIR/small.svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D_SMALL_SOCK" ] || {
  echo "test: display keys small socket missing" >&2
  cat "$D_DIR/small.svc.err" >&2 || true
  exit 1
}
SMALL_TOKEN_VALUE=$(cat "$D_SMALL_TOKEN")
cat >"$D_DIR/small.txt" <<'SCRIPT'
command run top
top-tick
focus view-0
key C-x
key k
describe-key open
describe-key key q
describe-key open
describe-key key Space
describe-key open
describe-key key g
describe-key open
describe-key key Backspace
describe-key open
describe-key key Home
describe-key open
describe-key key End
describe-key close
key q
open-file note.txt 1 1
describe-command view about
key Space
key Backspace
key q
SCRIPT
set +e
PATH="$D_FAKEBIN:$PATH" XDG_RUNTIME_DIR="$RUNTIME" \
  WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$D_SMALL_SOCK" --token-file "$D_SMALL_TOKEN" \
  --host-token-file "$D_SMALL_HOSTTOKEN" --role edit --work "$D_SMALL_WORK" \
  --profile-config "$D_PROFILE" --samples-dir "$D_SAMPLES" \
  --exit-after-ready --windowed-view --script "$D_DIR/small.txt" \
  --ppm-step-dir "$D_STEPS/small" --ppm "$D_DIR/small.ppm" \
  --theme light --size 18 --width 900 --height 180 \
  >"$D_DIR/small.out" 2>"$D_DIR/small.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: display keys host small exited $rc" >&2
  cat "$D_DIR/small.out" "$D_DIR/small.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D_DIR/small.err" || {
  echo "test: display keys host small missing ready" >&2
  cat "$D_DIR/small.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$D_DIR/small.out"; then
  echo "test: display keys host small rejected action" >&2
  grep 'script_step .*response_ok=0' "$D_DIR/small.out" >&2 || true
  exit 1
fi
stop_d_service

# Code buffers also use the display-buffer Space/Backspace page keys (Bred
# Code mode binds Space -> scroll down / Backspace -> scroll up), without
# taking over editable Space/Backspace.
D_CODE_RUNTIME="$D_DIR/code-runtime"
D_CODE_WORK="$D_DIR/code-work"
D_CODE_SOCK="$D_CODE_RUNTIME/context.sock"
D_CODE_TOKEN="$D_CODE_RUNTIME/token"
D_CODE_HOSTTOKEN="$D_CODE_RUNTIME/host-token"
mkdir -p "$D_CODE_RUNTIME" "$D_CODE_WORK" "$D_STEPS/code"
chmod 700 "$D_CODE_RUNTIME"
{
  printf '{"type":"server.connected","data":{}}\n'
  printf '{"type":"session.created","data":{"sessionID":"ses_main","title":"Display Code","agent":"build"}}\n'
  i=1
  while [ "$i" -le 90 ]; do
    printf '{"type":"session.synthetic","data":{"sessionID":"ses_main","text":"body","description":"code line %02d"}}\n' "$i"
    i=$((i + 1))
  done
} >"$D_DIR/code.events.jsonl"
"$GO_WRAPPER" --service socket --runtime-dir "$D_CODE_RUNTIME" \
  --work "$D_CODE_WORK" --context-id ctx-display-keys-code --role command \
  --profile-config "$D_PROFILE" --subscribe-queue 8 --response-queue 64 \
  --dir-watch-interval 0 --file-watch-interval 0 \
  --opencode-fixture "$D_DIR/code.events.jsonl" \
  >"$D_DIR/code.svc.out" 2>"$D_DIR/code.svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$D_CODE_SOCK" ] && [ "$i" -lt 500 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: display keys code service exited early" >&2
    cat "$D_DIR/code.svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$D_CODE_SOCK" ] || {
  echo "test: display keys code socket missing" >&2
  cat "$D_DIR/code.svc.err" >&2 || true
  exit 1
}
D_CODE_TOKEN_VALUE=$(cat "$D_CODE_TOKEN")
cat >"$D_DIR/code.txt" <<'SCRIPT'
focus ses_main
key Home
key Space
key Backspace
key Space
key Backspace
key A-<
key A->
command run buffer start
command run buffer end
key A-,
key A-.
command run top of pane
command run bottom of pane
describe-key open
describe-key key Space
describe-key open
describe-key key Backspace
describe-key open
describe-key key Home
describe-key open
describe-key key End
describe-key close
SCRIPT
set +e
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout 60 "$BIN" \
  --socket "$D_CODE_SOCK" --token-file "$D_CODE_TOKEN" \
  --host-token-file "$D_CODE_HOSTTOKEN" --role edit --work "$D_CODE_WORK" \
  --profile-config "$D_PROFILE" --exit-after-ready --script "$D_DIR/code.txt" \
  --ppm-step-dir "$D_STEPS/code" --ppm "$D_DIR/code.ppm" \
  --theme dark --size 16 --width 900 --height 440 \
  >"$D_DIR/code.out" 2>"$D_DIR/code.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: display keys host code exited $rc" >&2
  cat "$D_DIR/code.out" "$D_DIR/code.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$D_DIR/code.err" || {
  echo "test: display keys host code missing ready" >&2
  cat "$D_DIR/code.err" >&2 || true
  exit 1
}
if grep -q 'response_ok=0' "$D_DIR/code.out"; then
  echo "test: display keys host code rejected action" >&2
  grep 'script_step .*response_ok=0' "$D_DIR/code.out" >&2 || true
  exit 1
fi
stop_d_service

# ------------------------------------------------------------------ assertions
D_DIR="$D_DIR" D_STEPS="$D_STEPS" D_SECRET="$D_SECRET" \
D_TOKEN_VALUE="$D_TOKEN_VALUE" D_MAIN_TOKEN_VALUE="$MAIN_TOKEN_VALUE" \
D_SMALL_TOKEN_VALUE="$SMALL_TOKEN_VALUE" D_CODE_TOKEN_VALUE="$D_CODE_TOKEN_VALUE" \
node - <<'NODE'
const Fs = require('fs')
const Path = require('path')
const dir = process.env.D_DIR
const stepsDir = process.env.D_STEPS
function fail(m) { console.error('test: display keys ' + m); process.exit(1) }
function check(c, m) { if (!c) fail(m) }
function readLines(name) {
  return Fs.readFileSync(Path.join(dir, name), 'utf8').split('\n')
}
const mainLines = readLines('main.out')
const smallLines = readLines('small.out')
const codeLines = readLines('code.out')
const edgesLines = readLines('edges.out')
const mainText = mainLines.join('\n')
const smallText = smallLines.join('\n')
const codeText = codeLines.join('\n')
const edgesText = edgesLines.join('\n')
const allText = mainText + '\n' + smallText + '\n' + codeText + '\n' + edgesText

function parseSteps(lines) {
  const list = []
  const steps = {}
  let bucket = []
  for (const line of lines) {
    if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      const n = m ? Number(m[1]) : -1
      const cmdM = line.match(/command=(.*?) seq=/)
      const kindM = line.match(/active_kind=(\S+)/)
      const titleM = line.match(/active_title="([^"]*)"/)
      const seqM = line.match(/ seq=(\d+)/)
      const st = {
        line, logs: bucket, n,
        command: cmdM ? cmdM[1] : '',
        kind: kindM ? kindM[1] : '',
        title: titleM ? titleM[1] : '',
        seq: seqM ? Number(seqM[1]) : -1,
      }
      steps[n] = st
      list.push(st)
      bucket = []
    } else bucket.push(line)
  }
  return { list, steps }
}
const main = parseSteps(mainLines)
const small = parseSteps(smallLines)
function has(lines, re, desc) {
  if (!lines.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(lines.filter(l => /^info host_|^info service_processes|^info man_|^info vc_|^info options_|^info buffers_|^info describe|^info about_|^info messages_|^info window_request /.test(l)).slice(-25)))
}
function none(lines, re, desc) {
  if (lines.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re)
}

// Every display surface has q bury and Backspace page up; Space pages down
// except on the top main table where g/Space refresh and PageDown pages.
has(mainLines, /^info host_bury action=bury source=key ok=1 result=ok /, 'q bury host_bury')
has(mainLines, /^info host_dir_page action=down source=key seq=Space page=\d+ mode=half$/, 'Dir Space page down')
has(mainLines, /^info host_dir_page action=up source=key seq=Backspace page=\d+ mode=half$/, 'Dir Backspace page up')
has(mainLines, /^info host_scroll action=down source=key seq=Space page=\d+$/, 'display Space host_scroll')
has(mainLines, /^info host_scroll action=up source=key seq=Backspace page=\d+$/, 'display Backspace host_scroll')
has(mainLines, /^info man_scroll action=page-down delta=\d+ line_index=[1-9]\d* .* source=key$/, 'Man Space page down')
has(mainLines, /^info man_scroll action=page-up delta=-\d+ line_index=\d+ .* source=key$/, 'Man Backspace page up')
has(mainLines, /^info vc_scroll action=page-down .* source=key$/, 'VC Space page down')
has(mainLines, /^info vc_scroll action=page-up .* source=key$/, 'VC Backspace page up')
has(mainLines, /^info host_samples_scroll action=bottom source=key seq=End kind=samples .* moved=1 /, 'Samples End bottom')
has(mainLines, /^info host_samples_scroll action=top source=key seq=Home kind=samples .* moved=1 /, 'Samples Home top')
has(mainLines, /^info host_samples_scroll action=line-down source=key seq=n kind=samples .* moved=1 /, 'Samples n line down')
has(mainLines, /^info host_samples_scroll action=line-up source=key seq=p kind=samples .* moved=1 /, 'Samples p line up')
has(mainLines, /^info host_samples_scroll action=down source=key seq=Space kind=samples .* moved=1 /, 'Samples Space page down')
has(mainLines, /^info host_samples_scroll action=up source=key seq=Backspace kind=samples .* moved=1 /, 'Samples Backspace page up')
has(mainLines, /^info test_buf_scroll action=scroll .* moved=1 source=key/, 'Test Buf usual scroll keys')
has(mainLines, /^info test_buf_close action=bury .*source=key/, 'Test Buf q bury')
has(mainLines, /^info options_select .* action=page-down source=key$/, 'Options Space page down')
has(mainLines, /^info options_select .* action=page-up source=key$/, 'Options Backspace page up')
has(mainLines, /^info buffers_select .* action=page-down source=key$/, 'Buffers Space page down')
has(mainLines, /^info buffers_select .* action=page-up source=key$/, 'Buffers Backspace page up')
has(mainLines, /^info describe_buffer_scroll action=scroll delta=\d+ .* moved=1 source=key$/, 'Describe Buffer Space page down')
has(mainLines, /^info describe_buffer_scroll action=scroll delta=-\d+ .* moved=1 source=key$/, 'Describe Buffer Backspace page up')
has(mainLines, /^info about_scroll action=scroll delta=\d+ .* moved=1 source=key$/, 'About Space page down')
has(mainLines, /^info about_scroll action=scroll delta=-\d+ .* moved=1 source=key$/, 'About Backspace page up')
has(mainLines, /^info messages_scroll action=down .* moved=1 source=key$/, 'Messages Space page down')
has(mainLines, /^info messages_scroll action=up .* moved=1 source=key$/, 'Messages Backspace page up')
has(mainLines, /^info host_scroll action=down source=key seq=Space page=\d+$/, 'Markdown/output Space')
has(codeLines, /^info host_scroll action=down source=key seq=Space page=\d+$/, 'Code Space page down')
has(codeLines, /^info host_scroll action=up source=key seq=Backspace page=\d+$/, 'Code Backspace page up')
has(codeLines, /^info describe_key key="Space" command="scroll down" .* mode=code found=1$/, 'describe-key Code Space page down')
has(codeLines, /^info describe_key key="Backspace" command="scroll up" .* mode=code found=1$/, 'describe-key Code Backspace page up')
has(smallLines, /^info describe_key key="q" command="bury" .* mode=processes found=1$/, 'describe-key top q bury')
has(smallLines, /^info describe_key key="Space" command="top refresh" desc="Refresh the process table now" context="service" mode=processes found=1$/, 'describe-key top Space refresh')
has(smallLines, /^info describe_key key="g" command="top refresh" desc="Refresh the process table now" context="service" mode=processes found=1$/, 'describe-key top g refresh')
has(smallLines, /^info describe_key key="Backspace" command="scroll up" .* mode=processes found=1$/, 'describe-key top Backspace page up')
has(smallLines, /^info describe_key key="Home" command="buffer start" .* mode=processes found=1$/, 'describe-key top Home buffer start')
has(smallLines, /^info describe_key key="End" command="buffer end" .* mode=processes found=1$/, 'describe-key top End buffer end')
has(smallLines, /^info describe_command_scroll action=scroll delta=\d+ .* moved=1 source=key$/, 'Describe Command Space page down')
has(smallLines, /^info describe_command_scroll action=scroll delta=-\d+ .* moved=1 source=key$/, 'Describe Command Backspace page up')
has(codeLines, /^info describe_key key="Home" command="buffer start" .* mode=code found=1$/, 'describe-key Code Home buffer start')
has(codeLines, /^info describe_key key="End" command="buffer end" .* mode=code found=1$/, 'describe-key Code End buffer end')
has(codeLines, /^info host_command kind=execute command="buffer start" source=direct .* ok=1 /, 'Code command buffer start')
has(codeLines, /^info host_command kind=execute command="buffer end" source=direct .* ok=1 /, 'Code command buffer end')

// Buffer start/end bindings on every display/view surface in the edges run.
const edgeStarts = edgesLines.filter(l => /^info host_command kind=execute command="buffer start" source=direct .* ok=1 /.test(l))
const edgeEnds = edgesLines.filter(l => /^info host_command kind=execute command="buffer end" source=direct .* ok=1 /.test(l))
check(edgeStarts.length >= 18 && edgeEnds.length >= 18,
  'display edge command counts start=' + edgeStarts.length + ' end=' + edgeEnds.length)
none(edgesLines, /^info host_command .*command="buffer (start|end)" .*ok=0/, 'display view rejected buffer start/end command')
none(edgesLines, /^info host_key_empty .*seq="(Home|End|A-<|A->)"/, 'display view left buffer start/end key unbound')
has(edgesLines, /^info host_processes_scroll action=top source=direct seq=A-< kind=processes /, 'top command buffer start edge')
has(edgesLines, /^info host_processes_scroll action=bottom source=direct seq=A-> kind=processes /, 'top command buffer end edge')
has(edgesLines, /^info vc_scroll action=bottom .* source=direct$/, 'VC command buffer end edge')
has(edgesLines, /^info options_select .* action=home source=key$/, 'Options Home edge')
has(edgesLines, /^info options_select .* action=end source=key$/, 'Options End edge')
has(edgesLines, /^info buffers_select .* action=home source=key$/, 'Buffers Home edge')
has(edgesLines, /^info buffers_select .* action=end source=key$/, 'Buffers End edge')

// top/bottom of pane (A-, / A-.) bindings on every display/view surface:
// cursor/list views move cursor to first/last visible line/row; scroll-only
// views accept the key/command as a structured no-op.
const paneEdges = edgesLines.filter(l => /^info host_pane_edge action=(top|bottom) key=A-(,|\.) source=(key|direct) context=service mode=\S+ display=1 result=(ok|noop)( reason=no_cursor)? no_mutation=1$/.test(l))
check(paneEdges.length >= 48, 'display pane-edge header count ' + paneEdges.length)
none(edgesLines, /^info host_key_empty .*seq="A-(,|\.)"/, 'display view left A-,/A-. unbound')
none(edgesLines, /^info host_command .*command="(top|bottom) of pane" .*result=context_mismatch/, 'display view rejected top/bottom of pane command')
for (const mode of ['vc', 'options', 'buffers', 'markdown', 'man', 'about'])
  if (!paneEdges.some(l => l.includes(' mode=' + mode + ' ')))
    fail('missing display pane-edge log for mode ' + mode)
has(edgesLines, /^info host_pane_edge action=top key=A-, source=key context=service mode=vc display=1 result=ok no_mutation=1$/, 'VC top of pane key')
has(edgesLines, /^info host_pane_edge action=bottom key=A-\. source=direct context=service mode=vc display=1 result=ok no_mutation=1$/, 'VC bottom of pane command')
has(edgesLines, /^info host_pane_edge action=top key=A-, source=key context=service mode=processes display=1 result=ok no_mutation=1$/, 'top processes pane-edge key')
has(edgesLines, /^info host_pane_edge action=top key=A-, source=key context=service mode=markdown display=1 result=noop reason=no_cursor no_mutation=1$/, 'Markdown pane-edge no-op')
has(edgesLines, /^info options_select .* action=top-of-pane source=key$/, 'Options top of pane')
has(edgesLines, /^info buffers_select .* action=bottom-of-pane source=direct$/, 'Buffers bottom of pane command')

// Top main table paging: bounded at top/bottom, cursor/filter/sort preserved.
const procScrolls = mainLines.filter(l => /^info host_processes_scroll /.test(l))
check(procScrolls.length >= 28, 'top process page log count ' + procScrolls.length)
check(procScrolls.some(l => /^info host_processes_scroll action=bottom source=key seq=End kind=processes .*moved=1 /.test(l)),
  'top End bottom missing')
check(procScrolls.some(l => /^info host_processes_scroll action=top source=key seq=Home kind=processes .*moved=1 /.test(l)),
  'top Home top missing')
check(procScrolls.some(l => /^info host_processes_scroll action=down source=key seq=PageDown kind=processes .*moved=1 /.test(l)),
  'top PageDown move down missing')
check(procScrolls.some(l => /^info host_processes_scroll action=up source=key seq=Backspace kind=processes .*moved=1 /.test(l)),
  'top Backspace move up missing')
// Down/Up/C-n/C-p/j move the selected process row first (same as n/p) and
// scroll only when needed; top must not viewport-line-scroll on those keys.
const procMoves = mainLines.filter(l => /^info host_processes action=move source=key ok=1 response_ok=1 /.test(l))
check(procMoves.length >= 5, 'top cursor-move key count ' + procMoves.length)
check(!procScrolls.some(l => /^info host_processes_scroll action=line-(down|up) source=key seq=(Down|Up|C-n|C-p|j) /.test(l)),
  'top Down/Up/C-n/C-p/j viewport-line-scrolled instead of moving cursor')
check(!mainLines.some(l => /^info host_processes_scroll .* seq=Space /.test(l)),
  'top Space must refresh, not page scroll')
check(mainLines.some(l => /^info host_processes action=refresh source=key ok=1 response_ok=1 /.test(l)),
  'top key refresh action missing')
// No tab bar (todo 157) and no top pane modeline: full pane height gives
// host table_rows (14); bottom paging clamps at wire row_start max 66 and
// reports clamped=1.
check(procScrolls.some(l => /^info host_processes_scroll action=down .* new_start=66 moved=1 clamped=1 /.test(l)),
  'top PageDown bottom clamp missing')
check(!procScrolls.some(l => /^info host_processes_scroll action=down .* new_start=(?:67|[7-9][0-9]+) /.test(l)),
  'top PageDown moved past bottom max')
check(procScrolls.some(l => /^info host_processes_scroll action=up .* moved=0 clamped=1 no_mutation=1 /.test(l)),
  'top Backspace top clamp missing')
check(mainLines.some(l => /^info service_processes .* row_start=[1-9]\d* /.test(l)),
  'top row_start did not advance')
const procStates = mainLines.filter(l => /^info service_processes .* filter_set=1 /.test(l))
check(procStates.some(l => / cursor=5 /.test(l) && / sort_key=mem_pct /.test(l)),
  'top cursor/filter/sort not preserved across paging')
check(mainLines.some(l => /^info host_processes action=scroll source=key ok=1 response_ok=1 /.test(l)),
  'top processes scroll action log missing')
none(mainLines, /^info window_request .* op=(close-buffer|processes .*action":"close)/, 'main q must bury not close')
check(mainText.includes('TRICH_SECRET_SHOULD_NOT_BE_READ') === false &&
      !/proc-10\d\d/.test(mainText), 'process comm/cmdline secret leaked into logs')
check(mainLines.some(l => /^info host_processes_overlay action=detail-close source=key state=closed$/.test(l)),
  'top overlay q did not close detail overlay')
// Overlay q keeps processes focused; all other q keys bury back to note.
let qTotal = 0, qOverlay = 0, qNote = 0, qBuffers = 0
for (const st of main.list) {
  if (!/^key q$/.test(st.command)) continue
  qTotal++
  if (st.kind === '' || st.kind === '-') fail('q step missing active kind: ' + st.line)
  if (st.kind === 'processes' && /active_title="top"/.test(st.line)) qOverlay++
  else if (st.kind === 'editable' && /active_title="note\.txt"/.test(st.line)) qNote++
  else if (st.kind === 'builtin' && /active_title="Buffers"/.test(st.line)) qBuffers++
  else fail('q did not bury to note/next view or close overlay: ' + st.line)
}
check(qTotal >= 15 && qOverlay === 1 && qBuffers === 1 &&
      qNote === qTotal - 2,
  'q bury matrix mismatch total=' + qTotal + ' overlay=' + qOverlay +
  ' buffers=' + qBuffers + ' note=' + qNote)

// Top single-buffer q on a fresh workspace/ring is a safe deterministic no-op.
if (!smallLines.some(l => /^info host_bury action=bury source=key ok=0 result=noop reason=single_buffer no_mutation=1 /.test(l)))
  fail('top single-buffer q no-op missing; steps=' + JSON.stringify(small.list.slice(0,4).map(s => s.line)) + ' buries=' + JSON.stringify(smallLines.filter(l => l.startsWith('info host_bury'))))
const smallTopQ = small.list.find(st => /^key q$/.test(st.command))
check(smallTopQ && smallTopQ.kind === 'processes' && /active_title="top"/.test(smallTopQ.line),
  'single-buffer top q left processes surface')
none(smallTopQ ? smallTopQ.logs : [], /op=bury /, 'single-buffer top q sent bury request')

// Editable buffers/prompts/y-n keep normal editing keys, no display scroll.
const editBase = main.list.findIndex(s => /^open-file edit\.txt /.test(s.command))
check(editBase >= 0, 'edit.txt step missing')
for (const st of main.list.slice(editBase, editBase + 10)) {
  none(st.logs, /host_scroll |host_dir_page |host_processes_scroll |host_samples_scroll |man_scroll |vc_scroll |options_select |buffers_select /,
    'editable step triggered display scroll: ' + st.command)
}
const savedEdit = Fs.readFileSync(Path.join(dir, 'work', 'edit.txt'), 'utf8')
check(savedEdit === 'abcY' || savedEdit === 'abcY\n', 'editable Space/Backspace editing changed: ' + JSON.stringify(savedEdit))
const promptBase = main.list.findIndex(s => /^command run shell command in buffer/.test(s.command) &&
  main.list.indexOf(s) > editBase)
check(promptBase >= 0, 'prompt step missing')
for (const st of main.list.slice(promptBase, promptBase + 8)) {
  none(st.logs, /host_scroll |host_dir_page |host_processes_scroll |host_samples_scroll |man_scroll |vc_scroll |options_select |buffers_select /,
    'prompt step triggered display scroll: ' + st.command)
}
has(mainLines, /^info host_prompt .* kind=shell .*text="echo o" /, 'prompt Space/Backspace editing text')
has(mainLines, /^info host_prompt .* kind=shell .*event=cancel$/, 'prompt Escape cancel')
check(!Fs.existsSync(Path.join(dir, 'work', 'delete-me.txt')), 'y/n confirm y did not delete file')
none(mainLines, /^info host_scroll .*source=(text|prompt)/, 'prompt/text page scroll leak')

// PPM: top page down changes frame; dark/light both render ink.
function bytes(p) { return Fs.readFileSync(p) }
function stepFile(name, n) {
  return Path.join(stepsDir, name, 'step-' + String(n).padStart(2, '0') + '.ppm')
}
let topPage = -1, topCmd = -1
for (const st of main.list) {
  if (/^command run top$/.test(st.command)) topCmd = st.n
  if (topCmd >= 0 && topPage < 0 && st.n > topCmd && /^key PageDown$/.test(st.command))
    topPage = st.n
}
check(topPage > 1, 'top PageDown PPM step missing')
check(!bytes(stepFile('main', topPage)).equals(bytes(stepFile('main', topPage - 1))),
  'top PageDown page down did not change rendered frame')
for (const [name, file] of [['main', 'main.ppm'], ['small', 'small.ppm']]) {
  const ppm = bytes(Path.join(dir, file))
  check(ppm.length > 10000, name + ' PPM too small')
}
check(mainLines.some(l => /^info host_theme .*theme=dark /.test(l) || /theme=dark/.test(mainText)),
  'dark PPM run theme missing')
check(smallLines.some(l => /^info host_theme .*theme=light /.test(l) || /theme=light/.test(smallText)),
  'light PPM run theme missing')

// Redaction smoke: no token/secret/absolute work path in host logs or PPMs.
check(!allText.includes('TRICH_SECRET_SHOULD_NOT_BE_READ'), 'proc secret leaked')
check(!allText.includes('DISPLAY_KEYS_PROC_SECRET_DECOY'), 'secret marker leaked')
for (const tok of [process.env.D_TOKEN_VALUE, process.env.D_MAIN_TOKEN_VALUE, process.env.D_SMALL_TOKEN_VALUE]) {
  if (tok) check(!allText.includes(tok), 'capability token leaked')
}
for (const f of ['main.out', 'main.err', 'small.out', 'small.err', 'code.out', 'code.err', 'edges.out', 'edges.err', 'main.ppm', 'small.ppm', 'code.ppm', 'edges.ppm']) {
  const data = Fs.readFileSync(Path.join(dir, f))
  if (data.includes(Buffer.from('TRICH_SECRET_SHOULD_NOT_BE_READ')) ||
      data.includes(Buffer.from('DISPLAY_KEYS_PROC_SECRET_DECOY')))
    fail('secret leaked into ' + f)
}
console.log('  display-buffer q/Space/Backspace matrix, top paging, input precedence, PPM PASS')
NODE

check_ppm_ink "$D_DIR/main.ppm" 900 440 100
check_ppm_ink "$D_DIR/small.ppm" 900 180 100

echo "test: PASS uniform display-buffer q bury / Space page down / Backspace page up across all display surfaces under Weston"
