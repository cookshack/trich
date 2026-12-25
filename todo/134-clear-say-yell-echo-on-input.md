# 134 — Typing clears say/yell/echo status like Bred

Status: done 2026-12-25 — merged `0598ba8` (rebased `190148c`+`1354cfa`+`ed7fbbe`+`fae6210` onto main c0701a0 plus cleanup commits `27fa858`/`0598ba8` resolving TEST-COVERAGE markers): logic `core.go` + `slice/trich_slice.c` clear prior echo on key/type/command/save apply events unless handler reasserts feedback, with internal echoTouch counters for same-text reasserts (`Saved`); host `host_input.c`/`host_internal.h` input echo guard clears say/yell/hot/shrug at input entry, clears core slice echo, hides stale service echo (`host_echo_clear context=service source=input reason=stale cleared=1`) without rejected read-only apply; new `host-wayland/tests/179-clear-on-input.sh` 447 lines, host unit +47, adapted 092/test-clipboard/README/PROTOCOL/logic README/slice README. Gates: worker focused 080/084/092/099/101/179 PASS twice, host-unit 515/0, test-keys PASS, full host 118/118 PASS 155.27s, Go `go test . ./cmd/... ./internal/...` PASS 22.5s, slice oracle PASS; lead post-rebase focused 080/084/092/099/101/179/097/105 PASS 8/8 14.1s, host-unit 740/0, test-keys PASS; full main host/logic gate in progress. Residual: host-handled read-only inputs suppress stale service echo host-side rather than mutating service core state; no extra per-key service requests.
Priority: p1
Area: host status/echo lifecycle + input dispatch (keys/type/paste/script) + service/core echo clearing / tests+docs
Verified against: main `5b44ace` (2026-12-25; planner sync #71; 134/149 merged; 131/137/158 WIP on main; 159 WIP branch; 150-157/160 queued)
Touches: `host-wayland/{host_prompts.c,host_input.c,host_render.c,host_commands.c,host_internal.h,host_input_queue.c if dispatch path,README.md,TEST-COVERAGE.md,tests/101-messages.sh,tests/080-m8-feedback-close.sh if status assertions,tests/084-m8-describe-ui.sh/tests/099-globalkeys.sh affected echo tests,new focused clear-on-input test,host_unit_tests.c}`;
`logic-go/{core.go,editops.go,service.go if service/core Echo clearing on apply/input needed,PROTOCOL.md only if additive echo-clear effect,README.md,*_test.go,echo/message checks}` additive echo-clear behavior only if required for service view echo; no launcher/bench/option-schema/theme-engine changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **101** message system, **036** pending prefix, **090/100/087/121/125/127/124/064/070** are preserve-only baselines. **Split required (named sections):** live host cards **128/129/131/133/136/137** share `host_render.c`/`host_input.c`/`host_commands.c`/`host_prompts.c`/`host_internal.h`/README/tests in other functions: 134 owns say/yell/echo/shrug/pending-status clearing dispatch and message/echo render precedence (`host_message_echo_clear`, `host_apply_key_seq`/`host_apply_text_input`/`host_apply_command` entry clear, service/core echo display clear); 128 owns palette/active-line/cursor draw, 129 owns modeline/Dir header, 131 owns Describe Key/ASCII utility views, 133 owns modified-on-disk popup overlay, 136 owns Docker Containers/Details UI, 137 owns ruler guide; named function/hunk/test ownership or serialize; **132/135** logic production disjoint from echo if 134 touches logic-go core/service: 134 owns echo-clear-in-apply/key/text hunks only, named split with 135 Docker backend / 132 markdown state / 130 Dir viewport / 098 built-in views (`core.go`/`service.go`/PROTOCOL docs); **113** runner files disjoint (docs/test-numbering only). **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/test-hunk merges; lead integrates docs. **Parallel-safe with:** host-only **131/133/136/137** with named function splits or serialize; **128/129** only with named draw/modeline function splits or serialize; **098/130/132/135** logic-only production disjoint if 134 stays host-side; if logic-go echo clear is required, coordinate named `core.go`/`service.go`/PROTOCOL function/hunk split with 098/130/132/135; **113** (runner production files disjoint; docs/test-time only). New live owner-feedback cards **138** (prominent prompt panel above buffer), **139** (F1-F24 function-key tokenization/profile binding/C-h k describe capture), **140** (profile go/A-g t staying in place in certain Dir buffers), **141** (close buffer C-x k available in all buffers incl Code/external/output/special; session cleanup), **142** (Dir + mkdir false already_exists for 02 with existing 2; byte-exact names) are ready queued; they share host_render/input/commands/prompts/host_internal/README/PPM tests or logic dir/service/PROTOCOL files in named sections — coordinate named function/hunk/test splits or serialize (see each card). New live owner-feedback cards **143** (Dir sort must intermix directories/files like Bred; remove dirs-first, legacy size asc parity) and **144** (Bred Dir file-size thousands highlight `dir-size-thou` syntax1 in host renderer) are ready queued; 143 shares `logic-go/dir.go`/Dir tests with 130/140/142 (named hunk splits), 144 shares `host_render.c`/Dir PPM tests with 129/128 (named hunk splits) — coordinate or serialize (see cards). New live owner-feedback cards **145** (Backspace in Switch-to-Buffer filter edit), **146** (C-x k after cancelled quit stale save-these-buffers/quit prompt state isolation), **147** (A-g e/goto trich tmp/wrong Dir under 106 cwd; coordinate shared helper with 140), **148** (Bred Assist spacing/header background fills) are ready queued; 145/146/148 share host input/special_views/prompts/render/README/PPM tests in named functions (coordinate named splits or serialize), 147 shares host goto/profile-go helper and logic current_dir with 140 (coordinate or serialize). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, role checks, secret/token/path redaction, prompt/overlay/pending precedence, hot yell timeout/log history, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "seems like the yell etc messages stay when
i type, in bred they are cleared". Bred's `Mess.echoMore('')` runs on every
keypress/Em lookup, clearing the echo/yell hot bar/text and replacing with
what was typed/pending sequence (log history stays); native visible say/yell
or service/core echo status can linger after input.

## Current state

- Electron Bred (`~/src/bred/js/mess.mjs:230-302`): `echoMore(msg)` calls
  `cool(win.mini)` (clears `yell-hot` timeout/class), removes `yell`, sets
  `win.echo.innerText = msg || ''`; `say(msg)` calls `echoMore(msg)`;
  `yell(msg)` adds `yell`/hot flash but every keypress calls `Mess.say('')`
  or echoes pending sequence (`js/Em.mjs` comment around `Mess.echoMore`/
  `echoMore` references), so typing clears say/yell/echo/hot state; messages
  log `$messages` retains history (`Mess.messages()`).
- Trich host: `host_prompts.c` implements `host_message_echo_clear` (clears
  `host_echo_kind`/text/hot until), `host_say`/`host_yell` with
  `HOST_MESSAGE_YELL_HOT_MS` hot bar; `host_input.c` calls
  `host_message_echo_clear` in `host_apply_key_seq` (~3344),
  `host_apply_text_input` (~3625), `host_apply_command` (~3885), and
  `set-selection` core path (~5057); `host_commands.c` also calls it near
  ~9861. However `build_status_raw` (~1474+) falls back to service
  `v->echo` / core `slice_echo(h->core)` status text, and service/core apply
  responses can keep stale echo (e.g. service echo from commands/yell) after
  typing; `host_input_queue`/real key/paste paths and special-view/overlay
  typing paths may bypass some clears; tests `101-messages.sh` verify next
  key clears host yell status but not all service/core yells/echo/stale paths
  or real typing events; `host_message_echo_clear` clears host echo only.
  `host_echo_kind==YELL` hot timeout remains in `wayland-host.c` ticker.

## Requirements

- Audit every user input entry path (real Wayland key press/plain text/
  compose/repeat/paste/middle-click insert/wheel? focus owner "when i type":
  key/type/self-insert/backspace/delete/prompt typing in service and core
  modes; script `key`/`text`/`command` hooks; host input queue and
  special-view/overlay text handlers; pointer/selection edits as appropriate)
  and clear visible transient say/yell/echo/shrug/hot-yell/pending-derived
  status on user typing/key input like Bred `Mess.echoMore('')`, without
  leaving stale `host_echo_text`/kind/hot timer or service/core echo text
  displayed. Keep message log history (`C-h s` Messages) and audit `host_yell`/
  `host_say` entries intact; preserve prompts/overlays/pending prefix display
  precedence (pending prefix itself remains visible per 036, and typed text
  entered into prompts/buffers must not be discarded); do not clear active
  prompt text or confirmation dialogs; `Escape`/command paths follow Bred
  clearing semantics.
- If service view `echo` (`ServiceViewEntry.echo`/`ServiceView.echo`) or
  core slice `slice_echo` is the lingering source, clear it on the next
  user input via an additive service/core apply effect or host-side
  acknowledgment so it does not reappear from a stale response; preserve
  command result feedback semantics (e.g. command `save` sets "Saved" until
  next input/command per Bred; yells/errors stay visible until next input;
  Messages log retains all entries with redaction); do not hide active
  scroll/status metadata/error prompts; keep hot yellow bar transition and
  5s timeout behavior, clearing hot timer on input; tests cover say/yell
  cleared on typing in editable/Dir/Code/output/markdown/special/core and
  service error yell paths; redaction/token/path non-leak; existing 101
  message log/list/scroll/overlay behavior.
- Update README/TEST-COVERAGE semantics and logs (`host_say`/`host_yell`
  `cleared=1` or callback logs consistent; avoid log churn/noise on every
  keypress beyond existing host_status behavior). Add focused test/PPM/log
  coverage for real key input (`send-key`/Wayland key path + script text/key)
  in service and core, say/yell/hot/service echo/core echo/pending precedence,
  prompt/overlay non-interference, Messages history retained, timeout/hot
  clear, redaction; update affected status assertions in tests 080/084/099/101
  etc intentionally.
- Non-negotiables: preserve C host + Go logic service split, canonical
  contracts, 075 path-attempt policy, roles/redaction, 036 pending sequence
  display, 087 prompt editors, 100 y/n prompt, 101 Messages view, existing
  logs expectations not weakening assertions silently; no launcher/bench/
  option-schema/theme changes and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md`
  edits.

## Acceptance

- Focused `tests/101-messages.sh` + new focused clear-on-input test PASS
  twice; affected 080/084/099/status tests PASS twice; `make -C host-wayland
  check` (supported `HOST_TEST_JOBS`) PASS once with unrelated flake rerun
  documented; if logic-go touched, targeted Go/echo tests + `go test . ./cmd/...
  ./internal/...` PASS.
- Log/PPM evidence: say/yell/host hot/service echo/core echo all clear on
  next typed key/text/command in service/core; hot timer cleared; Messages
  log history retains entries; pending prefix/prompt/overlay still visible;
  raw tokens/secrets/paths redacted; no log regression.
- Report branch, commit hash(es), exact commands/results, log/PPM evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-134"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-134-clear-echo-on-input "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Respect named ownership splits with host
  cards 128/129/131/133/136/137 and logic slice cards 098/130/132/135 if
  active.
- Commit WIP after each compiling milestone; report branch, hashes, tests,
  results, log/PPM evidence, residual risks.
