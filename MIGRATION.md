# Project origin and migration notes

This repository is standalone and has its own git history. Its initial code came
from a local-only prototype directory (`native-next/`) that was kept on one
laptop and never pushed to a shared repository, so there is no upstream commit
hash or external pre-split history to point to.

## Daily-driver cutover

Native Trich is the owner's daily driver; the Electron Bred checkout is used
only for opt-in oracle replay and benchmark baselines. Owner requests arrive
directly while dogfooding (often with several agents in parallel); agents
record claims in `LEDGER.md` and keep `STATUS.md` a short living inventory.
Superseded long-form status/decision notes are archived under `docs/history/`.

## What moved

- The local prototype contents became this repository root (`logic-go/`,
  `host-wayland/`, `bin/`, `bench/`, etc.; the old `todo/`/`tasks/` card queue
  was later retired and remains available in git history).
- All owned names use `trich`: product display name `Trich`; launcher `trich`;
  service `trich-service`; host `trich-host`; tools `trich-*`; config/state
  under `~/.config/trich/`, `~/.local/state/trich/`, and `<repo>/out/`; Go
  module `trich`; schemas `trich-*`; app env `TRICH_*`; worktree branches
  `agent/trich-*`.
- `BRED_WORKSPACE`, `BRED_WORKTREE_ROOT`, and Electron Bred's
  `js/`/`css/`/`ext/` paths keep their old names because they are external
  harness/oracle contracts.
- The dev/Code container image build context moved here (`docker/opencode/`,
  `bin/oc-ensure`, `docker/opencode/opencode-version.json`) and builds as
  `trich-code` from the repo-root context with `.dockerignore` allowlisting only
  image inputs. Existing persisted metadata with image `opencode-bred` is
  treated as a legacy alias and migrates to `trich-code` on fresh start. The
  `subsession` helper (`bin/trich-subsession.mjs`/`-lib.mjs`) is baked into the
  image with `@opencode/client` installed from the pinned
  `docker/opencode/package-lock.json` rather than vendored into git.

## External Electron Bred dependency

The Electron Bred checkout (default `~/src/bred`, overridable with
`TRICH_ELECTRON_ROOT`) is only needed for:

- opt-in Electron oracle replay (`oracle/run.mjs --legacy|--update`),
- Electron benchmark baselines (`bench/bench.mjs --target electron-bred`).

The dev container image, OpenCode version metadata, and subsession helper are
now owned here. Default `trich` builds, tests, and launches do not need
Node/Electron or that checkout.

## Known follow-ups

- `bench/results/` committed forward artifacts and their provenance checks
  still refer to commit hashes from the pre-standalone prototype history; they
  are historical baselines, not valid provenance for `trich`. Recapture them
  on clean reachable `trich` commits (see `bench/README.md` runbook) and update
  the provenance base/expected lists.
- Resolved pre-existing check follow-ups (unrelated to the rename/move):
  `trich-dev status --check` now validates the ledger's `M8-T9/service`-style
  subtask IDs and `## M8` section milestone heading without relaxing
  malformed-row checks;
  `bin/trich-profile-e2e-check.sh` already matches owner direction 075
  path-attempt/OS-semantics expectations (agent-cli exit 0, outside/`..`/symlink
  attempts permitted) and passes on current main.
- Owner cutover: create the VPS bare repo, add the origin, push from the
  owner's host, stop old services, migrate `~/.config/bred-native` to
  `~/.config/trich` (and stored paths), rebuild in the dev container, and run
  `bin/trich-fetch-icons` once.
