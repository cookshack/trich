# 162 — Global keys (e.g. `C-x C-c`) work in every buffer and special view (About etc.)

Status: queued: ready (owner feedback 2026-12-25; planner sync #79) — owner: global keys (eg `C-x C-c`) must work everywhere; currently `C-x C-c` in About just sits there.
Priority: p1
Area: host global key routing / overlays, host-special and utility views / quit command
Verified against: main `1ff9bb6` (2026-12-25; planner sync #81; 156 done `419d7ff`, 113 done `bb5e1c0`; in flight 155/157; owner-feedback 161-168 ready; includes merged 107 `0221e7e`, 129/154/160 bases)
Touches: `host-wayland/{host_input.c,host_commands.c,host_special_views.c if local key handlers need hook,host_utility_views.c if describe/ascii local key handlers,host_internal.h,README.md,TEST-COVERAGE.md,tests/080-m8-feedback-close.sh,tests/104-about-describe-command.sh,tests/119-safe-quit.sh,test-keys.sh,new focused global-keys test,affected tests}`; no logic-go production changes (service commands already exist); no launcher/option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; **155** (active host output editable) and **157** (in flight WIP `1577057`) share `host_input.c`/`host_commands.c` — **Split required:** 162 owns global key routing/dispatch order (`host_global_key_apply`, pending-prefix/combined-seq handling, global quit/keymap routing before local handlers); 155 owns output-view editable key/render/pointer paths; 157 owns tab-bar/tab commands/keys removal in the same files; coordinate named function/hunk ownership or serialize. Merged **107** (`0221e7e`) isearch exit is preserve-only baseline; 162 owns global routing for non-search keys across surfaces and avoids 107's isearch prompt-local map except named split. **164** (active-line color) shares `host_input.c` core-local draw only — named split. Host_render-only cards **161/165/167/168** production-disjoint; **163** (launcher/profile-store + host_assist state), **166** (host_prompts + logic current_dir path), merged **113** (`bb5e1c0`) runner baseline preserve-only, merged **156** (`419d7ff`) logic no-tabs baseline preserve-only production-disjoint. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **161**, **163**, **165**, **166**, **167**, **168** (production files disjoint), merged **113** (`bb5e1c0`) runner baseline preserve-only, merged **156** (`419d7ff`) logic no-tabs baseline preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy and D25 container mounts, role/capability checks, security/redaction, 124 palette baseline, 127/129 modeline contracts, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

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
