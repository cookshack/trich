# M7-T18 — Tree-sitter host integration + grammar expansion + syntax acceptance gate

Status: done
Owner: agent

## Goal

If M7-T17 pilot and owner approval confirm vendoring/build budgets, integrate
the tree-sitter C engine into host syntax highlighting behind the token-span
interface (with bounded lexical fallback from M7-T13), add owner-approved
grammar set, worker/timeout/cancellation, theme palette mapping, large-file/
broken-syntax/degradation gates, and update build/docs/DECISIONS D21.

Owner approved D22 (2026-12-20: vendored pinned runtime + Go/JSON/C, cached separate
parser library with clean build exception, M7-T25 Solarized palette; JS/Python
later only after measuring, TS/Bash/Markdown deferred). Prerequisites merged:
M7-T13 token-span renderer/lexical fallback, M7-T16/T22 windowed v2 + host
consumption, M7-T17/T20/T21/M7-T25 pilot/engine/palette. Queued after M7-T26
production library promotion (`syntax/`); file ownership for M7-T18:
`host-wayland/**`, `syntax/**` (if small integration
tweaks), append card only; lead updates root docs/ledger/status/Makefiles if
needed.

## Requirements (pending approval)

- Integrate tree-sitter runtime + approved grammars (e.g. Go/C/JS/Python/JSON
  first; TS/Bash/Markdown only if approved after size/build measurements) with
  lazy init/worker or time-bounded parse, cancellation, query capture mapping
  to token classes, graceful fallback/degrade to M7-T13 lexical/plain on
  timeout/oversize/memory/unsupported input; exact shaping/cursor/theme parity.
- Benchmarks/acceptance gate: 1–10MB/100k lines open/scroll/edit latency/RSS,
  long single line, rapid edits, broken/unterminated/random/invalid UTF-8,
  theme switch without reparse, diff/Code rows, canonical `.state/.frame/
  .trace` parity, cold/warm/restore startup unchanged, host clean/incremental
  build/RSS separated/recorded, 3-job host load bounded; full existing host/
  workflow/logic-go gates PASS. Update README/DECISIONS/STATUS/ledger/test.sh.
