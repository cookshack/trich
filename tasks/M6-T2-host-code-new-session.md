# M6-T2 — Host new-Code-session UX (prompt/key/script + headless test)

Status: done
Owner: agent

## Goal

Expose M6-T1's `code-session` create op in the Wayland host cockpit: a host
prompt for a new Code session title (optional agent), a service-mode key, a
script command for deterministic tests, and headless Weston acceptance. Host
remains a pure service client; window UI prompt is local only (D17/D18).

## Dependency

M6-T1 (`code-session` op) must be merged when you start (lead ensures).

## File ownership

Edit only:
- `host-wayland/wayland-host.c`
- `host-wayland/service-client.c` / `.h` only if needed
- `host-wayland/test-headless.sh` (add M6 section)
- optional new host fixture/script under `host-wayland/`
- this card (append Evidence only)

Do not edit logic-go, m4, m5, LEDGER/STATUS/DECISIONS/PROTOCOL/READMEs; lead integrates.

## Interface contract

- Host prompt kind `code-new` (window-owned transient prompt; text input title,
  default/placeholder e.g. `New session`; optional target/agent field only if
  simple): starts from service-mode key and submits `code-session` with
  `action:"create"`, `title` from prompt text, optional agent default; after
  success the new Code view is focused and rendered; `info host_prompt` logs
  open/edit/submit/cancel like other prompts; empty title uses service default
  or cancels per existing prompt conventions.
- Service-mode key: choose an unused `C-x` combo (suggest `C-x n`) documented
  in `host-wayland/README.md` (lead updates README); do not disturb existing
  M5 keys/editable core keys.
- Script command: `code-new [title...]` (or `code-session create ...`) sends
  `code-session` with current `base_seq`/window audit, logged as `script_step`;
  keep existing `code-*` script commands unchanged.
- Rendering/status: new Code view appears in layout/active pane, status/domain
  updates (service_domain attention/sessions etc.), host logs existing
  `service_external`/`service_layout` for new session; PPM ink/changed-frame
  evidence. Existing M4/M5 log lines/fields/substrings preserved.
- Optional: after creating, prompt new session in same script to prove
  round-trip (`code-prompt`/`code-open` etc. work on new session).

## Acceptance / evidence

- Extend `host-wayland/test-headless.sh` with M6 section: fixture `code-new`
  key prompt path and script path under headless Weston; assert new session
  view/title, active focus, prompt/service logs, workspace/restore unchanged,
  PPM ink/changed-frame, token non-leak; existing sections all PASS.
- `make -C host-wayland check` ALL PASS; `m5/workflow-host.sh` PASS.
Report commit hash, exact commands/results, limitations.

## Evidence

Status: implemented and verified (M6-T2).

Files changed:
- `host-wayland/wayland-host.c` — window-owned transient prompt
  kind `code-new` (status/placeholder `New session`, empty submit omits `title`
  so service default `"New session"` applies, Escape cancels); `host_prompt`
  open/edit/submit/cancel logging via existing helper; submit sends
  `code-session` with `action:"create"`, `title` when non-empty, `agent:"build"`
  through existing `host_send_window_request` (window audit/current `base_seq`);
  service-mode `C-x n` shortcut opens the prompt from any focused view; script
  command `code-new [title...]` sends the same op and is logged by the existing
  `script_step` loop. Existing M4/M5 log lines/fields unchanged.
- `host-wayland/test-headless.sh` — new section 8 M6-T2 headless
  Weston acceptance using fixture `m5-cockpit.events.jsonl`: `C-x n` prompt
  open/edit/backspace/submit/cancel, script `code-new <title>` and default
  empty `code-new`, empty prompt submit default, 4 `code-session` requests with
  expected fields, `service_layout`/`service_external`/`service_session`/
  `service_domain` logs for `ses_created_1..4`/`view-2..5`, focused/title
  assertions, optional `C-x p` `code-prompt` on the newly created focused
  session, unchanged workspace manifest and restore file, PPM ink/changed-frame
  checks, token non-leak, service detach/alive/lifecycle quit cleanup.
- `service-client.c`/`.h` untouched: existing parser already carries entry
  title, external session/lane/status/title, layout focus, and domain sessions.
- No new fixture/script file added; reused existing `m5-cockpit.events.jsonl`.
- this card (Evidence only); README/ledger/status untouched per ownership.

Commands / results (worktree branch `agent/trich-m6t2`, commit `44d73841e`
for host+test changes):
- `make -C host-wayland` — PASS (cc `-Wall -Wextra`, no warnings).
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check`
  — `test: ALL PASS`; all legacy/scenario/M3/M3-T6/M3-T5/M5/M6-T3 sections PASS
  and new `test: PASS M6 code-new host prompt/key/script/default/cancel/focus/
  domain/code-prompt/PPM under Weston`. New PPM buffer ink: step-01 31612,
  step-02 31612, step-05 16084, step-09 16084, step-12 16084, step-15 16120,
  final m6n 16120; changed-frame checks passed for prompt edit, key submit,
  script create, second session, empty-default submit, and code-prompt submit.
- `PATH=/home/matt/tools/m2/go/bin:$PATH ./m5/workflow-host.sh`
  — PASS all three phases (`m5-workflow: PASS all M5 combined headless Weston
  workflow phases`).
- `sh -n host-wayland/test-headless.sh` — PASS.

Limitations/notes:
- No optional agent field in the host prompt/script (`agent:"build"` always
  sent); empty title follows the service default rather than cancelling, while
  Escape cancels with no request.
- `C-x n` and script `code-new` are host service-mode features only; README
  key documentation remains for the lead (README not editable in this card).
- Restore baseline is checked unchanged (byte-identical) because `code-new`
  only mutates live context/view state; no host-side `restore-save` is issued.
