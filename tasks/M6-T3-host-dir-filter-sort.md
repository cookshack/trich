# M6-T3 — Host Dir filter/sort interactive UX + service listing fields

Status: done
Owner: agent

## Goal

Make the service's existing `dir filter`/`dir sort` capabilities usable from the
interactive Wayland cockpit: parse/log/render listing `sort` and `filter`,
offer focused-Dir prompts/keys, and cover with headless Weston checks. Host
stays a pure service client (D17/D19); no service changes required unless a
real bug blocks this (report it instead of broad logic edits).

## File ownership

Edit only:
- `host-wayland/wayland-host.c`
- `host-wayland/service-client.c` / `.h` only as needed
- `host-wayland/test-headless.sh` (extend M6 section or add one)
- optional new host fixture/script under `host-wayland/`
- this card (append Evidence only)

Do not edit logic-go, m4, m5, LEDGER/STATUS/DECISIONS/PROTOCOL/READMEs; lead integrates docs.

## Interface contract

- `service-client` parses listing additive `sort` (`name`|`size`) and `filter`
  strings and keeps existing M5 fields/logs/substrings intact; `info
  service_listing ...` appends `sort=... filter=...` (escaped/safe) at the end
  of the line. Status line for focused Dir shows sort/filter (e.g.
  `sort=size filter=txt` or compact) in addition to existing path/cursor/
  revision/marks.
- Focused Dir keys (do not disturb existing `j/k/Enter/Backspace/h/r/Space/u/
  c/m/R/C/x`):
  * `f` opens window-owned transient prompt kind `dir-filter` with current
    filter preloaded (or empty); typing/Backspace edit, Enter sends `dir`
    `action:"filter"`, `value:<text>` (empty clears), Escape cancels; log
    `info host_prompt ...` open/edit/submit/cancel.
  * `s` cycles listing sort `name` -> `size` -> `name` (use parsed current
    sort) via `dir` `action:"sort"`, `value:<next>`; log request naturally.
  * Optional `g`/`/` not required.
- Script commands: ensure `dir filter <text...>` and `dir sort <name|size>`
  work through `--script` (existing generic `dir` script or add mapping); keep
  existing script commands unchanged.
- Prompt/status rendering updates PPM with ink/changed-frame evidence; existing
  M4/M5 log lines/fields/order preserved.

## Acceptance / evidence

- Extend `host-wayland/test-headless.sh` under headless Weston: focus a Dir
  view with files/dirs; `key f` + `text` + Enter filters entries (assert
  `window_request ... op=dir ... "action":"filter"` and listing filter/entries
  and log/status), clear filter via `key f` + Enter empty (or script), `key s`
  toggles sort name/size (assert requests/listings), PPM ink/changed-frame,
  token non-leak; existing sections remain PASS.
- `make -C host-wayland check` ALL PASS; `./m5/workflow-host.sh`
  PASS.
Report branch/commit hash, exact commands/results, files changed, limitations.

## Evidence

- Branch `agent/trich-m6t3`; implementation in host-wayland:
  - `service-client.{c,h}` parse `listing.sort`/`listing.filter` into
    `ServiceViewEntry` (freed on clear).
  - `wayland-host.c`: `info service_listing ...` appends escaped
    `sort=... filter=...` at end; focused-Dir status line includes
    `sort=... filter=...`; focused-Dir `f` opens `dir-filter` transient prompt
    preloaded with current filter (`host_prompt` open/edit/submit/cancel logs;
    Enter sends `dir` `action:"filter"` `value:<text>` with view, empty clears;
    Escape cancels), `s` cycles parsed sort name<->size via `dir`
    `action:"sort"`/`value:<next>`; additive `info host_status text="..."` log for
    rendered status evidence; existing Dir keys unchanged. Script `dir filter
    <text...>` and `dir sort <name|size>` verified (parser already supported
    both, unchanged).
  - `test-headless.sh` section 7 (M6) covers interactive filter prompt
    open/edit/backspace/submit/empty-clear/cancel/preload, `s` sort cycle,
    script filter/clear/multiword filter and sort, listing/status/log checks,
    PPM ink + changed-frame checks, token non-leak, service quit cleanup.
- Verification in worktree:
  - `export PATH=/home/matt/tools/m2/go/bin:$PATH; make -C
    host-wayland check` -> `test: ALL PASS` (legacy, open-edit-save,
    search-forward, M3-T3 client, M3-T6 unified, M3-T5 restore, all M5 sections,
    M6 filter/sort all PASS; M6 PPM ink step-04=31400 step-09=30325 step-18=29925
    step-24=31400).
  - `./m5/workflow-host.sh` -> `m5-workflow: PASS all M5 combined
    headless Weston workflow phases`.
- Limitations: host remains a pure service client (no logic-go edits); headless
  Weston still advertises no `wl_seat`, so interactive xkb key delivery is not
  driven end-to-end (script/key semantic paths exercise the same host handlers);
  `host_status` evidence log is additive for service mode.
