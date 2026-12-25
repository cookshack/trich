# 105 — VC log parity: full `vc log` vs `vc log one-line`, all commits, search/keys, and syntax highlighting

Status: done 2026-12-25 — reconciled: implementation already merged in main on 2026-12-24 (final commit `b0008a5`, ancestor of `485bef9`); card body/acceptance retained as history; lead queue sync no code change.
Priority: p1
Area: VC/Git log service + host VC log view / highlighting / command keymap
Verified against: main `fab8455` (2026-12-25; includes 124 merged `9b339c1`/`6f90141`, 32f7e48 test163 tiers docs; includes 064 integrated `9689c1e..1ae4c41`, 070 merged `b628c8d..42a7704`, ec9ea09 test164 tiers/selftests/coverage docs, 112B `b5797be`, 112A/121/125 `2afcc33`, 106 `3674d3a`, 127 `330c28c`, 116 `0f18f2d`, 120 `ea2f773`, 126 `6628ebb`, 123 `7826d931c`, 114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{vc.go,service.go,PROTOCOL.md,*_test.go,vc-check.mjs}`;
`host-wayland/{host_vc.c,host_commands.c,host_input.c,host_special_views.c,service-client.c,service-client.h,host_render.c,README.md,tests/138-vc.sh,new focused vc log tests}`.
No mutations/commit/push/pull actions (remain read-only per 039) and no
launcher/opt/bench changes. No `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none (039 `7feddfecd`; 069 `ccb8c9c89`; 111 `751437f74`; 106 `3674d3a`; 064 `1ae4c41`; 070 `42a7704`). **Hard file conflicts:** queued **103** owns VC equal/diff/commit-step handlers and host `host_vc.c`/commands/input/service-client/tests138 — 105 owns VC log full/one-line/highlight/search/commit-open in the same VC service and host VC view/keys: true same-area conflict; serialize 103/105 (or explicit named function split only if lead assigns). **Split required (named sections):** live **098** owns view/ring handlers in `service.go`/PROTOCOL — 105 owns VC log handlers in `service.go`/`vc.go`, named function/hunk split or serialize; live **107** owns isearch key dispatch in `host_input.c`; live **104** edits `host_vc.c` footer/hints/tests138; merged **124** palette/theme baseline and live **108/109/110/117/118/119/122** share host commands/input/render/special_views/service-client/README/tests in different functions — named function/hunk ownership or serialize; merged **064** (`1ae4c41` top/options/option schema/host test163), **070** (`42a7704` symbol overlays/service/bench/docs), **101/106/111/116/120/121/125/127** preserve Man palette/current-dir/modeline/tab/display behavior.  New live owner-feedback cards **128-137** (128 palette active-line, 129 host modeline/Dir header, 130 logic Dir viewport, 131 Describe Key/ASCII, 132 logic Markdown disk state, 133 host disk popup, 134 clear echo on input, 135 logic Docker backend, 136 host Docker UI, 137 ruler guide) are ready queued; they share host_render/input/commands or logic views/service/PROTOCOL files in named sections — coordinate named function/hunk/test-hunk ownership or serialize (see each card). **Doc-only coordination:** README/PROTOCOL/test.sh/test numbering/138-vc hunks; lead integrates docs. **Parallel-safe with:** **098** with named `service.go` handler split (PROTOCOL/test docs only), **107** (core/editkeys + host_input named split if shared; host_vc/commands/input vs host_input/render; docs only), **113** (runner files disjoint; docs/timing coordination), **119** with named host_input/wayland scroll split, **117** if host_render highlight hunks named-split, otherwise named splits/avoid 105's production files. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve 075 path-attempt policy, read-only/no-mutation/no-seq/no-restore, argv-only git/filtered env/bounds/timeout/cancel, and redaction/non-leak. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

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
