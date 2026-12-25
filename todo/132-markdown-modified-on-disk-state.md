# 132 — Logic-go rendered Markdown modified-on-disk state (stop silent auto-reload; additive flag + explicit revert/reload)

Status: done 2026-12-25 — merged `a2d0768` (WIP `0bc73e5` + `a2d0768`, rebased clean onto 130 `e58b14f`: logic-go rendered Markdown `ServiceViewEntry.modified_on_disk:true` + markdown `modified_on_disk`/`disk_status`/`disk_reason`, stop silent watcher auto-reload and keep stale rendered content, explicit `markdown reload`/`revert`/`revert-buffer` clears + rerenders, transition-only bounded logs; markdown_test lifecycle/no-churn/revert/restore/log non-leak + views Markdown snapshot + PROTOCOL/README; gates: focused `TestMarkdown` PASS x3, focused stage 59 PASS x2, acceptance `go test . ./cmd/... ./internal/...` PASS (trich 36.2s), post-rebase combined `TestMarkdown|TestPaneContent|...` PASS 0.42s and full `logic-go/test.sh --jobs 2` 60/60 PASS 94.3s; branch `agent/trich-todo-132-markdown-disk-state` merged ff-only; canonical rebuilt; host 133 popup consumes contract when merged).
Priority: p1
Area: logic-go markdown view source watch / modified_on_disk additive state / revert-reload contract / PROTOCOL+tests
Verified against: main `fab8455` (2026-12-25; includes 124/064/070/127/106/116/112/120/121/125/126/123/114/115/111/102/101/100/099/069 merged; no active workers)
Touches: `logic-go/{markdown.go,markdown_test.go,views.go if markdown entry modified_on_disk serialization,service.go if markdown watch/publish lifecycle,PROTOCOL.md,README.md,markdown/check scripts,test.sh/test numbering only if adding a check stage}`;
no host-wayland production changes (host popup slice is companion **133**); no
launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/
`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none — 132 (logic-go service slice) and **133** (host New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize).
popup slice) are independently launchable split slices sharing the additive
contract: rendered Markdown `ServiceViewEntry` exposes `modified_on_disk:true`
when its on-disk source differs from rendered content, stale rendered content
remains visible, and explicit `markdown reload/revert` clears flag/rerenders;
lead integrates both for end-to-end popup. **Hard file conflicts:** none
active; merged **076** markdown viewer, **111** restore salvage, **127**
modelines, **122/120/121/125/126/116/106/124/064/070/112** are preserve-only
baselines. **Split required (named sections):** live **098** owns view-kind/
ring/restore service handlers in `views.go`/`view_ops.go`/`service.go`/
`PROTOCOL.md`; 132 owns only Markdown `modified_on_disk` additive field/
watch/revert contract, named function/hunk split or serialize; live **130**
(logic Dir viewport modeline_rows=0/content_rows/scroll) shares `views.go`/
`PROTOCOL.md`/tests — 130 owns Dir viewport metadata/scroll, 132 owns
Markdown disk state/watch, named function/hunk split or serialize; live
**103/105** VC handlers (`vc.go`/`service.go`) production disjoint (PROTOCOL/
test docs only); **107** core/editkeys disjoint; **135** Docker backend
production disjoint (docs/test numbering only); **133** host files
production-disjoint (additive contract coordination only); **113** edits
runner config/Makefile/test.sh while 132 may add/reuse Markdown check/tests
(doc/test-numbering coordination). **Doc-only coordination:** README/
PROTOCOL/test.sh/test numbering/checks docs; lead integrates docs.
**Parallel-safe with:** **133** (host production disjoint contract), **130**
with named `views.go`/PROTOCOL split or serialize, **098** with named
`service.go`/`views.go`/PROTOCOL split or serialize, **135** (logic Docker
files disjoint), host-only **128/129/131/134/136/137** (logic service
production disjoint), **113** (runner production files disjoint;
docs/test-numbering only). Preserve C host + Go logic service split,
canonical additive PROTOCOL/restore/v0 contracts, 075 path-attempt policy,
role/capability checks, secret/token/path/content redaction, and no
`LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing bred's clear 'modified on disk' popup
that shows prominently over the top of the buf when it's modified on disk
(text and markdown) ... ed bufs and rendered markdown bufs both have this".
For editable buffers the service already sets `modified_on_disk` and the
host can show an overlay; rendered Markdown currently silently auto-reloads
from disk without flagging. This logic-go slice makes rendered Markdown
expose additive modified-on-disk state and explicit reload/revert clearing
so host 133 can render the popup for both buffer types.

## Current state

- `logic-go/markdown.go` `scanMarkdownWatch()` (and `--file-watch-interval`
  ticker) stats open on-disk rendered markdown source paths and **reloads**
  changed/deleted/recreated sources automatically, logging
  `trich-slice: info markdown_watch event=updated view=... path=... status=...
  reason=...` and bumping revision/seq/publishing; `logic-go/markdown_test.go`
  marks `markdown watch did not reload content` (around line ~551) as
  expected auto-reload. `PROTOCOL.md` §Rendered Markdown view ("Refresh/watch
  and revert", lines ~2749-2756) documents this auto-reload behavior.
- `ServiceViewEntry` (`logic-go/views.go`) has additive
  `ModifiedOnDisk bool json:"modified_on_disk,omitempty"` used by editable
  buffers; markdown view responses carry `markdown` metadata/source_path and
  `status`, but do not set `modified_on_disk` for changed sources and no
  stale-vs-reloaded contract exists. `markdown action:"reload"/"revert"` /
  `revert-buffer` targeted at markdown view re-reads and re-renders
  (existing tests `logic-go/markdown_test.go` around lines 551-562),
  bumping revision/content_revision/seq and publishing.
- From-buffer Markdown previews (`render`/`view`/`rich` from an editable
  buffer) are intentionally left untouched until explicit reload/edit;
  restore has separate source handling; canonical `.state`/`.frame` fixtures
  must remain compatible (existing `file_watch_test`/markdown tests).

## Requirements

- Replace silent Markdown watch auto-reload with explicit modified-on-disk
  state: when an open rendered Markdown view's source file differs/changes
  (or is deleted/recreated, define deterministic statuses for each case),
  keep the previously rendered content visible/authoritative, set additive
  `modified_on_disk: true` on the view/entry (and/or additive `markdown`
  field with same meaning; keep top-level `ServiceViewEntry.modified_on_disk`
  contract consistent with host 133), publish an update so host popups can
  show, and log bounded safe `markdown_watch`/event evidence (view/path
  escaped, status/reason, no source content/secrets/tokens). Do not bump
  `content_revision`/rendered text for stale content just because disk
  changed unless a contract requires metadata revision; avoid repeated
  churn/log spam on each tick when unchanged; preserve file watcher bounds/
  cancel/cleanup and from-buffer preview rules.
- Explicit `markdown action:"reload"|"revert"` and `revert-buffer` targeted
  at the Markdown view read current source, re-render, clear
  `modified_on_disk`, bump revision/content_revision/seq and publish as
  today; if source unchanged/missing/binary/oversized handle safe existing
  statuses/reason without raw contents; add a way to clear/dismiss flag only
  by successful reload/revert or source matching current rendered snapshot
  (stat/hash baseline); no implicit overwrite of source (read-only markdown
  never writes). Ensure markdown open/restore/watch/recreate paths initialize
  baseline and flag correctly; deleted/recreated source lifecycle deterministic
  and safe (no raw absolute paths in logs beyond existing bounded source-path
  rules; redaction preserved).
- Additive protocol/schema docs: update `logic-go/PROTOCOL.md` §Rendered
  Markdown view watch/refresh/modified_on_disk/revert/reload contract, state
  fields/bounds/no content persistence/restore behavior, and
  `logic-go/README.md` summaries; canonical `.state`/`.frame` fixtures
  unchanged except intentional additive metadata/non-Dir etc as needed; no
  logical service behavior change for editable buffers/064/070.
- Tests/evidence: update `logic-go/markdown_test.go` watch tests
  (changed/deleted/recreated now mark `modified_on_disk: true` and keep stale
  rendered content; explicit reload/revert re-renders and clears; from-buffer
  previews untouched; status/missing/binary/oversized cases; no repeated
  publishes/log churn; restore/recreate behavior; token/content non-leak);
  run targeted Go tests, `go test . ./cmd/... ./internal/...` and focused/
  full logic-go `test.sh` suite; report exact commands/times. Coordinate
  contract with host 133 (additive `modified_on_disk` field semantics and
  clear on reload/revert).
- Non-negotiables: preserve C host + Go logic service split, canonical
  additive PROTOCOL/restore contracts, 075 path-attempt policy, role/
  capability checks, secret/token/path/content redaction, markdown read-only/
  no-write rules, 098/130/107 service contracts; no host-wayland production
  changes, no launcher/bench/option-schema/theme changes and no `LEDGER.md`/
  `STATUS.md`/`DECISIONS.md` edits.

## Acceptance

- Targeted Go tests for Markdown watch/disk-state/reload/revert PASS; `go
  test . ./cmd/... ./internal/...` PASS; focused Markdown check/script
  coverage PASS twice; full `logic-go/test.sh` (supported jobs) PASS once;
  report exact commands/times and any rerun.
- Contract evidence: JSON/log samples for opened rendered markdown changed on
  disk (`modified_on_disk=1`/stale rendered content/revision semantics),
  deleted/recreated/binary/oversized cases, explicit reload/revert clears
  flag/re-renders, from-buffer preview untouched, unchanged source no
  churn/publish, no raw source content/tokens/secrets in logs/restore;
  PROTOCOL/README updates; host 133 contract note; canonical non-Markdown
  fixtures unchanged.
- Report branch, commit hash(es), exact commands/results, JSON/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-132"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-132-markdown-disk-state "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Do not edit host-wayland production (133
  owns popup UI). Coordinate additive Markdown `modified_on_disk` contract
  with 133 and respect named `views.go`/PROTOCOL splits with 098/130 if active.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, contract samples, residual risks.
