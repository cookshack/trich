/*
 * M7-T27 host syntax bridge: async bounded worker, coalescing, stale-revision
 * drop, windowed snippet -> global-line span mapping, caps/fallback and
 * palette lookup around the M7-T26 trich_syntax engine.
 */
#define _POSIX_C_SOURCE 200809L

#include "host_bridge.h"
#include "trich_syntax.h"
#include "trich_syntax_internal.h"

#include <errno.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <time.h>

#define DEFAULT_SMALL_DOC_MAX_BYTES (256u * 1024u)
#define DEFAULT_SYNC_MAX_BYTES (16u * 1024u)
#define DEFAULT_WINDOW_MAX_LINES 1024u
#define DEFAULT_WINDOW_MAX_BYTES (512u * 1024u)
#define DEFAULT_WINDOW_MAX_LINE_BYTES (64u * 1024u)
#define DEFAULT_TIMEOUT_MS 100.0

static double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

static void copy_str(char *dst, size_t dst_size, const char *src) {
  if (!dst || dst_size == 0) return;
  if (!src) src = "";
  if (strlen(src) >= dst_size) {
    memcpy(dst, src, dst_size - 1);
    dst[ dst_size - 1 ] = '\0';
  } else {
    memcpy(dst, src, strlen(src) + 1);
  }
}

/* ---- Palette (kept in sync with palette/solarized_tokens.json) --------- */

static const trich_host_palette host_palettes[2] = {
  { /* dark */
    .classes = {
      [TRICH_SYNTAX_CLASS_PLAIN] = { 0x93, 0xa1, 0xa1, 0 },
      [TRICH_SYNTAX_CLASS_COMMENT] = { 0xd8, 0x4d, 0x8e, 0 },
      [TRICH_SYNTAX_CLASS_KEYWORD] = { 0x2a, 0xa1, 0x98, 0 },
      [TRICH_SYNTAX_CLASS_STRING] = { 0x85, 0x99, 0x00, 0 },
      [TRICH_SYNTAX_CLASS_NUMBER] = { 0x7d, 0x81, 0xc8, 0 },
      [TRICH_SYNTAX_CLASS_TYPE] = { 0x26, 0x8b, 0xd2, 0 },
      [TRICH_SYNTAX_CLASS_FUNCTION] = { 0xd1, 0x60, 0x2f, 0 },
      [TRICH_SYNTAX_CLASS_VARIABLE] = { 0x83, 0x94, 0x96, 0 },
      [TRICH_SYNTAX_CLASS_CONSTANT] = { 0xb5, 0x89, 0x00, 0 },
      [TRICH_SYNTAX_CLASS_REGEXP] = { 0x66, 0xab, 0xd7, 0 },
      [TRICH_SYNTAX_CLASS_PREPROCESSOR] = { 0xb0, 0x7b, 0xd0, 0 },
      [TRICH_SYNTAX_CLASS_META] = { 0x98, 0x99, 0xcd, 0 },
      [TRICH_SYNTAX_CLASS_OPERATOR] = { 0xc0, 0xc0, 0xc0, 0 },
      [TRICH_SYNTAX_CLASS_ERROR] = { 0xe0, 0x4a, 0x45, 0 },
    },
    .background_primary = { 0x00, 0x2b, 0x36 },
    .background_extra = { { 0, 0, 0 }, { 0, 0, 0 } },
    .background_extra_count = 0,
  },
  { /* light */
    .classes = {
      [TRICH_SYNTAX_CLASS_PLAIN] = { 0x58, 0x6e, 0x75, 0 },
      [TRICH_SYNTAX_CLASS_COMMENT] = { 0x65, 0x7b, 0x83, 0 },
      [TRICH_SYNTAX_CLASS_KEYWORD] = { 0x1b, 0x6e, 0xa3, 0 },
      [TRICH_SYNTAX_CLASS_STRING] = { 0x5d, 0x78, 0x10, 0 },
      [TRICH_SYNTAX_CLASS_NUMBER] = { 0x7f, 0x6d, 0x10, 0 },
      [TRICH_SYNTAX_CLASS_TYPE] = { 0x1d, 0x7e, 0x7b, 0 },
      [TRICH_SYNTAX_CLASS_FUNCTION] = { 0xcb, 0x4b, 0x16, 0 },
      [TRICH_SYNTAX_CLASS_VARIABLE] = { 0x07, 0x36, 0x42, 0 },
      [TRICH_SYNTAX_CLASS_CONSTANT] = { 0xd3, 0x36, 0x82, 0 },
      [TRICH_SYNTAX_CLASS_REGEXP] = { 0x6c, 0x71, 0xc4, 0 },
      [TRICH_SYNTAX_CLASS_PREPROCESSOR] = { 0x89, 0x32, 0x67, 0 },
      [TRICH_SYNTAX_CLASS_META] = { 0x46, 0x58, 0x92, 0 },
      [TRICH_SYNTAX_CLASS_OPERATOR] = { 0x42, 0x5f, 0x68, 0 },
      [TRICH_SYNTAX_CLASS_ERROR] = { 0xdc, 0x32, 0x2f, 0 },
    },
    .background_primary = { 0xfd, 0xf6, 0xe3 },
    .background_extra = { { 0xee, 0xe8, 0xd5 }, { 0, 0, 0 } },
    .background_extra_count = 1,
  },
};

const trich_host_palette *trich_host_palette_get(trich_host_theme theme) {
  if (theme != TRICH_HOST_THEME_DARK && theme != TRICH_HOST_THEME_LIGHT)
    return NULL;
  return &host_palettes[ theme ];
}

const char *trich_host_theme_name(trich_host_theme theme) {
  if (theme == TRICH_HOST_THEME_DARK) return "dark";
  if (theme == TRICH_HOST_THEME_LIGHT) return "light";
  return "unknown";
}

/* ---- Config and result helpers ----------------------------------------- */

void trich_host_config_init(trich_host_config *config) {
  if (!config) return;
  memset(config, 0, sizeof(*config));
  config->allow_go = 1;
  config->allow_json = 1;
  config->allow_c = 1;
  config->allow_js = 1;
  config->allow_py = 1;
  config->allow_sql = 1;
  config->allow_html = 1;
  config->allow_xml = 1;
  config->allow_make = 1;
  config->allow_cmake = 1;
  config->allow_css = 1;
  config->small_doc_max_bytes = DEFAULT_SMALL_DOC_MAX_BYTES;
  config->sync_max_bytes = DEFAULT_SYNC_MAX_BYTES;
  config->window_max_lines = DEFAULT_WINDOW_MAX_LINES;
  config->window_max_bytes = DEFAULT_WINDOW_MAX_BYTES;
  config->window_max_line_bytes = DEFAULT_WINDOW_MAX_LINE_BYTES;
  config->timeout_ms = DEFAULT_TIMEOUT_MS;
  config->coalesce_latest = 1;
}

void trich_host_result_init(trich_host_result *result) {
  if (!result) return;
  memset(result, 0, sizeof(*result));
  result->poll_status = TRICH_HOST_POLL_NONE;
  result->engine = "none";
}

void trich_host_result_free(trich_host_result *result) {
  if (!result) return;
  free(result->spans);
  memset(result, 0, sizeof(*result));
  result->poll_status = TRICH_HOST_POLL_NONE;
  result->engine = "none";
}

const char *trich_host_poll_status_name(trich_host_poll_status status) {
  switch (status) {
    case TRICH_HOST_POLL_NONE: return "none";
    case TRICH_HOST_POLL_PENDING: return "pending";
    case TRICH_HOST_POLL_READY: return "ready";
    case TRICH_HOST_POLL_FALLBACK: return "fallback";
    case TRICH_HOST_POLL_STALE: return "stale";
    case TRICH_HOST_POLL_ERROR: return "error";
    default: return "unknown";
  }
}

static int result_clone(trich_host_result *dst, const trich_host_result *src) {
  *dst = *src;
  dst->spans = NULL;
  if (src->span_count > 0 && src->spans) {
    dst->spans = malloc(src->span_count * sizeof(trich_host_span));
    if (!dst->spans) {
      dst->span_count = 0;
      return -1;
    }
    memcpy(dst->spans, src->spans, src->span_count * sizeof(trich_host_span));
  } else {
    dst->span_count = 0;
  }
  return 0;
}

/* ---- Internal job/meta/state ------------------------------------------- */

typedef struct {
  char doc_key[ TRICH_HOST_DOC_KEY_MAX ];
  uint64_t content_revision;
  uint64_t seq;
  uint32_t global_start_line;
  uint32_t global_end_line;
  uint32_t snippet_lines;
  size_t snippet_bytes;
  int full_doc;
  trich_syntax_lang lang;
  uint64_t content_hash;
} HostMeta;

typedef struct {
  HostMeta meta;
  unsigned char *snippet;
  uint32_t *line_starts;
} HostJob;

typedef struct {
  int valid;
  HostMeta key;
  trich_host_result result;
} HostCache;

struct trich_host_bridge {
  trich_host_config cfg;
  pthread_t thread;
  pthread_mutex_t mu;
  pthread_cond_t cv;
  int quit;
  int worker_running;
  uint64_t running_seq;
  int sync_busy;
  int has_desired;
  HostJob desired;
  HostMeta latest;
  int has_latest;
  int has_ready;
  trich_host_result ready;
  HostCache cache;
  trich_syntax_engine *engine;
  atomic_int cancel_flag;
  uint64_t next_seq;
  uint64_t completed_seq;
  uint64_t requests;
  uint64_t completions;
  uint64_t coalesced;
  uint64_t stale_dropped;
  uint64_t cache_hits;
  uint64_t cancels;
};

static void host_job_free(HostJob *job) {
  if (!job) return;
  free(job->snippet);
  free(job->line_starts);
  memset(job, 0, sizeof(*job));
}

static void host_meta_init(HostMeta *m, const char *doc_key,
                           uint64_t rev, uint32_t global_start,
                           uint32_t global_end, uint32_t snippet_lines,
                           size_t snippet_bytes, int full_doc,
                           trich_syntax_lang lang, uint64_t hash) {
  memset(m, 0, sizeof(*m));
  copy_str(m->doc_key, sizeof(m->doc_key), doc_key);
  m->content_revision = rev;
  m->global_start_line = global_start;
  m->global_end_line = global_end;
  m->snippet_lines = snippet_lines;
  m->snippet_bytes = snippet_bytes;
  m->full_doc = full_doc ? 1 : 0;
  m->lang = lang;
  m->content_hash = hash;
}

static int meta_same_key(const HostMeta *a, const HostMeta *b) {
  return strcmp(a->doc_key, b->doc_key) == 0 &&
         a->content_revision == b->content_revision &&
         a->global_start_line == b->global_start_line &&
         a->global_end_line == b->global_end_line &&
         a->snippet_lines == b->snippet_lines &&
         a->snippet_bytes == b->snippet_bytes &&
         a->full_doc == b->full_doc &&
         a->lang == b->lang &&
         a->content_hash == b->content_hash;
}

static void result_apply_meta(trich_host_result *r, const HostMeta *m) {
  copy_str(r->doc_key, sizeof(r->doc_key), m->doc_key);
  r->request_seq = m->seq;
  r->content_revision = m->content_revision;
  r->global_start_line = m->global_start_line;
  r->global_end_line = m->global_end_line;
  r->snippet_lines = m->snippet_lines;
  r->snippet_bytes = m->snippet_bytes;
  r->full_doc = m->full_doc;
  r->language = m->lang;
}

static void result_make_precheck_fallback(trich_host_result *r, const HostMeta *m,
                                          trich_syntax_reason sreason,
                                          const char *reason,
                                          const char *error) {
  trich_host_result_init(r);
  result_apply_meta(r, m);
  r->poll_status = TRICH_HOST_POLL_FALLBACK;
  r->stale = 0;
  r->cache_hit = 0;
  r->engine = "fallback";
  r->syntax_status = TRICH_SYNTAX_STATUS_DEGRADED;
  r->syntax_state = TRICH_SYNTAX_STATE_DEGRADED;
  r->syntax_reason = sreason;
  copy_str(r->reason, sizeof(r->reason), reason ? reason : "fallback");
  copy_str(r->error, sizeof(r->error), error ? error : "");
  r->root_has_error = 0;
  r->elapsed_ms = 0.0;
  r->parse_ms = 0.0;
  r->query_ms = 0.0;
  r->normalize_ms = 0.0;
  r->span_count = 0;
  r->spans = NULL;
}

static void result_make_cancelled(trich_host_result *r, const HostMeta *m) {
  result_make_precheck_fallback(r, m, TRICH_SYNTAX_REASON_CANCELLED, "cancelled",
                                "cancelled");
}

/* ---- Request analysis/copy --------------------------------------------- */

typedef struct {
  HostMeta meta;
  int lines_mode;
  int fallback;
  trich_syntax_reason fallback_sreason;
  const char *fallback_reason;
  char fallback_error[ TRICH_HOST_ERROR_MAX ];
  size_t max_line_bytes;
} RequestPlan;

static uint64_t fnv1a_bytes(uint64_t h, const void *data, size_t len) {
  const unsigned char *p = data;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= (uint64_t)p[ i ];
    h *= 1099511628211ULL;
  }
  return h;
}

static int analyze_request(const trich_host_config *cfg,
                           const trich_host_request *req, RequestPlan *p) {
  size_t total = 0;
  size_t max_line = 0;
  uint32_t line_count = 0;
  uint64_t gend;
  trich_syntax_lang lang = TRICH_SYNTAX_LANG_PLAIN;
  uint64_t hash;

  memset(p, 0, sizeof(*p));
  if (!req || !req->doc_key || req->doc_key[ 0 ] == '\0') return -1;
  if (strlen(req->doc_key) >= TRICH_HOST_DOC_KEY_MAX) return -1;
  p->lines_mode = req->lines != NULL;

  if (p->lines_mode) {
    size_t i;

    if (req->line_count > UINT32_MAX) return -1;
    line_count = (uint32_t)req->line_count;
    for (i = 0; i < req->line_count; i++) {
      const trich_host_line *ln = &req->lines[ i ];
      size_t add;

      if (ln->len > 0 && !ln->data) return -1;
      if (ln->len > UINT32_MAX) return -1;
      if (ln->len > 0 && memchr(ln->data, '\n', ln->len)) return -1;
      if (ln->len > max_line) max_line = ln->len;
      add = ln->len + (i + 1 < req->line_count ? 1 : 0);
      if (add > (size_t)UINT32_MAX || total > (size_t)UINT32_MAX - add) return -1;
      total += add;
    }
  } else if (req->text != NULL) {
    size_t rest;
    const unsigned char *text = (const unsigned char *)req->text;

    if (req->text_len > UINT32_MAX) return -1;
    total = req->text_len;
    if (total > 0) {
      size_t pos = 0;
      size_t line_start = 0;

      while (pos < req->text_len) {
        const unsigned char *nl =
            memchr(text + pos, '\n', req->text_len - pos);

        if (!nl) break;
        {
          size_t nl_pos = (size_t)(nl - text);
          size_t ll = nl_pos - line_start;

          if (ll > max_line) max_line = ll;
          line_start = nl_pos + 1;
          line_count++;
          pos = nl_pos + 1;
        }
      }
      rest = req->text_len - line_start;
      if (rest > max_line) max_line = rest;
      line_count++; /* last line, including trailing empty line */
    }
  } else {
    return -1;
  }

  gend = (uint64_t)req->global_start_line + (uint64_t)line_count;
  if (gend > UINT32_MAX) return -1;

  if (req->language && req->language[ 0 ]) {
    lang = trich_syntax_language_from_name(req->language);
    if (lang == TRICH_SYNTAX_LANG_PLAIN) {
      p->fallback = 1;
      p->fallback_sreason = TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE;
      p->fallback_reason = "unsupported_language";
      snprintf(p->fallback_error, sizeof(p->fallback_error),
               "unsupported language hint: %s", req->language);
    }
  } else if (req->filename && req->filename[ 0 ]) {
    lang = trich_syntax_detect_language(req->filename);
    if (lang == TRICH_SYNTAX_LANG_PLAIN) {
      p->fallback = 1;
      p->fallback_sreason = TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE;
      p->fallback_reason = "unsupported_language";
      snprintf(p->fallback_error, sizeof(p->fallback_error),
               "unsupported filename hint: %s", req->filename);
    }
  } else {
    p->fallback = 1;
    p->fallback_sreason = TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE;
    p->fallback_reason = "no_language_hint";
    copy_str(p->fallback_error, sizeof(p->fallback_error),
             "no language or filename hint");
  }

  if (!p->fallback) {
    if ((lang == TRICH_SYNTAX_LANG_GO && !cfg->allow_go) ||
        (lang == TRICH_SYNTAX_LANG_JSON && !cfg->allow_json) ||
        (lang == TRICH_SYNTAX_LANG_C && !cfg->allow_c) ||
        (lang == TRICH_SYNTAX_LANG_JS && !cfg->allow_js) ||
        (lang == TRICH_SYNTAX_LANG_PY && !cfg->allow_py) ||
        (lang == TRICH_SYNTAX_LANG_SQL && !cfg->allow_sql) ||
        (lang == TRICH_SYNTAX_LANG_HTML && !cfg->allow_html) ||
        (lang == TRICH_SYNTAX_LANG_XML && !cfg->allow_xml) ||
        (lang == TRICH_SYNTAX_LANG_MAKE && !cfg->allow_make) ||
        (lang == TRICH_SYNTAX_LANG_CMAKE && !cfg->allow_cmake) ||
        (lang == TRICH_SYNTAX_LANG_CSS && !cfg->allow_css)) {
      p->fallback = 1;
      p->fallback_sreason = TRICH_SYNTAX_REASON_UNSUPPORTED_LANGUAGE;
      p->fallback_reason = "language_disabled";
      snprintf(p->fallback_error, sizeof(p->fallback_error),
               "language disabled by host bridge allowlist: %s",
               trich_syntax_language_name(lang));
    }
  }

  if (!p->fallback) {
    if (req->full_doc) {
      if (cfg->small_doc_max_bytes > 0 &&
          total > (size_t)cfg->small_doc_max_bytes) {
        p->fallback = 1;
        p->fallback_sreason = TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES;
        p->fallback_reason = "full_doc_over_threshold";
        snprintf(p->fallback_error, sizeof(p->fallback_error),
                 "full document bytes %zu exceed small_doc_max_bytes %u",
                 total, cfg->small_doc_max_bytes);
      }
    } else {
      if (cfg->window_max_lines > 0 && line_count > cfg->window_max_lines) {
        p->fallback = 1;
        p->fallback_sreason = TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES;
        p->fallback_reason = "window_lines_cap";
        snprintf(p->fallback_error, sizeof(p->fallback_error),
                 "window lines %u exceed window_max_lines %u",
                 line_count, cfg->window_max_lines);
      } else if (cfg->window_max_bytes > 0 &&
                 total > (size_t)cfg->window_max_bytes) {
        p->fallback = 1;
        p->fallback_sreason = TRICH_SYNTAX_REASON_MAX_SOURCE_BYTES;
        p->fallback_reason = "window_bytes_cap";
        snprintf(p->fallback_error, sizeof(p->fallback_error),
                 "window bytes %zu exceed window_max_bytes %u",
                 total, cfg->window_max_bytes);
      }
    }
  }
  if (!p->fallback && cfg->window_max_line_bytes > 0 &&
      max_line > (size_t)cfg->window_max_line_bytes) {
    p->fallback = 1;
    p->fallback_sreason = TRICH_SYNTAX_REASON_MAX_LINE_BYTES;
    p->fallback_reason = "line_bytes_cap";
    snprintf(p->fallback_error, sizeof(p->fallback_error),
             "line bytes %zu exceed window_max_line_bytes %u",
             max_line, cfg->window_max_line_bytes);
  }

  host_meta_init(&p->meta, req->doc_key, req->content_revision,
                 req->global_start_line, (uint32_t)gend, line_count, total,
                 req->full_doc, lang, 0);
  p->max_line_bytes = max_line;
  if (p->fallback) return 1;

  hash = 1469598103934665603ULL;
  if (p->lines_mode) {
    size_t i;

    for (i = 0; i < req->line_count; i++) {
      const trich_host_line *ln = &req->lines[ i ];

      if (ln->len > 0) hash = fnv1a_bytes(hash, ln->data, ln->len);
      if (i + 1 < req->line_count) {
        unsigned char nl = '\n';

        hash = fnv1a_bytes(hash, &nl, 1);
      }
    }
  } else {
    hash = fnv1a_bytes(hash, req->text, req->text_len);
  }
  p->meta.content_hash = hash;
  return 0;
}

static int job_build(const RequestPlan *plan, const trich_host_request *req,
                     HostJob *job) {
  uint32_t i;
  size_t off = 0;

  memset(job, 0, sizeof(*job));
  job->meta = plan->meta;
  if (plan->meta.snippet_bytes > 0) {
    job->snippet = malloc(plan->meta.snippet_bytes);
    if (!job->snippet) return -1;
  }
  if (plan->meta.snippet_lines > 0) {
    job->line_starts =
        malloc((size_t)plan->meta.snippet_lines * sizeof(uint32_t));
    if (!job->line_starts) {
      host_job_free(job);
      return -1;
    }
  }
  if (plan->lines_mode) {
    for (i = 0; i < plan->meta.snippet_lines; i++) {
      const trich_host_line *ln = &req->lines[ i ];

      job->line_starts[ i ] = (uint32_t)off;
      if (ln->len > 0) {
        memcpy(job->snippet + off, ln->data, ln->len);
        off += ln->len;
      }
      if ((size_t)i + 1 < plan->meta.snippet_lines) {
        job->snippet[ off++ ] = '\n';
      }
    }
  } else if (plan->meta.snippet_bytes > 0) {
    const unsigned char *text = (const unsigned char *)req->text;
    size_t line_idx = 0;
    size_t pos;

    memcpy(job->snippet, req->text, plan->meta.snippet_bytes);
    if (plan->meta.snippet_lines > 0) {
      job->line_starts[ 0 ] = 0;
      line_idx = 1;
      for (pos = 0; pos < plan->meta.snippet_bytes; pos++) {
        if (text[ pos ] == '\n' && line_idx < plan->meta.snippet_lines) {
          job->line_starts[ line_idx++ ] = (uint32_t)(pos + 1);
        }
      }
    }
  }
  return 0;
}

/* ---- Engine job execution and span mapping ----------------------------- */

static int map_engine_spans(const HostJob *job, const trich_syntax_spans *in,
                            trich_host_result *out) {
  size_t i;

  out->spans = NULL;
  out->span_count = 0;
  if (in->count == 0) return 0;
  if (!job->line_starts || job->meta.snippet_lines == 0) return -1;
  out->spans = malloc(in->count * sizeof(trich_host_span));
  if (!out->spans) return -1;
  for (i = 0; i < in->count; i++) {
    const trich_syntax_span *s = &in->items[ i ];
    uint32_t idx;
    uint64_t ls;
    uint64_t le;

    if (s->line == 0 || s->line > job->meta.snippet_lines) {
      free(out->spans);
      out->spans = NULL;
      return -1;
    }
    if (s->cls >= TRICH_SYNTAX_CLASS_COUNT) {
      free(out->spans);
      out->spans = NULL;
      return -1;
    }
    idx = s->line - 1;
    ls = job->line_starts[ idx ];
    if (idx + 1 < job->meta.snippet_lines)
      le = (uint64_t)job->line_starts[ idx + 1 ] - 1u;
    else
      le = job->meta.snippet_bytes;
    if (le < ls || (uint64_t)s->start_byte < ls ||
        (uint64_t)s->end_byte > le || s->end_byte <= s->start_byte) {
      free(out->spans);
      out->spans = NULL;
      return -1;
    }
    out->spans[ i ].line = job->meta.global_start_line + idx;
    out->spans[ i ].snippet_line = s->line;
    out->spans[ i ].start_byte = s->start_byte - (uint32_t)ls;
    out->spans[ i ].end_byte = s->end_byte - (uint32_t)ls;
    out->spans[ i ].cls = s->cls;
  }
  out->span_count = in->count;
  return 0;
}

static trich_host_result run_job(trich_host_bridge *b, const HostJob *job,
                                const trich_host_config *cfg_snap) {
  trich_host_result res;
  trich_syntax_config ecfg;
  trich_syntax_status set_status;
  double t0 = now_ms();

  trich_host_result_init(&res);
  result_apply_meta(&res, &job->meta);

  trich_syntax_config_init(&ecfg);
  ecfg.max_source_bytes = 0; /* bridge enforces source/window caps */
  ecfg.max_line_bytes = cfg_snap->window_max_line_bytes;
  ecfg.timeout_ms = cfg_snap->timeout_ms;
  trich_syntax_engine_set_config(b->engine, &ecfg);

  set_status = trich_syntax_set_text(b->engine, job->snippet,
                                    job->meta.snippet_bytes, job->meta.lang);
  if (set_status == TRICH_SYNTAX_STATUS_OK) {
    trich_syntax_spans spans;
    uint32_t len = (uint32_t)job->meta.snippet_bytes;

    trich_syntax_spans_init(&spans);
    trich_syntax_query_range(b->engine, 0, len, 0, &spans);
    res.syntax_status = spans.status;
    res.syntax_state = spans.state;
    res.syntax_reason = spans.reason;
    res.parse_ms = spans.parse_ms;
    res.query_ms = spans.query_ms;
    res.normalize_ms = spans.normalize_ms;
    res.root_has_error = trich_syntax_engine_root_has_error(b->engine);
    if (spans.status == TRICH_SYNTAX_STATUS_OK &&
        spans.state == TRICH_SYNTAX_STATE_OK) {
      if (map_engine_spans(job, &spans, &res) == 0) {
        res.poll_status = TRICH_HOST_POLL_READY;
        res.engine = "syntax";
        copy_str(res.reason, sizeof(res.reason), "ok");
        copy_str(res.error, sizeof(res.error), spans.error);
      } else {
        free(res.spans);
        res.spans = NULL;
        res.span_count = 0;
        res.poll_status = TRICH_HOST_POLL_FALLBACK;
        res.engine = "fallback";
        res.syntax_status = TRICH_SYNTAX_STATUS_INTERNAL;
        res.syntax_state = TRICH_SYNTAX_STATE_ERROR;
        res.syntax_reason = TRICH_SYNTAX_REASON_NONE;
        copy_str(res.reason, sizeof(res.reason), "internal_error");
        copy_str(res.error, sizeof(res.error),
                 "span mapping invariant failed");
      }
    } else {
      res.poll_status = TRICH_HOST_POLL_FALLBACK;
      res.engine = "fallback";
      if (spans.reason != TRICH_SYNTAX_REASON_NONE)
        copy_str(res.reason, sizeof(res.reason),
                 trich_syntax_reason_name(spans.reason));
      else
        copy_str(res.reason, sizeof(res.reason),
                 trich_syntax_status_name(spans.status));
      copy_str(res.error, sizeof(res.error), spans.error);
    }
    trich_syntax_spans_free(&spans);
  } else {
    res.syntax_status = set_status;
    res.syntax_state = trich_syntax_engine_last_state(b->engine);
    res.syntax_reason = trich_syntax_engine_last_reason(b->engine);
    res.root_has_error = trich_syntax_engine_root_has_error(b->engine);
    res.poll_status = TRICH_HOST_POLL_FALLBACK;
    res.engine = "fallback";
    if (res.syntax_reason != TRICH_SYNTAX_REASON_NONE)
      copy_str(res.reason, sizeof(res.reason),
               trich_syntax_reason_name(res.syntax_reason));
    else
      copy_str(res.reason, sizeof(res.reason),
               trich_syntax_status_name(set_status));
    copy_str(res.error, sizeof(res.error),
             trich_syntax_engine_last_error(b->engine));
    res.parse_ms = now_ms() - t0;
  }
  res.elapsed_ms = now_ms() - t0;
  return res;
}

/* ---- Lock-held state helpers ------------------------------------------- */

static void bridge_update_latest_locked(trich_host_bridge *b,
                                        const HostMeta *meta, uint64_t seq) {
  b->latest = *meta;
  b->latest.seq = seq;
  b->has_latest = 1;
}

static void bridge_publish_ready_locked(trich_host_bridge *b,
                                        trich_host_result *res) {
  trich_host_result_free(&b->ready);
  b->ready = *res;
  trich_host_result_init(res);
  b->has_ready = 1;
  b->completed_seq = b->latest.seq;
  b->completions++;
  b->cache.valid = 0;
  trich_host_result_free(&b->cache.result);
  /* Cache only successful READY results; transient FALLBACK (cancel/timeout)
   * must not poison a later retry of the same revision/content. */
  if (b->ready.poll_status == TRICH_HOST_POLL_READY &&
      result_clone(&b->cache.result, &b->ready) == 0) {
    b->cache.key = b->latest;
    b->cache.key.seq = 0;
    b->cache.result.cache_hit = 0;
    b->cache.result.request_seq = 0;
    b->cache.valid = 1;
  }
}

static void bridge_cancel_pending_locked(trich_host_bridge *b) {
  if (b->has_desired) {
    host_job_free(&b->desired);
    b->has_desired = 0;
  }
}

static int bridge_install_precheck_fallback(trich_host_bridge *b,
                                            const RequestPlan *plan) {
  HostMeta meta = plan->meta;
  uint64_t seq;
  int superseded;
  trich_host_result res;

  pthread_mutex_lock(&b->mu);
  seq = ++b->next_seq;
  meta.seq = seq;
  superseded = (b->has_desired || b->worker_running || b->sync_busy);
  bridge_update_latest_locked(b, &meta, seq);
  if (b->has_ready) {
    trich_host_result_free(&b->ready);
    b->has_ready = 0;
  }
  bridge_cancel_pending_locked(b);
  if (b->worker_running || b->sync_busy) {
    atomic_store_explicit(&b->cancel_flag, 1, memory_order_relaxed);
  }
  if (superseded) b->coalesced++;
  b->requests++;
  result_make_precheck_fallback(&res, &meta, plan->fallback_sreason,
                                plan->fallback_reason, plan->fallback_error);
  bridge_publish_ready_locked(b, &res);
  pthread_cond_broadcast(&b->cv);
  pthread_mutex_unlock(&b->mu);
  return 0;
}

static void *bridge_worker_main(void *arg) {
  trich_host_bridge *b = arg;

  for (;;) {
    HostJob job;
    trich_host_config cfg_snap;
    int have = 0;

    memset(&job, 0, sizeof(job));
    pthread_mutex_lock(&b->mu);
    while (!b->quit && !(b->has_desired && !b->sync_busy))
      pthread_cond_wait(&b->cv, &b->mu);
    if (b->quit) {
      pthread_mutex_unlock(&b->mu);
      break;
    }
    if (b->has_desired && !b->sync_busy) {
      job = b->desired;
      memset(&b->desired, 0, sizeof(b->desired));
      b->has_desired = 0;
      b->worker_running = 1;
      b->running_seq = job.meta.seq;
      atomic_store_explicit(&b->cancel_flag, 0, memory_order_relaxed);
      cfg_snap = b->cfg;
      have = 1;
    }
    pthread_mutex_unlock(&b->mu);
    if (!have) continue;

    {
      uint64_t job_seq = job.meta.seq;
      trich_host_result res = run_job(b, &job, &cfg_snap);

      host_job_free(&job);
      pthread_mutex_lock(&b->mu);
      b->worker_running = 0;
      b->running_seq = 0;
      if (b->has_latest && job_seq == b->latest.seq) {
        /* Result metadata already carries doc_key/revision/range. */
        bridge_publish_ready_locked(b, &res);
      } else {
        b->stale_dropped++;
        trich_host_result_free(&res);
      }
      pthread_cond_broadcast(&b->cv);
      pthread_mutex_unlock(&b->mu);
    }
  }
  return NULL;
}

/* ---- Public lifecycle/config ------------------------------------------- */

trich_host_bridge *trich_host_new(const trich_host_config *config) {
  trich_host_bridge *b = calloc(1, sizeof(*b));

  if (!b) return NULL;
  if (config) b->cfg = *config;
  else trich_host_config_init(&b->cfg);
  atomic_init(&b->cancel_flag, 0);
  if (pthread_mutex_init(&b->mu, NULL) != 0) {
    free(b);
    return NULL;
  }
  if (pthread_cond_init(&b->cv, NULL) != 0) {
    pthread_mutex_destroy(&b->mu);
    free(b);
    return NULL;
  }
  b->engine = trich_syntax_engine_new(NULL);
  if (!b->engine) {
    pthread_cond_destroy(&b->cv);
    pthread_mutex_destroy(&b->mu);
    free(b);
    return NULL;
  }
  trich_syntax_engine_set_external_cancel(b->engine, &b->cancel_flag);
  trich_host_result_init(&b->ready);
  trich_host_result_init(&b->cache.result);
  if (pthread_create(&b->thread, NULL, bridge_worker_main, b) != 0) {
    trich_syntax_engine_free(b->engine);
    pthread_cond_destroy(&b->cv);
    pthread_mutex_destroy(&b->mu);
    free(b);
    return NULL;
  }
  return b;
}

void trich_host_free(trich_host_bridge *b) {
  if (!b) return;
  pthread_mutex_lock(&b->mu);
  b->quit = 1;
  atomic_store_explicit(&b->cancel_flag, 1, memory_order_relaxed);
  bridge_cancel_pending_locked(b);
  pthread_cond_broadcast(&b->cv);
  pthread_mutex_unlock(&b->mu);
  pthread_join(b->thread, NULL);
  host_job_free(&b->desired);
  trich_host_result_free(&b->ready);
  trich_host_result_free(&b->cache.result);
  trich_syntax_engine_free(b->engine);
  pthread_cond_destroy(&b->cv);
  pthread_mutex_destroy(&b->mu);
  free(b);
}

int trich_host_set_config(trich_host_bridge *b,
                         const trich_host_config *config) {
  if (!b || !config) return -1;
  pthread_mutex_lock(&b->mu);
  b->cfg = *config;
  b->cache.valid = 0;
  trich_host_result_free(&b->cache.result);
  pthread_mutex_unlock(&b->mu);
  return 0;
}

/* ---- Request / poll / take / cancel / wait / status -------------------- */

int trich_host_submit(trich_host_bridge *b, const trich_host_request *req) {
  trich_host_config cfg;
  RequestPlan plan;
  HostJob job;
  int ar;
  uint64_t seq;
  int superseded;
  int do_sync;
  HostMeta meta;

  if (!b) return -1;
  pthread_mutex_lock(&b->mu);
  cfg = b->cfg;
  pthread_mutex_unlock(&b->mu);

  ar = analyze_request(&cfg, req, &plan);
  if (ar < 0) return -1;
  if (ar == 1) return bridge_install_precheck_fallback(b, &plan);

  /* Cache lookup before copying/parsing. */
  pthread_mutex_lock(&b->mu);
  if (b->cache.valid && meta_same_key(&b->cache.key, &plan.meta)) {
    trich_host_result res;

    seq = ++b->next_seq;
    meta = plan.meta;
    meta.seq = seq;
    superseded = (b->has_desired || b->worker_running || b->sync_busy);
    bridge_update_latest_locked(b, &meta, seq);
    if (b->has_ready) {
      trich_host_result_free(&b->ready);
      b->has_ready = 0;
    }
    bridge_cancel_pending_locked(b);
    if (b->worker_running || b->sync_busy) {
      atomic_store_explicit(&b->cancel_flag, 1, memory_order_relaxed);
    }
    if (superseded) b->coalesced++;
    b->requests++;
    if (result_clone(&res, &b->cache.result) == 0) {
      res.request_seq = seq;
      res.cache_hit = 1;
      bridge_publish_ready_locked(b, &res);
      /* Publishing refreshed the cache from the same data; keep hit flag on
       * the caller-visible copy only. */
      b->cache.result.cache_hit = 0;
    } else {
      result_make_precheck_fallback(&res, &meta, TRICH_SYNTAX_REASON_NONE,
                                    "no_memory", "out of memory cloning cache");
      bridge_publish_ready_locked(b, &res);
    }
    b->cache_hits++;
    pthread_cond_broadcast(&b->cv);
    pthread_mutex_unlock(&b->mu);
    return 0;
  }
  if (!cfg.coalesce_latest &&
      (b->has_desired || b->worker_running || b->sync_busy)) {
    pthread_mutex_unlock(&b->mu);
    return -1;
  }
  pthread_mutex_unlock(&b->mu);

  if (job_build(&plan, req, &job) != 0) return -1;

  pthread_mutex_lock(&b->mu);
  seq = ++b->next_seq;
  job.meta.seq = seq;
  meta = plan.meta;
  meta.seq = seq;
  superseded = (b->has_desired || b->worker_running || b->sync_busy);
  bridge_update_latest_locked(b, &meta, seq);
  if (b->has_ready) {
    trich_host_result_free(&b->ready);
    b->has_ready = 0;
  }
  bridge_cancel_pending_locked(b);
  if (b->worker_running || b->sync_busy) {
    atomic_store_explicit(&b->cancel_flag, 1, memory_order_relaxed);
  }
  if (superseded) b->coalesced++;
  b->requests++;

  do_sync = (plan.meta.snippet_bytes <= (size_t)cfg.sync_max_bytes &&
             !b->worker_running && !b->sync_busy);
  if (do_sync) {
    trich_host_result res;

    b->sync_busy = 1;
    atomic_store_explicit(&b->cancel_flag, 0, memory_order_relaxed);
    pthread_mutex_unlock(&b->mu);

    res = run_job(b, &job, &cfg);
    host_job_free(&job);

    pthread_mutex_lock(&b->mu);
    b->sync_busy = 0;
    if (b->has_latest && seq == b->latest.seq) {
      bridge_publish_ready_locked(b, &res);
    } else {
      b->stale_dropped++;
      trich_host_result_free(&res);
    }
    pthread_cond_broadcast(&b->cv);
    pthread_mutex_unlock(&b->mu);
    return 0;
  }

  b->desired = job;
  memset(&job, 0, sizeof(job));
  b->has_desired = 1;
  pthread_cond_broadcast(&b->cv);
  pthread_mutex_unlock(&b->mu);
  return 0;
}

static trich_host_poll_status bridge_poll_common(trich_host_bridge *b,
                                                const char *doc_key,
                                                uint64_t content_revision,
                                                uint32_t global_start_line,
                                                uint32_t global_end_line,
                                                int take,
                                                trich_host_result *out) {
  if (!out) return TRICH_HOST_POLL_ERROR;
  trich_host_result_free(out);
  if (!b || !doc_key) {
    trich_host_result_init(out);
    out->poll_status = TRICH_HOST_POLL_ERROR;
    out->engine = "none";
    copy_str(out->reason, sizeof(out->reason), "invalid_arg");
    return TRICH_HOST_POLL_ERROR;
  }
  trich_host_result_init(out);
  pthread_mutex_lock(&b->mu);
  if (!b->has_latest) {
    out->poll_status = TRICH_HOST_POLL_NONE;
    out->engine = "none";
    copy_str(out->reason, sizeof(out->reason), "none");
    pthread_mutex_unlock(&b->mu);
    return TRICH_HOST_POLL_NONE;
  }
  if (strcmp(doc_key, b->latest.doc_key) != 0 ||
      content_revision != b->latest.content_revision ||
      global_start_line != b->latest.global_start_line ||
      global_end_line != b->latest.global_end_line) {
    out->poll_status = TRICH_HOST_POLL_STALE;
    out->stale = 1;
    out->engine = "none";
    copy_str(out->doc_key, sizeof(out->doc_key), doc_key);
    out->request_seq = b->latest.seq;
    out->content_revision = content_revision;
    out->global_start_line = global_start_line;
    out->global_end_line = global_end_line;
    out->language = b->latest.lang;
    out->syntax_status = TRICH_SYNTAX_STATUS_STALE_REVISION;
    out->syntax_reason = TRICH_SYNTAX_REASON_REVISION_MISMATCH;
    copy_str(out->reason, sizeof(out->reason), "stale");
    copy_str(out->error, sizeof(out->error),
             "doc_key/revision/global range mismatch with latest request");
    pthread_mutex_unlock(&b->mu);
    return TRICH_HOST_POLL_STALE;
  }
  if (b->has_ready) {
    trich_host_poll_status st = b->ready.poll_status;

    if (result_clone(out, &b->ready) != 0) {
      trich_host_result_free(out);
      trich_host_result_init(out);
      out->poll_status = TRICH_HOST_POLL_ERROR;
      out->engine = "none";
      copy_str(out->reason, sizeof(out->reason), "no_memory");
      copy_str(out->error, sizeof(out->error), "out of memory copying result");
      pthread_mutex_unlock(&b->mu);
      return TRICH_HOST_POLL_ERROR;
    }
    out->poll_status = st;
    if (take) {
      trich_host_result_free(&b->ready);
      b->has_ready = 0;
    }
    pthread_mutex_unlock(&b->mu);
    return st;
  }
  {
    int busy = b->has_desired || b->sync_busy ||
               (b->worker_running && b->running_seq == b->latest.seq);

    if (busy) {
      out->poll_status = TRICH_HOST_POLL_PENDING;
      out->engine = "syntax";
      copy_str(out->doc_key, sizeof(out->doc_key), b->latest.doc_key);
      out->request_seq = b->latest.seq;
      out->content_revision = b->latest.content_revision;
      out->global_start_line = b->latest.global_start_line;
      out->global_end_line = b->latest.global_end_line;
      out->snippet_lines = b->latest.snippet_lines;
      out->snippet_bytes = b->latest.snippet_bytes;
      out->full_doc = b->latest.full_doc;
      out->language = b->latest.lang;
      out->stale = 0;
      out->cache_hit = 0;
      copy_str(out->reason, sizeof(out->reason), "pending");
      pthread_mutex_unlock(&b->mu);
      return TRICH_HOST_POLL_PENDING;
    }
  }
  out->poll_status = TRICH_HOST_POLL_NONE;
  out->engine = "none";
  copy_str(out->doc_key, sizeof(out->doc_key), b->latest.doc_key);
  out->request_seq = b->latest.seq;
  out->content_revision = b->latest.content_revision;
  out->global_start_line = b->latest.global_start_line;
  out->global_end_line = b->latest.global_end_line;
  copy_str(out->reason, sizeof(out->reason), "none");
  pthread_mutex_unlock(&b->mu);
  return TRICH_HOST_POLL_NONE;
}

trich_host_poll_status trich_host_poll(trich_host_bridge *b, const char *doc_key,
                                     uint64_t content_revision,
                                     uint32_t global_start_line,
                                     uint32_t global_end_line,
                                     trich_host_result *out) {
  return bridge_poll_common(b, doc_key, content_revision, global_start_line,
                            global_end_line, 0, out);
}

trich_host_poll_status trich_host_take(trich_host_bridge *b, const char *doc_key,
                                     uint64_t content_revision,
                                     uint32_t global_start_line,
                                     uint32_t global_end_line,
                                     trich_host_result *out) {
  return bridge_poll_common(b, doc_key, content_revision, global_start_line,
                            global_end_line, 1, out);
}

int trich_host_cancel(trich_host_bridge *b) {
  if (!b) return -1;
  pthread_mutex_lock(&b->mu);
  if (!b->has_latest) {
    pthread_mutex_unlock(&b->mu);
    return 0;
  }
  b->cancels++;
  if (b->has_desired) {
    /* Latest is queued, not started: answer with an immediate cancelled
     * fallback and cancel any older in-flight job as well. */
    bridge_cancel_pending_locked(b);
    if (b->worker_running && b->running_seq != b->latest.seq) {
      atomic_store_explicit(&b->cancel_flag, 1, memory_order_relaxed);
    }
    {
      trich_host_result res;

      result_make_cancelled(&res, &b->latest);
      bridge_publish_ready_locked(b, &res);
    }
    pthread_cond_broadcast(&b->cv);
  } else if ((b->worker_running && b->running_seq == b->latest.seq) ||
             b->sync_busy) {
    atomic_store_explicit(&b->cancel_flag, 1, memory_order_relaxed);
  }
  pthread_mutex_unlock(&b->mu);
  return 0;
}

int trich_host_wait(trich_host_bridge *b, uint32_t timeout_ms) {
  struct timespec ts;
  int ret = 0;

  if (!b) return -1;
  clock_gettime(CLOCK_REALTIME, &ts);
  ts.tv_sec += timeout_ms / 1000u;
  ts.tv_nsec += (long)(timeout_ms % 1000u) * 1000000L;
  if (ts.tv_nsec >= 1000000000L) {
    ts.tv_sec++;
    ts.tv_nsec -= 1000000000L;
  }
  pthread_mutex_lock(&b->mu);
  if (!b->has_latest) {
    pthread_mutex_unlock(&b->mu);
    return -1;
  }
  while (!b->has_ready) {
    if (!(b->has_desired || b->worker_running || b->sync_busy)) {
      pthread_mutex_unlock(&b->mu);
      return -1;
    }
    if (pthread_cond_timedwait(&b->cv, &b->mu, &ts) == ETIMEDOUT) {
      ret = b->has_ready ? 0 : 1;
      break;
    }
  }
  if (b->has_ready) ret = 0;
  pthread_mutex_unlock(&b->mu);
  return ret;
}

void trich_host_get_status(const trich_host_bridge *bridge,
                          trich_host_status *status) {
  trich_host_bridge *b = (trich_host_bridge *)bridge;

  if (!status) return;
  memset(status, 0, sizeof(*status));
  copy_str(status->engine, sizeof(status->engine), "none");
  copy_str(status->state, sizeof(status->state), "none");
  copy_str(status->parser_state, sizeof(status->parser_state), "none");
  copy_str(status->reason, sizeof(status->reason), "none");
  if (!b) return;
  pthread_mutex_lock(&b->mu);
  status->requests = b->requests;
  status->completions = b->completions;
  status->coalesced = b->coalesced;
  status->stale_dropped_count = b->stale_dropped;
  status->stale_dropped = b->stale_dropped > 0 ? 1 : 0;
  status->cache_hits = b->cache_hits;
  status->cancels = b->cancels;
  status->worker_busy = (b->worker_running || b->sync_busy) ? 1 : 0;
  status->completed_seq = b->completed_seq;
  if (b->has_latest) {
    copy_str(status->doc_key, sizeof(status->doc_key), b->latest.doc_key);
    status->request_seq = b->latest.seq;
    status->content_revision = b->latest.content_revision;
    status->global_start_line = b->latest.global_start_line;
    status->global_end_line = b->latest.global_end_line;
    status->window_lines = b->latest.snippet_lines;
    status->window_bytes = b->latest.snippet_bytes;
    status->full_doc = b->latest.full_doc;
    status->language = b->latest.lang;
  }
  if (b->has_ready) {
    const trich_host_result *r = &b->ready;
    int is_ready = r->poll_status == TRICH_HOST_POLL_READY;

    copy_str(status->engine, sizeof(status->engine),
             r->engine ? r->engine : "none");
    copy_str(status->state, sizeof(status->state),
             is_ready ? "ready" : (r->poll_status == TRICH_HOST_POLL_FALLBACK
                                       ? "fallback" : "ready"));
    copy_str(status->parser_state, sizeof(status->parser_state),
             is_ready ? trich_syntax_state_name(r->syntax_state) : "fallback");
    status->syntax_status = r->syntax_status;
    status->syntax_state = r->syntax_state;
    status->syntax_reason = r->syntax_reason;
    copy_str(status->reason, sizeof(status->reason), r->reason);
    copy_str(status->error, sizeof(status->error), r->error);
    status->span_count = r->span_count;
    status->elapsed_ms = r->elapsed_ms;
    status->parse_ms = r->parse_ms;
    status->query_ms = r->query_ms;
    status->normalize_ms = r->normalize_ms;
    status->cache_hit = r->cache_hit;
    status->ready = is_ready ? 1 : 0;
    status->has_result = 1;
    status->pending = 0;
    status->running = 0;
  } else if (b->has_latest) {
    int running = (b->worker_running && b->running_seq == b->latest.seq) ? 1 : 0;
    int pending = (b->has_desired || b->sync_busy || running) ? 1 : 0;

    status->pending = pending;
    status->running = running || b->sync_busy;
    copy_str(status->engine, sizeof(status->engine),
             pending ? "syntax" : "none");
    copy_str(status->state, sizeof(status->state),
             pending ? (running || b->sync_busy ? "running" : "pending") : "none");
    copy_str(status->parser_state, sizeof(status->parser_state),
             pending ? "pending" : "none");
    copy_str(status->reason, sizeof(status->reason),
             pending ? "pending" : "none");
    status->has_result = 0;
  }
  pthread_mutex_unlock(&b->mu);
}
