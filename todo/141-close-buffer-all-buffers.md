# 141 — Close buffer (`C-x k`) must be available and work in all buffers (Code first)

Status: done 2026-12-25 — merged `f8a8b43` (rebased WIP `129b4de`+`cb58b3d`+`f8a8b43` onto 294f6d9): host+logic `close buffer`/`C-x k` uniformly available globally across all buffers — editable, Dir, Markdown, built-in/persistent, prompt/special host views, shell/compile output, top/processes, and Code/external sessions incl container-backed supervisor stop preflight/cleanup (unrelated sessions/containers preserved, structured `supervisor_error` no-mutation retryable on failure/unavailable), output cancel, processes sampler stop; host metadata `contexts=service,core modes=global`, unified C-x k/A-x/command run/profile binding/describe-key/script routing, dirty editable y/n save-success-only prompt and close-tab separation preserved; logic task-less `close-buffer` fields (`closed_kind`, `closed_session`, `closed_adapter`, `closed_adapter_id`, `closed_external_buffer`, `container_stopped`, `closed_container`, `closed_surface`, `output_terminated`); new `tests/171-close-all-buffers.sh` + `close_buffer_test.go` expansion + README/TEST-COVERAGE/PROTOCOL docs; gates: `go test . -run TestCloseBuffer` PASS, `go test .` PASS x2, `go test ./cmd/... ./internal/...` PASS, focused host 171/080/073/081/061/103/156/161/129/131/142/159/148/097/105/088/100/126/127/128 PASS, host-unit 277/0 PASS, full `make -C host-wayland check HOST_TEST_JOBS=2` all executed pass except pre-existing unrelated 158-top-followup scrollbar geometry (serial-alone reproducible; remaining 58 scripts then all PASS); merged ff-only onto 294f6d9, canonical host/Go rebuilt, `bin/trich-build --check` fresh; bench/tiers refreshed for 171 (184 full/136 fast, host 105/113). Residual: supervisor stop failure keeps UI buffer open retryable; active-code turn/permission closes immediately per Bred parity; static external Code closes view/index only.
Priority: p1
Area: host command metadata/dispatch + logic-go close-buffer support for all view kinds/session cleanup / tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_commands.c,host_input.c,host_prompts.c,host_internal.h,host_render.c if surface/status,wayland-host.c if script dispatch,README.md,TEST-COVERAGE.md,tests/073-m7-commands.sh,tests/080-m8-feedback-close.sh,tests/081-m8-command-filter.sh,tests/100-shrug.sh/104-about-describe-command.sh/142-markdown-viewer.sh/159-tabless-live-startup.sh if close expectations,tests/103-code-config.sh/tests/061-m6-code.sh/061/103/047/101 if code close,new focused close-all-buffers test,host_unit_tests.c}`; `logic-go/{view_ops.go,close_buffer_test.go,container_manager.go,builtin_views_test.go,restore.go if cleanup,tab_close_test.go,dynamic_buffers_test.go,service.go/PROTOCOL.md if contract wording,other close tests}`; no unrelated option-schema/theme/benchmark production changes.
Conflicts: **Hard deps:** none, but Code close should reuse/integrate existing `code-session close`/container stop path in `logic-go/container_manager.go` (coordinate additive response fields/cleanup with **135** Docker backend if both touch container/supervisor helpers; 135 is separate `docker` op and production-disjoint except `service.go`/PROTOCOL docs/test numbering — named split). **Hard file conflicts:** none active; merged **062/063** session close/quit mechanisms, **070** host baselines, **080/104/142/159** close-buffer/special-view behaviors, **064/124/127** preserve-only baselines; existing `logic-go/close_buffer_test.go` explicitly asserts Code external view close is `unsupported_view_kind` no-op and must be updated intentionally. **Split required (named sections):** live **131** (Describe Key/ASCII) shares `host_commands.c`/`host_input.c`/`host_render.c`/special views/README; 141 owns close-buffer registry/handler/session cleanup; 131 owns utility views — named function/hunk split or serialize; live **133** (modified-on-disk popup) shares close/revert prompt handling in `host_prompts.c`/`host_render.c`/tests; 133 owns disk popup, 141 owns close-buffer dispatch; named split or serialize; live **134** (clear echo), **136** (Docker UI), **137** (ruler), **138** (prompt panel), **139** (function keys), **140** (profile go) share `host_input.c`/`host_commands.c`/`host_prompts.c`/`host_internal.h`/README/tests in other functions — named ownership or serialize; live **129** (host modeline/Dir header) shares Dir layout/tests only; live **128** shares host tests/README likely; logic slices **098/130/132/135** share `logic-go/service.go`/`views.go`/PROTOCOL/test files in different operations — named function/hunk/protocol-doc splits or serialize with 141; **113** runner production files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), **128** (likely host tests/docs only), logic-only cards only with named service/PROTOCOL/test splits; host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, security/redaction, existing close-tab separation, dirty editable y/n prompt behavior, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "c-x k fails in Code buf; seems like
close buf is missing; it should be available in all bufs." In Bred,
`close buffer` (`C-x k`) is a global buffer operation: `Buf.remove()` works
for every buffer/mode, and each mode's `onRemove`/buffer hooks clean up its
runtime (for Code: `code.close` stops/closes the session; for shell:
interrupts the process; for Dir: stops watching). Trich currently exposes
`close buffer` only on editable/Dir/Markdown surfaces and explicitly rejects
Code (and output/special) buffers.

## Current state

- Command metadata `host-wayland/host_commands.c:8033-8036`: `{ "close
  buffer", "Close active buffer", "C-x k", HOST_CTX_SERVICE,
  host_cmd_close_buffer, NULL, HOST_SURF_EDITABLE | HOST_SURF_DIR |
  HOST_SURF_MARKDOWN }`; `host_command_modes_text` special-cases `close
  buffer` to report `editable,dir` (tests 080 line 1203 and 081 line 230
  assert exactly `modes=editable,dir`). `host_cmd_close_buffer` accepts only
  editable/Dir/Markdown entries; otherwise logs `view=... code=not_closable
  no_mutation=1` and returns `HOST_CMD_CONTEXT` (no request, no closure).
- Host `host_global_key_apply` (`host_input.c:3052-3090`) handles `C-x k`
  only for active host prompts (`closed_prompt`) and host-local special views
  (`closed_special`); normal service Code view returns 0 and falls through
  to command dispatch (`host_cmd_close_buffer` rejects). Host special view
  close paths for builtins/prompts already exist; ensure command/A-x/
  describe-key/profile/script `command run close buffer` and C-x k all route
  consistently on every focused surface.
- Logic-go `handleCloseBuffer` (`view_ops.go:1014+`): accepts only
  `viewKindEditable`, `viewKindListing`, `viewKindMarkdown`,
  `viewKindBuiltin`; external-stream Code, output/shell, processes, top
  and other views return `unsupported_view_kind` with `no_mutation:true`.
  `logic-go/close_buffer_test.go:544-557` explicitly creates a fake external
  Code view, expects `unsupported_view_kind`, and checks no mutation/seq.
  Editable removal deletes core buffer + all views; Dir/builtin removes view
  record/indexes; panes/tabs/history/ring repaired with fallback live view or
  fresh scratch; final remaining buffer refusal (`event_failed`,
  `last_buffer`) currently applies; read-only role returns
  `capability_denied`.
- Existing Code-session close machinery `handleCodeSession` action `close`
  (`logic-go/container_manager.go:1518-1710`) cancels entry, calls container
  supervisor `stop` with `containerSupervisorRequest{Action:"stop", ...}`,
  removes dynamic adapter, calls `removeContainerViews(bufferID, adapterID)`
  (removes views/ring/pane history/fallback), marks container closed, clears
  `Secrets`, deletes `s.containers[bufferID]`, bumps seq/publishes snapshot.
  Host exposes `code-session` window request action close? Check
  host_commands.c/host_prompts.c `host_send_window_request(h, "code-session",
  ...)`; script/command may have close-session hooks already (`code-session`
  script hook?). Bred `ext/code/code.mjs:4013-4026` `onRemove(buf)` clears
  run state/views and calls `Tron.acmd('code.close', [buf.id])`; `js/buf.mjs`
  `remove()` removes buffer+ring and repoints panes; `js/shell.mjs:195-200`
  `onRemove` sends exit to current shell process; `js/dir.mjs:784` stops
  watcher.
- README `host-wayland/README.md:5053-5110` documents `C-x k` parity and
  explicitly says non-closable Code/output is structured `context_mismatch`
  no-op / `unsupported_view_kind`; tests 080/081/104/142/159/073 encode
  current editable/Dir/Markdown-only behavior. `close tab` remains a
  separate all-surfaces command with no default key.

## Requirements

1. **Global availability.** Register `close buffer` for all service
   surfaces (or global/all buffer surfaces), including `HOST_SURF_CODE`,
   `OUTPUT`, `PROCESSES`, `GLOBAL`, `CORE` (as applicable), and make
   metadata/docs reflect `global`/all modes rather than `editable,dir`.
   `C-x k`, `A-x` execute/command run, describe-key `C-h k C-x k`, profile
   bindings, script `key C-x k`/`command run close buffer`, and (optionally
   named command `close buffer`) must work from every focused buffer/view:
   editable (clean/scratch/dirty), Dir, rendered Markdown, Code/external
   session (static and container/dynamic adapters), shell/compile output,
   top/processes, built-in persistent views, and host-local special views
   (About/Options/Man/Buffers/Describe/Describe Cmd/Messages/VC/help etc),
   including split panes/multiple views/hidden-bar final tab.
   Update tests 073/080/081/104/142/159 expectations intentionally (metadata
   now all modes/global; Code close no longer context_mismatch).
2. **Close semantics per buffer kind** (Electron Bred `Buf.remove`/mode
   `onRemove` parity):
   - **Editable/Dir/Markdown/builtin**: preserve existing semantics (editable
     removes core buffer + all views; Dir/builtin removes views/indexes;
     dirty file-backed editable keeps y/n `close-buffer` confirm,
     save-success-only close; clean/scratch direct; final-buffer refusal
     remains for editable/Dir/Markdown unless a deliberate consistent Bred
     boot-buffer fallback is implemented and tested).
   - **Code/external session buffer**: `close buffer` must remove the Code
     buffer/view(s) from layouts/tabs/history/ring/indexes (all views for the
     same external buffer/session) and close the underlying Code session
     through the existing `code-session close`/container supervisor stop
     contract (cancel in-flight request/stream, stop container/process,
     remove adapter/container entries/views/attention/switcher entries,
     clear secrets) with deterministic fallback focus and snapshot `seq++`;
     closing via C-x k/command must not be silently rejected. Define
     behavior when the container supervisor is unavailable or stop fails:
     structured error/log and state policy (no partial corruption; decide
     whether UI close proceeds or stays/retry, document clearly) and define
     whether active turn/pending permission/question requires a confirm or
     closes immediately like Bred (preserve safety/no-surprise policy,
     avoid killing unrelated sessions/containers and never stop another
     buffer's session). Multiple views of the same Code session/buffer close
     together; closing one buffer must leave other sessions/containers/
     adapters alive. Code close should log bounded/redacted close evidence
     (view/session/buffer/container names safe, no tokens/secrets/paths).
   - **Shell/compile output buffers**: close removes view(s)/buffer and
     cleans up/terminates the owning shell process/run as Bred shell
     `onRemove` does (or safe documented equivalent for shared shell owner),
     preserves other buffers and output semantics; if a shared shell session
     backs multiple views, close buffer should not corrupt it.
   - **Top/processes and other special/host views**: C-x k closes the
     focused view/buffer (host-local special UI close or service builtin
     close) consistently; no hidden stuck UI; preserve existing prompt
     cancel/dirty confirm precedence.
   - Last-buffer policy must be consistent across all kinds (if all views
     would be closed, existing refusal/fallback rule or deterministic fresh
     scratch boot view, documented/tested; don't crash/blank).
3. **Contracts/logs/tests/non-negotiables.** Update `logic-go/PROTOCOL.md`
   close-buffer contract (supported kinds/cleanup/response fields/errors),
   `host-wayland/README.md` close-buffer section and TEST-COVERAGE. Extend
   `logic-go/close_buffer_test.go` (replace old Code rejection with close
   success + cleanup; container supervisor fake stop success/failure/
   unavailable; multiple views/sessions independence; output/processes
   close; final-buffer/read-only/no-mutation/conflict/stale id/restore no
   closed refs) and host tests `080`, `073`, `081`, code tests, new focused
   all-buffer close test (C-x k from Code via real key/script/A-x/describe/
   profile, PPM/token non-leak, split/fallback, close tab still tab-only,
   restore after closed Code/session). Preserve C host + Go logic service
   split, canonical `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075
   path-attempt policy, role/capability checks, security/redaction, dirty
   y/n prompts, 087 prompt semantics, 124 palette baseline, 106 cwd; no
   benchmark/option-schema/theme changes; no `LEDGER.md`/`STATUS.md`/
   `DECISIONS.md` edits.

## Acceptance

- Focused `tests/080-m8-feedback-close.sh`, `tests/073-m7-commands.sh`,
  `tests/081-m8-command-filter.sh`, new all-buffer close test,
  `go test ./...` in `logic-go` (including updated close_buffer tests)
  PASS twice; affected Code/output/special/prompt tests and `make -C
  host-wayland check` (supported `HOST_TEST_JOBS`) PASS once with unrelated
  flake rerun documented.
- Evidence: metadata/describe-key shows close buffer available in Code and
  all surfaces; `C-x k` on focused Code sends `close-buffer` (or integrated
  close request) → supervisor stop/`code-session close` cleanup, view removed,
  fallback focus, seq advanced, `host_close_buffer` ok/response_ok logs;
  other Code sessions/containers unaffected; C-x k on output/processes/
  special/builtin/prompt/Dir/Markdown/editable behaves as specified; dirty
  editable confirm still saves only on success; last-buffer/read-only/
  failure no-partial-mutation paths tested; no token/secret/path leak; PPMs
  reflect fallback.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-141"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-141-close-all-buffers "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  active host cards 128/129/131/133/134/136/137/138/139/140 and logic cards
  098/130/132/135 (especially 135 Docker/container helpers and 131/133
  host prompts/views). Commit WIP after each compiling milestone; report
  branch, hashes, tests, results, PPM/log evidence, residual risks.
