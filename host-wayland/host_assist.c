/* Assist sidebar shell + bounded contextual summary model (todo 026/027).
 * Host-only right column beside the focused pane; no service/context state,
 * no subprocesses/git on the redraw path, log-safe structural diagnostics. */
#include "host_internal.h"

#define HOST_ASSIST_PAGE_SCAN_LINES 4096

/* ---------- small bounded helpers ---------- */

static uint64_t assist_hash_bytes(uint64_t h, const void *data, size_t len) {
  const unsigned char *p = data;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= (uint64_t)p[i];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint64_t assist_hash_i64(uint64_t h, long long v) {
  return assist_hash_bytes(h, &v, sizeof(v));
}

static uint64_t assist_hash_str(uint64_t h, const char *s) {
  size_t len;

  if (!s)
    return assist_hash_bytes(h, "\x00", 1);
  len = strlen(s);
  h = assist_hash_bytes(h, &len, sizeof(len));
  return assist_hash_bytes(h, s, len);
}

static uint64_t assist_hash_text_sample(uint64_t h, const char *text) {
  size_t len;

  if (!text)
    return assist_hash_bytes(h, "\x00", 1);
  len = strlen(text);
  h = assist_hash_i64(h, (long long)len);
  if (len <= 8192)
    return assist_hash_bytes(h, text, len);
  h = assist_hash_bytes(h, text, 2048);
  return assist_hash_bytes(h, text + len - 2048, 2048);
}

static size_t assist_utf8_step(const char *s, size_t len) {
  unsigned char c;
  size_t n = 1;
  size_t i;

  if (!s || len == 0)
    return 0;
  c = (unsigned char)s[0];
  if ((c & 0xE0) == 0xC0)
    n = 2;
  else if ((c & 0xF0) == 0xE0)
    n = 3;
  else if ((c & 0xF8) == 0xF0)
    n = 4;
  if (n > len)
    return 1;
  for (i = 1; i < n; i++) {
    if (((unsigned char)s[i] & 0xC0) != 0x80)
      return 1;
  }
  return n;
}

static void assist_clean_copy(const char *src, char *dst, size_t cap) {
  size_t used = 0;
  const unsigned char *p = (const unsigned char *)(src ? src : "");

  if (!dst || cap == 0)
    return;
  while (*p && used + 1 < cap) {
    unsigned char c = *p++;

    if (c == '\n' || c == '\r' || c == '\t')
      c = ' ';
    else if (c < 0x20 || c == 0x7f)
      c = ' ';
    dst[used++] = (char)c;
  }
  dst[used] = '\0';
}

/* Clean and fit a line/row to a column budget. UTF-8 safe; truncates with a
 * bounded ellipsis when it would exceed the column width. */
static void assist_fit_text_cols(const char *src, char *dst, size_t cap,
                                 int maxcols) {
  char tmp[HOST_ASSIST_LINE_CAP];
  size_t len;
  size_t i = 0;
  size_t out = 0;
  int width = 0;
  int limit;

  if (!dst || cap == 0)
    return;
  dst[0] = '\0';
  assist_clean_copy(src, tmp, sizeof(tmp));
  if (maxcols <= 0) {
    snprintf(dst, cap, "%s", tmp);
    return;
  }
  len = strlen(tmp);
  while (i < len) {
    size_t step = assist_utf8_step(tmp + i, len - i);

    if (step < 1)
      step = 1;
    width += display_width_segment(tmp + i, step, NULL);
    i += step;
  }
  if (width <= maxcols) {
    snprintf(dst, cap, "%s", tmp);
    return;
  }
  limit = maxcols - 3;
  if (limit < 1)
    limit = 1;
  i = 0;
  width = 0;
  while (i < len) {
    size_t step = assist_utf8_step(tmp + i, len - i);
    int w;

    if (step < 1)
      step = 1;
    w = display_width_segment(tmp + i, step, NULL);
    if (width + w > limit)
      break;
    if (out + step + 3 >= cap)
      break;
    memcpy(dst + out, tmp + i, step);
    out += step;
    width += w;
    i += step;
  }
  if (out + 3 < cap) {
    memcpy(dst + out, "...", 3);
    out += 3;
  }
  dst[out] = '\0';
}

static void assist_fit_text(const HostAssist *a, const char *src, char *dst,
                            size_t cap) {
  int maxcols = (a && a->text_cols > 0) ? a->text_cols
              : ((a && a->sidebar_cols > 0) ? a->sidebar_cols - 1 : 0);

  assist_fit_text_cols(src, dst, cap, maxcols);
}

/* ---------- persistent per-section scroll map ---------- */

static int assist_scroll_lookup(const HostAssist *a, const char *key) {
  int i;

  if (!a || !key || !key[0])
    return 0;
  for (i = 0; i < a->n_scrolls; i++) {
    if (strcmp(a->scrolls[i].key, key) == 0)
      return a->scrolls[i].scroll;
  }
  return 0;
}

static void assist_scroll_store(HostAssist *a, const char *key, int scroll) {
  int i;

  if (!a || !key || !key[0])
    return;
  for (i = 0; i < a->n_scrolls; i++) {
    if (strcmp(a->scrolls[i].key, key) == 0) {
      a->scrolls[i].scroll = scroll;
      return;
    }
  }
  if (a->n_scrolls < HOST_ASSIST_MAX_SCROLLS) {
    snprintf(a->scrolls[a->n_scrolls].key,
             sizeof(a->scrolls[a->n_scrolls].key), "%s", key);
    a->scrolls[a->n_scrolls].scroll = scroll;
    a->n_scrolls++;
    return;
  }
  for (i = 1; i < a->n_scrolls; i++)
    a->scrolls[i - 1] = a->scrolls[i];
  snprintf(a->scrolls[a->n_scrolls - 1].key,
           sizeof(a->scrolls[a->n_scrolls - 1].key), "%s", key);
  a->scrolls[a->n_scrolls - 1].scroll = scroll;
}

/* ---------- bounded line model ---------- */

static HostAssistLine *assist_append_line(HostAssist *a, int kind,
                                          const char *text) {
  HostAssistLine *ln;
  int limit = HOST_ASSIST_MAX_LINES;

  if (!a)
    return NULL;
  if (a->footer_reserve > 0)
    limit -= a->footer_reserve;
  if (a->n_lines >= limit)
    return NULL;
  ln = &a->lines[a->n_lines];
  memset(ln, 0, sizeof(*ln));
  ln->kind = kind;
  ln->section = -1;
  ln->row = -1;
  ln->primary_cell = -1;
  assist_fit_text(a, text, ln->text, sizeof(ln->text));
  a->n_lines++;
  return ln;
}

static void assist_add_line(HostAssist *a, int kind, const char *text) {
  (void)assist_append_line(a, kind, text);
}

static void assist_add_section(HostAssist *a, const char *label) {
  if (!a || a->n_sections >= HOST_ASSIST_MAX_LINES)
    return;
  a->n_sections++;
  assist_add_line(a, HOST_ASSIST_LINE_SECTION, label);
}

static void assist_addf(HostAssist *a, int kind, const char *fmt, ...) {
  char buf[HOST_ASSIST_LINE_CAP];
  va_list ap;

  va_start(ap, fmt);
  vsnprintf(buf, sizeof(buf), fmt, ap);
  va_end(ap);
  assist_add_line(a, kind, buf);
}

/* Bred assist.mjs renders `<span class="assist-mode">Code</span> Mode` as the
 * sidebar header (mode name in --clr-syntax0, " Mode" normal, no "Assist"
 * heading). Mark the mode-name byte prefix on the header line for draw. */
static HostAssistLine *assist_add_mode_header(HostAssist *a, const char *mode) {
  char clean[128];
  char text[HOST_ASSIST_LINE_CAP];
  HostAssistLine *ln;
  size_t prefix;

  assist_clean_copy(mode && mode[0] ? mode : "No view", clean, sizeof(clean));
  snprintf(text, sizeof(text), "%s Mode", clean);
  ln = assist_append_line(a, HOST_ASSIST_LINE_HEADER, text);
  if (!ln)
    return NULL;
  prefix = strlen(clean);
  if (prefix > strlen(ln->text))
    prefix = strlen(ln->text);
  ln->name_len = (int)prefix;
  return ln;
}

/* Per-keyed-section builder: rows are collected boundedly, then the heading
 * and visible window are appended to the flat line list. */
typedef struct {
  char text[HOST_ASSIST_LINE_CAP];
  int kind;
  int current;
  int name_len;
  int action_kind;
  int action_index;
  int filter_state; /* -1 none, 0 all lanes, 1 active lanes only */
  char filter_key[HOST_ASSIST_VIEW_CAP];
  char trailing_mark[8];
  char action_target[HOST_ASSIST_ACTION_TARGET_CAP];
  char action_ref[HOST_ASSIST_ACTION_REF_CAP];
} AssistRow;

typedef struct {
  HostAssist *a;
  int sec;
  int n;
  int fill;
  int fill_total;
  int fill_window;
  int fill_start;
  int fill_end;
  int fill_next;
  AssistRow rows[HOST_ASSIST_SECTION_ROW_CAP];
} AssistSec;

static HostAssistFillPlan *assist_fill_plan_find(HostAssist *a,
                                                 const char *key) {
  int i;

  if (!a || !key)
    return NULL;
  for (i = 0; i < a->n_fill_plans; i++) {
    if (strcmp(a->fill_plans[i].key, key) == 0)
      return &a->fill_plans[i];
  }
  return NULL;
}

static HostAssistSection *assist_sec_begin(HostAssist *a, AssistSec *b,
                                           const char *key,
                                           const char *heading,
                                           int window_rows) {
  HostAssistSection *s;
  int idx;

  memset(b, 0, sizeof(*b));
  b->a = a;
  b->sec = -1;
  if (!a || a->n_key_sections >= HOST_ASSIST_MAX_SECTIONS)
    return NULL;
  idx = a->n_key_sections++;
  s = &a->sections[idx];
  memset(s, 0, sizeof(*s));
  snprintf(s->key, sizeof(s->key), "%s", key ? key : "");
  snprintf(s->heading, sizeof(s->heading), "%s", heading ? heading : "");
  s->scroll = assist_scroll_lookup(a, s->key);
  s->current = -1;
  s->heading_line = -1;
  s->first_row_line = -1;
  b->sec = idx;
  b->fill = window_rows < 0;
  if (!b->fill) {
    s->window_rows = window_rows;
    return s;
  }
  if (a->fill_measure) {
    s->window_rows = 0;
    return s;
  }
  {
    HostAssistFillPlan *plan = assist_fill_plan_find(a, s->key);
    int max_scroll;
    int scroll;

    b->fill_total = plan ? plan->total : 0;
    b->fill_window = plan ? plan->window : 0;
    if (b->fill_total > 0 && b->fill_window < 1)
      b->fill_window = 1;
    if (b->fill_window > b->fill_total)
      b->fill_window = b->fill_total;
    s->window_rows = b->fill_window;
    s->n_rows = b->fill_total;
    max_scroll = b->fill_total > b->fill_window
                     ? b->fill_total - b->fill_window : 0;
    scroll = s->scroll;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (scroll < 0)
      scroll = 0;
    s->scroll = scroll;
    assist_scroll_store(a, s->key, scroll);
    b->fill_start = scroll;
    b->fill_end = scroll + b->fill_window;
    if (b->fill_end > b->fill_total)
      b->fill_end = b->fill_total;
    if (b->fill_end < b->fill_start)
      b->fill_end = b->fill_start;
  }
  return s;
}

static AssistRow *assist_sec_row(AssistSec *b, int kind, const char *text,
                                 int current, int action_kind, int action_index,
                                 const char *target, const char *ref) {
  AssistRow *r;

  if (!b || b->sec < 0)
    return NULL;
  if (b->fill) {
    HostAssistSection *s = &b->a->sections[b->sec];
    int ordinal = b->fill_next++;

    if (current && s->current < 0)
      s->current = ordinal;
    if (b->a->fill_measure)
      return NULL;
    if (ordinal < b->fill_start || ordinal >= b->fill_end)
      return NULL;
  }
  if (b->n >= HOST_ASSIST_SECTION_ROW_CAP)
    return NULL;
  r = &b->rows[b->n++];
  memset(r, 0, sizeof(*r));
  r->kind = kind;
  assist_clean_copy(text ? text : "", r->text, sizeof(r->text));
  r->current = current ? 1 : 0;
  r->action_kind = action_kind;
  r->action_index = action_index;
  r->filter_state = -1;
  if (target)
    assist_clean_copy(target, r->action_target, sizeof(r->action_target));
  if (ref)
    assist_clean_copy(ref, r->action_ref, sizeof(r->action_ref));
  return r;
}

/* Right-align one small trailing glyph on a content row, reserving a space
 * from the row text so long titles never collide with it. */
static int assist_place_trailing_glyph(HostAssist *a, HostAssistLine *ln,
                                       const char *source_text,
                                       const char *glyph) {
  char fitted[HOST_ASSIST_LINE_CAP];
  int maxcols;
  int budget;
  int width;
  int target_col;
  int pad;
  size_t used;
  size_t glen;

  if (!a || !ln || !glyph || !glyph[0])
    return -1;
  maxcols = a->text_cols > 0 ? a->text_cols
           : (a->sidebar_cols > 0 ? a->sidebar_cols - 1 : 0);
  if (maxcols < 3)
    return -1;
  if (maxcols > HOST_ASSIST_LINE_CAP - 8)
    maxcols = HOST_ASSIST_LINE_CAP - 8;
  budget = maxcols - 2;
  if (budget < 1)
    budget = 1;
  assist_fit_text_cols(source_text && source_text[0] ? source_text : ln->text,
                       fitted, sizeof(fitted), budget);
  width = display_width_segment(fitted, strlen(fitted), NULL);
  target_col = maxcols - 1;
  pad = target_col - width;
  if (pad < 1)
    pad = 1;
  used = (size_t)snprintf(ln->text, sizeof(ln->text), "%s", fitted);
  glen = strlen(glyph);
  if (used + (size_t)pad + glen + 1 > sizeof(ln->text)) {
    if (used + glen + 1 > sizeof(ln->text))
      return -1;
    pad = (int)(sizeof(ln->text) - used - glen - 1);
    target_col = width + pad;
  }
  if (pad > 0) {
    memset(ln->text + used, ' ', (size_t)pad);
    used += (size_t)pad;
  }
  memcpy(ln->text + used, glyph, glen);
  used += glen;
  ln->text[used] = '\0';
  return target_col;
}

static void assist_seed_cell_target(HostAssistCell *c, const char *target) {
  const char *p;

  if (!c || !target)
    return;
  snprintf(c->target, sizeof(c->target), "%s", target);
  c->target_len = (int)strlen(c->target);
  p = c->target;
  while (*p) {
    c->target_fp ^= (unsigned char)*p++;
    c->target_fp *= 1099511628211ULL;
  }
}

/* Append Bred's `code subagents filter` glyph right-aligned on the Main row
 * and record just the glyph as a clickable content cell. The row itself keeps
 * its session-selection action; pointer hit-testing checks the cell first. */
static void assist_attach_code_filter(HostAssist *a, HostAssistLine *ln,
                                      int line_idx, int active,
                                      const char *key,
                                      const char *source_text) {
  const char *glyph = active ? "\xE2\x96\xBD" : "\xE2\x89\xA1";
  int col;
  HostAssistCell *c;

  if (!a || !ln || !key || !key[0] || a->n_cells >= HOST_ASSIST_MAX_CELLS)
    return;
  col = assist_place_trailing_glyph(a, ln, source_text, glyph);
  if (col < 0)
    return;
  c = &a->cells[a->n_cells++];
  memset(c, 0, sizeof(*c));
  c->line = line_idx;
  c->col = col;
  c->cols = 1;
  c->style = active ? HOST_ASSIST_CELL_CODE_FILTER_ON
                    : HOST_ASSIST_CELL_CODE_FILTER_OFF;
  c->action_kind = HOST_ASSIST_ACTION_CODE_SUBAGENTS_FILTER;
  assist_seed_cell_target(c, key);
  snprintf(c->scope, sizeof(c->scope), "%s", "code-filter");
}

/* Bred's lane state mark on every Subagents/Subsessions row; non-clickable
 * (the row itself still selects the lane). */
static void assist_attach_lane_mark(HostAssist *a, HostAssistLine *ln,
                                    int line_idx, const char *mark,
                                    const char *source_text) {
  int col;
  HostAssistCell *c;

  if (!a || !ln || !mark || !mark[0] || a->n_cells >= HOST_ASSIST_MAX_CELLS)
    return;
  col = assist_place_trailing_glyph(a, ln, source_text, mark);
  if (col < 0)
    return;
  c = &a->cells[a->n_cells++];
  memset(c, 0, sizeof(*c));
  c->line = line_idx;
  c->col = col;
  c->cols = 1;
  c->style = HOST_ASSIST_CELL_LANE_STATE;
  c->action_kind = HOST_ASSIST_ACTION_NONE;
  snprintf(c->scope, sizeof(c->scope), "%s", "lane-state");
}

static void assist_sec_append_heading(HostAssist *a, AssistSec *b,
                                      HostAssistSection *s) {
  HostAssistLine *hl;

  if (!s->heading[0])
    return;
  if (a->n_sections < HOST_ASSIST_MAX_LINES)
    a->n_sections++;
  s->heading_line = a->n_lines;
  hl = assist_append_line(a, HOST_ASSIST_LINE_SECTION, s->heading);
  if (hl) {
    hl->section = b->sec;
    hl->row = -1;
  }
}

static void assist_sec_append_row(HostAssist *a, AssistSec *b,
                                  int row_index, const AssistRow *r) {
  char full[HOST_ASSIST_LINE_CAP];
  HostAssistLine *ln;

  /* Active rows rely on text emphasis only; no "> " row prefix. */
  snprintf(full, sizeof(full), "%s", r->text);
  ln = assist_append_line(a, r->kind, full);
  if (!ln)
    return;
  ln->current = r->current;
  ln->name_len = r->name_len;
  ln->action_kind = r->action_kind;
  ln->action_index = r->action_index;
  ln->section = b->sec;
  ln->row = row_index;
  snprintf(ln->action_target, sizeof(ln->action_target), "%s",
           r->action_target);
  snprintf(ln->action_ref, sizeof(ln->action_ref), "%s", r->action_ref);
  if (r->filter_state >= 0)
    assist_attach_code_filter(a, ln, a->n_lines - 1, r->filter_state,
                              r->filter_key, r->text);
  if (r->trailing_mark[0])
    assist_attach_lane_mark(a, ln, a->n_lines - 1, r->trailing_mark,
                            r->text);
  if (ln->action_kind != HOST_ASSIST_ACTION_NONE)
    a->n_actions++;
}

static void assist_sec_end(AssistSec *b) {
  HostAssist *a;
  HostAssistSection *s;
  int cap;
  int max_scroll;
  int start;
  int end;
  int i;

  if (!b || !b->a || b->sec < 0)
    return;
  a = b->a;
  s = &a->sections[b->sec];
  if (b->fill && a->fill_measure) {
    HostAssistFillPlan *plan = assist_fill_plan_find(a, s->key);

    s->n_rows = b->fill_next;
    s->window_rows = 0;
    s->shown = 0;
    s->first_row_line = -1;
    assist_sec_append_heading(a, b, s);
    if (!plan && a->n_fill_plans < HOST_ASSIST_MAX_SECTIONS) {
      plan = &a->fill_plans[a->n_fill_plans++];
      memset(plan, 0, sizeof(*plan));
      memcpy(plan->key, s->key, sizeof(plan->key));
      plan->key[sizeof(plan->key) - 1] = '\0';
    }
    if (plan) {
      plan->total = b->fill_next;
      plan->window = 0;
    }
    return;
  }
  if (b->fill) {
    s->n_rows = b->fill_total;
    assist_sec_append_heading(a, b, s);
    s->shown = b->fill_end - b->fill_start;
    if (s->shown < 0)
      s->shown = 0;
    s->first_row_line = s->shown > 0 ? a->n_lines : -1;
    for (i = 0; i < b->n; i++)
      assist_sec_append_row(a, b, b->fill_start + i, &b->rows[i]);
    return;
  }
  s->n_rows = b->n;
  for (i = 0; i < b->n; i++) {
    if (b->rows[i].current) {
      s->current = i;
      break;
    }
  }
  assist_sec_append_heading(a, b, s);
  cap = s->window_rows > 0 ? s->window_rows : s->n_rows;
  if (cap < 0)
    cap = 0;
  max_scroll = s->n_rows > cap ? s->n_rows - cap : 0;
  if (s->scroll > max_scroll)
    s->scroll = max_scroll;
  if (s->scroll < 0)
    s->scroll = 0;
  assist_scroll_store(a, s->key, s->scroll);
  start = s->scroll;
  end = start + cap;
  if (end > s->n_rows)
    end = s->n_rows;
  if (end < start)
    end = start;
  s->shown = end - start;
  s->first_row_line = s->shown > 0 ? a->n_lines : -1;
  for (i = start; i < end; i++)
    assist_sec_append_row(a, b, i, &b->rows[i]);
}

static void assist_split_path(const char *raw, char *name, size_t namecap,
                              char *dir, size_t dircap) {
  const char *slash;
  const char *src = raw ? raw : "";

  slash = strrchr(src, '/');
  if (!slash) {
    snprintf(name, namecap, "%.*s", (int)(namecap - 1), src);
    snprintf(dir, dircap, ".");
    return;
  }
  if (slash == src)
    snprintf(dir, dircap, "/");
  else
    snprintf(dir, dircap, "%.*s", (int)(slash - src), src);
  snprintf(name, namecap, "%.*s", (int)(namecap - 1), slash + 1);
}

static const char *assist_special_kind(Host *h) {
  int on_active = 1;

  if (!h)
    return NULL;
  if (h->svc)
    on_active = host_special_on_active_pane(h);
  if (!on_active)
    return NULL;
  if (host_man_active(h))
    return "man";
  if (host_options_active(h))
    return "options";
  if (host_buffers_active(h))
    return "buffers";
  if (host_describe_active(h))
    return "describe";
  if (host_about_active(h))
    return "about";
  if (host_describe_command_active(h))
    return "describe-command";
  if (host_describe_bindings_active(h))
    return "describe-bindings";
  if (host_messages_active(h))
    return "messages";
  return NULL;
}

static const char *assist_special_name(const char *kind) {
  if (!kind)
    return "";
  if (strcmp(kind, "man") == 0)
    return "Man";
  if (strcmp(kind, "options") == 0)
    return "Options";
  if (strcmp(kind, "buffers") == 0)
    return "Buffers";
  if (strcmp(kind, "describe") == 0)
    return "Describe";
  if (strcmp(kind, "about") == 0)
    return "About";
  if (strcmp(kind, "describe-command") == 0)
    return "Describe Cmd";
  if (strcmp(kind, "describe-bindings") == 0)
    return "Key Bindings";
  if (strcmp(kind, "messages") == 0)
    return "Messages";
  return "Special";
}

/* ---------- cached VC/Git snapshot (todo 040; async 039 service read) ---------- */

static void assist_copy_bounded(const char *src, char *dst, size_t cap) {
  if (!dst || cap == 0)
    return;
  assist_clean_copy(src ? src : "", dst, cap);
}

static void assist_workspace_dir(const Host *h, char *out, size_t cap) {
  const char *src = "";

  if (!out || cap == 0)
    return;
  if (h) {
    if (h->host_file_root[0])
      src = h->host_file_root;
    else if (h->opt.work_dir && h->opt.work_dir[0])
      src = h->opt.work_dir;
  }
  if (!src[0])
    src = ".";
  assist_clean_copy(src, out, cap);
}

/* Resolve the Dir footer display directory from the shared per-view
 * current-dir field (todo 106). Workspace-scope kinds keep the absolute
 * workspace display when the current dir is the workspace fallback ".". */
static void assist_footer_dir_for(const Host *h, const ServiceViewEntry *e,
                                  const char *scope, const char *fallback,
                                  char *out, size_t cap) {
  char cur[1024];
  int have = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (e)
    have = host_entry_current_dir(h, e, cur, sizeof(cur));
  if (!have || !cur[0])
    snprintf(cur, sizeof(cur), "%s", fallback && fallback[0] ? fallback : ".");
  if (strcmp(scope, "workspace") == 0 && strcmp(cur, ".") == 0) {
    assist_workspace_dir(h, out, cap);
    return;
  }
  assist_clean_copy(cur, out, cap);
  if (out[0] == '\0')
    snprintf(out, cap, "%s", ".");
}

static unsigned long long assist_vc_fingerprint(const HostAssist *a) {
  uint64_t fp = 1469598103934665603ULL;

  if (!a)
    return 1;
  fp = assist_hash_i64(fp, a->vc_loaded);
  fp = assist_hash_i64(fp, a->vc_ok);
  fp = assist_hash_i64(fp, a->vc_dirty);
  fp = assist_hash_i64(fp, a->vc_detached);
  fp = assist_hash_i64(fp, a->vc_no_head);
  fp = assist_hash_str(fp, a->vc_state);
  fp = assist_hash_str(fp, a->vc_branch);
  fp = assist_hash_str(fp, a->vc_head);
  return fp ? (unsigned long long)fp : 1;
}

static void assist_vc_log(Host *h, const char *event, const char *source,
                          int ok) {
  const HostAssist *a = h ? &h->assist : NULL;

  printf("info host_assist_vc event=%s ok=%d loaded=%d attempted=%d state=%s "
         "branch_len=%d head_len=%d dirty=%d detached=%d no_head=%d "
         "in_flight=%d fp=%llx source=%s\n",
         event ? event : "", ok,
         a ? a->vc_loaded : 0, a ? a->vc_attempted : 0,
         a && a->vc_state[0] ? a->vc_state : "not_loaded",
         a ? (int)strlen(a->vc_branch) : 0,
         a ? (int)strlen(a->vc_head) : 0,
         a ? a->vc_dirty : 0, a ? a->vc_detached : 0,
         a ? a->vc_no_head : 0, a ? a->vc_in_flight : 0,
         assist_vc_fingerprint(a), source ? source : "");
  fflush(stdout);
}

/* Directory passed to the bounded async vc info read: editable parent,
 * Dir listing path, output cwd, else the workspace/worktree directory. */
static void assist_vc_target_dir(Host *h, char *out, size_t cap) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *e = v ? service_active_entry(v) : NULL;
  const char *special = h ? assist_special_kind(h) : NULL;
  char cur[1024];

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!special && h &&
      host_special_focused_builtin_kind(h) == HOST_SPECIAL_VIEW_VC &&
      h->vc_return_focus[0] && h->svc) {
    const ServiceViewEntry *re =
        service_view_find_entry(v, h->vc_return_focus);

    if (re) {
      if (host_entry_current_dir(h, re, cur, sizeof(cur)) ||
          re->current_dir && re->current_dir[0]) {
        if (!cur[0])
          snprintf(cur, sizeof(cur), "%s", ".");
        assist_clean_copy(cur, out, cap);
        return;
      }
      if (host_entry_is_editable(re)) {
        char raw[1024], name[256], dir[768];
        const char *src = re->buffer_name && re->buffer_name[0]
                              ? re->buffer_name
                              : (re->title ? re->title : "");

        assist_clean_copy(src, raw, sizeof(raw));
        assist_split_path(raw, name, sizeof(name), dir, sizeof(dir));
        snprintf(out, cap, "%s", dir[0] ? dir : ".");
        return;
      }
    }
  }
  if (!special && e) {
    if (host_entry_current_dir(h, e, cur, sizeof(cur)) ||
        (e->current_dir && e->current_dir[0])) {
      if (!cur[0])
        snprintf(cur, sizeof(cur), "%s", ".");
      assist_clean_copy(cur, out, cap);
      return;
    }
    if (host_entry_is_editable(e)) {
      char raw[1024], name[256], dir[768];
      const char *src = e->buffer_name && e->buffer_name[0]
                            ? e->buffer_name
                            : (e->title ? e->title : "");

      assist_clean_copy(src, raw, sizeof(raw));
      assist_split_path(raw, name, sizeof(name), dir, sizeof(dir));
      snprintf(out, cap, "%s", dir[0] ? dir : ".");
      return;
    }
    if (host_entry_is_dir(e)) {
      assist_clean_copy(e->listing_path ? e->listing_path
                                        : (e->title ? e->title : "."),
                        out, cap);
      if (!out[0])
        snprintf(out, cap, ".");
      return;
    }
    if (host_entry_is_output(e) && e->output_cwd && e->output_cwd[0]) {
      assist_clean_copy(e->output_cwd, out, cap);
      return;
    }
  }
  assist_workspace_dir(h, out, cap);
}

static void assist_vc_focus_key(Host *h, char *out, size_t cap) {
  const ServiceView *v = h && h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *e = v ? service_active_entry(v) : NULL;
  const char *special = h ? assist_special_kind(h) : NULL;
  char buf[HOST_ASSIST_VC_FOCUS_CAP];

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (special) {
    snprintf(buf, sizeof(buf), "special:%s", special);
  }
  else if (e) {
    snprintf(buf, sizeof(buf), "%s:%s:%s", e->kind ? e->kind : "",
             e->id ? e->id : "",
             e->session_id ? e->session_id : "");
  }
  else if (h && h->core && slice_current_index(h->core) >= 0) {
    const char *name = slice_current_name(h->core);

    snprintf(buf, sizeof(buf), "core:%s", name ? name : "");
  }
  else {
    snprintf(buf, sizeof(buf), "none");
  }
  assist_clean_copy(buf, out, cap);
}

/* Send one coalesced async vc info read when the sidebar is visible and its
 * target directory/focus changed or an explicit refresh was requested. Never
 * blocks and never runs git in the host process/render path. */
static void assist_vc_maybe_request(Host *h, const char *source) {
  HostAssist *a;
  char target[HOST_ASSIST_VC_TARGET_CAP];
  char focus[HOST_ASSIST_VC_FOCUS_CAP];
  char err[160];
  int id = 0;

  if (!h || !h->svc)
    return;
  a = &h->assist;
  if (!a->enabled || !a->visible)
    return;
  if (a->vc_in_flight)
    return;
  assist_vc_target_dir(h, target, sizeof(target));
  assist_vc_focus_key(h, focus, sizeof(focus));
  if (!target[0])
    snprintf(target, sizeof(target), ".");
  if (!focus[0])
    snprintf(focus, sizeof(focus), "none");
  if (a->vc_attempted && !a->vc_refresh_pending &&
      strcmp(a->vc_target, target) == 0 && strcmp(a->vc_focus, focus) == 0)
    return;
  if (!a->vc_attempted || strcmp(a->vc_target, target) != 0) {
    a->vc_loaded = 0;
    a->vc_ok = 0;
    a->vc_dirty = 0;
    a->vc_detached = 0;
    a->vc_no_head = 0;
    a->vc_branch[0] = '\0';
    a->vc_head[0] = '\0';
    a->vc_root[0] = '\0';
    assist_copy_bounded("loading", a->vc_state, sizeof(a->vc_state));
  }
  a->vc_refresh_pending = 0;
  snprintf(a->vc_target, sizeof(a->vc_target), "%s", target);
  snprintf(a->vc_focus, sizeof(a->vc_focus), "%s", focus);
  a->vc_attempted = 1;
  err[0] = '\0';
  if (service_client_vc(h->svc, &id, "info", target, "", 0,
                        HOST_ASSIST_VC_DEFAULT_TIMEOUT_MS, err,
                        sizeof(err)) != 0) {
    a->vc_in_flight = 0;
    a->vc_request_id = 0;
    a->vc_request_id_str[0] = '\0';
    a->vc_loaded = 0;
    a->vc_ok = 0;
    a->vc_dirty = 0;
    a->vc_detached = 0;
    a->vc_no_head = 0;
    a->vc_branch[0] = '\0';
    a->vc_head[0] = '\0';
    a->vc_root[0] = '\0';
    assist_copy_bounded("send_failed", a->vc_state, sizeof(a->vc_state));
    a->built_valid = 0;
    assist_vc_log(h, "request", source, 0);
    h->redraw_needed = 1;
    return;
  }
  a->vc_in_flight = 1;
  a->vc_request_id = id;
  snprintf(a->vc_request_id_str, sizeof(a->vc_request_id_str), "v%d", id);
  if (!a->vc_loaded)
    assist_copy_bounded("loading", a->vc_state, sizeof(a->vc_state));
  assist_vc_log(h, "request", source, 1);
  a->built_valid = 0;
  h->redraw_needed = 1;
}

int host_assist_vc_result(Host *h, const ServiceVcResult *res,
                          const char *source) {
  HostAssist *a;

  if (!h || !res)
    return 0;
  a = &h->assist;
  if (a->vc_request_id_str[0] && res->request_id &&
      strcmp(a->vc_request_id_str, res->request_id) == 0) {
    a->vc_in_flight = 0;
    a->vc_request_id = 0;
    a->vc_request_id_str[0] = '\0';
    a->vc_attempted = 1;
    a->vc_loaded = 1;
    if (res->ok && res->root && res->root[0]) {
      a->vc_ok = 1;
      assist_copy_bounded(res->branch, a->vc_branch, sizeof(a->vc_branch));
      assist_copy_bounded(res->head, a->vc_head, sizeof(a->vc_head));
      assist_copy_bounded(res->root, a->vc_root, sizeof(a->vc_root));
      a->vc_dirty = res->dirty ? 1 : 0;
      a->vc_detached = res->detached ? 1 : 0;
      a->vc_no_head = res->no_head ? 1 : 0;
      if (res->timed_out)
        assist_copy_bounded("timed_out", a->vc_state, sizeof(a->vc_state));
      else if (res->cancelled)
        assist_copy_bounded("cancelled", a->vc_state, sizeof(a->vc_state));
      else if (res->status[0] && strcmp(res->status, "ok") != 0 &&
               strcmp(res->status, "no_head") != 0)
        assist_copy_bounded(res->status, a->vc_state, sizeof(a->vc_state));
      else
        assist_copy_bounded("ok", a->vc_state, sizeof(a->vc_state));
    }
    else {
      const char *st = "error";

      a->vc_ok = 0;
      a->vc_dirty = 0;
      a->vc_detached = 0;
      a->vc_no_head = 0;
      a->vc_branch[0] = '\0';
      a->vc_head[0] = '\0';
      a->vc_root[0] = '\0';
      if (res->timed_out)
        st = "timed_out";
      else if (res->cancelled)
        st = "cancelled";
      else if (res->code[0])
        st = res->code;
      else if (res->ok)
        st = "unavailable";
      assist_copy_bounded(st, a->vc_state, sizeof(a->vc_state));
    }
    a->built_valid = 0;
    assist_vc_log(h, "result", source, res->ok ? 1 : 0);
    h->redraw_needed = 1;
    return 1;
  }
  if (res->ok && res->root && res->root[0]) {
    int was_loaded;

    if (a->vc_loaded && a->vc_ok && a->vc_root[0] &&
        strcmp(a->vc_root, res->root) != 0)
      return 0;
    was_loaded = a->vc_loaded && a->vc_ok;
    a->vc_loaded = 1;
    a->vc_ok = 1;
    assist_copy_bounded(res->root, a->vc_root, sizeof(a->vc_root));
    assist_copy_bounded(res->branch, a->vc_branch, sizeof(a->vc_branch));
    assist_copy_bounded(res->head, a->vc_head, sizeof(a->vc_head));
    a->vc_detached = res->detached ? 1 : 0;
    a->vc_no_head = res->no_head ? 1 : 0;
    if (strcmp(res->action, "info") == 0 ||
        strcmp(res->action, "status") == 0 || !was_loaded)
      a->vc_dirty = res->dirty ? 1 : 0;
    assist_copy_bounded("ok", a->vc_state, sizeof(a->vc_state));
    a->built_valid = 0;
    assist_vc_log(h, "viewer_result", source, 1);
    h->redraw_needed = 1;
  }
  return 0;
}

/* ---------- pinned bottom footer: VC links + headingless Dir links ---------- */

typedef struct {
  int style;
  int action_kind;
  char text[HOST_ASSIST_LINE_CAP];
  char target[HOST_ASSIST_CELL_TARGET_CAP];
  char scope[16];
} AssistFooterSeg;

static void assist_footer_seg_plain(AssistFooterSeg *s, const char *text) {
  memset(s, 0, sizeof(*s));
  s->style = HOST_ASSIST_CELL_PLAIN;
  s->action_kind = HOST_ASSIST_ACTION_NONE;
  assist_clean_copy(text ? text : "", s->text, sizeof(s->text));
}

static void assist_footer_seg_link(AssistFooterSeg *s, int style,
                                   const char *text, int action_kind,
                                   const char *target, const char *scope) {
  memset(s, 0, sizeof(*s));
  s->style = style;
  s->action_kind = action_kind;
  assist_clean_copy(text ? text : "", s->text, sizeof(s->text));
  assist_copy_bounded(target ? target : "", s->target, sizeof(s->target));
  snprintf(s->scope, sizeof(s->scope), "%s", scope ? scope : "");
}

static int assist_footer_sec_begin(HostAssist *a, const char *key) {
  AssistSec sec;
  HostAssistSection *s;

  s = assist_sec_begin(a, &sec, key, "", 0);
  return s ? sec.sec : -1;
}

static void assist_footer_sec_end(HostAssist *a, int secidx, int first_line,
                                  int rows) {
  HostAssistSection *s;

  if (!a || secidx < 0 || secidx >= a->n_key_sections)
    return;
  s = &a->sections[secidx];
  s->n_rows = rows;
  s->current = -1;
  s->window_rows = 0;
  s->shown = rows;
  s->heading_line = -1;
  s->first_row_line = rows > 0 ? first_line : -1;
}

static unsigned long long assist_footer_target_fp(const char *target) {
  unsigned long long fp;

  fp = assist_hash_str(1469598103934665603ULL, target ? target : "");
  return fp ? fp : 1;
}

/* Append one bounded/UTF-8/column-fit footer line and record clickable link
 * cells with their visible display-column ranges. maxcols matches the normal
 * sidebar line budget (sidebar_cols - 1); truncation reserves 3 cols for ... */
static int assist_footer_add_line(HostAssist *a, int sec, int row, int kind,
                                  const AssistFooterSeg *segs, int nsegs,
                                  int primary_seg) {
  char built[HOST_ASSIST_LINE_CAP];
  char tmp[HOST_ASSIST_LINE_CAP];
  HostAssistLine *ln;
  int line_idx;
  int maxcols;
  int total = 0;
  int allow;
  int truncate;
  int col = 0;
  int i;
  int primary_cell = -1;
  size_t used = 0;
  int stop = 0;

  if (!a || !segs || nsegs <= 0)
    return -1;
  maxcols = a->text_cols > 0 ? a->text_cols
           : (a->sidebar_cols > 0 ? a->sidebar_cols - 1
                                  : HOST_ASSIST_LINE_CAP - 1);
  if (maxcols < 1)
    maxcols = 1;
  for (i = 0; i < nsegs; i++) {
    assist_clean_copy(segs[i].text, tmp, sizeof(tmp));
    total += display_width_segment(tmp, strlen(tmp), NULL);
  }
  truncate = total > maxcols;
  allow = truncate ? maxcols - 3 : maxcols;
  if (allow < 1)
    allow = 1;
  line_idx = a->n_lines;
  ln = assist_append_line(a, kind, "");
  if (!ln)
    return -1;
  for (i = 0; i < nsegs && !stop; i++) {
    const char *t = segs[i].text;
    size_t len = strlen(t);
    size_t p = 0;
    int seg_start = col;

    assist_clean_copy(t, tmp, sizeof(tmp));
    t = tmp;
    len = strlen(t);
    while (p < len) {
      size_t step = assist_utf8_step(t + p, len - p);
      int w;

      if (step < 1)
        step = 1;
      w = display_width_segment(t + p, step, NULL);
      if (col + w > allow) {
        stop = 1;
        break;
      }
      if (used + step + 1 >= sizeof(built)) {
        stop = 1;
        break;
      }
      memcpy(built + used, t + p, step);
      used += step;
      col += w;
      p += step;
    }
    if (col > seg_start && segs[i].action_kind != HOST_ASSIST_ACTION_NONE &&
        a->n_cells < HOST_ASSIST_MAX_CELLS) {
      HostAssistCell *c = &a->cells[a->n_cells];
      int ci = a->n_cells++;

      memset(c, 0, sizeof(*c));
      c->line = line_idx;
      c->col = seg_start;
      c->cols = col - seg_start;
      c->style = segs[i].style;
      c->action_kind = segs[i].action_kind;
      snprintf(c->target, sizeof(c->target), "%s", segs[i].target);
      c->target_len = (int)strlen(c->target);
      c->target_fp = c->target_len > 0
                         ? assist_footer_target_fp(c->target) : 0;
      snprintf(c->scope, sizeof(c->scope), "%s", segs[i].scope);
      if (i == primary_seg)
        primary_cell = ci;
      if (segs[i].action_kind == HOST_ASSIST_ACTION_OPEN_DIR)
        a->dir_link_cells++;
    }
  }
  if (truncate && used + 3 < sizeof(built)) {
    memcpy(built + used, "...", 3);
    used += 3;
  }
  built[used] = '\0';
  memset(ln, 0, sizeof(*ln));
  ln->kind = kind;
  ln->section = sec;
  ln->row = row;
  ln->primary_cell = primary_cell;
  if (primary_cell >= 0) {
    ln->action_kind = a->cells[primary_cell].action_kind;
    a->n_actions++;
  }
  else {
    ln->action_kind = HOST_ASSIST_ACTION_NONE;
  }
  snprintf(ln->text, sizeof(ln->text), "%s", built);
  return line_idx;
}

static void assist_add_vc_footer(Host *h, HostAssist *a) {
  AssistFooterSeg segs[HOST_ASSIST_FOOTER_MAX_LINES * 2];
  char bname[HOST_ASSIST_LINE_CAP];
  char hval[64];
  char extra[64];
  int secidx;
  int first = -1;
  int rows = 0;
  int has_head = 0;
  int primary = -1;

  (void)h;
  if (!a)
    return;
  a->footer_reserve = 1; /* reserve the final flat line for the Dir footer */
  secidx = assist_footer_sec_begin(a, "vc");
  if (secidx < 0)
    return;
  bname[0] = '\0';
  hval[0] = '\0';
  extra[0] = '\0';
  if (a->vc_loaded && a->vc_ok) {
    char b[HOST_ASSIST_VC_BRANCH_CAP + 1];
    char hh[HOST_ASSIST_VC_HEAD_CAP + 1];

    assist_clean_copy(a->vc_branch, b, sizeof(b));
    assist_clean_copy(a->vc_head, hh, sizeof(hh));
    if (a->vc_no_head) {
      if (b[0])
        snprintf(bname, sizeof(bname), "%s (unborn)", b);
      else
        snprintf(bname, sizeof(bname), "(unborn)");
      snprintf(hval, sizeof(hval), "(unborn)");
      if (a->vc_dirty)
        snprintf(extra, sizeof(extra), " dirty");
    }
    else if (a->vc_detached) {
      snprintf(bname, sizeof(bname), "(detached)");
      snprintf(hval, sizeof(hval), "%s", hh[0] ? hh : "-");
      snprintf(extra, sizeof(extra), " %s",
               a->vc_dirty ? "dirty" : "clean");
    }
    else {
      snprintf(bname, sizeof(bname), "%s", b[0] ? b : "(unknown)");
      snprintf(hval, sizeof(hval), "%s", hh[0] ? hh : "-");
      snprintf(extra, sizeof(extra), " %s",
               a->vc_dirty ? "dirty" : "clean");
    }
    has_head = 1;
  }
  if (has_head) {
    int n = 0;

    /* Branch row: branch icon cell (Trich `vc branch` read-only mapping ->
     * vc info) and branch name cell (`vc status`). */
    assist_footer_seg_link(&segs[n], HOST_ASSIST_CELL_ICON_BRANCH, " ",
                           HOST_ASSIST_ACTION_VC_BRANCH, "", "vc");
    n++;
    assist_footer_seg_plain(&segs[n], " ");
    n++;
    assist_footer_seg_link(&segs[n], HOST_ASSIST_CELL_LINK, bname,
                           HOST_ASSIST_ACTION_VC_STATUS, "", "vc");
    primary = n;
    n++;
    first = assist_footer_add_line(a, secidx, 0, HOST_ASSIST_LINE_TEXT,
                                   segs, n, primary);
    if (first >= 0)
      rows++;
    /* Head row: short hash link cell (`vc log`) + plain dirty/clean state. */
    n = 0;
    assist_footer_seg_plain(&segs[n], "Head: ");
    n++;
    assist_footer_seg_link(&segs[n], HOST_ASSIST_CELL_LINK, hval,
                           HOST_ASSIST_ACTION_VC_LOG, "", "vc");
    primary = n;
    n++;
    if (extra[0]) {
      assist_footer_seg_plain(&segs[n], extra);
      n++;
    }
    if (assist_footer_add_line(a, secidx, 1, HOST_ASSIST_LINE_TEXT,
                               segs, n, primary) >= 0)
      rows++;
  }
  else {
    assist_footer_seg_plain(&segs[0], "VC: -");
    first = assist_footer_add_line(a, secidx, 0, HOST_ASSIST_LINE_TEXT,
                                   segs, 1, -1);
    if (first >= 0)
      rows++;
  }
  assist_footer_sec_end(a, secidx, first, rows);
}

static void assist_add_dir_footer(HostAssist *a, const char *rawdir,
                                  const char *scope) {
  AssistFooterSeg segs[HOST_ASSIST_MAX_CELLS + 4];
  char dir[HOST_ASSIST_CELL_TARGET_CAP];
  char disp[HOST_ASSIST_CELL_TARGET_CAP];
  char target[HOST_ASSIST_CELL_TARGET_CAP];
  char comp[HOST_ASSIST_LINE_CAP];
  const char *home = getenv("HOME");
  size_t hl = 0;
  int home_mode = 0;
  int secidx;
  int n = 0;
  int comps = 0;
  int primary = -1;
  size_t pos = 0;
  int line_idx;
  const char *sco = scope && scope[0] ? scope : "dir";

  if (!a)
    return;
  a->footer_reserve = 0;
  assist_clean_copy(rawdir && rawdir[0] ? rawdir : ".", dir, sizeof(dir));
  if (!dir[0])
    snprintf(dir, sizeof(dir), ".");
  disp[0] = '\0';
  if (home && home[0] == '/') {
    hl = strlen(home);
    while (hl > 1 && home[hl - 1] == '/')
      hl--;
    if (strlen(dir) == hl && strncmp(dir, home, hl) == 0) {
      home_mode = 1;
      snprintf(disp, sizeof(disp), "~");
    }
    else if (strncmp(dir, home, hl) == 0 && dir[hl] == '/') {
      home_mode = 1;
      snprintf(disp, sizeof(disp), "~%s", dir + hl);
    }
  }
  if (!disp[0])
    snprintf(disp, sizeof(disp), "%s", dir);
  a->dir_footer_valid = 0;
  a->dir_footer_line = -1;
  a->dir_footer_path_len = 0;
  a->dir_footer_len = 0;
  a->dir_footer_fp = 0;
  a->dir_footer_scope[0] = '\0';
  a->dir_segments = 0;
  a->dir_link_cells = 0;
  secidx = assist_footer_sec_begin(a, "dir");
  if (secidx < 0)
    return;
  assist_footer_seg_plain(&segs[n++], "Dir: ");
  target[0] = '\0';
  while (disp[pos] && n < HOST_ASSIST_MAX_CELLS + 3) {
    if (disp[pos] == '/') {
      size_t start = pos;
      size_t len;

      while (disp[pos] == '/')
        pos++;
      len = pos - start;
      if (len > HOST_ASSIST_LINE_CAP - 1)
        len = HOST_ASSIST_LINE_CAP - 1;
      snprintf(comp, sizeof(comp), "%.*s", (int)len, disp + start);
      assist_footer_seg_plain(&segs[n++], comp);
    }
    else {
      size_t start = pos;
      size_t len;
      int is_tilde;

      while (disp[pos] && disp[pos] != '/')
        pos++;
      len = pos - start;
      snprintf(comp, sizeof(comp), "%.*s", (int)len, disp + start);
      comps++;
      is_tilde = home_mode && comps == 1 && start == 0 &&
                 strcmp(comp, "~") == 0;
      if (is_tilde) {
        snprintf(target, sizeof(target), "%.*s", (int)hl, home);
      }
      else if (comps == 1) {
        if (disp[0] == '/')
          snprintf(target, sizeof(target), "/%s", comp);
        else
          snprintf(target, sizeof(target), "%s", comp);
      }
      else {
        size_t used = strlen(target);
        if (used > 0 && target[used - 1] == '/')
          snprintf(target + used, sizeof(target) - used, "%s", comp);
        else
          snprintf(target + used, sizeof(target) - used, "/%s", comp);
      }
      assist_footer_seg_link(&segs[n], HOST_ASSIST_CELL_LINK, comp,
                             HOST_ASSIST_ACTION_OPEN_DIR, target, sco);
      primary = n;
      n++;
    }
  }
  a->dir_segments = comps;
  line_idx = assist_footer_add_line(a, secidx, 0, HOST_ASSIST_LINE_TEXT,
                                    segs, n, primary);
  assist_footer_sec_end(a, secidx, line_idx, line_idx >= 0 ? 1 : 0);
  if (line_idx >= 0) {
    a->dir_footer_valid = 1;
    a->dir_footer_line = line_idx;
    a->dir_footer_path_len = (int)strlen(dir);
    a->dir_footer_len = (int)strlen(a->lines[line_idx].text);
    snprintf(a->dir_footer_scope, sizeof(a->dir_footer_scope), "%s", sco);
    a->dir_footer_fp =
        assist_hash_str(1469598103934665603ULL, a->lines[line_idx].text);
    if (!a->dir_footer_fp)
      a->dir_footer_fp = 1;
  }
}

static void assist_add_footers(Host *h, HostAssist *a, const char *rawdir,
                               const char *scope) {
  if (!a)
    return;
  a->content_lines = a->n_lines;
  assist_add_vc_footer(h, a);
  assist_add_dir_footer(a, rawdir, scope);
  a->footer_lines = a->n_lines - a->content_lines;
}

/* ---------- content signature (cheap cache key; no content logging) ---------- */

static uint64_t assist_content_signature(Host *h) {
  const HostAssist *a = h ? &h->assist : NULL;
  uint64_t sig = 1469598103934665603ULL;
  const ServiceView *v;
  const ServiceViewEntry *e = NULL;
  const ServicePane *p = NULL;
  const char *special;

  if (!h)
    return 0;
  sig = assist_hash_i64(sig, h->svc ? 1 : 0);
  sig = assist_hash_i64(sig, h->core ? 1 : 0);
  sig = assist_hash_i64(sig, host_theme_cache_key(h));
  special = assist_special_kind(h);
  sig = assist_hash_str(sig, special ? special : "");
  if (h->svc) {
    v = service_client_view(h->svc);
    if (v) {
      int idx;

      sig = assist_hash_i64(sig, v->seq);
      sig = assist_hash_i64(sig, v->has_buffer);
      sig = assist_hash_str(sig, v->buffer_name);
      sig = assist_hash_i64(sig, v->modified);
      sig = assist_hash_i64(sig, v->point_line);
      sig = assist_hash_i64(sig, v->point_col);
      sig = assist_hash_i64(sig, v->n_panes);
      sig = assist_hash_str(sig, v->active_pane);
      sig = assist_hash_i64(sig, v->n_entries);
      sig = assist_hash_i64(sig, v->n_sessions);
      sig = assist_hash_i64(sig, v->n_attention);
      for (idx = 0; idx < v->n_sessions; idx++) {
        const ServiceSession *ss = &v->sessions[idx];

        sig = assist_hash_str(sig, ss->id);
        sig = assist_hash_str(sig, ss->parent_id);
        sig = assist_hash_str(sig, ss->lane);
        sig = assist_hash_str(sig, ss->lane_kind);
        sig = assist_hash_str(sig, ss->agent);
        sig = assist_hash_str(sig, ss->model);
        sig = assist_hash_str(sig, ss->provider);
        sig = assist_hash_str(sig, ss->variant);
        sig = assist_hash_str(sig, ss->title);
        sig = assist_hash_str(sig, ss->status);
        sig = assist_hash_str(sig, ss->subagents_filter);
        sig = assist_hash_i64(sig, ss->prompt_active);
        sig = assist_hash_str(sig, ss->view);
      }
      p = service_active_pane(v);
      e = service_active_entry(v);
      if (p) {
        sig = assist_hash_str(sig, p->id);
        sig = assist_hash_str(sig, p->view);
      }
      if (e) {
        sig = assist_hash_str(sig, e->id);
        sig = assist_hash_str(sig, e->kind);
        sig = assist_hash_str(sig, e->surface);
        sig = assist_hash_str(sig, e->title);
        sig = assist_hash_str(sig, e->buffer_name);
        sig = assist_hash_i64(sig, e->editable);
        sig = assist_hash_i64(sig, e->modified);
        sig = assist_hash_i64(sig, e->modified_on_disk);
        sig = assist_hash_i64(sig, e->point_line);
        sig = assist_hash_i64(sig, e->point_col);
        sig = assist_hash_i64(sig, service_entry_content_revision(e));
        sig = assist_hash_i64(sig, e->has_buffer_text);
        sig = assist_hash_str(sig, e->session_id);
        sig = assist_hash_str(sig, e->subagents_filter);
        sig = assist_hash_str(sig, e->lane);
        sig = assist_hash_str(sig, e->lane_kind);
        sig = assist_hash_str(sig, e->status);
        sig = assist_hash_str(sig, e->agent);
        sig = assist_hash_str(sig, e->model);
        sig = assist_hash_str(sig, e->provider);
        sig = assist_hash_str(sig, e->variant);
        sig = assist_hash_str(sig, e->ext_title);
        sig = assist_hash_str(sig, e->prompt_last);
        sig = assist_hash_i64(sig, e->prompt_active);
        sig = assist_hash_i64(sig, e->prompt_queued);
        sig = assist_hash_str(sig, e->error);
        sig = assist_hash_str(sig, e->pending_permission);
        sig = assist_hash_str(sig, e->pending_question);
        sig = assist_hash_str(sig, e->pending_question_title);
        sig = assist_hash_i64(sig, e->n_questions);
        sig = assist_hash_str(sig, e->listing_path);
        sig = assist_hash_i64(sig, e->listing_entries);
        sig = assist_hash_i64(sig, e->listing_entries_start);
        sig = assist_hash_i64(sig, e->n_listing_entry_items);
        sig = assist_hash_str(sig, e->listing_sort);
        sig = assist_hash_str(sig, e->listing_filter);
        sig = assist_hash_i64(sig, e->listing_cursor);
        sig = assist_hash_i64(sig, e->listing_show_hidden);
        sig = assist_hash_i64(sig, e->listing_show_backups);
        sig = assist_hash_i64(sig, e->listing_hidden_entries);
        sig = assist_hash_i64(sig, e->listing_backup_entries);
        sig = assist_hash_i64(sig, e->listing_has_entry_counts);
        sig = assist_hash_i64(sig, e->listing_dir_count);
        sig = assist_hash_i64(sig, e->listing_file_count);
        sig = assist_hash_i64(sig, e->listing_link_count);
        sig = assist_hash_i64(sig, e->n_listing_marks);
        for (idx = 0; idx < e->n_listing_marks; idx++)
          sig = assist_hash_str(sig, e->listing_marks
              ? e->listing_marks[idx] : NULL);
        sig = assist_hash_i64(sig, e->n_listing_entry_items);
        for (idx = 0; idx < e->n_listing_entry_items; idx++) {
          const ServiceListingEntry *le = &e->listing_entry_items[idx];

          sig = assist_hash_str(sig, le->name);
          sig = assist_hash_i64(sig, le->mode);
          sig = assist_hash_i64(sig, le->hidden);
          sig = assist_hash_i64(sig, le->backup);
        }
        sig = assist_hash_str(sig, e->output_kind);
        sig = assist_hash_str(sig, e->output_command);
        sig = assist_hash_str(sig, e->output_cwd);
        sig = assist_hash_str(sig, e->output_status);
        sig = assist_hash_str(sig, e->output_error);
        sig = assist_hash_i64(sig, e->output_has_exit_code);
        sig = assist_hash_i64(sig, e->output_exit_code);
        sig = assist_hash_i64(sig, e->output_running);
        sig = assist_hash_i64(sig, e->output_truncated);
        sig = assist_hash_i64(sig, e->output_bytes);
        sig = assist_hash_i64(sig, e->output_limit);
        sig = assist_hash_i64(sig, e->output_restored);
        sig = assist_hash_i64(sig, e->output_diagnostic_count);
        sig = assist_hash_i64(sig, e->output_diagnostic_index);
        sig = assist_hash_i64(sig, e->output_diagnostics_truncated);
      }
    }
  }
  if (h->core) {
    const char *name = slice_current_index(h->core) >= 0
                           ? slice_current_name(h->core) : "";

    sig = assist_hash_i64(sig, slice_current_index(h->core));
    sig = assist_hash_str(sig, name);
    sig = assist_hash_i64(sig, slice_current_index(h->core) >= 0
                                  ? slice_current_modified(h->core) : 0);
    sig = assist_hash_i64(sig, slice_current_index(h->core) >= 0
                                  ? (long long)slice_point(h->core) : 0);
    sig = assist_hash_i64(sig, slice_cols(h->core));
    sig = assist_hash_i64(sig, slice_rows(h->core));
    sig = assist_hash_text_sample(sig, slice_current_index(h->core) >= 0
                                           ? slice_current_text(h->core)
                                           : NULL);
  }
  if (h->man.active || h->man.have_result || h->man.in_flight) {
    const ServiceManResult *r = &h->man.result;
    int i;

    sig = assist_hash_i64(sig, h->man.active);
    sig = assist_hash_i64(sig, h->man.have_result);
    sig = assist_hash_i64(sig, h->man.in_flight);
    sig = assist_hash_i64(sig, h->man.scroll_top);
    sig = assist_hash_i64(sig, h->man.section_index);
    sig = assist_hash_i64(sig, h->man.link_index);
    sig = assist_hash_i64(sig, r->valid);
    sig = assist_hash_i64(sig, r->ok);
    sig = assist_hash_str(sig, r->request_id);
    sig = assist_hash_str(sig, r->man_id);
    sig = assist_hash_str(sig, r->title);
    sig = assist_hash_str(sig, r->section);
    sig = assist_hash_str(sig, r->page);
    sig = assist_hash_str(sig, r->status);
    sig = assist_hash_str(sig, r->code);
    sig = assist_hash_i64(sig, r->n_lines);
    sig = assist_hash_i64(sig, r->line_count);
    sig = assist_hash_i64(sig, r->n_sections);
    for (i = 0; i < r->n_sections; i++) {
      sig = assist_hash_str(sig, r->sections[i].title);
      sig = assist_hash_i64(sig, r->sections[i].line);
      sig = assist_hash_i64(sig, r->sections[i].level);
    }
    sig = assist_hash_i64(sig, r->n_links);
    sig = assist_hash_i64(sig, r->truncated);
    sig = assist_hash_i64(sig, r->timed_out);
    sig = assist_hash_i64(sig, r->cancelled);
  }
  if (host_options_active(h) || host_messages_active(h) ||
      h->buflist.filter[0] || h->describe.suppress_close ||
      h->about.suppress_close || h->dcmd.suppress_close ||
      h->dbind.suppress_close) {
    sig = assist_hash_i64(sig, host_options_active(h));
    sig = assist_hash_i64(sig, h->options.count);
    sig = assist_hash_i64(sig, host_messages_active(h));
    sig = assist_hash_i64(sig, h->messages.scroll);
    sig = assist_hash_i64(sig, h->msglog.count);
    sig = assist_hash_i64(sig, h->buflist.selection);
    sig = assist_hash_i64(sig, h->describe.scroll);
    sig = assist_hash_i64(sig, h->about.scroll);
    sig = assist_hash_i64(sig, h->dcmd.scroll);
    sig = assist_hash_i64(sig, h->dbind.scroll);
  }
  if (a) {
    sig = assist_hash_i64(sig, a->enabled);
    sig = assist_hash_i64(sig, a->visible);
    sig = assist_hash_i64(sig, a->sidebar_cols);
    sig = assist_hash_i64(sig, a->text_cols);
    sig = assist_hash_i64(sig, a->content_rows);
    sig = assist_hash_i64(sig, h ? h->scale : 1);
    sig = assist_hash_i64(sig, h ? h->opt.size_px : 16);
    sig = assist_hash_i64(sig, a->vc_loaded);
    sig = assist_hash_i64(sig, a->vc_ok);
    sig = assist_hash_i64(sig, a->vc_dirty);
    sig = assist_hash_i64(sig, a->vc_detached);
    sig = assist_hash_i64(sig, a->vc_no_head);
    sig = assist_hash_str(sig, a->vc_state);
    sig = assist_hash_str(sig, a->vc_branch);
    sig = assist_hash_str(sig, a->vc_head);
    sig = assist_hash_str(sig, a->vc_root);
  }
  if (h)
    sig = assist_hash_str(sig, h->host_file_root);
  return sig ? sig : 1;
}

/* ---------- contextual summary builders ---------- */

static const char *assist_editable_target(const ServiceViewEntry *e,
                                          const char *fallback) {
  if (e && e->id && e->id[0])
    return e->id;
  if (e && e->buffer_name && e->buffer_name[0])
    return e->buffer_name;
  return fallback ? fallback : "";
}

static void assist_trim_line(const char *s, size_t start, size_t end,
                             char *out, size_t cap) {
  size_t used = 0;
  size_t a = start;
  size_t b = end;

  while (a < b && (s[a] == ' ' || s[a] == '\t'))
    a++;
  while (b > a && (s[b - 1] == ' ' || s[b - 1] == '\t' ||
                   s[b - 1] == '\r'))
    b--;
  while (a < b && used + 1 < cap) {
    unsigned char c = (unsigned char)s[a++];

    if (c == '\n' || c == '\r' || c == '\t')
      c = ' ';
    else if (c < 0x20 || c == 0x7f)
      c = ' ';
    out[used++] = (char)c;
  }
  out[used] = '\0';
  if (used == 0)
    snprintf(out, cap, "(blank)");
}

static void assist_add_code_sessions(Host *h, HostAssist *a,
                                     const ServiceView *v, const char *dir);

static void assist_build_pages(Host *h, HostAssist *a, const char *body,
                               int point_line, const char *target,
                               const HostModeInfo *mi) {
  int page_lines[HOST_ASSIST_SECTION_ROW_CAP];
  char page_snips[HOST_ASSIST_SECTION_ROW_CAP][HOST_ASSIST_LINE_CAP];
  char heading[HOST_ASSIST_SECTION_HEADING_CAP];
  AssistSec sec;
  size_t len;
  int total_lines;
  int scan_lines;
  int prev_ff = 0;
  int total_pages = 0;
  int np = 0;
  int cur = -1;
  int i;

  (void)h;
  if (!a || !body || !body[0])
    return;
  if (mi && ((mi->mode_key[0] && strcmp(mi->mode_key, "diff") == 0) ||
             (mi->lang[0] && strcmp(mi->lang, "diff") == 0)))
    return;
  len = strlen(body);
  total_lines = count_lines(body, len);
  scan_lines = total_lines > HOST_ASSIST_PAGE_SCAN_LINES
                   ? HOST_ASSIST_PAGE_SCAN_LINES : total_lines;
  for (i = 0; i < scan_lines; i++) {
    size_t start;
    size_t end;
    size_t ce;

    line_bounds(body, len, i, &start, &end);
    ce = end;
    if (ce > start && body[ce - 1] == '\r')
      ce--;
    if (prev_ff) {
      total_pages++;
      if (np < HOST_ASSIST_SECTION_ROW_CAP) {
        page_lines[np] = i;
        assist_trim_line(body, start, ce, page_snips[np],
                         sizeof(page_snips[np]));
        np++;
      }
    }
    prev_ff = (ce > start && body[start] == '\f') ? 1 : 0;
  }
  if (total_pages <= 0)
    return;
  for (i = 0; i < np; i++) {
    if (page_lines[i] <= point_line)
      cur = i;
    else
      break;
  }
  snprintf(heading, sizeof(heading), "Pages (%d)", total_pages);
  assist_sec_begin(a, &sec, "pages", heading, 0);
  for (i = 0; i < np; i++) {
    assist_sec_row(&sec, HOST_ASSIST_LINE_TEXT, page_snips[i], i == cur,
                   HOST_ASSIST_ACTION_PAGE, page_lines[i], target, "");
  }
  assist_sec_end(&sec);
}

static void assist_build_editable(Host *h, HostAssist *a,
                                  const ServiceView *v,
                                  const ServiceViewEntry *e,
                                  const HostModeInfo *mi) {
  char raw[1024], name[256], dir[768];
  const char *src = e
      ? ((e->buffer_name && e->buffer_name[0]) ? e->buffer_name
                                                : (e->title ? e->title : ""))
      : "";
  const char *body = NULL;
  const char *target = "";
  int modified;
  int line = 0;
  int col = 0;

  if (!e && h->core && slice_current_index(h->core) >= 0) {
    src = slice_current_name(h->core);
    modified = slice_current_modified(h->core) ? 1 : 0;
    core_cursor_line_col(h, &line, &col);
    body = slice_current_text(h->core);
    target = src ? src : "";
  }
  else {
    modified = e && e->modified ? 1 : 0;
    line = e && e->point_line >= 0 ? e->point_line : 0;
    col = e && e->point_col >= 0 ? e->point_col : 0;
    if (a->enabled && e && h->svc && v) {
      const ServiceViewEntry *ae = NULL;
      int pl = line;
      int pc = col;

      if (host_service_edit_point_state(h, v, &ae, &pl, &pc, NULL, NULL,
                                        NULL, NULL, &body)) {
        line = pl;
        col = pc;
      }
    }
    target = assist_editable_target(e, src);
  }
  assist_clean_copy(src, raw, sizeof(raw));
  assist_split_path(raw, name, sizeof(name), dir, sizeof(dir));
  if (!name[0])
    snprintf(name, sizeof(name), "%s",
             mi && mi->mode_name[0] ? mi->mode_name : "buffer");
  assist_add_section(a, "File");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Name: %s", name);
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "State: %s",
              modified ? "Modified" : "Clean");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Line: %d, Col: %d", line + 1,
              col + 1);
  if (a->enabled)
    assist_build_pages(h, a, body, line, target, mi);
  {
    char fdir[1024];

    assist_footer_dir_for(h, e, "file", dir[0] ? dir : ".", fdir,
                          sizeof(fdir));
    assist_add_code_sessions(h, a, v, fdir);
    assist_add_footers(h, a, fdir, "file");
  }
}

static int assist_session_is_main_code(const ServiceView *v,
                                       const ServiceSession *ss) {
  const ServiceViewEntry *se;
  const char *lane;
  const char *kind;

  if (!ss || !ss->id || !ss->id[0])
    return 0;
  lane = ss->lane ? ss->lane : "";
  kind = ss->lane_kind ? ss->lane_kind : "";
  if (strcmp(kind, "call") == 0)
    return 0;
  if (strcmp(lane, "subagent") == 0 && strcmp(kind, "adopt") != 0)
    return 0;
  se = (v && ss->view && ss->view[0])
           ? service_view_find_entry(v, ss->view) : NULL;
  if (se) {
    if (!host_entry_is_code(se))
      return 0;
    if (se->lane && strcmp(se->lane, "subagent") == 0 &&
        (!se->lane_kind || strcmp(se->lane_kind, "adopt") != 0))
      return 0;
    if (se->lane_kind && strcmp(se->lane_kind, "call") == 0)
      return 0;
  }
  return 1;
}

static void assist_code_session_row_text(char *out, size_t cap,
                                         const char *glyph,
                                         const char *title) {
  int gw = glyph && glyph[0]
               ? display_width_segment(glyph, strlen(glyph), NULL) : 0;

  if (gw <= 0)
    snprintf(out, cap, "   %s", title);
  else if (gw == 1)
    snprintf(out, cap, "%s  %s", glyph, title);
  else
    snprintf(out, cap, "%s %s", glyph, title);
}

static const char *assist_entry_display_state(const ServiceViewEntry *e) {
  const char *st = e && e->status ? e->status : "";

  if (!e)
    return "idle";
  if (e->pending_permission && e->pending_permission[0])
    return "permission";
  if (e->pending_question && e->pending_question[0])
    return "question";
  if ((e->error && e->error[0]) || strcmp(st, "error") == 0 ||
      strcmp(st, "failed") == 0)
    return "error";
  if (e->prompt_active || strcmp(st, "busy") == 0 ||
      strcmp(st, "running") == 0)
    return "running";
  if (strcmp(st, "done") == 0 || strcmp(st, "completed") == 0)
    return "done";
  if (strcmp(st, "stopped") == 0)
    return "stopped";
  return "idle";
}

static void assist_add_code_sessions(Host *h, HostAssist *a,
                                     const ServiceView *v, const char *dir) {
  AssistSec sec;
  const ServiceViewEntry *ae = v ? service_active_entry(v) : NULL;
  int active = v ? host_active_session_index(v) : -1;
  int nrows = 0;
  int i;

  assist_sec_begin(a, &sec, "code-sessions", "Code Sessions",
                   HOST_ASSIST_SECTION_FILL_ROWS);
  if (v && v->n_sessions > 0) {
    for (i = 0; i < v->n_sessions && nrows < HOST_ASSIST_SECTION_ROW_CAP;
         i++) {
      const ServiceSession *ss = &v->sessions[i];
      const ServiceViewEntry *se;
      const char *title;
      const char *glyph;
      char row[256];
      int current;

      if (!assist_session_is_main_code(v, ss))
        continue;
      if (!host_dir_matches_work(h, dir, ss->work))
        continue;
      se = (ss->view && ss->view[0])
               ? service_view_find_entry(v, ss->view) : NULL;
      title = ss->title && ss->title[0] ? ss->title
              : (se && se->prompt_last && se->prompt_last[0]
                     ? se->prompt_last : "New session");
      glyph = host_code_sessions_state_glyph(
          host_code_sessions_display_state(v, ss));
      current = i == active;
      if (ae && ae->session_id && ss->id &&
          strcmp(ae->session_id, ss->id) == 0)
        current = 1;
      assist_code_session_row_text(row, sizeof(row), glyph, title);
      assist_sec_row(&sec, HOST_ASSIST_LINE_TEXT, row, current,
                     HOST_ASSIST_ACTION_SESSION, 0,
                     ss->id, ss->view);
      nrows++;
    }
  }
  if (nrows == 0 && v && v->n_sessions == 0) {
    for (i = 0; i < v->n_entries && nrows < HOST_ASSIST_SECTION_ROW_CAP;
         i++) {
      const ServiceViewEntry *se = &v->entries[i];
      const char *title;
      const char *glyph;
      char row[256];
      const char *tid;
      int current;

      if (!host_entry_is_code(se))
        continue;
      if (se->lane && strcmp(se->lane, "subagent") == 0 &&
          (!se->lane_kind || strcmp(se->lane_kind, "adopt") != 0))
        continue;
      if (se->lane_kind && strcmp(se->lane_kind, "call") == 0)
        continue;
      if (!host_dir_matches_work(h, dir,
                                 se->current_dir ? se->current_dir : ""))
        continue;
      tid = se->session_id && se->session_id[0] ? se->session_id : se->id;
      if (!tid || !tid[0])
        continue;
      title = se->ext_title && se->ext_title[0] ? se->ext_title
              : (se->prompt_last && se->prompt_last[0]
                     ? se->prompt_last : "New session");
      glyph = host_code_sessions_state_glyph(assist_entry_display_state(se));
      current = ae && ae->id && se->id && strcmp(ae->id, se->id) == 0;
      assist_code_session_row_text(row, sizeof(row), glyph, title);
      assist_sec_row(&sec, HOST_ASSIST_LINE_TEXT, row, current,
                     HOST_ASSIST_ACTION_SESSION, 0, tid, se->id);
      nrows++;
    }
  }
  if (nrows == 0)
    assist_sec_row(&sec, HOST_ASSIST_LINE_DIM, "None", 0,
                   HOST_ASSIST_ACTION_NONE, 0, NULL, NULL);
  assist_sec_end(&sec);
}

static void assist_build_dir(Host *h, HostAssist *a, const ServiceView *v,
                             const ServiceViewEntry *e) {
  char path[1024], sortbuf[128], filterbuf[256], marks[160];
  int dirs = 0, files = 0, links = 0;
  int i;
  size_t used = 0;

  (void)h;
  assist_clean_copy(e->listing_path ? e->listing_path
                                    : (e->title ? e->title : "."),
                    path, sizeof(path));
  if (e->listing_has_entry_counts) {
    dirs = e->listing_dir_count;
    files = e->listing_file_count;
    links = e->listing_link_count;
  }
  else {
    for (i = 0; i < e->n_listing_entry_items; i++) {
      const ServiceListingEntry *le = &e->listing_entry_items[i];
      uint32_t type = le->mode & 0170000u;

      if (type == 0040000u)
        dirs++;
      else if (type == 0120000u)
        links++;
      else
        files++;
    }
  }
  a->dir_counts_valid = 1;
  a->dir_files = files;
  a->dir_dirs = dirs;
  a->dir_links = links;
  assist_add_section(a, "Directory");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Path: %s", path[0] ? path : ".");
  assist_clean_copy(e->listing_sort ? e->listing_sort : "name", sortbuf,
                    sizeof(sortbuf));
  assist_add_section(a, "Listing");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Sort: %s",
              sortbuf[0] ? sortbuf : "name");
  assist_clean_copy(e->listing_filter, filterbuf, sizeof(filterbuf));
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Filter: %s",
              filterbuf[0] ? filterbuf : "none");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Hidden: %s%s",
              e->listing_show_hidden ? "shown" : "hidden",
              e->listing_hidden_entries > 0 ? " entries present" : "");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Backups: %s%s",
              e->listing_show_backups ? "shown" : "hidden",
              e->listing_backup_entries > 0 ? " entries present" : "");
  assist_add_section(a, "Marks");
  marks[0] = '\0';
  for (i = 0; i < e->n_listing_marks; i++) {
    const char *m = e->listing_marks && e->listing_marks[i]
                        ? e->listing_marks[i] : "";
    char clean[128];
    int n;

    assist_clean_copy(m, clean, sizeof(clean));
    n = snprintf(marks + used, sizeof(marks) - used, "%s%s",
                 i ? ", " : "", clean);
    if (n < 0 || (size_t)n >= sizeof(marks) - used) {
      if (used + 4 < sizeof(marks))
        snprintf(marks + used, sizeof(marks) - used, "...");
      break;
    }
    used += (size_t)n;
  }
  if (e->n_listing_marks > 0)
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Marks (%d): %s",
                e->n_listing_marks, marks);
  else
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "Marks: none");
  {
    AssistSec sec;
    char counts[HOST_ASSIST_LINE_CAP];

    if (e->listing_has_entry_counts || e->n_listing_entry_items > 0 ||
        e->listing_entries <= 0) {
      if (links > 0)
        snprintf(counts, sizeof(counts), "%d files, %d dirs, %d links",
                 files, dirs, links);
      else
        snprintf(counts, sizeof(counts), "%d files, %d dirs", files, dirs);
    }
    else
      snprintf(counts, sizeof(counts), "Entries: %d", e->listing_entries);
    assist_sec_begin(a, &sec, "dir-counts", "", 0);
    assist_sec_row(&sec, HOST_ASSIST_LINE_TEXT, counts, 0,
                   HOST_ASSIST_ACTION_NONE, 0, NULL, NULL);
    assist_sec_end(&sec);
  }
  {
    char fdir[1024];

    assist_footer_dir_for(h, e, "listing", path[0] ? path : ".", fdir,
                          sizeof(fdir));
    assist_add_code_sessions(h, a, v, fdir);
    assist_add_footers(h, a, fdir, "listing");
  }
}

static const ServiceSession *assist_session_by_id(const ServiceView *v,
                                                  const char *id) {
  int i;

  if (!v || !id || !id[0])
    return NULL;
  for (i = 0; i < v->n_sessions; i++) {
    if (v->sessions[i].id && strcmp(v->sessions[i].id, id) == 0)
      return &v->sessions[i];
  }
  return NULL;
}

static const char *assist_session_title(const ServiceView *v,
                                        const ServiceSession *ss,
                                        const char *fallback) {
  const ServiceViewEntry *se;

  if (ss && ss->title && ss->title[0])
    return ss->title;
  se = (v && ss && ss->view && ss->view[0])
           ? service_view_find_entry(v, ss->view) : NULL;
  if (se && se->prompt_last && se->prompt_last[0])
    return se->prompt_last;
  return fallback ? fallback : "New session";
}

static const char *assist_lane_mark(const ServiceSession *ss,
                                    const char *status) {
  if (ss && (ss->running || ss->prompt_active ||
             (status && (strcmp(status, "running") == 0 ||
                         strcmp(status, "busy") == 0))))
    return "\xE2\x97\x8C"; /* ◌ */
  if (status && (strcmp(status, "done") == 0 ||
                 strcmp(status, "completed") == 0))
    return "\xE2\x9C\x94"; /* ✔ */
  if (status && (strcmp(status, "error") == 0 ||
                 strcmp(status, "failed") == 0))
    return "\xE2\x9C\x98"; /* ✘ */
  if (status && strcmp(status, "stopped") == 0)
    return "\xE2\x96\xAA"; /* ▪ */
  return "\xE2\x97\x8C"; /* ◌ */
}

static void assist_code_lane_row(AssistSec *sec, const ServiceView *v,
                                 const ServiceSession *ss, int as_main,
                                 int current) {
  const ServiceViewEntry *se;
  const char *title;
  const char *agent;
  const char *status;
  char row[320];
  AssistRow *row_ptr;

  se = (ss && ss->view && ss->view[0])
           ? service_view_find_entry(v, ss->view) : NULL;
  title = assist_session_title(v, ss, as_main ? "New session" : "Subagent");
  agent = ss && ss->agent && ss->agent[0] ? ss->agent : "subagent";
  status = ss && ss->status && ss->status[0] ? ss->status
           : (se && se->error && se->error[0] ? "error" : "idle");
  if (as_main)
    snprintf(row, sizeof(row), "Main");
  else
    snprintf(row, sizeof(row), "@%s %s", agent, title);
  row_ptr = assist_sec_row(sec, HOST_ASSIST_LINE_TEXT, row, current,
                           HOST_ASSIST_ACTION_SESSION, 0,
                           ss && ss->id ? ss->id : NULL,
                           ss && ss->view ? ss->view : NULL);
  if (row_ptr) {
    if (!as_main)
      snprintf(row_ptr->trailing_mark, sizeof(row_ptr->trailing_mark), "%s",
               assist_lane_mark(ss, status));
    if (current) {
      const char *sp = strchr(row, ' ');

      row_ptr->name_len = sp ? (int)(sp - row) : (int)strlen(row);
    }
  }
}

static const ServiceSession *assist_root_session(const ServiceView *v,
                                                 const char *id) {
  const ServiceSession *root = assist_session_by_id(v, id);
  int guard = 0;

  while (root && root->parent_id && root->parent_id[0] && guard < 8) {
    const ServiceSession *p = assist_session_by_id(v, root->parent_id);

    if (!p || p == root)
      break;
    root = p;
    guard++;
  }
  return root;
}

/* Bred's isSubagentActive: a lane is active while running and not idle.
 * In the service model a subagent lane has status "running" and keeps
 * prompt_active while its turn is live. */
static int assist_code_lane_active(const ServiceSession *ss) {
  if (!ss)
    return 0;
  if (ss->running || ss->prompt_active)
    return 1;
  return ss->status && (strcmp(ss->status, "running") == 0 ||
                        strcmp(ss->status, "busy") == 0) ? 1 : 0;
}

static int assist_code_filter_key_for(const ServiceViewEntry *e,
                                      const char *cur_id,
                                      const ServiceSession *root,
                                      char *out, size_t cap) {
  const char *key = NULL;

  if (!out || cap == 0)
    return 0;
  out[0] = '\0';
  if (root && root->id && root->id[0])
    key = root->id;
  else if (cur_id && cur_id[0])
    key = cur_id;
  else if (e && e->session_id && e->session_id[0])
    key = e->session_id;
  else if (e && e->id && e->id[0])
    key = e->id;
  if (!key)
    return 0;
  snprintf(out, cap, "%s", key);
  return out[0] != 0;
}

static int assist_active_code_filter_key(Host *h, char *out, size_t cap) {
  const ServiceView *v;
  const ServiceViewEntry *e;
  const ServiceSession *root;

  if (!h || !h->svc || !out || cap == 0)
    return 0;
  out[0] = '\0';
  v = service_client_view(h->svc);
  e = host_focused_entry(h);
  if (!v || !host_entry_is_code(e))
    return 0;
  root = e->session_id && e->session_id[0]
             ? assist_root_session(v, e->session_id) : NULL;
  return assist_code_filter_key_for(e, e->session_id, root, out, cap);
}

static int assist_code_filter_active_for_key(const ServiceView *v,
                                             const char *key) {
  const ServiceSession *ss;
  int i;

  if (!v || !key || !key[0])
    return 0;
  ss = assist_session_by_id(v, key);
  if (ss)
    return ss->subagents_filter &&
           strcmp(ss->subagents_filter, "active") == 0;
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if ((e->session_id && strcmp(e->session_id, key) == 0) ||
        (e->id && strcmp(e->id, key) == 0))
      return e->subagents_filter &&
             strcmp(e->subagents_filter, "active") == 0;
  }
  return 0;
}

/* Request an explicit service-backed filter mode for the root Code session.
 * Returns 1 only when the service accepted the request (and updated state). */
static int assist_code_filter_set(Host *h, const char *key, int active,
                                 const char **code_out) {
  const ServiceView *v;
  char esc[HOST_ASSIST_VIEW_CAP * 2];
  char fields[1024];
  const char *field = "session";
  int sent;
  int ok;
  const char *code = "send_failed";

  if (code_out)
    *code_out = code;
  if (!h || !h->svc || !key || !key[0])
    return 0;
  if (json_escape_string(key, esc, sizeof(esc)) != 0)
    return 0;
  v = service_client_view(h->svc);
  if (!assist_session_by_id(v, key)) {
    int found = 0;
    int i;

    for (i = 0; v && i < v->n_entries; i++) {
      if (v->entries[i].id && strcmp(v->entries[i].id, key) == 0) {
        found = 1;
        break;
      }
    }
    if (found)
      field = "view";
  }
  snprintf(fields, sizeof(fields),
           "\"action\":\"subagents-filter\",\"mode\":\"%s\",\"%s\":\"%s\"",
           active ? "active" : "all", field, esc);
  sent = host_send_window_request(h, "code-config", fields);
  ok = sent && service_client_last_ok(h->svc);
  if (ok)
    code = "ok";
  else if (sent && service_client_last_code(h->svc))
    code = service_client_last_code(h->svc);
  if (code_out)
    *code_out = code;
  return ok;
}

static void assist_build_code(Host *h, HostAssist *a, const ServiceView *v,
                              const ServiceViewEntry *e) {
  char buf[256];
  const char *status;
  const char *cur_id = e && e->session_id && e->session_id[0]
                           ? e->session_id : "";
  int active = v ? host_active_session_index(v) : -1;
  const ServiceSession *root = NULL;
  char filter_key[HOST_ASSIST_VIEW_CAP];
  int filter_active = 0;
  int i;

  if (active >= 0 && v && v->sessions[active].id &&
      v->sessions[active].id[0])
    cur_id = v->sessions[active].id;
  else if (cur_id && cur_id[0])
    root = assist_session_by_id(v, cur_id);
  else if (v && v->sessions && v->focus && v->focus[0]) {
    for (i = 0; i < v->n_sessions; i++) {
      if (v->sessions[i].view &&
          strcmp(v->sessions[i].view, v->focus) == 0) {
        cur_id = v->sessions[i].id ? v->sessions[i].id : "";
        break;
      }
    }
  }
  root = cur_id && cur_id[0] ? assist_root_session(v, cur_id) : NULL;
  if (assist_code_filter_key_for(e, cur_id, root, filter_key,
                                 sizeof(filter_key))) {
    filter_active = assist_code_filter_active_for_key(v, filter_key);
    snprintf(a->code_filter_key, sizeof(a->code_filter_key), "%s",
             filter_key);
    a->code_filter_active = filter_active;
  }
  assist_clean_copy(e->session_id, buf, sizeof(buf));
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Session: %s", buf[0] ? buf : "-");
  status = e->status && e->status[0] ? e->status
           : ((e->error && e->error[0]) ? "error" : "idle");
  {
    AssistSec sec;

    assist_sec_begin(a, &sec, "main", "", 0);
    if (root) {
      assist_code_lane_row(&sec, v, root, 1,
                           root->id && cur_id && strcmp(root->id, cur_id) == 0);
    }
    else if (cur_id && cur_id[0]) {
      (void)status;
      assist_sec_row(&sec, HOST_ASSIST_LINE_TEXT, "Main", 1,
                     HOST_ASSIST_ACTION_SESSION, 0, cur_id, e->id);
    }
    if (sec.n > 0 && filter_key[0]) {
      sec.rows[sec.n - 1].filter_state = filter_active;
      snprintf(sec.rows[sec.n - 1].filter_key,
               sizeof(sec.rows[sec.n - 1].filter_key), "%s", filter_key);
    }
    assist_sec_end(&sec);
  }
  {
    AssistSec sec;

    assist_sec_begin(a, &sec, "subagents", "Subagents",
                     HOST_ASSIST_SECTION_FILL_ROWS);
    if (v && root && root->id && root->id[0]) {
      for (i = 0; i < v->n_sessions; i++) {
        const ServiceSession *ss = &v->sessions[i];
        int is_call = ss->lane_kind && strcmp(ss->lane_kind, "call") == 0;

        if (!ss->parent_id || strcmp(ss->parent_id, root->id) != 0)
          continue;
        if (!is_call)
          continue;
        if (filter_active && !assist_code_lane_active(ss))
          continue;
        assist_code_lane_row(&sec, v, ss, 0,
                             ss->id && cur_id && strcmp(ss->id, cur_id) == 0);
      }
    }
    assist_sec_end(&sec);
  }
  {
    AssistSec sec;

    assist_sec_begin(a, &sec, "subsessions", "Subsessions",
                     HOST_ASSIST_SECTION_FILL_ROWS);
    if (v && root && root->id && root->id[0]) {
      for (i = 0; i < v->n_sessions; i++) {
        const ServiceSession *ss = &v->sessions[i];
        int is_call = ss->lane_kind && strcmp(ss->lane_kind, "call") == 0;
        int is_main = ss->lane_kind && strcmp(ss->lane_kind, "main") == 0;
        int is_sub = (ss->lane_kind && strcmp(ss->lane_kind, "adopt") == 0);

        if (!is_sub && !(ss->lane && strcmp(ss->lane, "subagent") == 0 &&
                         !is_call && !is_main))
          continue;
        if (!ss->parent_id || strcmp(ss->parent_id, root->id) != 0)
          continue;
        if (filter_active && !assist_code_lane_active(ss))
          continue;
        assist_code_lane_row(&sec, v, ss, 0,
                             ss->id && cur_id && strcmp(ss->id, cur_id) == 0);
      }
    }
    assist_sec_end(&sec);
  }
  {
    char wdir[1024];

    assist_footer_dir_for(h, e, "workspace", ".", wdir, sizeof(wdir));
    assist_add_footers(h, a, wdir, "workspace");
  }
}

static void assist_build_output(Host *h, HostAssist *a,
                                const ServiceViewEntry *e) {
  char buf[256];

  assist_add_section(a, "Command");
  assist_clean_copy(e->output_command && e->output_command[0]
                        ? e->output_command
                        : (e->title ? e->title : ""),
                    buf, sizeof(buf));
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Command: %s",
              buf[0] ? buf : "-");
  if (e->output_cwd && e->output_cwd[0]) {
    assist_clean_copy(e->output_cwd, buf, sizeof(buf));
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Cwd: %s", buf);
  }
  assist_add_section(a, "Status");
  if (e->output_status && e->output_status[0]) {
    assist_clean_copy(e->output_status, buf, sizeof(buf));
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Status: %s", buf);
  }
  else
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Status: %s",
                e->output_running ? "running" : "done");
  if (e->output_has_exit_code)
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Exit: %d", e->output_exit_code);
  if (e->output_running)
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: running");
  if (e->output_restored)
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: restored");
  if (e->output_truncated)
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "Truncated: yes");
  if (e->output_limit > 0)
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Bytes: %d of %d",
                e->output_bytes, e->output_limit);
  else
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Bytes: %d", e->output_bytes);
  if (e->output_diagnostic_count > 0 ||
      (e->output_diagnostics_truncated && e->output_diagnostic_limit > 0)) {
    assist_add_section(a, "Diagnostics");
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Diagnostics: %d%s",
                e->output_diagnostic_count,
                e->output_diagnostics_truncated ? " (truncated)" : "");
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Index: %d of %d",
                e->output_diagnostic_index,
                e->output_diagnostic_count > 0
                    ? e->output_diagnostic_count
                    : e->output_diagnostic_limit);
    if (e->output_error && e->output_error[0]) {
      assist_clean_copy(e->output_error, buf, sizeof(buf));
      if (strlen(buf) > 100)
        snprintf(buf + 97, sizeof(buf) - 97, "...");
      assist_addf(a, HOST_ASSIST_LINE_TEXT, "Error: %s", buf);
    }
  }
  else if (e->output_error && e->output_error[0]) {
    assist_add_section(a, "Error");
    assist_clean_copy(e->output_error, buf, sizeof(buf));
    if (strlen(buf) > 100)
      snprintf(buf + 97, sizeof(buf) - 97, "...");
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Error: %s", buf);
  }
  {
    char wdir[1024];
    const char *fb = e->output_cwd && e->output_cwd[0] ? e->output_cwd : ".";

    assist_footer_dir_for(h, e, "cwd", fb, wdir, sizeof(wdir));
    assist_add_footers(h, a, wdir, "cwd");
  }
}

static void assist_build_man(Host *h, HostAssist *a) {
  const HostMan *m = &h->man;
  const ServiceManResult *r = &m->result;
  char buf[512];

  snprintf(a->mode_name, sizeof(a->mode_name), "Man");
  snprintf(a->mode_key, sizeof(a->mode_key), "man");
  snprintf(a->surface, sizeof(a->surface), "man");
  snprintf(a->pane, sizeof(a->pane), "%s", h->special.pane);
  snprintf(a->view, sizeof(a->view), "man");
  assist_add_mode_header(a, a->mode_name);
  if (m->in_flight && !m->have_result)
    assist_add_line(a, HOST_ASSIST_LINE_HEADER, "Man - loading");
  else if (!m->have_result)
    assist_add_line(a, HOST_ASSIST_LINE_HEADER, "Man - no page");
  else if (r->ok)
    assist_addf(a, HOST_ASSIST_LINE_HEADER, "Man - %s(%s)",
                r->title && r->title[0] ? r->title : "?",
                r->section && r->section[0] ? r->section : "?");
  else
    assist_add_line(a, HOST_ASSIST_LINE_HEADER, "Man - unavailable");
  assist_add_section(a, "Page");
  if (r->ok) {
    assist_clean_copy(r->page && r->page[0] ? r->page
                                            : (r->title ? r->title : ""),
                      buf, sizeof(buf));
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Page: %s(%s)",
                buf[0] ? buf : "?",
                r->section && r->section[0] ? r->section : "?");
    if (r->line_count > 0)
      assist_addf(a, HOST_ASSIST_LINE_TEXT, "Line: %d of %d",
                  m->scroll_top + 1, r->line_count);
    else
      assist_add_line(a, HOST_ASSIST_LINE_TEXT, "Line: 0 of 0");
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Sections: %d%s",
                r->n_sections, r->sections_truncated ? " (truncated)" : "");
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Links: %d%s", r->n_links,
                r->links_truncated ? " (truncated)" : "");
    if (r->truncated)
      assist_add_line(a, HOST_ASSIST_LINE_TEXT, "Truncated: yes");
    if (r->n_sections > 0) {
      AssistSec sec;
      char target[HOST_ASSIST_ACTION_TARGET_CAP];
      char ref[HOST_ASSIST_ACTION_REF_CAP];
      int i;

      if (r->man_id && r->man_id[0])
        snprintf(target, sizeof(target), "%s", r->man_id);
      else if (r->request_id && r->request_id[0])
        snprintf(target, sizeof(target), "%s", r->request_id);
      else
        target[0] = '\0';
      snprintf(ref, sizeof(ref), "%s/%s",
               r->page ? r->page : "", r->section ? r->section : "");
      assist_sec_begin(a, &sec, "man-sections", "Sections", 0);
      for (i = 0; i < r->n_sections &&
                  i < HOST_ASSIST_SECTION_ROW_CAP; i++) {
        char row[256];

        if (r->sections[i].title && r->sections[i].title[0])
          snprintf(row, sizeof(row), "%s", r->sections[i].title);
        else
          snprintf(row, sizeof(row), "(section %d)", i + 1);
        assist_sec_row(&sec, HOST_ASSIST_LINE_TEXT, row,
                       i == m->section_index,
                       HOST_ASSIST_ACTION_MAN_SECTION, i, target, ref);
      }
      assist_sec_end(&sec);
    }
  }
  else if (m->in_flight && !m->have_result) {
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: loading");
  }
  else if (!m->have_result) {
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: no page");
  }
  else if (r->timed_out) {
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: timed out");
  }
  else if (r->cancelled) {
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: cancelled");
  }
  else {
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "State: unavailable");
  }
  {
    char wdir[1024];

    assist_workspace_dir(h, wdir, sizeof(wdir));
    assist_add_footers(h, a, wdir, "workspace");
  }
}

static void assist_build_special(Host *h, HostAssist *a, const char *kind) {
  const char *name = assist_special_name(kind);
  char buf[128];

  snprintf(a->mode_name, sizeof(a->mode_name), "%s", name);
  snprintf(a->mode_key, sizeof(a->mode_key), "%s", kind ? kind : "special");
  snprintf(a->surface, sizeof(a->surface), "%s", kind ? kind : "special");
  snprintf(a->pane, sizeof(a->pane), "%s", h->special.pane);
  snprintf(a->view, sizeof(a->view), "%s", kind ? kind : "special");
  assist_add_mode_header(a, a->mode_name);
  assist_add_section(a, "View");
  assist_addf(a, HOST_ASSIST_LINE_TEXT, "Kind: %s", name);
  if (strcmp(kind ? kind : "", "messages") == 0)
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Messages: %d", h->msglog.count);
  else if (strcmp(kind ? kind : "", "options") == 0)
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Options: %d", h->options.count);
  else if (strcmp(kind ? kind : "", "buffers") == 0)
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Filter: %s",
                h->buflist.filter[0] ? "active" : "none");
  else if (strcmp(kind ? kind : "", "about") == 0)
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "Native build information");
  else if (strcmp(kind ? kind : "", "describe") == 0)
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "Buffer description");
  else if (strcmp(kind ? kind : "", "describe-command") == 0) {
    assist_clean_copy(h->dcmd.command, buf, sizeof(buf));
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Command: %s",
                buf[0] ? buf : "-");
  }
  else if (strcmp(kind ? kind : "", "describe-bindings") == 0) {
    assist_clean_copy(h->dbind.surface, buf, sizeof(buf));
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "Bindings for: %s",
                buf[0] ? buf : "-");
  }
  {
    char wdir[1024];

    assist_workspace_dir(h, wdir, sizeof(wdir));
    assist_add_footers(h, a, wdir, "workspace");
  }
}

static void assist_build_safe_text(HostAssist *a) {
  size_t used = 0;
  int i;
  int first = 1;

  used = (size_t)snprintf(a->safe_text, sizeof(a->safe_text), "Assist");
  if (a->mode_name[0] && used + 2 < sizeof(a->safe_text))
    used += (size_t)snprintf(a->safe_text + used, sizeof(a->safe_text) - used,
                             " %s", a->mode_name);
  if (a->n_sections > 0 && used + 2 < sizeof(a->safe_text))
    used += (size_t)snprintf(a->safe_text + used, sizeof(a->safe_text) - used,
                             ":");
  for (i = 0; i < a->n_lines && used + 2 < sizeof(a->safe_text); i++) {
    if (a->lines[i].kind != HOST_ASSIST_LINE_SECTION)
      continue;
    used += (size_t)snprintf(a->safe_text + used, sizeof(a->safe_text) - used,
                             "%s %s", first ? "" : ",", a->lines[i].text);
    first = 0;
  }
}

static void assist_build_current_text(HostAssist *a) {
  size_t used = 0;
  int i;
  int first = 1;

  a->current_text[0] = '\0';
  for (i = 0; i < a->n_key_sections; i++) {
    const HostAssistSection *s = &a->sections[i];
    int n;

    if (s->current < 0)
      continue;
    n = snprintf(a->current_text + used,
                 sizeof(a->current_text) - used, "%s%s:%d",
                 first ? "" : ",", s->key, s->current);
    if (n < 0 || (size_t)n >= sizeof(a->current_text) - used)
      break;
    used += (size_t)n;
    first = 0;
  }
}

static void assist_update_geometry(Host *h);

static void host_assist_build_content_pass(Host *h) {
  HostAssist *a = &h->assist;
  const ServiceView *v = h->svc ? service_client_view(h->svc) : NULL;
  const ServiceViewEntry *e = NULL;
  const ServicePane *p = NULL;
  const char *special = assist_special_kind(h);
  HostModeInfo mi;
  char title[512], htxt[768];
  int modified = 0;
  int i;
  uint64_t ch = 1469598103934665603ULL;

  a->n_lines = 0;
  a->n_sections = 0;
  a->n_key_sections = 0;
  a->n_actions = 0;
  a->dir_counts_valid = 0;
  a->dir_files = 0;
  a->dir_dirs = 0;
  a->dir_links = 0;
  a->footer_reserve = 3;
  a->dir_footer_valid = 0;
  a->dir_footer_line = -1;
  a->dir_footer_path_len = 0;
  a->dir_footer_len = 0;
  a->dir_footer_scope[0] = '\0';
  a->dir_footer_fp = 0;
  a->content_lines = 0;
  a->footer_lines = 0;
  a->footer_rows = 0;
  a->footer_y = 0;
  a->content_view_rows = 0;
  a->footer_first_row = 0;
  a->scroll_max = 0;
  a->full_rows = 0;
  a->footer_display_n = 0;
  a->dir_segments = 0;
  a->dir_link_cells = 0;
  a->n_cells = 0;
  a->current_text[0] = '\0';
  a->surface[0] = '\0';
  a->mode_key[0] = '\0';
  a->mode_name[0] = '\0';
  a->pane[0] = '\0';
  a->view[0] = '\0';
  a->code_filter_key[0] = '\0';
  a->code_filter_active = 0;
  if (special) {
    if (strcmp(special, "man") == 0)
      assist_build_man(h, a);
    else
      assist_build_special(h, a, special);
    goto finish;
  }
  if (!host_mode_info_current(h, &mi, &e, &p)) {
    if (h->svc && v) {
      a->pane[0] = '\0';
      if (service_active_pane(v))
        snprintf(a->pane, sizeof(a->pane), "%s",
                 service_active_pane(v)->id
                     ? service_active_pane(v)->id : "");
    }
    snprintf(a->mode_name, sizeof(a->mode_name), "No view");
    snprintf(a->mode_key, sizeof(a->mode_key), "none");
    snprintf(a->surface, sizeof(a->surface), "none");
    snprintf(a->view, sizeof(a->view), "-");
    assist_add_mode_header(a, a->mode_name);
    assist_add_section(a, "View");
    assist_add_line(a, HOST_ASSIST_LINE_TEXT, "No active view");
    {
      char wdir[1024];

      assist_workspace_dir(h, wdir, sizeof(wdir));
      assist_add_footers(h, a, wdir, "workspace");
    }
    goto finish;
  }
  snprintf(a->mode_key, sizeof(a->mode_key), "%s", mi.mode_key);
  snprintf(a->mode_name, sizeof(a->mode_name), "%s", mi.mode_name);
  snprintf(a->surface, sizeof(a->surface), "%s",
           e && e->surface ? e->surface : mi.surface);
  if (p && p->id)
    snprintf(a->pane, sizeof(a->pane), "%s", p->id);
  if (e && e->id)
    snprintf(a->view, sizeof(a->view), "%s", e->id);
  else if (!h->svc && h->core && slice_current_index(h->core) >= 0)
    snprintf(a->view, sizeof(a->view), "%s",
             slice_current_name(h->core));
  title[0] = '\0';
  if (e) {
    const char *raw = e->title;

    if (host_entry_is_editable(e)) {
      raw = e->buffer_name && e->buffer_name[0] ? e->buffer_name
                                                : e->title;
      modified = e->modified ? 1 : 0;
    }
    else if (host_entry_is_dir(e)) {
      raw = e->listing_path ? e->listing_path : e->title;
    }
    else if (host_entry_is_code(e)) {
      raw = e->ext_title && e->ext_title[0] ? e->ext_title
               : (e->title ? e->title : e->session_id);
    }
    else if (host_entry_is_output(e)) {
      raw = e->title ? e->title : e->output_command;
    }
    assist_clean_copy(raw, title, sizeof(title));
  }
  else if (h->core && slice_current_index(h->core) >= 0) {
    assist_clean_copy(slice_current_name(h->core), title, sizeof(title));
    modified = slice_current_modified(h->core) ? 1 : 0;
  }
  if (!title[0])
    snprintf(title, sizeof(title), "(no title)");
  if (modified)
    snprintf(htxt, sizeof(htxt), "%s (modified)", title);
  else
    snprintf(htxt, sizeof(htxt), "%s", title);
  assist_add_mode_header(a, a->mode_name);
  assist_add_line(a, HOST_ASSIST_LINE_HEADER, htxt);
  if (e) {
    if (host_entry_is_dir(e))
      assist_build_dir(h, a, v, e);
    else if (host_entry_is_code(e))
      assist_build_code(h, a, v, e);
    else if (host_entry_is_output(e))
      assist_build_output(h, a, e);
    else if (host_entry_is_editable(e))
      assist_build_editable(h, a, v, e, &mi);
    else {
      char wdir[1024];

      assist_add_section(a, "View");
      assist_addf(a, HOST_ASSIST_LINE_TEXT, "Kind: %s",
                  e->surface ? e->surface : "view");
      if (e->status && e->status[0])
        assist_addf(a, HOST_ASSIST_LINE_TEXT, "Status: %s", e->status);
      assist_footer_dir_for(h, e, "workspace", ".", wdir, sizeof(wdir));
      assist_add_footers(h, a, wdir, "workspace");
    }
  }
  else if (h->core && slice_current_index(h->core) >= 0)
    assist_build_editable(h, a, v, NULL, &mi);
  else if (h->svc && v && v->n_panes == 0 && v->has_buffer) {
    /* Legacy service local buffer shape: header already names the buffer. */
    char fdir[1024];

    assist_add_section(a, "File");
    assist_addf(a, HOST_ASSIST_LINE_TEXT, "State: %s",
                v->modified ? "Modified" : "Clean");
    if (v->point_line >= 0)
      assist_addf(a, HOST_ASSIST_LINE_TEXT, "Line: %d, Col: %d",
                  v->point_line + 1, v->point_col + 1);
    (void)host_active_current_dir(h, fdir, sizeof(fdir));
    assist_add_code_sessions(h, a, v, fdir);
    {
      char wdir[1024];

      assist_workspace_dir(h, wdir, sizeof(wdir));
      assist_add_footers(h, a, wdir, "workspace");
    }
  }
  else {
    char wdir[1024];

    assist_workspace_dir(h, wdir, sizeof(wdir));
    assist_add_footers(h, a, wdir, "workspace");
  }

finish:
  a->footer_reserve = 0;
  assist_build_current_text(a);
  assist_build_safe_text(a);
  for (i = 0; i < a->n_lines; i++) {
    ch = assist_hash_i64(ch, a->lines[i].kind);
    ch = assist_hash_i64(ch, a->lines[i].current);
    ch = assist_hash_i64(ch, a->lines[i].name_len);
    ch = assist_hash_i64(ch, a->lines[i].action_kind);
    ch = assist_hash_i64(ch, a->lines[i].action_index);
    ch = assist_hash_i64(ch, a->lines[i].section);
    ch = assist_hash_i64(ch, a->lines[i].row);
    ch = assist_hash_i64(ch, a->lines[i].primary_cell);
    ch = assist_hash_str(ch, a->lines[i].text);
  }
  for (i = 0; i < a->n_cells; i++) {
    const HostAssistCell *c = &a->cells[i];

    ch = assist_hash_i64(ch, c->line);
    ch = assist_hash_i64(ch, c->col);
    ch = assist_hash_i64(ch, c->cols);
    ch = assist_hash_i64(ch, c->style);
    ch = assist_hash_i64(ch, c->action_kind);
    ch = assist_hash_i64(ch, c->target_len);
    ch = assist_hash_i64(ch, (long long)c->target_fp);
    ch = assist_hash_str(ch, c->scope);
  }
  for (i = 0; i < a->n_key_sections; i++) {
    const HostAssistSection *s = &a->sections[i];

    ch = assist_hash_str(ch, s->key);
    ch = assist_hash_str(ch, s->heading);
    ch = assist_hash_i64(ch, s->n_rows);
    ch = assist_hash_i64(ch, s->current);
    ch = assist_hash_i64(ch, s->scroll);
    ch = assist_hash_i64(ch, s->window_rows);
    ch = assist_hash_i64(ch, s->shown);
  }
  ch = assist_hash_i64(ch, a->n_lines);
  ch = assist_hash_i64(ch, a->n_sections);
  ch = assist_hash_i64(ch, a->n_actions);
  ch = assist_hash_str(ch, a->current_text);
  a->content_hash = ch ? ch : 1;
}

static int assist_fill_key_is_lane(const char *key) {
  return key && (strcmp(key, "main") == 0 ||
                 strcmp(key, "subagents") == 0 ||
                 strcmp(key, "subsessions") == 0);
}

/* Size dynamic list sections from the free height left after fixed content.
 * The measurement pass built every fixed line and each dynamic list heading
 * with zero rows, so the spare pixels are exact modulo each active list's
 * body-group padding. One row is always kept per nonempty list; remaining
 * rows are shared round-robin so short lists release their unused share. */
static void assist_plan_fill_windows(Host *h) {
  HostAssist *a;
  int i;
  int line_h;
  int viewport_h;
  int overhead = 0;
  int budget;
  int line_capacity;
  int used = 0;
  int remaining;

  if (!h)
    return;
  a = &h->assist;
  line_h = h->line_h > 0 ? h->line_h : 1;
  viewport_h = (a->footer_rows > 0 ? a->footer_y : a->y1) - a->y0;
  if (viewport_h < 0)
    viewport_h = 0;
  for (i = 0; i < a->n_fill_plans; i++) {
    HostAssistFillPlan *p = &a->fill_plans[i];

    if (p->total <= 0)
      continue;
    overhead += 2 * a->box_pad_y_px;
    if (!assist_fill_key_is_lane(p->key))
      overhead += a->border_px;
  }
  budget = (viewport_h - a->content_height_px - overhead) / line_h;
  if (budget < 0)
    budget = 0;
  line_capacity = (HOST_ASSIST_MAX_LINES - 3) - a->content_lines;
  if (line_capacity < 0)
    line_capacity = 0;
  if (budget > line_capacity)
    budget = line_capacity;
  for (i = 0; i < a->n_fill_plans; i++) {
    HostAssistFillPlan *p = &a->fill_plans[i];
    int base;

    if (p->total <= 0) {
      p->window = 0;
      continue;
    }
    base = p->total < HOST_ASSIST_SECTION_WINDOW_ROWS
               ? p->total : HOST_ASSIST_SECTION_WINDOW_ROWS;
    p->window = base;
    used += base;
  }
  remaining = budget - used;
  if (remaining < 0)
    remaining = 0;
  while (remaining > 0) {
    int progress = 0;

    for (i = 0; i < a->n_fill_plans && remaining > 0; i++) {
      HostAssistFillPlan *p = &a->fill_plans[i];

      if (p->window < p->total) {
        p->window++;
        remaining--;
        progress = 1;
      }
    }
    if (!progress)
      break;
  }
}

static void host_assist_build_content(Host *h) {
  HostAssist *a;

  if (!h)
    return;
  a = &h->assist;
  a->fill_measure = 1;
  a->n_fill_plans = 0;
  host_assist_build_content_pass(h);
  if (a->n_fill_plans > 0) {
    int saved_scroll = a->scroll_top;

    assist_update_geometry(h);
    a->scroll_top = saved_scroll;
    assist_plan_fill_windows(h);
    a->fill_measure = 0;
    host_assist_build_content_pass(h);
  }
  else
    a->fill_measure = 0;
}

/* ---------- layout / geometry ---------- */

int host_assist_layout(Host *h, int frame_cols, int W, int s) {
  HostAssist *a;
  int cols = frame_cols;
  int need;

  if (!h)
    return frame_cols;
  a = &h->assist;
  if (frame_cols < 1)
    frame_cols = 1;
  if (frame_cols > HOST_ASSIST_MAX_COLS)
    frame_cols = HOST_ASSIST_MAX_COLS;
  a->frame_cols = frame_cols;
  a->y0 = h->content_top;
  a->y1 = h->status_top;
  a->visible = 0;
  a->narrow = 0;
  a->sidebar_cols = 0;
  a->main_cols = frame_cols;
  a->sep_x0 = 0;
  a->sep_x1 = 0;
  a->body_x0 = 0;
  a->body_x1 = 0;
  a->content_rows = 1;
  if (h->line_h > 0 && a->y1 > a->y0) {
    a->content_rows = (a->y1 - a->y0) / h->line_h;
    if (a->content_rows < 1)
      a->content_rows = 1;
  }
  if (!a->enabled)
    return frame_cols;
  need = HOST_ASSIST_MIN_COLS + HOST_ASSIST_MIN_MAIN_COLS;
  if (frame_cols < need) {
    a->narrow = 1;
    return frame_cols;
  }
  if (a->width > 0)
    cols = a->width;
  else
    cols = frame_cols / 4;
  if (cols < HOST_ASSIST_MIN_COLS)
    cols = HOST_ASSIST_MIN_COLS;
  if (cols > frame_cols - HOST_ASSIST_MIN_MAIN_COLS)
    cols = frame_cols - HOST_ASSIST_MIN_MAIN_COLS;
  if (cols < 1) {
    a->narrow = 1;
    return frame_cols;
  }
  a->visible = 1;
  a->sidebar_cols = cols;
  a->main_cols = frame_cols - cols;
  a->sep_x0 = h->margin_px +
              (int)llround((double)a->main_cols * h->cell_w);
  if (a->sep_x0 < 0)
    a->sep_x0 = 0;
  if (a->sep_x0 > W)
    a->sep_x0 = W;
  a->sep_x1 = a->sep_x0 + (s > 0 ? s : 1);
  if (a->sep_x1 > W)
    a->sep_x1 = W;
  a->body_x0 = a->sep_x1 + 3 * (s > 0 ? s : 1);
  a->body_x1 = W - h->margin_px;
  if (a->body_x1 <= a->body_x0)
    a->body_x1 = W - (s > 0 ? s : 1);
  if (a->body_x1 <= a->body_x0) {
    a->visible = 0;
    a->sidebar_cols = 0;
    a->main_cols = frame_cols;
    a->sep_x0 = a->sep_x1 = a->body_x0 = a->body_x1 = 0;
    a->narrow = 1;
    return frame_cols;
  }
  return a->main_cols;
}

/* ---------- bounded log ---------- */

void host_assist_log(Host *h, const char *source, const char *event,
                     int force) {
  HostAssist *a;
  uint64_t sig = 1469598103934665603ULL;
  char srcbuf[64], evbuf[64], vb[160], pb[128], safe[192], cur[192];
  int forced = force ? 1 : 0;
  int visible_cells = 0;
  int visible_dir = 0;
  int i;
  int j;

  if (!h || h->opt.quiet_log || h->opt.dev_log)
    return;
  a = &h->assist;
  sig = assist_hash_i64(sig, a->enabled);
  sig = assist_hash_i64(sig, a->visible);
  sig = assist_hash_i64(sig, a->narrow);
  sig = assist_hash_i64(sig, a->width);
  sig = assist_hash_i64(sig, a->frame_cols);
  sig = assist_hash_i64(sig, a->main_cols);
  sig = assist_hash_i64(sig, a->sidebar_cols);
  sig = assist_hash_i64(sig, a->sep_x0);
  sig = assist_hash_i64(sig, a->sep_x1);
  sig = assist_hash_i64(sig, a->body_x0);
  sig = assist_hash_i64(sig, a->body_x1);
  sig = assist_hash_i64(sig, a->y0);
  sig = assist_hash_i64(sig, a->y1);
  sig = assist_hash_i64(sig, a->content_rows);
  sig = assist_hash_i64(sig, a->content_view_rows);
  sig = assist_hash_i64(sig, a->footer_lines);
  sig = assist_hash_i64(sig, a->footer_rows);
  sig = assist_hash_i64(sig, a->footer_y);
  sig = assist_hash_i64(sig, a->scroll_max);
  sig = assist_hash_i64(sig, a->scroll_top);
  sig = assist_hash_i64(sig, a->n_lines);
  sig = assist_hash_i64(sig, a->content_lines);
  sig = assist_hash_i64(sig, a->n_cells);
  sig = assist_hash_i64(sig, a->dir_segments);
  sig = assist_hash_i64(sig, a->dir_link_cells);
  sig = assist_hash_i64(sig, a->n_sections);
  sig = assist_hash_i64(sig, a->n_key_sections);
  sig = assist_hash_i64(sig, a->n_actions);
  sig = assist_hash_i64(sig, a->dir_counts_valid);
  sig = assist_hash_i64(sig, a->dir_files);
  sig = assist_hash_i64(sig, a->dir_dirs);
  sig = assist_hash_i64(sig, a->dir_links);
  sig = assist_hash_i64(sig, a->dir_footer_valid);
  sig = assist_hash_i64(sig, a->dir_footer_line);
  sig = assist_hash_i64(sig, a->dir_footer_path_len);
  sig = assist_hash_i64(sig, a->dir_footer_len);
  sig = assist_hash_str(sig, a->dir_footer_scope);
  sig = assist_hash_i64(sig, (long long)a->dir_footer_fp);
  sig = assist_hash_i64(sig, a->vc_loaded);
  sig = assist_hash_i64(sig, a->vc_ok);
  sig = assist_hash_i64(sig, a->vc_dirty);
  sig = assist_hash_i64(sig, a->vc_detached);
  sig = assist_hash_i64(sig, a->vc_no_head);
  sig = assist_hash_i64(sig, a->vc_in_flight);
  sig = assist_hash_str(sig, a->vc_state);
  sig = assist_hash_i64(sig,
                        (long long)assist_vc_fingerprint(a));
  sig = assist_hash_i64(sig, (long long)a->content_hash);
  sig = assist_hash_i64(sig, host_theme_cache_key(h));
  sig = assist_hash_i64(sig, h->scale);
  sig = assist_hash_str(sig, a->surface);
  sig = assist_hash_str(sig, a->mode_key);
  sig = assist_hash_str(sig, a->mode_name);
  sig = assist_hash_str(sig, a->pane);
  sig = assist_hash_str(sig, a->view);
  sig = assist_hash_str(sig, a->safe_text);
  sig = assist_hash_str(sig, a->current_text);
  for (i = 0; i < a->n_key_sections; i++) {
    sig = assist_hash_str(sig, a->sections[i].key);
    sig = assist_hash_i64(sig, a->sections[i].n_rows);
    sig = assist_hash_i64(sig, a->sections[i].current);
    sig = assist_hash_i64(sig, a->sections[i].scroll);
    sig = assist_hash_i64(sig, a->sections[i].shown);
  }
  if (!forced && a->log_valid && sig == a->log_sig)
    return;
  a->log_sig = sig;
  a->log_valid = 1;
  for (i = 0; i < a->n_cells; i++) {
    for (j = 0; j < a->footer_display_n; j++) {
      if (a->cells[i].line == a->footer_display[j]) {
        visible_cells++;
        if (a->cells[i].action_kind == HOST_ASSIST_ACTION_OPEN_DIR)
          visible_dir++;
        break;
      }
    }
  }
  log_escape_text(source ? source : "", srcbuf, sizeof(srcbuf));
  log_escape_text(event ? event : "", evbuf, sizeof(evbuf));
  log_escape_text(a->view, vb, sizeof(vb));
  log_escape_text(a->pane, pb, sizeof(pb));
  log_escape_text_limit(a->safe_text, safe, sizeof(safe), 160);
  log_escape_text_limit(a->current_text, cur, sizeof(cur), 160);
  printf("info host_assist source=%s event=%s surface=%s pane=%s view=\"%s\" "
         "mode=%s visible=%d enabled=%d narrow=%d width=%d requested_width=%d "
         "sidebar_cols=%d frame_cols=%d main_cols=%d x0=%d x1=%d y0=%d "
         "y1=%d rows=%d total=%d content_total=%d content_rows=%d "
         "scroll_max=%d footer_lines=%d footer_rows=%d footer_first_row=%d "
         "footer_y=%d footer_first_line=%d footer_cells=%d footer_links=%d "
         "footer_dir_segments=%d footer_dir_links=%d sections=%d scroll=%d "
         "hash=%llx scale=%d theme=%s text=\"%s\" actions=%d current=\"%s\" "
         "dir_counts=%d dir_files=%d dir_dirs=%d dir_links=%d dir_footer=%d "
         "dir_footer_line=%d dir_footer_scope=%s dir_path_len=%d "
         "dir_footer_len=%d dir_footer_fp=%llx vc_loaded=%d vc_state=%s "
         "vc_branch_len=%d vc_head_len=%d vc_dirty=%d vc_detached=%d "
         "vc_no_head=%d vc_in_flight=%d vc_fp=%llx\n",
         srcbuf, evbuf, a->surface[0] ? a->surface : "-",
         pb[0] ? pb : "-", vb[0] ? vb : "-",
         a->mode_key[0] ? a->mode_key : "-", a->visible, a->enabled,
         a->narrow, a->visible ? a->sidebar_cols : a->width,
         a->width, a->sidebar_cols, a->frame_cols, a->main_cols,
         a->sep_x0, a->body_x1, a->y0, a->y1, a->content_rows,
         a->content_lines, a->content_lines, a->content_view_rows,
         a->scroll_max, a->footer_lines, a->footer_rows, a->footer_first_row,
         a->footer_y, a->content_lines, visible_cells,
         visible_cells, a->dir_segments, visible_dir,
         a->n_sections, a->scroll_top,
         (unsigned long long)a->content_hash, h->scale,
         host_theme_name(h), safe, a->n_actions, cur, a->dir_counts_valid,
         a->dir_files, a->dir_dirs, a->dir_links, a->dir_footer_valid,
         a->dir_footer_line,
         a->dir_footer_scope[0] ? a->dir_footer_scope : "-",
         a->dir_footer_path_len, a->dir_footer_len,
         a->dir_footer_fp, a->vc_loaded,
         a->vc_state[0] ? a->vc_state : "not_loaded",
         (int)strlen(a->vc_branch), (int)strlen(a->vc_head), a->vc_dirty,
         a->vc_detached, a->vc_no_head, a->vc_in_flight,
         assist_vc_fingerprint(a));
  fflush(stdout);
}

/* ---------- prepare / draw ---------- */

/* Bred assist.css --clr-fill equivalent (todo 148): Solarized dark/light map
 * to status_bg (#15414b / #eee8d5, matching --clr-fill base02Light/base2 and
 * the shared tab/overlay/gutter fill token); modern dark/light use the same
 * elevated fill surface (#27292d / #eaeaea). No new palette token is
 * introduced; Assist body uses palette background so the fill reads. */
static HostColor assist_fill_color(const HostPalette *pal) {
  return pal->status_bg;
}

/* CSS rem in Bred is 16px root; host font pixel size is size_px * scale, so
 * 0.5rem = px/2, 0.25rem = px/4, 2rem = 2*px and a 1px CSS border = scale px.
 * Insets clamp so narrow panes keep at least 4 cells of usable text width;
 * cramped tiny panes drop vertical rhythm to preserve visible rows. */
static void assist_update_metrics(Host *h) {
  HostAssist *a;
  int s;
  int px;
  int width;
  int min_w;
  int outer;
  int box;
  int inner_w;
  int text_w;
  int cols;
  int line_h;
  int rows;

  if (!h)
    return;
  a = &h->assist;
  s = h->scale > 0 ? h->scale : 1;
  px = (h->opt.size_px > 0 ? h->opt.size_px : 16) * s;
  a->outer_pad_px = px / 2;
  a->box_pad_x_px = px / 4;
  a->box_pad_y_px = px / 4;
  a->section_gap_px = px / 2;
  a->end_spacer_px = 2 * px;
  a->border_px = s > 0 ? s : 1;
  a->inner_x0 = a->body_x0;
  a->inner_x1 = a->body_x1;
  a->text_x0 = a->body_x0;
  a->text_x1 = a->body_x1;
  a->text_cols = a->sidebar_cols > 0 ? a->sidebar_cols - 1 : 0;
  if (a->visible && a->body_x1 > a->body_x0) {
    width = a->body_x1 - a->body_x0;
    min_w = (int)llround((h->cell_w > 0.0 ? h->cell_w
                                          : (double)px * 0.6) * 4.0);
    if (min_w < 1)
      min_w = 1;
    outer = a->outer_pad_px;
    if (width - 2 * outer < min_w)
      outer = width > min_w ? (width - min_w) / 2 : 0;
    if (outer < 0)
      outer = 0;
    a->inner_x0 = a->body_x0 + outer;
    a->inner_x1 = a->body_x1 - outer;
    if (a->inner_x1 <= a->inner_x0) {
      a->inner_x0 = a->body_x0;
      a->inner_x1 = a->body_x1;
    }
    inner_w = a->inner_x1 - a->inner_x0;
    box = a->box_pad_x_px;
    if (inner_w - 2 * box < min_w)
      box = inner_w > min_w ? (inner_w - min_w) / 2 : 0;
    if (box < 0)
      box = 0;
    a->text_x0 = a->inner_x0 + box;
    a->text_x1 = a->inner_x1 - box;
    if (a->text_x1 <= a->text_x0) {
      a->text_x0 = a->inner_x0;
      a->text_x1 = a->inner_x1;
    }
    text_w = a->text_x1 - a->text_x0;
    cols = (int)floor((double)text_w /
                      (h->cell_w > 0.0 ? h->cell_w : 1.0));
    if (cols < 1)
      cols = 1;
    a->text_cols = cols;
  }
  line_h = h->line_h > 0 ? h->line_h : 1;
  rows = (a->y1 > a->y0) ? (a->y1 - a->y0) / line_h : 1;
  if (rows < 1)
    rows = 1;
  if (rows <= 3) {
    /* Tiny/clamped pane: keep row geometry compact so content remains visible
     * above the pinned footer; header fills/borders still render. */
    a->outer_pad_px = 0;
    a->box_pad_y_px = 0;
    a->section_gap_px = 0;
    a->end_spacer_px = 0;
  }
}

static int assist_content_bottom(const HostAssist *a) {
  if (!a)
    return 0;
  return a->footer_rows > 0 ? a->footer_y : a->y1;
}

static int assist_scroll_origin_y(const Host *h, const HostAssist *a) {
  int y0;

  if (!h || !a)
    return 0;
  y0 = a->y0;
  if (a->scroll_top > 0 && a->scroll_top < a->n_geom)
    return y0 - a->geom[a->scroll_top].band_y;
  return y0;
}

static int assist_line_at_y(const Host *h, const HostAssist *a, int by) {
  int origin;
  int bottom;
  int i;

  if (!h || !a || !a->visible)
    return -1;
  origin = assist_scroll_origin_y(h, a);
  bottom = assist_content_bottom(a);
  if (by < a->y0 || by >= bottom)
    return -1;
  for (i = 0; i < a->n_geom; i++) {
    int top = origin + a->geom[i].band_y;
    int bot = top + a->geom[i].band_h;

    if (by >= top && by < bot)
      return i;
  }
  return -1;
}

static int assist_body_same_group(const HostAssistLine *a,
                                  const HostAssistLine *b) {
  if (!a || !b)
    return 0;
  if (a->kind == HOST_ASSIST_LINE_HEADER ||
      a->kind == HOST_ASSIST_LINE_SECTION ||
      b->kind == HOST_ASSIST_LINE_HEADER ||
      b->kind == HOST_ASSIST_LINE_SECTION)
    return 0;
  if (a->section >= 0 || b->section >= 0)
    return a->section >= 0 && a->section == b->section;
  return 1;
}

static int assist_is_code_lane_section(const HostAssist *a,
                                       const HostAssistLine *ln) {
  const char *key;

  if (!a || !ln || ln->section < 0 || ln->section >= a->n_key_sections)
    return 0;
  key = a->sections[ln->section].key;
  return strcmp(key, "main") == 0 || strcmp(key, "subagents") == 0 ||
         strcmp(key, "subsessions") == 0;
}

/* Build the shared per-content-line geometry: outer top padding, 0.5rem gap
 * before each section heading, 0.25rem padded header bands with --clr-fill,
 * 0.25rem padded body groups with 1px fill border-bottom (suppressed between
 * Code Main/Subagents/Subsessions, which are one list), and a 2rem end spacer
 * after the last content group. */
static void assist_build_line_geometry(Host *h) {
  HostAssist *a;
  int line_h;
  int cursor = 0;
  int n;
  int i;

  if (!h)
    return;
  a = &h->assist;
  line_h = h->line_h > 0 ? h->line_h : 1;
  n = a->content_lines;
  if (n > a->n_lines)
    n = a->n_lines;
  if (n > HOST_ASSIST_MAX_LINES)
    n = HOST_ASSIST_MAX_LINES;
  if (n < 0)
    n = 0;
  a->n_geom = 0;
  a->content_height_px = 0;
  for (i = 0; i < n; i++) {
    const HostAssistLine *ln = &a->lines[i];
    const HostAssistLine *prev = i > 0 ? &a->lines[i - 1] : NULL;
    const HostAssistLine *next = i + 1 < n ? &a->lines[i + 1] : NULL;
    HostAssistRowGeom *g = &a->geom[i];
    int is_header = ln->kind == HOST_ASSIST_LINE_HEADER;
    int is_section = ln->kind == HOST_ASSIST_LINE_SECTION;
    int pre = 0;
    int band_h = line_h;
    int text_dy = 0;
    int fill = 0;
    int group_end = 0;
    int lane_group_end = 0;

    memset(g, 0, sizeof(*g));
    g->border_y = -1;
    g->top_border_y = -1;
    g->text_x = is_header ? a->inner_x0 : a->text_x0;
    if (is_header) {
      pre = i == 0 ? a->outer_pad_px : 0;
    }
    else if (is_section) {
      int gap = a->section_gap_px;

      pre = (i == 0 ? a->outer_pad_px : 0) + gap;
      band_h = line_h + 2 * a->box_pad_y_px;
      text_dy = a->box_pad_y_px;
      fill = 1;
    }
    else {
      int same_prev = assist_body_same_group(prev, ln);

      if (!same_prev)
        pre = (i == 0 ? a->outer_pad_px : 0) + a->box_pad_y_px;
      group_end = !assist_body_same_group(ln, next);
      if (group_end && assist_is_code_lane_section(a, ln)) {
        group_end = 0;
        lane_group_end = 1;
      }
    }
    cursor += pre;
    g->band_y = cursor;
    g->band_h = band_h;
    g->text_dy = text_dy;
    g->fill = fill;
    cursor += band_h;
    if (group_end) {
      g->border_y = cursor + a->box_pad_y_px;
      g->border_h = a->border_px;
      cursor += a->box_pad_y_px + a->border_px;
    }
    else if (lane_group_end) {
      cursor += a->box_pad_y_px;
    }
    a->n_geom = i + 1;
  }
  cursor += a->end_spacer_px;
  a->content_height_px = cursor;
}

static void assist_update_geometry(Host *h) {
  HostAssist *a;
  int rows = 1;
  int line_h;
  int i;
  int viewport_h;
  int max_scroll_px;

  if (!h)
    return;
  a = &h->assist;
  line_h = h->line_h > 0 ? h->line_h : 1;
  if (h->line_h > 0 && a->y1 > a->y0) {
    rows = (a->y1 - a->y0) / h->line_h;
    if (rows < 1)
      rows = 1;
  }
  a->content_rows = rows;
  a->full_rows = rows;
  if (a->footer_lines < 0)
    a->footer_lines = 0;
  if (a->footer_lines > HOST_ASSIST_FOOTER_MAX_LINES)
    a->footer_lines = HOST_ASSIST_FOOTER_MAX_LINES;
  if (a->footer_lines > 0) {
    int max_footer = rows > 1 ? rows - 1 : 1;

    if (max_footer > a->footer_lines)
      max_footer = a->footer_lines;
    if (max_footer > HOST_ASSIST_FOOTER_MAX_LINES)
      max_footer = HOST_ASSIST_FOOTER_MAX_LINES;
    if (max_footer < 0)
      max_footer = 0;
    a->footer_rows = max_footer;
  }
  else
    a->footer_rows = 0;
  a->content_view_rows = rows - a->footer_rows;
  if (a->content_view_rows < 0)
    a->content_view_rows = 0;
  a->footer_first_row = a->content_view_rows;
  a->footer_y = a->y1 - a->footer_rows * line_h;
  if (a->footer_y < a->y0)
    a->footer_y = a->y0;
  if (a->footer_y > a->y1)
    a->footer_y = a->y1;
  a->footer_display_n = 0;
  if (a->footer_rows > 0 && a->footer_lines > 0) {
    if (a->footer_rows >= a->footer_lines) {
      for (i = 0; i < a->footer_lines &&
                  a->footer_display_n < HOST_ASSIST_FOOTER_MAX_LINES; i++)
        a->footer_display[a->footer_display_n++] = a->content_lines + i;
    }
    else {
      /* Tiny/clamped pane: always keep the Dir line at the bottom and fit
       * leading VC lines above it as space allows. */
      int slots = a->footer_rows - 1;

      for (i = 0; i < slots && i < a->footer_lines - 1 &&
                  a->footer_display_n < HOST_ASSIST_FOOTER_MAX_LINES - 1;
           i++)
        a->footer_display[a->footer_display_n++] = a->content_lines + i;
      if (a->footer_display_n < HOST_ASSIST_FOOTER_MAX_LINES)
        a->footer_display[a->footer_display_n++] =
            a->content_lines + a->footer_lines - 1;
    }
  }
  assist_update_metrics(h);
  assist_build_line_geometry(h);
  viewport_h = assist_content_bottom(a) - a->y0;
  if (viewport_h < 0)
    viewport_h = 0;
  max_scroll_px = a->content_height_px - viewport_h;
  a->scroll_max = 0;
  if (max_scroll_px > 0 && a->n_geom > 1) {
    int found = -1;

    for (i = 1; i < a->n_geom; i++) {
      if (a->geom[i].band_y >= max_scroll_px) {
        found = i;
        break;
      }
    }
    if (found < 0)
      found = a->n_geom - 1;
    a->scroll_max = found;
  }
  if (a->scroll_top > a->scroll_max)
    a->scroll_top = a->scroll_max;
  if (a->scroll_top < 0)
    a->scroll_top = 0;
}

void host_assist_prepare(Host *h) {
  HostAssist *a;
  uint64_t sig;

  if (!h)
    return;
  a = &h->assist;
  assist_vc_maybe_request(h, "state");
  assist_update_metrics(h);
  sig = assist_content_signature(h);
  if (!a->built_valid || sig != a->built_sig) {
    a->built_sig = sig;
    a->built_valid = 1;
    host_assist_build_content(h);
  }
  assist_update_geometry(h);
  if (a->frame_cols > 0)
    host_assist_log(h, "state", "frame", 0);
}

static size_t assist_byte_at_col(const char *text, int target_col,
                                 int *got_col) {
  size_t len = text ? strlen(text) : 0;
  size_t i = 0;
  int col = 0;

  while (i < len && col < target_col) {
    size_t step = assist_utf8_step(text + i, len - i);
    int w;

    if (step < 1)
      step = 1;
    w = display_width_segment(text + i, step, NULL);
    if (col + w > target_col)
      break;
    col += w;
    i += step;
  }
  if (got_col)
    *got_col = col;
  return i;
}

static void assist_draw_branch_icon(Host *h, ShmBuffer *b,
                                    const HostPalette *pal, int x0, int x1,
                                    int row_y) {
  int s = h->scale > 0 ? h->scale : 1;
  int t = s > 0 ? s : 1;
  int w = x1 - x0;
  int left;
  int right;
  int top = row_y + (h->line_h > 0 ? h->line_h / 4 : 2);
  int bot = row_y + (h->line_h > 0 ? (3 * h->line_h) / 4 : 6);
  int mid = row_y + (h->line_h > 0 ? h->line_h / 2 : 4);

  if (w < 3 || bot <= top)
    return;
  left = x0 + w / 3;
  right = x0 + (2 * w) / 3;
  if (left + t > x1)
    left = x1 - t;
  if (right + t > x1)
    right = x1 - t;
  if (left < x0)
    left = x0;
  if (right < x0)
    right = x0;
  buf_fill_color(b, left, top, left + t, bot, pal->dir_link);
  buf_fill_color(b, left - w / 6, top, left + t, top + t, pal->dir_link);
  buf_fill_color(b, left - w / 6, bot - t, left + t, bot, pal->dir_link);
  buf_fill_color(b, left, mid - t / 2, right + t, mid + (t - t / 2),
                 pal->dir_link);
  buf_fill_color(b, right, top, right + t, mid + (t - t / 2),
                 pal->dir_link);
}

static void assist_draw_footer_line(Host *h, ShmBuffer *b, HostAssist *a,
                                    int idx, int row_y,
                                    const HostPalette *pal) {
  const HostAssistLine *ln = &a->lines[idx];
  int baseline = row_y + h->ascent_px;
  HostColor base = pal->text_primary;
  int bold = 0;
  size_t len = strlen(ln->text);
  size_t prev_byte = 0;
  int prev_col = 0;
  int i;

  if (ln->kind == HOST_ASSIST_LINE_HEADER ||
      ln->kind == HOST_ASSIST_LINE_SECTION) {
    base = pal->text_emph;
    bold = 1;
  }
  else if (ln->kind == HOST_ASSIST_LINE_DIM)
    base = pal->text_dim;
  else if (ln->current) {
    base = pal->pane_focus_border;
    bold = 1;
  }
  for (i = 0; i < a->n_cells; i++) {
    const HostAssistCell *c = &a->cells[i];
    size_t startb;
    size_t endb;
    int start_col = 0;
    int end_col = 0;

    if (c->line != idx || c->action_kind == HOST_ASSIST_ACTION_NONE)
      continue;
    if (c->col < prev_col)
      continue;
    startb = assist_byte_at_col(ln->text, c->col, &start_col);
    endb = assist_byte_at_col(ln->text, c->col + c->cols, &end_col);
    if (startb < prev_byte)
      startb = prev_byte;
    if (endb <= startb)
      continue;
    if (startb > prev_byte) {
      double pen_x = (double)a->text_x0 +
                     (double)prev_col * h->cell_w;

      draw_text_run(h, b, ln->text + prev_byte, startb - prev_byte, pen_x,
                    (double)baseline, a->text_x0, row_y, a->text_x1,
                    row_y + h->line_h, base, bold);
    }
    if (c->style == HOST_ASSIST_CELL_ICON_BRANCH) {
      int ix0 = a->text_x0 + (int)llround((double)start_col * h->cell_w);
      int ix1 = a->text_x0 + (int)llround((double)end_col * h->cell_w);

      assist_draw_branch_icon(h, b, pal, ix0, ix1, row_y);
    }
    else {
      double pen_x = (double)a->text_x0 +
                     (double)start_col * h->cell_w;

      draw_text_run(h, b, ln->text + startb, endb - startb, pen_x,
                    (double)baseline, a->text_x0, row_y, a->text_x1,
                    row_y + h->line_h, pal->dir_link, 1);
    }
    prev_byte = endb;
    prev_col = end_col;
  }
  if (prev_byte < len) {
    double pen_x = (double)a->text_x0 + (double)prev_col * h->cell_w;

    draw_text_run(h, b, ln->text + prev_byte, len - prev_byte, pen_x,
                  (double)baseline, a->text_x0, row_y, a->text_x1,
                  row_y + h->line_h, base, bold);
  }
}

static int assist_content_cell_drawn(const HostAssistCell *c) {
  return c && (c->action_kind != HOST_ASSIST_ACTION_NONE ||
               c->style == HOST_ASSIST_CELL_LANE_STATE);
}

static int assist_content_line_has_cell(const HostAssist *a, int line_idx) {
  int i;

  for (i = 0; i < a->n_cells; i++) {
    if (a->cells[i].line == line_idx &&
        assist_content_cell_drawn(&a->cells[i]))
      return 1;
  }
  return 0;
}

static void assist_draw_content_text_range(Host *h, ShmBuffer *b,
                                           const HostAssistLine *ln,
                                           const HostAssistRowGeom *g,
                                           int top, int bot, int baseline,
                                           const HostPalette *pal,
                                           size_t startb, size_t endb,
                                           int start_col, int clip_x1) {
  HostColor base = pal->text_primary;
  HostColor lead;
  int bold = 0;
  int lead_bold;

  if (endb <= startb)
    return;
  if (ln->kind == HOST_ASSIST_LINE_HEADER ||
      ln->kind == HOST_ASSIST_LINE_SECTION) {
    base = pal->text_emph;
    bold = 1;
  }
  else if (ln->kind == HOST_ASSIST_LINE_DIM)
    base = pal->text_dim;
  else if (ln->current) {
    base = pal->pane_focus_border;
    bold = 1;
  }
  if ((ln->kind == HOST_ASSIST_LINE_HEADER || ln->current) &&
      ln->name_len > 0 && (size_t)ln->name_len < strlen(ln->text)) {
    size_t name_end_b = (size_t)ln->name_len;

    lead = ln->kind == HOST_ASSIST_LINE_HEADER ? pal->syntax[SYN_STRING]
                                                : base;
    lead_bold = ln->kind == HOST_ASSIST_LINE_HEADER ? 0 : bold;
    if (startb < name_end_b) {
      size_t part_end = endb < name_end_b ? endb : name_end_b;
      double pen_x = (double)g->text_x + (double)start_col * h->cell_w;

      draw_text_run(h, b, ln->text + startb, part_end - startb, pen_x,
                    (double)baseline, pen_x, top, clip_x1, bot, lead,
                    lead_bold);
      if (part_end < endb) {
        int rest_col = start_col +
                       display_width_segment(ln->text + startb,
                                             part_end - startb, NULL);

        pen_x = (double)g->text_x + (double)rest_col * h->cell_w;
        draw_text_run(h, b, ln->text + part_end, endb - part_end, pen_x,
                      (double)baseline, pen_x, top, clip_x1, bot,
                      pal->text_primary, 0);
      }
      return;
    }
    {
      double pen_x = (double)g->text_x + (double)start_col * h->cell_w;

      draw_text_run(h, b, ln->text + startb, endb - startb, pen_x,
                    (double)baseline, pen_x, top, clip_x1, bot,
                    pal->text_primary, 0);
    }
    return;
  }
  {
    double pen_x = (double)g->text_x + (double)start_col * h->cell_w;

    draw_text_run(h, b, ln->text + startb, endb - startb, pen_x,
                  (double)baseline, pen_x, top, clip_x1, bot, base, bold);
  }
}

static void assist_draw_content_cell(Host *h, ShmBuffer *b,
                                     const HostAssistLine *ln,
                                     const HostAssistCell *c,
                                     const HostAssistRowGeom *g,
                                     int top, int bot, int baseline,
                                     const HostPalette *pal,
                                     size_t startb, size_t endb,
                                     int start_col, int clip_x1) {
  HostColor color = pal->text_primary;
  int bold = 0;

  if (endb <= startb)
    return;
  if (c->style == HOST_ASSIST_CELL_CODE_FILTER_ON)
    color = pal->text_emph;
  else if (c->style == HOST_ASSIST_CELL_CODE_FILTER_OFF)
    color = pal->text_dim;
  else if (c->style == HOST_ASSIST_CELL_LANE_STATE)
    color = ln && ln->current ? pal->pane_focus_border : pal->text_primary;
  else {
    color = pal->dir_link;
    bold = 1;
  }
  {
    double pen_x = (double)g->text_x + (double)start_col * h->cell_w;

    draw_text_run(h, b, ln->text + startb, endb - startb, pen_x,
                  (double)baseline, pen_x, top, clip_x1, bot, color, bold);
  }
}

typedef struct {
  int present;
  int x0, x1;         /* drawn slim bar */
  int hit_x0, hit_x1; /* wider pointer target in the text gutter */
  int y0, y1;
  int thumb_y;
  int thumb_len;
  int pos;
  int max_scroll;
  int visible;
  int total;
} AssistSlimScrollbar;

static int assist_section_sbar_layout(const Host *h, const HostAssist *a,
                                      const HostAssistSection *sec,
                                      AssistSlimScrollbar *out) {
  int sc;
  int origin;
  int top_line;
  int last_line;
  int top;
  int bot;
  int bottom;
  int track_len;
  int thumb_len;
  int min_thumb;

  memset(out, 0, sizeof(*out));
  if (!h || !a || !sec || !a->visible)
    return 0;
  if (sec->window_rows <= 0 || sec->n_rows <= sec->window_rows ||
      sec->shown <= 0 || sec->first_row_line < 0)
    return 0;
  last_line = sec->first_row_line + sec->shown - 1;
  if (sec->first_row_line >= a->n_geom)
    return 0;
  if (last_line >= a->n_lines)
    last_line = a->n_lines - 1;
  if (last_line >= a->n_geom)
    last_line = a->n_geom - 1;
  if (last_line < sec->first_row_line)
    return 0;
  top_line = sec->first_row_line;
  if (sec->heading_line >= 0 && sec->heading_line <= sec->first_row_line &&
      sec->heading_line < a->n_geom)
    top_line = sec->heading_line;
  origin = assist_scroll_origin_y(h, a);
  top = origin + a->geom[top_line].band_y;
  bot = origin + a->geom[last_line].band_y + a->geom[last_line].band_h;
  if (top < a->y0)
    top = a->y0;
  bottom = assist_content_bottom(a);
  if (bot > bottom)
    bot = bottom;
  if (bot <= top)
    return 0;
  track_len = bot - top;
  if (track_len < 2 * (h->scale > 0 ? h->scale : 1))
    return 0;
  sc = h->scale > 0 ? h->scale : 1;
  out->x1 = a->inner_x1 - sc;
  out->x0 = out->x1 - 2 * sc;
  if (out->x0 < a->text_x1 + sc) {
    out->x1 = a->inner_x1;
    out->x0 = out->x1 - 2 * sc;
    if (out->x0 < a->sep_x1)
      out->x0 = a->sep_x1;
    if (out->x1 <= out->x0)
      return 0;
  }
  out->hit_x0 = a->text_x1 > a->sep_x1 ? a->text_x1 : a->sep_x1;
  out->hit_x1 = a->body_x1;
  if (out->hit_x1 < out->x1)
    out->hit_x1 = out->x1;
  if (out->hit_x0 >= out->hit_x1) {
    out->hit_x0 = out->x0;
    out->hit_x1 = out->x1;
  }
  out->y0 = top;
  out->y1 = bot;
  out->total = sec->n_rows;
  out->visible = sec->window_rows;
  out->max_scroll = sec->n_rows - sec->window_rows;
  out->pos = sec->scroll;
  if (out->max_scroll < 0)
    out->max_scroll = 0;
  thumb_len = (int)((long long)track_len * out->visible / out->total);
  min_thumb = h->line_h > 0 ? h->line_h : 3 * sc;
  if (min_thumb > track_len)
    min_thumb = track_len;
  if (thumb_len < min_thumb)
    thumb_len = min_thumb;
  if (thumb_len > track_len)
    thumb_len = track_len;
  out->thumb_len = thumb_len;
  if (out->max_scroll > 0 && track_len > thumb_len)
    out->thumb_y = top +
                   (int)(((long long)(track_len - thumb_len) * out->pos) /
                         out->max_scroll);
  else
    out->thumb_y = top;
  out->present = 1;
  return 1;
}

static int assist_whole_sbar_layout(const Host *h, const HostAssist *a,
                                    AssistSlimScrollbar *out) {
  int sc;
  int W;
  int track_y1;
  int track_len;
  int thumb_len;
  int min_thumb;

  memset(out, 0, sizeof(*out));
  if (!h || !a || !a->visible)
    return 0;
  if (!(a->content_lines > a->content_view_rows &&
        a->content_view_rows > 0 && a->scroll_max > 0))
    return 0;
  sc = h->scale > 0 ? h->scale : 1;
  W = h->width * sc;
  out->x0 = W - 4 * sc;
  out->x1 = W - 2 * sc;
  if (out->x0 < a->sep_x1)
    out->x0 = a->sep_x1;
  if (out->x1 <= out->x0)
    return 0;
  out->hit_x0 = out->x0 - 4 * sc;
  if (out->hit_x0 < a->text_x1)
    out->hit_x0 = a->text_x1;
  out->hit_x1 = out->x1;
  if (out->hit_x0 >= out->hit_x1) {
    out->hit_x0 = out->x0;
    out->hit_x1 = out->x1;
  }
  out->y0 = a->y0;
  track_y1 = a->footer_rows > 0 ? a->footer_y : a->y1;
  if (track_y1 > a->y1)
    track_y1 = a->y1;
  track_len = track_y1 - out->y0;
  if (track_len <= 2 * sc)
    return 0;
  out->y1 = track_y1;
  out->total = a->content_lines;
  out->visible = a->content_view_rows;
  out->max_scroll = a->scroll_max;
  out->pos = a->scroll_top;
  thumb_len = (int)((long long)track_len * out->visible / out->total);
  min_thumb = 3 * sc;
  if (thumb_len < min_thumb)
    thumb_len = min_thumb;
  if (thumb_len > track_len)
    thumb_len = track_len;
  out->thumb_len = thumb_len;
  if (out->max_scroll > 0 && track_len > thumb_len)
    out->thumb_y = out->y0 +
                   (int)(((long long)(track_len - thumb_len) * out->pos) /
                         out->max_scroll);
  else
    out->thumb_y = out->y0;
  out->present = 1;
  return 1;
}

static void assist_sbar_fill_geom(const AssistSlimScrollbar *sb,
                                  HostScrollbarGeom *g) {
  memset(g, 0, sizeof(*g));
  g->present = 1;
  g->is_h = 0;
  g->x0 = sb->hit_x0;
  g->x1 = sb->hit_x1;
  g->y0 = sb->y0;
  g->y1 = sb->y1;
  g->btn = 0;
  g->track_x0 = sb->x0;
  g->track_x1 = sb->x1;
  g->track_y0 = sb->y0;
  g->track_y1 = sb->y1;
  g->track_len = sb->y1 - sb->y0;
  g->thumb_pos = sb->thumb_y;
  g->thumb_len = sb->thumb_len;
  g->pos = sb->pos;
  g->max_scroll = sb->max_scroll;
  g->visible = sb->visible;
  g->total = sb->total;
}

int host_assist_scrollbar_hit(const Host *h, int bx, int by,
                              HostScrollbarGeom *g, int *target,
                              char *pane, size_t cap) {
  const HostAssist *a;
  AssistSlimScrollbar sb;
  int i;

  if (!h || !g || !target)
    return 0;
  a = &h->assist;
  if (!a->visible)
    return 0;
  if (assist_whole_sbar_layout(h, a, &sb) &&
      bx >= sb.hit_x0 && bx < sb.hit_x1 &&
      by >= sb.y0 && by < sb.y1) {
    assist_sbar_fill_geom(&sb, g);
    *target = HOST_SB_TARGET_ASSIST;
    if (pane && cap > 0)
      pane[0] = '\0';
    return 1;
  }
  for (i = 0; i < a->n_key_sections; i++) {
    const HostAssistSection *sec = &a->sections[i];

    if (!assist_section_sbar_layout(h, a, sec, &sb))
      continue;
    if (bx >= sb.hit_x0 && bx < sb.hit_x1 &&
        by >= sb.y0 && by < sb.y1) {
      assist_sbar_fill_geom(&sb, g);
      *target = HOST_SB_TARGET_ASSIST_SECTION;
      if (pane && cap > 0)
        snprintf(pane, cap, "%s", sec->key);
      return 1;
    }
  }
  return 0;
}

static int assist_sbar_active(const Host *h, const AssistSlimScrollbar *sb,
                              int target, const char *key) {
  int sc;
  int bx;
  int by;

  if (!h || !sb || !sb->present)
    return 0;
  if (h->sb_drag_axis && h->sb_drag_target == target &&
      (target != HOST_SB_TARGET_ASSIST_SECTION ||
       strcmp(h->sb_drag_pane, key ? key : "") == 0))
    return 1;
  if (!h->pointer_in)
    return 0;
  sc = h->scale > 0 ? h->scale : 1;
  bx = (int)(h->pointer_x * (double)sc);
  by = (int)(h->pointer_y * (double)sc);
  return bx >= sb->hit_x0 && bx < sb->hit_x1 &&
         by >= sb->y0 && by < sb->y1;
}

static void assist_draw_slim_sbar(ShmBuffer *b, const HostPalette *pal,
                                  const AssistSlimScrollbar *sb, int active) {
  if (!b || !pal || !sb || !sb->present)
    return;
  buf_fill_color(b, sb->x0, sb->y0, sb->x1, sb->y1, pal->status_bg);
  buf_fill_color(b, sb->x0, sb->thumb_y, sb->x1,
                 sb->thumb_y + sb->thumb_len,
                 active ? pal->text_primary : pal->text_dim);
}

void host_assist_draw(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  HostAssist *a;
  int y0, y1, r;

  if (!h || !b)
    return;
  a = &h->assist;
  if (!a->visible)
    return;
  pal = host_palette(h);
  y0 = a->y0 < 0 ? 0 : a->y0;
  y1 = a->y1 > b->h ? b->h : a->y1;
  if (y1 <= y0 || a->body_x1 <= a->body_x0)
    return;
  buf_fill_color(b, a->sep_x0, y0, b->w, y1, pal->background);
  if (a->sep_x1 > a->sep_x0)
    buf_fill_color(b, a->sep_x0, y0, a->sep_x1, y1, pal->pane_divider);
  {
    HostColor fill_color = assist_fill_color(pal);
    int bottom = assist_content_bottom(a);
    int origin = assist_scroll_origin_y(h, a);
    int i;

    if (bottom > y1)
      bottom = y1;
    if (bottom < y0)
      bottom = y0;
    for (i = 0; i < a->n_geom && i < a->n_lines; i++) {
      const HostAssistRowGeom *g = &a->geom[i];
      const HostAssistLine *ln = &a->lines[i];
      int top;
      int bot;
      int baseline;

      if (g->top_border_y >= 0) {
        int ty = origin + g->top_border_y;

        top = ty;
        bot = ty + g->top_border_h;
        if (top < y0)
          top = y0;
        if (bot > bottom)
          bot = bottom;
        if (bot > top)
          buf_fill_color(b, a->inner_x0, top, a->inner_x1, bot,
                         fill_color);
      }
      if (g->fill) {
        top = origin + g->band_y;
        bot = top + g->band_h;
        if (top < y0)
          top = y0;
        if (bot > bottom)
          bot = bottom;
        if (bot > top)
          buf_fill_color(b, a->inner_x0, top, a->inner_x1, bot,
                         fill_color);
      }
      top = origin + g->band_y;
      bot = top + g->band_h;
      if (top < y0)
        top = y0;
      if (bot > bottom)
        bot = bottom;
      if (bot > top && ln->text[0]) {
        baseline = origin + g->band_y + g->text_dy + h->ascent_px;
        {
          int clip_x1 = a->text_x1 > g->text_x ? a->text_x1 : a->inner_x1;

          if (assist_content_line_has_cell(a, i)) {
            size_t len = strlen(ln->text);
            size_t prev_byte = 0;
            int prev_col = 0;
            int j;

            for (j = 0; j < a->n_cells; j++) {
              const HostAssistCell *c = &a->cells[j];
              size_t startb;
              size_t endb;
              int start_col = 0;
              int end_col = 0;

              if (c->line != i || !assist_content_cell_drawn(c))
                continue;
              if (c->col < prev_col)
                continue;
              startb = assist_byte_at_col(ln->text, c->col, &start_col);
              endb = assist_byte_at_col(ln->text, c->col + c->cols,
                                        &end_col);
              if (startb < prev_byte) {
                startb = prev_byte;
                start_col = prev_col;
              }
              if (endb <= startb)
                continue;
              if (startb > prev_byte)
                assist_draw_content_text_range(h, b, ln, g, top, bot,
                                               baseline, pal, prev_byte,
                                               startb, prev_col, clip_x1);
              assist_draw_content_cell(h, b, ln, c, g, top, bot, baseline,
                                       pal, startb, endb, start_col,
                                       clip_x1);
              prev_byte = endb;
              prev_col = end_col;
            }
            if (prev_byte < len)
              assist_draw_content_text_range(h, b, ln, g, top, bot,
                                             baseline, pal, prev_byte, len,
                                             prev_col, clip_x1);
          }
          else {
            assist_draw_content_text_range(h, b, ln, g, top, bot, baseline,
                                           pal, 0, strlen(ln->text), 0,
                                           clip_x1);
          }
        }
      }
      if (g->border_y >= 0) {
        int by = origin + g->border_y;

        top = by;
        bot = by + g->border_h;
        if (top < y0)
          top = y0;
        if (bot > bottom)
          bot = bottom;
        if (bot > top)
          buf_fill_color(b, a->inner_x0, top, a->inner_x1, bot,
                         fill_color);
      }
    }
  }
  if (a->footer_rows > 0) {
    /* Bred Assist keeps the pinned VC/Dir footer rows flush with no extra
     * horizontal rule above them; the first logical pixel stays the
     * non-actionable top border hit strip in host_assist_pointer_click. */
    for (r = 0; r < a->footer_rows && r < a->footer_display_n; r++) {
      int idx = a->footer_display[r];
      int row_y = a->footer_y + r * h->line_h;

      if (idx < 0 || idx >= a->n_lines)
        continue;
      if (row_y + h->line_h > y1)
        break;
      assist_draw_footer_line(h, b, a, idx, row_y, pal);
    }
  }
  {
    AssistSlimScrollbar sb;
    int i;

    for (i = 0; i < a->n_key_sections; i++) {
      const HostAssistSection *sec = &a->sections[i];

      if (!assist_section_sbar_layout(h, a, sec, &sb))
        continue;
      assist_draw_slim_sbar(b, pal, &sb,
                            assist_sbar_active(h, &sb,
                                               HOST_SB_TARGET_ASSIST_SECTION,
                                               sec->key));
    }
    if (assist_whole_sbar_layout(h, a, &sb))
      assist_draw_slim_sbar(b, pal, &sb,
                            assist_sbar_active(h, &sb,
                                               HOST_SB_TARGET_ASSIST, ""));
  }
}

/* ---------- row actions ---------- */

static const char *assist_action_kind_name(int kind) {
  switch (kind) {
  case HOST_ASSIST_ACTION_SESSION:
    return "session";
  case HOST_ASSIST_ACTION_MAN_SECTION:
    return "man-section";
  case HOST_ASSIST_ACTION_PAGE:
    return "page";
  case HOST_ASSIST_ACTION_VC_STATUS:
    return "vc-status";
  case HOST_ASSIST_ACTION_VC_LOG:
    return "vc-log";
  case HOST_ASSIST_ACTION_VC_BRANCH:
    return "vc-branch";
  case HOST_ASSIST_ACTION_OPEN_DIR:
    return "open-dir";
  case HOST_ASSIST_ACTION_CODE_SUBAGENTS_FILTER:
    return "code-subagents-filter";
  default:
    return "none";
  }
}

static const char *assist_cell_style_name(int style) {
  switch (style) {
  case HOST_ASSIST_CELL_LINK:
    return "link";
  case HOST_ASSIST_CELL_ICON_BRANCH:
    return "branch-icon";
  case HOST_ASSIST_CELL_CODE_FILTER_OFF:
    return "filter-off";
  case HOST_ASSIST_CELL_CODE_FILTER_ON:
    return "filter-on";
  case HOST_ASSIST_CELL_LANE_STATE:
    return "lane-state";
  default:
    return "plain";
  }
}

static void assist_log_action(Host *h, const char *source, int kind,
                              const char *section, int row, int index,
                              const char *target, const char *result, int ok,
                              int no_mutation, int line1) {
  char tbuf[128];
  char sbuf[48];

  (void)h;
  log_escape_text(target ? target : "-", tbuf, sizeof(tbuf));
  log_escape_text(section && section[0] ? section : "-", sbuf,
                  sizeof(sbuf));
  printf("info host_assist_action action=activate source=%s kind=%s "
         "section=%s row=%d index=%d line=%d target=\"%s\" result=%s ok=%d "
         "no_mutation=%d\n",
         source ? source : "pointer", assist_action_kind_name(kind), sbuf,
         row, index, line1, tbuf, result ? result : "", ok,
         no_mutation ? 1 : 0);
  fflush(stdout);
}

static void assist_reveal_line(Host *h, int line) {
  if (!h || line < 0)
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    const ServicePane *p = v ? service_active_pane(v) : NULL;
    int rows;
    int first;
    int y;

    if (!p || !p->id || !p->id[0])
      return;
    rows = host_pane_content_rows(h, p);
    first = p->first_line;
    if (line >= first && line < first + rows)
      return;
    y = line < first ? line : line - rows + 1;
    if (y < 0)
      y = 0;
    {
      char fields[64];

      snprintf(fields, sizeof(fields), "\"y\":%d", y);
      (void)host_send_window_request(h, "view-scroll", fields);
    }
    return;
  }
  update_scroll(h);
}

static void assist_log_footer_action(Host *h, const char *source,
                                     const char *event, int kind,
                                     const char *section, int row, int cell,
                                     int col, int target_len,
                                     unsigned long long target_fp,
                                     const char *scope, const char *result,
                                     int ok, int no_mutation,
                                     const char *code) {
  char sbuf[48], scbuf[24], rbuf[48], cbuf[64];

  (void)h;
  log_escape_text(section && section[0] ? section : "-", sbuf, sizeof(sbuf));
  log_escape_text(scope && scope[0] ? scope : "-", scbuf, sizeof(scbuf));
  log_escape_text(result ? result : "", rbuf, sizeof(rbuf));
  log_escape_text_limit(code ? code : "", cbuf, sizeof(cbuf), 48);
  printf("info host_assist_footer event=%s source=%s kind=%s section=%s "
         "row=%d cell=%d col=%d target_len=%d target_fp=%llx scope=%s "
         "result=%s ok=%d no_mutation=%d code=%s\n",
         event ? event : "click", source ? source : "pointer",
         assist_action_kind_name(kind), sbuf, row, cell, col, target_len,
         target_fp, scbuf, rbuf, ok ? 1 : 0, no_mutation ? 1 : 0, cbuf);
  fflush(stdout);
}

static int assist_line_cell_ordinal(const HostAssist *a, int line_idx,
                                    int ordinal) {
  int i;
  int n = 0;

  if (!a || line_idx < 0 || ordinal < 0)
    return -1;
  for (i = 0; i < a->n_cells; i++) {
    if (a->cells[i].line != line_idx ||
        a->cells[i].action_kind == HOST_ASSIST_ACTION_NONE)
      continue;
    if (n == ordinal)
      return i;
    n++;
  }
  return -1;
}

static int assist_footer_cell_at(const Host *h, const HostAssist *a,
                                 int line_idx, int bx) {
  int i;

  if (!h || !a || line_idx < 0 || h->cell_w <= 0.0)
    return -1;
  for (i = 0; i < a->n_cells; i++) {
    const HostAssistCell *c = &a->cells[i];
    int x0;
    int x1;

    if (c->line != line_idx || c->action_kind == HOST_ASSIST_ACTION_NONE)
      continue;
    x0 = a->text_x0 + (int)llround((double)c->col * h->cell_w);
    x1 = a->text_x0 +
         (int)llround((double)(c->col + c->cols) * h->cell_w);
    if (bx >= x0 && bx < x1)
      return i;
  }
  return -1;
}

static void host_assist_activate_cell(Host *h, int cell_idx,
                                      const char *source) {
  HostAssist *a;
  HostAssistCell cell_copy;
  const HostAssistCell *c = &cell_copy;
  const HostAssistLine *ln;
  char seckey[HOST_ASSIST_SECTION_KEY_CAP];
  int row;
  int kind;
  const char *result = "stale";

  if (!h)
    return;
  a = &h->assist;
  if (!a->built_valid)
    host_assist_prepare(h);
  if (cell_idx < 0 || cell_idx >= a->n_cells) {
    assist_log_footer_action(h, source, "activate", HOST_ASSIST_ACTION_NONE,
                             "", -1, -1, -1, 0, 0, "-", "no_action", 0, 1,
                             "invalid_cell");
    return;
  }
  cell_copy = a->cells[cell_idx];
  if (c->line < 0 || c->line >= a->n_lines) {
    assist_log_footer_action(h, source, "activate", c->action_kind, "", -1,
                             cell_idx, c->col, c->target_len, c->target_fp,
                             c->scope, "stale", 0, 1, "stale_line");
    return;
  }
  ln = &a->lines[c->line];
  row = ln->row;
  seckey[0] = '\0';
  if (ln->section >= 0 && ln->section < a->n_key_sections)
    snprintf(seckey, sizeof(seckey), "%s", a->sections[ln->section].key);
  kind = c->action_kind;
  if (kind == HOST_ASSIST_ACTION_VC_STATUS ||
      kind == HOST_ASSIST_ACTION_VC_LOG ||
      kind == HOST_ASSIST_ACTION_VC_BRANCH) {
    const char *vact = kind == HOST_ASSIST_ACTION_VC_STATUS ? "status"
                       : kind == HOST_ASSIST_ACTION_VC_LOG ? "log"
                                                           : "info";
    int ok;

    if (!h->svc || !a->vc_loaded || !a->vc_ok) {
      assist_log_action(h, source, kind, seckey, row, cell_idx, "",
                        "stale", 0, 1, 0);
      assist_log_footer_action(h, source, "activate", kind, seckey, row,
                               cell_idx, c->col, c->target_len, c->target_fp,
                               c->scope, "stale", 0, 1, "vc_unavailable");
      return;
    }
    ok = host_vc_request_action(h, vact, "assist");
    result = ok ? "opened" : "failed";
    assist_log_action(h, source, kind, seckey, row, cell_idx, "", result,
                      ok, 1, 0);
    assist_log_footer_action(h, source, "activate", kind, seckey, row,
                             cell_idx, c->col, c->target_len, c->target_fp,
                             c->scope, result, ok, 1, ok ? "ok" : "failed");
    if (ok) {
      h->redraw_needed = 1;
      host_assist_prepare(h);
    }
    return;
  }
  if (kind == HOST_ASSIST_ACTION_OPEN_DIR) {
    char esc[HOST_ASSIST_CELL_TARGET_CAP * 2];
    char fields[HOST_ASSIST_CELL_TARGET_CAP * 2 + 64];
    int ok = 0;
    int response_ok = 0;
    const char *code = "not_sent";

    if (!h->svc) {
      result = "no_service";
      code = "no_service";
    }
    else if (!c->target[0]) {
      result = "invalid_path";
      code = "invalid_path";
    }
    else if (strchr(c->target, '\n') || strchr(c->target, '\r') ||
             json_escape_string(c->target, esc, sizeof(esc)) != 0) {
      result = "invalid_path";
      code = "invalid_path";
    }
    else {
      snprintf(fields, sizeof(fields),
               "\"path\":\"%s\",\"replace\":true",
               esc);
      ok = host_send_window_request(h, "open-dir", fields);
      response_ok = ok && service_client_last_ok(h->svc) ? 1 : 0;
      code = ok ? service_client_last_code(h->svc) : "send_failed";
      if (ok && response_ok) {
        result = "opened";
        (void)host_recent_add_path(h, 1, c->target, "assist");
      }
      else
        result = "failed";
    }
    assist_log_action(h, source, kind, seckey, row, cell_idx, "", result,
                      response_ok, 1, 0);
    assist_log_footer_action(h, source, "activate", kind, seckey, row,
                             cell_idx, c->col, c->target_len, c->target_fp,
                             c->scope, result, response_ok, 1,
                             code ? code : "");
    if (response_ok) {
      h->redraw_needed = 1;
      host_assist_prepare(h);
    }
    return;
  }
  if (kind == HOST_ASSIST_ACTION_CODE_SUBAGENTS_FILTER) {
    const char *code = "stale";
    int active = 0;
    int ok = 0;

    result = "stale";
    if (!h->svc)
      code = "no_service";
    else if (!c->target[0] || !a->code_filter_key[0] ||
             strcmp(c->target, a->code_filter_key) != 0)
      code = "stale";
    else {
      active = !a->code_filter_active;
      result = active ? "on" : "off";
      ok = assist_code_filter_set(h, c->target, active, &code);
    }
    assist_log_action(h, source, kind, seckey, row, cell_idx, c->target,
                      result, ok, ok ? 0 : 1, 0);
    assist_log_footer_action(h, source, "activate", kind, seckey, row,
                             cell_idx, c->col, c->target_len, c->target_fp,
                             c->scope, result, ok, ok ? 0 : 1,
                             code ? code : "");
    if (ok) {
      host_assist_prepare(h);
      h->redraw_needed = 1;
    }
    return;
  }
  assist_log_footer_action(h, source, "activate", kind, seckey, row,
                           cell_idx, c->col, c->target_len, c->target_fp,
                           c->scope, "no_action", 0, 1, "unsupported");
}

int host_assist_code_subagents_filter_toggle(Host *h, const char *source) {
  char key[HOST_ASSIST_VIEW_CAP];
  const ServiceView *v;
  const char *code = "";
  int active;
  int ok;

  if (!h || !h->svc)
    return 0;
  if (!assist_active_code_filter_key(h, key, sizeof(key)))
    return 0;
  v = service_client_view(h->svc);
  active = !assist_code_filter_active_for_key(v, key);
  ok = assist_code_filter_set(h, key, active, &code);
  assist_log_action(h, source ? source : "command",
                    HOST_ASSIST_ACTION_CODE_SUBAGENTS_FILTER, "main", 0, -1,
                    key, active ? "on" : "off", ok, ok ? 0 : 1, 0);
  if (ok) {
    host_assist_prepare(h);
    h->redraw_needed = 1;
  }
  return ok;
}

static void host_assist_activate_line(Host *h, int idx, const char *source) {
  HostAssist *a;
  HostAssistLine *ln;
  int kind;
  int action_index;
  int row;
  char target[HOST_ASSIST_ACTION_TARGET_CAP];
  char ref[HOST_ASSIST_ACTION_REF_CAP];
  char seckey[HOST_ASSIST_SECTION_KEY_CAP];

  if (!h)
    return;
  a = &h->assist;
  if (!a->built_valid)
    host_assist_prepare(h);
  if (idx < 0 || idx >= a->n_lines) {
    assist_log_action(h, source, HOST_ASSIST_ACTION_NONE, "", -1, -1, "",
                      "no_action", 0, 1, 0);
    return;
  }
  ln = &a->lines[idx];
  kind = ln->action_kind;
  action_index = ln->action_index;
  row = ln->row;
  seckey[0] = '\0';
  if (ln->section >= 0 && ln->section < a->n_key_sections)
    snprintf(seckey, sizeof(seckey), "%s", a->sections[ln->section].key);
  snprintf(target, sizeof(target), "%s", ln->action_target);
  snprintf(ref, sizeof(ref), "%s", ln->action_ref);
  if (idx >= a->content_lines && ln->primary_cell >= 0) {
    host_assist_activate_cell(h, ln->primary_cell, source);
    return;
  }
  if (kind == HOST_ASSIST_ACTION_NONE) {
    assist_log_action(h, source, kind, seckey, row, action_index, target,
                      "no_action", 0, 1, 0);
    return;
  }
  if (kind == HOST_ASSIST_ACTION_SESSION) {
    const ServiceView *v;
    int sin = -1;
    int active;
    int i;
    int ok;
    char call_target[256];

    if (!h->svc) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    v = service_client_view(h->svc);
    for (i = 0; v && i < v->n_sessions; i++) {
      const ServiceSession *ss = &v->sessions[i];

      if ((ss->id && strcmp(ss->id, target) == 0) ||
          (ss->view && strcmp(ss->view, target) == 0)) {
        sin = i;
        break;
      }
    }
    if (sin < 0) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    active = host_active_session_index(v);
    if (active == sin) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "current", 1, 1, 0);
      return;
    }
    snprintf(call_target, sizeof(call_target), "%s",
             v->sessions[sin].id && v->sessions[sin].id[0]
                 ? v->sessions[sin].id : target);
    ok = host_session_select(h, call_target, "assist");
    if (ok) {
      assist_log_action(h, source, kind, seckey, row, action_index,
                        call_target, "switched", 1, 0, 0);
      h->redraw_needed = 1;
      host_assist_prepare(h);
    }
    else
      assist_log_action(h, source, kind, seckey, row, action_index,
                        call_target, "failed", 0, 1, 0);
    return;
  }
  if (kind == HOST_ASSIST_ACTION_MAN_SECTION) {
    const ServiceManResult *r;
    int match = 1;

    if (!host_man_active(h) || !h->man.have_result || !h->man.result.ok) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    r = &h->man.result;
    if (action_index < 0 || action_index >= r->n_sections) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    if (target[0]) {
      if (!((r->man_id && strcmp(target, r->man_id) == 0) ||
            (r->request_id && strcmp(target, r->request_id) == 0)))
        match = 0;
    }
    else if (ref[0]) {
      char curref[HOST_ASSIST_ACTION_REF_CAP];

      snprintf(curref, sizeof(curref), "%s/%s",
               r->page ? r->page : "", r->section ? r->section : "");
      if (strcmp(ref, curref) != 0)
        match = 0;
    }
    if (!match) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    host_man_section_select(h, action_index, "assist");
    assist_log_action(h, source, kind, seckey, row, action_index, target,
                      "selected", 1, 0, 0);
    h->redraw_needed = 1;
    host_assist_prepare(h);
    return;
  }
  if (kind == HOST_ASSIST_ACTION_PAGE) {
    const char *body = NULL;
    const char *curtarget = "";
    int total_lines;
    size_t len;
    size_t pstart;
    size_t pend;
    size_t cstart;
    size_t cend;
    char offbuf[32];
    int ok;

    if (h->svc) {
      const ServiceView *v = service_client_view(h->svc);
      const ServiceViewEntry *ae = NULL;
      int pl = 0;
      int pc = 0;

      if (!v || !host_service_edit_point_state(h, v, &ae, &pl, &pc, NULL,
                                               NULL, NULL, NULL, &body)) {
        assist_log_action(h, source, kind, seckey, row, action_index, target,
                          "stale", 0, 1, 0);
        return;
      }
      if (!ae || !host_entry_is_editable(ae)) {
        assist_log_action(h, source, kind, seckey, row, action_index, target,
                          "stale", 0, 1, 0);
        return;
      }
      curtarget = assist_editable_target(ae, "");
      if (strcmp(target, curtarget) != 0 &&
          !(ae->buffer_name && strcmp(target, ae->buffer_name) == 0)) {
        assist_log_action(h, source, kind, seckey, row, action_index, target,
                          "stale", 0, 1, 0);
        return;
      }
    }
    else if (h->core && slice_current_index(h->core) >= 0) {
      const char *name = slice_current_name(h->core);

      curtarget = name ? name : "";
      if (strcmp(target, curtarget) != 0) {
        assist_log_action(h, source, kind, seckey, row, action_index, target,
                          "stale", 0, 1, 0);
        return;
      }
      body = slice_current_text(h->core);
    }
    else {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    if (!body) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    len = strlen(body);
    total_lines = count_lines(body, len);
    if (action_index < 1 || action_index >= total_lines) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    line_bounds(body, len, action_index - 1, &pstart, &pend);
    if (pend > pstart && body[pend - 1] == '\r')
      pend--;
    if (pend <= pstart || body[pstart] != '\f') {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    line_bounds(body, len, action_index, &cstart, &cend);
    if (cstart > 0x7fffffffULL) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    snprintf(offbuf, sizeof(offbuf), "%d", (int)cstart);
    ok = host_apply_command(h, "set-point", offbuf);
    if (!ok) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "failed", 0, 1, action_index + 1);
      return;
    }
    assist_reveal_line(h, action_index);
    assist_log_action(h, source, kind, seckey, row, action_index, target,
                      "jumped", 1, 0, action_index + 1);
    h->redraw_needed = 1;
    host_assist_prepare(h);
    return;
  }
  if (kind == HOST_ASSIST_ACTION_VC_STATUS ||
      kind == HOST_ASSIST_ACTION_VC_LOG ||
      kind == HOST_ASSIST_ACTION_VC_BRANCH ||
      kind == HOST_ASSIST_ACTION_OPEN_DIR) {
    const char *vact = kind == HOST_ASSIST_ACTION_VC_STATUS ? "status"
                       : kind == HOST_ASSIST_ACTION_VC_LOG ? "log"
                       : kind == HOST_ASSIST_ACTION_VC_BRANCH ? "info"
                                                              : NULL;
    int ok;

    if (!vact || !h->svc || !a->vc_loaded || !a->vc_ok) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "stale", 0, 1, 0);
      return;
    }
    ok = host_vc_request_action(h, vact, "assist");
    if (ok) {
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "opened", 1, 1, 0);
      h->redraw_needed = 1;
      host_assist_prepare(h);
    }
    else
      assist_log_action(h, source, kind, seckey, row, action_index, target,
                        "failed", 0, 1, 0);
    return;
  }
  assist_log_action(h, source, kind, seckey, row, action_index, target,
                    "stale", 0, 1, 0);
}

/* ---------- commands / script / state ---------- */

int host_assist_set_enabled(Host *h, int enabled, const char *source,
                            const char *event) {
  HostAssist *a;
  int before;

  if (!h)
    return 0;
  a = &h->assist;
  before = a->enabled;
  a->enabled = enabled ? 1 : 0;
  if (a->enabled && !before)
    a->scroll_top = 0;
  layout_sync(h);
  host_assist_prepare(h);
  a->log_valid = 0;
  host_assist_log(h, source, event, 1);
  h->redraw_partial_ok = 0;
  h->redraw_needed = 1;
  if (h->mapped && h->opt.window_state_file)
    host_write_window_state(h);
  return a->enabled != before;
}

/* Pane max on a single-pane layout means "fill the window": close an open
 * Assist sidebar alongside the no-op service max request. Multi-pane max
 * keeps the existing sidebar behaviour. */
int host_assist_close_for_pane_max(Host *h, const char *source) {
  const ServiceView *v;

  if (!h || !h->svc || !h->assist.enabled)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes > 1)
    return 0;
  return host_assist_set_enabled(h, 0,
                                 source && source[0] ? source : "pane-max",
                                 "off");
}

int host_assist_scroll_by(Host *h, int delta, const char *source) {
  HostAssist *a;
  int max_scroll;
  int before;
  int rows;

  if (!h || delta == 0)
    return 0;
  a = &h->assist;
  if (!a->visible)
    return 0;
  host_assist_prepare(h);
  rows = a->content_view_rows > 0 ? a->content_view_rows : 1;
  max_scroll = a->scroll_max;
  before = a->scroll_top;
  a->scroll_top += delta;
  if (a->scroll_top < 0)
    a->scroll_top = 0;
  if (a->scroll_top > max_scroll)
    a->scroll_top = max_scroll;
  printf("info host_assist_scroll action=%s delta=%d total=%d rows=%d "
         "scroll=%d old_scroll=%d moved=%d footer_lines=%d footer_rows=%d "
         "scroll_max=%d source=%s\n",
         delta >= 0 ? "down" : "up", delta, a->content_lines, rows,
         a->scroll_top, before, a->scroll_top != before ? 1 : 0,
         a->footer_lines, a->footer_rows, max_scroll,
         source ? source : "");
  fflush(stdout);
  if (a->scroll_top != before) {
    a->log_valid = 0;
    host_assist_log(h, source ? source : "scroll", "scroll", 1);
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

int host_assist_scroll_to(Host *h, int pos, const char *source) {
  HostAssist *a;
  int before;

  if (!h)
    return 0;
  a = &h->assist;
  if (!a->visible)
    return 0;
  host_assist_prepare(h);
  before = a->scroll_top;
  return host_assist_scroll_by(h, pos - before, source);
}

static int assist_section_scroll_by(Host *h, const char *key, int delta,
                                    const char *source) {
  HostAssist *a;
  HostAssistSection *sec = NULL;
  int i;
  int before;
  int max_scroll;
  int after;

  if (!h || !key || !key[0] || delta == 0)
    return 0;
  a = &h->assist;
  if (!a->built_valid)
    host_assist_prepare(h);
  for (i = 0; i < a->n_key_sections; i++) {
    if (strcmp(a->sections[i].key, key) == 0) {
      sec = &a->sections[i];
      break;
    }
  }
  if (!sec) {
    printf("info host_assist_section_scroll key=%s found=0 moved=0 source=%s\n",
           key, source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (sec->window_rows <= 0 || sec->n_rows <= sec->window_rows) {
    printf("info host_assist_section_scroll key=%s rows=%d window=%d "
           "scroll=%d old_scroll=%d moved=0 source=%s\n",
           key, sec->n_rows, sec->window_rows, sec->scroll, sec->scroll,
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  max_scroll = sec->n_rows - sec->window_rows;
  before = sec->scroll;
  after = before + delta;
  if (after < 0)
    after = 0;
  if (after > max_scroll)
    after = max_scroll;
  printf("info host_assist_section_scroll key=%s rows=%d window=%d "
         "scroll=%d old_scroll=%d moved=%d source=%s\n",
         key, sec->n_rows, sec->window_rows, after, before,
         after != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (after == before)
    return 0;
  sec->scroll = after;
  assist_scroll_store(a, sec->key, after);
  a->built_valid = 0;
  a->log_valid = 0;
  host_assist_prepare(h);
  h->redraw_needed = 1;
  return 1;
}

int host_assist_scroll_section_to(Host *h, const char *key, int pos,
                                  const char *source) {
  HostAssist *a;
  HostAssistSection *sec = NULL;
  int i;
  int max_scroll;
  int before;
  int after;

  if (!h || !key || !key[0])
    return 0;
  a = &h->assist;
  if (!a->built_valid)
    host_assist_prepare(h);
  for (i = 0; i < a->n_key_sections; i++) {
    if (strcmp(a->sections[i].key, key) == 0) {
      sec = &a->sections[i];
      break;
    }
  }
  if (!sec || sec->window_rows <= 0 || sec->n_rows <= sec->window_rows)
    return 0;
  max_scroll = sec->n_rows - sec->window_rows;
  before = sec->scroll;
  after = pos;
  if (after < 0)
    after = 0;
  if (after > max_scroll)
    after = max_scroll;
  if (after == before)
    return 0;
  return assist_section_scroll_by(h, key, after - before, source);
}

int host_assist_scroll_at(Host *h, double lx, double ly, int delta,
                          const char *source) {
  HostAssist *a;
  int s;
  int by;
  int idx;

  if (!h || delta == 0)
    return 0;
  if (!host_assist_contains(h, lx, ly))
    return 0;
  a = &h->assist;
  host_assist_prepare(h);
  s = h->scale > 0 ? h->scale : 1;
  by = (int)(ly * (double)s);
  if (h->line_h > 0 && by < a->footer_y) {
    idx = assist_line_at_y(h, a, by);
    if (idx >= 0 && idx < a->content_lines && idx < a->n_lines) {
      const HostAssistLine *ln = &a->lines[idx];

      if (ln->section >= 0 && ln->section < a->n_key_sections) {
        const HostAssistSection *sec = &a->sections[ln->section];

        if (sec->window_rows > 0 && sec->n_rows > sec->window_rows)
          return assist_section_scroll_by(h, sec->key, delta, source);
      }
    }
  }
  return host_assist_scroll_by(h, delta, source);
}

int host_assist_separator_at(const Host *h, double lx, double ly) {
  const HostAssist *a;
  int s;
  int bx;
  int by;

  if (!h)
    return 0;
  a = &h->assist;
  if (!a->visible || a->narrow || a->sep_x0 <= 0 || a->body_x0 <= a->sep_x0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  /* Grab only the separator line plus the sidebar's own left padding; never
   * overlap the main pane scrollbar/text or sidebar content rows. */
  return by >= a->y0 && by < a->y1 && bx >= a->sep_x0 && bx < a->body_x0;
}

static int assist_drag_target_cols(const Host *h, double lx) {
  const HostAssist *a;
  int s;
  int frame;
  int need;
  int main_cols;
  int min_main;
  int max_main;
  double px;

  if (!h)
    return 0;
  a = &h->assist;
  if (!a->visible || a->narrow || h->cell_w <= 0.0)
    return a->sidebar_cols;
  frame = a->frame_cols;
  need = HOST_ASSIST_MIN_COLS + HOST_ASSIST_MIN_MAIN_COLS;
  if (frame < need)
    return a->sidebar_cols;
  s = h->scale > 0 ? h->scale : 1;
  px = lx * (double)s - h->adrag_grab_dx;
  main_cols = (int)llround((px - (double)h->margin_px) / h->cell_w);
  min_main = HOST_ASSIST_MIN_MAIN_COLS;
  max_main = frame - HOST_ASSIST_MIN_COLS;
  if (main_cols < min_main)
    main_cols = min_main;
  if (main_cols > max_main)
    main_cols = max_main;
  return frame - main_cols;
}

static int host_assist_drag_apply(Host *h, int cols, const char *source) {
  HostAssist *a;

  if (!h || !h->adrag_active)
    return 0;
  a = &h->assist;
  h->adrag_pending = 0;
  if (!a->visible || a->narrow || cols < HOST_ASSIST_MIN_COLS)
    return 0;
  if (cols > a->frame_cols - HOST_ASSIST_MIN_MAIN_COLS)
    cols = a->frame_cols - HOST_ASSIST_MIN_MAIN_COLS;
  if (cols < HOST_ASSIST_MIN_COLS)
    cols = HOST_ASSIST_MIN_COLS;
  if (cols == a->sidebar_cols)
    return 0;
  a->width = cols;
  layout_sync(h);
  host_assist_prepare(h);
  a->log_valid = 0;
  host_assist_log(h, source ? source : "pointer", "resize", 1);
  h->adrag_last_cols = a->sidebar_cols;
  h->adrag_changed = 1;
  h->adrag_requests++;
  h->redraw_partial_ok = 0;
  h->redraw_needed = 1;
  printf("info assist_resize action=request width=%d main_cols=%d "
         "frame_cols=%d source=%s\n",
         a->sidebar_cols, a->main_cols, a->frame_cols,
         source ? source : "pointer");
  fflush(stdout);
  return 1;
}

int host_assist_drag_start(Host *h) {
  HostAssist *a;
  int s;
  double px;
  int band;

  if (!h)
    return 0;
  a = &h->assist;
  if (!a->visible || a->narrow || a->sep_x0 <= 0 ||
      a->body_x0 <= a->sep_x0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  px = h->pointer_x * (double)s;
  band = a->body_x0 - a->sep_x0;
  h->adrag_active = 1;
  h->adrag_grab_dx = px - (double)a->sep_x0;
  if (h->adrag_grab_dx < 0.0)
    h->adrag_grab_dx = 0.0;
  if (h->adrag_grab_dx > (double)(band - 1))
    h->adrag_grab_dx = (double)(band - 1);
  h->adrag_down_x = h->pointer_x;
  h->adrag_down_y = h->pointer_y;
  h->adrag_moved = 0;
  h->adrag_changed = 0;
  h->adrag_last_cols = a->sidebar_cols;
  h->adrag_pending_cols = a->sidebar_cols;
  h->adrag_pending = 0;
  h->adrag_next_ms = now_ms();
  h->adrag_requests = 0;
  printf("info assist_resize action=start width=%d main_cols=%d "
         "frame_cols=%d source=pointer\n",
         a->sidebar_cols, a->main_cols, a->frame_cols);
  fflush(stdout);
  return 1;
}

void host_assist_drag_motion(Host *h, double lx, double ly,
                             const char *source) {
  int target;

  if (!h || !h->adrag_active)
    return;
  if (lx != h->adrag_down_x || ly != h->adrag_down_y)
    h->adrag_moved = 1;
  if (!h->assist.visible || h->assist.narrow) {
    host_assist_drag_cancel(h, "narrow");
    return;
  }
  target = assist_drag_target_cols(h, lx);
  if (target == h->adrag_last_cols) {
    h->adrag_pending = 0;
    h->adrag_pending_cols = target;
    return;
  }
  h->adrag_pending_cols = target;
  if (!host_input_async_enabled(h)) {
    (void)host_assist_drag_apply(h, target, source);
    return;
  }
  if (now_ms() >= h->adrag_next_ms) {
    if (host_assist_drag_apply(h, target, source))
      h->adrag_next_ms = now_ms() + 24.0;
    return;
  }
  h->adrag_pending = 1;
}

void host_assist_drag_tick(Host *h) {
  if (!h || !h->adrag_active || !h->adrag_pending)
    return;
  if (now_ms() < h->adrag_next_ms)
    return;
  if (host_assist_drag_apply(h, h->adrag_pending_cols, "pointer"))
    h->adrag_next_ms = now_ms() + 24.0;
}

static void assist_drag_reset(Host *h) {
  if (!h)
    return;
  h->adrag_active = 0;
  h->adrag_grab_dx = 0.0;
  h->adrag_down_x = 0.0;
  h->adrag_down_y = 0.0;
  h->adrag_moved = 0;
  h->adrag_changed = 0;
  h->adrag_last_cols = 0;
  h->adrag_pending_cols = 0;
  h->adrag_pending = 0;
  h->adrag_next_ms = 0.0;
  h->adrag_requests = 0;
}

void host_assist_drag_release(Host *h) {
  HostAssist *a;
  int target;

  if (!h || !h->adrag_active)
    return;
  a = &h->assist;
  if (h->adrag_moved && a->visible && !a->narrow) {
    target = assist_drag_target_cols(h, h->pointer_x);
    if (target != h->adrag_last_cols || h->adrag_pending)
      (void)host_assist_drag_apply(h, target, "pointer");
  }
  else {
    h->adrag_pending = 0;
  }
  printf("info assist_resize action=stop width=%d main_cols=%d "
         "frame_cols=%d moved=%d changed=%d requests=%d source=pointer\n",
         a->visible ? a->sidebar_cols : a->width, a->main_cols,
         a->frame_cols, h->adrag_moved, h->adrag_changed, h->adrag_requests);
  fflush(stdout);
  if (h->adrag_changed && h->mapped && h->opt.window_state_file)
    host_write_window_state(h);
  assist_drag_reset(h);
  h->redraw_partial_ok = 0;
  h->redraw_needed = 1;
}

void host_assist_drag_cancel(Host *h, const char *reason) {
  HostAssist *a;

  if (!h || !h->adrag_active)
    return;
  a = &h->assist;
  printf("info assist_resize action=cancel width=%d main_cols=%d "
         "frame_cols=%d moved=%d changed=%d requests=%d reason=%s "
         "source=pointer\n",
         a->visible ? a->sidebar_cols : a->width, a->main_cols,
         a->frame_cols, h->adrag_moved, h->adrag_changed, h->adrag_requests,
         reason ? reason : "cancel");
  fflush(stdout);
  if (h->adrag_changed && h->mapped && h->opt.window_state_file)
    host_write_window_state(h);
  assist_drag_reset(h);
  h->redraw_partial_ok = 0;
  h->redraw_needed = 1;
}

int host_assist_contains(const Host *h, double lx, double ly) {
  const HostAssist *a;
  int s;
  int bx;
  int by;
  int W;

  if (!h)
    return 0;
  a = &h->assist;
  if (!a->visible)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  return bx >= a->sep_x0 && bx < W && by >= a->y0 && by < a->y1;
}

int host_assist_hit_action(const Host *h, double lx, double ly) {
  const HostAssist *a;
  int s;
  int bx;
  int by;
  int idx;
  int fr;

  if (!host_assist_contains(h, lx, ly))
    return 0;
  a = &h->assist;
  if (h->line_h <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (a->footer_rows > 0 && by >= a->footer_y && by < a->footer_y + s)
    return 0;
  if (a->footer_rows > 0 && by >= a->footer_y) {
    fr = (by - a->footer_y) / h->line_h;
    if (fr < 0 || fr >= a->footer_rows || fr >= a->footer_display_n)
      return 0;
    idx = a->footer_display[fr];
    if (idx < 0 || idx >= a->n_lines)
      return 0;
    return assist_footer_cell_at(h, a, idx, bx) >= 0;
  }
  idx = assist_line_at_y(h, a, by);
  if (idx < 0 || idx >= a->content_lines || idx >= a->n_lines)
    return 0;
  if (a->lines[idx].action_kind != HOST_ASSIST_ACTION_NONE)
    return 1;
  return assist_footer_cell_at(h, a, idx, bx) >= 0;
}

int host_assist_hover_command(const Host *h, double lx, double ly, char *out,
                              size_t cap) {
  const HostAssist *a;
  int s;
  int bx;
  int by;
  int idx;
  int fr;
  int cell = -1;
  int kind = HOST_ASSIST_ACTION_NONE;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0 || !host_assist_contains(h, lx, ly))
    return 0;
  if (h->line_h <= 0)
    return 0;
  a = &h->assist;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (a->footer_rows > 0 && by >= a->footer_y + s) {
    fr = (by - a->footer_y) / h->line_h;
    if (fr < 0 || fr >= a->footer_rows || fr >= a->footer_display_n)
      return 0;
    idx = a->footer_display[fr];
    if (idx < 0 || idx >= a->n_lines)
      return 0;
    cell = assist_footer_cell_at(h, a, idx, bx);
    if (cell >= 0)
      kind = a->cells[cell].action_kind;
    else
      return 0;
  }
  else if (a->footer_rows > 0 && by >= a->footer_y) {
    return 0;
  }
  else {
    idx = assist_line_at_y(h, a, by);
    if (idx < 0 || idx >= a->content_lines || idx >= a->n_lines)
      return 0;
    cell = assist_footer_cell_at(h, a, idx, bx);
    if (cell >= 0)
      kind = a->cells[cell].action_kind;
    else if (idx >= a->content_lines && a->lines[idx].primary_cell >= 0)
      kind = a->cells[a->lines[idx].primary_cell].action_kind;
    else
      kind = a->lines[idx].action_kind;
  }
  if (kind == HOST_ASSIST_ACTION_NONE)
    return 0;
  switch (kind) {
  case HOST_ASSIST_ACTION_SESSION:
    snprintf(out, cap, "%s", "switch-to-buf");
    break;
  case HOST_ASSIST_ACTION_MAN_SECTION:
    snprintf(out, cap, "%s", "man goto section");
    break;
  case HOST_ASSIST_ACTION_PAGE:
    snprintf(out, cap, "%s", "select");
    break;
  case HOST_ASSIST_ACTION_VC_STATUS:
    snprintf(out, cap, "%s", "vc status");
    break;
  case HOST_ASSIST_ACTION_VC_LOG:
    snprintf(out, cap, "%s", "vc log");
    break;
  case HOST_ASSIST_ACTION_VC_BRANCH:
    snprintf(out, cap, "%s", "vc info");
    break;
  case HOST_ASSIST_ACTION_OPEN_DIR:
    snprintf(out, cap, "%s", "open link");
    break;
  case HOST_ASSIST_ACTION_CODE_SUBAGENTS_FILTER:
    snprintf(out, cap, "%s", "code subagents filter");
    break;
  default:
    return 0;
  }
  return out[0] ? 1 : 0;
}

void host_assist_pointer_click(Host *h, double lx, double ly) {
  HostAssist *a;
  int s;
  int bx;
  int by;
  int idx;
  int fr;

  if (!host_assist_contains(h, lx, ly))
    return;
  a = &h->assist;
  host_assist_prepare(h);
  printf("info host_assist action=click in_sidebar=1 consumed=1 source=pointer "
         "x=%d y=%d\n", (int)lx, (int)ly);
  fflush(stdout);
  if (h->line_h <= 0)
    return;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  if (a->footer_rows > 0 && by >= a->footer_y) {
    const HostAssistLine *ln;
    char seckey[HOST_ASSIST_SECTION_KEY_CAP];
    int cell;

    fr = (by - a->footer_y) / h->line_h;
    if (by < a->footer_y + s)
      fr = 0;
    if (fr < 0 || fr >= a->footer_rows || fr >= a->footer_display_n)
      return;
    idx = a->footer_display[fr];
    if (idx < 0 || idx >= a->n_lines)
      return;
    ln = &a->lines[idx];
    seckey[0] = '\0';
    if (ln->section >= 0 && ln->section < a->n_key_sections)
      snprintf(seckey, sizeof(seckey), "%s", a->sections[ln->section].key);
    cell = (by < a->footer_y + s)
               ? -1 : assist_footer_cell_at(h, a, idx, bx);
    if (cell >= 0) {
      const HostAssistCell *c = &a->cells[cell];

      assist_log_footer_action(h, "pointer", "click", c->action_kind, seckey,
                               ln->row, cell, c->col, c->target_len,
                               c->target_fp, c->scope, "hit", 1, 1, "");
      host_assist_activate_cell(h, cell, "pointer");
    }
    else {
      assist_log_footer_action(h, "pointer", "click", HOST_ASSIST_ACTION_NONE,
                               seckey, ln->row, -1, -1, 0, 0, "-",
                               "no_action", 0, 1, "blank");
      assist_log_action(h, "pointer", HOST_ASSIST_ACTION_NONE, seckey,
                        ln->row, -1, "", "no_action", 0, 1, 0);
    }
    return;
  }
  idx = assist_line_at_y(h, a, by);
  if (idx < 0) {
    assist_log_footer_action(h, "pointer", "click", HOST_ASSIST_ACTION_NONE,
                             "", -1, -1, -1, 0, 0, "-", "no_action", 0, 1,
                             "gap");
    return;
  }
  {
    int cell = assist_footer_cell_at(h, a, idx, bx);

    if (cell >= 0) {
      const HostAssistLine *ln = &a->lines[idx];
      const HostAssistCell *c = &a->cells[cell];
      char seckey[HOST_ASSIST_SECTION_KEY_CAP];

      seckey[0] = '\0';
      if (ln->section >= 0 && ln->section < a->n_key_sections)
        snprintf(seckey, sizeof(seckey), "%s",
                 a->sections[ln->section].key);
      assist_log_footer_action(h, "pointer", "click", c->action_kind, seckey,
                               ln->row, cell, c->col, c->target_len,
                               c->target_fp, c->scope, "hit", 1, 1, "");
      host_assist_activate_cell(h, cell, "pointer");
      return;
    }
  }
  host_assist_activate_line(h, idx, "pointer");
}

static int assist_parse_posint(const char *s, int *out) {
  char *end = NULL;
  long v;

  if (!s || !s[0] || !isdigit((unsigned char)s[0]))
    return 0;
  v = strtol(s, &end, 10);
  if (!end || *end)
    return 0;
  if (v < 0 || v > HOST_ASSIST_MAX_COLS)
    return 0;
  *out = (int)v;
  return 1;
}

static void assist_log_sections(Host *h) {
  HostAssist *a;
  int i;

  if (!h)
    return;
  a = &h->assist;
  host_assist_prepare(h);
  for (i = 0; i < a->n_key_sections; i++) {
    const HostAssistSection *s = &a->sections[i];
    char hbuf[128];
    char kbuf[64];
    int action_rows = 0;
    int li;

    log_escape_text(s->heading, hbuf, sizeof(hbuf));
    log_escape_text(s->key, kbuf, sizeof(kbuf));
    for (li = 0; li < a->n_lines; li++) {
      const HostAssistLine *ln = &a->lines[li];

      if (ln->section == i && ln->row >= 0 &&
          ln->action_kind != HOST_ASSIST_ACTION_NONE)
        action_rows++;
    }
    {
      AssistSlimScrollbar sb;
      int has_sb = assist_section_sbar_layout(h, a, s, &sb);

      printf("info host_assist_section key=%s heading=\"%s\" rows=%d shown=%d "
             "scroll=%d window=%d current=%d heading_line=%d first_row_line=%d "
             "action_rows=%d scrollbar=%d sb_x=%d sb_x1=%d sb_hit_x=%d "
             "sb_hit_x1=%d sb_y=%d sb_y1=%d sb_thumb_y=%d sb_thumb_h=%d\n",
             kbuf, hbuf, s->n_rows, s->shown, s->scroll, s->window_rows,
             s->current, s->heading_line, s->first_row_line, action_rows,
             has_sb, has_sb ? sb.x0 : 0, has_sb ? sb.x1 : 0,
             has_sb ? sb.hit_x0 : 0, has_sb ? sb.hit_x1 : 0,
             has_sb ? sb.y0 : 0, has_sb ? sb.y1 : 0,
             has_sb ? sb.thumb_y : 0, has_sb ? sb.thumb_len : 0);
    }
    fflush(stdout);
  }
}

static const char *assist_line_kind_name(int kind) {
  switch (kind) {
  case HOST_ASSIST_LINE_HEADER:
    return "header";
  case HOST_ASSIST_LINE_SECTION:
    return "section";
  case HOST_ASSIST_LINE_DIM:
    return "dim";
  default:
    return "text";
  }
}

static void assist_log_geometry(Host *h) {
  HostAssist *a;
  int origin;
  int bottom;
  int i;

  if (!h)
    return;
  a = &h->assist;
  host_assist_prepare(h);
  origin = assist_scroll_origin_y(h, a);
  bottom = assist_content_bottom(a);
  printf("info host_assist_geometry_summary inner_x0=%d inner_x1=%d "
         "text_x0=%d text_x1=%d text_cols=%d top_pad=%d box_pad_x=%d "
         "box_pad_y=%d section_gap=%d end_spacer=%d border=%d "
         "content_height=%d origin_y=%d bottom_y=%d scroll_top=%d "
         "scroll_max=%d n_lines=%d\n",
         a->inner_x0, a->inner_x1, a->text_x0, a->text_x1, a->text_cols,
         a->outer_pad_px, a->box_pad_x_px, a->box_pad_y_px,
         a->section_gap_px, a->end_spacer_px, a->border_px,
         a->content_height_px, origin, bottom, a->scroll_top,
         a->scroll_max, a->n_geom);
  fflush(stdout);
  for (i = 0; i < a->n_geom && i < a->n_lines; i++) {
    const HostAssistRowGeom *g = &a->geom[i];
    const HostAssistLine *ln = &a->lines[i];
    int sy = origin + g->band_y;
    int border_sy = g->border_y >= 0 ? origin + g->border_y : -1;
    int top_border_sy = g->top_border_y >= 0 ? origin + g->top_border_y : -1;
    int visible = sy < bottom && sy + g->band_h > a->y0;

    printf("info host_assist_geometry line=%d kind=%s y=%d h=%d sy=%d "
           "text_x=%d text_dy=%d fill=%d border_y=%d border_h=%d "
           "top_border_y=%d top_border_h=%d "
           "section=%d row=%d current=%d action=%s visible=%d\n",
           i, assist_line_kind_name(ln->kind), g->band_y, g->band_h, sy,
           g->text_x, g->text_dy, g->fill, border_sy, g->border_h,
           top_border_sy, g->top_border_h,
           ln->section, ln->row, ln->current,
           assist_action_kind_name(ln->action_kind), visible);
  }
  fflush(stdout);
}

uint64_t host_assist_band_hash(const Host *h, int band_y, int band_h) {
  const HostAssist *a;
  uint64_t ph = 1469598103934665603ULL;
  int y0;
  int y1;
  int origin;
  int i;
  int band_end = band_y + band_h;

  if (!h)
    return 0;
  a = &h->assist;
  if (!a->visible)
    return 0;
  y0 = a->y0 < 0 ? 0 : a->y0;
  y1 = a->y1;
  if (band_end <= y0 || band_y >= y1)
    return 0;
  origin = assist_scroll_origin_y(h, a);
  ph = assist_hash_i64(ph, 148);
  ph = assist_hash_i64(ph, host_theme_cache_key(h));
  ph = assist_hash_i64(ph, h->scale);
  ph = assist_hash_i64(ph, a->sep_x0);
  ph = assist_hash_i64(ph, a->sep_x1);
  ph = assist_hash_i64(ph, a->body_x0);
  ph = assist_hash_i64(ph, a->body_x1);
  ph = assist_hash_i64(ph, a->inner_x0);
  ph = assist_hash_i64(ph, a->inner_x1);
  ph = assist_hash_i64(ph, a->text_x0);
  ph = assist_hash_i64(ph, a->text_x1);
  ph = assist_hash_i64(ph, a->y0);
  ph = assist_hash_i64(ph, a->y1);
  ph = assist_hash_i64(ph, a->footer_rows);
  ph = assist_hash_i64(ph, a->footer_lines);
  ph = assist_hash_i64(ph, a->footer_y);
  ph = assist_hash_i64(ph, a->footer_display_n);
  ph = assist_hash_i64(ph, a->content_lines);
  ph = assist_hash_i64(ph, a->content_view_rows);
  ph = assist_hash_i64(ph, a->scroll_max);
  ph = assist_hash_i64(ph, a->n_geom);
  ph = assist_hash_i64(ph, a->border_px);
  for (i = 0; i < a->n_geom && i < a->n_lines; i++) {
    const HostAssistRowGeom *g = &a->geom[i];
    const HostAssistLine *ln = &a->lines[i];
    int sy = origin + g->band_y;
    int border_sy = g->border_y >= 0 ? origin + g->border_y : -1;
    int top_border_sy = g->top_border_y >= 0 ? origin + g->top_border_y : -1;
    int touch = sy < band_end && sy + g->band_h > band_y;

    if (border_sy >= 0 && border_sy < band_end &&
        border_sy + g->border_h > band_y)
      touch = 1;
    if (top_border_sy >= 0 && top_border_sy < band_end &&
        top_border_sy + g->top_border_h > band_y)
      touch = 1;
    if (!touch)
      continue;
    ph = assist_hash_i64(ph, 1);
    ph = assist_hash_i64(ph, i);
    ph = assist_hash_i64(ph, g->band_y);
    ph = assist_hash_i64(ph, g->band_h);
    ph = assist_hash_i64(ph, g->text_x);
    ph = assist_hash_i64(ph, g->text_dy);
    ph = assist_hash_i64(ph, g->fill);
    ph = assist_hash_i64(ph, border_sy);
    ph = assist_hash_i64(ph, g->border_h);
    ph = assist_hash_i64(ph, top_border_sy);
    ph = assist_hash_i64(ph, g->top_border_h);
    ph = assist_hash_i64(ph, ln->kind);
    ph = assist_hash_i64(ph, ln->current);
    ph = assist_hash_i64(ph, ln->action_kind);
    ph = assist_hash_i64(ph, ln->action_index);
    ph = assist_hash_i64(ph, ln->section);
    ph = assist_hash_i64(ph, ln->row);
    ph = assist_hash_str(ph, ln->text);
    {
      int j;

      for (j = 0; j < a->n_cells; j++) {
        const HostAssistCell *c = &a->cells[j];

        if (c->line != i)
          continue;
        ph = assist_hash_i64(ph, j);
        ph = assist_hash_i64(ph, c->col);
        ph = assist_hash_i64(ph, c->cols);
        ph = assist_hash_i64(ph, c->style);
        ph = assist_hash_i64(ph, c->action_kind);
        ph = assist_hash_i64(ph, c->target_len);
        ph = assist_hash_i64(ph, (long long)c->target_fp);
        ph = assist_hash_str(ph, c->scope);
      }
    }
  }
  if (a->footer_rows > 0 && band_y < a->footer_y + a->footer_rows * h->line_h &&
      band_end > a->footer_y) {
    ph = assist_hash_i64(ph, 2);
    for (i = 0; i < a->footer_rows && i < a->footer_display_n; i++) {
      int idx = a->footer_display[i];
      int row_y;
      int j;

      if (idx < 0 || idx >= a->n_lines)
        continue;
      row_y = a->footer_y + i * h->line_h;
      if (row_y >= band_end || row_y + h->line_h <= band_y)
        continue;
      ph = assist_hash_i64(ph, idx);
      ph = assist_hash_i64(ph, row_y);
      ph = assist_hash_i64(ph, a->lines[idx].kind);
      ph = assist_hash_i64(ph, a->lines[idx].current);
      ph = assist_hash_str(ph, a->lines[idx].text);
      for (j = 0; j < a->n_cells; j++) {
        const HostAssistCell *c = &a->cells[j];

        if (c->line != idx)
          continue;
        ph = assist_hash_i64(ph, j);
        ph = assist_hash_i64(ph, c->col);
        ph = assist_hash_i64(ph, c->cols);
        ph = assist_hash_i64(ph, c->style);
        ph = assist_hash_i64(ph, c->action_kind);
        ph = assist_hash_i64(ph, c->target_len);
        ph = assist_hash_i64(ph, (long long)c->target_fp);
        ph = assist_hash_str(ph, c->scope);
      }
    }
  }
  if (a->content_lines > a->content_view_rows &&
      a->content_view_rows > 0 && a->scroll_max > 0) {
    int s = h->scale > 0 ? h->scale : 1;
    int tx0 = h->width * s - 4 * s;
    int tx1 = h->width * s - 2 * s;
    int track_y1 = a->footer_rows > 0 ? a->footer_y : y1;
    int track_len = track_y1 - y0;
    int thumb_len = track_len * a->content_view_rows / a->content_lines;
    int thumb_y;

    if (tx0 < a->sep_x1)
      tx0 = a->sep_x1;
    if (tx1 > tx0 && track_len > 2 * s &&
        band_y < track_y1 && band_end > y0) {
      if (thumb_len < 3 * s)
        thumb_len = 3 * s;
      if (thumb_len > track_len)
        thumb_len = track_len;
      thumb_y = y0 + (int)((long long)(track_len - thumb_len) *
                           a->scroll_top / a->scroll_max);
      ph = assist_hash_i64(ph, 3);
      ph = assist_hash_i64(ph, tx0);
      ph = assist_hash_i64(ph, tx1);
      ph = assist_hash_i64(ph, y0);
      ph = assist_hash_i64(ph, track_y1);
      ph = assist_hash_i64(ph, thumb_y);
      ph = assist_hash_i64(ph, thumb_len);
    }
  }
  return ph ? ph : 1;
}

static void assist_log_footer(Host *h) {
  HostAssist *a;
  int s;
  int i;
  int origin;
  int bottom;

  if (!h)
    return;
  a = &h->assist;
  host_assist_prepare(h);
  s = h->scale > 0 ? h->scale : 1;
  origin = assist_scroll_origin_y(h, a);
  bottom = assist_content_bottom(a);
  printf("info host_assist_footer event=summary content_total=%d "
         "content_rows=%d footer_lines=%d footer_rows=%d footer_first_row=%d "
         "footer_y=%d scroll_max=%d scroll=%d cells=%d dir_segments=%d "
         "dir_link_cells=%d\n",
         a->content_lines, a->content_view_rows, a->footer_lines,
         a->footer_rows, a->footer_first_row, a->footer_y, a->scroll_max,
         a->scroll_top, a->n_cells, a->dir_segments, a->dir_link_cells);
  fflush(stdout);
  for (i = 0; i < a->n_cells; i++) {
    const HostAssistCell *c = &a->cells[i];
    char kbuf[64];
    int fr = -1;
    int visible = 0;
    int j;
    double lx0;
    double lx1;
    double ly;

    if (c->line < 0 || c->line >= a->n_lines)
      continue;
    kbuf[0] = '\0';
    if (a->lines[c->line].section >= 0 &&
        a->lines[c->line].section < a->n_key_sections)
      snprintf(kbuf, sizeof(kbuf), "%s",
               a->sections[a->lines[c->line].section].key);
    for (j = 0; j < a->footer_display_n; j++) {
      if (a->footer_display[j] == c->line) {
        fr = j;
        break;
      }
    }
    lx0 = ((double)a->text_x0 + (double)c->col * h->cell_w) /
          (double)s;
    lx1 = ((double)a->text_x0 +
           (double)(c->col + c->cols) * h->cell_w) / (double)s;
    if (fr >= 0) {
      ly = (double)(a->footer_y + fr * h->line_h +
                    (h->line_h > 0 ? h->line_h / 2 : 0)) / (double)s;
      visible = 1;
    }
    else if (c->line < a->content_lines && c->line < a->n_geom) {
      const HostAssistRowGeom *g = &a->geom[c->line];
      int top = origin + g->band_y;
      int bot = top + g->band_h;

      visible = top < bottom && bot > a->y0;
      ly = (double)(top + g->band_h / 2) / (double)s;
    }
    else
      ly = (double)(a->footer_y + (h->line_h > 0 ? h->line_h / 2 : 0)) /
           (double)s;
    printf("info host_assist_footer event=cell index=%d line=%d section=%s "
           "row=%d cell=%d col=%d cols=%d style=%s action=%s target_len=%d "
           "target_fp=%llx scope=%s visible=%d x0=%.3f x1=%.3f y=%.3f\n",
           i, c->line, kbuf[0] ? kbuf : "-", a->lines[c->line].row, i,
           c->col, c->cols, assist_cell_style_name(c->style),
           assist_action_kind_name(c->action_kind), c->target_len,
           c->target_fp, c->scope[0] ? c->scope : "-", visible,
           lx0, lx1, ly);
    fflush(stdout);
  }
}

int host_assist_script(Host *h, const char *arg, const char *source) {
  char buf[256];
  char action[32], rest[192];
  char *p;
  HostAssist *a;

  if (!h)
    return 0;
  a = &h->assist;
  snprintf(buf, sizeof(buf), "%s", arg ? arg : "");
  p = buf;
  while (*p == ' ' || *p == '\t')
    p++;
  action[0] = '\0';
  {
    size_t n = 0;

    while (*p && *p != ' ' && *p != '\t' && n + 1 < sizeof(action))
      action[n++] = *p++;
    action[n] = '\0';
    while (*p == ' ' || *p == '\t')
      p++;
    snprintf(rest, sizeof(rest), "%.*s", (int)(sizeof(rest) - 1), p);
  }
  if (!action[0] || strcmp(action, "toggle") == 0) {
    (void)host_assist_set_enabled(h, !a->enabled, source, "toggle");
    return 1;
  }
  if (strcmp(action, "on") == 0) {
    (void)host_assist_set_enabled(h, 1, source, "on");
    return 1;
  }
  if (strcmp(action, "off") == 0) {
    (void)host_assist_set_enabled(h, 0, source, "off");
    return 1;
  }
  if (strcmp(action, "status") == 0) {
    layout_sync(h);
    host_assist_prepare(h);
    a->log_valid = 0;
    host_assist_log(h, source ? source : "script", "status", 1);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(action, "sections") == 0) {
    layout_sync(h);
    assist_log_sections(h);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(action, "geometry") == 0) {
    layout_sync(h);
    assist_log_geometry(h);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(action, "footer") == 0) {
    layout_sync(h);
    assist_log_footer(h);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(action, "click") == 0) {
    int idx;

    if (!assist_parse_posint(rest, &idx))
      return 0;
    host_assist_prepare(h);
    host_assist_activate_line(h, idx, source ? source : "script");
    return 1;
  }
  if (strcmp(action, "row") == 0) {
    char key[HOST_ASSIST_SECTION_KEY_CAP];
    char idxbuf[32];
    char cellbuf[32];
    const char *q = rest;
    size_t n = 0;
    int want_row;
    int want_cell = -1;
    int has_cell = 0;
    int i;
    int sec = -1;

    while (*q == ' ' || *q == '\t')
      q++;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(key))
      key[n++] = *q++;
    key[n] = '\0';
    while (*q == ' ' || *q == '\t')
      q++;
    n = 0;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(idxbuf))
      idxbuf[n++] = *q++;
    idxbuf[n] = '\0';
    while (*q == ' ' || *q == '\t')
      q++;
    n = 0;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(cellbuf))
      cellbuf[n++] = *q++;
    cellbuf[n] = '\0';
    if (!key[0] || !assist_parse_posint(idxbuf, &want_row))
      return 0;
    if (cellbuf[0]) {
      if (!assist_parse_posint(cellbuf, &want_cell))
        return 0;
      has_cell = 1;
    }
    host_assist_prepare(h);
    for (i = 0; i < a->n_key_sections; i++) {
      if (strcmp(a->sections[i].key, key) == 0) {
        sec = i;
        break;
      }
    }
    if (sec >= 0) {
      for (i = 0; i < a->n_lines; i++) {
        const HostAssistLine *ln = &a->lines[i];

        if (ln->section == sec && ln->row == want_row) {
          if (has_cell) {
            int ci = assist_line_cell_ordinal(a, i, want_cell);

            if (ci >= 0) {
              host_assist_activate_cell(h, ci,
                                        source ? source : "script");
            }
            else {
              assist_log_footer_action(h, source ? source : "script",
                                       "activate", HOST_ASSIST_ACTION_NONE,
                                       key, want_row, -1, -1, 0, 0, "-",
                                       "no_action", 0, 1, "invalid_cell");
            }
            return 1;
          }
          host_assist_activate_line(h, i, source ? source : "script");
          return 1;
        }
      }
      assist_log_action(h, source ? source : "script",
                        HOST_ASSIST_ACTION_NONE, key, want_row, want_row, "",
                        "stale", 0, 1, 0);
      return 1;
    }
    assist_log_action(h, source ? source : "script",
                      HOST_ASSIST_ACTION_NONE, key, want_row, want_row, "",
                      "stale", 0, 1, 0);
    return 1;
  }
  if (strcmp(action, "width") == 0) {
    char tok[32];
    const char *q = rest;
    size_t n = 0;
    int w;

    while (q[n] && q[n] != ' ' && q[n] != '\t' && n + 1 < sizeof(tok)) {
      tok[n] = q[n];
      n++;
    }
    tok[n] = '\0';
    if (!assist_parse_posint(tok, &w))
      return 0;
    a->width = w;
    layout_sync(h);
    host_assist_prepare(h);
    a->log_valid = 0;
    host_assist_log(h, source ? source : "script", "width", 1);
    h->redraw_partial_ok = 0;
    h->redraw_needed = 1;
    if (h->mapped && h->opt.window_state_file)
      host_write_window_state(h);
    return 1;
  }
  if (strcmp(action, "scroll") == 0) {
    char dir[32], cnt[32];
    const char *q = rest;
    size_t n = 0;
    int delta = 1;

    while (*q == ' ' || *q == '\t')
      q++;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(dir))
      dir[n++] = *q++;
    dir[n] = '\0';
    while (*q == ' ' || *q == '\t')
      q++;
    n = 0;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(cnt))
      cnt[n++] = *q++;
    cnt[n] = '\0';
    if (cnt[0]) {
      if (!assist_parse_posint(cnt, &delta))
        return 0;
      if (delta < 1)
        delta = 1;
    }
    if (strcmp(dir, "up") == 0)
      host_assist_scroll_by(h, -delta, source ? source : "script");
    else if (strcmp(dir, "down") == 0)
      host_assist_scroll_by(h, delta, source ? source : "script");
    else if (strcmp(dir, "top") == 0)
      host_assist_scroll_by(h, -1000000, source ? source : "script");
    else if (strcmp(dir, "bottom") == 0)
      host_assist_scroll_by(h, 1000000, source ? source : "script");
    else
      return 0;
    return 1;
  }
  if (strcmp(action, "scroll-section") == 0) {
    char key[32], dir[32], cnt[32];
    const char *q = rest;
    size_t n = 0;
    int delta = 1;

    while (*q == ' ' || *q == '\t')
      q++;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(key))
      key[n++] = *q++;
    key[n] = '\0';
    if (!key[0])
      return 0;
    while (*q == ' ' || *q == '\t')
      q++;
    n = 0;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(dir))
      dir[n++] = *q++;
    dir[n] = '\0';
    while (*q == ' ' || *q == '\t')
      q++;
    n = 0;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(cnt))
      cnt[n++] = *q++;
    cnt[n] = '\0';
    if (cnt[0]) {
      if (!assist_parse_posint(cnt, &delta))
        return 0;
      if (delta < 1)
        delta = 1;
    }
    if (strcmp(dir, "up") == 0)
      (void)assist_section_scroll_by(h, key, -delta,
                                     source ? source : "script");
    else if (strcmp(dir, "down") == 0)
      (void)assist_section_scroll_by(h, key, delta,
                                     source ? source : "script");
    else if (strcmp(dir, "top") == 0)
      (void)assist_section_scroll_by(h, key, -1000000,
                                     source ? source : "script");
    else if (strcmp(dir, "bottom") == 0)
      (void)assist_section_scroll_by(h, key, 1000000,
                                     source ? source : "script");
    else
      return 0;
    return 1;
  }
  if (strcmp(action, "refresh") == 0 ||
      strcmp(action, "vc-refresh") == 0) {
    a->vc_refresh_pending = 1;
    assist_vc_maybe_request(h, source ? source : "script");
    layout_sync(h);
    host_assist_prepare(h);
    a->log_valid = 0;
    host_assist_log(h, source ? source : "script", "refresh", 1);
    h->redraw_needed = 1;
    return 1;
  }
  if (strcmp(action, "vc-wait") == 0 || strcmp(action, "vc_wait") == 0) {
    char tok[32];
    const char *q = rest;
    size_t n = 0;
    int timeout = HOST_ASSIST_VC_DEFAULT_TIMEOUT_MS;
    double deadline;
    int ok;

    while (*q == ' ' || *q == '\t')
      q++;
    while (*q && *q != ' ' && *q != '\t' && n + 1 < sizeof(tok))
      tok[n++] = *q++;
    tok[n] = '\0';
    if (tok[0]) {
      char *end = NULL;
      long v;

      if (!isdigit((unsigned char)tok[0]))
        return 0;
      v = strtol(tok, &end, 10);
      if (!end || *end || v < 1 || v > 60000)
        return 0;
      timeout = (int)v;
    }
    deadline = now_ms() + (double)timeout;
    for (;;) {
      int pending = a->vc_in_flight ||
                    (h->svc && service_client_vc_pending(h->svc) > 0);

      if (!pending)
        break;
      if (now_ms() >= deadline)
        break;
      if (host_pump_service(h, 10, 0) != 0)
        return 0;
    }
    if (host_pump_service(h, 0, 0) != 0)
      return 0;
    ok = !a->vc_in_flight &&
         (!h->svc || service_client_vc_pending(h->svc) == 0);
    printf("info host_assist_vc_wait ok=%d pending=%d timeout_ms=%d "
           "source=%s\n",
           ok, a->vc_in_flight, timeout, source ? source : "script");
    fflush(stdout);
    h->redraw_needed = 1;
    return 1;
  }
  return 0;
}

void host_assist_state_load(Host *h) {
  char why[128];
  PJson *root;
  PJson *schema;
  PJson *v;
  PJson *w;
  int enabled = 0;
  int width = 0;
  int loaded = 0;

  if (!h || !h->opt.window_state_file)
    return;
  why[0] = '\0';
  root = host_profile_read_json(h->opt.window_state_file, why, sizeof(why));
  if (!root) {
    if (why[0] && strcmp(why, "not found") != 0) {
      char ebuf[128];

      log_escape_text(why, ebuf, sizeof(ebuf));
      printf("info host_assist_state loaded=0 reason=\"%s\"\n", ebuf);
      fflush(stdout);
    }
    return;
  }
  schema = pj_get(root, "schema");
  if (!schema || schema->kind != PJ_STR ||
      strcmp(schema->str, "trich-window-state/v1") != 0) {
    printf("info host_assist_state loaded=0 reason=\"schema\"\n");
    fflush(stdout);
    pj_free(root);
    return;
  }
  loaded = 1;
  v = pj_get(root, "assist");
  if (v && v->kind == PJ_BOOL)
    enabled = v->boolean ? 1 : 0;
  w = pj_get(root, "assist_width");
  if (w && w->kind == PJ_NUM && isfinite(w->num) &&
      w->num == floor(w->num) && w->num >= 0.0 &&
      w->num <= (double)HOST_ASSIST_MAX_COLS)
    width = (int)w->num;
  h->assist.enabled = enabled;
  h->assist.width = width;
  printf("info host_assist_state loaded=%d assist=%d width=%d\n", loaded,
         enabled, width);
  fflush(stdout);
  pj_free(root);
}
