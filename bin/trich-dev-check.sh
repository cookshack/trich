#!/usr/bin/env bash
# Deterministic check for trich-dev watch: stale/active classification, JSON
# schema v1, stale flags/counts/options, human output, old filters, read-only
# DB behavior, secret non-leak, and status/history regression.
set -euo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
CLI="$HERE/trich-dev"
MJS="$HERE/trich-dev.mjs"

BASE_TMP="${TMPDIR:-/tmp}"
if [ -z "${TMPDIR:-}" ] && [ -d /tmp/opencode ]; then
  BASE_TMP=/tmp/opencode
fi
TMP=$(mktemp -d "$BASE_TMP/trich-dev-check.XXXXXX")
cleanup() {
  rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

fail() {
  echo "check: FAIL $*" >&2
  exit 1
}

pass() {
  echo "check: PASS $*"
}

[ -x "$CLI" ] || fail "missing executable $CLI"
[ -f "$MJS" ] || fail "missing $MJS"

if ! node -e "import('node:sqlite').then(() => process.exit(0)).catch(() => process.exit(1))" 2>/dev/null; then
  echo "check: SKIP node:sqlite unavailable (Node 22.5+ required for trich-dev watch)"
  exit 0
fi

node --check "$MJS"
bash -n "$0"
"$CLI" --help > "$TMP/help.txt" || fail "--help exited nonzero"
grep -qF -- '--stale-after SEC' "$TMP/help.txt" || fail "--help missing --stale-after"
grep -qF -- '--hide-stale' "$TMP/help.txt" || fail "--help missing --hide-stale"
grep -qF -- '--json' "$TMP/help.txt" || fail "--help missing --json"
pass "syntax and --help"

DB="$TMP/opencode.db"
FIXDIR="$TMP/work"
OTHERDIR="$TMP/other"
SECRET="trich-dev-secret-sentinel-$$-do-not-leak"
mkdir -p "$FIXDIR" "$OTHERDIR"
export TRICH_DEV_CHECK_TMP="$TMP"
export TRICH_DEV_CHECK_DB="$DB"
export TRICH_DEV_CHECK_DIR="$FIXDIR"
export TRICH_DEV_CHECK_OTHER_DIR="$OTHERDIR"
export TRICH_DEV_CHECK_SECRET="$SECRET"

cat > "$TMP/fixture.mjs" <<'EOF'
import { DatabaseSync } from 'node:sqlite'

const db = new DatabaseSync(process.env.TRICH_DEV_CHECK_DB)
db.exec(`
CREATE TABLE session_v2 (
  id text PRIMARY KEY,
  parent_id text,
  title text,
  directory text NOT NULL,
  agent text,
  model text,
  time_created integer NOT NULL,
  time_updated integer NOT NULL,
  time_idle integer,
  time_busy integer,
  idle_outcome text,
  metadata text,
  tokens_input integer,
  tokens_output integer
);
CREATE TABLE session_part (
  message_id text NOT NULL,
  session_id text NOT NULL,
  ordinal integer NOT NULL,
  type text NOT NULL,
  time_created integer NOT NULL,
  time_updated integer NOT NULL,
  data text NOT NULL,
  PRIMARY KEY (message_id, ordinal)
);
`)

const now = Date.now()
const dir = process.env.TRICH_DEV_CHECK_DIR
const otherDir = process.env.TRICH_DEV_CHECK_OTHER_DIR
const secret = process.env.TRICH_DEV_CHECK_SECRET
const model = JSON.stringify({ id: 'test/model', variant: 'high' })
const metadata = JSON.stringify({ token: secret, api_key: secret })
const insertSession = db.prepare(`insert into session_v2
  (id, parent_id, title, directory, agent, model, time_created, time_updated,
   time_idle, time_busy, idle_outcome, metadata, tokens_input, tokens_output)
  values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
const insertPart = db.prepare(`insert into session_part
  (message_id, session_id, ordinal, type, time_created, time_updated, data)
  values (?, ?, ?, ?, ?, ?, ?)`)
let partId = 0

function addSession(row) {
  insertSession.run(row.id, row.parent_id || null, row.title, row.directory || dir,
    'general', model, row.created, row.updated, row.idle || null, row.busy,
    row.outcome || null, metadata, 987654321, 123456789)
}

function addPart(sessionId, type, at, updated, data) {
  partId++
  insertPart.run('msg_' + partId, sessionId, 0, type, at, updated, JSON.stringify(data))
}

function tool(status, command) {
  return { name: 'shell', state: { status, input: { command } } }
}

addSession({ id: 'ses_active_recent', title: 'M0-T1 active recent',
  created: now - 60000, updated: now - 5000, busy: now - 5000 })
addPart('ses_active_recent', 'reasoning', now - 6000, now - 6000,
  { text: 'active recent thought ' + 'x'.repeat(120) })
addPart('ses_active_recent', 'tool', now - 5000, now - 5000,
  tool('completed', 'echo safe'))

addSession({ id: 'ses_active_running_tool', parent_id: 'ses_parent_test',
  title: 'M0-T2 long running tool', created: now - 7200000,
  updated: now - 3600000, busy: now - 3600000 })
addPart('ses_active_running_tool', 'reasoning', now - 3600000, now - 3600000,
  { text: 'started a long command' })
addPart('ses_active_running_tool', 'tool', now - 2000, now - 2000,
  tool('running', 'sleep 999'))

addSession({ id: 'ses_busy_mid_300s', title: 'M0-T3 busy mid',
  created: now - 600000, updated: now - 300000, busy: now - 300000 })
addPart('ses_busy_mid_300s', 'tool', now - 300000, now - 300000,
  tool('completed', 'echo mid'))

addSession({ id: 'ses_stale_completed', title: 'M0-T4 stale completed',
  created: now - 7200000, updated: now - 3601000, busy: now - 3601000 })
addPart('ses_stale_completed', 'reasoning', now - 3602000, now - 3602000,
  { text: 'old orphaned thought' })
addPart('ses_stale_completed', 'tool', now - 3601000, now - 3601000,
  tool('completed', 'echo old'))

addSession({ id: 'ses_stale_old_running_tool',
  title: 'M0-T4 stale old running tool', created: now - 7200000,
  updated: now - 7200000, busy: now - 7200000 })
addPart('ses_stale_old_running_tool', 'tool', now - 7200000, now - 7200000,
  tool('running', 'old orphaned command'))

addSession({ id: 'ses_idle_done', title: 'M0-T5 idle done',
  created: now - 600000, updated: now - 120000, busy: now - 500000,
  idle: now - 120000, outcome: 'succeeded' })
addPart('ses_idle_done', 'tool', now - 120000, now - 120000,
  tool('completed', 'echo done'))

addSession({ id: 'ses_other_dir', title: 'M0-T6 other dir',
  directory: otherDir, created: now - 60000, updated: now - 4000,
  busy: now - 4000 })
addPart('ses_other_dir', 'tool', now - 4000, now - 4000,
  tool('completed', 'echo other'))

db.close()
EOF

node "$TMP/fixture.mjs"

db_state() {
  node - "$DB" <<'EOF'
import Crypto from 'node:crypto'
import Fs from 'node:fs'

const db = process.argv[2]

for (const suffix of [ '', '-wal', '-shm', '-journal' ]) {
  const file = db + suffix

  if (!Fs.existsSync(file)) {
    console.log(file + ' absent')
    continue
  }
  const st = Fs.statSync(file)
  const hash = Crypto.createHash('sha256').update(Fs.readFileSync(file)).digest('hex')

  console.log(file + ' sha256=' + hash + ' size=' + st.size + ' mtimeMs=' + st.mtimeMs)
}
EOF
}

db_state > "$TMP/db-before.txt"

"$CLI" watch --json --db "$DB" --any-dir --all --chars 40 > "$TMP/all.json"
"$CLI" watch --json --db "$DB" --any-dir > "$TMP/active.json"
"$CLI" watch --json --db "$DB" --any-dir --all --stale-after 200 > "$TMP/stale200.json"
"$CLI" watch --json --db "$DB" --any-dir --all --stale-after 0 > "$TMP/stale0.json"
"$CLI" watch --json --db "$DB" --any-dir --all --hide-stale > "$TMP/hide.json"
"$CLI" watch --json --db "$DB" --dir "$FIXDIR" --all > "$TMP/dir.json"
"$CLI" watch --json --db "$DB" --any-dir --all --parent ses_parent_test > "$TMP/parent.json"
"$CLI" watch --json --db "$DB" --session ses_stale_completed > "$TMP/session.json"
OPENCODE_SESSION_ID=ses_active_recent \
  "$CLI" watch --json --db "$DB" --any-dir --all > "$TMP/noself.json"
OPENCODE_SESSION_ID=ses_active_recent \
  "$CLI" watch --json --db "$DB" --any-dir --all --include-self > "$TMP/self.json"
"$CLI" watch --db "$DB" --any-dir --all --chars 40 > "$TMP/human.txt"
"$CLI" watch --db "$DB" --any-dir > "$TMP/human-default.txt"
"$CLI" watch --db "$DB" --any-dir --all --hide-stale > "$TMP/human-hide.txt"
"$CLI" status --check > "$TMP/status-check.txt"
"$CLI" status --json > "$TMP/status.json"

set +e
"$CLI" watch --json --db "$DB" --any-dir --stale-after nope > "$TMP/bad1.out" 2> "$TMP/bad1.err"
BAD1=$?
"$CLI" watch --json --db "$DB" --any-dir --stale-after -1 > "$TMP/bad2.out" 2> "$TMP/bad2.err"
BAD2=$?
set -e
[ "$BAD1" -eq 2 ] || fail "invalid --stale-after exit $BAD1 (want 2)"
[ "$BAD2" -eq 2 ] || fail "negative --stale-after exit $BAD2 (want 2)"
grep -qF -- '--stale-after' "$TMP/bad1.err" || fail "invalid --stale-after error not named"
pass "invalid --stale-after rejected"

db_state > "$TMP/db-after.txt"
cmp -s "$TMP/db-before.txt" "$TMP/db-after.txt" || {
  diff -u "$TMP/db-before.txt" "$TMP/db-after.txt" >&2 || true
  fail "watch mutated the SQLite DB or created sidecar files"
}
pass "read-only DB (hash/mtime/sidecars unchanged)"

if grep -RF -- "$SECRET" "$TMP"/*.json "$TMP"/*.txt "$TMP"/*.out "$TMP"/*.err >/dev/null 2>&1; then
  fail "secret/token sentinel leaked into output"
fi
pass "token/secret sentinel absent from JSON and human output"

grep -qF -- 'Active: 4  Stale: 2  Shown: 7' "$TMP/human.txt" ||
  fail "human --all summary line missing or wrong"
grep -qF -- '[stale] M0-T4 stale completed' "$TMP/human.txt" ||
  fail "human output missing stale session marker"
grep -qF -- '[running] M0-T1 active recent' "$TMP/human.txt" ||
  fail "human output missing running session marker"
grep -qF -- '[succeeded] M0-T5 idle done' "$TMP/human.txt" ||
  fail "human output missing idle outcome"
grep -qF -- 'Active: 4  Stale: 2  Shown: 6' "$TMP/human-default.txt" ||
  fail "default human summary line wrong"
if grep -qF -- 'ses_idle_done' "$TMP/human-default.txt"; then
  fail "default watch should exclude idle/completed sessions"
fi
grep -qF -- 'Active: 4  Stale: 0  Shown: 5' "$TMP/human-hide.txt" ||
  fail "--hide-stale human summary line wrong"
if grep -qF -- '[stale]' "$TMP/human-hide.txt"; then
  fail "--hide-stale human output still shows stale session"
fi
grep -qF -- 'check: ok' "$TMP/status-check.txt" ||
  fail "status --check regression"
pass "human output, counts, --hide-stale, status --check"

write_check_root() {
  dir=$1
  mkdir -p "$dir/tasks" "$dir/todo"
  cat >"$dir/todo/048-demo.md" <<'EOF'
# 048 demo queue card

Status: queued
Owner: lead
EOF
  cat >"$dir/LEDGER.md" <<'EOF'
Statuses: `proposed`, `ready`, `active`, `blocked`, `done`, `cut`.

## Milestones

| Milestone | Goal | Gate |
| --- | --- | --- |
| M0 Baseline | goal | gate |

## M0 tasks

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M0-T1 | done | agent | base task | gate |
| M0-T2/service | done | agent | subtask | gate |

## M8 recorded path

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M8-T1 | done | agent | section milestone task | gate |
| todo 048 | queued | — | queue reference | `todo/048-demo.md` |
EOF
}

CHECK_OK_ROOT="$TMP/check-ok"
write_check_root "$CHECK_OK_ROOT"
"$CLI" status --check --root "$CHECK_OK_ROOT" >"$TMP/check-ok.txt" 2>"$TMP/check-ok.err" \
  || { cat "$TMP/check-ok.txt" "$TMP/check-ok.err" >&2; fail "valid ledger fixture rejected"; }
grep -qF -- 'check: ok' "$TMP/check-ok.txt" \
  || fail "valid ledger fixture did not report check: ok"
[ ! -s "$TMP/check-ok.err" ] || fail "valid ledger fixture wrote stderr"
pass "ledger check accepts subtask IDs, section milestones, todo references"

check_bad_ledger() {
  label=$1
  id=$2
  status=$3
  want=$4
  dir="$TMP/check-bad-$label"
  mkdir -p "$dir/tasks" "$dir/todo"
  cat >"$dir/todo/048-demo.md" <<'EOF'
# 048 demo queue card

Status: queued
Owner: lead
EOF
  cat >"$dir/LEDGER.md" <<EOF
Statuses: \`proposed\`, \`ready\`, \`active\`, \`blocked\`, \`done\`, \`cut\`.

## Milestones

| Milestone | Goal | Gate |
| --- | --- | --- |
| M0 Baseline | goal | gate |

## M0 tasks

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M0-T1 | done | agent | base task | gate |
| $id | $status | agent | bad row | gate |
EOF
  set +e
  "$CLI" status --check --root "$dir" >"$TMP/check-bad-$label.txt" \
    2>"$TMP/check-bad-$label.err"
  BadRC=$?
  set -e
  [ "$BadRC" -eq 1 ] || fail "bad ledger fixture ($label) exit $BadRC (want 1)"
  grep -qF -- "$want" "$TMP/check-bad-$label.txt" \
    || { cat "$TMP/check-bad-$label.txt" >&2; fail "bad ledger fixture ($label) missing: $want"; }
}

check_bad_ledger malformed-id 'M0-T9/bad id' 'done' 'malformed task ID "M0-T9/bad id"'
check_bad_ledger unknown-status 'M0-T3' 'mystery' 'unknown status "mystery"'
check_bad_ledger unknown-milestone 'M9-T1' 'done' 'references unknown milestone M9'
check_bad_ledger missing-todo 'todo 999' 'queued' 'references no card under todo/999-*.md'
pass "ledger check still rejects malformed IDs, statuses, milestones, todo refs"

node - <<'EOF'
import Fs from 'node:fs'
import Path from 'node:path'

const tmp = process.env.TRICH_DEV_CHECK_TMP

function assert(cond, msg) {
  if (!cond)
    throw new Error(msg)
}

function load(name) {
  const file = Path.join(tmp, name)
  const json = JSON.parse(Fs.readFileSync(file, 'utf8'))

  assert(json.schema === 'trich-dev-watch/v1', name + ': schema')
  assert(Array.isArray(json.sessions), name + ': sessions array')
  assert(typeof json.active_count === 'number', name + ': active_count')
  assert(typeof json.stale_count === 'number', name + ': stale_count')
  return json
}

function byId(json) {
  return Object.fromEntries(json.sessions.map(s => [ s.id, s ]))
}

function statusOf(sessions, id) {
  const s = sessions[id]

  assert(s, 'missing session ' + id)
  return s
}

const all = load('all.json')
const map = byId(all)

assert(all.db === process.env.TRICH_DEV_CHECK_DB, 'db path')
assert(all.filters.anyDir === true && all.filters.all === true, 'all filters')
assert(all.filters.staleAfter === 600 && all.filters.hideStale === false, 'default stale filters')
assert(all.filters.chars === 40 && all.filters.limit === 10, 'chars/limit filters')
assert(all.sessions.length === 7, 'all sessions count')
assert(all.active_count === 4, 'all active_count ' + all.active_count)
assert(all.stale_count === 2, 'all stale_count ' + all.stale_count)
assert(all.ledgerErrors.length === 0, 'ledgerErrors empty')

const recent = statusOf(map, 'ses_active_recent')

assert(recent.status === 'running' && recent.stale === false, 'active recent status')
assert(recent.task_id === 'M0-T1', 'recent task id')
assert(recent.task && recent.task.id === 'M0-T1' && recent.task.status === 'done', 'recent ledger task')
assert(recent.parts.reasoning === 1 && recent.parts.tool === 1, 'recent parts')
assert(recent.last_thought.text.length <= 40, 'recent thought char limit')
assert(recent.last_tool && recent.last_tool.name === 'shell' && recent.last_tool.status === 'completed', 'recent tool')

const runningTool = statusOf(map, 'ses_active_running_tool')

assert(runningTool.status === 'running' && runningTool.stale === false, 'fresh running tool stays running')
assert(runningTool.updated_ago_ms > 600000, 'fresh running tool row is old')
assert(runningTool.last_tool.status === 'running', 'fresh running tool state')

const mid = statusOf(map, 'ses_busy_mid_300s')

assert(mid.status === 'running' && mid.stale === false, 'mid busy default running')

const stale = statusOf(map, 'ses_stale_completed')

assert(stale.status === 'stale' && stale.stale === true, 'stale completed')
assert(stale.last_tool.status === 'completed', 'stale tool completed')

const staleRunning = statusOf(map, 'ses_stale_old_running_tool')

assert(staleRunning.status === 'stale' && staleRunning.stale === true, 'old running tool is stale')

const idle = statusOf(map, 'ses_idle_done')

assert(idle.status === 'succeeded' && idle.stale === false, 'idle outcome')
assert(idle.last_tool.status === 'completed', 'idle tool')

const other = statusOf(map, 'ses_other_dir')

assert(other.status === 'running' && other.stale === false, 'other dir active')

for (const s of all.sessions) {
  assert(typeof s.stale === 'boolean', 'stale flag on ' + s.id)
  assert(typeof s.status === 'string', 'status on ' + s.id)
  for (const key of [ 'id', 'parent_id', 'title', 'directory', 'agent', 'model',
                      'created', 'updated', 'age_ms', 'updated_ago_ms', 'parts',
                      'task', 'task_id', 'last_thought', 'last_tool' ])
    assert(key in s, 'existing field ' + key + ' on ' + s.id)
}

const activeOnly = load('active.json')

assert(activeOnly.filters.all === false, 'active filter')
assert(activeOnly.sessions.length === 6, 'active-only sessions')
assert(activeOnly.active_count === 4, 'active-only active_count')
assert(activeOnly.stale_count === 2, 'active-only stale_count')
assert(!('ses_idle_done' in byId(activeOnly)), 'idle excluded without --all')
assert(statusOf(byId(activeOnly), 'ses_stale_completed').status === 'stale', 'stale included by default')

const stale200 = load('stale200.json')

assert(stale200.filters.staleAfter === 200, 'staleAfter filter')
assert(stale200.active_count === 3, 'stale200 active_count ' + stale200.active_count)
assert(stale200.stale_count === 3, 'stale200 stale_count ' + stale200.stale_count)
assert(statusOf(byId(stale200), 'ses_busy_mid_300s').status === 'stale', 'stale-after 200 marks mid stale')

const stale0 = load('stale0.json')

assert(stale0.filters.staleAfter === 0, 'staleAfter 0 filter')
assert(stale0.active_count === 6, 'stale0 active_count')
assert(stale0.stale_count === 0, 'stale0 stale_count')
for (const s of stale0.sessions) {
  if (s.status === 'stale' || s.stale)
    throw new Error('--stale-after 0 left stale session ' + s.id)
}
assert(statusOf(byId(stale0), 'ses_stale_completed').status === 'running', 'stale0 completed running')

const hide = load('hide.json')

assert(hide.filters.hideStale === true, 'hideStale filter')
assert(hide.sessions.length === 5, 'hide-stale sessions')
assert(hide.active_count === 4, 'hide-stale active_count')
assert(hide.stale_count === 0, 'hide-stale stale_count')
assert(!('ses_stale_completed' in byId(hide)), 'hide-stale dropped completed stale')
assert(!('ses_stale_old_running_tool' in byId(hide)), 'hide-stale dropped old running stale')

const dir = load('dir.json')

assert(dir.filters.dir === process.env.TRICH_DEV_CHECK_DIR, 'dir filter')
assert(dir.sessions.length === 6, 'dir sessions count')
assert(dir.active_count === 3, 'dir active_count')
assert(dir.stale_count === 2, 'dir stale_count')
assert(!('ses_other_dir' in byId(dir)), 'dir filter excluded other dir')

const parent = load('parent.json')

assert(parent.filters.parent === 'ses_parent_test', 'parent filter')
assert(parent.sessions.length === 1, 'parent sessions')
assert(parent.sessions[0].id === 'ses_active_running_tool', 'parent session id')
assert(parent.active_count === 1 && parent.stale_count === 0, 'parent counts')

const one = load('session.json')

assert(one.filters.session === 'ses_stale_completed' && one.filters.dir === null, 'session filter')
assert(one.sessions.length === 1 && one.sessions[0].status === 'stale' && one.sessions[0].stale === true, 'single stale session')
assert(one.active_count === 0 && one.stale_count === 1, 'single session counts')

const noSelf = load('noself.json')
const withSelf = load('self.json')

assert(noSelf.filters.includeSelf === false && noSelf.sessions.length === 6, 'self excluded by default')
assert(!('ses_active_recent' in byId(noSelf)), 'self session excluded')
assert(withSelf.filters.includeSelf === true && withSelf.sessions.length === 7, 'include-self')
assert('ses_active_recent' in byId(withSelf), 'self session included')

const statusJson = JSON.parse(Fs.readFileSync(Path.join(tmp, 'status.json'), 'utf8'))

assert(statusJson.schema === 'trich-dev-status/v0', 'status schema regression')
assert(statusJson.check && statusJson.check.ok === true, 'status check ok')
assert(statusJson.counts && typeof statusJson.counts.done === 'number', 'status counts regression')
EOF

pass "JSON schema v1, stale classification, counts, filters, task link"
echo "check: ALL PASS"
