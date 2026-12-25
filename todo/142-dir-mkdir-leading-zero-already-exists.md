# 142 — Dir `+` mkdir false `already_exists`: `02` collides with existing `2`

Status: done 2026-12-25 — merged `a6ab09d` (rebased commits `3645f7b`+`2d180a9`+`a6ab09d` onto 79a8b5e): investigated reported `02` vs existing `2` false `already_exists`; could NOT reproduce on current main/source across host prompt/editor/rawkey/paste/script/request/path resolution/Mkdirat/openat/response/listing selection/header/marks for dir-mkdir/create/rename/copy relative/absolute/nested/profile roots — names already byte-exact. Added exact-name diagnostics `host_prompt_result kind=... action=submit target="..."` + `host_dir_op` for dir-mkdir/create/rename/copy prompt submits (`host_prompts.c`), new `tests/169-dir-numeric-names.sh` 315 lines + `logic-go/dir_numeric_names_test.go` 445 lines proving byte-exact `02`/`002`/`02.txt`/nested/absolute/rename/copy + collision refusals/no mutation/PPM/token non-leak, and README/TEST-COVERAGE/PROTOCOL docs; gates: focused Go numeric tests PASS, `go test .` 37.945s PASS, focused host 169/072/089 x2 PASS, affected 050/139/150/157/167/168 PASS, host-unit 277/0 PASS, worker full `make -C host-wayland check HOST_TEST_JOBS=2 HOST_TEST_TIMEOUT=180` 113/113 PASS; lead post-rebase focused 169/072/089 + Go numeric PASS; merged ff-only onto 79a8b5e, canonical host/Go rebuilt, `bin/trich-build --check` fresh; bench tiers refreshed for 169 (186 full/137 fast, host 106/114). Residual: no production behavior change because bug not reproducible; if owner still sees it ask for host_prompt/window_request logs + binary freshness.
Priority: p1
Area: Dir mkdir prompt/host request + logic-go dir name/path resolution tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{host_commands.c,host_prompts.c,host_input.c if prompt typing/paste,host_internal.h,README.md,TEST-COVERAGE.md,tests/072-m7-dir-keys.sh,tests/089-dir-ops.sh,new focused numeric/leading-zero Dir name test,affected Dir prompt PPM tests}`; `logic-go/{dir.go,dir_file_ops.go,fileops_confine.go,dir_*test.go,fileops_audit_test.go,fileops_confine_test.go if exists,PROTOCOL.md only if contract clarification}`; no unrelated service/option/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064/070/124/106/116/075** baselines; existing Dir ops/prompt tests 072/089/050/fileops_audit/dir_root cover normal `sub`/`newdir` names but no leading-zero/numeric-sibling collision. **Split required (named sections):** live **129** (host modeline/Dir header/top-line/clear marks) shares `host_commands.c`/`host_prompts.c`/README/Dir tests; 142 owns Dir mkdir prompt/name routing; 129 owns header/modeline — named function/hunk split or serialize; live **130** (logic Dir viewport) and **140** (profile go in Dir buffers) share Dir `logic-go/dir*.go`/current_dir/test files in different functions; 142 owns `dirOpMkdir`/`dirResolveChild`/`dirConfine` name resolution; 130 owns viewport metadata, 140 owns profile-go current-dir/base — named hunk/test split or serialize; live **138** (promote prompt panel) shares `host_prompts.c`/prompt draw/geometry; 138 owns prompt panel rendering; 142 owns dir-mkdir submit/name; named split or serialize; live **131/133/134/136/137/139/141** share host_commands/prompts/input/README/tests in other functions; named ownership or serialize; live **098/132/135** logic service slices production-disjoint except named `dir.go`/PROTOCOL/test docs; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/132/135** (logic service slices; named service/views/dirs/docs splits where needed), host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy (`..`/absolute allowed; OS/mount semantics), role/capability checks, security/redaction, Dir marks/sort/filter/watcher behavior, 129/116 Dir header, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "in dir doing + it says dir already exists
but dir is missing. dir name is 02 and there is an existing called 2, if
that helps." In a Dir buffer, `+` (`dir mkdir`) with `02` must create a
distinct directory named literally `02`; it must not normalize/strip the
leading zero, parse the name as a number, or compare it against an existing
`2` directory. Diagnose and fix the exact false-positive `already_exists`
while preserving Dir mkdir's normal overwrite refusal for truly-existing
paths.

## Current state

- Host Dir key `+` (`host-wayland/host_commands.c:2746-2748`, command
  `dir mkdir` key `+`) opens `host_prompt_open(h, "dir-mkdir", dirpath,
  e->id, "", "")` with empty prompt text; `dir-create` command similarly
  opens `dir-create` (`host_commands.c:7255`) with `dirpath`. Prompt submit
  (`host_prompts.c:7212-7233`) sends service window request `op=dir`,
  `"action":"mkdir"` (or `"create"`), `"name":<exact h->host_prompt_text>`
  JSON-escaped as string, plus `"view":"<focused view>"`; logs
  `host_prompt_result kind=dir-mkdir ... target=... response_ok=... code=...`
  (`tests/072-m7-dir-keys.sh:332-336`, `050-m5.sh`, `089-dir-ops.sh`).
  Inspect host prompt text/editor sync (`host_prompt_set_text`/
  `host_prompt_editor_*`/`slice_current_text`, JSON escape, `host_dir_op_log`)
  for anything that could drop a leading `0` or coerce numeric-looking
  names; real typed `0`+`2`, paste, script `text 02`, history, and IME
  paths must preserve exact bytes.
- Logic-go `dirOpMkdir` (`logic-go/dir.go:1885-1933`) resolves raw name/path
  via `dirResolveChild(d, raw)` (`dir.go:1704-1717`:
  `validateDirChildPath` → `path.Clean(filepath.ToSlash(raw))`, then
  `dirChildPath(d.Path, rel)` + `path.Clean`), then calls
  `dirConfine(relNorm)` (`dir.go:1636-1702`: `resolveWorkPath(workRoot,
  relNorm)` + `os.Lstat(full)`) and rejects `exists=true` with
  `already_exists` "path already exists: <relNorm>". After confine it opens
  `confinedRootForRel(relNorm)` (`fileops_confine.go:795-820` →
  `openConfinedRoot(workRoot)` + `validateRootRel`) and `root.openParent(trel)`
  (`fileops_confine.go:247-270`: `validateRootRel`→`path.Clean`,
  `resolveAbs`→`filepath.Clean`/`Join`, `filepath.Dir`/`Base`), then
  `syscall.Mkdirat(parentFd, base, 0755)`; any `EEXIST` maps to
  `already_exists` "path already exists: <relNorm>". `dirOpCreate`
  (`dir.go:1813-1880`) mirrors this with `openat(O_CREAT|O_EXCL)` and maps
  `EEXIST`/`EISDIR`/`ELOOP` to `already_exists`.
- Search for numeric/path normalization in the full path chain: `path.Clean`,
  `filepath.Clean`, `filepath.Join`, `filepath.Base`, `validateRootRel`,
  `resolveWorkPath`, `validateDirChildPath`, `dirChildPath` should preserve
  textual `"02"`; but reproduce with a real Dir fixture containing existing
  directory `2` and `mkdir 02` (host + service Go tests, absolute and
  relative/workspace Dir, profile-root/place Dir, nested parent, hidden/
  spaces/special names) to find where the collision/false exists actually
  happens. Check `Dir` view `d.Path` and listing entry indexes/selection,
  `confinedRoot`/`openParent`, watcher refresh, and whether an existing
  sibling `2` or numeric sort/marks/selection affects the `mkdir` result or
  only the shown error/status. Also check `dirOpCreate` for file `02`/
  existing `2`, `dirOpRename`/`copy` destination `02`/`2`, and `dir mkdir`
  script/server request directly (`name:"02"`) vs `path:"02"` variants, so
  the fix covers all name-carrying Dir ops and does not mask a
  host-to-service serialization issue.
- Note `xml`/UTF-8 display/prompt rendering may draw `02` correctly while
  service sees a different string; log exact escaped `name`/target from host
  and service response to isolate. `dir_def` tests (`072` mkdir `keydir2`,
  `fileops_audit_test.go` `mkdir newdir`/`sub` existing collision,
  `dir_root_test.go` `dirChildPath` cases) cover basic names only; no
  leading-zero vs sibling numeric test exists. `logic-go/PROTOCOL.md`
  dir op `already_exists`/`invalid_path` wording doesn't mention numeric
  coercion (none intended).

## Requirements

1. **Reproduce deterministically.** Add failing coverage for Dir containing
   an existing directory named `2`, then pressing `+`/`dir mkdir` typing
   `02` (also `002` vs `2`, `02.txt` file via `create`, nested `parent/02`,
   absolute/relative Dir, fixture/profile root, concurrent sibling): assert
   exact host prompt/request log `name="02"` preserved and service creates
   literal `02` as a distinct directory, listing shows both `2` and `02`,
   `dir mkdir 02` succeeds, `dir mkdir 2` still returns `already_exists`
   without mutation/seq bump. If the bug is not reproducible in a minimal
   fixture, record exact reproduction conditions (role, workroot, Dir path,
   profile config, filesystem, host/service logs) before fixing.
2. **Fix root cause (host and/or logic-go).** Preserve directory/file names
   byte-exact through host prompt text/editor, JSON request, service request
   parsing (`dirReqOptString`), `validateDirChildPath`/`dirResolveChild`/
   `dirChildPath`/`dirConfine`/`confinedRootForRel`/`resolveWorkPath`/
   `openParent`/`Mkdirat`/`openat`, and response/log/status display; never
   parse/strip leading zeros, cast to numbers, trim numeric-looking names,
   or canonicalize `02`→`2`. If the collision comes from `Lstat`/`EEXIST`
   on a wrong computed path (e.g. base/relative path ambiguity, `path.Clean`
   interaction, listing `d.Path` vs workRoot), fix path resolution so exact
   path attempts resolve under the active Dir/appropriate root without
   losing components. If `dir mkdir` false-exists only on `path` vs `name`
   or `host_dir_op`/status response mapping, fix that and ensure errors
   reflect actual service result. Preserve 075 path-attempt policy, 075
   absolute/`..` semantics, OS/mount permissions, symlink handling,
   confined-root/`openat` safety, and true `already_exists` rejection
   (existing file/dir/symlink at exact requested path, dangling link,
   trailing slash normalization only for trailing `/` as documented). Check
   same name preservation in create/rename/copy/link destination, marks,
   search/reveal, and Dir header/modeline rendering (`02` shown exact).
3. **Tests/docs/non-negotiables.** Extend host `tests/072-m7-dir-keys.sh`,
   `tests/089-dir-ops.sh` (or add focused leading-zero/numeric-sibling Dir
   names test) covering `+` prompt real key path/script `text 02`/Enter
   (`dir-mkdir`), `dir-create` `02.txt` with existing `2.txt`, `rename`/
   `copy` numeric sibling, error display for existing exact `2`, listing
   sort/PPM/status/header evidence, PPM/log token non-leak; add Go unit
   tests in `logic-go/dir_*test.go`/`fileops_audit_test.go` for
   `dirOpMkdir`/`dirOpCreate`/`dirOpRename`/`dirOpCopy` with `2`/`02`/
   `002`/leading-zero and nested names, absolute and relative/workroot
   paths, existing exact collision no-mutation/`already_exists`, and
   symlink/escape checks still rejected. Update README/TEST-COVERAGE/PROTOCOL
   if behavior or error wording clarified. Preserve C host + Go logic
   service split, canonical contracts, 075 path-attempt policy, role/
   capability checks, security/redaction, 106/116/129 Dir/view behavior,
   124 palette baseline; no benchmark/option-schema/theme changes; no
   `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused leading-zero/numeric Dir-name host test, `tests/072-m7-dir-keys.sh`,
  `tests/089-dir-ops.sh`, and affected Go `go test ./...` logic-go tests
  PASS twice; affected Dir/prompt/PPM tests and `make -C host-wayland check`
  (supported `HOST_TEST_JOBS`) PASS once with unrelated flake rerun
  documented.
- Evidence: fixture with existing dir `2`; pressing `+` and entering `02`
  creates distinct `02` (both listed, exact names) with host `host_prompt`
  `text="02"`, service request `"name":"02"`, `host_dir_op ok=1 response_ok=1
  code=`; `dir mkdir 02` again reports `already_exists` for literal `02`
  only; `dir mkdir 2` still reports `already_exists` for `2`; create
  `02.txt` alongside `2.txt` works; numeric leading zeros/002/nested/
  absolute/relative/profile-root cases covered; no false collision, no
  secret/token leak, no unintended mutation on errors.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-142"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-142-dir-mkdir-leading-zero "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named hunk/test splits with
  active Dir-related cards 129/130/140 and host prompt cards 138/141. Commit
  WIP after each compiling milestone; report branch, hashes, tests, results,
  PPM/log evidence, residual risks.
