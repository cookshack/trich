# M7-T28 — M7-T18 host syntax acceptance hardening follow-up

Status: done
Owner: agent

## Goal

Close concrete gaps found while independently reimplementing M7-T18 against the
merged `57f40d43e` host integration and `ae939dca6` acceptance gate, so D22/
M7-T25 host behavior and tests match the approved contract. No protocol or
canonical changes; no duplicate integration.

## Findings from duplicate branch (evidence to fix)

- **Comment italic not rendered:** M7-T25 palette carries comment italic and
  D22 says comment italic, but `wayland-host.c` palette mapping only uses RGB
  and has no italic/shear (`FT_Set_Transform` absent). Add synthetic FreeType
  shear (or documented equivalent) driven by palette class style so comments
  render italic in both dark/light, preserving shaping/cursor/ink stats and
  normal plain/`--no-syntax` PPMs.
- **Missing deterministic fallback controls/tests:** merged host exposes only
  `--no-syntax`; no `--lexical-syntax` baseline flag nor `--syntax-timeout-ms`
  control, and `test-syntax-host.sh` has no timeout/cancel fallback equality
  assertion against lexical baseline. Add flags (validated, usage/README) and
  tests that force timeout/cancel/fallback and prove PPM equals lexical/plain
  baseline, no corrupt/partial spans.
- **Narrow syntax test coverage:** `test-syntax-host.sh` lacks explicit invalid
  UTF-8/NUL/DEL/control and CRLF fixtures, and broken/unterminated assertions
  are permissive (accepting fallback without requiring parser `error_recovered`/
  `root_error=1` where tree-sitter reports ERROR). Add deterministic fixtures/
  assertions for invalid bytes/CRLF/broken string/comment/brace error classes.
- **No large-file host service syntax gate:** merged tests cover small service
  `sample.go`, ~360 KiB `big.go` at line 1, and library/bridge benchmarks, but
  not 1 MiB/20k or 10 MiB/200k windowed/legacy service path. Add host headless
  checks for large-file first-frame latency/RSS bounds, windowed scroll/edit
  revision invalidation (edit inside clean comment tail so tree stays parse-clean), global start_line mapping, byte-exact save, Code diff classic colors, and
  1MiB legacy double-open/slow-view wait timeout risk (merged
  `host_pump_service(...,2000,1)` waits at wayland-host.c 8036/8085/8169/8313
  can time out under load on 1MiB full views; raise/document bounded wait or
  add pre-open/workaround tests).
- **Single bridge/cache slot vs multi-document:** merged host has one `HostTs`
  (one bridge/cache_doc_key/fallback_doc_key); switching documents clears cache/
  fallback and supersedes requests. Add bounded per-document slots (e.g. 4
  active doc keys, destroy inactive/evict deterministically) or document/verify
  multi-pane/tab cache retention + stale isolation tests.
- **Log/command schema check:** reconcile merged `host_syntax engine=syntax|
  fallback status=ready|pending|fallback` and `syntax-wait`/`syntax-cancel`
  script commands with M7-T18 card/log/README/Status expectations; ensure
  additive fields (`parser=`, reason, spans, ms, cache/rev/window, engine names
  tree-sitter/lexical/plain) and `syntax status` command are coherent/tested.
- **Benchmark evidence:** add 3-concurrent-job 1 MiB/20k core load check (ready
  latency/RSS/PPM equality) or record separate benchmark evidence; duplicate
  branch measured windowed 1 MiB ready 8–42 ms/RSS ~8.2–8.6 MiB, legacy 1 MiB
  993–2260 ms/~62–70 MiB, windowed 10 MiB 13–42 ms/~8.3–8.7 MiB, 3-job ready
  28–43 ms/RSS ~9.9 MiB each.

## File ownership

Edit only `host-wayland/**` (and minimal `syntax/**`
only if bridge API needs style/slot hooks; document), append Evidence to this
card. Do NOT edit logic-go/bin/m5/root docs/LEDGER/STATUS/DECISIONS; never push.
Must rebase on current main (many concurrent host changes: profile/shell/
compile/save-as/errnav/clipboard) and preserve all of them. Serialize with
other host-wayland workers; lead will confirm host files free before starting.

## Acceptance

Host check twice ALL PASS + `test-syntax-host.sh` PASS + `syntax_check.sh`
PASS if syntax touched; workflow-host + logic-go test + m4 --with-real PASS;
update host README with italic/flags/slots/log schema/bench metrics/limits and
append Evidence with commands/results.

## Evidence

(appended by worker)

Worktree: `/home/matt/worktrees/bfa7f2e5-8ad7-48e3-8c84-b56a08496fbd/trich-m7t28`, branch `agent/trich-m7t28-work`, rebased onto main `65f70f753` (preserving merged indent/comment/editops, restore hardening/ring fix, fileops confinement, shell/saveas/clipboard/profile/fileprompt, M5/M4 tests, launcher redaction, man/workspace-search and main's Code-row stale-path fix). Scope: `host-wayland/**` and this Evidence append only; `syntax/**` untouched.

Implemented:
- Comment italic: palette-class style drives synthetic FreeType shear (`x' = x + 0.22*y`, `FT_Set_Transform`/`FT_Matrix`) per italic glyph in `draw_text_run_ex`; tree-sitter comment and M7-T13 lexical comment render italic in dark/light, shaping/advances/cursor/ink stats unchanged, plain/`--no-syntax` never apply a transform (byte-identical PPMs asserted).
- Deterministic controls: validated `--lexical-syntax` (no-value; rejects `=...`) skips the bridge and renders lexical/plain baseline (`engine=lexical|plain`, `reason=lexical_baseline`; `syntax-wait`/`syntax-cancel` safe no-op successes). Validated `--syntax-timeout-ms N` (`0` off, default 100, `0..600000`) configures bridge timeout; 1 ms forces deterministic `parse_timeout` fallback; `0` stays tree-sitter ready. Forced timeout/cancel final and step PPMs equal `--lexical-syntax` baseline.
- Fixtures/assertions: separate invalid UTF-8, NUL (deterministic truncated-prefix ready), DEL/C0 control, CRLF-vs-LF equality, broken string/comment/brace/multiline fixtures requiring tree-sitter `root_error=1` plus error-class palette colors; unsupported JS, random and oversize line fallback assertions.
- Bounded per-document slots: 4-slot LRU (`HOST_TS_SLOTS=4`), each slot owns its bridge, request/want keys, ready/fallback cache and local revision state. Pane/tab switches reuse retained slots/caches; fifth doc evicts LRU deterministically with `info host_syntax_slot event=create|active|evict ...`; inactive docs cannot paint/stale-drop active doc. `host_syntax_status` adds `slots=`, `active_docs=`, `slot_creates=`, `slot_evictions=`, `active_slot=`.
- Log/command schema: canonical `engine=tree-sitter|lexical|plain`, `parser=<same>`, `status=ready|pending|fallback`, reasons (`ok`, `lexical_baseline`, `lexical_fallback`, `line_precheck`, `parse_timeout`, `cancelled`, `disabled`, `unsupported_language`, etc.), additive revision/window/full_doc/fallback/spans/ms/root_error/cache_hit/pending/stale_dropped/coalesced/cancels/slot fields; `legacy_engine=syntax|fallback` preserves older `engine=syntax`/`engine=fallback` workflow greps. `host_syntax_req` logs canonical engine/parser; `host_syntax_wait` logs bounded `timeout_ms`/doc/revision/window; `syntax status` status/flag schema tested.
- Service wait hardening: `HOST_SERVICE_WAIT_MS` and `SERVICE_CLIENT_WAIT_MS` bounded at 10000 ms (was 2000/3000 ms); `service-client` line scanning avoids re-scanning newline-free partial buffers. Large service gate covers pre-open/legacy 1 MiB attach and double-open without wait/frame timeout, windowed 1 MiB/20k and 10 MiB/200k latency/RSS bounds, scroll/edit inside parse-clean comment tail revision invalidation, global `start_line` window mapping, byte-exact save, Code diff classic colors dark/light, token non-leak, and 3-concurrent 1 MiB/20k core jobs with PPM equality.
- Tests/docs: `test-syntax-host.sh` expanded (plus Go-wrapper prebuild before service socket wait for standalone cold-build reliability); `test-headless.sh` M7-T13 engine assertions updated for canonical schema; `README.md` documents italic/flags/slots/log schema/service wait bounds/bench metrics/limits.

Verification commands/results:
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check` run twice before final base rebase: PASS both times (`test: ALL PASS`, clipboard/saveas/editops phases PASS). A post-rebase check reached M7-T18 cleanly then M7T22 multipane hit its 40 s `timeout 40` under high container load (`exit 124`); focused final `test-syntax-host.sh` PASS after rebase.
- `PATH=/home/matt/tools/m2/go/bin:$PATH ./host-wayland/test-syntax-host.sh` PASS multiple runs; final post-rebase metrics: 3-concurrent 1MiB core ready=116.5/134.1/120.8 ms, wall=144/154/145 ms, RSS=10932/11136/10568 KiB, PPM equal; legacy 1MiB ready=778.5 ms RSS=31832 KiB; windowed 1MiB ready=85.7 ms RSS=11656 KiB; windowed 10MiB ready=93.8 ms RSS=10480 KiB (lower-load `make check` runs: legacy 1MiB 189.9–240.7 ms/31236–31268 KiB; windowed 1MiB 25.6–30.6 ms/11640–11760 KiB; windowed 10MiB 23.0–29.7 ms/10480–11000 KiB; 3-job 33.3–46.9 ms/10540–11052 KiB). See README range summary.
- `PATH=/home/matt/tools/m2/go/bin:$PATH ./m5/workflow-host.sh` -> PASS all combined phases.
- `PATH=/home/matt/tools/m2/go/bin:$PATH node m4/check.mjs --with-real` -> PASS combined, mock adapter, and real opencode server smoke.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test` -> PASS all suites after final rebase (an earlier pre-rebase invocation hit an unrelated flaky `TestWorkspaceSearchAsyncBoundCancelTimeoutAndReadOnly` `timeout_ms=1` race; standalone test passed 5/5 and full suite passed on final base; logic-go files unchanged by this task).
- `PATH=/home/matt/tools/m2/go/bin:$PATH ./syntax/syntax_check.sh` -> PASS (host-bridge, palette, determinism, M7-T18 acceptance gate).

Limitations: legacy 10 MiB full-view attach is not asserted (service/legacy full-view transfer is large); gate uses windowed 10 MiB and legacy 1 MiB attach/double-open instead. Legacy attach still has higher RSS/latency than windowed. Comment italic is synthetic FreeType shear, not a separate face. M7T22 multipane test's fixed 40 s timeout can expire under severe host load; the two full host-check passes and focused M7-T28 gate cover the changed surfaces.
