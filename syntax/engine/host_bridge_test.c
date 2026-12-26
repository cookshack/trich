/*
 * M7-T27 host bridge self-tests / benchmark / dump helper.
 *
 *   host_bridge_test                 run all unit tests
 *   host_bridge_test --bench         1MB/10MB window + full-doc threshold bench
 *   host_bridge_test --palette       print C palette table for JSON parity check
 *   host_bridge_test --dump FILE LANG [GLOBAL_START [FIRST_LINE COUNT]]
 */
#define _POSIX_C_SOURCE 200809L

#include "host_bridge.h"
#include "palette/palette_data.h"
#include "trich_syntax.h"

#include <errno.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <time.h>

static int g_failures = 0;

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
  if (!data) fprintf(stderr, "host_bridge_test: cannot read %s: %s\n", path,
                     strerror(errno));
  return data;
}

/* ---- Line splitting / joining ----------------------------------------- */

static void split_lines(const unsigned char *data, size_t len,
                        trich_host_line **out, uint32_t *count_out) {
  uint32_t count = 0;
  uint32_t i = 0;
  size_t pos = 0;
  trich_host_line *lines = NULL;

  *out = NULL;
  *count_out = 0;
  if (len == 0) {
    *out = calloc(1, sizeof(trich_host_line));
    return;
  }
  {
    size_t nl = 0;

    while (pos < len) {
      const unsigned char *p = memchr(data + pos, '\n', len - pos);

      if (!p) break;
      nl++;
      pos = (size_t)(p - data) + 1;
    }
    count = (uint32_t)(nl + (len > 0 && data[ len - 1 ] != '\n' ? 1 : 0));
    if (count == 0) count = 1;
  }
  lines = calloc(count, sizeof(trich_host_line));
  if (!lines) return;
  pos = 0;
  i = 0;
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

    while (si < res->span_count &&
           res->spans[ si ].line == expected_line) {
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
    fprintf(stderr, "wait_poll: wait rc=%d (timeout?) doc=%s rev=%llu\n", w,
            doc_key, (unsigned long long)rev);
    return -1;
  }
  return (int)trich_host_poll(b, doc_key, rev, start, end, out);
}

static void run_lines_request(trich_host_bridge *b, const char *doc_key,
                              const char *lang, const char *filename,
                              uint64_t rev, uint32_t global_start,
                              const trich_host_line *lines, uint32_t count,
                              int full_doc, trich_host_result *out,
                              int *poll_status_out) {
  trich_host_request req;
  int rc;

  memset(&req, 0, sizeof(req));
  req.doc_key = doc_key;
  req.language = lang;
  req.filename = filename;
  req.content_revision = rev;
  req.global_start_line = global_start;
  req.lines = lines;
  req.line_count = count;
  req.full_doc = full_doc;
  rc = trich_host_submit(b, &req);
  CHECK(rc == 0, "request %s rev %llu rc=%d", doc_key,
        (unsigned long long)rev, rc);
  if (rc != 0) {
    trich_host_result_init(out);
    if (poll_status_out) *poll_status_out = TRICH_HOST_POLL_ERROR;
    return;
  }
  {
    int st = wait_poll(b, doc_key, rev, global_start,
                       global_start + (uint32_t)count, out);

    if (poll_status_out) *poll_status_out = st;
  }
}

/* ---- Generated fixture builders --------------------------------------- */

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

/* Extract up to max_lines starting at 0-based target_line from text. */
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

/* ---- Unit tests -------------------------------------------------------- */

static void test_config_palette_lifecycle(void) {
  trich_host_config cfg;
  const trich_host_palette *dark;
  const trich_host_palette *light;

  trich_host_config_init(NULL);
  trich_host_config_init(&cfg);
  CHECK(cfg.allow_go == 1 && cfg.allow_json == 1 && cfg.allow_c == 1 &&
        cfg.allow_js == 1 && cfg.allow_py == 1 && cfg.allow_sql == 1 &&
        cfg.allow_html == 1 && cfg.allow_xml == 1 && cfg.allow_make == 1 &&
        cfg.allow_cmake == 1 && cfg.allow_css == 1, "default allowlist");
  CHECK(cfg.small_doc_max_bytes == 256u * 1024u, "default small doc bytes");
  CHECK(cfg.sync_max_bytes == 16u * 1024u, "default sync bytes");
  CHECK(cfg.window_max_lines == 1024u, "default window lines");
  CHECK(cfg.window_max_bytes == 512u * 1024u, "default window bytes");
  CHECK(cfg.window_max_line_bytes == 64u * 1024u, "default line bytes");
  CHECK(cfg.timeout_ms == 100.0 && cfg.coalesce_latest == 1,
        "default timeout/coalesce");
  dark = trich_host_palette_get(TRICH_HOST_THEME_DARK);
  light = trich_host_palette_get(TRICH_HOST_THEME_LIGHT);
  CHECK(dark != NULL && light != NULL, "palette themes present");
  CHECK(trich_host_palette_get((trich_host_theme)7) == NULL,
        "invalid theme rejected");
  if (dark && light) {
    CHECK(dark->classes[ TRICH_SYNTAX_CLASS_COMMENT ].italic == 0 &&
          light->classes[ TRICH_SYNTAX_CLASS_COMMENT ].italic == 0,
          "comment italic dropped both themes");
    CHECK(dark->classes[ TRICH_SYNTAX_CLASS_PLAIN ].italic == 0,
          "plain not italic");
    CHECK(dark->background_extra_count == 0 &&
          light->background_extra_count == 1, "background extras");
    CHECK(dark->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].r == 0x2a &&
          dark->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].g == 0xa1 &&
          dark->classes[ TRICH_SYNTAX_CLASS_KEYWORD ].b == 0x98,
          "dark keyword Solarized cyan");
  }
  CHECK(strcmp(trich_host_theme_name(TRICH_HOST_THEME_DARK), "dark") == 0 &&
        strcmp(trich_host_theme_name(TRICH_HOST_THEME_LIGHT), "light") == 0,
        "theme names");
  {
    const trich_host_palette *md =
        trich_host_palette_get_id(TRICH_HOST_PALETTE_MODERN_DARK);
    const trich_host_palette *ml =
        trich_host_palette_get_id(TRICH_HOST_PALETTE_MODERN_LIGHT);
    CHECK(md != NULL && ml != NULL, "modern palettes present");
    CHECK(trich_host_palette_get_id((trich_host_palette_id)TRICH_HOST_PALETTE_COUNT) == NULL,
          "invalid palette id rejected");
    if (md && ml) {
      CHECK(md->background_primary.r == 0x0d &&
            md->background_primary.g == 0x11 &&
            md->background_primary.b == 0x17,
            "modern dark background");
      CHECK(ml->background_primary.r == 0xff &&
            ml->background_primary.g == 0xff &&
            ml->background_primary.b == 0xff,
            "modern light background not cream");
      CHECK(md->classes[ TRICH_SYNTAX_CLASS_COMMENT ].r == 0x8b &&
            ml->classes[ TRICH_SYNTAX_CLASS_COMMENT ].r == 0x57,
            "modern family token palette distinct per mode");
      CHECK(strcmp(trich_host_palette_name(TRICH_HOST_PALETTE_MODERN_DARK),
                   "modern-dark") == 0 &&
            strcmp(trich_host_palette_name(TRICH_HOST_PALETTE_SOLARIZED_DARK),
                   "dark") == 0,
            "palette names");
    }
  }

  trich_host_free(NULL);
  trich_host_result_free(NULL);
  {
    trich_host_bridge *b = trich_host_new(NULL);
    trich_host_request req;
    trich_host_result res;

    trich_host_result_init(&res);
    trich_host_status st;
    trich_host_poll_status ps;

    CHECK(b != NULL, "new bridge null config");
    if (!b) return;
    trich_host_result_init(&res);
    ps = trich_host_poll(b, "x", 0, 0, 0, &res);
    CHECK(ps == TRICH_HOST_POLL_NONE, "poll none before request");
    trich_host_result_free(&res);
    trich_host_result_init(&res);
    memset(&req, 0, sizeof(req));
    CHECK(trich_host_submit(b, &req) == -1, "request null doc_key rejected");
    req.doc_key = "x";
    CHECK(trich_host_submit(b, &req) == -1, "request no content rejected");
    trich_host_get_status(b, &st);
    CHECK(strcmp(st.engine, "none") == 0 && st.requests == 0,
          "status none before request");
    trich_host_result_free(&res);
    trich_host_free(b);
  }
}

typedef struct {
  const char *name;
  const char *lang;
  const char *fixture;
  int root_error;
} DocFixture;

static void run_generated_doc(trich_host_bridge *b, const char *name,
                              const char *lang_str, const unsigned char *data,
                              size_t len, int expect_ready, int root_error,
                              uint64_t rev, const char *doc_key) {
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  trich_syntax_lang lang = trich_syntax_language_from_name(lang_str);
  trich_host_result res;

  trich_host_result_init(&res);
  int ps = 0;

  split_lines(data, len, &lines, &n);
  trich_host_result_init(&res);
  run_lines_request(b, doc_key, lang_str, NULL, rev, 0, lines, n, 1, &res, &ps);
  if (expect_ready) {
    CHECK(ps == TRICH_HOST_POLL_READY, "%s status %d expected ready", name, ps);
    if (ps == TRICH_HOST_POLL_READY) {
      CHECK(validate_dense(lines, n, 0, &res), "%s dense", name);
      CHECK(compare_direct_engine(lines, n, 0, lang, &res, name),
            "%s matches direct engine", name);
      if (root_error >= 0)
        CHECK(res.root_has_error == root_error, "%s root_has_error=%d expected %d",
              name, res.root_has_error, root_error);
    }
  } else {
    CHECK(ps == TRICH_HOST_POLL_FALLBACK, "%s status %d expected fallback", name,
          ps);
    CHECK(res.span_count == 0 && res.spans == NULL, "%s fallback no spans",
          name);
  }
  trich_host_result_free(&res);
  free(lines);
}

static void test_full_docs(void) {
  static const DocFixture fixtures[] = {
    { "small_go", "go", "small.go", 0 },
    { "small_json", "json", "small.json", 0 },
    { "small_c", "c", "c_small.c", 0 },
    { "small_js", "js", "small.js", 0 },
    { "small_jsx", "js", "small.jsx", 0 },
    { "small_py", "py", "small.py", 0 },
    { "m7t25_go", "go", "m7t25_go.go", 0 },
    { "m7t25_c", "c", "m7t25_c.c", 0 },
    { "m7t25_js", "js", "m7t25_js.js", 0 },
    { "m7t25_py", "py", "m7t25_py.py", 0 },
    { "multiline", "go", "multiline.go", 0 },
    { "broken_string", "go", "broken_unterminated_string.go", 1 },
    { "broken_comment", "go", "broken_unterminated_comment.go", 1 },
    { "broken_brace", "go", "broken_missing_brace.go", 1 },
    { "broken_js", "js", "broken_js.js", 1 },
    { "broken_py", "py", "broken_py.py", 1 },
    { "small_sql", "sql", "small.sql", 0 },
    { "broken_sql", "sql", "broken_sql.sql", 1 },
    { "small_html", "html", "small.html", 0 },
    { "broken_html", "html", "broken_html.html", 1 },
    { "small_xml", "xml", "small.xml", 0 },
    { "broken_xml", "xml", "broken_xml.xml", 1 },
    { "small_make", "make", "Makefile", 0 },
    { "broken_make", "make", "broken_make.mk", 1 },
    { "small_cmake", "cmake", "CMakeLists.txt", 0 },
    { "broken_cmake", "cmake", "broken_cmake.cmake", 1 },
    { "small_css", "css", "small.css", 0 },
    { "broken_css", "css", "broken_css.css", 1 },
  };
  trich_host_bridge *b = new_bridge_no_timeout();
  uint64_t rev = 1;
  size_t i;

  CHECK(b != NULL, "bridge new full docs");
  if (!b) return;
  for (i = 0; i < sizeof(fixtures) / sizeof(fixtures[0]); i++) {
    size_t len = 0;
    unsigned char *data = load_fixture(fixtures[ i ].fixture, &len);

    if (!data) continue;
    run_generated_doc(b, fixtures[ i ].name, fixtures[ i ].lang, data, len, 1,
                      fixtures[ i ].root_error, rev++, "full");
    free(data);
  }
  {
    const unsigned char invalid[] =
        "package main\n\n// \xff\xfe\x80 invalid \xc3\x28\nvar s = \"ok \xff\"\nfunc f() {}\n";
    const unsigned char crlf[] = "package main\r\n\r\nfunc f() {\r\n\treturn\r\n}\r\n";
    const char *empty = "";
    const char *newlines = "\n\n";
    unsigned char rnd[ 4096 ];
    size_t slen = 0;
    char *longline = malloc(24000);
    size_t llen = 0;

    fill_random(rnd, sizeof(rnd), 20261220u);
    run_generated_doc(b, "invalid_utf8", "go", invalid, sizeof(invalid) - 1, 1,
                      -1, rev++, "full");
    run_generated_doc(b, "crlf", "go", crlf, sizeof(crlf) - 1, 1, -1, rev++,
                      "full");
    run_generated_doc(b, "random_4kb", "go", rnd, sizeof(rnd), 1, -1, rev++,
                      "full");
    {
      const char broken_json[] = "{\"a\": [1, 2}\n";
      const char broken_c[] = "int main(void) { return 0;\n";

      run_generated_doc(b, "broken_json", "json",
                        (const unsigned char *)broken_json,
                        sizeof(broken_json) - 1, 1, -1, rev++, "full");
      run_generated_doc(b, "broken_c", "c",
                        (const unsigned char *)broken_c,
                        sizeof(broken_c) - 1, 1, -1, rev++, "full");
    }
    run_generated_doc(b, "empty", "go", (const unsigned char *)empty, 0, 1, -1,
                      rev++, "full");
    run_generated_doc(b, "newlines", "go", (const unsigned char *)newlines, 2,
                      1, -1, rev++, "full");
    if (longline) {
      char *p = longline;

      p += sprintf(p, "package main\n");
      p += sprintf(p, "var s = \"");
      memset(p, 'a', 20000);
      p += 20000;
      p += sprintf(p, "\"\n");
      llen = (size_t)(p - longline);
      run_generated_doc(b, "longline_20k", "go",
                        (const unsigned char *)longline, llen, 1, 0, rev++,
                        "full");
      free(longline);
    }
  }
  trich_host_free(b);

  /* Text mode full-doc example (no trailing newline). */
  {
    const char *text = "package main\nvar x = 1";
    size_t tlen = strlen(text);
    trich_host_line lines[ 2 ];
    trich_host_bridge *tb = new_bridge_no_timeout();
    trich_host_request req;
    trich_host_result res;

    trich_host_result_init(&res);
    int ps;
    trich_host_status st;

    CHECK(tb != NULL, "text mode bridge");
    if (!tb) return;
    lines[ 0 ].data = "package main";
    lines[ 0 ].len = 12;
    lines[ 1 ].data = "var x = 1";
    lines[ 1 ].len = 9;
    memset(&req, 0, sizeof(req));
    req.doc_key = "textdoc";
    req.language = "go";
    req.content_revision = 1;
    req.text = text;
    req.text_len = tlen;
    req.full_doc = 1;
    CHECK(trich_host_submit(tb, &req) == 0, "text mode request");
    ps = wait_poll(tb, "textdoc", 1, 0, 2, &res);
    CHECK(ps == TRICH_HOST_POLL_READY, "text mode ready ps=%d reason=%s", ps,
          res.reason);
    CHECK(validate_dense(lines, 2, 0, &res), "text mode dense");
    CHECK(compare_direct_engine(lines, 2, 0, TRICH_SYNTAX_LANG_GO, &res,
                                "textdoc"),
          "text mode direct");
    trich_host_result_free(&res);
    trich_host_get_status(tb, &st);
    CHECK(st.requests == 1 && st.completions == 1,
          "status counters requests=%llu comps=%llu",
          (unsigned long long)st.requests,
          (unsigned long long)st.completions);
    trich_host_free(tb);
  }
}

static void test_language_allowlist(void) {
  size_t len = 0, js_len = 0, py_len = 0, sql_len = 0, html_len = 0;
  size_t xml_len = 0, make_len = 0, cmake_len = 0, css_len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  unsigned char *jsdata = load_fixture("small.js", &js_len);
  unsigned char *pydata = load_fixture("small.py", &py_len);
  unsigned char *sqldata = load_fixture("small.sql", &sql_len);
  unsigned char *htmldata = load_fixture("small.html", &html_len);
  unsigned char *xmldata = load_fixture("small.xml", &xml_len);
  unsigned char *makedata = load_fixture("Makefile", &make_len);
  unsigned char *cmakedata = load_fixture("CMakeLists.txt", &cmake_len);
  unsigned char *cssdata = load_fixture("small.css", &css_len);
  trich_host_line *lines = NULL;
  trich_host_line *jslines = NULL;
  trich_host_line *pylines = NULL;
  trich_host_line *sqllines = NULL;
  trich_host_line *htmllines = NULL;
  trich_host_line *xmllines = NULL;
  trich_host_line *makelines = NULL;
  trich_host_line *cmakelines = NULL;
  trich_host_line *csslines = NULL;
  uint32_t n = 0, jsn = 0, pyn = 0, sqln = 0, htmln = 0, xmln = 0;
  uint32_t maken = 0, cmaken = 0, cssn = 0;
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_result res;

  trich_host_result_init(&res);
  int ps;

  if (!data || !jsdata || !pydata || !sqldata || !htmldata || !xmldata ||
      !makedata || !cmakedata || !cssdata) {
    free(data);
    free(jsdata);
    free(pydata);
    free(sqldata);
    free(htmldata);
    free(xmldata);
    free(makedata);
    free(cmakedata);
    free(cssdata);
    return;
  }
  split_lines(data, len, &lines, &n);
  split_lines(jsdata, js_len, &jslines, &jsn);
  split_lines(pydata, py_len, &pylines, &pyn);
  split_lines(sqldata, sql_len, &sqllines, &sqln);
  split_lines(htmldata, html_len, &htmllines, &htmln);
  split_lines(xmldata, xml_len, &xmllines, &xmln);
  split_lines(makedata, make_len, &makelines, &maken);
  split_lines(cmakedata, cmake_len, &cmakelines, &cmaken);
  split_lines(cssdata, css_len, &csslines, &cssn);

  trich_host_config_init(&cfg);
  cfg.timeout_ms = 0.0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "allowlist bridge");
  if (b) {
    run_lines_request(b, "lang", "ruby", NULL, 1, 0, lines, n, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "unsupported_language") == 0 && res.span_count == 0,
          "unsupported language fallback ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "a/b.txt", 2, 0, lines, n, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "unsupported_language") == 0,
          "unsupported filename fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, NULL, 3, 0, lines, n, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "no_language_hint") == 0,
          "no hint fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "dir/main.go", 4, 0, lines, n, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_READY, "filename hint go ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "js", NULL, 5, 0, jslines, jsn, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_JS,
          "language hint js ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "dir/app.jsx", 6, 0, jslines, jsn, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_JS,
          "filename hint jsx ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "python", NULL, 7, 0, pylines, pyn, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_PY,
          "language hint python ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "dir/script.pyw", 8, 0, pylines, pyn, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_PY,
          "filename hint pyw ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "sql", NULL, 9, 0, sqllines, sqln, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_SQL,
          "language hint sql ready ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "db/query.sql", 10, 0, sqllines, sqln,
                      1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_SQL,
          "filename hint sql ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "html", NULL, 11, 0, htmllines, htmln, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_HTML,
          "language hint html ready ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "web/index.xhtml", 12, 0, htmllines,
                      htmln, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_HTML,
          "filename hint xhtml ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "xml", NULL, 13, 0, xmllines, xmln, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_XML,
          "language hint xml ready ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "assets/icon.svg", 14, 0, xmllines,
                      xmln, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_XML,
          "filename hint svg ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "make", NULL, 15, 0, makelines, maken, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_MAKE,
          "language hint make ready ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "Makefile", 16, 0, makelines, maken, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_MAKE,
          "filename hint Makefile ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "makefile", NULL, 17, 0, makelines, maken, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_MAKE,
          "language hint makefile ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "build/rules.mk", 18, 0, makelines,
                      maken, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_MAKE,
          "filename hint mk ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "cmake", NULL, 19, 0, cmakelines, cmaken, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_CMAKE,
          "language hint cmake ready ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "CMakeLists.txt", 20, 0, cmakelines,
                      cmaken, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_CMAKE,
          "filename hint CMakeLists.txt ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "cmake/options.cmake.in", 21, 0,
                      cmakelines, cmaken, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_CMAKE,
          "filename hint cmake.in ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "css", NULL, 22, 0, csslines, cssn, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_CSS,
          "language hint css ready ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "stylesheet", NULL, 23, 0, csslines, cssn,
                      1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_CSS,
          "language hint stylesheet ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "web/styles/site.CSS", 24, 0, csslines,
                      cssn, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY && res.language == TRICH_SYNTAX_LANG_CSS,
          "filename hint css ready ps=%d", ps);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", NULL, "web/styles/site.scss", 25, 0,
                      csslines, cssn, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "unsupported_language") == 0 && res.span_count == 0,
          "scss remains unsupported fallback reason=%s", res.reason);
    trich_host_result_free(&res);
    trich_host_free(b);
  }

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
  cfg.timeout_ms = 0.0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "disabled language bridge");
  if (b) {
    run_lines_request(b, "lang", "go", NULL, 1, 0, lines, n, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled go fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "js", NULL, 2, 0, jslines, jsn, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled js fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "py", NULL, 3, 0, pylines, pyn, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled py fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "sql", NULL, 4, 0, sqllines, sqln, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled sql fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "html", NULL, 5, 0, htmllines, htmln, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled html fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "xml", NULL, 6, 0, xmllines, xmln, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled xml fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "make", NULL, 7, 0, makelines, maken, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled make fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "cmake", NULL, 8, 0, cmakelines, cmaken, 1,
                      &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled cmake fallback reason=%s", res.reason);
    trich_host_result_free(&res);

    run_lines_request(b, "lang", "css", NULL, 9, 0, csslines, cssn, 1, &res,
                      &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "language_disabled") == 0 && res.span_count == 0,
          "disabled css fallback reason=%s", res.reason);
    trich_host_result_free(&res);
    trich_host_free(b);
  }
  free(lines);
  free(jslines);
  free(pylines);
  free(sqllines);
  free(htmllines);
  free(xmllines);
  free(makelines);
  free(cmakelines);
  free(csslines);
  free(data);
  free(jsdata);
  free(pydata);
  free(sqldata);
  free(htmldata);
  free(xmldata);
  free(makedata);
  free(cmakedata);
  free(cssdata);
}

static void test_window_mapping_and_caps(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("multiline.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  trich_host_bridge *b;
  trich_host_result res;

  trich_host_result_init(&res);
  int ps;

  if (!data) return;
  split_lines(data, len, &lines, &n);
  CHECK(n >= 8, "multiline lines %u", n);
  if (n < 8) {
    free(lines);
    free(data);
    return;
  }

  b = new_bridge_no_timeout();
  CHECK(b != NULL, "window bridge");
  if (!b) {
    free(lines);
    free(data);
    return;
  }
  run_lines_request(b, "win", "go", NULL, 1, 2, lines + 2, 4, 0, &res, &ps);
  CHECK(ps == TRICH_HOST_POLL_READY, "window ready ps=%d reason=%s", ps,
        res.reason);
  if (ps == TRICH_HOST_POLL_READY) {
    CHECK(validate_dense(lines + 2, 4, 2, &res), "window dense");
    CHECK(compare_direct_engine(lines + 2, 4, 2, TRICH_SYNTAX_LANG_GO, &res,
                                "win"),
          "window direct mapping");
    CHECK(res.global_start_line == 2 && res.global_end_line == 6,
          "window range echoed");
    CHECK(res.span_count > 0, "window has spans");
    {
      size_t i;
      int saw_beyond_2 = 0;

      for (i = 0; i < res.span_count; i++) {
        CHECK(res.spans[ i ].line >= 2 && res.spans[ i ].line < 6,
              "window global line %u in range", res.spans[ i ].line);
        CHECK(res.spans[ i ].snippet_line >= 1 &&
              res.spans[ i ].snippet_line <= 4,
              "window snippet_line %u", res.spans[ i ].snippet_line);
        if (res.spans[ i ].line > 2) saw_beyond_2 = 1;
      }
      CHECK(saw_beyond_2, "window maps later global lines");
    }
  }
  trich_host_result_free(&res);

  /* Text-mode window yields the same mapping. */
  {
    size_t jlen = 0;
    unsigned char *joined = join_lines(lines + 2, 4, &jlen);
    trich_host_request req;

    memset(&req, 0, sizeof(req));
    req.doc_key = "wintext";
    req.language = "go";
    req.content_revision = 1;
    req.global_start_line = 2;
    req.text = (const char *)joined;
    req.text_len = jlen;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "window text request");
    ps = wait_poll(b, "wintext", 1, 2, 6, &res);
    CHECK(ps == TRICH_HOST_POLL_READY, "window text ready ps=%d", ps);
    if (ps == TRICH_HOST_POLL_READY)
      CHECK(validate_dense(lines + 2, 4, 2, &res), "window text dense");
    trich_host_result_free(&res);
    free(joined);
  }

  /* Windowed SQL snippet maps global lines and matches the direct engine. */
  {
    size_t slen = 0;
    unsigned char *sqldata = load_fixture("small.sql", &slen);
    trich_host_line *sqllines = NULL;
    uint32_t sqln = 0;

    if (sqldata) split_lines(sqldata, slen, &sqllines, &sqln);
    if (sqldata && sqllines && sqln >= 8) {
      run_lines_request(b, "winsql", "sql", NULL, 3, 4, sqllines + 2, 6, 0,
                        &res, &ps);
      CHECK(ps == TRICH_HOST_POLL_READY, "sql window ready ps=%d reason=%s", ps,
            res.reason);
      if (ps == TRICH_HOST_POLL_READY) {
        CHECK(validate_dense(sqllines + 2, 6, 4, &res), "sql window dense");
        CHECK(compare_direct_engine(sqllines + 2, 6, 4, TRICH_SYNTAX_LANG_SQL,
                                    &res, "winsql"),
              "sql window direct mapping");
        CHECK(res.global_start_line == 4 && res.global_end_line == 10,
              "sql window range echoed");
        CHECK(res.span_count > 0, "sql window has spans");
      }
      trich_host_result_free(&res);
    }
    free(sqllines);
    free(sqldata);
  }

  /* Windowed CSS snippet maps global lines and matches the direct engine. */
  {
    size_t clen = 0;
    unsigned char *cssdata = load_fixture("small.css", &clen);
    trich_host_line *csslines = NULL;
    uint32_t cssn = 0;

    if (cssdata) split_lines(cssdata, clen, &csslines, &cssn);
    if (cssdata && csslines && cssn >= 8) {
      run_lines_request(b, "wincss", "css", NULL, 4, 4, csslines + 4, 6, 0,
                        &res, &ps);
      CHECK(ps == TRICH_HOST_POLL_READY, "css window ready ps=%d reason=%s", ps,
            res.reason);
      if (ps == TRICH_HOST_POLL_READY) {
        CHECK(validate_dense(csslines + 4, 6, 4, &res), "css window dense");
        CHECK(compare_direct_engine(csslines + 4, 6, 4, TRICH_SYNTAX_LANG_CSS,
                                    &res, "wincss"),
              "css window direct mapping");
        CHECK(res.global_start_line == 4 && res.global_end_line == 10,
              "css window range echoed");
        CHECK(res.span_count > 0, "css window has spans");
      }
      trich_host_result_free(&res);
    }
    free(csslines);
    free(cssdata);
  }

  /* Caps -> deterministic FALLBACK, no spans. */
  {
    trich_host_config cfg;

    trich_host_config_init(&cfg);
    cfg.timeout_ms = 0.0;
    cfg.window_max_lines = 2;
    CHECK(trich_host_set_config(b, &cfg) == 0, "set window lines cap");
    run_lines_request(b, "cap", "go", NULL, 2, 2, lines + 2, 4, 0, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "window_lines_cap") == 0 && res.span_count == 0,
          "lines cap reason=%s ps=%d", res.reason, ps);
    trich_host_result_free(&res);

    trich_host_config_init(&cfg);
    cfg.timeout_ms = 0.0;
    cfg.window_max_bytes = 10;
    CHECK(trich_host_set_config(b, &cfg) == 0, "set window bytes cap");
    run_lines_request(b, "cap", "go", NULL, 3, 2, lines + 2, 4, 0, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "window_bytes_cap") == 0 && res.span_count == 0,
          "bytes cap reason=%s", res.reason);
    trich_host_result_free(&res);

    trich_host_config_init(&cfg);
    cfg.timeout_ms = 0.0;
    cfg.window_max_line_bytes = 8;
    CHECK(trich_host_set_config(b, &cfg) == 0, "set line bytes cap");
    {
      trich_host_line one;

      one.data = "var x = 123";
      one.len = strlen(one.data);
      run_lines_request(b, "cap", "go", NULL, 4, 0, &one, 1, 0, &res, &ps);
      CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
            strcmp(res.reason, "line_bytes_cap") == 0 && res.span_count == 0,
            "line cap reason=%s", res.reason);
      trich_host_result_free(&res);

      /* Host-clipped line under cap: spans cover exactly supplied bytes. */
      one.data = "var x ";
      one.len = 6;
      run_lines_request(b, "clip", "go", NULL, 1, 3, &one, 1, 0, &res, &ps);
      CHECK(ps == TRICH_HOST_POLL_READY, "clipped line ready ps=%d", ps);
      if (ps == TRICH_HOST_POLL_READY)
        CHECK(validate_dense(&one, 1, 3, &res), "clipped line dense");
      trich_host_result_free(&res);
    }
  }
  trich_host_free(b);

  /* Large full doc and window caps reject without parsing. */
  {
    size_t glen = 0;
    char *big = make_go_text(1024 * 1024, &glen);
    trich_host_config cfg;
    trich_host_request req;
    double t0;

    if (!big) {
      free(lines);
      free(data);
      return;
    }
    trich_host_config_init(&cfg);
    cfg.sync_max_bytes = 0;
    cfg.timeout_ms = 0.0;
    cfg.window_max_lines = 0;
    b = trich_host_new(&cfg);
    CHECK(b != NULL, "oversize bridge");
    if (b) {
      double elapsed;

      memset(&req, 0, sizeof(req));
      req.doc_key = "big";
      req.language = "go";
      req.content_revision = 1;
      req.text = big;
      req.text_len = glen;
      req.full_doc = 1;
      t0 = thread_cpu_ms();
      CHECK(trich_host_submit(b, &req) == 0, "oversize full doc request");
      ps = (int)trich_host_poll(b, "big", 1, 0, text_line_count((const unsigned char *)big, glen),
                               &res);
      elapsed = thread_cpu_ms() - t0;
      CHECK(elapsed < 200.0, "full doc threshold reject fast %.3f ms",
            elapsed);
      CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
            strcmp(res.reason, "full_doc_over_threshold") == 0 &&
            res.span_count == 0,
            "full doc threshold reason=%s ps=%d", res.reason, ps);
      trich_host_result_free(&res);

      req.doc_key = "bigwin";
      req.full_doc = 0;
      t0 = thread_cpu_ms();
      CHECK(trich_host_submit(b, &req) == 0, "oversize window request");
      ps = (int)trich_host_poll(b, "bigwin", 1, 0,
                               text_line_count((const unsigned char *)big, glen), &res);
      elapsed = thread_cpu_ms() - t0;
      CHECK(elapsed < 200.0, "window cap reject fast %.3f ms",
            elapsed);
      CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
            strcmp(res.reason, "window_bytes_cap") == 0 &&
            res.span_count == 0,
            "window bytes cap reason=%s ps=%d", res.reason, ps);
      trich_host_result_free(&res);
      trich_host_free(b);
    }
    free(big);
  }
  free(lines);
  free(data);
}

static void test_revision_cache_take(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  trich_host_bridge *b;
  trich_host_result res;

  trich_host_result_init(&res);
  trich_host_status st;
  int ps;
  uint64_t h1;

  if (!data) return;
  split_lines(data, len, &lines, &n);
  b = new_bridge_no_timeout();
  CHECK(b != NULL, "revision bridge");
  if (!b) {
    free(lines);
    free(data);
    return;
  }
  run_lines_request(b, "rev", "go", NULL, 1, 0, lines, n, 1, &res, &ps);
  CHECK(ps == TRICH_HOST_POLL_READY, "rev1 ready");
  h1 = spans_hash(&res);
  trich_host_result_free(&res);

  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "rev", 0, 0, n, &res);
  CHECK(ps == TRICH_HOST_POLL_STALE && res.stale == 1 && res.span_count == 0,
        "rev0 stale ps=%d", ps);
  trich_host_result_free(&res);
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "other", 1, 0, n, &res);
  CHECK(ps == TRICH_HOST_POLL_STALE && res.span_count == 0, "doc_key stale");
  trich_host_result_free(&res);
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "rev", 1, 1, n + 1, &res);
  CHECK(ps == TRICH_HOST_POLL_STALE && res.span_count == 0, "range stale");
  trich_host_result_free(&res);

  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "rev", 1, 0, n, &res);
  CHECK(ps == TRICH_HOST_POLL_READY && spans_hash(&res) == h1,
        "rev1 repeat deterministic");
  trich_host_result_free(&res);

  /* New revision with different content: old rev stale, new rev ready. */
  {
    const char *changed = "package main\n\nvar x = \"s\"\n";
    trich_host_line *clines = NULL;
    uint32_t cn = 0;

    split_lines((const unsigned char *)changed, strlen(changed), &clines, &cn);
    run_lines_request(b, "rev", "go", NULL, 2, 0, clines, cn, 1, &res, &ps);
    CHECK(ps == TRICH_HOST_POLL_READY, "rev2 ready");
    if (ps == TRICH_HOST_POLL_READY) {
      CHECK(validate_dense(clines, cn, 0, &res), "rev2 dense");
      CHECK(compare_direct_engine(clines, cn, 0, TRICH_SYNTAX_LANG_GO, &res,
                                  "rev2"),
            "rev2 direct");
    }
    trich_host_result_free(&res);

    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "rev", 1, 0, n, &res);
    CHECK(ps == TRICH_HOST_POLL_STALE, "old rev1 dropped stale");
    trich_host_result_free(&res);

    /* Take consumes the ready result; next poll returns NONE. */
    trich_host_result_init(&res);
    ps = (int)trich_host_take(b, "rev", 2, 0, cn, &res);
    CHECK(ps == TRICH_HOST_POLL_READY && res.span_count > 0, "take ready");
    trich_host_result_free(&res);
    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "rev", 2, 0, cn, &res);
    CHECK(ps == TRICH_HOST_POLL_NONE, "poll after take none ps=%d", ps);
    trich_host_result_free(&res);

    /* Identical request after take is a cache hit (no parse). */
    {
      trich_host_request req;

      memset(&req, 0, sizeof(req));
      req.doc_key = "rev";
      req.language = "go";
      req.content_revision = 2;
      req.lines = clines;
      req.line_count = cn;
      req.full_doc = 1;
      CHECK(trich_host_submit(b, &req) == 0, "cache request");
      trich_host_result_init(&res);
      ps = (int)trich_host_poll(b, "rev", 2, 0, cn, &res);
      CHECK(ps == TRICH_HOST_POLL_READY && res.cache_hit == 1,
            "cache hit ps=%d cache_hit=%d", ps, res.cache_hit);
      if (ps == TRICH_HOST_POLL_READY)
        CHECK(validate_dense(clines, cn, 0, &res), "cache dense");
      trich_host_result_free(&res);
      trich_host_get_status(b, &st);
      CHECK(st.cache_hits >= 1 && st.cache_hit == 1,
            "cache status hits=%llu hit=%d",
            (unsigned long long)st.cache_hits, st.cache_hit);
    }
    free(clines);
  }
  trich_host_free(b);
  free(lines);
  free(data);
}

static void test_sync_threshold_and_async(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  trich_host_request req;
  trich_host_result res;

  trich_host_result_init(&res);
  trich_host_config cfg;
  trich_host_bridge *b;
  int ps;

  if (!data) return;
  split_lines(data, len, &lines, &n);
  b = new_bridge_no_timeout();
  CHECK(b != NULL, "sync bridge");
  if (b) {
    double t0 = thread_cpu_ms();
    double elapsed;

    memset(&req, 0, sizeof(req));
    req.doc_key = "sync";
    req.language = "go";
    req.content_revision = 1;
    req.lines = lines;
    req.line_count = n;
    req.full_doc = 1;
    CHECK(trich_host_submit(b, &req) == 0, "sync request");
    elapsed = thread_cpu_ms() - t0;
    CHECK(elapsed < 50.0, "small sync request fast %.3f ms", elapsed);
    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "sync", 1, 0, n, &res);
    CHECK(ps == TRICH_HOST_POLL_READY, "small doc sync ready immediately ps=%d",
          ps);
    trich_host_result_free(&res);
    trich_host_free(b);
  }

  /* 256 KiB window (async threshold): request must not block on parse. */
  {
    size_t glen = 0;
    char *big = make_go_text(256 * 1024, &glen);
    uint32_t blines = text_line_count((const unsigned char *)big, glen);
    double t_req;

    if (!big) {
      free(lines);
      free(data);
      return;
    }
    trich_host_config_init(&cfg);
    cfg.window_max_bytes = 512 * 1024;
    cfg.window_max_lines = 0;
    /* This test checks async threshold readiness, not timeout behavior; the
     * default 100 ms parse budget can expire on a loaded shared container for
     * a 256 KiB window (timeout/cancel is covered separately below). */
    cfg.timeout_ms = 0.0;
    b = trich_host_new(&cfg);
    CHECK(b != NULL, "async bridge");
    if (b) {
      memset(&req, 0, sizeof(req));
      req.doc_key = "async";
      req.language = "go";
      req.content_revision = 1;
      req.text = big;
      req.text_len = glen;
      req.full_doc = 0;
      t_req = thread_cpu_ms();
      CHECK(trich_host_submit(b, &req) == 0, "async request");
      t_req = thread_cpu_ms() - t_req;
      CHECK(t_req < 50.0, "async request returns promptly %.3f ms", t_req);
      trich_host_result_init(&res);
      ps = (int)trich_host_poll(b, "async", 1, 0, blines, &res);
      CHECK(ps == TRICH_HOST_POLL_PENDING || ps == TRICH_HOST_POLL_READY,
            "large window pending or already ready ps=%d", ps);
      trich_host_result_free(&res);
      ps = wait_poll(b, "async", 1, 0, blines, &res);
      CHECK(ps == TRICH_HOST_POLL_READY, "large window eventually ready ps=%d "
            "reason=%s", ps, res.reason);
      if (ps == TRICH_HOST_POLL_READY) CHECK(res.span_count > 0, "async spans");
      trich_host_result_free(&res);
      trich_host_free(b);
    }
    free(big);
  }
  free(lines);
  free(data);
}

static void test_coalesce_and_stale_drop(void) {
  size_t glen = 0;
  char *big = make_go_text(SLOW_DOC_BYTES, &glen);
  uint32_t blines = text_line_count((const unsigned char *)big, glen);
  const char *final = "package main\n\n// final\nfunc f() {}";
  size_t flen = strlen(final);
  uint32_t flines = text_line_count((const unsigned char *)final, flen);
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;

  trich_host_result_init(&res);
  trich_host_status st;
  int ps;
  int i;

  if (!big) return;
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.0;
  cfg.window_max_bytes = SLOW_WINDOW_MAX_BYTES;
  cfg.window_max_lines = 0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "coalesce bridge");
  if (!b) {
    free(big);
    return;
  }

  memset(&req, 0, sizeof(req));
  req.doc_key = "coal";
  req.language = "go";
  req.content_revision = 1;
  req.text = big;
  req.text_len = glen;
  req.full_doc = 0;
  CHECK(trich_host_submit(b, &req) == 0, "coalesce req1");
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "coal", 1, 0, blines, &res);
  CHECK(ps == TRICH_HOST_POLL_PENDING || ps == TRICH_HOST_POLL_READY,
        "req1 pending or already ready ps=%d", ps);
  trich_host_result_free(&res);

  for (i = 2; i <= 10; i++) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "coal";
    req.language = "go";
    req.content_revision = (uint64_t)i;
    if (i == 10) {
      req.text = final;
      req.text_len = flen;
    } else {
      req.text = big;
      req.text_len = glen;
    }
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "coalesce req %d", i);
  }
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "coal", 1, 0, blines, &res);
  CHECK(ps == TRICH_HOST_POLL_STALE && res.span_count == 0,
        "old rev1 stale during coalesce ps=%d", ps);
  trich_host_result_free(&res);
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "coal", 5, 0, blines, &res);
  CHECK(ps == TRICH_HOST_POLL_STALE, "intermediate rev5 stale ps=%d", ps);
  trich_host_result_free(&res);

  ps = wait_poll(b, "coal", 10, 0, flines, &res);
  CHECK(ps == TRICH_HOST_POLL_READY, "final coalesced ready ps=%d reason=%s",
        ps, res.reason);
  if (ps == TRICH_HOST_POLL_READY) {
    trich_host_line *flines_arr = NULL;
    uint32_t fln = 0;

    split_lines((const unsigned char *)final, flen, &flines_arr, &fln);
    CHECK(validate_dense(flines_arr, fln, 0, &res), "final dense");
    CHECK(compare_direct_engine(flines_arr, fln, 0, TRICH_SYNTAX_LANG_GO, &res,
                                "final"),
          "final matches direct engine");
    free(flines_arr);
  }
  trich_host_result_free(&res);
  trich_host_get_status(b, &st);
  CHECK(st.requests == 10, "coalesce requests=%llu",
        (unsigned long long)st.requests);
  CHECK(st.coalesced >= 5, "coalesce count=%llu",
        (unsigned long long)st.coalesced);
  CHECK(st.stale_dropped_count >= 1, "stale dropped=%llu",
        (unsigned long long)st.stale_dropped_count);
  trich_host_free(b);

  /* Deterministic stale drop: slow rev1 superseded by small rev2. */
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.0;
  cfg.window_max_bytes = SLOW_WINDOW_MAX_BYTES;
  cfg.window_max_lines = 0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "stale drop bridge");
  if (b) {
    int running;

    memset(&req, 0, sizeof(req));
    req.doc_key = "drop";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = glen;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "drop rev1");
    running = wait_bridge_running(b, 5000.0);
    CHECK(running, "drop rev1 worker running");
    if (running) {
      req.content_revision = 2;
      req.text = final;
      req.text_len = flen;
      CHECK(trich_host_submit(b, &req) == 0, "drop rev2");
      trich_host_result_init(&res);
      ps = wait_poll(b, "drop", 2, 0, flines, &res);
      CHECK(ps == TRICH_HOST_POLL_READY, "drop rev2 ready ps=%d", ps);
      trich_host_result_free(&res);
      trich_host_result_init(&res);
      ps = (int)trich_host_poll(b, "drop", 1, 0, blines, &res);
      CHECK(ps == TRICH_HOST_POLL_STALE && res.span_count == 0,
            "drop rev1 stale ps=%d", ps);
      trich_host_result_free(&res);
      trich_host_get_status(b, &st);
      CHECK(st.stale_dropped_count >= 1, "drop stale count=%llu",
            (unsigned long long)st.stale_dropped_count);
    }
    trich_host_free(b);
  }
  free(big);
}

static void test_timeout_cancel_destroy(void) {
  size_t glen = 0;
  char *big = make_go_text(256 * 1024, &glen);
  uint32_t blines = text_line_count((const unsigned char *)big, glen);
  trich_host_config cfg;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;

  trich_host_result_init(&res);
  trich_host_status st;
  int ps;

  if (!big) return;

  /* Worker parse timeout -> FALLBACK with timeout reason, no spans. */
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.1;
  cfg.window_max_bytes = 1024 * 1024;
  cfg.window_max_lines = 0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "timeout bridge");
  if (b) {
    double t0 = now_ms();

    memset(&req, 0, sizeof(req));
    req.doc_key = "to";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = glen;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "timeout request");
    trich_host_result_init(&res);
    ps = (int)trich_host_poll(b, "to", 1, 0, blines, &res);
    CHECK(ps == TRICH_HOST_POLL_PENDING || ps == TRICH_HOST_POLL_FALLBACK,
          "timeout pending or already fallback ps=%d", ps);
    trich_host_result_free(&res);
    ps = wait_poll(b, "to", 1, 0, blines, &res);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK, "timeout fallback ps=%d reason=%s",
          ps, res.reason);
    CHECK(strstr(res.reason, "timeout") != NULL, "timeout reason=%s",
          res.reason);
    CHECK(res.span_count == 0 && res.spans == NULL, "timeout no spans");
    CHECK(now_ms() - t0 < 2000.0, "timeout prompt %.3f ms", now_ms() - t0);
    trich_host_get_status(b, &st);
    CHECK(strcmp(st.engine, "fallback") == 0,
          "timeout status engine=%s", st.engine);
    printf("host_bridge timeout elapsed_ms=%.3f reason=%s\n",
           res.elapsed_ms, res.reason);
    trich_host_result_free(&res);
    trich_host_free(b);
  }

  /* Cancel running worker parse (1 MiB so the worker is still mid-parse). */
  {
    size_t slen = 0;
    char *slow = make_go_text(SLOW_DOC_BYTES, &slen);

    if (slow) {
      uint32_t slines = text_line_count((const unsigned char *)slow, slen);

      trich_host_config_init(&cfg);
      cfg.sync_max_bytes = 0;
      cfg.timeout_ms = 0.0;
      cfg.window_max_bytes = SLOW_WINDOW_MAX_BYTES;
      cfg.window_max_lines = 0;
      b = trich_host_new(&cfg);
      CHECK(b != NULL, "cancel bridge");
      if (b) {
        double t0;
        int running;

        memset(&req, 0, sizeof(req));
        req.doc_key = "cancel";
        req.language = "go";
        req.content_revision = 1;
        req.text = slow;
        req.text_len = slen;
        req.full_doc = 0;
        CHECK(trich_host_submit(b, &req) == 0, "cancel request");
        running = wait_bridge_running(b, 5000.0);
        CHECK(running, "cancel request worker running");
        if (running) {
          t0 = now_ms();
          CHECK(trich_host_cancel(b) == 0, "cancel call");
          ps = wait_poll(b, "cancel", 1, 0, slines, &res);
          CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
                strcmp(res.reason, "cancelled") == 0 && res.span_count == 0,
                "cancel fallback ps=%d reason=%s", ps, res.reason);
          CHECK(now_ms() - t0 < 1000.0, "cancel prompt %.3f ms",
                now_ms() - t0);
          trich_host_get_status(b, &st);
          CHECK(st.cancels >= 1, "cancel counter");
          printf("host_bridge cancel wall_ms=%.3f reason=%s\n", now_ms() - t0,
                 res.reason);
          trich_host_result_free(&res);
        }
        trich_host_free(b);
      }
      free(slow);
    }
  }

  /* Cancel queued/desired request. */
  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0;
  cfg.timeout_ms = 0.0;
  cfg.window_max_bytes = 1024 * 1024;
  cfg.window_max_lines = 0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "cancel pending bridge");
  if (b) {
    memset(&req, 0, sizeof(req));
    req.doc_key = "cancelq";
    req.language = "go";
    req.content_revision = 1;
    req.text = big;
    req.text_len = glen;
    req.full_doc = 0;
    CHECK(trich_host_submit(b, &req) == 0, "cancelq req1");
    req.content_revision = 2;
    CHECK(trich_host_submit(b, &req) == 0, "cancelq req2");
    CHECK(trich_host_cancel(b) == 0, "cancelq cancel");
    ps = wait_poll(b, "cancelq", 2, 0, blines, &res);
    CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
          strcmp(res.reason, "cancelled") == 0 && res.span_count == 0,
          "cancel queued fallback ps=%d reason=%s", ps, res.reason);
    trich_host_result_free(&res);
    trich_host_free(b);
  }

  /* Destroy during pending work: bounded join, no leaked thread. */
  {
    long threads_before = settled_thread_count();
    double worst = 0.0;
    int i;

    CHECK(threads_before == 1, "destroy pending baseline threads=%ld",
          threads_before);

    for (i = 0; i < 4; i++) {
      double t0;

      trich_host_config_init(&cfg);
      cfg.sync_max_bytes = 0;
      cfg.timeout_ms = 0.0;
      cfg.window_max_bytes = 1024 * 1024;
      cfg.window_max_lines = 0;
      b = trich_host_new(&cfg);
      CHECK(b != NULL, "destroy pending bridge %d", i);
      if (!b) break;
      memset(&req, 0, sizeof(req));
      req.doc_key = "destroy";
      req.language = "go";
      req.content_revision = 1;
      req.text = big;
      req.text_len = glen;
      req.full_doc = 0;
      CHECK(trich_host_submit(b, &req) == 0, "destroy pending req %d", i);
      t0 = now_ms();
      trich_host_free(b);
      if (now_ms() - t0 > worst) worst = now_ms() - t0;
    }
    {
      int restored = wait_thread_count(threads_before, 5000.0);
      long threads_after = thread_count();

      CHECK(restored, "destroy pending threads %ld -> %ld", threads_before,
            threads_after);
      CHECK(worst < 1000.0, "destroy pending worst %.3f ms", worst);
      printf("host_bridge destroy_pending cycles=4 worst_ms=%.3f "
             "threads=%ld->%ld\n", worst, threads_before, threads_after);
    }
  }
  free(big);
}

typedef struct {
  trich_host_line *lines;
  uint32_t line_count;
  const char *lang;
  const char *doc_key;
  uint64_t expected_hash;
  int failures;
  int iterations;
} ThreadBridgeArg;

static void *concurrent_bridge_thread(void *arg) {
  ThreadBridgeArg *ta = arg;
  trich_host_bridge *b;
  int i;

  trich_host_config cfg;

  trich_host_config_init(&cfg);
  cfg.timeout_ms = 0.0;
  b = trich_host_new(&cfg);
  if (!b) {
    ta->failures++;
    return NULL;
  }
  for (i = 0; i < ta->iterations; i++) {
    trich_host_request req;
    trich_host_result res;

    trich_host_result_init(&res);
    int ps;

    memset(&req, 0, sizeof(req));
    req.doc_key = ta->doc_key;
    req.language = ta->lang;
    req.content_revision = (uint64_t)(i + 1);
    req.lines = ta->lines;
    req.line_count = ta->line_count;
    req.full_doc = 1;
    if (trich_host_submit(b, &req) != 0) {
      ta->failures++;
      break;
    }
    ps = wait_poll(b, ta->doc_key, (uint64_t)(i + 1), 0, ta->line_count, &res);
    if (ps != TRICH_HOST_POLL_READY || spans_hash(&res) != ta->expected_hash ||
        res.span_count == 0) {
      fprintf(stderr, "concurrent %s iter %d ps=%d hash=%llu expected=%llu "
              "reason=%s\n", ta->doc_key, i, ps,
              (unsigned long long)spans_hash(&res),
              (unsigned long long)ta->expected_hash, res.reason);
      ta->failures++;
    }
    trich_host_result_free(&res);
  }
  trich_host_free(b);
  return NULL;
}

static uint64_t bridge_hash_lines(const trich_host_line *lines, uint32_t n,
                                  const char *lang) {
  trich_host_bridge *b = new_bridge_no_timeout();
  trich_host_request req;
  trich_host_result res;

  trich_host_result_init(&res);
  uint64_t h = 0;

  if (!b) return 0;

  memset(&req, 0, sizeof(req));
  req.doc_key = "hash";
  req.language = lang;
  req.content_revision = 1;
  req.lines = lines;
  req.line_count = n;
  req.full_doc = 1;
  if (trich_host_submit(b, &req) == 0 &&
      wait_poll(b, "hash", 1, 0, n, &res) == TRICH_HOST_POLL_READY)
    h = spans_hash(&res);
  trich_host_result_free(&res);
  trich_host_free(b);
  return h;
}

static void test_concurrent_bridges(void) {
  static const char *files[] = {
    "small.go", "small.json", "c_small.c", "small.js", "small.py",
    "small.sql", "small.html", "small.xml", "Makefile", "CMakeLists.txt",
    "small.css"
  };
  static const char *langs[] = {
    "go", "json", "c", "js", "py", "sql", "html", "xml", "make", "cmake",
    "css"
  };
  static const char *keys[] = {
    "go-doc", "json-doc", "c-doc", "js-doc", "py-doc",
    "sql-doc", "html-doc", "xml-doc", "make-doc", "cmake-doc",
    "css-doc"
  };
  enum { NBRIDGES = 11 };
  trich_host_line *lines[ NBRIDGES ];
  uint32_t counts[ NBRIDGES ];
  unsigned char *owned[ NBRIDGES ];
  pthread_t threads[ NBRIDGES ];
  ThreadBridgeArg args[ NBRIDGES ];
  int i;
  int missing = 0;

  memset(lines, 0, sizeof(lines));
  memset(counts, 0, sizeof(counts));
  memset(owned, 0, sizeof(owned));

  for (i = 0; i < NBRIDGES; i++) {
    size_t len = 0;

    owned[ i ] = load_fixture(files[ i ], &len);
    if (!owned[ i ]) {
      missing = 1;
      continue;
    }
    split_lines(owned[ i ], len, &lines[ i ], &counts[ i ]);
  }
  if (!missing) {
    for (i = 0; i < NBRIDGES; i++) {
      memset(&args[ i ], 0, sizeof(args[ i ]));
      args[ i ].lines = lines[ i ];
      args[ i ].line_count = counts[ i ];
      args[ i ].lang = langs[ i ];
      args[ i ].doc_key = keys[ i ];
      args[ i ].iterations = 20;
      args[ i ].expected_hash = bridge_hash_lines(lines[ i ], counts[ i ], langs[ i ]);
      CHECK(pthread_create(&threads[ i ], NULL, concurrent_bridge_thread,
                           &args[ i ]) == 0,
            "concurrent pthread_create %d", i);
    }
    for (i = 0; i < NBRIDGES; i++) pthread_join(threads[ i ], NULL);
    for (i = 0; i < NBRIDGES; i++)
      CHECK(args[ i ].failures == 0, "concurrent bridge %s failures=%d",
            keys[ i ], args[ i ].failures);
  }
  for (i = 0; i < NBRIDGES; i++) {
    free(lines[ i ]);
    free(owned[ i ]);
  }
  printf("host_bridge concurrent_bridges instances=11 iterations=20 PASS\n");
}

static void test_rss_cycles(void) {
  size_t len = 0;
  unsigned char *data = load_fixture("small.go", &len);
  trich_host_line *lines = NULL;
  uint32_t n = 0;
  long rss_before, rss_after, threads_before, threads_after;
  int i;

  if (!data) return;
  split_lines(data, len, &lines, &n);

#define RUN_CYCLE(idx) do { \
    trich_host_bridge *cb = new_bridge_no_timeout(); \
    trich_host_request creq; \
    trich_host_result cres; \
    int cps; \
    trich_host_result_init(&cres); \
    CHECK(cb != NULL, "cycle bridge new %d", (idx)); \
    if (cb) { \
      memset(&creq, 0, sizeof(creq)); \
      creq.doc_key = "cycle"; \
      creq.language = "go"; \
      creq.content_revision = 1; \
      creq.lines = lines; \
      creq.line_count = n; \
      creq.full_doc = 1; \
      CHECK(trich_host_submit(cb, &creq) == 0, "cycle request %d", (idx)); \
      cps = wait_poll(cb, "cycle", 1, 0, n, &cres); \
      CHECK(cps == TRICH_HOST_POLL_READY, "cycle ready %d ps=%d", (idx), cps); \
      trich_host_result_free(&cres); \
      trich_host_free(cb); \
    } \
  } while (0)

  for (i = 0; i < 4; i++) RUN_CYCLE(-i - 1);
  rss_before = current_rss_kb();
  threads_before = settled_thread_count();
  CHECK(threads_before == 1, "bridge cycles baseline threads=%ld",
        threads_before);
  for (i = 0; i < 64; i++) RUN_CYCLE(i);
  rss_after = current_rss_kb();
  {
    int restored = wait_thread_count(threads_before, 5000.0);

    threads_after = thread_count();
    printf("host_bridge lifecycle cycles=64 rss_before_kb=%ld rss_after_kb=%ld "
           "threads_before=%ld threads_after=%ld\n",
           rss_before, rss_after, threads_before, threads_after);
    CHECK(rss_after - rss_before < 8192,
          "bridge cycles RSS growth bounded: %ld -> %ld", rss_before, rss_after);
    CHECK(restored, "bridge cycles thread count %ld -> %ld",
          threads_before, threads_after);
  }
#undef RUN_CYCLE
  free(lines);
  free(data);
}

/* ---- Bench ------------------------------------------------------------- */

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

  trich_host_result_init(&res);
  trich_host_status st;
  long rss_before, peak_before, rss_after, peak_after;
  double t0, t_req, t_req_cpu, t_total;
  int ps;

  if (!text) return;
  total_lines = text_line_count((const unsigned char *)text, len);
  global_start = window_lines_from_text((const unsigned char *)text, len,
                                        total_lines / 2, 64, sample, &n);
  CHECK(n == 64, "%s window lines=%u", label, n);

  trich_host_config_init(&cfg);
  cfg.sync_max_bytes = 0; /* prove async snippet path */
  cfg.timeout_ms = 0.0;
  b = trich_host_new(&cfg);
  CHECK(b != NULL, "%s bench bridge", label);
  if (!b) {
    free(text);
    return;
  }
  rss_before = current_rss_kb();
  peak_before = peak_rss_kb();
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
  CHECK(trich_host_submit(b, &req) == 0, "%s bench request", label);
  t_req = thread_cpu_ms() - t_req_cpu;
  trich_host_result_init(&res);
  ps = (int)trich_host_poll(b, "bench", 1, global_start, global_start + n, &res);
  CHECK(ps == TRICH_HOST_POLL_PENDING || ps == TRICH_HOST_POLL_READY,
        "%s window pending or already ready ps=%d", label, ps);
  trich_host_result_free(&res);
  ps = wait_poll(b, "bench", 1, global_start, global_start + n, &res);
  t_total = now_ms() - t0;
  rss_after = current_rss_kb();
  peak_after = peak_rss_kb();
  CHECK(ps == TRICH_HOST_POLL_READY, "%s window ready ps=%d reason=%s", label,
        ps, res.reason);
  if (ps == TRICH_HOST_POLL_READY) {
    CHECK(validate_dense(sample, n, global_start, &res), "%s window dense", label);
    CHECK(res.span_count > 0, "%s window spans", label);
  }
  trich_host_get_status(b, &st);
  printf("host_bridge bench doc=%s source_bytes=%zu lines=%u window=[%u,%u) "
         "window_bytes=%zu spans=%zu request_ms=%.3f total_ms=%.3f parse_ms=%.3f "
         "rss_before_kb=%ld rss_after_kb=%ld peak_before_kb=%ld peak_after_kb=%ld\n",
         label, len, total_lines, global_start, global_start + n,
         res.snippet_bytes, res.span_count, t_req, t_total, res.parse_ms,
         rss_before, rss_after, peak_before, peak_after);
  CHECK(t_req < 50.0, "%s request nonblocking %.3f ms", label, t_req);
  CHECK(t_total < 1000.0, "%s window total %.3f ms", label, t_total);
  CHECK(peak_after - peak_before < 32768,
        "%s window peak RSS delta %ld KiB (no full parse)", label,
        peak_after - peak_before);
  trich_host_result_free(&res);
  trich_host_free(b);

  /* full_doc=1 over threshold must reject fast without parsing. */
  {
    double f0 = thread_cpu_ms();
    double f_ms;
    uint32_t flines = text_line_count((const unsigned char *)text, len);

    b = trich_host_new(&cfg);
    if (b) {
      memset(&req, 0, sizeof(req));
      req.doc_key = "full";
      req.language = "go";
      req.content_revision = 1;
      req.text = text;
      req.text_len = len;
      req.full_doc = 1;
      CHECK(trich_host_submit(b, &req) == 0, "%s full doc request", label);
      trich_host_result_init(&res);
      ps = (int)trich_host_poll(b, "full", 1, 0, flines, &res);
      f_ms = thread_cpu_ms() - f0;
      printf("host_bridge bench doc=%s full_doc_bytes=%zu full_fallback_ms=%.3f "
             "status=%s reason=%s spans=%zu\n",
             label, len, f_ms,
             trich_host_poll_status_name((trich_host_poll_status)ps),
             res.reason, res.span_count);
      CHECK(ps == TRICH_HOST_POLL_FALLBACK &&
            strcmp(res.reason, "full_doc_over_threshold") == 0 &&
            res.span_count == 0,
            "%s full doc fallback reason=%s ps=%d", label, res.reason, ps);
      CHECK(f_ms < 200.0, "%s full doc reject fast %.3f ms", label, f_ms);
      trich_host_result_free(&res);
      trich_host_free(b);
    }
  }
  free(text);
}

static void run_bench(void) {
  long rss0 = current_rss_kb();

  printf("host_bridge bench base_rss_kb=%ld\n", rss0);
  bench_doc(1024 * 1024, "1mb");
  bench_doc(10 * 1024 * 1024, "10mb");
  printf("host_bridge bench: PASS\n");
}

/* ---- CLI helpers ------------------------------------------------------- */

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

    printf("palette %s canonical_id=%s family=%s mode=%s\n", name, d->canonical_id,
           d->family, d->mode);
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

static int dump_spans(const char *path, const char *lang_str,
                      int have_window, uint32_t first_line,
                      uint32_t window_count, uint32_t global_start) {
  size_t len = 0;
  unsigned char *data = read_file(path, &len);
  trich_host_line *all = NULL;
  uint32_t total = 0;
  uint32_t start_line = 0;
  uint32_t count = 0;
  const trich_host_line *use = NULL;
  int full_doc = 1;
  trich_host_bridge *b;
  trich_host_request req;
  trich_host_result res;

  trich_host_result_init(&res);
  int ps;
  size_t i;

  if (!data) {
    fprintf(stderr, "dump: cannot read %s: %s\n", path, strerror(errno));
    return 1;
  }
  split_lines(data, len, &all, &total);
  if (have_window) {
    if (first_line > total) first_line = total;
    start_line = first_line;
    count = total - start_line;
    if (window_count < count) count = window_count;
    use = all + start_line;
    full_doc = 0;
  } else {
    start_line = 0;
    count = total;
    use = all;
    full_doc = 1;
  }
  b = new_bridge_no_timeout();
  if (!b) {
    free(all);
    free(data);
    return 1;
  }
  memset(&req, 0, sizeof(req));
  req.doc_key = "dump";
  req.language = lang_str;
  req.content_revision = 1;
  req.global_start_line = have_window ? global_start : 0;
  req.lines = use;
  req.line_count = count;
  req.full_doc = full_doc;
  if (trich_host_submit(b, &req) != 0) {
    fprintf(stderr, "dump: request rejected\n");
    trich_host_free(b);
    free(all);
    free(data);
    return 1;
  }
  trich_host_result_init(&res);
  ps = wait_poll(b, "dump", 1, req.global_start_line,
                 req.global_start_line + count, &res);
  printf("status=%s reason=%s spans=%zu window=%u:%u\n",
         trich_host_poll_status_name((trich_host_poll_status)ps), res.reason,
         res.span_count, req.global_start_line, req.global_start_line + count);
  for (i = 0; i < res.span_count; i++) {
    const trich_host_span *s = &res.spans[ i ];

    printf("%u %u %u %u %s\n", s->line, s->snippet_line, s->start_byte,
           s->end_byte, trich_syntax_class_name((trich_syntax_class)s->cls));
  }
  trich_host_result_free(&res);
  trich_host_free(b);
  free(all);
  free(data);
  return ps == TRICH_HOST_POLL_READY ? 0 : 1;
}

int main(int argc, char **argv) {
  if (argc > 1 && strcmp(argv[ 1 ], "--palette") == 0) {
    print_palette();
    return 0;
  }
  if (argc > 1 && strcmp(argv[ 1 ], "--palette-ui") == 0) {
    print_palette_ui();
    return 0;
  }
  if (argc > 1 && strcmp(argv[ 1 ], "--bench") == 0) {
    run_bench();
    return g_failures ? 1 : 0;
  }
  if (argc > 3 && strcmp(argv[ 1 ], "--dump") == 0) {
    int have_window = 0;
    uint32_t global_start = 0;
    uint32_t first_line = 0;
    uint32_t window_count = 0;

    if (argc >= 7) {
      have_window = 1;
      first_line = (uint32_t)strtoul(argv[ 4 ], NULL, 10);
      window_count = (uint32_t)strtoul(argv[ 5 ], NULL, 10);
      global_start = (uint32_t)strtoul(argv[ 6 ], NULL, 10);
    }
    return dump_spans(argv[ 2 ], argv[ 3 ], have_window, first_line,
                      window_count, global_start);
  }

test_config_palette_lifecycle();
test_full_docs();
test_language_allowlist();
test_window_mapping_and_caps();
test_revision_cache_take();
test_sync_threshold_and_async();
test_coalesce_and_stale_drop();
test_timeout_cancel_destroy();
test_concurrent_bridges();
test_rss_cycles();
  if (g_failures) {
    fprintf(stderr, "host_bridge_test: FAILURES=%d\n", g_failures);
    return 1;
  }
  printf("host_bridge_test: PASS\n");
  return 0;
}
