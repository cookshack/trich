# Oracle

The Electron Bred checkout (external, default `~/src/bred`, override
`TRICH_ELECTRON_ROOT`) is a **frozen historical behaviour reference**, not a
live test dependency. This directory holds the recorded
fixtures produced from it and the opt-in legacy driver. Fixtures must be
deterministic and sanitized of environment paths and secrets.

## Files

- `run.mjs` — CLI driver. By default it validates the committed scenarios and
  `fixtures/<name>.json` statically (no Electron launch). `--legacy` explicitly
  launches the frozen Electron Bred to compare against the recorded fixtures;
  `--update` re-records fixtures from Electron.
- `electron/main.mjs` — Electron wrapper app copied into a temp app directory by
  `run.mjs`. It sets the external Electron Bred checkout as `app.setAppPath(root)`, rewrites
  `process.argv` so Trich's Commander parser only sees its own flags, imports
  unmodified `js/main.mjs`, runs the scenario through the renderer, and writes
  the sanitized result.
- `scenarios/*.json` — scenario event/wait/expect files.
- `fixtures/*.json` — recorded canonical state + rendered frame text for each
  scenario.

## Commands

From the repo root:

```sh
# List scenarios
node oracle/run.mjs --list

# Default: static validation of scenarios + committed fixtures (no Electron)
node oracle/run.mjs

# Validate one scenario statically
node oracle/run.mjs --only open-edit-save

# Opt-in legacy replay against the frozen Electron Bred checkout
# (TRICH_ELECTRON_ROOT / ~/src/bred with node_modules/electron + prepared lib/)
node oracle/run.mjs --legacy --repeat 2

# Re-record fixtures from Electron (also verifies repeats match)
node oracle/run.mjs --update --repeat 2

# Optional timeout (ms) for legacy scenario waits
node oracle/run.mjs --legacy --timeout 6000
```

`oracle/results/latest.json` records the last verified legacy Electron run:
2026-12-23 at frozen legacy commit `f781a9c65` (`--repeat 2 --timeout 6000`,
3/3 passed). The regular `m5/check` and full test gate run only the static
validation; pass `--legacy-oracle` to `m5/check.mjs` to opt into the Electron
replay.

Current recorded fixtures:

- `open-edit-save` — direct renderer open (`Pane.open`), `C-n`, type
  `beta\n`, `C-x C-s`, verify buffer, echo `Saved`, and file content.
- `open-file-prompt` — `C-x C-f` prompt, type relative path
  `../work/prompt.txt` from the initial `$HOME` pane, wait for listing
  selection, `Enter`, verify opened text buffer.
- `search-forward` — open `search.txt`, `C-s`, type `three`, verify search
  prompt and point (line 3, col 6).

## Scenario format

A scenario is a JSON object:

```json
{
  "name": "open-edit-save",
  "description": "optional",
  "dirs": [ "sub" ],
  "files": { "a.txt": "alpha\n" },
  "collect": [ "a.txt" ],
  "steps": [
    { "event": "open", "path": "a.txt" },
    { "wait": "buffer", "path": "a.txt", "hasEd": true, "ready": true },
    { "event": "key", "keys": "C-x C-s" },
    { "event": "type", "text": "beta\n", "keyDelay": 20 },
    { "event": "command", "name": "about" },
    { "wait": "file", "path": "a.txt", "text": "alpha\nbeta\n" }
  ],
  "expect": {
    "current": { "name": "a.txt", "modified": 0, "text": "alpha\nbeta\n" },
    "point": { "line": 3, "col": 1 },
    "echo": "Saved",
    "search": { "needle": "three", "failed": 0 },
    "files": { "a.txt": "alpha\nbeta\n" }
  }
}
```

Events:

- `open` — calls Trich's renderer `Pane.open(absPath, 1, cb)` directly. The
  external Unix socket path is not used (the scenario contract is the resulting
  state, and this avoids socket timing/transport variance).
- `key` — synthetic `KeyboardEvent('keydown')` sent to
  `globalThis.onkeydown`; supports `C-x C-f`, `C-s`, `Enter`, etc.
- `type` — literal characters as key events (newlines become `Enter`), sent
  one key at a time with a small delay (`keyDelay`, default 20 ms) so async
  prompt lists can settle between characters instead of racing.
- `command` — invokes `globalThis.trich.Cmd.run(name, currentBuf, 1, undefined)`
  directly.

Wait types:

- `buffer` — match current pane's buffer `path`, `name`, `mode`, `modified`,
  `hasEd`, `ready`, `text`.
- `prompt` — open-file prompt mode has `.trich-open-under-f.selected` (optional
  `name`).
- `echo` — footer echo `equals`/`contains`.
- `file` — file on disk has exact `text`.

## Driver/env setup

- Electron is launched with `--no-sandbox --disable-gpu
  --disable-dev-shm-usage --ozone-platform=headless`.
- Ozone headless gives a 1x1 screen; the wrapper shows the window and Trich gets
  explicit `--bounds 0,0,1200,800`, yielding a 1200x800 renderer viewport.
- Each run gets fresh temp `HOME`, `XDG_CONFIG_HOME`, `XDG_RUNTIME_DIR`,
  `XDG_CACHE_HOME`, `XDG_DATA_HOME`, `TMPDIR`, and workspace:
  `<temp>/home`, `<temp>/config`, `<temp>/run`, `<temp>/work`. `TZ=UTC`,
  `LANG=C.UTF-8`, `LC_ALL=C.UTF-8`.
- The wrapper package uses `name: "trich"` and root `package.json` version, and
  `run.mjs` seeds `$XDG_CONFIG_HOME/logic-go/.last-deps-check` with the git HEAD so
  Trich skips its dependency scan/splash.
- Flags passed to Trich: `--profile Oracle --skip-init --backend codemirror
  --bounds 0,0,1200,800`. `TAGS.mjs` is absent in a fresh checkout, so startup
  waits for Trich's normal "Failed to load TAGS" message fallback.
- Startup waits for `Ready!`, loaded editor backend, `Ext.get('core')`, and TAGS
  settled (or failed as above), then waits for message count to be quiet for
  150 ms (up to 3 s) and one animation frame.
- All `executeJavaScript` calls are wrapped in a timeout
  (`min(4 s, --timeout)`) and log the function name/arguments on hang.

## Sanitization and captured shape

String replacement covers `workspace` → `<WORKSPACE>`, `HOME` → `<HOME>`,
`config` → `<CONFIG>`, `run` → `<RUN>`, temp root → `<TMP>`, repo root →
`<REPO>`, replacing longest paths first; `\r\n` is normalized to `\n`.

Each fixture has `scenario`, `state`, and `frameText`:

- `state`: `cwd` (path + dirname), current buffer metadata/text/point,
  `dirSelected`, sorted `buffers` metadata/text (including welcome/home/messages),
  frame layout (label, width, current/retracted, panes), `echo`, `search`
  (needle/failed), and collected scenario files read from disk.
- `frameText`: canonical textual render of top echo/search, current tab, and
  each frame/pane (`pane buffer=... mode=... modified=...`, editor lines, dir
  names, or `<messages omitted>`). Messages pane text is deliberately omitted
  because it contains timestamps/volatile diagnostics. No timestamps, PIDs, or
  secrets are included.

## Determinism notes / limitations

- Fixtures are byte-for-byte deterministic on the same machine; `--repeat 2`
  runs each scenario in a fresh temp environment and rejects any difference.
- Temp paths are sanitized; `cwd` omits path-derived length fields. Paths like
  `<WORKSPACE>/a.txt` contain no host environment details.
- Async nondeterminism is controlled by explicit state/echo/file waits, a quiet
  message settle at startup, a frame settle before capture, and per-key delay
  during `type`.
- Upstream Trich's lazy-language `makeLang` loop for plain text and failed loads
  was fixed in `b8e33d532`; the wrapper no longer seeds the `Text` language.
  Verified deterministic on `--repeat 2` with that fix.
- The driver uses Trich's renderer globals/DOM classes (`globalThis.trich`,
  `Pane.open`, `.trich-open-under-f.selected`, etc.) and may need updates when
  Trich internals change.
- It runs the JS/Trich checkout with `--skip-init`; user extensions and TAGS
  are intentionally absent.
- Electron prints its standard CSP security warning on stderr; it is not part
  of captured output.
- The checkout's generated `lib/` must be prepared (`make prep`/postinstall in
  the host checkout); the driver does not generate or repair `lib`.
