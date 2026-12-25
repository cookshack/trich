# 162 — Global keys (e.g. `C-x C-c`) work in every buffer and special view (About etc.)

Status: in flight: agent/trich-todo-162-global-keys WIP `710949f` (2026-12-25; planner sync #83) — centralized global key/chord routing before prompts/special views; launched after 155/161/168 merged; 4 slots full.
Priority: p1
Area: host global key routing / overlays, host-special and utility views / quit command
Verified against: main `2c044c6` (2026-12-25; planner sync #83; 155 done `b857e45`, 161 done `193dc31`, 168 done `48aebf9`; in flight 157/162/164/165; ready 167 only; includes merged 156/113/107/129/154/160 bases)
Touches: `host-wayland/{host_input.c,host_commands.c,host_special_views.c if local key handlers need hook,host_utility_views.c if describe/ascii local key handlers,host_internal.h,README.md,TEST-COVERAGE.md,tests/080-m8-feedback-close.sh,tests/104-about-describe-command.sh,tests/119-safe-quit.sh,test-keys.sh,new focused global-keys test,affected tests}`; no logic-go production changes (service commands already exist); no launcher/option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; **157** (in flight WIP `155c4f9`) shares `host_input.c`/`host_commands.c` (tab removal/keys); **164** (in flight WIP `bfb46ae`) shares `host_input.c` core-local active-line/cursor draw; **165** (in flight WIP `e39a5d8`) shares `host_render.c` modeline row; **167** (ready) shares `host_internal.h` if helper only — **Split required:** 162 owns global key routing/dispatch order (`host_global_key_apply`/pending-prefix/combined-seq/quit/keymap before local handlers, special/utility hooks); 157 owns tab commands/keys/geometry removal; 164 owns active-line/cursor draw; 165 owns modeline fill; 167 owns column overlay; coordinate named function/hunk ownership or serialize. Merged **155** (`b857e45`) output editable, **161** (`193dc31`) modeline basename, **168** (`48aebf9`) close-x, **107** (`0221e7e`) isearch exit are preserve-only baselines (162 avoids 107 isearch prompt-local map except named split). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **167** (host_input/commands vs host_render; named host_internal split if helper overlaps); merged **155/161/163/166/168/113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Emacs/Trich global bindings must behave globally: quitting/saving/opening/switching/closing/help/execute/profile bindings cannot be swallowed by a focused special buffer (About, Options, Buffers, Describe, Man, VC, Messages, Docker, Samples, Describe Key/ASCII utility), a prompt/overlay, Code/Dir/Markdown/output, or core/no-service mode. Owner reported `C-x C-c` in About simply does nothing; quit/restart/safe-dirty prompts must open and behave normally there.

## Current state

- Host dispatch (`host-wayland/host_input.c`): `host_apply_key_seq_impl` arms prefixes via `host_global_key_apply`; `host_global_key_apply` handles only a subset directly (`C-x k`, `C-h k/a/c/b/s/u`, `A-$`, `C-x C-j`, `C-x C-b`, `C-x A-b`, `C-o`, `A-g *`, plus prefix tokens). Quit chords `C-x C-c`/`C-x C-z` are handled only in `host_service_shortcut` (`host_commands.c:6636-6648`) which requires `h->svc`; core/no-service and host-local special/utility paths never reach it consistently.
- When a host special/utility view is active, local handlers (`host_about_key`, `host_options_key`, `host_buffers_key`, `host_describe_key`, `host_man_key`, `host_vc_key`, `host_messages_key`, describe-key/ASCII utility keys) are reached after `host_key_seq_prefixed()` rejects unresolved prefixed chords with `host_key_empty` (`host_input.c:3702-3780+`): `C-x C-c` in About ends in key-empty/no-op instead of opening quit handling, matching owner report. Direct/global quit from About/Dir/Code/editable is covered by 080/119 but special/overlay/core surfaces are not.
- `host_about_key` (`host_special_views.c:10983-11038`) ends with `host_key_empty`, and special handlers are only reached for unhandled keys; there is no single documented global-before-local precedence matrix across prompts/overlays/special/utility/core/service surfaces.

## Requirements

- Audit and centralize global key/chord routing for every surface (editable, Dir, Markdown, Code, output, top/processes, host special About/Options/Buffers/Describe/Describe Cmd/Man/VC/Messages/Docker/Samples, describe-key/ASCII utility views, y/n/prompt/list prompts, context menu/overlays, core/no-service): global commands/chords must work even when a special/utility view is focused unless a surface explicitly owns that key by documented contract (describe-key capture, prompt text editing/local keys like `C-x C-f` in file prompts per existing tests).
- In particular `C-x C-c` and `C-x C-z` must invoke normal host quit/restart handling from About (clean exit, dirty `quit-unsaved` prompt, busy Code `quit-busy` prompt) through the same `host_quit_request_event` path with source/keyseq logs and safe prompt semantics; add `C-x C-c` to all host-local/core paths not just service shortcuts.
- Verify the rest of the root/global set across surfaces: `C-x C-s` save, `C-x C-f` open-file, `C-x k` close-buffer, `C-x C-b` bury, `C-x A-b` buffers, `C-x C-j` parent, `C-o` pane next/split, `C-h k/a/C-a/c/b/s/u`, `A-x`/`M-x` execute, `A-$` spell, `C-g`/Escape cancel prefixes/prompts, profile bindings, pending-prefix display/cancel, and unbound keys reporting `key_empty`/shrug with no mutation. No global chord may be swallowed by a special handler or fall through to a read-only service view.
- Preserve local semantics for keys intentionally owned by prompts/special views where global doesn't apply (e.g. About `q`/`n`/`p`/scroll, Options navigation/edit, prompt text editing, y/n `y/n/c`, describe-key verbatim capture); document precedence in README.
- Keep logs bounded/safe (source/keyseq, no token/secret/raw path leak), preserve 127/129 modeline/focus rules and 155/157 pending contracts.

## Acceptance

- New focused host test (script `--send-key`/`key` script) opens About then sends `C-x` `C-c` (and other special/utility/core surfaces) and asserts `host_exit reason=key seq="C-x C-c"` / normal quit prompt behavior, no `read_only_view`/`key_empty` swallow, no service apply fallthrough; dirty/busy variants from About show normal prompts; global key matrix across About/Options/Buffers/Man/VC/Messages/core passes.
- Existing `080-m8-feedback-close.sh`, `104-about-describe-command.sh`, `119-safe-quit.sh`, `test-keys.sh`, affected tests PASS twice focused; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); host-unit tests PASS.
- Report branch, commits, exact commands/results, log/PPM evidence, README docs update, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-162"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-162-global-keys "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named host_input/host_commands ownership against active **155/156/157** and sibling cards; coordinate splits with lead if active.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
