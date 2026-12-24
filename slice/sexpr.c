#define _POSIX_C_SOURCE 200809L

#include "sexpr.h"

#include <errno.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

static void *xmalloc(size_t n)
{
  void *p = malloc(n ? n : 1);

  if (p == NULL) {
    fputs("trich-slice: out of memory\n", stderr);
    exit(2);
  }
  return p;
}

static void *xrealloc(void *p, size_t n)
{
  void *q = realloc(p, n ? n : 1);

  if (q == NULL) {
    fputs("trich-slice: out of memory\n", stderr);
    exit(2);
  }
  return q;
}

static char *xstrdup(const char *s)
{
  size_t n = strlen(s ? s : "");
  char *p = xmalloc(n + 1);

  if (n)
    memcpy(p, s, n);
  p[n] = '\0';
  return p;
}

static SxNode *node_new(SxKind kind)
{
  SxNode *n = xmalloc(sizeof(*n));

  memset(n, 0, sizeof(*n));
  n->kind = kind;
  return n;
}

SxNode *sx_atom(const char *value)
{
  SxNode *n = node_new(SX_ATOM);

  n->value = xstrdup(value);
  return n;
}

SxNode *sx_string(const char *value)
{
  SxNode *n = node_new(SX_STRING);

  n->value = xstrdup(value);
  return n;
}

SxNode *sx_list(void)
{
  return node_new(SX_LIST);
}

SxNode *sx_int(long value)
{
  char buf[64];

  snprintf(buf, sizeof(buf), "%ld", value);
  return sx_atom(buf);
}

void sx_append(SxNode *list, SxNode *child)
{
  if (list == NULL || list->kind != SX_LIST)
    return;
  if (list->count == list->cap) {
    int cap = list->cap ? list->cap * 2 : 4;

    list->items = xrealloc(list->items, (size_t)cap * sizeof(*list->items));
    list->cap = cap;
  }
  list->items[list->count++] = child;
}

void sx_add_atom(SxNode *list, const char *value)
{
  sx_append(list, sx_atom(value));
}

void sx_add_string(SxNode *list, const char *value)
{
  sx_append(list, sx_string(value));
}

void sx_add_int(SxNode *list, long value)
{
  sx_append(list, sx_int(value));
}

void sx_free(SxNode *node)
{
  int i;

  if (node == NULL)
    return;
  free(node->value);
  for (i = 0; i < node->count; i++)
    sx_free(node->items[i]);
  free(node->items);
  free(node);
}

SxNode *sx_clone(const SxNode *node)
{
  SxNode *copy;
  int i;

  if (node == NULL)
    return NULL;
  if (node->kind == SX_LIST) {
    copy = sx_list();
    for (i = 0; i < node->count; i++)
      sx_append(copy, sx_clone(node->items[i]));
  }
  else {
    copy = node_new(node->kind);
    copy->value = xstrdup(node->value ? node->value : "");
  }
  copy->line = node->line;
  copy->col = node->col;
  return copy;
}

int sx_is_list(const SxNode *node)
{
  return node != NULL && node->kind == SX_LIST;
}

int sx_is_atom(const SxNode *node, const char *value)
{
  return node != NULL && node->kind == SX_ATOM && node->value != NULL &&
         strcmp(node->value, value) == 0;
}

int sx_is_string(const SxNode *node)
{
  return node != NULL && node->kind == SX_STRING;
}

const char *sx_head(const SxNode *node)
{
  if (node == NULL || node->kind != SX_LIST || node->count == 0 ||
      node->items[0]->kind != SX_ATOM)
    return NULL;
  return node->items[0]->value;
}

const char *sx_string_value(const SxNode *node)
{
  if (node == NULL || node->kind != SX_STRING)
    return NULL;
  return node->value;
}

/* ------------------------------------------------------------------------- */
/* Parser */

typedef struct {
  const char *src;
  size_t len;
  size_t pos;
  int line;
  int col;
  char *err;
  size_t err_size;
  int err_line;
  int err_col;
} Parser;

static void parse_error(Parser *p, int line, int col, const char *fmt, ...)
{
  va_list ap;

  if (p->err != NULL && p->err_size > 0 && p->err[0] == '\0') {
    va_start(ap, fmt);
    vsnprintf(p->err, p->err_size, fmt, ap);
    va_end(ap);
    p->err_line = line;
    p->err_col = col;
  }
}

static int p_peek(Parser *p)
{
  if (p->pos >= p->len)
    return -1;
  return (unsigned char)p->src[p->pos];
}

static int p_advance(Parser *p)
{
  int ch;

  if (p->pos >= p->len)
    return -1;
  ch = (unsigned char)p->src[p->pos++];
  if (ch == '\n') {
    p->line++;
    p->col = 1;
  }
  else
    p->col++;
  return ch;
}

static void p_skip_trivia(Parser *p)
{
  for (;;) {
    int ch = p_peek(p);

    if (ch < 0)
      return;
    if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n') {
      p_advance(p);
      continue;
    }
    if (ch == ';') {
      while (p_peek(p) >= 0 && p_peek(p) != '\n')
        p_advance(p);
      continue;
    }
    return;
  }
}

static void str_append_char(char **buf, size_t *len, size_t *cap, char ch)
{
  if (*len + 1 >= *cap) {
    *cap = *cap ? *cap * 2 : 32;
    *buf = xrealloc(*buf, *cap);
  }
  (*buf)[(*len)++] = ch;
  (*buf)[*len] = '\0';
}

static void str_append_utf8(char **buf, size_t *len, size_t *cap,
                            unsigned long cp)
{
  if (cp <= 0x7f)
    str_append_char(buf, len, cap, (char)cp);
  else if (cp <= 0x7ff) {
    str_append_char(buf, len, cap, (char)(0xc0 | (cp >> 6)));
    str_append_char(buf, len, cap, (char)(0x80 | (cp & 0x3f)));
  }
  else if (cp <= 0xffff) {
    str_append_char(buf, len, cap, (char)(0xe0 | (cp >> 12)));
    str_append_char(buf, len, cap, (char)(0x80 | ((cp >> 6) & 0x3f)));
    str_append_char(buf, len, cap, (char)(0x80 | (cp & 0x3f)));
  }
  else {
    str_append_char(buf, len, cap, (char)(0xf0 | (cp >> 18)));
    str_append_char(buf, len, cap, (char)(0x80 | ((cp >> 12) & 0x3f)));
    str_append_char(buf, len, cap, (char)(0x80 | ((cp >> 6) & 0x3f)));
    str_append_char(buf, len, cap, (char)(0x80 | (cp & 0x3f)));
  }
}

static int hex_digit(int ch)
{
  if (ch >= '0' && ch <= '9')
    return ch - '0';
  if (ch >= 'a' && ch <= 'f')
    return ch - 'a' + 10;
  if (ch >= 'A' && ch <= 'F')
    return ch - 'A' + 10;
  return -1;
}

static SxNode *parse_value(Parser *p);

static SxNode *parse_string(Parser *p)
{
  int start_line = p->line;
  int start_col = p->col;
  char *buf = NULL;
  size_t len = 0;
  size_t cap = 0;
  SxNode *node;

  p_advance(p); /* opening quote */
  for (;;) {
    int ch = p_peek(p);

    if (ch < 0) {
      parse_error(p, start_line, start_col, "unterminated string literal");
      free(buf);
      return NULL;
    }
    if (ch == '\n' || ch == '\r') {
      parse_error(p, p->line, p->col, "raw newline in string; use \\n escape");
      free(buf);
      return NULL;
    }
    if (ch == '"') {
      p_advance(p);
      break;
    }
    if (ch != '\\') {
      p_advance(p);
      str_append_char(&buf, &len, &cap, (char)ch);
      continue;
    }
    {
      int esc_line = p->line;
      int esc_col = p->col;
      int esc;

      p_advance(p);
      esc = p_peek(p);
      if (esc < 0) {
        parse_error(p, esc_line, esc_col, "unterminated escape in string");
        free(buf);
        return NULL;
      }
      p_advance(p);
      if (esc == 'n')
        str_append_char(&buf, &len, &cap, '\n');
      else if (esc == 'r')
        str_append_char(&buf, &len, &cap, '\r');
      else if (esc == 't')
        str_append_char(&buf, &len, &cap, '\t');
      else if (esc == '\\')
        str_append_char(&buf, &len, &cap, '\\');
      else if (esc == '"')
        str_append_char(&buf, &len, &cap, '"');
      else if (esc == 'u') {
        unsigned long cp = 0;
        int n;

        for (n = 0; n < 4; n++) {
          int h = p_peek(p);
          int d = hex_digit(h);

          if (h < 0 || d < 0) {
            parse_error(p, esc_line, esc_col, "invalid \\uXXXX escape");
            free(buf);
            return NULL;
          }
          p_advance(p);
          cp = (cp << 4) | (unsigned long)d;
        }
        /* Handle a UTF-16 surrogate pair when present. */
        if (cp >= 0xd800 && cp <= 0xdbff && p_peek(p) == '\\' &&
            p->pos + 1 < p->len && p->src[p->pos + 1] == 'u') {
          size_t save_pos = p->pos;
          int save_line = p->line;
          int save_col = p->col;
          unsigned long lo = 0;
          int ok = 1;

          p_advance(p);
          p_advance(p);
          for (n = 0; n < 4; n++) {
            int h = p_peek(p);
            int d = hex_digit(h);

            if (h < 0 || d < 0) {
              ok = 0;
              break;
            }
            p_advance(p);
            lo = (lo << 4) | (unsigned long)d;
          }
          if (ok && lo >= 0xdc00 && lo <= 0xdfff)
            cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00);
          else {
            p->pos = save_pos;
            p->line = save_line;
            p->col = save_col;
          }
        }
        str_append_utf8(&buf, &len, &cap, cp);
      }
      else {
        parse_error(p, esc_line, esc_col, "unknown string escape \\%c", esc);
        free(buf);
        return NULL;
      }
    }
  }
  if (buf == NULL)
    buf = xstrdup("");
  node = node_new(SX_STRING);
  node->value = buf;
  node->line = start_line;
  node->col = start_col;
  return node;
}

static SxNode *parse_atom(Parser *p)
{
  int start_line = p->line;
  int start_col = p->col;
  char *buf = NULL;
  size_t len = 0;
  size_t cap = 0;
  SxNode *node;

  while (p_peek(p) >= 0) {
    int ch = p_peek(p);

    if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '(' ||
        ch == ')' || ch == '"' || ch == ';')
      break;
    p_advance(p);
    str_append_char(&buf, &len, &cap, (char)ch);
  }
  if (buf == NULL || len == 0) {
    parse_error(p, start_line, start_col, "unexpected character");
    free(buf);
    return NULL;
  }
  node = node_new(SX_ATOM);
  node->value = buf;
  node->line = start_line;
  node->col = start_col;
  return node;
}

static SxNode *parse_value(Parser *p)
{
  int start_line;
  int start_col;
  int ch;

  p_skip_trivia(p);
  ch = p_peek(p);
  if (ch < 0)
    return NULL;
  start_line = p->line;
  start_col = p->col;
  if (ch == '(') {
    SxNode *list = sx_list();

    list->line = start_line;
    list->col = start_col;
    p_advance(p);
    for (;;) {
      SxNode *child;

      p_skip_trivia(p);
      ch = p_peek(p);
      if (ch < 0) {
        parse_error(p, start_line, start_col,
                    "unexpected end of file inside list");
        sx_free(list);
        return NULL;
      }
      if (ch == ')') {
        p_advance(p);
        return list;
      }
      child = parse_value(p);
      if (child == NULL) {
        sx_free(list);
        return NULL;
      }
      sx_append(list, child);
    }
  }
  if (ch == ')') {
    parse_error(p, start_line, start_col, "unexpected )");
    return NULL;
  }
  if (ch == '"')
    return parse_string(p);
  return parse_atom(p);
}

int sx_parse_file(const char *path, SxNode ***out_forms, int *out_count,
                  char *err, size_t err_size, int *err_line, int *err_col)
{
  FILE *f;
  char *text = NULL;
  size_t len = 0;
  size_t cap = 0;
  char chunk[4096];
  size_t nread;
  Parser p;
  SxNode **forms = NULL;
  int count = 0;
  int fcap = 0;

  if (err != NULL && err_size > 0)
    err[0] = '\0';
  f = fopen(path, "rb");
  if (f == NULL) {
    if (err != NULL && err_size > 0)
      snprintf(err, err_size, "cannot read %s: %s", path, strerror(errno));
    if (err_line != NULL)
      *err_line = 1;
    if (err_col != NULL)
      *err_col = 1;
    return 0;
  }
  while ((nread = fread(chunk, 1, sizeof(chunk), f)) > 0) {
    if (len + nread + 1 > cap) {
      while (len + nread + 1 > cap)
        cap = cap ? cap * 2 : 8192;
      text = xrealloc(text, cap);
    }
    memcpy(text + len, chunk, nread);
    len += nread;
  }
  fclose(f);
  if (text == NULL)
    text = xstrdup("");
  text[len] = '\0';

  memset(&p, 0, sizeof(p));
  p.src = text;
  p.len = len;
  p.line = 1;
  p.col = 1;
  p.err = err;
  p.err_size = err_size;
  p.err_line = 1;
  p.err_col = 1;

  for (;;) {
    SxNode *form;

    p_skip_trivia(&p);
    if (p_peek(&p) < 0)
      break;
    form = parse_value(&p);
    if (form == NULL)
      break;
    if (count == fcap) {
      fcap = fcap ? fcap * 2 : 4;
      forms = xrealloc(forms, (size_t)fcap * sizeof(*forms));
    }
    forms[count++] = form;
  }
  free(text);

  if (p.err != NULL && p.err_size > 0 && p.err[0] != '\0') {
    int i;

    for (i = 0; i < count; i++)
      sx_free(forms[i]);
    free(forms);
    if (err_line != NULL)
      *err_line = p.err_line;
    if (err_col != NULL)
      *err_col = p.err_col;
    return 0;
  }
  if (err_line != NULL)
    *err_line = p.err_line;
  if (err_col != NULL)
    *err_col = p.err_col;
  *out_forms = forms;
  *out_count = count;
  return 1;
}

/* ------------------------------------------------------------------------- */
/* Canonical printer */

typedef struct {
  char *buf;
  size_t len;
  size_t cap;
} Buffer;

static void buf_grow(Buffer *b, size_t extra)
{
  if (b->len + extra + 1 > b->cap) {
    size_t cap = b->cap ? b->cap : 64;

    while (b->len + extra + 1 > cap)
      cap *= 2;
    b->buf = xrealloc(b->buf, cap);
    b->cap = cap;
  }
}

static void buf_char(Buffer *b, char ch)
{
  buf_grow(b, 1);
  b->buf[b->len++] = ch;
  b->buf[b->len] = '\0';
}

static void buf_data(Buffer *b, const char *s, size_t n)
{
  buf_grow(b, n);
  memcpy(b->buf + b->len, s, n);
  b->len += n;
  b->buf[b->len] = '\0';
}

static void buf_str(Buffer *b, const char *s)
{
  buf_data(b, s, strlen(s));
}

static int atom_is_bare(const char *s)
{
  const char *p;

  if (s == NULL || s[0] == '\0')
    return 0;
  for (p = s; *p; p++) {
    unsigned char ch = (unsigned char)*p;

    if (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '(' ||
        ch == ')' || ch == '"' || ch == ';')
      return 0;
  }
  return 1;
}

static void buf_escaped_string(Buffer *b, const char *s)
{
  const unsigned char *p = (const unsigned char *)(s ? s : "");

  buf_char(b, '"');
  for (; *p; p++) {
    unsigned char ch = *p;

    if (ch == '\\')
      buf_str(b, "\\\\");
    else if (ch == '"')
      buf_str(b, "\\\"");
    else if (ch == '\n')
      buf_str(b, "\\n");
    else if (ch == '\r')
      buf_str(b, "\\r");
    else if (ch == '\t')
      buf_str(b, "\\t");
    else if (ch < 0x20) {
      char tmp[8];

      snprintf(tmp, sizeof(tmp), "\\u%04x", (unsigned)ch);
      buf_str(b, tmp);
    }
    else
      buf_char(b, (char)ch);
  }
  buf_char(b, '"');
}

static void flat_into(Buffer *b, const SxNode *node)
{
  int i;

  if (node == NULL)
    return;
  if (node->kind == SX_STRING) {
    buf_escaped_string(b, node->value);
    return;
  }
  if (node->kind == SX_ATOM) {
    if (atom_is_bare(node->value))
      buf_str(b, node->value);
    else
      buf_escaped_string(b, node->value);
    return;
  }
  buf_char(b, '(');
  for (i = 0; i < node->count; i++) {
    if (i > 0)
      buf_char(b, ' ');
    flat_into(b, node->items[i]);
  }
  buf_char(b, ')');
}

static int has_list_child(const SxNode *node)
{
  int i;

  if (node == NULL || node->kind != SX_LIST)
    return 0;
  for (i = 0; i < node->count; i++)
    if (node->items[i]->kind == SX_LIST)
      return 1;
  return 0;
}

static void print_pad(FILE *out, int indent)
{
  int i;

  for (i = 0; i < indent; i++)
    fputc(' ', out);
}

static void print_lines(FILE *out, const SxNode *node, int indent,
                        int force_expand)
{
  Buffer flat;
  int i;
  int index;
  Buffer prefix;

  memset(&flat, 0, sizeof(flat));
  memset(&prefix, 0, sizeof(prefix));
  if (node->kind != SX_LIST) {
    flat_into(&flat, node);
    print_pad(out, indent);
    if (flat.buf != NULL)
      fwrite(flat.buf, 1, flat.len, out);
    fputc('\n', out);
    free(flat.buf);
    return;
  }
  flat_into(&flat, node);
  if (!force_expand &&
      (!has_list_child(node) || flat.len + (size_t)indent <= 72)) {
    print_pad(out, indent);
    if (flat.buf != NULL)
      fwrite(flat.buf, 1, flat.len, out);
    fputc('\n', out);
    free(flat.buf);
    return;
  }
  free(flat.buf);
  if (node->count == 0) {
    print_pad(out, indent);
    fputs("()\n", out);
    return;
  }
  index = 0;
  while (index < node->count && node->items[index]->kind != SX_LIST) {
    if (prefix.len > 0)
      buf_char(&prefix, ' ');
    flat_into(&prefix, node->items[index]);
    index++;
  }
  if (prefix.len == 0) {
    flat_into(&prefix, node->items[0]);
    index = 1;
  }
  print_pad(out, indent);
  fputc('(', out);
  if (prefix.buf != NULL)
    fwrite(prefix.buf, 1, prefix.len, out);
  fputc('\n', out);
  free(prefix.buf);
  for (i = index; i < node->count; i++)
    print_lines(out, node->items[i], indent + 2, 0);
  print_pad(out, indent);
  fputs(")\n", out);
}

void sx_print_canonical(FILE *out, const SxNode *root)
{
  print_lines(out, root, 0, 1);
}
