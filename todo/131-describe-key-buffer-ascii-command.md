# 131 — Bred utility buffers: `C-h k` Describe Key buffer + ASCII chart command

Status: done 2026-12-25 — merged `6ce240d` (rebased `c266818`..`63f085b` onto main; host_unit/README/TEST-COVERAGE conflicts resolved): host-local Describe Key buffer + ASCII chart utility views in `host_utility_views.c/.h` wired through input/render/status/scrollbars/commands/script hooks; `C-h k` describe capture then new/reused view with key/command/description/context/mode/surface/found, truthful `host_commands.c`/`host_commands[]` source metadata (line unavailable), `s` -> `source` open/safe no-source/no-service/missing-source paths, close/bury/scroll/page/refresh/overlay lifecycle; `ascii` command opens static reusable 0..127 4x32 table with D/H/B/O/C/ctrl/spec/long columns, default vs `v` verbose, `g` refresh cache generations, wheel/scrollbar/page/scroll, core+service/split/focus/bury; `tests/178-describe-key-ascii.sh` + host_unit; updated affected 080/084/085/088/091/092/095/096/103/107/109/114/142/158/160/171/test-editops for Describe Key view close semantics; README/TEST-COVERAGE docs. Gates: worker focused 9-test batch twice PASS, host-unit 543/0, full host 118/118 PASS pre-rebase; lead post-rebase focused 178/080/084/085/088/091/092/095/096 PASS 9/9 14.1s, host-unit 810/0; canonical rebuilt fresh. Residual: built-in source line unavailable (registry lacks line numbers; source opens line 1); profile/unbound keys safe no-op/status; verbose ASCII bounded single-group repeated-header at 132 lines per card allowance.
Priority: p1
Area: host help/utility views (Describe Key buffer + ASCII table view) / key capture / command registry / input+render+tests+docs
Verified against: main `5b44ace` (2026-12-25; planner sync #71; 134/149 merged; 131/137/158 WIP on main; 159 WIP branch; 150-157/160 queued)
Touches: `host-wayland/{host_special_views.c,host_internal.h,host_commands.c,host_input.c,host_render.c,host_prompts.c if capture prompt,README.md,TEST-COVERAGE.md,tests/084-m8-describe-ui.sh,tests/080-m8-feedback-close.sh,tests/085-profile-config.sh,tests/088-man.sh,tests/091-core-editor.sh,tests/092-modind-cg.sh,tests/095-buffers-modehelp.sh,tests/096-samples-list-nav.sh,affected describe-key prompt/status tests,new focused describe-key-buffer/ascii test,host_unit_tests.c}`;
no logic-go production changes unless existing command/source metadata needs an additive host-only field (prefer host command registry source file); no launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** (`9b339c1`/`6f90141` palette/theme baseline), **127** per-pane modelines, **064** option/host baseline, **070** symbol overlay/bench baseline, **101/100/106/111/116/120/121/125/126** are preserve-only baselines. **Split required (named sections):** live **133** (modified-on-disk popup overlay) and **134** (clear say/yell/echo on typing) and **129** (modeline/Dir header/close) and **128** (active-line/cursor color) and **137** (ruler guide) share `host_input.c`/`host_render.c`/`host_commands.c`/`host_internal.h`/README/PPM tests in different functions; 131 owns Describe Key capture/view/source metadata + ASCII view/command and its tests (084/new), 133 owns disk popup draw/click, 134 owns echo/message clearing dispatch, 129 owns modeline/Dir header, 128 owns palette/active-line/cursor, 137 owns ruler render/options; assign named function/hunk/test ownership or serialize; live **136** (Docker Containers/Details UI) shares host command/special-view/input/render dispatch — 131 owns `describe key`/ASCII view command sections, 136 owns Docker view/commands; named function/hunk split or serialize; **098/130/132/135** logic-go slices production-disjoint (docs/test numbering only), **113** runner files disjoint (test numbering/doc coordination). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/130/132/135** (logic-only service slices), **113** (runner production files disjoint; docs/test numbering only), host cards only with named function/test-hunk splits or after serializing; **118** dependent on 098. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, key capture no-execution/no-mutation guarantees, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "c-h k should open a new buf with the key descr,
like bred / the s binding in that new buf is nb" and "missing breds ascii
cmd". Bring Bred's Describe Key help buffer (including its `s` -> `source`
binding) and ASCII chart utility to the native host.

## Current state

- Electron Bred Describe Key (`~/src/bred/js/about.mjs:348-524`):
  `Cmd.add('describe key')` / `Em.on('C-h k','describe key')` opens
  `mapDescribeKey` capture UI (mini bar), consumes the next key sequence and
  resolves the command through `Cmd.get`/`Em.look` (prefixes/commands).
  On resolution `describe(to, wes)` creates/reuses a `Buf` named
  `Describe Key`, `modeKey: 'describe key'`, and calls `refresh` to render
  `Key:`, `Command:` (bold), `File:` (`.describe_key-file` link) and `Line:`
  (`.describe_key-line`); `source()` opens `Pane.open(file,line)` and
  `Cmd.add('source', ..., mo)` / `Em.on('s', 'source', mo)` is declared in
  Bred's `Describe Key` mode. Owner note says "the s binding in that new buf
  is nb"; Bred oracle `js/about.mjs:518-519` binds `s` -> `source` in the
  Describe Key mode, so the native Describe Key buffer must support `s` as
  `source` (open the described command source file/line when truthful source
  metadata exists; safe status/no-op when absent, with explicit tests/logs;
  do not leave `s` unbound).
  Cancel/Escape returns without state change; no command execution/seq.
- Trich `C-h k` currently (`host_commands.c` `host_open_describe_key`/
  `host_describe_key_input`/`host_describe_report`, `host_special_views.c`
  `host_describe_key`) captures into the top prompt/status only (`Host
  prompt [describe-key]...`, `host_describe_status`, `[describe_key: ...]`);
  it does not open a dedicated buffer/special view. Existing tests
  (084/080/085/088/091/092/095/096) assert prompt/status/describe_key logs.
  Native `describe buffer`/`describe command` already have host special
  views (`HOST_SPECIAL_VIEW_DESCRIBE`/DESCRIBE_COMMAND) with line rendering,
  scrolling, bury/close, script hooks and logs; command registry entries
  have name/description/key/contexts/surfaces but no source file/line.
- Electron Bred ASCII (`~/src/bred/ext/ascii/ascii.mjs`, css
  `ext/ascii/ascii.css`, README `js/README.md` example): `Cmd.add('ascii')`
  opens/reuses one `ASCII` view buffer (`Mode.add('ASCII')`, `Buf.add('ASCII',
  'ASCII', ...)`), static table of codes 0..127 laid out as 4 column groups
  (32 rows): columns D decimal, H hex, B binary, O octal, C character
  acronym/char (`NUL`..`US`, `DEL`, printable char), ctrl `C-@`..`C-_`,
  spec escapes (`\0`, `\a`, `\b`, `\t`, `\n`, `\v`, `\f`, `\r`, `\e`),
  long control names (`Null`, ... `Unit Separator`); default view hides
  B/ctrl/spec/long; `v` toggles verbose (`toggle verbose`) showing all
  columns; `g` refreshes; view is read-only/static; one ASCII buffer reused
  on repeated command. Native host has no `ascii` command/view today.

## Requirements

1. **`C-h k` opens/reuses a dedicated Describe Key buffer/special view.**
   Keep the existing capture prompt flow (`C-h k` prompt captures a key
   sequence verbatim, prefix support, Escape/C-g cancel) and on resolution
   open/reuse a pane-local Describe Key view/buffer in the current pane
   (host special/static view or host-only built-in surface; persistent across
   focus/splits/bury/reopen as existing help views allow; no service context
   mutation/seq bump/no command execution). Render key description clearly:
   key sequence, command name (or unbound), description, context/mode/
   surface/found; add File/Line/source metadata/link only if a truthful
   safe source location can be derived (do not fake line numbers; a stable
   source file/function is acceptable, missing fields shown as unavailable).
   The view must support close/bury/scroll/page keys like existing Describe
   Buffer/About views and script hooks/status/open/close logs; opening/cancel
   leaves prior state untouched; no raw secrets/tokens in logs/status/PPM.
   Bind `s` in the Describe Key buffer to Bred's `source` command (open the
   described command's source file/line when available; safe no-op/status when
   no truthful source exists); add explicit tests/logs/docs for `s` source
   behavior and missing-source handling (do not leave `s` unbound).
2. **`ascii` command + ASCII chart view.**
   Add host command `ascii` (unbound default, Bred-compatible command name
   `ascii`; `describe-key`/A-x/command list discoverable) that opens or
   refocuses a single reusable pane-local ASCII view (mode/key `ascii`,
   read-only/static; no file/service mutation; works core + service contexts
   per host policy, and in splits/focus/bury/close). Implement Bred table
   parity: codes 0..127, 4 groups × 32 rows (or bounded layout that shows
   same rows/order/columns at 800px/narrow), columns D decimal, H hex, B
   binary, O octal, C char (`NUL`..`US`, `DEL`, printable chars), ctrl
   `C-@`..`C-_`, spec escapes (`\0`/`\a`/`\b`/`\t`/`\n`/`\v`/`\f`/`\r`/`\e`),
   long control names; default non-verbose hides B/ctrl/spec/long; `v`/command
   `toggle verbose` shows all columns; `g`/`refresh` rebuilds/kills stale
   cache; read-only/no editing; table bounded/reflow-safe with UTF-8-safe
   printable chars, controls never emitted raw, palette colors readable in
   dark/light/modern/scale2, scrollbar/page/scroll/bury/close keys, partial
   redraw/hash/damage, PPM/logs/tests, token/path non-leak. Keep static ASCII
   content in host (no logic-go service needed; no new dependency/asset).
3. **Compatibility/tests/docs.**
   Update existing describe-key tests/logs where behavior intentionally
   changes from status-only to buffer view (preserve `info describe_key`
   evidence/result fields and capture prompt logs; keep prompt cancel/prefix
   semantics), add focused tests for Describe Key view open/reuse/cancel/
   unbound/key description fields/source link if present/s source binding +
   missing-source no-op/status/close-bury-scroll/PPM/redaction and ASCII
   open/reuse/table rows default vs
   verbose/`v`/`g`/scroll/splits/scale/dark-light-modern PPM/no raw controls/
   token non-leak. Update `host-wayland/README.md` + `TEST-COVERAGE.md`.
4. **Non-negotiables.** Preserve C host + Go service split, canonical
   `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075 path-attempt policy,
   role/capability checks, secret/token/path redaction, key capture safety,
   existing help/About/Describe views; no launcher/bench/option-schema/theme
   engine changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused Describe Key tests (`tests/084-m8-describe-ui.sh`, affected
  080/085/088/091/092/095/096 sections) PASS twice; new focused
  describe-key-buffer + ASCII test PASS twice; `make -C host-wayland check`
  (supported `HOST_TEST_JOBS`) PASS once with unrelated flake rerun documented.
- PPM/log evidence: C-h k captures and opens/reuses Describe Key buffer with
  key/command/description/found/unbound fields; Escape/cancel no buffer/no
  mutation; `s` sources the described command (and safe missing-source
  status) tested/documented; ASCII command opens single
  reused table with 0..127 rows grouped 4×32, default vs verbose columns, v/g
  behavior, read-only/scroll/close/splits/scale/theme PPMs, no raw control
  bytes/tokens/secrets in logs/PPM.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-131"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-131-describe-key-ascii "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Respect named ownership against host cards
  128/129/133/134/136/137 if active; do not edit logic-go production slice
  cards 130/132/135.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
