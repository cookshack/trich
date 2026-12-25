/* Todo 151: host-local offline spell checker.
 *
 * Mirrors Bred ext/spell/spell.mjs observable behavior without the WASM
 * checker: wordAt(line, col) space-delimited extraction, lowercase lookup in
 * the English frequency dictionary, Damerau-Levenshtein <= 2 suggestions
 * ranked by frequency (then word) with includeSelf, and Bred's exact status
 * formatting ("OK", "top (OR  a b c d...)", "??", loading/unavailable).
 * The dictionary is loaded lazily in a background thread at host startup (or
 * synchronously with TRICH_SPELL_SYNC=1 for deterministic tests) and is
 * bounded to 4 MiB / 200k entries. No network, subprocess, or Bred runtime
 * dependency. */
#include "host_internal.h"
#include "host_spell.h"

#include <pthread.h>

#define HOST_SPELL_DICT_MAX_BYTES (4u * 1024u * 1024u)
#define HOST_SPELL_DICT_MAX_WORDS 200000u
#define HOST_SPELL_WORD_ENTRY_CAP 64u
#define HOST_SPELL_QUERY_CP_CAP 256u
#define HOST_SPELL_TOP_CAP 5

typedef struct {
  char *word;
  uint64_t frequency;
} HostSpellEntry;

typedef enum {
  HOST_SPELL_STATE_UNINIT = 0,
  HOST_SPELL_STATE_LOADING = 1,
  HOST_SPELL_STATE_READY = 2,
  HOST_SPELL_STATE_ERROR = 3
} HostSpellState;

static pthread_mutex_t host_spell_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_t host_spell_thread;
static int host_spell_thread_started;
static int host_spell_atexit_registered;
static HostSpellState host_spell_state = HOST_SPELL_STATE_UNINIT;
static char host_spell_error_reason[32];
static char *host_spell_dict_buf;
static size_t host_spell_dict_bytes;
static HostSpellEntry *host_spell_entries;
static size_t host_spell_entry_count;

static int host_spell_is_truthy_env(const char *name) {
  const char *v = getenv(name);

  return v && v[0] && strcmp(v, "0") != 0;
}

const char *host_spell_status_name(int status) {
  switch (status) {
  case HOST_SPELL_OK:
    return "ok";
  case HOST_SPELL_SUGGESTIONS:
    return "suggestions";
  case HOST_SPELL_UNKNOWN:
    return "unknown";
  case HOST_SPELL_LOADING:
    return "loading";
  case HOST_SPELL_UNAVAILABLE:
    return "unavailable";
  default:
    return "unknown";
  }
}

static void host_spell_free_locked(void) {
  free(host_spell_entries);
  host_spell_entries = NULL;
  host_spell_entry_count = 0;
  free(host_spell_dict_buf);
  host_spell_dict_buf = NULL;
  host_spell_dict_bytes = 0;
  host_spell_error_reason[0] = '\0';
}

static int host_spell_app_dir_resolve(char *out, size_t cap) {
  char exe[4096];
  char cur[4096];
  char cand[4096];
  char rp[4096];
  ssize_t n;
  char *slash;
  int depth;

  if (!out || cap < 2)
    return 0;
  out[0] = '\0';
  n = readlink("/proc/self/exe", exe, sizeof(exe) - 1);
  if (n <= 0 || (size_t)n >= sizeof(exe))
    return 0;
  exe[n] = '\0';
  slash = strrchr(exe, '/');
  if (slash)
    *slash = '\0';
  else
    snprintf(exe, sizeof(exe), "%s", ".");
  if (!exe[0])
    snprintf(exe, sizeof(exe), "%s", "/");
  snprintf(cur, sizeof(cur), "%s", exe);
  for (depth = 0; depth < 16; depth++) {
    const char *base = strrchr(cur, '/');
    struct stat st;

    base = base ? base + 1 : cur;
    if (strcmp(base, "host-wayland") == 0) {
      char *s;

      snprintf(cand, sizeof(cand), "%s", cur);
      s = strrchr(cand, '/');
      if (s) {
        if (s == cand)
          snprintf(cand, sizeof(cand), "%s", "/");
        else
          *s = '\0';
        if (stat(cand, &st) == 0 && S_ISDIR(st.st_mode)) {
          if (realpath(cand, rp))
            snprintf(out, cap, "%s", rp);
          else
            snprintf(out, cap, "%s", cand);
          return 1;
        }
      }
    }
    {
      int k = snprintf(cand, sizeof(cand), "%s/package.json", cur);

      if (k > 0 && (size_t)k < sizeof(cand) &&
          stat(cand, &st) == 0 && S_ISREG(st.st_mode)) {
        if (realpath(cur, rp))
          snprintf(out, cap, "%s", rp);
        else
          snprintf(out, cap, "%s", cur);
        return 1;
      }
    }
    if (strcmp(cur, "/") == 0 || !cur[0])
      break;
    slash = strrchr(cur, '/');
    if (!slash)
      break;
    if (slash == cur)
      snprintf(cur, sizeof(cur), "%s", "/");
    else
      *slash = '\0';
  }
  return 0;
}

static void host_spell_ascii_lower(char *s) {
  unsigned char *p = (unsigned char *)s;

  for (; p && *p; p++) {
    if (*p >= 'A' && *p <= 'Z')
      *p = (char)(*p - 'A' + 'a');
  }
}

static int host_spell_parse_uint64(const char *s, uint64_t *out) {
  uint64_t v = 0;

  if (!s || !s[0] || !out)
    return 0;
  for (; *s; s++) {
    if (*s < '0' || *s > '9')
      return 0;
    if (v > (UINT64_MAX / 10u))
      return 0;
    v = v * 10u + (uint64_t)(*s - '0');
  }
  *out = v;
  return 1;
}

static int host_spell_parse_buffer(char *buf, size_t len,
                                   const char **reason_out) {
  HostSpellEntry *entries = NULL;
  size_t count = 0;
  size_t cap = 0;
  char *p = buf;
  char *end = buf + len;

  *reason_out = "invalid";
  while (p < end) {
    char *line = p;
    char *q;
    char *word;
    char *freq_s;
    uint64_t freq = 0;
    size_t wlen;
    size_t len_line;

    while (p < end && *p != '\n')
      p++;
    len_line = (size_t)(p - line);
    if (p < end)
      *p++ = '\0';
    else
      *p = '\0';
    if (len_line > 0 && line[len_line - 1] == '\r')
      line[len_line - 1] = '\0';
    q = line;
    while (*q == ' ' || *q == '\t')
      q++;
    if (!*q || *q == '#')
      continue;
    word = q;
    while (*q && *q != ' ' && *q != '\t')
      q++;
    if (!*q) {
      *reason_out = "invalid";
      goto fail;
    }
    *q++ = '\0';
    while (*q == ' ' || *q == '\t')
      q++;
    if (!*q) {
      *reason_out = "invalid";
      goto fail;
    }
    freq_s = q;
    while (*q && *q != ' ' && *q != '\t')
      q++;
    if (*q) {
      *q++ = '\0';
      while (*q == ' ' || *q == '\t')
        q++;
      if (*q) {
        *reason_out = "invalid";
        goto fail;
      }
    }
    if (!host_spell_parse_uint64(freq_s, &freq)) {
      *reason_out = "invalid";
      goto fail;
    }
    wlen = strlen(word);
    if (wlen == 0 || wlen > HOST_SPELL_WORD_ENTRY_CAP) {
      *reason_out = "invalid";
      goto fail;
    }
    host_spell_ascii_lower(word);
    if (count >= HOST_SPELL_DICT_MAX_WORDS) {
      *reason_out = "too_many_words";
      goto fail;
    }
    if (count == cap) {
      size_t ncap = cap ? cap * 2 : 1024;
      HostSpellEntry *grown;

      if (ncap > HOST_SPELL_DICT_MAX_WORDS)
        ncap = HOST_SPELL_DICT_MAX_WORDS;
      grown = realloc(entries, ncap * sizeof(*entries));
      if (!grown) {
        *reason_out = "oom";
        goto fail;
      }
      entries = grown;
      cap = ncap;
    }
    /* Dictionary files are frequency-descending; keep the first duplicate
     * entry (all bundled entries are unique lowercase words). */
    entries[count].word = word;
    entries[count].frequency = freq;
    count++;
  }
  if (count == 0) {
    *reason_out = "empty";
    goto fail;
  }
  host_spell_entries = entries;
  host_spell_entry_count = count;
  host_spell_dict_buf = buf;
  host_spell_dict_bytes = len;
  return 1;
fail:
  free(entries);
  return 0;
}

static int host_spell_load_file(const char *path, const char **reason_out) {
  struct stat st;
  FILE *f;
  char *buf;
  size_t n;
  int ok;

  *reason_out = "missing";
  if (!path || !path[0]) {
    *reason_out = "path";
    return 0;
  }
  if (stat(path, &st) != 0)
    return 0;
  if (!S_ISREG(st.st_mode)) {
    *reason_out = "not_file";
    return 0;
  }
  if (st.st_size < 0 || (uint64_t)st.st_size > HOST_SPELL_DICT_MAX_BYTES) {
    *reason_out = "too_large";
    return 0;
  }
  f = fopen(path, "rb");
  if (!f) {
    *reason_out = "read_error";
    return 0;
  }
  n = (size_t)st.st_size;
  buf = malloc(n + 1);
  if (!buf) {
    fclose(f);
    *reason_out = "oom";
    return 0;
  }
  if (n > 0 && fread(buf, 1, n, f) != n) {
    fclose(f);
    free(buf);
    *reason_out = "read_error";
    return 0;
  }
  fclose(f);
  buf[n] = '\0';
  ok = host_spell_parse_buffer(buf, n, reason_out);
  if (!ok)
    free(buf);
  return ok;
}

static int host_spell_load_resolved(const char **reason_out) {
  const char *env = getenv("TRICH_SPELL_DICTIONARY");
  char app[4096];
  char cand[4200];
  const char *reasons[4] = { NULL, NULL, NULL, NULL };
  int n = 0;

  if (env && env[0]) {
    const char *r = "missing";

    if (host_spell_load_file(env, &r)) {
      *reason_out = "";
      return 1;
    }
    *reason_out = r;
    return 0;
  }
  if (host_spell_app_dir_resolve(app, sizeof(app))) {
    snprintf(cand, sizeof(cand),
             "%s/data/spell/frequency_dictionary_en_82_765.txt", app);
    reasons[n++] = "missing";
    if (host_spell_load_file(cand, &reasons[n - 1])) {
      *reason_out = "";
      return 1;
    }
    snprintf(cand, sizeof(cand),
             "%s/host-wayland/assets/spell/frequency_dictionary_en_82_765.txt",
             app);
    reasons[n++] = "missing";
    if (host_spell_load_file(cand, &reasons[n - 1])) {
      *reason_out = "";
      return 1;
    }
  }
  {
    const char *r = "missing";

    if (host_spell_load_file(
            "data/spell/frequency_dictionary_en_82_765.txt", &r)) {
      *reason_out = "";
      return 1;
    }
    reasons[n++] = r;
    r = "missing";
    if (host_spell_load_file(
            "host-wayland/assets/spell/frequency_dictionary_en_82_765.txt",
            &r)) {
      *reason_out = "";
      return 1;
    }
    reasons[n++] = r;
  }
  *reason_out = "missing";
  for (n = 0; n < 4; n++) {
    if (reasons[n] && strcmp(reasons[n], "missing") != 0) {
      *reason_out = reasons[n];
      break;
    }
  }
  return 0;
}

static void *host_spell_loader(void *arg) {
  const char *reason = "missing";
  HostSpellState next;
  char log_reason[32];
  size_t words = 0;
  size_t bytes = 0;

  (void)arg;
  if (host_spell_load_resolved(&reason)) {
    next = HOST_SPELL_STATE_READY;
    reason = "";
  }
  else {
    next = HOST_SPELL_STATE_ERROR;
    if (!reason || !reason[0])
      reason = "missing";
  }
  pthread_mutex_lock(&host_spell_mu);
  host_spell_state = next;
  snprintf(host_spell_error_reason, sizeof(host_spell_error_reason), "%s",
           reason);
  snprintf(log_reason, sizeof(log_reason), "%s",
           reason[0] ? reason : "ok");
  if (next == HOST_SPELL_STATE_READY) {
    words = host_spell_entry_count;
    bytes = host_spell_dict_bytes;
  }
  pthread_mutex_unlock(&host_spell_mu);
  if (next == HOST_SPELL_STATE_READY)
    printf("info spell_loader state=ready words=%zu bytes=%zu\n", words,
           bytes);
  else
    printf("info spell_loader state=error reason=%s\n", log_reason);
  fflush(stdout);
  return NULL;
}

void host_spell_shutdown(void) {
  int join = 0;
  pthread_t t;

  pthread_mutex_lock(&host_spell_mu);
  if (host_spell_thread_started) {
    t = host_spell_thread;
    join = 1;
    host_spell_thread_started = 0;
  }
  pthread_mutex_unlock(&host_spell_mu);
  if (join)
    pthread_join(t, NULL);
  pthread_mutex_lock(&host_spell_mu);
  host_spell_free_locked();
  host_spell_state = HOST_SPELL_STATE_UNINIT;
  pthread_mutex_unlock(&host_spell_mu);
}

void host_spell_reset_for_tests(void) {
  host_spell_shutdown();
}

static void host_spell_atexit(void) {
  host_spell_shutdown();
}

void host_spell_init(void) {
  pthread_mutex_lock(&host_spell_mu);
  if (host_spell_state != HOST_SPELL_STATE_UNINIT) {
    pthread_mutex_unlock(&host_spell_mu);
    return;
  }
  if (!host_spell_atexit_registered) {
    host_spell_atexit_registered = 1;
    atexit(host_spell_atexit);
  }
  if (host_spell_is_truthy_env("TRICH_SPELL_LOADING")) {
    host_spell_state = HOST_SPELL_STATE_LOADING;
    pthread_mutex_unlock(&host_spell_mu);
    printf("info spell_loader state=loading reason=forced_test\n");
    fflush(stdout);
    return;
  }
  if (host_spell_is_truthy_env("TRICH_SPELL_SYNC")) {
    pthread_mutex_unlock(&host_spell_mu);
    host_spell_loader(NULL);
    return;
  }
  host_spell_state = HOST_SPELL_STATE_LOADING;
  if (pthread_create(&host_spell_thread, NULL, host_spell_loader, NULL) == 0) {
    host_spell_thread_started = 1;
    pthread_mutex_unlock(&host_spell_mu);
    return;
  }
  host_spell_state = HOST_SPELL_STATE_ERROR;
  snprintf(host_spell_error_reason, sizeof(host_spell_error_reason), "%s",
           "thread");
  pthread_mutex_unlock(&host_spell_mu);
  printf("info spell_loader state=error reason=thread\n");
  fflush(stdout);
}

static int host_spell_decode_cp(const char *s, size_t len, size_t pos,
                                uint32_t *cp_out) {
  uint32_t cp = 0;
  int valid = 0;
  size_t step;

  if (pos >= len) {
    *cp_out = 0;
    return 0;
  }
  step = host_utf8_decode(s, len, pos, &cp, &valid);
  if (step < 1)
    step = 1;
  *cp_out = valid ? cp : (unsigned char)s[pos];
  return (int)step;
}

int host_spell_word_at_point(const char *line, size_t line_len, int col_cp,
                             char *out, size_t out_cap) {
  size_t *offsets = NULL;
  size_t cap = 0;
  size_t ncp = 0;
  size_t p = 0;
  int pos;
  int start;
  int end;
  size_t byte_start;
  size_t byte_end;
  size_t out_len;

  if (out && out_cap > 0)
    out[0] = '\0';
  if (!line || line_len == 0 || !out || out_cap == 0)
    return 0;
  /* Long lines are bounded; spell checking is an explicit user action and
   * only the highlighted token is ever needed. */
  if (line_len > 65536u)
    line_len = 65536u;
  cap = line_len + 2;
  offsets = malloc(cap * sizeof(*offsets));
  if (!offsets)
    return 0;
  while (p < line_len) {
    uint32_t cp = 0;
    int step;

    if (ncp + 1 >= cap)
      break;
    offsets[ncp++] = p;
    step = host_spell_decode_cp(line, line_len, p, &cp);
    p += (size_t)(step < 1 ? 1 : step);
  }
  offsets[ncp] = p;
  if (ncp == 0) {
    free(offsets);
    return 0;
  }
  pos = col_cp < 0 ? 0 : col_cp;
  /* Bred: an empty line or the character exactly at col == ' ' -> no word;
   * positions at/past EOL behave like undefined string lookup and walk back
   * from the last character into the last token. */
  if ((size_t)pos < ncp && line[offsets[pos]] == ' ') {
    free(offsets);
    return 0;
  }
  if ((size_t)pos >= ncp)
    pos = (int)ncp - 1;
  while (pos > 0) {
    if (line[offsets[pos]] == ' ') {
      pos++;
      break;
    }
    pos--;
  }
  start = pos;
  end = start;
  while ((size_t)end < ncp && line[offsets[end]] != ' ')
    end++;
  if (end == start) {
    free(offsets);
    return 0;
  }
  byte_start = offsets[start];
  byte_end = offsets[end];
  out_len = byte_end - byte_start;
  if (out_len > HOST_SPELL_WORD_CAP - 1)
    out_len = HOST_SPELL_WORD_CAP - 1;
  if (out_len == 0) {
    free(offsets);
    return 0;
  }
  memcpy(out, line + byte_start, out_len);
  out[out_len] = '\0';
  free(offsets);
  return 1;
}

static int host_spell_word_cps(const char *word, size_t len, uint32_t *out,
                               int cap) {
  int n = 0;
  size_t p = 0;

  while (p < len && n < cap) {
    uint32_t cp = 0;
    int step = host_spell_decode_cp(word, len, p, &cp);

    out[n++] = cp;
    p += (size_t)(step < 1 ? 1 : step);
  }
  return n;
}

static int host_spell_ascii_cps(const char *word, uint32_t *out, int cap) {
  int n = 0;

  for (; word && word[n] && n < cap; n++)
    out[n] = (unsigned char)word[n];
  return n;
}

/* Optimal-string-alignment Damerau-Levenshtein bounded search. Dictionary
 * words are ASCII lowercase; query codepoints are compared directly. */
static int host_spell_distance(const uint32_t *a, int alen, const uint32_t *b,
                               int blen, int max_dist) {
  int prev2[HOST_SPELL_QUERY_CP_CAP + 1];
  int prev[HOST_SPELL_QUERY_CP_CAP + 1];
  int cur[HOST_SPELL_QUERY_CP_CAP + 1];
  int i;
  int j;
  int cap;

  if (alen < 0 || blen < 0 || alen > (int)HOST_SPELL_QUERY_CP_CAP ||
      blen > (int)HOST_SPELL_QUERY_CP_CAP)
    return max_dist + 1;
  if (alen > blen + max_dist || blen > alen + max_dist)
    return max_dist + 1;
  if (alen == 0)
    return blen;
  if (blen == 0)
    return alen;
  cap = max_dist + 1;
  for (j = 0; j <= blen; j++)
    prev[j] = j < cap ? j : cap;
  for (j = 0; j <= blen; j++)
    prev2[j] = cap;
  for (i = 1; i <= alen; i++) {
    int row_min = cap;

    cur[0] = i < cap ? i : cap;
    for (j = 1; j <= blen; j++) {
      int cost = a[i - 1] == b[j - 1] ? 0 : 1;
      int best = prev[j] + 1;
      int ins = cur[j - 1] + 1;
      int sub = prev[j - 1] + cost;

      if (ins < best)
        best = ins;
      if (sub < best)
        best = sub;
      if (i >= 2 && j >= 2 && a[i - 1] == b[j - 2] &&
          a[i - 2] == b[j - 1]) {
        int trans = prev2[j - 2] + 1;

        if (trans < best)
          best = trans;
      }
      if (best > cap)
        best = cap;
      cur[j] = best;
      if (best < row_min)
        row_min = best;
    }
    if (row_min >= cap)
      return cap;
    memcpy(prev2, prev, ((size_t)blen + 1) * sizeof(int));
    memcpy(prev, cur, ((size_t)blen + 1) * sizeof(int));
  }
  return prev[blen] <= max_dist ? prev[blen] : cap;
}

static int host_spell_entry_better(uint64_t f1, const char *w1, uint64_t f2,
                                   const char *w2) {
  if (f1 != f2)
    return f1 > f2;
  return strcmp(w1, w2) < 0;
}

static void host_spell_format_suggestions(const HostSpellEntry *top,
                                          int top_n, int total,
                                          char *out, size_t cap) {
  size_t used = 0;
  int i;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (total <= 0 || top_n <= 0) {
    snprintf(out, cap, "%s", "??");
    return;
  }
  snprintf(out, cap, "%s", top[0].word);
  used = strlen(out);
  if (total > 1) {
    if (used + 7 < cap) {
      snprintf(out + used, cap - used, "%s", " (OR ");
      used = strlen(out);
    }
    for (i = 1; i < 5 && i < total && i < top_n; i++) {
      if (used + 2 + strlen(top[i].word) < cap) {
        out[used++] = ' ';
        snprintf(out + used, cap - used, "%s", top[i].word);
        used = strlen(out);
      }
    }
    if (total > 5) {
      if (used + 5 < cap)
        snprintf(out + used, cap - used, "%s", "...)");
    }
    else {
      if (used + 2 < cap)
        snprintf(out + used, cap - used, "%s", ")");
    }
  }
}

static void host_spell_result_message(HostSpellResult *out) {
  if (!out)
    return;
  switch (out->status) {
  case HOST_SPELL_OK:
    snprintf(out->message, sizeof(out->message), "%s", "OK");
    break;
  case HOST_SPELL_LOADING:
    snprintf(out->message, sizeof(out->message), "%s",
             "Spell checker still loading");
    break;
  case HOST_SPELL_UNAVAILABLE:
    snprintf(out->message, sizeof(out->message), "%s",
             "Spell checker unavailable");
    break;
  default:
    snprintf(out->message, sizeof(out->message), "%s", "??");
    break;
  }
}

void host_spell_check(const char *word, HostSpellResult *out) {
  HostSpellState state;
  char reason[32];
  char term[HOST_SPELL_WORD_CAP * 4];
  uint32_t qcps[HOST_SPELL_QUERY_CP_CAP];
  int qlen;
  size_t wlen;
  HostSpellEntry top[HOST_SPELL_TOP_CAP];
  int top_n = 0;
  int total = 0;
  size_t i;
  int known = 0;

  if (!out)
    return;
  memset(out, 0, sizeof(*out));
  out->status = HOST_SPELL_UNKNOWN;
  out->reason = "";
  if (!word)
    word = "";
  wlen = strlen(word);
  out->word_len = wlen > INT_MAX ? INT_MAX : (int)wlen;

  pthread_mutex_lock(&host_spell_mu);
  state = host_spell_state;
  snprintf(reason, sizeof(reason), "%s", host_spell_error_reason);
  pthread_mutex_unlock(&host_spell_mu);
  if (state == HOST_SPELL_STATE_UNINIT) {
    host_spell_init();
    pthread_mutex_lock(&host_spell_mu);
    state = host_spell_state;
    snprintf(reason, sizeof(reason), "%s", host_spell_error_reason);
    pthread_mutex_unlock(&host_spell_mu);
  }
  if (state == HOST_SPELL_STATE_LOADING ||
      host_spell_is_truthy_env("TRICH_SPELL_LOADING")) {
    out->status = HOST_SPELL_LOADING;
    host_spell_result_message(out);
    return;
  }
  if (state != HOST_SPELL_STATE_READY) {
    out->status = HOST_SPELL_UNAVAILABLE;
    snprintf(out->reason_buf, sizeof(out->reason_buf), "%s",
             reason[0] ? reason : "unavailable");
    out->reason = out->reason_buf;
    host_spell_result_message(out);
    return;
  }
  if (wlen == 0 || wlen >= HOST_SPELL_WORD_CAP) {
    out->status = HOST_SPELL_UNKNOWN;
    snprintf(out->message, sizeof(out->message), "%s", "??");
    return;
  }
  snprintf(term, sizeof(term), "%s", word);
  host_spell_ascii_lower(term);
  qlen = host_spell_word_cps(term, strlen(term), qcps,
                             HOST_SPELL_QUERY_CP_CAP);
  if (qlen == 0 || qlen >= (int)HOST_SPELL_QUERY_CP_CAP) {
    out->status = HOST_SPELL_UNKNOWN;
    snprintf(out->message, sizeof(out->message), "%s", "??");
    return;
  }
  for (i = 0; i < host_spell_entry_count; i++) {
    if (strcmp(host_spell_entries[i].word, term) == 0) {
      known = 1;
      break;
    }
  }
  if (known) {
    out->status = HOST_SPELL_OK;
    out->known = 1;
    host_spell_result_message(out);
    return;
  }
  for (i = 0; i < host_spell_entry_count; i++) {
    const HostSpellEntry *e = &host_spell_entries[i];
    uint32_t dcps[HOST_SPELL_QUERY_CP_CAP];
    int dlen = host_spell_ascii_cps(e->word, dcps,
                                    HOST_SPELL_QUERY_CP_CAP);
    int dist;

    if (dlen > qlen + 2 || qlen > dlen + 2)
      continue;
    dist = host_spell_distance(dcps, dlen, qcps, qlen, 2);
    if (dist > 2)
      continue;
    total++;
    if (top_n < HOST_SPELL_TOP_CAP) {
      int k = top_n++;

      while (k > 0 &&
             host_spell_entry_better(e->frequency, e->word,
                                     top[k - 1].frequency,
                                     top[k - 1].word)) {
        top[k] = top[k - 1];
        k--;
      }
      top[k].word = e->word;
      top[k].frequency = e->frequency;
    }
    else if (host_spell_entry_better(e->frequency, e->word,
                                     top[HOST_SPELL_TOP_CAP - 1].frequency,
                                     top[HOST_SPELL_TOP_CAP - 1].word)) {
      int k = HOST_SPELL_TOP_CAP - 1;

      while (k > 0 &&
             host_spell_entry_better(e->frequency, e->word,
                                     top[k - 1].frequency,
                                     top[k - 1].word)) {
        top[k] = top[k - 1];
        k--;
      }
      top[k].word = e->word;
      top[k].frequency = e->frequency;
    }
  }
  out->total_suggestions = total;
  out->alternatives = total > 1 ? (total - 1 < 4 ? total - 1 : 4) : 0;
  out->truncated = total > 5 ? 1 : 0;
  if (total <= 0) {
    out->status = HOST_SPELL_UNKNOWN;
    snprintf(out->message, sizeof(out->message), "%s", "??");
  }
  else {
    out->status = HOST_SPELL_SUGGESTIONS;
    host_spell_format_suggestions(top, top_n, total, out->message,
                                  sizeof(out->message));
  }
}
