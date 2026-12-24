# Migration from Electron Bred `native-next/`

This repository was created fresh from the drained `native-next/` tree of the
Electron Bred checkout at old-repo commit
`958f7ef18d471e4a99cbc63b06255d8423f2ef8e` (2026-12-24). It intentionally has
no rewritten pre-split git history.

## What moved

- `native-next/` contents became this repository root (`logic-go/`,
  `host-wayland/`, `bin/`, `bench/`, `todo/`, etc.).
- All owned names use `trich`: product display name `Trich`; launcher `trich`;
  service `trich-service`; host `trich-host`; tools `trich-*`; config/state
  under `~/.config/trich/`, `~/.local/state/trich/`, and `<repo>/out/`; Go
  module `trich`; schemas `trich-*`; app env `TRICH_*`; worktree branches
  `agent/trich-*`.
- `BRED_WORKSPACE`, `BRED_WORKTREE_ROOT`, the external `opencode-bred` Docker
  image, and Electron Bred's `js/`/`css/`/`ext/` paths keep their old names
  because they are external harness/image/oracle contracts.

## External Electron Bred dependency

The Electron Bred checkout (default `~/src/bred`, overridable with
`TRICH_ELECTRON_ROOT`) is only needed for:

- opt-in Electron oracle replay (`oracle/run.mjs --legacy|--update`),
- Electron benchmark baselines (`bench/bench.mjs --target electron-bred`),
- `ext/code` mount-version metadata and the dev container (`docker/opencode`,
  `bin/oc-ensure`).

Default `trich` builds, tests, and launches do not need Node/Electron or that
checkout.

## Known follow-ups

- `bench/results/` committed forward artifacts and their provenance checks
  still refer to pre-split Electron Bred commit hashes; they are historical
  baselines, not valid provenance for `trich`. Recapture them on clean
  reachable `trich` commits (see `bench/README.md` runbook) and update the
  provenance base/expected lists.
- Resolved pre-existing check follow-ups (unrelated to the rename/move):
  `trich-dev status --check` now validates the ledger's `M8-T9/service`-style
  subtask IDs, `## M8` section milestone heading, and `todo 048` queue-reference
  row against `todo/` cards without relaxing malformed-row/task-card checks;
  `bin/trich-profile-e2e-check.sh` already matches owner direction 075
  path-attempt/OS-semantics expectations (agent-cli exit 0, outside/`..`/symlink
  attempts permitted) and passes on current main.
- Owner cutover: create the VPS bare repo, add the origin, push from the
  owner's host, stop old services, migrate `~/.config/bred-native` to
  `~/.config/trich` (and stored paths), rebuild in the dev container, and run
  `bin/trich-fetch-icons` once.
