#include "host_internal.h"
#include "host_processes.h"

/* ---------- small formatting helpers ---------- */

static void proc_fmt_bytes(long long b, char *out, size_t cap) {
  double v;

  if (!out || cap == 0)
    return;
  if (b < 0)
    b = 0;
  if (b >= 1024LL * 1024LL * 1024LL) {
    v = (double)b / (1024.0 * 1024.0 * 1024.0);
    snprintf(out, cap, "%.2fG", v);
  }
  else if (b >= 1024LL * 1024LL) {
    v = (double)b / (1024.0 * 1024.0);
    snprintf(out, cap, "%.1fM", v);
  }
  else if (b >= 1024LL) {
    v = (double)b / 1024.0;
    snprintf(out, cap, "%.1fK", v);
  }
  else
    snprintf(out, cap, "%lldB", b);
}

static int proc_display_width(const char *s) {
  return s ? display_width_segment(s, strlen(s), NULL) : 0;
}

/* Clip text to width display cells at a UTF-8 boundary (copying bytes). */
static void proc_clip_cells(const char *text, int width, char *out,
                            size_t cap) {
  size_t n = 0;
  size_t used = 0;
  size_t len;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!text || !text[0] || width <= 0)
    return;
  len = strlen(text);
  while (n < len && used < (size_t)width) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, len, n, &cp, &valid);
    int w = host_cp_display_width(cp, valid);

    if (step == 0)
      break;
    if (used + (size_t)w > (size_t)width)
      break;
    if (n + step + 1 > cap)
      break;
    memcpy(out + n, text + n, step);
    used += (size_t)w;
    n += step;
  }
  out[n] = '\0';
}

static void proc_append_cell(char *out, size_t cap, size_t *used,
                             const char *text, int width, int right) {
  char clipped[512];
  int cw;
  int pad;
  int i;

  if (!out || !used || *used + 1 >= cap)
    return;
  proc_clip_cells(text ? text : "", width, clipped, sizeof(clipped));
  cw = proc_display_width(clipped);
  if (right && cw < width) {
    pad = width - cw;
    for (i = 0; i < pad && *used + 1 < cap; i++)
      out[(*used)++] = ' ';
  }
  for (i = 0; clipped[i] && *used + 1 < cap; i++)
    out[(*used)++] = clipped[i];
  if (!right && cw < width) {
    pad = width - cw;
    for (i = 0; i < pad && *used + 1 < cap; i++)
      out[(*used)++] = ' ';
  }
  if (*used + 1 < cap)
    out[(*used)++] = ' ';
  out[*used] = '\0';
}

/* ---------- column layout ---------- */

typedef struct {
  const char *key;
  const char *title;
  int align_right;
} ProcCol;

static const ProcCol proc_default_cols[16] = {
  { "pid", "PID", 1 },
  { "user", "USER", 0 },
  { "pr", "PR", 1 },
  { "ni", "NI", 1 },
  { "virt_bytes", "VIRT", 1 },
  { "rss_bytes", "RES", 1 },
  { "shr_bytes", "SHR", 1 },
  { "state", "S", 0 },
  { "cpu_pct", "%CPU", 1 },
  { "mem_pct", "%MEM", 1 },
  { "time", "TIME+", 1 },
  { "profile", "PROFILE", 0 },
  { "context", "CTX", 0 },
  { "kind", "KIND", 0 },
  { "ref", "REF", 0 },
  { "comm", "COMMAND", 0 },
};

static int proc_col_key_known(const char *key) {
  int i;

  if (!key || !key[0])
    return 0;
  for (i = 0; i < 16; i++)
    if (strcmp(proc_default_cols[i].key, key) == 0)
      return 1;
  return 0;
}

static int proc_attrib_col_key(const char *key) {
  return key &&
         (strcmp(key, "profile") == 0 || strcmp(key, "context") == 0 ||
          strcmp(key, "kind") == 0 || strcmp(key, "ref") == 0);
}

static int proc_col_hidden(const Host *h, const char *key) {
  int i;

  if (!h || !key)
    return 0;
  if (proc_attrib_col_key(key) && !h->top_attrib_show)
    return 1;
  for (i = 0; i < h->top_hidden_count && i < 16; i++)
    if (strcmp(h->top_hidden_cols[i], key) == 0)
      return 1;
  return 0;
}

/* Read effective top.hiddenColumns / top.units values from the window's
 * Options item list (loaded from the merged profile config). Bounded,
 * validated and never logged or persisted beyond the window lifetime. */
void host_processes_options_sync(Host *h) {
  int i;
  int interval = 0;

  if (!h)
    return;
  host_tuning_apply_options(h);
  h->top_hidden_count = 0;
  memset(h->top_hidden_cols, 0, sizeof(h->top_hidden_cols));
  h->top_units_bytes = 0;
  for (i = 0; i < h->options.count; i++) {
    const HostOption *o = &h->options.items[i];

    if (o->sensitive || !o->value)
      continue;
    if (strcmp(o->name, "top.hiddenColumns") == 0 &&
        o->value->kind == PJ_ARR) {
      int j;

      for (j = 0; j < o->value->n && h->top_hidden_count < 16; j++) {
        PJson *item = o->value->items[j];
        const char *key;

        if (!item || item->kind != PJ_STR || !item->str)
          continue;
        key = item->str;
        if (!proc_col_key_known(key) || strlen(key) >= 24)
          continue;
        snprintf(h->top_hidden_cols[h->top_hidden_count],
                 sizeof(h->top_hidden_cols[0]), "%s", key);
        h->top_hidden_count++;
      }
    }
    else if (strcmp(o->name, "top.units") == 0 &&
             o->value->kind == PJ_STR && o->value->str) {
      if (strcmp(o->value->str, "bytes") == 0)
        h->top_units_bytes = 1;
    }
    else if (strcmp(o->name, "top.intervalMs") == 0 &&
             o->value->kind == PJ_NUM && isfinite(o->value->num)) {
      int ms = (int)o->value->num;

      if ((double)ms == o->value->num && ms >= 100 && ms <= 60000)
        interval = ms;
    }
  }
  if (interval <= 0)
    interval = 1000;
  {
    int changed = interval != h->top_interval_ms;

    h->top_interval_ms = interval;
    if (changed && h->svc && service_client_processes_granted(h->svc))
      (void)host_processes_set_interval(h, interval, "options");
  }
}

static int proc_col_fixed_width(const char *key) {
  if (strcmp(key, "pid") == 0)
    return 6;
  if (strcmp(key, "ppid") == 0)
    return 6;
  if (strcmp(key, "user") == 0)
    return 8;
  if (strcmp(key, "pr") == 0)
    return 4;
  if (strcmp(key, "ni") == 0)
    return 4;
  if (strcmp(key, "virt_bytes") == 0)
    return 10;
  if (strcmp(key, "rss_bytes") == 0)
    return 9;
  if (strcmp(key, "shr_bytes") == 0)
    return 9;
  if (strcmp(key, "state") == 0)
    return 3;
  if (strcmp(key, "cpu_pct") == 0)
    return 5;
  if (strcmp(key, "mem_pct") == 0)
    return 6;
  if (strcmp(key, "time") == 0)
    return 9;
  if (strcmp(key, "threads") == 0)
    return 4;
  if (strcmp(key, "profile") == 0)
    return 7;
  if (strcmp(key, "context") == 0)
    return 7;
  if (strcmp(key, "kind") == 0)
    return 8;
  if (strcmp(key, "ref") == 0)
    return 10;
  return 0;
}

static int proc_sortable_key(const char *key) {
  static const char *keys[] = {
    "pid", "ppid", "user", "pr", "ni", "virt_bytes", "rss_bytes",
    "shr_bytes", "comm", "state", "cpu_pct", "mem_pct", "time", "threads",
    "profile", "context", "kind", "ref",
  };
  size_t i;

  if (!key)
    return 0;
  for (i = 0; i < sizeof(keys) / sizeof(keys[0]); i++) {
    if (strcmp(key, keys[i]) == 0)
      return 1;
  }
  return 0;
}

/* Display-only home shortening for the top COMMAND column: replace HOME
 * path prefixes at argument/path boundaries with "~" so commands read like
 * "~/bin/tool --config=~/cfg" without mutating the service cmdline payload,
 * sorting, filtering or redaction. */
void host_processes_shorten_home_command(const char *raw, char *out,
                                         size_t cap) {
  const char *home = getenv("HOME");
  size_t hl = 0;
  size_t used = 0;
  const char *p;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!raw)
    return;
  if (home && home[0] == '/') {
    hl = strlen(home);
    while (hl > 1 && home[hl - 1] == '/')
      hl--;
  }
  for (p = raw; *p && used + 1 < cap;) {
    int boundary = p == raw || p[-1] == ' ' || p[-1] == '\t' ||
                   p[-1] == '=' || p[-1] == ':' || p[-1] == ',' ||
                   p[-1] == ';';
    if (hl > 0 && boundary && strncmp(p, home, hl) == 0) {
      char next = p[hl];
      int terminator = next == '\0' || next == '/' || next == ' ' ||
                       next == '\t' || next == '=' || next == ':' ||
                       next == ',' || next == ';' || next == '"' ||
                       next == '\'' || next == ')' || next == ']';
      if (terminator) {
        out[used++] = '~';
        p += hl;
        continue;
      }
    }
    out[used++] = *p++;
  }
  out[used] = '\0';
}

static void proc_row_command(const ServiceProcesses *p,
                             const ServiceProcessRow *r, char *out,
                             size_t cap) {
  const char *mode = p && p->command_mode ? p->command_mode : "full";
  const char *cmd = r && r->comm ? r->comm : "";

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (r && strcmp(mode, "comm") != 0 && r->cmdline && r->cmdline[0]) {
    host_processes_shorten_home_command(r->cmdline, out, cap);
    return;
  }
  snprintf(out, cap, "%s", cmd);
}

#define PROC_TREE_INDENT_MAX_DEPTH 32

static int proc_row_tree_indent_cols(const ServiceProcessRow *r) {
  int depth = r && r->depth > 0 ? r->depth : 0;

  if (depth > PROC_TREE_INDENT_MAX_DEPTH)
    depth = PROC_TREE_INDENT_MAX_DEPTH;
  return depth * 2;
}

static void proc_row_command_indented(const ServiceProcesses *p,
                                      const ServiceProcessRow *r, char *out,
                                      size_t cap) {
  int indent = proc_row_tree_indent_cols(r);
  int i;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!r)
    return;
  if ((size_t)indent >= cap)
    indent = (int)cap - 1;
  for (i = 0; i < indent; i++)
    out[i] = ' ';
  out[indent] = '\0';
  proc_row_command(p, r, out + indent, cap - (size_t)indent);
}

static int proc_layout_total_cols(int ncols, const int *widths) {
  int total = 0;
  int i;

  for (i = 0; i < ncols; i++)
    total += widths[i];
  if (ncols > 1)
    total += ncols - 1; /* one space separator between columns */
  return total;
}

/* Build effective column list + natural widths. COMMAND is always displayed
 * last and sized to the longest visible command (bounded by the service
 * cmdline cap); horizontal scrolling exposes overflow. */
static int proc_make_layout(const Host *h, const ServiceProcesses *p,
                            ProcCol *cols, int *widths, int max_cols) {
  int n = 0;
  int i;
  int comm_idx = -1;
  ProcCol comm_col;
  int has_comm = 0;

  if (p && p->n_columns > 0) {
    for (i = 0; i < p->n_columns && n < max_cols; i++) {
      const ServiceProcessColumn *c = &p->columns[i];

      if (!c->key || !c->key[0])
        continue;
      if (proc_col_hidden(h, c->key))
        continue;
      if (strcmp(c->key, "comm") == 0) {
        comm_col.key = c->key;
        comm_col.title = c->title && c->title[0] ? c->title : c->key;
        comm_col.align_right = c->align && strcmp(c->align, "right") == 0;
        has_comm = 1;
        continue;
      }
      cols[n].key = c->key;
      cols[n].title = c->title && c->title[0] ? c->title : c->key;
      cols[n].align_right = c->align && strcmp(c->align, "right") == 0;
      n++;
    }
  }
  else {
    for (i = 0; i < 16 && n < max_cols; i++) {
      if (strcmp(proc_default_cols[i].key, "comm") == 0) {
        if (proc_col_hidden(h, "comm"))
          continue;
        comm_col = proc_default_cols[i];
        has_comm = 1;
        continue;
      }
      if (proc_col_hidden(h, proc_default_cols[i].key))
        continue;
      cols[n++] = proc_default_cols[i];
    }
  }
  if (has_comm && n < max_cols)
    cols[n++] = comm_col;
  for (i = 0; i < n; i++) {
    int w = proc_col_fixed_width(cols[i].key);

    widths[i] = w;
    if (w == 0)
      comm_idx = i;
  }
  if (comm_idx >= 0) {
    int comm_w = proc_display_width(cols[comm_idx].title);
    int r;

    if (p && p->sort_key && strcmp(p->sort_key, cols[comm_idx].key) == 0)
      comm_w++; /* active sort direction marker */
    if (comm_w < 1)
      comm_w = 1;
    for (r = 0; p && r < p->n_rows; r++) {
      char cmd[512];

      proc_row_command(p, &p->rows[r], cmd, sizeof(cmd));
      {
        int w = proc_display_width(cmd) +
                proc_row_tree_indent_cols(&p->rows[r]);

        if (w > comm_w)
          comm_w = w;
      }
    }
    widths[comm_idx] = comm_w;
  }
  return n;
}

int host_processes_content_cols(const Host *h, const ServiceViewEntry *e) {
  ProcCol cols[16];
  int widths[16];
  int ncols;

  if (!e || !e->has_processes)
    return 0;
  ncols = proc_make_layout(h, &e->processes, cols, widths, 16);
  return proc_layout_total_cols(ncols, widths);
}

/* ---------- rendering ---------- */

static void proc_fmt_mib(long long bytes, char *out, size_t cap) {
  double v = bytes > 0 ? (double)bytes / (1024.0 * 1024.0) : 0.0;

  if (out && cap > 0)
    snprintf(out, cap, "%.1f", v);
}

static void proc_fmt_uptime(double seconds, char *out, size_t cap) {
  long long s = seconds > 0 ? (long long)seconds : 0;
  long long days = s / 86400;
  long long rem = s % 86400;
  long long hh = rem / 3600;
  long long mm = (rem % 3600) / 60;
  long long ss = rem % 60;

  if (!out || cap == 0)
    return;
  if (days > 0)
    snprintf(out, cap, "%lld day%s, %2lld:%02lld", days, days == 1 ? "" : "s",
             hh, mm);
  else if (hh > 0)
    snprintf(out, cap, "%lld:%02lld:%02lld", hh, mm, ss);
  else
    snprintf(out, cap, "%lld:%02lld", mm, ss);
}

static void proc_summary_clock(const ServiceProcesses *p, char *out,
                               size_t cap) {
  long long ms = 0;
  long long sec;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (p->clock_time && p->clock_time[0]) {
    snprintf(out, cap, "%s", p->clock_time);
    return;
  }
  ms = p->sampled_at > 0 ? p->sampled_at : 0;
  sec = (ms / 1000) % 86400;
  snprintf(out, cap, "%02lld:%02lld:%02lld", sec / 3600, (sec / 60) % 60,
           sec % 60);
}

static int proc_show_per_cpu(const ServiceProcesses *p) {
  return !p || p->show_per_cpu ? 1 : 0;
}

static int proc_show_mem_lines(const ServiceProcesses *p) {
  return !p || p->show_mem_lines ? 1 : 0;
}

static int proc_summary_cpu_lines(const ServiceProcesses *p) {
  if (p && proc_show_per_cpu(p) && p->n_per_cpu > 0)
    return p->n_per_cpu;
  return 1;
}

static int proc_summary_rows(const ServiceProcesses *p) {
  int rows = 3 + proc_summary_cpu_lines(p); /* title, Tasks, CPU, state */

  if (proc_show_mem_lines(p))
    rows += 2;
  return rows;
}

int host_processes_header_rows(const ServiceProcesses *p) {
  return proc_summary_rows(p) + 1;
}

int host_processes_table_rows(const ServiceProcesses *p, int content_rows) {
  int rows = content_rows - host_processes_header_rows(p);

  return rows > 0 ? rows : 1;
}

int host_processes_table_y0(const ServiceProcesses *p, int content_y0,
                            int line_h) {
  int header = host_processes_header_rows(p);

  if (header < 0)
    header = 0;
  return content_y0 + header * line_h;
}

static void proc_summary_title(const ServiceProcesses *p, char *out,
                               size_t cap) {
  char clock[32], up[64];
  int users;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!p || !p->available) {
    snprintf(out, cap, "processes unavailable (%s)",
             p && p->reason && p->reason[0] ? p->reason : "capability_denied");
    return;
  }
  proc_summary_clock(p, clock, sizeof(clock));
  proc_fmt_uptime(p->uptime_seconds, up, sizeof(up));
  users = p->users;
  {
    int n = snprintf(out, cap,
                     "top - %s up %s, %d %s, load average: %.2f, %.2f, %.2f",
                     clock, up, users, users == 1 ? "user" : "users",
                     p->loadavg[0], p->loadavg[1], p->loadavg[2]);

    if (p->paused && n > 0 && (size_t)n < cap)
      snprintf(out + n, cap - (size_t)n, " STOPPED");
  }
}

static void proc_summary_line_at(const ServiceProcesses *p, int line,
                                 char *out, size_t cap) {
  int ncpu = proc_summary_cpu_lines(p);

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!p || !p->available) {
    if (line == 0)
      proc_summary_title(p, out, cap);
    return;
  }
  if (line == 0) {
    proc_summary_title(p, out, cap);
  }
  else if (line == 1) {
    snprintf(out, cap,
             "Tasks: %d total, %d running, %d sleeping, %d stopped, %d zombie",
             p->tasks_total, p->tasks_running, p->tasks_sleeping,
             p->tasks_stopped, p->tasks_zombie);
  }
  else if (line >= 2 && line < 2 + ncpu) {
    int idx = line - 2;

    if (proc_show_per_cpu(p) && p->n_per_cpu > 0 && idx < p->n_per_cpu) {
      const ServiceProcessCpu *c = &p->per_cpu[idx];

      snprintf(out, cap,
               "%%Cpu%d : %5.1f us, %5.1f sy, %5.1f ni, %5.1f id, %5.1f wa, "
               "%5.1f hi, %5.1f si, %5.1f st",
               c->index, c->user_pct, c->system_pct, c->nice_pct,
               c->idle_pct, c->iowait_pct, c->irq_pct, c->softirq_pct,
               c->steal_pct);
    }
    else {
      snprintf(out, cap,
               "%%Cpu(s): %5.1f us, %5.1f sy, %5.1f ni, %5.1f id, %5.1f wa, "
               "%5.1f hi, %5.1f si, %5.1f st",
               p->cpu_user_pct, p->cpu_system_pct, p->cpu_nice_pct,
               p->cpu_idle_pct, p->cpu_iowait_pct, p->cpu_irq_pct,
               p->cpu_softirq_pct, p->cpu_steal_pct);
    }
  }
  else if (proc_show_mem_lines(p) && line == 2 + ncpu) {
    char tot[32], fre[32], used[32], bc[32];
    long long buffcache = p->mem_buff_cache_bytes;

    if (buffcache == 0)
      buffcache = p->mem_buffers_bytes + p->mem_cached_bytes;
    proc_fmt_mib(p->mem_total_bytes, tot, sizeof(tot));
    proc_fmt_mib(p->mem_free_bytes, fre, sizeof(fre));
    proc_fmt_mib(p->mem_used_bytes, used, sizeof(used));
    proc_fmt_mib(buffcache, bc, sizeof(bc));
    snprintf(out, cap,
             "MiB Mem : %7s total, %7s free, %7s used, %7s buff/cache",
             tot, fre, used, bc);
  }
  else if (proc_show_mem_lines(p) && line == 3 + ncpu) {
    char tot[32], fre[32], used[32], avail[32];

    proc_fmt_mib(p->swap_total_bytes, tot, sizeof(tot));
    proc_fmt_mib(p->swap_free_bytes, fre, sizeof(fre));
    proc_fmt_mib(p->swap_used_bytes, used, sizeof(used));
    proc_fmt_mib(p->mem_available_bytes, avail, sizeof(avail));
    snprintf(out, cap,
             "MiB Swap: %7s total, %7s free, %7s used. %7s avail Mem",
             tot, fre, used, avail);
  }
  else if (line == 2 + ncpu + (proc_show_mem_lines(p) ? 2 : 0)) {
    const char *state = p->summary_state && p->summary_state[0]
                            ? p->summary_state
                            : "pending";
    size_t used;

    snprintf(out, cap, "state %s", state);
    used = strlen(out);
    if (p->error && p->error[0])
      snprintf(out + used, cap > used ? cap - used : 0, " err %s", p->error);
    used = strlen(out);
    if (p->has_attribution)
      snprintf(out + used, cap > used ? cap - used : 0,
               " | trich S%d H%d C%d A%d O%d", p->attr_service, p->attr_host,
               p->attr_container, p->attr_agent, p->attr_other);
  }
}

/* Highlight key summary figures (1-minute load average, total MiB memory and
 * total available memory) without changing the summary text contract. Returns
 * byte offsets into sline; the summary strings are plain ASCII. */
static int proc_summary_highlight_range(const ServiceProcesses *p, int line,
                                        const char *sline, int *out_start,
                                        int *out_end) {
  int start = -1, end = -1;
  int ncpu;

  if (!p || !p->available || !sline || !out_start || !out_end)
    return 0;
  ncpu = proc_summary_cpu_lines(p);
  if (line == 0) {
    const char *key = "load average: ";
    const char *v = strstr(sline, key);
    const char *e;

    if (v) {
      v += strlen(key);
      while (*v == ' ')
        v++;
      e = strchr(v, ',');
      if (e && e > v) {
        start = (int)(v - sline);
        end = (int)(e - sline);
      }
    }
  }
  else if (proc_show_mem_lines(p) && line == 2 + ncpu) {
    const char *key = "MiB Mem : ";
    const char *v = strstr(sline, key);
    const char *e;

    if (v) {
      v += strlen(key);
      while (*v == ' ')
        v++;
      e = v;
      while (*e && *e != ' ')
        e++;
      if (e > v) {
        start = (int)(v - sline);
        end = (int)(e - sline);
      }
    }
  }
  else if (proc_show_mem_lines(p) && line == 3 + ncpu) {
    const char *mark = strstr(sline, " avail Mem");

    if (mark) {
      const char *st = mark;
      const char *e = mark;

      while (st > sline && st[-1] != ' ')
        st--;
      if (e > st) {
        start = (int)(st - sline);
        end = (int)(e - sline);
      }
    }
  }
  if (start < 0 || end <= start)
    return 0;
  *out_start = start;
  *out_end = end;
  return 1;
}

typedef struct {
  int start;
  int end;
} ProcSummarySpan;

static int proc_summary_spans(const ServiceProcesses *p, int line,
                              const char *sline, ProcSummarySpan *spans,
                              int max_spans) {
  int hs = -1, he = -1;
  int n = 0;

  if (max_spans <= 0)
    return 0;
  if (proc_summary_highlight_range(p, line, sline, &hs, &he) &&
      he > hs && n < max_spans) {
    spans[n].start = hs;
    spans[n].end = he;
    n++;
  }
  if (line == 0 && p && p->paused) {
    const char *mark = strstr(sline, "STOPPED");

    if (mark) {
      int start = (int)(mark - sline);
      int end = start + 7;

      if (end > start && end <= (int)strlen(sline) &&
          (n == 0 || start >= spans[n - 1].end)) {
        if (n < max_spans) {
          spans[n].start = start;
          spans[n].end = end;
          n++;
        }
      }
    }
  }
  return n;
}

static void proc_draw_summary_line(Host *h, ShmBuffer *b, const HostPalette *pal,
                                   const ServiceProcesses *p, int line,
                                   const char *sline, int text_x0,
                                   int text_x1, int row_top,
                                   int clip_bottom, HostColor base) {
  ProcSummarySpan spans[3];
  int nspans = proc_summary_spans(p, line, sline, spans, 3);
  double baseline = (double)row_top + (double)h->ascent_px;
  size_t len = strlen(sline);
  size_t pos = 0;
  double x = (double)text_x0;
  int i;

  for (i = 0; i < nspans; i++) {
    int s = spans[i].start;
    int e = spans[i].end;

    if (s < (int)pos || e > (int)len)
      continue;
    if (s > (int)pos) {
      draw_text_run(h, b, sline + pos, (size_t)s - pos, x, baseline, text_x0,
                    row_top, text_x1, clip_bottom, base, 0);
      x += (double)display_width_segment(sline + pos, (size_t)s - pos, NULL) *
           h->cell_w;
    }
    /* Emphasise key figures and the STOPPED indicator with faux-bold theme
     * emphasis text, not the syntax keyword accent (which is warning-red in
     * modern/gruvbox/etc). */
    draw_text_run_scaled(h, b, sline + s, (size_t)(e - s), x, baseline, 1.0, 1,
                         text_x0, row_top, text_x1, clip_bottom,
                         pal->text_emph);
    x += (double)display_width_segment(sline + s, (size_t)(e - s), NULL) *
         h->cell_w;
    pos = (size_t)e;
  }
  if (pos < len)
    draw_text_run(h, b, sline + pos, len - pos, x, baseline, text_x0, row_top,
                  text_x1, clip_bottom, base, 0);
}

static void proc_fmt_time_ticks(long long ticks, int user_hz, char *out,
                               size_t cap) {
  long long hz = user_hz > 0 ? user_hz : 100;
  long long cs;
  long long minutes;
  long long seconds;
  long long hundredths;

  if (!out || cap == 0)
    return;
  if (ticks < 0)
    ticks = 0;
  cs = (ticks * 100) / hz;
  minutes = cs / 6000;
  seconds = (cs % 6000) / 100;
  hundredths = cs % 100;
  snprintf(out, cap, "%lld:%02lld.%02lld", minutes, seconds, hundredths);
}

static void proc_cell_value(const Host *h, const ServiceProcesses *p,
                            const ServiceProcessRow *r, const char *key, char *out,
                            size_t cap) {
  int raw_units = h && h->top_units_bytes;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!r || !key)
    return;
  if (strcmp(key, "pid") == 0)
    snprintf(out, cap, "%d", r->pid);
  else if (strcmp(key, "ppid") == 0)
    snprintf(out, cap, "%d", r->ppid);
  else if (strcmp(key, "user") == 0)
    snprintf(out, cap, "%s", r->user ? r->user : "");
  else if (strcmp(key, "pr") == 0)
    snprintf(out, cap, "%d", r->pr);
  else if (strcmp(key, "ni") == 0)
    snprintf(out, cap, "%d", r->ni);
  else if (strcmp(key, "virt_bytes") == 0) {
    if (raw_units)
      snprintf(out, cap, "%lldB", r->virt_bytes);
    else
      proc_fmt_bytes(r->virt_bytes, out, cap);
  }
  else if (strcmp(key, "rss_bytes") == 0) {
    if (raw_units)
      snprintf(out, cap, "%lldB", r->rss_bytes);
    else
      proc_fmt_bytes(r->rss_bytes, out, cap);
  }
  else if (strcmp(key, "shr_bytes") == 0) {
    if (raw_units)
      snprintf(out, cap, "%lldB", r->shr_bytes);
    else
      proc_fmt_bytes(r->shr_bytes, out, cap);
  }
  else if (strcmp(key, "comm") == 0)
    proc_row_command_indented(p, r, out, cap);
  else if (strcmp(key, "state") == 0)
    snprintf(out, cap, "%s", r->state ? r->state : "");
  else if (strcmp(key, "cpu_pct") == 0)
    snprintf(out, cap, "%.0f", r->cpu_pct_ready ? r->cpu_pct : 0.0);
  else if (strcmp(key, "mem_pct") == 0)
    snprintf(out, cap, "%.2f", r->mem_pct);
  else if (strcmp(key, "time") == 0)
    proc_fmt_time_ticks(r->time_ticks, p ? p->user_hz : 100, out, cap);
  else if (strcmp(key, "threads") == 0)
    snprintf(out, cap, "%d", r->threads);
  else if (strcmp(key, "profile") == 0)
    snprintf(out, cap, "%s", r->trich_profile ? r->trich_profile : "");
  else if (strcmp(key, "context") == 0)
    snprintf(out, cap, "%s", r->trich_context ? r->trich_context : "");
  else if (strcmp(key, "kind") == 0)
    snprintf(out, cap, "%s",
             r->trich_kind && r->trich_kind[0] ? r->trich_kind : "other");
  else if (strcmp(key, "ref") == 0) {
    const char *ref = r->trich_session && r->trich_session[0]
                          ? r->trich_session
                          : (r->trich_container ? r->trich_container : "");

    snprintf(out, cap, "%s", ref);
  }
}

/* ---------- todo 063 detail/log overlays and safe action helpers ---------- */

static void proc_log_token(const char *src, char *out, size_t cap) {
  size_t n = 0;
  size_t i;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!src)
    return;
  for (i = 0; src[i] && n + 1 < cap; i++) {
    unsigned char c = (unsigned char)src[i];

    if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
        (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' ||
        c == ':')
      out[n++] = (char)c;
  }
  out[n] = '\0';
}

/* Strip controls and bound one display/copy line (secret-free detail text is
 * built only from bounded detail payload fields; never cmdline/environ). */
static void proc_display_line(const char *raw, char *out, size_t cap) {
  size_t n = 0;
  size_t i;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!raw)
    return;
  for (i = 0; raw[i] && n + 1 < cap; i++) {
    unsigned char c = (unsigned char)raw[i];

    if (c < 0x20 || c == 0x7f)
      c = ' ';
    out[n++] = (char)c;
  }
  out[n] = '\0';
}

static const ServiceProcessRow *proc_selected_row(const ServiceViewEntry *ae,
                                                  int *out_index) {
  const ServiceProcesses *pr;
  const char *want;
  int i;

  if (out_index)
    *out_index = -1;
  if (!ae || !ae->has_processes)
    return NULL;
  pr = &ae->processes;
  want = pr->has_selection && pr->selection_row_id &&
                 pr->selection_row_id[0]
             ? pr->selection_row_id
             : (pr->cursor_row_id ? pr->cursor_row_id : "");
  if (want && want[0]) {
    for (i = 0; i < pr->n_rows; i++) {
      if (pr->rows[i].id && strcmp(pr->rows[i].id, want) == 0) {
        if (out_index)
          *out_index = i;
        return &pr->rows[i];
      }
    }
    return NULL;
  }
  if (pr->n_rows > 0 && pr->cursor_row >= pr->row_start) {
    int idx = pr->cursor_row - pr->row_start;

    if (idx >= 0 && idx < pr->n_rows) {
      if (out_index)
        *out_index = idx;
      return &pr->rows[idx];
    }
  }
  return NULL;
}

static int proc_row_out_of_scope(const Host *h, const ServiceProcessRow *r) {
  const ServiceView *v;

  if (!h || !h->svc || !r)
    return 0;
  v = service_client_view(h->svc);
  if (r->trich_context && r->trich_context[0] && v && v->context_id &&
      v->context_id[0] && strcmp(r->trich_context, v->context_id) != 0)
    return 1;
  return 0;
}

static void proc_row_attr(const ServiceProcessRow *r, char *kind,
                          size_t kcap, char *profile, size_t pcap,
                          char *context, size_t ccap) {
  proc_log_token(r && r->trich_kind ? r->trich_kind : "other", kind, kcap);
  proc_log_token(r && r->trich_profile ? r->trich_profile : "", profile, pcap);
  proc_log_token(r && r->trich_context ? r->trich_context : "", context, ccap);
  if (!kind[0])
    snprintf(kind, kcap, "%s", "other");
}

static void proc_action_log_fields(Host *h, const char *action,
                                   const char *result, int ok, int response_ok,
                                   const char *code, const char *decision,
                                   const char *reason, const char *source,
                                   const char *kind, const char *profile,
                                   const char *context, int no_mutation) {
  char kbuf[32], pbuf[72], cbuf[72];

  proc_log_token(kind, kbuf, sizeof(kbuf));
  proc_log_token(profile, pbuf, sizeof(pbuf));
  proc_log_token(context, cbuf, sizeof(cbuf));
  printf("info host_processes_action action=%s result=%s ok=%d response_ok=%d "
         "code=%s decision=%s reason=%s source=%s actor=window kind=%s "
         "profile=%s context=%s no_mutation=%d\n",
         action ? action : "", result ? result : "", ok ? 1 : 0,
         response_ok ? 1 : 0, code ? code : "", decision ? decision : "",
         reason ? reason : "", source && source[0] ? source : "window",
         kbuf, pbuf, cbuf, no_mutation ? 1 : 0);
  fflush(stdout);
  (void)h;
}

static void proc_action_log_row(Host *h, const char *action,
                                const char *result, int ok, int response_ok,
                                const char *code, const char *decision,
                                const char *reason, const char *source,
                                const ServiceProcessRow *r, int no_mutation) {
  char kind[32], profile[72], context[72];

  proc_row_attr(r, kind, sizeof(kind), profile, sizeof(profile), context,
                sizeof(context));
  proc_action_log_fields(h, action, result, ok, response_ok, code, decision,
                         reason, source, kind, profile, context, no_mutation);
}

static int proc_action_denied_scope(Host *h, const char *action,
                                    const ServiceProcessRow *r,
                                    const char *source) {
  proc_action_log_row(h, action, "denied", 0, 0, "action_out_of_scope",
                      "denied", "other_instance", source, r, 1);
  host_yell(h, "top actions",
            "Action unavailable: target belongs to another context");
  return 0;
}

static int proc_action_requires_cap(Host *h, const char *action,
                                    const char *source) {
  if (!h || !h->svc || !host_processes_actions_granted(h)) {
    proc_action_log_fields(h, action, "denied", 0, 0, "capability_denied",
                           "denied", "missing_action_capability", source, "",
                           "", "", 1);
    host_yell(h, "top actions",
              "Process actions are unavailable for this window");
    return 0;
  }
  return 1;
}

/* Build bounded detail lines (also used for clipboard copy detail). */
static int proc_detail_build_lines(const ServiceViewEntry *ae,
                                   char lines[][HOST_PROCESS_DETAIL_LINE_CAP],
                                   int max_lines) {
  const ServiceProcesses *pr;
  const ServiceProcessDetail *d;
  const ServiceProcessRow *row;
  int n = 0;
  char buf[HOST_PROCESS_DETAIL_LINE_CAP];

  if (!ae || !ae->has_processes || !lines || max_lines < 1)
    return 0;
  pr = &ae->processes;
  row = proc_selected_row(ae, NULL);
  d = &pr->detail;
  if (!row || !d->present) {
    proc_display_line("Process detail unavailable (selected row vanished)",
                      lines[n], HOST_PROCESS_DETAIL_LINE_CAP);
    return 1;
  }
  if (d->row_id && row->id && strcmp(d->row_id, row->id) != 0) {
    proc_display_line("Process detail unavailable (stale selection)",
                      lines[n], HOST_PROCESS_DETAIL_LINE_CAP);
    return 1;
  }
#define PROC_DETAIL_LINE(fmt, ...)                                             \
  do {                                                                         \
    if (n < max_lines) {                                                       \
      snprintf(buf, sizeof(buf), fmt, ##__VA_ARGS__);                          \
      proc_display_line(buf, lines[n], HOST_PROCESS_DETAIL_LINE_CAP);           \
      n++;                                                                     \
    }                                                                          \
  } while (0)
  PROC_DETAIL_LINE("Process detail: pid %d %s", d->pid, d->comm ? d->comm : "");
  PROC_DETAIL_LINE("PID      %d", d->pid);
  PROC_DETAIL_LINE("PPID     %d", d->ppid);
  PROC_DETAIL_LINE("COMMAND  %s", d->comm ? d->comm : "");
  PROC_DETAIL_LINE("STATE    %s", d->state ? d->state : "");
  PROC_DETAIL_LINE("THREADS  %d", d->threads);
  PROC_DETAIL_LINE("CPU%%     %.2f%s", d->cpu_pct_ready ? d->cpu_pct : 0.0,
                   d->cpu_pct_ready ? "" : " (first sample)");
  {
    char rss[32];

    proc_fmt_bytes(d->rss_bytes, rss, sizeof(rss));
    PROC_DETAIL_LINE("RSS      %s (%lld bytes)", rss, d->rss_bytes);
  }
  PROC_DETAIL_LINE("MEM%%     %.2f", d->mem_pct);
  PROC_DETAIL_LINE("START    %lld ticks", d->starttime);
  PROC_DETAIL_LINE("AGE      %.2fs", d->age_seconds);
  {
    const char *k = d->trich_kind && d->trich_kind[0] ? d->trich_kind : "other";
    const char *prof = d->trich_profile ? d->trich_profile : "";
    const char *ctx = d->trich_context ? d->trich_context : "";
    const char *cont = d->trich_container ? d->trich_container : "";
    const char *sess = d->trich_session ? d->trich_session : "";

    PROC_DETAIL_LINE("KIND     %s", k);
    if (prof[0])
      PROC_DETAIL_LINE("PROFILE  %s", prof);
    if (ctx[0])
      PROC_DETAIL_LINE("CONTEXT  %s", ctx);
    if (cont[0])
      PROC_DETAIL_LINE("CONTAINER %s", cont);
    if (sess[0])
      PROC_DETAIL_LINE("SESSION  %s", sess);
  }
  PROC_DETAIL_LINE("CHILDREN %d%s", d->n_children,
                   d->children_truncated ? " (more not shown)" : "");
  {
    int i;

    for (i = 0; i < d->n_children && n < max_lines; i++) {
      const ServiceProcessDetailChild *c = &d->children[i];

      PROC_DETAIL_LINE("  %d %s %s", c->pid, c->comm ? c->comm : "",
                       c->state ? c->state : "");
    }
  }
  if (d->children_truncated && n < max_lines)
    PROC_DETAIL_LINE("  ... children truncated");
  if (d->n_children == 0)
    PROC_DETAIL_LINE("  (none)");
#undef PROC_DETAIL_LINE
  return n;
}

static int proc_detail_visible_rows(int content_rows) {
  return content_rows > 0 ? content_rows : 1;
}

static int proc_detail_clamp_scroll(Host *h, const ServiceViewEntry *ae,
                                    int content_rows) {
  char lines[HOST_PROCESS_DETAIL_MAX_LINES][HOST_PROCESS_DETAIL_LINE_CAP];
  int n = proc_detail_build_lines(ae, lines, HOST_PROCESS_DETAIL_MAX_LINES);
  int rows = proc_detail_visible_rows(content_rows);
  int max_scroll = n > rows ? n - rows : 0;
  int scroll = h ? h->proc_detail_scroll : 0;

  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  if (h)
    h->proc_detail_scroll = scroll;
  return n;
}

static int proc_log_visible_rows(int content_rows) {
  return content_rows > 0 ? content_rows : 1;
}

static void proc_log_clamp_scroll(Host *h, int content_rows) {
  int rows;
  int max_scroll;

  if (!h)
    return;
  rows = proc_log_visible_rows(content_rows);
  max_scroll = h->proc_log_n_lines > rows ? h->proc_log_n_lines - rows : 0;
  if (h->proc_log_scroll < 0)
    h->proc_log_scroll = 0;
  if (h->proc_log_scroll > max_scroll)
    h->proc_log_scroll = max_scroll;
}

static int proc_ci_prefix(const char *s, const char *prefix) {
  size_t n = strlen(prefix);
  size_t i;

  if (!s || !prefix)
    return 0;
  for (i = 0; i < n; i++) {
    unsigned char a = (unsigned char)s[i];
    unsigned char b = (unsigned char)prefix[i];

    if (!a)
      return 0;
    if (tolower(a) != tolower(b))
      return 0;
  }
  return 1;
}

/* Redact common credential markers and control chars in bounded log lines
 * before they enter the ephemeral window buffer (never logged/persisted). */
static void proc_log_redact_line(const char *raw, char *out, size_t cap) {
  static const char *markers[] = {
    "host-token", "session_token", "private_key", "password", "passwd",
    "credential", "api_key", "apikey", "secret", "token", "bearer",
    "cookie", "auth",
  };
  char tmp[HOST_PROCESS_LOG_LINE_CAP * 2];
  size_t t = 0;
  size_t n = 0;
  size_t i;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!raw)
    return;
  for (i = 0; raw[i] && t + 1 < sizeof(tmp); i++) {
    unsigned char c = (unsigned char)raw[i];

    if (c == '\t' || c == '\r' || c == '\n')
      c = ' ';
    if (c < 0x20 || c == 0x7f)
      continue;
    tmp[t++] = (char)c;
  }
  tmp[t] = '\0';
  i = 0;
  while (tmp[i] && n + 1 < cap) {
    int matched = 0;
    size_t m;

    if (i == 0 || tmp[i - 1] == ' ' || tmp[i - 1] == '=' ||
        tmp[i - 1] == ':' || tmp[i - 1] == '(' || tmp[i - 1] == '[') {
      for (m = 0; m < sizeof(markers) / sizeof(markers[0]); m++) {
        size_t ml = strlen(markers[m]);

        if (proc_ci_prefix(tmp + i, markers[m])) {
          size_t j;

          for (j = 0; j < ml && n + 1 < cap; j++)
            out[n++] = tmp[i + j];
          i += ml;
          while (tmp[i] == '=' || tmp[i] == ':')
            i++;
          while (tmp[i] == ' ')
            i++;
          {
            const char *red = "<redacted>";
            size_t rl = strlen(red);
            size_t k;

            for (k = 0; k < rl && n + 1 < cap; k++)
              out[n++] = red[k];
          }
          while (tmp[i] && tmp[i] != ' ' && tmp[i] != ',' && tmp[i] != ';' &&
                 tmp[i] != ')' && tmp[i] != ']')
            i++;
          matched = 1;
          break;
        }
      }
    }
    if (!matched)
      out[n++] = tmp[i++];
  }
  out[n] = '\0';
}

static int proc_log_append(Host *h, const char *raw) {
  int slot;
  char red[HOST_PROCESS_LOG_LINE_CAP];

  if (!h || h->proc_log_n_lines >= HOST_PROCESS_LOG_MAX_LINES)
    return 0;
  slot = h->proc_log_n_lines++;
  proc_log_redact_line(raw ? raw : "", red, sizeof(red));
  snprintf(h->proc_log_lines[slot], HOST_PROCESS_LOG_LINE_CAP, "%s", red);
  return 1;
}

static void proc_log_read_file(Host *h, const char *path, const char *label) {
  int fd;
  struct stat st;
  char *buf = NULL;
  ssize_t got = 0;
  size_t len = 0;
  size_t start = 0;
  size_t i = 0;
  char header[96];

  snprintf(header, sizeof(header), "== %s ==", label ? label : "log");
  proc_log_append(h, header);
  if (!path || !path[0]) {
    proc_log_append(h, "(unavailable)");
    return;
  }
  fd = open(path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC, 0);
  if (fd < 0) {
    proc_log_append(h, "(unavailable)");
    return;
  }
  if (fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)) {
    close(fd);
    proc_log_append(h, "(unavailable)");
    return;
  }
  if (st.st_size > 0) {
    off_t off = st.st_size > HOST_PROCESS_LOG_READ_BYTES
                    ? st.st_size - HOST_PROCESS_LOG_READ_BYTES
                    : 0;

    len = (size_t)(st.st_size - off);
    if (len > HOST_PROCESS_LOG_READ_BYTES)
      len = HOST_PROCESS_LOG_READ_BYTES;
    buf = malloc(len + 1);
    if (buf) {
      got = pread(fd, buf, len, off);
      if (got < 0)
        got = 0;
      buf[got] = '\0';
      len = (size_t)got;
    }
  }
  close(fd);
  if (!buf || len == 0) {
    proc_log_append(h, "(empty)");
    free(buf);
    return;
  }
  if (st.st_size > (off_t)len)
    start = (size_t)(st.st_size - (off_t)len);
  if (start > 0) {
    /* Skip the first partial line when reading a bounded tail. */
    while (i < len && buf[i] != '\n')
      i++;
    if (i < len)
      i++;
  }
  else
    i = 0;
  while (i < len) {
    size_t line_start = i;

    while (i < len && buf[i] != '\n')
      i++;
    if (i > line_start) {
      char line[HOST_PROCESS_LOG_LINE_CAP * 2];

      size_t ll = i - line_start;

      if (ll >= sizeof(line))
        ll = sizeof(line) - 1;
      memcpy(line, buf + line_start, ll);
      line[ll] = '\0';
      if (line[ll - 1] == '\r')
        line[ll - 1] = '\0';
      proc_log_append(h, line);
    }
    if (i < len && buf[i] == '\n')
      i++;
  }
  free(buf);
}

static void proc_log_open_ui(Host *h, const char *source) {
  char dir[1024];
  char path[1200];
  const char *sock;

  if (!h || !h->svc)
    return;
  h->proc_log_n_lines = 0;
  h->proc_log_scroll = 0;
  sock = h->opt.socket_path ? h->opt.socket_path : "";
  dir[0] = '\0';
  if (sock[0]) {
    const char *slash = strrchr(sock, '/');

    if (slash && slash != sock) {
      size_t n = (size_t)(slash - sock);

      if (n >= sizeof(dir))
        n = sizeof(dir) - 1;
      memcpy(dir, sock, n);
      dir[n] = '\0';
    }
  }
  if (dir[0]) {
    snprintf(path, sizeof(path), "%s/service.log", dir);
    proc_log_read_file(h, path, "service.log");
    snprintf(path, sizeof(path), "%s/host.log", dir);
    proc_log_read_file(h, path, "host.log");
  }
  else {
    proc_log_append(h, "== service.log ==");
    proc_log_append(h, "(unavailable)");
    proc_log_append(h, "== host.log ==");
    proc_log_append(h, "(unavailable)");
  }
  h->proc_log_open = 1;
  h->proc_detail_open = 0;
  h->redraw_needed = 1;
  printf("info host_processes_overlay action=open-log source=%s lines=%d "
         "bounded=1\n", source && source[0] ? source : "window",
         h->proc_log_n_lines);
  fflush(stdout);
}

void host_processes_draw_pane(Host *h, ShmBuffer *b,
                              const ServiceViewEntry *ae,
                              const ServicePane *p, int x0, int y0, int x1,
                              int y1, int content_y0, int content_rows,
                              int text_x0, int text_x1, int scroll_x,
                              int focused) {
  const HostPalette *pal;
  const ServiceProcesses *pr;
  ProcCol cols[16];
  int widths[16];
  int ncols;
  int content_bottom;
  int s;
  int r;
  int cursor_row;
  double scroll_pen_x;
  char header[512];
  size_t used;

  (void)y0;
  (void)y1;
  (void)x1;
  (void)focused;
  if (!h || !b || !ae || !ae->has_processes || !p)
    return;
  pal = host_palette(h);
  pr = &ae->processes;
  s = h->scale > 0 ? h->scale : 1;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (scroll_x < 0)
    scroll_x = 0;
  scroll_pen_x = (double)text_x0 - (double)scroll_x * h->cell_w;
  ncols = proc_make_layout(h, pr, cols, widths, 16);
  cursor_row = pr->cursor_row;

  /* Multi-line procps-like summary block: title, Tasks, per-CPU lines,
   * MiB Mem, MiB Swap, compact state/attribution line. */
  {
    int summary_rows = proc_summary_rows(pr);
    int header_rows = summary_rows + 1;
    int i;

    for (i = 0; i < summary_rows; i++) {
      char sline[512];
      int row_top = content_y0 + i * h->line_h;
      int clip_bottom = row_top + h->line_h;

      if (row_top >= content_bottom)
        break;
      if (clip_bottom > content_bottom)
        clip_bottom = content_bottom;
      proc_summary_line_at(pr, i, sline, sizeof(sline));
      if (sline[0] && clip_bottom > row_top)
        proc_draw_summary_line(h, b, pal, pr, i, sline, text_x0, text_x1,
                               row_top, clip_bottom,
                               i == 0 ? pal->text_emph
                                      : (i == summary_rows - 1
                                             ? pal->text_dim
                                             : pal->text_primary));
    }

    /* Sortable column header with active sort direction marker. */
    if (content_rows > summary_rows) {
      int row_top = content_y0 + summary_rows * h->line_h;
      int clip_bottom = row_top + h->line_h;

      if (clip_bottom > content_bottom)
        clip_bottom = content_bottom;
      header[0] = '\0';
      used = 0;
      if (pr->available) {
        for (i = 0; i < ncols; i++) {
          char title[64];
          const char *active = pr->sort_key;

          if (active && strcmp(active, cols[i].key) == 0) {
            snprintf(title, sizeof(title), "%s%s", cols[i].title,
                     pr->sort_dir && strcmp(pr->sort_dir, "asc") == 0 ? "^"
                                                                     : "v");
          }
          else
            snprintf(title, sizeof(title), "%s", cols[i].title);
          proc_append_cell(header, sizeof(header), &used, title, widths[i],
                           cols[i].align_right);
        }
      }
      else
        snprintf(header, sizeof(header), "no process table data");
      while (used > 0 && header[used - 1] == ' ')
        used--;
      header[used] = '\0';
      if (clip_bottom > row_top && text_x1 > text_x0)
        buf_fill_color(b, text_x0, row_top, text_x1, clip_bottom,
                       pal->status_bg);
      if (clip_bottom > row_top)
        draw_text_run(h, b, header, strlen(header), scroll_pen_x,
                      (double)row_top + (double)h->ascent_px, text_x0, row_top,
                      text_x1, clip_bottom,
                      pr->available ? pal->text_emph : pal->text_dim, 0);
    }

    /* Table rows: header rows are not selectable process rows. */
    if (content_rows > header_rows) {
      int max_rows = content_rows - header_rows;

      for (r = 0; r < max_rows; r++) {
        int display_index = r;
        int row_top = content_y0 + (r + header_rows) * h->line_h;
        int clip_bottom = row_top + h->line_h;
        const ServiceProcessRow *prr;

        if (clip_bottom > content_bottom)
          clip_bottom = content_bottom;
        if (clip_bottom <= row_top)
          break;
        if (!pr->available || display_index >= pr->n_rows) {
          if (r == 0 &&
              (!pr->available ||
               (pr->n_rows == 0 && pr->summary_state &&
                strcmp(pr->summary_state, "pending") == 0) ||
               (pr->n_rows == 0 && pr->summary_state &&
                strcmp(pr->summary_state, "error") == 0))) {
            const char *msg = "Waiting for first process sample...";

            if (!pr->available)
              msg = "Process table hidden for this client";
            else if (pr->summary_state &&
                     strcmp(pr->summary_state, "error") == 0)
              msg = "No process data (scan error)";
            draw_text_run(h, b, msg, strlen(msg), (double)text_x0,
                          (double)row_top + (double)h->ascent_px, text_x0,
                          row_top, text_x1, clip_bottom, pal->text_dim, 0);
          }
          continue;
        }
        prr = &pr->rows[display_index];
        {
          int global_row = pr->row_start + display_index;
          int selected = (global_row == cursor_row);
          char line[1024];
          size_t lu = 0;
          int i;

          if (selected) {
            int bx0 = x0 + 2 * s;
            int bx1 = text_x1;

            if (bx0 < text_x0)
              bx0 = text_x0;
            if (bx1 > text_x1)
              bx1 = text_x1;
            if (bx1 > bx0)
              buf_fill_color(b, bx0, row_top, bx1, clip_bottom,
                             pal->dir_selected_bg);
          }
          line[0] = '\0';
          for (i = 0; i < ncols; i++) {
            char val[512];

            proc_cell_value(h, pr, prr, cols[i].key, val, sizeof(val));
            proc_append_cell(line, sizeof(line), &lu, val, widths[i],
                             cols[i].align_right);
          }
          while (lu > 0 && line[lu - 1] == ' ')
            lu--;
          line[lu] = '\0';
          draw_text_run(h, b, line, lu, scroll_pen_x,
                        (double)row_top + (double)h->ascent_px, text_x0,
                        row_top, text_x1, clip_bottom,
                        selected ? pal->text_emph : pal->text_primary, 0);
        }
      }
    }
  }

  if (h && h->svc && focused && (h->proc_detail_open || h->proc_log_open)) {
    int ox0 = x0 + 2 * s;
    int ox1 = x1 - 2 * s;
    int oy0 = content_y0;
    int oy1 = content_bottom;
    int bw = s > 0 ? s : 1;
    int tx;
    int visible;
    int start;
    int r;

    if (ox1 < ox0 + 20 * s) {
      ox0 = x0;
      ox1 = x1;
    }
    if (oy1 <= oy0 + h->line_h) {
      oy0 = content_y0;
      oy1 = content_bottom;
    }
    buf_fill_color(b, ox0, oy0, ox1, oy1, pal->overlay_bg);
    if (ox1 > ox0 + 2 * bw) {
      buf_fill_color(b, ox0, oy0, ox1, oy0 + bw, pal->overlay_border);
      buf_fill_color(b, ox0, oy1 - bw, ox1, oy1, pal->overlay_border);
    }
    if (oy1 > oy0 + 2 * bw) {
      buf_fill_color(b, ox0, oy0, ox0 + bw, oy1, pal->overlay_border);
      buf_fill_color(b, ox1 - bw, oy0, ox1, oy1, pal->overlay_border);
    }
    tx = ox0 + 2 * s;
    visible = proc_detail_visible_rows(content_rows);
    if (visible > content_rows)
      visible = content_rows;
    if (h->proc_detail_open) {
      char dlines[HOST_PROCESS_DETAIL_MAX_LINES][HOST_PROCESS_DETAIL_LINE_CAP];
      int n = proc_detail_build_lines(ae, dlines, HOST_PROCESS_DETAIL_MAX_LINES);

      proc_detail_clamp_scroll(h, ae, content_rows);
      start = h->proc_detail_scroll;
      visible = proc_detail_visible_rows(content_rows);
      for (r = 0; r < visible && start + r < n; r++) {
        int row_top = oy0 + r * h->line_h;
        int clip_bottom = row_top + h->line_h;

        if (clip_bottom > oy1)
          clip_bottom = oy1;
        if (clip_bottom <= row_top)
          break;
        draw_text_run(h, b, dlines[start + r], strlen(dlines[start + r]),
                      (double)tx, (double)row_top + (double)h->ascent_px, tx,
                      row_top, ox1 - s, clip_bottom,
                      (start + r == 0) ? pal->text_emph : pal->text_primary, 0);
      }
    }
    else if (h->proc_log_open) {
      proc_log_clamp_scroll(h, content_rows);
      start = h->proc_log_scroll;
      for (r = 0; r < visible && start + r < h->proc_log_n_lines; r++) {
        int row_top = oy0 + r * h->line_h;
        int clip_bottom = row_top + h->line_h;

        if (clip_bottom > oy1)
          clip_bottom = oy1;
        if (clip_bottom <= row_top)
          break;
        draw_text_run(h, b, h->proc_log_lines[start + r],
                      strlen(h->proc_log_lines[start + r]), (double)tx,
                      (double)row_top + (double)h->ascent_px, tx, row_top,
                      ox1 - s, clip_bottom,
                      (start + r == 0) ? pal->text_emph : pal->text_primary, 0);
      }
    }
  }
}

/* ---------- service actions ---------- */

static int proc_send_fields(Host *h, const char *action, const char *extra,
                            const char *view_id, const char *source) {
  char fields[5120];
  size_t used;
  int ok;
  int response_ok;
  const char *code;
  const char *src = source && source[0] ? source : "window";

  if (!h || !h->svc)
    return 0;
  used = (size_t)snprintf(fields, sizeof(fields), "\"action\":\"%s\"",
                          action ? action : "");
  if (extra && extra[0] && used + strlen(extra) + 4 < sizeof(fields)) {
    used += (size_t)snprintf(fields + used, sizeof(fields) - used, ",%s",
                             extra);
  }
  if (view_id && view_id[0]) {
    char ev[256];

    if (json_escape_string(view_id, ev, sizeof(ev)) != 0)
      return 0;
    if (used + strlen(ev) + 16 < sizeof(fields)) {
      used += (size_t)snprintf(fields + used, sizeof(fields) - used,
                               ",\"view\":\"%s\"", ev);
    }
  }
  ok = host_send_window_request(h, "processes", fields);
  response_ok = ok && service_client_last_ok(h->svc);
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  /* Log action/result only: never filter text, view rows, comm or PIDs. */
  printf("info host_processes action=%s source=%s ok=%d response_ok=%d "
         "code=%s\n",
         action ? action : "", src, ok, response_ok, code ? code : "");
  fflush(stdout);
  return ok && response_ok;
}

int host_processes_open(Host *h, const char *open_in, const char *orientation,
                        const char *source) {
  char fields[512];

  if (!h || !h->svc)
    return 0;
  fields[0] = '\0';
  if (open_in && open_in[0] &&
      (strcmp(open_in, "current") == 0 || strcmp(open_in, "split") == 0)) {
    snprintf(fields, sizeof(fields), "\"open_in\":\"%s\"", open_in);
    if (strcmp(open_in, "split") == 0 && orientation && orientation[0] &&
        (strcmp(orientation, "vertical") == 0 ||
         strcmp(orientation, "horizontal") == 0)) {
      size_t used = strlen(fields);

      snprintf(fields + used, sizeof(fields) - used,
               ",\"orientation\":\"%s\"", orientation);
    }
  }
  {
    int ok = host_send_window_request(h, "top", fields);
    int response_ok = ok && service_client_last_ok(h->svc);
    const char *code = ok ? service_client_last_code(h->svc) : "send_failed";

    printf("info host_processes action=open source=%s ok=%d response_ok=%d "
           "code=%s\n",
           source && source[0] ? source : "window", ok, response_ok,
           code ? code : "");
    fflush(stdout);
    if (ok && response_ok) {
      h->proc_detail_open = 0;
      h->proc_detail_scroll = 0;
      h->proc_log_open = 0;
      h->proc_log_scroll = 0;
      host_reveal_selection(h);
    }
    return ok && response_ok;
  }
}

int host_processes_move(Host *h, int delta, const char *source) {
  char extra[64];

  snprintf(extra, sizeof(extra), "\"delta\":%d", delta);
  return proc_send_fields(h, "move", extra, NULL, source);
}

static int host_processes_main_metrics(Host *h, const ServiceViewEntry *e,
                                       const ServiceProcesses **out_pr,
                                       int *out_table_rows,
                                       int *out_total_rows,
                                       int *out_old_start);

int host_processes_pane_edge(Host *h, const ServiceViewEntry *e, int bottom,
                             const char *source) {
  int table_rows = 1;
  int total_rows = 0;
  int old_start = 0;
  int target;

  if (!h || !e || !host_entry_is_processes(e))
    return 0;
  if (!host_processes_main_metrics(h, e, NULL, &table_rows, &total_rows,
                                   &old_start))
    return 0;
  if (total_rows <= 0)
    return 1;
  if (bottom) {
    target = old_start + table_rows - 1;
    if (target >= total_rows)
      target = total_rows - 1;
  }
  else {
    target = old_start;
  }
  if (target < 0)
    target = 0;
  if (target >= total_rows)
    target = total_rows - 1;
  (void)host_processes_select(h, target, 1, NULL, 0,
                              source && source[0] ? source : "key");
  return 1;
}

int host_processes_sort(Host *h, const char *key, const char *direction,
                        int toggle, int has_toggle, const char *source) {
  char extra[256];
  size_t used;
  char ek[64];
  const char *k = key && key[0] ? key : "cpu_pct";

  if (!proc_sortable_key(k))
    return 0;
  if (json_escape_string(k, ek, sizeof(ek)) != 0)
    return 0;
  used = (size_t)snprintf(extra, sizeof(extra), "\"key\":\"%s\"", ek);
  if (direction && direction[0] &&
      (strcmp(direction, "asc") == 0 || strcmp(direction, "desc") == 0)) {
    used += (size_t)snprintf(extra + used, sizeof(extra) - used,
                             ",\"direction\":\"%s\"", direction);
  }
  if (has_toggle && used + 20 < sizeof(extra)) {
    snprintf(extra + used, sizeof(extra) - used, ",\"toggle\":%s",
             toggle ? "true" : "false");
  }
  return proc_send_fields(h, "sort", extra, NULL, source);
}

int host_processes_toggle_command(Host *h, const char *mode,
                                  const char *source) {
  char extra[128];

  if (!h || !h->svc)
    return 0;
  if (mode && mode[0]) {
    if (strcmp(mode, "full") != 0 && strcmp(mode, "comm") != 0)
      return 0;
    snprintf(extra, sizeof(extra), "\"mode\":\"%s\"", mode);
    return proc_send_fields(h, "toggle-command", extra, NULL, source);
  }
  return proc_send_fields(h, "toggle-command", NULL, NULL, source);
}

static void proc_log_layout_state(Host *h, const char *action, int ok,
                                  const char *source) {
  const ServiceViewEntry *e = h ? host_focused_entry(h) : NULL;
  const ServiceProcesses *p = e && host_entry_is_processes(e)
                                  ? &e->processes : NULL;

  printf("info host_processes_layout action=%s source=%s ok=%d "
         "show_per_cpu=%d show_mem_lines=%d header_rows=%d show_tree=%d "
         "paused=%d\n",
         action ? action : "", source && source[0] ? source : "key", ok,
         p ? p->show_per_cpu : -1, p ? p->show_mem_lines : -1,
         p ? host_processes_header_rows(p) : -1, p ? p->show_tree : -1,
         p ? p->paused : -1);
  fflush(stdout);
}

int host_processes_toggle_cpu_lines(Host *h, int visible, int has_visible,
                                    const char *source) {
  char extra[64];
  int ok;

  if (!h || !h->svc)
    return 0;
  if (has_visible) {
    snprintf(extra, sizeof(extra), "\"visible\":%s",
             visible ? "true" : "false");
    ok = proc_send_fields(h, "toggle-cpu-lines", extra, NULL, source);
  }
  else
    ok = proc_send_fields(h, "toggle-cpu-lines", NULL, NULL, source);
  proc_log_layout_state(h, "toggle-cpu-lines", ok, source);
  return ok;
}

int host_processes_toggle_mem_lines(Host *h, int visible, int has_visible,
                                    const char *source) {
  char extra[64];
  int ok;

  if (!h || !h->svc)
    return 0;
  if (has_visible) {
    snprintf(extra, sizeof(extra), "\"visible\":%s",
             visible ? "true" : "false");
    ok = proc_send_fields(h, "toggle-mem-lines", extra, NULL, source);
  }
  else
    ok = proc_send_fields(h, "toggle-mem-lines", NULL, NULL, source);
  proc_log_layout_state(h, "toggle-mem-lines", ok, source);
  return ok;
}

int host_processes_toggle_pause(Host *h, int paused, int has_paused,
                                const char *source) {
  char extra[64];
  int ok;

  if (!h || !h->svc)
    return 0;
  if (has_paused) {
    snprintf(extra, sizeof(extra), "\"paused\":%s",
             paused ? "true" : "false");
    ok = proc_send_fields(h, "toggle-pause", extra, NULL, source);
  }
  else
    ok = proc_send_fields(h, "toggle-pause", NULL, NULL, source);
  if (ok) {
    /* The STOPPED summary marker is an immediate user-visible state change.
     * Do not depend on the visual-hash/partial-row diff to schedule it: a
     * missing/stale processes entry can suppress the dirty rows and leave the
     * marker invisible until an unrelated redraw. Force one full frame. */
    h->redraw_needed = 1;
    h->redraw_partial_ok = 0;
    h->present_force_damage = 1;
  }
  proc_log_layout_state(h, "toggle-pause", ok, source);
  return ok;
}

int host_processes_toggle_tree(Host *h, int visible, int has_visible,
                               const char *source) {
  char extra[64];
  int ok;

  if (!h || !h->svc)
    return 0;
  if (has_visible) {
    snprintf(extra, sizeof(extra), "\"visible\":%s",
             visible ? "true" : "false");
    ok = proc_send_fields(h, "toggle-tree", extra, NULL, source);
  }
  else
    ok = proc_send_fields(h, "toggle-tree", NULL, NULL, source);
  proc_log_layout_state(h, "toggle-tree", ok, source);
  return ok;
}

int host_processes_toggle_attribution(Host *h, int visible, int has_visible,
                                      const char *source) {
  const char *src = source && source[0] ? source : "key";
  int show;

  if (!h)
    return 0;
  show = has_visible ? (visible ? 1 : 0) : !h->top_attrib_show;
  h->top_attrib_show = show;
  h->redraw_needed = 1;
  printf("info host_processes_layout action=toggle-attribution source=%s "
         "ok=1 attrib_show=%d\n", src, show);
  fflush(stdout);
  return 1;
}

/* Main top process-table paging (todo 125): scroll the table-only viewport
 * below the fixed procps summary/header rows through the existing processes
 * `scroll` action (which clamps against max(1, paneRows - headerRows) and
 * preserves cursor/selection/filter/sort). Logs only structural counts, never
 * process rows, comm, PIDs, cmdlines, filters, or secrets. */
static int host_processes_main_metrics(Host *h, const ServiceViewEntry *e,
                                       const ServiceProcesses **out_pr,
                                       int *out_table_rows,
                                       int *out_total_rows,
                                       int *out_old_start) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  const ServiceProcesses *pr;
  int i;
  int content_rows;
  int header_rows;
  int table_rows;
  int total_rows;
  int old_start;

  if (!h || !h->svc || !e || !e->has_processes)
    return 0;
  pr = &e->processes;
  v = service_client_view(h->svc);
  if (v) {
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *cand = &v->panes[i];

      if (!cand->view || !e->id || strcmp(cand->view, e->id) != 0)
        continue;
      if (!p || (cand->id && v->active_pane &&
                 strcmp(cand->id, v->active_pane) == 0))
        p = cand;
    }
  }
  content_rows = p ? host_pane_content_rows(h, p)
                   : (h->vis_rows > 0 ? h->vis_rows : 1);
  if (content_rows < 1)
    content_rows = 1;
  header_rows = host_processes_header_rows(pr);
  table_rows = content_rows - header_rows;
  if (table_rows < 1)
    table_rows = 1;
  total_rows = pr->row_count > 0 ? pr->row_count : 0;
  old_start = pr->row_start > 0 ? pr->row_start : 0;
  if (out_pr)
    *out_pr = pr;
  if (out_table_rows)
    *out_table_rows = table_rows;
  if (out_total_rows)
    *out_total_rows = total_rows;
  if (out_old_start)
    *out_old_start = old_start;
  return 1;
}

static int host_processes_main_scroll(Host *h, const ServiceViewEntry *e,
                                      long long step, int page,
                                      const char *action, const char *tok,
                                      const char *source) {
  char kbuf[64];
  char extra[64];
  int table_rows;
  int total_rows;
  int old_start;
  int max_start;
  long long raw_target;
  int target;
  int clamped;
  int moved;
  int ok = 0;
  const char *src = source && source[0] ? source : "key";

  if (!host_processes_main_metrics(h, e, NULL, &table_rows, &total_rows,
                                   &old_start))
    return 0;
  max_start = total_rows > table_rows ? total_rows - table_rows : 0;
  raw_target = (long long)old_start + step;
  target = raw_target < 0 ? 0 : (raw_target > max_start ? max_start
                                                       : (int)raw_target);
  clamped = target != raw_target;
  moved = target != old_start;
  log_escape_text(tok ? tok : "-", kbuf, sizeof(kbuf));
  h->axis_pending_dy = 0;
  h->axis_accum_y = 0.0;
  if (moved) {
    snprintf(extra, sizeof(extra), "\"y\":%d", target);
    ok = proc_send_fields(h, "scroll", extra, e->id, source);
    if (ok)
      h->redraw_needed = 1;
  }
  printf("info host_processes_scroll action=%s source=%s seq=%s "
         "kind=processes page=%d rows=%d table_rows=%d old_start=%d "
         "new_start=%d moved=%d clamped=%d no_mutation=%d ok=%d\n",
         action ? action : (step > 0 ? "down" : "up"), src, kbuf, page,
         total_rows, table_rows, old_start, target, moved, clamped,
         moved ? 0 : 1, moved ? (ok ? 1 : 0) : 1);
  fflush(stdout);
  return ok;
}

static int host_processes_main_page(Host *h, const ServiceViewEntry *e,
                                    int dir, const char *tok,
                                    const char *source) {
  int table_rows;
  int total_rows;
  int old_start;

  if (!host_processes_main_metrics(h, e, NULL, &table_rows, &total_rows,
                                   &old_start))
    return 0;
  (void)total_rows;
  (void)old_start;
  return host_processes_main_scroll(h, e, (long long)dir * table_rows,
                                    table_rows, dir > 0 ? "down" : "up", tok,
                                    source);
}

int host_processes_key(Host *h, const ServiceViewEntry *e, const char *tok,
                       const char *source) {
  const char *src = source && source[0] ? source : "key";

  if (!h || !e || !host_entry_is_processes(e) || !tok || !tok[0])
    return 0;
  if (h->proc_log_open) {
    if (strcmp(tok, "Escape") == 0 || strcmp(tok, "q") == 0 ||
        strcmp(tok, "Q") == 0)
      return (void)host_processes_log_close(h, src), 1;
    if (strcmp(tok, "Down") == 0 || strcmp(tok, "j") == 0)
      return (void)host_processes_log_scroll(h, 1, src), 1;
    if (strcmp(tok, "Up") == 0 || strcmp(tok, "k") == 0)
      return (void)host_processes_log_scroll(h, -1, src), 1;
    if (strcmp(tok, "PageDown") == 0 || strcmp(tok, "Space") == 0)
      return (void)host_processes_log_scroll(h, 10, src), 1;
    if (strcmp(tok, "PageUp") == 0 || strcmp(tok, "Backspace") == 0)
      return (void)host_processes_log_scroll(h, -10, src), 1;
    host_key_empty(h, tok, src);
    return 1;
  }
  if (h->proc_detail_open) {
    if (strcmp(tok, "Escape") == 0 || strcmp(tok, "q") == 0 ||
        strcmp(tok, "d") == 0)
      return (void)host_processes_detail_close(h, src), 1;
    if (strcmp(tok, "Down") == 0 || strcmp(tok, "j") == 0)
      return (void)host_processes_detail_scroll(h, 1, src), 1;
    if (strcmp(tok, "Up") == 0 || strcmp(tok, "k") == 0)
      return (void)host_processes_detail_scroll(h, -1, src), 1;
    if (strcmp(tok, "PageDown") == 0 || strcmp(tok, "Space") == 0)
      return (void)host_processes_detail_scroll(h, 10, src), 1;
    if (strcmp(tok, "PageUp") == 0 || strcmp(tok, "Backspace") == 0)
      return (void)host_processes_detail_scroll(h, -10, src), 1;
    host_key_empty(h, tok, src);
    return 1;
  }
  if (strcmp(tok, "/") == 0) {
    host_prompt_open(h, "top-filter", e->id ? e->id : "",
                     e->id ? e->id : "", "", "");
    return 1;
  }
  if (strcmp(tok, "M") == 0)
    return host_processes_sort(h, "mem_pct", "desc", 0, 0, src);
  if (strcmp(tok, "P") == 0)
    return host_processes_sort(h, "cpu_pct", "desc", 0, 0, src);
  if (strcmp(tok, "1") == 0) {
    (void)host_processes_toggle_cpu_lines(h, 0, 0, src);
    return 1;
  }
  if (strcmp(tok, "T") == 0) {
    (void)host_processes_toggle_attribution(h, 0, 0, src);
    return 1;
  }
  if (strcmp(tok, "m") == 0) {
    (void)host_processes_toggle_mem_lines(h, 0, 0, src);
    return 1;
  }
  if (strcmp(tok, "t") == 0) {
    (void)host_processes_toggle_tree(h, 0, 0, src);
    return 1;
  }
  if (strcmp(tok, "S") == 0) {
    (void)host_processes_toggle_pause(h, 0, 0, src);
    return 1;
  }
  if (strcmp(tok, "k") == 0) {
    (void)host_processes_request_signal(h, NULL, src);
    return 1;
  }
  if (strcmp(tok, "q") == 0) {
    /* Display/view buffer loose standard: q buries top safely (single-view
     * no-op, never closes/destroys process state). */
    (void)host_service_bury_action(h, src);
    return 1;
  }
  if (strcmp(tok, "g") == 0 || strcmp(tok, "Space") == 0 ||
      strcmp(tok, " ") == 0) {
    /* Top table refresh keys: both g and Space trigger the same read-only
     * processes refresh as `top refresh`; PageDown/C-v still page down. */
    (void)host_processes_refresh(h, src);
    return 1;
  }
  {
    int dir = host_display_page_key_dir(tok);

    if (dir != 0) {
      (void)host_processes_main_page(h, e, dir, tok, src);
      return 1;
    }
  }
  if (strcmp(tok, "Down") == 0 || strcmp(tok, "C-n") == 0 ||
      strcmp(tok, "j") == 0 || strcmp(tok, "n") == 0) {
    (void)host_processes_move(h, 1, src);
    return 1;
  }
  if (strcmp(tok, "Up") == 0 || strcmp(tok, "C-p") == 0 ||
      strcmp(tok, "p") == 0) {
    (void)host_processes_move(h, -1, src);
    return 1;
  }
  if (strcmp(tok, "Home") == 0 || strcmp(tok, "A-<") == 0) {
    (void)host_processes_main_scroll(h, e, -0x7fffffffLL, 0, "top", tok, src);
    return 1;
  }
  if (strcmp(tok, "End") == 0 || strcmp(tok, "A->") == 0) {
    (void)host_processes_main_scroll(h, e, 0x7fffffffLL, 0, "bottom", tok,
                                     src);
    return 1;
  }
  if (strcmp(tok, "c") == 0) {
    (void)host_processes_toggle_command(h, NULL, src);
    return 1;
  }
  if (strcmp(tok, "d") == 0) {
    (void)host_processes_detail_toggle(h, src);
    return 1;
  }
  if (strcmp(tok, "s") == 0) {
    host_pending_set(h, "s", "top_sort");
    return 1;
  }
  if (strcmp(tok, "s m") == 0)
    return host_processes_sort(h, "mem_pct", NULL, 1, 1, src);
  if (strcmp(tok, "s p") == 0)
    return host_processes_sort(h, "cpu_pct", NULL, 1, 1, src);
  if (tok[0] == 's' && tok[1] == ' ') {
    host_key_empty(h, tok, src);
    return 1;
  }
  return 0;
}

/* Bounded top filter prompt history persisted per profile via hist.json
 * ("top"); entries are the user's filter text, redacted in prompt logs and
 * never included in history-store metadata logs. */
void host_processes_filter_history_add(Host *h, const char *value) {
  char entry[HOST_PROCESS_FILTER_TEXT_CAP];
  size_t len;
  int i;

  if (!h || !value || !value[0])
    return;
  len = strlen(value);
  if (len > 128 || len >= sizeof(entry))
    return;
  for (i = 0; i < (int)len; i++) {
    unsigned char c = (unsigned char)value[i];

    if (c < 0x20 || c == 0x7f)
      return;
  }
  snprintf(entry, sizeof(entry), "%s", value);
  if (h->proc_filter_history_count > 0 &&
      strcmp(h->proc_filter_history[0], entry) == 0)
    return;
  if (h->proc_filter_history_count < HOST_PROCESS_FILTER_HISTORY_MAX)
    h->proc_filter_history_count++;
  for (i = h->proc_filter_history_count - 1; i > 0; i--)
    memcpy(h->proc_filter_history[i], h->proc_filter_history[i - 1],
           sizeof(h->proc_filter_history[i]));
  snprintf(h->proc_filter_history[0],
           sizeof(h->proc_filter_history[0]), "%s", entry);
  host_prompt_history_save(h);
}

void host_processes_filter_history_recall(Host *h, int dir) {
  int count;

  if (!h || !h->host_prompt_active ||
      strcmp(h->host_prompt_kind, "top-filter") != 0)
    return;
  count = h->proc_filter_history_count;
  if (count <= 0)
    return;
  if (dir < 0) {
    if (h->proc_filter_history_index < 0) {
      snprintf(h->host_prompt_draft, sizeof(h->host_prompt_draft), "%s",
               h->host_prompt_text);
      h->proc_filter_history_index = 0;
    }
    else if (h->proc_filter_history_index < count - 1) {
      h->proc_filter_history_index++;
    }
    else {
      return;
    }
    host_prompt_set_text(h,
                         h->proc_filter_history[h->proc_filter_history_index],
                         strlen(h->proc_filter_history[h->proc_filter_history_index]));
  }
  else {
    if (h->proc_filter_history_index < 0)
      return;
    if (h->proc_filter_history_index > 0) {
      h->proc_filter_history_index--;
      host_prompt_set_text(h,
                           h->proc_filter_history[h->proc_filter_history_index],
                           strlen(h->proc_filter_history[h->proc_filter_history_index]));
    }
    else {
      h->proc_filter_history_index = -1;
      host_prompt_set_text(h, h->host_prompt_draft,
                           strlen(h->host_prompt_draft));
    }
  }
  host_prompt_log(h, "history");
  h->redraw_needed = 1;
}

int host_processes_filter(Host *h, const char *value, const char *view_id,
                          const char *source) {
  char ev[1024];
  char extra[1200];
  int ok;

  if (json_escape_string(value ? value : "", ev, sizeof(ev)) != 0)
    return 0;
  snprintf(extra, sizeof(extra), "\"value\":\"%s\"", ev);
  ok = proc_send_fields(h, "filter", extra, view_id, source);
  if (ok && value && value[0])
    host_processes_filter_history_add(h, value);
  return ok;
}

int host_processes_clear_filter(Host *h, const char *source) {
  return proc_send_fields(h, "clear-filter", NULL, NULL, source);
}

int host_processes_refresh(Host *h, const char *source) {
  return proc_send_fields(h, "refresh", NULL, NULL, source);
}

int host_processes_set_interval(Host *h, int ms, const char *source) {
  char extra[64];

  if (!h || !h->svc || ms < 100 || ms > 60000)
    return 0;
  snprintf(extra, sizeof(extra), "\"ms\":%d", ms);
  return proc_send_fields(h, "interval", extra, NULL,
                          source && source[0] ? source : "options");
}

int host_processes_tick(Host *h, const char *source) {
  return proc_send_fields(h, "tick", NULL, NULL, source);
}

int host_processes_select(Host *h, int row, int has_row, const char *row_id,
                          int has_row_id, const char *source) {
  char extra[512];

  if (has_row_id && row_id && row_id[0]) {
    char ev[256];

    if (json_escape_string(row_id, ev, sizeof(ev)) != 0)
      return 0;
    snprintf(extra, sizeof(extra), "\"row_id\":\"%s\"", ev);
  }
  else if (has_row)
    snprintf(extra, sizeof(extra), "\"row\":%d", row);
  else
    return 0;
  return proc_send_fields(h, "select", extra, NULL, source);
}

int host_processes_close(Host *h, const char *source) {
  int ok = proc_send_fields(h, "close", NULL, NULL, source);

  h->proc_detail_open = 0;
  h->proc_detail_scroll = 0;
  h->proc_log_open = 0;
  h->proc_log_scroll = 0;
  host_processes_action_reset(h);
  return ok;
}

/* ---------- pointer click ---------- */

static const char *proc_column_at(Host *h, const ServiceViewEntry *ae,
                                  int logical_col) {
  ProcCol cols[16];
  int widths[16];
  int ncols;
  int i;
  int pos = 0;

  if (!ae || !ae->has_processes)
    return NULL;
  ncols = proc_make_layout(h, &ae->processes, cols, widths, 16);
  for (i = 0; i < ncols; i++) {
    if (logical_col >= pos && logical_col < pos + widths[i]) {
      if (proc_sortable_key(cols[i].key))
        return cols[i].key;
      return NULL;
    }
    pos += widths[i] + 1;
  }
  return NULL;
}

int host_processes_cursor_hit_at(Host *h, const ServiceViewEntry *ae,
                                 const ServicePane *p, int cell_row,
                                 int logical_col) {
  int content_start;
  int table_row;
  const ServiceProcesses *pr;

  if (!h || !ae || !ae->has_processes || !p)
    return 0;
  pr = &ae->processes;
  content_start = p->y + host_pane_modeline_rows(h, p);
  if (host_prompt_panel_kind(h) && h->svc) {
    const ServiceView *pv = service_client_view(h->svc);

    if (pv && host_prompt_on_pane(h, p) &&
        !host_prompt_panel_bottom_kind(h))
      content_start += host_prompt_panel_shift_rows(h, p);
  }
  table_row = cell_row - content_start;
  if (table_row < 0)
    return 0;
  {
    int summary_rows = proc_summary_rows(pr);
    int header_rows = summary_rows + 1;
    int idx;

    if (table_row == summary_rows)
      return proc_column_at(h, ae, logical_col) != NULL;
    if (table_row < header_rows)
      return 0;
    idx = table_row - header_rows;
    return pr->available && idx >= 0 && idx < pr->n_rows;
  }
}


int host_processes_hover_command(const Host *h,
                                 const ServiceViewEntry *ae,
                                 const ServicePane *p, int cell_row,
                                 int logical_col, char *out, size_t cap) {
  int content_start;
  int table_row;
  const ServiceProcesses *pr;
  int summary_rows;
  int header_rows;
  const char *key;

  if (out && cap > 0)
    out[0] = '\0';
  if (!h || !out || cap == 0 || !ae || !ae->has_processes || !p)
    return 0;
  if (!host_processes_cursor_hit_at((Host *)h, ae, p, cell_row, logical_col))
    return 0;
  pr = &ae->processes;
  content_start = p->y + host_pane_modeline_rows(h, p);
  if (host_prompt_panel_kind(h) && h->svc) {
    const ServiceView *pv = service_client_view(h->svc);

    if (pv && host_prompt_on_pane(h, p) &&
        !host_prompt_panel_bottom_kind(h))
      content_start += host_prompt_panel_shift_rows(h, p);
  }
  table_row = cell_row - content_start;
  summary_rows = proc_summary_rows(pr);
  header_rows = summary_rows + 1;
  if (table_row == summary_rows) {
    key = proc_column_at((Host *)h, ae, logical_col);
    if (key && key[0])
      snprintf(out, cap, "top sort %s", key);
    else
      snprintf(out, cap, "%s", "top sort");
    return 1;
  }
  if (table_row >= header_rows) {
    snprintf(out, cap, "%s", "top detail");
    return 1;
  }
  return 0;
}

int host_processes_click(Host *h, const ServiceViewEntry *ae,
                         const ServicePane *p, int cell_row, int logical_col,
                         int click_type, const char *source) {
  int content_start;
  int table_row;
  const ServiceProcesses *pr;

  (void)click_type;
  if (!h || !h->svc || !ae || !ae->has_processes || !p)
    return 0;
  if (h->proc_detail_open || h->proc_log_open)
    return 0;
  pr = &ae->processes;
  content_start = p->y + host_pane_modeline_rows(h, p);
  if (host_prompt_panel_kind(h) && h->svc) {
    const ServiceView *pv = service_client_view(h->svc);

    if (pv && host_prompt_on_pane(h, p) &&
        !host_prompt_panel_bottom_kind(h))
      content_start += host_prompt_panel_shift_rows(h, p);
  }
  table_row = cell_row - content_start;
  if (table_row < 0)
    return 0;
  {
    int summary_rows = proc_summary_rows(pr);
    int header_rows = summary_rows + 1;
    int idx;
    int row_index;

    if (table_row == summary_rows) {
      const char *key;

      key = proc_column_at(h, ae, logical_col);
      if (key) {
        printf("info host_processes_click kind=header column=%s hit=%d "
               "source=%s\n",
               key, 1, source && source[0] ? source : "pointer");
        fflush(stdout);
        return host_processes_sort(h, key, NULL, 1, 1,
                                   source ? source : "pointer");
      }
      printf("info host_processes_click kind=header column=none hit=0 "
             "source=%s\n",
             source && source[0] ? source : "pointer");
      fflush(stdout);
      return 0;
    }
    if (table_row < header_rows)
      return 0;
    idx = table_row - header_rows;
    if (!pr->available || idx < 0 || idx >= pr->n_rows) {
      printf("info host_processes_click kind=row hit=0 source=%s\n",
             source && source[0] ? source : "pointer");
      fflush(stdout);
      return 0;
    }
    row_index = pr->row_start + idx;
    printf("info host_processes_click kind=row row=%d hit=1 source=%s\n",
           row_index, source && source[0] ? source : "pointer");
    fflush(stdout);
    /* Select by index (stable within this response) to avoid logging or
     * echoing the pid-bearing row id in host logs. */
    return host_processes_select(h, row_index, 1, NULL, 0,
                                 source ? source : "pointer");
  }
}

/* ---------- visual fingerprint ---------- */

static uint64_t proc_hash_bytes(uint64_t h, const void *data, size_t len) {
  const unsigned char *p = (const unsigned char *)data;
  size_t i;

  for (i = 0; i < len; i++) {
    h ^= (uint64_t)p[i];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint64_t proc_hash_str(uint64_t h, const char *s) {
  if (!s)
    s = "";
  h = proc_hash_bytes(h, s, strlen(s) + 1);
  return h;
}

static uint64_t proc_hash_i64(uint64_t h, long long v) {
  return proc_hash_bytes(h, &v, sizeof(v));
}

static uint64_t proc_hash_dbl(uint64_t h, double d) {
  uint64_t bits = 0;

  memcpy(&bits, &d, sizeof(bits));
  return proc_hash_bytes(h, &bits, sizeof(bits));
}

uint64_t host_processes_visual_sig(const ServiceViewEntry *e) {
  uint64_t h = 1469598103934665603ULL;
  const ServiceProcesses *p;
  int i;

  if (!e || !e->has_processes)
    return 1;
  p = &e->processes;
  h = proc_hash_i64(h, p->available);
  h = proc_hash_str(h, p->reason);
  h = proc_hash_str(h, p->summary_state);
  h = proc_hash_i64(h, p->stale);
  h = proc_hash_str(h, p->error);
  h = proc_hash_str(h, p->clock_time);
  h = proc_hash_i64(h, p->users);
  h = proc_hash_dbl(h, p->uptime_seconds);
  for (i = 0; i < 3; i++)
    h = proc_hash_dbl(h, p->loadavg[i]);
  h = proc_hash_dbl(h, p->cpu_busy_pct);
  h = proc_hash_dbl(h, p->cpu_idle_pct);
  h = proc_hash_dbl(h, p->cpu_user_pct);
  h = proc_hash_dbl(h, p->cpu_system_pct);
  h = proc_hash_i64(h, p->n_per_cpu);
  for (i = 0; i < p->n_per_cpu; i++) {
    const ServiceProcessCpu *c = &p->per_cpu[i];

    h = proc_hash_i64(h, c->index);
    h = proc_hash_i64(h, c->ready);
    h = proc_hash_dbl(h, c->user_pct);
    h = proc_hash_dbl(h, c->system_pct);
    h = proc_hash_dbl(h, c->nice_pct);
    h = proc_hash_dbl(h, c->idle_pct);
    h = proc_hash_dbl(h, c->iowait_pct);
    h = proc_hash_dbl(h, c->irq_pct);
    h = proc_hash_dbl(h, c->softirq_pct);
    h = proc_hash_dbl(h, c->steal_pct);
  }
  h = proc_hash_i64(h, p->mem_total_bytes);
  h = proc_hash_i64(h, p->mem_used_bytes);
  h = proc_hash_i64(h, p->mem_free_bytes);
  h = proc_hash_i64(h, p->mem_available_bytes);
  h = proc_hash_i64(h, p->mem_buff_cache_bytes);
  h = proc_hash_i64(h, p->swap_total_bytes);
  h = proc_hash_i64(h, p->swap_used_bytes);
  h = proc_hash_i64(h, p->tasks_total);
  h = proc_hash_i64(h, p->tasks_running);
  h = proc_hash_i64(h, p->tasks_sleeping);
  h = proc_hash_i64(h, p->tasks_stopped);
  h = proc_hash_i64(h, p->tasks_zombie);
  h = proc_hash_i64(h, p->has_attribution);
  h = proc_hash_i64(h, p->attr_total);
  h = proc_hash_i64(h, p->attr_service);
  h = proc_hash_i64(h, p->attr_host);
  h = proc_hash_i64(h, p->attr_container);
  h = proc_hash_i64(h, p->attr_agent);
  h = proc_hash_i64(h, p->attr_other);
  h = proc_hash_i64(h, p->attr_meta_available);
  h = proc_hash_i64(h, p->attr_meta_roots);
  h = proc_hash_i64(h, p->attr_meta_runtimes);
  h = proc_hash_i64(h, p->attr_meta_containers);
  h = proc_hash_i64(h, p->attr_meta_unsafe_skipped);
  h = proc_hash_i64(h, p->attr_meta_missing_skipped);
  h = proc_hash_i64(h, p->attr_meta_truncated);
  h = proc_hash_i64(h, p->n_attr_profiles);
  for (i = 0; i < p->n_attr_profiles; i++) {
    const ServiceProcessAttributionProfile *ap = &p->attr_profiles[i];

    h = proc_hash_str(h, ap->profile);
    h = proc_hash_str(h, ap->context);
    h = proc_hash_i64(h, ap->total);
    h = proc_hash_i64(h, ap->service);
    h = proc_hash_i64(h, ap->host);
    h = proc_hash_i64(h, ap->container);
    h = proc_hash_i64(h, ap->agent);
    h = proc_hash_i64(h, ap->other);
  }
  h = proc_hash_i64(h, p->revision);
  h = proc_hash_str(h, p->sort_key);
  h = proc_hash_str(h, p->sort_dir);
  h = proc_hash_str(h, p->filter);
  h = proc_hash_str(h, p->command_mode);
  h = proc_hash_i64(h, p->show_per_cpu);
  h = proc_hash_i64(h, p->show_mem_lines);
  h = proc_hash_i64(h, p->show_tree);
  h = proc_hash_i64(h, p->paused);
  h = proc_hash_i64(h, p->row_start);
  h = proc_hash_i64(h, p->row_count);
  h = proc_hash_i64(h, p->filtered_count);
  h = proc_hash_i64(h, p->cursor_row);
  h = proc_hash_str(h, p->cursor_row_id);
  h = proc_hash_i64(h, p->has_selection);
  h = proc_hash_i64(h, p->selection_row);
  h = proc_hash_i64(h, p->window_start_row);
  h = proc_hash_i64(h, p->window_row_count);
  h = proc_hash_i64(h, p->window_truncated);
  for (i = 0; i < p->n_columns; i++) {
    h = proc_hash_str(h, p->columns[i].key);
    h = proc_hash_str(h, p->columns[i].title);
  }
  h = proc_hash_i64(h, p->n_rows);
  for (i = 0; i < p->n_rows; i++) {
    const ServiceProcessRow *r = &p->rows[i];

    h = proc_hash_str(h, r->id);
    h = proc_hash_i64(h, r->pid);
    h = proc_hash_i64(h, r->ppid);
    h = proc_hash_i64(h, r->depth);
    h = proc_hash_str(h, r->user);
    h = proc_hash_i64(h, r->uid);
    h = proc_hash_i64(h, r->pr);
    h = proc_hash_i64(h, r->ni);
    h = proc_hash_str(h, r->comm);
    h = proc_hash_str(h, r->state);
    h = proc_hash_dbl(h, r->cpu_pct);
    h = proc_hash_i64(h, r->cpu_pct_ready);
    h = proc_hash_i64(h, r->virt_bytes);
    h = proc_hash_i64(h, r->rss_bytes);
    h = proc_hash_i64(h, r->shr_bytes);
    h = proc_hash_dbl(h, r->mem_pct);
    h = proc_hash_i64(h, r->threads);
    h = proc_hash_i64(h, r->time_ticks);
    h = proc_hash_i64(h, r->starttime);
    h = proc_hash_str(h, r->cmdline);
    h = proc_hash_i64(h, r->cmdline_truncated);
    h = proc_hash_str(h, r->trich_kind);
    h = proc_hash_str(h, r->trich_profile);
    h = proc_hash_str(h, r->trich_context);
    h = proc_hash_str(h, r->trich_container);
    h = proc_hash_str(h, r->trich_session);
  }
  h = proc_hash_i64(h, p->detail.present);
  h = proc_hash_str(h, p->detail.row_id);
  h = proc_hash_i64(h, p->detail.pid);
  h = proc_hash_i64(h, p->detail.ppid);
  h = proc_hash_str(h, p->detail.comm);
  h = proc_hash_str(h, p->detail.state);
  h = proc_hash_i64(h, p->detail.threads);
  h = proc_hash_dbl(h, p->detail.cpu_pct);
  h = proc_hash_i64(h, p->detail.cpu_pct_ready);
  h = proc_hash_i64(h, p->detail.rss_bytes);
  h = proc_hash_dbl(h, p->detail.mem_pct);
  h = proc_hash_i64(h, p->detail.starttime);
  h = proc_hash_dbl(h, p->detail.age_seconds);
  h = proc_hash_i64(h, p->detail.children_truncated);
  h = proc_hash_str(h, p->detail.trich_kind);
  h = proc_hash_str(h, p->detail.trich_profile);
  h = proc_hash_str(h, p->detail.trich_context);
  h = proc_hash_str(h, p->detail.trich_container);
  h = proc_hash_str(h, p->detail.trich_session);
  h = proc_hash_i64(h, p->detail.n_children);
  for (i = 0; i < p->detail.n_children; i++) {
    const ServiceProcessDetailChild *c = &p->detail.children[i];

    h = proc_hash_str(h, c->id);
    h = proc_hash_i64(h, c->pid);
    h = proc_hash_str(h, c->comm);
    h = proc_hash_str(h, c->state);
  }
  return h ? h : 1;
}

/* ---------- todo 063 owner-approved safe actions ---------- */

static const char *proc_action_name_for_kind(const char *kind) {
  if (!kind)
    return "";
  if (strcmp(kind, "process-focus-session") == 0)
    return "focus-session";
  if (strcmp(kind, "process-open-log") == 0)
    return "open-log";
  if (strcmp(kind, "process-signal") == 0)
    return "signal";
  return "";
}

int host_processes_actions_granted(const Host *h) {
  return h && h->svc &&
         service_client_has_negotiated(h->svc, "process-actions");
}

int host_processes_overlay_active(const Host *h) {
  return h && (h->proc_detail_open || h->proc_log_open);
}

void host_processes_action_reset(Host *h) {
  if (!h)
    return;
  h->proc_action_kind = 0;
  h->proc_action_row_id[0] = '\0';
  h->proc_action_pid = 0;
  h->proc_action_starttime = 0;
  h->proc_action_target_kind[0] = '\0';
  h->proc_action_target_profile[0] = '\0';
  h->proc_action_target_context[0] = '\0';
}

int host_processes_confirm_kind(const char *kind) {
  return kind && (strcmp(kind, "process-focus-session") == 0 ||
                  strcmp(kind, "process-open-log") == 0);
}

int host_processes_detail_toggle(Host *h, const char *source) {
  if (!h || !h->svc)
    return 0;
  if (h->proc_detail_open)
    return host_processes_detail_close(h, source);
  h->proc_detail_open = 1;
  h->proc_detail_scroll = 0;
  h->proc_log_open = 0;
  h->proc_log_scroll = 0;
  h->redraw_needed = 1;
  printf("info host_processes_overlay action=detail-open source=%s state=open "
         "bounded=1\n", source && source[0] ? source : "window");
  fflush(stdout);
  return 1;
}

int host_processes_detail_close(Host *h, const char *source) {
  if (!h)
    return 0;
  if (!h->proc_detail_open)
    return 1;
  h->proc_detail_open = 0;
  h->proc_detail_scroll = 0;
  h->redraw_needed = 1;
  printf("info host_processes_overlay action=detail-close source=%s state=closed\n",
         source && source[0] ? source : "window");
  fflush(stdout);
  return 1;
}

int host_processes_detail_scroll(Host *h, int delta, const char *source) {
  if (!h || !h->proc_detail_open)
    return 0;
  h->proc_detail_scroll += delta;
  if (h->proc_detail_scroll < 0)
    h->proc_detail_scroll = 0;
  if (h->proc_detail_scroll > HOST_PROCESS_DETAIL_MAX_LINES)
    h->proc_detail_scroll = HOST_PROCESS_DETAIL_MAX_LINES;
  h->redraw_needed = 1;
  printf("info host_processes_overlay action=detail-scroll source=%s scroll=%d\n",
         source && source[0] ? source : "window", h->proc_detail_scroll);
  fflush(stdout);
  return 1;
}

int host_processes_log_close(Host *h, const char *source) {
  if (!h)
    return 0;
  if (!h->proc_log_open)
    return 1;
  h->proc_log_open = 0;
  h->proc_log_scroll = 0;
  h->proc_log_n_lines = 0;
  h->redraw_needed = 1;
  printf("info host_processes_overlay action=log-close source=%s state=closed\n",
         source && source[0] ? source : "window");
  fflush(stdout);
  return 1;
}

int host_processes_log_scroll(Host *h, int delta, const char *source) {
  if (!h || !h->proc_log_open)
    return 0;
  h->proc_log_scroll += delta;
  if (h->proc_log_scroll < 0)
    h->proc_log_scroll = 0;
  if (h->proc_log_scroll > HOST_PROCESS_LOG_MAX_LINES)
    h->proc_log_scroll = HOST_PROCESS_LOG_MAX_LINES;
  h->redraw_needed = 1;
  printf("info host_processes_overlay action=log-scroll source=%s scroll=%d\n",
         source && source[0] ? source : "window", h->proc_log_scroll);
  fflush(stdout);
  return 1;
}

int host_processes_copy(Host *h, const char *what, const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceProcessRow *row;
  char kind[32], profile[72], context[72];
  char text[HOST_PROCESS_COPY_MAX_BYTES];
  const char *mode = what && what[0] ? what : "pid";
  int ok;

  if (!h || !h->svc)
    return 0;
  if (!proc_action_requires_cap(h, "copy", source))
    return 0;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_processes(ae)) {
    proc_action_log_fields(h, "copy", "failed", 0, 0, "processes_required",
                           "denied", "not_processes_view", source, "", "", "",
                           1);
    return 0;
  }
  row = proc_selected_row(ae, NULL);
  if (!row) {
    proc_action_log_fields(h, "copy", "stale", 0, 0, "stale_row", "noop",
                           "no_selection", source, "", "", "", 1);
    host_yell(h, "top actions", "No selected process row to copy");
    return 0;
  }
  if (strcmp(mode, "detail") == 0) {
    char lines[HOST_PROCESS_DETAIL_MAX_LINES][HOST_PROCESS_DETAIL_LINE_CAP];
    int n;
    int i;
    size_t used = 0;

    if (ae->processes.detail.present &&
        ae->processes.detail.row_id && row->id &&
        strcmp(ae->processes.detail.row_id, row->id) != 0) {
      proc_action_log_row(h, "copy", "stale", 0, 0, "stale_row", "noop",
                          "selection_changed", source, row, 1);
      host_yell(h, "top actions",
                "Selected row changed; copy skipped");
      return 0;
    }
    n = proc_detail_build_lines(ae, lines, HOST_PROCESS_DETAIL_MAX_LINES);
    text[0] = '\0';
    for (i = 0; i < n; i++) {
      size_t ll = strlen(lines[i]);

      if (used + ll + 2 >= sizeof(text))
        break;
      memcpy(text + used, lines[i], ll);
      used += ll;
      text[used++] = '\n';
      text[used] = '\0';
    }
  }
  else {
    snprintf(text, sizeof(text), "%d", row->pid);
  }
  proc_row_attr(row, kind, sizeof(kind), profile, sizeof(profile), context,
                sizeof(context));
  ok = host_clipboard_prompt_set(h, text, strlen(text), "top-copy", source);
  proc_action_log_fields(h, "copy", ok ? "allowed" : "failed", ok, 1,
                         ok ? "" : "copy_failed", ok ? "allowed" : "denied",
                         ok ? "host_local" : "empty", source, kind, profile,
                         context, 1);
  if (ok) {
    char msg[96];

    snprintf(msg, sizeof(msg), "Copied %s",
             strcmp(mode, "detail") == 0 ? "detail" : "PID");
    host_yell(h, "top actions", msg);
    h->redraw_needed = 1;
  }
  return ok;
}

static int proc_request_confirm(Host *h, const char *prompt_kind,
                                const char *action, const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceProcessRow *row;
  char kind[32], profile[72], context[72];
  char target[512];

  if (!h || !h->svc)
    return 0;
  if (!proc_action_requires_cap(h, action, source))
    return 0;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_processes(ae)) {
    proc_action_log_fields(h, action, "failed", 0, 0, "processes_required",
                           "denied", "not_processes_view", source, "", "", "",
                           1);
    return 0;
  }
  row = proc_selected_row(ae, NULL);
  if (!row) {
    proc_action_log_fields(h, action, "stale", 0, 0, "stale_row", "noop",
                           "no_selection", source, "", "", "", 1);
    host_yell(h, "top actions", "No selected process row");
    return 0;
  }
  if (proc_row_out_of_scope(h, row))
    return proc_action_denied_scope(h, action, row, source);
  proc_row_attr(row, kind, sizeof(kind), profile, sizeof(profile), context,
                sizeof(context));
  snprintf(target, sizeof(target), "pid %d comm %.63s kind %s profile %s "
                                   "context %s", row->pid,
           row->comm ? row->comm : "", kind, profile, context);
  host_processes_action_reset(h);
  h->proc_action_kind = strcmp(prompt_kind, "process-focus-session") == 0 ? 1 : 2;
  snprintf(h->proc_action_row_id, sizeof(h->proc_action_row_id), "%s",
           row->id ? row->id : "");
  h->proc_action_pid = row->pid;
  h->proc_action_starttime = row->starttime;
  snprintf(h->proc_action_target_kind, sizeof(h->proc_action_target_kind), "%s",
           kind);
  snprintf(h->proc_action_target_profile,
           sizeof(h->proc_action_target_profile), "%s", profile);
  snprintf(h->proc_action_target_context,
           sizeof(h->proc_action_target_context), "%s", context);
  proc_action_log_fields(h, action, "confirm", 1, 1, "", "confirm", "review",
                         source, kind, profile, context, 1);
  host_prompt_open(h, prompt_kind, target, ae->id ? ae->id : "", "", "");
  return 1;
}

int host_processes_request_focus_session(Host *h, const char *source) {
  return proc_request_confirm(h, "process-focus-session", "focus-session",
                              source);
}

int host_processes_request_open_log(Host *h, const char *source) {
  return proc_request_confirm(h, "process-open-log", "open-log", source);
}

static int proc_parse_signal_input(const char *raw, int *out) {
  const char *p = raw ? raw : "";
  char digits[8];
  size_t n = 0;
  long v = 0;

  while (*p == ' ' || *p == '\t')
    p++;
  if (!*p) {
    *out = 15;
    return 1;
  }
  while (*p && *p != ' ' && *p != '\t') {
    if (*p < '0' || *p > '9' || n + 1 >= sizeof(digits))
      return 0;
    digits[n++] = *p++;
  }
  while (*p == ' ' || *p == '\t')
    p++;
  if (*p)
    return 0;
  digits[n] = '\0';
  v = strtol(digits, NULL, 10);
  if (v < 1 || v > 64)
    return 0;
  *out = (int)v;
  return 1;
}

int host_processes_request_signal(Host *h, const char *initial_signal,
                                  const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceProcessRow *row;
  char kind[32], profile[72], context[72];
  char target[512];
  char initial[32];

  if (!h || !h->svc)
    return 0;
  if (!proc_action_requires_cap(h, "signal", source))
    return 0;
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_processes(ae)) {
    proc_action_log_fields(h, "signal", "failed", 0, 0, "processes_required",
                           "denied", "not_processes_view", source, "", "", "",
                           1);
    return 0;
  }
  row = proc_selected_row(ae, NULL);
  if (!row) {
    /* If the selected row is not present in the current row window (for
     * example after scrolling away from it), select and reveal the very
     * first row before asking for the signal. */
    if (ae->processes.filtered_count <= 0 && ae->processes.n_rows <= 0) {
      proc_action_log_fields(h, "signal", "stale", 0, 0, "stale_row", "noop",
                             "no_selection", source, "", "", "", 1);
      host_yell(h, "top actions", "No selected process row");
      return 0;
    }
    if (host_processes_select(h, 0, 1, NULL, 0, source)) {
      host_reveal_selection(h);
      v = service_client_view(h->svc);
      ae = service_active_entry(v);
      if (ae && host_entry_is_processes(ae))
        row = proc_selected_row(ae, NULL);
    }
    if (!row) {
      proc_action_log_fields(h, "signal", "stale", 0, 0, "stale_row", "noop",
                             "no_selection", source, "", "", "", 1);
      host_yell(h, "top actions", "No selected process row");
      return 0;
    }
  }
  if (proc_row_out_of_scope(h, row))
    return proc_action_denied_scope(h, "signal", row, source);
  proc_row_attr(row, kind, sizeof(kind), profile, sizeof(profile), context,
                sizeof(context));
  if (row->comm && row->comm[0])
    snprintf(target, sizeof(target), "PID %d (%.63s)", row->pid, row->comm);
  else
    snprintf(target, sizeof(target), "PID %d", row->pid);
  snprintf(initial, sizeof(initial), "%s",
           initial_signal && initial_signal[0] ? initial_signal : "15");
  /* host_prompt_open for process-signal treats `initial` as the dim
   * placeholder (default "15"), leaving the editable text empty. */
  host_processes_action_reset(h);
  h->proc_action_kind = 3;
  snprintf(h->proc_action_row_id, sizeof(h->proc_action_row_id), "%s",
           row->id ? row->id : "");
  h->proc_action_pid = row->pid;
  h->proc_action_starttime = row->starttime;
  snprintf(h->proc_action_target_kind, sizeof(h->proc_action_target_kind), "%s",
           kind);
  snprintf(h->proc_action_target_profile,
           sizeof(h->proc_action_target_profile), "%s", profile);
  snprintf(h->proc_action_target_context,
           sizeof(h->proc_action_target_context), "%s", context);
  proc_action_log_fields(h, "signal", "confirm", 1, 1, "", "confirm", "review",
                         source, kind, profile, context, 1);
  host_prompt_open(h, "process-signal", target, ae->id ? ae->id : "", "",
                   initial);
  return 1;
}

int host_processes_signal_submit(Host *h, const char *text,
                                 const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceProcessRow *row;
  char target_kind[32], target_profile[72], target_context[72];
  char row_id[128];
  char esc[384];
  char fields[1024];
  int pid;
  long long starttime;
  int sig = 0;
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc)
    return 0;
  if (!proc_parse_signal_input(text, &sig)) {
    proc_action_log_fields(h, "signal", "invalid", 0, 0, "invalid_request",
                           "denied", "invalid_signal", source,
                           h->proc_action_target_kind,
                           h->proc_action_target_profile,
                           h->proc_action_target_context, 1);
    host_prompt_error_log(h, "invalid_signal");
    host_yell(h, "top actions", "Signal must be an integer 1-64");
    h->redraw_needed = 1;
    return 0;
  }
  snprintf(target_kind, sizeof(target_kind), "%s", h->proc_action_target_kind);
  snprintf(target_profile, sizeof(target_profile), "%s",
           h->proc_action_target_profile);
  snprintf(target_context, sizeof(target_context), "%s",
           h->proc_action_target_context);
  snprintf(row_id, sizeof(row_id), "%s", h->proc_action_row_id);
  pid = h->proc_action_pid;
  starttime = h->proc_action_starttime;
  host_prompt_clear(h, "submit");
  host_processes_action_reset(h);
  if (!host_processes_actions_granted(h)) {
    proc_action_log_fields(h, "signal", "denied", 0, 0, "capability_denied",
                           "denied", "missing_action_capability", source,
                           target_kind, target_profile, target_context, 1);
    host_yell(h, "top actions",
              "Process actions are unavailable for this window");
    return 0;
  }
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_processes(ae)) {
    proc_action_log_fields(h, "signal", "failed", 0, 0, "processes_required",
                           "denied", "not_processes_view", source, target_kind,
                           target_profile, target_context, 1);
    return 0;
  }
  row = proc_selected_row(ae, NULL);
  if (!row || !row_id[0] || (row->id && strcmp(row->id, row_id) != 0) ||
      row->pid != pid || row->starttime != starttime) {
    proc_action_log_fields(h, "signal", "stale", 0, 0, "stale_row", "noop",
                           "selection_changed", source, target_kind,
                           target_profile, target_context, 1);
    host_yell(h, "top actions",
              "Selected process row changed; no signal sent");
    h->redraw_needed = 1;
    return 0;
  }
  if (proc_row_out_of_scope(h, row))
    return proc_action_denied_scope(h, "signal", row, source);
  if (json_escape_string(row_id, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"signal\",\"row_id\":\"%s\",\"pid\":%d,"
           "\"starttime\":%lld,\"signal\":%d",
           esc, pid, starttime, sig);
  ok = host_send_window_request(h, "processes", fields);
  response_ok = ok && service_client_last_ok(h->svc);
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  proc_action_log_fields(h, "signal", response_ok ? "allowed" : "failed",
                         response_ok, response_ok, code,
                         response_ok ? "allowed" : "denied",
                         response_ok ? "applied" : "service_error", source,
                         target_kind, target_profile, target_context, 1);
  printf("info host_processes_signal action=signal source=%s signal=%d ok=%d "
         "response_ok=%d code=%s no_mutation=1\n",
         source && source[0] ? source : "window", sig, ok ? 1 : 0,
         response_ok ? 1 : 0, code ? code : "");
  fflush(stdout);
  if (response_ok) {
    char msg[64];

    snprintf(msg, sizeof(msg), "Sent signal %d", sig);
    host_yell(h, "top actions", msg);
    h->redraw_needed = 1;
  }
  return response_ok;
}

void host_processes_confirm_cancel(Host *h, const char *kind, int choice,
                                   const char *source) {
  const char *action = proc_action_name_for_kind(kind);
  char choicebuf[16];

  if (!h)
    return;
  snprintf(choicebuf, sizeof(choicebuf), "%s", choice == 0 ? "yes"
                                                          : (choice == 1 ? "no" : "cancel"));
  proc_action_log_fields(h, action, "noop", 1, 1, "", "noop", choicebuf,
                         source, h->proc_action_target_kind,
                         h->proc_action_target_profile,
                         h->proc_action_target_context, 1);
  host_processes_action_reset(h);
}

int host_processes_confirm_submit(Host *h, const char *kind,
                                  const char *source) {
  const ServiceView *v;
  const ServiceViewEntry *ae;
  const ServiceProcessRow *row;
  const char *action = proc_action_name_for_kind(kind);
  char target_kind[32], target_profile[72], target_context[72];
  char row_id[128];
  int pid;
  long long starttime;
  char esc[384];
  char fields[1024];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !action[0])
    return 0;
  snprintf(target_kind, sizeof(target_kind), "%s", h->proc_action_target_kind);
  snprintf(target_profile, sizeof(target_profile), "%s",
           h->proc_action_target_profile);
  snprintf(target_context, sizeof(target_context), "%s",
           h->proc_action_target_context);
  snprintf(row_id, sizeof(row_id), "%s", h->proc_action_row_id);
  pid = h->proc_action_pid;
  starttime = h->proc_action_starttime;
  host_prompt_clear(h, "submit");
  host_processes_action_reset(h);
  if (!host_processes_actions_granted(h)) {
    proc_action_log_fields(h, action, "denied", 0, 0, "capability_denied",
                           "denied", "missing_action_capability", source,
                           target_kind, target_profile, target_context, 1);
    host_yell(h, "top actions",
              "Process actions are unavailable for this window");
    return 0;
  }
  v = service_client_view(h->svc);
  ae = service_active_entry(v);
  if (!ae || !host_entry_is_processes(ae)) {
    proc_action_log_fields(h, action, "failed", 0, 0, "processes_required",
                           "denied", "not_processes_view", source, target_kind,
                           target_profile, target_context, 1);
    return 0;
  }
  row = proc_selected_row(ae, NULL);
  if (!row || !row_id[0] || (row->id && strcmp(row->id, row_id) != 0) ||
      row->pid != pid || row->starttime != starttime) {
    proc_action_log_fields(h, action, "stale", 0, 0, "stale_row", "noop",
                           "selection_changed", source, target_kind,
                           target_profile, target_context, 1);
    host_yell(h, "top actions", "Selected process row changed; no action taken");
    h->redraw_needed = 1;
    return 0;
  }
  if (proc_row_out_of_scope(h, row))
    return proc_action_denied_scope(h, action, row, source);
  if (json_escape_string(row_id, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields),
           "\"action\":\"%s\",\"row_id\":\"%s\",\"pid\":%d,\"starttime\":%lld",
           action, esc, pid, starttime);
  ok = host_send_window_request(h, "processes", fields);
  response_ok = ok && service_client_last_ok(h->svc);
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  proc_action_log_fields(h, action, response_ok ? "allowed" : "failed",
                         response_ok, response_ok, code,
                         response_ok ? "allowed" : "denied",
                         response_ok ? "applied" : "service_error", source,
                         target_kind, target_profile, target_context,
                         response_ok ? 0 : 1);
  if (response_ok) {
    if (strcmp(action, "open-log") == 0)
      proc_log_open_ui(h, source);
    h->redraw_needed = 1;
    host_reveal_selection(h);
  }
  return response_ok;
}
