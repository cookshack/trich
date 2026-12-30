#define _POSIX_C_SOURCE 200809L

#include "trich_slice.h"

#include <ctype.h>
#include <errno.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/types.h>

#define SLICE_MAX_BUFFERS 32
#define SLICE_UNDO_MAX 256
#define SLICE_KILL_RING_MAX_ENTRIES 32
#define SLICE_KILL_RING_MAX_ENTRY_BYTES (256 * 1024)
#define SLICE_KILL_RING_MAX_BYTES (2 * 1024 * 1024)
#define SLICE_EDIT_MAX_BYTES (16 * 1024 * 1024)
#define EDIT_MAX_INDENT_LEVELS 16
#define SLICE_COMPLETE_MAX_SCAN_BYTES (4 * 1024 * 1024)
#define SLICE_COMPLETE_MAX_TRIES 1024

typedef struct {
  char *text;
  size_t len;
} KillEntry;

typedef struct {
  char *text;
  size_t len;
  size_t point;
  int modified;
  int has_mark;
  size_t mark;
  int mark_active;
} UndoEntry;

typedef struct {
  char *name;
  char *text;
  size_t len;
  size_t cap;
  size_t point;
  int has_mark;
  size_t mark;
  int mark_active;
  int modified;
  int overwrite; /* transient insert/overwrite mode; never persisted */
  int id;
  char mode[32];
  UndoEntry *undo;
  int nundo;
  int ucap;
  UndoEntry *redo;
  int nredo;
  int rcap;
} Buffer;

struct SliceCore {
  char *work_root;
  Buffer buffers[SLICE_MAX_BUFFERS];
  int nbuffers;
  int current;
  int next_id;
  int cols;
  int rows;
  char echo[256];
  /* Incremented on every echo_set call so input can clear a stale echo
   * unless the handler explicitly set (or reasserted) it. */
  unsigned long echo_touch;
  int prompt_active;
  char prompt_kind[32];
  char prompt_text[1024];
  int search_active;
  int search_failed;
  int search_has_match;
  size_t search_origin;
  size_t search_match_start;
  size_t search_match_end;
  int quit;
  KillEntry kill_ring[SLICE_KILL_RING_MAX_ENTRIES];
  int nkill;
  size_t kill_bytes;
  int last_kill_line;
  int last_yank;
  /* Runtime-only dabbrev completion cycle (not serialized). */
  int complete_active;
  int complete_buffer_id;
  char *complete_word;
  size_t complete_word_len;
  size_t complete_orig;
  size_t complete_suffix_len;
  char **complete_tries;
  int ncomplete_tries;
  int ccomplete_tries;
};

/* ------------------------------------------------------------------------- */
/* Memory and value helpers */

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

static SliceValue val_string(const char *s)
{
  SliceValue v;

  memset(&v, 0, sizeof(v));
  v.kind = SLICE_VALUE_STRING;
  v.s = xstrdup(s ? s : "");
  return v;
}

static SliceValue val_atom(const char *s)
{
  SliceValue v;

  memset(&v, 0, sizeof(v));
  v.kind = SLICE_VALUE_ATOM;
  v.s = xstrdup(s ? s : "");
  return v;
}

static SliceValue val_int(long n)
{
  SliceValue v;

  memset(&v, 0, sizeof(v));
  v.kind = SLICE_VALUE_INT;
  v.i = n;
  return v;
}

static void value_free(SliceValue *v)
{
  free(v->s);
  v->s = NULL;
}

static int value_equal(const SliceValue *a, const SliceValue *b)
{
  if (a->kind != b->kind)
    return 0;
  if (a->kind == SLICE_VALUE_INT)
    return a->i == b->i;
  return strcmp(a->s ? a->s : "", b->s ? b->s : "") == 0;
}

static SliceEffect *result_effect(SliceResult *res, const char *name)
{
  SliceEffect *e;

  if (res->neffects >= SLICE_MAX_EFFECTS)
    return NULL;
  e = &res->effects[res->neffects++];
  memset(e, 0, sizeof(*e));
  snprintf(e->name, sizeof(e->name), "%s", name);
  return e;
}

static void effect_arg(SliceEffect *e, SliceValue v)
{
  if (e != NULL && e->nargs < (int)(sizeof(e->args) / sizeof(e->args[0])))
    e->args[e->nargs++] = v;
  else
    value_free(&v);
}

static void result_diff(SliceResult *res, const char *key, SliceValue oldv,
                        SliceValue newv)
{
  SliceDiff *d;

  if (value_equal(&oldv, &newv)) {
    value_free(&oldv);
    value_free(&newv);
    return;
  }
  if (res->ndiffs >= SLICE_MAX_DIFFS) {
    value_free(&oldv);
    value_free(&newv);
    return;
  }
  d = &res->diffs[res->ndiffs++];
  memset(d, 0, sizeof(*d));
  snprintf(d->key, sizeof(d->key), "%s", key);
  d->oldv = oldv;
  d->newv = newv;
}

static void result_clear(SliceResult *res)
{
  int i;
  int j;

  if (res == NULL)
    return;
  for (i = 0; i < res->neffects; i++)
    for (j = 0; j < res->effects[i].nargs; j++)
      value_free(&res->effects[i].args[j]);
  for (i = 0; i < res->ndiffs; i++) {
    value_free(&res->diffs[i].oldv);
    value_free(&res->diffs[i].newv);
  }
  memset(res, 0, sizeof(*res));
}

void slice_result_init(SliceResult *res)
{
  memset(res, 0, sizeof(*res));
}

void slice_result_free(SliceResult *res)
{
  result_clear(res);
}

static void set_command(SliceResult *res, const char *name)
{
  snprintf(res->command, sizeof(res->command), "%s", name);
}

static void fail_result(SliceResult *res, const char *fmt, ...)
{
  va_list ap;

  res->ok = 0;
  va_start(ap, fmt);
  vsnprintf(res->error, sizeof(res->error), fmt, ap);
  va_end(ap);
}

/* ------------------------------------------------------------------------- */
/* Filesystem helpers */

/* slice_path_attempt_ok accepts an OS path attempt for open/save events:
 * absolute paths and `..` are allowed; only empty, control-byte, or
 * drive-like-prefix paths are rejected. Fixture/expectation paths continue
 * to use slice_safe_rel_path so canonical scenario files stay workspace-local. */
int slice_path_attempt_ok(const char *p)
{
  const unsigned char *s;

  if (p == NULL || p[0] == '\0')
    return 0;
  if (isalpha((unsigned char)p[0]) && p[1] == ':')
    return 0;
  for (s = (const unsigned char *)p; *s; s++) {
    if (*s < 0x20 || *s == 0x7f)
      return 0;
  }
  return 1;
}

static int rel_path_ok(const char *p)
{
  /* Legacy v0 open/save path attempts use normal OS path semantics: absolute
   * paths and `..` are allowed; only syntax (empty/control/drive prefix) is
   * rejected. This matches Go core.go pathAttemptOK. */
  return slice_path_attempt_ok(p);
}

static char *join_path(const char *root, const char *rel)
{
  size_t rlen;
  size_t nlen;
  char *out;

  if (rel[0] == '/')
    return xstrdup(rel);
  if (root == NULL || root[0] == '\0')
    return xstrdup(rel);
  rlen = strlen(root);
  nlen = strlen(rel);
  out = xmalloc(rlen + 1 + nlen + 1);
  memcpy(out, root, rlen);
  out[rlen] = '/';
  memcpy(out + rlen + 1, rel, nlen + 1);
  return out;
}

static void ensure_parent_dirs(const char *root, const char *rel)
{
  char *full = join_path(root, rel);
  size_t i;
  size_t flen;

  flen = strlen(full);
  for (i = 1; i < flen; i++) {
    if (full[i] == '/') {
      full[i] = '\0';
      mkdir(full, 0777);
      full[i] = '/';
    }
  }
  free(full);
}

static int read_file_abs(const char *path, char **out, size_t *out_len)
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
      buf = xrealloc(buf, cap);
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

static int read_file_rel(SliceCore *core, const char *rel, char **out,
                         size_t *out_len)
{
  char *full = join_path(core->work_root, rel);
  int ok = read_file_abs(full, out, out_len);

  free(full);
  return ok;
}

static int write_file_rel(SliceCore *core, const char *rel, const char *text,
                          size_t len)
{
  char *full;
  FILE *f;
  int ok = 1;

  ensure_parent_dirs(core->work_root, rel);
  full = join_path(core->work_root, rel);
  f = fopen(full, "wb");
  if (f == NULL) {
    free(full);
    return 0;
  }
  if (len > 0 && fwrite(text, 1, len, f) != len)
    ok = 0;
  if (fclose(f) != 0)
    ok = 0;
  free(full);
  return ok;
}

/* ------------------------------------------------------------------------- */
/* Buffer helpers */

static Buffer *cur_buf(SliceCore *core)
{
  if (core == NULL || core->current < 0 || core->current >= core->nbuffers)
    return NULL;
  return &core->buffers[core->current];
}

static int find_buffer(SliceCore *core, const char *name)
{
  int i;

  for (i = 0; i < core->nbuffers; i++)
    if (strcmp(core->buffers[i].name, name) == 0)
      return i;
  return -1;
}

static void undo_entry_free(UndoEntry *e)
{
  free(e->text);
  memset(e, 0, sizeof(*e));
}

static void undo_stack_clear(UndoEntry *arr, int *count)
{
  int i;

  for (i = 0; i < *count; i++)
    undo_entry_free(&arr[i]);
  *count = 0;
}

static void push_snapshot(UndoEntry **arr, int *count, int *cap,
                          const Buffer *b)
{
  UndoEntry *e;

  if (*count >= SLICE_UNDO_MAX) {
    undo_entry_free(&(*arr)[0]);
    memmove(*arr, *arr + 1, (size_t)(*count - 1) * sizeof(**arr));
    (*count)--;
  }
  if (*count == *cap) {
    *cap = *cap ? *cap * 2 : 16;
    *arr = xrealloc(*arr, (size_t)*cap * sizeof(**arr));
  }
  e = &(*arr)[(*count)++];
  memset(e, 0, sizeof(*e));
  e->text = xmalloc(b->len + 1);
  memcpy(e->text, b->text, b->len + 1);
  e->len = b->len;
  e->point = b->point;
  e->modified = b->modified;
  e->has_mark = b->has_mark;
  e->mark = b->mark;
  e->mark_active = b->mark_active;
}

static void set_buffer_text(Buffer *b, const char *text, size_t len)
{
  if (len + 1 > b->cap) {
    b->cap = len + 64;
    b->text = xrealloc(b->text, b->cap);
  }
  memcpy(b->text, text, len);
  b->text[len] = '\0';
  b->len = len;
}

static void buffer_free(Buffer *b)
{
  int i;

  free(b->name);
  free(b->text);
  for (i = 0; i < b->nundo; i++)
    undo_entry_free(&b->undo[i]);
  free(b->undo);
  for (i = 0; i < b->nredo; i++)
    undo_entry_free(&b->redo[i]);
  free(b->redo);
  memset(b, 0, sizeof(*b));
}

static Buffer *create_buffer(SliceCore *core, const char *name,
                             const char *text, size_t len)
{
  Buffer *b;

  if (core->nbuffers >= SLICE_MAX_BUFFERS)
    return NULL;
  b = &core->buffers[core->nbuffers++];
  memset(b, 0, sizeof(*b));
  b->name = xstrdup(name);
  b->cap = len + 64;
  b->text = xmalloc(b->cap);
  memcpy(b->text, text ? text : "", len);
  b->text[len] = '\0';
  b->len = len;
  b->point = 0;
  b->modified = 0;
  b->id = core->next_id++;
  snprintf(b->mode, sizeof(b->mode), "text");
  return b;
}

static void push_undo(Buffer *b)
{
  push_snapshot(&b->undo, &b->nundo, &b->ucap, b);
  undo_stack_clear(b->redo, &b->nredo);
}

/* ------------------------------------------------------------------------- */
/* UTF-8 helpers (offsets are byte positions; ASCII matches JS indices) */

static size_t utf8_next_pos(const char *s, size_t len, size_t pos)
{
  if (pos >= len)
    return len;
  pos++;
  while (pos < len && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos++;
  return pos;
}

static size_t utf8_prev_pos(const char *s, size_t pos)
{
  if (pos == 0)
    return 0;
  pos--;
  while (pos > 0 && (((unsigned char)s[pos] & 0xc0) == 0x80))
    pos--;
  return pos;
}

/* ------------------------------------------------------------------------- */
/* Result builders for common operations */

static SliceEffect *add_effect(SliceResult *res, const char *name)
{
  return result_effect(res, name);
}

static void add_move_effect(SliceResult *res, const Buffer *b, size_t oldp,
                            size_t newp)
{
  SliceEffect *e = add_effect(res, "move-point");

  if (e != NULL) {
    effect_arg(e, val_string(b->name));
    effect_arg(e, val_int((long)oldp));
    effect_arg(e, val_int((long)newp));
  }
  {
    char key[192];

    snprintf(key, sizeof(key), "buffer.%s.point", b->name);
    result_diff(res, key, val_int((long)oldp), val_int((long)newp));
  }
}

static void echo_set(SliceCore *core, const char *value, SliceResult *res)
{
  char old[256];
  char next[256];

  snprintf(old, sizeof(old), "%s", core->echo);
  snprintf(next, sizeof(next), "%s", value ? value : "");
  core->echo_touch++;
  snprintf(core->echo, sizeof(core->echo), "%s", next);
  if (strcmp(old, next) != 0)
    result_diff(res, "echo", val_string(old), val_string(next));
}

/* ------------------------------------------------------------------------- */
/* Open / save */

static int open_into(SliceCore *core, const char *path, SliceResult *res)
{
  int idx;
  char *text = NULL;
  size_t len = 0;
  char oldcur[256];
  int had_current = cur_buf(core) != NULL;

  if (!rel_path_ok(path)) {
    fail_result(res, "invalid open path: %s", path ? path : "(null)");
    return 0;
  }
  if (had_current)
    snprintf(oldcur, sizeof(oldcur), "%s", cur_buf(core)->name);
  else
    oldcur[0] = '\0';

  idx = find_buffer(core, path);
  if (idx >= 0) {
    SliceEffect *e = add_effect(res, "switch-buffer");

    if (e != NULL)
      effect_arg(e, val_string(path));
    core->current = idx;
  }
  else {
    Buffer *b;
    SliceEffect *e;

    if (!read_file_rel(core, path, &text, &len)) {
      fail_result(res, "open path %s has no file in workspace", path);
      return 0;
    }
    b = create_buffer(core, path, text, len);
    free(text);
    if (b == NULL) {
      fail_result(res, "too many open buffers");
      return 0;
    }
    core->current = core->nbuffers - 1;
    e = add_effect(res, "open-buffer");
    if (e != NULL)
      effect_arg(e, val_string(path));

    {
      char key[192];

      snprintf(key, sizeof(key), "buffer.%s.exists", path);
      result_diff(res, key, val_atom("nil"), val_int(1));
      snprintf(key, sizeof(key), "buffer.%s.text", path);
      result_diff(res, key, val_atom("nil"), val_string(b->text));
      snprintf(key, sizeof(key), "buffer.%s.modified", path);
      result_diff(res, key, val_atom("nil"), val_int(0));
      snprintf(key, sizeof(key), "buffer.%s.point", path);
      result_diff(res, key, val_atom("nil"), val_int(0));
    }
  }
  if (had_current && strcmp(oldcur, path) == 0)
    ; /* same buffer switched: no current-buffer diff */
  else if (had_current)
    result_diff(res, "current-buffer", val_string(oldcur),
                val_string(path));
  else
    result_diff(res, "current-buffer", val_atom("nil"), val_string(path));

  core->search_active = 0;
  core->search_failed = 0;
  return 1;
}

static int open_text_core(SliceCore *core, const char *name, const char *text,
                          SliceResult *res)
{
  int idx;
  const char *bname = (name != NULL && name[0] != '\0') ? name : "*scratch*";
  char oldcur[256];
  int had_current = cur_buf(core) != NULL;

  if (had_current)
    snprintf(oldcur, sizeof(oldcur), "%s", cur_buf(core)->name);
  else
    oldcur[0] = '\0';
  idx = find_buffer(core, bname);
  if (idx >= 0) {
    SliceEffect *e = add_effect(res, "switch-buffer");

    if (e != NULL)
      effect_arg(e, val_string(bname));
    core->current = idx;
  }
  else {
    Buffer *b;
    SliceEffect *e;

    b = create_buffer(core, bname, text ? text : "",
                      strlen(text ? text : ""));
    if (b == NULL) {
      fail_result(res, "too many open buffers");
      return 0;
    }
    core->current = core->nbuffers - 1;
    e = add_effect(res, "open-buffer");
    if (e != NULL)
      effect_arg(e, val_string(bname));
  }
  if (had_current && strcmp(oldcur, bname) == 0)
    ;
  else if (had_current)
    result_diff(res, "current-buffer", val_string(oldcur), val_string(bname));
  else
    result_diff(res, "current-buffer", val_atom("nil"), val_string(bname));
  core->search_active = 0;
  core->search_failed = 0;
  return 1;
}

static int save_into(SliceCore *core, const char *target_arg,
                     SliceResult *res)
{
  Buffer *b = cur_buf(core);
  const char *target;
  char *old_disk = NULL;
  size_t old_len = 0;
  int had_old;
  int old_modified;
  SliceEffect *e;

  if (b == NULL) {
    fail_result(res, "save needs an open buffer");
    return 0;
  }
  target = (target_arg != NULL && target_arg[0] != '\0') ? target_arg : b->name;
  if (!rel_path_ok(target)) {
    fail_result(res, "invalid save path: %s", target);
    return 0;
  }
  had_old = read_file_rel(core, target, &old_disk, &old_len);
  old_modified = b->modified;
  if (!write_file_rel(core, target, b->text, b->len)) {
    free(old_disk);
    fail_result(res, "cannot write %s: %s", target, strerror(errno));
    return 0;
  }
  e = add_effect(res, "save");
  if (e != NULL) {
    effect_arg(e, val_string(target));
    effect_arg(e, val_string(b->name));
  }
  {
    char key[192];

    snprintf(key, sizeof(key), "file.%s.text", target);
    if (had_old)
      result_diff(res, key, val_string(old_disk), val_string(b->text));
    else
      result_diff(res, key, val_atom("nil"), val_string(b->text));
  }
  {
    char key[192];

    snprintf(key, sizeof(key), "buffer.%s.modified", b->name);
    result_diff(res, key, val_int(old_modified), val_int(0));
  }
  b->modified = 0;
  echo_set(core, "Saved", res);
  free(old_disk);
  (void)old_len;
  return 1;
}

/* ------------------------------------------------------------------------- */
/* Movement and editing */

static int require_buffer(SliceCore *core, SliceResult *res)
{
  if (cur_buf(core) == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  return 1;
}

static size_t line_start_pos(const Buffer *b, size_t pos)
{
  size_t i;

  if (pos > b->len)
    pos = b->len;
  if (pos == 0)
    return 0;
  i = pos;
  while (i > 0) {
    if (b->text[i - 1] == '\n')
      return i;
    i--;
  }
  return 0;
}

static size_t line_end_pos(const Buffer *b, size_t pos)
{
  size_t i = pos;

  if (i > b->len)
    i = b->len;
  while (i < b->len && b->text[i] != '\n')
    i++;
  return i;
}

static size_t next_line_pos(const Buffer *b, size_t pos)
{
  size_t start = line_start_pos(b, pos);
  size_t end = line_end_pos(b, pos);
  size_t col = pos - start;
  size_t next_start;
  size_t next_end;

  if (end >= b->len)
    return b->len;
  next_start = end + 1;
  next_end = next_start;
  while (next_end < b->len && b->text[next_end] != '\n')
    next_end++;
  if (next_start + col > next_end)
    return next_end;
  return next_start + col;
}

static size_t prev_line_pos(const Buffer *b, size_t pos)
{
  size_t start = line_start_pos(b, pos);
  size_t prev_end;
  size_t prev_start;
  size_t col = pos - start;
  size_t target;

  if (start == 0)
    return 0;
  prev_end = start - 1;
  prev_start = line_start_pos(b, prev_end);
  target = prev_start + col;
  if (target > prev_end)
    target = prev_end;
  return target;
}

static void move_to(SliceCore *core, size_t target, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t oldp = b->point;

  if (target > b->len)
    target = b->len;
  b->point = target;
  add_move_effect(res, b, oldp, target);
}

static int insert_text_overwrite_core(SliceCore *core, Buffer *b,
                                      const char *text, size_t text_len,
                                      SliceResult *res);

static int insert_text_core(SliceCore *core, const char *text,
                            SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t add = strlen(text ? text : "");
  size_t oldp;
  int oldmod;
  char *oldtext;
  SliceEffect *e;

  if (b == NULL)
    return 0;
  if (add > 0 && b->overwrite)
    return insert_text_overwrite_core(core, b, text, add, res);
  oldp = b->point;
  oldmod = b->modified;
  oldtext = xmalloc(b->len + 1);
  memcpy(oldtext, b->text, b->len + 1);
  if (add == 0) {
    e = add_effect(res, "insert");

    if (e != NULL) {
      effect_arg(e, val_string(b->name));
      effect_arg(e, val_int((long)oldp));
      effect_arg(e, val_string(""));
    }
    free(oldtext);
    return 1;
  }
  push_undo(b);
  if (b->len + add + 1 > b->cap) {
    b->cap = b->len + add + 64;
    b->text = xrealloc(b->text, b->cap);
  }
  memmove(b->text + oldp + add, b->text + oldp, b->len - oldp);
  memcpy(b->text + oldp, text, add);
  b->len += add;
  b->text[b->len] = '\0';
  b->point = oldp + add;
  b->modified = 1;

  e = add_effect(res, "insert");
  {
    char key[192];

    if (e != NULL) {
      effect_arg(e, val_string(b->name));
      effect_arg(e, val_int((long)oldp));
      effect_arg(e, val_string(text));
    }
    snprintf(key, sizeof(key), "buffer.%s.text", b->name);
    result_diff(res, key, val_string(oldtext), val_string(b->text));
    snprintf(key, sizeof(key), "buffer.%s.point", b->name);
    result_diff(res, key, val_int((long)oldp), val_int((long)b->point));
    snprintf(key, sizeof(key), "buffer.%s.modified", b->name);
    result_diff(res, key, val_int(oldmod), val_int(1));
  }
  free(oldtext);
  return 1;
}

static int toggle_overwrite_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  int old;
  char key[192];
  SliceEffect *e;

  if (b == NULL)
    return 0;
  old = b->overwrite;
  b->overwrite = !b->overwrite;
  snprintf(key, sizeof(key), "buffer.%s.overwrite", b->name);
  result_diff(res, key, val_int(old), val_int(b->overwrite));
  e = add_effect(res, "overwrite-mode");
  if (e != NULL) {
    effect_arg(e, val_string(b->name));
    effect_arg(e, val_int(b->overwrite));
  }
  return 1;
}

static void delete_range(SliceCore *core, size_t start, size_t end,
                         SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t oldp = b->point;
  int oldmod = b->modified;
  size_t removed_len;
  char *removed;
  char *oldtext;
  SliceEffect *e;
  char key[192];

  if (start > b->len)
    start = b->len;
  if (end > b->len)
    end = b->len;
  if (end < start)
    end = start;
  removed_len = end - start;
  removed = xmalloc(removed_len + 1);
  memcpy(removed, b->text + start, removed_len);
  removed[removed_len] = '\0';
  oldtext = xmalloc(b->len + 1);
  memcpy(oldtext, b->text, b->len + 1);

  e = add_effect(res, "delete");
  if (e != NULL) {
    effect_arg(e, val_string(b->name));
    effect_arg(e, val_int((long)start));
    effect_arg(e, val_string(removed));
  }
  if (removed_len == 0) {
    free(removed);
    free(oldtext);
    return;
  }
  push_undo(b);
  memmove(b->text + start, b->text + end, b->len - end);
  b->len -= removed_len;
  b->text[b->len] = '\0';
  if (b->point > end)
    b->point -= removed_len;
  else if (b->point > start)
    b->point = start;
  b->modified = 1;

  snprintf(key, sizeof(key), "buffer.%s.text", b->name);
  result_diff(res, key, val_string(oldtext), val_string(b->text));
  snprintf(key, sizeof(key), "buffer.%s.point", b->name);
  result_diff(res, key, val_int((long)oldp), val_int((long)b->point));
  snprintf(key, sizeof(key), "buffer.%s.modified", b->name);
  result_diff(res, key, val_int(oldmod), val_int(1));
  free(removed);
  free(oldtext);
}

static void delete_backward(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t start;

  if (b->point == 0) {
    delete_range(core, 0, 0, res);
    return;
  }
  start = utf8_prev_pos(b->text, b->point);
  delete_range(core, start, b->point, res);
}

static void delete_forward(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t end = utf8_next_pos(b->text, b->len, b->point);

  delete_range(core, b->point, end, res);
}

static void undo_or_redo(SliceCore *core, int is_redo, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  UndoEntry **from;
  int *nfrom;
  UndoEntry **to;
  int *nto;
  int *capto;
  UndoEntry entry;
  char *oldtext;
  size_t oldp;
  int oldmod;
  SliceEffect *e;
  char key[192];

  if (!is_redo) {
    from = &b->undo;
    nfrom = &b->nundo;
    to = &b->redo;
    nto = &b->nredo;
    capto = &b->rcap;
  }
  else {
    from = &b->redo;
    nfrom = &b->nredo;
    to = &b->undo;
    nto = &b->nundo;
    capto = &b->ucap;
  }
  e = add_effect(res, is_redo ? "redo" : "undo");
  if (e != NULL)
    effect_arg(e, val_string(b->name));
  if (*nfrom == 0) {
    SliceEffect *u = add_effect(res, is_redo ? "no-redo" : "no-undo");

    if (u != NULL)
      effect_arg(u, val_string(b->name));
    return;
  }
  oldtext = xmalloc(b->len + 1);
  memcpy(oldtext, b->text, b->len + 1);
  oldp = b->point;
  oldmod = b->modified;
  push_snapshot(to, nto, capto, b);
  entry = (*from)[--(*nfrom)];
  memset(&(*from)[*nfrom], 0, sizeof(UndoEntry));
  set_buffer_text(b, entry.text, entry.len);
  b->point = entry.point;
  b->modified = entry.modified;
  b->has_mark = entry.has_mark;
  b->mark = entry.mark;
  b->mark_active = entry.mark_active;
  undo_entry_free(&entry);

  snprintf(key, sizeof(key), "buffer.%s.text", b->name);
  result_diff(res, key, val_string(oldtext), val_string(b->text));
  snprintf(key, sizeof(key), "buffer.%s.point", b->name);
  result_diff(res, key, val_int((long)oldp), val_int((long)b->point));
  snprintf(key, sizeof(key), "buffer.%s.modified", b->name);
  result_diff(res, key, val_int(oldmod), val_int(b->modified));
  free(oldtext);
}

static void set_mark_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  SliceEffect *e = add_effect(res, "set-mark");
  char key[192];

  if (e != NULL) {
    effect_arg(e, val_string(b->name));
    effect_arg(e, val_int((long)b->point));
  }
  snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
  if (b->has_mark)
    result_diff(res, key, val_int((long)b->mark), val_int((long)b->point));
  else
    result_diff(res, key, val_atom("nil"), val_int((long)b->point));
  b->has_mark = 1;
  b->mark = b->point;
  b->mark_active = 1;
}

/* Atomic selection update (anchor=mark, point=head) used by pointer drag,
 * shift-click, double-click and triple-click. Mirrors Go setSelectionCore:
 * clamp both offsets to the buffer length and emit only existing point/mark
 * state. */
static void set_selection_core(SliceCore *core, long anchor, long point,
                               SliceResult *res)
{
  Buffer *b = cur_buf(core);
  SliceEffect *e;
  char key[192];
  size_t old_point;
  int old_has;
  size_t old_mark;

  if (b == NULL)
    return;
  if (anchor < 0)
    anchor = 0;
  if (point < 0)
    point = 0;
  if ((size_t)anchor > b->len)
    anchor = (long)b->len;
  if ((size_t)point > b->len)
    point = (long)b->len;
  old_point = b->point;
  old_has = b->has_mark;
  old_mark = b->mark;
  b->point = (size_t)point;
  b->has_mark = 1;
  b->mark = (size_t)anchor;
  b->mark_active = 1;
  e = add_effect(res, "set-selection");
  if (e != NULL) {
    effect_arg(e, val_string(b->name));
    effect_arg(e, val_int(anchor));
    effect_arg(e, val_int(point));
  }
  snprintf(key, sizeof(key), "buffer.%s.point", b->name);
  result_diff(res, key, val_int((long)old_point), val_int(point));
  snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
  if (old_has)
    result_diff(res, key, val_int((long)old_mark), val_int(anchor));
  else
    result_diff(res, key, val_atom("nil"), val_int(anchor));
}

static void clear_mark_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  char key[192];

  if (b == NULL)
    return;
  if (!b->has_mark) {
    b->mark_active = 0;
    return;
  }
  {
    long old_mark = (long)b->mark;

    b->has_mark = 0;
    b->mark = 0;
    b->mark_active = 0;
    snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
    result_diff(res, key, val_int(old_mark), val_atom("nil"));
    {
      SliceEffect *e = add_effect(res, "unset-mark");

      if (e != NULL) {
        effect_arg(e, val_string(b->name));
        effect_arg(e, val_int(old_mark));
      }
    }
  }
}

static void mark_exchange_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  long old_point, old_mark;
  char key[192];

  set_command(res, "mark-exchange");
  if (b == NULL)
    return;
  if (!b->has_mark) {
    echo_set(core, "Set a mark first", res);
    return;
  }
  old_point = (long)b->point;
  old_mark = (long)b->mark;
  b->point = (size_t)old_mark;
  b->mark = (size_t)old_point;
  {
    SliceEffect *e = add_effect(res, "exchange-mark");

    if (e != NULL) {
      effect_arg(e, val_string(b->name));
      effect_arg(e, val_int(old_point));
      effect_arg(e, val_int(old_mark));
    }
  }
  snprintf(key, sizeof(key), "buffer.%s.point", b->name);
  result_diff(res, key, val_int(old_point), val_int((long)b->point));
  snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
  result_diff(res, key, val_int(old_mark), val_int((long)b->mark));
}

static void kill_ring_trim(SliceCore *core)
{
  while (core->nkill > SLICE_KILL_RING_MAX_ENTRIES) {
    int drop = core->nkill - 1;

    if (core->kill_bytes >= core->kill_ring[drop].len)
      core->kill_bytes -= core->kill_ring[drop].len;
    else
      core->kill_bytes = 0;
    free(core->kill_ring[drop].text);
    core->kill_ring[drop].text = NULL;
    core->kill_ring[drop].len = 0;
    core->nkill--;
  }
  while (core->kill_bytes > SLICE_KILL_RING_MAX_BYTES && core->nkill > 1) {
    int drop = core->nkill - 1;

    if (core->kill_bytes >= core->kill_ring[drop].len)
      core->kill_bytes -= core->kill_ring[drop].len;
    else
      core->kill_bytes = 0;
    free(core->kill_ring[drop].text);
    core->kill_ring[drop].text = NULL;
    core->kill_ring[drop].len = 0;
    core->nkill--;
  }
}

static int kill_ring_add(SliceCore *core, const char *text, size_t len,
                         int coalesce)
{
  int i;

  if (len == 0)
    return 1;
  if (len > SLICE_KILL_RING_MAX_ENTRY_BYTES)
    return 0;
  if (coalesce && core->last_kill_line && core->nkill > 0 &&
      core->kill_ring[0].len + len <= SLICE_KILL_RING_MAX_ENTRY_BYTES) {
    char *joined = xmalloc(core->kill_ring[0].len + len + 1);

    memcpy(joined, core->kill_ring[0].text, core->kill_ring[0].len);
    memcpy(joined + core->kill_ring[0].len, text, len);
    joined[core->kill_ring[0].len + len] = '\0';
    free(core->kill_ring[0].text);
    core->kill_ring[0].text = joined;
    core->kill_ring[0].len += len;
    core->kill_bytes += len;
    kill_ring_trim(core);
    return 1;
  }
  if (core->nkill >= SLICE_KILL_RING_MAX_ENTRIES) {
    int drop = core->nkill - 1;

    if (core->kill_bytes >= core->kill_ring[drop].len)
      core->kill_bytes -= core->kill_ring[drop].len;
    else
      core->kill_bytes = 0;
    free(core->kill_ring[drop].text);
    core->nkill--;
  }
  for (i = core->nkill; i > 0; i--)
    core->kill_ring[i] = core->kill_ring[i - 1];
  core->kill_ring[0].text = xmalloc(len + 1);
  memcpy(core->kill_ring[0].text, text, len);
  core->kill_ring[0].text[len] = '\0';
  core->kill_ring[0].len = len;
  core->nkill++;
  core->kill_bytes += len;
  kill_ring_trim(core);
  return 1;
}

static KillEntry *kill_ring_head(SliceCore *core)
{
  if (core->nkill <= 0) {
    static KillEntry empty;

    empty.text = NULL;
    empty.len = 0;
    return &empty;
  }
  return &core->kill_ring[0];
}

static KillEntry *kill_ring_roll(SliceCore *core)
{
  KillEntry first;

  if (core->nkill <= 1)
    return kill_ring_head(core);
  first = core->kill_ring[0];
  memmove(&core->kill_ring[0], &core->kill_ring[1],
          (size_t)(core->nkill - 1) * sizeof(KillEntry));
  core->kill_ring[core->nkill - 1] = first;
  return &core->kill_ring[0];
}

static int copy_region_core(SliceCore *core, int want_cut, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t lo, hi, len;

  if (b == NULL)
    return 0;
  if (!b->has_mark) {
    echo_set(core, "Set a mark first", res);
    return 1;
  }
  lo = b->mark < b->point ? b->mark : b->point;
  hi = b->mark > b->point ? b->mark : b->point;
  if (hi > b->len)
    hi = b->len;
  if (lo > hi)
    lo = hi;
  len = hi - lo;
  if (len > SLICE_KILL_RING_MAX_ENTRY_BYTES) {
    fail_result(res, "region too large for kill ring");
    return 0;
  }
  if (len > 0 && !kill_ring_add(core, b->text + lo, len, 0)) {
    fail_result(res, "region too large for kill ring");
    return 0;
  }
  if (want_cut) {
    size_t old_has = (size_t)b->has_mark;
    size_t old_mark = b->mark;

    if (hi > lo)
      delete_range(core, lo, hi, res);
    b->mark_active = 0;
    if (old_has) {
      char key[192];
      SliceEffect *e;

      b->has_mark = 0;
      b->mark = 0;
      snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
      result_diff(res, key, val_int((long)old_mark), val_atom("nil"));
      e = add_effect(res, "unset-mark");
      if (e != NULL) {
        effect_arg(e, val_string(b->name));
        effect_arg(e, val_int((long)old_mark));
      }
    }
  }
  else {
    SliceEffect *e;

    b->mark_active = 0;
    e = add_effect(res, "copy");
    if (e != NULL) {
      effect_arg(e, val_string(b->name));
      effect_arg(e, val_int((long)lo));
      effect_arg(e, val_int((long)hi));
    }
  }
  core->last_kill_line = 0;
  core->last_yank = 0;
  return 1;
}

static void insert_yank_text(SliceCore *core, Buffer *b, const char *text,
                             size_t len, SliceResult *res)
{
  size_t old_point = b->point;
  int old_has_mark = b->has_mark;
  size_t old_mark = b->mark;
  char key[192];

  insert_text_core(core, text, res);
  b->has_mark = 1;
  b->mark = old_point;
  b->mark_active = 0;
  snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
  if (old_has_mark)
    result_diff(res, key, val_int((long)old_mark), val_int((long)old_point));
  else
    result_diff(res, key, val_atom("nil"), val_int((long)old_point));
  (void)len;
}

static int yank_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  KillEntry *head;

  if (b == NULL)
    return 0;
  set_command(res, "yank");
  head = kill_ring_head(core);
  if (head->text == NULL || head->len == 0) {
    echo_set(core, "Kill ring empty", res);
    return 1;
  }
  insert_yank_text(core, b, head->text, head->len, res);
  {
    SliceEffect *e = add_effect(res, "yank");

    if (e != NULL) {
      effect_arg(e, val_string(b->name));
      effect_arg(e, val_int((long)(b->point - head->len)));
      effect_arg(e, val_int((long)head->len));
    }
  }
  core->last_yank = 1;
  core->last_kill_line = 0;
  return 1;
}

static int yank_roll_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  KillEntry *head;

  if (!core->last_yank)
    return yank_core(core, res);
  if (b == NULL)
    return 0;
  set_command(res, "yank-roll");
  head = kill_ring_roll(core);
  if (head->text == NULL || head->len == 0) {
    echo_set(core, "Kill ring empty", res);
    return 1;
  }
  if (!b->has_mark || b->mark == b->point) {
    insert_yank_text(core, b, head->text, head->len, res);
  }
  else {
    size_t lo = b->mark < b->point ? b->mark : b->point;
    size_t hi = b->mark > b->point ? b->mark : b->point;
    size_t old_len = b->len;
    size_t new_len;
    char *oldtext;
    char *next;
    size_t oldp = b->point;
    int oldmod = b->modified;
    int old_has_mark = b->has_mark;
    size_t old_mark = b->mark;
    char key[192];
    SliceEffect *e;

    if (hi > old_len)
      hi = old_len;
    if (lo > hi)
      lo = hi;
    new_len = old_len - (hi - lo) + head->len;
    oldtext = xmalloc(old_len + 1);
    memcpy(oldtext, b->text, old_len + 1);
    next = xmalloc(new_len + 1);
    memcpy(next, b->text, lo);
    memcpy(next + lo, head->text, head->len);
    memcpy(next + lo + head->len, b->text + hi, old_len - hi);
    next[new_len] = '\0';
    if (strcmp(next, oldtext) == 0) {
      free(oldtext);
      free(next);
      core->last_yank = 1;
      core->last_kill_line = 0;
      return 1;
    }
    push_undo(b);
    set_buffer_text(b, next, new_len);
    b->point = lo + head->len;
    b->has_mark = 1;
    b->mark = lo;
    b->mark_active = 0;
    b->modified = 1;
    e = add_effect(res, "yank-roll");
    if (e != NULL) {
      effect_arg(e, val_string(b->name));
      effect_arg(e, val_int((long)lo));
      effect_arg(e, val_int((long)hi));
    }
    snprintf(key, sizeof(key), "buffer.%s.text", b->name);
    result_diff(res, key, val_string(oldtext), val_string(b->text));
    snprintf(key, sizeof(key), "buffer.%s.point", b->name);
    result_diff(res, key, val_int((long)oldp), val_int((long)b->point));
    snprintf(key, sizeof(key), "buffer.%s.modified", b->name);
    result_diff(res, key, val_int(oldmod), val_int(1));
    snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
    if (old_has_mark)
      result_diff(res, key, val_int((long)old_mark), val_int((long)b->mark));
    else
      result_diff(res, key, val_atom("nil"), val_int((long)b->mark));
    free(oldtext);
    free(next);
  }
  core->last_yank = 1;
  core->last_kill_line = 0;
  return 1;
}

/* ------------------------------------------------------------------------- */
/* Newline / indentation / JsDoc continuation / self-insert parity
 *
 * Bounded language-agnostic heuristic matching the Go core: plain files copy
 * the current line's leading whitespace; brace-language files copy it, align
 * leading closing delimiters with the matching opener's line, add one unit
 * per unclosed opener before the break, and use the innermost opener context
 * on whitespace-only lines. Strings/comments are skipped lexically; regex
 * literals, template ${} interpolation, and full grammar indentation are not
 * parsed. */

typedef size_t (*EditMapMarkFn)(size_t off, const void *ctx);

typedef struct {
  char *s;
  size_t len;
  size_t cap;
} EditStr;

static void edit_str_init(EditStr *b)
{
  b->s = NULL;
  b->len = 0;
  b->cap = 0;
}

static void edit_str_reserve(EditStr *b, size_t need)
{
  size_t cap;

  if (need + 1 <= b->cap)
    return;
  cap = b->cap ? b->cap : 32;
  while (cap < need + 1)
    cap *= 2;
  b->s = xrealloc(b->s, cap);
  b->cap = cap;
}

static void edit_str_set(EditStr *b, const char *s, size_t len)
{
  edit_str_reserve(b, len);
  if (len > 0 && s != NULL)
    memcpy(b->s, s, len);
  b->len = len;
  if (b->s != NULL)
    b->s[len] = '\0';
}

static void edit_str_append(EditStr *b, const char *s, size_t len)
{
  edit_str_reserve(b, b->len + len);
  if (len > 0 && s != NULL)
    memcpy(b->s + b->len, s, len);
  b->len += len;
  b->s[b->len] = '\0';
}

static char *edit_str_take(EditStr *b)
{
  char *out;

  if (b->s == NULL)
    return xstrdup("");
  out = b->s;
  b->s = NULL;
  b->len = 0;
  b->cap = 0;
  return out;
}

static void edit_str_free(EditStr *b)
{
  free(b->s);
  b->s = NULL;
  b->len = 0;
  b->cap = 0;
}

static char *edit_xstrndup(const char *s, size_t n)
{
  char *p = xmalloc(n + 1);

  if (n > 0 && s != NULL)
    memcpy(p, s, n);
  p[n] = '\0';
  return p;
}

static size_t edit_map_offset(size_t off, size_t start, size_t end,
                              size_t repl_len)
{
  size_t rel;

  if (off <= start)
    return off;
  if (off >= end)
    return off + repl_len - (end - start);
  rel = off - start;
  if (rel > repl_len)
    rel = repl_len;
  return start + rel;
}

static size_t edit_map_single_fn(size_t off, const void *ctx)
{
  const size_t *v = (const size_t *)ctx;

  return edit_map_offset(off, v[0], v[1], v[2]);
}

typedef struct {
  size_t start;
  size_t end;
  size_t repl_len;
  size_t new_point;
  int collapse_empty_mark;
} EditNewlineMap;

static size_t edit_newline_map_fn(size_t off, const void *ctx)
{
  const EditNewlineMap *m = (const EditNewlineMap *)ctx;

  if (m->collapse_empty_mark)
    return m->new_point;
  return edit_map_offset(off, m->start, m->end, m->repl_len);
}

typedef struct {
  size_t lo;
  size_t hi;
  size_t ins_len;
  size_t line_start;
  size_t lead_len;
  size_t desired_len;
  size_t new_point;
  int sel;
} EditSelfMap;

static size_t edit_self_map_fn(size_t off, const void *ctx)
{
  const EditSelfMap *m = (const EditSelfMap *)ctx;
  size_t mid = edit_map_offset(off, m->lo, m->hi, m->ins_len);

  if (m->sel)
    return m->new_point;
  return edit_map_offset(mid, m->line_start, m->line_start + m->lead_len,
                         m->desired_len);
}

static void edit_line_bounds_at(const char *text, size_t len, size_t pos,
                                size_t *out_start, size_t *out_content_end,
                                size_t *out_raw_end)
{
  size_t start;
  size_t raw_end;
  size_t content_end;

  if (pos > len)
    pos = len;
  start = pos;
  while (start > 0 && text[start - 1] != '\n')
    start--;
  raw_end = start;
  while (raw_end < len && text[raw_end] != '\n')
    raw_end++;
  content_end = raw_end;
  if (content_end > start && text[content_end - 1] == '\r')
    content_end--;
  *out_start = start;
  *out_content_end = content_end;
  *out_raw_end = raw_end;
}

static const char *edit_line_break_at(const char *text, size_t len,
                                      size_t content_end, size_t raw_end,
                                      size_t *out_len)
{
  size_t i;

  if (raw_end > content_end && content_end < len &&
      text[content_end] == '\r') {
    *out_len = 2;
    return "\r\n";
  }
  if (raw_end > content_end && content_end < len &&
      text[content_end] == '\n') {
    *out_len = 1;
    return "\n";
  }
  for (i = 0; i + 1 < len; i++) {
    if (text[i] == '\r' && text[i + 1] == '\n') {
      *out_len = 2;
      return "\r\n";
    }
  }
  *out_len = 1;
  return "\n";
}

static size_t edit_leading_ws_len(const char *s, size_t len)
{
  size_t i = 0;

  while (i < len && (s[i] == ' ' || s[i] == '\t'))
    i++;
  return i;
}

static int edit_is_space_char(unsigned char c)
{
  return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' ||
         c == '\f';
}

static int edit_is_blank_bytes(const char *s, size_t len)
{
  size_t i;

  for (i = 0; i < len; i++)
    if (!edit_is_space_char((unsigned char)s[i]))
      return 0;
  return 1;
}

static void edit_trim_range(const char *s, size_t len, size_t *out_start,
                            size_t *out_len)
{
  size_t a = 0;
  size_t b = len;

  while (a < b && edit_is_space_char((unsigned char)s[a]))
    a++;
  while (b > a && edit_is_space_char((unsigned char)s[b - 1]))
    b--;
  *out_start = a;
  *out_len = b - a;
}

static void edit_ext_lower(const char *name, char out[32])
{
  const char *base = name ? name : "";
  const char *dot = NULL;
  const char *p;
  size_t n = 0;

  for (p = base; *p; p++) {
    if (*p == '/') {
      base = p + 1;
      dot = NULL;
    }
    else if (*p == '.')
      dot = p;
  }
  if (dot == NULL) {
    out[0] = '\0';
    return;
  }
  for (p = dot; *p && n + 1 < 32; p++)
    out[n++] = (char)tolower((unsigned char)*p);
  out[n] = '\0';
}

static int edit_ext_in(const char *ext, const char *const *list, size_t n)
{
  size_t i;

  for (i = 0; i < n; i++)
    if (strcmp(ext, list[i]) == 0)
      return 1;
  return 0;
}

static int edit_is_js_ext(const char *e)
{
  static const char *const list[] = {
    ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts"
  };

  return edit_ext_in(e, list, sizeof(list) / sizeof(list[0]));
}

static int edit_is_css_ext(const char *e)
{
  static const char *const list[] = { ".css", ".scss", ".sass", ".less" };

  return edit_ext_in(e, list, sizeof(list) / sizeof(list[0]));
}

static int edit_is_c_ext(const char *e)
{
  static const char *const list[] = {
    ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx", ".m", ".mm"
  };

  return edit_ext_in(e, list, sizeof(list) / sizeof(list[0]));
}

static int edit_is_other_block_ext(const char *e)
{
  static const char *const list[] = {
    ".go", ".java", ".rs", ".swift", ".kt", ".kts", ".cs", ".php",
    ".proto", ".dart", ".zig", ".scala"
  };

  return edit_ext_in(e, list, sizeof(list) / sizeof(list[0]));
}

static int edit_is_json_ext(const char *e)
{
  static const char *const list[] = { ".json", ".jsonc", ".json5" };

  return edit_ext_in(e, list, sizeof(list) / sizeof(list[0]));
}

static int edit_is_brace_lang(const Buffer *b)
{
  char ext[32];

  edit_ext_lower(b->name, ext);
  return edit_is_js_ext(ext) || edit_is_css_ext(ext) || edit_is_c_ext(ext) ||
         edit_is_other_block_ext(ext) || edit_is_json_ext(ext);
}

static int edit_allows_self_indent(const Buffer *b)
{
  char ext[32];

  edit_ext_lower(b->name, ext);
  return edit_is_js_ext(ext) || edit_is_css_ext(ext) || edit_is_c_ext(ext) ||
         strcmp(ext, ".go") == 0;
}

static int edit_allows_jsdoc_continue(const Buffer *b)
{
  char ext[32];

  edit_ext_lower(b->name, ext);
  return edit_is_js_ext(ext) || edit_is_css_ext(ext) || edit_is_c_ext(ext) ||
         edit_is_other_block_ext(ext);
}

typedef struct {
  char ch;
  size_t line_start;
  size_t lead_len;
} EditBraceOpen;

typedef struct {
  EditBraceOpen *items;
  size_t len;
  size_t cap;
} EditBraceStack;

static void edit_stack_push(EditBraceStack *st, char ch, size_t line_start,
                            size_t lead_len)
{
  if (st->len == st->cap) {
    st->cap = st->cap ? st->cap * 2 : 16;
    st->items = xrealloc(st->items, st->cap * sizeof(*st->items));
  }
  st->items[st->len].ch = ch;
  st->items[st->len].line_start = line_start;
  st->items[st->len].lead_len = lead_len;
  st->len++;
}

static void edit_stack_copy(EditBraceStack *dst, const EditBraceStack *src)
{
  dst->items = NULL;
  dst->len = src->len;
  dst->cap = src->len;
  if (src->len > 0) {
    dst->items = xmalloc(src->len * sizeof(*dst->items));
    memcpy(dst->items, src->items, src->len * sizeof(*dst->items));
  }
}

static void edit_stack_free(EditBraceStack *st)
{
  free(st->items);
  st->items = NULL;
  st->len = 0;
  st->cap = 0;
}

typedef struct {
  EditBraceStack stack;
  int in_line;
  int in_block;
  unsigned char quote;
  size_t line_start;
  size_t lead_len;
  int in_leading;
} EditBraceState;

static void edit_brace_reset_line(EditBraceState *st, size_t next_start)
{
  st->line_start = next_start;
  st->lead_len = 0;
  st->in_leading = 1;
}

static char edit_brace_open_for(char ch)
{
  if (ch == '}')
    return '{';
  if (ch == ')')
    return '(';
  if (ch == ']')
    return '[';
  return 0;
}

static void edit_brace_feed(EditBraceState *st, const char *text, size_t start,
                            size_t end)
{
  size_t i;

  for (i = start; i < end; i++) {
    char c = text[i];

    if (st->in_line) {
      if (c == '\n') {
        st->in_line = 0;
        edit_brace_reset_line(st, i + 1);
      }
      continue;
    }
    if (st->in_block) {
      if (c == '*' && i + 1 < end && text[i + 1] == '/') {
        st->in_block = 0;
        i++;
        continue;
      }
      if (c == '\n')
        edit_brace_reset_line(st, i + 1);
      continue;
    }
    if (st->quote != 0) {
      if (c == '\\') {
        if (i + 1 < end) {
          i++;
          if (text[i] == '\n')
            edit_brace_reset_line(st, i + 1);
        }
        continue;
      }
      if ((unsigned char)c == st->quote) {
        st->quote = 0;
        continue;
      }
      if (c == '\n') {
        if (st->quote != '`')
          st->quote = 0;
        edit_brace_reset_line(st, i + 1);
      }
      continue;
    }
    if (c == '\n') {
      edit_brace_reset_line(st, i + 1);
      continue;
    }
    if (st->in_leading) {
      if (c == ' ' || c == '\t')
        st->lead_len++;
      else
        st->in_leading = 0;
    }
    if (c == '/' && i + 1 < end && text[i + 1] == '/') {
      st->in_line = 1;
      i++;
      continue;
    }
    if (c == '/' && i + 1 < end && text[i + 1] == '*') {
      st->in_block = 1;
      i++;
      continue;
    }
    if (c == '"' || c == '\'' || c == '`') {
      st->quote = (unsigned char)c;
      continue;
    }
    if (c == '{' || c == '(' || c == '[') {
      edit_stack_push(&st->stack, c, st->line_start, st->lead_len);
      continue;
    }
    {
      char open = edit_brace_open_for(c);

      if (open != 0 && st->stack.len > 0 &&
          st->stack.items[st->stack.len - 1].ch == open)
        st->stack.len--;
    }
  }
}

static void edit_brace_stacks(const char *text, size_t len, size_t line_start,
                              size_t cursor, EditBraceStack *line_stack,
                              EditBraceStack *cursor_stack)
{
  EditBraceState st;

  memset(&st, 0, sizeof(st));
  st.line_start = 0;
  st.lead_len = 0;
  st.in_leading = 1;
  if (line_start > len)
    line_start = len;
  if (cursor < line_start)
    cursor = line_start;
  if (cursor > len)
    cursor = len;
  edit_brace_feed(&st, text, 0, line_start);
  edit_stack_copy(line_stack, &st.stack);
  edit_brace_feed(&st, text, line_start, cursor);
  edit_stack_copy(cursor_stack, &st.stack);
  edit_stack_free(&st.stack);
}

static int edit_parse_width(const char *raw, int def, int allow_tabs,
                            int *out_width, int *out_tabs, char *err,
                            size_t errcap)
{
  int n = 0;
  const char *p;

  *out_tabs = 0;
  if (raw == NULL || raw[0] == '\0') {
    *out_width = def;
    return 1;
  }
  if (allow_tabs && (strcmp(raw, "tab") == 0 || strcmp(raw, "tabs") == 0)) {
    *out_width = def;
    *out_tabs = 1;
    return 1;
  }
  for (p = raw; *p; p++) {
    if (*p < '0' || *p > '9') {
      snprintf(err, errcap, "invalid width: %s", raw);
      return 0;
    }
    if (n <= 1000)
      n = n * 10 + (*p - '0');
  }
  if (n < 1 || n > 16) {
    snprintf(err, errcap, "width must be between 1 and 16");
    return 0;
  }
  *out_width = n;
  return 1;
}

static int edit_indent_unit(const char *const *args, int argc,
                            const char *line_leading, size_t leading_len,
                            char *unit, size_t unit_cap, char *err,
                            size_t errcap)
{
  int explicit = argc > 0 && args[0] != NULL && args[0][0] != '\0';
  int width = 2;
  int tabs = 0;
  int i;

  if (!edit_parse_width(argc > 0 ? args[0] : NULL, 2, 1, &width, &tabs,
                        err, errcap))
    return 0;
  if (tabs || (!explicit && memchr(line_leading, '\t', leading_len) != NULL)) {
    if (unit_cap < 2)
      return 0;
    unit[0] = '\t';
    unit[1] = '\0';
    return 1;
  }
  if ((size_t)width + 1 > unit_cap)
    return 0;
  for (i = 0; i < width; i++)
    unit[i] = ' ';
  unit[width] = '\0';
  return 1;
}

static char *edit_newline_indent_for(Buffer *b, const char *const *args,
                                     int argc, size_t from, char *err,
                                     size_t errcap)
{
  size_t line_start;
  size_t content_end;
  size_t raw_end;
  size_t leading_len;
  size_t line_len;
  const char *line_text;
  char unit[32];
  EditBraceStack line_stack;
  EditBraceStack cursor_stack;
  EditBraceStack temp;
  EditStr out;
  size_t i;
  long delta;

  if (from > b->len)
    from = b->len;
  edit_line_bounds_at(b->text, b->len, from, &line_start, &content_end,
                      &raw_end);
  (void)raw_end;
  line_text = b->text + line_start;
  line_len = content_end - line_start;
  leading_len = edit_leading_ws_len(line_text, line_len);
  if (!edit_indent_unit(args, argc, line_text, leading_len, unit,
                        sizeof(unit), err, errcap))
    return NULL;
  if (!edit_is_brace_lang(b))
    return edit_xstrndup(line_text, leading_len);
  edit_brace_stacks(b->text, b->len, line_start, from, &line_stack,
                    &cursor_stack);
  if (edit_is_blank_bytes(line_text, line_len)) {
    char *res;

    if (line_stack.len > 0) {
      EditBraceOpen *o = &line_stack.items[line_stack.len - 1];
      EditStr sb;

      edit_str_init(&sb);
      edit_str_append(&sb, b->text + o->line_start, o->lead_len);
      edit_str_append(&sb, unit, strlen(unit));
      res = edit_str_take(&sb);
    }
    else
      res = xstrdup("");
    edit_stack_free(&line_stack);
    edit_stack_free(&cursor_stack);
    return res;
  }
  edit_stack_copy(&temp, &line_stack);
  edit_str_init(&out);
  edit_str_append(&out, line_text, leading_len);
  i = leading_len;
  while (i < line_len) {
    size_t j = i;
    char open;

    while (j < line_len && (line_text[j] == ' ' || line_text[j] == '\t'))
      j++;
    if (j >= line_len)
      break;
    open = edit_brace_open_for(line_text[j]);
    if (open == 0)
      break;
    if (temp.len > 0 && temp.items[temp.len - 1].ch == open) {
      EditBraceOpen *o = &temp.items[temp.len - 1];

      edit_str_set(&out, b->text + o->line_start, o->lead_len);
      temp.len--;
    }
    else
      edit_str_set(&out, "", 0);
    i = j + 1;
  }
  delta = (long)cursor_stack.len - (long)temp.len;
  if (delta > EDIT_MAX_INDENT_LEVELS)
    delta = EDIT_MAX_INDENT_LEVELS;
  while (delta > 0) {
    edit_str_append(&out, unit, strlen(unit));
    delta--;
  }
  edit_stack_free(&temp);
  edit_stack_free(&line_stack);
  edit_stack_free(&cursor_stack);
  return edit_str_take(&out);
}

static char *edit_desired_line_indent(const char *text, size_t len, Buffer *b,
                                      size_t line_start, size_t content_end,
                                      const char *const *args, int argc)
{
  const char *line_text = text + line_start;
  size_t line_len = content_end - line_start;
  size_t leading_len = edit_leading_ws_len(line_text, line_len);
  char unit[32];
  char err[160];
  EditBraceStack line_stack;
  EditBraceStack cursor_stack;
  EditBraceStack temp;
  EditStr out;
  size_t i;
  int consumed = 0;

  if (!edit_is_brace_lang(b))
    return edit_xstrndup(line_text, leading_len);
  if (!edit_indent_unit(args, argc, line_text, leading_len, unit,
                        sizeof(unit), err, sizeof(err)))
    return edit_xstrndup(line_text, leading_len);
  (void)unit;
  edit_brace_stacks(text, len, line_start, line_start, &line_stack,
                    &cursor_stack);
  edit_stack_copy(&temp, &line_stack);
  edit_str_init(&out);
  edit_str_append(&out, line_text, leading_len);
  i = leading_len;
  while (i < line_len) {
    size_t j = i;
    char open;

    while (j < line_len && (line_text[j] == ' ' || line_text[j] == '\t'))
      j++;
    if (j >= line_len)
      break;
    open = edit_brace_open_for(line_text[j]);
    if (open == 0)
      break;
    if (temp.len > 0 && temp.items[temp.len - 1].ch == open) {
      EditBraceOpen *o = &temp.items[temp.len - 1];

      edit_str_set(&out, text + o->line_start, o->lead_len);
      temp.len--;
    }
    else
      edit_str_set(&out, "", 0);
    consumed = 1;
    i = j + 1;
  }
  edit_stack_free(&temp);
  edit_stack_free(&line_stack);
  edit_stack_free(&cursor_stack);
  if (!consumed) {
    edit_str_free(&out);
    return edit_xstrndup(line_text, leading_len);
  }
  return edit_str_take(&out);
}

static void edit_active_selection(const Buffer *b, size_t *lo, size_t *hi,
                                  int *sel)
{
  size_t a;
  size_t c;

  if (b != NULL && b->has_mark && b->mark_active && b->mark != b->point) {
    a = b->mark < b->point ? b->mark : b->point;
    c = b->mark > b->point ? b->mark : b->point;
    if (c > b->len)
      c = b->len;
    if (a > c)
      a = c;
    *lo = a;
    *hi = c;
    *sel = 1;
    return;
  }
  a = b != NULL ? b->point : 0;
  if (b != NULL && a > b->len)
    a = b->len;
  *lo = a;
  *hi = a;
  *sel = 0;
}

static int replace_range_mapped_core(SliceCore *core, Buffer *b, size_t start,
                                     size_t end, const char *repl,
                                     size_t repl_len, size_t new_point,
                                     EditMapMarkFn map_mark,
                                     const void *map_ctx, SliceResult *res)
{
  size_t old_len;
  size_t next_len;
  char *next;
  char *oldtext;
  size_t old_point;
  int old_mod;
  int old_has_mark;
  size_t old_mark;
  SliceEffect *e;
  char key[192];

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  old_len = b->len;
  if (start > old_len)
    start = old_len;
  if (end > old_len)
    end = old_len;
  if (start > end) {
    size_t t = start;

    start = end;
    end = t;
  }
  if (repl == NULL) {
    repl = "";
    repl_len = 0;
  }
  next_len = old_len - (end - start) + repl_len;
  if (next_len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  next = xmalloc(next_len + 1);
  if (start > 0)
    memcpy(next, b->text, start);
  if (repl_len > 0)
    memcpy(next + start, repl, repl_len);
  if (old_len > end)
    memcpy(next + start + repl_len, b->text + end, old_len - end);
  next[next_len] = '\0';
  oldtext = xmalloc(old_len + 1);
  memcpy(oldtext, b->text, old_len + 1);
  if (new_point > next_len)
    new_point = next_len;
  if (old_len == next_len &&
      (old_len == 0 || memcmp(oldtext, next, old_len) == 0)) {
    if (new_point != b->point)
      move_to(core, new_point, res);
    free(next);
    free(oldtext);
    return 1;
  }
  old_point = b->point;
  old_mod = b->modified;
  old_has_mark = b->has_mark;
  old_mark = b->mark;
  push_undo(b);
  set_buffer_text(b, next, next_len);
  b->point = new_point;
  b->modified = 1;
  if (old_has_mark && map_mark != NULL) {
    size_t nm = map_mark(old_mark, map_ctx);

    if (nm > b->len)
      nm = b->len;
    b->mark = nm;
  }
  e = add_effect(res, "replace");
  if (e != NULL) {
    effect_arg(e, val_string(b->name));
    effect_arg(e, val_int((long)start));
    effect_arg(e, val_int((long)end));
  }
  snprintf(key, sizeof(key), "buffer.%s.text", b->name);
  result_diff(res, key, val_string(oldtext), val_string(b->text));
  snprintf(key, sizeof(key), "buffer.%s.point", b->name);
  result_diff(res, key, val_int((long)old_point), val_int((long)b->point));
  snprintf(key, sizeof(key), "buffer.%s.modified", b->name);
  result_diff(res, key, val_int(old_mod), val_int(1));
  if (old_has_mark && old_mark != b->mark) {
    snprintf(key, sizeof(key), "buffer.%s.mark", b->name);
    result_diff(res, key, val_int((long)old_mark), val_int((long)b->mark));
  }
  (void)core;
  free(next);
  free(oldtext);
  return 1;
}

static int edit_replace_active_selection(SliceCore *core, SliceResult *res,
                                         Buffer *b, const char *text,
                                         size_t text_len)
{
  size_t lo;
  size_t hi;
  int sel;
  size_t ctx[3];
  size_t next_len;

  edit_active_selection(b, &lo, &hi, &sel);
  next_len = b->len - (hi - lo) + text_len;
  if (next_len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  if (lo > b->len) {
    fail_result(res, "internal offset error");
    return 0;
  }
  if (sel) {
    EditNewlineMap map;

    map.start = lo;
    map.end = hi;
    map.repl_len = text_len;
    map.new_point = lo + text_len;
    map.collapse_empty_mark = 1;
    return replace_range_mapped_core(core, b, lo, hi, text, text_len,
                                     map.new_point, edit_newline_map_fn, &map,
                                     res);
  }
  ctx[0] = lo;
  ctx[1] = hi;
  ctx[2] = text_len;
  return replace_range_mapped_core(core, b, lo, hi, text, text_len,
                                   lo + text_len, edit_map_single_fn, ctx,
                                   res);
}

/* ------------------------------------------------------------------------- */
/* Electron-Bred convenience edit keys/commands (todo 087 prompt editors).
 *
 * These mirror logic-go editkeys.go so prompt editors driven by this core
 * share the ordinary editor command semantics: word motion/deletion, case and
 * transpose, cut-line kill-ring coalescing, mark exchange/toggle, and
 * quoted/undo/yank compatibility. */

static size_t edit_decode_utf8_at(const char *s, size_t len, size_t pos,
                                  unsigned int *out)
{
  const unsigned char *p = (const unsigned char *)s;
  unsigned char c;
  unsigned int cp;
  size_t need;
  size_t i;

  if (pos >= len) {
    if (out)
      *out = 0;
    return 0;
  }
  c = p[pos];
  if (c < 0x80) {
    if (out)
      *out = c;
    return 1;
  }
  if (c >= 0xc2 && c <= 0xdf) {
    need = 2;
    cp = c & 0x1f;
  }
  else if (c >= 0xe0 && c <= 0xef) {
    need = 3;
    cp = c & 0x0f;
  }
  else if (c >= 0xf0 && c <= 0xf4) {
    need = 4;
    cp = c & 0x07;
  }
  else {
    if (out)
      *out = c;
    return 1;
  }
  if (pos + need > len) {
    if (out)
      *out = c;
    return 1;
  }
  for (i = 1; i < need; i++) {
    if ((p[pos + i] & 0xc0) != 0x80) {
      if (out)
        *out = c;
      return 1;
    }
    cp = (cp << 6) | (p[pos + i] & 0x3f);
  }
  if (out)
    *out = cp;
  return need;
}

static size_t overwrite_consume_end(const char *text, size_t len, size_t pos,
                                    const char *typed, size_t typed_len)
{
  size_t cur = pos > len ? len : pos;
  size_t i = 0;

  while (i < typed_len) {
    unsigned int cp = 0;
    size_t sz = edit_decode_utf8_at(typed, typed_len, i, &cp);

    if (sz == 0)
      break;
    if (cp != '\r' && cp != '\n') {
      size_t line_start;
      size_t content_end;
      size_t raw_end;

      edit_line_bounds_at(text, len, cur, &line_start, &content_end, &raw_end);
      (void)line_start;
      (void)raw_end;
      if (cur < content_end) {
        size_t next = utf8_next_pos(text, len, cur);

        if (next > content_end)
          next = content_end;
        if (next <= cur)
          next = cur + 1;
        if (next > content_end)
          next = content_end;
        cur = next;
      }
    }
    i += sz;
  }
  return cur;
}

static size_t edit_collapse_map_fn(size_t off, const void *ctx)
{
  (void)off;
  return *(const size_t *)ctx;
}

/* Overwrite typed insertion: active selection is replaced when overwrite is
 * active; overwrite consumes one logical UTF-8 character per typed non-newline
 * character and falls back to insertion at EOL. One undo step/replace diff. */
static int insert_text_overwrite_core(SliceCore *core, Buffer *b,
                                      const char *text, size_t text_len,
                                      SliceResult *res)
{
  size_t lo;
  size_t hi;
  int sel;
  size_t start;
  size_t end;
  size_t new_point;
  size_t ctx[3];

  edit_active_selection(b, &lo, &hi, &sel);
  if (sel) {
    new_point = lo + text_len;
    return replace_range_mapped_core(core, b, lo, hi, text, text_len,
                                     new_point, edit_collapse_map_fn,
                                     &new_point, res);
  }
  start = b->point > b->len ? b->len : b->point;
  end = overwrite_consume_end(b->text, b->len, start, text, text_len);
  new_point = start + text_len;
  ctx[0] = start;
  ctx[1] = end;
  ctx[2] = text_len;
  return replace_range_mapped_core(core, b, start, end, text, text_len,
                                   new_point, edit_map_single_fn, ctx, res);
}

static int edit_is_space_cp(unsigned int cp)
{
  if (cp == ' ' || cp == '\t' || cp == '\n' || cp == '\r' || cp == '\v' ||
      cp == '\f')
    return 1;
  if (cp == 0x85 || cp == 0xa0 || cp == 0x1680)
    return 1;
  if (cp >= 0x2000 && cp <= 0x200a)
    return 1;
  if (cp == 0x2028 || cp == 0x2029 || cp == 0x202f || cp == 0x205f ||
      cp == 0x3000)
    return 1;
  return 0;
}

/* Word motion follows Electron's [\p{L}\p{N}_$]+ token class; non-ASCII
 * code points are treated as word runes (the core has no Unicode tables). */
static int edit_is_word_cp(unsigned int cp)
{
  if (cp == '_' || cp == '$')
    return 1;
  if (cp < 0x80)
    return isalnum((int)cp) ? 1 : 0;
  return edit_is_space_cp(cp) ? 0 : 1;
}

static size_t edit_word_forward_pos(const char *s, size_t len, size_t pos)
{
  size_t i;

  if (pos > len)
    pos = len;
  i = pos;
  while (i < len) {
    unsigned int cp = 0;
    size_t sz = edit_decode_utf8_at(s, len, i, &cp);

    if (sz == 0)
      break;
    if (edit_is_word_cp(cp)) {
      size_t j = i;

      while (j < len) {
        unsigned int cp2 = 0;
        size_t s2 = edit_decode_utf8_at(s, len, j, &cp2);

        if (s2 == 0 || !edit_is_word_cp(cp2))
          break;
        j += s2;
      }
      return j;
    }
    i += sz;
  }
  return pos;
}

static size_t edit_word_backward_pos(const char *s, size_t len, size_t pos)
{
  size_t i;

  if (pos > len)
    pos = len;
  i = pos;
  while (i > 0) {
    size_t prev = utf8_prev_pos(s, i);
    unsigned int cp = 0;
    size_t sz = edit_decode_utf8_at(s, len, prev, &cp);

    if (sz > 0 && edit_is_word_cp(cp)) {
      size_t j = prev;

      while (j > 0) {
        size_t p2 = utf8_prev_pos(s, j);
        unsigned int cp2 = 0;

        edit_decode_utf8_at(s, len, p2, &cp2);
        if (!edit_is_word_cp(cp2))
          break;
        j = p2;
      }
      return j;
    }
    i = prev;
  }
  return pos;
}

static int edit_word_forward_range(const char *s, size_t len, size_t pos,
                                   size_t *out_start, size_t *out_end)
{
  size_t i;

  if (pos > len)
    pos = len;
  for (i = pos; i < len;) {
    unsigned int cp = 0;
    size_t sz = edit_decode_utf8_at(s, len, i, &cp);

    if (sz == 0)
      break;
    if (edit_is_word_cp(cp)) {
      size_t start = i;
      size_t j = i + sz;

      while (j < len) {
        unsigned int cp2 = 0;
        size_t s2 = edit_decode_utf8_at(s, len, j, &cp2);

        if (s2 == 0 || !edit_is_word_cp(cp2))
          break;
        j += s2;
      }
      *out_start = start;
      *out_end = j;
      return 1;
    }
    i += sz;
  }
  return 0;
}

static int edit_word_backward_range(const char *s, size_t len, size_t pos,
                                    size_t *out_start, size_t *out_end)
{
  size_t i;

  if (pos > len)
    pos = len;
  for (i = pos; i > 0;) {
    size_t prev = utf8_prev_pos(s, i);
    unsigned int cp = 0;
    size_t sz = edit_decode_utf8_at(s, len, prev, &cp);

    if (sz > 0 && edit_is_word_cp(cp)) {
      size_t end = i;
      size_t j = prev;

      while (j > 0) {
        size_t p2 = utf8_prev_pos(s, j);
        unsigned int cp2 = 0;

        edit_decode_utf8_at(s, len, p2, &cp2);
        if (!edit_is_word_cp(cp2))
          break;
        j = p2;
      }
      *out_start = j;
      *out_end = end;
      return 1;
    }
    i = prev;
  }
  return 0;
}

static int edit_group_cat(unsigned int cp)
{
  if (edit_is_space_cp(cp))
    return 1;
  if (cp == '_')
    return 0;
  if (cp < 0x80)
    return isalnum((int)cp) ? 0 : 2;
  return 0;
}

static size_t edit_group_forward_end(const char *s, size_t len, size_t pos)
{
  unsigned int cp = 0;
  size_t sz;
  size_t i;
  int cat;

  if (pos >= len)
    return pos;
  sz = edit_decode_utf8_at(s, len, pos, &cp);
  if (sz == 0)
    return pos;
  cat = edit_group_cat(cp);
  i = pos + sz;
  if (cat == 1) {
    while (i < len) {
      unsigned int r2 = 0;
      size_t s2 = edit_decode_utf8_at(s, len, i, &r2);

      if (s2 == 0 || edit_group_cat(r2) != 1)
        break;
      i += s2;
    }
    if (i >= len)
      return i;
    sz = edit_decode_utf8_at(s, len, i, &cp);
    cat = edit_group_cat(cp);
    i += sz;
  }
  while (i < len) {
    unsigned int r2 = 0;
    size_t s2 = edit_decode_utf8_at(s, len, i, &r2);

    if (s2 == 0 || edit_group_cat(r2) != cat)
      break;
    i += s2;
  }
  return i;
}

/* ASCII case mapping; non-ASCII bytes are preserved. */
static char *edit_case_transform(const char *s, size_t len, int mode,
                                 size_t *out_len)
{
  char *out = xmalloc(len + 1);
  size_t i;
  int first_seen = 0;

  for (i = 0; i < len;) {
    unsigned char c = (unsigned char)s[i];
    unsigned int cp = 0;
    size_t sz = edit_decode_utf8_at(s, len, i, &cp);

    if (sz == 0)
      sz = 1;
    if (sz == 1 && c < 0x80 && isalpha((int)c)) {
      if (mode == 0) {
        if (!first_seen || i > 0) {
          /* Capitalize the first word rune, lowercase the rest. */
          if (!first_seen && edit_is_word_cp(cp)) {
            out[i] = (char)toupper((int)c);
            first_seen = 1;
          }
          else if (first_seen) {
            out[i] = (char)tolower((int)c);
          }
          else {
            out[i] = s[i];
          }
        }
        else {
          out[i] = (char)toupper((int)c);
        }
      }
      else if (mode == 2) {
        out[i] = (char)toupper((int)c);
      }
      else {
        out[i] = (char)tolower((int)c);
      }
      i++;
    }
    else {
      if (sz == 1 && edit_is_word_cp(cp) && !first_seen)
        first_seen = 1;
      memcpy(out + i, s + i, sz);
      i += sz;
    }
  }
  out[len] = '\0';
  if (out_len)
    *out_len = len;
  return out;
}

typedef struct {
  size_t start;
  size_t end;
  size_t repl_len;
} EditReplaceMap;

static size_t edit_delete_map_fn(size_t off, const void *ctx)
{
  const EditReplaceMap *m = (const EditReplaceMap *)ctx;

  if (off <= m->start)
    return off;
  if (off >= m->end)
    return off - (m->end - m->start);
  return m->start;
}

static size_t edit_replace_map_fn(size_t off, const void *ctx)
{
  const EditReplaceMap *m = (const EditReplaceMap *)ctx;

  return edit_map_offset(off, m->start, m->end, m->repl_len);
}

static int edit_delete_word_core(SliceCore *core, int forward, int count,
                                 SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t point;
  size_t start;
  size_t end;
  size_t removed_len;
  const char *removed;
  EditReplaceMap map;
  int i;

  if (b == NULL)
    return 0;
  if (count < 1)
    count = 1;
  if (count > 4096)
    count = 4096;
  point = b->point > b->len ? b->len : b->point;
  start = point;
  end = point;
  if (forward) {
    size_t pos = point;
    for (i = 0; i < count; i++) {
      size_t next = edit_word_forward_pos(b->text, b->len, pos);
      if (next == pos)
        break;
      pos = next;
    }
    end = pos;
  } else {
    size_t pos = point;
    for (i = 0; i < count; i++) {
      size_t prev = edit_word_backward_pos(b->text, b->len, pos);
      if (prev == pos)
        break;
      pos = prev;
    }
    start = pos;
  }
  if (end <= start)
    return 1;
  removed_len = end - start;
  removed = b->text + start;
  if (removed_len > SLICE_KILL_RING_MAX_ENTRY_BYTES) {
    fail_result(res, "word too large for kill ring");
    return 0;
  }
  if (!kill_ring_add(core, removed, removed_len, 0)) {
    fail_result(res, "word too large for kill ring");
    return 0;
  }
  map.start = start;
  map.end = end;
  map.repl_len = 0;
  if (!replace_range_mapped_core(core, b, start, end, "", 0, start,
                                 edit_delete_map_fn, &map, res))
    return 0;
  core->last_kill_line = 0;
  core->last_yank = 0;
  return 1;
}

static int edit_case_word_core(SliceCore *core, int mode, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t point;
  size_t end;
  size_t orig_len;
  char *next;
  size_t next_len;
  EditReplaceMap map;

  if (b == NULL)
    return 0;
  point = b->point > b->len ? b->len : b->point;
  end = edit_group_forward_end(b->text, b->len, point);
  if (end <= point)
    return 1;
  orig_len = end - point;
  next = edit_case_transform(b->text + point, orig_len, mode, &next_len);
  if (next_len == orig_len &&
      memcmp(next, b->text + point, orig_len) == 0) {
    free(next);
    if (end != b->point)
      move_to(core, end, res);
    return 1;
  }
  map.start = point;
  map.end = end;
  map.repl_len = next_len;
  if (!replace_range_mapped_core(core, b, point, end, next, next_len,
                                 point + next_len, edit_replace_map_fn, &map,
                                 res)) {
    free(next);
    return 0;
  }
  free(next);
  return 1;
}

typedef struct {
  size_t r2_start;
  size_t r2_end;
  size_t r1_start;
  size_t r1_end;
  size_t t1_len;
  size_t t2_len;
  size_t middle_len;
} EditTransposeWordsMap;

static size_t edit_transpose_words_map_fn(size_t off, const void *ctx)
{
  const EditTransposeWordsMap *m = (const EditTransposeWordsMap *)ctx;

  if (off <= m->r2_start)
    return off;
  if (off >= m->r1_end)
    return off;
  if (off <= m->r2_end) {
    size_t rel = off - m->r2_start;

    if (rel > m->t1_len)
      rel = m->t1_len;
    return m->r2_start + rel;
  }
  if (off < m->r1_start)
    return off + m->t1_len - m->t2_len;
  {
    size_t r1_new = m->r2_start + m->t1_len + m->middle_len;
    size_t rel = off - m->r1_start;

    if (rel > m->t2_len)
      rel = m->t2_len;
    return r1_new + rel;
  }
}

static int edit_transpose_words_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t point;
  size_t r1_start = 0, r1_end = 0, r2_start = 0, r2_end = 0;
  size_t t1_len, t2_len, middle_len, repl_len;
  size_t base_point;
  size_t next_len;
  char *repl;
  char *next;
  size_t final_point;
  EditTransposeWordsMap map;

  if (b == NULL)
    return 0;
  point = b->point > b->len ? b->len : b->point;
  if (!edit_word_forward_range(b->text, b->len, point, &r1_start, &r1_end) ||
      !edit_word_backward_range(b->text, b->len, point, &r2_start, &r2_end) ||
      r1_end <= r1_start || r2_end <= r2_start)
    return 1;
  t1_len = r1_end - r1_start;
  t2_len = r2_end - r2_start;
  middle_len = r1_start - r2_end;
  repl_len = t1_len + middle_len + t2_len;
  repl = xmalloc(repl_len + 1);
  memcpy(repl, b->text + r1_start, t1_len);
  memcpy(repl + t1_len, b->text + r2_end, middle_len);
  memcpy(repl + t1_len + middle_len, b->text + r2_start, t2_len);
  repl[repl_len] = '\0';
  next_len = b->len - (r1_end - r2_start) + repl_len;
  next = xmalloc(next_len + 1);
  memcpy(next, b->text, r2_start);
  memcpy(next + r2_start, repl, repl_len);
  memcpy(next + r2_start + repl_len, b->text + r1_end,
         b->len - r1_end);
  next[next_len] = '\0';
  base_point = r2_start + t1_len;
  final_point = edit_word_forward_pos(next, next_len, base_point);
  if (strcmp(next, b->text) == 0) {
    free(repl);
    free(next);
    if (final_point != b->point)
      move_to(core, final_point, res);
    return 1;
  }
  map.r2_start = r2_start;
  map.r2_end = r2_end;
  map.r1_start = r1_start;
  map.r1_end = r1_end;
  map.t1_len = t1_len;
  map.t2_len = t2_len;
  map.middle_len = middle_len;
  {
    int ok = replace_range_mapped_core(core, b, r2_start, r1_end, repl,
                                       repl_len, final_point,
                                       edit_transpose_words_map_fn, &map,
                                       res);

    free(repl);
    free(next);
    return ok;
  }
}

typedef struct {
  size_t from;
  size_t to;
  size_t point;
  size_t new_point;
} EditTransposeCharsMap;

static size_t edit_transpose_chars_map_fn(size_t off, const void *ctx)
{
  const EditTransposeCharsMap *m = (const EditTransposeCharsMap *)ctx;

  if (off == m->point)
    return m->new_point;
  return edit_map_offset(off, m->from, m->to, m->to - m->from);
}

static int edit_transpose_chars_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t point;
  size_t line_start;
  size_t line_end;
  size_t from;
  size_t to;
  size_t seg_len;
  char *repl;
  EditTransposeCharsMap map;

  if (b == NULL)
    return 0;
  point = b->point > b->len ? b->len : b->point;
  if (point == 0 || point >= b->len)
    return 1;
  if (b->has_mark && b->mark != b->point)
    return 1;
  line_start = line_start_pos(b, point);
  line_end = line_end_pos(b, point);
  if (point == line_start)
    from = point - 1;
  else
    from = utf8_prev_pos(b->text, point);
  if (point == line_end)
    to = point + 1;
  else {
    to = utf8_next_pos(b->text, b->len, point);
    if (to > line_end)
      to = line_end;
  }
  if (from >= point || to <= point)
    return 1;
  seg_len = to - from;
  repl = xmalloc(seg_len + 1);
  memcpy(repl, b->text + point, to - point);
  memcpy(repl + (to - point), b->text + from, point - from);
  repl[seg_len] = '\0';
  if (memcmp(repl, b->text + from, seg_len) == 0) {
    free(repl);
    return 1;
  }
  map.from = from;
  map.to = to;
  map.point = point;
  map.new_point = from + seg_len;
  {
    int ok = replace_range_mapped_core(core, b, from, to, repl, seg_len,
                                       from + seg_len,
                                       edit_transpose_chars_map_fn, &map, res);

    free(repl);
    return ok;
  }
}

static int edit_kill_line_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t start;
  size_t end;
  size_t len;

  if (b == NULL)
    return 0;
  start = b->point > b->len ? b->len : b->point;
  end = line_end_pos(b, start);
  if (end <= start) {
    if (start < b->len && b->text[start] == '\n')
      end = start + 1;
    else {
      echo_set(core, "End of buffer", res);
      return 1;
    }
  }
  len = end - start;
  if (len > SLICE_KILL_RING_MAX_ENTRY_BYTES) {
    fail_result(res, "line too large for kill ring");
    return 0;
  }
  if (!kill_ring_add(core, b->text + start, len, core->last_kill_line)) {
    fail_result(res, "line too large for kill ring");
    return 0;
  }
  delete_range(core, start, end, res);
  core->last_kill_line = 1;
  core->last_yank = 0;
  return 1;
}

static int edit_yank_text_core(SliceCore *core, const char *text,
                               SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t len;

  if (b == NULL)
    return 0;
  text = text ? text : "";
  len = strlen(text);
  if (len == 0) {
    echo_set(core, "Clipboard empty", res);
    return 1;
  }
  if (len > SLICE_KILL_RING_MAX_ENTRY_BYTES) {
    fail_result(res, "clipboard text too large");
    return 0;
  }
  if (!kill_ring_add(core, text, len, 0)) {
    fail_result(res, "clipboard text too large");
    return 0;
  }
  insert_yank_text(core, b, text, len, res);
  core->last_yank = 1;
  core->last_kill_line = 0;
  return 1;
}

static int edit_clear_text_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);

  if (b == NULL)
    return 0;
  set_command(res, "clear");
  if (b->len > 0) {
    if (!replace_range_mapped_core(core, b, 0, b->len, "", 0, 0, NULL,
                                   NULL, res))
      return 0;
  }
  if (b->has_mark) {
    clear_mark_core(core, res);
  }
  core->last_kill_line = 0;
  core->last_yank = 0;
  return 1;
}

static int edit_set_text_core(SliceCore *core, const char *text,
                              size_t point, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t len;

  if (b == NULL)
    return 0;
  text = text ? text : "";
  len = strlen(text);
  set_command(res, "set-text");
  if (point > len)
    point = len;
  if (b->len != len || (len > 0 && memcmp(b->text, text, len) != 0)) {
    if (!replace_range_mapped_core(core, b, 0, b->len, text, len, point,
                                   NULL, NULL, res))
      return 0;
  }
  else if (b->point != point) {
    move_to(core, point, res);
  }
  if (b->has_mark)
    clear_mark_core(core, res);
  core->last_kill_line = 0;
  core->last_yank = 0;
  return 1;
}

static int edit_find_block_comment_at(const char *text, size_t len, size_t pos,
                                      size_t *out_start, size_t *out_end)
{
  unsigned char quote = 0;
  size_t i = 0;

  if (pos > len)
    pos = len;
  while (i < len) {
    char c = text[i];

    if (quote != 0) {
      if (c == '\\') {
        if (i + 1 < len) {
          i += 2;
          continue;
        }
        i++;
        continue;
      }
      if ((unsigned char)c == quote)
        quote = 0;
      if (c == '\n' && quote != '`')
        quote = 0;
      i++;
      continue;
    }
    if (c == '/' && i + 1 < len && text[i + 1] == '/') {
      size_t j = i + 2;

      while (j < len && text[j] != '\n')
        j++;
      i = j < len ? j + 1 : len;
      continue;
    }
    if (c == '/' && i + 1 < len && text[i + 1] == '*') {
      size_t j = i + 2;
      size_t comp_end = len;

      while (j + 1 < len) {
        if (text[j] == '*' && text[j + 1] == '/') {
          comp_end = j + 2;
          break;
        }
        j++;
      }
      if (pos >= i && pos <= comp_end) {
        *out_start = i;
        *out_end = comp_end;
        return 1;
      }
      if (comp_end > i) {
        i = comp_end;
        continue;
      }
      i += 2;
      continue;
    }
    if (c == '"' || c == '\'' || c == '`')
      quote = (unsigned char)c;
    i++;
  }
  return 0;
}

static int edit_jsdoc_continue_apply(SliceCore *core, SliceResult *res,
                                     Buffer *b, const char *const *args,
                                     int argc)
{
  size_t lo;
  size_t hi;
  int sel;
  size_t pos;
  size_t start;
  size_t end;
  size_t line_start;
  size_t content_end;
  size_t raw_end;
  size_t s_start;
  size_t s_content;
  size_t s_raw;
  size_t offset;
  size_t rest_start;
  size_t rest_len;
  const char *nl;
  size_t nl_len;
  EditStr insert;
  size_t new_point;
  size_t ctx[3];
  char *spaces;
  int ok;

  (void)args;
  (void)argc;
  if (b == NULL || !edit_allows_jsdoc_continue(b))
    return 0;
  edit_active_selection(b, &lo, &hi, &sel);
  (void)lo;
  (void)hi;
  if (sel)
    return 0;
  pos = b->point > b->len ? b->len : b->point;
  if (!edit_find_block_comment_at(b->text, b->len, pos, &start, &end))
    return 0;
  if (start + 3 > b->len || memcmp(b->text + start, "/**", 3) != 0)
    return 0;
  if (end >= start + 4 && b->text[end - 2] == '*' && b->text[end - 1] == '/') {
    if (pos >= end - 2 && pos <= end)
      return 0;
  }
  edit_line_bounds_at(b->text, b->len, pos, &line_start, &content_end,
                      &raw_end);
  (void)line_start;
  edit_line_bounds_at(b->text, b->len, start, &s_start, &s_content, &s_raw);
  (void)s_content;
  (void)s_raw;
  offset = start - s_start + 1;
  spaces = xmalloc(offset + 1);
  memset(spaces, ' ', offset);
  spaces[offset] = '\0';
  edit_trim_range(b->text + pos, content_end - pos, &rest_start, &rest_len);
  nl = edit_line_break_at(b->text, b->len, content_end, raw_end, &nl_len);
  edit_str_init(&insert);
  edit_str_append(&insert, nl, nl_len);
  edit_str_append(&insert, spaces, offset);
  edit_str_append(&insert, "* ", 2);
  edit_str_append(&insert, b->text + pos + rest_start, rest_len);
  if (b->len - (content_end - pos) + insert.len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    edit_str_free(&insert);
    free(spaces);
    return -1;
  }
  new_point = pos + nl_len + offset + 2;
  ctx[0] = pos;
  ctx[1] = content_end;
  ctx[2] = insert.len;
  ok = replace_range_mapped_core(core, b, pos, content_end,
                                 insert.s ? insert.s : "", insert.len,
                                 new_point, edit_map_single_fn, ctx, res);
  edit_str_free(&insert);
  free(spaces);
  return ok ? 1 : -1;
}

static int edit_open_line_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t lo;
  size_t hi;
  int sel;
  size_t new_point;
  EditNewlineMap map;
  size_t old_len;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  edit_active_selection(b, &lo, &hi, &sel);
  old_len = b->len;
  if (old_len - (hi - lo) + 1 > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  new_point = lo;
  map.start = lo;
  map.end = hi;
  map.repl_len = 1;
  map.new_point = new_point;
  map.collapse_empty_mark = (sel || (!sel && b->has_mark && b->mark == b->point));
  return replace_range_mapped_core(core, b, lo, hi, "\n", 1, new_point,
                                   edit_newline_map_fn, &map, res);
}

static int edit_newline_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t lo;
  size_t hi;
  int sel;
  size_t line_start;
  size_t content_end;
  size_t raw_end;
  const char *nl;
  size_t nl_len;
  size_t new_point;
  EditNewlineMap map;
  size_t old_len;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  edit_active_selection(b, &lo, &hi, &sel);
  old_len = b->len;
  edit_line_bounds_at(b->text, b->len, lo, &line_start, &content_end,
                      &raw_end);
  (void)line_start;
  nl = edit_line_break_at(b->text, b->len, content_end, raw_end, &nl_len);
  if (old_len - (hi - lo) + nl_len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  new_point = lo + nl_len;
  map.start = lo;
  map.end = hi;
  map.repl_len = nl_len;
  map.new_point = new_point;
  map.collapse_empty_mark = (sel || (!sel && b->has_mark && b->mark == b->point));
  return replace_range_mapped_core(core, b, lo, hi, nl, nl_len, new_point,
                                   edit_newline_map_fn, &map, res);
}

static int edit_newline_and_indent_core(SliceCore *core, SliceResult *res,
                                        const char *const *args, int argc)
{
  Buffer *b = cur_buf(core);
  size_t lo;
  size_t hi;
  int sel;
  char err[160];
  char *indent;
  size_t line_start;
  size_t content_end;
  size_t raw_end;
  size_t start;
  size_t end;
  const char *nl;
  size_t nl_len;
  EditStr repl;
  size_t new_point;
  EditNewlineMap map;
  size_t old_len;
  int r;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  edit_active_selection(b, &lo, &hi, &sel);
  indent = edit_newline_indent_for(b, args, argc, lo, err, sizeof(err));
  if (indent == NULL) {
    fail_result(res, "%s", err);
    return 0;
  }
  if (!sel) {
    r = edit_jsdoc_continue_apply(core, res, b, args, argc);

    if (r < 0) {
      free(indent);
      return 0;
    }
    if (r > 0) {
      free(indent);
      return 1;
    }
  }
  old_len = b->len;
  edit_line_bounds_at(b->text, b->len, lo, &line_start, &content_end,
                      &raw_end);
  start = lo;
  end = hi;
  while (end < content_end &&
         (b->text[end] == ' ' || b->text[end] == '\t'))
    end++;
  if (start > line_start && start - line_start < 100) {
    int only_ws = 1;
    size_t p;

    for (p = line_start; p < start; p++) {
      if (b->text[p] != ' ' && b->text[p] != '\t') {
        only_ws = 0;
        break;
      }
    }
    if (only_ws)
      start = line_start;
  }
  nl = edit_line_break_at(b->text, b->len, content_end, raw_end, &nl_len);
  edit_str_init(&repl);
  edit_str_append(&repl, nl, nl_len);
  edit_str_append(&repl, indent, strlen(indent));
  free(indent);
  if (old_len - (end - start) + repl.len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    edit_str_free(&repl);
    return 0;
  }
  new_point = start + repl.len;
  map.start = start;
  map.end = end;
  map.repl_len = repl.len;
  map.new_point = new_point;
  map.collapse_empty_mark = (sel || (!sel && b->has_mark && b->mark == b->point));
  r = replace_range_mapped_core(core, b, start, end,
                                repl.s ? repl.s : "", repl.len, new_point,
                                edit_newline_map_fn, &map, res);
  edit_str_free(&repl);
  return r;
}

static int edit_insert_slash_core(SliceCore *core, SliceResult *res,
                                  const char *const *args, int argc)
{
  Buffer *b = cur_buf(core);
  int count = 1;
  char err[160];
  int tabs = 0;
  size_t lo;
  size_t hi;
  int sel;
  char *text;
  int ok;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  if (argc > 0 && args[0] != NULL && args[0][0] != '\0') {
    if (!edit_parse_width(args[0], 1, 0, &count, &tabs, err, sizeof(err))) {
      fail_result(res, "insert count must be between 1 and 16");
      return 0;
    }
  }
  (void)tabs;
  edit_active_selection(b, &lo, &hi, &sel);
  if (!sel && edit_allows_jsdoc_continue(b)) {
    size_t pos = b->point > b->len ? b->len : b->point;
    size_t line_start;
    size_t content_end;
    size_t raw_end;
    size_t rest_start;
    size_t rest_len;
    const char *line_text;
    size_t line_len;
    size_t leading_len;
    int has_close = 0;
    size_t p;

    edit_line_bounds_at(b->text, b->len, pos, &line_start, &content_end,
                        &raw_end);
    (void)raw_end;
    line_text = b->text + line_start;
    line_len = content_end - line_start;
    edit_trim_range(b->text + pos, content_end - pos, &rest_start, &rest_len);
    (void)rest_start;
    if (rest_len == 0) {
      for (p = 0; p + 1 < line_len; p++) {
        if (line_text[p] == '*' && line_text[p + 1] == '/') {
          has_close = 1;
          break;
        }
      }
      leading_len = edit_leading_ws_len(line_text, line_len);
      if (!has_close && leading_len > 0 && leading_len + 2 == line_len &&
          line_text[leading_len] == '*' && line_text[leading_len + 1] == ' ') {
        size_t start;
        size_t end;
        int is_doc = 0;
        size_t rep_start;
        size_t rep_end;
        size_t ctx[3];
        size_t new_point;

        if (edit_find_block_comment_at(b->text, b->len, pos, &start, &end) &&
            start + 3 <= b->len &&
            memcmp(b->text + start, "/**", 3) == 0 && pos <= end)
          is_doc = 1;
        if (is_doc) {
          rep_start = content_end - 1;
          rep_end = content_end;
          if (rep_end <= b->len) {
            ctx[0] = rep_start;
            ctx[1] = rep_end;
            ctx[2] = 1;
            new_point = edit_map_offset(pos, rep_start, rep_end, 1);
            return replace_range_mapped_core(core, b, rep_start, rep_end, "/",
                                             1, new_point, edit_map_single_fn,
                                             ctx, res);
          }
        }
      }
    }
  }
  text = xmalloc((size_t)count + 1);
  memset(text, '/', (size_t)count);
  text[count] = '\0';
  if (b->overwrite)
    ok = insert_text_core(core, text, res);
  else
    ok = edit_replace_active_selection(core, res, b, text, (size_t)count);
  free(text);
  return ok;
}

static int edit_self_insert_and_indent_core(SliceCore *core, SliceResult *res,
                                            const char *const *args, int argc)
{
  Buffer *b = cur_buf(core);
  const char *inserted = "}";
  size_t inserted_len = 1;
  const char *const *indent_args = NULL;
  int indent_argc = 0;
  size_t lo;
  size_t hi;
  int sel;
  size_t old_len;
  size_t inter_len;
  char *intermediate;
  size_t pos_mid;
  size_t line_start;
  size_t content_end;
  size_t raw_end;
  size_t trimmed_start;
  size_t trimmed_len;
  char *desired;
  size_t desired_len;
  size_t final_len;
  char *final_text;
  EditSelfMap map;
  size_t new_point;
  size_t prefix;
  size_t suffix;
  size_t max_prefix;
  size_t max_suffix;
  size_t start;
  size_t end;
  const char *repl;
  size_t repl_len;
  int ok;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  if (argc > 0 && args[0] != NULL && args[0][0] != '\0') {
    inserted = args[0];
    inserted_len = strlen(inserted);
    if (argc > 1) {
      indent_args = args + 1;
      indent_argc = argc - 1;
    }
  }
  if (inserted_len == 0 || inserted_len > 64 ||
      memchr(inserted, '\r', inserted_len) != NULL ||
      memchr(inserted, '\n', inserted_len) != NULL) {
    fail_result(res, "self insert text must be non-empty single line");
    return 0;
  }
  edit_active_selection(b, &lo, &hi, &sel);
  if (!sel && b->overwrite)
    hi = overwrite_consume_end(b->text, b->len, lo, inserted, inserted_len);
  old_len = b->len;
  if (old_len - (hi - lo) + inserted_len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  inter_len = old_len - (hi - lo) + inserted_len;
  intermediate = xmalloc(inter_len + 1);
  if (lo > 0)
    memcpy(intermediate, b->text, lo);
  memcpy(intermediate + lo, inserted, inserted_len);
  if (old_len > hi)
    memcpy(intermediate + lo + inserted_len, b->text + hi, old_len - hi);
  intermediate[inter_len] = '\0';
  pos_mid = lo + inserted_len;
  edit_line_bounds_at(intermediate, inter_len, pos_mid, &line_start,
                      &content_end, &raw_end);
  (void)raw_end;
  trimmed_start = line_start +
                  edit_leading_ws_len(intermediate + line_start,
                                      content_end - line_start);
  trimmed_len = content_end - trimmed_start;
  desired = edit_desired_line_indent(intermediate, inter_len, b, line_start,
                                     content_end, indent_args, indent_argc);
  desired_len = strlen(desired);
  final_len = line_start + desired_len + trimmed_len +
              (inter_len - content_end);
  if (final_len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    free(intermediate);
    free(desired);
    return 0;
  }
  final_text = xmalloc(final_len + 1);
  if (line_start > 0)
    memcpy(final_text, intermediate, line_start);
  memcpy(final_text + line_start, desired, desired_len);
  if (trimmed_len > 0)
    memcpy(final_text + line_start + desired_len,
           intermediate + trimmed_start, trimmed_len);
  if (inter_len > content_end)
    memcpy(final_text + line_start + desired_len + trimmed_len,
           intermediate + content_end, inter_len - content_end);
  final_text[final_len] = '\0';
  map.lo = lo;
  map.hi = hi;
  map.ins_len = inserted_len;
  map.line_start = line_start;
  map.lead_len = trimmed_start - line_start;
  map.desired_len = desired_len;
  new_point = edit_map_offset(pos_mid, line_start, line_start + map.lead_len,
                              desired_len);
  if (new_point > final_len)
    new_point = final_len;
  map.new_point = new_point;
  map.sel = sel;
  if (old_len == final_len &&
      (old_len == 0 || memcmp(b->text, final_text, old_len) == 0)) {
    if (new_point != b->point)
      move_to(core, new_point, res);
    free(intermediate);
    free(desired);
    free(final_text);
    return 1;
  }
  prefix = 0;
  max_prefix = old_len < final_len ? old_len : final_len;
  while (prefix < max_prefix && b->text[prefix] == final_text[prefix])
    prefix++;
  suffix = 0;
  max_suffix = old_len - prefix;
  if (final_len - prefix < max_suffix)
    max_suffix = final_len - prefix;
  while (suffix < max_suffix &&
         b->text[old_len - 1 - suffix] == final_text[final_len - 1 - suffix])
    suffix++;
  start = prefix;
  end = old_len - suffix;
  repl = final_text + start;
  repl_len = (final_len - suffix) - start;
  ok = replace_range_mapped_core(core, b, start, end, repl, repl_len,
                                 new_point, edit_self_map_fn, &map, res);
  free(intermediate);
  free(desired);
  free(final_text);
  return ok;
}


/* ------------------------------------------------------------------------- */
/* Local dabbrev completion (Electron A-/ / complete) */

typedef struct {
  SliceCore *core;
  const char *word;
  size_t word_len;
  size_t budget;
  int stopped;
} CompleteScan;

static int complete_space_rune(unsigned int r)
{
  if (r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' ||
      r == '\f')
    return 1;
  if (r == 0x85 || r == 0xa0 || r == 0x1680)
    return 1;
  if (r >= 0x2000 && r <= 0x200a)
    return 1;
  if (r == 0x2028 || r == 0x2029 || r == 0x202f || r == 0x205f ||
      r == 0x3000)
    return 1;
  return 0;
}

static int complete_control_rune(unsigned int r)
{
  return r < 0x20 || (r >= 0x7f && r <= 0x9f);
}

static int complete_token_rune(unsigned int r)
{
  return !complete_space_rune(r) && !complete_control_rune(r);
}

static size_t complete_decode_rune(const char *s, size_t len, unsigned int *out)
{
  unsigned char c = (unsigned char)s[0];
  unsigned int cp;
  unsigned int min;
  int need;
  int i;

  if (c < 0x80) {
    *out = c;
    return 1;
  }
  if ((c & 0xe0) == 0xc0) {
    need = 1;
    cp = c & 0x1f;
    min = 0x80;
  }
  else if ((c & 0xf0) == 0xe0) {
    need = 2;
    cp = c & 0x0f;
    min = 0x800;
  }
  else if ((c & 0xf8) == 0xf0) {
    need = 3;
    cp = c & 0x07;
    min = 0x10000;
  }
  else {
    *out = 0xfffd;
    return 1;
  }
  if (len < (size_t)need + 1) {
    *out = 0xfffd;
    return 1;
  }
  for (i = 1; i <= need; i++) {
    if (((unsigned char)s[i] & 0xc0) != 0x80) {
      *out = 0xfffd;
      return 1;
    }
    cp = (cp << 6) | ((unsigned char)s[i] & 0x3f);
  }
  if (cp < min || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) {
    *out = 0xfffd;
    return 1;
  }
  *out = cp;
  return (size_t)need + 1;
}

static size_t complete_prev_rune(const char *s, size_t pos, unsigned int *out)
{
  size_t start;
  size_t lim;
  size_t n;

  if (pos == 0) {
    *out = 0xfffd;
    return 0;
  }
  start = pos - 1;
  lim = pos > 4 ? pos - 4 : 0;
  while (start > lim && (((unsigned char)s[start] & 0xc0) == 0x80))
    start--;
  n = complete_decode_rune(s + start, pos - start, out);
  if (n == 0 || start + n != pos) {
    *out = 0xfffd;
    return 1;
  }
  return n;
}

static void complete_reset(SliceCore *core)
{
  int i;

  if (core == NULL)
    return;
  free(core->complete_word);
  core->complete_word = NULL;
  for (i = 0; i < core->ncomplete_tries; i++)
    free(core->complete_tries[i]);
  free(core->complete_tries);
  core->complete_tries = NULL;
  core->complete_active = 0;
  core->complete_buffer_id = 0;
  core->complete_word_len = 0;
  core->complete_orig = 0;
  core->complete_suffix_len = 0;
  core->ncomplete_tries = 0;
  core->ccomplete_tries = 0;
}

static int complete_tries_contains(const SliceCore *core, const char *s,
                                   size_t len)
{
  int i;

  for (i = 0; i < core->ncomplete_tries; i++) {
    const char *t = core->complete_tries[i];

    if (t != NULL && strlen(t) == len && memcmp(t, s, len) == 0)
      return 1;
  }
  return 0;
}

static void complete_tries_add(SliceCore *core, const char *s, size_t len)
{
  if (core->ncomplete_tries >= SLICE_COMPLETE_MAX_TRIES)
    return;
  if (core->ncomplete_tries == core->ccomplete_tries) {
    core->ccomplete_tries = core->ccomplete_tries ? core->ccomplete_tries * 2 : 8;
    core->complete_tries = xrealloc(core->complete_tries,
                                    (size_t)core->ccomplete_tries *
                                        sizeof(*core->complete_tries));
  }
  core->complete_tries[core->ncomplete_tries++] = edit_xstrndup(s, len);
}

static size_t complete_line_buf_start(const char *text, size_t len, size_t pos)
{
  if (pos > len)
    pos = len;
  while (pos > 0 && text[pos - 1] != '\n')
    pos--;
  return pos;
}

static size_t complete_line_buf_end(const char *text, size_t len, size_t start)
{
  size_t i = start;

  if (i > len)
    i = len;
  while (i < len && text[i] != '\n')
    i++;
  return i;
}

static size_t complete_next_line_start_buf(const char *text, size_t len,
                                           size_t start)
{
  size_t e = complete_line_buf_end(text, len, start);

  if (e < len && text[e] == '\n')
    return e + 1;
  return (size_t)-1;
}

static size_t complete_prev_line_start_buf(const char *text, size_t start)
{
  size_t i;

  if (start == 0)
    return (size_t)-1;
  i = start - 1;
  while (i > 0) {
    if (text[i - 1] == '\n')
      return i;
    i--;
  }
  return 0;
}

/* complete_word_before mirrors Electron wode-complete getWord: take the
 * whitespace-delimited word immediately before point on the current line
 * (whitespace is charCode <= 32), trimmed and UTF-8 safe. */
static int complete_word_before(const char *text, size_t len, size_t point,
                                size_t line_start, char **out, size_t *out_len)
{
  size_t p1;
  size_t a;
  size_t b;

  if (out != NULL)
    *out = NULL;
  if (out_len != NULL)
    *out_len = 0;
  if (point > len)
    point = len;
  if (point <= line_start)
    return 0;
  p1 = point;
  for (;;) {
    unsigned int r;

    if (p1 >= len)
      break;
    complete_decode_rune(text + p1, len - p1, &r);
    if (r > 32)
      break;
    if (p1 == line_start)
      return 0;
    p1 = utf8_prev_pos(text, p1);
    if (p1 < line_start)
      return 0;
  }
  for (;;) {
    unsigned int r;

    if (p1 == line_start)
      break;
    if (p1 >= len) {
      if (p1 == 0)
        return 0;
      p1 = utf8_prev_pos(text, p1);
      if (p1 < line_start)
        return 0;
      continue;
    }
    complete_decode_rune(text + p1, len - p1, &r);
    if (r <= 32) {
      p1 = utf8_next_pos(text, len, p1);
      break;
    }
    if (p1 == 0)
      return 0;
    p1 = utf8_prev_pos(text, p1);
    if (p1 < line_start)
      return 0;
  }
  if (p1 < line_start || p1 > point)
    return 0;
  a = p1;
  b = point;
  while (a < b) {
    unsigned int r;
    size_t sz = complete_decode_rune(text + a, b - a, &r);

    if (!complete_space_rune(r))
      break;
    a += sz;
  }
  while (b > a) {
    unsigned int r;
    size_t sz = complete_prev_rune(text, b, &r);

    if (!complete_space_rune(r))
      break;
    b -= sz;
  }
  if (b <= a)
    return 0;
  if (out != NULL)
    *out = edit_xstrndup(text + a, b - a);
  if (out_len != NULL)
    *out_len = b - a;
  return 1;
}

static int complete_line_candidate(const char *line, size_t line_len,
                                   const char *word, size_t word_len,
                                   size_t min_start, size_t max_end,
                                   int rightmost, SliceCore *core,
                                   char **out, size_t *out_len)
{
  size_t i = 0;
  char *last = NULL;
  size_t last_len = 0;
  int found = 0;

  if (out != NULL)
    *out = NULL;
  if (out_len != NULL)
    *out_len = 0;
  if (word_len == 0 || max_end > line_len)
    max_end = max_end > line_len ? line_len : max_end;
  if (min_start > max_end)
    return 0;
  while (i < line_len) {
    unsigned int r;
    size_t rs = complete_decode_rune(line + i, line_len - i, &r);
    size_t tok_start;
    size_t j;
    size_t tok_end;
    int prev_space;

    if (!complete_token_rune(r)) {
      i += rs;
      continue;
    }
    prev_space = i == 0;
    if (i > 0) {
      unsigned int pr;
      complete_prev_rune(line, i, &pr);
      prev_space = complete_space_rune(pr);
    }
    tok_start = i;
    j = i + rs;
    while (j < line_len) {
      unsigned int r2;
      size_t s2 = complete_decode_rune(line + j, line_len - j, &r2);

      if (!complete_token_rune(r2))
        break;
      j += s2;
    }
    tok_end = j;
    if (prev_space && tok_start >= min_start && tok_end <= max_end &&
        tok_end - tok_start > word_len &&
        memcmp(line + tok_start, word, word_len) == 0) {
      const char *suffix = line + tok_start + word_len;
      size_t suffix_len = tok_end - tok_start - word_len;

      if (!complete_tries_contains(core, suffix, suffix_len)) {
        if (!rightmost) {
          free(last);
          if (out != NULL)
            *out = edit_xstrndup(suffix, suffix_len);
          if (out_len != NULL)
            *out_len = suffix_len;
          return 1;
        }
        free(last);
        last = edit_xstrndup(suffix, suffix_len);
        last_len = suffix_len;
        found = 1;
      }
    }
    i = j;
  }
  if (found) {
    if (out != NULL)
      *out = last;
    else
      free(last);
    if (out_len != NULL)
      *out_len = last_len;
    return 1;
  }
  free(last);
  return 0;
}

static int complete_scan_line(CompleteScan *scan, const char *text,
                              size_t line_start, size_t line_end,
                              size_t min_abs, size_t max_abs, int rightmost,
                              char **out, size_t *out_len)
{
  size_t line_len;

  if (scan->stopped)
    return 0;
  if (line_end < line_start)
    line_end = line_start;
  line_len = line_end - line_start;
  if (line_len > scan->budget) {
    scan->stopped = 1;
    return 0;
  }
  scan->budget -= line_len;
  if (min_abs < line_start)
    min_abs = line_start;
  if (max_abs > line_end)
    max_abs = line_end;
  if (max_abs <= min_abs)
    return 0;
  return complete_line_candidate(text + line_start, line_len, scan->word,
                                 scan->word_len, min_abs - line_start,
                                 max_abs - line_start, rightmost, scan->core,
                                 out, out_len);
}

static int complete_find_candidate(SliceCore *core, Buffer *b,
                                   const char *word, size_t word_len,
                                   char **out, size_t *out_len)
{
  CompleteScan scan;
  const char *text = b->text;
  size_t len = b->len;
  size_t point = b->point > len ? len : b->point;
  size_t cur_start = complete_line_buf_start(text, len, point);
  size_t cur_end = complete_line_buf_end(text, len, cur_start);
  size_t vis_start = cur_start;
  size_t vis_end_start = cur_start;
  int rows = core->rows > 0 ? core->rows : 1;
  int up = rows / 2;
  int down = rows - 1 - up;
  int k;
  int i;

  scan.core = core;
  scan.word = word;
  scan.word_len = word_len;
  scan.budget = SLICE_COMPLETE_MAX_SCAN_BYTES;
  scan.stopped = 0;
  for (k = 0; k < up; k++) {
    size_t prev = complete_prev_line_start_buf(text, vis_start);

    if (prev == (size_t)-1)
      break;
    vis_start = prev;
  }
  for (k = 0; k < down; k++) {
    size_t next = complete_next_line_start_buf(text, len, vis_end_start);

    if (next == (size_t)-1)
      break;
    vis_end_start = next;
  }
  /* Phase 0: visible lines before point, nearest backwards. */
  if (point > cur_start) {
    size_t max_abs = point > cur_end ? cur_end : point;

    if (complete_scan_line(&scan, text, cur_start, cur_end, cur_start,
                           max_abs, 1, out, out_len))
      return 1;
  }
  {
    size_t l = cur_start;

    while (l > 0 && !scan.stopped) {
      size_t prev = complete_prev_line_start_buf(text, l);
      size_t e;

      if (prev == (size_t)-1 || prev < vis_start)
        break;
      e = complete_line_buf_end(text, len, prev);
      if (complete_scan_line(&scan, text, prev, e, prev, e, 1, out, out_len))
        return 1;
      if (prev == 0)
        break;
      l = prev;
    }
  }
  /* Phase 1: visible lines after point, nearest forwards. */
  if (point < cur_end) {
    if (complete_scan_line(&scan, text, cur_start, cur_end, point, cur_end,
                           0, out, out_len))
      return 1;
  }
  {
    size_t l = complete_next_line_start_buf(text, len, cur_start);

    while (l != (size_t)-1 && l <= vis_end_start && !scan.stopped) {
      size_t e = complete_line_buf_end(text, len, l);

      if (complete_scan_line(&scan, text, l, e, l, e, 0, out, out_len))
        return 1;
      if (l >= vis_end_start)
        break;
      l = complete_next_line_start_buf(text, len, l);
    }
  }
  /* Phase 2: rest of current buffer before visible window, backwards. */
  {
    size_t l = vis_start;

    while (l > 0 && !scan.stopped) {
      size_t prev = complete_prev_line_start_buf(text, l);
      size_t e;

      if (prev == (size_t)-1)
        break;
      e = complete_line_buf_end(text, len, prev);
      if (complete_scan_line(&scan, text, prev, e, prev, e, 1, out, out_len))
        return 1;
      if (prev == 0)
        break;
      l = prev;
    }
  }
  /* Phase 3: rest of current buffer after visible window, forwards. */
  if (!scan.stopped) {
    size_t l = complete_next_line_start_buf(text, len, vis_end_start);

    while (l != (size_t)-1 && !scan.stopped) {
      size_t e = complete_line_buf_end(text, len, l);

      if (complete_scan_line(&scan, text, l, e, l, e, 0, out, out_len))
        return 1;
      l = complete_next_line_start_buf(text, len, l);
    }
  }
  /* Phase 6: other open buffers in stable buffer order (ctags skipped). */
  for (i = 0; i < core->nbuffers && !scan.stopped; i++) {
    Buffer *ob = &core->buffers[i];
    size_t l = 0;

    if (ob == b || ob->len > SLICE_EDIT_MAX_BYTES)
      continue;
    for (;;) {
      size_t e = complete_line_buf_end(ob->text, ob->len, l);

      if (complete_scan_line(&scan, ob->text, l, e, l, e, 0, out, out_len))
        return 1;
      if (scan.stopped)
        break;
      l = complete_next_line_start_buf(ob->text, ob->len, l);
      if (l == (size_t)-1)
        break;
    }
  }
  return 0;
}

static int complete_state_valid(SliceCore *core, Buffer *b)
{
  const char *last;
  size_t last_len;

  if (!core->complete_active || b == NULL ||
      core->complete_buffer_id != b->id)
    return 0;
  if (core->complete_word == NULL || core->complete_word_len == 0 ||
      core->ncomplete_tries <= 0)
    return 0;
  if (core->complete_orig < core->complete_word_len ||
      core->complete_orig > b->len || core->complete_suffix_len == 0)
    return 0;
  if (core->complete_orig + core->complete_suffix_len > b->len)
    return 0;
  if (b->point != core->complete_orig + core->complete_suffix_len)
    return 0;
  if (memcmp(b->text + core->complete_orig - core->complete_word_len,
             core->complete_word, core->complete_word_len) != 0)
    return 0;
  last = core->complete_tries[core->ncomplete_tries - 1];
  last_len = last ? strlen(last) : 0;
  if (last_len != core->complete_suffix_len ||
      memcmp(b->text + core->complete_orig, last, last_len) != 0)
    return 0;
  return 1;
}

static int complete_core(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  int replacing = 0;
  char *word = NULL;
  size_t word_len = 0;
  size_t orig = 0;
  size_t prev_len = 0;
  char *suffix = NULL;
  size_t suffix_len = 0;
  size_t start;
  size_t end;
  size_t new_point;
  size_t ctx[3];
  int ok;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  if (core->complete_active) {
    if (complete_state_valid(core, b)) {
      replacing = 1;
      word = core->complete_word;
      word_len = core->complete_word_len;
      orig = core->complete_orig;
      prev_len = core->complete_suffix_len;
    }
    else
      complete_reset(core);
  }
  if (!replacing) {
    size_t point = b->point > b->len ? b->len : b->point;
    size_t line_start = complete_line_buf_start(b->text, b->len, point);

    if (!complete_word_before(b->text, b->len, point, line_start, &word,
                              &word_len) ||
        word_len == 0) {
      free(word);
      complete_reset(core);
      echo_set(core, "word empty", res);
      return 1;
    }
    orig = point;
    prev_len = 0;
    complete_reset(core);
    core->complete_active = 1;
    core->complete_buffer_id = b->id;
    core->complete_word = word;
    core->complete_word_len = word_len;
    core->complete_orig = orig;
    core->complete_suffix_len = 0;
    word = NULL;
  }
  if (core->ncomplete_tries >= SLICE_COMPLETE_MAX_TRIES) {
    complete_reset(core);
    echo_set(core, "That's all", res);
    return 1;
  }
  if (!complete_find_candidate(core, b, core->complete_word,
                               core->complete_word_len, &suffix,
                               &suffix_len)) {
    complete_reset(core);
    echo_set(core, "That's all", res);
    return 1;
  }
  start = orig;
  end = orig + prev_len;
  if (end > b->len || start > end) {
    free(suffix);
    complete_reset(core);
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len - (end - start) + suffix_len > SLICE_EDIT_MAX_BYTES) {
    free(suffix);
    complete_reset(core);
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  new_point = orig + suffix_len;
  ctx[0] = start;
  ctx[1] = end;
  ctx[2] = suffix_len;
  ok = replace_range_mapped_core(core, b, start, end, suffix, suffix_len,
                                 new_point, edit_map_single_fn, ctx, res);
  if (!ok) {
    free(suffix);
    complete_reset(core);
    return 0;
  }
  complete_tries_add(core, suffix, suffix_len);
  free(suffix);
  core->complete_active = 1;
  core->complete_buffer_id = b->id;
  core->complete_orig = orig;
  core->complete_suffix_len = suffix_len;
  if (core->echo[0] != '\0')
    echo_set(core, "", res);
  return 1;
}

/* ------------------------------------------------------------------------- */
/* Incremental search and prompts */


/* Search parity with Electron Bred: literal search folds ASCII case and
 * never wraps past the buffer end. */
static char *search_find_fold(const char *text, const char *needle,
                              size_t start, size_t *out_pos)
{
  size_t tlen = strlen(text);
  size_t nlen = strlen(needle);
  size_t i;

  if (out_pos)
    *out_pos = 0;
  if (start > tlen)
    start = tlen;
  if (nlen == 0) {
    if (out_pos)
      *out_pos = start;
    return (char *)text + start;
  }
  if (nlen > tlen - start)
    return NULL;
  for (i = start; i + nlen <= tlen; i++) {
    size_t j = 0;

    while (j < nlen &&
           tolower((unsigned char)text[i + j]) ==
               tolower((unsigned char)needle[j]))
      j++;
    if (j == nlen) {
      if (out_pos)
        *out_pos = i;
      return (char *)text + i;
    }
  }
  return NULL;
}

static void compute_search(SliceCore *core)
{
  Buffer *b = cur_buf(core);
  size_t needle_len = strlen(core->prompt_text);
  char *found;
  size_t found_pos = 0;

  if (b == NULL)
    return;
  if (needle_len == 0) {
    b->point = core->search_origin <= b->len ? core->search_origin : b->len;
    core->search_failed = 0;
    core->search_has_match = 0;
    return;
  }
  found = search_find_fold(b->text, core->prompt_text, core->search_origin,
                           &found_pos);
  if (found == NULL) {
    core->search_failed = 1;
    core->search_has_match = 0;
    b->point = core->search_origin <= b->len ? core->search_origin : b->len;
    return;
  }
  core->search_failed = 0;
  core->search_has_match = 1;
  core->search_match_start = found_pos;
  core->search_match_end = core->search_match_start + needle_len;
  b->point = core->search_match_end;
}

static void search_start(SliceCore *core, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  int was_active = core->prompt_active;
  char oldkind[32];
  char oldtext[1024];

  snprintf(oldkind, sizeof(oldkind), "%s", core->prompt_kind);
  snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
  set_command(res, "search");
  core->search_origin = b->point;
  core->search_active = 1;
  core->search_failed = 0;
  core->search_has_match = 0;
  core->search_match_start = 0;
  core->search_match_end = 0;
  core->prompt_active = 1;
  snprintf(core->prompt_kind, sizeof(core->prompt_kind), "search");
  core->prompt_text[0] = '\0';
  {
    SliceEffect *e = add_effect(res, "search-start");

    if (e != NULL)
      effect_arg(e, val_string(b->name));
  }
  if (!was_active)
    result_diff(res, "prompt.active", val_int(0), val_int(1));
  if (strcmp(oldkind, "search") != 0)
    result_diff(res, "prompt.kind", val_string(oldkind), val_string("search"));
  if (oldtext[0] != '\0')
    result_diff(res, "prompt.text", val_string(oldtext), val_string(""));
}

static void search_update(SliceCore *core, const char *next_text,
                          SliceResult *res)
{
  Buffer *b = cur_buf(core);
  char oldtext[1024];
  size_t oldp = b->point;

  snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
  snprintf(core->prompt_text, sizeof(core->prompt_text), "%s",
           next_text ? next_text : "");
  compute_search(core);
  {
    SliceEffect *e = add_effect(res, "search");

    if (e != NULL)
      effect_arg(e, val_string(core->prompt_text));
  }
  result_diff(res, "prompt.text", val_string(oldtext),
              val_string(core->prompt_text));
  {
    char key[192];

    snprintf(key, sizeof(key), "buffer.%s.point", b->name);
    result_diff(res, key, val_int((long)oldp), val_int((long)b->point));
  }
  if (core->search_failed)
    echo_set(core, "Search failed", res);
}

static void search_accept_or_cancel(SliceCore *core, int cancel,
                                    SliceResult *res)
{
  Buffer *b = cur_buf(core);
  char oldtext[1024];
  size_t oldp = b->point;
  int was_active = core->prompt_active;
  char oldkind[32];

  snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
  snprintf(oldkind, sizeof(oldkind), "%s", core->prompt_kind);
  if (cancel)
    b->point = core->search_origin <= b->len ? core->search_origin : b->len;
  set_command(res, cancel ? "search-cancel" : "search-accept");
  {
    SliceEffect *e = add_effect(res, cancel ? "search-cancel" : "search-accept");

    if (e != NULL)
      effect_arg(e, val_string(core->prompt_text));
  }
  core->prompt_active = 0;
  core->search_active = 0;
  core->search_has_match = 0;
  snprintf(core->prompt_kind, sizeof(core->prompt_kind), "minibuffer");
  core->prompt_text[0] = '\0';
  if (was_active)
    result_diff(res, "prompt.active", val_int(1), val_int(0));
  if (strcmp(oldkind, "minibuffer") != 0)
    result_diff(res, "prompt.kind", val_string(oldkind), val_string("minibuffer"));
  if (oldtext[0] != '\0')
    result_diff(res, "prompt.text", val_string(oldtext), val_string(""));
  if (cancel) {
    char key[192];

    snprintf(key, sizeof(key), "buffer.%s.point", b->name);
    result_diff(res, key, val_int((long)oldp), val_int((long)b->point));
  }
}

static void prompt_start_open(SliceCore *core, SliceResult *res)
{
  int was_active = core->prompt_active;
  char oldkind[32];
  char oldtext[1024];

  snprintf(oldkind, sizeof(oldkind), "%s", core->prompt_kind);
  snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
  set_command(res, "prompt-open");
  core->prompt_active = 1;
  core->search_active = 0;
  snprintf(core->prompt_kind, sizeof(core->prompt_kind), "minibuffer");
  core->prompt_text[0] = '\0';
  {
    SliceEffect *e = add_effect(res, "prompt-open");

    if (e != NULL)
      effect_arg(e, val_atom("minibuffer"));
  }
  if (!was_active)
    result_diff(res, "prompt.active", val_int(0), val_int(1));
  if (strcmp(oldkind, "minibuffer") != 0)
    result_diff(res, "prompt.kind", val_string(oldkind), val_string("minibuffer"));
  if (oldtext[0] != '\0')
    result_diff(res, "prompt.text", val_string(oldtext), val_string(""));
}

static void prompt_cancel(SliceCore *core, SliceResult *res)
{
  char oldtext[1024];
  int was_active = core->prompt_active;

  snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
  set_command(res, "prompt-cancel");
  {
    SliceEffect *e = add_effect(res, "prompt-cancel");

    if (e != NULL)
      effect_arg(e, val_string(core->prompt_text));
  }
  core->prompt_active = 0;
  core->search_active = 0;
  snprintf(core->prompt_kind, sizeof(core->prompt_kind), "minibuffer");
  core->prompt_text[0] = '\0';
  if (was_active)
    result_diff(res, "prompt.active", val_int(1), val_int(0));
  if (oldtext[0] != '\0')
    result_diff(res, "prompt.text", val_string(oldtext), val_string(""));
}

static void prompt_insert(SliceCore *core, const char *text, SliceResult *res)
{
  if (strcmp(core->prompt_kind, "search") == 0) {
    char next[1024];

    snprintf(next, sizeof(next), "%s%s", core->prompt_text, text ? text : "");
    set_command(res, "search-update");
    search_update(core, next, res);
    return;
  }
  {
    char oldtext[1024];
    char next[1024];
    SliceEffect *e;

    snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
    snprintf(next, sizeof(next), "%s%s", core->prompt_text, text ? text : "");
    snprintf(core->prompt_text, sizeof(core->prompt_text), "%s", next);
    set_command(res, "prompt-insert");
    e = add_effect(res, "prompt-insert");
    if (e != NULL)
      effect_arg(e, val_string(text ? text : ""));
    result_diff(res, "prompt.text", val_string(oldtext), val_string(next));
  }
}

static void prompt_backspace(SliceCore *core, SliceResult *res)
{
  size_t n = strlen(core->prompt_text);
  size_t prev;

  if (strcmp(core->prompt_kind, "search") == 0) {
    char next[1024];

    prev = utf8_prev_pos(core->prompt_text, n);
    memcpy(next, core->prompt_text, prev);
    next[prev] = '\0';
    set_command(res, "search-update");
    search_update(core, next, res);
    return;
  }
  {
    char oldtext[1024];
    SliceEffect *e;

    snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
    prev = utf8_prev_pos(core->prompt_text, n);
    core->prompt_text[prev] = '\0';
    set_command(res, "prompt-backspace");
    e = add_effect(res, "prompt-backspace");
    if (e != NULL)
      effect_arg(e, val_string(""));
    result_diff(res, "prompt.text", val_string(oldtext),
                val_string(core->prompt_text));
  }
}

static void prompt_accept(SliceCore *core, SliceResult *res)
{
  char path[1024];
  char oldtext[1024];
  int was_active = core->prompt_active;

  snprintf(path, sizeof(path), "%s", core->prompt_text);
  snprintf(oldtext, sizeof(oldtext), "%s", core->prompt_text);
  set_command(res, "prompt-accept");
  {
    SliceEffect *e = add_effect(res, "prompt-accept");

    if (e != NULL)
      effect_arg(e, val_string(path));
  }
  core->prompt_active = 0;
  core->search_active = 0;
  snprintf(core->prompt_kind, sizeof(core->prompt_kind), "minibuffer");
  core->prompt_text[0] = '\0';
  if (was_active)
    result_diff(res, "prompt.active", val_int(1), val_int(0));
  if (oldtext[0] != '\0')
    result_diff(res, "prompt.text", val_string(oldtext), val_string(""));
  if (path[0] == '\0') {
    SliceEffect *e = add_effect(res, "prompt-cancel");

    if (e != NULL)
      effect_arg(e, val_string(""));
    return;
  }
  open_into(core, path, res);
}

/* ------------------------------------------------------------------------- */
/* Key and command dispatch */

static int split_tokens(const char *seq, char toks[8][64])
{
  int n = 0;
  const char *p = seq ? seq : "";

  while (*p && n < 8) {
    size_t len = 0;

    while (*p == ' ' || *p == '\t' || *p == '\n' || *p == '\r')
      p++;
    if (*p == '\0')
      break;
    while (*p && *p != ' ' && *p != '\t' && *p != '\n' && *p != '\r') {
      if (len + 1 < 64)
        toks[n][len++] = *p;
      p++;
    }
    toks[n][len] = '\0';
    n++;
  }
  return n;
}

static int is_printable_key(const char *tok)
{
  return tok != NULL && strlen(tok) == 1 &&
         (unsigned char)tok[0] >= 32 && (unsigned char)tok[0] < 127;
}

static void unbound_key(SliceResult *res, const char *seq)
{
  SliceEffect *e;

  set_command(res, "none");
  e = add_effect(res, "unbound-key");
  if (e != NULL)
    effect_arg(e, val_string(seq ? seq : ""));
}

static int handle_prompt_key(SliceCore *core, const char *seq,
                             char toks[8][64], int ntok, SliceResult *res)
{
  const char *t = ntok == 1 ? toks[0] : NULL;

  if (ntok == 1 && (strcmp(t, "Enter") == 0 || strcmp(t, "RET") == 0 ||
                    strcmp(t, "Return") == 0 || strcmp(t, "C-m") == 0)) {
    if (strcmp(core->prompt_kind, "search") == 0)
      search_accept_or_cancel(core, 0, res);
    else
      prompt_accept(core, res);
    return 1;
  }
  if (ntok == 1 && (strcmp(t, "C-g") == 0 || strcmp(t, "Escape") == 0 ||
                    strcmp(t, "Esc") == 0)) {
    if (strcmp(core->prompt_kind, "search") == 0)
      search_accept_or_cancel(core, 1, res);
    else
      prompt_cancel(core, res);
    return 1;
  }
  if (ntok == 1 && (strcmp(t, "Backspace") == 0 || strcmp(t, "BS") == 0)) {
    prompt_backspace(core, res);
    return 1;
  }
  if (ntok == 1 && is_printable_key(t)) {
    prompt_insert(core, t, res);
    return 1;
  }
  unbound_key(res, seq);
  return 1;
}

static int handle_key(SliceCore *core, const char *seq, int u,
                      SliceResult *res)
{
  char toks[8][64];
  int ntok = split_tokens(seq, toks);
  int count = u > 1 ? u : 1;

  if (count > 4096)
    count = 4096;

  if (core->prompt_active) {
    complete_reset(core);
    return handle_prompt_key(core, seq, toks, ntok, res);
  }
  if (!(ntok == 1 && strcmp(toks[0], "A-/") == 0))
    complete_reset(core);
  {
    int preserve_kill_line =
        ntok == 1 && strcmp(toks[0], "C-k") == 0;
    int preserve_yank =
        ntok == 1 && (strcmp(toks[0], "A-y") == 0 ||
                      strcmp(toks[0], "M-y") == 0);

    if (!preserve_kill_line)
      core->last_kill_line = 0;
    if (!preserve_yank)
      core->last_yank = 0;
  }

  if (ntok == 2 && strcmp(toks[0], "C-x") == 0) {
    if (strcmp(toks[1], "C-s") == 0) {
      set_command(res, "save");
      return save_into(core, NULL, res);
    }
    if (strcmp(toks[1], "C-f") == 0) {
      prompt_start_open(core, res);
      return 1;
    }
    if (strcmp(toks[1], "u") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "undo");
      undo_or_redo(core, 0, res);
      return 1;
    }
    if (strcmp(toks[1], "C-r") == 0 || strcmp(toks[1], "r") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "redo");
      undo_or_redo(core, 1, res);
      return 1;
    }
    if (strcmp(toks[1], "C-x") == 0) {
      if (!require_buffer(core, res))
        return 0;
      mark_exchange_core(core, res);
      return 1;
    }
    if (strcmp(toks[1], "t") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "transpose chars");
      return edit_transpose_chars_core(core, res);
    }
    if (strcmp(toks[1], "o") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "open line");
      return edit_open_line_core(core, res);
    }
    if (strcmp(toks[1], "C-c") == 0) {
      SliceEffect *e;

      set_command(res, "quit");
      e = add_effect(res, "quit");
      if (e != NULL)
        effect_arg(e, val_string(""));
      core->quit = 1;
      return 1;
    }
    unbound_key(res, seq);
    return 1;
  }
  if (ntok == 1) {
    const char *t = toks[0];
    Buffer *b;

    if (strcmp(t, "A->") == 0 || strcmp(t, "M->") == 0 ||
        strcmp(t, "End") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "buffer end");
      move_to(core, cur_buf(core)->len, res);
      return 1;
    }
    if (strcmp(t, "A-<") == 0 || strcmp(t, "M-<") == 0 ||
        strcmp(t, "Home") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "buffer start");
      move_to(core, 0, res);
      return 1;
    }
    if (strcmp(t, "C-f") == 0 || strcmp(t, "Right") == 0 ||
        strcmp(t, "ArrowRight") == 0) {
      size_t pos;
      int i;

      if (!require_buffer(core, res))
        return 0;
      b = cur_buf(core);
      set_command(res, "forward char");
      pos = b->point;
      for (i = 0; i < count; i++)
        pos = utf8_next_pos(b->text, b->len, pos);
      move_to(core, pos, res);
      return 1;
    }
    if (strcmp(t, "C-b") == 0 || strcmp(t, "Left") == 0 ||
        strcmp(t, "ArrowLeft") == 0) {
      size_t pos;
      int i;

      if (!require_buffer(core, res))
        return 0;
      b = cur_buf(core);
      set_command(res, "backward char");
      pos = b->point;
      for (i = 0; i < count; i++)
        pos = utf8_prev_pos(b->text, pos);
      move_to(core, pos, res);
      return 1;
    }
    if (strcmp(t, "A-f") == 0 || strcmp(t, "M-f") == 0) {
      size_t pos;
      int i;

      if (!require_buffer(core, res))
        return 0;
      b = cur_buf(core);
      set_command(res, "word forward");
      pos = b->point;
      for (i = 0; i < count; i++) {
        size_t next = edit_word_forward_pos(b->text, b->len, pos);

        if (next == pos)
          break;
        pos = next;
      }
      move_to(core, pos, res);
      return 1;
    }
    if (strcmp(t, "A-b") == 0 || strcmp(t, "M-b") == 0) {
      size_t pos;
      int i;

      if (!require_buffer(core, res))
        return 0;
      b = cur_buf(core);
      set_command(res, "word backward");
      pos = b->point;
      for (i = 0; i < count; i++) {
        size_t prev = edit_word_backward_pos(b->text, b->len, pos);

        if (prev == pos)
          break;
        pos = prev;
      }
      move_to(core, pos, res);
      return 1;
    }
    if (strcmp(t, "A-d") == 0 || strcmp(t, "M-d") == 0 ||
        strcmp(t, "A-Delete") == 0 || strcmp(t, "M-Delete") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "delete next word");
      return edit_delete_word_core(core, 1, count, res);
    }
    if (strcmp(t, "A-Backspace") == 0 || strcmp(t, "M-Backspace") == 0 ||
        strcmp(t, "A-BS") == 0 || strcmp(t, "M-BS") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "delete previous word");
      return edit_delete_word_core(core, 0, count, res);
    }
    if (strcmp(t, "A-c") == 0 || strcmp(t, "M-c") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "capitalize word");
      return edit_case_word_core(core, 0, res);
    }
    if (strcmp(t, "A-l") == 0 || strcmp(t, "M-l") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "lowercase word");
      return edit_case_word_core(core, 1, res);
    }
    if (strcmp(t, "A-u") == 0 || strcmp(t, "M-u") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "uppercase word");
      return edit_case_word_core(core, 2, res);
    }
    if (strcmp(t, "A-t") == 0 || strcmp(t, "M-t") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "transpose words");
      return edit_transpose_words_core(core, res);
    }
    if (strcmp(t, "C-n") == 0) {
      size_t pos;
      int i;

      if (!require_buffer(core, res))
        return 0;
      set_command(res, "next line");
      pos = cur_buf(core)->point;
      for (i = 0; i < count; i++)
        pos = next_line_pos(cur_buf(core), pos);
      move_to(core, pos, res);
      return 1;
    }
    if (strcmp(t, "C-p") == 0) {
      size_t pos;
      int i;

      if (!require_buffer(core, res))
        return 0;
      set_command(res, "previous line");
      pos = cur_buf(core)->point;
      for (i = 0; i < count; i++)
        pos = prev_line_pos(cur_buf(core), pos);
      move_to(core, pos, res);
      return 1;
    }
    if (strcmp(t, "C-a") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "line start");
      move_to(core, line_start_pos(cur_buf(core), cur_buf(core)->point), res);
      return 1;
    }
    if (strcmp(t, "C-e") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "line end");
      move_to(core, line_end_pos(cur_buf(core), cur_buf(core)->point), res);
      return 1;
    }
    if (strcmp(t, "C-d") == 0 || strcmp(t, "Delete") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "delete-char");
      delete_forward(core, res);
      return 1;
    }
    if (strcmp(t, "Backspace") == 0 || strcmp(t, "BS") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "delete-backward");
      delete_backward(core, res);
      return 1;
    }
    if (strcmp(t, "Enter") == 0 || strcmp(t, "RET") == 0 ||
        strcmp(t, "Return") == 0 || strcmp(t, "C-m") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "new line and indent");
      return edit_newline_and_indent_core(core, res, NULL, 0);
    }
    if (strcmp(t, "C-j") == 0 || strcmp(t, "A-j") == 0 ||
        strcmp(t, "M-j") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "new line");
      return edit_newline_core(core, res);
    }
    if (strcmp(t, "Tab") == 0 || strcmp(t, "C-i") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "insert-tab");
      insert_text_core(core, "\t", res);
      return 1;
    }
    if (strcmp(t, "C-s") == 0) {
      if (!require_buffer(core, res))
        return 0;
      search_start(core, res);
      return 1;
    }
    if (strcmp(t, "Insert") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "toggle overwrite");
      toggle_overwrite_core(core, res);
      return 1;
    }
    if (strcmp(t, "C-space") == 0 || strcmp(t, "C-@") == 0 ||
        strcmp(t, "M-@") == 0) {
      if (!require_buffer(core, res))
        return 0;
      if (count == 4) {
        Buffer *b = cur_buf(core);
        size_t target;
        size_t oldp = b->point;

        if (!b->has_mark) {
          set_command(res, "set-mark");
          echo_set(core, "Set a mark first", res);
          return 1;
        }
        target = b->mark > b->len ? b->len : b->mark;
        set_command(res, "unset-mark");
        clear_mark_core(core, res);
        move_to(core, target, res);
        (void)oldp;
      }
      else if (cur_buf(core)->has_mark) {
        set_command(res, "unset-mark");
        clear_mark_core(core, res);
      }
      else {
        set_command(res, "set-mark");
        set_mark_core(core, res);
      }
      return 1;
    }
    if (strcmp(t, "C-k") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "cut-line");
      return edit_kill_line_core(core, res);
    }
    if (strcmp(t, "A-w") == 0 || strcmp(t, "M-w") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "copy");
      return copy_region_core(core, 0, res);
    }
    if (strcmp(t, "C-w") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "cut");
      return copy_region_core(core, 1, res);
    }
    if (strcmp(t, "C-y") == 0) {
      if (!require_buffer(core, res))
        return 0;
      return yank_core(core, res);
    }
    if (strcmp(t, "A-y") == 0 || strcmp(t, "M-y") == 0) {
      if (!require_buffer(core, res))
        return 0;
      return yank_roll_core(core, res);
    }
    if (strcmp(t, "C-/") == 0 || strcmp(t, "C-z") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "undo");
      undo_or_redo(core, 0, res);
      return 1;
    }
    if (strcmp(t, "A-/") == 0) {
      set_command(res, "complete");
      if (!require_buffer(core, res))
        return 0;
      return complete_core(core, res);
    }
    if (strcmp(t, "M-/") == 0) {
      if (!require_buffer(core, res))
        return 0;
      set_command(res, "redo");
      undo_or_redo(core, 1, res);
      return 1;
    }
    if (strcmp(t, "C-g") == 0 || strcmp(t, "Escape") == 0 ||
        strcmp(t, "Esc") == 0) {
      SliceEffect *e;

      set_command(res, "keyboard-quit");
      clear_mark_core(core, res);
      e = add_effect(res, "keyboard-quit");
      if (e != NULL)
        effect_arg(e, val_string(""));
      if (core->echo[0] != '\0')
        echo_set(core, "", res);
      return 1;
    }
    if (strcmp(t, "Space") == 0 || strcmp(t, "SPC") == 0 ||
        strcmp(t, " ") == 0) {
      char *spaces;
      int i;
      int ok;

      if (!require_buffer(core, res))
        return 0;
      spaces = xmalloc((size_t)count + 1);
      for (i = 0; i < count; i++)
        spaces[i] = ' ';
      spaces[count] = '\0';
      set_command(res, "insert");
      ok = insert_text_core(core, spaces, res);
      free(spaces);
      return ok;
    }
    if (is_printable_key(t)) {
      char *text;
      int i;
      int ok;

      if (!require_buffer(core, res))
        return 0;
      if (strcmp(t, "/") == 0) {
        set_command(res, "insert /");
        if (count > 1 && count <= 16) {
          char nbuf[16];
          const char *args[1];

          snprintf(nbuf, sizeof(nbuf), "%d", count);
          args[0] = nbuf;
          return edit_insert_slash_core(core, res, args, 1);
        }
        text = xmalloc((size_t)count + 1);
        for (i = 0; i < count; i++)
          text[i] = '/';
        text[count] = '\0';
        ok = insert_text_core(core, text, res);
        free(text);
        return ok;
      }
      if (strcmp(t, "}") == 0 && edit_allows_self_indent(cur_buf(core))) {
        char *brace;
        const char *args[1];

        set_command(res, "self insert and indent");
        if (count <= 1)
          return edit_self_insert_and_indent_core(core, res, NULL, 0);
        if (count > 64)
          count = 64;
        brace = xmalloc((size_t)count + 1);
        for (i = 0; i < count; i++)
          brace[i] = '}';
        brace[count] = '\0';
        args[0] = brace;
        ok = edit_self_insert_and_indent_core(core, res, args, 1);
        free(brace);
        return ok;
      }
      text = xmalloc((size_t)count + 1);
      for (i = 0; i < count; i++)
        text[i] = t[0];
      text[count] = '\0';
      set_command(res, "insert");
      ok = insert_text_core(core, text, res);
      free(text);
      return ok;
    }
  }
  unbound_key(res, seq);
  return 1;
}

static void page_move_core(SliceCore *core, int forward, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t target = forward ? b->len : 0;
  size_t start = line_start_pos(b, b->point);
  size_t end = line_end_pos(b, b->point);

  if (forward) {
    size_t line = end < b->len ? end + 1 : b->len;
    while (line < b->len) {
      if (b->text[line] == '\f') {
        target = line;
        break;
      }
      line = line_end_pos(b, line);
      if (line < b->len)
        line++;
    }
  } else {
    size_t prev_end = start;

    while (prev_end > 0) {
      size_t prev_start = line_start_pos(b, prev_end - 1);
      if (prev_start < b->len && b->text[prev_start] == '\f') {
        target = prev_start;
        break;
      }
      prev_end = prev_start;
    }
  }
  move_to(core, target, res);
}

static void move_command(SliceCore *core, const char *cmd, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t target = b->point;

  if (strcmp(cmd, "buffer end") == 0)
    target = b->len;
  else if (strcmp(cmd, "buffer start") == 0)
    target = 0;
  else if (strcmp(cmd, "line start") == 0)
    target = line_start_pos(b, b->point);
  else if (strcmp(cmd, "line end") == 0)
    target = line_end_pos(b, b->point);
  else if (strcmp(cmd, "forward char") == 0)
    target = utf8_next_pos(b->text, b->len, b->point);
  else if (strcmp(cmd, "backward char") == 0)
    target = utf8_prev_pos(b->text, b->point);
  else if (strcmp(cmd, "next line") == 0)
    target = next_line_pos(b, b->point);
  else if (strcmp(cmd, "previous line") == 0)
    target = prev_line_pos(b, b->point);
  move_to(core, target, res);
}

/* ------------------------------------------------------------------------- */
/* Line sorting (GAP-06: Bred sort buffer lines / sort lines) */

typedef struct {
  size_t start;
  size_t raw_len;
  size_t content_len;
  int orig;
} EditSortLine;

typedef struct {
  size_t base;
  size_t range_len;
  int trailing;
  const EditSortLine *lines;
  const size_t *new_starts;
  int n;
} EditSortMap;

static int edit_sort_content_cmp(const char *text, const EditSortLine *a,
                                 const EditSortLine *b)
{
  const unsigned char *ac = (const unsigned char *)(text + a->start);
  const unsigned char *bc = (const unsigned char *)(text + b->start);
  size_t min = a->content_len < b->content_len ? a->content_len
                                               : b->content_len;
  int cmp = min ? memcmp(ac, bc, min) : 0;

  if (cmp != 0)
    return cmp;
  if (a->content_len != b->content_len)
    return a->content_len < b->content_len ? -1 : 1;
  if (a->orig != b->orig)
    return a->orig < b->orig ? -1 : 1;
  return 0;
}

static void edit_sort_merge(const char *text, const EditSortLine *lines,
                            int *order, int *tmp, int lo, int mid, int hi)
{
  int i = lo, j = mid, k = lo;

  while (i < mid && j < hi) {
    if (edit_sort_content_cmp(text, &lines[order[i]], &lines[order[j]]) <= 0)
      tmp[k++] = order[i++];
    else
      tmp[k++] = order[j++];
  }
  while (i < mid)
    tmp[k++] = order[i++];
  while (j < hi)
    tmp[k++] = order[j++];
  for (i = lo; i < hi; i++)
    order[i] = tmp[i];
}

static void edit_sort_msort(const char *text, const EditSortLine *lines,
                            int *order, int *tmp, int lo, int hi)
{
  int mid;

  if (hi - lo < 2)
    return;
  mid = lo + (hi - lo) / 2;
  edit_sort_msort(text, lines, order, tmp, lo, mid);
  edit_sort_msort(text, lines, order, tmp, mid, hi);
  edit_sort_merge(text, lines, order, tmp, lo, mid, hi);
}

/* Stable merge order over line content using bytewise UTF-8 ordering; ties
 * preserve original index (stable, matching Bred sort). */
static void edit_sort_order(const char *text, const EditSortLine *lines, int n,
                            int *order)
{
  int *tmp;
  int i;

  if (n <= 1) {
    if (n == 1)
      order[0] = 0;
    return;
  }
  tmp = xmalloc((size_t)n * sizeof(*tmp));
  for (i = 0; i < n; i++)
    order[i] = i;
  edit_sort_msort(text, lines, order, tmp, 0, n);
  free(tmp);
}

static void edit_sort_split_range(const char *text, size_t len,
                                  EditSortLine **out_lines, int *out_n,
                                  int *out_trailing)
{
  int cap = 0, n = 0;
  EditSortLine *lines = NULL;
  size_t start = 0, i;
  int trailing = len > 0 && text[len - 1] == '\n';

#define EDIT_SORT_APPEND_LINE(END)                                          \
  do {                                                                      \
    size_t raw_len = (END) - start;                                         \
    size_t content_len = raw_len;                                           \
    if (content_len > 0 && text[(END) - 1] == '\r')                         \
      content_len--;                                                        \
    if (n == cap) {                                                         \
      cap = cap ? cap * 2 : 16;                                             \
      lines = xrealloc(lines, (size_t)cap * sizeof(*lines));                \
    }                                                                       \
    lines[n].start = start;                                                 \
    lines[n].raw_len = raw_len;                                             \
    lines[n].content_len = content_len;                                     \
    lines[n].orig = n;                                                      \
    n++;                                                                    \
  } while (0)

  for (i = 0; i < len; i++) {
    if (text[i] == '\n') {
      EDIT_SORT_APPEND_LINE(i);
      start = i + 1;
    }
  }
  if (start < len || !trailing)
    EDIT_SORT_APPEND_LINE(len);
#undef EDIT_SORT_APPEND_LINE
  if (n == 0) {
    if (cap == 0) {
      cap = 1;
      lines = xrealloc(lines, sizeof(*lines));
    }
    lines[0].start = 0;
    lines[0].raw_len = 0;
    lines[0].content_len = 0;
    lines[0].orig = 0;
    n = 1;
  }
  *out_lines = lines;
  *out_n = n;
  *out_trailing = trailing;
}

static char *edit_sort_build(const char *text, size_t len,
                             const EditSortLine *lines, int n, int trailing,
                             int *order, size_t **out_new_starts)
{
  size_t *new_starts = xmalloc((size_t)n * sizeof(*new_starts));
  char *out = xmalloc(len + 2);
  size_t pos = 0;
  int k;

  for (k = 0; k < n; k++) {
    const EditSortLine *line = &lines[order[k]];

    new_starts[line->orig] = pos;
    if (line->raw_len > 0) {
      memcpy(out + pos, text + line->start, line->raw_len);
      pos += line->raw_len;
    }
    if (k < n - 1 || trailing)
      out[pos++] = '\n';
  }
  out[pos] = '\0';
  *out_new_starts = new_starts;
  return out;
}

static size_t edit_sort_offset_map(size_t off, const EditSortMap *map)
{
  size_t rel, i;

  if (off < map->base)
    return off;
  if (off > map->base + map->range_len)
    off = map->base + map->range_len;
  rel = off - map->base;
  if (map->trailing && rel == map->range_len)
    return map->base + map->range_len;
  for (i = 0; i < (size_t)map->n; i++) {
    const EditSortLine *line = &map->lines[i];

    if (rel <= line->start + line->raw_len) {
      size_t within = rel > line->start ? rel - line->start : 0;
      size_t pos;

      if (within > line->raw_len)
        within = line->raw_len;
      pos = map->base + map->new_starts[i] + within;
      if (pos > map->base + map->range_len)
        pos = map->base + map->range_len;
      return pos;
    }
  }
  return map->base + map->range_len;
}

static size_t edit_sort_map_mark_fn(size_t off, const void *ctx)
{
  return edit_sort_offset_map(off, (const EditSortMap *)ctx);
}

static int edit_sort_core(SliceCore *core, int whole, SliceResult *res)
{
  Buffer *b = cur_buf(core);
  size_t start = 0, end, len, new_point, *new_starts = NULL;
  char *sorted;
  EditSortLine *lines = NULL;
  int n = 0, trailing = 0, *order = NULL, ok;
  EditSortMap map;

  if (b == NULL) {
    fail_result(res, "event needs an open buffer");
    return 0;
  }
  if (b->len > SLICE_EDIT_MAX_BYTES) {
    fail_result(res, "buffer too large for editing command");
    return 0;
  }
  end = b->len;
  if (!whole && b->has_mark && b->mark != b->point) {
    if (b->mark < b->point) {
      start = b->mark;
      end = b->point;
    }
    else {
      start = b->point;
      end = b->mark;
    }
  }
  len = end - start;
  edit_sort_split_range(b->text + start, len, &lines, &n, &trailing);
  order = xmalloc((size_t)n * sizeof(*order));
  edit_sort_order(b->text + start, lines, n, order);
  sorted = edit_sort_build(b->text + start, len, lines, n, trailing, order,
                           &new_starts);
  if (memcmp(sorted, b->text + start, len) == 0) {
    free(sorted);
    free(new_starts);
    free(order);
    free(lines);
    return 1;
  }
  map.base = start;
  map.range_len = len;
  map.trailing = trailing;
  map.lines = lines;
  map.new_starts = new_starts;
  map.n = n;
  new_point = edit_sort_offset_map(b->point, &map);
  ok = replace_range_mapped_core(core, b, start, end, sorted, len, new_point,
                                 edit_sort_map_mark_fn, &map, res);
  free(sorted);
  free(new_starts);
  free(order);
  free(lines);
  return ok;
}

static int handle_command(SliceCore *core, const SliceEvent *ev,
                          SliceResult *res)
{
  const char *cmd = ev->s1 ? ev->s1 : "";
  const char *arg0 = ev->argc > 0 ? ev->args[0] : NULL;
  Buffer *b;

  set_command(res, cmd);
  if (strcmp(cmd, "complete") != 0)
    complete_reset(core);
  if (strcmp(cmd, "save") == 0)
    return save_into(core, arg0, res);
  if (strcmp(cmd, "open") == 0) {
    if (arg0 == NULL) {
      fail_result(res, "open command needs a path");
      return 0;
    }
    return open_into(core, arg0, res);
  }
  if (strcmp(cmd, "line end") == 0 || strcmp(cmd, "line start") == 0 ||
      strcmp(cmd, "buffer end") == 0 || strcmp(cmd, "buffer start") == 0 ||
      strcmp(cmd, "forward char") == 0 || strcmp(cmd, "backward char") == 0 ||
      strcmp(cmd, "next line") == 0 || strcmp(cmd, "previous line") == 0) {
    if (!require_buffer(core, res))
      return 0;
    move_command(core, cmd, res);
    return 1;
  }
  if (strcmp(cmd, "page forward") == 0 ||
      strcmp(cmd, "page backward") == 0) {
    if (!require_buffer(core, res))
      return 0;
    page_move_core(core, strcmp(cmd, "page forward") == 0, res);
    return 1;
  }
  if (strcmp(cmd, "select all") == 0) {
    if (!require_buffer(core, res))
      return 0;
    set_selection_core(core, 0, (long)cur_buf(core)->len, res);
    return 1;
  }
  if (strcmp(cmd, "toggle overwrite") == 0) {
    if (!require_buffer(core, res))
      return 0;
    toggle_overwrite_core(core, res);
    return 1;
  }
  if (strcmp(cmd, "set-point") == 0) {
    long target = 0;
    char *end = NULL;

    if (!require_buffer(core, res))
      return 0;
    if (arg0 == NULL || arg0[0] == '\0') {
      fail_result(res, "set-point needs an offset");
      return 0;
    }
    errno = 0;
    target = strtol(arg0, &end, 10);
    if (errno != 0 || end == arg0 || *end != '\0' || target < 0) {
      fail_result(res, "set-point offset must be a non-negative integer");
      return 0;
    }
    move_to(core, (size_t)target, res);
    return 1;
  }
  if (strcmp(cmd, "undo") == 0) {
    if (!require_buffer(core, res))
      return 0;
    undo_or_redo(core, 0, res);
    return 1;
  }
  if (strcmp(cmd, "redo") == 0) {
    if (!require_buffer(core, res))
      return 0;
    undo_or_redo(core, 1, res);
    return 1;
  }
  if (strcmp(cmd, "complete") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return complete_core(core, res);
  }
  if (strcmp(cmd, "newline") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_newline_core(core, res);
  }
  if (strcmp(cmd, "new line") == 0 || strcmp(cmd, "new-line") == 0) {
    set_command(res, "new line");
    if (!require_buffer(core, res))
      return 0;
    return edit_newline_core(core, res);
  }
  if (strcmp(cmd, "open line") == 0 || strcmp(cmd, "open-line") == 0) {
    set_command(res, "open line");
    if (!require_buffer(core, res))
      return 0;
    return edit_open_line_core(core, res);
  }
  if (strcmp(cmd, "new line and indent") == 0 ||
      strcmp(cmd, "new-line-and-indent") == 0) {
    set_command(res, "new line and indent");
    if (!require_buffer(core, res))
      return 0;
    return edit_newline_and_indent_core(core, res, ev->args, ev->argc);
  }
  if (strcmp(cmd, "insert /") == 0 || strcmp(cmd, "insert-slash") == 0) {
    set_command(res, "insert /");
    if (!require_buffer(core, res))
      return 0;
    return edit_insert_slash_core(core, res, ev->args, ev->argc);
  }
  if (strcmp(cmd, "self insert and indent") == 0 ||
      strcmp(cmd, "self-insert-and-indent") == 0) {
    set_command(res, "self insert and indent");
    if (!require_buffer(core, res))
      return 0;
    return edit_self_insert_and_indent_core(core, res, ev->args, ev->argc);
  }
  if (strcmp(cmd, "insert") == 0 || strcmp(cmd, "insert-tab") == 0) {
    const char *text = arg0;

    if (!require_buffer(core, res))
      return 0;
    if (strcmp(cmd, "insert-tab") == 0)
      text = "\t";
    else if (text == NULL)
      text = "";
    return insert_text_core(core, text, res);
  }
  if (strcmp(cmd, "delete-backward") == 0) {
    if (!require_buffer(core, res))
      return 0;
    delete_backward(core, res);
    return 1;
  }
  if (strcmp(cmd, "delete-char") == 0) {
    if (!require_buffer(core, res))
      return 0;
    delete_forward(core, res);
    return 1;
  }
  if (strcmp(cmd, "search") == 0) {
    if (!require_buffer(core, res))
      return 0;
    search_start(core, res);
    return 1;
  }
  if (strcmp(cmd, "prompt-open") == 0) {
    prompt_start_open(core, res);
    return 1;
  }
  if (strcmp(cmd, "set-selection") == 0) {
    long anchor = 0;
    long point = 0;
    char *end = NULL;

    if (!require_buffer(core, res))
      return 0;
    if (ev->argc < 2) {
      fail_result(res, "set-selection needs anchor and point");
      return 0;
    }
    errno = 0;
    anchor = strtol(ev->args[0], &end, 10);
    if (errno != 0 || end == ev->args[0] || *end != '\0' || anchor < 0) {
      fail_result(res, "set-selection offsets must be non-negative integers");
      return 0;
    }
    errno = 0;
    point = strtol(ev->args[1], &end, 10);
    if (errno != 0 || end == ev->args[1] || *end != '\0' || point < 0) {
      fail_result(res, "set-selection offsets must be non-negative integers");
      return 0;
    }
    set_selection_core(core, anchor, point, res);
    return 1;
  }
  if (strcmp(cmd, "set-mark") == 0 || strcmp(cmd, "mark-set") == 0 ||
      strcmp(cmd, "set mark") == 0) {
    if (!require_buffer(core, res))
      return 0;
    set_mark_core(core, res);
    return 1;
  }
  if (strcmp(cmd, "unset-mark") == 0 || strcmp(cmd, "clear-mark") == 0 ||
      strcmp(cmd, "mark-unset") == 0 || strcmp(cmd, "unset mark") == 0) {
    if (!require_buffer(core, res))
      return 0;
    clear_mark_core(core, res);
    return 1;
  }
  if (strcmp(cmd, "mark-exchange") == 0 || strcmp(cmd, "exchange-mark") == 0 ||
      strcmp(cmd, "mark exchange") == 0) {
    if (!require_buffer(core, res))
      return 0;
    mark_exchange_core(core, res);
    return 1;
  }
  if (strcmp(cmd, "copy") == 0 || strcmp(cmd, "copy-region") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return copy_region_core(core, 0, res);
  }
  if (strcmp(cmd, "cut") == 0 || strcmp(cmd, "cut-region") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return copy_region_core(core, 1, res);
  }
  if (strcmp(cmd, "yank") == 0 || strcmp(cmd, "paste") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return yank_core(core, res);
  }
  if (strcmp(cmd, "yank-text") == 0 ||
      strcmp(cmd, "paste-text") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_yank_text_core(core, arg0 ? arg0 : "", res);
  }
  if (strcmp(cmd, "yank-roll") == 0 || strcmp(cmd, "paste-roll") == 0 ||
      strcmp(cmd, "yank roll") == 0 || strcmp(cmd, "paste roll") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return yank_roll_core(core, res);
  }
  if (strcmp(cmd, "delete next word") == 0) {
    if (!require_buffer(core, res))
      return 0;
    set_command(res, "delete next word");
    return edit_delete_word_core(core, 1, 1, res);
  }
  if (strcmp(cmd, "delete previous word") == 0) {
    if (!require_buffer(core, res))
      return 0;
    set_command(res, "delete previous word");
    return edit_delete_word_core(core, 0, 1, res);
  }
  if (strcmp(cmd, "capitalize word") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_case_word_core(core, 0, res);
  }
  if (strcmp(cmd, "lowercase word") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_case_word_core(core, 1, res);
  }
  if (strcmp(cmd, "uppercase word") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_case_word_core(core, 2, res);
  }
  if (strcmp(cmd, "transpose words") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_transpose_words_core(core, res);
  }
  if (strcmp(cmd, "transpose chars") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_transpose_chars_core(core, res);
  }
  if (strcmp(cmd, "sort buffer lines") == 0 ||
      strcmp(cmd, "sort lines") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_sort_core(core, strcmp(cmd, "sort buffer lines") == 0, res);
  }
  if (strcmp(cmd, "cut-line") == 0 || strcmp(cmd, "cut line") == 0 ||
      strcmp(cmd, "kill-line") == 0 || strcmp(cmd, "kill line") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_kill_line_core(core, res);
  }
  if (strcmp(cmd, "clear") == 0 || strcmp(cmd, "clear-buffer") == 0) {
    if (!require_buffer(core, res))
      return 0;
    return edit_clear_text_core(core, res);
  }
  if (strcmp(cmd, "set-text") == 0) {
    long point = 0;
    char *end = NULL;

    if (!require_buffer(core, res))
      return 0;
    if (arg0 == NULL)
      arg0 = "";
    if (ev->argc >= 2 && ev->args[1] != NULL && ev->args[1][0] != '\0') {
      errno = 0;
      point = strtol(ev->args[1], &end, 10);
      if (errno != 0 || end == ev->args[1] || *end != '\0' || point < 0) {
        fail_result(res, "set-text point must be a non-negative integer");
        return 0;
      }
    }
    return edit_set_text_core(core, arg0, (size_t)point, res);
  }
  if (strcmp(cmd, "echo") == 0) {
    SliceEffect *e = add_effect(res, "echo");

    if (e != NULL)
      effect_arg(e, val_string(arg0 ? arg0 : ""));
    echo_set(core, arg0 ? arg0 : "", res);
    return 1;
  }
  if (strcmp(cmd, "quit") == 0) {
    SliceEffect *e = add_effect(res, "quit");

    if (e != NULL)
      effect_arg(e, val_string(""));
    core->quit = 1;
    return 1;
  }
  b = cur_buf(core);
  (void)b;
  fail_result(res, "unsupported command: %s", cmd);
  return 0;
}

/* ------------------------------------------------------------------------- */
/* Public lifecycle and dispatch */

SliceCore *slice_new(const char *work_root)
{
  SliceCore *core = xmalloc(sizeof(*core));

  memset(core, 0, sizeof(*core));
  core->work_root = (work_root != NULL && work_root[0] != '\0')
                        ? xstrdup(work_root)
                        : NULL;
  core->current = -1;
  core->next_id = 1;
  core->cols = 80;
  core->rows = 24;
  core->prompt_text[0] = '\0';
  snprintf(core->prompt_kind, sizeof(core->prompt_kind), "minibuffer");
  return core;
}

void slice_free(SliceCore *core)
{
  int i;

  if (core == NULL)
    return;
  complete_reset(core);
  for (i = 0; i < core->nbuffers; i++)
    buffer_free(&core->buffers[i]);
  for (i = 0; i < core->nkill; i++)
    free(core->kill_ring[i].text);
  free(core->work_root);
  free(core);
}

int slice_apply(SliceCore *core, const SliceEvent *event, SliceResult *res)
{
  int ok = 1;
  int clear_echo;
  char old_echo[256];
  unsigned long old_touch;

  result_clear(res);
  res->ok = 1;
  snprintf(res->command, sizeof(res->command), "none");
  if (event->type != SLICE_EVENT_KEY && event->type != SLICE_EVENT_COMMAND)
    complete_reset(core);
  /* Todo 134: user key/text/command/save input clears a stale prior echo
   * after the handler runs; handlers can still inspect/update echo while
   * handling, and an explicit echo_set in this apply is kept. */
  clear_echo = event->type == SLICE_EVENT_KEY ||
               event->type == SLICE_EVENT_TYPE ||
               event->type == SLICE_EVENT_COMMAND ||
               event->type == SLICE_EVENT_SAVE;
  snprintf(old_echo, sizeof(old_echo), "%s", core->echo);
  old_touch = core->echo_touch;
  switch (event->type) {
  case SLICE_EVENT_OPEN:
    set_command(res, "open");
    ok = open_into(core, event->s1 ? event->s1 : "", res);
    break;
  case SLICE_EVENT_KEY:
    ok = handle_key(core, event->s1 ? event->s1 : "", event->u, res);
    break;
  case SLICE_EVENT_TYPE:
    core->last_kill_line = 0;
    core->last_yank = 0;
    if (core->prompt_active) {
      prompt_insert(core, event->s1 ? event->s1 : "", res);
      ok = 1;
    }
    else if (!require_buffer(core, res))
      ok = 0;
    else {
      const char *text = event->s1 ? event->s1 : "";

      set_command(res, "insert");
      if (strcmp(text, "/") == 0) {
        set_command(res, "insert /");
        ok = edit_insert_slash_core(core, res, NULL, 0);
      }
      else if (strcmp(text, "}") == 0 &&
               edit_allows_self_indent(cur_buf(core))) {
        set_command(res, "self insert and indent");
        ok = edit_self_insert_and_indent_core(core, res, NULL, 0);
      }
      else
        ok = insert_text_core(core, text, res);
    }
    break;
  case SLICE_EVENT_SAVE:
    set_command(res, "save");
    ok = save_into(core, event->s1, res);
    break;
  case SLICE_EVENT_RESIZE:
    if (event->i1 < 1 || event->i2 < 1) {
      set_command(res, "resize");
      fail_result(res, "resize requires positive cols and rows");
      ok = 0;
    }
    else {
      char old_size[64];
      char new_size[64];
      SliceEffect *e;

      set_command(res, "resize");
      snprintf(old_size, sizeof(old_size), "%dx%d", core->cols, core->rows);
      snprintf(new_size, sizeof(new_size), "%dx%d", event->i1, event->i2);
      core->cols = event->i1;
      core->rows = event->i2;
      e = add_effect(res, "resize");
      if (e != NULL) {
        effect_arg(e, val_int(event->i1));
        effect_arg(e, val_int(event->i2));
      }
      result_diff(res, "viewport.size", val_string(old_size),
                  val_string(new_size));
    }
    break;
  case SLICE_EVENT_INJECT: {
    SliceEffect *e;

    set_command(res, "inject");
    e = add_effect(res, "inject");
    if (e != NULL) {
      const char *kind = event->s1 ? event->s1 : "";
      const char *id = event->s2 ? event->s2 : "";

      effect_arg(e, val_string(kind));
      effect_arg(e, val_string(id));
      if (strcmp(kind, "lsp") == 0) {
        effect_arg(e, val_string(event->s3 ? event->s3 : ""));
        effect_arg(e, val_string(event->s4 ? event->s4 : ""));
      }
      else
        effect_arg(e, val_string(event->s3 ? event->s3 : ""));
    }
    break;
  }
  case SLICE_EVENT_COMMAND:
    ok = handle_command(core, event, res);
    break;
  case SLICE_EVENT_QUIT: {
    SliceEffect *e;

    set_command(res, "quit");
    e = add_effect(res, "quit");
    if (e != NULL)
      effect_arg(e, val_string(""));
    core->quit = 1;
    break;
  }
  }
  if (clear_echo && core->echo_touch == old_touch &&
      strcmp(core->echo, old_echo) == 0 && core->echo[0] != '\0')
    echo_set(core, "", res);
  res->ok = ok;
  return ok;
}

/* Convenience event constructors */

static SliceEvent event_zero(SliceEventType type)
{
  SliceEvent ev;

  memset(&ev, 0, sizeof(ev));
  ev.type = type;
  return ev;
}

SliceEvent slice_event_open(const char *path)
{
  SliceEvent ev = event_zero(SLICE_EVENT_OPEN);

  ev.s1 = path;
  return ev;
}

SliceEvent slice_event_key(const char *seq)
{
  SliceEvent ev = event_zero(SLICE_EVENT_KEY);

  ev.s1 = seq;
  return ev;
}

SliceEvent slice_event_type(const char *text)
{
  SliceEvent ev = event_zero(SLICE_EVENT_TYPE);

  ev.s1 = text;
  return ev;
}

SliceEvent slice_event_save(const char *path)
{
  SliceEvent ev = event_zero(SLICE_EVENT_SAVE);

  ev.s1 = path;
  return ev;
}

SliceEvent slice_event_resize(int cols, int rows)
{
  SliceEvent ev = event_zero(SLICE_EVENT_RESIZE);

  ev.i1 = cols;
  ev.i2 = rows;
  return ev;
}

SliceEvent slice_event_command(const char *name, const char **args, int argc)
{
  SliceEvent ev = event_zero(SLICE_EVENT_COMMAND);
  int i;

  ev.s1 = name;
  if (argc > SLICE_MAX_ARGS)
    argc = SLICE_MAX_ARGS;
  ev.argc = argc;
  for (i = 0; i < argc; i++)
    ev.args[i] = args ? args[i] : NULL;
  return ev;
}

SliceEvent slice_event_quit(void)
{
  return event_zero(SLICE_EVENT_QUIT);
}

int slice_open(SliceCore *core, const char *path, SliceResult *res)
{
  SliceEvent ev = slice_event_open(path);

  return slice_apply(core, &ev, res);
}

int slice_open_text(SliceCore *core, const char *name, const char *text,
                    SliceResult *res)
{
  int ok;

  result_clear(res);
  res->ok = 1;
  snprintf(res->command, sizeof(res->command), "open-text");
  ok = open_text_core(core, name, text, res);
  res->ok = ok;
  return ok;
}

int slice_save(SliceCore *core, const char *path, SliceResult *res)
{
  SliceEvent ev = slice_event_save(path);

  return slice_apply(core, &ev, res);
}

int slice_key(SliceCore *core, const char *seq, SliceResult *res)
{
  return slice_key_arg(core, seq, 0, res);
}

int slice_key_arg(SliceCore *core, const char *seq, int u, SliceResult *res)
{
  SliceEvent ev = slice_event_key(seq);

  ev.u = u;
  return slice_apply(core, &ev, res);
}

int slice_insert(SliceCore *core, const char *text, SliceResult *res)
{
  SliceEvent ev = slice_event_type(text);

  return slice_apply(core, &ev, res);
}

int slice_command(SliceCore *core, const char *name, const char **args,
                  int argc, SliceResult *res)
{
  SliceEvent ev = slice_event_command(name, args, argc);

  return slice_apply(core, &ev, res);
}

/* ------------------------------------------------------------------------- */
/* State accessors */

int slice_buffer_count(const SliceCore *core)
{
  return core ? core->nbuffers : 0;
}

const char *slice_buffer_name(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return "";
  return core->buffers[index].name;
}

const char *slice_buffer_mode(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return "";
  return core->buffers[index].mode;
}

const char *slice_buffer_text(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return "";
  return core->buffers[index].text;
}

int slice_buffer_modified(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return core->buffers[index].modified;
}

int slice_buffer_overwrite(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return core->buffers[index].overwrite;
}

int slice_buffer_id(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return core->buffers[index].id;
}

int slice_buffer_point(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return (int)core->buffers[index].point;
}

int slice_buffer_has_mark(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return core->buffers[index].has_mark;
}

int slice_buffer_mark(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return (int)core->buffers[index].mark;
}

int slice_buffer_mark_active(const SliceCore *core, int index)
{
  if (core == NULL || index < 0 || index >= core->nbuffers)
    return 0;
  return core->buffers[index].has_mark &&
         core->buffers[index].mark_active;
}

int slice_current_index(const SliceCore *core)
{
  return core ? core->current : -1;
}

const char *slice_current_name(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->name : "";
}

const char *slice_current_text(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->text : "";
}

int slice_current_modified(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->modified : 0;
}

int slice_current_overwrite(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->overwrite : 0;
}

size_t slice_point(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->point : 0;
}

int slice_has_mark(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->has_mark : 0;
}

size_t slice_mark(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? b->mark : 0;
}

int slice_mark_active(const SliceCore *core)
{
  Buffer *b = core ? cur_buf((SliceCore *)core) : NULL;

  return b ? (b->has_mark && b->mark_active) : 0;
}

const char *slice_echo(const SliceCore *core)
{
  return core ? core->echo : "";
}

int slice_kill_ring_count(const SliceCore *core)
{
  return core ? core->nkill : 0;
}

const char *slice_kill_ring_head(const SliceCore *core, size_t *len)
{
  if (len)
    *len = 0;
  if (core == NULL || core->nkill <= 0 || core->kill_ring[0].text == NULL)
    return "";
  if (len)
    *len = core->kill_ring[0].len;
  return core->kill_ring[0].text;
}


const char *slice_kill_ring_entry(const SliceCore *core, int index,
                                  size_t *len)
{
  if (core == NULL || index < 0 || index >= core->nkill) {
    if (len != NULL)
      *len = 0;
    return NULL;
  }
  if (len != NULL)
    *len = core->kill_ring[index].len;
  return core->kill_ring[index].text != NULL ? core->kill_ring[index].text : "";
}

int slice_prompt_active(const SliceCore *core)
{
  return core ? core->prompt_active : 0;
}

const char *slice_prompt_kind(const SliceCore *core)
{
  return core ? core->prompt_kind : "minibuffer";
}

const char *slice_prompt_text(const SliceCore *core)
{
  return core ? core->prompt_text : "";
}

int slice_search_active(const SliceCore *core)
{
  return core ? core->search_active : 0;
}

int slice_search_failed(const SliceCore *core)
{
  return core ? core->search_failed : 0;
}

int slice_search_has_match(const SliceCore *core)
{
  return core ? core->search_has_match : 0;
}

size_t slice_search_match_start(const SliceCore *core)
{
  return core ? core->search_match_start : 0;
}

size_t slice_search_match_end(const SliceCore *core)
{
  return core ? core->search_match_end : 0;
}

int slice_cols(const SliceCore *core)
{
  return core ? core->cols : 80;
}

int slice_rows(const SliceCore *core)
{
  return core ? core->rows : 24;
}

int slice_quit_requested(const SliceCore *core)
{
  return core ? core->quit : 0;
}
