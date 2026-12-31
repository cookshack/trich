# Host-wayland test coverage matrix

Current coverage for main `303548e` (includes read-only full-output spool/PTY/ANSI
shell/compile views, todo 160 native right-click context menu `184-context-menu.sh`,
todo 153 pointer cursor reset `188-pointer-cursor-reset.sh`, test 163
top-options-polish, test 164 symbol-polish overlay UX, todo 064 top-bench and
todo 070 symbol bench, recovered 154 per-buffer-current-dir coverage, test 162
profile-go-cwd and active-cwd target resolution, per-pane modelines through
todo 127/fix161, 126, 120/121 follow-ups, 125 display-buffer keys, and 112
phase-A manifest). Counts match committed `bench/test-tiers.json`; parity is
verified by `node bench/test-coverage.mjs`, and the generated tier matrix is
`bench/TEST-TIERS.md` (todo 112 owns that file/manifest).

## Current counts

| Component | Full | Fast worker subset |
|---|---:|---:|
| host-wayland feature scripts (`tests/[0-9]*.sh`) | 154 | 150 |
| host-wayland top-level scheduled cases (`--with-toplevel`) | 5 | 0 |
| logic-go stages (`logic-go/test.sh`) | 61 | 27 |
| m5/check stages (`m5/check.mjs`) | 11 | 4 |
| **total mapped entries** | **231** | **181** |

- Full host tier (`host-wayland/tests/run.sh --with-toplevel`) selects **159**
  cases: 154 feature + 5 top-level, 0 skipped. The full orchestrator includes
  top-level host cases (`all_with_toplevel`); m5's `logic-go-test` and
  `host-wayland-check` are replaced by the top-level logic-go/host-wayland
  stages so full runs do not duplicate them.
- Fast host tier (`host-wayland/tests/run.sh --fast`) selects **150 feature
  scripts** and explicitly skips 4 full-only stress/soak scripts tagged
  `# fast: 0`: `077-m7-windowed.sh`, `078-m7-tree-sitter.sh`,
  `101-messages.sh`, and `186-spell-word-at-point.sh`. `bench/test-tiers.json` sets `host.fast_with_toplevel:
  false`, so the fast host selection includes 0 top-level cases; the full host
  tier runs all 5. `make check-fast` is the feature-only fast subset. There are
  no silent skips: selected/skipped counts and names are printed.
- logic-go has 61 stages (27 fast); m5/check has 11 stages (4 fast). Total
  mapped entries are **232 full / 182 fast**.
- Coverage parity: counts above include `213`-`220` and `223` (including
  `220-code-instructions-fold.sh` and `223-calendar.sh`) matching
  `bench/test-tiers.json` (`full=232`, `fast=182`, host `151/160`, logic
  `27/61`, m5 `4/11`); `node bench/test-coverage.mjs`
  passes.

### Runner defaults (todo 113)

- Direct `tests/run.sh` default is `--jobs auto = min(nproc,4)`, `--timeout
  120`; env overrides `TRICH_HOST_TEST_JOBS`, `TRICH_HOST_TEST_TIMEOUT`,
  `TRICH_HOST_TEST_JSON`, `TRICH_HOST_TEST_LOG_DIR`. Explicit `--jobs N` and
  env values override auto (`--jobs 1` is serial). Todo 113 lowered the auto
  cap from `min(nproc,8)` to `min(nproc,4)` after timing-sensitive host
  scripts (`088-man.sh`, `113-render-hotpath.sh`, `118-input-pipeline.sh`)
  flaked under 8-way concurrency plus sibling load while bounded jobs passed;
  no assertions or timing bounds were relaxed and there are no hidden retries.
  Under load prefer `HOST_TEST_JOBS=2`–`3` or `bench/test-gate.mjs --full`
  (single outer heavy lock, explicit bounded jobs).
- The runner starts one shared headless Weston per invocation under
  `$LOG_DIR/wl`; feature scripts reuse it with private per-script
  runtime/socket/PIDs and fall back to private Weston when absent. Top-level
  and split cases keep a fresh private Weston per case. `078` remains
  `# serial: 1` (CPU/memory-heavy 10MiB tree-sitter/timing gates);
  `126/127/128` are not serialized (each runs its own top-level script with
  private Weston/runtime/socket). Full feature and `--with-toplevel` runs take
  the single outer heavy lock (`TRICH_HEAVY_LOCK_HELD=1` inherited);
  `--list`/`--only` focused runs stay lock-free.
- `--with-toplevel` schedules the 5 manifest cases: `test-clipboard.sh`,
  `test-saveas.sh`, `test-editops-legacy.sh`, `test-editops-windowed.sh`, and
  `test-keys.sh`. `test-editops.sh` remains standalone and runs both modes
  (`TRICH_EDITOPS_MODE=both`). Top-level `test-shell-compile.sh`,
  `test-shell-errors.sh`, and `test-runline.sh` are invoked through scheduled
  feature wrappers `126`, `127`, and `128` rather than listed separately in
  `toplevel_scripts`. `test-headless.sh`, `test-buffer-keys.sh`, and
  `test-syntax-host.sh` are standalone/direct scripts, not separately
  manifest-scheduled cases.

### Completeness note

- All `136` current feature scripts are listed below, including recovered
  `154-buffer-cwd.sh` (todo 106 host-fixtures recovery), todo 064
  `163-top-options-polish.sh`, todo 070 `164-symbol-polish.sh`,
  `165-code-profile-defaults.sh` (profile Code provider/model/variant
  defaults for new sessions), todo 133 `166-modified-on-disk-popup.sh`, and todo 138 `167-prompt-panel.sh`;
  the `144`–`169` series is continuous (`169` todo 142); `171-close-all-buffers.sh` is todo 141;
  `174-cancelled-quit-close-buffer.sh` is todo 146; `175-docker-ui.sh` is todo 136 host Docker Containers/Details UI.
  `176-assist-spacing-headers.sh` is todo 148; `177-active-line-color.sh` is todo 128;
  `178-describe-key-ascii.sh` is todo 131 Describe Key/ASCII coverage;
  `179-clear-on-input.sh` is todo 134 clear-on-input status; `180-ruler-guide.sh` is todo 137 ruler;
  `181-first-line-mode.sh` is todo 149 first-line mode detection;
  `182-dir-pane-edges.sh` is todo 158 Dir top/bottom pane-edge coverage.
  `179-clear-on-input.sh` is todo 134 clear-on-input status; `181-first-line-mode.sh` is todo 149 first-line mode detection; `186-spell-word-at-point.sh` is todo 151 offline spell check word at point/prompt/click parity.
- `163-top-options-polish.sh` covers the todo 064 top options/polish work:
  top.* option schema rows/layers, Options overlay display/toggle/set/delete/
  reset with validation, bounded persisted filter prompt history, expanded top sort
  commands/chords, dynamic header geometry, theme/font zoom, pending/prompt
  precedence and secret/token non-leak.
- `164-symbol-polish.sh` covers native host symbol overlay polish: UTF-8
  rune-boundary truncation, pointer/keyboard click parity, in-flight message
  and references timeout handling, light-font/zoomed PPMs, clean logs and
  token/path non-leak.
- `165-code-profile-defaults.sh` covers profile/global Code
  `code.provider.agent`/`code.model.agent`/`code.variant.agent`/`code.agent`/
  `code.thinking` options seeding new-session defaults (with untouched
  no-option hosts preserving the agent-only create request).
- `249-code-default-options.sh` covers per-buffer Code agent/model/thinking
  isolation (new buffers use option defaults even in the same directory after
  in-buffer switches), global default picker commands
  `set global code model`/`set global code agent`, `toggle global code
  thinking`, Options overlay global-scope code.thinking enum and code model
  row picker activation/cancel, live default updates, and persistent
  `option_changes` bridge output.
- `250-option-string-edit.sh` covers Options overlay plain string editing:
  Enter/e prefilled option-edit prompt, prompt C-u universal argument (no clear) + C-a C-k clear + typed submit into profile
  and global target layers with prefilled current-layer value, Enter submit
  persistence through `option_changes`, Escape cancel no mutation, `e` edit on
  string rows, sensitive option activation/edit refusal without prompt or value
  logs, secret non-leak, and options_edit/options_set log evidence.
- `166-modified-on-disk-popup.sh` covers the todo 133 host modified-on-disk
  popup overlay for editable and rendered Markdown panes: show/hide/log/PPM
  geometry, pointer precedence/buttons/scale clipping, Revert/Overwrite
  safety, Markdown Revert/Reload no-write + denied/clean/from-buffer, hidden
  no-tab top bar, partial/full redraw parity and safe logs.

## Feature scripts (`tests/[0-9]*.sh`)

All 108 scheduled feature scripts are listed. Tier `fast + full` means selected
by both full and `--fast`; `full only (# fast: 0)` means skipped only by
`--fast`.

| Case | Tier | Class | Coverage / mapping |
|---|---|---|---|
| `005-host-inprocess.sh` | fast + full | in-process C harness | In-process/direct host harness + native `ppm-check` self-check (todo 089): pure command/display/gutter/path/man/quit/yesno/close-buffer/JSON/axis/PPM helpers without Weston; mirrors E2E assertions kept in 073/075/088/089/095/097/104/111/129. |
| `006-fixture-selftest.sh` | fast + full | fixture self-check | Persistent shared-Weston fixture: fresh work/runtime/token/steps resets, no cross-scenario leakage, aborted-host/service-kill recovery, private-Weston fallback, canonical open-edit-save state/frame/trace/PPM parity, no stray service. |
| `010-core-host.sh` | fast + full | E2E real-Wayland | Legacy `--exit-after-ready`/`--ppm` path rendering the scratch core buffer. |
| `020-service-client.sh` | fast + full | E2E real-Wayland | M3-T3 Wayland host as a client of an existing Go context socket: attach/render structured view, resize/window event, live agent edits visible and after reattach, detach survival, token/role denial, conflict no-op, lifecycle quit cleanup. |
| `030-unified.sh` | fast + full | E2E real-Wayland | M3-T6 unified surfaces/layout: fixture opencode Code + subagent external views, file jump/edit/search/save/split, Code permission op, return to Code, Dir listing navigation/open/edit/refresh with external changes. |
| `040-restore.sh` | fast + full | E2E real-Wayland | M3-T5 restore/reattach: restore file with Code main+subagent and editable split, stop/restart service with surviving fixture, first frame with pending async Code reattach, reattach/steer/edit/search/save, detach survival, token non-leak. |
| `050-m5.sh` | fast + full | E2E real-Wayland | M5-T3 host cockpit UX: attention focus, Code quick actions, host transient prompts, Dir keys/script file ops/marks/reveal, live Dir watcher, PPM step/final ink and changed-frame evidence. |
| `060-m6-dir.sh` | fast + full | E2E real-Wayland | M6-T3 Dir filter/sort UX: listing sort/filter parse/log/render, `F` `dir-filter` prompt preload/edit/Backspace/Enter/empty-clear/Escape, `s s`/`s n` chords and `dir filter`/`dir sort` script commands, no area tab bar/icon/tab selection (`host_dir_tab`/`op=tab` absent). |
| `061-m6-code.sh` | fast + full | E2E real-Wayland | M6-T2 new Code session UX: window-owned `code-new` prompt via uppercase `N` in an existing Code buffer (lowercase `n` no-op outside Code, `A-g n` attention next, `C-x n` unbound, command no-op outside Code)/script, empty-title service default, cancel no-request, `code-session` create with window audit/base_seq, focused/rendered new Code view/title/domain session, optional code-prompt, unchanged workspace/restore, PPM/token non-leak. |
| `062-m6-session-attention.sh` | fast + full | E2E real-Wayland | M6-T20 Code session switcher: `domain.sessions` parsing (id/session/session_id/title/agent/lane/view/status), `C-x j/k` cycle and `C-x l` numeric/id/title picker with cursor editing/Escape/stale no-op, script hooks, focus request `base_seq`/window audit, stale conflict no-op, active rendering/PPM; M6-T21 attention overview regular builtin buffer open/create/reuse/scroll/q bury/Escape close/select/activate/A-g n next/C-x n/C-x > unbound/empty/stale conflict + top-bar attention icon click/no `[attention]` echo marker/PPM/token. |
| `070-m7-touch.sh` | fast + full | E2E real-Wayland | M7-T1 touchpad/high-resolution pointer axis regression: full `wl_pointer` listener, fractional accumulation, discrete/value120, horizontal safety, burst clamp/coalescing, service pane scroll/PPM shift, service survival, token non-leak. |
| `071-m7-openfile-zoom.sh` | fast + full | E2E real-Wayland | M7-T2 service-mode `C-x C-f` consistency across Code and editable focused surfaces: host open-file prompt (never core minibuffer), create/open focuses editable, cursor editing, Escape cancel with no request. |
| `072-m7-dir-keys.sh` | fast + full | E2E real-Wayland | M7-T5 host Dir keymap alignment with Electron Bred bindings + global `C-x C-j` parent alias: n/p/Up/Down/C-n/C-p, Enter, `^`, `g`, marks m/u/U/t, `s n`/`s s` chords, `F` filter, r/+ /c/d/D/T/e/o prompts/ops, scrolling, removed invented keys non-colliding, unsupported keys as no-ops, parent reveal, `C-x d` prompt, PPM/token. |
| `073-m7-commands.sh` | fast + full | E2E real-Wayland | M7-T14 command registry + `A-x` execute overlay: list metadata/canonical names, word-prefix in-order matching/ranking, recent history promotion, selection clamp/edit, Enter/submit/direct run, save/split/frame split/pane close/max/parent/open-dir/replace/zoom/open-file, cancel no mutation, Dir/Code mismatch no request/seq bump, service/core modes, PPM/token. |
| `074-m7-panes.sh` | fast + full | E2E real-Wayland | M7-T10 pane close/max keys + Electron split orientation/terms + Dir sort time: `C-x 0/1/2/3`, last-pane close rejection, script split/close/max pass-through, command consistency, focused Dir `s t` sort time and repeated `s n`/`s s`/`s t` toggles, PPM/token. |
| `075-m7-theme.sh` | fast + full | E2E real-Wayland | M7-T12 light/dark theme: palette table, `--theme` (core+service), A-x/script light/dark/toggle, additive theme/status/command logs, PPM probe pixels across Dir/Code/prompt/overlay/overlay inline match/panes/split/zoom, per-session only, token non-leak. |
| `076-m7-syntax.sh` | fast + full | E2E real-Wayland | M7-T13 token-span renderer + bounded lexical fallback: Go/JS/JSON/Python/C/diff/shell/Markdown dark+light, multi-line comment state, degraded/oversized/wide fallback, `--no-syntax` PPM equality, service theme-switch recolor cache, edit dirty invalidation, Code diff colors, syntax status, token non-leak. |
| `077-m7-windowed.sh` | full only (`# fast: 0`) | E2E stress/soak | M7-T22 windowed view consumption (`--windowed-view`) + legacy fallback: negotiation/fallback, small-window PPM parity, 1MiB/20k open/scroll/edit/save byte-exact windows, UTF-8/invalid sanitization, 10MiB/200k shared-service stress/RSS/payload, cursor/pointer/Dir/Code paths, multi-pane/tab independent windows, logs/token; full tier only. |
| `078-m7-tree-sitter.sh` | full only (`# fast: 0`, `# serial: 1`) | E2E stress/soak (serial) | M7-T18 tree-sitter host integration (`host_bridge` + `libtrich_syntax.a`): highlighted frames/palette, broken/unterminated/random/oversize lexical fallback, large-file window without full parse/blocking first frame, service stale revision/cancel and theme recolor without reparse, 10MiB async/timing gates via `test-syntax-host.sh`; full tier only, serial. |
| `080-m8-feedback-close.sh` | fast + full | E2E real-Wayland | Host feedback acceptance: content starts row 0 (no 28px top bar), no area tab bar/strip/hit, local `C-x C-c` host exit with service survival, `C-x C-j` combined open-dir+reveal, Dir viewport selection follow, removed tab keys (`C-t`/`A-1..A-9`/`C-x C-p`) unbound safe no-ops with no tab requests/logs, close buffer fallbacks/ring/no-tab split geometry, modified close safety; live real-F8 profile binding and C-h k describe-key capture (bound F8 found=1, unbound F2 found=0/status) on the close-buffer fixture with PPM. |
| `081-m8-command-filter.sh` | fast + full | E2E real-Wayland | M8-T18 focused-surface/mode command filtering for `A-x`: editable/Dir/Code/global/core list/count/result/selection/execution-context checks with M7-T14 matching/history/rank behavior intact. |
| `082-m8-touch-scroll.sh` | fast + full | E2E real-Wayland | M8-T17 touchpad smooth accumulation + kinetic fling: fractional faster mapping, multi-tick decaying fling with pane/PPM movement, wheel/discrete/value120 no-fling, horizontal safety, cancel on button/new input/key, bounded fling distance, scroll bounds stop, event-loop idle/exit liveness. |
| `083-m8-window-state.sh` | fast + full | E2E real-Wayland | M8-T19 window state bridge and maximized/fullscreen flags. |
| `084-m8-describe-ui.sh` | fast + full | E2E real-Wayland | M8 host describe/UI scenario: multi-view fixture service, single-buffer/sole Dir `q` no-op, core/no-service describe-key, M8-T21 interactive same-pane opens, Dir `o` next-pane/horizontal split, frameless window controls, zoom bridge, binary-open guard, restart control/command exit-7 logs; core/no-service F-key describe-key capture (unbound F2 found=0, bound F8 -> shrug found=1/status) and F8 profile binding dispatch via send-keys. |
| `085-profile-config.sh` | fast + full | E2E real-Wayland | Host consumes `trich-init/v1` profile config: places/personal go commands (Dir navigation), bindings into keymap/command dispatch (including builtin bindings), `core.fontSize` precedence explicit `--size` > bridge > profile opt, invalid config warning/fallback; function-key F1-F24 profile grammar/binding parity (rawkey F8 -> shell command in buffer, C-/A-/C-A-F8 chords, F12 personal `go` command key, F1/F13/F24 shrug, script key equivalence), describe-key bound/unbound/lowercase capture, rejection of lowercase/malformed F-key aliases (`f8`/`C-f8`/`M-F8`/`F0`/`F08`/`F25`/`C--F8`/`c-F8`), PPM and secret/token non-leak; service runs without profile config here (launcher forwarding pinned by `trich-check.sh`). |
| `086-open-prompts.sh` | fast + full | E2E real-Wayland | Host open-file/open-dir prompt completion, directory listing suggestions, bounded in-memory recents, escape/hidden rejection, `A-x open recent` command; todo 159 `C-u C-x C-f` at-point prompt/panel/cancel smoke. |
| `087-workspace-search.sh` | fast + full | E2E real-Wayland | Native host workspace-search UI (`workspace-search` + `workspace-search-cancel`): A-x command search, query/path prompts, literal/regex/case/subdir/no-match/truncated/timeout/cancel/error cases, deterministic overlay navigation and exact-line open, concurrent async responses, stale response handling, PPM/ink and query/result/token non-leak. |
| `088-man.sh` | fast + full | E2E real-Wayland | Native host man page buffer (read-only async `man` + `man-cancel`) with deterministic fake man: A-x command man and `C-h u` prompt, safe page+section input, rendered indented page/title/section/line header, scrolling keys/hooks, section/link navigation and man link open, missing/ambiguous/failed errors, timeout/cancel/close, service-op auto-close, stale isolation, pane-local special buffer draw/bury/restore, global keys, PPM/ink and page/title/path/topic/link/token non-leak. |
| `089-dir-ops.sh` | fast + full | E2E real-Wayland | Host Dir service operations: hidden/backup visibility chords/commands/script, chmod prompt/prefill/validation/Symbolic+octal, link prompt/empty/existing/workspace symlink, touch selected/marked/script, create-file command, service response fields, listings/status additive fields, PPM and token/prompt-mode non-leak. |
| `090-edit-keys.sh` | fast + full | E2E real-Wayland | Electron-Bred edit keys/commands and profile bindings: A-d/A-Backspace/A-c/A-l/A-u/A-t/C-x t/A-=/C-A-a/C-A-e, command table/A-x/describe-key/profile hooks, editable vs Dir/Code/prompt routing, legacy/windowed PPM and token non-leak. |
| `091-core-editor.sh` | fast + full | E2E real-Wayland | Native core-buffer horizontal scroll + auto-reveal through the core slice. |
| `092-modind-cg.sh` | fast + full | E2E real-Wayland | Modified-buffer indication (Trich modeline save icon): core clean/modified/undo logs and topbar plain status text with no icon/`[+]`; service edit/undo/save/save-as/revert no area-tab save slot (topbar remains status/echo, modeline save slot per pane), PPM/log/token. |
| `093-gutter.sh` | fast + full | E2E real-Wayland | Native Trich-like editor line-number gutter in core and service editable panes (geometry/width/current-line highlight/short-content end/scroll/theme/zoom/PPM/log/token). |
| `094-cursor.sh` | fast + full | E2E real-Wayland | Pointer cursor kind selection + theme sizing/scale probes: window controls (incl. restart), scrollbar, Dir cells, Options rows/details, editable text vs gutter/default, additive `host_cursor` probe logs, `XCURSOR_SIZE`, raster theme effective scale, config/theme sources, bounded gsettings timeout with persistent cache fallback (`size_source=cache`) and fresh-home default fallback. |
| `095-buffers-modehelp.sh` | fast + full | E2E real-Wayland | Native Buffers list (pane-local host special buffer) + mode/language metadata, describe buffer, split/multi-pane `C-o`, bury/close, light-theme plain topbar PPM/log, core surface metadata/describe, PPM/token. Todo 145: Switch to Buffer (`C-x b`) and Buffers `f`/`/` filter edit Backspace deletes ASCII/UTF-8 codepoints (including evdev rawkey Backspace), repeated Backspace clears, empty Backspace is a handled no-op, `C-a` `C-k` clear/cancel/commit, redacted status/no filter-text leak, PPM change, and committed-filter list-mode Backspace still pages up. Buffers filter modeline indication: unfiltered `Buffers`, live/committed `Buffers: <redacted>` in log-safe modeline telemetry (raw term never logged), restored unfiltered label after cancel/clear, rendered term changes PPM, and the filter term is drawn in the palette `prompt_border` accent. Regular `f`/`/` filter editing is inline in the modeline after `Buffers: ` (`Buffers:` log label when empty) with the cursor in the modeline and no separate `Filter:` row: entering edit changes only modeline pixels with the shared prompt input fill `prompt_bg` restricted to the input field while the modeline row/prefix keep `status_bg`, and leaves content pixels unchanged; prompt-mode `C-x b`/Compare keeps its in-pane prompt row. Filter matching ranks case-insensitive exact name/view/path first, then name prefix, name substring, and other-field matches, preserving MRU order within a tier with the focused/current row last (`md`, `md-notes.md`, `readme.md` exact/prefix/substring selection). |
| `096-samples-list-nav.sh` | fast + full | E2E real-Wayland | Samples normal Dir view in current pane/editable files: workspace-relative paths, external samples dir bounded `@samples` alias, current split pane, focused n/p list navigation parity (non-editable lists/pickers/overlays; prompts keep typing). |
| `097-yn-prompt.sh` | fast + full | E2E real-Wayland | Native y/n confirmation inline prompt: Dir delete pane-top inline band (not centered modal), shifted pane content, message first with lowercase yes/no/cancel buttons adjacent, 1.2x message font, bounded ellipsis truncation, first-letter emphasis, no key-hint line, y/n/Left/Right/Tab/Enter/Esc/C-g semantics, pointer hover/click/gap hit-test/hand cursor, dark/light palette, additive dialog logs, PPM pane-top/text/selection, token non-leak. |
| `098-startup-latency.sh` | fast + full | E2E real-Wayland | Focused startup latency + lazy/parallel cursor/gsettings benchmark: `--exit-after-ready` frame without cursor config/gsettings; parallel gsettings size+theme queries under one 1000ms deadline. |
| `099-globalkeys.sh` | fast + full | E2E real-Wayland | Global key routing, `C-o` pane next/split, `A-g` prefix goto logic-go/home/definition/line (workspace symbols/find references registered but unbound by default), goto-line inline band, `TAGS.mjs` goto-definition, prompt/Options/describe/Dir routing, outside-workspace errors, shrug logs, token/absolute-path non-leak; todo 159 universal argument command-list metadata. |
| `100-shrug.sh` | fast + full | E2E real-Wayland | Native missing-command shrug parity: `shrug` host command via A-x/profile/command/describe-key/list, Dir/Code/list/overlay missing-key shrug, bound keys/typing unaffected, prompt/execute typing, pending C-x/C-c/A-g/s prefixes, status PPM/logs, token non-leak. |
| `101-messages.sh` | full only (`# fast: 0`) | E2E + timeout soak | Host feedback: Trich-like host say/yell messages, pane-local Messages special view (split/bury/global keys/scrolling/timeout), direct Code focus/create and `code_unavailable` failure yell/no-blank/no-leak, command/key/script and status styling (hot/quiet/cleared/say/prompt/overlay) across Dir/editable/Code, plus 2.6s real-time hot-message timeout soak; full tier only. |
| `102-clean-ui.sh` | fast + full | E2E real-Wayland | Clean visible A-x/list UI regression (no telemetry): A-x filter cancel, Buffers/Options escape, session picker, open-recent, search builtin buffer/status, PPM/log/token checks. |
| `103-code-config.sh` | fast + full | E2E real-Wayland | Code agent/model selection and status: code-config script hook, `b`/`p` Code keys, command registry/chooser/picker (agents + provider -> lazy per-provider model -> variant stages, scroll/select/cancel/Escape/C-g), remembered defaults for code-new while default create stays build, session isolation, subagent lane blocked, permission keys unaffected, service/status/PPM evidence, describe-key, workspace/token non-leak. |
| `103-newline-indent.sh` | fast + full | E2E real-Wayland | Enter/newline editing parity: command registry/A-x/describe-key/profile/script hooks, Enter newline+indent, `C-j`/`A-j` plain new line, JsDoc/comment slash close, self-insert `}` indent, editable vs Dir/Code/prompt routing, Code Prompt multiline panel geometry (`input_rows`/`input_line`), profile `C-c m` `go commands` from Code Prompt cancels prompt and opens the profile dir, PPM/token (legacy + windowed). |
| `104-about-describe-command.sh` | fast + full | E2E real-Wayland | M8-T24 About help buffer (`C-h a`/`C-h C-a`/`about`) and Describe Cmd (`C-h c`/`describe command`) in service and core contexts. |
| `218-describe-bindings.sh` | fast + full | E2E real-Wayland | `C-h B` / `describe bindings` active-key help view: editable/Dir/Code/core surfaces, exact surface filtering and aliases (`N` new code session only on Code, lowercase `n` not new code session on Code/editable/Dir, `A-g n` attention next, `C-x n` absent, removed `no` command absent), profile bindings listed/overriding, styled uppercase column header and Mode/Global grouping order/placement with unscoped profile bindings in Global, scoped profile bindings in Mode, no Profile section, syntax-colored Mode/Global key columns, no duplicate Key Bindings content heading, Buffer line metadata, no-indent compact columns with bg section bands, canonical A- key display (all legacy M- tokens removed; redo C-x C-r, mark C-space/C-@), VC mode-key classification (no vc apply/next/prev commit global leak), sticky metadata/header band with body-only scrolling (PPM proof), refresh/scroll/clamp/bury/close/script hooks, persistent builtin lifecycle-only requests/no seq mutation, PPM ink/token non-leak/command registry. |
| `223-calendar.sh` | fast + full | E2E real-Wayland | Todo 220 native Calendar utility view + top-bar Calendar icon: command open/reuse/focus/bury/close/q/Escape, three-month vs full-year `y`/`3` and `year`/`three` commands, Monday-first weekdays/leading blanks/day counts/year rollover/leap day via deterministic `TRICH_CALENDAR_DATE`, today highlight palette tokens, scroll/page/Home/End keys, service split/focus retargeting with no unexpected mutation ops, top-bar icon pointer/hover/click/click-control geometry, dark/light/modern-dark/modern-light PPM probes, narrow/tiny/scale2 PPMs, partial/full redraw parity, local-date fallback and safe logs/token/secret redaction; `host_unit_tests.c` calendar month/date/geometry/icon checks. |
| `105-file-change-guard.sh` | fast + full | E2E real-Wayland | External file-change detection, modified-on-disk indicator + prominent popup banner, save conflict guard: `--file-watch-interval`, focused status indicator + additive logs, popup show/geometry/PPM fill, pointer `Overwrite` button -> `C-x C-s` inline `File has changed on disk. Overwrite?` y/Enter vs n/Esc/C-g no write/flag loss, apply overwrite, pointer `Revert` clean/dirty revert confirm clearing popup/indicator with no stale pixels, PPM/token/log non-leak. |
| `107-pane-edges.sh` | fast + full | E2E real-Wayland | Top/bottom of pane (`A-,`/`A-.`): service editable legacy/windowed, Dir visible-row edges, core standalone, command table/A-x/describe-key/profile/script hooks, real xkb Alt+comma/period tokens, scroll-preserving/clamped multi-page/empty/short/wide files, Code/read-only safe no-ops, PPM/log evidence, token non-leak. |
| `108-mouse-selection.sh` | fast + full | E2E real-Wayland | Mouse text selection in editable core and service (legacy+windowed): press/drag anchor->point across lines/newlines, release leaves selection, plain click clears, shift-click extends, double-click word/glyph run, triple-click line, wide/combining/tab display cells, horizontal scroll/scrolled window lines, outside-pane motion/release no stray requests, `A-w` copy/`C-w` cut/`C-g`/Escape clear, Dir drag untouched, selection PPM/log/offset evidence. |
| `109-dabbrev-complete.sh` | fast + full | E2E real-Wayland | Local dabbrev completion `A-/`/complete: command registry/A-x/describe-key, profile binding, script hooks, same-line/before/after/other-buffer search, cycling/duplicate-skip/exhaustion/word-empty echo, undo/mark/dirty, `C-x C-r` redo regression, non-editable Dir/Code/prompt safety, windowed view, PPM, token/env-secret non-leak. |
| `110-interactive-latency.sh` | fast + full | E2E real-Wayland | Additive interactive latency recorder (`--latency-samples`) and deterministic event-loop bench scheduler (`--latency-bench`) off by default (stdout/PPM unchanged), compact JSONL without typed text/paths, injected input/key-repeat event counts, legacy and windowed modes. |
| `111-code-prompt-history.sh` | fast + full | E2E real-Wayland | Code prompt/steer editing parity and prompt history: Bred separate initial/first-prompt (`hist=initial`) vs regular prompt/steer (`hist=chat`) global bounded newest-first histories (32, consecutive duplicate suppression, draft save/restore, cancelled `code-prompt`/`code-steer` draft retained per session/kind and restored on reopen after `C-g`/Escape, cleared on submit, empty-safe, service-error retention, cross-session sharing, pending first-prompt cancel/reopen, New Code Session prompt `code-new` A-p/A-n/Up/Down initial-history recall/draft and submit add with no shrug, Bred placeholder Enter submit for code-prompt/code-steer (`code-new` covered in 129/061) with whitespace-only empty_prompt rejection, separate persistence files across host restarts, metadata `hist=` non-text logs), shared prompt editing (`C-y` clipboard paste precedence, multiline Code-prompt LF/CRLF preservation with panel growth, TAB/other control normalization, UTF-8 stepping/cap truncation, A-b/A-f, `C-k` kill), save-as/open-file prompt coverage, shell/compile history isolation, PPM/log/token/workspace non-leak. |
| `112-code-click-rows.sh` | fast + full | E2E real-Wayland | Code transcript pointer rows/actions: click maps geometry to ServiceRow and selects via `code-row` row_id with source=pointer; header/blank/no-row clicks consume with no mutation; cursor hand/default; selected-row action chips activate question skip/permission once/always/reject/focus/open-file exact line; double-click single activation; keyboard row keys intact. |
| `113-render-hotpath.sh` | fast + full | E2E real-Wayland | Renderer hot path (todo 010): optimized default build, bounded glyph/expansion/shaped-run caches, dirty-row partial redraw + double-buffer sync, opt-in `--quiet-log`; partial-vs-forced-full PPM byte parity across typing/cursor/scroll/Dir/theme/zoom/prompt frames; quiet preserves pixels while suppressing hot logs. |
| `114-open-line-dir.sh` | fast + full | E2E real-Wayland | Electron keymap parity: `C-x o` open line + `C-x d`/`C-x C-d` open directory through host key/command/A-x/script/profile/describe-key; Go core open-line semantics, editable-only routing guards, selection/undo/redo/save, `C-o` pane next/split intact, open-dir prompt open/submit/cancel/validation/recents without direct pre-submit request, `C-x C-j` parent unchanged, `open dir` unbound direct root, PPM/token/log. |
| `115-overlay-clicks.sh` | fast + full | E2E real-Wayland | Prompt overlays/pickers and Man link pointer interactions: Search builtin pane buffer click select/open exact match source=pointer (header/blank/no-match consume, outside pane no-op), session picker click switch, attention buffer click focus, open-recent click open, open-file/open-dir suggestion clicks through the prominent editable prompt panel under-row geometry (validated completion/dir descent/confinement/empty safe), Man footer/inline links open safely/unsafe URL refuse/non-link no-op, cursor probes, PPM/token non-leak. |
| `116-assist-sidebar.sh` | fast + full | E2E real-Wayland | Assist sidebar shell + contextual summary (todo 026): command registry/A-x/profile/script hooks, right-column layout/PPM main-width reservation/toggle back, narrow clamp/hide, summary refresh on editable/Dir/Code/output/Man and sort/filter/marks/session/status updates, sidebar scroll, topbar clean/echo/shrug/describe/click-to-execute preservation, click containment, light/dark/scale rendering, partial/full dirty-row PPM parity, window-state persistence/old-corrupt-unsafe fallback, safe bounded host_assist logs, token/content non-leak. |
| `117-dir-windowed.sh` | fast + full | E2E real-Wayland | Windowed v2 Dir listing: bounded `listing.entries` aligned to active viewport window plus additive totals/hidden/backup/kind counts, `service_listing` logs/status/empty-dir/rich columns, row actions (open file/dir, chmod, link, touch, mark/toggle-marks, create file, up/back) on windowed rows with offscreen selection metadata. |
| `118-input-pipeline.sh` | fast + full | E2E real-Wayland | Ordered non-blocking interactive input pipeline + conflict retry policy: rapid text/key burst through real event loop (no lost/duplicate/reordered chars, exact point/undo/save), explicit save/quit/prompt/resize barriers, concurrent watcher seq churn retried/rebased without dropping input, Dir move/select during churn, windowed conflict bounded payload, async-scroll regression, `--script`/`--send-key` sync compatibility, disconnect while queued input outstanding. |
| `119-safe-quit.sh` | fast + full | E2E real-Wayland | Safe quit/restart/close guard (todo 023): clean immediate quit, dirty buffer `C-x C-c` prompt (n/Esc/y), save-all including background/ring dirty buffers, bounded list truncation, save failure staying running with partial save+conflict intact, busy Code agents before dirty files (plural prompt/cancel/Yes/Esc/fresh retry), restart command/titlebar control direct exit-7 without prompt in restore-save mode, `--no-restore-save` restart wording/source guard and save-all, window-control/toplevel close second-request ignore, raw `C-q`/Escape guard, optional save-and-exit/relaunch commands, PPM/dialog/log/token non-leak. |
| `120-assist-extras.sh` | fast + full | E2E real-Wayland | Assist sidebar mode extras and clickable navigation (todo 027): Dir counts + Code Sessions (titles/status/current, click switch, None/empty), Code Session title/Main/Subagents/Subsessions extras (no Code Sessions section in Code buffers, headings, statuses/current marker, click switches, current/stale no-op, section scroll preserved), Man Sections list from host Man result (current marker, click jump, n/p preserved, hidden with no sections), editable Pages (N) form-feed/CRLF pages, current marker, click point/reveal, no pages without formfeed/diff/patch, dir line extra, partial/full PPM parity, light/dark/scale, pointer click cursor/action, safe bounded logs/token/secret non-leak. |
| `121-pane-resize.sh` | fast + full | E2E real-Wayland | Resizable split panes/frames (todo 022): divider hit-test + drag for vertical/horizontal splits, live resize requests with base_seq + updated pane geometry, min-size clamp, click-without-drag consume/no pane focus, resize cursor probes, scrollbar/editable click precedence unaffected (removed tab click path absent), PPM evidence, pane split/max/close regression, restore ratio rendering, token non-leak; plus frameless window 6px edge/corner resize precedence over topbar/scrollbar/content, `resize-h`/`resize-v`/`resize-nwse`/`resize-nesw` cursor probes, and `host_unit_tests.c` `test_window_resize_edges` (boundaries, corners, maximized/fullscreen, outside/zero). |
| `122-frame-pacing.sh` | fast + full | E2E real-Wayland | Frame-pacing pipeline (todo 030/047): up to two in-flight frame callbacks (one per shm buffer) so input response presents when buffer free; rapid typing/scroll/zoom/theme/split/overlay/prompt/resize transitions preserve input order, exact save, per-commit frame-done attribution, per-attach shm-buffer/canvas pixel parity (including busy-buffer catch-up damage), partial-vs-full pixel parity under pipelined frames; maximize/unmaximize resize transitions preserve pending frame callbacks (zero resize callback cancellations) while lazily resizing shm buffers. |
| `123-option-scope.sh` | fast + full | E2E real-Wayland | Options overlay scope markers/target layer/bridge: scope-aware option status/toggle/select/set/delete, global/profile switching and refresh, theme PPM parity both directions, scale=2 parity under second headless Weston, bounded bridge JSON + oversized pending map rejection, safe logs and secret/token non-leak. |
| `126-shell-compile.sh` | fast + full | E2E wrapper | Host E2E wrapper; runs top-level `test-shell-compile.sh` under its own private Weston/runtime/socket; parallel-safe (shell command in buffer/compile: command/keys, prompts/history, output view rendering/scroll/title/status/exit, rerun/editable-output typing/bury, repeated prompt pane replace/no tab creep/output view reuse, token non-leak). |
| `127-shell-errors.sh` | fast + full | E2E wrapper | Host E2E wrapper; runs top-level `test-shell-errors.sh` under its own private Weston/runtime/socket; parallel-safe (compile/shell diagnostic navigation: next/previous error commands + output-mode keys n/p, A-x/script hook, stop/skip, open-file replace/point, Enter on diagnostic line, legacy/windowed reveal, role/context safety, token non-leak). |
| `128-shell-runline.sh` | fast + full | E2E wrapper | Host E2E wrapper; runs top-level `test-runline.sh` under its own private Weston/runtime/socket; parallel-safe (run-this-line/run-code/run-region: command table + A-x contexts, editable-only routing, current line/fenced/inline/region/mark, script hooks, rerun/output status, pane replace/no new tabs/repeated-command output reuse, legacy+windowed views, token/secret non-leak). |
| `129-code-mounts.sh` | fast + full | E2E real-Wayland | Code-new per-buffer container mount checklist (todo 048): code-mounts checklist render/navigation/toggle/confirm/cancel, pointer row click/header focus/read-only toggle/title-input focus/cursor, value 0/1 defaults, read-only marker metadata/UI, explicit selected mounts/work in create, script hooks, empty candidates, code-mounts failure Yell/no-mutation/non-leak, static fallback, A-j multiline and pasted CRLF/CR/LF `code-new` mounts title input panel geometry/checklist render, fresh-`code` submit initial `code-prompt` request, `N` in an existing Code buffer and fresh `code` paths, code-new mounts title A-p/A-n/Up/Down initial-history recall/draft with checklist preserved, fresh `code` initial placeholder Enter submits visible initial-history text as shortTitle and initial code-prompt without reopening an empty prompt, PPM/theme/scale/partial-redraw/non-leak. |
| `130-pending-status.sh` | fast + full | E2E real-Wayland | Pending key-sequence display in top bar: unresolved `C-x`/`C-h`/`C-c`/`A-g`/profile/Dir-`s` prefixes shown as clean bare tokens with no brackets and cleared on resolution/cancel/focus/prompt/overlay; script `key` + live rawkey modifier preservation, unbound shrug fallthrough, prompt/overlay precedence, PPM/no-stale-pixel evidence, core pending status log, token/absolute-path non-leak. |
| `131-top-processes.sh` | fast + full | E2E real-Wayland | Built-in top/processes surface host UI (todo 060): A-x/registry/script open, procps summary header + sortable columns + cursor/scroll/click (row select + header sort with multi-line geometry), filter prompt (`/` key opens prefilled top-filter, command/script submission, live rawkey slash, describe-key `/` -> top filter), splits, windowed `processes-update` live updates, focus/theme/zoom/resize, error state, read-only/redacted rendering, `s m`/`s p` chords and live rawkey, pending bare `s`, `g`/`Space` key and live rawkey refresh (describe-key, command-list key `g`, read-only no-seq state preservation, PageDown still pages), `n`/`p` key and live rawkey select next/previous row (`top next`/`top previous`, move/selection, no scroll), describe-key, host COMMAND HOME-path shortening (`~/...`) unit coverage, no secret/token/comm leaks. |
| `258-top-pause.sh` | fast + full | E2E real-Wayland | Top sampling pause (owner `S`): key `S` / live rawkey shift+S / `top toggle pause` / script `top-toggle-pause [on\|off]` toggles `paused`, bold `STOPPED` summary title PPM evidence, real event-loop `--latency-bench` S pause/resume forcing immediate `force=1` redraws (no script per-step present), paused manual tick freeze + resume, command-list/describe-key/A-x discovery (processes-scoped), editable scoping, token/secret non-leak. |
| `132-top-attribution.sh` | fast + full | E2E real-Wayland | Built-in top attribution overlay host UI (todo 062): additive trich columns (profile/context/kind/ref), attribution summary header, filtering/sorting by attribution fields, windowed `processes-update` redraws on metadata changes, preservation of the 058 host-window-only role/redaction boundary. |
| `133-dir-root.sh` | fast + full | E2E real-Wayland | Root/absolute Dir navigation: `C-x d` submit `/` opens filesystem root (not blank) with canonical `/...` paths/title/status, root prompt suggestions, n/p/`^`/`g` navigation and refresh, pointer click open and header root-segment navigation, Dir back history `/` <-> child, `C-x C-j` parent no-op at `/`, rows/status/PPM, structured OS errors for missing/non-directory absolute paths, token non-leak. |
| `134-makefile-window.sh` | fast + full | E2E real-Wayland | Makefile tree-sitter window framing (`077`): multi-screen Makefile fixture with comments/variables/`$(shell ...)`/continuations/nested conditionals/includes/tab recipes/long lines/broken final line; page/scroll across recipe/conditional boundaries, no transient red ERROR block on ordinary lines, error coloring only broken line, stable top-of-file PPM on return, tree-sitter ready window logs. |
| `135-man-style.sh` | fast + full | E2E real-Wayland | Man page styled rendering: service style spans (headings/bold/italic/underline/links/normal + SGR color) rendered with Trich palette colors (headings blue/`--clr-nb0`/SYN_TYPE, bold emphasis text_emph, etc.) in dark/light themes while pointer link hit-testing geometry lands exactly. |
| `136-goto-picker.sh` | fast + full | E2E real-Wayland | Todo 066 goto-definition candidate picker: single candidate opens directly (legacy log/path unchanged); duplicate names open bounded picker overlay (name/kind/scope/path/line/provider); Up/Down/script index/candidate_id selection, Enter and double-click open selected target with one seq bump; Esc/C-g cancel no request/mutation; PPM overlay/selection/open/cancel; safe relative logs, token/secret non-leak; script hooks. |
| `137-css-syntax.sh` | fast + full | E2E real-Wayland | CSS syntax highlighting parity: native detection/mode, tree-sitter READY highlight classes/palettes dark+light, lexical fallback, timeout/budget degradation, windowed page/scroll stability, malformed/random safety, token non-leak. |
| `138-vc.sh` | fast + full | E2E real-Wayland | Todo 039/103 native VC/Git viewer: `C-x v` prefix commands (diff/status raw `git status` shell output/log/refresh/next/prev/open/close), registry/A-x/describe-key/profile/script, bounded read-only Go service vc diff/status/log/info with branch/HEAD/upstream/remote-without-URL, multi-file equal/hunks/source open, scroll/click hit-testing/pointer cursor, refresh/close/cancel/non-git error UX, theme/scale/partial-vs-full PPM parity, timeout/cancel/stale isolation, safe logs and no secret/remote-URL/token/line leak. |
| `139-prompt-editors.sh` | fast + full | E2E real-Wayland | Todo 087 prompts-as-real-editors: window-owned transient prompt editor backed by slice core keymap: mark/region copy/cut/yank, kill-ring coalescing, yank-roll, undo/redo, word delete/motion/case, word/char transpose, quoted/UTF-8 insert, `C-a` `C-k` clear across shell/compile and other prompt kinds (C-u is universal argument); history/completion/execute/picker/confirm precedence; shell prompt q-bury repeat reuses output view with no tab creep; pending `C-x`/`C-c` prefixes resolved inside prompts (profile bindings execute globally and cancel the prompt; prompt-local prefixes stay local) without service leaks; clipboard normalization; active-mark `C-g`/Escape vs cancel semantics; non-editable confirm/picker preservation; PPM diff; token/secret/window-state/workspace non-leak. |
| `140-assist-vc.sh` | fast + full | E2E real-Wayland | Todo 040/110 Assist sidebar VC/Git branch context + pinned bottom Dir footer: cached async 039 vc info snapshot (no host git/synchronous subprocess), branch/head/dirty/detached/unborn/non-git/not-loaded states, focus/nested-repo updates, explicit refresh + save-induced dirty update, VC viewer info/status/log mirroring, clickable vc-status/vc-log row actions, headingless Dir footer last across editable/Dir/Code/Man/About with file/listing/workspace/cwd scopes, bounded path display, small-window scroll reachability, footer/VC pointer cursor/hover/click consistency, light/dark/scale PPM, bounded safe logs and token/remote-URL/branch/content non-leak. |
| `141-symbol-ux.sh` | fast + full | E2E real-Wayland | Todo 068 symbol UX end-to-end: `A-g d`/goto definition candidate picker preview/split/history across gvmd+gvm-libs roots, workspace symbols prompt (typed filter -> async query/selection/activate/cancel/stale/timeout no-op), find references bounded list jump/history (both unbound by default; `A-g s`/`A-g r` stay in owner's A-g init namespace and shrug when unbound), cross-root editable open/save/restore, agent-cli semantic parity and read-only denial, clean secret/token-free logs, PPM overlay checks. |
| `142-markdown-viewer.sh` | fast + full | E2E real-Wayland | Todo 076 native rendered Markdown viewer: samples Dir Enter renders read-only Rich view / `e` edits source and saves / `rich`/view renders editable; Dir `e` editable vs Enter render; read-only typing/undo/save no-ops; link/anchor/external xdg-open argv safety; relative markdown/editable targets, escape/missing errors; command list/describe-key/profile binding; pointer link hit-test/body noop/anchor jump; light/dark/scale=2 PPM + partial redraw; split/pane/close/multi-view; binary/oversized/unclosed-fence fallbacks; restore path-only re-render/updated/missing fallback; samples alias/secret/token/absolute-path non-leak; rendered Markdown `modified_on_disk` popup show/Reload clear/no-write contract fixture (todo 133 + 132 additive contract). |
| `143-process-detail-actions.sh` | fast + full | E2E real-Wayland | Todo 063 top row detail overlay and owner-approved safe actions: bounded detail overlay open/close/scroll/refresh/vanished PPMs, host-local copy PID/detail via clipboard without confirmation/service mutation, y/n/Cancel confirmation (No/Cancel no-op) for own-instance focus-session and open-log, own bounded redacted log overlay open/scroll/close/cancel, out-of-scope denial, stale selection-change confirm no-op, no destructive top commands, socket capability/role denial matrix, secret/token/log-content non-leak in host/service logs/PPMs. |
| `266-top-signal.sh` | fast + full | E2E real-Wayland | Top signal action (owner `k`): prominent multi-line prompt panel `process-signal` with compact `Send signal to <redacted>?` header question + standard input field empty with `15` dim placeholder, Cancel no-op, invalid input stays prompt/no request, empty submits `15`, explicit script `top-signal 9`, real live-`/proc` helper delivery (SIGTERM/SIGKILL exit statuses), command-list/describe-key discovery, redacted prompt/action/audit logs, PPM prompt evidence. |
| `267-top-signal-select-first.sh` | fast + full | E2E real-Wayland | Top signal missing-selection fallback: after scrolling away from the selected row, `k` sends `processes select row=0`, reveals/scrolls to the first row, then opens the prominent multi-line `process-signal` prompt panel with compact question and empty `15` placeholder for that row; Escape logs no-op; PPM/log/redaction checks. |
| `234-vc-bred.sh` | fast + full | E2E real-Wayland | Bred VC parity local: annotate view/line cursor/open source/hash show, branch list/add/switch/main/update, stash enumerate/open/apply/drop/pop, commit prompt+success+untracked y/n confirm list/auto-add/cancel/history, reset confirm, show HEAD, pull upstream, log universal range; git state assertions. |
| `235-vc-github.sh` | fast + full | E2E real-Wayland | Bred VC GitHub parity against fake API: hub/prs rows, PR/release show, PR diff, thread/PR/all JSON, mark read PATCH, mark done confirm DELETE, toggle hidden all override, open external, pr-branch mapped dir checkout, review-info/prepare/code prompt, token/no-leak checks. |
| `241-pointer-pane-scroll.sh` | fast + full | E2E real-Wayland | Pointer/touchpad/wheel scroll targets the pane/buffer under the pointer instead of the active pane: split editable panes keep focus, pane-local state independent, non-active host special (About) scrolls its own pane, horizontal/Shift-vertical axis target, pointer-over-chrome no-op, active pane fallback for script `scroll`, touchpad fling target latch, async coalesced per-pane `view-scroll` target, PPM ink/token non-leak. |
| `236-keymap14.sh` | fast + full | E2E real-Wayland | GAP-14 Bred keymap parity: `C-x [`/`]` form-feed page backward/forward and `C-x h` select-all in core + service; history commands unbound (`C-x B`/`C-x F` unbound, buffer ring used for switching); attention next is `A-g n` (`C-x n` unbound) and attention prev is unbound; horizontal scroll steps moved to `C-x ,`/`C-x .`; updated M5/M6 attention/history tests. |
| `144-vc-equal.sh` | fast + full | E2E real-Wayland | Todo 103 native VC equal parity: `C-x v =`/`vc equal` whole-tree working diff across modified/staged/deleted/renamed/untracked (large untracked skip note), not just focused file; per-file hunk path mapping opens source lines across files; `<`/`>` and vc previous/next walk HEAD~n and log picks with Start/End-of-log structured yells and return to working-tree diff; `C-u C-x v =`/`vc equal branch` diffs against origin/main merge base; `vc diff` explicit path/mode single-file remains; PPM/ink + log evidence, read-only/no secret or commit-subject leaks. |
| `145-top-layout-cmdline.sh` | fast + full | E2E real-Wayland | Todo 120 built-in top procps-like multi-line summary/table layout and `c` full-command vs short-comm toggle: header-row geometry (click/scroll/window), default full command with bounded/redacted cmdline, `c` key/command/script/A-x/describe-key discoverability, state preservation across actions, no sentinel/token leaks in logs/PPMs. |
| `146-vc-log.sh` | fast + full | E2E real-Wayland | Todo 105 native VC log parity: full `vc log` on `C-x v L`, one-line on `C-x v l`, search prompts on `C-x v S`/`C-x v s`, command list/describe-key/A-x dispatch; all 55 commits (no implicit 20 cap) for full/one-line, explicit-limit truncation marker/footer, multiline body rows, `-S` search variants, prompt history/empty/too-long rejection/no request/term redaction; highlighted full/one-line rows (hash accent/clickable, distinct field colors), selection cursor, n/p/Tab/C-Tab navigation, Enter/e/`=`/hash-row click commit-patch read-only, `<`/`>` stepping, `L` full conversion, g/l refresh, PPM/theme/scale partial-full parity, no subject/body/search-term/remote/token leaks. |
| `147-middle-primary.sh` | fast + full | E2E real-Wayland | Todo 109/146 middle-click PRIMARY paste + focused selection publication: Wayland BTN_MIDDLE/script focuses pane/view, places point at clicked cell, pastes bounded PRIMARY text as one undoable edit; MIME variants (text/plain;charset=utf-8/UTF8_STRING/text/plain), missing/empty/oversized/non-UTF8 no-op without mutation, editable prompt normalized paste + invalid fallback, yes/no + Dir read-only no-op, focus switch without left-click actions, selected text published as PRIMARY (focus/unfocus/cancel/send), `--primary-text` override, legacy+windowed service, dark/light/scale PPM/log/token/secret non-leak. |
| `148-host-persistent-buffers.sh` | fast + full | E2E real-Wayland | Todo 144/118 service-backed persistent built-in pane buffers: About/Options/Man/Buffers/Describe/Describe Cmd/Messages/VC (plus restored Samples/top) as shared ring/buffer-list records, singleton reuse/scroll preservation, About link->Dir->bury, split per-pane scroll, normal close-buffer/reopen identity, read-only/quit guards, dark/light PPM, token/secret non-leak. |
| `150-dir-header.sh` | fast + full | E2E real-Wayland | Todo 116/129 Dir entry-only listings (no synthetic `../` parent row) + pinned clickable absolute-path header as the Dir top-line modeline equivalent (no separate Dir modeline row): Dir icon + link-colored absolute path segments (`/` + every absolute prefix), header clicks navigate exact absolute targets (workspace base/sub/nested, root `/`), `@samples` alias same-path confined, conditional clear-marks tick icon (absent without marks, tick pixels/click with marks, gone after clear), header path-limit around close slot, row clicks below header, marks/selection/scroll/windowed bounds, no parent row anywhere, dark/light PPM header link color, token/absolute-samples non-leak. |
| `151-touchpad-bounds.sh` | fast + full | E2E real-Wayland | Todo 119 touchpad axis/async scroll must not wedge at top/bottom of long buffer: reaching bound and continuing outward can receive clamped view-scroll reply with unchanged visible hash; host releases per-frame async-scroll gate without unrelated redraw, preserves reverse/continuing deltas queued behind reply, moves immediately; sync touchpad top/bottom/reverse, kinetic fling hit-bound then reverse gesture, async coalescing across boundary no-op, bounded requests/frames while pegged at bound. |
| `153-about-global-init.sh` | fast + full | E2E real-Wayland | Todo 108/153 focused About -> Global Init link/path metadata: launcher/JS config-home rules (`XDG_CONFIG_HOME` absolute, `HOME/.config` fallback, relative/unsafe fallback, lexical normalization, unavailable), clickable file link open-file request, missing-target safe error, cursor hover, dark/light/scale PPM link styling, token/profile-secret non-leak. |
| `154-buffer-cwd.sh` | fast + full | E2E real-Wayland | Todo 106 host per-buffer current directory: Dir buffer cwd = listed directory (`C-x C-f` prompt display/completion and relative open, open-dir relative resolution); editable file cwd = parent (`C-x C-f`/save-as defaults and relative save-as target); split panes with different cwds resolve independently; switching/burying preserves each buffer's cwd; Dir buffers in two git repos target the active Dir repo for C-x v v raw `git status`/structured vc status/equal/log/info (not startup `--work`); Assist Dir footer plus additive `current_dir` logs/script hook; PPM/token/path non-leak. |
| `155-color-themes.sh` | fast + full | E2E real-Wayland | Todo 124 named color themes + modern + extended palette families (gruvbox, Catppuccin Mocha/Latte, Nord, Tokyo Night/Day, Kanagawa Wave/Lotus, Everforest dark/light): shared 16-palette UI/lexical/tree-sitter registry/metadata, `--theme` legacy aliases/family/canonical/generic variants/unknown rejection, script/A-x family/polarity/cycle switching + command filter, Options `core.theme.palette` (8 families)/`core.theme.mode` toggle+redraw/bridge, profile/global palette precedence + `--theme` override (incl. new-family profile), per-session isolation, logs/status/bridge compatibility, `--no-syntax`, extended background/top-bar PPM probes + modern-dark/light surface PPM probes for editor/Dir/Code/Man/Markdown/VC/top/Assist/no-tab top bar/prompt-overlay/panes, token non-leak; surface-hierarchy palette contrast/distinctness checks in `check_palette.py` and updated new-theme surface/top-bar PPM expectations. |
| `156-code-enter-prompt.sh` | fast + full | E2E real-Wayland | Focused Code buffer `Enter`/`Return`/`C-m` opens fresh Code prompt entry (`code-prompt`) for active/selected Code session through existing editor-backed prompt/history path instead of activating selected row or `action_open_path`; cancelled Code prompt draft retained per Code session and restored on next Enter (C-g/reopen), isolated from other sessions, cleared on submit; live rawkey Return + script Enter/Return/C-m, selected action row/selected diff row/offscreen row/no-row fake service/subagent lane/read-only role, prompt/overlay/question/y-n precedence, cancel no mutation, per-session history parity, PPM/log/token/workspace non-leak, explicit command/script/pointer row action parity. |
| `157-dir-header-absolute.sh` | fast + full | E2E real-Wayland | Todo 116/129 Dir header absolute path + every element clickable on the Dir top-line modeline-equivalent row: absolute workspace path segments (root `/`, first absolute component `/tmp`, workspace base, nested/current segment), exact absolute Dir navigation title/listing/row/history, long-path truncation + horizontal scroll with hit-testing mapped to correct clipped segment around the close-x slot, pinned root/blank no-op clicks, token/workspace non-leak. |
| `158-top-followup.sh` | fast + full | E2E real-Wayland | Todo 120 owner follow-up for built-in top: direct `M`/`P` memory/CPU sorts (script + live rawkey shift tokens, repeat direction toggles, `s m`/`s p` intact), `1` per-CPU `%Cpu` line toggle + aggregate fallback, `m` MiB Mem/MiB Swap line toggle, command-list/A-x/describe-key discovery (processes-scoped only), dynamic header-row click/scroll geometry, header-aware view-scroll clamp, scrollbar drag/arrow/hit-testing restricted to process-table viewport across toggles, dark/light PPM gutter-top evidence, surface scoping on editable, secret/token/log non-leak. |
| `160-display-buffer-keys.sh` | fast + full | E2E real-Wayland | Todo 125 uniform display/view-buffer ("div" buffer) loose standard: `q` bury plus usual line/page/Home/End scroll keys across top (main table/header geometry/boundaries/cursor/filter/sort preserved, line/End/Home page log actions, `PageDown`/`Backspace` paging, `g`/`Space` refresh and describe-key `top refresh`), Dir, Code (`Space`/`Backspace` page scroll + describe-key `scroll down`/`scroll up` in Bred Code mode), Markdown, VC, Man, Samples (line/Home/End/page), Options, Buffers, Describe Buffer, About, Describe Command, Messages, and Test Buf (shell/compile output views are editable transient buffers per todo 154/155: `q` bury remains, Compile keeps Space/Backspace scroll overrides, Shell routes Space/Backspace to editing); single-buffer top `q` no-op, detail-overlay `q` close precedence, editable/prompt/y-n/overlay non-interference, describe-key mapping, dark/light PPM/step evidence, token/process-secret non-leak. |
| `161-per-pane-modelines.sh` | fast + full | E2E real-Wayland | Todo 127/129 per-pane modelines: non-Dir panes in single/vertical/horizontal splits render their own top modeline row with mode/save/modified/disk metadata, visible basename-only editable left labels with right-aligned home-shortened editable dir (per-pane cwd, save-as updates one pane) and unchanged Dir/Code/processes labels, and close `x` visible on focused/hovered panes; Dir panes use one pinned path-header top line (no extra modeline row) with conditional clear tick icon and close `x`; close x closes editable/Dir/Markdown/VC/About built-ins via normal close-buffer semantics (dirty inline prompt, Code/top close-buffer requests), close precedence over focus/path/clear; modeline click focus/no-op, hit boundaries, pane-local scroll/damage, edit/undo/save and owner-only `[disk]`, scale2/modern/dark/light/windowed/tiny PPMs, hidden-tab/blank geometry, partial/full redraw parity including Dir marks/clear icon, and token/secret non-leak. |
| `191-modeline-basename.sh` | fast + full | E2E real-Wayland | Todo 161 editable modeline left label basename-only: service relative/nested, absolute and HOME-under file buffers show basename only with unchanged right home-shortened dir link (PPM left-label + right-dir pixels), edit/undo modified+save and `[disk]` suffix keep basename, Dir/Markdown/About/output labels unchanged, core/no-service scratch/nested scenario/absolute file-arg basename labels with right dir links, token/secret/path non-leak. |
| `194-global-keys-everywhere.sh` | fast + full | E2E real-Wayland | Todo 162 centralized global key/chord routing (`C-x C-c`/`C-x C-z` safe quit/restart-alias via `host_quit_request_event` source/keyseq from About/special/core/clean/dirty/busy prompts; global matrix `C-x C-s/f/k/b/A-b/j`, `C-o`, `C-h k/a/C-a/c/b/s/u`, `A-x`, `A-$`, profile bindings from About and open-file prompts (cancel prompt before global command), Code prompt `C-h` matrix including `C-h s` draft preservation and profile `C-h t`, root `C-x`/`C-c` service shortcuts from Code prompt (`C-x d/C-w/b/a/</v v/i/l/2`, `C-c A-r`), pending/unbound `C-x z` across About/Options/Buffers/Man/VC/Messages/Describe/Describe Cmd/Describe Key/ASCII/Dir/Markdown/output/core; prompts/overlays/context-menu preemption; preserved About/Options/prompt/y-n/describe-key local semantics), PPM/ink and token non-leak. |
| `162-profile-go-cwd.sh` | fast + full | E2E real-Wayland | Todo 106 profile go/place target resolution relative to active buffer current dir (not host `--work` root): focused Dir outside `--work` with profile `go`/place commands (home `:tmp/` place vs root `/tmp/` absolute `resolved_path`; custom `C-c t`/`C-c T` / `A-g t`/`A-g T`/`A-g L`-style bindings) sends distinct correct active-relative `open-dir` requests (`tmp` vs `../../root/tmp`, replace:true), logs `host_profile_command ... target="..." ok=1`, and preserves alias/absolute fallback; extends 085 profile-config coverage. |
| `168-dir-profile-go.sh` | fast + full | E2E real-Wayland | Todo 140 profile `go`/`A-g t` (`go tmp`) from every Dir buffer kind: editable baseline, workspace Dir, Dir subdir, outside-work Dir, `@home`/`@samples` alias Dirs (absolute target no longer requires current-dir base/no `no_buffer`), split-pane Dir, restored relative/absolute Dir with mismatched restored `focus` vs active pane, open-file `go` marker target, and explicit missing target `host_profile_command ... ok=0 reason=request_failed` + service error; asserts `window_request op=open-dir/open-file ... replace:true`, resolved Dir current_dir/header target, inactive split pane preserved, PPM ink and token/secret/log non-leak. |
| `169-dir-numeric-names.sh` | fast + full | E2E real-Wayland | Todo 142 Dir byte-exact numeric/leading-zero names with existing sibling `2`: `+` `dir-mkdir` script `text 02`/`002`, real rawkey `0`+`4` and clipboard paste `05`, `dir-create` `02.txt`/nested `parent/02.txt`, absolute Dir `03` beside `3`, rename `002`→`020`, copy `02`→`0202`, exact-collision `already_exists` refusals (`2`, `2.txt`, rename/copy to `2`, re-mkdir `02`) with literal error path and no mutation, exact `host_prompt` text/request `"name"`/`host_dir_op`/`host_prompt_result`/listing selection/marks/header evidence, PPM ink and token non-leak. |
| `171-close-all-buffers.sh` | fast + full | E2E real-Wayland | Todo 141 global `close buffer`/`C-x k` across Code/container-backed sessions, shell/compile output, top/processes, host prompts, persistent builtins, Dir, Markdown and editable buffers; metadata `contexts=service,core modes=global`; C-x k/A-x/command run/profile/C-c k/describe-key routing; real container-backed Code stop only its own supervisor/container leaving other session alive; output cancel, processes sampler stop, prompt/builtin special close, dirty editable y/n prompt, ring/fallback close, PPM ink and token/supervisor-secret non-leak. |
| `172-goto-trich-cwd.sh` | fast + full | E2E real-Wayland | Todo 147 `A-g e`/`goto trich` opens the resolved checkout/app directory as an absolute normalized open-dir target from every focused surface/buffer under the 106 per-buffer cwd model (editable/Dir in repo subdir, Dir/file in `~/tmp`, outside-workspace Dir, profile `go tmp` place, `@home` alias Dir, split panes, Markdown, shell output, Code, restored relative/absolute split Dir with mismatched focus); asserts `host_goto ... path=<checkout> ok=1 response_ok=1 result=ok`, `window_request op=open-dir` absolute path, active `Dir <checkout>` listing entries, `A-g t` still lands tmp, `command run open dir` explicit workspace base still opens workspace root, direct/A-x goto trich dispatch, PPM ink and token/secret non-leak. |
| `173-dir-size-highlight.sh` | fast + full | E2E real-Wayland | Todo 144 Bred `dir-size-thou` Dir size column thousands-group highlight: `<1000` plain; `1000..999999` highlighted thousands group + plain remainder; `>=1000000` plain millions + padded highlighted thousands group + plain remainder; no comma separators; files/directories/links/marked/selected rows; right alignment and >9-digit clipping; unknown stat `?` plain; dark/light/modern-dark/modern-light PPM segment colors (existing palette syntax keyword = Bred `--clr-syntax1` mapping); live theme switch PPM equality; partial/full redraw parity; narrow/x-scroll clipping; scale=2; pointer size-cell hit unchanged; token/secret non-leak. |
| `174-cancelled-quit-close-buffer.sh` | fast + full | E2E real-Wayland | Todo 146 cancelled exit/restart guard then `C-x k` close-buffer prompt state isolation: full quit-prompt clear on Escape/`C-g`/`c`/`C`/pointer cancel, `C-x k` while quit-busy/quit-unsaved active (cancel prompt only, no request), `C-h k` prompt replacement; later `C-x k` on clean buffer closes directly and on dirty active target opens only single-buffer `close-buffer` prompt (`Save buffer before closing?`, target view only, no quit list/restart wording), y saves only active on success / save failure stays open dirty + yell/no close, n discards only active, pointer cancel/no/yes; multi-dirty isolation, `--no-restore-save` restart command/busy→dirty/quit command/window-close origins; logs `host_prompt_result kind=close-buffer` (no `close-buffer` dialog list/stale state), PPM frames and token non-leak. |
| `175-docker-ui.sh` | fast + full | E2E real-Wayland | Todo 136 native host-only Docker Containers/Details UI over the additive 135 service `docker` op contract: `docker` list/open/reuse, row selection/scroll, `g`/`Enter`/click detail, `o` other-pane, `b` back, split/tab/windowed updates, capability/role/unavailable/empty/loading/error/timeout/truncated/cancelled/stale isolation; deferred stop owner policy (`stop_enabled:false`/`stop_policy:deferred`/`owner_approval_required`, `capability_denied`/`no_mutation`, no stop op) plus approved fake-service y/n/Escape stop confirm success/error/stale handling; sanitizer controls/ANSI/secrets/URL/path redaction and host logs; themes dark/light/modern-dark/modern-light, narrow/tiny/scale2/windowed, partial/full PPM parity; token/secret non-leak. |
| `176-assist-spacing-headers.sh` | fast + full | E2E real-Wayland | Todo 148 Bred Assist spacing + section-header `--clr-fill` backgrounds: shared row geometry (outer 0.5rem padding, 0.5rem section gaps, 0.25rem padded header bands with `status_bg` fill, 0.25rem body padding + 1px fill border-bottom, 2rem end spacer, inset text/footer/ellipsis widths, pixel-height-aware scroll/reveal), exact `assist geometry` log assertions, header fill/background/gap/border PPM pixel counts all four palettes, pointer hit/gap consume/scroll bottom, tiny/narrow/small/split/scale2, partial/full redraw parity, hidden-Assist hash stability, token/secret non-leak. |
| `177-active-line-color.sh` | fast + full | E2E real-Wayland | Todo 128/164 Bred active-line underline cursor-color parity: core-local and service editable focused underline/cursor equals exact `cursor` color, now the focused current-line gutter-number orange (`active_line == cursor == gutter_active_fg`) in all four palettes (Solarized dark/light, modern dark/light), inactive panes use `active_line_dim` (40% orange over background), old blue/red active-line colors absent, cursor bar geometry preserved, split focus swap, live theme switch, partial/full redraw PPM byte parity, token/secret non-leak. |
| `178-describe-key-ascii.sh` | fast + full | E2E real-Wayland | Todo 131 host-local Describe Key buffer and ASCII chart utility: `C-h k`/describe key capture prompt preserved then opens/reuses pane-local Describe Key view with key/command/description/context/mode/surface/found, truthful source file/symbol (`host_commands[]`) and unavailable line, no duplicate `[describe_key: ...]` echo-area suffix while active/after close, `s` -> `source` open-file/no-source/no-service/missing-source safe paths, close/bury/scroll/page/refresh/script hooks and overlay lifecycle; `ascii` unbound command opens reusable read-only static 0..127 4x32 (adaptive narrow/verbose) table with D/H/B/O/C/ctrl/spec/long columns, default/hide vs `v`/toggle verbose, `g`/refresh cache generations, core+service splits/focus/bury/close, wheel/scrollbar/page/scroll keys; dark/light/modern-dark/modern-light/scale2/narrow PPM parity, source/profile fixtures, redaction/no raw controls/tokens and no unexpected service mutation ops. |
| `179-clear-on-input.sh` | fast + full | E2E real-Wayland | Todo 134 typing clears say/yell/echo/shrug/hot-yell/pending-derived status like Bred `Mess.echoMore`: service/core script text/key/command, real Wayland rawkey text input, host hot-bar PPM clear, save/core `Saved` and completion echo clear with repeat-save reassert, pending `C-x` prefix precedence/escape, prompt/overlay typing keeps prompt text, special Messages picker/scroll and Dir key clear, Messages history retains redacted entries, token/secret non-leak. |
| `180-ruler-guide.sh` | fast + full | E2E real-Wayland | Todo 137 Bred ext/ruler parity: additive `ruler.enabled` default true + `ruler.col` default 100 schema/parity; service editable and core-local vertical guide at gutter/text/scroll/zoom/scale2 geometry with one-logical-pixel line color in dark/light/modern-dark/modern-light; disabled/col0/offscreen/narrow/scroll-past hidden equality; Dir non-editable no-ruler; modeline/cursor/active-line/selection unchanged (ruler-column-only PPM diffs); profile/global/Options live changes + pending bridge; `enable ruler`/`buffer enable ruler` commands, command list/A-x/Options metadata/redacted logs and window-only per-buffer override; partial-vs-full redraw parity (`--verify-frame-parity`); token/secret non-leak. |
| `181-first-line-mode.sh` | fast + full | E2E real-Wayland | Todo 149 Bred-compatible first-line mode detection: shebang prefixes (`#!/bin/sh`, `#!/bin/bash`, `#!/usr/bin/env bash`, `#!/usr/bin/make`, `#!/usr/bin/env python`), node/gjs regex (`env node`, `/usr/bin/node`, `env -S node`, `gjs`), Emacs `-*- mode: ... -*-` / `-*- sh -*-` / unknown ignored, filename precedence over/fallback under extension, `env sh`/`dash`/BOM/leading-blank/empty/CRLF/long-line/binary/invalid-UTF-8 safety, core + service legacy/windowed/large scrolled first_line metadata, modeline/icon/gutter/syntax/Assist/Buffers/Describe agreement, cwd focus, save-as rename, modified-on-disk reload, restore/windowed restore, dark/light/modern/narrow/scale2 PPMs, and first-line/content/token non-leak. |
| `182-dir-pane-edges.sh` | fast + full | E2E real-Wayland | Todo 158 Dir support for top/bottom of pane (`A-,`/`A-.`): visible first/last real listing row excluding pinned path header, scroll/first_line preservation, long/windowed listings, command table/A-x/describe-key/profile/script/rawkey paths, marks/sort/filter/header preservation, empty/filter-no-match/short/tiny-pane no-ops, `@samples`/`@home` aliases, split focus isolation, read-only `capability_denied` no mutation/seq bump, legacy+windowed, PPM/status/log/token/path non-leak. |
| `183-cu-open-file-at-point.sh` | fast + full | E2E real-Wayland | Todo 159 Bred `C-u` universal argument open-file at point: `C-u` arg 4 / `C-u C-u` arg 16, pending `C-u`/`C-u C-x` display/cancel/consume, `C-u C-x C-f` + command + A-x execute + profile binding + live rawkey, `U.urlAt` token at cursor (`file://`, `%20` decode, `~/`, `/`, ANSI SGR strip, token boundaries/punctuation, relative/https/empty/space/oversized/NUL/invalid UTF-8, `file://host` pathname and query strip), dim ghost placeholder panel + Enter exact open/edit/Tab/cancel no mutation, non-editable Dir blank, prompt-local `C-u` universal argument without clearing typed text and Bred-style `C-a` `C-k` clear, dark/light/modern/narrow/scale2 PPM, logs/path/token non-leak. |
| `184-context-menu.sh` | fast + full | E2E real-Wayland | Todo 160 native Bred-style right-click context menu: right-click open/cancel/key/outside/disabled no-mutation and point/selection preservation, item set/key hints/enable matrix (Cut/Copy/Paste, Spell Check Word via 151 click routing, Run Line/Code Shell/Other Pane via 150 contracts, parent/bury, omitted Annotate/Hex/devtools), clicked-pane targeting in splits, Dir/Output mode items, pointer precedence/cursor/no movement, geometry clamp/narrow/tiny/scroll/scale2, four-palette PPM colors and partial/full redraw parity, resize/view-close invalidation, core/A-x/profile/describe-key/command-list parity, bounded redacted logs and token/buffer/content non-leak, host unit layout/hash/code-at-click helpers. |
| `185-shellrun-pane-reuse.sh` | fast + full | E2E real-Wayland | Todo 150 shell-run/compile/runline output replaces focused pane with no area tabs (todo 157) and reuses matching idle output buffer: startup prompt open-file/runline/compile/shell repeated-command same output view id + q-bury source return in one area; repeat runline; split pane only active pane replaced with output while other pane stays editable; narrow width + scale=2 PPM dims/ink; `host_runline`/`host_prompt_result` carry `active_view` only (no tab fields/op=tab); token/env-secret log/PPM non-leak. |
| `186-spell-word-at-point.sh` | full only (`# fast: 0`) | E2E real-Wayland | Todo 151 Bred offline spell check parity: host-local C spell backend + vendored frequency dictionary (82,765 entries; MIT/provenance) with fixture and bundled default asset loader, deterministic sync/loading/missing/error states; `spell check word` prompt (`Check spelling of`, Enter/Escape/empty/UTF-8/secret redaction), `spell check word at point` A-$ real rawkey Alt+Shift+4 + script/A-x/profile/describe-key/command-list dispatch, `spell check word at click` pointer fallback (`context_menu=none`), Bred `wordAt` extraction boundaries/space/double/single-leading-space/tabs/UTF-8/long token/punctuation/apostrophe/hyphen/empty, `OK` vs frequency-ranked top + `(OR  ...)` alternatives/ellipsis/`??` formatting, Dir/Code/output/Markdown read-only no-ops, status/messages/logs redaction and token/buffer non-leak, dark/light/modern/narrow/scale2 PPM evidence. |
| `187-output-footer-modeline.sh` | fast + full | E2E real-Wayland | Todo 152/155 shell/compile output busy/done footer + modeline busy/exit indicator and editable modeline directory/cursor/footer separation: trailing content-end footer after the final output line with real 🌊 emoji (U+1F30A via font fallback) for busy and check/cross/skull/question icons, `BUSY`/`0`/code/`ERR <safe>`/`?`, `--clr-busy`-equivalent busy background (`prompt_bg`), right-aligned front-truncated cwd, modeline `busy`/`exit 0`/`exit N`/`exit err`/`exit ?`; running→exit0/exit7/error/interrupt/rerun live transitions; compile/scib/runline/run-code/region; footer content-end scroll/visibility/clamp/pixels/pointer no-op/content click/scrollbar/diagnostics; dark/light/modern-dark/modern-light/narrow/tiny/split/windowed/hidden-tab/scale2 PPMs; partial/full redraw parity; bounded redacted `host_output_footer` logs and token/secret/path non-leak. |
| `188-pointer-cursor-reset.sh` | fast + full | E2E real-Wayland | Todo 153 pointer cursor reset/reapply parity: scripted real pointer enter/move/leave/click/wheel/key/theme/zoom/focus/resize transitions over rendered Markdown links (inline/wrapped/scrolled/reload/redirect/prompt overlay), About/Man/VC/Assist/Dir/Buffers/Options/modeline/scrollbar/editable gutter/text; pointer→default reset on off-link motion, click redirects, stationary-pointer wheel/layout/theme/zoom/focus/resize, leave/re-enter and rapid motion; additive `host_cursor` apply/reset `source`/`reason`/`fallback`/`requested` logs, default-arrow fallback with missing pointer/text cursors (valid Xcursor theme), scale=2 private Weston, PPM ink + token/secret non-leak. |
| `195-close-x-icon-match.sh` | fast + full | E2E real-Wayland | Todo 168/172 per-pane modeline/Dir header close `x` uses the shared close-x glyph geometry/stroke/optical size but regular Bred-like text/icon colour (window titlebar close `text_dim` matching other window controls; modeline/Dir close focused `text_emph` / unfocused `text_primary`), never red `SYN_ERROR`: PPM pixel mask/colour parity and red absence across dark/light/modern-dark/modern-light palettes, focused editable vs hidden unfocused Dir vs hovered Dir vs hovered unfocused editable visibility, split panes, scale=2 private Weston, narrow close-slot hide with no stray tokens, and close-buffer click actions for editable/Dir views. |
| `197-modeline-fill.sh` | fast + full | E2E real-Wayland | Todo 165 Bred-style modeline fill + regular-size modeline text: PPM probes assert modeline bottom row is uniform `status_bg` with no `status_border`/`pane_focus_border` strip across focused/unfocused/split, Dir headers, output busy/exit modelines, core/no-service, all four palettes and scale=2 private Weston, while mode/save/close icons, labels, dir links and path text remain visible with regular glyph top/bottom padding; host unit test checks row fill across all palettes/focus/scale. |
| `198-column-indicator.sh` | fast + full | E2E real-Wayland | Todo 167/169 Bred-style column indicator overlay (`C<col>`) at the top-right of focused editable pane content (service panes + core local fallback), 0-based display/visual column (flush-left `C0`, column 1 `C1`, column 10 `C10`) across motions/edits/tab stops/wide chars/h-scroll, pointer click-through, prompt panel + context menu overlay precedence, split focus swap and non-editable Dir hiding, all four palettes, scale=2 private Weston, narrow/tiny hide, live theme update, partial/full redraw PPM byte parity, bounded content-free logs/hash and token/secret non-leak. |
| `199-modeline-dir-link.sh` | fast + full | E2E real-Wayland | Todo 170 editable/core modeline right-dir per-segment links: home-shortened display preserved, each rendered component including leading `~` (opens HOME) opens its absolute directory via existing open-dir request, separators/tail-fit ellipsis non-link, hover background highlight and hand cursor, tail truncation mapping, split focus, four palettes, scale=2 private Weston, core/no-service no-op boundary, PPM/log/pointer evidence and token/home-path non-leak. |
| `200-initial-window-presentation.sh` | fast + full | E2E real-Wayland | Todo 171 initial-window presentation reliability: exit-after-ready configure/ack/commit/flush/roundtrip/PPM ordering, five live event-loop launches asserting post-map `first_expose` + forced full-damage redraw + frame callback without frame-wait timeout, maximized configure-gated redraw, bounded safe startup logs; GNOME repro checklist in `STARTUP-PRESENTATION.md`. |
| `201-code-per-dir.sh` | fast + full | E2E real-Wayland | Code command per-directory (Bred parity): from Dir/editable in dir A focuses existing Code buffer for A or creates with work=A; dir B gets its own Code buffer; returning to A focuses A; other prompts/new-code behavior unchanged; explicit work requests/logs and token non-leak. |
| `215-fresh-code-initial-prompt.sh` | fast + full | E2E real-Wayland | Fresh `code` and `new code session` prompts create the session with bounded single-line Bred `shortTitle` and immediately submit the full multiline/long input as the initial `code-prompt` (no empty prompt reopen, host_code_initial_prompt send log); script `code-new <title>` remains title-only. |
| `202-test-buf.sh` | fast + full | E2E real-Wayland | Todo 173 native Test Buf (`test buf` command/`test-buf` builtin surface titled `Test Buf`): core/no-service + service lifecycle/open/reuse/bury/close/ring/direct builtin reconnect, regular display/view-buffer key semantics (Escape/C-g no close/bury, q safe bury via shared display-buffer rule, usual line/page/Home/End scroll keys, C-x k close, C-x C-b bury, C-x b/Buffers/ring switch, modeline close, C-x A-b activate), all rich sections/targets/native Theme Palette role+theme+hex geometry, hover circle, resize drag + split clone view state, shared move toggle across split panes, clickable spans/yell/split/embedded-panel+code/Dir nav/emph text sample, real right-edge scrollbar geometry/colors/PPM/click/drag/key+wheel scroll sync across all 16 palettes/scale2/narrow/tiny/split/core/service, shared About builtin scrollbar gap core+service, partial/full redraw parity, secret/env log+PPM non-leak |
| `203-code-tooltip-meta.sh` | fast + full | E2E real-Wayland | Code transcript UI polish: selected Code rows have no per-row background highlight while selection/action chips/metadata/keys still work, date/model metadata rows render at 0.9x font, hovering a message date shows a bottom-left fill/text-border overlay tooltip with full local date and restores exact pixels on leave, the tooltip shifts flush to the hovered frame/pane right edge near the bottom-left (16 logical px margin, pane x=395 rather than window x=400) and flips back along the same clickable under-bar model label, Code modeline `⚡<agent>` bolt/label spacing keeps the bolt closer to its label than the docker link (Bred-like 1.5 line-height/22px), visual text selection survives service view updates during drag and after release (still copyable), partial/full redraw PPM parity and token non-leak. |
| `204-code-busy-wave.sh` | fast + full | E2E real-Wayland | Code busy status strip draws the real 🌊 emoji (U+1F30A) instead of the old procedural wave lines: color emoji font path asserts visible blue-ish color ink; minimal-font path asserts theme blue syntax/type accent (not text_primary grey); follows palette switching, idle OK unchanged, PPM/log/token non-leak. |
| `205-code-hscroll-message-anchor.sh` | fast + full | E2E real-Wayland | Code message rows stay anchored to wrapped boxes under horizontal scroll (leading characters preserved, short messages not blank), long tool rows still scroll; selection/copy after hscroll intact. |
| `206-code-tool-details.sh` | fast + full | E2E real-Wayland | Code tool rows draw Bred-style disclosure arrows (`▾`/`▸`/`➔`) instead of literal `Tool`, emphasise the leading tool word, and toggle output/diff detail rows by clicking the arrow or leading word (open/closed PPM and service `code-row toggle-details` logs). |
| `220-code-instructions-fold.sh` | fast + full | E2E real-Wayland | Code `📜 instructions updated` notes fold behind a tool-style disclosure arrow: folded summary and expanded wrapped detail rows stay within pane width with zero horizontal scroll (`scroll-x` clamp/`max_line_cols`), arrow/leading-phrase clicks toggle via `code-row toggle-details`, open/closed PPM frames match, and cursor probes show hand pointer only on the disclosure handle. |
| `221-prompt-cp-cn.sh` | fast + full | E2E real-Wayland | Prompt editor `C-p`/`C-n` move point to previous/next line in multiline Code prompt and shell prompt without recalling history or changing text; `A-p`/`A-n` recall/restore prompt history and draft (history metadata/placeholder untouched by `C-p`/`C-n`), no service event leak during prompt motion, token non-leak. |
| `244-prompt-multiline-wrap.sh` | fast + full | E2E real-Wayland | Multiline prompt panels (Code Prompt and shell/scib prompt) soft-wrap long input lines at the input display width: wrapped visual rows grow the panel, earlier lines keep their positions, Home moves to wrapped offset 0 without changing wrap rows, pointer clicks on wrapped continuation rows map back to logical offsets with `scroll_col=0`; PPM and token non-leak. |
| `245-attention-focus-row.sh` | fast + full | E2E real-Wayland | Attention buffer Enter on a stopped tool-error item (turn ended on an unrecovered failed tool) focuses its Code view and selects/reveals the `part:<id>:tool-error` row; collapsed tool details open for the target, with pane scroll/selection/PPM/token assertions. |
| `222-search-buffers-lines.sh` | fast + full | E2E real-Wayland | Bred search-buffers/search-lines extensions + search-files gaps: `search buffers`/`match buffers`/`search lines`/`match lines` commands, case-insensitive live buffer/line results with name/line/offset metadata, shared lines prompt history, Enter jump, `g` rerun, `o` other-pane split, search-files default non-recursive/recursive commands, `C-u` recurse toggle, `core.search.files.recurse` option, `g`/`o` in file results, token/log non-leak. |
| `226-buffers-search-as-buffers.sh` | fast + full | E2E real-Wayland | Buffer-UI ownership: `C-x b` Switch-to-Buffer prompt/filter input row renders inside the pane Buffers buffer (not echo/status; visible pane row log + typing/Backspace edit, Escape returns to prior buffer), and `search buffers` results open as a pane-local builtin `search` buffer (service builtin open/ring, modeline hidden, header/rows, truthful Buffers list row/focus/activate/Enter open, buried buffer remains listed) instead of a window overlay; PPM ink/change, query/token non-leak. |
| `227-search-followups.sh` | fast + full | E2E real-Wayland | Search/buffers UI follow-ups: Switch-to-Buffer/Search modeline suppression with editable modeline restored after opening a result, Bred prompt titles (`Search Buffers`/`Search lines`/`Search files [recursively]`), Search Files header resolving `.` to the actual home-shortened directory with clickable per-element path links (click opens the Dir), and query/token non-leak. |
| `228-prompt-history-persist.sh` | fast + full | E2E real-Wayland | Prompt histories persist across host restarts in per-profile hist.json (0600): top filter, dir, shell, compile, search files/lines, execute/cmd recall/JSON/key checks, count-only store logs, and scripted-host isolation without --history-file. |
| `233-code-question-record.sh` | fast + full | E2E real-Wayland | Code question custom field uses shared editor bindings (`A-f` word forward, `C-e`, `C-a`, `C-k`/`C-y` kill/yank), first Esc unfocuses custom and second Esc cancels pending question; cancelled question stays as disabled record block `▣ Questions (cancelled)` (store/render logs, inert key/click no requests, PPM changed frame, token non-leak). |
| `232-code-question-ui.sh` | fast + full | E2E real-Wayland | Bred-style inline Code question form: focused Code pane reserves/lays out `▣ Questions` fields/options/custom input/`[a]nswer [s]kip`; pointer single/multiple option toggles, custom focus plus typed text and Enter/key `a` answer payloads (`scope`, multi-select+custom arrays, scalar custom note), `[s]kip` action-row cancel, logs/PPM changed frames/token non-leak. |
| `231-profile-scoped-bindings.sh` | fast + full | E2E real-Wayland | Profile `bindings[].surfaces` scope: processes-scoped `q` -> `quit` resolves in describe-key/describe-bindings (listed under Mode, no Profile section) and quits host via script/rawkey while detail overlay, filter prompt, editable typing and unscoped bindings keep local/global precedence; context service stays alive for reattach. |
| `232-apt-browser.sh` | fast + full | E2E real-Wayland | Native Apt browser over the additive Go service `apt` op: `apt search` prompt/history persist+recall/empty-term error; Apt Search Result `apt-search` editable output view, comment-colored package prefix, Bred keys `Enter`/`e` info, `c`/`l` contents, `i` install, `o` info other pane, `r` remove, `n`/`p` line nav, `q` bury, `Space`/`Backspace` scroll; `apt-info`/`apt-contents`/`apt-install`/`apt-remove` surfaces/titles; contents `Enter`/`o` open-file current/other-pane adjacent reuse or split; direct pointer click + pointer cursor image on search package prefix -> info (else select) and contents row -> open; bare-Enter visible-placeholder submit; command registry `apt search`/`info`/`info in other pane`/`contents`/`install`/`remove`/`open`/`open in other pane`/`next line`/`previous line`; capability denial without host token; exact fake `apt-cache`/`dpkg`/`sudo -n apt-get --yes` argv and filtered env; dark/light/windowed PPM and token/secret non-leak. |
| `240-editor-command-parity.sh` | fast + full | E2E real-Wayland | GAP-20 Bred editor command registry parity + single-source `host_editable_bindings[]` metadata (describe-bindings/describe-key/key-bound lookup): `line end`/`line start`/`forward`/`backward`/`next line`/`previous line`/`word forward`/`word backward`/`delete next char`/`delete previous char`/`self insert`/`page forward or self insert`/`page backward or self insert` command-list metadata, A-x/command/profile-binding execution routing to core edit commands, printable-key self-insert, paging-vs-insert branch, PPM and token non-leak. |
| `246-context-pct-unknown-tokens.sh` | fast + full | E2E real-Wayland | Code under-bar token/context strip omits the guessed `0%` placeholder when step usage is unknown/unrestored (model limit known, tokens=0 -> `text=""`), and renders `T:1600 1%` once tokens and catalog limit are both known; PPM ink. |
| `243-code-subagents-filter.sh` | fast + full | E2E real-Wayland | Bred `code subagents filter` in Code Assist: Main-row `≡`/`▽` glyph cell toggles all vs running-only lanes in both Subagents and Subsessions, per-root-session state survives lane switches and is isolated between Code buffers, host command and pointer-cell paths log host-only no-mutation on/off actions, finished lanes hide/restore, no editor click leak, PPM ink. |
| `242-sort-lines.sh` | fast + full | E2E real-Wayland | GAP-06 native line sorting: `sort buffer lines`/`sort lines` command-list metadata, A-x/command/profile-binding/script hooks, whole-buffer/region sort with mark orientation and empty-region fallback, trailing newline/empty/duplicate/CRLF handling, undo/redo apply events, no-op leaves buffer unmodified, Dir/Code non-editable guards/context mismatch with no workspace mutation, PPM and token/secret non-leak. |
| `243-overwrite-mode.sh` | fast + full | E2E real-Wayland | GAP-07 native overwrite mode: `toggle overwrite`/`Insert` command-list/describe-key/A-x/profile/script/rawkey token paths, core+service overwrite/insert typing, per-buffer isolation and split sharing, selection/undo/save bytes, service `overwrite` metadata logs, Dir/Code non-editable guards/context mismatch with no workspace mutation, PPM and token/secret non-leak. |
| `239-shell-interactive.sh` | fast + full | E2E real-Wayland | GAP-03 native persistent interactive Shell buffer: `shell` open/reuse singleton, typed Enter command entry, streaming/async busy/finish metadata, cwd updates, Up/Down/A-p/A-n history + `shell previous`/`shell next`, `shell clear`, `shell interrupt`, exit/g rerun/restart, `shell run`, no duplicate busy footer, absolute clickable Shell modeline dir, output auto-follow, close/reopen, error no-mutation (exited input/typing, blank Enter, context mismatch), script hooks, service view transcript/restore identity marker/secrets/token/env non-leak, PPM ink/change. |
| `237-compare-buffers.sh` | fast + full | E2E real-Wayland | GAP-02 native buffer comparison: `compare buffers` picker in the pane-local Buffers builtin (focus/title/filter/select/activate/Escape cancel), `Compare: a.txt ↔ b.txt` read-only patch view (separator/header/hunk/diff line rendering + PPM ink/change), identical message, empty-vs-nonempty diff, `e`/Enter/`compare goto` source mapping to A/B/context lines and header no-change, `o`/other-pane split, Dir non-text refusal, `compare` script/commands/registry, no source mutation, and logs/token/secret non-leak. |
| `233-outline-mode.sh` | fast + full | E2E real-Wayland | Bred `ext/outline` native Outline slice: Emacs modeline `-*- outline -*-` and `.outline` detection; heading decorator palette PPM matrix dark/light/`--no-syntax`/plain/narrow (1/2/3/4/6+ star levels, 5-star no-decorator gap, bare 6+ star, leading-space/non-heading default); `outline mode` window-only per-buffer override/idempotence/isolation; `outline foldable` service query at heading/non-heading point; modeline/Describe/Buffers metadata agreement in core and legacy/windowed service; token non-leak. |
| `229-assist-resize.sh` | fast + full | E2E real-Wayland | Assist sidebar horizontal divider drag (Bred `frameRight` resize): separator hit band excludes main scrollbar/content, live width + service main-pane resize, min/max column clamps, release persistence in `trich-window-state/v1` and restart restore, pointer-leave cancel with no stray requests, `resize-h` cursor over separator and reset on main/sidebar/leave, no click-through/row activation/set-point, narrow hidden no target, light/dark and scale=2 private Weston drag/cursor, partial/full redraw PPM parity, bounded token/secret-safe logs. |
| `207-code-main-tab.sh` | fast + full | E2E real-Wayland | Code `m`/`code main tab` Bred parity: lane -> root Main focus, Main -> running child then last-opened/last child, no-lane structured no-op, command registry path/focus logs/PPM change, and live stale-seq regressions (service seq bumped while host blocks on the script fifo; lane -> Main `m` still switches with no conflict, and a pointer click on a Code Assist Subagents row still switches to that lane with no conflict); Assist active lane row has no `"> "` row prefix and emphasises the leading sub name in `text_emph` while the description stays text-coloured (glyph-mask and colour PPM checks). |
| `208-code-s-s-stop.sh` | fast + full | E2E real-Wayland | Code `s`/`skip question or stop` Bred parity: pending question skip via `code-question` cancel (no stop), first `s` arms a 5s confirmation with `Again to stop agent` yell, second `s` on main/lane sends `code-interrupt` for that exact session and yells `Stopped agent`; command registry path, exactly three interrupts/no interrupt on question skip, PPM/status evidence. |
| `210-most-recent-agent.sh` | fast + full | E2E real-Wayland | Bred parity `most recent agent` (profile key `A-g a`, unbound default global command): command-list metadata, MRU ring cycle snapshot, preference for an off-screen agent over one visible in a split pane, manual-focus cycle restart, switching from non-Code editable buffers, all service buffer kinds (About/Options/Buffers/Messages/Describe/Describe Cmd/Describe Key/ASCII utilities/top/Dir/Markdown/output/prompts) without hidden-Code `Only agent`, `Run an agent first` / `Only agent` yells with no focus mutation on key and command paths, Bred looked-at MRU order/main-buffer lane mapping/unseen-buffer seeding, stale-seq busy-stream race A-g a still switches (no conflict stay-on-current), focus/service-focus logs and PPM ink. |
| `212-code-steer-pending.sh` | fast + full | E2E real-Wayland | Bred parity pending steer/queued prompt: service rows render as normal right-aligned `user` + `user-meta` rows (no legacy `Queued:` text/`queued-prompt` kind), hourglass `⏳` drawn in the user-meta date-line pending slot in the user accent colour with timestamp right-aligned, PPM ink/log checks. |
| `214-pane-divider-always.sh` | fast + full | E2E real-Wayland | Bred `.paneWW` interior separator parity: panes draw the thin `pane_divider` line (`text_dim` / Bred `--clr-text-light`) on right/bottom edges only where a neighboring pane exists in vertical/horizontal splits, focused/unfocused, and under a pane-local execute overlay, across dark/light/modern-dark/modern-light plus Assist; the focused pane keeps only its blue top bar with no blue left focus outline, the same rule draws under the top echo/status bar, and outer bottom/right edges and the Assist footer stay clear (no stray line above the reserved bottom row or separate-pane rule above VC/Dir footer entries). |
| `192-output-editable.sh` | fast + full | E2E real-Wayland | Read-only full-output shell/compile spool (windowed host): PTY stdin typing/Enter + Emacs `C-q` quoted insert (`C-q C-d` -> shell-stdin `\u0004`), basic ANSI control rendering, >64 KiB full output (`truncated=0`, `line_count=20002`, 64 MiB limit), read-only typing rejection (`key_empty`/shrug/no apply), sticky tail follow to end (`first_line > 19000`), point navigation `A-<`/`C-n`, `C-space` mark + `A-w` copy clipboard, cursor reveal, footer/modeline/output modeline cwd/PPM/token non-leak. |
| `196-active-line-cursor-orange.sh` | fast + full | E2E real-Wayland | Todo 164 active-line underline + cursor share the focused current-line gutter number orange (`active_line == cursor == gutter_active_fg`): core-local and service editable PPM probes across Solarized dark/light and modern dark/light, focused underline/cursor/gutter-number color parity, inactive-pane `active_line_dim` underline and documented dim-blue inactive gutter number, split focus swap, live theme switch, edit-cursor PPM change, token/secret non-leak. |
| `193-no-tab-host.sh` | fast + full | E2E real-Wayland | Todo 157 focused host no-tab slice: no area tab bar/row/colors/icons/geometry/hit/cursor/logs, panes y=0 full rows with top modeline at content_top, no `op=tab`, no `host_tab_bar`/`host_tab_action`/`host_dir_tab`/`tab_icon`, command registry/A-x/describe-key omit tab commands and old `C-t`/`A-1..A-9`/`C-x C-p` keys are unbound safe no-ops; C-x b/buffers/bury/ring/close-buffer + pane split/focus/resize/history + open-file/Dir/runline/compile/builtin stay live; legacy/windowed-light/narrow PPMs no full-width tab fill, token non-leak. |
| `163-top-options-polish.sh` | fast + full | E2E real-Wayland | Todo 064 built-in top options/polish: top.* option schema values through profile layers (sampling interval, sort defaults, command mode full/comm, summary visibility, hidden columns, units), Options overlay display/toggle/set/delete/reset with validation, bounded persisted filter prompt history, expanded top sort commands/keyboard/click parity, dynamic header geometry, theme/font zoom, pending/prompt precedence, and secret/token non-leak in logs/PPM. |
| `164-symbol-polish.sh` | fast + full | E2E real-Wayland | Todo 070 symbol overlay polish: goto-picker/workspace-symbol/references UTF-8 rune-boundary truncation with ellipsis and geometry fit, pointer click select/activate parity with keyboard, in-flight activation `searching` no-op messages, failed/references-timeout messages, light-theme/zoomed overlay PPMs, clean logs and token/absolute-path non-leak. |
| `165-code-profile-defaults.sh` | fast + full | E2E real-Wayland | Profile/global `code.provider.agent`/`code.model.agent`/`code.variant.agent`/`code.agent`/`code.thinking` options seed new Code session defaults in `code-session` create requests and status/session logs; untouched hosts without code options still create with agent only. |
| `249-code-default-options.sh` | fast + full | E2E real-Wayland | Code option defaults isolation and global default changes: per-buffer agent/model/thinking switches stay on that buffer (new Code buffers in the same dir use option defaults), `set global code model`/`set global code agent` pickers, `toggle global code thinking`, Options overlay global-scope `code.thinking` enum and `code.model.agent` row picker activation/cancel, live defaults for subsequent creates, and `option_changes` global persistence. |
| `250-option-string-edit.sh` | fast + full | E2E real-Wayland | Options overlay string option editing: Enter/e opens prefilled option-edit prompt, prompt C-u universal argument (no clear) + C-a C-k clear + typed value submits into profile/global target layer, Escape cancels no mutation, bridge `option_changes` persistence, sensitive option refusal/no prompt/no value logs, secret non-leak. |
| `251-cu-editor-universal.sh` | fast + full | E2E real-Wayland | Bred C-u universal argument across editable service buffers and prompts: C-u C-f/C-b four-char motion, C-u A-f four-word motion, C-u C-n/C-p four-line goal-column motion, C-u A-d/A-Backspace combined four-word kill, C-u self-insert x/Space/slash/brace repeat, C-u C-x Tab rigid four-space indent, C-u C-c ; uncomment only for u=4, C-u C-x ] four-page motion, C-u C-space mark pop, C-u A-x delete-word command arg, C-u C-n Dir delta=4, prompt C-u C-f/A-d/C-q/C-space and universal logs, C-u enable ruler / highlight occurrences and buffer variants set disabled for u=4 and enabled for repeated C-u; file/PPM evidence and token non-leak. |
| `166-modified-on-disk-popup.sh` | fast + full | E2E real-Wayland | Todo 133 host-only prominent Bred-style `Buffer modified on disk` popup for editable and rendered Markdown panes: geometry/draw/visual-hash/partial-full redraw parity, split pane independence, pointer body consume/button cursor/scale/narrow/tiny clipping, popup Revert/Overwrite dirty-confirm/save-overwrite safety, clean direct revert, Markdown Revert/Reload no-write, denied/clean/from-buffer no-popup, dark/light/modern/scale2/windowed/no-tab PPMs, bounded safe `host_disk_popup` logs and token/content/path non-leak. |
| `167-prompt-panel.sh` | fast + full | E2E real-Wayland | Todo 138 prominent Bred-style editable prompt panel above the buffer: compile `C-c c`/command panel geometry/title/icon (`Compile Command in <dir>`), inset distinct-fill input field with background outer padding (geometry/PPM), visible editor cursor tracking typing/Left/Home/mid-insert/wrapped long input, shifted content rows and cancel baseline PPM, submit/history/paste/C-g/Escape and compile-vs-shell history separation, open-file under suggestions/recents, save-as/dir-filter/code-prompt panel parity, pointer text/pointer/default hover + input click cursor placement + suggestion click + header/outside absorption, dark/light/modern-dark/modern-light/windowed/narrow/tiny/split/no-tab/scale=2 PPM geometry, y/n + goto-line inline-band compose, redraw parity and token/workspace non-leak. |

## Top-level suite cases (`--with-toplevel`)

The 5 manifest-scheduled top-level cases below are all full-tier cases (0 in
the fast worker subset). The extra top-level scripts in `host-wayland/` are
standalone/direct helpers or wrappers as noted under Runner defaults above.

| Case | Tier | Class | Coverage / mapping |
|---|---|---|---|
| `test-clipboard.sh` | full (`--with-toplevel`) | E2E real-Wayland | Editable region/clipboard/kill-ring: host shortcuts + command table + script clipboard hooks + kill-ring/log assertions + byte-exact save/undo/redo + read-only Code/Dir safety + no-focus fallback + real `wl_data_device` selection write. |
| `test-saveas.sh` | full (`--with-toplevel`) | E2E real-Wayland | Save-as/new/overwrite/revert/path-safety/Code/Dir coverage: prompt default/inline editing/cursor, new file, overwrite confirm/cancel, A-x save as/revert commands, outside path/errors/invalid syntax/binary/symlink safety, read-only/Code/Dir safety, dirty revert confirm/cancel, external disk reload/point/no-write, clean/missing errors, legacy/windowed, PPM/log/token non-leak. |
| `test-editops-legacy.sh` | full (`--with-toplevel`) | E2E real-Wayland (split case) | Independent runner case for `test-editops.sh` legacy mode; all phase 1–7 edit/comment/trim/hscroll/wide/PPM/security assertions preserved. |
| `test-editops-windowed.sh` | full (`--with-toplevel`) | E2E real-Wayland (split case) | Independent runner case for `test-editops.sh` windowed mode; same assertions as legacy with `--windowed-view`. |
| `test-keys.sh` | full (`--with-toplevel`) | E2E real-Wayland | Live xkb/rawkey key event path: synthetic evdev keycodes/modifier state, C-x A-b, Ctrl-leftover/Meta/Mod4/Shift variants, modifier pending-prefix preservation, live A-g l/e/d/h, C-o pane next/split, prompt C-x C-j, unbound A-g shrug, modifier/token/function-key repeat suppression, search exit, pending C-x status/PPM, token/absolute-path non-leak; real F1-F24 function-key tokenization (F1/F8/F12/F13/F24 rawkey incl. test-only xkb extra map for FK13-24, C-/A-/C-A-F8 chords), F8 -> shell command in buffer profile binding, key F8 script equivalence, pending C-x/C-h/C-c/A-g + F8 empty-key/shrug resolution, and live C-h k describe-key capture found=1 (F8/chord C-F8)/unbound=0 across editable/Dir/Code with status/PPM evidence. |

## Logic-go stages (`logic-go/test.sh`)

Stage list and tier membership from `logic-go/test.sh --list` and
`bench/test-tiers.json` (60 total: 27 fast+full, 33 full-only; 0 skipped in
full).

| # | Stage id | Tier | Coverage / name |
|---:|---|---|---|
| 1 | `1/40` | fast+full | wrapper on-demand build |
| 2 | `2/40` | fast+full | Go unit tests (slow-subscriber nonblocking, view parity, audit sanitize) |
| 3 | `3/40` | fast+full | compile C baseline into temp dir (no writes under slice/) |
| 4 | `4/40` | full | scenario parity vs C baseline + contract checks |
| 5 | `5/40` | fast+full | legacy v0 protocol sessions: direct-vs-protocol canonical output, file/point, error probes |
| 6 | `6/40` | fast+full | protocol v1 context service checks vs C baseline |
| 7 | `7/40` | fast+full | socket transport/auth/roles/multi-client/slow-subscriber/lifecycle checks |
| 8 | `8/40` | fast+full | legacy v0 raw protocol transcript parity vs C baseline |
| 9 | `9/40` | full | oracle-flow fields (open-edit-save, search-forward, open-file-prompt) |
| 10 | `10/40` | fast+full | temp workspace cleanup |
| 11 | `11/40` | full | agent CLI socket demo (headless edit/search/save, token/role, conflict) |
| 12 | `12/40` | fast+full | M3-T6 unified surfaces/layout/Code adapter/Dir checks |
| 13 | `13/40` | full | M3-T5 restore/reattach schema, first frame, async Code/HTTP reattach, isolation, metrics |
| 14 | `14/40` | full | M3-T4 version-keyed warm standby pool, isolation, fallback, cleanup, cold/warm/restore metrics |
| 15 | `15/40` | fast+full | M5-T1 live Dir watcher + file ops/marks/reveal checks |
| 16 | `16/40` | full | M5-T2 Code/subagent attention + diff UX + open-file create checks |
| 17 | `17/40` | full | M5-T7 protocol/socket/watcher/restore adversarial hardening + soak checks |
| 18 | `18/40` | full | M6-T1 code-session create (fixture/HTTP/real-compatible, focus/seq/errors) |
| 19 | `19/40` | full | M6-T12 expanded scenarios + C/Go byte-parity/contracts check |
| 20 | `20/40` | full | M6-T10 edge fixture translation (two mains/streams/inbox/questions/restore) |
| 21 | `21/40` | full | M6-T4 Code external-stream row cursor/selection/activation checks |
| 22 | `22/40` | fast+full | M6-T5 Dir mark consistency + bulk marked operations checks |
| 23 | `23/40` | full | M6-T6 editor keymap search/prompt cursor/word motion checks |
| 24 | `24/40` | full | M6-T7 restore attention cursor/scroll clamp/listing/fields/metadata checks |
| 25 | `25/40` | full | M6-T8 Dir watcher pane-attached scope checks |
| 26 | `26/40` | fast+full | M6-T17 contracts validator bare (save) scenario/trace regression check |
| 27 | `27/40` | fast+full | todo 075 path-access checks for outside-workspace open/save + Dir listing/navigation + root/absolute canonical paths |
| 28 | `28/40` | full | M6-T11 opencode HTTP/SSE adapter resilience edge checks |
| 29 | `29/40` | full | M6-T19 agent CLI semantic code-row/code-session checks |
| 30 | `30/40` | full | M6-T18 Dir watcher stale-mark pruning on out-of-band changes checks |
| 31 | `31/40` | full | M6-T16 opencode event fidelity (info-only/option value/reattach settle/metadata) checks |
| 32 | `32/40` | full | M6-T22 Code external row cursor/selection restore/reattach checks |
| 33 | `33/40` | fast+full | M7-T4 native query-replace (A-%) checks |
| 34 | `34/40` | fast+full | M7-T6 native Dir sort time/direction checks (intermingled dirs/files, legacy size=size-asc canonical values, toggles, tie-breaks, restore/watcher) |
| 35 | `35/40` | full | M7-T9 native pane close/max checks |
| 36 | `36/40` | full | M7-T15 service large-file foundation checks |
| 37 | `37/40` | full | M7-T16 windowed view v2 checks |
| 38 | `38/40` | full | Dir default sort/navigation/scroll + large-tree watcher latency checks |
| 39 | `39/40` | full | M8-T6 multi-adapter opencode manifest/routing/restore checks |
| 40 | `40/40` | fast+full | M8-T14 URL validation/redaction, discovery scope, metadata sanitization, restore/attention collisions |
| 41 | `41/40` | full | native shell command in buffer / compile runner, roles, caps, timeout, restore, secrets |
| 42 | `42/42` | fast+full | S2/M8 per-buffer container mount privacy audit checks |
| 43 | `43/43` | fast+full | workspace-search service/agent-cli checks |
| 44 | `44/44` | full | man page read service/socket/agent-cli checks |
| 45 | `45/45` | fast+full | regular editable buffer save audit checks |
| 46 | `46/47` | fast+full | Dir chmod/touch/link metadata and symlink file ops checks |
| 47 | `47/47` | fast+full | Dir hidden/backup visibility defaults/toggles/watcher/restore/agent-cli checks |
| 48 | `48/48` | fast+full | Electron-Bred edit keys/commands (A-d/A-Backspace/A-c/A-l/A-u/A-t/C-x t/A-=/C-A-a/C-A-e) checks |
| 49 | `49/49` | full | opencode session discovery scope + explicit attach + sanitized diagnostics checks |
| 50 | `50/50` | fast+full | code-config agent/model catalogs, switching, status, create-with-model, restore + HTTP auth/redaction/errors checks |
| 51 | `51/51` | fast+full | service view snapshot hot path (long Code transcript, burst coalescing, inactive cache, revisions) |
| 52 | `52/52` | fast+full | native split pane resize ratios/addressing/clamp/close-split-max/restore checks |
| 53 | `53/53` | full | service responsiveness under load (async large Dir nav/queue, watcher idle soak, concurrent Code stream, large-file open) |
| 54 | `54/55` | fast+full | focused duplicate-view targeting matrix (split duplication, tab/history/scroll/pane close-max/attention/restore) |
| 55 | `55/55` | full | todo 059/120 processes surface, procfs sampler, procps layout/cmdline top checks |
| 56 | `56/56` | full | todo 066 tags++ provider: cached async multi-root symbol candidates, host picker service checks |
| 57 | `57/57` | fast+full | todo 039 bounded async VC/Git read service diff/status/log/hunks checks |
| 58 | `58/58` | full | todo 067 live pure-Go syntactic symbol index provider, overlay/watcher/cache, references/workspace-symbol checks |
| 59 | `59/59` | full | todo 076 native markdown parser/render/view/links/restore checks |
| 60 | `60/60` | full | todo 069 opt-in LSP provider mock/security/fallback/lifecycle/perf checks |

## m5/check stages (`m5/check.mjs`)

Stage list and tier membership from `m5/check.mjs --list` and
`bench/test-tiers.json` (11 total, 4 fast, 11 full; full orchestrator replaces
`logic-go-test` and `host-wayland-check` with top-level workflow stages).
Fast tier skips `logic-go-test`, `agent-cli-socket-demo`, `host-wayland-check`,
`m4-check`, `oracle`, `m5-perf`, and `m5-workflow`.

| Stage | Tier | Coverage / description |
|---|---|---|
| `build` | fast+full | build logic-go + host-wayland prerequisites |
| `fixture` | fast+full | M5 cockpit fixture view/diff/attention assertions |
| `logic-go-test` | full | logic-go/test.sh full stage suite |
| `agent-cli-demo` | fast+full | agent-cli demo edit/search/save |
| `agent-cli-socket-demo` | full | agent-cli socket demo token/role/conflict |
| `host-wayland-check` | full | host-wayland make check full host suite |
| `m4-check` | full | m4 deterministic + real-smoke check |
| `contracts` | fast+full | scenario contract check/replay |
| `oracle` | full | oracle fixture static validation (legacy Electron opt-in) |
| `m5-perf` | full | m5 cold/warm/restore perf budgets |
| `m5-workflow` | full | m5 workflow-host.sh |

## Assertion-preservation and test-only robustness notes

- No baseline assertion, canonical PPM/state/frame/trace check, or
  service/scenario contract was removed or weakened. Changed test-only
  robustness points:
  - `tests/129-code-mounts.sh`: async fake-supervisor `ensure` log lines are
    compared as an unordered set of mount sets (both explicit selected-mount
    arrays still required).
  - `test-shell-errors.sh`: compile completion metadata may land on the submit
    step or `shell-wait` step depending on scheduler timing (same metadata
    regex/status assertions preserved), and its comment/metadata assertion
    accepts step 4/5 timing while keeping the service output metadata check.
  - `test-editops.sh`: samples watcher restore waits for `file_watch` count to
    remain stable before the next host script, avoiding a delayed watcher seq
    conflict under parallel load.
  - Readiness/cleanup polling sleeps shortened from 0.1s to 0.02s with loop
    bounds scaled 5x to keep the same bounded timeouts.
  - `test-editops` `/tmp` step/PPM assertions and all canonical PPM checks
    unchanged.
  - `tests/061-m6-code.sh` prompt edit sequence now uses `A-Backspace` for
    previous-word deletion (the real editor binding); `C-w` is region cut in
    real-editor prompts (todo 087), covering the same resulting prompt text.
  - `tests/115-overlay-clicks.sh` open-file/open-dir suggestion pointer rows
    moved from full-window overlay row indices to the prominent editable
    prompt panel under-row coordinates/row indices (todo 138); the same
    click/descend/submit/empty/no-request assertions are preserved.
  - `tests/092-modind-cg.sh`: todo 134 typing after save/save-as clears the
    transient `Saved`/`Saved as` service echo back to the plain `status:` bar
    (no icon/`[+]`); assertions verify the cleared status text/PPM explicitly
    instead of expecting stale `Saved` after edit.
  - `test-clipboard.sh`: todo 134 no-mark copy `Set a mark first` echo is
    verified in the host status log on that input; the later view query expects
    the stale echo cleared by the following `command run mark set` input.
  - Main 156 single-area no-tab compatibility (host 157 pending): `test-shell-compile.sh`,
    `tests/139-prompt-editors.sh`, and `tests/185-shellrun-pane-reuse.sh`
    accept the implicit single-area `tabs=1 active_tab_index=0
    tab_bar_hidden=1` logging (and no tab fields once 157 omits them);
    `tests/139-prompt-editors.sh` picks the completed exited `service_output`
    line rather than the initial running log; `tests/188-pointer-cursor-reset.sh`
    resets scroll.md to top after open because no-tab pane reuse can retain
    prior pane scroll.
- `# serial: 1` remains on `078-m7-tree-sitter.sh` (CPU/10MiB timing stress).
  `126/127/128` no longer serialize: each runs its own top-level script with
  private Weston/runtime/socket and passed concurrent repeat stress.
- `tests/160-display-buffer-keys.sh` is the todo 125 loose-standard coverage;
  `tests/161-per-pane-modelines.sh` is the todo 127/129 per-pane modeline,
  editable-dir, close-x and Dir top-line coverage (plus fix161 no-tab
  blank geometry); `tests/162-profile-go-cwd.sh`
  is todo 106 profile go/place active-cwd target coverage (with matching
  `tests/085-profile-config.sh` assertions); `tests/163-top-options-polish.sh`
  is todo 064 top options/polish coverage; `tests/164-symbol-polish.sh` is
  the todo 070 host symbol overlay polish coverage; `tests/165-code-profile-defaults.sh`
  is profile Code provider/model/variant new-session defaults;
  `tests/166-modified-on-disk-popup.sh` is todo 133 host modified-on-disk
  popup overlay coverage; `tests/154-buffer-cwd.sh` is the recovered todo 106
  per-buffer current-directory host coverage.
  `tests/167-prompt-panel.sh` is the todo 138 prominent editable prompt
  panel coverage.  `tests/172-goto-trich-cwd.sh` is the todo 147 goto-trich
  per-buffer-cwd absolute open-dir coverage; `tests/173-dir-size-highlight.sh`
  is the todo 144 Dir size thousands highlight coverage; `tests/174-cancelled-quit-close-buffer.sh`
  is the todo 146 cancelled-quit/close-buffer prompt state coverage;
  `tests/175-docker-ui.sh` is the todo 136 native host Docker Containers/Details UI coverage;
  `tests/176-assist-spacing-headers.sh` is the todo 148 Assist spacing/header fill coverage;
  `tests/177-active-line-color.sh` is the todo 128/164 active-line cursor-orange coverage;
  `tests/196-active-line-cursor-orange.sh` is the focused todo 164 gutter-number parity coverage;
  `tests/178-describe-key-ascii.sh` is the todo 131 Describe Key/ASCII coverage;
  `tests/179-clear-on-input.sh` is the todo 134 clear-on-input status coverage;
  `tests/180-ruler-guide.sh` is the todo 137 editor ruler guide coverage;
  `tests/181-first-line-mode.sh` is the todo 149 first-line mode detection coverage.
  `tests/182-dir-pane-edges.sh` is the todo 158 Dir top/bottom pane-edge coverage;
  `tests/183-cu-open-file-at-point.sh` is the todo 159 Bred C-u universal-argument
  open-file at-point coverage (lead updates counts/bench manifest);
  `tests/185-shellrun-pane-reuse.sh` is the todo 150 shell-run pane placement/reuse coverage.
  `tests/186-spell-word-at-point.sh` is the todo 151 Bred offline spell check
  word at point/prompt/click coverage (with extended `099-globalkeys.sh`,
  `101-messages.sh`, and `test-keys.sh` spell evidence).
  `tests/187-output-footer-modeline.sh` is the todo 152 shell/compile output
  busy/done footer and modeline indicator coverage.
  `tests/188-pointer-cursor-reset.sh` is the todo 153 pointer cursor
  reset/reapply/fallback/scale2 coverage.
  `tests/184-context-menu.sh` is the todo 160 native right-click context menu
  overlay/model/action dispatch coverage.
  `tests/195-close-x-icon-match.sh` is the todo 168/172 window/modeline/Dir
  close-x glyph/colour parity and regular-colour/red-absence coverage.
  `tests/192-output-editable.sh` is the host full-output shell/compile spool
  output buffer coverage (lead updates counts/bench manifest).
  `tests/197-modeline-fill.sh` is the todo 165 modeline uniform-fill/no-bottom-
  border coverage (lead updates counts/bench manifest).
  `tests/194-global-keys-everywhere.sh` is the todo 162 centralized host
  global key/chord routing and precedence coverage across special/utility/
  prompt/context-menu/core surfaces.
  `tests/198-column-indicator.sh` is the todo 167/169 Bred 0-based `C<col>`
  column indicator overlay coverage (flush-left `C0`; lead updates
  counts/bench manifest).
  `tests/199-modeline-dir-link.sh` is the todo 170 editable/core modeline
  right-dir per-segment open-dir link coverage (lead updates counts/bench
  manifest).
  `tests/200-initial-window-presentation.sh` is the todo 171 deterministic
  initial Wayland presentation/configure-ack/post-map redraw coverage
  (GNOME checklist in `STARTUP-PRESENTATION.md`).

- `tests/232-apt-browser.sh` is the native Apt browser coverage
  (`host_apt.c/.h` host UI + `logic-go/apt.go` service `apt` op; see
  `host-wayland/README.md` "Native Apt browser host UI"). Lead updates
  tier/count manifests for the new script.

## Fast/full classification summary

1. **In-process/direct C harness:** `005` (pure helpers/parser/metrics/PPM
   writer + `ppm-check`), `006` fixture self-check (one host process fixture
   scenarios and canonical scenario reset pair).
2. **Real-Wayland host E2E:** all other feature scripts and the 5 top-level
   cases (legacy scenario/core/service/Code/Dir/prompts/special views/render/
   cache/input/PPM), scheduled on the runner's shared per-shard headless
   Weston with private per-script runtime/service/temp state and
   private-Weston fallback (`TRICH_HOST_TEST_PRIVATE_WESTON=1` or missing
   socket).
3. **Stress/soak full-only (`# fast: 0`):** `077` windowed large-view stress,
   `078` tree-sitter 10MiB/timing stress (`# serial: 1`), `101` 2.6s
   real-time message-timeout soak. Full tier still runs all three explicitly;
   no silent skips.

## Todo 173 native Test Buf coverage

- `tests/202-test-buf.sh` (todo 173) is the focused native Test Buf rich
  rendering/interaction coverage: core/no-service A-x `test buf` + `move`
  command, service builtin `test-buf` singleton open/reuse/bury/close/
  close-buffer/buffers click, regular display/view-buffer key semantics
  (`Escape`/`C-g` keyboard-quit never close/bury, `q` safe bury through the
  shared display/view-buffer rule, usual line/page/Home/End scroll keys,
  `C-x k`/modeline close remove, `C-x C-b` bury keeps ring record, `C-x b`
  and Buffers list/activate switch back, split shared move state + per-pane
  scroll/resize clone), direct service `builtin surface:"test-buf"` reconnect
  persistence, all 16 palettes with 33x2 native Theme Palette role swatch/hex PPM mapping and `test_buf_theme`/native role logs (no legacy `--clr-*` labels),
  narrow/tiny stacked layout, scale2 private Weston, real right-edge vertical
  scrollbar geometry/colors/PPM arrow+thumb+track/click/drag/key scroll sync
  and partial/full redraw PPM parity, shared About builtin scrollbar gap
  core+service, hover circle/resize/move/yell/Dir/nav actions, modeline title
  and secret/env redaction. `host_unit_tests.c` adds Test Buf layout/token/
  geometry/picker/icon checks. The shared host-rendered builtin scrollbar
  helper also covers About/Options/Buffers/Describe/Describe Cmd/Messages/
  Samples/Docker core+service; Man/VC keep their specialized bars; residual
  modal pickers and prompts remain transient overlays; Search results are a persistent
  cleared builtin buffer. Lead updates counts/manifests.


## Emoji missing-glyph font fallback coverage

- `tests/209-emoji-fallback.sh` — core/no-service render of wide emoji missing
  from the primary DejaVu Sans Mono face: asserts lazy fontconfig fallback
  `info font_fallback index=0 color=<0|1> path=...` (never the primary font),
  non-empty 2-cell glyph ink and distinct non-tofu masks for two wide emoji,
  both in minimal container fonts (DejaVu Sans symbol face) and with a color
  emoji font (`Noto Color Emoji` via `FONTCONFIG_FILE`).
- `host_unit_tests.c` `test_color_glyph_blit` — premultiplied BGRA over opaque
  background, opaque exact-color pixel, transparent no-op and ink accounting.

## Dynamic seat capability coverage

- `host_unit_tests.c` `test_seat_caps_transition` — wl_seat capability
  add/remove/unchanged transitions classify pointer/keyboard/touch releases and
  re-binds (complements real-display seat transition verification; headless
  Weston advertises no `wl_seat`).

## Per-Code-buffer thinking toggle coverage

- `tests/216-code-thinking-per-buffer.sh` — two Code buffers in one service:
  scripted `t` toggles (`mid` -> `full` -> `zen`), per-view cycle logs,
  code-config thinking requests target only the toggled buffer, async
  event-loop focus sync does not propagate one buffer's mode onto another or
  clobber the previously toggled buffer, and service `code-config status`
  confirms independent persisted `thinking` values per view.
- `tests/217-code-thinking-restore.sh` — restart persistence for per-Code-buffer
  thinking: toggle `ses_a` to `full` and `ses_b` to `zen`, attach a fresh host
  to the same live service (no `mid` clobber request), `restore-save`/quit,
  restart the service with `--restore-file` and verify both `code-config
  status` and restore-file `thinking` fields keep `full`/`zen`, then attach
  another fresh host and confirm no thinking sync clobber. `logic-go`
  `TestRestoreCodeThinkingPerBufferRoundtrip` covers per-view restore roundtrip
  and invalid-value repair.

- `tests/225-code-sessions.sh` — standalone Code Sessions browser builtin
  surface (`code sessions`/`code-sessions`): root list, subagent toggle,
  aligned ID/TITLE/FIRST MESSAGE/LATEST MESSAGE columns with header,
  selected/current/agent/match highlighting, duplicate preview collapse,
  message-text filter, open/focus selected session, delete with y/n
  confirmation through service `code-session delete`, key `n` starting a
  `code-new` draft in the browser directory (submit creates there; Escape
  cancel-noop and C-x k closes the draft) while `j`/`Down`/`C-n` keep next,
  status/refresh logs, PPM, token non-leak.

- `tests/260-code-sessions-status.sh` — Code Sessions first-column state glyphs
  (`?` question, `⚑` permission, `!` error, `x` tool error, `◌` running, `✔`
  persisted finished turn, `▪` stopped, blank idle) in `code_sessions_status`/
  `code_sessions_select` logs, state-name filtering, PPM and token non-leak;
  Go `code_last_turn_test.go` covers persistence after focus/restore and
  clear/stopped/tool-error transitions.

- `tests/224-code-retry-status.sh` — Code provider retry status:
  `session.retry.scheduled` attempts 2/3 render one replaced
  `🔁 retry 3: <reason>` status line (no `retry attempt` transcript rows,
  bounded line count), `session.status` retry updates the fields, real
  `session.text.*` output clears retry, and host `service_external` logs
  `retry_attempt=3`/`0`. `logic-go` tests cover retry replace/clear and the
  network-change watcher/stale-container restart path.
- `tests/230-search-bred.sh` — Bred-style search presentation: pane-top icon
  search bar replacing visible prompt status (up/down/x/search native
  vector icons + query/fail colour; log-safe `host_status` uses Bred-style
  `search forward:` / `search backward:`), light all-match and strong inverse
  current-match highlights via `selection_bg`/`prompt_border` with PPM counts,
  failed-search clearing, repeat movement, case-insensitive matching/highlight
  (`CAT` over `cat`), no-wrap forward failure, double-`C-s` last-query recall,
  additive `search` view payload, and clickable previous/next/cancel/done icons
  with token non-leak. `logic-go` `TestSearchCaseFoldNoWrapAndLastQuery` and
  `editor-keymap-check.mjs` cover the core case-fold/no-wrap/recall semantics.
- `tests/225-code-occurrences.sh` — Bred editable occurrence highlighting:
  default word-around-cursor match pixels in palette `diff_add_bg`
  (Solarized `--clr-fill-aux`), `wholeWords:true` reduces matches,
  `wordAroundCursor:false` and `enabled:false` produce none, single-line
  selection skips the selected range, `highlight occurrences` /
  `buffer highlight occurrences` commands appear in the command list and log
  profile/buffer toggles, per-buffer override works under profile-disabled,
  and other buffers remain off. Option schema manifest/parity fixtures include
  the three `core.highlight.occurrences.*` options.

## Native persistent interactive Shell coverage (GAP-03 shell half)

- `tests/239-shell-interactive.sh` — singleton `output`/`shell` interactive
  Shell view open/reuse/restart, prompt line typing + Enter submission,
  streaming async busy/command exit metadata, cwd `$PWD` tracking, history
  Up/Down/A-p/A-n and `shell previous`/`next`, `shell clear`, `shell
  interrupt` keeping the shell alive with non-zero command exit, `exit 4` /
  `g` rerun / fresh restart, `shell run`, modeline busy/exit states without a
  duplicate busy footer, absolute clickable Shell directory, output auto-follow
  (`interactive_shell_test.go` follow/unpin/re-pin), close-buffer + fresh
  reopen, exited input/typing no-mutation errors and contexts, script hooks,
  transcript/restore identity marker/secrets/token/env non-leak and PPM
  ink/change.

## Native Cuts list coverage (GAP-09)

- `tests/238-cuts-list.sh` — shared kill ring newest-first Cuts overlay:
  `C-c C-r`/`cuts` open/reuse, `g`/`refresh`, selection Up/Down, `Enter` and
  pointer click insert into the target editable buffer without mutating the
  ring/list, empty Cuts and out-of-range select/Missing cut no-mutation,
  context-mismatch outside Cuts, command registry/metadata, service ops
  bounded to `open-file`/`cuts`/`insert-cut`/`save`, PPM ink, and
  token/secret/cut-text log non-leak. Multi-line cut blocks preserve
  newlines, empty lines and tabs with Bred-like padding/`status_bg` bottom
  separator in dark/light PPM probes; clicking every visible line (including
  the padding and empty line), core and narrow-window clicks insert exact
  multi-line bytes; Space visual-row scrolling, scrollbar non-insertion, and
  clicks after scroll target the right block; 12-line/192-byte/2048-byte
  bounded rendering emits clear truncation markers. `host_unit_tests.c`
  `test_cuts_helpers` covers both legacy preview formatting and the bounded
  multi-line formatter (newlines/empty lines/tabs/controls/CRLF/invalid
  UTF-8/source+line+line-count truncation) plus the C-slice ring accessor.

## Native Calendar utility view coverage (todo 220)

- `tests/223-calendar.sh` — core/service Calendar utility + top-bar icon:
  `calendar` open/reuse/focus/split/bury/close/q/Escape, month layout/weekday
  row/leading blanks/day counts/year rollover/leap day via the bounded
  `TRICH_CALENDAR_DATE=YYYY-MM-DD` test hook (invalid falls back local without
  echoing raw env), `y`/`3` + `year`/`three`/`refresh`, scroll/page/Home/End
  keys, today highlight `status_bg`/`syntax[SYN_STRING]`/`text_emph` PPM probes
  in dark/light/modern-dark/modern-light, narrow/tiny/scale2 geometry, partial/
  full redraw parity, top-bar icon presence/hover/pointer/click/`click-control
  calendar` geometry, normal service request ops only, and token/secret/safe
  log checks. `host_unit_tests.c` `test_calendar_helpers` mirrors pure
  calendar/month/date/icon-geometry assertions.
| `243-code-new-buffer.sh` | fast + full | E2E real-Wayland | Persistent multi-instance New Code Session builtin buffers (`code-new`): always-new separate drafts per invocation, pane switch reload/peer render without loss, dir modeline title/robot icon, agent picker/thinking controls, per-draft model picker/persist/create, prompt model+enter meta with pointer cursor/click submit, C-g/Escape never discard, Buffers list rows with dirs, service view draft/current_dir isolation, restore-save/reload preserves both drafts, submit consumes only its draft and creates a Code session, token non-leak. |
| `247-code-compaction-fold.sh` | fast + full | E2E real-Wayland | Code compaction notes use Bred's `🗜️` clamp marker; started/ended update one replaceable row, ended summary folds default-closed behind a tool-style disclosure arrow, arrow/leading-phrase clicks toggle via `code-row toggle-details`, open/closed PPM frames and hand-cursor-only handle probes match, and summary/details wrap inside pane width with zero horizontal scroll. |
| `248-code-msg-model-click.sh` | fast + full | E2E real-Wayland | Assistant Code metadata model+variant label click opens the existing provider->model->variant picker for the clicked session (like Bred `set code model`) before row selection; timestamp click stays select-only, cancel leaves selection untouched, submit switches to openai/gpt-5 low and refreshes status, model-label pointer hover is covered by 203, and token/workspace checks hold. |
| `255-list-page-scroll.sh` | fast | E2E real-Wayland | List page keys scroll the viewport by a page (not point to the last line of the current page) and keep point visible for multi-page Code Sessions and Buffers; Space page-down immediately advances scroll at top, logs moved scroll/selection, and leaves point at the new page top; page-down on the last page selects the last row and page-up on the first page selects the first row (including one-screen lists). |
| `256-code-new-selection-paste.sh` | fast + full | E2E real-Wayland | Printable `N` text input after a Code transcript drag selection clears the stale visual selection before opening the New Code Session prompt (no old coordinate highlight over the placeholder), retains the published PRIMARY selection, and middle-click PRIMARY paste into the focused `code-new` title inserts the selected text; mounts-focused middle-click no-op and mounts-active title paste are covered in 129. |
| `257-code-sessions-per-dir.sh` | fast | E2E real-Wayland | Code Sessions ByDir buffers keep their creation directory in split panes: root and sub buffers render their own dir rows while focus moves to a Code buffer via `most recent agent`, and running `code sessions` for an existing directory focuses/reuses the same view id (`reused=1`) instead of creating a duplicate. |
| `259-hover-command.sh` | fast + full | E2E real-Wayland | Bred-style hover command overlay over clickable targets: modeline dir segment shows `open link: <path>` in the bottom-left overlay while the additive log redacts to the base command (no home/workspace path or token), modeline close shows `close buffer`, window close control shows `close window`, moving to non-clickable text/pointer-leave hides and restores the exact baseline frame, partial/full redraw parity and token/path non-leak. |
| `261-mode-icon-describe.sh` | fast | E2E real-Wayland | Clicking the mode icon at the left of any modeline always opens the Help: Buffer describe-buffer view for that pane: service editable/Dir/Code icons open describe buffer with source=pointer, hover shows the `describe buffer` command overlay and hand cursor, clicking an unfocused split pane's icon focuses that pane and describes its own view, core/no-service modeline icon click opens describe buffer, and token/secret non-leak. |
| `261-code-prompt-switch.sh` | fast | E2E real-Wayland | Buffer-owned Code prompt/steer stays attached to its owner view across focus-only switches to another Code buffer or an editable file buffer (open-file/history) with no park/cancel/reopen; switching to built-ins via switch actions and a second Code buffer's own prompt park/restore by owner view with same kind/text/cursor/session/panel; no cancel on switch; two Code buffers keep independent prompts; explicit Escape cancels without resurrecting; `C-x b` + `C-g` cancelled switch and Buffers buffer `C-g` restore the same open prompt; nested Execute/open-file/open-dir/session-picker/describe-command/describe-key/man-query cancels and C-x 2/C-h b/C-h s/C-h a returns restore the same open prompt; no token/text leaks. |
| `262-code-modeline-dir.sh` | fast | E2E real-Wayland | Code/New Code modeline directory labels render as clickable path tokens: hovering the directory token shows the redacted `open link` command overlay and hand cursor, clicking logs modeline_dir_click navigate and sends open-dir for that exact path switching the pane to Dir, never focus-pane fallback; safe logs keep paths/tokens redacted. |
| `263-prompt-page-scroll.sh` | fast | E2E real-Wayland | Editable prompt PageUp/PageDown/C-v/A-v paging on Code prompt, code-steer, wrapped Code prompt and `code-new` title: page by visible input rows (visual wrap rows in panels and code-new), shift the prompt viewport with the cursor, preserve display-column goal across wrapped rows, clamp at first/last row, keep prompt text/mark/history untouched, no service mutation, logs/PPM/token non-leak. |
| `264-code-new-wrap.sh` | fast | E2E real-Wayland | New Code Session builtin draft/title input soft-wraps long lines at the pane input width: wrapped visual rows grow the input to the 8-row cap, visual cursor/scroll/PageDown/PageUp follow wrapped rows, stored draft text/newlines stay unchanged, and logs/token non-leak. |
| `265-code-status-model-click.sh` | fast + full | E2E real-Wayland | Code under-bar status-row centered model+variant label is clickable like the transcript metadata model label: hover shows the `set code model` command overlay and hand cursor, clicking opens the provider->model->variant picker for the clicked session without selecting a row, cancel leaves state untouched, submit switches to openai/gpt-5 low and refreshes status, and token/workspace checks hold. Dragging on the label still performs visual text selection (203). |
| `263-prompt-page-scroll.sh` | fast | E2E real-Wayland | Editable prompt PageUp/PageDown/C-v/A-v paging on Code prompt, code-steer, wrapped Code prompt and `code-new` title: page by visible input rows (visual wrap rows in panels, logical lines in code-new), shift the prompt viewport with the cursor, preserve display-column goal across wrapped rows, clamp at first/last row, keep prompt text/mark/history untouched, no service mutation, logs/PPM/token non-leak. |
| `266-code-context-run.sh` | fast | E2E real-Wayland | Bred-style Code-buffer context-menu run actions: rendered fenced code row and inline backtick row offer Run This Line/Code In Shell and Other Pane, plain transcript row offers line actions only, Code prompt input targets prompt line/inline Markdown code, service shell-run resolves Code-view line/fence/inline content with Code-view cwd, other-pane split/refocus, action/log/token redaction. |
| `267-code-overview-modeline-dir.sh` | fast | E2E real-Wayland | Code Overview builtin modeline shows its service `current_dir` on the right home-shortened (`~/ws/proj`), path components including `~` hover `open link` + hand cursor and click `open-dir` to navigate to that directory/HOME switching the pane to Dir, separators no-op, workspace mutation and token/secret redaction checks. |
| `268-context-menu-mode-order.sh` | fast | E2E real-Wayland | Context-menu ordering invariant: editable code buffer puts mode-specific Run This Line/Other Pane actions ahead of generic parent/bury, Cut/Copy/Paste and Spell entries; Dir puts Edit/Open in Other Pane/Refresh first; token/log checks. |
| `269-code-view-json.sh` | fast | E2E real-Wayland | Code message context-menu Copy As Markdown / View JSON: assistant/user message rows expose leading Copy As Markdown then View JSON before Prompt/Interrupt/run actions; copy publishes raw Markdown bytes to the clipboard mirror without buffer switch (marks preserved), View JSON activation focuses editable `code-msg-<id>.json` scratch buffers, host/service action logs and token/log checks. |
| `270-buffers-full-width.sh` | fast | E2E real-Wayland | Buffers rows use the full pane width: content-sized mode/name columns (a long 41-column name renders past the old fixed 22-column cut), path takes the remaining width with right-edge ellipsis, narrow pane shrinks both columns and still fills the pane, selection fill spans the pane, PPM/pane geometry and token non-leak. |
| `271-code-overview-session-dirs.sh` | fast | E2E real-Wayland | Code Overview session rows use a real column grid (fixed 2-cell glyph, computed title column, aligned directory column) and session dirs reuse modeline home-shortened tail-fit cleaning with path links: hovering `~`/components shows `open link` + hand pointer (redacted logs), clicking opens the absolute dir/HOME prefix in Dir, separators no-op, row title/icon activation unchanged, narrow tail ellipsis keeps the last component clickable, and workspace/token checks pass. |
| `273-ctrl-scroll-zoom-topbar-drag.sh` | fast + full | E2E real-Wayland | Ctrl+vertical wheel/touchpad zooms up=in/down=out via `host_zoom_by` (no `view-scroll`, clamp 6..128, PPM change/revert, plain wheel still scrolls, Ctrl+xkb live path, horizontal no-op, touchpad source); topbar press-drag past 4 logical px invokes `control=move`, sub-threshold release keeps `topbar_click` execute, drag click/leave cancel and resize-edge precedence; core/service and token non-leak. |
| `274-code-question.sh` | fast + full | E2E real-Wayland | Bred `code question` command: recursively creates `~/tmp/question`, opens a `code-new` draft bound to that directory, reuses existing draft/session on repeat invocations, submits session create with question cwd (static + container mount/ensure work assertions), and yells with no mutation when the directory cannot be created; token non-leak. |
| `275-code-overview-new-dir.sh` | fast | E2E real-Wayland | `N` in Code Overview opens `code-new` in the selected row's directory: session row work dirs A/B and attention row owning dir (while Code Overview own dir C differs) are passed in `code-mounts` work and additive `builtin open ... dir`, `attention_code_new dir=` logs the selection, submitted sessions land in the selected dir, lowercase `n`/empty fallback unchanged, token non-leak. |
| `275-prompt-stays-across-panes.sh` | fast | E2E real-Wayland | Code Prompt/Steer and built-in New Code Session (`code-new`) prompt stay attached to and drawn in their owner pane across `C-o` focus switches to another existing pane (regular Code prompt + `a.txt` pane; `code-new` + existing Code Overview pane): no park/restore/cancel/reopen/reload, panel remains rendered while unfocused, focused-pane typing goes to its own buffer, and returning continues at the same text/cursor. |
| `277-topbar-options.sh` | fast | E2E real-Wayland | Top-bar Options gear icon left of Calendar with Attention/overview indicator leftmost: procedural cog ink at default and C-= zoomed geometry, hover background/tooltip/cursor, pointer and `click-control options` open the Options overlay via the `options` command with `options_control` geometry logs, overlay closes on Escape, no topbar click-to-execute or middle-click paste fallthrough; Options modeline uses the same gear (`icon=options icon_kind=options`, covered in 102 + host unit pixel equality). |
