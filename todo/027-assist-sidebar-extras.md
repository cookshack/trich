# 027 — Assist sidebar mode extras and clickable navigation (Dir / Code / Man / editor)

Status: done — merged on main as `2522d23d7` (Assist mode extras/clickable navigation; focused 120/116 twice + test-keys + full host check PASS)
Priority: p1
Area: Assist sidebar / contextual actions / Code-Dir workflow
Verified against: main `4c8be5f11` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh,test-keys.sh,test-saveas.sh,README.md}`;
`logic-go/{views.go,dir.go,opencode.go,service.go,PROTOCOL.md,*_test.go,*check.mjs}`
only if additive snapshot/session/listing fields are needed for sidebar rows.
Conflicts: depends on card 026 (sidebar shell/summary) — do not duplicate its
layout/toggle work; host `wayland-host.c` serialize with 013/014/017/018/022/
023/024/026 and active lead UI work; pointer click routing overlaps 013/014/017;
Code fields overlap 016; Man links overlap 017; logic-go snapshot fields
coordinate with 011/012/016/022/025 (025 snapshot hot path). Do not edit
`LEDGER.md`/`STATUS.md`/`DECISIONS.md`; keep one window/context and canonical
`.state`/`.frame`/`.trace` contracts unchanged.

## Current state

Card 026 adds the Assist sidebar shell and contextual summary. Electron's
Assist sidebar also renders mode-specific extras and clickable rows; native
currently has no equivalents. Oracle (`ext/assist/assist.mjs`, `js/dir.mjs`,
`ext/code/code.mjs`, `js/man.mjs`, `js/wode-lang.mjs`):

- `ext/assist/assist.mjs`:
  - mode spec `Mode.add(key, { assist: { extras, pages, afterRefresh } })`
    (`js/mode.mjs` defaults `assist = {}`);
  - `refresh` clears and rebuilds extras (`setExtra(extra, end)` with `head`,
    `co`, `skip`, `end` ordering), preserves per-extra scroll offsets across
    rebuilds, calls `mode.assist.afterRefresh(view)` after rows are inserted;
  - `setPages` for editable views when `view.buf.mode.assist.pages` (default 1
    in `js/wode-lang.mjs`; patch mode sets 0): splits lines at form-feed `\f`
    (line text starts with `\f`) into pages with `Pages (N)` heading and rows
    clickable via `open link` to that line; marks current page;
  - `setBranch`/`setDir`: branch/name/hash via async `git` and directory line
    using `Ed.makeMlDir(view.buf.dir)`;
  - code grid (`Lang`/`Offset`/`Token`), signature, def/callers (LSP) when
    available; sidebar key forwarding (`onEmEmpty: forward`) sends keys not
    handled by sidebar to the main view beside it, preserving Enter/y/n prompt
    behavior, and `update` debounces refresh (360ms).
- `js/dir.mjs`: Dir Assist extras:
  - `dir-counts`: `<fileCount> files, <dirCount> dirs` computed from listing;
  - `code-sessions`: heading `Code Sessions`, lists Code buffers in the same
    directory (`b.dir == dirPath`), title from `sessionTitle || prompt ||
    'New session'`, clickable `data-run="switch-to-buf"` with `data-buf-id`;
    shows `None` when empty; long titles ellipsized.
- `ext/code/code.mjs`: Code Assist extras:
  - `session-title` (`sessionTitle || prompt || ''`), `session-start`
    (`Started: <formatted>`);
  - headings `Subagents` and `Subsessions` with one row list of lanes
    (`Ui.subagentsList(view,'main'|'call'|'adopt')`); headings always drawn
    even when empty; current row emphasized; click switches Code tabs/lanes;
    `afterRefresh` calls `Ui.applyCurrent(view)`; filter control toggles only
    running lanes (`assist-mode-subagents-filter`); lane list scrolls itself
    with saved offset.
- `js/man.mjs`: `man-sections` extra heading `Sections` listing TOC entries;
  skip when no sections; rows `data-run="man goto section"` with buffer id and
  section id; click jumps that Man view to section.
- `js/wode-lang.mjs`: patch mode's `patch-files` extra lists files touched by
  patch with current file emphasized; click opens link.

Native data already present or host-local:
- Dir listing rows/entries are in `ServiceViewEntry.listing_entry_items` and
  `ServiceListingEntry` kind; sort/filter/marks/show flags exist; host can count
  files/dirs bounded from entries (or service can add additive counts).
- Code sessions: `ServiceView.sessions[]` (`ServiceSession` has id, parent_id,
  lane, lane_kind, agent, title, status, view); external views carry session id,
  status, pending permission/question, prompt, rows/actions. `host_session_select`
  and session picker already switch sessions/views. Subagent/subsession lanes
  are present in domain sessions and/or external views (verify against card
  016 if it lands).
- Man is currently host special state (`Host.man`, `ServiceManResult` with
  sections titles/lines, `section_index`, `host_man_section_select(index,
  source)` and `host_man_scroll_to`); no service view needed for current page.
- Editable buffers have text in `ServiceViewEntry`/core; form-feed lines can be
  detected for pages; dir can be derived from buffer name; branch/hash require
  async git (optional/cached, never on render path).

## Requirements

- Mode extras model in sidebar (`host-wayland`):
  - Extend card 026's sidebar content model with per-mode extras/sections:
    keyed sections with heading, bounded rows, current-row marker, optional
    row action. Preserve ordering (main summary, extras, pages, branch/dir),
    scroll offset per section across refreshes, and `afterRefresh` current-row
    update. Bound rows/labels/columns; escape/truncate safely; no raw file
    contents/secrets/tokens in logs. Rebuild only on relevant view/session/Dir/
    Man/buffer change, coalesced/debounced enough to avoid per-event render
    storms (do not regress interactive latency).
  - Row actions: clicking a row invokes the corresponding existing command/
    key path or host action; log `info host_assist_action ...` safe fields;
    no mutation/no-op on stale target (view/session/section closed/changed);
    clicks must not leak into editor selection/scroll regions or break
    card 026's topbar click-to-execute/Yell-message behavior and existing pointer interactions.
  - Scroll if extras exceed sidebar height (wheel/keys/prompt? adapt to 025's
    focus model). If sidebar is focusable, forward unhandled keys to the main
    view like Electron; if 025 keeps it non-focusable, document and ensure
    keyboard editing in main pane is unaffected. Preserve light/dark/scale.
- Dir extras:
  - Summary/counts section: readable `N files, M dirs` counts matching visible
    listing entries (bounded; compute bounded in host or additive snapshot
    fields). Show `None`/0 cleanly for empty dirs; update on create/delete/
    filter/sort/marks refresh. Clicking counts optional/no-op.
  - `Code Sessions` extra: list Code sessions/buffers associated with the
    same directory/workspace (match Electron by directory; if native only has
    one workspace/session list now, map by dir/root safely and document), title
    (bounded), status/current marker; `None` when empty. Clicking a row
    switches/focuses that Code buffer/session via existing focus/session op
    (update pane/view/focus/state normally, publish snapshot, log action);
    do not just change sidebar text. Stale/closed session row is a safe no-op.
- Code extras:
  - Session title/start summary (start only if available from existing data;
    add additive runtime/restore field only if already tracked, no fake values)
    and `Subagents`/`Subsessions` sections listing lanes from existing external
    views/domain sessions (main/session current marker; heading always visible
    or documented empty state; preserve Electron's always-drawn headings for
    Subagents/Subsessions where data exists). Row shows safe title/agent/status
    (e.g. done/running/error) bounded, current lane emphasized.
  - Clicking a lane/session row switches Code view/focus to that lane (use
    existing session/view switch/focus paths; update current markers and
    snapshot; log action); test main + subagent + subsession switching. Do not
    duplicate/conflict with card 016's agent/model controls; 026 only lists and
    switches existing sessions/lanes. Optional if cheap: filter icon toggling
    running-only lanes like Electron, persisted runtime-only; not required.
- Man extras:
  - `Sections` extra listing current Man page TOC titles from host Man result,
    current section marker, bounded/truncated; hidden/empty when page has no
    sections. Clicking a section jumps that Man view to the section line via
    host Man scroll/section path (preserve section index/keyboard n/p/link
    state and logs). Update on new page/refresh/section move; stale section
    click safe. Coordinate with card 017 Man link pointer work.
- Editor extras:
  - `Pages (N)` section for editable views where mode allows pages (default
    on like Electron; patch/diff excluded if detectable; document rule):
    split at lines beginning with form-feed `\f` (UTF-8 safe), list page
    start snippets/titles bounded, mark current page from point, click scrolls/
    sets point to that page line (through existing `open line`/`set-point`/
    scroll path; update status/point/snapshot normally). CRLF/form-feed edge
    cases handled; no pages when none/formfeed absent.
  - Directory line from the buffer path shown readable (e.g. `Dir <relative
    parent>`), and optional branch/hash line for file-backed views: if
    implemented, run git asynchronously/cached per dir, never block first
    paint/snapshot, bound timeout/output, degrade silently when git absent/not
    a repo; do not introduce per-frame subprocesses. If branch is skipped,
    document that as a deliberate limitation. LSP signature/def/callers are
    out of scope for native unless a bounded existing source is available;
    document skipped.
  - Optional patch `Files` extra only if native has a patch/diff editor mode
    with a cheap file list; otherwise not required.
- Tests / docs:
  - Host `test-headless.sh`/`test-keys.sh`/fixtures: sidebar shows Dir counts
    and Code Sessions list with real titles, clicking switches to that Code
    buffer/session (focus/active view changed, snapshot/log/PPM evidence);
    Code sidebar lists main/subagent/subsession lanes with statuses/current
    marker, clicking each switches view, stale row safe no-op, list scroll
    preserved on updates; Man Sections list matches parsed man pages and click
    jumps section (`man_section action=select`/scroll evidence), update on
    refresh/page change; editable Pages list appears/current marker/click
    moves point/scroll for CRLF/multiple/none; dir line shown; optional async
    branch test if implemented; no per-frame request/process storm; light/dark/
    scale/PPM; token/secrets/contents non-leak; sidebar click doesn't select
    editor text or steal keys when non-focused; existing tests green.
  - Any additive protocol/snapshot fields get Go tests/checks and PROTOCOL/README
    docs; keep old snapshots/restore compatible. Update
    `host-wayland/README.md` with assist extras/actions/limitations.
  - If card 026 is not merged yet, base the work on a temporary branch that
    cherry-picks/rebases 026 or coordinate with the lead; do not create a
    parallel sidebar implementation.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-keys.sh`, `test-editops.sh`, `test-saveas.sh`).
- If `logic-go`/protocol changed, `cd logic-go && GOTOOLCHAIN=local
  GOPROXY=off CGO_ENABLED=0 go test ./...` passes; otherwise state host-only.
- Report branch, commit hash, commands/results, PPM/log evidence, and any
  skipped Electron extra (LSP/branch/patch) with reason.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-027"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-027-assist-extras "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
