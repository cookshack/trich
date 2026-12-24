# 123 — Expand bundled `markdown.md` sample into a more extensive Markdown showcase

Status: done 2026-12-24 — merged `7826d931c` (samples/markdown.md expanded to 255-line self-documenting Rich showcase covering ATX/setext headings+anchors, breaks, emphasis/strong/bold-italic/strike/inline code/escapes/entities/Unicode/CJK/emoji/long wrapping, nested/ordered-custom/task lists/continuations, nested blockquotes with list/code, rules, go/css/js/json/python/sh/diff fences + indented/inline code, aligned tables/inline/escaped pipes/empty cells/long overflow, inline/autolink/bare URL/email/internal anchors/image alt/missing relative, labeled literal HTML/math/reference note using example.invalid only; samples README/host README updated; tests142 links=9 anchors=18 scaled_lines=18 code_blocks=10 lines=240 + Rich/e/rich/save/r reload/parent/PPM preserved; fixed logic markdown_parse bare URL/email autolinks missing inline children + markdown_test regression; fixed host_markdown_link_move use-after-free when keyboard link selection scrolls view; lead gates: focused 142/096/137 x2 PASS, Go Markdown test PASS, full host 86/86 PASS jobs4 79.8s unit 101/0; residual reference-style defs unresolved/literal labeled, raw HTML literal muted, tables no wrap hscroll, diff/sh harness lexical fallback)
more extensive".
Priority: p2
Area: bundled markdown sample content / rendered Rich viewer coverage / samples
docs+tests
Verified against: main `6153c52e6` (2026-12-24; `samples/markdown.md`
is a concise 50-line sample with H1/H2, one emphasis/inline-code bullet,
simple blockquote, one ordered list, two fenced blocks go/css, one 2-column
table, an internal anchor + one external link; `host-wayland/tests/142-
markdown-viewer.sh` copies this file and asserts rendered status
`links=2 anchors=2` plus Enter/e/rich/save/parent; `logic-go/markdown_parse.go`
already supports ATX/setext headings/anchors, emphasis/strong/strike, inline/
fenced/indented code, blockquotes, ordered/unordered/nested/task lists,
horizontal rules, tables/alignment, inline/reference/autolink/email/anchor
links, images alt text, inline HTML, math, escapes/entities, hard/soft breaks)
Touches: `samples/markdown.md` (expand content, keep filename),
`samples/README.md` (description of markdown.md showcase),
`host-wayland/README.md` samples/markdown docs if examples/coverage
wording changes, `host-wayland/tests/142-markdown-viewer.sh`
(update sample link/anchor/status expectations while preserving Enter/e/rich/
save/parent/edit tests), optional `logic-go/*_test.go` only if a
newly covered syntax reveals a real renderer bug (no production behavior
changes in this card unless a minimal renderer fix is required and documented).
No service/protocol/launcher/bench production changes and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none with active
**111** (logic restore/service) or active **063** (top detail overlay; host
markdown/sample files disjoint; README/test numbering doc-only). **Split
required (not hard)** where shared docs/tests overlap queued cards: **104**
host hint/status docs/tests (markdown sample tests142 vs 104 tests list disjoint
production/docs only), **116** Dir parent/path header edits `tests/142`? 116
touches tests142 for Dir parent expectations while 123 touches tests142
markdown sample links/anchors/Enter checks — split tests142 hunks/coordinate
or serialize; **114 merged** (`7d04e110a`) renamed samples and updated tests142/
samples README; any further sample filename/doc wording is 123's own
`markdown.md`/README section (lead integrates docs); **119/120/121/122** shared
host README/tests/PPM baselines doc-only or unrelated production; **112/113**
test baseline/runner waits for active tests. **Doc-only coordination:**
samples README, host README markdown/samples section, test numbering and
shared tests142 hunks; lead integrates docs. **Parallel-safe with:** active
**111** (logic restore/service; payload only sample file/docs), active **063**
(host top detail overlay; sample/tests142 files disjoint; README doc-only),
queued **119/120/121/122** (host production files disjoint; README/test
numbering doc-only), other cards avoiding `samples/markdown.md` and tests142
hunks. Preserve `@samples` alias bounds/read-only sample Dir behavior (<=64
files, sorted, safe regular owned readable files), sample filename
`markdown.md`, edit/save flow (`e` editable source + `samples-save` path),
Rich read-only no-op/links behavior, host syntax highlighting, canonical
fixtures, security/redaction (no secrets/tokens/private paths; use safe
example.invalid URLs/internal anchors). Do not edit `LEDGER.md`/`STATUS.md`/
`DECISIONS.md`.

## Goal

Make the bundled `markdown.md` sample a thorough, readable showcase of the
Markdown constructs the native Rich viewer supports, so opening Samples and
pressing Enter on `markdown.md` exercises headings, emphasis, lists, quotes,
code blocks, tables, links/anchors, escaping and edge cases in one practical
reference document—while remaining a sane, bounded sample that edits/saves/
reloads through the existing sample workflow.

## Current state (verified on main `6153c52e6`)

- `samples/markdown.md` is intentionally short (~50 lines): H1/H2
  heading, one bullet list, inline code, one blockquote, one ordered list, one
  external link and one internal anchor, go/css fences, one simple table.
- The native markdown parser/renderer (`logic-go/markdown_parse.go`) supports a
  wider set than the sample demonstrates: ATX/setext headings + heading
  anchors; paragraphs/soft+hard breaks; `*em*`/`**strong**`/`***bold em***`/
  `~~strike~~`; backtick code spans; fenced code with info/language (host
  syntax highlighting), indented code; nested blockquotes; ordered/unordered
  nested lists and task lists `[ ]`/`[x]`; horizontal rules; tables with
  alignment/header/delimiter; inline/reference/autolink/email/anchor links;
  images (rendered as alt text); inline/block HTML handling; math `$...$` if
  supported; escapes/entities; Unicode/CJK/emoji; long-line wrapping/truncation
  and bounded malformed input handling.
- `host-wayland/tests/142-markdown-viewer.sh` copies the sample and asserts
  rendered status `links=2 anchors=2`, Enter renders `Rich: markdown.md`, `e`
  opens editable `@samples/markdown.md`, `rich` re-renders, save updates source
  and sample file begins `EDITED_`, `C-x C-j` parent works, and logs don't leak
  content/secret payloads. Expanding the sample changes links/anchors counts,
  so these test expectations must be updated intentionally with the sample.

## Requirements

- Rewrite `samples/markdown.md` into a substantially more extensive
  but still practical/bounded Markdown reference/showcase (keep filename,
  sample size reasonable—roughly a few hundred lines max, no embedded huge
  data/secret/token/real private paths), covering as many **supported**
  constructs as possible in a readable order, including:
  - H1/H2/H3/H4/H5/H6 (including heading text that yields clear anchors),
    setext heading if supported, paragraph text with soft breaks and explicit
    hard breaks;
  - emphasis/strong/bold-italic/strike combinations, inline code with special
    characters/backticks, escapes for Markdown punctuation, HTML entities;
  - unordered, ordered, nested multi-level lists, continuation paragraphs and
    task list `[ ]`/`[x]` items (if supported by renderer—verify with Rich
    render);
  - blockquotes including nested/multi-paragraph and containing list/code
    where supported;
  - horizontal rules;
  - multiple fenced code blocks with language info (`go`, `css`,
    `javascript`/`json`, `python`, `sh`, `patch`/`diff` as useful) to exercise
    host syntax highlighting, plus inline code and an indented code block;
  - tables covering alignment (`:---`, `:---:`, `---:`), multiple columns,
    inline formatting/code/escaped pipes in cells, short/long cell wrapping or
    truncation behavior, and an empty/missing cell edge if handled;
  - links: multiple inline links with safe `https://example.invalid/...` URLs,
    an internal anchor link to a heading, an autolink `<https://example.invalid>`,
    an email autolink if supported, a reference-style link, image syntax with
    alt text (rendered safely), and an intentionally unresolved/broken relative
    link if the renderer handles it safely (no network fetch; use example
    domains only);
  - Unicode/CJK/emoji and a long paragraph/line and long code line to exercise
    width/wrapping/truncation;
  - inline HTML/block HTML or math only where supported and safely rendered
    (if a construct is raw text/unsupported, include it only as a clearly
    labeled edge/demo or document it in comments/README rather than introducing
    malformed renderer crashes; add a minimal renderer fix only if a genuine
    bug is exposed and keep scope bounded).
  Keep the existing useful Samples instructions content (opening samples,
  Enter Rich, e edit, reload, key table) while enriching the document; make
  the sample pleasant to read and self-documenting.
- Update `samples/README.md` description of `markdown.md` (extended
  showcase) and `host-wayland/README.md` samples/markdown examples if they cite
  the sample's old link/coverage details. Update
  `host-wayland/tests/142-markdown-viewer.sh` expected markdown status
  link/anchor counts (or make assertions assert counts derived from expected
  sample semantics while staying strict) and add/adjust assertions that the
  expanded sample still renders (Rich status ok/links/anchors, Enter/e/rich/
  save/parent, no secret/content leaks) and exercises the rich content
  (e.g. rendered lines/threshold, key headings/table/code/task/link markers if
  logged/observable). Keep sample content free of strings that collide with
  test edit `EDITED_` expectations/secret sentinels in a way that breaks the
  edit/save test; verify edit/save/reload still works on the expanded source.

## Acceptance

- `samples/markdown.md` is substantially expanded with the
  supported showcase sections above, opens from Samples with Enter as rendered
  Rich view (`links`/`anchors`/lines status ok), shows headings, emphasis,
  lists/tasks, nested blockquotes, multiple highlighted fences, tables with
  alignment/escapes, links/anchors/images/autolinks, Unicode/long-line content
  cleanly in dark/light PPM/visual checks, and remains editable (`e`), savable,
  reloadable (`r`/`C-c A-r`), parent-navigable (`C-x C-j`), read-only/no leak.
- Affected `tests/142-markdown-viewer.sh` (and any focused markdown/sample
  checks) pass twice; full `make -C host-wayland check` and logic-go
  checks if touched pass. Report branch, commit, exact tests/log/PPM evidence,
  construct list covered, any unsupported-edge notes, and residual limitations.
- Do not edit `LEDGER.md`/`STATUS.md`/`DECISIONS.md`.

## Worker instructions

- Before editing, create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-123"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-123-markdown-sample-expand "$WT" main`
  (reuse/reset it if it already exists).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push.
- Commit one native-only commit; report branch, hash, tests/results, evidence,
  and residual limitations.
