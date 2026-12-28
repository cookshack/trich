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

int host_utility_on_active_pane(const Host *h) {
  return describe_key_visible_on_active(h) || ascii_visible_on_active(h);
}

int host_utility_modal_active(const Host *h) {
  return h && (h->describe_key_view.active || h->ascii_view.active);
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

int host_utility_view_visible_on_pane(const Host *h,
                                      const ServicePane *p) {
  return describe_key_visible_on_pane(h, p) || ascii_visible_on_pane(h, p);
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
    return NULL;
  }
  if (describe_key_visible_on_pane(h, p))
    return "Describe Key";
  if (ascii_visible_on_pane(h, p))
    return "ASCII";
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

#define HOST_DESKEY_TITLE "Describe Key"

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
  DESKEY_ADD("%s", HOST_DESKEY_TITLE);
  DESKEY_ADD("%s", "");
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

void host_utility_close_ui(Host *h, int kind, const char *source,
                           const char *action) {
  if (!h)
    return;
  if (kind == HOST_UTILITY_KIND_DESCRIBE_KEY)
    describe_key_close_ui(h, source, action);
  else if (kind == HOST_UTILITY_KIND_ASCII)
    ascii_close_ui(h, source, action);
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
  return 0;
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
    heading = strcmp(lines[idx], HOST_DESKEY_TITLE) == 0 ||
              strncmp(lines[idx], "  D  H", 6) == 0 ||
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
