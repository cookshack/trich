# 026 — Assist sidebar shell and contextual summary (no verbose top-bar status)

Status: done — merged on main as `244e48a58`.
Priority: p1
Area: host UI / sidebar / status surfaces
Verified against: main `4c8be5f11` (2026-12-21)
Touches: `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh,test-keys.sh,test-editops.sh,test-saveas.sh,README.md}`;
`bin/trich` only if sidebar visibility/width is persisted through
the existing window-state bridge/profile option.
Conflicts: host `wayland-host.c` serialize with 013/014/017/018/022/023/024 and
any active lead UI work; sidebar pointer/click regions overlap 013/014/017;
divider drag/width overlaps 022; tests asserting `host_status` output overlap
019/023/024; `logic-go` changes only if needed and serialize with 011/012/025.
Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`. Keep one window/context and
canonical `.state`/`.frame`/`.trace` contracts unchanged.

## Current state

Native-next has **no Assist sidebar yet** (no `assist` command, sidebar pane,
or support column in `host-wayland/wayland-host.c`/`logic-go`).
Electron Bred has a right-side support frame per tab (`js/tab.mjs` creates
`frameRight` and `framesRight`; `js/frame.mjs` retracts/expands/drags frames,
persists `frameRight`; `js/bred.mjs` loads `ext/assist` after first paint and
runs `assist` when `frames.right == 1`). `ext/assist/assist.mjs` renders a
contextual sidebar for the main view in its tab:
- header mode name; editable grid `Lang`/`Offset`/`Token`;
- signature/def/callers when available; pages (form-feed delimited) for modes
  with `assist.pages`; branch and directory line; mode-specific extras
  (`ext/code/code.mjs`, `js/dir.mjs`, `js/man.mjs`, `js/wode-lang.mjs`);
- keys not handled by the sidebar forward to the main buffer; `assist`
  command toggles the right frame; current markers/scroll are preserved on
  refresh.

Native top bar: `e7c4e028f` already cleaned the noisy `status:` text:
`build_status()` returns early for non-editable service views when
`log_safe == 0`, hides `status:` strings for editable views in display mode,
and logs the detailed `status: ...` text only on the log-safe path
(`info host_status text=...`). A click on the top bar now opens the execute
command (`topbar_click action=execute`). `4c8be5f11` added the host Yell/say
message system (`host_echo_kind`/`host_echo_text`, `host_say`/`host_yell`,
`messages` special view); those status/echo overlays take precedence over
normal top-bar text and must stay intact. Existing tests still assert detailed
log-safe `host_status` strings for Dir/Code (for example
`test-headless.sh` `status(1, /\[dir\] path=.../)`,
`status(5, /status: Code: .../)`) — those detail strings are debug/log
telemetry, not UI text; do not put raw `key=value` debug strings back into the
top bar. What is missing is the Electron-style side surface that owns the
useful contextual summary.

Relevant native data already available to the host (no new service needed for
basic content): `ServiceViewEntry` has kind/surface/title/editable/buffer
name/point/line/col/listing fields (`listing_path`, `listing_entries`,
`listing_cursor`, `listing_sort`, `listing_filter`, flags, marks, revision),
output fields (`output_kind`, command/cwd/status/exit/running/truncated/bytes/
limit/timeout/diagnostics), external fields (session id, lane, status, prompt,
permission/question/attention), and `ServiceView` has domain sessions/files/
attention; host special state has Man result sections/links; editable buffer
text is available for pages/branch/dir summaries. Host specials (Options/Man/
Describe/Buffers) are pane-local host UI; there is no right sidebar column in
the host layout or service pane tree.

## Requirements

- Sidebar shell (`host-wayland`):
  - Add an Assist sidebar surface beside the active/focused pane's view, styled
    like the Electron right frame: right-hand column (initial width around 25%
    of content width, clamped to a usable minimum and hidden/overlaid safely on
    very narrow windows), vertical separator, full content height below the
    existing top status/prompt bar; do not overlap window controls, prompts,
    overlays, or scrollbars. Reuse the existing layout/render/scale/font math
    and resize/reflow path. If card 022 (resizable splits) lands, share its
    divider geometry/drag helpers instead of inventing a conflicting drag
    path; if not landed, fixed width is acceptable for this card.
  - Add command `assist` to the host command registry (Electron command name;
    no default key unless one already exists in Electron) and script/profile/
    A-x/command-run support (`assist`, `assist on`, `assist off`,
    `assist toggle`, `assist status` are reasonable hooks). Toggle shows/hides
    the sidebar. Script hooks must make headless tests deterministic. Optional
    if small: clickable status/top-bar affordance or panel icon matching
    Electron's Assist button; coordinate pointer cards 013/017 and do not
    disturb topbar click-to-execute (`e7c4e028f`).
  - Persist sidebar visibility/width safely across launches through the
    existing profile/window-state bridge (Electron persists `frameRight`),
    with additive/backward-compatible keys and corrupt/unsafe fallback; old
    window-state files load without it. Do not persist UI-only state in
    canonical `.state`/`.frame`/`.trace`. Do not create a second window or
    service/context.
  - Sidebar follows the active/focused pane view (if focus switches panes/tabs,
    it updates with a coalesced refresh; avoid per-frame work, request storms,
    or synchronous subprocesses/git on the redraw path). Keep a bounded
    rendered text/section model so content fits with safe truncation and can
    scroll when taller than the pane; redraw on state/view/theme/scale changes.
    Theme colors use the existing palette/theme (light/dark).
  - Keep top bar clean per `e7c4e028f`: do not reintroduce verbose `status:`
    telemetry into the rendered top bar. Preserve Yell/say status echoes from
    `4c8be5f11` (`host_echo_kind`/`host_echo_text`, hot/quiet red yell styling,
    clearing semantics, precedence over normal status), `messages` special
    view, topbar click-to-execute, prompt/echo/shrug/describe-key/pending-prefix
    behavior, and existing `[+]` modified behavior intact.
    Add a bounded escaped `info host_assist ...` log (surface/pane/view/mode,
    visible sections/rows, visible=0/1, width/geometry, safe bounded text) for
    deterministic tests/debug without exposing contents/secrets/tokens.
- Contextual summary content (basic, readable UI — not raw debug fields):
  - Render a compact header with mode/kind name and view title/buffer name
    (modified state), using human-readable lines rather than `key=value`
    telemetry. Include a clear "no view"/empty state.
  - Dir/listing view: path, readable file/directory counts (derive from
    listing entries/rows; if counts are not already present add additive
    snapshot/list fields or compute bounded in host), sort mode, active filter,
    hidden/backups state, mark count/names (bounded). Do not display raw
    revision/invalidation/cursor/pane/attention internals in the visible
    sidebar; keep those in existing logs (`service_listing`/`host_status`).
  - Code/external view: session title or active session id (human readable),
    lane/agent if present, status (busy/idle/done/error), session count,
    pending permission/question/attention summary with existing actions/keys;
    do not expose raw internal row/action/revision chatter. Coordinate with
    card 016 if it adds agent/model fields; 025 must not require 016 to land.
  - Output view: command (bounded/escaped), cwd if safe, status, exit code when
    present, byte/limit summary, running/restored/truncated state, diagnostic
    count/index, error text bounded.
  - Editable view: mode/language or file kind, file name/path (and dir line),
    modified state; cursor line/col may stay in the top modeline/status or
    sidebar header without verbose telemetry. Pages/def/callers/extras are
    card 026.
  - Man/special view: page/section/line summary and visible section count when
    available from host Man state; no raw registry internals.
  - Content is derived from current host/service state and refreshes on
    relevant events/snapshots; no extra service calls during idle redraw.
- Tests / docs:
  - Add host `test-headless.sh` (and extend `test-keys.sh` where key/command
    metadata is checked): `assist` command exists with correct metadata/A-x/
    profile/script behavior; toggle on/off changes rendered layout/PPM (right
    column appears/disappears and main pane width changes back), geometry
    clamped on narrow/small windows, top bar remains clean on Dir/Code/Output
    and still shows prompt/echo/shrug/describe; sidebar shows readable summary
    for Dir/Code/output/editable/Man and updates when sort/filter/marks/session/
    status/buffer switch change; `host_assist` log escaped/bounded and token/
    secrets non-leak; light/dark theme and scale rendering; click-to-execute
    on top bar still works and click regions in sidebar do not steal editor
    clicks; window-state persistence/old-state fallback if implemented.
  - Update existing detailed `host_status` assertions if any display/log split
    changes; preserve log-safe compatibility where practical, and keep the
    Yell/say/messages/topbar click tests green. Report PPM/log evidence and
    update `host-wayland/README.md` (and `bin/README.md` if launcher/profile
    keys change).
  - Keep existing headless host tests green; no binary artifact committed.

## Acceptance

- `make -C host-wayland check` passes once (focused affected feature script(s)/section run twice for new/flaky assertions; see README host test pattern), including
  `test-headless.sh`, `test-keys.sh`, `test-editops.sh`, `test-saveas.sh`).
- If `logic-go`/protocol changed, `cd logic-go && GOTOOLCHAIN=local
  GOPROXY=off CGO_ENABLED=0 go test ./...` passes; otherwise state host-only.
- Report branch, commit hash, commands/results, PPM/log evidence, and any
  layout/focus limitation.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-026"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-026-assist-sidebar "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
