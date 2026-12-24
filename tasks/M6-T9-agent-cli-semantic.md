# M6-T9 — Agent CLI semantic commands + demo

Status: done
Owner: agent

## Goal

`agent-cli.mjs` only has open/type/key/edit/search/save/quit/raw; agents must
hand-encode Dir/focus/open-dir/open-file/attention/Code ops through raw. Add
semantic CLI commands and deterministic demo/docs for real headless agents.

## File ownership

Edit only `agent-cli/agent-cli.mjs`, `agent-cli/README.md`,
new `agent-cli/semantic-demo.mjs`, optional new tests under
agent-cli; append Evidence to this card. Do not edit logic-go/host/m4/m5/ledger/
status/decisions/PROTOCOL; lead integrates docs.

## Requirements

- Add agent-cli commands mapping to exact v1 ops with base_seq tracking/conflict
  retry semantics consistent with existing edit/search/save: `dir` (filter/
  sort/mark/clear-marks/reveal/move/select/enter/up/back/refresh/file ops),
  `open-dir`, `open-file` (create/line/col/open_in), `focus`/`tab`/`pane`/
  `history`/`view-scroll`, `attention` (list/next/prev/focus), `code-prompt`/
  `code-steer`/`code-interrupt`/`code-permission`/`code-question`/`code-session`,
  plus `view`/`hello`/`subscribe` if useful. Print structured JSON results/errors
  as existing CLI; `raw` unchanged; role/seq/audit preserved; no secret printing.
- Update README command reference and add `semantic-demo.mjs` driving a headless
  stdio/socket service (fixture) through semantic commands: open/edit/save,
  Dir ops/marks/reveal, attention, Code prompt/permission/question/session,
  error/conflict paths; assert outputs/workspace.

## Acceptance

`node --check agent-cli/agent-cli.mjs`; `node
agent-cli/semantic-demo.mjs` PASS; existing `demo.mjs` and
`socket-demo.mjs` PASS. Report commit, commands/results, files, limitations.

## Evidence

Implementation commit: `9405d025a` (branch `agent/trich-m6t9`).

Files changed:
- `agent-cli/agent-cli.mjs` — semantic commands `open-file`,
  `open-dir`, `dir`, `focus`, `tab`, `pane`, `history`, `view-scroll`,
  `attention`, `code-prompt`, `code-steer`, `code-interrupt`,
  `code-permission`, `code-question`, `code-session` pass-through, and
  `subscribe`; shape validation (`cli_invalid_command`), automatic `base_seq`
  tracking/conflict behavior, exact response passthrough/audit unchanged;
  stdio service pass-through options `--dir-watch-interval`,
  `--opencode-fixture`, `--opencode-url`, `--opencode-token-env` (var name
  only, value never read/printed).
- `agent-cli/README.md` — options/command reference, semantic
  behavior/base_seq/error notes, semantic proof section.
- `agent-cli/semantic-demo.mjs` — new deterministic fixture demo:
  edit/search/save, open-file create/line/col/split, Dir listing ops/marks/
  reveal/navigation/file ops, layout/tab/history/scroll/focus, attention
  list/next/prev/focus(`attention_id`), Code prompt/steer/interrupt/permission/
  question, raw passthrough/subscribe, CLI+service errors, stale conflict/
  re-read/retry, `code-session` tolerant pass-through, read-only denials, final
  state/frame contract check.

Commands/results (worktree, `PATH=/home/matt/tools/m2/go/bin:$PATH`):
- `make -C logic-go build` — PASS.
- `node --check agent-cli/agent-cli.mjs` — PASS.
- `node agent-cli/semantic-demo.mjs` — PASS (`semantic=178ms
  errors-conflict=62ms read-only=43ms`; contract check PASS).
- `node agent-cli/demo.mjs` — PASS (`headless=97ms conflict=50ms
  cli-errors=39ms env-bin=42ms`).
- `node agent-cli/socket-demo.mjs` — PASS (`service_start_to_socket=3ms
  headless=85ms conflict=58ms`).

Limitations:
- `code-session` is forwarded with M6-T1 fields (`action`/`title`/`agent`/
  `parent`) but the current service answers structured `unknown_op`; it works
  once M6-T1 lands (demo tolerates both and asserts no mutation on rejection).
- `subscribe` maps to op `subscribe` and returns its response, but the
  line-oriented CLI does not emit subscription event lines (existing output
  contract is one response line per command).
- Fixture/opencode/dir-watch pass-through options apply to stdio mode only;
  socket mode uses the already-running service's configuration.
- Semantic commands pass protocol enum/range/path/role validation through to the
  service; only JSON shape and required fields are checked at the CLI.
