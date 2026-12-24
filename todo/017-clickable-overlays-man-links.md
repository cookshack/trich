# 017 — Clickable prompt overlays, pickers, and Man links

Status: done — merged on main as `a872da95c`.
Priority: p2
Area: host pointer / overlays / help views
Verified against: main `4d9639c12` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,test-headless.sh,test-keys.sh,README.md}`;
tests for special buffers/man if split out.
Conflicts: `wayland-host.c` pointer/prompt/special path; serialize with other
host-wayland cards, especially 013/014 and active UI work. Host-only expected;
no Go/service changes.

## Current state

`pointer_click` handles: yes/no confirm dialog buttons, execute overlay rows
(`host_execute_hit_at`/`host_execute_pointer_click`), scrollbars, modeline icon,
special pane focus/tab clicks, Buffers and Options row clicks, Dir cells, output
line cursor, and editable set-point. It does not handle the rendered prompt
overlays/pickers:
- `search-results` (`draw_search_overlay`; keyboard move/open via
  `host_search_move`/`host_search_open_selected`),
- `session-picker` (`draw_session_picker_overlay`;
  `host_session_picker_selection`/existing submit helper),
- `attention-overlay` (`draw_attention_overlay`;
  `host_attention_overlay_selection`/existing submit helper),
- `open-recent` (`draw_file_prompt_overlay`; `host_prompt_recent_selection`,
  `host_prompt_recent_select_move`/submit),
- `open-file`/`open-dir` suggestion lists (`draw_file_prompt_overlay`;
  `host_file_prompt_cycle`, `host_file_prompt_selected_index`/submit).

While any of these prompts is active, a click that misses the handled overlay
currently falls through into pane/editable/Dir handling below (potentially
sending set-point/dir requests under the overlay). Man links: `host_man_active`
branches return/consume clicks without hit-testing, even though
`ServiceManResult.links` has line/text/href/page/section and keyboard
`link-next`/`open-link` uses `host_man_open_link` with URL/scheme safety.
Buffers/Options/execute overlays are the existing pointer precedent; pointer
cursor hand feedback comes from `host_cursor_desired_kind`.

## Requirements

- Add pointer hit-testing/activation mirroring the rendered geometry (scale,
  margin, `line_h`, `content_top`, header row, scroll offsets, pane vs
  full-window overlay bounds) for each prompt overlay/picker:
  - `search-results`: click a result row selects and opens it through the
    existing `host_search_open_selected` path with `source=pointer` (or select
    then activate consistently with execute overlay; click header/blank/no
    match consumes safely). Preserve confinement/path validation and safe logs
    (escaped/bounded, no token/content leaks).
  - `session-picker`: click selects and switches via the existing submit/
    switch path with `source=pointer`; header/blank safe consume.
  - `attention-overlay`: click selects and triggers the existing attention
    focus/submit path with `source=pointer`; empty/stale safe no-op.
  - `open-recent`: click selects row and opens via existing submit path; no
    recents/no row safe consume.
  - `open-file`/`open-dir`: click suggestion row accepts/opens exactly through
    the existing validated completion/path-submit path (`selected_rel`, prompt
    text update/submit rules); do not bypass confinement, dot/backup filters,
    or UTF-8/display-cell mapping. Header/prompt row/empty list consumes safely.
  - While any handled prompt overlay is active, clicks inside/outside the
    overlay must be consumed by prompt handling and must never send underlying
    `set-point`/Dir/open-file/etc requests or dismiss the prompt accidentally.
    Preserve yes/no dialog, execute overlay, scrollbar, and special-pane
    precedence/behavior.
- Man page clicks:
  - Hit-test `Links[...]` footer tokens (using the rendered text/columns and
    scroll/truncation bounds, display-cell widths) and optionally inline link
    spans on rendered body lines using `ServiceManLink.line`/text/href; clicking
    a link selects that link index and opens it through `host_man_open_link`
    with `source=pointer`. Keep safe-link validation/scheme refusal identical to
    keyboard/script paths (unsafe links log refusal and do not open); section
    header/footer and non-link body clicks are safe consumes/no-ops.
  - Hand cursor (`host_cursor_desired_kind`) over clickable overlay rows and
    Man links; default/text cursor elsewhere; tab/scrollbar/pane behavior
    unchanged.
- Logs: additive `click`/selection/action logs with `source=pointer`, escaped
  and bounded; never log full search hit lines or prompt/history secrets beyond
  existing safe fields. Existing keyboard/script paths should share helpers
  where possible to avoid semantics drift.
- Tests:
  - Headless Weston/script coverage using existing fixtures/scripts and
    `click-at` (add a deterministic overlay geometry probe/helper if useful):
    search click opens selected match with `source=pointer` and no underlying
    request; session picker click switches session; attention overlay click
    focuses; open-recent click opens; open-file/open-dir suggestion click obeys
    validation; header/blank/out-of-bounds consume safely; scroll/selection
    PPM changes; Man footer/inline link safe open and unsafe refusal with
    `source=pointer`; hand cursor probe; existing execute/yes-no/Buffers/Options
    tests remain green.
  - Token non-leak/redaction checks green; no real-seat-only requirement beyond
    noting real pointer delivery remains owner verification.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh` and `test-keys.sh`).
- Report branch, commit hash, commands/results, log/PPM/cursor evidence, and
  any real-seat limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-017"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-017-overlay-click "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
