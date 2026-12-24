# 105 — VC log parity: full `vc log` vs `vc log one-line`, all commits, search/keys, and syntax highlighting

Status: queued: ready — owner feedback 2026-12-24: VC log/one-line parity, all commits, search keys, highlighting; 039/069/111/106 merged baselines; active 064 WIP `f4a9bc4`/070 WIP `a0b4963`; no active 105 worker
Priority: p1
Area: VC/Git log service + host VC log view / highlighting / command keymap
Verified against: main `55c650a` (2026-12-25; production tree same as `0e582ec`; 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; active 064 branch base `939c964`, 070 WIP `a0b4963`)
Touches: `logic-go/{vc.go,service.go,PROTOCOL.md,*_test.go,vc-check.mjs}`;
`host-wayland/{host_vc.c,host_commands.c,host_input.c,host_special_views.c,service-client.c,service-client.h,host_render.c,README.md,tests/138-vc.sh,new focused vc log tests}`.
No mutations/commit/push/pull actions (remain read-only per 039) and no
launcher/opt/bench changes. No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (039 `7feddfecd` and 069 `ccb8c9c89`; 111 `751437f74`; 106 `3674d3a`). **Hard file conflicts:** queued **103** owns VC equal/diff/commit-step handlers and host `host_vc.c`/commands/input/service-client/tests138 — 105 owns VC log full/one-line/highlight/search/commit-open in the same VC service and host VC view/keys: true same-area conflict; serialize 103/105 (or explicit named function split only if lead assigns). Active **070** WIP edits `service.go` symbol handler/symbol_index*/lsp* files, symbol-overlay functions in `host_render.c` (`host_symbol_overlay_cols`/`host_symbol_fit_cols`/`draw_goto_picker_overlay`/`draw_workspace_symbol_overlay`/`draw_references_overlay`)/`host_special_views.c` pointer parity/tests164, docs/PROTOCOL/SYMBOLS/OMNISEARCH-HANDOFF/fixtures — 105 owns VC log handlers: split `service.go` named hunk or serialize. Active **064** owns top/processes/options host_processes/commands/input/render/tests sections — 105 owns VC log content/highlight/keys in host_vc/commands/input/render/tests138: named function/hunk split or serialize. **Split required (named sections):** live **098** view/ring handlers in `service.go`/PROTOCOL; **107** isearch key dispatch in `host_input.c`; **108/109/110/117/118/119/122/124** shared host commands/input/render/special_views/README/tests — named function/hunk ownership or serialize; merged **101/106/111/116/120/121/125/127** baselines preserve Man palette/current-dir/modeline/tab/display behavior. **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/138-vc hunks; lead integrates docs. **Parallel-safe with:** **113** (test runner files disjoint; docs/timing coordination with 064/070 bench docs), **098** with named `service.go` handler split, **119** with named host_input/wayland scroll split, **117** if host_render highlight hunks are named-split; otherwise otherwise named splits/avoid 105's production files. Active **064** WIP `f4a9bc4` now owns top option schema/layers, options overlay edit/reset, filter history/sort commands and focused test163: `host-wayland/{host_processes.c,host_processes.h,host_commands.c,host_prompts.c,host_special_views.c,host_internal.h,tests/163-top-options-polish.sh}`, `bin/{trich-option-schema.mjs,trich-profile-check.sh,trich-profile-config-check.sh}`, `logic-go/{option_schema.go,processes.go,restore.go,service.go,process_top_options_test.go,cmd/trich-service/main.go,fixtures/option_schema_manifest.json,fixtures/option_schema_parity.json}`, `bench/top-bench.mjs`, docs README/PROCESSES/PROTOCOL; active **070** WIP `a0b4963` (own 070 slice `fbd98ec..25f0cca`; branch tail `5f1b8d0..a0b4963` duplicates merged 112 phase B commits — integrate only the 070 slice or clean-rebase onto `55c650a`) additionally owns `bench/{SYMBOL-NAV.md,check-symbol-provenance.mjs,symbol-bench.mjs,results/symbol-bench.json}`, `logic-go/{symbol_index_test.go,symbol-index-check.mjs}` plus prior symbol overlay/service/docs/fixtures; use named function/hunk splits against these actual files or serialize. Preserve 075 path attempts, read-only/no-mutation/no-seq/no-restore, argv-only git/filtered env/bounds/timeout/cancel, and redaction/non-leak. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Goal

Bring VC log behavior to Trich parity: separate full `vc log` and compact
`vc log one-line` commands with Trich's key bindings (`C-x v L` full, `C-x v l`
one-line, plus `C-x v S`/`s` search variants), show the complete log rather
than silently cutting at 20 commits, render highlighted commit rows (clickable/
accented hash, colors for log fields), and support log navigation/opening a
commit patch read-only.

## Current state (verified on main `782c9d443`)

- Electron Bred `js/vc.mjs`: `C-x v L` -> `vc log` (full `git log` with
  `core.lang='git log'`, mode `VC Log`; `u==4` universal argument adds
  `main..HEAD`); `C-x v l` -> `vc log one-line` (`git log --oneline
  --no-decorate`, mode `VC Log One-Line`, universal `main..HEAD`); `C-x v S`
  -> `vc log search` (prompt/history, `git log -S term`, full); `C-x v s` ->
  `vc log search one-line` (`git log --oneline --no-decorate -S term`);
  one-line decorates `^([0-9a-f]+)` as clickable `.vc_log-hash`
  (`css/vc.css` colors it `var(--rule-clr-comment)`) and Enter/`e`/`=`/click
  shows the commit patch (`bin/git-show`), `n`/`Tab` and `p`/`C-Tab` move
  commits, `g`/`l` refresh, `L` converts to full, `q` buries; full log view
  supports commit selection/show and commit navigation too. Logs are not
  capped at 20 commits by Trich.
- Native `vc` service `vcRunLog` uses `vcDefaultCommits = 20` (max 100), returns
  structured commit summaries `{hash, full_hash, author, date, subject}`;
  host `host_vc.c` renders all three actions uniformly as plain rows
  `hash date author subject` and has only one command `vc log` bound to
  `C-x v l` (no `vc log one-line`, no `C-x v L`, no search variants, no
  full-vs-one-line mode/rendering, no commit patch open, no highlighting).
- `tests/138-vc.sh` asserts current `vc log` command/key rendering; update
  intentionally with parity tests. `PROTOCOL.md` `vc` entry documents `limit`
  1..100 default 20 — update docs/fields/semantics. As with `C-x v v`/card
  103, default VC target selection must use the active buffer/pane's current
  directory (card 106): a Dir buffer listing another repo's log/status/diff
  must query that repo, not the startup `--work` repo.

## Requirements

- Service/protocol:
  - `vc log` supports full and one-line formats (explicit response field or
    separate action/`format`, additive to preserve existing fields). Full log
    should carry enough bounded structured data to render multi-line Trich-like
    git log entries (commit hash/short/full, author, date, refs/subject/body
    lines or pre-rendered bounded plain lines + highlight spans/kind classes);
    one-line carries compact hash + subject rows. Include explicit
    `truncated`/byte/commit cap markers and no-page/path leak rules; never dump
    unbounded raw body/text into logs.
  - Default log commands show **all** commits (no implicit 20 limit), bounded
    by a documented byte/output/line safety cap with visible truncation marker
    and perhaps a high explicit cap; explicit `limit` remains supported for
    scripts/callers. Ensure large-history repos stay bounded/asynchronous and
    time out/cancel cleanly.
  - Search variants: bounded `-S <term>` query support (reuse prompt/history,
    never log term; empty/too-long reject/no request; read-only/no mutation),
    with full/one-line format; optional path/range (`main..HEAD` universal-
    equivalent) support where protocol allows.
  - Read-only commit show/diff for the selected commit can reuse/extend
    existing `vc diff`/`show` read paths (bounded patch response; no mutation);
    document fields and caps.
- Host UI/command parity:
  - Commands and keys: `vc log` on `C-x v L` (full), `vc log one-line` on
    `C-x v l` (compact), `vc log search` on `C-x v S`, `vc log search one-line`
    on `C-x v s`; update describe-key/A-x/profile/script/agent-cli docs/demos
    and existing tests; keep compatibility aliases explicitly documented if
    needed so existing script tests do not silently break.
  - Render highlighted log views: syntax/palette colors for commit hash/date/
    author/subject/body/refs matching Trich's `git log`/`.vc_log-hash` spirit
    (hash clickable/accented, distinct field colors; dark/light/scale/partial
    redraw PPM parity), visible mode/title (`VC: log` vs `VC: log one-line`),
    scrollbar/scroll/selection cursor, commit next/prev (`n`/`p`/Tab/C-Tab),
    Enter/`e`/`=`/click opening the selected commit patch read-only (reuse VC
    patch view/hunk navigation, preserve source open/back), optional `o`
    other-pane behavior if in scope, and no visible key-hint footer (coordinate
    104; log footers only summary/count/truncation).
  - Update `PROTOCOL.md`, `README.md`, `tests/138-vc.sh`, and focused PPM/log
    tests; preserve read-only role/capability denials, no mutation/seq/restore
    changes, and redaction/non-leak (log subjects/branches/paths not in logs).

## Acceptance

- Go/service `vc` check + Go tests with fixture repos: full vs one-line output,
  >20 commits (e.g. 50+ all returned/visible with truncation cap behavior),
  long-message/multiline commit bodies, search `-S` hits/none/redaction,
  commit show/diff selection, no-HEAD/empty repo, timeout/cancel/stale,
  read-only/no-mutation/secret non-leak.
- Host `tests/138-vc.sh` + new focused log tests twice and
  `make -C host-wayland check` pass; PPM evidence dark/light/scale
  for highlighted full and one-line log, selection/navigation/open commit,
  `C-x v L`/`C-x v l`/`C-x v S`/`C-x v s` describe-key/command dispatch, and
  no key-hint footers. Report branch, commit, exact tests/PPM/log evidence,
  cap thresholds, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-105"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-105-vc-log "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, PPM/log
  evidence, and residual limitations.
