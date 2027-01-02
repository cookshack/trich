# Bred VC feature parity checklist

Audit against Electron Bred `js/vc.mjs` (plus `js/vc-github.mjs`,
`js/vc-common.mjs`, and `bin/git-eq*`/`bin/git-show`/`bin/check-and-commit-64`).
Evidence: `tests/234-vc-bred.sh` (local), `tests/235-vc-github.sh`
(GitHub with fake API), plus existing `138`/`140`/`144`/`146`/`154`/`155`/`188`.

## Title/modeline rule (owner feedback 2026-12-29)

- VC views never draw a duplicate title/status header row inside content.
  The pane modeline is the single VC title/status line and includes the
  prior in-pane title information (status/header text plus patch `lines A-B
  of M`, search/truncated markers, loading/errors). Content starts at row 0;
  only the concise footer row remains at the bottom on tall panes.
- This applies to every VC action/view (`equal` worktree/branch, `diff`,
  `show`, `status`, `log`/`log one-line`, `annotate`, `branch`, `stash`,
  `hub`, `prs`, text/JSON, loading/error/timeout/cancel). The rule is also
  recorded in `DECISIONS.md` ("Built-in pane title/modeline rule") and
  exercised by `tests/138-vc.sh`, `144`, `146`, `234`, and `235`.

## Commands and prefixes

| Bred key / command | Native status |
| --- | --- |
| `C-x v =` `vc equal` / `C-u C-x v =` branch | `vc equal` / `C-u C-x v =` / `vc equal branch` (`equal` full worktree, `branch` merge-base) |
| `C-x v a` `vc stash apply` | done (top stash apply + reset index) |
| `C-x v b` `vc branch` | `VC: branch` list; `+` add, `s`/Enter switch, `*`/`m` select, `u` update, `g` refresh |
| `C-x v c` `vc commit` | `vc-commit` prompt/history, `vc` status preflight, y/n confirm listing untracked files then auto-add+commit, commit-result output keys |
| `C-x v d` `vc stash drop` | done (top stash drop) |
| `C-x v e` `vc stash enumerate` | `VC: stash` list; `Enter`/`e`/`=` open, `a`/`d` apply/drop selected |
| `C-x v g` `vc annotate` | `VC: annotate` blame rows, line cursor, source open, `=`/hash click show commit |
| `C-x v h` `vc hub` | `VC: hub` notifications; show/diff/branch/read/done/json/open/toggle/refresh keys |
| `C-x v H` `vc prs` | `VC: prs` authored PRs; show/diff/branch/open/json/refresh keys |
| `C-x v i` `vc show` | HEAD commit patch via bounded `show` with `HEAD~n` stepping |
| `C-x v L` `vc log` | full log; `C-u C-x v L` sends `range:"main..HEAD"` |
| `C-x v l` `vc log one-line` | compact log; `C-u C-x v l` range; `L`/`l` convert |
| `C-x v m` `vc main` | switches main, else master |
| `C-x v o` `vc stash pop` | done (`git stash pop`); native `vc open` remains a command bound to Enter/e in patch views |
| `C-x v p` `vc push` | `push` shell command in output view (Bred parity; PATH wrapper/mirror-aware like `~/bin/push`, untracked files untouched) |
| `C-x v r` `vc reset` | y/n confirm then `git reset HEAD~1`; native `vc refresh` remains a command and `g` in VC views |
| `C-x v R` `vc review` | branch/origin parse, cached PR or PR-number prompt, PR branch check, fetch/default update, prefilled Code review prompt |
| `C-x v s`/`C-x v S` log search | full/one-line `-S` pickaxe prompts/history/redaction |
| `C-x v u` `vc pull` | Bred's `git-pull-with-name` shell command in output view (PATH helper; neat `Shell: git-pull-with-name` title/buffer/command) |
| `C-x v v` `vc status` | raw `git status` in shell output view (Bred parity); structured read-only `status` remains for `vc open status`/Assist/protocol |
| `C-x v w` `vc stash` | `git stash --include-untracked` |
| Equal keys `a`/`e`/`Enter`/`o`/`n`/`p`/`<`/`>` | apply hunk (+ reverse prompt), open source current/other pane, hunk/commit navigation |
| Log keys `n`/`p`/`Tab`/`Shift-Tab`/`C-Tab`/`Enter`/`=`/`e`/`o`/`click`; `Home`/`A-<` (`buffer start`) and `End`/`A->` (`buffer end`) select the first/last commit and scroll to the buffer edge (also commands via A-x/command run/profile); `Down`/`C-n`/`j` and `Up`/`C-p`/`k` move commit selection first and scroll only when needed (same as `n`/`p`); `A-,`/`A-.` (`top of pane`/`bottom of pane`) select the first/last visible commit without changing scroll | commit selection/navigation/patch open, full/one-line conversion, refresh |
| Branch mode keys `+`/`*`/`g`/`m`/`u`/`s`/`Enter` | done |
| Stash mode keys `a`/`d`/`e`/`g`/`Enter`/`=` | done |
| Annotate keys `n`/`p`/`e`/`Enter`/`=`/click | done (plus `o` other pane) |
| Commit-result keys `e`/`Enter`/`n`/`p`/`q`/scroll | output view uses shared shell-error navigation; `g` disabled |
| Hub keys `Enter`/`=`/`b`/`d`/`g`/`G`/`h`/`j`/`J`/`n`/`p`/`P`/`r`/`w` | done |
| PRs keys `Enter`/`=`/`b`/`g`/`J`/`n`/`p`/`w` | done |

## Deliberate native differences

- Bred hub/prs detail documents and JSON open in editable markdown/JSON
  buffers; Trich renders them in the persistent read-only VC view (`action:"text"`).
- Bred hub refresh uses `Last-Modified`/304 caching and `refresh full` clears
  it; Trich fetches fresh each request (same bounded results; `g`/`G` both refresh).
- Bred `toggle hidden` toggles the persisted
  `core.vc.github.notifications.all` option; Trich toggles a session override
  sent as the `all` request field and keeps the profile option unchanged.
- Bred runs local mutations via shell commands/scripts; Trich uses the same
  shell-output UX with fixed/validated commands (`commit` message quoted and
  redacted from logs).
- Bred `vc commit` refuses untracked files with a `git add` hint; owner
  direction for Trich is to ask `Add N untracked file(s) and commit?` with a
  bounded list and, on yes, stage those non-ignored files and commit; no/Escape
  cancels with no mutation. Pointed structured `vc status` remains available
  through `vc open status`/Assist/protocol, while `C-x v v` shows raw
  `git status` like Bred.
- Annotate renders commit-colored rows in Bred; Trich colors the hash token
  and keeps the per-line blame columns/source actions.
- GitHub options read from profile config (`core.vc.github.token`,
  `core.vc.github.notifications.all`, `core.vc.github.pr.dirs`); token is
  never logged or echoed. `TRICH_GITHUB_API_BASE` is a local-test endpoint
  override for fake servers.
