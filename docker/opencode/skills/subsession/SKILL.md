---
name: subsession
description: Use when the user says "run a subsession", "try a subsession", or wants an agent started from a script - NOT for "subagent"/"task", which means the subagent tool. Run the `subsession` command; do not research the opencode client, look for the script, or write your own.
---

# Run a subsession

**"Subagent" is not this.** If the user asks for a *subagent* or a *task* and you
have the `subagent` tool, call it: that is the normal mechanism and it belongs to
your turn. A subsession is the same idea done from code instead, for contexts
with no tool to call -- a script, or a nested agent (a subagent's toolset has no
`subagent` in it). Different word, different mechanism: do not substitute one for
the other.

A **subsession** is a child session of the chat it is launched from. Trich adopts
it as a subagent lane, so it appears as a tab **and** in the Assist sidebar while
it works.

## The command

```
subsession "<the task>"
```

That is the whole command. It is on `PATH` in the container and it is the only
thing you have to know: **do not** `glob`, `ls` or `find` for a script first, and
do not read opencode's source. If `subsession` is not found the image is stale —
say so and stop; do not go looking for the script yourself.

Options: `--agent NAME` (default `build`), `--model ID` (`provider/model` or
`provider/model#variant`), `--title TEXT`, `--timeout SEC` (default 600),
`--dir DIR`.

It prints `session`, `agent`/`model` and `ended` (`done`, `timeout`, or an error),
and streams the child's text as it arrives. It needs `OPENCODE_SESSION_ID`, which
every agent in a Code chat has; from a plain shell pass `--parent <sessionID>`.

The child works in **this chat's project directory**, not in whatever directory
the shell was in, so a task like "list the files in `js/`" means what it would
mean to you. `--dir` overrides that.

## Do not write your own

This was researched from opencode's source once already, at the cost of a round.
`bin/trich-subsession-lib.mjs` in the Trich repo (baked into the image at
`/opt/trich/bin/`) is the implementation: it creates the client using the pinned
`@opencode/client` dependency, resolves the parent, creates the child with the
agent and model the `subagent` tool would use, prompts it, and waits for the turn
to end. Use it.

## Three facts, each of which cost a round

- **A script cannot call the `subagent` tool.** `tools.subagent` is unreachable
  from Code Mode and the server has no tool-invocation route (both checked). It
  creates a *session* with `parentID` set; Trich adopts that as a lane. That
  adoption is why a script-made child is visible at all.
- **A child inherits no agent and no model.** Create it with both, as the tool
  does (`agent` named, `model` falling back to the parent's). A child with
  neither lands on the ambient provider default — in this container that key had
  expired, so the child died in seconds while its parent chat was fine.
- **`session.idle` never arrives** for a created session. Its turn ends at
  `session.execution.succeeded`. Waiting for an idle hangs for the whole timeout
  while the child works perfectly.

For a single agent doing one thing, use `subsession` directly.
