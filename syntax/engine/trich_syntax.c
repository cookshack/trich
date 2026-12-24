/*
 * M7-T26 production tree-sitter syntax engine library (D22).
 *
 * Wraps the pinned vendored tree-sitter runtime plus Go/JSON/C/JavaScript/Python
 * and SQL/HTML/XML/Make/CMake grammars,
 * lazily initializes per-instance parser/query caches (no mutable globals),
 * uses the M7-T25 embedded query supplements generated deterministically by
 * gen_queries.py, applies M7-T20 capture normalization/predicates/windows/
 * caps, and provides an optional bounded pthread worker. No host integration
 * lives here; the host links build/libtrich_syntax.a.
 */
#define _POSIX_C_SOURCE 200809L

#include "trich_syntax.h"
#include "trich_syntax_internal.h"

#include <errno.h>
#include <pthread.h>
#include <regex.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <time.h>

#include <tree_sitter/api.h>
#include "queries_gen.h"

#ifdef TRICH_SYNTAX_HAVE_GO
const TSLanguage *tree_sitter_go(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_JSON
const TSLanguage *tree_sitter_json(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_C
const TSLanguage *tree_sitter_c(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_JS
const TSLanguage *tree_sitter_javascript(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_PY
const TSLanguage *tree_sitter_python(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_SQL
const TSLanguage *tree_sitter_sql(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_HTML
const TSLanguage *tree_sitter_html(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_XML
const TSLanguage *tree_sitter_xml(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_MAKE
const TSLanguage *tree_sitter_make(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_CMAKE
const TSLanguage *tree_sitter_cmake(void);
#endif
#ifdef TRICH_SYNTAX_HAVE_CSS
const TSLanguage *tree_sitter_css(void);
#endif

#define DEFAULT_MAX_SOURCE_BYTES (16u * 1024u * 1024u)
#define DEFAULT_MAX_LINE_BYTES (1024u * 1024u)
#define DEFAULT_MAX_CAPTURES 500000u
#define DEFAULT_MAX_SPANS 500000u
#define DEFAULT_MAX_SPANS_PER_LINE 256u
#define DEFAULT_TIMEOUT_MS 0.0
#define DEFAULT_MAX_WINDOWS 64u

typedef struct {
  const char *name;
  const char *query;
  unsigned long query_len;
  const TSLanguage *(*language)(void);
} LangDef;

static double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

static void copy_error(char *dst, size_t dst_size, const char *src) {
  if (!dst || dst_size == 0) return;
  if (!src) src = "";
  if (strlen(src) >= dst_size) {
    memcpy(dst, src, dst_size - 1);
    dst[ dst_size - 1 ] = '\0';
  } else {
    memcpy(dst, src, strlen(src) + 1);
  }
}

void trich_syntax_config_init(trich_syntax_config *config) {
  if (!config) return;
  memset(config, 0, sizeof(*config));
  config->max_source_bytes = DEFAULT_MAX_SOURCE_BYTES;
  config->max_line_bytes = DEFAULT_MAX_LINE_BYTES;
  config->max_captures = DEFAULT_MAX_CAPTURES;
  config->max_spans = DEFAULT_MAX_SPANS;
  config->max_spans_per_line = DEFAULT_MAX_SPANS_PER_LINE;
  config->timeout_ms = DEFAULT_TIMEOUT_MS;
  config->max_windows = DEFAULT_MAX_WINDOWS;
}

void trich_syntax_spans_init(trich_syntax_spans *spans) {
  if (!spans) return;
  memset(spans, 0, sizeof(*spans));
}

void trich_syntax_spans_free(trich_syntax_spans *spans) {
  if (!spans) return;
  free(spans->items);
  memset(spans, 0, sizeof(*spans));
}

void trich_syntax_changes_init(trich_syntax_changes *changes) {
  if (!changes) return;
  memset(changes, 0, sizeof(*changes));
}

void trich_syntax_changes_free(trich_syntax_changes *changes) {
  if (!changes) return;
  free(changes->ranges);
  memset(changes, 0, sizeof(*changes));
}

/* ---- Language registry and class names --------------------------------- */

static const LangDef *find_lang_def(trich_syntax_lang lang) {
#ifdef TRICH_SYNTAX_HAVE_GO
  static const LangDef def_go = { "go", NULL, 0, tree_sitter_go };
#endif
#ifdef TRICH_SYNTAX_HAVE_JSON
  static const LangDef def_json = { "json", NULL, 0, tree_sitter_json };
#endif
#ifdef TRICH_SYNTAX_HAVE_C
  static const LangDef def_c = { "c", NULL, 0, tree_sitter_c };
#endif
#ifdef TRICH_SYNTAX_HAVE_JS
  static const LangDef def_js = { "js", NULL, 0, tree_sitter_javascript };
#endif
#ifdef TRICH_SYNTAX_HAVE_PY
  static const LangDef def_py = { "py", NULL, 0, tree_sitter_python };
#endif
#ifdef TRICH_SYNTAX_HAVE_SQL
  static const LangDef def_sql = { "sql", NULL, 0, tree_sitter_sql };
#endif
#ifdef TRICH_SYNTAX_HAVE_HTML
  static const LangDef def_html = { "html", NULL, 0, tree_sitter_html };
#endif
#ifdef TRICH_SYNTAX_HAVE_XML
  static const LangDef def_xml = { "xml", NULL, 0, tree_sitter_xml };
#endif
#ifdef TRICH_SYNTAX_HAVE_MAKE
  static const LangDef def_make = { "make", NULL, 0, tree_sitter_make };
#endif
#ifdef TRICH_SYNTAX_HAVE_CMAKE
  static const LangDef def_cmake = { "cmake", NULL, 0, tree_sitter_cmake };
#endif
#ifdef TRICH_SYNTAX_HAVE_CSS
  static const LangDef def_css = { "css", NULL, 0, tree_sitter_css };
#endif

  switch (lang) {
#ifdef TRICH_SYNTAX_HAVE_GO
    case TRICH_SYNTAX_LANG_GO: return &def_go;
#endif
#ifdef TRICH_SYNTAX_HAVE_JSON
    case TRICH_SYNTAX_LANG_JSON: return &def_json;
#endif
#ifdef TRICH_SYNTAX_HAVE_C
    case TRICH_SYNTAX_LANG_C: return &def_c;
#endif
#ifdef TRICH_SYNTAX_HAVE_JS
    case TRICH_SYNTAX_LANG_JS: return &def_js;
#endif
#ifdef TRICH_SYNTAX_HAVE_PY
    case TRICH_SYNTAX_LANG_PY: return &def_py;
#endif
#ifdef TRICH_SYNTAX_HAVE_SQL
    case TRICH_SYNTAX_LANG_SQL: return &def_sql;
#endif
#ifdef TRICH_SYNTAX_HAVE_HTML
    case TRICH_SYNTAX_LANG_HTML: return &def_html;
#endif
#ifdef TRICH_SYNTAX_HAVE_XML
    case TRICH_SYNTAX_LANG_XML: return &def_xml;
#endif
#ifdef TRICH_SYNTAX_HAVE_MAKE
    case TRICH_SYNTAX_LANG_MAKE: return &def_make;
#endif
#ifdef TRICH_SYNTAX_HAVE_CMAKE
    case TRICH_SYNTAX_LANG_CMAKE: return &def_cmake;
#endif
#ifdef TRICH_SYNTAX_HAVE_CSS
    case TRICH_SYNTAX_LANG_CSS: return &def_css;
#endif
    default: return NULL;
  }
}

static const char *lang_query_src(trich_syntax_lang lang, unsigned long *len_out) {
  switch (lang) {
#ifdef TRICH_SYNTAX_HAVE_GO
    case TRICH_SYNTAX_LANG_GO:
      *len_out = QUERY_GO_LEN;
      return QUERY_GO;
#endif
#ifdef TRICH_SYNTAX_HAVE_JSON
    case TRICH_SYNTAX_LANG_JSON:
      *len_out = QUERY_JSON_LEN;
      return QUERY_JSON;
#endif
#ifdef TRICH_SYNTAX_HAVE_C
    case TRICH_SYNTAX_LANG_C:
      *len_out = QUERY_C_LEN;
      return QUERY_C;
#endif
#ifdef TRICH_SYNTAX_HAVE_JS
    case TRICH_SYNTAX_LANG_JS:
      *len_out = QUERY_JS_LEN;
      return QUERY_JS;
#endif
#ifdef TRICH_SYNTAX_HAVE_PY
    case TRICH_SYNTAX_LANG_PY:
      *len_out = QUERY_PY_LEN;
      return QUERY_PY;
#endif
#ifdef TRICH_SYNTAX_HAVE_SQL
    case TRICH_SYNTAX_LANG_SQL:
      *len_out = QUERY_SQL_LEN;
      return QUERY_SQL;
#endif
#ifdef TRICH_SYNTAX_HAVE_HTML
    case TRICH_SYNTAX_LANG_HTML:
      *len_out = QUERY_HTML_LEN;
      return QUERY_HTML;
#endif
#ifdef TRICH_SYNTAX_HAVE_XML
    case TRICH_SYNTAX_LANG_XML:
      *len_out = QUERY_XML_LEN;
      return QUERY_XML;
#endif
#ifdef TRICH_SYNTAX_HAVE_MAKE
    case TRICH_SYNTAX_LANG_MAKE:
      *len_out = QUERY_MAKE_LEN;
      return QUERY_MAKE;
#endif
#ifdef TRICH_SYNTAX_HAVE_CMAKE
    case TRICH_SYNTAX_LANG_CMAKE:
      *len_out = QUERY_CMAKE_LEN;
      return QUERY_CMAKE;
#endif
#ifdef TRICH_SYNTAX_HAVE_CSS
    case TRICH_SYNTAX_LANG_CSS:
      *len_out = QUERY_CSS_LEN;
      return QUERY_CSS;
#endif
    default:
      *len_out = 0;
      return NULL;
  }
}

const char *trich_syntax_language_name(trich_syntax_lang lang) {
  switch (lang) {
    case TRICH_SYNTAX_LANG_GO: return "go";
    case TRICH_SYNTAX_LANG_JSON: return "json";
    case TRICH_SYNTAX_LANG_C: return "c";
    case TRICH_SYNTAX_LANG_JS: return "js";
    case TRICH_SYNTAX_LANG_PY: return "py";
    case TRICH_SYNTAX_LANG_SQL: return "sql";
    case TRICH_SYNTAX_LANG_HTML: return "html";
    case TRICH_SYNTAX_LANG_XML: return "xml";
    case TRICH_SYNTAX_LANG_MAKE: return "make";
    case TRICH_SYNTAX_LANG_CMAKE: return "cmake";
    case TRICH_SYNTAX_LANG_CSS: return "css";
    case TRICH_SYNTAX_LANG_PLAIN:
    default: return "plain";
  }
}

trich_syntax_lang trich_syntax_language_from_name(const char *name) {
  if (!name) return TRICH_SYNTAX_LANG_PLAIN;
  if (strcasecmp(name, "go") == 0 || strcasecmp(name, "golang") == 0)
    return TRICH_SYNTAX_LANG_GO;
  if (strcasecmp(name, "json") == 0) return TRICH_SYNTAX_LANG_JSON;
  if (strcasecmp(name, "c") == 0) return TRICH_SYNTAX_LANG_C;
  if (strcasecmp(name, "js") == 0 || strcasecmp(name, "javascript") == 0)
    return TRICH_SYNTAX_LANG_JS;
  if (strcasecmp(name, "py") == 0 || strcasecmp(name, "python") == 0)
    return TRICH_SYNTAX_LANG_PY;
  if (strcasecmp(name, "sql") == 0) return TRICH_SYNTAX_LANG_SQL;
  if (strcasecmp(name, "html") == 0) return TRICH_SYNTAX_LANG_HTML;
  if (strcasecmp(name, "xml") == 0) return TRICH_SYNTAX_LANG_XML;
  if (strcasecmp(name, "make") == 0 || strcasecmp(name, "makefile") == 0)
    return TRICH_SYNTAX_LANG_MAKE;
  if (strcasecmp(name, "cmake") == 0) return TRICH_SYNTAX_LANG_CMAKE;
  if (strcasecmp(name, "css") == 0 || strcasecmp(name, "stylesheet") == 0)
    return TRICH_SYNTAX_LANG_CSS;
  return TRICH_SYNTAX_LANG_PLAIN;
}

static const char *path_basename(const char *path) {
  const char *base = path;
  const char *p;

  for (p = path; *p; p++)
    if (*p == '/' || *p == '\\') base = p + 1;
  return base;
}

static int path_ends_with_ci(const char *path, const char *suffix) {
  size_t plen = strlen(path);
  size_t slen = strlen(suffix);

  if (plen < slen) return 0;
  return strcasecmp(path + plen - slen, suffix) == 0;
}

trich_syntax_lang trich_syntax_detect_language(const char *path) {
  const char *base;
  const char *dot;
  const char *ext;

  if (!path) return TRICH_SYNTAX_LANG_PLAIN;
  base = path_basename(path);
  if (strcasecmp(base, "CMakeLists.txt") == 0)
    return TRICH_SYNTAX_LANG_CMAKE;
  if (strcasecmp(base, "Makefile") == 0 ||
      strcasecmp(base, "GNUmakefile") == 0 ||
      strcasecmp(base, "makefile") == 0 ||
      strcasecmp(base, "BSDmakefile") == 0)
    return TRICH_SYNTAX_LANG_MAKE;
  if (path_ends_with_ci(path, ".cmake.in"))
    return TRICH_SYNTAX_LANG_CMAKE;
  dot = strrchr(base, '.');
  if (!dot) return TRICH_SYNTAX_LANG_PLAIN;
  ext = dot + 1;
  if (strcasecmp(ext, "go") == 0) return TRICH_SYNTAX_LANG_GO;
  if (strcasecmp(ext, "json") == 0) return TRICH_SYNTAX_LANG_JSON;
  if (strcasecmp(ext, "c") == 0 || strcasecmp(ext, "h") == 0)
    return TRICH_SYNTAX_LANG_C;
  if (strcasecmp(ext, "js") == 0 || strcasecmp(ext, "jsx") == 0 ||
      strcasecmp(ext, "mjs") == 0 || strcasecmp(ext, "cjs") == 0 ||
      strcasecmp(ext, "ts") == 0)
    return TRICH_SYNTAX_LANG_JS;
  if (strcasecmp(ext, "py") == 0 || strcasecmp(ext, "pyw") == 0)
    return TRICH_SYNTAX_LANG_PY;
  if (strcasecmp(ext, "sql") == 0) return TRICH_SYNTAX_LANG_SQL;
  if (strcasecmp(ext, "html") == 0 || strcasecmp(ext, "htm") == 0 ||
      strcasecmp(ext, "xhtml") == 0)
    return TRICH_SYNTAX_LANG_HTML;
  if (strcasecmp(ext, "xml") == 0 || strcasecmp(ext, "xsl") == 0 ||
      strcasecmp(ext, "xslt") == 0 || strcasecmp(ext, "xsd") == 0 ||
      strcasecmp(ext, "svg") == 0 || strcasecmp(ext, "rss") == 0 ||
      strcasecmp(ext, "atom") == 0 || strcasecmp(ext, "plist") == 0 ||
      strcasecmp(ext, "csproj") == 0 || strcasecmp(ext, "vcxproj") == 0 ||
      strcasecmp(ext, "props") == 0 || strcasecmp(ext, "targets") == 0)
    return TRICH_SYNTAX_LANG_XML;
  if (strcasecmp(ext, "mk") == 0 || strcasecmp(ext, "mak") == 0 ||
      strcasecmp(ext, "make") == 0)
    return TRICH_SYNTAX_LANG_MAKE;
  if (strcasecmp(ext, "cmake") == 0) return TRICH_SYNTAX_LANG_CMAKE;
  if (strcasecmp(ext, "css") == 0) return TRICH_SYNTAX_LANG_CSS;
  return TRICH_SYNTAX_LANG_PLAIN;
}

int trich_syntax_language_supported(trich_syntax_lang lang) {
  return find_lang_def(lang) != NULL;
}

static const char *class_names[ TRICH_SYNTAX_CLASS_COUNT ] = {
  "plain", "comment", "keyword", "string", "number", "type",
  "function", "variable", "constant", "regexp", "preprocessor", "meta",
  "operator", "error"
};

const char *trich_syntax_class_name(trich_syntax_class cls) {
  if ((unsigned)cls >= TRICH_SYNTAX_CLASS_COUNT) return "plain";
  return class_names[ cls ];
}

const char *trich_syntax_status_name(trich_syntax_status status) {
  switch (status) {
    case TRICH_SYNTAX_STATUS_OK: return "ok";
    case TRICH_SYNTAX_STATUS_DEGRADED: return "degraded";
    case TRICH_SYNTAX_STATUS_TIMEOUT: return "timeout";
    case TRICH_SYNTAX_STATUS_CANCELLED: return "cancelled";
    case TRICH_SYNTAX_STATUS_INVALID_ARG: return "invalid_arg";
    case TRICH_SYNTAX_STATUS_NO_TEXT: return "no_text";
    case TRICH_SYNTAX_STATUS_STALE_REVISION: return "stale_revision";
    case TRICH_SYNTAX_STATUS_NO_MEMORY: return "no_memory";
    case TRICH_SYNTAX_STATUS_INTERNAL: return "internal";
    case TRICH_SYNTAX_STATUS_IO_ERROR: return "io_error";
    default: return "unknown";
  }
}

const char *trich_syntax_state_name(trich_syntax_state state) {
  switch (state) {
    case TRICH_SYNTAX_STATE_OK: return "ok";
    case TRICH_SYNTAX_STATE_DEGRADED: return "degraded";
    case TRICH_SYNTAX_STATE_TRUNCATED: return "truncated";
    case TRICH_SYNTAX_STATE_ERROR: return "error";
    default: return "unknown";
  }
}

const char *trich_syntax_reason_name(trich_syntax_reason reason) {
  switch (reason) {
    case TRICH_SYNTAX_REASON_NONE: return "none";
    case TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE: return "unsupported_language";
    case TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES: return "max_source_bytes";
    case TRICH_SYNTAX_REASON_MAX_LINE_BYTES: return "max_line_bytes";
    case TRICH_SYNTAX_REASON_PARSE_FAILED: return "parse_failed";
    case TRICH_SYNTAX_REASON_PARSE_TIMEOUT: return "parse_timeout";
    case TRICH_SYNTAX_REASON_QUERY_ERROR: return "query_error";
    case TRICH_SYNTAX_REASON_QUERY_TIMEOUT: return "query_timeout";
    case TRICH_SYNTAX_REASON_NORMALIZE_TIMEOUT: return "normalize_timeout";
    case TRICH_SYNTAX_REASON_CAPTURE_CAP: return "capture_cap";
    case TRICH_SYNTAX_REASON_SPAN_CAP: return "span_cap";
    case TRICH_SYNTAX_REASON_LINE_SPAN_CAP: return "line_span_cap";
    case TRICH_SYNTAX_REASON_NO_QUERY: return "no_query";
    case TRICH_SYNTAX_REASON_MAX_WINDOWS: return "max_windows";
    case TRICH_SYNTAX_REASON_CANCELLED: return "cancelled";
    case TRICH_SYNTAX_REASON_REVISION_MISMATCH: return "revision_mismatch";
    default: return "unknown";
  }
}

/* ---- UTF-8 range snapping and edit points ------------------------------ */

static int utf8_is_cont(unsigned char c) {
  return (c & 0xC0) == 0x80;
}

static void utf8_snap_range(const unsigned char *data, size_t len, uint32_t *start,
                            uint32_t *end) {
  uint32_t s = *start;
  uint32_t e = *end;

  if (s > len) s = (uint32_t)len;
  if (e > len) e = (uint32_t)len;
  while (s < e && s < len && utf8_is_cont(data[ s ])) s++;
  while (e > s && e < len && utf8_is_cont(data[ e ])) e--;
  *start = s;
  *end = e;
}

void trich_syntax_point_for_offset(const void *data, size_t len, uint32_t offset,
                                  uint32_t *row, uint32_t *col) {
  const unsigned char *p = data;
  uint32_t r = 0;
  uint32_t c = 0;
  size_t i;

  if (!data) len = 0;
  if (offset > len) offset = (uint32_t)len;
  for (i = 0; i < offset; i++) {
    if (p[ i ] == '\n') {
      r++;
      c = 0;
    } else {
      c++;
    }
  }
  if (row) *row = r;
  if (col) *col = c;
}

int trich_syntax_edit_init(trich_syntax_edit *edit,
                          const void *old_data, size_t old_len,
                          uint32_t start_byte, uint32_t old_end_byte,
                          const void *replacement, size_t replacement_len) {
  uint32_t row = 0;
  uint32_t col = 0;
  const unsigned char *rep = replacement;
  size_t i;

  if (!edit) return -1;
  if (old_len > 0 && !old_data) return -1;
  if (start_byte > old_end_byte || old_end_byte > old_len) return -1;
  if (replacement_len > 0 && !replacement) return -1;
  if (replacement_len > 0xFFFFFFFFu) return -1;
  if ((uint64_t)start_byte + (uint64_t)replacement_len > 0xFFFFFFFFu) return -1;
  memset(edit, 0, sizeof(*edit));
  edit->start_byte = start_byte;
  edit->old_end_byte = old_end_byte;
  edit->new_end_byte = (uint32_t)(start_byte + (uint32_t)replacement_len);
  trich_syntax_point_for_offset(old_data, old_len, start_byte, &row, &col);
  edit->start_row = row;
  edit->start_col = col;
  trich_syntax_point_for_offset(old_data, old_len, old_end_byte, &row, &col);
  edit->old_end_row = row;
  edit->old_end_col = col;
  trich_syntax_point_for_offset(old_data, old_len, start_byte, &row, &col);
  for (i = 0; i < replacement_len; i++) {
    if (rep[ i ] == '\n') {
      row++;
      col = 0;
    } else {
      col++;
    }
  }
  edit->new_end_row = row;
  edit->new_end_col = col;
  edit->replacement = replacement;
  edit->replacement_len = replacement_len;
  return 0;
}

/* ---- Token classes and predicate evaluation ---------------------------- */

static trich_syntax_class map_capture(const char *name) {
  char base[ 64 ];
  size_t i;
  size_t n = 0;

  if (strstr(name, ".error") || strstr(name, ".invalid"))
    return TRICH_SYNTAX_CLASS_ERROR;
  for (i = 0; name[i] && name[i] != '.' && name[i] != ':' && n + 1 < sizeof(base); i++)
    base[ n++ ] = name[i];
  base[ n ] = '\0';

  if (strcmp(base, "comment") == 0) return TRICH_SYNTAX_CLASS_COMMENT;
  if (strcmp(base, "keyword") == 0) return TRICH_SYNTAX_CLASS_KEYWORD;
  if (strcmp(base, "operator") == 0) return TRICH_SYNTAX_CLASS_OPERATOR;
  if (strcmp(base, "delimiter") == 0) return TRICH_SYNTAX_CLASS_OPERATOR;
  if (strcmp(base, "punctuation") == 0) return TRICH_SYNTAX_CLASS_OPERATOR;
  if (strcmp(base, "string") == 0) return TRICH_SYNTAX_CLASS_STRING;
  if (strcmp(base, "escape") == 0) return TRICH_SYNTAX_CLASS_STRING;
  if (strcmp(base, "number") == 0) return TRICH_SYNTAX_CLASS_NUMBER;
  if (strcmp(base, "float") == 0) return TRICH_SYNTAX_CLASS_NUMBER;
  if (strcmp(base, "type") == 0) return TRICH_SYNTAX_CLASS_TYPE;
  if (strcmp(base, "constructor") == 0) return TRICH_SYNTAX_CLASS_TYPE;
  if (strcmp(base, "tag") == 0) return TRICH_SYNTAX_CLASS_TYPE;
  if (strcmp(base, "namespace") == 0) return TRICH_SYNTAX_CLASS_META;
  if (strcmp(base, "module") == 0) return TRICH_SYNTAX_CLASS_META;
  if (strcmp(base, "function") == 0) return TRICH_SYNTAX_CLASS_FUNCTION;
  if (strcmp(base, "method") == 0) return TRICH_SYNTAX_CLASS_FUNCTION;
  if (strcmp(base, "variable") == 0) return TRICH_SYNTAX_CLASS_VARIABLE;
  if (strcmp(base, "property") == 0) return TRICH_SYNTAX_CLASS_VARIABLE;
  if (strcmp(base, "field") == 0) return TRICH_SYNTAX_CLASS_VARIABLE;
  if (strcmp(base, "parameter") == 0) return TRICH_SYNTAX_CLASS_VARIABLE;
  if (strcmp(base, "attribute") == 0) return TRICH_SYNTAX_CLASS_VARIABLE;
  if (strcmp(base, "constant") == 0) return TRICH_SYNTAX_CLASS_CONSTANT;
  if (strcmp(base, "boolean") == 0) return TRICH_SYNTAX_CLASS_CONSTANT;
  if (strcmp(base, "regexp") == 0) return TRICH_SYNTAX_CLASS_REGEXP;
  if (strcmp(base, "preproc") == 0) return TRICH_SYNTAX_CLASS_PREPROCESSOR;
  if (strcmp(base, "preprocessor") == 0) return TRICH_SYNTAX_CLASS_PREPROCESSOR;
  if (strcmp(base, "include") == 0) return TRICH_SYNTAX_CLASS_PREPROCESSOR;
  if (strcmp(base, "meta") == 0) return TRICH_SYNTAX_CLASS_META;
  if (strcmp(base, "label") == 0) return TRICH_SYNTAX_CLASS_META;
  if (strcmp(base, "embedded") == 0) return TRICH_SYNTAX_CLASS_META;
  if (strcmp(base, "conditional") == 0) return TRICH_SYNTAX_CLASS_KEYWORD;
  if (strcmp(base, "repeat") == 0) return TRICH_SYNTAX_CLASS_KEYWORD;
  if (strcmp(base, "storageclass") == 0) return TRICH_SYNTAX_CLASS_KEYWORD;
  if (strcmp(base, "exception") == 0) return TRICH_SYNTAX_CLASS_KEYWORD;
  if (strcmp(base, "none") == 0) return TRICH_SYNTAX_CLASS_PLAIN;
  if (strcmp(base, "spell") == 0) return TRICH_SYNTAX_CLASS_PLAIN;
  if (strcmp(base, "nospell") == 0) return TRICH_SYNTAX_CLASS_PLAIN;
  if (strcmp(base, "clean") == 0) return TRICH_SYNTAX_CLASS_PLAIN;
  if (strcmp(base, "text") == 0) return TRICH_SYNTAX_CLASS_PLAIN;
  if (strcmp(base, "markup") == 0) return TRICH_SYNTAX_CLASS_PLAIN;
  if (strcmp(base, "error") == 0) return TRICH_SYNTAX_CLASS_ERROR;
  if (strcmp(base, "invalid") == 0) return TRICH_SYNTAX_CLASS_ERROR;
  return TRICH_SYNTAX_CLASS_COUNT;
}

static int class_rank(trich_syntax_class tc) {
  switch (tc) {
    case TRICH_SYNTAX_CLASS_PLAIN: return 0;
    case TRICH_SYNTAX_CLASS_OPERATOR: return 1;
    case TRICH_SYNTAX_CLASS_VARIABLE: return 2;
    case TRICH_SYNTAX_CLASS_META: return 3;
    case TRICH_SYNTAX_CLASS_REGEXP: return 4;
    case TRICH_SYNTAX_CLASS_PREPROCESSOR: return 5;
    case TRICH_SYNTAX_CLASS_CONSTANT: return 6;
    case TRICH_SYNTAX_CLASS_FUNCTION: return 7;
    case TRICH_SYNTAX_CLASS_TYPE: return 8;
    case TRICH_SYNTAX_CLASS_NUMBER: return 9;
    case TRICH_SYNTAX_CLASS_STRING: return 10;
    case TRICH_SYNTAX_CLASS_KEYWORD: return 12;
    case TRICH_SYNTAX_CLASS_COMMENT: return 13;
    case TRICH_SYNTAX_CLASS_ERROR: return 14;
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

static trich_syntax_class capture_to_class(const char *name, uint32_t *unknown) {
  trich_syntax_class tc = map_capture(name);

  if (tc == TRICH_SYNTAX_CLASS_COUNT) {
    tc = TRICH_SYNTAX_CLASS_PLAIN;
    (*unknown)++;
  }
  return tc;
}

typedef struct {
  regex_t re;
  int tried;
  int ok;
} RegexCache;

static int name_eq(const char *s, uint32_t len, const char *lit) {
  size_t n = strlen(lit);

  return len == n && memcmp(s, lit, n) == 0;
}

static int predicate_supported(const char *name, uint32_t len) {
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
      if (steps[ i ].type == TSQueryPredicateStepTypeString) {
        uint32_t nlen = 0;
        const char *pname = ts_query_string_value_for_id(query, steps[ i ].value_id, &nlen);

        total++;
        if (!pname || !predicate_supported(pname, nlen)) unsupported++;
      }
      i++;
      while (i < step_count && steps[ i ].type != TSQueryPredicateStepTypeDone) i++;
      if (i < step_count) i++;
    }
  }
  if (total_out) *total_out = total;
  return unsupported;
}

static char *translate_regex(const char *pat) {
  size_t n = strlen(pat);
  char *out = malloc(n * 8 + 32);
  size_t o = 0;
  size_t i;
  int in_class = 0;

  if (!out) return NULL;
  for (i = 0; i < n; i++) {
    char c = pat[ i ];

    if (c == '\\' && i + 1 < n) {
      char e = pat[ i + 1 ];
      const char *r = NULL;

      i++;
      if (e == 'd') r = in_class ? "0-9" : "[0-9]";
      else if (e == 'w') r = in_class ? "A-Za-z0-9_" : "[A-Za-z0-9_]";
      else if (e == 's') r = in_class ? "[:space:]" : "[[:space:]]";
      if (r) {
        size_t rlen = strlen(r);
        memcpy(out + o, r, rlen);
        o += rlen;
      } else {
        out[ o++ ] = '\\';
        out[ o++ ] = e;
      }
    } else {
      if (c == '[' && !in_class) in_class = 1;
      else if (c == ']' && in_class) in_class = 0;
      out[ o++ ] = c;
    }
  }
  out[ o ] = '\0';
  return out;
}

static int regex_cache_match(const TSQuery *query, RegexCache *cache, uint32_t string_id,
                             const char *text, uint32_t len) {
  char stackbuf[ 256 ];
  char *z = len < sizeof(stackbuf) ? stackbuf : malloc((size_t)len + 1);
  int rc;

  if (!z) return 0;
  memcpy(z, text, len);
  z[ len ] = '\0';
  if (cache && !cache[ string_id ].tried) {
    uint32_t plen = 0;
    const char *pat = ts_query_string_value_for_id(query, string_id, &plen);
    char *patz = malloc((size_t)plen + 1);
    int cr = -1;

    if (patz) {
      char *trans;

      memcpy(patz, pat ? pat : "", plen);
      patz[ plen ] = '\0';
      trans = translate_regex(patz);
      if (trans) cr = regcomp(&cache[ string_id ].re, trans, REG_EXTENDED | REG_NOSUB);
      free(trans);
      free(patz);
    }
    cache[ string_id ].tried = 1;
    cache[ string_id ].ok = (cr == 0);
  }
  if (cache && !cache[ string_id ].ok) {
    if (z != stackbuf) free(z);
    return 0;
  }
  rc = regexec(&cache[ string_id ].re, z, 0, NULL, 0);
  if (z != stackbuf) free(z);
  return rc == 0;
}

static int node_text(const unsigned char *data, size_t len, TSNode node,
                     const char **out, uint32_t *out_len) {
  uint32_t s = ts_node_start_byte(node);
  uint32_t e = ts_node_end_byte(node);

  if (s > len) s = (uint32_t)len;
  if (e > len) e = (uint32_t)len;
  if (e < s) e = s;
  *out = (const char *)(data + s);
  *out_len = e - s;
  return 1;
}

typedef struct {
  int is_capture;
  uint32_t value_id;
} PredArg;

static int capture_has_text(const TSQueryMatch *match, uint32_t cap_id,
                            const unsigned char *data, size_t len,
                            const char **out, uint32_t *out_len, int first) {
  uint32_t i;

  for (i = 0; i < match->capture_count; i++) {
    if (match->captures[ i ].index == cap_id) {
      node_text(data, len, match->captures[ i ].node, out, out_len);
      if (first) return 1;
    }
  }
  return 0;
}

static int capture_text_match_any(const TSQueryMatch *match, uint32_t cap_id,
                                  const unsigned char *data, size_t len,
                                  uint32_t string_id, const TSQuery *query,
                                  RegexCache *cache, int negated, int *found_out) {
  uint32_t i;
  int found = 0;
  int any = 0;

  for (i = 0; i < match->capture_count; i++) {
    if (match->captures[ i ].index == cap_id) {
      const char *txt;
      uint32_t tlen;

      found = 1;
      node_text(data, len, match->captures[ i ].node, &txt, &tlen);
      if (regex_cache_match(query, cache, string_id, txt, tlen)) {
        any = 1;
        if (!negated) break;
      }
    }
  }
  *found_out = found;
  if (negated) return !any;
  return any;
}

static int evaluate_pattern_predicates(const TSQuery *query,
                                       const TSQueryMatch *match,
                                       const unsigned char *data, size_t len,
                                       RegexCache *cache, uint32_t *eval_count) {
  uint32_t step_count = 0;
  const TSQueryPredicateStep *steps =
      ts_query_predicates_for_pattern(query, match->pattern_index, &step_count);
  uint32_t i = 0;

  if (step_count == 0) return 1;
  while (i < step_count) {
    uint32_t nlen = 0;
    const char *pname;
    PredArg args[ 32 ];
    uint32_t nargs = 0;
    int overflow = 0;
    int result = 1;
    int supported = 1;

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
        overflow = 1;
      }
      nargs++;
      i++;
    }
    if (i < step_count) i++;
    if (!pname || overflow) continue;

    if (name_eq(pname, nlen, "match?")) supported = 1;
    else if (name_eq(pname, nlen, "not-match?")) supported = 1;
    else if (name_eq(pname, nlen, "eq?")) supported = 1;
    else if (name_eq(pname, nlen, "not-eq?")) supported = 1;
    else if (name_eq(pname, nlen, "any-of?")) supported = 1;
    else if (name_eq(pname, nlen, "not-any-of?")) supported = 1;
    else supported = 0;
    if (!supported) continue;
    (*eval_count)++;

    if (name_eq(pname, nlen, "match?") || name_eq(pname, nlen, "not-match?")) {
      if (nargs < 2 || !args[ 0 ].is_capture || args[ 1 ].is_capture) continue;
      {
        int found = 0;
        int neg = name_eq(pname, nlen, "not-match?");
        int pass = capture_text_match_any(match, args[ 0 ].value_id, data, len,
                                          args[ 1 ].value_id, query, cache,
                                          neg, &found);
        result = pass;
      }
    } else if (name_eq(pname, nlen, "eq?") || name_eq(pname, nlen, "not-eq?")) {
      const char *atext = NULL;
      uint32_t alen = 0;
      int have_a = 0;

      if (nargs < 2 || !args[ 0 ].is_capture) continue;
      have_a = capture_has_text(match, args[ 0 ].value_id, data, len, &atext, &alen, 1);
      if (args[ 1 ].is_capture) {
        const char *btext = NULL;
        uint32_t blen = 0;
        int have_b = capture_has_text(match, args[ 1 ].value_id, data, len, &btext, &blen, 1);
        int eq = have_a && have_b && alen == blen && memcmp(atext, btext, alen) == 0;

        result = name_eq(pname, nlen, "not-eq?") ? (!eq && have_a && have_b) : eq;
      } else {
        uint32_t slen = 0;
        const char *sval = ts_query_string_value_for_id(query, args[ 1 ].value_id, &slen);
        int eq = have_a && alen == slen && memcmp(atext, sval, alen) == 0;

        result = name_eq(pname, nlen, "not-eq?") ? (!eq && have_a) : eq;
      }
    } else if (name_eq(pname, nlen, "any-of?") || name_eq(pname, nlen, "not-any-of?")) {
      const char *atext = NULL;
      uint32_t alen = 0;
      int have_a = 0;
      int any = 0;
      uint32_t j;
      int neg = name_eq(pname, nlen, "not-any-of?");

      if (nargs < 2 || !args[ 0 ].is_capture) continue;
      have_a = capture_has_text(match, args[ 0 ].value_id, data, len, &atext, &alen, 1);
      for (j = 1; j < nargs && j < 32; j++) {
        uint32_t slen = 0;
        const char *sval;

        if (args[ j ].is_capture) continue;
        sval = ts_query_string_value_for_id(query, args[ j ].value_id, &slen);
        if (have_a && alen == slen && memcmp(atext, sval, alen) == 0) {
          any = 1;
          break;
        }
      }
      result = neg ? (have_a && !any) : any;
    }
    if (!result) return 0;
  }
  return 1;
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

/* ---- Deadlines, buffers and parsing ------------------------------------ */

typedef struct {
  double start_ms;
  double budget_ms;
  atomic_int *cancel_internal;
  atomic_int *cancel_external;
  int timed_out;
  int cancelled;
} Deadline;

static int cancel_requested(Deadline *d) {
  if (d->cancel_internal &&
      atomic_load_explicit(d->cancel_internal, memory_order_relaxed))
    return 1;
  if (d->cancel_external &&
      atomic_load_explicit(d->cancel_external, memory_order_relaxed))
    return 1;
  return 0;
}

static int deadline_poll(Deadline *d) {
  if (cancel_requested(d)) {
    d->cancelled = 1;
    return 1;
  }
  if (d->budget_ms > 0.0 && now_ms() - d->start_ms > d->budget_ms) {
    d->timed_out = 1;
    return 1;
  }
  return 0;
}

static void deadline_init(Deadline *d, double budget, atomic_int *internal,
                          atomic_int *external) {
  d->start_ms = now_ms();
  d->budget_ms = budget;
  d->cancel_internal = internal;
  d->cancel_external = external;
  d->timed_out = 0;
  d->cancelled = 0;
}

typedef struct {
  const unsigned char *data;
  size_t len;
} BufferView;

static const char *input_read(void *payload, uint32_t byte_index, TSPoint position,
                              uint32_t *bytes_read) {
  const BufferView *b = payload;

  (void)position;
  if (byte_index >= b->len) {
    *bytes_read = 0;
    return NULL;
  }
  *bytes_read = (uint32_t)(b->len - byte_index);
  return (const char *)(b->data + byte_index);
}

static bool parse_progress(TSParseState *state) {
  return deadline_poll((Deadline *)state->payload) != 0;
}

static bool query_progress(TSQueryCursorState *state) {
  return deadline_poll((Deadline *)state->payload) != 0;
}

static TSTree *parse_data(TSParser *parser, const TSTree *old_tree,
                          const unsigned char *data, size_t len, Deadline *d) {
  BufferView view;
  TSInput input;
  TSParseOptions options;

  view.data = data;
  view.len = len;
  memset(&input, 0, sizeof(input));
  input.payload = &view;
  input.read = input_read;
  input.encoding = TSInputEncodingUTF8;
  memset(&options, 0, sizeof(options));
  options.payload = d;
  options.progress_callback =
      (d->budget_ms > 0.0 || d->cancel_internal || d->cancel_external) ? parse_progress : NULL;
  {
    TSTree *tree = ts_parser_parse_with_options(parser, old_tree, input, options);

    /* tree-sitter resumes an aborted/timed-out parse on the next call unless
     * reset; a cancelled parse must not corrupt the next document. */
    if (!tree) ts_parser_reset(parser);
    return tree;
  }
}

/* ---- Capture vector and normalization ---------------------------------- */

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
  int truncated;
} SpanVec;

typedef struct {
  uint32_t pos;
  int32_t delta;
} OverlapEvent;

static int capture_vec_push(CaptureVec *cv, Capture c, int *oom) {
  if (cv->len == cv->cap) {
    size_t ncap = cv->cap ? cv->cap * 2 : 1024;
    Capture *p = realloc(cv->data, ncap * sizeof(Capture));

    if (!p) {
      *oom = 1;
      return 0;
    }
    cv->data = p;
    cv->cap = ncap;
  }
  cv->data[ cv->len++ ] = c;
  return 1;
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
  if (r) return r;
  if (a->dots != b->dots) return a->dots > b->dots ? -1 : 1;
  {
    int ra = class_rank((trich_syntax_class)a->cls);
    int rb = class_rank((trich_syntax_class)b->cls);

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
  if (a->end != b->end) return a->end > b->end ? -1 : 1;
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
  int oom;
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
    size_t ncap = h->cap ? h->cap * 2 : 1024;
    size_t *p = realloc(h->data, ncap * sizeof(size_t));

    if (!p) {
      h->oom = 1;
      return;
    }
    h->data = p;
    h->cap = ncap;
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

static int seg_vec_push(SegVec *sv, uint32_t start, uint32_t end, uint8_t cls, int *oom) {
  if (end <= start) return 1;
  if (sv->len > 0) {
    Seg *last = &sv->data[ sv->len - 1 ];

    if (last->end == start && last->cls == cls) {
      last->end = end;
      return 1;
    }
  }
  if (sv->len == sv->cap) {
    size_t ncap = sv->cap ? sv->cap * 2 : 1024;
    Seg *p = realloc(sv->data, ncap * sizeof(Seg));

    if (!p) {
      *oom = 1;
      return 0;
    }
    sv->data = p;
    sv->cap = ncap;
  }
  sv->data[ sv->len ].start = start;
  sv->data[ sv->len ].end = end;
  sv->data[ sv->len ].cls = cls;
  sv->len++;
  return 1;
}

static int span_vec_push(SpanVec *sv, uint32_t line, uint32_t start, uint32_t end,
                         uint8_t cls, int *oom) {
  if (end <= start) return 1;
  if (sv->len >= sv->max) {
    sv->truncated = 1;
    return 0;
  }
  if (sv->len > 0) {
    Span *last = &sv->data[ sv->len - 1 ];

    if (last->line == line && last->end == start && last->cls == cls) {
      last->end = end;
      return 1;
    }
  }
  if (sv->len == sv->cap) {
    size_t ncap = sv->cap ? sv->cap * 2 : 1024;

    if (ncap > sv->max) ncap = sv->max;
    if (ncap <= sv->cap) ncap = sv->len + 1;
    {
      Span *p = realloc(sv->data, ncap * sizeof(Span));

      if (!p) {
        *oom = 1;
        return 0;
      }
      sv->data = p;
      sv->cap = ncap;
    }
  }
  sv->data[ sv->len ].line = line;
  sv->data[ sv->len ].start = start;
  sv->data[ sv->len ].end = end;
  sv->data[ sv->len ].cls = cls;
  sv->len++;
  return 1;
}

static void compute_overlap_metrics(Capture *caps, size_t n, trich_syntax_stats *st) {
  uint32_t overlapping = 0;
  uint32_t nested = 0;
  uint32_t equal = 0;
  uint32_t max_end = 0;
  uint32_t max_end_start = 0;
  int have_prev = 0;
  size_t i;
  uint64_t overlap_bytes = 0;
  uint32_t overlap_segments = 0;

  for (i = 0; i < n; i++) {
    int overlaps_earlier = have_prev && max_end > caps[ i ].start;
    int overlaps_later = i + 1 < n && caps[ i + 1 ].start < caps[ i ].end;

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
      have_prev = 1;
    } else if (caps[ i ].end == max_end && caps[ i ].start < max_end_start) {
      max_end_start = caps[ i ].start;
    }
  }

  st->overlapping_captures = overlapping;
  st->nested_captures = nested;
  st->equal_span_captures = equal;

  if (n >= 2) {
    OverlapEvent *ev = malloc(n * 2 * sizeof(OverlapEvent));

    if (ev) {
      uint32_t active = 0;
      uint32_t prev_pos = 0;
      int have_pos = 0;
      int in_overlap = 0;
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
            in_overlap = 1;
          }
        } else if (active < 2) {
          in_overlap = 0;
        }
        while (e < n * 2 && ev[ e ].pos == pos) {
          active = (uint32_t)((int64_t)active + ev[ e ].delta);
          e++;
        }
        prev_pos = pos;
        have_pos = 1;
      }
      free(ev);
    }
  }
  st->overlap_bytes = overlap_bytes;
  st->overlap_segments = overlap_segments;
}

static void spans_from_segments(const unsigned char *data, size_t len,
                                const SegVec *segs, uint32_t win_start,
                                uint32_t win_end, uint32_t max_spans,
                                uint32_t max_spans_per_line, SpanVec *out,
                                uint32_t *lines_degraded_out, Deadline *deadline,
                                int *deadline_hit_out, int *oom) {
  size_t ls = 0;
  uint32_t line_no = 1;
  size_t seg_i = 0;
  uint32_t lines_degraded = 0;
  int deadline_hit = 0;

  out->data = NULL;
  out->len = 0;
  out->cap = 0;
  out->max = max_spans;
  out->truncated = 0;

  if (win_start >= win_end) {
    *lines_degraded_out = 0;
    *deadline_hit_out = 0;
    return;
  }
  while (ls < len) {
    const unsigned char *nlp;
    size_t le;
    size_t from;
    size_t to;

    if ((line_no & 1023u) == 0 && deadline_poll(deadline)) {
      deadline_hit = 1;
      break;
    }
    nlp = memchr(data + ls, '\n', len - ls);
    le = nlp ? (size_t)(nlp - data) : len;
    if (ls >= win_end) break;
    if (le > win_start && ls < win_end && le > ls) {
      from = ls > win_start ? ls : win_start;
      to = le < win_end ? le : win_end;
      if (from < to) {
        size_t cur = from;
        size_t line_begin = out->len;
        int line_cap = 0;

        while (cur < to) {
          Seg s;

          while (seg_i < segs->len && segs->data[ seg_i ].end <= cur) seg_i++;
          if (seg_i >= segs->len) {
            if (!span_vec_push(out, line_no, (uint32_t)cur, (uint32_t)to,
                               TRICH_SYNTAX_CLASS_PLAIN, oom)) {
              line_cap = 1;
              break;
            }
            cur = to;
            break;
          }
          s = segs->data[ seg_i ];
          if (s.start > cur) {
            size_t gap_end = s.start < to ? s.start : to;

            if (!span_vec_push(out, line_no, (uint32_t)cur, (uint32_t)gap_end,
                               TRICH_SYNTAX_CLASS_PLAIN, oom)) {
              line_cap = 1;
              break;
            }
            cur = gap_end;
            continue;
          }
          {
            size_t end = s.end < to ? s.end : to;

            if (!span_vec_push(out, line_no, (uint32_t)cur, (uint32_t)end, s.cls, oom)) {
              line_cap = 1;
              break;
            }
            cur = end;
          }
          if (out->len - line_begin > max_spans_per_line) {
            line_cap = 1;
            break;
          }
        }
        if (*oom) break;
        if (line_cap && !out->truncated) {
          out->len = line_begin;
          lines_degraded++;
          if (!span_vec_push(out, line_no, (uint32_t)from, (uint32_t)to,
                             TRICH_SYNTAX_CLASS_PLAIN, oom))
            break;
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

static void spans_plain_fallback(const unsigned char *data, size_t len,
                                 uint32_t win_start, uint32_t win_end,
                                 uint32_t max_spans, SpanVec *out, int *oom) {
  size_t ls = 0;
  uint32_t line_no = 1;

  out->data = NULL;
  out->len = 0;
  out->cap = 0;
  out->max = max_spans;
  out->truncated = 0;
  if (win_start >= win_end) return;
  while (ls < len) {
    const unsigned char *nlp = memchr(data + ls, '\n', len - ls);
    size_t le = nlp ? (size_t)(nlp - data) : len;

    if (ls >= win_end) break;
    if (le > win_start && ls < win_end && le > ls) {
      size_t from = ls > win_start ? ls : win_start;
      size_t to = le < win_end ? le : win_end;

      if (from < to) {
        if (!span_vec_push(out, line_no, (uint32_t)from, (uint32_t)to,
                           TRICH_SYNTAX_CLASS_PLAIN, oom))
          break;
      }
    }
    if (!nlp) break;
    ls = le + 1;
    line_no++;
    if (ls >= win_end) break;
  }
}

static void finish_span_stats(const unsigned char *data, size_t len,
                              uint32_t win_start, uint32_t win_end,
                              const SpanVec *spans, trich_syntax_stats *st) {
  size_t i;
  uint32_t last_line = 0;
  int have_line = 0;

  memset(st->span_class_counts, 0, sizeof(st->span_class_counts));
  memset(st->span_class_bytes, 0, sizeof(st->span_class_bytes));
  st->token_spans = 0;
  st->lines_with_spans = 0;
  st->covered_bytes = 0;
  st->non_plain_bytes = 0;
  st->plain_bytes = 0;
  st->spans_truncated = spans->truncated ? 1 : 0;
  for (i = 0; i < spans->len; i++) {
    const Span *s = &spans->data[ i ];
    uint32_t slen = s->end - s->start;

    st->span_class_counts[ s->cls ]++;
    st->span_class_bytes[ s->cls ] += slen;
    st->covered_bytes += slen;
    if (s->cls == TRICH_SYNTAX_CLASS_PLAIN) {
      st->plain_bytes += slen;
    } else {
      st->token_spans++;
      st->non_plain_bytes += slen;
    }
    if (!have_line || s->line != last_line) {
      st->lines_with_spans++;
      last_line = s->line;
      have_line = 1;
    }
  }
  st->line_bytes = 0;
  for (i = win_start; i < (size_t)win_end && i < len; i++)
    if (data[ i ] != '\n') st->line_bytes++;
  st->span_coverage_pct =
      st->line_bytes == 0 ? 100.0 : (double)st->covered_bytes * 100.0 / (double)st->line_bytes;
  st->token_coverage_pct =
      st->line_bytes == 0 ? 0.0 : (double)st->non_plain_bytes * 100.0 / (double)st->line_bytes;
}

/* Returns 1 ok, 0 deadline/cancel, -1 oom. */
static int normalize_captures(const unsigned char *data, size_t len, CaptureVec *caps,
                              uint32_t win_start, uint32_t win_end, uint32_t max_spans,
                              uint32_t max_spans_per_line, trich_syntax_stats *st,
                              SpanVec *spans_out, Deadline *deadline) {
  size_t n = caps->len;
  size_t i;
  size_t k = 0;
  SegVec segs;
  CapHeap heap;
  uint32_t pos;
  size_t ci = 0;
  int deadline_hit = 0;
  int oom = 0;
  uint32_t sweep_iters = 0;
  uint32_t lines_degraded = 0;

  memset(&segs, 0, sizeof(segs));
  memset(&heap, 0, sizeof(heap));
  spans_out->data = NULL;
  spans_out->len = 0;
  spans_out->cap = 0;
  spans_out->max = max_spans;
  spans_out->truncated = 0;

  for (i = 0; i < n; i++) {
    Capture c = caps->data[ i ];

    if ((i & 4095u) == 0 && deadline_poll(deadline)) {
      deadline_hit = 1;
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
  if (deadline_hit) {
    free(segs.data);
    free(heap.data);
    return 0;
  }

  if (n > 0) {
    qsort(caps->data, n, sizeof(Capture), capture_sort_cmp);
    if (deadline_poll(deadline)) {
      free(segs.data);
      return 0;
    }
    compute_overlap_metrics(caps->data, n, st);
    if (deadline_poll(deadline)) {
      free(segs.data);
      return 0;
    }
  } else {
    st->overlapping_captures = 0;
    st->nested_captures = 0;
    st->equal_span_captures = 0;
    st->overlap_bytes = 0;
    st->overlap_segments = 0;
  }

  heap.caps = caps->data;
  pos = win_start;
  while (pos < win_end) {
    uint32_t next_pos;

    if ((sweep_iters++ & 4095u) == 0 && deadline_poll(deadline)) {
      deadline_hit = 1;
      break;
    }
    while (ci < n && caps->data[ ci ].start <= pos) {
      if (caps->data[ ci ].end > pos) heap_push(&heap, ci);
      ci++;
    }
    if (heap.oom) {
      oom = 1;
      break;
    }
    while (heap.len > 0 && caps->data[ heap.data[ 0 ] ].end <= pos) heap_pop(&heap);
    if (heap.len > 0) {
      Capture *win = &caps->data[ heap.data[ 0 ] ];

      next_pos = win->end;
      if (ci < n && caps->data[ ci ].start < next_pos) next_pos = caps->data[ ci ].start;
      if (next_pos > win_end) next_pos = win_end;
      if (!seg_vec_push(&segs, pos, next_pos, win->cls, &oom)) break;
    } else {
      next_pos = ci < n ? caps->data[ ci ].start : win_end;
      if (next_pos > win_end) next_pos = win_end;
      if (next_pos <= pos) break;
      if (!seg_vec_push(&segs, pos, next_pos, TRICH_SYNTAX_CLASS_PLAIN, &oom)) break;
    }
    if (next_pos <= pos) break;
    pos = next_pos;
  }
  if (oom) {
    free(segs.data);
    free(heap.data);
    free(spans_out->data);
    memset(spans_out, 0, sizeof(*spans_out));
    return -1;
  }
  if (deadline_hit) {
    free(segs.data);
    free(heap.data);
    return 0;
  }
  if (win_start < win_end && segs.len == 0) {
    if (!seg_vec_push(&segs, win_start, win_end, TRICH_SYNTAX_CLASS_PLAIN, &oom)) {
      free(segs.data);
      free(heap.data);
      return -1;
    }
  }

  spans_from_segments(data, len, &segs, win_start, win_end, max_spans,
                      max_spans_per_line, spans_out, &lines_degraded, deadline,
                      &deadline_hit, &oom);
  st->lines_degraded = lines_degraded;
  free(segs.data);
  free(heap.data);
  if (oom) return -1;
  return deadline_hit ? 0 : 1;
}

/* ---- Engine instance and lazy per-language cache ----------------------- */

typedef struct {
  int parser_attempted;
  int parser_ok;
  int query_attempted;
  int query_ok;
  TSParser *parser;
  TSQuery *query;
  uint32_t predicates_total;
  uint32_t predicates_unsupported;
  RegexCache *regex_cache;
  size_t regex_cache_len;
  char query_error[ TRICH_SYNTAX_ERROR_MAX ];
} LangCache;

struct trich_syntax_engine {
  trich_syntax_config config;
  trich_syntax_lang lang;
  int has_text;
  unsigned char *text;
  size_t len;
  uint64_t revision;
  uint32_t window_count;
  TSTree *tree;
  int parse_ok;
  int root_has_error;
  trich_syntax_status parse_status;
  trich_syntax_reason parse_reason;
  char parse_error[ TRICH_SYNTAX_ERROR_MAX ];
  int force_plain;
  trich_syntax_reason force_reason;
  double last_parse_ms;
  LangCache langs[ TRICH_SYNTAX_LANG_COUNT ];
  atomic_int cancel;
  atomic_int *external_cancel;
  trich_syntax_status last_status;
  trich_syntax_state last_state;
  trich_syntax_reason last_reason;
  char last_error[ TRICH_SYNTAX_ERROR_MAX ];
};

static void engine_clear_error(trich_syntax_engine *e) {
  e->last_status = TRICH_SYNTAX_STATUS_OK;
  e->last_state = TRICH_SYNTAX_STATE_OK;
  e->last_reason = TRICH_SYNTAX_REASON_NONE;
  e->last_error[ 0 ] = '\0';
}

static trich_syntax_status engine_set_status(trich_syntax_engine *e, trich_syntax_status status,
                                            trich_syntax_state state, trich_syntax_reason reason,
                                            const char *msg) {
  e->last_status = status;
  e->last_state = state;
  e->last_reason = reason;
  copy_error(e->last_error, sizeof(e->last_error), msg ? msg : "");
  return status;
}

static void out_set_status(trich_syntax_spans *out, trich_syntax_status status,
                           trich_syntax_state state, trich_syntax_reason reason,
                           const char *msg) {
  out->status = status;
  out->state = state;
  out->reason = reason;
  copy_error(out->error, sizeof(out->error), msg ? msg : "");
}

static void engine_mirror_out(trich_syntax_engine *e, const trich_syntax_spans *out) {
  e->last_status = out->status;
  e->last_state = out->state;
  e->last_reason = out->reason;
  copy_error(e->last_error, sizeof(e->last_error), out->error);
}

static void lang_cache_free(LangCache *c) {
  size_t i;

  if (c->parser) ts_parser_delete(c->parser);
  if (c->query) ts_query_delete(c->query);
  if (c->regex_cache) {
    for (i = 0; i < c->regex_cache_len; i++)
      if (c->regex_cache[ i ].tried && c->regex_cache[ i ].ok)
        regfree(&c->regex_cache[ i ].re);
    free(c->regex_cache);
  }
  memset(c, 0, sizeof(*c));
}

static void ensure_lang(trich_syntax_engine *e, trich_syntax_lang lang) {
  LangCache *c;
  const LangDef *def;
  const TSLanguage *ts_lang;

  if (lang == TRICH_SYNTAX_LANG_PLAIN) return;
  if ((unsigned)lang >= TRICH_SYNTAX_LANG_COUNT) return;
  c = &e->langs[ lang ];
  if (c->parser_attempted && c->query_attempted) return;
  def = find_lang_def(lang);
  if (!def) {
    c->parser_attempted = 1;
    c->query_attempted = 1;
    c->parser_ok = 0;
    c->query_ok = 0;
    copy_error(c->query_error, sizeof(c->query_error), "language not compiled into engine");
    return;
  }
  ts_lang = def->language();
  if (!c->parser_attempted) {
    c->parser_attempted = 1;
    c->parser = ts_parser_new();
    if (!c->parser) {
      c->parser_ok = 0;
      copy_error(c->query_error, sizeof(c->query_error), "ts_parser_new failed");
    } else if (!ts_parser_set_language(c->parser, ts_lang)) {
      ts_parser_delete(c->parser);
      c->parser = NULL;
      c->parser_ok = 0;
      copy_error(c->query_error, sizeof(c->query_error), "ts_parser_set_language rejected grammar");
    } else {
      c->parser_ok = 1;
    }
  }
  if (!c->query_attempted) {
    unsigned long qlen = 0;
    const char *qsrc = lang_query_src(lang, &qlen);
    uint32_t off = 0;
    TSQueryError qerr = TSQueryErrorNone;

    c->query_attempted = 1;
    if (!qsrc || !ts_lang) {
      c->query_ok = 0;
      copy_error(c->query_error, sizeof(c->query_error), "no embedded query for language");
    } else {
      c->query = ts_query_new(ts_lang, qsrc, (uint32_t)qlen, &off, &qerr);
      if (!c->query) {
        char msg[ TRICH_SYNTAX_ERROR_MAX ];
        const char *base = query_error_name(qerr);

        snprintf(msg, sizeof(msg), "%s at offset %u", base, off);
        c->query_ok = 0;
        copy_error(c->query_error, sizeof(c->query_error), msg);
      } else {
        uint32_t scount = ts_query_string_count(c->query);
        size_t rcount = scount ? scount : 1;

        c->query_ok = 1;
        c->predicates_unsupported = scan_query_predicates(c->query, &c->predicates_total);
        c->regex_cache = calloc(rcount, sizeof(RegexCache));
        if (!c->regex_cache) {
          ts_query_delete(c->query);
          c->query = NULL;
          c->query_ok = 0;
          copy_error(c->query_error, sizeof(c->query_error), "out of memory for regex cache");
        } else {
          c->regex_cache_len = rcount;
        }
      }
    }
  }
}

static trich_syntax_reason check_input_caps(const trich_syntax_engine *e,
                                           const unsigned char *data, size_t len) {
  const trich_syntax_config *cfg = &e->config;
  size_t i;
  size_t line_start = 0;

  if (cfg->max_source_bytes > 0 && len > cfg->max_source_bytes)
    return TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES;
  if (cfg->max_line_bytes > 0) {
    for (i = 0; i <= len; i++) {
      if (i == len || data[ i ] == '\n') {
        if (i - line_start > cfg->max_line_bytes)
          return TRICH_SYNTAX_REASON_MAX_LINE_BYTES;
        line_start = i + 1;
      }
    }
  }
  return TRICH_SYNTAX_REASON_NONE;
}

static void reason_message(const trich_syntax_engine *e, trich_syntax_reason reason,
                           char *buf, size_t size) {
  switch (reason) {
    case TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES:
      snprintf(buf, size, "max source bytes exceeded (max_source_bytes=%u)",
               e->config.max_source_bytes);
      break;
    case TRICH_SYNTAX_REASON_MAX_LINE_BYTES:
      snprintf(buf, size, "max line bytes exceeded (max_line_bytes=%u)",
               e->config.max_line_bytes);
      break;
    case TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE:
      snprintf(buf, size, "unsupported language: %s",
               trich_syntax_language_name(e->lang));
      break;
    case TRICH_SYNTAX_REASON_PARSE_TIMEOUT:
      snprintf(buf, size, "parse timed out (timeout_ms=%.3f)", e->config.timeout_ms);
      break;
    case TRICH_SYNTAX_REASON_QUERY_TIMEOUT:
      snprintf(buf, size, "query timed out (timeout_ms=%.3f)", e->config.timeout_ms);
      break;
    case TRICH_SYNTAX_REASON_NORMALIZE_TIMEOUT:
      snprintf(buf, size, "normalization timed out (timeout_ms=%.3f)", e->config.timeout_ms);
      break;
    case TRICH_SYNTAX_REASON_CAPTURE_CAP:
      snprintf(buf, size, "capture cap reached (max_captures=%u)", e->config.max_captures);
      break;
    case TRICH_SYNTAX_REASON_SPAN_CAP:
      snprintf(buf, size, "span cap reached (max_spans=%u)", e->config.max_spans);
      break;
    case TRICH_SYNTAX_REASON_LINE_SPAN_CAP:
      snprintf(buf, size, "line span cap reached (max_spans_per_line=%u)",
               e->config.max_spans_per_line);
      break;
    case TRICH_SYNTAX_REASON_MAX_WINDOWS:
      snprintf(buf, size, "max windows reached (max_windows=%u)", e->config.max_windows);
      break;
    case TRICH_SYNTAX_REASON_CANCELLED:
      snprintf(buf, size, "cancelled");
      break;
    case TRICH_SYNTAX_REASON_PARSE_FAILED:
      snprintf(buf, size, "parse failed");
      break;
    case TRICH_SYNTAX_REASON_QUERY_ERROR:
      snprintf(buf, size, "query error");
      break;
    case TRICH_SYNTAX_REASON_NO_QUERY:
      snprintf(buf, size, "no query");
      break;
    case TRICH_SYNTAX_REASON_REVISION_MISMATCH:
      snprintf(buf, size, "revision mismatch");
      break;
    case TRICH_SYNTAX_REASON_NONE:
    default:
      buf[ 0 ] = '\0';
      break;
  }
}

/* ---- Public engine lifecycle/config ------------------------------------ */

trich_syntax_engine *trich_syntax_engine_new(const trich_syntax_config *config) {
  trich_syntax_engine *e = calloc(1, sizeof(*e));

  if (!e) return NULL;
  if (config) e->config = *config;
  else trich_syntax_config_init(&e->config);
  e->lang = TRICH_SYNTAX_LANG_PLAIN;
  atomic_init(&e->cancel, 0);
  engine_clear_error(e);
  return e;
}

void trich_syntax_engine_free(trich_syntax_engine *e) {
  int i;

  if (!e) return;
  if (e->tree) ts_tree_delete(e->tree);
  free(e->text);
  for (i = 0; i < TRICH_SYNTAX_LANG_COUNT; i++) lang_cache_free(&e->langs[ i ]);
  free(e);
}

int trich_syntax_engine_set_config(trich_syntax_engine *e, const trich_syntax_config *config) {
  if (!e || !config) return -1;
  e->config = *config;
  e->window_count = 0;
  return 0;
}

const trich_syntax_config *trich_syntax_engine_get_config(const trich_syntax_engine *e) {
  if (!e) return NULL;
  return &e->config;
}

void trich_syntax_engine_cancel(trich_syntax_engine *e) {
  if (!e) return;
  atomic_store_explicit(&e->cancel, 1, memory_order_relaxed);
}

void trich_syntax_engine_set_external_cancel(trich_syntax_engine *e,
                                            atomic_int *flag) {
  if (!e) return;
  e->external_cancel = flag;
}

uint64_t trich_syntax_engine_revision(const trich_syntax_engine *e) {
  return e ? e->revision : 0;
}

size_t trich_syntax_engine_length(const trich_syntax_engine *e) {
  return e ? e->len : 0;
}

trich_syntax_lang trich_syntax_engine_language(const trich_syntax_engine *e) {
  return e ? e->lang : TRICH_SYNTAX_LANG_PLAIN;
}

int trich_syntax_engine_root_has_error(const trich_syntax_engine *e) {
  return e ? e->root_has_error : 0;
}

uint32_t trich_syntax_engine_window_count(const trich_syntax_engine *e) {
  return e ? e->window_count : 0;
}

trich_syntax_status trich_syntax_engine_last_status(const trich_syntax_engine *e) {
  return e ? e->last_status : TRICH_SYNTAX_STATUS_INVALID_ARG;
}

trich_syntax_state trich_syntax_engine_last_state(const trich_syntax_engine *e) {
  return e ? e->last_state : TRICH_SYNTAX_STATE_ERROR;
}

trich_syntax_reason trich_syntax_engine_last_reason(const trich_syntax_engine *e) {
  return e ? e->last_reason : TRICH_SYNTAX_REASON_NONE;
}

const char *trich_syntax_engine_last_error(const trich_syntax_engine *e) {
  return e ? e->last_error : "";
}

static void engine_reset_parse_state(trich_syntax_engine *e) {
  if (e->tree) {
    ts_tree_delete(e->tree);
    e->tree = NULL;
  }
  e->parse_ok = 0;
  e->root_has_error = 0;
  e->parse_status = TRICH_SYNTAX_STATUS_OK;
  e->parse_reason = TRICH_SYNTAX_REASON_NONE;
  e->parse_error[ 0 ] = '\0';
}

static trich_syntax_status engine_parse_current(trich_syntax_engine *e, const TSTree *old_tree,
                                               int have_old_tree, TSTree **tree_out,
                                               trich_syntax_changes *out_changes) {
  Deadline deadline;
  double t0 = now_ms();
  TSTree *tree;
  LangCache *cache;

  *tree_out = NULL;
  ensure_lang(e, e->lang);
  cache = &e->langs[ e->lang ];
  if (!cache->parser_ok || !cache->parser) {
    double dt = now_ms() - t0;

    e->last_parse_ms = dt;
    e->parse_ok = 0;
    e->parse_status = TRICH_SYNTAX_STATUS_INTERNAL;
    e->parse_reason = TRICH_SYNTAX_REASON_PARSE_FAILED;
    copy_error(e->parse_error, sizeof(e->parse_error),
               cache->query_error[ 0 ] ? cache->query_error : "parser init failed");
    return e->parse_status;
  }
  deadline_init(&deadline, e->config.timeout_ms, &e->cancel, e->external_cancel);
  if (deadline_poll(&deadline)) {
    e->last_parse_ms = now_ms() - t0;
    e->parse_ok = 0;
    if (deadline.cancelled) {
      e->parse_status = TRICH_SYNTAX_STATUS_CANCELLED;
      e->parse_reason = TRICH_SYNTAX_REASON_CANCELLED;
      copy_error(e->parse_error, sizeof(e->parse_error), "cancelled");
    } else {
      e->parse_status = TRICH_SYNTAX_STATUS_TIMEOUT;
      e->parse_reason = TRICH_SYNTAX_REASON_PARSE_TIMEOUT;
      copy_error(e->parse_error, sizeof(e->parse_error), "parse timed out");
    }
    return e->parse_status;
  }
  tree = parse_data(cache->parser, old_tree, e->text, e->len, &deadline);
  e->last_parse_ms = now_ms() - t0;
  if (!tree) {
    e->parse_ok = 0;
    if (deadline.cancelled) {
      e->parse_status = TRICH_SYNTAX_STATUS_CANCELLED;
      e->parse_reason = TRICH_SYNTAX_REASON_CANCELLED;
      copy_error(e->parse_error, sizeof(e->parse_error), "cancelled");
    } else if (deadline.timed_out) {
      e->parse_status = TRICH_SYNTAX_STATUS_TIMEOUT;
      e->parse_reason = TRICH_SYNTAX_REASON_PARSE_TIMEOUT;
      copy_error(e->parse_error, sizeof(e->parse_error), "parse timed out");
    } else {
      e->parse_status = TRICH_SYNTAX_STATUS_DEGRADED;
      e->parse_reason = TRICH_SYNTAX_REASON_PARSE_FAILED;
      copy_error(e->parse_error, sizeof(e->parse_error), "parse returned no tree");
    }
    return e->parse_status;
  }
  e->parse_ok = 1;
  e->parse_status = TRICH_SYNTAX_STATUS_OK;
  e->parse_reason = TRICH_SYNTAX_REASON_NONE;
  e->parse_error[ 0 ] = '\0';
  *tree_out = tree;
  if (out_changes) {
    if (have_old_tree && old_tree) {
      uint32_t n_ranges = 0;
      TSRange *ranges = ts_tree_get_changed_ranges(old_tree, tree, &n_ranges);
      uint32_t j;

      if (n_ranges > 0) {
        out_changes->ranges = malloc((size_t)n_ranges * sizeof(trich_syntax_range));
        if (!out_changes->ranges) {
          free(ranges);
          return TRICH_SYNTAX_STATUS_NO_MEMORY;
        }
        for (j = 0; j < n_ranges; j++) {
          out_changes->ranges[ j ].start_byte = ranges[ j ].start_byte;
          out_changes->ranges[ j ].end_byte = ranges[ j ].end_byte;
          out_changes->ranges[ j ].start_row = ranges[ j ].start_point.row;
          out_changes->ranges[ j ].start_col = ranges[ j ].start_point.column;
          out_changes->ranges[ j ].end_row = ranges[ j ].end_point.row;
          out_changes->ranges[ j ].end_col = ranges[ j ].end_point.column;
        }
        out_changes->count = n_ranges;
      }
      free(ranges);
    } else if (e->len > 0) {
      out_changes->ranges = malloc(sizeof(trich_syntax_range));
      if (!out_changes->ranges) return TRICH_SYNTAX_STATUS_NO_MEMORY;
      out_changes->ranges[ 0 ].start_byte = 0;
      out_changes->ranges[ 0 ].end_byte = (uint32_t)e->len;
      out_changes->ranges[ 0 ].start_row = 0;
      out_changes->ranges[ 0 ].start_col = 0;
      trich_syntax_point_for_offset(e->text, e->len, (uint32_t)e->len,
                                   &out_changes->ranges[ 0 ].end_row,
                                   &out_changes->ranges[ 0 ].end_col);
      out_changes->count = 1;
    }
  }
  return TRICH_SYNTAX_STATUS_OK;
}

trich_syntax_status trich_syntax_set_text(trich_syntax_engine *e,
                                        const void *data, size_t len,
                                        trich_syntax_lang lang) {
  unsigned char *copy = NULL;
  trich_syntax_reason cap_reason;
  char msg[ TRICH_SYNTAX_ERROR_MAX ];
  TSTree *tree = NULL;
  trich_syntax_status status;

  if (!e) return TRICH_SYNTAX_STATUS_INVALID_ARG;
  atomic_store_explicit(&e->cancel, 0, memory_order_relaxed);
  engine_clear_error(e);
  if ((!data && len > 0) || len > 0xFFFFFFFFu) {
    return engine_set_status(e, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                             TRICH_SYNTAX_REASON_NONE, "invalid source buffer");
  }
  if ((unsigned)lang >= TRICH_SYNTAX_LANG_COUNT && lang != TRICH_SYNTAX_LANG_PLAIN) {
    lang = TRICH_SYNTAX_LANG_PLAIN;
  }
  if (len > 0) {
    copy = malloc(len);
    if (!copy) {
      return engine_set_status(e, TRICH_SYNTAX_STATUS_NO_MEMORY, TRICH_SYNTAX_STATE_ERROR,
                               TRICH_SYNTAX_REASON_NONE, "out of memory copying source");
    }
    memcpy(copy, data, len);
  }
  engine_reset_parse_state(e);
  free(e->text);
  e->text = copy;
  e->len = len;
  e->lang = lang;
  e->has_text = 1;
  e->revision++;
  e->window_count = 0;
  e->force_plain = 0;
  e->force_reason = TRICH_SYNTAX_REASON_NONE;
  e->last_parse_ms = 0.0;

  cap_reason = check_input_caps(e, e->text, e->len);
  if (cap_reason != TRICH_SYNTAX_REASON_NONE) {
    e->force_plain = 1;
    e->force_reason = cap_reason;
    reason_message(e, cap_reason, msg, sizeof(msg));
    return engine_set_status(e, TRICH_SYNTAX_STATUS_DEGRADED, TRICH_SYNTAX_STATE_DEGRADED,
                             cap_reason, msg);
  }
  if (lang == TRICH_SYNTAX_LANG_PLAIN) {
    reason_message(e, TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, msg, sizeof(msg));
    return engine_set_status(e, TRICH_SYNTAX_STATUS_DEGRADED, TRICH_SYNTAX_STATE_DEGRADED,
                             TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, msg);
  }
  status = engine_parse_current(e, NULL, 0, &tree, NULL);
  e->tree = tree;
  if (tree) e->root_has_error = ts_node_has_error(ts_tree_root_node(tree));
  if (status != TRICH_SYNTAX_STATUS_OK) {
    return engine_set_status(e, status, TRICH_SYNTAX_STATE_DEGRADED, e->parse_reason,
                             e->parse_error);
  }
  ensure_lang(e, lang);
  return engine_set_status(e, TRICH_SYNTAX_STATUS_OK, TRICH_SYNTAX_STATE_OK,
                           TRICH_SYNTAX_REASON_NONE, "");
}

trich_syntax_status trich_syntax_apply_edit(trich_syntax_engine *e,
                                          const trich_syntax_edit *edit,
                                          trich_syntax_changes *out_changes) {
  size_t old_len;
  size_t rem_len;
  size_t new_len;
  unsigned char *next;
  unsigned char *replacement;
  TSTree *old_tree;
  TSTree *new_tree = NULL;
  TSInputEdit te;
  trich_syntax_reason cap_reason;
  char msg[ TRICH_SYNTAX_ERROR_MAX ];
  trich_syntax_status status;
  int had_old_tree;

  if (!e) return TRICH_SYNTAX_STATUS_INVALID_ARG;
  atomic_store_explicit(&e->cancel, 0, memory_order_relaxed);
  if (!e->has_text) {
    engine_clear_error(e);
    return engine_set_status(e, TRICH_SYNTAX_STATUS_NO_TEXT, TRICH_SYNTAX_STATE_ERROR,
                             TRICH_SYNTAX_REASON_NONE, "no text set");
  }
  if (!edit || edit->start_byte > edit->old_end_byte || edit->old_end_byte > e->len) {
    engine_clear_error(e);
    return engine_set_status(e, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                             TRICH_SYNTAX_REASON_NONE, "invalid edit range");
  }
  if (edit->replacement_len > 0 && !edit->replacement) {
    engine_clear_error(e);
    return engine_set_status(e, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                             TRICH_SYNTAX_REASON_NONE, "edit replacement is null");
  }
  if (edit->replacement_len > 0xFFFFFFFFu ||
      (uint64_t)edit->start_byte + (uint64_t)edit->replacement_len > 0xFFFFFFFFu ||
      edit->new_end_byte != (uint32_t)(edit->start_byte + (uint32_t)edit->replacement_len)) {
    engine_clear_error(e);
    return engine_set_status(e, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                             TRICH_SYNTAX_REASON_NONE, "invalid edit new_end_byte");
  }
  old_len = e->len;
  rem_len = edit->replacement_len;
  {
    size_t removed = (size_t)(edit->old_end_byte - edit->start_byte);
    size_t prefix = edit->start_byte;
    size_t suffix = old_len - edit->old_end_byte;

    if (rem_len > SIZE_MAX - prefix - suffix) {
      engine_clear_error(e);
      return engine_set_status(e, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                               TRICH_SYNTAX_REASON_NONE, "new source is too large");
    }
    new_len = prefix + rem_len + suffix;
    if (new_len > 0xFFFFFFFFu) {
      engine_clear_error(e);
      return engine_set_status(e, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                               TRICH_SYNTAX_REASON_NONE, "source exceeds 32-bit byte offsets");
    }
    next = new_len ? malloc(new_len) : NULL;
    if (new_len && !next) {
      engine_clear_error(e);
      return engine_set_status(e, TRICH_SYNTAX_STATUS_NO_MEMORY, TRICH_SYNTAX_STATE_ERROR,
                               TRICH_SYNTAX_REASON_NONE, "out of memory applying edit");
    }
    replacement = (unsigned char *)edit->replacement;
    if (prefix > 0) memcpy(next, e->text, prefix);
    if (rem_len > 0) memcpy(next + prefix, replacement, rem_len);
    if (suffix > 0) memcpy(next + prefix + rem_len, e->text + edit->old_end_byte, suffix);
  }
  if (out_changes) {
    trich_syntax_changes_free(out_changes);
    out_changes->revision = e->revision + 1;
  }
  old_tree = e->tree;
  e->tree = NULL;
  free(e->text);
  e->text = next;
  e->len = new_len;
  e->revision++;
  e->window_count = 0;
  engine_clear_error(e);
  e->parse_ok = 0;
  e->root_has_error = 0;
  e->parse_status = TRICH_SYNTAX_STATUS_OK;
  e->parse_reason = TRICH_SYNTAX_REASON_NONE;
  e->parse_error[ 0 ] = '\0';
  e->last_parse_ms = 0.0;

  cap_reason = check_input_caps(e, e->text, e->len);
  if (cap_reason != TRICH_SYNTAX_REASON_NONE) {
    if (old_tree) ts_tree_delete(old_tree);
    e->force_plain = 1;
    e->force_reason = cap_reason;
    reason_message(e, cap_reason, msg, sizeof(msg));
    return engine_set_status(e, TRICH_SYNTAX_STATUS_DEGRADED, TRICH_SYNTAX_STATE_DEGRADED,
                             cap_reason, msg);
  }
  e->force_plain = 0;
  e->force_reason = TRICH_SYNTAX_REASON_NONE;
  if (e->lang == TRICH_SYNTAX_LANG_PLAIN) {
    if (old_tree) ts_tree_delete(old_tree);
    reason_message(e, TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, msg, sizeof(msg));
    return engine_set_status(e, TRICH_SYNTAX_STATUS_DEGRADED, TRICH_SYNTAX_STATE_DEGRADED,
                             TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, msg);
  }
  had_old_tree = old_tree != NULL;
  if (old_tree) {
    memset(&te, 0, sizeof(te));
    te.start_byte = edit->start_byte;
    te.old_end_byte = edit->old_end_byte;
    te.new_end_byte = edit->new_end_byte;
    te.start_point = (TSPoint){ edit->start_row, edit->start_col };
    te.old_end_point = (TSPoint){ edit->old_end_row, edit->old_end_col };
    te.new_end_point = (TSPoint){ edit->new_end_row, edit->new_end_col };
    ts_tree_edit(old_tree, &te);
  }
  status = engine_parse_current(e, old_tree, had_old_tree, &new_tree, out_changes);
  if (old_tree) ts_tree_delete(old_tree);
  if (status != TRICH_SYNTAX_STATUS_OK || !new_tree) {
    if (new_tree) ts_tree_delete(new_tree);
    if (status == TRICH_SYNTAX_STATUS_NO_MEMORY) {
      return engine_set_status(e, TRICH_SYNTAX_STATUS_NO_MEMORY, TRICH_SYNTAX_STATE_ERROR,
                               TRICH_SYNTAX_REASON_NONE, "out of memory recording changed ranges");
    }
    return engine_set_status(e, status, TRICH_SYNTAX_STATE_DEGRADED, e->parse_reason,
                             e->parse_error);
  }
  e->tree = new_tree;
  e->root_has_error = ts_node_has_error(ts_tree_root_node(new_tree));
  if (out_changes) out_changes->revision = e->revision;
  return engine_set_status(e, TRICH_SYNTAX_STATUS_OK, TRICH_SYNTAX_STATE_OK,
                           TRICH_SYNTAX_REASON_NONE, "");
}

/* ---- Query range ------------------------------------------------------- */

static trich_syntax_status query_plain_fallback(trich_syntax_engine *e, trich_syntax_spans *out,
                                               uint32_t win_start, uint32_t win_end,
                                               trich_syntax_status status,
                                               trich_syntax_state state,
                                               trich_syntax_reason reason,
                                               const char *msg,
                                               double query_ms, double normalize_ms,
                                               double t_start) {
  SpanVec sv;
  int oom = 0;

  memset(&sv, 0, sizeof(sv));
  spans_plain_fallback(e->text, e->len, win_start, win_end, e->config.max_spans, &sv, &oom);
  if (oom) {
    free(sv.data);
    out_set_status(out, TRICH_SYNTAX_STATUS_NO_MEMORY, TRICH_SYNTAX_STATE_ERROR,
                   TRICH_SYNTAX_REASON_NONE, "out of memory building plain fallback spans");
    out->elapsed_ms = now_ms() - t_start;
    engine_mirror_out(e, out);
    return TRICH_SYNTAX_STATUS_NO_MEMORY;
  }
  out->items = NULL;
  out->count = sv.len;
  if (sv.len > 0) {
    out->items = malloc(sv.len * sizeof(trich_syntax_span));
    if (!out->items) {
      free(sv.data);
      out->count = 0;
      out_set_status(out, TRICH_SYNTAX_STATUS_NO_MEMORY, TRICH_SYNTAX_STATE_ERROR,
                     TRICH_SYNTAX_REASON_NONE, "out of memory building plain fallback spans");
      out->elapsed_ms = now_ms() - t_start;
      engine_mirror_out(e, out);
      return TRICH_SYNTAX_STATUS_NO_MEMORY;
    }
    {
      size_t i;

      for (i = 0; i < sv.len; i++) {
        out->items[ i ].line = sv.data[ i ].line;
        out->items[ i ].start_byte = sv.data[ i ].start;
        out->items[ i ].end_byte = sv.data[ i ].end;
        out->items[ i ].cls = sv.data[ i ].cls;
      }
    }
  }
  out->stats.lines_degraded = 0;
  finish_span_stats(e->text, e->len, win_start, win_end, &sv, &out->stats);
  if (sv.truncated && state != TRICH_SYNTAX_STATE_ERROR) state = TRICH_SYNTAX_STATE_TRUNCATED;
  out_set_status(out, status, state, reason, msg);
  out->query_ms = query_ms;
  out->normalize_ms = normalize_ms;
  out->elapsed_ms = now_ms() - t_start;
  out->parse_ms = e->last_parse_ms;
  free(sv.data);
  engine_mirror_out(e, out);
  return status;
}

trich_syntax_status trich_syntax_query_range(trich_syntax_engine *e,
                                           uint32_t start_byte, uint32_t end_byte,
                                           uint64_t expected_revision,
                                           trich_syntax_spans *out) {
  double t_start;
  double query_ms = 0.0;
  double norm_ms = 0.0;
  uint32_t win_start;
  uint32_t win_end;
  char msg[ TRICH_SYNTAX_ERROR_MAX ];
  trich_syntax_status status = TRICH_SYNTAX_STATUS_OK;
  trich_syntax_state state = TRICH_SYNTAX_STATE_OK;
  trich_syntax_reason reason = TRICH_SYNTAX_REASON_NONE;
  LangCache *cache = NULL;
  TSTree *tree;
  TSQueryCursor *cursor = NULL;
  CaptureVec caps;
  SpanVec sv;
  Deadline deadline;
  uint32_t captures = 0;
  uint32_t seen = 0;
  uint32_t filtered_caps = 0;
  uint32_t filtered_matches = 0;
  uint32_t pred_evals = 0;
  uint32_t unknown_caps = 0;
  uint32_t last_match_id = UINT32_MAX;
  int last_match_accepted = 1;
  int have_last_match = 0;
  int capped = 0;
  int oom = 0;
  uint64_t order = 0;
  double q0;

  if (!e || !out) return TRICH_SYNTAX_STATUS_INVALID_ARG;
  atomic_store_explicit(&e->cancel, 0, memory_order_relaxed);
  if (out->items) trich_syntax_spans_free(out);
  trich_syntax_spans_init(out);
  engine_clear_error(e);
  t_start = now_ms();
  memset(&caps, 0, sizeof(caps));
  memset(&sv, 0, sizeof(sv));

  out->revision = e->revision;
  out->parse_ms = e->last_parse_ms;
  if (!e->has_text) {
    out_set_status(out, TRICH_SYNTAX_STATUS_NO_TEXT, TRICH_SYNTAX_STATE_ERROR,
                   TRICH_SYNTAX_REASON_NONE, "no text set");
    out->elapsed_ms = now_ms() - t_start;
    engine_mirror_out(e, out);
    return out->status;
  }
  if (start_byte > end_byte) {
    out_set_status(out, TRICH_SYNTAX_STATUS_INVALID_ARG, TRICH_SYNTAX_STATE_ERROR,
                   TRICH_SYNTAX_REASON_NONE, "invalid window: start > end");
    out->elapsed_ms = now_ms() - t_start;
    engine_mirror_out(e, out);
    return out->status;
  }
  win_start = start_byte;
  win_end = end_byte;
  if (win_start > e->len) win_start = (uint32_t)e->len;
  if (win_end > e->len) win_end = (uint32_t)e->len;
  if (win_end < win_start) win_end = win_start;
  utf8_snap_range(e->text, e->len, &win_start, &win_end);
  out->window_start = win_start;
  out->window_end = win_end;

  if (expected_revision != 0 && expected_revision != e->revision) {
    snprintf(msg, sizeof(msg), "revision mismatch: expected %llu, current %llu",
             (unsigned long long)expected_revision, (unsigned long long)e->revision);
    out_set_status(out, TRICH_SYNTAX_STATUS_STALE_REVISION, TRICH_SYNTAX_STATE_ERROR,
                   TRICH_SYNTAX_REASON_REVISION_MISMATCH, msg);
    out->elapsed_ms = now_ms() - t_start;
    engine_mirror_out(e, out);
    return out->status;
  }

  if (e->config.max_windows > 0 && e->window_count >= e->config.max_windows) {
    reason_message(e, TRICH_SYNTAX_REASON_MAX_WINDOWS, msg, sizeof(msg));
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_DEGRADED,
                                TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_MAX_WINDOWS,
                                msg, 0.0, 0.0, t_start);
  }
  e->window_count++;

  if (e->force_plain) {
    status = TRICH_SYNTAX_STATUS_DEGRADED;
    state = TRICH_SYNTAX_STATE_DEGRADED;
    reason = e->force_reason;
    reason_message(e, reason, msg, sizeof(msg));
    return query_plain_fallback(e, out, win_start, win_end, status, state, reason, msg,
                                0.0, 0.0, t_start);
  }
  if (e->lang == TRICH_SYNTAX_LANG_PLAIN) {
    reason_message(e, TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, msg, sizeof(msg));
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_DEGRADED,
                                TRICH_SYNTAX_STATE_DEGRADED,
                                TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE, msg,
                                0.0, 0.0, t_start);
  }
  ensure_lang(e, e->lang);
  cache = &e->langs[ e->lang ];
  if (!cache->parser_ok) {
    status = TRICH_SYNTAX_STATUS_INTERNAL;
    state = TRICH_SYNTAX_STATE_DEGRADED;
    reason = TRICH_SYNTAX_REASON_PARSE_FAILED;
    copy_error(msg, sizeof(msg), cache->query_error[ 0 ] ? cache->query_error
                                                          : "parser init failed");
    return query_plain_fallback(e, out, win_start, win_end, status, state, reason, msg,
                                0.0, 0.0, t_start);
  }
  if (!e->parse_ok || !e->tree) {
    status = e->parse_status != TRICH_SYNTAX_STATUS_OK ? e->parse_status
                                                      : TRICH_SYNTAX_STATUS_DEGRADED;
    if (status == TRICH_SYNTAX_STATUS_OK) status = TRICH_SYNTAX_STATUS_DEGRADED;
    state = TRICH_SYNTAX_STATE_DEGRADED;
    reason = e->parse_reason != TRICH_SYNTAX_REASON_NONE ? e->parse_reason
                                                        : TRICH_SYNTAX_REASON_PARSE_FAILED;
    copy_error(msg, sizeof(msg), e->parse_error[ 0 ] ? e->parse_error : "parse failed");
    return query_plain_fallback(e, out, win_start, win_end, status, state, reason, msg,
                                0.0, 0.0, t_start);
  }
  if (!cache->query_ok || !cache->query) {
    status = TRICH_SYNTAX_STATUS_DEGRADED;
    state = TRICH_SYNTAX_STATE_DEGRADED;
    reason = TRICH_SYNTAX_REASON_QUERY_ERROR;
    copy_error(msg, sizeof(msg), cache->query_error[ 0 ] ? cache->query_error
                                                          : "query compilation failed");
    return query_plain_fallback(e, out, win_start, win_end, status, state, reason, msg,
                                0.0, 0.0, t_start);
  }
  out->stats.predicates_total = cache->predicates_total;
  out->stats.predicates_unsupported = cache->predicates_unsupported;
  out->stats.unknown_capture_names = 0;

  if (win_start >= win_end) {
    finish_span_stats(e->text, e->len, win_start, win_end, &sv, &out->stats);
    out_set_status(out, TRICH_SYNTAX_STATUS_OK, TRICH_SYNTAX_STATE_OK,
                   TRICH_SYNTAX_REASON_NONE, "");
    out->elapsed_ms = now_ms() - t_start;
    engine_mirror_out(e, out);
    return out->status;
  }

  deadline_init(&deadline, e->config.timeout_ms, &e->cancel, e->external_cancel);
  if (deadline_poll(&deadline)) {
    if (deadline.cancelled) {
      return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_CANCELLED,
                                  TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_CANCELLED,
                                  "cancelled", 0.0, 0.0, t_start);
    }
    reason_message(e, TRICH_SYNTAX_REASON_QUERY_TIMEOUT, msg, sizeof(msg));
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_TIMEOUT,
                                TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_QUERY_TIMEOUT,
                                msg, 0.0, 0.0, t_start);
  }
  cursor = ts_query_cursor_new();
  if (!cursor) {
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_INTERNAL,
                                TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_QUERY_ERROR,
                                "ts_query_cursor_new failed", 0.0, 0.0, t_start);
  }
  ts_query_cursor_set_byte_range(cursor, win_start, win_end);
  tree = e->tree;
  {
    TSQueryCursorOptions qopts;
    TSQueryMatch match;
    uint32_t capture_index;

    memset(&qopts, 0, sizeof(qopts));
    qopts.payload = &deadline;
    qopts.progress_callback = (deadline.budget_ms > 0.0 || deadline.cancel_internal ||
                               deadline.cancel_external) ? query_progress : NULL;
    q0 = now_ms();
    ts_query_cursor_exec_with_options(cursor, cache->query, ts_tree_root_node(tree), &qopts);
    while (ts_query_cursor_next_capture(cursor, &match, &capture_index)) {
      const TSQueryCapture *cap = &match.captures[ capture_index ];
      uint32_t name_len = 0;
      const char *name = ts_query_capture_name_for_id(cache->query, cap->index, &name_len);
      trich_syntax_class tc;
      uint32_t cstart;
      uint32_t cend;
      int accepted;

      seen++;
      if (name && name[ 0 ] == '_') continue; /* hidden query label */
      if (!have_last_match || match.id != last_match_id) {
        accepted = evaluate_pattern_predicates(cache->query, &match, e->text, e->len,
                                               cache->regex_cache, &pred_evals);
        last_match_id = match.id;
        last_match_accepted = accepted;
        have_last_match = 1;
        if (!accepted) filtered_matches++;
      } else {
        accepted = last_match_accepted;
      }
      if (!accepted) {
        filtered_caps++;
        continue;
      }
      if ((uint64_t)captures + 1 > (uint64_t)e->config.max_captures) {
        capped = 1;
        break;
      }
      tc = capture_to_class(name, &unknown_caps);
      captures++;
      cstart = ts_node_start_byte(cap->node);
      cend = ts_node_end_byte(cap->node);
      if (cstart >= cend) {
        out->stats.zero_length_captures++;
        continue;
      }
      out->stats.captures_accepted++;
      {
        Capture c;
        uint32_t cs = cstart;
        uint32_t ce = cend;

        memset(&c, 0, sizeof(c));
        c.orig_start = cstart;
        c.orig_end = cend;
        if (cs < win_start) cs = win_start;
        if (ce > win_end) ce = win_end;
        if (ce > e->len) ce = (uint32_t)e->len;
        if (cs > e->len) cs = (uint32_t)e->len;
        c.start = cs;
        c.end = ce;
        c.order = (uint32_t)order++;
        c.capture_id = cap->index;
        c.pattern_index = match.pattern_index;
        c.cls = (uint8_t)tc;
        c.dots = (uint8_t)dot_parts(name);
        if (!capture_vec_push(&caps, c, &oom)) break;
      }
    }
    query_ms = now_ms() - q0;
  }
  ts_query_cursor_delete(cursor);
  cursor = NULL;
  out->stats.captures_seen = seen;
  out->stats.captures_filtered = filtered_caps;
  out->stats.matches_filtered = filtered_matches;
  out->stats.predicates_evaluated = pred_evals;
  out->stats.unknown_capture_names = unknown_caps;
  out->stats.captures_capped = capped;

  if (oom) {
    free(caps.data);
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_NO_MEMORY,
                                TRICH_SYNTAX_STATE_ERROR, TRICH_SYNTAX_REASON_NONE,
                                "out of memory collecting captures", query_ms, 0.0, t_start);
  }
  if (deadline.cancelled) {
    free(caps.data);
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_CANCELLED,
                                TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_CANCELLED,
                                "cancelled", query_ms, 0.0, t_start);
  }
  if (deadline.timed_out) {
    free(caps.data);
    reason_message(e, TRICH_SYNTAX_REASON_QUERY_TIMEOUT, msg, sizeof(msg));
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_TIMEOUT,
                                TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_QUERY_TIMEOUT,
                                msg, query_ms, 0.0, t_start);
  }
  if (capped) {
    free(caps.data);
    reason_message(e, TRICH_SYNTAX_REASON_CAPTURE_CAP, msg, sizeof(msg));
    return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_DEGRADED,
                                TRICH_SYNTAX_STATE_DEGRADED, TRICH_SYNTAX_REASON_CAPTURE_CAP,
                                msg, query_ms, 0.0, t_start);
  }

  q0 = now_ms();
  {
    int norm = normalize_captures(e->text, e->len, &caps, win_start, win_end,
                                  e->config.max_spans, e->config.max_spans_per_line,
                                  &out->stats, &sv, &deadline);

    norm_ms = now_ms() - q0;
    free(caps.data);
    if (norm <= 0) {
      free(sv.data);
      memset(&sv, 0, sizeof(sv));
      if (norm < 0) {
        return query_plain_fallback(e, out, win_start, win_end,
                                    TRICH_SYNTAX_STATUS_NO_MEMORY, TRICH_SYNTAX_STATE_ERROR,
                                    TRICH_SYNTAX_REASON_NONE, "out of memory normalizing captures",
                                    query_ms, norm_ms, t_start);
      }
      if (deadline.cancelled) {
        return query_plain_fallback(e, out, win_start, win_end,
                                    TRICH_SYNTAX_STATUS_CANCELLED, TRICH_SYNTAX_STATE_DEGRADED,
                                    TRICH_SYNTAX_REASON_CANCELLED, "cancelled",
                                    query_ms, norm_ms, t_start);
      }
      reason_message(e, TRICH_SYNTAX_REASON_NORMALIZE_TIMEOUT, msg, sizeof(msg));
      return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_TIMEOUT,
                                  TRICH_SYNTAX_STATE_DEGRADED,
                                  TRICH_SYNTAX_REASON_NORMALIZE_TIMEOUT, msg,
                                  query_ms, norm_ms, t_start);
    }
  }
  out->count = sv.len;
  if (sv.len > 0) {
    out->items = malloc(sv.len * sizeof(trich_syntax_span));
    if (!out->items) {
      free(sv.data);
      out->count = 0;
      return query_plain_fallback(e, out, win_start, win_end, TRICH_SYNTAX_STATUS_NO_MEMORY,
                                  TRICH_SYNTAX_STATE_ERROR, TRICH_SYNTAX_REASON_NONE,
                                  "out of memory copying spans", query_ms, norm_ms, t_start);
    }
    {
      size_t i;

      for (i = 0; i < sv.len; i++) {
        out->items[ i ].line = sv.data[ i ].line;
        out->items[ i ].start_byte = sv.data[ i ].start;
        out->items[ i ].end_byte = sv.data[ i ].end;
        out->items[ i ].cls = sv.data[ i ].cls;
      }
    }
  }
  finish_span_stats(e->text, e->len, win_start, win_end, &sv, &out->stats);
  out->query_ms = query_ms;
  out->normalize_ms = norm_ms;
  out->elapsed_ms = now_ms() - t_start;
  out->parse_ms = e->last_parse_ms;
  if (sv.truncated) {
    status = TRICH_SYNTAX_STATUS_DEGRADED;
    state = TRICH_SYNTAX_STATE_TRUNCATED;
    reason = TRICH_SYNTAX_REASON_SPAN_CAP;
    reason_message(e, reason, msg, sizeof(msg));
  } else if (out->stats.lines_degraded > 0) {
    status = TRICH_SYNTAX_STATUS_DEGRADED;
    state = TRICH_SYNTAX_STATE_DEGRADED;
    reason = TRICH_SYNTAX_REASON_LINE_SPAN_CAP;
    reason_message(e, reason, msg, sizeof(msg));
  } else {
    status = TRICH_SYNTAX_STATUS_OK;
    state = TRICH_SYNTAX_STATE_OK;
    reason = TRICH_SYNTAX_REASON_NONE;
    msg[ 0 ] = '\0';
  }
  free(sv.data);
  out_set_status(out, status, state, reason, msg);
  engine_mirror_out(e, out);
  return out->status;
}

/* ---- Optional bounded pthread worker ----------------------------------- */

typedef enum {
  WORKER_JOB_NONE = 0,
  WORKER_JOB_SET_TEXT,
  WORKER_JOB_EDIT
} WorkerJobKind;

typedef struct {
  WorkerJobKind kind;
  unsigned char *data;
  size_t len;
  trich_syntax_lang lang;
  trich_syntax_edit edit;
  unsigned char *replacement;
  size_t replacement_len;
  uint32_t range_start;
  uint32_t range_end;
} WorkerJob;

struct trich_syntax_worker {
  pthread_t thread;
  pthread_mutex_t mu;
  pthread_cond_t cv_work;
  pthread_cond_t cv_done;
  int quit;
  int has_job;
  int busy;
  int done;
  atomic_int cancel_flag;
  trich_syntax_engine *engine;
  WorkerJob job;
  trich_syntax_worker_result result;
};

void trich_syntax_worker_result_init(trich_syntax_worker_result *result) {
  if (!result) return;
  memset(result, 0, sizeof(*result));
  trich_syntax_spans_init(&result->spans);
}

void trich_syntax_worker_result_free(trich_syntax_worker_result *result) {
  if (!result) return;
  trich_syntax_spans_free(&result->spans);
  result->changed_range_count = 0;
  result->changed_bytes = 0;
}

static void worker_free_job(WorkerJob *job) {
  free(job->data);
  free(job->replacement);
  memset(job, 0, sizeof(*job));
}

static void *worker_thread_main(void *arg) {
  trich_syntax_worker *w = arg;

  for (;;) {
    WorkerJob job;
    trich_syntax_worker_result result;
    uint64_t rev_before;

    pthread_mutex_lock(&w->mu);
    while (!w->has_job && !w->quit) pthread_cond_wait(&w->cv_work, &w->mu);
    if (w->quit && !w->has_job) {
      pthread_mutex_unlock(&w->mu);
      break;
    }
    job = w->job;
    memset(&w->job, 0, sizeof(w->job));
    w->has_job = 0;
    pthread_mutex_unlock(&w->mu);

    trich_syntax_worker_result_init(&result);
    rev_before = trich_syntax_engine_revision(w->engine);
    if (job.kind == WORKER_JOB_SET_TEXT) {
      trich_syntax_status set_status;
      trich_syntax_spans spans;
      trich_syntax_status qstatus;

      trich_syntax_spans_init(&spans);
      set_status = trich_syntax_set_text(w->engine, job.data, job.len, job.lang);
      if (set_status == TRICH_SYNTAX_STATUS_INVALID_ARG) {
        result.spans.status = set_status;
        result.spans.state = TRICH_SYNTAX_STATE_ERROR;
        result.spans.reason = TRICH_SYNTAX_REASON_NONE;
        copy_error(result.spans.error, sizeof(result.spans.error),
                   trich_syntax_engine_last_error(w->engine));
        result.spans.revision = trich_syntax_engine_revision(w->engine);
      } else {
        qstatus = trich_syntax_query_range(w->engine, job.range_start, job.range_end, 0,
                                          &spans);
        (void)qstatus;
        result.spans = spans;
        if (result.spans.status == TRICH_SYNTAX_STATUS_OK &&
            set_status != TRICH_SYNTAX_STATUS_OK) {
          result.spans.status = set_status;
          if (set_status == TRICH_SYNTAX_STATUS_TIMEOUT ||
              set_status == TRICH_SYNTAX_STATUS_CANCELLED)
            result.spans.state = TRICH_SYNTAX_STATE_DEGRADED;
        }
      }
    } else if (job.kind == WORKER_JOB_EDIT) {
      trich_syntax_changes changes;
      trich_syntax_status est;
      trich_syntax_spans spans;
      trich_syntax_status qstatus;

      trich_syntax_changes_init(&changes);
      trich_syntax_spans_init(&spans);
      est = trich_syntax_apply_edit(w->engine, &job.edit, &changes);
      if (est == TRICH_SYNTAX_STATUS_INVALID_ARG || est == TRICH_SYNTAX_STATUS_NO_TEXT) {
        result.spans.status = est;
        result.spans.state = TRICH_SYNTAX_STATE_ERROR;
        copy_error(result.spans.error, sizeof(result.spans.error),
                   trich_syntax_engine_last_error(w->engine));
        result.spans.revision = trich_syntax_engine_revision(w->engine);
      } else {
        qstatus = trich_syntax_query_range(w->engine, job.range_start, job.range_end, 0,
                                          &spans);
        (void)qstatus;
        result.spans = spans;
        if (result.spans.status == TRICH_SYNTAX_STATUS_OK &&
            est != TRICH_SYNTAX_STATUS_OK) {
          result.spans.status = est;
          if (est == TRICH_SYNTAX_STATUS_TIMEOUT || est == TRICH_SYNTAX_STATUS_CANCELLED)
            result.spans.state = TRICH_SYNTAX_STATE_DEGRADED;
        }
        result.changed_range_count = changes.count;
        {
          size_t i;

          for (i = 0; i < changes.count; i++)
            result.changed_bytes +=
                (uint64_t)(changes.ranges[ i ].end_byte - changes.ranges[ i ].start_byte);
        }
      }
      trich_syntax_changes_free(&changes);
    }
    (void)rev_before;
    worker_free_job(&job);

    pthread_mutex_lock(&w->mu);
    trich_syntax_worker_result_free(&w->result);
    w->result = result;
    w->done = 1;
    pthread_cond_broadcast(&w->cv_done);
    pthread_mutex_unlock(&w->mu);
  }
  return NULL;
}

trich_syntax_worker *trich_syntax_worker_new(const trich_syntax_config *config) {
  trich_syntax_worker *w = calloc(1, sizeof(*w));
  trich_syntax_config cfg;

  if (!w) return NULL;
  if (config) cfg = *config;
  else trich_syntax_config_init(&cfg);
  w->engine = trich_syntax_engine_new(&cfg);
  if (!w->engine) {
    free(w);
    return NULL;
  }
  atomic_init(&w->cancel_flag, 0);
  w->engine->external_cancel = &w->cancel_flag;
  if (pthread_mutex_init(&w->mu, NULL) != 0) {
    trich_syntax_engine_free(w->engine);
    free(w);
    return NULL;
  }
  if (pthread_cond_init(&w->cv_work, NULL) != 0) {
    pthread_mutex_destroy(&w->mu);
    trich_syntax_engine_free(w->engine);
    free(w);
    return NULL;
  }
  if (pthread_cond_init(&w->cv_done, NULL) != 0) {
    pthread_cond_destroy(&w->cv_work);
    pthread_mutex_destroy(&w->mu);
    trich_syntax_engine_free(w->engine);
    free(w);
    return NULL;
  }
  if (pthread_create(&w->thread, NULL, worker_thread_main, w) != 0) {
    pthread_cond_destroy(&w->cv_done);
    pthread_cond_destroy(&w->cv_work);
    pthread_mutex_destroy(&w->mu);
    trich_syntax_engine_free(w->engine);
    free(w);
    return NULL;
  }
  return w;
}

void trich_syntax_worker_free(trich_syntax_worker *w) {
  if (!w) return;
  pthread_mutex_lock(&w->mu);
  atomic_store_explicit(&w->cancel_flag, 1, memory_order_relaxed);
  trich_syntax_engine_cancel(w->engine);
  w->quit = 1;
  pthread_cond_broadcast(&w->cv_work);
  pthread_mutex_unlock(&w->mu);
  pthread_join(w->thread, NULL);
  pthread_mutex_lock(&w->mu);
  worker_free_job(&w->job);
  trich_syntax_worker_result_free(&w->result);
  pthread_mutex_unlock(&w->mu);
  trich_syntax_engine_free(w->engine);
  pthread_cond_destroy(&w->cv_done);
  pthread_cond_destroy(&w->cv_work);
  pthread_mutex_destroy(&w->mu);
  free(w);
}

static int worker_submit_common(trich_syntax_worker *w, WorkerJob *job) {
  if (!w || !job) return -1;
  pthread_mutex_lock(&w->mu);
  if (w->busy || w->done) {
    pthread_mutex_unlock(&w->mu);
    return -1;
  }
  atomic_store_explicit(&w->cancel_flag, 0, memory_order_relaxed);
  worker_free_job(&w->job);
  w->job = *job;
  memset(job, 0, sizeof(*job));
  w->has_job = 1;
  w->busy = 1;
  w->done = 0;
  pthread_cond_signal(&w->cv_work);
  pthread_mutex_unlock(&w->mu);
  return 0;
}

int trich_syntax_worker_set_text(trich_syntax_worker *w,
                                const void *data, size_t len,
                                trich_syntax_lang lang,
                                uint32_t range_start, uint32_t range_end) {
  WorkerJob job;

  if (!w || (!data && len > 0) || len > 0xFFFFFFFFu) return -1;
  memset(&job, 0, sizeof(job));
  job.kind = WORKER_JOB_SET_TEXT;
  job.len = len;
  job.lang = lang;
  job.range_start = range_start;
  job.range_end = range_end;
  if (len > 0) {
    job.data = malloc(len);
    if (!job.data) return -1;
    memcpy(job.data, data, len);
  }
  if (worker_submit_common(w, &job) != 0) {
    worker_free_job(&job);
    return -1;
  }
  return 0;
}

int trich_syntax_worker_apply_edit(trich_syntax_worker *w,
                                  const trich_syntax_edit *edit,
                                  uint32_t range_start, uint32_t range_end) {
  WorkerJob job;

  if (!w || !edit) return -1;
  if (edit->replacement_len > 0 && !edit->replacement) return -1;
  if (edit->replacement_len > 0xFFFFFFFFu) return -1;
  memset(&job, 0, sizeof(job));
  job.kind = WORKER_JOB_EDIT;
  job.edit = *edit;
  job.range_start = range_start;
  job.range_end = range_end;
  if (edit->replacement_len > 0) {
    job.replacement = malloc(edit->replacement_len);
    if (!job.replacement) return -1;
    memcpy(job.replacement, edit->replacement, edit->replacement_len);
  }
  job.edit.replacement = job.replacement;
  job.edit.replacement_len = edit->replacement_len;
  if (worker_submit_common(w, &job) != 0) {
    worker_free_job(&job);
    return -1;
  }
  return 0;
}

int trich_syntax_worker_wait(trich_syntax_worker *w, uint32_t timeout_ms,
                            trich_syntax_worker_result *out) {
  struct timespec ts;
  int rc = 0;

  if (!w || !out) return -1;
  trich_syntax_worker_result_init(out);
  clock_gettime(CLOCK_REALTIME, &ts);
  ts.tv_sec += timeout_ms / 1000u;
  ts.tv_nsec += (long)(timeout_ms % 1000u) * 1000000L;
  if (ts.tv_nsec >= 1000000000L) {
    ts.tv_sec++;
    ts.tv_nsec -= 1000000000L;
  }
  pthread_mutex_lock(&w->mu);
  if (!w->busy && !w->done) {
    pthread_mutex_unlock(&w->mu);
    return -1;
  }
  while (!w->done && rc == 0) {
    rc = pthread_cond_timedwait(&w->cv_done, &w->mu, &ts);
  }
  if (!w->done) {
    pthread_mutex_unlock(&w->mu);
    return (rc == ETIMEDOUT) ? 1 : 1;
  }
  trich_syntax_worker_result_free(out);
  *out = w->result;
  trich_syntax_worker_result_init(&w->result);
  w->done = 0;
  w->busy = 0;
  pthread_mutex_unlock(&w->mu);
  return 0;
}

int trich_syntax_worker_cancel(trich_syntax_worker *w) {
  if (!w) return -1;
  atomic_store_explicit(&w->cancel_flag, 1, memory_order_relaxed);
  trich_syntax_engine_cancel(w->engine);
  return 0;
}

int trich_syntax_worker_busy(trich_syntax_worker *w) {
  int busy;

  if (!w) return 0;
  pthread_mutex_lock(&w->mu);
  busy = w->busy;
  pthread_mutex_unlock(&w->mu);
  return busy;
}
