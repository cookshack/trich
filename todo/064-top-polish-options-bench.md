# 064 — `top` polish, options/opt integration, bench and full regression gate

Status: queued: in-flight branch `agent/trich-todo-064` at base `939c964` (no WIP commits observed yet); 060-063/099/120 merged; avoid duplicate launch; lead rebase/integrate on main `2d2f199`
Priority: p2
Area: options/opt / UI polish / bench / docs / regression
Verified against: main `2d2f199` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a6084d5`)
Touches: `logic-go/` (option plumbing if needed, checks); `
host-wayland/` (columns/sort presets/filter history/keymap/options overlay/
render/tests/README); `bench/` results/docs and perf checks;
`bin/` option schema/README only if new opt keys need schema/
defaults; docs.
Conflicts: **Hard deps:** none (060-063/099/120 merged; 064 keeps remaining options/polish/bench/full-gate work). **Hard file conflicts:** active **070** WIP owns symbol-overlay draw helpers/functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`), `host_special_views.c` symbol pointer parity, `tests/164-symbol-polish.sh`, `logic-go/service.go` symbol handler/symbol_index*/lsp* files, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures and active **064** own option/bench/proc UI areas; split named sections with live 103/104/105/107/108/109/110/113/117/119/122/124 on shared host_processes/commands/input/render/special_views/README/tests and with 098/070 on shared logic/protocol/bench docs — 064 owns top/processes/options/columns/polish/bench sections; others own their feature sections; serialize if unresolved. **Split required:** live 098 owns view/ring/restore handlers in `service.go`; 064 option plumbing/checks use named hunks or serialize; 113 test runner production files disjoint (README/timing docs only); 124 option schema/palette UI splits `bin`/host options/theme hunks or serialize. **Doc-only coordination:** README/PROTOCOL/PROCESSES/test.sh/test numbering/timing/bench docs; lead integrates docs. **Parallel-safe with:** 113 (production runner files disjoint; timing/bench docs only), 098 (logic service views/ring vs 064 options/checks with named split), 117 (pane chrome vs 064 top/processes/options render sections named split or avoid), host cards avoiding 064's production files. Preserve 058/062/063 security/visibility/no-environ/no-persist/no-log/safe-actions policy, 075 path-attempt policy, 112 quiet capture, 124 option/palette coordination, 127 per-pane modelines, active 103/104/105/107/108/109/110/113/117/119/122/124 current-dir/tab contracts. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
