# Vision

Build a native Trich with immediate startup that is practical to develop and
maintain with agents. The owner drives direction; agents own implementation and
provide evidence through scenarios, traces, and measurements.

## Goals

- Cold first frame in low tens of milliseconds, with warm/restore starts much
  faster.
- A fast, low-CPU development loop that does not stall the host while several
  agents build and test in parallel.
- High agent correctness and momentum through a compact architecture, fast
  headless feedback, deterministic replay, and a small set of explicit text
  contracts.
- Independent editor instances per context (trich, paid, fun), each runnable on
  its own, restartable on its own, and owning its own project state.
- Linux/Debian first; personal daily-driver focus; portability is not a goal.

## How Trich is used

- The primary surface is the **agent workspace**: Code buffers, sessions/
  subagents, tool output, prompts/permissions, with the editor embedded in the
  same program/context/window. Editing a file from Code is one easy step; a
  separate companion editor or separate agent cockpit is rejected (D18).
- The owner runs 3 or 4 separate contexts, usually one per project, each its
  own program/window and service; contexts are isolated and restarted
  independently.
- Agents live in Docker containers inside Code buffers, like external clients of
  an instance; they are not in-process threads. Code buffers are live
  external-stream views; editable file buffers and Code views share one
  context/view protocol, pane/tab layout and focus/keymap/command model.
- Instances are restarted at different times, so old and new binary versions may
  run side by side. Some instances are for trich work, some paid work, some fun;
  closing/restarting a window does not kill its agent containers.
- Two laptops have similar setups. Nothing requires cross-laptop coordination;
  each runs its own local processes and caches.

## Steering model

**Owner-driven.** The owner uses native Trich as the daily driver and requests
fixes/additions directly as they come up, often with several agents working in
parallel. Agents implement; the ledger records.

- `LEDGER.md` for in-flight claims (`active` rows naming owner/session and
  touched area) and completed records,
- `scenarios/` and JS Bred oracle fixtures for behaviour (Electron parity is a
  reference/tiebreaker now, not a spec),
- `bench/` for startup, rebuild, and host-load budgets,
- `STATUS.md` for the short living digest (in-flight, recently landed, latest
  gate, budgets, blockers),
- `DECISIONS.md` for durable architecture decisions and owner directions;
  historical per-change notes live in `docs/history/` and commit messages.

Human-readable code is explicitly not a requirement. Agent observability and
debuggability are required instead.

## Architecture

1. **Tiny native host** (C or Zig, compiled rarely): window/input via SDL3 or
   direct X11/Wayland, text via fontconfig + freetype + harfbuzz, software
   surface, narrow capability ABI to the logic layer. Hot rendering stays here.
2. **Go logic layer behind the host service protocol.** The bake-off winner
   (D16) is Go; the host↔service JSON protocol and per-context capability
   socket are the seam that matters. The retained TypeScript backend is a
   historical reference, not a supported swap target.
3. **Agent-native text contracts**: canonical state snapshots, event scenarios,
   text frame grids, traces/event logs, validated declarative tables for
   commands/keymaps/modes/options/syntax, and a feature ledger.
4. **Per-instance warm starts**: a read-only warm template per binary version
   (single-threaded zygote fork with COW, or shared caches/standby workers for
   hosts that cannot fork safely). Immutable assets may be shared; everything
   mutable is per instance except explicitly recorded derived caches (D28).
5. **Container boundary**: agents reach only their own instance through a
   per-instance capability-scoped socket or bridge. Credentials and secrets from
   containers never enter snapshots, traces, or restore files.

See `DECISIONS.md` for the reasoning and rejected alternatives.

## Non-goals

- A fresh Rust rewrite with a heavy crate/Cargo/LLVM dependency graph.
- A hand-written VM, stack machine, or binary authoring format as the core.
- One shared editor daemon owning all contexts.
- Optimizing source for human readability or hand maintenance.
- Packaging, non-Debian portability, accessibility, or full JS extension
  loading unless a daily-driver scenario explicitly needs it.

## Success checks

- Cold, warm-fork/worker, and restore startup are measured separately and stay
  within budgets recorded in `bench/`.
- Headless scenarios reproduce JS Bred behaviour and replay deterministically.
- Several parallel agents can build and test without saturating the host.
- Per-instance isolation, independent restarts, version mixing, and container
  access limits are verified by scenarios.
- A real daily slice is dogfooded on one instance before broad surface work.
