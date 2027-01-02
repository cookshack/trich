# Decisions

Short architecture decision records and open questions. Durable decisions and
owner directions only; per-change design notes are in `docs/history/decisions-notes.md`
and `LEDGER.md` evidence / commit messages. New interface-contract changes need an
entry here before implementation lands.

## Accepted

### D1 — Drop human readability/debuggability as a requirement

The owner drives direction and every implementation change is agent-driven.
Optimize instead for agent observability: structured errors, deterministic
replay, state snapshots, traces, headless tests, and short evidence digests.

### D2 — Do not start with Rust or a heavy crate/LLVM graph

Startup is dominated by window creation, fonts/shaping, and first frame, not the
language. A fresh Rust build with big GUI/text crates gives no startup win and
the worst iteration/host-load profile. Logic language is chosen later by
bake-off (D4).

### D3 — No custom VM, stack machine, or binary authoring source as the core

It adds no startup benefit over a native binary, has no agent prior, and costs a
compiler/VM/debugger before any editor usefulness. If an inspectable machine
layer is ever justified, use an existing bytecode/runtime or keep it as a small
optional rules layer over text truth.

### D4 — Tiny native host + swappable logic layer

Host owns window/input, fontconfig + freetype + harfbuzz, software surface, hot
rendering, and a narrow capability ABI. Logic layer default candidates: Go with
a thin cgo host, or TypeScript/JS on embedded QuickJS. M2 bake-off decides based
on measured agent loop, oracle pass rate, runtime, and trace quality.

### D5 — Per-instance isolation, no shared editor daemon

Each context gets an independent process with its own env/cwd/secrets, buffers,
LSP/opencode servers, containers, display connection, socket, logs, and restore
file. Shared state would couple restarts and leak across paid/fun/trich work.

### D6 — Agents are Docker-contained; expose per-instance protocol only

Agents in Code bufs are external containers. They may reach only their own
instance via a capability-scoped bind-mounted Unix socket or loopback bridge
with a per-instance token. Credentials/secrets never enter snapshots, traces,
frames, or restore files.

### D7 — Agent-native text contracts, not a new language

Source of truth stays text and validated:

- scenario/event scripts,
- canonical state snapshots,
- text frame grid describing layout/widgets/hit regions,
- traces and replay logs,
- declarative tables for commands/keymaps/modes/options/syntax,
- feature ledger.

UI/renderer, tests, and agents consume the same frame/state data.

### D8 — Warm starts via a per-version read-only template

Preload libs, font stack/database, glyph atlas, immutable tables, optionally
parsed logic bytecode; never display connections, threads, network, containers,
or secrets. Preferred: single-threaded C/Zig zygote fork with COW (host+QuickJS
fits this). Go hosts cannot fork safely; use shared mmap glyph/font cache and/or
a bounded standby-worker pool. Template keyed by binary version; dev launches
bypass stale templates; cold fallback always works.

### D9 — Three separate startup metrics

Cold exec, warm template start, and session restore/reattach are measured and
budgeted separately. Warm wins must not hide cold regressions.

### D10 — Evidence-based definition of done

No feature is done without an acceptance scenario + oracle expectation (where
applicable), deterministic trace, metric check, and demo/command. Avoid broad
scaffolds before a vertical slice is dogfoodable.

### D11 — Lead watch uses the local opencode DB, read-only

`trich-dev watch` may read `session_v2` / `session_part` from the local opencode
SQLite DB (`node:sqlite`, read-only) to summarize active agent sessions for the
lead. Reasoning snippets are steering hypotheses, not evidence; summarize them
into `STATUS.md`/`LEDGER.md`, never copy raw reasoning into permanent docs or
fixtures. Session ids/parents/titles and matched ledger task rows are included;
credentials/secrets are never queried into output.

### D12 — Performance budgets (Q1, approved 2026-12-19)

Initial gates from `bench/PROPOSED-BUDGETS.md`: M1 cold native first present
≤ 50 ms median / ≤ 80 ms max; incremental host rebuild ≤ 2.0 s wall / ≤ 4.0 s
CPU; scenario test ≤ 1.0 s wall / ≤ 2.0 s CPU; 3-job host load ≤ 60% busy on
8 CPUs / ≤ 512 MiB aggregate RSS / interactive cold ≤ 2× idle; M3 warm
≤ 15 ms median / ≤ 25 ms max; restore ≤ 100 ms first usable frame, full agent
reattach ≤ 2.0 s without blocking frame. Cold, warm, and restore are always
reported separately (D9). Re-baseline M1 cold/warm/restore on the real display
host once M1 runs and adjust/tighten then.

### D13 — Host stack: C + direct Wayland + system fonts (Q3, approved 2026-12-19)

Owner confirmed daily laptops are Ubuntu 26.04 GNOME Wayland (no Xorg session,
XWayland default; h is mixed-DPI 1x/2x; no IME/CJK; frameless window; clipboard
+ primary selection used). Decision: **C host with direct Wayland**
(`wayland-client` + generated `xdg-shell`, `wl_shm`, `wl_seat`/xkbcommon
keymap/compose, `wl_data_device` clipboard/primary, `wl_output` scaling,
`wl_touch`) and own frameless chrome; **system fontconfig + FreeType +
HarfBuzz**. SDL3 is dropped unless the Wayland spike hits a wall; the M0-T3
direct-X11 spike stays as a debug/auxiliary fallback, not the target.

M1 host spike must verify on h: cold/warm first frame vs budgets, mixed-DPI on
eDP-1+HDMI, frameless move/resize/max/min/close with pointer serials,
key/compose input, PRIMARY/CLIPBOARD focus behaviour; touch on g. Dev
container needs `libharfbuzz-dev`, `wayland-protocols`, `weston` (and headless
Weston path for tests); infra action.

### D14 — Q7 oracle workaround removed (approved 2026-12-19)

Upstream `b8e33d532` fixed Trich's lazy-language `makeLang` loop for plain text
and failed loads. The oracle wrapper's `Text` language seed was removed;
`node oracle/run.mjs --repeat 2 --timeout 6000` passes 3/3
deterministically on current main, with no Trich JS changes.

### D15 — M4 editor substrate: single-file edit + search + save (Q6, approved 2026-12-19; M4 dogfood gate revised by D18)

The existing single-file edit/search/save slice (launch on a file, move/select/
edit, undo/redo, incremental search `C-s`, open/save `C-x C-f`/`C-x C-s`,
echo/status feedback, quit on a real scratch file) is retained as the **editor
substrate and oracle/contract regression suite**, not as a separate dogfood
gate. The one M4 dogfood gate is now the combined agent+edit workflow in D18;
Dir buffer + file navigation remains on the M4/M5 path.

### D16 — Q2 logic-layer bake-off winner: Go (2026-12-19)

M2-T0 added the shared line-delimited JSON stdio protocol and canonical
state/frame emitters; M2-T1 built the bake-off harness (`m2/bakeoff.mjs`) and
recorded the existing C slice as the baseline; M2-T2/M2-T3 implemented Go
(`logic-go/`) and TS/JS on QuickJS (`logic-ts/`) behind the same protocol and
scenario/contract interface. All three pass every harness correctness check
(scenarios `open-edit-save`, `search-forward`, `events-all`: byte-identical
state/frame/trace/workspace + contracts; both protocol sessions PASS; oracle
flows/failure/transcript parity verified for Go/TS).

Evidence (`m2/results/{c-baseline,go,ts}.json`, 8-CPU container, medians):
- C baseline: clean+build 1.35 s; scenario 5.9–8.1 ms; protocol session
  4.1–6.9 ms; RSS ~1.4 MiB.
- Go: clean+build 0.47 s warm Go cache (6.75 s / 21.4 s CPU with empty
  GOCACHE); scenario 5.9–12.4 ms; protocol session 6.6–12.1 ms; RSS ~1.5–2.9
  MiB; compile catches drift; single binary, no runtime dependency.
- TS/QuickJS: no compile step but needs a QuickJS runtime; scenario ~26 ms;
  protocol session 43–69 ms (first response 13–30 ms, mean RTT 5–16 ms); RSS
  ~3.1 MiB — ~4–10× slower on small operations from interpreter startup/run.

**Decision:** Go is the swappable logic layer for M3/M4. The existing C slice
is **retained** as the baseline/reference backend (and remains what the host
links today until the host ABI/protocol switch); it is not discarded.
TS/QuickJS is rejected as the primary logic layer. Follow-ups: host ↔ Go
protocol/ABI wiring, warm/restore behavior with Go, and baking the Go
toolchain into the dev image.

### D17 — Per-context service boundary + forward-compatible protocol envelope (2026-12-19)

The Go logic layer is a **per-context, headless-capable service** that owns
buffers, undo, prompt and event state. The Wayland host is a client: it renders
state and sends semantic input/events; it does not own context state. Closing
or restarting a window must not kill the context, agents can connect while no
window exists, and warm/restore belongs to the context rather than the window
process (D5/D6/D8). The M2-T0 line-delimited JSON protocol becomes this service
boundary; stdio is the first transport and M3-T3 exposes the same full protocol
over a per-context Unix socket (runtime dir mounted into that instance's
container, per-instance capability token, roles read-only/edit/command,
default-deny shell/LSP/clipboard, workspace path confinement, no shared
daemon).

Before clients embed assumptions, the protocol reserves a tiny
forward-compatible envelope (M3-T1):
- `hello` protocol/version + capabilities negotiation (legacy M2-T0 `op`
  requests accepted as a v0 compatibility mode or updated consistently — no
  silent drift); request `id` echoed on responses/errors; unambiguous typed
  framing when subscription events interleave with replies.
- Per-context monotonic `seq` (mutation revision) on state/view snapshots and
  events; mutations increment it deterministically.
- Optional `source`/`actor` (`key`, `window`, `agent:<session>`, `test`) as
  untrusted, sanitized audit metadata — never used for authorization and never
  placed in canonical `.state`/`.frame`/`.trace` unless contracts are
  deliberately versioned; audit log/stream kept separate.
- `subscribe` with `since_seq`: coalesced latest state/view updates; bounded
  per-subscriber queues and drop-old/coalesce/disconnect policy so a slow
  subscriber never blocks the editor.
- Edit preconditions: mutating ops accept `base_seq`, checked/applied atomically
  in the serialized event loop; stale `base_seq` returns a structured conflict
  with current seq/state and changes nothing. Reserve proposal path/role for
  review-before-apply without implementing it yet.
- Structured `view` snapshot/update payload (visible buffer rows/text, point,
  prompt, echo, modified, scroll/viewport/cursor) for the host renderer,
  alongside canonical `.state`/`.frame` text produced by the same service; one
  source of truth. Reserve window ops/fields for resize, set-point, scroll,
  attach/detach and context lifecycle/quit.
- Canonical v0 `.state`/`.frame`/`.trace` contracts stay stable; origin/seq/
  actor are protocol/audit metadata.

Minimal context lifecycle: context service outlives windows; explicit
start/attach/detach/quit; host is one client. Respect D12/D8 startup budgets
and the fact Go cannot fork safely (standby workers/shared caches later, M3-T4);
do not bake a cold synchronous logic spawn into every window attach.

Before M4, one real agent consumer (a tiny CLI or opencode/MCP tool) must edit
a headless context over the protocol — `protocol-client.mjs` is a test, not
usability proof. Start over stdio now (M3-T2); the socket (M3-T3) swaps
transport later. M3 minimal ordering: M3-T1 service/envelope → M3-T2 agent CLI
→ M3-T3 socket/roles/host client wiring → M3-T4 warm standby → M3-T5
restore/reattach.

### D18 — Primary product surface is the agent context cockpit (owner clarification, 2026-12-19)

The owner spends most of their time in **Code buffers interacting with agents**,
not editing plain text. Text editing still matters, but the agent workspace is
the primary surface. They will use **one program/context/window**: a separate
companion editor or separate agent cockpit is rejected as too little
integration and too much mental overhead. Editing must be one easy step from
the agent interface.

Architecture consequences:
- Native Trich is an **agent context cockpit with the editor embedded**, not an
  editor with a bolted-on agent panel. Code buffers, agent sessions/subagents,
  tool output, prompts/permissions, and editable file buffers all belong to the
  **same per-context service, protocol/view payload, window, pane/tab layout,
  focus/keymap/command model**. Keep one context service, one window model, one
  protocol; parallel workers operate on disjoint surfaces under the same service
  contract.
- A **Code buffer is a live external-stream view** over an opencode session
  (and subagent views over their sessions), not an undoable text buffer. The
  context/service/view model must represent both editable buffers and
  external-stream views from the start rather than bolting Code UI on later.
  Editable buffers keep undo/redo/save and canonical text contracts; external
  views carry live streamed content, session/subagent identity, prompt/
  permission state, and are not editable via text-mutation ops.
- From a Code buffer or diff, opening a file at a line, editing/searching/
  saving in the same window (same pane or split), and returning to the Code
  buffer must be direct. Restore/reattach covers Code sessions/containers and
  editor buffers/layout together.

Revised M4 (replaces the single-file-only dogfood gate in D15):
- The **one M4 dogfood gate** is a combined workflow in a single native
  context without Electron: open a Code buffer/session plus subagent views,
  steer/interrupt/answer a prompt, jump to a file/diff, edit/search/save,
  return to Code, then close/restart the window while agent containers stay
  alive and reopen/reattach both the Code session and file buffers/layout.
  No two dogfood slices and no two apps. The D15 single-file slice remains the
  editor substrate and Electron-oracle/contract regression suite.
- M3-T5 restore/reattach includes **Code session/container reattach plus
  editor buffers/layout**, not just text state. Restore files carry session/
  container references, pane/tab/focus layout and editable-buffer state, never
  secrets/tokens.
- Usability metrics are reported alongside cold first-frame timing: **time to
  usable agent context** (Code session visible/attached and able to steer) and
  **time to open/edit a file from it** (per D9/D12, cold/warm/restore kept
  separate).
- Oracle/evidence split: **Electron Bred** is the strict behavior/UX oracle for
  **text editing, keymaps, commands and modes** (fixtures/scenarios/contracts).
  For **Code buffers**, **opencode API/DB/events are the behavioral source of
  truth**; Electron `ext/code` and `test/code-events.mjs`/`test/fake-oc.mjs` are
  references for event translation and useful UX, **not a parity/UI contract** —
  native Code UX is free to improve (keep event/state semantics where they
  matter; do not make porting Electron's Code layout a requirement). For
  **Dir**, **filesystem/worktree behavior is truth** and Electron Dir is a UX
  reference, **not bug-for-bug parity**. Add a combined agent+edit scenario
  when feasible (M4-T1 deliverable).
- Parallel agents proceed on reversible internal defaults without waiting on
  the owner for approval; accepted decisions record the shared service contract
  so disjoint surfaces can advance in parallel.

### D19 — Generic surface/domain model + surface authority/oracle boundaries; Dir in M3-T6/M4 (owner/planner clarification, 2026-12-19)

The M3-T1/M3-T3 protocol/view/layout model is text-slice-shaped (one
workspace-relative editable buffer, point/echo/prompt, single view, working-
directory scope) and must not harden into the final app model. The
service/socket/protocol foundation stays; the view/domain model gets one
deliberate generic pass in M3-T6 before host renderer/layout assumptions set.
Do not stretch canonical editor `.state`/`.frame`/`.trace` into a universal
app-state format: keep those as the **editable editor contract** (Electron
editor oracle/tests apply there), and use versioned structured view/layout
schemas and events for Code/Dir/other external views.

Distinct surface kinds in the shared model:
- **Editable document/buffer** — text, undo/save, point/mark, modes; canonical
  v0 `.state`/`.frame`/`.trace` contracts and Electron editor oracle/tests.
- **External/structured view** — Code stream, subagent/tool output, prompt/
  permission, diff, search results; identity, items/rows/cells, selection/
  cursor, actions/hit regions, live updates; not undoable text.
- **Structured listing view (Dir is the stressing case)** — rows/columns/cells,
  cursor/selection, sort/filter, marks/status, actions (open file same pane/
  split, open dir, navigate up/back, file ops), filesystem/worktree path
  context and live invalidation.
- **Layout/workspace** — frames/areas/panes/tabs, focus, view stacks/history,
  split; views reference documents or external sessions.
- **Context/domain objects** — context, opencode session, agent/subagent,
  container/workspace, worktree, file/path, permission/attention state.

Oracle split: Electron Bred is the strict behavior/UX oracle for **text editing,
keymaps, commands and modes** only. For **Code buffers**, opencode API/DB/events
are the behavioral source of truth; Electron `ext/code` and
`test/code-events.mjs`/`test/fake-oc.mjs` are references for event translation
and useful UX, **not a parity/UI contract** — native Code UX should be free to
improve, keeping event/state semantics where they matter and not treating
Electron's Code layout as a requirement. For **Dir**, filesystem/worktree
behavior is truth and Electron Dir is a UX reference, **not bug-for-bug
parity**. Electron Bred is not the native object-model blueprint. Dir shares
rows/cells/hit-region/action machinery with agent panels/tool blocks/diffs.

M3-T6 includes Dir in the model and a minimal Dir acceptance scenario: list a
workspace/worktree, move/select, open a file in same pane or split, navigate
back/up, reflect file changes; sorting/file ops/git status may follow later.
M4-T1 combined dogfood gate includes minimal **Code → file/diff →
edit/search/save → return** and **Dir → open → edit**; Dir is not deferred to
M5. No large planning detour — a short surface-inventory/domain-model pass
before M4 is enough.

### D20 — M5 surface-expansion defaults (2026-12-20)

Reversible defaults accepted while expanding surfaces from M4 dogfood gaps; one
service, one window model, one protocol, canonical v0 contracts/oracle fixtures
unchanged (D19 authority split unchanged).

- **Live Dir watcher (M5-T1):** service-side polling in the serialized loop (one
  ticker goroutine only signals; no external watcher dep), default 300 ms,
  `--dir-watch-interval MS` (`0` disables; v0/pool reject; warm uses default).
  Scans open Dir views' subtree signature (names/kinds/sizes/modes/mtimes/
  symlink targets, no symlink following); one coalesced update per changed tick
  (`seq++` once, audit `source:"dir-watch"`, `actor:"watcher"`), preserves
  sort/filter/marks/selection by path (clamped), bumps revision and sets
  `invalidation.mode:"watch"` (explicit refresh/reveal stay `"refresh"`).
  Capability `dir-watch`; lifecycle `dir_watch:{enabled,interval_ms,watched}`.
- **Dir ops/navigation (M5-T1):** edit-role `dir` actions create/mkdir/rename/
  delete/copy/mark/clear-marks/reveal with `base_seq`, no mutation/seq on error,
  workspace confinement incl symlink/parent realpath and root/`.`/`..`/NUL
  rejection, structured `invalid_path`/`already_exists`/`not_found`/
  `not_empty`. `reveal` paths are workspace-relative; file reveals parent+entry,
  dir reveals the dir (parent row selected) and pushes history.
- **Code attention/diff (M5-T2):** deterministic `domain.attention` order across
  external views (permissions → questions → tool-error parts → reattach error)
  with additive `title`/`row_id`. `attention` op (edit role; `next`/`prev`/
  `focus` mutate focus/seq/publish; `list` non-mutating; `no_attention`/
  `attention_not_found`). Envelope request `id` shares the JSON key with a
  target `id`; use `attention_id` for exact attention-id selection (`id` only
  matches when it matches an entry, else falls through to `kind`/index).
  Unified-diff `@@` hunks yield per-line new-file `line` + per-diff-row
  `open-file` actions; tool parts carry `additions`/`deletions`/`hunks`; surface
  `open-file` prefers the last non-error path-bearing tool part. `open-file
  create:true` creates a missing workspace file (`O_EXCL` 0644, parent must
  exist and resolve inside work root, `created` flag, no write on conflict/
  invalid).
- **Host cockpit (M5-T3, pure service client):** transient prompt is window UI
  only, never context state; native service-mode keymap (`C-x g/h` attention,
  `C-x d` reveal Dir, `C-x 2/3/o/b/[/]/p/v/i`, `C-x C-f` host prompt when not
  editable while editable keeps core apply path, Dir `j/k/Enter/Backspace/r/
  Space/u/c/m/R/C/x`, Code `j/k/Enter/y/a/n/Esc`); script commands `attention`,
  Dir ops/marks/reveal, `open-file-new`, `code-answer`, `code-cancel-question`;
  additive logs preserve M4 lines; pointer Dir row select.
- **Gate/blocker (M5-T4/T5):** `logic-go/test.sh` 16 stages (adds `dir-check.mjs`,
  `code-ux-check.mjs`), host `test-headless.sh` M5 sections, `m5/`
  fixture/perf/check/workflow/preflight/blockers. M5-T5 (real Docker/Podman
  container orchestration + provider-backed live tool/diff) is blocked in this
  container (no runtime/socket; no provider creds for isolated `opencode
  serve`); local real opencode v2.4.4 serve + fixture/mock cover adapter
  semantics with host checklist in `m5/blockers.md`.

### D21 — Windowed view protocol v2 (approved 2026-12-20)

Ratify the additive negotiated windowed protocol implemented in M7-T16:
`hello` opts into `view-window-v1` / `view-only-events` / `view-range` and
`view_schema:2`; active pane tabs carry bounded viewport windows
(viewport + 4 overscan, caps 256 lines / 4 KiB line / 256 KiB snapshot) and
inactive tabs carry metadata only; view-only subscribers omit eager canonical
`state`/`frame`; explicit canonical `state`/`frame`/`.trace` remain
byte-identical; legacy v1 stays the default for existing clients. Host
consumption (M7-T22) is opt-in and falls back to legacy v1 when negotiation
fails. Measured 1 MiB open: ~9.7 KiB / 1–3 ms vs 3.5 MiB / 85 ms legacy;
10 MiB stress ~9.5 KiB.

### D22 — Tree-sitter vendoring, build budget, and syntax priority/colors (approved 2026-12-20)

- **Vendor:** approve the pinned MIT tree-sitter runtime v0.27.3 plus Go
  v0.25.0, JSON v0.24.8, and C v0.24.2 grammars (6.97 MB, 110 files,
  `NOTICE.md` + `SHA256SUMS`, offline-buildable). Initial grammar set is
  Go/JSON/C; add JS/Python later only after measuring parser size/build cost;
  TS/Bash/Markdown deferred. M7-T18 must use lazy/worker parsing with windowed
  range, timeouts/cancellation, caps, and lexical/plain fallback; never parse a
  large file synchronously for first frame (10 MB full parse ~1.75–2.25 s /
  ~442 MB RSS).
- **Build budget:** allow a separate cached parser library whose clean/first
  build may exceed the 2 s host budget (measured ~6.1 s clean `-O2`);
  incremental host builds remain ≤2 s wall / ≤4 s CPU, and D12
  startup/warm/restore budgets are unchanged.
- **Colors/priority:** use the M7-T25 Solarized 14-class token palette
  (dark/light contrast ≥3.5:1, pairwise distance ≥20, comment italic); keep the
  existing theme-mapped classic green/red diff treatment; confirm host pixels
  in the M7-T18 acceptance gate.

### D23 — Large-file policy (approved 2026-12-20)

Open/save remains uncapped. Restore is capped at 16 MiB, enforced symmetrically
on load and `restore-save`, so larger files can be opened/edited through
windowed view but are not restored automatically. Undo/redo keeps a 16 MiB
per-buffer byte budget in addition to depth 256, dropping oldest snapshots
(newest always kept).

### D24 — Owner dogfood feedback wave (2026-12-22)

Owner feedback from live trich use, recorded as direction; direct fixes
and the owner-feedback wave implemented it. Keep one window/context, one
protocol, and canonical contracts unchanged:
- Tabs belong to the **window/area** like Electron Bred, not to individual
  panes; there is one tab bar per area at the top of the content, hidden when
  there are 0 tabs. Each tab owns its split layout; `C-o`/split duplicates the
  current buffer/view into the new pane without changing the source pane/tab.
  Card 034.
- New Dir buffers select the first entity (not synthetic parent row) on
  creation. Nested/inline prompts (goto-line band, y/n confirmation) render
  only in the pane, not duplicated in the top bar. Visible prompt labels are
  human-readable (no `Host prompt [kind]` debug prefix; logs keep kind).
  Goto-line centers the target with context like Trich `reveal=2`. Fixed
  directly.
- About (`C-h a`) paths are clickable links; show PID and Trich version (derive
  from the Trich package version, increment periodically). Card 035.
- While a key sequence prefix is being typed, show it in the top bar and clear
  it as soon as the sequence resolves. Card 036.
- Dir `/` and safe absolute directory browsing must work (not blank); keep
  workspace file mutations confined. Card 037.
- Man pages render with Trich-style theme colors/emphasis spans, not a uniformly
  bold page (Trich removed bold in favor of color emphasis). Card 038.
- Y/n confirmations include Trich's Cancel choice (`c`, pointer, arrow/Tab
  cycle) alongside Yes/No, with Cancel aborting without choice. Direct fix.
- Top-bar echo messages are shown bare (no `echo: ` prefix); a successful
  dabbrev completion clears any previous echo so stale messages do not linger.
  Direct fix.
- The Assist titlebar icon sits next to restart and toggles the sidebar; a
  Trich-style spacer aligns the Assist/restart group with the main pane's right
  edge (left side of the Assist sidebar) when the sidebar is open. Direct fix.
- VC/Git integration is missing (`C-x v =` diff/status/log and related
  commands/worktree state). Card 039.
- Assist sidebar lacks VC branch/hash context and the bottom `Dir` line is
  reportedly missing in live use; audit/fix across modes and add branch state
  via the VC snapshot. Card 040.

### D25 — Trich-style per-buffer Code containers are the default Code path (owner direction, 2026-12-22)

Code buffers run one opencode container per Code buffer (M8-T1/T9/T10/T12,
`66abec418`): the workspace is mounted rw plus only the selected candidate
dirs (builtins + `code.mounts.extra`, each with `ro`/`value` metadata), with a
private data dir and read-only auth/config/agents; containers outlive the host
window and restore resumes/reattaches by container/mount refs. This follows
D5/D6 (per-instance isolation; agents are Docker-contained and reach only
their own instance).

The older static `--opencode-url`/fixture adapter remains an explicit
manual/test fallback, not the daily Code path. Backend/tooling landed in M8;
the default path (merged `f43c8e240`) wires the launcher/service supervisor
discovery, carries Trich starting-mount defaults through `code-mounts`, and
adds the host `code-new` mount checklist so the container path is what plain
`./bin/trich` uses.

### D26 — Built-in `top` process monitor contract (approved 2026-12-22)

`top` is a normal command in every trich context/profile that opens or focuses
a singleton read-only `processes` surface (normal tab, optional split); a
durable monitor is simply a normal profile with `top` open, its per-context
service owning the sampler (D17), with no monitor mode/daemon or shared
cross-trich source. v1 reads host `/proc` only (`--proc-root` default `/proc`,
`--proc-tick-ms` default 1000); no process actions before an explicit owner
decision for todo 063. Sampling runs off the serialized loop only while a
processes view exists, never advances context `seq` or editor `base_seq`, and
uses per-view revisions/additive coalesced `processes-update` events.
Host-wide process data is host-window-only by default (server-enforced
`processes` capability; distinct host token on socket, explicit
`--processes-access=socket` opt-in, `off` to disable; read-only denied;
per-connection redaction). Never read `/proc/<pid>/environ`; cmdline is off by
default with a redaction/truncation rule if later enabled; no process rows,
command lines, or tokens in restore, canonical snapshots/traces, logs, or
bench artifacts. Fixtures and deterministic manual ticks are normative per
`logic-go/PROCESSES.md` (todo 058).

### D27 — Layered symbol navigation contract and multi-root workspace (approved 2026-12-22)

Adopt `logic-go/SYMBOLS.md` (todo 065) as the normative symbol
navigation contract, using the owner-approved hybrid D with pragmatic staging:

- One provider-neutral layered resolver: LSP > live syntactic index >
  TAGS/tags import > bounded textual/heuristic fallback. Candidates are
  ranked/deduped deterministically with provider provenance/confidence;
  ambiguous results are returned ranked instead of silently opening the first
  match. Existing `goto-definition` stays backward compatible for unambiguous
  single-target callers/scripts and maps to `definition` + open.
- Add edit-role query ops `symbol-at-point`, `definition`, `references`,
  `workspace-symbol`, and `symbol-cancel`: async off the serialized loop,
  revision/cancel aware, no `seq` bump or events for pure queries; opening via
  `definition`/`goto-definition` bumps `seq` once. Host picker: `A-g d`
  unchanged, `workspace symbols` (`A-g s`), `find references` (`A-g r`).
- Reuse profile `roots` as multi-root workspace roots for indexing, tag
  loading, imports/includes, confinement, buffers, save/restore, and logs.
  Paths stay safe work-root-relative (`../gvm-libs/...`) with no
  absolute-path leaks; duplicate names across roots remain distinct candidates
  and rank by imports/includes, scope, same/origin root, definition-vs-
  declaration, and proximity. Ship the gvmd+gvm-libs duplicate-symbol/import
  fixture and bidirectional jump scenario.
- v1 live index is a pure-Go stdlib scanner/indexer (`CGO_ENABLED=0`
  unchanged) prioritizing C (gvmd/gvm-libs), then Go, JS/TS best-effort, and
  Python; tags/fallback cover remaining languages. Changing `CGO_ENABLED`,
  linking C syntax code into logic-go, or adding a helper process reusing
  `syntax/` requires explicit lead/owner approval; any `syntax/` additions
  stay additive and preserve D22 acceptance/SHA/build gates.
- LSP is an opt-in host-window-authorized provider only: configured/
  allowlisted servers, no implicit PATH discovery, default-deny for
  agent/container clients (base symbol queries still work via lower tiers),
  bounded env/cwd/active-root confinement, lazy spawn, timeout/crash fallback,
  process-group cleanup, no secrets/query/absolute-path logs; existing
  default-deny `inject lsp` capability remains unchanged.
- Staged delivery: 066 cached async multi-root tags provider + picker;
  067 pure-Go live index/references/workspace-symbol/cache; 068 host/agent UX,
  jump history, and gvmd+gvm-libs recipe; 069 opt-in LSP; 070 polish/bench/
  omnisearch handoff. No new runtime dependency is required for basic
  navigation.
### D28 — SQLite ownership: Trich caches/indexes/catalog, never source contracts (2027-01-01)

- The cgo `libsqlite3` binding may back Trich-owned derived/rebuildable state
  and hot-path service state: session catalog (v2) + persisted per-store scan
  fingerprints, session-store scan cache, session-search FTS5 index, workspace
  FTS5 trigram index, shared symbol index cache, and legacy profile migration.
  Every store keeps schema/version rejection, corruption/wrong-path handling,
  0600 owned files, bounded sizes, and a clear/rebuild path (`trich doctor`
  cache hygiene + safe in-memory rebuild when a store is missing/invalid).
- It is not a new source-of-truth contract. `profile.json`/`global.json`
  (`trich-profile-store/v1`), declarative init, restore files and protocol
  schemas keep their versioned contracts; the code-sessions catalog SQLite file
  replaces the Trich-owned catalog JSON (v1 migrates on save), not an external
  format. External tool stores (e.g. opencode's `opencode.db`) are read-only:
  readonly/no-follow open, bounded fingerprint/reads/timeouts, never
  write/lock/mutate or copy secrets.
- Durability boundaries are explicit: normal catalog writes go through the
  per-context coalescing writer (25 ms debounce / 200 ms max); restore-save,
  flush and shutdown remain synchronous durable commits. Owned SQLite files use
  `journal_mode=DELETE` + `synchronous=FULL` (sidecar-free and durable) and
  `BEGIN IMMEDIATE` with bounded busy timeout outside the async writer.
- Shared writable exception: the symbol cache under
  `$XDG_CACHE_HOME/trich/symbols` (or `~/.cache/trich/symbols`) is keyed by the
  sorted canonical root-set/schema/version/provider and is intentionally shared
  across contexts. It is derived/rebuildable and validated (0700/0600, owner,
  no symlink, inode revalidation); busy/locked retry is bounded and contention
  under concurrent contexts stays tested. All other mutable state is per
  instance.
- `CGO_ENABLED=0` remains a buildable fallback only: SQLite-backed caches and
  migration degrade to in-memory/HTTP-only behavior. It is not the production
  target; tests keep exercising the fallback while the cgo build loop is the
  one measured against budgets.
### D29 — No virtual alias paths in UI/UX (2027-01-01)

- HOME (`goto-home` / `A-g h`) and bundled samples open as ordinary Dir paths
  (workspace-relative when inside the workspace, canonical absolute otherwise).
  There is no virtual alias path syntax, alias segment kind, alias-only
  confinement/read-only rule, or alias restore exemption; these views use
  normal Dir/file/markdown/restore semantics and may expose ordinary absolute
  paths in views/logs.
- Paths at or below HOME show `~` / `~/...` in Dir header labels and titles
  only; view paths, navigation targets, and click targets remain canonical
  absolute directories. `@`-prefixed user paths are ordinary literal relative
  paths, never magic targets.

### D30 — Host/service ownership seam and generic server-composed surfaces (owner-requested architecture review, 2027-01-01)

The host is a window/renderer client; the per-context service owns persistent
and protocol-visible state (D17/D18/D19/D21). Window-local UI (D20) stays in the
host, but new domain state, mutations and any surface that agents, restore or
alternate clients must see belong to the service first. Normative split and the
current host-local exception audit: `docs/OWNERSHIP.md`.

- Service owns buffers/layout, surface rows/cells/actions, domain objects,
  command/keymap/option semantics, filesystem/git/process/symbol/search data,
  restore state, caches, `seq`, audit.
- Host owns Wayland/input/render/hit-testing/caches, transient prompt/overlay
  text until submit, selection/clipboard UI, window chrome, local logs.
- New built-in surfaces are delivered as versioned generic rows/cells/actions/
  hit-regions (D19), not new host-only special views. Existing host-local
  built-ins listed in `docs/OWNERSHIP.md` are compatibility exceptions only and
  must move to the service/generic surface model if they need new mutations or
  restore state.
- Host-only fields or commands with no service emitter/test are seam
  regressions.

### D31 — External dependency boundary and risk register (owner-requested architecture review, 2027-01-01)

Every external runtime/protocol dependency has one owning boundary adapter, a
pinned or observed version, a redaction-safe compatibility probe/check where
possible, and a defined fallback/degraded path; adding or upgrading one
requires updating this register:

- **opencode v2.4.4** (`docker/opencode/opencode-version.json`): HTTP/SSE
  adapter, CLI supervisor, read-only local DB seed. Attach/reattach health/
  version detection and structured error attention; fixture/mock adapter for
  tests and manual static `--opencode-url` fallback. Primary-surface risk: stay
  on the public API/events and keep DB reads read-only/optional.
- **libsqlite3 via cgo** (D28 owned caches/indexes; external stores read-only):
  validation/corruption/wrong-path handling and `CGO_ENABLED=0` in-memory/
  HTTP-only fallback.
- **Vendored tree-sitter runtime/grammars** (`syntax/NOTICE.md` pins,
  `SHA256SUMS`): lazy/bounded parsing with timeouts/caps and lexical/plain
  fallback; new grammar pins are additive and must preserve D22 gates.
- **Container runtime Docker/Podman** (D25 Code containers): discovery/
  preflight refusal and structured errors; static/fixture adapter remains
  manual/test fallback; real-container validation is owner-host (M5-T5).

Residual Node `.mjs` in `bin/`, `contracts/`, `oracle/`, `bench/` is oracle/
reference tooling only; new daily-path behaviour must not add a Node dependency
(`bin/trich-nodefree-check.sh`).

## Owner directions preserved from the retired todo queue

- **Path policy (2026-12-22):** Trich may attempt any requested filesystem
  access; OS permissions, filesystems, container mounts, and the harness decide
  success or structured failure. `--work`/profile roots are defaults/bases, not
  security allow-lists. Isolation for Code agents comes from container mount
  selection (D25), not a second workspace-root check inside Trich. Preserve
  capability/role checks, token/secret redaction, and atomics/no-partial-copy
  behavior.
- **`A-g` key namespace (2026-12-24):** do not add new default `A-g` bindings.
  Existing core `A-g d`/`A-g e`/`A-g h`/`A-g l` stay; new commands should be
  unbound by default (A-x/command run/profile/script) or use a non-`A-g`
  default if a key is required. Owner-requested exception: `A-g o` =
  `code overview` (Code Overview buffer).
- **Display/view ("div") buffer buffer start/end bindings (2027-01-02):**
  every display/view buffer binds `Home`/`A-<` to `buffer start` and
  `End`/`A->` to `buffer end`, and both commands work on every display/view
  surface through A-x, `command run`, profile bindings and `describe-key`
  (VC log selects the first/last commit; list views select the first/last row;
  scrolling views reach the top/bottom). Cursor-bearing list/div views (VC log,
  top) move the cursor/selection first on `Down`/`C-n`/`j` and
  `Up`/`C-p`/`k` (same as `n`/`p`), scrolling only when needed. `top of pane`/`bottom of pane`
  (`A-,`/`A-.`) are available on every display/view surface too: cursor/list
  views select the first/last visible row/line without changing scroll; scroll-only
  display views accept them as structured no-ops.


## Open questions

- Q2: **resolved by D16** — Go logic layer, C slice kept as baseline/reference.
- Q4: Socket exposure mechanism from container (bind-mounted Unix socket path vs
  loopback bridge) and capability token format — M3 design; D17 direction is
  per-context runtime-dir bind mount + per-instance token/roles (finalized in M3-T3).
- Q5: Scope of session restore and how editor restarts reattach to surviving
  opencode/agent containers — M3 design (M3-T5); scope expanded by D18 to
  include Code session/container reattach plus editor buffers/layout and the
  3–4-context isolation/restore gate.
