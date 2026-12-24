/*
 * M7-T17/M7-T20 standalone tree-sitter feasibility pilot harness.
 *
 * Not integrated into the host. Compiles the pinned tree-sitter runtime and
 * Go/JSON/C grammars statically and runs a highlight query over a file/stdin.
 *
 * Default output: raw captures mapped onto token classes, one per line:
 *
 *   <start_byte>\t<end_byte>\t<class>\t<capture_name>
 *
 * M7-T20 additions:
 *   --spans              normalize captures into dense non-overlapping per-line
 *                        spans (plain fills gaps), printed as:
 *                        <line>\t<start_byte>\t<end_byte>\t<class>
 *   --quality            enable normalization metrics in --stats JSON (implies
 *                        --stats; raw captures/spans only printed with --spans)
 *   --max-captures N     cap accepted captures (normalized default 500000)
 *   --max-spans N        cap emitted spans (default 500000)
 *   --max-spans-per-line N  degrade a line to plain above this many spans (256)
 *   --range START:END    query + normalized span window [START,END)
 *
 * Supported query predicates: #match?, #not-match?, #eq?, #not-eq?,
 * #any-of?, #not-any-of? (POSIX ERE plus common \d/\w/\s escapes). Other
 * predicates (set!, offset!, is?, etc.) are ignored and counted.
 *
 * --stats prints one JSON timing/memory/quality line on stderr. --timeout-ms
 * uses tree-sitter's parse/query progress callbacks to cancel work at a
 * deadline; normalization also checks the deadline.
 */
#define _POSIX_C_SOURCE 200809L

#include <errno.h>
#include <regex.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <time.h>

#include <tree_sitter/api.h>
#include "queries_gen.h"

#ifdef PILOT_HAVE_GO
const TSLanguage *tree_sitter_go(void);
#endif
#ifdef PILOT_HAVE_JSON
const TSLanguage *tree_sitter_json(void);
#endif
#ifdef PILOT_HAVE_C
const TSLanguage *tree_sitter_c(void);
#endif

#define DEFAULT_MAX_CAPTURES 500000u
#define DEFAULT_MAX_SPANS 500000u
#define DEFAULT_MAX_SPANS_PER_LINE 256u

typedef struct {
  char *data;
  size_t len;
  size_t cap;
} Buf;

typedef struct {
  double start_ms;
  double budget_ms;
  int timed_out;
} Deadline;

typedef struct {
  const char *name;
  const char *query;
  unsigned long query_len;
  const TSLanguage *(*language)(void);
} LangDef;

typedef struct {
  regex_t re;
  bool tried;
  bool ok;
} RegexCache;

static double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

static void die(const char *msg) {
  fprintf(stderr, "syntax-pilot: %s\n", msg);
  exit(2);
}

static void *xmalloc(size_t n) {
  void *p = malloc(n ? n : 1);

  if (!p) die("out of memory");
  return p;
}

static void *xcalloc(size_t n, size_t sz) {
  void *p = calloc(n ? n : 1, sz ? sz : 1);

  if (!p) die("out of memory");
  return p;
}

static void *xrealloc(void *p, size_t n) {
  void *q = realloc(p, n ? n : 1);

  if (!q) die("out of memory");
  return q;
}

static Buf buf_read_stream(FILE *f) {
  Buf b;

  b.cap = 65536;
  b.len = 0;
  b.data = xmalloc(b.cap);
  for (;;) {
    size_t got;

    if (b.len == b.cap) {
      b.cap *= 2;
      b.data = xrealloc(b.data, b.cap);
    }
    got = fread(b.data + b.len, 1, b.cap - b.len, f);
    b.len += got;
    if (got == 0) {
      if (ferror(f)) die("read error");
      break;
    }
  }
  return b;
}

static Buf buf_read_file(const char *path) {
  FILE *f;
  Buf b;

  if (strcmp(path, "-") == 0) return buf_read_stream(stdin);
  f = fopen(path, "rb");
  if (!f) {
    fprintf(stderr, "syntax-pilot: open %s: %s\n", path, strerror(errno));
    exit(2);
  }
  b = buf_read_stream(f);
  fclose(f);
  return b;
}

static bool utf8_is_cont(unsigned char c) {
  return (c & 0xC0) == 0x80;
}

/* Snap an explicit span/query window off UTF-8 continuation bytes so a host
 * byte window cannot split a valid multi-byte character. Invalid inputs are
 * still bounded: the scan advances/retreats at most to the other edge. */
static void utf8_snap_range(const Buf *b, uint32_t *start, uint32_t *end) {
  uint32_t s = *start;
  uint32_t e = *end;

  if (s > b->len) s = (uint32_t)b->len;
  if (e > b->len) e = (uint32_t)b->len;
  while (s < e && s < b->len && utf8_is_cont((unsigned char)b->data[ s ])) s++;
  while (e > s && e < b->len && utf8_is_cont((unsigned char)b->data[ e ])) e--;
  *start = s;
  *end = e;
}

static uint32_t count_lines(const Buf *b) {
  uint32_t lines = 0;
  size_t i;

  for (i = 0; i < b->len; i++)
    if (b->data[i] == '\n') lines++;
  if (b->len > 0 && b->data[b->len - 1] != '\n') lines++;
  return lines;
}

static size_t line_start_offset(const Buf *b, uint32_t target_line, uint32_t *out_line) {
  size_t i;
  uint32_t line = 1;

  if (b->len == 0) {
    *out_line = 1;
    return 0;
  }
  for (i = 0; i < b->len; i++) {
    if (line == target_line) {
      *out_line = line;
      return i;
    }
    if (b->data[i] == '\n') line++;
  }
  *out_line = line;
  return b->len;
}

static void edit_point_for_offset(const Buf *b, size_t offset, uint32_t *row, uint32_t *col) {
  size_t i;
  uint32_t r = 0;
  uint32_t c = 0;

  for (i = 0; i < offset && i < b->len; i++) {
    if (b->data[i] == '\n') {
      r++;
      c = 0;
    } else {
      c++;
    }
  }
  *row = r;
  *col = c;
}

static const char *read_chunk(void *payload, uint32_t byte_index, TSPoint position,
                              uint32_t *bytes_read) {
  const Buf *b = payload;

  (void)position;
  if (byte_index >= b->len) {
    *bytes_read = 0;
    return NULL;
  }
  *bytes_read = (uint32_t)(b->len - byte_index);
  return b->data + byte_index;
}

static bool parse_progress(TSParseState *state) {
  Deadline *d = state->payload;

  if (d->budget_ms <= 0.0) return false;
  if (now_ms() - d->start_ms > d->budget_ms) {
    d->timed_out = 1;
    return true;
  }
  return false;
}

static bool query_progress(TSQueryCursorState *state) {
  Deadline *d = state->payload;

  if (d->budget_ms <= 0.0) return false;
  if (now_ms() - d->start_ms > d->budget_ms) {
    d->timed_out = 1;
    return true;
  }
  return false;
}

static TSTree *parse_buf(TSParser *parser, const TSTree *old_tree, const Buf *b,
                         Deadline *deadline) {
  TSInput input;
  TSParseOptions options;

  memset(&input, 0, sizeof(input));
  input.payload = (void *)b;
  input.read = read_chunk;
  input.encoding = TSInputEncodingUTF8;
  memset(&options, 0, sizeof(options));
  options.payload = deadline;
  options.progress_callback = deadline->budget_ms > 0.0 ? parse_progress : NULL;
  return ts_parser_parse_with_options(parser, old_tree, input, options);
}

enum token_class {
  TC_PLAIN = 0,
  TC_COMMENT,
  TC_KEYWORD,
  TC_STRING,
  TC_NUMBER,
  TC_TYPE,
  TC_FUNCTION,
  TC_VARIABLE,
  TC_CONSTANT,
  TC_REGEXP,
  TC_PREPROCESSOR,
  TC_META,
  TC_OPERATOR,
  TC_ERROR,
  TC_COUNT
};

static const char *class_names[ TC_COUNT ] = {
  "plain", "comment", "keyword", "string", "number", "type",
  "function", "variable", "constant", "regexp", "preprocessor", "meta",
  "operator", "error"
};

static enum token_class map_capture(const char *name) {
  char base[ 64 ];
  size_t i;
  size_t n = 0;

  for (i = 0; name[i] && name[i] != '.' && name[i] != ':' && n + 1 < sizeof(base); i++)
    base[ n++ ] = name[i];
  base[ n ] = '\0';

  if (strcmp(base, "comment") == 0) return TC_COMMENT;
  if (strcmp(base, "keyword") == 0) return TC_KEYWORD;
  if (strcmp(base, "operator") == 0) return TC_OPERATOR;
  if (strcmp(base, "delimiter") == 0) return TC_OPERATOR;
  if (strcmp(base, "string") == 0) return TC_STRING;
  if (strcmp(base, "escape") == 0) return TC_STRING;
  if (strcmp(base, "number") == 0) return TC_NUMBER;
  if (strcmp(base, "type") == 0) return TC_TYPE;
  if (strcmp(base, "constructor") == 0) return TC_TYPE;
  if (strcmp(base, "function") == 0) return TC_FUNCTION;
  if (strcmp(base, "method") == 0) return TC_FUNCTION;
  if (strcmp(base, "variable") == 0) return TC_VARIABLE;
  if (strcmp(base, "property") == 0) return TC_VARIABLE;
  if (strcmp(base, "field") == 0) return TC_VARIABLE;
  if (strcmp(base, "parameter") == 0) return TC_VARIABLE;
  if (strcmp(base, "constant") == 0) return TC_CONSTANT;
  if (strcmp(base, "boolean") == 0) return TC_CONSTANT;
  if (strcmp(base, "regexp") == 0) return TC_REGEXP;
  if (strcmp(base, "preproc") == 0) return TC_PREPROCESSOR;
  if (strcmp(base, "preprocessor") == 0) return TC_PREPROCESSOR;
  if (strcmp(base, "meta") == 0) return TC_META;
  if (strcmp(base, "label") == 0) return TC_META;
  if (strcmp(base, "error") == 0) return TC_ERROR;
  if (strcmp(base, "invalid") == 0) return TC_ERROR;
  return TC_COUNT;
}

/* Higher rank wins only when two captures have equal byte span, specificity,
 * and query pattern order. Constants/functions/types must beat generic
 * identifiers they share a node with (C #match? @constant, Go @function vs
 * @variable). */
static int class_rank(enum token_class tc) {
  switch (tc) {
    case TC_PLAIN: return 0;
    case TC_OPERATOR: return 1;
    case TC_VARIABLE: return 2;
    case TC_META: return 3;
    case TC_REGEXP: return 4;
    case TC_PREPROCESSOR: return 5;
    case TC_CONSTANT: return 6;
    case TC_FUNCTION: return 7;
    case TC_TYPE: return 8;
    case TC_NUMBER: return 9;
    case TC_STRING: return 10;
    case TC_KEYWORD: return 12;
    case TC_COMMENT: return 13;
    case TC_ERROR: return 14;
    default: return 0;
  }
}

static unsigned dot_parts(const char *name) {
  unsigned parts = 1;
  size_t i;

  for (i = 0; name[i]; i++)
    if (name[i] == '.') parts++;
  return parts;
}

static enum token_class capture_to_class(const char *name, uint32_t *unknown) {
  enum token_class tc = map_capture(name);

  if (tc == TC_COUNT) {
    tc = TC_PLAIN;
    (*unknown)++;
  }
  return tc;
}

/* ---- Query predicate evaluation ---------------------------------------- */

static bool name_eq(const char *s, uint32_t len, const char *lit) {
  size_t n = strlen(lit);

  return len == n && memcmp(s, lit, n) == 0;
}

static bool predicate_supported(const char *name, uint32_t len) {
  return name_eq(name, len, "match?") || name_eq(name, len, "not-match?") ||
         name_eq(name, len, "eq?") || name_eq(name, len, "not-eq?") ||
         name_eq(name, len, "any-of?") || name_eq(name, len, "not-any-of?");
}

static uint32_t scan_query_predicates(const TSQuery *query, uint32_t *total_out) {
  uint32_t patterns = ts_query_pattern_count(query);
  uint32_t total = 0;
  uint32_t unsupported = 0;
  uint32_t p;

  for (p = 0; p < patterns; p++) {
    uint32_t step_count = 0;
    const TSQueryPredicateStep *steps = ts_query_predicates_for_pattern(query, p, &step_count);
    uint32_t i = 0;

    while (i < step_count) {
      if (steps[i].type == TSQueryPredicateStepTypeString) {
        uint32_t nlen = 0;
        const char *pname = ts_query_string_value_for_id(query, steps[i].value_id, &nlen);

        total++;
        if (!pname || !predicate_supported(pname, nlen)) unsupported++;
      }
      i++;
      while (i < step_count && steps[i].type != TSQueryPredicateStepTypeDone) i++;
      if (i < step_count) i++;
    }
  }
  *total_out = total;
  return unsupported;
}

static char *translate_regex(const char *pat) {
  size_t n = strlen(pat);
  char *out = xmalloc(n * 8 + 32);
  size_t o = 0;
  size_t i;
  bool in_class = false;

  for (i = 0; i < n; i++) {
    char c = pat[i];

    if (c == '\\' && i + 1 < n) {
      char e = pat[i + 1];

      i++;
      if (e == 'd') {
        const char *r = in_class ? "0-9" : "[0-9]";
        memcpy(out + o, r, strlen(r));
        o += strlen(r);
      } else if (e == 'w') {
        const char *r = in_class ? "A-Za-z0-9_" : "[A-Za-z0-9_]";
        memcpy(out + o, r, strlen(r));
        o += strlen(r);
      } else if (e == 's') {
        const char *r = in_class ? "[:space:]" : "[[:space:]]";
        memcpy(out + o, r, strlen(r));
        o += strlen(r);
      } else {
        out[ o++ ] = '\\';
        out[ o++ ] = e;
      }
    } else {
      if (c == '[' && !in_class) in_class = true;
      else if (c == ']' && in_class) in_class = false;
      out[ o++ ] = c;
    }
  }
  out[ o ] = '\0';
  return out;
}

static bool regex_cache_match(const TSQuery *query, RegexCache *cache, uint32_t string_id,
                              const char *text, uint32_t len) {
  char stackbuf[ 256 ];
  char *z = len < sizeof(stackbuf) ? stackbuf : xmalloc((size_t)len + 1);
  int rc;

  memcpy(z, text, len);
  z[ len ] = '\0';
  if (cache && !cache[ string_id ].tried) {
    uint32_t plen = 0;
    const char *pat = ts_query_string_value_for_id(query, string_id, &plen);
    char *patz = xmalloc((size_t)plen + 1);
    char *trans;
    int cr;

    memcpy(patz, pat ? pat : "", plen);
    patz[ plen ] = '\0';
    trans = translate_regex(patz);
    cr = regcomp(&cache[ string_id ].re, trans, REG_EXTENDED | REG_NOSUB);
    free(trans);
    free(patz);
    cache[ string_id ].tried = true;
    cache[ string_id ].ok = (cr == 0);
  }
  if (cache && !cache[ string_id ].ok) {
    if (z != stackbuf) free(z);
    return false;
  }
  rc = regexec(&cache[ string_id ].re, z, 0, NULL, 0);
  if (z != stackbuf) free(z);
  return rc == 0;
}

static bool node_text(const Buf *buf, TSNode node, const char **out, uint32_t *len) {
  uint32_t s = ts_node_start_byte(node);
  uint32_t e = ts_node_end_byte(node);

  if (s > buf->len) s = (uint32_t)buf->len;
  if (e > buf->len) e = (uint32_t)buf->len;
  if (e < s) e = s;
  *out = buf->data + s;
  *len = e - s;
  return true;
}

typedef struct {
  bool is_capture;
  uint32_t value_id;
} PredArg;

static bool capture_has_text(const TSQueryMatch *match, uint32_t cap_id,
                             const Buf *buf, const char **out, uint32_t *len, bool first) {
  uint32_t i;

  for (i = 0; i < match->capture_count; i++) {
    if (match->captures[ i ].index == cap_id) {
      node_text(buf, match->captures[ i ].node, out, len);
      if (first) return true;
      /* For match? with multiple nodes we need all, handled by caller. */
    }
  }
  return false;
}

static bool capture_text_match_any(const TSQueryMatch *match, uint32_t cap_id,
                                   const TSLanguage *lang, const Buf *buf,
                                   uint32_t string_id, const TSQuery *query,
                                   RegexCache *cache, bool negated, bool *found_out) {
  uint32_t i;
  bool found = false;
  bool any = false;

  (void)lang;
  for (i = 0; i < match->capture_count; i++) {
    if (match->captures[ i ].index == cap_id) {
      const char *txt;
      uint32_t len;

      found = true;
      node_text(buf, match->captures[ i ].node, &txt, &len);
      if (regex_cache_match(query, cache, string_id, txt, len)) {
        any = true;
        if (!negated) break;
      }
    }
  }
  *found_out = found;
  if (negated) return !any;
  return any;
}

static bool evaluate_pattern_predicates(const TSQuery *query, const TSLanguage *lang,
                                        const TSQueryMatch *match, const Buf *buf,
                                        RegexCache *cache, uint32_t *eval_count) {
  uint32_t step_count = 0;
  const TSQueryPredicateStep *steps =
      ts_query_predicates_for_pattern(query, match->pattern_index, &step_count);
  uint32_t i = 0;

  if (step_count == 0) return true;
  while (i < step_count) {
    uint32_t nlen = 0;
    const char *pname;
    PredArg args[ 32 ];
    uint32_t nargs = 0;
    bool overflow = false;
    bool result = true;
    bool supported = true;
    bool negated = false;

    if (steps[ i ].type != TSQueryPredicateStepTypeString) {
      while (i < step_count && steps[ i ].type != TSQueryPredicateStepTypeDone) i++;
      if (i < step_count) i++;
      continue;
    }
    pname = ts_query_string_value_for_id(query, steps[ i ].value_id, &nlen);
    i++;
    while (i < step_count && steps[ i ].type != TSQueryPredicateStepTypeDone) {
      if (nargs < 32) {
        args[ nargs ].is_capture = steps[ i ].type == TSQueryPredicateStepTypeCapture;
        args[ nargs ].value_id = steps[ i ].value_id;
      } else {
        overflow = true;
      }
      nargs++;
      i++;
    }
    if (i < step_count) i++; /* Done sentinel */
    if (!pname || overflow) continue;

    if (name_eq(pname, nlen, "match?")) negated = false;
    else if (name_eq(pname, nlen, "not-match?")) negated = true;
    else if (name_eq(pname, nlen, "eq?")) supported = true;
    else if (name_eq(pname, nlen, "not-eq?")) supported = true;
    else if (name_eq(pname, nlen, "any-of?")) supported = true;
    else if (name_eq(pname, nlen, "not-any-of?")) supported = true;
    else supported = false;
    if (!supported) continue;
    (*eval_count)++;

    if (name_eq(pname, nlen, "match?") || name_eq(pname, nlen, "not-match?")) {
      if (nargs < 2 || !args[ 0 ].is_capture || args[ 1 ].is_capture) {
        continue;
      }
      {
        bool found = false;
        bool pass = capture_text_match_any(match, args[ 0 ].value_id, lang, buf,
                                           args[ 1 ].value_id, query, cache,
                                           name_eq(pname, nlen, "not-match?"), &found);
        result = pass;
      }
    } else if (name_eq(pname, nlen, "eq?") || name_eq(pname, nlen, "not-eq?")) {
      const char *atext = NULL;
      uint32_t alen = 0;
      bool have_a = false;

      if (nargs < 2 || !args[ 0 ].is_capture) continue;
      have_a = capture_has_text(match, args[ 0 ].value_id, buf, &atext, &alen, true);
      if (args[ 1 ].is_capture) {
        const char *btext = NULL;
        uint32_t blen = 0;
        bool have_b = capture_has_text(match, args[ 1 ].value_id, buf, &btext, &blen, true);
        bool eq = have_a && have_b && alen == blen && memcmp(atext, btext, alen) == 0;

        result = name_eq(pname, nlen, "not-eq?") ? (!eq && have_a && have_b) : eq;
      } else {
        uint32_t slen = 0;
        const char *sval = ts_query_string_value_for_id(query, args[ 1 ].value_id, &slen);
        bool eq = have_a && alen == slen && memcmp(atext, sval, alen) == 0;

        result = name_eq(pname, nlen, "not-eq?") ? (!eq && have_a) : eq;
      }
    } else if (name_eq(pname, nlen, "any-of?") || name_eq(pname, nlen, "not-any-of?")) {
      const char *atext = NULL;
      uint32_t alen = 0;
      bool have_a = false;
      bool any = false;
      uint32_t j;
      bool neg = name_eq(pname, nlen, "not-any-of?");

      if (nargs < 2 || !args[ 0 ].is_capture) continue;
      have_a = capture_has_text(match, args[ 0 ].value_id, buf, &atext, &alen, true);
      for (j = 1; j < nargs && j < 32; j++) {
        uint32_t slen = 0;
        const char *sval;

        if (args[ j ].is_capture) continue;
        sval = ts_query_string_value_for_id(query, args[ j ].value_id, &slen);
        if (have_a && alen == slen && memcmp(atext, sval, alen) == 0) {
          any = true;
          break;
        }
      }
      result = neg ? (have_a && !any) : any;
    }
    if (!result) return false;
  }
  return true;
}

static const char *query_error_name(TSQueryError err) {
  switch (err) {
    case TSQueryErrorNone: return "none";
    case TSQueryErrorSyntax: return "syntax";
    case TSQueryErrorNodeType: return "node_type";
    case TSQueryErrorField: return "field";
    case TSQueryErrorCapture: return "capture";
    case TSQueryErrorStructure: return "structure";
    case TSQueryErrorLanguage: return "language";
    default: return "unknown";
  }
}

static const char *extension_of(const char *path) {
  const char *dot = strrchr(path, '.');

  if (!dot) return "";
  return dot + 1;
}

static const LangDef *find_lang(const char *name) {
  static const LangDef langs[] = {
#ifdef PILOT_HAVE_GO
    { "go", QUERY_GO, QUERY_GO_LEN, tree_sitter_go },
#endif
#ifdef PILOT_HAVE_JSON
    { "json", QUERY_JSON, QUERY_JSON_LEN, tree_sitter_json },
#endif
#ifdef PILOT_HAVE_C
    { "c", QUERY_C, QUERY_C_LEN, tree_sitter_c },
#endif
    { NULL, NULL, 0, NULL }
  };
  int i;

  for (i = 0; langs[i].name; i++)
    if (strcmp(langs[i].name, name) == 0) return &langs[i];
  return NULL;
}

static const LangDef *lang_from_path(const char *path) {
  const char *ext = extension_of(path);

  if (strcmp(ext, "go") == 0) return find_lang("go");
  if (strcmp(ext, "json") == 0) return find_lang("json");
  if (strcmp(ext, "c") == 0 || strcmp(ext, "h") == 0) return find_lang("c");
  return NULL;
}

static void json_escape(FILE *f, const char *s) {
  const unsigned char *p = (const unsigned char *)s;

  fputc('"', f);
  for (; *p; p++) {
    if (*p == '"' || *p == '\\') {
      fputc('\\', f);
      fputc(*p, f);
    } else if (*p == '\n') {
      fputs("\\n", f);
    } else if (*p == '\r') {
      fputs("\\r", f);
    } else if (*p == '\t') {
      fputs("\\t", f);
    } else if (*p < 0x20) {
      fprintf(f, "\\u%04x", *p);
    } else {
      fputc(*p, f);
    }
  }
  fputc('"', f);
}

static long proc_status_kb(const char *key) {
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

static long peak_rss_kb(void) {
  long v = proc_status_kb("VmHWM:");
  struct rusage ru;

  if (v >= 0) return v;
  if (getrusage(RUSAGE_SELF, &ru) == 0) return ru.ru_maxrss;
  return -1;
}

/* ---- Capture normalization --------------------------------------------- */

typedef struct {
  uint32_t start;
  uint32_t end;
  uint32_t orig_start;
  uint32_t orig_end;
  uint32_t order;
  uint32_t capture_id;
  uint16_t pattern_index;
  uint8_t cls;
  uint8_t dots;
} Capture;

typedef struct {
  Capture *data;
  size_t len;
  size_t cap;
} CaptureVec;

typedef struct {
  uint32_t start;
  uint32_t end;
  uint8_t cls;
} Seg;

typedef struct {
  Seg *data;
  size_t len;
  size_t cap;
} SegVec;

typedef struct {
  uint32_t line;
  uint32_t start;
  uint32_t end;
  uint8_t cls;
} Span;

typedef struct {
  Span *data;
  size_t len;
  size_t cap;
  size_t max;
  bool truncated;
} SpanVec;

typedef struct {
  uint32_t pos;
  int32_t delta;
} OverlapEvent;

static void capture_vec_push(CaptureVec *cv, Capture c) {
  if (cv->len == cv->cap) {
    cv->cap = cv->cap ? cv->cap * 2 : 1024;
    cv->data = xrealloc(cv->data, cv->cap * sizeof(Capture));
  }
  cv->data[ cv->len++ ] = c;
}

static int capture_span_len_cmp(uint32_t a_start, uint32_t a_end, uint32_t b_start,
                                uint32_t b_end) {
  uint32_t alen = a_end - a_start;
  uint32_t blen = b_end - b_start;

  if (alen < blen) return -1;
  if (alen > blen) return 1;
  return 0;
}

static int capture_priority_cmp(const Capture *a, const Capture *b) {
  int r;

  r = capture_span_len_cmp(a->orig_start, a->orig_end, b->orig_start, b->orig_end);
  if (r) return r; /* shorter (child) wins */
  if (a->dots != b->dots) return a->dots > b->dots ? -1 : 1;
  {
    int ra = class_rank((enum token_class)a->cls);
    int rb = class_rank((enum token_class)b->cls);

    if (ra != rb) return ra > rb ? -1 : 1;
  }
  if (a->pattern_index != b->pattern_index) return a->pattern_index < b->pattern_index ? -1 : 1;
  if (a->capture_id != b->capture_id) return a->capture_id < b->capture_id ? -1 : 1;
  if (a->order != b->order) return a->order < b->order ? -1 : 1;
  return 0;
}

static int capture_sort_cmp(const void *pa, const void *pb) {
  const Capture *a = pa;
  const Capture *b = pb;

  if (a->start != b->start) return a->start < b->start ? -1 : 1;
  if (a->end != b->end) return a->end > b->end ? -1 : 1; /* longer first for containment */
  if (a->order != b->order) return a->order < b->order ? -1 : 1;
  return 0;
}

static int overlap_event_cmp(const void *pa, const void *pb) {
  const OverlapEvent *a = pa;
  const OverlapEvent *b = pb;

  if (a->pos != b->pos) return a->pos < b->pos ? -1 : 1;
  return 0;
}

typedef struct {
  size_t *data;
  size_t len;
  size_t cap;
  const Capture *caps;
} CapHeap;

static void heap_swap(size_t *a, size_t *b) {
  size_t t = *a;

  *a = *b;
  *b = t;
}

static void heap_up(CapHeap *h, size_t i) {
  while (i > 0) {
    size_t parent = (i - 1) / 2;

    if (capture_priority_cmp(&h->caps[ h->data[ i ] ], &h->caps[ h->data[ parent ] ]) < 0) {
      heap_swap(&h->data[ i ], &h->data[ parent ]);
      i = parent;
    } else {
      break;
    }
  }
}

static void heap_down(CapHeap *h, size_t i) {
  for (;;) {
    size_t l = i * 2 + 1;
    size_t r = l + 1;
    size_t best = i;

    if (l < h->len &&
        capture_priority_cmp(&h->caps[ h->data[ l ] ], &h->caps[ h->data[ best ] ]) < 0)
      best = l;
    if (r < h->len &&
        capture_priority_cmp(&h->caps[ h->data[ r ] ], &h->caps[ h->data[ best ] ]) < 0)
      best = r;
    if (best == i) break;
    heap_swap(&h->data[ i ], &h->data[ best ]);
    i = best;
  }
}

static void heap_push(CapHeap *h, size_t idx) {
  if (h->len == h->cap) {
    h->cap = h->cap ? h->cap * 2 : 1024;
    h->data = xrealloc(h->data, h->cap * sizeof(size_t));
  }
  h->data[ h->len++ ] = idx;
  heap_up(h, h->len - 1);
}

static void heap_pop(CapHeap *h) {
  if (h->len == 0) return;
  h->len--;
  if (h->len > 0) {
    h->data[ 0 ] = h->data[ h->len ];
    heap_down(h, 0);
  }
}

static void seg_vec_push(SegVec *sv, uint32_t start, uint32_t end, uint8_t cls) {
  if (end <= start) return;
  if (sv->len > 0) {
    Seg *last = &sv->data[ sv->len - 1 ];

    if (last->end == start && last->cls == cls) {
      last->end = end;
      return;
    }
  }
  if (sv->len == sv->cap) {
    sv->cap = sv->cap ? sv->cap * 2 : 1024;
    sv->data = xrealloc(sv->data, sv->cap * sizeof(Seg));
  }
  sv->data[ sv->len ].start = start;
  sv->data[ sv->len ].end = end;
  sv->data[ sv->len ].cls = cls;
  sv->len++;
}

static bool span_vec_push(SpanVec *sv, uint32_t line, uint32_t start, uint32_t end,
                          uint8_t cls) {
  if (end <= start) return true;
  if (sv->len >= sv->max) {
    sv->truncated = true;
    return false;
  }
  if (sv->len > 0) {
    Span *last = &sv->data[ sv->len - 1 ];

    if (last->line == line && last->end == start && last->cls == cls) {
      last->end = end;
      return true;
    }
  }
  if (sv->len == sv->cap) {
    sv->cap = sv->cap ? sv->cap * 2 : 1024;
    if (sv->cap > sv->max) sv->cap = sv->max;
    sv->data = xrealloc(sv->data, sv->cap * sizeof(Span));
  }
  sv->data[ sv->len ].line = line;
  sv->data[ sv->len ].start = start;
  sv->data[ sv->len ].end = end;
  sv->data[ sv->len ].cls = cls;
  sv->len++;
  return true;
}

static void compute_overlap_metrics(Capture *caps, size_t n, uint32_t *overlapping_out,
                                    uint32_t *nested_out, uint32_t *equal_out,
                                    uint64_t *overlap_bytes_out,
                                    uint32_t *overlap_segments_out) {
  uint32_t overlapping = 0;
  uint32_t nested = 0;
  uint32_t equal = 0;
  uint32_t max_end = 0;
  uint32_t max_end_start = 0;
  bool have_prev = false;
  size_t i;

  for (i = 0; i < n; i++) {
    bool overlaps_earlier = have_prev && max_end > caps[ i ].start;
    bool overlaps_later = i + 1 < n && caps[ i + 1 ].start < caps[ i ].end;

    if (overlaps_earlier || overlaps_later) overlapping++;
    if (have_prev) {
      if (max_end == caps[ i ].end && max_end_start == caps[ i ].start) {
        equal++;
      } else if (max_end > caps[ i ].end ||
                 (max_end == caps[ i ].end && max_end_start < caps[ i ].start)) {
        nested++;
      }
    }
    if (!have_prev || caps[ i ].end > max_end) {
      max_end = caps[ i ].end;
      max_end_start = caps[ i ].start;
      have_prev = true;
    } else if (caps[ i ].end == max_end && caps[ i ].start < max_end_start) {
      max_end_start = caps[ i ].start;
    }
  }

  *overlapping_out = overlapping;
  *nested_out = nested;
  *equal_out = equal;

  if (n >= 2) {
    OverlapEvent *ev = xmalloc(n * 2 * sizeof(OverlapEvent));
    uint32_t active = 0;
    uint32_t prev_pos = 0;
    bool have_pos = false;
    uint64_t overlap_bytes = 0;
    uint32_t overlap_segments = 0;
    bool in_overlap = false;
    size_t e = 0;

    for (i = 0; i < n; i++) {
      ev[ i * 2 ].pos = caps[ i ].start;
      ev[ i * 2 ].delta = 1;
      ev[ i * 2 + 1 ].pos = caps[ i ].end;
      ev[ i * 2 + 1 ].delta = -1;
    }
    qsort(ev, n * 2, sizeof(OverlapEvent), overlap_event_cmp);
    while (e < n * 2) {
      uint32_t pos = ev[ e ].pos;

      if (have_pos && pos > prev_pos && active >= 2) {
        overlap_bytes += (uint64_t)(pos - prev_pos);
        if (!in_overlap) {
          overlap_segments++;
          in_overlap = true;
        }
      } else if (active < 2) {
        in_overlap = false;
      }
      while (e < n * 2 && ev[ e ].pos == pos) {
        active = (uint32_t)((int64_t)active + ev[ e ].delta);
        e++;
      }
      prev_pos = pos;
      have_pos = true;
    }
    free(ev);
    *overlap_bytes_out = overlap_bytes;
    *overlap_segments_out = overlap_segments;
  } else {
    *overlap_bytes_out = 0;
    *overlap_segments_out = 0;
  }
}

/* Build dense per-line spans from a normalized segment list covering
 * [win_start, win_end). Spans never cross '\n'; empty lines have no spans. */
static bool deadline_expired(Deadline *d) {
  if (!d || d->budget_ms <= 0.0) return false;
  if (now_ms() - d->start_ms > d->budget_ms) {
    d->timed_out = 1;
    return true;
  }
  return false;
}

static void spans_from_segments(const Buf *buf, const SegVec *segs, uint32_t win_start,
                                uint32_t win_end, uint32_t max_spans,
                                uint32_t max_spans_per_line, SpanVec *out,
                                uint32_t *lines_degraded_out, Deadline *deadline,
                                bool *deadline_hit_out) {
  size_t ls = 0;
  uint32_t line_no = 1;
  size_t seg_i = 0;
  uint32_t lines_degraded = 0;
  bool deadline_hit = false;

  out->data = NULL;
  out->len = 0;
  out->cap = 0;
  out->max = max_spans;
  out->truncated = false;

  if (win_start >= win_end) return;
  while (ls < buf->len) {
    char *nlp;
    size_t le;
    size_t from;
    size_t to;

    if ((line_no & 1023u) == 0 && deadline_expired(deadline)) {
      deadline_hit = true;
      break;
    }
    nlp = memchr(buf->data + ls, '\n', buf->len - ls);
    le = nlp ? (size_t)(nlp - buf->data) : buf->len;
    if (ls >= win_end) break;
    if (le > win_start && ls < win_end && le > ls) {
      from = ls > win_start ? ls : win_start;
      to = le < win_end ? le : win_end;
      if (from < to) {
        size_t cur = from;
        size_t line_begin = out->len;
        bool line_cap = false;

        while (cur < to) {
          Seg s;

          while (seg_i < segs->len && segs->data[ seg_i ].end <= cur) seg_i++;
          if (seg_i >= segs->len) {
            if (!span_vec_push(out, line_no, (uint32_t)cur, (uint32_t)to, TC_PLAIN)) {
              line_cap = true;
              break;
            }
            cur = to;
            break;
          }
          s = segs->data[ seg_i ];
          if (s.start > cur) {
            size_t gap_end = s.start < to ? s.start : to;

            if (!span_vec_push(out, line_no, (uint32_t)cur, (uint32_t)gap_end, TC_PLAIN)) {
              line_cap = true;
              break;
            }
            cur = gap_end;
            continue;
          }
          {
            size_t end = s.end < to ? s.end : to;

            if (!span_vec_push(out, line_no, (uint32_t)cur, (uint32_t)end, s.cls)) {
              line_cap = true;
              break;
            }
            cur = end;
          }
          if (out->len - line_begin > max_spans_per_line) {
            line_cap = true;
            break;
          }
        }
        if (line_cap && !out->truncated) {
          out->len = line_begin;
          lines_degraded++;
          if (!span_vec_push(out, line_no, (uint32_t)from, (uint32_t)to, TC_PLAIN)) break;
        }
        if (out->truncated) break;
      }
    }
    if (!nlp) break;
    ls = le + 1;
    line_no++;
    if (ls >= win_end) break;
  }
  *lines_degraded_out = lines_degraded;
  *deadline_hit_out = deadline_hit;
}

static void spans_plain_fallback(const Buf *buf, uint32_t win_start, uint32_t win_end,
                                 uint32_t max_spans, SpanVec *out) {
  size_t ls = 0;
  uint32_t line_no = 1;

  out->data = NULL;
  out->len = 0;
  out->cap = 0;
  out->max = max_spans;
  out->truncated = false;
  if (win_start >= win_end) return;
  while (ls < buf->len) {
    char *nlp = memchr(buf->data + ls, '\n', buf->len - ls);
    size_t le = nlp ? (size_t)(nlp - buf->data) : buf->len;

    if (ls >= win_end) break;
    if (le > win_start && ls < win_end && le > ls) {
      size_t from = ls > win_start ? ls : win_start;
      size_t to = le < win_end ? le : win_end;

      if (from < to) {
        if (!span_vec_push(out, line_no, (uint32_t)from, (uint32_t)to, TC_PLAIN)) break;
      }
    }
    if (!nlp) break;
    ls = le + 1;
    line_no++;
    if (ls >= win_end) break;
  }
}

typedef struct {
  uint32_t captures_seen;
  uint32_t captures_filtered;
  uint32_t matches_filtered;
  uint32_t predicates_evaluated;
  uint32_t predicates_total;
  uint32_t predicates_unsupported;
  uint32_t zero_length_captures;
  bool captures_capped_flag;
  uint32_t overlap_captures;
  uint32_t nested_captures;
  uint32_t equal_span_captures;
  uint64_t overlap_bytes;
  uint32_t overlap_segments;
  uint32_t lines_degraded;
  bool spans_truncated;
  bool degraded;
  const char *degrade_reason;
  uint32_t spans;
  uint32_t token_spans;
  uint32_t lines_with_spans;
  uint64_t covered_bytes;
  uint64_t line_bytes;
  uint64_t non_plain_bytes;
  uint64_t plain_bytes;
  double normalize_ms;
  double span_coverage_pct;
  double token_coverage_pct;
  double spans_per_sec;
  double tokens_per_sec;
  uint32_t span_class_counts[ TC_COUNT ];
  uint64_t span_class_bytes[ TC_COUNT ];
  SpanVec spans_vec;
} NormalizeResult;

static uint64_t count_window_line_bytes(const Buf *buf, uint32_t win_start, uint32_t win_end) {
  uint64_t n = 0;
  size_t i;

  for (i = win_start; i < (size_t)win_end && i < buf->len; i++)
    if (buf->data[ i ] != '\n') n++;
  return n;
}

static void normalize_finish_stats(const Buf *buf, uint32_t win_start, uint32_t win_end,
                                   double total_ms, NormalizeResult *nr) {
  size_t i;
  uint32_t last_line = 0;
  bool have_line = false;

  memset(nr->span_class_counts, 0, sizeof(nr->span_class_counts));
  memset(nr->span_class_bytes, 0, sizeof(nr->span_class_bytes));
  nr->spans = (uint32_t)nr->spans_vec.len;
  nr->token_spans = 0;
  nr->lines_with_spans = 0;
  nr->covered_bytes = 0;
  nr->non_plain_bytes = 0;
  nr->plain_bytes = 0;
  for (i = 0; i < nr->spans_vec.len; i++) {
    Span *s = &nr->spans_vec.data[ i ];
    uint32_t len = s->end - s->start;

    nr->span_class_counts[ s->cls ]++;
    nr->span_class_bytes[ s->cls ] += len;
    nr->covered_bytes += len;
    if (s->cls == TC_PLAIN) nr->plain_bytes += len;
    else {
      nr->token_spans++;
      nr->non_plain_bytes += len;
    }
    if (!have_line || s->line != last_line) {
      nr->lines_with_spans++;
      last_line = s->line;
      have_line = true;
    }
  }
  nr->line_bytes = count_window_line_bytes(buf, win_start, win_end);
  nr->span_coverage_pct =
      nr->line_bytes == 0 ? 100.0 : (double)nr->covered_bytes * 100.0 / (double)nr->line_bytes;
  nr->token_coverage_pct =
      nr->line_bytes == 0 ? 0.0 : (double)nr->non_plain_bytes * 100.0 / (double)nr->line_bytes;
  nr->spans_per_sec = total_ms > 0.0 ? (double)nr->spans * 1000.0 / total_ms : 0.0;
  nr->tokens_per_sec = total_ms > 0.0 ? (double)nr->token_spans * 1000.0 / total_ms : 0.0;
}

static bool normalize_captures(const Buf *buf, CaptureVec *caps, uint32_t win_start,
                               uint32_t win_end, uint32_t max_spans,
                               uint32_t max_spans_per_line, NormalizeResult *nr,
                               Deadline *deadline) {
  size_t n = caps->len;
  size_t i;
  size_t k = 0;
  SegVec segs;
  CapHeap heap;
  uint32_t pos;
  size_t ci = 0;
  bool deadline_hit = false;
  uint32_t sweep_iters = 0;

  memset(&segs, 0, sizeof(segs));
  memset(&heap, 0, sizeof(heap));
  /* Keep only captures intersecting the window, clipped to it. */
  for (i = 0; i < n; i++) {
    Capture c = caps->data[ i ];

    if ((i & 4095u) == 0 && deadline_expired(deadline)) {
      deadline_hit = true;
      break;
    }
    if (c.end <= win_start || c.start >= win_end) continue;
    if (c.start < win_start) c.start = win_start;
    if (c.end > win_end) c.end = win_end;
    if (c.end <= c.start) continue;
    caps->data[ k++ ] = c;
  }
  caps->len = k;
  n = k;
  if (deadline_hit) return false;

  if (n > 0) {
    qsort(caps->data, n, sizeof(Capture), capture_sort_cmp);
    if (deadline_expired(deadline)) return false;
    compute_overlap_metrics(caps->data, n, &nr->overlap_captures, &nr->nested_captures,
                            &nr->equal_span_captures, &nr->overlap_bytes,
                            &nr->overlap_segments);
    if (deadline_expired(deadline)) return false;
  } else {
    nr->overlap_captures = 0;
    nr->nested_captures = 0;
    nr->equal_span_captures = 0;
    nr->overlap_bytes = 0;
    nr->overlap_segments = 0;
  }

  heap.caps = caps->data;
  pos = win_start;
  while (pos < win_end) {
    uint32_t next_pos;

    if ((sweep_iters++ & 4095u) == 0 && deadline_expired(deadline)) {
      deadline_hit = true;
      break;
    }
    while (ci < n && caps->data[ ci ].start <= pos) {
      if (caps->data[ ci ].end > pos) heap_push(&heap, ci);
      ci++;
    }
    while (heap.len > 0 && caps->data[ heap.data[ 0 ] ].end <= pos) heap_pop(&heap);
    if (heap.len > 0) {
      Capture *win = &caps->data[ heap.data[ 0 ] ];

      next_pos = win->end;
      if (ci < n && caps->data[ ci ].start < next_pos) next_pos = caps->data[ ci ].start;
      if (next_pos > win_end) next_pos = win_end;
      seg_vec_push(&segs, pos, next_pos, win->cls);
    } else {
      next_pos = ci < n ? caps->data[ ci ].start : win_end;
      if (next_pos > win_end) next_pos = win_end;
      if (next_pos <= pos) break;
      seg_vec_push(&segs, pos, next_pos, TC_PLAIN);
    }
    if (next_pos <= pos) break;
    pos = next_pos;
  }
  if (deadline_hit) {
    free(segs.data);
    free(heap.data);
    return false;
  }
  if (win_start < win_end && segs.len == 0) seg_vec_push(&segs, win_start, win_end, TC_PLAIN);

  spans_from_segments(buf, &segs, win_start, win_end, max_spans, max_spans_per_line,
                      &nr->spans_vec, &nr->lines_degraded, deadline, &deadline_hit);
  nr->spans_truncated = nr->spans_vec.truncated;
  free(segs.data);
  free(heap.data);
  return !deadline_hit;
}

static void usage(FILE *f) {
  fprintf(f,
    "usage: syntax-pilot [options] [file|-]\n"
    "  --lang go|json|c|plain|auto   language (default: auto from file extension)\n"
    "  --stats                       print one JSON stats line on stderr\n"
    "  --quiet                       suppress capture/span lines\n"
    "  --spans                       normalize captures and print per-line dense spans\n"
    "  --quality                     enable normalization metrics in stats (implies --stats)\n"
    "  --max-captures N              cap accepted captures (normalized default 500000)\n"
    "  --max-spans N                 cap emitted spans (default 500000)\n"
    "  --max-spans-per-line N        degrade lines over N spans to plain (default 256)\n"
    "  --incremental                 reparse after a single-line edit via ts_tree_edit\n"
    "  --edit-line N                 insert one 'x' at line N (default: middle line)\n"
    "  --timeout-ms N                cancel parse/query/normalize after N ms (0 = off)\n"
    "  --range START:END             limit query cursor/span window to [START,END)\n"
    "  --no-query                    parse only (skip highlight query)\n"
    "  --query PATH                  use a query file instead of the embedded one\n"
    "  --version                     print pilot version string\n"
    "  --help                        this help\n");
}

int main(int argc, char **argv) {
  const LangDef *lang = NULL;
  const char *lang_arg = "auto";
  const char *path = NULL;
  const char *query_path = NULL;
  bool want_stats = false;
  bool quiet = false;
  bool want_spans = false;
  bool quality = false;
  bool normalize = false;
  bool incremental = false;
  bool no_query = false;
  bool have_range = false;
  uint32_t range_start = 0;
  uint32_t range_end = 0;
  uint32_t edit_line = 0;
  bool max_captures_set = false;
  bool max_spans_set = false;
  bool max_spans_per_line_set = false;
  uint32_t max_captures = 0;
  uint32_t max_spans = DEFAULT_MAX_SPANS;
  uint32_t max_spans_per_line = DEFAULT_MAX_SPANS_PER_LINE;
  double timeout_ms = 0.0;
  double t_main = now_ms();
  double read_ms = 0.0;
  double teardown_ms = 0.0;
  double normalize_ms = 0.0;
  Buf buf;
  Deadline deadline;
  const TSLanguage *ts_lang = NULL;
  const char *query_src = NULL;
  unsigned long query_len = 0;
  TSQuery *query = NULL;
  TSQueryCursor *cursor = NULL;
  TSQueryError qerr = TSQueryErrorNone;
  uint32_t qerr_offset = 0;
  double query_new_ms = 0.0;
  double parse_ms = 0.0;
  double query_ms = 0.0;
  double incremental_ms = 0.0;
  bool timed_out = false;
  bool parse_ok = true;
  bool root_has_error = false;
  uint32_t captures = 0;
  uint32_t matches = 0;
  uint32_t last_match_id = UINT32_MAX;
  bool last_match_accepted = true;
  bool have_last_match = false;
  uint32_t counts[ TC_COUNT ];
  uint32_t unknown_capture_names = 0;
  uint32_t changed_range_count = 0;
  uint64_t changed_bytes = 0;
  size_t edit_byte = 0;
  uint32_t actual_edit_line = 0;
  char *query_error_str = NULL;
  NormalizeResult nr;
  CaptureVec captures_vec;
  RegexCache *regex_cache = NULL;
  uint32_t predicates_total = 0;
  int i;

  memset(counts, 0, sizeof(counts));
  memset(&nr, 0, sizeof(nr));
  memset(&captures_vec, 0, sizeof(captures_vec));

  for (i = 1; i < argc; i++) {
    const char *a = argv[i];

    if (strcmp(a, "--lang") == 0 && i + 1 < argc) {
      lang_arg = argv[++i];
    } else if (strcmp(a, "--stats") == 0) {
      want_stats = true;
    } else if (strcmp(a, "--quiet") == 0) {
      quiet = true;
    } else if (strcmp(a, "--spans") == 0) {
      want_spans = true;
    } else if (strcmp(a, "--quality") == 0) {
      quality = true;
    } else if (strcmp(a, "--incremental") == 0) {
      incremental = true;
    } else if (strcmp(a, "--edit-line") == 0 && i + 1 < argc) {
      edit_line = (uint32_t)strtoul(argv[++i], NULL, 10);
    } else if (strcmp(a, "--max-captures") == 0 && i + 1 < argc) {
      max_captures = (uint32_t)strtoul(argv[++i], NULL, 10);
      max_captures_set = true;
    } else if (strcmp(a, "--max-spans") == 0 && i + 1 < argc) {
      max_spans = (uint32_t)strtoul(argv[++i], NULL, 10);
      max_spans_set = true;
    } else if (strcmp(a, "--max-spans-per-line") == 0 && i + 1 < argc) {
      max_spans_per_line = (uint32_t)strtoul(argv[++i], NULL, 10);
      max_spans_per_line_set = true;
    } else if (strcmp(a, "--timeout-ms") == 0 && i + 1 < argc) {
      timeout_ms = strtod(argv[++i], NULL);
    } else if (strcmp(a, "--range") == 0 && i + 1 < argc) {
      char *endp = NULL;
      range_start = (uint32_t)strtoul(argv[++i], &endp, 10);
      if (!endp || *endp != ':') die("bad --range, expected START:END");
      range_end = (uint32_t)strtoul(endp + 1, NULL, 10);
      if (range_end < range_start) die("bad --range, END < START");
      have_range = true;
    } else if (strcmp(a, "--no-query") == 0) {
      no_query = true;
    } else if (strcmp(a, "--query") == 0 && i + 1 < argc) {
      query_path = argv[++i];
    } else if (strcmp(a, "--version") == 0) {
      printf("syntax-pilot m7t25 (tree-sitter v0.27.3)\n");
      return 0;
    } else if (strcmp(a, "--help") == 0 || strcmp(a, "-h") == 0) {
      usage(stdout);
      return 0;
    } else if (strcmp(a, "--") == 0) {
      if (i + 1 < argc) path = argv[++i];
      break;
    } else if (a[0] == '-' && a[1] != '\0') {
      fprintf(stderr, "syntax-pilot: unknown option %s\n", a);
      usage(stderr);
      return 2;
    } else {
      path = a;
    }
  }

  normalize = want_spans || quality;
  if (quality) want_stats = true;
  if (!normalize && !max_captures_set) max_captures = UINT32_MAX;
  if (normalize && !max_captures_set) max_captures = DEFAULT_MAX_CAPTURES;
  (void)max_spans_set;
  (void)max_spans_per_line_set;

  if (!path) path = "-";
  {
    double t_read = now_ms();
    buf = buf_read_file(path);
    read_ms = now_ms() - t_read;
  }
  if (buf.len > 0xFFFFFFFFu) die("input exceeds 4 GiB byte-offset limit");
  if (have_range) utf8_snap_range(&buf, &range_start, &range_end);

  if (strcmp(lang_arg, "auto") == 0) {
    lang = strcmp(path, "-") == 0 ? NULL : lang_from_path(path);
  } else {
    lang = find_lang(lang_arg);
    if (!lang && strcmp(lang_arg, "plain") != 0) {
      fprintf(stderr, "syntax-pilot: unknown language %s\n", lang_arg);
      return 2;
    }
  }

  if (lang) {
    ts_lang = lang->language();
    if (query_path) {
      FILE *qf = fopen(query_path, "rb");
      Buf qb;
      if (!qf) {
        fprintf(stderr, "syntax-pilot: open query %s: %s\n", query_path, strerror(errno));
        return 2;
      }
      qb = buf_read_stream(qf);
      fclose(qf);
      query_src = qb.data;
      query_len = qb.len;
    } else {
      query_src = lang->query;
      query_len = lang->query_len;
    }
    query_new_ms = now_ms();
    query = ts_query_new(ts_lang, query_src, (uint32_t)query_len, &qerr_offset, &qerr);
    query_new_ms = now_ms() - query_new_ms;
    if (!query) {
      const char *base = query_error_name(qerr);
      size_t n = strlen(base) + 32;
      query_error_str = xmalloc(n);
      snprintf(query_error_str, n, "%s at offset %u", base, qerr_offset);
    } else {
      uint32_t scount = ts_query_string_count(query);
      nr.predicates_unsupported = scan_query_predicates(query, &predicates_total);
      nr.predicates_total = predicates_total;
      regex_cache = xcalloc(scount ? scount : 1, sizeof(RegexCache));
    }
  }

  if (lang && ts_lang) {
    TSParser *parser = ts_parser_new();
    TSTree *tree;
    TSTree *new_tree = NULL;
    uint32_t win_start;
    uint32_t win_end;
    double t_norm = 0.0;

    if (!parser) die("ts_parser_new failed");
    if (!ts_parser_set_language(parser, ts_lang)) die("ts_parser_set_language rejected grammar");

    deadline.start_ms = now_ms();
    deadline.budget_ms = timeout_ms;
    deadline.timed_out = 0;

    parse_ms = now_ms();
    tree = parse_buf(parser, NULL, &buf, &deadline);
    parse_ms = now_ms() - parse_ms;
    if (!tree) {
      parse_ok = false;
      timed_out = true;
    }

    if (tree && !no_query && query) {
      TSQueryCursorOptions qopts;
      TSQueryMatch match;
      uint32_t capture_index;
      uint32_t seen = 0;
      uint32_t filtered_caps = 0;
      uint32_t filtered_matches = 0;
      uint32_t pred_evals = 0;
      uint64_t order = 0;

      cursor = ts_query_cursor_new();
      if (have_range) ts_query_cursor_set_byte_range(cursor, range_start, range_end);
      memset(&qopts, 0, sizeof(qopts));
      qopts.payload = &deadline;
      qopts.progress_callback = timeout_ms > 0.0 ? query_progress : NULL;
      query_ms = now_ms();
      ts_query_cursor_exec_with_options(cursor, query, ts_tree_root_node(tree), &qopts);
      while (ts_query_cursor_next_capture(cursor, &match, &capture_index)) {
        const TSQueryCapture *cap = &match.captures[ capture_index ];
        uint32_t name_len = 0;
        const char *name = ts_query_capture_name_for_id(query, cap->index, &name_len);
        enum token_class tc;
        uint32_t start;
        uint32_t end;
        bool accepted;

        seen++;
        if (!have_last_match || match.id != last_match_id) {
          accepted = evaluate_pattern_predicates(query, ts_lang, &match, &buf, regex_cache,
                                                 &pred_evals);
          last_match_id = match.id;
          last_match_accepted = accepted;
          have_last_match = true;
          if (accepted) matches++;
          else filtered_matches++;
        } else {
          accepted = last_match_accepted;
        }
        if (!accepted) {
          filtered_caps++;
          continue;
        }
        if ((uint64_t)captures + 1 > (uint64_t)max_captures) {
          nr.captures_capped_flag = true;
          break;
        }
        tc = capture_to_class(name, &unknown_capture_names);
        counts[ tc ]++;
        captures++;
        start = ts_node_start_byte(cap->node);
        end = ts_node_end_byte(cap->node);
        if (start >= end) {
          nr.zero_length_captures++;
          continue;
        }
        if (!quiet && !normalize)
          printf("%u\t%u\t%s\t%.*s\n", start, end, class_names[ tc ], (int)name_len, name);
        if (normalize) {
          Capture c;
          uint32_t cs = start;
          uint32_t ce = end;

          memset(&c, 0, sizeof(c));
          c.orig_start = start;
          c.orig_end = end;
          if (have_range) {
            if (cs < range_start) cs = range_start;
            if (ce > range_end) ce = range_end;
          }
          if (ce > buf.len) ce = (uint32_t)buf.len;
          if (cs > buf.len) cs = (uint32_t)buf.len;
          c.start = cs;
          c.end = ce;
          c.order = (uint32_t)order++;
          c.capture_id = cap->index;
          c.pattern_index = match.pattern_index;
          c.cls = (uint8_t)tc;
          c.dots = (uint8_t)dot_parts(name);
          capture_vec_push(&captures_vec, c);
        }
      }
      query_ms = now_ms() - query_ms;
      nr.captures_seen = seen;
      nr.captures_filtered = filtered_caps;
      nr.matches_filtered = filtered_matches;
      nr.predicates_evaluated = pred_evals;
      if (deadline.timed_out) {
        timed_out = true;
      }
      if (cursor) {
        ts_query_cursor_delete(cursor);
        cursor = NULL;
      }
    }

    if (tree) {
      TSNode root = ts_tree_root_node(tree);
      root_has_error = ts_node_has_error(root);

      if (incremental) {
        uint32_t lines = count_lines(&buf);
        uint32_t target = edit_line;
        Buf edited;
        TSInputEdit edit;
        uint32_t row = 0;
        uint32_t col = 0;
        uint32_t n_ranges = 0;
        TSRange *ranges;
        uint32_t j;
        double t0;

        if (target == 0) target = lines / 2 + 1;
        if (target < 1) target = 1;
        edit_byte = line_start_offset(&buf, target, &actual_edit_line);
        edit_point_for_offset(&buf, edit_byte, &row, &col);

        edited.len = buf.len + 1;
        edited.cap = edited.len;
        edited.data = xmalloc(edited.cap);
        memcpy(edited.data, buf.data, edit_byte);
        edited.data[ edit_byte ] = 'x';
        memcpy(edited.data + edit_byte + 1, buf.data + edit_byte, buf.len - edit_byte);

        memset(&edit, 0, sizeof(edit));
        edit.start_byte = (uint32_t)edit_byte;
        edit.old_end_byte = (uint32_t)edit_byte;
        edit.new_end_byte = (uint32_t)(edit_byte + 1);
        edit.start_point = (TSPoint){ row, col };
        edit.old_end_point = (TSPoint){ row, col };
        edit.new_end_point = (TSPoint){ row, col + 1 };
        ts_tree_edit(tree, &edit);

        deadline.start_ms = now_ms();
        deadline.budget_ms = timeout_ms;
        deadline.timed_out = 0;
        t0 = now_ms();
        new_tree = parse_buf(parser, tree, &edited, &deadline);
        incremental_ms = now_ms() - t0;
        if (!new_tree) {
          timed_out = true;
        } else {
          ranges = ts_tree_get_changed_ranges(tree, new_tree, &n_ranges);
          changed_range_count = n_ranges;
          for (j = 0; j < n_ranges; j++)
            changed_bytes += (uint64_t)(ranges[ j ].end_byte - ranges[ j ].start_byte);
          free(ranges);
          ts_tree_delete(new_tree);
        }
        free(edited.data);
      }
      {
        double t_td = now_ms();
        ts_tree_delete(tree);
        teardown_ms = now_ms() - t_td;
      }
    }
    if (parser) ts_parser_delete(parser);

    if (normalize) {
      t_norm = now_ms();
      win_start = have_range ? range_start : 0;
      win_end = have_range ? range_end : (uint32_t)buf.len;
      if (win_start > buf.len) win_start = (uint32_t)buf.len;
      if (win_end > buf.len) win_end = (uint32_t)buf.len;
      if (win_end < win_start) win_end = win_start;

      if (!parse_ok) {
        nr.degrade_reason = timed_out ? "parse_timeout" : "parse_failed";
      } else if (timed_out) {
        nr.degrade_reason = "query_timeout";
      } else if (no_query) {
        nr.degrade_reason = "no_query";
      } else if (!query) {
        nr.degrade_reason = query_error_str ? "query_error" : "no_query";
      } else if (nr.captures_capped_flag) {
        nr.degrade_reason = "capture_cap";
      }

      if (nr.degrade_reason) {
        nr.degraded = true;
        spans_plain_fallback(&buf, win_start, win_end, max_spans, &nr.spans_vec);
        nr.spans_truncated = nr.spans_vec.truncated;
      } else {
        bool norm_ok = normalize_captures(&buf, &captures_vec, win_start, win_end,
                                          max_spans, max_spans_per_line, &nr, &deadline);
        if (!norm_ok) {
          free(nr.spans_vec.data);
          memset(&nr.spans_vec, 0, sizeof(nr.spans_vec));
          nr.lines_degraded = 0;
          timed_out = true;
          nr.degraded = true;
          nr.degrade_reason = "normalize_timeout";
          spans_plain_fallback(&buf, win_start, win_end, max_spans, &nr.spans_vec);
          nr.spans_truncated = nr.spans_vec.truncated;
        } else if (nr.spans_truncated) {
          nr.degraded = true;
          nr.degrade_reason = "span_cap";
        } else if (nr.lines_degraded > 0) {
          nr.degraded = true;
          nr.degrade_reason = "line_span_cap";
        }
      }
      normalize_ms = now_ms() - t_norm;
      nr.normalize_ms = normalize_ms;
      normalize_finish_stats(&buf, win_start, win_end, normalize_ms, &nr);
    }
  } else if (normalize) {
    /* plain language / auto unresolved: dense plain spans are the fallback. */
    uint32_t win_start = have_range ? range_start : 0;
    uint32_t win_end = have_range ? range_end : (uint32_t)buf.len;
    double t_norm;

    if (win_start > buf.len) win_start = (uint32_t)buf.len;
    if (win_end > buf.len) win_end = (uint32_t)buf.len;
    if (win_end < win_start) win_end = win_start;
    t_norm = now_ms();
    nr.degraded = true;
    nr.degrade_reason = "unsupported_language";
    spans_plain_fallback(&buf, win_start, win_end, max_spans, &nr.spans_vec);
    nr.spans_truncated = nr.spans_vec.truncated;
    normalize_ms = now_ms() - t_norm;
    nr.normalize_ms = normalize_ms;
    normalize_finish_stats(&buf, win_start, win_end, normalize_ms, &nr);
  }

  if (want_spans && !quiet) {
    size_t si;

    for (si = 0; si < nr.spans_vec.len; si++) {
      Span *s = &nr.spans_vec.data[ si ];

      printf("%u\t%u\t%u\t%s\n", s->line, s->start, s->end, class_names[ s->cls ]);
    }
  }

  if (want_stats) {
    double total_ms = now_ms() - t_main;
    FILE *f = stderr;

    if (normalize) {
      nr.spans_per_sec = total_ms > 0.0 ? (double)nr.spans * 1000.0 / total_ms : 0.0;
      nr.tokens_per_sec = total_ms > 0.0 ? (double)nr.token_spans * 1000.0 / total_ms : 0.0;
    }
    fprintf(f, "{\"lang\":");
    json_escape(f, lang ? lang->name : "plain");
    fprintf(f, ",\"bytes\":%zu,\"lines\":%u", buf.len, count_lines(&buf));
    fprintf(f, ",\"read_ms\":%.4f,\"parse_ms\":%.4f,\"query_new_ms\":%.4f,\"query_ms\":%.4f,"
               "\"teardown_ms\":%.4f,\"total_ms\":%.4f",
            read_ms, parse_ms, query_new_ms, query_ms, teardown_ms, total_ms);
    fprintf(f, ",\"captures\":%u,\"matches\":%u,\"query_capture_types\":%u", captures, matches,
            query ? ts_query_capture_count(query) : 0);
    fprintf(f, ",\"captures_seen\":%u,\"captures_filtered\":%u,\"matches_filtered\":%u,"
               "\"predicates_evaluated\":%u,\"predicates_total\":%u,\"predicates_unsupported\":%u",
            nr.captures_seen, nr.captures_filtered, nr.matches_filtered,
            nr.predicates_evaluated, nr.predicates_total, nr.predicates_unsupported);
    fprintf(f, ",\"zero_length_captures\":%u,\"captures_capped\":%s",
            nr.zero_length_captures, nr.captures_capped_flag ? "true" : "false");
    fprintf(f, ",\"root_has_error\":%s,\"timed_out\":%s,\"timeout_ms\":%.3f", root_has_error ? "true" : "false",
            timed_out ? "true" : "false", timeout_ms);
    fprintf(f, ",\"unknown_capture_names\":%u,\"rss_kb\":%ld,\"peak_rss_kb\":%ld",
            unknown_capture_names, proc_status_kb("VmRSS:"), peak_rss_kb());
    fprintf(f, ",\"parse_ok\":%s", parse_ok ? "true" : "false");
    fprintf(f, ",\"class_counts\":{");
    for (i = 0; i < TC_COUNT; i++)
      fprintf(f, "%s\"%s\":%u", i ? "," : "", class_names[i], counts[i]);
    fprintf(f, "}");
    if (normalize) {
      fprintf(f, ",\"normalized\":true,\"normalize_ms\":%.4f", nr.normalize_ms);
      fprintf(f, ",\"max_captures\":%u,\"max_spans\":%u,\"max_spans_per_line\":%u",
              max_captures == UINT32_MAX ? 0 : max_captures, max_spans, max_spans_per_line);
      fprintf(f, ",\"overlapping_captures\":%u,\"nested_captures\":%u,"
                 "\"equal_span_captures\":%u,\"overlap_bytes\":%llu,\"overlap_segments\":%u",
              nr.overlap_captures, nr.nested_captures, nr.equal_span_captures,
              (unsigned long long)nr.overlap_bytes, nr.overlap_segments);
      fprintf(f, ",\"spans\":%u,\"token_spans\":%u,\"lines_with_spans\":%u",
              nr.spans, nr.token_spans, nr.lines_with_spans);
      fprintf(f, ",\"covered_bytes\":%llu,\"line_bytes\":%llu,"
                 "\"non_plain_bytes\":%llu,\"plain_bytes\":%llu",
              (unsigned long long)nr.covered_bytes, (unsigned long long)nr.line_bytes,
              (unsigned long long)nr.non_plain_bytes, (unsigned long long)nr.plain_bytes);
      fprintf(f, ",\"span_coverage_pct\":%.4f,\"token_coverage_pct\":%.4f",
              nr.span_coverage_pct, nr.token_coverage_pct);
      fprintf(f, ",\"spans_per_sec\":%.1f,\"tokens_per_sec\":%.1f",
              nr.spans_per_sec, nr.tokens_per_sec);
      fprintf(f, ",\"lines_degraded\":%u,\"spans_truncated\":%s,"
                 "\"degraded\":%s,\"degrade_reason\":",
              nr.lines_degraded, nr.spans_truncated ? "true" : "false",
              nr.degraded ? "true" : "false");
      if (nr.degrade_reason) json_escape(f, nr.degrade_reason);
      else fprintf(f, "null");
      fprintf(f, ",\"span_class_counts\":{");
      for (i = 0; i < TC_COUNT; i++)
        fprintf(f, "%s\"%s\":%u", i ? "," : "", class_names[i], nr.span_class_counts[i]);
      fprintf(f, "},\"span_class_bytes\":{");
      for (i = 0; i < TC_COUNT; i++)
        fprintf(f, "%s\"%s\":%llu", i ? "," : "", class_names[i],
                (unsigned long long)nr.span_class_bytes[i]);
      fprintf(f, "}");
    }
    if (incremental)
      fprintf(f, ",\"incremental_ms\":%.4f,\"changed_ranges\":%u,\"changed_bytes\":%llu,"
                 "\"edit_byte\":%zu,\"edit_line\":%u",
              incremental_ms, changed_range_count, (unsigned long long)changed_bytes, edit_byte,
              actual_edit_line);
    if (have_range)
      fprintf(f, ",\"query_range\":[%u,%u]", range_start, range_end);
    if (query_error_str) {
      fprintf(f, ",\"query_error\":");
      json_escape(f, query_error_str);
    } else if (lang) {
      fprintf(f, ",\"query_error\":null");
    }
    fprintf(f, "}\n");
  }

  if (regex_cache) {
    uint32_t scount = query ? ts_query_string_count(query) : 0;
    uint32_t ri;

    for (ri = 0; ri < scount; ri++)
      if (regex_cache[ ri ].tried && regex_cache[ ri ].ok) regfree(&regex_cache[ ri ].re);
    free(regex_cache);
  }
  if (query) ts_query_delete(query);
  if (cursor) ts_query_cursor_delete(cursor);
  free(nr.spans_vec.data);
  free(captures_vec.data);
  free(query_error_str);
  free(buf.data);
  return 0;
}
