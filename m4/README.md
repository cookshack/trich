# M4-T1 — Combined agent+edit dogfood workflow (single native context)

One native Go context service + one C Wayland window, with **no Electron**, runs
the combined agent + editing dogfood workflow from
`../tasks/M4-T1-agent-workflow-dogfood.md`:

- Code main session + subagent lane as `external-stream` surfaces (`code-session`
  / `code-subagent`), Dir as structured listing, editable files in the same
  layout/tabs/splits/focus/history.
- Prompt / steer / interrupt / permission answer / question reply+cancel
  (`code-prompt`, `code-steer`, `code-interrupt`, `code-permission`,
  `code-question`).
- Tool output and diff presentation (`diff-add` / `diff-del` / `diff-context`
  rows, tool path/line extraction), jump from Code/diff to file at line
  (`code-open` + row/surface `open-file` actions), edit/search/save in same pane
  or split, return to Code.
- Minimal Dir flow: list workspace/worktree, move/select, enter/up/back,
  sort/filter, open current or split, edit/search/save, `dir refresh`
  reflecting external filesystem changes.
- Window close/reopen while the context service stays alive; `restore-save` +
  context service restart while opencode sessions stay alive; restored first
  frame pending -> asynchronous Code/subagent reattach and history reload ->
  steering and file editing usable after attach.
- No secrets in snapshots, frames, restore files, logs or transcripts:
  capability tokens and opencode auth/password are never written or printed.

## Files

- `fixtures/combined-opencode.events.jsonl` — deterministic combined fixture:
  main `ses_main` + subagent `ses_sub`, tool output + `edit` tool diff metadata,
  permission `perm_1`, form question `form_1`.
- `combined-host.sh` — deterministic combined acceptance under private headless
  Weston. One context socket, real C host window rendering/semantic requests and
  PPM ink/diff checks across five phases:
  1. Code main/subagent, tool/diff `open-file` action, `code-open` jump,
     search/edit/save, split/return, prompt/steer/interrupt/permission/question.
  2. New window attaching to the same live context: Dir list/move/select/enter/
     up/back/sort/open-split/edit/refresh.
  3. Headless `agent-cli` edit on the same socket + external file create/delete
     reflected in Dir refresh.
  4. Detach/reopen, `restore-save`, service restart with deliberate reattach
     delay, restored pending first frame, async Code+subagent/layout attach,
     post-attach steer + edit/search/save; token non-leak and `0600` restore.
  5. Current host surface refresh: prompt completion/suggestions/recents,
     interactive same-pane `replace:true` opens, Dir `e` replace and Dir `o`
     next-pane/horizontal split, new command names/modes and editable surface
     filter, syntax status/tree-sitter/fallback + `--no-syntax` PPM parity,
     profile config/bindings/places + secret non-leak, shell/compile output
     views, and token non-leak across logs/workspace/PPMs.
  6. Follow-up merged-feature refresh: `run-line`/`run-code`/`run-region`
     output view title/exit + command redaction, compile error navigation with
     next/previous `open-file` `replace:true` at line/col and missing-file
     skip, indent line/region + unindent, comment/uncomment roundtrip, trailing
     whitespace CRLF, profile CLI `profiles --json`/read-only `doctor` safety,
     non-editable/read-only context diagnostics, PPM ink/change and
     token/env/profile secret non-leak.
- `check.mjs` — M4 combined acceptance runner:
  - invokes `combined-host.sh`;
  - deterministic mock opencode v2 HTTP/SSE adapter check (Basic auth from
    `--opencode-token-env`, `/api/session` discovery, `/api/event` SSE,
    tool/diff rows + row/surface `open-file` actions, prompt/steer payloads
    `{text,delivery}`, interrupt, permission reply `{decision}`, form reply,
    `DELETE` cancel, token/secret logs check);
  - 5-run cold/warm/restore metrics with separate mode medians (below).
  - `--with-real` additionally runs `real-smoke.mjs`.
- `real-smoke.mjs` — live validation against a real local `opencode serve`
  process (opencode **v2.4.4**), isolated HOME/XDG and 0600 password file:
  HTTP Basic auth required, fresh workspace session discovery via `/api/session`,
  live SSE `session.created` subagent adoption, prompt queue + steer +
  interrupt through the Go adapter, real form question reply + cancel,
  permission preflight/answer endpoint, file open/edit/save in the same
  context, restore-save + context restart while the opencode server/session
  stays alive, restored first frame pending + async HTTP reattach + history
  reload from `/message`, post-attach steer/edit/save, secret non-leak.
- `opencode-launch.mjs` — isolated real `opencode serve` launcher/stopper
  (module + CLI) used by `real-smoke.mjs`; prints JSON summary without the
  password (`--stop PID` / `--kill PID` stops the server process group).
- `owner-live.sh` — **host real-display** helper for the owner; uses the actual
  `WAYLAND_DISPLAY`/`XDG_RUNTIME_DIR` (g/h), not headless Weston. **Not run in
  this container** (no host display); see owner checklist below.
- `transcripts/combined-host.log` — captured deterministic combined transcript
  (key `service_layout` / `service_external` / `service_action` / `script_step`
  / `window_request` lines + PASS phases).

## Commands

```sh
# deterministic combined + mock v2 HTTP adapter + 5-run metrics (no display needed)
node m4/check.mjs

# same plus real local opencode v2.4.4 server-process smoke
node m4/check.mjs --with-real

# individual pieces
./m4/combined-host.sh
node m4/real-smoke.mjs

# real server CLI (leaves server detached, prints URL/pid/password_file only)
node m4/opencode-launch.mjs --work /tmp/m4-work --state-dir /tmp/m4-oc
# attach Go context service (auth env is read from environment only):
#   export M4_OPENCODE_AUTH="opencode:$(cat /tmp/m4-oc/password)"
#   logic-go/trich-service --service socket \
#     --runtime-dir /tmp/m4-rt --work /tmp/m4-work --context-id ctx-m4 \
#     --opencode-url http://127.0.0.1:<port> --opencode-token-env M4_OPENCODE_AUTH
# stop server:
node m4/opencode-launch.mjs --stop <pid>

# existing regression suites (unchanged, all PASS)
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test
node agent-cli/demo.mjs
node agent-cli/socket-demo.mjs
make -C host-wayland check
```

The host script/workflow can also be driven manually through the same context
protocol (`agent-cli` JSONL ops or `trich-host --socket`); see
`../logic-go/PROTOCOL.md` and `../host-wayland/README.md`. M4 host additions are
`code-open <view> [current|split] [orientation]` (uses the view's `open-file`
action path/line/col) and `code-question <session> <form_id> [cancel|key=value
...]`; external views now log `info service_action view=... op=open-file ...`
and render diff rows with open-file actions.

## Validation evidence (2026-12-19, this container)

| Path | Status | What was exercised |
| --- | --- | --- |
| Deterministic combined headless Weston (`combined-host.sh`) | **PASS** | All 4 phases above under one context socket/window; PPM ink + changed split frames; real C host client protocol ops; token non-leak; restore `0600`; layout/Code/subagent reattach. |
| Mock opencode v2 HTTP/SSE (`check.mjs`) | **PASS** | Token-env Basic auth; `/api/session` discovery; SSE events; diff rows/open-file action; prompt/steer/interrupt payloads; permission `{decision}`; form reply and DELETE cancel; auth gate. |
| Real local opencode **v2.4.4** server process (`real-smoke.mjs`) | **PASS** | Auth 401 without credentials; fresh workspace session + child discovery; live SSE `session.created` child; prompt/steer/interrupt; real form question answer+cancel; real permission preflight/answer (effect `ask`); synthetic + history; file edit/save; context stop while server/session survives; restore first frame pending -> async HTTP reattach + history reload; post-attach steer/edit/save; secret non-leak. |
| Existing regression suites | **PASS** | `make -C logic-go test` (14 stages at M4 gate; 32/32 after M6 follow-through), `agent-cli` stdio/socket demos, `make -C host-wayland check`. |
| Owner real display g/h (`owner-live.sh` + visual checklist) | **PASS (2026-12-19)** | Real host compositor v4, output scale 2; 3 PPMs 2000x1200, logs/workspace/token checks pass; evidence `out/m4-owner-live/`. |
| Current host refresh (2026-12-20) | **PASS** | `combined-host.sh` phase 5 + `m4/check.mjs --with-real`; `m4/owner-live.sh` PASS under private headless Weston (real display run still owner-manual). |
| Follow-up phase 6 refresh (2026-12-20) | **PASS** | `combined-host.sh` phase 6 (run-line/code/region, compile error nav, editops, profile CLI/doctor, context safety, secret non-leak) + `m4/check.mjs --with-real`; `m5/workflow-host.sh` all phases PASS. |

Real-vs-mock honesty:

- **Live validated:** opencode HTTP/SSE v2 protocol/auth/discovery/live events,
  prompt/steer/interrupt, real form question reply/cancel, permission
  preflight/reply, session survival across context restart, restored async HTTP
  reattach + `/message` history reload, file edit/save online and post-attach.
- **Not live-validated (environment gaps):**
  1. **Tool output/diff events on a real server** require a configured model
     provider (no provider credentials here; real prompt step fails with
     provider auth error). Tool output/diff rendering, `open-file` actions and
     Code→diff→file jump are covered by the deterministic fixture and mock v2
     SSE checks.
  2. **Real Docker agent container** cannot be run here (`docker`, `podman`,
     and `/var/run/docker.sock` are absent). The real local `opencode serve`
     process is the live validation path; containerized deployment/orchestration
     remains to validate on a host with a container runtime. The Go adapter is
     URL-based, so the same `--opencode-url` + token-env path applies.
  3. **Owner real display g/h** visual/scale/seat dogfood is pending; see
     checklist.

## Metrics (D9/D12, cold/warm/restore reported separately)

Measured by `node m4/check.mjs` (headless container, 5 runs each,
medians in ms; cold = cold spawn, warm = version-keyed standby pool activation,
restore = cold spawn with restore file and 150 ms deliberate fixture reattach
delay):

| Mode | first frame | usable agent context | open/edit/save file | full reattach |
| --- | ---: | ---: | ---: | ---: |
| cold | **6.1** | **6.8** | **1.7** | — |
| warm | **6.9** | **8.0** | **2.8** | — |
| restore | **9.0** | **200.9** | **3.2** | **198.9** |

(Run-to-run variation across check.mjs runs on this shared container: cold
first frame ~5.9–6.8 ms, usable ~6.6–7.8 ms; warm fixture activation ~5.8–6.9
ms / usable ~6.6–8.0 ms; restore first frame ~9.0–14.8 ms with occasional
single-run outlier, full reattach ~198–201 ms including the deliberate 150 ms
delay.)

Definitions (also emitted in the metrics JSON):

- `first_frame_ms`: launch/activation origin -> socket connect + `hello` +
  first `view` rendered. Cold/warm origin is before spawn/pool activation;
  restore origin is before spawn with restore file.
- `usable_agent_context_ms`: same origin -> Code main view visible/attached and
  a `code-steer` accepted (plus restored subagent view attached for restore).
- `open_edit_file_ms`: from usable agent context -> `open-file` + edit + `save`
  completed and workspace bytes written.
- `full_reattach_ms`: restore origin -> async Code main/subagent attached with
  tool/diff part and subagent history restored (includes the deliberate 150 ms
  fixture delay).

Budgets enforced by `check.mjs`: first frame <=100 ms, usable agent context
<=2000 ms, open/edit/save <=500 ms, restore full reattach <=2000 ms. Earlier M3
warm-check/restore-check metrics remain unchanged and measure their own
boundaries (warm pool activation ~2.4 ms without fixture rebuild; restore first
frame 14–17 ms / full reattach ~239 ms with 200 ms fixture delay).

## Owner real-display dogfood (PASS on host g/h, 2026-12-19)

Run on the host (not in the container) from the merged checkout or this
worktree, in a terminal inside the real Wayland display session:

```sh
cd /home/matt/src/trich   # or this worktree after merge
./m4/owner-live.sh
```

Requirements: `WAYLAND_DISPLAY` and `XDG_RUNTIME_DIR` refer to the host g/h
Wayland session; `trich-host` builds (script does `make` if missing). The
script creates a private service/runtime/socket and drives the real display
window through Code main/subagent, diff `open-file` jump, edit/search/save,
split/return, Dir flow, prompt/steer/interrupt/permission/question,
restore-save + service restart + async reattach, post-attach steer/edit/save,
and checks host logs/workspace bytes/PPM ink and token non-leak. Outputs go to
`<repo>/out/m4-owner-live/` by default (gitignored; at
`/home/matt/src/trich/out/m4-owner-live/` for the merged checkout,
readable by the container/agent at the same shared path; override with
`TRICH_M4_OWNER_OUT`):

- `owner-phase1.ppm`, `owner-phase2.ppm`, `owner-post.ppm` — captured real-display frames.
- `owner-phase1.out|err`, `owner-phase2.out|err`, `owner-post.out|err`,
  `service.out|err`, `savequit.out|err`, `quit.out|err` — host/service logs.

Latest real-display run (owner host g/h, 2026-12-20 re-run on M6
follow-through main, 03:26; initial PASS 2026-12-19): `owner-live: PASS` on
compositor v4 at output scale 2; all three PPMs are 2000x1200, workspace/token
checks pass, and logs show Code main+subagent, diff open-file jump, split,
Dir/refresh, restore/reattach (`reattach=attached`), question
fields/options, and post-attach steer/edit/save. Outputs retained in
`/home/matt/src/trich/out/m4-owner-live/`.

Checklist after the script prints `owner-live: PASS`:

1. Script exit 0 and all three PPMs exist at logical `1000x600` times the
   host output scale (e.g. `1000x600` at 1x, `2000x1200` at 2x) with expected
   non-blank ink; logs show `service_layout`/`service_external` for `ses_main`/`ses_sub`,
   `service_action ... op=open-file path=parser.go line=4`, Code→file jump,
   split, Dir listing/refresh, permission/question requests, and restored
   `reattach=attached` for both sessions.
2. Open the PPMs (or view the brief window flashes on g/h) and confirm the
   real display/scale renders Code main + subagent tab strip, diff rows, Dir
   listing, split panes and file content legibly at the host's actual scale/DPI.
3. Manually (optional live human dogfood, in the same Wayland session) start a
   fixture or real-server context per the commands above and run
   `trich-host --socket <sock> --token-file <token> --role edit` with the
   host display: confirm the window is frameless/custom top bar, keyboard and
   pointer focus/tab/pane/scroll work, `C-x C-c`/window close detaches without
   killing the context, and reopening/restarting restores the same Code/file
   layout and allows steering/editing.
4. Report any display/scale/seat/focus bug found; add it as a deterministic
   fixture/headless scenario where feasible. Until this run is reported by the
   owner, real-display verification is **pending**, not claimed.

The same real-server smoke can be run from the host too:

```sh
node m4/real-smoke.mjs
```

## Known limitations / next surface gaps

- Real provider/tool execution diff events are only deterministic/mock in this
  container (no model provider credentials); a real model run with an
  opencode-configured provider should be added to the host dogfood when
  available.
- No Docker/Podman runtime here; containerized opencode deployment/auth wiring
  is unvalidated (URL-based adapter is ready; document security of container
  network/auth in deployment). Tracked as M5-T5 (`tasks/M5-T5-real-
  container-provider-validation.md`, `m5/blockers.md`).
- Dir is minimal in M4 (flat rows/cells/actions, explicit `dir refresh`, no
  live fs watcher, no rename/copy/delete/multi-select move); M5-T1 added the
  live watcher, path-attempt file ops/marks/reveal (`m5/`);
  Code external views reject text edit/save (`read_only_view`); shell/LSP/
  clipboard remain default-denied.
- Restore is explicit `restore-save`; streamed external parts/tool output are
  not persisted and repopulate on reattach; restored unmodified buffers reload
  from workspace files.
- Host is a pure client: no host-owned state, no multi-window sync beyond the
  service subscription/conflict model; real-display interactive UX polish and
  high-DPI/seat checks remain owner dogfood.
- `opencode` question.v2 endpoint shape is implemented best-effort from the
  generated v2 types; `form` question create/reply/cancel is the live-validated
  path on v2.4.4.
