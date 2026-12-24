# 064 — `top` polish, options/opt integration, bench and full regression gate

Status: queued: in-flight branch `agent/trich-todo-064` WIP `14dde0e` (commits `1ad5aad` top option schema/layers/options overlay edit-reset/filter history/sort commands/test163, `f4a9bc4` docs options/keymap/monitor recipe/top polish + `bench/top-bench.mjs`, `51937f0` rename top.sort.field, enum cap 32, schema/CLI tests, `bench/results/top-bench.json`/docs, `14dde0e` launcher profile-config meta copies option items and 32-value enum cap Go/JS parity; touched `host_wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,cmd/trich-service/main.go,internal/launcher/profile_state.go,process_top_options_test.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/{top-bench.mjs,results/top-bench.json,LATENCY.md,README.md}`, docs README/PROCESSES/PROTOCOL; base `939c964`); avoid duplicate launch; lead rebase/integrate on main `42a7704`
Priority: p2
Area: options/opt / UI polish / bench / docs / regression
Verified against: main `ec9ea09` (2026-12-25; includes 070 merged `b628c8d..42a7704` + ec9ea09 112/070 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 WIP `14dde0e`)
Touches: `logic-go/` (option plumbing if needed, checks); `
host-wayland/` (columns/sort presets/filter history/keymap/options overlay/
render/tests/README); `bench/` results/docs and perf checks;
`bin/` option schema/README only if new opt keys need schema/
defaults; docs.
Conflicts: **Hard deps:** none (060-063/099/120 merged; 064 keeps remaining options/polish/bench/full-gate work). **Hard file conflict:** queued **124** shares the same option schema/parity fixtures (`bin/trich-option-schema.mjs`, `logic-go/{option_schema.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`) for theme/named palette options vs active 064 top options — true hard file conflict in same option-schema/fixtures area; serialize 124 after 064 or lead assigns named schema sections with one fixture-regeneration owner. **Split required (named sections):** active 064 WIP owns top option schema/layers/options overlay edit-reset/filter history/sort commands/test163 (`host_processes.c/.h`, `host_commands.c`, `host_prompts.c`, `host_special_views.c`, `host_internal.h`, bin option schema/profile checks, `logic-go/{option_schema.go,processes.go,restore.go,service.go,cmd/trich-service/main.go,internal/launcher/profile_state.go}` + option fixtures, `bench/{top-bench.mjs,results/top-bench.json,LATENCY.md,README.md}`, docs README/PROCESSES/PROTOCOL); live **098** owns view/ring/restore handlers in `service.go`/`restore.go` (064 owns top-option plumbing — named function/hunk split or serialize); live **103/104/105/107/108/109/110/113/117/118/119/122** share host_processes/commands/prompts/special_views/internal/README/tests or service/option docs in different functions — named function/hunk ownership or serialize. Merged **070** (`42a7704`) symbol overlay/service/bench/docs/fixtures is preserve-only baseline; split shared `host_special_views.c`/`service.go`/README/PROTOCOL/bench docs if touched. **Doc-only coordination:** README/PROTOCOL/PROCESSES/test.sh/test numbering/timing/bench docs; lead integrates docs. **Parallel-safe with:** **113** (production runner/Makefile/test-headless/logic test.sh files disjoint; 064 adds tests163/bin profile checks/bench top-bench/results, timing/docs only), **107** (core/editkeys/editops + host_input/render production largely disjoint from 064 option/processes/service/commands/prompts/special_views/internal; named split if host_internal/render shared; docs only), **098** with named `service.go`/`restore.go` split, **117** with named `host_internal.h` helper split or avoiding 064's option fields; others named splits/avoiding 064's production files. Preserve 058/062/063 security/visibility/no-environ/no-persist/no-log/safe-actions policy, 075 path-attempt policy, 112 quiet capture, 127 per-pane modelines, 124 option/palette coordination, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Finish the built-in top surface for daily use: configurable options/polish,
documented keymap, clean performance evidence, and a full regression gate.

Keyboard sort chord parity `s m`/`s p` is split into ready card 099; keep the
remaining polish/options/bench/full-gate work here (still blocked on 063/
lead split and destructive-action owner decision).

## Requirements

- Options via the existing option layers (`defaults < global opt < profile opt
  < init.mjs Opt.set`) with schema/defaults/type handling: sampling interval,
  units/columns or column visibility, sort default, cmdline display only if
  058 policy allows (redaction preserved), maybe per-profile defaults; Options
  overlay display/edit/reset consistent with 044/045; validation/clamping and
  no secrets in option stores/logs/artifacts.
- UI polish: sort presets/keyboard/click parity, filter history, header polish,
  resize/windowed edge cases, pending-key/echo/prompt precedence preserved,
  theme/font/zoom, tab icon/title consistent with tabs-per-area work if
  present; top-like single-key shortcuts only where they do not conflict with
  trich keymap/prompt/mode rules (documented).
- Docs: README/PROTOCOL/processes docs, user recipe for running top in any trich
  and using a dedicated monitor profile on its own workspace; update keymap/
  options docs; note read-only scope.
- Bench/evidence: committed reproducible numbers for monitor idle CPU/RSS at
  default interval, update frame cost, editor RTT with top open, sampling
  under parallel load; no absolute paths/tokens/secrets in artifacts;
  provenance per existing bench conventions.
- Full gate: `make -C logic-go test`, `make -C
  host-wayland check`, `bin/trich-check.sh` if launcher/opt
  touched, and `node m5/check.mjs --with-workflow` (or documented
  equivalent current full gate) PASS. No leftover processes/temp dirs.

## Acceptance

- All gates PASS; options tests and docs updated; bench artifact/result paths
  and commands reported; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
- Report branch/hash, files changed, exact commands/results, performance
  numbers, residual risks.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-064"`; commit with
  `Loop-item: 064`.
- Read 044/045 opt schema/precedence docs, current host test runner and bench
  result conventions before coding.
