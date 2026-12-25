# 143 — Dir sort must intermix directories and files like Bred (no dirs-first grouping; `size` legacy asc parity)

Status: done 2026-12-25 — merged `8d1e04c` (rebased `9150c2c`+`b890e20`+`6c98261`+`66dabc2`+`8d1e04c` onto main 929f656): logic Dir intermingled dir/file sort for all modes (tie name asc/path), legacy aliases `size`→`size-asc`/`name`→`name-asc`/`time`→`time-desc`, canonical sort mode in sort handler/restore/toggle; new `logic-go/dir_sort_test.go` 311 lines + updated Go/Node/agent-cli/host Dir expectations 030/060/072/074/089/133 + README/PROTOCOL docs. Lead fix `4fe1897` updated stale processes-check last_buffer expectation from 141. Gates: worker focused Go/Node twice PASS + go test . ./cmd/... ./internal/... PASS + focused host 15 tests twice PASS; lead full `logic-go/test.sh --jobs 2` PASS 61/61 63.9s on rebased branch; focused post-rebase Go/Node/processes-check PASS. Residual: minor restore.go canonicalization hunk; no new host test number; full host combined gate on merged main.
Priority: p1
Area: logic-go Dir sort comparator/legacy-direction contract + host sort direction expectations / tests+docs
Verified against: main `7767862` (2026-12-25; planner sync #62, includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{dir.go,dir_*test.go,dir-sort-check.mjs,dir-latency-check.mjs,dir_cache_test.go,dir_visibility_test.go,PROTOCOL.md,README.md}`; `host-wayland/{host_commands.c if sort toggle/value wording,README.md,TEST-COVERAGE.md,tests/060-m6-dir.sh,tests/072-m7-dir-keys.sh,tests/074-m7-panes.sh,tests/089-dir-ops.sh,affected Dir sort/listing/PPM tests}`; `slice/`/`contracts/` only if canonical C scenario/sort parity fixture encodes dirs-first or legacy size direction; no option-schema/theme/benchmark/engine changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124/064/070/106/116/127** preserve-only baselines; existing Dir sort tests explicitly assert dirs-first in `dir_cache_test.go`, `dir_visibility_test.go`, `dir-sort-check.mjs`, `dir-latency-check.mjs`, and 074 expects legacy size→`size-asc` toggle semantics that must be updated intentionally. **Split required (named sections):** live **130** (logic-go Dir viewport/scroll `modeline_rows=0`), **140** (logic-go Dir profile-go/current-dir), **142** (logic-go Dir mkdir/name resolution) share `logic-go/dir.go`/Dir tests/README/PROTOCOL in different functions; 143 owns `dirSortField`/`sortDirEntries`/sort toggle/direction and sort tests; 130 owns viewport/scroll math, 140 owns current-dir/profile-go, 142 owns mkdir/name ops — named function/hunk/test split or serialize; live **129** (host modeline/Dir header) and **138** (prompt panel) share `host_commands.c`/README/Dir/PPM tests in other functions; 143 likely only host tests/README unless sort request wording changes; host **131/133/134/136/137/139/141** share host commands/input/prompts/README/tests in different functions — named ownership or serialize; live **098/132/135** logic service slices production-disjoint except `dir.go`/PROTOCOL/test docs named splits; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **098/113/132/135** (logic service slices; named `dir.go`/PROTOCOL/test splits only where overlapping), host cards only with named function/test-hunk splits or after serializing. New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, Dir marks/sort-filter/watcher/selection behavior, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "dir is sorting dir separate from files,
they should be treated the same like bred. eg s s should intermingle
dirs,files." Owner example (size sort): file `a` size 2, directory `096/`
size 4, file `b` size 18 — expected one intermingled ordering by size
(`a`, `096/`, `b` ascending), not directories grouped first. In Electron
Bred `js/dir.mjs:515-576`, `co` is sorted as one list with each field
comparator and **no kind/dir grouping**; legacy `size` is normalized to
`size-asc` (`sort = 'size-asc'`), while `time` → `time-desc` and `name` →
`name-asc`.

## Current state

- Logic-go `sortDirEntries` (`logic-go/dir.go:565-620`) explicitly forces
  directories before files for every sort mode:
  `ad, bd := a.Kind == "dir", b.Kind == "dir"; if ad != bd { return ad }`,
  then compares size/time/name within each group; equal keys break ties by
  entry name ascending then path. `dirSortField` (`dir.go:540-555`) maps
  legacy bare values: `name`→name asc, `size`→size **desc** (`size`,
  `size-desc` desc; `size-asc` asc), `time`→time desc. `validDirSortMode`
  accepts name/size/time with asc/desc variants; sort handler
  (`dir.go:3250-3285`) uses `dirSortField(val)` + `toggle:true` to flip
  direction when the requested field matches current `d.Sort`.
- Electron Bred oracle `~/src/bred/js/dir.mjs:512-576`:
  `sort = sort || Opt.get('dir.sort'); if (sort == 'time') sort='time-desc';
  else if (sort == 'name') sort='name-asc'; else if (sort == 'size')
  sort='size-asc'`; then one `co.sort(...)` over all entries:
  `size-asc`: `f1.stat?.size - f2.stat?.size`, `size-desc` reverse,
  `time-asc/desc` mtime, `name-asc/desc` `localeCompare`. `sortBy(field)`
  (`js/dir.mjs:864-881`) toggles direction only when the pressed field
  matches current sort field, otherwise refreshes with bare field (`size`
  → `size-asc`). Dir `s s` / command `sort by size` calls `sortBy('size')`.
- Host `host_dir_sort_request` (`host-wayland/host_commands.c:1690-1710`)
  sends `{"action":"sort","value":"size"|"name"|"time","view":...}` with
  `toggle:true` on same-field repeat or always for `time`; `host_dir_key`
  maps `s n`→name, `s s`→size, `s t`→time; command metadata `dir sort
  size` key `s s`. Host tests `060-m6-dir.sh`, `072-m7-dir-keys.sh`,
  `074-m7-panes.sh`, `089-dir-ops.sh` assert sort requests/listing.sort
  values (074 currently expects first `s s` listing.sort `size` and
  repeated `s s` → `size-asc`, matching current logic desc legacy).
- Docs/tests encode dirs-first/legacy size desc: `logic-go/PROTOCOL.md`
  dir sort row says "directories sort before files, ties by name ascending,
  time uses entry mtime"; README/comment `dir.go:526-532`; Go tests
  `dir_cache_test.go:45` (`sub` first for name-asc),
  `dir_visibility_test.go:296-303` (dirs-first exact ordering),
  `dir-sort-check.mjs:5,596-597,613-614` (docs + expects legacy `size` ==
  `size-desc` and toggle `size`→`size-asc`),
  `dir-latency-check.mjs:4,264` (dirs-first default expectations),
  plus `host-wayland/README.md` sort list (~p2088) and Dir PPM/order tests.
  Contract/slice scenario parity may also encode dirs-first/size direction;
  grep `slice/`/`contracts/` if failures appear.

## Requirements

1. **Intermingle directories and files for all Dir sorts.**
   In logic-go `sortDirEntries`, remove the `Kind == "dir"` / `ad != bd`
   grouping entirely and compare entries solely by the requested field and
   direction for every sort mode (`name`/`size`/`time` and explicit
   `-asc`/`-desc` variants), matching Bred `co.sort(...)`. Directories and
   files must appear in one intermingled order (e.g. `s s`/size sort with
   owner fixture `a` size 2, `096/` dir size 4, `b` size 18 → `a`, `096/`,
   `b` for ascending; `name-asc` mixes `a`, `dir`, `z` lexically; time
   sorts mix by mtime). Keep deterministic secondary tie-break (current
   name ascending/path, unless audit shows a required oracle difference —
   document it) so equal-field ties remain stable across runs, but never
   let entry kind affect ordering. Preserve filtering, hidden/backup
   visibility, cursor/selection clamping/preservation, marks, watcher
   refresh, windowed listing/lazy rows, host PPM/list row text, and
   existing size/time metadata (directory size uses filesystem stat Size
   as today/Bred `stat.size`, not synthetic counts).
2. **Legacy `size` direction parity with Bred.** Align bare `size` mapping
   with Bred: legacy `size` behaves as `size-asc` (smallest first) like
   `sort by size`/`s s` first press, while `size-desc` remains explicit
   largest-first; keep bare `name`=`name-asc`, bare `time`=`time-desc`,
   explicit asc/desc semantics, default `time-desc`, and host/CLI
   `toggle:true` repeated-press direction flipping (first press on a new
   field uses field default; repeated press flips current direction, per
   Bred `sortBy`). If `d.Sort` stores `"size"` vs canonical `"size-asc"`,
   ensure toggle/request/restore/listing `sort` field semantics are
   coherent and documented (Bred normalizes `size` to `size-asc` in fill;
   update host/tests to expect the canonical direction consistently).
   Preserve `dir.sort` option/default/restore-save validation of all sort
   values and toggle directives across watcher/refresh/navigate/split/view
   switch.
3. **Tests/docs/non-negotiables.** Update Go tests (`dir_cache_test.go`,
   `dir_visibility_test.go`, `dir_*test.go`), Node checks
   `logic-go/dir-sort-check.mjs` and `dir-latency-check.mjs` to assert
   intermingled ordering for name/size/time asc+desc, legacy `size` ==
   `size-asc`, toggle `size`↔`size-asc`/`size-desc` and `time`/`name`
   behavior, stable name tie-breaks, selection/marks preserved under
   intermingling, windowed rows/lazy builder, filter/visibility composition.
   Update host `060`/`072`/`074`/`089` and focused host Dir sort test where
   `listing.sort`/row ordering/PPM changes (including 074 `s s` first
   press/repeat expectations), README/TEST-COVERAGE/PROTOCOL docs to remove
   dirs-first claims and document Bred-intermingled ordering + legacy size
   asc + tie-break. Preserve C host + Go logic service split, canonical
   contracts (keep canonical scenario/frame/state parity per existing
   golden policy; update baseline only if intentional repo test contract
   explicitly requires it and document), 075 path-attempt policy,
   role/capability checks, redaction, Dir ops/prompt behavior, 124 palette
   baseline, 106 cwd; no benchmark/latency optimization cards/work,
   option-schema/theme changes; no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
   edits.

## Acceptance

- Focused `logic-go` sort tests + `go test ./...` logic-go tests,
  `node logic-go/dir-sort-check.mjs`, `node logic-go/dir-latency-check.mjs`
  PASS twice; host `tests/060-m6-dir.sh`, `tests/072-m7-dir-keys.sh`,
  `tests/074-m7-panes.sh`, `tests/089-dir-ops.sh` (plus affected Dir/PPM
  tests) PASS twice; `make -C host-wayland check` (supported
  `HOST_TEST_JOBS`) PASS once with unrelated flake rerun documented.
- Evidence: fixture with dir `096` size 4 and files `a` size 2/`b` size 18
  (plus name/time fixtures) shows `s s` intermingled `a`, `096/`, `b`
  ascending; name/time asc+desc also intermingle dirs/files; repeated `s s`
  flips size direction; watcher refresh/selection/marks/restore preserve
  sort; PPM/log evidence and no token/path leaks beyond existing policy.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-143"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-143-dir-sort-intermix "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk/test splits
  with active logic Dir cards 130/140/142 (especially shared `logic-go/dir.go`)
  and host Dir cards 129/138. Commit WIP after each compiling milestone;
  report branch, hashes, tests, results, PPM/log evidence, residual risks.
