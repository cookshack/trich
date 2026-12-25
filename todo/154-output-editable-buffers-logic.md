# 154 — Logic-go shell/compile (`scib`/compile) outputs as editable buffers (service slice)

Status: done 2026-12-25 — merged `af4c730` (rebased `15e64ed`..`af4c730` onto `9fce52e`): logic-go shell/compile output views are editable service buffers (`output_buffers.go`, `shell.go`, `core.go`, `service.go`, `views.go`, `saveas.go`) with point/mark/selection/apply/key/edit/undo/redo/stream append preservation/rerun clear/interrupt/bounds/truncation/restore non-persistence/read-only role denial/no file save; PROTOCOL/README/tests/docs updated. Lead gate: focused Go `TestOutputEditable|TestShellRun|TestRunline` PASS twice (~0.7s), `go test ./cmd/... ./internal/...` PASS, `logic-go/test.sh --only 1,41 --jobs 2` PASS (stage 41 shell-check PASS 3.8s), canonical host/Go rebuilt and `bin/trich-build --check` fresh. Residual: restored output views stay non-persisted/read-only per contract; host UI consumption is card 155.
Priority: p1
Area: logic-go output view editable buffer state / point+mark+selection+apply/key/undo / stream+rerun semantics / PROTOCOL+tests
Verified against: main `ca92e4c` (2026-12-25; planner sync #77; 153/154/160 WIP; 155-157 queued)
Touches: `logic-go/{shell.go,core.go,editops.go,view_ops.go,views.go,service.go,restore.go if output views,PROTOCOL.md,README.md,shell_test.go,shell-check.mjs,runline_test.go,editops_test.go,view_ops tests,*_test.go}`; no host production changes in this slice (host companion 155 consumes additive contract); no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none alone (pair with host **155**); **150** shellrun pane reuse/local view placement modifies `shell.go` same disk region (run view creation/reuse) — coordinate named function/hunk split or serialize; **152** output busy/exit footer/modeline may add additive output status/publish fields in `shell.go`/snapshot; coordinate named hunk split/serialize; in-flight **130/132** logic slices share `views.go`/`view_ops.go`/`service.go`/PROTOCOL/test files in other functions — 154 owns output view kind editable behavior in `shell.go`/`editops.go`/view ops named hunks, coordinate or serialize; **141** close all buffers/reachability of output; **156/157** remove tabs affects output view placement/layout lifecycle (use single-area no-tab rules if landed; coordinate); **135** Docker service backend shares `service.go` dispatch only named split. **Hard file conflicts:** none active beyond same-area `shell.go` overlap with 150/152 (serialize or explicit hunk ownership); existing `shellViewState` is read-only/display-only, `editops.go`/view_ops apply reject output (`read_only_view`); merged **102** dynamic buffers, **111** restore, **064/070/106/124/127** baselines. **Split required (named sections):** in-flight **130/132** own Dir viewport/Markdown disk state in `views.go`/`service.go`/PROTOCOL; 154 owns output view editable fields/ops in `shell.go` + editops/apply branches — named function/hunk split or serialize; **150** owns shell-run placement/reuse in `shell.go`; 154 owns output text/point/edit/stream behavior — serialize on `shell.go` or coordinate `run`/`stream`/`rerun` functions; **152** owns busy/exit status/footer data in `shell.go` (if any); 154 owns editable lines/point/selection — named split; **141/156** share close/layout/tabs semantics in view_ops/restore; named splits; host **155** is companion consumer; **098/113/135** production-disjoint except named `service.go`/PROTOCOL/test docs; **113** runner files disjoint. **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/check-docs merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), host companion **155** (contract consumer expected to land after/with additive fields; production files disjoint), other logic slices only with named `views.go`/`service.go`/PROTOCOL/test splits; host cards independent with docs/test numbering only. Preserve C host + Go logic service split, canonical `.state`/`.frame`/`.trace`/PROTOCOL contracts (additive fields/fields in view state/ops only; `.state` contents may need documented output text/point behavior version-compatible/restore tests), 075 path-attempt policy, role/capability checks (`read-only` role cannot edit; `edit`/`command` can edit output buffer), redaction/secret filtering, shell timeout/cancel/output bounds/diagnostics/rerun, output view safety, 124 palette baseline, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing that compile/scib bufs are regular ed
bufs that i can move around in with the edit commands and select text from
as i do in ed bufs". In Electron Bred `js/shell.mjs`, `Compile` and `Shell`
modes extend Ed (`viewInit: Ed.viewInit`, `viewCopy: Ed.viewCopy`,
`initFns: Ed.initModeFns`, `parentsForEm: 'ed'`, `Ed.divW`/CodeMirror
editors): shell/compile output lives in normal editable buffers where the
user can move point with all editor motion commands, set mark/select text
(keyboard/mouse/C-space), copy/cut/paste/yank, undo/redo/edit output text,
and scib/shell Enter sends/edits input line to live process; output streams
insert/append into that same buffer, rerun clears/replaces buffer. Trich
logic-go output views (`viewKindOutput`, `shellViewState.lines`) are
read-only snapshots; apply/point/selection/editops reject with
`read_only_view`, so host cannot treat them as editable buffers. Make shell
and compile output views real editable service buffers while preserving
streaming/timeout/rerun/diagnostics/close/restore security.

## Current state

- Logic-go `shellViewState` (`shell.go:39-110`) fields Kind/Command/Cwd/
  Status/ExitCode/Running/Truncated/OutputBytes/OutputLimit/TimeoutMs/Error/
  Restored/Diagnostic*/lines/runID/cancel/gen/copyLines; `viewKindOutput`
  views are `serviceViewRec.Output`; `viewCurrentDirAttemptFor` returns
  Output.Cwd for cwd; snapshot serialization `views.go`/`service.go` emits
  `output:{kind,command,cwd,status,exit_code,running,truncated,bytes,limit,
  timeout_ms,restored,error,diagnostics...}`, `lines[]`, `line_count`,
  `rows`, `window` (no editable/point/mark/selection/undo/modified content
  model). `handleShellRun` creates output rec; `handleShellEvent` appends
  output lines via `Output.appendOutput`/`appendLine` and sets status/exit/
  error/running, publishes snapshot; `handleShellInterrupt` cancels; rerun
  `prepareShellView` resets; close-buffer currently rejects output
  (`unsupported_view_kind` unless 141 lands); restore output read-only
  (`restore.go`, PROTOCOL says restored output views read-only).
- Apply/editops (`logic-go/editops.go`, `view_ops.go` `handleApply`) resolve
  focused/target view and support editable buffers/core editing (`insert/
  delete/key/command/undo/redo`, mark/point/selection APIs); non-editable
  views (Code/Dir/Markdown/output/special) reject edits with
  `read_only_view` / `not_editable` (README lines 1097/2882/3024/3197 etc).
  `shellSourceTarget`/runline explicitly rejects output focus for runline
  source; `key`/`apply` on output focused currently rejected/ignored (host
  output key mapping handles local navigation only, 155 fixes UI). Buffer
  core (`core.Buffers`) contains editable document buffers with text/
  point/mark/undo/redo/selection/mode; output views have no Buffer or local
  text model beyond shellViewState.lines.
- Bred oracle `js/shell.mjs`: `initCompile`: `Mode.add('Compile', {
  viewInit: Ed.viewInit, viewCopy: Ed.viewCopy, initFns: Ed.initModeFns,
  parentsForEm: 'ed', decorators: ...})` + `edit` command/keys and `next
  error`/`previous error`; `initShell`: `Mode.add('Shell', { viewInit:
  Ed.viewInit, viewCopy: Ed.viewCopy, initFns: Ed.initModeFns, parentsForEm:
  'ed', context: ...})` with `line start`, `next`, `previous`, `rerun
  command`, `self insert`, `quoted insert`, `shell run` (Enter sends line
  input to live shell), ArrowUp/Down history, `q` bury, Space/Backspace
  scroll; shell output is appended/inserted into the Buffer via
  `Shell.run` (`b.append`/`b.insert`), `shellOrSpawn1` clear/reuse; buffer
  text editable with normal Ed commands (point/mark/selection/copy/yank/
  undo etc), `shell-exit-w` footer/modeline busy status separate overlay
  (todo 152), `buf.vars('Shell').lastLineText` tracks prompt line for scib
  live input; buffer has no file/save semantics (transient buffer in ring).
  Tests/README 2966-3000 document current read-only output view/diagnostics/
  rerun/script; 3024 output n/p error navigation; host 155 will update
  keys/UI; this slice owns service buffer semantics/contract.

## Requirements

1. **Service-side editable buffer model for shell/compile output views.**
   Give `viewKindOutput` (shell/compile views) a full editable buffer state
   and editable-view behavior for `edit`/`command` roles while retaining
   output metadata/streaming:
   - Text content: output view has mutable bounded text (lines/text) backed
     by shell output lines; expose editable-like fields `editable:true` (or
     additive `editable_output:true` plus existing `kind:"output"` preserved
     so host/tests can identify output for footer/modeline/rerun/etc),
     point/mark/selection, modified? (transient buffer; no file path/disk
     write, unsaved doesn't prompt save/quit dirty unless documented? Decide:
     output edits should not dirty real files or break quit/close-buffer
     semantics; likely no file-backed modified; transient local changes
     tracked per output buffer/undo), line_count/rows/window/current_dir
     cwd preserved; `restored` output views: after restore no output lines
     persisted per PROTOCOL; ensure restoring an edited output view does not
     persist arbitrary text/secret or treat as file; decide restore output
     view remains read-only/empty or editable empty transient buffer with
     metadata, document/test and preserve no-persistence/redaction policy.
   - Editing ops: `apply` insert/delete/newline/undo/redo/edit commands
     (indent/comment/etc where sensible or reject unsupported with clear
     code), `key` (motion, deletion, word/line ops, mark set/unset/exchange/
     region, copy/cut/yank/kill/undo/redo, search/isearch? at minimum normal
     Ed motion/edit/selection/undo commands), `view-point`, mark/selection
     endpoints/fields, point/cursor updates work on focused/target output
     view for edit/command roles, with normal conflict/base_seq/no_mutation/
     capability rules; read-only role rejected `capability_denied`; output
     remains non-file: save/save-as/revert/close dirty prompt not file-save
     (document whether save is no-op/unsupported and host prompts skip
     unsaved file confirm for output unless modified transient policy set);
     closing output buffer discards local transient edits (todo 141 all
     buffers/close-buffer semantics integration). Undo/redo buffer-local
     snapshot/line ops bounded; edited text persists across service
     snapshots until rerun/clear/close; edits/selection/point updates
     publish snapshot/seq (coalesced appropriately; output stream events
     still live updates).
   - Streaming semantics: while command runs, incoming output chunks
     insert/append consistently like Bred `Shell.run` without losing user
     point/edits/selection: define append-at-end behavior vs insert-at-point;
     preserve user cursor/scroll/mark when new output arrives (Bred append
     at end likely; shell run uses `b.append(out)` when spec.end=1, else
     insert at bep; for runline/compile scib end=1), avoid editing race
     corrupting output buffer/point beyond bounds, cap total text/output
     bound (existing shellMaxOutputBytes/line caps) and keep truncation
     marker/status; when user edits/selects/deletes lines while running,
     subsequent output appends safely; scib live shell input semantics if
     supported (host 154/155 split: at minimum buffer Enter sends/echoes line
     to live shell? current service shell-shell `run` may not maintain
     long-lived interactive process? check existing shell prompt/scib
     implementation; if interactive shell input not present, owner asks ed
     buffer movement/selection not necessarily live scib prompt — document
     scib compile case and preserve existing shell prompt environment; do
     not invent unsafe shell behavior beyond scope). Rerun (`g`) clears/
     resets output text/undo/point/mark/diagnostics and transitions
     running→exit as before (Bred rerun `clear` buffer), preserving edits
     discard warning? Bred clears buffer immediately on rerun; test defined
     behavior. `shell interrupt` cancels process; existing output text/edits
     remain. `n`/`p` diagnostic navigation via output commands still works
     (may share keys with editable movement; preserve service error
     commands); `g`/`q` etc host side.
2. **Protocol/compat/security.** Update `logic-go/PROTOCOL.md` output view
   contract/additive fields/ops (editable shell/compile output text/point/
   mark/selection/apply/key/view-point, stream append/rerun/clear/restore
   semantics, role rules/capability, no file save, bounds/no secrets) and
   README. Keep existing canonical `.state`/`.frame`/`.trace` contracts
   compatible where possible: output view entry additive fields (editable/
   point/selection/text? canonical `.state` includes full text for editable
   buffers maybe output lines already? inspect; avoid leaking output text/
   secrets into canonical/state/restore beyond existing immutability policy/
   redaction; canonical fixture baselines may need documented update if
   owner decision changes output mutable text serialization—preserve
   existing `.state` snapshots for unedited output, no secret leakage).
   Snapshot/window hot path performance/bounds: don't copy full growing
   output on every stream event beyond existing bounded 64KiB cap; lazy
   windowed line access if needed; no benchmark/latency card but avoid
   quadratic/full-buffer regressions. Streaming events continue to update
   hidden/unfocused output views safely; multiple views of same output view
   share buffer text like editable views (if duplicated via split), point
   independent per editor/pane? For editable views point is per buffer in
   core currently; mirror editable semantics/document; close view preserves
   or detaches buffer consistent.
3. **Tests/docs/non-negotiables.** Extend/add logic-go tests
   (`shell_test.go`, `shell-check.mjs`, `runline_test.go`, `editops_test.go`,
   `view_ops_test.go`, restore tests/new output buffer tests) covering:
   output view apply/key motion/insert/delete/mark/selection/copy/yank/undo/
   redo/point/view-point for shell + compile outputs; read-only role denied;
   output stream chunk appends while editing/selection preserve point/marks
   where defined, bounds/truncation; selection endpoint retrieval; rerun
   clear/reset; interrupt; diagnostics navigation; save/save-as/revert no
   file writes/no dirty file prompts; close/bury/hidden/unfocused views;
   restore with output views (no text/secret persistence, safe metadata);
   split/duplicate views/point semantics; scib/compile commands/surfaces;
   canonical `.state`/`.frame` stability for unedited outputs; token/secret
   non-leak. Update README/PROTOCOL docs. Preserve C host + Go logic service
   split (all buffer/ops in logic-go, host 155 consumes contract), canonical
   contracts, 075 path-attempt policy, role/capability checks, redaction,
   shell bounds/timeout/cancel/output limit/diagnostics/rerun, 106 cwd,
   124 palette baseline, pending 129/130/132/133/141/150/152/156 contracts/
   named splits; no benchmark/option-schema/theme changes; no `LEDGER.md`/
   `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused logic-go output buffer tests + `go test ./...` and
  `node logic-go/shell-check.mjs`/runline checks PASS twice; canonical/restore
  checks PASS; host unaffected build PASS; docs updated.
- Evidence: output view (compile and Run This Line/scib shell) reports
  editable buffer fields/point/mark/selection, accepts apply/edit/key/undo
  edits and view-point, preserves point/selection while stream output
  appends, bounds/truncates safely, rerun clears redraws, diagnostics/n/p
  still work, read-only role denied/no mutation, no file save/disk mutation,
  restore doesn't persist output text/secrets, state/frame contracts stable/
  documented, token/secret non-leak.
- Report branch, commit hash(es), exact commands/results, contract/API
  evidence, docs updates, residual limitations. Do not edit `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-154"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-154-output-editable-logic "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  in-flight 129/130/132/133 and cards 141/150/152/155/156; `host` side
  implementation is card 155. Commit WIP after each compiling milestone;
  report branch, hashes, tests, results, contract evidence, residual risks.
