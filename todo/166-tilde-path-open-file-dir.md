# 166 — `~` paths in Open File / Open Dir resolve as absolute HOME paths, not relative to current dir

Status: queued: ready (owner feedback 2026-12-25; planner sync #79) — owner: fix the `~` handling in open file and open dir; it seems to be applying the path to the current dir. eg `~/tmp/0/fruit` is an absolute file, it should just open it.
Priority: p1
Area: host open-file/open-dir prompt path normalization + logic path-attempt resolution
Verified against: main `1ff9bb6` (2026-12-25; planner sync #81; 156 done `419d7ff`, 113 done `bb5e1c0`; in flight 155/157; owner-feedback 161-168 ready; includes merged 107 `0221e7e`, 129/154/160 bases)
Touches: `host-wayland/{host_prompts.c (host_file_path_normalize/host_file_split_input/open-file/open-dir submit/suggestions),README.md,TEST-COVERAGE.md,tests/086-open-prompts.sh,tests/111-open-prompts*.sh if present,new focused tilde-path test}`; `logic-go/{current_dir.go,current_dir_test.go,dir.go only if open-dir path attempt needs it,service.go/view_ops.go only if open-file path needs named split,PROTOCOL.md,README.md,*_test.go,open_file*_test.go if present}`; no container/option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none live under named split; merged **156** (`419d7ff`) no-tabs logic baseline preserve-only (166 owns leading-`~` expansion/path-attempt resolution in `host_prompts.c` + `logic-go/current_dir.go` and minimal open-file/open-dir call-site use of `requestPathAttempt`; avoid rewriting 156 layout/tabs/restore/open placement). merged **107** (`0221e7e`) logic core/editkeys baseline preserve-only; **163** root `profile_store.go`/launcher production-disjoint (different Go files); **161/162/164/165/167/168** host render/input/commands production-disjoint; **155** host input/commands/render production-disjoint; **157** (in flight WIP `1577057`) shares `host_prompts.c` only for tab-hint docs/strings — named split: 157 owns tab hints, 166 owns path normalization; merged **113** (`bb5e1c0`) runner baseline preserve-only. **Doc-only coordination:** README/PROTOCOL/test-numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **161**, **162**, **163**, **164**, **165**, **167**, **168** (production files disjoint); **157** only with named host_prompts split (157 tab hints vs 166 path normalization); merged **113/156** baselines preserve-only. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy (absolute attempts still go through OS permission/mount checks; `~user` and drive/scheme escapes still rejected), D25 container mounts, role/capability checks, security/redaction (no raw HOME/secret values in logs), 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner typed `~/tmp/0/fruit` in Open File (and Open Dir) while the active buffer cwd was another directory; instead of opening `/home/<user>/tmp/0/fruit` it looked under the current dir. Tilde-prefixed paths are absolute HOME paths in Bred/Emacs prompts and must open there independent of active buffer cwd/current Dir.

## Current state

- Host `host_file_path_normalize()` (`host-wayland/host_prompts.c:2293+`) explicitly strips `~/` (or bare `~`) and treats the remainder as a relative path (only `/` sets `absolute=1`); `host_file_split_input()` preserves `~/` only for suggestion display. On submit, open-file/open-dir normalize `~/tmp/0/fruit` -> `tmp/0/fruit`, then compute `base` from `host_current_dir_abs(...)` and `stat`/join against base; the fields sent to the service carry the relative normalized path.
- Logic path resolution (`logic-go/current_dir.go` `joinCwdAttempt`, `requestPathAttempt`, `normalizeCwdAttempt`) preserves absolute `/...` and bounded `@home`/`home:` aliases, but treats `~/...` as a normal relative attempt and joins it onto the base current dir (`path.Clean(cleanBase + "/" + cleanRaw)`), so even a raw `~/...` sent by the host would resolve relative to the active buffer cwd. `logic-go/core.go resolveWorkPath` similarly only checks `filepath.IsAbs`.
- Existing at-point `~/` expansion in `host_prompts.c` (~4490) proves the HOME expansion helper exists for open-file-at-point, but prompt submit/suggestions/service path attempts never use it.

## Requirements

- Open File and Open Dir prompts: expand leading `~` / `~/` to the user's absolute HOME path (via safe `HOME` lookup) before normalization, suggestion/completion lookup, stat/exists/create checks, recent-path display/fields, and submit; `~/tmp/0/fruit` -> `$HOME/tmp/0/fruit`, bare `~` -> `$HOME` (open-file `~` directory error unless it is a file), `~/../x` lexically normalized under HOME per 075 rules. Keep `~user`, `file:`/scheme, drive/colon escapes rejected as today; `home:`/`@home` aliases keep existing semantics.
- Logic-go path attempts: `joinCwdAttempt`/`requestPathAttempt`/`resolveWorkPath` (and open-file/open-dir handlers as needed) treat `./` relative vs `~/` absolute HOME correctly: absolute expanded path must not be prefixed with current dir; if the service receives raw `~/...`, resolve against HOME (or require host expansion + validate absolute) consistently; ensure `no_buffer` bypass rules recognize `~/` as absolute attempt per 075 comment; preserve symlink/canonical/confine checks for workspace/host files (owner says `~/tmp/0/fruit` is an absolute file — opening outside workspace must continue to follow 075 OS-attempt policy/mounts, not silently confine or redirect).
- Prompts/suggestions/recents and errors/logs stay bounded/redacted (no raw HOME/secret env leaks beyond safe existing path logging); opening an existing `~/...` file/dir works from any active cwd (editable, Dir subdir, restored Dir, `@home` alias, split focus), creating a new `~/...` file works in the expanded directory, and active buffer cwd is not changed except normal open semantics.
- Tests: Go tests for `~/` absolute vs relative/current-dir/alias/no_buffer; focused host prompt test using temp HOME and cwd fixture proving `~/tmp/0/fruit` (existing file and Open Dir) resolves under temp HOME not cwd, suggestions/recents/submit logs reflect expansion, plus `~user` rejection/redaction.

## Acceptance

- Go focused and `go test .` PASS; focused host prompt test + `tests/086-open-prompts.sh`, affected open-file/open-dir/106/075 tests PASS twice; `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once (document unrelated reruns); affected m4/m5 checks PASS; evidence submit logs/path attempts showing `$HOME/tmp/0/fruit` opened from unrelated cwd; docs updated.
- Report branch, commits, exact commands/results, evidence, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-166"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-166-tilde-paths "$WT" main`
  (reuse/reset if it exists; attach if branch exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never merge/rebase main, never push. Respect named logic split against active **156** and host files against active **155/157/107**; coordinate with lead if shared `dir.go`/`service.go`/`view_ops.go` hunks are needed.
- Commit WIP after each compiling milestone; report branch, hashes, exact test commands/results, evidence, residual risks.
- Planner: branch `agent/trich-39af926c`, todo planner sync #79 (merged to main).
