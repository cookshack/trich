# 136 — Host Docker Containers/Details UI (`docker` command, Bred parity)

Status: done 2026-12-25 — merged `3e77bad` (worker branch `agent/trich-todo-136-docker-ui`; WIP `f0da070`/`679e3a2`/`fb718c5`/`6373ce2`/`0beaa90`/`cf68dc8`/`753924f`/`984c0d6`/`670de9a` rebased onto main 2f1f7ff + conflict marker cleanup `3e77bad`): native host-only Docker Containers/Details UI over additive 135 service `docker` op contract — new `host_docker.c/.h` (async list/details/cancel client, state/selection/scroll/geometry/render helpers, sanitizer/redaction), Docker surfaces/commands (`docker`, `docker details`, `refresh docker` g, `show details` Enter, `show details other pane` o, `stop container` s/click) with native y/n/Cancel stop confirm and deferred owner policy (`stop_enabled:false`/`stop_policy:deferred`/`owner_approval_required`, `capability_denied`/`no_mutation=1`, no stop op), capability/role denials, safe `host_docker_*` logs; input/pointer poll/stale/timeout/cancel routing; split/tab/windowed/modeline/focus hooks; new focused `tests/175-docker-ui.sh` (1140 lines) + 67 lines host_unit checks; README/TEST-COVERAGE/tiers refreshed by lead (189 full/140 fast, host 109/117). Gates: host-unit 500/0, focused 175 PASS twice (15.4s/4.9s), affected 8 tests PASS twice, lead post-rebase focused 175/161/138/155/167/166 PASS 10.8s, lead full `make -C host-wayland check HOST_TEST_JOBS=2` PASS (selected 117/117, wall 148.2s, host-unit 500/0); merged ff-only onto 2f1f7ff, canonical host/Go rebuilt fresh (`bin/trich-build --check` service fresh + host fresh). Residual: merged 135 service does not yet register `docker`/`docker-details` builtin surfaces, so real-service E2E uses the fake 135-contract fixture; approved-stop success/error verified via fixture only; stop remains deferred by owner destructive gate.
Priority: p1
Area: host Docker Containers/Details surface / command registry + keymap + pointer + render + tests+docs
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `host-wayland/{new host_docker.c/.h or equivalent,host_internal.h,host_commands.c,host_input.c,host_render.c,host_special_views.c if built-in surface,host_special_views.h if any,Makefile,README.md,TEST-COVERAGE.md,tests/*or new focused docker UI test,tests/161? modeline/surface interplay,host_unit_tests.c if parse/format helpers}`;
no logic-go production changes (136 consumes additive `docker` op contract from companion **135**; tests may use fake fixture/service); no launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none — 136 (host UI slice) and **135** (logic-go Docker backend) are independently launchable split slices sharing additive `docker` op contract; lead integrates both for end-to-end Docker command. **Hard file conflicts:** none active; merged **048/097/074** container baseline, **062/063** attribution/safe-actions, **118?** (not merged; persistent builtins blocked), **124/127/064/070/106/112/120/121/125/126** are preserve-only baselines. **Split required (named sections):** live **131** (Describe Key/ASCII utility views) shares host_commands/special_views/input/render in different commands/views; 136 owns Docker Containers/Details views/commands (`docker`,`docker details`,`refresh docker`,`stop container`,`show details`), 131 owns describe-key/ASCII; named function/hunk/test split or serialize; live **129** modeline/Dir header, **128** active-line/cursor palette, **133** disk popup overlay, **134** clear echo on input, **137** ruler share host_render/input/commands/README/tests in other functions — named function/hunk ownership or serialize; logic slice **135** production-disjoint additive contract coordination; live **098** logic service views/ring/PROTOCOL may share service op dispatch/client parsing? 136 host only; **103/105** VC host files host_vc/service-client maybe shared if using generic service responses; named service-client parsing hunk split or extend existing generic JSON parser; **113** runner files disjoint (new test script auto-discovery/doc test-numbering coordination). **Doc-only coordination:** README/TEST-COVERAGE/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **135** (host vs logic production disjoint contract), **098/130/132** (logic service production disjoint), **113** (runner production files disjoint; docs/test numbering only), host cards only with named function/test-hunk splits or serialize. New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction, container stop safety policy, no host subprocess/shell, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing breds Docker cmd". Bring Bred's
`ext/docker` Docker Containers and Docker Details buffers to the native host
using companion 135's bounded service `docker` op (no direct host subprocess).

## Current state

- Electron Bred `ext/docker/docker.mjs`: `Cmd.add('docker')` opens/reuses a
  `Docker Containers` view buffer (one reusable buffer; `dockerMl` modeline
  with Docker icon + `Docker Containers`); table header `ID NAME IMAGE`,
  rows `12-char ID | name | image (short sha256) | ⏹` (stop icon); data from
  `docker ps --no-trunc --format '{{.ID}}\t{{.Names}}\t{{.Image}}'`.
  Mode `Docker`: `g`→`refresh docker`, `s`→`stop container` (selected row
  or click stop icon; removes row/inserts Stopping... then result), `Enter`→
  `show details` opens/reuses `Docker > <shortid>` `Docker Details` view
  (labels ID/Name/Image/Status/Ports/Created/Command from `docker ps
  --no-trunc --filter id=<id> ...`), `o`→`show details other pane`,
  clickable rows/details (`docker details`), decorators mark header/links/
  stop icon; details view read-only. No native host command/view exists today
  (card 135 adds service backend; no host UI).
- Native host special/built-in views have host-rendered read-only pane
  surfaces (About/Describe/Options/Man/VC/processes/Markdown) with pane
  geometry/modeline/tab/focus/scroll/pointer/script hooks/logs; service
  client parses JSON responses; host command registry is `host_commands[]`
  with `describe-key`/A-x/profile/script dispatch and command list; test
  fixtures can fake service requests without real Docker.

## Requirements

- Add host command `docker` (unbound default; discoverable via A-x/command
  list/describe-key/script) opening/reusing a single `Docker Containers`
  pane-local view/buffer (host-rendered static/special/persistent surface;
  focus/split/tab/bury/close/scroll/scale/theme/modeline/layout geometry like
  existing host read-only views; no service buffer/restore/canonical state
  mutation/no seq bump from view lifecycle; no direct host subprocess or
  shell; all data via service `docker` op from 135 async bounded with loading/
  error/unavailable states/cancel/stale response isolation). Bred-style
  columns/ordering: header ID/NAME/IMAGE and rows 12-char ID, name, image
  (short sha256 if sha256 prefix), status/stop action icon `⏹`/clickable stop
  target; bounded/safe sanitized/truncated fields (no raw docker output
  injection/control bytes/secrets/tokens; command/ports sanitized/bounded in
  details); table scrollable/windowed like top/processes; read-only role/
  agent/container denies per 135 capabilities/visibility with clear visible
  error/yell and no mutation.
- Key/pointer/commands Bred parity: `g`/`refresh docker` re-requests list
  (bounded cancel/stale; preserves selection if possible); `Enter`/`show
  details` opens/reuses `Docker Details` view for selected row in current
  pane (click row/details or `docker details` command), `o`/`show details
  other pane` opens details in split/other pane (layout rules as existing
  open/split), `s`/`stop container` (selected row or clickable stop icon)
  sends 135 stop action only with lead/owner-approved safety policy (follow
  135's capability/confirmation decision; if destructive stop requires y/n
  confirm/stale id/starttime/name recheck, use native y/n prompt and audit
  logs; deny read-only/agent/container; no direct host state deletion; on
  success refresh/remove row/Stopping state/log bounded; on error/disallowed
  keep row, visible safe message); `q` bury/close, Space/Backspace/page/
  scroll keys via 125 display-buffer standard; details view read-only no
  stop/edit? (details `Enter`/links back/click id maybe refresh; Bred details
  menu link `Docker` maybe navigate back to Containers; support breadcrumb/
  back link/`docker` command); close/bury/reopen fingerprints/tabs/splits/
  scale/modelines/partial redraw parity; logs additive safe
  `host_docker` open/refresh/details/stop/error/redaction fields (view IDs
  bounded, counts/status, no secrets/tokens/raw env/contents; paths per 075
  redaction).
- Tests/docs: use fake service/fixture docker backend (no real Docker
  required; coordinate 135 contract) to test list render/sort/truncation,
  empty/loading/runtime_unavailable/error, refresh/stale/cancel, details
  open/back/other-pane, stop click/key confirm/deny/error/success, row hit
  geometry/scroll/windowed/scale/narrow/tiny/dark/light/modern PPMs, tabs/
  splits/bury/close/modelines/partial-full redraw parity, role/capability
  denials, no secrets/tokens/raw command leaks, token/path non-leak; update
  README/TEST-COVERAGE; new focused test script auto-discovered by host
  runner/test tier docs if new file (test-numbering doc-only coordination with
  113); host unit tests for formatter/sanitizer/hit helpers if pure C.
- Non-negotiables: preserve C host + Go logic service split (host never
  calls docker/shell; service contract 135), canonical contracts, 075 path
  policy, roles/capabilities/redaction, container/mount security (D25),
  125 display-buffer keys, 127 modelines, 124 theme baseline; no
  launcher/bench/option-schema changes and no `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md` edits.

## Acceptance

- New focused Docker UI test (fake service fixture contract from 135) PASS
  twice; affected modeline/display/special tests PASS twice; `make -C
  host-wayland check` (supported `HOST_TEST_JOBS`) PASS once with unrelated
  flake rerun documented; logic-go checks only if shared fixtures/contracts
  touched (coordinate 135).
- PPM/log evidence: `docker` opens/reuses Containers with ID/NAME/IMAGE rows/
  stop icon; details/other pane/back/confirm; refresh/error/loading states;
  split/tab/scale/theme/narrow/windowed/modeline PPMs; stop policy/denials/
  safe logs; no raw secrets/tokens/control bytes; pointer/keymap/A-x/
  describe-key/script hooks; token/path non-leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-136"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-136-docker-ui "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit logic-go production (135 owns
  docker backend; coordinate additive op contract). Respect named ownership
  splits with host cards 128/129/131/133/134/137 if active.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, PPM/log evidence, residual risks.
