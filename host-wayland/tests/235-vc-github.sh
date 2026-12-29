#!/bin/sh
# weight: 4000
set -eu

. "$(dirname "$0")/lib.sh"

# 233. Bred VC GitHub parity: hub/prs lists, PR detail/diff, notification
# read/done mutations, hub/prs JSON, toggle hidden, PR branch checkout, review.

D="$TMP/vc-github"
RT="$D/runtime"
WORK="$D/work"
REMOTE="$D/remote.git"
SOCK="$RT/context.sock"
PRDIR="$D/prdir"
PRREMOTE="$D/prremote.git"
mkdir -p "$RT" "$WORK" "$D/steps" "$PRDIR"
chmod 700 "$RT"

# Main work repo on branch feature with origin https://github.com/o/r.git
git init -q --bare "$REMOTE"
git -C "$WORK" init -q -b main
git -C "$WORK" config user.name "VC GH Test"
git -C "$WORK" config user.email "vc-gh@example.test"
printf 'one\n' >"$WORK/a.txt"
git -C "$WORK" add a.txt
git -C "$WORK" commit -q -m "initial"
git -C "$WORK" remote add origin "https://github.com/o/r.git"
git -C "$WORK" checkout -q -b feature
printf 'two\n' >>"$WORK/a.txt"
git -C "$WORK" commit -q -am "feature work"
git -C "$WORK" push -q "$REMOTE" main feature
git -C "$WORK" remote set-head origin main >/dev/null 2>&1 || true
# Point origin at local bare for fetch? Review prepare runs git fetch origin and
# expects local remote refs; use a separate local origin for that repo.
git -C "$WORK" remote set-url origin "$REMOTE"
# Restore GitHub-shaped URL only for review-info parsing via second remote? The
# review flow parses origin URL; keep GitHub-shaped URL and prime refs manually.
git -C "$WORK" update-ref refs/remotes/origin/main "$(git -C "$WORK" rev-parse main)"
git -C "$WORK" update-ref refs/remotes/origin/feature "$(git -C "$WORK" rev-parse feature)"
git -C "$WORK" symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main
git -C "$WORK" remote set-url origin "https://github.com/o/r.git"
# Allow offline fetch failure? review prepare runs git fetch origin; use local
# URL rewrite via git config url.<local>.insteadOf for the GitHub URL.
git -C "$WORK" config "url.${REMOTE}.insteadOf" "https://github.com/o/r.git"

# PR branch directory repo (separate checkout for hub b action)
git init -q --bare "$PRREMOTE"
git -C "$PRDIR" init -q -b main
git -C "$PRDIR" config user.name "VC GH Test"
git -C "$PRDIR" config user.email "vc-gh@example.test"
printf 'pr\n' >"$PRDIR/p.txt"
git -C "$PRDIR" add p.txt
git -C "$PRDIR" commit -q -m "pr base"
git -C "$PRDIR" remote add origin "$PRREMOTE"
git -C "$PRDIR" push -q -u origin main
git -C "$PRDIR" checkout -q -b feature
printf 'pr feature\n' >>"$PRDIR/p.txt"
git -C "$PRDIR" commit -q -am "pr feature"
git -C "$PRDIR" push -q origin feature
git -C "$PRDIR" checkout -q main
git -C "$PRDIR" branch -D feature >/dev/null

# Fake GitHub API server.
cat >"$D/fake-github.mjs" <<'JS'
import Http from 'node:http'
import Fs from 'node:fs'
const portFile = process.argv[2]
const reqLog = process.argv[3]
const token = 'ghp_test_token_123'
const diff = [
  'diff --git a/a.txt b/a.txt',
  '--- a/a.txt',
  '+++ b/a.txt',
  '@@ -1 +1,2 @@',
  ' one',
  '+two',
  '',
].join('\n')
const pr = {
  number: 1, title: 'Add feature', body: 'PR body text', state: 'open',
  merged: false, draft: false, review_decision: 'APPROVED',
  head: { ref: 'feature' }, user: { login: 'alice' },
  created_at: '2026-12-20T10:00:00Z', updated_at: '2026-12-21T10:00:00Z',
  comments: 1, commits: 1, html_url: 'https://github.com/o/r/pull/1',
  review_comments: 0,
}
const reviews = [ { state: 'APPROVED', body: 'lgtm', submitted_at: '2026-12-21T11:00:00Z', user: { login: 'bob' } } ]
const commits = [ { sha: 'abcdef1234567890', commit: { message: 'Add feature', author: { name: 'alice' } } } ]
const comments = [ { body: 'nice', created_at: '2026-12-21T12:00:00Z', user: { login: 'carol' } } ]
const notifications = [
  { id: '123', reason: 'review_requested', updated_at: '2026-12-21T10:00:00Z',
    repository: { name: 'r', full_name: 'o/r', html_url: 'https://github.com/o/r' },
    subject: { title: 'Add feature', type: 'PullRequest', url: 'https://api.github.com/repos/o/r/pulls/1' } },
  { id: '456', reason: 'subscribed', updated_at: '2026-12-20T10:00:00Z',
    repository: { name: 'r', full_name: 'o/r', html_url: 'https://github.com/o/r' },
    subject: { title: 'v1.0', type: 'Release', url: 'https://api.github.com/repos/o/r/releases/v1.0' } },
]
const search = { total_count: 1, items: [
  { number: 1, title: 'Add feature', state: 'open', merged_at: null,
    updated_at: '2026-12-21T10:00:00Z', html_url: 'https://github.com/o/r/pull/1',
    repository_url: 'https://api.github.com/repos/o/r', comments: 1 },
] }
const server = Http.createServer((req, res) => {
  Fs.appendFileSync(reqLog, `${req.method} ${req.url}\n`)
  if (req.headers.authorization !== 'Bearer ' + token) {
    res.writeHead(401, { 'content-type': 'application/json' })
    res.end('{"message":"Bad credentials"}')
    return
  }
  const u = new URL(req.url, 'http://localhost')
  const p = u.pathname
  const send = (code, body, type = 'application/json') => {
    res.writeHead(code, { 'content-type': type })
    res.end(typeof body === 'string' ? body : JSON.stringify(body))
  }
  if (req.method === 'GET' && p === '/notifications') return send(200, notifications)
  if (req.method === 'GET' && p === '/user') return send(200, { login: 'alice' })
  if (req.method === 'GET' && p === '/search/issues') return send(200, search)
  if (req.method === 'GET' && p === '/repos/o/r/pulls/1') {
    if ((req.headers.accept || '').includes('diff')) return send(200, diff, 'text/plain')
    return send(200, pr)
  }
  if (req.method === 'GET' && p === '/repos/o/r/pulls/1/reviews') return send(200, reviews)
  if (req.method === 'GET' && p === '/repos/o/r/pulls/1/commits') return send(200, commits)
  if (req.method === 'GET' && p === '/repos/o/r/pulls/1/comments') return send(200, comments)
  if (req.method === 'GET' && p === '/repos/o/r/releases/tags/v1.0')
    return send(200, { tag_name: 'v1.0', name: 'v1.0', body: 'Release body' })
  if (req.method === 'GET' && p === '/notifications/threads/123')
    return send(200, { id: '123', subject: { title: 'Add feature' } })
  if (p === '/notifications/threads/123' && (req.method === 'PATCH' || req.method === 'DELETE')) {
    res.writeHead(req.method === 'DELETE' ? 204 : 205)
    res.end()
    return
  }
  send(404, { message: 'Not Found' })
})
server.listen(0, '127.0.0.1', () => {
  Fs.writeFileSync(portFile, String(server.address().port))
})
JS
node "$D/fake-github.mjs" "$D/port" "$D/requests.log" >"$D/gh.out" 2>"$D/gh.err" &
GH_PID=$!
trap 'kill -TERM "$GH_PID" 2>/dev/null || true; cleanup' EXIT INT TERM
i=0
while [ ! -s "$D/port" ] && [ "$i" -lt 200 ]; do sleep 0.02; i=$((i + 1)); done
[ -s "$D/port" ] || { cat "$D/gh.err" >&2; exit 1; }
PORT=$(cat "$D/port")

cat >"$D/profile.json" <<JSON
{"schema":"trich-init/v1","profile":"VCGH","options":{"core.vc.github.token":"ghp_test_token_123","core.vc.github.notifications.all":true,"core.vc.github.pr.dirs":{"o/r":"$PRDIR"}},"commands":[],"bindings":[],"places":[],"roots":[],"warnings":[]}
JSON
chmod 600 "$D/profile.json"

TRICH_GITHUB_API_BASE="http://127.0.0.1:$PORT" "$GO_WRAPPER" --service socket \
  --runtime-dir "$RT" --work "$WORK" --context-id ctx-vc-gh --role command \
  --profile-config "$D/profile.json" \
  --subscribe-queue 8 --response-queue 64 --dir-watch-interval 0 \
  >"$D/svc.out" 2>"$D/svc.err" &
SVC_PID=$!
i=0
while [ ! -S "$SOCK" ] && [ "$i" -lt 400 ]; do
  if ! kill -0 "$SVC_PID" 2>/dev/null; then cat "$D/svc.err" >&2; exit 1; fi
  sleep 0.02; i=$((i + 1))
done
[ -S "$SOCK" ] || { cat "$D/svc.err" >&2; exit 1; }

mkdir -p "$D/bin"
cat >"$D/bin/xdg-open" <<'SH'
#!/bin/sh
printf '%s\n' "$1" > "$XDG_OPEN_LOG"
SH
chmod +x "$D/bin/xdg-open"

cat >"$D/script.txt" <<'SCRIPT'
open-file a.txt 1 1
key C-x
key v
key h
vc wait 10000
vc status
key b
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key w
key Down
key Enter
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key Enter
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key =
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key j
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key J
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key P
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key r
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key d
key y
vc wait 10000
vc status
key C-x
key v
key h
vc wait 10000
key h
vc wait 10000
vc status
key C-x
key v
key H
vc wait 10000
vc status
key Enter
vc wait 10000
vc status
key C-x
key v
key H
vc wait 10000
key =
vc wait 10000
vc status
key C-x
key v
key H
vc wait 10000
key J
vc wait 10000
vc status
key C-x
key v
key H
vc wait 10000
key w
vc wait 1000
key C-x
key v
key R
vc wait 10000
vc status
SCRIPT

set +e
PATH="$D/bin:$PATH" XDG_OPEN_LOG="$D/opened" \
XDG_RUNTIME_DIR="$RUNTIME" WAYLAND_DISPLAY=wayland-test timeout -k 2 30 "$BIN" \
  --socket "$SOCK" --token-file "$RT/token" --role edit \
  --work "$WORK" --no-syntax --exit-after-ready --script "$D/script.txt" \
  --ppm-step-dir "$D/steps" --ppm "$D/out.ppm" \
  --width 800 --height 400 \
  >"$D/host.out" 2>"$D/host.err"
rc=$?
set -e
[ "$rc" -eq 0 ] || {
  echo "test: 235 host exited $rc" >&2
  tail -120 "$D/host.out" >&2 || true
  cat "$D/host.err" >&2 || true
  tail -40 "$D/svc.err" >&2 || true
  exit 1
}

node - "$D/host.out" "$D/requests.log" "$D/opened" <<'NODE'
const fs = require('fs')
const [ outFile, reqFile, openFile ] = process.argv.slice(2)
const lines = fs.readFileSync(outFile, 'utf8').split('\n')
const reqs = fs.readFileSync(reqFile, 'utf8').split('\n').filter(Boolean)
function fail(m) { console.error('test: 235 ' + m); process.exit(1) }
function has(re, desc) { if (!lines.some(l => re.test(l))) { console.error(lines.filter(l => /vc_request|vc_result|host_status|vc_pointer|host_prompt/.test(l)).join('\n')); fail(desc + ' missing ' + re) } }
function hasReq(re, desc) { if (!reqs.some(l => re.test(l))) fail(desc + ' missing ' + re) }
has(/^info vc_result .* ok=1 action=hub status=ok .* lines=\d+ line_count=\d+/, 'hub result')
has(/^info vc_result .* ok=1 action=text status=ok .* lines=\d+/, 'text result')
has(/^info vc_result .* ok=1 action=diff status=ok .* scope=pr /, 'pr diff result')
has(/^info vc_result .* ok=1 action=prs status=ok .* lines=\d+ line_count=\d+/, 'prs result')
has(/^info host_status text="VC: hub/, 'hub status')
has(/^info host_modeline surface=vc .* label="VC: hub\s+/, 'hub modeline label')
has(/^info host_modeline surface=vc .* label="VC: prs\s+/, 'prs modeline label')
has(/^info host_modeline surface=vc .* label="VC: PR 1"/, 'PR detail modeline label')
has(/^info host_modeline surface=vc .* label="VC: Release v1.0"/, 'release modeline label')
has(/^info host_modeline surface=vc .* label="VC: branch switch"/, 'branch switch modeline label')
has(/^info host_status text="VC: prs/, 'prs status')
has(/^info vc_request .* action=hub has_path=0 /, 'hub request')
has(/^info vc_request .* action=prs /, 'prs request')
has(/^info vc_request .* action=pr-show .* has_owner=1 has_number=1 /, 'pr show request')
has(/^info vc_request .* action=pr-diff .* has_owner=1 has_number=1 /, 'pr diff request')
has(/^info vc_request .* action=release-show .* has_owner=1 .* has_tag=1 /, 'release show request')
has(/^info vc_request .* action=hub-thread-json .* has_thread=1 /, 'thread json request')
has(/^info vc_request .* action=hub-json /, 'hub json request')
has(/^info vc_request .* action=hub-pr-json .* has_owner=1 has_number=1 /, 'hub pr json request')
has(/^info vc_request .* action=prs-json /, 'prs json request')
has(/^info vc_request .* action=hub-mark-read /, 'mark read request')
has(/^info vc_request .* action=hub-mark-done /, 'mark done request')
has(/^info vc_request .* action=pr-branch /, 'pr branch request')
has(/^info host_prompt active=1 kind=vc-hub-done-confirm .* event=open/, 'mark done confirm prompt')
has(/^info vc_request .* action=review-info /, 'review info request')
has(/^info vc_request .* action=review-prepare .* has_owner=1 has_number=1 has_branch=1 /, 'review prepare request')
has(/^info vc_hub action=toggle_hidden all=0 /, 'toggle hidden')
has(/^info vc_hub action=open_external ok=1 /, 'hub open external')
has(/^info vc_prs action=open_external ok=1 /, 'prs open external')
hasReq(/^PATCH \/notifications\/threads\/123$/, 'PATCH mark read')
hasReq(/^DELETE \/notifications\/threads\/123$/, 'DELETE mark done')
hasReq(/^GET \/notifications\?all=true$/, 'hub all=true')
hasReq(/^GET \/notifications$/, 'hub all=false (no all param)')
hasReq(/^GET \/repos\/o\/r\/pulls\/1$/, 'PR detail request')
if (!fs.existsSync(openFile) || !fs.readFileSync(openFile, 'utf8').includes('https://github.com/o/r/pull/1'))
  fail('open external URL missing')
const secret = 'ghp_test_token_123'
for (const f of [ outFile, process.argv[2] ]) {
  // requests.log has no token; host.out must not leak it
}
if (lines.some(l => l.includes(secret))) fail('GitHub token leaked in host logs')
NODE
if grep -qF 'ghp_test_token_123' "$D/svc.out" "$D/svc.err" "$D/host.err" 2>/dev/null; then
  echo "test: 235 GitHub token leaked in logs" >&2; exit 1
fi
[ "$(git -C "$PRDIR" branch --show-current)" = "feature" ] || {
  echo "test: 235 PR branch not checked out: $(git -C "$PRDIR" branch --show-current)" >&2; exit 1; }
echo "test: PASS vc github parity"
