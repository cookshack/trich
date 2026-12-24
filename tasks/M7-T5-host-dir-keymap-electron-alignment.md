# M7-T5 — Align native host Dir keymap with Electron Bred bindings + C-x C-j Parent

Status: done
Owner: agent

## Goal

Owner feedback: native Dir view invented new bindings (`j/k`, `r` refresh,
`f` filter, `Space` mark, `c` create, `m` mkdir, `R` rename, `C` copy, `x`
delete), conflicting with Electron Bred muscle memory. Use established Electron
Dir/View bindings (`js/dir.mjs`, `js/dir-ops.mjs`, `js/view-mode.mjs`) for all
implemented actions; reserve new keys only for genuinely new commands that have
no Electron binding, avoiding collisions.

## File ownership

Edit only `host-wayland/{wayland-host.c,test-headless.sh}` and
`host-wayland/README.md`; append Evidence to this card only. Lead
integrates; serialize after M7-T1/T2/T3 host branch. Do not edit logic-go/root
docs/LEDGER/STATUS/PROTOCOL.

## Requirements

- Map established Dir keys to existing host/service ops:
  `n`/`p` (plus Up/Down/C-n/C-p) move; `Enter` open/select; `^` up;
  `g` refresh; `m` mark current; `u` unmark current; `U` clear marks;
  `t` toggle mark; `r` rename; `+` mkdir; `c` copy; `d`/`D` delete confirm;
  `T` touch/create file; `e` open/edit; `o` open in other pane/split;
  `s n` sort name; `s s` sort size (existing ops); `s t` time only if service
  supports / report gap; `q` bury/close? (if host supports; report).
- Keep Electron View conventions (`Space` scroll down, `Backspace` scroll up
  where applicable); move native-only Dir filter to an unused documented key
  (e.g. `F`) and remove conflicting invented bindings from active keymap/docs.
- Add global `C-x C-j` Parent alias in service mode (Electron
  `Em.on('C-x C-j', 'parent')`): open/reveal the Dir view for the current
  editable file's directory, or workspace root `.` from Code/Dir/other views,
  same behavior as host `C-x d`; preserve `C-x d`; add headless test covering
  editable file parent reveal and Code view root.
- Preserve existing service actions/read-only/confine/error behavior; add
  minimal host logic to implement unmark/toggle using existing mark/clear-marks
  or report if service action needed. Unsupported Electron Dir commands
  (shell/chmod/link/browser/equal/show-in-folder) should not silently collide;
  either leave unbound with documented note or explicit no-op/message.
- Update headless Weston tests for the new map (navigation, marks m/u/U/t,
  g refresh, s n/s s chords, r/+ /c/d/D/T/e/o, filter F, PPM/token checks);
  existing host checks PASS. Update host-wayland README key list and LEDGER
  via lead later; report exact mapping and any gaps/limitations.

## Evidence

Implemented on branch `agent/trich-m7t5` (worktree `/home/matt/sessions/076c8ebf-df1f-4f6f-aef6-35458de10601/trich-m7t5`) in `host-wayland/{wayland-host.c,test-headless.sh,README.md}`.

### Mapping (Electron Dir/View -> host -> service)

- `n`/`p` + `Up`/`Down`/`C-n`/`C-p`: `dir move` delta +/-1.
- `Enter`: `dir open` (selects/dir enters/file opens).
- `^`: `dir up` (`h`/`Backspace`-up removed; `Backspace` is View-mode scroll up).
- `g`: `dir refresh`.
- `m` mark current: checks `listing.marks`, sends `dir mark` only if unmarked (idempotent; no auto-advance).
- `u` unmark current: sends `dir mark` only if marked (service mark toggles) else local no-op.
- `U`: `dir clear-marks`.
- `t` toggle marks: composes one `dir mark` with explicit child path for each visible non-parent row (service mark toggles; preserves marks outside current filter/listing).
- `F`: native-only filter prompt (`dir-filter`, preload/edit/backspace/Enter/Escape/cancel); old `f` is a local no-op (Electron show-in-folder unsupported).
- `s n` / `s s`: `dir sort` name/size; `s` is a pending prefix (`info core pending=s`) supporting both combined script/package `key s n` and sequential `key s` + `key n/s`.
- `r`: `dir-rename` prompt; `+`: `dir-mkdir` prompt; `c`: `dir-copy` prompt; `d`/`D` (+ `Delete` alias): `dir-delete-confirm` (`y`/Enter submit, `n`/Esc cancel); `T`: `dir-create` prompt (touch/create file); prompts use child-relative paths for service dir ops.
- `e`: `dir open` (open/edit selected); `o`: `dir open` with `open_in:"split"`, `orientation:"vertical"` (or `open-dir` split for selected dir).
- `Space` / `Backspace`: `view-scroll` down/up half page (Dir View-mode scroll; no longer mark/up).
- Removed invented bindings: `j`/`k` (move), `r` (refresh), `f` (filter), `Space` (mark), `c` (create), `m` (mkdir), `R` (rename), `C` (copy), `x` (delete); all are local no-ops for Dir focus (never leak as `apply` keys to read-only listing views).
- Unsupported Electron Dir commands left local no-op + documented: `!` shell, `M` chmod, `l` link, `w`/`W`/`v` browser/view, `=` equal, `f` show-in-folder, `q` bury, `s t` sort time, `s b`/`s h` backups/hidden (no service actions).
- Global service-mode `C-x C-j` Parent alias added beside `C-x d` in `host_service_shortcut`: editable file -> `open-dir` parent dir + `dir reveal` path; Dir/Code/other -> `open-dir .`; `C-x d` preserved.

### Gaps / limitations reported

- Service has no separate unmark or invert-toggle action; host composes with existing `dir mark` (toggle semantics) and `dir clear-marks` as above.
- Service has no touch-existing/mtime action; `T` maps to existing create-file prompt (`dir create`).
- No service sort-by-time, backups/hidden toggle, bury/close Dir, shell/chmod/link/browser/equal/show-in-folder actions; unbound/local no-op with README note.
- `m`/`u` operate on the current row without Electron's post-mark cursor advance.
- `m5/owner-live.sh` still asserts legacy Dir `j`/`k` move requests (outside M7-T5 file scope); `m5/workflow-host.sh` still sends `key j`/`key k` but passes because they are local no-ops and it makes no move-request assertion.

### Verification (all PASS)

- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C host-wayland check` — `test: ALL PASS` (run twice; includes updated M5 Dir keys, M6 `F`/`s n`/`s s`, new M7-T5 section covering navigation, marks m/u/U/t, g, chords + pending `s` prefix, prompts r/+ /c/d/D/T, e/o, old-key no-collision, Space/Backspace scroll, C-x C-j editable `sub/util.go` reveal + Code/Dir root, C-x d preservation, PPM ink/change/token checks, plus M6 question/row/session/attention and M7-T1/T2/T3).
- `PATH=/home/matt/tools/m2/go/bin:$PATH ./m5/workflow-host.sh` — `PASS all M5 combined headless Weston workflow phases` (phase1/2/3 PASS).
- `PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go test` — `PASS` all 33 stages (`[33/33] M7-T4 ...`, including existing M3/M5/M6/M7 stages).
