/* GAP-02 native buffer comparison (Bred js/compare.mjs equivalent, host side).
 * Service owns the bounded unified patch view; host provides the buffer
 * picker handoff, read-only compare cursor/keys, line jumps, and script hooks. */
#include "host_internal.h"

#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

int host_entry_is_compare(const ServiceViewEntry *e) {
  return e && ((e->kind && strcmp(e->kind, "compare") == 0) ||
               (e->surface && strcmp(e->surface, "compare") == 0));
}

const char *host_compare_line_kind(const char *line) {
  if (!line)
    return "meta";
  if (strncmp(line, "+++ ", 4) == 0 || strncmp(line, "--- ", 4) == 0)
    return "file";
  if (strncmp(line, "@@", 2) == 0)
    return "hunk";
  if (line[0] == '\\')
    return "meta";
  if (line[0] == '+')
    return "add";
  if (line[0] == '-')
    return "del";
  if (line[0] == ' ')
    return "context";
  return "meta";
}

int host_compare_cursor_for(const Host *h, const ServiceViewEntry *e) {
  int total;
  int line;

  if (!h || !e || !e->id || !e->id[0] ||
      strcmp(h->compare.view, e->id) != 0)
    return 0;
  total = service_entry_line_count(e);
  line = h->compare.cursor_line;
  if (line < 0)
    line = 0;
  if (total > 0 && line >= total)
    line = total - 1;
  return line;
}

static int host_compare_ensure_view(Host *h, const ServiceViewEntry *e) {
  int total;

  if (!h || !e || !e->id || !e->id[0])
    return 0;
  if (strcmp(h->compare.view, e->id) != 0) {
    snprintf(h->compare.view, sizeof(h->compare.view), "%s", e->id);
    h->compare.cursor_line = 0;
  }
  total = service_entry_line_count(e);
  if (total < 1)
    total = 1;
  if (h->compare.cursor_line < 0)
    h->compare.cursor_line = 0;
  if (h->compare.cursor_line >= total)
    h->compare.cursor_line = total - 1;
  return total;
}

static void host_compare_log_cursor(const Host *h, const ServiceViewEntry *e,
                                    const char *action, const char *source) {
  int total = e ? service_entry_line_count(e) : 0;

  printf("info host_compare action=%s cursor=%d line_count=%d view=\"%s\" "
         "source=%s\n",
         action ? action : "move",
         h ? h->compare.cursor_line : 0, total,
         e && e->id ? e->id : "",
         source ? source : "key");
  fflush(stdout);
}

static void host_compare_reveal_cursor(Host *h, const ServiceViewEntry *e) {
  const ServiceView *v;
  const ServicePane *p;
  int rows;
  int target;

  if (!h || !h->svc || !e)
    return;
  v = service_client_view(h->svc);
  p = v ? service_active_pane(v) : NULL;
  if (!p || !p->id || !p->id[0])
    return;
  rows = host_pane_content_rows(h, p);
  if (rows < 1)
    rows = 1;
  if (h->compare.cursor_line >= p->first_line &&
      h->compare.cursor_line < p->first_line + rows)
    return;
  target = h->compare.cursor_line < p->first_line
               ? h->compare.cursor_line
               : h->compare.cursor_line - rows + 1;
  if (target < 0)
    target = 0;
  {
    char pane_esc[160];
    char fields[256];

    if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) != 0)
      return;
    snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d", pane_esc,
             target);
    (void)host_send_window_request(h, "view-scroll", fields);
  }
}

static void host_compare_page(Host *h, const ServiceViewEntry *e, int dir,
                                    const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  int total;
  int rows;
  int step;
  int top;
  int max_top;
  int target;
  int cursor;

  if (!h || !e || !host_entry_is_compare(e) || dir == 0)
    return;
  total = host_compare_ensure_view(h, e);
  v = service_client_view(h->svc);
  p = v ? service_active_pane(v) : NULL;
  rows = p ? host_pane_content_rows(h, p) : 1;
  if (rows < 1)
    rows = 1;
  step = rows > 1 ? rows - 1 : 1;
  top = p && p->first_line > 0 ? p->first_line : 0;
  max_top = total > rows ? total - rows : 0;
  if (top > max_top)
    top = max_top;
  target = top + dir * step;
  if (target < 0)
    target = 0;
  if (target > max_top)
    target = max_top;
  if (target == top) {
    cursor = dir > 0 ? total - 1 : 0;
  }
  else {
    cursor = h->compare.cursor_line;
    if (cursor < target)
      cursor = target;
    if (cursor >= target + rows)
      cursor = target + rows - 1;
    if (cursor < 0)
      cursor = 0;
    if (cursor >= total)
      cursor = total - 1;
  }
  h->compare.cursor_line = cursor;
  host_compare_log_cursor(h, e, dir > 0 ? "page-down" : "page-up",
                          source ? source : "key");
  if (target != top && p && p->id && p->id[0]) {
    char pane_esc[160];
    char fields[256];

    if (json_escape_string(p->id, pane_esc, sizeof(pane_esc)) == 0) {
      snprintf(fields, sizeof(fields), "\"pane\":\"%s\",\"y\":%d",
               pane_esc, target);
      (void)host_send_window_request(h, "view-scroll", fields);
    }
  }
  h->redraw_needed = 1;
}

int host_compare_pane_edge(Host *h, const ServiceViewEntry *e, int bottom,
                           const char *source) {
  const ServiceView *v;
  const ServicePane *p;
  int total;
  int rows;
  int first;
  int target;

  if (!h || !e || !host_entry_is_compare(e))
    return 0;
  total = host_compare_ensure_view(h, e);
  v = service_client_view(h->svc);
  p = v ? service_active_pane(v) : NULL;
  rows = p ? host_pane_content_rows(h, p) : 1;
  if (rows < 1)
    rows = 1;
  first = p && p->first_line > 0 ? p->first_line : 0;
  if (first >= total)
    first = total - 1;
  if (first < 0)
    first = 0;
  target = bottom ? first + rows - 1 : first;
  if (target >= total)
    target = total - 1;
  if (target < 0)
    target = 0;
  h->compare.cursor_line = target;
  host_compare_log_cursor(h, e,
                          bottom ? "bottom-of-pane" : "top-of-pane",
                          source && source[0] ? source : "key");
  h->redraw_needed = 1;
  return 1;
}

static void host_compare_move_cursor(Host *h, const ServiceViewEntry *e,
                                     int line, const char *action,
                                     const char *source) {
  int total;

  if (!h || !e || !host_entry_is_compare(e))
    return;
  total = host_compare_ensure_view(h, e);
  if (line < 0)
    line = 0;
  if (line >= total)
    line = total - 1;
  h->compare.cursor_line = line;
  host_compare_log_cursor(h, e, action, source);
  host_compare_reveal_cursor(h, e);
  h->redraw_needed = 1;
}

int host_compare_key(Host *h, const ServiceViewEntry *e, const char *tok,
                     const char *source) {
  const char *src = source ? source : "key";
  int total;

  if (!h || !e || !tok || !host_entry_is_compare(e))
    return 0;
  total = host_compare_ensure_view(h, e);
  if (strcmp(tok, "e") == 0 || strcmp(tok, "Enter") == 0 ||
      strcmp(tok, "Return") == 0 || strcmp(tok, "RET") == 0 ||
      strcmp(tok, "C-m") == 0) {
    (void)host_compare_goto(h, -1, 0, src);
    return 1;
  }
  if (strcmp(tok, "o") == 0) {
    (void)host_compare_goto(h, -1, 1, src);
    return 1;
  }
  if (strcmp(tok, "j") == 0 || strcmp(tok, "Down") == 0 ||
      strcmp(tok, "C-n") == 0 || strcmp(tok, "n") == 0) {
    host_compare_move_cursor(h, e, h->compare.cursor_line + 1, "next", src);
    return 1;
  }
  if (strcmp(tok, "k") == 0 || strcmp(tok, "Up") == 0 ||
      strcmp(tok, "C-p") == 0 || strcmp(tok, "p") == 0) {
    host_compare_move_cursor(h, e, h->compare.cursor_line - 1, "prev", src);
    return 1;
  }
  if (strcmp(tok, "Home") == 0 || strcmp(tok, "A-<") == 0) {
    host_compare_move_cursor(h, e, 0, "top", src);
    return 1;
  }
  if (strcmp(tok, "End") == 0 || strcmp(tok, "A->") == 0) {
    host_compare_move_cursor(h, e, total - 1, "bottom", src);
    return 1;
  }
  if (strcmp(tok, "Page_Down") == 0 || strcmp(tok, "PageDown") == 0 ||
      strcmp(tok, "C-v") == 0 || strcmp(tok, "Space") == 0 ||
      strcmp(tok, " ") == 0) {
    host_compare_page(h, e, 1, src);
    return 1;
  }
  if (strcmp(tok, "Page_Up") == 0 || strcmp(tok, "PageUp") == 0 ||
      strcmp(tok, "A-v") == 0 || strcmp(tok, "Backspace") == 0 ||
      strcmp(tok, "BS") == 0) {
    host_compare_page(h, e, -1, src);
    return 1;
  }
  if (strcmp(tok, "q") == 0) {
    (void)host_service_bury_action(h, src);
    return 1;
  }
  if (strcmp(tok, "Escape") == 0 || strcmp(tok, "Esc") == 0 ||
      strcmp(tok, "C-g") == 0) {
    host_key_empty(h, tok, src);
    return 1;
  }
  return 0;
}

int host_compare_pointer_click(Host *h, const ServiceViewEntry *e, int line,
                               const char *source) {
  const char *src = source ? source : "pointer";
  int total;

  if (!h || !e || !host_entry_is_compare(e))
    return 0;
  total = host_compare_ensure_view(h, e);
  if (line < 0 || line >= total)
    return 0;
  h->compare.cursor_line = line;
  host_compare_log_cursor(h, e, "pointer", src);
  h->redraw_needed = 1;
  return 1;
}

static const ServiceViewEntry *host_compare_find_target(Host *h,
                                                        const char *target) {
  const ServiceView *v;
  int i;

  if (!h || !h->svc || !target || !target[0])
    return NULL;
  v = service_client_view(h->svc);
  if (!v)
    return NULL;
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];

    if (e->id && strcmp(e->id, target) == 0)
      return e;
  }
  for (i = 0; i < v->n_entries; i++) {
    const ServiceViewEntry *e = &v->entries[i];
    const char *name = e->buffer_name && e->buffer_name[0]
                           ? e->buffer_name
                           : (e->title ? e->title : "");
    const char *base = strrchr(name, '/');

    base = base && base[1] ? base + 1 : name;
    if (!host_entry_is_text_editable(e))
      continue;
    if (strcmp(name, target) == 0 || strcmp(base, target) == 0 ||
        (e->title && strcmp(e->title, target) == 0))
      return e;
  }
  return NULL;
}

int host_compare_send_open(Host *h, const char *a_view, const char *b_view,
                           int from_picker, const char *source) {
  char ea[256];
  char eb[256];
  char fields[1024];
  int ok;
  int resp_ok;
  int suppress_saved;
  const char *code;
  const char *err;
  const ServiceCompare *cmp;

  if (!h || !h->svc || !a_view || !a_view[0] || !b_view || !b_view[0])
    return -1;
  if (json_escape_string(a_view, ea, sizeof(ea)) != 0 ||
      json_escape_string(b_view, eb, sizeof(eb)) != 0)
    return -1;
  snprintf(fields, sizeof(fields),
           "\"action\":\"open\",\"a\":\"%s\",\"b\":\"%s\"", ea, eb);
  suppress_saved = h->buflist.suppress_close;
  if (from_picker)
    h->buflist.suppress_close = 1;
  ok = host_send_window_request(h, "compare", fields);
  if (from_picker)
    h->buflist.suppress_close = suppress_saved;
  resp_ok = ok && service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  err = service_client_last_error(h->svc);
  cmp = service_client_last_compare(h->svc);
  {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);
    const char *vid = (cmp && cmp->view_id[0])
                          ? cmp->view_id
                          : (ae && ae->id ? ae->id : "");
    int identical = cmp && cmp->identical ? 1 : 0;
    int changed = cmp && cmp->changed ? 1 : 0;
    int line_count = cmp ? cmp->line_count : 0;
    int hunk_count = cmp ? cmp->hunk_count : 0;
    int truncated = cmp && cmp->truncated ? 1 : 0;
    char eerr[256] = "";
    char evid[160] = "";

    log_escape_text(cmp && cmp->message[0] ? cmp->message
                                                             : (err ? err : ""),
                    eerr, sizeof(eerr));
    log_escape_text(vid, evid, sizeof(evid));
    printf("info host_compare action=open ok=%d identical=%d changed=%d "
           "view=\"%s\" a_view=\"%s\" b_view=\"%s\" line_count=%d "
           "hunk_count=%d truncated=%d code=%s message=\"%s\" "
           "no_mutation=%d source=%s\n",
           resp_ok, identical, changed, evid, ea, eb, line_count, hunk_count,
           truncated, code ? code : "", eerr,
           (resp_ok && cmp && cmp->changed) ? 0 : 1,
           source ? source : "command");
    fflush(stdout);
  }
  if (!ok) {
    host_yell(h, source ? source : "command", "Compare: request failed");
    return -1;
  }
  if (!resp_ok) {
    if (err && err[0])
      host_yell(h, source ? source : "command", err);
    else
      host_yell(h, source ? source : "command",
                code && code[0] ? code : "Compare failed");
    h->redraw_needed = 1;
    return -1;
  }
  if (cmp && cmp->identical) {
    host_say(h, source ? source : "command",
             cmp->message[0] ? cmp->message
                                             : "Compare: buffers are identical");
  }
  h->redraw_needed = 1;
  return (cmp && cmp->identical) ? 0 : 1;
}

int host_compare_goto(Host *h, int line, int other, const char *source) {
  const ServiceViewEntry *e;
  const ServiceCompare *cmp;
  char esc[256];
  char fields[512];
  int row;
  int ok;
  int resp_ok;
  const char *code;
  const char *err;

  if (!h || !h->svc)
    return -1;
  e = host_focused_entry(h);
  if (!e || !host_entry_is_compare(e)) {
    printf("info host_compare action=goto ok=0 changed=0 other=%d side=- "
           "line=0 target_view=\"\" reason=not_compare source=%s\n",
           other ? 1 : 0, source ? source : "key");
    fflush(stdout);
    host_say(h, source ? source : "key", "No change on this line");
    return 0;
  }
  (void)host_compare_ensure_view(h, e);
  row = line < 0 ? h->compare.cursor_line : line;
  if (json_escape_string(e->id ? e->id : "", esc, sizeof(esc)) != 0)
    return -1;
  snprintf(fields, sizeof(fields),
           "\"action\":\"goto\",\"view\":\"%s\",\"line\":%d%s", esc, row,
           other ? ",\"other\":true" : "");
  ok = host_send_window_request(h, "compare", fields);
  resp_ok = ok && service_client_last_ok(h->svc);
  code = service_client_last_code(h->svc);
  err = service_client_last_error(h->svc);
  cmp = service_client_last_compare(h->svc);
  {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);
    char evid[160] = "";
    char etgt[160] = "";
    char eerr[256] = "";

    log_escape_text(ae && ae->id ? ae->id : "", evid, sizeof(evid));
    log_escape_text(cmp && cmp->target_view[0] ? cmp->target_view : "",
                    etgt, sizeof(etgt));
    log_escape_text(cmp && cmp->message[0] ? cmp->message
                                                             : (err ? err : ""),
                    eerr, sizeof(eerr));
    printf("info host_compare action=goto ok=%d changed=%d other=%d side=%s "
           "line=%d target_view=\"%s\" target=\"%s\" response_ok=%d "
           "code=%s message=\"%s\" no_mutation=%d source=%s\n",
           resp_ok, cmp && cmp->changed ? 1 : 0, other ? 1 : 0,
           cmp && cmp->side[0] ? cmp->side : "-",
           cmp ? cmp->line : 0, etgt, evid, resp_ok,
           code ? code : "", eerr,
           (resp_ok && cmp && cmp->changed) ? 0 : 1,
           source ? source : "key");
    fflush(stdout);
  }
  if (!ok)
    return -1;
  if (!resp_ok) {
    if (!(err && err[0]))
      host_yell(h, source ? source : "key",
                code && code[0] ? code : "Compare goto failed");
    h->redraw_needed = 1;
    return -1;
  }
  if (cmp && !cmp->changed) {
    host_say(h, source ? source : "key",
             cmp->message[0] ? cmp->message
                                             : "No change on this line");
    h->redraw_needed = 1;
    return 0;
  }
  h->redraw_needed = 1;
  return 1;
}

static int host_compare_script_move(Host *h, const char *action,
                                    const char *arg) {
  const ServiceViewEntry *e = host_focused_entry(h);
  int total;

  if (!e || !host_entry_is_compare(e))
    return -1;
  total = host_compare_ensure_view(h, e);
  if (strcmp(action, "next") == 0 || strcmp(action, "down") == 0) {
    host_compare_move_cursor(h, e, h->compare.cursor_line + 1, "next",
                             "script");
  } else if (strcmp(action, "prev") == 0 || strcmp(action, "up") == 0) {
    host_compare_move_cursor(h, e, h->compare.cursor_line - 1, "prev",
                             "script");
  } else if (strcmp(action, "top") == 0 || strcmp(action, "home") == 0) {
    host_compare_move_cursor(h, e, 0, "top", "script");
  } else if (strcmp(action, "bottom") == 0 || strcmp(action, "end") == 0) {
    host_compare_move_cursor(h, e, total - 1, "bottom", "script");
  } else if (strcmp(action, "cursor") == 0 && arg && arg[0]) {
    char *end = NULL;
    long n = strtol(arg, &end, 10);

    if (!end || *end != '\0' || n < 0)
      return -1;
    host_compare_move_cursor(h, e, (int)n, "cursor", "script");
  } else {
    return -1;
  }
  return 0;
}

int host_compare_script(Host *h, char *rest) {
  char *c = rest;
  char action[32];

  if (!h || !h->svc)
    return -1;
  if (!split_script_word(&c, action, sizeof(action)))
    return -1;
  if (strcmp(action, "status") == 0) {
    const ServiceView *v = service_client_view(h->svc);
    const ServiceViewEntry *ae = service_active_entry(v);
    char evid[160] = "";

    log_escape_text(ae && ae->id ? ae->id : "", evid, sizeof(evid));
    printf("info host_compare_status active=%d kind=%s view=\"%s\" cursor=%d "
           "line_count=%d focus=\"%s\" panes=%d source=script\n",
           ae && host_entry_is_compare(ae), ae && ae->kind ? ae->kind : "-",
           evid, ae && host_entry_is_compare(ae) ? host_compare_cursor_for(h, ae)
                                                 : 0,
           ae ? service_entry_line_count(ae) : 0, v && v->focus ? v->focus : "",
           v ? v->n_panes : 0);
    fflush(stdout);
    return 0;
  }
  if (strcmp(action, "picker") == 0 || strcmp(action, "buffers") == 0) {
    return host_buffers_open_compare(h, "script") ? 0 : -1;
  }
  if (strcmp(action, "open") == 0) {
    char tok1[256];
    char tok2[256];
    char *a = "";
    char *b = "";
    const ServiceViewEntry *fe;
    const ServiceViewEntry *ae;
    const ServiceViewEntry *be;

    tok1[0] = '\0';
    tok2[0] = '\0';
    if (!split_script_word(&c, tok1, sizeof(tok1)) || !tok1[0])
      return -1;
    if (split_script_word(&c, tok2, sizeof(tok2)) && tok2[0]) {
      a = tok1;
      b = tok2;
    } else {
      fe = host_focused_entry(h);
      if (!fe || !fe->id)
        return -1;
      a = fe->id;
      b = tok1;
    }
    ae = host_compare_find_target(h, a);
    be = host_compare_find_target(h, b);
    (void)host_compare_send_open(h, ae && ae->id ? ae->id : a,
                                 be && be->id ? be->id : b, 0, "script");
    return 0;
  }
  if (strcmp(action, "goto") == 0) {
    char tok[64];
    int line = -1;
    int other = 0;

    while (split_script_word(&c, tok, sizeof(tok))) {
      char *end = NULL;
      long n;

      if (strcmp(tok, "other") == 0) {
        other = 1;
        continue;
      }
      n = strtol(tok, &end, 10);
      if (end == tok || (end && *end != '\0') || n < 0)
        return -1;
      line = (int)n;
    }
    (void)host_compare_goto(h, line, other, "script");
    return 0;
  }
  if (strcmp(action, "move") == 0 || strcmp(action, "cursor") == 0) {
    char tok[32];
    char arg[32] = "";

    if (!split_script_word(&c, tok, sizeof(tok)))
      return -1;
    if (strcmp(action, "cursor") == 0)
      snprintf(arg, sizeof(arg), "%s", tok);
    return host_compare_script_move(h, action, arg) == 0 ? 0 : -1;
  }
  if (strcmp(action, "next") == 0 || strcmp(action, "prev") == 0 ||
      strcmp(action, "top") == 0 || strcmp(action, "bottom") == 0) {
    return host_compare_script_move(h, action, NULL) == 0 ? 0 : -1;
  }
  return -1;
}
