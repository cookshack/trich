#define _GNU_SOURCE
/* Bounded wait for service request responses (legacy 1MiB full views can
 * take ~1-2s under load; 10s bounds slow-view starvation without hanging). */
#define SERVICE_CLIENT_WAIT_MS 10000

#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#include "service-client.h"

/* Host active-pane helper (defined in host_prompts.c, declared in
 * host_internal.h); service-client.c is client-only and includes only
 * service-client.h, so give the compiler the matching prototype here to
 * avoid an implicit-int declaration truncating the returned pointer. */
const ServicePane *service_active_pane(const ServiceView *v);

/* Client-side caps for negotiated windowed entries (hostile/broken server
 * payloads must not turn into unbounded allocations). */
#define SERVICE_CLIENT_MAX_WINDOW_LINES 512
#define SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES 16384
#define SERVICE_CLIENT_MAX_WINDOW_BYTES (256 * 1024)

/* M7-T22 response-line/array sanity bounds: documented client-side guard
 * against hostile/broken servers allocating unbounded memory while allowing
 * multi-MB legacy conflict responses (canonical state/frame strings). */
#define SERVICE_CLIENT_MAX_RESPONSE_LINE (64u * 1024u * 1024u)
#define SERVICE_CLIENT_MAX_ARRAY_ITEMS (1 << 20)
#define SERVICE_CLIENT_RANGE_CACHE_CAP 6
#define SERVICE_CLIENT_MAX_CAP_LIST 256
#define SERVICE_CLIENT_MAX_ASYNC 16
#define SERVICE_CLIENT_MAX_ASYNC_RESULTS 8
#define SERVICE_CLIENT_MAX_TRACKED 64
#define SERVICE_CLIENT_SEARCH_TEXT_CAP 8192
#define SERVICE_CLIENT_SEARCH_PATH_CAP 4096
#define SERVICE_CLIENT_ASYNC_SEARCH 1
#define SERVICE_CLIENT_ASYNC_MAN 2
#define SERVICE_CLIENT_ASYNC_VC 3
#define SERVICE_CLIENT_ASYNC_SYMBOL 4
#define SERVICE_CLIENT_ASYNC_SYMBOL_CANCEL 5
#define SERVICE_CLIENT_ASYNC_DOCKER 6
#define SERVICE_CLIENT_MAX_SYMBOL_RESULTS 16

/* ---------- minimal JSON parser (responses/views) ---------- */

enum { J_NULL, J_BOOL, J_NUM, J_STR, J_ARR, J_OBJ };

typedef struct JVal {
  int kind;
  int b;
  long long inum;
  double dnum;
  char *str;
  size_t slen;
  char **keys;
  struct JVal **items;
  int len;
  int cap;
} JVal;

typedef struct {
  const char *s;
  size_t len;
  size_t pos;
  int depth;
} JParser;

static void jval_free(JVal *v) {
  int i;

  if (!v)
    return;
  if (v->kind == J_ARR) {
    for (i = 0; i < v->len; i++)
      jval_free(v->items[i]);
    free(v->items);
  }
  else if (v->kind == J_OBJ) {
    for (i = 0; i < v->len; i++) {
      free(v->keys[i]);
      jval_free(v->items[i]);
    }
    free(v->keys);
    free(v->items);
  }
  free(v->str);
  free(v);
}

static void jskip(JParser *p) {
  while (p->pos < p->len &&
         (p->s[p->pos] == ' ' || p->s[p->pos] == '\n' ||
          p->s[p->pos] == '\r' || p->s[p->pos] == '\t'))
    p->pos++;
}

static void utf8_append(char *out, size_t *n, unsigned int cp) {
  if (cp <= 0x7f)
    out[( *n )++] = (char)cp;
  else if (cp <= 0x7ff) {
    out[( *n )++] = (char)(0xc0 | (cp >> 6));
    out[( *n )++] = (char)(0x80 | (cp & 0x3f));
  }
  else if (cp <= 0xffff) {
    out[( *n )++] = (char)(0xe0 | (cp >> 12));
    out[( *n )++] = (char)(0x80 | ((cp >> 6) & 0x3f));
    out[( *n )++] = (char)(0x80 | (cp & 0x3f));
  }
  else {
    out[( *n )++] = (char)(0xf0 | (cp >> 18));
    out[( *n )++] = (char)(0x80 | ((cp >> 12) & 0x3f));
    out[( *n )++] = (char)(0x80 | ((cp >> 6) & 0x3f));
    out[( *n )++] = (char)(0x80 | (cp & 0x3f));
  }
}

static int hexval(int ch) {
  if (ch >= '0' && ch <= '9')
    return ch - '0';
  if (ch >= 'a' && ch <= 'f')
    return ch - 'a' + 10;
  if (ch >= 'A' && ch <= 'F')
    return ch - 'A' + 10;
  return -1;
}

static char *parse_string_raw(JParser *p, size_t *out_len) {
  size_t cap = 64;
  size_t n = 0;
  char *out;

  if (p->pos >= p->len || p->s[p->pos] != '"')
    return NULL;
  p->pos++;
  out = malloc(cap + 8);
  if (!out)
    return NULL;
  while (p->pos < p->len) {
    unsigned char ch = (unsigned char)p->s[p->pos++];

    if (ch == '"') {
      out[n] = '\0';
      if (out_len)
        *out_len = n;
      return out;
    }
    if (n + 8 > cap) {
      char *next;

      cap *= 2;
      next = realloc(out, cap + 8);
      if (!next) {
        free(out);
        return NULL;
      }
      out = next;
    }
    if (ch == '\\') {
      unsigned int cp = 0;

      if (p->pos >= p->len)
        break;
      ch = (unsigned char)p->s[p->pos++];
      switch (ch) {
      case '"': out[n++] = '"'; break;
      case '\\': out[n++] = '\\'; break;
      case '/': out[n++] = '/'; break;
      case 'b': out[n++] = '\b'; break;
      case 'f': out[n++] = '\f'; break;
      case 'n': out[n++] = '\n'; break;
      case 'r': out[n++] = '\r'; break;
      case 't': out[n++] = '\t'; break;
      case 'u': {
        int k;
        int hi = 0;

        for (k = 0; k < 4; k++) {
          int hv;

          if (p->pos >= p->len || (hv = hexval((unsigned char)p->s[p->pos])) < 0) {
            free(out);
            return NULL;
          }
          hi = hi * 16 + hv;
          p->pos++;
        }
        cp = (unsigned int)hi;
        if (cp >= 0xd800 && cp <= 0xdbff && p->pos + 6 <= p->len &&
            p->s[p->pos] == '\\' && p->s[p->pos + 1] == 'u') {
          int lo = 0;

          p->pos += 2;
          for (k = 0; k < 4; k++) {
            int hv = hexval((unsigned char)p->s[p->pos]);

            if (hv < 0) {
              free(out);
              return NULL;
            }
            lo = lo * 16 + hv;
            p->pos++;
          }
          if (lo >= 0xdc00 && lo <= 0xdfff)
            cp = 0x10000 + ((cp - 0xd800) << 10) + (unsigned int)(lo - 0xdc00);
        }
        utf8_append(out, &n, cp);
        break;
      }
      default:
        free(out);
        return NULL;
      }
    }
    else {
      out[n++] = (char)ch;
    }
  }
  free(out);
  return NULL;
}

static JVal *parse_value(JParser *p);

static JVal *jnew(int kind) {
  JVal *v = calloc(1, sizeof(*v));

  if (v)
    v->kind = kind;
  return v;
}

static int arr_push(JVal *v, JVal *item) {
  if (v->len >= v->cap) {
    int cap = v->cap > 0 ? v->cap * 2 : 8;
    JVal **next = realloc(v->items, sizeof(JVal *) * (size_t)cap);

    if (!next)
      return -1;
    v->items = next;
    v->cap = cap;
  }
  v->items[v->len++] = item;
  return 0;
}

static int obj_push(JVal *v, char *key, JVal *item) {
  if (v->len >= v->cap) {
    int cap = v->cap > 0 ? v->cap * 2 : 8;
    char **next_k = realloc(v->keys, sizeof(char *) * (size_t)cap);
    JVal **next_i;

    if (!next_k)
      return -1;
    v->keys = next_k;
    next_i = realloc(v->items, sizeof(JVal *) * (size_t)cap);
    if (!next_i)
      return -1;
    v->items = next_i;
    v->cap = cap;
  }
  v->keys[v->len] = key;
  v->items[v->len] = item;
  v->len++;
  return 0;
}

static JVal *parse_value(JParser *p) {
  JVal *v;

  jskip(p);
  if (p->pos >= p->len || p->depth > 64)
    return NULL;
  p->depth++;
  if (p->s[p->pos] == '{') {
    p->pos++;
    v = jnew(J_OBJ);
    if (!v)
      return NULL;
    jskip(p);
    if (p->pos < p->len && p->s[p->pos] == '}') {
      p->pos++;
      p->depth--;
      return v;
    }
    for (;;) {
      char *key;
      JVal *item;

      if (v->len >= SERVICE_CLIENT_MAX_ARRAY_ITEMS)
        goto fail;
      jskip(p);
      key = parse_string_raw(p, NULL);
      if (!key)
        goto fail;
      jskip(p);
      if (p->pos >= p->len || p->s[p->pos] != ':') {
        free(key);
        goto fail;
      }
      p->pos++;
      item = parse_value(p);
      if (!item) {
        free(key);
        goto fail;
      }
      if (obj_push(v, key, item) != 0) {
        free(key);
        jval_free(item);
        goto fail;
      }
      jskip(p);
      if (p->pos < p->len && p->s[p->pos] == ',') {
        p->pos++;
        continue;
      }
      if (p->pos < p->len && p->s[p->pos] == '}') {
        p->pos++;
        break;
      }
      goto fail;
    }
  }
  else if (p->s[p->pos] == '[') {
    p->pos++;
    v = jnew(J_ARR);
    if (!v)
      return NULL;
    jskip(p);
    if (p->pos < p->len && p->s[p->pos] == ']') {
      p->pos++;
      p->depth--;
      return v;
    }
    for (;;) {
      JVal *item;

      if (v->len >= SERVICE_CLIENT_MAX_ARRAY_ITEMS)
        goto fail;
      item = parse_value(p);
      if (!item)
        goto fail;
      if (arr_push(v, item) != 0) {
        jval_free(item);
        goto fail;
      }
      jskip(p);
      if (p->pos < p->len && p->s[p->pos] == ',') {
        p->pos++;
        continue;
      }
      if (p->pos < p->len && p->s[p->pos] == ']') {
        p->pos++;
        break;
      }
      goto fail;
    }
  }
  else if (p->s[p->pos] == '"') {
    size_t slen = 0;
    char *str = parse_string_raw(p, &slen);

    if (!str)
      return NULL;
    v = jnew(J_STR);
    if (!v) {
      free(str);
      return NULL;
    }
    v->str = str;
    v->slen = slen;
  }
  else if (p->len - p->pos >= 4 && strncmp(p->s + p->pos, "true", 4) == 0) {
    v = jnew(J_BOOL);
    p->pos += 4;
    if (v)
      v->b = 1;
  }
  else if (p->len - p->pos >= 5 && strncmp(p->s + p->pos, "false", 5) == 0) {
    v = jnew(J_BOOL);
    p->pos += 5;
  }
  else if (p->len - p->pos >= 4 && strncmp(p->s + p->pos, "null", 4) == 0) {
    v = jnew(J_NULL);
    p->pos += 4;
  }
  else if (p->s[p->pos] == '-' || isdigit((unsigned char)p->s[p->pos])) {
    size_t start = p->pos;
    char *end = NULL;
    char tmp[128];
    size_t n = 0;
    int is_float = 0;

    if (p->s[p->pos] == '-')
      p->pos++;
    while (p->pos < p->len && isdigit((unsigned char)p->s[p->pos]))
      p->pos++;
    if (p->pos < p->len && p->s[p->pos] == '.') {
      is_float = 1;
      p->pos++;
      while (p->pos < p->len && isdigit((unsigned char)p->s[p->pos]))
        p->pos++;
    }
    if (p->pos < p->len && (p->s[p->pos] == 'e' || p->s[p->pos] == 'E')) {
      is_float = 1;
      p->pos++;
      if (p->pos < p->len && (p->s[p->pos] == '+' || p->s[p->pos] == '-'))
        p->pos++;
      while (p->pos < p->len && isdigit((unsigned char)p->s[p->pos]))
        p->pos++;
    }
    n = p->pos - start;
    if (n == 0 || n >= sizeof(tmp))
      return NULL;
    memcpy(tmp, p->s + start, n);
    tmp[n] = '\0';
    v = jnew(J_NUM);
    if (!v)
      return NULL;
    v->inum = strtoll(tmp, &end, 10);
    v->dnum = is_float ? strtod(tmp, &end) : (double)v->inum;
  }
  else {
    return NULL;
  }
  p->depth--;
  return v;
fail:
  p->depth--;
  jval_free(v);
  return NULL;
}

static JVal *json_parse(const char *s, size_t len) {
  JParser p;
  JVal *v;

  p.s = s;
  p.len = len;
  p.pos = 0;
  p.depth = 0;
  v = parse_value(&p);
  if (!v)
    return NULL;
  jskip(&p);
  if (p.pos != p.len) {
    jval_free(v);
    return NULL;
  }
  return v;
}

static const JVal *jget(const JVal *o, const char *key) {
  int i;

  if (!o || o->kind != J_OBJ)
    return NULL;
  for (i = 0; i < o->len; i++) {
    if (strcmp(o->keys[i], key) == 0)
      return o->items[i];
  }
  return NULL;
}

static const char *jstr(const JVal *o, const char *key) {
  const JVal *v = jget(o, key);

  if (!v || v->kind != J_STR)
    return NULL;
  return v->str;
}

static long long jint(const JVal *o, const char *key, long long dflt) {
  const JVal *v = jget(o, key);

  if (!v)
    return dflt;
  if (v->kind == J_NUM)
    return v->inum;
  if (v->kind == J_BOOL)
    return v->b;
  return dflt;
}

static int jbool(const JVal *o, const char *key, int dflt) {
  const JVal *v = jget(o, key);

  if (!v)
    return dflt;
  if (v->kind == J_BOOL || v->kind == J_NUM)
    return v->b != 0 || v->inum != 0;
  return dflt;
}

static double jnum(const JVal *o, const char *key, double dflt) {
  const JVal *v = jget(o, key);

  if (!v)
    return dflt;
  if (v->kind == J_NUM)
    return v->dnum;
  return dflt;
}

/* ---------- view model ---------- */

static char *xstrdup0(const char *s) {
  char *out;

  if (!s)
    s = "";
  out = strdup(s);
  return out ? out : NULL;
}

static char *xstrdup_cap(const char *s, size_t cap) {
  size_t n;
  char *out;

  if (!s)
    s = "";
  n = strlen(s);
  if (n > cap)
    n = cap;
  out = malloc(n + 1);
  if (!out)
    return NULL;
  memcpy(out, s, n);
  out[n] = '\0';
  return out;
}

static void question_clear(ServiceQuestion *q) {
  int i, j;

  if (!q)
    return;
  free(q->id);
  free(q->title);
  for (i = 0; i < q->n_fields; i++) {
    ServiceQuestionField *f = &q->fields[i];

    free(f->key);
    free(f->title);
    free(f->header);
    free(f->question);
    free(f->description);
    for (j = 0; j < f->n_options; j++) {
      free(f->options[j].value);
      free(f->options[j].label);
      free(f->options[j].description);
    }
    free(f->options);
  }
  free(q->fields);
  memset(q, 0, sizeof(*q));
}

static void parse_question(const JVal *o, ServiceQuestion *q) {
  const JVal *fields;
  int i;

  memset(q, 0, sizeof(*q));
  if (!o || o->kind != J_OBJ)
    return;
  q->id = xstrdup0(jstr(o, "id"));
  q->title = xstrdup0(jstr(o, "title"));
  fields = jget(o, "fields");
  if (!fields || fields->kind != J_ARR || fields->len <= 0)
    return;
  q->fields = calloc((size_t)fields->len, sizeof(ServiceQuestionField));
  if (!q->fields)
    return;
  q->n_fields = fields->len;
  for (i = 0; i < fields->len; i++) {
    const JVal *fo = fields->items[i];
    ServiceQuestionField *f = &q->fields[i];
    const JVal *opts;

    if (!fo || fo->kind != J_OBJ)
      continue;
    f->key = xstrdup0(jstr(fo, "key"));
    f->title = xstrdup0(jstr(fo, "title"));
    f->header = xstrdup0(jstr(fo, "header"));
    f->question = xstrdup0(jstr(fo, "question"));
    f->description = xstrdup0(jstr(fo, "description"));
    f->custom = jbool(fo, "custom", 0);
    f->multiple = jbool(fo, "multiple", 0);
    opts = jget(fo, "options");
    if (opts && opts->kind == J_ARR && opts->len > 0) {
      int j;

      f->options = calloc((size_t)opts->len, sizeof(ServiceQuestionOption));
      if (f->options) {
        f->n_options = opts->len;
        for (j = 0; j < opts->len; j++) {
          const JVal *oo = opts->items[j];
          ServiceQuestionOption *opt = &f->options[j];

          if (!oo || oo->kind != J_OBJ)
            continue;
          opt->value = xstrdup0(jstr(oo, "value"));
          opt->label = xstrdup0(jstr(oo, "label"));
          opt->description = xstrdup0(jstr(oo, "description"));
        }
      }
    }
  }
}

static void row_action_clear(ServiceRowAction *a) {
  free(a->op);
  free(a->label);
  free(a->path);
  free(a->session);
  free(a->request_id);
  free(a->form_id);
  free(a->decision);
}

static void row_clear(ServiceRow *r) {
  int i;

  free(r->id);
  free(r->kind);
  free(r->text);
  free(r->agent);
  free(r->model);
  free(r->variant);
  free(r->tool_details);
  free(r->code_lang);
  free(r->code_label);
  for (i = 0; i < r->n_cells; i++) {
    free(r->cells[i].text);
    free(r->cells[i].kind);
  }
  free(r->cells);
  for (i = 0; i < r->n_spans; i++)
    free(r->spans[i].style);
  free(r->spans);
  for (i = 0; i < r->n_links; i++) {
    free(r->links[i].href);
    free(r->links[i].kind);
    free(r->links[i].text);
  }
  free(r->links);
  for (i = 0; i < r->n_actions; i++)
    row_action_clear(&r->actions[i]);
  free(r->actions);
  free(r->action_op);
  free(r->action_label);
  free(r->action_open_path);
  free(r->action_focus_session);
}

static void process_detail_clear(ServiceProcessDetail *d) {
  int i;

  if (!d)
    return;
  free(d->row_id);
  free(d->comm);
  free(d->state);
  for (i = 0; i < d->n_children; i++) {
    free(d->children[i].id);
    free(d->children[i].comm);
    free(d->children[i].state);
  }
  free(d->children);
  free(d->trich_kind);
  free(d->trich_profile);
  free(d->trich_context);
  free(d->trich_container);
  free(d->trich_session);
  memset(d, 0, sizeof(*d));
}

static void processes_clear(ServiceProcesses *p) {
  int i;

  if (!p)
    return;
  free(p->kind);
  free(p->reason);
  free(p->summary_state);
  free(p->error);
  free(p->clock_time);
  free(p->per_cpu);
  free(p->command_mode);
  for (i = 0; i < p->n_columns; i++) {
    free(p->columns[i].key);
    free(p->columns[i].title);
    free(p->columns[i].align);
  }
  free(p->columns);
  for (i = 0; i < p->n_rows; i++) {
    free(p->rows[i].id);
    free(p->rows[i].user);
    free(p->rows[i].comm);
    free(p->rows[i].state);
    free(p->rows[i].cmdline);
    free(p->rows[i].trich_kind);
    free(p->rows[i].trich_profile);
    free(p->rows[i].trich_context);
    free(p->rows[i].trich_container);
    free(p->rows[i].trich_session);
  }
  free(p->rows);
  for (i = 0; i < p->n_attr_profiles; i++) {
    free(p->attr_profiles[i].profile);
    free(p->attr_profiles[i].context);
  }
  free(p->attr_profiles);
  free(p->sort_key);
  free(p->sort_dir);
  free(p->filter);
  free(p->cursor_row_id);
  free(p->selection_row_id);
  process_detail_clear(&p->detail);
  memset(p, 0, sizeof(*p));
}

static void markdown_clear(ServiceMarkdown *m) {
  int i;

  if (!m)
    return;
  free(m->source_path);
  free(m->source_name);
  free(m->line_scales);
  free(m->spans);
  for (i = 0; i < m->n_links; i++) {
    free(m->links[i].text);
    free(m->links[i].href);
    free(m->links[i].anchor);
  }
  free(m->links);
  for (i = 0; i < m->n_anchors; i++) {
    free(m->anchors[i].id);
    free(m->anchors[i].text);
  }
  free(m->anchors);
  for (i = 0; i < m->n_headings; i++) {
    free(m->headings[i].text);
    free(m->headings[i].anchor);
  }
  free(m->headings);
  free(m->code_blocks);
  memset(m, 0, sizeof(*m));
}

static void parse_markdown_obj(ServiceMarkdown *m, const JVal *mo) {
  const JVal *arr;
  int i;

  markdown_clear(m);
  if (!mo || mo->kind != J_OBJ)
    return;
  m->present = 1;
  m->source_path = xstrdup_cap(jstr(mo, "source_path"),
                               SERVICE_CLIENT_MARKDOWN_PATH_CAP);
  m->source_name = xstrdup_cap(jstr(mo, "source_name"),
                               SERVICE_CLIENT_MARKDOWN_NAME_CAP);
  snprintf(m->status, sizeof(m->status), "%.31s",
           jstr(mo, "status") ? jstr(mo, "status") : "");
  snprintf(m->reason, sizeof(m->reason), "%.63s",
           jstr(mo, "reason") ? jstr(mo, "reason") : "");
  m->read_only = jbool(mo, "read_only", 1);
  m->revision = (int)jint(mo, "revision", 0);
  m->line_count = (int)jint(mo, "line_count", 0);
  m->truncated = jbool(mo, "truncated", 0);
  m->truncated_lines = (int)jint(mo, "truncated_lines", 0);
  m->spans_truncated = jbool(mo, "spans_truncated", 0);
  m->links_truncated = jbool(mo, "links_truncated", 0);
  m->anchors_truncated = jbool(mo, "anchors_truncated", 0);
  arr = jget(mo, "line_scales");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n = arr->len;
    if (n > SERVICE_CLIENT_MAX_MARKDOWN_SCALES)
      n = SERVICE_CLIENT_MAX_MARKDOWN_SCALES;
    m->line_scales = calloc((size_t)n, sizeof(double));
    if (m->line_scales) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        double v = 1.0;
        if (it && it->kind == J_NUM)
          v = it->dnum;
        if (v < 1.0 || v > 4.0)
          v = 1.0;
        m->line_scales[i] = v;
        m->n_line_scales++;
      }
    }
  }
  arr = jget(mo, "spans");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n = arr->len;
    if (n > SERVICE_CLIENT_MAX_MARKDOWN_SPANS)
      n = SERVICE_CLIENT_MAX_MARKDOWN_SPANS;
    m->spans = calloc((size_t)n, sizeof(ServiceMarkdownSpan));
    if (m->spans) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceMarkdownSpan *sp = &m->spans[i];
        if (!it || it->kind != J_OBJ)
          continue;
        sp->line = (int)jint(it, "line", -1);
        sp->start = (int)jint(it, "start", 0);
        sp->end = (int)jint(it, "end", 0);
        if (sp->line < 0 || sp->start < 0 || sp->end <= sp->start)
          continue;
        snprintf(sp->style, sizeof(sp->style), "%.47s",
                 jstr(it, "style") ? jstr(it, "style") : "");
        m->n_spans++;
      }
    }
  }
  arr = jget(mo, "links");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n = arr->len;
    if (n > SERVICE_CLIENT_MAX_MARKDOWN_LINKS)
      n = SERVICE_CLIENT_MAX_MARKDOWN_LINKS;
    m->links = calloc((size_t)n, sizeof(ServiceMarkdownLink));
    if (m->links) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceMarkdownLink *ln = &m->links[m->n_links];
        if (!it || it->kind != J_OBJ)
          continue;
        ln->line = (int)jint(it, "line", -1);
        ln->start = (int)jint(it, "start", 0);
        ln->end = (int)jint(it, "end", 0);
        if (ln->line < 0 || ln->start < 0 || ln->end <= ln->start)
          continue;
        ln->text = xstrdup_cap(jstr(it, "text"), SERVICE_CLIENT_MARKDOWN_TEXT_CAP);
        ln->href = xstrdup_cap(jstr(it, "href"), SERVICE_CLIENT_MARKDOWN_HREF_CAP);
        snprintf(ln->kind, sizeof(ln->kind), "%.23s",
                 jstr(it, "kind") ? jstr(it, "kind") : "other");
        ln->anchor = xstrdup_cap(jstr(it, "anchor"),
                                 SERVICE_CLIENT_MARKDOWN_ANCHOR_CAP);
        m->n_links++;
      }
    }
  }
  arr = jget(mo, "anchors");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n = arr->len;
    if (n > SERVICE_CLIENT_MAX_MARKDOWN_ANCHORS)
      n = SERVICE_CLIENT_MAX_MARKDOWN_ANCHORS;
    m->anchors = calloc((size_t)n, sizeof(ServiceMarkdownAnchor));
    if (m->anchors) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceMarkdownAnchor *an = &m->anchors[m->n_anchors];
        if (!it || it->kind != J_OBJ)
          continue;
        an->id = xstrdup_cap(jstr(it, "id"), SERVICE_CLIENT_MARKDOWN_ANCHOR_CAP);
        an->line = (int)jint(it, "line", 0);
        an->level = (int)jint(it, "level", 1);
        an->text = xstrdup_cap(jstr(it, "text"), SERVICE_CLIENT_MARKDOWN_TEXT_CAP);
        m->n_anchors++;
      }
    }
  }
  arr = jget(mo, "headings");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n = arr->len;
    if (n > SERVICE_CLIENT_MAX_MARKDOWN_HEADINGS)
      n = SERVICE_CLIENT_MAX_MARKDOWN_HEADINGS;
    m->headings = calloc((size_t)n, sizeof(ServiceMarkdownHeading));
    if (m->headings) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceMarkdownHeading *hd = &m->headings[m->n_headings];
        if (!it || it->kind != J_OBJ)
          continue;
        hd->level = (int)jint(it, "level", 1);
        hd->line = (int)jint(it, "line", 0);
        hd->text = xstrdup_cap(jstr(it, "text"), SERVICE_CLIENT_MARKDOWN_TEXT_CAP);
        hd->anchor = xstrdup_cap(jstr(it, "anchor"),
                                 SERVICE_CLIENT_MARKDOWN_ANCHOR_CAP);
        m->n_headings++;
      }
    }
  }
  arr = jget(mo, "code_blocks");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n = arr->len;
    if (n > SERVICE_CLIENT_MAX_MARKDOWN_CODE_BLOCKS)
      n = SERVICE_CLIENT_MAX_MARKDOWN_CODE_BLOCKS;
    m->code_blocks = calloc((size_t)n, sizeof(ServiceMarkdownCodeBlock));
    if (m->code_blocks) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceMarkdownCodeBlock *cb = &m->code_blocks[m->n_code_blocks];
        if (!it || it->kind != J_OBJ)
          continue;
        cb->start_line = (int)jint(it, "start_line", 0);
        cb->end_line = (int)jint(it, "end_line", 0);
        if (cb->end_line < cb->start_line)
          continue;
        snprintf(cb->lang, sizeof(cb->lang), "%.39s",
                 jstr(it, "lang") ? jstr(it, "lang") : "");
        m->n_code_blocks++;
      }
    }
  }
}

static void entry_clear(ServiceViewEntry *e) {
  int i;

  free(e->id);
  free(e->kind);
  free(e->surface);
  free(e->title);
  for (i = 0; i < e->n_lines; i++)
    free(e->lines[i]);
  free(e->lines);
  free(e->text);
  free(e->first_line);
  free(e->buffer_name);
  free(e->session_id);
  free(e->container_ref);
  free(e->thinking);
  free(e->subagents_filter);
  free(e->buffer_id);
  free(e->parent_session_id);
  free(e->lane);
  free(e->lane_kind);
  free(e->status);
  free(e->agent);
  free(e->model);
  free(e->provider);
  free(e->variant);
  free(e->ext_title);
  free(e->reattach);
  free(e->error);
  free(e->retry_message);
  free(e->pending_permission);
  free(e->pending_question);
  free(e->pending_question_title);
  question_clear(&e->pending_question_data);
  for (i = 0; i < e->n_questions; i++)
    question_clear(&e->questions[i]);
  free(e->questions);
  free(e->prompt_last);
  free(e->current_dir);
  free(e->listing_path);
  free(e->listing_parent);
  free(e->listing_sort);
  free(e->listing_filter);
  free(e->listing_invalidation_mode);
  free(e->listing_selection_id);
  free(e->listing_selection_path);
  free(e->listing_selection_kind);
  free(e->listing_selection_name);
  for (i = 0; i < e->n_listing_marks; i++)
    free(e->listing_marks[i]);
  free(e->listing_marks);
  for (i = 0; i < e->n_listing_entry_items; i++) {
    ServiceListingEntry *le = &e->listing_entry_items[i];

    free(le->name);
    free(le->path);
    free(le->kind);
    free(le->user);
    free(le->group);
    free(le->link_target);
  }
  free(e->listing_entry_items);
  free(e->builtin_surface);
  free(e->builtin_mode);
  free(e->builtin_restore_policy);
  free(e->builtin_selected);
  free(e->builtin_draft);
  free(e->builtin_focus);
  free(e->builtin_agent);
  free(e->builtin_thinking);
  free(e->builtin_provider);
  free(e->builtin_model);
  free(e->builtin_variant);
  if (e->builtin_mounts) {
    int bmi;

    for (bmi = 0; bmi < e->n_builtin_mounts; bmi++)
      free(e->builtin_mounts[bmi]);
    free(e->builtin_mounts);
  }
  free(e->listing_header_icon);
  free(e->listing_header_path);
  for (i = 0; i < e->n_listing_header_segments; i++) {
    ServiceListingHeaderSegment *hs = &e->listing_header_segments[i];

    free(hs->label);
    free(hs->path);
    free(hs->kind);
  }
  free(e->listing_header_segments);
  free(e->output_kind);
  free(e->output_command);
  free(e->output_cwd);
  free(e->output_status);
  free(e->output_error);
  processes_clear(&e->processes);
  markdown_clear(&e->markdown);
  free(e->action_open_path);
  for (i = 0; i < e->n_rows; i++)
    row_clear(&e->rows[i]);
  free(e->rows);
  free(e->row_cursor_kind);
  free(e->row_cursor_row_id);
  free(e->selection_kind);
  free(e->selection_row_id);
  for (i = 0; i < e->n_selection_items; i++)
    free(e->selection_items[i]);
  free(e->selection_items);
}

static void pane_clear(ServicePane *p) {
  free(p->id);
  free(p->view);
}

static void split_clear(ServiceSplit *sp) {
  free(sp->path);
  free(sp->orientation);
}

static void view_clear(ServiceView *v) {
  int i;

  free(v->buffer_name);
  free(v->buffer_text);
  free(v->first_line);
  for (i = 0; i < v->n_visible; i++)
    free(v->visible_lines[i]);
  free(v->visible_lines);
  free(v->prompt_kind);
  free(v->prompt_text);
  free(v->echo);
  free(v->status);
  free(v->active_view);
  free(v->active_pane);
  free(v->focus);
  for (i = 0; i < v->n_entries; i++)
    entry_clear(&v->entries[i]);
  free(v->entries);
  for (i = 0; i < v->n_panes; i++)
    pane_clear(&v->panes[i]);
  free(v->panes);
  free(v->active_tab);
  free(v->context_id);
  for (i = 0; i < v->n_tabs; i++) {
    free(v->tabs[i].id);
    free(v->tabs[i].view);
    free(v->tabs[i].title);
    free(v->tabs[i].kind);
  }
  free(v->tabs);
  for (i = 0; i < v->n_splits; i++)
    split_clear(&v->splits[i]);
  free(v->splits);
  for (i = 0; i < v->n_attention; i++) {
    ServiceAttention *a = &v->attention[i];

    free(a->kind);
    free(a->id);
    free(a->session);
    free(a->view);
    free(a->action);
    free(a->message);
    free(a->title);
    free(a->row_id);
  }
  free(v->attention);
  for (i = 0; i < v->n_sessions; i++) {
    ServiceSession *s = &v->sessions[i];

    free(s->id);
    free(s->parent_id);
    free(s->lane);
    free(s->lane_kind);
    free(s->agent);
    free(s->model);
    free(s->provider);
    free(s->variant);
    free(s->title);
    free(s->first_message);
    free(s->last_message);
    free(s->status);
    free(s->last_turn);
    free(s->subagents_filter);
    free(s->view);
    free(s->adapter_id);
    free(s->buffer_id);
    free(s->work);
  }
  free(v->sessions);
  for (i = 0; i < v->n_history_sessions; i++) {
    ServiceSession *s = &v->history_sessions[i];

    free(s->id);
    free(s->parent_id);
    free(s->lane);
    free(s->lane_kind);
    free(s->agent);
    free(s->model);
    free(s->provider);
    free(s->variant);
    free(s->title);
    free(s->first_message);
    free(s->last_message);
    free(s->status);
    free(s->last_turn);
    free(s->subagents_filter);
    free(s->view);
    free(s->adapter_id);
    free(s->buffer_id);
  }
  free(v->history_sessions);
  for (i = 0; i < v->n_files; i++) {
    ServiceFile *f = &v->files[i];

    free(f->path);
    free(f->view);
  }
  free(v->files);
  for (i = 0; i < v->n_ring; i++)
    free(v->ring[i]);
  free(v->ring);
  memset(v, 0, sizeof(*v));
}

static char *dup_json_str(const JVal *o, const char *key) {
  return xstrdup0(jstr(o, key));
}

static void parse_layout_node(ServiceView *v, const JVal *node,
                              const char *path) {
  const char *kind;
  const JVal *x;

  if (!node || node->kind != J_OBJ)
    return;
  kind = jstr(node, "kind");
  if (kind && strcmp(kind, "split") == 0) {
    const JVal *ch = jget(node, "children");
    const JVal *rect = jget(node, "rect");
    const JVal *rv = jget(node, "ratio");
    const char *orient = jstr(node, "orientation");
    ServiceSplit *next_sp;
    ServiceSplit *sp;
    int i;
    int c0x = 0, c0y = 0, c0cols = 0, c0rows = 0;
    int has_child0 = 0;

    if (!path)
      path = "root";
    if (rect && rect->kind == J_OBJ) {
      ServiceSplit tmp;
      int c0_have_rect = 0;

      memset(&tmp, 0, sizeof(tmp));
      tmp.x = (int)jint(rect, "x", 0);
      tmp.y = (int)jint(rect, "y", 0);
      tmp.cols = (int)jint(rect, "cols", 0);
      tmp.rows = (int)jint(rect, "rows", 0);
      if (ch && ch->kind == J_ARR && ch->len >= 2 && ch->items[0] &&
          ch->items[0]->kind == J_OBJ) {
        const JVal *cr = jget(ch->items[0], "rect");

        if (cr && cr->kind == J_OBJ) {
          c0x = (int)jint(cr, "x", 0);
          c0y = (int)jint(cr, "y", 0);
          c0cols = (int)jint(cr, "cols", 0);
          c0rows = (int)jint(cr, "rows", 0);
          c0_have_rect = 1;
          has_child0 = 1;
        }
      }
      tmp.ratio = (rv && rv->kind == J_NUM) ? rv->dnum : 0.5;
      if (orient) {
        tmp.orientation = xstrdup0(orient);
        tmp.path = xstrdup0(path);
        if (tmp.orientation && tmp.path) {
          if (orient[0] == 'h') {
            if (c0_have_rect && c0rows > 0 && c0rows < tmp.rows)
              tmp.divider = c0y + c0rows;
            else
              tmp.divider = tmp.y + (int)(tmp.ratio * (double)tmp.rows + 0.5);
          }
          else {
            if (c0_have_rect && c0cols > 0 && c0cols < tmp.cols)
              tmp.divider = c0x + c0cols;
            else
              tmp.divider = tmp.x + (int)(tmp.ratio * (double)tmp.cols + 0.5);
          }
          next_sp = realloc(v->splits,
                            sizeof(ServiceSplit) * (size_t)(v->n_splits + 1));
          if (next_sp) {
            v->splits = next_sp;
            sp = &v->splits[v->n_splits];
            *sp = tmp;
            v->n_splits++;
          }
          else {
            free(tmp.orientation);
            free(tmp.path);
          }
        }
        else {
          free(tmp.orientation);
          free(tmp.path);
        }
      }
    }
    if (ch && ch->kind == J_ARR) {
      for (i = 0; i < ch->len && i < 64; i++) {
        char child_path[512];

        snprintf(child_path, sizeof(child_path), "%s.%d", path, i);
        parse_layout_node(v, ch->items[i], child_path);
      }
    }
    (void)c0x;
    (void)c0y;
    (void)has_child0;
    return;
  }
  if (kind && strcmp(kind, "pane") != 0)
    return;
  {
    ServicePane *p;
    ServicePane *next;
    const JVal *rect;
    const JVal *scroll;
    const JVal *viewport;

    next = realloc(v->panes, sizeof(ServicePane) * (size_t)(v->n_panes + 1));
    if (!next)
      return;
    v->panes = next;
    p = &v->panes[v->n_panes];
    memset(p, 0, sizeof(*p));
    v->n_panes++;
    p->id = dup_json_str(node, "id");
    p->view = dup_json_str(node, "view");
    rect = jget(node, "rect");
    if (rect && rect->kind == J_OBJ) {
      p->x = (int)jint(rect, "x", 0);
      p->y = (int)jint(rect, "y", 0);
      p->cols = (int)jint(rect, "cols", 0);
      p->rows = (int)jint(rect, "rows", 0);
    }
    scroll = jget(node, "scroll");
    if (scroll && scroll->kind == J_OBJ) {
      p->scroll_x = (int)jint(scroll, "x", 0);
      p->scroll_y = (int)jint(scroll, "y", 0);
    }
    p->modeline_rows = -1;
    p->content_rows = -1;
    viewport = jget(node, "viewport");
    if (viewport && viewport->kind == J_OBJ) {
      long long base_rows;
      long long mr;
      long long cr;

      p->viewport_cols = (int)jint(viewport, "cols", p->cols);
      p->viewport_rows = (int)jint(viewport, "rows", p->rows);
      p->first_line = (int)jint(viewport, "first_line", 0);
      p->bottom_inset = (int)jint(viewport, "bottom_inset", 0);
      if (p->bottom_inset < 0)
        p->bottom_inset = 0;
      base_rows = p->viewport_rows > 0 ? p->viewport_rows : p->rows;
      if (base_rows < 1)
        base_rows = 1;
      mr = jint(viewport, "modeline_rows", -1);
      cr = jint(viewport, "content_rows", -1);
      if (mr >= 0 && mr <= 16 && mr <= base_rows)
        p->modeline_rows = (int)mr;
      if (cr >= 0 && cr <= 1000000 && cr <= base_rows)
        p->content_rows = (int)cr;
    }
  }
}

/* Todo 157: the host removed area/window tabs entirely. Newer service
 * snapshots (todo 156) emit a single implicit layout record with
 * tab_bar_hidden set and panes starting at y=0. Legacy snapshots still
 * reserve row 0 for the removed tab bar (root/panes y=1 and layout rows =
 * content rows - 1). Keep parsing the legacy tab fields tolerantly, but
 * reclaim that removed row so the host always renders full-height no-tab
 * geometry until 156 merges. */
static void normalize_legacy_tab_rows(ServiceView *v, int legacy_visible_bar) {
  int content_bottom;
  int i;
  int shifted = 0;

  if (!v || !legacy_visible_bar || v->rows <= 1)
    return;
  for (i = 0; i < v->n_panes; i++) {
    if (v->panes[i].y > 0) {
      shifted = 1;
      break;
    }
  }
  if (!shifted)
    return;
  content_bottom = v->rows - 1;
  for (i = 0; i < v->n_panes; i++) {
    ServicePane *p = &v->panes[i];
    int old_rows = p->rows;
    int extended = p->y + p->rows == content_bottom;

    if (p->y > 0)
      p->y -= 1;
    if (extended)
      p->rows = old_rows + 1;
    if (extended && p->viewport_rows == old_rows)
      p->viewport_rows = old_rows + 1;
    if (extended && p->content_rows >= 0)
      p->content_rows += 1;
  }
  for (i = 0; i < v->n_splits; i++) {
    ServiceSplit *sp = &v->splits[i];
    int extended = sp->y + sp->rows == content_bottom;

    if (sp->y > 0)
      sp->y -= 1;
    if (extended)
      sp->rows += 1;
    if (sp->orientation && sp->orientation[0] == 'h' && sp->divider > 0)
      sp->divider -= 1;
  }
}

static void parse_row_actions(ServiceRow *r, const JVal *actions) {
  int i;

  if (!actions || actions->kind != J_ARR || actions->len <= 0)
    return;
  r->actions = calloc((size_t)actions->len, sizeof(ServiceRowAction));
  if (!r->actions)
    return;
  r->n_actions = actions->len;
  for (i = 0; i < actions->len; i++) {
    const JVal *a = actions->items[i];
    ServiceRowAction *act = &r->actions[i];
    const char *op;
    const char *label;

    if (!a || a->kind != J_OBJ)
      continue;
    op = jstr(a, "op");
    label = jstr(a, "label");
    act->op = xstrdup0(op);
    act->label = xstrdup0(label);
    act->path = dup_json_str(a, "path");
    act->line = (int)jint(a, "line", 1);
    act->col = (int)jint(a, "col", 1);
    act->session = dup_json_str(a, "session");
    act->request_id = dup_json_str(a, "request_id");
    act->form_id = dup_json_str(a, "form_id");
    act->decision = dup_json_str(a, "decision");
    act->cancel = jbool(a, "cancel", 0);
    if (i == 0) {
      r->action_op = xstrdup0(op);
      r->action_label = xstrdup0(label ? label : (op ? op : ""));
      r->action_open_line = 1;
      r->action_open_col = 1;
    }
    if (op && strcmp(op, "open-file") == 0 && !r->action_open_path) {
      r->action_open_path = dup_json_str(a, "path");
      r->action_open_line = (int)jint(a, "line", 1);
      r->action_open_col = (int)jint(a, "col", 1);
    }
    if (op && strcmp(op, "focus") == 0 && !r->action_focus_session)
      r->action_focus_session = dup_json_str(a, "session");
  }
}

static void parse_row_cells(ServiceRow *r, const JVal *cells) {
  int i;

  if (!cells || cells->kind != J_ARR || cells->len <= 0)
    return;
  r->cells = calloc((size_t)cells->len, sizeof(ServiceRowCell));
  if (!r->cells)
    return;
  r->n_cells = cells->len;
  for (i = 0; i < cells->len; i++) {
    const JVal *c = cells->items[i];
    ServiceRowCell *cell = &r->cells[i];

    if (!c || c->kind != J_OBJ)
      continue;
    cell->text = dup_json_str(c, "text");
    cell->kind = dup_json_str(c, "kind");
    cell->x = (int)jint(c, "x", 0);
    cell->cols = (int)jint(c, "cols", 0);
  }
}

static void parse_row_spans(ServiceRow *r, const JVal *spans) {
  int i;

  if (!spans || spans->kind != J_ARR || spans->len <= 0)
    return;
  r->spans = calloc((size_t)spans->len, sizeof(ServiceRowSpan));
  if (!r->spans)
    return;
  r->n_spans = spans->len;
  for (i = 0; i < spans->len; i++) {
    const JVal *s = spans->items[i];
    ServiceRowSpan *span = &r->spans[i];

    if (!s || s->kind != J_OBJ)
      continue;
    span->start = (int)jint(s, "start", 0);
    span->end = (int)jint(s, "end", 0);
    span->style = dup_json_str(s, "style");
  }
}

static void parse_row_links(ServiceRow *r, const JVal *links) {
  int i;

  if (!links || links->kind != J_ARR || links->len <= 0)
    return;
  r->links = calloc((size_t)links->len, sizeof(ServiceRowLink));
  if (!r->links)
    return;
  r->n_links = links->len;
  for (i = 0; i < links->len; i++) {
    const JVal *l = links->items[i];
    ServiceRowLink *ln = &r->links[i];

    if (!l || l->kind != J_OBJ)
      continue;
    ln->start = (int)jint(l, "start", 0);
    ln->end = (int)jint(l, "end", 0);
    ln->href = dup_json_str(l, "href");
    ln->kind = dup_json_str(l, "kind");
    ln->text = dup_json_str(l, "text");
  }
}

static void parse_view_rows(ServiceViewEntry *e, const JVal *rows) {
  int i;

  if (!rows || rows->kind != J_ARR || rows->len <= 0)
    return;
  e->rows = calloc((size_t)rows->len, sizeof(ServiceRow));
  if (!e->rows)
    return;
  e->n_rows = rows->len;
  for (i = 0; i < rows->len; i++) {
    const JVal *o = rows->items[i];
    ServiceRow *r = &e->rows[i];
    const char *rid;

    memset(r, 0, sizeof(*r));
    if (!o || o->kind != J_OBJ)
      continue;
    r->row = (int)jint(o, "row", i);
    rid = jstr(o, "id");
    if (!rid)
      rid = jstr(o, "row_id");
    r->id = xstrdup0(rid);
    r->kind = dup_json_str(o, "kind");
    r->text = dup_json_str(o, "text");
    r->time = (int64_t)jint(o, "time", 0);
    r->pending = jbool(o, "pending", 0);
    r->agent = dup_json_str(o, "agent");
    r->model = dup_json_str(o, "model");
    r->variant = dup_json_str(o, "variant");
    r->tool_details = dup_json_str(o, "tool_details");
    r->code_lang = dup_json_str(o, "code_lang");
    r->code_label = dup_json_str(o, "code_label");
    r->code_block = jbool(o, "code_block", 0);
    r->block_cols = (int)jint(o, "block_cols", 0);
    r->code_pad_cols = (int)jint(o, "code_pad_cols", 0);
    parse_row_cells(r, jget(o, "cells"));
    parse_row_spans(r, jget(o, "spans"));
    parse_row_links(r, jget(o, "links"));
    parse_row_actions(r, jget(o, "actions"));
  }
}

static void parse_processes_obj(ServiceProcesses *p, const JVal *po) {
  int i;
  const JVal *v;
  const JVal *summary;
  const JVal *sort;
  const JVal *cursor;
  const JVal *selection;
  const JVal *window;

  if (!p)
    return;
  processes_clear(p);
  if (!po || po->kind != J_OBJ)
    return;
  p->kind = dup_json_str(po, "kind");
  p->available = jbool(po, "available", 0);
  p->reason = dup_json_str(po, "reason");
  summary = jget(po, "summary");
  if (summary && summary->kind == J_OBJ) {
    const JVal *cpu = jget(summary, "cpu");
    const JVal *mem = jget(summary, "memory");
    const JVal *sw = jget(summary, "swap");
    const JVal *tasks = jget(summary, "tasks");
    const JVal *scan = jget(summary, "scan");
    const JVal *la = jget(summary, "loadavg");

    p->has_summary = 1;
    p->summary_state = dup_json_str(summary, "state");
    p->stale = jbool(summary, "stale", 0);
    p->error = dup_json_str(summary, "error");
    p->sampled_at = jint(summary, "sampled_at", 0);
    p->sample = (int)jint(summary, "sample", -1);
    p->interval_ms = (int)jint(summary, "interval_ms", 0);
    p->uptime_seconds = jnum(summary, "uptime_seconds", 0);
    p->clock_time = dup_json_str(summary, "clock_time");
    p->users = (int)jint(summary, "users", 0);
    if (la && la->kind == J_ARR) {
      for (i = 0; i < 3 && i < la->len; i++) {
        const JVal *it = la->items[i];

        if (it && it->kind == J_NUM)
          p->loadavg[i] = it->dnum;
      }
    }
    if (cpu && cpu->kind == J_OBJ) {
      p->cpu_count = (int)jint(cpu, "count", 0);
      p->cpu_ready = jbool(cpu, "ready", 0);
      p->cpu_user_pct = jnum(cpu, "user_pct", 0);
      p->cpu_nice_pct = jnum(cpu, "nice_pct", 0);
      p->cpu_system_pct = jnum(cpu, "system_pct", 0);
      p->cpu_idle_pct = jnum(cpu, "idle_pct", 0);
      p->cpu_iowait_pct = jnum(cpu, "iowait_pct", 0);
      p->cpu_irq_pct = jnum(cpu, "irq_pct", 0);
      p->cpu_softirq_pct = jnum(cpu, "softirq_pct", 0);
      p->cpu_steal_pct = jnum(cpu, "steal_pct", 0);
      p->cpu_busy_pct = jnum(cpu, "busy_pct", 0);
      {
        const JVal *arr = jget(cpu, "per_cpu");

        if (arr && arr->kind == J_ARR && arr->len > 0) {
          int n = arr->len;
          int j;

          if (n > 256)
            n = 256;
          p->per_cpu = calloc((size_t)n, sizeof(ServiceProcessCpu));
          if (p->per_cpu) {
            p->n_per_cpu = n;
            for (j = 0; j < n; j++) {
              const JVal *it = arr->items[j];
              ServiceProcessCpu *ce = &p->per_cpu[j];

              if (!it || it->kind != J_OBJ)
                continue;
              ce->index = (int)jint(it, "index", j);
              ce->ready = jbool(it, "ready", 0);
              ce->user_pct = jnum(it, "user_pct", 0);
              ce->nice_pct = jnum(it, "nice_pct", 0);
              ce->system_pct = jnum(it, "system_pct", 0);
              ce->idle_pct = jnum(it, "idle_pct", 0);
              ce->iowait_pct = jnum(it, "iowait_pct", 0);
              ce->irq_pct = jnum(it, "irq_pct", 0);
              ce->softirq_pct = jnum(it, "softirq_pct", 0);
              ce->steal_pct = jnum(it, "steal_pct", 0);
              ce->busy_pct = jnum(it, "busy_pct", 0);
            }
          }
        }
      }
    }
    if (mem && mem->kind == J_OBJ) {
      p->mem_total_bytes = jint(mem, "total_bytes", 0);
      p->mem_free_bytes = jint(mem, "free_bytes", 0);
      p->mem_available_bytes = jint(mem, "available_bytes", 0);
      p->mem_used_bytes = jint(mem, "used_bytes", 0);
      p->mem_buffers_bytes = jint(mem, "buffers_bytes", 0);
      p->mem_cached_bytes = jint(mem, "cached_bytes", 0);
      p->mem_buff_cache_bytes = jint(mem, "buff_cache_bytes", 0);
    }
    if (sw && sw->kind == J_OBJ) {
      p->swap_total_bytes = jint(sw, "total_bytes", 0);
      p->swap_free_bytes = jint(sw, "free_bytes", 0);
      p->swap_used_bytes = jint(sw, "used_bytes", 0);
    }
    if (tasks && tasks->kind == J_OBJ) {
      p->tasks_total = (int)jint(tasks, "total", 0);
      p->tasks_running = (int)jint(tasks, "running", 0);
      p->tasks_sleeping = (int)jint(tasks, "sleeping", 0);
      p->tasks_stopped = (int)jint(tasks, "stopped", 0);
      p->tasks_zombie = (int)jint(tasks, "zombie", 0);
    }
    if (scan && scan->kind == J_OBJ) {
      p->scan_pids_seen = (int)jint(scan, "pids_seen", 0);
      p->scan_rows_kept = (int)jint(scan, "rows_kept", 0);
      p->scan_skipped_denied = (int)jint(scan, "skipped_denied", 0);
      p->scan_skipped_missing = (int)jint(scan, "skipped_missing", 0);
      p->scan_skipped_malformed = (int)jint(scan, "skipped_malformed", 0);
      p->scan_truncated = jbool(scan, "truncated", 0);
    }
    p->user_hz = (int)jint(summary, "user_hz", 0);
    p->page_size_bytes = jint(summary, "page_size_bytes", 0);
    {
      const JVal *attr = jget(summary, "attribution");
      const JVal *kinds;

      if (attr && attr->kind == J_OBJ) {
        const JVal *meta;
        const JVal *profiles;

        p->has_attribution = 1;
        kinds = jget(attr, "kinds");
        if (kinds && kinds->kind == J_OBJ) {
          p->attr_service = (int)jint(kinds, "service", 0);
          p->attr_host = (int)jint(kinds, "host", 0);
          p->attr_container = (int)jint(kinds, "container", 0);
          p->attr_agent = (int)jint(kinds, "agent", 0);
          p->attr_other = (int)jint(kinds, "other", 0);
          p->attr_total = (int)jint(kinds, "total", 0);
        }
        meta = jget(attr, "metadata");
        if (meta && meta->kind == J_OBJ) {
          p->attr_meta_available = jbool(meta, "available", 0);
          p->attr_meta_roots = (int)jint(meta, "roots", 0);
          p->attr_meta_runtimes = (int)jint(meta, "runtimes", 0);
          p->attr_meta_containers = (int)jint(meta, "containers", 0);
          p->attr_meta_unsafe_skipped = (int)jint(meta, "unsafe_skipped", 0);
          p->attr_meta_missing_skipped = (int)jint(meta, "missing_skipped", 0);
          p->attr_meta_truncated = jbool(meta, "truncated", 0);
        }
        profiles = jget(attr, "profiles");
        if (profiles && profiles->kind == J_ARR && profiles->len > 0) {
          int n = profiles->len;
          int j;

          if (n > 256)
            n = 256;
          p->attr_profiles = calloc((size_t)n,
                                    sizeof(ServiceProcessAttributionProfile));
          if (p->attr_profiles) {
            p->n_attr_profiles = n;
            for (j = 0; j < n; j++) {
              const JVal *pr = profiles->items[j];
              ServiceProcessAttributionProfile *ap = &p->attr_profiles[j];

              if (!pr || pr->kind != J_OBJ)
                continue;
              ap->profile = dup_json_str(pr, "profile");
              ap->context = dup_json_str(pr, "context");
              ap->total = (int)jint(pr, "total", 0);
              ap->service = (int)jint(pr, "service", 0);
              ap->host = (int)jint(pr, "host", 0);
              ap->container = (int)jint(pr, "container", 0);
              ap->agent = (int)jint(pr, "agent", 0);
              ap->other = (int)jint(pr, "other", 0);
            }
          }
        }
      }
    }
  }
  v = jget(po, "columns");
  if (v && v->kind == J_ARR && v->len > 0) {
    int n = v->len;

    if (n > 32)
      n = 32;
    p->columns = calloc((size_t)n, sizeof(ServiceProcessColumn));
    if (p->columns) {
      p->n_columns = n;
      for (i = 0; i < n; i++) {
        const JVal *c = v->items[i];
        ServiceProcessColumn *col = &p->columns[i];

        if (!c || c->kind != J_OBJ)
          continue;
        col->key = dup_json_str(c, "key");
        col->title = dup_json_str(c, "title");
        col->align = dup_json_str(c, "align");
        col->sortable = jbool(c, "sortable", 0);
      }
    }
  }
  v = jget(po, "rows");
  if (v && v->kind == J_ARR && v->len > 0) {
    int n = v->len;

    if (n > 4096)
      n = 4096;
    p->rows = calloc((size_t)n, sizeof(ServiceProcessRow));
    if (p->rows) {
      p->n_rows = n;
      for (i = 0; i < n; i++) {
        const JVal *r = v->items[i];
        ServiceProcessRow *row = &p->rows[i];

        if (!r || r->kind != J_OBJ)
          continue;
        row->id = dup_json_str(r, "id");
        row->pid = (int)jint(r, "pid", 0);
        row->ppid = (int)jint(r, "ppid", 0);
        row->depth = (int)jint(r, "depth", 0);
        row->user = dup_json_str(r, "user");
        row->uid = (int)jint(r, "uid", -1);
        row->pr = (int)jint(r, "pr", 0);
        row->ni = (int)jint(r, "ni", 0);
        row->comm = dup_json_str(r, "comm");
        row->state = dup_json_str(r, "state");
        row->cpu_pct = jnum(r, "cpu_pct", 0);
        row->cpu_pct_ready = jbool(r, "cpu_pct_ready", 0);
        row->virt_bytes = jint(r, "virt_bytes", 0);
        row->rss_bytes = jint(r, "rss_bytes", 0);
        row->shr_bytes = jint(r, "shr_bytes", 0);
        row->mem_pct = jnum(r, "mem_pct", 0);
        row->threads = (int)jint(r, "threads", 0);
        row->time_ticks = jint(r, "time_ticks", 0);
        row->starttime = jint(r, "starttime", 0);
        row->cmdline = dup_json_str(r, "cmdline");
        row->cmdline_truncated = jbool(r, "cmdline_truncated", 0);
        {
          const JVal *trich = jget(r, "trich");

          if (trich && trich->kind == J_OBJ) {
            row->trich_kind = dup_json_str(trich, "kind");
            row->trich_profile = dup_json_str(trich, "profile");
            row->trich_context = dup_json_str(trich, "context");
            row->trich_container = dup_json_str(trich, "container");
            row->trich_session = dup_json_str(trich, "session");
          }
        }
      }
    }
  }
  p->row_start = (int)jint(po, "row_start", 0);
  p->row_count = (int)jint(po, "row_count", 0);
  p->filtered_count = (int)jint(po, "filtered_count", 0);
  p->revision = (int)jint(po, "revision", 0);
  sort = jget(po, "sort");
  if (sort && sort->kind == J_OBJ) {
    p->sort_key = dup_json_str(sort, "key");
    p->sort_dir = dup_json_str(sort, "direction");
  }
  p->filter = dup_json_str(po, "filter");
  p->command_mode = dup_json_str(po, "command_mode");
  p->show_per_cpu = jbool(po, "show_per_cpu", 1);
  p->show_mem_lines = jbool(po, "show_mem_lines", 1);
  p->show_tree = jbool(po, "show_tree", 0);
  p->paused = jbool(po, "paused", 0);
  cursor = jget(po, "cursor");
  if (cursor && cursor->kind == J_OBJ) {
    p->cursor_row = (int)jint(cursor, "row", 0);
    p->cursor_row_id = dup_json_str(cursor, "row_id");
  }
  selection = jget(po, "selection");
  if (selection && selection->kind == J_OBJ) {
    p->has_selection = 1;
    p->selection_row = (int)jint(selection, "row", 0);
    p->selection_row_id = dup_json_str(selection, "row_id");
    p->selection_pid = (int)jint(selection, "pid", 0);
  }
  window = jget(po, "window");
  if (window && window->kind == J_OBJ) {
    p->window_start_row = (int)jint(window, "start_row", 0);
    p->window_row_count = (int)jint(window, "row_count", 0);
    p->window_overscan = (int)jint(window, "overscan", 0);
    p->window_max_rows = (int)jint(window, "max_rows", 0);
    p->window_max_bytes = (int)jint(window, "max_bytes", 0);
    p->window_truncated = jbool(window, "truncated", 0);
  }
  {
    const JVal *det = jget(po, "detail");
    ServiceProcessDetail *d = &p->detail;

    if (det && det->kind == J_OBJ) {
      const JVal *kids;
      const JVal *trich;

      d->present = 1;
      d->row_id = dup_json_str(det, "row_id");
      d->pid = (int)jint(det, "pid", 0);
      d->ppid = (int)jint(det, "ppid", 0);
      d->comm = dup_json_str(det, "comm");
      d->state = dup_json_str(det, "state");
      d->threads = (int)jint(det, "threads", 0);
      d->cpu_pct = jnum(det, "cpu_pct", 0);
      d->cpu_pct_ready = jbool(det, "cpu_pct_ready", 0);
      d->rss_bytes = jint(det, "rss_bytes", 0);
      d->mem_pct = jnum(det, "mem_pct", 0);
      d->starttime = jint(det, "starttime", 0);
      d->age_seconds = jnum(det, "age_seconds", 0);
      d->children_truncated = jbool(det, "children_truncated", 0);
      trich = jget(det, "trich");
      if (trich && trich->kind == J_OBJ) {
        d->trich_kind = dup_json_str(trich, "kind");
        d->trich_profile = dup_json_str(trich, "profile");
        d->trich_context = dup_json_str(trich, "context");
        d->trich_container = dup_json_str(trich, "container");
        d->trich_session = dup_json_str(trich, "session");
      }
      kids = jget(det, "children");
      if (kids && kids->kind == J_ARR && kids->len > 0) {
        int n = kids->len;
        int j;

        if (n > 64)
          n = 64;
        d->children = calloc((size_t)n, sizeof(ServiceProcessDetailChild));
        if (d->children) {
          d->n_children = n;
          for (j = 0; j < n; j++) {
            const JVal *k = kids->items[j];
            ServiceProcessDetailChild *c = &d->children[j];

            if (!k || k->kind != J_OBJ)
              continue;
            c->id = dup_json_str(k, "id");
            c->pid = (int)jint(k, "pid", 0);
            c->comm = dup_json_str(k, "comm");
            c->state = dup_json_str(k, "state");
          }
        }
      }
    }
  }
}

static int utf8_cont(unsigned char c) {
  return (c & 0xc0) == 0x80;
}

static size_t valid_utf8_len(const unsigned char *s, size_t len) {
  unsigned char c;

  if (len == 0)
    return 0;
  c = s[0];
  if (c < 0x80)
    return 1;
  if (c >= 0xc2 && c <= 0xdf)
    return len >= 2 && utf8_cont(s[1]) ? 2 : 0;
  if (c == 0xe0)
    return len >= 3 && s[1] >= 0xa0 && s[1] <= 0xbf && utf8_cont(s[2]) ? 3 : 0;
  if ((c >= 0xe1 && c <= 0xec) || (c >= 0xee && c <= 0xef))
    return len >= 3 && utf8_cont(s[1]) && utf8_cont(s[2]) ? 3 : 0;
  if (c == 0xed)
    return len >= 3 && s[1] >= 0x80 && s[1] <= 0x9f && utf8_cont(s[2]) ? 3 : 0;
  if (c == 0xf0)
    return len >= 4 && s[1] >= 0x90 && s[1] <= 0xbf &&
                   utf8_cont(s[2]) && utf8_cont(s[3]) ? 4 : 0;
  if (c >= 0xf1 && c <= 0xf3)
    return len >= 4 && utf8_cont(s[1]) && utf8_cont(s[2]) &&
                   utf8_cont(s[3]) ? 4 : 0;
  if (c == 0xf4)
    return len >= 4 && s[1] >= 0x80 && s[1] <= 0x8f &&
                   utf8_cont(s[2]) && utf8_cont(s[3]) ? 4 : 0;
  return 0;
}

/* Sanitize and bound one window line: NUL/control bytes become spaces,
 * invalid UTF-8 bytes become '?', and overlong input is cut at a UTF-8
 * boundary with an ASCII "..." ellipsis. *truncated is set when modified. */
static char *window_text_copy(const char *s, size_t len, size_t max_bytes,
                              int *truncated) {
  char *out;
  size_t n = 0;
  size_t i = 0;
  int cut = 0;

  if (truncated)
    *truncated = 0;
  if (max_bytes > SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES)
    max_bytes = SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES;
  out = malloc(max_bytes + 4);
  if (!out)
    return NULL;
  while (i < len) {
    unsigned char c = (unsigned char)s[i];
    size_t seq = 1;
    int replace = 0;
    char repl = '?';

    if (c == 0 || (c < 0x20 && c != '\t') || c == 0x7f) {
      replace = 1;
      repl = ' ';
    }
    else if (c >= 0x80) {
      seq = valid_utf8_len((const unsigned char *)s + i, len - i);
      if (seq == 0) {
        seq = 1;
        replace = 1;
      }
    }
    if (n + 1 > max_bytes) {
      cut = 1;
      break;
    }
    if (!replace && n + seq > max_bytes) {
      cut = 1;
      break;
    }
    if (replace) {
      out[n++] = repl;
      if (truncated)
        *truncated = 1;
    }
    else {
      memcpy(out + n, s + i, seq);
      n += seq;
    }
    i += seq;
  }
  if (cut) {
    if (truncated)
      *truncated = 1;
    if (max_bytes >= 3) {
      if (n > max_bytes - 3) {
        n = max_bytes - 3;
        while (n > 0 && ((unsigned char)out[n] & 0xc0) == 0x80)
          n--;
      }
      out[n++] = '.';
      out[n++] = '.';
      out[n++] = '.';
    }
    else {
      n = max_bytes;
    }
  }
  out[n] = '\0';
  return out;
}

static void parse_entry_window(ServiceViewEntry *e, const JVal *win) {
  const JVal *lines;
  const JVal *limits;
  const JVal *dirty;
  int i;

  if (!win || win->kind != J_OBJ)
    return;
  e->has_window = 1;
  e->window_start_line = (int)jint(win, "start_line", 0);
  e->window_line_count = (int)jint(win, "line_count", e->line_count);
  e->window_content_revision =
      (int)jint(win, "content_revision", e->content_revision);
  dirty = jget(win, "dirty_from_line");
  if (dirty && dirty->kind == J_NUM) {
    e->window_has_dirty_from_line = 1;
    e->window_dirty_from_line = (int)dirty->inum;
  }
  e->window_truncated = jbool(win, "truncated", 0);
  e->window_truncated_lines = (int)jint(win, "truncated_lines", 0);
  e->window_truncated_window = jbool(win, "truncated_window", 0);
  limits = jget(win, "limits");
  if (limits && limits->kind == J_OBJ) {
    e->window_limit_lines =
        (int)jint(limits, "max_lines", SERVICE_CLIENT_MAX_WINDOW_LINES);
    e->window_limit_line_bytes =
        (int)jint(limits, "max_line_bytes",
                  SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES);
    e->window_limit_bytes =
        (int)jint(limits, "max_bytes", SERVICE_CLIENT_MAX_WINDOW_BYTES);
    e->window_limit_overscan = (int)jint(limits, "overscan", 0);
  }
  lines = jget(win, "lines");
  if (!lines || lines->kind != J_ARR)
    return;
  for (i = 0; i < e->n_lines; i++)
    free(e->lines[i]);
  free(e->lines);
  e->lines = NULL;
  e->n_lines = 0;
  if (lines->len <= 0)
    return;
  {
    int max = lines->len;
    int kept = 0;
    size_t budget = SERVICE_CLIENT_MAX_WINDOW_BYTES;

    if (max > SERVICE_CLIENT_MAX_WINDOW_LINES) {
      max = SERVICE_CLIENT_MAX_WINDOW_LINES;
      e->window_truncated = 1;
      e->window_truncated_window = 1;
    }
    e->lines = calloc((size_t)max, sizeof(char *));
    if (!e->lines)
      return;
    for (i = 0; i < max; i++) {
      const JVal *it = lines->items[i];
      const char *src = "";
      size_t slen = 0;
      size_t cap = SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES;
      int trunc = 0;
      char *copy;

      if (it && it->kind == J_STR) {
        src = it->str;
        slen = it->slen;
      }
      if (cap > budget)
        cap = budget;
      copy = window_text_copy(src, slen, cap, &trunc);
      if (!copy)
        break;
      if (trunc) {
        e->window_truncated = 1;
        if (slen > cap)
          e->window_truncated_window = 1;
      }
      e->lines[kept++] = copy;
      {
        size_t clen = strlen(copy);

        if (clen >= budget) {
          if (i + 1 < max) {
            e->window_truncated = 1;
            e->window_truncated_window = 1;
          }
          budget = 0;
          break;
        }
        budget -= clen;
      }
    }
    e->n_lines = kept;
  }
}

static void parse_range_fields(ServiceRange *r, const JVal *root) {
  const JVal *lines;
  const JVal *limits;
  int i;

  if (!r || !root || root->kind != J_OBJ)
    return;
  r->view_id = dup_json_str(root, "view_id");
  r->start_line = (int)jint(root, "start_line", 0);
  r->line_count = (int)jint(root, "line_count", 0);
  r->content_revision = (int)jint(root, "content_revision", 0);
  r->truncated = jbool(root, "truncated", 0);
  r->truncated_lines = (int)jint(root, "truncated_lines", 0);
  r->truncated_window = jbool(root, "truncated_window", 0);
  limits = jget(root, "limits");
  if (limits && limits->kind == J_OBJ) {
    r->limit_lines =
        (int)jint(limits, "max_lines", SERVICE_CLIENT_MAX_WINDOW_LINES);
    r->limit_line_bytes =
        (int)jint(limits, "max_line_bytes",
                  SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES);
    r->limit_bytes =
        (int)jint(limits, "max_bytes", SERVICE_CLIENT_MAX_WINDOW_BYTES);
    r->limit_overscan = (int)jint(limits, "overscan", 0);
  }
  lines = jget(root, "lines");
  if (!lines || lines->kind != J_ARR || lines->len <= 0) {
    r->valid = 1;
    return;
  }
  {
    int max = lines->len;
    int kept = 0;
    size_t budget = SERVICE_CLIENT_MAX_WINDOW_BYTES;

    if (max > SERVICE_CLIENT_MAX_WINDOW_LINES) {
      max = SERVICE_CLIENT_MAX_WINDOW_LINES;
      r->truncated = 1;
      r->truncated_window = 1;
    }
    r->lines = calloc((size_t)max, sizeof(char *));
    if (!r->lines) {
      r->valid = 1;
      return;
    }
    for (i = 0; i < max; i++) {
      const JVal *it = lines->items[i];
      const char *src = "";
      size_t slen = 0;
      size_t cap = SERVICE_CLIENT_MAX_WINDOW_LINE_BYTES;
      int trunc = 0;
      char *copy;

      if (it && it->kind == J_STR) {
        src = it->str;
        slen = it->slen;
      }
      if (cap > budget)
        cap = budget;
      copy = window_text_copy(src, slen, cap, &trunc);
      if (!copy)
        break;
      if (trunc) {
        r->truncated = 1;
        if (slen > cap)
          r->truncated_window = 1;
      }
      r->lines[kept++] = copy;
      {
        size_t clen = strlen(copy);

        if (clen >= budget) {
          if (i + 1 < max) {
            r->truncated = 1;
            r->truncated_window = 1;
          }
          budget = 0;
          break;
        }
        budget -= clen;
      }
    }
    r->n_lines = kept;
  }
  r->valid = 1;
}

static void parse_view_cursor_selection(ServiceViewEntry *e, const JVal *o) {
  const JVal *cur = jget(o, "cursor");
  const JVal *sel = jget(o, "selection");

  if (cur && cur->kind == J_OBJ) {
    e->row_cursor_kind = dup_json_str(cur, "kind");
    e->row_cursor_row = (int)jint(cur, "row", 0);
    e->row_cursor_row_id = dup_json_str(cur, "row_id");
    e->row_cursor_col = (int)jint(cur, "col", 0);
    e->row_cursor_line = (int)jint(cur, "line", 0);
  }
  if (sel && sel->kind == J_OBJ) {
    const JVal *items = jget(sel, "items");
    int i;

    e->selection_kind = dup_json_str(sel, "kind");
    e->selection_row = (int)jint(sel, "row", 0);
    e->selection_row_id = dup_json_str(sel, "row_id");
    if (items && items->kind == J_ARR && items->len > 0) {
      e->selection_items = calloc((size_t)items->len, sizeof(char *));
      if (e->selection_items) {
        e->n_selection_items = items->len;
        for (i = 0; i < items->len; i++) {
          const JVal *it = items->items[i];

          e->selection_items[i] =
              xstrdup0(it && it->kind == J_STR ? it->str : "");
        }
      }
    }
  }
}

static void parse_view_entry_obj(ServiceViewEntry *e, const JVal *o) {
  int j;

  if (!e)
    return;
  memset(e, 0, sizeof(*e));
  if (!o || o->kind != J_OBJ)
    return;
  e->id = dup_json_str(o, "id");
  e->kind = dup_json_str(o, "kind");
  e->surface = dup_json_str(o, "surface");
  e->title = dup_json_str(o, "title");
  e->current_dir = dup_json_str(o, "current_dir");
  e->editable = jbool(o, "editable", 0);
  e->line_count = (int)jint(o, "line_count", 0);
  e->content_revision = (int)jint(o, "content_revision", 0);
  {
    const JVal *lines = jget(o, "lines");

    if (lines && lines->kind == J_ARR && lines->len > 0) {
      e->lines = calloc((size_t)lines->len, sizeof(char *));
      if (e->lines) {
        e->n_lines = lines->len;
        for (j = 0; j < lines->len; j++) {
          const JVal *it = lines->items[j];

          e->lines[j] = xstrdup0(it && it->kind == J_STR ? it->str : "");
        }
      }
    }
  }
  parse_entry_window(e, jget(o, "window"));
  {
    const JVal *buf = jget(o, "buffer");
    const JVal *pt = jget(o, "point");

    if (buf && buf->kind == J_OBJ) {
      const JVal *mk = jget(buf, "mark");
      const JVal *bt = jget(buf, "text");

      e->buffer_name = dup_json_str(buf, "name");
      e->modified = jbool(buf, "modified", jbool(o, "modified", 0));
      e->overwrite = jbool(buf, "overwrite", jbool(o, "overwrite", 0));
      e->modified_on_disk = jbool(o, "modified_on_disk",
                                 jbool(buf, "modified_on_disk", 0));
      e->text = dup_json_str(buf, "text");
      if (bt && bt->kind == J_STR)
        e->has_buffer_text = 1;
      {
        const JVal *fl = jget(buf, "first_line");

        if (fl && fl->kind == J_STR)
          e->first_line = xstrdup0(fl->str);
      }
      if (mk && mk->kind == J_NUM) {
        const JVal *ma = jget(buf, "mark_active");

        e->has_mark = 1;
        e->mark = (int)mk->inum;
        e->mark_active = 1;
        if (ma && ma->kind == J_BOOL)
          e->mark_active = ma->b;
      }
    }
    else {
      e->modified = jbool(o, "modified", 0);
      e->overwrite = jbool(o, "overwrite", 0);
      e->modified_on_disk = jbool(o, "modified_on_disk", 0);
    }
    if (pt && pt->kind == J_OBJ) {
      const JVal *poff = jget(pt, "offset");

      e->point_line = (int)jint(pt, "line", 0);
      e->point_col = (int)jint(pt, "col", 0);
      if (poff && poff->kind == J_NUM) {
        e->point_offset = (int)poff->inum;
        e->has_point_offset = 1;
      }
    }
  }
  {
    const JVal *ext = jget(o, "external");

    if (ext && ext->kind == J_OBJ) {
      const JVal *perm = jget(ext, "pending_permission");
      const JVal *question = jget(ext, "pending_question");
      const JVal *prompt = jget(ext, "prompt");

      e->session_id = dup_json_str(ext, "session_id");
      e->container_ref = dup_json_str(ext, "container_ref");
      e->buffer_id = dup_json_str(ext, "buffer_id");
      e->thinking = dup_json_str(ext, "thinking");
      e->subagents_filter = dup_json_str(ext, "subagents_filter");
      e->parent_session_id = dup_json_str(ext, "parent_session_id");
      e->lane = dup_json_str(ext, "lane");
      e->lane_kind = dup_json_str(ext, "lane_kind");
      e->status = dup_json_str(ext, "status");
      e->agent = dup_json_str(ext, "agent");
      e->model = dup_json_str(ext, "model");
      e->provider = dup_json_str(ext, "provider");
      e->variant = dup_json_str(ext, "variant");
      e->last_tokens = (long long)jint(ext, "last_tokens", 0);
      e->context_limit = (long long)jint(ext, "context_limit", 0);
      e->ext_title = dup_json_str(ext, "title");
      e->reattach = dup_json_str(ext, "reattach");
      e->error = dup_json_str(ext, "error");
      e->retry_attempt = (int)jint(ext, "retry_attempt", 0);
      e->retry_message = dup_json_str(ext, "retry_message");
      e->net_stale = jbool(ext, "net_stale", 0);
      if (perm && perm->kind == J_OBJ)
        e->pending_permission = dup_json_str(perm, "id");
      if (question && question->kind == J_OBJ) {
        e->pending_question = dup_json_str(question, "id");
        e->pending_question_title = dup_json_str(question, "title");
        parse_question(question, &e->pending_question_data);
      }
      {
        const JVal *questions = jget(ext, "questions");

        if (questions && questions->kind == J_ARR && questions->len > 0) {
          int qi;

          e->questions = calloc((size_t)questions->len, sizeof(ServiceQuestion));
          if (e->questions) {
            e->n_questions = questions->len;
            for (qi = 0; qi < questions->len; qi++)
              parse_question(questions->items[qi], &e->questions[qi]);
          }
        }
      }
      if (prompt && prompt->kind == J_OBJ) {
        const JVal *q = jget(prompt, "queued");

        e->prompt_active = jbool(prompt, "active", 0);
        e->prompt_last = dup_json_str(prompt, "last");
        if (q && q->kind == J_ARR)
          e->prompt_queued = q->len;
      }
    }
  }
  {
    const JVal *list = jget(o, "listing");

    if (list && list->kind == J_OBJ) {
      const JVal *entries = jget(list, "entries");
      const JVal *inval = jget(list, "invalidation");
      const JVal *sel = jget(list, "selection");
      const JVal *marks = jget(list, "marks");

      e->listing_path = dup_json_str(list, "path");
      e->listing_parent = dup_json_str(list, "parent");
      e->listing_sort = dup_json_str(list, "sort");
      e->listing_filter = dup_json_str(list, "filter");
      e->listing_cursor = (int)jint(list, "cursor", 0);
      e->listing_revision = (int)jint(list, "revision", 0);
      e->listing_show_hidden = jbool(list, "show_hidden", 0);
      e->listing_show_backups = jbool(list, "show_backups", 0);
      if (entries && entries->kind == J_ARR) {
        int ei;

        e->listing_entries = entries->len;
        e->listing_entry_items =
            calloc((size_t)entries->len, sizeof(ServiceListingEntry));
        if (e->listing_entry_items)
          e->n_listing_entry_items = entries->len;
        for (ei = 0; ei < entries->len; ei++) {
          const JVal *it = entries->items[ei];
          ServiceListingEntry *le = e->listing_entry_items
                                        ? &e->listing_entry_items[ei]
                                        : NULL;

          if (!it || it->kind != J_OBJ)
            continue;
          if (jbool(it, "hidden", 0))
            e->listing_hidden_entries++;
          if (jbool(it, "backup", 0))
            e->listing_backup_entries++;
          if (le) {
            le->name = dup_json_str(it, "name");
            le->path = dup_json_str(it, "path");
            le->kind = dup_json_str(it, "kind");
            le->user = dup_json_str(it, "user");
            le->group = dup_json_str(it, "group");
            le->link_target = dup_json_str(it, "link_target");
            le->size = jint(it, "size", 0);
            le->mtime = jint(it, "mtime", 0);
            le->mode = (uint32_t)jint(it, "mode", 0);
            le->uid = (uint32_t)jint(it, "uid", 0);
            le->gid = (uint32_t)jint(it, "gid", 0);
            le->hidden = jbool(it, "hidden", 0);
            le->backup = jbool(it, "backup", 0);
            le->link_broken = jbool(it, "link_broken", 0);
          }
        }
      }
      {
        const JVal *header = jget(list, "header");

        if (header && header->kind == J_OBJ) {
          const JVal *segs = jget(header, "segments");

          e->listing_header_icon = dup_json_str(header, "icon");
          e->listing_header_path = dup_json_str(header, "path");
          if (segs && segs->kind == J_ARR && segs->len > 0) {
            int si;

            e->listing_header_segments = calloc(
                (size_t)segs->len, sizeof(ServiceListingHeaderSegment));
            if (e->listing_header_segments) {
              e->n_listing_header_segments = segs->len;
              for (si = 0; si < segs->len; si++) {
                const JVal *it = segs->items[si];
                ServiceListingHeaderSegment *hs =
                    &e->listing_header_segments[si];

                if (!it || it->kind != J_OBJ)
                  continue;
                hs->label = dup_json_str(it, "label");
                hs->path = dup_json_str(it, "path");
                hs->kind = dup_json_str(it, "kind");
              }
            }
          }
        }
      }
      {
        const JVal *v;

        v = jget(list, "entries_total");
        if (v && v->kind == J_NUM)
          e->listing_entries = (int)v->inum;
        v = jget(list, "entries_start");
        if (v && v->kind == J_NUM)
          e->listing_entries_start = (int)v->inum;
        v = jget(list, "entries_hidden");
        if (v && v->kind == J_NUM)
          e->listing_hidden_entries = (int)v->inum;
        v = jget(list, "entries_backup");
        if (v && v->kind == J_NUM)
          e->listing_backup_entries = (int)v->inum;
        {
          const JVal *ed = jget(list, "entry_dirs");
          const JVal *ef = jget(list, "entry_files");
          const JVal *el = jget(list, "entry_links");

          if ((ed && ed->kind == J_NUM) || (ef && ef->kind == J_NUM) ||
              (el && el->kind == J_NUM)) {
            e->listing_has_entry_counts = 1;
            e->listing_dir_count =
                ed && ed->kind == J_NUM ? (int)ed->inum : 0;
            e->listing_file_count =
                ef && ef->kind == J_NUM ? (int)ef->inum : 0;
            e->listing_link_count =
                el && el->kind == J_NUM ? (int)el->inum : 0;
          }
        }
      }
      if (inval && inval->kind == J_OBJ) {
        e->listing_invalidation_mode = dup_json_str(inval, "mode");
        e->listing_invalidation_revision =
            (int)jint(inval, "revision", 0);
      }
      if (sel && sel->kind == J_OBJ) {
        e->listing_selection_id = dup_json_str(sel, "id");
        e->listing_selection_path = dup_json_str(sel, "path");
        e->listing_selection_kind = dup_json_str(sel, "kind");
        e->listing_selection_name = dup_json_str(sel, "name");
        e->listing_selection_row = (int)jint(sel, "row", 0);
      }
      if (marks && marks->kind == J_ARR && marks->len > 0) {
        int mi;

        e->listing_marks = calloc((size_t)marks->len, sizeof(char *));
        if (e->listing_marks) {
          e->n_listing_marks = marks->len;
          for (mi = 0; mi < marks->len; mi++) {
            const JVal *it = marks->items[mi];

            e->listing_marks[mi] =
                xstrdup0(it && it->kind == J_STR ? it->str : "");
          }
        }
      }
    }
  }
  {
    const JVal *out = jget(o, "output");

    if (out && out->kind == J_OBJ) {
      const JVal *ex = jget(out, "exit_code");

      e->output_kind = dup_json_str(out, "kind");
      e->output_command = dup_json_str(out, "command");
      e->output_cwd = dup_json_str(out, "cwd");
      e->output_status = dup_json_str(out, "status");
      e->output_error = dup_json_str(out, "error");
      e->output_running = jbool(out, "running", 0);
      e->output_truncated = jbool(out, "truncated", 0);
      e->output_bytes = (int)jint(out, "output_bytes", 0);
      e->output_limit = (int)jint(out, "output_limit", 0);
      e->output_timeout_ms = (int)jint(out, "timeout_ms", 0);
      e->output_restored = jbool(out, "restored", 0);
      e->output_interactive = jbool(out, "interactive", 0);
      e->output_busy = jbool(out, "busy", 0);
      {
        const JVal *cex = jget(out, "command_exit_code");

        if (cex && cex->kind == J_NUM) {
          e->output_has_command_exit_code = 1;
          e->output_command_exit_code = (int)jint(out, "command_exit_code", 0);
        }
      }
      e->output_diagnostic_count =
          (int)jint(out, "diagnostic_count", 0);
      e->output_diagnostic_index =
          (int)jint(out, "diagnostic_index", -1);
      e->output_diagnostic_limit =
          (int)jint(out, "diagnostic_limit", 0);
      e->output_diagnostics_truncated =
          jbool(out, "diagnostics_truncated", 0);
      if (ex && ex->kind == J_NUM) {
        e->output_has_exit_code = 1;
        e->output_exit_code = (int)jint(out, "exit_code", 0);
      }
    }
  }
  {
    const JVal *bt = jget(o, "builtin");

    if (bt && bt->kind == J_OBJ) {
      e->has_builtin = 1;
      e->builtin_surface = dup_json_str(bt, "surface");
      e->builtin_mode = dup_json_str(bt, "mode");
      e->builtin_restore_policy = dup_json_str(bt, "restore_policy");
      e->builtin_cursor = (int)jint(bt, "cursor", 0);
      e->builtin_selected = dup_json_str(bt, "selected");
      e->builtin_line_count = (int)jint(bt, "line_count", 0);
      e->builtin_draft = dup_json_str(bt, "draft");
      e->builtin_draft_cursor = (int)jint(bt, "draft_cursor", 0);
      e->builtin_mounts_set = jbool(bt, "mounts_set", 0);
      e->builtin_focus = dup_json_str(bt, "focus");
      e->builtin_mount_cursor = (int)jint(bt, "mount_cursor", 0);
      e->builtin_mount_scroll = (int)jint(bt, "mount_scroll", 0);
      e->builtin_initial_prompt = jbool(bt, "initial_prompt", 0);
      e->builtin_agent = dup_json_str(bt, "agent");
      e->builtin_thinking = dup_json_str(bt, "thinking");
      e->builtin_provider = dup_json_str(bt, "provider");
      e->builtin_model = dup_json_str(bt, "model");
      e->builtin_variant = dup_json_str(bt, "variant");
      {
        const JVal *bm = jget(bt, "mounts");

        if (bm && bm->kind == J_ARR && bm->len > 0) {
          int bmi;

          e->builtin_mounts = calloc((size_t)bm->len, sizeof(char *));
          if (e->builtin_mounts) {
            e->n_builtin_mounts = bm->len;
            for (bmi = 0; bmi < bm->len; bmi++) {
              const JVal *it = bm->items[bmi];

              e->builtin_mounts[bmi] =
                  xstrdup0(it && it->kind == J_STR ? it->str : "");
            }
          }
        }
      }
    }
  }
  parse_view_rows(e, jget(o, "rows"));
  {
    const JVal *proc = jget(o, "processes");

    if (proc && proc->kind == J_OBJ) {
      e->has_processes = 1;
      parse_processes_obj(&e->processes, proc);
    }
  }
  {
    const JVal *md = jget(o, "markdown");

    if (md && md->kind == J_OBJ) {
      e->has_markdown = 1;
      parse_markdown_obj(&e->markdown, md);
    }
  }
  parse_view_cursor_selection(e, o);
  {
    const JVal *actions = jget(o, "actions");
    int ai;

    if (actions && actions->kind == J_ARR) {
      for (ai = 0; ai < actions->len; ai++) {
        const JVal *a = actions->items[ai];
        const char *op = jstr(a, "op");

        if (op && strcmp(op, "open-file") == 0 && !e->action_open_path) {
          e->action_open_path = dup_json_str(a, "path");
          e->action_open_line = (int)jint(a, "line", 1);
          e->action_open_col = (int)jint(a, "col", 1);
        }
      }
    }
  }
}

static void parse_view_entries(ServiceView *v, const JVal *arr) {
  int i;

  if (!arr || arr->kind != J_ARR || arr->len <= 0)
    return;
  v->entries = calloc((size_t)arr->len, sizeof(ServiceViewEntry));
  if (!v->entries)
    return;
  v->n_entries = arr->len;
  for (i = 0; i < arr->len; i++)
    parse_view_entry_obj(&v->entries[i], arr->items[i]);
}

static void parse_service_session(const JVal *o, ServiceSession *s) {
  if (!s)
    return;
  memset(s, 0, sizeof(*s));
  if (!o || o->kind != J_OBJ)
    return;
  {
    const char *id = jstr(o, "id");
    const char *session = jstr(o, "session");
    const char *session_id = jstr(o, "session_id");

    if (!id || !id[0])
      id = (session && session[0]) ? session : session_id;
    s->id = xstrdup0(id);
  }
  s->parent_id = dup_json_str(o, "parent_id");
  s->lane = dup_json_str(o, "lane");
  s->lane_kind = dup_json_str(o, "lane_kind");
  s->agent = dup_json_str(o, "agent");
  s->model = dup_json_str(o, "model");
  s->provider = dup_json_str(o, "provider");
  s->variant = dup_json_str(o, "variant");
  s->title = dup_json_str(o, "title");
  s->first_message = dup_json_str(o, "first_message");
  s->last_message = dup_json_str(o, "last_message");
  s->status = dup_json_str(o, "status");
  s->last_turn = dup_json_str(o, "last_turn");
  s->subagents_filter = dup_json_str(o, "subagents_filter");
  s->prompt_active = jbool(o, "prompt_active", 0);
  s->view = dup_json_str(o, "view");
  s->adapter_id = dup_json_str(o, "adapter_id");
  s->buffer_id = dup_json_str(o, "buffer_id");
  s->work = dup_json_str(o, "work");
  s->closed = jbool(o, "closed", 0);
  s->running = jbool(o, "running", 0);
  s->updated_at = jint(o, "updated_at", 0);
}

static void parse_view_domain(ServiceView *v, const JVal *dom) {
  const JVal *arr;
  const JVal *ctx;
  int i;

  if (!dom || dom->kind != J_OBJ)
    return;
  ctx = jget(dom, "context");
  if (ctx && ctx->kind == J_OBJ)
    v->context_id = dup_json_str(ctx, "id");
  arr = jget(dom, "attention");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    v->attention = calloc((size_t)arr->len, sizeof(ServiceAttention));
    if (v->attention) {
      v->n_attention = arr->len;
      for (i = 0; i < arr->len; i++) {
        const JVal *o = arr->items[i];
        ServiceAttention *a = &v->attention[i];

        memset(a, 0, sizeof(*a));
        if (!o || o->kind != J_OBJ)
          continue;
        a->kind = dup_json_str(o, "kind");
        a->id = dup_json_str(o, "id");
        a->session = dup_json_str(o, "session");
        a->view = dup_json_str(o, "view");
        a->action = dup_json_str(o, "action");
        a->message = dup_json_str(o, "message");
        a->title = dup_json_str(o, "title");
        a->row_id = dup_json_str(o, "row_id");
        {
          const JVal *iv = jget(o, "index");

          a->index = -1;
          a->has_index = 0;
          if (iv && iv->kind == J_NUM) {
            a->index = (int)iv->inum;
            a->has_index = 1;
          }
        }
      }
    }
  }
  arr = jget(dom, "sessions");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int n_live = 0;
    int n_hist = 0;

    for (i = 0; i < arr->len; i++) {
      const JVal *o = arr->items[i];

      if (o && o->kind == J_OBJ && jbool(o, "closed", 0))
        n_hist++;
      else
        n_live++;
    }
    if (n_live > 0)
      v->sessions = calloc((size_t)n_live, sizeof(ServiceSession));
    if (n_hist > 0)
      v->history_sessions = calloc((size_t)n_hist, sizeof(ServiceSession));
    for (i = 0; i < arr->len; i++) {
      const JVal *o = arr->items[i];

      if (o && o->kind == J_OBJ && jbool(o, "closed", 0)) {
        if (v->history_sessions)
          parse_service_session(o, &v->history_sessions[v->n_history_sessions++]);
      }
      else if (v->sessions) {
        parse_service_session(o, &v->sessions[v->n_sessions++]);
      }
    }
  }
  arr = jget(dom, "files");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    v->files = calloc((size_t)arr->len, sizeof(ServiceFile));
    if (v->files) {
      v->n_files = arr->len;
      for (i = 0; i < arr->len; i++) {
        const JVal *o = arr->items[i];
        ServiceFile *f = &v->files[i];

        memset(f, 0, sizeof(*f));
        if (!o || o->kind != J_OBJ)
          continue;
        f->path = dup_json_str(o, "path");
        f->view = dup_json_str(o, "view");
        f->modified = jbool(o, "modified", 0);
        f->modified_on_disk = jbool(o, "modified_on_disk", 0);
        f->editable = jbool(o, "editable", 0);
      }
    }
  }
}

static void view_from_jval(ServiceView *v, const JVal *o) {
  const JVal *x;
  const JVal *lines;

  view_clear(v);
  if (!o || o->kind != J_OBJ)
    return;
  v->seq = (int)jint(o, "seq", 0);
  x = jget(o, "size");
  if (x && x->kind == J_OBJ) {
    v->cols = (int)jint(x, "cols", 0);
    v->rows = (int)jint(x, "rows", 0);
  }
  x = jget(o, "buffer");
  if (x && x->kind == J_OBJ) {
    v->has_buffer = 1;
    const JVal *mk = jget(x, "mark");
    const JVal *bt = jget(x, "text");

    v->buffer_name = xstrdup0(jstr(x, "name"));
    v->modified = jbool(x, "modified", 0);
    v->overwrite = jbool(x, "overwrite", jbool(o, "overwrite", 0));
    v->point = (int)jint(x, "point", 0);
    v->buffer_text = xstrdup0(jstr(x, "text"));
    if (bt && bt->kind == J_STR)
      v->has_buffer_text = 1;
    {
      const JVal *fl = jget(x, "first_line");

      if (fl && fl->kind == J_STR)
        v->first_line = xstrdup0(fl->str);
    }
    if (mk && mk->kind == J_NUM) {
      const JVal *ma = jget(x, "mark_active");

      v->has_mark = 1;
      v->mark = (int)mk->inum;
      v->mark_active = 1;
      if (ma && ma->kind == J_BOOL)
        v->mark_active = ma->b;
    }
  }
  x = jget(o, "point");
  if (x && x->kind == J_OBJ) {
    const JVal *poff = jget(x, "offset");

    if (poff && poff->kind == J_NUM) {
      v->point = (int)poff->inum;
      v->has_point_offset = 1;
    }
    else
      v->point = (int)jint(x, "offset", v->point);
    v->point_line = (int)jint(x, "line", 0);
    v->point_col = (int)jint(x, "col", 0);
  }
  x = jget(o, "cursor");
  if (x && x->kind == J_OBJ) {
    v->cursor_x = (int)jint(x, "x", 0);
    v->cursor_y = (int)jint(x, "y", 0);
  }
  lines = jget(o, "visible_lines");
  if (lines && lines->kind == J_ARR && lines->len > 0) {
    int i;

    v->visible_lines = calloc((size_t)lines->len, sizeof(char *));
    if (v->visible_lines) {
      v->n_visible = lines->len;
      for (i = 0; i < lines->len; i++) {
        const JVal *it = lines->items[i];

        v->visible_lines[i] = xstrdup0(it && it->kind == J_STR ? it->str : "");
      }
    }
  }
  x = jget(o, "prompt");
  if (x && x->kind == J_OBJ) {
    v->prompt_active = jbool(x, "active", 0);
    v->prompt_kind = xstrdup0(jstr(x, "kind"));
    v->prompt_text = xstrdup0(jstr(x, "text"));
  }
  x = jget(o, "search");
  if (x && x->kind == J_OBJ) {
    v->search_active = 1;
    v->search_match_start = (int)jint(x, "match_start", 0);
    v->search_match_end = (int)jint(x, "match_end", 0);
    v->search_has_match = jbool(x, "has_match", 0);
    v->search_failed = jbool(x, "failed", 0);
    v->search_backward = jbool(x, "backward", 0);
  }
  v->echo = xstrdup0(jstr(o, "echo"));
  v->status = xstrdup0(jstr(o, "status"));
  v->view_schema = (int)jint(o, "view_schema", 0);
  v->active_view = dup_json_str(o, "active_view");
  x = jget(o, "layout");
  if (x && x->kind == J_OBJ) {
    const JVal *root;
    const JVal *tabs;

    v->active_pane = dup_json_str(x, "active_pane");
    v->focus = dup_json_str(x, "focus");
    v->active_tab = dup_json_str(x, "active_tab");
    v->active_tab_index = (int)jint(x, "active_tab_index", -1);
    v->tab_bar_hidden = jbool(x, "tab_bar_hidden", 0);
    tabs = jget(x, "tabs");
    if (tabs && tabs->kind == J_ARR && tabs->len > 0) {
      int i;

      v->tabs = calloc((size_t)tabs->len, sizeof(ServiceAreaTab));
      if (v->tabs) {
        v->n_tabs = tabs->len;
        for (i = 0; i < tabs->len; i++) {
          const JVal *tab = tabs->items[i];
          const char *vid = jstr(tab, "view");
          const char *title = jstr(tab, "title");

          v->tabs[i].id = dup_json_str(tab, "id");
          v->tabs[i].view = dup_json_str(tab, "view");
          v->tabs[i].title = xstrdup0(title ? title
                                           : (vid ? vid : ""));
          v->tabs[i].kind = dup_json_str(tab, "kind");
        }
      }
    }
    if (v->active_tab_index < 0 && v->active_tab) {
      int i;

      for (i = 0; i < v->n_tabs; i++) {
        if (v->tabs[i].id && strcmp(v->tabs[i].id, v->active_tab) == 0) {
          v->active_tab_index = i;
          break;
        }
      }
    }
    root = jget(x, "root");
    parse_layout_node(v, root, "root");
    normalize_legacy_tab_rows(v, v->n_tabs > 0 && !v->tab_bar_hidden);
  }
  parse_view_entries(v, jget(o, "views"));
  parse_view_domain(v, jget(o, "domain"));
  x = jget(o, "ring");
  if (x && x->kind == J_ARR && x->len > 0) {
    int i;

    v->ring = calloc((size_t)x->len, sizeof(char *));
    if (v->ring) {
      v->n_ring = x->len;
      for (i = 0; i < x->len; i++) {
        const JVal *it = x->items[i];

        v->ring[i] = xstrdup0(it && it->kind == J_STR ? it->str : "");
      }
    }
  }
}

static void apply_view_layout_delta(ServiceView *v, const JVal *x) {
  const JVal *root;
  const JVal *tabs;
  int i;

  if (!v || !x || x->kind != J_OBJ)
    return;
  for (i = 0; i < v->n_panes; i++)
    pane_clear(&v->panes[i]);
  free(v->panes);
  v->panes = NULL;
  v->n_panes = 0;
  for (i = 0; i < v->n_tabs; i++) {
    free(v->tabs[i].id);
    free(v->tabs[i].view);
    free(v->tabs[i].title);
    free(v->tabs[i].kind);
  }
  free(v->tabs);
  v->tabs = NULL;
  v->n_tabs = 0;
  for (i = 0; i < v->n_splits; i++)
    split_clear(&v->splits[i]);
  free(v->splits);
  v->splits = NULL;
  v->n_splits = 0;
  free(v->active_pane);
  free(v->focus);
  free(v->active_tab);
  v->active_pane = dup_json_str(x, "active_pane");
  v->focus = dup_json_str(x, "focus");
  v->active_tab = dup_json_str(x, "active_tab");
  v->active_tab_index = (int)jint(x, "active_tab_index", -1);
  v->tab_bar_hidden = jbool(x, "tab_bar_hidden", 0);
  tabs = jget(x, "tabs");
  if (tabs && tabs->kind == J_ARR && tabs->len > 0) {
    v->tabs = calloc((size_t)tabs->len, sizeof(ServiceAreaTab));
    if (v->tabs) {
      v->n_tabs = tabs->len;
      for (i = 0; i < tabs->len; i++) {
        const JVal *tab = tabs->items[i];
        const char *vid = jstr(tab, "view");
        const char *title = jstr(tab, "title");

        v->tabs[i].id = dup_json_str(tab, "id");
        v->tabs[i].view = dup_json_str(tab, "view");
        v->tabs[i].title = xstrdup0(title ? title
                                         : (vid ? vid : ""));
        v->tabs[i].kind = dup_json_str(tab, "kind");
      }
    }
  }
  if (v->active_tab_index < 0 && v->active_tab) {
    for (i = 0; i < v->n_tabs; i++) {
      if (v->tabs[i].id && strcmp(v->tabs[i].id, v->active_tab) == 0) {
        v->active_tab_index = i;
        break;
      }
    }
  }
  root = jget(x, "root");
  parse_layout_node(v, root, "root");
  normalize_legacy_tab_rows(v, v->n_tabs > 0 && !v->tab_bar_hidden);
}

static void clear_view_domain(ServiceView *v) {
  int i;

  if (!v)
    return;
  free(v->context_id);
  v->context_id = NULL;
  for (i = 0; i < v->n_attention; i++) {
    ServiceAttention *a = &v->attention[i];

    free(a->kind);
    free(a->id);
    free(a->session);
    free(a->view);
    free(a->action);
    free(a->message);
    free(a->title);
    free(a->row_id);
  }
  free(v->attention);
  v->attention = NULL;
  v->n_attention = 0;
  for (i = 0; i < v->n_sessions; i++) {
    ServiceSession *ss = &v->sessions[i];

    free(ss->id);
    free(ss->parent_id);
    free(ss->lane);
    free(ss->lane_kind);
    free(ss->agent);
    free(ss->model);
    free(ss->provider);
    free(ss->variant);
    free(ss->title);
    free(ss->first_message);
    free(ss->last_message);
    free(ss->status);
    free(ss->last_turn);
    free(ss->subagents_filter);
    free(ss->view);
    free(ss->adapter_id);
    free(ss->buffer_id);
    free(ss->work);
  }
  free(v->sessions);
  v->sessions = NULL;
  v->n_sessions = 0;
  for (i = 0; i < v->n_history_sessions; i++) {
    ServiceSession *ss = &v->history_sessions[i];

    free(ss->id);
    free(ss->parent_id);
    free(ss->lane);
    free(ss->lane_kind);
    free(ss->agent);
    free(ss->model);
    free(ss->provider);
    free(ss->variant);
    free(ss->title);
    free(ss->first_message);
    free(ss->last_message);
    free(ss->status);
    free(ss->last_turn);
    free(ss->subagents_filter);
    free(ss->view);
    free(ss->adapter_id);
    free(ss->buffer_id);
    free(ss->work);
  }
  free(v->history_sessions);
  v->history_sessions = NULL;
  v->n_history_sessions = 0;
  for (i = 0; i < v->n_files; i++) {
    free(v->files[i].path);
    free(v->files[i].view);
  }
  free(v->files);
  v->files = NULL;
  v->n_files = 0;
}

static void apply_view_delta(ServiceView *v, const JVal *d) {
  const JVal *ent;
  const JVal *lay;
  const JVal *dom;
  const char *vid;
  int i;

  if (!v || !d || d->kind != J_OBJ)
    return;
  if (jget(d, "seq"))
    v->seq = (int)jint(d, "seq", v->seq);
  if (jget(d, "active_view")) {
    free(v->active_view);
    v->active_view = dup_json_str(d, "active_view");
  }
  ent = jget(d, "entry");
  if (ent && ent->kind == J_OBJ) {
    vid = jstr(ent, "id");
    if (vid && vid[0]) {
      for (i = 0; i < v->n_entries; i++) {
        ServiceViewEntry ne;

        if (!v->entries[i].id || strcmp(v->entries[i].id, vid) != 0)
          continue;
        memset(&ne, 0, sizeof(ne));
        parse_view_entry_obj(&ne, ent);
        entry_clear(&v->entries[i]);
        v->entries[i] = ne;
        if (ne.buffer_name) {
          v->has_buffer = 1;
          free(v->buffer_name);
          v->buffer_name = xstrdup0(ne.buffer_name);
          v->modified = ne.modified;
          v->overwrite = ne.overwrite;
          v->has_point_offset = ne.has_point_offset;
          if (ne.has_point_offset)
            v->point = ne.point_offset;
          v->point_line = ne.point_line;
          v->point_col = ne.point_col;
        }
        break;
      }
    }
  }
  lay = jget(d, "layout");
  if (lay && lay->kind == J_OBJ)
    apply_view_layout_delta(v, lay);
  dom = jget(d, "domain");
  if (dom && dom->kind == J_OBJ) {
    clear_view_domain(v);
    parse_view_domain(v, dom);
  }
}

/* ---------- JSON request string helpers ---------- */

typedef struct {
  char *data;
  size_t len;
  size_t cap;
} StrBuf;

static int sb_reserve(StrBuf *b, size_t extra) {
  if (b->len + extra + 1 > b->cap) {
    size_t cap = b->cap ? b->cap : 256;
    char *next;

    while (cap < b->len + extra + 1)
      cap *= 2;
    next = realloc(b->data, cap);
    if (!next)
      return -1;
    b->data = next;
    b->cap = cap;
  }
  return 0;
}

static int sb_append(StrBuf *b, const char *s, size_t n) {
  if (sb_reserve(b, n) != 0)
    return -1;
  memcpy(b->data + b->len, s, n);
  b->len += n;
  b->data[b->len] = '\0';
  return 0;
}

static int sb_puts(StrBuf *b, const char *s) {
  return sb_append(b, s, strlen(s));
}

static int sb_json_string(StrBuf *b, const char *s) {
  static const char hex[] = "0123456789abcdef";
  const unsigned char *p = (const unsigned char *)(s ? s : "");

  if (sb_append(b, "\"", 1) != 0)
    return -1;
  for (; *p; p++) {
    if (*p == '"' || *p == '\\') {
      char pair[2] = { '\\', (char)*p };

      if (sb_append(b, pair, 2) != 0)
        return -1;
    }
    else if (*p == '\n') {
      if (sb_puts(b, "\\n") != 0)
        return -1;
    }
    else if (*p == '\r') {
      if (sb_puts(b, "\\r") != 0)
        return -1;
    }
    else if (*p == '\t') {
      if (sb_puts(b, "\\t") != 0)
        return -1;
    }
    else if (*p < 0x20) {
      char esc[6] = { '\\', 'u', '0', '0', hex[*p >> 4], hex[*p & 15] };

      if (sb_append(b, esc, 6) != 0)
        return -1;
    }
    else if (sb_append(b, (const char *)p, 1) != 0) {
      return -1;
    }
  }
  return sb_append(b, "\"", 1);
}

/* ---------- connection/state ---------- */

typedef struct {
  int used;
  int done;
  char *id;
  int ok;
  int seq;
  char code[80];
  char error[256];
} ServiceTracked;

struct ServiceClient {
  int fd;
  int next_id;
  int outstanding;
  int outstanding_sync;
  char *async_ids[SERVICE_CLIENT_MAX_ASYNC];
  int async_kinds[SERVICE_CLIENT_MAX_ASYNC];
  ServiceTracked tracked[SERVICE_CLIENT_MAX_TRACKED];
  ServiceSearchResult async_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS];
  int n_async_results;
  ServiceManResult man_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS];
  int n_man_results;
  ServiceVcResult vc_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS];
  int n_vc_results;
  ServiceDockerResult docker_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS];
  int n_docker_results;
  ServiceSymbolResult symbol_results[SERVICE_CLIENT_MAX_SYMBOL_RESULTS];
  int n_symbol_results;
  int closed;
  int view_changed;
  int external_event;
  char *rbuf;
  size_t rlen;
  size_t rcap;
  size_t rscan;
  ServiceView view;

  int last_response_ok;
  int last_response_has_view;
  char *last_response_id;
  char *last_code;
  char *last_error;
  int last_has_clipboard;
  char *last_clipboard_text;
  char *last_clipboard_action;
  ServiceDirResponse last_dir;
  ServiceGotoResponse last_goto;
  ServiceCutsResponse last_cuts;
  ServiceCandidates last_candidates;
  ServiceCodeConfig last_code_config;
  ServiceCodeMounts last_code_mounts;
  ServiceSaveAll last_save_all;
  ServiceCompare last_compare;
  ServiceWindowPrompt last_window_prompts[SERVICE_CLIENT_MAX_WINDOW_PROMPTS];
  int last_window_prompt_count;
  /* M7-T22 hello negotiation metadata. */
  int server_view_schema;
  char **server_caps;
  int n_server_caps;
  char **negotiated_caps;
  int n_negotiated_caps;
  int proc_access_granted;
  char proc_access_mode[16];
  int docker_access_present;
  int docker_access_granted;
  int docker_stop_granted;
  char docker_stop_policy[32];
  char docker_stop_reason[64];
  int apt_access_present;
  int apt_access_granted;
  /* M7-T23 view-point response offset. */
  int last_offset;
  int last_has_offset;
  /* Bred ext/outline fold-service response. */
  int last_has_outline;
  ServiceOutlineFold last_outline;
  /* M7-T22 bounded view-range responses/cache. */
  ServiceRange last_range;
  char *last_range_id;
  ServiceRange range_cache[SERVICE_CLIENT_RANGE_CACHE_CAP];
  int range_cache_next;
  ServiceErrorNav last_error_nav;
};

static void cap_list_clear(char ***list, int *n) {
  int i;

  if (!list || !n)
    return;
  for (i = 0; i < *n; i++)
    free((*list)[i]);
  free(*list);
  *list = NULL;
  *n = 0;
}

static void parse_cap_list(const JVal *arr, char ***out, int *n_out) {
  int i;

  cap_list_clear(out, n_out);
  if (!arr || arr->kind != J_ARR || arr->len <= 0)
    return;
  {
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_CAP_LIST)
      n = SERVICE_CLIENT_MAX_CAP_LIST;
    *out = calloc((size_t)n, sizeof(char *));
    if (!*out)
      return;
    for (i = 0; i < n; i++) {
      const JVal *it = arr->items[i];

      (*out)[i] = xstrdup0(it && it->kind == J_STR ? it->str : "");
    }
    *n_out = n;
  }
}

static int cap_list_has(char *const *list, int n, const char *cap) {
  int i;

  if (!list || !cap || !cap[0])
    return 0;
  for (i = 0; i < n; i++) {
    if (list[i] && strcmp(list[i], cap) == 0)
      return 1;
  }
  return 0;
}

void service_range_free(ServiceRange *r) {
  int i;

  if (!r)
    return;
  free(r->view_id);
  for (i = 0; i < r->n_lines; i++)
    free(r->lines[i]);
  free(r->lines);
  memset(r, 0, sizeof(*r));
}

void service_search_result_free(ServiceSearchResult *r) {
  int i;

  if (!r)
    return;
  free(r->request_id);
  free(r->search_id);
  free(r->path);
  free(r->mode);
  for (i = 0; i < r->n_matches; i++) {
    free(r->matches[i].path);
    free(r->matches[i].text);
    free(r->matches[i].name);
    free(r->matches[i].view_id);
  }
  free(r->matches);
  memset(r, 0, sizeof(*r));
}

void service_vc_result_free(ServiceVcResult *r) {
  int i;

  if (!r)
    return;
  free(r->request_id);
  free(r->vc_id);
  free(r->commit);
  free(r->commit_short);
  free(r->base);
  free(r->range);
  free(r->root);
  free(r->branch);
  free(r->head);
  free(r->upstream);
  free(r->remote);
  free(r->path);
  for (i = 0; i < r->n_lines; i++) {
    free(r->lines[i]);
    if (r->line_kinds)
      free(r->line_kinds[i]);
  }
  free(r->lines);
  free(r->line_kinds);
  for (i = 0; i < r->n_log_lines; i++)
    free(r->log_lines[i].text);
  free(r->log_lines);
  for (i = 0; i < r->n_hunks; i++) {
    free(r->hunks[i].header);
    free(r->hunks[i].path);
  }
  free(r->hunks);
  for (i = 0; i < r->n_files; i++) {
    free(r->files[i].path);
    free(r->files[i].orig_path);
  }
  free(r->files);
  for (i = 0; i < r->n_web_rows; i++) {
    free(r->web_rows[i].id);
    free(r->web_rows[i].owner_repo);
    free(r->web_rows[i].repo);
    free(r->web_rows[i].tag);
    free(r->web_rows[i].pr_state);
    free(r->web_rows[i].branch);
    free(r->web_rows[i].author);
    free(r->web_rows[i].approved_by);
    free(r->web_rows[i].reason);
    free(r->web_rows[i].subject);
    free(r->web_rows[i].updated);
    free(r->web_rows[i].url);
  }
  free(r->web_rows);
  for (i = 0; i < r->n_commits; i++) {
    free(r->commits[i].hash);
    free(r->commits[i].full_hash);
    free(r->commits[i].author);
    free(r->commits[i].date);
    free(r->commits[i].subject);
    free(r->commits[i].refs);
    {
      int j;

      for (j = 0; j < r->commits[i].n_body_lines; j++)
        free(r->commits[i].body_lines[j]);
      free(r->commits[i].body_lines);
    }
  }
  free(r->commits);
  memset(r, 0, sizeof(*r));
}

void service_man_result_free(ServiceManResult *r) {
  int i;

  if (!r)
    return;
  free(r->request_id);
  free(r->man_id);
  free(r->page);
  free(r->section);
  free(r->title);
  free(r->path);
  free(r->text);
  for (i = 0; i < r->n_lines; i++)
    free(r->lines[i]);
  free(r->lines);
  for (i = 0; i < r->n_sections; i++)
    free(r->sections[i].title);
  free(r->sections);
  for (i = 0; i < r->n_links; i++) {
    free(r->links[i].text);
    free(r->links[i].href);
    free(r->links[i].page);
    free(r->links[i].section);
  }
  free(r->links);
  free(r->spans);
  for (i = 0; i < r->n_ambiguous_sections; i++)
    free(r->ambiguous_sections[i]);
  free(r->ambiguous_sections);
  memset(r, 0, sizeof(*r));
}

static void dir_response_clear(ServiceDirResponse *r);
static void goto_response_clear(ServiceGotoResponse *r);
static void cuts_response_clear(ServiceCutsResponse *r);
static void candidates_clear(ServiceCandidates *r);
static void code_config_clear(ServiceCodeConfig *r);
static void code_mounts_clear(ServiceCodeMounts *r);
static void sc_log_escape(const char *src, char *dst, size_t cap);

static void window_prompts_clear(ServiceClient *c);

static void service_client_reset(ServiceClient *c) {
  int i;

  if (!c)
    return;
  if (c->fd >= 0)
    close(c->fd);
  c->fd = -1;
  c->next_id = 0;
  c->outstanding = 0;
  c->outstanding_sync = 0;
  for (i = 0; i < SERVICE_CLIENT_MAX_ASYNC; i++) {
    free(c->async_ids[i]);
    c->async_ids[i] = NULL;
    c->async_kinds[i] = 0;
  }
  for (i = 0; i < SERVICE_CLIENT_MAX_TRACKED; i++) {
    free(c->tracked[i].id);
    c->tracked[i].id = NULL;
    c->tracked[i].used = 0;
    c->tracked[i].done = 0;
  }
  for (i = 0; i < SERVICE_CLIENT_MAX_ASYNC_RESULTS; i++) {
    service_search_result_free(&c->async_results[i]);
    service_man_result_free(&c->man_results[i]);
    service_vc_result_free(&c->vc_results[i]);
    service_docker_result_free(&c->docker_results[i]);
  }
  for (i = 0; i < SERVICE_CLIENT_MAX_SYMBOL_RESULTS; i++)
    service_symbol_result_free(&c->symbol_results[i]);
  c->n_async_results = 0;
  c->n_man_results = 0;
  c->n_vc_results = 0;
  c->n_docker_results = 0;
  c->n_symbol_results = 0;
  c->closed = 0;
  c->view_changed = 0;
  c->external_event = 0;
  c->rlen = 0;
  c->rscan = 0;
  if (c->rbuf)
    c->rbuf[0] = '\0';
  view_clear(&c->view);
  c->last_response_ok = 0;
  c->last_response_has_view = 0;
  free(c->last_response_id);
  c->last_response_id = NULL;
  free(c->last_code);
  c->last_code = NULL;
  free(c->last_error);
  c->last_error = NULL;
  c->last_has_clipboard = 0;
  free(c->last_clipboard_text);
  c->last_clipboard_text = NULL;
  free(c->last_clipboard_action);
  c->last_clipboard_action = NULL;
  dir_response_clear(&c->last_dir);
  goto_response_clear(&c->last_goto);
  cuts_response_clear(&c->last_cuts);
  candidates_clear(&c->last_candidates);
  code_config_clear(&c->last_code_config);
  code_mounts_clear(&c->last_code_mounts);
  memset(&c->last_save_all, 0, sizeof(c->last_save_all));
  window_prompts_clear(c);
  memset(&c->last_compare, 0, sizeof(c->last_compare));
  c->server_view_schema = 0;
  cap_list_clear(&c->server_caps, &c->n_server_caps);
  cap_list_clear(&c->negotiated_caps, &c->n_negotiated_caps);
  c->proc_access_granted = 0;
  c->proc_access_mode[0] = '\0';
  c->docker_access_present = 0;
  c->docker_access_granted = 0;
  c->docker_stop_granted = 0;
  c->docker_stop_policy[0] = '\0';
  c->docker_stop_reason[0] = '\0';
  c->apt_access_present = 0;
  c->apt_access_granted = 0;
  c->last_offset = 0;
  c->last_has_offset = 0;
  c->last_has_outline = 0;
  memset(&c->last_outline, 0, sizeof(c->last_outline));
  memset(&c->last_error_nav, 0, sizeof(c->last_error_nav));
  service_range_free(&c->last_range);
  free(c->last_range_id);
  c->last_range_id = NULL;
  for (i = 0; i < SERVICE_CLIENT_RANGE_CACHE_CAP; i++)
    service_range_free(&c->range_cache[i]);
  c->range_cache_next = 0;
}

void service_client_close(ServiceClient *c) {
  service_client_reset(c);
}

int service_client_server_view_schema(const ServiceClient *c) {
  return c ? c->server_view_schema : 0;
}

int service_client_negotiated_schema(const ServiceClient *c) {
  if (!c)
    return 0;
  if (!c->server_view_schema && c->view.view_schema > 0)
    return c->view.view_schema;
  return c->server_view_schema;
}

int service_client_has_negotiated(const ServiceClient *c, const char *cap) {
  return c ? cap_list_has(c->negotiated_caps, c->n_negotiated_caps, cap) : 0;
}

int service_client_has_offered(const ServiceClient *c, const char *cap) {
  return c ? cap_list_has(c->server_caps, c->n_server_caps, cap) : 0;
}

int service_client_processes_granted(const ServiceClient *c) {
  return c ? c->proc_access_granted : 0;
}

const char *service_client_processes_access_mode(const ServiceClient *c) {
  return c && c->proc_access_mode[0] ? c->proc_access_mode : "";
}

int service_client_docker_access_present(const ServiceClient *c) {
  return c ? c->docker_access_present : 0;
}

int service_client_docker_granted(const ServiceClient *c) {
  if (!c)
    return 0;
  if (c->docker_access_present)
    return c->docker_access_granted;
  return service_client_has_negotiated(c, "docker") ||
         service_client_has_negotiated(c, "docker-actions");
}

int service_client_docker_stop_granted(const ServiceClient *c) {
  if (!service_client_docker_granted(c))
    return 0;
  if (c->docker_access_present)
    return c->docker_stop_granted;
  return 1;
}

const char *service_client_docker_stop_policy(const ServiceClient *c) {
  return c && c->docker_stop_policy[0] ? c->docker_stop_policy : "";
}

const char *service_client_docker_stop_reason(const ServiceClient *c) {
  return c && c->docker_stop_reason[0] ? c->docker_stop_reason : "";
}

int service_client_apt_access_present(const ServiceClient *c) {
  return c ? c->apt_access_present : 0;
}

int service_client_apt_granted(const ServiceClient *c) {
  if (!c)
    return 0;
  if (c->apt_access_present)
    return c->apt_access_granted;
  return service_client_has_negotiated(c, "apt");
}

static double now_ms(void) {
  struct timespec ts;

  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (double)ts.tv_sec * 1000.0 + (double)ts.tv_nsec / 1000000.0;
}

ServiceClient *service_client_new(void) {
  ServiceClient *c = calloc(1, sizeof(*c));

  if (!c)
    return NULL;
  c->fd = -1;
  return c;
}

void service_client_free(ServiceClient *c) {
  if (!c)
    return;
  service_client_reset(c);
  free(c->rbuf);
  c->rbuf = NULL;
  free(c->last_response_id);
  free(c->last_code);
  free(c->last_error);
  free(c->last_clipboard_text);
  free(c->last_clipboard_action);
  dir_response_clear(&c->last_dir);
  goto_response_clear(&c->last_goto);
  cuts_response_clear(&c->last_cuts);
  candidates_clear(&c->last_candidates);
  code_config_clear(&c->last_code_config);
  code_mounts_clear(&c->last_code_mounts);
  free(c);
}

static int write_all_fd(int fd, const char *data, size_t len) {
  while (len > 0) {
    ssize_t n = write(fd, data, len);

    if (n < 0) {
      if (errno == EINTR)
        continue;
      if (errno == EAGAIN || errno == EWOULDBLOCK) {
        struct pollfd pfd;

        pfd.fd = fd;
        pfd.events = POLLOUT;
        pfd.revents = 0;
        if (poll(&pfd, 1, 5000) <= 0)
          return -1;
        continue;
      }
      return -1;
    }
    data += n;
    len -= (size_t)n;
  }
  return 0;
}

static int send_line_fd(int fd, const char *line) {
  StrBuf b;
  int rc;

  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, line) != 0 || sb_puts(&b, "\n") != 0) {
    free(b.data);
    return -1;
  }
  rc = write_all_fd(fd, b.data, b.len);
  free(b.data);
  return rc;
}

static void set_str(char **dst, const char *src) {
  free(*dst);
  *dst = xstrdup0(src ? src : "");
}

static void dir_response_clear(ServiceDirResponse *r) {
  if (!r)
    return;
  free(r->action);
  free(r->path);
  free(r->target);
  free(r->mode);
  free(r->link_target);
  memset(r, 0, sizeof(*r));
}

static void goto_response_clear(ServiceGotoResponse *r) {
  if (!r)
    return;
  free(r->word);
  free(r->path);
  memset(r, 0, sizeof(*r));
}

static void cuts_response_clear(ServiceCutsResponse *r) {
  int i;

  if (!r)
    return;
  for (i = 0; i < SERVICE_CLIENT_MAX_CUTS; i++) {
    free(r->entries[i].text);
    r->entries[i].text = NULL;
  }
  memset(r, 0, sizeof(*r));
}

static void cuts_response_parse(ServiceCutsResponse *r, const JVal *root,
                                const char *idstr, int ok) {
  const JVal *arr;
  int i;

  if (!r || !root)
    return;
  cuts_response_clear(r);
  arr = jget(root, "cuts");
  if (!arr || arr->kind != J_ARR)
    return;
  r->present = 1;
  r->total_bytes = (int)jint(root, "total_bytes", 0);
  r->max_entries = (int)jint(root, "max_entries", 0);
  r->max_entry_bytes = (int)jint(root, "max_entry_bytes", 0);
  r->max_bytes = (int)jint(root, "max_bytes", 0);
  r->preview_bytes = (int)jint(root, "preview_bytes", 0);
  for (i = 0; i < arr->len && r->count < SERVICE_CLIENT_MAX_CUTS; i++) {
    const JVal *it = arr->items[i];
    const char *text;
    ServiceCutEntry *e;

    if (!it || it->kind != J_OBJ)
      continue;
    e = &r->entries[r->count];
    text = jstr(it, "text");
    e->text = xstrdup0(text ? text : "");
    e->bytes = (int)jint(it, "bytes", 0);
    e->truncated = jbool(it, "truncated", 0);
    r->count++;
  }
  if (arr->len > r->count)
    r->truncated = 1;
  printf("info service_cuts id=%s ok=%d count=%d total_bytes=%d "
         "preview_bytes=%d truncated=%d\n",
         idstr ? idstr : "", ok ? 1 : 0, r->count, r->total_bytes,
         r->preview_bytes, r->truncated);
  fflush(stdout);
}

static void candidates_clear(ServiceCandidates *r) {
  int i;

  if (!r)
    return;
  free(r->op);
  free(r->query_id);
  free(r->word);
  free(r->provider);
  free(r->selected_id);
  free(r->selected_name);
  free(r->selected_path);
  for (i = 0; i < r->n_candidates; i++) {
    ServiceCandidate *it = &r->items[i];

    free(it->id);
    free(it->name);
    free(it->kind);
    free(it->role);
    free(it->scope);
    free(it->scope_kind);
    free(it->root_id);
    free(it->root_path);
    free(it->path);
    free(it->root_rel_path);
    free(it->provider);
    free(it->provider_detail);
  }
  free(r->items);
  memset(r, 0, sizeof(*r));
}

static void candidates_parse(ServiceCandidates *r, const JVal *root, int ok) {
  const JVal *arr;
  const JVal *sel;
  const char *st;
  int i;
  int n;

  memset(r, 0, sizeof(*r));
  if (!root || root->kind != J_OBJ)
    return;
  arr = jget(root, "candidates");
  st = jstr(root, "status");
  if (!arr && !st && !jget(root, "query_id"))
    return;
  if (arr && !st && !jget(root, "query_id") && !jget(root, "word") &&
      !jget(root, "candidate_count") && !jget(root, "providers"))
    return; /* unrelated candidates array (e.g. code-mounts) */
  r->present = 1;
  r->ok = ok;
  if (st && st[0])
    snprintf(r->status, sizeof(r->status), "%.31s", st);
  r->op = xstrdup_cap(jstr(root, "op"), 64);
  r->query_id = xstrdup_cap(jstr(root, "query_id"), 64);
  r->word = xstrdup_cap(jstr(root, "word"), 256);
  r->provider = xstrdup_cap(jstr(root, "provider"), 64);
  r->opened = jbool(root, "opened", 0);
  r->ambiguous = jbool(root, "ambiguous", 0);
  r->timed_out = jbool(root, "timed_out", 0);
  r->cancelled = jbool(root, "cancelled", 0);
  r->stale = jbool(root, "stale", 0);
  r->truncated = jbool(root, "truncated", 0);
  r->candidate_count = (int)jint(root, "candidate_count", 0);
  r->index_revision = jint(root, "index_revision", 0);
  r->revision = jint(root, "revision", 0);
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    n = arr->len;
    if (n > SERVICE_CLIENT_MAX_CANDIDATES)
      n = SERVICE_CLIENT_MAX_CANDIDATES;
    r->items = calloc((size_t)n, sizeof(ServiceCandidate));
    if (r->items) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceCandidate *c = &r->items[i];

        if (!it || it->kind != J_OBJ) {
          c->id = xstrdup0("");
          c->name = xstrdup0("");
          c->kind = xstrdup0("unknown");
          c->role = xstrdup0("definition");
          c->scope = xstrdup0("");
          c->scope_kind = xstrdup0("");
          c->root_id = xstrdup0("root-0");
          c->root_path = xstrdup0(".");
          c->path = xstrdup0("");
          c->root_rel_path = xstrdup0("");
          c->provider = xstrdup0("tags");
          c->provider_detail = xstrdup0("");
          r->n_candidates++;
          continue;
        }
        c->id = xstrdup_cap(jstr(it, "id"), 64);
        c->name = xstrdup_cap(jstr(it, "name"), 256);
        c->kind = xstrdup_cap(jstr(it, "kind"), 32);
        c->role = xstrdup_cap(jstr(it, "role"), 32);
        c->scope = xstrdup_cap(jstr(it, "scope"), 256);
        c->scope_kind = xstrdup_cap(jstr(it, "scope_kind"), 32);
        c->root_id = xstrdup_cap(jstr(it, "root_id"), 16);
        c->root_path = xstrdup_cap(jstr(it, "root_path"), 512);
        c->path = xstrdup_cap(jstr(it, "path"), 4096);
        c->root_rel_path = xstrdup_cap(jstr(it, "root_rel_path"), 4096);
        c->provider = xstrdup_cap(jstr(it, "provider"), 32);
        c->provider_detail = xstrdup_cap(jstr(it, "provider_detail"), 64);
        c->line = (int)jint(it, "line", 0);
        c->col = (int)jint(it, "col", 0);
        c->confidence = jnum(it, "confidence", 0.0);
        c->rank = (int)jint(it, "rank", i + 1);
        r->n_candidates++;
      }
    }
  }
  sel = jget(root, "selected");
  if (sel && sel->kind == J_OBJ) {
    r->selected_id = xstrdup_cap(jstr(sel, "id"), 64);
    r->selected_name = xstrdup_cap(jstr(sel, "name"), 256);
    r->selected_path = xstrdup_cap(jstr(sel, "path"), 4096);
    r->selected_line = (int)jint(sel, "line", 0);
    r->selected_col = (int)jint(sel, "col", 0);
  }
}

void service_symbol_result_free(ServiceSymbolResult *r) {
  if (!r)
    return;
  free(r->request_id);
  candidates_clear(&r->candidates);
  memset(r, 0, sizeof(*r));
}

static void symbol_result_queue(ServiceClient *c, ServiceSymbolResult *r) {
  if (!c || !r)
    return;
  if (c->n_symbol_results >= SERVICE_CLIENT_MAX_SYMBOL_RESULTS) {
    service_symbol_result_free(&c->symbol_results[0]);
    memmove(&c->symbol_results[0], &c->symbol_results[1],
            (size_t)(SERVICE_CLIENT_MAX_SYMBOL_RESULTS - 1) *
                sizeof(c->symbol_results[0]));
    c->n_symbol_results = SERVICE_CLIENT_MAX_SYMBOL_RESULTS - 1;
    memset(&c->symbol_results[c->n_symbol_results], 0,
           sizeof(c->symbol_results[0]));
  }
  c->symbol_results[c->n_symbol_results++] = *r;
  memset(r, 0, sizeof(*r));
}

static void sc_log_symbol_response(const ServiceSymbolResult *r,
                                   long long seq) {
  const ServiceCandidates *c = r ? &r->candidates : NULL;

  if (!r || !c)
    return;
  printf("info service_symbol_response id=%s ok=%d seq=%lld status=%s "
         "candidate_count=%d shown=%d truncated=%d timed_out=%d cancelled=%d "
         "stale=%d query_id=%s opened=%d code=%s index_revision=%lld\n",
         r->request_id ? r->request_id : "", c->ok ? 1 : 0, seq,
         c->status[0] ? c->status : (c->ok ? "ok" : "error"),
         c->candidate_count, c->n_candidates, c->truncated, c->timed_out,
         c->cancelled, c->stale, c->query_id ? c->query_id : "",
         c->opened, c->status[0] ? "" : "error", c->index_revision);
  fflush(stdout);
}

static void code_config_clear(ServiceCodeConfig *r) {
  int i;
  int j;

  if (!r)
    return;
  free(r->action);
  free(r->adapter);
  free(r->adapter_id);
  free(r->session_id);
  free(r->agent);
  free(r->model);
  free(r->provider);
  free(r->variant);
  free(r->status);
  for (i = 0; i < r->n_agents; i++) {
    free(r->agents[i].id);
    free(r->agents[i].name);
    free(r->agents[i].mode);
    free(r->agents[i].description);
  }
  free(r->agents);
  for (i = 0; i < r->n_providers; i++) {
    free(r->providers[i].id);
    free(r->providers[i].name);
  }
  free(r->providers);
  for (i = 0; i < r->n_models; i++) {
    ServiceCodeModel *m = &r->models[i];

    free(m->id);
    free(m->provider_id);
    free(m->name);
    free(m->status);
    for (j = 0; j < m->n_variants; j++)
      free(m->variants[j]);
    free(m->variants);
  }
  free(r->models);
  memset(r, 0, sizeof(*r));
}

static void code_mounts_clear(ServiceCodeMounts *r) {
  int i;

  if (!r)
    return;
  free(r->create_mode);
  free(r->work);
  for (i = 0; i < r->n_candidates; i++) {
    free(r->candidates[i].path);
    free(r->candidates[i].label);
  }
  free(r->candidates);
  for (i = 0; i < r->n_defaults; i++)
    free(r->defaults[i]);
  free(r->defaults);
  memset(r, 0, sizeof(*r));
}

static void parse_code_mounts_response(ServiceCodeMounts *cm,
                                       const JVal *root, int ok) {
  const JVal *cands = jget(root, "candidates");
  const JVal *defs = jget(root, "defaults");
  const char *mode = jstr(root, "create_mode");
  const JVal *cont = jget(root, "container");

  code_mounts_clear(cm);
  if (!mode && !cont &&
      !(cands && cands->kind == J_ARR && defs && defs->kind == J_ARR))
    return;
  cm->present = 1;
  cm->ok = ok ? 1 : 0;
  cm->container = jbool(root, "container", 0);
  cm->create_mode = xstrdup0(mode);
  cm->work = dup_json_str(root, "work");
  if (cands && cands->kind == J_ARR && cands->len > 0) {
    int n = cands->len;
    int i;

    if (n > SERVICE_CLIENT_MAX_CODE_MOUNTS)
      n = SERVICE_CLIENT_MAX_CODE_MOUNTS;
    cm->candidates = calloc((size_t)n, sizeof(ServiceCodeMountCandidate));
    if (cm->candidates) {
      cm->n_candidates = n;
      for (i = 0; i < n; i++) {
        const JVal *it = cands->items[i];
        ServiceCodeMountCandidate *m = &cm->candidates[i];

        if (!it || it->kind != J_OBJ)
          continue;
        m->path = dup_json_str(it, "path");
        m->label = dup_json_str(it, "label");
        if (!m->label || !m->label[0]) {
          free(m->label);
          m->label = xstrdup0(m->path);
        }
        m->ro = jint(it, "ro", 0) ? 1 : 0;
        m->value = jget(it, "value") ? (jint(it, "value", 1) ? 1 : 0) : 1;
      }
    }
  }
  if (defs && defs->kind == J_ARR && defs->len > 0) {
    int n = defs->len;
    int i;

    if (n > SERVICE_CLIENT_MAX_CODE_MOUNTS)
      n = SERVICE_CLIENT_MAX_CODE_MOUNTS;
    cm->defaults = calloc((size_t)n, sizeof(char *));
    if (cm->defaults) {
      cm->n_defaults = n;
      for (i = 0; i < n; i++) {
        const JVal *v = defs->items[i];

        cm->defaults[i] = xstrdup0(v && v->kind == J_STR ? v->str : "");
      }
    }
  }
  {
    char mdbuf[64];

    sc_log_escape(cm->create_mode ? cm->create_mode : "", mdbuf,
                  sizeof(mdbuf));
    printf("info service_code_mounts ok=%d create_mode=%s container=%d "
           "candidates=%d defaults=%d\n",
           cm->ok, mdbuf, cm->container, cm->n_candidates, cm->n_defaults);
    fflush(stdout);
  }
}

static void parse_code_config_response(ServiceCodeConfig *cc,
                                       const JVal *root, int ok) {
  const char *action = jstr(root, "action");
  const JVal *agents = jget(root, "agents");
  const JVal *providers = jget(root, "providers");
  const JVal *models = jget(root, "models");
  int config_action = 0;

  code_config_clear(cc);
  if (!action && !agents && !providers && !models)
    return;
  if (action &&
      (strcmp(action, "list") == 0 || strcmp(action, "status") == 0 ||
       strcmp(action, "session.agent") == 0 ||
       strcmp(action, "session.model") == 0))
    config_action = 1;
  if (!config_action && !agents && !providers && !models)
    return;
  cc->present = 1;
  cc->ok = ok ? 1 : 0;
  cc->action = dup_json_str(root, "action");
  cc->adapter = dup_json_str(root, "adapter");
  cc->adapter_id = dup_json_str(root, "adapter_id");
  cc->session_id = dup_json_str(root, "session_id");
  cc->agent = dup_json_str(root, "agent");
  cc->model = dup_json_str(root, "model");
  cc->provider = dup_json_str(root, "provider");
  cc->variant = dup_json_str(root, "variant");
  cc->status = dup_json_str(root, "status");
  if (agents && agents->kind == J_ARR && agents->len > 0) {
    int n = agents->len;
    int i;

    if (n > SERVICE_CLIENT_MAX_CODE_AGENTS)
      n = SERVICE_CLIENT_MAX_CODE_AGENTS;
    cc->agents = calloc((size_t)n, sizeof(ServiceCodeAgent));
    if (cc->agents) {
      cc->n_agents = n;
      for (i = 0; i < n; i++) {
        const JVal *it = agents->items[i];
        ServiceCodeAgent *a = &cc->agents[i];

        if (!it || it->kind != J_OBJ)
          continue;
        a->id = dup_json_str(it, "id");
        a->name = dup_json_str(it, "name");
        a->mode = dup_json_str(it, "mode");
        a->description = dup_json_str(it, "description");
        a->hidden = jbool(it, "hidden", 0);
      }
    }
  }
  if (providers && providers->kind == J_ARR && providers->len > 0) {
    int n = providers->len;
    int i;

    if (n > SERVICE_CLIENT_MAX_CODE_PROVIDERS)
      n = SERVICE_CLIENT_MAX_CODE_PROVIDERS;
    cc->providers = calloc((size_t)n, sizeof(ServiceCodeProvider));
    if (cc->providers) {
      cc->n_providers = n;
      for (i = 0; i < n; i++) {
        const JVal *it = providers->items[i];
        ServiceCodeProvider *p = &cc->providers[i];

        if (!it || it->kind != J_OBJ)
          continue;
        p->id = dup_json_str(it, "id");
        p->name = dup_json_str(it, "name");
      }
    }
  }
  if (models && models->kind == J_ARR && models->len > 0) {
    int n = models->len;
    int i;

    if (n > SERVICE_CLIENT_MAX_CODE_MODELS)
      n = SERVICE_CLIENT_MAX_CODE_MODELS;
    cc->models = calloc((size_t)n, sizeof(ServiceCodeModel));
    if (cc->models) {
      cc->n_models = n;
      for (i = 0; i < n; i++) {
        const JVal *it = models->items[i];
        const JVal *vars;
        ServiceCodeModel *m = &cc->models[i];

        if (!it || it->kind != J_OBJ)
          continue;
        m->id = dup_json_str(it, "id");
        m->provider_id = dup_json_str(it, "provider_id");
        m->name = dup_json_str(it, "name");
        m->status = dup_json_str(it, "status");
        m->enabled = jbool(it, "enabled", 1);
        vars = jget(it, "variants");
        if (vars && vars->kind == J_ARR && vars->len > 0) {
          int vn = vars->len;
          int j;

          if (vn > SERVICE_CLIENT_MAX_CODE_VARIANTS)
            vn = SERVICE_CLIENT_MAX_CODE_VARIANTS;
          m->variants = calloc((size_t)vn, sizeof(char *));
          if (m->variants) {
            m->n_variants = vn;
            for (j = 0; j < vn; j++) {
              const JVal *v = vars->items[j];

              m->variants[j] = xstrdup0(v && v->kind == J_STR ? v->str : "");
            }
          }
        }
      }
    }
  }
  {
    char abuf[128], adbuf[128], sidbuf[160], agbuf[96], mobuf[128];
    char prbuf[128], vabuf[64];

    sc_log_escape(cc->action ? cc->action : "", abuf, sizeof(abuf));
    sc_log_escape(cc->adapter ? cc->adapter : "", adbuf, sizeof(adbuf));
    sc_log_escape(cc->session_id ? cc->session_id : "", sidbuf,
                  sizeof(sidbuf));
    sc_log_escape(cc->agent ? cc->agent : "", agbuf, sizeof(agbuf));
    sc_log_escape(cc->model ? cc->model : "", mobuf, sizeof(mobuf));
    sc_log_escape(cc->provider ? cc->provider : "", prbuf, sizeof(prbuf));
    sc_log_escape(cc->variant ? cc->variant : "", vabuf, sizeof(vabuf));
    printf("info service_code_config action=%s ok=%d adapter=%s "
           "adapter_id=%s session=%s agent=%s model=%s provider=%s "
           "variant=%s agents=%d providers=%d models=%d\n",
           abuf, cc->ok, adbuf, cc->adapter_id ? cc->adapter_id : "",
           sidbuf, agbuf, mobuf, prbuf, vabuf, cc->n_agents,
           cc->n_providers, cc->n_models);
    fflush(stdout);
  }
}

static void sc_log_escape(const char *src, char *dst, size_t cap) {
  size_t n = 0;
  const unsigned char *p = (const unsigned char *)(src ? src : "");

  while (*p && n + 8 < cap) {
    if (*p == '\n')
      n += (size_t)snprintf(dst + n, cap - n, "\\n");
    else if (*p == '\t')
      n += (size_t)snprintf(dst + n, cap - n, "\\t");
    else if (*p == '\r')
      n += (size_t)snprintf(dst + n, cap - n, "\\r");
    else if (*p == '"')
      n += (size_t)snprintf(dst + n, cap - n, "\\\"");
    else if (*p == '\\')
      n += (size_t)snprintf(dst + n, cap - n, "\\\\");
    else if (*p < 0x20)
      n += (size_t)snprintf(dst + n, cap - n, " ");
    else
      dst[n++] = (char)*p;
    p++;
  }
  dst[n] = '\0';
}

static char *id_to_string(const JVal *v) {
  char buf[64];

  if (!v)
    return xstrdup0("");
  if (v->kind == J_STR)
    return xstrdup0(v->str);
  if (v->kind == J_NUM) {
    snprintf(buf, sizeof(buf), "%lld", v->inum);
    return xstrdup0(buf);
  }
  return xstrdup0("");
}

static int async_id_find(const ServiceClient *c, const char *id) {
  int i;

  if (!c || !id || !id[0])
    return -1;
  for (i = 0; i < SERVICE_CLIENT_MAX_ASYNC; i++) {
    if (c->async_ids[i] && strcmp(c->async_ids[i], id) == 0)
      return i;
  }
  return -1;
}

static void async_id_clear(ServiceClient *c, int slot) {
  if (!c || slot < 0 || slot >= SERVICE_CLIENT_MAX_ASYNC)
    return;
  free(c->async_ids[slot]);
  c->async_ids[slot] = NULL;
}

static void search_result_parse(ServiceSearchResult *r, const JVal *root,
                                const char *idstr) {
  const char *code;
  const char *status;
  const JVal *ms;

  memset(r, 0, sizeof(*r));
  r->valid = 1;
  r->ok = jbool(root, "ok", 0);
  r->request_id = xstrdup0(idstr ? idstr : "");
  r->code[0] = '\0';
  r->status[0] = '\0';
  code = jstr(root, "code");
  if (code)
    snprintf(r->code, sizeof(r->code), "%.60s", code);
  if (!r->ok) {
    snprintf(r->status, sizeof(r->status), "%s", "error");
    return;
  }
  r->search_id = xstrdup_cap(jstr(root, "search_id"), 256);
  r->path = xstrdup_cap(jstr(root, "path"), SERVICE_CLIENT_SEARCH_PATH_CAP);
  r->mode = xstrdup_cap(jstr(root, "mode"), 32);
  if (jstr(root, "scope"))
    snprintf(r->scope, sizeof(r->scope), "%.15s", jstr(root, "scope"));
  r->case_sensitive = jbool(root, "case_sensitive", 1);
  r->limit = (int)jint(root, "limit", 0);
  r->match_count = (int)jint(root, "match_count", 0);
  r->truncated = jbool(root, "truncated", 0);
  r->per_file_capped = jbool(root, "per_file_capped", 0);
  r->scan_truncated = jbool(root, "scan_truncated", 0);
  r->files_scanned = (int)jint(root, "files_scanned", 0);
  r->files_skipped_binary = (int)jint(root, "files_skipped_binary", 0);
  r->files_skipped_large = (int)jint(root, "files_skipped_large", 0);
  r->files_skipped_symlink = (int)jint(root, "files_skipped_symlink", 0);
  r->files_skipped_other = (int)jint(root, "files_skipped_other", 0);
  r->bytes_scanned = jint(root, "bytes_scanned", 0);
  r->timed_out = jbool(root, "timed_out", 0);
  r->cancelled = jbool(root, "cancelled", 0);
  r->timeout_ms = (int)jint(root, "timeout_ms", 0);
  status = jstr(root, "status");
  if (status && status[0])
    snprintf(r->status, sizeof(r->status), "%.31s", status);
  else
    snprintf(r->status, sizeof(r->status), "%s",
             r->timed_out ? "timed_out" : r->cancelled ? "cancelled"
                                                       : "complete");
  ms = jget(root, "matches");
  if (ms && ms->kind == J_ARR && ms->len > 0) {
    int i;
    int n = ms->len;

    if (n > SERVICE_CLIENT_MAX_SEARCH_MATCHES)
      n = SERVICE_CLIENT_MAX_SEARCH_MATCHES;
    r->matches = calloc((size_t)n, sizeof(ServiceSearchMatch));
    if (r->matches) {
      for (i = 0; i < n; i++) {
        const JVal *it = ms->items[i];
        ServiceSearchMatch *m = &r->matches[i];

        if (!it || it->kind != J_OBJ) {
          m->path = xstrdup0("");
          m->text = xstrdup0("");
          m->name = xstrdup0("");
          m->view_id = xstrdup0("");
          r->n_matches++;
          continue;
        }
        m->path = xstrdup_cap(jstr(it, "path"), SERVICE_CLIENT_SEARCH_PATH_CAP);
        m->line = (int)jint(it, "line", 1);
        m->col = (int)jint(it, "col", 1);
        m->text = xstrdup_cap(jstr(it, "text"), SERVICE_CLIENT_SEARCH_TEXT_CAP);
        m->line_truncated = jbool(it, "line_truncated", 0);
        m->name = xstrdup_cap(jstr(it, "name"), SERVICE_CLIENT_SEARCH_PATH_CAP);
        m->view_id = xstrdup_cap(jstr(it, "view_id"), 128);
        m->buffer_id = (int)jint(it, "buffer_id", 0);
        m->row = (int)jint(it, "row", 0);
        m->offset = (int)jint(it, "offset", 0);
        r->n_matches++;
      }
    }
  }
}

static void search_result_queue(ServiceClient *c, ServiceSearchResult *r) {
  if (!c || !r)
    return;
  if (c->n_async_results >= SERVICE_CLIENT_MAX_ASYNC_RESULTS) {
    service_search_result_free(&c->async_results[0]);
    memmove(&c->async_results[0], &c->async_results[1],
            (size_t)(SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1) *
                sizeof(c->async_results[0]));
    c->n_async_results = SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1;
    memset(&c->async_results[c->n_async_results], 0,
           sizeof(c->async_results[0]));
  }
  c->async_results[c->n_async_results++] = *r;
  memset(r, 0, sizeof(*r));
}

static void sc_log_search_response(const ServiceClient *c,
                                   const ServiceSearchResult *r,
                                   long long seq) {
  (void)c;
  if (r->ok)
    printf("info service_response id=%s ok=1 seq=%lld\n",
           r->request_id ? r->request_id : "", seq);
  else
    printf("info service_response id=%s ok=0 seq=%lld code=%s error=\"\"\n",
           r->request_id ? r->request_id : "", seq, r->code);
  printf("info service_search_response id=%s ok=%d status=%s count=%d "
         "matches=%d truncated=%d per_file_capped=%d scan_truncated=%d "
         "timed_out=%d cancelled=%d files_scanned=%d "
         "files_skipped_binary=%d files_skipped_large=%d "
         "files_skipped_symlink=%d files_skipped_other=%d bytes_scanned=%lld "
         "timeout_ms=%d code=%s\n",
         r->request_id ? r->request_id : "", r->ok,
         r->status[0] ? r->status : (r->ok ? "complete" : "error"),
         r->match_count, r->n_matches, r->truncated, r->per_file_capped,
         r->scan_truncated, r->timed_out, r->cancelled, r->files_scanned,
         r->files_skipped_binary, r->files_skipped_large,
         r->files_skipped_symlink, r->files_skipped_other,
         r->bytes_scanned, r->timeout_ms, r->code);
  fflush(stdout);
}

static void man_result_parse(ServiceManResult *r, const JVal *root,
                             const char *idstr) {
  const char *code;
  const char *status;
  const JVal *arr;

  memset(r, 0, sizeof(*r));
  r->valid = 1;
  r->ok = jbool(root, "ok", 0);
  r->request_id = xstrdup0(idstr ? idstr : "");
  code = jstr(root, "code");
  if (code)
    snprintf(r->code, sizeof(r->code), "%.60s", code);
  if (!r->ok) {
    snprintf(r->status, sizeof(r->status), "%s", "error");
    arr = jget(root, "sections");
    if (arr && arr->kind == J_ARR && arr->len > 0) {
      int i;
      int n = arr->len;

      if (n > SERVICE_CLIENT_MAX_MAN_AMBIG_SECTIONS)
        n = SERVICE_CLIENT_MAX_MAN_AMBIG_SECTIONS;
      r->ambiguous_sections = calloc((size_t)n, sizeof(char *));
      if (r->ambiguous_sections) {
        for (i = 0; i < n; i++) {
          const JVal *it = arr->items[i];

          r->ambiguous_sections[i] =
              xstrdup_cap(it && it->kind == J_STR ? it->str : "", 32);
          r->n_ambiguous_sections++;
        }
      }
    }
    return;
  }
  r->man_id = xstrdup_cap(jstr(root, "man_id"), 64);
  r->page = xstrdup_cap(jstr(root, "page"), SERVICE_CLIENT_MAN_PAGE_CAP);
  r->section =
      xstrdup_cap(jstr(root, "section"), SERVICE_CLIENT_MAN_SECTION_CAP);
  r->title = xstrdup_cap(jstr(root, "title"), SERVICE_CLIENT_MAN_TITLE_CAP);
  r->path = xstrdup_cap(jstr(root, "path"), SERVICE_CLIENT_MAN_PATH_CAP);
  r->truncated = jbool(root, "truncated", 0);
  r->truncated_bytes = jbool(root, "truncated_bytes", 0);
  r->truncated_lines = jbool(root, "truncated_lines", 0);
  r->truncated_width = jbool(root, "truncated_width", 0);
  r->links_truncated = jbool(root, "links_truncated", 0);
  r->sections_truncated = jbool(root, "sections_truncated", 0);
  r->spans_truncated = jbool(root, "spans_truncated", 0);
  r->timed_out = jbool(root, "timed_out", 0);
  r->cancelled = jbool(root, "cancelled", 0);
  r->timeout_ms = (int)jint(root, "timeout_ms", 0);
  r->output_bytes = (int)jint(root, "output_bytes", 0);
  r->line_count = (int)jint(root, "line_count", 0);
  status = jstr(root, "status");
  if (status && status[0])
    snprintf(r->status, sizeof(r->status), "%.31s", status);
  else
    snprintf(r->status, sizeof(r->status), "%s",
             r->timed_out ? "timed_out" : r->cancelled ? "cancelled" : "ok");
  r->text = xstrdup_cap(jstr(root, "text"), SERVICE_CLIENT_MAN_TEXT_CAP);
  arr = jget(root, "lines");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_MAN_LINES)
      n = SERVICE_CLIENT_MAX_MAN_LINES;
    r->lines = calloc((size_t)n, sizeof(char *));
    if (r->lines) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];

        r->lines[i] = xstrdup_cap(it && it->kind == J_STR ? it->str : "",
                                  SERVICE_CLIENT_MAN_LINE_CAP);
        r->n_lines++;
      }
    }
  }
  arr = jget(root, "sections");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_MAN_SECTIONS)
      n = SERVICE_CLIENT_MAX_MAN_SECTIONS;
    r->sections = calloc((size_t)n, sizeof(ServiceManSection));
    if (r->sections) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceManSection *s = &r->sections[i];

        if (!it || it->kind != J_OBJ) {
          s->title = xstrdup0("");
          r->n_sections++;
          continue;
        }
        s->title = xstrdup_cap(jstr(it, "title"), 256);
        s->line = (int)jint(it, "line", 0);
        s->level = (int)jint(it, "level", 1);
        r->n_sections++;
      }
    }
  }
  arr = jget(root, "links");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_MAN_LINKS)
      n = SERVICE_CLIENT_MAX_MAN_LINKS;
    r->links = calloc((size_t)n, sizeof(ServiceManLink));
    if (r->links) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceManLink *l = &r->links[i];

        if (!it || it->kind != J_OBJ) {
          l->text = xstrdup0("");
          l->href = xstrdup0("");
          l->page = xstrdup0("");
          l->section = xstrdup0("");
          r->n_links++;
          continue;
        }
        l->text = xstrdup_cap(jstr(it, "text"),
                              SERVICE_CLIENT_MAN_LINK_TEXT_CAP);
        l->href = xstrdup_cap(jstr(it, "href"),
                              SERVICE_CLIENT_MAN_HREF_CAP);
        l->page = xstrdup_cap(jstr(it, "page"),
                              SERVICE_CLIENT_MAN_PAGE_CAP);
        l->section = xstrdup_cap(jstr(it, "section"),
                                 SERVICE_CLIENT_MAN_SECTION_CAP);
        l->line = (int)jint(it, "line", 0);
        r->n_links++;
      }
    }
  }
  arr = jget(root, "spans");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int cap = arr->len;

    if (cap > SERVICE_CLIENT_MAX_MAN_SPANS)
      cap = SERVICE_CLIENT_MAX_MAN_SPANS;
    r->spans = calloc((size_t)cap, sizeof(ServiceManSpan));
    if (r->spans) {
      for (i = 0; i < arr->len && r->n_spans < cap; i++) {
        const JVal *it = arr->items[i];
        const char *style;
        const char *color;
        const char *line_text;
        long long line;
        long long start;
        long long end;
        ServiceManSpan sp;

        if (!it || it->kind != J_OBJ)
          continue;
        line = jint(it, "line", -1);
        start = jint(it, "start", -1);
        end = jint(it, "end", -1);
        style = jstr(it, "style");
        if (line < 0 || line >= (long long)r->n_lines)
          continue;
        if (start < 0 || end <= start)
          continue;
        line_text = r->lines[line] ? r->lines[line] : "";
        if (start > (long long)strlen(line_text))
          continue;
        if (end > (long long)strlen(line_text))
          end = (long long)strlen(line_text);
        if (end <= start)
          continue;
        if (!style || !style[0])
          continue;
        color = jstr(it, "color");
        memset(&sp, 0, sizeof(sp));
        sp.line = (int)line;
        sp.start = (int)start;
        sp.end = (int)end;
        snprintf(sp.style, sizeof(sp.style), "%.31s", style);
        if (color)
          snprintf(sp.color, sizeof(sp.color), "%.23s", color);
        r->spans[r->n_spans++] = sp;
      }
    }
  }
}

static void man_result_queue(ServiceClient *c, ServiceManResult *r) {
  if (!c || !r)
    return;
  if (c->n_man_results >= SERVICE_CLIENT_MAX_ASYNC_RESULTS) {
    service_man_result_free(&c->man_results[0]);
    memmove(&c->man_results[0], &c->man_results[1],
            (size_t)(SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1) *
                sizeof(c->man_results[0]));
    memset(&c->man_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1], 0,
           sizeof(c->man_results[0]));
    c->n_man_results = SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1;
  }
  memset(&c->man_results[c->n_man_results], 0, sizeof(c->man_results[0]));
  c->man_results[c->n_man_results++] = *r;
  memset(r, 0, sizeof(*r));
}

static void vc_result_parse(ServiceVcResult *r, const JVal *root,
                            const char *idstr) {
  const char *code;
  const char *status;
  const JVal *arr;

  memset(r, 0, sizeof(*r));
  r->valid = 1;
  r->ok = jbool(root, "ok", 0);
  r->request_id = xstrdup0(idstr ? idstr : "");
  code = jstr(root, "code");
  if (code)
    snprintf(r->code, sizeof(r->code), "%.60s", code);
  if (!r->ok) {
    snprintf(r->status, sizeof(r->status), "%s", "error");
    return;
  }
  r->vc_id = xstrdup_cap(jstr(root, "vc_id"), 64);
  snprintf(r->action, sizeof(r->action), "%.23s",
           jstr(root, "action") ? jstr(root, "action") : "");
  status = jstr(root, "status");
  if (status && status[0])
    snprintf(r->status, sizeof(r->status), "%.23s", status);
  else
    snprintf(r->status, sizeof(r->status), "%s", "ok");
  snprintf(r->scope, sizeof(r->scope), "%.15s",
           jstr(root, "scope") ? jstr(root, "scope") : "");
  snprintf(r->format, sizeof(r->format), "%.15s",
           jstr(root, "format") ? jstr(root, "format") : "");
  r->search = jbool(root, "search", 0);
  r->range = xstrdup_cap(jstr(root, "range"), SERVICE_CLIENT_VC_RANGE_CAP);
  r->commit = xstrdup_cap(jstr(root, "commit"), 64);
  r->commit_short = xstrdup_cap(jstr(root, "commit_short"), 64);
  r->base = xstrdup_cap(jstr(root, "base"), SERVICE_CLIENT_VC_REF_CAP);
  r->untracked_skipped = (int)jint(root, "untracked_skipped", 0);
  r->root = xstrdup_cap(jstr(root, "root"), SERVICE_CLIENT_VC_PATH_CAP);
  r->branch = xstrdup_cap(jstr(root, "branch"), SERVICE_CLIENT_VC_REF_CAP);
  r->head = xstrdup_cap(jstr(root, "head"), SERVICE_CLIENT_VC_REF_CAP);
  r->upstream = xstrdup_cap(jstr(root, "upstream"), SERVICE_CLIENT_VC_REF_CAP);
  r->remote = xstrdup_cap(jstr(root, "remote"), SERVICE_CLIENT_VC_REF_CAP);
  r->detached = jbool(root, "detached", 0);
  r->no_head = jbool(root, "no_head", 0);
  r->dirty = jbool(root, "dirty", 0);
  r->binary = jbool(root, "binary", 0);
  r->large = jbool(root, "large", 0);
  r->empty = jbool(root, "empty", 0);
  r->truncated = jbool(root, "truncated", 0);
  r->timed_out = jbool(root, "timed_out", 0);
  r->cancelled = jbool(root, "cancelled", 0);
  r->timeout_ms = (int)jint(root, "timeout_ms", 0);
  r->applied = jbool(root, "applied", 0);
  r->reverse = jbool(root, "reverse", 0);
  r->path = xstrdup_cap(jstr(root, "path"), SERVICE_CLIENT_VC_PATH_CAP);
  snprintf(r->mode, sizeof(r->mode), "%.15s",
           jstr(root, "mode") ? jstr(root, "mode") : "");
  r->line_count = (int)jint(root, "line_count", 0);
  r->output_bytes = (int)jint(root, "output_bytes", 0);
  r->log_line_count = (int)jint(root, "log_line_count", 0);
  r->hunk_count = (int)jint(root, "hunk_count", 0);
  r->file_count = (int)jint(root, "file_count", 0);
  r->commit_count = (int)jint(root, "commit_count", 0);
  r->staged_count = (int)jint(root, "staged_count", 0);
  r->unstaged_count = (int)jint(root, "unstaged_count", 0);
  r->untracked_count = (int)jint(root, "untracked_count", 0);
  r->conflicted_count = (int)jint(root, "conflicted_count", 0);
  r->limit = (int)jint(root, "limit", 0);
  arr = jget(root, "lines");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    const JVal *kinds = jget(root, "line_kinds");
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_VC_LINES)
      n = SERVICE_CLIENT_MAX_VC_LINES;
    r->lines = calloc((size_t)n, sizeof(char *));
    r->line_kinds = calloc((size_t)n, sizeof(char *));
    if (r->lines && r->line_kinds) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        const JVal *kt = kinds && kinds->kind == J_ARR && i < kinds->len
                             ? kinds->items[i] : NULL;

        r->lines[i] = xstrdup_cap(it && it->kind == J_STR ? it->str : "",
                                  SERVICE_CLIENT_VC_LINE_CAP);
        r->line_kinds[i] = xstrdup_cap(
            kt && kt->kind == J_STR ? kt->str : "", 24);
        r->n_lines++;
      }
    }
  }
  arr = jget(root, "log_lines");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_VC_LOG_LINES)
      n = SERVICE_CLIENT_MAX_VC_LOG_LINES;
    r->log_lines = calloc((size_t)n, sizeof(ServiceVcLogLine));
    if (r->log_lines) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceVcLogLine *ll = &r->log_lines[i];

        if (!it || it->kind != J_OBJ) {
          ll->text = xstrdup0("");
          ll->commit = -1;
          r->n_log_lines++;
          continue;
        }
        snprintf(ll->kind, sizeof(ll->kind), "%.23s",
                 jstr(it, "kind") ? jstr(it, "kind") : "");
        ll->text = xstrdup_cap(jstr(it, "text"), SERVICE_CLIENT_VC_LINE_CAP);
        ll->commit = (int)jint(it, "commit", -1);
        r->n_log_lines++;
      }
    }
  }
  arr = jget(root, "hunks");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_VC_HUNKS)
      n = SERVICE_CLIENT_MAX_VC_HUNKS;
    r->hunks = calloc((size_t)n, sizeof(ServiceVcHunk));
    if (r->hunks) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceVcHunk *h = &r->hunks[i];

        if (!it || it->kind != J_OBJ) {
          h->header = xstrdup0("");
          r->n_hunks++;
          continue;
        }
        h->index = (int)jint(it, "index", i);
        h->old_start = (int)jint(it, "old_start", 1);
        h->old_lines = (int)jint(it, "old_lines", 1);
        h->new_start = (int)jint(it, "new_start", 1);
        h->new_lines = (int)jint(it, "new_lines", 1);
        h->line = (int)jint(it, "line", 0);
        h->open_line = (int)jint(it, "open_line", h->new_start);
        h->original_line = (int)jint(it, "original_line", h->old_start);
        h->header = xstrdup_cap(jstr(it, "header"),
                                SERVICE_CLIENT_VC_HUNK_HEADER_CAP);
        h->path = xstrdup_cap(jstr(it, "path"), SERVICE_CLIENT_VC_PATH_CAP);
        r->n_hunks++;
      }
    }
  }
  arr = jget(root, "files");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_VC_FILES)
      n = SERVICE_CLIENT_MAX_VC_FILES;
    r->files = calloc((size_t)n, sizeof(ServiceVcFile));
    if (r->files) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceVcFile *f = &r->files[i];

        if (!it || it->kind != J_OBJ) {
          f->path = xstrdup0("");
          f->orig_path = xstrdup0("");
          r->n_files++;
          continue;
        }
        f->path = xstrdup_cap(jstr(it, "path"),
                              SERVICE_CLIENT_VC_FILE_FIELD_CAP);
        f->orig_path = xstrdup_cap(jstr(it, "orig_path"),
                                   SERVICE_CLIENT_VC_FILE_FIELD_CAP);
        snprintf(f->index_status, sizeof(f->index_status), "%.3s",
                 jstr(it, "index_status") ? jstr(it, "index_status") : "");
        snprintf(f->worktree_status, sizeof(f->worktree_status), "%.3s",
                 jstr(it, "worktree_status") ? jstr(it, "worktree_status") : "");
        snprintf(f->state, sizeof(f->state), "%.31s",
                 jstr(it, "state") ? jstr(it, "state") : "");
        f->staged = jbool(it, "staged", 0);
        f->unstaged = jbool(it, "unstaged", 0);
        f->untracked = jbool(it, "untracked", 0);
        f->conflicted = jbool(it, "conflicted", 0);
        f->deleted = jbool(it, "deleted", 0);
        f->renamed = jbool(it, "renamed", 0);
        f->hunks = (int)jint(it, "hunks", 0);
        f->binary = jbool(it, "binary", 0);
        f->large = jbool(it, "large", 0);
        r->n_files++;
      }
    }
  }
  arr = jget(root, "commits");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_VC_COMMITS)
      n = SERVICE_CLIENT_MAX_VC_COMMITS;
    r->commits = calloc((size_t)n, sizeof(ServiceVcCommit));
    if (r->commits) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceVcCommit *cm = &r->commits[i];

        if (!it || it->kind != J_OBJ) {
          cm->hash = xstrdup0("");
          cm->full_hash = xstrdup0("");
          cm->author = xstrdup0("");
          cm->date = xstrdup0("");
          cm->subject = xstrdup0("");
          r->n_commits++;
          continue;
        }
        cm->hash = xstrdup_cap(jstr(it, "hash"), 64);
        cm->full_hash = xstrdup_cap(jstr(it, "full_hash"), 64);
        cm->author = xstrdup_cap(jstr(it, "author"),
                                 SERVICE_CLIENT_VC_COMMIT_FIELD_CAP);
        cm->date = xstrdup_cap(jstr(it, "date"), 64);
        cm->subject = xstrdup_cap(jstr(it, "subject"),
                                  SERVICE_CLIENT_VC_COMMIT_FIELD_CAP);
        cm->refs = xstrdup_cap(jstr(it, "refs"),
                               SERVICE_CLIENT_VC_COMMIT_FIELD_CAP);
        cm->body_truncated = jbool(it, "body_truncated", 0);
        {
          const JVal *body = jget(it, "body_lines");
          int j;
          int nb;

          if (body && body->kind == J_ARR && body->len > 0) {
            nb = body->len;
            if (nb > 64)
              nb = 64;
            cm->body_lines = calloc((size_t)nb, sizeof(char *));
            if (cm->body_lines) {
              for (j = 0; j < nb; j++) {
                const JVal *bt = body->items[j];

                cm->body_lines[j] = xstrdup_cap(
                    bt && bt->kind == J_STR ? bt->str : "",
                    SERVICE_CLIENT_VC_COMMIT_FIELD_CAP);
                cm->n_body_lines++;
              }
            }
          }
        }
        r->n_commits++;
      }
    }
  }
  r->row_count = (int)jint(root, "row_count", 0);
  arr = jget(root, "web_rows");
  if (arr && arr->kind == J_ARR && arr->len > 0) {
    int i;
    int n = arr->len;

    if (n > SERVICE_CLIENT_MAX_VC_WEB_ROWS)
      n = SERVICE_CLIENT_MAX_VC_WEB_ROWS;
    r->web_rows = calloc((size_t)n, sizeof(ServiceVcWebRow));
    if (r->web_rows) {
      for (i = 0; i < n; i++) {
        const JVal *it = arr->items[i];
        ServiceVcWebRow *wr = &r->web_rows[i];

        if (!it || it->kind != J_OBJ) {
          wr->id = xstrdup0("");
          wr->owner_repo = xstrdup0("");
          wr->repo = xstrdup0("");
          r->n_web_rows++;
          continue;
        }
        wr->id = xstrdup_cap(jstr(it, "id"), 64);
        snprintf(wr->type, sizeof(wr->type), "%.23s",
                 jstr(it, "type") ? jstr(it, "type") : "");
        wr->owner_repo = xstrdup_cap(jstr(it, "owner_repo"), 128);
        wr->repo = xstrdup_cap(jstr(it, "repo"), 64);
        wr->number = (int)jint(it, "number", 0);
        wr->pr_num = (int)jint(it, "pr_num", 0);
        wr->issue_num = (int)jint(it, "issue_num", 0);
        wr->tag = xstrdup_cap(jstr(it, "tag"), 128);
        snprintf(wr->state, sizeof(wr->state), "%.7s",
                 jstr(it, "state") ? jstr(it, "state") : "");
        wr->pr_state = xstrdup_cap(jstr(it, "pr_state"), 32);
        wr->branch = xstrdup_cap(jstr(it, "branch"), 128);
        wr->author = xstrdup_cap(jstr(it, "author"), 96);
        wr->approved_by = xstrdup_cap(jstr(it, "approved_by"), 96);
        wr->reason = xstrdup_cap(jstr(it, "reason"), 32);
        wr->subject = xstrdup_cap(jstr(it, "subject"), 256);
        wr->updated = xstrdup_cap(jstr(it, "updated"), 32);
        wr->url = xstrdup_cap(jstr(it, "url"), 512);
        wr->comments = (int)jint(it, "comments", 0);
        r->n_web_rows++;
      }
    }
  }
}

static void vc_result_queue(ServiceClient *c, ServiceVcResult *r) {
  if (!c || !r)
    return;
  if (c->n_vc_results >= SERVICE_CLIENT_MAX_ASYNC_RESULTS) {
    service_vc_result_free(&c->vc_results[0]);
    memmove(&c->vc_results[0], &c->vc_results[1],
            (size_t)(SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1) *
                sizeof(c->vc_results[0]));
    memset(&c->vc_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1], 0,
           sizeof(c->vc_results[0]));
    c->n_vc_results = SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1;
  }
  memset(&c->vc_results[c->n_vc_results], 0, sizeof(c->vc_results[0]));
  c->vc_results[c->n_vc_results++] = *r;
  memset(r, 0, sizeof(*r));
}

static void sc_log_vc_response(const ServiceVcResult *r, long long seq) {
  if (!r)
    return;
  if (r->ok)
    printf("info service_response id=%s ok=1 seq=%lld\n",
           r->request_id ? r->request_id : "", seq);
  else
    printf("info service_response id=%s ok=0 seq=%lld code=%s error=\"\"\n",
           r->request_id ? r->request_id : "", seq, r->code);
  printf("info service_vc_response id=%s ok=%d action=%s status=%s "
         "files=%d file_count=%d commits=%d commit_count=%d lines=%d "
         "line_count=%d hunks=%d hunk_count=%d truncated=%d binary=%d "
         "large=%d timed_out=%d cancelled=%d timeout_ms=%d code=%s "
         "format=%s search=%d log_lines=%d\n",
         r->request_id ? r->request_id : "", r->ok,
         r->action[0] ? r->action : "", r->ok && r->status[0] ? r->status
                                                              : "error",
         r->n_files, r->file_count, r->n_commits, r->commit_count,
         r->n_lines, r->line_count, r->n_hunks, r->hunk_count,
         r->truncated, r->binary, r->large, r->timed_out, r->cancelled,
         r->timeout_ms, r->code, r->format[0] ? r->format : "",
         r->search, r->n_log_lines);
  fflush(stdout);
}

static void sc_log_man_response(const ServiceManResult *r,
                                long long seq) {
  if (!r)
    return;
  if (r->ok)
    printf("info service_response id=%s ok=1 seq=%lld\n",
           r->request_id ? r->request_id : "", seq);
  else
    printf("info service_response id=%s ok=0 seq=%lld code=%s error=\"\"\n",
           r->request_id ? r->request_id : "", seq, r->code);
  printf("info service_man_response id=%s ok=%d status=%s lines=%d "
         "line_count=%d output_bytes=%d sections=%d links=%d "
         "ambiguous_sections=%d truncated=%d truncated_bytes=%d "
         "truncated_lines=%d truncated_width=%d links_truncated=%d "
         "sections_truncated=%d timed_out=%d cancelled=%d timeout_ms=%d "
         "code=%s\n",
         r->request_id ? r->request_id : "", r->ok,
         r->status[0] ? r->status : (r->ok ? "ok" : "error"), r->n_lines,
         r->line_count, r->output_bytes, r->n_sections, r->n_links,
         r->n_ambiguous_sections, r->truncated, r->truncated_bytes,
         r->truncated_lines, r->truncated_width, r->links_truncated,
         r->sections_truncated, r->timed_out, r->cancelled, r->timeout_ms,
         r->code);
  fflush(stdout);
}

static void window_prompts_clear(ServiceClient *c) {
  int i;

  if (!c)
    return;
  for (i = 0; i < c->last_window_prompt_count; i++) {
    free(c->last_window_prompts[i].view);
    free(c->last_window_prompts[i].kind);
    free(c->last_window_prompts[i].text);
    memset(&c->last_window_prompts[i], 0, sizeof(c->last_window_prompts[i]));
  }
  c->last_window_prompt_count = 0;
}

static void parse_window_prompts_response(ServiceClient *c, const JVal *root,
                                          int ok) {
  const JVal *arr;
  int i;

  if (!c || !ok)
    return;
  arr = jget(root, "window_prompts");
  if (!arr || arr->kind != J_ARR)
    arr = jget(root, "prompts");
  if (!arr || arr->kind != J_ARR)
    return;
  window_prompts_clear(c);
  for (i = 0; i < arr->len && i < SERVICE_CLIENT_MAX_WINDOW_PROMPTS; i++) {
    const JVal *it = arr->items[i];
    ServiceWindowPrompt *wp = &c->last_window_prompts[c->last_window_prompt_count];
    const char *v;
    const char *k;
    const char *t;

    if (!it || it->kind != J_OBJ)
      continue;
    v = jstr(it, "view");
    k = jstr(it, "kind");
    t = jstr(it, "text");
    if (!v || !v[0] || !k || !k[0] || !t)
      continue;
    wp->view = xstrdup0(v);
    wp->kind = xstrdup0(k);
    wp->text = xstrdup0(t);
    wp->cursor = (int)jint(it, "cursor", 0);
    c->last_window_prompt_count++;
  }
}

static void parse_save_all_response(ServiceSaveAll *sa, const JVal *root,
                                    int ok) {
  const JVal *o = jget(root, "save_all");
  int i;
  int conflicts = 0;

  memset(sa, 0, sizeof(*sa));
  if (!o || o->kind != J_OBJ)
    return;
  sa->present = 1;
  sa->ok = ok;
  sa->total = (int)jint(o, "total", 0);
  sa->saved = (int)jint(o, "saved", 0);
  sa->failed = (int)jint(o, "failed", 0);
  {
    const JVal *names = jget(o, "saved_names");
    const JVal *fails = jget(o, "failures");

    if (names && names->kind == J_ARR) {
      for (i = 0; i < names->len &&
                  sa->n_saved_names < SERVICE_CLIENT_MAX_SAVE_ALL_ITEMS; i++) {
        const JVal *it = names->items[i];
        const char *n = it && it->kind == J_STR ? it->str : "";

        snprintf(sa->saved_names[sa->n_saved_names],
                 sizeof(sa->saved_names[0]), "%s", n);
        sa->n_saved_names++;
      }
    }
    if (fails && fails->kind == J_ARR) {
      for (i = 0; i < fails->len &&
                  sa->n_failures < SERVICE_CLIENT_MAX_SAVE_ALL_ITEMS; i++) {
        const JVal *it = fails->items[i];
        ServiceSaveAllItem *fi = &sa->failures[sa->n_failures];

        if (!it || it->kind != J_OBJ)
          continue;
        snprintf(fi->name, sizeof(fi->name), "%s",
                 jstr(it, "name") ? jstr(it, "name") : "");
        snprintf(fi->path, sizeof(fi->path), "%s",
                 jstr(it, "path") ? jstr(it, "path") : "");
        snprintf(fi->view, sizeof(fi->view), "%s",
                 jstr(it, "view") ? jstr(it, "view") : "");
        snprintf(fi->code, sizeof(fi->code), "%s",
                 jstr(it, "code") ? jstr(it, "code") : "");
        snprintf(fi->error, sizeof(fi->error), "%s",
                 jstr(it, "error") ? jstr(it, "error") : "");
        fi->overwrite_required = jbool(it, "overwrite_required", 0);
        fi->modified_on_disk = jbool(it, "modified_on_disk", 0);
        if (strcmp(fi->code, "file_changed_on_disk") == 0)
          conflicts++;
        sa->n_failures++;
      }
    }
  }
  printf("info service_save_all_response ok=%d total=%d saved=%d failed=%d "
         "conflict_failures=%d saved_names=%d\n",
         ok, sa->total, sa->saved, sa->failed, conflicts,
         sa->n_saved_names);
  fflush(stdout);
}

static const char *docker_field_str(const JVal *o, const char *k1,
                                     const char *k2, const char *k3) {
  const char *s = jstr(o, k1);

  if (s)
    return s;
  if (k2) {
    s = jstr(o, k2);
    if (s)
      return s;
  }
  if (k3) {
    s = jstr(o, k3);
    if (s)
      return s;
  }
  return NULL;
}

void service_docker_result_free(ServiceDockerResult *r) {
  int i;

  if (!r)
    return;
  free(r->request_id);
  free(r->container_id);
  for (i = 0; i < r->n_containers; i++) {
    free(r->containers[i].id);
    free(r->containers[i].name);
    free(r->containers[i].image);
    free(r->containers[i].status);
    free(r->containers[i].ports);
    free(r->containers[i].created);
    free(r->containers[i].command);
  }
  free(r->containers);
  memset(r, 0, sizeof(*r));
}

static void docker_container_parse(ServiceDockerContainer *d,
                                   const JVal *o) {
  memset(d, 0, sizeof(*d));
  if (!o || o->kind != J_OBJ)
    o = NULL;
  d->id = xstrdup_cap(o ? docker_field_str(o, "id", "container_id", "ref")
                        : "", SERVICE_DOCKER_ID_CAP);
  d->name = xstrdup_cap(o ? docker_field_str(o, "name", "names", NULL) : "",
                        SERVICE_DOCKER_NAME_CAP);
  d->image = xstrdup_cap(o ? docker_field_str(o, "image", NULL, NULL) : "",
                         SERVICE_DOCKER_IMAGE_CAP);
  d->status =
      xstrdup_cap(o ? docker_field_str(o, "status", "state", NULL) : "",
                  SERVICE_DOCKER_STATUS_CAP);
  d->ports = xstrdup_cap(o ? docker_field_str(o, "ports", NULL, NULL) : "",
                         SERVICE_DOCKER_PORTS_CAP);
  d->created = xstrdup_cap(
      o ? docker_field_str(o, "created", "created_at", "createdAt") : "",
      SERVICE_DOCKER_CREATED_CAP);
  d->command = xstrdup_cap(o ? docker_field_str(o, "command", "cmd", NULL) : "",
                           SERVICE_DOCKER_COMMAND_CAP);
}

static void docker_result_parse(ServiceDockerResult *r, const JVal *root,
                                const char *idstr) {
  const JVal *arr = NULL;
  const JVal *single = NULL;
  const char *sv;
  int i;
  int n = 0;

  memset(r, 0, sizeof(*r));
  r->valid = 1;
  r->ok = jbool(root, "ok", 0);
  r->request_id = xstrdup0(idstr ? idstr : "");
  sv = jstr(root, "action");
  if (sv)
    snprintf(r->action, sizeof(r->action), "%.31s", sv);
  sv = jstr(root, "status");
  snprintf(r->status, sizeof(r->status), "%s",
           sv && sv[0] ? sv : (r->ok ? "ok" : "error"));
  sv = jstr(root, "code");
  if (sv)
    snprintf(r->code, sizeof(r->code), "%.79s", sv);
  sv = jstr(root, "error");
  if (sv)
    snprintf(r->error, sizeof(r->error), "%.255s", sv);
  sv = jstr(root, "runtime");
  if (!sv)
    sv = jstr(root, "runtime_kind");
  if (sv)
    snprintf(r->runtime, sizeof(r->runtime), "%.31s", sv);
  sv = jstr(root, "docker_id");
  if (sv)
    snprintf(r->docker_id, sizeof(r->docker_id), "%.31s", sv);
  sv = jstr(root, "capability");
  if (sv)
    snprintf(r->capability, sizeof(r->capability), "%.63s", sv);
  sv = jstr(root, "policy");
  if (sv)
    snprintf(r->policy, sizeof(r->policy), "%.31s", sv);
  sv = jstr(root, "reason");
  if (sv)
    snprintf(r->reason, sizeof(r->reason), "%.63s", sv);
  r->stop_enabled = jbool(root, "stop_enabled", 0);
  r->read_only = jbool(root, "read_only", 0);
  r->no_mutation = jbool(root, "no_mutation", 0);
  r->output_truncated = jbool(root, "output_truncated", 0);
  r->rows_truncated = jbool(root, "rows_truncated", 0);
  r->fields_truncated = jbool(root, "fields_truncated", 0);
  r->output_bytes = (int)jint(root, "output_bytes", 0);
  r->output_limit = (int)jint(root, "output_limit", 0);
  r->rows_limit = (int)jint(root, "rows_limit", 0);
  sv = docker_field_str(root, "container_id", "container", "target");
  if (sv)
    r->container_id = xstrdup_cap(sv, SERVICE_DOCKER_ID_CAP);
  r->count = (int)jint(root, "count", 0);
  if (r->count <= 0)
    r->count = (int)jint(root, "container_count", 0);
  r->row_count = (int)jint(root, "row_count", 0);
  r->truncated = jbool(root, "truncated", 0);
  if (r->output_truncated || r->rows_truncated || r->fields_truncated)
    r->truncated = 1;
  r->timed_out = jbool(root, "timed_out", 0);
  r->cancelled = jbool(root, "cancelled", 0);
  r->timeout_ms = (int)jint(root, "timeout_ms", 0);
  r->stopped = jbool(root, "stopped", 0);
  arr = jget(root, "containers");
  if (!arr || arr->kind != J_ARR)
    arr = jget(root, "items");
  if (arr && arr->kind == J_ARR)
    n = arr->len;
  if (n <= 0) {
    single = jget(root, "container");
    if (!single || single->kind != J_OBJ)
      single = jget(root, "details");
    if (single && single->kind == J_OBJ)
      n = 1;
  }
  if (n > SERVICE_CLIENT_MAX_DOCKER_ROWS)
    n = SERVICE_CLIENT_MAX_DOCKER_ROWS;
  if (n > 0) {
    r->containers = calloc((size_t)n, sizeof(*r->containers));
    if (r->containers) {
      for (i = 0; i < n; i++) {
        const JVal *it = single ? single : arr->items[i];

        if (!it || it->kind != J_OBJ)
          continue;
        docker_container_parse(&r->containers[r->n_containers], it);
        r->n_containers++;
      }
    }
  }
  if (r->count <= 0 && r->n_containers > 0)
    r->count = r->n_containers;
  if (r->row_count <= 0 && r->n_containers > 0)
    r->row_count = r->n_containers;
  if (!r->ok)
    r->stopped = 0;
}

static void docker_result_queue(ServiceClient *c, ServiceDockerResult *r) {
  if (!c || !r)
    return;
  if (c->n_docker_results >= SERVICE_CLIENT_MAX_ASYNC_RESULTS) {
    service_docker_result_free(&c->docker_results[0]);
    memmove(&c->docker_results[0], &c->docker_results[1],
            (size_t)(SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1) *
                sizeof(c->docker_results[0]));
    memset(&c->docker_results[SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1], 0,
           sizeof(c->docker_results[0]));
    c->n_docker_results = SERVICE_CLIENT_MAX_ASYNC_RESULTS - 1;
  }
  memset(&c->docker_results[c->n_docker_results], 0,
         sizeof(c->docker_results[0]));
  c->docker_results[c->n_docker_results++] = *r;
  memset(r, 0, sizeof(*r));
}

static void sc_log_docker_response(const ServiceDockerResult *r,
                                   long long seq) {
  if (!r)
    return;
  if (r->ok)
    printf("info service_response id=%s ok=1 seq=%lld\n",
           r->request_id ? r->request_id : "", seq);
  else
    printf("info service_response id=%s ok=0 seq=%lld code=%s error=\"\"\n",
           r->request_id ? r->request_id : "", seq, r->code);
  {
    char abuf[80], sbuf[80], rbuf[80], cbuf[128], capbuf[80];
    char polbuf[48], rsbuf[80], didbuf[48];

    sc_log_escape(r->action, abuf, sizeof(abuf));
    sc_log_escape(r->status[0] ? r->status : (r->ok ? "ok" : "error"), sbuf,
                  sizeof(sbuf));
    sc_log_escape(r->runtime, rbuf, sizeof(rbuf));
    sc_log_escape(r->code, cbuf, sizeof(cbuf));
    sc_log_escape(r->capability, capbuf, sizeof(capbuf));
    sc_log_escape(r->policy, polbuf, sizeof(polbuf));
    sc_log_escape(r->reason, rsbuf, sizeof(rsbuf));
    sc_log_escape(r->docker_id, didbuf, sizeof(didbuf));
    printf("info service_docker_response id=%s ok=%d action=%s status=%s "
           "containers=%d count=%d row_count=%d truncated=%d timed_out=%d "
           "cancelled=%d timeout_ms=%d stopped=%d runtime=%s code=%s "
           "docker_id=%s capability=%s policy=%s reason=%s stop_enabled=%d "
           "read_only=%d no_mutation=%d output_truncated=%d rows_truncated=%d "
           "fields_truncated=%d output_bytes=%d output_limit=%d rows_limit=%d\n",
           r->request_id ? r->request_id : "", r->ok, abuf, sbuf,
           r->n_containers, r->count, r->row_count, r->truncated,
           r->timed_out, r->cancelled, r->timeout_ms, r->stopped, rbuf, cbuf,
           didbuf, capbuf, polbuf, rsbuf, r->stop_enabled, r->read_only,
           r->no_mutation, r->output_truncated, r->rows_truncated,
           r->fields_truncated, r->output_bytes, r->output_limit,
           r->rows_limit);
  }
  fflush(stdout);
}

static void sc_process_line(ServiceClient *c, const char *line) {
  JVal *root = json_parse(line, strlen(line));
  const char *type;

  if (!root || root->kind != J_OBJ) {
    jval_free(root);
    return;
  }
  type = jstr(root, "type");
  if (type && strcmp(type, "response") == 0) {
    const JVal *idv = jget(root, "id");
    char *idstr = id_to_string(idv);
    int ok = jbool(root, "ok", 0);
    const char *code = jstr(root, "code");
    const char *err = jstr(root, "error");
    long long current_seq = jint(root, "current_seq", -1);
    const JVal *vo = jget(root, "view");
    long long seq = jint(root, "seq", 0);
    int async_slot = idstr ? async_id_find(c, idstr) : -1;

    if (async_slot >= 0) {
      int async_kind = c->async_kinds[async_slot];

      async_id_clear(c, async_slot);
      c->async_kinds[async_slot] = 0;
      if (c->outstanding > 0)
        c->outstanding--;
      if (async_kind == SERVICE_CLIENT_ASYNC_MAN) {
        ServiceManResult mr;

        man_result_parse(&mr, root, idstr);
        man_result_queue(c, &mr);
        sc_log_man_response(&c->man_results[c->n_man_results - 1], seq);
      }
      else if (async_kind == SERVICE_CLIENT_ASYNC_VC) {
        ServiceVcResult vr;

        vc_result_parse(&vr, root, idstr);
        vc_result_queue(c, &vr);
        sc_log_vc_response(&c->vc_results[c->n_vc_results - 1], seq);
      }
      else if (async_kind == SERVICE_CLIENT_ASYNC_DOCKER) {
        ServiceDockerResult dr;

        docker_result_parse(&dr, root, idstr);
        docker_result_queue(c, &dr);
        sc_log_docker_response(&c->docker_results[c->n_docker_results - 1],
                               seq);
      }
      else if (async_kind == SERVICE_CLIENT_ASYNC_SYMBOL) {
        ServiceSymbolResult sr;

        memset(&sr, 0, sizeof(sr));
        sr.valid = 1;
        sr.request_id = xstrdup0(idstr ? idstr : "");
        candidates_parse(&sr.candidates, root, ok);
        symbol_result_queue(c, &sr);
        sc_log_symbol_response(&c->symbol_results[c->n_symbol_results - 1],
                               seq);
      }
      else if (async_kind == SERVICE_CLIENT_ASYNC_SYMBOL_CANCEL) {
        printf("info service_symbol_cancel_response id=%s ok=%d seq=%lld "
               "code=%s\n", idstr ? idstr : "", ok ? 1 : 0, seq,
               code ? code : "");
        fflush(stdout);
      }
      else {
        ServiceSearchResult sr;

        search_result_parse(&sr, root, idstr);
        search_result_queue(c, &sr);
        sc_log_search_response(c, &c->async_results[c->n_async_results - 1],
                               seq);
      }
      free(idstr);
      fflush(stdout);
      jval_free(root);
      return;
    }
    if (c->outstanding > 0)
      c->outstanding--;
    if (c->outstanding_sync > 0)
      c->outstanding_sync--;
    if (idstr && idstr[0]) {
      int ti;

      for (ti = 0; ti < SERVICE_CLIENT_MAX_TRACKED; ti++) {
        ServiceTracked *t = &c->tracked[ti];

        if (t->used && t->id && strcmp(t->id, idstr) == 0) {
          t->done = 1;
          t->ok = ok;
          t->seq = (int)seq;
          snprintf(t->code, sizeof(t->code), "%s", code ? code : "");
          snprintf(t->error, sizeof(t->error), "%s", err ? err : "");
          break;
        }
      }
    }
    c->last_response_ok = ok;
    c->last_response_has_view = 0;
    memset(&c->last_error_nav, 0, sizeof(c->last_error_nav));
    set_str(&c->last_response_id, idstr);
    set_str(&c->last_code, code ? code : "");
    set_str(&c->last_error, err ? err : "");
    dir_response_clear(&c->last_dir);
    goto_response_clear(&c->last_goto);
    cuts_response_clear(&c->last_cuts);
    candidates_clear(&c->last_candidates);
    candidates_parse(&c->last_candidates, root, ok);
    cuts_response_parse(&c->last_cuts, root, idstr, ok);
    parse_code_config_response(&c->last_code_config, root, ok);
    parse_code_mounts_response(&c->last_code_mounts, root, ok);
    parse_save_all_response(&c->last_save_all, root, ok);
    parse_window_prompts_response(c, root, ok);
    memset(&c->last_compare, 0, sizeof(c->last_compare));
    {
      const JVal *cmp = jget(root, "compare");

      if (cmp && cmp->kind == J_OBJ) {
        ServiceCompare *cr = &c->last_compare;
        const JVal *a = jget(cmp, "a");
        const JVal *b = jget(cmp, "b");
        const char *m;

        cr->present = 1;
        cr->ok = ok;
        m = jstr(cmp, "action");
        if (m)
          snprintf(cr->action, sizeof(cr->action), "%.15s", m);
        m = jstr(cmp, "side");
        if (m)
          snprintf(cr->side, sizeof(cr->side), "%.7s", m);
        m = jstr(cmp, "message");
        if (m)
          snprintf(cr->message, sizeof(cr->message), "%.255s", m);
        m = jstr(cmp, "target_view");
        if (m)
          snprintf(cr->target_view, sizeof(cr->target_view), "%.127s", m);
        m = jstr(cmp, "target_buffer");
        if (m)
          snprintf(cr->target_buffer, sizeof(cr->target_buffer), "%.255s", m);
        m = jstr(root, "view_id");
        if (m)
          snprintf(cr->view_id, sizeof(cr->view_id), "%.127s", m);
        m = jstr(root, "title");
        if (m)
          snprintf(cr->title, sizeof(cr->title), "%.255s", m);
        m = NULL;
        if (a && a->kind == J_OBJ)
          m = jstr(a, "name");
        if (m)
          snprintf(cr->a_name, sizeof(cr->a_name), "%.159s", m);
        m = NULL;
        if (b && b->kind == J_OBJ)
          m = jstr(b, "name");
        if (m)
          snprintf(cr->b_name, sizeof(cr->b_name), "%.159s", m);
        cr->identical = jbool(cmp, "identical", 0);
        cr->changed = jbool(cmp, "changed", 0);
        cr->other = jbool(cmp, "other", 0);
        cr->line = (int)jint(cmp, "line", 0);
        cr->line_count = (int)jint(cmp, "line_count", 0);
        cr->hunk_count = (int)jint(cmp, "hunk_count", 0);
        cr->truncated = jbool(cmp, "truncated", 0);
        m = jstr(root, "code");
        if (m)
          snprintf(cr->code, sizeof(cr->code), "%.63s", m);
        else if (code)
          snprintf(cr->code, sizeof(cr->code), "%.63s", code);
      }
    }
    {
      const JVal *gw = jget(root, "word");
      const JVal *gp = jget(root, "path");
      const JVal *gl = jget(root, "line");
      const JVal *gc = jget(root, "col");

      if ((gw && gw->kind == J_STR) ||
          ((gp && gp->kind == J_STR) && gl && gl->kind == J_NUM)) {
        c->last_goto.present = 1;
        if (gw && gw->kind == J_STR)
          c->last_goto.word = xstrdup0(gw->str);
        if (gp && gp->kind == J_STR)
          c->last_goto.path = xstrdup0(gp->str);
        if (gl && gl->kind == J_NUM)
          c->last_goto.line = (int)gl->inum;
        if (gc && gc->kind == J_NUM)
          c->last_goto.col = (int)gc->inum;
      }
    }
    {
      const char *dact = jstr(root, "action");
      const char *dpath = jstr(root, "path");
      const char *dtarget = jstr(root, "target");
      const char *dmode = jstr(root, "mode");
      const char *dlink = jstr(root, "link_target");
      const JVal *dsh = jget(root, "show_hidden");
      const JVal *dsb = jget(root, "show_backups");
      int dir_response = 0;

      if (dact || dtarget || dmode || dlink ||
          (dsh && dsh->kind == J_BOOL) || (dsb && dsb->kind == J_BOOL))
        dir_response = 1;
      if (dir_response) {
        ServiceDirResponse *dr = &c->last_dir;

        dr->present = 1;
        if (dact)
          dr->action = xstrdup0(dact);
        if (dpath)
          dr->path = xstrdup0(dpath);
        if (dtarget)
          dr->target = xstrdup0(dtarget);
        if (dmode)
          dr->mode = xstrdup0(dmode);
        if (dlink)
          dr->link_target = xstrdup0(dlink);
        if (dsh && dsh->kind == J_BOOL) {
          dr->has_show_hidden = 1;
          dr->show_hidden = dsh->b ? 1 : 0;
        }
        if (dsb && dsb->kind == J_BOOL) {
          dr->has_show_backups = 1;
          dr->show_backups = dsb->b ? 1 : 0;
        }
        {
          char abuf[128], pbuf[512], tbuf[512], mbuf[128], lbuf[512];

          sc_log_escape(dact ? dact : "", abuf, sizeof(abuf));
          sc_log_escape(dpath ? dpath : "", pbuf, sizeof(pbuf));
          sc_log_escape(dtarget ? dtarget : "", tbuf, sizeof(tbuf));
          sc_log_escape(dmode ? dmode : "", mbuf, sizeof(mbuf));
          sc_log_escape(dlink ? dlink : "", lbuf, sizeof(lbuf));
          printf("info service_dir_response id=%s ok=%d action=%s path=\"%s\" "
                 "target=\"%s\" mode=%s link_target=\"%s\" show_hidden=%d "
                 "show_backups=%d\n",
                 idstr ? idstr : "", ok, abuf, pbuf, tbuf, mbuf, lbuf,
                 dr->has_show_hidden ? dr->show_hidden : -1,
                 dr->has_show_backups ? dr->show_backups : -1);
        }
      }
    }
    c->last_has_clipboard = 0;
    free(c->last_clipboard_text);
    c->last_clipboard_text = NULL;
    free(c->last_clipboard_action);
    c->last_clipboard_action = NULL;
    {
      const JVal *clip = jget(root, "clipboard");

      if (clip && clip->kind == J_OBJ) {
        const char *ct = jstr(clip, "text");
        const char *ca = jstr(clip, "action");
        size_t cb = 0;

        c->last_has_clipboard = 1;
        c->last_clipboard_text = xstrdup0(ct ? ct : "");
        c->last_clipboard_action = xstrdup0(ca ? ca : "");
        cb = c->last_clipboard_text ? strlen(c->last_clipboard_text) : 0;
        printf("info service_clipboard id=%s action=%s bytes=%zu\n",
               idstr, ca ? ca : "", cb);
        fflush(stdout);
      }
    }
    {
      const JVal *vs = jget(root, "view_schema");

      if (vs && vs->kind == J_NUM)
        c->server_view_schema = (int)vs->inum;
    }
    {
      const JVal *caps = jget(root, "capabilities");
      const JVal *neg = jget(root, "negotiated_capabilities");

      if (caps && caps->kind == J_ARR)
        parse_cap_list(caps, &c->server_caps, &c->n_server_caps);
      if (neg && neg->kind == J_ARR)
        parse_cap_list(neg, &c->negotiated_caps, &c->n_negotiated_caps);
    }
    {
      const JVal *pa = jget(root, "processes_access");

      if (pa && pa->kind == J_OBJ) {
        const char *pm = jstr(pa, "mode");

        c->proc_access_granted = jbool(pa, "granted", 0);
        snprintf(c->proc_access_mode, sizeof(c->proc_access_mode), "%s",
                 pm ? pm : "");
      }
    }
    {
      const JVal *da = jget(root, "docker_access");

      if (da && da->kind == J_OBJ) {
        const JVal *stop = jget(da, "stop");
        const char *pm = NULL;
        const char *rm = NULL;

        c->docker_access_present = 1;
        c->docker_access_granted = jbool(da, "granted", 0);
        c->docker_stop_granted = 0;
        c->docker_stop_policy[0] = '\0';
        c->docker_stop_reason[0] = '\0';
        if (stop && stop->kind == J_OBJ) {
          c->docker_stop_granted = jbool(stop, "granted", 0);
          pm = jstr(stop, "policy");
          rm = jstr(stop, "reason");
          snprintf(c->docker_stop_policy, sizeof(c->docker_stop_policy), "%s",
                   pm ? pm : "");
          snprintf(c->docker_stop_reason, sizeof(c->docker_stop_reason), "%s",
                   rm ? rm : "");
        }
      }
    }
    {
      const JVal *aa = jget(root, "apt_access");

      if (aa && aa->kind == J_OBJ) {
        c->apt_access_present = 1;
        c->apt_access_granted = jbool(aa, "granted", 0);
      }
    }
    {
      const JVal *off = jget(root, "offset");

      if (off && off->kind == J_NUM) {
        c->last_offset = (int)off->inum;
        c->last_has_offset = 1;
      }
      else {
        c->last_offset = 0;
        c->last_has_offset = 0;
      }
    }
    {
      const JVal *fb = jget(root, "foldable");
      const JVal *hl = jget(root, "heading_level");

      if (fb && fb->kind == J_BOOL && hl && hl->kind == J_NUM) {
        c->last_has_outline = 1;
        memset(&c->last_outline, 0, sizeof(c->last_outline));
        c->last_outline.line = (int)jint(root, "line", 0);
        c->last_outline.heading_level = (int)hl->inum;
        c->last_outline.foldable = fb->b ? 1 : 0;
        c->last_outline.line_count = (int)jint(root, "line_count", 0);
        c->last_outline.content_revision =
            (int)jint(root, "content_revision", 0);
        c->last_outline.from_line = (int)jint(root, "from_line", -1);
        c->last_outline.from_offset = (int)jint(root, "from_offset", -1);
        c->last_outline.to_line = (int)jint(root, "to_line", -1);
        c->last_outline.to_offset = (int)jint(root, "to_offset", -1);
      }
      else {
        c->last_has_outline = 0;
        memset(&c->last_outline, 0, sizeof(c->last_outline));
      }
    }
    free(c->last_range_id);
    c->last_range_id = xstrdup0(idstr);
    service_range_free(&c->last_range);
    {
      const JVal *rl = jget(root, "lines");
      const JVal *rs = jget(root, "start_line");

      if (rl && rl->kind == J_ARR && rs && rs->kind == J_NUM &&
          !(vo && vo->kind == J_OBJ)) {
        parse_range_fields(&c->last_range, root);
        c->last_range.requested_count = 0;
        if (!ok)
          c->last_range.valid = 0;
      }
    }
    if (vo && vo->kind == J_OBJ) {
      view_from_jval(&c->view, vo);
      c->view_changed = 1;
      c->last_response_has_view = 1;
    }
    else {
      const JVal *vd = jget(root, "view_delta");

      if (vd && vd->kind == J_OBJ) {
        apply_view_delta(&c->view, vd);
        c->view_changed = 1;
        c->last_response_has_view = 1;
      }
    }
    if (jbool(root, "error_nav", 0)) {
      const char *status = jstr(root, "status");
      const char *action = jstr(root, "action");
      const char *path = jstr(root, "path");
      const char *severity = jstr(root, "severity");
      const char *message = jstr(root, "message");
      ServiceErrorNav *nav = &c->last_error_nav;

      memset(nav, 0, sizeof(*nav));
      nav->valid = 1;
      snprintf(nav->status, sizeof(nav->status), "%s",
               status ? status : "");
      snprintf(nav->action, sizeof(nav->action), "%s",
               action ? action : "");
      snprintf(nav->path, sizeof(nav->path), "%s", path ? path : "");
      snprintf(nav->severity, sizeof(nav->severity), "%s",
               severity ? severity : "");
      snprintf(nav->message, sizeof(nav->message), "%s",
               message ? message : "");
      nav->count = (int)jint(root, "diagnostic_count", 0);
      nav->index = (int)jint(root, "diagnostic_index", -1);
      nav->line = (int)jint(root, "line", 0);
      nav->col = (int)jint(root, "col", 0);
      nav->output_line = (int)jint(root, "output_line", 0);
      nav->skipped = (int)jint(root, "skipped", 0);
      nav->truncated = jbool(root, "diagnostics_truncated", 0);
    }
    if (ok)
      printf("info service_response id=%s ok=1 seq=%lld\n", idstr, seq);
    else
      printf("info service_response id=%s ok=0 seq=%lld code=%s error=\"%s\" "
             "current_seq=%lld\n",
             idstr, seq, code ? code : "", err ? err : "", current_seq);
    if (cap_list_has(c->negotiated_caps, c->n_negotiated_caps,
                     "view-window-v1"))
      printf("info service_response_bytes id=%s bytes=%zu\n", idstr,
             strlen(line));
    {
      const char *row_id = jstr(root, "row_id");
      const char *row_kind = jstr(root, "row_kind");
      const char *row_action = jstr(root, "row_action");
      const JVal *pt = jget(root, "point");

      if (row_id || row_kind || row_action) {
        char pathbuf[256];
        char kindbuf[128];
        char actbuf[128];
        char focusbuf[128];
        char openbuf[128];
        const char *sess = jstr(root, "session");
        const char *act = jstr(root, "action");
        const char *focus = jstr(root, "focus");
        const char *opened = jstr(root, "opened_view_id");

        sc_log_escape(jstr(root, "path"), pathbuf, sizeof(pathbuf));
        sc_log_escape(row_kind, kindbuf, sizeof(kindbuf));
        sc_log_escape(row_action, actbuf, sizeof(actbuf));
        sc_log_escape(focus, focusbuf, sizeof(focusbuf));
        sc_log_escape(opened, openbuf, sizeof(openbuf));
        printf("info service_response_row id=%s session=%s action=%s "
               "row=%lld row_id=%s row_kind=%s row_action=%s path=\"%s\" "
               "line=%lld col=%lld focus=%s opened_view_id=%s "
               "point_line=%lld point_col=%lld\n",
               idstr, sess ? sess : "", act ? act : "",
               jint(root, "row", -1), row_id ? row_id : "",
               kindbuf, actbuf, pathbuf,
               jint(root, "line", 0), jint(root, "col", 0),
               focusbuf, openbuf,
               pt && pt->kind == J_OBJ ? jint(pt, "line", 0) : -1,
               pt && pt->kind == J_OBJ ? jint(pt, "col", 0) : -1);
      }
    }
    free(idstr);
  }
  else if (type && strcmp(type, "event") == 0) {
    const char *evname = jstr(root, "event");

    if (evname && strcmp(evname, "update") == 0) {
      const char *sub = jstr(root, "subscriber");
      const JVal *audit = jget(root, "audit");
      const char *src = audit && audit->kind == J_OBJ ? jstr(audit, "source") : NULL;
      const char *actor = audit && audit->kind == J_OBJ ? jstr(audit, "actor") : NULL;
      const JVal *vo = jget(root, "view");
      long long seq = jint(root, "seq", 0);
      int external = !(src && strcmp(src, "window") == 0);

      if (vo && vo->kind == J_OBJ) {
        view_from_jval(&c->view, vo);
        c->view_changed = 1;
      }
      else {
        const JVal *vd = jget(root, "view_delta");

        if (vd && vd->kind == J_OBJ) {
          apply_view_delta(&c->view, vd);
          c->view_changed = 1;
        }
      }
      if (external)
        c->external_event = 1;
      printf("info service_event subscriber=%s seq=%lld audit_source=%s "
             "audit_actor=%s",
             sub ? sub : "", seq, src ? src : "", actor ? actor : "");
      if (cap_list_has(c->negotiated_caps, c->n_negotiated_caps,
                       "view-only-events"))
        printf(" state=%d frame=%d",
               jget(root, "state") ? 1 : 0,
               jget(root, "frame") ? 1 : 0);
      printf("\n");
    }
    else if (evname && strcmp(evname, "processes-update") == 0) {
      const char *vid = jstr(root, "view_id");
      const JVal *po = jget(root, "processes");
      ServiceViewEntry *e = vid ? service_view_find_entry(&c->view, vid) : NULL;

      if (e && po && po->kind == J_OBJ) {
        e->has_processes = 1;
        parse_processes_obj(&e->processes, po);
        c->view_changed = 1;
      }
      /* Counts/revision only: never log PIDs, comm, command lines, or env. */
      printf("info service_event event=processes-update view=%s revision=%lld "
             "sampled_at=%lld available=%d rows=%d row_count=%d\n",
             vid ? vid : "", jint(root, "revision", 0),
             jint(root, "sampled_at", 0),
             e ? e->processes.available : 0,
             e ? e->processes.n_rows : 0,
             e ? e->processes.row_count : 0);
    }
  }
  fflush(stdout);
  jval_free(root);
}

static int sc_drain_lines(ServiceClient *c) {
  int processed = 0;
  char *scan = c->rbuf;
  size_t remain = c->rlen;
  size_t skip = c->rscan;
  int consumed_any = 0;

  if (skip > remain)
    skip = remain;
  while (remain > skip) {
    char *nl = memchr(scan + skip, '\n', remain - skip);
    size_t chunk_len;

    if (!nl) {
      skip = remain;
      break;
    }
    chunk_len = (size_t)(nl - scan);
    if (chunk_len > 0 && scan[chunk_len - 1] == '\r')
      chunk_len--;
    if (chunk_len <= SERVICE_CLIENT_MAX_RESPONSE_LINE) {
      char saved = scan[chunk_len];

      scan[chunk_len] = '\0';
      if (chunk_len > 0 && scan[0] != '\0')
        sc_process_line(c, scan);
      scan[chunk_len] = saved;
    }
    processed++;
    consumed_any = 1;
    remain -= (size_t)(nl - scan) + 1;
    scan = nl + 1;
    skip = 0;
  }
  if (consumed_any) {
    memmove(c->rbuf, scan, remain);
    c->rlen = remain;
    c->rbuf[c->rlen] = '\0';
  }
  c->rscan = remain;
  return processed;
}

static int sc_read_available(ServiceClient *c) {
  int total_lines = sc_drain_lines(c);

  for (;;) {
    char tmp[4096];
    ssize_t n;

    if (c->rlen + sizeof(tmp) + 1 > c->rcap) {
      size_t cap = c->rcap ? c->rcap * 2 : 8192;
      char *next;

      while (cap < c->rlen + sizeof(tmp) + 1)
        cap *= 2;
      next = realloc(c->rbuf, cap);
      if (!next)
        return -1;
      c->rbuf = next;
      c->rcap = cap;
    }
    n = recv(c->fd, tmp, sizeof(tmp), 0);
    if (n > 0) {
      int has_nl = memchr(tmp, '\n', (size_t)n) != NULL;

      memcpy(c->rbuf + c->rlen, tmp, (size_t)n);
      c->rlen += (size_t)n;
      c->rbuf[c->rlen] = '\0';
      if (has_nl)
        total_lines += sc_drain_lines(c);
      else
        c->rscan = c->rlen;
      if (c->rlen > SERVICE_CLIENT_MAX_RESPONSE_LINE &&
          c->rscan >= c->rlen) {
        c->closed = 1;
        return -1;
      }
      continue;
    }
    if (n == 0) {
      c->closed = 1;
      return total_lines > 0 ? total_lines : -1;
    }
    if (errno == EINTR)
      continue;
    if (errno == EAGAIN || errno == EWOULDBLOCK)
      break;
    c->closed = 1;
    return -1;
  }
  return total_lines;
}

int service_client_poll(ServiceClient *c, int timeout_ms) {
  struct pollfd pfd;
  int r;
  int lines = sc_drain_lines(c);

  if (c->closed)
    return lines > 0 ? lines : -1;
  pfd.fd = c->fd;
  pfd.events = POLLIN;
  pfd.revents = 0;
  r = poll(&pfd, 1, timeout_ms);
  if (r < 0) {
    if (errno == EINTR)
      return 0;
    return -1;
  }
  if (r == 0)
    return lines;
  if (pfd.revents & (POLLIN | POLLHUP | POLLERR | POLLNVAL)) {
    int n = sc_read_available(c);

    if (n < 0)
      return -1;
    lines += n;
  }
  return lines;
}

/* Returns 0 when all outstanding responses arrived, 1 on timeout while the
 * socket is still open, -1 on close/error. */
int service_client_wait_idle(ServiceClient *c, int timeout_ms) {
  double deadline = now_ms() + (double)timeout_ms;

  while (c->outstanding_sync > 0) {
    double rem = deadline - now_ms();
    int wait_ms;
    int r;

    if (rem <= 0.0)
      return 1;
    wait_ms = (int)rem;
    if (wait_ms < 1)
      wait_ms = 1;
    r = service_client_poll(c, wait_ms);
    if (r < 0)
      return -1;
  }
  return 0;
}

int service_client_fd(const ServiceClient *c) { return c->fd; }
int service_client_next_id(ServiceClient *c) { return ++c->next_id; }
int service_client_outstanding(const ServiceClient *c) { return c->outstanding; }
int service_client_outstanding_sync(const ServiceClient *c) {
  return c->outstanding_sync;
}
int service_client_closed(const ServiceClient *c) { return c->closed; }
int service_client_last_ok(const ServiceClient *c) { return c->last_response_ok; }
const char *service_client_last_response_id(const ServiceClient *c) {
  return c && c->last_response_id ? c->last_response_id : "";
}
const char *service_client_last_code(const ServiceClient *c) {
  return c->last_code ? c->last_code : "";
}
/* Borrowed human error message from the last regular response ("" when ok or
 * before any response). Never includes the capability token; bounded by the
 * service response contract and safe for host UI/log redaction/escaping. */
const char *service_client_last_error(const ServiceClient *c) {
  return c && c->last_error ? c->last_error : "";
}

int service_client_last_clipboard(const ServiceClient *c, const char **text,
                                  size_t *len, const char **action) {
  const char *t;

  if (!c || !c->last_has_clipboard)
    return 0;
  t = c->last_clipboard_text ? c->last_clipboard_text : "";
  if (text)
    *text = t;
  if (len)
    *len = strlen(t);
  if (action)
    *action = c->last_clipboard_action ? c->last_clipboard_action : "";
  return 1;
}

const ServiceErrorNav *service_client_last_error_nav(const ServiceClient *c) {
  return c ? &c->last_error_nav : NULL;
}

const ServiceDirResponse *service_client_last_dir_response(const ServiceClient *c) {
  return c ? &c->last_dir : NULL;
}

const ServiceGotoResponse *service_client_last_goto(const ServiceClient *c) {
  return c ? &c->last_goto : NULL;
}

const ServiceCutsResponse *service_client_last_cuts(const ServiceClient *c) {
  return c ? &c->last_cuts : NULL;
}

const ServiceCandidates *service_client_last_candidates(const ServiceClient *c) {
  return c ? &c->last_candidates : NULL;
}

const ServiceCodeConfig *service_client_last_code_config(const ServiceClient *c) {
  return c ? &c->last_code_config : NULL;
}

const ServiceCodeMounts *service_client_last_code_mounts(const ServiceClient *c) {
  return c ? &c->last_code_mounts : NULL;
}

const ServiceSaveAll *service_client_last_save_all(const ServiceClient *c) {
  return c ? &c->last_save_all : NULL;
}

int service_client_last_window_prompt_count(const ServiceClient *c) {
  return c ? c->last_window_prompt_count : 0;
}

const ServiceWindowPrompt *service_client_last_window_prompt_at(
    const ServiceClient *c, int index) {
  if (!c || index < 0 || index >= c->last_window_prompt_count)
    return NULL;
  return &c->last_window_prompts[index];
}

const ServiceCompare *service_client_last_compare(const ServiceClient *c) {
  return c ? &c->last_compare : NULL;
}

const ServiceViewEntry *service_view_find_entry(const ServiceView *v,
                                                 const char *id) {
  int i;

  if (!v || !id)
    return NULL;
  for (i = 0; i < v->n_entries; i++) {
    if (v->entries[i].id && strcmp(v->entries[i].id, id) == 0)
      return &v->entries[i];
  }
  return NULL;
}

const ServiceView *service_client_view(const ServiceClient *c) {
  return &c->view;
}

int service_client_view_updated(ServiceClient *c) {
  int v = c->view_changed;

  c->view_changed = 0;
  return v;
}

int service_client_external_event(ServiceClient *c) {
  int v = c->external_event;

  c->external_event = 0;
  return v;
}

int service_client_track_id(ServiceClient *c, const char *id) {
  int i;
  int slot = -1;

  if (!c || !id || !id[0])
    return -1;
  for (i = 0; i < SERVICE_CLIENT_MAX_TRACKED; i++) {
    if (c->tracked[i].used && c->tracked[i].id &&
        strcmp(c->tracked[i].id, id) == 0) {
      slot = i;
      break;
    }
    if (!c->tracked[i].used && slot < 0)
      slot = i;
  }
  if (slot < 0)
    return -1;
  free(c->tracked[slot].id);
  memset(&c->tracked[slot], 0, sizeof(c->tracked[slot]));
  c->tracked[slot].id = xstrdup0(id);
  if (!c->tracked[slot].id)
    return -1;
  c->tracked[slot].used = 1;
  return 0;
}

void service_client_untrack_id(ServiceClient *c, const char *id) {
  int i;

  if (!c || !id || !id[0])
    return;
  for (i = 0; i < SERVICE_CLIENT_MAX_TRACKED; i++) {
    if (c->tracked[i].used && c->tracked[i].id &&
        strcmp(c->tracked[i].id, id) == 0) {
      free(c->tracked[i].id);
      c->tracked[i].id = NULL;
      c->tracked[i].used = 0;
      c->tracked[i].done = 0;
      return;
    }
  }
}

int service_client_take_tracked(ServiceClient *c, const char *id, int *ok,
                                int *seq, char *code, size_t codecap,
                                char *err, size_t errcap) {
  int i;

  if (!c || !id || !id[0])
    return 0;
  for (i = 0; i < SERVICE_CLIENT_MAX_TRACKED; i++) {
    ServiceTracked *t = &c->tracked[i];

    if (!t->used || !t->id || strcmp(t->id, id) != 0)
      continue;
    if (!t->done)
      return 0;
    if (ok)
      *ok = t->ok;
    if (seq)
      *seq = t->seq;
    if (code && codecap > 0)
      snprintf(code, codecap, "%s", t->code);
    if (err && errcap > 0)
      snprintf(err, errcap, "%s", t->error);
    free(t->id);
    t->id = NULL;
    t->used = 0;
    t->done = 0;
    return 1;
  }
  return 0;
}

int service_client_send_request(ServiceClient *c, const char *line) {
  if (c->closed)
    return -1;
  if (send_line_fd(c->fd, line) != 0) {
    c->closed = 1;
    return -1;
  }
  c->outstanding++;
  c->outstanding_sync++;
  return 0;
}

static int send_async_request(ServiceClient *c, const char *line,
                              const char *id, int kind) {
  int slot = -1;
  int i;

  if (!c || c->closed || !line || !id || !id[0])
    return -1;
  for (i = 0; i < SERVICE_CLIENT_MAX_ASYNC; i++) {
    if (!c->async_ids[i]) {
      slot = i;
      break;
    }
  }
  if (slot < 0)
    return -1;
  c->async_ids[slot] = xstrdup0(id);
  if (!c->async_ids[slot])
    return -1;
  c->async_kinds[slot] = kind;
  if (send_line_fd(c->fd, line) != 0) {
    free(c->async_ids[slot]);
    c->async_ids[slot] = NULL;
    c->async_kinds[slot] = 0;
    c->closed = 1;
    return -1;
  }
  c->outstanding++;
  return 0;
}

static int async_pending_kind(const ServiceClient *c, int kind) {
  int i;
  int n = 0;

  if (!c)
    return 0;
  for (i = 0; i < SERVICE_CLIENT_MAX_ASYNC; i++)
    if (c->async_ids[i] && c->async_kinds[i] == kind)
      n++;
  return n;
}

int service_client_workspace_search_pending(const ServiceClient *c) {
  return async_pending_kind(c, SERVICE_CLIENT_ASYNC_SEARCH);
}

int service_client_symbols_pending(const ServiceClient *c) {
  return async_pending_kind(c, SERVICE_CLIENT_ASYNC_SYMBOL);
}

int service_client_man_pending(const ServiceClient *c) {
  return async_pending_kind(c, SERVICE_CLIENT_ASYNC_MAN);
}

int service_client_vc_pending(const ServiceClient *c) {
  return async_pending_kind(c, SERVICE_CLIENT_ASYNC_VC);
}

int service_client_docker_pending(const ServiceClient *c) {
  return async_pending_kind(c, SERVICE_CLIENT_ASYNC_DOCKER);
}

int service_client_take_vc(ServiceClient *c, ServiceVcResult *out) {
  if (!c || !out || c->n_vc_results <= 0)
    return 0;
  *out = c->vc_results[0];
  if (c->n_vc_results > 1)
    memmove(&c->vc_results[0], &c->vc_results[1],
            (size_t)(c->n_vc_results - 1) * sizeof(c->vc_results[0]));
  c->n_vc_results--;
  memset(&c->vc_results[c->n_vc_results], 0, sizeof(c->vc_results[0]));
  return 1;
}

int service_client_take_docker(ServiceClient *c, ServiceDockerResult *out) {
  if (!c || !out || c->n_docker_results <= 0)
    return 0;
  *out = c->docker_results[0];
  if (c->n_docker_results > 1)
    memmove(&c->docker_results[0], &c->docker_results[1],
            (size_t)(c->n_docker_results - 1) *
                sizeof(c->docker_results[0]));
  c->n_docker_results--;
  memset(&c->docker_results[c->n_docker_results], 0,
         sizeof(c->docker_results[0]));
  return 1;
}

int service_client_take_man(ServiceClient *c, ServiceManResult *out) {
  if (!c || !out || c->n_man_results <= 0)
    return 0;
  *out = c->man_results[0];
  if (c->n_man_results > 1)
    memmove(&c->man_results[0], &c->man_results[1],
            (size_t)(c->n_man_results - 1) * sizeof(c->man_results[0]));
  c->n_man_results--;
  memset(&c->man_results[c->n_man_results], 0, sizeof(c->man_results[0]));
  return 1;
}

int service_client_take_workspace_search(ServiceClient *c,
                                         ServiceSearchResult *out) {
  if (!c || !out || c->n_async_results <= 0)
    return 0;
  *out = c->async_results[0];
  if (c->n_async_results > 1)
    memmove(&c->async_results[0], &c->async_results[1],
            (size_t)(c->n_async_results - 1) * sizeof(c->async_results[0]));
  c->n_async_results--;
  memset(&c->async_results[c->n_async_results], 0,
         sizeof(c->async_results[0]));
  return 1;
}

int service_client_take_symbol(ServiceClient *c, ServiceSymbolResult *out) {
  if (!c || !out || c->n_symbol_results <= 0)
    return 0;
  *out = c->symbol_results[0];
  if (c->n_symbol_results > 1)
    memmove(&c->symbol_results[0], &c->symbol_results[1],
            (size_t)(c->n_symbol_results - 1) * sizeof(c->symbol_results[0]));
  c->n_symbol_results--;
  memset(&c->symbol_results[c->n_symbol_results], 0,
         sizeof(c->symbol_results[0]));
  return 1;
}

static int send_symbol_request(ServiceClient *c, int *id_out,
                               const char *op, const char *fields,
                               char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  int id;

  if (!c || c->closed || !op || !op[0]) {
    snprintf(errbuf, errcap, "cannot send symbol query");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "w%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":") != 0 ||
      sb_json_string(&b, op) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (fields && fields[0]) {
    if (sb_puts(&b, ",") != 0 || sb_puts(&b, fields) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_SYMBOL) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send symbol query");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_workspace_symbol(ServiceClient *c, int *id_out,
                                    const char *query, int limit,
                                    int timeout_ms, char *errbuf,
                                    size_t errcap) {
  StrBuf f;
  char nbuf[64];
  int rc;

  if (!c || !query || !query[0]) {
    snprintf(errbuf, errcap, "missing query");
    return -1;
  }
  memset(&f, 0, sizeof(f));
  if (sb_puts(&f, "\"query\":") != 0 || sb_json_string(&f, query) != 0 ||
      sb_puts(&f, ",\"limit\":") != 0) {
    free(f.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", limit);
  if (sb_puts(&f, nbuf) != 0 || sb_puts(&f, ",\"timeout_ms\":") != 0) {
    free(f.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
  if (sb_puts(&f, nbuf) != 0) {
    free(f.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  rc = send_symbol_request(c, id_out, "workspace-symbol",
                           f.data ? f.data : "", errbuf, errcap);
  free(f.data);
  return rc;
}

int service_client_references(ServiceClient *c, int *id_out,
                              const char *symbol, const char *path,
                              int include_declaration, int limit,
                              int timeout_ms, char *errbuf, size_t errcap) {
  StrBuf f;
  char nbuf[64];
  int rc;
  int first = 1;

  if (!c) {
    snprintf(errbuf, errcap, "cannot send references");
    return -1;
  }
  memset(&f, 0, sizeof(f));
  if (symbol && symbol[0]) {
    if (sb_puts(&f, "\"symbol\":") != 0 || sb_json_string(&f, symbol) != 0) {
      free(f.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    first = 0;
  }
  if (path && path[0]) {
    if ((!first && sb_puts(&f, ",") != 0) ||
        sb_puts(&f, "\"path\":") != 0 || sb_json_string(&f, path) != 0) {
      free(f.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    first = 0;
  }
  if ((!first && sb_puts(&f, ",") != 0) ||
      sb_puts(&f, "\"include_declaration\":") != 0 ||
      sb_puts(&f, include_declaration ? "true" : "false") != 0 ||
      sb_puts(&f, ",\"limit\":") != 0) {
    free(f.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", limit);
  if (sb_puts(&f, nbuf) != 0 || sb_puts(&f, ",\"timeout_ms\":") != 0) {
    free(f.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
  if (sb_puts(&f, nbuf) != 0) {
    free(f.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  rc = send_symbol_request(c, id_out, "references",
                           f.data ? f.data : "", errbuf, errcap);
  free(f.data);
  return rc;
}

int service_client_symbol_cancel(ServiceClient *c, const char *request_id,
                                 char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  int id;
  int slot = -1;
  int i;

  if (!c || !request_id || !request_id[0]) {
    snprintf(errbuf, errcap, "missing request id");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "w%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"symbol-cancel\",\"request_id\":") != 0 ||
      sb_json_string(&b, request_id) != 0 ||
      sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  for (i = 0; i < SERVICE_CLIENT_MAX_ASYNC; i++) {
    if (!c->async_ids[i]) {
      slot = i;
      break;
    }
  }
  if (slot < 0) {
    free(b.data);
    snprintf(errbuf, errcap, "too many pending requests");
    return -1;
  }
  c->async_ids[slot] = xstrdup0(idbuf);
  if (!c->async_ids[slot]) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  c->async_kinds[slot] = SERVICE_CLIENT_ASYNC_SYMBOL_CANCEL;
  if (send_line_fd(c->fd, b.data) != 0) {
    free(c->async_ids[slot]);
    c->async_ids[slot] = NULL;
    c->async_kinds[slot] = 0;
    free(b.data);
    c->closed = 1;
    snprintf(errbuf, errcap, "cannot send symbol-cancel");
    return -1;
  }
  c->outstanding++;
  free(b.data);
  return 0;
}

int service_client_workspace_search(ServiceClient *c, int *id_out,
                                    const char *query, const char *path,
                                    int regex, int case_sensitive,
                                    int max_results, int timeout_ms,
                                    const char *scope, const char *view,
                                    int recurse,
                                    char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;

  if (!c || !query || !query[0]) {
    snprintf(errbuf, errcap, "missing query");
    return -1;
  }
  if (!path || !path[0])
    path = ".";
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "w%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"workspace-search\",\"query\":") != 0 ||
      sb_json_string(&b, query) != 0 ||
      sb_puts(&b, ",\"path\":") != 0 ||
      sb_json_string(&b, path) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  {
    const ServiceView *sv = service_client_view(c);
    const ServiceViewEntry *ae = NULL;
    const ServicePane *ap = sv ? service_active_pane(sv) : NULL;

    if (view && view[0]) {
      if (sb_puts(&b, ",\"view\":") != 0 ||
          sb_json_string(&b, view) != 0) {
        free(b.data);
        snprintf(errbuf, errcap, "out of memory");
        return -1;
      }
    } else {
      if (sv && sv->focus && sv->focus[0])
        ae = service_view_find_entry(sv, sv->focus);
      if (!ae && ap && ap->view && ap->view[0])
        ae = service_view_find_entry(sv, ap->view);
      if (ae && ae->id && ae->id[0]) {
        if (sb_puts(&b, ",\"view\":") != 0 ||
            sb_json_string(&b, ae->id) != 0) {
          free(b.data);
          snprintf(errbuf, errcap, "out of memory");
          return -1;
        }
      }
    }
    if (ap && ap->id && ap->id[0]) {
      if (sb_puts(&b, ",\"pane\":") != 0 ||
          sb_json_string(&b, ap->id) != 0) {
        free(b.data);
        snprintf(errbuf, errcap, "out of memory");
        return -1;
      }
    }
  }
  if (sb_puts(&b, ",\"regex\":") != 0 ||
      sb_puts(&b, regex ? "true" : "false") != 0 ||
      sb_puts(&b, ",\"case_sensitive\":") != 0 ||
      sb_puts(&b, case_sensitive ? "true" : "false") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (scope && scope[0] && strcmp(scope, "files") != 0) {
    if (sb_puts(&b, ",\"scope\":") != 0 || sb_json_string(&b, scope) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"recurse\":") != 0 ||
      sb_puts(&b, recurse ? "true" : "false") != 0 ||
      sb_puts(&b, ",\"max_results\":") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", max_results);
  if (sb_puts(&b, nbuf) != 0 || sb_puts(&b, ",\"timeout_ms\":") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
  if (sb_puts(&b, nbuf) != 0 ||
      sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_SEARCH) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send workspace-search");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_docker(ServiceClient *c, int *id_out, const char *action,
                          const char *container, int timeout_ms,
                          char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;

  if (!c || !action || !action[0]) {
    snprintf(errbuf, errcap, "missing docker action");
    return -1;
  }
  if ((strcmp(action, "details") == 0 || strcmp(action, "stop") == 0) &&
      (!container || !container[0])) {
    snprintf(errbuf, errcap, "missing container target");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "d%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"docker\",\"action\":") != 0 ||
      sb_json_string(&b, action) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (container && container[0]) {
    if (sb_puts(&b, ",\"container\":") != 0 ||
        sb_json_string(&b, container) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (timeout_ms > 0) {
    if (sb_puts(&b, ",\"timeout_ms\":") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
    if (sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_DOCKER) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send docker request");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_man(ServiceClient *c, int *id_out, const char *page,
                       const char *section, int timeout_ms, char *errbuf,
                       size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;

  if (!c || !page || !page[0]) {
    snprintf(errbuf, errcap, "missing page");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "m%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"man\",\"page\":") != 0 ||
      sb_json_string(&b, page) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (section && section[0]) {
    if (sb_puts(&b, ",\"section\":") != 0 ||
        sb_json_string(&b, section) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (timeout_ms > 0) {
    if (sb_puts(&b, ",\"timeout_ms\":") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
    if (sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_MAN) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send man");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_vc_ext2(ServiceClient *c, int *id_out, const char *action,
                           const char *path, const char *mode,
                           const char *scope, const char *commit,
                           int untracked, int limit, int timeout_ms,
                           const char *format, const char *search,
                           const char *range, char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;

  if (!c || !action || !action[0]) {
    snprintf(errbuf, errcap, "missing vc action");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "v%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"vc\",\"action\":") != 0 ||
      sb_json_string(&b, action) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (path && path[0]) {
    if (sb_puts(&b, ",\"path\":") != 0 ||
        sb_json_string(&b, path) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (mode && mode[0]) {
    if (sb_puts(&b, ",\"mode\":") != 0 ||
        sb_json_string(&b, mode) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (scope && scope[0]) {
    if (sb_puts(&b, ",\"scope\":") != 0 ||
        sb_json_string(&b, scope) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (commit && commit[0]) {
    if (sb_puts(&b, ",\"commit\":") != 0 ||
        sb_json_string(&b, commit) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (untracked >= 0) {
    if (sb_puts(&b, untracked ? ",\"untracked\":true"
                              : ",\"untracked\":false") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (limit > 0) {
    if (sb_puts(&b, ",\"limit\":") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    snprintf(nbuf, sizeof(nbuf), "%d", limit);
    if (sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (format && format[0]) {
    if (sb_puts(&b, ",\"format\":") != 0 ||
        sb_json_string(&b, format) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (search && search[0]) {
    if (sb_puts(&b, ",\"search\":") != 0 ||
        sb_json_string(&b, search) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (range && range[0]) {
    if (sb_puts(&b, ",\"range\":") != 0 ||
        sb_json_string(&b, range) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (timeout_ms > 0) {
    if (sb_puts(&b, ",\"timeout_ms\":") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
    if (sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_VC) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send vc");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_vc_gh(ServiceClient *c, int *id_out, const char *action,
                         const char *path, const char *owner_repo, int number,
                         const char *branch, const char *tag,
                         const char *thread_id, int all, int timeout_ms,
                         char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;

  if (!c || !action || !action[0]) {
    snprintf(errbuf, errcap, "missing vc action");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "v%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"vc\",\"action\":") != 0 ||
      sb_json_string(&b, action) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (path && path[0]) {
    if (sb_puts(&b, ",\"path\":") != 0 || sb_json_string(&b, path) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (owner_repo && owner_repo[0]) {
    if (sb_puts(&b, ",\"owner_repo\":") != 0 ||
        sb_json_string(&b, owner_repo) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (number > 0) {
    snprintf(nbuf, sizeof(nbuf), "%d", number);
    if (sb_puts(&b, ",\"number\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (branch && branch[0]) {
    if (sb_puts(&b, ",\"branch\":") != 0 ||
        sb_json_string(&b, branch) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (tag && tag[0]) {
    if (sb_puts(&b, ",\"tag\":") != 0 || sb_json_string(&b, tag) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (thread_id && thread_id[0]) {
    if (sb_puts(&b, ",\"thread_id\":") != 0 ||
        sb_json_string(&b, thread_id) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (all >= 0) {
    if (sb_puts(&b, all ? ",\"all\":true" : ",\"all\":false") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (timeout_ms > 0) {
    snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
    if (sb_puts(&b, ",\"timeout_ms\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_VC) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send vc");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_vc_apply(ServiceClient *c, int *id_out, const char *path,
                            const char *mode, const char *scope,
                            const char *commit, int hunk, int old_start,
                            int new_start, int reverse, int timeout_ms,
                            char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;

  if (!c) {
    snprintf(errbuf, errcap, "missing vc client");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "v%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"vc\",\"action\":\"apply\"") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (path && path[0]) {
    if (sb_puts(&b, ",\"path\":") != 0 || sb_json_string(&b, path) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (mode && mode[0]) {
    if (sb_puts(&b, ",\"mode\":") != 0 || sb_json_string(&b, mode) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (scope && scope[0]) {
    if (sb_puts(&b, ",\"scope\":") != 0 || sb_json_string(&b, scope) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (commit && commit[0]) {
    if (sb_puts(&b, ",\"commit\":") != 0 || sb_json_string(&b, commit) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  snprintf(nbuf, sizeof(nbuf), "%d", hunk);
  if (sb_puts(&b, ",\"hunk\":") != 0 || sb_puts(&b, nbuf) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (old_start > 0) {
    snprintf(nbuf, sizeof(nbuf), "%d", old_start);
    if (sb_puts(&b, ",\"old_start\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (new_start > 0) {
    snprintf(nbuf, sizeof(nbuf), "%d", new_start);
    if (sb_puts(&b, ",\"new_start\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (reverse) {
    if (sb_puts(&b, ",\"reverse\":true") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (timeout_ms > 0) {
    snprintf(nbuf, sizeof(nbuf), "%d", timeout_ms);
    if (sb_puts(&b, ",\"timeout_ms\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, ",\"source\":\"window\",\"actor\":\"window\"}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (send_async_request(c, b.data, idbuf, SERVICE_CLIENT_ASYNC_VC) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send vc");
    return -1;
  }
  free(b.data);
  if (id_out)
    *id_out = id;
  return 0;
}

int service_client_vc_ext(ServiceClient *c, int *id_out, const char *action,
                          const char *path, const char *mode,
                          const char *scope, const char *commit, int untracked,
                          int limit, int timeout_ms, char *errbuf,
                          size_t errcap) {
  return service_client_vc_ext2(c, id_out, action, path, mode, scope, commit,
                                untracked, limit, timeout_ms, NULL, NULL, NULL,
                                errbuf, errcap);
}

int service_client_vc(ServiceClient *c, int *id_out, const char *action,
                       const char *path, const char *mode, int limit,
                       int timeout_ms, char *errbuf, size_t errcap) {
  return service_client_vc_ext(c, id_out, action, path, mode, NULL, NULL, -1,
                               limit, timeout_ms, errbuf, errcap);
}

static int wait_response_id(ServiceClient *c, const char *want_id,
                            int timeout_ms, char *errbuf, size_t errcap) {
  double deadline = now_ms() + (double)timeout_ms;

  for (;;) {
    double rem;
    int wait_ms;
    int r;

    if (c->last_response_id && strcmp(c->last_response_id, want_id) == 0)
      return 0;
    rem = deadline - now_ms();
    if (rem <= 0.0) {
      snprintf(errbuf, errcap, "timeout waiting for response id=%s", want_id);
      return -1;
    }
    wait_ms = (int)rem;
    if (wait_ms < 1)
      wait_ms = 1;
    r = service_client_poll(c, wait_ms);
    if (r < 0) {
      snprintf(errbuf, errcap, "socket closed while waiting for %s", want_id);
      return -1;
    }
  }
}

static int send_attach_request(ServiceClient *c, const char *line) {
  return send_line_fd(c->fd, line);
}

int service_client_attach_ext_sized(ServiceClient *c, const char *socket_path,
                                    const char *token, const char *role,
                                    int view_window, int view_only_events,
                                    int request_processes,
                                    int request_process_actions,
                                    const char *host_token,
                                    int initial_cols, int initial_rows,
                                    int *initial_resize_applied,
                                    char *errbuf, size_t errcap) {
  struct sockaddr_un addr;
  StrBuf b;
  const ServiceView *v;
  int resized = 0;

  if (initial_resize_applied)
    *initial_resize_applied = 0;
  service_client_reset(c);
  memset(&addr, 0, sizeof(addr));
  addr.sun_family = AF_UNIX;
  if (!socket_path || strlen(socket_path) >= sizeof(addr.sun_path)) {
    snprintf(errbuf, errcap, "socket path too long");
    return -1;
  }
  snprintf(addr.sun_path, sizeof(addr.sun_path), "%s", socket_path);
  c->fd = socket(AF_UNIX, SOCK_STREAM, 0);
  if (c->fd < 0) {
    snprintf(errbuf, errcap, "socket: %s", strerror(errno));
    return -1;
  }
  if (connect(c->fd, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
    snprintf(errbuf, errcap, "connect %s: %s", socket_path, strerror(errno));
    close(c->fd);
    c->fd = -1;
    return -1;
  }
  {
    int fl = fcntl(c->fd, F_GETFL, 0);

    if (fl >= 0)
      (void)fcntl(c->fd, F_SETFL, fl | O_NONBLOCK);
  }

  /* hello: capability token and optional host capability token are sent only
   * here, never logged. */
  memset(&b, 0, sizeof(b));
  {
    int need_caps = view_window || view_only_events || request_processes ||
                    request_process_actions;
    int first_cap = 1;

    if (sb_puts(&b, "{\"v\":1,\"id\":\"hello\",\"op\":\"hello\","
                    "\"protocol\":\"trich-context\",\"protocol_version\":1,"
                    "\"source\":\"window\",\"actor\":\"window\",\"role\":") != 0 ||
        sb_json_string(&b, role && role[0] ? role : "edit") != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "cannot send hello");
      return -1;
    }
    if (need_caps) {
      if (sb_puts(&b, ",\"capabilities\":[") != 0) {
        free(b.data);
        snprintf(errbuf, errcap, "cannot send hello");
        return -1;
      }
      if (view_window) {
        if (sb_puts(&b, "\"view-window-v1\",\"view-deltas-v1\"") != 0) {
          free(b.data);
          snprintf(errbuf, errcap, "cannot send hello");
          return -1;
        }
        first_cap = 0;
      }
      if (view_only_events) {
        if ((!first_cap && sb_puts(&b, ",") != 0) ||
            sb_puts(&b, "\"view-only-events\"") != 0) {
          free(b.data);
          snprintf(errbuf, errcap, "cannot send hello");
          return -1;
        }
        first_cap = 0;
      }
      if (request_processes) {
        if ((!first_cap && sb_puts(&b, ",") != 0) ||
            sb_puts(&b, "\"processes\"") != 0) {
          free(b.data);
          snprintf(errbuf, errcap, "cannot send hello");
          return -1;
        }
        first_cap = 0;
      }
      if (request_process_actions) {
        if ((!first_cap && sb_puts(&b, ",") != 0) ||
            sb_puts(&b, "\"process-actions\",\"docker\",\"apt\"") != 0) {
          free(b.data);
          snprintf(errbuf, errcap, "cannot send hello");
          return -1;
        }
        first_cap = 0;
      }
      if (sb_puts(&b, "]") != 0 ||
          (view_window && sb_puts(&b, ",\"view_schema\":2") != 0)) {
        free(b.data);
        snprintf(errbuf, errcap, "cannot send hello");
        return -1;
      }
    }
    if ((request_processes || request_process_actions) && host_token &&
        host_token[0]) {
      if (sb_puts(&b, ",\"host_token\":") != 0 ||
          sb_json_string(&b, host_token) != 0) {
        free(b.data);
        snprintf(errbuf, errcap, "cannot send hello");
        return -1;
      }
    }
  }
  if (sb_puts(&b, ",\"token\":") != 0 || sb_json_string(&b, token ? token : "") != 0 ||
      sb_puts(&b, "}") != 0 || send_attach_request(c, b.data) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send hello");
    return -1;
  }
  free(b.data);
  if (wait_response_id(c, "hello", SERVICE_CLIENT_WAIT_MS, errbuf, errcap) != 0)
    return -1;
  if (!c->last_response_ok) {
    snprintf(errbuf, errcap, "hello failed: %s: %s",
             c->last_code && c->last_code[0] ? c->last_code : "error",
             c->last_error && c->last_error[0] ? c->last_error : "rejected");
    return -1;
  }
  if (view_window || view_only_events) {
    const char *reason = NULL;

    if (view_window) {
      if (c->server_view_schema != 2)
        reason = "view_schema_mismatch";
      else if (!cap_list_has(c->server_caps, c->n_server_caps,
                             "view-window-v1"))
        reason = "missing_capability_view_window";
      else if (!cap_list_has(c->negotiated_caps, c->n_negotiated_caps,
                             "view-window-v1"))
        reason = "view_window_not_negotiated";
    }
    if (!reason && view_only_events) {
      if (!cap_list_has(c->server_caps, c->n_server_caps,
                        "view-only-events"))
        reason = "missing_capability_view_only";
      else if (!cap_list_has(c->negotiated_caps, c->n_negotiated_caps,
                             "view-only-events"))
        reason = "view_only_not_negotiated";
    }
    if (reason) {
      snprintf(errbuf, errcap, "%s", reason);
      return 1;
    }
  }

  /* First view: when a window geometry is already known, combine the initial
   * resize with the first view request so the service serializes/builds the
   * view once at the final size instead of returning a default-size snapshot
   * followed by a second full snapshot after a separate resize roundtrip.
   * Read-only roles cannot apply the resize event and keep the plain view
   * path; a service that rejects or does not return a view on the apply
   * response falls back to the regular view request. */
  if (initial_cols > 0 && initial_rows > 0 && role &&
      strcmp(role, "read-only") != 0) {
    char req[256];

    snprintf(req, sizeof(req),
             "{\"v\":1,\"id\":\"view\",\"op\":\"apply\","
             "\"event\":[\"resize\",%d,%d],\"source\":\"window\","
             "\"actor\":\"window\"}", initial_cols, initial_rows);
    if (send_attach_request(c, req) != 0) {
      snprintf(errbuf, errcap, "cannot send view resize");
      return -1;
    }
    if (wait_response_id(c, "view", SERVICE_CLIENT_WAIT_MS, errbuf,
                         errcap) != 0)
      return -1;
    if (c->last_response_ok && c->last_response_has_view)
      resized = 1;
  }
  if (!resized) {
    /* Clear the previous (apply) response id before sending the fallback view
     * request; wait_response_id matches the last response id immediately. */
    free(c->last_response_id);
    c->last_response_id = NULL;
    c->last_response_ok = 0;
    c->last_response_has_view = 0;
    if (send_attach_request(c,
          "{\"v\":1,\"id\":\"view\",\"op\":\"view\","
          "\"source\":\"window\",\"actor\":\"window\"}") != 0) {
      snprintf(errbuf, errcap, "cannot send view");
      return -1;
    }
    if (wait_response_id(c, "view", SERVICE_CLIENT_WAIT_MS, errbuf,
                         errcap) != 0)
      return -1;
    if (!c->last_response_ok) {
      snprintf(errbuf, errcap, "view failed: %s",
               c->last_code && c->last_code[0] ? c->last_code : "error");
      return -1;
    }
    if (!c->last_response_has_view) {
      snprintf(errbuf, errcap, "view response missing view");
      return -1;
    }
  }
  if (initial_resize_applied)
    *initial_resize_applied = resized;
  v = &c->view;
  {
    char sub[256];

    snprintf(sub, sizeof(sub),
             "{\"v\":1,\"id\":\"sub0\",\"op\":\"subscribe\",\"since_seq\":%d,"
             "\"source\":\"window\",\"actor\":\"window\"}", v->seq);
    if (send_attach_request(c, sub) != 0) {
      snprintf(errbuf, errcap, "cannot send subscribe");
      return -1;
    }
  }
  if (wait_response_id(c, "sub0", SERVICE_CLIENT_WAIT_MS, errbuf, errcap) != 0)
    return -1;
  if (!c->last_response_ok) {
    snprintf(errbuf, errcap, "subscribe failed: %s",
             c->last_code && c->last_code[0] ? c->last_code : "error");
    return -1;
  }
  /* Keep view_changed set so the host logs/renders the initial view. */
  c->view_changed = 1;
  return 0;
}

int service_client_attach_ext(ServiceClient *c, const char *socket_path,
                              const char *token, const char *role,
                              int view_window, int view_only_events,
                              int request_processes,
                              int request_process_actions,
                              const char *host_token,
                              char *errbuf, size_t errcap) {
  return service_client_attach_ext_sized(c, socket_path, token, role,
                                         view_window, view_only_events,
                                         request_processes,
                                         request_process_actions, host_token,
                                         0, 0, NULL, errbuf, errcap);
}

int service_client_attach_windowed(ServiceClient *c, const char *socket_path,
                                   const char *token, const char *role,
                                   int view_window, int view_only_events,
                                   char *errbuf, size_t errcap) {
  return service_client_attach_ext(c, socket_path, token, role, view_window,
                                   view_only_events, 0, 0, NULL, errbuf, errcap);
}

int service_client_attach(ServiceClient *c, const char *socket_path,
                          const char *token, const char *role,
                          char *errbuf, size_t errcap) {
  return service_client_attach_windowed(c, socket_path, token, role, 0, 0,
                                        errbuf, errcap);
}

int service_client_view_point(ServiceClient *c, const char *view_id, int line,
                              int col, int *offset_out, char *errbuf,
                              size_t errcap) {
  StrBuf b;
  char idbuf[64];
  int id;
  int ok;

  if (!c || !offset_out) {
    snprintf(errbuf, errcap, "invalid view-point request");
    return -1;
  }
  if (line < 0)
    line = 0;
  if (col < 0)
    col = 0;
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "w%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"view-point\",\"source\":\"window\","
                  "\"actor\":\"window\",\"line\":") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  {
    char nbuf[64];

    snprintf(nbuf, sizeof(nbuf), "%d", line);
    if (sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
    snprintf(nbuf, sizeof(nbuf), "%d", col);
    if (sb_puts(&b, ",\"col\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (view_id && view_id[0]) {
    if (sb_puts(&b, ",\"view\":") != 0 ||
        sb_json_string(&b, view_id) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, "}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (service_client_send_request(c, b.data) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send view-point");
    return -1;
  }
  free(b.data);
  if (wait_response_id(c, idbuf, SERVICE_CLIENT_WAIT_MS, errbuf, errcap) != 0)
    return -1;
  ok = c->last_response_ok;
  if (!ok) {
    snprintf(errbuf, errcap, "%s: %s",
             c->last_code && c->last_code[0] ? c->last_code : "error",
             c->last_error && c->last_error[0] ? c->last_error : "rejected");
    return -1;
  }
  if (!c->last_has_offset) {
    snprintf(errbuf, errcap, "view-point response has no offset");
    return -1;
  }
  *offset_out = c->last_offset;
  return 0;
}

int service_client_outline_foldable(ServiceClient *c, const char *view_id,
                                    int line, ServiceOutlineFold *out,
                                    char *errbuf, size_t errcap) {
  StrBuf b;
  char idbuf[64];
  int id;

  if (!c || !out) {
    snprintf(errbuf, errcap, "invalid outline request");
    return -1;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "w%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"outline\",\"action\":\"foldable\","
                  "\"source\":\"window\",\"actor\":\"window\"") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (view_id && view_id[0]) {
    if (sb_puts(&b, ",\"view\":") != 0 ||
        sb_json_string(&b, view_id) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (line >= 0) {
    char nbuf[64];

    snprintf(nbuf, sizeof(nbuf), "%d", line);
    if (sb_puts(&b, ",\"line\":") != 0 || sb_puts(&b, nbuf) != 0) {
      free(b.data);
      snprintf(errbuf, errcap, "out of memory");
      return -1;
    }
  }
  if (sb_puts(&b, "}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (service_client_send_request(c, b.data) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send outline query");
    return -1;
  }
  free(b.data);
  if (wait_response_id(c, idbuf, SERVICE_CLIENT_WAIT_MS, errbuf, errcap) != 0)
    return -1;
  if (!c->last_response_ok) {
    snprintf(errbuf, errcap, "%s: %s",
             c->last_code && c->last_code[0] ? c->last_code : "error",
             c->last_error && c->last_error[0] ? c->last_error : "rejected");
    return -1;
  }
  if (!c->last_has_outline) {
    snprintf(errbuf, errcap, "outline response has no foldable result");
    return -1;
  }
  *out = c->last_outline;
  return 0;
}

static ServiceRange *range_cache_find(ServiceClient *c, const char *view_id,
                                       int start_line, int expected_revision) {
  int i;

  if (!c || !view_id || !view_id[0])
    return NULL;
  for (i = 0; i < SERVICE_CLIENT_RANGE_CACHE_CAP; i++) {
    ServiceRange *r = &c->range_cache[i];

    if (!r->valid || !r->view_id)
      continue;
    if (strcmp(r->view_id, view_id) == 0 && r->start_line == start_line &&
        r->content_revision == expected_revision)
      return r;
  }
  return NULL;
}

const ServiceRange *service_client_cached_view_range(
    const ServiceClient *c, const char *view_id, int start_line,
    int expected_revision) {
  return range_cache_find((ServiceClient *)c, view_id, start_line,
                          expected_revision);
}

const ServiceRange *service_client_range_for_line(const ServiceClient *c,
                                                  const char *view_id,
                                                  int global_line,
                                                  int expected_revision) {
  int i;

  if (!c || !view_id || !view_id[0] || global_line < 0)
    return NULL;
  for (i = 0; i < SERVICE_CLIENT_RANGE_CACHE_CAP; i++) {
    const ServiceRange *r = &c->range_cache[i];

    if (!r->valid || !r->view_id)
      continue;
    if (strcmp(r->view_id, view_id) != 0 ||
        r->content_revision != expected_revision)
      continue;
    if (global_line >= r->start_line &&
        global_line < r->start_line + r->n_lines)
      return r;
  }
  return NULL;
}

int service_client_view_range_fetch(ServiceClient *c, const char *view_id,
                                    int start_line, int count,
                                    int expected_revision,
                                    const ServiceRange **out, char *errbuf,
                                    size_t errcap) {
  StrBuf b;
  char idbuf[64];
  char nbuf[64];
  int id;
  int req_count;
  ServiceRange *cached;
  int i;
  int slot;
  char view_buf[256];

  if (!c || !view_id || !view_id[0] || !out) {
    snprintf(errbuf, errcap, "invalid view-range request");
    return -1;
  }
  snprintf(view_buf, sizeof(view_buf), "%s", view_id);
  if (start_line < 0)
    start_line = 0;
  if (count < 1)
    count = 64;
  if (count > SERVICE_CLIENT_MAX_WINDOW_LINES)
    count = SERVICE_CLIENT_MAX_WINDOW_LINES;
  req_count = count;
  cached = range_cache_find(c, view_buf, start_line, expected_revision);
  if (cached && cached->requested_count >= req_count) {
    *out = cached;
    return 0;
  }
  id = service_client_next_id(c);
  snprintf(idbuf, sizeof(idbuf), "w%d", id);
  memset(&b, 0, sizeof(b));
  if (sb_puts(&b, "{\"v\":1,\"id\":\"") != 0 ||
      sb_puts(&b, idbuf) != 0 ||
      sb_puts(&b, "\",\"op\":\"view-range\",\"source\":\"window\","
                  "\"actor\":\"window\",\"view\":") != 0 ||
      sb_json_string(&b, view_buf) != 0 ||
      sb_puts(&b, ",\"start_line\":") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", start_line);
  if (sb_puts(&b, nbuf) != 0 || sb_puts(&b, ",\"count\":") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  snprintf(nbuf, sizeof(nbuf), "%d", req_count);
  if (sb_puts(&b, nbuf) != 0 || sb_puts(&b, "}") != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "out of memory");
    return -1;
  }
  if (service_client_send_request(c, b.data) != 0) {
    free(b.data);
    snprintf(errbuf, errcap, "cannot send view-range");
    return -1;
  }
  free(b.data);
  if (wait_response_id(c, idbuf, SERVICE_CLIENT_WAIT_MS, errbuf, errcap) != 0)
    return -1;
  if (!c->last_response_ok) {
    snprintf(errbuf, errcap, "%s: %s",
             c->last_code && c->last_code[0] ? c->last_code : "error",
             c->last_error && c->last_error[0] ? c->last_error : "rejected");
    return -1;
  }
  if (!c->last_range.valid || !c->last_range_id ||
      strcmp(c->last_range_id, idbuf) != 0) {
    snprintf(errbuf, errcap, "view-range response missing lines");
    return -1;
  }
  if (!c->last_range.view_id ||
      strcmp(c->last_range.view_id, view_buf) != 0 ||
      c->last_range.start_line != start_line) {
    snprintf(errbuf, errcap, "view-range response target mismatch");
    return -1;
  }
  if (expected_revision > 0 &&
      c->last_range.content_revision != expected_revision) {
    snprintf(errbuf, errcap, "view-range revision mismatch");
    return -1;
  }
  cached = range_cache_find(c, view_buf, start_line, expected_revision);
  if (cached)
    slot = (int)(cached - c->range_cache);
  else {
    slot = -1;
    for (i = 0; i < SERVICE_CLIENT_RANGE_CACHE_CAP; i++) {
      if (!c->range_cache[i].valid) {
        slot = i;
        break;
      }
    }
    if (slot < 0) {
      slot = c->range_cache_next % SERVICE_CLIENT_RANGE_CACHE_CAP;
      c->range_cache_next =
          (c->range_cache_next + 1) % SERVICE_CLIENT_RANGE_CACHE_CAP;
    }
  }
  service_range_free(&c->range_cache[slot]);
  c->range_cache[slot] = c->last_range;
  memset(&c->last_range, 0, sizeof(c->last_range));
  c->range_cache[slot].requested_count = req_count;
  *out = &c->range_cache[slot];
  return 0;
}

/* M7-T22 window-aware entry accessors. */
int service_entry_line_count(const ServiceViewEntry *e) {
  if (!e)
    return 0;
  if (e->has_window)
    return e->window_line_count > 0 ? e->window_line_count : e->line_count;
  if (e->line_count > 0)
    return e->line_count;
  return e->n_lines;
}

int service_entry_content_revision(const ServiceViewEntry *e) {
  if (!e)
    return 0;
  if (e->has_window)
    return e->window_content_revision;
  return e->content_revision;
}

const char *service_entry_line_at(const ServiceViewEntry *e,
                                  int global_line) {
  if (!e || global_line < 0)
    return NULL;
  if (e->has_window) {
    int rel = global_line - e->window_start_line;

    if (rel < 0 || rel >= e->n_lines || !e->lines)
      return NULL;
    return e->lines[rel];
  }
  if (global_line >= e->n_lines || !e->lines)
    return NULL;
  return e->lines[global_line];
}

const ServiceRow *service_entry_row_at(const ServiceViewEntry *e,
                                       int global_row) {
  int lo;
  int hi;
  int i;

  if (!e || global_row < 0)
    return NULL;
  /* Rows are normally emitted in ascending global-row order; binary search
   * avoids an O(n_rows) scan per visible Code line. Fall back to the linear
   * scan if an out-of-order response misses the binary search. */
  lo = 0;
  hi = e->n_rows - 1;
  while (lo <= hi) {
    int mid = lo + (hi - lo) / 2;
    int r = e->rows[mid].row;

    if (r == global_row)
      return &e->rows[mid];
    if (r < global_row)
      lo = mid + 1;
    else
      hi = mid - 1;
  }
  for (i = 0; i < e->n_rows; i++) {
    if (e->rows[i].row == global_row)
      return &e->rows[i];
  }
  return NULL;
}

const ServiceRow *service_entry_row_by_id(const ServiceViewEntry *e,
                                          const char *row_id) {
  int i;

  if (!e || !row_id || !row_id[0])
    return NULL;
  for (i = 0; i < e->n_rows; i++) {
    if (e->rows[i].id && strcmp(e->rows[i].id, row_id) == 0)
      return &e->rows[i];
  }
  return NULL;
}
