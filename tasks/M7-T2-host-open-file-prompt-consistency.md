# M7-T2 — Host C-x C-f prompt consistency in service mode (no core minibuffer fallthrough)

Status: done
Owner: agent

## Goal

Owner testing: first `C-x C-f` from Code opens host `open-file` prompt, but
after focusing an editable buffer a second `C-x C-f` falls through to the core
editor's generic `minibuffer` prompt instead of the host `open-file` prompt.
Make `C-x C-f` in service mode always use the host-owned `open-file` prompt;
keep standalone slice/core behavior and canonical v0 contracts unchanged.

## File ownership

Edit only `host-wayland/wayland-host.c` and
`host-wayland/test-headless.sh`; append Evidence to this card only.
Do not edit logic-go/README/LEDGER/STATUS/PROTOCOL/other files; lead integrates.

## Requirements

- In service mode, `C-x C-f` opens the host `open-file` prompt regardless of
  focused surface (editable/Code/Dir), with `create:true` submit behavior and
  shared prompt cursor editing; never forward `C-x C-f` to core prompt in
  service mode. Preserve standalone slice mode `C-x C-f` behavior and existing
  core prompt tests/contracts.
- Add headless Weston coverage: `C-x C-f` from Code opens host `open-file`
  prompt, creates/opens file and focuses editable view, then a second `C-x C-f`
  from editable view opens the same host `open-file` prompt (log kind/status
  open-file, no `minibuffer` prompt), Escape cancel works, existing open-file
  prompt tests PASS.

## Evidence (M7-T2)

Branch `agent/trich-m7-host`, implementation commit (M7-T2).

- `wayland-host.c`: service-mode `host_service_shortcut` now handles `C-x C-f` unconditionally by opening the host transient `open-file` prompt (`host_prompt_open(h, "open-file", ...)`) and returning handled; the focused-editable early return was removed so editable/Code/Dir surfaces all stay on the host-owned prompt and never forward `["key","C-x C-f"]` to the core service. Standalone slice/core `C-x C-f` path (`slice_key`) is untouched, as are canonical v0 contracts. Existing prompt submit behavior remains `open-file` with `create:true`, shared cursor editing, and Escape cancel.
- `test-headless.sh` M7-T2 section: fresh fixture service (`m5-cockpit.events.jsonl`); Code `C-x C-f` opens host `open-file`, submits `parser.go` and focuses editable `parser.go`; editable `C-x C-f` opens host `open-file` again (not minibuffer, no `window_event type=apply ["key","C-x C-f"]`), edits/backspaces/submits `t2new.txt` with `create:true`, focuses it, types and saves `created-m7t2` (verified file content); a third `C-x C-f` from editable + `cancel-me.txt` + Escape logs cancel with no request; asserts exactly 3 host open-file opens, zero `minibuffer` occurrences, PPM ink and prompt-open frame change, token non-leak, and clean service quit.
- Verification: `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check` -> `test: PASS M7-T2 ...` and `test: ALL PASS`.
- Limitations: headless Weston exposes no wl_seat, so the actual keydown chord path is exercised via the shared semantic `key C-x C-f` script path (same `host_apply_key_seq` path as Wayland keyboard input); standalone core behavior is unchanged and covered by existing scenario tests.
