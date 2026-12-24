# 039 — VC/Git integration and commands (C-x v =, diff/status/log)

Status: done 2026-12-24 — merged `7feddfecd` (read-only async VC/Git service ops `vc` info/status/log/diff + `vc-cancel`, argv-only git filtered env bounded process groups timeout/cancel/4-job cap, worktree discovery per 075, branch/HEAD/upstream/dirty/safe remote name, bounded status/log/diff/hunks/actions/truncation/binary/large markers, structured errors/read-only capability denials/no mutation/no seq/restore change; host C-x v prefix commands diff/status/log/refresh/hunk next-prev/open/close with existing Code C-x v preserved, pane-local HostSpecialView VC surface header/footer/hunk nav/open source/click/scroll/pointer/split/max/close, partial dirty-row scene hashing + partial/full PPM parity, redacted script/log output; PROTOCOL/README/TEST-COVERAGE, vc-check stage 57, 138-vc.sh; lead gates: logic-go 57/57 PASS 20.0s, focused 138/099/030/084/086/097/102/119 x2 PASS, full host 82/82 PASS 36.6s unit 101/0; residual read-only mutations unsupported, disk-only diff not unsaved memory text, large repo truncation, lexical symlink path containment)
Priority: p1
Area: VC/Git service + editor/Code surfaces + host commands
Verified against: main `4b8eb60d3` (2026-12-23; 075/033/082/088/089/090/091/094 merged; active 059 WIP `ebbaa6a4b`; active 036 host)
Touches: `logic-go/{vc.go or new,service.go,PROTOCOL.md,*_test.go,*check.mjs}`;
`host-wayland/{host_commands.c,host_prompt*.c,service-client.c,service-client.h,host_render.c,host_input.c,README.md,tests/*.sh,test-keys.sh}`.
Conflicts: **Hard deps:** none. **Hard file conflicts:** active 059 owns logic-go `service.go`/`PROTOCOL.md`/`README.md`/`test.sh` (wait/clear or explicit split for new `vc.go` + additive hooks); active 036 owns host `host_input.c`/`host_render.c`/`host_internal.h`/`wayland-host.c`/host tests/README (wait/clear or explicit split); 048/089/090/091/094 merged baselines. **Doc-only coordination:** host/logic README/test numbering. Keep VC read/process work isolated from render hot path and bounded like shell/man/workspace-search; path-attempt policy 075 is baseline (attempt absolute/`..`/symlink, structured errors); never leak secrets/git credentials or raw file contents. Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Owner feedback / current state

Owner feedback (2026-12-22): "missing all the vc stuff, eg c-x v =".

Native has no VC/Git module or `C-x v` keymap/commands. Electron Bred's VC
experience (`js/vc.mjs`, `ext/code` diff integration) offers:
- `C-x v =` (and related `vc` bindings/commands) to diff the current file or
  buffer against its Git/VC base, view working-tree changes as a diff buffer,
  navigate hunks, and open the original file at the line.
- status/hunk operations (refresh, revert/apply hunks, commit/log/blame where
  supported by Trich), currently absent natively. Native only has generic
  Code tool-diff rows and editor `diff` mode rendering, with no Git worktree
  discovery, `git diff`, branch/status model, or VC command registry entries.

Truth for VC is the filesystem/worktree (via `git` subprocess, D19 style:
external state is filesystem/process truth, not Electron UI parity). Keep
async/bounded execution (no filesystem/git scanning on render/redraw hot path),
structured errors/no mutation for read-only/role/conflict, and capability-token
non-leak.

## Requirements

- Add a bounded async Go VC service/module (new file or files) with an
  explicit protocol operation set (document in `PROTOCOL.md`):
  - repository/worktree discovery for the current file/buffer or workspace
    root (bounded control-byte validation; per owner direction 075 attempt
    absolute/`..`/symlink paths without app-level workspace-confinement
    rejection, surfacing normal structured OS/git errors when denied; reject
    non-git gracefully with structured `not_repository`/`unsupported`),
    branch/HEAD/upstream/dirty summary,
    optional configured remote name without URLs or credential material.
  - `C-x v =` diff-current: compute a bounded unified diff of the active
    file/working tree against HEAD/index (and staged/unstaged modes as
    Trich/VC needs), return hunks with old/new ranges, line text, and actions
    to open original/current line in an editor pane. Reuse the existing diff
    row/line rendering model where possible; prefer a real external/structured
    VC diff view or documented editor diff-mode integration, not a fake text
    buffer that breaks marks/editability assumptions.
  - status (branch + changed files with staged/unstaged/untracked/conflicted
    state), log (bounded commit summary), and hunk-level actions if supported
    by the chosen roadmap (at minimum read-only navigation/diff/open; avoid
    mutating Git state without explicit user confirmation and drag/focus
    safety checks).
  - Async job/timeout/cancel/stale id pattern matching `man`/workspace-search:
    caps on output bytes/lines/files, cwd/path validation per 075 (no app-level
    workspace-confinement rejection), no shell interpolation (argv exec), no
    secrets in logs/errors; read-only role rejects mutations
    with structured errors; stale base_seq no-ops.
- Host integration:
  - Register `C-x v` prefix commands in the command registry (service/core,
    editable/Dir/Code as appropriate): `C-x v =` diff-current, status, log,
    refresh, next/prev hunk, open file/hunk, cancel/close; `C-h k C-x v =`
    describe-key, profile binding overrides, A-x and script hooks describe the
    same commands. Do not collide with existing cua keys/usages.
  - Render/bind the VC surface with clean visible status/title (`VC: ...` or
    diff title), hunk navigation (n/p or documented keys), Enter/open line to
    source, scroll/click hit-testing, pointer cursor/actions, light/dark/scale
    and partial redraw/PPM parity. Keep editor editing keys intact when not in
    a VC view; if VC opens in a split/pane, preserve pane focus/close/split
    behavior and canonical `.state/.frame/.trace` contracts.
  - Prompt/errors human-readable (no raw `Host prompt [kind]` debug prefix),
    bounded/escaped text, token/url redaction, non-git and binary/large-file
    behavior documented and safe (bounded diff, truncation markers).
- Tests:
  - Go unit/check: git fixture repos (clean/modified/staged/untracked/conflicted
    or deleted/renamed, binary/non-git/no-HEAD/empty repo, nested dir,
    outside-work/absolute/`..`/symlink path attempts per 075, timeout/cancel/
    stale, caps, read-only refusal, no secret/URL leak, concurrent requests
    serialized).
  - Host headless Weston: `C-x v =` from an editable buffer opens bounded diff
    with hunks, navigation/open-line returns/jumps to source, status/log roles,
    command registry/describe-key/profile/A-x/script, pointer/scroll/PPM/theme/
    scale/partial parity, safe logs/token non-leak, non-git/error UX.
  - Update README, PROTOCOL.md, tests/runner list and any scenario fixtures.

## Acceptance

- `logic-go/test.sh` passes; `make -C host-wayland
  check` passes once (focused VC scripts twice for new/flaky assertions;
  include `099-globalkeys`, `030-unified`, `084`, prompt/clean/safe tests).
- Report branch, commit hash, exact commands/results, PPM/log evidence, git
  version/command args used, mutation policy and residual limitations.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-039"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-039-vc "$WT" main`
  (reuse/reset it if it already exists). Read 075's path-policy rules first;
  do not reintroduce app-level workspace confinement.
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual risks.
