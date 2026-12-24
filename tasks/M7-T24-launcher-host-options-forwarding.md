# M7-T24 — Launcher forwards host theme/syntax/windowed options + help/docs

Status: done
Owner: agent

## Goal

`bin/trich` is the owner's one-command launcher, but its host
option allowlist rejects new host options: `--theme dark|light` (M7-T12),
`--no-syntax` (M7-T13), and `--windowed-view` (M7-T22). Forward them with
validation/help/docs/check coverage so the launcher stays the single entry point
for Light Mode command/flag, syntax toggle, and massive-file windowed mode.

## File ownership

Edit only `bin/{trich,trich-check.sh,README.md}` and
append Evidence to this card. Do NOT edit host-wayland/logic-go/syntax-pilot/
m5/root docs/LEDGER/STATUS/PROTOCOL. M7-T22 concurrently edits host-wayland;
never modify its files. Never push.

## Requirements

- `trich` host option parsing: accept `--theme` with required value
  `dark|light` (reject other/missing values with clear usage error before
  spawning/reusing anything), `--no-syntax` flag, `--windowed-view` flag; forward
  in hostArgs; update usage/help host-options list and explain theme commands
  (`A-x light mode`/`A-x dark mode`) and `--no-syntax`/`--windowed-view`.
  Keep existing rejected/launcher-owned options (`--socket`, token, role,
  scenario/state/frame/trace) rejected; no token leak.
- Update `trich-check.sh` (keep all existing sections PASS) with
  forwarding checks using existing headless runtime harness: `--theme light`
  reaches host (`host_theme theme=light source=flag` / light PPM or logs),
  `--no-syntax` reaches host (`host_syntax ... state=disabled` / plain PPM),
  invalid/missing `--theme` rejected before service/host spawn, and
  `--windowed-view` accepted/forwarded. M7-T22 may not be merged when you
  start: add the option/help/static check now, and make the runtime
  `--windowed-view` check conditional/skipped-with-note if the current host
  binary reports it unknown (lead/next rebase will rerun after M7-T22); if
  `trich-host --help`/test shows support, assert `service_window mode=windowed`
  / window logs.
- Update `bin/README.md` launcher options/commands note and status
  for one-command Light Mode/syntax/windowed flags.

## Acceptance

Run `bin/trich --help` and invalid option checks; run
`PATH=/home/matt/tools/m2/go/bin:$PATH bin/trich-check.sh`
ALL PASS; `git diff` scope clean. Report branch+commits, commands/results,
exact behavior/logs for theme/no-syntax/windowed forwarding, files changed,
limitations.

## Evidence

(appended by worker)

Branch `agent/trich-m7t24` (worktree
`/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t24`).
Implementation commit: `4bc644058` (`M7-T24: forward
--theme/--no-syntax/--windowed-view in trich launcher`).

Files changed:

- `bin/trich`: `--theme` validated as `dark|light` in
  `parseArgs` (missing/other value is exit 2 with a clear error before any
  runtime/display/service/host work); `--no-syntax` and `--windowed-view`
  added to host flags and forwarded in `hostArgs`; `--help` host-options list
  documents `--theme dark|light` with `A-x light mode` / `A-x dark mode`,
  `--no-syntax`, and `--windowed-view`. Rejected/launcher-owned options
  (`--socket`, `--token-file`, `--token-env`, `--role`, scenario contract
  flags) remain rejected; token is never read/printed.
- `bin/trich-check.sh`: help asserts new flags and theme
  command note; new sections check `--theme light` (`host_theme
  theme=light source=flag`, `host_status ... theme=light`, light PPM
  background `#fdf6e3`), `--theme` invalid/missing rejection before
  runtime/service spawn and against a live service runtime (rc 2, no reuse,
  service pid unchanged, no runtime dir created), `--no-syntax`
  (`host_syntax ... state=disabled`), `--windowed-view`
  acceptance/forwarding with runtime `service_window mode=windowed` assertion
  when the host advertises the flag, otherwise an explicit `SKIP ... pending
  M7-T22` note proved by the host's own unknown-option error, plus token
  non-leak for the new runs.
- `bin/README.md`: Host options forwarded list, Light Mode/theme
  (`--theme`, `A-x light mode`/`A-x dark mode`), syntax (`--no-syntax`),
  windowed (`--windowed-view`), and check coverage notes.

Commands/results (worktree):

- `bin/trich --help` exits 0 and lists `--theme dark|light`,
  `A-x light mode` / `A-x dark mode`, `--no-syntax`, `--windowed-view`.
- Invalid option checks: `--theme blue` -> exit 2 `trich: invalid value
  for --theme: blue (want dark|light)`; `--theme` (missing) -> exit 2
  `trich: missing value for --theme (want dark|light)`; `--theme
  --no-syntax` -> exit 2 `trich: invalid value for --theme: --no-syntax
  (want dark|light)`; `--socket /tmp/x` still exit 2 `trich: launcher
  owns --socket (got --socket)`; no runtime dir created for the rejected
  `--theme` cases.
- `PATH=/home/matt/tools/m2/go/bin:$PATH bin/trich-check.sh`:
  all 15 existing sections PASS plus new sections PASS; final `check: ALL
  PASS`.
  - `check: PASS --theme light forwarded (host_theme source=flag + light PPM)`
  - `check: PASS --theme invalid/missing rejected before service/host spawn or reuse`
  - `check: PASS --no-syntax forwarded (host_syntax state=disabled)`
  - `check: SKIP --windowed-view runtime service_window mode=windowed assertions pending M7-T22 (launcher accepted and forwarded flag; current host reports unknown option)`
  - `check: PASS --windowed-view accepted/forwarded to host`
  - `check: PASS M7-T24 option forwarding token non-leak`
  - `check: ALL PASS`

Exact forwarding logs (private headless Weston, fresh sessions):

- `--theme light` stdout: `info host_theme theme=light source=flag`;
  `info host_status text="status: (no buffer)" theme=light`; stderr:
  `stage ready ms=4.097 delta=0.003`; PPM 640x240 contains >=1000
  `#fdf6e3` background pixels.
- `--no-syntax` stdout: `info host_syntax lang=plain cache=none spans=0
  ms=0.000 state=ok ...` then `info host_syntax lang=go cache=none spans=0
  ms=0.000 state=disabled lines=8 scanned=0 hits=0 misses=0 dirty=0
  theme=dark`; stderr: `stage ready ms=4.858 delta=0.003`; PPM 640x240.
- `--windowed-view` on current main host (M7-T22 not merged): launcher
  accepted and forwarded it; host exited 2 with stderr `trich: reusing
  service pid=705635 socket=.../sess-syntax/context.sock` then `host: unknown
  or incomplete option: --windowed-view` (proves launcher-to-host
  forwarding; current host `--help` does not list `--windowed-view`).
- Existing sections did not depend on host state; all ran under the script's
  own private headless Weston. Worktree host and Go wrapper binaries were
  built by the check script / wrapper.

Limitations: runtime `--windowed-view` negotiation (`service_window
mode=windowed`) cannot be exercised until M7-T22 merges; the check script
detects host `--help` support and will assert `service_window mode=windowed`
on rerun after M7-T22 (otherwise reports the skip and still proves launcher
acceptance/forwarding). No host-wayland/logic-go/root docs/LEDGER/STATUS/
PROTOCOL/DECISIONS files were touched; never pushed.
