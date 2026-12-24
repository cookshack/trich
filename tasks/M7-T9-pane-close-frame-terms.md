# M7-T9 — Service pane close/max (`pane` op) + restore/focus semantics

Status: done
Owner: agent

## Goal

Owner feedback: "a way to close panes (`c-x 0` like electron would be good)" and
pane/frame terms. Implement the service half now (logic-go only) while host
M7-T5 owns host files; host `C-x 0`/`C-x 1` and split orientation alignment are
in M7-T10 after M7-T5.

## File ownership

Edit `logic-go/{view_ops.go,views.go,restore.go}` as strictly
needed, new `logic-go/pane-close-check.mjs`, append Evidence card
only. Do NOT edit host-wayland, logic-go/test.sh/PROTOCOL/ledger/status/root
docs/m4/m5 or other cards; lead integrates. Runs concurrently with host M7-T5
and bin M7-T8.

## Requirements

- Service `pane` op: add `action:"close"` and `action:"max"` (keep `split`,
  `focus` unchanged):
  - `close`: close active or named pane (resolve current selection/target),
    remove it from the layout tree and collapse its parent split to the
    sibling, remove its tabs/views from the layout and set a deterministic
    focused neighbor (sibling's active tab/pane; next/prev deterministic);
    buffers/files on disk are untouched. If only one pane exists, reject with
    structured error (e.g. `last_pane` / `only_pane`), no mutation/seq bump.
    Unsupported pane id `pane_not_found`; stale `base_seq`/read-only deny with
    no mutation. Do not leave dangling active_pane/focus/history refs. Canonical
    `.state`/`.frame` v0 outputs unchanged. Restore validation still accepts
    existing layouts and saved layouts after close.
  - `max`: close all other panes, keep target/current pane tabs/active tab and
    focus; one-pane layout is ok/no-op without errors; deterministic, no
    dangling refs.
  - View/tab cleanup for closed pane must not delete editable buffers or
    external session state improperly; closed Code/Dir views can be reopened /
    remain valid as existing close/tab paths do; document behavior.
  - Terms in docs/comments: Electron Bred frame = vertical split/side-by-side
    column, pane = horizontal split/stacked row; keep existing wire layout
    schema (`kind:"pane"`/`"split"`, orientation) compatible.
- New `pane-close-check.mjs` (stdlib Node, service binary arg, temp workspace):
  split layouts, close active/other pane, collapse, focus/active tab fallback,
  last pane error no mutation, max, stale/read-only, restore-save/reload after
  close, canonical scene parity, token non-leak. Include socket test if
  practical; at minimum stdio/socket through binary.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; full 33-stage `make -C logic-go test` PASS. Report
branch/commits, commands/results, exact semantics/errors/terms, files changed,
limitations.

## Evidence (M7-T9)

- Branch `agent/trich-m7t9`; implementation commit `884999a2d` (this Evidence
  append is a follow-up commit). Worktree:
  `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t9`.
- Files changed: `logic-go/views.go` (pane tree helpers
  `closePane`/`maximizePane`, deterministic sibling focus, terminology
  comment), `logic-go/view_ops.go` (pane `close`/`max` target
  resolution, actions, structured errors), `logic-go/restore.go`
  (comment only, documenting validation of post-close binary split layouts and
  detached views), new `logic-go/pane-close-check.mjs`, and this
  card (Evidence only). No host-wayland/bin/test.sh/PROTOCOL/ledger/status/root
  docs/other cards touched.
- Terms (comments in `views.go`/`restore.go`): Electron Bred **frame** =
  vertical split / side-by-side column (vertical divider); **pane** = horizontal
  split / stacked row (horizontal divider). Wire layout schema is unchanged and
  compatible: leaves are `kind:"pane"`, splits are `kind:"split"` with
  `orientation:"vertical"` (side-by-side frames) or `"horizontal"` (stacked
  panes); `paneState` remains the service layout leaf.
- Exact `pane` semantics/errors:
  - `action:"close"`: target resolution checks `pane` first (must be string;
    unknown -> `pane_not_found`, non-string -> `invalid_request`), otherwise
    `view`/`session`/`path`/`dir` through the existing `resolveViewTarget` and
    targets the pane currently containing that surface (unknown view/session ->
    `view_not_found`/`session_not_found`; detached view not in any pane ->
    `pane_not_found`), otherwise the active pane. A layout with only one pane
    rejects with structured code `last_pane` (extra `pane` id), no mutation, no
    seq bump/publish. Stale `base_seq` returns `conflict`; read-only role returns
    `capability_denied`; both leave state/seq unchanged. On success: removes the
    target pane leaf and collapses its parent split to the sibling subtree
    (grandparent/root replaces the parent), seq++, snapshot published. Closed
    pane's pane-state/history disappears with the leaf; closed pane tabs are
    removed from layout. If the closed pane was active (or active pane/focus
    became invalid), active pane becomes the deterministic sibling-subtree pane:
    first pane in DFS layout order having tabs/active_tab (fallback first pane
    leaf), its active_tab is normalized inside its tabs (fallback first tab),
    focus becomes that active tab via `activateView(..., push=false)` (no
    history push); an empty neighbor sets focus `""` and leaves it empty. If a
    non-active pane closes, active pane/focus stay; a non-empty focus not in the
    active pane's tabs falls back deterministically to that active pane's active
    tab. Response: `ok:true`, `action:"close"`, `view`, `pane` (resulting
    active_pane), `focus`, `closed_pane`, `closed_panes:[id]`, `changed:true`.
  - `action:"max"`: same target resolution/error/no-mutation rules. Single-pane
    layout is an explicit no-op success: `ok:true`, `action:"max"`, `changed:false`,
    `pane` target, current `focus`, `closed_panes:[]`, no seq bump/publish/layout
    change. Multi-pane layout replaces the root with the target pane leaf (all
    other panes closed; `closed_panes` lists their ids in pre-mutation DFS layout
    order); target tabs/active_tab/history/scroll are preserved, active_pane is
    target. If target was active, focus is preserved when empty or when it is a
    valid tab of target, otherwise falls back to target active_tab/first tab; if
    target was not active, focus switches deterministically to target's
    active_tab (normalized/first tab) via `activateView(..., push=false)`;
    seq++, snapshot published, `changed:true`.
  - `split`/`focus` unchanged; unknown pane action message now lists
    `split, focus, close, max`.
  - View/tab cleanup is layout-only: `vm.views`/`byID`/`bySession`/`byBufferID`/
    `byDirPath` and `core.Buffers` are untouched, so editable buffers and disk
    files survive; detached editable views reopen via existing `focus` (and
    `open-file`) paths; detached Dir views remain valid and unwatched (existing
    `paneContaining` scope) and reopen via `open-dir`; detached External Code
    views keep session/external/domain/attention state and reopen via `focus`
    session. This matches existing tab-close/detach behavior.
  - Canonical v0 `.state`/`.frame` builders are untouched and C-baseline scenario
    parity holds. Error cases, non-active close, and single-pane max no-op leave
    canonical state/frame byte-identical; closing an active pane into a
    different editable neighbor updates the core current buffer like existing
    focus/tab-select (`activateView`), so canonical state keeps all buffers and
    the canonical frame reflects the newly focused buffer.
  - Restore: schema/validation unchanged; existing binary split layouts load, and
    post-close layouts (collapsed binary splits or single root pane) plus
    detached closed views listed in restore `views`/domain refs load and resave
    deterministically. A post-close restored layout keeps closed editable views/
    buffers and reopens them through `focus`.
- Verification in the worktree:
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> PASS.
  - `node --check logic-go/pane-close-check.mjs` -> PASS.
  - `node logic-go/pane-close-check.mjs logic-go/.build/trich-service`
    -> PASS all sections: close errors/targets/collapse/focus/last_pane/reopen,
    nested active collapse + single-pane max no-op, empty-neighbor active_tab/
    focus fallback + reopen, max named/active target preservation + deterministic
    closed order, Dir/Code external state preserved + reopen after close,
    read-only denial no mutation/seq, restore-save/reload of existing and
    post-close layouts + reopen, socket pane close/max/read-only/stale/event/
    token non-leak, canonical state/frame/trace parity on 4 existing fixtures.
  - Existing checks PASS individually:
    `restore-state-check.mjs`, `dir-sort-check.mjs`, `query-replace-check.mjs`.
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 33 existing stages (including canonical C/Go parity).
- Limitations: host `C-x 0`/`C-x 1`/orientation work belongs to M7-T10 (not
  edited here); `pane-close-check.mjs` is standalone and not wired into
  `test.sh`/PROTOCOL per file ownership (lead integrates); `last_pane` is an
  additive structured error code not yet listed in PROTOCOL's error-code line;
  single-pane `max` intentionally does not bump seq/publish; detached view
  targets on close/max reject `pane_not_found`; closed views remain in the
  service `views` list (detached) to preserve buffers/external session state
  until reopened.
