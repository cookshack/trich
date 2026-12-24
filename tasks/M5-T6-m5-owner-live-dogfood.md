# M5-T6 — M5 owner real-display dogfood helper

Status: done
Owner: agent

## Goal

Provide a one-command real-display dogfood helper for the merged M5 cockpit
(analogous to `m4/owner-live.sh`), driving the M5 fixture/workflow on the
owner's real g/h Wayland session with deterministic log/workspace/scale-aware
PPM/token checks and clean teardown. Headless tests still run in the container;
this helper is for the owner to run on the host display session.

## File ownership

Edit only:
- new `m5/owner-live.sh` (plus optional new `m5/owner-live-*` helpers if strictly needed)

Do not edit logic-go, host-wayland, m4, other m5 files, ledger/status/decisions/PROTOCOL/READMEs; the lead integrates those.

## Acceptance

- Executable POSIX sh, requires WAYLAND_DISPLAY + XDG_RUNTIME_DIR socket (clear refusal otherwise), resolves paths relative to script/repo, default output `out/m5-owner-live` (`TRICH_M5_OWNER_OUT` override), cleanup trap leaves no service/weston/host processes.
- Phase 1 attention/diff/quick actions/host prompt/Dir ops+marks+reveal/split; Phase 2 live watcher (`--dir-watch-interval 50`) external create/delete without refresh preserving marks; Phase 3 restore-save/restart/pending/async reattach/post-attach actions + token/restore non-leak.
- Verifies logs, workspace bytes, scale-aware PPM ink/changed-frame evidence, no `response_ok=0`; test PASS under private headless Weston in container + `sh -n`.

## Evidence (2026-12-20)

## Evidence (2026-12-20)

` section to this card with the
  commit hash, commands, PASS summary, and any real-display-only caveats.

## Evidence (2026-12-20)

Implementation commit: `4468bbfee` (`m5/owner-live.sh`, mode 100755).

Commands:

```sh
sh -n m5/owner-live.sh
# private headless Weston (scale 1):
mktemp -d /tmp/opencode/m5t6-verify.XXXXXX  # runtime + TRICH_M5_OWNER_OUT
XDG_RUNTIME_DIR=$T/rt setsid weston --backend=headless-backend.so \
  --socket=wayland-test --use-pixman --no-config --width=1024 --height=640 &
XDG_RUNTIME_DIR=$T/rt WAYLAND_DISPLAY=wayland-test \
  TRICH_M5_OWNER_OUT=$T/out ./m5/owner-live.sh
# same with weston --scale=2: PASS, PPMs 2000x1200 (P6 2000 1200 255)
# refusal checks without WAYLAND_DISPLAY / with missing Wayland socket:
#   exit 2 with clear "run on host's Wayland display session (g/h)" messages
```

Result: `PASS` all phases (~2-3 s) at scale 1 and scale 2:

- Phase 1: attention list/next/prev/focus, quick permission/question
  (`code-answer`/`code-cancel-question`), diff open-file/`code-open` jump/edit/
  save, host `C-x C-f` open-file prompt create/edit/save (typed, Backspace,
  submit), Dir mkdir/create/copy/rename/delete (recursive/empty), marks/
  clear-marks/reveal/split; workspace bytes verified; scale-aware PPM ink and
  changed-frame checks (steps1 + final) passed.
- Phase 2: live watcher create/delete without explicit refresh:
  `entries 5->6 revision 23->25 invalidation=watch marks=parser.go,sub/util.go`,
  then `entries 6->5 revision 25->26 invalidation=watch marks=parser.go,sub/util.go`;
  audit `dir-watch`/`watcher`, positive and negative `external_update` detach,
  Dir key j/k + reveal, PPMs changed/valid.
- Phase 3: restore-save mode 0600 with Code refs/Dir marks/split layout,
  restart with `--opencode-reattach-delay 1000 --opencode-reattach-timeout 5000`,
  pending first frame, async main/subagent attached + attention restored,
  post-attach attention/steer/edit/save + `open-file-new`, workspace bytes
  verified, both tokens absent from all logs/restore/workspace (including after
  quit), lifecycle status `fake-opencode` adapter, socket/token cleanup.
- Cleanup: `sh -n` clean; no live service/host/weston process left; temp
  `out/tmp.<pid>` removed; `-rwxr-xr-x` script committed.

Caveats: verified under private headless Weston (scale 1 and 2) in this
container only; real g/h seat/pointer/touch/frameless/mixed-DPI/manual visual
checks remain owner-owned (documented in the script header checklist). No
production code changes or product bugs found.
