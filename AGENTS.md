# Working agreement

For agents working in the Trich repository.

## Read first

`VISION.md`, `LEDGER.md`, `DECISIONS.md`, `STATUS.md`, and `GAPS.md`. Superseded
long-form history is in `docs/history/`.

## How to work

- The owner drives direction by dogfooding native Trich daily and requesting
  changes directly, often with several agents running at once. When asked for
  something, add/claim an `active` row in `LEDGER.md` immediately with your
  owner/session name and touched area/file scope, keep it current, and fill in
  evidence when you finish. When you have no owner request or assigned stream,
  do not invent scope — stop. Use the `/suffix` ID form when a task number
  would collide.
- Work in your own git worktree/branch, one task per branch. Do not modify the
  external Electron Bred checkout (default `~/src/bred`) unless explicitly
  requested; oracle/test tooling for this project belongs in this repository.
- Keep changes tied to the owner request or assigned ledger row. No broad
  scaffolds or speculative modules without an accepted scenario and ledger row.
- **Never draw a duplicate built-in title/heading.** A built-in/special view's
  title already lives in the pane modeline; do not repeat it as content row 0
  or a content heading. Put extra info in the modeline label or body metadata.
  Owner has flagged this repeatedly (see `DECISIONS.md` "Built-in pane
  title/modeline rule"); check every new/reworked built-in view for it.
- **Top-bar Attention indicator must always be leftmost.** The Code Overview
  attention indicator must stay the leftmost top-bar element. New top-bar
  chrome goes to its right: when the clock is shown the order is Attention ->
  Clock -> Options -> Split -> Calendar -> Assist -> window controls, and when
  the clock is hidden Attention sits immediately left of Options. Never add a
  control, icon, clock, or status slot to the left of Attention. Owner has
  flagged this repeatedly; see `DECISIONS.md` "Top-bar attention indicator
  must always be leftmost".
- **Owner direction (2026-12-24, `A-g` key namespace):** the owner uses `A-g`
  extensively in their own init; do not add new default `A-g` bindings. Existing
  core `A-g d`/`A-g e`/`A-g h`/`A-g l` stay; new commands should be unbound by
  default (A-x/command run/profile/script) or use a non-`A-g` default if a key
  is required.
- Use the harness for verification. Do not mark a row `done` on prose alone.
- Keep host load modest: shared caches, capped build/test parallelism, no
  heavy parallel release builds in the owner's daily instances. Full memory-
  heavy runners serialize through `bin/with-heavy-lock`; use the fast gate for
  small fixes (targeted shell test + host unit tests + relevant Go package)
  and the full gate for context-critical merges (catalog/restore/session).
- **Tunables belong in options, not repeated constant edits.** Visual tuning
  (confirm font scale, close-x/titlebar metrics, scrollbar sizes, spacing) goes
  through the option schema / tuning table with live apply so owner feedback is
  one value change, not a constant edit plus test rewrite. Tests assert
  behaviour invariants (hit targets, layout, non-overlap), not exact pixels.
- **Docs stay concise.** `STATUS.md` is a short living inventory (in-flight,
  recently landed, latest gate, budgets, blockers) — never append changelog
  sections. `DECISIONS.md` holds only durable decisions (`D<n>`) and owner
  directions. Per-change detail belongs in commit messages, `LEDGER.md`
  evidence, and `docs/history/`.
- Never push. Commit in your worktree with `Loop-item:` or a descriptive task
  reference in the commit message when applicable, then hand off for integration.
- **Rebuild canonical binaries after every merge.** Workers build in
  worktrees; those `.build` artifacts are not shared with the canonical
  checkout. After fast-forwarding any task into `/home/matt/src/trich` `main`
  in the dev container, run
  `/home/matt/src/trich/bin/trich-merge-build` (or
  `make -C logic-go build` + `make -C host-wayland trich-host`) and verify
  `/home/matt/src/trich/bin/trich-build --check` before reporting the merge
  done. `bin/trich` fails closed on stale binaries on the host (no Go
  toolchain), so stale canonical artifacts block the owner's daily launch.
  Rebuilding ignored binary artifacts in canonical is required and is not a
  tracked-file edit. Test-only (`*_test.go`) changes are excluded from
  freshness/rebuild inputs. Install the automation once per clone with
  `bin/trich-merge-build --install-hook` (writes `.git/hooks/post-merge`).

## Definition of done

A slice is done only when:

- its acceptance scenario(s) pass and match the JS Bred oracle where applicable
  (Electron parity is a reference/tiebreaker; owner experience is the spec),
- a deterministic trace exists and replays cleanly where applicable,
- startup/rebuild budgets hold (cold, warm, restore measured separately),
- the change does not introduce host contention or cross-instance leakage,
- no secrets/credentials appear in snapshots, traces, frames, or restore files,
- a short demo or command shows the behaviour,
- the `LEDGER.md` row carries evidence (commands, tests, numbers), and durable
  architecture/contract changes have a `DECISIONS.md` entry.

The lead integrates landed changes and bumps the root `package.json` patch
version once per merged change set (`0.1.x` -> `0.1.(x+1)`), not for docs-only
syncs or WIP commits.

If the oracle or gate cannot be satisfied, leave the row `blocked` with the
failing scenario/trace and ask the lead.

## Reporting

Report evidence, not just completion: scenario names and pass/fail, trace path
or command, metric deltas, remaining risks, and any decision needed from the
owner. Keep `STATUS.md` a short living inventory so the owner can steer from a
short digest.
