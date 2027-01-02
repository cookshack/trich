# Bred → Trich gap ledger

Audited against Electron Bred (`~/sessions/wt/bred`, non-ext core) and native
Trich at `4d82303`, with the non-ext/non-VC command-registry re-audit at
`1cc3ad6`.

Explicitly **out of scope** for this ledger:

- `ext/*` (including extension manager and individual Bred extensions);
- VC/Git (`js/vc*.mjs`, Bred VC commands, and Trich VC/Git surfaces).

Status meanings: **missing** = no native equivalent found; **partial** = some
native support exists but a Bred capability is absent; **decision** = known
behavior/keymap divergence that needs owner direction rather than an obvious
port.

| ID | Area | Gap | Bred reference | Trich state | Status |
| --- | --- | --- | --- | --- | --- |
| GAP-01 | Browser surface | Web/browser views and commands (`web`, page/link navigation, URL-at-point, reload, browse test). | `js/browse.mjs`, `js/main-browse.mjs`, `js/main-net.mjs` | No browser/webview surface or browser command family in `host_commands.c`; native host is editor/cockpit only. | REMOVED |
| GAP-02 | Buffer comparison | Side-by-side/diff compare of two buffers (`compare buffers`, goto compare). | `js/compare.mjs` | Native compare picker, read-only unified diff view, and `compare goto`/other-pane source mapping now implemented (merged `6cbde08`; coverage `237-compare-buffers.sh`). | DONE |
| GAP-03 | Shell interaction | Persistent interactive Shell buffer (`shell`, `shell run`, command history, output/status in the same buffer). | `js/shell.mjs`, `js/exec.mjs` | Native persistent interactive Shell buffer now implemented (merged `e2860bf`; coverage `239-shell-interactive.sh`); existing compile/runline/scib views preserved. | DONE |
| GAP-04 | LSP | LSP completion, signature help, and call hierarchy; LSP diagnostics are ignored by the native client. | `js/lsp.mjs`, `js/main-lsp.mjs` | Native has goto definition/references/workspace symbols and opt-in LSP provider, but no LSP completion/signature/call-hierarchy and diagnostics notifications are ignored (`logic-go/lsp_client.go`). | partial |
| GAP-05 | Diagnostics UI | Lint panel and first-diagnostic jump/marker. | `js/ed.mjs` (`open lint panel`, `first diagnostic`) | Native has compile/shell-error navigation (`next error`/`previous error`, error row activation) but no lint panel or diagnostic gutter/marker UI. | missing |
| GAP-06 | Editor commands | Line sorting commands (`sort lines`, `sort buffer lines`). | `js/ed.mjs` | Native whole-buffer/region sorting with mark orientation, trailing-newline/CRLF handling, undo/no-op guards, command registry/script hooks now implemented (merged `057b2b7`; coverage `242-sort-lines.sh`). | DONE |
| GAP-07 | Editor modes | Overwrite mode (`toggle overwrite`). | `js/ed.mjs` | Native per-buffer overwrite mode, `toggle overwrite` command/`Insert` key, Go/C editing parity, and host coverage now implemented (merged `e5f45f5`; coverage `243-overwrite-mode.sh`); `select all` is already done. | DONE |
| GAP-08 | Help/lookup | Word lookup (`describe word`) and language listing/help (`lang`, `langs`). | `js/about.mjs`, `js/ed.mjs` | Native has about, describe key/buffer/command, source, syntax status, messages; no dictionary/browser word lookup or `lang`/`langs` views. | missing |
| GAP-09 | Cut list | Visible cuts/kill list buffer and insert-cut UI. | `js/cut.mjs` (`cuts`, `insert cut`, refresh) | Native Cuts overlay, newest-first list, `g` refresh, Enter/click insert, and missing-selection handling now implemented (merged `0f02312`; coverage `238-cuts-list.sh`). | DONE |
| GAP-10 | Dir actions | Dir shell command on file, open in web browser, show in folder, bury/close Dir, and compare marked/selected Dir files (`equal`). | `js/dir-ops.mjs`, `js/dir.mjs` | Native supports Dir `v`/`dir view` (directories, read-only Markdown, editable text files, and binary files via `xdg-open` external file URL; see `host-wayland/README.md` M7-T5), while explicit shell/browser/show-in-folder/`equal`/bury actions remain unbound/local no-op service gaps; core Dir ops, marks, sort/filter, edit/open/split and markdown-vs-text handling are present. | partial |
| GAP-11 | Welcome/startup | Welcome buffer with recent commands/dirs/files/links and theme buttons. | `js/welcome.mjs` | Native has theme commands/options and startup presentation, but no Welcome buffer. | REMOVED |
| GAP-12 | Windows | Multiple OS windows (`new window`, per-window lifecycle). | `js/main-window-state.mjs`, `js/init-new-window.mjs` | Native host is single-window; launcher/restore/window state exist, no new-window command. | REMOVED |
| GAP-13 | Collaboration | Peer/collaborative buffer sharing. | `js/main-peer.mjs`, `js/wode-peer.mjs` | No peer/collab protocol or shared-buffer support found in native host/service. | missing |
| GAP-14 | Keymap divergence | `C-x [` / `C-x ]` map to page backward/forward in Bred but history back/forward in native; `C-x h` maps to select-all in Bred but attention-prev in native. | `js/bred.mjs`, `js/ed.mjs`; historical parking lot | Fixed at `6302850`: Bred `C-x [`/`]` form-feed pages and `C-x h` select-all; native history moved to `C-x B`/`F`; attention next is `A-g n` (`C-x n` unbound) and attention prev is unbound (superseding the earlier `C-x >`/`C-x <` attention chords; horizontal scroll step moved to `C-x ,`/`C-x .`). | DONE |
| GAP-15 | JS evaluation | `evaluate line` evaluates a JS expression via Node in Bred; native has unrelated `run this line`. | `js/bred.mjs`; historical parking lot | Parking-lot item: skip unless explicitly requested; no native evaluator. | REMOVED |
| GAP-16 | JS interaction | Bred `js` prompt evaluates a JS expression via Node; native has no JS evaluator. | `js/shell.mjs` (`js` command) | Split out of GAP-03 and marked removed by owner direction (2026-12-29); native Shell work no longer includes JS evaluation. | REMOVED |
| GAP-17 | Editor motions/editing | Small Bred editing/motion commands (`quoted insert`, `insert two spaces`, `discard and revert` confirmation flow, `activate mark`, `group backward/forward`, `next/previous boundary`, `syntax backward/forward`, `insert }`). | `js/ed.mjs`, `js/wode-mode.mjs` | Native core has basic char/word/line motion, mark/selection, and revert; no quoted insert, two-space insert, group/boundary/syntax motion commands, or `insert }` auto-close command. | partial |
| GAP-18 | Man command coverage | Man command registry/actions (`man goto section`, `man next/previous section`, `man next link`, `man refresh`, `man show all failures`, `man suggestion`). | `js/man.mjs` | Native man viewer supports next/prev section/link and refresh through keys/script (`n`/`p`/`Tab`/`Shift-Tab`/`g`), but not the full Bred command set (`goto section`, `show all failures`, `suggestion`) or its general failure picker; ambiguous pages now open a section picker prompt. | partial |
| GAP-19 | Performance/timing views | In-app timing and performance views (`show timing`, `show performance`). | `js/bred.mjs` (`Timing.get`, `perf`) | Marked **REMOVED** by owner direction (2026-12-29); native benchmark/log timing evidence remains, no in-app views. | REMOVED |
| GAP-20 | Command-registry parity | Bred registers core/key commands in its command registry (`line end`, `line start`, `backward`/`forward`, `next line`, `previous line`, `word forward/backward`, `self insert`, `delete next/previous char`, `page forward/backward or self insert`). | `js/bred.mjs`, `js/ed.mjs` | Native now registers all of these as Bred-named commands with A-x/command-list/profile-binding/describe-key routing to the existing core/service edit paths; `self insert` and page-or-self-insert use the invoking profile key, page-or-self keeps Bred's paging-vs-insert branch, and `next/previous line` retain apt-search/contents navigation. Coverage `240-editor-command-parity.sh`. | DONE |
| GAP-21 | Tabs | Bred per-area tab commands (`add tab`, `close tab`, `switch to tab [1..9]`). | `js/bred.mjs` | Native deliberately removed area tabs in favor of panes and the buffer ring; tab commands/keys are absent by design. | REMOVED |
| GAP-22 | Output error editing | From compile/shell output, Bred's `edit`/`edit in other pane` opens the file at an error line; native supports error navigation/row activation but not the `edit in other pane` path. | `js/shell.mjs` (`edit`, `edit in other pane`) | Native `next error`/`previous error` and error-row activation exist; no command to edit the selected error file in the adjacent pane. | partial |

## Notes

- GAP-01, GAP-11, GAP-12, GAP-15, and GAP-16 are marked **REMOVED** by owner
  direction (2026-12-29). GAP-16 is the JS-interaction portion split out of
  GAP-03. GAP-19 is **REMOVED** by owner direction (2026-12-29). GAP-20 is
  **DONE** (merged `1f679d5`; coverage `240-editor-command-parity.sh`).
  GAP-21 is **REMOVED** by
  the earlier native tab-removal decision.
- GAP-02 is **DONE** (merged `6cbde08`); GAP-03 is **DONE** (merged `e2860bf`);
  GAP-06 is **DONE** (merged `057b2b7`); GAP-07 is **DONE** (merged `e5f45f5`);
  GAP-09 is **DONE** (merged `0f02312`); GAP-14 is **DONE** (merged `6302850`).
- `apt` browser/commands are **not** listed as a gap: native Apt support landed in
  `M7-T29` (`8fcac70`).
- `outline` is not listed as a gap: native Outline mode landed at `2f33c51`.
- GAP-14 is a divergence, not necessarily missing functionality; both behaviors
  may already exist under other bindings.
- GAP-07/GAP-08 and GAP-17/GAP-18/GAP-22 are small command/feature parity gaps
  compared with the larger surface gaps (collaboration, LSP diagnostics).
- Extension-only gaps (`ext/*`) and VC/Git gaps (`js/vc*.mjs`) are intentionally
  excluded from this ledger per the scope note above.
