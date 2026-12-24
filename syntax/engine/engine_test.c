/*
 * M7-T26 production syntax library tests/benchmark helper.
 *
 *   syntax_test                 self-tests (fixtures relative to syntax/)
 *   syntax_test --dump-spans FILE LANG [START END]   pilot-compatible span output
 *   syntax_test --bench         1MB/10MB timing/RSS + worker cancel/timeout
 */
#define _POSIX_C_SOURCE 200809L

#include "trich_syntax.h"

#include <errno.h>
#include <pthread.h>
#include <stdatomic.h>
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

static void sleep_ms(long ms) {
  struct timespec ts;

  ts.tv_sec = ms / 1000;
  ts.tv_nsec = (ms % 1000) * 1000000L;
  nanosleep(&ts, NULL);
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
  if (!data) fprintf(stderr, "engine_test: cannot read %s: %s\n", path, strerror(errno));
  return data;
}

/* ---- Dense span invariant validation ------------------------------------ */

typedef struct {
  uint32_t start;
  uint32_t end;
  uint32_t line;
} LineInfo;

static int build_lines(const unsigned char *data, size_t len, LineInfo **out, size_t *count) {
  LineInfo *lines = NULL;
  size_t cap = 0;
  size_t n = 0;
  size_t ls = 0;
  uint32_t line_no = 1;

  while (ls < len) {
    const unsigned char *nlp = memchr(data + ls, '\n', len - ls);
    size_t le = nlp ? (size_t)(nlp - data) : len;

    if (n == cap) {
      size_t ncap = cap ? cap * 2 : 64;
      LineInfo *p = realloc(lines, ncap * sizeof(LineInfo));

      if (!p) {
        free(lines);
        return 0;
      }
      lines = p;
      cap = ncap;
    }
    lines[ n ].start = (uint32_t)ls;
    lines[ n ].end = (uint32_t)le;
    lines[ n ].line = line_no;
    n++;
    if (!nlp) break;
    ls = le + 1;
    line_no++;
  }
  *out = lines;
  *count = n;
  return 1;
}

static int utf8_boundary_ok(const unsigned char *data, size_t len, uint32_t pos) {
  return pos == 0 || pos == len || (data[ pos ] & 0xC0) != 0x80;
}

static int bytes_contains(const unsigned char *hay, size_t hlen,
                          const char *needle, size_t nlen) {
  size_t i;

  if (nlen == 0 || hlen < nlen) return 0;
  for (i = 0; i + nlen <= hlen; i++)
    if (memcmp(hay + i, needle, nlen) == 0) return 1;
  return 0;
}

static int validate_dense(const unsigned char *data, size_t len,
                          const trich_syntax_spans *spans,
                          uint32_t win_start, uint32_t win_end,
                          int allow_truncated, int check_utf8) {
  LineInfo *lines = NULL;
  size_t nlines = 0;
  size_t si = 0;
  size_t li = 0;
  int ok = 1;

  if (!build_lines(data, len, &lines, &nlines)) return 0;
  while (si < spans->count) {
    const trich_syntax_span *s = &spans->items[ si ];
    uint32_t expected_first;
    uint32_t expected_end;
    uint32_t prev_end;
    int prev_cls;
    int have_prev = 0;
    uint32_t cur_line;

    if (s->start_byte >= s->end_byte || s->end_byte > len ||
        s->start_byte < win_start || s->end_byte > win_end) {
      fprintf(stderr, "dense: bad span bounds line=%u [%u,%u) window=[%u,%u) len=%zu\n",
              s->line, s->start_byte, s->end_byte, win_start, win_end, len);
      ok = 0;
      break;
    }
    if (s->cls >= TRICH_SYNTAX_CLASS_COUNT) {
      fprintf(stderr, "dense: bad class %u\n", s->cls);
      ok = 0;
      break;
    }
    if (memchr(data + s->start_byte, '\n', s->end_byte - s->start_byte)) {
      fprintf(stderr, "dense: span crosses newline [%u,%u)\n", s->start_byte, s->end_byte);
      ok = 0;
      break;
    }
    if (check_utf8 &&
        (!utf8_boundary_ok(data, len, s->start_byte) ||
         !utf8_boundary_ok(data, len, s->end_byte))) {
      fprintf(stderr, "dense: utf8 boundary split [%u,%u)\n", s->start_byte, s->end_byte);
      ok = 0;
      break;
    }
    cur_line = s->line;
    while (li < nlines && (lines[ li ].line < cur_line || lines[ li ].end <= s->start_byte))
      li++;
    if (li >= nlines || lines[ li ].line != cur_line ||
        s->start_byte < lines[ li ].start || s->end_byte > lines[ li ].end) {
      fprintf(stderr, "dense: span line mismatch line=%u [%u,%u)\n",
              s->line, s->start_byte, s->end_byte);
      ok = 0;
      break;
    }
    expected_first = lines[ li ].start > win_start ? lines[ li ].start : win_start;
    expected_end = lines[ li ].end < win_end ? lines[ li ].end : win_end;
    if (expected_first >= expected_end) {
      fprintf(stderr, "dense: span on empty line %u\n", s->line);
      ok = 0;
      break;
    }
    prev_end = expected_first;
    prev_cls = -1;
    while (si < spans->count && spans->items[ si ].line == cur_line) {
      const trich_syntax_span *t = &spans->items[ si ];

      if (have_prev && t->start_byte != prev_end) {
        fprintf(stderr, "dense: line %u gap/overlap at %u (prev_end %u)\n",
                cur_line, t->start_byte, prev_end);
        ok = 0;
        break;
      }
      if (!have_prev && t->start_byte != expected_first) {
        fprintf(stderr, "dense: line %u starts at %u expected %u\n",
                cur_line, t->start_byte, expected_first);
        ok = 0;
        break;
      }
      if (have_prev && t->cls == prev_cls) {
        fprintf(stderr, "dense: line %u adjacent same class %u\n", cur_line, t->cls);
        ok = 0;
        break;
      }
      if (t->end_byte > expected_end) {
        fprintf(stderr, "dense: line %u exceeds line end %u > %u\n",
                cur_line, t->end_byte, expected_end);
        ok = 0;
        break;
      }
      prev_end = t->end_byte;
      prev_cls = t->cls;
      have_prev = 1;
      si++;
    }
    if (!ok) break;
    if (!allow_truncated && prev_end != expected_end) {
      fprintf(stderr, "dense: line %u ends at %u expected %u\n",
              cur_line, prev_end, expected_end);
      ok = 0;
      break;
    }
  }
  if (ok && !allow_truncated) {
    size_t k;

    for (k = 0; k < nlines; k++) {
      uint32_t f = lines[ k ].start > win_start ? lines[ k ].start : win_start;
      uint32_t t = lines[ k ].end < win_end ? lines[ k ].end : win_end;
      size_t j;
      int found = 0;

      if (f >= t) continue;
      for (j = 0; j < spans->count; j++) {
        if (spans->items[ j ].line == lines[ k ].line &&
            spans->items[ j ].start_byte == f && spans->items[ j ].end_byte <= t) {
          found = 1;
          break;
        }
      }
      if (!found) {
        fprintf(stderr, "dense: missing line %u [%u,%u)\n", lines[ k ].line, f, t);
        ok = 0;
        break;
      }
    }
  }
  free(lines);
  return ok;
}

static uint32_t find_bytes(const unsigned char *data, size_t len,
                           const char *needle, uint32_t from) {
  size_t nlen = strlen(needle);
  size_t i;

  if (nlen == 0 || from > len || len - from < nlen) return UINT32_MAX;
  for (i = from; i + nlen <= len; i++)
    if (memcmp(data + i, needle, nlen) == 0) return (uint32_t)i;
  return UINT32_MAX;
}

static int span_class_covers(const trich_syntax_spans *spans, uint32_t start,
                             uint32_t end, trich_syntax_class cls) {
  size_t i;

  for (i = 0; i < spans->count; i++) {
    const trich_syntax_span *s = &spans->items[ i ];

    if (s->cls == (uint8_t)cls && s->start_byte <= start && s->end_byte >= end) return 1;
  }
  return 0;
}

static int span_class_overlaps(const trich_syntax_spans *spans, uint32_t start,
                               uint32_t end, trich_syntax_class cls) {
  size_t i;

  for (i = 0; i < spans->count; i++) {
    const trich_syntax_span *s = &spans->items[ i ];

    if (s->cls == (uint8_t)cls && s->start_byte < end && s->end_byte > start) return 1;
  }
  return 0;
}

static int byte_in_class_span(const trich_syntax_spans *spans, uint32_t pos,
                              trich_syntax_class cls) {
  size_t i;

  for (i = 0; i < spans->count; i++) {
    const trich_syntax_span *s = &spans->items[ i ];

    if (s->cls == (uint8_t)cls && s->start_byte <= pos && pos < s->end_byte) return 1;
  }
  return 0;
}

static int class_at_byte(const trich_syntax_spans *spans, uint32_t start, uint32_t end) {
  size_t i;

  for (i = 0; i < spans->count; i++) {
    const trich_syntax_span *s = &spans->items[ i ];

    if (s->start_byte <= start && s->end_byte >= end) return s->cls;
  }
  return TRICH_SYNTAX_CLASS_COUNT;
}

static void check_class_at(const unsigned char *data, size_t len,
                           const trich_syntax_spans *spans, const char *needle,
                           trich_syntax_class expected, const char *label) {
  uint32_t pos = find_bytes(data, len, needle, 0);
  int got;

  if (pos == UINT32_MAX) {
    CHECK(0, "%s missing '%s'", label, needle);
    return;
  }
  got = class_at_byte(spans, pos, pos + (uint32_t)strlen(needle));
  CHECK(got == (int)expected, "%s class for '%s' expected %s got %s", label, needle,
        trich_syntax_class_name(expected),
        got >= 0 && got < TRICH_SYNTAX_CLASS_COUNT ? trich_syntax_class_name((trich_syntax_class)got)
                                                   : "missing");
}

static uint64_t spans_hash(const trich_syntax_spans *spans) {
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

  HASH_U64(spans->count);
  HASH_U64(spans->window_start);
  HASH_U64(spans->window_end);
  for (i = 0; i < spans->count; i++) {
    HASH_U64(spans->items[ i ].line);
    HASH_U64(spans->items[ i ].start_byte);
    HASH_U64(spans->items[ i ].end_byte);
    HASH_U64(spans->items[ i ].cls);
  }
#undef HASH_U64
  return h;
}

/* ---- Generated fixtures ------------------------------------------------- */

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

/* ---- Self tests --------------------------------------------------------- */

static void test_registry(void) {
  trich_syntax_config cfg;

  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_GO), "go") == 0, "lang name go");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_JSON), "json") == 0, "lang name json");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_C), "c") == 0, "lang name c");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_JS), "js") == 0, "lang name js");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_PY), "py") == 0, "lang name py");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_SQL), "sql") == 0, "lang name sql");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_HTML), "html") == 0, "lang name html");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_XML), "xml") == 0, "lang name xml");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_MAKE), "make") == 0, "lang name make");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_CMAKE), "cmake") == 0, "lang name cmake");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_CSS), "css") == 0, "lang name css");
  CHECK(strcmp(trich_syntax_language_name(TRICH_SYNTAX_LANG_PLAIN), "plain") == 0, "lang name plain");
  CHECK(trich_syntax_language_from_name("go") == TRICH_SYNTAX_LANG_GO, "from name go");
  CHECK(trich_syntax_language_from_name("JSON") == TRICH_SYNTAX_LANG_JSON, "from name JSON");
  CHECK(trich_syntax_language_from_name("c") == TRICH_SYNTAX_LANG_C, "from name c");
  CHECK(trich_syntax_language_from_name("js") == TRICH_SYNTAX_LANG_JS, "from name js");
  CHECK(trich_syntax_language_from_name("JavaScript") == TRICH_SYNTAX_LANG_JS,
        "from name JavaScript");
  CHECK(trich_syntax_language_from_name("py") == TRICH_SYNTAX_LANG_PY, "from name py");
  CHECK(trich_syntax_language_from_name("Python") == TRICH_SYNTAX_LANG_PY,
        "from name Python");
  CHECK(trich_syntax_language_from_name("sql") == TRICH_SYNTAX_LANG_SQL, "from name sql");
  CHECK(trich_syntax_language_from_name("HTML") == TRICH_SYNTAX_LANG_HTML, "from name HTML");
  CHECK(trich_syntax_language_from_name("xml") == TRICH_SYNTAX_LANG_XML, "from name xml");
  CHECK(trich_syntax_language_from_name("make") == TRICH_SYNTAX_LANG_MAKE, "from name make");
  CHECK(trich_syntax_language_from_name("Makefile") == TRICH_SYNTAX_LANG_MAKE,
        "from name Makefile");
  CHECK(trich_syntax_language_from_name("cmake") == TRICH_SYNTAX_LANG_CMAKE, "from name cmake");
  CHECK(trich_syntax_language_from_name("css") == TRICH_SYNTAX_LANG_CSS, "from name css");
  CHECK(trich_syntax_language_from_name("CSS") == TRICH_SYNTAX_LANG_CSS, "from name CSS");
  CHECK(trich_syntax_language_from_name("stylesheet") == TRICH_SYNTAX_LANG_CSS,
        "from name stylesheet");
  CHECK(trich_syntax_language_from_name("ruby") == TRICH_SYNTAX_LANG_PLAIN, "unknown -> plain");
  CHECK(trich_syntax_detect_language("a/b.go") == TRICH_SYNTAX_LANG_GO, "detect .go");
  CHECK(trich_syntax_detect_language("a/b.json") == TRICH_SYNTAX_LANG_JSON, "detect .json");
  CHECK(trich_syntax_detect_language("a/b.c") == TRICH_SYNTAX_LANG_C, "detect .c");
  CHECK(trich_syntax_detect_language("a/b.H") == TRICH_SYNTAX_LANG_C, "detect .H");
  CHECK(trich_syntax_detect_language("a/b.js") == TRICH_SYNTAX_LANG_JS, "detect .js");
  CHECK(trich_syntax_detect_language("a/b.jsx") == TRICH_SYNTAX_LANG_JS, "detect .jsx");
  CHECK(trich_syntax_detect_language("a/b.mjs") == TRICH_SYNTAX_LANG_JS, "detect .mjs");
  CHECK(trich_syntax_detect_language("a/b.cjs") == TRICH_SYNTAX_LANG_JS, "detect .cjs");
  CHECK(trich_syntax_detect_language("a/b.ts") == TRICH_SYNTAX_LANG_JS, "detect .ts");
  CHECK(trich_syntax_detect_language("a/b.py") == TRICH_SYNTAX_LANG_PY, "detect .py");
  CHECK(trich_syntax_detect_language("a/b.pyw") == TRICH_SYNTAX_LANG_PY, "detect .pyw");
  CHECK(trich_syntax_detect_language("a/b.sql") == TRICH_SYNTAX_LANG_SQL, "detect .sql");
  CHECK(trich_syntax_detect_language("a/b.SQL") == TRICH_SYNTAX_LANG_SQL, "detect .SQL");
  CHECK(trich_syntax_detect_language("a/b.html") == TRICH_SYNTAX_LANG_HTML, "detect .html");
  CHECK(trich_syntax_detect_language("a/b.htm") == TRICH_SYNTAX_LANG_HTML, "detect .htm");
  CHECK(trich_syntax_detect_language("a/b.xhtml") == TRICH_SYNTAX_LANG_HTML, "detect .xhtml");
  CHECK(trich_syntax_detect_language("a/b.xml") == TRICH_SYNTAX_LANG_XML, "detect .xml");
  CHECK(trich_syntax_detect_language("a/b.xsl") == TRICH_SYNTAX_LANG_XML, "detect .xsl");
  CHECK(trich_syntax_detect_language("a/b.xslt") == TRICH_SYNTAX_LANG_XML, "detect .xslt");
  CHECK(trich_syntax_detect_language("a/b.xsd") == TRICH_SYNTAX_LANG_XML, "detect .xsd");
  CHECK(trich_syntax_detect_language("a/b.svg") == TRICH_SYNTAX_LANG_XML, "detect .svg");
  CHECK(trich_syntax_detect_language("a/b.rss") == TRICH_SYNTAX_LANG_XML, "detect .rss");
  CHECK(trich_syntax_detect_language("a/b.atom") == TRICH_SYNTAX_LANG_XML, "detect .atom");
  CHECK(trich_syntax_detect_language("a/b.plist") == TRICH_SYNTAX_LANG_XML, "detect .plist");
  CHECK(trich_syntax_detect_language("a/b.csproj") == TRICH_SYNTAX_LANG_XML, "detect .csproj");
  CHECK(trich_syntax_detect_language("a/b.vcxproj") == TRICH_SYNTAX_LANG_XML, "detect .vcxproj");
  CHECK(trich_syntax_detect_language("a/b.props") == TRICH_SYNTAX_LANG_XML, "detect .props");
  CHECK(trich_syntax_detect_language("a/b.targets") == TRICH_SYNTAX_LANG_XML, "detect .targets");
  CHECK(trich_syntax_detect_language("a/b.SVG") == TRICH_SYNTAX_LANG_XML, "detect .SVG");
  CHECK(trich_syntax_detect_language("Makefile") == TRICH_SYNTAX_LANG_MAKE,
        "detect Makefile basename");
  CHECK(trich_syntax_detect_language("dir/GNUmakefile") == TRICH_SYNTAX_LANG_MAKE,
        "detect GNUmakefile basename");
  CHECK(trich_syntax_detect_language("dir/makefile") == TRICH_SYNTAX_LANG_MAKE,
        "detect makefile basename");
  CHECK(trich_syntax_detect_language("dir/BSDmakefile") == TRICH_SYNTAX_LANG_MAKE,
        "detect BSDmakefile basename");
  CHECK(trich_syntax_detect_language("a/b.mk") == TRICH_SYNTAX_LANG_MAKE, "detect .mk");
  CHECK(trich_syntax_detect_language("a/b.mak") == TRICH_SYNTAX_LANG_MAKE, "detect .mak");
  CHECK(trich_syntax_detect_language("a/b.make") == TRICH_SYNTAX_LANG_MAKE, "detect .make");
  CHECK(trich_syntax_detect_language("CMakeLists.txt") == TRICH_SYNTAX_LANG_CMAKE,
        "detect CMakeLists.txt basename");
  CHECK(trich_syntax_detect_language("proj/cmakelists.txt") == TRICH_SYNTAX_LANG_CMAKE,
        "detect cmakelists.txt basename");
  CHECK(trich_syntax_detect_language("a/b.cmake") == TRICH_SYNTAX_LANG_CMAKE, "detect .cmake");
  CHECK(trich_syntax_detect_language("a/b.cmake.in") == TRICH_SYNTAX_LANG_CMAKE,
        "detect .cmake.in");
  CHECK(trich_syntax_detect_language("a/Foo.cmake.IN") == TRICH_SYNTAX_LANG_CMAKE,
        "detect .cmake.IN");
  CHECK(trich_syntax_detect_language("web/style.css") == TRICH_SYNTAX_LANG_CSS,
        "detect .css");
  CHECK(trich_syntax_detect_language("a/B.CSS") == TRICH_SYNTAX_LANG_CSS,
        "detect .CSS");
  CHECK(trich_syntax_detect_language("a/b.scss") == TRICH_SYNTAX_LANG_PLAIN,
        "detect .scss plain");
  CHECK(trich_syntax_detect_language("a/b.less") == TRICH_SYNTAX_LANG_PLAIN,
        "detect .less plain");
  CHECK(trich_syntax_detect_language("a/b.sass") == TRICH_SYNTAX_LANG_PLAIN,
        "detect .sass plain");
  CHECK(trich_syntax_detect_language("a/b.txt") == TRICH_SYNTAX_LANG_PLAIN, "detect unknown");
  CHECK(trich_syntax_detect_language("CMakeLists.txt.bak") == TRICH_SYNTAX_LANG_PLAIN,
        "basename requires exact match");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_GO), "go supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_JSON), "json supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_C), "c supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_JS), "js supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_PY), "py supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_SQL), "sql supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_HTML), "html supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_XML), "xml supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_MAKE), "make supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_CMAKE), "cmake supported");
  CHECK(trich_syntax_language_supported(TRICH_SYNTAX_LANG_CSS), "css supported");
  CHECK(!trich_syntax_language_supported(TRICH_SYNTAX_LANG_PLAIN), "plain not grammar");
  CHECK(strcmp(trich_syntax_class_name(TRICH_SYNTAX_CLASS_VARIABLE), "variable") == 0, "class name");
  CHECK(strcmp(trich_syntax_status_name(TRICH_SYNTAX_STATUS_TIMEOUT), "timeout") == 0, "status name");
  CHECK(strcmp(trich_syntax_state_name(TRICH_SYNTAX_STATE_TRUNCATED), "truncated") == 0, "state name");
  CHECK(strcmp(trich_syntax_reason_name(TRICH_SYNTAX_REASON_PARSE_TIMEOUT), "parse_timeout") == 0,
        "reason name");
  trich_syntax_config_init(&cfg);
  CHECK(cfg.max_source_bytes == 16u * 1024u * 1024u, "default max source");
  CHECK(cfg.max_line_bytes == 1024u * 1024u, "default max line");
  CHECK(cfg.max_captures == 500000u && cfg.max_spans == 500000u &&
        cfg.max_spans_per_line == 256u, "default caps");
  CHECK(cfg.timeout_ms == 0.0 && cfg.max_windows == 64u, "default timeout/windows");
}

static void test_lifecycle_api(void) {
  trich_syntax_config cfg;
  trich_syntax_config custom;
  const trich_syntax_config *got;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_edit edit;
  trich_syntax_changes changes;
  trich_syntax_status st;

  trich_syntax_engine_free(NULL);
  trich_syntax_spans_free(NULL);
  trich_syntax_changes_free(NULL);
  trich_syntax_worker_free(NULL);
  trich_syntax_config_init(NULL);
  CHECK(trich_syntax_engine_set_config(NULL, &cfg) == -1, "set_config null engine");
  CHECK(trich_syntax_engine_get_config(NULL) == NULL, "get_config null engine");
  trich_syntax_config_init(&cfg);
  e = trich_syntax_engine_new(NULL);
  CHECK(e != NULL, "new with null config");
  if (!e) return;
  got = trich_syntax_engine_get_config(e);
  CHECK(got != NULL && got->max_source_bytes == 16u * 1024u * 1024u &&
        got->max_windows == 64u, "null config uses defaults");
  CHECK(trich_syntax_engine_revision(e) == 0 && trich_syntax_engine_length(e) == 0,
        "new engine empty");
  CHECK(trich_syntax_engine_language(e) == TRICH_SYNTAX_LANG_PLAIN, "new engine plain");
  CHECK(!trich_syntax_engine_root_has_error(e), "new engine no error");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, 10, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_NO_TEXT && spans.state == TRICH_SYNTAX_STATE_ERROR &&
        spans.count == 0, "query before set_text no_text");
  trich_syntax_spans_free(&spans);
  st = trich_syntax_set_text(e, NULL, 1, TRICH_SYNTAX_LANG_GO);
  CHECK(st == TRICH_SYNTAX_STATUS_INVALID_ARG, "set_text null data invalid");
  st = trich_syntax_set_text(e, NULL, 0, TRICH_SYNTAX_LANG_GO);
  CHECK(st == TRICH_SYNTAX_STATUS_OK && trich_syntax_engine_revision(e) == 1,
        "set_text empty ok");
  memset(&edit, 0, sizeof(edit));
  CHECK(trich_syntax_edit_init(&edit, NULL, 0, 0, 0, "x", 1) == 0, "edit_init empty");
  CHECK(trich_syntax_edit_init(&edit, NULL, 0, 1, 0, "x", 1) != 0, "edit_init bad bounds");
  memset(&edit, 0, sizeof(edit));
  trich_syntax_changes_init(&changes);
  st = trich_syntax_apply_edit(e, NULL, &changes);
  CHECK(st == TRICH_SYNTAX_STATUS_INVALID_ARG, "apply_edit null edit invalid");
  trich_syntax_changes_free(&changes);
  custom = cfg;
  custom.max_captures = 17;
  custom.max_spans = 23;
  custom.max_spans_per_line = 5;
  custom.timeout_ms = 12.5;
  custom.max_windows = 3;
  CHECK(trich_syntax_engine_set_config(e, &custom) == 0, "set_config custom");
  got = trich_syntax_engine_get_config(e);
  CHECK(got && got->max_captures == 17 && got->max_spans == 23 &&
        got->max_spans_per_line == 5 && got->timeout_ms == 12.5 &&
        got->max_windows == 3, "get_config copied custom");
  CHECK(trich_syntax_engine_window_count(e) == 0, "set_config resets windows");
  trich_syntax_engine_free(e);
  {
    trich_syntax_worker *w = trich_syntax_worker_new(NULL);
    trich_syntax_worker_result res;

    CHECK(w != NULL, "worker new null config");
    if (w) {
      CHECK(!trich_syntax_worker_busy(w), "worker idle at start");
      trich_syntax_worker_result_init(&res);
      CHECK(trich_syntax_worker_wait(w, 0, &res) == -1, "worker wait with no job");
      trich_syntax_worker_result_free(&res);
      trich_syntax_worker_free(w);
    }
  }
}

static void test_m7t25_queries(void) {
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_status st;
  unsigned char *data;
  size_t len;

  trich_syntax_config_init(&cfg);

  data = load_fixture("m7t25_go.go", &len);
  if (data) {
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "m7t25 go set ok");
    CHECK(!trich_syntax_engine_root_has_error(e), "m7t25 go no root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "m7t25 go query ok: %s", spans.error);
    CHECK(spans.stats.unknown_capture_names == 0, "m7t25 go unknown 0");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1),
          "m7t25 go dense");
    check_class_at(data, len, &spans, "main", TRICH_SYNTAX_CLASS_TYPE, "go package");
    check_class_at(data, len, &spans, "Alpha", TRICH_SYNTAX_CLASS_CONSTANT, "go const");
    check_class_at(data, len, &spans, "Beta", TRICH_SYNTAX_CLASS_CONSTANT, "go const");
    check_class_at(data, len, &spans, "Single", TRICH_SYNTAX_CLASS_CONSTANT, "go const");
    check_class_at(data, len, &spans, "Second", TRICH_SYNTAX_CLASS_CONSTANT, "go const");
    check_class_at(data, len, &spans, "Max", TRICH_SYNTAX_CLASS_CONSTANT, "go const");
    check_class_at(data, len, &spans, "'a'", TRICH_SYNTAX_CLASS_CONSTANT, "go rune");
    check_class_at(data, len, &spans, "'\xe2\x9c\x93'", TRICH_SYNTAX_CLASS_CONSTANT, "go rune");
    CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_STRING ] == 0,
          "m7t25 go no string spans");
    CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_CONSTANT ] >= 8,
          "m7t25 go constants >=8 got %u",
          spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_CONSTANT ]);
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  data = load_fixture("m7t25_c.c", &len);
  if (data) {
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_C) == TRICH_SYNTAX_STATUS_OK,
          "m7t25 c set ok");
    CHECK(!trich_syntax_engine_root_has_error(e), "m7t25 c no root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "m7t25 c query ok: %s", spans.error);
    CHECK(spans.stats.unknown_capture_names == 0, "m7t25 c unknown 0");
    CHECK(spans.stats.captures_filtered > 0, "m7t25 c predicate filtering active");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1), "m7t25 c dense");
    check_class_at(data, len, &spans, "#include", TRICH_SYNTAX_CLASS_PREPROCESSOR, "c preproc");
    check_class_at(data, len, &spans, "<stdio.h>", TRICH_SYNTAX_CLASS_PREPROCESSOR, "c preproc");
    check_class_at(data, len, &spans, "#define", TRICH_SYNTAX_CLASS_PREPROCESSOR, "c preproc");
    check_class_at(data, len, &spans, "STR", TRICH_SYNTAX_CLASS_PREPROCESSOR, "c preproc");
    check_class_at(data, len, &spans, "LIMIT", TRICH_SYNTAX_CLASS_PREPROCESSOR, "c preproc");
    check_class_at(data, len, &spans, "ADD", TRICH_SYNTAX_CLASS_PREPROCESSOR, "c preproc");
    check_class_at(data, len, &spans, "'x'", TRICH_SYNTAX_CLASS_CONSTANT, "c char");
    check_class_at(data, len, &spans, "'ab'", TRICH_SYNTAX_CLASS_CONSTANT, "c char");
    check_class_at(data, len, &spans, "'\\n'", TRICH_SYNTAX_CLASS_CONSTANT, "c char");
    CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_PREPROCESSOR ] > 0,
          "m7t25 c preprocessor spans");
    CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_CONSTANT ] > 0,
          "m7t25 c constant spans");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  data = load_fixture("m7t25_js.js", &len);
  if (data) {
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_JS) == TRICH_SYNTAX_STATUS_OK,
          "m7t25 js set ok");
    CHECK(!trich_syntax_engine_root_has_error(e), "m7t25 js no root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "m7t25 js query ok: %s", spans.error);
    CHECK(spans.stats.unknown_capture_names == 0, "m7t25 js unknown 0");
    CHECK(spans.stats.predicates_total > 0, "m7t25 js predicates present");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1),
          "m7t25 js dense");
    check_class_at(data, len, &spans, "Box", TRICH_SYNTAX_CLASS_TYPE, "js class");
    check_class_at(data, len, &spans, "MAX_COUNT", TRICH_SYNTAX_CLASS_CONSTANT,
                   "js const");
    check_class_at(data, len, &spans, "true", TRICH_SYNTAX_CLASS_CONSTANT,
                   "js boolean");
    check_class_at(data, len, &spans, "{", TRICH_SYNTAX_CLASS_OPERATOR,
                   "js delimiter");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  data = load_fixture("m7t25_py.py", &len);
  if (data) {
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_PY) == TRICH_SYNTAX_STATUS_OK,
          "m7t25 py set ok");
    CHECK(!trich_syntax_engine_root_has_error(e), "m7t25 py no root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "m7t25 py query ok: %s", spans.error);
    CHECK(spans.stats.unknown_capture_names == 0, "m7t25 py unknown 0");
    CHECK(spans.stats.predicates_total > 0, "m7t25 py predicates present");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1),
          "m7t25 py dense");
    check_class_at(data, len, &spans, "Box", TRICH_SYNTAX_CLASS_TYPE, "py class");
    check_class_at(data, len, &spans, "MAX_COUNT", TRICH_SYNTAX_CLASS_CONSTANT,
                   "py const");
    check_class_at(data, len, &spans, "True", TRICH_SYNTAX_CLASS_CONSTANT,
                   "py boolean");
    check_class_at(data, len, &spans, "(", TRICH_SYNTAX_CLASS_OPERATOR,
                   "py delimiter");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  data = load_fixture("broken_unterminated_string.go", &len);
  if (data) {
    const char *bad = "\"this string never closes";
    uint32_t start;
    uint32_t end;

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "error string set ok");
    CHECK(trich_syntax_engine_root_has_error(e), "error string root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "error string query ok");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1), "error string dense");
    start = find_bytes(data, len, bad, 0);
    CHECK(start != UINT32_MAX, "error string needle found");
    if (start != UINT32_MAX) {
      end = start + (uint32_t)strlen(bad);
      CHECK(span_class_covers(&spans, start, end, TRICH_SYNTAX_CLASS_ERROR),
            "error string error capture covers malformed string");
      CHECK(!span_class_overlaps(&spans, start, end, TRICH_SYNTAX_CLASS_VARIABLE),
            "error string no variable inside malformed string");
    }
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  data = load_fixture("broken_unterminated_comment.go", &len);
  if (data) {
    const char *bad = "/* this block comment never closes";
    uint32_t start;
    uint32_t end;

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "error comment set ok");
    CHECK(trich_syntax_engine_root_has_error(e), "error comment root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "error comment query ok");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1), "error comment dense");
    start = find_bytes(data, len, bad, 0);
    CHECK(start != UINT32_MAX, "error comment needle found");
    if (start != UINT32_MAX) {
      end = start + (uint32_t)strlen(bad);
      CHECK(span_class_covers(&spans, start, end, TRICH_SYNTAX_CLASS_ERROR),
            "error comment error capture covers malformed comment");
      CHECK(!span_class_overlaps(&spans, start, end, TRICH_SYNTAX_CLASS_VARIABLE) &&
            !span_class_overlaps(&spans, start, end, TRICH_SYNTAX_CLASS_PLAIN),
            "error comment malformed line all error");
    }
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  data = load_fixture("broken_missing_brace.go", &len);
  if (data) {
    const char *bad1 = "{\n\tif";
    const char *bad2 = "{\n\t\tprintln";
    uint32_t p1;
    uint32_t p2;

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "error brace set ok");
    CHECK(trich_syntax_engine_root_has_error(e), "error brace root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "error brace query ok");
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1), "error brace dense");
    CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_ERROR ] > 0,
          "error brace error spans");
    p1 = find_bytes(data, len, bad1, 0);
    p2 = find_bytes(data, len, bad2, 0);
    CHECK(p1 != UINT32_MAX && byte_in_class_span(&spans, p1, TRICH_SYNTAX_CLASS_ERROR),
          "error brace first malformed gap error");
    CHECK(p2 != UINT32_MAX && byte_in_class_span(&spans, p2, TRICH_SYNTAX_CLASS_ERROR),
          "error brace second malformed gap error");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }
}

static void test_new_language_queries(void) {
  static const struct {
    const char *name;
    const char *fixture;
    trich_syntax_lang lang;
    unsigned required_classes;
  } valid[] = {
    { "sql", "small.sql", TRICH_SYNTAX_LANG_SQL,
      (1u << TRICH_SYNTAX_CLASS_COMMENT) | (1u << TRICH_SYNTAX_CLASS_KEYWORD) |
      (1u << TRICH_SYNTAX_CLASS_STRING) | (1u << TRICH_SYNTAX_CLASS_NUMBER) |
      (1u << TRICH_SYNTAX_CLASS_TYPE) | (1u << TRICH_SYNTAX_CLASS_VARIABLE) |
      (1u << TRICH_SYNTAX_CLASS_CONSTANT) | (1u << TRICH_SYNTAX_CLASS_OPERATOR) },
    { "html", "small.html", TRICH_SYNTAX_LANG_HTML,
      (1u << TRICH_SYNTAX_CLASS_COMMENT) | (1u << TRICH_SYNTAX_CLASS_STRING) |
      (1u << TRICH_SYNTAX_CLASS_TYPE) | (1u << TRICH_SYNTAX_CLASS_VARIABLE) |
      (1u << TRICH_SYNTAX_CLASS_CONSTANT) | (1u << TRICH_SYNTAX_CLASS_OPERATOR) },
    { "xml", "small.xml", TRICH_SYNTAX_LANG_XML,
      (1u << TRICH_SYNTAX_CLASS_COMMENT) | (1u << TRICH_SYNTAX_CLASS_KEYWORD) |
      (1u << TRICH_SYNTAX_CLASS_STRING) | (1u << TRICH_SYNTAX_CLASS_NUMBER) |
      (1u << TRICH_SYNTAX_CLASS_TYPE) | (1u << TRICH_SYNTAX_CLASS_VARIABLE) |
      (1u << TRICH_SYNTAX_CLASS_CONSTANT) | (1u << TRICH_SYNTAX_CLASS_OPERATOR) },
    { "make", "Makefile", TRICH_SYNTAX_LANG_MAKE,
      (1u << TRICH_SYNTAX_CLASS_COMMENT) | (1u << TRICH_SYNTAX_CLASS_KEYWORD) |
      (1u << TRICH_SYNTAX_CLASS_STRING) | (1u << TRICH_SYNTAX_CLASS_NUMBER) |
      (1u << TRICH_SYNTAX_CLASS_CONSTANT) | (1u << TRICH_SYNTAX_CLASS_OPERATOR) },
    { "cmake", "CMakeLists.txt", TRICH_SYNTAX_LANG_CMAKE,
      (1u << TRICH_SYNTAX_CLASS_COMMENT) | (1u << TRICH_SYNTAX_CLASS_KEYWORD) |
      (1u << TRICH_SYNTAX_CLASS_STRING) | (1u << TRICH_SYNTAX_CLASS_NUMBER) |
      (1u << TRICH_SYNTAX_CLASS_FUNCTION) | (1u << TRICH_SYNTAX_CLASS_VARIABLE) |
      (1u << TRICH_SYNTAX_CLASS_CONSTANT) | (1u << TRICH_SYNTAX_CLASS_OPERATOR) },
    { "css", "small.css", TRICH_SYNTAX_LANG_CSS,
      (1u << TRICH_SYNTAX_CLASS_COMMENT) | (1u << TRICH_SYNTAX_CLASS_KEYWORD) |
      (1u << TRICH_SYNTAX_CLASS_STRING) | (1u << TRICH_SYNTAX_CLASS_NUMBER) |
      (1u << TRICH_SYNTAX_CLASS_TYPE) | (1u << TRICH_SYNTAX_CLASS_FUNCTION) |
      (1u << TRICH_SYNTAX_CLASS_VARIABLE) | (1u << TRICH_SYNTAX_CLASS_CONSTANT) |
      (1u << TRICH_SYNTAX_CLASS_OPERATOR) }
  };
  trich_syntax_config cfg;
  size_t vi;
  int ci;

  trich_syntax_config_init(&cfg);
  for (vi = 0; vi < sizeof(valid) / sizeof(valid[0]); vi++) {
    size_t len = 0;
    unsigned char *data = load_fixture(valid[ vi ].fixture, &len);
    trich_syntax_engine *e;
    trich_syntax_spans spans;
    trich_syntax_status st;

    if (!data) {
      CHECK(0, "%s fixture missing", valid[ vi ].fixture);
      continue;
    }
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, data, len, valid[ vi ].lang) == TRICH_SYNTAX_STATUS_OK,
          "%s set ok", valid[ vi ].name);
    CHECK(!trich_syntax_engine_root_has_error(e), "%s no root error", valid[ vi ].name);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "%s query ok: %s", valid[ vi ].name, spans.error);
    CHECK(spans.stats.unknown_capture_names == 0, "%s unknown 0 (got %u)",
          valid[ vi ].name, spans.stats.unknown_capture_names);
    CHECK(spans.stats.predicates_unsupported == 0, "%s unsupported predicates 0 (got %u)",
          valid[ vi ].name, spans.stats.predicates_unsupported);
    CHECK(spans.stats.token_spans > 0, "%s token spans", valid[ vi ].name);
    for (ci = 0; ci < TRICH_SYNTAX_CLASS_COUNT; ci++) {
      if (valid[ vi ].required_classes & (1u << ci))
        CHECK(spans.stats.span_class_counts[ ci ] > 0,
              "%s expected class %s count (got %u)", valid[ vi ].name,
              trich_syntax_class_name((trich_syntax_class)ci),
              spans.stats.span_class_counts[ ci ]);
    }
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1),
          "%s dense", valid[ vi ].name);
    switch (valid[ vi ].lang) {
      case TRICH_SYNTAX_LANG_SQL:
        check_class_at(data, len, &spans, "-- Small production SQL fixture.",
                       TRICH_SYNTAX_CLASS_COMMENT, "sql line comment");
        check_class_at(data, len, &spans, "/* Multi-line", TRICH_SYNTAX_CLASS_COMMENT,
                       "sql block comment");
        check_class_at(data, len, &spans, "CREATE", TRICH_SYNTAX_CLASS_KEYWORD,
                       "sql keyword");
        check_class_at(data, len, &spans, "INTEGER", TRICH_SYNTAX_CLASS_TYPE,
                       "sql builtin type");
        check_class_at(data, len, &spans, "'Alice'", TRICH_SYNTAX_CLASS_STRING,
                       "sql string");
        check_class_at(data, len, &spans, "12.50", TRICH_SYNTAX_CLASS_NUMBER,
                       "sql number");
        check_class_at(data, len, &spans, "TRUE", TRICH_SYNTAX_CLASS_CONSTANT,
                       "sql boolean");
        break;
      case TRICH_SYNTAX_LANG_HTML:
        check_class_at(data, len, &spans, "<!DOCTYPE html", TRICH_SYNTAX_CLASS_CONSTANT,
                       "html doctype");
        check_class_at(data, len, &spans, "Small production HTML fixture",
                       TRICH_SYNTAX_CLASS_COMMENT, "html comment");
        check_class_at(data, len, &spans, "main", TRICH_SYNTAX_CLASS_TYPE,
                       "html tag");
        check_class_at(data, len, &spans, "class", TRICH_SYNTAX_CLASS_VARIABLE,
                       "html attribute");
        check_class_at(data, len, &spans, "panel", TRICH_SYNTAX_CLASS_STRING,
                       "html attribute string");
        break;
      case TRICH_SYNTAX_LANG_XML:
        check_class_at(data, len, &spans, "xml", TRICH_SYNTAX_CLASS_KEYWORD,
                       "xml declaration");
        check_class_at(data, len, &spans, "1.0", TRICH_SYNTAX_CLASS_NUMBER,
                       "xml version number");
        check_class_at(data, len, &spans, "UTF-8", TRICH_SYNTAX_CLASS_STRING,
                       "xml encoding string");
        check_class_at(data, len, &spans, "project", TRICH_SYNTAX_CLASS_TYPE,
                       "xml tag");
        check_class_at(data, len, &spans, "xmlns", TRICH_SYNTAX_CLASS_VARIABLE,
                       "xml attribute");
        check_class_at(data, len, &spans, "&amp;", TRICH_SYNTAX_CLASS_CONSTANT,
                       "xml entity");
        check_class_at(data, len, &spans, "Small production XML fixture",
                       TRICH_SYNTAX_CLASS_COMMENT, "xml comment");
        check_class_at(data, len, &spans, "raw <text> & symbols",
                       TRICH_SYNTAX_CLASS_STRING, "xml cdata");
        break;
      case TRICH_SYNTAX_LANG_MAKE:
        check_class_at(data, len, &spans, "Small production Makefile fixture",
                       TRICH_SYNTAX_CLASS_COMMENT, "make comment");
        check_class_at(data, len, &spans, "export", TRICH_SYNTAX_CLASS_KEYWORD,
                       "make keyword");
        check_class_at(data, len, &spans, "VERSION", TRICH_SYNTAX_CLASS_CONSTANT,
                       "make variable");
        check_class_at(data, len, &spans, "1.2.3", TRICH_SYNTAX_CLASS_NUMBER,
                       "make number");
        check_class_at(data, len, &spans, "\"release build\"",
                       TRICH_SYNTAX_CLASS_STRING, "make string");
        break;
      case TRICH_SYNTAX_LANG_CMAKE:
        check_class_at(data, len, &spans, "# Small production CMake fixture.",
                       TRICH_SYNTAX_CLASS_COMMENT, "cmake line comment");
        check_class_at(data, len, &spans, "#[[ Bracket comment",
                       TRICH_SYNTAX_CLASS_COMMENT, "cmake bracket comment");
        check_class_at(data, len, &spans, "cmake_minimum_required",
                       TRICH_SYNTAX_CLASS_FUNCTION, "cmake command");
        check_class_at(data, len, &spans, "if", TRICH_SYNTAX_CLASS_KEYWORD,
                       "cmake keyword");
        check_class_at(data, len, &spans, "\"Build tests\"", TRICH_SYNTAX_CLASS_STRING,
                       "cmake quoted argument");
        check_class_at(data, len, &spans, "[[bracket argument: ${TRICH_VERSION}]]",
                       TRICH_SYNTAX_CLASS_STRING, "cmake bracket argument");
        check_class_at(data, len, &spans, "11", TRICH_SYNTAX_CLASS_NUMBER,
                       "cmake number");
        {
          uint32_t vpos = find_bytes(data, len, "name}", 0);

          CHECK(vpos != UINT32_MAX &&
                byte_in_class_span(&spans, vpos, TRICH_SYNTAX_CLASS_VARIABLE),
                "cmake variable");
        }
        break;
      case TRICH_SYNTAX_LANG_CSS:
        check_class_at(data, len, &spans, "/* Small production CSS fixture. */",
                       TRICH_SYNTAX_CLASS_COMMENT, "css comment");
        check_class_at(data, len, &spans, "@import", TRICH_SYNTAX_CLASS_KEYWORD,
                       "css at-rule keyword");
        check_class_at(data, len, &spans, "url", TRICH_SYNTAX_CLASS_FUNCTION,
                       "css function");
        check_class_at(data, len, &spans, "\"theme.css\"",
                       TRICH_SYNTAX_CLASS_STRING, "css string");
        check_class_at(data, len, &spans, "body", TRICH_SYNTAX_CLASS_TYPE,
                       "css tag selector");
        check_class_at(data, len, &spans, "panel", TRICH_SYNTAX_CLASS_CONSTANT,
                       "css class selector name");
        check_class_at(data, len, &spans, "margin", TRICH_SYNTAX_CLASS_VARIABLE,
                       "css property");
        check_class_at(data, len, &spans, "1.5", TRICH_SYNTAX_CLASS_NUMBER,
                       "css number");
        check_class_at(data, len, &spans, "rem", TRICH_SYNTAX_CLASS_TYPE,
                       "css unit");
        check_class_at(data, len, &spans, "268bd2", TRICH_SYNTAX_CLASS_CONSTANT,
                       "css hex color");
        {
          uint32_t dot = find_bytes(data, len, ".panel", 0);

          CHECK(dot != UINT32_MAX &&
                byte_in_class_span(&spans, dot, TRICH_SYNTAX_CLASS_OPERATOR),
                "css class selector dot");
        }
        check_class_at(data, len, &spans, "rgba", TRICH_SYNTAX_CLASS_FUNCTION,
                       "css functional color");
        check_class_at(data, len, &spans, "!important", TRICH_SYNTAX_CLASS_KEYWORD,
                       "css important");
        check_class_at(data, len, &spans, "fade-in", TRICH_SYNTAX_CLASS_FUNCTION,
                       "css keyframes name");
        check_class_at(data, len, &spans, "hover", TRICH_SYNTAX_CLASS_KEYWORD,
                       "css pseudo class");
        check_class_at(data, len, &spans, "data-role", TRICH_SYNTAX_CLASS_VARIABLE,
                       "css attribute selector");
        check_class_at(data, len, &spans, "--accent-color",
                       TRICH_SYNTAX_CLASS_CONSTANT, "css custom property");
        break;
      default:
        break;
    }
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }
}

static void test_small_languages(void) {
  unsigned char *go;
  size_t go_len;
  trich_syntax_engine *e;
  trich_syntax_config cfg;
  trich_syntax_spans spans;
  trich_syntax_status st;
  uint64_t h1;

  go = load_fixture("small.go", &go_len);
  if (!go) return;
  trich_syntax_config_init(&cfg);
  e = trich_syntax_engine_new(&cfg);
  CHECK(e != NULL, "engine new");
  CHECK(trich_syntax_engine_revision(e) == 0, "initial revision");
  st = trich_syntax_set_text(e, go, go_len, TRICH_SYNTAX_LANG_GO);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "set small.go status ok: %s", trich_syntax_status_name(st));
  CHECK(trich_syntax_engine_revision(e) == 1, "revision 1");
  CHECK(trich_syntax_engine_language(e) == TRICH_SYNTAX_LANG_GO, "lang go");
  CHECK(!trich_syntax_engine_root_has_error(e), "small.go no root error");
  CHECK(trich_syntax_engine_last_status(e) == TRICH_SYNTAX_STATUS_OK, "last status ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)go_len, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "query small.go ok: %s (%s)",
        trich_syntax_status_name(st), spans.error);
  CHECK(spans.status == TRICH_SYNTAX_STATUS_OK && spans.state == TRICH_SYNTAX_STATE_OK,
        "spans state ok");
  CHECK(spans.reason == TRICH_SYNTAX_REASON_NONE, "reason none");
  CHECK(spans.revision == 1, "spans revision 1");
  CHECK(spans.window_start == 0 && spans.window_end == go_len, "full window");
  CHECK(spans.count > 20, "small.go spans >20 got %zu", spans.count);
  CHECK(spans.stats.unknown_capture_names == 0, "unknown captures 0");
  CHECK(spans.stats.captures_seen > 0, "captures seen");
  CHECK(spans.stats.span_coverage_pct == 100.0, "coverage 100 got %f",
        spans.stats.span_coverage_pct);
  CHECK(spans.stats.token_spans > 0, "token spans");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_COMMENT ] > 0, "comment span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_KEYWORD ] > 0, "keyword span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_STRING ] > 0, "string span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_NUMBER ] > 0, "number span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_TYPE ] > 0, "type span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_FUNCTION ] > 0, "function span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_VARIABLE ] > 0, "variable span");
  CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_OPERATOR ] > 0, "operator span");
  CHECK(validate_dense(go, go_len, &spans, 0, (uint32_t)go_len, 0, 1), "small.go dense utf8");
  h1 = spans_hash(&spans);
  trich_syntax_spans_free(&spans);
  CHECK(trich_syntax_engine_window_count(e) == 1, "window count 1");

  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)go_len, 1, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK && spans_hash(&spans) == h1, "repeat deterministic");
  CHECK(trich_syntax_engine_window_count(e) == 2, "window count 2");
  trich_syntax_spans_free(&spans);

  {
    uint32_t wc = trich_syntax_engine_window_count(e);

    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)go_len, 999, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_STALE_REVISION, "stale revision status");
    CHECK(spans.reason == TRICH_SYNTAX_REASON_REVISION_MISMATCH, "stale reason");
    CHECK(spans.state == TRICH_SYNTAX_STATE_ERROR && spans.count == 0, "stale empty error");
    CHECK(trich_syntax_engine_window_count(e) == wc, "stale does not count window");
    trich_syntax_spans_free(&spans);
  }
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, (uint32_t)go_len, 10, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_INVALID_ARG, "start > end invalid");
  trich_syntax_spans_free(&spans);
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, (uint32_t)go_len, (uint32_t)go_len, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK && spans.count == 0, "empty window");
  CHECK(spans.stats.line_bytes == 0 && spans.stats.span_coverage_pct == 100.0,
        "empty window stats");
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);
  free(go);

  {
    unsigned char *json;
    size_t jlen;
    unsigned char *cdata;
    size_t clen;

    json = load_fixture("small.json", &jlen);
    if (json) {
      e = trich_syntax_engine_new(&cfg);
      CHECK(trich_syntax_set_text(e, json, jlen, TRICH_SYNTAX_LANG_JSON) == TRICH_SYNTAX_STATUS_OK,
            "set json ok");
      trich_syntax_spans_init(&spans);
      st = trich_syntax_query_range(e, 0, (uint32_t)jlen, 0, &spans);
      CHECK(st == TRICH_SYNTAX_STATUS_OK, "query json ok: %s", spans.error);
      CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_STRING ] > 0, "json string");
      CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_NUMBER ] > 0, "json number");
      CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_CONSTANT ] > 0, "json constant");
      CHECK(validate_dense(json, jlen, &spans, 0, (uint32_t)jlen, 0, 1), "json dense");
      trich_syntax_spans_free(&spans);
      trich_syntax_engine_free(e);
      free(json);
    }
    cdata = load_fixture("c_small.c", &clen);
    if (cdata) {
      e = trich_syntax_engine_new(&cfg);
      CHECK(trich_syntax_set_text(e, cdata, clen, TRICH_SYNTAX_LANG_C) == TRICH_SYNTAX_STATUS_OK,
            "set c ok");
      trich_syntax_spans_init(&spans);
      st = trich_syntax_query_range(e, 0, (uint32_t)clen, 0, &spans);
      CHECK(st == TRICH_SYNTAX_STATUS_OK, "query c ok: %s", spans.error);
      CHECK(spans.stats.unknown_capture_names == 0, "c unknown 0");
      CHECK(validate_dense(cdata, clen, &spans, 0, (uint32_t)clen, 0, 1), "c dense");
      trich_syntax_spans_free(&spans);
      trich_syntax_engine_free(e);
      free(cdata);
    }
    {
      static const struct {
        const char *name;
        const char *fixture;
        trich_syntax_lang lang;
      } extra[] = {
        { "js", "small.js", TRICH_SYNTAX_LANG_JS },
        { "jsx", "small.jsx", TRICH_SYNTAX_LANG_JS },
        { "py", "small.py", TRICH_SYNTAX_LANG_PY }
      };
      size_t xi;

      for (xi = 0; xi < sizeof(extra) / sizeof(extra[0]); xi++) {
        unsigned char *xdata = load_fixture(extra[ xi ].fixture, &clen);

        if (!xdata) continue;
        e = trich_syntax_engine_new(&cfg);
        CHECK(trich_syntax_set_text(e, xdata, clen, extra[ xi ].lang) ==
                  TRICH_SYNTAX_STATUS_OK,
              "set %s ok", extra[ xi ].name);
        CHECK(!trich_syntax_engine_root_has_error(e), "%s no root error",
              extra[ xi ].name);
        trich_syntax_spans_init(&spans);
        st = trich_syntax_query_range(e, 0, (uint32_t)clen, 0, &spans);
        CHECK(st == TRICH_SYNTAX_STATUS_OK, "query %s ok: %s", extra[ xi ].name,
              spans.error);
        CHECK(spans.stats.unknown_capture_names == 0, "%s unknown 0",
              extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_COMMENT ] > 0,
              "%s comment", extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_KEYWORD ] > 0,
              "%s keyword", extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_STRING ] > 0,
              "%s string", extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_NUMBER ] > 0,
              "%s number", extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_FUNCTION ] > 0,
              "%s function", extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_VARIABLE ] > 0,
              "%s variable", extra[ xi ].name);
        CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_OPERATOR ] > 0,
              "%s operator", extra[ xi ].name);
        CHECK(validate_dense(xdata, clen, &spans, 0, (uint32_t)clen, 0, 1),
              "%s dense", extra[ xi ].name);
        trich_syntax_spans_free(&spans);
        trich_syntax_engine_free(e);
        free(xdata);
      }
    }
  }

  {
    const char *text = "hello\nworld\n";
    size_t tlen = strlen(text);

    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, text, tlen, TRICH_SYNTAX_LANG_PLAIN);
    CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "plain set degraded");
    CHECK(trich_syntax_engine_last_reason(e) == TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE,
          "plain reason");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)tlen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "plain query degraded");
    CHECK(spans.reason == TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, "plain query reason");
    CHECK(spans.state == TRICH_SYNTAX_STATE_DEGRADED, "plain state degraded");
    CHECK(spans.count == 2 && spans.stats.token_spans == 0, "plain dense spans");
    CHECK(validate_dense((const unsigned char *)text, tlen, &spans, 0, (uint32_t)tlen, 0, 1),
          "plain dense valid");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
  }
}

static void test_broken_random_utf8(void) {
  static const struct {
    const char *file;
    trich_syntax_lang lang;
  } broken[] = {
    { "broken_unterminated_string.go", TRICH_SYNTAX_LANG_GO },
    { "broken_unterminated_comment.go", TRICH_SYNTAX_LANG_GO },
    { "broken_missing_brace.go", TRICH_SYNTAX_LANG_GO },
    { "broken_js.js", TRICH_SYNTAX_LANG_JS },
    { "broken_py.py", TRICH_SYNTAX_LANG_PY },
    { "broken_sql.sql", TRICH_SYNTAX_LANG_SQL },
    { "broken_html.html", TRICH_SYNTAX_LANG_HTML },
    { "broken_xml.xml", TRICH_SYNTAX_LANG_XML },
    { "broken_make.mk", TRICH_SYNTAX_LANG_MAKE },
    { "broken_cmake.cmake", TRICH_SYNTAX_LANG_CMAKE },
    { "broken_css.css", TRICH_SYNTAX_LANG_CSS }
  };
  unsigned char *data;
  size_t len;
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_status st;
  size_t i;

  trich_syntax_config_init(&cfg);
  for (i = 0; i < sizeof(broken) / sizeof(broken[0]); i++) {
    data = load_fixture(broken[ i ].file, &len);
    if (!data) continue;
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, data, len, broken[ i ].lang);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "%s set ok (recovered): %s", broken[ i ].file,
          trich_syntax_status_name(st));
    CHECK(trich_syntax_engine_root_has_error(e), "%s root error true", broken[ i ].file);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "%s query ok: %s", broken[ i ].file, spans.error);
    CHECK(validate_dense(data, len, &spans, 0, (uint32_t)len, 0, 1),
          "%s dense", broken[ i ].file);
    CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_ERROR ] > 0,
          "%s error spans", broken[ i ].file);
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
  }

  {
    unsigned char *rnd = malloc(4096);
    uint64_t h1;
    uint64_t h2;

    fill_random(rnd, 4096, 20261220u);
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, rnd, 4096, TRICH_SYNTAX_LANG_GO);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "random set ok");
    CHECK(trich_syntax_engine_root_has_error(e), "random root error");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 4096, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK || st == TRICH_SYNTAX_STATUS_DEGRADED,
          "random query status: %s", trich_syntax_status_name(st));
    CHECK(validate_dense(rnd, 4096, &spans, 0, 4096,
                         spans.reason == TRICH_SYNTAX_REASON_SPAN_CAP, 0),
          "random dense");
    h1 = spans_hash(&spans);
    trich_syntax_spans_free(&spans);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 4096, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK || st == TRICH_SYNTAX_STATUS_DEGRADED,
          "random repeat status");
    h2 = spans_hash(&spans);
    CHECK(h1 == h2, "random repeat deterministic");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, rnd, 4096, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "random 2 set ok");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 4096, 0, &spans);
    CHECK((st == TRICH_SYNTAX_STATUS_OK || st == TRICH_SYNTAX_STATUS_DEGRADED) &&
          spans_hash(&spans) == h1, "random cross-engine deterministic");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(rnd);
  }

  {
    const unsigned char invalid[] =
        "package main\n\n// \xff\xfe\x80 invalid \xc3\x28\nvar s = \"ok \xff\"\nfunc f() {}\n";
    size_t ilen = sizeof(invalid) - 1;

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, invalid, ilen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "invalid utf8 set ok");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)ilen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK || st == TRICH_SYNTAX_STATUS_DEGRADED,
          "invalid utf8 query: %s", trich_syntax_status_name(st));
    CHECK(validate_dense(invalid, ilen, &spans, 0, (uint32_t)ilen,
                         spans.reason == TRICH_SYNTAX_REASON_SPAN_CAP, 0),
          "invalid utf8 dense");
    {
      int saw_ff = 0;
      size_t k;

      for (k = 0; k < spans.count; k++) {
        if (spans.items[ k ].start_byte <= 21 &&
            spans.items[ k ].end_byte > 21)
          saw_ff = 1;
      }
      CHECK(saw_ff, "invalid utf8 byte covered");
    }
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
  }

  {
    const unsigned char crlf[] = "package main\r\n\r\nfunc f() {\r\n\treturn\r\n}\r\n";
    size_t clen = sizeof(crlf) - 1;

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, crlf, clen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "crlf set ok");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)clen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "crlf query ok: %s", spans.error);
    CHECK(validate_dense(crlf, clen, &spans, 0, (uint32_t)clen, 0, 1), "crlf dense");
    CHECK(spans.stats.span_coverage_pct == 100.0 && spans.stats.line_bytes == clen - 5,
          "crlf coverage includes \\r bytes");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
  }

  {
    const char *empty = "";
    const char *newlines = "\n\n";

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, empty, 0, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "empty set ok");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 0, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK && spans.count == 0, "empty query 0 spans");
    CHECK(spans.stats.span_coverage_pct == 100.0, "empty coverage 100");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);

    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, newlines, 2, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "newlines set ok");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 2, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK && spans.count == 0, "newlines 0 spans");
    CHECK(spans.stats.line_bytes == 0 && spans.stats.span_coverage_pct == 100.0,
          "newlines line_bytes 0");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
  }
}

static void test_generated_limits_and_window(void) {
  unsigned char *ml;
  size_t mlen;
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_status st;
  uint32_t utf8_pos = 0;

  ml = load_fixture("multiline.go", &mlen);
  if (!ml) return;
  trich_syntax_config_init(&cfg);
  e = trich_syntax_engine_new(&cfg);
  CHECK(trich_syntax_set_text(e, ml, mlen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "multiline set ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)mlen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "multiline query ok: %s", spans.error);
  CHECK(validate_dense(ml, mlen, &spans, 0, (uint32_t)mlen, 0, 1), "multiline dense utf8");
  {
    size_t i;

    for (i = 0; i + 1 < mlen; i++) {
      if (ml[ i ] == 0xc3 && ml[ i + 1 ] == 0xa9) utf8_pos = (uint32_t)i;
    }
  }
  {
    size_t k;
    int saw_check = 0;
    int saw_pi = 0;

    for (k = 0; k < spans.count; k++) {
      if (spans.items[ k ].line == 6 || spans.items[ k ].line == 7)
        CHECK(spans.items[ k ].cls == TRICH_SYNTAX_CLASS_STRING,
              "multiline raw string line %u class", spans.items[ k ].line);
      if (spans.items[ k ].line == 9 || spans.items[ k ].line == 10)
        CHECK(spans.items[ k ].cls == TRICH_SYNTAX_CLASS_COMMENT,
              "multiline block comment line %u class", spans.items[ k ].line);
      if (bytes_contains(ml + spans.items[ k ].start_byte,
                         spans.items[ k ].end_byte - spans.items[ k ].start_byte,
                         "\xe2\x9c\x93", 3))
        saw_check = 1;
      if (bytes_contains(ml + spans.items[ k ].start_byte,
                         spans.items[ k ].end_byte - spans.items[ k ].start_byte,
                         "\xcf\x80", 2))
        saw_pi = 1;
    }
    CHECK(saw_check, "multiline checkmark token intact");
    CHECK(saw_pi, "multiline pi token intact");
  }
  trich_syntax_spans_free(&spans);

  CHECK(utf8_pos > 0, "multiline utf8 byte found");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, utf8_pos, utf8_pos + 2, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "utf8 window ok");
  CHECK(spans.window_start == utf8_pos && spans.window_end == utf8_pos + 2, "utf8 window exact");
  CHECK(validate_dense(ml, mlen, &spans, utf8_pos, utf8_pos + 2, 0, 1),
        "utf8 window dense boundaries");
  trich_syntax_spans_free(&spans);

  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, utf8_pos + 1, utf8_pos + 2, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "utf8 cut window ok");
  CHECK(spans.window_start == utf8_pos + 2 && spans.window_end == utf8_pos + 2,
        "utf8 cut snapped to boundary [%u,%u)", spans.window_start, spans.window_end);
  CHECK(spans.count == 0, "utf8 cut empty spans");
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);
  free(ml);

  {
    unsigned char *go;
    size_t glen;

    go = load_fixture("small.go", &glen);
    if (!go) return;
    trich_syntax_config_init(&cfg);
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
          "window small set");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 20, 80, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "window 20:80 ok: %s", spans.error);
    CHECK(spans.window_start == 20 && spans.window_end == 80, "window exact");
    CHECK(validate_dense(go, glen, &spans, 20, 80, 0, 1), "window clip dense");
    CHECK(spans.count > 0 && spans.stats.line_bytes > 0, "window spans");
    trich_syntax_spans_free(&spans);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, (uint32_t)glen - 5, (uint32_t)glen + 100, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK && spans.window_end == glen, "window clamp end");
    CHECK(validate_dense(go, glen, &spans, (uint32_t)glen - 5, (uint32_t)glen, 0, 1),
          "window clamp dense");
    trich_syntax_spans_free(&spans);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, (uint32_t)glen + 10, (uint32_t)glen + 20, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK && spans.window_start == glen &&
          spans.window_end == glen && spans.count == 0, "window beyond end empty");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(go);
  }

  {
    char *text = malloc(24000);
    size_t tlen;
    char *p = text;

    if (!text) return;
    p += sprintf(p, "package main\n");
    p += sprintf(p, "var s = \"");
    memset(p, 'a', 20000);
    p += 20000;
    p += sprintf(p, "\"\n");
    tlen = (size_t)(p - text);
    trich_syntax_config_init(&cfg);
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, text, tlen, TRICH_SYNTAX_LANG_GO);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "long line default allowed: %s",
          trich_syntax_status_name(st));
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)tlen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "long line query ok: %s", spans.error);
    CHECK(validate_dense((const unsigned char *)text, tlen, &spans, 0, (uint32_t)tlen, 0, 1),
          "long line dense");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);

    trich_syntax_config_init(&cfg);
    cfg.max_line_bytes = 100;
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, text, tlen, TRICH_SYNTAX_LANG_GO);
    CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "long line cap degraded");
    CHECK(trich_syntax_engine_last_reason(e) == TRICH_SYNTAX_REASON_MAX_LINE_BYTES,
          "long line reason");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)tlen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED &&
          spans.reason == TRICH_SYNTAX_REASON_MAX_LINE_BYTES, "long line query degrade");
    CHECK(spans.stats.token_spans == 0 && spans.state == TRICH_SYNTAX_STATE_DEGRADED,
          "long line plain degrade");
    CHECK(validate_dense((const unsigned char *)text, tlen, &spans, 0, (uint32_t)tlen, 0, 1),
          "long line degraded dense");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(text);
  }

  {
    trich_syntax_config_init(&cfg);
    cfg.max_source_bytes = 10;
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, "0123456789abcdef", 16, TRICH_SYNTAX_LANG_GO);
    CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "max source degraded");
    CHECK(trich_syntax_engine_last_reason(e) == TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES,
          "max source reason");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 16, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED &&
          spans.reason == TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES, "max source query degrade");
    CHECK(spans.count == 1 && spans.stats.token_spans == 0, "max source plain");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
  }
}

static void test_caps_windows_timeout(void) {
  unsigned char *go;
  size_t glen;
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_status st;

  go = load_fixture("small.go", &glen);
  if (!go) return;

  trich_syntax_config_init(&cfg);
  cfg.max_captures = 0;
  e = trich_syntax_engine_new(&cfg);
  CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "cap set ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "capture cap status");
  CHECK(spans.reason == TRICH_SYNTAX_REASON_CAPTURE_CAP && spans.state == TRICH_SYNTAX_STATE_DEGRADED,
        "capture cap reason/state");
  CHECK(spans.stats.captures_capped == 1 && spans.stats.token_spans == 0,
        "capture cap plain fallback");
  CHECK(strstr(spans.error, "capture") != NULL, "capture cap error string");
  CHECK(validate_dense(go, glen, &spans, 0, (uint32_t)glen, 0, 1), "capture cap dense");
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);

  trich_syntax_config_init(&cfg);
  cfg.max_captures = 3;
  e = trich_syntax_engine_new(&cfg);
  CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "cap3 set ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED &&
        spans.reason == TRICH_SYNTAX_REASON_CAPTURE_CAP, "cap3 degrade");
  CHECK(spans.stats.captures_accepted <= 3 && spans.stats.captures_capped == 1,
        "cap3 accepted <=3: %u", spans.stats.captures_accepted);
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);

  trich_syntax_config_init(&cfg);
  cfg.max_spans = 4;
  e = trich_syntax_engine_new(&cfg);
  CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "span cap set ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "span cap status degraded");
  CHECK(spans.state == TRICH_SYNTAX_STATE_TRUNCATED &&
        spans.reason == TRICH_SYNTAX_REASON_SPAN_CAP, "span cap truncated/reason");
  CHECK(spans.count <= 4 && spans.stats.spans_truncated == 1, "span cap count/flag");
  CHECK(validate_dense(go, glen, &spans, 0, (uint32_t)glen, 1, 1), "span cap prefix dense");
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);

  trich_syntax_config_init(&cfg);
  cfg.max_spans_per_line = 2;
  e = trich_syntax_engine_new(&cfg);
  CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "line cap set ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED, "line cap status");
  CHECK(spans.reason == TRICH_SYNTAX_REASON_LINE_SPAN_CAP &&
        spans.stats.lines_degraded > 0, "line cap reason/count");
  CHECK(validate_dense(go, glen, &spans, 0, (uint32_t)glen, 0, 1), "line cap dense");
  {
    size_t i;
    uint32_t max_per_line = 0;
    uint32_t cur_line = 0;
    uint32_t cur_count = 0;

    for (i = 0; i < spans.count; i++) {
      if (spans.items[ i ].line != cur_line) {
        if (cur_count > max_per_line) max_per_line = cur_count;
        cur_line = spans.items[ i ].line;
        cur_count = 1;
      } else {
        cur_count++;
      }
    }
    if (cur_count > max_per_line) max_per_line = cur_count;
    CHECK(max_per_line <= 2, "line cap max spans/line %u", max_per_line);
  }
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);

  trich_syntax_config_init(&cfg);
  cfg.max_windows = 2;
  e = trich_syntax_engine_new(&cfg);
  CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "windows set ok");
  trich_syntax_spans_init(&spans);
  CHECK(trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans) == TRICH_SYNTAX_STATUS_OK,
        "window 1 ok");
  trich_syntax_spans_free(&spans);
  trich_syntax_spans_init(&spans);
  CHECK(trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans) == TRICH_SYNTAX_STATUS_OK,
        "window 2 ok");
  trich_syntax_spans_free(&spans);
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_DEGRADED &&
        spans.reason == TRICH_SYNTAX_REASON_MAX_WINDOWS, "window 3 max_windows degrade");
  CHECK(spans.stats.token_spans == 0 &&
        validate_dense(go, glen, &spans, 0, (uint32_t)glen, 0, 1),
        "max_windows plain dense");
  trich_syntax_spans_free(&spans);
  CHECK(trich_syntax_set_text(e, go, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
        "windows reset set ok");
  trich_syntax_spans_init(&spans);
  CHECK(trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans) == TRICH_SYNTAX_STATUS_OK,
        "window reset ok");
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);
  free(go);

  {
    char *big;
    size_t blen;

    big = make_go_text(1024 * 1024, &blen);
    if (!big) return;
    trich_syntax_config_init(&cfg);
    cfg.timeout_ms = 0.1;
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, big, blen, TRICH_SYNTAX_LANG_GO);
    CHECK(st == TRICH_SYNTAX_STATUS_TIMEOUT, "parse timeout status: %s",
          trich_syntax_status_name(st));
    CHECK(trich_syntax_engine_last_reason(e) == TRICH_SYNTAX_REASON_PARSE_TIMEOUT,
          "parse timeout reason");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)blen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_TIMEOUT &&
          spans.reason == TRICH_SYNTAX_REASON_PARSE_TIMEOUT, "query parse_timeout degrade");
    CHECK(spans.stats.token_spans == 0 && spans.state == TRICH_SYNTAX_STATE_DEGRADED,
          "parse timeout plain fallback");
    CHECK(validate_dense((const unsigned char *)big, blen, &spans, 0, (uint32_t)blen, 0, 1),
          "parse timeout plain dense");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);

    trich_syntax_config_init(&cfg);
    e = trich_syntax_engine_new(&cfg);
    st = trich_syntax_set_text(e, big, blen, TRICH_SYNTAX_LANG_GO);
    CHECK(st == TRICH_SYNTAX_STATUS_OK, "1mb set ok for query timeout");
    cfg.timeout_ms = 0.1;
    CHECK(trich_syntax_engine_set_config(e, &cfg) == 0, "set config timeout");
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)blen, 0, &spans);
    CHECK(st == TRICH_SYNTAX_STATUS_TIMEOUT, "query timeout status: %s",
          trich_syntax_status_name(st));
    CHECK(spans.reason == TRICH_SYNTAX_REASON_QUERY_TIMEOUT ||
          spans.reason == TRICH_SYNTAX_REASON_NORMALIZE_TIMEOUT, "query timeout reason: %s",
          trich_syntax_reason_name(spans.reason));
    CHECK(spans.stats.token_spans == 0 && spans.state == TRICH_SYNTAX_STATE_DEGRADED,
          "query timeout plain fallback");
    CHECK(validate_dense((const unsigned char *)big, blen, &spans, 0, (uint32_t)blen, 0, 1),
          "query timeout plain dense");
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(big);
  }
}

static void test_incremental(void) {
  const char *base = "package main\n\nfunc f() int {\n\treturn 1\n}\n";
  size_t blen = strlen(base);
  const char *repl = "\"abc\"";
  size_t rlen = strlen(repl);
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_changes changes;
  trich_syntax_edit edit;
  trich_syntax_status st;
  uint32_t pos = 0;
  size_t i;
  unsigned char *text = malloc(4096);
  size_t tlen = blen;

  if (!text) return;
  memcpy(text, base, blen + 1);
  for (i = 0; i + 1 < blen; i++) {
    if (text[ i ] == '1') {
      pos = (uint32_t)i;
      break;
    }
  }
  trich_syntax_config_init(&cfg);
  e = trich_syntax_engine_new(&cfg);
  st = trich_syntax_set_text(e, text, tlen, TRICH_SYNTAX_LANG_GO);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "inc base set ok");
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)tlen, 0, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK && validate_dense(text, tlen, &spans, 0, (uint32_t)tlen, 0, 1),
        "inc base query dense");
  {
    int saw_number = 0;

    for (i = 0; i < spans.count; i++)
      if (spans.items[ i ].start_byte == pos && spans.items[ i ].end_byte == pos + 1 &&
          spans.items[ i ].cls == TRICH_SYNTAX_CLASS_NUMBER)
        saw_number = 1;
    CHECK(saw_number, "inc base number span");
  }
  trich_syntax_spans_free(&spans);

  CHECK(trich_syntax_edit_init(&edit, text, tlen, pos, pos + 1, repl, rlen) == 0,
        "edit init replace");
  CHECK(edit.new_end_byte == pos + (uint32_t)rlen, "edit new_end_byte");
  CHECK(edit.start_row == 3 && edit.start_col == 8, "edit start point %u:%u",
        edit.start_row, edit.start_col);
  CHECK(edit.old_end_row == 3 && edit.old_end_col == 9, "edit old_end point");
  CHECK(edit.new_end_row == 3 && edit.new_end_col == 13, "edit new_end point");
  memmove(text + pos + rlen, text + pos + 1, tlen - (pos + 1));
  memcpy(text + pos, repl, rlen);
  tlen = tlen - 1 + rlen;
  text[ tlen ] = 0;

  trich_syntax_changes_init(&changes);
  st = trich_syntax_apply_edit(e, &edit, &changes);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "apply edit status: %s err=%s",
        trich_syntax_status_name(st), trich_syntax_engine_last_error(e));
  CHECK(trich_syntax_engine_revision(e) == 2, "edit revision 2");
  CHECK(changes.revision == 2, "changes revision 2");
  CHECK(changes.count >= 1, "changed ranges >=1");
  {
    int covers = 0;
    uint64_t bytes = 0;

    for (i = 0; i < changes.count; i++) {
      bytes += changes.ranges[ i ].end_byte - changes.ranges[ i ].start_byte;
      if (changes.ranges[ i ].start_byte <= pos &&
          changes.ranges[ i ].end_byte >= pos + rlen)
        covers = 1;
    }
    CHECK(covers && bytes > 0, "changed ranges cover edit (%u ranges)", (unsigned)changes.count);
  }
  trich_syntax_changes_free(&changes);

  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, 0, (uint32_t)tlen, 2, &spans);
  CHECK(st == TRICH_SYNTAX_STATUS_OK, "post edit query ok: %s", spans.error);
  CHECK(validate_dense(text, tlen, &spans, 0, (uint32_t)tlen, 0, 1), "post edit dense");
  {
    int saw_string = 0;
    int old_number = 0;

    for (i = 0; i < spans.count; i++) {
      if (spans.items[ i ].cls == TRICH_SYNTAX_CLASS_STRING &&
          spans.items[ i ].start_byte <= pos &&
          spans.items[ i ].end_byte >= pos + rlen)
        saw_string = 1;
      if (spans.items[ i ].start_byte == pos && spans.items[ i ].end_byte == pos + 1 &&
          spans.items[ i ].cls == TRICH_SYNTAX_CLASS_NUMBER)
        old_number = 1;
    }
    CHECK(saw_string && !old_number, "post edit span updated to string");
  }
  trich_syntax_spans_free(&spans);

  {
    const char *ins = "// new\n";
    size_t ilen = strlen(ins);
    unsigned char *next = malloc(tlen + ilen + 1);

    if (next) {
      memcpy(next, ins, ilen);
      memcpy(next + ilen, text, tlen);
      text = next;
      tlen += ilen;
      memset(&edit, 0, sizeof(edit));
      CHECK(trich_syntax_edit_init(&edit, next + ilen, tlen - ilen, 0, 0, ins, ilen) == 0,
            "edit init insert top");
      CHECK(edit.new_end_row == 1 && edit.new_end_col == 0, "multi-line edit point");
      trich_syntax_changes_init(&changes);
      st = trich_syntax_apply_edit(e, &edit, &changes);
      CHECK(st == TRICH_SYNTAX_STATUS_OK, "insert edit ok: %s", trich_syntax_engine_last_error(e));
      CHECK(trich_syntax_engine_revision(e) == 3, "edit revision 3");
      trich_syntax_changes_free(&changes);
      trich_syntax_spans_init(&spans);
      st = trich_syntax_query_range(e, 0, (uint32_t)tlen, 3, &spans);
      CHECK(st == TRICH_SYNTAX_STATUS_OK, "insert query ok: %s", spans.error);
      CHECK(validate_dense(text, tlen, &spans, 0, (uint32_t)tlen, 0, 1), "insert dense");
      {
        int saw_comment = 0;
        size_t k;

        for (k = 0; k < spans.count; k++)
          if (spans.items[ k ].cls == TRICH_SYNTAX_CLASS_COMMENT &&
              spans.items[ k ].start_byte == 0 && spans.items[ k ].end_byte == ilen - 1)
            saw_comment = 1;
        CHECK(saw_comment, "insert comment span at top");
      }
      trich_syntax_spans_free(&spans);
    }
  }

  {
    uint64_t rev = trich_syntax_engine_revision(e);
    unsigned char bad[ 1 ] = { 0 };

    memset(&edit, 0, sizeof(edit));
    edit.start_byte = 0;
    edit.old_end_byte = 1;
    edit.new_end_byte = 99;
    edit.replacement = bad;
    edit.replacement_len = 1;
    trich_syntax_changes_init(&changes);
    st = trich_syntax_apply_edit(e, &edit, &changes);
    CHECK(st == TRICH_SYNTAX_STATUS_INVALID_ARG, "bad edit invalid arg");
    CHECK(trich_syntax_engine_revision(e) == rev, "bad edit keeps revision");
    trich_syntax_changes_free(&changes);
  }

  trich_syntax_engine_free(e);
  free(text);

  /* Incremental edit with a production SQL grammar. */
  {
    const char *base = "SELECT 1 FROM users;\n";
    const char *repl = "'ok'";
    size_t blen = strlen(base);
    size_t rlen = strlen(repl);
    char buf[ 128 ];
    uint32_t pos;
    trich_syntax_spans spans;

    memcpy(buf, base, blen + 1);
    pos = find_bytes((const unsigned char *)buf, blen, "1", 0);
    trich_syntax_config_init(&cfg);
    e = trich_syntax_engine_new(&cfg);
    CHECK(trich_syntax_set_text(e, buf, blen, TRICH_SYNTAX_LANG_SQL) == TRICH_SYNTAX_STATUS_OK,
          "sql inc base set ok");
    trich_syntax_spans_init(&spans);
    CHECK(trich_syntax_query_range(e, 0, (uint32_t)blen, 0, &spans) == TRICH_SYNTAX_STATUS_OK &&
          validate_dense((const unsigned char *)buf, blen, &spans, 0, (uint32_t)blen, 0, 1),
          "sql inc base dense");
    CHECK(byte_in_class_span(&spans, pos, TRICH_SYNTAX_CLASS_NUMBER),
          "sql inc base number");
    trich_syntax_spans_free(&spans);
    memset(&edit, 0, sizeof(edit));
    CHECK(trich_syntax_edit_init(&edit, buf, blen, pos, pos + 1, repl, rlen) == 0,
          "sql inc edit init");
    memmove(buf + pos + rlen, buf + pos + 1, blen - (pos + 1));
    memcpy(buf + pos, repl, rlen);
    blen = blen - 1 + rlen;
    buf[ blen ] = '\0';
    trich_syntax_changes_init(&changes);
    CHECK(trich_syntax_apply_edit(e, &edit, &changes) == TRICH_SYNTAX_STATUS_OK,
          "sql inc edit apply: %s", trich_syntax_engine_last_error(e));
    trich_syntax_changes_free(&changes);
    trich_syntax_spans_init(&spans);
    CHECK(trich_syntax_query_range(e, 0, (uint32_t)blen, 0, &spans) == TRICH_SYNTAX_STATUS_OK,
          "sql inc query ok: %s", spans.error);
    CHECK(validate_dense((const unsigned char *)buf, blen, &spans, 0, (uint32_t)blen, 0, 1),
          "sql inc dense");
    CHECK(span_class_covers(&spans, pos, pos + (uint32_t)rlen, TRICH_SYNTAX_CLASS_STRING),
          "sql inc string updated");
    trich_syntax_spans_free(&spans);
    {
      const char *add = "SELECT 2;\n";
      size_t addlen = strlen(add);

      CHECK(blen + addlen < sizeof(buf), "sql inc append fits");
      memset(&edit, 0, sizeof(edit));
      CHECK(trich_syntax_edit_init(&edit, buf, blen, (uint32_t)blen,
                                  (uint32_t)blen, add, addlen) == 0,
            "sql inc append init");
      memcpy(buf + blen, add, addlen);
      blen += addlen;
      buf[ blen ] = '\0';
      trich_syntax_changes_init(&changes);
      CHECK(trich_syntax_apply_edit(e, &edit, &changes) == TRICH_SYNTAX_STATUS_OK,
            "sql inc append apply: %s", trich_syntax_engine_last_error(e));
      CHECK(changes.count >= 1, "sql inc append changed ranges");
      trich_syntax_changes_free(&changes);
      trich_syntax_spans_init(&spans);
      CHECK(trich_syntax_query_range(e, 0, (uint32_t)blen, 0, &spans) ==
                TRICH_SYNTAX_STATUS_OK, "sql inc append query: %s", spans.error);
      CHECK(validate_dense((const unsigned char *)buf, blen, &spans, 0,
                           (uint32_t)blen, 0, 1), "sql inc append dense");
      CHECK(spans.stats.span_class_counts[ TRICH_SYNTAX_CLASS_NUMBER ] > 0,
            "sql inc append number");
      trich_syntax_spans_free(&spans);
    }
    trich_syntax_engine_free(e);
  }
}

static void test_determinism_memory(void) {
  const trich_syntax_lang langs[] = {
    TRICH_SYNTAX_LANG_GO, TRICH_SYNTAX_LANG_JSON, TRICH_SYNTAX_LANG_C, TRICH_SYNTAX_LANG_GO
  };
  const char *names[] = { "small.go", "small.json", "c_small.c", "multiline.go" };
  size_t fi;

  for (fi = 0; fi < 4; fi++) {
    size_t len = 0;
    unsigned char *d2 = load_fixture(names[ fi ], &len);

    if (!d2) continue;
    {
      trich_syntax_config cfg;
      trich_syntax_engine *e1;
      trich_syntax_engine *e2;
      trich_syntax_spans s1;
      trich_syntax_spans s2;
      uint64_t h1;
      uint64_t h2;

      trich_syntax_config_init(&cfg);
      e1 = trich_syntax_engine_new(&cfg);
      e2 = trich_syntax_engine_new(&cfg);
      CHECK(trich_syntax_set_text(e1, d2, len, langs[ fi ]) == TRICH_SYNTAX_STATUS_OK,
            "%s e1 set", names[ fi ]);
      CHECK(trich_syntax_set_text(e2, d2, len, langs[ fi ]) == TRICH_SYNTAX_STATUS_OK,
            "%s e2 set", names[ fi ]);
      trich_syntax_spans_init(&s1);
      trich_syntax_spans_init(&s2);
      CHECK(trich_syntax_query_range(e1, 0, (uint32_t)len, 0, &s1) == TRICH_SYNTAX_STATUS_OK,
            "%s e1 query", names[ fi ]);
      CHECK(trich_syntax_query_range(e2, 0, (uint32_t)len, 0, &s2) == TRICH_SYNTAX_STATUS_OK,
            "%s e2 query", names[ fi ]);
      h1 = spans_hash(&s1);
      h2 = spans_hash(&s2);
      CHECK(h1 == h2 && s1.count == s2.count, "%s deterministic across engines", names[ fi ]);
      trich_syntax_spans_free(&s1);
      trich_syntax_spans_free(&s2);
      trich_syntax_engine_free(e1);
      trich_syntax_engine_free(e2);
    }
    free(d2);
  }

  {
    size_t glen = 0;
    unsigned char *g2 = load_fixture("small.go", &glen);
    long rss_before;
    long rss_after;
    long peak_before;
    int i;

    if (!g2) return;
    trich_syntax_config cfg;

    trich_syntax_config_init(&cfg);
    for (i = 0; i < 8; i++) {
      trich_syntax_engine *e = trich_syntax_engine_new(&cfg);
      trich_syntax_spans spans;

      trich_syntax_spans_init(&spans);
      trich_syntax_set_text(e, g2, glen, TRICH_SYNTAX_LANG_GO);
      trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans);
      trich_syntax_spans_free(&spans);
      trich_syntax_engine_free(e);
    }
    rss_before = current_rss_kb();
    peak_before = peak_rss_kb();
    for (i = 0; i < 64; i++) {
      trich_syntax_engine *e = trich_syntax_engine_new(&cfg);
      trich_syntax_spans spans;

      trich_syntax_spans_init(&spans);
      CHECK(trich_syntax_set_text(e, g2, glen, TRICH_SYNTAX_LANG_GO) == TRICH_SYNTAX_STATUS_OK,
            "cycle set ok");
      CHECK(trich_syntax_query_range(e, 0, (uint32_t)glen, 0, &spans) == TRICH_SYNTAX_STATUS_OK,
            "cycle query ok");
      trich_syntax_spans_free(&spans);
      trich_syntax_engine_free(e);
    }
    rss_after = current_rss_kb();
    printf("engine lifecycle cycles=64 rss_before_kb=%ld rss_after_kb=%ld "
           "peak_before_kb=%ld peak_after_kb=%ld\n",
           rss_before, rss_after, peak_before, peak_rss_kb());
    CHECK(rss_after - rss_before < 8192, "create/destroy RSS growth bounded: %ld -> %ld",
          rss_before, rss_after);
    free(g2);
  }
}

typedef struct {
  const unsigned char *data;
  size_t len;
  trich_syntax_lang lang;
  uint64_t expected_hash;
  int iterations;
  int failures;
  const char *name;
} ThreadArg;

static void *concurrent_thread(void *arg) {
  ThreadArg *ta = arg;
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  int i;

  trich_syntax_config_init(&cfg);
  cfg.max_windows = 0;
  e = trich_syntax_engine_new(&cfg);
  if (!e) {
    ta->failures++;
    return NULL;
  }
  for (i = 0; i < ta->iterations; i++) {
    trich_syntax_spans spans;
    trich_syntax_status st;

    if (trich_syntax_set_text(e, ta->data, ta->len, ta->lang) != TRICH_SYNTAX_STATUS_OK) {
      ta->failures++;
      break;
    }
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)ta->len, 0, &spans);
    if (st != TRICH_SYNTAX_STATUS_OK || spans_hash(&spans) != ta->expected_hash) {
      fprintf(stderr, "concurrent %s iter %d failed status=%s hash=%llu expected=%llu\n",
              ta->name, i, trich_syntax_status_name(st),
              (unsigned long long)spans_hash(&spans),
              (unsigned long long)ta->expected_hash);
      ta->failures++;
    }
    trich_syntax_spans_free(&spans);
  }
  trich_syntax_engine_free(e);
  return NULL;
}

static uint64_t single_hash(const unsigned char *data, size_t len, trich_syntax_lang lang) {
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  uint64_t h = 0;

  trich_syntax_config_init(&cfg);
  e = trich_syntax_engine_new(&cfg);
  trich_syntax_spans_init(&spans);
  if (trich_syntax_set_text(e, data, len, lang) == TRICH_SYNTAX_STATUS_OK &&
      trich_syntax_query_range(e, 0, (uint32_t)len, 0, &spans) == TRICH_SYNTAX_STATUS_OK)
    h = spans_hash(&spans);
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);
  return h;
}

static void test_concurrency(void) {
  static const struct {
    const char *file;
    const char *name;
    trich_syntax_lang lang;
  } files[] = {
    { "small.go", "go", TRICH_SYNTAX_LANG_GO },
    { "small.json", "json", TRICH_SYNTAX_LANG_JSON },
    { "c_small.c", "c", TRICH_SYNTAX_LANG_C },
    { "small.js", "js", TRICH_SYNTAX_LANG_JS },
    { "small.py", "py", TRICH_SYNTAX_LANG_PY },
    { "small.sql", "sql", TRICH_SYNTAX_LANG_SQL },
    { "small.html", "html", TRICH_SYNTAX_LANG_HTML },
    { "small.xml", "xml", TRICH_SYNTAX_LANG_XML },
    { "Makefile", "make", TRICH_SYNTAX_LANG_MAKE },
    { "CMakeLists.txt", "cmake", TRICH_SYNTAX_LANG_CMAKE },
    { "small.css", "css", TRICH_SYNTAX_LANG_CSS }
  };
  enum { NFLAGS = 11 };
  unsigned char *owned[ NFLAGS ];
  size_t lens[ NFLAGS ];
  pthread_t threads[ NFLAGS ];
  ThreadArg args[ NFLAGS ];
  size_t i;
  int missing = 0;

  memset(owned, 0, sizeof(owned));
  memset(lens, 0, sizeof(lens));
  for (i = 0; i < NFLAGS; i++) {
    owned[ i ] = load_fixture(files[ i ].file, &lens[ i ]);
    if (!owned[ i ]) missing = 1;
  }
  if (!missing) {
    memset(args, 0, sizeof(args));
    for (i = 0; i < NFLAGS; i++) {
      uint64_t h = single_hash(owned[ i ], lens[ i ], files[ i ].lang);

      args[ i ] = (ThreadArg){ owned[ i ], lens[ i ], files[ i ].lang, h, 30, 0,
                               files[ i ].name };
      CHECK(pthread_create(&threads[ i ], NULL, concurrent_thread, &args[ i ]) == 0,
            "pthread_create %zu", i);
    }
    for (i = 0; i < NFLAGS; i++) pthread_join(threads[ i ], NULL);
    for (i = 0; i < NFLAGS; i++)
      CHECK(args[ i ].failures == 0, "concurrent %s failures=%d", args[ i ].name,
            args[ i ].failures);
  }
  for (i = 0; i < NFLAGS; i++) free(owned[ i ]);
}

typedef struct {
  trich_syntax_engine *engine;
  long delay_ms;
} CancelArg;

static void *cancel_engine_thread(void *p) {
  CancelArg *arg = p;
  struct timespec ts;

  ts.tv_sec = arg->delay_ms / 1000;
  ts.tv_nsec = (arg->delay_ms % 1000) * 1000000L;
  nanosleep(&ts, NULL);
  trich_syntax_engine_cancel(arg->engine);
  return NULL;
}

static void test_worker(void) {
  size_t glen = 0;
  unsigned char *g2 = load_fixture("small.go", &glen);
  trich_syntax_config cfg;
  trich_syntax_worker *w;
  trich_syntax_worker_result res;
  trich_syntax_status st;

  if (!g2) return;

  trich_syntax_config_init(&cfg);
  cfg.max_windows = 0;
  w = trich_syntax_worker_new(&cfg);
  CHECK(w != NULL, "worker new");
  CHECK(trich_syntax_worker_set_text(w, g2, glen, TRICH_SYNTAX_LANG_GO, 0, (uint32_t)glen) == 0,
        "worker submit set");
  CHECK(trich_syntax_worker_busy(w), "worker busy after submit");
  CHECK(trich_syntax_worker_set_text(w, g2, glen, TRICH_SYNTAX_LANG_GO, 0, (uint32_t)glen) != 0,
        "worker rejects second job while busy");
  trich_syntax_worker_result_init(&res);
  CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0, "worker wait small done");
  CHECK(res.spans.status == TRICH_SYNTAX_STATUS_OK &&
        res.spans.state == TRICH_SYNTAX_STATE_OK, "worker small status %s",
        trich_syntax_status_name(res.spans.status));
  CHECK(res.spans.count > 20, "worker small spans");
  CHECK(validate_dense(g2, glen, &res.spans, 0, (uint32_t)glen, 0, 1), "worker small dense");
  CHECK(!trich_syntax_worker_busy(w), "worker idle after wait");
  trich_syntax_worker_result_free(&res);

  {
    char *text = malloc(4096);
    size_t tlen;
    int i;

    if (!text) {
      trich_syntax_worker_free(w);
      free(g2);
      return;
    }
    memcpy(text, "package main\nvar v = 1\n", 22);
    tlen = 22;
    CHECK(trich_syntax_worker_set_text(w, text, tlen, TRICH_SYNTAX_LANG_GO, 0, (uint32_t)tlen) == 0,
          "worker edit base submit");
    trich_syntax_worker_result_init(&res);
    CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0 &&
          res.spans.status == TRICH_SYNTAX_STATUS_OK, "worker edit base ok");
    trich_syntax_worker_result_free(&res);
    for (i = 0; i < 20; i++) {
      char add[ 32 ];
      size_t addlen = (size_t)snprintf(add, sizeof(add), "// c%d\n", i);
      trich_syntax_edit edit;
      uint64_t rev_before = trich_syntax_engine_revision(NULL);

      (void)rev_before;
      if (tlen + addlen + 1 >= 4096) break;
      CHECK(trich_syntax_edit_init(&edit, text, tlen, (uint32_t)tlen, (uint32_t)tlen,
                                  add, addlen) == 0, "worker edit init");
      memcpy(text + tlen, add, addlen);
      tlen += addlen;
      text[ tlen ] = 0;
      CHECK(trich_syntax_worker_apply_edit(w, &edit, 0, (uint32_t)tlen) == 0,
            "worker edit submit %d", i);
      trich_syntax_worker_result_init(&res);
      CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0, "worker edit wait %d", i);
      CHECK(res.spans.status == TRICH_SYNTAX_STATUS_OK, "worker edit status %d: %s",
            i, trich_syntax_status_name(res.spans.status));
      CHECK(res.changed_range_count > 0, "worker edit changed ranges %d", i);
      CHECK(validate_dense((const unsigned char *)text, tlen, &res.spans, 0,
                           (uint32_t)tlen, 0, 1), "worker edit dense %d", i);
      trich_syntax_worker_result_free(&res);
    }
    free(text);
  }
  trich_syntax_worker_free(w);

  {
    char *big;
    size_t blen;
    long rss_warm;
    long rss_after;
    long threads_base;
    int i;

    big = make_go_text(10 * 1024 * 1024, &blen);
    if (!big) {
      free(g2);
      return;
    }
    {
      size_t lines = 0;
      size_t k;

      for (k = 0; k < blen; k++)
        if (big[ k ] == '\n') lines++;
      if (blen > 0 && big[ blen - 1 ] != '\n') lines++;
      printf("worker 10mb fixture bytes=%zu lines=%zu\n", blen, lines);
    }

    /* Public engine cancel from another thread during a 10MB parse. */
    {
      trich_syntax_engine *e;
      pthread_t ct;
      CancelArg ca;
      trich_syntax_spans spans;
      double t0 = now_ms();

      trich_syntax_config_init(&cfg);
      cfg.max_spans = 256;
      cfg.max_captures = 100000;
      cfg.max_windows = 0;
      cfg.timeout_ms = 0.0;
      e = trich_syntax_engine_new(&cfg);
      ca.engine = e;
      ca.delay_ms = 2;
      CHECK(pthread_create(&ct, NULL, cancel_engine_thread, &ca) == 0, "cancel thread create");
      st = trich_syntax_set_text(e, big, blen, TRICH_SYNTAX_LANG_GO);
      pthread_join(ct, NULL);
      CHECK(st == TRICH_SYNTAX_STATUS_CANCELLED, "engine cancel status %s",
            trich_syntax_status_name(st));
      CHECK(trich_syntax_engine_last_reason(e) == TRICH_SYNTAX_REASON_CANCELLED,
            "engine cancel reason");
      trich_syntax_spans_init(&spans);
      st = trich_syntax_query_range(e, 0, 1024, 0, &spans);
      CHECK(st == TRICH_SYNTAX_STATUS_CANCELLED && spans.stats.token_spans == 0,
            "engine cancel query plain");
      trich_syntax_spans_free(&spans);
      trich_syntax_engine_free(e);
      printf("engine 10mb external_cancel wall_ms=%.3f status=%s\n",
             now_ms() - t0, trich_syntax_status_name(st));
    }

    /* External cancel of a 10MB worker parse (timeout disabled). */
    trich_syntax_config_init(&cfg);
    cfg.max_spans = 1024;
    cfg.max_captures = 100000;
    cfg.max_windows = 0;
    cfg.timeout_ms = 0.0;
    w = trich_syntax_worker_new(&cfg);
    CHECK(w != NULL, "worker cancel new");
    {
      double t0 = now_ms();

      CHECK(trich_syntax_worker_set_text(w, big, blen, TRICH_SYNTAX_LANG_GO, 0, 4096) == 0,
            "worker cancel submit");
      trich_syntax_worker_result_init(&res);
      CHECK(trich_syntax_worker_wait(w, 5, &res) == 1, "worker still busy after 5ms");
      CHECK(trich_syntax_worker_cancel(w) == 0, "worker cancel call");
      CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0, "worker cancel finishes");
      printf("worker 10mb cancel wall_ms=%.3f ", now_ms() - t0);
    }
    CHECK(res.spans.status == TRICH_SYNTAX_STATUS_CANCELLED,
          "worker cancel status %s", trich_syntax_status_name(res.spans.status));
    CHECK(res.spans.state == TRICH_SYNTAX_STATE_DEGRADED &&
          res.spans.reason == TRICH_SYNTAX_REASON_CANCELLED, "worker cancel state/reason");
    CHECK(res.spans.stats.token_spans == 0 && res.spans.count > 0 &&
          res.spans.count <= 1024, "worker cancel plain fallback spans=%zu", res.spans.count);
    CHECK(validate_dense((const unsigned char *)big, blen, &res.spans, 0, 4096,
                         res.spans.reason == TRICH_SYNTAX_REASON_SPAN_CAP, 1),
          "worker cancel dense window");
    printf("worker 10mb cancel status=%s elapsed_ms=%.3f spans=%zu\n",
           trich_syntax_status_name(res.spans.status), res.spans.elapsed_ms, res.spans.count);
    trich_syntax_worker_result_free(&res);
    trich_syntax_worker_free(w);

    /* Timeout via config on a 10MB parse. */
    trich_syntax_config_init(&cfg);
    cfg.max_spans = 1024;
    cfg.max_captures = 100000;
    cfg.max_windows = 0;
    cfg.timeout_ms = 1.0;
    w = trich_syntax_worker_new(&cfg);
    CHECK(w != NULL, "worker timeout new");
    CHECK(trich_syntax_worker_set_text(w, big, blen, TRICH_SYNTAX_LANG_GO, 0, 4096) == 0,
          "worker timeout submit");
    trich_syntax_worker_result_init(&res);
    CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0, "worker timeout done");
    CHECK(res.spans.status == TRICH_SYNTAX_STATUS_TIMEOUT,
          "worker timeout status %s", trich_syntax_status_name(res.spans.status));
    CHECK(res.spans.reason == TRICH_SYNTAX_REASON_PARSE_TIMEOUT,
          "worker timeout reason %s", trich_syntax_reason_name(res.spans.reason));
    CHECK(res.spans.stats.token_spans == 0 &&
          validate_dense((const unsigned char *)big, blen, &res.spans, 0, 4096,
                         res.spans.reason == TRICH_SYNTAX_REASON_SPAN_CAP, 1),
          "worker timeout dense window");
    printf("worker 10mb timeout_1ms status=%s elapsed_ms=%.3f spans=%zu\n",
           trich_syntax_status_name(res.spans.status), res.spans.elapsed_ms, res.spans.count);
    trich_syntax_worker_result_free(&res);
    trich_syntax_worker_free(w);

    /* Repeated timeout/cancel cycles and worker lifetime: no leaked threads. */
    threads_base = settled_thread_count();
    CHECK(threads_base == 1, "worker baseline threads=%ld", threads_base);
    trich_syntax_config_init(&cfg);
    cfg.max_spans = 256;
    cfg.max_captures = 100000;
    cfg.max_windows = 0;
    cfg.timeout_ms = 0.0;
    w = trich_syntax_worker_new(&cfg);
    for (i = 0; i < 4; i++) {
      CHECK(trich_syntax_worker_set_text(w, big, blen, TRICH_SYNTAX_LANG_GO, 0, 1024) == 0,
            "repeat cancel submit %d", i);
      trich_syntax_worker_result_init(&res);
      CHECK(trich_syntax_worker_wait(w, 3, &res) == 1, "repeat cancel busy %d", i);
      trich_syntax_worker_cancel(w);
      CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0, "repeat cancel wait %d", i);
      CHECK(res.spans.status == TRICH_SYNTAX_STATUS_CANCELLED, "repeat cancel status %d", i);
      trich_syntax_worker_result_free(&res);
    }
    trich_syntax_worker_free(w);
    rss_warm = current_rss_kb();

    trich_syntax_config_init(&cfg);
    cfg.max_spans = 256;
    cfg.max_captures = 100000;
    cfg.max_windows = 0;
    cfg.timeout_ms = 1.0;
    for (i = 0; i < 8; i++) {
      w = trich_syntax_worker_new(&cfg);
      CHECK(w != NULL, "repeat worker new %d", i);
      CHECK(trich_syntax_worker_set_text(w, big, blen, TRICH_SYNTAX_LANG_GO, 0, 1024) == 0,
            "repeat timeout submit %d", i);
      trich_syntax_worker_result_init(&res);
      CHECK(trich_syntax_worker_wait(w, 5000, &res) == 0, "repeat timeout wait %d", i);
      CHECK(res.spans.status == TRICH_SYNTAX_STATUS_TIMEOUT, "repeat timeout status %d", i);
      trich_syntax_worker_result_free(&res);
      trich_syntax_worker_free(w);
    }
    rss_after = current_rss_kb();
    {
      int restored = wait_thread_count(threads_base, 5000.0);
      long threads_after = thread_count();

      printf("worker repeated cycles cancel=4 timeout=8 threads_base=%ld "
             "threads_after=%ld rss_warm_kb=%ld rss_after_kb=%ld "
             "peak_rss_kb=%ld\n",
             threads_base, threads_after, rss_warm, rss_after, peak_rss_kb());
      CHECK(restored, "worker thread count restored %ld -> %ld",
            threads_base, threads_after);
      CHECK(rss_after - rss_warm < 16384, "worker RSS growth bounded: %ld -> %ld",
            rss_warm, rss_after);
    }
    free(big);
  }
  free(g2);
}

/* ---- Benchmark and dump modes ------------------------------------------ */

static int run_bench(void) {
  char *g1;
  size_t l1;
  char *g10;
  size_t l10;
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_changes changes;
  trich_syntax_status st;
  double t0;

  g1 = make_go_text(1024 * 1024, &l1);
  g10 = make_go_text(10 * 1024 * 1024, &l10);
  if (!g1 || !g10) {
    free(g1);
    free(g10);
    fprintf(stderr, "engine_test: out of memory generating bench fixtures\n");
    return 1;
  }
  trich_syntax_config_init(&cfg);
  cfg.max_windows = 0;

  e = trich_syntax_engine_new(&cfg);
  t0 = now_ms();
  st = trich_syntax_set_text(e, g1, l1, TRICH_SYNTAX_LANG_GO);
  {
    double parse_ms = now_ms() - t0;

    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, (uint32_t)l1, 0, &spans);
    printf("bench 1mb_go bytes=%zu parse_ms=%.3f query_ms=%.3f normalize_ms=%.3f "
           "query_range_ms=%.3f total_ms=%.3f spans=%zu token_spans=%u status=%s "
           "peak_rss_kb=%ld rss_kb=%ld\n",
           l1, parse_ms, spans.query_ms, spans.normalize_ms, spans.elapsed_ms,
           parse_ms + spans.elapsed_ms,
           spans.count, spans.stats.token_spans, trich_syntax_status_name(st),
           peak_rss_kb(), current_rss_kb());
    trich_syntax_spans_free(&spans);
  }
  {
    trich_syntax_edit edit;
    size_t pos = l1 / 2;
    uint64_t changed = 0;
    size_t i;

    while (pos < l1 && g1[ pos ] != '\n') pos++;
    if (pos < l1) pos++;
    CHECK(trich_syntax_edit_init(&edit, g1, l1, (uint32_t)pos, (uint32_t)pos, "x", 1) == 0,
          "bench 1mb edit init");
    trich_syntax_changes_init(&changes);
    t0 = now_ms();
    st = trich_syntax_apply_edit(e, &edit, &changes);
    {
      double incr_ms = now_ms() - t0;

      for (i = 0; i < changes.count; i++)
        changed += changes.ranges[ i ].end_byte - changes.ranges[ i ].start_byte;
      printf("bench 1mb_go_incremental incremental_ms=%.3f range_count=%zu changed_bytes=%llu "
             "status=%s\n", incr_ms, changes.count, (unsigned long long)changed,
             trich_syntax_status_name(st));
    }
    trich_syntax_changes_free(&changes);
  }
  trich_syntax_engine_free(e);

  e = trich_syntax_engine_new(&cfg);
  t0 = now_ms();
  st = trich_syntax_set_text(e, g10, l10, TRICH_SYNTAX_LANG_GO);
  {
    double parse_ms = now_ms() - t0;

    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 4096, 0, &spans);
    printf("bench 10mb_go_window4k bytes=%zu parse_ms=%.3f query_ms=%.3f normalize_ms=%.3f "
           "query_range_ms=%.3f total_ms=%.3f spans=%zu token_spans=%u status=%s "
           "peak_rss_kb=%ld rss_kb=%ld\n",
           l10, parse_ms, spans.query_ms, spans.normalize_ms, spans.elapsed_ms,
           parse_ms + spans.elapsed_ms,
           spans.count, spans.stats.token_spans, trich_syntax_status_name(st),
           peak_rss_kb(), current_rss_kb());
    trich_syntax_spans_free(&spans);
  }
  {
    trich_syntax_edit edit;
    size_t pos = l10 / 2;
    uint64_t changed = 0;
    size_t i;

    while (pos < l10 && g10[ pos ] != '\n') pos++;
    if (pos < l10) pos++;
    CHECK(trich_syntax_edit_init(&edit, g10, l10, (uint32_t)pos, (uint32_t)pos, "x", 1) == 0,
          "bench 10mb edit init");
    trich_syntax_changes_init(&changes);
    t0 = now_ms();
    st = trich_syntax_apply_edit(e, &edit, &changes);
    {
      double incr_ms = now_ms() - t0;

      for (i = 0; i < changes.count; i++)
        changed += changes.ranges[ i ].end_byte - changes.ranges[ i ].start_byte;
      printf("bench 10mb_go_incremental incremental_ms=%.3f range_count=%zu changed_bytes=%llu "
             "status=%s peak_rss_kb=%ld\n", incr_ms, changes.count,
             (unsigned long long)changed, trich_syntax_status_name(st), peak_rss_kb());
    }
    trich_syntax_changes_free(&changes);
    trich_syntax_spans_init(&spans);
    st = trich_syntax_query_range(e, 0, 4096, 0, &spans);
    printf("bench 10mb_go_postedit_window status=%s spans=%zu\n",
           trich_syntax_status_name(st), spans.count);
    trich_syntax_spans_free(&spans);
  }
  trich_syntax_engine_free(e);

  /* 10MB worker timeout/cancel timings. */
  {
    trich_syntax_worker *w;
    trich_syntax_worker_result res;

    trich_syntax_config_init(&cfg);
    cfg.max_windows = 0;
    cfg.max_spans = 1024;
    cfg.max_captures = 100000;
    cfg.timeout_ms = 1.0;
    w = trich_syntax_worker_new(&cfg);
    t0 = now_ms();
    trich_syntax_worker_set_text(w, g10, l10, TRICH_SYNTAX_LANG_GO, 0, 4096);
    trich_syntax_worker_result_init(&res);
    if (trich_syntax_worker_wait(w, 5000, &res) == 0) {
      printf("bench 10mb_worker_timeout1ms wall_ms=%.3f engine_ms=%.3f status=%s "
             "reason=%s spans=%zu peak_rss_kb=%ld\n",
             now_ms() - t0, res.spans.elapsed_ms,
             trich_syntax_status_name(res.spans.status),
             trich_syntax_reason_name(res.spans.reason), res.spans.count, peak_rss_kb());
    }
    trich_syntax_worker_result_free(&res);
    trich_syntax_worker_free(w);

    trich_syntax_config_init(&cfg);
    cfg.max_windows = 0;
    cfg.max_spans = 1024;
    cfg.max_captures = 100000;
    cfg.timeout_ms = 0.0;
    w = trich_syntax_worker_new(&cfg);
    t0 = now_ms();
    trich_syntax_worker_set_text(w, g10, l10, TRICH_SYNTAX_LANG_GO, 0, 4096);
    trich_syntax_worker_result_init(&res);
    if (trich_syntax_worker_wait(w, 3, &res) == 1) {
      trich_syntax_worker_cancel(w);
      if (trich_syntax_worker_wait(w, 5000, &res) == 0) {
        printf("bench 10mb_worker_cancel wall_ms=%.3f engine_ms=%.3f status=%s reason=%s "
               "spans=%zu peak_rss_kb=%ld\n",
               now_ms() - t0, res.spans.elapsed_ms,
               trich_syntax_status_name(res.spans.status),
               trich_syntax_reason_name(res.spans.reason), res.spans.count, peak_rss_kb());
      }
    }
    trich_syntax_worker_result_free(&res);
    trich_syntax_worker_free(w);
  }

  free(g1);
  free(g10);
  return g_failures ? 1 : 0;
}

static int run_dump(const char *path, const char *lang_name, int have_range,
                    uint32_t start, uint32_t end) {
  size_t len = 0;
  unsigned char *data = read_file(path, &len);
  trich_syntax_lang lang;
  trich_syntax_config cfg;
  trich_syntax_engine *e;
  trich_syntax_spans spans;
  trich_syntax_status st;
  size_t i;

  if (!data) {
    fprintf(stderr, "engine_test: cannot read %s: %s\n", path, strerror(errno));
    return 2;
  }
  lang = trich_syntax_language_from_name(lang_name);
  if (strcmp(lang_name, "auto") == 0) lang = trich_syntax_detect_language(path);
  trich_syntax_config_init(&cfg);
  cfg.max_windows = 0;
  e = trich_syntax_engine_new(&cfg);
  if (!e) {
    free(data);
    return 2;
  }
  st = trich_syntax_set_text(e, data, len, lang);
  if (st == TRICH_SYNTAX_STATUS_INVALID_ARG || st == TRICH_SYNTAX_STATUS_NO_MEMORY) {
    fprintf(stderr, "engine_test: set_text failed: %s\n", trich_syntax_engine_last_error(e));
    trich_syntax_engine_free(e);
    free(data);
    return 2;
  }
  trich_syntax_spans_init(&spans);
  st = trich_syntax_query_range(e, have_range ? start : 0,
                               have_range ? end : (uint32_t)len, 0, &spans);
  if (st == TRICH_SYNTAX_STATUS_INVALID_ARG || st == TRICH_SYNTAX_STATUS_NO_TEXT ||
      st == TRICH_SYNTAX_STATUS_NO_MEMORY) {
    fprintf(stderr, "engine_test: query_range failed: %s (%s)\n",
            trich_syntax_status_name(st), spans.error);
    trich_syntax_spans_free(&spans);
    trich_syntax_engine_free(e);
    free(data);
    return 2;
  }
  for (i = 0; i < spans.count; i++) {
    printf("%u\t%u\t%u\t%s\n", spans.items[ i ].line, spans.items[ i ].start_byte,
           spans.items[ i ].end_byte,
           trich_syntax_class_name((trich_syntax_class)spans.items[ i ].cls));
  }
  trich_syntax_spans_free(&spans);
  trich_syntax_engine_free(e);
  free(data);
  return 0;
}

static int run_self_tests(void) {
  test_registry();
  test_lifecycle_api();
  test_m7t25_queries();
  test_new_language_queries();
  test_small_languages();
  test_broken_random_utf8();
  test_generated_limits_and_window();
  test_caps_windows_timeout();
  test_incremental();
  test_determinism_memory();
  test_concurrency();
  test_worker();
  if (g_failures) {
    fprintf(stderr, "engine self-tests: FAIL (%d)\n", g_failures);
    return 1;
  }
  printf("engine self-tests: PASS\n");
  return 0;
}

int main(int argc, char **argv) {
  if (argc >= 2 && strcmp(argv[1], "--dump-spans") == 0) {
    if (argc < 4) {
      fprintf(stderr, "usage: engine_test --dump-spans FILE LANG [START END]\n");
      return 2;
    }
    if (argc >= 6)
      return run_dump(argv[2], argv[3], 1, (uint32_t)strtoul(argv[4], NULL, 10),
                      (uint32_t)strtoul(argv[5], NULL, 10));
    return run_dump(argv[2], argv[3], 0, 0, 0);
  }
  if (argc >= 2 && strcmp(argv[1], "--bench") == 0) return run_bench();
  if (argc >= 2 && (strcmp(argv[1], "--help") == 0 || strcmp(argv[1], "-h") == 0)) {
    printf("usage: engine_test [--dump-spans FILE LANG [START END] | --bench]\n");
    return 0;
  }
  return run_self_tests();
}
