# 150 — Commands still opening new tabs; Run This Line/compile/shell output should reuse the focused pane buffer

Status: done 2026-12-25 — merged `6f8facf` (rebased `b58f93e`+`724f483`+`64a547a`+`6f8facf` onto main `a16142d`; TEST-COVERAGE union): logic `shell.go` matching idle output reuse by surface+full command (same view_id reset via prepareShellView; running conflict event_failed `"Command already running"` no_mutation, restored placeholder never match), `placeShellOutputView` replaces active pane in place (no appendViewAsTab; previous view stays in ring, hidden-bar live tab stays hidden, 0-tab blank wraps deterministic first live tab, split active pane only, missing root/pane append), explicit rerun unchanged; host `host_runline`/prompt result logs tabs/active_tab_index/tab_bar_hidden/active_view; audit docs PROTOCOL/README; tests `logic-go` shell/runline/shell-check, host 126/127/128/139/185 (`185-shellrun-pane-reuse.sh`), test-shell-compile/test-runline. Gates: worker Go tests + shell-check twice PASS, focused host twice PASS, full host 124/124 PASS; lead post-rebase build + focused 185/126/127/128/139 twice PASS, Go `go test . ./cmd/... ./internal/...` PASS 21.9s, shell-check PASS; canonical rebuilt fresh. Residual: bare open-file default add-tab semantics preserved; top/processes existing tab behavior documented; running-command conflict covered Go/shell-check; 185 E2E covers hidden/visible/split/narrow/scale2.
Priority: p1
Area: logic-go shell-run output view placement/buffer reuse + host command/prompt expectations / pane/tab tests+docs
Verified against: main `91d975a` (2026-12-25; planner sync #72; 131/134/137/149/158/159 merged; 150/151/160 WIP; 152 branch base; 153-157 queued)
Touches: `logic-go/{shell.go,runline.go,view_ops.go if pane replace helper,views.go,restore.go if layout,shell_check/shell-check.mjs,runline_test.go,shell_test.go/tab/add tests,PROTOCOL.md}`; `host-wayland/{host_commands.c,host_prompts.c,host_runline/output key handling,host_input.c if keys,host_internal.h,README.md,TEST-COVERAGE.md,test-runline.sh,tests/128-shell-runline.sh,tests/139-prompt-editors.sh,tests/050-m5.sh/073/080 if shell compile expectations,new focused pane-reuse test}`; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **064/070/106/111/120/121/127** baselines; **130** (logic-go Dir viewport/scroll `views.go`/`view_ops.go`) and **132** (logic-go Markdown disk state `views.go`/`service.go`/PROTOCOL) are in flight on lead worktrees — named function/hunk splits or serialize if shell-run touches `views.go` layout helpers/PROTOCOL; **133** host disk popup shares host commands/input/prompts maybe other paths; **138/145/146** prompt/input changes share host prompt submit for shell/compile (`host_prompts.c` shell/compile submit) — coordinate named hunk split; **141** close buffer all buffers touches output view close/introspection; coordinate named split; **149** first-line mode affects editable mode/shell detection only (host renderer) likely disjoint; **135** Docker backend/service.go named split if shared service dispatch; **098/113** etc production-disjoint except docs/test numbering; **113** runner files disjoint. **Split required (named sections):** live **130/132** in-flight logic `views.go`/`view_ops.go`/`service.go`/PROTOCOL — 150 owns `shell.go` run view placement/reuse + shell tests; named hunk split or serialize (do not rebase/edit their files without lead ownership); live **138** prompt panel owns prompt geometry, 150 owns shell-run request/placement only; live **133/141/145/146** host command/prompt/input files in other functions — named ownership/split or serialize; live **128/129/131/134/136/137/139/140/142/143/144/147/148/149** share host render/commands/tests/README in other sections — named split or serialize; **064/070/124/127** preserve baselines. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), **149** likely host renderer-only (named docs/test splits), logic slices only with named `views.go`/`service.go`/PROTOCOL/test splits; host cards only with named function/test-hunk splits or after serializing. Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role/capability checks, redaction, shell/compile bounds/timeout/secret filtering, output diagnostics/rerun/bury/close semantics, tab lifecycle/hidden-tab/tabbar contracts, 124 palette baseline, pending 129/130/132/133 work, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "some things are still opening new tabs,
like Run This Line". Electron Bred `js/scib.mjs` `runLine`/`runCode`/
`runThisLine` call `Shell.shell1`; `js/shell.mjs` `shellOrSpawn1` finds an
existing shell buffer named `SC: <command>` (optionally `<N>` suffix) and
reuses it (clearing/rerunning) or creates one, then `p.setBuf(b, {}, ...)`
replaces the current pane's buffer (`p = spec.pane || Pane.current1()`), no
new area tab is added (`Pane.setBuf` swaps the pane buffer; old buffer stays
in buffer ring). Trich logic-go `handleShellRun` instead always creates a
new `viewKindOutput` view and calls `appendViewAsTab(..., true)`, so every
`run this line` / `run this code in shell` / `run this region in shell` /
`compile` / `shell command in buffer` opens another tab. Fix shell-run
output placement/reuse to match Bred (replace focused pane, reuse matching
output buffer when idle, no new tab) and audit other commands that still
spawn tabs unintentionally.

## Current state

- Logic-go `handleShellRun` (`logic-go/shell.go:473-640`):
  - `action=="run"`: validates surface shell/compile, source command/line/
    region/code, timeout, running cap; resolves `command,cwd` (current dir
    from request base or editable source buffer); builds
    `rec := s.vm.newView(viewKindOutput, surface, shellTitleFor(surface,
    command))`, `rec.currentDir = cwd`, `rec.Output = ...`, then
    `s.vm.appendViewAsTab(s.core, rec.ID, true)` (`shell.go:638`) — always
    adds a new area tab (or new tab with pane) and activates it. `shellTitleFor`
    (`shell.go:218`) likely `Shell: <cmd>` / `Compile: <cmd>` (Bred uses
    `SC: <cmd>`), check. `rec.ID` new each run; `s.prepareShellView` starts
    process async; response includes `view_id`, `shell` output view.
  - `action=="rerun"` targets existing output view (`view` required),
    rejects running/no command, re-prepares same view in place (no tab
    change) — rerun already reuses.
  - Host callers: `host_run_source_send` (`host_commands.c:6508-6560`) sends
    `shell-run` with `surface:"shell",action:"run",command_source:line|code|
    region`; host command `run this line` (`host_commands.c:8229`) no default
    key; script hooks `run-line`/`run-code`/`run-region` (`wayland-host.c:
    4719`) and mark selection use same; host prompt `shell`/`compile` submit
    (`host_prompts.c:6555-6588`) sends `shell-run` `surface:kind` (`shell`/
    `compile`) `command`, action run; `host_cmd_shell_command`/`compile`
    open prompts (`host_commands.c:6646-6659`); `139-prompt-editors.sh`
    asserts shell-run command path; `test-runline.sh`/`128-shell-runline.sh`
    run runline legacy/windowed and assert output view active/outputs; they
    do not assert tab count stays unchanged or buffer reuse on second run.
- Electron Bred oracle `js/scib.mjs`:
  - `runLine`/`runCode` call `Shell.shell1(..., { echo:1, end:1, hist,
    pane, dir, focus }, cb)` where callback sets mode `shell` options
    ansi enabled/specials off; `runThisLine` source pane/current line,
    `runThisLineInOtherPane` splits next/split and focuses original pane;
    `runThisCode` similar; `scib` prompt `runText` uses `Shell.shell1(sc,
    {end, echo, hist, onClose}, cb)`; compile/runText likely same
    `shellOrSpawn1(..., modes)`.
  - `js/shell.mjs:395-546` `shellOrSpawn1`: p = `spec.pane || Pane.current1()`;
    name = `'SC: ' + (spec.name || sc)` (+ args); `re = new
    RegExp('^' + escapeForRe(name) + '(<[0-9]+>)?$')`; `b = Buf.find(b2 =>
    re.test(b2.name))`; if found: if `sv.ch || sv.pending` → Mess.yell
    'Command already running' and return (no new run/replace); else detach
    old chOff, update `b.dir = dir`/modeline dirs, reuse same buffer; if not
    found `b = Buf.add(name, 'Shell', w, dir)` (mode Shell/compile?);
    then `p.setBuf(b, {}, () => { clear(); whenReady(b) })` — replaces
    the current pane's displayed buffer with b (no new tab, no split; old
    buffer remains in ring, can switch back), focuses p by default.
    `run()` appends/inserts output into that buffer; `onClose` sets shell
    exit; `g` rerun command on shell buffer; close buffer interrupts
    current process; shell buffer mode/opts/ansi/highlight; `Shell` buffer
    name includes command so different commands create/reuse separate buffers.
- Trich service pane/tab model (`logic-go/views.go:1119-1170`,
  `replaceActiveView`/`replaceActiveTab`, `appendViewAsTab:1408`):
  `replaceActiveView` swaps the active pane's view in place and activates it
  (used by open-dir/open-file replace); old view remains in `vm.views`/ring
  (verify) and can be switched via Buffers/bury; `appendViewAsTab` creates
  new tab/pane for new file/tab-add semantics. `openFileInternal`
  (`view_ops.go:232`) uses replaceActiveTab when `replace:true`; builtin open
  uses `activateView` when existing pane shows view; service `dir.go:1448/1482`
  uses appendViewAsTab on open-dir split/no current pane; `processes.go:2737`
  new top tab; `views.go:1583/1614` Code/external view creation append tab;
  shell.go:638 only direct unconditional append for shell-run. Need audit
  which of these correspond to Bred `Pane.setBuf` (replace pane) vs explicit
  new tab (C-t, open new file? Bred Dir e / open-file likely Pane.setBuf too
  — existing 106 add-tab semantics intentionally added new tab for explicit
  new file; keep intentional new-tab commands documented/tested). Owner says
  "some things are still opening new tabs, like Run This Line" — card must
  cover shell/compile/runline/run-code/region/shell prompt first and audit
  any other user-invoked output/help/buffer commands spawning tabs when Bred
  replaces/reuses pane buffer, preserving explicit `tab add`/C-t/new-tab
  commands and existing open-file/Dir add-tab tests unless intentional
  Bred change is documented/coordinated.

## Requirements

1. **Shell-run output replaces current pane, no new tab.** Change
   `handleShellRun` action run so a new run's output view is installed in the
   active/focused pane (current pane position, tab index unchanged, tab count
   unchanged, tab bar visibility unchanged; hidden-bar/tabless rules
   preserved; split pane only affected pane; no new tab/area tab and no
   automatic `appendViewAsTab`). The previous view remains live in ring/
   buffers so `C-x b`/`buffers`/bury/back/history can return to the source
   editable buffer; source buffer state (undo/point/modified/cwd) preserved;
   pane current_dir/modeline/title/Dir header make output view's cwd/command
   accurate; focus becomes output view (Bred focus default 1) and output
   view is closable/buryable via existing output semantics (`q`, `C-x k`,
   key actions, rerun `g`, diagnostics navigation). If no current pane
   (0-tab/legacy startup edge), create deterministic first live pane/tab as
   existing open paths do; preserve hidden tab bar state semantics.
   `run this line`, `run this code in shell`, `run this region in shell`,
   script `run-line`/`run-code`/`run-region`/mark region, host prompt `shell`
   (`shell command in buffer`) and `compile` prompt all use this path and
   stop opening tabs; `C-c c` compile prompt output also replaces current
   pane. Preserve output view fields/status/exit/timeout/truncation/
   diagnostics/cwd/command, rerun in place, runline source extraction and
   redaction; host logs/window requests unchanged except state behavior.
2. **Reuse matching output buffer like Bred (`SC: <cmd>`) when appropriate.**
   For repeated runs of the same command/surface (e.g. Run This Line twice,
   compile prompt same command, run-code same code) find existing matching
   output view/buffer by command/surface/name pattern (Bred exact name with
   optional numeric suffix; decide Trich title canonicalization e.g.
   `Shell: <cmd>`/`Compile: <cmd>` or `SC: <cmd>` while keeping existing
   tests/log fields if possible, document mapping) and reuse it **if not
   running** rather than creating a duplicate output buffer on every run:
   detach/replace old run state, clear previous output/diagnostics/status,
   update cwd/command/timeout, rerun in same view record (preserve its
   ring/layout/tab location), place/reveal it in current pane (replace
   current pane, no new tab), reset exit fields; if existing matching
   command is currently running → structured error/yell ("Command already
   running") with no mutation/no new view/no replacement (Bred parity, no
   partial state/seq? existing service error contract; document code/
   no_mutation). If no matching idle output view exists, create new output
   buffer and replace current pane (previous output view stays live in ring
   if different command, like Bred's separate SC buffers). Rerun action on
   explicit view continues to rerun that view in place even if another view
   focused; no duplicate side effects. Preserve shell running cap per
   process; command/source secrets not logged beyond existing policy.
3. **Audit other tab-spawning commands and preserve intentional new-tab
   commands.** Grep logic-go `appendViewAsTab` call sites and Bred oracle
   `Pane.setBuf`/`Buf.add`/Cmd behavior to classify user-invoked commands:
   shell/compile/runline (fix above), top/processes/docker/Code session/new
   file open/Dir open/Buffers/About/Options/Man/Markdown links etc:
   verify whether owner-visible Bred behavior replaces current pane buffer
   or reuses an existing command buffer vs intentionally opening a new area
   tab (`tab add`/C-t/new-file explicit new tab semantics documented by
   121/106/060/050 tests). Fix any other clearly unintended new-tab path
   (e.g. repeated `compile`/`shell command in buffer` currently new tabs,
   output rerun/new output copies) under the same replace/reuse rule without
   breaking explicit tab-add/new-tab / split-open / restore behavior. If an
   additional command needs a behavioral change touching shared files owned
   by active cards 130/132/141, coordinate named function/hunk ownership or
   leave documented follow-up card in report rather than hard-conflict.
   Preserve existing `tab add`/C-t creates fresh tab (visible/hidden rules),
   `open-file` explicit `replace:true` vs add-tab semantics that existing
   tests expect; update tests only for shell/compile/runline tab-count
   expectation unless classified intentional change documented with Bred
   oracle evidence.
4. **Tests/docs/non-negotiables.** Extend `logic-go/runline_test.go`,
   `shell_test.go`/`shell-check.mjs`, `tab_close_test.go`/`add_tab_test.go`
   (and restore tests): assert runline shell-run from editable with single
   tab leaves `len(tabs)==1`, active pane view changes to output, previous
   editable still in ring/focusable/buffer list, source data intact; second
   run same command reuses output view id/buffer (clears old output,
   new exit/cwd), different command creates separate output buffer but still
   replaces current pane/no new tab; matching running command rejects
   structured error/no mutation; compile/shell prompt commands same;
   script run-line/run-code/run-region/mark selection/windowed/legacy/core;
   output rerun/bury/close/diagnostics still work; hidden-tab/no-tab/
   split-pane cases; restore/state/frame contain output views/tab layout
   correctly and no duplicate tabs; response `view_id` existing reused id.
   Extend host `test-runline.sh`, `tests/128-shell-runline.sh`,
   `tests/139-prompt-editors.sh`, shell/compile tests to assert no tab
   creep across repeated runs (tabs count/log/pane/active view; PPM/tab bar
   unchanged), active output view replaces editable, original buffer
   available via C-x b, hidden-tab/split/narrow PPM, token/secret non-leak.
   Update README/TEST-COVERAGE/PROTOCOL (shell-run placement/reuse contract,
   new output behavior; no canonical regression; state/frame/restore schema
   unchanged unless fields additive) and classify intentional new-tab
   commands. Preserve C host + Go logic service split, canonical contracts,
   075 path-attempt policy, role/capability checks, redaction/secret
   filtering, shell/compile bounds/timeout/errors, diagnostics, 124 palette
   baseline, 127/129/130/132/133 pending layout/attention contracts, 106 cwd;
   no benchmark/latency/option-schema/theme changes; no `LEDGER.md`/
   `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Focused `logic-go` runline/shell/tab tests (`go test ./...`) and
  `node logic-go/shell-check.mjs`/runline checks PASS twice; host
  `test-runline.sh` (legacy + windowed), `tests/128-shell-runline.sh`,
  `tests/139-prompt-editors.sh`, affected tab/close/shell tests PASS twice;
  `make -C host-wayland check` (supported `HOST_TEST_JOBS`) PASS once with
  unrelated flake rerun documented.
- Evidence: from single editable tab, run this line/run code/run region/
  compile/shell prompt repeatedly: tab count/bar remains unchanged, pane
  shows output, source buffer remains switchable; same command second run
  reuses output view/buffer (clears/reruns, same view_id where reused) when
  idle; different command new output buffer still replaces current pane;
  running-command conflict structured error no mutation; rerun/bury/close/
  diagnostics/restore/PPMs/narrow/scale2/split/hidden-tab; token/secret
  non-leak; audit list of other new-tab commands with intentional decisions.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-150"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-150-shellrun-pane "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  in-flight logic 130/132 (`views.go`/`view_ops.go`/service/PROTOCOL) and
  host 133/138/141/145/146 plus 149; do not duplicate work. Commit WIP after
  each compiling milestone; report branch, hashes, tests, results, PPM/log
  evidence, residual risks.
