/*
 * M7-T18 syntax acceptance gate and benchmark helper.
 *
 * Uses only the production public headers host_bridge.h + engine/trich_syntax.h
 * and links build/libtrich_syntax.a. Verified by acceptance_check.sh.
 *
 *   acceptance_test                 functional acceptance matrix + benchmarks
 *   acceptance_test --dump-matrix   canonical deterministic span dump (SHA repeats)
 *   acceptance_test --palette       print C palette table for JSON parity check
 */
#define _POSIX_C_SOURCE 200809L

#include "host_bridge.h"
#include "palette/palette_data.h"
#include "trich_syntax.h"

#include <errno.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <time.h>

/* Acceptance budgets derived from the measured shared-container baseline in
 * README.md (2026-12-20).  The bounds are deliberately well above the
 * measured window costs but far below a synchronous full-file parse. */
#define WINDOW_SUBMIT_MAX_MS 50.0
#define WINDOW_TOTAL_MAX_MS 500.0
#define WINDOW_PEAK_RSS_MAX_KB 32768
#define FULL_DOC_REJECT_MAX_MS 250.0
#define TIMEOUT_WAIT_MAX_MS 2000.0
#define CANCEL_WAIT_MAX_MS 1000.0
#define DESTROY_WORST_MAX_MS 1000.0
#define LIFECYCLE_RSS_DELTA_MAX_KB 8192
#define PALETTE_CONTRAST_MIN 3.5
#define PALETTE_MIN_DISTANCE 20.0

static int g_failures = 0;
static int g_dump = 0;

#define CHECK(cond, ...) \
  do { \
    if (!(cond)) { \
      g_failures++; \
      fprintf(stderr, "FAIL %s:%d: ", __FILE__, __LINE__); \
      fprintf(stderr, __VA_ARGS__); \
      fputc('\n', stderr); \
    } \
  } while (0)

static double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

/* CPU-time budgets distinguish real work (e.g. an accidental full parse on the
 * caller thread) from scheduler preemption on a loaded shared host. */
static double thread_cpu_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_THREAD_CPUTIME_ID, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

static void sleep_ms(long ms) {
  struct timespec ts;

  ts.tv_sec = ms / 1000;
  ts.tv_nsec = (ms % 1000) * 1000000L;
  nanosleep(&ts, NULL);
}

static long proc_status_long(const char *key) {
  FILE *f = fopen("/proc/self/status", "r");
  char line[ 256 ];
  size_t klen = strlen(key);
  long val = -1;

  if (!f) return -1;
  while (fgets(line, sizeof(line), f)) {
    if (strncmp(line, key, klen) == 0) {
      if (sscanf(line + klen, "%ld", &val) != 1) val = -1;
      break;
    }
  }
  fclose(f);
  return val;
}

static long current_rss_kb(void) {
  return proc_status_long("VmRSS:");
}

static long peak_rss_kb(void) {
  long v = proc_status_long("VmHWM:");
  struct rusage ru;

  if (v >= 0) return v;
  if (getrusage(RUSAGE_SELF, &ru) == 0) return ru.ru_maxrss;
  return -1;
}

static long thread_count(void) {
  return proc_status_long("Threads:");
}

/* /proc/self/status can briefly expose an exiting joined thread.  Wait until
 * teardown is observable as the single main thread, and poll after checks so
 * leak assertions do not race task reap under host load. */
static long settled_thread_count(void) {
  double t0 = now_ms();

  for (;;) {
    long n = thread_count();

    if (n == 1) return n;
    if (now_ms() - t0 >= 5000.0) return n;
    sleep_ms(2);
  }
}

static int wait_thread_count(long expected, double timeout_ms) {
  double t0 = now_ms();

  for (;;) {
    if (thread_count() == expected) return 1;
    if (now_ms() - t0 >= timeout_ms) return 0;
    sleep_ms(2);
  }
}

/* 1 MiB of Go parses slowly enough that running/coalesce/cancel windows stay
 * deterministic even when the caller thread is preempted under host load. */
#define SLOW_DOC_BYTES (1u * 1024u * 1024u)
#define SLOW_WINDOW_MAX_BYTES (2u * 1024u * 1024u)

static trich_host_bridge *new_bridge_no_timeout(void) {
  trich_host_config cfg;

  trich_host_config_init(&cfg);
  cfg.timeout_ms = 0.0;
  return trich_host_new(&cfg);
}

static int wait_bridge_running(trich_host_bridge *b, double timeout_ms) {
  double t0 = now_ms();

  for (;;) {
    trich_host_status st;

    trich_host_get_status(b, &st);
    if (st.running) return 1;
    if (st.has_result) return 0;
    if (now_ms() - t0 >= timeout_ms) return 0;
    sleep_ms(1);
  }
}

static unsigned char *read_file(const char *path, size_t *len_out) {
  FILE *f = fopen(path, "rb");
  unsigned char *data;
  long sz;

  if (!f) return NULL;
  if (fseek(f, 0, SEEK_END) != 0) {
    fclose(f);
    return NULL;
  }
  sz = ftell(f);
  if (sz < 0) {
    fclose(f);
    return NULL;
  }
  rewind(f);
  data = malloc((size_t)sz + 1);
  if (!data) {
    fclose(f);
    return NULL;
  }
  if (sz > 0 && fread(data, 1, (size_t)sz, f) != (size_t)sz) {
    free(data);
    fclose(f);
    return NULL;
  }
  data[ sz ] = 0;
  fclose(f);
  *len_out = (size_t)sz;
  return data;
}

static unsigned char *load_fixture(const char *name, size_t *len_out) {
  char path[ 512 ];
  unsigned char *data;

  snprintf(path, sizeof(path), "fixtures/%s", name);
  data = read_file(path, len_out);
  if (!data) {
    fprintf(stderr, "acceptance_test: cannot read %s: %s\n", path,
            strerror(errno));
  }
  return data;
}

/* ---- Line splitting / joining ----------------------------------------- */

static void split_lines(const unsigned char *data, size_t len,
                        trich_host_line **out, uint32_t *count_out) {
  uint32_t count = 0;
  size_t pos = 0;
  trich_host_line *lines = NULL;

  *out = NULL;
  *count_out = 0;
  if (len == 0) {
    *out = calloc(1, sizeof(trich_host_line));
    return;
  }
  while (pos < len) {
    const unsigned char *p = memchr(data + pos, '\n', len - pos);

    if (!p) break;
    count++;
    pos = (size_t)(p - data) + 1;
  }
  count += (len > 0 && data[ len - 1 ] != '\n') ? 1u : 0u;
  if (count == 0) count = 1;
  lines = calloc(count, sizeof(trich_host_line));
  if (!lines) return;
  pos = 0;
  {
    uint32_t i = 0;

    while (i < count) {
      const unsigned char *p = memchr(data + pos, '\n', len - pos);
      size_t end = p ? (size_t)(p - data) : len;

      lines[ i ].data = (const char *)(data + pos);
      lines[ i ].len = end - pos;
      i++;
      if (!p) break;
      pos = end + 1;
    }
    *out = lines;
    *count_out = i;
  }
}

static uint32_t text_line_count(const unsigned char *data, size_t len) {
  uint32_t lines = 0;
  size_t pos = 0;

  if (len == 0) return 0;
  while (pos < len) {
    const unsigned char *p = memchr(data + pos, '\n', len - pos);

    if (!p) break;
    lines++;
    pos = (size_t)(p - data) + 1;
  }
  return lines + 1;
}

static unsigned char *join_lines(const trich_host_line *lines, uint32_t count,
                                 size_t *len_out) {
  size_t total = 0;
  uint32_t i;
  unsigned char *buf;
  size_t off = 0;

  for (i = 0; i < count; i++) total += lines[ i ].len + (i + 1 < count ? 1 : 0);
  buf = malloc(total + 1);
  if (!buf) return NULL;
  for (i = 0; i < count; i++) {
    if (lines[ i ].len > 0) {
      memcpy(buf + off, lines[ i ].data, lines[ i ].len);
      off += lines[ i ].len;
    }
    if (i + 1 < count) buf[ off++ ] = '\n';
  }
  buf[ off ] = 0;
  *len_out = total;
  return buf;
}

/* ---- Span validation/comparison --------------------------------------- */

static uint64_t spans_hash(const trich_host_result *res) {
  uint64_t h = 1469598103934665603ULL;
  size_t i;
  int j;

#define HASH_U64(v) do { \
    uint64_t x = (uint64_t)(v); \
    for (j = 0; j < 8; j++) { \
      h ^= (x >> (j * 8)) & 0xFFu; \
      h *= 1099511628211ULL; \
    } \
  } while (0)

  HASH_U64(res->span_count);
  HASH_U64(res->global_start_line);
  HASH_U64(res->global_end_line);
  for (i = 0; i < res->span_count; i++) {
    HASH_U64(res->spans[ i ].line);
    HASH_U64(res->spans[ i ].snippet_line);
    HASH_U64(res->spans[ i ].start_byte);
    HASH_U64(res->spans[ i ].end_byte);
    HASH_U64(res->spans[ i ].cls);
  }
#undef HASH_U64
  return h;
}

static int validate_dense(const trich_host_line *lines, uint32_t count,
                          uint32_t global_start,
                          const trich_host_result *res) {
  size_t si = 0;
  uint32_t i;

  if (res->poll_status != TRICH_HOST_POLL_READY) {
    fprintf(stderr, "dense: not READY status=%s reason=%s\n",
            trich_host_poll_status_name(res->poll_status), res->reason);
    return 0;
  }
  for (i = 0; i < count; i++) {
    uint32_t cur = 0;
    int have_prev = 0;
    uint8_t prev_cls = 0;
    uint32_t expected_line = global_start + i;

    while (si < res->span_count && res->spans[ si ].line == expected_line) {
      const trich_host_span *s = &res->spans[ si ];

      if (s->snippet_line != i + 1u) {
        fprintf(stderr, "dense: snippet_line %u expected %u\n",
                s->snippet_line, i + 1u);
        return 0;
      }
      if (s->cls >= TRICH_SYNTAX_CLASS_COUNT) {
        fprintf(stderr, "dense: bad class %u\n", s->cls);
        return 0;
      }
      if (s->start_byte != cur || s->end_byte <= s->start_byte ||
          (size_t)s->end_byte > lines[ i ].len) {
        fprintf(stderr, "dense: line %u gap/overlap [%u,%u) cur=%u len=%zu\n",
                expected_line, s->start_byte, s->end_byte, cur,
                lines[ i ].len);
        return 0;
      }
      if (have_prev && s->cls == prev_cls) {
        fprintf(stderr, "dense: line %u adjacent same class %u\n",
                expected_line, s->cls);
        return 0;
      }
      cur = s->end_byte;
      prev_cls = s->cls;
      have_prev = 1;
      si++;
    }
    if (cur != lines[ i ].len) {
      fprintf(stderr, "dense: line %u ends at %u expected %zu\n",
              expected_line, cur, lines[ i ].len);
      return 0;
    }
  }
  if (si != res->span_count) {
    fprintf(stderr, "dense: extra span line %u\n", res->spans[ si ].line);
    return 0;
  }
  return 1;
}

static int compare_direct_engine(const trich_host_line *lines, uint32_t count,
                                 uint32_t global_start, trich_syntax_lang lang,
                                 const trich_host_result *res,
                                 const char *label) {
  size_t slen = 0;
  unsigned char *snippet = join_lines(lines, count, &slen);
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_status st;
  uint32_t *starts;
  size_t si;
  uint32_t i;
  size_t off = 0;
  int ok = 1;

  if (!snippet) return 0;
  starts = calloc(count ? count : 1, sizeof(uint32_t));
  if (!starts) {
    free(snippet);
    return 0;
  }
  for (i = 0; i < count; i++) {
    starts[ i ] = (uint32_t)off;
    off += lines[ i ].len + (i + 1 < count ? 1 : 0);
  }
  trich_syntax_config_init(&cfg);
  e = trich_syntax_engine_new(&cfg);
  st = trich_syntax_set_text(e, snippet, slen, lang);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "%s direct set_text %s", label,
        trich_syntax_status_name(st));
  trich_syntax_spans_init(&spans);
  trich_syntax_query_range(e, 0, (uint32_t)slen, 0, &spans);
  CHECK(spans.status == TRICH_SYNTAX_STATUS_OK &&
        spans.state == TRICH_SYNTAX_STATE_OK, "%s direct query %s/%s", label,
        trich_syntax_status_name(spans.status),
        trich_syntax_state_name(spans.state));
  CHECK(spans.count == res->span_count, "%s span count %zu expected %zu", label,
        res->span_count, spans.count);
  if (spans.status == TRICH_SYNTAX_STATUS_OK &&
      spans.state == TRICH_SYNTAX_STATE_OK &&
      spans.count == res->span_count) {
    for (si = 0; si < spans.count && ok; si++) {
      const trich_syntax_span *es = &spans.items[ si ];
      const trich_host_span *hs = &res->spans[ si ];
      uint32_t idx = es->line - 1u;
      uint32_t ls = starts[ idx ];
      uint32_t exp_line = global_start + idx;

      if (hs->line != exp_line || hs->snippet_line != es->line ||
          hs->start_byte != es->start_byte - ls ||
          hs->end_byte != es->end_byte - ls || hs->cls != es->cls) {
        fprintf(stderr, "%s mismatch span %zu: got (%u,%u,%u,%u,%u) "
                "expected (%u,%u,%u,%u,%u)\n",
                label, si, hs->line, hs->snippet_line, hs->start_byte,
                hs->end_byte, hs->cls, exp_line, es->line,
                es->start_byte - ls, es->end_byte - ls, es->cls);
        ok = 0;
      }
    }
  } else {
    ok = 0;
  }
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);
  free(starts);
  free(snippet);
  return ok;
}

static int wait_poll(trich_host_bridge *b, const char *doc_key, uint64_t rev,
                     uint32_t start, uint32_t end, trich_host_result *out) {
  int w = trich_host_wait(b, 30000);

  if (w != 0) {
    fprintf(stderr, "wait_poll: wait rc=%d doc=%s rev=%llu\n", w, doc_key,
            (unsigned long long)rev);
    return -1;
  }
  return (int)trich_host_poll(b, doc_key, rev, start, end, out);
}

/* ---- Fixture builders ------------------------------------------------- */

static char *make_go_text(size_t target_bytes, size_t *len_out) {
  size_t cap = target_bytes + 1024;
  char *buf = malloc(cap);
  size_t len = 0;
  size_t i = 0;

  if (!buf) return NULL;
  len = (size_t)snprintf(buf, cap, "package main\n\n");
  while (len < target_bytes) {
    char unit[ 512 ];
    size_t ulen = (size_t)snprintf(unit, sizeof(unit),
        "// block %zu\n"
        "func f%zu(a int, b string) int {\n"
        "\tx%zu := a + %zu\n"
        "\tif x%zu > 0 {\n"
        "\t\tprintln(b, x%zu, \"text %zu\")\n"
        "\t}\n"
        "\treturn x%zu\n"
        "}\n\n",
        i, i, i, i, i, i, i, i);
    if (len + ulen >= cap) break;
    memcpy(buf + len, unit, ulen);
    len += ulen;
    i++;
  }
  buf[ len ] = 0;
  *len_out = len;
  return buf;
}

static void fill_random(unsigned char *buf, size_t len, uint32_t seed) {
  uint32_t x = seed ? seed : 1;
  size_t i;

  for (i = 0; i < len; i++) {
    x ^= x << 13;
    x ^= x >> 17;
    x ^= x << 5;
    buf[ i ] = (unsigned char)(x & 0xFFu);
  }
}

static uint32_t window_lines_from_text(const unsigned char *data, size_t len,
                                       uint32_t target_line,
                                       uint32_t max_lines,
                                       trich_host_line *out,
                                       uint32_t *out_lines) {
  uint32_t line = 0;
  size_t pos = 0;
  uint32_t n = 0;

  while (pos < len && n < max_lines) {
    const unsigned char *p = memchr(data + pos, '\n', len - pos);
    size_t end = p ? (size_t)(p - data) : len;

    if (line >= target_line) {
      out[ n ].data = (const char *)(data + pos);
      out[ n ].len = end - pos;
      n++;
    }
    line++;
    if (!p) break;
    pos = end + 1;
  }
  *out_lines = n;
  return target_line;
}

/* ---- Deterministic acceptance matrix ---------------------------------- */

typedef struct {
  char name[64];
  char lang[8];
  unsigned char *data;
  size_t len;
  int expect_root_error; /* -1 = do not assert */
} MatrixCase;

typedef struct {
  MatrixCase *items;
  size_t count;
  size_t cap;
} Matrix;

static void matrix_add(Matrix *m, const char *name, const char *lang,
                       const unsigned char *data, size_t len,
                       int expect_root_error) {
  MatrixCase *c;

  if (m->count == m->cap) {
    size_t ncap = m->cap ? m->cap * 2 : 32;
    MatrixCase *p = realloc(m->items, ncap * sizeof(*p));

    CHECK(p != NULL, "matrix realloc");
    if (!p) return;
    m->items = p;
    m->cap = ncap;
  }
  c = &m->items[ m->count++ ];
  memset(c, 0, sizeof(*c));
  snprintf(c->name, sizeof(c->name), "%s", name);
  snprintf(c->lang, sizeof(c->lang), "%s", lang);
  c->len = len;
  c->data = malloc(len + 1);
  CHECK(c->data != NULL, "matrix data alloc %s", name);
  if (c->data) {
    if (len > 0) memcpy(c->data, data, len);
    c->data[ len ] = 0;
  }
  c->expect_root_error = expect_root_error;
}

static void matrix_add_fixture(Matrix *m, const char *name, const char *lang,
                               const char *fixture, int expect_root_error) {
  size_t len = 0;
  unsigned char *data = load_fixture(fixture, &len);

  if (!data) return;
  matrix_add(m, name, lang, data, len, expect_root_error);
  free(data);
}

static void matrix_free(Matrix *m) {
  size_t i;

  for (i = 0; i < m->count; i++) free(m->items[ i ].data);
  free(m->items);
  memset(m, 0, sizeof(*m));
}

static void matrix_add_longline(Matrix *m, const char *name, const char *lang,
                                const char *prefix, const char *suffix) {
  size_t plen = strlen(prefix);
  size_t slen = strlen(suffix);
  size_t len = plen + 20000 + slen;
  unsigned char *buf = malloc(len);

  if (!buf) {
    CHECK(0, "longline alloc");
    return;
  }
  memcpy(buf, prefix, plen);
  memset(buf + plen, 'a', 20000);
  memcpy(buf + plen + 20000, suffix, slen);
  matrix_add(m, name, lang, buf, len, 0);
  free(buf);
}

static void build_matrix(Matrix *m) {
  static const unsigned char invalid_go[] =
      "package main\n\n// \xff\xfe\x80 invalid \xc3\x28\n"
      "var s = \"ok \xff\"\nfunc f() {}\n";
  static const unsigned char invalid_json[] =
      "{\n  \"k\": \"\xff\xfe\x80 invalid \\xc3\x28\"\n}\n";
  static const unsigned char invalid_c[] =
      "/* \xff\xfe\x80 invalid \xc3\x28 */\nint main(void) { return 0; }\n";
  static const unsigned char invalid_js[] =
      "// \xff\xfe\x80 invalid \xc3\x28\nconst s = \"ok \xff\";\nfunction f() {}\n";
  static const unsigned char invalid_py[] =
      "# \xff\xfe\x80 invalid \xc3\x28\nvalue = \"ok \xff\"\n";
  static const unsigned char invalid_css[] =
      "/* \xff\xfe\x80 invalid \xc3\x28 */\n.panel { color: #268bd2; }\n";
  static const char broken_json[] = "{\"a\": [1, 2}\n";
  static const char unterminated_json[] = "{\"a\": \"unterminated\n";
  static const char broken_c[] = "int main(void) { return 0;\n";
  static const char unterminated_c_string[] =
      "const char *s = \"unterminated\n;";
  static const char unterminated_c_comment[] = "int x; /* unterminated\n";
  static const char crlf_go[] =
      "package main\r\n\r\nfunc f() {\r\n\treturn\r\n}\r\n";
  static const char crlf_json[] =
      "{\r\n  \"a\": 1,\r\n  \"b\": [true, null]\r\n}\r\n";
  static const char crlf_c[] =
      "int main(void) {\r\n\treturn 0;\r\n}\r\n";
  static const char crlf_js[] =
      "const f = (x) => {\r\n  return x + 1;\r\n};\r\n";
  static const char crlf_py[] =
      "def f(x):\r\n    return x + 1\r\n";
  static const char crlf_css[] =
      "body {\r\n  color: #268bd2;\r\n}\r\n";
  unsigned char random_bytes[ 4096 ];

  memset(m, 0, sizeof(*m));
  fill_random(random_bytes, sizeof(random_bytes), 20261220u);

  /* Go */
  matrix_add_fixture(m, "go_valid", "go", "small.go", 0);
  matrix_add_fixture(m, "go_m7t25", "go", "m7t25_go.go", 0);
  matrix_add_fixture(m, "go_multiline", "go", "multiline.go", 0);
  matrix_add_fixture(m, "go_broken_brace", "go", "broken_missing_brace.go", 1);
  matrix_add_fixture(m, "go_unterminated_string", "go",
                     "broken_unterminated_string.go", 1);
  matrix_add_fixture(m, "go_unterminated_comment", "go",
                     "broken_unterminated_comment.go", 1);
  matrix_add(m, "go_invalid_utf8", "go", invalid_go, sizeof(invalid_go) - 1, -1);
  matrix_add(m, "go_crlf", "go", (const unsigned char *)crlf_go,
             sizeof(crlf_go) - 1, -1);
  matrix_add_longline(m, "go_longline_20k", "go",
                      "package main\nvar s = \"", "\"\n");
  matrix_add(m, "go_random_4kb", "go", random_bytes, sizeof(random_bytes), -1);
  matrix_add(m, "go_empty", "go", (const unsigned char *)"", 0, -1);

  /* JSON */
  matrix_add_fixture(m, "json_valid", "json", "small.json", 0);
  matrix_add(m, "json_broken", "json", (const unsigned char *)broken_json,
             sizeof(broken_json) - 1, 1);
  matrix_add(m, "json_unterminated_string", "json",
             (const unsigned char *)unterminated_json,
             sizeof(unterminated_json) - 1, 1);
  matrix_add(m, "json_invalid_utf8", "json", invalid_json,
             sizeof(invalid_json) - 1, -1);
  matrix_add(m, "json_crlf", "json", (const unsigned char *)crlf_json,
             sizeof(crlf_json) - 1, -1);
  matrix_add_longline(m, "json_longline_20k", "json", "{\"s\": \"", "\"}\n");
  matrix_add(m, "json_random_4kb", "json", random_bytes, sizeof(random_bytes),
             -1);

  /* C */
  matrix_add_fixture(m, "c_valid", "c", "c_small.c", 0);
  matrix_add_fixture(m, "c_m7t25", "c", "m7t25_c.c", 0);
  matrix_add(m, "c_broken", "c", (const unsigned char *)broken_c,
             sizeof(broken_c) - 1, 1);
  matrix_add(m, "c_unterminated_string", "c",
             (const unsigned char *)unterminated_c_string,
             sizeof(unterminated_c_string) - 1, 1);
  matrix_add(m, "c_unterminated_comment", "c",
             (const unsigned char *)unterminated_c_comment,
             sizeof(unterminated_c_comment) - 1, 1);
  matrix_add(m, "c_invalid_utf8", "c", invalid_c, sizeof(invalid_c) - 1, -1);
  matrix_add(m, "c_crlf", "c", (const unsigned char *)crlf_c,
             sizeof(crlf_c) - 1, -1);
  matrix_add_longline(m, "c_longline_20k", "c", "const char *s = \"", "\";\n");
  matrix_add(m, "c_random_4kb", "c", random_bytes, sizeof(random_bytes), -1);

  /* JavaScript */
  matrix_add_fixture(m, "js_valid", "js", "small.js", 0);
  matrix_add_fixture(m, "js_jsx", "js", "small.jsx", 0);
  matrix_add_fixture(m, "js_m7t25", "js", "m7t25_js.js", 0);
  matrix_add_fixture(m, "js_broken", "js", "broken_js.js", 1);
  matrix_add(m, "js_invalid_utf8", "js", invalid_js, sizeof(invalid_js) - 1, -1);
  matrix_add(m, "js_crlf", "js", (const unsigned char *)crlf_js,
             sizeof(crlf_js) - 1, -1);
  matrix_add_longline(m, "js_longline_20k", "js", "const s = \"", "\";\n");
  matrix_add(m, "js_random_4kb", "js", random_bytes, sizeof(random_bytes), -1);
  matrix_add(m, "js_empty", "js", (const unsigned char *)"", 0, -1);

  /* Python */
  matrix_add_fixture(m, "py_valid", "py", "small.py", 0);
  matrix_add_fixture(m, "py_m7t25", "py", "m7t25_py.py", 0);
  matrix_add_fixture(m, "py_broken", "py", "broken_py.py", 1);
  matrix_add(m, "py_invalid_utf8", "py", invalid_py, sizeof(invalid_py) - 1, -1);
  matrix_add(m, "py_crlf", "py", (const unsigned char *)crlf_py,
             sizeof(crlf_py) - 1, -1);
  matrix_add_longline(m, "py_longline_20k", "py", "value = \"", "\"\n");
  matrix_add(m, "py_random_4kb", "py", random_bytes, sizeof(random_bytes), -1);
  matrix_add(m, "py_empty", "py", (const unsigned char *)"", 0, -1);

  /* SQL, HTML, XML, Make, CMake */
  matrix_add_fixture(m, "sql_valid", "sql", "small.sql", 0);
  matrix_add_fixture(m, "sql_broken", "sql", "broken_sql.sql", 1);
  matrix_add_fixture(m, "html_valid", "html", "small.html", 0);
  matrix_add_fixture(m, "html_broken", "html", "broken_html.html", 1);
  matrix_add_fixture(m, "xml_valid", "xml", "small.xml", 0);
  matrix_add_fixture(m, "xml_broken", "xml", "broken_xml.xml", 1);
  matrix_add_fixture(m, "make_valid", "make", "Makefile", 0);
  matrix_add_fixture(m, "make_broken", "make", "broken_make.mk", 1);
  matrix_add_fixture(m, "cmake_valid", "cmake", "CMakeLists.txt", 0);
  matrix_add_fixture(m, "cmake_broken", "cmake", "broken_cmake.cmake", 1);
  matrix_add_fixture(m, "css_valid", "css", "small.css", 0);
  matrix_add_fixture(m, "css_broken", "css", "broken_css.css", 1);
  matrix_add(m, "css_invalid_utf8", "css", invalid_css,
             sizeof(invalid_css) - 1, -1);
  matrix_add(m, "css_crlf", "css", (const unsigned char *)crlf_css,
             sizeof(crlf_css) - 1, -1);
  matrix_add_longline(m, "css_longline_20k", "css", ".panel { content: \"",
                      "\"; }\n");
  matrix_add(m, "css_random_4kb", "css", random_bytes, sizeof(random_bytes),
             -1);
  matrix_add(m, "css_empty", "css", (const unsigned char *)"", 0, -1);
}

static uint64_t mix_hash(uint64_t h, const void *data, size_t len) {
  const unsigned char *p = data;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= p[ i ];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint64_t mix_u64(uint64_t h, uint64_t v) {
  unsigned char b[ 8 ];
  int i;

  for (i = 0; i < 8; i++) b[ i ] = (unsigned char)((v >> (i * 8)) & 0xFFu);
  return mix_hash(h, b, sizeof(b));
}

static void dump_span_line(const trich_host_span *s) {
  printf("span %u %u %u %u %u\n", s->line, s->snippet_line, s->start_byte,
         s->end_byte, s->cls);
}

static uint64_t run_matrix_once(const Matrix *m, size_t *total_spans_out) {
  size_t i;
  size_t total_spans = 0;
  uint64_t hash = 1469598103934665603ULL;

  for (i = 0; i < m->count; i++) {
    const MatrixCase *c = &m->items[ i ];
    trich_host_line *lines = NULL;
    uint32_t n = 0;
    trich_host_bridge *b;
    trich_host_request req;
    trich_host_result res;
    trich_syntax_lang lang = trich_syntax_language_from_name(c->lang);
    int ps;
    int rc;

    split_lines(c->data, c->len, &lines, &n);
    if (!lines) {
      CHECK(0, "%s split_lines", c->name);
      continue;
    }
    b = new_bridge_no_timeout();
    CHECK(b != NULL, "%s bridge new", c->name);
    if (!b) {
      free(lines);
      continue;
    }
    trich_host_result_init(&res);
    memset(&req, 0, sizeof(req));
    req.doc_key = "matrix";
    req.language = c->lang;
    req.content_revision = 1;
    req.global_start_line = 0;
    req.lines = lines;
    req.line_count = n;
    req.full_doc = 1;
    rc = trich_host_submit(b, &req);
    CHECK(rc == 0, "%s submit rc=%d", c->name, rc);
    if (rc == 0) {
      ps = wait_poll(b, "matrix", 1, 0, n, &res);
      CHECK(ps == TRICH_HOST_POLL_READY, "%s status=%s reason=%s", c->name,
            trich_host_poll_status_name((trich_host_poll_status)ps),
            res.reason);
      if (ps == TRICH_HOST_POLL_READY) {
        CHECK(validate_dense(lines, n, 0, &res), "%s dense", c->name);
        CHECK(compare_direct_engine(lines, n, 0, lang, &res, c->name),
              "%s matches direct engine", c->name);
        if (c->expect_root_error >= 0) {
          CHECK(res.root_has_error == c->expect_root_error,
                "%s root_has_error=%d expected %d", c->name,
                res.root_has_error, c->expect_root_error);
        }
      }
    }
    if (g_dump) {
      printf("case=%s lang=%s status=%s root_has_error=%d window=%u:%u "
             "spans=%zu\n",
             c->name, c->lang,
             trich_host_poll_status_name(res.poll_status),
             res.root_has_error, res.global_start_line, res.global_end_line,
             res.span_count);
      {
        size_t si;

        for (si = 0; si < res.span_count; si++)
          dump_span_line(&res.spans[ si ]);
      }
    }
    hash = mix_hash(hash, c->name, strlen(c->name));
    hash = mix_hash(hash, c->lang, strlen(c->lang));
    hash = mix_u64(hash, (uint64_t)res.span_count);
    hash = mix_u64(hash, (uint64_t)res.root_has_error);
    hash = mix_u64(hash, spans_hash(&res));
    total_spans += res.span_count;
    trich_host_result_free(&res);
    trich_host_free(b);
    free(lines);
  }
  *total_spans_out = total_spans;
  return hash;
}

/* ---- Palette checks --------------------------------------------------- */

static double srgb_lum(uint8_t r, uint8_t g, uint8_t b) {
  double ch[ 3 ];
  double vals[ 3 ];
  int i;
  double out;

  ch[ 0 ] = r / 255.0;
  ch[ 1 ] = g / 255.0;
  ch[ 2 ] = b / 255.0;
  for (i = 0; i < 3; i++)
    vals[ i ] = ch[ i ] <= 0.04045 ? ch[ i ] / 12.92
                                   : pow((ch[ i ] + 0.055) / 1.055, 2.4);
  out = 0.2126 * vals[ 0 ] + 0.7152 * vals[ 1 ] + 0.0722 * vals[ 2 ];
  return out;
}

static double contrast_rgb(uint8_t r1, uint8_t g1, uint8_t b1,
                           uint8_t r2, uint8_t g2, uint8_t b2) {
  double l1 = srgb_lum(r1, g1, b1);
  double l2 = srgb_lum(r2, g2, b2);
  double hi = l1 > l2 ? l1 : l2;
  double lo = l1 > l2 ? l2 : l1;

  return (hi + 0.05) / (lo + 0.05);
}

static void test_production_languages(void) {
  static const struct {
    const char *name;
    const char *fixture;
    const char *detect_path;
    trich_syntax_lang lang;
    int broken;
  } cases[] = {
    { "sql", "small.sql", "db/query.sql", TRICH_SYNTAX_LANG_SQL, 0 },
    { "sql", "broken_sql.sql", "db/query.sql", TRICH_SYNTAX_LANG_SQL, 1 },
    { "html", "small.html", "web/page.htm", TRICH_SYNTAX_LANG_HTML, 0 },
    { "html", "broken_html.html", "web/page.html", TRICH_SYNTAX_LANG_HTML, 1 },
    { "xml", "small.xml", "assets/icon.svg", TRICH_SYNTAX_LANG_XML, 0 },
    { "xml", "broken_xml.xml", "data/config.xml", TRICH_SYNTAX_LANG_XML, 1 },
    { "make", "Makefile", "Makefile", TRICH_SYNTAX_LANG_MAKE, 0 },
    { "make", "broken_make.mk", "build/rules.mk", TRICH_SYNTAX_LANG_MAKE, 1 },
    { "cmake", "CMakeLists.txt", "CMakeLists.txt", TRICH_SYNTAX_LANG_CMAKE, 0 },
    { "cmake", "broken_cmake.cmake", "cmake/opts.cmake.in",
      TRICH_SYNTAX_LANG_CMAKE, 1 },
    { "css", "small.css", "web/styles/site.css", TRICH_SYNTAX_LANG_CSS, 0 },
    { "css", "broken_css.css", "web/theme.CSS", TRICH_SYNTAX_LANG_CSS, 1 }
  };
  trich_syntax_config cfg;
  size_t i;

  trich_syntax_config_init(&cfg);
  for (i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
    size_t len = 0;
    unsigned char *data = load_fixture(cases[ i ].fixture, &len);
    trich_syntax_engine *e;
    trich_syntax_spans spans;
    trich_syntax_status st;

    CHECK(strcmp(trich_syntax_language_name(cases[ i ].lang), cases[ i ].name) == 0,
          "acceptance lang name %s", cases[ i ].name);
    CHECK(trich_syntax_language_from_name(cases[ i ].name) == cases[ i ].lang,
          "acceptance from_name %s", cases[ i ].name);
    CHECK(trich_syntax_detect_language(cases[ i ].detect_path) == cases[ i ].lang,
          "acceptance detect %s -> %s", cases[ i ].detect_path, cases[ i ].name);
    CHECK(trich_syntax_language_supported(cases[ i ].lang),
          "acceptance supported %s", cases[ i ].name);
    if (!data) {
      CHECK(0, "acceptance fixture missing %s", cases[ i ].fixture);
      continue;
    }
    e = trich_syntax_engine_new(&cfg);
    CHECK(e != NULL, "acceptance engine %s", cases[ i ].fixture);
    if (!e) {
      free(data);
      continue;
    }
    st = trich_syntax_set_text(e, data, len, cases[ i ].lang);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "acceptance %s set %s: %s",
          cases[ i ].fixture, trich_syntax_status_name(st),
          trich_syntax_engine_last_error(e));
    CHECK(trich_syntax_engine_root_has_error(e) == cases[ i ].broken,
          "acceptance %s root_has_error=%d", cases[ i ].fixture,
          cases[ i ].broken);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK && spans.state == TRICH_SYNTAX_STATE_OK,
          "acceptance %s query %s: %s", cases[ i ].fixture,
          trich_syntax_status_name(st), spans.error);
    CHECK(spans.stats.unknown_capture_names == 0,
          "acceptance %s unknown captures %u", cases[ i ].fixture,
          spans.stats.unknown_capture_names);
    CHECK(spans.stats.predicates_unsupported == 0,
          "acceptance %s unsupported predicates %u", cases[ i ].fixture,
          spans.stats.predicates_unsupported);
    CHECK(spans.count > 0 && spans.stats.non_plain_bytes > 0,
          "acceptance %s spans non-plain", cases[ i ].fixture);
    if (cases[ i ].broken)
      CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_ERROR ] > 0,
            "acceptance %s error spans", cases[ i ].fixture);
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }
  {
    const char *base = "SELECT 1;\n";
    const char *repl = "'ok'";
    size_t blen = strlen(base);
    size_t rlen = strlen(repl);
    trich_syntax_engine *e = trich_syntax_engine_new(&cfg);
    trich_syntax_edit edit;
    trich_syntax_changes changes;
    trich_syntax_spans spans;

    CHECK(e != NULL, "acceptance sql incremental engine");
    if (e) {
      trich_syntax_spans_init(&spans);
      CHECK(trich_syntax_set_text(e, base, blen, TRICH_SYNTAX_LANG_SQL) ==
                TRICH_SYNTAX_STATUS_OK, "acceptance sql inc base set");
      CHECK(trich_syntax_query_range(e, 0, (uint32_t)blen, 0, &spans) ==
                TRICH_SYNTAX_STATUS_OK &&
            spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_NUMBER ] > 0,
            "acceptance sql inc base number");
      trich_syntax_spans_free(&spans);
      CHECK(trich_syntax_edit_init(&edit, base, blen, 7, 8, repl, rlen) == 0,
            "acceptance sql inc edit init");
      trich_syntax_changes_init(&changes);
      CHECK(trich_syntax_apply_edit(e, &edit, &changes) ==
                TRICH_SYNTAX_STATUS_OK,
            "acceptance sql inc apply");
      trich_syntax_changes_free(&changes);
      {
        uint32_t len = (uint32_t)(blen - 1 + rlen);

        trich_syntax_spans_init(&spans);
        CHECK(trich_syntax_query_range(e, 0, len, 0, &spans) ==
                  TRICH_SYNTAX_STATUS_OK &&
              spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_STRING ] > 0,
              "acceptance sql inc string span");
        trich_syntax_spans_free(&spans);
        memset(&edit, 0, sizeof(edit));
        CHECK(trich_syntax_edit_init(&edit, "SELECT 'ok';\n", len, len, len,
                                    "SELECT 2;\n", 10) == 0,
              "acceptance sql inc append init");
        trich_syntax_changes_init(&changes);
        CHECK(trich_syntax_apply_edit(e, &edit, &changes) ==
                  TRICH_SYNTAX_STATUS_OK && changes.count >= 1,
              "acceptance sql inc append changed ranges");
        trich_syntax_changes_free(&changes);
        trich_syntax_spans_init(&spans);
        CHECK(trich_syntax_query_range(e, 0, len + 10, 0, &spans) ==
                  TRICH_SYNTAX_STATUS_OK &&
              spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_NUMBER ] > 0,
              "acceptance sql inc append number");
        trich_syntax_spans_free(&spans);
      }
      trich_syntax_engine_free(e);
    }
  }
  printf("acceptance production_languages=6 fixtures=12 unknown_captures=0 "
         "unsupported_predicates=0 incremental=1 PASS\n");
}

static void test_palette_internal(void) {
  const trich_host_palette *dark = trich_host_palette_get(TRICH_HOST_THEME_DARK);
  const trich_host_palette *light = trich_host_palette_get(TRICH_HOST_THEME_LIGHT);
  const trich_host_palette *all[ TRICH_HOST_PALETTE_COUNT ];
  double min_contrast[ TRICH_HOST_PALETTE_COUNT ];
  double min_dist[ TRICH_HOST_PALETTE_COUNT ];
  int t;

  CHECK(dark != NULL && light != NULL, "palette themes present");
  CHECK(trich_host_palette_get((trich_host_theme)7) == NULL,
        "invalid theme rejected");
  CHECK(trich_host_palette_get_id((trich_host_palette_id)TRICH_HOST_PALETTE_COUNT) == NULL,
        "invalid palette id rejected");
  for (t = 0; t < TRICH_HOST_PALETTE_COUNT; t++)
    all[ t ] = trich_host_palette_get_id((trich_host_palette_id)t);
  for (t = 0; t < TRICH_HOST_PALETTE_COUNT; t++)
    CHECK(all[ t ] != NULL, "palette id %d present", t);
  if (!all[0] || !all[1] || !all[2] || !all[3]) return;
  for (t = 0; t < TRICH_HOST_PALETTE_COUNT; t++) {
    min_contrast[ t ] = 99.0;
    min_dist[ t ] = 999.0;
  }
  CHECK(dark->classes[ TRICH_SYNTAX_CLASS_COMMENT ].italic == 0 &&
        light->classes[ TRICH_SYNTAX_CLASS_COMMENT ].italic == 0,
        "comment italic dropped both themes");
  CHECK(all[2]->classes[ TRICH_SYNTAX_CLASS_COMMENT ].italic == 0 &&
        all[3]->classes[ TRICH_SYNTAX_CLASS_COMMENT ].italic == 0,
        "comment italic dropped modern themes");
  CHECK(dark->background_extra_count == 0 &&
        light->background_extra_count == 1, "palette background extras");
  CHECK(all[2]->background_extra_count == 1 &&
        all[3]->background_extra_count == 1,
        "modern palette background extras");
  CHECK(dark->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].r !=
        light->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].r,
        "dark/light keyword palette differs");
  CHECK(all[2]->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].r !=
        all[3]->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].r,
        "modern dark/light keyword palette differs");
  CHECK(all[3]->background_primary.r == 0xff &&
        all[3]->background_primary.g == 0xff &&
        all[3]->background_primary.b == 0xff,
        "modern light not cream");

  for (t = 0; t < TRICH_HOST_PALETTE_COUNT; t++) {
    const trich_host_palette *p = all[ t ];
    const char *pname = trich_host_palette_name((trich_host_palette_id)t);
    trich_host_rgb bgs[ 3 ];
    uint32_t nbg = 0;
    int i, j;

    bgs[ nbg++ ] = p->background_primary;
    for (i = 0; i < (int)p->background_extra_count; i++)
      bgs[ nbg++ ] = p->background_extra[ i ];
    for (i = 0; i < TRICH_SYNTAX_CLASS_COUNT; i++) {
      const trich_host_palette_entry *e = &p->classes[ i ];
      int bi;

      for (bi = 0; bi < (int)nbg; bi++) {
        double ratio = contrast_rgb(e->r, e->g, e->b,
                                    bgs[ bi ].r, bgs[ bi ].g, bgs[ bi ].b);

        if (ratio < min_contrast[ t ]) min_contrast[ t ] = ratio;
        CHECK(ratio >= PALETTE_CONTRAST_MIN,
              "%s %s contrast %.2f < %.1f", pname,
              trich_syntax_class_name((trich_syntax_class)i), ratio,
              PALETTE_CONTRAST_MIN);
      }
      for (j = 0; j < i; j++) {
        const trich_host_palette_entry *o = &p->classes[ j ];
        double dr = (double)e->r - o->r;
        double dg = (double)e->g - o->g;
        double db = (double)e->b - o->b;
        double d = sqrt(dr * dr + dg * dg + db * db);

        if (d < min_dist[ t ]) min_dist[ t ] = d;
        CHECK(d >= PALETTE_MIN_DISTANCE, "%s %s/%s distance %.1f < %.1f",
              pname, trich_syntax_class_name((trich_syntax_class)i),
              trich_syntax_class_name((trich_syntax_class)j), d,
              PALETTE_MIN_DISTANCE);
      }
    }
  }
  printf("acceptance palette themes=%d dark_min_contrast=%.2f "
         "light_min_contrast=%.2f modern_dark_min_contrast=%.2f "
         "modern_light_min_contrast=%.2f dark_min_dist=%.1f "
         "light_min_dist=%.1f modern_dark_min_dist=%.1f "
         "modern_light_min_dist=%.1f comment_italic=0 PASS\n",
         TRICH_HOST_PALETTE_COUNT, min_contrast[ 0 ], min_contrast[ 1 ],
         min_contrast[ 2 ], min_contrast[ 3 ], min_dist[ 0 ], min_dist[ 1 ],
         min_dist[ 2 ],
         min_dist[ 3 ]);
}

static void test_theme_independent_spans(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;
  trich_host_status st;
  const trich_host_palette *dark;
  const trich_host_palette *light;
  uint64_t h1, h2;
  int ps, w;

  if (!data) return;
  split_lines(data, len, &lines, &n);
  b = new_bridge_no_timeout();
  CHECK(b != NULL, "theme bridge");
  if (!b) {
    free(lines);
    free(data);
    return;
  }
  memset(&req, 0, sizeof(req));
  req.doc_key = "theme";
  req.language = "go";
  req.content_revision = 1;
  req.lines = lines;
  req.line_count = n;
  req.full_doc = 1;
  CHECK(trich_host_submit(b, &req) == 0, "theme submit");
  w = trich_host_wait(b, 30000);
  CHECK(w == 0, "theme wait rc=%d", w);
  trich_host_result_init(&res);
  ps = (int)trich_host_take(b, "theme", 1, 0, n, &res);
  CHECK(ps == TRICH_HOST_POLL_READY, "theme take ps=%d", ps);
  h1 = spans_hash(&res);
  trich_host_result_free(&res);

  /* Theme switch only changes palette lookup, never request/span data. */
  dark = trich_host_palette_get(TRICH_HOST_THEME_DARK);
  light = trich_host_palette_get(TRICH_HOST_THEME_LIGHT);
  CHECK(dark && light, "palette available for theme switch");
  if (dark && light) {
    CHECK(dark->classes[ TRICH_SYNTAX_CLASS_STRING ].r !=
          light->classes[ TRICH_SYNTAX_CLASS_STRING ].r,
          "palette changes on theme switch");
  }
  CHECK(trich_host_submit(b, &req) == 0, "theme resubmit");
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "theme", 1, 0, n, &res);
  CHECK(ps == TRICH_HOST_POLL_READY && res.cache_hit == 1,
        "theme resubmit cache ps=%d cache_hit=%d", ps, res.cache_hit);
  h2 = spans_hash(&res);
  CHECK(h1 == h2, "theme-independent span hash %016llx != %016llx",
        (unsigned long long)h1, (unsigned long long)h2);
  if (ps == TRICH_HOST_POLL_READY)
    CHECK(validate_dense(lines, n, 0, &res), "theme cached spans dense");
  trich_host_result_free(&res);
  trich_host_get_status(b, &st);
  CHECK(st.cache_hits >= 1, "theme cache hits=%llu",
        (unsigned long long)st.cache_hits);
  printf("acceptance theme_spans independent=1 cache_hit=1 hash=%016llx PASS\n",
         (unsigned long long)h1);
  trich_host_free(b);
  free(lines);
  free(data);
}

/* ---- Revision / coalescing / cancellation / destroy ------------------- */

static void test_revision_coalescing(void) {
  size_t big_len = 0;
  char *big = make_go_text(SLOW_DOC_BYTES, &big_len);
  uint32_t big_lines = text_line_count((const unsigned char *)big, big_len);
  const char *final = "package main\n\n// final\nfunc f() {}";
  size_t flen = strlen(final);
  uint32_t flines = text_line_count((const unsigned char *)final, flen);
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;
  trich_host_status st;
  int ps, i;

  if (!big) return;
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.0;
  cfg.window_max_bytes = SLOW_WINDOW_MAX_BYTES;
  cfg.window_max_lines = 0;

  /* Stale drop: a slow rev1 is superseded by a small rev2. */
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "stale-drop bridge");
  if (b) {
    int running;

    memset(&req, 0, sizeof(req));
    req.doc_key = "drop";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = big_len;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "drop rev1 submit");
    running = wait_bridge_running(b, 5000.0);
    CHECK(running, "drop rev1 worker running");
    if (running) {
      req.content_revision = 2;
      req.text = final;
      req.text_len = flen;
      CHECK(trich_host_submit(b, &req) == 0, "drop rev2 submit");
      trich_host_result_init(&res);
      ps = wait_poll(b, "drop", 2, 0, flines, &res);
      CHECK(ps == TRICH_HOST_POLL_READY, "drop rev2 ready ps=%d reason=%s", ps,
            res.reason);
      if (ps == TRICH_HOST_POLL_READY) {
        trich_host_line flines_arr[ 4 ] = {
          { "package main", 12 }, { "", 0 }, { "// final", 8 },
          { "func f() {}", 11 }
        };

        CHECK(validate_dense(flines_arr, 4, 0, &res), "drop final dense");
        CHECK(res.span_count > 0, "drop final spans");
      }
      trich_host_result_free(&res);
      trich_host_result_init(&res);
      ps = (int)trich_host_poll(b, "drop", 1, 0, big_lines, &res);
      CHECK(ps == TRICH_HOST_POLL_STALE && res.stale == 1 &&
            res.span_count == 0 && res.spans == NULL,
            "drop rev1 stale ps=%d stale=%d spans=%zu", ps, res.stale,
            res.span_count);
      trich_host_result_free(&res);
      trich_host_get_status(b, &st);
      CHECK(st.stale_dropped_count >= 1, "drop stale_dropped=%llu",
            (unsigned long long)st.stale_dropped_count);
    }
    trich_host_free(b);
  }

  /* Rapid edit burst: only the final revision produces spans. */
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "coalesce bridge");
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "coal";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = big_len;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "coal rev1 submit");
    for (i = 2; i <= 10; i++) {
      memset(&req, 0, sizeof(req));
      req.doc_key = "coal";
      req.language = "go";
      req.content_revision = (uint64_t)i;
      req.text = i == 10 ? final : big;
      req.text_len = i == 10 ? flen : big_len;
      req.full_doc = 0;
      CHECK(trich_host_submit(b, &req) == 0, "coal rev%d submit", i);
    }
    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "coal", 1, 0, big_lines, &res);
    CHECK(ps == TRICH_HOST_POLL_STALE && res.span_count == 0 &&
          res.spans == NULL, "coal old rev1 stale ps=%d spans=%zu", ps,
          res.span_count);
    trich_host_result_free(&res);
    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "coal", 5, 0, big_lines, &res);
    CHECK(ps == TRICH_HOST_POLL_STALE && res.span_count == 0,
          "coal rev5 stale ps=%d spans=%zu", ps, res.span_count);
    trich_host_result_free(&res);
    trich_host_result_init(&res);
    ps = wait_poll(b, "coal", 10, 0, flines, &res);
    CHECK(ps == TRICH_HOST_POLL_READY, "coal final ready ps=%d reason=%s", ps,
          res.reason);
    if (ps == TRICH_HOST_POLL_READY) {
      trich_host_line flines_arr[ 4 ] = {
        { "package main", 12 }, { "", 0 }, { "// final", 8 },
        { "func f() {}", 11 }
      };

      CHECK(validate_dense(flines_arr, 4, 0, &res), "coal final dense");
      CHECK(compare_direct_engine(flines_arr, 4, 0, TRICH_SYNTAX_LANG_GO, &res,
                                  "coal final"),
            "coal final matches direct engine");
    }
    trich_host_result_free(&res);
    trich_host_get_status(b, &st);
    CHECK(st.requests == 10, "coal requests=%llu",
          (unsigned long long)st.requests);
    CHECK(st.coalesced >= 5, "coal coalesced=%llu",
          (unsigned long long)st.coalesced);
    CHECK(st.stale_dropped_count >= 1, "coal stale_dropped=%llu",
          (unsigned long long)st.stale_dropped_count);
    printf("acceptance revisions stale_drop=1 rapid_edits=10 "
           "coalesced=%llu stale_dropped=%llu PASS\n",
           (unsigned long long)st.coalesced,
           (unsigned long long)st.stale_dropped_count);
    trich_host_free(b);
  }
  free(big);
}

static void test_timeout_cancel_destroy(void) {
  size_t big_len = 0;
  char *big = make_go_text(256 * 1024, &big_len);
  uint32_t big_lines = text_line_count((const unsigned char *)big, big_len);
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;
  trich_host_status st;
  long threads_before, threads_after;
  double t0, wall, timeout_wall = 0.0, cancel_wall = 0.0, destroy_worst = 0.0;
  int ps, i;

  if (!big) return;

  /* Parse timeout -> FALLBACK parse_timeout, zero spans. */
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.1;
  cfg.window_max_bytes = 1024 * 1024;
  cfg.window_max_lines = 0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "timeout bridge");
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "to";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = big_len;
    req.full_doc = 0;
    t0 = now_ms();
    CHECK(trich_host_submit(b, &req) == 0, "timeout submit");
    trich_host_result_init(&res);
    ps = wait_poll(b, "to", 1, 0, big_lines, &res);
    timeout_wall = now_ms() - t0;
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strstr(res.reason, "timeout") != NULL && res.span_count == 0 &&
          res.spans == NULL, "timeout fallback ps=%d reason=%s spans=%zu", ps,
          res.reason, res.span_count);
    CHECK(timeout_wall < TIMEOUT_WAIT_MAX_MS, "timeout wall %.3f ms >= %.0f",
          timeout_wall, TIMEOUT_WAIT_MAX_MS);
    trich_host_get_status(b, &st);
    CHECK(strcmp(st.engine, "fallback") == 0, "timeout status engine=%s",
          st.engine);
    trich_host_result_free(&res);
    trich_host_free(b);
  }

  /* Cancel running parse -> FALLBACK cancelled, zero spans.  Use a 1 MiB
   * window so cancellation is observed mid-parse even on a fast host. */
  {
    size_t slow_len = 0;
    char *slow = make_go_text(SLOW_DOC_BYTES, &slow_len);

    if (slow) {
      uint32_t slow_lines = text_line_count((const unsigned char *)slow,
                                            slow_len);

      trich_host_config_init(&cfg);
      cfg.sync_max_bytes = 0;
      cfg.timeout_ms = 0.0;
      cfg.window_max_bytes = SLOW_WINDOW_MAX_BYTES;
      cfg.window_max_lines = 0;
      b = trich_host_new(&cfg);
      CHECK(b != NULL, "cancel bridge");
      if (b) {
        int running;

        memset(&req, 0, sizeof(req));
        req.doc_key = "cancel";
        req.language = "go";
        req.content_revision = 1;
        req.text = slow;
        req.text_len = slow_len;
        req.full_doc = 0;
        CHECK(trich_host_submit(b, &req) == 0, "cancel submit");
        running = wait_bridge_running(b, 5000.0);
        CHECK(running, "cancel worker running");
        if (running) {
          t0 = now_ms();
          CHECK(trich_host_cancel(b) == 0, "cancel call");
          trich_host_result_init(&res);
          ps = wait_poll(b, "cancel", 1, 0, slow_lines, &res);
          cancel_wall = now_ms() - t0;
          CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
                strcmp(res.reason, "cancelled") == 0 && res.span_count == 0 &&
                res.spans == NULL, "cancel fallback ps=%d reason=%s spans=%zu",
                ps, res.reason, res.span_count);
          CHECK(cancel_wall < CANCEL_WAIT_MAX_MS, "cancel wall %.3f ms >= %.0f",
                cancel_wall, CANCEL_WAIT_MAX_MS);
          trich_host_get_status(b, &st);
          CHECK(st.cancels >= 1, "cancel count=%llu",
                (unsigned long long)st.cancels);
          trich_host_result_free(&res);
        }
        trich_host_free(b);
      }
      free(slow);
    }
  }

  /* Destroy during queued/running work: bounded join and no leaked thread. */
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.0;
  cfg.window_max_bytes = 1024 * 1024;
  cfg.window_max_lines = 0;
  threads_before = settled_thread_count();
  CHECK(threads_before == 1, "destroy baseline threads=%ld", threads_before);
  for (i = 0; i < 8; i++) {
    b = trich_host_new(&cfg);
    CHECK(b != NULL, "destroy bridge %d", i);
    if (!b) break;
    memset(&req, 0, sizeof(req));
    req.doc_key = "destroy";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = big_len;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "destroy submit %d", i);
    if (i % 2 == 1) {
      sleep_ms(1);
      req.content_revision = 2;
      req.text = "package main\n";
      req.text_len = 13;
      CHECK(trich_host_submit(b, &req) == 0, "destroy queued submit %d", i);
    }
    t0 = now_ms();
    trich_host_free(b);
    wall = now_ms() - t0;
    if (wall > destroy_worst) destroy_worst = wall;
  }
  {
    int restored = wait_thread_count(threads_before, 5000.0);

    threads_after = thread_count();
    CHECK(restored, "destroy threads %ld -> %ld", threads_before,
          threads_after);
    CHECK(destroy_worst < DESTROY_WORST_MAX_MS,
          "destroy worst %.3f ms >= %.0f", destroy_worst,
          DESTROY_WORST_MAX_MS);
    printf("acceptance safety timeout_ms=%.3f cancel_ms=%.3f "
           "destroy_worst_ms=%.3f destroy_cycles=8 threads=%ld->%ld PASS\n",
           timeout_wall, cancel_wall, destroy_worst, threads_before,
           threads_after);
  }
  free(big);
}

/* ---- Fallback zero-span matrix ---------------------------------------- */

static void run_fallback_case(trich_host_bridge *b, const char *label,
                              trich_host_request *req, uint32_t end_line,
                              const char *expected_reason, int substring,
                              double *elapsed_out) {
  trich_host_result res;
  double t0 = thread_cpu_ms();
  int rc, ps;

  trich_host_result_init(&res);
  rc = trich_host_submit(b, req);
  CHECK(rc == 0, "%s submit rc=%d", label, rc);
  if (rc == 0) {
    ps = wait_poll(b, req->doc_key, req->content_revision,
                   req->global_start_line, end_line, &res);
    if (elapsed_out) *elapsed_out = thread_cpu_ms() - t0;
    CHECK(ps == TRICH_HOST_POLL_FALLBACK, "%s poll=%s expected fallback "
          "reason=%s", label, trich_host_poll_status_name(
          (trich_host_poll_status)ps), res.reason);
    CHECK(res.span_count == 0 && res.spans == NULL,
          "%s fallback must have zero spans (got %zu spans=%p)", label,
          res.span_count, (void *)res.spans);
    CHECK(res.engine && strcmp(res.engine, "fallback") == 0,
          "%s engine=%s", label, res.engine ? res.engine : "(null)");
    if (substring)
      CHECK(strstr(res.reason, expected_reason) != NULL,
            "%s reason=%s expected substring %s", label, res.reason,
            expected_reason);
    else
      CHECK(strcmp(res.reason, expected_reason) == 0,
            "%s reason=%s expected %s", label, res.reason, expected_reason);
  }
  trich_host_result_free(&res);
}

static void test_fallback_zero_spans(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_request req;
  size_t big_len = 0;
  char *big = make_go_text(1024 * 1024, &big_len);
  uint32_t big_lines = text_line_count((const unsigned char *)big, big_len);
  double reject_ms = 0.0;
  int cases = 0;

  if (!data) {
    free(big);
    return;
  }
  split_lines(data, len, &lines, &n);

  /* Unsupported language + no hint. */
  trich_host_config_init(&cfg);
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "fallback language bridge");
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "fb";
    req.language = "ruby";
    req.content_revision = 1;
    req.lines = lines;
    req.line_count = n;
    req.full_doc = 1;
    run_fallback_case(b, "unsupported_language", &req, n,
                      "unsupported_language", 0, NULL);
    cases++;

    req.content_revision = 2;
    req.language = NULL;
    req.filename = NULL;
    run_fallback_case(b, "no_language_hint", &req, n, "no_language_hint", 0,
                      NULL);
    cases++;
    trich_host_free(b);
  }

  /* Disabled language allowlist. */
  trich_host_config_init(&cfg);
  cfg.allow_go = 0;
  cfg.allow_js = 0;
  cfg.allow_py = 0;
  cfg.allow_sql = 0;
  cfg.allow_html = 0;
  cfg.allow_xml = 0;
  cfg.allow_make = 0;
  cfg.allow_cmake = 0;
  cfg.allow_css = 0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "fallback disabled bridge");
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "fb";
    req.language = "go";
    req.content_revision = 1;
    req.lines = lines;
    req.line_count = n;
    req.full_doc = 1;
    run_fallback_case(b, "language_disabled", &req, n, "language_disabled", 0,
                      NULL);
    cases++;
    req.content_revision = 2;
    req.language = "js";
    run_fallback_case(b, "language_disabled_js", &req, n, "language_disabled", 0,
                      NULL);
    cases++;
    req.content_revision = 3;
    req.language = "py";
    run_fallback_case(b, "language_disabled_py", &req, n, "language_disabled", 0,
                      NULL);
    cases++;
    req.content_revision = 4;
    req.language = "sql";
    run_fallback_case(b, "language_disabled_sql", &req, n, "language_disabled",
                      0, NULL);
    cases++;
    req.content_revision = 5;
    req.language = "html";
    run_fallback_case(b, "language_disabled_html", &req, n, "language_disabled",
                      0, NULL);
    cases++;
    req.content_revision = 6;
    req.language = "xml";
    run_fallback_case(b, "language_disabled_xml", &req, n, "language_disabled",
                      0, NULL);
    cases++;
    req.content_revision = 7;
    req.language = "make";
    run_fallback_case(b, "language_disabled_make", &req, n, "language_disabled",
                      0, NULL);
    cases++;
    req.content_revision = 8;
    req.language = "cmake";
    run_fallback_case(b, "language_disabled_cmake", &req, n,
                      "language_disabled", 0, NULL);
    cases++;
    req.content_revision = 9;
    req.language = "css";
    run_fallback_case(b, "language_disabled_css", &req, n,
                      "language_disabled", 0, NULL);
    cases++;
    trich_host_free(b);
  }

  /* full_doc over threshold rejects fast with zero spans (1MB not parsed). */
  trich_host_config_init(&cfg);
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "fallback over threshold bridge");
  if (b && big) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "fb";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = big_len;
    req.full_doc = 1;
    run_fallback_case(b, "full_doc_over_threshold", &req, big_lines,
                      "full_doc_over_threshold", 0, &reject_ms);
    cases++;
    CHECK(reject_ms < FULL_DOC_REJECT_MAX_MS,
          "full_doc reject %.3f ms >= %.0f", reject_ms,
          FULL_DOC_REJECT_MAX_MS);
    trich_host_free(b);
  }

  /* Window caps: lines, bytes, line bytes. */
  trich_host_config_init(&cfg);
  cfg.window_max_lines = 2;
  b = trich_host_new(&cfg);
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "fb";
    req.language = "go";
    req.content_revision = 1;
    req.lines = lines;
    req.line_count = n > 4 ? 4 : n;
    req.full_doc = 0;
    run_fallback_case(b, "window_lines_cap", &req, req.line_count,
                      "window_lines_cap", 0, NULL);
    cases++;
    trich_host_free(b);
  }

  trich_host_config_init(&cfg);
  cfg.window_max_bytes = 10;
  b = trich_host_new(&cfg);
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "fb";
    req.language = "go";
    req.content_revision = 1;
    req.lines = lines;
    req.line_count = n > 4 ? 4 : n;
    req.full_doc = 0;
    run_fallback_case(b, "window_bytes_cap", &req, req.line_count,
                      "window_bytes_cap", 0, NULL);
    cases++;
    trich_host_free(b);
  }

  trich_host_config_init(&cfg);
  cfg.window_max_line_bytes = 8;
  b = trich_host_new(&cfg);
  if (b) {
    trich_host_line one = { "var x = 123", strlen("var x = 123") };

    memset(&req, 0, sizeof(req));
    req.doc_key = "fb";
    req.language = "go";
    req.content_revision = 1;
    req.lines = &one;
    req.line_count = 1;
    req.full_doc = 0;
    run_fallback_case(b, "line_bytes_cap", &req, 1, "line_bytes_cap", 0,
                      NULL);
    cases++;
    trich_host_free(b);
  }

  printf("acceptance fallback cases=%d zero_spans=1 full_doc_reject_ms=%.3f "
         "PASS\n", cases, reject_ms);
  free(lines);
  free(data);
  free(big);
}

/* ---- Lifecycle RSS stability ------------------------------------------ */

static void test_lifecycle_rss(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  long rss_before = -1, rss_after = -1, threads_before = -1, threads_after = -1;
  int i;

  if (!data) return;
  split_lines(data, len, &lines, &n);
  for (i = 0; i < 64; i++) {
    trich_host_bridge *b = new_bridge_no_timeout();
    trich_host_request req;
    trich_host_result res;
    int ps;

    CHECK(b != NULL, "lifecycle bridge %d", i);
    if (!b) break;
    trich_host_result_init(&res);
    memset(&req, 0, sizeof(req));
    req.doc_key = "life";
    req.language = "go";
    req.content_revision = 1;
    req.lines = lines;
    req.line_count = n;
    req.full_doc = 1;
    CHECK(trich_host_submit(b, &req) == 0, "lifecycle submit %d", i);
    ps = wait_poll(b, "life", 1, 0, n, &res);
    CHECK(ps == TRICH_HOST_POLL_READY, "lifecycle ready %d ps=%d", i, ps);
    trich_host_result_free(&res);
    trich_host_free(b);
    if (i == 3) {
      rss_before = current_rss_kb();
      threads_before = settled_thread_count();
      CHECK(threads_before == 1, "lifecycle baseline threads=%ld",
            threads_before);
    }
  }
  rss_after = current_rss_kb();
  {
    int restored = wait_thread_count(threads_before, 5000.0);

    threads_after = thread_count();
    CHECK(rss_after - rss_before <= LIFECYCLE_RSS_DELTA_MAX_KB,
          "lifecycle RSS delta %ld KiB > %d", rss_after - rss_before,
          LIFECYCLE_RSS_DELTA_MAX_KB);
    CHECK(restored, "lifecycle threads %ld -> %ld",
          threads_before, threads_after);
    printf("acceptance lifecycle cycles=64 rss_before_kb=%ld rss_after_kb=%ld "
           "rss_delta_kb=%ld threads=%ld->%ld PASS\n",
           rss_before, rss_after, rss_after - rss_before, threads_before,
           threads_after);
  }
  free(lines);
  free(data);
}

/* ---- 1MB/10MB windowed benchmark -------------------------------------- */

static void bench_doc(size_t doc_bytes, const char *label) {
  size_t len = 0;
  char *text = make_go_text(doc_bytes, &len);
  uint32_t total_lines;
  trich_host_line sample[ 64 ];
  uint32_t n = 0;
  uint32_t global_start;
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;
  long rss_before, peak_before, rss_after, peak_after;
  double t0, t_req, t_req_cpu, t_total, full_ms;
  int ps;

  if (!text) return;
  total_lines = text_line_count((const unsigned char *)text, len);
  global_start = window_lines_from_text((const unsigned char *)text, len,
                                        total_lines / 2, 64, sample, &n);
  CHECK(n == 64, "%s window lines=%u", label, n);

  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0; /* force the async window snippet path */
  cfg.timeout_ms = 0.0; /* timeout behavior is covered separately */
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "%s bench bridge", label);
  if (!b) {
    free(text);
    return;
  }
  rss_before = current_rss_kb();
  peak_before = peak_rss_kb();
  trich_host_result_init(&res);
  memset(&req, 0, sizeof(req));
  req.doc_key = "bench";
  req.language = "go";
  req.content_revision = 1;
  req.global_start_line = global_start;
  req.lines = sample;
  req.line_count = n;
  req.full_doc = 0;
  t0 = now_ms();
  t_req_cpu = thread_cpu_ms();
  CHECK(trich_host_submit(b, &req) == 0, "%s submit", label);
  t_req = thread_cpu_ms() - t_req_cpu;
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "bench", 1, global_start, global_start + n, &res);
  CHECK(ps == TRICH_HOST_POLL_PENDING || ps == TRICH_HOST_POLL_READY,
        "%s large window must be async (pending or already ready) ps=%d", label,
        ps);
  trich_host_result_free(&res);
  trich_host_result_init(&res);
  ps = wait_poll(b, "bench", 1, global_start, global_start + n, &res);
  t_total = now_ms() - t0;
  rss_after = current_rss_kb();
  peak_after = peak_rss_kb();
  CHECK(ps == TRICH_HOST_POLL_READY, "%s window ready ps=%d reason=%s", label,
        ps, res.reason);
  if (ps == TRICH_HOST_POLL_READY) {
    CHECK(validate_dense(sample, n, global_start, &res), "%s window dense",
          label);
    CHECK(res.span_count > 0, "%s window spans", label);
    CHECK(compare_direct_engine(sample, n, global_start, TRICH_SYNTAX_LANG_GO,
                                &res, label),
          "%s window matches direct engine", label);
  }
  CHECK(t_req < WINDOW_SUBMIT_MAX_MS, "%s submit %.3f ms >= %.0f", label,
        t_req, WINDOW_SUBMIT_MAX_MS);
  CHECK(t_total < WINDOW_TOTAL_MAX_MS, "%s total %.3f ms >= %.0f", label,
        t_total, WINDOW_TOTAL_MAX_MS);
  CHECK(peak_after - peak_before <= WINDOW_PEAK_RSS_MAX_KB,
        "%s peak RSS delta %ld KiB > %d KiB (possible full parse)", label,
        peak_after - peak_before, WINDOW_PEAK_RSS_MAX_KB);
  printf("acceptance window doc=%s source_bytes=%zu lines=%u window=[%u,%u) "
         "window_bytes=%zu spans=%zu request_ms=%.3f total_ms=%.3f "
         "parse_ms=%.3f rss_delta_kb=%ld peak_delta_kb=%ld PASS\n",
         label, len, total_lines, global_start, global_start + n,
         res.snippet_bytes, res.span_count, t_req, t_total, res.parse_ms,
         rss_after - rss_before, peak_after - peak_before);
  trich_host_result_free(&res);

  /* The same 1MB/10MB file as full_doc must reject fast without parsing. */
  {
    uint32_t flines = text_line_count((const unsigned char *)text, len);

    memset(&req, 0, sizeof(req));
    req.doc_key = "full";
    req.language = "go";
    req.content_revision = 1;
    req.text = text;
    req.text_len = len;
    req.full_doc = 1;
    t0 = thread_cpu_ms();
    CHECK(trich_host_submit(b, &req) == 0, "%s full submit", label);
    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "full", 1, 0, flines, &res);
    full_ms = thread_cpu_ms() - t0;
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "full_doc_over_threshold") == 0 &&
          res.span_count == 0 && res.spans == NULL,
          "%s full_doc fallback ps=%d reason=%s spans=%zu", label, ps,
          res.reason, res.span_count);
    CHECK(full_ms < FULL_DOC_REJECT_MAX_MS,
          "%s full_doc reject %.3f ms >= %.0f", label, full_ms,
          FULL_DOC_REJECT_MAX_MS);
    printf("acceptance full_doc doc=%s bytes=%zu reject_ms=%.3f "
           "zero_spans=1 PASS\n", label, len, full_ms);
    trich_host_result_free(&res);
  }
  trich_host_free(b);
  free(text);
}

static void run_window_benchmarks(void) {
  bench_doc(1024 * 1024, "1mb");
  bench_doc(10 * 1024 * 1024, "10mb");
}

/* ---- CLI / main ------------------------------------------------------- */

static void print_palette(void) {
  int t;

  for (t = 0; t < TRICH_HOST_PALETTE_COUNT; t++) {
    trich_host_palette_id id = (trich_host_palette_id)t;
    const trich_host_palette *p = trich_host_palette_get_id(id);
    const char *name = trich_host_palette_name(id);
    uint32_t i;

    if (!p) continue;
    printf("%s bg #%02x%02x%02x\n", name,
           p->background_primary.r, p->background_primary.g,
           p->background_primary.b);
    for (i = 0; i < p->background_extra_count; i++)
      printf("%s extra #%02x%02x%02x\n", name,
             p->background_extra[ i ].r, p->background_extra[ i ].g,
             p->background_extra[ i ].b);
    for (i = 0; i < TRICH_SYNTAX_CLASS_COUNT; i++) {
      const trich_host_palette_entry *e = &p->classes[ i ];

      printf("%s %s #%02x%02x%02x italic=%u\n", name,
             trich_syntax_class_name((trich_syntax_class)i), e->r, e->g, e->b,
             e->italic);
    }
  }
}

static void print_palette_ui(void) {
  static const char *lex_names[TRICH_PAL_LEX_COUNT] = {
    "plain", "comment", "keyword", "string", "number", "type",
    "function", "constant", "regexp", "preprocessor", "operator",
    "error", "diff_add", "diff_del", "diff_header", "diff_hunk", "context"
  };
  int t;

  for (t = 0; t < TRICH_PALETTE_COUNT; t++) {
    const TrichPaletteDef *d = &trich_palette_defs[t];
    const char *name = d->legacy_theme ? d->legacy_theme : d->canonical_id;
    int i;

    printf("palette %s canonical_id=%s family=%s mode=%s\n", name,
           d->canonical_id, d->family, d->mode);
#define PRINT_UI_FIELD(field) \
    printf("ui %s %s #%02x%02x%02x\n", name, #field, d->field.r, \
           d->field.g, d->field.b);
    PRINT_UI_FIELD(background)
    PRINT_UI_FIELD(status_bg)
    PRINT_UI_FIELD(status_border)
    PRINT_UI_FIELD(prompt_bg)
    PRINT_UI_FIELD(prompt_border)
    PRINT_UI_FIELD(pane_divider)
    PRINT_UI_FIELD(tab_bg)
    PRINT_UI_FIELD(tab_bg_focused)
    PRINT_UI_FIELD(pane_focus_border)
    PRINT_UI_FIELD(pane_focus_top)
    PRINT_UI_FIELD(text_primary)
    PRINT_UI_FIELD(text_dim)
    PRINT_UI_FIELD(text_emph)
    PRINT_UI_FIELD(tab_text)
    PRINT_UI_FIELD(cursor)
    PRINT_UI_FIELD(dir_selected_bg)
    PRINT_UI_FIELD(code_selected_bg)
    PRINT_UI_FIELD(selection_bg)
    PRINT_UI_FIELD(diff_add_bg)
    PRINT_UI_FIELD(diff_del_bg)
    PRINT_UI_FIELD(diff_replace_bg)
    PRINT_UI_FIELD(overlay_bg)
    PRINT_UI_FIELD(overlay_border)
    PRINT_UI_FIELD(overlay_selected_bg)
    PRINT_UI_FIELD(active_line)
    PRINT_UI_FIELD(active_line_dim)
    PRINT_UI_FIELD(gutter_bg)
    PRINT_UI_FIELD(gutter_fg)
    PRINT_UI_FIELD(gutter_border)
    PRINT_UI_FIELD(gutter_active_bg)
    PRINT_UI_FIELD(gutter_active_fg)
    PRINT_UI_FIELD(gutter_active_dim_fg)
    PRINT_UI_FIELD(dir_dir)
    PRINT_UI_FIELD(dir_file)
    PRINT_UI_FIELD(dir_link)
    PRINT_UI_FIELD(dir_link_broken)
#undef PRINT_UI_FIELD
    for (i = 0; i < TRICH_PAL_LEX_COUNT; i++)
      printf("lex %s %s #%02x%02x%02x\n", name, lex_names[i],
             d->lexical[i].r, d->lexical[i].g, d->lexical[i].b);
  }
}

int main(int argc, char **argv) {
  Matrix matrix;
  size_t total_spans = 0;
  int i;

  if (argc > 1 && strcmp(argv[ 1 ], "--palette") == 0) {
    print_palette();
    return 0;
  }
  if (argc > 1 && strcmp(argv[ 1 ], "--palette-ui") == 0) {
    print_palette_ui();
    return 0;
  }
  if (argc > 1 && strcmp(argv[ 1 ], "--dump-matrix") == 0) {
    uint64_t hash;

    g_dump = 1;
    build_matrix(&matrix);
    hash = run_matrix_once(&matrix, &total_spans);
    printf("matrix cases=%zu spans=%zu hash=%016llx\n", matrix.count,
           total_spans, (unsigned long long)hash);
    matrix_free(&matrix);
    return g_failures ? 1 : 0;
  }

  build_matrix(&matrix);
  {
    uint64_t first = 0;

    for (i = 0; i < 3; i++) {
      size_t spans = 0;
      uint64_t h = run_matrix_once(&matrix, &spans);

      if (i == 0) {
        first = h;
        total_spans = spans;
      }
      CHECK(h == first, "matrix repeat %d hash mismatch", i + 1);
      CHECK(spans == total_spans, "matrix repeat %d span count mismatch", i + 1);
    }
    printf("acceptance matrix cases=%zu spans=%zu repeats=3 hash=%016llx PASS\n",
           matrix.count, total_spans, (unsigned long long)first);
  }
  matrix_free(&matrix);

  test_production_languages();
  test_palette_internal();
  test_theme_independent_spans();
  test_revision_coalescing();
  test_timeout_cancel_destroy();
  test_fallback_zero_spans();
  test_lifecycle_rss();
  run_window_benchmarks();

  printf("acceptance_test: %s\n", g_failures ? "FAIL" : "PASS");
  return g_failures ? 1 : 0;
}
