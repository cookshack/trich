# M7-T4 — Native query-replace (A-%) in Go context service/core

Status: done
Owner: agent

## Goal

Add native query-replace matching Electron Bred (`A-%`, two-step from/to,
next-match confirmation y/n/a/!/c, Escape/C-g cancel) to the Go service/core
without changing canonical v0 outputs for existing scenarios.

## File ownership

Edit only `logic-go/core.go` (prompt/query-replace state and key
handling) and new `logic-go/query-replace-check.mjs`; append
Evidence to this card only. Do not edit slice C baseline, host,
m4/m5/test.sh/PROTOCOL/ledger/status/decisions/READMEs; lead integrates.

## Requirements

- Add `A-%`/`M-%` (and semantic command `query-replace` if useful) in editable
  core/service: first prompt accepts the search string, Enter advances to the
  replacement prompt, Enter starts matching from point (or next occurrence
  semantics consistent with Electron/current search), no match closes cleanly
  with no edit.
- During active matches: `y`/`Space` replaces current match and advances to the
  next; `n`/`Delete` skips to next; `a`/`!` replaces all remaining matches and
  ends; `c`/`c`? cancel, `C-g`/Escape cancels without further edits; Enter acts
  as next/skip; empty search rejects without edit. Handle UTF-8 text safely,
  overlapping matches non-looping, zero-length replacement (delete match),
  replacement containing search string (advance past replacement to avoid
  infinite loop), modified flag/point updated, save persists final bytes.
- Keep existing canonical v0 `.state`/`.frame`/`.trace` outputs unchanged
  (existing fixtures must remain byte-identical); service `view` exposes active
  query-replace prompt state deterministically; read-only role denied/no write.
- Add deterministic `query-replace-check.mjs` (stdlib Node, service binary arg):
  two-step prompt flow, replace-one/skip/all/cancel/escape, no-match/empty,
  deletion/replacement-contains-search/UTF-8, save file bytes/modified/point,
  canonical existing scenario parity, stale base_seq no mutation, read-only
  denial/no mutation, no secrets.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; existing `make -C logic-go test` (all 32 stages)
PASS; `node m4/check.mjs --with-real` PASS. Report branch/commits,
commands/results, prompt/state semantics, limitations.

## Evidence

Branch: `agent/trich-m7t4` in worktree
`/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t4`.
Implementation commit: `e43155c38` (`M7-T4: native query-replace in Go core and check`)
on top of main `24f988210`. Files changed: `logic-go/core.go`,
new `logic-go/query-replace-check.mjs`, plus this Evidence append.

### Prompt / view / state semantics

- `A-%`, `M-%`, or `(command "query-replace")` requires an open buffer and
  starts prompt state: `prompt.active=true`, `prompt.kind="query-replace-from"`,
  `prompt.text=""` (canonical state
  `(prompt (id 1) (kind "query-replace-from") (text "") (active 1))`). Editing
  keys/type events edit the search text through the normal prompt path.
- `Enter` in the from phase with empty search is rejected without edit: prompt
  stays active in `query-replace-from`, `prompt.text=""`, echo becomes
  `"Empty"`. `Enter` with non-empty search advances to
  `prompt.kind="query-replace-to"`, `prompt.text=""`, storing the search
  internally; echo `"Empty"` clears.
- In from/to prompts `C-g`, `Escape`, or `Esc` cancels cleanly: prompt closes
  to inactive `minibuffer`/`""`, no buffer edit.
- `Enter` in the to phase stores the replacement and starts literal,
  case-sensitive matching from the current point forward with no wrap. On a
  match the prompt becomes active with `prompt.kind="query-replace"`,
  `prompt.text=<search>` (replacement retained internally), and point moves to
  the match end. On no match the prompt closes cleanly, point is unchanged, no
  edit occurs, echo becomes `"Search failed"`.
- Confirmation keys: `y` / `Space` / `SPC` replace the current match and advance
  (search resumes at the end of the inserted replacement, so replacement text
  containing the search string cannot loop; if text changed `modified=true` and
  one undo entry is pushed); `n` / `Delete` / `Enter` (also `RET`, `Return`,
  `C-m`) skip the current match and find next from the current match end;
  `a` / `!` replace the current plus all later non-overlapping matches in the
  old tail in one pass (inserted replacements are not rescanned; one undo entry
  if changed) and close; `c` / `C-g` / `Escape` / `Esc` cancel, keeping prior
  edits and point. If a replacement/skip finds no next match, the prompt closes
  with point at the replacement end (replace) or current match end (skip).
- While confirming, `type` events and unbound keys do not edit the prompt or
  buffer; other commands are not reachable via the normal key path.
- `view` (and canonical `.state`) exposes the active phase deterministically via
  the existing legacy fields `prompt.active`, `prompt.kind`, `prompt.text`;
  canonical `.frame` changes only through point/cursor/echo as with other edits.
- UTF-8 is handled by byte offsets that remain on rune boundaries for valid
  UTF-8 search/replacement strings; save writes the final `Buffer.Text` bytes.
- Service safety is inherited from the existing envelope: stale `base_seq`
  returns `conflict` before mutation; read-only role `apply`/`save`/`open` are
  denied with `capability_denied` and no file/prompt mutation; token values are
  never placed in state/frame/view/responses.

### Verification commands and results

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
  -> PASS (`Nothing to be done` after build).
- `node --check logic-go/query-replace-check.mjs` -> PASS.
- `node logic-go/query-replace-check.mjs logic-go/.build/trich-service`
  -> PASS all M7-T4 checks: two-step flow/Enter/y/n/save/modified/point;
  Space/Delete/Enter/c/C-g/Escape/M-%/command; replace-all/deletion/contains/
  UTF-8/save; empty search rejection and no-match close; stale base_seq no
  mutation + matching seq applies; read-only denial/no mutation; no secrets in
  responses/state/frame/view/files; canonical state/frame/trace parity on 6
  existing fixtures.
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
  -> PASS all 32 stages (Go unit tests, C/Go scenario parity, v0/v1 protocol,
  socket/roles/restore/warm/Dir/Code/keymap/restore-state/contracts/etc.).
- `PATH=/home/matt/tools/m2/go/bin:$PATH node m4/check.mjs --with-real`
  -> PASS combined headless Weston phases, mock HTTP/SSE, real local opencode
  server smoke, and metrics.

### Limitations

- No wrap, regex, case folding, query history, or incremental highlight; matches
  are literal forward-only from point like Electron `Backend.find` (`wrap:0`,
  `caseSensitive:1`, `regExp:0`).
- Confirmation exposes the phase and search string in the legacy prompt fields;
  the replacement string is internal until saved/applied (it is visible in the
  `query-replace-to` phase before Enter and in resulting buffer text/effects).
- One open buffer at a time as with the rest of the core; opening another path
  while active closes the query-replace prompt through `openInto`.
- The legacy C baseline and existing fixtures are intentionally unchanged; new
  query-replace behavior is Go-core/service-only. Canonical formatter width for
  non-ASCII text remains the pre-existing byte-vs-UTF-16 divergence in `sexpr`
  outside this task's file scope; the check keeps its UTF-8 fixture above the
  width threshold so both formatters agree and still verifies exact UTF-8 bytes.
