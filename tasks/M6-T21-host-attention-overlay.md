# M6-T21 — Host attention list/overlay + direct jump + headless acceptance

Status: done
Owner: agent

## Goal

The service exposes `domain.attention` (permissions, questions, tool errors,
reattach errors) and semantic `attention` ops (`list`/`next`/`prev`/`focus`), but
the host only offers `C-x g`/`h` next/prev with log/status counts. Add a
window-owned attention overlay/list with direct jump to any entry, keeping the
host a pure service client.

## File ownership

Edit only `host-wayland/{wayland-host.c,service-client.c,service-client.h,test-headless.sh}` + optional fixture/script + append Evidence to this card. Do not edit logic-go/m4/m5/LEDGER/STATUS/DECISIONS/PROTOCOL/READMEs; lead integrates. Serialize after M6-T20 (same host files; lead ensures M6-T20 merged first).

## Requirements

- `service-client` parses/retains attention list entries needed for display/jump (kind/id/title/session/view/message/index if present), safe escape/free, preserving existing `service_domain attention=...`/`service_attention ...`/status lines/order with additive list/overlay logs (e.g. `service_attention_entry`).
- Service-mode key/prompt overlay (unused combo, documented) lists current attention entries with index/kind/id/title/session/view; numeric index or id/kind selection sends `attention` `focus` with current `base_seq`/window audit; Escape cancels; empty attention list shows deterministic message/no request; stale conflict/no-match structured error leaves state unchanged. Preserve existing `C-x g/h`, M6-T14 `q`, M6-T15 rows, and M6-T20 session keys.
- Render/highlight selected attention entry/prompt list, PPM ink/changed-frame evidence; status shows attention count/selection; script command deterministic attention overlay/select if existing script `attention` ops need a window-layer helper (document; keep existing `attention` script unchanged).
- Extend `test-headless.sh` new M6 section: fixture multi-attention overlay open/list/select/submit/cancel/empty/stale, focus results/logs, PPM/token checks; all existing sections PASS.

## Acceptance

`make -C host-wayland check` ALL PASS (repeat once); `./m5/workflow-host.sh` PASS; full `make -C logic-go test` existing stages unchanged/PASS. Report branch/commits, commands/results, keys/script syntax, limitations.

## Evidence (M6-T21)

Branch `agent/trich-m6t21`, implementation commit `10667e07b`.

- `service-client.{c,h}`: `ServiceAttention` retains `index`/`has_index` (optional numeric `index` from `domain.attention` entries) alongside existing kind/id/session/view/action/message/title/row_id; existing escape/free paths handle all retained strings. Existing `service_domain attention=...` and `service_attention ...` log lines and ordering unchanged; additive `info service_attention_entry index=<n> parsed_index=<n|-1> kind=... id=... title="..." session=... view=... message="..." action=... row_id=... has_index=<0|1>` logs follow each entry.
- Host window-owned attention overlay on unused key `C-x a` (existing `C-x g`/`h`, `C-x d`, `C-x 2`/`3`/`o`/`b`/`[`/`]`, `C-x p`/`v`/`i`/`C-f`/`n`, `C-x j`/`k`/`l`, M6-T14 `q`/prompt cursor, M6-T15 rows preserved). Overlay lists concise `kind`, `title`, optional `message`, and `id` with selection fill (no ordinal or raw key=value fields); header is `Attention` (or `Attention: no pending attention`); status is `Host prompt [attention-overlay]: <text>` (or `no pending attention`). Input accepts 0-based numeric index, exact/case-insensitive id or `row_id`, exact/case-insensitive kind. Enter sends one-shot `attention` `focus` with `index`/`attention_id`/`kind`, current `base_seq`, `source:"window"`/`actor:"window"`, logs `info attention_focus action=submit target=... selection=... field=... value=... ok=... code=... reason=... base_seq=... seq=... focus=... no_mutation=... source=window actor=window` plus `host_prompt_result`. Escape cancels; unknown/out-of-range target is local `attention_not_found` / `empty_selection` with no request and unchanged seq; stale `base_seq` conflict is one-shot `conflict` no retry/no mutation; empty attention domain opens deterministic `no pending attention` overlay and submit logs `no_attention` with no request/seq change.
- Script command (existing `attention` unchanged): `attention-overlay open|list` opens overlay; `attention-overlay select <index|id|row_id|kind>` sets/highlights deterministic selection; `attention-overlay submit` submits focus; `attention-overlay cancel` closes with cancel event. Existing `attention list|next|prev|focus ...` untouched.
- `test-headless.sh` section 12 (`M6-T21`): multi-attention fixture (`m5-cockpit.events.jsonl`, 5 entries) overlay open/list/select numeric/id/kind/submit/cancel, local no-match/out-of-range, stale live conflict one-shot/fresh recovery, empty fixture deterministic message/no request/seq unchanged, existing `attention list` + `C-x g/h`, additive entry/focus/status logs, PPM ink and changed-frame checks, token non-leak and service quit cleanup.
- Verification in worktree with `PATH=/home/matt/tools/m2/go/bin:$PATH`:
  - `make -C host-wayland check` → `test: ALL PASS` (run twice, both ALL PASS).
  - `./m5/workflow-host.sh` → `m5-workflow: PASS all M5 combined headless Weston workflow phases`.
  - `make -C logic-go test` → `[32/32]` all stages PASS, final `PASS ...` summary.
- Limitations: headless Weston advertises no `wl_seat`, so real-seat `C-x a` key delivery remains covered through the semantic key/script path and is still to verify interactively; no files outside host-wayland and this card changed (README/LEDGER/STATUS/DECISIONS/PROTOCOL untouched per task scope).
