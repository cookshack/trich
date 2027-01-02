/* Todo 131 host-local utility buffers: Describe Key + ASCII table.
 *
 * Host-only pane-local overlays: never mutate service context/views/seq,
 * never execute the described command, never write files, never persist.
 * Rendering/logs are control-free, bounded, UTF-8-safe and palette-aware. */
#include "host_internal.h"
#include "host_utility_views.h"

#include <math.h>

/* ---------- safe text / small helpers ---------- */

static void utility_safe_text(const char *in, char *out, size_t cap) {
  const char *s = in ? in : "";
  size_t len = strlen(s);
  size_t pos = 0;
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  while (pos < len && used + 1 < cap) {
    uint32_t cp = 0;
    int valid = 0;
    size_t n = host_utf8_decode(s, len, pos, &cp, &valid);

    if (n == 0)
      break;
    if (!valid || cp < 0x20 || cp == 0x7f || (cp >= 0x80 && cp < 0xa0)) {
      pos += n;
      continue;
    }
    if (used + n >= cap)
      break;
    memcpy(out + used, s + pos, n);
    used += n;
    pos += n;
  }
  out[used] = '\0';
}

static void utility_log_text(const char *in, char *out, size_t cap) {
  log_escape_text(in ? in : "", out, cap);
}

static void utility_pane_base_match(const Host *h, char *pane_id,
                                    char *base_view, int *base_nopane) {
  const ServiceView *v;
  const ServicePane *p;

  if (base_nopane)
    *base_nopane = 0;
  if (pane_id)
    pane_id[0] = '\0';
  if (base_view)
    base_view[0] = '\0';
  if (!h)
    return;
  if (!h->svc) {
    if (base_nopane)
      *base_nopane = 1;
    return;
  }
  v = service_client_view(h->svc);
  if (!v)
    return;
  p = service_active_pane(v);
  if (p) {
    if (pane_id && p->id)
      snprintf(pane_id, HOST_UTILITY_PANE_CAP, "%s", p->id);
    if (p->view && p->view[0] && base_view) {
      snprintf(base_view, HOST_UTILITY_VIEW_CAP, "%s", p->view);
      return;
    }
    if (base_nopane) {
      *base_nopane = 1;
      if (base_view && v->focus && v->focus[0])
        snprintf(base_view, HOST_UTILITY_VIEW_CAP, "%s", v->focus);
    }
    return;
  }
  if (v->n_panes == 0 && v->has_buffer) {
    if (base_nopane)
      *base_nopane = 1;
    if (base_view) {
      if (v->focus && v->focus[0])
        snprintf(base_view, HOST_UTILITY_VIEW_CAP, "%s", v->focus);
      else if (v->active_view && v->active_view[0])
        snprintf(base_view, HOST_UTILITY_VIEW_CAP, "%s", v->active_view);
      else if (v->buffer_name && v->buffer_name[0])
        snprintf(base_view, HOST_UTILITY_VIEW_CAP, "buffer:%s",
                 v->buffer_name);
    }
  }
}

static int utility_pane_matches_state(const Host *h, const char *pane,
                                      const char *base_view, int base_nopane,
                                      const ServicePane *p) {
  if (!h)
    return 0;
  if (!h->svc)
    return 1;
  if (base_nopane) {
    if (!p) {
      const ServiceView *v = service_client_view(h->svc);

      return v && v->n_panes == 0 && v->has_buffer;
    }
    if (pane && pane[0] && p->id && strcmp(pane, p->id) == 0)
      return 1;
    return 0;
  }
  return p && p->view && base_view && base_view[0] &&
         strcmp(p->view, base_view) == 0;
}

static void calendar_close_ui(Host *h, const char *source,
                              const char *action);
static void cuts_close_ui(Host *h, const char *source, const char *action);

static int utility_state_visible_on_active(const Host *h, const char *pane,
                                           const char *base_view,
                                           int base_nopane) {
  const ServiceView *v;
  const ServicePane *p;

  if (!h)
    return 0;
  if (!h->svc)
    return 1;
  v = service_client_view(h->svc);
  if (!v)
    return 0;
  if (v->n_panes > 0) {
    p = service_active_pane(v);
    if (!p)
      return 0;
    return utility_pane_matches_state(h, pane, base_view, base_nopane, p);
  }
  if (v->n_panes == 0 && v->has_buffer)
    return base_nopane ? 1 : 0;
  return 0;
}

int host_describe_key_view_active(const Host *h) {
  return h && h->describe_key_view.active;
}

int host_ascii_view_active(const Host *h) {
  return h && h->ascii_view.active;
}

int host_calendar_view_active(const Host *h) {
  return h && h->calendar_view.active;
}

int host_cuts_view_active(const Host *h) {
  return h && h->cuts_view.active;
}

int host_utility_active_kind(const Host *h) {
  if (!h)
    return 0;
  if (h->describe_key_view.active)
    return HOST_UTILITY_KIND_DESCRIBE_KEY;
  if (h->ascii_view.active)
    return HOST_UTILITY_KIND_ASCII;
  if (h->calendar_view.active)
    return HOST_UTILITY_KIND_CALENDAR;
  if (h->cuts_view.active)
    return HOST_UTILITY_KIND_CUTS;
  return 0;
}

const char *host_utility_kind_name(int kind) {
  if (kind == HOST_UTILITY_KIND_DESCRIBE_KEY)
    return "describe-key";
  if (kind == HOST_UTILITY_KIND_ASCII)
    return "ascii";
  if (kind == HOST_UTILITY_KIND_CALENDAR)
    return "calendar";
  if (kind == HOST_UTILITY_KIND_CUTS)
    return "cuts";
  return "";
}

static int describe_key_visible_on_active(const Host *h) {
  const HostDescribeKeyView *d = h ? &h->describe_key_view : NULL;

  if (!d || !d->active)
    return 0;
  return utility_state_visible_on_active(h, d->pane, d->base_view,
                                         d->base_nopane);
}

static int ascii_visible_on_active(const Host *h) {
  const HostAsciiView *a = h ? &h->ascii_view : NULL;

  if (!a || !a->active)
    return 0;
  return utility_state_visible_on_active(h, a->pane, a->base_view,
                                         a->base_nopane);
}

static int calendar_visible_on_active(const Host *h) {
  const HostCalendarView *c = h ? &h->calendar_view : NULL;

  if (!c || !c->active)
    return 0;
  return utility_state_visible_on_active(h, c->pane, c->base_view,
                                         c->base_nopane);
}

static int cuts_visible_on_active(const Host *h) {
  const HostCutsView *c = h ? &h->cuts_view : NULL;

  if (!c || !c->active)
    return 0;
  return utility_state_visible_on_active(h, c->pane, c->base_view,
                                         c->base_nopane);
}

int host_utility_on_active_pane(const Host *h) {
  return describe_key_visible_on_active(h) || ascii_visible_on_active(h) ||
         calendar_visible_on_active(h) || cuts_visible_on_active(h);
}

int host_utility_modal_active(const Host *h) {
  return h && (h->describe_key_view.active || h->ascii_view.active ||
               h->calendar_view.active || h->cuts_view.active);
}

static int describe_key_visible_on_pane(const Host *h,
                                        const ServicePane *p) {
  const HostDescribeKeyView *d = h ? &h->describe_key_view : NULL;

  if (!d || !d->active)
    return 0;
  return utility_pane_matches_state(h, d->pane, d->base_view,
                                    d->base_nopane, p);
}

static int ascii_visible_on_pane(const Host *h, const ServicePane *p) {
  const HostAsciiView *a = h ? &h->ascii_view : NULL;

  if (!a || !a->active)
    return 0;
  return utility_pane_matches_state(h, a->pane, a->base_view,
                                    a->base_nopane, p);
}

static int calendar_visible_on_pane(const Host *h, const ServicePane *p) {
  const HostCalendarView *c = h ? &h->calendar_view : NULL;

  if (!c || !c->active)
    return 0;
  return utility_pane_matches_state(h, c->pane, c->base_view,
                                    c->base_nopane, p);
}

static int cuts_visible_on_pane(const Host *h, const ServicePane *p) {
  const HostCutsView *c = h ? &h->cuts_view : NULL;

  if (!c || !c->active)
    return 0;
  return utility_pane_matches_state(h, c->pane, c->base_view,
                                    c->base_nopane, p);
}

int host_utility_view_visible_on_pane(const Host *h,
                                      const ServicePane *p) {
  return describe_key_visible_on_pane(h, p) || ascii_visible_on_pane(h, p) ||
         calendar_visible_on_pane(h, p) || cuts_visible_on_pane(h, p);
}

const char *host_utility_modeline_label(const Host *h,
                                        const ServicePane *p) {
  if (!h)
    return NULL;
  if (!p) {
    if (describe_key_visible_on_active(h))
      return "Describe Key";
    if (ascii_visible_on_active(h))
      return "ASCII";
    if (calendar_visible_on_active(h))
      return "Calendar";
    if (cuts_visible_on_active(h))
      return "Cuts";
    return NULL;
  }
  if (describe_key_visible_on_pane(h, p))
    return "Describe Key";
  if (ascii_visible_on_pane(h, p))
    return "ASCII";
  if (calendar_visible_on_pane(h, p))
    return "Calendar";
  if (cuts_visible_on_pane(h, p))
    return "Cuts";
  return NULL;
}

static int utility_body_rows(const Host *h, const ServicePane *p) {
  int rows;

  if (!h)
    return 1;
  if (p) {
    rows = host_pane_content_rows(h, p);
    if (rows < 1)
      rows = 1;
    return rows;
  }
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    p = v ? service_active_pane(v) : NULL;
    if (p) {
      rows = host_pane_content_rows(h, p);
      if (rows < 1)
        rows = 1;
      return rows;
    }
  }
  rows = host_local_content_rows(h);
  if (rows < 1)
    rows = 1;
  return rows;
}

static const ServicePane *utility_target_pane(const Host *h,
                                              const char *pane,
                                              const char *base_view,
                                              int base_nopane) {
  const ServiceView *v;
  int i;

  if (!h || !h->svc)
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  if (v->n_panes > 0) {
    const ServicePane *ap = service_active_pane(v);

    if (ap && utility_pane_matches_state(h, pane, base_view, base_nopane, ap))
      return ap;
    for (i = 0; i < v->n_panes; i++) {
      const ServicePane *p = &v->panes[i];

      if (utility_pane_matches_state(h, pane, base_view, base_nopane, p))
        return p;
    }
  }
  return NULL;
}

/* ---------- Describe Key view ---------- */

static int describe_key_build_lines(const Host *h,
                                    char lines[][HOST_UTILITY_LINE_CAP],
                                    int max) {
  const HostDescribeKeyView *d = h ? &h->describe_key_view : NULL;
  char key[256];
  char cmd[256];
  char desc[512];
  char ctx[64];
  char mode[64];
  char surf[96];
  char file[256];
  char symbol[128];
  char linebuf[32];
  int n = 0;

  if (!d || !lines || max <= 0)
    return 0;
  utility_safe_text(d->key[0] ? d->key : "?", key, sizeof(key));
  utility_safe_text(d->found && d->command[0] ? d->command : "(unbound)", cmd,
                    sizeof(cmd));
  utility_safe_text(d->found && d->description[0] ? d->description
                                                  : "(unavailable)",
                    desc, sizeof(desc));
  utility_safe_text(d->context[0] ? d->context : "unavailable", ctx,
                    sizeof(ctx));
  utility_safe_text(d->mode[0] ? d->mode : "unavailable", mode, sizeof(mode));
  utility_safe_text(d->found && d->surface[0] ? d->surface : "(unavailable)",
                    surf, sizeof(surf));
  utility_safe_text(d->source_file[0] ? d->source_file : "(unavailable)",
                    file, sizeof(file));
  utility_safe_text(d->source_symbol[0] ? d->source_symbol
                                        : "(unavailable)",
                    symbol, sizeof(symbol));
  if (d->source_line > 0)
    snprintf(linebuf, sizeof(linebuf), "%d", d->source_line);
  else
    snprintf(linebuf, sizeof(linebuf), "%s", "(unavailable)");
#define DESKEY_ADD(...)                                                       \
  do {                                                                        \
    if (n < max)                                                              \
      snprintf(lines[n++], HOST_UTILITY_LINE_CAP, __VA_ARGS__);               \
  } while (0)
  DESKEY_ADD("Key: %s", key);
  DESKEY_ADD("Command: %s", cmd);
  DESKEY_ADD("Description: %s", desc);
  DESKEY_ADD("Found: %s", d->found ? "yes" : "no");
  DESKEY_ADD("Context: %s", ctx);
  DESKEY_ADD("Mode: %s", mode);
  DESKEY_ADD("Surface: %s", surf);
  DESKEY_ADD("Source File: %s", file);
  DESKEY_ADD("Source Line: %s", linebuf);
  DESKEY_ADD("Source Symbol: %s", symbol);
  DESKEY_ADD("Binding s: source");
  if (d->action_status[0]) {
    char status[256];

    utility_safe_text(d->action_status, status, sizeof(status));
    DESKEY_ADD("Status: %s", status);
  }
#undef DESKEY_ADD
  return n;
}

static void describe_key_log_lines(const Host *h, const char *source) {
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int n;
  int i;

  n = h && h->describe_key_view.active
          ? describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES)
          : 0;
  for (i = 0; i < n; i++) {
    char esc[HOST_UTILITY_LINE_CAP * 2];

    utility_log_text(lines[i], esc, sizeof(esc));
    printf("info describe_key_line index=%d text=\"%s\" source=%s\n", i, esc,
           source ? source : "");
  }
  fflush(stdout);
}

static void describe_key_clamp_scroll(Host *h, int n, int *scroll_out,
                                      int *rows_out) {
  const HostDescribeKeyView *d = h ? &h->describe_key_view : NULL;
  const ServicePane *p = d ? utility_target_pane(h, d->pane, d->base_view,
                                                 d->base_nopane)
                           : NULL;
  int rows = utility_body_rows(h, p);
  int max_scroll = n > rows ? n - rows : 0;

  if (h) {
    if (h->describe_key_view.scroll < 0)
      h->describe_key_view.scroll = 0;
    if (h->describe_key_view.scroll > max_scroll)
      h->describe_key_view.scroll = max_scroll;
  }
  if (scroll_out)
    *scroll_out = h ? h->describe_key_view.scroll : 0;
  if (rows_out)
    *rows_out = rows;
}

static void describe_key_source_info(const Host *h, const HostCommand *cmd,
                                     HostDescribeKeyView *d) {
  d->source_file[0] = '\0';
  d->source_line = 0;
  d->source_symbol[0] = '\0';
  if (!cmd)
    return;
  host_command_source_info(h, cmd, d->source_file, sizeof(d->source_file),
                           &d->source_line, d->source_symbol,
                           sizeof(d->source_symbol));
}

void host_describe_key_view_update(Host *h, const char *key,
                                   const HostCommand *cmd,
                                   const char *surface,
                                   const char *context,
                                   const char *source) {
  HostDescribeKeyView *d;
  const char *src = source && source[0] ? source : "key";
  char esc_key[512];
  char esc_cmd[512];
  char esc_desc[HOST_UTILITY_DESC_CAP * 2];
  char esc_file[512];
  char esc_surf[256];
  char surface_modes[HOST_UTILITY_META_CAP];
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int n;
  int scroll;
  int rows;
  int was_active;
  int reused;
  int same;
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane = 0;
  int found = cmd != NULL;

  if (!h)
    return;
  d = &h->describe_key_view;
  if (h->ascii_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, src, "close");
  if (h->calendar_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, src, "close");
  utility_pane_base_match(h, pane, base_view, &base_nopane);
  if (h->svc && !base_view[0] && !base_nopane) {
    printf("info describe_key_view_open ok=0 active=0 reason=no_pane "
           "key=\"\" command=\"\" source=%s no_mutation=1\n",
           src);
    fflush(stdout);
    return;
  }
  was_active = d->active;
  reused = d->initialized ? 1 : 0;
  same = reused && strcmp(d->key, key ? key : "") == 0 &&
         ((d->found && found && strcmp(d->command, cmd->name) == 0) ||
          (!d->found && !found));
  snprintf(d->key, sizeof(d->key), "%s", key ? key : "");
  snprintf(d->command, sizeof(d->command), "%s",
           found && cmd->name ? cmd->name : "");
  snprintf(d->description, sizeof(d->description), "%s",
           found && cmd->description ? cmd->description : "");
  snprintf(d->context, sizeof(d->context), "%s",
           context && context[0] ? context : (h->svc ? "service" : "core"));
  snprintf(d->mode, sizeof(d->mode), "%s",
           surface && surface[0] ? surface : "unknown");
  surface_modes[0] = '\0';
  if (cmd)
    host_command_modes_text(cmd, surface_modes, sizeof(surface_modes));
  snprintf(d->surface, sizeof(d->surface), "%s", surface_modes);
  d->found = found;
  describe_key_source_info(h, cmd, d);
  d->action_status[0] = '\0';
  snprintf(d->pane, sizeof(d->pane), "%s", pane);
  snprintf(d->base_view, sizeof(d->base_view), "%s", base_view);
  d->base_nopane = base_nopane;
  d->active = 1;
  d->initialized = 1;
  d->suppress_close = 0;
  /* The Describe Key result buffer owns its own key/command summary; drop the
   * legacy echo-area report so draw_status does not duplicate it. */
  h->host_describe_status[0] = '\0';
  if (!was_active || !same) {
    if (h->svc && d->base_nopane)
      d->scroll = 0;
    else if (!reused || !same)
      d->scroll = 0;
  }
  n = describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES);
  d->last_lines = n;
  describe_key_clamp_scroll(h, n, &scroll, &rows);
  utility_log_text(d->key, esc_key, sizeof(esc_key));
  utility_log_text(d->command, esc_cmd, sizeof(esc_cmd));
  utility_log_text(d->description, esc_desc, sizeof(esc_desc));
  utility_log_text(d->source_file, esc_file, sizeof(esc_file));
  utility_log_text(d->surface, esc_surf, sizeof(esc_surf));
  printf("info describe_key_view_open ok=1 active=1 pane=%s key=\"%s\" "
         "command=\"%s\" desc=\"%s\" context=%s mode=%s surface=%s found=%d "
         "source_file=\"%s\" source_line=%s source_available=%d "
         "s_binding=source reused=%d refreshed=%d lines=%d scroll=%d rows=%d "
         "source=%s no_mutation=1\n",
         d->pane, esc_key, esc_cmd, esc_desc, d->context, d->mode, esc_surf,
         found, esc_file,
         d->source_line > 0 ? "available" : "unavailable",
         d->source_file[0] ? 1 : 0, reused, same ? 1 : 0, n, scroll, rows, src);
  fflush(stdout);
  describe_key_log_lines(h, src);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
}

int host_describe_key_view_refresh(Host *h, const char *source) {
  HostDescribeKeyView *d;
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int n;
  int scroll;
  int rows;

  if (!h || !h->describe_key_view.active)
    return 0;
  d = &h->describe_key_view;
  n = describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES);
  d->last_lines = n;
  describe_key_clamp_scroll(h, n, &scroll, &rows);
  printf("info describe_key_view_refresh ok=1 pane=%s key_len=%zu "
         "command=\"%s\" found=%d lines=%d scroll=%d rows=%d source=%s "
         "no_mutation=1\n",
         d->pane, strlen(d->key), d->command, d->found, n, scroll, rows,
         source ? source : "");
  fflush(stdout);
  describe_key_log_lines(h, source ? source : "refresh");
  h->redraw_needed = 1;
  return 1;
}

int host_describe_key_view_scroll_by(Host *h, int delta,
                                     const char *source) {
  HostDescribeKeyView *d;
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int n;
  int rows;
  int before;
  int max_scroll;

  if (!h || !h->describe_key_view.active || delta == 0)
    return 0;
  d = &h->describe_key_view;
  n = describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES);
  describe_key_clamp_scroll(h, n, NULL, &rows);
  max_scroll = n > rows ? n - rows : 0;
  before = d->scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    d->scroll = (int)want;
  }
  printf("info describe_key_view_scroll action=scroll delta=%d lines=%d "
         "scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d source=%s "
         "no_mutation=1\n",
         delta, n, d->scroll, before, rows, max_scroll,
         d->scroll != before ? 1 : 0, source ? source : "");
  fflush(stdout);
  if (d->scroll != before)
    h->redraw_needed = 1;
  return d->scroll != before;
}

int host_describe_key_view_page_key(Host *h, const char *seq,
                                    const char *source) {
  int body;
  int dir;

  if (!h || !h->describe_key_view.active || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = utility_body_rows(h, utility_target_pane(h,
                                                  h->describe_key_view.pane,
                                                  h->describe_key_view.base_view,
                                                  h->describe_key_view.base_nopane));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_describe_key_view_scroll_by(h, dir > 0 ? body : -body,
                                   source ? source : "key");
  return 1;
}

int host_describe_key_view_source(Host *h, const char *source) {
  HostDescribeKeyView *d;
  const char *src = source && source[0] ? source : "key";
  char esc_key[512];
  char esc_cmd[512];
  char esc_file[512];
  char fields[1024];
  int ok = 0;
  int response_ok = 0;
  const char *code = "";
  int no_source = 0;

  if (!h || !h->describe_key_view.active) {
    printf("info describe_key_source action=source key=\"\" command=\"\" "
           "file=\"\" line=unavailable ok=0 result=noop reason=no_view "
           "source=%s no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  if (!host_utility_on_active_pane(h)) {
    printf("info describe_key_source action=source key=\"\" command=\"\" "
           "file=\"\" line=unavailable ok=0 result=noop reason=not_visible "
           "source=%s no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  d = &h->describe_key_view;
  utility_log_text(d->key, esc_key, sizeof(esc_key));
  utility_log_text(d->command, esc_cmd, sizeof(esc_cmd));
  utility_log_text(d->source_file, esc_file, sizeof(esc_file));
  if (!d->found || !d->source_file[0]) {
    no_source = 1;
    snprintf(d->action_status, sizeof(d->action_status), "%s",
             "Source unavailable");
    printf("info describe_key_source action=source key=\"%s\" command=\"%s\" "
           "file=\"\" line=unavailable ok=0 result=noop reason=no_source "
           "source=%s no_mutation=1\n",
           esc_key, esc_cmd, src);
    fflush(stdout);
    h->redraw_needed = 1;
    return 0;
  }
  if (!h->svc) {
    snprintf(d->action_status, sizeof(d->action_status), "%s",
             "Source unavailable (no service)");
    printf("info describe_key_source action=source key=\"%s\" command=\"%s\" "
           "file=\"%s\" line=%s ok=0 result=noop reason=no_service source=%s "
           "no_mutation=1\n",
           esc_key, esc_cmd, esc_file,
           d->source_line > 0 ? "available" : "unavailable", src);
    fflush(stdout);
    h->redraw_needed = 1;
    return 0;
  }
  {
    char esc_path[HOST_UTILITY_SOURCE_CAP * 2 + 4];

    if (json_escape_string(d->source_file, esc_path, sizeof(esc_path)) != 0) {
      snprintf(d->action_status, sizeof(d->action_status), "%s",
               "Source unavailable");
      printf("info describe_key_source action=source key=\"%s\" command=\"%s\" "
             "file=\"%s\" line=unavailable ok=0 result=noop "
             "reason=invalid_path source=%s no_mutation=1\n",
             esc_key, esc_cmd, esc_file, src);
      fflush(stdout);
      h->redraw_needed = 1;
      return 0;
    }
    snprintf(fields, sizeof(fields),
             "\"path\":\"%s\",\"line\":%d,\"col\":1,\"replace\":true",
             esc_path, d->source_line > 0 ? d->source_line : 1);
    ok = host_send_window_request(h, "open-file", fields);
    response_ok = ok && service_client_last_ok(h->svc) ? 1 : 0;
    code = ok ? service_client_last_code(h->svc) : "send_failed";
  }
  if (ok && response_ok)
    snprintf(d->action_status, sizeof(d->action_status),
             "Opened source: %s", d->source_file);
  else
    snprintf(d->action_status, sizeof(d->action_status), "%s",
             "Source open failed");
  printf("info describe_key_source action=source key=\"%s\" command=\"%s\" "
         "file=\"%s\" line=%s ok=%d response_ok=%d code=%s source=%s%s\n",
         esc_key, esc_cmd, esc_file,
         d->source_line > 0 ? "available" : "unavailable", ok, response_ok,
         code ? code : "", src,
         ok && response_ok ? "" : " no_mutation=1");
  fflush(stdout);
  h->redraw_needed = 1;
  (void)no_source;
  return ok && response_ok;
}

static void describe_key_close_ui(Host *h, const char *source,
                                  const char *action) {
  HostDescribeKeyView *d = h ? &h->describe_key_view : NULL;
  const char *act = action ? action : "close";
  int bury = strcmp(act, "bury") == 0;

  if (!h || !d || !d->active)
    return;
  printf("info describe_key_view_close action=%s pane=%s key_len=%zu "
         "command=\"%s\" lines=%d scroll=%d source=%s\n",
         act, d->pane, strlen(d->key), d->command, d->last_lines, d->scroll,
         source ? source : "");
  fflush(stdout);
  d->active = 0;
  d->suppress_close = 0;
  h->host_describe_status[0] = '\0';
  if (!bury) {
    d->initialized = 0;
    d->scroll = 0;
    d->last_lines = 0;
    d->key[0] = '\0';
    d->command[0] = '\0';
    d->description[0] = '\0';
    d->context[0] = '\0';
    d->mode[0] = '\0';
    d->surface[0] = '\0';
    d->found = 0;
    d->source_file[0] = '\0';
    d->source_line = 0;
    d->source_symbol[0] = '\0';
    d->action_status[0] = '\0';
    d->base_view[0] = '\0';
    d->pane[0] = '\0';
    d->base_nopane = 0;
  }
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
}

int host_describe_key_view_key(Host *h, const char *seq) {
  int body;

  if (!h || !h->describe_key_view.active || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    describe_key_close_ui(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    describe_key_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "s") == 0) {
    (void)host_execute_named(h, "source", "key", "run");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_describe_key_view_refresh(h, "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_describe_key_view_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_describe_key_view_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_describe_key_view_page_key(h, seq, "key"))
    return 1;
  body = utility_body_rows(h, utility_target_pane(h,
                                                  h->describe_key_view.pane,
                                                  h->describe_key_view.base_view,
                                                  h->describe_key_view.base_nopane));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_describe_key_view_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_describe_key_view_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_describe_key_view_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_describe_key_view_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_describe_key_view_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h || !split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "status") == 0) {
    const HostDescribeKeyView *d = &h->describe_key_view;
    char esc_key[512];
    char esc_cmd[512];

    utility_log_text(d->key, esc_key, sizeof(esc_key));
    utility_log_text(d->command, esc_cmd, sizeof(esc_cmd));
    if (!d->active) {
      printf("info describe_key_view_status active=0 pane= key=\"\" "
             "command=\"\" found=0 lines=0 scroll=0 rows=%d source=script\n",
             utility_body_rows(h, NULL));
      fflush(stdout);
    }
    else {
      char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
      int n = describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES);
      int scroll = 0;
      int rows = 0;

      describe_key_clamp_scroll(h, n, &scroll, &rows);
      printf("info describe_key_view_status active=1 pane=%s key=\"%s\" "
             "command=\"%s\" found=%d source_available=%d lines=%d scroll=%d "
             "rows=%d source=script\n",
             d->pane, esc_key, esc_cmd, d->found,
             d->source_file[0] ? 1 : 0, n, scroll, rows);
      fflush(stdout);
      describe_key_log_lines(h, "script");
    }
  }
  else if (strcmp(action, "close") == 0)
    describe_key_close_ui(h, "script", "close");
  else if (strcmp(action, "bury") == 0)
    describe_key_close_ui(h, "script", "bury");
  else if (strcmp(action, "source") == 0)
    (void)host_describe_key_view_source(h, "script");
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0)
    (void)host_describe_key_view_refresh(h, "script");
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0)
    host_describe_key_view_scroll_by(h, 1, "script");
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0)
    host_describe_key_view_scroll_by(h, -1, "script");
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body = utility_body_rows(h, utility_target_pane(h,
                                                       h->describe_key_view.pane,
                                                       h->describe_key_view.base_view,
                                                       h->describe_key_view.base_nopane));

    if (body > 1)
      body--;
    if (body < 1)
      body = 1;
    host_describe_key_view_scroll_by(
        h, strcmp(action, "page-down") == 0 ? body : -body, "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0)
    host_describe_key_view_scroll_by(h, -0x7fffffff, "script");
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0)
    host_describe_key_view_scroll_by(h, 0x7fffffff, "script");
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}

/* ---------- ASCII table view ---------- */

typedef struct {
  const char *acro;
  const char *long_name;
  const char *spec;
} AsciiControl;

static const AsciiControl ascii_controls[32] = {
  { "NUL", "Null", "\\0" },
  { "SOH", "Start of Heading", "" },
  { "STX", "Start of Text", "" },
  { "ETX", "End of Text", "" },
  { "EOT", "End of Transmission", "" },
  { "ENQ", "Enquiry", "" },
  { "ACK", "Acknowledgement", "" },
  { "BEL", "Bell", "\\a" },
  { "BS", "Backspace", "\\b" },
  { "HT", "Horizontal Tab", "\\t" },
  { "LF", "Line Feed", "\\n" },
  { "VT", "Vertical Tab", "\\v" },
  { "FF", "Form Feed", "\\f" },
  { "CR", "Carriage Return", "\\r" },
  { "SO", "Shift Out", "" },
  { "SI", "Shift In", "" },
  { "DLE", "Data Link Escape", "" },
  { "DC1", "Device Control 1 (XON)", "" },
  { "DC2", "Device Control 2", "" },
  { "DC3", "Device Control 3 (XOFF)", "" },
  { "DC4", "Device Control 4", "" },
  { "NAK", "Negative Acknowledgement", "" },
  { "SYN", "Synchronous Idle", "" },
  { "ETB", "End of Transmission Block", "" },
  { "CAN", "Cancel", "" },
  { "EM", "End of Medium", "" },
  { "SUB", "Substitute", "" },
  { "ESC", "Escape", "\\e" },
  { "FS", "File Separator", "" },
  { "GS", "Group Separator", "" },
  { "RS", "Record Separator", "" },
  { "US", "Unit Separator", "" }
};

void host_ascii_char_acro(int code, char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (code < 0 || code > 127)
    return;
  if (code < 32)
    snprintf(out, cap, "%s", ascii_controls[code].acro);
  else if (code == 127)
    snprintf(out, cap, "%s", "DEL");
  else {
    out[0] = (char)code;
    out[1] = '\0';
  }
}

void host_ascii_char_ctrl(int code, char *out, size_t cap) {
  char c;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (code < 0 || code >= 32)
    return;
  c = (char)(code + '@');
  if (c >= 'A' && c <= 'Z')
    c = (char)(c - 'A' + 'a');
  snprintf(out, cap, "C-%c", c);
}

void host_ascii_char_spec(int code, char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (code < 0 || code >= 32)
    return;
  snprintf(out, cap, "%s", ascii_controls[code].spec);
}

void host_ascii_char_long(int code, char *out, size_t cap) {
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (code < 0 || code >= 32)
    return;
  snprintf(out, cap, "%s", ascii_controls[code].long_name);
}

void host_ascii_binary(int code, char *out, size_t cap) {
  char tmp[16];
  int i = 0;
  unsigned int v = (unsigned int)code & 0x7f;
  int started = 0;
  size_t used = 0;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (v == 0) {
    snprintf(out, cap, "%s", "0");
    return;
  }
  for (int bit = 6; bit >= 0; bit--) {
    int on = (v >> bit) & 1;

    if (!started && !on)
      continue;
    started = 1;
    if (i + 1 < (int)sizeof(tmp))
      tmp[i++] = (char)('0' + on);
  }
  tmp[i] = '\0';
  for (int j = 0; j < i && used + 1 < cap; j++)
    out[used++] = tmp[j];
  out[used] = '\0';
}

int host_ascii_groups_per_row(int verbose, int avail_cols) {
  int group_w = verbose ? 56 : 14;
  int gap_w = 2;

  if (avail_cols >= 4 * group_w + 3 * gap_w)
    return 4;
  if (avail_cols >= 2 * group_w + gap_w)
    return 2;
  return 1;
}

static void ascii_format_group(int verbose, int code, char *out,
                               size_t cap) {
  char d[16];
  char h[16];
  char b[16];
  char o[16];
  char c[8];
  char ctrl[16];
  char spec[8];
  char lng[64];

  snprintf(d, sizeof(d), "%d", code);
  snprintf(h, sizeof(h), "%x", code);
  snprintf(o, sizeof(o), "%o", code);
  host_ascii_binary(code, b, sizeof(b));
  host_ascii_char_acro(code, c, sizeof(c));
  host_ascii_char_ctrl(code, ctrl, sizeof(ctrl));
  host_ascii_char_spec(code, spec, sizeof(spec));
  host_ascii_char_long(code, lng, sizeof(lng));
  if (verbose) {
    char longpad[80];

    snprintf(longpad, sizeof(longpad), "%-26s", lng);
    /* Trim trailing spaces so log lines stay tidy. */
    {
      size_t ll = strlen(longpad);

      while (ll > 0 && longpad[ll - 1] == ' ')
        longpad[--ll] = '\0';
    }
    snprintf(out, cap, "%3s %2s %7s %3s %-3s %-3s %-2s %s", d, h, b, o, c,
             ctrl, spec, longpad);
  }
  else {
    snprintf(out, cap, "%3s %2s %3s %-3s", d, h, o, c);
  }
}

void host_ascii_header_text(int verbose, int groups_per_row, int block,
                            char *out, size_t cap) {
  char one[128];
  int g;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (verbose)
    snprintf(one, sizeof(one), "%3s %2s %7s %3s %-3s %-3s %-2s %-26s", "D",
             "H", "B", "O", "C", "ctrl", "spec", "long");
  else
    snprintf(one, sizeof(one), "%3s %2s %3s %-3s", "D", "H", "O", "C");
  for (g = 0; g < groups_per_row; g++) {
    size_t used = strlen(out);
    int idx = block * groups_per_row + g;

    (void)idx;
    if (g > 0 && used + 2 < cap) {
      memcpy(out + used, "  ", 2);
      used += 2;
      out[used] = '\0';
    }
    if (used + strlen(one) + 1 <= cap)
      snprintf(out + used, cap - used, "%s", one);
  }
  {
    size_t ll = strlen(out);

    while (ll > 0 && out[ll - 1] == ' ')
      out[--ll] = '\0';
  }
}

void host_ascii_row_text(int verbose, int row, int groups_per_row, int block,
                         char *out, size_t cap) {
  int g;
  int grid = groups_per_row > 0 ? groups_per_row : 4;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (row < 0 || row > 31)
    return;
  for (g = 0; g < grid; g++) {
    char group[192];
    size_t used = strlen(out);
    int code = row + 32 * (block * grid + g);

    if (code < 0 || code > 127)
      continue;
    ascii_format_group(verbose, code, group, sizeof(group));
    if (g > 0 && used + 2 < cap) {
      memcpy(out + used, "  ", 2);
      used += 2;
      out[used] = '\0';
    }
    if (used + strlen(group) + 1 <= cap)
      snprintf(out + used, cap - used, "%s", group);
  }
  {
    size_t ll = strlen(out);

    while (ll > 0 && out[ll - 1] == ' ')
      out[--ll] = '\0';
  }
}

static int ascii_pane_cols(const Host *h, const ServicePane *p, int x0,
                           int x1) {
  int cols = 0;

  if (p)
    cols = host_pane_content_cols_for(h, p, NULL);
  if (cols <= 0 && h && h->cell_w > 0.0)
    cols = (int)floor((double)(x1 - x0) / h->cell_w);
  if (cols <= 0 && h)
    cols = h->vis_cols > 0 ? h->vis_cols : 80;
  return cols;
}

static int ascii_build_lines_for_width(const Host *h, int verbose, int cols,
                                       char lines[][HOST_UTILITY_LINE_CAP],
                                       int max, int *lines_out,
                                       int *groups_out) {
  int gpr = host_ascii_groups_per_row(verbose, cols);
  int blocks = 4 / gpr;
  int n = 0;
  int b;
  int r;

  if (!lines || max <= 0)
    return 0;
  for (b = 0; b < blocks; b++) {
    char hdr[512];

    host_ascii_header_text(verbose, gpr, b, hdr, sizeof(hdr));
    if (n < max)
      snprintf(lines[n++], HOST_UTILITY_LINE_CAP, "%s", hdr);
    for (r = 0; r < 32; r++) {
      char row[HOST_UTILITY_LINE_CAP];

      host_ascii_row_text(verbose, r, gpr, b, row, sizeof(row));
      if (n < max)
        snprintf(lines[n++], HOST_UTILITY_LINE_CAP, "%s", row);
    }
  }
  if (lines_out)
    *lines_out = n;
  if (groups_out)
    *groups_out = gpr;
  (void)h;
  return n;
}

static void ascii_log_lines(Host *h, int verbose, int cols, const char *source) {
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int n = 0;
  int gpr = 1;
  int i;

  ascii_build_lines_for_width(h, verbose, cols, lines,
                              HOST_UTILITY_MAX_LINES, &n, &gpr);
  for (i = 0; i < n; i++) {
    char esc[HOST_UTILITY_LINE_CAP * 2];

    utility_log_text(lines[i], esc, sizeof(esc));
    printf("info ascii_line index=%d verbose=%d group_cols=%d text=\"%s\" "
           "source=%s\n",
           i, verbose ? 1 : 0, gpr, esc, source ? source : "");
  }
  fflush(stdout);
}

static int ascii_pane_width(const Host *h, const HostAsciiView *a) {
  const ServicePane *p = utility_target_pane(h, a->pane, a->base_view,
                                             a->base_nopane);

  if (p)
    return ascii_pane_cols(h, p, 0, 0);
  if (h && h->cell_w > 0.0) {
    int w = h->width * (h->scale > 0 ? h->scale : 1) - 2 * h->margin_px;
    int cols = (int)floor((double)w / h->cell_w);

    if (cols > 0)
      return cols;
  }
  return h && h->vis_cols > 0 ? h->vis_cols : 80;
}

static void ascii_clamp_scroll(Host *h, int *scroll_out, int *rows_out,
                               int *lines_out) {
  HostAsciiView *a = h ? &h->ascii_view : NULL;
  const ServicePane *p = a ? utility_target_pane(h, a->pane, a->base_view,
                                                 a->base_nopane)
                           : NULL;
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int cols;
  int n = 0;
  int rows = utility_body_rows(h, p);
  int max_scroll;

  if (!a) {
    if (scroll_out)
      *scroll_out = 0;
    if (rows_out)
      *rows_out = 1;
    if (lines_out)
      *lines_out = 0;
    return;
  }
  cols = ascii_pane_width(h, a);
  ascii_build_lines_for_width(h, a->verbose, cols, lines,
                              HOST_UTILITY_MAX_LINES, &n, NULL);
  max_scroll = n > rows ? n - rows : 0;
  if (a->scroll < 0)
    a->scroll = 0;
  if (a->scroll > max_scroll)
    a->scroll = max_scroll;
  a->last_lines = n;
  if (scroll_out)
    *scroll_out = a->scroll;
  if (rows_out)
    *rows_out = rows;
  if (lines_out)
    *lines_out = n;
}

int host_ascii_view_open(Host *h, const char *source) {
  HostAsciiView *a;
  const char *src = source && source[0] ? source : "command";
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane = 0;
  int was_initialized;
  int was_active;
  int scroll = 0;
  int rows = 0;
  int n = 0;
  int cols;
  int gpr;
  char esc_pane[192];

  if (!h || (!h->svc && !h->core))
    return 0;
  a = &h->ascii_view;
  if (h->describe_key_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, src, "close");
  if (h->calendar_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, src, "close");
  h->host_describe_status[0] = '\0';
  utility_pane_base_match(h, pane, base_view, &base_nopane);
  if (h->svc && !base_view[0] && !base_nopane) {
    printf("info ascii_open ok=0 active=0 reason=no_pane source=%s "
           "no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  was_initialized = a->initialized;
  was_active = a->active;
  if (!was_initialized) {
    a->verbose = 0;
    a->scroll = 0;
    a->generation = 0;
  }
  if (was_active && strcmp(a->base_view, base_view) != 0)
    a->scroll = 0;
  snprintf(a->pane, sizeof(a->pane), "%s", pane);
  snprintf(a->base_view, sizeof(a->base_view), "%s", base_view);
  a->base_nopane = base_nopane;
  a->active = 1;
  a->initialized = 1;
  a->suppress_close = 0;
  ascii_clamp_scroll(h, &scroll, &rows, &n);
  cols = ascii_pane_width(h, a);
  gpr = host_ascii_groups_per_row(a->verbose, cols);
  utility_log_text(a->pane, esc_pane, sizeof(esc_pane));
  printf("info ascii_open ok=1 active=1 pane=%s mode_key=ascii verbose=%d "
         "lines=%d scroll=%d rows=%d group_cols=%d reused=%d refreshed=%d "
         "generation=%d source=%s no_mutation=1\n",
         esc_pane, a->verbose, n, scroll, rows, gpr, was_initialized ? 1 : 0,
         was_active ? 1 : 0, a->generation, src);
  fflush(stdout);
  ascii_log_lines(h, a->verbose, cols, src);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_ascii_view_toggle_verbose(Host *h, const char *source) {
  HostAsciiView *a;
  int scroll = 0;
  int rows = 0;
  int n = 0;
  int cols;
  int gpr;

  if (!h || !h->ascii_view.active)
    return 0;
  a = &h->ascii_view;
  a->verbose = a->verbose ? 0 : 1;
  a->generation++;
  ascii_clamp_scroll(h, &scroll, &rows, &n);
  cols = ascii_pane_width(h, a);
  gpr = host_ascii_groups_per_row(a->verbose, cols);
  printf("info ascii_toggle action=toggle-verbose pane=%s mode_key=ascii "
         "verbose=%d lines=%d scroll=%d rows=%d group_cols=%d generation=%d "
         "source=%s no_mutation=1\n",
         a->pane, a->verbose, n, scroll, rows, gpr, a->generation,
         source ? source : "key");
  fflush(stdout);
  ascii_log_lines(h, a->verbose, cols, source ? source : "key");
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_ascii_view_refresh(Host *h, const char *source) {
  HostAsciiView *a;
  int scroll = 0;
  int rows = 0;
  int n = 0;
  int cols;
  int gpr;

  if (!h || !h->ascii_view.active)
    return 0;
  a = &h->ascii_view;
  a->generation++;
  ascii_clamp_scroll(h, &scroll, &rows, &n);
  cols = ascii_pane_width(h, a);
  gpr = host_ascii_groups_per_row(a->verbose, cols);
  printf("info ascii_refresh ok=1 pane=%s mode_key=ascii verbose=%d lines=%d "
         "scroll=%d rows=%d group_cols=%d generation=%d cache=killed "
         "rebuilt=1 source=%s no_mutation=1\n",
         a->pane, a->verbose, n, scroll, rows, gpr, a->generation,
         source ? source : "key");
  fflush(stdout);
  ascii_log_lines(h, a->verbose, cols, source ? source : "refresh");
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_ascii_view_scroll_by(Host *h, int delta, const char *source) {
  HostAsciiView *a;
  int scroll = 0;
  int rows = 0;
  int n = 0;
  int before;
  int max_scroll;

  if (!h || !h->ascii_view.active || delta == 0)
    return 0;
  a = &h->ascii_view;
  ascii_clamp_scroll(h, &scroll, &rows, &n);
  max_scroll = n > rows ? n - rows : 0;
  before = a->scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    a->scroll = (int)want;
  }
  printf("info ascii_scroll action=scroll pane=%s mode_key=ascii delta=%d "
         "lines=%d scroll=%d old_scroll=%d rows=%d max_scroll=%d moved=%d "
         "source=%s no_mutation=1\n",
         a->pane, delta, n, a->scroll, before, rows, max_scroll,
         a->scroll != before ? 1 : 0, source ? source : "key");
  fflush(stdout);
  if (a->scroll != before)
    h->redraw_needed = 1;
  return a->scroll != before;
}

int host_ascii_view_page_key(Host *h, const char *seq, const char *source) {
  int body;
  int dir;

  if (!h || !h->ascii_view.active || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  body = utility_body_rows(h, utility_target_pane(h, h->ascii_view.pane,
                                                  h->ascii_view.base_view,
                                                  h->ascii_view.base_nopane));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  host_ascii_view_scroll_by(h, dir > 0 ? body : -body,
                            source ? source : "key");
  return 1;
}

static void ascii_close_ui(Host *h, const char *source, const char *action) {
  HostAsciiView *a = h ? &h->ascii_view : NULL;
  const char *act = action ? action : "close";
  int bury = strcmp(act, "bury") == 0;

  if (!h || !a || !a->active)
    return;
  printf("info ascii_close action=%s pane=%s mode_key=ascii verbose=%d "
         "lines=%d scroll=%d generation=%d source=%s\n",
         act, a->pane, a->verbose, a->last_lines, a->scroll, a->generation,
         source ? source : "");
  fflush(stdout);
  a->active = 0;
  a->suppress_close = 0;
  if (!bury) {
    a->initialized = 0;
    a->scroll = 0;
    a->last_lines = 0;
    a->generation = 0;
    a->base_view[0] = '\0';
    a->pane[0] = '\0';
    a->base_nopane = 0;
  }
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
}

int host_ascii_view_key(Host *h, const char *seq) {
  int body;

  if (!h || !h->ascii_view.active || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    ascii_close_ui(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    ascii_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "v") == 0) {
    (void)host_execute_named(h, "toggle verbose", "key", "run");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_execute_named(h, "refresh", "key", "run");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_ascii_view_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_ascii_view_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_ascii_view_page_key(h, seq, "key"))
    return 1;
  body = utility_body_rows(h, utility_target_pane(h, h->ascii_view.pane,
                                                  h->ascii_view.base_view,
                                                  h->ascii_view.base_nopane));
  if (body > 1)
    body--;
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_ascii_view_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_ascii_view_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_ascii_view_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_ascii_view_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_ascii_view_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h || !split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_ascii_view_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0)
    ascii_close_ui(h, "script", "close");
  else if (strcmp(action, "bury") == 0)
    ascii_close_ui(h, "script", "bury");
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0)
    (void)host_ascii_view_refresh(h, "script");
  else if (strcmp(action, "toggle-verbose") == 0 ||
           strcmp(action, "toggle") == 0 ||
           strcmp(action, "verbose") == 0)
    (void)host_ascii_view_toggle_verbose(h, "script");
  else if (strcmp(action, "verbose-on") == 0) {
    if (h->ascii_view.active && !h->ascii_view.verbose)
      (void)host_ascii_view_toggle_verbose(h, "script");
  }
  else if (strcmp(action, "verbose-off") == 0) {
    if (h->ascii_view.active && h->ascii_view.verbose)
      (void)host_ascii_view_toggle_verbose(h, "script");
  }
  else if (strcmp(action, "status") == 0) {
    HostAsciiView *a = &h->ascii_view;
    char esc_pane[192];

    utility_log_text(a->pane, esc_pane, sizeof(esc_pane));
    if (!a->active) {
      printf("info ascii_status active=0 pane= mode_key=ascii verbose=0 "
             "lines=0 scroll=0 rows=%d source=script\n",
             utility_body_rows(h, NULL));
      fflush(stdout);
    }
    else {
      int scroll = 0;
      int rows = 0;
      int n = 0;
      int cols = ascii_pane_width(h, a);
      int gpr = host_ascii_groups_per_row(a->verbose, cols);

      ascii_clamp_scroll(h, &scroll, &rows, &n);
      printf("info ascii_status active=1 pane=%s mode_key=ascii verbose=%d "
             "lines=%d scroll=%d rows=%d group_cols=%d generation=%d "
             "source=script\n",
             esc_pane, a->verbose, n, scroll, rows, gpr, a->generation);
      fflush(stdout);
      ascii_log_lines(h, a->verbose, cols, "script");
    }
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0)
    host_ascii_view_scroll_by(h, 1, "script");
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0)
    host_ascii_view_scroll_by(h, -1, "script");
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int body = utility_body_rows(h, utility_target_pane(h, h->ascii_view.pane,
                                                       h->ascii_view.base_view,
                                                       h->ascii_view.base_nopane));

    if (body > 1)
      body--;
    if (body < 1)
      body = 1;
    host_ascii_view_scroll_by(
        h, strcmp(action, "page-down") == 0 ? body : -body, "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0)
    host_ascii_view_scroll_by(h, -0x7fffffff, "script");
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0)
    host_ascii_view_scroll_by(h, 0x7fffffff, "script");
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}


/* ---------- Cuts view (shared kill ring, newest first) ---------- */

typedef struct {
  int count;
  int total_rows;
  int starts[HOST_CUTS_MAX_ENTRIES];
  int ends[HOST_CUTS_MAX_ENTRIES];
  int row_cut[HOST_CUTS_MAX_ROWS];
  int row_line[HOST_CUTS_MAX_ROWS]; /* -1 = top padding row, >=0 text line */
} HostCutsLayout;

static int cuts_body_rows(const Host *h) {
  const HostCutsView *c = h ? &h->cuts_view : NULL;

  if (!h)
    return 1;
  if (c && c->active)
    return utility_body_rows(
        h, utility_target_pane(h, c->pane, c->base_view, c->base_nopane));
  return utility_body_rows(h, NULL);
}

static void cuts_build_layout(const HostCutsView *c, HostCutsLayout *lay) {
  int count;
  int row = 0;
  int i;

  if (!lay)
    return;
  memset(lay, 0, sizeof(*lay));
  if (!c)
    return;
  count = c->count;
  if (count < 0)
    count = 0;
  if (count > HOST_CUTS_MAX_ENTRIES)
    count = HOST_CUTS_MAX_ENTRIES;
  lay->count = count;
  for (i = 0; i < count; i++) {
    int nlines = c->entries[i].n_lines;
    int k;

    lay->starts[i] = row;
    if (row < HOST_CUTS_MAX_ROWS) {
      lay->row_cut[row] = i;
      lay->row_line[row] = -1; /* Bred .cuts-cut padding-top gap */
      row++;
    }
    if (nlines < 1)
      nlines = 1;
    if (nlines > HOST_CUTS_MAX_LINES)
      nlines = HOST_CUTS_MAX_LINES;
    for (k = 0; k < nlines; k++) {
      if (row >= HOST_CUTS_MAX_ROWS)
        break;
      lay->row_cut[row] = i;
      lay->row_line[row] = k;
      row++;
    }
    lay->ends[i] = row;
  }
  lay->total_rows = row;
}

void host_cuts_format_display(const char *raw, size_t len, int source_trunc,
                              char *out, size_t cap, int *out_truncated) {
  size_t pos = 0;
  size_t used = 0;
  size_t limit;
  int trunc = source_trunc ? 1 : 0;

  if (out_truncated)
    *out_truncated = 0;
  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!raw)
    len = 0;
  /* Reserve room for a trailing ellipsis when truncation is needed. */
  limit = cap > 4 ? cap - 3 : cap;
  while (pos < len && used + 1 < limit) {
    uint32_t cp = 0;
    int valid = 0;
    size_t n = host_utf8_decode(raw, len, pos, &cp, &valid);
    char piece[8];
    size_t plen = 0;
    size_t k;

    if (n == 0)
      break;
    if (valid) {
      if (cp == '\n') {
        memcpy(piece, "\\n", 2);
        plen = 2;
      }
      else if (cp == '\r') {
        memcpy(piece, "\\r", 2);
        plen = 2;
      }
      else if (cp == '\t') {
        memcpy(piece, "\\t", 2);
        plen = 2;
      }
      else if (cp < 0x20 || cp == 0x7f || (cp >= 0x80 && cp < 0xa0)) {
        plen = (size_t)snprintf(piece, sizeof(piece), "\\x%02X",
                                (unsigned)cp);
      }
      else {
        if (n > sizeof(piece))
          n = sizeof(piece);
        memcpy(piece, raw + pos, n);
        plen = n;
      }
    }
    else {
      piece[0] = '?';
      plen = 1;
    }
    if (used + plen + 1 > limit) {
      trunc = 1;
      break;
    }
    for (k = 0; k < plen; k++)
      out[used++] = piece[k];
    pos += n;
  }
  if (pos < len)
    trunc = 1;
  if (trunc) {
    const char *ell = "\xe2\x80\xa6";
    size_t elen = strlen(ell);

    if (used + elen + 1 <= cap) {
      memcpy(out + used, ell, elen);
      used += elen;
    }
  }
  out[used] = '\0';
  if (out_truncated)
    *out_truncated = trunc;
}

static int cuts_has_ellipsis_suffix(const char *s) {
  const char *ell = "\xe2\x80\xa6";
  size_t len = s ? strlen(s) : 0;

  return len >= 3 && memcmp(s + len - 3, ell, 3) == 0;
}

static void cuts_set_ellipsis_marker(char *line) {
  const char *ell = "\xe2\x80\xa6";

  if (!line)
    return;
  memcpy(line, ell, 3);
  line[3] = '\0';
}

static void cuts_append_ellipsis(char *line) {
  const char *ell = "\xe2\x80\xa6";
  size_t used;

  if (!line || cuts_has_ellipsis_suffix(line))
    return;
  used = strlen(line);
  if (used + 3 + 1 <= HOST_CUTS_LINE_CAP) {
    memcpy(line + used, ell, 3);
    line[used + 3] = '\0';
  }
}

int host_cuts_format_lines(const char *raw, size_t len, int source_trunc,
                           char lines[][HOST_CUTS_LINE_CAP], int max_lines,
                           int *out_truncated) {
  size_t pos = 0;
  size_t input_len;
  int n = 0;
  int trunc = source_trunc ? 1 : 0;

  if (out_truncated)
    *out_truncated = 0;
  if (!lines || max_lines <= 0)
    return 0;
  if (max_lines > HOST_CUTS_MAX_LINES)
    max_lines = HOST_CUTS_MAX_LINES;
  if (!raw)
    len = 0;
  input_len = len;
  if (input_len > HOST_CUTS_PREVIEW_BYTES) {
    input_len = HOST_CUTS_PREVIEW_BYTES;
    trunc = 1;
  }
  if (input_len == 0) {
    lines[0][0] = '\0';
    if (trunc)
      cuts_append_ellipsis(lines[0]);
    if (out_truncated)
      *out_truncated = trunc;
    return 1;
  }
  while (pos < input_len && n < max_lines) {
    char *line = lines[n];
    size_t used = 0;
    size_t limit = HOST_CUTS_LINE_CAP > 4 ? HOST_CUTS_LINE_CAP - 4 : 0;
    int col = 0;
    int line_trunc = 0;
    int ended_nl = 0;

    line[0] = '\0';
    while (pos < input_len) {
      uint32_t cp = 0;
      int valid = 0;
      size_t step = host_utf8_decode(raw, input_len, pos, &cp, &valid);
      char piece[8];
      size_t plen = 0;
      size_t k;

      if (step == 0)
        break;
      if (valid && cp == '\n') {
        pos += step;
        ended_nl = 1;
        break;
      }
      if (valid && cp == '\r') {
        if (pos + step < input_len && raw[pos + step] == '\n') {
          pos += step;
          continue;
        }
        memcpy(piece, "\\r", 2);
        plen = 2;
      }
      else if (valid && cp == '\t') {
        int spaces = TAB_WIDTH - (col % TAB_WIDTH);

        if (used + (size_t)spaces > limit) {
          line_trunc = 1;
          trunc = 1;
          pos += step;
          while (pos < input_len) {
            if (raw[pos] == '\n') {
              pos++;
              ended_nl = 1;
              break;
            }
            pos++;
          }
          break;
        }
        for (k = 0; k < (size_t)spaces; k++)
          line[used++] = ' ';
        line[used] = '\0';
        col += spaces;
        pos += step;
        continue;
      }
      else if (valid &&
               (cp < 0x20 || cp == 0x7f ||
                (cp >= 0x80 && cp < 0xa0))) {
        plen = (size_t)snprintf(piece, sizeof(piece), "\\x%02X",
                                (unsigned)cp);
      }
      else if (valid) {
        size_t copy = step;

        if (copy > sizeof(piece))
          copy = sizeof(piece);
        memcpy(piece, raw + pos, copy);
        plen = copy;
      }
      else {
        piece[0] = '?';
        plen = 1;
      }
      if (used + plen > limit) {
        line_trunc = 1;
        trunc = 1;
        pos += step;
        while (pos < input_len) {
          if (raw[pos] == '\n') {
            pos++;
            ended_nl = 1;
            break;
          }
          pos++;
        }
        break;
      }
      memcpy(line + used, piece, plen);
      used += plen;
      line[used] = '\0';
      if (valid && plen == step && cp != '\r')
        col += host_cp_display_width(cp, 1);
      else
        col += (int)plen;
      pos += step;
    }
    if (line_trunc)
      cuts_append_ellipsis(line);
    n++;
    if (pos >= input_len) {
      /* Preserve a trailing empty line (e.g. "a\n") within the bound. */
      if (ended_nl && n < max_lines) {
        lines[n][0] = '\0';
        n++;
      }
      break;
    }
    if (n >= max_lines) {
      int show = max_lines - 1;

      if (show < 1)
        show = 1;
      n = show;
      if (n >= max_lines) {
        n = max_lines - 1;
        if (n < 0)
          n = 0;
      }
      cuts_set_ellipsis_marker(lines[n]);
      n++;
      trunc = 1;
      break;
    }
  }
  if (n <= 0) {
    lines[0][0] = '\0';
    n = 1;
  }
  if (trunc && !cuts_has_ellipsis_suffix(lines[n - 1]))
    cuts_append_ellipsis(lines[n - 1]);
  if (out_truncated)
    *out_truncated = trunc;
  return n;
}

static int cuts_fetch(Host *h, HostCutsEntry *out, int max, int *count_out,
                      int *total_out, int *trunc_out) {
  int i;

  if (count_out)
    *count_out = 0;
  if (total_out)
    *total_out = 0;
  if (trunc_out)
    *trunc_out = 0;
  if (!h || !out || max <= 0)
    return 0;
  if (h->svc) {
    const ServiceCutsResponse *cr;
    int n;
    int trunc = 0;

    if (!host_send_window_request_readonly(h, "cuts", NULL))
      return 0;
    cr = service_client_last_cuts(h->svc);
    if (!cr || !cr->present || !service_client_last_ok(h->svc))
      return 0;
    n = cr->count;
    if (n > max) {
      n = max;
      trunc = 1;
    }
    if (cr->truncated)
      trunc = 1;
    for (i = 0; i < n; i++) {
      int dt = 0;
      size_t len = cr->entries[i].text ? strlen(cr->entries[i].text) : 0;

      memset(&out[i], 0, sizeof(out[i]));
      out[i].n_lines =
          host_cuts_format_lines(cr->entries[i].text, len,
                                 cr->entries[i].truncated, out[i].lines,
                                 HOST_CUTS_MAX_LINES, &dt);
      out[i].bytes = cr->entries[i].bytes;
      out[i].truncated = dt;
    }
    if (count_out)
      *count_out = n;
    if (total_out)
      *total_out = cr->total_bytes;
    if (trunc_out)
      *trunc_out = trunc;
    return 1;
  }
  if (h->core) {
    int total_count = slice_kill_ring_count(h->core);
    int n = total_count > max ? max : total_count;
    int total = 0;
    int trunc = total_count > max ? 1 : 0;

    for (i = 0; i < total_count; i++) {
      size_t len = 0;

      (void)slice_kill_ring_entry(h->core, i, &len);
      total += (int)len;
    }
    for (i = 0; i < n; i++) {
      size_t len = 0;
      const char *text = slice_kill_ring_entry(h->core, i, &len);
      int dt = 0;

      memset(&out[i], 0, sizeof(out[i]));
      out[i].n_lines = host_cuts_format_lines(
          text ? text : "", len, 0, out[i].lines, HOST_CUTS_MAX_LINES, &dt);
      out[i].bytes = (int)len;
      out[i].truncated = dt;
    }
    if (count_out)
      *count_out = n;
    if (total_out)
      *total_out = total;
    if (trunc_out)
      *trunc_out = trunc;
    return 1;
  }
  return 0;
}

static void cuts_clamp(const Host *h, int *count_out, int *selection_out,
                       int *scroll_out, int *rows_out) {
  HostCutsView *c = h ? (HostCutsView *)&h->cuts_view : NULL;
  HostCutsLayout lay;
  int count;
  int rows;
  int max_scroll;
  int scroll;
  int selection;

  if (!c)
    return;
  cuts_build_layout(c, &lay);
  count = lay.count;
  rows = cuts_body_rows(h);
  if (rows < 1)
    rows = 1;
  max_scroll = lay.total_rows > rows ? lay.total_rows - rows : 0;
  scroll = c->scroll;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  selection = c->selection;
  if (count == 0)
    selection = -1;
  else if (selection < 0)
    selection = 0;
  else if (selection >= count)
    selection = count - 1;
  c->scroll = scroll;
  c->selection = selection;
  if (count_out)
    *count_out = count;
  if (selection_out)
    *selection_out = selection;
  if (scroll_out)
    *scroll_out = scroll;
  if (rows_out)
    *rows_out = rows;
}

static void cuts_ensure_selection_visible(Host *h) {
  HostCutsView *c = h ? &h->cuts_view : NULL;
  HostCutsLayout lay;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int max_scroll;
  int start;
  int end;

  if (!c)
    return;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  if (count <= 0 || sel < 0) {
    c->scroll = 0;
    return;
  }
  cuts_build_layout(c, &lay);
  max_scroll = lay.total_rows > rows ? lay.total_rows - rows : 0;
  start = lay.starts[sel];
  end = lay.ends[sel];
  if (end - start >= rows)
    scroll = start;
  else if (start < scroll)
    scroll = start;
  else if (end > scroll + rows)
    scroll = end - rows;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  c->scroll = scroll;
}

static void cuts_visible_cut_range(const HostCutsLayout *lay, int scroll,
                                   int rows, int *first, int *last) {
  int i;

  if (first)
    *first = -1;
  if (last)
    *last = -1;
  if (!lay || rows < 1)
    return;
  for (i = 0; i < lay->count; i++) {
    if (lay->ends[i] <= scroll)
      continue;
    if (lay->starts[i] >= scroll + rows)
      break;
    if (first && *first < 0)
      *first = i;
    if (last)
      *last = i;
  }
}

static void cuts_draw_line_text(Host *h, ShmBuffer *b, const char *text,
                                double pen_x, double baseline, int clip_x0,
                                int clip_y0, int clip_x1, int clip_y1,
                                HostColor color) {
  size_t len;
  size_t pos = 0;
  size_t used = 0;
  int avail;
  int width;
  char tmp[HOST_CUTS_LINE_CAP + 8];

  if (!h || !b || !text || !text[0] || h->cell_w <= 0.0)
    return;
  len = strlen(text);
  avail = (int)floor(((double)clip_x1 - pen_x) / h->cell_w);
  if (avail <= 0)
    return;
  width = display_width_segment(text, len, NULL);
  if (width <= avail) {
    draw_text_run(h, b, text, len, pen_x, baseline, clip_x0, clip_y0,
                  clip_x1, clip_y1, color, 0);
    return;
  }
  while (pos < len) {
    uint32_t cp = 0;
    int valid = 0;
    size_t step = host_utf8_decode(text, len, pos, &cp, &valid);
    int cw;

    if (step == 0)
      break;
    cw = valid ? host_cp_display_width(cp, 1) : 1;
    if (used + step + 3 + 1 > sizeof(tmp))
      break;
    if (width > avail && used == 0 && avail <= 1)
      break;
    /* Keep one display cell for the trailing ellipsis marker. */
    {
      int before = display_width_segment(tmp, used, NULL);

      if (before + cw > avail - 1)
        break;
    }
    memcpy(tmp + used, text + pos, step);
    used += step;
    pos += step;
  }
  memcpy(tmp + used, "\xe2\x80\xa6", 3);
  used += 3;
  tmp[used] = '\0';
  draw_text_run(h, b, tmp, used, pen_x, baseline, clip_x0, clip_y0, clip_x1,
                clip_y1, color, 0);
}

static void cuts_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                           int x0, int y0, int x1, int y1, int content_y0,
                           int content_rows) {
  const HostPalette *pal = host_palette(h);
  HostCutsView *c = h ? &h->cuts_view : NULL;
  HostCutsLayout lay;
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int px;
  int pad;
  int left;
  int right;
  int row;

  (void)p;
  (void)y0;
  if (!h || !b || !c || !c->active || !pal)
    return;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  if (count <= 0) {
    const char *msg = "(no cuts)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0, content_y0,
                  x1, content_bottom, pal->text_dim, 0);
    return;
  }
  cuts_build_layout(c, &lay);
  px = (h->opt.size_px > 0 ? h->opt.size_px : 16) * s;
  pad = px / 2;
  if (pad < 2 * s)
    pad = 2 * s;
  if (pad > 12 * s)
    pad = 12 * s;
  left = x0 + pad;
  right = x1 - pad;
  if (right - left < 8 * s) {
    left = x0 + 2 * s;
    right = x1 - 2 * s;
  }
  if (right <= left) {
    left = x0;
    right = x1;
  }
  if (right <= left)
    return;
  if (lay.total_rows > rows && content_bottom > content_y0) {
    HostScrollbarGeom gv;

    if (host_sb_v_geom(s, x0, content_y0, x1, y1, lay.total_rows, rows,
                       scroll, 0, 0, &gv) &&
        gv.present) {
      int nr = gv.x0 - 2 * s;

      if (nr > left + 4 * s)
        right = nr;
      else if (gv.x0 > left)
        right = gv.x0;
    }
  }
  for (row = 0; row < rows; row++) {
    int vrow = scroll + row;
    int cut;
    int line_idx;
    int row_y;
    int row_bottom;
    int nlines;
    const char *text;

    if (vrow < 0 || vrow >= lay.total_rows)
      break;
    cut = lay.row_cut[vrow];
    line_idx = lay.row_line[vrow];
    if (cut < 0 || cut >= count)
      continue;
    row_y = content_y0 + row * h->line_h;
    row_bottom = row_y + h->line_h;
    if (row_bottom > content_bottom)
      row_bottom = content_bottom;
    if (row_bottom <= row_y)
      break;
    if (cut == sel)
      buf_fill_color(b, left, row_y, right, row_bottom, pal->selection_bg);
    nlines = c->entries[cut].n_lines;
    if (nlines < 1)
      nlines = 1;
    if (line_idx >= 0) {
      if (line_idx == nlines - 1) {
        int sep = 2 * s;
        int sep_top = row_bottom - sep;

        if (sep_top < row_y)
          sep_top = row_y;
        if (sep_top < row_bottom)
          buf_fill_color(b, left, sep_top, right, row_bottom,
                         pal->status_bg);
      }
      text = c->entries[cut].lines[line_idx];
      if (text && text[0]) {
        HostColor fg = cut == sel ? pal->text_emph : pal->text_primary;

        if (strcmp(text, "\xe2\x80\xa6") == 0)
          fg = pal->text_dim;
        cuts_draw_line_text(h, b, text, (double)left,
                            (double)row_y + (double)h->ascent_px, left, row_y,
                            right, row_bottom, fg);
      }
    }
  }
}

static void cuts_close_ui(Host *h, const char *source, const char *action) {
  HostCutsView *c = h ? &h->cuts_view : NULL;
  const char *act = action ? action : "close";
  int bury = strcmp(act, "bury") == 0;

  if (!h || !c || !c->active)
    return;
  printf("info cuts_close action=%s pane=%s mode_key=cuts count=%d "
         "selection=%d scroll=%d generation=%d source=%s\n",
         act, c->pane[0] ? c->pane : "-", c->count, c->selection, c->scroll,
         c->generation, source ? source : "");
  fflush(stdout);
  c->active = 0;
  c->suppress_close = 0;
  if (!bury) {
    c->initialized = 0;
    c->scroll = 0;
    c->selection = -1;
    c->generation = 0;
    c->count = 0;
    c->total_bytes = 0;
    c->truncated = 0;
    c->base_view[0] = '\0';
    c->pane[0] = '\0';
    c->base_nopane = 0;
    memset(c->entries, 0, sizeof(c->entries));
  }
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
}

int host_cuts_view_open(Host *h, const char *source) {
  HostCutsView *c;
  const char *src = source && source[0] ? source : "command";
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane = 0;
  HostCutsEntry fetched[HOST_CUTS_MAX_ENTRIES];
  int count = 0;
  int total = 0;
  int trunc = 0;
  int was_initialized;
  int was_active;
  int same_base;
  int scroll = 0;
  int selection = -1;
  int rows = 1;
  char esc_pane[192];

  if (!h || (!h->svc && !h->core))
    return 0;
  c = &h->cuts_view;
  if (h->describe_key_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, src, "close");
  if (h->ascii_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, src, "close");
  if (h->calendar_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, src, "close");
  h->host_describe_status[0] = '\0';
  utility_pane_base_match(h, pane, base_view, &base_nopane);
  if (h->svc && !base_view[0] && !base_nopane) {
    printf("info cuts_open ok=0 active=0 reason=no_pane source=%s "
           "no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  memset(fetched, 0, sizeof(fetched));
  if (!cuts_fetch(h, fetched, HOST_CUTS_MAX_ENTRIES, &count, &total,
                  &trunc)) {
    printf("info cuts_open ok=0 active=0 reason=service_error source=%s "
           "no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  was_initialized = c->initialized;
  was_active = c->active;
  same_base = was_initialized && c->base_view[0] &&
              strcmp(c->base_view, base_view) == 0;
  if (!was_initialized || !same_base) {
    c->selection = count > 0 ? 0 : -1;
    c->scroll = 0;
    c->generation = 0;
  }
  snprintf(c->pane, sizeof(c->pane), "%s", pane);
  snprintf(c->base_view, sizeof(c->base_view), "%s", base_view);
  c->base_nopane = base_nopane;
  memset(c->entries, 0, sizeof(c->entries));
  if (count > 0)
    memcpy(c->entries, fetched,
           (size_t)count * sizeof(c->entries[0]));
  c->count = count;
  c->total_bytes = total;
  c->truncated = trunc;
  c->active = 1;
  c->initialized = 1;
  c->suppress_close = 0;
  if (was_initialized)
    c->generation++;
  if (c->selection < 0 && count > 0)
    c->selection = 0;
  cuts_clamp(h, NULL, &selection, &scroll, &rows);
  cuts_ensure_selection_visible(h);
  cuts_clamp(h, NULL, &selection, &scroll, &rows);
  utility_log_text(c->pane, esc_pane, sizeof(esc_pane));
  printf("info cuts_open ok=1 active=1 pane=%s mode_key=cuts count=%d "
         "total_bytes=%d selection=%d scroll=%d rows=%d generation=%d "
         "reused=%d refreshed=%d truncated=%d source=%s no_mutation=1\n",
         c->pane[0] ? esc_pane : "-", count, total, selection, scroll, rows, c->generation,
         was_initialized ? 1 : 0, was_active ? 1 : 0, trunc, src);
  fflush(stdout);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_cuts_view_refresh(Host *h, const char *source) {
  HostCutsView *c;
  HostCutsEntry fetched[HOST_CUTS_MAX_ENTRIES];
  int count = 0;
  int total = 0;
  int trunc = 0;
  int selection = -1;
  int scroll = 0;
  int rows = 1;

  if (!h || !h->cuts_view.active)
    return 0;
  c = &h->cuts_view;
  memset(fetched, 0, sizeof(fetched));
  if (!cuts_fetch(h, fetched, HOST_CUTS_MAX_ENTRIES, &count, &total,
                  &trunc)) {
    printf("info cuts_refresh ok=0 pane=%s mode_key=cuts count=%d "
           "selection=%d scroll=%d reason=service_error source=%s "
           "no_mutation=1\n",
           c->pane[0] ? c->pane : "-", c->count, c->selection, c->scroll,
           source ? source : "key");
    fflush(stdout);
    return 0;
  }
  memset(c->entries, 0, sizeof(c->entries));
  if (count > 0)
    memcpy(c->entries, fetched,
           (size_t)count * sizeof(c->entries[0]));
  c->count = count;
  c->total_bytes = total;
  c->truncated = trunc;
  c->generation++;
  cuts_clamp(h, NULL, &selection, &scroll, &rows);
  cuts_ensure_selection_visible(h);
  cuts_clamp(h, NULL, &selection, &scroll, &rows);
  printf("info cuts_refresh ok=1 pane=%s mode_key=cuts count=%d "
         "total_bytes=%d selection=%d scroll=%d rows=%d generation=%d "
         "truncated=%d source=%s no_mutation=1\n",
         c->pane[0] ? c->pane : "-", count, total, selection, scroll, rows,
         c->generation, trunc, source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_cuts_view_pane_edge(Host *h, int bottom, const char *source) {
  HostCutsView *c = h ? &h->cuts_view : NULL;
  HostCutsLayout lay;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int first = -1;
  int last = -1;
  int target;
  int i;

  if (!c || !c->active)
    return 0;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  if (count <= 0)
    return 1;
  cuts_build_layout(c, &lay);
  for (i = 0; i < count; i++) {
    if (lay.ends[i] > scroll && lay.starts[i] < scroll + rows) {
      if (first < 0)
        first = i;
      last = i;
    }
  }
  target = bottom ? last : first;
  if (target < 0)
    return 1;
  (void)host_cuts_view_select(h, target, source && source[0] ? source : "key");
  return 1;
}

int host_cuts_view_select(Host *h, int index, const char *source) {
  HostCutsView *c;
  int old;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;

  if (!h || !h->cuts_view.active)
    return 0;
  c = &h->cuts_view;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  if (index < 0 || index >= count) {
    printf("info cuts_select action=select ok=0 index=%d old=%d count=%d "
           "reason=out_of_range source=%s no_mutation=1\n",
           index, sel, count, source ? source : "key");
    fflush(stdout);
    return 0;
  }
  old = c->selection;
  c->selection = index;
  cuts_ensure_selection_visible(h);
  cuts_clamp(h, NULL, &sel, &scroll, &rows);
  printf("info cuts_select action=select ok=1 index=%d old=%d count=%d "
         "scroll=%d source=%s no_mutation=1\n",
         index, old, count, scroll, source ? source : "key");
  fflush(stdout);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

static int cuts_move_selection(Host *h, int delta, const char *source) {
  HostCutsView *c = h ? &h->cuts_view : NULL;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int next;

  if (!c || !c->active)
    return 0;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  if (count <= 0)
    return 0;
  next = sel + delta;
  if (next < 0)
    next = 0;
  if (next >= count)
    next = count - 1;
  if (next == sel)
    return 0;
  return host_cuts_view_select(h, next, source ? source : "key");
}

int host_cuts_view_scroll_by(Host *h, int delta, const char *source) {
  HostCutsView *c;
  HostCutsLayout lay;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int before;
  int max_scroll;

  if (!h || !h->cuts_view.active || delta == 0)
    return 0;
  c = &h->cuts_view;
  cuts_build_layout(c, &lay);
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  max_scroll = lay.total_rows > rows ? lay.total_rows - rows : 0;
  before = scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    scroll = (int)want;
  }
  c->scroll = scroll;
  if (count > 0) {
    int first = -1;
    int last = -1;

    cuts_visible_cut_range(&lay, scroll, rows, &first, &last);
    if (first >= 0) {
      if (c->selection < first)
        c->selection = first;
      if (last >= 0 && c->selection > last)
        c->selection = last;
    }
  }
  cuts_clamp(h, NULL, &sel, &scroll, &rows);
  printf("info cuts_scroll action=scroll delta=%d count=%d scroll=%d "
         "old_scroll=%d selection=%d rows=%d moved=%d source=%s "
         "no_mutation=1\n",
         delta, count, scroll, before, sel, rows,
         scroll != before ? 1 : 0, source ? source : "key");
  fflush(stdout);
  if (scroll != before)
    h->redraw_needed = 1;
  return scroll != before;
}

static void cuts_view_page(Host *h, int dir, const char *source) {
  HostCutsView *c;
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int body;
  int before;

  if (!h || !h->cuts_view.active || dir == 0)
    return;
  c = &h->cuts_view;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  body = cuts_body_rows(h);
  if (body < 1)
    body = 1;
  before = c->scroll;
  host_cuts_view_scroll_by(h, dir > 0 ? body : -body,
                           source ? source : "key");
  if (c->scroll == before && count > 0)
    (void)host_cuts_view_select(h, dir > 0 ? count - 1 : 0,
                                source ? source : "key");
}

int host_cuts_view_page_key(Host *h, const char *seq, const char *source) {
  int dir;

  if (!h || !h->cuts_view.active || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  cuts_view_page(h, dir, source ? source : "key");
  return 1;
}

int host_cuts_view_insert(Host *h, const char *source, int index) {
  HostCutsView *c;
  const char *src = source && source[0] ? source : "key";
  int count = 0;
  int sel = -1;
  int scroll = 0;
  int rows = 1;
  int idx;
  int bytes;
  int ok = 0;
  const char *code = "";
  const char *focus = "";

  if (!h || !h->cuts_view.active)
    return 0;
  c = &h->cuts_view;
  cuts_clamp(h, &count, &sel, &scroll, &rows);
  idx = index >= 0 ? index : sel;
  if (count <= 0 || idx < 0 || idx >= count) {
    host_yell(h, src, "Missing cut");
    printf("info cuts_insert action=insert ok=0 index=%d bytes=0 "
           "result=noop reason=missing_cut count=%d source=%s "
           "no_mutation=1\n",
           idx, count, src);
    fflush(stdout);
    return 0;
  }
  bytes = c->entries[idx].bytes;
  host_utility_close_ui(h, HOST_UTILITY_KIND_CUTS, src, "bury");
  if (h->svc) {
    char fields[64];
    const ServiceView *v;

    snprintf(fields, sizeof(fields), "\"index\":%d", idx);
    (void)host_send_window_request(h, "insert-cut", fields);
    ok = service_client_last_ok(h->svc);
    code = service_client_last_code(h->svc);
    v = service_client_view(h->svc);
    focus = v && v->focus ? v->focus : "";
    printf("info cuts_insert action=insert ok=%d index=%d bytes=%d "
           "source=%s focus=%s seq=%d code=%s result=%s no_mutation=%d\n",
           ok ? 1 : 0, idx, bytes, src, focus, v ? v->seq : 0,
           code ? code : "", ok ? "ok" : "failed", ok ? 0 : 1);
    fflush(stdout);
  }
  else if (h->core) {
    size_t len = 0;
    const char *text = slice_kill_ring_entry(h->core, idx, &len);

    if (text && len > 0) {
      ok = host_apply_command(h, "insert", text);
      bytes = (int)len;
    }
    printf("info cuts_insert action=insert ok=%d index=%d bytes=%d "
           "source=%s result=%s no_mutation=%d\n",
           ok ? 1 : 0, idx, bytes, src, ok ? "ok" : "failed",
           ok ? 0 : 1);
    fflush(stdout);
  }
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return ok;
}

int host_cuts_view_key(Host *h, const char *seq) {
  HostCutsView *c;
  int body;

  if (!h || !h->cuts_view.active || !seq)
    return 0;
  c = &h->cuts_view;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    cuts_close_ui(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    cuts_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_execute_named(h, "refresh", "key", "run");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
      strcmp(seq, "RET") == 0 || strcmp(seq, "C-m") == 0) {
    (void)host_cuts_view_insert(h, "key", -1);
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    (void)cuts_move_selection(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    (void)cuts_move_selection(h, -1, "key");
    return 1;
  }
  body = cuts_body_rows(h);
  if (body < 1)
    body = 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_cuts_view_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_cuts_view_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    if (c->count > 0) {
      c->scroll = 0;
      (void)host_cuts_view_select(h, 0, "key");
    }
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    if (c->count > 0)
      (void)host_cuts_view_select(h, c->count - 1, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

static int cuts_hit_in_pane(const Host *h, const HostCutsLayout *lay, int scroll,
                            int bx, int by, int x0, int y0, int x1, int y1,
                            int content_y0, int content_rows,
                            int *out_index) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom;
  int row;
  int vrow;
  int cut;
  HostScrollbarGeom gv;

  (void)y0;
  if (!h || !lay || content_rows < 1 || h->line_h <= 0)
    return 0;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (x1 <= x0 || content_bottom <= content_y0)
    return 0;
  if (bx < x0 || bx >= x1 || by < content_y0 || by >= content_bottom)
    return 0;
  /* Scrollbar owns its strip even when the cut row extends underneath. */
  memset(&gv, 0, sizeof(gv));
  if (lay->total_rows > content_rows &&
      host_sb_v_geom(s, x0, content_y0, x1, y1, lay->total_rows,
                     content_rows, scroll, 0, 0, &gv) &&
      gv.present && bx >= gv.x0 && bx < gv.x1 && by >= gv.y0 &&
      by < gv.y1)
    return 0;
  row = (by - content_y0) / h->line_h;
  if (row < 0 || row >= content_rows)
    return 0;
  vrow = scroll + row;
  if (vrow < 0 || vrow >= lay->total_rows)
    return 0;
  cut = lay->row_cut[vrow];
  if (cut < 0 || cut >= lay->count)
    return 0;
  if (out_index)
    *out_index = cut;
  return 1;
}

int host_cuts_hit_at(const Host *h, double lx, double ly, int *out_index) {
  const HostCutsView *c = h ? &h->cuts_view : NULL;
  HostCutsLayout lay;
  int s;
  int bx;
  int by;
  int rows;
  int max_scroll;
  int scroll;

  if (out_index)
    *out_index = -1;
  if (!h || !c || !c->active || h->line_h <= 0 || h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  bx = (int)(lx * (double)s);
  by = (int)(ly * (double)s);
  cuts_build_layout(c, &lay);
  if (lay.count <= 0 || lay.total_rows <= 0)
    return 0;
  rows = cuts_body_rows(h);
  if (rows < 1)
    rows = 1;
  max_scroll = lay.total_rows > rows ? lay.total_rows - rows : 0;
  scroll = c->scroll;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);
    int i;

    if (!v)
      return 0;
    if (v->n_panes > 0) {
      const ServicePane *p = NULL;
      int content_y0;
      int content_rows;
      int y0;
      int y1;
      int x0;
      int x1;

      for (i = 0; i < v->n_panes; i++) {
        const ServicePane *q = &v->panes[i];

        if (!utility_pane_matches_state(h, c->pane, c->base_view,
                                        c->base_nopane, q))
          continue;
        x0 = h->margin_px + (int)llround((double)q->x * h->cell_w);
        x1 = h->margin_px +
             (int)llround((double)(q->x + q->cols) * h->cell_w);
        y0 = h->content_top + q->y * h->line_h;
        y1 = h->content_top + (q->y + q->rows) * h->line_h;
        if (bx >= x0 && bx < x1 && by >= y0 && by < y1) {
          p = q;
          break;
        }
      }
      if (!p)
        return 0;
      x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
      x1 = h->margin_px +
           (int)llround((double)(p->x + p->cols) * h->cell_w);
      y0 = h->content_top + p->y * h->line_h;
      y1 = h->content_top + (p->y + p->rows) * h->line_h;
      content_y0 = y0 + host_pane_modeline_rows(h, p) * h->line_h;
      content_rows = host_pane_content_rows(h, p);
      if (content_rows < 1)
        content_rows = 1;
      return cuts_hit_in_pane(h, &lay, scroll, bx, by, x0, y0, x1, y1,
                              content_y0, content_rows, out_index);
    }
  }
  {
    int y0 = host_local_content_y0(h);
    int rows_local = host_local_content_rows(h);
    int x0 = h->margin_px;
    int x1 = h->width * s - h->margin_px;
    int y1 = h->status_top;

    if (rows_local < 1)
      rows_local = 1;
    return cuts_hit_in_pane(h, &lay, scroll, bx, by, x0, y0, x1, y1, y0,
                            rows_local, out_index);
  }
}

int host_cuts_pointer_click(Host *h, double lx, double ly) {
  int index = -1;

  if (!h || !h->cuts_view.active)
    return 0;
  if (!host_cuts_hit_at(h, lx, ly, &index))
    return 0;
  (void)host_cuts_view_select(h, index, "pointer");
  (void)host_cuts_view_insert(h, "pointer", index);
  return 1;
}

int host_cuts_view_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h || !split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_cuts_view_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0)
    cuts_close_ui(h, "script", "close");
  else if (strcmp(action, "bury") == 0)
    cuts_close_ui(h, "script", "bury");
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0)
    (void)host_cuts_view_refresh(h, "script");
  else if (strcmp(action, "status") == 0) {
    HostCutsView *v = &h->cuts_view;
    int count = 0;
    int sel = -1;
    int scroll = 0;
    int rows = 1;
    char esc_pane[192];

    utility_log_text(v->pane, esc_pane, sizeof(esc_pane));
    if (!v->active) {
      printf("info cuts_status active=0 pane= mode_key=cuts count=0 "
             "total_bytes=0 selection=-1 scroll=0 rows=%d generation=0 "
             "source=script\n",
             cuts_body_rows(h));
      fflush(stdout);
    }
    else {
      int i;

      cuts_clamp(h, &count, &sel, &scroll, &rows);
      printf("info cuts_status active=1 pane=%s mode_key=cuts count=%d "
             "total_bytes=%d selection=%d scroll=%d rows=%d generation=%d "
             "truncated=%d source=script\n",
             esc_pane, count, v->total_bytes, sel, scroll, rows,
             v->generation, v->truncated);
      fflush(stdout);
      for (i = 0; i < count; i++) {
        printf("info cuts_item index=%d bytes=%d truncated=%d\n",
               i, v->entries[i].bytes, v->entries[i].truncated);
        printf("info cuts_item_lines index=%d lines=%d\n", i,
               v->entries[i].n_lines);
      }
      fflush(stdout);
    }
  }
  else if (strcmp(action, "list") == 0) {
    HostCutsView *v = &h->cuts_view;
    int i;

    for (i = 0; i < v->count && i < HOST_CUTS_MAX_ENTRIES; i++) {
      printf("info cuts_item index=%d bytes=%d truncated=%d\n",
             i, v->entries[i].bytes, v->entries[i].truncated);
      printf("info cuts_item_lines index=%d lines=%d\n", i,
             v->entries[i].n_lines);
    }
    fflush(stdout);
  }
  else if (strcmp(action, "select") == 0) {
    char tok[32];

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    (void)host_cuts_view_select(h, atoi(tok), "script");
  }
  else if (strcmp(action, "insert") == 0 ||
           strcmp(action, "enter") == 0)
    (void)host_cuts_view_insert(h, "script", -1);
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0)
    (void)cuts_move_selection(h, 1, "script");
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0)
    (void)cuts_move_selection(h, -1, "script");
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    cuts_view_page(h, strcmp(action, "page-down") == 0 ? 1 : -1, "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    h->cuts_view.scroll = 0;
    (void)host_cuts_view_select(h, 0, "script");
  }
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    if (h->cuts_view.count > 0)
      (void)host_cuts_view_select(h, h->cuts_view.count - 1, "script");
  }
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}

void host_utility_close_ui(Host *h, int kind, const char *source,
                           const char *action) {
  if (!h)
    return;
  if (kind == HOST_UTILITY_KIND_DESCRIBE_KEY)
    describe_key_close_ui(h, source, action);
  else if (kind == HOST_UTILITY_KIND_ASCII)
    ascii_close_ui(h, source, action);
  else if (kind == HOST_UTILITY_KIND_CALENDAR)
    calendar_close_ui(h, source, action);
  else if (kind == HOST_UTILITY_KIND_CUTS)
    cuts_close_ui(h, source, action);
}

int host_utility_close_active(Host *h, const char *source,
                              const char *action) {
  if (!h || !host_utility_on_active_pane(h))
    return 0;
  if (h->describe_key_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, source, action);
    return 1;
  }
  if (h->ascii_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, source, action);
    return 1;
  }
  if (h->calendar_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, source, action);
    return 1;
  }
  if (h->cuts_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CUTS, source, action);
    return 1;
  }
  return 0;
}

int host_utility_close_for_pane(Host *h, const ServicePane *p,
                                const char *source, const char *action) {
  if (!h || !p || !host_utility_view_visible_on_pane(h, p))
    return 0;
  if (h->describe_key_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, source, action);
    return 1;
  }
  if (h->ascii_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, source, action);
    return 1;
  }
  if (h->calendar_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, source, action);
    return 1;
  }
  if (h->cuts_view.active) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CUTS, source, action);
    return 1;
  }
  return 0;
}

int host_utility_close_for_pane_id(Host *h, const char *pane_id,
                                   const char *source, const char *action) {
  if (!h || !pane_id || !pane_id[0])
    return 0;
  if (h->describe_key_view.active && h->describe_key_view.pane[0] &&
      strcmp(h->describe_key_view.pane, pane_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, source, action);
    return 1;
  }
  if (h->ascii_view.active && h->ascii_view.pane[0] &&
      strcmp(h->ascii_view.pane, pane_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, source, action);
    return 1;
  }
  if (h->calendar_view.active && h->calendar_view.pane[0] &&
      strcmp(h->calendar_view.pane, pane_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, source, action);
    return 1;
  }
  if (h->cuts_view.active && h->cuts_view.pane[0] &&
      strcmp(h->cuts_view.pane, pane_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CUTS, source, action);
    return 1;
  }
  return 0;
}

int host_utility_close_for_view(Host *h, const char *view_id,
                                const char *source, const char *action) {
  if (!h || !view_id || !view_id[0])
    return 0;
  if (h->describe_key_view.active && h->describe_key_view.base_view[0] &&
      strcmp(h->describe_key_view.base_view, view_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, source, action);
    return 1;
  }
  if (h->ascii_view.active && h->ascii_view.base_view[0] &&
      strcmp(h->ascii_view.base_view, view_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, source, action);
    return 1;
  }
  if (h->calendar_view.active && h->calendar_view.base_view[0] &&
      strcmp(h->calendar_view.base_view, view_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CALENDAR, source, action);
    return 1;
  }
  if (h->cuts_view.active && h->cuts_view.base_view[0] &&
      strcmp(h->cuts_view.base_view, view_id) == 0) {
    host_utility_close_ui(h, HOST_UTILITY_KIND_CUTS, source, action);
    return 1;
  }
  return 0;
}


/* ---------- Calendar view (todo 220) ---------- */

#define HOST_CALENDAR_MAX_MONTHS 12

static const char *const calendar_month_names[12] = {
  "January", "February", "March", "April", "May", "June",
  "July", "August", "September", "October", "November", "December"
};

int host_calendar_is_leap_year(int year) {
  return (year % 4 == 0 && year % 100 != 0) || (year % 400 == 0);
}

int host_calendar_days_in_month(int year, int month) {
  static const int mdays[12] = { 31, 28, 31, 30, 31, 30,
                                 31, 31, 30, 31, 30, 31 };

  if (month < 0 || month > 11)
    return 0;
  if (month == 1 && host_calendar_is_leap_year(year))
    return 29;
  return mdays[month];
}

static long long calendar_days_from_civil(int year, int month1, int day) {
  long long y = year;
  unsigned m = (unsigned)month1;
  unsigned d = (unsigned)day;
  long long era;
  unsigned yoe;
  unsigned doy;
  unsigned doe;

  y -= m <= 2;
  era = (y >= 0 ? y : y - 399) / 400;
  yoe = (unsigned)(y - era * 400);
  doy = (153 * (m + (m > 2 ? -3 : 9)) + 2) / 5 + d - 1;
  doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
  return era * 146097 + (long long)doe - 719468;
}

/* Monday-first weekday: 0=Mon .. 6=Sun. */
int host_calendar_weekday(int year, int month, int day) {
  long long days;

  if (month < 0 || month > 11)
    return 0;
  if (day < 1)
    day = 1;
  {
    int last = host_calendar_days_in_month(year, month);

    if (last > 0 && day > last)
      day = last;
  }
  days = calendar_days_from_civil(year, month + 1, day);
  return (int)(((days + 3) % 7 + 7) % 7);
}

int host_calendar_first_weekday(int year, int month) {
  return host_calendar_weekday(year, month, 1);
}

const char *host_calendar_month_name(int month) {
  if (month < 0 || month > 11)
    return "";
  return calendar_month_names[month];
}

int host_calendar_month_list(int year, int month, int full,
                             HostCalendarMonth *out, int max) {
  int n = 0;
  int i;

  if (!out || max <= 0)
    return 0;
  if (month < 0 || month > 11)
    month = 0;
  memset(out, 0, (size_t)max * sizeof(*out));
  if (full) {
    for (i = 0; i < 12 && n < max; i++) {
      int days = host_calendar_days_in_month(year, i);
      int fw = host_calendar_first_weekday(year, i);

      out[n].year = year;
      out[n].month = i;
      out[n].days = days;
      out[n].first_weekday = fw;
      out[n].rows = (fw + days + 6) / 7;
      n++;
    }
    return n;
  }
  {
    int specs[3][2];

    if (month == 0) {
      specs[0][0] = year - 1;
      specs[0][1] = 11;
    }
    else {
      specs[0][0] = year;
      specs[0][1] = month - 1;
    }
    specs[1][0] = year;
    specs[1][1] = month;
    if (month == 11) {
      specs[2][0] = year + 1;
      specs[2][1] = 0;
    }
    else {
      specs[2][0] = year;
      specs[2][1] = month + 1;
    }
    for (i = 0; i < 3 && n < max; i++) {
      int yr = specs[i][0];
      int mo = specs[i][1];
      int days = host_calendar_days_in_month(yr, mo);
      int fw = host_calendar_first_weekday(yr, mo);

      out[n].year = yr;
      out[n].month = mo;
      out[n].days = days;
      out[n].first_weekday = fw;
      out[n].rows = (fw + days + 6) / 7;
      n++;
    }
  }
  return n;
}

/* Strict YYYY-MM-DD parser used by the bounded test clock hook. Month output
 * is 0..11. Rejects anything longer/shorter, non-digits, invalid Gregorian
 * day counts, or year outside 1..9999. */
int host_calendar_parse_date(const char *text, int *year, int *month,
                             int *day) {
  const char *s = text;
  int y = 0;
  int m = 0;
  int d = 0;
  int i;

  if (!s)
    return 0;
  for (i = 0; i < 10; i++) {
    if (!s[i])
      return 0;
  }
  if (s[10] != '\0')
    return 0;
  for (i = 0; i < 4; i++) {
    if (s[i] < '0' || s[i] > '9')
      return 0;
    y = y * 10 + (s[i] - '0');
  }
  if (s[4] != '-')
    return 0;
  for (i = 5; i < 7; i++) {
    if (s[i] < '0' || s[i] > '9')
      return 0;
    m = m * 10 + (s[i] - '0');
  }
  if (s[7] != '-')
    return 0;
  for (i = 8; i < 10; i++) {
    if (s[i] < '0' || s[i] > '9')
      return 0;
    d = d * 10 + (s[i] - '0');
  }
  if (y < 1 || y > 9999 || m < 1 || m > 12)
    return 0;
  if (d < 1 || d > host_calendar_days_in_month(y, m - 1))
    return 0;
  if (year)
    *year = y;
  if (month)
    *month = m - 1;
  if (day)
    *day = d;
  return 1;
}

/* Production reads the real local date via localtime_r. Tests can inject a
 * deterministic local calendar day with TRICH_CALENDAR_DATE=YYYY-MM-DD; an
 * invalid value is ignored and falls back to the real local date. The raw env
 * value is never logged (only valid/invalid/none metadata). */
int host_calendar_resolve_date(int *year, int *month, int *day,
                               char *source, size_t source_cap,
                               int *env_override) {
  const char *env = getenv("TRICH_CALENDAR_DATE");
  int y = 1970;
  int m = 0;
  int d = 1;
  int ov = 0;

  if (env && env[0]) {
    int ey = 0;
    int em = 0;
    int ed = 0;

    if (host_calendar_parse_date(env, &ey, &em, &ed)) {
      y = ey;
      m = em;
      d = ed;
      ov = 1;
      if (source && source_cap)
        snprintf(source, source_cap, "%s", "env");
      if (year)
        *year = y;
      if (month)
        *month = m;
      if (day)
        *day = d;
      if (env_override)
        *env_override = ov;
      return 1;
    }
    ov = 2;
  }
  {
    time_t now = time(NULL);
    struct tm tmv;

    if (localtime_r(&now, &tmv)) {
      y = tmv.tm_year + 1900;
      m = tmv.tm_mon;
      d = tmv.tm_mday;
    }
  }
  if (source && source_cap)
    snprintf(source, source_cap, "%s", "local");
  if (year)
    *year = y;
  if (month)
    *month = m;
  if (day)
    *day = d;
  if (env_override)
    *env_override = ov;
  return 0;
}

typedef struct {
  int valid;
  int px;
  int s;
  int line_h;
  int width;
  int outer_pad_x;
  int outer_pad_top;
  int outer_bottom;
  int container_pad_bottom;
  int month_pad;
  int header_pad;
  int header_h;
  int dows_h;
  int container_x0;
  int container_w;
  int month_w;
  int inner_w;
  int cols;
  int cell_w;
  int cell_h;
  int n_months;
  HostCalendarMonth months[HOST_CALENDAR_MAX_MONTHS];
  int month_x[HOST_CALENDAR_MAX_MONTHS];
  int month_y[HOST_CALENDAR_MAX_MONTHS];
  int content_height;
  int total_lines;
  int today_index;
  int today_row;
  int today_col;
  int today_cell_index;
  int today_x;
  int today_y;
  int today_w;
  int today_h;
} CalendarLayout;

static void calendar_build_layout(const Host *h, const HostCalendarView *cal,
                                  int width, CalendarLayout *out) {
  int s;
  int px;
  int line_h;
  int outer_pad_x;
  int avail_w;
  int max_w;
  int container_w;
  int container_x0;
  int month_w;
  int month_max;
  int month_pad;
  int header_pad;
  int header_h;
  int dows_h;
  int inner_w;
  int cell_w;
  int cols;
  int n;
  int i;
  int cursor_y;
  int outer_pad_top;
  int outer_bottom;
  int container_pad_bottom;

  if (!cal || !out)
    return;
  memset(out, 0, sizeof(*out));
  s = h && h->scale > 0 ? h->scale : 1;
  px = (h && h->opt.size_px > 0 ? h->opt.size_px : 16) * s;
  line_h = h && h->line_h > 0 ? h->line_h : 1;
  if (width < 1)
    width = 1;
  outer_pad_x = px / 2;
  if (outer_pad_x < 1)
    outer_pad_x = 1;
  outer_pad_top = px / 4;
  if (outer_pad_top < 1)
    outer_pad_top = 1;
  outer_bottom = outer_pad_top;
  container_pad_bottom = px / 2;
  if (container_pad_bottom < 1)
    container_pad_bottom = 1;
  month_pad = px / 4;
  if (month_pad < 1)
    month_pad = 1;
  header_pad = px / 5;
  if (header_pad < 1)
    header_pad = 1;
  avail_w = width - 2 * outer_pad_x;
  if (avail_w < 1) {
    outer_pad_x = 0;
    avail_w = width;
  }
  max_w = 50 * px;
  container_w = avail_w < max_w ? avail_w : max_w;
  if (container_w < 1)
    container_w = 1;
  container_x0 = outer_pad_x + (avail_w - container_w) / 2;
  month_max = 14 * px;
  month_w = container_w < month_max ? container_w : month_max;
  if (month_w < 1)
    month_w = 1;
  cols = container_w / month_w;
  if (cols < 1)
    cols = 1;
  if (cols > HOST_CALENDAR_MAX_MONTHS)
    cols = HOST_CALENDAR_MAX_MONTHS;
  header_h = line_h + 2 * header_pad;
  if (header_h < 1)
    header_h = 1;
  dows_h = header_h;
  inner_w = month_w - 2 * month_pad;
  if (inner_w < 0)
    inner_w = 0;
  cell_w = inner_w > 0 ? inner_w / 7 : 0;
  if (cell_w < 0)
    cell_w = 0;
  n = host_calendar_month_list(cal->year, cal->month, cal->full,
                               out->months, HOST_CALENDAR_MAX_MONTHS);
  out->valid = 1;
  out->px = px;
  out->s = s;
  out->line_h = line_h;
  out->width = width;
  out->outer_pad_x = outer_pad_x;
  out->outer_pad_top = outer_pad_top;
  out->outer_bottom = outer_bottom;
  out->container_pad_bottom = container_pad_bottom;
  out->month_pad = month_pad;
  out->header_pad = header_pad;
  out->header_h = header_h;
  out->dows_h = dows_h;
  out->container_x0 = container_x0;
  out->container_w = container_w;
  out->month_w = month_w;
  out->inner_w = inner_w;
  out->cols = cols;
  out->cell_w = cell_w;
  out->cell_h = cell_w;
  out->n_months = n;
  out->today_index = -1;
  cursor_y = outer_pad_top;
  for (i = 0; i < n; i += cols) {
    int row_n = n - i < cols ? n - i : cols;
    int row_h = 0;
    int j;

    for (j = 0; j < row_n; j++) {
      int idx = i + j;
      int mh = 2 * month_pad + header_h + dows_h +
               out->months[idx].rows * cell_w;

      if (mh > row_h)
        row_h = mh;
    }
    {
      int row_w = row_n * month_w;
      int row_x = container_x0 + (container_w - row_w) / 2;

      if (row_x < container_x0)
        row_x = container_x0;
      for (j = 0; j < row_n; j++) {
        int idx = i + j;

        out->month_x[idx] = row_x + j * month_w;
        out->month_y[idx] = cursor_y;
      }
    }
    cursor_y += row_h;
  }
  out->content_height = cursor_y + container_pad_bottom + outer_bottom;
  if (out->content_height < 1)
    out->content_height = 1;
  out->total_lines = (out->content_height + line_h - 1) / line_h;
  if (out->total_lines < 1)
    out->total_lines = 1;
  for (i = 0; i < n; i++) {
    const HostCalendarMonth *m = &out->months[i];

    if (m->year == cal->year && m->month == cal->month) {
      int cell_index = m->first_weekday + (cal->day - 1);
      int row = cell_index / 7;
      int col = cell_index % 7;
      int inner_left = out->month_x[i] + month_pad;
      int x0 = inner_left + (col * inner_w) / 7;
      int x1 = inner_left + ((col + 1) * inner_w) / 7;
      int y = out->month_y[i] + month_pad + header_h + dows_h +
              row * cell_w;

      out->today_index = i;
      out->today_row = row;
      out->today_col = col;
      out->today_cell_index = cell_index;
      out->today_x = x0;
      out->today_y = y;
      out->today_w = x1 - x0;
      out->today_h = cell_w;
      break;
    }
  }
}

static const ServicePane *calendar_resolve_pane(const Host *h,
                                                const HostCalendarView *cal,
                                                const ServicePane *p) {
  if (p)
    return p;
  if (!h || !h->svc || !cal)
    return NULL;
  return utility_target_pane(h, cal->pane, cal->base_view, cal->base_nopane);
}

static void calendar_target_metrics(const Host *h, const HostCalendarView *cal,
                                    const ServicePane *p, int *x0_out,
                                    int *x1_out, int *rows_out) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int W = h ? h->width * s : 0;
  int x0 = 0;
  int x1 = 0;
  int rows = 1;
  const ServicePane *tp = calendar_resolve_pane(h, cal, p);

  if (h && tp) {
    x0 = h->margin_px +
         (int)llround((double)tp->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(tp->x + tp->cols) * h->cell_w);
    if (x0 < 0)
      x0 = 0;
    if (x1 > W)
      x1 = W;
    if (x1 < x0)
      x1 = x0;
    rows = host_pane_render_rows(h, tp);
    if (rows < 1)
      rows = 1;
  }
  else if (h) {
    x0 = h->margin_px;
    x1 = W - h->margin_px;
    if (x0 < 0)
      x0 = 0;
    if (x1 > W)
      x1 = W;
    if (x1 < x0)
      x1 = x0;
    rows = host_local_content_rows(h);
    if (rows < 1)
      rows = 1;
  }
  if (x0_out)
    *x0_out = x0;
  if (x1_out)
    *x1_out = x1;
  if (rows_out)
    *rows_out = rows;
}

/* Compute clamped lines/rows/scroll for the calendar's target pane. */
static void calendar_view_metrics(const Host *h, const HostCalendarView *cal,
                                  const ServicePane *p, CalendarLayout *layout,
                                  int *lines_out, int *rows_out,
                                  int *scroll_out) {
  int x0 = 0;
  int x1 = 0;
  int rows = 1;
  int width;
  CalendarLayout local;
  int scroll;
  int max_scroll;

  calendar_target_metrics(h, cal, p, &x0, &x1, &rows);
  width = x1 - x0;
  calendar_build_layout(h, cal, width, &local);
  scroll = cal ? cal->scroll : 0;
  max_scroll = local.total_lines > rows ? local.total_lines - rows : 0;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  if (layout)
    *layout = local;
  if (lines_out)
    *lines_out = local.total_lines;
  if (rows_out)
    *rows_out = rows;
  if (scroll_out)
    *scroll_out = scroll;
}

static const char *calendar_view_name(const HostCalendarView *cal) {
  return cal && cal->full ? "year" : "three";
}

static const char *calendar_override_name(int ov) {
  if (ov == 1)
    return "valid";
  if (ov == 2)
    return "invalid";
  return "none";
}

static void calendar_log_date(const HostCalendarView *cal, const char *source) {
  if (!cal)
    return;
  printf("info calendar_date source=%s env_override=%s year=%d month=%d "
         "day=%d weekday=%d source_event=%s\n",
         cal->date_source, calendar_override_name(cal->env_override),
         cal->year, cal->month + 1, cal->day,
         host_calendar_weekday(cal->year, cal->month, cal->day),
         source ? source : "");
  fflush(stdout);
}

static void calendar_log_months(const HostCalendarView *cal,
                                const char *source) {
  HostCalendarMonth months[HOST_CALENDAR_MAX_MONTHS];
  int n;
  int i;

  if (!cal)
    return;
  n = host_calendar_month_list(cal->year, cal->month, cal->full, months,
                               HOST_CALENDAR_MAX_MONTHS);
  for (i = 0; i < n; i++) {
    int today_day = (months[i].year == cal->year &&
                     months[i].month == cal->month) ? cal->day : 0;

    printf("info calendar_month view=%s index=%d year=%d month=%d "
           "name=\"%s\" days=%d first_weekday=%d rows=%d today_day=%d "
           "source=%s\n",
           calendar_view_name(cal), i, months[i].year, months[i].month + 1,
           host_calendar_month_name(months[i].month), months[i].days,
           months[i].first_weekday, months[i].rows, today_day,
           source ? source : "");
    printf("info calendar_dows view=%s index=%d dows=\"MTWTFSS\" "
           "leading_blanks=%d trailing_blanks=%d source=%s\n",
           calendar_view_name(cal), i, months[i].first_weekday,
           months[i].rows * 7 - months[i].first_weekday - months[i].days,
           source ? source : "");
  }
  fflush(stdout);
}

static void calendar_log_layout(const Host *h, const HostCalendarView *cal,
                                const ServicePane *p, const char *source) {
  const ServicePane *tp;
  int x0 = 0;
  int x1 = 0;
  int rows = 1;
  int lines = 0;
  int scroll = 0;
  int width;
  int content_y0;
  int content_h;
  int today_x = 0;
  int today_y = 0;
  int today_visible = 0;
  CalendarLayout lay;
  char esc_pane[192];

  if (!h || !cal)
    return;
  tp = calendar_resolve_pane(h, cal, p);
  calendar_target_metrics(h, cal, p, &x0, &x1, &rows);
  width = x1 - x0;
  calendar_view_metrics(h, cal, tp, &lay, &lines, &rows, &scroll);
  calendar_build_layout(h, cal, width, &lay);
  if (tp) {
    int py0 = h->content_top + tp->y * h->line_h;

    content_y0 = py0 + host_pane_modeline_rows(h, tp) * h->line_h;
  }
  else {
    content_y0 = host_local_content_y0(h);
    if (h->svc && h->content_top + HOST_PANE_MODELINE_ROWS * h->line_h >
                      h->status_top)
      content_y0 = h->status_top;
  }
  content_h = rows * h->line_h;
  if (content_y0 + content_h > h->status_top)
    content_h = h->status_top - content_y0;
  if (content_h < 0)
    content_h = 0;
  if (lay.today_index >= 0) {
    today_x = x0 + lay.today_x;
    today_y = content_y0 + lay.today_y - scroll * h->line_h;
    if (lay.today_w > 0 && lay.today_h > 0 &&
        today_x < x1 && today_x + lay.today_w > x0 &&
        today_y < content_y0 + content_h &&
        today_y + lay.today_h > content_y0)
      today_visible = 1;
  }
  utility_log_text(cal->pane, esc_pane, sizeof(esc_pane));
  printf("info calendar_layout view=%s pane=%s mode_key=calendar months=%d "
         "year=%d month=%d day=%d date_source=%s lines=%d scroll=%d "
         "rows=%d total_h=%d content_x=%d content_y=%d content_w=%d "
         "content_h=%d container_w=%d month_w=%d month_cols=%d month_rows=%d "
         "cell=%dx%d today_index=%d today_row=%d today_col=%d today_x=%d "
         "today_y=%d today_w=%d today_h=%d today_visible=%d theme=%s "
         "scale=%d source=%s no_mutation=1\n",
         calendar_view_name(cal), esc_pane,
         lay.n_months, cal->year, cal->month + 1, cal->day,
         cal->date_source, lines, scroll, rows, lay.content_height, x0,
         content_y0, width, content_h, lay.container_w, lay.month_w,
         lay.cols, (lay.n_months + lay.cols - 1) / (lay.cols > 0 ? lay.cols : 1),
         lay.cell_w, lay.cell_h, lay.today_index, lay.today_row,
         lay.today_col, today_x, today_y, lay.today_w, lay.today_h,
         today_visible, host_theme_name(h), h->scale > 0 ? h->scale : 1,
         source ? source : "");
  fflush(stdout);
}

static void calendar_close_ui(Host *h, const char *source, const char *action) {
  HostCalendarView *cal = h ? &h->calendar_view : NULL;
  const char *act = action ? action : "close";
  const char *src = source ? source : "";
  int bury = strcmp(act, "bury") == 0;

  if (!h || !cal || !cal->active)
    return;
  printf("info calendar_close action=%s pane=%s mode_key=calendar view=%s "
         "months=%d year=%d month=%d day=%d lines=%d scroll=%d "
         "generation=%d source=%s\n",
         act, cal->pane, calendar_view_name(cal), cal->full ? 12 : 3,
         cal->year, cal->month + 1, cal->day, cal->last_lines, cal->scroll,
         cal->generation, src);
  fflush(stdout);
  cal->active = 0;
  cal->suppress_close = 0;
  if (!bury) {
    cal->initialized = 0;
    cal->full = 0;
    cal->scroll = 0;
    cal->last_lines = 0;
    cal->generation = 0;
    cal->year = 1970;
    cal->month = 0;
    cal->day = 1;
    cal->date_source[0] = '\0';
    cal->env_override = 0;
    cal->base_view[0] = '\0';
    cal->pane[0] = '\0';
    cal->base_nopane = 0;
  }
  h->pending_prefix[0] = '\0';
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
}

static void calendar_resolve_into(HostCalendarView *cal) {
  int year = 1970;
  int month = 0;
  int day = 1;
  char src[16];
  int ov = 0;

  src[0] = '\0';
  host_calendar_resolve_date(&year, &month, &day, src, sizeof(src), &ov);
  cal->year = year;
  cal->month = month;
  cal->day = day;
  snprintf(cal->date_source, sizeof(cal->date_source), "%s",
           src[0] ? src : "local");
  cal->env_override = ov;
}

int host_calendar_view_open(Host *h, const char *source) {
  HostCalendarView *cal;
  const char *src = source && source[0] ? source : "command";
  char pane[HOST_UTILITY_PANE_CAP];
  char base_view[HOST_UTILITY_VIEW_CAP];
  int base_nopane = 0;
  int was_initialized;
  int was_active;
  int scroll = 0;
  int rows = 0;
  int lines = 0;
  char esc_pane[192];

  if (!h || (!h->svc && !h->core))
    return 0;
  cal = &h->calendar_view;
  if (h->describe_key_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_DESCRIBE_KEY, src, "close");
  if (h->ascii_view.active)
    host_utility_close_ui(h, HOST_UTILITY_KIND_ASCII, src, "close");
  h->host_describe_status[0] = '\0';
  utility_pane_base_match(h, pane, base_view, &base_nopane);
  if (h->svc && !base_view[0] && !base_nopane) {
    printf("info calendar_open ok=0 active=0 reason=no_pane source=%s "
           "no_mutation=1\n", src);
    fflush(stdout);
    return 0;
  }
  was_initialized = cal->initialized;
  was_active = cal->active;
  if (!was_initialized) {
    cal->full = 0;
    cal->scroll = 0;
    cal->generation = 0;
  }
  if (was_active && strcmp(cal->base_view, base_view) != 0)
    cal->scroll = 0;
  snprintf(cal->pane, sizeof(cal->pane), "%s", pane);
  snprintf(cal->base_view, sizeof(cal->base_view), "%s", base_view);
  cal->base_nopane = base_nopane;
  cal->active = 1;
  cal->initialized = 1;
  cal->suppress_close = 0;
  calendar_resolve_into(cal);
  calendar_view_metrics(h, cal, NULL, NULL, &lines, &rows, &scroll);
  cal->scroll = scroll;
  cal->last_lines = lines;
  utility_log_text(cal->pane, esc_pane, sizeof(esc_pane));
  printf("info calendar_open ok=1 active=1 pane=%s mode_key=calendar "
         "view=%s months=%d year=%d month=%d day=%d date_source=%s "
         "env_override=%s lines=%d scroll=%d rows=%d generation=%d reused=%d "
         "refreshed=%d source=%s no_mutation=1\n",
         esc_pane, calendar_view_name(cal),
         cal->full ? 12 : 3, cal->year, cal->month + 1, cal->day,
         cal->date_source, calendar_override_name(cal->env_override), lines,
         scroll, rows, cal->generation, was_initialized ? 1 : 0,
         was_active ? 1 : 0, src);
  fflush(stdout);
  calendar_log_date(cal, src);
  calendar_log_months(cal, src);
  calendar_log_layout(h, cal, NULL, src);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

static int calendar_set_full(Host *h, int full, const char *action,
                             const char *source) {
  HostCalendarView *cal;
  const char *src = source && source[0] ? source : "command";
  const char *act = action ? action : (full ? "year" : "three");
  int scroll = 0;
  int rows = 0;
  int lines = 0;
  char esc_pane[192];

  if (!h || !h->calendar_view.active)
    return 0;
  if (!host_utility_on_active_pane(h))
    return 0;
  cal = &h->calendar_view;
  cal->full = full ? 1 : 0;
  cal->generation++;
  calendar_resolve_into(cal);
  calendar_view_metrics(h, cal, NULL, NULL, &lines, &rows, &scroll);
  cal->scroll = scroll;
  cal->last_lines = lines;
  utility_log_text(cal->pane, esc_pane, sizeof(esc_pane));
  printf("info calendar_toggle action=%s pane=%s mode_key=calendar view=%s "
         "months=%d year=%d month=%d day=%d date_source=%s env_override=%s "
         "lines=%d scroll=%d rows=%d generation=%d source=%s no_mutation=1\n",
         act, esc_pane, calendar_view_name(cal),
         cal->full ? 12 : 3, cal->year, cal->month + 1, cal->day,
         cal->date_source, calendar_override_name(cal->env_override), lines,
         scroll, rows, cal->generation, src);
  fflush(stdout);
  calendar_log_date(cal, src);
  calendar_log_months(cal, src);
  calendar_log_layout(h, cal, NULL, src);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_calendar_view_year(Host *h, const char *source) {
  return calendar_set_full(h, 1, "year", source);
}

int host_calendar_view_three(Host *h, const char *source) {
  return calendar_set_full(h, 0, "three", source);
}

int host_calendar_view_refresh(Host *h, const char *source) {
  HostCalendarView *cal;
  const char *src = source && source[0] ? source : "command";
  int scroll = 0;
  int rows = 0;
  int lines = 0;
  char esc_pane[192];

  if (!h || !h->calendar_view.active)
    return 0;
  cal = &h->calendar_view;
  cal->generation++;
  calendar_resolve_into(cal);
  calendar_view_metrics(h, cal, NULL, NULL, &lines, &rows, &scroll);
  cal->scroll = scroll;
  cal->last_lines = lines;
  utility_log_text(cal->pane, esc_pane, sizeof(esc_pane));
  printf("info calendar_refresh ok=1 pane=%s mode_key=calendar view=%s "
         "months=%d year=%d month=%d day=%d date_source=%s env_override=%s "
         "lines=%d scroll=%d rows=%d generation=%d cache=killed rebuilt=1 "
         "source=%s no_mutation=1\n",
         esc_pane, calendar_view_name(cal),
         cal->full ? 12 : 3, cal->year, cal->month + 1, cal->day,
         cal->date_source, calendar_override_name(cal->env_override), lines,
         scroll, rows, cal->generation, src);
  fflush(stdout);
  calendar_log_date(cal, src);
  calendar_log_months(cal, src);
  calendar_log_layout(h, cal, NULL, src);
  h->redraw_needed = 1;
  h->redraw_partial_ok = 0;
  return 1;
}

int host_calendar_view_scroll_by(Host *h, int delta, const char *source) {
  HostCalendarView *cal;
  int scroll = 0;
  int rows = 0;
  int lines = 0;
  int before;
  int max_scroll;
  char esc_pane[192];

  if (!h || !h->calendar_view.active || delta == 0)
    return 0;
  cal = &h->calendar_view;
  calendar_view_metrics(h, cal, NULL, NULL, &lines, &rows, &scroll);
  max_scroll = lines > rows ? lines - rows : 0;
  before = cal->scroll;
  {
    long long want = (long long)before + (long long)delta;

    if (want < 0)
      want = 0;
    if (want > max_scroll)
      want = max_scroll;
    cal->scroll = (int)want;
  }
  cal->last_lines = lines;
  utility_log_text(cal->pane, esc_pane, sizeof(esc_pane));
  printf("info calendar_scroll action=scroll pane=%s mode_key=calendar "
         "view=%s delta=%d lines=%d scroll=%d old_scroll=%d rows=%d "
         "max_scroll=%d moved=%d source=%s no_mutation=1\n",
         esc_pane, calendar_view_name(cal), delta, lines,
         cal->scroll, before, rows, max_scroll,
         cal->scroll != before ? 1 : 0, source ? source : "key");
  fflush(stdout);
  if (cal->scroll != before)
    h->redraw_needed = 1;
  return cal->scroll != before;
}

int host_calendar_view_page_key(Host *h, const char *seq, const char *source) {
  int body;
  int dir;

  if (!h || !h->calendar_view.active || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  dir = host_display_page_key_dir(seq);
  if (dir == 0)
    return 0;
  {
    int lines = 0;
    int rows = 0;
    int scroll = 0;

    calendar_view_metrics(h, &h->calendar_view, NULL, NULL, &lines, &rows,
                          &scroll);
    body = rows > 1 ? rows - 1 : 1;
  }
  host_calendar_view_scroll_by(h, dir > 0 ? body : -body,
                               source ? source : "key");
  return 1;
}

int host_calendar_view_key(Host *h, const char *seq) {
  int body;
  int lines = 0;
  int rows = 0;
  int scroll = 0;

  if (!h || !h->calendar_view.active || !seq)
    return 0;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    calendar_close_ui(h, "key", "close");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    calendar_close_ui(h, "key", "bury");
    return 1;
  }
  if (strcmp(seq, "y") == 0) {
    (void)host_execute_named(h, "year", "key", "run");
    return 1;
  }
  if (strcmp(seq, "3") == 0) {
    (void)host_execute_named(h, "three", "key", "run");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_execute_named(h, "refresh", "key", "run");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0 || strcmp(seq, "n") == 0) {
    host_calendar_view_scroll_by(h, 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0 || strcmp(seq, "p") == 0) {
    host_calendar_view_scroll_by(h, -1, "key");
    return 1;
  }
  if (host_calendar_view_page_key(h, seq, "key"))
    return 1;
  calendar_view_metrics(h, &h->calendar_view, NULL, NULL, &lines, &rows,
                        &scroll);
  body = rows > 1 ? rows - 1 : 1;
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0) {
    host_calendar_view_scroll_by(h, body, "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0) {
    host_calendar_view_scroll_by(h, -body, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_calendar_view_scroll_by(h, -0x7fffffff, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_calendar_view_scroll_by(h, 0x7fffffff, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_calendar_view_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h || !split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "open") == 0) {
    if (!host_calendar_view_open(h, "script"))
      return -1;
  }
  else if (strcmp(action, "close") == 0)
    calendar_close_ui(h, "script", "close");
  else if (strcmp(action, "bury") == 0)
    calendar_close_ui(h, "script", "bury");
  else if (strcmp(action, "refresh") == 0 ||
           strcmp(action, "reload") == 0)
    (void)host_calendar_view_refresh(h, "script");
  else if (strcmp(action, "year") == 0 ||
           strcmp(action, "toggle-year") == 0)
    (void)host_calendar_view_year(h, "script");
  else if (strcmp(action, "three") == 0)
    (void)host_calendar_view_three(h, "script");
  else if (strcmp(action, "toggle") == 0)
    (void)calendar_set_full(h, h->calendar_view.full ? 0 : 1,
                            h->calendar_view.full ? "three" : "year",
                            "script");
  else if (strcmp(action, "status") == 0) {
    HostCalendarView *cal = &h->calendar_view;
    char esc_pane[192];

    utility_log_text(cal->pane, esc_pane, sizeof(esc_pane));
    if (!cal->active) {
      printf("info calendar_status active=0 pane= mode_key=calendar "
             "view=three months=3 year=0 month=0 day=0 date_source=none "
             "lines=0 scroll=0 rows=%d generation=0 source=script\n",
             utility_body_rows(h, NULL));
      fflush(stdout);
    }
    else {
      int lines = 0;
      int rows = 0;
      int scroll = 0;

      calendar_view_metrics(h, cal, NULL, NULL, &lines, &rows, &scroll);
      printf("info calendar_status active=1 pane=%s mode_key=calendar "
             "view=%s months=%d year=%d month=%d day=%d date_source=%s "
             "env_override=%s lines=%d scroll=%d rows=%d generation=%d "
             "source=script\n",
             esc_pane, calendar_view_name(cal),
             cal->full ? 12 : 3, cal->year, cal->month + 1, cal->day,
             cal->date_source, calendar_override_name(cal->env_override),
             lines, scroll, rows, cal->generation);
      fflush(stdout);
      calendar_log_layout(h, cal, NULL, "script");
    }
  }
  else if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0)
    host_calendar_view_scroll_by(h, 1, "script");
  else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0)
    host_calendar_view_scroll_by(h, -1, "script");
  else if (strcmp(action, "page-down") == 0 ||
           strcmp(action, "page-up") == 0) {
    int lines = 0;
    int rows = 0;
    int scroll = 0;

    calendar_view_metrics(h, &h->calendar_view, NULL, NULL, &lines, &rows,
                          &scroll);
    host_calendar_view_scroll_by(h, strcmp(action, "page-down") == 0
                                         ? (rows > 1 ? rows - 1 : 1)
                                         : -(rows > 1 ? rows - 1 : 1),
                                  "script");
  }
  else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0)
    host_calendar_view_scroll_by(h, -0x7fffffff, "script");
  else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0)
    host_calendar_view_scroll_by(h, 0x7fffffff, "script");
  else
    return -1;
  h->redraw_needed = 1;
  return 0;
}

/* ---------- calendar draw helpers ---------- */

static void calendar_fill_clip(ShmBuffer *b, int x0, int y0, int x1,
                               int y1, HostColor c, int clip_x0, int clip_y0,
                               int clip_x1, int clip_y1) {
  if (x0 < clip_x0)
    x0 = clip_x0;
  if (y0 < clip_y0)
    y0 = clip_y0;
  if (x1 > clip_x1)
    x1 = clip_x1;
  if (y1 > clip_y1)
    y1 = clip_y1;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, c);
}

static void calendar_fill_rounded_top(ShmBuffer *b, int x0, int y0, int x1,
                                      int y1, int radius, HostColor c,
                                      int clip_x0, int clip_y0, int clip_x1,
                                      int clip_y1) {
  int r = radius;
  int y;
  int x;

  if (y1 <= y0 || x1 <= x0)
    return;
  if (r > (y1 - y0))
    r = y1 - y0;
  if (r > (x1 - x0) / 2)
    r = (x1 - x0) / 2;
  if (r < 1) {
    calendar_fill_clip(b, x0, y0, x1, y1, c, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    return;
  }
  for (y = y0; y < y1; y++) {
    int inset = 0;

    if (y < y0 + r) {
      double dy = (double)((y0 + r) - y);
      double dx = sqrt((double)r * (double)r - dy * dy);
      int covered = (int)llround((double)r - dx);

      if (covered > 0)
        inset = covered;
    }
    x = x0 + inset;
    if (x < x0)
      x = x0;
    calendar_fill_clip(b, x, y, x1 - inset, y + 1, c, clip_x0, clip_y0,
                       clip_x1, clip_y1);
  }
}

static void calendar_stroke_rounded_rect(ShmBuffer *b, int x0, int y0,
                                         int x1, int y1, int t, int radius,
                                         HostColor c, int clip_x0, int clip_y0,
                                         int clip_x1, int clip_y1) {
  int r = radius;
  int y;
  int x;

  if (x1 <= x0 || y1 <= y0 || t < 1)
    return;
  if (t > (x1 - x0) / 2)
    t = (x1 - x0) / 2;
  if (t > (y1 - y0) / 2)
    t = (y1 - y0) / 2;
  if (t < 1)
    t = 1;
  if (r > (x1 - x0) / 2)
    r = (x1 - x0) / 2;
  if (r > (y1 - y0) / 2)
    r = (y1 - y0) / 2;
  if (r < 1) {
    calendar_fill_clip(b, x0, y0, x1, y0 + t, c, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    calendar_fill_clip(b, x0, y1 - t, x1, y1, c, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    calendar_fill_clip(b, x0, y0, x0 + t, y1, c, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    calendar_fill_clip(b, x1 - t, y0, x1, y1, c, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    return;
  }
  /* Straight edge segments between corner arcs. */
  calendar_fill_clip(b, x0 + r, y0, x1 - r, y0 + t, c, clip_x0, clip_y0,
                     clip_x1, clip_y1);
  calendar_fill_clip(b, x0 + r, y1 - t, x1 - r, y1, c, clip_x0, clip_y0,
                     clip_x1, clip_y1);
  calendar_fill_clip(b, x0, y0 + r, x0 + t, y1 - r, c, clip_x0, clip_y0,
                     clip_x1, clip_y1);
  calendar_fill_clip(b, x1 - t, y0 + r, x1, y1 - r, c, clip_x0, clip_y0,
                     clip_x1, clip_y1);
  /* Rounded corner arcs: points between inner radius r-t and outer radius r
   * from each rounded corner center. */
  {
    int qi;

    for (qi = 0; qi < 4; qi++) {
      int cx = (qi == 0 || qi == 3) ? x0 + r : x1 - r;
      int cy = (qi < 2) ? y0 + r : y1 - r;
      int bx0 = (qi == 0 || qi == 3) ? x0 : x1 - r;
      int by0 = (qi < 2) ? y0 : y1 - r;

      for (y = by0; y < by0 + r; y++) {
        for (x = bx0; x < bx0 + r; x++) {
          long long dx = x - cx;
          long long dy = y - cy;
          long long d2 = dx * dx + dy * dy;
          long long ro = (long long)r * r;
          long long ri = (long long)(r - t) * (r - t);

          if (d2 <= ro && d2 >= ri &&
              x >= clip_x0 && x < clip_x1 &&
              y >= clip_y0 && y < clip_y1)
            buf_set_color(b, x, y, c);
        }
      }
    }
  }
}

static void calendar_draw_centered(Host *h, ShmBuffer *b, const char *text,
                                   int x0, int x1, int y0, int y1,
                                   HostColor color, int clip_x0, int clip_y0,
                                   int clip_x1, int clip_y1) {
  int cols;
  double text_w;
  double pen;
  int row_h;
  int baseline;

  if (!text || !text[0] || x1 <= x0 || y1 <= y0 || h->line_h <= 0)
    return;
  cols = display_width_segment(text, strlen(text), NULL);
  text_w = (double)cols * h->cell_w;
  pen = (double)x0 + ((double)(x1 - x0) - text_w) / 2.0;
  if (pen < (double)x0)
    pen = (double)x0;
  row_h = y1 - y0;
  baseline = y0 + (row_h - h->line_h) / 2 + h->ascent_px;
  if (baseline < y0 + h->ascent_px)
    baseline = y0 + h->ascent_px;
  draw_text_run(h, b, text, strlen(text), pen, (double)baseline, clip_x0,
                clip_y0, clip_x1, clip_y1, color, 0);
}

static void calendar_draw_view(Host *h, ShmBuffer *b, const ServicePane *p,
                               int x0, int y0, int x1, int y1,
                               int content_y0, int content_rows) {
  const HostPalette *pal;
  HostCalendarView *cal;
  CalendarLayout lay;
  int content_bottom;
  int scroll;
  int scroll_off;
  int width;
  int i;

  (void)y0;
  if (!h || !b || !calendar_visible_on_pane(h, p))
    return;
  pal = host_palette(h);
  if (!pal || content_rows < 1 || x1 <= x0 || y1 <= content_y0)
    return;
  cal = &h->calendar_view;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0)
    return;
  width = x1 - x0;
  calendar_build_layout(h, cal, width, &lay);
  if (!lay.valid || lay.n_months <= 0)
    return;
  scroll = cal->scroll;
  if (scroll < 0)
    scroll = 0;
  if (scroll > (lay.total_lines > content_rows
                    ? lay.total_lines - content_rows
                    : 0))
    scroll = lay.total_lines > content_rows ? lay.total_lines - content_rows
                                           : 0;
  scroll_off = scroll * h->line_h;
  for (i = 0; i < lay.n_months; i++) {
    const HostCalendarMonth *m = &lay.months[i];
    int month_x = x0 + lay.month_x[i];
    int month_y = content_y0 + lay.month_y[i] - scroll_off;
    int inner_left = month_x + lay.month_pad;
    int inner_w = lay.month_w - 2 * lay.month_pad;
    int header_y0 = month_y + lay.month_pad;
    int header_y1 = header_y0 + lay.header_h;
    int dows_y0 = header_y1;
    int dows_y1 = dows_y0 + lay.dows_h;
    int days_y0 = dows_y1;
    int col;
    int row;
    int clip_x0 = x0;
    int clip_x1 = x1;
    int clip_y0 = content_y0;
    int clip_y1 = content_bottom;

    if (month_x + lay.month_w <= x0 || month_x >= x1)
      continue;
    if (days_y0 + m->rows * lay.cell_h < content_y0 ||
        header_y0 >= content_bottom)
      continue;
    if (inner_w <= 0)
      continue;
    /* Month header band. */
    calendar_fill_rounded_top(b, inner_left, header_y0,
                              inner_left + inner_w, header_y1,
                              lay.px / 4, pal->status_bg, clip_x0, clip_y0,
                              clip_x1, clip_y1);
    calendar_draw_centered(h, b, host_calendar_month_name(m->month),
                           inner_left, inner_left + inner_w, header_y0,
                           header_y1, pal->text_primary, clip_x0, clip_y0,
                           clip_x1, clip_y1);
    /* Weekday header band M T W T F S S. */
    calendar_fill_clip(b, inner_left, dows_y0, inner_left + inner_w,
                       dows_y1, pal->status_bg, clip_x0, clip_y0, clip_x1,
                       clip_y1);
    if (lay.cell_w > 0) {
      static const char *const dows[7] = { "M", "T", "W", "T", "F", "S", "S" };

      for (col = 0; col < 7; col++) {
        int cx0 = inner_left + (col * inner_w) / 7;
        int cx1 = inner_left + ((col + 1) * inner_w) / 7;

        calendar_draw_centered(h, b, dows[col], cx0, cx1, dows_y0, dows_y1,
                               pal->text_primary, clip_x0, clip_y0, clip_x1,
                               clip_y1);
      }
      /* Days grid: Monday-first, leading blanks, days 1..last. */
      for (row = 0; row < m->rows; row++) {
        int row_y0 = days_y0 + row * lay.cell_h;
        int row_y1 = row_y0 + lay.cell_h;

        if (row_y1 <= content_y0 || row_y0 >= content_bottom)
          continue;
        for (col = 0; col < 7; col++) {
          int idx = row * 7 + col;
          int day = idx - m->first_weekday + 1;
          int cx0;
          int cx1;
          int is_today;
          char num[16];

          if (day < 1 || day > m->days)
            continue;
          cx0 = inner_left + (col * inner_w) / 7;
          cx1 = inner_left + ((col + 1) * inner_w) / 7;
          is_today = (m->year == cal->year && m->month == cal->month &&
                      day == cal->day);
          if (is_today) {
            int t = lay.s;
            int radius = lay.px / 4;

            if (t < 1)
              t = 1;
            calendar_fill_clip(b, cx0, row_y0, cx1, row_y1, pal->status_bg,
                               clip_x0, clip_y0, clip_x1, clip_y1);
            calendar_stroke_rounded_rect(b, cx0, row_y0, cx1, row_y1, t,
                                         radius, pal->syntax[SYN_STRING],
                                         clip_x0, clip_y0, clip_x1, clip_y1);
          }
          snprintf(num, sizeof(num), "%d", day);
          calendar_draw_centered(h, b, num, cx0, cx1, row_y0, row_y1,
                                 is_today ? pal->text_emph
                                          : pal->text_primary,
                                 clip_x0, clip_y0, clip_x1, clip_y1);
        }
      }
    }
  }
}

/* ---------- status / render / modeline ---------- */

int host_utility_status_text(Host *h, char *out, size_t cap, int log_safe) {
  (void)log_safe;
  if (!h || !out || cap == 0)
    return 0;
  if (describe_key_visible_on_active(h)) {
    char key[256];
    char cmd[256];

    utility_safe_text(h->describe_key_view.key[0] ? h->describe_key_view.key
                                                  : "?",
                      key, sizeof(key));
    utility_safe_text(h->describe_key_view.found
                          ? h->describe_key_view.command
                          : "unbound",
                      cmd, sizeof(cmd));
    snprintf(out, cap, "Help: Describe Key  %s -> %s", key, cmd);
    if (h->describe_key_view.action_status[0]) {
      size_t used = strlen(out);
      char st[256];

      utility_safe_text(h->describe_key_view.action_status, st, sizeof(st));
      if (used + 3 + strlen(st) < cap)
        snprintf(out + used, cap - used, "  %s", st);
    }
    return 1;
  }
  if (ascii_visible_on_active(h)) {
    if (h->ascii_view.verbose)
      snprintf(out, cap, "ASCII  verbose");
    else
      snprintf(out, cap, "ASCII");
    return 1;
  }
  if (calendar_visible_on_active(h)) {
    const HostCalendarView *c = &h->calendar_view;

    if (c->full)
      snprintf(out, cap, "Calendar  year %d", c->year);
    else
      snprintf(out, cap, "Calendar  %s %d",
               host_calendar_month_name(c->month), c->year);
    return 1;
  }
  if (cuts_visible_on_active(h)) {
    const HostCutsView *c = &h->cuts_view;

    if (c->count == 1)
      snprintf(out, cap, "Cuts: 1 cut");
    else if (c->count > 1)
      snprintf(out, cap, "Cuts: %d cuts", c->count);
    else
      snprintf(out, cap, "Cuts");
    return 1;
  }
  return 0;
}

int host_utility_pane_metrics(const Host *h, const ServicePane *p,
                              int *total_out, int *scroll_out) {
  if (!h || !host_utility_view_visible_on_pane(h, p))
    return 0;
  if (describe_key_visible_on_pane(h, p)) {
    char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
    int n = describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES);

    if (total_out)
      *total_out = n;
    if (scroll_out)
      *scroll_out = h->describe_key_view.scroll;
    return 1;
  }
  if (ascii_visible_on_pane(h, p)) {
    char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
    int n = 0;
    int cols = ascii_pane_width(h, &h->ascii_view);

    ascii_build_lines_for_width(h, h->ascii_view.verbose, cols, lines,
                                HOST_UTILITY_MAX_LINES, &n, NULL);
    if (total_out)
      *total_out = n;
    if (scroll_out)
      *scroll_out = h->ascii_view.scroll;
    return 1;
  }
  if (calendar_visible_on_pane(h, p)) {
    int lines = 0;
    int rows = 0;
    int scroll = 0;

    calendar_view_metrics(h, &h->calendar_view, p, NULL, &lines, &rows,
                          &scroll);
    if (total_out)
      *total_out = lines;
    if (scroll_out)
      *scroll_out = scroll;
    return 1;
  }
  if (cuts_visible_on_pane(h, p)) {
    const HostCutsView *c = &h->cuts_view;
    HostCutsLayout lay;
    int rows;
    int max_scroll;
    int scroll;

    cuts_build_layout(c, &lay);
    rows = cuts_body_rows(h);
    if (rows < 1)
      rows = 1;
    max_scroll = lay.total_rows > rows ? lay.total_rows - rows : 0;
    scroll = c->scroll;
    if (scroll < 0)
      scroll = 0;
    if (scroll > max_scroll)
      scroll = max_scroll;
    if (total_out)
      *total_out = lay.total_rows;
    if (scroll_out)
      *scroll_out = scroll;
    return 1;
  }
  return 0;
}

int host_utility_pane_scroll_to(Host *h, const ServicePane *p, int y,
                                const char *source) {
  if (!h || !host_utility_view_visible_on_pane(h, p))
    return 0;
  if (describe_key_visible_on_pane(h, p)) {
    int cur = h->describe_key_view.scroll;

    return host_describe_key_view_scroll_by(h, y - cur,
                                            source ? source : "pointer");
  }
  if (ascii_visible_on_pane(h, p)) {
    int cur = h->ascii_view.scroll;

    return host_ascii_view_scroll_by(h, y - cur,
                                     source ? source : "pointer");
  }
  if (calendar_visible_on_pane(h, p)) {
    int cur = h->calendar_view.scroll;

    return host_calendar_view_scroll_by(h, y - cur,
                                        source ? source : "pointer");
  }
  if (cuts_visible_on_pane(h, p)) {
    int cur = h->cuts_view.scroll;

    return host_cuts_view_scroll_by(h, y - cur,
                                    source ? source : "pointer");
  }
  return 0;
}

static void utility_draw_lines(Host *h, ShmBuffer *b,
                               char lines[][HOST_UTILITY_LINE_CAP], int n,
                               int scroll, int x0, int y0, int x1, int y1,
                               int content_y0, int content_rows,
                               int heading_title) {
  const HostPalette *pal = host_palette(h);
  int s = h && h->scale > 0 ? h->scale : 1;
  int content_bottom = content_y0 + content_rows * h->line_h;
  int row;

  if (!h || !b || !pal)
    return;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= content_y0 || x1 <= x0)
    return;
  if (n <= 0) {
    const char *msg = "(no details)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 4 * s),
                  (double)content_y0 + (double)h->ascent_px, x0, content_y0,
                  x1, content_bottom, pal->text_dim, 0);
    return;
  }
  if (scroll < 0)
    scroll = 0;
  for (row = 0; row < content_rows; row++) {
    int idx = scroll + row;
    int row_y = content_y0 + row * h->line_h;
    double baseline = (double)row_y + (double)h->ascent_px;
    HostColor color;
    int heading;

    if (idx < 0 || idx >= n)
      break;
    if (!lines[idx][0])
      continue;
    heading = strncmp(lines[idx], "  D  H", 6) == 0 ||
              (lines[idx][0] == 'D' && strstr(lines[idx], " H ") != NULL);
    (void)heading_title;
    if (heading)
      color = pal->text_emph;
    else
      color = pal->text_primary;
    draw_text_run(h, b, lines[idx], strlen(lines[idx]),
                  (double)(x0 + 4 * s), baseline, x0, content_y0, x1,
                  content_bottom, color, 0);
  }
  (void)y0;
}

typedef struct {
  int start;
  int end;
  int col;
} AsciiDrawSpan;

static const AsciiDrawSpan ascii_draw_default_spans[4] = {
  { 0, 3, 0 },   /* D */
  { 4, 6, 1 },   /* H */
  { 7, 10, 3 },  /* O */
  { 11, 14, 4 }  /* C */
};

static const AsciiDrawSpan ascii_draw_verbose_spans[8] = {
  { 0, 3, 0 },    /* D */
  { 4, 6, 1 },    /* H */
  { 7, 14, 2 },   /* B */
  { 15, 18, 3 },  /* O */
  { 19, 22, 4 },  /* C */
  { 23, 26, 5 },  /* ctrl */
  { 27, 29, 6 },  /* spec */
  { 30, 56, 7 }   /* long */
};

static const char *const ascii_draw_labels[8] = {
  "D", "H", "B", "O", "C", "ctrl", "spec", "long"
};

static void ascii_draw_trimmed(char *s) {
  char *p = s;
  size_t n;

  if (!s)
    return;
  while (*p == ' ')
    p++;
  if (p != s)
    memmove(s, p, strlen(p) + 1);
  n = strlen(s);
  while (n > 0 && s[n - 1] == ' ')
    s[--n] = '\0';
}

static void ascii_draw_cell(Host *h, ShmBuffer *b, const char *text,
                            int cell_x0, int cell_x1, int row_top,
                            int clip_bottom, int baseline, HostColor color,
                            int right_align, int pad) {
  int clip_x0;
  int clip_x1;
  double width;
  double pen;

  if (!h || !b || !text || !text[0])
    return;
  clip_x0 = cell_x0 + pad;
  clip_x1 = cell_x1 - pad;
  if (clip_x1 <= clip_x0) {
    clip_x0 = cell_x0;
    clip_x1 = cell_x1;
  }
  if (clip_x1 <= clip_x0 || clip_bottom <= row_top)
    return;
  width = (double)strlen(text) * h->cell_w;
  if (right_align) {
    pen = (double)clip_x1 - width;
    if (pen < (double)clip_x0)
      pen = (double)clip_x0;
  }
  else {
    pen = (double)clip_x0;
  }
  draw_text_run(h, b, text, strlen(text), pen, (double)baseline, clip_x0,
                row_top, clip_x1, clip_bottom, color, 0);
}

static void ascii_draw_group_cells(Host *h, ShmBuffer *b, int verbose,
                                   int header, int blocks, int block,
                                   int row, int gpr, int left, int table_w,
                                   int content_y0, int content_bottom,
                                   HostColor header_color,
                                   HostColor primary, HostColor emph,
                                   HostColor string_color, int pad) {
  int s = h && h->scale > 0 ? h->scale : 1;
  int px = (h && h->opt.size_px > 0 ? h->opt.size_px : 16) * s;
  int slot_w = gpr > 0 ? table_w / gpr : table_w;
  int sep = px / 4;
  int g;

  if (sep < 2 * s)
    sep = 2 * s;
  if (slot_w > 0 && sep > slot_w / 4)
    sep = slot_w / 4;
  for (g = 0; g < gpr; g++) {
    int group_left = left + g * slot_w;
    int inner_left = group_left + sep;
    int inner_right = group_left + slot_w;
    int inner_w;
    int code;
    int total = verbose ? 56 : 14;
    int nspans = verbose ? 8 : 4;
    const AsciiDrawSpan *spans = verbose ? ascii_draw_verbose_spans
                                         : ascii_draw_default_spans;
    char values[8][64];
    int i;

    if (g == gpr - 1 && inner_right - sep > inner_left)
      inner_right -= sep;
    inner_w = inner_right - inner_left;
    if (inner_w <= 0)
      continue;
    memset(values, 0, sizeof(values));
    if (header) {
      for (i = 0; i < 8; i++)
        snprintf(values[i], sizeof(values[i]), "%s", ascii_draw_labels[i]);
    }
    else {
      code = row + 32 * (block * gpr + g);
      if (code < 0 || code > 127)
        continue;
      snprintf(values[0], sizeof(values[0]), "%d", code);
      snprintf(values[1], sizeof(values[1]), "%x", code);
      host_ascii_binary(code, values[2], sizeof(values[2]));
      snprintf(values[3], sizeof(values[3]), "%o", code);
      host_ascii_char_acro(code, values[4], sizeof(values[4]));
      host_ascii_char_ctrl(code, values[5], sizeof(values[5]));
      host_ascii_char_spec(code, values[6], sizeof(values[6]));
      host_ascii_char_long(code, values[7], sizeof(values[7]));
    }
    for (i = 0; i < nspans; i++) {
      int col = spans[i].col;
      int cell_x0;
      int cell_x1;
      HostColor color;
      int right_align;

      if (!values[col][0])
        continue;
      ascii_draw_trimmed(values[col]);
      if (!values[col][0])
        continue;
      cell_x0 = inner_left + (int)llround((double)inner_w *
                                          (double)spans[i].start /
                                          (double)total);
      cell_x1 = inner_left + (int)llround((double)inner_w *
                                          (double)spans[i].end /
                                          (double)total);
      if (header) {
        color = header_color;
        right_align = 1;
      }
      else {
        if (col == 0)
          color = emph;
        else if (col == 4)
          color = string_color;
        else
          color = primary;
        right_align = !(verbose && col == 7);
      }
      ascii_draw_cell(h, b, values[col], cell_x0, cell_x1, content_y0,
                      content_bottom, content_y0 + h->ascent_px, color,
                      right_align, pad);
    }
  }
  (void)blocks;
}

/* Bred ext/ascii look: centered 50rem table in default mode, grid-like
 * column groups with fill separators, status_bg header bands, emph D and
 * syntax-string C columns, and a sticky block header while scrolling. */
static void ascii_draw_view(Host *h, ShmBuffer *b, const ServicePane *p,
                            int x0, int y0, int x1, int y1, int content_y0,
                            int content_rows) {
  const HostPalette *pal;
  HostAsciiView *a;
  char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
  int n = 0;
  int cols;
  int gpr;
  int blocks;
  int s;
  int px;
  int outer;
  int left_limit;
  int right_limit;
  int avail_w;
  int max_w;
  int table_w;
  int left;
  int slot_w;
  int sep;
  int content_bottom;
  int scroll;
  int rows;
  int max_scroll;
  int base_y = content_y0;
  int row;
  int pad;

  (void)y0;
  if (!h || !b || !host_utility_view_visible_on_pane(h, p) ||
      !ascii_visible_on_pane(h, p))
    return;
  pal = host_palette(h);
  a = &h->ascii_view;
  if (!pal || content_rows < 1 || x1 <= x0)
    return;
  s = h->scale > 0 ? h->scale : 1;
  px = (h->opt.size_px > 0 ? h->opt.size_px : 16) * s;
  cols = ascii_pane_cols(h, p, x0, x1);
  gpr = host_ascii_groups_per_row(a->verbose, cols);
  blocks = gpr > 0 ? 4 / gpr : 4;
  if (blocks < 1)
    blocks = 1;
  ascii_build_lines_for_width(h, a->verbose, cols, lines,
                              HOST_UTILITY_MAX_LINES, &n, NULL);
  rows = content_rows;
  max_scroll = n > rows ? n - rows : 0;
  scroll = a->scroll;
  if (scroll < 0)
    scroll = 0;
  if (scroll > max_scroll)
    scroll = max_scroll;
  content_bottom = base_y + rows * h->line_h;
  if (content_bottom > y1)
    content_bottom = y1;
  if (content_bottom <= base_y)
    return;
  outer = px / 2;
  if (outer < 2 * s)
    outer = 2 * s;
  left_limit = x0 + outer;
  right_limit = x1 - outer;
  if (right_limit - left_limit < (int)llround(12.0 * h->cell_w)) {
    left_limit = x0 + 2 * s;
    right_limit = x1 - 2 * s;
  }
  if (right_limit <= left_limit) {
    left_limit = x0;
    right_limit = x1;
  }
  avail_w = right_limit - left_limit;
  max_w = a->verbose ? avail_w : 50 * px;
  table_w = avail_w < max_w ? avail_w : max_w;
  left = left_limit + (avail_w - table_w) / 2;
  slot_w = gpr > 0 ? table_w / gpr : table_w;
  sep = px / 4;
  if (sep < 2 * s)
    sep = 2 * s;
  if (sep > slot_w / 4 && slot_w > 0)
    sep = slot_w / 4;
  pad = px / 5;
  if (pad < s)
    pad = s;
  if (pad > 6 * s)
    pad = 6 * s;
  for (row = 0; row < rows; row++) {
    int row_top = base_y + row * h->line_h;
    int clip_bottom = row_top + h->line_h;
    int idx;
    int line_in_block;

    if (row_top >= content_bottom)
      break;
    if (clip_bottom > content_bottom)
      clip_bottom = content_bottom;
    if (scroll > 0 && row == 0 && (scroll % 33) != 0) {
      int block = scroll / 33;

      if (block < 0)
        block = 0;
      if (block >= blocks)
        block = blocks - 1;
      buf_fill_color(b, left, row_top, left + table_w, clip_bottom,
                     pal->status_bg);
      ascii_draw_group_cells(h, b, a->verbose, 1, blocks, block, 0, gpr,
                             left, table_w, row_top, clip_bottom,
                             pal->text_emph, pal->text_primary,
                             pal->text_emph, pal->syntax[SYN_STRING], pad);
      continue;
    }
    idx = scroll + row;
    if (idx < 0 || idx >= n)
      break;
    line_in_block = idx % 33;
    if (line_in_block == 0) {
      int block = idx / 33;

      if (block < 0)
        block = 0;
      if (block >= blocks)
        block = blocks - 1;
      buf_fill_color(b, left, row_top, left + table_w, clip_bottom,
                     pal->status_bg);
      ascii_draw_group_cells(h, b, a->verbose, 1, blocks, block, 0, gpr,
                             left, table_w, row_top, clip_bottom,
                             pal->text_emph, pal->text_primary,
                             pal->text_emph, pal->syntax[SYN_STRING], pad);
    }
    else {
      int block = idx / 33;
      int r = line_in_block - 1;
      int g;

      if (block >= blocks)
        block = blocks - 1;
      ascii_draw_group_cells(h, b, a->verbose, 0, blocks, block, r, gpr,
                             left, table_w, row_top, clip_bottom,
                             pal->text_emph, pal->text_primary,
                             pal->text_emph, pal->syntax[SYN_STRING], pad);
      /* Vertical fill borders / group gutters, kept over cell edges. */
      for (g = 0; g < gpr; g++) {
        int gx = left + g * slot_w;
        int gx1 = gx + sep;

        if (gx1 > left + table_w)
          gx1 = left + table_w;
        if (gx1 > gx)
          buf_fill_color(b, gx, row_top, gx1, clip_bottom, pal->status_bg);
      }
      if (gpr > 0 && left + table_w - sep >= left) {
        int rx0 = left + table_w - sep;

        buf_fill_color(b, rx0, row_top, left + table_w, clip_bottom,
                       pal->status_bg);
      }
    }
  }
}

int host_utility_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p,
                           int x0, int y0, int x1, int y1, int content_y0,
                           int content_rows) {
  const HostPalette *pal;

  if (!h || !b || !host_utility_view_visible_on_pane(h, p))
    return 0;
  pal = host_palette(h);
  if (pal)
    buf_fill_color(b, x0, content_y0, x1, y1, pal->background);
  if (describe_key_visible_on_pane(h, p)) {
    char lines[HOST_UTILITY_MAX_LINES][HOST_UTILITY_LINE_CAP];
    int n;
    int scroll = 0;

    n = describe_key_build_lines(h, lines, HOST_UTILITY_MAX_LINES);
    describe_key_clamp_scroll(h, n, &scroll, NULL);
    utility_draw_lines(h, b, lines, n, scroll, x0, y0, x1, y1, content_y0,
                       content_rows, 1);
    return 1;
  }
  if (ascii_visible_on_pane(h, p)) {
    ascii_draw_view(h, b, p, x0, y0, x1, y1, content_y0, content_rows);
    return 1;
  }
  if (calendar_visible_on_pane(h, p)) {
    calendar_draw_view(h, b, p, x0, y0, x1, y1, content_y0, content_rows);
    return 1;
  }
  if (cuts_visible_on_pane(h, p)) {
    cuts_draw_pane(h, b, p, x0, y0, x1, y1, content_y0, content_rows);
    return 1;
  }
  return 0;
}

void host_utility_draw_core(Host *h, ShmBuffer *b) {
  const HostPalette *pal;
  int x0;
  int x1;
  int y0;
  int y1;
  int rows;

  if (!h || !b || !host_utility_modal_active(h))
    return;
  if (h->svc) {
    const ServiceView *v = service_client_view(h->svc);

    if (v && v->n_panes > 0)
      return;
    if (h->svc && v && !v->has_buffer && v->n_panes == 0)
      return;
  }
  pal = host_palette(h);
  if (!pal)
    return;
  x0 = h->margin_px;
  x1 = b->w - h->margin_px;
  y0 = h->content_top;
  y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return;
  buf_fill_color(b, x0, y0, x1, y1, pal->background);
  rows = h->line_h > 0 ? (y1 - y0) / h->line_h : 1;
  if (rows < 1)
    rows = 1;
  host_utility_draw_pane(h, b, NULL, x0, y0, x1, y1, y0, rows);
}
