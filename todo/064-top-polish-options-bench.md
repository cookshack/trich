# 064 — `top` polish, options/opt integration, bench and full regression gate

Status: done 2026-12-25 — integrated into main `1ae4c41` (commits `9689c1e..1ae4c41`: top option schema/layers/options overlay edit-reset/filter history/sort commands/test163; docs options/keymap/monitor recipe/top polish + top-bench harness; rename top.sort.field/enum cap 32/schema+CLI tests/bench results/docs; launcher profile-config meta copies option items/32-value enum cap Go-JS parity; command-picker capacity 512 + filtered count cap; 070 symbol cache/providers/lsp option-schema entries+tests/docs after rebase on main 42a7704; clean top-bench recapture; 19 files incl host_processes.*/host_commands.c/host_prompts.c/host_special_views.c/host_internal.h/host_render.c/wayland-host.c/tests163, bin option schema/profile checks, logic-go option_schema/processes/restore/service/cmd/internal launcher profile_state/tests/option fixtures, bench top-bench/results/LATENCY/README, docs README/PROCESSES/PROTOCOL; branch `agent/trich-todo-064` still points at `1ae4c41` pending lead cleanup)
Priority: p2
Area: options/opt / UI polish / bench / docs / regression
Verified against: main `1ae4c41` (2026-12-25; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B/112A/106/127/116/120/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/` (option plumbing if needed, checks); `
host-wayland/` (columns/sort presets/filter history/keymap/options overlay/
render/tests/README); `bench/` results/docs and perf checks;
`bin/` option schema/README only if new opt keys need schema/
defaults; docs.
Conflicts: **Done/integrated** `9689c1e..1ae4c41` on main `1ae4c41` (2026-12-25; 7 commits; branch `agent/trich-todo-064` still points at `1ae4c41` pending lead branch/worktree cleanup). Now a preserve-only baseline for live cards: top/processes option schema/layers, options overlay edit/reset/filter history/sort commands, host test163, `host_processes.c/.h`, `host_commands.c` command-picker capacity 512/filtered count cap, `host_prompts.c`, `host_special_views.c` Options overlay, `host_internal.h`, `host_render.c`/`wayland-host.c` command-picker count cap, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,cmd/trich-service/main.go,internal/launcher/profile_state.go,process_top_options_test.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}` (including 070 symbol cache/providers/lsp option-schema entries), `bench/{top-bench.mjs,results/top-bench.json,LATENCY.md,README.md}`, docs README/PROCESSES/PROTOCOL. Queued 124 extends the merged option schema/parity fixtures with theme palette options (`core.theme.palette`) — preserve 064's top options and 070's symbol option entries/current manifest/parity entries; no active lock. Preserve 058/062/063 security/visibility/no-environ/no-persist/no-log/safe-actions policy, 075 path-attempt policy, 112 quiet capture, 127 per-pane modelines, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
