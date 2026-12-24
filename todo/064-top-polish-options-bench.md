# 064 — `top` polish, options/opt integration, bench and full regression gate

Status: queued: in-flight branch observed at base — branch `agent/trich-todo-064` at `939c964` has no WIP commits yet (likely worker launched from pre-112-phase-B base; avoid duplicate launch/edits; lead integrate/rebase onto current main `b5797be`).
Priority: p2
Area: options/opt / UI polish / bench / docs / regression
Verified against: main `b5797be` (2026-12-25; 112 phase B merged; 064 branch `agent/trich-todo-064` at base `939c964` no WIP yet)
Touches: `logic-go/` (option plumbing if needed, checks); `
host-wayland/` (columns/sort presets/filter history/keymap/options overlay/
render/tests/README); `bench/` results/docs and perf checks;
`bin/` option schema/README only if new opt keys need schema/
defaults; docs.
Conflicts: **Hard deps:** 060-063 (blocked; can start after 060 for options/polish if disjoint; destructive actions not required). **Hard file conflicts:** logic-go/host files serialize with active 059/036 and queued cards; launcher/opt serialize with any launcher card and the profiles opt schema; bench docs/results add with 082/086/091/093 baseline; preserve 058 security/visibility and 063 action policy. **Doc-only coordination:** README/test numbering. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
