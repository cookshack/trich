# 114 — Bundled samples files should be named by language (e.g. `markdown.md`), not `sample.<ext>`

Status: done 2026-12-24 — merged `7d04e110a` (renamed 14 bundled samples to language names go.go/c.c/cxx.cxx/javascript.js/json.json/python.py/sql.sql/html.html/xml.xml/css.css/sh.sh/markdown.md/diff.patch/cmake.cmake keeping Makefile/README; content unchanged/modes/extensions/@samples sorted/read-only/caps intact; updated samples README/host README samples example/tests096/142/test-editops default select index + synthetic fixture untouched; stale old sample.* scan clean; lead gates: focused 096/142 x2 PASS, full host 86/86 PASS jobs4 80.5s unit 101/0, worker TestMarkdown targeted PASS; residual sample content still mentions generic sample names internally by content-preservation instruction)

## Goal

Name each bundled sample file after its language, matching Trich's sample
directory conventions and the owner's example (`markdown.md` instead of
`sample.md`), so the Dir listing and opened buffer titles immediately identify
the language.

## Current state (verified on main `39b8ae76d`)

- `samples/` contains generic names `sample.go`, `sample.c`,
  `sample.cxx`, `sample.js`, `sample.json`, `sample.py`, `sample.sql`,
  `sample.html`, `sample.xml`, `sample.css`, `sample.sh`, `sample.md`,
  `sample.patch`, plus `Makefile`, `CMakeLists.txt`, `README.md`.
- Electron Bred `ext/samples/samples/` uses language-named files: `c.c`,
  `c.cxx`, `css.css`, `diff.patch`, `html.html`, `javascript.js`,
  `markdown.md`, `patch.patch`, `sh.sh`, `cmake.cmake`, etc. Owner feedback:
  name native sample files like the language, e.g. `markdown.md`.
- Docs/tests currently refer to `sample.md`/`sample.go` in
  `samples/README.md`, `host-wayland/README.md`
  (`tests/142-markdown-viewer.sh` copies/opens `samples/sample.md`/
  `sample.go`), and other sample references. `@samples` alias/Dir resolution
  scans names dynamically, so renaming files needs only docs/tests and the
  sample-file list expectations updated (no hardcoded list in production).

## Requirements

- Rename the bundled `samples/` files from `sample.<ext>` to
  language-named basenames matching Trich conventions where a Trich equivalent
  exists; use clear language names, e.g. `go.go`, `c.c`, `cxx.cxx`,
  `javascript.js`, `json.json`, `python.py`, `sql.sql`, `html.html`,
  `xml.xml`, `css.css`, `sh.sh`, `markdown.md`, `diff.patch` or `patch.patch`
  (choose one consistent with content/Mode and document); keep `Makefile` as
  `Makefile` (Make tooling convention/Trich sample) and name CMake
  `cmake.cmake` if syntax detection/acceptance supports it (or keep
  `CMakeLists.txt` with a clear documented exception); `README.md` remains.
  Every file's extension/mode must still select the same syntax/language and
  sample content/behavior (Markdown Enter renders Rich, `e` edits source,
  CSS/syntax fallback, patch mode, etc.).
- Keep sample content/read-only/bounded Dir rules, `@samples` alias/security,
  sort order, sample caps and `samples` command behavior intact; no symlinks/
  hidden files introduced and no new samples required. Do not add old-name
  compatibility aliases unless required by existing canonical fixtures (none
  expected for bundled samples); update any tests/scripts/fixtures/docs that
  referenced old sample names so they use the language-named files and verify
  intended behavior.
- Update `samples/README.md` list with new names/descriptions,
  `host-wayland/README.md` samples section/example (`markdown.md`),
  and any README/m4/m5/agent-cli/logic-go tests that reference bundled
  `samples/sample.*`; keep synthetic temp test files named independently if
  not using the bundled directory, or update where they copy bundled samples.
  Run affected sample/markdown/CSS/syntax/Dir/samples tests and full host
  check as appropriate.

## Acceptance

- `samples/` has language-named files (at least `markdown.md`
  example), `samples` Dir lists them sorted as expected, Markdown/other sample
  opens/renders/edits/saves still pass, and no stale bundled `sample.*`
  references remain in docs/tests (remaining `sample.*` only in synthetic
  fixtures explicitly not referring to the bundled directory).
- `tests/096-samples-list-nav.sh`/`tests/142-markdown-viewer.sh` (and affected
  076/137/markdown samples checks) pass twice; full
  `make -C host-wayland check` passes; logic-go sample/markdown
  checks if touched pass. Report branch, commit, exact test results, filename
  mapping, and any documented Make/CMake exceptions.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-114"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-114-sample-names "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
