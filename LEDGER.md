# Ledger

The owner's steering surface. Agents take `ready` rows only; the lead keeps
ownership and status current. Completed M0..M8 task rows are archived
verbatim in `docs/history/ledger-2027-01-01.md`; current M9 rows stay here.
Old task-card files were retired and remain available in git history.

Statuses: `proposed`, `ready`, `active`, `blocked`, `done`, `cut`.

## Milestones

| Milestone | Goal | Gate |
| --- | --- | --- |
| M0 Baseline + harness | Electron profile; oracle driver; text contract v0; scenario runner; trace/replay; bench CLI; status digest | `open-edit-save` recorded and replayed on Electron; cold/warm/restore/rebuild numbers recorded; budgets set from measurements |
| M1 Host vertical slice | Tiny native host + minimal logic layer; text frame emission; open/edit/save/quit; trace | One scenario passes vs oracle; first frame low tens of ms; rebuild/test < 2 s; 3 parallel agents do not stall host; cold fallback works; demo |
| M2 Logic-layer bake-off | Same non-trivial module (search or vc) in Go and TS/QuickJS with same scenarios/traces | Winner chosen by agent iterations, oracle pass rate, build time, runtime hotspots, trace quality; recorded in `DECISIONS.md` |
| M3 Per-context service, warm + agent boundary | Context service owns state independently of windows; protocol envelope/preconditions/subscribe; real agent CLI; per-context socket/token/roles + host client; unified view/layout for editable + external-stream Code views; version-keyed warm/standby; per-instance restore incl. Code/agent + editor layout | 3–4 independent contexts; closing/restarting a window does not kill context or Code/agent containers; agents edit headless and over only their own instance socket/roles; editable and external-stream views share one protocol/layout; mixed versions work; warm/restore measured separately; cold path preserved; time-to-usable-agent-context and time-to-open/edit-file recorded |
| M4 Agent context cockpit dogfood | One native context/window with Code buffers/agents + embedded editing (D18: primary surface is agent workspace; no separate companion editor/cockpit) | Single combined dogfood gate without Electron: Code buffer/session + subagent views, steer/interrupt/answer prompt, jump to file/diff, edit/search/save, return, close/restart window while agent containers stay alive and reopen/reattach Code session + file buffers/layout; D15 single-file slice stays editor substrate/oracle regression; owner uses it for a real task; feedback bugs become scenarios |
| M5 Surface expansion | Grow by ledger rows, scenarios, declarative tables | Every feature has scenario + oracle fixture; budgets hold; Electron Bred untouched until owner decides |
| M6 Cockpit follow-through | Close M4/M5 cockpit gaps: session creation/switching, Code rows, Dir filter/sort/marks, restore fidelity, adapter resilience | Every row has scenario/check evidence; host headless/workflow + logic-go + m4 --with-real gates pass; canonical v0 unchanged |
| M7 Cockpit follow-through | Large-file foundation, windowed view v2, syntax renderer/pilot, launcher/theme/command/pane polish | Host/logic-go/m4 gates pass; canonical v0 contracts/oracle fixtures unchanged; owner decisions recorded |
| M9 Daily-driver loop hygiene | Owner-driven steady state: parallel agents, cheap verification, safe daily use | Each row carries measured evidence; owner feedback is the queue (no fixed feature gate) |

Completed M0..M8 task rows are archived verbatim in
`docs/history/ledger-2027-01-01.md`.

## M9 daily-driver loop hygiene

| ID | Status | Owner | Task | Gate / evidence |
| --- | --- | --- | --- | --- |
| M9-T1 | done | agent/buf-9 | Working-model docs: owner-driven steering, daily-driver cutover, parity tiebreaker, concise-docs/unassigned-agent rules, tunables-by-options rule | `VISION.md`/`AGENTS.md`/`README.md`/`MIGRATION.md` updated; `./bin/trich-dev status --check` ok |
| M9-T2 | done | agent/buf-9 | Ledger/status/tier hygiene: unique M8 task IDs (suffix form), fix broken table pipe, active claim convention, slim status inventory, refresh stale `bench/test-tiers.json` | `LEDGER.md` fixes; `go test -run TestTrichDev .` PASS; `node bench/test-coverage.mjs` PASS full=315 fast=265 (host 234/243, logic 27/61, m5 4/11); `./bin/trich-dev status --check` 0 errors |
| M9-T3 | done | agent/buf-9 | Perf dev-loop: gate baseline + Node-free test-harness conversion slice (Go-native agent-cli client) | Go `logic-go/cmd/trich-agent-cli` + `bin/trich-agent-cli` + `host-wayland/tests/agent-shim.sh` replace `node agent-shim.mjs` in host test and top-level scripts (152 test agent invocations + 9 top-level scripts; zero `node "$AGENT_CLI"` left in host-wayland) plus `--runtime` resolution and conversions of m4/m5 combined/live scripts, `bin/trich-profile-e2e-check.sh` (PASS) and `bin/trich-session-check.sh` (PASS); 102/102 selected agent-script fast run PASS (`total_wall_ms=33916`), `078-m7-tree-sitter.sh` PASS after top-level fix; `--runtime` token/dir validation; remaining `agent-cli.mjs` refs are logic-go reference-semantics checks (`dir-visibility`/`editkeys`/`shell`) and `agent-cli/` demos; Node startup measured 2.45 s/100 invocations (~24.5 ms each); remaining inventory: 271 direct host-test `node` refs (mostly inline JSON assertions), 54 in `logic-go/test.sh` (48 check stages), contracts/oracle/bench kept Node as independent reference; fast-gate baseline recorded (best 13.0 s wall/43.7 s CPU) with unrelated worktree `dir-watch`/`unified-check` stage timing failures noted |
| M9-T4 | done | agent/buf-9 | SQLite ownership decision D28 + history archive | `DECISIONS.md` D28; `docs/history/decisions-notes.md` + `status-2027-01-01.md` |
| M9-T5 | done | agent/buf-9 | Visual tunables: runtime `ui.*` options (chromeIconStroke, closeXRadius, scrollbarScale, confirmMessageScale, confirmButtonScale) with live apply via host_tuning.c; tests assert defaults/apply/clamp | schema Go/JS/fixture parity PASS (`bin/trich-option-schema-parity-check.sh`); host units 4497/0; focused host scripts 180/195/284 PASS |
| M9-T6 | done | agent/buf-9 | Host sanitizer target + crash/restore safety check | `make -C host-wayland san` builds ASan+UBSan binary in `build/san` and runs host units 4497/0 (LSan disabled by default in nested containers; `SAN_ASAN_OPTIONS` override); restore-focused host tests 020/040 PASS |
| M9-T7 | done | agent/buf-9 | Slim STATUS/DECISIONS to living inventory/durable decisions; archive superseded detail | `STATUS.md` 34-line living inventory (was 1687); `DECISIONS.md` 584 lines (was 3954) = D1–D28 + owner directions + open questions; superseded detail in `docs/history/`; status digest PASS |
| M9-T8 | done | agent/buf-3 | Dir `v` / `dir view` Electron Bred parity | host command/table + keymap `v` through Enter-style `dir open replace:true` (no editable flag; dirs navigate, Markdown read-only, text editable); `host-wayland/tests/072-m7-dir-keys.sh`, `100-shrug.sh`, `142-markdown-viewer.sh`, `073-m7-commands.sh`, `084-m8-describe-ui.sh` PASS; host-unit 4497/0; docs GAPS/README/TEST-COVERAGE; merged `7477f5cc` |
| M9-T9 | done | agent/buf-9 | Test flake fixes: dir-watch flat baseline, unified-check manual refresh watcher race, 138-vc parity shell wait | logic-go `dir_watch.go` synchronous immediate baseline for flat listings + `TestDirWatchFlatDeletedBeforeFirstQuickScan`; `unified-check.mjs` `--dir-watch-interval 0` for stdio+socket; `138-vc.sh` `shell-wait 5000` after `C-x v v`; `logic-go/test.sh --only 12,15` PASS; concurrent 32x dir-check/unified-check 0 failures; 30x 138-vc fast-steps + 12x non-fast 0 failures |
| M9-T10 | done | agent/buf-3 | Dir `v` external open fallback for binary files (PDF/images) | classify binary files (known extensions + >64 KiB NUL sample like service `binaryFileAt`) and launch `xdg-open` with Bred `file://` URL instead of service `dir open` `binary_file` refusal, logging `host_dir_external`; `host-wayland/tests/072-m7-dir-keys.sh`, `142-markdown-viewer.sh`, `100-shrug.sh`, `073-m7-commands.sh` PASS; host-unit 4497/0; docs README/GAPS/TEST-COVERAGE; merged `5b33e102` |
| M9-T11 | done | agent/buf-4 | Revert Buffer on a buffer first opened via a symlink path resolves the canonical target (not the stale display `Name`) | `handleRevertBuffer` resolves via `bufferRootRel` (canonical `AbsPath` first, `Name` fallback) matching save/watcher and records the canonical baseline; `TestRevertBufferSymlinkCanonicalTargetWhenLinkGone`, `TestRevertBufferUsesCanonicalTargetNotRetargetedLink`, all `TestRevertBuffer*`/`TestSaveAs*` PASS; `go test .` in `logic-go` PASS (34.2 s); `path-access-check.mjs` fails pre-existing at dir-link-target-outside on main and task branch alike; merged into main |
| M9-T12 | done | agent/buf-5 | New Code Session prompt grows with long text; mount checklist uses columns to preserve all mount rows | Shared `HostCodeNewLayout` governs active draw, pointer hit-testing, peer preview, and page metrics; code-new input cap 8 removed and grows up to available content rows while reserving every mount grid row (header + full column grid) when mounts are active; mount checklist packs equal-width cells into columns (ro suffix/label display width aware), pointer hit-testing maps row+column to item, scroll works by grid rows; render logs add `cols`/`grid_rows`/`cell_cols`/`cell_px`; `129-code-mounts.sh` (3-column pointer + 7-mount 2-col/4-row long-prompt preservation + multi-row pointer), `264-code-new-wrap.sh`, `263-prompt-page-scroll.sh` PASS; focused `201`/`243`/`274`/`275`/`261`/`286`/`111`/`156`/`210`/`245`/`249`/`171` PASS; host-unit 4497/0; host-only |
| M9-T12/no-at | done | agent/buf-6 | Remove virtual alias concept from UI/UX; HOME/samples open as ordinary paths, HOME displays `~` | `logic-go`: removed alias path parsing/roots/guards, `goto-home` opens canonical HOME as ordinary absolute Dir, `samples-open` opens ordinary relative/absolute Dir, header/title HOME shortening (`~`/`~/...`), canonical targets; `go test .` PASS (34.8s), `go test ./...` main/internal packages PASS (pre-existing fixtures/symbols C-source setup failure); `host-wayland/host-unit-tests` 4497/0 PASS; host E2E 020/040/050/060/072/073/089/096/099/116/133/142/148/150/157/160/168/169/172/182/190/199 PASS, `test-keys.sh` PASS, `test-editops.sh` touched phases PASS both modes (pre-existing phase6e scroll_x=3 fails on main and branch); pre-existing logic-go test.sh stages 13 (restore last_agent) and 17 (no-change watcher tick) fail on main and branch; pre-existing `agent-cli/parity-demo.mjs` close-buffer mismatch on main and branch; docs PROTOCOL/README/STATUS/DECISIONS D29 updated; merged into main |
| M9-T13 | active | agent/buf-9 | Architecture steering slice: host/service seam ownership decision, external dependency risk register, gate p50/p95 + flake budget + stats tool, archive closed M0–M8 ledger rows | `DECISIONS.md` D30/D31, `docs/OWNERSHIP.md`, `bench/GATE.md` + `bench/gate-stats.mjs` selftest, `LEDGER.md`/`STATUS.md`/`README.md`, `docs/history/ledger-2027-01-01.md`; `./bin/trich-dev status --check` PASS |

## Retired todo queue

The earlier numbered todo-card queue (001–215) completed and was retired on
2026-12-29; its briefs and the old milestone task cards are available in git
history. No task-card queue is active.

## Backlog (not ready yet)

| ID | Status | Owner | Item |
| --- | --- | --- | --- |
| M1-T3 | proposed | — | Logic-layer bake-off harness/ports (M2) — superseded by M2-T* rows |

## Cut / rejected

- Fresh Rust + heavy crates; custom VM/stack machine/binary source; global shared
  daemon; optimizing code for human maintainability. See `DECISIONS.md`.
