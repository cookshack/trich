# 151 — Bred Spell Check Word At Point (`A-$`) / prompt / click parity

Status: done 2026-12-25 — merged `761dfd8` (rebased `bbd0f48`..`cb6b0d4` onto main `6ea812c`; TEST-COVERAGE/099/test-keys conflicts resolved; EAD remnants cleaned): host-local offline C spell backend `host_spell.c/.h` + vendored 82,765-entry frequency dictionary under `data/spell/` (MIT/provenance), `spell check word` prompt, `spell check word at point` A-$ real rawkey/script/A-x/profile/describe-key/command-list, `spell check word at click` pointer fallback, wordAt extraction, frequency-ranked suggestions `OK` vs yell top+(OR ...)/`??`/loading/unavailable states, Dir/Code/output/Markdown read-only no-ops, status/messages/logs redaction, PPM themes/narrow/scale2; `tests/186-spell-word-at-point.sh` 574 lines (full only # fast:0), extended globalkeys/messages/test-keys/host_unit; README/TEST-COVERAGE/PROTOCOL docs. Gates: worker focused twice PASS + host-unit 861/0; lead post-rebase build + focused 186/099/101/095/084 PASS 5/5 twice + test-keys PASS twice; host_unit 861/0; full host gate covered by main final gate (worker full attempt had test-keys under load flake, standalone PASS). Residual: offline dictionary asset 1.3MB; host-only no service op; full-only test excluded from fast tier.
Priority: p1
Area: host spell-check word extraction/commands/status + offline dictionary/suggestion backend (C host or Go logic service additive) / tests+docs
Verified against: main `5d429d9` (2026-12-25; planner sync #74; 151/152/153/160 WIP; 154-157 queued)
Touches: `host-wayland/{host_commands.c,host_input.c,host_prompts.c,host_render.c if status/overlay,host_special_views.c if context click/menu,host_internal.h,README.md,TEST-COVERAGE.md,new focused spell-check test,affected key/describe/status/prompt/PPM tests,test-headless.sh}`; offline dictionary assets `logic-go/assets/spell/*` or `data/spell/*` + provenance/README, and/or additive `logic-go/{spell.go,*_test.go,service.go,cmd/trich-service/main.go if dictionary load,PROTOCOL.md}` if lookup/suggestion lives in service; `bin/trich-*` tests/docs for assets/package if needed; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none, but choice of host-only vs additive logic-go `spell` service op affects production-file overlap with in-flight **130/132** (`views.go`/`service.go`/PROTOCOL) and **135** Docker/backend **098**; prefer host-local deterministic dictionary/lookup implementation using plugin/extension-style module or bounded C helper if no service op needed, or additive service op with named function/hunk split and lead approval; **Flashlight?** no external plugins. **Hard file conflicts:** none active; merged **064/070/106/124/127/099/100/101** baselines; Bred oracle `ext/spell/spell.mjs`, `ext/spell/lib/*` (spellchecker-wasm js/wasm, frequency_dictionary_en_82_765.txt, frequency_bigramdictionary_en_243_342.txt) is external dev-container oracle only (do not require runtime dependency on ~/src/bred). **Split required (named sections):** active **129** (host modeline) and **132/133** (Markdown disk popup) share host README/render/tests in other functions only; named split or serialize; **138** prompt panel shares `host_prompts.c` prompt rendering/editor; 138 owns prompt panel geometry, 151 owns `spell check word` prompt submit/check; named function split or serialize; **139** function keys/A–$ key handling shares `host_input.c` key tokenization/general command keys; 139 owns F-key tokenization/profile/describe capture, 151 owns `A-$` binding/command dispatch — named hunk split or serialize; **145** switch prompt Backspace shares `host_prompts.c`/host_input in other functions; **146** close/quit prompts share host_prompts; **131** Describe Key/ASCII utility views may display Spell command entries; coordinate named split; **134** clear echo on input shares status echo clearing; **140/147** profile/goto/cwd separate; **141** close all buffers separate; **142/143/144/148/149/150** share host render/commands/tests/README in other functions — named ownership/split or serialize; **098/130/132/135** logic service slices share `service.go`/PROTOCOL/tests only if additive spell service op chosen — named hunk split/serialize with lead; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), pure host renderer cards **149/144/148** with named splits; logic slices only if named service/PROTOCOL split; host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, 087 prompt editor behavior, 100/097 inline prompts/status, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing breds Spell Check Word At Point".
Electron Bred's `ext/spell/spell.mjs` extension provides commands:
`spell check word` (prompt `Check spelling of`), `spell check word at
point` (default key `A-$`), and `spell check word at click` (context-menu
`Spell Check Word` item, left click at click point), using an offline
SymSpell WASM checker with an English frequency dictionary + bigram
dictionary; status says `OK` for correctly spelled words, otherwise yells
the top suggestion plus up to 4 alternatives `(OR ...)` (or `??` when no
word/results), and `Spell checker still loading` if not initialized yet.
Trich host currently has no spell-check command/key/dictionary; add parity
including offline dictionary/suggestions, current word extraction, prompt,
A-$ binding/describe-key/A-x/profile/script hooks, status/log behavior,
and tests/docs, preserving redaction/non-leak.

## Current state

- Bred oracle `~/src/bred/ext/spell/spell.mjs`:
  - Ext imports `./lib/spellchecker-wasm.js`; `Checker =
    globalThis['spellchecker-wasm'].SpellcheckerWasm`; `initSpell()` fetches
    wasm + `frequency_dictionary_en_82_765.txt` + optional
    `frequency_bigramdictionary_en_243_342.txt`, `new Checker(handle)`,
    `prepareSpellchecker(wasm, dict, bigram)`. While checker null,
    `check()` yells `'Spell checker still loading'`.
  - `handle(results)`: if results nonempty and includes exact `term` →
    `Mess.say('OK')`; else if results nonempty → `corr=''`; if
    `results.length > 1`: `corr = ' (OR'`; for `i=1; i<5 && i<length; i++`
    `corr += ' '+results[i].term`; if `length > 5` `corr += '...'` else
    `corr += ')'`; `Mess.yell(results[0].term + corr)`; else
    `Mess.yell('??')`.
  - `wordAt(l,pos)`: if line length 0 → 0; if `l[pos] == ' '` → 0; move
    `pos` left until `l[pos] == ' '` (increment past space/break), slice
    from pos, split(' ')[0] return first space-delimited token (punctuation
    stays part of word; cursor positions/end-of-line/clamped col semantics
    as Bred; verify HTML line text/Unicode/CJK spacing behavior); empty
    line/space at point → falsy word → `Mess.yell('??')`.
  - `check(word)`: `term=0`; if checker: `term = word.toLowerCase()`;
    `checker.checkSpelling(term,{includeUnknown:false, includeSelf:true,
    maxEditDistance:2, verbosity:2 /* All */})` (results callback later).
  - `checkAtPoint(view)`: `l = view.line; pos = view.pos.col; word =
    wordAt(l,pos); if word check(word) else Mess.yell('??')`.
  - Commands: `Cmd.add('spell check word', () => Prompt.ask({text:
    'Check spelling of', nest:1}, text => check(text)))`;
    `Cmd.add('spell check word at point', () => checkAtPoint(
    View.current()))`; `Cmd.add('spell check word at click', (u,we) =>
    if left mouse: view.goXY(lastContext x/y); checkAtPoint(view))`;
    `Em.on('A-$', 'spell check word at point')`; `free()` removes
    commands and `A-$` binding on extension unload. Context menu adds
    `Spell Check Word` command for panes (js/win.mjs appendSpell).
  - `ext/spell/lib` contains `spellchecker-wasm.js`, `.wasm`,
    `frequency_dictionary_en_82_765.txt`, `frequency_bigramdictionary_en_243_342.txt`
    (SymSpell edit distance 2, frequency-sorted suggestions, compound
    support from bigram dictionary). Extension is optional in Bred but
    owner requests feature parity in Trich native.
- Trich repo grep shows no spell implementation (`spell`, `spellcheck`,
  dictionary assets, `A-$` binding/commands absent); host key tokenization
  (`format_alt_token`) handles A-<letter>/A-Del/A-= etc; `$` shifted `4`
  produces token `$`; check `format_alt_token`/`handle_key_event` support
  for `A-$` (Alt+Shift+4/US layout) and script `key A-$`/rawkey path.
  Host command registry (`host_commands.c:8000+`) has no spell commands;
  host prompt system supports editable prompt kinds (`host_prompt_open`,
  `host_prompt_submit`); host status `say`/`yell`/messages lifecycle exists
  (todo 101/134; hot yell/redaction rules); host renderer editable view
  text/point/cursor available via service snapshot (`e->text`,
  `e->point_line`/cursor col or host_service_cursor_display_col; core slice
  `slice_current_text`/point); no right-click context menu in native host
  likely (check `host_input.c` button handling/host_special_views context
  menu) so `spell check word at click` may need host pointer-click hook or
  document click path if no context menu; owner specifically calls out
  Word At Point.
- Existing tests/README: `101-messages.sh` say/yell/hot echo status,
  `099-globalkeys.sh`/`test-keys.sh` A- keys, `test-headless.sh` core/
  service command registry/describe-key/context, `084-m8-describe-ui.sh`
  describe-key metadata. No spell tests/assets/scripts. Need pick
  dictionary packaging with license/provenance and offline deterministic
  behavior (no network runtime; do not depend on ~/src/bred path).

## Requirements

1. **Dictionary + suggestion parity offline.** Provide a bundled offline
   English frequency dictionary and optional bigram data/algorithm giving
   Bred-like spell check: exact dictionary membership + spelling suggestions
   ranked by frequency with max edit distance 2 (SymSpell-style deletion
   candidates or equivalent deterministic algorithm), includeSelf true,
   unknown false, all suggestions up to cap; if compatible dictionary files
   are vendored/derived from Bred ext/spell or another open frequency list,
   include provenance/license/README and avoid runtime dependency on
   `~/src/bred`; bounded memory/startup/load cost (no benchmark card; just
   sensible load/lazy init and no huge startup regression), deterministic
   results and word case-insensitivity via lowercase lookup (Bred exact
   `toLowerCase()`; document apostrophes/hyphens/digits/punctuation behavior,
   Unicode handling). Decide architecture respecting C host + Go logic
   service split: either host-local implementation (C helper + shipped data
   file read bounded at startup/lazy) or additive logic-go service op
   `spell`/`spell-check` with dictionary/suggestion backend and host request
   (if service op, additive PROTOCOL contract, normalized bounded response
   `ok/word/known/suggestions[]/loading/error` no raw arbitrary content in
   logs, role/context/redaction rules, named hunk splits vs active
   130/132/135; host remains responsible for word extraction/status/UI).
   If host-local, add asset path resolution relative to installed app dir
   (like About/A-g e app dir) with fallback/bundle install/build updates and
   graceful `Spell checker still loading`/unavailable yell rather than
   crash; lazy async loading where practical but deterministic tests can
   expose ready/loading states via script hook/env/fixture (avoid
   timing flake). Keep binary/asset size bounded/reasonable and documented;
   no network fetch, no shell/subprocess, no external spell binary dependency
   unless explicitly optional fallback documented (prefer bundled).
2. **Commands/key/word extraction/status parity.** Register host commands
   `spell check word at point` bound to `A-$` (Alt+Shift+4 `$` token; ensure
   script/rawkey/profile/describe-key backing; `A-$` defaults may collide
   nothing existing—verify test-keys/099 mapping), `spell check word`
   (editable prompt with text `Check spelling of`, Enter checks normalized/
   bounded prompt text, Escape cancels; preserve prompt editor redaction/
   history/log rules), and `spell check word at click` (if native context
   menu exists, add `Spell Check Word` menu item/left-click path; if no
   context menu, implement/documented command hook with pointer coordinate/
   test fixture or note click parity residual while point/prompt work).
   Word-at-point extraction from focused editable service/core view:
   implement Bred `wordAt(line, cursor_col)` semantics (space-delimited token
   containing/adjacent to cursor per Bred; empty line or cursor on space →
   no word; verify Bred exact cursor at token end/start behavior with tests,
   clamp col, tabs/wide chars/display vs byte columns documentation, UTF-8
   safe, long lines bounded, wrapped lines); focused Dir/Code/output/
   Markdown/read-only surfaces → structured no-op/yell (`??` or context
   error consistent with editable-only commands; Bred only works on Ed
   views? check `View.current().line/pos` for non-ed); no mutation of
   buffer/point (except click `goXY` where applicable). Check result
   handling: known exact word → say `OK` (case-insensitive dictionary match
   as Bred `toLowerCase`), unknown → yell top suggestion + `(OR ...)`
   up to 4 total alternatives formatting exactly Bred; no suggestions →
   yell `??`; empty/no word → yell `??`; loading state → yell
   `Spell checker still loading`; dictionary unavailable error structured/
   yell no crash. Status uses existing say/yell/hot/clear-on-input semantics
   (todo 134 may change clearing; coordinate), logs/redaction must not leak
   arbitrary buffer text/secret tokens in log-safe logs (visible status
   shows spelling result; prompt text logs follow existing prompt redaction;
   consider not logging checked word/suggestions raw in info logs or redact
   secret/token patterns per policy; tests token non-leak).
3. **Tests/docs/non-negotiables.** Add focused host (and service if used)
   spell-check test + fixture dictionary (small deterministic controlled
   dictionary or real dictionary tests with known words/misspellings/
   suggestions/edge words): real rawkey/script `A-$`, command
   `run spell check word at point`/A-x/describe-key/profile; prompt
   `spell check word` type word/Enter/Escape/cancel/UTF-8/empty/secret;
   click command/pointer if implemented; word extraction cases at start/
   middle/end/double spaces/leading spaces/punctuation/apostrophe/hyphen/
   tab/UTF-8/long line/empty; cursor on space/no word → `??`; known word
   exact/case `OK`; misspellings suggestions ordering/format top + `(OR
   a b c d...)`/`...`/no suggestions `??`; loading state; read-only/Dir/
   Code/output/Markdown surfaces no-op/yell; status say/yell/hot/log
   redaction & PPM/messages; hidden-tab/split/narrow/scale2/dark/light/
   modern PPM for yell/say; restore/startup/asset-missing graceful; no
   network/subprocess; token/secret/buffer-content non-leak. Extend
   `tests/099-globalkeys.sh`, `test-keys.sh`, `101-messages.sh`, describe/
   registry tests where mode/key metadata changes; update
   `host-wayland/README.md`/TEST-COVERAGE and logic-go PROTOCOL/README if
   service op/dictionary assets added; add build/install/copy rules for
   dictionary asset(s) so production binary finds them (document asset path).
   Preserve C host + Go logic service split, canonical contracts, 075
   path-attempt policy, role/capability checks, redaction, 087 prompt
   editor semantics, 100/097 inline prompt behavior, 101 say/yell/messages
   lifecycle (pending 134 coordination), 124 palette baseline, 106 cwd,
   127/129 pending modeline geometry; no option-schema/theme-engine/
   benchmark/latency cards; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
   edits.

## Acceptance

- Focused spell-check test + affected key/describe/status/prompt/PPM tests
  + `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS twice
  for focused and once full (document unrelated flake rerun); Go tests PASS
  if service helper added; asset/build checks PASS; docs updated.
- Evidence matrix: A-$ on known/misspelled/uncommon word shows `OK` vs
  yell suggestion format matching Bred (including `(OR ...)` ordering/cap
  and `??` for no word/no suggestions/loading), word extraction boundaries/
  UTF-8/punctuation/empty/cursor positions, prompt Enter/Escape/paste,
  click path if implemented, real rawkey + script + A-x/describe/profile,
  Dir/Code/output/read-only safety, status/log/PPM dark/light/modern/narrow/
  scale2, asset-missing/loading graceful, no token/secret/buffer text leak,
  no network/subprocess.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs/assets/provenance, residual limitations. Do not edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-151"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-151-spell-check "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  in-flight 129/130/132/133 and host cards 131/134/138/139/141/145/146/149/
  150; prefer host-local assets unless lead approves additive service op and
  named split. Commit WIP after each compiling milestone; report branch,
  hashes, tests, results, PPM/log evidence, residual risks.
