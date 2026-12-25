# 159 — `C-u` universal-argument prefix behavior for open file (path/URL at point)

Status: done 2026-12-25 — merged `1596191` (rebased `4b1b05a`+`c5a153e`/`936f99a` onto main `9f6ce11`; TEST-COVERAGE conflict union): host `C-u` universal argument pending prefix (arg 4 / `C-u C-u` 16, pending display/cancel/consume, VC-equal preservation, prompt-local C-u) + `C-u C-x C-f` open-file at point path/URL detection (`U.urlAt` token, `file://`, `%20` decode, `~/`, `/`, ANSI strip, boundaries/punctuation/relative/https/oversized/NUL/invalid UTF-8, `file://host` pathname/query strip), dim ghost placeholder panel, prefill/Enter exact open/edit/Tab/cancel, non-editable Dir blank, rawkey/profile/A-x/script, PPM legacy/windowed/scale/narrow; `tests/183-cu-open-file-at-point.sh` 756 lines, `test-keys.sh` rawkey live; README/TEST-COVERAGE updates. Gates: worker focused 183/086/099/130/097 twice PASS, full host 121/121 PASS 168.4s? (log t159-full-final2.log PASS), test-keys PASS; lead post-rebase build + focused 183/086/099/130/097 PASS 5/5 4.4s, test-keys PASS; canonical rebuilt fresh. Residual: placeholder/at-point detection is host-side bounded token/path parsing per card; no logic-go changes.
Priority: p1
Area: host universal-argument prefix routing + open-file at-point detection/prompt / tests+docs
Verified against: main `91d975a` (2026-12-25; planner sync #72; 131/134/137/149/158/159 merged; 150/151/160 WIP; 152 branch base; 153-157 queued)
Touches: `host-wayland/{host_input.c,host_commands.c,host_prompts.c,host_internal.h,README.md,TEST-COVERAGE.md,test-keys.sh,tests/099-globalkeys.sh,tests/086-open-prompts.sh,tests/097-yn-prompt.sh/tests/130-pending-status.sh if prefix,new focused C-u open-file at-point test,affected prompt/PPM tests}`; no logic-go service/PROTOCOL production changes expected (path lookup/open-file existing contract; host point/line/cursor extraction from service snapshot/core slice); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **086** open file/dir prompts + suggestions, **130** pending prefix UI, **099** globalkeys/A-g/C-u VC prefix, **087/139** prompt editors, **124/064/070/106/116/127** baselines; existing `host_key_global_prefix_token`/`host_global_key_apply` C-u handling currently only `C-u C-x v =`, open-file prompt `host_prompt_open("open-file")`/file prompt refresh/suggestions/host prompt input logic need at-point path prefill/placeholder/URL parsing and universal argument context. **Split required (named sections):** merged **133** modified-on-disk popup shares prompt/overlay/input/commands; named function split or serialize; merged **129** host modeline shares input/prompts? minimal, named split; **138** prominent prompt panel shares `host_prompts.c` prompt draw/geom and input; 138 owns panel rendering, 159 owns open-file prompt prefill/at-point/universal-argument semantics — named hunk/test split or serialize; **145** switch prompt Backspace/prefix pending shares `host_input.c`/host_prompts in other functions; coordinate named split; **146** close/quit prompt state shares host_prompts; **139** function keys/profile prefixes shares host_input prefix dispatch; 139 owns F-key/profile/describe capture, 159 owns C-u universal argument/open-file atPoint — named function split or serialize; **131** Describe Key buffer may reflect `C-u`/open file command metadata; **134** clear echo, **136** Docker UI, **137** ruler, **140** profile go, **141** close all, **142-158** share host input/commands/prompts/README/tests in other functions — named ownership/split or serialize; **098/130/132/135/156** logic slices production-disjoint (docs/test numbering only); **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), logic-only cards **098/130/132/135** with docs/test splits, host cards only with named function/test-hunk splits or after serializing (129/130/132/133 merged baselines). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction (prompt text/path logs redaction existing policy; no secret leakage of token/path beyond prompt semantics), 086 open prompts suggestions/descent/recents/root rules, 087/139 prompt editor behavior, 130 pending prefix display/cancel rules, 124 palette baseline, 106/140 cwd open-file base rules, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing the c-u prefix behavior bred had
for open file". In Electron Bred:
- `C-u` is bound to `universal argument` (`js/bred.mjs:437, 1453`),
  `Cmd.setUniversal()` multiplies `$universal` (init 1 → 4 after one C-u,
  16 after two consecutive C-u? `Cmd.universal(cmd)` returns `$universal`
  and resets except consecutive Universal Argument; `Em` passes it as
  command callback first arg `u`); `open file` command
  `Cmd.add('open file', openFile)` receives `(u)` and calls
  `Prompt.file({ atPoint: u == 4, create, hist, open })` — single C-u
  (`u == 4`) enables at-point behavior (`C-u C-u` u=16 does not match Bred
  `u == 4` predicate; document exact semantics/tests).
- `Prompt.file atPoint` (`js/prompt-file.mjs:404-443`): when current pane
  is an editor view and atPoint true, takes `l = p.line()`, `pos =
  p.pos().col`, runs `U.urlAt(l,pos)` (`js/common-util.mjs:186-212`):
  - empty line or char at cursor is `' '` → no URL;
  - scan left from pos until a space (advance past space/break), slice
    line from there, strip ANSI (`stripAnsi`), take first space-delimited
    token;
  - if token starts `~/` → `'file://' + home() + token.slice(2)`; if token
    starts `/` → `'file://' + token`; else parse `new URL(token)` (can be
    `file://`, `https://`, etc);
  - if URL protocol `file:` set `ph = url.pathname` (percent-decoded? URL
    pathname property; verify `%20` etc behavior); set prompt buffer
    `placeholder = ph` (ghost hint when prompt text empty; reuse/persist
    prompt buffer placeholder; Bred `buffer.opts` clearing autocomplete etc);
  - Bred prompt-file `refresh` lists current dir; placeholder is visible
    hint/path at point, and prompts `Prompt.ask` fallback uses placeholder
    when submit text empty (`js/prompt.mjs:728/778` general fallback). Need
    match Bred/owner expectation for open-file: C-u C-x C-f prompts with
    path/URL-at-point prefill/hint and Enter opens it (no file creation
    unless intended? Verify Bred actual open-flow and test; owner specifically
    calls missing C-u prefix behavior; card requires deterministic
    prefill/placeholder behavior + Enter opening detected file path and
    cancel/no mutation semantics, documenting any Bred-specific quirk).
- Trich current state: `host_key_global_prefix_token`/
  `host_key_seq_prefixed`/`host_global_key_apply` recognize `C-u` only as
  service pending prefix for `C-u C-x v =` (vc equal branch) and
  `C-u C-x`/`C-u C-x v`; `host_apply_key_seq` pending-prefix combine forms
  `C-u <tok>`; `C-u C-x C-f` hits `host_global_key_apply` `strncmp "C-u "`
  branch rest `"C-x C-f"` unrecognized → `host_key_empty` swallowed; no
  generic universal-argument state/command (`universal argument` command
  absent), no `atPoint` open-file detection/placeholder; `open file` command
  handler / `C-x C-f`/C-x C-f request (`host_commands.c:6065-6074,
  8191`) opens blank `open-file` prompt; core path `C-x C-f` prompt handled
  similarly; prompt file suggestions/recents/descent tests 086; no tests
  for C-u open file (except 099/144 C-u C-x v =). Host prompt
  buffer/editor `host_prompt_text`/placeholder rendering supports suggestions
  but no placeholder/ghost at-point path field; host cursor point line
  available via service entry `e->text`/point or `host_service_cursor_
  display_col`/host_get_point and core slice; open-file prompt submit/resolve
  accepts absolute/relative paths with 106 active cwd; URL `file:` path
  conversion should yield path/absolute path for open-file request (do not
  pass URL string as path), https URL should probably open? Bred openFile
  with URL placeholder path only if protocol file; if non-file URL
  placeholder not set (ph undefined); Card focus file paths/URLs at point
  for open-file, handle URL protocols safely/document (do not launch external
  without explicit command; perhaps non-file URL in text should be ignored
  for open-file placeholder or copied prompt? Bred only sets placeholder if
  protocol file; match Bred).
- Tests: 086 open prompts covers open-file prompt typing/local/paths/
  suggestions; 099 globalkeys C-u VC; 130 pending status C-u perhaps; need
  new tests for C-u prefix + open-file at-point token extraction/ANSI/tilde/
  absolute/relative? Bred only file URL for `~/`//`/` URLs; relative path
  without URL not recognized by `urlAt` (plain token `foo.txt` fails URL
  parse → no placeholder unless looks like URL? Bred `urlAt` only treats
  `~/`, `/` absolute, or URL scheme; owner likely wants path at cursor from
  code/text like `open file` link `file:///path` or `/path`; test
  `file:///tmp/a.txt`, `~/foo.txt`, `/abs/path.txt`, relative/plain token
  behavior per Bred exact (no detection), ANSI colored path, spaces/URLs).

## Requirements

1. **Universal-argument prefix semantics (at least C-u + open file).**
   Implement host universal-argument state/pending prefix for `C-u` consistent
   with Bred `Cmd.universal`/`setUniversal`: one C-u gives argument 4 (so
   `C-u` followed by `C-x C-f`/command open file triggers at-point mode);
   repeated/consecutive C-u accumulates/multiplies per Bred (verify Bred
   exact values: `setUniversal` `*=4` with `universal` preserving count
   while last cmd Universal Argument; one C-u =4, C-u C-u =>16? test Bred
   flow or document exact chosen semantics; at minimum single C-u must
   work and pending prefix shows `C-u`/`C-u C-x` status consistent 130
   pending display/cancel), cancellation with Escape/C-g/C-x other keys/
   prompt open clears/consumes argument appropriately, non-force command
   resets universal arg after use, prefix does not break existing `C-u C-x
   v =` branch mode (keep vc equal branch behavior, possibly unify through
   universal arg mechanism preserving tests 099/144), existing C-u in
   prompts (clear filter/line, 086/139/145) remains prompt-local and never
   leaks universal arg; profile/Dir s pending prefixes interact cleanly
   (C-u C-x C-f, C-u + A-x command open file?) — Bred `universal argument`
   command registered A-x/describe-key/profile/script? Add command/describe
   metadata; rawkey/script tests; `C-u` key tokenization exists (format ctrl
   token C-u). Sequence: `C-u`, `C-x`, `C-f` pending prefix chain should
   keep `C-u` arg through `C-x` prefix and dispatch `open-file` with
   universal arg=4; also direct `C-u` then A-x execute `open file`?
   Bred `Cmd.universal` applies to any next command incl A-x picker execute
   open file? Determine/implement reasonable path, document/test.
2. **At-point open-file path/URL detection and prompt behavior.** With
   universal arg 4 (single C-u) on `open file` command/key (`C-u C-x C-f`,
   `C-u` + command/profile/script if supported), inspect focused editable
   view (service editable text/point, core slice; non-editable Dir/Code/
   output/Markdown etc → no at-point detection, open normal blank prompt or
   documented safe no-op; Bred only if `p.view.ed`), extract token at point
   mirroring Bred `U.urlAt`: empty line/cursor on space → none; scan left
   to space (advance past space), take substring/first space-delimited token,
   strip ANSI SGR sequences; recognize `~/` → `file://$HOME/...`, absolute
   `/...` → `file:///...`, generic URL via safe parser; if protocol `file:`
   derive path (URL decode/path semantics, reject/control-sanitize/NUL/
   invalid UTF-8/oversized; handle `file://host/path`? Bred URL.pathname
   host semantics; document safe conversion to local path; no network
   access/open external in this card); if non-file URL/no parse or no token
   → fall back to normal empty open-file prompt (no placeholder/hint; or
   Bred placeholder only file protocol; match Bred). Show detected path as
   prompt placeholder/hint or prefilled text per verified Bred behavior,
   ensuring user sees the path/URL at point clearly and Enter/submitting
   open-file uses that path (resolve against filesystem/106 active cwd
   rules, file URLs absolute; open file prompt suggestions/listing then
   update to detected path and selected candidate? Mirror Bred `Prompt.file
   atPoint` placeholder + Bred prompt Enter-empty placeholder fallback if
   applicable; verify with Bred oracle and implement a deterministic
   useful behavior: pressing Enter on unchanged/empty prompt opens detected
   file path, editing replaces/edits it normally, Tab suggestions/recents/
   descent/paths still work, Escape/C-g cancels no request/mutation). Display
   path safely/bounded/truncated/redacted (no token/secrets in logs;
   sensitive path redaction rules preserved; logs additive structured
   `host_prompt_open`/`host_open_at_point` event source=key|command,
   arg=4, found=1, protocol=file, bounded path maybe log-safe policy existing
   open prompt logs text? follow 086/redaction; don't log raw prompt text).
   Normal `C-x C-f`/command open file without C-u remains blank prompt
   unchanged. Existing open-file direct path/command/script resolve rules
   (relative active cwd 106, `~user` safety, directory descend, create
   missing? `open-file` prompt create vs existing path behavior 086) keep
   working; `C-u` with open-dir? Bred openDir doesn't use u (no at-point),
   keep/no change; C-u with other commands no unintended behavior.
3. **Tests/docs/non-negotiables.** Add focused host test(s) covering real
   rawkey/script/`C-u C-x C-f` and A-x/command/profile variants: focus
   editable lines containing `file:///abs/file.txt`, `/abs/path with
   space.txt` URL-encoded `%20`, `~/foo.txt`, ANSI-colored path, token
   start/end/space/middle punctuation, relative `foo.txt` (no URL per Bred),
   https URL (no file placeholder), empty line/cursor on space, multiline/
   Unicode/wide/long token bounds; assert prompt open with detected path
   placeholder/prefill and Enter opens exact file (service open-file request
   path/response/active editable), Escape/C-g cancel no request, editing
   prompt normal, suggestions/recents/descent/path validation still work;
   normal C-x C-f no at-point; C-u C-x v = still works; pending prefix
   status/cancel 130 regression; non-editable surfaces safe; prompt PPM dark/
   light/modern/scale2/narrow showing placeholder/path hint; logs/redaction/
   token/path non-leak policy (path maybe displayed prompt but logs safe/
   bounded per existing rules). Extend `tests/086-open-prompts.sh`,
   `test-keys.sh`, `tests/099-globalkeys.sh`, `tests/144-vc-equal.sh` if
   shared C-u pending changes, affected prompt/PPM tests; update
   `host-wayland/README.md`/TEST-COVERAGE pending/universal argument/open
   file at-point behavior. Preserve C host + Go logic service split,
   canonical contracts, 075 path-attempt policy, role/capability checks,
   redaction, 087/139 prompt editor semantics, 086 open prompt
   suggestions/recents/descent/roots, 130 pending prefix display/cancel,
   106 file cwd, 124 palette baseline, 129/130/132/133/138/145 pending
   splits; no logic-go service/PROTOCOL/option-schema/theme/benchmark
   changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused C-u open-file at-point test + `tests/086-open-prompts.sh`,
  `test-keys.sh`, `tests/099-globalkeys.sh`, `tests/130-pending-status.sh`
  (if pending config), `tests/144-vc-equal.sh`, affected prompt/PPM tests
  and `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS twice
  focused and once full (document unrelated flake rerun); docs updated.
- Evidence: `C-u C-x C-f` real/script/A-x flow shows pending C-u/universal
  arg and open-file prompt with detected path from cursor token (`file://`,
  `/`, `~/`, ANSI, URL-encoded); Enter opens exact file, edit/Tab/recents/
  cancel unaffected; plain C-x C-f unchanged; non-file URL/relative token
  per Bred exact; non-editable surfaces safe; C-u C-x v = branch preserved;
  placeholder/PPM dark/light/modern/scale2/narrow; logs redacted/bounded,
  no secret/token leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-159"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-159-cu-open-file "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  active 129/132/133 and host cards 130/138/139/145/146/147/148/149/150/
  151/152/153/155/157/158. Commit WIP after each compiling milestone; report
  branch, hashes, tests, results, PPM/log evidence, residual risks.
