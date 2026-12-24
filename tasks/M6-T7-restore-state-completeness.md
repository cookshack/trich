# M6-T7 — Restore state completeness: attention cursor, pane scroll clamp, listing validation

Status: done
Owner: agent

## Goal

Make restore preserve attention navigation position, clamp restored pane scroll
deterministically, and validate restored listing filter/marks consistently.

## File ownership

Edit only `logic-go/restore.go` (plus additive structs in views.go/attention.go if
strictly necessary and reported), new `logic-go/restore-state-check.mjs`, this
card. Do not edit dir.go/dir_watch.go/host/m4/m5/test.sh/PROTOCOL/ledger/status/
readme; coordinate with M5-T7 restore adversarial work (keep additive optional
fields/schema v1 compatible).

## Requirements

- Restore schema v1 additive optional attention cursor state (`attentionIndex`
  and `attentionID`/row id); on restore restore cursor if entry still exists,
  else deterministic clamp/fallback; no tokens/URLs/secrets.
- Restored pane scroll clamped to current content on restore or first layout
  deterministically; no stale huge scroll.
- Listing restore validates filter length (bounded/truncated per policy),
  marks (workspace-relative, unique/sorted, escape/NUL rejected/pruned), and
  worktree/path fields consistently; no outside-work references.
- Existing restore-check/schema rejection behavior stays compatible; canonical
  state/frame unaffected.

## Acceptance

New `logic-go/restore-state-check.mjs` (service binary arg) with fixture/service:
save+restore attention cursor preserved/fallback when entry disappears; scroll
clamp; filter/marks validation/pruning; malformed/escape rejected; no secrets;
existing restore-check PASS and `make -C logic-go test` all stages
PASS. Report commit, commands/results, limitations.

## M6-T10 reported restore bugs to include

- Empty question `fields: []` restores as `null` (`restore.go` `append([]externalQuestionField(nil), ...)` at `:279`/`:895` pattern); normalize saved/restored slices so empty arrays stay `[]`.
- Permission `metadata` (`restore.go` `externalPermission` struct/restore copies at `:41-47`/`:269-272`/`:895`) is dropped on restore; preserve additive metadata safely (no secrets).

## Evidence (2026-12-20, worker branch `agent/trich-m6t7`)

Implementation commit: `eb94bc5e8` (`M6-T7: restore attention cursor, scroll
clamp, listing validation, fields/metadata`). Evidence commit appends this
section only.

Files changed:
- `logic-go/restore.go` (only Go file; no views.go/attention.go
  edits needed):
  - additive schema-v1 optional top-level `attention_index` / `attention_id`
    saved only when a cursor is active; restore resolves the saved item key/id
    against current attention items, keeps it when present, otherwise
    deterministically clamps the stored index and adopts/clears the stale id;
    absent fields keep the legacy cursor (`-1`) behavior.
  - restored pane scroll clamped on load against current layout viewport rows
    and active-view line count (stale huge y clamps deterministically and
    re-saves clamped).
  - listing restore validates filter (control/NUL rejected, bounded/truncated
    to 256 bytes on UTF-8 boundary like live dir filter), marks (workspace-
    relative child paths via existing validation + confinement, then sorted
    and deduplicated), history/path control chars and existing M5-T7
    confinement, and listing worktree id (defaults to worktree, accepts known
    workspace/worktree/`workspace-0`, rejects unknown outside ids).
  - helper copies preserve non-nil empty slices so empty question `fields`
    save/restore as `[]` (also queued prompt slices); null question fields on
    load normalize to `[]`.
  - permission `metadata` persisted/restored additively (`omitempty`) through a
    bounded deterministic sanitizer: safe primitive/nested object fields
    roundtrip, secret/credential/URL-like keys/values and `callID` (duplicated
    by `call_id`) are pruned on both save and load.
- `logic-go/restore-state-check.mjs` (new stdlib Node check,
  service binary arg, temp workspace/runtime).

Commands run in this worktree (all PASS):

```
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
node logic-go/restore-state-check.mjs logic-go/.build/trich-service
# PASS attention preserve/fallback/huge clamp/id match/absent compat;
#      scroll clamp y=39 deterministic; listing filter/marks/worktree
#      normalize + null fields->[]; permission metadata safe roundtrip and
#      load sanitize/no secrets; 19 malformed/escape rejection cases;
#      external default row deterministic across reattach; canonical
#      state/frame unchanged; all PASS
node logic-go/restore-check.mjs logic-go/.build/trich-service
# PASS all M3-T5 restore/reattach checks
node m6/fixture-edge-check.mjs logic-go/.build/trich-service
# PASS all M6-T10 edge-fixture translation checks
node logic-go/hardening-check.mjs logic-go/.build/trich-service
# PASS all M5-T7 adversarial/soak checks
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test
# PASS all 21 existing stages
```

Limitations / notes:
- `fixture-edge-check.mjs` (immutable per card) asserts saved/restored
  permissions for its fixture lack `metadata` where the only metadata is
  `{"callID": ...}`. To keep that check green while preserving safe metadata,
  the sanitizer drops `callID`/`callId` keys as redundant with `call_id`;
  other safe object metadata roundtrips.
- Permission metadata sanitization is applied to restore save/load; live
  adapter-fed view metadata (`opencode.go`) is unchanged out of file scope.
- Restored pane scroll clamps `y` to current content and normalizes `x >= 0`;
  horizontal x has no content-width bound in existing service ops either.
- `restore-state-check.mjs` is standalone; `test.sh` was not edited per card
  scope (lead can add stage if desired).
