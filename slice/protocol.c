#define _POSIX_C_SOURCE 200809L

#include "protocol.h"
#include "scenario.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>

/* ------------------------------------------------------------------------- */
/* Small growable string buffer */

typedef struct {
  char *buf;
  size_t len;
  size_t cap;
} StrBuf;

static void *p_xmalloc(size_t n)
{
  void *p = malloc(n ? n : 1);

  if (p == NULL) {
    fputs("trich-slice: out of memory\n", stderr);
    exit(2);
  }
  return p;
}

static void sb_grow(StrBuf *b, size_t extra)
{
  if (b->len + extra + 1 > b->cap) {
    size_t cap = b->cap ? b->cap : 64;

    while (b->len + extra + 1 > cap)
      cap *= 2;
    b->buf = realloc(b->buf, cap);
    if (b->buf == NULL) {
      fputs("trich-slice: out of memory\n", stderr);
      exit(2);
    }
    b->cap = cap;
  }
}

static void sb_putc(StrBuf *b, char ch)
{
  sb_grow(b, 1);
  b->buf[b->len++] = ch;
  b->buf[b->len] = '\0';
}

static void sb_append(StrBuf *b, const char *s, size_t n)
{
  sb_grow(b, n);
  if (n > 0)
    memcpy(b->buf + b->len, s, n);
  b->len += n;
  b->buf[b->len] = '\0';
}

static void sb_puts(StrBuf *b, const char *s)
{
  sb_append(b, s, strlen(s));
}

/* ------------------------------------------------------------------------- */
/* Minimal JSON parser (objects, arrays, strings, numbers, booleans, null) */

typedef enum {
  JSON_NULL,
  JSON_BOOL,
  JSON_NUMBER,
  JSON_STRING,
  JSON_ARRAY,
  JSON_OBJECT
} JsonKind;

typedef struct JsonVal JsonVal;

typedef struct {
  char *key;
  JsonVal *val;
} JsonPair;

struct JsonVal {
  JsonKind kind;
  char *str; /* JSON_STRING value or JSON_NUMBER raw text */
  int boolean;
  JsonVal **items;
  int count;
  int cap;
  JsonPair *pairs;
  int pair_count;
  int pair_cap;
};

typedef struct {
  const char *s;
  size_t len;
  size_t pos;
  char *err;
  size_t err_size;
} JsonParser;

static JsonVal *json_new(JsonKind kind)
{
  JsonVal *v = p_xmalloc(sizeof(*v));

  memset(v, 0, sizeof(*v));
  v->kind = kind;
  return v;
}

static void json_free(JsonVal *v)
{
  int i;

  if (v == NULL)
    return;
  free(v->str);
  for (i = 0; i < v->count; i++)
    json_free(v->items[i]);
  free(v->items);
  for (i = 0; i < v->pair_count; i++) {
    free(v->pairs[i].key);
    json_free(v->pairs[i].val);
  }
  free(v->pairs);
  free(v);
}

static void json_array_append(JsonVal *arr, JsonVal *item)
{
  if (arr->count == arr->cap) {
    int cap = arr->cap ? arr->cap * 2 : 4;

    arr->items = realloc(arr->items, (size_t)cap * sizeof(*arr->items));
    if (arr->items == NULL) {
      fputs("trich-slice: out of memory\n", stderr);
      exit(2);
    }
    arr->cap = cap;
  }
  arr->items[arr->count++] = item;
}

static void json_object_add(JsonVal *obj, char *key, JsonVal *val)
{
  if (obj->pair_count == obj->pair_cap) {
    int cap = obj->pair_cap ? obj->pair_cap * 2 : 4;

    obj->pairs = realloc(obj->pairs, (size_t)cap * sizeof(*obj->pairs));
    if (obj->pairs == NULL) {
      fputs("trich-slice: out of memory\n", stderr);
      exit(2);
    }
    obj->pair_cap = cap;
  }
  obj->pairs[obj->pair_count].key = key;
  obj->pairs[obj->pair_count].val = val;
  obj->pair_count++;
}

static const JsonVal *json_get(const JsonVal *obj, const char *key)
{
  int i;

  if (obj == NULL || obj->kind != JSON_OBJECT)
    return NULL;
  for (i = 0; i < obj->pair_count; i++)
    if (strcmp(obj->pairs[i].key, key) == 0)
      return obj->pairs[i].val;
  return NULL;
}

static void json_set_err(JsonParser *p, const char *msg)
{
  if (p->err != NULL && p->err_size > 0 && p->err[0] == '\0')
    snprintf(p->err, p->err_size, "%s", msg);
}

static void p_skip_ws(JsonParser *p)
{
  while (p->pos < p->len) {
    char ch = p->s[p->pos];

    if (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r')
      p->pos++;
    else
      break;
  }
}

static void sb_utf8(StrBuf *b, unsigned long cp)
{
  if (cp <= 0x7f)
    sb_putc(b, (char)cp);
  else if (cp <= 0x7ff) {
    sb_putc(b, (char)(0xc0 | (cp >> 6)));
    sb_putc(b, (char)(0x80 | (cp & 0x3f)));
  }
  else if (cp <= 0xffff) {
    sb_putc(b, (char)(0xe0 | (cp >> 12)));
    sb_putc(b, (char)(0x80 | ((cp >> 6) & 0x3f)));
    sb_putc(b, (char)(0x80 | (cp & 0x3f)));
  }
  else {
    sb_putc(b, (char)(0xf0 | (cp >> 18)));
    sb_putc(b, (char)(0x80 | ((cp >> 12) & 0x3f)));
    sb_putc(b, (char)(0x80 | ((cp >> 6) & 0x3f)));
    sb_putc(b, (char)(0x80 | (cp & 0x3f)));
  }
}

static int json_hex(int ch)
{
  if (ch >= '0' && ch <= '9')
    return ch - '0';
  if (ch >= 'a' && ch <= 'f')
    return ch - 'a' + 10;
  if (ch >= 'A' && ch <= 'F')
    return ch - 'A' + 10;
  return -1;
}

static int json_parse_hex4(JsonParser *p, unsigned long *out)
{
  unsigned long cp = 0;
  int i;

  for (i = 0; i < 4; i++) {
    int d;

    if (p->pos >= p->len)
      return 0;
    d = json_hex((unsigned char)p->s[p->pos]);
    if (d < 0)
      return 0;
    cp = (cp << 4) | (unsigned long)d;
    p->pos++;
  }
  *out = cp;
  return 1;
}

static char *json_parse_string_raw(JsonParser *p)
{
  StrBuf b;
  char *out;

  if (p->pos >= p->len || p->s[p->pos] != '"') {
    json_set_err(p, "expected string");
    return NULL;
  }
  p->pos++;
  memset(&b, 0, sizeof(b));
  for (;;) {
    unsigned char ch;

    if (p->pos >= p->len) {
      json_set_err(p, "unterminated string");
      free(b.buf);
      return NULL;
    }
    ch = (unsigned char)p->s[p->pos++];
    if (ch == '"')
      break;
    if (ch == '\\') {
      unsigned char esc;

      if (p->pos >= p->len) {
        json_set_err(p, "unterminated escape");
        free(b.buf);
        return NULL;
      }
      esc = (unsigned char)p->s[p->pos++];
      if (esc == '"')
        sb_putc(&b, '"');
      else if (esc == '\\')
        sb_putc(&b, '\\');
      else if (esc == '/')
        sb_putc(&b, '/');
      else if (esc == 'b')
        sb_putc(&b, '\b');
      else if (esc == 'f')
        sb_putc(&b, '\f');
      else if (esc == 'n')
        sb_putc(&b, '\n');
      else if (esc == 'r')
        sb_putc(&b, '\r');
      else if (esc == 't')
        sb_putc(&b, '\t');
      else if (esc == 'u') {
        unsigned long cp;

        if (!json_parse_hex4(p, &cp)) {
          json_set_err(p, "invalid unicode escape");
          free(b.buf);
          return NULL;
        }
        if (cp >= 0xd800 && cp <= 0xdbff) {
          unsigned long lo;

          if (p->pos + 1 >= p->len || p->s[p->pos] != '\\' ||
              p->s[p->pos + 1] != 'u') {
            json_set_err(p, "lone high surrogate");
            free(b.buf);
            return NULL;
          }
          p->pos += 2;
          if (!json_parse_hex4(p, &lo) || lo < 0xdc00 || lo > 0xdfff) {
            json_set_err(p, "invalid low surrogate");
            free(b.buf);
            return NULL;
          }
          cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00);
        }
        else if (cp >= 0xdc00 && cp <= 0xdfff) {
          json_set_err(p, "lone low surrogate");
          free(b.buf);
          return NULL;
        }
        sb_utf8(&b, cp);
      }
      else {
        json_set_err(p, "unknown string escape");
        free(b.buf);
        return NULL;
      }
      continue;
    }
    if (ch < 0x20) {
      json_set_err(p, "control character in string");
      free(b.buf);
      return NULL;
    }
    sb_putc(&b, (char)ch);
  }
  if (b.buf == NULL) {
    out = p_xmalloc(1);
    out[0] = '\0';
    return out;
  }
  out = b.buf;
  out[b.len] = '\0';
  return out;
}

static JsonVal *json_parse_value(JsonParser *p);

static char *json_parse_number_raw(JsonParser *p)
{
  size_t start = p->pos;
  size_t n;
  char *raw;

  if (p->pos < p->len && p->s[p->pos] == '-')
    p->pos++;
  if (p->pos >= p->len || p->s[p->pos] < '0' || p->s[p->pos] > '9') {
    json_set_err(p, "invalid number");
    return NULL;
  }
  while (p->pos < p->len && p->s[p->pos] >= '0' && p->s[p->pos] <= '9')
    p->pos++;
  if (p->pos < p->len && p->s[p->pos] == '.') {
    p->pos++;
    if (p->pos >= p->len || p->s[p->pos] < '0' || p->s[p->pos] > '9') {
      json_set_err(p, "invalid number");
      return NULL;
    }
    while (p->pos < p->len && p->s[p->pos] >= '0' && p->s[p->pos] <= '9')
      p->pos++;
  }
  if (p->pos < p->len && (p->s[p->pos] == 'e' || p->s[p->pos] == 'E')) {
    p->pos++;
    if (p->pos < p->len &&
        (p->s[p->pos] == '+' || p->s[p->pos] == '-'))
      p->pos++;
    if (p->pos >= p->len || p->s[p->pos] < '0' || p->s[p->pos] > '9') {
      json_set_err(p, "invalid number");
      return NULL;
    }
    while (p->pos < p->len && p->s[p->pos] >= '0' && p->s[p->pos] <= '9')
      p->pos++;
  }
  n = p->pos - start;
  raw = p_xmalloc(n + 1);
  memcpy(raw, p->s + start, n);
  raw[n] = '\0';
  return raw;
}

static JsonVal *json_parse_value(JsonParser *p)
{
  char ch;

  p_skip_ws(p);
  if (p->pos >= p->len) {
    json_set_err(p, "unexpected end of input");
    return NULL;
  }
  ch = p->s[p->pos];
  if (ch == '{') {
    JsonVal *obj = json_new(JSON_OBJECT);

    p->pos++;
    p_skip_ws(p);
    if (p->pos < p->len && p->s[p->pos] == '}') {
      p->pos++;
      return obj;
    }
    for (;;) {
      char *key;
      JsonVal *val;

      p_skip_ws(p);
      key = json_parse_string_raw(p);
      if (key == NULL) {
        json_free(obj);
        return NULL;
      }
      p_skip_ws(p);
      if (p->pos >= p->len || p->s[p->pos] != ':') {
        json_set_err(p, "expected ':' after object key");
        free(key);
        json_free(obj);
        return NULL;
      }
      p->pos++;
      val = json_parse_value(p);
      if (val == NULL) {
        free(key);
        json_free(obj);
        return NULL;
      }
      json_object_add(obj, key, val);
      p_skip_ws(p);
      if (p->pos < p->len && p->s[p->pos] == ',') {
        p->pos++;
        continue;
      }
      if (p->pos < p->len && p->s[p->pos] == '}') {
        p->pos++;
        return obj;
      }
      json_set_err(p, "expected ',' or '}' in object");
      json_free(obj);
      return NULL;
    }
  }
  if (ch == '[') {
    JsonVal *arr = json_new(JSON_ARRAY);

    p->pos++;
    p_skip_ws(p);
    if (p->pos < p->len && p->s[p->pos] == ']') {
      p->pos++;
      return arr;
    }
    for (;;) {
      JsonVal *item = json_parse_value(p);

      if (item == NULL) {
        json_free(arr);
        return NULL;
      }
      json_array_append(arr, item);
      p_skip_ws(p);
      if (p->pos < p->len && p->s[p->pos] == ',') {
        p->pos++;
        continue;
      }
      if (p->pos < p->len && p->s[p->pos] == ']') {
        p->pos++;
        return arr;
      }
      json_set_err(p, "expected ',' or ']' in array");
      json_free(arr);
      return NULL;
    }
  }
  if (ch == '"') {
    char *s = json_parse_string_raw(p);
    JsonVal *v;

    if (s == NULL)
      return NULL;
    v = json_new(JSON_STRING);
    v->str = s;
    return v;
  }
  if (ch == '-' || (ch >= '0' && ch <= '9')) {
    char *raw = json_parse_number_raw(p);
    JsonVal *v;

    if (raw == NULL)
      return NULL;
    v = json_new(JSON_NUMBER);
    v->str = raw;
    return v;
  }
  if (p->pos + 4 <= p->len && memcmp(p->s + p->pos, "true", 4) == 0) {
    JsonVal *v = json_new(JSON_BOOL);

    p->pos += 4;
    v->boolean = 1;
    return v;
  }
  if (p->pos + 5 <= p->len && memcmp(p->s + p->pos, "false", 5) == 0) {
    JsonVal *v = json_new(JSON_BOOL);

    p->pos += 5;
    v->boolean = 0;
    return v;
  }
  if (p->pos + 4 <= p->len && memcmp(p->s + p->pos, "null", 4) == 0) {
    p->pos += 4;
    return json_new(JSON_NULL);
  }
  json_set_err(p, "unexpected character");
  return NULL;
}

static JsonVal *json_parse_text(const char *text, char *err, size_t err_size)
{
  JsonParser p;
  JsonVal *v;

  memset(&p, 0, sizeof(p));
  p.s = text;
  p.len = strlen(text);
  p.err = err;
  p.err_size = err_size;
  if (err != NULL && err_size > 0)
    err[0] = '\0';
  v = json_parse_value(&p);
  if (v == NULL)
    return NULL;
  p_skip_ws(&p);
  if (p.pos != p.len) {
    json_set_err(&p, "trailing data after JSON value");
    json_free(v);
    return NULL;
  }
  return v;
}

/* ------------------------------------------------------------------------- */
/* JSON response writer */

static void sb_json_string(StrBuf *b, const char *s)
{
  const unsigned char *p = (const unsigned char *)(s ? s : "");

  sb_putc(b, '"');
  for (; *p; p++) {
    unsigned char ch = *p;

    if (ch == '"')
      sb_puts(b, "\\\"");
    else if (ch == '\\')
      sb_puts(b, "\\\\");
    else if (ch == '\b')
      sb_puts(b, "\\b");
    else if (ch == '\f')
      sb_puts(b, "\\f");
    else if (ch == '\n')
      sb_puts(b, "\\n");
    else if (ch == '\r')
      sb_puts(b, "\\r");
    else if (ch == '\t')
      sb_puts(b, "\\t");
    else if (ch < 0x20) {
      char tmp[8];

      snprintf(tmp, sizeof(tmp), "\\u%04x", (unsigned)ch);
      sb_puts(b, tmp);
    }
    else
      sb_putc(b, (char)ch);
  }
  sb_putc(b, '"');
}

static void write_line(const StrBuf *b)
{
  if (b->len > 0)
    fwrite(b->buf, 1, b->len, stdout);
  fputc('\n', stdout);
  fflush(stdout);
}

static void send_ok(void)
{
  fputs("{\"ok\":true}\n", stdout);
  fflush(stdout);
}

static void send_error(const char *message)
{
  StrBuf b;

  memset(&b, 0, sizeof(b));
  sb_puts(&b, "{\"ok\":false,\"error\":");
  sb_json_string(&b, message);
  sb_putc(&b, '}');
  write_line(&b);
  free(b.buf);
}

static void send_state(const SliceCore *core)
{
  SxNode *state = slice_build_state(core);
  SxNode *frame = slice_build_frame(core);
  char *state_text = slice_ast_to_text(state, NULL);
  char *frame_text = slice_ast_to_text(frame, NULL);
  StrBuf b;

  sx_free(state);
  sx_free(frame);
  if (state_text == NULL || frame_text == NULL) {
    free(state_text);
    free(frame_text);
    send_error("cannot build canonical state");
    return;
  }
  memset(&b, 0, sizeof(b));
  sb_puts(&b, "{\"ok\":true,\"state\":");
  sb_json_string(&b, state_text);
  sb_puts(&b, ",\"frame\":");
  sb_json_string(&b, frame_text);
  sb_putc(&b, '}');
  write_line(&b);
  free(b.buf);
  free(state_text);
  free(frame_text);
}

/* ------------------------------------------------------------------------- */
/* Protocol request handling */

/* Convert a JSON array event into the scenario S-expression event node so the
 * existing slice_event_from_node() parser/validator remains the single event
 * grammar. First item is the event name atom; remaining items are strings or
 * numbers (numbers stay bare atoms for resize/command integer args). */
static SxNode *event_node_from_json(const JsonVal *event, char *err,
                                    size_t err_size)
{
  SxNode *node;
  int i;

  if (event == NULL || event->kind != JSON_ARRAY) {
    snprintf(err, err_size, "event must be a JSON array");
    return NULL;
  }
  if (event->count == 0) {
    snprintf(err, err_size, "event array is empty");
    return NULL;
  }
  if (event->items[0]->kind != JSON_STRING) {
    snprintf(err, err_size, "event array must start with a string name");
    return NULL;
  }
  node = sx_list();
  sx_add_atom(node, event->items[0]->str);
  for (i = 1; i < event->count; i++) {
    const JsonVal *item = event->items[i];

    if (item->kind == JSON_STRING) {
      /* The inject kind is an atom in scenario syntax: (inject shell ...). */
      if (i == 1 && strcmp(event->items[0]->str, "inject") == 0)
        sx_add_atom(node, item->str);
      else
        sx_add_string(node, item->str);
    }
    else if (item->kind == JSON_NUMBER)
      sx_add_atom(node, item->str);
    else {
      snprintf(err, err_size, "event arguments must be strings or numbers");
      sx_free(node);
      return NULL;
    }
  }
  return node;
}

static void apply_event_node(SliceCore *core, const SxNode *node)
{
  SliceEvent ev;
  SliceResult res;
  char err[256];

  err[0] = '\0';
  if (!slice_event_from_node(node, &ev, err, sizeof(err))) {
    send_error(err[0] ? err : "invalid event");
    return;
  }
  slice_result_init(&res);
  if (!slice_apply(core, &ev, &res))
    send_error(res.error[0] ? res.error : "event failed");
  else
    send_ok();
  slice_result_free(&res);
}

static void handle_request(SliceCore *core, const JsonVal *req)
{
  const JsonVal *op = json_get(req, "op");

  if (op == NULL) {
    send_error("missing op");
    return;
  }
  if (op->kind != JSON_STRING) {
    send_error("op must be a string");
    return;
  }
  if (strcmp(op->str, "open") == 0) {
    const JsonVal *path = json_get(req, "path");
    SxNode *node;

    if (path == NULL || path->kind != JSON_STRING) {
      send_error("open needs a string path");
      return;
    }
    node = sx_list();
    sx_add_atom(node, "open");
    sx_add_string(node, path->str);
    apply_event_node(core, node);
    sx_free(node);
    return;
  }
  if (strcmp(op->str, "apply") == 0) {
    const JsonVal *event = json_get(req, "event");
    SxNode *node;
    char err[256];

    if (event == NULL) {
      send_error("apply needs event");
      return;
    }
    err[0] = '\0';
    node = event_node_from_json(event, err, sizeof(err));
    if (node == NULL) {
      send_error(err[0] ? err : "invalid event");
      return;
    }
    apply_event_node(core, node);
    sx_free(node);
    return;
  }
  if (strcmp(op->str, "save") == 0) {
    const JsonVal *path = json_get(req, "path");
    SxNode *node;

    if (path != NULL && path->kind != JSON_STRING) {
      send_error("save path must be a string");
      return;
    }
    node = sx_list();
    sx_add_atom(node, "save");
    if (path != NULL)
      sx_add_string(node, path->str);
    apply_event_node(core, node);
    sx_free(node);
    return;
  }
  if (strcmp(op->str, "state") == 0) {
    send_state(core);
    return;
  }
  {
    char msg[160];

    snprintf(msg, sizeof(msg), "unknown op: %s", op->str);
    send_error(msg);
  }
}

static void handle_line(SliceCore *core, const char *line)
{
  JsonVal *req;
  char err[256];

  req = json_parse_text(line, err, sizeof(err));
  if (req == NULL) {
    send_error(err[0] ? err : "invalid json");
    return;
  }
  if (req->kind != JSON_OBJECT) {
    json_free(req);
    send_error("request must be a JSON object");
    return;
  }
  handle_request(core, req);
  json_free(req);
}

int slice_protocol_run(const char *work_arg)
{
  char *work = NULL;
  int temp_work = 0;
  SliceCore *core;
  char *line = NULL;
  size_t cap = 0;
  ssize_t nread;

  if (!slice_work_init(work_arg, &work, &temp_work)) {
    fprintf(stderr, "trich-slice: cannot create temp workspace: %s\n",
            strerror(errno));
    return 2;
  }
  core = slice_new(work);
  while ((nread = getline(&line, &cap, stdin)) >= 0) {
    while (nread > 0 &&
           (line[nread - 1] == '\n' || line[nread - 1] == '\r'))
      line[--nread] = '\0';
    handle_line(core, line);
  }
  free(line);
  slice_free(core);
  slice_work_cleanup(work, temp_work);
  free(work);
  return 0;
}
