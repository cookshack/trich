# gvmd + gvm-libs multi-root symbol fixture (todo 065/070)

Deterministic fixture tree for the `SYMBOLS.md` §4.4 multi-root workspace
scenario: `gvmd/` is the context work root (`root-0`, `root_path "."`) and
`gvm-libs/` is a configured profile root (`root-1`, `root_path
"../gvm-libs"`). The symmetric variant launches in `gvm-libs/` with `gvmd/`
configured, and the parent-root variant configures the directory containing
both (deepest-root ownership keeps each file under its own root).

Contents exercise cross-root include/import resolution (`gvm/base/foo.h`,
`gvmd/callback.h`), duplicate definitions across roots (`foo`, `dup_fn`),
C/Go/JS/Python declaration/prototype/macro/scope/reference parsing, comment/
string masking traps, and `TAGS.mjs`/classic tag fallback fields.

## Recipe (work root gvmd, dependency root gvm-libs)

```sh
# 1. Copy the fixture into a temp workspace (or use your own gvmd + gvm-libs)
cp -R logic-go/fixtures/symbols/gvmd-gvm-libs/gvmd /tmp/work/gvmd
cp -R logic-go/fixtures/symbols/gvmd-gvm-libs/gvm-libs /tmp/work/gvm-libs

# 2. Profile declarative init.json in the profile dir:
#    {"schema":"trich-init-input/v1","roots":["/tmp/work/gvm-libs"]}
#    (legacy init.mjs equivalent: api.root("/tmp/work/gvm-libs"); convert with
#     trich-init --to-declarative)
node bin/trich-profile-config.mjs --profile Main --profile-dir PROFILE_DIR --json > profile-config.json

# 3. Start the context with work root /tmp/work/gvmd and pass
#    --profile-config profile-config.json to both service and host.
```

Cross-repo navigation: `goto definition`/`definition` for `foo` in
`src/main.c` ranks `../gvm-libs/src/foo.c` definition above
`../gvm-libs/include/gvm/base/foo.h` declaration; `dup_fn` returns distinct
ranked candidates in both roots (`src/local.c` + `../gvm-libs/src/dup.c`);
`gvmd` <-> `gvm-libs` jumps open/edit/save/restore with safe relative paths
(`../gvm-libs/src/foo.c`); `workspace symbols`/`find references` merge tiers
and preserve provenance. Active roots are default search/index bases (not
security allow-lists) per todo 075; OS permissions/mounts decide live path
attempts, while responses/logs/restore/cache expose only safe relative paths
and redact secrets/tokens/options.

## Expected snapshot

`expected-workspace-symbols.json` (`trich-symbol-workspace-fixture-v1`) lists
normalized `workspace-symbol` candidates for `foo`, `dup_fn`, and
`gvmd_callback` (stable content-derived candidate ids, rank/confidence,
providers and `also_from`; `elapsed_ms`/query envelope excluded). Stage-58
`logic-go/symbol-index-check.mjs` compares live headless output against it
(`symbols-omnisearch-fixture`); see
`logic-go/OMNISEARCH-HANDOFF.md` for the omnisearch handoff contract.
