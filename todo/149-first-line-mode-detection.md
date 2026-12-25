# 149 — First-line mode detection (shebang + Emacs modeline) like Bred

Status: done 2026-12-25 — merged `c0701a0` (rebased `ae5d284`+`2c273a3`+`c0701a0` onto main 7363995; TEST-COVERAGE conflict resolved): host bounded first-line helper (`syntax_detect_first_line`/`syntax_detect_effective`: Bred shebang/node-gjs regex/Emacs modeline, filename precedence, UTF-8/binary bounds) + centralized effective language for modeline/icon/gutter/syntax lexer/bridge/Assist/Buffers/Describe Buffer; logic windowed v2 `buffer.first_line` additive derived ≤4096-byte metadata (never persisted/logged; legacy v1 unchanged) + service-client parse; new `host-wayland/tests/181-first-line-mode.sh` 823 lines, `logic-go/firstline_test.go` 98 lines, host unit +157 checks; README/PROTOCOL docs. Gates: worker focused 181/076/091/093/095/137/139 PASS twice (11.9s/11.2s), full host 119/119 PASS wall 146.5s, host-unit 665/0, focused Go + go test ./... PASS (one unrelated launcher timing flake reran PASS); lead post-rebase focused 181/076/091/093/095/137/139 PASS 7/7 14.19s + `go test TestFirstLine|TestWindowed` PASS; full main host 122 + logic gate in progress. Residual: detection scans line 0 only (bounded 4096) per card; Bred prefix gaps (`env sh`/`dash`/`zsh`) and BOM/leading-blank non-match preserved; existing legacy service_text diagnostic unchanged.
Priority: p1
Area: host content-based editable mode detection (shebang/modeline) + modeline/icon/syntax language fallback / tests+docs
Verified against: main `5b44ace` (2026-12-25; planner sync #71; 134/149 merged; 131/137/158 WIP on main; 159 WIP branch; 150-157/160 queued)
Touches: `host-wayland/{host_render.c,host_internal.h,host_special_views.c if mode/icon,host_assist.c if mode info,host_prompts.c/wayland-host.c if script/status mode projection,README.md,TEST-COVERAGE.md,tests/076-m7-syntax.sh,tests/093-gutter.sh,tests/115-* or affected mode tests,test-headless.sh,new focused first-line-mode test,host_unit_tests.c}`; `logic-go/{editops.go,views.go,service.go,PROTOCOL.md only if additive first-line/mode metadata or language classification required for windowed/core; fixtures/tests}`; `syntax/{host_bridge.c,host_bridge.h,tests/checks}` only if detected language feeds syntax bridge or first-line helper lifted there; no option-schema/theme/benchmark changes.
Conflicts: **Hard deps:** none. **Hard file conflicts:** none active; merged **124** palette/theme, **064/070/127/106/116/120/121/125/126** baselines; **129** host modeline parity is in flight (branch `agent/trich-todo-129`) and touches modeline/mode-label rendering; 149 must coordinate named hunk split or wait until 129 merges if it alters modeline mode-name/icon text/size; **130** logic Dir viewport and **132/133** Markdown disk state/popup in flight are mostly unrelated production files (132 may touch logic `views.go`/`service.go`/`PROTOCOL.md` if mode detection adds metadata; coordinate named hunk split); existing `syntax_detect_language`/`host_mode_from_syntax`/`host_mode_info_for_entry` and renderer `lex_lang` calls are filename-only. **Split required (named sections):** live **129** owns host modeline layout/mode label; 149 owns content mode/lang selection feeding mode info/syntax, coordinate named function to avoid touching 129's modeline draw geometry (or serialize if modeline text model changes); live **130/132/133** logic slices share `logic-go/views.go`/`service.go`/PROTOCOL only if content detection requires service metadata — 149 owner host helper first; only add named minimal logic metadata if needed (coordinate split); live **131** Describe Key/ASCII, **133** popup, **134** clear echo, **136** Docker UI, **137** ruler, **138** prompt panel, **139** function keys, **140** profile go, **141** close all buffers, **142/143/144/145/146/147/148** share host render/special/assist/prompt/README/tests in other functions — named ownership or serialize; live **128** active-line/cursor palette affects syntax/render colors not filename/content mode detection; named split; **098/113/135** runner/service slices production-disjoint except named docs/tests; **113** runner files disjoint. **Doc-only coordination:** README/TEST-COVERAGE/PROTOCOL/test numbering/PPM/test-hunk merges; lead integrates docs. **Parallel-safe with:** **113** (runner disjoint), logic-only cards only with named `views.go`/`service.go`/PROTOCOL/test splits; host cards only with named function/test-hunk splits or after serializing (129/130/132/133 merged baselines). Preserve C host + Go logic service split, canonical contracts, 075 path-attempt policy, roles/capabilities/redaction (no first-line content in logs), 124 palette baseline, syntax/lexical contracts, 106 cwd, 127/129 pending modeline geometry, and no `LEDGER.md`/`STATUS.md`/`DECISIONS.md` edits.

## Goal

Owner feedback (2026-12-25): "missing mode detection based on first line of
file, like bred does; eg `#!/bin/sh`, `#!/usr/bin/env bash`". Electron
Bred chooses an editor mode from file content when filename-based mode is
unknown/text (`js/wode-view.mjs:314-345` `modeFromFirstLine`): shebang lines
and Emacs `-*- mode: ... -*-` markers select shell/makefile/python/js etc,
which then drives modeline/mode name/icon and syntax highlighting. Trich
currently chooses editable mode/language only from filename/extension; a
file with no known extension (or `.txt`) beginning `#!/bin/sh` or
`#!/usr/bin/env bash` stays Text, has no Shell mode/icon, and highlights as
plain text. Implement Bred-compatible content mode detection and propagates
it through modeline/mode info/gutter/syntax/Assist.

## Current state

- Bred oracle `~/src/bred/js/wode-view.mjs:314-345`:
  ```
  function modeFromFirstLine(content) {
    if (content && content.length) {
      l = WodeLang.langs.find(lang => lang.firstLine &&
            (new RegExp(lang.firstLine)).test(content))
      if (l) return WodeMode.modeFromLang(l.id)
      if (content.startsWith('#!/bin/sh')) return 'sh'
      if (content.startsWith('#!/bin/bash')) return 'sh'
      if (content.startsWith('#!/usr/bin/env bash')) return 'sh'
      if (content.startsWith('#!/usr/bin/make')) return 'makefile'
      if (content.startsWith('#!/usr/bin/env python')) return 'python'
      m = content.match(/-\*-\s*(?:mode:\s*)?(\S+).*-\*-/)
      if (m) {
        mode = m[1].toLowerCase()
        if (Mode.get(mode)) return mode
      }
    }
    return 0
  }
  ```
  Lang firstLine regex in `js/wode-lang.mjs:214`: JavaScript `firstLine:
  '^#!.*\\b(node|gjs)'` (matches `#!/usr/bin/env node`, `#!/usr/bin/node`,
  `#!/usr/bin/env -S node`, gjs shebangs across content start). Modes must
  exist (`Mode.get`); modeline marker can be `-*- mode: python -*-` or
  `-*- python -*-` (case lowercased; whitespace flexible per regex; Bred
  regex searches entire content, function named FirstLine — test first-line
  vs whole-content behavior carefully). Bred call site
  `js/wode-view.mjs:401-407`: `mode = WodeMode.modeFor(path); if (mode ==
  'Ed') mode = 'text'; if (mode ? (mode == 'text') : 1) mode =
  modeFromFirstLine(data.data) || mode;` — filename/extension/name mode
  wins when known/non-text; content detection is fallback only when path
  mode is missing or `text` (so `.sh` remains sh even with a Python
  shebang, `.py` remains python, `Makefile` remains makefile; `.txt` with
  `#!/bin/sh` becomes sh; no-extension `script` with shebang becomes shell).
  Bred maps sh→sh mode/lang shell; python/makefile/javascript→their modes;
  lang controls syntax highlighting. Bred does not recognize
  `#!/usr/bin/env sh` or `#!/bin/dash` in this function (only exact
  prefixes above + node/gjs regex + modeline) — mirror Bred exact behavior
  and document known gaps unless owner explicitly extends.
- Trich host `host-mode`: `syntax_detect_language(name, alt)`
  (`host-wayland/host_render.c:2297-2338`; basename/extensions/alt title
  only, no content), `host_mode_from_syntax` (`host_render.c:2367-2435`)
  maps `SYN_LANG_GO/C/JS/PYTHON/JSON/SHELL/MARKDOWN/DIFF/SQL/HTML/XML/MAKE/
  CMAKE/CSS/MIXED/PLAIN` to HostModeInfo key/name/lang/icon/badge.
  `host_mode_info_for_entry` (`host_render.c:2447-2495`) for editable uses
  `syntax_detect_language(path, e->title)` (path = `e->buffer_name` or
  title), ignoring buffer text; `host_mode_info_current`/`for_service_pane`
  same; `host_special_views.c` Buffers list/Describe rows use
  `syntax_detect_language(name, ...)`; `host_assist.c` may report mode info;
  syntax renderer computes `lex_lang = syntax_detect_language(nm,
  ae->title)` (`host_render.c:6042/6196/9240`) and requests syntax bridge
  language from filename (`syntax/host_bridge.c:407
  trich_syntax_detect_language(req->filename)`, `host_render.c` syntax
  request builder); gutter/token views key off same lang; `host_modeline`
  displays mode name/icon from HostModeInfo. `logic-go/editops.go:523`
  language classification by extension only for slice/editor info;
  `views.go` snapshot editable entries include `buffer_name`, `title`,
  `has_buffer_text`/`text` when full text supplied (windowed views may omit
  full text; verify `service-client.c:2027/2457` e->text/v->buffer_text
  availability, windowed/large files, core/slice legacy path
  `slice_current_text`). `host_file_prompt`/script `open-file` goes through
  service snapshot; restored buffers/`revert-buffer`/save-as/modified-on-disk
  reload need detection applied to fresh content.
- Existing tests: `076-m7-syntax.sh` extension-based languages/shell
  shebang highlighted as preproc? README line ~2351 notes shell shebang as
  preproc in lexical highlighting; `093-gutter.sh`, `115`, `091`, `095`
  Buffers modes, `075` palette PPM, `test-headless.sh` legacy/core mode
  info; no first-line/shebang/modeline mode detection tests. Bred oracle only
  external reference; no existing content-based mode fields in
  PROTOCOL/window snapshot (would need additive metadata only if host cannot
  obtain first line for windowed/core views).

## Requirements

1. **Implement Bred `modeFromFirstLine` semantics in host.** Add a pure
   helper (e.g. `host_mode_from_first_line_text(const char *text, size_t
   len)` or shared in host_render/host_internal) bounded to the first line /
   Bred regex rules: trim/read first line safely (NUL/control/invalid UTF-8
   safe, cap length e.g. 4KB without breaking UTF-8; not full huge file
   copy); match Bred exact rules in order: lang firstLine regex
   `^#!.*\b(node|gjs)` → JavaScript, then prefixes `#!/bin/sh`→shell,
   `#!/bin/bash`→shell, `#!/usr/bin/env bash`→shell, `#!/usr/bin/make`→
   Makefile, `#!/usr/bin/env python`→Python, then Emacs modeline
   `/-\*-\s*(?:mode:\s*)?(\S+).*-\*-/` lowercased and accepted only if the
   resulting mode exists in the host mode registry (map Bred mode keys `sh`,
   `python`, `makefile`, `javascript`, `shell`, etc. to existing Host mode
   info/syntax lang; also accept Bred/built-in mode aliases e.g. `sh`,
   `shell`, `python`, `makefile`, `js`/`javascript` only if `Mode.get`
   equivalent exists — document mapping in parity table). Preserve exact
   Bred prefix/ordering/limits (`#!/usr/bin/env bash` recognized, plain
   `#!/usr/bin/env sh` not unless explicitly extended/documented;
   shebang must begin at byte 0; CRLF line allowed; blank/comment lines
   before shebang do not match; modeline whitespace/case/optional `mode:`
   per Bred regex). Content detection is **fallback only** when filename/
   extension-based detection is unknown/plain/text per Bred call-site rule:
   explicit `.sh`/`.py`/`.js`/`Makefile` etc never overridden by shebang;
   `.txt`/no-extension/unrecognized extension can be promoted; `.md`/etc
   non-text wins; existing filename mapping untouched. Return no match for
   empty/whitespace/non-script content.
2. **Wire detected mode through effective language/mode for all editable
   views/surfaces.** Compute effective `SyntaxLang`/HostModeInfo once per
   view from filename + content fallback for service/legacy/core editable
   buffers (open, reopen, restore, revert-buffer, save-as rename, file
   change reload/modified-on-disk explicit reload, windowed/large view if
   first line available in snapshot or minimal bounded service metadata;
   focus/palette/theme switch). Use effective lang for: modeline mode
   name/icon/badge (e.g. Shell name/icon, Makefile/Python/Javascript),
   editable status/Assist/Buffers list/Describe rows, title/mode text where
   derived from host_mode_info, syntax highlighting/lexer selection +
   syntax bridge request language/filename fallback (shell shebang
   highlighted as comment/preproc per existing shell rules, Makefile/Python
   tokens highlighted), gutter/diagnostic token modes; avoid duplicating
   inconsistent filename-only result in `host_assist.c`/`host_special_views.
   c`/`host_render.c`. Preserve existing mode overrides/forced modes
   (`markdown edit`, prompt/options/etc), non-editable surfaces Code/Dir/
   output/processes/Markdown rendering unaffected; keep buffer state
   snapshot/restore bytes unchanged (detection is derived, no mutation, no
   file writes, no protocol change if host has text). If windowed/large
   editable views omit full text and core lacks text access, add the
   smallest additive metadata/protocol field needed (e.g. first line/language
   hint from logic-go service, bounded/control-safe, PROTOCOL updated,
   canonical contracts preserved, `service-client` parse/log fields
   additive; coordinate named hunk split with merged 130/132/133 and
   tests) — otherwise keep pure host-derived from existing text. Add
   additive bounded log evidence? (e.g. mode detection source/final mode
   key/lang with no content text leak, if helpful; follow existing log
   patterns/redaction).
3. **Tests/docs/non-negotiables.** Add focused host test (headless
   Weston/real Wayland + core/legacy + windowed if service metadata added)
   with fixtures: no-ext `script` containing `#!/bin/sh`, `#!/bin/bash`,
   `#!/usr/bin/env bash`; `make-script` `#!/usr/bin/make`; `py-script`
   `#!/usr/bin/env python`; `node-script` `#!/usr/bin/env node` and
   `#!/usr/bin/env -S node`; `.txt` files with each shebang; Emacs modelines
   `-*- mode: python -*-`, `-*- sh -*-`, unknown mode ignored; precedence
   `.sh` with python shebang remains Shell, `.py` with sh shebang remains
   Python, `Makefile`/`a.py`/`a.js` unchanged; `#!/usr/bin/env sh` behavior
   documented/pinned; CRLF/BOM/leading blank/non-match; long first line
   (bounded no crash), binary/control/invalid UTF-8 safe, empty file; open/
   reopen/restore/revert/save-as rename/reload/cwd focus; assert modeline
   mode name/icon/gutter/PPM + syntax highlighting evidence/word/line tokens
   and Buffers/Assist/describe mode info agree; dark/light/modern/scale2/
   narrow PPM; no first-line/full-content/path/token leak in logs/status;
   windowed/large/core legacy paths covered. Update/extend affected
   `076-m7-syntax.sh`, `091/core-editor`, `093-gutter`, `095-buffers-modehelp`,
   `test-headless.sh` where exact mode/syntax/PPM assertions change; update
   `host-wayland/README.md`, `TEST-COVERAGE.md`, `syntax/README`/`logic-go/
   PROTOCOL.md` if language metadata/bridge behavior changed, documenting
   Bred rules/precedence/exceptions. Preserve C host + Go logic service
   split, canonical `.state`/`.frame`/`.trace`/PROTOCOL contracts, 075
   path-attempt policy, role/capability checks, redaction, existing filename
   language mapping/syntax token grammar/palette 124 baseline, 106 cwd,
   pending 127/129 modeline geometry (coordinate 129), no option-schema/
   theme-engine/benchmark/latency cards; no `LEDGER.md`/`STATUS.md`/
   `DECISIONS.md` edits.

## Acceptance

- Focused first-line-mode test, affected `076-m7-syntax.sh`, core/gutter/
  Buffers/modeline tests and `make -C host-wayland check` (supported
  `HOST_TEST_JOBS`) PASS twice for focused and once full (document unrelated
  flake rerun); `go test ./...` logic-go PASS if metadata/touched; syntax/
  bridge checks PASS if touched.
- Evidence: fixture matrix proves Bred `modeFromFirstLine` parity
  (shebang prefixes, node/gjs regex, Emacs modeline accepted modes,
  precedence over/under filename), modeline mode name/icon changes from
  Text to Shell/Makefile/Python/Javascript, syntax highlighting tokens
  reflect detected language (shebang comment/preproc and language tokens),
  open/reopen/revert/save-as/reload/restore/core/windowed paths propagate,
  dark/light/modern/scale2/narrow PPMs + mode logs, no content/token leak.
- Report branch, commit hash(es), exact commands/results, PPM/log evidence,
  docs updates, residual limitations. Do not edit `LEDGER.md`/`STATUS.md`/
  `DECISIONS.md`.

## Worker instructions

- Create your own worktree from current `main`:
  `WT="${BRED_WORKTREE_ROOT:-/tmp/opencode}/trich-todo-149"`
  `git -C /home/matt/src/trich worktree add -b agent/trich-todo-149-first-line-mode "$WT" main`
  (reuse/reset if it exists; if branch exists attach it).
- Work only in `"$WT"`. Never edit canonical `/home/matt/src/trich`, never
  merge/rebase main, never push. Coordinate named function/hunk splits with
  active modeline card 129 and logic cards 130/132/133, plus host renderer
  cards 128/131/137/138/139/144/148. Commit WIP after each compiling
  milestone; report branch, hashes, tests, results, PPM/log evidence,
  residual risks.
