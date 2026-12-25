# Offline spell-check dictionary

`frequency_dictionary_en_82_765.txt` is the English frequency dictionary
used by Bred's optional `ext/spell` extension and by the native Trich host
`spell check word` / `spell check word at point` commands.

- Format: one `word frequency` entry per line, ASCII lowercase, 82,765 unique
  entries (1,331,885 bytes). Frequencies are raw corpus counts; higher is more
  frequent.
- Provenance: copied verbatim from Bred `ext/spell/lib/` (itself bundled from
  the `spellchecker-wasm` npm package v0.3.3, which derives its SymSpell
  dictionary data from the SymSpell / Norvig English frequency list).
- License: `spellchecker-wasm` is MIT licensed; see
  `LICENSE.spellchecker-wasm` in this directory. Bred's extension package
  declares `CC0-1.0`.
- Runtime: the host reads this file locally with no network fetch and no
  subprocess. It resolves `$TRICH_SPELL_DICTIONARY` when set, otherwise
  `<app_dir>/data/spell/frequency_dictionary_en_82_765.txt` (falling back to
  `<app_dir>/host-wayland/assets/spell/...` if copied there). `app_dir` is the
  checkout/install root found from the running host executable (same rule as
  About / `A-g e`).
- Bounded: the loader caps the dictionary at 4 MiB and 200,000 entries.
  Lookup lowercases ASCII, checks exact membership, and otherwise ranks
  deterministic Damerau-Levenshtein distance <=2 matches by frequency
  descending then word ascending (top suggestion plus up to four alternatives
  in Bred's `(OR  ...)` format; `...` when more than five matches; `??` when
  none). The optional Bred bigram dictionary is not bundled:
  `ext/spell/spell.mjs` calls `checkSpelling` (single-word lookup), not
  `checkSpellingCompound`, so bigram phrase suggestions are not observable in
  the Bred spell commands.
