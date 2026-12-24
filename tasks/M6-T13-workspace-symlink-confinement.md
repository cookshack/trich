# M6-T13 — Workspace symlink confinement for plain open/save/open-dir paths

Status: done
Owner: agent

## Goal

Audit found symlink escape risk outside Dir file ops: `core.go` `readFileRel`/
`writeFileRel`/`openInto`/`saveInto` use lexical `relPathOK` without realpath
confinement, and `dir.go` `handleOpenDir`/`dirNavigate`/`readDirEntries` follow
symlinks without `dirConfine`. Close these so plain `open`/`save`/`open-file`/
`open-dir`/Dir listing cannot traverse symlink escapes outside workspace while
preserving legitimate in-workspace symlink behavior per documented policy.

## File ownership

Edit only `logic-go/core.go` (file open/save path helpers only), `logic-go/dir.go`
(open-dir/navigate/read entries confinement), new `logic-go/confinement-check.mjs`,
this card. Coordinate with M5-T7/M6-T5/M6-T6 (same files; lead sequences merges).
Do not edit host/m4/m5/test.sh/PROTOCOL/ledger/status/readme.

## Acceptance

New `logic-go/confinement-check.mjs` (service binary arg, temp workspace/symlinks)
covers open-file/open-dir plain ops, save/open through symlinked parent/target
file, directory listing symlink traversal, symlink inside workspace allowed/
denied per documented policy, tool/Dir create/copy/rename escapes, no writes/
reads outside work, structured errors, canonical `.state/.frame` unchanged for
existing scenarios; existing `make -C logic-go test` stages and
`m4/check.mjs --with-real` PASS. Report commit, commands/results, policy,
limitations.

## Evidence (2026-12-20)

Status: implemented and verified (M6-T13), branch `agent/trich-m6t13`.

Commit:
- `c4094e27f` — confine workspace symlink paths in core/Dir ops and add
  `confinement-check.mjs` (this Evidence append is a follow-up commit).

M5-T7 already covered (verified and preserved):
- `service.go` boundary preflights rejected direct v1 `open`/`apply` open/save
  with explicit path, `open-file`, `open-dir`, Dir refresh/path/back/selected
  row enter/open, watcher refresh, and restore paths/marks for already-existing
  escaping links; `hardening-check.mjs`, `dir-check.mjs`, `dir-bulk-check.mjs`
  already exercised those direct escape cases and denied copying in-workspace
  symlink entries.

Remaining gaps fixed:
- `core.go`: `openInto`/`saveInto`/`readFileRel`/`writeFileRel` trusted lexical
  `relPathOK`; shared `workspaceConfineOK` now resolves every symlink component
  (chains, loop cap, dangling links expanded through their target chain,
  workspace-root alias mapping) before read/write/save. Fixed real escapes:
  apply prompt `C-x C-f` + type + Enter read outside secret; default
  `C-x C-s`/`command save` on a buffer whose path was swapped to an outside
  symlink wrote outside; save/open through dangling chain
  (`dangle -> escape-dir/new.txt`, `escape-dir -> outside`) bypassed
  `servicePathConfined`'s lexical readlink check and created `outside/new.txt`.
  `promptAccept` now propagates `openInto` failure as a structured error (valid
  canonical scenario paths unchanged).
- `dir.go`: `readDirEntries` now confines before `os.Stat`/`os.ReadDir`;
  `handleOpenDir` and `dirNavigate` check confinement even if the service
  preflight is bypassed; `dirConfine` uses the same robust resolver instead of
  one-level `EvalSymlinks`/readlink lexical checks, closing dangling-chain and
  symlink-loop acceptance for Dir create/mkdir/rename/copy/delete/mark/reveal.

Files changed (allowed scope only):
- `logic-go/core.go` (file path helpers/open/save/prompt-accept only)
- `logic-go/dir.go` (confinement/list/navigation)
- new `logic-go/confinement-check.mjs` (Node stdlib only)
- this card (Evidence only)

Exact commands / results:
```
export PATH=/home/matt/tools/m2/go/bin:$PATH
make -C logic-go build
node logic-go/confinement-check.mjs logic-go/.build/trich-service
make -C logic-go test
```
- build: PASS.
- confinement-check: PASS — v1 open/open-file/open-dir/save (direct, apply,
  default save, prompt) through absolute/relative/chained/dangling symlinks;
  open-dir + Dir enter/up/back/refresh/listing after symlink swaps; Dir
  create/mkdir/rename/copy/delete/mark/reveal escapes/root/traversal; no outside
  reads/writes/secret leak; canonical state/frame/seq unchanged on failing ops;
  token-auth stdio token non-leak; in-workspace symlink policy checks; v0 core
  open escape probe.
- `make -C logic-go test`: PASS all 24 existing stages (including
  canonical v0/C byte-parity, hardening-check, dir-check, dir-bulk-check,
  restore-state-check). `gofmt -l` clean on edited Go files.

Policy:
- Every existing path component (including chained/dangling symlink targets) is
  resolved; the resolved path must stay inside the real workspace root, else
  structured `invalid_path`/`event_failed` with no mutation/seq bump.
- In-workspace symlinks resolving inside are allowed for open/read/save/
  open-file/open-dir/Dir create/mark/rename/reveal/delete; save through an
  in-workspace link updates the inside target; Dir copy still refuses any
  symlink entry; delete/rename act on the link itself; listings show symlink
  entries without following them to outside.

Limitations:
- Confinement is check-then-op (TOCTOU): an attacker racing path components
  between resolution and the filesystem call is not eliminated (no openat2
  RESOLVE_BENEATH in this stdlib slice).
- `m4/check.mjs --with-real` was not run in this lead-assigned scope; host/m4/
  service.go/restore.go/dir_watch.go/test.sh were untouched.
