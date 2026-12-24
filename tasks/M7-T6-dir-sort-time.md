# M7-T6 — Dir listing sort by time + direction parity

Status: done
Owner: agent

## Goal

Electron Bred Dir has `s t` sort by time (and toggles asc/desc on repeated
sort); native service currently accepts only `sort: "name"|"size"` with fixed
descending size. Add additive time sort and explicit direction values needed
for Electron-compatible `s n`/`s s`/`s t` chords while preserving existing
`name`/`size` behavior/default and canonical v0 outputs.

## File ownership

Edit only `logic-go/{dir.go,dir_watch.go,restore.go}` as strictly
needed, new `logic-go/dir-sort-check.mjs`, append Evidence card only.
Do not edit host/m4/m5/test.sh/PROTOCOL/ledger/status/decisions/READMEs; lead
integrates. M7-T6 runs concurrently with host M7-T5 and HTTP M7-T7.

## Requirements

- Extend `dir` sort action/listing `sort` with additive values:
  `name`, `size`, `time`, plus `name-asc`, `name-desc`, `size-asc`, `size-desc`,
  `time-asc`, `time-desc` (or equivalent documented; keep existing `name`/`size`
  semantics/default compatible). Sort dirs consistently/e.g. dirs first or
  Electron order documented; time uses entry mtime (`dirEntry` add mtime only
  as needed; serialized/listed deterministically without leaking host paths).
- Repeated sort action with `value:"time"` maybe cycles direction? Keep host
  `s t` easy: support explicit `time-desc`/`time-asc`, and optional
  `toggle:true` or service behavior documented; ensure invalid values reject
  no mutation/seq; base_seq/read-only/confine preserved.
- Restore validation/serialization accepts new sort values (unknown/old stores
  still restore; canonical state/frame unchanged); watcher refresh preserves
  sort/selection/marks.
- New `dir-sort-check.mjs` (stdlib Node, service binary arg, temp workspace):
  create files/dirs with distinct sizes/mtimes, verify name/size/time asc/desc
  ordering, dirs ordering documented, toggle/invalid/stale/read-only errors,
  restore-save/reload sort preserving, watcher refresh preserving, canonical
  scenario parity, token non-leak.

## Acceptance

`PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`;
new check PASS; existing `make -C logic-go test` (33 stages) PASS.
Report branch/commits, commands/results, exact sort values/order, limitations.

## Evidence (M7-T6)

- Branch `agent/trich-m7t6`; implementation commit `d8c689bef` (this Evidence
  append is a follow-up commit).
- Files changed: `logic-go/dir.go`,
  `logic-go/restore.go`, new
  `logic-go/dir-sort-check.mjs`, and this card (Evidence only).
  `dir_watch.go` needed no change: it already preserves sort/filter/marks and
  reselects by path, now verified with the new time sort and `mtime` entries.
- Protocol fields and exact semantics (additive; existing values compatible):
  - `dir` action `sort` `value` accepts `name`, `size`, `time`,
    `name-asc`, `name-desc`, `size-asc`, `size-desc`, `time-asc`,
    `time-desc`. Legacy bare values keep their original meaning:
    `name` = name ascending, `size` = size descending, `time` = mtime
    descending (Electron default). With `toggle` absent/false the listing
    stores/serializes the value exactly as sent, so existing `name`/`size`
    responses are byte-compatible.
  - Optional `toggle` (boolean, default false) supports host `s n`/`s s`/`s t`
    chords directly: with `toggle:true`, if the requested value's base field
    equals the current sort's base field the current effective direction
    flips; otherwise the requested effective direction/default applies (bare
    `name` -> asc, bare `size` -> desc, bare `time` -> desc; explicit
    `-asc`/`-desc` honored). The result is stored as the canonical explicit
    `name-asc|name-desc|size-asc|size-desc|time-asc|time-desc`.
  - Invalid/missing/non-string `value`, unknown sort values, and non-boolean
    `toggle` return `invalid_request` with no sort/revision/seq mutation.
    Stale `base_seq` returns `conflict`; read-only `dir` returns
    `capability_denied`; workspace-escaping listing path returns
    `invalid_path` via preflight; all preserve seq/state.
  - Ordering is deterministic and documented in code/check: directories always
    sort first (all sort values/directions, files after), within each group by
    the requested field and direction, and equal size/mtime keys tie-break by
    entry name ascending. Time uses entry mtime; `dirEntry` adds additive
    workspace-relative `mtime` (Unix nanoseconds, `omitempty`) in listing
    entries and no host absolute paths.
  - Restore validation/serialization accepts all 9 sort values; old files with
    `name`, `size`, or omitted sort still restore (omitted -> `name`); unknown
    sort is rejected with exit 2 before workspace mutation. Watcher refresh
    preserves sort/marks/selection by path including new time sorts.
- Verification in worktree:
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build`
    -> PASS.
  - `node --check logic-go/dir-sort-check.mjs` -> PASS.
  - `node logic-go/dir-sort-check.mjs logic-go/.build/trich-service`
    -> PASS: name/size/time asc+desc ordering with dirs-first and deterministic
    size/mtime name tie-breaks, toggle steps, invalid/stale no mutation/seq,
    read-only denial, confine denial, canonical state/frame unchanged,
    restore-save/reload preserves time-asc/time-desc + marks and accepts all 9
    sort values (plus omitted legacy default and bogus rejection), watcher
    refresh preserves time-desc sort/marks/selection and order, socket
    token/secret non-leak + clean quit, canonical scenario state/frame/trace
    parity on 3 existing fixtures.
  - Existing checks PASS individually: `dir-check.mjs`, `dir-bulk-check.mjs`,
    `dir-watch-scope-check.mjs`, `dir-watch-marks-check.mjs`,
    `restore-state-check.mjs`, `hardening-check.mjs`.
  - `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test`
    -> PASS all 33 existing stages (including canonical C/Go scenario parity).
- Limitations: no host `s t`/keymap edits here (M7-T5 concurrent); host should
  send explicit values or `toggle:true` and can read the canonical direction
  from `listing.sort`. Name ordering stays Go byte lexicographic (not
  Electron `localeCompare`), and directory size ordering under `size*` uses the
  filesystem-reported directory entry size; the check asserts only dirs-first
  and the file group order for size sorts. PROTOCOL/README/ledger/status edits
  were left to lead integration per file ownership.
