# Test tier coverage matrix (todo 091)

Generated from `bench/test-tiers.json` + live runner discovery;
regenerate with `node bench/test-coverage.mjs --matrix` and verify
parity with `node bench/test-coverage.mjs` (CI/lead gate).

## Counts

| Component | Full | Fast worker subset |
| --- | ---: | ---: |
| host-wayland feature scripts | 241 | 237 |
| host-wayland top-level scripts | 5 | 0 |
| logic-go stages | 61 | 27 |
| m5/check stages | 11 | 4 |
| **total mapped entries** | **318** | **268** |

Coverage parity: PASS

## Host-wayland scripts (`tests/NNN-*.sh` + top-level)

| Kind | Script | Tier |
| --- | --- | --- |
| feature | `005-host-inprocess.sh` | fast+full |
| feature | `006-fixture-selftest.sh` | fast+full |
| feature | `010-core-host.sh` | fast+full |
| feature | `020-service-client.sh` | fast+full |
| feature | `030-unified.sh` | fast+full |
| feature | `040-restore.sh` | fast+full |
| feature | `050-m5.sh` | fast+full |
| feature | `060-m6-dir.sh` | fast+full |
| feature | `061-m6-code.sh` | fast+full |
| feature | `062-m6-session-attention.sh` | fast+full |
| feature | `070-m7-touch.sh` | fast+full |
| feature | `071-m7-openfile-zoom.sh` | fast+full |
| feature | `072-m7-dir-keys.sh` | fast+full |
| feature | `073-m7-commands.sh` | fast+full |
| feature | `074-m7-panes.sh` | fast+full |
| feature | `075-m7-theme.sh` | fast+full |
| feature | `076-m7-syntax.sh` | fast+full |
| feature | `077-m7-windowed.sh` | full |
| feature | `078-m7-tree-sitter.sh` | full |
| feature | `080-m8-feedback-close.sh` | fast+full |
| feature | `081-m8-command-filter.sh` | fast+full |
| feature | `082-m8-touch-scroll.sh` | fast+full |
| feature | `083-m8-window-state.sh` | fast+full |
| feature | `084-m8-describe-ui.sh` | fast+full |
| feature | `085-profile-config.sh` | fast+full |
| feature | `086-open-prompts.sh` | fast+full |
| feature | `087-workspace-search.sh` | fast+full |
| feature | `088-man.sh` | fast+full |
| feature | `089-dir-ops.sh` | fast+full |
| feature | `090-edit-keys.sh` | fast+full |
| feature | `091-core-editor.sh` | fast+full |
| feature | `092-modind-cg.sh` | fast+full |
| feature | `093-gutter.sh` | fast+full |
| feature | `094-cursor.sh` | fast+full |
| feature | `095-buffers-modehelp.sh` | fast+full |
| feature | `096-samples-list-nav.sh` | fast+full |
| feature | `097-yn-prompt.sh` | fast+full |
| feature | `098-startup-latency.sh` | fast+full |
| feature | `099-globalkeys.sh` | fast+full |
| feature | `100-shrug.sh` | fast+full |
| feature | `101-messages.sh` | full |
| feature | `102-clean-ui.sh` | fast+full |
| feature | `103-code-config.sh` | fast+full |
| feature | `103-newline-indent.sh` | fast+full |
| feature | `104-about-describe-command.sh` | fast+full |
| feature | `105-file-change-guard.sh` | fast+full |
| feature | `107-pane-edges.sh` | fast+full |
| feature | `108-mouse-selection.sh` | fast+full |
| feature | `109-dabbrev-complete.sh` | fast+full |
| feature | `110-interactive-latency.sh` | fast+full |
| feature | `111-code-prompt-history.sh` | fast+full |
| feature | `112-code-click-rows.sh` | fast+full |
| feature | `113-render-hotpath.sh` | fast+full |
| feature | `114-open-line-dir.sh` | fast+full |
| feature | `115-overlay-clicks.sh` | fast+full |
| feature | `116-assist-sidebar.sh` | fast+full |
| feature | `117-dir-windowed.sh` | fast+full |
| feature | `118-input-pipeline.sh` | fast+full |
| feature | `119-safe-quit.sh` | fast+full |
| feature | `120-assist-extras.sh` | fast+full |
| feature | `121-pane-resize.sh` | fast+full |
| feature | `122-frame-pacing.sh` | fast+full |
| feature | `123-option-scope.sh` | fast+full |
| feature | `126-shell-compile.sh` | fast+full |
| feature | `127-shell-errors.sh` | fast+full |
| feature | `128-shell-runline.sh` | fast+full |
| feature | `129-code-mounts.sh` | fast+full |
| feature | `130-pending-status.sh` | fast+full |
| feature | `131-top-processes.sh` | fast+full |
| feature | `132-top-attribution.sh` | fast+full |
| feature | `133-dir-root.sh` | fast+full |
| feature | `134-makefile-window.sh` | fast+full |
| feature | `135-man-style.sh` | fast+full |
| feature | `136-goto-picker.sh` | fast+full |
| feature | `137-css-syntax.sh` | fast+full |
| feature | `138-vc.sh` | fast+full |
| feature | `139-prompt-editors.sh` | fast+full |
| feature | `140-assist-vc.sh` | fast+full |
| feature | `141-symbol-ux.sh` | fast+full |
| feature | `142-markdown-viewer.sh` | fast+full |
| feature | `143-process-detail-actions.sh` | fast+full |
| feature | `144-vc-equal.sh` | fast+full |
| feature | `145-top-layout-cmdline.sh` | fast+full |
| feature | `146-vc-log.sh` | fast+full |
| feature | `147-middle-primary.sh` | fast+full |
| feature | `148-host-persistent-buffers.sh` | fast+full |
| feature | `150-dir-header.sh` | fast+full |
| feature | `151-touchpad-bounds.sh` | fast+full |
| feature | `153-about-global-init.sh` | fast+full |
| feature | `154-buffer-cwd.sh` | fast+full |
| feature | `155-color-themes.sh` | fast+full |
| feature | `156-code-enter-prompt.sh` | fast+full |
| feature | `157-dir-header-absolute.sh` | fast+full |
| feature | `158-top-followup.sh` | fast+full |
| feature | `160-display-buffer-keys.sh` | fast+full |
| feature | `161-per-pane-modelines.sh` | fast+full |
| feature | `162-profile-go-cwd.sh` | fast+full |
| feature | `163-top-options-polish.sh` | fast+full |
| feature | `164-symbol-polish.sh` | fast+full |
| feature | `165-code-profile-defaults.sh` | fast+full |
| feature | `166-modified-on-disk-popup.sh` | fast+full |
| feature | `167-prompt-panel.sh` | fast+full |
| feature | `168-dir-profile-go.sh` | fast+full |
| feature | `169-dir-numeric-names.sh` | fast+full |
| feature | `171-close-all-buffers.sh` | fast+full |
| feature | `172-goto-trich-cwd.sh` | fast+full |
| feature | `173-dir-size-highlight.sh` | fast+full |
| feature | `174-cancelled-quit-close-buffer.sh` | fast+full |
| feature | `175-docker-ui.sh` | fast+full |
| feature | `176-assist-spacing-headers.sh` | fast+full |
| feature | `177-active-line-color.sh` | fast+full |
| feature | `178-describe-key-ascii.sh` | fast+full |
| feature | `179-clear-on-input.sh` | fast+full |
| feature | `180-ruler-guide.sh` | fast+full |
| feature | `181-first-line-mode.sh` | fast+full |
| feature | `182-dir-pane-edges.sh` | fast+full |
| feature | `183-cu-open-file-at-point.sh` | fast+full |
| feature | `184-context-menu.sh` | fast+full |
| feature | `185-shellrun-pane-reuse.sh` | fast+full |
| feature | `186-spell-word-at-point.sh` | full |
| feature | `187-output-footer-modeline.sh` | fast+full |
| feature | `188-pointer-cursor-reset.sh` | fast+full |
| feature | `189-assist-restart.sh` | fast+full |
| feature | `190-tilde-open-paths.sh` | fast+full |
| feature | `191-modeline-basename.sh` | fast+full |
| feature | `192-output-editable.sh` | fast+full |
| feature | `193-no-tab-host.sh` | fast+full |
| feature | `194-global-keys-everywhere.sh` | fast+full |
| feature | `195-close-x-icon-match.sh` | fast+full |
| feature | `196-active-line-cursor-orange.sh` | fast+full |
| feature | `197-modeline-fill.sh` | fast+full |
| feature | `198-column-indicator.sh` | fast+full |
| feature | `199-modeline-dir-link.sh` | fast+full |
| feature | `200-initial-window-presentation.sh` | fast+full |
| feature | `201-code-per-dir.sh` | fast+full |
| feature | `202-test-buf.sh` | fast+full |
| feature | `203-code-tooltip-meta.sh` | fast+full |
| feature | `204-code-busy-wave.sh` | fast+full |
| feature | `205-code-hscroll-message-anchor.sh` | fast+full |
| feature | `206-code-tool-details.sh` | fast+full |
| feature | `207-code-main-tab.sh` | fast+full |
| feature | `208-code-s-s-stop.sh` | fast+full |
| feature | `209-emoji-fallback.sh` | fast+full |
| feature | `210-most-recent-agent.sh` | fast+full |
| feature | `211-output-end-reveal.sh` | fast+full |
| feature | `212-code-steer-pending.sh` | fast+full |
| feature | `213-code-yes-no.sh` | fast+full |
| feature | `214-pane-divider-always.sh` | fast+full |
| feature | `215-fresh-code-initial-prompt.sh` | fast+full |
| feature | `216-code-thinking-per-buffer.sh` | fast+full |
| feature | `217-code-thinking-restore.sh` | fast+full |
| feature | `218-describe-bindings.sh` | fast+full |
| feature | `219-top-attribution-toggle.sh` | fast+full |
| feature | `220-code-instructions-fold.sh` | fast+full |
| feature | `221-prompt-cp-cn.sh` | fast+full |
| feature | `222-search-buffers-lines.sh` | fast+full |
| feature | `223-calendar.sh` | fast+full |
| feature | `224-code-retry-status.sh` | fast+full |
| feature | `225-code-occurrences.sh` | fast+full |
| feature | `225-code-sessions.sh` | fast+full |
| feature | `225-top-tree.sh` | fast+full |
| feature | `226-buffers-search-as-buffers.sh` | fast+full |
| feature | `227-search-followups.sh` | fast+full |
| feature | `228-prompt-history-persist.sh` | fast+full |
| feature | `229-assist-resize.sh` | fast+full |
| feature | `230-search-bred.sh` | fast+full |
| feature | `231-profile-scoped-bindings.sh` | fast+full |
| feature | `232-apt-browser.sh` | fast+full |
| feature | `232-code-question-ui.sh` | fast+full |
| feature | `233-code-question-record.sh` | fast+full |
| feature | `233-outline-mode.sh` | fast+full |
| feature | `234-vc-bred.sh` | fast+full |
| feature | `235-vc-github.sh` | fast+full |
| feature | `236-keymap14.sh` | fast+full |
| feature | `237-compare-buffers.sh` | fast+full |
| feature | `238-cuts-list.sh` | fast+full |
| feature | `239-shell-interactive.sh` | fast+full |
| feature | `240-editor-command-parity.sh` | fast+full |
| feature | `241-pointer-pane-scroll.sh` | fast+full |
| feature | `241-window-churn.sh` | fast+full |
| feature | `242-sort-lines.sh` | fast+full |
| feature | `243-code-new-buffer.sh` | fast+full |
| feature | `243-code-subagents-filter.sh` | fast+full |
| feature | `243-overwrite-mode.sh` | fast+full |
| feature | `243-prompt-buffer-owned.sh` | fast+full |
| feature | `244-prompt-multiline-wrap.sh` | fast+full |
| feature | `245-attention-focus-row.sh` | fast+full |
| feature | `245-code-sessions-history.sh` | fast+full |
| feature | `246-code-prompt-inset.sh` | fast+full |
| feature | `246-context-pct-unknown-tokens.sh` | fast+full |
| feature | `247-code-compaction-fold.sh` | fast+full |
| feature | `248-code-msg-model-click.sh` | fast+full |
| feature | `249-code-default-options.sh` | fast+full |
| feature | `250-option-string-edit.sh` | fast+full |
| feature | `251-cu-editor-universal.sh` | fast+full |
| feature | `255-list-page-scroll.sh` | fast+full |
| feature | `256-code-new-selection-paste.sh` | fast+full |
| feature | `257-code-sessions-per-dir.sh` | fast+full |
| feature | `258-top-pause.sh` | fast+full |
| feature | `259-hover-command.sh` | fast+full |
| feature | `260-code-sessions-status.sh` | fast+full |
| feature | `261-code-prompt-switch.sh` | fast+full |
| feature | `261-mode-icon-describe.sh` | fast+full |
| feature | `262-code-modeline-dir.sh` | fast+full |
| feature | `263-prompt-page-scroll.sh` | fast+full |
| feature | `264-code-new-wrap.sh` | fast+full |
| feature | `264-code-overview-sessions.sh` | fast+full |
| feature | `265-code-status-model-click.sh` | fast+full |
| feature | `266-code-context-run.sh` | fast+full |
| feature | `266-top-signal.sh` | fast+full |
| feature | `267-code-overview-modeline-dir.sh` | fast+full |
| feature | `267-top-signal-select-first.sh` | fast+full |
| feature | `268-context-menu-mode-order.sh` | fast+full |
| feature | `269-code-view-json.sh` | fast+full |
| feature | `270-buffers-full-width.sh` | fast+full |
| feature | `270-build-generation-indicator.sh` | fast+full |
| feature | `271-code-overview-session-dirs.sh` | fast+full |
| feature | `272-code-overview-close-confirm.sh` | fast+full |
| feature | `273-ctrl-scroll-zoom-topbar-drag.sh` | fast+full |
| feature | `274-code-question.sh` | fast+full |
| feature | `275-code-overview-new-dir.sh` | fast+full |
| feature | `275-prompt-stays-across-panes.sh` | fast+full |
| feature | `276-view-search.sh` | fast+full |
| feature | `277-topbar-options.sh` | fast+full |
| feature | `278-keybindings-search.sh` | fast+full |
| feature | `279-topbar-clock.sh` | fast+full |
| feature | `280-options-search.sh` | fast+full |
| feature | `281-options-all-known.sh` | fast+full |
| feature | `282-code-search-cg.sh` | fast+full |
| feature | `283-searchbar-style.sh` | fast+full |
| feature | `283-topbar-split.sh` | fast+full |
| feature | `284-topbar-attention.sh` | fast+full |
| feature | `285-view-search-exit-recall.sh` | fast+full |
| feature | `286-code-prompt-scrollbar.sh` | fast+full |
| feature | `287-code-remove-from-here.sh` | fast+full |
| feature | `288-code-toggle-keeps-scroll.sh` | fast+full |
| feature | `289-code-assist-subs-fill.sh` | fast+full |
| feature | `290-code-subagents-filter-restore.sh` | fast+full |
| feature | `291-assist-code-sessions-dir.sh` | fast+full |
| feature | `292-code-overview-attention-colors.sh` | fast+full |
| feature | `293-code-overview-attention-dirs.sh` | fast+full |
| toplevel | `test-clipboard.sh` | full |
| toplevel | `test-saveas.sh` | full |
| toplevel | `test-editops-legacy.sh` | full |
| toplevel | `test-editops-windowed.sh` | full |
| toplevel | `test-keys.sh` | full |

## Logic-go stages (`logic-go/test.sh --list`)

| # | Stage id | Tier | Coverage |
| ---: | --- | --- | --- |
| 1 | `1/40` | fast+full | wrapper on-demand build |
| 2 | `2/40` | fast+full | Go unit tests (slow-subscriber nonblocking, view parity, audit sanitize) |
| 3 | `3/40` | fast+full | compile C baseline into temp dir (no writes under slice/) |
| 4 | `4/40` | full | scenario parity vs C baseline + contract checks |
| 5 | `5/40` | fast+full | legacy v0 protocol sessions: direct-vs-protocol canonical output, file/point, error probes |
| 6 | `6/40` | fast+full | protocol v1 context service checks vs C baseline |
| 7 | `7/40` | fast+full | socket transport/auth/roles/multi-client/slow-subscriber/lifecycle checks |
| 8 | `8/40` | fast+full | legacy v0 raw protocol transcript parity vs C baseline |
| 9 | `9/40` | full | oracle-flow fields (open-edit-save, search-forward, open-file-prompt) |
| 10 | `10/40` | fast+full | temp workspace cleanup |
| 11 | `11/40` | full | agent CLI socket demo (headless edit/search/save, token/role, conflict) |
| 12 | `12/40` | fast+full | M3-T6 unified surfaces/layout/Code adapter/Dir checks |
| 13 | `13/40` | full | M3-T5 restore/reattach schema, first frame, async Code/HTTP reattach, isolation, metrics |
| 14 | `14/40` | full | M3-T4 version-keyed warm standby pool, isolation, fallback, cleanup, cold/warm/restore metrics |
| 15 | `15/40` | fast+full | M5-T1 live Dir watcher + file ops/marks/reveal checks |
| 16 | `16/40` | full | M5-T2 Code/subagent attention + diff UX + open-file create checks |
| 17 | `17/40` | full | M5-T7 protocol/socket/watcher/restore adversarial hardening + soak checks |
| 18 | `18/40` | full | M6-T1 code-session create (fixture/HTTP/real-compatible, focus/seq/errors) |
| 19 | `19/40` | full | M6-T12 expanded scenarios + C/Go byte-parity/contracts check |
| 20 | `20/40` | full | M6-T10 edge fixture translation (two mains/streams/inbox/questions/restore) |
| 21 | `21/40` | full | M6-T4 Code external-stream row cursor/selection/activation checks |
| 22 | `22/40` | fast+full | M6-T5 Dir mark consistency + bulk marked operations checks |
| 23 | `23/40` | full | M6-T6 editor keymap search/prompt cursor/word motion checks |
| 24 | `24/40` | full | M6-T7 restore attention cursor/scroll clamp/listing/fields/metadata checks |
| 25 | `25/40` | full | M6-T8 Dir watcher pane-attached scope checks |
| 26 | `26/40` | fast+full | M6-T17 contracts validator bare (save) scenario/trace regression check |
| 27 | `27/40` | fast+full | todo 075 path-access checks for outside-workspace open/save + Dir listing/navigation + root/absolute canonical paths |
| 28 | `28/40` | full | M6-T11 opencode HTTP/SSE adapter resilience edge checks |
| 29 | `29/40` | full | M6-T19 agent CLI semantic code-row/code-session checks |
| 30 | `30/40` | full | M6-T18 Dir watcher stale-mark pruning on out-of-band changes checks |
| 31 | `31/40` | full | M6-T16 opencode event fidelity (info-only/option value/reattach settle/metadata) checks |
| 32 | `32/40` | full | M6-T22 Code external row cursor/selection restore/reattach checks |
| 33 | `33/40` | fast+full | M7-T4 native query-replace (A-%) checks |
| 34 | `34/40` | fast+full | M7-T6 native Dir sort time/direction checks |
| 35 | `35/40` | full | M7-T9 native pane close/max checks |
| 36 | `36/40` | full | M7-T15 service large-file foundation checks |
| 37 | `37/40` | full | M7-T16 windowed view v2 checks |
| 38 | `38/40` | full | Dir default sort/navigation/scroll + large-tree watcher latency checks |
| 39 | `39/40` | full | M8-T6 multi-adapter opencode manifest/routing/restore checks |
| 40 | `40/40` | fast+full | M8-T14 URL validation/redaction, discovery scope, metadata sanitization, restore/attention collisions |
| 41 | `41/40` | full | native shell command in buffer / compile runner, roles, caps, timeout, restore, secrets |
| 42 | `42/42` | fast+full | S2/M8 per-buffer container mount privacy audit checks |
| 43 | `43/43` | fast+full | workspace-search service/agent-cli checks |
| 44 | `44/44` | full | man page read service/socket/agent-cli checks |
| 45 | `45/45` | fast+full | regular editable buffer save audit checks |
| 46 | `46/47` | fast+full | Dir chmod/touch/link metadata and symlink file ops checks |
| 47 | `47/47` | fast+full | Dir hidden/backup visibility defaults/toggles/watcher/restore/agent-cli checks |
| 48 | `48/48` | fast+full | Electron-Bred edit keys/commands (A-d/A-Backspace/A-c/A-l/A-u/A-t/C-x t/A-=/C-A-a/C-A-e) checks |
| 49 | `49/49` | full | opencode session discovery scope + explicit attach + sanitized diagnostics checks |
| 50 | `50/50` | fast+full | code-config agent/model catalogs, switching, status, create-with-model, restore + HTTP auth/redaction/errors checks |
| 51 | `51/51` | fast+full | service view snapshot hot path (long Code transcript, burst coalescing, inactive cache, revisions) |
| 52 | `52/52` | fast+full | native split pane resize ratios/addressing/clamp/close-split-max/restore checks |
| 53 | `53/53` | full | service responsiveness under load (async large Dir nav/queue, watcher idle soak, concurrent Code stream, large-file open) |
| 54 | `54/55` | fast+full | focused duplicate-view targeting matrix (split duplication, removed-tab/history/scroll/pane close-max/attention/restore) |
| 55 | `55/55` | full | todo 059/120 processes surface, procfs sampler, procps layout/cmdline top checks |
| 56 | `56/56` | full | todo 066 tags++ provider: cached async multi-root symbol candidates, host picker service checks |
| 57 | `57/57` | fast+full | todo 039 bounded async VC/Git read service diff/status/log/hunks checks |
| 58 | `58/58` | full | todo 067 live pure-Go syntactic symbol index provider, overlay/watcher/cache, references/workspace-symbol checks |
| 59 | `59/59` | full | todo 076 native markdown parser/render/view/links/restore checks |
| 60 | `60/60` | full | todo 069 opt-in LSP provider mock/security/fallback/lifecycle/perf checks |
| 61 | `61/61` | full | todo 135 bounded host-window docker service op/security checks |

## m5/check stages

| Stage | Tier | Coverage |
| --- | --- | --- |
| `build` | fast+full | build logic-go + host-wayland prerequisites |
| `fixture` | fast+full | M5 cockpit fixture view/diff/attention assertions |
| `logic-go-test` | full | logic-go/test.sh full stage suite |
| `agent-cli-demo` | fast+full | agent-cli demo edit/search/save |
| `agent-cli-socket-demo` | full | agent-cli socket demo token/role/conflict |
| `host-wayland-check` | full | host-wayland make check full host suite |
| `m4-check` | full | m4 deterministic + real-smoke check |
| `contracts` | fast+full | scenario contract check/replay |
| `oracle` | full | oracle fixture static validation (legacy Electron opt-in) |
| `m5-perf` | full | m5 cold/warm/restore perf budgets |
| `m5-workflow` | full | m5 workflow-host.sh |

Full orchestration runs host-wayland (all + top-level), logic-go (all 61) and
m5/check `--skip-logic --skip-host`; the two skipped m5 stages are replaced by
the orchestrator `logic-go` / `host-wayland` full stages (no silent skips).
Fast orchestration overlaps manifest host fast scripts (237/246), logic `--fast` (27/61),
and m5 `--tier fast` (4/11); all other stages are listed under `skipped` in the
gate JSON. Lock: full = exclusive outer heavy lock; fast = fast-gate lock +
shared heavy lock (serialized fast, excludes/waits for full).

## Commands, JSON and runbook (todo 091)

```sh
# Worker fast gate (documented subset; <=30s target, lock wait reported separately)
node bench/test-gate.mjs --fast --json /tmp/opencode/test-gate-fast.json

# Lead/round/landing full all-coverage gate (no silent skips; one outer heavy lock)
node bench/test-gate.mjs --full --json /tmp/opencode/test-gate-full.json

# Coverage parity (fails if any runner test/stage/tier drifts from manifest)
node bench/test-coverage.mjs
node bench/test-coverage.mjs --matrix
node bench/test-gate-selftest.mjs

# Opt-in timing/coverage regression comparison against committed baseline (not make check)
node bench/perf-gate.mjs \
  --baseline bench/results/test-gate-fast-current.json \
  --current /tmp/opencode/test-gate-fast.json
node bench/perf-gate.mjs \
  --baseline bench/results/test-gate-full-current.json \
  --current /tmp/opencode/test-gate-full.json
```

- Orchestrator stages: `build` prerequisite, then `logic-go` +
  `host-wayland` concurrently within the CPU slot budget (`--jobs`, default 8;
  `--host-jobs` fast 5 / full 4; `--logic-jobs` 3), then `m5`
  (fast runs its lightweight stages concurrently; full overlaps non-timing
  m5 stages after logic finishes, waits for host+logic to exit, then runs
  oracle static validation, m5-perf and m4-check in the quiet tail).
- JSON (`trich-test-gate/v1`) reports per-stage wall/cpu/peak RSS/status,
  deterministic first failing stage + log excerpt, exact selected/skipped
  lists, embedded path-free child timing summaries, coverage parity counts,
  lock policy/wait and loadavg start/end/samples. Targets are informational
  (no tight default wall-clock gate); `perf-gate.mjs` enforces opt-in
  gross-regression and coverage-count invariants with env/flag overrides
  (`TRICH_PERF_GATE_PCT`, `TRICH_PERF_GATE_FLOOR_MS`,
  `TRICH_PERF_GATE_CPU_FLOOR_MS`, `TRICH_PERF_GATE_STAGE_PCT`,
  `TRICH_PERF_GATE_STAGE_FLOOR_MS`).
- Lock overrides: `TRICH_FAST_LOCK`, `TRICH_HEAVY_LOCK`,
  `TRICH_TEST_GATE_NO_LOCK=1`/`--no-lock` (debug/isolated only). Nested host/
  logic/m5 runners inherit `TRICH_HEAVY_LOCK_HELD=1`; full holds the single
  exclusive outer lock; fast holds the exclusive fast-gate lock and a shared
  lock on the common heavy lock (so fast+full never overlap or deadlock).
- After adding/changing tests: refresh `test-tiers.json` + this matrix,
  recapture clean baselines (`test-gate --fast`/`--full`, routine
  `test-suite-capture.mjs` for host/logic/m5 artifacts) at a clean reachable
  commit, then run `check-perf-provenance.mjs` and `perf-gate-selftest.mjs`.

## Host 089 integration (applied on merged main)

Host runner 089 `9c06aa535` is integrated: `discoverHost` now reads
`run.sh --with-toplevel --list` / `--fast --list`; the current manifest has
241 feature + 5 top-level full scripts and 237 runner-native fast scripts
(3 explicit `# fast: 0` skips: 077/078/101); `test-gate.mjs` invokes the
runner-native `--fast` / `--with-toplevel` paths. Measured on merged main
after 089 (8 vCPU, heavy lock, warm build): fast gate **23.08 s** wall
(lock_wait 44 ms; host 22.14 s / logic 10.66 s / m5 1.98 s concurrently;
loadavg 4.05/2.33/2.68 -> 4.64/2.60/2.77); full gate **103.24 s** wall
(lock_wait 42 ms; logic 35.10 s + host 49.24 s concurrent, m5 52.98 s
exclusive; loadavg 2.25/2.26/2.64 -> 2.36/2.55/2.72) — full <=120 s
target met; <=90 s stretch still limited by host+m5 sequential cost.
Cold-build fast gate was 32.99 s (build 11.39 s; target informational).
The default m5 oracle stage now statically validates the committed
fixtures without Electron; the frozen legacy Electron replay is opt-in
via `--legacy-oracle` (requires prepared `node_modules`/`lib` assets).

## m5/README integration (todo 091)

`m5/README.md` now records: `check.mjs` supports `--list` (lock-free
stage/tier listing), `--tier fast|full`/`--fast`, `--skip-logic`,
`--skip-host`, and additive JSON fields `tier`/`selected_count`/
`skipped_stages`; `test-gate.mjs` runs full host/logic itself and invokes
`m5/check.mjs --skip-logic --skip-host` so those two stages are replaced,
not silently skipped; existing `--skip-oracle`/`--skip-real`/
`--with-workflow`/`--skip-workflow` semantics and stages are unchanged.

## Direct runner concurrency defaults and timing-flake policy (todo 113)

Direct runner defaults are conservative and have no hidden retry policy:

- `host-wayland/tests/run.sh` / `make -C host-wayland check` auto jobs =
  `min(nproc,4)` (was `min(nproc,8)`).
- `logic-go/test.sh` / `make -C logic-go test` default `--jobs 3` (was 6).
- Explicit `--jobs N`, `HOST_TEST_JOBS`, `TRICH_LOGIC_TEST_JOBS` (logic
  1..8), `--fast`/`--only`/`--with-toplevel`/`--list`, timing JSON, stage/
  script selections and counts are preserved. `bench/test-gate.mjs` explicit
  jobs (host fast 5 / full 4, logic 3) and `m5/check.mjs` explicit host 3 /
  logic 3 are unchanged, so coverage parity/tier membership is unchanged by
  this card. No assertions or timing bounds were removed/relaxed; a failure is
  reported on first run with its stage/script log (no silent retries).
- Runbook under load: direct `make` runs are safe by default on a quiet host;
  under sibling/heavy load set `HOST_TEST_JOBS=2`–`3` and/or
  `TRICH_LOGIC_TEST_JOBS=2`, or run `node bench/test-gate.mjs --full` (one
  outer heavy lock, explicit bounded jobs). Worker fast gate remains
  `node bench/test-gate.mjs --fast`. Focused `--only` and `--list` host runs
  remain lock-free; full direct runs still take the single outer heavy lock.
- Reproducer evidence (2026-12-24, 8-vCPU container, `aa0620d` baseline vs
  this change; logs kept under `/tmp/opencode/113-*`): quiet and 2-sibling
  light focused test load direct `make check` runs were blocked before timing
  measurement by deterministic `078` `last_pane` expectation (1/1 quiet, 1/1
  load at both auto=8 and auto=4); direct `make test` was blocked by
  deterministic stages 2 (symbol fixture candidates), 11 (socket-demo
  expectation/seq) and 53 (`open-file large.txt` resolved as `big/large.txt`)
  at both jobs=6 and jobs=3 (1/1 quiet, 1/1 load). Focused timing-sensitive
  host `--only 088,118` passed 5/5 quiet and 5/5 under sibling load at
  jobs=4; focused logic stage 54 passed 3/3 quiet and 3/3 load at jobs=3;
  stages 17/25/60/53 and host 113 have pre-existing deterministic fixture/cwd
  failures on `aa0620d`, so historical timing flake rates could not be
  independently reproduced on this baseline.
- Todo 112 phase-A coverage refresh note: current main now maps host
  scripts 144–164 (including recovered 154 `per-buffer-cwd`, todo 064
  163 `top-options-polish` and todo 070 164 `symbol-polish`) and logic
  stage 55/120 prose in `test-tiers.json`; coverage parity and
  `test-gate-selftest.mjs` expected counts are refreshed to 318/268 full/fast.
  Committed forward/latency/build/
  launcher-level benchmark artifacts still predate the drained repo history
  and stay stale/red until todo 112 phase-B recapture on a clean reachable
  commit; provenance checks were not weakened or faked.
