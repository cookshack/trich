# M6-T20 — Host Code session switcher (list/cycle/select) + headless acceptance

Status: done
Owner: agent

## Goal

The service exposes multiple Code sessions in `domain.sessions` and can focus them
via `focus session`, but the cockpit has no interactive session switcher (only
script `focus session`). Add a fast host-owned session navigator for switching
between main/subagent Code sessions while keeping the host a pure service client.

## File ownership

Edit only `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh}` + optional fixture/script + append Evidence to this card. Do not edit logic-go/m4/m5/LEDGER/STATUS/DECISIONS/PROTOCOL/READMEs; lead integrates. Serialize after M6-T15 (same host files; lead ensures M6-T15 merged first).

## Requirements

- `service-client` parses `domain.sessions` entries needed for switching (`session`/`session_id`, `title`, `agent`/`lane`/`view`/`status` if present), keeps existing M4/M5/M6 log lines/fields/order and adds additive session list/status fields/logs; frees memory safely.
- Service-mode keys (unused combos, documented in Evidence): next/previous Code session cycle across `domain.sessions` (sending `focus` with `session`, current `base_seq`/window audit); a session picker prompt overlaying/listing id/title/agent/view with numeric or id/title selection; Escape cancels; no-op/structured error when no sessions or stale conflict, leaving state unchanged. Preserve existing keys (including M6-T14 `q`, M6-T15 row keys).
- Render/status: focused/session status shows active session and switcher list/selection; PPM ink/changed-frame evidence; script commands for deterministic session cycle/select if existing `focus session` is insufficient (document).
- Extend `test-headless.sh` new M6 section: fixture multi-session cycle and picker select/submit/cancel, stale/no-session handling, logs/service_focus, PPM/token checks; all existing sections PASS.

## Acceptance

`make -C host-wayland check` ALL PASS (repeat once); `./m5/workflow-host.sh` PASS; full `make -C logic-go test` existing stages unchanged/PASS. Report branch/commits, commands/results, keys/script syntax, limitations.

## Evidence

Branch `agent/trich-m6t20` (worktree `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m6t20`).

Implemented pure-service-client session switcher:
- `service-client`: `domain.sessions` parsing falls back `id` -> `session` ->
  `session_id`; parses additive `agent` alongside existing `parent_id`/`lane`/
  `lane_kind`/`title`/`status`/`view`; frees `agent` in `view_clear`; existing
  `service_session` fields/order preserved with additive `agent=<agent>` and
  new `service_switcher` summary + `service_switcher_item` per-session logs.
- Host keys (service mode, unused C-x combos; existing M5/M6 keys preserved):
  `C-x j` next Code session, `C-x k` previous Code session (wrap over
  `domain.sessions` order), `C-x l` open session picker prompt. Picker shares
  M6-T14 cursor editing; `Enter` submits (numeric 1-based index, exact session
  id, exact title; case-insensitive id/title fallback), `Escape` cancels.
- Script syntax: `session next`, `session prev`,
  `session select <1-based-index|id|title>` (alias `session focus`),
  `session picker` (alias `session list`). Existing `focus <view|session>` is
  unchanged.
- Requests: `focus` carries `session`, current `base_seq`, and
  `source:"window"`/`actor:"window"`. One-shot send (no retry): stale
  `base_seq` conflict refreshes the view from the conflict response, logs
  `service_focus ... ok=0 code=conflict reason=service_error no_mutation=1`
  and `session_switch ...`, and leaves state unchanged. No sessions / unknown
  target are local structured no-ops (`service_focus`/`session_switch` with
  `reason=no_sessions|session_not_found`, `no_mutation=1`, no request).
- Logs/render: `info service_focus ...`, `info session_switch ...`,
  `info session_picker ...`, `info host_prompt ... kind=session-picker`,
  `info host_prompt_error kind=session-picker reason=...`,
  `info host_prompt_result kind=session-picker ...`. Focused Code status shows
  a concise `status: <title> <session> <status>`; picker status shows the
  prompt input text only; picker renders a content overlay listing concise
  title/id/agent with `[active]` and selection fill (no ordinal or raw
  key=value fields).
  `host_status` escaping limit raised locally to log full long status lines.
- `test-headless.sh` section 11 (M6-T20) covers multi-session cycle (keys +
  script), picker numeric/id/title select/submit/cancel/unknown+out-of-range,
  stale FIFO conflict no-op/recovery, no-session fixture no-ops, additive
  session/switcher/focus/picker logs, active session status/overlay PPM ink and
  changed frames, token non-leak, service survival/quit.

Verification (worktree, `PATH=/home/matt/tools/m2/go/bin:$PATH`):
- `make -C host-wayland check` -> PASS ALL; repeated once -> PASS ALL
  (new section `test: PASS M6-T20 host Code session switcher ...`).
- `./m5/workflow-host.sh` -> PASS all phases.
- `make -C logic-go test` -> PASS all 31 stages unchanged.

Limitations: session picker resolution is exact id/title (case-insensitive
fallback) or 1-based numeric; no fuzzy/substring match and no session deletion
exists in the service so stale-picker handling is verified by unknown/removed
target resolution plus a live stale `base_seq` conflict. Overlay draws over the
content area only (not pointer-interactive). README/LEDGER/STATUS remain for
lead integration.
