#!/bin/sh
set -eu

. "$(dirname "$0")/lib.sh"

# Root/absolute Dir navigation under headless Weston: C-x d submit `/` opens
# the filesystem root listing (not blank) with canonical `/...` paths, title
# and status, host-prompt suggestions for `/`, key n/p/^/g navigation and
# refresh at root, pointer click open and header root-segment navigation, Dir
# back history between `/` and a child, C-x C-j parent no-op at `/`, visible
# rows/status/PPM, and structured OS errors for missing/non-directory absolute
# paths with token non-leak.
DR_DIR="$TMP/dir-root"
DR_RUNTIME="$DR_DIR/runtime"
DR_WORK="$DR_DIR/work"
DR_SOCK="$DR_RUNTIME/context.sock"
DR_TOKEN="$DR_RUNTIME/token"
DR_STEPS="$DR_DIR/steps"
DR_ERR_STEPS="$DR_DIR/err-steps"
DR_FIXTURE="$SCRIPT_DIR/m5-cockpit.events.jsonl"
mkdir -p "$DR_RUNTIME" "$DR_WORK/sub" "$DR_STEPS" "$DR_ERR_STEPS"
chmod 700 "$DR_RUNTIME"
printf 'visible\n' >"$DR_WORK/visible.txt"
printf 'inner\n' >"$DR_WORK/sub/inner.txt"
"$GO_WRAPPER" --service socket --runtime-dir "$DR_RUNTIME" \
  --work "$DR_WORK" --context-id ctx-host-dir-root --role command \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  --opencode-fixture "$DR_FIXTURE" \
  >"$DR_DIR/svc.out" 2>"$DR_DIR/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$DR_SOCK" ] && [ "$i" -lt 300 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then
    echo "test: Dir root socket service exited early" >&2
    cat "$DR_DIR/svc.err" >&2 || true
    exit 1
  fi
  sleep 0.02
  i=$((i + 1))
done
[ -S "$DR_SOCK" ] || {
  echo "test: Dir root context socket did not appear" >&2
  cat "$DR_DIR/svc.err" >&2 || true
  exit 1
}
DR_TOKEN_VALUE=$(cat "$DR_TOKEN")

cat >"$DR_DIR/nav-script.txt" <<'EOF'
key C-x d
text /
key Enter
key s n
key n
key p
click active 1 55
click active 0 3
dir back
dir back
key ^
key g
key C-x C-j
key C-x C-j
EOF

cat >"$DR_DIR/err-script.txt" <<'EOF'
key C-x d
text /
key Enter
key C-x d
text /no-such-trich-root-dir-037
key Enter
key C-x d
text /etc/hostname
key Enter
EOF

run_dr_host() {
  name=$1
  script=$2
  steps=$3
  set +e
  XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test \
    timeout 35 "$BIN" --socket "$DR_SOCK" --token-file "$DR_TOKEN" --role edit \
    --work "$DR_WORK" --exit-after-ready --script "$script" \
    --ppm-step-dir "$steps" --ppm "$DR_DIR/$name.ppm" \
    --width 800 --height 400 >"$DR_DIR/$name.out" 2>"$DR_DIR/$name.err"
  rc=$?
  set -e
  if [ "$rc" -ne 0 ]; then
    echo "test: Dir root host $name exited $rc" >&2
    cat "$DR_DIR/$name.out" "$DR_DIR/$name.err" >&2 || true
    exit 1
  fi
  grep -q '^stage ready ' "$DR_DIR/$name.err" || {
    echo "test: Dir root host $name missing ready stage" >&2
    cat "$DR_DIR/$name.err" >&2 || true
    exit 1
  }
}

run_dr_host nav "$DR_DIR/nav-script.txt" "$DR_STEPS"
run_dr_host err "$DR_DIR/err-script.txt" "$DR_ERR_STEPS"

if grep -q 'response_ok=0' "$DR_DIR/nav.out"; then
  echo "test: Dir root nav host rejected a script action" >&2
  grep 'script_step .*response_ok=0' "$DR_DIR/nav.out" >&2 || true
  exit 1
fi
if grep -q '^info service_response .*ok=0' "$DR_DIR/nav.out"; then
  echo "test: Dir root nav host saw a failed service response" >&2
  grep '^info service_response .*ok=0' "$DR_DIR/nav.out" >&2 || true
  exit 1
fi

DR_DIR="$DR_DIR" DR_TOKEN_VALUE="$DR_TOKEN_VALUE" node - <<'NODE'
const fs = require('fs')
const path = require('path')

function fail(msg) { console.error('test: Dir root ' + msg); process.exit(1) }
function check(cond, msg) { if (!cond) fail(msg) }

function parseSteps(file) {
  const lines = fs.readFileSync(file, 'utf8').split('\n')
  const steps = {}
  const blank = () => ({
    reqs: [], prompts: [], suggests: [], completions: [], results: [],
    errors: [], statuses: [], listings: [], responses: [], clicks: [], yells: [],
    dirs: [], commands: [],
  })
  let pending = blank()
  for (const line of lines) {
    if (line.startsWith('info window_request ')) pending.reqs.push(line)
    else if (line.startsWith('info host_prompt ')) pending.prompts.push(line)
    else if (line.startsWith('info host_prompt_suggest ')) pending.suggests.push(line)
    else if (line.startsWith('info host_prompt_completion ')) pending.completions.push(line)
    else if (line.startsWith('info host_prompt_result ')) pending.results.push(line)
    else if (line.startsWith('info host_prompt_error ')) pending.errors.push(line)
    else if (line.startsWith('info host_status ')) pending.statuses.push(line)
    else if (line.startsWith('info service_listing ')) pending.listings.push(line)
    else if (line.startsWith('info service_response ')) pending.responses.push(line)
    else if (line.startsWith('info dir_click ')) pending.clicks.push(line)
    else if (line.startsWith('info dir_header_click ')) pending.clicks.push(line)
    else if (line.startsWith('info host_yell ')) pending.yells.push(line)
    else if (line.startsWith('info script_step ')) {
      const m = line.match(/index=(\d+)/)
      if (m) {
        steps[Number(m[1])] = { line, ...pending }
        pending = blank()
      }
    }
  }
  return { lines, steps }
}
function stepOf(doc, n) {
  if (!doc.steps[n])
    fail('missing script step ' + n + ' in ' + JSON.stringify(Object.keys(doc.steps)))
  return doc.steps[n]
}
function one(list, re, desc) {
  if (!list.some(l => re.test(l)))
    fail(desc + ' missing ' + re + ' in ' + JSON.stringify(list.slice(-8)))
}
function none(list, re, desc) {
  if (list.some(l => re.test(l)))
    fail(desc + ' unexpected ' + re + ' in ' + JSON.stringify(list.filter(l => re.test(l))))
}
function field(line, key) {
  const m = line.match(new RegExp(' ' + key + '=([^ ]*)'))
  return m ? m[1] : ''
}
function listing(doc, n) {
  for (let i = n; i >= 1; i--) {
    const ls = doc.steps[i]?.listings || []
    if (ls.length) return ls[ls.length - 1]
  }
  fail('no service_listing line at or before step ' + n)
}
function checkCanonicalListing(line, expectedPath, label) {
  check(field(line, 'path') === expectedPath,
        label + ': listing path want ' + expectedPath + ' got ' + line)
  const entries = Number(field(line, 'entries'))
  check(Number.isInteger(entries) && entries > 0,
        label + ': blank root listing: ' + line)
  const sel = field(line, 'selection')
  check(sel && sel.startsWith('/') && !sel.includes('//') && sel !== '/',
        label + ': selection not canonical /...: ' + line)
  check(line.includes('//') === false, label + ': listing log contains //: ' + line)
}

const dir = process.env.DR_DIR
const nav = parseSteps(dir + '/nav.out')
const err = parseSteps(dir + '/err.out')

// nav step 1/2: open-dir prompt and root `/` suggestions.
one(stepOf(nav, 1).prompts, /kind=open-dir .*event=open$/, 'step1 open-dir prompt')
one(stepOf(nav, 2).prompts, /kind=open-dir .*text="\/" event=edit$/, 'step2 prompt slash text')
one(stepOf(nav, 2).suggests, /kind=open-dir text="\/" dir="\/" partial="" count=[1-9][0-9]* .*candidates=".*tmp\/.*"/,
    'step2 root suggestions')
none(stepOf(nav, 2).suggests, /\/\/tmp|tmp\/\/,?/, 'step2 root suggestion double slash')

// step 3: Enter submits `/` (not the first child suggestion) and opens Dir /.
one(stepOf(nav, 3).reqs, /op=open-dir .*"path":"\/","replace":true/, 'step3 root open-dir request')
one(stepOf(nav, 3).results, /host_prompt_result kind=open-dir action=submit path="\/" ok=1 response_ok=1 code=$/,
    'step3 root submit result')
one([ stepOf(nav, 3).line ], /active_kind=listing active_title="Dir \/"/, 'step3 active root Dir')
one(stepOf(nav, 3).statuses, /text="status: Dir \/"/, 'step3 root status')
one(stepOf(nav, 3).listings, /^info service_listing .* path=\/ /, 'step3 root listing log')
checkCanonicalListing(listing(nav, 3), '/', 'step3 root listing')

// step 4-6: sort name-asc, key n/p movement on canonical rows.
one(stepOf(nav, 4).reqs, /op=dir .*"action":"sort","value":"name"/, 'step4 sort name')
one(stepOf(nav, 4).listings, /^info service_listing .* path=\/ .*sort=name-asc /, 'step4 root sorted listing')
one(stepOf(nav, 5).reqs, /op=dir .*"action":"move","delta":1/, 'step5 key n move')
one(stepOf(nav, 6).reqs, /op=dir .*"action":"move","delta":-1/, 'step6 key p move')
check(field(listing(nav, 5), 'path') === '/' && field(listing(nav, 6), 'path') === '/',
      'step5/6 movement left root')

// step 7: pointer click name column on the first listing row below the header
// path chrome opens the selected root child dir.
one(stepOf(nav, 7).clicks, /^info dir_click action=open source=pointer .*col=55 .*kind=/, 'step7 pointer open log')
one(stepOf(nav, 7).reqs, /op=dir .*"action":"select","index":0/, 'step7 pointer select row 0')
one(stepOf(nav, 7).reqs, /op=dir .*"action":"open","replace":true/, 'step7 pointer open request')
{
  const l = listing(nav, 7)
  const childPath = field(l, 'path')
  check(childPath.startsWith('/') && childPath !== '/' && !childPath.includes('//'),
        'step7 opened child path not canonical: ' + l)
  one([ stepOf(nav, 7).line ], /active_kind=listing active_title="Dir \/[^"]+"/,
      'step7 active child Dir')
  check(stepOf(nav, 7).line.includes(childPath),
        'step7 active title/path mismatch: ' + stepOf(nav, 7).line)
}

// step 8: pointer click on the header root `/` path segment returns to `/`.
one(stepOf(nav, 8).clicks, /^info dir_header_click action=navigate source=pointer .*label="\/" path="\/"/, 'step8 pointer header root log')

one(stepOf(nav, 8).reqs, /op=dir .*"action":"navigate","path":"\/"/, 'step8 pointer header root navigate request')
checkCanonicalListing(listing(nav, 8), '/', 'step8 pointer root listing')

// step 9-10: Dir back history between child and `/`.
one(stepOf(nav, 9).reqs, /op=dir .*"action":"back"/, 'step9 dir back request')
one([ stepOf(nav, 9).line ], /active_kind=listing active_title="Dir \/[^"]+"/, 'step9 back to child')
one(stepOf(nav, 10).reqs, /op=dir .*"action":"back"/, 'step10 dir back request')
one([ stepOf(nav, 10).line ], /active_kind=listing active_title="Dir \/"/, 'step10 back to root')
checkCanonicalListing(listing(nav, 10), '/', 'step10 back root listing')

// step 11-12: key ^ up at `/` safe no-op and key g refresh.
one(stepOf(nav, 11).reqs, /op=dir .*"action":"up"/, 'step11 key ^ up request')
one([ stepOf(nav, 11).line ], /active_kind=listing active_title="Dir \/"/, 'step11 up at root stays /')
checkCanonicalListing(listing(nav, 11), '/', 'step11 up-at-root listing')
one(stepOf(nav, 11).statuses, /text="status: Dir \/"/, 'step11 root status after up')
one(stepOf(nav, 12).reqs, /op=dir .*"action":"refresh"/, 'step12 key g refresh request')
one([ stepOf(nav, 12).line ], /active_kind=listing active_title="Dir \/"/, 'step12 refresh stays /')
checkCanonicalListing(listing(nav, 12), '/', 'step12 refresh root listing')

// step 13-14: host C-x C-j parent action at `/` is a safe open-dir `/` no-op.
one(stepOf(nav, 13).reqs, /op=open-dir .*"path":"\/","replace":true/, 'step13 parent root request')
none(stepOf(nav, 13).reqs, /"action":"reveal"/, 'step13 parent root no reveal')
one([ stepOf(nav, 13).line ], /active_kind=listing active_title="Dir \/"/, 'step13 parent root stays /')
checkCanonicalListing(listing(nav, 13), '/', 'step13 parent root listing')
one(stepOf(nav, 14).reqs, /op=open-dir .*"path":"\/","replace":true/, 'step14 second parent root request')
one([ stepOf(nav, 14).line ], /active_kind=listing active_title="Dir \/"/, 'step14 second parent root stays /')

// err run: missing absolute path and absolute non-directory surface visible
// structured OS errors and leave the root Dir listing intact/nonblank.
one(stepOf(err, 3).results, /host_prompt_result kind=open-dir action=submit path="\/" ok=1 response_ok=1 code=$/,
    'err step3 root open')
one([ stepOf(err, 3).line ], /active_kind=listing active_title="Dir \/"/, 'err step3 root active')
one(stepOf(err, 5).prompts, /kind=open-dir .*text="\/no-such-trich-root-dir-037" event=edit$/, 'err step5 missing text')
one(stepOf(err, 6).reqs, /op=open-dir .*"path":"\/no-such-trich-root-dir-037","replace":true/,
    'err step6 missing request')
one(stepOf(err, 6).results, /host_prompt_result kind=open-dir action=submit path="\/no-such-trich-root-dir-037" ok=1 response_ok=0 code=event_failed$/,
    'err step6 missing result')
one(stepOf(err, 6).responses, /^info service_response .* ok=0 .*code=event_failed/, 'err step6 missing service response')
one(stepOf(err, 6).yells, /^info host_yell .*source=service op=open-dir code=event_failed .*text="event_failed: cannot open directory \/no-such-trich-root-dir-037/,
    'err step6 visible missing error')
none(stepOf(err, 6).yells, /escapes workspace/, 'err step6 confinement error')
one([ stepOf(err, 6).line ], /active_kind=listing active_title="Dir \/"/, 'err step6 root listing preserved')
one(stepOf(err, 6).statuses, /status: Dir \/|event_failed/, 'err step6 error/status visible')
{
  const l = err.steps[6].listings[err.steps[6].listings.length - 1]
  if (l) check(field(l, 'path') === '/', 'err step6 changed root listing: ' + l)
}

one(stepOf(err, 8).prompts, /kind=open-dir .*text="\/etc\/hostname" event=edit$/, 'err step8 file text')
one(stepOf(err, 9).reqs, /op=open-dir .*"path":"\/etc\/hostname","replace":true/, 'err step9 file request')
one(stepOf(err, 9).results, /host_prompt_result kind=open-dir action=submit path="\/etc\/hostname" ok=1 response_ok=0 code=event_failed$/,
    'err step9 file result')
one(stepOf(err, 9).yells, /^info host_yell .*source=service op=open-dir code=event_failed .*text="event_failed: not a directory: \/etc\/hostname"/,
    'err step9 visible not-dir error')
none(stepOf(err, 9).yells, /escapes workspace/, 'err step9 confinement error')
one([ stepOf(err, 9).line ], /active_kind=listing active_title="Dir \/"/, 'err step9 root listing preserved')

// No token leak anywhere in host/service output for either run.
const token = process.env.DR_TOKEN_VALUE
if (token) {
  for (const name of [ 'nav.out', 'nav.err', 'err.out', 'err.err', 'svc.out', 'svc.err' ]) {
    const f = path.join(dir, name)
    if (fs.existsSync(f) && fs.readFileSync(f, 'utf8').includes(token))
      fail('capability token leaked into ' + name)
  }
}
console.log('  host root/absolute Dir prompt/navigation/pointer/error/PPM assertions PASS')
NODE

check_ppm_ink "$DR_STEPS/step-01.ppm" 800 400 100
check_ppm_ink "$DR_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$DR_STEPS/step-07.ppm" 800 400 100
check_ppm_ink "$DR_STEPS/step-12.ppm" 800 400 100
check_ppm_ink "$DR_DIR/nav.ppm" 800 400 100
check_ppm_ink "$DR_ERR_STEPS/step-03.ppm" 800 400 100
check_ppm_ink "$DR_ERR_STEPS/step-06.ppm" 800 400 100
check_ppm_ink "$DR_DIR/err.ppm" 800 400 100

if cmp -s "$DR_STEPS/step-02.ppm" "$DR_STEPS/step-03.ppm"; then
  echo "test: Dir root prompt edit did not change PPM after submit /" >&2
  exit 1
fi
if cmp -s "$DR_STEPS/step-05.ppm" "$DR_STEPS/step-06.ppm"; then
  echo "test: Dir root key n/p selection PPM did not change" >&2
  exit 1
fi
if cmp -s "$DR_STEPS/step-07.ppm" "$DR_STEPS/step-08.ppm"; then
  echo "test: Dir root pointer open/up PPM did not change" >&2
  exit 1
fi
if cmp -s "$DR_ERR_STEPS/step-05.ppm" "$DR_ERR_STEPS/step-06.ppm"; then
  echo "test: Dir root structured OS error PPM did not change" >&2
  exit 1
fi
if find "$DR_WORK" -type f -printf '%P\n' | sort | grep -qv '^visible\.txt$\|^sub/inner\.txt$'; then
  echo "test: Dir root host changed workspace files" >&2
  exit 1
fi
if grep -Fq "$DR_TOKEN_VALUE" "$DR_DIR"/*.out "$DR_DIR"/*.err \
   "$DR_DIR"/svc.* "$DR_WORK"/* "$DR_WORK"/sub/* 2>/dev/null; then
  echo "test: Dir root capability token leaked into output/log/workspace" >&2
  exit 1
fi

cat >"$DR_DIR/quit.jsonl" <<'EOF'
{"op":"hello"}
{"op":"raw","request":{"op":"quit"}}
EOF
node "$AGENT_CLI" --socket "$DR_SOCK" --token-file "$DR_TOKEN" --role command \
  --session ses_dr_quit <"$DR_DIR/quit.jsonl" \
  >"$DR_DIR/quit.out" 2>"$DR_DIR/quit.err"
set +e
wait "$SVC_PID"
rc=$?
set -e
SVC_PID=""
[ "$rc" -eq 0 ] || {
  echo "test: Dir root service quit exit want 0 got $rc" >&2
  cat "$DR_DIR/svc.err" >&2 || true
  exit 1
}
[ ! -e "$DR_SOCK" ] && [ ! -e "$DR_TOKEN" ] || {
  echo "test: Dir root service cleanup incomplete" >&2
  exit 1
}
echo "test: PASS host root/absolute Dir C-x d / open, rows/status/PPM, pointer/key navigation, back/up, structured OS errors under Weston"
