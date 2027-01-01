# Logic-go test harness, tiers, concurrency and coverage (todo 090)

This is the test-harness companion to `README.md` (owned by active 048 during
phase 3; the lead folds the summary below into the README once 048 clears the
file). It documents the converted in-process tests, the retained
process-boundary E2E/timing checks, the `test.sh` tier/selection/timing JSON
interface added for todo 091, and the assertion coverage matrix for all 54
stages.

## Running

```sh
# Full gate (54 stages, every existing assertion; bounded parallel default jobs=6)
logic-go/test.sh --json /tmp/opencode/logic.json

# Historical serial order (all 54 stages, jobs=1)
logic-go/test.sh --jobs 1 --json /tmp/opencode/logic-serial.json

# Fast worker subset (documented subset, never replaces full)
logic-go/test.sh --fast --json /tmp/opencode/logic-fast.json

# Focused stages (comma-separated stage numbers/ranges)
logic-go/test.sh --only 5,7,12-14 --json /tmp/opencode/logic-only.json

# Inspect stage ids/tiers without taking the heavy lock
logic-go/test.sh --list
```

`test.sh` still acquires the shared `with-heavy-lock` outer lock for real runs
and re-execs inside it (`TRICH_HEAVY_LOCK_HELD=1`), so nested/full runs stay
deadlock-free and bounded; `--help`/`--list`/argument validation do not take
the lock. `--jobs` accepts 1..8 (env `TRICH_LOGIC_TEST_JOBS`, default 6).
Stage 2 builds/caches `.build/logic-go.test` (with a content-keyed shared
binary cache fallback) and runs the root Go test binary in up to
`min(jobs+3, 8)` shards (6 at the default `jobs=3`), with bounded
`-test.parallel=2` when `jobs>1` (`TRICH_LOGIC_TEST_SHARD_PARALLEL=1..8`
overrides; `jobs=1` stays fully serial) plus `./cmd/... ./internal/...`
concurrently. After a successful run per-test timings are saved to
`.build/logic-go.test.times.json` and used for deterministic balanced shard
assignment; missing, stale or corrupt timing data falls back to alphabetical
round-robin. Each shard's failure output is printed with the failing test names
(no aggregate `go test` hiding). The local test binary is rebuilt when any
`.go`/`go.mod` input is newer.

Timing JSON keeps the 033/043/088 `trich-logic-go-test/v1` schema and adds
additive `mode`, `jobs` and `selected_count` fields; full runs still emit all
54 `stages` rows (`counts.total=54`, `counts.unrun=0`). `--fast`/`--only`
emit rows for the selected stages and set `counts.unrun=54-rows.length`, with
path/token-free stage names.

## Native Apt browser Go tests (`apt_test.go`, stage 2)

`TestAptCapabilitiesRolesAndValidation` covers the `apt` hello capability
request/grant matrix (stdio/socket edit/command vs read-only/no-token),
structured missing/empty/invalid search-term and package validation reasons,
no view/seq mutation on errors, and fixed-argv validation. `TestAptSearchResultViewEnvOutputAndSanitize`
uses fake `apt-cache`/`dpkg`/`sudo` helpers to assert exact argv, filtered child
env (no secret/token vars; `LC_ALL=C`/`DEBIAN_FRONTEND=noninteractive`),
ANSI/token sanitization, editable output view title/surface/point/canonical
stability, and same-surface reuse. `TestAptInfoContentsInstallRemoveArgvAndSplit`
covers info/contents/install/remove titles/argv/output, `open_in:"split"`
placement, and rejection of `shell-run` rerun on apt subjects.
`TestAptTimeoutCancelConflictAndConcurrency` covers process-group timeout,
running duplicate conflict, `shell-interrupt` cancel, and the 4-job cap.
`TestAptRestoreClearsTransientOutput` verifies restore-save omits apt
term/output/token and restored apt views keep only generic surface/title with
cleared transient output and rejected rerun. Host UI coverage is
`host-wayland/tests/232-apt-browser.sh`.

## Native buffer comparison Go tests (`compare_test.go`, stage 2)

`TestCompareOpenDiffHunkMappingAndGoto` covers the `compare` op open title/
kind/modes/line_kinds/line_count/hunk_count, jsdiff-compatible unified patch
rendering, hunk-header source line mapping for `-` (A) / `+` (B) / context (B)
rows, header no-change without seq bump, source text/modified/undo
non-mutation, and point line jumps. `TestCompareIdenticalEmptyAndOtherPane`
covers identical result message/no view/no seq bump, empty-vs-nonempty
insertion/deletion hunk headers and mapping, empty-vs-empty identity, and
`other:true` horizontal split plus next-pane reuse. `TestCompareErrorsCancelNoMutationAndRestore`
covers missing view/not-text-buffer structured errors, bad action, goto on
non-compare, missing source after close-buffer, and restore-save/load rebuilding
the compare patch from source buffer names without persisting diff text.
`TestCompareReadOnlyAndWindowedSurface` covers read-only role denial, windowed
v2 view-range lines, and view-point `read_only_view`. Host UI coverage is
`host-wayland/tests/237-compare-buffers.sh`.

## Native line sorting Go tests (`sortlines_test.go`, stage 2)

`TestSortBufferLinesTrailingEmptyDuplicatesCRLFAndUndo` covers whole-buffer
sorting with/without trailing newline, internal empty lines, duplicate
stability, CRLF preservation, no-op empty/sorted/single-line buffers,
point/mark line-identity mapping, single-step undo/redo, oversize fail-closed,
and no-buffer failure. `TestSortLinesRegionOrientationFallbackAndUndo` covers
marked-region sorting with forward/reverse mark orientation, partial first/last
line replacement, trailing-newline policy, unmarked and mark==point whole-buffer
fallback, no-op region behavior, and undo/redo mapping. `TestSortLinesServiceRolesSurfacesWindowed`
covers legacy/windowed service apply + save bytes, Dir/Code `read_only_view` no
seq mutation, and read-only role `capability_denied`. C/Go byte parity is
`scenarios/examples/sort-lines.scn` (stages 4 and 19), and host coverage is
`host-wayland/tests/242-sort-lines.sh`.

## Native overwrite mode Go tests (`overwrite_test.go`, stage 2)

`TestToggleOverwriteCommandKeyAndSafety` covers `Insert`/`toggle overwrite`
state/effect/diff metadata, no text/point/mark/undo/modified mutation, and
no-buffer failure. `TestOverwriteTypingKeyTypeEOLUndoGrouping` covers single
key and multi-character `type` per-character overwrite, EOL fallback,
`insert-tab`/`insert` commands, and undo/redo grouping. `TestOverwriteUTF8TabsCRLFMarkSelectionNoop`
covers UTF-8 code-point replacement, tabs/CRLF preservation, EOL before CRLF,
inactive mark mapping, forward/reverse/select-all selection replacement,
same-character no-op, and modified/undo safety. `TestOverwriteNewlineAutoIndentPasteAndSelfInsert`
covers Enter/auto-indent and selection Enter, CRLF C-j, paste/yank per-character
overwrite, slash and self-insert-indent overwrite paths.
`TestOverwriteServiceModesSafetySplitsRestore` covers legacy/windowed apply and
view metadata, buffer isolation/persistence across switches, shared split
buffer mode, save, restore non-persistence, Dir/Code `read_only_view`, and
read-only role denial. `TestOverwriteViewMetadataJSONAndOutputBuffer` covers
additive view JSON and output snapshot rollback. C/Go byte parity is
`scenarios/examples/overwrite-mode.scn` (stages 4 and 19), and host coverage is
`host-wayland/tests/243-overwrite-mode.sh`.

## Cuts list service tests (`cuts_test.go`, stage 2)

`TestCutsListNewestFirstNoMutationAndPreviewBounds` drives real `cut-line`
edits to seed the shared kill ring, verifies `cuts` newest-first order,
bounds/preview truncation (UTF-8-safe), no `seq`/canonical state/frame/view
mutation, and role gating. `TestCutsInsertPreservesRingAndHandlesErrors`
verifies `insert-cut` inserts the full entry at point with undo/modified/point
semantics while leaving the ring byte-identical, plus malformed/out-of-range/
stale/read-only/empty error cases with no mutation. `TestCutsRoleGatingAndNoSecretLeak`
covers read-only denial and confirms cut text never enters canonical
state/frame/restore or response audit metadata.

## Harness conversion and fixtures

- **In-process Go service tests (stage 2 + converted stages):** the logic
  package tests drive `newContextService(...).handleLine` over a recording
  `serviceIO` with `t.TempDir()` fixtures; no Node process or service binary
  is spawned per assertion group. 156 existing independent Go tests were
  marked `t.Parallel()` where safe (tests using `t.Setenv` stay serial).
- **Converted standalone checks:**
  - `dir-fileops-check.mjs` (stage 46) → `dir_fileops_acceptance_test.go`
    (`TestDirFileOpsAcceptanceStdioChmodTouchLink`,
    `TestDirFileOpsAcceptanceSocketOpSemantics`). Covers workspace-confined
    chmod octal/symbolic/symlink-target/dir, touch existing file/dir/symlink
    target, link simple/nested relative target/from-to alias/selected target/
    confined dangling link, watcher status and quiet action-refresh baseline,
    stale `base_seq` no-op, invalid/control/missing/loop/root/already_exists
    errors with no seq bump, positive outside path/traversal/absolute
    chmod/touch/link attempts and lexical relative destination symlink,
    read-only `capability_denied` with no tree mutation, token/outside-secret
    non-echo, and the socket phase's Dir op responses/listing link metadata/
    token non-leak. Node `dir-fileops-check.mjs` remains as the parity
    reference (unchanged, no CLI phase); real socket transport auth/modes/
    lifecycle/quit/socket+token cleanup boundary stays covered by stage 7
    (`socket-check.mjs`) and Go `socket_test.go`.
  - `dir-sort-check.mjs` (stage 34) → `dir_sort_acceptance_test.go`
    (`TestDirSortAcceptanceStdioOrderingTogglesValidationCanonical`,
    `TestDirSortAcceptanceReadOnlyConfineRestore`,
    `TestDirSortAcceptanceWatcherPreserveTokens`). Covers default `time-desc`,
    every legacy/explicit sort value with intermingled dirs/files and
    name-ascending tie-breaks, rows/entries parity, legacy alias
    canonicalization, toggle direction semantics, invalid/stale/read-only no
    mutation/seq bump, symlinked-dir OS-target follow, restore-save/reload
    preserving sort+marks, all nine restore sort values/absent legacy default/
    bad sort `listing_sort_default` salvage diagnostic and canonical re-save,
    watcher refresh preserving sort/marks/selection with `invalidation.mode:
    watch` event/rows, canonical state/frame unchanged and parseable canonical
    formatting, and token/secret non-leak across responses/events/state/frame/
    restore. Node `dir-sort-check.mjs` remains as the parity reference; C/Go
    canonical byte parity for the three fixtures stays covered by stage 4
    (and 19), real socket transport/quit runtime cleanup by stage 7, live
    watcher scope/delivery stages 25/30, service-stderr/startup salvage exit
    boundary via in-process `restoreSalvage.summaryLine()` plus canonical
    contract validator fixtures in stages 4/19.
  - `pane-resize-check.mjs` (stage 52) → `pane_resize_acceptance_test.go`
    (`TestPaneResizeAcceptanceVerticalRatioDeltaAddressClamp`,
    `TestPaneResizeAcceptanceHorizontalGeometryClamp`,
    `TestPaneResizeAcceptanceNestedCloseMaxRestoreReadOnly`). Covers default
    vertical/horizontal layout ratios and geometry, split path/pane-edge
    addressing, ratio/delta bounds and clamp, edit/error/stale-conflict
    validation with no mutation/seq bump, close/split/max ratio interactions,
    old/new restore ratio round-trip and invalid restore ratio rejection,
    canonical `.state`/`.frame` unchanged/parseable canonical formatting, and
    read-only `capability_denied` no mutation. Node `pane-resize-check.mjs`
    remains as the parity reference; canonical contract validation fixture
    coverage remains in stages 4/19.
  - `duplicate-view-check.mjs` (stage 54) → `duplicate_view_matrix_test.go`
    (`TestDuplicateViewMatrixEditableFocusTabTargeting`,
    `TestDuplicateViewMatrixHistoryScrollCloseMaxRestore`,
    `TestDuplicateViewMatrixAttentionTargeting`). Covers active-tab showing
    preference, explicit pane+view occurrence errors/no mutation, removed
    tab structural no-ops, per-pane history, view-scroll duplicate targeting,
    pane close/max collapse/focus with no view/buffer loss, attention focus
    across duplicated external Code views, and restore-save/reload preserving
    duplicated layout/tabs/focus/history/scroll plus post-restore targeting.
    Node `duplicate-view-check.mjs` remains as the parity reference; stdio
    close/stderr boundary assertions are covered by the retained transport/
    protocol stages.
  - `query-replace-check.mjs` (stage 33) → `query_replace_test.go`
    (`TestQueryReplaceTwoStepFlowSave`,
    `TestQueryReplaceKeyVariantsAndCancels`,
    `TestQueryReplaceAllDeletionContainsUTF8`,
    `TestQueryReplaceEmptyNoMatchAndStale`,
    `TestQueryReplaceReadOnlyAndNoSecrets`). Covers the two-step A-% flow,
    Space/Delete/Enter/y/n/a/!/c/C-g/Escape/command cancels, replace-all,
    zero-length deletion, replacement-containing-search, UTF-8 byte offsets and
    exact saved bytes, empty/no-match, stale `base_seq` conflict/no mutation,
    read-only denials, and token non-leak in responses/state/view/workspace.
    Canonical `.state`/`.frame`/`.trace` parity for the six fixtures stays
    covered by C/Go scenario parity stages 4 and 19.
  - `save-check.mjs` (stage 45) → existing in-process `save_test.go` /
    `saveas_test.go` / `saveall_test.go` / restore privacy tests
    (`^(TestSave|TestRestoreKillRingClipboardNotPersistedOrLeaked)`): atomic
    mode/CRLF/UTF8/empty/no-temp, symlink/swap/binary/failure injection, role
    and Dir/Code `read_only_view` gating, error path/temp/secret
    sanitization, windowed `content_revision`/`dirty_from_line`/undo, and
    restore-save mode `0600` token/outside-secret privacy.
- **Shared/fast fixture setup:** `service-responsive-check.mjs` and
  `dir-latency-check.mjs` build their large Dir trees with hardlinks from one
  template file (same names/content/counts; ~3x faster fixture creation); the
  deep-tree idle soak in `service-responsive-check.mjs` overlaps the flat-tree
  responsiveness phase in an independent context (same 3 s soak/backoff
  assertions and metrics). The independent 1MiB/edge/socket cases in
  `large-file-check.mjs` overlap in unique root subdirs. Stage 3's compiled C
  baseline is shared via `TRICH_C_BIN` with `scenario-expansion-check.mjs`,
  `dir-sort-check.mjs`, `editor-keymap-check.mjs`, `large-file-check.mjs` and
  `pane-close-check.mjs` (each still compiles its own copy for standalone
  runs); no fixture paths/content/assertions changed.
- **Retained process-boundary E2E/timing checks:** stages that need a real
  binary/socket/stdio/CLI/HTTP boundary, restart/warm-pool lifecycle, or
  wall-clock/soak assertions remain independent scripts (each owns a unique
  temp root and cleans up). Many have in-process Go counterparts already in
  stage 2 (listed in the matrix) that cover the handler logic; the scripts
  retain the boundary/timing assertions.

## Test-only parallel-load robustness (assertions preserved)

- `close_buffer_test.go` waits for queued subscriber event writes to settle
  before snapshotting/checking the exact close-buffer event delta (the async
  writer previously raced under stage concurrency).
- `async_stress_test.go` keeps the timeout/cancel behaviors and assertions,
  but uses a 6 s pid-file observation window and 600 ms timeout requests (vs
  the 120 s/5 s blocked commands) so helper shells/man scripts can start and
  write their pid files under bounded parallel stage load; no production timeout
  or assertion value changed.
- `scenario-expansion-check.mjs` and stage 10 exclude other concurrent checks'
  `trich-service-*` roots from the scenario temp-leak snapshot; random
  `trich-slice-XXXXXX` scenario workspaces are still checked before/after and
  must be cleaned.

## Stage coverage matrix (all 54 stages)

Legend: **Go-inproc** = in-process Go service/unit assertions; **E2E** =
process/socket/stdio/CLI/HTTP boundary check script; **Timing** = wall-clock or
soak bounds; **Serial** = historically timing/order-sensitive (now bounded by
the pool; `--jobs 1` preserves serial order). Every retained `*-check.mjs`
file is unchanged (except `scenario-expansion-check.mjs` excluding concurrent
`trich-service-*` sibling roots from its cleanup snapshot), so every original
assertion remains executed in full mode.

| # | Check / source | Tier | Classification & coverage |
| --- | --- | --- | --- |
| 1 | wrapper on-demand build (`trich-service --help`) | fast | E2E build prerequisite; wrapper build key/launcher baselines unchanged |
| 2 | `go test` root + subpackages | fast | Go-inproc, balanced sharded (up to 8; default 6) with bounded shard parallelism; 221 root tests incl. `TestSlowSubscriberNonBlocking`, `TestViewRowsMatchFrame`, `TestAuditSanitize` |
| 3 | C baseline compile into temp | fast | E2E build prerequisite; no writes under `slice/` |
| 4 | `check_scenario` C/Go byte parity + contracts | full | E2E canonical fixtures (state/frame/trace/stdout/stderr/workspace/contracts), including `sort-lines`, `overwrite-mode` |
| 5 | `protocol-check.mjs` v0 stdio direct-vs-protocol | fast | E2E stdio protocol/error probes/contracts |
| 6 | `protocol-v1-check.mjs` v1 stdio negotiation/subscribe/audit/parity | fast | E2E stdio protocol/roles/canonical parity vs C |
| 7 | `socket-check.mjs` auth/roles/multi-client/slow/lifecycle | fast | E2E Unix socket transport, token/modes, roles, coalescing, SIGTERM |
| 8 | raw v0 stdio transcript parity vs C | fast | E2E stdio parity (35 response lines, trailing/invalid probes) |
| 9 | `oracle-flow.mjs` fields vs C | full | E2E CLI oracle fields vs C baseline |
| 10 | temp workspace cleanup | fast | E2E scenario temp cleanup; ignores concurrent `trich-service-*` roots |
| 11 | `agent-cli/socket-demo.mjs` | full | E2E agent CLI over socket (token/role/conflict/quit) |
| 12 | `unified-check.mjs` surfaces/layout/Code/Dir | fast | E2E stdio+socket surface/layout/Code/Dir; Go `split_parity_test.go`, `code_config_test.go` cover core |
| 13 | `restore-check.mjs` restore/reattach schema/first frame/metrics | full | E2E + Timing median/first-frame bounds, async reattach, isolation; Go `restore_test.go` covers core |
| 14 | `warm-check.mjs` warm pool/isolation/fallback/metrics | full | E2E + Timing pool startup/cold/warm/restore metrics, host-load; Go `warm_test.go` |
| 15 | `dir-check.mjs` watcher/file ops/marks/reveal | fast | E2E stdio+socket Dir; Go `dir_*_test.go`, `parent_reveal_test.go`, `fileops_audit_test.go` |
| 16 | `code-ux-check.mjs` attention/diff/open-file | full | E2E stdio Code/attention/open-file; Go `code_row_actions_test.go`, `code_config_test.go` |
| 17 | `hardening-check.mjs` adversarial/soak | full | E2E + Timing malformed/oversize/slow/watcher soak; Go `async_stress_test.go`, `socket_test.go` |
| 18 | `code-session-check.mjs` create fixture/HTTP | full | E2E stdio + mock HTTP create/auth/errors/restore; Go `code_config_test.go` |
| 19 | `scenario-expansion-check.mjs` expanded C/Go parity | full | E2E C/Go byte parity + contracts/temp cleanup (incl. `sort-lines`, `overwrite-mode`) |
| 20 | `m6/fixture-edge-check.mjs` edge fixture translation | full | E2E fixture replay (two mains/streams/inbox/questions/restore) |
| 21 | `code-row-check.mjs` row cursor/selection/activation | full | E2E stdio Code rows/live stream/read-only; Go `code_row_actions_test.go` |
| 22 | `dir-bulk-check.mjs` marks/bulk ops | fast | E2E stdio+socket bulk marks/rename/delete/copy/restore |
| 23 | `editor-keymap-check.mjs` search/prompt/word motion | full | E2E stdio + C parity; Go `editkeys_test.go`, `editops_test.go`, `newline_indent_test.go` |
| 24 | `restore-state-check.mjs` attention/scroll/listing/fields | full | E2E stdio+socket restore schema/clamps/metadata; Go `restore_test.go` |
| 25 | `dir-watch-scope-check.mjs` pane-attached watcher scope | full | E2E stdio socket-free watcher scope; Go `dir_watch_test.go`, `dir_visibility_test.go` |
| 26 | `contracts/validator-check.mjs` bare `(save)` regression | fast | E2E JS contract validator fixture |
| 27 | `path-access-check.mjs` todo 075 outside path attempts | fast | E2E stdio legacy+v1 outside open/save/Dir/shell/search/goto + token non-leak; Go `fileops_audit_test.go` covers core confinement |
| 28 | `opencode-http-edge-check.mjs` HTTP/SSE resilience | full | E2E stdio + mock HTTP retry/backoff/malformed/redaction; `internal/opencodehttp` tests |
| 29 | `agent-cli/semantic-demo.mjs` code-row/code-session | full | E2E agent CLI semantic ops |
| 30 | `dir-watch-marks-check.mjs` stale-mark pruning | full | E2E stdio+socket watcher/marks; Go `dir_visibility_test.go`, `dir_watch_test.go` |
| 31 | `opencode-event-fidelity-check.mjs` event fidelity | full | E2E stdio/socket + mock HTTP replay/settle/answers |
| 32 | `restore-row-check.mjs` Code row restore/reattach | full | E2E stdio+socket + mock HTTP row preserve/clamp/replay |
| 33 | `query-replace-check.mjs` M7-T4 | fast | **Go-inproc** `query_replace_test.go` (all flow/cancel/UTF-8/stale/RO/secret groups); canonical parity via stages 4/19 |
| 34 | `dir-sort-check.mjs` time/direction sort | fast | **Go-inproc** `dir_sort_acceptance_test.go` (`^TestDirSortAcceptance`); C parity stages 4/19, socket boundary stage 7, watcher stages 25/30 |
| 35 | `pane-close-check.mjs` pane close/max | full | E2E stdio+socket+C parity; Go `pane_resize_test.go`, `split_parity_test.go` |
| 36 | `large-file-check.mjs` 1MiB foundation | full | E2E + Timing large sequence/repeat/undo/socket token/C parity |
| 37 | `windowed-view-check.mjs` windowed v2 | full | E2E + Timing windowed payload/selection/restore bounds; Go `snapshot_hotpath_test.go` |
| 38 | `dir-latency-check.mjs` large-tree nav/watcher latency | full | E2E + Timing p50/max/CPU bounds (huge tree); Go `dir_async_test.go` covers async budgets |
| 39 | `multi-adapter-check.mjs` manifest/routing/restore | full | E2E stdio + mock HTTP multi-adapter isolation/secret non-leak |
| 40 | `audit-fixes-check.mjs` M8-T14 | fast | E2E stdio CLI URL/manifest/discovery/metadata/restore/attention; Go `audit_fixes_test.go`, `internal/opencodehttp` |
| 41 | `shell-check.mjs` shell/compile + interactive shell roles/timeout/restore | full | E2E stdio+socket shell/compile + persistent interactive shell; Go `shell_test.go`, `interactive_shell_test.go`, `runline_test.go`, `shell_errors_test.go` |
| 42 | `container-mount-audit-check.mjs` S2/M8 | fast | E2E Node `bin/trich-mounts.mjs` + `trich-opencode.mjs` privacy audit (JS production modules); Go `container_mount_test.go` |
| 43 | `workspace-search-demo.mjs` | fast | E2E agent CLI search; Go `workspace_search_test.go` |
| 44 | `man-check.mjs` + `agent-cli/man-demo.mjs` | full | E2E stdio+socket+CLI man read; Go `man_test.go` |
| 45 | `save-check.mjs` regular save audit | fast | **Go-inproc** `^(TestSave|TestRestoreKillRingClipboardNotPersistedOrLeaked)` (save/saveas/saveall/restore privacy + windowed revision) |
| 46 | `dir-fileops-check.mjs` chmod/touch/link | fast | **Go-inproc** `dir_fileops_acceptance_test.go` (`^TestDirFileOpsAcceptance`); socket boundary stage 7 |
| 47 | `dir-visibility-check.mjs` hidden/backup visibility | fast | E2E stdio+socket+CLI; Go `dir_visibility_test.go` |
| 48 | `editkeys-check.mjs` Electron-Bred edit keys | fast | E2E stdio+C parity+agent CLI; Go `editkeys_test.go`, `dabbrev_test.go` |
| 49 | `opencode-session-scope-check.mjs` discovery/attach | full | E2E stdio + mock HTTP import limit/attach/diagnostics redaction |
| 50 | `opencode-code-config-check.mjs` code-config catalogs | fast | E2E stdio + mock HTTP auth/redaction/errors + provider-scoped model catalogs; Go `code_config_test.go`, `internal/opencodehttp` |
| 51 | `snapshot-hotpath-check.mjs` view snapshot hot path | fast | E2E + metrics burst/coalesce/revisions; Go `snapshot_hotpath_test.go` |
| 52 | `pane-resize-check.mjs` ratio/addressing/restore | fast | **Go-inproc** `pane_resize_acceptance_test.go` (`^TestPaneResizeAcceptance`) |
| 53 | `service-responsive-check.mjs` responsiveness under load | full | E2E + Timing async Dir/queue/typing/Code stream/idle soaks/large-file; hardlinked fixtures |
| 54 | `duplicate-view-check.mjs` duplicate targeting matrix | fast | **Go-inproc** `duplicate_view_matrix_test.go` (`^TestDuplicateViewMatrix`) |
| 56 | `symbols-check.mjs` tags++ provider (todo 066) | full | E2E stdio multi-root gvmd+gvm-libs/ambiguous/stale invalidation/role denial/legacy parity + cold/warm/invalidation perf; Go `symbols_test.go`, `goto_test.go` |
| 59 | `TestMarkdown*` Go-inproc (todo 076) | full | Go-inproc `markdown_test.go` rendered Markdown parser/renderer (headings/emphasis/code/lists/tasks/quotes/tables/links/autolinks/HTML/math/entities/caps/determinism), service view ops (Dir Enter vs editable, open-file routing, rich/edit read-only roundtrip, links/anchors/external/relative/escape/missing, view-range/view-point, watch reload/delete/recreate, restore path-only load/missing fallback) |
| 60 | `symbol-lsp-check.mjs` opt-in LSP provider (todo 069) | full | E2E stdio+socket+mock stdio JSON-RPC fixture: unconfigured/lazy startup, host-authorized definition/references/workspace-symbol merge/dedupe/`also_from`, didOpen/didChange unsaved overlay, empty/unsupported/deny/crash/hang/missing-command fallback, timeout/cancel/restart-backoff/RSS/idle-stop/process-group/SIGTERM cleanup, outside-root/symlink/absolute attempts, agent default-deny (no spawn) vs host-token socket, env/stderr/secret/path redaction, perf metrics; Go `lsp_test.go` config/validation/URI/status/mock tests; optional `lsp-real-smoke.mjs` clangd |

## Measured results (this worktree, heavy lock held, 8 vCPU)

| Run | Command | Stages | Wall (timing JSON) | Loadavg at start | CPU / max RSS |
| --- | --- | --- | --- | --- | --- |
| Before (serial) | `./test.sh --json ...` (`--jobs 1`) | 54/54 PASS | 162.775 s | ~2–8 (shared lock wait before start) | serial baseline |
| Full default | `./test.sh --json ...` (`--jobs 6`) | 54/54 PASS | **19.728 s** (wall 19.84 s) | 5.23/4.17/3.95 | 377% / 370 MB |
| Full jobs=8 | `./test.sh --jobs 8 --json ...` | 54/54 PASS | 20.656 s (wall 20.74 s) | 7.87/4.90/4.20 | 532% / 368 MB |
| Fast subset | `./test.sh --fast --json ...` | 26/26 PASS (28 unrun) | **7.408 s** (wall 7.47 s) | 6.74/4.80/4.17 | 360% / 265 MB |
| Focused Go | `go test -count=1 ./...` | root+subpackages PASS | 16.17 s root (stage 2 sharded 7.77 s) | 4.67/4.48/4.09 | 81% / 393 MB |

Final `--jobs 6` slowest stages (ms): 53/53 12233, 38/40 12123, 36/40 8700,
2/40 7769, 11/40 6506, 17/40 3814, 13/40 3589, 19/40 3244, 28/40 3219,
41/40 2853. All 54 stages PASS; no stray `trich-service`/test service or
per-run temp dirs remained after runs (only other worktrees' manual services
were present on the shared host).

## Residual bottlenecks

- Stage 2 `go test` (sharded 8-way max, cached test binary): residual is
  per-shard long tests (`TestAsyncStressSocketConcurrentLifecycleCycles`,
  `TestManCapsAndPlainTextParsing`, `TestDirAsyncQueueBound...`) plus
  first-run test-binary link/compile; direct `go test ./...` remains ~16 s
  because tests using `t.Setenv` stay serial (and are not parallelized).
- Stages 53 (~12 s) and 38 (~12 s) remain the longest scripts due to
  deliberate watcher soak and latency samples; stage 36 (~9 s), 2 (~8 s) and
  11 (~6.5 s, Node agent-CLI subprocess startup) are next.
- `--jobs 8` was slightly slower than the default 6 on this host (higher
  contention); default 6 is the documented full-gate setting. More Node
  checks could be ported to in-process Go fixtures (see matrix for retained
  boundary/timing scripts) to reduce the remaining ~100 s CPU sum further.
