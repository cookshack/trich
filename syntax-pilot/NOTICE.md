# M7-T17 vendored upstream provenance and notices

This pilot builds against the shared pinned upstream vendor tree in
`../syntax/vendor` (the production tree is a superset). No upstream code was
patched. All components are MIT-licensed; their upstream `LICENSE` files are
kept alongside the vendored files. `../syntax/vendor/SHA256SUMS` contains the
SHA-256 of every vendored file (183 files before SHA256SUMS itself; the
original pilot subset was 109 files).

The pins below are the original M7-T17 pilot pins, unchanged in the shared
tree.

## Pinned sources

| Component | Upstream repo | Tag | Commit | Archive SHA-256 | License |
| --- | --- | --- | --- | --- | --- |
| tree-sitter runtime | https://github.com/tree-sitter/tree-sitter | v0.27.3 | `a1e07467b9bcfffe154936c496450ef0f7c0e80a` | `aafd4a7b39f592a9c55fa5967050550306ea60d083ecc1bd1b20009fd37ccfa2` (1,040,294 B) | MIT (`../syntax/vendor/tree-sitter/LICENSE`) |
| tree-sitter-go | https://github.com/tree-sitter/tree-sitter-go | v0.25.0 | `1547678a9da59885853f5f5cc8a99cc203fa2e2c` | `a71543d63f82b917457f47a3f6dbecd8087592fabc49a757da82c3e00c0e93de` (211,400 B) | MIT (`../syntax/vendor/tree-sitter-go/LICENSE`) |
| tree-sitter-json | https://github.com/tree-sitter/tree-sitter-json | v0.24.8 | `ee35a6ebefcef0c5c416c0d1ccec7370cfca5a24` | `9e4a7391cc3a9f4b87b382956dd01bc1f99fb1afcdc86b2c152c8a1bd14444d5` (39,858 B) | MIT (`../syntax/vendor/tree-sitter-json/LICENSE`) |
| tree-sitter-c | https://github.com/tree-sitter/tree-sitter-c | v0.24.2 | `b780e47fc780ddc8da13afa35a3f4ed5c157823d` | `dc3979e40fce678c27273ba8ab93b48b5acd6b91d1dfde6a4451222d366d689f` (382,014 B) | MIT (`../syntax/vendor/tree-sitter-c/LICENSE`) |

Archive URLs have the form
`https://github.com/tree-sitter/<repo>/archive/<commit>.tar.gz` and were
fetched on 2026-12-20. The runtime v0.27.3 annotated tag object is
`dab62361142cbfa333df926ca75950a29ac7d075`; the commit it points at is shown
above. Generated parser ABI versions: Go 15, JSON 14, C 15; runtime
`TREE_SITTER_LANGUAGE_VERSION` is 15 with minimum compatible 13.

## What is vendored

- Runtime `../syntax/vendor/tree-sitter/src/` (upstream `lib/src`, including
  `src/unicode/` and `src/wasm-stdlib/`),
  `../syntax/vendor/tree-sitter/include/tree_sitter/api.h`, and
  `../syntax/vendor/tree-sitter/LICENSE`. Nested upstream licenses under `src/`
  (`unicode/LICENSE`, `wasm-stdlib/libc/LICENSE`) are preserved.
- For each grammar: `src/parser.c`, `src/tree_sitter/*.h` (parser.h, alloc.h,
  array.h), `queries/highlights.scm`, `LICENSE`, plus `grammar.js` and
  `src/grammar.json` for provenance. None of these pins ship a `scanner.c`.
  A future grammar with an external scanner needs `scanner.c` compiled into the
  same grammar object and its header vendored too.

Key file SHA-256s (full list in `../syntax/vendor/SHA256SUMS`):

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| `../syntax/vendor/tree-sitter/include/tree_sitter/api.h` | 50348 | `ddef8095491063813cc21d4ec149d9afccb0988557d37b0d4c82947d5ea006c5` |
| `../syntax/vendor/tree-sitter/src/lib.c` | 405 | `a9830f5a1e72db564afef45f690510cf0aa751075ed855789e26c9f25f087b80` |
| `../syntax/vendor/tree-sitter-go/src/parser.c` | 1572685 | `3dbf6ed1238b5dfcf2be4d2f2d4cb27a14d34f34d7784eccccbfd532fd4a6d85` |
| `../syntax/vendor/tree-sitter-go/queries/highlights.scm` | 1421 | `81182c986547eba7fa6316e82dfd621fb13b8fc89efac85432aee51a48ed0896` |
| `../syntax/vendor/tree-sitter-json/src/parser.c` | 27668 | `e8e1ff5df0d73e3b82574129724e68ef4fa0faf1b8c43dd3f5c1a84839f830ab` |
| `../syntax/vendor/tree-sitter-json/queries/highlights.scm` | 172 | `0511524465b56aed122580792254e68b6abbbfde7119f1d02b135acbe278233f` |
| `../syntax/vendor/tree-sitter-c/src/parser.c` | 3872012 | `f2883ff9b21f4a5bd5553c1b10366c418947d17a7bc6bf256124a7542f079dd2` |
| `../syntax/vendor/tree-sitter-c/queries/highlights.scm` | 1432 | `3378d854dda695b2b282b9468247524ed4271ef74af691033d2e36883379409c` |

The project is a feasibility pilot only; no host/Wayland/logic-go code links
these sources yet.
