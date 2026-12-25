#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# 189. Todo 166 focused `~` path handling for Open File / Open Dir prompts:
#   - `~/tmp/0/fruit` expands to absolute temp HOME independent of active cwd
#     for suggestions/completion, submit request fields, results and recents;
#   - Open Dir `~/tmp/0` resolves under HOME and bare `~` lists HOME;
#   - creating a new `~/tmp/0/...` file works in the expanded HOME directory;
#   - `~user` remains rejected/redacted with no request or raw HOME leak;
#   - token/path non-leak and no workspace file mutation.

TP_DIR="$TMP/tildepaths"
TP_RUNTIME="$TP_DIR/runtime"
TP_WORK="$TP_DIR/work"
TP_HOME="$TP_DIR/home"
TP_SOCK="$TP_RUNTIME/context.sock"
TP_TOKEN="$TP_RUNTIME/token"
TP_STEPS="$TP_DIR/steps"
mkdir -p "$TP_RUNTIME" "$TP_WORK/sub" "$TP_HOME/tmp/0" "$TP_STEPS"
chmod 700 "$TP_RUNTIME"
printf 'active work buffer\n' >"$TP_WORK/sub/active.txt"
printf 'HOME fruit content\n' >"$TP_HOME/tmp/0/fruit"
# Decoy cwd paths: a bug resolving `~` relative to the active cwd would hit
# these instead of the temp HOME fixture.
mkdir -p "$TP_WORK/tmp/0" "$TP_WORK/sub/tmp/0"
printf 'WORK DECOY\n' >"$TP_WORK/tmp/0/fruit"
printf 'SUB DECOY\n' >"$TP_WORK/sub/tmp/0/fruit"
find "$TP_WORK" -type f -printf '%P\n' | sort >"$TP_DIR/work.before"

HOME="$TP_HOME" "$GO_WRAPPER" --service socket --runtime-dir "$TP_RUNTIME" --work "$TP_WORK" \
  --context-id ctx-host-tilde --role command --subscribe-queue 8 \
  --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$SCRIPT_DIR/m5-cockpit.events.jsonl" \
  >"$TP_DIR/svc.out" 2>"$TP_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$TP_SOCK" ] && [ "$i" -lt 250 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: tildepaths socket service exited early" >&2
    cat "$TP_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$TP_SOCK" ] || {
  echo "test: tildepaths context socket did not appear" >&2
  cat "$TP_DIR/svc.err" >&2 || true
  exit 1
}
TP_TOKEN_VALUE=$(cat "$TP_TOKEN")
cat >"$TP_DIR/script.txt" <<EOF
open-file $TP_WORK/sub/active.txt 1 1
key C-x C-f
text ~user
key Tab
key Enter
key Escape
open-file $TP_WORK/sub/active.txt 1 1
key C-x C-d
text ~/tmp/0
key Enter
open-file $TP_WORK/sub/active.txt 1 1
key C-x C-f
text ~/tmp/0/fr
key Tab
key Enter
open-file $TP_WORK/sub/active.txt 1 1
key C-x C-f
text ~/tmp/0/created.txt
key Enter
open-file $TP_WORK/sub/active.txt 1 1
key C-x C-f
text ~/tmp/0/fruit
key Enter
open-file $TP_WORK/sub/active.txt 1 1
key C-x C-d
text ~
key Tab
key Escape
EOF
set +e
HOME="$TP_HOME" XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
  timeout 30 "$BIN" --socket "$TP_SOCK" --token-file "$TP_TOKEN" --role edit \
  --work "$TP_WORK" --exit-after-ready --script "$TP_DIR/script.txt" \
  --ppm-step-dir "$TP_STEPS" --ppm "$TP_DIR/tp.ppm" \
  --width 800 --height 400 >"$TP_DIR/run.out" 2>"$TP_DIR/run.err"
rc=$?
set -e
if [ "$rc" -ne 0 ]; then
  echo "test: tildepaths host exited $rc" >&2
  cat "$TP_DIR/run.out" "$TP_DIR/run.err" >&2 || true
  exit 1
fi
grep -q '^stage ready ' "$TP_DIR/run.err" || {
  echo "test: tildepaths host missing ready stage" >&2
  cat "$TP_DIR/run.err" >&2 || true
  exit 1
}
node - "$TP_DIR/run.out" "$TP_HOME" <<'NODE'
const fs = require('fs')
const file = process.argv[2]
const home = process.argv[3]
function esc(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') }
const lines = fs.readFileSync(file, 'utf8').split('\n')
const steps = {}
let pending = { prompts: [], completions: [], suggests: [], recents: [], errors: [], reqs: [], results: [] }
for (const line of lines) {
  if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
  else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
  else if (line.startsWith('info host_prompt_completion ')) pending.completions.push(line)
  else if (line.startsWith('info host_prompt_suggest ')) pending.suggests.push(line)
  else if (line.startsWith('info host_prompt_recent ')) pending.recents.push(line)
  else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
  else if (line.startsWith('info host_recent ')) pending.recents.push(line)
  else if (line.startsWith('info window_request ')) pending.reqs.push(line)
  else if (line.startsWith('info script_step ')) {
    const m = line.match(/index=(\d+)/)
    if (m) {
      steps[Number(m[1])] = { line, ...pending }
      pending = { prompts: [], completions: [], suggests: [], recents: [], errors: [], reqs: [], results: [] }
    }
  }
}
function fail(msg) { console.error('test: tildepaths ' + msg); process.exit(1) }
function step(n) {
  if (!steps[n]) fail('missing step ' + n)
  return steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
const homeDir = esc(home)
// Step 2-6: `~user` is rejected (escape) with no request and no HOME leak;
// run first so recents are still only workspace paths.
one(step(2).suggests, /kind=open-file text="" dir="\." partial="" count=2 .*event=open$/, 'open-file prompt open')
one(step(3).suggests, /kind=open-file text="~user" .*count=0 .*reason=escape event=edit$/, 'tilde-user suggest escape')
one(step(4).completions, /^info host_prompt_completion kind=open-file action=tab text="~user" count=0 selection=-1 candidate="" event=tab$/, 'tilde-user tab')
none(step(5).reqs, /op=open-file/, 'tilde-user enter no request')
one(step(5).errors, /host_prompt_error kind=open-file .*reason=invalid_path$/, 'tilde-user enter invalid_path error')
one(step(6).prompts, /kind=open-file .*text="~user" event=cancel$/, 'tilde-user cancel')
for (const n of [2, 3, 4, 5, 6]) {
  const rec = JSON.stringify(step(n))
  if (rec.includes(home))
    fail('tilde-user step ' + n + ' leaked raw HOME path')
}
// Step 8-10: Open Dir `~/tmp/0` from unrelated cwd work/sub resolves under HOME.
one(step(8).suggests, /kind=open-dir text="" dir="\." partial="" count=1 .*candidates="tmp\/".*event=open$/, 'open-dir prompt open')
one(step(9).suggests, new RegExp('kind=open-dir text="~/tmp/0" dir="' + homeDir + '/tmp" partial="0" count=1 .*candidates="0/"'), 'open-dir tilde suggest')
one(step(10).reqs, new RegExp('op=open-dir .*"path":"' + homeDir + '/tmp/0","replace":true'), 'open-dir tilde request')
one(step(10).results, new RegExp('host_prompt_result kind=open-dir action=submit path="' + homeDir + '/tmp/0" ok=1 response_ok=1 code=$'), 'open-dir tilde result')
one(step(10).recents, new RegExp('^info host_recent kind=dir action=add path="' + homeDir + '/tmp/0" count=1 source=prompt$'), 'open-dir tilde recent')
// Step 12-15: open-file `~/tmp/0/fr` completes and opens HOME fruit, not cwd decoy.
one(step(12).suggests, /kind=open-file text="" dir="\." partial="" count=2 .*event=open$/, 'open-file tilde prompt open')
one(step(13).suggests, new RegExp('kind=open-file text="~/tmp/0/fr" dir="' + homeDir + '/tmp/0" partial="fr" count=1 .*candidates="fruit"'), 'open-file tilde suggest')
one(step(14).completions, /action=complete text="~\/tmp\/0\/fruit" count=1 selection=0 candidate="fruit" event=tab/, 'open-file tilde tab')
one(step(15).prompts, /kind=open-file .*text="~\/tmp\/0\/fruit" event=submit$/, 'open-file tilde submit text')
one(step(15).reqs, new RegExp('op=open-file .*"path":"' + homeDir + '/tmp/0/fruit","replace":true'), 'open-file tilde request')
none(step(15).reqs, new RegExp('"path":"(tmp/|sub/tmp/)'), 'open-file tilde request not cwd-relative')
one(step(15).results, new RegExp('host_prompt_result kind=open-file action=submit path="' + homeDir + '/tmp/0/fruit" ok=1 response_ok=1 code=$'), 'open-file tilde result')
one(step(15).recents, new RegExp('^info host_recent kind=file action=add path="' + homeDir + '/tmp/0/fruit" count=2 source=prompt$'), 'open-file tilde recent')
// Step 17-19: creating a new `~/tmp/0/created.txt` works in expanded HOME dir.
one(step(18).suggests, new RegExp('kind=open-file text="~/tmp/0/created.txt" dir="' + homeDir + '/tmp/0" partial="created.txt" count=0 '), 'open-file create tilde suggest')
one(step(19).reqs, new RegExp('op=open-file .*"path":"' + homeDir + '/tmp/0/created.txt","create":true,"replace":true'), 'open-file create tilde request')
none(step(19).reqs, new RegExp('"path":"(tmp/|sub/tmp/)'), 'open-file create not cwd-relative')
one(step(19).results, new RegExp('host_prompt_result kind=open-file action=submit path="' + homeDir + '/tmp/0/created.txt" ok=1 response_ok=1 code=$'), 'open-file create tilde result')
// Step 21-23: explicit `~/tmp/0/fruit` submit still uses expanded HOME path.
one(step(22).suggests, new RegExp('kind=open-file text="~/tmp/0/fruit" dir="' + homeDir + '/tmp/0" partial="fruit" count=1 .*candidates="fruit"'), 'open-file explicit tilde suggest')
one(step(23).reqs, new RegExp('op=open-file .*"path":"' + homeDir + '/tmp/0/fruit","replace":true'), 'open-file explicit tilde request')
one(step(23).results, new RegExp('host_prompt_result kind=open-file action=submit path="' + homeDir + '/tmp/0/fruit" ok=1 response_ok=1 code=$'), 'open-file explicit tilde result')
// Step 24-28: bare `~` Open Dir from unrelated cwd lists HOME and preserves `~/`.
one([step(24).line], /active_kind=editable active_title=".*work\/sub\/active\.txt"/, 'reset active cwd before bare tilde')
one(step(26).suggests, new RegExp('kind=open-dir text="~" dir="' + homeDir + '" partial="" count=1 .*candidates="tmp/"'), 'open-dir bare tilde lists HOME')
one(step(27).completions, /action=complete text="~\/tmp\/" count=1 selection=0 candidate="tmp\/" event=tab/, 'open-dir bare tilde complete')
one(step(28).prompts, /kind=open-dir .*text="~\/tmp\/" event=cancel$/, 'open-dir bare tilde cancel')
console.log('  tildepaths tilde HOME expansion/redaction assertion PASS')
NODE
cat >"$TP_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$TP_SOCK" --token-file "$TP_TOKEN" --role command \
  --session ses_tp_quit <"$TP_DIR/quit.jsonl" \
  >"$TP_DIR/quit.out" 2>"$TP_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: tildepaths service quit exit want 0 got $rc" >&2
  cat "$TP_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$TP_SOCK" ] && [ ! -e "$TP_TOKEN" ] || {
  echo "test: tildepaths service cleanup incomplete" >&2
  exit 1
}
[ -f "$TP_HOME/tmp/0/created.txt" ] || {
  echo "test: tildepaths created file missing under HOME" >&2
  exit 1
}
[ ! -e "$TP_WORK/sub/tmp/0/created.txt" ] && [ ! -e "$TP_WORK/tmp/0/created.txt" ] || {
  echo "test: tildepaths created file under cwd decoy" >&2
  exit 1
}
find "$TP_WORK" -type f -printf '%P\n' | sort >"$TP_DIR/work.after"
cmp -s "$TP_DIR/work.before" "$TP_DIR/work.after" || {
  echo "test: tildepaths host changed workspace files" >&2
  diff -u "$TP_DIR/work.before" "$TP_DIR/work.after" >&2 || true
  exit 1
}
if find "$TP_WORK" "$TP_HOME" -type f -exec grep -Fq "$TP_TOKEN_VALUE" {} + 2>/dev/null ||
   grep -Fq "$TP_TOKEN_VALUE" "$TP_DIR"/*.out "$TP_DIR"/*.err \
     "$TP_DIR"/svc.* 2>/dev/null; then
  echo "test: tildepaths capability token leaked into output/log/workspace" >&2
  exit 1
fi
echo "test: PASS host open-file/open-dir tilde HOME expansion under Weston"
