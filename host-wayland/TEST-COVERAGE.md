# Host-wayland test coverage matrix (todo 089)
Baseline main `f43c8e240` had **66 feature scripts** (`tests/010..129`) and **4 top-level suites** (`test-clipboard.sh`, `test-saveas.sh`, `test-editops.sh`, `test-keys.sh`) = 70 scripts. Every baseline assertion is preserved in the full tier.
- New feature cases: `005-host-inprocess.sh` (direct in-process C harness + native `ppm-check` self-check) and `006-fixture-selftest.sh` (persistent fixture reset/cleanup/failure/private-Weston/parity self-check).
- `test-editops.sh` is split for scheduling/failure attribution into `test-editops-legacy.sh` and `test-editops-windowed.sh`; running `./test-editops.sh` directly still runs both modes in parallel (`TRICH_EDITOPS_MODE=both`). The runner `--with-toplevel` selection therefore has 5 scheduled cases covering the 4 original top-level suites.
- Full tier (`tests/run.sh --with-toplevel`) selects **86 cases**: 81 feature + 5 top-level, 0 skipped. Fast tier (`--fast`, or `--fast --with-toplevel`) selects **76 feature** (+5 top-level) and explicitly skips 3 tagged full-only stress/soak cases (`077`, `078`, `101`).
- Full tier retains all real-Wayland E2E and canonical PPM/scenario checks; `005` adds direct in-process coverage for pure helpers without removing their E2E assertions. `100%` of baseline scripts remain mapped below.

## Feature scripts (`tests/[0-9]*.sh`)

| Case | Tier | Class | Coverage / mapping |
|---|---|---|---|
| `005-host-inprocess.sh` | fast + full | in-process C harness | In-process/direct host harness + native PPM helper self-check (todo 089).; Pure logic/parser/metrics helpers (command canon, display widths/offsets/tab titles/gutter, path policy, man query parser, quit/yesno/close-buffer, JSON escaping, axis names, write_ppm bytes) + ppm-check self-check. Mirrors E2E assertions kept in 073/075/088/089/095/097/104/111/129. |
| `006-fixture-selftest.sh` | fast + full | fixture self-check | the runner's shared headless Weston, resets fresh work/runtime/token/steps; Persistent shared-Weston fixture: fresh work/runtime/token/steps resets, no cross-scenario leakage, aborted-host/service-kill recovery, private-Weston fallback, canonical open-edit-save state/frame/trace/PPM parity, no stray service. |
| `010-core-host.sh` | fast + full | E2E real-Wayland | 1. Legacy --exit-after-ready/--ppm path, now rendering the scratch core buffer. |
| `020-service-client.sh` | fast + full | E2E real-Wayland | 3. M3-T3 Wayland host as a client of an existing Go context socket: |
| `030-unified.sh` | fast + full | E2E real-Wayland | 4. M3-T6 unified surfaces/layout model: fixture opencode Code + subagent |
| `040-restore.sh` | fast + full | E2E real-Wayland | 5. M3-T5 restore/reattach: save a context restore file with Code main+subagent |
| `050-m5.sh` | fast + full | E2E real-Wayland | 6. M5-T3 host cockpit UX: attention focus, Code quick actions, host transient |
| `060-m6-dir.sh` | fast + full | E2E real-Wayland | 7. M6-T3 host Dir filter/sort interactive UX: parse/log/render listing |
| `061-m6-code.sh` | fast + full | E2E real-Wayland | 8. M6-T2 host new Code session UX: window-owned `code-new` transient prompt |
| `062-m6-session-attention.sh` | fast + full | E2E real-Wayland | 11. M6-T20 host Code session switcher: service-client domain.sessions |
| `070-m7-touch.sh` | fast + full | E2E real-Wayland | M7-T1 touchpad/high-resolution pointer axis regression under headless Weston: |
| `071-m7-openfile-zoom.sh` | fast + full | E2E real-Wayland | M7-T2 service-mode C-x C-f consistency under headless Weston: Code and |
| `072-m7-dir-keys.sh` | fast + full | E2E real-Wayland | M7-T5 host Dir keymap alignment with Electron Bred Dir/View bindings plus |
| `073-m7-commands.sh` | fast + full | E2E real-Wayland | M7-T14 host command registry + A-x execute overlay under headless Weston. |
| `074-m7-panes.sh` | fast + full | E2E real-Wayland | M7-T10 host pane close/max keys + Electron split orientation/terms + Dir |
| `075-m7-theme.sh` | fast + full | E2E real-Wayland | M7-T12 host light/dark theme: palette table, --theme flag (core+service), |
| `076-m7-syntax.sh` | fast + full | E2E real-Wayland | M7-T13 host token-span renderer + bounded lexical syntax fallback: core |
| `077-m7-windowed.sh` | full only (`# fast: 0`) | E2E stress/soak | M7-T22 host windowed view consumption (opt-in --windowed-view) + legacy; Windowed-view + 1MiB/10MiB shared-service stress; full tier only (fast:0). |
| `078-m7-tree-sitter.sh` | full only (`# fast: 0`) | E2E stress/soak (serial:1) | M7-T18 tree-sitter host integration (host_bridge + libtrich_syntax.a):; Tree-sitter host integration, 10MiB async first-frame latency/RSS/timing gates, service stale/cancel/recolor; full tier only (fast:0, serial). |
| `080-m8-feedback-close.sh` | fast + full | E2E real-Wayland | Host feedback acceptance pass: |
| `081-m8-command-filter.sh` | fast + full | E2E real-Wayland | M8-T18 focused-surface/mode command filtering for A-x/M-x execute overlay. |
| `082-m8-touch-scroll.sh` | fast + full | E2E real-Wayland | M8-T17 touchpad smooth accumulation + kinetic fling under headless Weston: |
| `083-m8-window-state.sh` | fast + full | E2E real-Wayland | M8-T19 window state bridge and maximized/fullscreen flags. |
| `084-m8-describe-ui.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `085-profile-config.sh` | fast + full | E2E real-Wayland | Host consumes trich-init/v1 profile config: places/personal go commands |
| `086-open-prompts.sh` | fast + full | E2E real-Wayland | 10. Host open-file/open-dir prompt completion, directory listing |
| `087-workspace-search.sh` | fast + full | E2E real-Wayland | Native host workspace-search UI (async read-only workspace-search + |
| `088-man.sh` | fast + full | E2E real-Wayland | Native host man page buffer (read-only async man + man-cancel) under headless |
| `089-dir-ops.sh` | fast + full | E2E real-Wayland | Host Dir service operations under headless Weston: hidden/backup visibility |
| `090-edit-keys.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `091-core-editor.sh` | fast + full | E2E real-Wayland | Native core-buffer horizontal scroll + auto-reveal (keys through core slice). |
| `092-modind-cg.sh` | fast + full | E2E real-Wayland | Core: clean/modified/undo logs and topbar stays plain status text (no icon/[+]). |
| `093-gutter.sh` | fast + full | E2E real-Wayland | Native Trich-like editor line-number gutter: core and service editable panes. |
| `094-cursor.sh` | fast + full | E2E real-Wayland | Pointer cursor kind selection + theme sizing/scale probes: |
| `095-buffers-modehelp.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `096-samples-list-nav.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `097-yn-prompt.sh` | fast + full | E2E real-Wayland | 21. Native y/n confirmation inline prompt: Dir delete prompt renders as a Trich-like pane-top inline band (buttons adjacent after message, 1.4x message font, bounded truncation, pointer/key/light/PPM/token). |
| `098-startup-latency.sh` | fast + full | E2E real-Wayland | Focused startup latency + lazy/parallel cursor/gsettings benchmark: |
| `099-globalkeys.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `100-shrug.sh` | fast + full | E2E real-Wayland | Electron Bred shows U.shrug in the minibuffer/status when a complete key |
| `101-messages.sh` | full only (`# fast: 0`) | E2E + timeout soak | Host feedback: Trich-like host say/yell messages, pane-local Messages special; Say/yell/messages/special view/direct Code/PPM/redaction plus 5.6s real-time hot-message timeout soak; full tier only (fast:0). |
| `102-clean-ui.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `103-code-config.sh` | fast + full | E2E real-Wayland | 103. Code agent/model selection and status: code-config script hook, |
| `103-newline-indent.sh` | fast + full | E2E real-Wayland | Enter/newline editing parity: command registry/A-x/describe-key/profile, |
| `104-about-describe-command.sh` | fast + full | E2E real-Wayland | M8-T24 About help buffer (C-h a / C-h C-a / about) and Describe Cmd |
| `105-file-change-guard.sh` | fast + full | E2E real-Wayland | 104. External file-change detection, modified-on-disk indicator, and save |
| `106-add-tab.sh` | fast + full | E2E real-Wayland | 106. Add tab (C-t / add tab): legacy + windowed host coverage for duplicate |
| `107-pane-edges.sh` | fast + full | E2E real-Wayland | Top/bottom of pane (A-, / A-.): service editable legacy/windowed, core |
| `108-mouse-selection.sh` | fast + full | E2E real-Wayland | 108. Mouse text selection in editable core and service (legacy + windowed): |
| `109-dabbrev-complete.sh` | fast + full | E2E real-Wayland | Local dabbrev completion A-/ / complete: command registry/A-x/describe-key, |
| `110-interactive-latency.sh` | fast + full | E2E real-Wayland | 110: additive interactive latency recorder (--latency-samples) and |
| `111-code-prompt-history.sh` | fast + full | E2E real-Wayland | 111. Code prompt/steer editing parity and prompt history: |
| `112-code-click-rows.sh` | fast + full | E2E real-Wayland | 112. Code transcript pointer rows/actions: |
| `113-render-hotpath.sh` | fast + full | E2E real-Wayland | 113: renderer hot path (todo 010) — optimized default build, bounded |
| `114-open-line-dir.sh` | fast + full | E2E real-Wayland | Electron keymap parity: C-x o open line + C-x d/C-x C-d open directory. |
| `115-overlay-clicks.sh` | fast + full | E2E real-Wayland | 115. Prompt overlays/pickers and Man link pointer interactions: |
| `116-assist-sidebar.sh` | fast + full | E2E real-Wayland | 116. Assist sidebar shell + contextual summary (todo 026): command registry |
| `117-dir-windowed.sh` | fast + full | E2E real-Wayland | Windowed v2 Dir listing coverage: bounded listing.entries aligned to the |
| `118-input-pipeline.sh` | fast + full | E2E real-Wayland | 118: ordered non-blocking interactive input pipeline + conflict retry policy: |
| `119-safe-quit.sh` | fast + full | E2E real-Wayland | 119. Safe quit/restart/close guard (todo 023): clean immediate quit, dirty |
| `120-assist-extras.sh` | fast + full | E2E real-Wayland | 120. Assist sidebar mode extras and clickable navigation (todo 027): |
| `121-pane-resize.sh` | fast + full | E2E real-Wayland | 121. Resizable split panes/frames (todo 022): divider hit-test + drag in |
| `122-frame-pacing.sh` | fast + full | E2E real-Wayland | 122: frame-pacing pipeline (todo 030). Up to two frame callbacks may be in |
| `123-option-scope.sh` | fast + full | E2E real-Wayland | Host E2E scenario script |
| `126-shell-compile.sh` | fast + full | E2E wrapper | Host E2E scenario script; Runs top-level test-shell-compile.sh; own private Weston/runtime/socket; parallel-safe. |
| `127-shell-errors.sh` | fast + full | E2E wrapper | Host E2E scenario script; Runs top-level test-shell-errors.sh; own private Weston/runtime/socket; parallel-safe. |
| `128-shell-runline.sh` | fast + full | E2E wrapper | Host E2E scenario script; Runs top-level test-runline.sh; own private Weston/runtime/socket; parallel-safe. |
| `129-code-mounts.sh` | fast + full | E2E real-Wayland | 129: Code-new per-buffer container mount checklist (todo 048): code-mounts |

| `136-goto-picker.sh` | fast + full | E2E real-Wayland | todo 066 goto-definition multi-candidate picker: single direct open with legacy logs, ambiguous overlay rows/selection/keys/script/pointer activation, Esc/C-g cancel no mutation, PPM overlay/selection/open/cancel evidence, safe relative logs and token/secret non-leak. |
| `138-vc.sh` | fast + full | E2E real-Wayland | todo 039 VC/Git viewer: C-x v prefix commands/registry/A-x/describe-key/profile/script, async diff/status/log/info, hunks/scroll/click/pointer/open-source, refresh/close/cancel, non-git UX, timeout/cancel/stale, light/dark/scale, partial/full PPM parity, safe logs/token/URL/line non-leak. |
| `139-prompt-editors.sh` | fast + full | E2E real-Wayland | todo 087 real-editor prompts: transient slice-core-backed prompt editor keymap (mark/region copy/cut/yank, kill-ring coalescing/yank-roll, undo/redo, word delete/motion/case, transpose, quoted/UTF-8 insert) across shell/compile and other prompt kinds; history/completion/execute/picker/confirm precedence; pending-prefix/profile/service non-leak; clipboard normalization; mutation/log/token/secret/window-state/PPM checks. |
| `140-assist-vc.sh` | fast + full | E2E real-Wayland | todo 040 Assist sidebar VC/Git branch context + bottom Dir footer: cached async 039 vc info snapshot (no host git/synchronous subprocess), branch/head/dirty/detached/unborn/non-git/not-loaded states, focus/nested-repo updates, explicit assist refresh + save-induced dirty update, VC viewer info/status/log mirroring, clickable vc-status/vc-log row actions, headingless Dir footer last across editable/Dir/Code/Man/About modes with file/listing/workspace/cwd scopes and bounded path display, small-window scroll reachability, footer/VC pointer cursor/click consistency, light/dark/scale PPMs, bounded safe logs and token/remote-URL/branch/content non-leak. |
| `143-process-detail-actions.sh` | fast + full | E2E real-Wayland | todo 063 top row detail overlay and owner-approved safe actions: bounded detail overlay open/close/scroll/refresh/vanished PPMs, host-local copy PID/detail via clipboard without confirmation/service mutation, y/n/Cancel confirmation (No/Cancel no-op) for own-instance focus-session and open-log, own bounded redacted log overlay open/scroll/close/cancel, out-of-scope row denial, stale selection-change confirm no-op, no destructive top commands, socket capability/role denial matrix and secret/token/log-content non-leak in host/service logs/PPMs. |
| `142-markdown-viewer.sh` | fast + full | E2E real-Wayland | todo 076 native rendered Markdown viewer: samples Dir Enter renders read-only Rich view / e edits saves / rich/view renders editable, Dir e editable vs Enter render, read-only typing/undo/save noops, link/anchor/external xdg-open argv safety, relative markdown/editable target open + escape/missing errors, command list/describe-key/profile binding, pointer link hit-test/body noop/anchor jump, light/dark/scale=2 PPM + partial redraw, split/tab/pane/close/multi-view, binary/oversized/unclosed-fence fallbacks, restore path-only re-render/updated/missing fallback, samples alias/secret/token/absolute-path non-leak. |
| `160-display-buffer-keys.sh` | fast + full | E2E real-Wayland | todo 125 uniform display/view-buffer loose standard: q bury / Space page down / Backspace page up across top main table (bounded, header-aware, cursor/filter/sort preserved, safe host_processes_scroll logs), Dir, Markdown, VC, Man, output, Samples, Options, Buffers, Describe Buffer, About, Describe Command, Messages; single-buffer top q no-op, overlay/y-n/prompt/editable precedence, describe-key mapping, dark/light PPM/step evidence, token/secret non-leak. |
| `155-color-themes.sh` | fast + full | E2E real-Wayland | todo 124 named color themes + modern palette family: shared UI/lexical/tree-sitter palette registry/metadata, --theme legacy aliases/named variants/unknown rejection, script/A-x family/polarity/cycle switching + command filter, Options core.theme.palette/core.theme.mode toggle+redraw/bridge, profile/global palette precedence + --theme override, per-session isolation, logs/status/bridge compatibility, --no-syntax, modern-dark/light PPM probes for editor/Dir/Code/Man/Markdown/VC/top/Assist/tab-top bar/prompt-overlay/panes, token non-leak. |

## Top-level suite cases (`--with-toplevel`)

| Case | Tier | Class | Coverage / mapping |
|---|---|---|---|
| `test-clipboard.sh` | fast + full (`--with-toplevel`) | E2E real-Wayland | Clipboard/PRIMARY/kill-ring/raw-key selection coverage (standalone top-level script). |
| `test-saveas.sh` | fast + full (`--with-toplevel`) | E2E real-Wayland | Save-as/new/overwrite/revert/path-safety/Code/Dir coverage (standalone top-level script). |
| `test-editops-legacy.sh` | fast + full (`--with-toplevel`) | E2E real-Wayland (split case) | Independent runner case for test-editops.sh legacy mode; all phase1-7 edit/comment/trim/hscroll/wide/PPM/security assertions preserved. |
| `test-editops-windowed.sh` | fast + full (`--with-toplevel`) | E2E real-Wayland (split case) | Independent runner case for test-editops.sh windowed mode; same assertions as legacy with --windowed-view. |
| `test-keys.sh` | fast + full (`--with-toplevel`) | E2E real-Wayland | Live xkb/rawkey, modifier, goto-line, Dir/open-file, describe/command, profile coverage. |

## Assertion-preservation and test-only robustness notes

- No baseline assertion, canonical PPM/state/frame/trace check, or service/scenario contract was removed or weakened. Changed test-only robustness points:
  - `tests/129-code-mounts.sh`: async fake-supervisor `ensure` log lines are compared as an unordered set of mount sets (both explicit selected-mount arrays still required).
  - `test-shell-errors.sh`: compile completion metadata may land on the submit step or `shell-wait` step depending on scheduler timing (same metadata regex/status assertions preserved).
  - `test-editops.sh`: samples watcher restore waits for `file_watch` count to remain stable before the next host script, avoiding a delayed watcher seq conflict under parallel load.
  - Readiness/cleanup polling sleeps shortened from 0.1s to 0.02s with loop bounds scaled 5x to keep the same bounded timeouts.
  - `test-shell-errors.sh` comment/metadata assertion accepts step 4/5 timing while keeping the same service output metadata check.
  - `test-editops` `/tmp` step/PPM assertions and all canonical PPM checks unchanged.
  - `tests/061-m6-code.sh` prompt edit sequence now uses `A-Backspace` for
    previous-word deletion (the real editor binding); `C-w` is region cut in
    real-editor prompts (todo 087), covering the same resulting prompt text.
- `# serial: 1` remains on `078-m7-tree-sitter.sh` (CPU/10MiB timing stress). `126/127/128` no longer serialize: each runs its own top-level script with private Weston/runtime/socket and passed concurrent repeat stress.

## Fast/full classification summary

1. **In-process/direct C harness:** `005` (pure helpers/parser/metrics/PPM writer + `ppm-check`), `006` fixture self-check (uses one host process for fixture scenarios and one canonical scenario reset pair).
2. **Real-Wayland host E2E:** all other feature scripts and the 5 top-level cases (legacy scenario/core/service/Code/Dir/prompts/special views/render/cache/input/PPM), scheduled on the runner's shared per-shard headless Weston with private per-script runtime/service/temp state and private-Weston fallback (`TRICH_HOST_TEST_PRIVATE_WESTON=1` or missing socket).
3. **Stress/soak full-only (`# fast: 0`):** `077` windowed large-view stress, `078` tree-sitter 10MiB/timing stress (`# serial: 1`), `101` 5.6s real-time message-timeout soak. Full tier still runs all three explicitly; no silent skips.
