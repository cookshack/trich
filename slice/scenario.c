#define _POSIX_C_SOURCE 200809L

#include "scenario.h"

#include <errno.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <unistd.h>
#include <dirent.h>

/* ------------------------------------------------------------------------- */
/* Basic utilities */

static void *xmalloc(size_t n)
{
  void *p = malloc(n ? n : 1);

  if (p == NULL) {
    fputs("trich-slice: out of memory\n", stderr);
    exit(2);
  }
  return p;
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

static char *xasprintf(const char *fmt, ...)
{
  va_list ap;
  va_list ap2;
  int n;
  char *out;

  va_start(ap, fmt);
  va_copy(ap2, ap);
  n = vsnprintf(NULL, 0, fmt, ap);
  va_end(ap);
  if (n < 0) {
    va_end(ap2);
    return xstrdup("");
  }
  out = xmalloc((size_t)n + 1);
  vsnprintf(out, (size_t)n + 1, fmt, ap2);
  va_end(ap2);
  return out;
}

static void report_error(const char *file, int line, int col,
                         const char *code, const char *message)
{
  fprintf(stderr, "%s:%d:%d: error[%s]: %s\n", file, line, col, code,
          message);
}

static void mkdir_p(const char *path)
{
  char *copy = xstrdup(path);
  char *p;

  for (p = copy + 1; *p; p++) {
    if (*p == '/') {
      *p = '\0';
      mkdir(copy, 0777);
      *p = '/';
    }
  }
  mkdir(copy, 0777);
  free(copy);
}

static void mkdir_parent_of(const char *file)
{
  const char *slash = strrchr(file, '/');
  char *dir;

  if (slash == NULL || slash == file)
    return;
  dir = xmalloc((size_t)(slash - file) + 1);
  memcpy(dir, file, (size_t)(slash - file));
  dir[slash - file] = '\0';
  mkdir_p(dir);
  free(dir);
}

int slice_safe_rel_path(const char *p)
{
  const char *s;

  if (p == NULL || p[0] == '\0' || p[0] == '/')
    return 0;
  s = p;
  while (*s) {
    const char *seg = s;

    while (*s && *s != '/')
      s++;
    if ((size_t)(s - seg) == 2 && seg[0] == '.' && seg[1] == '.')
      return 0;
    if (*s == '/')
      s++;
  }
  return 1;
}

static char *join_rel(const char *root, const char *rel)
{
  return xasprintf("%s/%s", root, rel);
}

static int write_abs(const char *path, const char *text, size_t len)
{
  FILE *f;

  mkdir_parent_of(path);
  f = fopen(path, "wb");
  if (f == NULL)
    return 0;
  if (len > 0 && fwrite(text, 1, len, f) != len) {
    fclose(f);
    return 0;
  }
  return fclose(f) == 0;
}

static int read_abs(const char *path, char **out, size_t *out_len)
{
  FILE *f = fopen(path, "rb");
  char *buf = NULL;
  size_t len = 0;
  size_t cap = 0;
  char chunk[4096];
  size_t n;

  if (f == NULL)
    return 0;
  while ((n = fread(chunk, 1, sizeof(chunk), f)) > 0) {
    if (len + n + 1 > cap) {
      while (len + n + 1 > cap)
        cap = cap ? cap * 2 : 256;
      buf = realloc(buf, cap);
      if (buf == NULL) {
        fclose(f);
        return 0;
      }
    }
    memcpy(buf + len, chunk, n);
    len += n;
  }
  if (ferror(f)) {
    fclose(f);
    free(buf);
    return 0;
  }
  fclose(f);
  if (buf == NULL)
    buf = xstrdup("");
  else
    buf[len] = '\0';
  *out = buf;
  *out_len = len;
  return 1;
}

static void remove_tree(const char *path)
{
  struct stat st;

  if (lstat(path, &st) != 0)
    return;
  if (S_ISDIR(st.st_mode)) {
    DIR *d = opendir(path);
    struct dirent *ent;

    if (d != NULL) {
      while ((ent = readdir(d)) != NULL) {
        char *child;

        if (strcmp(ent->d_name, ".") == 0 || strcmp(ent->d_name, "..") == 0)
          continue;
        child = xasprintf("%s/%s", path, ent->d_name);
        remove_tree(child);
        free(child);
      }
      closedir(d);
    }
    rmdir(path);
  }
  else
    unlink(path);
}

int slice_work_init(const char *work_arg, char **out_work, int *out_temp)
{
  if (work_arg != NULL) {
    char *work = xstrdup(work_arg);

    mkdir_p(work);
    *out_work = work;
    if (out_temp != NULL)
      *out_temp = 0;
    return 1;
  }
  {
    char tmpl[] = "/tmp/opencode/trich-slice-XXXXXX";
    char tmpl2[] = "/tmp/trich-slice-XXXXXX";
    char *work;

    mkdir_p("/tmp/opencode");
    if (mkdtemp(tmpl) != NULL)
      work = xstrdup(tmpl);
    else if (mkdtemp(tmpl2) != NULL)
      work = xstrdup(tmpl2);
    else
      return 0;
    *out_work = work;
    if (out_temp != NULL)
      *out_temp = 1;
    return 1;
  }
}

void slice_work_cleanup(char *work, int temp)
{
  if (temp && work != NULL)
    remove_tree(work);
}

/* ------------------------------------------------------------------------- */
/* Canonical state builder */

static int compare_buffer_indices(const SliceCore *core, int a, int b)
{
  return strcmp(slice_buffer_name(core, a), slice_buffer_name(core, b));
}

SxNode *slice_build_state(const SliceCore *core)
{
  SxNode *root = sx_list();
  SxNode *rec;
  int order[SLICE_MAX_ARGS * 8];
  int nb = slice_buffer_count(core);
  int i;
  int j;
  int cur = slice_current_index(core);
  int cols = slice_cols(core);
  int rows = slice_rows(core);
  int pane_h = rows > 1 ? rows - 1 : 1;

  if (nb > 32)
    nb = 32;
  for (i = 0; i < nb; i++)
    order[i] = i;
  for (i = 1; i < nb; i++) {
    int key = order[i];

    j = i - 1;
    while (j >= 0 && compare_buffer_indices(core, order[j], key) > 0) {
      order[j + 1] = order[j];
      j--;
    }
    order[j + 1] = key;
  }

  sx_add_atom(root, "state");
  rec = sx_list();
  sx_add_atom(rec, "version");
  sx_add_int(rec, 0);
  sx_append(root, rec);

  for (i = 0; i < nb; i++) {
    int idx = order[i];
    SxNode *f;

    rec = sx_list();
    sx_add_atom(rec, "buffer");
    sx_add_string(rec, slice_buffer_name(core, idx));
    f = sx_list();
    sx_add_atom(f, "id");
    sx_add_int(f, slice_buffer_id(core, idx));
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "mode");
    sx_add_string(f, slice_buffer_mode(core, idx));
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "modified");
    sx_add_int(f, slice_buffer_modified(core, idx) ? 1 : 0);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "text");
    sx_add_string(f, slice_buffer_text(core, idx));
    sx_append(rec, f);
    sx_append(root, rec);
  }

  rec = sx_list();
  sx_add_atom(rec, "tab");
  {
    SxNode *f = sx_list();

    sx_add_atom(f, "id");
    sx_add_int(f, 1);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "active");
    sx_add_int(f, 1);
    sx_append(rec, f);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "pane");
  {
    SxNode *f = sx_list();

    sx_add_atom(f, "id");
    sx_add_int(f, 1);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "tab");
    sx_add_int(f, 1);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "buffer");
    if (cur >= 0 && cur < nb)
      sx_add_string(f, slice_current_name(core));
    else
      sx_add_atom(f, "none");
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "active");
    sx_add_int(f, 1);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "point");
    sx_add_int(f, (long)slice_point(core));
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "mark");
    if (slice_has_mark(core))
      sx_add_int(f, (long)slice_mark(core));
    else
      sx_add_atom(f, "nil");
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "scroll");
    sx_add_int(f, 0);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "rect");
    sx_add_int(f, 0);
    sx_add_int(f, 0);
    sx_add_int(f, cols);
    sx_add_int(f, pane_h);
    sx_append(rec, f);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "prompt");
  {
    SxNode *f = sx_list();

    sx_add_atom(f, "id");
    sx_add_int(f, 1);
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "kind");
    sx_add_string(f, slice_prompt_active(core) ? slice_prompt_kind(core)
                                               : "minibuffer");
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "text");
    sx_add_string(f, slice_prompt_active(core) ? slice_prompt_text(core) : "");
    sx_append(rec, f);
    f = sx_list();
    sx_add_atom(f, "active");
    sx_add_int(f, slice_prompt_active(core) ? 1 : 0);
    sx_append(rec, f);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "option");
  sx_add_string(rec, "mode-line");
  sx_add_string(rec, "1");
  sx_append(root, rec);
  rec = sx_list();
  sx_add_atom(rec, "option");
  sx_add_string(rec, "tab-width");
  sx_add_string(rec, "4");
  sx_append(root, rec);

  return root;
}

/* ------------------------------------------------------------------------- */
/* Canonical frame builder */

static size_t utf8_cp_next(const char *s, size_t len, size_t pos)
{
  if (pos >= len)
    return len;
  pos++;
  while (pos < len && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos++;
  return pos;
}

static void row_build(const char *src, size_t src_len, char attr, int cols,
                      char **out_text, char **out_attrs)
{
  char *text = xmalloc((size_t)cols * 4 + 1);
  char *attrs = xmalloc((size_t)cols + 1);
  size_t tlen = 0;
  int count = 0;
  size_t pos = 0;

  while (pos < src_len && count < cols) {
    size_t next = utf8_cp_next(src, src_len, pos);
    size_t n = next - pos;

    memcpy(text + tlen, src + pos, n);
    tlen += n;
    attrs[count] = attr;
    count++;
    pos = next;
  }
  while (count < cols) {
    text[tlen++] = ' ';
    attrs[count++] = attr;
  }
  text[tlen] = '\0';
  attrs[cols] = '\0';
  *out_text = text;
  *out_attrs = attrs;
}

static void line_slice(const char *text, size_t len, int line_index,
                       const char **out, size_t *out_len)
{
  size_t pos = 0;
  int line = 0;
  size_t start;
  size_t end;

  while (pos < len && line < line_index) {
    if (text[pos] == '\n')
      line++;
    pos++;
  }
  if (line < line_index) {
    *out = text + len;
    *out_len = 0;
    return;
  }
  start = pos;
  end = pos;
  while (end < len && text[end] != '\n')
    end++;
  *out = text + start;
  *out_len = end - start;
}

static void cursor_position(const SliceCore *core, int cols, int buffer_h,
                            int *out_x, int *out_y)
{
  const char *text = slice_current_text(core);
  size_t len = strlen(text);
  size_t point = slice_point(core);
  int line = 0;
  size_t line_start = 0;
  size_t p;
  int col = 0;
  int x;
  int y;

  if (slice_current_index(core) < 0) {
    *out_x = 0;
    *out_y = 0;
    return;
  }
  if (point > len)
    point = len;
  for (p = 0; p < point; p++) {
    if (text[p] == '\n') {
      line++;
      line_start = p + 1;
    }
  }
  p = line_start;
  while (p < point && p < len) {
    p = utf8_cp_next(text, len, p);
    col++;
  }
  y = line;
  if (y >= buffer_h)
    y = buffer_h - 1;
  if (y < 0)
    y = 0;
  x = col;
  if (x >= cols)
    x = cols - 1;
  if (x < 0)
    x = 0;
  *out_x = x;
  *out_y = y;
}

SxNode *slice_build_frame(const SliceCore *core)
{
  SxNode *root = sx_list();
  SxNode *rec;
  int cols = slice_cols(core);
  int rows = slice_rows(core);
  int buffer_h = rows > 1 ? rows - 1 : 1;
  int status_y = rows > 1 ? rows - 1 : 0;
  int cx = 0;
  int cy = 0;
  int i;
  const char *cur_name = slice_current_name(core);
  int have_buf = slice_current_index(core) >= 0;
  int hit_w = cols < 5 ? cols : 5;
  int status_w = cols < 7 ? cols : 7;

  if (hit_w < 1)
    hit_w = 1;
  if (status_w < 1)
    status_w = 1;
  cursor_position(core, cols, buffer_h, &cx, &cy);

  sx_add_atom(root, "frame");
  rec = sx_list();
  sx_add_atom(rec, "version");
  sx_add_int(rec, 0);
  sx_append(root, rec);
  rec = sx_list();
  sx_add_atom(rec, "frame-id");
  sx_add_int(rec, 0);
  sx_append(root, rec);
  rec = sx_list();
  sx_add_atom(rec, "size");
  sx_add_int(rec, cols);
  sx_add_int(rec, rows);
  sx_append(root, rec);
  rec = sx_list();
  sx_add_atom(rec, "cursor");
  sx_add_int(rec, cx);
  sx_add_int(rec, cy);
  sx_append(root, rec);
  rec = sx_list();
  sx_add_atom(rec, "scroll");
  sx_add_int(rec, 0);
  sx_add_int(rec, 0);
  sx_append(root, rec);

  {
    struct {
      const char *code;
      const char *name;
      const char *fg;
      const char *bg;
      const char *flags;
    } styles[3] = {
      { "0", "default", "default", "default", "-" },
      { "1", "emph", "emph", "default", "-" },
      { "2", "status", "default", "fill", "-" }
    };

    for (i = 0; i < 3; i++) {
      rec = sx_list();
      sx_add_atom(rec, "style");
      sx_add_atom(rec, styles[i].code);
      sx_add_string(rec, styles[i].name);
      sx_add_string(rec, styles[i].fg);
      sx_add_string(rec, styles[i].bg);
      sx_add_string(rec, styles[i].flags);
      sx_append(root, rec);
    }
  }

  rec = sx_list();
  sx_add_atom(rec, "layout");
  sx_add_atom(rec, "pane");
  sx_add_int(rec, 1);
  {
    SxNode *r = sx_list();

    sx_add_atom(r, "rect");
    sx_add_int(r, 0);
    sx_add_int(r, 0);
    sx_add_int(r, cols);
    sx_add_int(r, buffer_h);
    sx_append(rec, r);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "layout");
  sx_add_atom(rec, "status");
  sx_add_int(rec, 0);
  {
    SxNode *r = sx_list();

    sx_add_atom(r, "rect");
    sx_add_int(r, 0);
    sx_add_int(r, status_y);
    sx_add_int(r, cols);
    sx_add_int(r, 1);
    sx_append(rec, r);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "widget");
  sx_add_int(rec, 1);
  {
    char *kind = have_buf ? xasprintf("buffer:%s", cur_name)
                          : xstrdup("buffer:empty");

    sx_add_string(rec, kind);
    free(kind);
  }
  {
    SxNode *r = sx_list();

    sx_add_atom(r, "rect");
    sx_add_int(r, 0);
    sx_add_int(r, 0);
    sx_add_int(r, cols);
    sx_add_int(r, buffer_h);
    sx_append(rec, r);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "widget");
  sx_add_int(rec, 2);
  sx_add_string(rec, "status-line");
  {
    SxNode *r = sx_list();

    sx_add_atom(r, "rect");
    sx_add_int(r, 0);
    sx_add_int(r, status_y);
    sx_add_int(r, cols);
    sx_add_int(r, 1);
    sx_append(rec, r);
  }
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "hit");
  sx_add_int(rec, 1);
  {
    SxNode *r = sx_list();

    sx_add_atom(r, "rect");
    sx_add_int(r, 0);
    sx_add_int(r, 0);
    sx_add_int(r, hit_w);
    sx_add_int(r, 1);
    sx_append(rec, r);
  }
  sx_add_int(rec, 1);
  sx_add_string(rec, "place-cursor");
  sx_add_string(rec, have_buf ? cur_name : "");
  sx_append(root, rec);

  rec = sx_list();
  sx_add_atom(rec, "hit");
  sx_add_int(rec, 2);
  {
    SxNode *r = sx_list();

    sx_add_atom(r, "rect");
    sx_add_int(r, 0);
    sx_add_int(r, status_y);
    sx_add_int(r, status_w);
    sx_add_int(r, 1);
    sx_append(rec, r);
  }
  sx_add_int(rec, 2);
  sx_add_string(rec, "run");
  sx_add_string(rec, "status");
  sx_append(root, rec);

  for (i = 0; i < rows; i++) {
    char *text = NULL;
    char *attrs = NULL;

    if (rows == 1 || i == status_y) {
      char *status;
      const char *echo = slice_echo(core);

      if (echo[0] != '\0')
        status = xasprintf("echo: %s", echo);
      else if (have_buf)
        status = xasprintf("status: %s", cur_name);
      else
        status = xstrdup("status: (no buffer)");
      row_build(status, strlen(status), '2', cols, &text, &attrs);
      free(status);
    }
    else {
      const char *line = "";
      size_t line_len = 0;

      if (have_buf)
        line_slice(slice_current_text(core), strlen(slice_current_text(core)),
                   i, &line, &line_len);
      row_build(line, line_len, '0', cols, &text, &attrs);
    }
    rec = sx_list();
    sx_add_atom(rec, "row");
    sx_add_int(rec, i);
    sx_add_string(rec, text);
    sx_add_string(rec, attrs);
    sx_append(root, rec);
    free(text);
    free(attrs);
  }

  return root;
}

/* ------------------------------------------------------------------------- */
/* Trace step builder */

static SxNode *value_node(const SliceValue *v)
{
  if (v->kind == SLICE_VALUE_STRING)
    return sx_string(v->s ? v->s : "");
  if (v->kind == SLICE_VALUE_INT)
    return sx_int(v->i);
  return sx_atom(v->s ? v->s : "nil");
}

static SxNode *build_step(int seq, const SxNode *event_node,
                          const SliceResult *res)
{
  SxNode *step = sx_list();
  SxNode *node;
  int i;
  int j;

  sx_add_atom(step, "step");
  node = sx_list();
  sx_add_atom(node, "seq");
  sx_add_int(node, seq);
  sx_append(step, node);

  node = sx_list();
  sx_add_atom(node, "input");
  if (event_node != NULL)
    for (i = 0; i < event_node->count; i++)
      sx_append(node, sx_clone(event_node->items[i]));
  sx_append(step, node);

  node = sx_list();
  sx_add_atom(node, "command");
  sx_add_string(node, res->command);
  sx_append(step, node);

  for (i = 0; i < res->neffects; i++) {
    const SliceEffect *e = &res->effects[i];

    node = sx_list();
    sx_add_atom(node, "effect");
    sx_add_string(node, e->name);
    for (j = 0; j < e->nargs; j++)
      sx_append(node, value_node(&e->args[j]));
    sx_append(step, node);
  }
  for (i = 0; i < res->ndiffs; i++) {
    const SliceDiff *d = &res->diffs[i];

    node = sx_list();
    sx_add_atom(node, "diff");
    sx_add_string(node, d->key);
    sx_append(node, value_node(&d->oldv));
    sx_append(node, value_node(&d->newv));
    sx_append(step, node);
  }
  return step;
}

static int write_ast_file(const char *path, const SxNode *root)
{
  FILE *f;

  mkdir_parent_of(path);
  f = fopen(path, "wb");
  if (f == NULL)
    return 0;
  sx_print_canonical(f, root);
  return fclose(f) == 0;
}

char *slice_ast_to_text(const SxNode *root, size_t *out_len)
{
  char *buf = NULL;
  size_t len = 0;
  FILE *f = open_memstream(&buf, &len);

  if (f == NULL)
    return NULL;
  sx_print_canonical(f, root);
  if (fclose(f) != 0) {
    free(buf);
    return NULL;
  }
  if (out_len != NULL)
    *out_len = len;
  return buf;
}

/* ------------------------------------------------------------------------- */
/* Scenario event conversion */

static int parse_int_node(const SxNode *node, int *out)
{
  char *end = NULL;
  long v;

  if (node == NULL || node->kind != SX_ATOM)
    return 0;
  errno = 0;
  v = strtol(node->value, &end, 10);
  if (errno != 0 || end == node->value || *end != '\0')
    return 0;
  *out = (int)v;
  return 1;
}

int slice_event_from_node(const SxNode *node, SliceEvent *ev,
                          char *err, size_t err_size)
{
  const char *head;

  memset(ev, 0, sizeof(*ev));
  if (node == NULL || node->kind != SX_LIST) {
    snprintf(err, err_size, "event must be a list");
    return 0;
  }
  head = sx_head(node);
  if (head == NULL) {
    snprintf(err, err_size, "event list is empty");
    return 0;
  }
  if (strcmp(head, "key") == 0) {
    if (node->count != 2 || !sx_is_string(node->items[1])) {
      snprintf(err, err_size, "key form is (key \"<seq>\")");
      return 0;
    }
    ev->type = SLICE_EVENT_KEY;
    ev->s1 = node->items[1]->value;
    return 1;
  }
  if (strcmp(head, "type") == 0) {
    if (node->count != 2 || !sx_is_string(node->items[1])) {
      snprintf(err, err_size, "type form is (type \"<text>\")");
      return 0;
    }
    ev->type = SLICE_EVENT_TYPE;
    ev->s1 = node->items[1]->value;
    return 1;
  }
  if (strcmp(head, "open") == 0) {
    if (node->count != 2 || !sx_is_string(node->items[1]) ||
        !slice_path_attempt_ok(node->items[1]->value)) {
      snprintf(err, err_size, "open form needs a path string");
      return 0;
    }
    ev->type = SLICE_EVENT_OPEN;
    ev->s1 = node->items[1]->value;
    return 1;
  }
  if (strcmp(head, "save") == 0) {
    if (node->count != 1 && node->count != 2) {
      snprintf(err, err_size, "save form is (save [\"<path>\"])");
      return 0;
    }
    if (node->count == 2 &&
        (!sx_is_string(node->items[1]) ||
         !slice_path_attempt_ok(node->items[1]->value))) {
      snprintf(err, err_size, "save path must be a path string");
      return 0;
    }
    ev->type = SLICE_EVENT_SAVE;
    ev->s1 = node->count == 2 ? node->items[1]->value : NULL;
    return 1;
  }
  if (strcmp(head, "resize") == 0) {
    if (node->count != 3 || !parse_int_node(node->items[1], &ev->i1) ||
        !parse_int_node(node->items[2], &ev->i2) || ev->i1 < 1 ||
        ev->i2 < 1) {
      snprintf(err, err_size, "resize form is (resize <cols> <rows>)");
      return 0;
    }
    ev->type = SLICE_EVENT_RESIZE;
    return 1;
  }
  if (strcmp(head, "inject") == 0) {
    if (node->count < 4 || node->items[1]->kind != SX_ATOM) {
      snprintf(err, err_size, "inject form is (inject shell|lsp ...)");
      return 0;
    }
    ev->type = SLICE_EVENT_INJECT;
    ev->s1 = node->items[1]->value;
    if (strcmp(ev->s1, "shell") == 0) {
      if (node->count != 4 || !sx_is_string(node->items[2]) ||
          !sx_is_string(node->items[3])) {
        snprintf(err, err_size, "inject shell form is (shell \"<id>\" \"<text>\")");
        return 0;
      }
      ev->s2 = node->items[2]->value;
      ev->s3 = node->items[3]->value;
      return 1;
    }
    if (strcmp(ev->s1, "lsp") == 0) {
      if (node->count != 5 || !sx_is_string(node->items[2]) ||
          !sx_is_string(node->items[3]) || !sx_is_string(node->items[4])) {
        snprintf(err, err_size, "inject lsp form is (lsp \"<id>\" \"<method>\" \"<json>\")");
        return 0;
      }
      ev->s2 = node->items[2]->value;
      ev->s3 = node->items[3]->value;
      ev->s4 = node->items[4]->value;
      return 1;
    }
    snprintf(err, err_size, "inject kind must be shell or lsp");
    return 0;
  }
  if (strcmp(head, "command") == 0) {
    int i;
    int argc;

    if (node->count < 2 || !sx_is_string(node->items[1])) {
      snprintf(err, err_size, "command form is (command \"<name>\" [args...])");
      return 0;
    }
    ev->type = SLICE_EVENT_COMMAND;
    ev->s1 = node->items[1]->value;
    argc = node->count - 2;
    if (argc > SLICE_MAX_ARGS) {
      snprintf(err, err_size, "command has too many args (max %d)",
               SLICE_MAX_ARGS);
      return 0;
    }
    ev->argc = argc;
    for (i = 0; i < argc; i++) {
      const SxNode *a = node->items[i + 2];

      if (a->kind != SX_ATOM && a->kind != SX_STRING) {
        snprintf(err, err_size, "command args must be strings or integers");
        return 0;
      }
      ev->args[i] = a->value;
    }
    return 1;
  }
  snprintf(err, err_size, "unknown event %s", head);
  return 0;
}

/* ------------------------------------------------------------------------- */
/* Expectation evaluation */

static void escape_preview(char *dst, size_t dst_size, const char *src,
                           size_t src_len)
{
  size_t out = 0;
  size_t i;

  for (i = 0; i < src_len && out + 2 < dst_size; i++) {
    unsigned char ch = (unsigned char)src[i];

    if (ch == '\n') {
      if (out + 3 >= dst_size)
        break;
      dst[out++] = '\\';
      dst[out++] = 'n';
    }
    else if (ch == '\r') {
      if (out + 3 >= dst_size)
        break;
      dst[out++] = '\\';
      dst[out++] = 'r';
    }
    else if (ch == '\t') {
      if (out + 3 >= dst_size)
        break;
      dst[out++] = '\\';
      dst[out++] = 't';
    }
    else if (ch < 0x20) {
      if (out + 7 >= dst_size)
        break;
      out += (size_t)snprintf(dst + out, dst_size - out, "\\u%04x",
                              (unsigned)ch);
    }
    else
      dst[out++] = (char)ch;
  }
  dst[out] = '\0';
}

static int check_predicate(const char *actual, size_t actual_len,
                           const SxNode *pred, int allow_exists, int exists,
                           int *out_ok, char *detail, size_t detail_size)
{
  const char *kind;
  const char *expected;

  if (pred == NULL || pred->kind != SX_LIST) {
    snprintf(detail, detail_size, "predicate must be a list");
    return 0;
  }
  kind = sx_head(pred);
  if (kind == NULL) {
    snprintf(detail, detail_size, "predicate has no head");
    return 0;
  }
  if (allow_exists && strcmp(kind, "exists") == 0) {
    *out_ok = exists;
    if (!exists)
      snprintf(detail, detail_size, "file does not exist");
    return 1;
  }
  if ((strcmp(kind, "contains") == 0 || strcmp(kind, "equals") == 0) == 0) {
    snprintf(detail, detail_size, "predicate must be contains or equals");
    return 0;
  }
  if (pred->count != 2 || !sx_is_string(pred->items[1])) {
    snprintf(detail, detail_size, "predicate needs one string argument");
    return 0;
  }
  expected = pred->items[1]->value;
  if (strcmp(kind, "equals") == 0) {
    *out_ok = actual_len == strlen(expected) &&
              memcmp(actual, expected, actual_len) == 0;
  }
  else {
    char *copy = xmalloc(actual_len + 1);

    memcpy(copy, actual, actual_len);
    copy[actual_len] = '\0';
    *out_ok = strstr(copy, expected) != NULL;
    free(copy);
  }
  if (!*out_ok) {
    char *preview = xmalloc(actual_len * 2 + 8);
    char *want = xmalloc(strlen(expected) * 2 + 8);

    escape_preview(preview, actual_len * 2 + 8, actual, actual_len);
    escape_preview(want, strlen(expected) * 2 + 8, expected,
                   strlen(expected));
    snprintf(detail, detail_size, "%s check failed: expected \"%s\", got \"%s\"",
             kind, want, preview);
    free(preview);
    free(want);
  }
  return 1;
}

static int evaluate_expectation(const SliceCore *core, const char *work,
                                const SxNode *node, const char *file,
                                int *fail_count)
{
  const char *head;

  if (node == NULL || node->kind != SX_LIST) {
    report_error(file, node ? node->line : 1, node ? node->col : 1,
                 "REPLAY_EXPECT_FAILED", "expectation must be a list");
    (*fail_count)++;
    return 0;
  }
  head = sx_head(node);
  if (head != NULL && strcmp(head, "buffer") == 0) {
    const char *name;
    const char *actual = NULL;
    size_t actual_len = 0;
    int found = 0;
    int i;
    int nb = slice_buffer_count(core);

    if (node->count != 3 || !sx_is_string(node->items[1])) {
      report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED",
                   "buffer expectation is (buffer \"<name>\" (contains|equals \"<text>\"))");
      (*fail_count)++;
      return 0;
    }
    name = node->items[1]->value;
    for (i = 0; i < nb; i++) {
      if (strcmp(slice_buffer_name(core, i), name) == 0) {
        actual = slice_buffer_text(core, i);
        actual_len = strlen(actual);
        found = 1;
        break;
      }
    }
    if (!found) {
      char msg[256];

      snprintf(msg, sizeof(msg), "buffer \"%s\" is not open", name);
      report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED", msg);
      (*fail_count)++;
      return 0;
    }
    {
      int ok = 0;
      char detail[512];

      if (!check_predicate(actual, actual_len, node->items[2], 0, 1, &ok,
                           detail, sizeof(detail))) {
        report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED",
                     detail);
        (*fail_count)++;
        return 0;
      }
      if (!ok) {
        char msg[768];

        snprintf(msg, sizeof(msg), "buffer \"%s\" %s", name, detail);
        report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED", msg);
        (*fail_count)++;
        return 0;
      }
    }
    return 1;
  }
  if (head != NULL && strcmp(head, "file") == 0) {
    const char *path;
    char *full;
    char *content = NULL;
    size_t len = 0;
    int exists;
    int ok = 0;
    char detail[512];

    if (node->count != 3 || !sx_is_string(node->items[1]) ||
        !slice_safe_rel_path(node->items[1]->value)) {
      report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED",
                   "file expectation is (file \"<path>\" (exists|contains|equals ...))");
      (*fail_count)++;
      return 0;
    }
    path = node->items[1]->value;
    full = join_rel(work, path);
    exists = read_abs(full, &content, &len);
    free(full);
    if (!check_predicate(content ? content : "", content ? len : 0,
                         node->items[2], 1, exists, &ok, detail,
                         sizeof(detail))) {
      free(content);
      report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED",
                   detail);
      (*fail_count)++;
      return 0;
    }
    free(content);
    if (!ok) {
      char msg[768];

      snprintf(msg, sizeof(msg), "file \"%s\" %s", path, detail);
      report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED", msg);
      (*fail_count)++;
      return 0;
    }
    return 1;
  }
  report_error(file, node->line, node->col, "REPLAY_EXPECT_FAILED",
               "unknown expectation");
  (*fail_count)++;
  return 0;
}

/* ------------------------------------------------------------------------- */
/* Scenario runner */

int slice_scenario_run(const SliceScenarioOptions *opt)
{
  SxNode **forms = NULL;
  int nforms = 0;
  char err[512];
  int err_line = 1;
  int err_col = 1;
  SxNode *root;
  const char *name = NULL;
  SxNode *trace_root = NULL;
  SxNode *state_root = NULL;
  SxNode *frame_root = NULL;
  const SxNode *expect_nodes[128];
  int nexpect_nodes = 0;
  char *work = NULL;
  int temp_work = 0;
  char *state_path = NULL;
  char *frame_path = NULL;
  char *trace_path = NULL;
  SliceCore *core = NULL;
  int core_owned = 0;
  SliceResult res;
  int seq = 0;
  int event_count = 0;
  int fail_count = 0;
  int i;
  int rc = 1;

  slice_result_init(&res);
  memset(err, 0, sizeof(err));
  if (!sx_parse_file(opt->scenario_path, &forms, &nforms, err, sizeof(err),
                     &err_line, &err_col)) {
    report_error(opt->scenario_path, err_line, err_col, "E_PARSE", err);
    return 1;
  }
  if (nforms != 1 || forms[0]->kind != SX_LIST ||
      strcmp(sx_head(forms[0]) ? sx_head(forms[0]) : "", "scenario") != 0) {
    report_error(opt->scenario_path, 1, 1, "E_SCENARIO_SCHEMA",
                 "expected one (scenario ...) root");
    sx_free(nforms > 0 ? forms[0] : NULL);
    free(forms);
    return 1;
  }
  root = forms[0];
  if (root->count < 3 || !sx_is_string(root->items[1]) ||
      !sx_is_list(root->items[2]) || root->items[2]->count != 2 ||
      !sx_is_atom(root->items[2]->items[0], "version") ||
      !sx_is_atom(root->items[2]->items[1], "0")) {
    report_error(opt->scenario_path, root->line, root->col, "E_SCENARIO_SCHEMA",
                 "scenario must start with name and (version 0)");
    goto cleanup;
  }
  name = root->items[1]->value;

  if (!slice_work_init(opt->work_arg, &work, &temp_work)) {
    fprintf(stderr, "trich-slice: cannot create temp workspace: %s\n",
            strerror(errno));
    goto cleanup;
  }

  if (opt->state_arg != NULL)
    state_path = xstrdup(opt->state_arg);
  else if (opt->emit_defaults)
    state_path = xasprintf("%s.state", name);
  if (opt->frame_arg != NULL)
    frame_path = xstrdup(opt->frame_arg);
  else if (opt->emit_defaults)
    frame_path = xasprintf("%s.frame", name);
  if (opt->trace_arg != NULL)
    trace_path = xstrdup(opt->trace_arg);
  else if (opt->emit_defaults)
    trace_path = xasprintf("%s.trace", name);

  if (opt->core != NULL) {
    core = opt->core;
    core_owned = 0;
  }
  else {
    core = slice_new(work);
    core_owned = 1;
  }
  slice_result_init(&res);

  if (trace_path != NULL) {
    trace_root = sx_list();
    sx_add_atom(trace_root, "trace");
    {
      SxNode *v = sx_list();

      sx_add_atom(v, "version");
      sx_add_int(v, 0);
      sx_append(trace_root, v);
    }
    {
      SxNode *s = sx_list();

      sx_add_atom(s, "scenario");
      sx_add_string(s, name);
      sx_append(trace_root, s);
    }
  }

  for (i = 3; i < root->count; i++) {
    const SxNode *rec = root->items[i];
    const char *head = sx_head(rec);

    if (head == NULL)
      continue;
    if (strcmp(head, "description") == 0 || strcmp(head, "env") == 0)
      continue;
    if (strcmp(head, "fixture") == 0) {
      const char *rel;
      const char *content;
      char *full;
      int ok;

      if (rec->count != 4 || !sx_is_atom(rec->items[1], "file") ||
          !sx_is_string(rec->items[2]) || !sx_is_string(rec->items[3])) {
        report_error(opt->scenario_path, rec->line, rec->col,
                     "E_SCENARIO_SCHEMA",
                     "fixture form is (fixture file \"<path>\" \"<content>\")");
        goto cleanup;
      }
      rel = rec->items[2]->value;
      content = rec->items[3]->value;
      if (!slice_safe_rel_path(rel)) {
        report_error(opt->scenario_path, rec->items[2]->line,
                     rec->items[2]->col, "E_SCENARIO_PATH",
                     "fixture path must be relative without ..");
        goto cleanup;
      }
      full = join_rel(work, rel);
      ok = write_abs(full, content, strlen(content));
      free(full);
      if (!ok) {
        report_error(opt->scenario_path, rec->line, rec->col, "E_IO",
                     "cannot write fixture file");
        goto cleanup;
      }
      continue;
    }
    if (strcmp(head, "events") == 0) {
      int j;

      for (j = 1; j < rec->count; j++) {
        const SxNode *ev_node = rec->items[j];
        SliceEvent ev;
        char ev_err[256];
        SxNode *step;

        memset(ev_err, 0, sizeof(ev_err));
        if (!slice_event_from_node(ev_node, &ev, ev_err, sizeof(ev_err))) {
          report_error(opt->scenario_path, ev_node->line, ev_node->col,
                       "E_SCENARIO_EVENT", ev_err);
          goto cleanup;
        }
        seq++;
        event_count++;
        if (opt->apply != NULL) {
          if (!opt->apply(opt->ctx, &ev, ev_node, seq, &res)) {
            report_error(opt->scenario_path, ev_node->line, ev_node->col,
                         "REPLAY_EVENT_FAILED", res.error);
            goto cleanup;
          }
        }
        else if (!slice_apply(core, &ev, &res)) {
          report_error(opt->scenario_path, ev_node->line, ev_node->col,
                       "REPLAY_EVENT_FAILED", res.error);
          goto cleanup;
        }
        if (trace_root != NULL) {
          step = build_step(seq, ev_node, &res);
          sx_append(trace_root, step);
        }
        if (slice_quit_requested(core))
          break;
      }
      continue;
    }
    if (strcmp(head, "expect") == 0) {
      int j;

      for (j = 1; j < rec->count; j++) {
        if (nexpect_nodes < 128)
          expect_nodes[nexpect_nodes++] = rec->items[j];
      }
      continue;
    }
  }

  if (trace_path != NULL && !write_ast_file(trace_path, trace_root)) {
    report_error(opt->scenario_path, 1, 1, "E_IO",
                 "cannot write trace file");
    goto cleanup;
  }
  if (state_path != NULL) {
    state_root = slice_build_state(core);
    if (!write_ast_file(state_path, state_root)) {
      report_error(opt->scenario_path, 1, 1, "E_IO",
                   "cannot write state file");
      goto cleanup;
    }
  }
  if (frame_path != NULL) {
    frame_root = slice_build_frame(core);
    if (!write_ast_file(frame_path, frame_root)) {
      report_error(opt->scenario_path, 1, 1, "E_IO",
                   "cannot write frame file");
      goto cleanup;
    }
  }

  if (nexpect_nodes == 0) {
    report_error(opt->scenario_path, root->line, root->col,
                 "E_SCENARIO_SCHEMA", "missing expect section");
    goto cleanup;
  }
  for (i = 0; i < nexpect_nodes; i++)
    evaluate_expectation(core, work, expect_nodes[i], opt->scenario_path,
                         &fail_count);

  if (fail_count == 0) {
    printf("PASS %s events=%d expectations=%d\n", name, event_count,
           nexpect_nodes);
    rc = 0;
  }
  else {
    fprintf(stderr, "FAIL %s expectations_failed=%d\n", name, fail_count);
    rc = 1;
  }

cleanup:
  slice_result_free(&res);
  if (core_owned)
    slice_free(core);
  sx_free(state_root);
  sx_free(frame_root);
  sx_free(trace_root);
  if (root != NULL)
    sx_free(root);
  free(forms);
  slice_work_cleanup(work, temp_work);
  free(work);
  free(state_path);
  free(frame_path);
  free(trace_path);
  return rc;
}


