# 145 — Backspace fails while editing filter in Switch to Buffer (`C-x b`) prompt

Status: done 2026-12-25 — merged `5ef5898` (rebased `25ece07`+`a7fa297`+`5ef5898` onto 148a34d): host Buffers/Switch-to-Buffer filter editing fix — `host_buffers_page_key` refuses Backspace/BS while `filter_edit`, so Backspace reaches filter handler (deletes previous UTF-8 codepoint, repeated clears, empty safe no-op, no page/selection move) in `C-x b` prompt and Buffers `f`/`/` edit; list-mode Backspace still pages up per 125; `BS` alias; focused 095 coverage incl rawkey evdev Backspace/C-u/UTF-8/bounded 127/rejected filter redaction/PPM and host-unit ordering/status checks; worker full `make -C host-wayland check HOST_TEST_JOBS=2` PASS 112/112 227.8s; post-rebase focused 095/160/148 PASS + host-unit 288/0; merged ff-only onto 148a34d, canonical host rebuilt, `bin/trich-build --check` fresh. Also lead fixed 158-top-followup summary-row click coordinate that overlapped the now-global top view modeline close-x (moved 782,47→782,60 and asserted no close-buffer/view-scroll leak); 158 PASS on merged main.
Priority: p1
Area: host Buffers/Switch-to-Buffer filter input dispatch + page-key ordering + tests/docs
Verified against: main `7853253` (2026-12-25; planner sync #63, includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_input.c,host_special_views.c,host_internal.h if helper/API,host_render.c if host_buffers_page_key/page-key helper used,README.md,TEST-COVERAGE.md,tests/095-buffers-modehelp.sh,tests/160-display-buffer-keys.sh,test-headless.sh,new/extended focused switch-prompt filter test,host_unit_tests.c if helper tests}`; no logic-go service/PROTOCOL production changes expected (filter is host-local per existing contract).
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **098** persistent Buffers builtin, **125** display-buffer page keys, **124/127/106/116/064/070** preserve-only baselines; existing host `host_buffers_key`/`host_buffers_page_key`/`host_buffers_filter_backspace` and 095/160 tests are affected. **Split required (named sections):** live **129** (host modeline/Dir header/content geometry) shares `host_render.c`/README/PPM tests; 145 owns Buffers page-key dispatch ordering/input handling; 129 owns modeline/Dir header — named function/hunk/test split or serialize; live **131** (Describe Key/ASCII utility views) and **138** (prominent prompt panel) share `host_special_views.c`/`host_input.c`/`host_prompts.c`/README; 145 owns Buffers/Switch prompt filter keys; 131/138 own utility/prompt panels — named split or serialize; live **128/133/134/136/137/139/141/142/143/144** share `host_input.c`/`host_special_views.c`/README/tests in other functions — named ownership or serialize; logic slices **098/130/132/135/140/142/143** production-disjoint (host-only; docs/test numbering shared only); **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only/runner slices), plus logic Dir cards 140/142/143, host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction (filter text never logged), 125 display-buffer page-key contract for non-editing list mode, 098 buffering/ring/select behavior, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "backspace failing in the switch to buf
prompt". While the `C-x b` Switch to Buffer prompt (`prompt_mode` on
`HostBuffers`, filter_edit=1) is open — and similarly while editing the
Buffers list filter via `f`/`/` — Backspace must delete the previous
character of the filter (UTF-8 aware), update the filtered list/status,
and repeated Backspace must clear the filter; at empty filter it is a safe
no-op. Page_Up/A-v/PageDown etc. remain page navigation where documented;
list-mode Backspace (filter not being edited) remains page-up per 125.

## Current state

- "Switch to Buffer" is the pane-local `HostBuffers` list in `prompt_mode`
  (`host-wayland/host_special_views.c` `host_buffers_open_switch` /
  `host_buffers_open_impl`, `C-x b` / command `switch to buffer` /
  `buffers switch`): it sets `h->buflist.filter_edit = 1`,
  `h->buflist.prompt_mode = 1`, opens/uses service-backed Builtin Buffers
  view. Typing filters immediately via `host_buffers_filter_append`;
  `host_buffers_filter_backspace` exists (deletes trailing UTF-8 codepoint
  and calls `host_buffers_filter_changed`), and `host_buffers_key`'s
  `if (h->buflist.filter_edit)` branch has `if (strcmp(seq, "Backspace") ==
  0) { host_buffers_filter_backspace(h, "key"); return 1; }` before its
  `host_buffers_page_key` call (lines ~8863 vs ~8883).
- Bug path: `host_apply_key_seq` (`host-input.c:3449-3458`) dispatches an
  active special pane view:
  ```
  if (host_buffers_active(h)) {
    if (host_key_seq_prefixed(h, key)) ...
    if (host_buffers_page_key(h, key, "key"))
      return 1;
    return host_buffers_key(h, key);
  }
  ```
  `host_buffers_page_key` (`host_special_views.c:8784-8806`) calls
  `host_display_page_key_dir(seq)` (`host_render.c:7574-7586`), which maps
  plain `"Backspace"` to `-1` (page up). So Backspace is consumed as
  page-up **before** `host_buffers_key` can see `filter_edit` and delete a
  character. The same pre-check also intercepts Backspace for the Buffers
  list filter opened with `f`/`/` (not prompt_mode but filter_edit=1), and
  script `key Backspace` goes through the same `host_apply_key_seq` path.
  `host_buffers_key`'s non-filter branch handles Backspace as page-up
  itself (`body`-1 move) and `host_buffers_page_key` handles Space/C-v/A-v/
  Page_Up/Page_Down/C-l; `host_display_page_key_dir` also maps Space to
  page-down.
- Host text input path (`host_apply_text_input` -> `host_buffers_text`)
  handles typed printable chars (`f0`, etc.) but Backspace has no text and
  arrives as key token `"Backspace"` (live Wayland `special_key_token` /
  script key `Backspace`; `C-h` maps elsewhere perhaps). Existing tests
  `host-wayland/tests/095-buffers-modehelp.sh` exercise prompt filter text
  (`text f03`), Backspace in list-mode filter (`text f0; key Backspace;
  text 2`) and page-up via keys in non-edit list, but do not assert the
  actual filter string after Backspace or live prompt-mode editing;
  `tests/160-display-buffer-keys.sh` asserts Backspace page-up on display
  buffers (including Buffers when not editing) and must keep passing.
- README `host-wayland/README.md:4285-4360` documents prompt typing/filter
  (`Switch to Buffer[: <filter>]`, typing filters, Enter/Escape/C-u) and
  list page keys (`Page_Up`/`A-v`/`Backspace` in list mode); log contract
  `buffers_filter event=edit active=1 filter_len=<n> ...` (no filter text)
  and `buffers_status` filter_edit flag; PPM renderer draws
  `Switch to Buffer[: <filter>]` with prompt styling when filter_edit=1.

## Requirements

1. **Fix dispatch so filter-edit Backspace edits the filter.** Ensure
   Backspace (and canonical `BS`/`C-h` alias only if already supported/
   documented in prompt editing) reaches `host_buffers_key`'s `filter_edit`
   branch before any display-buffer page-up interception whenever
   `host_buffers_active(h) && h->buflist.filter_edit`. Simplest is to make
   `host_buffers_page_key` (or `host_display_page_key_dir` caller context)
   refuse Backspace while `h->buflist.filter_edit`, or handle Buffers
   filter-edit keys before calling `host_buffers_page_key` in
   `host_apply_key_seq`; keep the fix local and robust for real Wayland
   keys, script `key`, and rawkey paths (not just one call site). Backspace
   must delete one UTF-8 codepoint from `h->buflist.filter` (existing
   `host_buffers_filter_backspace` already skips continuation bytes; verify
   empty/ASCII/multibyte/control/2048-bounded filter behavior), update
   filtered rows/selection/scroll/counts/status and log
   `buffers_filter event=edit active=1 filter_len=...` with no filter text,
   redraw prompt/status/PPM; Backspace at empty filter is a no-op returning
   handled (no page jump/close/wrong selection); repeated Backspace erases
   typed query (`f03` → `f0` → `f` → empty) and restores unfiltered rows.
   `C-u` clear remains; `Escape`/`C-g` cancel/close behavior unchanged.
   Do not delete filter text when filter_edit=0: list-mode Backspace must
   still page-up (125/160), and Page_Up/A-v/Page_Down/Space/C-v behavior in
   both list and prompt modes remains as documented (verify Bred/Trich
   prompt paging: page keys in prompt mode can keep selecting when not
   editing char; Backspace must never page while editing).
2. **Prompt/status/render/selection consistency.** After filter edit via
   Backspace, row count/total/selection/scroll clamp correctly; selected
   row stays deterministic (first/selected) per existing filter-change
   logic; `buffers_filter` event/edit logs `source=key` and counts;
   visible status `Switch to Buffer[: <filter>]` shows updated text and
   redacted log-safe status; PPM frame changes; arrow Up/Down/j/k/n/p etc
   still move selection, Enter switches selected row, `g` refreshes,
   `f`/`/` filter in Buffers mode Backspace now works similarly, prompt
   mode Escape returns to previous view (existing builtin_return_focus
   logic), click/pointer hit/scroll unaffected. Preserve bounded filter
   size/control-character sanitization and no secret/path/filter text leak
   in logs (README docs update for prompt editing).
3. **Tests/docs/non-negotiables.** Extend `tests/095-buffers-modehelp.sh`
   with assertions that `C-x b` prompt `text f03; key Backspace` yields
   filter `f0` (count/rows/status/logs show filtered result; Backspace again
   yields `f`/empty; no row/page-up jump; Enter switches expected row),
   multibyte/UTF-8 backspace, Backspace empty no-op, `C-u` clear, Buffers
   `f`/`/` filter Backspace editing, and real rawkey Backspace evdev path
   if feasible; add focused test or extend 095/test-headless for script and
   live key paths, prompt PPM/status, redaction/token non-leak, selection
   clamp. Keep `tests/160-display-buffer-keys.sh` non-editing Buffers
   Backspace page-up passing and `tests/125/148` display-buffers behavior
   intact. Update `host-wayland/README.md` and TEST-COVERAGE filter editing
   text (Backspace deletes filter char; page keys; no secret leak). Preserve
   C host + Go logic service split, canonical contracts, 075 path-attempt
   policy, role/capability checks, redaction, 125 display-buffer page keys,
   098 Builtin Buffers semantics, 124 palette baseline, 106 cwd; no logic
   service/PROTOCOL/option-schema/theme/benchmark changes; no `LEDGER.md`/
   `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused/extended `host-wayland/tests/095-buffers-modehelp.sh`,
  `tests/160-display-buffer-keys.sh`, new/extended prompt-filter test and
  `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS twice for
  focused tests and once full (document unrelated flake rerun);
  `test-headless.sh` Buffers section PASS.
- PPM/log evidence: C-x b prompt open (`prompt_mode=1 filter_edit=1`),
  type `f03` -> rows/count filtered; Backspace logs `buffers_filter event=edit
  active=1 filter_len=2 ... source=key`, status shows `Switch to Buffer:
  f0`, rows/selection corrected; repeated Backspace clears to unfiltered;
  empty Backspace no-op; UTF-8 deletion whole codepoint; list-mode Backspace
  still page-up in 160; Buffers `f` filter Backspace edits; PPM changes and
  no filter text/token/secret leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-145"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-145-switch-buffer-backspace "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk/test splits
  with active host cards 129/131/138 (shared `host_special_views.c`/
  `host_input.c`/`host_render.c`/README/PPM tests). Commit WIP after each
  compiling milestone; report branch, hashes, tests, results, PPM/log
  evidence, residual risks.
