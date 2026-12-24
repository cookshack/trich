# M4-T1 — Combined agent+edit dogfood workflow (single native context)

Status: done
Owner: agent

## Goal

The single M4 dogfood gate (D15 revised by D18/D19): in **one native context
and one window, without Electron**, run the combined agent workspace + editing
workflow: open a Code buffer/session plus subagent views, steer/interrupt/answer
a prompt, jump to a file/diff, edit/search/save in the same window, return to
the Code buffer, then close/restart the window while agent containers stay
alive and reopen/reattach both the Code session and file buffers/layout.
Include minimal **Code → file/diff → edit/search/save → return** and
**Dir → open → edit** paths in the gate (Dir is not deferred to M5).

No separate companion editor/app and no second dogfood slice. The existing
single-file edit/search/save slice (D15) remains the editor substrate + Electron
oracle/contract regression suite, not a separate gate. Dir buffer/navigation
can follow in M4/M5 as needed for the workflow.

## Inputs from M3 (ready to build on)

- Go context service (`logic-go/`): v1 protocol over stdio/socket, token auth +
  read-only/edit/command roles, multi-client subscriptions, generic
  `view_schema:1` editable/external-stream/listing surfaces + pane/tab layout/
  focus/history, opencode adapter (deterministic fixture + HTTP/SSE endpoints
  pending real-container validation), Dir listing/refresh, restore + async
  Code/agent reattach, warm standby pool (`--service pool`/`warm-launch.mjs`) +
  cold fallback. Existing tests: `make -C logic-go test` (14 stages),
  `agent-cli` stdio/socket demos, `make -C host-wayland check` (headless Weston
  Code/file, Dir, restore/reattach sections).
- C Wayland host (`host-wayland/`) attaches as a client to the service socket,
  renders structured layouts/views and sends semantic window events; existing
  host+slice standalone path remains fallback/reference.
- Go 1.27.5 is baked into `docker/opencode/Dockerfile`; opencode CLI/server
  binaries are installed in the dev image (`/usr/local/bin/opencode`).

## Evidence / oracle split

- **Text editing:** Electron Bred is the strict behavior/UX oracle for text
  editing, keymaps, commands and modes (`oracle/fixtures/*` +
  `scenarios/` + contracts).
- **Code/agent behavior:** opencode API/DB/events are the behavioral source of
  truth (session/subagent lanes, prompts/permissions, tool output);
  `ext/code/` + existing `test/code-events.mjs` and `test/fake-oc.mjs` are
  references for event translation and useful UX, not a parity/UI contract —
  native Code UX is free to improve; do not require Electron's Code layout.
- **Dir:** filesystem/worktree behavior is truth; Electron Dir is a UX
  reference, not bug-for-bug parity.
- **Combined agent+edit scenario:** add a deterministic combined scenario when
  feasible, using fake-oc/headless fixtures (and a real-container run if
  available), covering Code/subagent view → prompt response → jump/edit/save →
  return → detach/reattach; trace/replay and contract checks where applicable.
  Electron remains the text-editing oracle only, not a second implementation or
  a Code/Dir parity target.

## Deliverables

- Working combined workflow in the native Go context service + Wayland host:
  - Code buffer/session + subagent views as external-stream views and Dir as a
    structured listing view in the unified layout/focus/keymap/command model
    (M3-T6);
  - steer/interrupt/answer a prompt, tool output/diff presentation, jump from
    Code/diff to file at line, edit/search/save in same pane or split, return;
  - minimal Dir flow: list workspace/worktree, move/select, open file in same
    pane or split, navigate back/up, reflect external file changes, edit/search/
    save, return;
  - window close/restart leaves agent containers alive; reopen/reattach restores
    Code session/subagent views and file buffers/layout (M3-T5), with agent
    steering and file editing usable after attach.
- Combined scenario/fixture + transcripts (Code→file/diff→edit/search/save→
  return and Dir→open→edit); deterministic where feasible; no Electron in the
  workflow.
- Metrics documented: cold first-frame, time to usable agent context (Code
  session visible/attached and able to steer), time to open/edit a file from
  it, restore first usable frame, full agent/container reattach; cold/warm/
  restore reported separately (D9/D12).
- Real opencode validation/orchestration: exercise the HTTP/SSE adapter against
  a real local opencode server/container/session where the environment allows
  (start/attach, session/subagent events, prompt/permission/question, steer/
  interrupt, tool output/diff, container surviving window close/restart and
  context restore/reattach). If a real container cannot be run in this
  container, prove the orchestration path with a real opencode server process
  or mock server and clearly report the remaining real-container gap rather
  than faking it.
- Owner dogfood on the real display host (g/h where available); feedback bugs
  become scenarios and regression fixtures. Container agents cannot drive the
  host's g/h display, so automated headless Weston + real-server smoke is the
  acceptance evidence; provide the exact runnable command/checklist for owner
  live dogfood and report real-display verification explicitly as pending/owner
  action. Keep one context service, one window model, one protocol; no secrets
  in snapshots/restore.
- Documentation: workflow command/demo, known limitations, next surface gaps.
