# Trich

A native replacement for Electron Bred, driven by agents and steered through
scenarios, metrics, and a ledger rather than source review.

This is the standalone Trich repository, with its own git history. Its initial
code came from a local-only prototype tree that was kept on one laptop and
never pushed (see `MIGRATION.md`). It does not contain or modify Electron Bred;
native Trich is the owner's daily driver, and the external Electron Bred
checkout is retained only as an opt-in behaviour oracle and benchmark baseline.

Start here:

- `VISION.md` — goals, constraints, architecture, non-goals
- `AGENTS.md` — working agreement and definition of done for agents
- `LEDGER.md` — steering surface: in-flight claims (`active` rows with
  owner/session + touched area) and current milestone rows; completed M0–M8
  rows are archived verbatim in `docs/history/ledger-2027-01-01.md`
- `DECISIONS.md` — durable architecture decisions and owner directions only;
  per-change notes are in `docs/history/decisions-notes.md`
- `docs/OWNERSHIP.md` — host/service seam ownership rules and host-local
  built-in audit (D30)
- `bench/GATE.md` — gate p50/p95 latency and flake budget protocol
- `STATUS.md` — short living inventory (in-flight, recently landed, latest
  gate, budgets, blockers); superseded long-form detail is in `docs/history/`
- `scenarios/` — event-script scenarios and text contract format notes (`scenarios/README.md`)
- `contracts/` — validator, pretty-printer, and stub replay runner for the text contracts (`contracts/README.md`)
- `oracle/` — Electron Bred oracle driver and recorded expectations (`oracle/README.md`)
- `bench/` — benchmark protocol, baselines, and results (`bench/README.md`, `bench/PROPOSED-BUDGETS.md`)
- `host/` — M0-T3 native host spike and findings (`host/FINDINGS.md`)
- `host-wayland/` — M1-T2 direct Wayland host backend (`host-wayland/README.md`)
- `slice/` — M1-T4 headless slice core + scenario bridge + M2-T0 stdio JSON protocol (`slice/README.md`)
- `m2/` — M2-T1 bake-off harness and results (`m2/README.md`, `m2/results/`)
- `logic-go/` — M2-T2 Go logic backend (bake-off winner, `logic-go/README.md`)
- `logic-ts/` — M2-T3 TS/QuickJS logic backend (`logic-ts/README.md`)
- `m4/` — M4-T1 combined agent+edit dogfood workflow, metrics, and real local opencode server smoke (`m4/README.md`)
- `m5/` — M5 surface expansion: cockpit fixture, cold/warm/restore perf regression, full gate orchestrator, combined headless Weston workflow, and Docker/provider preflight blockers (`m5/README.md`)
- `m6/` — M6 edge fixture expansion and translation check (`m6/README.md`)
- `bin/` — host-side steering tools: `trich-profile` (per-profile and global
  `opt` stores), `trich-profile-config`, `trich`, `trich-dev status`/`watch`,
  `trich-contexts`, `trich-build`, `trich-fetch-icons` (ignored MIT icon-font
  asset), `trich-bootstrap` (fresh-checkout host build wrapper), and the
  host-display runner `trich-serve`/`trich-ask` (`bin/README.md`)

Run `bin/trich-fetch-icons` once after checkout to fetch the ignored mode-icon
font into `host-wayland/assets/` (see `bin/README.md`). On a fresh machine with
Docker, `bin/trich-bootstrap` ensures the `trich-code` dev image, builds and
publishes the binary generation inside it, runs `trich doctor`, and prints the
launch command (see `bin/README.md`).

For opt-in legacy Electron oracle work and benchmark baselines, the external
Electron Bred checkout defaults to `~/src/bred` (override with
`TRICH_ELECTRON_ROOT`); the default `trich` flows need no Electron checkout.

Native options use two versioned JSON `opt` layers (schema
`trich-profile-store/v1`): a user-level global store
(`${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json`, `trich-profile
--global opt ...`) and per-profile stores (`<profile-dir>/profile.json`,
`trich-profile --profile NAME opt ...`), with precedence defaults < global <
global init < profile < profile init `init.json` options. Legacy SQLite
`profile.db`/`global.db` migrate explicitly via `trich-profile migrate`; see
`bin/PROFILE-STORE.md`. Bindings/places/commands live in declarative `init.json`;
secrets stay out of opt stores.
See `bin/README.md` ("Option layers and `trich-profile`") for usage, migration,
and the owner worked example.

Built-in `top` (`A-x top` / `command run top`) is a normal read-only process
table available in every profile/context (`logic-go/PROCESSES.md`). A durable
monitor is just a profile whose own context service keeps a `top` tab open on
its own workspace: run `./bin/top` to launch profile `Top` with dedicated
runtime `out/top` and `top` open (extra launcher flags pass through), or use
`cd <trich> && exec ./bin/trich --profile Monitor --runtime <trich>/out/monitor --open top`
(see `bin/README.md` "Monitor trich (`top`) durability workflow" for GNOME
shortcut/`.desktop` recipes). Per-profile top defaults such as sampling
interval, sort preset, command-mode display, summary visibility, hidden columns
and units are `top.*` options managed with `trich-profile`/the Options overlay;
the committed performance numbers are in `bench/results/top-bench.json` and
`bench/LATENCY.md`.

## Licence

The project's own code is released under CC0 1.0 (`COPYING`).

Third-party material is under its own licences and is not covered by CC0:

- `syntax/vendor/` — the pinned tree-sitter runtime v0.27.3 and grammars,
  under their upstream MIT licences (with nested Unicode/ICU and libc notices
  preserved). Provenance, pins and per-component licence references are in
  `syntax/NOTICE.md`; each component keeps its upstream `LICENSE` file and
  `syntax/vendor/SHA256SUMS` lists every vendored file. `syntax-pilot/` builds
  against this same tree and has no separate vendored copy.
- `data/spell/` — the English frequency dictionary from `spellchecker-wasm`
  (MIT); see `data/spell/README.md` and `data/spell/LICENSE.spellchecker-wasm`.
- The Bootstrap Icons mode-icon font is not committed: `bin/trich-fetch-icons`
  downloads the pinned MIT package into the gitignored `host-wayland/assets/`
  along with `LICENSE.bootstrap-icons`.
- npm dependencies (`@opencode/client`, `puppeteer-core`) are not committed;
  they are pinned in `docker/opencode/` lockfiles and installed in the dev
  image under their own licences.
