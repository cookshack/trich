/* Offline spell-check dictionary, word-at-point extraction, and suggestion
 * formatting for `spell check word` / `spell check word at point`. Host-local
 * and deterministic: no logic service op, network, or subprocess. */
#ifndef HOST_SPELL_H
#define HOST_SPELL_H

#include <stddef.h>

#define HOST_SPELL_MESSAGE_CAP 1024
#define HOST_SPELL_WORD_CAP 256
#define HOST_SPELL_OK 0
#define HOST_SPELL_SUGGESTIONS 1
#define HOST_SPELL_UNKNOWN 2
#define HOST_SPELL_LOADING 3
#define HOST_SPELL_UNAVAILABLE 4

typedef struct {
  int status;
  char message[HOST_SPELL_MESSAGE_CAP];
  int known;
  int total_suggestions;
  int alternatives;
  int truncated;
  int word_len;
  const char *reason;
  char reason_buf[32];
} HostSpellResult;

void host_spell_init(void);
void host_spell_shutdown(void);
void host_spell_reset_for_tests(void);

/* Bred wordAt(line, col) parity over UTF-8 codepoint columns. Returns 1 and
 * writes a bounded space-delimited token to out when a non-empty word exists. */
int host_spell_word_at_point(const char *line, size_t line_len, int col_cp,
                             char *out, size_t out_cap);

/* Check one word (case-insensitive ASCII dictionary lookup, edit distance 2,
 * frequency-ranked top suggestion + up to four alternatives). */
void host_spell_check(const char *word, HostSpellResult *out);

const char *host_spell_status_name(int status);

#endif
