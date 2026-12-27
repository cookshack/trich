# 182 — Code pending-container prompt marks busy immediately

Status: implemented 2026-12-27 on branch `agent/trich-code-pending-busy` in worktree `trich`: `handleCodeOp` pending-container `code-prompt`/`code-steer` queue branch now sets the placeholder `Prompt.Active=true`, `Prompt.Last=text`, `Prompt.LastID=""`, `Status=busy` (or `running` on subagent lanes), refreshing derived fields before publishing; `code-prompt` keeps delivery `queue` until the container session exists. This makes the Code under-bar show the busy wave and submitted prompt immediately instead of idle `OK` until the session attaches/first message arrives. Extended `logic-go/per-buffer-container-check.mjs` to assert pending prompt view busy/active/last immediately; updated `logic-go/README.md` and host README.
Priority: p1
Area: Go container pending-prompt state / Code busy status / docs+tests
Verified against: main `a400441` (2026-12-27)
Touches: `logic-go/{view_ops.go,per-buffer-container-check.mjs,README.md}`; `host-wayland/README.md`.

## Goal

Owner feedback: Code buffer initially shows `OK` even after submitting the first prompt (until the first message arrives/session attaches). Owner session log showed `pending-buf-1` container placeholder `code-prompt` queued with `status=idle prompt_active=0 prompt_last=""`.

## Change

- `view_ops.go` pending branch: keep `code-prompt` delivery `queue` before attach; immediately set `Prompt.Active=true`, `Prompt.Last=text`, `Prompt.LastID=""`, status busy/running, `refreshDerived()`.
- `per-buffer-container-check.mjs`: early prompt response view must already be busy + `prompt.active` + `prompt.last`.
- Docs updated in logic-go/README.md pending prompt paragraph and host-wayland README busy strip.

## Verification

- `make -C logic-go build` PASS
- `node logic-go/per-buffer-container-check.mjs` PASS
- `go test .` PASS (root package); `go test ./...` only hits pre-existing fixtures/symbols C source package failure
