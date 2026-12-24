# M7-T17/M7-T26 vendored upstream provenance and notices

This tree vendors upstream sources, pinned to exact commits/tags. All
components are MIT-licensed; their upstream `LICENSE` files are kept alongside
the vendored files. `vendor/SHA256SUMS` contains the SHA-256 of every vendored
file (183 files before SHA256SUMS itself). The existing runtime/Go/JSON/C,
JavaScript and Python files are unchanged from earlier pins. New SQL, HTML,
XML, Make, CMake and CSS additions are recorded below; the CMake highlights
query has one documented deterministic predicate conversion and SQL's
generated parser is reproducible from its pinned grammar with the pinned CLI.
CSS uses the upstream query unmodified plus the `queries/css.scm` production
supplement.

## Pinned sources

| Component | Upstream repo | Tag | Commit | Archive SHA-256 | License |
| --- | --- | --- | --- | --- | --- |
| tree-sitter runtime | https://github.com/tree-sitter/tree-sitter | v0.27.3 | `a1e07467b9bcfffe154936c496450ef0f7c0e80a` | `aafd4a7b39f592a9c55fa5967050550306ea60d083ecc1bd1b20009fd37ccfa2` (1,040,294 B) | MIT (`vendor/tree-sitter/LICENSE`) |
| tree-sitter-go | https://github.com/tree-sitter/tree-sitter-go | v0.25.0 | `1547678a9da59885853f5f5cc8a99cc203fa2e2c` | `a71543d63f82b917457f47a3f6dbecd8087592fabc49a757da82c3e00c0e93de` (211,400 B) | MIT (`vendor/tree-sitter-go/LICENSE`) |
| tree-sitter-json | https://github.com/tree-sitter/tree-sitter-json | v0.24.8 | `ee35a6ebefcef0c5c416c0d1ccec7370cfca5a24` | `9e4a7391cc3a9f4b87b382956dd01bc1f99fb1afcdc86b2c152c8a1bd14444d5` (39,858 B) | MIT (`vendor/tree-sitter-json/LICENSE`) |
| tree-sitter-c | https://github.com/tree-sitter/tree-sitter-c | v0.24.2 | `b780e47fc780ddc8da13afa35a3f4ed5c157823d` | `dc3979e40fce678c27273ba8ab93b48b5acd6b91d1dfde6a4451222d366d689f` (382,014 B) | MIT (`vendor/tree-sitter-c/LICENSE`) |
| tree-sitter-javascript | https://github.com/tree-sitter/tree-sitter-javascript | v0.25.0 | `44c892e0be055ac465d5eeddae6d3e194424e7de` | `a13fa28148e41bb939b2c2b8cd73c4b4295273b70cbac55a7a589020f52b9611` (310,032 B) | MIT (`vendor/tree-sitter-javascript/LICENSE`) |
| tree-sitter-python | https://github.com/tree-sitter/tree-sitter-python | v0.25.0 | `293fdc02038ee2bf0e2e206711b69c90ac0d413f` | `b74d8ba6730535354175436208fe1452fd464f235263959ca40b8bf32cb23dc6` (266,292 B) | MIT (`vendor/tree-sitter-python/LICENSE`) |
| tree-sitter-sql | https://github.com/DerekStride/tree-sitter-sql | v0.3.9 | `64d6707541898bf17a306033050b1932524e215f` | `857e64971db846b9de720c5032dcc0156b150cc1446d7ca5840ff23d0b11dec3` (105,271 B) | MIT (`vendor/tree-sitter-sql/LICENSE`) |
| tree-sitter-html | https://github.com/tree-sitter/tree-sitter-html | v0.23.2 | `5a5ca8551a179998360b4a4ca2c0f366a35acc03` | `5a198c1bb13ad848ccf2b91dca3d8ac39af63f4da98ad4814b8e27107889eb94` (49,928 B) | MIT (`vendor/tree-sitter-html/LICENSE`) |
| tree-sitter-xml | https://github.com/tree-sitter-grammars/tree-sitter-xml | v0.7.0 | `4b64dd3a03ec002258d6268d712fd93716d6ab57` | `e93293550a10535197c6d682a79fcf2942f6a3b1277118d37beb0dcf0a6255cb` (98,364 B) | MIT (`vendor/tree-sitter-xml/LICENSE`) |
| tree-sitter-make | https://github.com/tree-sitter-grammars/tree-sitter-make | v1.1.1 | `5e9e8f8ff3387b0edcaa90f46ddf3629f4cfeb1d` | `4fbeedc40982964d357f79eb27de65065b561904de16d07b15ee155c67bfc85c` (118,301 B) | MIT (`vendor/tree-sitter-make/LICENSE`) |
| tree-sitter-cmake | https://github.com/uyha/tree-sitter-cmake | v0.7.6 | `a3ec2b2144daf7132e7ee824d8cab9610523d10f` | `06abc122b27af1a04fc4269705ec9c296c0457a796ecd7177f66deff5574432e` (66,973 B) | MIT (`vendor/tree-sitter-cmake/LICENSE`) |
| tree-sitter-css | https://github.com/tree-sitter/tree-sitter-css | v0.25.0 | `dda5cfc5722c429eaba1c910ca32c2c0c5bb1a3f` | `c47392e483feb9137d8f0acf9ca6e916b820122c260324454a9980c75c98c3c5` (132,925 B) | MIT (`vendor/tree-sitter-css/LICENSE`) |

Archive URLs have the form
`https://github.com/.../<repo>/archive/<commit>.tar.gz` and were fetched on
2026-12-20. The runtime v0.27.3 annotated tag object is
`dab62361142cbfa333df926ca75950a29ac7d075`, the JavaScript v0.25.0 annotated
tag object is `f76aea6aa47322ea5c208c9c2e67f4a350d554f3`, and the Python
v0.25.0 annotated tag object is `d326e4cad262cf681656e130960e49dfc04c03ea`;
the commits they point at are shown above. The SQL/HTML/XML/Make/CMake/CSS
tags above are lightweight tags pointing directly at the listed commits.
Generated parser ABI versions: Go 15, JSON 14, C 15, JavaScript 15, Python 15,
SQL 14, HTML 14, XML 14, Make 14, CMake 14, CSS 15; runtime
`TREE_SITTER_LANGUAGE_VERSION` is 15 with minimum compatible 13.

## What is vendored

- Runtime `vendor/tree-sitter/src/` (upstream `lib/src`, including
  `src/unicode/` and `src/wasm-stdlib/`), `vendor/tree-sitter/include/tree_sitter/api.h`,
  and `vendor/tree-sitter/LICENSE`. Nested upstream licenses under `src/`
  (`unicode/LICENSE`, `wasm-stdlib/libc/LICENSE`) are preserved.
- For each grammar: `src/parser.c`, `src/tree_sitter/*.h` (parser.h, alloc.h,
  array.h), `queries/highlights.scm`, `LICENSE`, plus `grammar.js` and
  `src/grammar.json` for provenance. Go, JSON and C do not ship a `scanner.c`.
  JavaScript, Python, SQL, HTML, XML, CMake and CSS each ship an upstream
  external scanner (`src/scanner.c`), compiled into its own `*_scanner.o`
  archive member alongside the parser object.
- SQL (`vendor/tree-sitter-sql/`): upstream `src/scanner.c`, `grammar.js`,
  `LICENSE`, `queries/highlights.scm` are pinned at v0.3.9. Upstream 0.3.9 does
  not check in `src/parser.c`, so it was generated deterministically from the
  pinned `grammar.js` with `npx --yes --package=tree-sitter-cli@v0.24.7 --
  tree-sitter generate`; the resulting `src/parser.c` (17,383,606 B, SHA-256
  `852e088fb8470952cdb2a1b78c1c58626c7d91562b26baa4672d51f9754bf580`),
  `src/grammar.json` and `src/tree_sitter/*.h` are vendored with that
  provenance note.
- HTML (`vendor/tree-sitter-html/`): `src/parser.c`, `src/scanner.c`,
  `src/tag.h` (scanner-private header), `queries/highlights.scm`, `LICENSE`,
  `grammar.js`, `src/grammar.json`.
- XML (`vendor/tree-sitter-xml/`): only the XML subgrammar is vendored
  (`xml/grammar.js`, `xml/src/parser.c`, `xml/src/scanner.c`,
  `xml/src/grammar.json`, `xml/src/tree_sitter/*.h`,
  `queries/xml/highlights.scm`), plus `common/common.mjs` (grammar provenance)
  and `common/scanner.h` (included by the XML scanner). The DTD subgrammar is
  intentionally not vendored. `gen_queries.py` maps XML to
  `tree-sitter-xml/queries/xml/highlights.scm`.
- Make (`vendor/tree-sitter-make/`): `src/parser.c`, `queries/highlights.scm`,
  `LICENSE`, `grammar.js`, `src/grammar.json`.
- CMake (`vendor/tree-sitter-cmake/`): `src/parser.c`, `src/scanner.c`,
  `queries/highlights.scm` (filtered as below), `LICENSE`, `grammar.js`,
  `src/grammar.json`.
- CSS (`vendor/tree-sitter-css/`): `src/parser.c`, `src/scanner.c`,
  `src/tree_sitter/*.h`, `queries/highlights.scm` (unmodified upstream),
  `LICENSE`, `grammar.js`, `src/grammar.json`. Production refinements live in
  `queries/css.scm` (appended after the vendor query by `gen_queries.py`).

### Deterministic CMake query predicate conversion

Upstream CMake v0.7.6 `queries/highlights.scm` (SHA-256
`935161098bf9e335d4984496626a46d13a650df9145871a9578fe0e25a3e9a6c`) uses two
Neovim Lua-pattern predicates (`#lua-match?`) that the production engine does
not evaluate; leaving them active would ignore the predicate and over-broaden
the matches. The vendored copy (SHA-256
`1b78102d6ebe14375060ea9ffa1bc5a4755ed47436b849cf29b7e1e1767ae647`) converts
exactly these two lines to the engine-supported `#match?` POSIX/rust-regex
form with equivalent ASCII semantics:

```diff
-(#lua-match? @constant "^[%u@][%u%d_]+$"))
+(#match? @constant "^[@A-Z][A-Z0-9_]+$"))
-(#lua-match? @keyword.directive "^#!/"))
+(#match? @keyword.directive "^#!/"))
```

No other CMake query bytes differ from upstream. All new-language queries
therefore have zero unsupported predicates.

Key file SHA-256s (full list in `vendor/SHA256SUMS`):

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| `vendor/tree-sitter/include/tree_sitter/api.h` | 50348 | `ddef8095491063813cc21d4ec149d9afccb0988557d37b0d4c82947d5ea006c5` |
| `vendor/tree-sitter/src/lib.c` | 405 | `a9830f5a1e72db564afef45f690510cf0aa751075ed855789e26c9f25f087b80` |
| `vendor/tree-sitter-go/src/parser.c` | 1572685 | `3dbf6ed1238b5dfcf2be4d2f2d4cb27a14d34f34d7784eccccbfd532fd4a6d85` |
| `vendor/tree-sitter-go/queries/highlights.scm` | 1421 | `81182c986547eba7fa6316e82dfd621fb13b8fc89efac85432aee51a48ed0896` |
| `vendor/tree-sitter-json/src/parser.c` | 27668 | `e8e1ff5df0d73e3b82574129724e68ef4fa0faf1b8c43dd3f5c1a84839f830ab` |
| `vendor/tree-sitter-json/queries/highlights.scm` | 172 | `0511524465b56aed122580792254e68b6abbbfde7119f1d02b135acbe278233f` |
| `vendor/tree-sitter-c/src/parser.c` | 3872012 | `f2883ff9b21f4a5bd5553c1b10366c418947d17a7bc6bf256124a7542f079dd2` |
| `vendor/tree-sitter-c/queries/highlights.scm` | 1432 | `3378d854dda695b2b282b9468247524ed4271ef74af691033d2e36883379409c` |
| `vendor/tree-sitter-javascript/src/parser.c` | 2855934 | `67209ca7ef6e1a4f74e29e48b5928455f892fe1821a3960fbcd62f4e972f7384` |
| `vendor/tree-sitter-javascript/src/scanner.c` | 10576 | `b3d3f64284d97bf80749c026862427782cf7ecc0b7dc094e6698ab311c9a42c7` |
| `vendor/tree-sitter-javascript/queries/highlights.scm` | 2739 | `d3630ae6dc9b2b27b230b5f8bb92b05cd491fb12bff353dae62a0a6d780461ee` |
| `vendor/tree-sitter-python/src/parser.c` | 3439646 | `a895f10b3cf7b2608f3283b43cd5cfed70971c7ee4a0136abbaaccbc4a7a25e0` |
| `vendor/tree-sitter-python/src/scanner.c` | 15470 | `6db82134ac2d4c90a1a1475487a625cface02662ebda9b7478cad9c7147e9afe` |
| `vendor/tree-sitter-python/queries/highlights.scm` | 1957 | `a6708f209381618e2b398972c8f1ccd892f0c064eab35a2a3f911c3e22e79a7e` |
| `vendor/tree-sitter-sql/src/parser.c` | 17383606 | `852e088fb8470952cdb2a1b78c1c58626c7d91562b26baa4672d51f9754bf580` |
| `vendor/tree-sitter-sql/src/scanner.c` | 4844 | `de17b5cffc3c86f56cf6630abb969330c3c839a81ece0b901bdac0ecee93c403` |
| `vendor/tree-sitter-sql/queries/highlights.scm` | 7775 | `80e726903b67fbe471bf1272a447ab6a6758e95654f9e9c8f5c2e4af729af8de` |
| `vendor/tree-sitter-html/src/parser.c` | 66466 | `65768172733b3bbe461cbdc14ea928f00fbfcc51d8ac68f0a5c72071c6a0bbf1` |
| `vendor/tree-sitter-html/src/scanner.c` | 10796 | `5c0a0567e010277b81fe63be0acd04f6b44c3ef3063ac01429b910c1d22f0dca` |
| `vendor/tree-sitter-html/queries/highlights.scm` | 197 | `1ebb3811a8cdc054385b847a3aac6fbf7079faefd5b3dfab5bbad256cd5afdcf` |
| `vendor/tree-sitter-xml/xml/src/parser.c` | 240185 | `e41811d97cfd672a902924a3d99bdf696d6fcec08188a35404e4a3d2698ab844` |
| `vendor/tree-sitter-xml/xml/src/scanner.c` | 7688 | `e7f401b138bbb0bd3f736c196dddcb74ff627fef2427e333bc4a7a629c0ad3b0` |
| `vendor/tree-sitter-xml/queries/xml/highlights.scm` | 2281 | `aa4a561c846928c3a4d885acbe690a60689661a45684babe16cf8b7a1509b610` |
| `vendor/tree-sitter-make/src/parser.c` | 980790 | `659bb2a3712bc6ecf77a96c82de2bc3062141f405c96d52582b2e01bd8722152` |
| `vendor/tree-sitter-make/queries/highlights.scm` | 3465 | `295045cf653f02bdca99f86bd34667eabbc474939056209655505fae3c8c83f4` |
| `vendor/tree-sitter-cmake/src/parser.c` | 539369 | `ece92c2e3fbf15634fb90fab91d0af749348c069d27208eeb10dcdd4e77fe5a2` |
| `vendor/tree-sitter-cmake/src/scanner.c` | 4759 | `2efdd1d1dd872eddc31c2d3ca6caa680c06191b042bccc86382cbde4523ffe2d` |
| `vendor/tree-sitter-cmake/queries/highlights.scm` | 10549 | `1b78102d6ebe14375060ea9ffa1bc5a4755ed47436b849cf29b7e1e1767ae647` |
| `vendor/tree-sitter-css/src/parser.c` | 504262 | `2e5150071220012ee635ac9e2119f4f3a93e0b51a7a3b69ab0cd87c18cf5e51e` |
| `vendor/tree-sitter-css/src/scanner.c` | 3469 | `18dae8c8c4f515f28a3dc7ffb5bda259b06013a752921dc411a2fad8ecf78988` |
| `vendor/tree-sitter-css/queries/highlights.scm` | 1177 | `23f7948a3817a0d06d7120158c3bee4ec5b58daa77e524985a4738b364db17b2` |

The production `syntax/build/libtrich_syntax.a` links these sources;
host GUI integration is wired by M7-T18.
