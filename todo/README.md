# Native-next todo queue

Research-ready task briefs for the trich lead. Each numbered file is a
self-contained worker prompt with the Electron oracle references, native
touchpoints, ownership boundaries, conflict notes, and acceptance commands
already gathered.

The file list is the queue: tell the lead **"do todo N"** or **"do the next
ready todo"**.

Baseline verified against: `main` at `4c8be5f11` (2026-12-21; cards 001-006/008
research started from `dc5e74666` and use symbol names where lines moved).
Cards 009-012 and 025 (interactive latency workstream) were re-verified against
`main` at `e7c4e028f` (2026-12-21; 009/010 build-loop additions rechecked at
`fb2c59069`); cards 013-018 (pointer/prompt/Code cockpit/
keymap parity) were verified against `4d9639c12` and 018 was rechecked against
`696aaac72`; cards 019-024 were verified against `696aaac72`; cards 026-027
(Assist sidebar) were verified against `4c8be5f11`, where the noisy top-bar
`status:` display was already cleaned (`e7c4e028f`: `build_status` display path
suppressed, details log-safe only, topbar click opens execute) and host
say/yell/messages landed (`4c8be5f11`).

Status reconciled 2026-12-22 against `main` at `611146239`:
cards 001-012 and 013-027 are all merged; the daily-driver todo queue is
complete.

A new **performance maintenance/interactivity queue (028-033)** was added
2026-12-22, verified against `main` at `5df10771c`: baseline refresh +
regression gate (028), launcher end-to-end startup + host build freshness
(029), remaining host input→commit/frame latency floor (030), service
responsiveness under load (031), Go build-loop incremental split (032), and
test-suite throughput/reliability (033, refreshed and split into phase 1
orchestration/timing/regression in **033** and phase 2 deep logic-go/host
runtime refactors in **088**). These are queued for the lead; no worker is
active on them yet. Start with 028 to capture current-main numbers before
optimizing further; 029/030/031 can then run on disjoint surfaces (launcher vs
host vs logic-go) with the usual serialization rules. Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` from these cards.

A separate **owner dogfood feedback queue (034-040)** was added 2026-12-22
from live trich use, verified against `main` at `5df10771c`: tabs per
window/area (034), About links/PID/version (035), pending key sequence display
(036), root `/` Dir navigation (037), Man rendered colors/emphasis (038),
VC/Git integration (`C-x v =`, diff/status/log) (039), and Assist VC branch/
bottom Dir footer (040). All host-touching cards serialize on host files and
logic-go/protocol cards coordinate with card 033/039 as noted. Directly fixed
owner feedback from the same pass (not cards): new Dir first-entity selection,
inline prompt top-bar duplication, clean visible prompt labels, goto-line
centering, `C-o` split duplication, y/n Cancel choice (`c`/pointer/cycle),
bare top-bar echo messages (no `echo: ` prefix) and dabbrev success clearing
stale echo, and the Assist titlebar icon with Trich-style spacer alignment.

A **review follow-up queue (041-043)** was added 2026-12-22 after reviewing
todo 028 on `main` at `71b5ac494`. Card 041 is now **satisfied/done** by
`0cf3acbf5` (post-split baseline repair; logic-go suite green, 53 stages at
031 merge `523ca3096`). Card 042 remains p0 but is narrowed on main
`931e152bc`: `073`/`077`/`088`/`091` now PASS, while `030-unified.sh`,
`m4/combined-host.sh`, and `m5/workflow-host.sh` still have stale split/focus/
overlay/open-file expectations; 043 regenerates reproducible green-main perf
baselines and hardens `perf-gate`, and now depends only on 042.

A **review follow-up for todo 029 (046)** was added 2026-12-22: expand the
launcher freshness regression to the remaining Makefile-derived categories
(syntax deps/archive, protocol XMLs, missing/unreadable inputs, service
inputs) and clean up committed launcher benchmark artifact provenance,
absolute-path leaks, docs hashes, and whole-result secret redaction.

A **review follow-up for todo 030 (047)** was added 2026-12-22: resolve the
large scroll/Dir/cockpit windowed latency regressions in 030's own after table
with a controlled same-run A/B isolating code vs attribution/load, and add
pipelined-frame/busy-buffer intermediate correctness coverage (two callbacks
in flight, pending-band catch-up, transition PPM parity, no spin/stall).

A **review follow-up for todo 031 (049)** was added 2026-12-22: record
reproducible before/after responsiveness measurements (per-action large-Dir
latencies, concurrent typing/stream stalls, deep-tree watcher soak, transcript
burst CPU/RSS/publish/payload, large-file open), close the focused check's
coverage gaps, and route large `@home` Dir reads through the async/bounded path
because `@home` open/refresh currently still reads all of HOME synchronously on
the serialized loop.

A **review follow-up for todo 044 (050)** was added 2026-12-22: global-store
inspection treats an unsafe global parent directory (group/other-writable,
symlink, wrong owner/non-dir) as a normal absent store whenever `global.db` is
missing, so CLI reads, doctor/status, config loader and launch skip the generic
`global_store_invalid` warning/refusal; 050 makes directory validation happen
even with an absent DB and adds the missing safety/no-create/non-leak tests.

A **review follow-up for todo 041 (055)** was added 2026-12-22: `0cf3acbf5`
fixed split/duplicate-view targeting in code (`paneForView`/
`paneShowingView`) and focused checks pass, but `PROTOCOL.md`/`README.md` still
do not document the split duplication and duplicate-view pane-resolution
contract required by card 041, and a focused duplicate-view matrix across
focus/tab/history/scroll/close/attention/restore remains implicit across
existing checks. (Merged todo 041 `71f914d9f` subsequently added those docs
and the duplicate-view tests; verify/close 055 accordingly.)

A **review follow-up for todo 046 (056)** was added 2026-12-22: both committed
launcher result JSONs record `meta.gitHead=90e19ad3...`, the worker's
pre-rebase WIP commit (parent `d8e4f75c8`, not reachable from `main`), and
`LAUNCHER.md` cites it as the clean bench commit; 056 regenerates/labels the
artifacts from a clean merged commit so provenance is reachable and exact
while keeping 046's freshness/redaction/path-sanitization fixes intact.

A **review follow-up for todo 032 (057)** was added 2026-12-22: the default D12
build-loop Go anchor moved from root `views.go` to the new isolated
`internal/opencodehttp/opencode_http.go` while the root service package split
was deferred without measured root-package numbers or an explicit scope
decision, and `bench/results/build-loop-032.json` records a dirty/non-reachable
commit (`aaf2de53e`) plus an absolute Go toolchain path; 057 records the
post-split root timing and explicit decision (or completes the split) and adds
clean reachable-commit/path-free build-loop artifact provenance validation.

An **options/opt-store queue (044-045)** was added 2026-12-22 from the owner's
request to manage static options directly through the opt system and share a
global option layer across profiles: 044 moves static options out of init into
the opt store, adds the global `global.db` layer and `trich-profile --global`
CLI/launcher merge/fallback (keeping init as the bindings/places/commands home
and computed escape hatch), and 045 adds option schema/defaults/types plus
Options-overlay scope display/edit/reset for profile vs global through the
window-state bridge. 045 depends on 044; neither adds a secrets reader.

A **Trich-style Code container default card (048)** was added 2026-12-22 from
owner feedback after trying the Code UI and hitting the static-server
`no opencode adapter configured` path: the Dec-20 M8 per-buffer container +
mount-selection backend/tooling exists (M8-T1/T9/T10/T12; D5/D6/D18), but the
default launcher/service lookup misses `bin/trich-opencode` and the
host `code-new` prompt has no mount candidate checklist. 048 fixes default
supervisor resolution, carries Trich starting-mount/default metadata and wires
the host Code-new mount checklist; static `--opencode-url` stays the explicit
manual/test fallback. Recorded in D25 and STATUS/LEDGER bookkeeping.

Four independent non-host/non-launcher tracks (051-054) were added
2026-12-22 against main `931e152bc` (content verified on `d8e4f75c8`; later
commits only add cards 049-050) so the lead can parallelize beyond the
host/logic-go/launcher queues: 051 aligns `trich-build` freshness checks with
the Makefile-derived launcher inputs (split host modules, syntax/deps/archive,
protocol XMLs, service `go.sum`); 052 adds semantic `agent-cli` commands for
newer service ops/fields (`code-config`, `code-session` model/attach,
`code-row action_index`, `save-all`, `close-buffer`, `view-range`,
`view-point`, `goto-home`/`goto-definition`, `lifecycle`, `restore-save`);
053 repairs the failing `trich-profile-mounts-check.sh` sandbox after the
Makefile service-freshness check; 054 repairs the stale unrun
`test-shell-compile.sh` expectation and wires the unrun shell/runline host
tests into the feature runner. Their files are disjoint from each other and
from the active host/launcher/logic-go tracks (details in the conflict rules).

A **built-in `top` process monitor queue (058-064)** was added 2026-12-22 from
the owner-approved staged direction, verified against `main` at `7d01228be`.
`top` is a built-in command in every trich context opening a structured live
read-only process-table surface; there is no special monitor mode (a durable
monitor is just a normal profile where `top` was left open, its context
service outliving windows per D17). Cards: 058 decisions + normative
`logic-go/PROCESSES.md` contract (blocking); 059 headless `processes` surface +
fixture procfs sampler + deterministic ticks; 060 real `/proc` sampler + host
table UI + `top` command in any trich; 061 view-only restore + monitor-trich
durability scenario + launch convenience; 062 trich attribution overlay
(profile/service/container/agent columns); 063 process detail + actions
(owner-decision-gated; read-only until approved); 064 options/opt integration,
polish, bench evidence, full regression gate. Non-negotiable constraints:
never read `/proc/<pid>/environ`, cmdline off/redacted per 058, no process rows
or secrets in restore/traces/logs, host-wide data denied to container/agent
clients by default, sampling off the serialized loop only while a processes
view exists, no actions before 063's decision. Serialize logic-go and
host-wayland files with active cards as usual; 058 is docs-only, 059-064 are
one logic-go+host track (details in the conflict rules). None edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

A **review follow-up for todo 058 (071)** was added 2026-12-22 after reviewing
merged `PROCESSES.md` (`b22d07f52`): the restore JSON key/type is
inconsistent (`processes` example vs `restoreProcesses` text), `top
open_in:"split"` duplicate-view semantics conflict with the `open-file`/
`open-dir` placement rule, the named host test number `123` collides with
active 045's `123-option-scope.sh`, the undo/redo read-only wording appears to
exempt undo/redo, and minor contract cleanup is needed (leftover
`processes_required` question, `hello.surface_kinds` additive field, abridged
payload row example). 071 is docs-only and should land before 059/060 code
hardens.

A **symbol navigation queue (065-070)** was added 2026-12-22 from the
owner-approved hybrid layered-resolver direction (D) with pragmatic staging,
verified against `main` at `40acfd5d2` and motivated by multi-root work such
as a `~/fresh/main/gvmd` context jumping into `~/fresh/main/gvm-libs`. Cards:
065 normative `logic-go/SYMBOLS.md` contract + decisions (provider order LSP >
live syntactic index > TAGS/tags import > bounded fallback; candidate model;
multi-root workspace using/extending profile `roots`; engine feasibility
because `syntax/` is C host-side while `logic-go` is `CGO_ENABLED=0`; LSP
boundary; omnisearch handoff; blocking); 066 Tags++ provider (cached async
multi-root tag index, scope/kind/line-aware candidates, host picker, legacy
compatibility); 067 live syntactic symbol index (definitions/references/
workspace-symbol, imports/scopes, unsaved-buffer overlay, watcher, bounded
cache, multi-root ranking, C/Go/JS/Python v1 with TAGS fallback); 068 host/
agent UX (workspace-symbol picker, find references, jump history, agent-cli
ops, gvmd+gvm-libs profile roots recipe); 069 opt-in host-authorized LSP
provider behind the same contract (default-deny, lazy/bounded, crash/timeout
fallback); 070 options/roots polish, reproducible bench evidence, full gate,
and omnisearch handoff. Preserve symlink/secret safety rules and existing
`goto-definition`/`A-g d` behavior for single targets; owner direction 075
supersedes workspace path confinement, so profile `roots` are default search
roots, not security allow-lists. Serialize logic-go and host cards with active
cards as usual (details in the conflict rules). None edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

An **owner path-policy direction (075)** was recorded 2026-12-22 against
`main` at `132cd4d96` after pressing Dir `t` hit `path escapes workspace` on
symlink entries: Trich should be able to try access anything and let the OS,
Docker mounts, filesystem, and harness control what actually works. Card 075
removes app-level workspace/profile-root confinement across the native service
and host paths, updates the many confinement checks/docs, and supersedes
workspace-confinement clauses in queued cards 037/048/065-070. Container mount
selection (D25), role/capability checks, secret/token redaction,
atomics/no-partial-copy behavior, and canonical relative-path fixtures remain.

A **planner feed-up and owner feedback batch (072-074, 076-078)** was added
2026-12-22 against `main` at `132cd4d96` while 043/045/049/065/071 are active
(054 merged `0b4689b26`): 072 updates `agent-cli` semantic commands/fields for
duplicate-tab/pane layout, Dir bulk marks, `bury`, and read-only `code-mounts`;
073 (blocked on 059 after active 071 cleanup) exposes the `top`/processes
surface through `agent-cli` while preserving 058's visibility boundary and
063's action gate; 074 adds deterministic tests for the container OOM guards
and bounded ShellCheck wrapper from `ff548af02`; 076 adds Trich-style markdown
viewer parity (Dir Enter renders `.md`, `e` edits source, `view`/`rich`
command); 077 fixes transient big red Makefile ERROR spans while
paging/scrolling; 078 adds CSS syntax highlighting to the syntax library and
host. 072/073 touch agent-cli only; 074 touches dev-container wrapper/tests
plus native `trich-opencode-check.sh`/`m5/container-launch-check.mjs`; 075-078
are host/logic-go/syntax tracks serialized with active 045/049 and with each
other. Details in the conflict rules.

A **planner post-merge reconciliation (2026-12-22)** after 045/049/065/071
merged and 072/074/075 launched on `04df28883`: updated 059 to ready
(serialize logic-go source with active 075); 066 is ready after 065 merged
(`bc21e1fec`); refreshed 066-070 path clauses to follow 075 (profile roots are
default search roots, not allow-lists; `SYMBOLS.md` confinement sections must
be updated by 075/066-070; LSP capability/process/spawn bounds unchanged); 073
reflects merged 071; 076-078 are re-sequenced behind active 075; README
status/conflict rows updated.

A **review follow-up for todo 045 (079)** was added 2026-12-22: a normal host
exit with only a global-layer `core.theme.mode` (or `core.fontSize`) effective
value copies `theme`/`size_px` from the window-state bridge into the profile
opt table because `saveProfileWindowState` only skips those fields when
`option_changes` owns the key. 079 preserves global/profile isolation by not
persisting global-derived effective values as profile overrides while keeping
explicit host/profile theme/zoom persistence and existing bridge validation.

A **review follow-up for todo 049 (080)** was added 2026-12-22:
`logic-go/RESPONSIVENESS.md` cites worker commit `14f4d05ba` (parent
`40a2705f`, not reachable from `main`) and a branch/final-report reference as
the measured "After" source, so the committed before/after evidence cannot be
checked out reproducibly from main; 080 replaces those references with
reachable merged commit(s), verifies the measured tree/numbers, and keeps the
exact probe commands.

A **review follow-up for todo 065 (081)** was added 2026-12-22: `SYMBOLS.md`
has a contradictory `content_revision` stale rule (§1.2 vs §1.3), a wrong
gvmd/gvm-libs scenario-3 path with an inline self-question, drafting `?`
asides (`signature` v1 omission, references role rank), and ambiguous legacy
`goto-definition` query-id/counter semantics; 081 cleans these up declaratively
after merged 081, while serializing with active 075 path-policy and
preserving D27's approved direction/security boundary.

A **review follow-up for todo 043 (082)** was added 2026-12-22 after reviewing
merged `4d3657326`: host-tests/m5-perf/test-suite artifacts record pre-rebase
topic-branch commit `8c62021c0` and build-loop records `820f8bc7a` (neither is
reachable from `main`), while `latency-current.json` was not recaptured on
green main and still carries the todo 028 capture at `61ebd84fa` with high
shared-host loadavg; the provenance selftest only shape-checks `gitHead` so the
unreachable hashes pass 25/25. 082 recaptures latency and pins all forward
artifacts to clean reachable merged commits with honest docs/numbers, extends
the provenance check with reachability/negative coverage, audits remaining
absolute paths; with 057 merged (`92c7ad5fb`), 082 is ready now to build on its
build-loop/provenance work (serialize later bench overlap with 086).

A **review follow-up for todo 033/082 (092)** was added 2026-12-23 after
reviewing merged `2656c26d3`/`b6de3f95b` on `2982e6917`: 033 changed the
measurement harness after 082 captured artifacts at `ef5dd87d3`, so
`check-perf-provenance.mjs` fails 5/5 forward artifacts (`measured harness code
matches gitHead`), `check-build-provenance.mjs` fails both build-loop
artifacts, and `perf-gate-selftest.mjs` fails 2/32 checks; committed
`test-suite-current.json`/`host-tests-current.json` still lack 033's additive
timing schema despite bench README claims, and 033's required phase-1
before/after timing table/target progress is missing from docs. 092 recaptures
all forward artifacts on a clean reachable post-033 harness commit, aligns
measured-harness coverage/schema-validation docs, restores both provenance
checks + selftest, and records honest phase-1 timing evidence/target status
while serializing bench overlap with merged 086 `148865b85` clean `6f1a8fdae` recapture/harness/budget work and completed 092,
085 merged `fdbc7a512` Go launcher/active 094 Go store (coordinate shared
bin/README/logic-go README wording), and merged 089/090/091; 088
merged `de22e2685` changed measured harness files,
so 092 must recapture all five artifacts at a clean reachable post-088 commit
to avoid immediate re-stale.

An **owner prompt-editor direction (087)** was added 2026-12-22: prompts
should be real editors with the same convenience bindings as normal editable
buffers — for example the shell command in buffer prompt. 087 makes editable
prompts editor-backed (shared keymap/editing semantics, mark/region, kill
ring/yank roll, undo/redo, word/case/transpose, etc.) while preserving prompt
submit/cancel, history, completion, non-editable pickers/confirms, transient
non-persistence, and security; serialize host prompt/input/tests overlap with
active 075 and all host cards.

A **launcher/init architecture queue (083-086)** was added 2026-12-22 from
owner performance discussion. Node `cli_ready` startup is the dominant launcher
cost (~35-55 ms; quick runtime check: `node -e ''` ~47 ms median vs compiled
Go binary ~5-8 ms), while owner JS init authoring has low value and actual
`ext/init/init.native.mjs` is pure declarative data (22 `go`, 9 `bind`, 10
keyed `place`, no options/commands/roots/loops/imports; counts only, no
personal paths recorded). Sequence: **083** declarative profile init config
(`init.json`/effective `trich-init/v1` parity + migration + batched persistence)
-> **084** Go-readable dependency-free profile/global store decision +
migration (logic-go is stdlib-only/CGO_ENABLED=0/GOPROXY=off and today's stores
use `node:sqlite`) -> **085** Go launcher replacing the Node daily launcher
(no Node in spawn tree; CLI/profile/service/host/freshness/security parity; D12
direct host unchanged) -> **086** startup benchmark/budget/provenance refresh
using the desktop/init harness (rebase/adapt unmerged
`agent/trich-perf-init-config` `5dc6578c0`, fix synthetic fixture mismatch, clean
before/after results). 083 merged `2734c95ec`; 084 merged `6a9050315` (lead
approved the recommended dependency-free versioned JSON store with Node tools
+ Go stdlib reader/writer); **085 is done/merged `fdbc7a512`** (Go stdlib
launcher + thin no-Node POSIX `bin/trich` exec/freshness shim; cli_ready
38-60 -> 0.1-0.3 ms, ~2-6x faster cold/warm/restore; large cold 72 ms and
profile_config >2 ms reported). **086 is done/merged `148865b85`** (captured
clean at reachable post-088/post-085 `6f1a8fdae`: init-config harness absent/
owner-legacy/owner-declarative/large fixtures, m4/m5 doctor checks migrated to
declarative init.json+Go launcher, expanded measured-harness coverage, all 5
forward + build-loop-032 artifacts recaptured clean (69/69 host, 54/54 logic,
12/12 m5, ok:1 293307 ms meeting ≤300 s under CPU0 pin; latency 23/23 x2;
build-loop/m5-perf PASS), before/after launcher-init docs/budgets (owner-ratified
2026-12-23 D9 ≤150/250 ms via `d7afdfcea`, opt-in tracking and revisit after
048/phase-3; D12 unchanged), selftest 42/42; completed 092). **048 is done/merged `f43c8e240`**
(Go default supervisor/mount defaults + host Code-new mount checklist, focused
checks/Go/per-buffer PASS; real Docker M5-T5 remains owner/host blocked);
**081 is done/merged `0b73f9e89`** (final `SYMBOLS.md` consistency fixes);
**094 is done/merged `391eee083`** (Go global-read parent-dir parity);
**089 `9c06aa535`**, **090 `c93f26085`**, **091 `ff520e6ad`**,
**093 `e82d559f9`**, **095 `e414f5a26`**, **096 `7f37d6777`**,
**097 `97f9edd59`** are merged. 085/086 remain landed baselines; do not edit
personal `ext/init/`, live profiles, `LEDGER.md`, `STATUS.md`, or
`DECISIONS.md`.

A **test-speed phase-3 queue (089-091)** was added 2026-12-23 from owner
direction to push toward incredible test speed (a **≤30 s fast worker gate**
and a full all-coverage gate pushed toward **≤2 min**). Building on 033
(orchestration/timing/capture dedup/regression budget) and 088 (bounded stage/
host parallelism, shared Weston/setup reuse, sleep/flake fixes): **089** host
test runtime rewrite (in-process/direct C host tests for pure logic, persistent
Weston/host/service fixtures for E2E, split slow scripts like `test-editops.sh`
~47 s; targets full host ≤45–60 s / fast host ≤10–15 s); **090** logic-go test
harness conversion (replace Node check scripts/per-check service startups with
in-process/shared persistent Go tests, keep minimal protocol/socket/CLI E2E;
targets full logic-go ≤30–45 s stretch ≤20 s / fast ≤10–15 s); **091** tiering/
orchestration/sharding + 30 s fast gate/full ≤2 min target, coverage matrix
with no silent full-tier skips, lock policy (fast vs full), clean timing
baseline and enforced opt-in `perf-gate` budget. Sequence: 033 merged -> 088
merged `de22e2685` -> 089 `9c06aa535` || 090 `c93f26085` -> 091 `ff520e6ad`
(host 73/73 in 32.7s; logic 54/54 jobs6 ~20s; fast gate ~23s warm/full ~103s;
coverage matrix TEST-TIERS.md). 083/084/085/086 merged baselines
(`2734c95ec`/`6a9050315`/`fdbc7a512`/`148865b85`); 048 merged `f43c8e240`;
094 merged `391eee083`; 093 merged `e82d559f9`; 095 `e414f5a26`; 096
`7f37d6777`; 097 `97f9edd59`. Future test/doc work builds on merged 089/090/091
and recaptured forward artifacts at clean `e828ff0e2`; active work is 059
(logic-go processes) and 036 (host pending-key prefix), with remaining queued
cards serialized on their files. None edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`, personal `ext/init`/profiles, or production behavior.

A **planner status sync (2026-12-22)** after 072/074/079 merged on `8300c275b`:
active workers are 043 (bench) and 075 (p0 path policy); 080 merged. Updated
048/068/075/081 conflict references for the merged cards, recorded that 048
remains the next host slot after 075, and marked 081 blocked on 075's
`SYMBOLS.md` path-policy edit/merge (075 WIP has not committed that edit yet).

A **planner post-merge sync (2026-12-23)** after 075 merged `2241296d3` and 033/082
went active on `9f69f2ccd`: recorded 033 active WIP `6e0864a9c` (top-level
host scripts integrated, host/logic/m5 timing JSON + docs; bench timing-schema
edits coordinate behind active 082), 082 active WIP `13112cfcf`
(`check-perf-provenance.mjs`, selftest reachability/negative checks, path
sanitization), unblocked **081** as ready now (docs-only; launch before
066-069), marked 088 ready to follow active 033, cleared stale active-075
references from queued 035/039/048/059/066-070/076-078/083-085/087 cards/rows
(075 path-attempt policy is baseline), and added active-033 test-runner/
README/test.sh serialization + 083/084/085 `bin/trich` overlap notes for
048.

A **planner post-merge sync (2026-12-23 #2)** after 033 merged `2656c26d3`
(including merged 082 `b6de3f95b`) and 088 went active on `f54bba638`: marked
033/082 done, marked 088 active (shared runner Weston, parallel editops modes,
serial 078, bounded logic-go stage concurrency; remaining validation/
measurements/docs/report), and updated queued 035/039/048/059/060/063/066-070/
073/076-078/081/083-091 cards/rows to treat 033/082 as baseline and serialize
overlapping test-runner/test.sh/README edits with active 088. Kept **081**
ready-now before 066-069 and 083 lead-scheduled after 088 per owner.

A **planner sync (2026-12-23 #3)** after lead added 092 on `04157f969` and 088
advanced to WIP `53f7c3760`: updated 088 progress (logic timer/idle-hang removal,
O(n^2) long-line fixture fix, m5 bounded nested defaults + host/logic/m5 timing
docs; remaining validation/measurements/report), tied 092 to active 088's
harness/m5/docs overlap and post-088 clean capture, and added 092 to bench/
results serialization with merged 086 `148865b85`/queued 093 and 091 (092 completed via 086).

A **planner sync (2026-12-23 #4)** after 033 follow-up `fe4096282` and 088 WIP `dc13b75d2`: recorded the 033 watch-scope quiet-assertion follow-up fix, marked 033 done as `2656c26d3` + `fe4096282`, and updated 088 progress with 118 live-toggle churn wait cleanup (remaining validation/measurements/report).

A **planner sync (2026-12-23 #5)** after 088 WIP `ffe132eac`: recorded bounded syntax-host Weston cleanup, 118 churn-barrier docs, and m5 cleanup docs/check (checkpointed before container restart; remaining validation/measurements/report).

A **planner sync (2026-12-23 #6)** after lead's `5df142ff0` hotfix and
`df1e634ab` (088 resumed/rebased WIP `23b9ca8c0`): recorded 092 partial
completion (all five forward artifacts recaptured at reachable `fe4096282`,
provenance/build-provenance/selftest 32/32 restored) and narrowed 092 to
remaining expanded measured-harness coverage, README schema-claim alignment,
and explicit phase-1 target-progress evidence; still coordinate post-088
recapture if active 088 harness edits land first.

A **planner sync (2026-12-23 #7)** after 088 WIP `ce02c8903`: recorded serialized stage-19 global temp-cleanup scan + barrier docs and host-runner CLI flag preservation across heavy-lock re-exec; remaining measurement/acceptance validation and final report.

A **planner sync (2026-12-23 #8)** after 088 WIP `e975c560c`: recorded quoted stage background-pid cleanup and numeric ordering of logic-go stage timing rows; remaining measurement/acceptance validation and final report.

A **review follow-up for todo 088 (093)** was added 2026-12-23 after
reviewing merged `de22e2685` on `31be3e45a`: functional parallel runner/stage
behavior passed review reruns (`logic-go/test.sh --jobs 3` 54/54 in ~59.7 s,
`host-wayland/tests/run.sh --with-toplevel --jobs 3` 69/69 in ~123.2 s,
`--fast --jobs 3` 63 selected/2 skipped in ~79.6 s), but the required
phase-2 before/after timing table/load context/commands/breakdown is not in
committed docs (only a one-line status summary), default-serial post-088 PASS
proof and 078/118 repeat evidence are not recorded, and the full `m5/check`
10/11 m5-perf warm-first-frame failure has no measured disposition despite
088 changing m5 nested concurrency defaults. 093 records the phase-2 evidence
table/target progress (fast subset still misses ≤60 s), resolves/documents the
m5-perf outcome, and reconciles stale active-088 queue wording, serializing
bench/timing docs with merged 086 `148865b85`/completed 092 and queued 091; active 048 host/logic README overlap.

A **review follow-up for todo 084 (094)** was added 2026-12-23 after
reviewing merged `6a9050315` on `4a52aabf5`: store/migration/Node checks and
Go tests pass, but the Go global reader (`logic-go/profile_store.go`
`ReadGlobalStore`) skips parent-directory validation and accepts `global.json`
under a `0755`/symlinked global directory (the Go test explicitly expects
`0755` to succeed), while Node `inspectGlobalPath`/`readGlobalState` rejects it
with `global_store_invalid` and docs require parent `0700`/non-symlink/owned.
094 makes the Go reader enforce the same strict global-directory checks,
updates Go/check tests for `0755`/`0777`/symlink/missing cases (and optional
`bounds:null` parity), and serializes Go store edits with 085 merged `fdbc7a512`.

A **review follow-up for todo 085 (095/096)** was added 2026-12-23 after
reviewing merged `fdbc7a512` on `94f8a32f8`: Go tests/parity/wrapper checks,
launcher/profile checks, syntax/vet, and `m5/perf.mjs` pass (provenance
checks still await post-088/post-085 recapture in 086/092; `trich-check`
doctor only hits the pre-existing stale host binary environment warning). Two
real launcher polish/resource regressions were found: (1) `buildProfileDiagnostics`
reports `effective=unavailable` with zero counts and skips global-only mounts
for legacy-only `init.mjs` profiles even though `prepareProfileConfig` actually
continues with persisted/global options and the README documents that fallback,
so **095** makes status/doctor legacy-init diagnostics match launch behavior
without evaluating JS; (2) Go `readTailText` allocates/reads the entire
`service.log` for `logs`/`logs -f` initial tails whereas the retired Node
implementation scanned backward in bounded chunks, so **096** restores bounded
reverse-chunk tail scanning with exact output semantics and tests. Serialize
095/096 launcher test/docs edits with each other and shared README wording
with ready 094/queued 090; active 086 is bench/results/docs only.

A **planner sync (2026-12-23 #9)** after lead's `31be3e45a` (088 merged
`de22e2685`, 083 active): updated queue to mark 088 done, 083 active, 089/090
ready now after merged 088, 092 remaining work tied to a clean post-088
recapture, and cleared stale active-088 serialization refs across cards/rows.
Sync #10 (`9b5b6bfa9`) refreshed 083 WIP to `33fe2b808`.

A **planner sync (2026-12-23 #11)** after lead's `5fd9e453a` (083 merged
`2734c95ec`, 084 active with lead approval of the dependency-free versioned
file store): marked 083 done and 084 active (base `2734c95ec`, no WIP commits
yet), cleared stale active-083/WIP refs across cards/README, and updated 085
(blocked on active 084 only), 086 (harness/owner-shape baseline portion can
start now after merged 083; final after-capture waits for 085), 048/090/091/
092/093 conflict wording for active 084 profile/store + Go work.

A **planner sync (2026-12-23 #12)** after 084 advanced to WIP `ddfa50a15`
(`c1ab1d26b`/`1d114c334`/`ddfa50a15`): recorded JSON store (`trich-profile-store.mjs`),
legacy migration tool (`trich-profile-migrate.mjs`), profile CLI/config switch
with zero-write steady state (`trich-profile-config.mjs`/`trich-profile.mjs`),
and launcher diagnostics/state JSON reads (`trich`); remaining Go stdlib
reader/writer or explicit 085 handoff, option-schema parity, migration/
security/concurrent-writer tests, docs/measurements/report. Refreshed
verified-against main to `15422ba28` and active-084 WIP refs across cards/README.

A **planner sync (2026-12-23 #13)** after 084 advanced to WIP `837f228c4`
(`605bfbf97` Go stdlib store/option-schema parity/fixtures/benchmarks,
`9941390e3`/`f86367434`/`740a193c3` JSON-store check updates + parity/store
checks, `837f228c4` PROFILE-STORE decision/schema/migration docs + Go
benchmarks): 084 implementation appears feature-complete on branch; remaining
worker full focused validation/Go tests and final report. Updated WIP refs,
noted active 084 touches `logic-go/README.md`/`README.md` for
092/093 coordination, and flagged 085 to reuse active 084 Go store/option
schema rather than duplicate.

A **planner sync (2026-12-23 #14)** after lead's `4a52aabf5`/`bf4939b83`
(084 merged `6a9050315`, 085 active base `6a9050315` with approved bounded Go
launcher + thin no-Node POSIX `bin/trich` shim, new review follow-up 094
ready): reconciled stale active-084/WIP refs across cards/README to 084 merged,
updated 085 to active base `6a9050315` with 094 coordination before/with
launcher, 094 verified-against main/worker wording (planner owns todo wording),
086 to active-085 final capture after merged 083/084 baseline, 048/060/090/091/
092/093 serialization for active 085 Go launcher + ready 094 Go store, and
089/081/087 wording for active 085/094 being disjoint from host/docs/stores.

A **planner sync (2026-12-23 #15)** after active 085 advanced to WIP
`44cc44411` ("WIP Go launcher port with POSIX wrapper"): recorded the Go
launcher port under `logic-go/{cmd/trich,internal/launcher/*,
launcher_export.go}` + Makefile target changes and thin no-Node POSIX
`bin/trich` wrapper replacing ~6.3k Node lines; remaining checks/unit/
parity tests, no-Node assertion, README/docs, before/after measurements and
final report. Refreshed verified-against main to `42a78845d` and active-085
WIP refs across cards/README; noted 094 parity still needs coordination with
shared `logic-go/profile_store.go` work.

A **planner sync (2026-12-23 #16)** after planner hygiene `603bc3573` and 085
advancing to WIP `5a25ced15` (`0906483af`/`5a25ced15`): recorded ported
`bin/trich-check.sh`, Go unit tests (`launcher_test.go`), JS parity/
wrapper tests (`parity_test.go`, `wrapper_test.go` with failing fake `node`),
and README/bin launcher/no-Node docs; remaining full validation/freshness
checks, before/after measurements, 094 Go global-read parity coordinate, final
report. Refreshed WIP refs across cards/README.

A **planner sync (2026-12-23 #17)** after lead's `27307b17d` (085 merged
`fdbc7a512`, 086 active base `fdbc7a512`): reconciled stale active-085 WIP
refs across cards/README to 085 done/merged, updated 086 to active base
`fdbc7a512` with no WIP commits yet (recapture all 5 forward + build-loop-032
artifacts clean post-085, init-config harness/owner fixtures, budgets/docs/
provenance; serialize bench/results/docs with 092/093/091), and updated
048/060/081/083/084/089/090/091/092/093/094 overlap wording for merged 085 +
active 086 + ready 094.

A **planner sync (2026-12-23 #18)** after lead's `bdc603266` (added 085
review follow-ups 095/096 ready: legacy-only init.mjs diagnostics effective
options/counts + global-only mounts parity; bounded reverse-chunk `logs` tail
scanning; active 086 base `fdbc7a512` still no WIP commits): refreshed
verified-against main to `bdc603266` across touched cards, kept 095/096 ready
and serialized with each other (`launcher_test.go`/README) and shared
`logic-go/README.md` wording with 094/090, corrected 085/095/096 wording to
active 086 bench/results/docs (not docs-only) and to-be-recaptured artifacts.
No new cards.

A **planner sync (2026-12-23 #19)** after active 086 advanced to WIP
`59b999579` ("add Go/declarative init startup harness and provenance
coverage"): recorded the new init-config startup harness/fixtures, bench
source-tree provenance/warning/zero-write tracking, launcher/init provenance
coverage, measured-harness timing-file coverage and capture cpuAffinity in 086
card/README/active block; updated 092 to rebase/coordinate on 086's already-
landed measuredHarnessCode timing files + cpuAffinity rather than duplicate;
refreshed verified-against main to `90593dda0`. No new cards.

A **planner sync (2026-12-23 #20)** after active 086 advanced to WIP
`0cf313dfd` ("update m4/m5 doctor checks for Go launcher and extend harness
provenance"): recorded m4/combined-host.sh and m5/workflow-host.sh doctor
fixture migration from legacy init.mjs+Node launcher to declarative
init.json (`trich-init-input/v1`)+bare bin/trich, and check-perf-
provenance measuredHarnessCode extension to m4/check.mjs, m4/combined-host.sh,
m5/workflow-host.sh, oracle/run.mjs; updated 086 card Touches/status/progress
and README row/intro/active block #20, refreshed verified-against main to
`729092e03`, and flagged 092 to rebase/recapture after 086 rather than
duplicate the expanded measured-harness coverage. No new cards.

A **planner sync (2026-12-23 #21)** after lead's `063921bd9` (086 merged
`148865b85`, 048 done/merged `f43c8e240` base `148865b85`): marked 086 done/merged with final
commits `cd3fc2946`/`6f1a8fdae`/`7e91233e8`/`148865b85` and clean `6f1a8fdae`
capture/budgets/provenance; verified 092's remaining acceptance checks on main
(`check-perf-provenance.mjs`, `check-build-provenance.mjs`, `perf-gate-selftest.
mjs` 42/42 PASS) and marked 092 done via merged 086 `148865b85`; set 048 done/merged `f43c8e240`
and reconciled active-086/queued-048/partial-092 wording across cards/README
(048 host/logic/README/test.sh overlap serialization with 089/087/090/094/095/
096); refreshed verified-against main to `063921bd9`. No new cards.

A **planner sync (2026-12-23 #22)** after active 048 advanced to WIP
`f30bb97a5` ("default supervisor resolution, mount defaults/values, launcher
diagnostics"): recorded Go launcher default supervisor discovery/readiness/
doctor/status/service wiring, service-side supervisor candidate resolution,
mount candidate `value`/omitted-null default candidates/create_mode semantics,
and test/per-buffer-check coverage in 048 card/README/active block #22; noted
048 WIP already touches `internal/launcher/{commands.go,doctor.go,service.go,
launcher_test.go,supervisor.go}` and shared logic-go test.sh/README/bin docs so
095/096/094/090 must serialize; refreshed verified-against main to `5eda8e7f5`.
No new cards.

A **planner sync (2026-12-23 #23)** after active 048 advanced to WIP
`ff00a4f70` ("host Code-new mount checklist, launcher checks, docs"): recorded
host Wayland Code-new container mount checklist overlay/input/pointer/script
hooks, service-client read-only `code-mounts` request/parse, `tests/129-code-
mounts.sh`/`101-messages.sh`, launcher default-supervisor checks, and bin/
logic-go/host README docs in 048 card/README row/active block #23; updated 087/
089 overlap warnings for 048 host tests/prompts/service-client/README edits;
refreshed verified-against main to `faa389df5`. No new cards.

A **planner sync (2026-12-23 #24)** after active 048 advanced to WIP
`3ada77847` ("update legacy no-adapter and code-mounts expectations"): recorded
`agent-cli/semantic-demo.mjs` candidate `value`/defaults/`create_mode=
unavailable` expectations, `logic-go/code-session-check.mjs` explicit missing
`--opencode-supervisor` -> `supervisor_unavailable` no-mutation expectation,
and `host-wayland/tests/101-messages.sh` regex-escaping for supervisor_unavailable
yell/status/messages expectations in 048 card/README row/active block #24;
refreshed verified-against main to `44fec3b0c`. No new cards.

A **planner sync (2026-12-23 #25)** after owner asked to schedule 089/090:
marked both **scheduled by owner request** in cards/README while keeping them
queued (no worker launched yet). Active 048 hard file conflicts on 089 host
tests/Makefile/README and 090 logic-go test.sh/README mean launch them next as
soon as 048 merges clears those files (or assign explicit file splits); keep
088/086 baselines and 033 timing schema. No new cards.

A **planner sync (2026-12-23 #26)** after lead's `d7afdfcea` (owner-ratified
D9 Go/declarative launcher budgets via `d7afdfcea`, opt-in tracking, revisit
after 048/phase-3 089-091), `56af4c398` (authoritative hard deps / hard file
conflicts / doc-only coordination taxonomy and queue launch rules), and
`832619c37` (089/090 scheduled next after active 048 clears shared files):
updated 086 card/README current references from proposed to owner-ratified D9
≤150/250 ms budgets (`d7afdfcea`, revisit after 048/phase-3), preserved lead's
new conflict taxonomy and 089/090 scheduled-next rows/notes, and refreshed
verified-against main to `832619c37`. No new cards.

A **planner sync (2026-12-23 #27)** after lead's `43953c0c6` (merged 081
`logic-go/SYMBOLS.md` contract consistency fixes), `7c5ea376b`/`2a12997ec`
(containers rely on image `tini` PID 1; drop subreaper/`--init` test
workarounds), and launch of 094 on `agent/trich-todo-094-global-store` base
`43953c0c6` (no WIP commits yet): marked 081 done/merged `43953c0c6` and
066-069 081 dependency satisfied, set 094 done/merged `391eee083` and active block #27 (048 WIP
`3ada77847` + 094 done/merged `391eee083`), refreshed verified-against main to `43953c0c6`.
No new cards.

A **planner sync (2026-12-23 #28)** after main `17b6c0c71` (includes merged 081
`43953c0c6`, active 094 on base `43953c0c6`, active 048 WIP `3ada77847`, and
tini commits `7c5ea376b`/`2a12997ec`): re-scoped **037** to ready (075 removed
confinement and planner verified `open-dir "/"` now lists root entries, but
`//tmp` child/selection paths and synthetic `parent:"."` remain plus missing
explicit root coverage), marked **040** blocked on hard dep 039, and added
review follow-up **097** ready (container entrypoint overrides `codesh
--entrypoint bash` and `trich-opencode --opencode-bin` bypass image tini after
`--init` removal; restore PID 1 reaping with fake-runtime argv assertions).
Refreshed touched cards/rows verified-against to `17b6c0c71`; active 048/094
still hold host/logic-go/launcher files as noted. No new cards beyond 097.

A **planner sync (2026-12-23 #29)** after lead/worker merges through main
`d63ed6a5f` (034 `28f51b8c8`, 035 `4892e73b4`, 048 `f43c8e240`, 089
`9c06aa535`, 090 `c93f26085`, 091 `ff520e6ad`, 093 `e82d559f9`, 094
`391eee083`, 095 `e414f5a26`, 096 `7f37d6777`, 097 `97f9edd59`, final 081
`0b73f9e89`; active 059 WIP `ebbaa6a4b` on `agent/trich-todo-059-processes`,
active 036 on `agent/trich-todo-036-key-prefix` with no WIP commits yet):
reconciled stale current-card/board refs to active 048/094 and queued
089/090/093, refreshed remaining ready/blocked cards against active 059
(logic-go) and 036 (host) hard file conflicts, corrected 081's merged hash to
reachable main `0b73f9e89`, and rewrote the stale active block. No new cards
needed; queue remains rich with ready 037/038/039/047/066/076/077/078/087 and
blocked 040/060-064/067-070/073.

A **review follow-up for container tini init (097)** was added 2026-12-23
against main `17b6c0c71`: `7c5ea376b` switched the image to tini PID 1 and
removed `--init` from container runs, but `bin/codesh --entrypoint bash` and
`bin/trich-opencode.mjs` `--opencode-bin` overrides replace the image
ENTRYPOINT and therefore lose tini with no `--init`; 097 restores reaping for
every entrypoint-overridden run while keeping default image-entrypoint paths
free of double init, extends fake-docker/fake-runtime tests, and serializes
`trich-opencode.mjs` with active 048's declared ownership.

A **planner sync (2026-12-23 #30)** after main advanced to `4b8eb60d3`
(including direct host icon-font commit `9d5de94a4`, which adds fetched MIT
mode icons with procedural fallback in
`host-wayland/{host_render.c,host_internal.h,host_platform.c,host_special_views.c,host_cache.c,wayland-host.c,Makefile,tests/host_unit_tests.c,README.md}`
plus `bin/trich-fetch-icons`): refreshed active/ready card
verified-against refs to `4b8eb60d3`, noted the `9d5de94a4` host changes in
036's rebase/carry guidance (active 036 still has no WIP commits; active 059
WIP remains `ebbaa6a4b`), corrected 066's satisfied 081 hash to `0b73f9e89`,
and cleaned 087's stale duplicated header/conflict wording. No new cards
needed; ready queue remains 037/038/039/047/066/076/077/078/087 with hard file
conflicts against active 059/036, blocked chain 040/060-064/067-070/073.

A **planner path-policy sweep (2026-12-22)** against `a38ccb7da` updated queued
ready cards `035` (About path clicks), `037` (root/absolute Dir), `039` (VC/
Git path/worktree discovery), and blocked `063` wording to follow owner
direction `075`: attempt absolute/`..`/symlink paths, return normal OS/
structured errors when denied, keep token/secret and credential redaction, and
serialize host/logic-go overlap with active `075`.

The baseline `tests/093-gutter.sh` failure is fixed (stale step-4 expectation
now matches the clicked point `active_line=2`; standalone PASS), and
`078-m7-tree-sitter.sh` can still flake under parallel load. Queued owner feedback removing top-bar save/mode icons and `[+]`
and replacing the word Dir with a tab icon/breadcrumb is already satisfied on
current main (see `e7c4e028f`/`3cf81b3f8` and the Dir tab icon handling in
`host_render.c`); verify on live owner run before filing duplicate work.

## How to launch a todo

From `/home/matt/src/trich` (no `--dir`, so the child appears in the UI):

```sh
cd /home/matt/src/trich
nohup setsid subsession --timeout 1800 \
  --title "$(sed -n '1s/^# //p' todo/003-add-tab.md)" \
  "$(cat todo/003-add-tab.md)" \
  >/tmp/opencode/sub-003.log 2>&1 </dev/null &
```

The worker creates its own worktree from current `main` as described in its
card, commits one native-only commit, and reports the hash and test results.
The lead rebases/merges and runs the post-merge gate. When marking a todo
`done`/merged, the lead also bumps the patch component of the root
`package.json` `"version"` by one (for example `0.1.2` -> `0.1.3`), one bump
per completed todo card, in the landing/merge commit for that card. Do not
bump for planner/todo-queue-only syncs or WIP merges; the host About version
is read from `package.json` via generated `build/trich_version.h`.

## Status board

The lead updates `Status:` in the card and/or this table when launching and
merging, and bumps the `package.json` patch version for each newly merged todo
card. Workers do not edit this directory unless a card says so.

| ID | Title | Priority | Area | Touches | Conflicts | Status |
| --- | --- | --- | --- | --- | --- | --- |
| 001 | Split `test-headless.sh` into feature scripts + fast host test runner (filter/timeout/timing/jobs) | p1 | test refactor / test speed | `host-wayland/test-headless.sh`, new `host-wayland/tests/*` (lib/scripts/runner), `Makefile`, `README.md` | requires host-wayland quiescent | done: merged `e4f52b34a` |
| 002 | Split `wayland-host.c` into cohesive modules | p1 | host refactor | `host-wayland/wayland-host.c`, new `host_*.c/.h`, `Makefile` | requires 001 + host-wayland quiescent | done: merged `527a55f49` |
| 003 | Add tab (`C-t` / `add tab`) | p1 | editor / layout | `logic-go/{view_ops.go,views.go,restore.go}`, `host-wayland/{wayland-host.c,test-headless.sh,README.md}` | host-wayland.c + layout; serialize | done: merged `b96e2b945` |
| 004 | Goto line (`A-g l` / `goto line`) | p1 | editor | `host-wayland/{wayland-host.c,test-headless.sh,README.md}` | host-wayland.c; serialize | done: merged `696aaac72` |
| 005 | Top/bottom of pane (`A-,` / `A-.`) | p2 | editor | `logic-go` edit keys/core, `host-wayland/{wayland-host.c,test-headless.sh,README.md}` | host-wayland.c; serialize | done: merged `cf78c5b7d` |
| 006 | About buffer + describe command (`C-h a`, `C-h c`) | p2 | help / UI | `host-wayland/{wayland-host.c,test-headless.sh,README.md}` | host-wayland.c; serialize | done: merged `61cfdf5e3` |
| 007 | Real Wayland key path: stop modifier repeat + extend key tests | p1 | input correctness | `host-wayland/{wayland-host.c,test-keys.sh,README.md}` | host-wayland.c; serialize; rawkey tests already landed in `499b28851` | done: merged `a7740d7c8` |
| 008 | Opencode session import scope + explicit attach + diagnostics | p1 | logic-go / Code | `logic-go/{opencode_http.go,opencode.go,service.go,view_ops.go,main.go}`, new check script, `logic-go/test.sh` | logic-go only; parallel-safe with host cards | done: merged `fc3fa2530` |
| 009 | Interactive latency harness + baseline budgets + checked D12 build-loop gate | p1 | host perf / measurement | `host-wayland/{wayland-host.c,README.md}`/modules, tests, new harness + `bench/build-loop.mjs` + bench docs | host-wayland serialize; start after 001/002; lead records budget | done: merged `c77842c3b` |
| 010 | Host renderer hot path: optimized build, glyph/shaped-line caches, dirty redraw | p1 | host perf / rendering | `host-wayland/` render/platform modules, `Makefile`, tests/README | host-wayland serialize with 009/011/012; needs 001/002 | done: merged `8ada2314a` |
| 011 | Dir hot path + bounded windowed listing + windowed v2 default | p1 | logic-go / Dir / launcher | `logic-go/{dir.go,views.go,view_ops.go,service.go}` + checks; `bin/trich*`; `host-wayland/{service-client.c,service-client.h,wayland-host.c}` for windowed listing | logic-go serialize with 012/025; host-wayland serialize with 010/012; after 009 recommended | done: merged `7cd195a13` (51/51 logic-go, dir-latency, launcher check, 117 twice; 093-gutter baseline failure remains) |
| 012 | Input pipeline + seq policy: nonblocking input, no dropped window edits | p1 | input pipeline / protocol | `host-wayland/` input/event-loop/service-client modules + tests; `logic-go/{service.go,socket.go,PROTOCOL.md}` if additive; host tests | host input serialize with 010; logic-go serialize with 011/025; lead/owner approve any seq/protocol change | done: merged `7da3b247d` (ordered input queue + bounded conflict retry; 51/51 logic-go, 118 twice, launcher check, host suite PASS) |
| 013 | Mouse text selection in editable views (drag, shift-click, double/triple click) | p1 | editor input / pointer | `host-wayland/{wayland-host.c,tests,README.md}`; `logic-go`/slice core only if atomic selection command added | host pointer serialize with 012/014/017; Go addition coordinate with 011/012 | done: merged `8af9a5e55` |
| 014 | Clickable Code rows and row actions | p1 | Code cockpit / pointer | `host-wayland/{wayland-host.c,service-client.c,service-client.h,tests,README.md}`; `logic-go/{opencode.go,view_ops.go,service.go,PROTOCOL.md}` only if action indexing additive | host serialize with 012/013/017; logic-go serialize with 011/012 | done: merged `f846efa60` |
| 015 | Code prompt editing parity + prompt history | p1 | Code cockpit / prompt input | `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,test-saveas.sh,test-clipboard.sh,README.md}` | host prompt/input serialize with other host cards | done: merged `f40240a2d` |
| 016 | Code agent/model selection and status | p1 | Code cockpit / opencode adapter | `logic-go/{opencode.go,opencode_http.go,view_ops.go,service.go,restore.go,PROTOCOL.md,tests}`; `host-wayland/{service-client.c,service-client.h,wayland-host.c,README.md,tests}` | logic-go serialize with 011/012; host serialize with host cards; additive protocol with lead | done: merged `1b6c82b82` |
| 017 | Clickable prompt overlays, pickers, and Man links | p2 | host pointer / overlays / help | `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,README.md}` | host pointer/overlay serialize with 013/014 | done: merged `a872da95c` |
| 018 | Electron keymap parity: `C-x o` open line + `C-x d` open directory | p2 | editor keys / commands / Dir | `logic-go` core/editkeys/tests, `slice/trich_slice.c`, host `wayland-host.c`/tests/README, scenarios if core command added | host serialize; core/slice coordinate with 011/012 and globalkeys port (now merged `696aaac72`) | done: merged `c9d96d5d1` |
| 019 | External file-change detection, modified-on-disk indicator, save conflict guard | p1 | editor files / service watcher / host status | `logic-go/{service.go,views.go,save.go,saveas.go,restore.go,main.go,PROTOCOL.md,tests}`; `host-wayland/{service-client.c,service-client.h,wayland-host.c,tests,README.md}` | logic-go serialize with 011/012/020/021/022/023; host serialize with host cards | done: merged `8112caa58` |
| 020 | Enter/newline parity: `new line and indent`, `C-j`/`A-j` new line, comment continuation | p1 | editor keys / core editing | `logic-go/{core.go,editops.go,editkeys.go,tests}`; `slice/trich_slice.c`; `host-wayland/{wayland-host.c,tests,README.md}`; scenarios/contract fixtures | core/slice serialize with 018/021; host serialize with host cards | done: merged `dc69a8ac2` |
| 021 | Local dabbrev completion (`A-/` / `complete`) | p2 | editor completion / core commands | `logic-go/{core.go,editkeys.go,editops.go,tests}`; `slice/trich_slice.c`; `host-wayland/{wayland-host.c,tests,README.md}`; scenarios if new command | core/slice serialize with 018/020; host serialize with host cards | done: merged `4570893c2` |
| 022 | Resizable split panes/frames with divider drag and persisted ratios | p2 | layout / pointer / restore | `logic-go/{views.go,view_ops.go,restore.go,service.go,PROTOCOL.md,tests}`; `host-wayland/{service-client.c,service-client.h,wayland-host.c,tests,README.md}` | layout/restore serialize with 003/011/018; host pointer/layout serialize with 013/014/017 and active UI work | done: merged `611146239` (split ratios/resize op + host divider drag; 52/52 logic-go, 121 twice, full host 60/60 PASS) |
| 023 | Safe quit/restart/close guard: unsaved buffers and busy Code agents | p1 | lifecycle / save safety / Code cockpit | `logic-go/{service.go,save.go,saveas.go,views.go,opencode.go,restore.go,PROTOCOL.md,tests}`; `host-wayland/{wayland-host.c,service-client.c,service-client.h,tests,README.md}` | host serialize with host cards; logic-go save/service serialize with 011/012/019/020/021/024; integrates with 019 conflict | done: merged `f6125674d` (safe quit/restart guard + save-all; 51/51 logic-go, 119-safe-quit twice; worker cancelled at timeout before final report) |
| 024 | Close buffer parity: `C-x k` / `close buffer`, dirty save prompt, remove buffer and views | p1 | editor lifecycle / keymap / tabs | `logic-go/{view_ops.go,views.go,core.go,service.go,restore.go,PROTOCOL.md,tests}`; `host-wayland/{wayland-host.c,tests,README.md}` | host serialize with 013/014/017/018/022/023; logic-go views/restore/save serialize with 011/019/020/021/022/023 | done: merged `5ad0affaa` (Dir `bd93363b0`; prompt/special `0b0d6ca87`) |
| 025 | Service view snapshot hot path: per-view caches/revisions, Code/external rows, publish coalescing | p1 | logic-go / view snapshots / Code streams | `logic-go/{views.go,service.go,opencode.go,opencode_http.go,PROTOCOL.md}`, windowed-view checks, test.sh/README | logic-go views/service serialize with 011/012/016/019/023/024; after 009; host only if revision/windowed semantics change | done: merged `776e7e521` |
| 026 | Assist sidebar shell and contextual summary (no verbose top-bar status) | p1 | host UI / sidebar / status surfaces | `host-wayland/{wayland-host.c,service-client.c,service-client.h,tests,README.md}`; `bin/trich` only if window-state bridge persists sidebar state | host serialize with 013/014/017/018/022/023/024 and active UI work; pointer 013/014/017; divider 022; logic-go only if needed, coordinate 011/012/025 | done: merged `244e48a58` |
| 027 | Assist sidebar mode extras and clickable navigation (Dir / Code / Man / editor) | p1 | Assist sidebar / contextual actions / Code-Dir workflow | `host-wayland/{wayland-host.c,service-client.c,service-client.h,tests,README.md}`; `logic-go/{views.go,dir.go,opencode.go,service.go,PROTOCOL.md,tests}` only if additive snapshot fields needed | depends on 026; host serialize with 013/014/017/018/022/023/024/026 and active UI work; Code coordinate 016, Man/pointer 017, snapshot 011/012/025 | done: merged `2522d23d7` (Dir counts/Code Sessions, Code lanes, Man sections, editor Pages, clickable rows; 120/116 twice + test-keys + full host check PASS) |
| 028 | Performance baseline refresh + regression gate | p0 | performance measurement / maintenance | `bench/{latency.mjs,README.md,LATENCY.md,BASELINE.md}`, `bench/results/*`, new `bench/perf-gate.mjs` | bench/docs only; coordinates additively with 029/033; no host/logic-go source | done: merged `e507b04cf` (23/23 latency x2, comparator self-test 11/11, build-loop/test-suite artifacts; pre-existing failures recorded) |
| 029 | Launcher end-to-end startup fast path + host build freshness | p0 | launcher startup / build freshness | `bin/{trich,trich-profile.mjs,trich-profile-config.mjs,trich-check.sh,README.md}`, optional `bench/bench.mjs` launcher target | launcher-owned; `bench.mjs` additively with 028; fixes missing host module dependency list | done: merged `10e225041` (Makefile-derived freshness, launcher e2e bench/check PASS) |
| 030 | Interactive latency floor: profile/cut remaining input→commit/frame gap | p1 | host performance / input / frame pacing | `host-wayland/{wayland-host.c,host_input.c,host_input_queue.c,host_latency.c,host_render.c,service-client.c,host_internal.h}`, host tests/README; `bench/latency.mjs` additively | host-wayland serialize with all host cards; logic-go only narrow measured fix (coordinate 031/032) | done: merged `bc6c8be9d` (frame pipeline/partial-redraw fixes; focused 122/113/110 twice + 118 PASS; pre-existing 030-unified red tracked 041/042) |
| 031 | Service responsiveness under load: async large Dir navigation, watcher idle cost, stream/large-file snapshots | p1 | logic-go service performance | `logic-go/{dir.go,dir_watch.go,view_ops.go,views.go,viewcache.go,service.go,socket.go,file_watch.go,core.go,restore.go,opencode.go,PROTOCOL.md,README.md}`, checks/`test.sh`; host only if additive | logic-go serialize with all logic-go cards; host serialize with 030; after 028 recommended | done: merged `6a523329d` (53-stage logic-go suite + responsive checks PASS; async Dir/watcher backoff) |
| 032 | Build-loop: bring Go incremental rebuild inside D12 budget | p1 | build performance / logic-go structure | `logic-go/` package split/new subpackages, `logic-go/{Makefile,trich-service,test.sh,warm.go,README.md}`, build-key/freshness, `bench/build-loop.mjs` additive | logic-go-wide refactor; serialize with 031; coordinate launcher freshness with 029; lead/owner decision if anchor/split scope changes | done: merged `5126c66ab` (service/adapter/model split; adapter incremental 0.97 s wall/1.91 s CPU PASS; root package split deferred) |
| 033 | Test throughput phase 1: bounded orchestration, per-stage timing, and regression budget | p0 | test infrastructure / orchestration + timing / regression budget / capture dedup | `host-wayland/{Makefile,tests/*,test-*.sh,README.md}`, `logic-go/test.sh` timing only, `m5/check.mjs`, `bench/{test-suite-capture.mjs,perf-gate.mjs,perf-gate-selftest.mjs,README.md,results/*}` additive, small `bin/with-heavy-lock` only if needed | phase 1 complete; merged `2656c26d3` + follow-up `fe4096282` (watch-scope quiet assertion ignores pre-close flushed events; includes merged 082 followed by bench README selftest-count alignment); 075/082/088 merged (088 `de22e2685` built on 033 schema; 083 merged `2734c95ec`; 084 merged `6a9050315`; 089/090 ready); preserve 033 timing schema/results, 043 comparator/056/057/082 provenance/418d lock; keep assertions/coverage identical; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `2656c26d3` + `fe4096282` + refreshed baseline artifacts `5df142ff0` (host/logic/m5 timing, runner top-level, routine capture dedup; fe4096282 routine ok:1, build-loop+latency PASS, provenance/selftest 32/32) |
| 034 | Tabs belong to the window/area (one top tab bar, hidden at 0 tabs) | p1 | layout / tabs / host UI / restore | `logic-go/{views.go,view_ops.go,restore.go,service.go,PROTOCOL.md,tests}`; `host-wayland/{service-client.c,service-client.h,host_render.c,host_input.c,host_special_views.c,host_assist.c,host_commands.c,wayland-host.c,tests,README.md}` | all layout/restore/tab and host UI work serializes; area tab owns split layout; split duplicates current view; backward-compatible restore | done: merged `28f51b8c8` 2026-12-23 (area/window tabs + one top tab bar hidden at 0, per-tab pane layouts, area tab commands/click geometry/restore/legacy migration, host special-view layout scoping, dirty-redraw/partial-redraw and tab-bar offset fixes; host check 73/73 x2 PASS, logic-go 54/54 + go test PASS) |
| 035 | About buffer: clickable paths, PID, and Trich version | p2 | host UI / About help view | `host-wayland/{host_special_views.c,host_internal.h,host_input.c,host_render.c,host_platform.c,wayland-host.c,Makefile,tests/104-about-describe-command.sh,README.md}` | 075/033/082 merged; path-attempt policy is baseline (attempt OS paths, redact secrets); host special/pointer/input/render serialize with all host cards; tests/README/Makefile edits serialize with queued 089 | done: merged `4892e73b4` (About Version from root package.json via generated build/trich_version.h, Host PID, clickable dir_link path model with pointer/cursor/scaled hit-testing for open-dir/open-file incl absolute/outside-work attempts, bounded about_link logs, profile-config service_text redaction, README + tests/104 updates; host check 73/73 PASS, 104 x2 PASS) |
| 036 | Show pending key sequences in the top bar while typed | p2 | host input / status bar feedback | `host-wayland/{host_input.c,host_input_queue.c,host_render.c,wayland-host.c,host_internal.h,tests,test-keys.sh,README.md}` | **Hard deps:** none. **Hard file conflicts:** active 059 is logic-go only (disjoint); host input/render/trich-host/internal/tests/README overlap same-file host cards (037/038/039/040/047/066/076-078/087)—clear/split. **Doc-only coordination:** host README/test numbering with those cards. | done: merged `91848eec2` (top-bar bracketed pending prefix display, pending_sequence show/clear/context clearing, precedence over prompts/overlay/echo, README + tests/130 + 099 + test-keys; host check 74/74 PASS, focused x2 PASS) |
| 037 | Dir root `/` / absolute directory navigation works (not blank) | p1 | Dir listing / navigation / path access (owner direction 075) | `logic-go/{dir.go,dir_place.go,fileops_confine.go,views.go,PROTOCOL.md,path-access-check.mjs,dir-check.mjs,dir-bulk-check.mjs}`; `host-wayland/{host_prompts.c,host_commands.c,service-client.c,service-client.h,wayland-host.c,tests/086-open-prompts.sh,tests/*.sh,README.md}` | **Hard deps:** none (075 merged; 048/081/094 done). **Hard file conflicts:** active 059 logic-go `views.go`/`PROTOCOL.md`; active 036 host `wayland-host.c`/tests/README; wait/clear or explicit split. **Doc-only coordination:** logic-go README/test.sh and host README/test numbering with active 059/036 and ready 038/039/047/066/076-078/087. | done: merged `1df05f5f0` (canonical root/absolute Dir paths/title/parent/up/back, root watcher top-level only, host `C-x d /` root submit + absolute parent/marked-child/status/PPM coverage; `133-dir-root.sh` + `dir_root_test.go` + path-access/docs; logic 55/55 + focused x2 + full host 77/77 PASS) |
| 038 | Man page rendering uses Trich colors/emphasis, not all-bold text | p1 | Man viewer / host renderer / man style model | `logic-go/{man.go,service.go,PROTOCOL.md,tests}` if style spans added; `host-wayland/{service-client.c,service-client.h,host_render.c,host_special_views.c,README.md,tests/088-man.sh}` | **Hard deps:** none. **Hard file conflicts:** active 059 logic-go `service.go`/`PROTOCOL.md`; active 036 host `host_render.c`/`wayland-host.c`/`host_internal.h`/README/tests; wait/clear or explicit split. **Doc-only coordination:** host/logic README/tests with active 059/036 and ready 039/047/066/076-078/087. | done: merged `42936c7d2` (Man sparse style spans from overstrike/SGR/headings/links + host palette emphasis rendering preserving geometry/plain contracts; PROTOCOL/README + man-check/Go tests + `135-man-style.sh` dark/light PPM/link coverage; logic 55/55 + focused 135/088/115 x2 + full host 78/78 PASS 33.8s unit 88/0) |
| 039 | VC/Git integration and commands (`C-x v =`, diff/status/log) | p1 | VC/Git service + editor/Code surfaces + host commands | `logic-go/{vc.go or new,service.go,PROTOCOL.md,tests}`; `host-wayland/{host_commands.c,host_prompt*.c,service-client.*,host_render.c,host_input.c,README.md,tests}` | **Hard deps:** none (075/089/090/091 merged). **Hard file conflicts:** active 059 logic-go `service.go`/`PROTOCOL.md`/`README.md`/`test.sh`; active 036 host `host_render.c`/`host_input.c`/`wayland-host.c`/`host_internal.h`/README/tests; wait/clear or explicit split. **Doc-only coordination:** host/logic README/test numbering and bench/test docs with active 059/036 and ready 038/047/066/076-078/087. | done: merged `7feddfecd` (read-only async VC/Git service info/status/log/diff + cancel with argv-only git/bounds/path attempts/075/roles/redaction; host C-x v prefix diff/status/log/refresh/hunks/open/close + pane-local VC view/partial-redraw parity/click/scroll/scripts; PROTOCOL/README/138-vc + stage 57; logic 57/57 + focused x2 + full host 82/82 PASS 36.6s unit 101/0; residual mutations read-only, disk-only diff) |
| 040 | Assist sidebar: VC branch/hash and bottom Dir line across modes | p2 | Assist sidebar / VC context / footer layout | `host-wayland/{host_assist.c,host_internal.h,host_render.c,host_input.c,wayland-host.c,tests/116,120,README.md}`; additive `logic-go/{vc.go,service.go,PROTOCOL.md}` VC fields coordinate with 039 | **Hard deps:** 039 (VC branch/hash snapshot/service cache) must land first; Dir-footer split only by lead approval. **Hard file conflicts:** active 036 host `host_render.c`/`host_input.c`/`host_internal.h`/`wayland-host.c`/tests/README; active 059 logic-go `service.go`/`PROTOCOL.md`; wait/clear or explicit split. **Doc-only coordination:** host README/test numbering with active 036 and all host cards. | done: merged `b59d2c3ca` (Assist async 039 VC snapshot cache + Branch/Head actionable rows + safe fallback, bottom Dir footer all modes/reserved budget/scroll/safe click, preserved 027 sections; `140-assist-vc.sh` + README/TEST-COVERAGE; focused 116/120/140 x2 PASS, full host 84/84 PASS 35.9s unit 101/0; residual trigger refresh/one inflight/lengths-only logs) |
| 041 | Reconcile split-view duplication semantics and restore logic-go parity | p0 | logic-go layout/focus/tab/scroll/close/restore + slice C/Go edit parity | `logic-go/{views.go,view_ops.go,restore.go,service.go,editkeys.go,core.go}`, `slice/trich_slice.c`, logic-go checks/test.sh/PROTOCOL/README | layout/restore/tabs overlap 034; slice parity overlaps core edit cards; serialize/coordinate with 034/031 | done: baseline `0cf3acbf5` + appended split-targeting/check fix merged `71f914d9f` (53-stage logic-go PASS) |
| 042 | Repair host test regressions and m5 workflow after direct dogfood fixes | p0 | host-wayland feature tests / host behavior + m5 workflow | `host-wayland/tests/{030,073,077,088,091,..}`, `m4/combined-host.sh`, `m5/workflow-host.sh`, host tests/README; host source only for confirmed real bugs | host tests/source serialize with all host cards; coordinate with 034/038 | done: merged `f14043233` (full 61-script host suite + m5 check PASS; stale 030/m4/m5 expectations and m5 timeout fixed) |
| 043 | Re-baseline perf artifacts on green main, reproducible capture, perf-gate hardening | p2 | performance measurement / bench docs | `bench/{README.md,LATENCY.md,BASELINE.md,perf-gate.mjs,perf-gate-selftest.mjs}`, small capture helper, `bench/results/*` | bench/docs only; after 042 (041 satisfied); additive with 029/033 | done: merged `4d3657326` (green artifacts + perf-gate selftest 25/25 + self-validation all kinds PASS; latency path-sanitized) |
| 044 | Move native options to the opt store and add a global option layer | p1 | profile option store / launcher profile config / CLI / docs | `bin/{trich-profile.mjs,trich-profile-config.mjs,trich}`, `bin/{trich-profile-check.sh,trich-profile-config-check.sh,trich-check.sh,trich-profile-e2e-check.sh,README.md}` | preserve 029 fast path/timing; serialize with launcher cards; 045 depends on it; no host source; no secrets reader | done: merged `0832457bd` (global store `--global`, merge precedence, profile/config/native/e2e checks PASS) |
| 045 | Option schema/defaults/types and Options overlay global/profile scope | p1 | option schema / Options overlay / window-state bridge | shared schema under `bin/`, `bin/{trich-profile.mjs,trich-profile-config.mjs,trich,*-check.sh,README.md}`, `host-wayland/{host_internal.h,host_special_views.c,host_commands.c,host_platform.c,host_render.c,host_input.c,README.md,tests/*}` | depends on 044; host UI/bridge serialize with all host cards (030/034-040/042); keep `trich-init/v1` additive/compatible; logic-go only if parser needs it | done: merged `3a8f75c06` (option schema/global layer/scope overlay; focused checks + 123 twice + full host 62/62 PASS) |
| 046 | Launcher freshness audit gaps and benchmark artifact provenance | p2 | launcher checks / benchmark docs and metadata | `bin/{trich-check.sh,trich}`, `bench/{bench.mjs,LAUNCHER.md,README.md,results/launcher-029-*}` | launcher-owned; serialize with 044/045; bench additively with 043/033 | done: merged `d76f524b8` (70 host/87 service freshness inputs, clean provenance artifacts, native-check ALL PASS) |
| 047 | Frame-pipeline latency regressions and pipelined-buffer correctness coverage | p1 | host-wayland frame pacing / interactive latency / buffer sync tests | `host-wayland/{host_platform.c,host_render.c,host_latency.c,wayland-host.c,host_internal.h}`, tests/{122,113,110}, README; `bench/LATENCY.md` additive | **Hard deps:** none (030/033/048/075/089/090/091 merged). **Hard file conflicts:** active 036 host `host_render.c`/`wayland-host.c`/`host_internal.h`/README/tests; wait/clear or explicit split. **Doc-only coordination:** host README/test numbering and additive `bench/LATENCY.md` with active 036/059 and timer cards. | done: merged `efcb3f863` (frame-pipeline same-window A/B attribution separation + verdicts/budgets; busy-buffer missed-dirty catch-up/parity + resize pending-callback teardown cancellation/attribution + deterministic hook; 122/113/110/118 strengthened with intermediate PPM parity, transitions, ordering, no-spin/token checks; README/LATENCY docs; lead focused x2 + full host 76/76 PASS 32.9s) |
| 048 | Make Trich-style per-buffer Code containers the default and wire host Code-new mount selection | p1 | launcher/Go container default + host Code-new mount checklist | `logic-go/{container_supervisor.go,container_manager.go,view_ops.go,main.go,README.md,per-buffer-container-check.mjs,container_mount_test.go,test.sh}`; `logic-go/internal/launcher/{supervisor.go,commands.go,doctor.go,service.go,launcher_test.go}`; `bin/{trich,trich-check.sh,README.md,trich-opencode.mjs}`; `host-wayland/{host_internal.h,host_prompts.c,host_commands.c,host_input.c,host_render.c,host_platform.c,host_special_views.c,service-client.c,service-client.h,wayland-host.c,README.md,tests/*}` | **Hard deps:** none. **Hard file conflicts:** active 048 owns the host/logic-go/launcher files in `Touches`; cards editing the same files (087/089/090/094/095/096/059/066-070/076-078) wait for 048 to merge or get an explicit file split. **Doc-only coordination:** shared host/logic-go/bin README + bench docs with 089/090/093/094/095/096 (not launch blockers). | done: merged `f43c8e240` (rebased onto main; Go default supervisor/mount defaults, host Code-new mount checklist `129-code-mounts.sh`, launcher checks/docs; focused 129/101 x2 + go test/per-buffer PASS; real Docker M5-T5 owner/host blocked; lead full-host gate pending) |
| 049 | Todo 031 before/after responsiveness evidence, coverage gaps, and large-`@home` async path | p2 | logic-go service responsiveness / Dir async / watcher soak / benchmark evidence | `logic-go/{dir_async.go,dir.go,dir_place.go,home.go,service.go,dir_async_test.go,service-responsive-check.mjs,dir-latency-check.mjs,PROTOCOL.md,README.md}` + committed metrics artifact/doc under `logic-go/` | logic-go Dir/async/service/home/check files serialize with logic-go cards 032/041/048; bench/docs additively with 043/046/033; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `54dfb5ca3` (large `@home` async, per-action/deep-soak/stream checks, `RESPONSIVENESS.md`; go test + check PASS) |
| 050 | Global opt store: detect unsafe/missing-db directory state consistently | p2 | profile option store / global opt layer safety / diagnostics / tests | `bin/{trich-profile.mjs,trich-profile-check.sh,trich-profile-config-check.sh,trich-check.sh,README.md}` if tests/docs need it | launcher/profile files serialize with 044/045/046 and any launcher card; keep 044 `--global` CLI/precedence/fast-path unchanged; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `930db5007` (unsafe global parent with absent DB rejected consistently; profile/config/native checks ALL PASS) |
| 051 | Keep `trich-build` freshness aligned with Makefile-derived host/service inputs | p1 | bin build helper / freshness diagnostics | `bin/{trich-build.mjs,trich-build-check.sh}` | disjoint from launcher/profile/host/logic-go; aligns with 029/046 by reading Makefile, no launcher edits | done: merged `a83d91626` (Makefile-derived host inputs + service freshness; `trich-build-check.sh` ALL PASS) |
| 052 | Expose newer context-service ops as semantic `agent-cli` commands | p2 | agent-cli / agent protocol consumer | `agent-cli/{agent-cli.mjs,README.md,*-demo.mjs}` | disjoint from all host/logic-go/launcher/bench cards; no service/protocol edits | done: merged `16e219d9b` (code-config/session/row/save-all/close-buffer/view-range/view-point/goto/lifecycle/restore-save; parity demo + all demos PASS) |
| 053 | Repair `trich-profile-mounts-check.sh` sandbox after Makefile service-freshness check | p0 | launcher check regression / profile mounts test harness | `bin/trich-profile-mounts-check.sh` | only this check script; disjoint from launcher source/other checks (044/046/048/050) | done: merged `4ca7d73da` (sandbox freshness inputs fixed; profile-mounts check ALL PASS) |
| 054 | Repair stale shell/compile host test and wire unrun shell/runline tests into runner | p2 | host-wayland regression tests / shell+compile coverage | `host-wayland/{test-shell-compile.sh,test-shell-errors.sh,test-runline.sh}`, new `host-wayland/tests/123-125-*.sh` | tests-only; serialize host source/shared test infra with host cards; do not edit 042/048 files or lib/run/Makefile | done: merged `0b4689b26` (126–128 PASS twice + lead once; full suite blocked by pre-existing 118 flake under load) |
| 055 | Document split-duplication/pane-view targeting contract and close duplicate-view test gaps | p2 | logic-go layout/pane semantics / PROTOCOL docs / regression checks | `logic-go/{PROTOCOL.md,README.md}`, logic-go checks (`pane-close-check.mjs`, `unified-check.mjs`, `restore-check.mjs`, `code-ux-check.mjs`, optional small duplicate-view check) | logic-go docs/check files serialize with logic-go cards 032/041/048/049; production source only for confirmed bug; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `12a83212f` (contract docs + duplicate-view matrix stage 54; 54-stage logic-go PASS) |
| 056 | Launcher artifacts: record provenance from a clean merged commit, not a dangling worker hash | p2 | benchmark artifacts / provenance / launcher docs | `bench/{LAUNCHER.md,README.md,PROPOSED-BUDGETS.md,results/launcher-029-*.json}`, `bench/bench.mjs` only if small provenance fix needed | bench docs/results additively with 043/033/046 and active launcher/bench cards; preserve 029 fast-path/timing and 046 fixes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `7af2975bd` (clean merged-commit artifacts + provenance validator; checks ALL PASS) |
| 057 | Todo 032 root-service build-loop decision/evidence and clean build-loop artifact provenance | p2 | logic-go package split / D12 anchor decision / benchmark artifact provenance | `logic-go/` only if continuing root split; `bench/{build-loop.mjs,README.md,PROPOSED-BUDGETS.md,results/*,check-launcher-provenance.mjs}` or sibling provenance check; `bin/*` only if freshness needs adjustment | 043 merged `4d3657326` (preserve comparator hardening/helper); 057 done and on main; merged 082 built on it; root split deferred; preserve 032 adapter/model extraction, 056 launcher provenance, and 418d18ff6 shared heavy lock; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `92c7ad5fb` (build-loop anchor/root evidence + D12 deferral, `check-build-provenance.mjs`, artifacts pinned to clean reachable `d7346ba32`, bench docs; root split deferred) |
| 058 | Built-in `top` process monitor: decisions and normative contract | p1 | contract / decisions | `logic-go/PROCESSES.md` (new normative draft), `logic-go/README.md` links; report-only DECISIONS text | docs-only; coordinate with `PROTOCOL.md`; do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md` | done: merged `b22d07f52` (`PROCESSES.md` contract; 059 unblocked) |
| 059 | Headless `processes` surface, fixture procfs sampler, and `top` op | p1 | logic-go / new live surface / fixture sampling | new `logic-go/processes.go`, `views.go`, `view_ops.go`, `service.go`, `main.go`, `restore.go` plumbing, `PROTOCOL.md`, `README.md`, `test.sh`, fixture procfs | **Hard deps:** none (058 `b22d07f52`/071 `64bdd6154`, 075/089/090/091 merged). **Hard file conflicts:** active 059 owns logic-go processes/views/view_ops/service/restore/socket/main/test.sh/PROTOCOL/README; cards editing those files wait/clear or split; active 036 host disjoint. **Doc-only coordination:** README/test numbering and bench/test docs with merged 086/091/093. | done: merged `2e2b6a338` (headless processes surface/procfs fixture sampler/deterministic ticks/top+processes ops/hello+role+redaction/restore/windowed bounds; stage 55/55 PASS 25.7s, processes-check x2 PASS, docs/README/PROTOCOL) |
| 060 | Real `/proc` sampler + host process-table UI + `top` command in any trich | p1 | logic-go real procfs / host-wayland UI / launcher passthrough | `logic-go/` sampler+flags; `host-wayland/{host_processes.c/.h or equivalent,service-client.*,host_render.c,host_commands.c,host_prompts.c,host_input.c,host_special_views.c,wayland-host.c,Makefile,tests,README.md}`; `bin/trich` proc flags; docs | **Hard deps:** 059 active (blocked). **Hard file conflicts:** once ready, host files serialize with active 036 host cards + queued 038/039/047/076-078/087; logic-go serializes with active 059/066-070/076; launcher builds on merged 085/048 Go wrapper and serializes with any launcher card; 089/090/091/094 merged baselines. **Doc-only coordination:** README/test numbering. Preserve launcher fast path. | done: merged `7d72ad15d` (real /proc sampler via 059, host processes pane/table/cursor/row+header click/split/filter/windowed update/redaction/denial, top command + surface commands/script hooks, launcher proc flags/stale host-token cleanup; tests/131 x2 PASS, host 75/75 PASS, logic 55/55 PASS, launcher check ALL PASS) |
| 061 | `top` restore + monitor-trich durability workflow + launch convenience | p1 | restore / workflow durability / launcher convenience | `logic-go/{restore.go,processes checks,PROTOCOL/README}`; host restore/tab tests; `bin/trich` + README small start-with-top flag/path; check/scenario scripts | **Hard deps:** 060 (blocked). **Hard file conflicts:** logic-go restore/views serialize with active 059/060 and queued logic-go cards; host restore/tests serialize with active 036 and queued host cards; launcher files serialize with any launcher card and preserve startup fast path; 048/089/090/091/094 merged baselines. **Doc-only coordination:** README/test numbering. | done: merged `a84da5038` (top restore config/scroll clamp + live/stale/error resample, durability-check editor A/B stop/restart/window-reattach/restore scenario, launcher `--open top`, host 131 restore tests, docs; processes-check + logic 55/55 + durability ALL PASS + launcher check ALL PASS + host 131 x2 + host check 75/75 PASS) |
| 062 | Trich attribution overlay for `top` (profiles, services, windows, containers, agents) | p2 | logic-go / trich process attribution / host columns | `logic-go/` attribution+metadata readers+checks+docs; additive host columns/tests; fixture runtime/cgroup metadata | **Hard deps:** 060 (blocked). **Hard file conflicts:** logic-go source serializes with active 059/060 and queued logic-go cards; host files serialize with active 036 and queued host cards; never read token/env/credential files; preserve 058 visibility boundary. **Doc-only coordination:** README/test numbering. | done: merged `477565b33` (read-only secret-safe Trich attribution overlay: whitelisted metadata reader + kinds/profile/context/ref, additive processes/host columns/filter/sort/restore/summary + top sort, synthetic cgroup/runtime fixtures + security/non-leak tests, docs; processes-check + logic 55/55 + 131/132 x2 + full host 76/76 PASS) |
| 063 | `top` process detail overlay and owner-approved safe actions | p2 | process detail / safe actions / safety policy | `logic-go/` detail/ops+safe-action policy/capability/checks; `host-wayland/` detail overlay/keys/y-n confirmation/tests/README | **Hard deps:** none (062 merged `477565b33`; 069/099/101/114/115 merged; owner decision 2026-12-24 recorded in card). **Hard conflicts:** none isolated. **Split required:** active 111 restore/startup service/PROTOCOL/test.sh vs 063 process detail/ops handlers; queued 120 processes layout+cmdline vs 063 detail overlay (named split/sequence + shared process fields/security); shared host prompt/input/render/tests sections with 104/109/110/115/116/117/118/119 and logic cards 098/103/105/106/107/108 — named split or serialize. **Doc-only:** README/PROTOCOL/PROCESSES/test.sh/test numbering/PPM. **Parallel-safe with:** active 111 only with named service split (host-only slice can run beside logic-only 111), 119 with split, 114 merged. Preserve 058/062 security/redaction; cmdline off here (120 owns cmdline). | done: merged `1d925639a` (detail overlay + owner-approved safe actions only: copy PID/detail, focus own existing Code session, open own bounded logs; host-window process-actions capability; destructive/deferred structured denial/no code paths; y/n confirm+stale pid/starttime; safe audit no leaks; 143 test + docs; logic 60/60 + focused 10 scripts x2 + host 87/87 PASS jobs2 123.1s unit101/0) |
| 064 | `top` polish, options/opt integration, bench and full regression gate | p2 | options/opt / UI polish / bench / docs / regression | `logic-go/` option plumbing+checks; host columns/sort/filter/options/render/tests/README; `bench/` results/docs; opt schema/README if new keys | **Done/integrated** `9689c1e..1ae4c41` on main `1ae4c41` (2026-12-25; 7 commits; branch `agent/trich-todo-064` removed after integration (worktree prunable)). Now a preserve-only baseline for live cards: top/processes option schema/layers, options overlay edit/reset/filter history/sort commands, host test163, `host_processes.c/.h`, `host_commands.c` command-picker capacity 512/filtered count cap, `host_prompts.c`, `host_special_views.c` Options overlay, `host_internal.h`, `host_render.c`/`wayland-host.c` command-picker count cap, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,cmd/trich-service/main.go,internal/launcher/profile_state.go,process_top_options_test.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}` (including 070 symbol cache/providers/lsp option-schema entries), `bench/{top-bench.mjs,results/top-bench.json,LATENCY.md,README.md}`, docs README/PROCESSES/PROTOCOL. Queued 124 extends the merged option schema/parity fixtures with theme palette options (`core.theme.palette`) — preserve 064's top options and 070's symbol option entries/current manifest/parity entries; no active lock. Preserve 058/062/063 security/visibility/no-environ/no-persist/no-log/safe-actions policy, 075 path-attempt policy, 112 quiet capture, 127 per-pane modelines, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: integrated into main `1ae4c41` (commits `9689c1e..1ae4c41`: top option schema/layers/options overlay/filter history/sort/test163, docs/options/keymap/monitor recipe/top-bench, rename top.sort.field/enum cap32/schema+CLI tests/bench result, launcher profile-config meta option items/enum cap Go-JS parity, command-picker capacity512/filter count cap, 070 symbol option-schema entries cache/providers/lsp, clean top-bench recapture; branch `agent/trich-todo-064` removed) |
| 065 | Symbol navigation: layered provider contract, multi-root workspace, and decision | p1 | symbol navigation contract / multi-root workspace / decisions | `logic-go/SYMBOLS.md` (new normative draft), `logic-go/README.md` link; report-only DECISIONS text | docs-only; coordinate `PROTOCOL.md`/`goto-definition`; do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md` | done: merged `bc21e1fec` (`SYMBOLS.md` + D27; 066–070 unblocked; 075 supersedes its confinement clauses) |
| 066 | Tags++ provider: cached async multi-root tag lookup, scope-aware candidates, host picker | p1 | logic-go tag provider / multi-root / host candidate picker | `logic-go/{goto_definition.go or symbols*.go,service.go,PROTOCOL.md,README.md,SYMBOLS.md,checks,test.sh}`; `host-wayland/` response parsing/picker/logs/scripts/tests; `agent-cli/` additive only if needed | **Hard deps:** 081 merged `0b73f9e89` on main (satisfied); 065/075/033/082/088/089/090/091 merged. **Hard file conflicts:** active 059 logic-go `service.go`/`PROTOCOL.md`/`README.md`/`test.sh`; active 036 host `host_render.c`/`host_input.c`/`host_internal.h`/`wayland-host.c`/README/tests; wait/clear or explicit split. **Doc-only coordination:** bench/timing docs with merged 086/091/093. | done: merged `19eac3649` (Tags++ multi-root cached async symbol provider + candidates/ranking/075 path policy/roles/errors; host goto picker overlay/keys/click/scripts/logs + 136 test + docs/fixtures; logic 56/56 PASS 20.4s + perf cold ~136-202ms/warm ~1.3-1.8ms/invalidation ~113-256ms, path-access + parity-demo PASS, focused x2 + full host 81/81 PASS 42.1s unit 101/0; 067-070 unblocked; residual 067-070/LSP not implemented) |
| 067 | Live syntactic symbol index provider (definitions, references, workspace symbols, unsaved buffers, multi-root) | p1 | logic-go symbol index / tree-sitter integration / watcher / cache | new `logic-go` index/provider files, watcher/cache/service ops, checks/fixtures; `syntax/` only if 065-approved engine needs additive symbol query; `bin/` opt schema only if needed | **Hard deps:** 066 (blocked). **Hard file conflicts:** active 059 logic-go service/views/PROTOCOL/README/test.sh; wait/clear or split new index files; active 036 host files if host work; 081 merged `0b73f9e89`; 089/090/091 merged test baselines. **Doc-only coordination:** README/bench docs. Syntax coordinate D22/acceptance; no CGO_ENABLED change without 065 approval. | done: merged `116d05b13` (pure-Go live syntactic symbol index C/Go/JS/Python, unsaved overlay, watcher/inotify, multi-root imports/ranking, references/workspace-symbol ops, owner-only hashed cache, TAGS fallback, 075 path policy; stage 58 symbol-index-check + fixtures/docs; logic 58/58 PASS 20.5s + perf 500f cold 29ms warm 13ms queries 1ms incremental 5ms RSS 15MiB; residual best-effort parsers, fallback tier off, inotify Linux) |
| 068 | Symbol navigation UX and agent/script API: workspace symbols, references, jump history, multi-root profiles | p1 | host-wayland symbol UX / agent-cli / multi-root profile workflow | `host-wayland/` commands/keys/overlays/lists/render/tests/README; `agent-cli/` commands/docs/demos; `bin/`/docs small profile roots recipe; `logic-go/` additive fields if needed | **Hard deps:** 066/067 (blocked). **Hard file conflicts:** active 036 host input/render/trich-host/tests/README; active 059 logic-go service/PROTOCOL/README/test.sh if additive; host UI/tests serialize with all host cards; agent-cli disjoint/coordinate merged 052/072; 081 merged `0b73f9e89`; 089/090/091 merged test baselines. **Doc-only coordination:** README/bench docs. | done: merged `718de1a19` (host workspace-symbol/find-references UX + picker preview/split/back history + agent-cli semantic symbol commands/symbols-demo + cross-root open/restore path support + docs; logic 58/58 + 10 demos + focused 11 scripts x2 + full host 85/85 PASS 39.2s unit 101/0; residual best-effort markers/open-file/restore notes) |
| 069 | Opt-in LSP provider behind the layered symbol resolver | p2 | logic-go LSP provider / capability security / process lifecycle | `logic-go/` LSP client/provider/process config/options/resolver/checks/mock fixture/docs; `bin/` option schema/config if needed; `host-wayland/` additive status only if needed | **Hard deps:** 067/068 (blocked). **Hard file conflicts:** active 059 logic-go service/PROTOCOL/README/test.sh; active 036 host files if status added; 081 merged `0b73f9e89`; 089/090/091 merged test baselines. **Doc-only coordination:** README/bench docs. Preserve 075 path-attempt policy and default-deny LSP/caps/process/spawn/startup budgets. | done: merged `ccb8c9c89` (opt-in host-authorized LSP tier default-deny/no-spawn, configured profile options, bounded stdio JSON-RPC client/lifecycle/caps/fallback, resolver LSP>index>tags>fallback, mock fixture + stage 60 + clangd smoke, security/leak/cleanup/perf PASS; logic 60/60 PASS 32.8s; residual clangd-only smoke/POSIX/Linux/log-only status) |
| 070 | Symbol navigation polish, workspace configuration, bench evidence, and full regression gate | p2 | options/workspace UX / bench / docs / regression / omnisearch handoff | `logic-go/` cache/root/option polish+checks+docs; `host-wayland/` UX polish/tests/README; `agent-cli/` docs/demos; `bin/` roots/option docs/schema; `bench/` symbol results/docs | **Done/merged** `b628c8d..42a7704` on 2026-12-25 (rebased cleanly onto main `7d5dd6b`; 8 commits; branch removed; old duplicate 112B tail not merged). Now a preserve-only baseline for live cards: symbol/LSP `service.go` handler + `symbol_index*/lsp*`, `host_render.c` symbol-overlay draw helpers/functions (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` pointer parity, `tests/164-symbol-polish.sh`, `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, docs `PROTOCOL.md`/`SYMBOLS.md`/`OMNISEARCH-HANDOFF.md`/READMEs/fixtures; 064 also added 070 symbol option-schema entries (cache/providers/lsp) into merged option schema/parity fixtures. Preserve 075 profile roots as default search roots (not allow-lists), 065 provider order/capability bounds, 066-069 behavior, 127 per-pane modelines, 106 cwd model, token/secret redaction, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `b628c8d..42a7704` (8 commits: symbol cache/overlay/pointer parity/test164/omnisearch handoff/symbol bench harness+result/provenance/cache prune/perf fixture/recapture; branch removed; duplicate 112B tail not merged) |
| 071 | Todo 058 `PROCESSES.md` contract consistency fixes | p1 | contract / processes surface / restore schema / host test numbering | `logic-go/PROCESSES.md` only (optional README link wording) | docs-only; coordinate wording with active 059/060 workers; do not change D26 direction/security boundary; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `64bdd6154` (contract ambiguities resolved; 059 unblocked after 049) |
| 072 | Bring agent-cli semantic commands up to date with layout, Dir, bury, and code-mounts ops | p2 | agent-cli / protocol consumer parity | `agent-cli/{agent-cli.mjs,README.md,semantic-demo.mjs,parity-demo.mjs}` | agent-cli only; disjoint from active 043/074/075 and merged 045/049/065/071; no service/protocol/host/launcher/bench edits | done: merged `ba5da83ac` (layout/pane/tab_index/bulk-marks/code-mounts semantic coverage; demos PASS) |
| 073 | Expose top/processes surface ops in agent-cli after 059 | p2 | agent-cli / top process monitor consumer | `agent-cli/{agent-cli.mjs,README.md,semantic-demo.mjs,parity-demo.mjs}` | agent-cli only; **Hard deps:** 059 active (blocked until headless top/processes ops merge); preserve 058 visibility boundary and 063 action gate. Disjoint from active 059/036 source files. | done: merged `6e9774736` (agent-cli `top` + `processes` sort/filter/move/select/scroll/refresh/tick/close, capability/role/visibility denial, stdio proc-fixture pass-through, README + semantic/parity demo coverage, no cmdline/environ/secret leaks; --check + semantic/parity/demo/socket demos PASS) |
| 074 | Harden and regression-test container OOM guards and the bounded ShellCheck wrapper | p2 | dev-container tooling / OOM guard regression coverage | `docker/opencode/bin/shellcheck` only if proven; new `test/*.mjs`; `bin/trich-opencode-check.sh`; `m5/container-launch-check.mjs` | independent of active 043/072/075 and merged 045/049/065/071; new root tests only; coordinate with 048 if it lands first | done: merged `b8d85a334` (44 root tests + opaque/m5 checks PASS; post-merge full verify hit pre-existing ignored ext/init lint; follow-up `5c5326e06` raised default Code memory cap to 8g and aligned tests/checks) |
| 075 | Remove app-level workspace path confinement; delegate access to OS/Docker/mounts | p0 | native service + host path policy / Dir and file operations | `logic-go/{service.go,dir.go,dir_place.go,dir_file_ops.go,dir_async.go,dir_watch.go,fileops_confine.go,file_watch.go,home.go,core.go,view_ops.go,save.go,saveas.go,saveall.go,shell.go,workspace_search.go,goto_definition.go,PROTOCOL.md,README.md,SYMBOLS.md,tests/checks}`; `agent-cli/semantic-demo.mjs` (test expectation only); `slice/trich_slice.c` if legacy v0 aligned; `host-wayland/{host_prompts.c,host_commands.c,service-client.c,README.md,tests}` | large logic-go+host track; in progress; 049/045/043/057 merged; serialize with queued 059/066-070/076-078/081/087 and all host cards; supersedes confinement clauses in 037/048/065-070/SYMBOLS.md; preserve mounts/roles/redaction/atomics | done: merged `2241296d3` (app-level workspace path confinement removed; path-access-check 20/20 + logic-go 54/54 + host check + focused host tests PASS; m5 non-oracle PASS, oracle unavailable in worktree missing Electron binary) |
| 076 | Native markdown viewer parity: Enter renders markdown, `e` edits source | p1 | markdown viewer / rich document surface / Dir Enter + editor toggle | `logic-go/{views.go,view_ops.go,service.go,restore.go,PROTOCOL.md,README.md,new parser/render model,tests/checks}`; `host-wayland/{host_render.c,host_special_views.c or new host_markdown.c,host_commands.c,host_input.c,host_internal.h,wayland-host.c,README.md,tests}`; `samples/{sample.md,README.md}`; `m4`/`m5` if expectations change | **Hard deps:** none (075/048/081/089/090/091/094 merged). **Hard file conflicts:** active 059 logic-go `views.go`/`view_ops.go`/`service.go`/`restore.go`/`PROTOCOL.md`/`README.md`; active 036 host `host_render.c`/`host_input.c`/`host_internal.h`/`wayland-host.c`/README/tests; wait/clear or explicit split. **Doc-only coordination:** README/test numbering, samples/m4/m5 wording with active 059/036 and ready 038/039/047/066/077/078/087. | done: merged `c67c56a3c` (native rendered Markdown viewer `kind:markdown`/ops markdown+markdown-link/read-only rendered view + `e` source toggle/reuse unsaved + restore source_path + file-watch reload; host rich surface palette/scale/partial hash/CSS-compatible fences/links/keys/commands/pointer xdg-open/scripts; PROTOCOL/README/samples + 142 script; logic 59/59 PASS 22.5s, focused 18 scripts x2, full host 86/86 PASS jobs4 77s unit 101/0; residuals no rendered drag-select/raw schema/relative links confined) |
| 077 | Makefile tree-sitter highlighting: stop transient big red ERROR spans while paging/scrolling | p1 | host-wayland syntax highlighting / tree-sitter window parsing / Make error mapping | `host-wayland/{host_render.c,host_internal.h,tests/076-m7-syntax.sh,new focused Makefile test,README.md}`; `syntax/{queries/make.scm,engine,fixtures,README.md}` only if parser/window contract changes | **Hard deps:** none (075/048/081/089/090/091/094 merged). **Hard file conflicts:** active 036 host `host_render.c`/`host_internal.h`/tests/076-m7-syntax.sh/README; wait/clear or explicit split. **Doc-only coordination:** host README/test numbering and syntax D22/provenance with active 036 and ready 038/039/047/066/076/078/087. | done: merged `33d6bc5a5` (bounded synthetic Make partial-window framing preserving global line indices, `134-makefile-window.sh` 26-step page/scroll zero-red/error-line/PPM checks, repo Makefile pre 6770 red -> post 0 red, README docs; focused x2 + full host 79/79 PASS 36.0s unit 88/0; residual define/unindented heuristic) |
| 078 | Add CSS syntax highlighting to the native syntax library and host | p1 | syntax library / host-wayland detection + highlighting / CSS | `syntax/{vendor*css,queries/css.scm,engine/trich_syntax.*,host_bridge.*,fixtures,Makefile,NOTICE.md,README.md,checks,tests}`; `host-wayland/{host_render.c,host_internal.h,tests/076-m7-syntax.sh,new CSS test if needed,README.md}`; `samples/` only if adding CSS sample | **Hard deps:** none (075/048/081/089/090/091/094 merged). **Hard file conflicts:** active 036 host `host_render.c`/`host_internal.h`/tests/076-m7-syntax.sh/README; wait/clear or explicit split. **Doc-only coordination:** host README/test numbering and syntax D22/provenance with active 036 and ready 038/039/047/066/076/077/087. | done: merged `0b4c2c3eb` (tree-sitter-css v0.25.0 vendored/pinned + css.scm + syntax engine/bridge/fixtures; host CSS detection/mode/icon/lexical fallback/palette + 137 test + sample/docs; syntax check PASS 61 cases/lib 5.3MB +2.7%, focused 137/076 x2 + full host 80/80 PASS 33.9s unit 101/0; residual SCSS/LESS/SASS/HTML style) |
| 079 | Launcher bridge copies global-layer theme/fontSize values into the profile store | p2 | launcher/profile window-state bridge / option layer isolation / tests | `bin/{trich,trich-check.sh,README.md}` (optional host README bridge wording) | launcher/profile serialize with active cards (re-check; 045 merged); preserve 044/045 layers, bridge validation, M8-T22 persistence, 029 fast path; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `5afad666c` (global bridge isolation; native/profile/config checks PASS) |
| 080 | Responsiveness evidence cites an unreachable worker commit for the measured "after" source | p2 | logic-go responsiveness evidence / artifact provenance / docs | `logic-go/RESPONSIVENESS.md` only (optional tiny provenance note/check) | docs-only; serialize with active logic-go cards (075); keep measured numbers honest/reproducible; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `d0634c2aa` (reachable commit provenance pin; no numbers changed) |
| 081 | Todo 065 `SYMBOLS.md` contract consistency fixes | p1 | contract / symbol navigation / candidate ranking / multi-root scenarios | `logic-go/SYMBOLS.md` only | **Hard deps:** none. **Hard file conflicts:** none — `logic-go/SYMBOLS.md` only; parallel-safe with active 059/036 and queued cards. **Doc-only coordination:** 066-069 may proceed on merged 081 contract; preserve 075/D27 boundaries. | done: merged `0b73f9e89` on main (worker branch `08cadbd3f` same SYMBOLS.md tree; supersedes earlier `43953c0c6`; 066-069 unblocked) |
| 082 | Perf artifacts: recapture latency and pin all forward results to reachable green-main commits | p2 | performance artifacts / artifact provenance / reproducible recapture / selftest | `bench/{README.md,LATENCY.md,perf-gate.mjs,perf-gate-selftest.mjs,test-suite-capture.mjs,check-perf-provenance.mjs}`, `bench/results/*`, provenance check/doc | done: merged `b6de3f95b` (recaptured forward artifacts at clean reachable `ef5dd87d3`, `check-perf-provenance.mjs` + 28-check reachability/negative selftest, path sanitization/docs; 033 follow-up `2656c26d3` aligned README count); later bench overlap 086 serializes with merged 082/033; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `b6de3f95b` (artifacts reachable green-main + provenance selftest/docs; 033 alignment `2656c26d3`) |
| 083 | Replace runtime `init.mjs` evaluation with declarative profile init config | p1 | profile init config / declarative schema / migration / startup perf | `bin/{trich-init.mjs,trich-profile-config.mjs,trich-profile.mjs,trich,README.md,*-check.sh}`, new declarative schema/loader/tests; bench hooks additive only | first of launcher/init queue 083-086; 033/082/075/088/057 and 083 (`2734c95ec`) merged; 084 merged `6a9050315` (profile/global store + Go reader/writer); 085 merged `fdbc7a512` Go launcher; 086 merged `148865b85` clean `6f1a8fdae` post-085 recapture/completed 092; active 048 container/host work; merge serialization with 084-086 and launcher/profile cards; preserve merged 033/082/088/086 bench schema/results; coordinate optional bench hooks with queued 093 and Go test-harness conversion 090; preserve 044/045 option layers, 029/046/056/079 fast path/global bridge, token/path redaction; no personal `ext/init`/live stores or `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `2734c95ec` (declarative init.json schema/loader + migration converter + legacy policy, batched setMany/zero-write steady state, profile/doctor integration, docs/checks; owner-shape parity + security + 200-option measurement; all focused bin checks PASS; e2e pre-existing environment failures) |
| 084 | Make profile/global stores readable by a Node-free Go launcher (storage decision + migration) | p1 | profile/global persistence / Go prerequisite / migration + security | `bin/{trich-profile.mjs,trich-profile,trich-profile-config.mjs,trich,README.md,*-check.sh}`, new store/migration files under `bin/` or `logic-go/`, tests/docs | merged `6a9050315`; 083 merged `2734c95ec` baseline; profile/global JSON store + Go reader/writer baseline; 085 merged `fdbc7a512` launcher consumes Go store; active 094 fixes Go global-read parent-dir parity; serialize Go store edits with active 094/queued 090, active 048 logic-go/test.sh overlap, and merged 086 `148865b85` bench/docs; 075/033/082/088 merged; preserve 044/045 option layers, 050/079 safety/isolation, launcher checks; logic-go is stdlib-only/CGO_ENABLED=0/GOPROXY=off; no unapproved deps; no personal stores/`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `6a9050315` (JSON `trich-profile-store/v1` profile/global store + Node tools + Go stdlib reader/writer/option-schema parity, lossless idempotent migration + backup/extra tables, locks/atomic/security/bounds, PROFILE-STORE decision report, store/migration/concurrency/Go tests PASS; follow-up 094 for Go global-read dir validation parity; 085 consumes Go store) |
| 085 | Replace Node `trich` launcher with a Go launcher on the daily path | p1 | launcher architecture / startup performance / CLI+profile+service+host parity | new `logic-go/cmd`/`internal` launcher package, `logic-go/{Makefile,README.md}`, `bin/{trich,README.md}`, launcher tests/checks | 083 merged `2734c95ec` and 084 merged `6a9050315` (Go profile store/option schema) baselines; 085 merged `fdbc7a512` provides the Go launcher + thin no-Node POSIX `bin/trich` shim, ported launcher check, Go unit/JS parity/wrapper tests, README/bin docs, and read-only zero-write fast path; follow-up 094 fixes Go global-read parent-dir parity; review follow-ups 095/096 fix legacy-init diagnostics effective/mounts parity and bounded `logs` tail scanning; 086 merged `148865b85` landed post-085 artifact recapture/harness/budgets at clean `6f1a8fdae`; active 048 container/host work; 075/033/082/088 merged; Go package/Makefile/test.sh edits serialize with queued 090 logic-go harness conversion and queued logic-go cards (095/096 launcher tests/docs serialize with each other and 094/090 docs); preserve 029/046/056/079 fast path/freshness/global bridge, 044/045 layers, 048/075 mounts/path policy, token/non-leak; D12 direct host unchanged; no personal init/stores/`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `fdbc7a512` (Go stdlib launcher + no-Node POSIX wrapper, full parity/timing/redaction/init.json/store/freshness/service/host/restore port, Go/parity/wrapper tests + trich-check ALL PASS, D12 PASS; cli_ready 38-60->0.1-0.3 ms, 2-6x faster cold/warm/restore; large cold 72 ms/profile_config>2 ms reported; artifacts recaptured in merged 086 `148865b85` at clean `6f1a8fdae`; review follow-ups 095/096 ready) |
| 086 | Launcher/init startup benchmark, budgets, and provenance after Go/declarative switch | p2 | startup benchmarks / launcher+init regression coverage / budgets / provenance | `bench/{bench.mjs,init-config-startup.mjs,LAUNCHER.md,PROPOSED-BUDGETS.md,README.md,INIT-CONFIG.md if landed,check-launcher-provenance.mjs,check-perf-provenance.mjs,test-suite-capture.mjs,perf-gate-selftest.mjs}`, `m4/combined-host.sh`, `m5/workflow-host.sh`, new clean `bench/results/*` | done/merged 086 `148865b85` (captured clean at `6f1a8fdae`): init-config harness (absent/owner-legacy/owner-declarative/large-declarative), bench source-tree provenance/warning/zero-write tracking, launcher/init provenance checks, expanded measured-harness timing coverage (host/logic/m4/m5/oracle), capture cpuAffinity, m4/m5 doctor migration to declarative init.json+Go launcher, all 5 forward + build-loop-032 artifacts recaptured clean, before/after docs/owner-ratified 2026-12-23 D9 ≤150/250 ms budgets (`d7afdfcea`, opt-in tracking, revisit after 048/phase-3), selftest 42/42; completed 092; 033/082/088/057/075 merged; future bench/results/docs serialize with queued 091/093; preserve 043/056/057/082 rules; clean reachable commits, no personal init/paths/tokens; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `148865b85` (init-config harness + absent/owner legacy+declarative/large fixtures; all 5 forward artifacts + build-loop-032 recaptured clean at reachable `6f1a8fdae`; routine capture 69/69 host 54/54 logic 12/12 m5 ok:1 293s, latency 23/23 x2, build-loop, m5-perf PASS pinned; m4/m5 doctor calls fixed for Go launcher; provenance coverage extended + selftest 42/42; docs/budgets updated; owner-ratified 2026-12-23 D9 ≤150/250 ms, D12 unchanged (revisit after 048/phase-3)) |
| 087 | Prompts are real editors with Trich convenience bindings and prompt history | p1 | host prompt input / shared editor semantics / shell-command-in-buffer prompt | `host-wayland/{host_prompts.c,host_commands.c,host_input.c,host_render.c,host_clipboard.c,host_internal.h,wayland-host.c,README.md,tests/*,test-keys.sh,test-shell-compile.sh,test-clipboard.sh,test-saveas.sh}`, new uniquely numbered test; `logic-go/{editops.go,editkeys.go,core.go,PROTOCOL.md}` only if temporary prompt editor state needs additive ops; `slice/trich_slice.c` only if legacy v0 edit semantics change | **Hard deps:** none (048/089/090/091/094/095/096/097 merged; 075 path baseline). **Hard file conflicts:** active 036 host `host_input.c`/`host_render.c`/`host_internal.h`/`wayland-host.c`/tests/README; active 059 logic-go `PROTOCOL.md` if shared; wait/clear or explicit split. **Doc-only coordination:** host/logic README/test numbering with active 036/059. | done: merged `27673f0f0` (prompts real editors via host transient slice buffer + shared slice keymap/convenience bindings/history/clipboard/kill ring; slice C helpers preserve canonical contracts; `139-prompt-editors.sh` + docs; slice/oracle/protocol + logic 57/57 + focused 23 scripts x2 + full host 83/83 PASS 51.6s unit 101/0; residual C ASCII case/per-prompt ring/C-q host-only) |
| 088 | Test runtime phase 2: logic-go stage concurrency, shared Weston/setup reuse, sleep removal, and flake fixes | p1 | test runtime / logic-go+host test internals / flakes / startup-churn | `host-wayland/{tests/*,test-*.sh,test-headless.sh,Makefile,README.md}`, `logic-go/{test.sh,*-check.mjs,README.md}`, `m5/{check.mjs,README.md}` test orchestration/timing docs only; no launcher/bench production edits | done: merged `de22e2685`; 033/082/075 merged; legacy phase-2 baseline for follow-up 089/090/091/092/093; preserve 033 timing schema/043 comparator/057/082 provenance/418d nested heavy lock; keep assertions/canonical fixtures identical; no tight wall gates/default production behavior changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits | done: merged `de22e2685` (logic stage concurrency 54/54 jobs3 46s, shared/private Weston + parallel editops 69/69 jobs3 122s vs default 295s, 078/118 repeats PASS, m5 10/11 with marginal m5-perf warm budget; docs/timing JSON; phase-3 089-091 remain) |
| 089 | Host test runtime rewrite: persistent fixtures/in-process coverage and slow-script split | p1 | host test runtime / persistent Weston/host/service fixtures / in-process C tests / slow-script split | `host-wayland/{tests/*,test-*.sh,test-headless.sh,Makefile,README.md}`, new test-only C/Go harness/targets; timing docs additive | **Hard deps:** none (088 merged). **Hard file conflicts:** host tests/Makefile/README overlap active 048 (`129-code-mounts.sh`, `101-messages.sh`, README) and 087 shared host tests — wait/clear those files; 091 consumes runner after merge. **Doc-only coordination:** timing schema/bench docs with 091/093 (not launch blockers). | done: merged `9c06aa535` (rebased full host PASS 73/73 in 32.7s jobs=8; fast 65/65 12.64s with 3 explicit fast:0 skips; in-process harness, ppm-check, persistent fixture, editops split+cleanup, coverage matrix/README; 091 can add host tiers) |
| 090 | Logic-go test harness conversion: in-process/shared-service tests and parallel Go suites | p1 | logic-go test runtime / Go integration tests / shared persistent service fixtures / parallel tests | `logic-go/{test.sh,*-check.mjs,README.md}`, new Go test harness/fixture `_test.go` files, optional test-only `logic-go/Makefile` targets | **Hard deps:** none (088 merged). **Hard file conflicts:** `logic-go/test.sh`/README overlap active 048; Go test/fixture files overlap 094 only if both edit them — coordinate ownership or wait for 048. **Doc-only coordination:** logic-go README/timing/bench schema with 048/091/093/094/095/096 (not launch blockers). | done: merged `c93f26085` (default `--jobs 6` full 54/54 in 19.7s/24.3s rebased gate, fast 26/26 7.4s; TEST-COVERAGE.md matrix; query-replace/save Go conversion; 156 tests parallel; README integrated) |
| 091 | Test tiering, 30-second fast gate, sharded orchestration, and enforced timing budget | p1 | test tiering / fast+full gate orchestration / sharding / lock policy / regression budget | `m5/{check.mjs,README.md}`, host/logic runner tier flags after 089/090, new test-gate orchestrator/selector, `bench/{README.md,LATENCY.md,PROPOSED-BUDGETS.md,test-suite-capture.mjs,perf-gate.mjs,perf-gate-selftest.mjs,results/*}` additive | **Hard deps:** final fast/full gate blocked on 089/090; coverage-matrix/design + m5 orchestration may start now. **Hard file conflicts:** host/logic runner files once 089/090 edit them; `m5/check.mjs` overlap 093 only if both touch it. **Doc-only coordination:** bench/README/LATENCY/PROPOSED-BUDGETS + m5 README with 093 (not launch blockers for design portion). | done: merged `ff520e6ad` (test-gate orchestrator `--fast`/`--full`, coverage parity matrix 138 full/95 fast [host 65/73, logic 26/54, m5 4/11], runner-native 089 host tiers integrated; fast gate PASS 23.08s wall warm / 32.99s cold, full gate PASS 103.24s wall; perf-gate coverage/timing budget + selftests; lead follow-up refreshes forward provenance artifacts) |
| 092 | Perf artifacts: recapture after 033 timing-schema changes, fix failing provenance selftests, and record phase-1 timing evidence | p1 | performance artifacts / provenance validation / 033 phase-1 timing evidence | `bench/{README.md,LATENCY.md,check-perf-provenance.mjs,perf-gate-selftest.mjs,test-suite-capture.mjs}`, `bench/results/{latency,host-tests,test-suite,m5-perf,build-loop}-current.json`; small timing-table doc wording | done: completed via merged 086 `148865b85` (captured clean at reachable `6f1a8fdae`); all 5 forward + build-loop artifacts recaptured, measured-harness coverage expanded to host/logic/m4/m5/oracle timing files + capture cpuAffinity, README schema-claim aligned, phase-1 before/after target-progress table in LATENCY (full m5/check 293307 ms meets ≤300 s CPU0-pinned, routine dedup achieved; fast-subset miss left to 093); planner verified `check-perf-provenance.mjs`, `check-build-provenance.mjs`, `perf-gate-selftest.mjs` 42/42 PASS on main `063921bd9` | done: completed via merged 086 `148865b85` (planner verified checks/selftest 42/42; no worker needed) |
| 093 | Todo 088 phase-2 evidence: committed before/after timing breakdown, full-gate PASS proof, and m5-perf failure disposition | p1 | test runtime evidence / timing docs / m5-check verification | `host-wayland/README.md`, `logic-go/README.md`, `m5/README.md`, `bench/LATENCY.md` coordinated with merged 086/092 phase-1 evidence; `m5/{check.mjs,perf.mjs}` only for verified test-only fix; no production changes/new wall gates | **Hard deps:** none (088/086/092 merged). **Hard file conflicts:** none for docs-only evidence; `m5/{check,perf}` only on verified test-only bug and not held by 091. **Doc-only coordination:** shared host-wayland/logic-go READMEs with 048/089/090/094/095/096 + bench/LATENCY with 091 (not launch blockers). | done: merged `e82d559f9` (`bench/LATENCY.md` phase-2 before/after evidence + `m5/README.md` m5-perf disposition; clean logic reruns 54/54 serial 144.2s -> jobs3 76.8s on `391eee083`; host/logic README summaries integrated) |
| 094 | Go profile-store global reader must enforce the same unsafe-directory/symlink checks as Node | p1 | profile/global store / Go/Node security parity / Go launcher prerequisite | `logic-go/{profile_store.go,profile_store_test.go,README.md}` and store docs/check only if needed; no Node behavior/new deps | **Hard deps:** none. **Hard file conflicts:** `logic-go/profile_store.go`/`profile_store_test.go`/fixtures only against a card editing those files (090 if it touches Go tests — coordinate ownership); active 048 does not edit them. **Doc-only coordination:** logic-go README/test.sh + bin/README with 048/090/095/096 (not launch blockers). | done: merged `391eee083` (Go `ReadGlobalStore` global-parent dir/symlink/ownership validation + Node parity tests; `go test ./...` and `trich-profile-store-check.sh` ALL PASS) |
| 095 | Go launcher legacy-init diagnostics must report persisted/global effective config | p2 | launcher/profile diagnostics / legacy init compatibility / Go parity | `logic-go/internal/launcher/{profile_diag.go,launcher_test.go,parity_test.go if needed}`, `logic-go/README.md`, `bin/README.md` only if diagnostics wording needs alignment; no legacy JS evaluation/Node spawn, no store/service/host production changes | **Hard deps:** none. **Hard file conflicts:** `launcher_test.go` overlaps active 048 and 096 — wait/clear that test file first; same launcher package as 048 commands/doctor/service/supervisor — coordinate package checks. **Doc-only coordination:** logic-go README/test.sh + bin/README with 048/090/094/096 (not launch blockers once shared test file is free). | done: merged `e414f5a26` (legacy-only init.mjs diagnostics report persisted/global effective source/counts/warnings+mounts no-Node; focused launcher tests + go test ./... + trich-check ALL PASS; docs aligned) |
| 096 | Go launcher logs tail should scan bounded chunks instead of reading the entire service log | p2 | launcher logs / resource bounds / Go port parity | `logic-go/internal/launcher/{commands.go,launcher_test.go}`, launcher docs only if logs-tail behavior wording needs update; no Node revival, no service/host/store production changes | **Hard deps:** none. **Hard file conflicts:** `commands.go` + `launcher_test.go` overlap active 048; `launcher_test.go` overlaps 095 — wait/clear those source/test files first. **Doc-only coordination:** logic-go README/test.sh + bin/README with 048/090/094/095 (not launch blockers once shared source/test files are free). | done: merged `7f37d6777` (bounded reverse-chunk logs tail/follow scan; large-log allocation + newline/CRLF/non-UTF8/append/truncation/rotation tests; go test launcher + trich-check ALL PASS; docs aligned) |
| 097 | Container entrypoint overrides keep PID 1 reaping (`tini`/`--init`) | p1 | dev-container launch / PID 1 reaping / container regression tests | `bin/codesh`; `bin/trich-opencode.mjs`, `bin/trich-opencode-check.sh`, `test/code-container-limits.mjs`, `m5/container-launch.mjs`/`container-launch-check.mjs` argv/reaping assertions; docs/comments only if needed | **Hard deps:** none. **Hard file conflicts:** active 048 declares `bin/trich-opencode.mjs`/`bin/README.md` (WIP `3ada77847` has not modified them; coordinate split or land after 048); outer `bin/codesh`/tests and m5 launch checks disjoint from 048. **Doc-only coordination:** 074/095/096/README wording. No host/logic-go/launcher production or protocol/canonical-fixture changes | done: merged `97f9edd59` (`--init` on entrypoint overrides in codesh/trich-opencode; default paths keep image tini; run-tests 34/34, trich-opencode-check ALL PASS, m5 container-launch-check PASS, shellcheck PASS; docs updated) |
| 098 | Logic-go persistent buffer/view model for pane-filling built-ins (About, Options, Samples, Man, Buffers, Describe, Messages, VC, top) | p1 | layout / buffers / Go service view+ring/restore model | `logic-go/{views.go,view_ops.go,service.go,restore.go,PROTOCOL.md,*_test.go,*check.mjs,test.sh}`; optional `agent-cli/` docs only. **No host-wayland** (split to 118). | **Hard deps:** none. **Hard file conflicts:** none isolated; merged **064** (`1ae4c41`, top-option/restore plumbing in `logic-go/{service.go,restore.go}`), **070** (`42a7704`, symbol/LSP `service.go` handler), **111** (`751437f74` restore salvage), **106** (`3674d3a` per-buffer cwd), **102** (`759f9d19c` dynamic buffers), **112** (`2afcc33`/`b5797be` tiers/capture) are preserve-only baselines. **Split required:** live **103/105** own VC handlers in `vc.go`/`service.go` — 098 owns view-kind/ring/MRU/switch/bury/layout handlers and built-in view records in `views.go`/`view_ops.go`/`service.go`/`restore.go`: named function/hunk split in `service.go`/PROTOCOL or serialize; live **107** owns core/editkeys search state (production disjoint; only PROTOCOL/test docs).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test.sh/*check.mjs/test numbering/canonical fixtures; lead integrates docs. **Parallel-safe with (disjoint production files):** live **103/105** with named `service.go`/PROTOCOL split; live **107** (core/editkeys vs service views/ring; PROTOCOL/test docs only), **113** (test runner files disjoint; docs/timing coordination), host-only **104/108/109/110/117/119/122** (named host_render/internal splits where needed), merged **124** (`9b339c1`/`6f90141` palette/theme/option-schema baseline; logic service separate) as preserve-only. **118** is the dependent host follow-up, not parallel. Preserve C host + Go logic service split, canonical v0/protocol/restore contracts, 075 path-attempt policy, role checks, and token/path/secret redaction. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `32400a3` (reconciled; see card) |
| 099 | `top`: keyboard sort chords `s m` (memory) and `s p` (CPU), matching Dir | p1 | `top`/processes host keymap / command registry / tests | `host-wayland/{host_commands.c,host_input.c,host_processes.c,host_processes.h,README.md,tests/131-top-processes.sh,tests/132-top-attribution.sh}` | **Hard deps:** none (060/061/062/073/069 merged). **Hard conflicts:** none with 101 (merged `f160d4391`) (host_render/man palette; disjoint production, README doc-only) or active 111 (logic restore/service; disjoint). **Split required:** queued 115/103/105/106/108/116/117/118/119 etc share host_commands/input sections in other functions — named split or serialize. **Doc-only:** README/test numbering/test hunks. **Parallel-safe with:** 101 (merged `f160d4391`), active 111, queued 114 (samples/tests096/142 disjoint). | done: merged `14e3bfa26` (top `s m`/`s p` pending/toggle chords, commands default keys preserving scripts, cursor/filter stability, tests131/132/PPM/docs; focused x2 + parity-demo + full host 86/86 PASS jobs4 77.9s unit 101/0; no service/protocol/security changes) |
| 100 | y/n prompt: buttons beside the message like Trich; message font 30% smaller | p1 | host y/n inline prompt layout / typography | `host-wayland/{host_prompts.c,host_render.c,host_internal.h,README.md,tests/097-yn-prompt.sh,tests/080-m8-feedback-close.sh,tests/105-file-change-guard.sh,tests/119-safe-quit.sh}` | **Hard deps:** none. **Hard file conflicts:** none expected with active 069; blocked 063/064 later host work; doc-only README/test numbering. | done: merged `84662644a` (y/n buttons beside left-aligned message, 1.4x message font, bounded truncation/narrow shrink/gap/quit-list, accurate scale log, tests097/PPM/docs; focused 4 scripts x2 + full host 86/86 PASS jobs4 78.4s unit 101/0; residual <~280px label clipping) |
| 101 | Man page headings use Trich's heading/syntax blue (`--clr-nb0`/syntax2), not emphasis cream | p1 | Man viewer / host palette rendering | `host-wayland/{host_render.c,host_internal.h if named palette color,README.md,tests/135-man-style.sh,tests/088-man.sh if needed}`; `logic-go/{man.go,man_style_test.go}` only if heading classification needs correction | **Hard deps:** none (038/069 merged). **Hard conflicts:** none with 099 (merged `14e3bfa26`) (top keys/processes vs host_render Man draw/palette; README doc-only) or active 111 (logic restore/service vs man.go; disjoint). Queued 098 is logic-only service slice (no host_render). **Split required:** queued 104/105/107/110/116/117/118/119 edit host_render/internal in other sections — named split or serialize. **Doc-only:** README/Man docs/test numbering/PPM. **Parallel-safe with:** 099 (merged `14e3bfa26`), active 111, queued 114, 115 (symbol keymap commands/input vs host_render/man.go). | done: merged `f160d4391` (Man heading spans pal syntax blue #268bd2 dark/light, distinct heading blue vs body/emph/dim/link/red PPM tests135 + README, bold/link/italic/SGR precedence preserved; focused 135/088 x2 + host 86/86 PASS jobs4 77.3s unit101/0; residual no true italic/underline/mdoc role colors) |
| 102 | Remove fixed 32-buffer cap from native service (dynamic buffer storage, restore/save-all support) | p1 | logic-go buffer store / limits / restore / save-all / legacy parity | `logic-go/{core.go,restore.go,scenario.go,saveall.go,view_ops.go,service.go,PROTOCOL.md,README.md,*_test.go,*check.mjs,test.sh}`; `slice/trich_slice.c` only if lead approves legacy C change | **Hard deps:** none. **Hard file conflicts:** active 069 logic-go service/PROTOCOL/README/test.sh; queued 098 touches views/view_ops/service/restore/PROTOCOL/test.sh — serialize after/before or explicit split; **Doc-only coordination:** README/protocol/test numbering; preserve legacy C/canonical v0 baseline for <=32. | done: merged `759f9d19c` (removed Go 32-buffer cap/dynamic buffers, 33/128 opens/actions/close/reopen, scenario all buffers, restore separate 4096 bound/atomic validation, save-all complete counts + 1024 detail cap with truncated:true, legacy C baseline untouched, PROTOCOL/README + dynamic_buffers_test.go; logic 60/60 PASS 32.1s + go test subset + host 86/86 PASS jobs4 80.7s unit 101/0; residual legacy C cap/restore bounds/saveall detail cap/symbol overlay 256) |
| 103 | `vc equal` (`C-x v =`) parity: full working-tree/branch diff, not only focused file; `<`/`>` previous/next commit stepping + bounded read-only commit patches | p1 | VC/Git diff service + host VC view / command mapping | `logic-go/{vc.go,service.go,PROTOCOL.md,*_test.go,vc-check.mjs}`; `host-wayland/{host_vc.c,host_commands.c,host_input.c,host_special_views.c,service-client.c,service-client.h,README.md,tests/138-vc.sh,new focused tests}` | **Hard deps:** none (039 `7feddfecd`; 069 `ccb8c9c89`; 111 `751437f74`; 106 `3674d3a`; 064 `1ae4c41`; 070 `42a7704`). **Hard file conflicts:** queued **105** edits the same VC service operations (`vc.go`/`service.go`/PROTOCOL) and host `host_vc.c`/`host_commands.c`/`host_input.c`/`service-client.*`/tests138 diff/log view and key paths — true same-area conflict: serialize 103 and 105 (or explicit named function split only if lead assigns). **Split required (named sections):** live **098** owns view/ring handlers in `service.go`/PROTOCOL — 103 owns VC diff/equal/commit-step handlers in `service.go`/`vc.go`, named function/hunk split or serialize; live **104** owns host_vc hint/footer text vs 103 VC view/actions; live **107** owns isearch key dispatch in `host_input.c`; merged **124** palette/theme baseline and live **108/109/110/117/118/119/122** share host commands/input/render/special_views/service-client/README/tests hunks in different functions — assign named ownership or serialize; merged **064** (`1ae4c41` top/options/host test163/option schema), **070** (`42a7704` symbol overlay/service/bench/docs), **106/111/116/120/121/125/127** are preserve-only baselines.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/138-vc hunks; lead integrates docs. **Parallel-safe with:** **098** with named `service.go` handler split (PROTOCOL/test docs only), **107** (core/editkeys + host_input named split if shared; host_vc/commands/input vs host_input/render; docs only), **113** (test runner files disjoint; docs/timing coordination), **117** (host_render/internal pane chrome vs host_vc/commands/input; 103 avoids render hunks), **122** with named commands/render split, **119** with named host_input split; otherwise named splits/avoid 103's production files. Preserve 075 path-attempt policy, read-only role denials/no mutation/no seq/no restore changes, argv-only git/no-shell, bounded caps/timeouts/cancel, and token/secret/path/commit-subject non-leak rules. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `13a8e3f` (reconciled; see card) |
| 104 | Remove visible key-hint/legend text from host UI (VC log footer first) | p1 | host UI clean display / headers, footers, overlays, Assist | `host-wayland/{host_vc.c,host_render.c,host_prompts.c,host_assist.c,host_special_views.c,host_internal.h,README.md,tests/138-vc.sh,tests/136-goto-picker.sh,tests/141-symbol-ux.sh,tests/129-code-mounts.sh,tests/095-buffers-modehelp.sh,tests/062-m6-session-attention.sh,test-headless.sh}` | **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` top/options overlay/host_commands/host_prompts/host_special_views/host_internal/test163), **070** (`42a7704` host_render symbol-overlay functions/host_special_views pointer parity/test164), **099/100/101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named hunks):** live **103/105** VC view/keys vs 104 hint/footer text (`host_vc.c`/tests138); live **107** isearch render/status; live **108** About link in `host_special_views.c`; live **109** prompt paste/tests; live **110** Assist pinned footer/link geometry; live **117** pane chrome/`host_render.c` overlay/render hunks (named 070 overlay functions vs 117 pane chrome vs 104 hint/footer text, split named sections); live **118** persistent special-view lifecycle; live **119** host_input/wayland (production disjoint except README); live **122** tab-bar draw; merged **124** (`9b339c1`/`6f90141`) palette/theme/options baseline.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test numbering/PPM baselines/test hunk merges/test-headless coordinator; lead integrates docs. **Parallel-safe with:** **098** (logic-only service production files disjoint), **107** (core/editkeys + host_input vs 104 host_render/host_vc/prompts; named host_render status split if shared; docs only), **113** (runner files disjoint; docs/timing coordination), **119** (host_input/wayland production disjoint except README) (merged **124** palette/theme baseline preserve-only); host cards avoiding 104's production files or with named splits. Preserve all key bindings, prompt/overlay semantics, y/n lowercase choice buttons (labels not hints), palette/geometry, redaction/non-leak, and merged 064/070/100/101/106/111/116/120/121/125/127 behavior. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done: already present via `edc4045` (see card) |
| 105 | VC log parity: full `vc log` vs `vc log one-line`, all commits, search/keys, and highlighting | p1 | VC/Git log service + host VC log view / highlighting / command keymap | `logic-go/{vc.go,service.go,PROTOCOL.md,*_test.go,vc-check.mjs}`; `host-wayland/{host_vc.c,host_commands.c,host_input.c,host_special_views.c,service-client.c,service-client.h,host_render.c,README.md,tests/138-vc.sh,new focused tests}` | **Hard deps:** none (039 `7feddfecd`; 069 `ccb8c9c89`; 111 `751437f74`; 106 `3674d3a`; 064 `1ae4c41`; 070 `42a7704`). **Hard file conflicts:** queued **103** owns VC equal/diff/commit-step handlers and host `host_vc.c`/commands/input/service-client/tests138 — 105 owns VC log full/one-line/highlight/search/commit-open in the same VC service and host VC view/keys: true same-area conflict; serialize 103/105 (or explicit named function split only if lead assigns). **Split required (named sections):** live **098** owns view/ring handlers in `service.go`/PROTOCOL — 105 owns VC log handlers in `service.go`/`vc.go`, named function/hunk split or serialize; live **107** owns isearch key dispatch in `host_input.c`; live **104** edits `host_vc.c` footer/hints/tests138; merged **124** palette/theme baseline and live **108/109/110/117/118/119/122** share host commands/input/render/special_views/service-client/README/tests in different functions — named function/hunk ownership or serialize; merged **064** (`1ae4c41` top/options/option schema/host test163), **070** (`42a7704` symbol overlays/service/bench/docs), **101/106/111/116/120/121/125/127** preserve Man palette/current-dir/modeline/tab/display behavior.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/138-vc hunks; lead integrates docs. **Parallel-safe with:** **098** with named `service.go` handler split (PROTOCOL/test docs only), **107** (core/editkeys + host_input named split if shared; host_vc/commands/input vs host_input/render; docs only), **113** (runner files disjoint; docs/timing coordination), **119** with named host_input/wayland scroll split, **117** if host_render highlight hunks named-split, otherwise named splits/avoid 105's production files. Preserve 075 path-attempt policy, read-only/no-mutation/no-seq/no-restore, argv-only git/filtered env/bounds/timeout/cancel, and redaction/non-leak. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `b0008a5` (reconciled; see card) |
| 106 | Per-buffer current directory (`buf.dir`): prompts, commands, Dir buffers use active buffer's dir | p1 | workspace/current-directory model / service paths / host prompts+Assist | `logic-go/{views.go,view_ops.go,service.go,dir.go,dir_file_ops.go,save.go,saveas.go,shell.go,runline.go,vc.go,symbols*.go,restore.go,PROTOCOL.md,*_test.go,*check.mjs,test.sh}`; `host-wayland/{host_prompts.c,host_commands.c,host_input.c,host_special_views.c,host_assist.c,host_internal.h,wayland-host.c,README.md,tests/*.sh}`; optional `agent-cli/` docs | **Hard deps:** none. **Hard conflicts:** none with 101 (merged `f160d4391`) (no host_render; README doc-only). **Split required:** active 111 restore/salvage/startup vs 106 cwd fields/path resolution in restore/service (named split or serialize); 099 (merged `14e3bfa26`) top keys/input vs cwd commands/input; queued 098 view/ring model vs cwd model; 103/105 VC paths; 104 prompts/assist hints; 107/108/109/110/115/116/117/118/119 shared host/logic sections — named splits or serialize. **Doc-only:** README/PROTOCOL/test.sh/test numbering/canonical docs. **Parallel-safe with:** 101 (merged `f160d4391`), queued 114 (samples/tests096/142 disjoint); 117/119 only with named internal/wayland_host splits. | done: merged `3674d3a` (106 model/startup Dir/host prompts/profile-go test162 + fixture adaptations through `3674d3a`; branch removed) |
| 107 | Incremental search exits on non-search keys/commands like Trich (`C-f` ends isearch and moves forward) | p1 | editor incremental search / prompt key dispatch / keymap parity | `logic-go/{core.go,editkeys.go,editops.go if needed,PROTOCOL.md,README.md,*_test.go,editor-keymap-check.mjs,test.sh}`; `host-wayland/{host_input.c,host_render.c if needed,README.md,tests/010-core-host.sh,test-keys.sh,affected tests}` | **Hard deps:** none. **Hard file conflicts:** none live; **155** (active host output editable) shares `host-wayland/{host_input.c,host_render.c,host_commands.c}` and `{README.md,tests}` — split: 107 owns isearch prompt key dispatch/editor key map (`logic-go/{core.go,editkeys.go,editops.go}`, `host_input.c` isearch dispatch); 155 owns output-view editable render/input/pointer/clipboard; coordinate named function/test-hunk ownership or serialize. **157** (in flight no-tabs host) shares `host-wayland/{host_input.c,host_render.c,host_commands.c}` — split: 107 owns isearch dispatch; 157 owns tab-bar/tab commands/keys/geometry removal; named split or serialize. **Split required:** **155/157** host input/render/commands as above; **156** logic production disjoint (107 `core.go/editkeys.go` vs 156 `views.go/view_ops.go/service.go/restore.go/shell.go`); **113** runner files production-disjoint (docs/timing coordination only); merged **154** output editable baseline preserve-only. **Doc-only coordination:** README/PROTOCOL/test.sh/editor keymap docs/test numbering; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), **156** (logic production disjoint), **155/157** only with named host_input/host_render/host_commands/test splits. Preserve search match/point/cancel semantics, existing `search-forward` canonical fixtures, prompt/overlay precedence, redaction, and no buffer mutation from search itself. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: merged `0221e7e` (see card) |
| 108 | About: clickable link to global config (`~/.config/trich/init.json`) | p2 | host About locations / path links / global+profile init config | `host-wayland/{host_special_views.c,host_internal.h if field,host_commands.c if shared resolver,README.md,tests/104-about-describe-command.sh,new focused test}`; optional `bin/README.md` docs | **Hard deps:** none. **Hard file conflicts:** queued **118** (host promotion of persistent built-in/About buffer model) edits the same `host_special_views.c` About fields/locations/link functions and tests — true same-area conflict; serialize 118 first or 108 after 118's About model, or explicit named split only if lead assigns About structure to 118 and 108 adds its link row/field. **Split required (named hunks):** live **104** host_special_views/render hint text vs 108 About link/data; live **107** host_input/commands vs About resolver; live **109** pointer/PRIMARY input/commands; live **110** Assist link/pinned footer geometry; live **117** internal palette if added; live **119** touchpad scroll host_input/wayland vs About special_views/commands (production disjoint); live **122** tab-bar host commands/input; merged **124** palette/theme baseline; live **098** logic-only service production disjoint (docs only). Merged **064** (`1ae4c41` Options overlay edit/reset in host_special_views/host_commands/internal/tests163), **070** (`42a7704` host_special_views pointer parity/host_render overlays/tests164), **106** cwd/path model, **111** restore salvage, **116** Dir header, **127** per-pane modelines are preserve-only baselines.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README About/docs/test numbering/PPM baselines and `bin/README.md`; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination), **107** (host special_views/commands vs host_input/core disjoint production), **119** (touchpad scroll vs About special view), **117** (host_render/chrome vs 108 avoids render unless internal palette split); others named splits/avoid. Preserve 075 path-attempt policy (attempt absolute/`..`/symlink opens, surface OS errors), About read-only behavior, bounded links/logs, link cap, and redaction/non-leak (never log secrets, profile contents, or environment values beyond the safe path shown). Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `2b40d04` (reconciled; see card) |
| 109 | Middle-click paste from PRIMARY selection in editable buffers (and publish selected text to PRIMARY) | p1 | host pointer input / clipboard+PRIMARY selection / editable insert | `host-wayland/{host_input.c,host_platform.c,host_clipboard.c,host_internal.h,host_prompts.c if prompt paste,host_commands.c if hooks,wayland-host.c,README.md,tests/*.sh,test-keys.sh or new pointer/primary test}` | **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_prompts.c option prompt/host_commands.c/host_special_views.c/host_internal.h/host_processes/tests163), **070** (`42a7704` host_special_views pointer parity/host_render overlays/tests164), **101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named sections):** live **103/105** VC commands/input hunks; live **104** host_prompts/internal hint/paste hunks; live **107** host_input isearch key dispatch vs 109 BTN_MIDDLE/PRIMARY; live **108** host_internal/commands About hook; live **110** Assist link/input routing; live **117** host_internal/wayland palette sections; live **118** persistent special-view input/commands; live **119** host_input/wayland-host touchpad axis/scroll (109 owns BTN_MIDDLE/PRIMARY; 119 owns axis/scroll queue/pump); live **122** tab keys/input; merged **124** palette/theme baseline; live **098** logic-only service production disjoint (docs only).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/clipboard/pointer test numbering and PPM/primary test fixtures; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination), **107** with named host_input split, **119** with named host_input split, **117** (host_render/wayland/internal pane chrome if 109 avoids wayland palette hunk; named internal split otherwise), **108** host_internal/commands About vs 109 pointer/prompts/wayland (named internal/commands split); otherwise named splits/avoid. Preserve Wayland fd/event-loop nonblocking rules, declared `--primary-text`/`--clipboard-text` test flags, 058/token/path redaction, prompt/overlay precedence, read-only role checks, and canonical contracts. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `d20830a` (reconciled; see card) |
| 110 | Assist sidebar: pin VC + Dir footer to bottom of pane and make them Trich-style links | p1 | host Assist sidebar layout / pinned footer / clickable link rows | `host-wayland/{host_assist.c,host_internal.h,host_input.c,host_render.c if partial geometry,README.md,tests/140-assist-vc.sh,tests/116-assist-sidebar.sh,tests/120-assist-extras.sh,affected assist PPM tests}` | **Hard deps:** none (040 merged). **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_commands.c/host_prompts.c/host_special_views.c/host_internal.h/host_processes/tests163), **070** (`42a7704` host_render symbol-overlay functions/host_special_views pointer parity/tests164), **040/100/106/111/116/127** are preserve-only baselines. **Split required (named sections):** live **104** hint/footer text removal in assist vs 110 pinned footer/link geometry; live **107** isearch input/render vs 110 assist input/render; live **108** host_internal/commands About link vs 110 assist; live **109** pointer/PRIMARY host_input vs 110 assist click/link routing; live **117** host_render/internal/wayland pane chrome vs 110 Assist partial geometry; live **118** persistent special lifecycle/assist overlap; live **119** scroll/input vs 110 assist scroll; live **122** host commands/input/render tab sections; merged **124** palette/theme baseline; live **103/105** VC actions/service-client hooks vs 110 assist link actions (named host_vc/service-client split if shared).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README Assist section/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only service), **113** (runner files disjoint; docs/timing coordination), **107** (core/editkeys/host_input vs Assist host_assist/internal/partial render; named render split if shared; docs only), **117** (host_render/internal pane chrome if named-split/avoided), **119** (host_input/wayland scroll if named split/avoided), **108** (special_views/commands vs Assist production disjoint), host cards avoiding 110's production files. Preserve 040 cached async VC snapshot/no host git, 027 section scroll/actions, bounded/column-fit/UTF-8 rows, secret/token/path non-leak (logs lengths/fingerprints only), dark/light/scale/partial redraw. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `4609306` (reconciled; see card) |
| 111 | Restore startup resilience: skip/repair invalid restore entries instead of refusing to start | p0 | logic-go restore load/validation/salvage + service startup diagnostics | `logic-go/{restore.go,restore_test.go,service.go,socket.go,PROTOCOL.md,README.md,test.sh,*check.mjs}`; focused restore fixtures/tests; optional launcher docs/hint | **Hard deps:** none (069 merged; 102 merged `759f9d19c`). **Hard conflicts:** none with 099 (merged `14e3bfa26`)/101 host-only (production disjoint). **Split required:** queued 098 new view/ring/restore encoding vs 111 restore load/salvage/startup handlers; 103/105 VC handlers; 106 cwd fields/path resolution in restore/service — named function/hunk split or serialize; 107 core/editkeys disjoint (PROTOCOL/test.sh docs only). **Parallel-safe with:** 099 (merged `14e3bfa26`), 101 (merged `f160d4391`), queued 107, 114, 115, 117, 119 (host-only except optional view_ops boundary reply). **Doc-only:** logic-go README/PROTOCOL/test.sh/test numbering/blog/launcher docs. | done: merged `751437f74` (default transactional restore per-view salvage/stale absolute listing normalize or skip/out-of-root symlink security/layout/tab/ring/domain repair/valid unsaved preserved/safe diagnostics/canonical reload/--no-restore recovery fresh start+launcher hint/fatal structural cases unchanged; synthetic restore-check x2 + Go + full logic 60/60 serial PASS + trich-check ALL PASS, lead reproduced; owner runtime restore untouched) |

| 112 | Refresh committed test-gate/bench baselines and provenance after the 034–111 test additions | p1 | test baseline / forward perf artifacts / coverage parity / timing docs | `bench/results/*current*.json`, `bench/{README.md,LATENCY.md,test-tiers.json,TEST-TIERS.md,test-tier-config.mjs,test-gate.mjs,test-gate-selftest.mjs,check-perf-provenance.mjs}`, logic README counts; harness fixes only if stale assertion surfaces | **Timing gate (not active code lock):** capture only in quiet host window after 099 (merged `14e3bfa26`)/101/111 and queued test-editing cards merge; concurrent runs cause timing flakes. **Hard file conflicts:** none production; test.sh/test numbering/bench docs doc-only. **Parallel-safe with:** none during capture. | done: phase A `2afcc33` + phase B `b5797be` merged (manifest/coverage/docs/test160; m4/m5 cwd fixtures, m5-perf settle, latency roots, quiet-tail 40s; phase B branch removed) |
| 113 | Direct host/logic runner concurrency defaults and timing-flake policy | p1 | test reliability / direct Makefile defaults / flake policy / worker runbook | `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`, `logic-go/{test.sh,README.md}`, `bench/{README.md,TEST-TIERS.md}` timing wording; optional `m5/check.mjs` only for verified bug | **Hard deps:** none. **Hard file conflicts:** none live; this card edits `host-wayland/{Makefile,test-headless.sh,tests/run.sh,README.md}`, `logic-go/{test.sh,README.md}`, and `bench/{README.md,TEST-TIERS.md}` timing wording; optional `m5/check.mjs` only for a verified orchestration bug. Live **155/156/157** production files are disjoint; merged **107** (`0221e7e`) is preserve-only baseline; coordinate only README/test-numbering/timing/bench docs with their merges (lead integrates docs; never a launch blocker). **Split required:** none live. **Doc-only coordination:** host/logic/bench READMEs, timing/bench docs, test numbering; lead integrates wording/counts. **Parallel-safe with:** **155**, **156**, **157** (production files disjoint; docs/timing coordination only); merged **107** baseline preserve-only. Preserve all assertions/timing bounds/coverage; do not delete tests or silently hide failed stages. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: merged `bb5e1c0` (see card) |
| 114 | Bundled samples files should be named by language (e.g. `markdown.md`), not `sample.<ext>` | p2 | bundled language samples / file naming / docs+tests | `samples/*` (rename files + README); `host-wayland/README.md` samples section; `host-wayland/tests/096-samples-list-nav.sh`, `tests/142-markdown-viewer.sh`; m4/m5/agent-cli/logic-go docs/checks only where bundled sample filenames referenced | **Hard deps:** none. **Hard conflict:** none production; **116** shares only `tests/096-samples-list-nav.sh` with different assertions — split test096 hunk/doc coordination or serialize 114/116. **Doc-only:** README/sample docs/test numbering and test096/142 hunks. **Parallel-safe with:** 099 (merged `14e3bfa26`)/101/111, queued 098 (service slice), 104/105/108/109/110/115/117/118 (samples content disjoint). | done: merged `7d04e110a` (language-named samples go.go/c.c/cxx.cxx/javascript.js/json.json/python.py/sql.sql/html.html/xml.xml/css.css/sh.sh/markdown.md/diff.patch/cmake.cmake, Makefile/README kept; samples README/host README/tests096/142 docs updated; full host 86/86 PASS; residual content text generic names) |
| 115 | Stop adding default `A-g` bindings; remove 068's `A-g s`/`A-g r` symbol defaults | p1 | host command keymap / symbol UX default keys / owner init compatibility | `host-wayland/{host_commands.c,host_input.c if keymap/describe/log paths,README.md,tests/141-symbol-ux.sh,tests/136-goto-picker.sh,tests/099-globalkeys.sh,test-keys.sh}`; optional `agent-cli/README.md` docs | **Hard deps:** none. **Hard conflicts:** none with 101 (merged `f160d4391`) (host_render/man.go vs host symbol commands/input; README doc-only) or active 111 (logic restore/service; disjoint). **Split required:** 099 (merged `14e3bfa26`) top sort key/process sections in host_commands/input vs 115 symbol keymap sections; queued 103/105/106/107/108/109/110/116/117/118/119 shared host files different functions; **104** shares only tests141 hunk (production disjoint) — named split or serialize. **Doc-only:** README keymap/symbol docs/test numbering/test141 hunk. **Parallel-safe with:** 101 (merged `f160d4391`), active 111, queued 114, 117, 104 (test141 hunk only). | done: merged `fbf73b617` (removed default `A-g s`/`A-g r` host bindings; commands remain via A-x/profile/script/agent-cli as unbound; core `A-g d/e/h/l` and owner init bindings preserved; README/SYMBOLS/tests099/141/test-keys; focused x2 + full host 86/86 PASS) |
| 116 | Dir: remove `../` parent row and add Trich-style clickable absolute-path header (every path element links to its directory) | p1 | Dir service rows / host path header / pointer targeting | `logic-go/{dir.go,dir_*_test.go,listing.go,PROTOCOL.md,test.sh,*check.mjs}`; `host-wayland/{host_render.c,host_commands.c,host_input.c,host_internal.h,service-client.h,README.md,tests/133-dir-root.sh,tests/096-samples-list-nav.sh,tests/072-m7-dir-keys.sh,tests/080-m8-feedback-close.sh,tests/142-markdown-viewer.sh,new test}` | **Hard deps:** none. **Split required:** named sections with live 098 (view/ring vs Dir header metadata), 106 (cwd/path resolution), 121/125 (host shared files), 103/105/104/107/108/109/110/117/118/119/120/122/124 shared host_render/commands/input/internal/README/tests — named function/hunk ownership or serialize. **Doc-only:** README/PROTOCOL/test.sh/test numbering/tests096/142/150 hunks. **Parallel-safe with:** 098 (logic service only; docs), 113 (runner files disjoint; 112 capture quiet/serialize). Preserve 075 path attempts, canonical root/absolute Dir paths, bounded listing/window semantics, redaction, alias confinement, marks/bulk/open. | done: merged `0f18f2d` (follow-up absolute canonical Dir header segments + clickable navigation; host/logic/docs/tests 150/157 + unit/Go tests) |
| 117 | Highlight the current pane's top border like Trich | p1 | host pane chrome / active-pane focus highlight / dark+light renderer | `host-wayland/{host_render.c,host_internal.h,wayland-host.c,README.md,tests/073-m7-commands.sh,tests/075-m7-theme.sh,new focused test}` | **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_internal.h option fields/host_commands.c/host_special_views.c/host_render.c command-picker count cap/tests163), **070** (`42a7704` host_render.c symbol-overlay draw helpers/functions (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`)/`host_special_views.c` pointer parity/tests164), **099/101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named sections):** live **104** hint/footer render hunks; live **105** VC log highlight if `host_render.c` touched; live **107** isearch status render if needed; live **108** host_internal palette/resolver hook; live **110** Assist partial geometry; live **118** persistent special-view render/lifecycle; live **119** scroll/redraw helper/internal; live **122** tab-bar visibility/colors/geometry; merged **124** palette/theme baseline; live **098** logic-only service production disjoint (docs only).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** host README palette/chrome docs/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only), **103** (host_vc/commands/input; 117 avoids those unless named split), **107** if no `host_render` status hunk or named split, **108** if no internal palette hunk or named split, **113** (runner files disjoint; docs/timing coordination), **119** if host_render/internal split, **110** if partial render named split/avoided; otherwise named splits/avoid. Preserve dark/light/scale/theme palette, single/split pane geometry, per-pane modelines, partial redraw/hit-testing, and redaction. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `0b6bb4e` (reconciled; see card) |
| 118 | Host promotion of built-in surfaces to persistent buffers (About, Options, Samples, Man, Buffers, Describe, Messages, VC) | p1 | host-wayland special-view lifecycle / buffer-list+focus flows / render/input/tests | `host-wayland/{host_special_views.c,host_internal.h,host_commands.c,host_input.c,host_render.c,host_prompts.c,host_assist.c,wayland-host.c,README.md,tests/*.sh,new tests}`; optional agent-cli docs | **Hard deps:** **098** (service persistent buffer/view model and protocol/restore contract; do not launch until 098 lands or lead approves a named contract). **Hard file conflicts:** queued **108** (About global config link) edits the same `host_special_views.c` About fields/locations/link functions and tests — true same-area conflict; serialize (118 owns buffer structure, 108 adds link row/field) or lead named split. **Split required (named sections):** live **104** hint/footer text removal across host_special_views/render/prompts/assist; live **107** host_input/render; live **109** pointer/PRIMARY input/commands; live **110** Assist link/pinned footer geometry; live **117** host_render/internal/wayland pane chrome; live **119** scroll/input; live **122** tab-bar/commands/input; merged **124** palette/theme baseline; live **103/105** VC host_special_views/commands/input/service-client hunks — named function/hunk ownership or serialize; merged **064** (`1ae4c41` host_special_views Options overlay/host_commands/internal/tests163), **070** (`42a7704` host_special_views pointer parity/host_render overlays/tests164), **099/101/106/111/116/120/121/125/126/127** baselines preserve behavior.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test numbering/PPM/test hunk merges; lead integrates docs. **Parallel-safe with:** none guaranteed until **098** lands; 098 is a prerequisite, not parallel; after 098, **113** test runner production files disjoint (docs/timing only) and host-only cards with named splits/avoidance. Preserve C host + Go service split, 040 cached async VC snapshot, About/Options/Man/Samples link->open/restore semantics, 075 path-attempt policy, security/redaction, per-pane modelines/geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: already merged `ab39fa1` (reconciled; see card) |
| 119 | Touchpad scroll stops after reaching top/bottom (cannot reverse/hold) | p1 | host pointer touchpad/axis async scroll / boundary clamp / frame-sent unstick / tests | `host-wayland/{host_input.c,wayland-host.c,host_render.c if redraw helper,host_internal.h if helper,README.md,tests/082-m8-touch-scroll.sh,tests/070-m7-touch.sh,tests/091-core-editor.sh if scroll assertions,new test}`; optional `logic-go/view_ops.go` boundary reply only if documented additive | **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_internal.h/host_commands.c/host_prompts.c/host_special_views.c/host_processes.c/.h/tests163), **070** (`42a7704` host_render render overlays/host_special_views pointer parity/tests164), **101/106/111/116/120/121/125/127** are preserve-only baselines. **Split required (named sections):** live **103/105** VC command/input/scroll keys; live **104** host_render/internal hint/scroll hunks; live **107** host_input isearch key dispatch vs 119 axis/scroll async queue/pump/handlers; live **108** host_internal/commands About hook; live **109** host_input/wayland pointer/PRIMARY vs axis/scroll; live **110** Assist scroll/partial geometry; live **117** host_render/internal/wayland palette/scroll helper; live **118** persistent view/input scroll; live **122** host_input/render/commands tab sections; merged **124** palette/theme baseline; live **098** logic-only service files (optional additive `view_ops.go` boundary reply coordinate with 098; production otherwise disjoint; docs/test numbering only).  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/scroll docs/test numbering/PPM baselines; lead integrates docs. **Parallel-safe with:** **098** (logic-only service files; optional `view_ops.go` additive reply coordinate), **113** (runner files disjoint; docs/timing coordination), **107** (host_input named split isearch dispatch vs axis/scroll), **108** (host special_views/commands vs 119 host_input/wayland scroll disjoint), **117** if host_render/internal named split/avoided, **109** with named host_input split, **105** with host_input split; otherwise named splits/avoid. Preserve async scroll coalescing, frame_sent/present ordering, boundary no-op semantics, read-only/redaction, and canonical scroll tests. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `66298c0` (reconciled; see card) |
| 120 | `top`: procps-like multi-line summary/table layout + `c` full-command toggle + `M`/`P` sort + `1`/`m` summary toggles + table-viewport scrollbar (default full command, bounded redacted cmdline) | p1 | top/processes summary+table model / host custom renderer / keymap+command / bounded cmdline sampling / tests+docs | `logic-go/{processes.go,processes_*_test.go,PROCESSES.md,PROTOCOL.md,README.md,test.sh,*check.mjs}`; `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_input.c,host_render.c if helper,README.md,tests/131-top-processes.sh,tests/132-top-attribution.sh,new focused test}` | **Hard deps:** none. **Split required:** named sections with live 098 (processes.go vs views/service), 103/104/105/107/108/109/110/116/118/119/121/122/124/125 shared host_processes/commands/input/render/README/tests; 064 dependent; 125 owns uniform q/Space/Backspace including top main-table bury/page (split `host_processes_key`/scroll helper or serialize). **Doc-only:** PROCESSES/PROTOCOL/README/test.sh/test numbering/PPM. **Parallel-safe with:** 098 (processes.go vs view/service production split; docs), 113 (runner files disjoint; 112 capture quiet/serialize). Preserve 058/062/063/075 security/redaction/no-environ/no-persist/no-log, safe-actions, bounded cmdline redaction, tests131/132. | done: merged `ea2f773` (follow-up M/P sort, 1/m toggles, table-viewport scrollbar geometry; host/logic/processes tests158/docs; branch removed) |
| 121 | Last-tab close / blank startup hide the tab bar while keeping live bufs/layout; bar returns when a new tab opens | p1 | area tab lifecycle / last-tab close / tab-bar visibility+geometry / service 0-tab state / tests+docs | `logic-go/{view_ops.go,views.go,restore.go,tab_close_test.go,add_tab_test.go,PROTOCOL.md,README.md,test.sh,*check.mjs}`; `host-wayland/{host_commands.c,host_input.c,host_render.c,host_internal.h,README.md,tests/106-add-tab.sh,tests/073-m7-commands.sh,new test}` | **Hard deps:** none. **Split required:** named sections with live 098 (view_ops/views/restore), 106 (views/service cwd), 103/105 (VC service/commands/input), 107/108/109/110/116/117/118/119/120/122/124/125 shared host files/tests; 122 owns visible tab colors/brackets/cells vs 121 hidden-bar state/visibility geometry — named split or serialize; 120/125 host_processes separate. **Doc-only:** README/PROTOCOL/test.sh/test numbering/tab PPM/shared 106/073/080/149 hunks. **Parallel-safe with:** 113 (runner files disjoint; 112 capture quiet/serialize); otherwise named splits. Preserve 003/034 tabs, restore legacy migration, hidden-bar/no-row geometry, close-buffer/last-tab safety; keep live tab buffers/panes on last-tab close. | done: merged `2afcc33` (tabless hidden-bar state keeps last tab live; hidden startup Dir; restore/parse flags; tests149/159, dir reveal fallback, open-file reuse; branch removed) |
| 122 | Tab bar current tab uses emph color, others regular text; remove `[ ]` brackets around current tab | p1 | host tab bar typography/colors / bracket removal / tab geometry+hit / PPM+docs tests | `host-wayland/{host_render.c,host_internal.h,host_commands.c,README.md,tests/106-add-tab.sh,tests/073-m7-commands.sh,affected tab PPM tests,new focused test}` | **Hard deps:** none. **Hard file conflicts:** none active; merged **064** (`1ae4c41` host_render.c command-picker count cap/host_commands.c/host_internal.h/host_special_views.c/tests163), **070** (`42a7704` host_render.c symbol-overlay draw helpers/functions/host_special_views pointer parity/tests164), **121/125/127** are preserve-only baselines. **Split required (named sections):** live **103/105** VC host commands/input/render hunks; live **104** hint/footer render; live **107** isearch render/input; live **108** commands/input About hook; live **109** host_input tests; live **110** Assist render/geometry; live **117** pane chrome/tab-bar draw; live **118** persistent render/lifecycle; live **119** host_input/render scroll; merged **124** palette/theme baseline; live **098** logic-only service production disjoint.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** host README tab-bar/palette docs, test numbering/PPM baselines and shared tab PPM/test hunks (`tests/106-add-tab.sh`, `tests/073-m7-commands.sh`); lead integrates docs. **Parallel-safe with:** **098** (logic-only), **113** (runner files disjoint; docs/timing coordination), **107** (host_input named split isearch vs tab keys; core/editkeys disjoint), **108** (host special_views/commands if named split), **119** if host_input/render split; otherwise named splits/avoid. Preserve one top tab bar for n_tabs >= 1, 0-tab hidden geometry, tab click-close/select/IDs, area/window tab ownership, dark/light palettes, scale/zoom, partial-redraw visual hashing/windowed parity, and no bracket remnants in visible cells. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: already merged `f285548` (reconciled; see card) |
| 123 | Expand bundled `markdown.md` sample into a more extensive Markdown showcase | p2 | bundled markdown sample / Rich viewer coverage / samples docs+tests | `samples/markdown.md`; `samples/README.md`; `host-wayland/README.md` samples/markdown docs; `host-wayland/tests/142-markdown-viewer.sh` (link/anchor counts + coverage); optional logic markdown test only if renderer bug exposed | **Hard deps:** none. **Hard conflicts:** none with active 111 (logic restore/service) or 063 (top detail overlay; host sample/tests142 disjoint; README doc-only). **Split required:** queued 116 shares tests142 Dir parent hunks (split/coordinate); 104/119/120/121/122 shared README/tests/PPM doc-only or disjoint production — named split or serialize where overlapping; 112/113 wait. **Doc-only:** samples README/host README/test numbering/tests142 hunks. **Parallel-safe with:** active 111, active 063, queued 119/120/121/122 (sample file/tests142 disjoint production); 116 only with tests142 split. Preserve @samples bounds/read-only, markdown.md filename, e edit/save/rich reload, no secrets/network. | done: merged `7826d931c` (255-line markdown.md Rich showcase + samples/host docs + tests142 links9/anchors18/scaled18/code10/240 lines; fixed bare autolink children + host_markdown_link_move use-after-free; focused 142/096/137 x2 + Go markdown + host 86/86 PASS jobs4 79.8s unit101/0) |
| 124 | Named color themes + modern palette trial with light/dark UI (unify UI/syntax palettes, options/CLI/command/screen switching) | p1 | host palette/theme system / syntax palette unification / Options+command UI / CLI+script / profile option / tests+docs | `host-wayland/{host_render.c,host_internal.h,wayland-host.c,host_commands.c,host_special_views.c,host_assist.c,host_input.c,host_prompts.c,host_vc.c,host_processes.c,host_markdown.c,host_platform.c,README.md,TEST-COVERAGE.md,tests/*.sh}`; `syntax/{host_bridge.c,host_bridge.h,host_bridge_check.sh,engine/host_bridge_test.c,engine/acceptance_test.c,palette/*,README.md}`; `bin/{trich-option-schema.mjs,README.md,*-check.sh}`; `logic-go/fixtures/option_schema_manifest.json` (+parity fixtures if option schema touched) | **Done/merged** `9b339c1` + `6f90141` on main `fab8455` (2026-12-25; shared palette registry/modern dark+light palette/theme+palette switching core, CLI/command/script/Options switching, option schema/fixtures core.theme.palette, syntax bridge palette unification, tests155, docs; branch removed). Now a preserve-only baseline for live cards: palette registry/theme state/options/profile/global switching/tests155/125/127/128/129/133/134/136/137 host UI and 130/132/135 logic slices must preserve it. 137 adds additive `ruler.enabled` option alongside existing `ruler.col` preserving existing 064/070/124 option schema/parity/fixtures entries. Active owner-feedback cards 128-137 share host_render/input/commands/internal/README/tests in different functions/sections or logic service/PROTOCOL files — use named function/hunk/test splits or serialize; no active 124 lock. Preserve Solarized default/aliases and existing theme behavior, 075 path-attempt policy, accessibility/contrast budgets, canonical syntax fixtures, and redaction; no full theme-file engine. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. | done 2026-12-25: merged `9b339c1` + `6f90141` (shared palette registry/modern palette/theme+palette switching core/option core.theme.palette/syntax bridge palette/tests155/docs/schema docs; branch removed) |
| 125 | Uniform loose standard for display (non-editable/"div") buffers: `q` bury, `Space` page down, `Backspace` page up | p1 | host key dispatch / display-buffer navigation / read-only surfaces / tests+docs | `host-wayland/{host_processes.c,host_processes.h,host_input.c,host_commands.c,host_render.c,host_internal.h,host_special_views.c,host_vc.c,host_markdown.c,host_assist.c,README.md,tests/131-top-processes.sh,tests/132-top-attribution.sh,tests/133-dir-root.sh,tests/135-man-style.sh,tests/138-vc.sh,tests/140-assist-vc.sh,tests/142-markdown-viewer.sh,tests/099-globalkeys.sh,tests/010-core-host.sh,new focused display-buffer-keys test}` | **Hard deps:** none. **Split required:** named sections with live 120 (top layout/toggles/scrollbar vs 125 top main-table q/Space/Backspace/scroll helper; split `host_processes_key`/tests131/132 or serialize), 121/118/126 and 103/105/104/106/107/108/109/110/116/117/119/122/124 shared host files/tests — named ownership or serialize. **Doc-only:** README/PROTOCOL/test numbering/PPM/shared test hunks. **Parallel-safe with:** 098 (logic service only; optional view_ops doc), 113 (runner config disjoint; 112 capture quiet/serialize). Preserve C host+Go split, canonical contracts, 075 path attempts, roles/redaction, prompt/overlay/y-n precedence, editable core; do not make display buffers editable. | done: merged `2afcc33` (display-buffer q/Space/Backspace helper, top main-table bury/page, page logs/aliases, matrix test160 + 131 update, host_processes merge fix; branch removed) |
| 126 | Code buffer: `Enter` opens a new prompt entry (`code-prompt`) for the active/selected session | p1 | Code cockpit / prompt entry / host key dispatch / tests+docs | `host-wayland/{host_commands.c,host_input.c,host_prompts.c if prompt open/history,host_vc.c if shared Code/VC key dispatch,host_internal.h if helper,README.md,tests/113-code-prompt-history.sh,tests/123-code-rows.sh if present,Code row/prompt tests,new focused code-enter-prompt test}`; optional `logic-go/opencode.go`/PROTOCOL docs only if prompt request metadata changes | **Hard deps:** none. **Split required:** named `host_code_key` Enter section vs live 103/104/105/107/108/109/110/116/117/119/120/121/122/124/125 shared host_commands/input/prompts/README/tests sections; 098/106 logic docs only; preserve 014 row action click/action-index tests, 015/087 prompt editor/history, 063 safe actions. **Doc-only:** README/PROTOCOL/test numbering/test hunks. **Parallel-safe with:** 098 (logic-only), 113 (runner config disjoint; 112 capture quiet/serialize), 125 with named split in `host_commands.c` Code key vs display-buffer key dispatch. Preserve Code read-only/prompt/secret redaction, y/n/question/cancel precedence, active session targeting, prompt editor/history, pointer row clicks/actions. | done: merged `6628ebb` (Code buffer Enter opens Code prompt entry; host_commands + README + tests/156 + updated 050/061/103/112; branch removed) |
| 127 | Per-buffer modelines belong at the top of the pane holding that buffer (not once at top of frame/window) | p1 | host pane chrome / per-pane modeline rendering / layout geometry / focus+pointer / status surfaces / tests+docs | `host-wayland/{host_render.c,host_internal.h,host_input.c,host_commands.c,host_platform.c,host_assist.c,host_vc.c,host_processes.c,host_markdown.c,README.md,TEST-COVERAGE.md,tests/*.sh,new focused per-pane-modeline test}` | **Hard deps:** none. **Split required:** named sections with live 121 (hidden-bar/last-tab geometry), 122 (tab-bar typography/cells), 104/103/105/106/107/108/109/110/116/117/118/119/120/124/125/126 shared host_render/internal/commands/input/PPM/tests sections; 098/106 logic docs only — named ownership or serialize. **Doc-only:** README/TEST-COVERAGE/test numbering/PPM/shared test hunks. **Parallel-safe with:** 098 (logic service only; docs), 113 (runner files disjoint; 112 capture quiet/serialize). Preserve 075 path attempts, C host+Go split, canonical contracts, roles/redaction, pointer/focus geometry, Dir header/tab icons; include every split pane's own modeline and hide tab bar blank-startup geometry per 121. | done: merged `c330f11` + follow-up through `330c28c` (per-pane modeline geometry/draw/log/hash/redraw/damage/special geometry/disk suffix, content-row scroll contract/tests161/175/176/177; branches removed) |
| 128 | Active-line underline uses the cursor color (Bred parity) | p1 | host renderer / editable active-line underline / cursor color / palette metadata | `syntax/palette/{palette_data.h,palette_ui.json}`, `host-wayland/{host_render.c,host_input.c,host_internal.h,README.md,test-editops.sh,tests/075-m7-theme.sh,tests/155-color-themes.sh}`, syntax checks/docs | owner feedback 2026-12-25: active-line underline same clr as cursor (trich too light); merged 124 palette/theme baseline; split named active-line/cursor draw vs 129 modeline vs 133 popup vs 137 ruler; parallel-safe with 098/113/130/132/135; preserve 075/redaction | done 2026-12-25: merged `9a69e41` (see card) |
| 129 | Host modeline parity: editable dir on right, per-pane buf close x, remove mode-name text, Dir top-line as modeline + conditional clear-marks icon | p1 | host renderer / per-pane modeline + Dir header / close/clear pointer targets / tests+docs | `host-wayland/{host_render.c,host_internal.h,host_input.c,host_commands.c,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,tests/150-dir-header.sh,tests/157-dir-header-absolute.sh,tests/host_unit_tests.c,affected modeline/PPM tests}` | owner feedback 2026-12-25: dir in ed modeline right; buf close x various buf types; remove mode name; rm extra Dir modeline (top path line=modeline); clear marks only when marks + icon; companion logic Dir viewport slice 130; merged 127/116/106/124 baseline; split named modeline/Dir-header vs 128/131/133/134/136/137; parallel-safe with 130/098/113 | done 2026-12-25: merged `03da3f8` (see card) |
| 130 | Logic-go Dir pane viewport/scroll contract for top-line-as-modeline (`modeline_rows=0`) | p1 | logic-go layout/viewport additive metadata + Dir scroll/reveal/window math + PROTOCOL+tests | `logic-go/{views.go,view_ops.go if Dir scroll math,PROTOCOL.md,README.md,pane_content_rows_test.go,Dir checks,*_test.go}`, test.sh numbering docs | owner feedback 2026-12-25 host 129 slice split: Dir panes modeline_rows=0/content_rows=rows, non-Dir stays 1/rows-1, Dir top header deductions/scroll clamp; merged 127 baseline; split named views/PROTOCOL vs 098/132/135; parallel-safe with 129 host/128/131/133/134/136/137/113 | done 2026-12-25: merged `e58b14f` (see card) |
| 131 | Bred utility buffers: `C-h k` Describe Key buffer + ASCII chart command | p1 | host help/utility views / key capture / ASCII table / commands+render+tests+docs | `host-wayland/{host_special_views.c,host_internal.h,host_commands.c,host_input.c,host_render.c,host_prompts.c,README.md,TEST-COVERAGE.md,tests/084-m8-describe-ui.sh,affected describe-key tests,new focused test,host_unit_tests.c}` | owner feedback 2026-12-25: C-h k opens new buf with key descr like bred; owner note s binding in new buf is nb (default not bound; Bred s->source oracle noted); add bred `ascii` cmd/table (4x32 codes 0..127, D/H/B/O/C/ctrl/spec/long, v verbose/g refresh/default hidden cols); merged 124/127/064/070 baselines; split named utility views vs 128/129/133/134/136/137; parallel-safe with 098/113/130/132/135 | done 2026-12-25: merged `6ce240d` (see card) |
| 132 | Logic-go rendered Markdown modified-on-disk state (stop silent auto-reload; additive flag + explicit revert/reload) | p1 | logic-go markdown source watch + modified_on_disk additive state + revert/reload contract + PROTOCOL/tests | `logic-go/{markdown.go,markdown_test.go,views.go if serialization,service.go if watch lifecycle,PROTOCOL.md,README.md,markdown checks,*_test.go}` | owner feedback 2026-12-25 host popup slice 132/133 split: markdown source change sets modified_on_disk and keeps stale rendered content until explicit reload/revert clears; merged 076/111 baselines; split named views/service/PROTOCOL vs 098/130; parallel-safe with 133 host/128/129/131/134/136/137 | done 2026-12-25: merged `a2d0768` (see card) |
| 133 | Host prominent "Buffer modified on disk" popup for editable and rendered Markdown buffers | p1 | host renderer/overlay + pointer/actions + disk state UI / tests+docs | `host-wayland/{host_render.c,host_input.c,host_commands.c,host_internal.h,host_markdown.c,README.md,TEST-COVERAGE.md,tests/105-file-change-guard.sh,tests/142-markdown-viewer.sh,test-headless.sh,host_unit_tests.c,new focused test}` | owner feedback 2026-12-25: missing Bred clear modified-on-disk popup over top of buf for ed + rendered markdown; popup text/nb3-like border/left accent, Revert/Overwrite or Revert/Reload actions, pointer precedence, per-pane; companion 132 flag contract; split named overlay vs 128/129/131/134/136/137; parallel-safe with 132/098/130/135/113 | done 2026-12-25: merged `43656da` (see card) |
| 134 | Typing clears say/yell/echo status like Bred | p1 | host status/echo lifecycle + input dispatch + service/core echo clearing / tests+docs | `host-wayland/{host_prompts.c,host_input.c,host_render.c,host_commands.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/101-messages.sh,affected echo tests,new focused test}`; `logic-go/{core.go,editops.go,service.go,PROTOCOL.md}` only additive echo-clear if needed | owner feedback 2026-12-25: yell etc messages stay when typing; Bred Mess.echoMore clears on each keypress/input; audit all real key/text/paste/script/special paths host echo/hot/service view echo/core slice echo; retain message log + prompt/pending/overlay precedence; split named input/echo dispatch vs 128/129/131/133/136/137 and logic echo hunks vs 098/130/132/135; parallel-safe low; serialize named | done 2026-12-25: merged `0598ba8` (see card) |
| 135 | Logic-go Docker container service backend (`docker` list/details/stop contract) | p1 | logic-go Docker op/backend / argv-only runtime exec / capability+role security / PROTOCOL+fixtures | `logic-go/{docker.go or docker_*.go,*_test.go,service.go,cmd/trich-service/main.go if runtime flags,PROTOCOL.md,README.md,docker checks,fixtures/docker/*}` | owner feedback 2026-12-25: missing Bred Docker cmd logic slice split 135/136; bounded argv-only docker/podman ps/details/stop, filtered env/timeouts/cancel/caps, role/capability/safe-actions policy, redaction, no shell; additive contract coordinated with host 136; split named service.go/PROTOCOL vs 098/130/132; parallel-safe with 136/128/129/131/133/134/137/113 | done 2026-12-25: merged `e8320ea` (see card) |
| 136 | Host Docker Containers/Details UI (`docker` command, Bred parity) | p1 | host Docker views/commands/keymap/pointer/render / tests+docs | `host-wayland/{new host_docker.c/.h,host_internal.h,host_commands.c,host_input.c,host_render.c,host_special_views.c,Makefile,README.md,TEST-COVERAGE.md,new focused docker test,host_unit_tests.c}` | owner feedback 2026-12-25: missing Bred Docker cmd host slice 135/136; `docker` opens/reuses Containers (ID/NAME/IMAGE rows/stop icon/loading/error), g refresh, Enter/click details, o other pane, s stop confirm/policy, q bury, display keys; consumes 135 op contract; split named Docker views vs 128/129/131/133/134/137; parallel-safe with 135/098/130/132/113 | done 2026-12-25: merged `3e77bad` (see card) |
| 137 | Editor ruler guide (`ruler.enabled`/`ruler.col`, Bred ext/ruler parity) | p1 | host editor ruler guide + option schema/overlay + commands / tests+docs | `host-wayland/{host_render.c,host_input.c,host_commands.c,host_internal.h,host_special_views.c,README.md,TEST-COVERAGE.md,tests/123-option-scope.sh,tests/075-m7-theme.sh,new focused ruler test,host_unit_tests.c}`; `bin/trich-option-schema.mjs`; `logic-go/{option_schema.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json,option_schema_test.go}` | owner feedback 2026-12-25: missing the ruler; Bred ext/ruler vertical 1px column guide at ruler.col default 100 with ruler.enabled default true, enable ruler/buffer enable ruler, fill-to-ruler if supported; host reads effective options, live updates, clip/scroll/scale/modeline/theme/hash; additive ruler.enabled schema/parity preserving 064/124 baseline; split named ruler draw vs 128/129/131/133/134/136; logic slices production disjoint option schema parity coordination; parallel-safe with 098/113/130/132/135 | done 2026-12-25: merged `8d472ce` (see card) |
| 138 | Prominent Bred-style prompt panel above the buffer (`Compile Command in <dir>` example) | p1 | host prompt panel geometry/render/pointer/input / tests+docs | `host-wayland/{host_prompts.c,host_render.c,host_input.c,host_internal.h,host_commands.c,README.md,TEST-COVERAGE.md,tests/139-prompt-editors.sh,tests/086-open-prompts.sh,tests/111-code-prompt-history.sh,test-shell-compile.sh,new focused prominent-prompt test,host_unit_tests.c}` | owner feedback 2026-12-25: editable prompts should open above buffer as prominent multi-line panel shifting buffer down, little icon + `Compile Command in <dir>` title, full-width input row own bg/fill, visible editor cursor; editable prompt kinds panel parity; merged 087/100/097/124/127 baselines; split named prompt-panel vs 129 modeline/Dir header, 133 popup overlay, 131 utility views, 134 clear echo, 136/137 host functions; logic 098/130/132/135 production-disjoint; parallel-safe with 098/113/130/132/135 | done 2026-12-25: merged `3756468` (see card) |
| 139 | Function-key tokenization + init/profile binding + describe-key parity (`F1`-`F24`, e.g. `F8`) | p1 | host key tokenization / profile bindings / describe-key capture / init grammar parity / tests+docs | `host-wayland/{host_input.c,host_commands.c,host_internal.h,README.md,TEST-COVERAGE.md,test-keys.sh,tests/080-m8-feedback-close.sh,tests/084-m8-describe-ui.sh,tests/085-profile-config.sh,new focused function-key test}`; `bin/trich-init.mjs`; launcher init_config only if divergence | owner feedback 2026-12-25: init binds F8 (shell command in buffer), real F8 gives C-h k unbound; special_key_token lacks XKB_KEY_F1-F24 so real key emits empty token and profile binding/describe never fires; add F1-F24 (+ C-/A-/C-A- combos per init grammar), rawkey/profile/describe-key capture/script equivalence; merged 124/127/064/070 baselines; split named host key/describe capture vs 131 Describe Key buffer, 129/133/134/136/137/138/140/141/142 host functions; logic 098/130/132/135 production-disjoint; parallel-safe with 098/113/130/132/135 | done 2026-12-25: merged `20d71f2` (see card) |
| 140 | `A-g t` / profile `go` commands stay in place in certain Dir buffers | p1 | host profile-go relative base + logic-go per-buffer current-dir path resolution / tests+docs | `host-wayland/{host_commands.c,host_prompts.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/085-profile-config.sh,tests/162-profile-go-cwd.sh,new focused Dir profile-go test}`; `logic-go/{current_dir.go,dir.go,dir_place.go,current_dir_test.go,dir_*test.go,PROTOCOL.md doc-only}` | owner feedback 2026-12-25: A-g t go tmp works in text bufs but stays in place in certain Dir bufs; alias/empty/relative Dir current_dir host fallback + requestPathAttempt requires base even for absolute target no_buffer; fix absolute request bypass, Dir alias/restored/split/focus resolution, host/service relative base parity; merged 106/116/127/124/064/070 baselines; split named host profile-go vs 129 Dir header/138 prompts/139 profile binding and logic current_dir/dir vs 130/098/132/135; parallel-safe with 098/113/130/132/135 | done 2026-12-25: merged `445259f` (see card) |
| 141 | Close buffer (`C-x k`) available and working in all buffers (Code first) | p1 | host command metadata/dispatch + logic-go close-buffer all view kinds/session cleanup / tests+docs | `host-wayland/{host_commands.c,host_input.c,host_prompts.c,host_internal.h,host_render.c,wayland-host.c,README.md,TEST-COVERAGE.md,tests/073-m7-commands.sh,tests/080-m8-feedback-close.sh,tests/081-m8-command-filter.sh,code/special tests,new focused all-buffer close test}`; `logic-go/{view_ops.go,close_buffer_test.go,container_manager.go,builtin_views_test.go,tab_close_test.go,dynamic_buffers_test.go,restore.go if cleanup,PROTOCOL.md}` | owner feedback 2026-12-25: C-x k fails in Code buf, close buffer missing, should be available in all bufs; metadata only editable/dir/markdown, host_cmd_close_buffer rejects Code, handleCloseBuffer rejects external/output/processes; make global, close Code views + stop session via supervisor/code-session close cleanup, shell/output cleanup, all special/builtin views, preserve dirty confirm/last-buffer/role rules; Bred Buf.remove/onRemove parity; merged 062/063/080/104/142/159 baselines; split named close dispatch vs 131/133/134/136/137/138/139/140; logic named splits vs 098/130/132/135; parallel-safe with 113 and named splits | done 2026-12-25: merged `f8a8b43` (see card) |
| 142 | Dir `+` mkdir false `already_exists`: `02` collides with existing `2` | p1 | Dir mkdir prompt/host request + logic-go dir name/path resolution / tests+docs | `host-wayland/{host_commands.c,host_prompts.c,host_input.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/072-m7-dir-keys.sh,tests/089-dir-ops.sh,new focused leading-zero Dir name test}`; `logic-go/{dir.go,dir_file_ops.go,fileops_confine.go,dir_*test.go,fileops_audit_test.go,PROTOCOL.md doc-only}` | owner feedback 2026-12-25: in dir `+` creating `02` says dir already exists though only `2` exists; names must be byte-exact, no leading-zero/numeric coercion in prompt/JSON/dirResolveChild/dirConfine/confinedRoot/openParent/Mkdirat; cover mkdir/create/rename/copy/link with 2/02/002/nested/absolute/relative; merged 064/070/124/106/116/075 baselines; split named Dir mkdir vs 129 header/130 viewport/140 profile-go/138 prompt panel; parallel-safe with 098/113/132/135 and named splits | done 2026-12-25: merged `a6ab09d` (see card) |
| 143 | Dir sort must intermix directories and files like Bred (remove dirs-first grouping; legacy `size` -> asc parity) | p1 | logic-go Dir sort comparator/legacy direction + host sort expectations / tests+docs | `logic-go/{dir.go,dir_*test.go,dir-sort-check.mjs,dir-latency-check.mjs,dir_cache_test.go,dir_visibility_test.go,PROTOCOL.md,README.md}`; `host-wayland/{host_commands.c if wording,README.md,TEST-COVERAGE.md,tests/060-m6-dir.sh,tests/072-m7-dir-keys.sh,tests/074-m7-panes.sh,tests/089-dir-ops.sh}` | owner feedback 2026-12-25: dirs sorted separately from files; owner says treat same like Bred, `s s` should intermingle dirs/files (example a size2, 096/ dir size4, b size18 -> ascending a, 096/, b); sortDirEntries forces dirs-first every mode and maps legacy size->desc vs Bred size->size-asc; remove kind grouping, fix legacy size asc/toggle/listing.sort, update tests/docs/PROTOCOL; merged 124/064/070/106/116/127 baselines; named splits in dir.go vs 130/140/142 and host tests vs 129/138/144; parallel-safe with 098/113/132/135 and named splits | done 2026-12-25: merged `8d1e04c` (see card) |
| 144 | Bred Dir file-size thousands highlight (`dir-size-thou` syntax1 color) | p1 | host renderer Dir size column segmentation/color / PPM+docs tests | `host-wayland/{host_render.c,host_internal.h,README.md,TEST-COVERAGE.md,new focused Dir size highlight test,affected Dir/PPM tests,host_unit_tests.c}`; `syntax/palette/*` only if documented Bred syntax1 mapping needs metadata | owner feedback 2026-12-25: missing Bred's Dir highlight on file size helps read size; Bred size() spans highlight thousands group(s) with dir-size-thou color var(--clr-syntax1), millions/remainder plain, no commas, right aligned, all row kinds; Trich host_draw_dir_row draws one plain %lld cell; implement exact segmented highlight in all palettes/scale/scroll/marked rows/PPM tests; merged 124/127/106/116 baselines; split named size draw vs 129 Dir header/modeline and 128 active-line/cursor palette; logic 098/113/130/132/135/140/142/143 production-disjoint | done 2026-12-25: merged `4a6e4ed` (see card) |
| 145 | Backspace fails editing filter in Switch to Buffer (`C-x b`) prompt | p1 | host Buffers/Switch prompt filter input dispatch/page-key ordering / tests+docs | `host-wayland/{host_input.c,host_special_views.c,host_internal.h if helper,host_render.c if page-key helper,README.md,TEST-COVERAGE.md,tests/095-buffers-modehelp.sh,tests/160-display-buffer-keys.sh,test-headless.sh,new focused prompt-filter test,host_unit_tests.c}` | owner feedback 2026-12-25: backspace failing in switch-to-buf prompt; host_apply_key_seq calls host_buffers_page_key before host_buffers_key and host_display_page_key_dir maps Backspace to page-up, intercepting filter_edit Backspace before host_buffers_filter_backspace; route filter-edit Backspace to UTF-8-aware filter delete in C-x b prompt and Buffers f// filter while keeping list-mode Backspace page-up (125/160), tests/logs/PPM/redaction; merged 098/125/124/127 baselines; host-only, named split vs 129/131/138; logic 098/113/130/132/135/140/142/143 production-disjoint | done 2026-12-25: merged `5ef5898` (see card) |
| 146 | `C-x k` after cancelled exit shows stale save-these-buffers/quit prompt instead of single-buffer close prompt | p1 | host quit guard state isolation + close-buffer vs quit-unsaved dispatch / tests+docs | `host-wayland/{host_prompts.c,host_input.c,host_commands.c,host_render.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/080-m8-feedback-close.sh,tests/119-safe-quit.sh,tests/097-yn-prompt.sh,new focused cancelled-quit-then-close test,host_unit_tests.c}` | owner feedback 2026-12-25: got save-these-bufs-before-closing prompt on C-x k after previously cancelling exit where buf modified; host_prompt_open doesn't clear host_quit_* state and reset only on clear event=cancel; cancelled quit must fully isolate/clear quit kind/message/list/restart while close-buffer on clean closes direct and one dirty active buf shows only single close-buffer prompt (no multi-buffer quit list); cover Escape/c/C/cancel-pointer/C-x k while prompt active, y/n/cancel, multi-modified isolation, restart/quit-busy; merged 087/100/097/080/119/148/159 baselines; named split with 138/131/133/141; logic slices disjoint | done 2026-12-25: merged `8fe5790` (see card) |
| 147 | `A-g e` (`goto trich`) opens tmp/wrong Dir when active cwd differs from workspace root | p1 | host goto trich/open-dir resolution under 106 per-buffer cwd / tests+docs | `host-wayland/{host_commands.c,wayland-host.c,host_internal.h,README.md,TEST-COVERAGE.md,tests/099-globalkeys.sh,test-keys.sh,tests/162-profile-go-cwd.sh,new focused goto-trich cwd test}`; `logic-go/{current_dir.go,dir.go,current_dir_test.go,dir_*test.go,PROTOCOL.md doc-only}` | owner feedback 2026-12-25: A-g e opens tmp buf as though A-g t; host_goto_open_dir computes relative path from host_file_root (target trich==root -> sends path ".") while logic 106 resolves relative open-dir against active buffer cwd (~/tmp), opening tmp Dir; send absolute target or active-cwd-aware relative path under 106, audit sibling goto/open-dir helpers; keep A-g h/d/l and 162 profile-go; coordinate shared helper with 140; merged 106/116/099/162/124/127 baselines; named split with 140 on host_profile_relative_from_work/current_dir.go; logic 098/113/130/132/135/142/143 production-disjoint | done 2026-12-25: merged `627b052` (see card) |
| 148 | Bred Assist spacing and header background colors | p1 | host Assist renderer layout/geometry/theme colors / PPM+pointer/scroll tests | `host-wayland/{host_assist.c,host_internal.h,host_render.c,host_input.c if sidebar hits,README.md,TEST-COVERAGE.md,tests/120-assist-extras.sh,tests/140-assist-vc.sh,tests/116-assist-sidebar.sh if exists,test-headless.sh,new focused Assist spacing/bg test,host_unit_tests.c}`; `syntax/palette/*` only if mapping metadata needed | owner feedback 2026-12-25: missing Bred Assist nice spacing and bg colors on headers; Bred ext/assist/assist.css outer 0.5rem padding, section headers margin-top 0.5rem + background var(--clr-fill), padded 0.25rem rows, border-bottom 1px fill, bottom spacer 2rem, code grid gap; host_assist_draw draws flat rows with no gaps/padding/header fills; match spacing/header fill across sections/palettes/scale/narrow/split, preserve row/footer/pointer/scroll geometry, logs/PPM tests; merged 124/027/116/120/140/127/121/125 baselines; named host_render split vs 129/128; logic 098/113/130/132/135/140/142/143 production-disjoint | done 2026-12-25: merged `59b0216` (see card) |
| 149 | First-line mode detection (shebang + Emacs modeline) like Bred | p1 | host content-based mode/syntax fallback + modeline/icon/syntax / tests+docs | `host-wayland/{host_render.c,host_internal.h,host_special_views.c,host_assist.c,host_prompts.c? status,wayland-host.c? script,README.md,TEST-COVERAGE.md,tests/076-m7-syntax.sh,tests/091-core-editor.sh,tests/093-gutter.sh,095-buffers-modehelp.sh,test-headless.sh,new focused first-line-mode test}`; `logic-go`/`syntax` only if windowed/core metadata or bridge needed | owner feedback 2026-12-25: missing mode detection based on first line like Bred (`#!/bin/sh`, `#!/bin/bash`, `#!/usr/bin/env bash`, `#!/usr/bin/make`, `#!/usr/bin/env python`, `^#!.*\b(node|gjs)`, Emacs `-*- mode: ... -*-`, fallback only when filename mode unknown/text; Bred wode-view modeFromFirstLine); host currently filename-only syntax_detect_language/host_mode_from_syntax; propagate detected mode to modeline/icon/syntax/Buffers/Assist/restore/revert; coordinate 129 modeline; merged 124/064/070/106/116/127 baselines; logic 098/130/132/135 production-disjoint | done 2026-12-25: merged `c0701a0` (see card) |
| 150 | Commands still opening new tabs: shell-run/compile/scib replace current pane + reuse output buffer (`SC:`) | p1 | logic-go shell-run placement/reuse + host output tests / pane/tab tests | `logic-go/{shell.go,runline.go,view_ops.go,views.go,restore.go,PROTOCOL.md,runline_test.go,shell_test.go,shell-check.mjs,tab/add tests}`; `host-wayland/{host_commands.c,host_prompts.c,host_runline,README.md,TEST-COVERAGE.md,test-runline.sh,tests/128-shell-runline.sh,tests/139-prompt-editors.sh,new focused test}` | owner feedback 2026-12-25: some things still open new tabs like Run This Line; compile too; logic handleShellRun always new view+appendViewAsTab; Bred shellOrSpawn1 reuses SC:<cmd> buffer and Pane.setBuf replaces current pane (no new tab), running same cmd rejects, rerun in place; implement pane replace/reuse for runline/compile/scib/run-code/region, audit other appendViewAsTab paths; overlaps 156/157 tab removal; coordinate 130/132/154/155; merged 064/070/106/111/120/121/127 baselines | done 2026-12-25: merged `6f8facf` (see card) |
| 151 | Bred Spell Check Word At Point (`A-$`) / prompt / click parity | p1 | host spell commands/word extraction/status + offline dictionary/suggestion backend / tests+docs | `host-wayland/{host_commands.c,host_input.c,host_prompts.c,host_render.c,host_special_views.c,host_internal.h,README.md,TEST-COVERAGE.md,new focused spell test,tests/099-globalkeys.sh,test-keys.sh,101-messages.sh,test-headless.sh}`; offline dictionary assets; additive `logic-go/{spell.go,service.go,PROTOCOL.md,*_test.go}` only if service op chosen | owner feedback 2026-12-25: missing Bred's Spell Check Word At Point; Bred ext/spell `A-$` spell check word at point, prompt `spell check word`, context click, offline SymSpell frequency dictionary+bigram suggestions `OK` vs yell top+(OR up to 4)/`??`/loading; Trich has no spell code/assets; add offline dictionary/suggestion parity (host-local assets preferred or additive service op named split vs 130/132/135), exact wordAt semantics, status/log/PPM/redaction; merged 124/064/070/099/101 baselines | in flight: agent/trich-todo-151-spell-check WIP cb6b0d4 (see card) | done 2026-12-25: merged `761dfd8` (see card) |
| 152 | Shell/compile (`scib`/compile) busy/done footer line with icon + modeline busy/exit indicator | p1 | host output view footer/modeline renderer + status/geometry/PPM tests | `host-wayland/{host_render.c,host_internal.h,host_commands.c,host_input.c,host_prompts.c,service-client.c if fields,README.md,TEST-COVERAGE.md,test-runline.sh,tests/128-shell-runline.sh,tests/139-prompt-editors.sh,test-shell-compile.sh,new focused output-footer test,affected output/PPM tests}`; `logic-go/shell.go`/PROTOCOL only if snapshot publish/error fields missing | owner feedback 2026-12-25: missing busy/done indicator line with icon at bottom of scib/compile bufs + busy/exit indicator in their modeline; Bred shell-exit-w bottom line: `🌊 BUSY` + --clr-busy bg while running, `✅ 0`, `❌ code`, `☠️ ERR msg` + right-aligned front-truncated cwd; modeline `.ml-busy` `busy`/`exit 0`/`exit code`/`exit err`; Trich renders output lines only, generic modeline; implement footer/modeline live transitions/scrolling/content row geometry/palette mapping; coordinate 129/130/132/133/150/153/156; merged 124/127/064/070 baselines | in flight: agent/trich-todo-152-output-footer WIP b587529 (see card) | done 2026-12-25: merged `c1fb33b` (see card) |
| 153 | Pointer cursor stuck as hand/pointer over links (missing reset to arrow/default) | p1 | host cursor desired-kind/reapply + link/action hit reset across surfaces / tests+docs | `host-wayland/{host_input.c,host_platform.c,host_internal.h,host_render.c,host_markdown.c,host_special_views.c,host_assist.c,host_vc.c,host_prompts.c,README.md,TEST-COVERAGE.md,tests/094-cursor.sh,tests/104-about-describe-command.sh,tests/115-overlay-clicks.sh,tests/138-vc.sh,tests/140-assist-vc.sh,tests/161-per-pane-modelines.sh,new focused test,host_unit_tests.c}` | owner feedback 2026-12-25: mouse pointer often stuck as hand over links instead of arrow, maybe missing reset; host_cursor_update only enter/motion/scale, early return same kind, apply failures silent; link hit predicates/stale hover/render caches; fix recompute/apply on state/layout/scroll/click/overlay/focus/theme/resize changes, default fallback, pointer leave/reenter, audit all link surfaces; preserve 094 theme/scale + pointer precedence; coordinate 129/133 etc; production host-only | in flight: agent/trich-todo-153-cursor-reset WIP 6aea7e2 (see card) | done 2026-12-25: merged `b582ecb` (see card) |
| 154 | Logic-go shell/compile outputs as editable buffers (service slice) | p1 | logic-go output view editable text/point/mark/selection/apply/undo/stream/rerun/PROTOCOL/tests | `logic-go/{shell.go,core.go,editops.go,view_ops.go,views.go,service.go,restore.go,PROTOCOL.md,README.md,shell_test.go,shell-check.mjs,runline_test.go,editops_test.go,*_test.go}` | owner feedback 2026-12-25: compile/scib bufs should be regular ed bufs to move around/select text; Bred Shell/Compile inherit Ed; logic viewKindOutput read-only shellViewState lines rejects apply/key/point/selection read_only_view; add editable output buffer state/fields point/mark/selection/apply/key/undo/redo/stream append preserve/rerun clear/restore non-persistence/read-only role rules/no file save; pair host 155; coordinate 150/152/130/132/141/156; merged 102/111/064/070/106 baselines | done 2026-12-25: merged `af4c730` (see card) |
| 155 | Host shell/compile output views behave as regular editable buffers | p1 | host editable surface render/input/selection/clipboard/pointer for output views / tests+docs | `host-wayland/{host_input.c,host_commands.c,host_render.c,host_prompts.c,host_special_views.c,host_internal.h,README.md,TEST-COVERAGE.md,test-runline.sh,tests/128-shell-runline.sh,tests/139-prompt-editors.sh,new focused output-editable test,affected tests,host_unit_tests.c}` | **Hard deps:** **154** merged `af4c730` output editable buffer contract baseline preserved; no unmet deps. **Hard file conflicts:** none live; **157** (in flight WIP `9f689f8`) shares `host-wayland/{host_input.c,host_render.c,host_commands.c}` and tests/README — split: 155 owns output-view editable render/input/pointer/selection/clipboard paths; 157 owns tab-bar/tab commands/keys/geometry removal; coordinate named function/test-hunk ownership or serialize. Merged **107** (`0221e7e`) isearch exit is preserve-only baseline (avoid its `host_input.c` isearch prompt dispatch unless named split). **Split required:** **157** host input/render/commands as above; merged **156** (`419d7ff`) logic no-tabs baseline preserve-only; merged **113** (`bb5e1c0`) runner baseline preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **157** only with named host_input/host_render/host_commands/test splits; **162/164** only with named host splits; merged **163** (`d8b2e4c`) and **166** (`0ae213e`) baselines preserve-only; merged **107/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction, 124 palette baseline, 127/129 pending modeline geometry, 150/152/153/154 merged baselines, 106 cwd, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `b857e45` (see card) |
| 156 | Remove window/area tabs entirely (logic-go service slice: single area root + buffer ring) | p1 | logic-go layout/restore/operations no-tabs model + protocol/tests | `logic-go/{views.go,view_ops.go,service.go,restore.go,shell.go,dir.go,processes.go,markdown.go,*_test.go,tab_close_test.go,add_tab_test.go,buffer_ring_test.go,restore_test.go,PROTOCOL.md,README.md}` | **Hard deps:** none alone (pair with host **157**; both required for owner-visible no-tabs). **Hard file conflicts:** none live logic; **157** host companion consumes layout/op contract (coordinate contract; host remains tolerant of legacy tab fields until 156 lands). **Split required:** **157** companion consumer; **155** host production disjoint; merged **107** (`0221e7e`) core/editkeys baseline preserve-only (156 owns layout/tab/view/restore/shell/dir/processes/markdown paths); merged **113** (`bb5e1c0`) runner baseline preserve-only. **Doc-only coordination:** PROTOCOL/README/test.sh/TEST-COVERAGE/test numbering/check-docs merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), **155** (host production disjoint), host **157** as paired consumer; merged **107** baseline preserve-only. **Canonical contract decision required:** preserve canonical `.state`/`.frame`/`.trace`/PROTOCOL compatibility as far as possible: keep one implicit single area tab/layout record internally if needed for canonical `.state`/`.frame` schemas/tests/restore roundtrip (never user-visible/tabbed), OR update canonical contract documents/fixtures with lead/owner approval; document explicit decision. Preserve C host + Go logic service split, 075 path-attempt policy, role/capability checks, redaction, split panes/frames (`pane split/close/max/resize/history`), buffer ring/MRU/focus/bury/switch, close-buffer, restore validation/salvage, output/shell bounds, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `419d7ff` (see card) |
| 157 | Remove window/area tabs entirely (host slice: no tab bar, tab commands/keys or tab geometry) | p1 | host tabbar renderer/geometry/hit/commands/keys/status removal / tests+docs | `host-wayland/{host_render.c,host_input.c,host_commands.c,host_internal.h,host_prompts.c,host_special_views.c,host_assist.c,README.md,TEST-COVERAGE.md,tests/050/060/073/074/080/081/106/121/159/161,test-headless.sh,test-keys.sh,new focused no-tab test,affected PPM tests}` | **Hard deps:** **156** merged `419d7ff` single implicit area no-tab contract landed — integrate against merged 156 and preserve canonical contract. **Hard file conflicts:** none live; merged **167** (`f797391`) column-indicator overlay/hash/log, **162** (`ee3fc7f`) global key routing, **164** (`72b15eb`) palette/active-line/cursor, **165** (`8c17e40`) modeline fill, **155** (`b857e45`) output editable, **161** (`193dc31`) modeline basename, **168** (`48aebf9`) close-x, **107** (`0221e7e`) isearch, **113/156** are preserve-only baselines — coordinate named host_render/host_input/commands hunks (157 owns tab-bar row/geometry/tab hit/tab commands/keys/status removal + tab hint strings in `host_prompts.c` + no-tab test/geometry/pane-id adaptations) or serialize; no other live cards. **Split required:** none live (all remaining ready/active host cards merged baselines). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live (only active card); merged **155/161/162/163/164/165/166/167/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts (merged 156 single-area), 075 path-attempt policy, roles/capabilities/redaction, split panes/frame divider drag/resize/pane next/split/close/max, MRU ring/Buffers/Switch-to-Buffer/C-x b/C-x C-b/bury, output/status/command registry correctness, 124 palette baseline, 127/129 modeline geometry, 106 cwd, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `88acaa4` (see card) |
| 158 | `A-,`/`A-.` top/bottom of pane missing in Dir buffers | p1 | host Dir pane-edge command/key + visible-row selection / tests+docs | `host-wayland/{host_commands.c,host_input.c,host_special_views.c,host_render.c if helper,host_internal.h,README.md,TEST-COVERAGE.md,tests/107-pane-edges.sh,tests/072-m7-dir-keys.sh,test-keys.sh,new/extended test,affected Dir/PPM tests}`; `logic-go/{dir.go,dir_*test.go,PROTOCOL.md only if additive selection}` | owner feedback 2026-12-25: missing top/bottom of pane in Dir bufs; Bred Dir binds A-,/A-. topLine/lastVisibleLine select first/last visible Dir row without scroll; Trich top/bottom commands only editable/core and Dir rejected; add HOST_SURF_DIR/modes, compute visible Dir row range excluding pinned header (respect 129/130 geometry/filter/sort/windowed/empty/split), send existing dir select/move preserving first_line/scroll, logs/PPM/A-x/profile/script/rawkey, preserve 107 editable/core; coordinate 129/130/142/143/156/157 | done 2026-12-25: merged `5b44ace` (see card) |
| 159 | `C-u` universal-argument prefix behavior for open file (path/URL at point) | p1 | host universal argument prefix + open-file at-point detection/prompt / tests+docs | `host-wayland/{host_input.c,host_commands.c,host_prompts.c,host_internal.h,README.md,TEST-COVERAGE.md,test-keys.sh,tests/086-open-prompts.sh,tests/099-globalkeys.sh,tests/130-pending-status.sh,new focused C-u open-file test,affected prompt/PPM tests}` | owner feedback 2026-12-25: missing C-u prefix behavior Bred had for open file; Trich C-u only VC equal and C-u C-x C-f swallowed; Bred C-u universal argument (`u=4` single C-u) openFile atPoint Prompt.file atPoint uses U.urlAt(line,col) on token under cursor (`~/`->file://home, `/`->file:///, URL parse; protocol file -> pathname placeholder), ANSI strip requests/text; implement C-u pending universal-arg preserving VC equal/prompt C-u, at-point extract file path/URL with safe conversion/prompt placeholder/prefill/Enter opens exact path, suggestions/recents/106 cwd/redaction, non-editable safe, PPM/tests; coordinate 130/138/139/145/146/147 traces | done 2026-12-25: merged `1596191` (see card) |
| 160 | Bred-style right-click context menu (pane-targeted overlay, mode items, parent/bury, Cut/Copy/Paste, Spell Check Word, Run This Line/Code in Shell/Other Pane, Annotate, Hex if available, devtools omission, tests+docs) | p1 | host pointer/context menu overlay + action dispatch + commands/key capture / tests+docs | `host-wayland/{host_input.c,host_render.c,host_internal.h,host_commands.c,host_prompts.c,host_special_views.c if targets,host_assist.c,host_markdown.c,host_vc.c if Annotate,host_platform.c,wayland-host.c,README.md,TEST-COVERAGE.md,tests/*.sh,test-headless.sh,test-keys.sh,new focused context-menu test,host_unit_tests.c}`; logic only if additive query op required; no option-schema/theme/benchmark changes | owner feedback 2026-12-25: missing breds right click menu; Bred `js/win.mjs:27-175`/`js/bred.mjs:640-659` context menu with pane-targeted items, parent/bury, Cut/Copy/Paste, Spell Check Word (151), Run This Line/Code Shell/Other Pane (150), Annotate for git-tracked file, Hex if available, devtools Inspect/Dom documented omitted; split named context menu popup/draw/hit/action dispatch/right-button event vs 151/150/153/133/138/157; parallel-safe with 113 and named host splits | done 2026-12-25: merged `eff5601` (see card) |
| 161 | Editable modeline left label shows only the file name (right dir link stays) | p1 | host modeline label formatting / editable file-backed buffer display | `host-wayland/{host_render.c (host_modeline_label + modeline label selection in service/core render and modeline logs),host_internal.h if helper,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,new focused modeline-label test,affected PPM tests,host_unit_tests.c}`; no logic-go service changes required (service keeps full buffer path); no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **155** (active host editable output), **157** (in flight WIP `1577057`), **164** (palette/active-line/cursor), **165** (modeline bottom border), **167** (column indicator), **168** (close-x icon) — **Split required (named functions):** 161 owns `host_modeline_label` (and any basename helper) and the pane/core modeline label call sites/log label derivation (~11460/11699/14075); 165 owns `host_draw_modeline_row` fill/border; 168 owns `host_draw_modeline_close_icon` + close slot draw; 167 owns new column overlay draw/call; 164 owns palette/active-line/cursor draw; 155 owns output-view editable render/input; 157 owns tab-bar removal/geometry. Coordinate named function/test-hunk ownership or serialize; merged **129** modeline/close-x/Dir-header baseline preserve-only; Merged **107** (`0221e7e`) host_input/core isearch-exit baseline preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **162** (host_input/commands global routing), merged **163** (`d8b2e4c`) Assist-persist and **166** (`0ae213e`) tilde-path baselines preserve-only, merged **113** (`bb5e1c0`) runner baseline preserve-only, merged **156** (`419d7ff`) logic no-tabs baseline preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction (no raw path/token leaks beyond existing safe modeline logs), 124 palette baseline, 127/129 merged modeline contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `193dc31` (see card) |
| 162 | Global keys (e.g. `C-x C-c`) work in every buffer and special view (About etc.) | p1 | host global key routing / overlays, host-special and utility views / quit command | `host-wayland/{host_input.c,host_commands.c,host_special_views.c if local key handlers need hook,host_utility_views.c if describe/ascii local key handlers,host_internal.h,README.md,TEST-COVERAGE.md,tests/080-m8-feedback-close.sh,tests/104-about-describe-command.sh,tests/119-safe-quit.sh,test-keys.sh,new focused global-keys test,affected tests}`; no logic-go production changes (service commands already exist); no launcher/option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; **157** (in flight WIP `155c4f9`) shares `host_input.c`/`host_commands.c` (tab removal/keys); **164** (in flight WIP `bfb46ae`) shares `host_input.c` core-local active-line/cursor draw; **165** (in flight WIP `e39a5d8`) shares `host_render.c` modeline row; **167** (ready) shares `host_internal.h` if helper only — **Split required:** 162 owns global key routing/dispatch order (`host_global_key_apply`/pending-prefix/combined-seq/quit/keymap before local handlers, special/utility hooks); 157 owns tab commands/keys/geometry removal; 164 owns active-line/cursor draw; 165 owns modeline fill; 167 owns column overlay; coordinate named function/hunk ownership or serialize. Merged **155** (`b857e45`) output editable, **161** (`193dc31`) modeline basename, **168** (`48aebf9`) close-x, **107** (`0221e7e`) isearch exit are preserve-only baselines (162 avoids 107 isearch prompt-local map except named split). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **167** (host_input/commands vs host_render; named host_internal split if helper overlaps); merged **155/161/163/166/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `ee3fc7f` (see card) |
| 163 | Assist sidebar visibility/width restored across launcher restart | p1 | launcher window-state persistence / profile store / host Assist state bridge | `logic-go/{profile_store.go,profile_store_test.go,internal/launcher/profile_state.go,internal/launcher/service.go,internal/launcher/commands.go if bridge seeding,internal/launcher/launcher_test.go,internal/launcher/global_init_test.go,README.md}`; `host-wayland/{host_assist.c only if bridge load compatibility,host_internal.h if needed,README.md,tests/116-assist-sidebar.sh,tests/083-m8-window-state.sh,new focused launcher persistence test}`; optional `bin/README.md`; no option-schema/theme/benchmark changes; no canonical `.state`/`.frame`/`.trace` changes. | **Hard deps:** none. **Hard file conflicts:** none live; **166** (tilde paths) also edits `logic-go/{current_dir.go,current_dir_test.go,...}` — different Go files, production-disjoint (only docs/test-numbering coordination); merged **156** (`419d7ff`) no-tabs logic baseline preserve-only; **161/162/164/165/167/168** host render/input/prompts/commands production-disjoint (163 owns `host_assist.c` bridge load only if needed + launcher/profile store); **155/157** host input/render/commands production-disjoint; merged **107** baseline preserve-only; merged **113** (`bb5e1c0`) runner baseline preserve-only. **Split required:** if 163 touches `host-wayland/host_assist.c`, it owns only state load/validate bridge keys, not summary/draw/scroll functions; coordinate with any future Assist card. **Doc-only coordination:** README/window-state schema docs/test numbering; lead integrates docs. **Parallel-safe with:** **161**, **162**, **164**, **165**, **166**, **167**, **168** (production files disjoint); merged **113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, 0600/symlink/owner/size safe window-state bridge checks, security/redaction (no raw env/secret values in state/logs), 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `d8b2e4c` (see card) |
| 164 | Active-line underline and cursor use the same orange as the current-line gutter number | p1 | shared palette UI colors / host editable active-line underline + cursor draw / theme tests+docs | `syntax/palette/{palette_data.h,palette_ui.json,check_palette.py}`, `syntax/{host_bridge_check.sh,acceptance_check.sh if metadata/check updates,README.md}`, `host-wayland/{host_render.c (service editable active-line underline + cursor fill only),host_input.c (core/local active-line/cursor draw only),host_internal.h (host_active_line_color/helper comments if needed),README.md}`, `host-wayland/{tests/075-m7-theme.sh,tests/155-color-themes.sh,tests/177-active-line-color.sh,test-editops.sh,new focused active-line/cursor color test,host_unit_tests.c}`; no logic-go service/PROTOCOL/option-schema/theme-engine/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **157** (in flight WIP `155c4f9`), **165** (in flight WIP `e39a5d8`), **167** (ready); `host_input.c` shared with **157**, **162** (in flight WIP `710949f`); merged **155** (`b857e45`) output editable and **161** (`193dc31`) modeline basename baselines preserve-only — **Split required:** 164 owns palette `cursor`/`active_line`/`active_line_dim` + `host_active_line_color` + service active-line underline/cursor fill block + core-local active-line/cursor draw + palette checks/PPMs; 157 owns tab removal/geometry; 162 owns global routing; 165 owns `host_draw_modeline_row`; 167 owns column overlay; coordinate named splits or serialize. Merged **168** (`48aebf9`) close-x, **128/124/129/113/156** baselines preserve-only. **Doc-only coordination:** README palette table/M7-T12 docs/test-numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live strictly disjoint (164 palette files disjoint from active 157/162/165/167 but shares host_render/host_input via named splits); merged **155/161/163/166/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `72b15eb` (see card) |
| 165 | Remove modeline bottom border; use fill color like Bred | p1 | host modeline row drawing / fill vs border / PPM+geometry tests | `host-wayland/{host_render.c (host_draw_modeline_row and any Dir-header modeline border fill),host_internal.h if helper,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,tests/187-output-footer-modeline.sh,tests/129-modeline*.sh if present,new focused modeline-fill test,affected PPM tests,host_unit_tests.c}`; no logic-go service changes; no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **157** (in flight WIP `155c4f9`), **164** (in flight WIP `bfb46ae`), **167** (ready) — **Split required:** 165 owns `host_draw_modeline_row` row fill/bottom-border drawing (Dir header top-line border only if same line); 157 owns tab removal/geometry; 164 owns palette/active-line/cursor; 167 owns column overlay; coordinate named function/test-hunk ownership or serialize. Merged **155** (`b857e45`) output editable, **161** (`193dc31`) modeline label, **168** (`48aebf9`) close-x, **162** (in flight WIP `710949f`; host_input/commands) is production-disjoint, **129/127/152/113/156/107** baselines preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live strictly disjoint (157 shares host_render/commands, 162 host_input/commands but 157 active; merged baselines preserve-only). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline geometry/hit contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `8c17e40` (see card) |
| 166 | `~` paths in Open File / Open Dir resolve as absolute HOME paths, not relative to current dir | p1 | host open-file/open-dir prompt path normalization + logic path-attempt resolution | `host-wayland/{host_prompts.c (host_file_path_normalize/host_file_split_input/open-file/open-dir submit/suggestions),README.md,TEST-COVERAGE.md,tests/086-open-prompts.sh,tests/111-open-prompts*.sh if present,new focused tilde-path test}`; `logic-go/{current_dir.go,current_dir_test.go,dir.go only if open-dir path attempt needs it,service.go/view_ops.go only if open-file path needs named split,PROTOCOL.md,README.md,*_test.go,open_file*_test.go if present}`; no container/option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **156** (`419d7ff`) no-tabs logic baseline preserve-only (166 owns leading-`~` expansion/path-attempt resolution in `host_prompts.c` + `logic-go/current_dir.go` and minimal open-file/open-dir call-site use of `requestPathAttempt`; avoid rewriting 156 layout/tabs/restore/open placement). merged **107** (`0221e7e`) logic core/editkeys baseline preserve-only; **163** root `profile_store.go`/launcher production-disjoint (different Go files); **161/162/164/165/167/168** host render/input/commands production-disjoint; **155** host input/commands/render production-disjoint; **157** (in flight WIP `1577057`) shares `host_prompts.c` only for tab-hint docs/strings — named split: 157 owns tab hints, 166 owns path normalization; merged **113** (`bb5e1c0`) runner baseline preserve-only. **Doc-only coordination:** README/PROTOCOL/test-numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **161**, **162**, **163**, **164**, **165**, **167**, **168** (production files disjoint); **157** only with named host_prompts split (157 tab hints vs 166 path normalization); merged **113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy (absolute attempts still go through OS permission/mount checks; `~user` and drive/scheme escapes still rejected), D25 container mounts, role/capability checks, security/redaction (no raw HOME/secret values in logs), 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `0ae213e` (see card) |
| 167 | Column indicator overlay box top-right of editable panes (Bred `C<col>`) | p1 | host editable renderer / cursor column overlay / geometry+hash+tests+docs | `host-wayland/{host_render.c (new column indicator geometry/draw near pane content/cursor overlay; no modeline border/close/label ownership),host_internal.h,README.md,TEST-COVERAGE.md,new focused column-indicator test,tests/161-per-pane-modelines.sh if overlap,affected PPM tests,host_unit_tests.c}`; no logic-go service changes (column derived from existing point/display-column helpers); no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **157** (in flight WIP `3bc6c48`) — **Split required:** 167 owns new column-indicator geometry/measure/draw/log/hash helper and its render call after pane content/cursor draw (overlay only, non-interactive); 157 owns tab-bar removal/geometry/no-tab test adaptations; coordinate named function/test-hunk ownership or serialize. Merged **155** (`b857e45`) output editable, **161** (`193dc31`) modeline basename, **162** (`ee3fc7f`) global keys, **164** (`72b15eb`) palette/active-line/cursor, **165** (`8c17e40`) modeline fill, **168** (`48aebf9`) close-x, **163/166/156/113/107/129** baselines preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** none live strictly disjoint (157 shares host_render via named split); merged **155/161/162/163/164/165/166/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline/content geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `f797391` (see card) |
| 168 | Per-buffer close x icon matches the window close x icon | p1 | host close-x glyph sharing / modeline + Dir header close slots vs window control icon / tests+docs | `host-wayland/{host_render.c (host_draw_modeline_close_icon + close-slot callers only),host_platform.c (draw_window_controls close icon shared helper),host_internal.h,README.md,TEST-COVERAGE.md,tests/161-per-pane-modelines.sh,tests/129-modeline*.sh if present,new focused icon test,affected PPM tests,host_unit_tests.c}`; no logic-go service changes; no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; `host_render.c` shared with **155** (active output editable), **157** (in flight WIP `1577057`), **161** (modeline label), **164** (active-line/cursor color), **165** (modeline border), **167** (column indicator) — **Split required (named functions):** 168 owns `host_draw_modeline_close_icon` / shared close-x glyph helper + close-slot icon draw in modeline and Dir header; 161 owns `host_modeline_label`; 165 owns `host_draw_modeline_row` fill/border; 167 owns column overlay; 164 owns palette/active-line/cursor; 155 owns output-view editable render; 157 owns tab-bar removal/geometry. merged **163** (`d8b2e4c`) launcher/host_assist and **166** (`0ae213e`) host_prompts/current_dir baselines preserve-only; **162** (host_input/commands) production-disjoint; merged **113/156** baselines preserve-only. Coordinate named function/test-hunk ownership or serialize with host_render cards. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **162** (production disjoint); merged **163/166/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline/close/hit geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `48aebf9` (see card) |
| 169 | Column indicator is 0-based: flush left shows `C0` like Bred | p1 | host column indicator overlay / display-column indexing / unit+PPM tests+docs | `host-wayland/{host_render.c (host_column_indicator_geom + service/local geometry callers + column-indicator log only),host_internal.h (HostColumnIndicatorGeom comment if needed),README.md,TEST-COVERAGE.md,host_unit_tests.c,tests/198-column-indicator.sh,affected PPM probes (075/197/198) }`; no logic-go service/PROTOCOL changes; no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **167** (`f797391`) column indicator `host_column_indicator_*` is the direct baseline to modify. **Split required:** **170** (in flight/pre-created branch `agent/trich-todo-170-modeline-dir-links`, base `922271a`) shares `host_render.c`/`host_internal.h` modeline dir geometry/draw/hit; **171** (in flight WIP `2d4d49e`) owns `host_platform.c`/`wayland-host.c` startup present flow (avoid host_render column functions); 169 owns only `host_column_indicator_geom`/`host_column_indicator_service_pane_geom`/`host_column_indicator_local_geom`/column-indicator log + unit/198/075/197 assertions; 170 owns modeline dir segments/hit; 171 owns startup present correctness; 172 merged baseline `49c7234` preserve-only; coordinate named function/test-hunk ownership or serialize. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **171** if 171 stays in host_platform/wayland-host and avoids host_render column functions; **170** only with named host_render/host_internal split; merged **155/156/157/161-168/172** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `2f79efc` (see card) |
| 170 | Editable modeline dir link: each path element is clickable and opens that directory (Bred parity) | p1 | host editable/core modeline dir link / per-segment draw+hit+cursor+click / open-dir navigation / tests+docs | `host-wayland/{host_render.c (modeline right dir geometry/draw + new per-segment text/hit helpers, host_pane_modeline_geom/host_core_modeline_geom/host_draw_modeline_row/host_modeline_dir_text only),host_input.c (pointer click/hover/cursor dispatch around modeline close/pane hit paths only),host_internal.h (HostModelineGeom dir segment geometry/hit fields + helper declarations),README.md,TEST-COVERAGE.md,tests/191-modeline-basename.sh,tests/161-per-pane-modelines.sh,tests/172-goto-trich-cwd.sh if shared open-dir assertions,new focused modeline-dir-link test,affected PPM tests,host_unit_tests.c}`; no logic-go production changes required (reuse existing open-dir/requestPathAttempt absolute path; optional docs only); no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **129/161/127** modeline geometry/dir-link/basename baseline and **147/106/166** open-dir/cwd/tilde path baselines preserve-only. **Split required:** **169** (in flight WIP `7edba53`) shares `host_render.c`/`host_internal.h` (`host_column_indicator_*` only); **171** (in flight WIP `2d4d49e`) owns `host_platform.c`/`wayland-host.c` startup present flow (avoid host_render modeline functions); 170 owns modeline dir segment geometry/draw/hit/cursor/click + modeline open-dir action; coordinate named function/test-hunk ownership or serialize. **172** merged (`49c7234`) close-x color baseline preserve-only. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **171** if 171 stays in host_platform/wayland-host and avoids host_render/host_input; **169** only with named host_render/host_internal split; merged **155/156/157/161-169/172** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction (home-shortened display, safe path logs), 124 palette baseline, 127/129/161 modeline geometry/label contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `7928111` (see card) |
| 171 | Initial window presentation can look hung/blank until switching GNOME workspaces | p1 | Wayland host startup / first-frame commit-flush-configure/frame-callback presentation / GNOME workspace expose reliability | `host-wayland/{host_platform.c (window create/xdg configure ack/first present/damage/flush/frame callbacks/pending resize/first map),wayland-host.c (startup ordering around init_display/wait_configure/buffer_alloc/host_pump_service/first present/event loop),host_internal.h (startup/frame flags if needed),README.md,TEST-COVERAGE.md,new deterministic startup integration/stress test/script if feasible,affected startup/frame tests}`; `host_render.c` only if first-frame redraw/render scheduling requires named hunk (avoid other cards' functions); no logic-go service/PROTOCOL/option-schema/benchmark changes; no benchmark/latency optimization work. | **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **169** (`2f79efc`) column zero-based `host_column_indicator_*`, **170** (`7928111`) modeline dir segment render/hit/click, **172** (`49c7234`) close-x color baselines preserve-only. **Split required:** 171 owns `host_platform.c` startup/xdg configure/first-frame present/damage/flush/frame-callback code and `wayland-host.c` startup ordering (plus minimal host_render redraw hook if needed, avoiding column/modeline functions); merged 169/170/172 are preserve-only baselines; no other live cards. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/startup docs; lead integrates docs. **Parallel-safe with:** none live (only active card); merged **155/156/157/161-170/172** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, roles/capabilities/redaction, 124 palette baseline, 127/129 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-26: merged `03a9943` (see card) |
| 172 | Close x icons use regular text color (not red error color), like Bred | p1 | host close-x glyph color / window control + modeline + Dir header close icons / palette semantics / tests+docs | `host-wayland/{host_render.c (close-x icon color at host_draw_modeline_row modeline close ~3724 and host_draw_dir_header close ~10272 + optional color helper only),host_platform.c (draw_window_controls window close i==3 color ~254 only),host_internal.h (helper decl/comment if added),README.md,TEST-COVERAGE.md,tests/195-close-x-icon-match.sh,tests/161-per-pane-modelines.sh if close-color assertions,new focused/close color PPM checks,host_unit_tests.c}`; no logic-go service/PROTOCOL/palette-data changes unless documenting existing color tokens; no option-schema/theme/benchmark changes. | **Hard deps:** none. **Hard file conflicts:** none active (no workers in flight); merged **168** (`48aebf9`) shared `host_draw_close_x_glyph()` geometry and **129** close-slot/modeline baseline are the direct base to change. **Split required:** if launched alongside **169** (column zero-based), **170** (modeline dir clickable), or **171** (initial window presentation), 172 owns close-x color tokens/callers only (modeline close draw, Dir header close draw, window close control color, optional `host_close_x_color` helper + close-color assertions); 169 owns column indicator; 170 owns modeline dir segment geometry/click; 171 owns startup present flow in host_platform (named split vs draw_window_controls); coordinate named function/test-hunk ownership or serialize. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **170** if shared host_render callers stay in distinct functions/hunks (named split); **169** named host_render split; **171** only if host_platform changes are distinct functions (named split); strictly disjoint with none among 169-171 if sharing host_render/host_platform; merged 155/156/157/161-168 baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129/161 modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | done 2026-12-25: merged `49c7234` (see card) |
| 173 | Native `Test Buf`: Trich equivalent of Bred's Test Buffer (rich UI/widget rendering test buffer) | p1 | host rich rendering-test builtin buffer + service builtin registration + interactions/geometry/tests/docs | `logic-go/{views.go (builtinSurfaceTestBuf constant/spec/order only),view_ops.go (builtin open/select/focus docs+validation list only),PROTOCOL.md,README.md,*builtin*_test.go}`; `host-wayland/{host_internal.h (new HostSpecialViewKind/state),host_special_views.c (Test Buf open/close/bury/key/scroll/click/state/draw callbacks; keep existing About/Options/Describe/Man/VC/Docker/Samples/Messages functions untouched),host_render.c (new Test Buf rich-section draw/hit/icon/color-swatch helpers + call from special-view/pane render only; avoid existing modeline/column/close/dir-link functions),host_input.c (pointer/click/drag/resize/cursor routing for Test Buf widgets only; avoid global key/isearch dispatch),host_commands.c (new `test buf` command entry + builtin surface command hooks/help metadata),host_prompts.c if command completion/help docs need entry,README.md,TEST-COVERAGE.md,new focused tests/201-test-buf.sh,host_unit_tests.c}`; no option-schema/theme-palette-data changes; no benchmark/latency optimization; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | **Hard deps:** none. **Hard file conflicts:** none active (no workers in flight); all previous cards done baselines. **Split required (exact per-file ownership if lead splits/launches alongside new host cards):** *service slice* — `logic-go/views.go` builtin surface enum/spec/order + `logic-go/view_ops.go` builtin open/select/focus validation/docs + PROTOCOL/README/Go tests; *host-render slice* — `host-wayland/host_special_views.c` Test Buf kind/state/key/scroll/click/activate callbacks, `host_render.c` new `host_test_buf_*` geometry/draw/hit/icon/swatch helpers only, `host_internal.h` new Test Buf structs; *host-input/command slice* — `host_commands.c` `test buf` command registry/entry, `host_input.c` Test Buf pointer/click/drag/cursor routing only. Same-file hunks are disjoint from existing About/Options/Docker/modeline/column/close functions; coordinate named function/test-hunk ownership with any future cards. **Doc-only coordination:** README/PROTOCOL/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** any future card whose production files avoid the listed Test Buf functions/sections; current queue has no other live/ready cards. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129/157/161-172 merged contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits. | queued: ready (owner request 2026-12-26; planner sync #94) |

An **owner feedback batch (098-123, with 116-123 follow-ups)** was added/modified 2026-12-24 against `main`
`782c9d443`: **098** promotes every pane-filling built-in surface (About,
Options, Samples, Man, Buffers, Describe, Messages, VC; `top` as reference) to
persistent first-class buffers so they appear in the buffer list/ring, survive
bury/switch/replace, and follow About's link->Dir->bury->About workflow; **099**
adds `top` keyboard sort chords `s m` (memory) and `s p` (CPU) matching Dir's
`s`-prefix style (broad top polish/options/bench remains 064, blocked on 063);
**100** lays out the y/n inline prompt with yes/no/cancel buttons next to the
message like Electron Bred and shrinks the large message font 30% (2.0x ->
1.4x); **101** fixes Man heading color to Trich's heading/syntax blue
(`--clr-nb0`/syntax2) instead of emphasis cream; **102** removes the artificial
32 editable-buffer cap in the native Go service inherited from the legacy C
slice array (preserving legacy C/canonical v0 baseline behavior); **103**
makes `vc equal`/`C-x v =` diff the whole working tree (and branch merge-base
prefix mode) like Trich instead of only the focused file; **104** removes all
remaining visible key-hint/legend/cheat-sheet text (VC log footer first, then
symbol/prompt/Assist headers) from host UI; **105** adds VC log parity: full
`vc log` (`C-x v L`) vs `vc log one-line` (`C-x v l`), all commits instead of
20, search variants, highlighted log rows, commit open/navigation; **106**
introduces per-buffer current directory (`buf.dir`) so relative commands like
`open file` resolve from the active buffer/pane and Dir's current dir is the
shown listing; **107** makes isearch exit on non-search keys/commands like
Electron Bred (`C-f` ends isearch and runs `forward`, `C-x`/movement/editor
commands exit search keeping the match point, while search-local
typing/Backspace/C-s/C-r/C-w/C-g/Esc/Enter remain); **108** adds a clickable
About Locations link to the global config/global declarative init JSON
(`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`); **109** adds
Linux/Trich middle-click paste from PRIMARY selection into editable
buffers/prompts and publishes focused selection as PRIMARY
(`BTN_MIDDLE` + primary-selection protocol, bounded inserts, safe no-op on
read-only/missing); **110** pins the Assist sidebar VC branch/head info and
Dir path to the bottom of the sidebar pane (always visible, content scrolls
independently) and makes them Trich-style link-colored clickable controls
(VC status/log/branch actions; each Dir path segment opens that directory);
**114** renames the bundled `samples/` files from generic
`sample.<ext>` to language names (e.g. `markdown.md`, `go.go`, `javascript.js`,
`c.c`) matching Trich conventions, updating samples docs/tests; **115** removes
068's new default `A-g s`/`A-g r` symbol bindings so the owner's `A-g`
init namespace is not shadowed, keeping workspace symbols/find references
via A-x/command/script/profile and existing core `A-g d/e/h/l`. Owner
direction 2026-12-24: do not add new default `A-g` bindings in cards/code.
Serialize VC cards 103/104/105, logic-go service/PROTOCOL cards
098/102/106/107/111 with active 069/099/100/102, host README/render/prompts/
special-view/input/clipboard/assist/sample/keymap cards
098/100/101/104/106/108/109/110/114/115; smaller slices 099/100/101/107/108/
109/110/114/115 are ready. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

**Conflict-bookkeeping update (2026-12-24, investigator feedback):** 069
merged (`ccb8c9c89`), 099 merged (`14e3bfa26`), 100 merged (`84662644a`),
101 merged (`f160d4391`), 102 merged (`759f9d19c`). Active workers now are
**111** (restore salvage, logic-go) and **063** (top process detail/safe
actions, host+logic) — while **114** merged (`7d04e110a`) and **115** merged
(`fbf73b617`). **098** is
now the logic-go service slice for persistent built-ins; its host portion is
split to **118** (blocked on 098 contract) so 098 can run alongside host
cards. **116** removes Dir `../` parent rows and adds a Trich-style clickable
path header; **117** adds Trich's current-pane top border highlight; **119**
fixes touchpad scroll deadlock at top/bottom bounds (async `frame_sent` gate
after boundary no-op reply); **120** adds procps-like `top` multi-line
summary/table layout plus `c` full-command toggle (default full command,
bounded/redacted cmdline; 064's layout/cmdline slice superseded). **121** allows closing the last open tab to a 0-tab area so the tab bar hides
and reappears only when a new tab opens; **122** colors the current tab with
`text_emph` vs regular `tab_text` for other tabs and drops `[`/`]` brackets
around the current tab. **123** expands the bundled `markdown.md` sample to showcase the supported
Markdown syntax thoroughly and updates its samples docs/tests142 expected
link/anchor coverage. Broad 070
is unblocked (066-069 merged) but p2/broad — split or wait; old
069/059/036/098/102/099/101 active references in cards/rows are swept to
split/doc-only/satisfied as above.

A **startup blocker card 111** was added 2026-12-24 immediately after 110:
owner `trich` startup fails before ready with
`trich-slice: restore: Invalid restore listing path on view view-68` when an
existing restore file contains a stale absolute listing path; the card makes
restore loading salvage/quarantine bad per-view/per-entry state (repair safe
workspace-relative paths, skip invalid views, repair layout/ring/tabs/focus),
preserve security confinement and valid/unsaved content, surface safe
diagnostics, and keep the daily launch recoverable instead of exiting 2. It is
marked p0; serialize with active 069 and queued 102/106 on logic-go
restore/service/PROTOCOL/test files. Do not copy the owner's runtime restore
file into fixtures/repo.

**Card 063 is now unblocked/ready (owner decision recorded 2026-12-24):**
detail overlay stays read-only with bounded procfs fields and cmdline off;
approved actions are **safe actions only** (copy PID/detail, focus own-instance
existing Code view, open own instance service/host logs), own-instance scope
only with cross-instance rows read-only; actions require a separate
host-window-only action capability and are denied to agents/containers/read-only
and never granted by socket-mode `processes` view access; non-copy actions use
y/n/Cancel confirmation with stale pid+starttime recheck and audit logs with no
PID/comm/cmdline/paths/tokens. Destructive stop/restart/signals/kill/renice/
attach are explicitly deferred/unsupported. The full owner-approved policy is in
`063-process-detail-actions.md`.


A **planner owner-feedback sync (2026-12-24 #32, trich):** main is at
`4b0c00a` (includes old WIP 116/120/121/122/124/106/108/113 etc; no active
non-prunable worktrees). Reconciled live owner cards/rows and added follow-up
requirements: **116** Dir header must show absolute path and, like Bred, each
path element clickable to that dir; **120** `M`/`P` sort by memory/CPU, `1`
hides `%Cpu` lines, `m` toggles the two `MiB` lines, and top scrollbar aligns
with the scrollable table viewport (not full pane edge); **121** last-tab
close keeps that tab's bufs/panes/layout live as the tabless hidden-bar area
(always at least one implicit live tab; bar returns when a new tab opens),
and blank startup hides the tab bar. Added **125** uniform loose display/"div"
buffer standard (`q` bury, `Space` page down, `Backspace` page up including
top) and **126** Code buffer `Enter` opens a new prompt entry, and **127** per-buffer
modelines belong at the top of the pane holding the buffer (not once at the
top of the frame/window). Legacy
0-tab-blank 121 paths remain compatibility; preserve 075 path attempts,
C host + Go service split, canonical contracts, redaction, no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.


**Planner sync (2026-12-24 #33, trich):** main advanced to `386633a` (106
fixture restore/timing stabilization commits `d388ff5`/`65a776b`/`386633a`;
089/090/091 test-tier baseline; plus earlier owner/WIP 116/120/121/122/124/106/
108/113/119). Observed in-flight branches: **112** `agent/trich-todo-112-prep`
has WIP `54cb149` (phase A host tier manifest refresh, not merged; card/row
updated to in-flight so the lead integrates/clears it before another 112
capture); `agent/trich-todo-116-abs-header` and
`agent/trich-todo-126-code-enter-prompt` point at main/our todo base with no
WIP commits yet (avoid duplicate planner edits on those card files). No new
cards needed; keep 098/103/104/105/106/107/108/109/110/113/116/117/118/119/
120/121/122/124/125/126/127 conflict bookkeeping current. Preserve canonical
binaries freshness after merges, 075 path attempts, C host + Go service split,
canonical contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-24 #34, trich):** main unchanged at `e5c5a92`
(canonical binaries fresh); **126** now has in-flight worker WIP `47acde5` on
`agent/trich-todo-126-code-enter-prompt` (align 112 Code pointer test with
startup Dir/current panes) — card/row marked in-flight, avoid duplicate launch.
**112** remains in-flight at WIP `54cb149` on `agent/trich-todo-112-prep`;
**116** branch `agent/trich-todo-116-abs-header` still has no WIP commits yet.
No new cards needed.

**Planner sync (2026-12-24 #35, trich):** main advanced to `6628ebb` — **126**
merged ("todo 126: Code buffer Enter opens Code prompt entry"; host_commands +
README + tests/156-code-enter-prompt.sh + updated 050/061/103/112), marked
done in card/row and branch removed. Current in-flight/unmerged branches:
**116** `agent/trich-todo-116-abs-header` at `0f18f2d` (absolute canonical Dir
header path segments + clickable navigation; ready for lead integration),
**112** `agent/trich-todo-112-prep` at `54cb149` phase A (not merged),
**120** new branch `agent/trich-todo-120-top-followup` at main with no WIP
commits yet (avoid duplicate launch). No new cards needed; canonical binaries
rebuilt/fresh after merge.

**Planner sync (2026-12-24 #36, trich):** main advanced to `0f18f2d` —
**116** follow-up merged ("todo 116 follow-up: absolute canonical Dir header
path segments + clickable navigation"; host_commands/input/internal/render/
README, tests/150 + new tests/157, host unit, PROTOCOL/logic README + dir.go/
header tests/latency/responsive/restore/samples/views), marked done in
card/row. Current in-flight/unmerged: **112** `agent/trich-todo-112-prep` WIP
`54cb149`; **120** branch `agent/trich-todo-120-top-followup` and **121**
branch `agent/trich-todo-121-tabless-live` at base with no WIP commits yet
(avoid duplicate launches). Canonical binaries rebuilt/fresh after merge.

**Planner sync (2026-12-24 #37, trich):** main unchanged at `4762479`
(126 `6628ebb` + 116 `0f18f2d` merged; binaries fresh). In-flight branches
updated: **120** `agent/trich-todo-120-top-followup` WIP `ea1992f` (M/P sort,
1/m toggles, table-viewport scrollbar geometry); **121**
`agent/trich-todo-121-tabless-live` WIP `93fd995` (tabless hidden-bar state
keeps last tab live; hidden startup Dir; restore/parse flags); **112**
`agent/trich-todo-112-prep` WIP `54cb149` phase A; **106** fixtures
`agent/trich-fix-106-host-fixtures` WIP `1ab26cf` (absolute buffer cwd/startup
Dir fixtures). Cards/rows 120/121 marked in-flight; no new cards needed; avoid
duplicate launches while these integrate.

**Planner sync (2026-12-24 #38, trich):** main unchanged at `c22faff` (binaries
fresh). **106** card/row updated to in-flight: main already contains WIP 106
model/startup Dir/host prompts/matrix/fixture commits through `386633a`, and
`agent/trich-fix-106-host-fixtures` advanced to WIP `55b385f` (adapt M7 tests
to startup Dir, cwd-relative ops, open-file replacement); old
`agent/trich-todo-106-per-buffer-cwd` branch is superseded. Other WIP unchanged:
120 `ea1992f`, 121 `93fd995`, 112 `54cb149`. No new cards needed.

**Planner sync (2026-12-24 #39, trich):** main advanced to `ea2f773` — **120**
follow-up merged (`74db608` M/P sort, 1/m summary toggles, table-viewport
scrollbar geometry; `d0da1c1` + `ea2f773` tests/158-top-followup.sh, host/
logic/processes docs + Go tests/check), marked done in card/row. In-flight
branches updated: **125** `agent/trich-todo-125-display-buffer-keys` WIP
`76655a7`; **121** `agent/trich-todo-121-tabless-live` advanced to WIP
`7f27496`; **106** fixtures `agent/trich-fix-106-host-fixtures` WIP `e9e7893`;
**112** `agent/trich-todo-112-prep` WIP `54cb149`. New branch **127**
`agent/trich-todo-127-pane-modelines` at base main with no WIP commits yet
(avoid duplicate launch). Canonical binaries fresh after merge.

**Planner sync (2026-12-24 #40, trich):** main unchanged at `e8c9733` (binaries
fresh). In-flight WIP advanced: **127** `agent/trich-todo-127-pane-modelines`
`b06b45d` (per-pane modeline row geometry/draw/log/hash); **125**
`agent/trich-todo-125-display-buffer-keys` `deb36af` (unify Dir/Markdown/output
page logs, adapt 131 top page-key expectation); **121**
`agent/trich-todo-121-tabless-live` `edbec4e` (docs hidden-bar/tabless contract
+ logic check fixtures live hidden compatibility); **106** fixtures
`agent/trich-fix-106-host-fixtures` `471c9dd` (recover 154 per-buffer cwd
coverage); **112** `agent/trich-todo-112-prep` still `54cb149`. Cards/rows
marked in-flight; no new cards needed.

**Planner sync (2026-12-24 #41, trich):** main advanced to `2afcc33` — **121**,
**125**, and **112** merged in main (121 tabless hidden-bar/startup Dir/restore
flags/tests 149/159; 125 display-buffer helper/top page/special pages/logs/
test 160 + 125/120 merge fix; 112 phase A manifest/provenance/selftest/docs/
test160 tiers); cards/rows marked done and their branches removed. Remaining
in-flight: **127** `agent/trich-todo-127-pane-modelines` WIP `b06b45d`;
**106** fixtures `agent/trich-fix-106-host-fixtures` WIP `1ef9752` (077
offscreen Code row activation). Canonical binaries fresh after merge.

**Planner sync (2026-12-24 #42, trich):** main unchanged at `b1de9fa` (121/
125/112 merged in `2afcc33`; binaries fresh). In-flight branches advanced:
**127** `agent/trich-todo-127-pane-modelines` WIP `d63e63f` (per-pane modeline
redraw/damage, special-view geometry, disk suffix); **106** fixtures
`agent/trich-fix-106-host-fixtures` WIP `2e057ef` (align 080/101/editops with
hidden startup Dir and existing-buffer reuse). New non-prunable branch
`agent/trich-docs-test-coverage` `296a344` (docs TEST-COVERAGE refresh for 98/95
host tests + 174/126 tiers; avoid duplicate docs overlap). No new cards needed.

**Planner sync (2026-12-24 #43, trich):** main advanced to `c330f11` — **127**
merged (`f49987f`/`5675537` per-pane modeline geometry/draw/log/hash/redraw/
damage/special geometry/disk suffix; `1c1c146` tests/161 + pointer/geometry fixes;
`c330f11` docs per-pane modelines + 175/127 counts; 112 tier test161 `f7a8eac`;
docs-test-coverage branch merged `fb4ba66`), marked done in card/row and branch
removed. Main also has `cdb9204` profile Go targets from active buffer current
dir (106-related) and `4072a61` canonical merge-build Makefile-only rebuild.
In-flight: **106** fixtures `agent/trich-fix-106-host-fixtures` WIP `515920a`
(fit 152 tabbar geometry short names/hidden-live last close); new
`agent/trich-fix-symbol-baseline` WIP `a1deaad` (workspace base for
symbols-check fixture paths); 112/125/121/126/116/120 already merged.
Canonical binaries fresh after merge.

**Planner sync (2026-12-24 #44, trich):** main advanced to `a11147d` — merged
symbols baseline fixes (`4c4e7428`/`c4e7428`/`456867c`/`428fe4b`), 106 profile-go/
current-dir test162 + manifest refresh (`4e85a0c`), docs/test coverage `a01d1c9`,
ledger/check docs `945454a`/`4d6c8cd`, stage29 agent-cli last-tab hidden-bar
expectations `a11147d`. In-flight: **106** fixtures
`agent/trich-fix-106-host-fixtures` WIP `25dd495` (compare syntax-host buffer
content below per-pane modeline); **127** post-merge scroll/reveal follow-up
`agent/trich-fix-modeline-scroll` WIP `824b5bc` (content-row-aware pane scroll/
reveal geometry; card 127 remains done with follow-up noted). Canonical binaries
fresh after merge.

**Planner sync (2026-12-24 #45, trich):** main advanced to `330c28c` — **127**
post-merge scroll/reveal follow-up merged through `7bea07a`..`330c28c`
(content-row scroll contract/reveal geometry, view-scroll line count, 161
clamp, synthetic socket-check watcher disable; card 127 remains done with
follow-up recorded and `agent/trich-fix-modeline-scroll` removed). Main also
has modeline-aware row changes affecting fixtures; **106** fixtures
`agent/trich-fix-106-host-fixtures` advanced to WIP `755e694` (adapt 077 Dir
follow and 131 restore scroll expectations to modeline-aware rows). No new
cards needed; canonical binaries fresh after merge.

**Planner sync (2026-12-24 #46, trich):** main unchanged at `ba09c53` (binaries
fresh). **106** fixtures `agent/trich-fix-106-host-fixtures` advanced to WIP
`6b26a00` (align 330c28c content-row clamp and review parent/markdown/save-as
seams); still unmerged and includes production seam changes — avoid duplicate
launch/edits until lead integrates. No new cards needed.

**Planner sync (2026-12-24 #47, trich):** main unchanged at `c10accd` (binaries
fresh). **106** fixtures `agent/trich-fix-106-host-fixtures` advanced to WIP
`191585b` (normalize parent/markdown/save-as/chmod expectations after 330c28c
review); still unmerged — avoid duplicate launch/edits. No new cards needed.

**Planner sync (2026-12-24 #48, trich):** main unchanged at `4dfca36` (binaries
fresh). **106** fixtures `agent/trich-fix-106-host-fixtures` advanced to WIP
`0da6bf5` (adapt modified-indicator absolute save-as path and CSS body
comparison to modeline); still unmerged — avoid duplicate launch/edits. No new
cards needed.

**Planner sync (2026-12-24 #49, trich):** main unchanged at `a92c2b5` (binaries
fresh). **106** fixtures `agent/trich-fix-106-host-fixtures` advanced to WIP
`0aa7c8a` (adapt M7 touch bottom scroll clamp to content rows); still
unmerged — avoid duplicate launch/edits. No new cards needed.

**Planner sync (2026-12-24 #50, trich):** main advanced to `3674d3a` — **106**
fixtures/host prompt/modeline-aware row adaptations + profile-go/current-dir
merged (semantic-demo clamp, 154-buffer-cwd tier/selftest/coverage `6073a46`,
ContextSession cwd test `3674d3a`, etc.), **106** marked done and
`agent/trich-fix-106-host-fixtures` removed. New branch
`agent/trich-todo-112-phase-b` at main `3674d3a` with no WIP commits yet
(phase B follow-up to 112; avoid duplicate bench/tier capture edits). Canonical
binaries fresh after merge.

**Planner sync (2026-12-24 #51, trich):** main unchanged at `651cbea` (106
merged `3674d3a`; binaries fresh). **112 phase B** in-flight branch
`agent/trich-todo-112-phase-b` advanced to WIP `ff52472` ("translate remaining
m4/m5 --work harness calls to process cwd"), not yet merged — avoid duplicate
harness/tier/capture edits. No new cards needed.

**Planner sync (2026-12-24 #52, trich):** main unchanged at `89436ea` (binaries
fresh). **112 phase B** in-flight branch `agent/trich-todo-112-phase-b`
advanced to WIP `36d8edd` (adapt m4/m5 headless fixtures to process-cwd and
current paths); still unmerged — avoid duplicate harness/tier/capture edits.
No new cards needed.

**Planner sync (2026-12-24 #53, trich):** main unchanged at `0599bc4` (binaries
fresh). **112 phase B** in-flight branch advanced to WIP `af26c87` (settle
before timing-sensitive m5-perf after host/logic stages); still unmerged —
avoid duplicate harness/tier/capture edits. No new cards needed.

**Planner sync (2026-12-24 #54, trich):** main unchanged at `f3c0a3a` (binaries
fresh). **112 phase B** in-flight branch advanced to WIP `71227fa` (extend
quiet-tail settle before m5-perf to 40s); still unmerged — avoid duplicate
harness/tier/capture edits. No new cards needed.

**Planner sync (2026-12-25 #55, trich):** main advanced to `b5797be` — **112
phase B** merged (`e031ff7` m4/m5 --work -> process cwd, `27e539e` fixtures to
process-cwd/current paths, `59cfcdb` m5-perf settle, `8d32bf6` latency fixture/
watcher roots, `b5797be` 40s quiet-tail settle), marked done in card/row and
branch removed. New branches observed at older base `939c964` with no WIP
commits yet: `agent/trich-todo-064` and `agent/trich-todo-070` (avoid duplicate
launch; lead rebase/integrate on `b5797be`). Old `agent/trich-todo-106-per-buffer-cwd`
remains superseded. Canonical binaries fresh after merge.

**Planner sync (2026-12-25 #56, trich):** main advanced to `0e582ec`
(includes merged 112 phase B `b5797be`; 112 phase A/121/125 `2afcc33`; 106
`3674d3a`; 127 `330c28c`/`c330f11`; 116 `0f18f2d`; 120 `ea2f773`; 126
`6628ebb`; 123 `7826d931c`; 114/115/111/102/101/100/099/069 merged). Swept
stale active 099/101/106/111/116/120/121/123/125/126/127 references from
live cards 064/070/098/103-105/107-110/113/117-119/122/124 and README status
rows; refreshed statuses/Verified against to `0e582ec`; recorded active
branches 064 at base `939c964` (no WIP observed) and 070 WIP `fbd98ec`
(logic symbol/LSP files); added named split and `Parallel-safe with` notes
for active 064/070 and current ready host/logic cards; rewrote the stale
active-work block and launch order. No new cards. Suggested launch next:
**098 + 113**, then one of **103/105** (serialize each other), then **117**
and named-split host cards; **118** waits on **098**. Preserve 075
path-attempt policy, C host + Go service split, canonical contracts,
089/090/091 tiers, 086/091/093/112 artifacts, owner D9 budgets,
058/062/063 security/actions, per-pane modeline/current-dir/hidden-tab
contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #57, trich):** main unchanged at `2d2f199`
(planner #56 on top of production tree `0e582ec`; binaries fresh). Observed
**070** WIP advanced `fbd98ec` -> `ea0c20d` -> `a6084d5`: symbol overlay
truncation/pointer parity/in-flight messages + `host-wayland/tests/164-symbol-polish.sh`
in `host-wayland/{host_render.c,host_special_views.c,README.md}`; omnisearch
handoff doc + fixture snapshot check + symbol docs/recipe updating
`logic-go/{PROTOCOL.md,SYMBOLS.md,README.md,OMNISEARCH-HANDOFF.md,fixtures/symbols/gvmd-gvm-libs/*}`,
`host-wayland/README.md`, `agent-cli/README.md`; earlier logic symbol/LSP/
service.go WIP unchanged. Refreshed `Verified against` main hash to `2d2f199`
and 070 WIP ref to `a6084d5` across live cards 064/070/098/103-105/107-110/
113/117-119/122/124; updated 070 card/row/conflicts and live-card split notes
for 070's new `host_render.c` symbol-overlay functions
(`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/
`draw_workspace_symbol_overlay`/`draw_references_overlay`) and
`host_special_views.c` pointer parity/test164 (named function/hunk splits or
serialize against 104/108/109/110/117/119/122/124/103/105/107; docs/fixtures
doc-only). **064** branch still at base `939c964` with no WIP commits
observed. No new cards. Suggested launch next: **098 + 113** (free slots 3-4),
then one of **103/105** (serialize each other), then **117** and named-split
host cards; **118** waits on **098**. Preserve 075 path-attempt policy, C
host + Go service split, canonical contracts, 089/090/091 tiers, 086/091/093/
112 artifacts, owner D9 budgets, 058/062/063 security/actions, per-pane
modeline/current-dir/hidden-tab contracts, and no `LEDGER.md`/`STATUS.md`/
`DECISIONS.md` edits.

**Planner sync (2026-12-25 #58, trich):** main unchanged at `55c650a`
(production tree `0e582ec`; binaries fresh). Both active branches advanced:
**064** `agent/trich-todo-064` now WIP `f4a9bc4` (`1ad5aad` top option
schema/layers, options overlay edit/reset, filter history, sort commands,
focused test163; `f4a9bc4` docs options/keymap/monitor recipe/top polish +
`bench/top-bench.mjs`; touches `host_processes.c/.h`, `host_commands.c`,
`host_prompts.c`, `host_special_views.c`, `host_internal.h`, bin option
schema/profile checks, `logic-go/{option_schema.go,processes.go,restore.go,
service.go,process_top_options_test.go,fixtures/option_schema_*}`, docs
README/PROCESSES/PROTOCOL); **070** `agent/trich-todo-070` head `a0b4963`:
own 070 slice `fbd98ec..25f0cca` adds symbol bench harness/provenance/doc/
result (`bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,
results/symbol-bench.json}`), `logic-go/{symbol_index_test.go,
symbol-index-check.mjs}` cache prune/invalidation/perf fixture fixes; branch
tail `5f1b8d0..a0b4963` **duplicates already-merged 112 phase B commits** on an
older base (`m4/combined-host.sh`, `m5/{check,workflow-host}.mjs`,
`bench/latency.mjs`) — lead integrate only 070 slice `fbd98ec..25f0cca` or
clean-rebase onto `55c650a`, never re-merge duplicate 112B. Swept live cards
064/070/098/103-105/107-110/113/117-119/122/124 and README rows/active block:
updated `Verified against` to `55c650a`, 070 WIP ref to `a0b4963`, refreshed
`Parallel-safe with`/split ownership for 064's actual option-schema/
host_processes/special_views/commands/prompts/internal/service/restore/bench
hunks and 070's symbol-overlay/bench/result/fixture hunks; flagged 124's
option-schema/parity-fixture collision with 064 as a hard file conflict
(serialize or named schema/fixture split); 098 notes 3-way `service.go`/
`restore.go` split (098 view/ring, 070 symbol/LSP, 064 top-option plumbing).
No new cards. Suggested launch next: **098 + 113** (free slots 3-4), then one
of **103/105**, then **117** and named-split host cards; **118** waits on
**098**; **124** waits on 064 schema/fixture ownership or named split.
Preserve 075 path-attempt policy, C host + Go service split, canonical
contracts, 089/090/091 tiers, 086/091/093/112 artifacts, owner D9 budgets,
058/062/063 security/actions, per-pane modeline/current-dir/hidden-tab
contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #59, trich):** main advanced through `42a7704`
— **070 merged** cleanly (`b628c8d..42a7704`, 8 rebased commits on top of
`7d5dd6b`: symbol cache disable/cleanup/lifecycle diagnostics, symbol overlay
truncation/pointer parity/host test164, omnisearch handoff doc/fixture
snapshot check/docs/recipe, symbol bench harness/provenance/doc/result, cache
prune/invalidation gate, isolated perf cache fixture, clean recapture; 22
files incl `logic-go/{symbol_index*,lsp*,service.go,PROTOCOL.md,SYMBOLS.md,
README.md,OMNISEARCH-HANDOFF.md,fixtures/symbols/gvmd-gvm-libs/*}`,
`host-wayland/{host_render.c,host_special_views.c,README.md,
tests/164-symbol-polish.sh}`, `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,
symbol-bench.mjs,results/symbol-bench.json}`, `agent-cli/README.md`; branch
removed; old duplicate 112B tail not merged); marked 070 done and swept active
070 WIP/split references from live cards 064/098/103-105/107-110/113/117-119/
122/124 and README rows as preserve-only baseline (`host_render.c`
symbol-overlay functions, `host_special_views.c` pointer parity, symbol
service/bench/docs/fixtures). **064** advanced to WIP `14dde0e`: `51937f0`
rename `top.sort.field`/enum cap 32/schema+CLI tests/`bench/results/top-bench.json`
+ docs, `14dde0e` launcher profile-config meta copies option items/32-value
enum cap Go/JS parity; active WIP now includes `logic-go/internal/launcher/
profile_state.go`, `bench/LATENCY.md`/`bench/README.md`/`bench/results/top-bench.json`,
and updated `host_processes.*`/`host_special_views.c`/`host_commands.c`/
`host_prompts.c`/`host_internal.h`/`tests163`/bin schema/profile checks/
option schema+fixtures/docs. Updated all live cards rows/`Verified against` to
`42a7704`; kept 124's hard option-schema/parity-fixture conflict with active
064; updated launch order: only 064 active (1/4 slots), **3 slots free**;
launch **098 + 113 + 107** next (098 with named `service.go`/`restore.go`
split vs 064 or serialize; 113/107 production-disjoint from 064) then one of
103/105, then 117/119/others named splits; 118 waits on 098; 124 waits on 064
schema/fixture ownership or named split. No new cards. Preserve 075 path-
attempt policy, C host + Go service split, canonical contracts, 089/090/091
tiers, 086/091/093/112 artifacts, owner D9 budgets, 058/062/063 security/
actions, per-pane modeline/current-dir/hidden-tab contracts, and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #60, trich):** main advanced to `1ae4c41` —
**064 integrated** (`9689c1e..1ae4c41`, 7 commits: top option schema/layers/
options overlay/filter history/sort commands/test163; docs options/keymap/
monitor recipe/top-bench; rename `top.sort.field`/enum cap 32/schema+CLI
tests/`bench/results/top-bench.json`+docs; launcher profile-config meta option
items/32-value enum cap Go/JS parity (`logic-go/internal/launcher/profile_state.go`);
command-picker capacity 512/filtered count cap (`host_commands.c`/`host_internal.h`/
`host_render.c`/`host_special_views.c`/`wayland-host.c`); 070 symbol cache/
providers/lsp option-schema entries+tests/docs (`bin/trich-option-schema.mjs`/
`logic-go/option_schema.go`/option fixtures after rebase on main `42a7704`);
clean top-bench recapture; 19 files; branch `agent/trich-todo-064` still points
at `1ae4c41` pending lead cleanup); marked 064 done and swept active 064/070
WIP references from live cards 064/070/098/103-105/107-110/113/117-119/122/124
and README rows/active block into preserve-only baselines. **No active
workers; 4 slots free.** Refreshed `Verified against` to `1ae4c41`; 124's
option-schema/parity-fixture conflict resolved into merged 064/070 baseline
(preserve top/symbol option entries while adding `core.theme.palette`); 070
done summary unchanged. Suggested launch next: **098 + 113 + 107 + one of
103/105** (named `service.go`/PROTOCOL split 098/103 and named `host_input.c`
split 107/103; 113 runner files disjoint), then **117/104/119/108** and
named-split host cards; **118** waits on **098**. No new cards. Preserve 075
path-attempt policy, C host + Go service split, canonical contracts,
089/090/091 tiers, 086/091/093/112 artifacts, owner D9 budgets, 058/062/063
security/actions, per-pane modeline/current-dir/hidden-tab contracts, and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #61, trich):** main advanced to `32f7e48` (WIP
112/064: add host test 163 top-options-polish to tiers/selftests/coverage docs:
`bench/{README.md,TEST-TIERS.md,check-perf-provenance.mjs,perf-gate-selftest.mjs,test-gate-selftest.mjs,test-tier-config.mjs,test-tiers.json}`,
`host-wayland/{README.md,TEST-COVERAGE.md}`; docs/test-tier metadata only);
refreshed live-card `Verified against` to `32f7e48`, recorded 064 branch/worktree
cleanup done (`agent/trich-todo-064` removed; worktree detached/prunable), and
updated the README status row/active block. `agent/trich-todo-070` also gone.
No active workers, 4 slots free; launch order unchanged: **098 + 113 + 107 +
one of 103/105** (named `service.go`/PROTOCOL split 098/103, named
`host_input.c` split 107/103), then 117/104/119/108 and named-split host cards;
118 waits on 098. No new cards. Preserve 075 path-attempt policy, C host + Go
service split, canonical contracts, 089/090/091 tiers, 086/091/093/112
artifacts, owner D9 budgets, 058/062/063 security/actions, per-pane modeline/
current-dir/hidden-tab contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
edits.

**Planner sync (2026-12-25 #62, trich):** main unchanged at `fab8455`
(no new production commits since #61; binaries fresh). Discovered **124**
already merged on main (`9b339c1` shared palette registry + modern palette +
theme/palette switching core; `6f90141` focused modern palette test/docs/
schema docs; tests155; branch removed) but still listed queued — marked 124
done and swept stale live 124 references from queued cards/README into
preserve-only baseline. Captured the owner feedback batch (2026-12-25) as
ready cards: **128** active-line underline uses cursor color (Bred parity,
replace too-light/different active_line with cursor color, inactive dim
cursor variant; palette C/JSON/README + active-line/cursor PPM/test probes,
update test-editops cursor PPM masking); **129** host modeline parity
(editable dir right-aligned, per-pane buffer close x across buffer types,
remove visible mode-name text, remove extra Dir modeline with full-path top
line as Dir modeline, Dir clear-marks icon only when marks exist; host slice
only) + **130** logic-go Dir viewport `modeline_rows=0`/`content_rows=rows`/
Dir scroll math companion slice; **131** C-h k opens/reuses Describe Key
buffer like Bred + Bred ASCII table command/buffer (owner note `s` binding
"nb" recorded as not bound default with Bred s->source oracle noted); **132**
logic-go rendered Markdown modified_on_disk stale content/watch + explicit
reload/revert clear contract + **133** host prominent modified-on-disk popup
over top of editable + rendered Markdown buffers with Revert/Overwrite/
Reload actions; **134** typing clears say/yell/service+core echo/hot status
like Bred (message log/prompt/pending precedence preserved); **135** logic-go
Docker backend (`docker` op list/details/stop bounded argv-only/runtime/
capability/redaction) + **136** host Docker Containers/Details UI (`docker`
command, g refresh, Enter/click details/o other pane/s stop policy, stop
icon/PPM/tests); **137** editor ruler guide (`ruler.enabled` default true +
existing `ruler.col` default 100, vertical column guide, enable ruler
commands/options schema parity/docs). Existing live cards swept for new
cards/124 baseline; all ready owner cards p1, no active workers, 4 slots free.
Suggested launch next: 129+130 and 132+133 (two full owner features in 4
slots), then 135+136 and 128/131, then 134/137 and existing queue 098/113/
107/103-105. Additional owner-feedback cards (same batch, 2026-12-25): **138**
prominent multi-line prompt panel above buffer (`Compile Command in <dir>`
icon/title/full-width fill input/editor cursor/content shift); **139** real
function-key tokenization F1-F24 + profile binding + C-h k describe parity
(owner F8 init binding reported unbound; real `special_key_token` lacks
F-keys) coordinated with 131 Describe Key buffer; **140** profile `go`/`A-g t`
staying in place in certain Dir buffers (host relative base + logic
`requestPathAttempt` absolute no-base/alias Dir fixes) coordinated with
106/129; **141** `C-x k`/close buffer available in all buffers including Code
(remove views + stop session via code-session/supervisor cleanup, shell/output
cleanup, special/builtin views, dirty confirm preserved; update metadata
editable,dir tests) coordinated with 135 container helpers; **142** Dir `+`
mkdir false `already_exists` for `02` with existing `2` (byte-exact names, no
leading-zero/numeric coercion; host prompt/JSON/service path audit). All ready
p1, no active workers, 4 slots free; recommended order: 129+130+132+133 first,
then 138+139, 140+141, 135+136, 142, 128, 131, 134, 137, existing queue
098/113/107/103-105; 118 waits on 098. No new cards beyond 128-142. Preserve 075 path-attempt policy,
C host + Go service split, canonical contracts, 089/090/091 tiers, 086/091/
093/112 artifacts, owner D9 budgets, 058/062/063 security/actions, per-pane
modeline/current-dir/hidden-tab contracts, 124 palette baseline, and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #63, trich):** main still at `7767862` (planner
sync #62; production tree `32f7e48` + 124 etc unchanged); no active workers,
branch/worktree check clean (only `agent/trich-3641926a` at 7767862; older
prunable non-worker worktrees/branches ignored). Captured two more
owner-feedback p1 cards: **143** Dir sort must intermix directories and files
like Bred — `logic-go/dir.go` `sortDirEntries` forces dirs-first for every
mode and maps legacy `size` to size-desc while Bred `js/dir.mjs` sorts one
combined list and maps `size`->`size-asc`; owner example `s s` with `a` size2,
`096/` dir size4, `b` size18 expects ascending intermingled `a`,`096/`,`b`;
remove kind grouping, fix legacy size asc/toggle/listing.sort, update Go/Node
checks 060/072/074/089/PROTOCOL/README (coordinated with logic Dir cards
130/140/142 via named `dir.go`/test splits); **144** Bred Dir file-size
thousands highlight — Bred `size()` splits digits into plain/`dir-size-thou`
(`--clr-syntax1`) spans (millions plain, thousands highlighted, remainder
plain; no commas) while host `host_draw_dir_row` draws one plain `%lld` cell;
implement exact segmented right-aligned highlight in all palettes/scale/
scroll/marked rows/PPM tests (host_render.c named split vs 129 header and 128
active-line/cursor palette; logic cards production-disjoint). Existing
owner-feedback cards 128-142 unchanged; all ready p1, 4 slots free. Suggested
launch next remains **129+130** and **132+133** first, then **138+139**,
**140+141**, **143+144** (or 143/144 earlier as high-value small host/logic
fixes if slots free), **135+136**, **142**, **128**, **131**, **134**, **137**,
then existing queue 098/113/107/103-105. Preserve 075 path-attempt policy,
C host + Go service split, canonical contracts, 089/090/091 tiers, 086/091/
093/112 artifacts, owner D9 budgets, 058/062/063 security/actions, per-pane
modeline/current-dir/hidden-tab contracts, 124 palette baseline, and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #64, trich):** main still at `7853253` (planner
sync #63; no new production commits since main 7767862); no active workers,
4 slots free (only `agent/trich-3641926a` worktree/branch at 7853253; older
prunable branches ignored). Captured four more owner-feedback p1 cards:
**145** Backspace failing while editing filter in Switch to Buffer (`C-x b`)
prompt — `host_apply_key_seq` calls `host_buffers_page_key` before
`host_buffers_key`, and `host_display_page_key_dir("Backspace")` returns -1
page-up, intercepting the filter-edit Backspace delete handler (also affects
Buffers `f`/`/` filter); fix dispatch ordering/context so UTF-8 filter
Backspace deletes and logs `buffers_filter event=edit` while list-mode
Backspace stays page-up per 125/160; **146** `C-x k` after previously
cancelled exit showing a "save these bufs before closing/quitting" stale
prompt — audit/isolate `host_quit_*` guard state vs `close-buffer` prompt
lifecycle: cancellation (Escape/C-g/c/cancel pointer/C-x k-while-prompt etc)
must clear quit kind/message/list/restart, `host_prompt_open`/reset must not
leak stale quit data, C-x k after cancelled quit closes clean directly or
shows single-buffer `close-buffer` prompt ("Save buffer before closing?")
for only the active dirty buffer, other modified buffers untouched; tests
119/080 new sequence; **147** `A-g e` (`goto trich`) opening tmp/wrong dir
as though `A-g t` — `host_goto_open_dir` builds relative open-dir path from
`host_file_root` (target==root -> `"."`) while 106 service resolves relative
open-dir against active buffer cwd (`~/tmp`), so A-g e from tmp buffer lands
tmp; send absolute/active-cwd-aware target and audit sibling goto helpers;
coordinate with 140 shared `host_profile_relative_from_work`/logic
`current_dir.go`; **148** Bred Assist spacing/header background colors —
Bred `ext/assist/assist.css` has outer 0.5rem padding, section headers
`margin-top:0.5rem; background-color:var(--clr-fill)`, 0.25rem padded rows,
`border-bottom:1px solid var(--clr-fill)`, bottom spacer, code grid gap;
host `host_assist_draw` draws flat plain rows without padding/gaps/header
fills; implement Bred-like spacing + `--clr-fill`-equivalent header fills
all palettes/scale/narrow/split with hit/scroll/footer alignment and PPM
tests. Existing README rows/active/cross refs updated; all owner-feedback
cards 128-148 ready p1, no active workers, 4 slots free. Suggested launch
next: **129+130** and **132+133** first, then **145/146/148** quick host
fixes or **138+139**, **140+141**/**140+147 paired-or-serialized**,
**143+144**, **135+136**, **142**, **128**, **131**, **134**, **137**, then
existing queue 098/113/107/103-105; 118 waits on 098. Preserve 075
path-attempt policy, C host + Go service split, canonical contracts,
089/090/091 tiers, 086/091/093/112 artifacts, owner D9 budgets, 058/062/063
security/actions, per-pane modeline/current-dir/hidden-tab contracts, 124
palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #65+#66, trich):** landed planner sync #65 (`556011e`) onto current `main` (`4fe1897`): added owner-feedback cards **149** first-line mode detection (shebang `/bin/sh`/`/bin/bash`/`env bash`/`make`/`env python`, node/gjs regex, Emacs `-*- mode: ... -*-`, host filename-only fallback), **150** Run This Line/compile/scib pane reuse + `SC:` buffer reuse (no new tab; coordinate 156/157), **151** Bred Spell Check Word At Point (`A-$`/prompt/click, offline dictionary/SymSpell-like suggestions, no runtime bred dependency), **152** shell/compile busy/done footer + `.ml-busy` modeline indicator, **153** pointer stuck hand reset/reapply across links/actions, **154+155** editable shell/compile output buffers (logic editable state/ops + host editable surface pair), **156+157** remove tabs entirely (logic single-area/pane tree + MRU ring + legacy restore migration, host no tab bar/commands/keys/geometry pair), **158** Dir `A-,`/`A-.` top/bottom visible row selection, **159** `C-u` universal argument open-file at-point path/URL prompt prefill/placeholder; fixed corrupted inserted conflict text in cards **132**/**133**; updated card **131** to require Bred `s` -> `source` in Describe Key buffer (confirmed `js/about.mjs:518-519`; owner noted s was nb) and refreshed its `Verified against`; added owner-feedback card **160** Bred-style right-click context menu (`js/win.mjs:27-175`/`js/bred.mjs:640-659`: pane-targeted .bred-context overlay, mode.context items, parent/bury icons, Cut/Copy/Paste enable matrix, Spell Check Word at click (151), Run This Line/Code in Shell/Other Pane (150), Annotate for tracked file, Hex if available, Electron devtools Inspect/Dom documented omission, clamping/dismissal/pointer precedence/PPM/tests). README rows 128-160 statuses refreshed against main/card files; active block notes in-flight 128/143/146/148; reminder automation recreated for active planner session. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #67, trich):** main advanced to `01803aa`; lead merged **128** (`fe8e1e9`..`9a69e41`), **143** (`9150c2c`..`8d1e04c`), **146** (`0cbf0cf`..`8fe5790`), **148** (`984d8a9`..`59b0216`) and launched **134** (`agent/trich-todo-134-clear-echo` WIP `421ec5a`), **137** (`agent/trich-todo-137-ruler` WIP `7b19b8b`), **149** (`agent/trich-todo-149-first-line-mode` WIP `dfa003d`) — 3 active workers, 1 slot free. README rows 128-160 statuses refreshed (fixing prior rows left stale) and cards 131/134/137/149-160 Verified refreshed to `01803aa`; no new cards needed. Suggested launch next: **131** (Describe Key buffer + ASCII, with Bred `s` -> `source`), then **150**/ **151**/ **152**/ **153**/ **158**/ **159**/ **160** or paired **154+155**/**156+157**; serialize/named-split on shared host files. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #68, trich):** main advanced to `cffb510` (fix host 050/099 Dir navigation expectations for intermingled sort after merged 143). Workers **131** (`cd16f25` Describe Key capture snapshot/ASCII spacing), **134** (`a11121e` clipboard no-mark echo assertion), **137** (`5fd5f59` ruler docs/geometry), and **149** (`2a018b8` first-line test 181/Go metadata docs) are all WIP — 4 active workers, slots full; README rows/active refreshed and cards 131/134/137/149-160 `Verified against` updated to `cffb510`. No new cards needed; when slots free launch **150**/ **152**/ **153**/ **158**/ **159**/ **160** or paired **154+155**/**156+157** with named splits/serialization. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #69, trich):** main advanced to `0598ba8`: **149** WIP `ae5d284`/`2c273a3`/`c0701a0` and **134** WIP `190148c`..`0598ba8` (including TEST-COVERAGE conflict-marker cleanup) now sit linearly on main, not yet marked done in cards/README by lead; **131** WIP advanced `cd16f25`..`dd53d34`, **137** WIP `5fd5f59`; branches **158**/**159** exist at base `7363995` with no commits ahead. README rows/active refreshed and cards 131/134/137/149-160 Verified updated to `0598ba8`; no new cards needed. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #70, trich):** main unchanged at `1bffd95`; lead-ops branch `1d008a5` (marks **149** merged `c0701a0` and **134** merged `0598ba8`, refreshes bench tiers 179/181) is pending fast-forward to main. Workers in flight: **131** WIP advanced `dd53d34`..`cda3a1a`, **137** WIP `5fd5f59`..`ceecc26`, **158** WIP `fec2976`, **159** WIP `4b1b05a` (4 active, slots full); branch `agent/trich-todo-160-context-menu` pre-created at base `1bffd95` with no WIP commits. README rows/active refreshed and cards 131/134/137/149-160 Verified updated to `1bffd95` (with lead-ops pending note); no new cards needed. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #71, trich):** main advanced to `5b44ace`: **131** WIP commits `7ef28d9`..`6ce240d`, **137** WIP `741cc2c`..`8d472ce`, and **158** WIP `3fca663`..`5b44ace` now sit on main pending lead done marks; **159** WIP branch `4b1b05a` remains unmerged. Recovered orphaned lead-ops mark `1d008a5` (not in main because 131 branch was based on prior planner sync) by marking cards/README **134** done `0598ba8` and **149** done `c0701a0`. Branches **151** (`6ce240d`) and **160** (`1bffd95`) pre-created at base with no WIP commits. README rows/active and Verified refs on cards 131/134/137/149-160 updated to `5b44ace`; no new cards needed. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #72, trich):** main advanced to `91d975a`: lead ops commits mark **131** done `6ce240d`, **134** done `0598ba8`, **137** done `8d472ce`, **149** done `c0701a0`, **158** done `5b44ace`, **159** done `1596191` (plus bench tiers 178-183). WIP workers: **150** `3b82dae`, **151** `bbd0f48`, **160** `41852fd`; branch **152** at base `9f6ce11` no WIP commits observed. README rows 131-160/active and Verified refs on cards 149-160 refreshed to `91d975a` (removed duplicate status text on 158); no new cards needed. Next launch **152**/ **153**/ **154+155**/ **156+157** as slots free. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #73, trich):** main advanced to `6f5039d`: **150** done/merged `6f8facf` (WIP `b58f93e`+`724f483`+`64a547a`+`6f8facf`; shell-run pane replace/reuse + tests 185/docs). WIP workers: **151** `81bc201`, **152** `6234e44`, **160** `7d8f85d`; branch **153** exists at base `a16142d` with no WIP commits observed. README row 150 duplicate text cleaned, rows/active refreshed, cards 150-160 Verified updated to `6f5039d`; no new cards needed. Next launch **153**/ **154+155**/ **156+157** as slots free. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #74, trich):** main unchanged at `5d429d9`; active WIP workers advanced: **151** `cb6b0d4` (docs offline spell/coverage), **152** `b587529` (timing-safe busy assertion), **153** `ceb6a61` (pointer cursor refresh/reset/fallback/hit scoping now WIP), **160** `e7f8eca` (context menu unit helpers/core fallback/usage) — 4 active workers, slots full. README rows/active updated and cards 151-160 Verified refreshed; no new cards needed. Next launch when slots free: **154+155** editable output buffers or **156+157** remove tabs entirely (named splits/plan canonical contract). Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #75, trich):** main advanced to `b5d4dbc`: **151** done `761dfd8` (offline spell backend/commands/A-$/prompt/tests/docs), **152** done `c1fb33b` (shell/compile busy/done footer + modeline segment/state logs/hash/tests 187/docs). WIP workers: **153** `536d901` (cursor leave serial/raw hook/fallback reporting), **160** `152a001` (context menu focused test expectations); branch **154** at base `6ea812c` pre-created with no WIP commits. README rows/active and cards 153-160 Verified refreshed to `b5d4dbc`; no new cards needed. Launch next **155** with 154 pair or **156+157** tabs-removal pair as slots free. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #76, trich):** main unchanged at `023a6b9`; active WIP advanced **153** `48fcb7d` (focused pointer cursor reset test in progress), **160** `4ea3256` (integrate 151 spell-at-click routing/adapt focused test); branch **154** at base `6ea812c` no WIP. README rows/active and cards 153-160 Verified refreshed; no new cards needed. Launch next **155** with 154 pair or **156+157** tabs-removal pair as slots free. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #77, trich):** main unchanged at `ca92e4c`; active WIP advanced **153** `6aea7e2` (focused pointer cursor reset geometry/fallback theme), **154** `4ada27a` (output editable stream undo/redo suffix/mark tests; now WIP), **160** `30945a4` (runline overlay expectations for other-pane commands) — 3 active workers. README rows/active and cards 153-160 Verified refreshed; no new cards needed. Launch next **155** companion host slice for 154 or **156+157** tabs-removal pair; one slot open. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #78, trich):** main advanced to `bfa5698` (lead-ops reconciled queue cards 098/103/105/108/109/110/117/118/119/122 and 104 done `edc4045`, 153 done `b582ecb`, 154 done `af4c730`, 160 done `eff5601`, 142 `a6ab09d`, 146 `8fe5790`, 150 `6f8facf`). Active WIP: **107** `42eed7f` (search-local printable wins over profile bindings), **113** `4f2a38c` (reported retry policy/runner evidence), **155** `38630e5` (host editable output scaffolding), **156** `791160b` (single implicit area layout/remove multi-tab logic/adapt Go tests) — 4 slots full. README rows/active and cards 107/113/155/156/157 refreshed to `bfa5698` with stale merged-card conflict references swept to live 107/113/155/156/157 + named host splits; no new cards needed. Launch next **157** host remove-tabs companion to 156 when a slot frees. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #79, trich):** main `09062c5` (planner sync #78 over `bfa5698`); worktree `agent/trich-39af926c`. Active WIP unchanged: **107** `42eed7f`, **113** `4f2a38c`, **155** `38630e5`, **156** `791160b` (4 slots full); ready **157** unchanged. Added owner-feedback p1 cards **161-168** from new owner feedback: 161 modeline left filename only (right dir link stays), 162 global keys work in every buffer/special view (`C-x C-c` in About), 163 Assist sidebar visibility/width restored across launcher restart (launcher bridge/profile-store drop it today), 164 active-line underline + cursor same orange as current-line gutter number (all palettes), 165 drop modeline bottom border/use fill like Bred, 166 `~` paths in open file/open dir resolve as absolute HOME paths not current-dir-relative, 167 Bred column indicator overlay top-right (`C<col>`), 168 per-buffer x icon matches window close x. README rows/active/ready queue and cards verified against `09062c5` with named host_render/host_input splits + Parallel-safe lists; no stale merged refs. Launch next **157** then disjoint 161/163/166/162/165/167/168 as slots free (named splits or serialize for shared host_render/host_input). Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #80, trich):** main advanced to `10090d0` (**107** done/merged `0221e7e`, ops marked done; card/README row reconciled by lead; swept live 107 active refs into preserve-only baselines); active WIP now **155** `f7c679c`, **156** `40ba0eb`, **113** `adbcc9e`, and **157** launched WIP `11f2c56` (`agent/trich-todo-157-remove-tabs-host`) — 4 slots full after 107 freed a slot. Refreshed live cards 107-done sweep + 113/155/156/157 statuses/WIP hashes and Verified `10090d0`; cards 161-168 Verified `10090d0` and 107 refs swept; README rows/active/ready queue updated; no new cards needed. Launch next **163** (disjoint launcher/profile-store + host_assist state), then **166** or **162** with named splits, then host_render cards 161/165/167/168 named-split/serialize, 164 named split. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #81, trich):** main advanced to `1ff9bb6`: **156** done/merged `419d7ff` (single implicit area root/pane tree, `layout.tabs` one `tab-0`, active_tab_index 0, legacy restore migration, PROTOCOL/docs; ops `2af0915`) and **113** done/merged `bb5e1c0` (host direct jobs <=4, logic default jobs 3, explicit reported retries/evidence/docs; ops `1ff9bb6`). Active WIP now **155** `f7c679c` (output editable host tests/unit/docs) and **157** `1577057` (host no-tab docs after `2c487c5` tests/189 + `11f2c56` code) — 2 active, 2 slots open. Swept 156/113 active refs into merged preserve-only baselines in cards 155/157/161-168 and regenerated README rows/conflicts; verified all live/ready cards to `1ff9bb6`; updated active/ready queue and sync note; no new cards needed. Launch next **163** and **166** (named host_prompts split with 157) now; then **162** named host_input split, host_render 161/165/167/168 named function splits/serialize, 164 split. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #82, trich):** main advanced to `082da0d`: **166** done/merged `0ae213e` (logic `current_dir.go`/work-path `~`/`~/` absolute HOME expansion + host open-file/open-dir prompt expansion, test 190; ops `738b423`) and **163** done/merged `d8b2e4c` (profile StoreWindow additive assist/assist_width + launcher bridge read/save/seed + host load, test 189; ops `082da0d`). Active WIP now **155** `a1a24c9` (renumber focused output test 192, docs C-u at-point note) and **157** `9f689f8` (display-key top paging, context-menu click rows, messages/editops full-height rows, test renumber 191) — 2 active, 2 slots open. Swept 163/166 active refs to merged baselines in cards 155/157/161/162/164/165/167/168 and regenerated README rows/conflicts; verified live/ready cards to `082da0d`; updated active/ready queue/sync note; no new cards needed. Launch next **161** and **162** with named host_render/host_input/commands splits (or **162 + 164** for palette-disjoint), then 165/167/168 named splits/serialize, 164 split. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #82b, trich):** lead launched **161** modeline basename (`agent/trich-todo-161-modeline-basename`, WIP `193dc31` after `0dead11` on main `193dc31`); active now 155 `a1a24c9`, 157 `9f689f8`, 161 `193dc31` — 3 active, 1 slot open. README row 161/active block/ready queue updated; ready 162/164/165/167/168. Launch next **162** (named host_input/commands split) or **164** (palette files disjoint + named active-line/cursor split), then 165/167/168 named splits/serialize.

**Planner sync (2026-12-25 #83, trich):** main advanced to `2c044c6`: **168** done/merged `48aebf9` (shared close-x glyph window/modeline/Dir, focused 195; ops `1a48d1f`), **161** done/merged `193dc31` (modeline left basename only, test 191; ops `b36e48b`), **155** done/merged `b857e45` (host output editable buffers/tests rebase, test 192; ops `2c044c6`). Lead launched **162** WIP `710949f` (centralized global key/chord routing), **164** WIP `bfb46ae` (palette/orange active-line/cursor + editops/196 probes), **165** WIP `e39a5d8` (modeline uniform fill, test 197); **157** WIP `155c4f9` (no-tab test 193/rows/PPM adaptations) — 4 active slots full. Swept 155/161/168 active refs into merged baselines and refreshed 157/162/164/165 conflict/Parallel-safe fields plus 167 vs active host_render/host_input splits; README rows/active/ready queue/sync note updated; verified live/ready cards to `2c044c6`; no new cards needed (only ready card 167). Launch next **167** with named host_render split or serialize when a slot frees. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #84, trich):** main advanced to `457eeab`: **164** done/merged `72b15eb` (palette cursor/active_line = gutter_active_fg orange all 4 palettes, active_line_dim 40% orange over bg, probes 196; ops `aa7bcb7`), **165** done/merged `8c17e40` (`host_draw_modeline_row` uniform status_bg fill, bottom border removed; test 197; ops `5d1206d`), **162** done/merged `ee3fc7f` (centralized global key/chord routing + focused test 194 precedence docs; ops `457eeab`). Lead launched **167** column indicator WIP `dd9cc7e` (`agent/trich-todo-167-column-indicator`, overlay geometry/draw/hash/log WIP); **157** WIP advanced `3bc6c48` (no-tab geometry/paging/cursor-probe adaptations) — 2 active, 2 slots open. Swept 162/164/165 active refs into merged baselines in cards 157/167 and regenerated README rows/conflicts; verified live cards to `457eeab`; updated active/ready queue (no ready queued cards) and sync note; no new cards (no new verified owner feedback; adding unverified cards would duplicate parking-lot speculation). Next: wait for 157/167 results or new owner feedback; lead can fill open slots from new verified owner feedback. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #85, trich):** main advanced to `5a92467`: **167** done/merged `f797391` (column indicator overlay geometry/service/local draw/scene-hash/log helpers + focused test 198/docs; ops `5a92467`). Active WIP **157** advanced `a732f93` (`05ce557` host no-tab removal/tests/docs + `151bad7`..`a732f93` 156 single-area pane-id/context-menu/output/close-buffer/messages/syntax adaptations) — 1 active, 3 slots open. Swept 167 active refs into merged baseline in card 157/README row; verified 157 to `5a92467`; updated active/ready queue (no ready queued cards) and sync note; no new cards (no new verified owner feedback). Next: wait for 157 or new owner feedback; lead can fill 3 open slots from new verified owner feedback. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #86, trich):** main unchanged at `a99c529`; active WIP **157** advanced `0090548` (pane-edge scroll reset determinism, windowed multipane focus expectations, code/syntax single-area adaptations, exclude merged 167 column overlay from dark core light-bg probe after `a4ee198`..`0090548`) — 1 active, 3 slots open. Refresh 157 WIP hash/Verified `a99c529`; README row/active/ready queue and sync note updated; no ready queued cards, no new cards (no new verified owner feedback). Next: wait for 157 or new owner feedback; lead can fill 3 open slots from new verified owner feedback. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #87, trich):** main unchanged at `62bbf23`; active WIP **157** advanced `d26ce47` (code-click pane IDs/top scrollbar old row, touch-scroll bounds no-tab extra content row, reset persisted 156 split before middle-click geometry phase, pin @home fixture mtimes, code Enter pane id after `06ef588`..`d26ce47`) — 1 active, 3 slots open. Refresh 157 WIP/Verified `62bbf23`; README row/active/ready queue and sync note updated; no ready queued cards, no new cards (no new verified owner feedback). Next: wait for 157 or new owner feedback.

**Planner sync (2026-12-25 #88, trich):** main unchanged at `259556a`; active WIP **157** advanced `b16f195` (pane-resize fixture IDs, About max scroll split rows, fling reverse pane logs, unified code pane id, touch axis scroll bound, Dir key test mtimes after `72b214a`..`b16f195`) — 1 active, 3 slots open. Refresh 157 WIP/Verified `259556a`; README row/active/ready queue and sync note updated; no ready queued cards, no new cards (no new verified owner feedback). Next: wait for 157 or new owner feedback.

**Planner sync (2026-12-25 #89, trich):** main advanced to `83746db`: **157** done/merged `88acaa4` (host no-tab removal/tests/docs, 19 commits rebased onto `b565d22`; ops `1b359a1` marked done + tiers manifest 209/159) and m4/m5 workflow fixture adaptations `2ca32f1`..`83746db` (single-area no-tab layout/current pane command set, remove tab-next step, Dir intermix sort selection, restore pane count 3). No active workers (0 active, 4 slots free); queue clear — all owner-feedback cards 161-168 done, no ready queued cards. Updated 157 Verified `83746db`, README active/ready queue + sync note; no new cards (no new verified owner feedback). Next: wait for new owner feedback/lead direction; lead can fill all 4 slots once new verified work is filed. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #90, trich):** main unchanged at `6149ae7`; 0 active workers, 4 slots free. Added owner-feedback p1 cards **169-172**: 169 column indicator 0-based `C0` flush left (Bred `bepCol`; current `host_column_indicator_geom` clamps to >=1 and callers pass `col0 + 1`), 170 editable modeline dir link per-segment click opens that directory (Bred `makeMlDir` spans `data-path`/`open link`; native modeline draws single tail-fitted text, only close/pane hit handling exists), 171 initial window presentation can look hung/blank until GNOME workspace switch (audit startup xdg configure/ack, first attach/commit/damage/flush/roundtrip, frame callbacks/pending gating, mapped/redraw ordering), 172 close x icons regular text color like Bred `.bred-close > img filter-clr-text` (current window/modeline/Dir close all pass `pal->syntax[SYN_ERROR]`; red reserved for errors). README rows 169-172/active/ready queue/sync #90 updated; new cards verified `6149ae7` with named splits + Parallel-safe lists. Launch all four with named splits (or serialize 171/172 host_platform/close-color overlap). Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-25 #91, trich):** main advanced to `c5a31e6`: **172** done/merged `49c7234` (window close `text_dim`, modeline/Dir close focused `text_emph`/unfocused regular text color, no `SYN_ERROR`; ops `c5a31e6`) and `44494c3` code-session per-buffer container create model selection. Lead launched **169** WIP `7edba53` (column indicator 0-based `C0` flush left) and **171** WIP `2d4d49e` (xdg configure ack gating/post-map first-expose present `c5b6820` + deterministic startup presentation test 200/GNOME checklist); **170** branch pre-created at base `922271a` with no WIP commits yet. Swept 172 active refs into merged baselines in 169/170/171 and regenerated README rows/conflicts; updated active/ready queue and sync note; verified 169/170/171 `c5a31e6`; no new cards. 2 active WIP + 1 pre-created branch, no ready queued cards. Next: wait for 169/170/171 results or new owner feedback. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-26 #92, trich):** main advanced to `b3acdc1`: **169** done/merged `2f79efc` (column indicator 0-based C0 flush left, 075 probe/test updates; ops `70758ef`), **170** done/merged `7928111` (editable/core modeline right-dir per-segment clickable home-shortened path segments; ops `b3acdc1`). Active WIP **171** advanced `bc2c612` (deterministic startup presentation logs across latency/run comparisons after `c5b6820` xdg configure ack gating/post-map present and `2d4d49e` test 200/GNOME checklist) — 1 active, 3 slots free. Swept 169/170 active refs into merged baselines in 171/README; verified 171 to `b3acdc1`; updated active/ready queue (no ready queued cards) and sync note; no new cards (no new verified owner feedback). Next: wait for 171 or new owner feedback; lead can fill 3 open slots from new verified owner feedback. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-26 #93, trich):** main advanced to `1c67456`: **171** done/merged `03a9943` (xdg configure ack gating + post-map first-expose present `88098a4`, deterministic startup test 200/GNOME checklist `36d567c`, deterministic startup logs `03a9943`; ops `1c67456` marked done, integrated startup docs, refreshed tiers 200 211/161). 0 active workers, 4 slots free; queue clear — cards 169-172 all done, no ready queued cards. Updated 171 Verified `1c67456`; README active/ready queue + sync note updated; no new cards (no new verified owner feedback). Next: wait for new owner feedback/lead direction; all 4 slots available. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

**Planner sync (2026-12-26 #94, trich):** main `aa89407` (no active workers, 4 slots free; queue clear since #93). Added owner-request p1 card **173** `Test Buf` (native equivalent of Bred `js/bred.mjs initTest`/`css/test-buffer.css` Test Buffer): register builtin surface `test-buf` titled `Test Buf` + command `test buf` (no default key), render native rich sections (bordered intro/list, hover circle, nested DIV/JS adaptation, resizable view-state box, click-to-change move, thinking icons, light/dark Design controls with palette/theme swatches, Color Picker lines, A-Z alphabet, The End) with click/hover/resize/Dir-nav actions, split-shared state, core/service coverage, focused test 201, README/TEST-COVERAGE/PROTOCOL; exact service/host-render/host-input section ownership annotated for optional splitting. README row 173/active/ready queue/sync #94 updated; no other new cards. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 058/062/063 security/safe-action boundaries, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Conflict and serialization rules

### Authoritative conflict taxonomy (applies to all current/queued/ready cards)

*Updated 2026-12-24 per investigator feedback: shared-file breadth is not a hard conflict.*

- **Priority order = launch order, not a global barrier.** When a worker slot
  (4 max total) is free, launch the highest-priority eligible `ready` card
  first, then fill remaining slots with other ready cards whose **production
  code files are disjoint**. A broad top-priority card (e.g. 070/118) must
  not leave slots idle while disjoint cards can run.
- **Hard deps:** unmet card dependency or owner decision (`blocked on`,
  `after X` for final gate). Do not launch that portion until satisfied.
- **Hard file conflict:** only when two cards will edit the **same file in the
  same area/functions/tests** and cannot merge cleanly. Wait for the other to
  merge or assign explicit ownership. Do not use this label for mere shared-file
  breadth across unrelated sections.
- **Split required (not a launch blocker once lead assigns ownership):** cards
  touching different sections/functions of a large file (`host_commands.c`,
  `host_input.c`, `host_render.c`, `service.go`, `restore.go`, etc.) name the
  owned sections/functions/column hunks per card; the lead can launch them in
  parallel with that explicit split. Otherwise serialize.
- **Doc-only coordination — never a launch blocker:** shared `README.md`,
  `PROTOCOL.md`, `test.sh`, `TEST-COVERAGE`, test-numbering references,
  timing/bench docs, and test-hunk numbering. The worker leaves shared docs/
  shared test hunks untouched or marks its hunk; the lead integrates wording
  at merge. This includes `logic-go/test.sh` and `host-wayland/test-headless.sh`
  docs/runner numbering unless a card changes actual assertions/runner logic
  in the same function.
- **Stale sweep rule:** on every merge/status change, rewrite/remove conflict
  references to merged cards (e.g. 069/100/102), update dependency rows when a
  blocker lands (070 after 066-069), align README statuses with lead launches,
  and add/refresh a short **`Parallel-safe with:`** field listing cards whose
  production code files are disjoint.
- Card `Conflicts:` fields are authoritative over old sync notes below.
  Historical notes that say broad "serialize" without naming a shared editable
  source/test/script function should be read as doc-only coordination or
  split-required with named ownership; entries below are historical planner
  sync logs kept for traceability.

Historical notes (pre-taxonomy):
`host-wayland/wayland-host.c` and `test-headless.sh` are currently
single shared files. Until 001 and 002 land:

- Prefer parallel work from cards with disjoint files: **008** (logic-go only)
  can run alongside a host card.
- Run at most **one** host-wayland card at a time, or accept manual conflict
  resolution on `wayland-host.c`, `test-headless.sh`, and `README.md`.
- 001 and 002 require **no active host-wayland worker**; let the current host
  queue merge first. Do 001 before 002.
- After 002 lands, update later cards' `Touches` to the new module names; the
  briefs name current symbols/functions so they stay searchable.
- **009-012 + 025 (interactive latency workstream):** run 009 first to capture
  the baseline (scale 2, long Code-transcript streaming background, logging
  cost, legacy/windowed modes) and the committed `bench/build-loop.mjs` D12
  rebuild pass/fail check (currently only `syntax/acceptance_check.sh` has a
  hard build-budget gate). Then 010 (host renderer/build/logging) must pass
  that check with the optimized default flags and can run in parallel with 025
  (logic-go external/Code snapshot caches + publish coalescing) since they are
  mostly host vs logic-go disjoint; 011 (Dir hot
  path + bounded windowed listing + launcher windowed default) follows or
  serializes its logic-go `views.go`/`service.go` changes with 025; 012 (input
  pipeline/seq) starts after 009 and after the lead confirms the seq/retry/
  protocol direction, serializing host input files with 010 and logic-go
  service files with 011/025. If 001/002 are not landed, treat all host-touching
  cards as serialized on `wayland-host.c`. None of 009-012/025 should edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; the lead records the latency budget/
  decision and runs the post-merge gates.
- **013-018 (pointer / prompt / Code cockpit / keymap):** all host-wayland
  cards serialize on `wayland-host.c`; prefer 013 first (editable selection),
  016 can run alongside a host card only with logic-go serialization (011/012
  first if those are in flight). 018 touches core/slice so coordinate with
  011/012; the globalkeys port is now merged (`696aaac72`), so 018 lands after
  `C-o`/goto-line keys. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **019-024 (editor reliability / workflow parity):** 019 (file watch) and 020
  (Enter/newline) are p1; 021/022 are p2. Host `wayland-host.c` cards serialize
  with any active UI work; 019/020/021/022/023/024 coordinate on logic-go
  `service.go`/`views.go`/save/restore. 023 and 024 share lifecycle/prompt
  paths and should run in sequence (or be merged with care); 019's
  `file_changed_on_disk` error/overwrite prompt is consumed by 023/024 when it
  lands. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **026-027 (Assist sidebar):** 026 is the shell/basic summary and should land
  before 027 (mode extras/actions). Both serialize on `wayland-host.c` with all
  host cards and active lead UI work; coordinate sidebar clicks with 013/014/017,
  width/drag with 022, Code fields with 016, and any additive snapshot fields
  with 011/012/016/025. `e7c4e028f` cleaned the top-bar status display and added
  topbar click-to-execute; `4c8be5f11` added say/yell/messages — 026 must keep
  all of that and not reintroduce verbose telemetry into the top bar. None edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

- **028-033, 088 (performance maintenance/interactivity):** 028 is
  measurement/docs only and can run alongside everything. 029 touches
  `bin/trich*` and optionally additive `bench/bench.mjs`. 030 serializes
  on host-wayland files with any host card; 031 and 032 serialize on logic-go
  source (`032` is a package split, so keep it isolated from 031 or land
  sequentially). **033 is raised to p0 owner priority (2026-12-23) — next
  possible slot**: owner and performance investigator found test speed is
  blocked by it. It was not formally superseded; it stayed queued while p0/p1
  paths, owner feedback, and active host/logic workers took precedence, and
  adjacent pieces landed piecemeal (001 split, 054 wrappers, 042 m5 time bump,
  418 heavy lock, 057 build-loop capture) without delivering 033's timing
  baseline, bounded parallelism, top-level-script integration, capture dedup,
  or sleep/flake reduction (now split into 033 phase 1 + 088 phase 2). **033**
  merged `2656c26d3` + follow-up `fe4096282` (phase 1 test throughput complete:
  top-level host scripts integrated, host/logic/m5 per-stage timing JSON/docs,
  capture dedup/bench timing schema/budgets/selftest, editops watcher settle,
  watch-scope quiet assertion fix; includes merged 082 `b6de3f95b` and bench
  README count alignment; 075 merged `2241296d3` path policy is baseline) and
  **088** merged `de22e2685` (phase 2 complete: bounded logic-go stage
  concurrency 54/54 jobs3 46 s warm, shared/private Weston + parallel editops
  69/69 jobs3 122 s vs default 295 s, 078/118 repeats PASS, docs/timing JSON;
  remaining fast-subset/persistent-fixture work deferred to 089-091). **083**
  is done/merged `2734c95ec` (declarative init.json schema/loader + migration
  converter + legacy policy, batched setMany/zero-write steady state, docs/
  checks); **084 is done/merged `6a9050315`** (JSON `trich-profile-store/v1`
  profile/global store + Node tools + Go stdlib reader/writer/option-schema
  parity, migration, tests/docs). **085 is done/merged `fdbc7a512`** (Go stdlib
  launcher + thin no-Node POSIX bin wrapper; full parity/tests/checks/docs PASS;
  086 merged `148865b85` recaptured/measured it at clean `6f1a8fdae`); **086 is
  done/merged `148865b85`** (init-config harness/m4-m5 doctor migration/clean
  artifacts/budgets/selftest 42/42; completed 092); **048 is done/merged `f43c8e240`**
  (host code-new mount checklist + Go container default; real Docker M5-T5
  owner/host blocked); **094 is done/merged `391eee083`** (Go global-read
  parent-dir security parity); **089 `9c06aa535`**, **090 `c93f26085`**, **091
  `ff520e6ad`**, **093 `e82d559f9`**, **095 `e414f5a26`**, **096 `7f37d6777`**,
  **097 `97f9edd59`** are done/merged. Active workers are **059** WIP
  `ebbaa6a4b` (logic-go processes) and **036** active base `621c6b9a1` (host
  pending key prefix, disjoint); ready cards 037/038/039/047/066/076-078/087
  have hard file conflicts with their shared files. Preserve 033 timing schema/
  043 comparator/056/057/082/086/088/091 provenance, 089/090 tier harness and
  418d nested heavy-lock; keep assertion/canonical coverage identical.
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; report proposed
  budgets/decisions to the lead.
- **034-040 (owner dogfood feedback 2026-12-22):** all host-touching cards
  serialize on host render/input/special/command files and active UI work; 034
  and 037 also serialize logic-go layout/Dir/restore/protocol; 038 touches man
  service/renderer if style spans are added; 039 adds VC service/protocol and
  host commands/render; 040 extends `host_assist.c` and depends on 039 for
  branch/hash snapshot fields. Recommended order: 034 (tabs per area) first
  unless owner prioritizes 037 (root Dir), 038 (Man colors), 039/040 (VC/
  Assist), or 035/036; 035/036 are host-only and can be sequenced after host
  quiescence. Owner direction 075 supersedes workspace confinement for 035
  path clicks, 037 Dir navigation, and 039 VC path/worktree discovery (attempt
  OS paths; surface structured errors; keep secret/credential redaction).
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **041-043 (review follow-ups after todo 028):** 041 is satisfied/done on
  main `931e152bc` (`0cf3acbf5`; no worker). 042 is p0 and touches host tests
  `030-unified.sh`/`m4/combined-host.sh`/`m5/workflow-host.sh` (073/077/088/091
  already green), serializing with all host cards. 043 merged `4d3657326`
  (green artifacts, comparators, capture helper); its follow-up 082 merged
  `b6de3f95b` (reachable green-main recapture + provenance selftest); later
  bench overlap with 086 serializes with merged 033/082/088. None edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **044-045 (options/opt-store, owner request 2026-12-22):** 044 touches
  launcher/profile files `bin/{trich-profile.mjs,trich-profile-config.mjs,trich}`
  and their checks/docs; serialize with any launcher card and preserve 029's
  fast path/timing; no host-wayland source (overlay stays profile-only). 045
  depends on 044 and adds schema/defaults/types plus scope-aware Options
  overlay UI and bridge; serialize its host files with all host cards
  (030/034-040/042) and keep the profile-config schema additive/backward
  compatible. Neither edits `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, and neither
  adds a secrets reader or stores secrets in opt tables.
- **048 (Trich-style container default, owner request 2026-12-22):** touches
  launcher/logic-go container discovery/mount metadata and host `code-new`
  prompt/render/input; 033/082/075/088 are merged (`2241296d3`, path-attempt
  policy/088 test-runtime baselines), so 048 is queued for the next host slot
  after 088 merged; build on merged 085 `fdbc7a512` Go
  launcher/`bin/trich` wrapper baseline, serialize host tests/README/Makefile with queued 089, and
  `logic-go/test.sh`/Go with queued 090/active 094 and launcher docs with active
  086. Serialize other logic-go files with
  queued 059/066-070, and host files with all host cards
  (030/034-040/042/045/047) and queued 076-078/087. Preserve container mount selection (D25), server candidate/ro
  metadata, mount-ref/restore rules, and existing mount/supervisor safety/token
  checks. Keep `--opencode-url`/fixture as explicit fallback; real
  Docker/provider validation stays M5-T5. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.
- **051-054 (independent non-host tracks, 2026-12-22):** 051 touches only
  `bin/{trich-build.mjs,trich-build-check.sh}`; 052 touches only
  `agent-cli/{agent-cli.mjs,README.md,*-demo.mjs}`; 053 touches only
  `bin/trich-profile-mounts-check.sh`; 054 touches only
  `host-wayland/test-{shell-compile,shell-errors,runline}.sh` and new
  uniquely named `host-wayland/tests/123-125-*.sh` wrappers. These four are
  mutually disjoint and do not edit host source/shared test infra, logic-go,
  launcher/profile files, or bench docs, so each can run as its own parallel
  track alongside 032/042/045/048/049/050 etc. 054 must not edit `tests/080`/`078`/
  `lib.sh`/`run.sh` or 042/048's files; 051/053 must not edit launcher source.
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **046 (review follow-up after todo 029, 2026-12-22):** launcher checks and
  benchmark artifacts only; serialize with 044/045 on launcher files and keep
  bench changes additive with 043/033. Closes freshness coverage for syntax
  deps/archive, protocol XMLs, missing inputs and service inputs, plus
  launcher artifact provenance/path leak/doc hash and secret-redaction gaps.
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **047 (review follow-up after todo 030, 2026-12-22):** host frame
  pipeline/latency files serialize with all host-wayland cards
  (034-040/042/045); bench/LATENCY changes additive with 043/046. Investigates
  the 030 after-table scroll/Dir/cockpit regressions with controlled A/B
  measurement and strengthens pipelined-frame/busy-buffer correctness tests.
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **049 (review follow-up after todo 031, 2026-12-22):** logic-go
  Dir/async/service/home/check files serialize with logic-go cards 032/041/048
  and any active logic-go worker; measurement docs/results coordinate
  additively with 043/046/033. Adds committed before/after responsiveness
  evidence, per-action/deep-tree/stream coverage and routes large `@home` Dir
  reads through the async/bounded path while preserving alias confinement and
  path/token non-leak. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **050 (review follow-up after todo 044, 2026-12-22):** launcher/profile
  files serialize with 044/045/046 and any active launcher card; keeps the
  `--global` CLI/precedence/launch fast path and safety invariants, fixes
  unsafe global-directory detection when `global.db` is absent, and adds
  CLI/config/doctor/status/launch regression coverage without value leaks or
  store creation on reads. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **055 (review follow-up after todo 041, 2026-12-22):** logic-go docs/check
  files serialize with logic-go cards 032/041/048/049 and any active logic-go
  worker; production source only for a confirmed duplicate-view bug. Documents
  split duplication/duplicate-view pane resolution in PROTOCOL/README and adds
  a focused duplicate-view regression matrix across focus/tab/history/scroll/
  close/attention/restore without weakening existing checks. None edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **056 (review follow-up after todo 046, 2026-12-22):** bench docs/results
  only (plus small bench provenance check if needed); coordinate additively
  with 043/033/046 and any active launcher/bench card. Regenerates or corrects
  launcher-029 result provenance to a clean merged commit reachable from
  `main`, keeping 046's freshness coverage, secret redaction/refusal, path
  sanitization and measurements honest. None edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.
- **057 (review follow-up after todo 032, 2026-12-22):** done: merged
  `92c7ad5fb` (bench/docs/provenance-only; root split deferred by lead).
  Landed build-loop anchor/root timing evidence + explicit D12 deferral,
  `bench/check-build-provenance.mjs`, and build-loop artifacts pinned to clean
  reachable `d7346ba32`, preserving 043 comparator hardening/helper, 056
  launcher provenance, and 418d18ff6 shared heavy lock. Queued 082 builds on
  this work rather than duplicating it. None edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.
- **058-064 (built-in `top` process monitor, owner-approved 2026-12-22):**
  058 is docs-only and blocks 059; 059 (logic-go only) blocks 060; 060
  (logic-go + host-wayland + launcher) blocks 061/062; 063 is
  owner-decision-gated and follows 062; 064 closes polish/options/bench/gate.
  One logic-go+host-wayland track: serialize logic-go source with active
  logic-go cards and host UI/test files with all host cards
  (030/034-040/042/045/047/048); launcher passthrough/flag cards serialize
  with 044/045/046/048/050 and preserve the startup fast path; bench
  additive with 043/056. Never read `/proc/<pid>/environ`; cmdline off/
  redacted per 058; no process rows or secrets in restore, traces, logs,
  snapshots, or bench artifacts; host-wide process data denied to default
  container/agent clients; sampling off the serialized loop only while a
  `processes` view exists; no destructive actions before owner policy.
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; lead records 058's
  decision and 063's action policy.
- **079 (review follow-up after todo 045, 2026-12-22):** launcher/profile
  window-state bridge fix plus regression checks; serialize with active
  launcher/profile cards (re-check; 045 merged). Preserves global/profile
  isolation, schema metadata, bridge validation, explicit profile-host
  theme/zoom persistence (M8-T22), and 029 fast-path timing: a normal host
  exit with only a global-layer `core.theme.mode`/`core.fontSize` effective
  value must not create a profile override in `profile.db`. None edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **080 (review follow-up after todo 049, 2026-12-22):** done: merged
  `d0634c2aa` (docs/provenance-only in `logic-go/RESPONSIVENESS.md`). Replaced
  the unreachable pre-rebase worker hash `14f4d05ba` / branch reference for
  the measured "After" source with reachable merged `main` commit(s), verified
  all cited commits are ancestors of `main` and the measured code/check tree
  matches, and kept exact reproducible build/probe commands and honest
  numbers. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **081 (review follow-up after todo 065, 2026-12-22):** docs-only contract
  cleanup in `logic-go/SYMBOLS.md`; **ready now** after 075 merged
  (`2241296d3`; its SYMBOLS path-policy update is on main/baseline). Launch
  081 now after merged 081; merged 033/082/088/083/084/085 `fdbc7a512`
  and active 094 Go store do not edit `SYMBOLS.md`.
  Preserve 075's direction (profile roots are default search roots, not
  allow-lists) plus the approved D27/security/LSP boundary. Fixes the
  contradictory `content_revision` stale rule, scenario-3 gvmd/gvm-libs path
  self-question, remaining drafting `?` asides (`signature` v1 omission,
  references role rank), ambiguous legacy `goto-definition` query_id/counter
  semantics, and verifies named host test numbers/fixture paths against active
  cards. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md` or other todo cards.
- **082 (review follow-up after todo 043, 2026-12-22):** bench results/docs and
  done: merged `b6de3f95b` (recaptured forward perf artifacts at clean
  reachable `ef5dd87d3`, added `bench/check-perf-provenance.mjs` + 28-check
  reachability/negative selftest and path sanitization/docs; 033 follow-up
  `2656c26d3` aligned bench README selftest count). 057 is merged (`92c7ad5fb`):
  preserve `build-loop.mjs`/`check-build-provenance.mjs`/`build-loop-current.json`,
  418d18ff6's shared heavy lock, 043 comparator hardening/CLI, and 056 launcher
  provenance. 086 merged `148865b85` completed post-085 recapture/launcher-init bench at clean `6f1a8fdae` and completed 092; future bench overlap serializes with merged 033/082/088/085 and queued 091/093, and active 048 container/host work. None edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.
- **092 (review follow-up after todo 033/082, 2026-12-23):** bench
  results/docs/provenance only; **partially done on main `5df142ff0`** — all
  five forward artifacts recaptured at reachable `fe4096282` with 033 additive
  schema and `check-perf-provenance.mjs`/`check-build-provenance.mjs`/
  `perf-gate-selftest.mjs` 32/32 restored. 088 merged `de22e2685` changed
  measured harness files afterward, so remaining work requires recapturing all
  five artifacts at a clean reachable post-088 commit and extending
  `measuredHarnessCode` to timing files (`host-wayland/tests/run.sh`,
  `test-headless.sh`, `logic-go/test.sh`, `m5/check.mjs`), aligning README
  additive-schema validation claims, and adding explicit phase-1 before/after
  target-progress evidence (full m5/check ~454.6 s pre-088 misses ≤300 s;
  routine capture dedup; residual bottlenecks for 088/089-091). Serialize
  bench/results/README overlap with merged 086 `148865b85` clean `6f1a8fdae`
  recapture/phase-1 evidence (092 completed via 086), 085 merged `fdbc7a512` Go
  launcher/active 094 Go store/active 048 logic-go README/test.sh/bin overlap,
  and queued 093/089/091, coordinating README timing-table edits with
  086/093/089/091.
  Preserve 033 routine capture, 082/057/056 provenance, 043 comparator, and
  418d lock. None edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.
- **093 (review follow-up after todo 088, 2026-12-23):** committed phase-2
  before/after timing evidence/breakdown/load context/commands, default and
  parallel full-suite PASS proof, 078/118 repeat evidence, fast-subset target
  progress (~79.6 s still misses ≤60 s), and measured m5-perf failure
  disposition under post-088 `m5/check` defaults; docs timing section
  serializes with merged 086 `148865b85` clean `6f1a8fdae` recapture/phase-1 evidence and completed 092, active 048 host/logic README/test.sh overlap, and queued 091; preserve
  all runner/m5 semantics and do not add tight wall gates. None edit
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **083-086 (launcher/init architecture queue, owner direction 2026-12-22):**
  083 defines canonical declarative profile init JSON (`trich-init-input/v1`,
  effective `trich-init/v1` parity, migration/conversion, batched persistence,
  legacy `.mjs` deprecation). **083 is done/merged `2734c95ec`** (declarative
  init.json schema/loader + migration converter + legacy policy, batched
  setMany/zero-write steady state, docs/checks); **084 is done/merged
  `6a9050315`** (JSON `trich-profile-store/v1` profile/global store + Node tools
  + Go stdlib reader/writer/option-schema parity, lossless migration, tests/
  docs). **085 is done/merged `fdbc7a512`** (Go stdlib launcher `cmd/trich`
  + `internal/launcher/*` + thin no-Node POSIX `bin/trich` wrapper; full
  parity/tests/checks/docs PASS, cli_ready 38-60 -> 0.1-0.3 ms, ~2-6x faster
  cold/warm/restore; large cold 72 ms and profile_config >2 ms reported for 086
  budgets). **086 is done/merged `148865b85`** (captured clean at `6f1a8fdae`:
  init-config harness absent/owner-legacy/owner-declarative/large, m4/m5 doctor
  migration, expanded measured-harness coverage, all 5 forward + build-loop-032
  artifacts recaptured clean, before/after docs/owner-ratified 2026-12-23 D9 ≤150/250 ms budgets (`d7afdfcea`, opt-in tracking, revisit after 048/phase-3),
  selftest 42/42; completed 092). **048 is done/merged `f43c8e240`** (`agent/trich-todo-048-
  container-default`, base `148865b85`: Go container default + host code-new
  mount checklist; serialize host tests with 089/087 and logic-go test.sh/README
  with 090/094/095/096). **094 is done/merged `391eee083`** to fix Go `ReadGlobalStore` parent-dir
  security parity and serialize with queued 090/active 048 logic-go README/
  test.sh; **095 `e414f5a26` / 096 `7f37d6777` are done/merged** as 085 review follow-ups for legacy-init
  diagnostics parity and bounded `logs` tail scanning (serialize launcher tests/
  docs with each other and shared logic-go README/test.sh with 094/090/048). 084 unblocks a Go launcher by
  migrating profile/global storage without Node `node:sqlite`:
  logic-go is stdlib-only, CGO_ENABLED=0, GOPROXY=off, so any vendored/cgo
  SQLite path needed explicit lead/owner approval; lead approved the
  recommended dependency-free versioned atomic file store with Go stdlib
  reader/writer, idempotent migration from temp fixtures, locking/atomicity/
  security, option-schema parity, and preserved security/option-layer/CLI
  semantics. 085 adds the Go launcher (standalone or service-binary
  subcommand with no Node in daily spawn tree), ports CLI/status/doctor/stop/
  restart/freshness/service/host/restore/window-bridge/profile-config/security
  behavior, consumes 083/084, preserves timing stage names and D12 direct host
  budgets, and reports before/after launcher gains. 086 rebases/adapts the
  unmerged init-startup harness (`agent/trich-perf-init-config` `5dc6578c0`)
  with corrected owner-shape (22 go/9 bind/10 keyed place)/legacy-vs-declarative/
  large fixtures, records clean reachable before/after results and proposed
  budget updates, and preserves 043/056/057/082 provenance; serialize bench/
  results with merged 033/082/088/085 `fdbc7a512` and queued 091/092/093;
  coordinate Go/Makefile/test.sh additions with active 094 and queued 090
  logic-go cards while preserving merged 085 launcher files (075 merged). None edit personal
  `ext/init/`, live profile/global stores, `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`, or other todo cards.
- **087 (owner prompt-editor direction, 2026-12-22):** prompts must be real
  editors with the same convenience bindings as normal editable buffers, e.g.
  the shell command in buffer prompt. Host-owned prompts currently use a
  hand-written single-line subset; 087 makes editable prompts editor-backed
  with the shared editor keymap/editing semantics (mark/region, copy/cut/yank/
  yank-roll, undo/redo, word/case/transpose, quoted insert, etc.) while
  preserving submit/cancel, history, completion, non-editable pickers/confirms,
  transient non-persistence, and secret/log redaction. 075/033/082/088 merged
  (`2241296d3`/`2656c26d3`/`b6de3f95b`/`de22e2685`; path-attempt policy and
  test-infra baselines). Serialize host prompt/input/commands with all host
  cards and tests/README/Makefile with queued 089 host-test rewrite
  (coordinate/land before major rewrite); if touching logic-go editor
  ops/protocol, serialize with queued logic-go cards and preserve canonical
  contracts/fixtures. None
  edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **097 (container tini/entrypoint reaping follow-up, 2026-12-23):** after
  `7c5ea376b` relies on image `tini` as PID 1 and drops `--init`, every run
  that overrides `--entrypoint` (`bin/codesh --entrypoint bash`;
  `bin/trich-opencode.mjs` `--opencode-bin`/custom-image
  `buildBufferRunArgs`/`buildRunArgs`) loses tini and must restore reaping
  (e.g. add `--init` only on override paths) without double-init on default
  image-entrypoint paths. Outer `bin/codesh`, `test/code-container-limits.mjs`,
  `bin/trich-opencode-check.sh`, and `m5/container-launch*`
  are independent of active 094 and disjoint from 048 except active 048's
  declared `bin/trich-opencode.mjs`/`bin/README.md` ownership (WIP
  has not modified them; lead may split explicitly or land 097 after 048).
  Preserve custom image metadata/resume/argv safety and deterministic
  fake-runtime tests; no host/logic-go/launcher production or canonical-fixture
  changes. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **089-091 (test speed phase 3, owner direction 2026-12-23):** push toward
  incredible speed: **089** host runtime rewrite (in-process/direct C tests +
  persistent Weston/host/service fixtures + split slow `test-editops.sh` etc;
  target host full ≤45–60 s/fast ≤10–15 s), **090** logic-go harness
  conversion (replace Node check processes/per-check services with in-process/
  shared persistent Go tests + minimal E2E; target full ≤30–45 s stretch ≤20 s/
  fast ≤10–15 s), **091** tiering/sharding/30 s fast gate + full ≤2 min target
  with coverage matrix/no silent full-tier skips/lock policy/clean timing
  baseline + enforced opt-in `perf-gate` budget. 088 merged `de22e2685`
  unblocks **089/090 (both ready now)**; 091 design/coverage can start now and
  final gate waits for 089/090. Serialize host tests with 087/all host cards,
  logic-go Go/Makefile/test files with active 094 Go store parity while preserving
  merged 085 `fdbc7a512` launcher files, queued 090, and 075 path-policy
  baseline; bench/results/provenance/schema with merged 033/082/088/086
  `148865b85` clean `6f1a8fdae` recapture and queued 091/093 (092 completed via
  086). 083/084/085/086 merged baselines; 048 done/merged `f43c8e240` base `148865b85`; 094 done/merged `391eee083`;
  mostly disjoint from 089-091 except active 094/queued 090 Go/Makefile/test.sh,
  active 048 host/logic overlap, and queued 091/093 bench docs/results. Preserve 033 timing schema, 043 comparator,
  056/057 provenance, 418d nested heavy-lock, all existing assertions/canonical
  fixtures in full tier, and no production behavior changes; no
  `LEDGER.md`/`STATUS.md`/`DECISIONS.md`, personal init/profile, or other card
  edits.
- **071 (review follow-up after todo 058, 2026-12-22):** docs-only contract
  cleanup in `logic-go/PROCESSES.md`; coordinate wording with any active
  059/060 worker and preserve the approved D26 direction and security/
  visibility boundary. Fixes the restore JSON `processes` vs
  `restoreProcesses` naming conflict, `top open_in:"split"` duplicate-view
  behavior matrix, host test runner number collision (`123` vs active 045),
  undo/redo read-only wording, leftover `processes_required` question,
  additive `hello.surface_kinds`/capability metadata, and abridged payload
  example invariants. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; does
  not edit other todo cards.
- **075 (owner path-policy direction, 2026-12-22):** removes app-level
  workspace/profile-root confinement across native service and host file/Dir
  paths; `--work`/profile roots stay defaults, not security boundaries.
  049/045/043/057 are merged; serialize with queued logic-go/host cards
  059/060/066-070/076-078/081/087 and all host cards. Supersedes
  confinement clauses in 037/048/065-070 and `SYMBOLS.md` (update its
  path-policy/confinement sections here or in 066-070; 081 waits for that
  edit/merge); guides new cards 072/076 docs. Keep container mount selection
  (D25), capability/role checks, token/secret redaction, atomic/no-partial-copy
  behavior, and `@samples`/canonical relative fixtures; coordinate legacy
  C-slice/Go parity. None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; lead
  records the decision.
- **072-074, 076-078 (planner feed-up + owner feedback, 2026-12-22):**
  072 merged `ba5da83ac` and 074 merged `b8d85a334`; 073 is agent-cli-only and
  waits for 059 (071 merged `64bdd6154`) and must preserve 058's host-wide-data
  denial and 063's action gate. 074 remains independent dev-container/tooling
  coverage for any follow-ups (new root tests plus `trich-opencode-check.sh`/
  `m5/container-launch-check.mjs`; keep 048's candidate/default-mount work
  intact and do not require a real container runtime). 076 is a host+logic-go
  markdown viewer track: 075 is merged (`2241296d3`, path-attempt policy
  baseline); serialize overlapping host/logic-go files with all host/logic
  cards and tests/README/test.sh with merged 089/090 (host/logic test
  infrastructure; 045/049/088 merged), coordinate styled-span rendering with 038 and new
  view-kind/restore plumbing with 059/061; preserve canonical fixtures and
  sample/edit/save behavior. 077 (Makefile highlighting window stability) and
  078 (CSS syntax library + host highlighting) are host/syntax tracks: serialize
  host overlap with each other and all host cards, and README/tests/Makefile
  with queued 089; syntax-library changes coordinate D22 provenance/acceptance;
  076 fenced-code styling should coordinate with 077/078 if it lands first.
  None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.
- **065-070 (symbol navigation, owner-approved 2026-12-22):** 065 merged
  `bc21e1fec` (`SYMBOLS.md` + D27); 075 merged `2241296d3`; 081 merged
  `43953c0c6` (`SYMBOLS.md` contract cleanup) so 066-069's 081 dependency is
  satisfied;
  066 then 067 then 068 are one logic-go/host/agent-cli track (serialize
  logic-go source/host UI with other logic-go/host cards, merged 089/090
  test.sh/host-test-runner/README overlap, agent-cli with merged
  052/072, launcher/opt with 044/045/046/048/050, syntax changes with D22
  acceptance); 069 depends on 067/068 and 065's LSP boundary and must preserve
  default-deny LSP/caps/process-spawn/startup budgets with no unapproved
  `CGO_ENABLED`/process-model change; 070 closes options/bench/docs/full gate
  and the omnisearch handoff.
  Preserve symlink/secret safety rules and existing `goto-definition`/`A-g d`
  legacy behavior for single targets; owner direction 075 supersedes workspace
  path confinement, so configured profile `roots` across work/dependency repos
  (gvmd + gvm-libs) are default search roots, not security allow-lists, and
  absolute/`..`/symlink paths are attempted (normal OS/structured errors when
  denied). None edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`; lead records 065's
  decision.

## Host test pattern after 001 (test time + card acceptance)

`host-wayland/test-headless.sh` is monolithic (~22.5k lines) and
`make -C host-wayland check` also runs the other host `test-*.sh`
scripts; a full check is no longer a ~10 s feedback loop. Card 001 splits it
into feature scripts under `host-wayland/tests/` with shared helpers and a
runner supporting `--list`, `--only`, per-script timeout (`TRICH_HOST_TEST_TIMEOUT`
or equivalent), per-script timing + `--json`, optional fast subset for heavy
stress scripts, and bounded `--jobs 2|3` parallel runs (scripts own temp dirs/
Weston/cleanup). `./test-headless.sh` no-args and `make check` still run the
full suite once.

- **Worker acceptance (supersedes "make check passes twice" in host cards):**
  after 001, run the affected feature script(s) under `host-wayland/tests/`
  (twice for new/flaky assertions/sections) and `make -C host-wayland
  check` once for host-global changes; before 001 use the focused
  `test-headless.sh` section plus one full `make check`. Report the runner's
  per-script/total timing and JSON path. Do not run the full suite twice per
  card.
- **Lead/merge gate:** map touched files to affected feature scripts and run
  those on each merge; run the full host suite (`make -C host-wayland check`,
  with runner timing JSON) once per round/landing, and the full
  `m5/check.mjs --with-workflow` gate at milestones. Heavy/stress scripts may
  be excluded only via the documented fast-subset flag for focused/per-merge
  runs; full runs include everything.
- **Test-time gates:** per-script timeout is a hard anti-hang bound (fail fast
  with script name/log); record per-script wall ms + total in baseline JSON.
  Set a generous full-suite/focused-script regression budget in the lead gate
  from the measured baseline (environment-overridable for slow shared hosts);
  fail on gross regression rather than tight per-run wall times. Do **not** add
  tight wall-clock assertions to default `make check` or commit hooks (host
  load makes those flaky). Slow/hung sections should be visible per script; a
  full host check taking ~15 min is not acceptable baseline behavior — find
  the timed-out/hung script with the runner timing output first.

## Fast/full test gate commands (after 091)

- Worker fast gate: `node bench/test-gate.mjs --fast` (runner-native
  host `--fast` 65/73, logic-go `--fast` 26/54, m5 `--tier fast` 4/11; target
  <=30 s on 8 vCPU). Fast uses `trich-fast-gate.lock` plus shared heavy lock;
  full holds the exclusive heavy lock.
- Lead/merge full gate: `node bench/test-gate.mjs --full`
  (all 73 host = 68 feature + 5 top-level, 54 logic stages, 9 m5 stages with
  logic/host stages explicitly replaced; target <=2 min). JSON artifact via
  `--json PATH`; coverage parity check:
  `node bench/test-coverage.mjs`.
- Provenance/budget checks (opt-in): `node bench/check-perf-provenance.mjs`
  and `node bench/perf-gate-selftest.mjs`; recapture runbook is in
  `bench/README.md`. Committed coverage matrix:
  `bench/TEST-TIERS.md`.

## Active work already in flight (do not duplicate)

Active workers as of planner sync #94 2026-12-26 (main `780b9d6`): **none — 0 active, 4 slots free**. Done: 169-172 and all earlier cards (latest 171 `03a9943`, 170 `7928111`, 169 `2f79efc`, 172 `49c7234`); main also has `780b9d6` per-directory code command + `aa89407` Code prompt/steer anchor + code-session commits after planner sync #93. New owner-request p1 card **173** ready: native `Test Buf` equivalent of Bred Test Buffer (rich UI/widget rendering test buffer).

Owner-feedback ready queue (all p1): **173** native `Test Buf` equivalent of Bred Test Buffer (synthetic rich rendering/widget/palette/interaction test builtin buffer, command `test buf`, no default key binding; service builtin registration + host rich render/input sections annotated for optional splitting). No active workers, 4 slots free: launch 173 with named service/host-render/host-input section ownership. Doc-only README/PROTOCOL/test-numbering edits are never launch blockers. Preserve 075 path-attempt policy, C host + Go logic service split, canonical contracts, 085/113 tiers, owner D9 budgets, 058/062/063 security/actions, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

Todos 001-029 are merged (029 merged at `10e225041`,
recorded on main `edb0d7fa4`) and the daily-driver queue is complete. Todo 028
is merged (`e507b04cf`) with its current-main baseline and comparator
committed; the post-split suite baseline failures it surfaced are fixed in
`0cf3acbf5` (rebased onto current main). Owner dogfood feedback cards 034-040,
options/opt-store 044-045 (merged), review follow-ups 042/043/046-047/049-050/
055-057 (merged where noted), Trich-style container default 048, and independent
tracks 051-054 (merged where noted) remain queued/serialized as above. New work
should start from a new card/owner request rather than relaunching completed
cards. Directly fixed owner feedback from
2026-12-22 (not cards): Dir first-entity selection, inline prompt top-bar
duplication, clean visible prompt labels, goto-line centering, `C-o` split
duplication, y/n Cancel choice, bare top-bar echo messages and dabbrev stale
echo clearing, and the Assist titlebar icon/spacer alignment.

Also recently merged or fixed: todo 022 resizable split panes/frames with
divider drag + persisted ratios (`611146239`; 52/52 logic-go, `121-pane-resize`
twice, full host 60/60 PASS), adopted subsession workers visible in Dir
Assist `Code Sessions` (`89a17f504`), todo 027 Assist sidebar mode
extras/clickable navigation (`2522d23d7`; 120/116 twice, test-keys, full host
PASS), todo 023
safe quit/restart/close guard + save-all
(`f6125674d`; 51/51 logic-go, `119-safe-quit.sh` twice; full host suite PASS
on merged tree), todo 012 input pipeline + seq policy
(`7da3b247d`; ordered input queue + bounded conflict retry, 51/51 logic-go,
`118-input-pipeline.sh` twice, launcher check, full host suite PASS), todo 011
Dir hot path + bounded windowed listing + windowed launcher default
(`7cd195a13`; 5k move payload ~23.7 KB vs ~3.16 MB legacy, 51/51 logic-go,
launcher check PASS, `117-dir-windowed.sh` PASS twice), 093-gutter stale
expectation fixed (`72cb1587d`), todo 025 snapshot hot path (`776e7e521`), todo
026 Assist sidebar shell
(`244e48a58`), cleaned top-bar status display +
topbar click-to-execute (`e7c4e028f`; verbose status detail now log-safe only),
numeric/telemetry clutter cleanup (`3cf81b3f8`), host say/yell/messages,
direct Code feedback and last-tab close safety (`4c8be5f11`), globalkeys port
`C-o`/`A-g d/e/h/l` + goto line + shrug (`696aaac72`, covers todo 004 and keeps
018's `C-x o`/`C-x d` work valid), shrug glyph fallback ツ (`f8a84fdd5`), 008
opencode discovery/attach/diagnostics (`fc3fa2530`), split pane-local special
buffers (`2e51c4197`), y/n prompt inline style (`00bb08f39`), shrug command
(`a1411c9f4`), startup latency cuts (`b6b899d03`), `A-x` pane-local execute UI
(`af9659b48`), `C-x b` switch to buffer (`2120170c0`), `C-x A-b` live from Dir
root cause and `test-keys.sh` real-key/rawkey coverage (`499b28851`),
Options/Samples/Man as normal buffers, cursor scaling, async scroll coalescing,
`n`/`p` list navigation.

## Parking lot (unverified / decision needed)

Not ready to launch; worth checking before writing a card:

- `C-x [` / `C-x ]`: Electron Ed maps these to form-feed `page backward` /
  `page forward`; native maps them to `history back` / `history forward` and
  tests depend on that. Needs a binding decision (and likely a new history key).
- `C-x C-e evaluate line`: Electron implements and calls it `evaluate line`
  (`new Function('return ' + line)` in `js/bred.mjs`, not shell run); native
  has unrelated `run this line` (unbound). Skip unless the owner asks.
- `compare buffers`, `sort lines`, `describe word` (opens a browser): scope is
  unclear; skip unless the owner asks. (`C-h s messages` is now implemented on
  main as `4c8be5f11`.)
- `C-h w` describe word and `describe command` could reuse the execute/help
  surfaces; 006 covers about + describe command, not word/browser lookup.
- JSON/Go `logic-go` work beyond 008 should be checked against current `main`;
  some old M8 briefs were implemented without ledger rows.
- Unsaved quit/close and busy-agent confirmation were verified missing on
  `696aaac72` and are now cards 023/024; do not re-file them. Card 019 covers
  external file changes; 020 covers Enter/newline; 021 covers `A-/`; 022 covers
  resizable splits. Native-next has no Assist sidebar yet; 026/027 cover the
  sidebar shell and mode extras. The old verbose `status:` top-bar display is
  already fixed by `e7c4e028f`, and `C-h s messages` now exists (`4c8be5f11`),
  so do not re-file those.

## Card conventions

- `Priority`: p1 = owner-visible parity/bug, p2 = useful polish/refactor.
- `Status`: `ready` means no unmet hard dependency; the lead may launch it immediately in a free slot (priority order is launch order, not a global barrier). `blocked` names the hard dependency or owner decision; `done` names the merged commit.
- `Touches`: files the worker may edit; anything else needs lead approval.
- `Conflicts`: must distinguish **Hard deps** (unmet dependency / owner decision: do not launch), **Hard file conflicts** (only same editable source/test/script file **and same area/functions/tests**: wait or assign explicit ownership), **Split required** (same large file but different sections/functions: name owned sections/per-card hunks; lead can launch in parallel with explicit split, otherwise serialize), **Doc-only coordination** (README/PROTOCOL/test.sh/TEST-COVERAGE/test-numbering/timing/bench docs: **never** a launch blocker; worker leaves shared docs untouched or lead integrates wording at merge), and **Parallel-safe with** (cards whose production code files are disjoint).
- `Verified against`: main commit when references/touchpoints were checked.
- **Owner direction 2026-12-24 (`A-g` key namespace):** the owner uses `A-g` extensively in their own init; do not add new default `A-g` bindings in cards or code. Existing core Trich `A-g d`/`A-g e`/`A-g h`/`A-g l` stay; new commands should be unbound by default (use A-x/command run/profile/script) or use a non-`A-g` default if a key is required.
  Use function/symbol names in the body, not just line numbers, because the
  files move quickly.
