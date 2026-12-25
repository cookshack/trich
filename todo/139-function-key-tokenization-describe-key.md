# 139 — Function-key tokenization + init/profile binding + describe-key parity (`F1`–`F24`, e.g. `F8`)

Status: done 2026-12-25 — merged `20d71f2` (rebased commits `2a58b5e` tokenize F1-F24/KP_F1-F4 + profile/init grammar validation, `87fbd07` test-keys F1-F24 + describe-key, `4579958` 080/084/085, `a5e6c21` init/launcher fixtures/invalid aliases, `b18b99e` docs, `20d71f2` pending C-c/A-g+F8/chord describe coverage): real Wayland XKB_KEY_F1..F24 (and KP_F1..KP_F4 alias F1..F4) canonical tokens with C-/A-/C-A chords, no synthetic repeat, profile binder dispatch (F8 -> shell command in buffer), C-h k describe-key capture, lowercase/malformed F-key alias rejection on load + init grammar; post-rebase gates: `host-wayland/test-keys.sh` PASS twice, focused 080/084/085/166 PASS (080 new F8/describe section PASS; known later baseline failure `bufkeys dir key A-> first_line 109 != 110` from merged 130 awaiting host 129), host-unit 207/0 PASS, init/init-declarative checks ALL PASS, `go test ./internal/launcher` PASS 2.06s; merged ff-only onto 58c60da, canonical host rebuilt, `bin/trich-build --check` fresh).
Priority: p1
Area: host key tokenization / profile bindings / describe-key capture / init-profile F-key grammar parity / tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_input.c,host_commands.c,host_internal.h,README.md,TEST-COVERAGE.md,test-keys.sh,tests/080-m8-feedback-close.sh,tests/084-m8-describe-ui.sh,tests/085-profile-config.sh,new focused function-key test,affected prompt/keys PPM tests}`; `bin/trich-init.mjs` + init/launcher tests/fixtures if F-key grammar coverage needs parity fixes (`logic-go/internal/launcher/init_config.go` only if divergence found); no logic-go service/views/engine production changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** palette/theme, **127** per-pane modelines, **064/070/086/087/106/116/120/121/125/126** preserve-only baselines; existing `bin/trich-init.mjs` and `logic-go/internal/launcher/init_config.go` already accept `F1`–`F24` via `NAMED_KEY_PATTERN` (verify tests), host profile parser accepts printable `F8` keys. **Split required (named sections):** live **131** (C-h k Describe Key social/utility buffer + ASCII command) shares `host_commands.c` describe-key resolution, `host_input.c` prompt capture and `host_render.c`/`host_special_views.c` display; 139 owns function-key tokenization/profile binding/describe capture/token grammar; 131 owns Describe Key buffer/ASCII views — named function/hunk split or serialize; live **129** (host modeline/Dir header), **133** (modified-on-disk popup), **134** (clear echo on input), **136** (Docker UI), **137** (ruler), **138** (prominent prompt panel), **140** (profile go in Dir buffers) share `host_input.c`/`host_commands.c`/`host_internal.h`/README/PPM tests in other functions — named ownership or serialize; live **128** shares only host tests/README likely; logic slices **098/130/132/135** production-disjoint (docs/test numbering only); **113** runner production files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PPM/test numbering/test-hunk merges and bin README/init docs; lead integrates docs. **Parallel-safe with:** **098/113/130/132/135** (logic-only/runner slices), host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capabilities/redaction, 087 prompt editor/history semantics, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): their init binds `F8` (the real F8 function
key) to a command (see local `out/session/profile-config.json`: `A-g t` →
`go tmp`, `F8` → `shell command in buffer`). Pressing `C-h k` then `F8`
reports `unbound` / fails to resolve; in real use the `F8` binding must fire
and `C-h k` must describe it (or accurately report truly unbound F keys).

## Current state

- `host-wayland/host_input.c` `handle_key_event` builds a token for wayland
  keys: Ctrl/Alt formatters + `special_key_token()` + printable text. There
  is **no case for `XKB_KEY_F1` … `XKB_KEY_F24`** in `special_key_token`
  (or ctrl/alt formatters), and function keys produce no text. On a real F8
  press the key log shows `keysym_name=F8 text=(none) token=(none)` (likely
  `plain_text=0`), so `host_apply_key_seq(h, token)` is never called: profile
  binding lookup (`host_profile_binding_apply`/`host_profile_binding_command`)
  never sees `F8`, and an open `describe-key` prompt never receives `F8`, so
  no resolution/command report happens or the prompt/status appears unbound.
  Script `key F8` and `describe-key key F8` pass the string directly and can
  work, masking the real key path; tests must drive live `rawkey` evdev F keys.
- `host-wayland/host_commands.c`: `host_profile_norm_seq` just trims spaces,
  `host_profile_binding_command`/`prefix` compare normalized raw strings;
  profile config bindings store `F8` as provided (host parser accepts printable
  ASCII keys). `host_describe_find_command` resolves profile bindings first
  (`host_profile_binding_command`) and `host_describe_key_input` splits
  space-separated key tokens and maps `Return`→`Enter`/` `→`Space`.
- `bin/trich-init.mjs` `NAMED_KEY_PATTERN` accepts `F1`–`F24` (and
  `C-`/`A-` prefixes via `validateKeyToken`, 1..16 tokens); `validateKey`
  requires uppercase `F8` (lowercase `f8` invalid). `logic-go/internal/launcher/init_config.go` has matching `namedKeyPattern`. `bin/trich-profile.mjs` accepts key strings for profile commands (check F-key normalization/parity in tests). Existing profile-config fixture
  (`host-wayland/tests/085-profile-config.sh`, `099-globalkeys.sh`,
  `162-profile-go-cwd.sh`) covers letters/`C-c`/`A-g` but not F keys.
- `host_profile_key_valid` accepts any printable ASCII, so profile JSON
  `F8` bindings load; `host_profile_binding_add` canonicalizes command names.
  `describe-key` resolution (`host_describe_find_command`) requires matching
  surface; profile binding command `shell command in buffer` is editable/global
  appropriate; confirm F8 alias resolves in editable/code/dir/global contexts
  where the bound command applies.
- `host-commands` docs (README ~p839, ~p4468) describe profile bindings,
  `describe-key`, rawkey tokenization; `test-keys.sh` covers live xkb rawkey
  paths (Enter/C-j/A-j, C-x prefixes, A-g, C-t) but not function keys.
- Electron Bred (`~/src/bred`) runs in Electron and receives DOM `KeyboardEvent`
  with `key = "F8"` (init key names `F1`–`F24`); the init/declarative schema
  here already documents `F1`–`F24` tokens.

## Requirements

1. **Real Wayland function-key tokenization.** In `handle_key_event`/
   `special_key_token`/ctrl-alt formatters, emit canonical tokens `F1`–`F24`
   for `XKB_KEY_F1`–`XKB_KEY_F24` on real/rawkey press paths (plus map keypad
   function keys `XKB_KEY_KP_F1`–`XKB_KEY_KP_F4` if the layout supplies them,
   matching `F1`–`F4` or documented alias — decide and test). Handle modifier
   chords that init grammar accepts: plain `F8`, `C-F8`, `A-F8`, `C-A-F8`
   (and any `M-` alias needed to match existing host/init convention; check
   `validateKeyToken` prefix rules), honoring current ctrl/alt state without
   emitting text/plain_text; keep `Shift-Tab` special-case and existing
   defaults unaffected. Do not emit an empty token for F keys, do not break
   modifier presses/releases, pending prefixes (`C-x`/`C-h`/`C-c`/`A-g` + F
   key should resolve/empty-key through existing rules, not wedge), or key
   repeat: define and test explicit repeat policy so holding an F key cannot
   spam or stick (prefer matching documented behavior / suppressing repeats
   for function keys if safe), and key logs should show `token=F8`.
2. **Profile/init binding parity.** A loaded profile config binding `F8`
   (and `F1`–`F24`, plus `C-F8`/`A-F8` grammar combos) must execute via the
   real key path from editable/text, Code, Dir, and global contexts where the
   bound command surface matches, logging `profile_binding key="F8"
   command="..." source=key` and dispatching the command (e.g. `F8` →
   `shell command in buffer` opens the shell prompt in the focused context;
   `A-g t` profile place still works separately). `key F8` script path and
   `rawkey` real path must produce identical canonical tokens and resolution.
   Normalize/validate case consistently with `bin/trich-init.mjs` (`F8`
   uppercase; reject lowercase `f8` in init grammar, and decide whether the
   host profile loader accepts/rejects lowercase — document and test parity;
   do not silently alias invalid spellings). Keep `profile_config` loaded
   bindings/describe-key resolution restricted to surface-applicable commands
   as today; unbound F keys report unbound rather than misresolving.
3. **Describe-key (`C-h k`) on real F keys.** After `C-h k` opens the
   describe-key prompt (prompt path today; card 131 adds the dedicated
   Describe Key buffer, coordinate), pressing real `F8` must be captured and
   reported: `describe_key key="F8" command="<bound command>" ... found=1`
   (and status/log evidence) via the real key path; unknown F keys/missing
   profile bindings report `key="F8" command="" desc="" ... found=0` and an
   `unbound` status/log. Capture must work from editable, Code, Dir and global
   contexts (including when prompt/inline UI is active consistent with 131),
   pending prefixes, and Escape/C-g cancel. `host_describe_find_command`
   should resolve profile binding F keys exactly as script `describe-key key
   F8` does; fix any token/whitespace/case mismatch so real and script paths
   agree. Preserve 087/131 prompt editor/display semantics and redaction
   (no secrets/tokens/prompt content leaks beyond existing policy).
4. **Tests/docs/non-negotiables.** Extend `host-wayland/test-keys.sh`,
   `tests/080-m8-feedback-close.sh`, `tests/084-m8-describe-ui.sh`,
   `tests/085-profile-config.sh` and add focused test coverage driving live
   `rawkey` evdev keycodes for F1/F8/F12/F24 (and modifiers/C-F8/A-F8 if
   supported), asserting: key log `keysym_name=F8 token=F8`; profile binding
   `F8` fires `shell command in buffer` (or fixture command); `C-h k` +
   real `F8` reports bound command `found=1` and unbound F key `found=0`;
   `key F8` script equivalence; repeat/press-release/pending-prefix behavior;
   init/launcher F-key grammar fixtures (`F1`–`F24`, C-/A- combos, lowercase
   rejected) and profile-config load parity; surface matching; docs updated
   in `host-wayland/README.md`/`TEST-COVERAGE.md` and bin/init docs key-token
   description. Preserve C host + Go logic service split, canonical contracts,
   075 path-attempt policy, role/capability checks, redaction, 087 prompt
   behavior, 124 palette baseline, 106 cwd behavior; no logic-go service /
   views / PROTOCOL production changes; no launcher/bench/option-schema/theme
   changes except init key-grammar parity fixes if tests expose divergence;
   no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused `host-wayland/test-keys.sh`, focused function-key/profile/describe
  test, `tests/080-m8-feedback-close.sh`, `tests/084-m8-describe-ui.sh`,
  `tests/085-profile-config.sh` (plus `bin/trich-init`/launcher F-key parity
  checks) PASS twice; affected prompt/keys PPM tests and `make -C
  host-wayland check` (supported `HOST_TEST_JOBS`) PASS once with unrelated
  flake rerun documented.
- Log/PPM evidence: real `rawkey` F8 emits `token=F8`; `profile_binding
  key="F8" command="shell command in buffer" source=key` and command dispatch;
  `C-h k` prompt open → `F8` → `describe_key key="F8" command=... found=1`;
  unbound F key → `found=0`/unbound; F1–F24 boundary coverage; C-F8/A-F8
  combos if in grammar; script `key F8` equivalence; repeat/pending behavior;
  no visible `Host prompt [kind]` debug prefix regressions (per 131/138 where
  relevant); no secrets/tokens leaked.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-139"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-139-function-keys "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit logic-go service production.
  Coordinate named function/hunk splits with active host cards 131/133/134/
  136/137/138/140 (especially 131 Describe Key buffer and 140 profile go in
  Dir buffers). Commit WIP after each compiling milestone; report branch,
  hashes, tests, results, PPM/log evidence, residual risks.
