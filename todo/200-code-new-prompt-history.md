# 200 — A-p/history in the New Code Session prompt (code-new initial prompt)

Status: implemented 2026-12-28 on branch `agent/trich-initial-code-ap-history`
Priority: p1
Area: New Code Session prompt history / initial Code buffer prompt
Verified against: main `2c2d1f8` (2026-12-28)
Touches: `host-wayland/{host_prompts.c,README.md,TEST-COVERAGE.md,tests/111-code-prompt-history.sh,tests/129-code-mounts.sh}`.

## Goal

Owner: `A-p` in the initial Code buffer prompt shrugs; it should do history
commands like Bred.

## Change

- `code-new` now participates in Code history handling: its title input uses
  the separate initial Code history (`hist=initial`, Bred `code`) for the
  ghost placeholder and Up/Down/C-p/C-n/A-p/A-n recall with draft
  save/restore. This works both with the container mount checklist active
  (title focus; mounts focus keeps Up/Down/C-p/C-n list navigation) and for a
  plain/static `code-new` prompt.
- Submitting a non-empty `code-new` title records it in initial history;
  empty/default title and cancel add nothing. A-p/A-n no longer reach
  `host_key_empty`/shrug in `code-new`.
- Kept the separate initial/chat Code histories from 199: `code-new` and a
  new Code buffer's first main `code-prompt` use `hist=initial`; regular Code
  prompts, steer, subagent lanes and existing/restored buffers use `hist=chat`.
- Tests: `111-code-prompt-history.sh` asserts `code-new` initial placeholder
  isolation, A-p/A-n no-shrug/prev_empty/next_empty, title submit add,
  A-p/A-n/Up/Down recall/draft and separate file contents; `129-code-mounts.sh`
  asserts A-p/A-n/Up/Down recall with the container mounts checklist visible
  and Escape no create.

## Verification

- `make -C host-wayland all` PASS
- `build/host-unit-tests` (3824 checks) PASS
- `tests/111-code-prompt-history.sh`, `129-code-mounts.sh`, `156`,
  `061`, `101`, `103`, `120`, `139`, `165`, `201`, `210` PASS
