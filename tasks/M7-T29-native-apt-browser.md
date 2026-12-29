# M7-T29 — Native Apt browser (Bred `js/apt.mjs` parity)

Status: done (merged to `main` at `8fcac70`; canonical binaries rebuilt; focused Go/host/headless checks pass)
Owner: agent

## Goal

Bring Bred's Apt browser user-visible behavior to native Trich without adding
an Electron dependency: `apt search` prompt/history, Apt Search Result list,
`info` / `info in other pane`, `contents`, `install`/`remove` through fixed
safe command helpers, Apt Contents file open/open-other-pane, Bred keys, and
command-registry entries matching existing surface/role/capability policies.

## Implementation

- **Go service (`logic-go/apt.go`)**: additive host-window `apt` op/capability
  (`search` default, `info`, `contents`, `install`, `remove`) with strict
  term/package validation and structured `invalid_request` reasons
  (`missing_search_term`/`empty_search_term`/`invalid_search_term`/
  `missing_package`/`invalid_package`/`invalid_action`). Fixed argv-only
  helpers (`apt-cache search`, `apt-cache show`, `dpkg --listfiles`,
  `sudo -n apt-get install|remove --yes`), filtered non-secret env, 64 KiB
  output cap, process-group timeout/cancel/shutdown, ANSI/control strip +
  auth-token redaction, `seq++`/publish on success, no view/seq on errors.
  Creates/reuses editable transient `output` views with surfaces
  `apt-search`/`apt-info`/`apt-contents`/`apt-install`/`apt-remove`, titles
  `Apt Search Result: <term>` / `Apt Info: <pkg>` / `Apt Contents: <pkg>` /
  `Apt Install: <pkg>` / `Apt Remove: <pkg>`, point line 0, no echoed `$` line,
  reuse by surface+subject, running duplicate `event_failed`, max 4 jobs,
  current/split placement. `shell-run action:"rerun"` rejects apt views; restore
  keeps only apt surface/generic title with cleared output/command.
- **Host (`host-wayland/host_apt.c/.h` + hooks)**: `apt search` global command
  opens the `Search Apt` prompt panel with persisted `histories["apt search"]`
  (Up/Down/A-p/A-n recall, empty/invalid errors, redacted logs). Bred keys:
  `Enter`/`e` info, `c`/`l` contents, `i` install, `o` info other pane,
  `r` remove, `n`/`p` line nav, `q` bury, `Space`/`Backspace` scroll; Contents
  `Enter`/`o` open current/other-pane via `open-file`. Registry entries:
  `apt search`, `contents`, `info`, `info in other pane`, `install`, `remove`,
  `next line`, `previous line`, `open`, `open in other pane` with
  `apt-search`/`apt-contents`/`apt-view` surface metadata. `apt-search`
  output lines highlight the package-name prefix before ` - ` in theme comment
  color. Safe `host_apt_*` logs omit term/package/path values; `window_request`
  redacts `op=apt` fields; capability denial without host token logs
  `capability_denied`/`host_window_required` + Yell without sending a request.
- **Tests**: `logic-go/apt_test.go` (capability/role matrix, validation, exact
  fake-helper argv + filtered env, reuse/split, timeout/cancel/concurrency,
  sanitization, rerun rejection, restore, canonical stability);
  `host-wayland/tests/232-apt-browser.sh` (real-service headless E2E with fake
  `apt-cache`/`dpkg`/`sudo`: prompt/history persist+recall, empty error,
  keys/actions, other-pane splits, contents file open, registry entries,
  capability denial, dark/light/windowed PPM, token/env non-leak);
  `host_unit_tests.c` apt extractor/prefix/surface checks. Docs updated:
  `logic-go/{PROTOCOL.md,README.md,TEST-COVERAGE.md}`,
  `host-wayland/{README.md,TEST-COVERAGE.md}`.
- **Fixed pre-existing surface matching gap**: `host_command_matches_surface`
  now treats Code-only `skip question or stop` as Code so `C-h k s` on Docker
  resolves `stop container` (fixes canonical `175-docker-ui.sh` in this tree).

## Acceptance / verification

- `make -C logic-go build` PASS; `go test -C logic-go -run TestApt -count=1 .`
  PASS; `go test -C logic-go .` PASS (root 35.0s); `go test -C logic-go
  ./cmd/... ./internal/...` PASS; `logic-go/test.sh --only 2 --jobs 2` PASS
  (410 tests/4 shards; wall 45.0s).
- `make -C host-wayland -j2 trich-host` PASS; host-unit PASS (3953 checks, 0
  failures); `232-apt-browser.sh` PASS (headless Weston, twice).
- Focused host regressions PASS: 088, 138, 155, 175 (after surface-match fix),
  178, 192 (passes standalone), 228, 231, 232. Canonical base-commit failures
  confirmed pre-existing on unmodified `/home/matt/src/trich`: `073` split
  overlay y/height assertion and `126` shell output `timeout_ms=30000` vs `0`.
- `bench/test-coverage.mjs` manifest is stale on base main (lists 221–231
  missing and new 232); lead updates tier manifests/counts at integration.

## Residual risks / gaps

- `sudo -n` is used for non-interactive install/remove (vs Bred bare `sudo
  apt-get`); password-required sudo fails visibly rather than prompting.
- Follow-up fixes: `info in other pane` / `open in other pane` now reuse the
  adjacent next pane (splitting only with one pane), and direct pointer clicks
  activate Apt Search Result package prefixes (`info`) and Apt Contents rows
  (`open`). Covered by 232 pointer/adjacent-pane scenarios.
