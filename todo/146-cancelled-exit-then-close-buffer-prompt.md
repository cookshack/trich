# 146 — `C-x k` after a cancelled exit shows stale "Save these files before quitting/closing" prompt instead of single-buffer close prompt

Status: done 2026-12-25 — merged `8fe5790` (rebased `0cbf0cf`+`5c656bd`+`43594ba`+`8fe5790` onto main 4fe1897; TEST-COVERAGE row conflict resolved keeping 172/173/174/175): host-only quit-guard prompt state isolation — `host_prompt_reset` always resets quit state; `host_prompt_clear` resets across all clear transitions; `host_prompt_open` cancels active quit prompt on non-quit replacement and drops stale quit metadata while preserving quit-kind metadata; added `host_close_buffer_prompt_open` helper used by dirty C-x k so only single-active-target close-buffer prompt opens; quit save-failure/exit logs snapshot pre-clear fields; `C-x k` during quit-busy/quit-unsaved cancels prompt only; new focused `tests/174-cancelled-quit-close-buffer.sh` 584 lines + host_unit 119 lines; README/TEST-COVERAGE docs; gates: rebased host-unit 615/0 PASS, focused 174/119/080/097/171 PASS, full `make -C host-wayland check HOST_TEST_JOBS=2` PASS selected 118/118 wall 145.985s host-unit 615/0; merged ff-only, canonical rebuilt fresh; bench/tiers refreshed for 174/175 (host 110/118, 190 full/141 fast). Residual: base cancelled-quit-to-C-x-k path already produced correct wording; fix hardens all prompt transitions and locks coverage.
Priority: p1
Area: host prompt/quit state isolation + close-buffer vs quit-unsaved dispatch / tests+docs
Verified against: main `7853253` (2026-12-25; planner sync #63, includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_prompts.c,host_input.c,host_commands.c,host_render.c if dialog/list render/state,host_internal.h,README.md,TEST-COVERAGE.md,tests/080-m8-feedback-close.sh,tests/119-safe-quit.sh,tests/097-yn-prompt.sh,new focused cancelled-quit-then-close test,host_unit_tests.c}`; no logic-go service/restore/PROTOCOL production changes expected (host prompt guard state; existing save/close requests unchanged).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **087** prompt editors, **100/097** inline y/n prompts, **080/119/148/159** close/quit guard tests, **124/064/070/127/106/116** preserve-only baselines; existing `host_quit_*`/`host_prompt_clear`/`host_prompt_open`/`host_cmd_close_buffer`/`host_prompt_confirm_*` and 080/119 tests are affected. **Split required (named sections):** live **138** (prominent prompt panel) shares `host_prompts.c`/`host_input.c`/`host_render.c`/prompt geometry; 138 owns editable panel draw/geom, 146 owns quit/close prompt state isolation/dispatch — named function/hunk/test split or serialize; live **131** (Describe Key/ASCII) shares `host_prompts.c`/`host_input.c`/`host_special_views.c`/README; 131 owns utility views/describe capture, 146 owns quit/close prompt kinds/state — named split or serialize; live **133** (modified-on-disk popup) shares close/revert prompt paths; 133 owns disk popup; 146 owns close-buffer/quit-unsaved guards — named split or serialize; live **134** (clear echo), **136** (Docker UI), **137** (ruler), **139** (function keys), **140** (profile go), **141** (close buffer all buffers), **142/143/144/145** share `host_prompts.c`/`host_input.c`/`host_commands.c`/`host_render.c`/README/tests in other functions — named ownership or serialize; live **141** close-buffer all-buffers extends what targets C-x k closes and should coordinate prompt wording/target safety with 146; logic slices **098/130/132/135** production-disjoint (docs/test numbering only); **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only/runner slices), plus logic Dir cards 140/142/143/144(named host-only split), host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, 087 prompt semantics, 100/097 y/n/close-buffer contracts, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "weird: getting a save these bufs before
closing prompt when i run c-x k; previously canclled an exit where this buf
was modified". After a quit/restart guard prompt (`quit-busy`/`quit-unsaved`,
message `Save these files before quitting?`/`restarting?` with multi-buffer
list) is cancelled, the quit guard state must be completely discarded and
must not affect later `C-x k` close-buffer behavior. `C-x k` after that must
behave like normal Bred close-buffer: clean/scratch/Dir closes directly with
no save prompt; one dirty file-backed active buffer opens only the single
`close-buffer` prompt (`Save buffer before closing?` for that one target,
not the multi-buffer quit message/list); other modified buffers are never
included/affected; y saves only the active target then closes it on save
success, n discards only the active target, Esc/C/c cancel leaves state
unchanged; the earlier cancelled exit must not resurrect/retarget the quit
prompt or stale list/message.

## Current state

- Quit guard state lives on `Host`: `host_quit_restart`, `host_quit_source`,
  `host_quit_keyseq`, `host_quit_kind`, `host_quit_message`,
  `host_quit_list_total/shown/count`, `host_quit_list[][]`
  (`host_internal.h:1969-1977`). `host_quit_open_busy_prompt`/
  `host_quit_open_dirty_prompt` (`host_prompts.c:4853-4910`) call
  `host_quit_state_reset`, populate message `"Save these files before
  quitting?"` (or restarting) and dirty file list, then open prompt kind
  `quit-busy`/`quit-unsaved`. `host_quit_collect_dirty`
  (`host_prompts.c:4675+`) gathers all modified file-backed buffers.
- Prompt lifecycle: `host_prompt_open` (`host_prompts.c:4059-4120`) calls
  `host_prompt_cleanup`/`host_prompt_reset`-adjacent helpers but does **not
  call `host_quit_state_reset`**; stale quit fields can persist into a later
  non-quit prompt if the quit prompt was replaced/dismissed through a path
  that did not pass `host_prompt_clear(..., "cancel")` with `was_quit`.
  `host_prompt_clear` (`host_prompts.c:3965-4055`) only logs/resets quit
  state when `was_quit && event=="cancel"`; other clear events (submit,
  "closed_prompt" from C-x k, etc.) or direct `host_prompt_open` while a quit
  prompt is active may leave quit metadata. `host_prompt_reset` (~3692-3730)
  clears prompt kind but not `host_quit_*`.
- Close buffer (`host_cmd_close_buffer`, `host_commands.c:6248-6300`):
  resolves focused editable/Dir/Markdown entry; for `file_backed &&
  e->modified` opens `host_prompt_open(h, "close-buffer", safe, e->id,
  ..., "")` and logs `host_prompt_result kind=close-buffer ...`; otherwise
  sends `close-buffer` directly. `host_confirm_dialog_message`
  (`host_prompts.c:840-850`) chooses quit message only when
  `host_quit_kind(host_prompt_kind)`, else `close-buffer` message `"Save
  buffer before closing?"`; renderer `host_render.c:9625-9695` draws quit
  list only for quit kinds. Prompt y/n/c handling: `host_prompt_confirm_key`,
  `host_prompt_confirm_no`, `host_prompt_confirm_cancel`; pointer hit/cancel
  in `host_input.c:7360-7405`; `host_close_buffer_prompt_discard`/
  `host_close_buffer_send`/save-close submit in `host_prompts.c:5158-5210`/
  `6737-6795`; quit dirty submit in `host_quit_after_dirty_yes`
  (`host_prompts.c:5039+`)/`host_quit_dirty_no` (`5058+`). `host_global_key_apply`
  `C-x k` (`host_input.c:3052-3090`) closes any active host prompt with
  `host_prompt_clear(h,"cancel")` (or special view) rather than starting
  close-buffer.
- Existing tests `119-safe-quit.sh` cover quit-busy/unsaved open, cancel
  (Escape), discard, save, save failure, raw C-q, pointer/window close, but
  not "cancel quit then C-x k" or stale quit state isolation into a
  close-buffer prompt; `080-m8-feedback-close.sh` covers clean/dirty close,
  y/n/Esc/save failure, scratch/split/Dir, key metadata/describe/A-x/PPM;
  neither exercises multiple modified buffers where only active target is
  closed after cancelled quit. Reproduce the exact owner sequence with
  logs/PPM to identify whether it is a stale `quit-unsaved` prompt/state
  path or a close-buffer prompt whose message/list/target was polluted; fix
  all reachable paths.

## Requirements

1. **Reproduce sequence and isolate quit guard state.** Add failing/
   regression test for: two file-backed modified buffers (e.g. `a.txt`,
   `b.txt`) active on `a.txt`; trigger exit/restart guard (`C-x C-c`, quit
   command, window close) so `quit-unsaved` prompt opens with list; cancel it
   via every supported cancel path (Escape, `C-g`, `c`/`C`, cancel pointer
   click, and any prompt replace/C-x k-while-prompt path); assert quit state
   reset and prompt closed; then focus `a.txt` and press real/script `C-x k`
   → must **not** show quit-unsaved/multi-buffer "Save these files before
   quitting/closing?" prompt; if `a.txt` is clean closes directly; if
   `a.txt` modified (it remained dirty after cancelled exit) opens only
   single `close-buffer` prompt for `a.txt` ("Save buffer before closing?",
   target safe label, no `b.txt` list/quit wording), while `b.txt` remains
   open/modified. Also test C-x k on a clean buffer after cancelled quit
   closes without prompt and on only-active modified buffer. Repeat for
   restart-cancel (`Save these files before restarting?`) and quit-busy →
   cancel/yes→dirty-cancel sequences; ensure restart flag/keyseq/source
   cannot leak into close-buffer.
2. **Fix stale state and prompt-kind lifecycle.** Make every prompt
   transition/dismissal isolate quit guard fields: `host_prompt_open` (or
   callers) clears stale `host_quit_*` for non-quit kinds; `host_prompt_reset`
   clears any remaining quit metadata/selection/list; `host_prompt_clear`
   resets quit state on all relevant cancel/replace/close-prompt paths (not
   only `event=="cancel"`), and close-buffer/other prompts never display
   or act on stale quit message/list/restart/source/keyseq/state. Ensure
   `C-x k` while a real active `quit-unsaved`/`quit-busy` prompt is showing
   has intentional behavior (cancel prompt/no request, or closes that
   prompt safely; never mistakenly opens a new stale prompt or executes
   quit/discard/save of unrelated buffer); define and test so it cannot
   close a buffer or quit unexpectedly. `close-buffer` prompt after cancel
   must use `host_prompt_kind=close-buffer`, single target `host_prompt_target`
   = active view, `host_prompt_view` = active view id, no quit list/message,
   ordinary y/n/c/Esc/pointer semantics: y saves only target then closes on
   success (save failure keeps open dirty + yell/no close), n discards/closes
   only target, Esc/C-g/c cancel no request/mutation; other buffers keep
   modified state/undo/views/tabs. Preserve clean/scratch/Dir direct close
   and 080 semantics; keep `quit-*` prompts themselves working per 119
   (busy then dirty, save all, discard/exit, failures, restart wording,
   raw C-q/window close/toplevel, redaction, PPM).
3. **Tests/docs/non-negotiables.** Extend `tests/080-m8-feedback-close.sh`
   and `tests/119-safe-quit.sh` (and/or add focused cancelled-quit-then-close
   test) with script + real key (`rawkey`/C-x C-c, Escape, C-x k) paths:
   cancelled quit -> C-x k clean direct / dirty single prompt / y saves only
   active / n discards only active / cancel no mutation; multi-modified
   buffers listing isolation; quit-busy cancel -> C-x k; restart-cancel -> C-x
   k; C-x k while quit prompt active (defined behavior, no unintended
   action); logs `host_prompt_result kind=close-buffer` not `kind=quit-unsaved`
   and no stale list/restart flags; PPM frame evidence (no multi-buffer
   dialog/list after C-x k); token/path/secret non-leak. Update README
   (`host-wayland/README.md` close-buffer/quit guard/prompt sections) and
   TEST-COVERAGE with state-isolation behavior. Preserve C host + Go logic
   service split, canonical contracts, 075 path-attempt policy, role/
   capability checks, redaction, 087 prompt editor behavior, 100/097 inline
   y/n behavior, 124 palette baseline, 106 cwd; no logic service/PROTOCOL/
   option-schema/theme/benchmark production changes; no `LEDGER.md`/
   `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused `tests/080-m8-feedback-close.sh`, `tests/119-safe-quit.sh`,
  focused cancelled-quit-then-close test, affected 097/prompt tests and
  `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS twice for
  focused tests and once full (document unrelated flake rerun);
  `test-headless.sh` relevant close/quit sections PASS.
- PPM/log evidence matrix for cancelled quit -> C-x k clean/dirty/y/n/cancel
  pointer+key, multi-modified-buffer isolation, restart/quit-busy origin,
  C-x k while quit prompt active, no stale `quit-unsaved`/list/restart
  wording after cancel, exact `close-buffer` target/logs, other buffers
  unaffected, no token/path/secret leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-146"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-146-cancelled-quit-close "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  active host cards 138/141 (close-buffer all buffers) and 133/134/145 (shared
  host_input/host_prompts/close prompts). Commit WIP after each compiling
  milestone; report branch, hashes, tests, results, PPM/log evidence,
  residual risks.
