# `bin/`

Host-side tooling for Trich. No dependency on the native host or the
future logic layer.

## `trich-fetch-icons` (mode icon font asset)

Fetches the pinned MIT-licensed Bootstrap Icons font into the gitignored
`host-wayland/assets/` directory (`bootstrap-icons.woff` plus
`LICENSE.bootstrap-icons`). The repository stores no icon/font files or
license text, only the package/version/checksum in the script; the host falls
back to its procedural mode icons until the script has run. Run once after
checkout, or with `--force` to refetch:

```sh
bin/trich-fetch-icons
# or: make -C host-wayland icons
```

## `trich-bootstrap` (fresh-checkout host build)

Host-side one-command bootstrap for a fresh checkout on a Docker host:
ensures the `trich-code` dev image via `bin/oc-ensure`, runs
`bin/trich-merge-build` and `bin/trich-build --check` inside that image with
the checkout bind-mounted at the same absolute path, then runs the host
`bin/trich doctor` and prints the launch command. It requires Docker on the
host (not Go or the C build dependencies) and must be run on the host, not
inside a container; the build container runs as the current uid/gid with a
temporary Go cache and checks the sqlite3/Wayland/font pkg-config packages
before building. It does not touch Electron Bred. `--help` prints usage.

```sh
cd ~/src/trich
bin/trich-bootstrap
./bin/trich
```

## `trich` (single-command service + host launcher)

M7-T8 owner launcher: one command starts or reuses a persistent Go context
service and runs the built `host-wayland/trich-host` in the foreground
attached to it. The daily launcher is a compiled, stdlib-only Go binary
(`logic-go/cmd/trich` + `internal/launcher`, built to the ignored
`logic-go/.build/trich`) with **no Node process** on the launch path; the
6296-line JS orchestrator has been retired (recoverable from git history if
needed for reference only). `bin/trich` is now a thin POSIX
`exec` wrapper/build-freshness shim: when `.build/trich` is missing or
older than non-test `logic-go` `*.go`/`go.mod`/`Makefile`/`go.sum` it rebuilds it with
`GO` (env override), the baked toolchain path, or `go` on `PATH` (passing the
same `LDFLAGS` build key as the Makefile), then execs it so argv, stdin/stdout/
stderr, exit codes, signals, and log paths pass straight through. Build it in a
dev container with:

```sh
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
# produces logic-go/.build/trich-service and logic-go/.build/trich
./bin/trich --version
# trich build_key=<key> protocol=1
```

**Published build generations:** `bin/trich-merge-build` publishes each
successful rebuild as an immutable, complete launcher/service/host trio under
`.build/trich-generations/<id>/` (with a `manifest.json`) and atomically updates
the `active` pointer only after both builds validate; `previous` retains the
prior complete trio. When `active` exists, `bin/trich` execs its launcher
directly and never compares source mtimes or rebuilds in the wrapper, so a
merge or an in-progress/failed `trich-merge-build` cannot make Restart fail on
a Go-less host: launch/restart keeps using the previous complete generation
until the new pair is published. An incomplete/corrupt active generation falls
back to `previous` with a stderr notice; a present pointer with no complete
generation left fails closed (exit `1`) with a `bin/trich-merge-build` hint.
When a running host was launched from a published generation, the launcher
passes that generation id/root to the host; the host polls the `active` pointer
and shows a small accent dot right next to the window controls once a newer
complete generation is published (polling at most every 250 ms). Normally it
sits immediately left of Restart and the Assist/Calendar/Attention chain shifts
one slot left; with the Assist sidebar open and the toolbar moved to the
main-pane edge, the dot sits in the base slot to the right of the spacer above
the Assist sidebar, immediately left of Minimize. Hovering the dot shows
`restart for new build` and clicking it invokes the normal Restart path
(save/restart guard included), so the active generation is picked up without
closing the window manually. The dot is hidden while active is the running
generation or an incomplete candidate. Legacy working-tree behavior below
applies only when no `active` pointer exists (first install/old checkout).

If the launcher binary is stale/missing and no Go toolchain is available, the
legacy wrapper exits `2` before touching runtime state with an actionable
message naming the missing binary, `GO` if invalid, and
`make -C logic-go build`. A prebuilt fresh binary works on hosts
without Go (`GO=/nonexistent/go`).

Run it from the host Wayland session in a checkout with prebuilt binaries (or
a dev container with Go available for stale/missing builds).

Host with no Go toolchain (e.g. host g): Go is only needed to rebuild
`logic-go/.build/trich-service`; the launcher runs a preflight before starting
a new service (not for live reuse, `status`, or `stop`). If the service binary
is missing or older than `logic-go/go.mod`/`Makefile`/non-test `*.go` (recursively) and no usable Go toolchain is
found (`GO` if set, baked `/home/matt/tools/m2/go/bin/go`, or `go` on `PATH`),
it exits nonzero before creating the runtime dir or writing pid/log/argv, with
a message naming `make -C logic-go build` (or `GO=/path/to/go`).
Refresh the binary in the dev container after merges; a live socket+token is
still reused/attached even when the local binary is stale, and `status`/`stop`
never require Go or a fresh binary.

**Canonical post-merge rebuild:** agents build in git worktrees, whose
gitignored `.build` artifacts are separate from the canonical checkout. After
merging into canonical `main` in the dev container, run
`bin/trich-merge-build` to stage, validate and publish the active generation
plus atomically mirrored canonical `.build/trich`, `.build/trich-service`,
the published Go CLI binaries (including `.build/trich-contexts` and
`.build/trich-build`) and `host-wayland/trich-host` (then check with
`bin/trich-build --check`). Staged
builds pass `OUT_DIR`/`BIN` to Make, leaving the active binaries untouched
until both service and host validate; failed/interrupted builds leave `active`
and legacy mirrors on the prior complete build. Install the automatic
`.git/hooks/post-merge` wrapper once per clone with
`bin/trich-merge-build --install-hook`. That keeps fail-closed freshness checks
satisfied on a Go-less host where agents do all coding; test-only
`*_test.go` edits are excluded from rebuild inputs.

Host binary: when a published build generation is active, the launcher runs
the matching host and service binaries from that generation directory and
skips source-mtime freshness/build checks (startup and Restart pick up a newly
published active generation without needing Go/make on the host; source drift
remains a `bin/trich-build --check` question). Otherwise, unless `--no-build` is given the launcher first checks the host
binary freshness directly, deriving its inputs from the host `Makefile`
(`HOST_SOURCES`, `HOST_HEADERS`, `CLIENT_SOURCE`, `CORE_OBJS`, `CORE_HEADERS`,
`SYNTAX_HEADERS`, `SYNTAX_DEPS`, `SYNTAX_LIB`, protocol XMLs, and the Makefile
itself) so every split `host_*.c`/`host_*.h` module, slice/syntax dependency,
and the syntax archive are covered; missing/unreadable inputs conservatively
request a rebuild and name the path. When current it skips `make` entirely on
startup. Only when missing/stale does it run
`make -C host-wayland`; if that fails (for example no C compiler
or Wayland dev packages), it exits before starting the service with a message
pointing to `make -C host-wayland`; this is reported as a host
build failure, not a service failure. `--no-build` skips both the check and
build and requires an executable `trich-host`. The host `Makefile` depends
explicitly on syntax sources/archive so an up-to-date `make` does not relink
the host binary on every invocation. Service freshness also checks
`logic-go/Makefile` (and `go.sum` if present) in addition to `go.mod` and all
non-test `*.go` recursively (including `cmd/` and `internal/`); test-only
`*_test.go` edits do not force a rebuild.

Startup fast path: the Go launcher opens the profile JSON store (`profile.json`,
see `PROFILE-STORE.md`) once per launch
for saved window/zoom, mounts, and persisted config, and reads the optional
global opt store and global declarative init (`~/.config/trich/init.json`)
at most once per launch (stat/absence checks keep the common missing case cheap;
launch never creates either). Effective options merge `global opt < global
init < profile opt < profile init` (profile wins per key; global init layers
below profile stores/init and is recomputed every launch without persistence;
missing global init is silent; invalid/unsafe global `init.json` or its
directory exits launch/restart with a warning (`global_init_invalid` plus the
specific safe code/path) before service/host/runtime side effects, while
`doctor`/`status` report the warning and continue read-only). The declarative `init.json` loader
and deterministic profile-config generator/schema sanitizer are compiled into
the Go launcher (`internal/launcher`, reusing 084's Go store/schema/option-meta
layer); absent init builds the effective profile config from persisted profile
options plus global init without spawning Node or importing any `.mjs` module,
and ignores persisted init-generated commands/bindings/places/roots (warning
`init_missing`) so removed init files cannot leave stale commands behind; when
either init file is present the declarative loader/profile-config path runs and
unchanged option/state values are not rewritten. Existing profile-store reads skip the writer lock (and its
lock-file fsync) on the common fast path; the store lock/atomic write path runs
only when the store is absent or values actually change. On live reuse one health probe is shared between the preflight
decision and attach (no duplicate socket roundtrip), service readiness polling
starts at 5 ms and backs off to 25 ms, and the host build check is skipped when
current. Set `TRICH_NATIVE_TIMING=1` to emit additive launcher stage lines
`trich: timing stage=<name> ms=<n> delta=<n>` (`cli_ready`,
`wayland_check`, `build_host` with `rebuilt=0|1`, `profile_state`,
`mounts_config`, `service_probe`, `service_preflight`, `runtime_prepare`,
`profile_config`, `service_ready`, `profile_config_write`, `host_spawn`,
`host_exit`); default output is unchanged.

```sh
cd ~/src/trich
./bin/trich                    # start/reuse service + host
./bin/trich --runtime /tmp/opencode/trich-session-0  # start from current directory

./bin/trich status             # running pid/socket/log/argv
./bin/trich status --json      # stable JSON probe
./bin/trich logs               # last 80 service log lines
./bin/trich logs --lines 20    # last 20 lines
./bin/trich logs -f            # follow appended lines (Ctrl-C)
./bin/trich doctor             # read-only readiness diagnostics
./bin/trich stop               # stop verified service pid
./bin/trich restart            # stop + start service + host
./bin/trich --restart --width 1200 --height 700
(cd ~/src/trich && ./bin/trich --profile Monitor \
  --runtime ~/src/trich/out/monitor --open top)    # separate monitor trich with top open
./bin/top                                      # profile Top, runtime out/top, top open
./bin/trich --help
```

Options:

- **Launcher**: `--runtime DIR` (or `--runtime-dir DIR`; default gitignored
  `<checkout>/out/session/`), `--no-build` (skip incremental host `make`),
  `--open top`
  (launch/restart only; validated, only `top` accepted) opens/focuses the
  built-in `top` processes tab in the context service before the window
  attaches. It is launcher-only (no service/host argv or config layer): the
  launcher sends an authenticated command-role `hello` + `top` over the
  existing context socket using the runtime/host tokens in memory only
  (never printed/logged/argv), so the host's first frame already shows `top`
  and the startup fast path/timing stages are unchanged when `--open` is
  omitted. Reuse selects the existing singleton `top` tab without duplicating
  it; `top` remains a normal command in every trich.
- **Service passthrough** (used when a new service is started; ignored when
  reusing a live one): `--opencode-fixture FILE`, `--opencode-url URL`,
  `--opencode-token-env VAR`, `--opencode-supervisor PATH`,
  `--opencode-runtime-kind auto|docker|podman`, `--opencode-image NAME`,
  `--opencode-mounts-extra FILE`, `--opencode-container-timeout-ms N`,
  `--opencode-mounts-fixture FILE`, `--restore-file PATH` (default
  `RUNTIME/restore.json`), `--no-restore` (startup only: skip loading the
  restore file for a fresh service without touching it; recover from a
  malformed restore or use the launcher hint printed when a fatal restore exits
  `2`), `--context-id ID` (default `ctx`),
  `--file-watch-interval MS` (open editable buffer watcher interval, default
  `750`, `0` disables), `--proc-root PATH` (procfs root for `top`, default
  `/proc`), `--proc-tick-ms N` (process sampler interval, default `1000`,
  `1..60000`). The service runs with `--role command`, and the host
  attaches with `--role edit`. `--opencode-url`/fixture/static adapters remain
  the explicit manual/test fallback; normal Code creates use per-buffer
  containers through the default supervisor below.
- **Host options forwarded**: `--exit-after-ready`, `--script FILE`, `--width N`,
  `--height N`, `--size PX`, `--theme dark|light` (validated by the launcher;
  missing/other values fail before spawning or reusing anything), `--no-syntax`,
  `--windowed-view`, `--legacy-view`, `--verbose-log`, `--quiet-log`, `--dev-log`,
  `--text`, `--font`, `--primary-text`, `--ppm`, `--ppm-final`, `--ppm-step-dir`,
  `--exit-after-seq N`, `--exit-after-ms N`, `--exit-on-external-update`,
  `--send-key SEQ`, `--send-text TEXT`, `--send-point OFFSET`, `--send-quit`.
  - **Host log**: normal launches use compact dev telemetry (`service_dev` +
    redraw/render timings + session/attention changes, no per-update full view
    snapshot dump). `--verbose-log` (or `TRICH_HOST_VERBOSE_LOG=1`) enables the
    full verbose host log; `--quiet-log` suppresses hot telemetry. `host.log`
    rotates to `host.log.1` at 32 MiB.
  - **Light Mode / theme**: `trich --theme light` starts the window in
    the Solarized light theme (`--theme dark` is the default). Interactively,
    `A-x light mode` and `A-x dark mode` (also `A-x toggle theme`) switch the
    current window; the choice is per window and does not mutate service
    context state.
  - **Options overlay**: the host-owned Options overlay (`A-x options`, `A-x
    options global`, `A-x options profile`; commands `options`, `options
    global`, `options profile`; script `options ...`) edits the effective
    options with scope markers (`default`/`global`/`global_init`/`profile`/
    `init`, `*` when a lower explicit layer is shadowed) and a target layer:
    `profile` by default,
    `t` or `options scope profile|global` (and `options global/profile`) picks
    `global`; `d`/`options delete <key>` resets the key in the target layer so
    the value falls back profile -> global init -> global -> default; script
    `options set <key> <json>` sets the target layer. Bool toggles,
    `core.theme.mode` / `core.theme.palette`, array/struct detail expansion and `g` refresh keep
    working. `Enter` on a plain string option (or `e` on any non-sensitive
    string row, including picker-backed Code rows/enums) opens a prefilled
    option-edit prompt; Enter saves the typed value into the target layer,
    Escape/`C-g` cancels without mutation, and sensitive rows refuse editing
    without opening a prompt or logging values. Effective options follow schema defaults < global opt < global
    init < profile opt < profile init config options (`init.json`; see
    "Option layers and `trich-profile`" below).
    Changed options
    are written to the `trich-window-state/v1` bridge as an optional bounded
    `"option_changes"` map (`{"<key>":{"scope":"profile|global","value":...}}`
    or `{...,"delete":true}`) and applied only to the named profile JSON store
    `opt` map or global store on host exit; the legacy `"options"` map is
    still accepted as profile-layer sets, a bridge containing both maps is
    rejected whole, invalid/oversized maps are ignored whole with a generic
    warning, delete of an absent key is a no-op, global stores are created only
    for global sets, and values never appear in logs/stderr. Host bridge
    encoding refuses an oversized pending map cleanly (no partial JSON).
  - **Syntax**: `--no-syntax` renders buffers plain (disables the bounded
    lexical syntax fallback); the default keeps token coloring on.
  - **Windowed mode (default)**: the launcher forwards the host's negotiated
    windowed view v2 flag over the service socket by default (`mode=windowed`
    logs when the host/service negotiate it; automatic legacy v1 fallback when
    the service/build does not negotiate `view-window-v1`). `--windowed-view`
    remains accepted explicitly. `--legacy-view` (or `TRICH_LEGACY_VIEW=1`) is
    the escape hatch for debugging/tests and runs the full legacy v1 path;
    combining `--legacy-view` with `--windowed-view` is rejected. Launcher
    always supplies `--socket`, so no extra socket flag is needed.
- **Subcommands/flags**: `status`/`--status` (plus `status --json`),
  `logs` (`--lines N`, `-f`/`--follow`), `doctor`, `stop`/`--stop`,
  `restart`/`--restart`, `--help`/`-h`, and `--version` (prints
  `trich build_key=<key> protocol=1`). The host requires
  `WAYLAND_DISPLAY` and a live socket under `XDG_RUNTIME_DIR` (or an absolute
  `WAYLAND_DISPLAY`); missing display fails clearly with exit `2` before
  touching the runtime/service. `status`, `logs`, `doctor`, and `stop` work
  without a display.
  - `status --json` prints schema `trich-status/v0` (no token value;
    exit `0` running, `1` not running, `2` unresponsive/wedged). `logs`
    defaults to the last 80 lines (`--lines N`, `-f`/`--follow`), works
    headless, refuses unsafe log paths, and never prints the token. `logs` /
    `logs -f` scan the service log backward in bounded chunks (and follow
    appended data in bounded chunks with truncation/rotation handling), so
    small tails on large logs do not read or allocate the whole file. `doctor`
    is read-only diagnostics + next steps (exit `0` unless a real blocker);
    `doctor --json` emits additive schema `trich-doctor/v0` with
    `node.required=false` (Node is dev/test/oracle-only; the daily path is
    Node-free, verified by `bin/trich-nodefree-check.sh`) and bounded
    metadata-only `cacheHygiene` counts/sizes for the session catalog, shared
    symbol caches, `workspace-search-fts.sqlite`, and per-buffer opencode
    backups (never reads contents/creates/deletes). Live reuse probes
    protocol health and requires matching launch cwd (the
    launcher process current directory) and explicit context service options;
    mismatch exits `2`,
    and a wedged socket is refused without unlinking a live service.

Runtime layout (directory mode `0700`, created safely; non-symlink owned dir):

- `context.sock` (`0600`) and `token` (`0600`) owned by the Go service.
- `service.pid` (`0600`) written by the Go service.
- `service.log` (`0600`, appended) and `service.argv` (`0600`, JSON argv)
  written by the launcher; `status` prints the service log path and argv.
- `restore.json` default restore file (or the `--restore-file` path), preserved
  across stop/restart. Startup per-view/entry salvage repairs or skips invalid
  restore views/fields with a safe `trich-slice: restore: salvaged ...` log and
  additive `restore_salvage` status (never raw paths/text/tokens); whole-file
  structural failure still stops the service with exit `2`, and the launcher
  error includes a `--no-restore` recovery hint. `--no-restore` starts fresh
  without loading the file and leaves it untouched until an explicit
  `restore-save`.
- Capability/host-token values are read only in memory when needed for
  fallback auto-save restore or `--open top`; they are never printed, logged,
  or written to status/argv metadata (which contain only paths).

Lifecycle:

- **Service binary preflight**: with an active published generation the
  launcher verifies the complete generation trio is executable and skips the
  working-tree freshness/toolchain gate; source-tree merges or a staging build
  cannot break restart (fallback to the previous complete generation happens
  in the wrapper/launcher). Without a generation, before starting a new service
  (first launch, stale recovery, or `restart`), the launcher checks whether
  `logic-go/trich-service` would rebuild its `.build/trich-service` binary and
  whether a usable Go toolchain exists (`GO` if non-empty, baked
  `/home/matt/tools/m2/go/bin/go`, or `go` on `PATH`). A missing/stale binary
  with no toolchain fails early with `service binary is stale/missing (...);
  no Go toolchain on this host. Build it in the dev container: make -C
  trich build (or set GO=/path/to/go).` (or names the bad `GO`
  path), before creating the runtime dir or touching pid/log/argv/stale
  artifacts. The preflight is skipped for live reuse and `status`/`stop`.
- **First invocation** prepares the runtime dir, starts the detached
  `trich-service --service socket --runtime-dir RUNTIME --role
  command ...` (spawned with its current directory set to the launcher's
  launch cwd) when no live service answers on the socket, waits for the
  socket/token/pid (and service `info` readiness), then runs `trich-host
  --socket SOCKET --token-file TOKEN --role edit` in the foreground.
- **Live service reuse**: if the socket answers a bounded unauthenticated
  protocol hello and the token file is valid, a new invocation attaches a new
  host instead of failing (`socket already in use` is avoided); the existing
  pid/context/launch-cwd are kept. The launch cwd and explicit
  service options must match the live service, otherwise reuse fails with exit
  `2`. Profile `code.mounts.extra` edits do not require a restart on reuse: the
  launcher refreshes `RUNTIME/opencode-mounts-extra.json` before host attach
  and the service reads it per mount-candidates/ensure call, so new Code
  buffers see the updated candidates/defaults while existing buffers keep their
  already-selected mounts. A connected but unresponsive service is reported wedged and refused
  (stop/restart), never silently attached or unlinked. Reuse skips the Go
  preflight, so it still works when the local service binary is stale or Go is
  unavailable.
- **Host exit** (close window, `--exit-after-ready`, Escape/Ctrl+q, failure)
  detaches/ends only the host; the service and context stay alive for the next
  attach. The launcher returns the host's exit code. Host exit code `7`
  (the host restart titlebar control/command) re-execs the active published
  generation's launcher (or the on-disk launcher in legacy mode) with the same
  argv/env/cwd after syncing/saving the window-state
  bridge. Restart therefore runs the full fresh-launch path again: global/
  profile `init.json` safety checks, host/service build+preflight, profile and
  mounts reload, auto-save restore, verified stop of the old service, fresh
  service/token/context, regenerated profile config, and host relaunch with
  the same host options (and any newer launcher log defaults). An unsafe or
  invalid init config now makes Restart fail with the same exit-2 warning as a
  fresh launch before stopping the old service. `--no-restore-save` skips the
  restore save (the launcher forwards it to the host so Restart keeps its dirty
  unsaved-buffer confirmation in that mode; with restore auto-save enabled,
  normal Restart skips the prompt because the save preserves modified buffer
  text); notices stay concise and never include the token or profile
  option values. Unless `--exit-after-ready` is used, the host's bridge file
  is synced into the profile (window state/zoom/theme plus any changed
  `"options"` map entries).
- **`stop`** reads `service.pid` and verifies `/proc/<pid>/cmdline` is the
  `trich-service --service socket` for this runtime before `SIGTERM` (with a
  re-verified `SIGKILL` fallback). It stops only that recorded pid and removes
  owned socket/token/pid/argv leftovers (service also cleans its own). A stale
  socket/token/pid is safe to clean when the service is dead; a non-socket
  `context.sock`, symlink, or other-owner file is refused and left untouched.
  A stale `service.pid` pointing at an unrelated live process is ignored (that
  process is never killed). Restore files, logs, and the runtime dir remain.
- **`restart`/`--restart`** runs stop (same verification) then starts a fresh
  service (new token/context; restore file persists) and the host; a later
  host exit 7 re-execs the launcher for the full interactive restart path.

### Monitor trich (`top`) durability workflow (todo 061)

There is no special "monitor mode" or monitor daemon: a durable monitor is a
normal trich/profile whose **own context service** has `top` open on its own
working directory (D17: the context service owns the background sampler; the window is
only a client). A separate monitor trich therefore needs its own service/context
- use a dedicated `--runtime DIR` (profile optional for window state/options):

```sh
# Ready-made monitor launcher: profile Top, dedicated runtime out/top, top open.
./bin/top
./bin/top --width 1200 --height 700   # extra launcher flags pass through
```

`bin/top` is a thin wrapper around
`bin/trich --profile Top --runtime <checkout>/out/top --open top`; it resolves
symlinks before locating the checkout, so a link such as
`~/bin/top -> <checkout>/bin/top` works from any directory. It keeps the
caller's working directory. Bind that command to a GNOME custom shortcut or
`.desktop` launcher for the owner's workspace.

To make `q` close the Top window only from the Top processes surface while
leaving the dedicated monitor service alive for clean `bin/top` reattach, add
this to the `Top` profile's `init.json` (scoped bindings only fire on the main
surface; `q` still closes Top detail/log overlays and types normally in prompts
and editable buffers):

```json
{
  "schema": "trich-init-input/v1",
  "bindings": [
    { "key": "q", "command": "quit", "surfaces": ["processes"] }
  ]
}
``` A separate monitor can use any
dedicated profile/runtime (profile names match `^[A-Z][a-z]+$`), for example:

```sh
# Recipe for the owner's GNOME workspace: a separate Monitor profile/runtime
# whose service keeps sampling even when other trichs restart or their windows
# close. Bind this to a GNOME custom shortcut / .desktop launcher or alias:
alias trich-monitor='(cd ~/src/trich && exec ~/src/trich/bin/trich --profile Monitor \
  --runtime ~/src/trich/out/monitor --open top)'
# GNOME custom shortcut Exec= (one line):
# sh -c 'cd /home/matt/src/trich && exec /home/matt/src/trich/bin/trich --profile Monitor --runtime /home/matt/src/trich/out/monitor --open top'
```

A GNOME `.desktop` file works the same way (`Exec=sh -c 'cd <path> && exec <path>/bin/trich --profile Monitor --runtime <path>/out/monitor --open top'`).
The same `top` command (`A-x top` or `command run top`) remains available in
every trich.

Per-profile top defaults (todo 064) can be set in the dedicated monitor
profile with the option layers, for example (`bin/top` uses profile `Top`):

```sh
./bin/trich-profile --profile Top opt set top.intervalMs 2000
# or for the Monitor example:
./bin/trich-profile --profile Monitor opt set top.intervalMs 2000
./bin/trich-profile --profile Monitor opt set top.sort.field mem_pct
./bin/trich-profile --profile Monitor opt set top.commandMode comm
./bin/trich-profile --profile Monitor opt set top.showPerCpu false
./bin/trich-profile --profile Monitor opt set top.hiddenColumns '["shr_bytes","profile","context"]'
# or a shared default for every profile (profile/init still override it):
./bin/trich-profile --global opt set top.units bytes
```

Validated keys/ranges are listed in the option schema above; the Options
overlay (`A-x options`) shows/edit/reset them in profile or global scope through
the existing bridge. `top.intervalMs` is overridden by an explicit
`--proc-tick-ms`; service-consumed top options take effect when the profile
config is regenerated on the next launch/restart, while `top.hiddenColumns` and
`top.units` apply live to the host renderer. Read-only scope: `top` observes
processes only (host `/proc`, no `/environ`, bounded/redacted cmdline); the
owner-approved safe actions are copy/focus-own-session/open-own-log only and
all destructive process actions are deferred/unsupported (PROCESSES.md §2.2),
and filter text is redacted from logs; filter history persists per profile in
`<profile-dir>/hist.json` (with the other prompt histories; history-store logs
carry counts only).

Durability behavior:

- Closing/reopening a trich's window detaches/reattaches only the host; its
  service and sampler keep running (same pid/socket/tokens/revisions).
- Stopping/restarting **another** trich's host/service never affects the monitor
  trich (separate runtime/context). Restarting the **monitor trich itself** ends
  `top` for that trich (same as killing terminal `top`); the saved restore file
  reopens the `top` tab with its sort/filter/cursor/scroll configuration on the
  next launch and samples immediately. Surviving *other* trichs is the
  requirement.
- `restore.json` persists only the `top` view layout/tab and `processes` view
  config (`sort.key`/`direction`, `filter`, `cursor`, optional `selected_id`,
  plus pane `scroll`); rows/summary/PIDs/comm/cmdlines/environment/tokens are
  never persisted. If `/proc` is unavailable on restore/sample, the surface
  reports structured `state:"error"` (no prior sample) or `state:"stale"` with
  the last rows and bounded `summary.error` code; recovery clears it.
- Optional lightweight check command (headless Weston, deterministic fixture
  procfs): `./bin/trich-processes-durability-check.sh` starts editor
  A and monitor B, restarts A's host/service while asserting B's pid/socket/
  tokens/sampler revisions continue, closes/reopens B's window against the same
  service, saves/restarts B and verifies top config/scroll restore + fresh
  sample, then exercises stale/error `/proc` states and cleanup/no-orphan checks.

### Default Code container supervisor

A plain `./bin/trich` automatically uses Trich-style
per-buffer Code containers on a host with Docker/Podman and the
`trich-code` image: unless an explicit `--opencode-supervisor PATH` or
`TRICH_OPENCODE_SUPERVISOR` is supplied, the launcher resolves the checkout's
`bin/trich-opencode` helper, validates it as a regular executable
file (symlinks/non-regular/non-executable are refused without running them),
and forwards it to the Go service as `--opencode-supervisor`. The Go service
also resolves the same `../../bin` repo sibling from `logic-go/.build` for
direct service invocations. `bin/trich-opencode` is now a POSIX
build-freshness wrapper around the Go `cmd/trich-opencode` CLI (all top-level,
`buffer`, and service fallback commands run without Node; `bin/trich-opencode.mjs`
remains the parity reference/oracle only), and `bin/trich-merge-build` publishes
`.build/trich-opencode` alongside the other commands. Precedence is explicit
`--opencode-supervisor` >
`TRICH_OPENCODE_SUPERVISOR` > resolved default; when env is set the launcher
does not add a conflicting default flag (the service reads the env itself).
A missing/broken default helper or broken explicit supervisor is an explicit
failure, not a silent static fallback: service `code-session create` returns
structured `supervisor_unavailable` with no mutation. `--opencode-url` and
`--opencode-fixture` remain explicit static/manual/test fallbacks and keep
precedence for normal creates when configured.

The dev/Code container image is Trich-owned and builds as `trich-code` from the
repository root (`docker build -f docker/opencode/Dockerfile -t trich-code .`).
`bin/oc-ensure` checks the image inspect state, `.oc-stamp`, and the tracked
image inputs (including `docker/opencode/`, `bin/trich-subsession*.mjs`,
`.dockerignore`) and rebuilds from that
context when needed. `.dockerignore` is an allowlist so `.git`, `out/`, runtime
state/restores, credentials, logs, caches and untracked files never enter the
Docker build context. `docker/opencode/opencode-version.json` is the
Trich-owned OpenCode CLI/client version source used by the Dockerfile and
`bin/trich-mounts` default data-dir resolution (`bin/trich-mounts.mjs` remains
the Node parity reference).

`@opencode/client` is installed into the image from the pinned
`docker/opencode/package.json`/`package-lock.json` manifest
(`npm ci --prefix /opt/trich --omit=dev --ignore-scripts`), not vendored into
git; `node_modules/` stays ignored. The image bakes
`bin/trich-subsession.mjs` and `bin/trich-subsession-lib.mjs` at
`/opt/trich/bin/`, and `/usr/local/bin/subsession` executes that baked helper.
Persisted metadata recording the pre-rename `opencode-bred` image remains
reusable/stoppable as a legacy alias; fresh starts migrate it to `trich-code`.

Container names are compact and Bred-like: per-buffer containers are
`trich-code-<7-digit owner token>-<buffer token>` (generated `buf-N` ids use
just `N`, so a typical name is `trich-code-1234567-1`), and legacy runtime
containers are `trich-code-<7-digit owner token>`. Ownership still comes from
the `trich.runtime`/`trich.context`/`trich.work`/`trich.buffer`/`trich.workspace`
labels. Persisted metadata/containers created before the compact rename under
the old `trich-opencode-<context>[-<buffer>]-<digest>` names remain accepted
for reuse/status/resume/stop/prune (with the same label and identity checks);
stale old containers are replaced, and fresh containers always use the compact
name. Old `trich-opencode-...` names also remain scannable for cleanup/prune.

Container PID 1 init rule: default runs of the `trich-code` image keep its
`ENTRYPOINT ["/usr/bin/tini", "--", "opencode"]` as PID 1 and pass no runtime
`--init` (no double init). Docker/Podman `--entrypoint` replaces that image
entrypoint, so every launch path that overrides it — `bin/codesh
--entrypoint bash` and `trich-opencode`'s custom `--opencode-bin`/metadata
`opencode_bin` runs — passes runtime `--init` to keep orphan reaping and
signal forwarding, including on custom images without tini. New launch paths
must follow the same rule.

Readiness is visible without secrets or candidate values:

- `trich status` human output includes
  `supervisor: present (source=default|flag|env, <path>)` or
  `supervisor: unavailable (source=..., reason, expected <path>)`.
- `trich status --json` includes
  `supervisor: {source, status, present, path?, reason?}` (schema
  `trich-status/v0`).
- `trich doctor` reports `[ok] container supervisor: present
  (source=..., <path>)`, or a `[warn]` with a next step to restore the helper
  or pass a valid `--opencode-supervisor PATH`, alongside runtime/image
  readiness. These checks are read-only and create no runtime directory or
  store.

Live reuse compares explicit supervisor requests with the running service
argv and refuses mismatches (exit `2`) without stopping or mutating the live
service; a pre-048 service without `--opencode-supervisor` is compared against
the resolved default helper rather than silently reusing the wrong supervisor
identity. Restart a pre-048 live service with `trich restart` to pick up
the default helper; a normal plain `--restart` starts the new default.
Token values, URLs, credentials, and mount candidate values/paths are never
printed in status/doctor/argv/log output.

Check: `./bin/trich-check.sh` runs under private headless
Weston (`weston --backend=headless-backend.so --socket=wayland-test
--use-pixman`) and covers `--help`, missing-display errors, one-command startup,
modes/files, fixture/context/restore/work option forwarding, host
width/height/size/ppm/script/exit-after-ready forwarding, `--theme light`
(`host_theme theme=light source=flag` + light PPM), `--no-syntax`
(`host_syntax ... state=disabled`), invalid/missing `--theme` rejection before
service/host spawn, `--windowed-view` acceptance/forwarding (runtime
`mode=windowed` assertion runs when the host advertises the flag; otherwise
reported skipped pending M7-T22), live second attach
reuse, headless `status` and `status --json` (running and stopped), `logs`
tail/`--lines`/follow with SIGINT/SIGTERM, log path safety refusals and token
non-leak, headless `doctor` (ready, blocked missing binary/Go, stale/unsafe
runtime checks without mutating runtime state), token non-leak, `restart`,
interactive host exit 7 restart loop (fake host exits 7 once; bridge window
state sync, auto-save restore split/edits, fresh service/token, profile config
regeneration, `--no-restore-save` sentinel, host relaunch, no leaks), `stop`
cleanup/idempotence, stale socket/token/pid recovery with an unrelated
stale pid, stale stop cleanup, non-owned non-socket/symlink refusal, default
runtime path status, and `--open top` validation/first-frame top/reuse/timing/
non-leak. It verifies the Go wrapper runs with `GO=/nonexistent/go`
after a fresh build. Preflight cases use a temporary sandbox copy of the
launcher/wrapper/sources so the worktree binary and mtimes are never mutated:
missing service binary with `GO=/nonexistent/go` fails clearly without creating
the runtime dir; stale service binary fails clearly for a bad `GO` path and
leaves existing runtime/sentinel pid untouched; live reuse still attaches
despite a stale local binary; a failing host `make` reports the host build
command and does not create runtime state; token non-leak still holds. The
focused startup-latency section verifies `TRICH_NATIVE_TIMING=1` stage logs, one
consolidated service probe on reuse, `build_host` rebuilt=0 fast-path cost, and
that a failing `make` on `PATH` does not block a launch when the host binary is
already current (printing launcher pre-host-spawn medians). The freshness
section derives the dependency list independently with `make -p -n` in a
sandbox, makes each listed host/slice/syntax/protocol input and the syntax
archive newer than `trich-host` and requires a rebuild decision naming that
path, probes missing/unreadable inputs for `rebuilt=1` reasons with the path,
and verifies an up-to-date tree skips `make` (rebuilt=0) without touching
worktree binaries/mtimes. A companion service freshness sandbox check runs
read-only `doctor` probes over `logic-go/Makefile`, `go.mod`, all `*.go` recursively,
optional `go.sum`, and missing/unreadable source dirs, expecting fresh or
stale reasons naming the path. The
final section covers the global opt layer: global-only launch values, profile
override precedence, explicit CLI flags winning, scope-aware Options bridge
set/delete/fallback and isolation, generic invalid/unsafe-global warnings, the
absent-global init-absent fast path (no `trich-profile-config` import, timing
stages present), unsafe/absent-db global directory warnings across launch,
profile-config, doctor, and status, metadata-only doctor/status diagnostics,
and value/token non-leak. The last section covers the option schema and
scope-aware bridge: generated `option_meta` (types/defaults/sources/shadowed/
layers and redacted sensitive layers), profile/global set/delete/fallback and
isolation, global theme isolation from the top-level bridge theme, legacy
`"options"` compatibility, both-maps rejection, invalid/oversized whole-map
ignore, delete-absent global no-create, and secret/token non-leak. For
end-to-end cold/warm/restore numbers and the proposed launcher budget see
`bench/LAUNCHER.md` (`node bench/bench.mjs launcher`).

Limitations: the launcher cannot compile Go on a host without a toolchain (or
the C host without a compiler/dev packages); after Go or host source merges on
such a host, refresh `logic-go/.build/trich-service` and/or
`host-wayland/trich-host` in the dev container (or use `--no-build` with a
fresh prebuilt host). Preflight mirrors the wrapper's rebuild check at launch
time and cannot prevent a source merge racing with service start. Native has no
secrets reader yet (Electron init secrets are not wired natively; never put
secrets in global/profile opt tables). Dynamic option defaults (`core.fontSize`
from `--size`/display/saved zoom, `core.theme.mode` / `core.theme.palette` host default, and the
`code.mounts.extra` empty-list fallback) stay metadata-only so explicit CLI and
derived behavior win; options outside the known schema remain opaque and
read-only in the overlay until a component consumes them. One context
service per runtime dir; no cross-process startup lock (concurrent first
launches may race, the second exits with the service's `socket already in use`
error rather than attaching); host `--scenario`, `FILE` positional, and
scenario contract flags are not accepted with the service client; `stop`
requires a readable verified `service.pid` for a live service (it refuses to
guess otherwise); the host is foreground-only (no background window launcher);
display/seat behavior remains the host's.

## Option layers and `trich-profile`

Native options live in two versioned JSON stores (`trich-profile-store/v1`,
see `PROFILE-STORE.md`) with the same flat `opt(key, value)` maps (JSON
values, key names like `core.fontSize`, `code.mounts.extra`); legacy SQLite
`profile.db`/`global.db` are migrated explicitly with the native Go
`trich-profile migrate` path (cgo `libsqlite3`; no Node invocation):


- **Global store** (user-level, shared by all profiles):
  `${XDG_CONFIG_HOME:-$HOME/.config}/trich/global.json`, managed by
  `trich-profile --global opt ...`. Parent dir `0700`, file `0600`,
  current-user owned, non-symlink, meta `schema_version=1`/`scope=global`.
  Missing `global.json` under a safe or absent parent directory is normal:
  launch, `status`, `doctor`, reads, and `--no-write` never create it; only
  `--global opt set` creates it safely. An existing unsafe parent directory
  (wrong mode/owner, group/other-writable, symlink, non-directory) is invalid
  even when `global.json` is absent. It is never listed by
  `profiles`/`profile list` and cannot be deleted or copied by profile
  management commands. Invalid/unsafe/corrupt global stores warn generically
  as `global_store_invalid` (no option values) and act as no global layer;
  `doctor`/`status` report its path, presence, safety, and opt count from
  metadata only (no values printed, no creation).
- **Global declarative init** (user-level, shared by every profile):
  `${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json`, same
  `trich-init-input/v1` JSON schema/no JS evaluation as profile `init.json`
  (see below). It layers above the global opt store and below profile
  options/init: `defaults < global opt < global init < profile opt < profile
  init`. It is read-only and never created or persisted by the loader:
  file must be regular (or a symlink whose resolved target is regular),
  current-user owned, not group/other writable (`0644`/`0600` allowed), under
  a current-user-owned non-symlink `trich` parent dir without group/other
  access (`0700`); missing global init is silent and zero-cost.
  Invalid/unsafe global init (validation
  failure or unsafe directory/file) exits launch/restart (exit 2) with a
  warning containing `global_init_invalid`, the specific safe code/issue, and
  path, before service/host/runtime side effects and without writing the
  profile store. `doctor`/`status` report the warning and continue read-only;
  direct `trich-profile-config --json` calls still emit the warning and omit
  the global layer. Global init options/state are recomputed on
  every launch and never persisted into the profile store, so steady-state
  launches keep zero writes and changing global init updates effective config
  without touching profile stores. `doctor`/`status` JSON/human diagnostics
  report path/state/present/safe/mode/code/issue/warning/counts plus effective
  merged option/state counts and mounts.
- **Profile store** (per profile):
  `${XDG_CONFIG_HOME:-$HOME/.config}/trich/profile/<Name>/profile.json`,
  managed by `trich-profile` (`--profile NAME` / `--profile-dir DIR`). Stores
  per-profile opt overrides, state, and window geometry as strict versioned
  JSON; writes use an explicit lock file and temp+fsync+rename atomic switch.
  Legacy `profile.db` requires `trich-profile migrate` (backup `profile.db.bak`).

Effective option precedence:

```
defaults  <  global opt  <  global init  <  profile opt  <  profile init
```

Init config options come from `init.json` (`trich-init-input/v1`).
Profile init overrides global init, which overrides global opt; deleting a
profile key falls back to global init then global, and deleting a global key
falls back to the layer below. Profile init options are merged by
`trich-profile-config` and persisted into the profile opt table in one batched
transaction with the profile-config state, so they keep overriding saved
profile values; global init options are never persisted and are recomputed
each launch; unchanged launches perform zero store writes. Bindings, places,
commands, roots, and computed overrides live in init config: global init
state is overlaid by profile init state (commands/places by `name`, bindings
by normalized `key`, roots as a sorted union; no deletion syntax initially),
with profile init persisted while global init is recomputed. Global values
are merged read-only and are never copied into the profile `opt` map.
Explicit CLI flags (`--size`, `--theme`, mount flags,
etc.) still win downstream in the launcher/host/service. The host Options
overlay writes bridge changes only to the selected profile or global layer.

### Option schema, defaults and types

`bin/trich-option-schema.mjs` is the one shared source of truth for
`trich-profile` CLI validation, `trich-profile-config` merge/metadata, and the
launcher fast path (the host reads the resulting metadata from the existing
generated profile-config file, so no extra startup scan/read is needed). Known
native options:

| key | type | default / range / enum | notes |
| --- | --- | --- | --- |
| `core.fontSize` | int | 6..128 | dynamic (host `--size`/display/saved zoom) |
| `core.theme.mode` | str | enum `dark|light` | dynamic (host default/`--theme`) |
| `core.theme.palette` | str | enum `solarized|modern|gruvbox|catppuccin|nord|tokyo|kanagawa|everforest` | dynamic (host palette family default `solarized`/`--theme`) |
| `code.mounts.extra` | array | default `[]` | dynamic; launcher mount validation stays authoritative |
| `core.throwOnWarn.enabled` | bool | `false` | static default |
| `minimap.enabled` | bool | `true` | static default |
| `minimap.text.type` | str | enum `blocks|characters`, default `blocks` | |
| `ruler.col` | int | default `100` | no invented range; host draws guide only when `> 0` and visible |
| `ruler.enabled` | bool | `true` | static default (Bred `ext/ruler`); host vertical guide in editable buffers |
| `core.vc.github.pr.dirs` | struct | object of strings, default `{}` | `value_type: "str"` in metadata |
| `code.agent` | str | default `planner` | default Code agent for new buffers (ignored by per-buffer pickers) |
| `code.provider.agent` | str | default `ollama` | default provider for new Code sessions |
| `code.model.agent` | str | default `deepseek-v4.1-flash:1214` | default model for new Code sessions |
| `code.variant.agent` | str | default `""` | default variant for new Code sessions |
| `code.thinking` | str | enum `mid|full|zen`, default `mid` | default thinking mode for new Code sessions |
| `query.search.url.prefix` | str | default `https://google.com/search?q=` | |
| `query.model.local` | str | default `mistral` | |
| `top.intervalMs` | int | `1000`, range 100..60000 | default top sampler interval; explicit `--proc-tick-ms` wins |
| `top.sort.field` | str | enum of processes sort keys, default `cpu_pct` | default sort for newly created top views |
| `top.sort.direction` | str | dynamic enum `asc|desc` | derived from `top.sort.field` when unset; numeric defaults desc, text asc |
| `top.commandMode` | str | enum `full|comm`, default `full` | initial top display; cmdline stays bounded/redacted |
| `top.showPerCpu` | bool | `true` | initial per-CPU `%CpuN` summary lines default |
| `top.showMemLines` | bool | `true` | initial `MiB Mem`/`MiB Swap` lines default |
| `top.hiddenColumns` | array | default `[]`; items enum of process column keys | host-rendered visibility (payload columns unchanged) |
| `top.units` | str | enum `human|bytes`, default `human` | host memory/size cell units |
| `symbols.cache.enabled` | bool | default `true` | symbol index cache (todo 070); source `logic-go/lsp_config.go parseLSPConfig` |
| `symbols.providers` | array | default `["lsp","index","tags","fallback"]` | symbol provider order (todo 070); source `logic-go/lsp_config.go lspParseProviderOrder` |
| `symbols.lsp.enabled` | bool | default `false`, dynamic (not materialized) | opt-in LSP provider (todo 070); `configured` stays false unless enabled |
| `symbols.lsp` | struct | no static default | top-level LSP config object (deep validation in Go `lsp_config.go`); `symbols.order` alias remains opaque/preserved |

`core.theme.palette` is the additive palette-family selection for the host
named theme families (`solarized` legacy dark/light, `modern`, `gruvbox`,
`catppuccin`, `nord`, `tokyo`, `kanagawa`, `everforest` dark/light variants);
`core.theme.mode` remains the dark/light polarity and both are
dynamic host defaults (not materialized statically) with profile/global layer
precedence preserved. Static defaults materialize into effective `options` (so `trich-profile-config`
and the launcher expose the default layer). Dynamic defaults are marked
`dynamic: true` in `option_meta` and are never materialized statically, so they
cannot override CLI flags or host derivation. `trich-profile opt set` rejects a
known key with wrong type/range/enum (exit non-zero, structured
`option_value_invalid` message naming only the key/expectation, never the
value) for both profile and global stores; unknown keys remain allowed and are
preserved for forward compatibility. Invalid known layer values read from an
existing store/init are skipped with the generic `option_value_invalid` warning
code and fall back profile init -> profile -> global init -> global -> default;
no value is printed.

The effective config keeps schema `trich-init/v1` and adds an additive sorted
`option_meta` object (Go service parsers ignore unknown top-level fields,
verified by existing contract fixtures/tests). Each entry has `type`, `source`
(`default|global|global_init|profile|init`), `shadowed`, `sensitive`, present
`layers` (including `global_init`; redacted to `true` markers for sensitive names), optional static `default`,
`dynamic`, `enum`, `items` (array item enum, e.g. `top.hiddenColumns`),
`min`, `max`, and `value_type` (for string-valued structs such as
`core.vc.github.pr.dirs`). `option_meta` is bounded (max 128 keys,
oversized layer values reduced to presence markers) and deterministic; when
init config owns a key its persisted profile copy is hidden from `option_meta`
so repeated runs are byte-stable, and removing init reveals the profile layer
again. Sensitive names render redacted in the overlay and never appear in
logs/errors; layer values live only in the private 0600 generated config and
private bridge file as needed for safe per-layer editing.

At host exit the scope-aware bridge `option_changes` map is validated whole by
the launcher (bounded keys/depth/nodes/string size and schema checks). Invalid
or oversized maps are ignored whole with a generic warning; the legacy
`"options"` map still means profile-layer sets; if both maps are present the
whole bridge is rejected. Global writes only touch `global.json` (created safely
only for sets; deletes of absent keys are no-ops) and never the profile store,
and profile writes never touch global. The top-level bridge `theme`/`size_px`
profile persistence is skipped when `option_changes` owns that key so a global
theme edit or profile theme delete is not duplicated into the wrong layer. It
is also skipped when the bridge value only echoes the effective global-layer
`core.theme.mode`/`core.fontSize` (no profile override, metadata source
`global` or `global_init`), so a normal host save never shadows a global option
or global init value; host values that differ from the global/global init
layers (interactive profile theme/zoom changes) still persist to the profile
opt table as before.

CLI (`trich-profile --help` has the full text):

```sh
# Global layer (user-level; --global is opt-only)
trich-profile --global path
trich-profile --global opt set core.fontSize 18
trich-profile --global opt set --string core.theme.mode light
trich-profile --global opt list
trich-profile --global opt get core.fontSize
trich-profile --global opt delete core.fontSize

# Per-profile override (profile wins over global; delete falls back to global)
trich-profile --profile Work opt set core.fontSize 21
trich-profile --profile Work opt delete core.fontSize

# Effective merged config (reads only; --no-write never writes/creates stores)
trich-profile-config --profile Work --no-write --json

# One-time lossless migration from legacy SQLite stores (backup kept as *.db.bak;
# native Go cgo libsqlite3 conversion, no Node process)
trich-profile migrate                 # all profiles + global
trich-profile migrate --profile Work  # one profile
trich-profile --global migrate        # global only
```

`--global` combined with `--profile`, `--profile-dir`, `state`, `window`,
`profiles`, or profile management commands is rejected with exit `2`. Errors
never print option values; `list` explicitly prints values for either scope, so
never store tokens or secrets in either opt store.

### Declarative profile init config (`init.json`)

`<profile-dir>/init.json` is the canonical profile init format. It is parsed
as JSON and validated by the Go declarative init loader (mirroring
`trich-init.mjs` with byte-identical config parity tests); **no JavaScript is
evaluated** and no Node process is spawned in the declarative config path. The
`bin/trich-init` CLI is a thin POSIX freshness wrapper around the Go command
built from `logic-go/cmd/trich-init` (`logic-go/.build/trich-init`), sharing
the launcher's declarative loader; `bin/trich-init.mjs` remains the reference
oracle for parity tests (it is not invoked by the wrapper). The input schema is
`trich-init-input/v1`:

```json
{
  "schema": "trich-init-input/v1",
  "options": { "core.fontSize": 17, "code.mounts.extra": [ { "path": "~/src" } ] },
  "go": [ { "key": "C-c d", "name": "go dot", "path": "~/src" } ],
  "bindings": [ { "key": "C-c b", "command": "goto line" } ],
  "places": [ { "name": "Mark", "path": "~/src", "key": "C-c m" } ],
  "commands": [ { "name": "go cmd dot", "path": "~/src" } ],
  "roots": [ "~/src" ]
}
```

- `schema` is required and must be `trich-init-input/v1`; unknown top-level or
  entry fields (including derived fields such as `resolved_path`) are rejected.
  All other fields are optional and default to empty.
- `options`: object of option name -> finite JSON value, equivalent to
  `Opt.set` (last value/JSON key wins, values deep-cloned/normalized). Names
  must match `^[A-Za-z0-9][A-Za-z0-9._-]*$`; values are bounded to 64 nesting
  levels.
- `go`: `{key, name, path}` entries equivalent to `go(key, name, path)`
  (command + key binding). `name`/`key`/`path` bounds and normalization follow
  the shared init grammar.
- `bindings`: `{key, command}` entries covering `bind(key, command)` and
  `Em.on(key, command)`. An optional `surfaces` array (1..16 unique names)
  scopes the binding to host surfaces; omitted scope is the existing
  global/root binding and an explicit `surfaces` must be a non-empty array.
  Prompt, host overlay and context-menu ownership keep precedence over scoped
  bindings, while unscoped bindings keep their global behavior. Valid surface names are `about`, `ascii`, `buffers`, `calendar`,
  `code`, `code-sessions`, `core`, `describe`, `describe-bindings`,
  `describe-command`, `describe-key`, `dir`, `docker`, `docker-details`,
  `editable`, `global`, `man`, `markdown`, `messages`, `options`, `output`,
  `processes`, `samples`, `search`, `test-buf`, and `vc`; invalid names/shapes
  fail declarative validation with `invalid_surfaces`. Output/merge still
  dedupe bindings by normalized key, with scoped entries normalized to sorted
  surface names.
- Key-sequence grammar (shared by the Go launcher declarative loader,
  `trich-init.mjs`, and host profile-config loading): spaces separate 1..16
  printable ASCII tokens; each token is a common named key or a single
  printable ASCII character, with optional uppercase `C-`/`A-` prefixes
  (including `C-A-`). Named function keys are `F1`..`F24` uppercase only;
  lowercase `f8`, `M-F8`/`m-f8` aliases, out-of-range `F0`/`F25`, leading-zero
  `F08`, and malformed prefixes such as `C-f8`/`C--F8` are rejected with
  `invalid_key` (never silently aliased). The host applies the same canonical
  F-key validation when loading profile config bindings/command keys, and live
  Wayland `XKB_KEY_F1`..`F24` presses (including `C-`/`A-`/`C-A-` chords)
  tokenize to those canonical names for profile dispatch and `C-h k`
  describe-key resolution.
- `places`: `{name, path}` or `{name, path, key}` entries covering
  `place(name, path, key?)`/`Place.add`. With `key`, the loader also registers
  the `go <lower name>` command + binding.
- `commands`: `{name, path}` entries equivalent to the statically supported
  `Cmd.add(name, () => Pane.open(path))` form (go command with `key: null`,
  `place: false`).
- `roots`: array of explicit `root(path)` equivalent entries.
- Processing order is fixed: `options`, `go`, `places`, `commands`,
  `bindings`, `roots`; last-wins/dedup/sorting rules are fixed. Path expansion
  (`~`, `home:`, `:`, absolute only), realpath/missing-path `path_missing`
  warnings, derived unique sorted roots, and output schema `trich-init/v1` are
  fixed. `init_file` names the declarative source path.

Validation/security: `init.json` must be a regular non-symlink,
current-user-owned file without group/other write bits under a valid profile
directory; missing `init.json` keeps `init_missing`, reloads only persisted
profile options, and ignores stale persisted init state. Declarative input is
bounded to 1 MiB per file, 1024 entries per section/options, and 64 option
nesting levels; errors are generic and never echo paths, option values, or
secrets. Invalid declarative config fails before any profile store write.
Legacy profile `init.mjs` files are unsupported and ignored as if absent: they
are never evaluated, emit no warning, and have no offline converter or fallback
layer. Personal `ext/init`/profile configs remain user-owned and out of repo
tests; fixtures/tests use synthetic temp paths. Go launcher tests
(`internal/launcher`) include JS reference parity for absent, owner-shape (22
go / 9 bindings / 10 keyed places), and large (200-option) fixtures, plus
wrapper no-Node/freshness/signal checks and regression coverage that `init.mjs`
is ignored without Node evaluation. `trich-init` CLI parity/argument/wrapper
tests live in `internal/launcher/init_cli_test.go`, and
`bin/trich-init-declarative-check.sh` verifies the wrapper runs without Node
and matches the Node mjs oracle output. `doctor`, `status`, and `status --json`
report the effective source and option/state counts and validate
`code.mounts.extra` from merged global/profile layers even when the profile
store is absent.

### Global declarative init (`trich/init.json`)

`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json` uses the same
`trich-init-input/v1` declarative schema as profile `init.json` (no JS
evaluation) and applies to every profile. Precedence is `defaults < global opt
< global init < profile opt < profile init`: profile init overlays global init
state (commands/places by `name`, bindings by normalized `key`, roots as a
sorted union; no deletion syntax initially), while profile options override
global init options. Missing profile init keeps persisted profile options and
inherits global init state but ignores stale persisted profile init state.

Security/validation matches the shared parent directory rules: the
`trich` parent dir must be current-user owned, non-symlink, and not
group/other accessible (`0700`). `init.json` may be a regular file or a
symlink (for example into a separate config repo); its resolved target must
be a regular, current-user-owned file without group/other write bits. Missing
global init (or absent parent dir) is silent and no-cost. Invalid/unsafe
global init (wrong type/owner/mode, dangling or unsafe symlink target,
malformed JSON/schema, unknown fields/limits)
exits launch/restart (exit 2) with a warning containing `global_init_invalid`,
the specific safe code/issue, and path, before service/host/runtime side
effects and without writing the profile store; `doctor`/`status` report the
warning read-only, and direct `trich-profile-config --json` calls still emit
the warning without the global layer. Profile options/init still apply in
diagnostics/config generation.

Global init options/state are never persisted into the profile store:
`trich-profile-config` persists only profile init options/state as before, so
steady-state launches remain zero-write and changing global init recomputes
effective config/mounts/zoom each launch without touching the profile store.
The Go launcher reads it through the same declarative loader in
`internal/launcher`; Node `trich-init.mjs` exports `globalInitPath` and
`evaluateGlobalInit` for parity, and `trich-profile-config.mjs` applies the
same precedence/merge/warnings. `doctor`, `status`, and `status --json` report
metadata-only `globalInit` (path/state/present/safe/mode/code/issue/warning/
counts/warnings), effective merged option/state counts, mounts, and
human `global init:` lines; no option values or secrets appear. Focused
checks cover precedence/merge, missing-init inheritance, invalid/unsafe/
symlink/missing cases, mounts/zoom, sensitive redaction, no-profile-store-write
steady state, and Node/Go byte parity.

Persistence: `trich-profile-config` writes changed options and the
`trich-profile-config/v1` state in one batched atomic JSON store update via
`store.setMany()`; unchanged launches detect no changes and perform zero
writes (no temp/lock files). `--no-write`/`--check` and fresh-profile reads create
neither profile nor global stores, preserve profile/global isolation, and never
copy global values into the profile store. `trich-profile` listing/copy/delete
and the launcher profile config/doctor paths recognize `init.json` as the
managed init file.

Check: `./bin/trich-init-declarative-check.sh` covers schema/parity
(owner-shape synthetic 22 `go`/9 `bind`/10 keyed `place`),
validation/security/bounds, ignored-`init.mjs`/precedence/no-write/isolation,
batched large-options persistence (200 options) and zero-write second launch,
profile management, read-only doctor, and prints a synthetic temp-profile
measurement line (declarative vs absent config stage and batched vs per-option
first write).
Global init has its own coverage in `./bin/trich-profile-config-check.sh`
(precedence/merge, sensitive redaction, invalid/unsafe/symlink warnings,
profile-store no-persist and zero-write steady state),
`./bin/trich-option-schema-parity-check.sh` (`global_init` layer/
source/shadowing/sensitive fixture parity), and Go
`internal/launcher/global_init_test.go` (all-layer precedence, merge semantics,
missing-init inheritance, invalid/unsafe evaluation, mounts/zoom,
diagnostics/redaction, and bridge inherited-value isolation).

### Option and init config migration

Static option values belong in the opt stores instead of init config: put
values that should be shared by every profile in the global store with
`trich-profile --global opt set ...`, and per-profile values via
`trich-profile opt set ...`. Key bindings, places, commands, roots, and static config belong in declarative
`init.json`; values shared by every profile can go in the global declarative init
`${XDG_CONFIG_HOME:-$HOME/.config}/trich/init.json` (same schema,
overridden by profile `init.json`), while profile-specific overrides stay in
`<profile-dir>/init.json`. Init config keeps overriding the stores where still
needed. Secrets stay out of opt stores (native has no secrets reader in this
iteration; do not copy Electron `~/.secrets/trich.json` values into either
store). Known keys must satisfy the schema above (`minimap.text.type` only
accepts `blocks` or `characters`, for example); a rejected `opt set` stores
nothing and never echoes the value. Unknown keys remain accepted as opaque JSON
and are shown read-only in Options until natively consumed.

Worked example (owner keys; native only consumes some today — notably
`core.fontSize` saved zoom/`--size`, `core.theme.mode` profile config/Options
overlay, `code.mounts.extra` mounts merge, and Options overlay keys; others are
validated/store metadata for the host overlay; runtime consumption is still
limited to the noted keys):

```sh
# Global defaults shared by all profiles
trich-profile --global opt set core.throwOnWarn.enabled true
trich-profile --global opt set --string minimap.text.type characters
trich-profile --global opt set ruler.col 80
trich-profile --global opt set --string code.variant.agent fast
trich-profile --global opt set --string code.agent planner
trich-profile --global opt set --string code.thinking mid
trich-profile --global opt set code.mounts.extra '[{"path":"~/src"}]'

# A profile-specific override (for example Work uses another mount/theme/size)
trich-profile --profile Work opt set core.fontSize 21
trich-profile --profile Work opt set --string core.theme.mode dark
trich-profile --profile Work opt set code.mounts.extra '[{"path":"~/work"}]'
```

Inside Trich, Code defaults are also editable without typing option names:
`set global code model` and `set global code agent` open the adapter-backed
pickers and save `code.provider.agent`/`code.model.agent`/`code.variant.agent`
and `code.agent` to the global opt layer; `toggle global code thinking` cycles
`code.thinking`. In the Options overlay (`A-x options global` or `options
profile`), Enter on a Code model/provider/variant/agent row opens the same
default picker for the selected target layer, and Enter on `code.thinking`
cycles its `mid`/`full`/`zen` enum. Saved global values apply to new Code
buffers in the running host and persist through the scoped `option_changes`
bridge; profile/init values still shadow global values per the precedence
above. Per-buffer Code pickers (`set code model`, `set agent`, thinking
toggle) change only the focused Code buffer and never overwrite these options.

The owner/lead runs this migration; agent work does not edit personal init files
or live `~/.config/trich/profile/*` stores.

## `trich-mounts` / `trich-mounts-check.sh`

`bin/trich-mounts` is a POSIX `sh` exec/build-freshness wrapper for the Go
command `logic-go/cmd/trich-mounts` (built to the ignored
`logic-go/.build/trich-mounts` by `make -C logic-go build` or rebuilt by the
wrapper when stale). No Node process is invoked at runtime; the CLI mirrors
the `trich-mounts/v1` candidates/references/mounts/args schema, human
renderers, `--extra-*`/`--selected*` inputs, `TRICH_MOUNTS_EXTRA`, path/auth
safety, file validation, and default data-dir/version resolution.
`bin/trich-mounts.mjs` remains as the pure-function parity reference/oracle.

`bin/trich-mounts-check.sh` validates `trich-mounts` candidate,
selection, reference, mount ordering, CLI error/path-safety, and secret
non-leak behavior. Pure-function oracle expectations are frozen in
`fixtures/trich-mounts-oracle.json`, so the default check does not read legacy
Electron JS. Opt in explicitly when auditing/regenerating the frozen fixture
from a prepared legacy checkout:

```sh
bin/trich-mounts-check.sh
bin/trich-mounts-check.sh --legacy-oracle
bin/trich-mounts-check.sh --update-oracle
```

## `trich-contexts` / `trich-contexts-check.sh`

`bin/trich-contexts` is a POSIX `sh` exec/build-freshness wrapper for the Go
command `logic-go/cmd/trich-contexts` (built to the ignored
`logic-go/.build/trich-contexts` by `make -C logic-go build` or rebuilt by the
wrapper when stale, with no Node process at runtime; the wrapper exports
`TRICH_CONTEXTS_ROOT`). The CLI is the read-only host inventory of
context/runtime directories: bounded symlink-safe scanning (`--root`, repeatable
or default `<root>/out`; `--runtime DIR` for one runtime), live/stale/stopped/
invalid classification, PID verification from `/proc`, socket-connect live
probes, `--live` filtering, deterministic sorting, secret/token non-leak and
credential-URL redaction, managed `profile-config.json`/`opencode-mounts-extra.json`
metadata-only diagnostics with safe counts, and per-runtime `opencode` buffer/
legacy metadata with additive mount/privacy summary fields. `--json` emits
schema `trich-contexts/v1` with deterministic key order; `--help` and exit
codes `0` (scan ok, even empty), `1` (fatal path) and `2` (invalid args) are
preserved. `bin/trich-contexts.mjs` remains as the parity reference/oracle;
`logic-go/internal/contextscli/contexts_test.go` compares Go and Node output
byte-for-byte across scan/CLI/fixture cases, and `bin/trich-contexts-check.sh`
is the end-to-end check (including a fake-`node` assertion that the wrapper
never spawns Node).

```sh
bin/trich-contexts --root "$PWD/out"
bin/trich-contexts --runtime "$PWD/out/session" --json
bin/trich-contexts --live --json
```

## `trich-build` / `trich-build-check.sh`

`bin/trich-build` is a POSIX `sh` exec/build-freshness wrapper for the Go
command `logic-go/cmd/trich-build` (built to the ignored
`logic-go/.build/trich-build` by `make -C logic-go build` or rebuilt by the
wrapper when stale, with no Node process at runtime). It is the deterministic
build/check helper for the Go service (`logic-go/.build/trich-service`) and
Wayland host (`host-wayland/trich-host`): `--service`/`--host`/`--all` select
targets, default mode builds via `make` and prints `path=`/`build_key=` lines,
`--check` is read-only freshness/`--version` build-key inspection, `--json`
emits schema `trich-build/v1`, and `--quiet` suppresses normal stdout. Freshness
derives service inputs (`go.mod`, `Makefile`, optional `go.sum`, non-test `*.go`
recursively) and host inputs from the host `Makefile` (including wildcard
expansion, `WAYLAND_PROTOCOLS_DIR` override, syntax archive/dependency rules,
missing/unreadable input reporting, and shell expressions never executed).
Toolchain: `GO` if executable, else `/home/matt/tools/m2/go/bin/go`, else `go`
on `PATH`; builds use `GOPROXY=off GOTOOLCHAIN=local`; `TRICH_BUILD_ROOT`
overrides the checkout root. Output tails are bounded and redacted. Exit codes:
`0` fresh/build ok, `1` stale/missing or build failed, `2` invalid args or
missing build tooling. `bin/trich-build.mjs` remains as the parity
reference/oracle; `logic-go/internal/buildcli/build_test.go` compares Go and
Node output byte-for-byte on isolated roots (JSON/human/errors/redaction), and
`bin/trich-build-check.sh` validates the wrapper without Node plus real
container builds and post-merge generation behavior.

```sh
bin/trich-build --check
bin/trich-build --check --json
bin/trich-build --service
bin/trich-build --host --quiet
```

## `trich-serve` / `trich-ask` (host-display runner)

The Code buf container has no Wayland display, and we deliberately do not give
it the host's Wayland socket (which would also hand it clipboard/selection
access). Instead, `trich-serve` runs on the host in the GNOME Wayland session
and serves a fixed set of host diagnostics/scenarios over a unix socket; the
agent calls it through `trich-ask`. Modeled on `review/bin/e2e-serve` +
`e2e-ask`: the socket is the grant, jobs are serialised, output streams a line
at a time, and the last line is `exit N`. The daily command is a compiled,
stdlib-only Go binary (`logic-go/cmd/trich-serve` + `internal/trichserve`,
built to the ignored `logic-go/.build/trich-serve`) with **no Node process**
for the server or its jobs; `bin/trich-serve` is a thin POSIX build-freshness
`exec` wrapper (GO env override, baked Go toolchain, or `go` on `PATH`) and
`bin/trich-serve.mjs` remains as the parity reference/oracle. `/startup` runs
the native cold-startup benchmark in-process (`internal/benchstartup`), and
`/scenario` runs canonical state/frame/trace validation in-process
(`internal/trichcontract check`); the daemon spawns only `make` and the built
`trich-host` for jobs (no `node`/`bench.mjs`/`trich-contract.mjs` spawns).
`bin/trich-nodefree-check.sh` verifies the daily host/CLI/wrapper paths never
invoke Node with a failing fake `node` on PATH.

Start the daemon once on the host from a GNOME Wayland terminal:

```sh
cd ~/src/trich
./bin/trich-serve start     # start detached; waits until it answers
./bin/trich-serve status    # running, pid, wayland=yes|no, recent jobs
./bin/trich-serve logs [ID] # newest or named job log
./bin/trich-serve stop
```

Build it in a dev container with:

```sh
PATH=/home/matt/tools/m2/go/bin:$PATH make -C logic-go build
# produces logic-go/.build/trich-service, .build/trich-serve and the other CLIs
./bin/trich-serve status
```

From the container (or host shell) call it with `trich-ask`:

```sh
bin/trich-ask status
bin/trich-ask startup --runs 5 --warmup 1 --stages 3
bin/trich-ask scenario open-edit-save
bin/trich-ask scenario search-forward
bin/trich-ask scenario scenarios/my-case.scn   # relative to 
bin/trich-ask render --text 'hello' --width 800 --height 200
bin/trich-ask render --file js/bred.mjs --width 1000 --height 600
bin/trich-ask jobs
bin/trich-ask log [JOB-ID]
```

- **State/socket**: `<checkout>/out/run/sock` (`out/` is gitignored;
  state dir `0700`, socket `0600`). Jobs, logs, and artifacts live under
  `out/run/jobs/<id>/` (`meta.json` with `argv`, `stages.json`,
  `bench.json`, `*.state/.frame/.trace/.ppm`, `work/`), reachable through the
  shared repo mount. A daemon started in a worktree uses that worktree's `out/`; set
  `WAYLAND_RUN_SOCK=/home/matt/src/trich/out/run/sock` to point a
  client in a worktree at the host daemon in the main checkout, and pass
  `--checkout /home/matt/worktrees/.../trich` to build/run unmerged worktree code.
- **Capability**: `GET /` reports `wayland=yes|no` and the display path; a
  daemon started without a Wayland display (e.g. inside a container) refuses
  `/startup`, `/scenario`, and `/render` with the host start command and
  `exit 1`, and `start` waits until the daemon answers before returning.
- **Fixed API/verbs** (no shell, no arbitrary argv, no caller env, no clipboard
  verb): only spawns `make` in the selected checkout's `host-wayland/`, `node`
  for `bench.mjs`/`trich-contract.mjs`, and the built `trich-host`.
  Checkouts/files are restricted to the repo root and `BRED_WORKTREE_ROOT`
  (default `/home/matt/worktrees`); scenario paths must resolve under the
  checkout's tree and end in `.scn`. `--no-build` skips `make`.
- **Startup job**: builds the host, runs `stages` raw `--exit-after-ready` runs
  (stage median/JSON), then `bench.mjs startup --target native` (`runs`/`warmup`,
  `bench.json`, summary line). Defaults: `runs=5`, `warmup=1`, `stages=3`.
- **Scenario job**: builds, runs `trich-host --scenario ... --ppm ...` on the
  current display, checks `PASS`, stages, rendered frame buffer ink, PPM
  dimensions against the detected scale (`width*scale x height*scale`),
  non-background ink, and `trich-contract.mjs check`. Defaults: 800x320.
  `open-edit-save` and `search-forward` use the tracked fixtures; any other
  `.scn` path is resolved under the checkout.
- **Render job**: renders a file (under an allowed root, <= 2 MiB) or `--text`
  through `trich-host --exit-after-ready --ppm` and reports scale, surface
  metrics, PPM dimensions/ink.
- **Notes**: the host window opens briefly for each run, so display users may
  see fast flashes; only one job runs at a time so measurement/focus does not
  overlap. Socket/jobs are not the host Wayland socket and the container never
  needs that mount. Tested headless under private headless Weston (startup,
  both scenarios, render, scale=2, `wayland=no` refusal, bad-path exit 2).

## `trich-dev status`

Reads `LEDGER.md`, `STATUS.md`, `bench/` JSON results, and scenario results,
then prints a concise owner digest. Read-only: the command never writes
files.

Requirements: POSIX `sh` for the `bin/trich-dev` wrapper and the Go CLI
(`logic-go/cmd/trich-dev`, built to the ignored `logic-go/.build/trich-dev` by
`make -C logic-go build` or rebuilt by the wrapper when stale, with the same
system `libsqlite3` cgo dependency as the other Go binaries). No Node process
is invoked at runtime; `bin/trich-dev.mjs` remains as the reference
implementation for parity tests.

```sh
bin/trich-dev status
bin/trich-dev status --json
bin/trich-dev status --check
bin/trich-dev status --check --json
bin/trich-dev status --root /path/to/trich
```

- Default output is a human digest: current milestone and gate, ready/active/
  blocked rows, scenario pass/fail summary, latest cold/warm/restore/rebuild
  measurements, and decisions needed from the owner.
- `--json` prints the same data under schema `trich-dev-status/v0`, including
  `rows`, `scenarios.results`, `benchmarks.metrics`, `decisions`, and `check`.
- `--check` validates ledger structure and result files and exits nonzero on
  errors. Human output is line-oriented (`FILE:LINE: message`); `--json` prints
  the full digest including `check.errors` and `check.warnings`.
- `--root DIR` (or `TRICH_NEXT_ROOT=DIR`) points at another `trich`
  directory, useful for tests or a temporary scaffold.
- Missing measurements and scenario results are shown as `not measured` /
  `no results recorded`; no useful metrics are invented.

### `--check` validation rules

- `LEDGER.md` exists and contains well-formed milestone and task tables (column
  count, required cells, known statuses, valid/unique IDs, known milestone
  prefix). Task IDs may carry a `/subtask` suffix; an `M<number>` task section
  heading records that milestone when the Milestones table omits it.
- JSON files used for bench/scenario results parse cleanly.

### Result file conventions

The digest is intentionally tolerant of file shapes and uses the newest file
(by mtime) per metric/scenario.

- **Benchmarks**: any `*.json` anywhere under `bench/` (files with `budget` in
  the name are ignored, as are objects with `"kind": "budget"`). Metric keys may
  appear at top level or under `metrics`/`results`/similar containers, and may
  be numbers (milliseconds) or objects with `median_ms`/`value`/`min_ms`/
  `max_ms`/`unit`. Recognized groups are `cold`, `warm`, `restore`,
  `rebuild`/`loop`, and optional `host_load`. Example:

  ```json
  {
    "date": "2026-12-19",
    "machine": "host",
    "metrics": {
      "cold": { "median_ms": 180, "min_ms": 170, "max_ms": 200 },
      "warm": 40,
      "restore": 60,
      "rebuild": 800
    }
  }
  ```

- **Scenarios**: JSON under `scenarios/` or `oracle/` whose path has a
  `results/` directory or whose filename contains `result`. Accepted shapes
  include `{ "results": [ { "name", "status", "reason"? } ] }`,
  `{ "scenarios": { "name": "pass" } }`, a bare array, or a direct
  name-to-status map. Statuses map to `pass`, `fail`, `skip`, `pending`, or
  `other`; the latest result per scenario name wins.

## `trich-dev watch`

Read-only lead view over the local opencode SQLite database (the same store the
UI uses for child/worker sessions). It shows active sessions by default, with
the current `OPENCODE_SESSION_ID` excluded, filtered to the project directory
(the repo root). It reads `session_v2` plus each session's
latest `reasoning` and `tool` parts; nothing is written to the DB or repo.

Requirements: the Go `bin/trich-dev` CLI (`logic-go/.build/trich-dev`, built
with `CGO_ENABLED=1` and system `libsqlite3`) and an existing opencode DB
(default `${XDG_DATA_HOME:-~/.local/share}/opencode/opencode.db`, or
`TRICH_OPENCODE_DB` / `--db PATH`). No Node or `node:sqlite` runtime is needed;
`CGO_ENABLED=0` builds keep status/check working and report watch as
unavailable. `bin/trich-dev.mjs` is retained only as the parity reference.

```sh
bin/trich-dev watch
bin/trich-dev watch --all
bin/trich-dev watch --session ses_xxx
bin/trich-dev watch --parent ses_xxx
bin/trich-dev watch --json
bin/trich-dev watch --limit 5 --chars 200
```

Options: `--all` (include idle/completed sessions), `--session ID`,
`--parent ID`, `--dir DIR` (default repo root), `--any-dir`,
`--include-self`, `--limit N` (default 10), `--chars N` (default 160),
`--db PATH`, `--json`.

For each session the digest prints status (`running`, or `idle` +
`idle_outcome` when finished), title, id/parent, matched ledger task (from an
`M0-T1` style title token) with its ledger status/owner, agent/model, age and
last activity, reasoning/tool part counts, the latest reasoning snippet
(truncated, labeled as a thought — treat it as a hypothesis, not evidence),
and the latest tool name/status/input summary. Sessions are a lead steering aid
for spotting loops, scope drift, and blockers; summarize them into
`STATUS.md`/`LEDGER.md`, don't copy raw reasoning into permanent docs or
fixtures.

## `trich-session` (command-role session control)

Controls a live trich context over its per-context Unix socket using the
`command` role of protocol v1 (`PROTOCOL.md`). The daily CLI is a compiled
Go binary (`logic-go/cmd/trich-session` + `internal/launcher/session_cli.go`,
built to the ignored `logic-go/.build/trich-session` by `make -C logic-go
build` or rebuilt on demand by the thin POSIX freshness wrapper
`bin/trich-session`). No Node process is invoked; `bin/trich-session.mjs`
remains as the parity/oracle reference and `bin/trich-session-check.sh` is the
end-to-end check (including a fake-`node` assertion that the wrapper never
spawns Node).

```sh
bin/trich-session status                 # human fields (context/role/restore)
bin/trich-session --runtime DIR --json status
bin/trich-session save                   # alias: save-restore (restore-save op)
bin/trich-session --socket PATH --token-env VAR --json status
bin/trich-session --runtime DIR --json quit
```

Commands: `status` (lifecycle status), `save`/`save-restore` (write the
session restore file via command-role `restore-save`), and `quit` (clean
shutdown, waiting for socket and runtime token cleanup). Options: `--runtime
DIR` (default `<checkout>/out/session`, layout `DIR/context.sock` + `DIR/token`),
`--socket PATH` with `--token-file PATH` or `--token-env VAR`,
`--json`, `--timeout MS` (overall operation timeout, default 5000), `--help`.
`--runtime` cannot be combined with `--socket`/`--token-file`/`--token-env`,
and `--token-file`/`--token-env` are mutually exclusive.

Safety: token files must be regular, owned by the current user, non-symlink,
and mode `0600` (no group/other access); runtime dirs and sockets are
lstat-checked for ownership/non-symlink/socket type before connecting. Tokens
are read only in memory, never printed, logged, or placed on argv, and are
redacted from every response/error. Exit codes: `0` ok, `2` usage/auth/startup
validation, `3` service rejection, `5` transport/timeout. `--json` emits one
stable JSON object; errors also print `trich-session: <code>: <message>` to
stderr.
