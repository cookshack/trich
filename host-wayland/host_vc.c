/* Todo 039: native bounded async VC/Git read view (diff/status/log/info).
 * Host-owned pane-local special buffer rendered from structured Go service
 * results. Never owns git or filesystem truth, never mutates Git state, never
 * logs paths/branch/line text/commit subjects. */
#include "host_internal.h"

typedef struct {
  int s;
  int bx;
  int by;
  int x0;
  int y0;
  int x1;
  int y1;
  int content_y0;
  int content_bottom;
  int row_h;
  int text_x0;
  int total_rows;
  int page_rows;
} HostVcGeom;

static const char *host_vc_error_text(const char *code) {
  if (!code || !code[0])
    return "unavailable";
  if (strcmp(code, "not_repository") == 0)
    return "not a git repository";
  if (strcmp(code, "git_unavailable") == 0)
    return "git unavailable";
  if (strcmp(code, "outside_repository") == 0)
    return "path outside repository";
  if (strcmp(code, "invalid_path") == 0)
    return "invalid path";
  if (strcmp(code, "capability_denied") == 0)
    return "permission denied";
  if (strcmp(code, "unsupported") == 0)
    return "unsupported";
  if (strcmp(code, "not_found") == 0)
    return "not found";
  if (strcmp(code, "invalid_request") == 0)
    return "invalid request";
  if (strcmp(code, "vc_failed") == 0)
    return "git failed";
  return "unavailable";
}

int host_vc_active(const Host *h) {
  return h && h->vc.active && h->special.active &&
         h->special.kind == HOST_SPECIAL_VIEW_VC;
}

int host_vc_body_lines(const Host *h) {
  const HostVc *v;
  const ServiceVcResult *r;
  int n = 0;

  if (!h)
    return 0;
  v = &h->vc;
  r = &v->result;
  if (!v->have_result || !r->ok)
    return 0;
  if (strcmp(r->action, "diff") == 0)
    n = r->n_lines;
  else if (strcmp(r->action, "status") == 0)
    n = r->n_files > 0 ? r->n_files : 1;
  else if (strcmp(r->action, "log") == 0)
    n = r->n_commits > 0 ? r->n_commits : 1;
  else if (strcmp(r->action, "info") == 0)
    n = 5;
  if (n < 0)
    n = 0;
  return n;
}

void host_vc_status_clean(const Host *h, char *out, size_t cap,
                                 int include_target) {
  const HostVc *v = h ? &h->vc : NULL;
  const ServiceVcResult *r = v ? &v->result : NULL;

  if (!out || cap == 0)
    return;
  out[0] = '\0';
  if (!v) {
    snprintf(out, cap, "VC: no changes");
    return;
  }
  if (v->in_flight && !v->have_result) {
    snprintf(out, cap, "VC: loading...");
    return;
  }
  if (!v->have_result) {
    snprintf(out, cap, "VC: no changes");
    return;
  }
  if (!r->ok) {
    snprintf(out, cap, "VC: %s", host_vc_error_text(r->code));
    return;
  }
  if (r->timed_out) {
    snprintf(out, cap, "VC: timed out");
    return;
  }
  if (r->cancelled) {
    snprintf(out, cap, "VC: cancelled");
    return;
  }
  if (strcmp(r->action, "diff") == 0) {
    size_t used;

    if (include_target && r->path && r->path[0])
      snprintf(out, cap, "VC: diff %s", r->path);
    else
      snprintf(out, cap, "VC: diff");
    used = strlen(out);
    if (r->mode[0] && used + 12 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (%s)", r->mode);
    if (r->binary && used + 12 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (binary)");
    if (r->large && used + 12 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (large)");
    if (r->n_hunks > 0 && used + 28 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  hunk %d/%d",
                               v->hunk_index >= 0 ? v->hunk_index + 1 : 1,
                               r->n_hunks);
    if (r->n_lines > 0 && used + 32 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  lines %d-%d of %d",
                               v->scroll_top + 1,
                               v->scroll_top +
                                   (host_vc_page_rows(h) > 0
                                        ? host_vc_page_rows(h) : 1),
                               r->n_lines);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "status") == 0) {
    size_t used = 0;

    out[0] = '\0';
    snprintf(out, cap, "VC: status");
    used = strlen(out);
    if (include_target && r->branch && r->branch[0] && used + 140 < cap)
      used += (size_t)snprintf(out + used, cap - used, " %s", r->branch);
    else if (include_target && r->detached && used + 20 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (detached)");
    if (include_target && r->no_head && used + 12 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (no HEAD)");
    if (used + 36 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d changed",
                               r->file_count);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "log") == 0) {
    size_t used;

    if (include_target && r->branch && r->branch[0])
      snprintf(out, cap, "VC: log %s", r->branch);
    else
      snprintf(out, cap, "VC: log");
    used = strlen(out);
    if (r->no_head && used + 12 < cap)
      used += (size_t)snprintf(out + used, cap - used, " (no HEAD)");
    if (used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  %d commits",
                               r->commit_count);
    if (r->truncated && used + 14 < cap)
      snprintf(out + used, cap - used, "  (truncated)");
    return;
  }
  if (strcmp(r->action, "info") == 0) {
    size_t used;

    if (include_target && r->branch && r->branch[0])
      snprintf(out, cap, "VC: %s", r->branch);
    else if (include_target && r->detached)
      snprintf(out, cap, "VC: (detached)");
    else
      snprintf(out, cap, "VC: repository");
    used = strlen(out);
    if (r->dirty && used + 24 < cap)
      used += (size_t)snprintf(out + used, cap - used, "  dirty");
    if (r->no_head && used + 12 < cap)
      snprintf(out + used, cap - used, "  (no HEAD)");
    return;
  }
  snprintf(out, cap, "VC: ready");
}

static void host_vc_note_dirty(Host *h) {
  if (!h)
    return;
  h->redraw_needed = 1;
  if (h->canvas_valid && host_vc_active(h))
    h->redraw_partial_ok = 1;
}

static void host_vc_log_result(Host *h, const ServiceVcResult *r,
                               const char *source) {
  const char *status;
  char statusbuf[32];

  if (!r || !h)
    return;
  status = r->status[0] ? r->status : (r->ok ? "ok" : "error");
  if (!r->ok)
    status = "error";
  snprintf(statusbuf, sizeof(statusbuf), "%s", status);
  printf("info vc_result id=%s ok=%d action=%s status=%s files=%d "
         "file_count=%d commits=%d commit_count=%d lines=%d line_count=%d "
         "hunks=%d hunk_count=%d truncated=%d binary=%d large=%d empty=%d "
         "detached=%d no_head=%d dirty=%d timed_out=%d cancelled=%d "
         "timeout_ms=%d code=%s line_index=%d hunk_index=%d source=%s\n",
         r->request_id ? r->request_id : "", r->ok,
         r->action[0] ? r->action : "", statusbuf, r->n_files, r->file_count,
         r->n_commits, r->commit_count, r->n_lines, r->line_count,
         r->n_hunks, r->hunk_count, r->truncated, r->binary, r->large,
         r->empty, r->detached, r->no_head, r->dirty, r->timed_out,
         r->cancelled, r->timeout_ms, r->code, h->vc.scroll_top,
         h->vc.hunk_index, source ? source : "");
  fflush(stdout);
}

static void host_vc_reset_content(Host *h) {
  if (!h)
    return;
  h->vc.have_result = 0;
  h->vc.scroll_top = 0;
  h->vc.hunk_index = -1;
  service_vc_result_free(&h->vc.result);
}

static void host_vc_reset_view(Host *h) {
  if (!h)
    return;
  host_vc_reset_content(h);
  h->vc.active = 0;
  h->vc.have_view = 0;
  h->vc.suppress_close = 0;
  h->vc.in_flight = 0;
  h->vc.request_id = 0;
  h->vc.request_id_str[0] = '\0';
  if (h->special.active && h->special.kind == HOST_SPECIAL_VIEW_VC)
    host_special_reset_ui(h);
}

void host_vc_cleanup(Host *h) {
  if (!h)
    return;
  host_vc_reset_content(h);
}

static void host_vc_apply_result(Host *h, ServiceVcResult *res,
                                 const char *source) {
  if (!h || !res)
    return;
  if (host_assist_vc_result(h, res, source))
    return;
  if (!h->vc.in_flight || !res->request_id ||
      strcmp(res->request_id, h->vc.request_id_str) != 0) {
    printf("info vc_stale id=%s pending=%d source=%s\n",
           res->request_id ? res->request_id : "", h->vc.in_flight,
           source ? source : "");
    fflush(stdout);
    return;
  }
  h->vc.in_flight = 0;
  h->vc.request_id = 0;
  h->vc.request_id_str[0] = '\0';
  service_vc_result_free(&h->vc.result);
  h->vc.result = *res;
  memset(res, 0, sizeof(*res));
  h->vc.have_result = 1;
  h->vc.have_view = 1;
  if (h->vc.active) {
    if (!(h->special.active && h->special.kind == HOST_SPECIAL_VIEW_VC))
      host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
    if (h->special.n_panes == 0)
      host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
  }
  if (h->vc.result.ok) {
    h->vc.scroll_top = 0;
    h->vc.hunk_index = h->vc.result.n_hunks > 0 ? 0 : -1;
  }
  host_vc_log_result(h, &h->vc.result, source);
  host_vc_note_dirty(h);
}

void host_vc_poll(Host *h) {
  ServiceVcResult res;

  if (!h || !h->svc)
    return;
  while (service_client_take_vc(h->svc, &res)) {
    host_vc_apply_result(h, &res, "poll");
    service_vc_result_free(&res);
  }
}

static int host_vc_cancel_inflight(Host *h, const char *source) {
  char rid[64];
  char esc[128];
  char fields[256];
  int ok;
  int response_ok;
  const char *code;

  if (!h || !h->svc || !h->vc.in_flight || !h->vc.request_id_str[0])
    return 0;
  snprintf(rid, sizeof(rid), "%s", h->vc.request_id_str);
  h->vc.in_flight = 0;
  h->vc.request_id = 0;
  h->vc.request_id_str[0] = '\0';
  if (json_escape_string(rid, esc, sizeof(esc)) != 0)
    return 0;
  snprintf(fields, sizeof(fields), "\"request_id\":\"%s\"", esc);
  {
    int prev = h->vc.suppress_close;

    h->vc.suppress_close = 1;
    ok = host_send_window_request(h, "vc-cancel", fields);
    h->vc.suppress_close = prev;
  }
  response_ok = ok ? service_client_last_ok(h->svc) : 0;
  code = ok ? service_client_last_code(h->svc) : "send_failed";
  printf("info vc_cancel_request id=%s ok=%d response_ok=%d code=%s "
         "source=%s\n",
         rid, ok, response_ok, code ? code : "", source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return response_ok;
}

int host_vc_start(Host *h, const char *action, const char *path,
                         const char *mode, int limit, const char *source) {
  char err[256];
  char rid[32];
  int id = 0;
  int is_diff;
  int was_active;

  if (!h || !h->svc || !action || !action[0])
    return 0;
  if (strcmp(action, "info") != 0 && strcmp(action, "status") != 0 &&
      strcmp(action, "log") != 0 && strcmp(action, "diff") != 0) {
    printf("info vc_request id=- op=vc ok=0 action=invalid reason=bad_action "
           "source=%s\n", source ? source : "");
    fflush(stdout);
    return 0;
  }
  is_diff = strcmp(action, "diff") == 0;
  was_active = host_vc_active(h);
  if (!was_active && host_special_on_active_pane(h))
    host_special_close_ui(h, source ? source : "vc", "close");
  if (h->vc.in_flight)
    (void)host_vc_cancel_inflight(h, source ? source : "new-vc");
  if (was_active) {
    host_vc_reset_content(h);
  }
  else {
    host_vc_reset_view(h);
    host_special_attach_ui(h, HOST_SPECIAL_VIEW_VC);
  }
  h->vc.active = 1;
  h->vc.have_view = 1;
  snprintf(h->vc.action, sizeof(h->vc.action), "%s", action);
  snprintf(h->vc.path, sizeof(h->vc.path), "%s", path ? path : "");
  snprintf(h->vc.mode, sizeof(h->vc.mode), "%s",
           mode && mode[0] ? mode : (is_diff ? "head" : ""));
  h->vc.limit = limit > 0 ? limit : (strcmp(action, "log") == 0
                                         ? HOST_VC_DEFAULT_LOG_LIMIT : 0);
  if (h->vc.limit > HOST_VC_MAX_LOG_LIMIT)
    h->vc.limit = HOST_VC_MAX_LOG_LIMIT;
  if (h->vc.timeout_ms < 1)
    h->vc.timeout_ms = HOST_VC_DEFAULT_TIMEOUT_MS;
  if (h->vc.timeout_ms > HOST_VC_MAX_TIMEOUT_MS)
    h->vc.timeout_ms = HOST_VC_MAX_TIMEOUT_MS;
  err[0] = '\0';
  if (service_client_vc(h->svc, &id, action, path ? path : "",
                        h->vc.mode, h->vc.limit, h->vc.timeout_ms, err,
                        sizeof(err)) != 0) {
    snprintf(rid, sizeof(rid), "v%d", id);
    printf("info vc_request id=%s op=vc ok=0 action=%s reason=send_failed "
           "source=%s\n", rid, action, source ? source : "");
    fflush(stdout);
    h->vc.result.valid = 1;
    h->vc.result.ok = 0;
    h->vc.result.request_id = strdup(rid);
    snprintf(h->vc.result.action, sizeof(h->vc.result.action), "%.23s",
             action);
    snprintf(h->vc.result.status, sizeof(h->vc.result.status), "%s",
             "error");
    snprintf(h->vc.result.code, sizeof(h->vc.result.code), "%s",
             "send_failed");
    h->vc.have_result = 1;
    h->vc.in_flight = 0;
    h->vc.request_id_str[0] = '\0';
    host_vc_log_result(h, &h->vc.result, source ? source : "");
    h->redraw_needed = 1;
    return 0;
  }
  snprintf(rid, sizeof(rid), "v%d", id);
  h->vc.in_flight = 1;
  h->vc.request_id = id;
  snprintf(h->vc.request_id_str, sizeof(h->vc.request_id_str), "%s", rid);
  printf("info vc_request id=%s op=vc ok=1 action=%s has_path=%d mode=%s "
         "limit=%d timeout_ms=%d source=%s\n",
         rid, action, path && path[0] ? 1 : 0, h->vc.mode, h->vc.limit,
         h->vc.timeout_ms, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

int host_vc_request_action(Host *h, const char *action,
                                  const char *source) {
  if (!h || !h->svc || !action)
    return 0;
  if (strcmp(action, "diff") == 0)
    return host_vc_start(h, "diff", "", "head", 0, source);
  if (strcmp(action, "status") == 0)
    return host_vc_start(h, "status", "", "", 0, source);
  if (strcmp(action, "log") == 0)
    return host_vc_start(h, "log", "", "", HOST_VC_DEFAULT_LOG_LIMIT, source);
  if (strcmp(action, "info") == 0)
    return host_vc_start(h, "info", "", "", 0, source);
  return 0;
}

int host_vc_refresh(Host *h, const char *source) {
  char action[16];
  char path[HOST_VC_PATH_CAP];
  char mode[16];
  int limit;

  if (!h || !h->svc || !host_vc_active(h) || !h->vc.have_result)
    return 0;
  snprintf(action, sizeof(action), "%s",
           h->vc.action[0] ? h->vc.action : "diff");
  snprintf(path, sizeof(path), "%s", h->vc.path);
  snprintf(mode, sizeof(mode), "%s", h->vc.mode);
  limit = h->vc.limit;
  printf("info vc_refresh action=%s has_path=%d mode=%s limit=%d "
         "source=%s\n",
         action, path[0] ? 1 : 0, mode, limit, source ? source : "");
  fflush(stdout);
  return host_vc_start(h, action, path, mode, limit, "refresh");
}

int host_vc_page_rows(const Host *h) {
  const ServicePane *p = NULL;
  int total = 0;

  if (h && h->svc && h->vc.active)
    p = host_special_pane_at((Host *)h, h->pointer_x, h->pointer_y, NULL);
  if (p) {
    total = p->viewport_rows > 0 ? p->viewport_rows : p->rows;
  }
  else if (h && h->line_h > 0)
    total = (h->status_top - h->content_top) / h->line_h;
  if (total < 1)
    total = 1;
  if (total >= 4)
    return total - 3;
  if (total > 1)
    return total - 1;
  return 1;
}

static int host_vc_pane_rows_for(const Host *h, const ServicePane *p) {
  int total = 0;

  if (p)
    total = p->viewport_rows > 0 ? p->viewport_rows : p->rows;
  else if (h && h->line_h > 0)
    total = (h->status_top - h->content_top) / h->line_h;
  if (total < 1)
    total = 1;
  return total;
}

static int host_vc_page_rows_pane(const Host *h, const ServicePane *p) {
  int total = host_vc_pane_rows_for(h, p);

  if (total >= 4)
    return total - 3;
  if (total > 1)
    return total - 1;
  return 1;
}

void host_vc_scroll_to(Host *h, int top, const char *action,
                              int delta, const char *source) {
  int lines = host_vc_body_lines(h);
  int rows = host_vc_page_rows(h);
  int max_top = lines > rows ? lines - rows : 0;

  if (top < 0)
    top = 0;
  if (top > max_top)
    top = max_top;
  h->vc.scroll_top = top;
  printf("info vc_scroll action=%s delta=%d line_index=%d max_line=%d "
         "line_count=%d rows=%d source=%s\n",
         action ? action : "move", delta, h->vc.scroll_top, max_top, lines,
         rows, source ? source : "");
  fflush(stdout);
  host_vc_note_dirty(h);
}

static void host_vc_ensure_line_visible(Host *h, int line) {
  int rows = host_vc_page_rows(h);
  int lines = host_vc_body_lines(h);
  int max_top = lines > rows ? lines - rows : 0;

  if (line < 0)
    return;
  if (line < h->vc.scroll_top)
    h->vc.scroll_top = line;
  else if (line >= h->vc.scroll_top + rows)
    h->vc.scroll_top = line - rows + 1;
  if (h->vc.scroll_top < 0)
    h->vc.scroll_top = 0;
  if (h->vc.scroll_top > max_top)
    h->vc.scroll_top = max_top;
}

int host_vc_hunk_move(Host *h, int delta, const char *source) {
  int count;
  int sel;
  int line = -1;
  int open_line = 1;

  if (!h || !host_vc_active(h))
    return 0;
  count = h->vc.have_result && h->vc.result.ok
              ? h->vc.result.n_hunks : 0;
  if (count <= 0) {
    h->vc.hunk_index = -1;
    printf("info vc_hunk action=%s index=-1 count=0 line=-1 source=%s\n",
           delta >= 0 ? "next" : "prev", source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = h->vc.hunk_index;
  if (sel < 0)
    sel = delta >= 0 ? 0 : count - 1;
  else if (delta > 0)
    sel = (sel + 1) % count;
  else if (delta < 0)
    sel = (sel - 1 + count) % count;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->vc.hunk_index = sel;
  line = h->vc.result.hunks[sel].line;
  open_line = h->vc.result.hunks[sel].open_line;
  host_vc_ensure_line_visible(h, line);
  printf("info vc_hunk action=%s index=%d count=%d line=%d open_line=%d "
         "source=%s\n",
         delta >= 0 ? "next" : "prev", sel, count, h->vc.scroll_top,
         open_line, source ? source : "");
  fflush(stdout);
  host_vc_note_dirty(h);
  return 1;
}

int host_vc_hunk_select(Host *h, int index, const char *source) {
  int count;

  if (!h || !host_vc_active(h))
    return 0;
  count = h->vc.have_result && h->vc.result.ok
              ? h->vc.result.n_hunks : 0;
  if (count <= 0) {
    h->vc.hunk_index = -1;
    printf("info vc_hunk action=select index=-1 count=0 line=-1 source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  if (index < 0)
    index = 0;
  if (index >= count)
    index = count - 1;
  h->vc.hunk_index = index;
  host_vc_ensure_line_visible(h, h->vc.result.hunks[index].line);
  printf("info vc_hunk action=select index=%d count=%d line=%d open_line=%d "
         "source=%s\n",
         index, count, h->vc.scroll_top,
         h->vc.result.hunks[index].open_line, source ? source : "");
  fflush(stdout);
  host_vc_note_dirty(h);
  return 1;
}

int host_vc_open_source(Host *h, int index, int has_index,
                               const char *source) {
  const ServiceVcResult *r;
  char fields[2400];
  char esc[2100];
  int count;
  int sel;
  int line;
  size_t path_len;
  int send_ok;
  int response_ok;
  if (!h || !h->svc || !host_vc_active(h))
    return 0;
  if (!h->vc.have_result || !h->vc.result.ok) {
    printf("info vc_open_source ok=0 reason=no_result action=none source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  r = &h->vc.result;
  if (strcmp(r->action, "diff") != 0) {
    printf("info vc_open_source ok=0 reason=not_diff action=%s source=%s\n",
           r->action, source ? source : "");
    fflush(stdout);
    return 0;
  }
  count = r->n_hunks;
  if (count <= 0) {
    printf("info vc_open_source ok=0 reason=no_hunk hunk_count=0 source=%s\n",
           source ? source : "");
    fflush(stdout);
    return 0;
  }
  sel = has_index ? index : h->vc.hunk_index;
  if (sel < 0)
    sel = 0;
  if (sel >= count)
    sel = count - 1;
  h->vc.hunk_index = sel;
  if (!r->path || !r->path[0]) {
    printf("info vc_open_source ok=0 reason=no_path hunk_index=%d "
           "hunk_count=%d source=%s\n", sel, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  line = r->hunks[sel].open_line > 0 ? r->hunks[sel].open_line : 1;
  path_len = strlen(r->path);
  if (json_escape_string(r->path, esc, sizeof(esc)) != 0) {
    printf("info vc_open_source ok=0 reason=escape_failed hunk_index=%d "
           "hunk_count=%d source=%s\n", sel, count, source ? source : "");
    fflush(stdout);
    return 0;
  }
  snprintf(fields, sizeof(fields),
           "\"path\":\"%s\",\"line\":%d,\"col\":1", esc, line);
  send_ok = host_send_window_request(h, "open-file", fields);
  response_ok = send_ok ? service_client_last_ok(h->svc) : 0;
  if (!response_ok) {
    const char *code = send_ok ? service_client_last_code(h->svc)
                               : "send_failed";

    printf("info vc_open_source ok=0 action=open-file path_len=%zu line=%d "
           "hunk_index=%d hunk_count=%d response_ok=0 code=%s source=%s\n",
           path_len, line, sel, count, code ? code : "", source ? source : "");
    fflush(stdout);
    return 0;
  }
  printf("info vc_open_source ok=1 action=open-file path_len=%zu line=%d "
         "hunk_index=%d hunk_count=%d response_ok=1 source=%s\n",
         path_len, line, sel, count, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
  return 1;
}

void host_vc_log_status(Host *h, const char *source) {
  const ServiceVcResult *r = &h->vc.result;
  const char *status = "idle";
  char statusbuf[32];

  if (h->vc.in_flight && !h->vc.have_result)
    status = "loading";
  else if (h->vc.have_result) {
    if (!r->ok)
      status = "error";
    else if (r->status[0])
      status = r->status;
    else
      status = r->timed_out ? "timed_out"
                            : (r->cancelled ? "cancelled" : "ok");
  }
  snprintf(statusbuf, sizeof(statusbuf), "%s", status);
  printf("info vc_status active=%d kind=%s in_flight=%d pending=%d "
         "have_result=%d ok=%d action=%s status=%s lines=%d line_count=%d "
         "line_index=%d hunks=%d hunk_index=%d files=%d commits=%d "
         "truncated=%d binary=%d large=%d timed_out=%d cancelled=%d "
         "timeout_ms=%d code=%s source=%s\n",
         h->vc.active,
         h->host_prompt_active ? h->host_prompt_kind : "",
         h->vc.in_flight,
         h->svc ? service_client_vc_pending(h->svc) : 0,
         h->vc.have_result, h->vc.have_result ? r->ok : 0,
         h->vc.have_result ? r->action : h->vc.action, statusbuf,
         h->vc.have_result && r->ok ? r->n_lines : 0,
         h->vc.have_result ? r->line_count : 0, h->vc.scroll_top,
         h->vc.have_result && r->ok ? r->n_hunks : 0, h->vc.hunk_index,
         h->vc.have_result ? r->n_files : 0,
         h->vc.have_result ? r->n_commits : 0,
         h->vc.have_result ? r->truncated : 0,
         h->vc.have_result ? r->binary : 0,
         h->vc.have_result ? r->large : 0,
         h->vc.have_result ? r->timed_out : 0,
         h->vc.have_result ? r->cancelled : 0,
         r->timeout_ms > 0 ? r->timeout_ms : h->vc.timeout_ms, r->code,
         source ? source : "");
  fflush(stdout);
}

void host_vc_cancel_ui(Host *h, const char *source) {
  int was_in_flight = h && h->vc.in_flight ? 1 : 0;
  int ok = 1;

  if (!h)
    return;
  if (was_in_flight)
    ok = host_vc_cancel_inflight(h, source);
  host_vc_reset_view(h);
  printf("info vc_cancel kind=vc-view in_flight=%d ok=%d source=%s\n",
         was_in_flight, ok, source ? source : "");
  fflush(stdout);
  h->redraw_needed = 1;
}

void host_vc_bury_ui(Host *h, const char *source) {
  if (!h || !host_vc_active(h))
    return;
  printf("info vc_cancel kind=vc-view in_flight=%d ok=1 source=%s\n",
         h->vc.in_flight, source ? source : "");
  fflush(stdout);
  h->vc.active = 0;
  h->vc.suppress_close = 0;
  host_special_reset_ui(h);
  h->redraw_needed = 1;
}

static int host_vc_style_for_kind(const char *kind, const ServiceVcResult *r,
                                  int index) {
  if (!kind || !r)
    return 0;
  if (strcmp(kind, "add") == 0)
    return 1;
  if (strcmp(kind, "del") == 0)
    return 2;
  if (strcmp(kind, "hunk") == 0)
    return 3;
  (void)index;
  return 0;
}

static void host_vc_draw_line(Host *h, ShmBuffer *b, const char *text,
                              const char *kind, const char *extra,
                              double x, double baseline, int x0, int y0,
                              int x1, int y1, const HostPalette *pal,
                              int row_y, int row_h, int selected) {
  char buf[4096];
  HostColor fg = pal->text_primary;
  int style = host_vc_style_for_kind(kind, &h->vc.result, 0);

  if (style == 1) {
    buf_fill_color(b, x0, row_y, x1, row_y + row_h, pal->diff_add_bg);
  }
  else if (style == 2) {
    buf_fill_color(b, x0, row_y, x1, row_y + row_h, pal->diff_del_bg);
  }
  else if (selected) {
    buf_fill_color(b, x0, row_y, x1, row_y + row_h,
                   pal->overlay_selected_bg);
  }
  if (style == 3)
    fg = pal->text_emph;
  else if (kind && (strcmp(kind, "header") == 0 ||
                    strcmp(kind, "file") == 0 ||
                    strcmp(kind, "meta") == 0 ||
                    strcmp(kind, "truncated") == 0))
    fg = pal->text_dim;
  if (extra && extra[0])
    snprintf(buf, sizeof(buf), "%s  %s", text ? text : "", extra);
  else
    snprintf(buf, sizeof(buf), "%s", text ? text : "");
  draw_text_run(h, b, buf, strlen(buf), x, baseline, x0, y0, x1, y1, fg, 0);
}

void host_vc_draw_pane(Host *h, ShmBuffer *b, const ServicePane *p, int x0,
                       int y0, int x1, int y1, int content_y0,
                       int content_rows, int has_tabs, int focused) {
  const HostPalette *pal = host_palette(h);
  const ServiceVcResult *r = &h->vc.result;
  int s = h && h->scale > 0 ? h->scale : 1;
  int row_h = h && h->line_h > 0 ? h->line_h : 1;
  int content_bottom = content_y0 + content_rows * row_h;
  int total_rows = content_rows;
  int page_rows;
  int row;
  char header[2400];

  (void)p;
  (void)y0;
  (void)has_tabs;
  (void)focused;
  if (!host_vc_active(h) || !b)
    return;
  if (content_bottom > y1)
    content_bottom = y1;
  if (x1 <= x0 || content_bottom <= content_y0 || total_rows < 1)
    return;
  page_rows = total_rows >= 4 ? total_rows - 3
                              : (total_rows > 1 ? total_rows - 1 : 1);
  if (page_rows < 1)
    page_rows = 1;
  if ((h->vc.in_flight && !h->vc.have_result) || !h->vc.have_result ||
      !r->ok) {
    host_vc_status_clean(h, header, sizeof(header), 1);
  }
  else {
    size_t used;

    host_vc_status_clean(h, header, sizeof(header), 1);
    used = strlen(header);
    if (strcmp(r->action, "diff") == 0 && r->n_lines > 0 &&
        used + 32 < sizeof(header)) {
      int first = h->vc.scroll_top + 1;
      int last = h->vc.scroll_top + page_rows;

      if (last > r->n_lines)
        last = r->n_lines;
      (void)snprintf(header + used, sizeof(header) - used,
                     "  lines %d-%d of %d", first, last, r->n_lines);
    }
  }
  draw_text_run(h, b, header, strlen(header), (double)(x0 + 6 * s),
                (double)content_y0 + (double)h->ascent_px, x0, content_y0,
                x1, content_bottom, pal->text_emph, 0);
  row = 1;
  if (h->vc.have_result && r->ok) {
    int i;

    for (i = h->vc.scroll_top; i < h->vc.scroll_top + page_rows; i++) {
      int row_y = content_y0 + row * row_h;
      double baseline = (double)row_y + (double)h->ascent_px;
      char text[2048];
      char extra[256];

      text[0] = '\0';
      extra[0] = '\0';
      if (strcmp(r->action, "diff") == 0) {
        const char *kind;

        if (i < 0 || i >= r->n_lines)
          break;
        snprintf(text, sizeof(text), "%s",
                 r->lines && r->lines[i] ? r->lines[i] : "");
        kind = r->line_kinds && r->line_kinds[i]
                   ? r->line_kinds[i] : "";
        host_vc_draw_line(h, b, text, kind, "", (double)(x0 + 6 * s),
                          baseline, x0, content_y0, x1, content_bottom, pal,
                          row_y, row_h,
                          h->vc.hunk_index >= 0 &&
                              h->vc.hunk_index < r->n_hunks &&
                              i == r->hunks[h->vc.hunk_index].line);
      }
      else if (strcmp(r->action, "status") == 0) {
        if (r->n_files <= 0) {
          if (i == 0)
            host_vc_draw_line(h, b, "(clean working tree)", "meta", "",
                              (double)(x0 + 6 * s), baseline, x0, content_y0,
                              x1, content_bottom, pal, row_y, row_h, 0);
        }
        else if (i >= 0 && i < r->n_files) {
          const ServiceVcFile *f = &r->files[i];

          snprintf(text, sizeof(text), "%.2s %.2s %s",
                   f->index_status, f->worktree_status,
                   f->path ? f->path : "");
          snprintf(extra, sizeof(extra), "[%s]", f->state);
          host_vc_draw_line(h, b, text, f->conflicted ? "del" : "meta",
                            extra, (double)(x0 + 6 * s), baseline, x0,
                            content_y0, x1, content_bottom, pal, row_y,
                            row_h, 0);
        }
      }
      else if (strcmp(r->action, "log") == 0) {
        if (r->n_commits <= 0) {
          if (i == 0)
            host_vc_draw_line(h, b, r->no_head ? "(no commits yet)"
                                               : "(no commits)",
                              "meta", "", (double)(x0 + 6 * s), baseline,
                              x0, content_y0, x1, content_bottom, pal, row_y,
                              row_h, 0);
        }
        else if (i >= 0 && i < r->n_commits) {
          const ServiceVcCommit *cm = &r->commits[i];

          snprintf(text, sizeof(text), "%s %s %s  %s",
                   cm->hash ? cm->hash : "", cm->date ? cm->date : "",
                   cm->author ? cm->author : "",
                   cm->subject ? cm->subject : "");
          host_vc_draw_line(h, b, text, "meta", "",
                            (double)(x0 + 6 * s), baseline, x0, content_y0,
                            x1, content_bottom, pal, row_y, row_h, 0);
        }
      }
      else if (strcmp(r->action, "info") == 0) {
        if (i == 0) {
          snprintf(text, sizeof(text), "repository: yes");
        }
        else if (i == 1) {
          snprintf(text, sizeof(text), "branch: %s%s",
                   r->branch && r->branch[0] ? r->branch : "(none)",
                   r->detached ? " (detached)" : "");
        }
        else if (i == 2) {
          snprintf(text, sizeof(text), "head: %s%s",
                   r->head && r->head[0] ? r->head : "(none)",
                   r->no_head ? " (no HEAD)" : "");
        }
        else if (i == 3) {
          snprintf(text, sizeof(text), "upstream: %s remote: %s",
                   r->upstream && r->upstream[0] ? r->upstream : "-",
                   r->remote && r->remote[0] ? r->remote : "-");
        }
        else {
          snprintf(text, sizeof(text),
                   "changed: %d (staged %d, unstaged %d, untracked %d, "
                   "conflicted %d)", r->file_count, r->staged_count,
                   r->unstaged_count, r->untracked_count,
                   r->conflicted_count);
        }
        host_vc_draw_line(h, b, text, "meta", "", (double)(x0 + 6 * s),
                          baseline, x0, content_y0, x1, content_bottom, pal,
                          row_y, row_h, 0);
      }
      row++;
    }
  }
  else if (h->vc.in_flight && !h->vc.have_result) {
    int row_y = content_y0 + row * row_h;
    const char *msg = "(reading git...)";

    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s),
                  (double)row_y + (double)h->ascent_px, x0, content_y0, x1,
                  content_bottom, pal->text_dim, 0);
  }
  else if (h->vc.have_result && !r->ok) {
    int row_y = content_y0 + row * row_h;
    char msg[256];

    snprintf(msg, sizeof(msg), "(vc unavailable: %s)",
             host_vc_error_text(r->code));
    draw_text_run(h, b, msg, strlen(msg), (double)(x0 + 6 * s),
                  (double)row_y + (double)h->ascent_px, x0, content_y0, x1,
                  content_bottom, pal->text_dim, 0);
  }
  if (total_rows >= 4) {
    char foot1[1024];
    char foot2[512];

    foot1[0] = '\0';
    foot2[0] = '\0';
    if (h->vc.have_result && r->ok) {
      if (strcmp(r->action, "diff") == 0) {
        if (r->n_hunks > 0 && h->vc.hunk_index >= 0 &&
            h->vc.hunk_index < r->n_hunks) {
          const ServiceVcHunk *hk = &r->hunks[h->vc.hunk_index];

          snprintf(foot1, sizeof(foot1),
                   "Hunk %d/%d  -%d,%d +%d,%d  open line %d",
                   h->vc.hunk_index + 1, r->n_hunks, hk->old_start,
                   hk->old_lines, hk->new_start, hk->new_lines,
                   hk->open_line);
        }
        else {
          snprintf(foot1, sizeof(foot1), "No hunks%s",
                   r->truncated ? " (truncated)" : "");
        }
      }
      else if (strcmp(r->action, "status") == 0) {
        snprintf(foot1, sizeof(foot1),
                 "Staged %d  Unstaged %d  Untracked %d  Conflicted %d",
                 r->staged_count, r->unstaged_count, r->untracked_count,
                 r->conflicted_count);
      }
      else if (strcmp(r->action, "log") == 0) {
        snprintf(foot1, sizeof(foot1), "Commits %d (limit %d)",
                 r->commit_count, r->limit);
      }
      else {
        snprintf(foot1, sizeof(foot1), "Repository info");
      }
    }
    snprintf(foot2, sizeof(foot2),
             "n/p hunk  Enter open  g refresh  q bury  Esc close");
    {
      int f1_y = content_y0 + (total_rows - 2) * row_h;
      int f2_y = content_y0 + (total_rows - 1) * row_h;

      draw_text_run(h, b, foot1, strlen(foot1), (double)(x0 + 6 * s),
                    (double)f1_y + (double)h->ascent_px, x0, content_y0,
                    x1, content_bottom, pal->text_dim, 0);
      draw_text_run(h, b, foot2, strlen(foot2), (double)(x0 + 6 * s),
                    (double)f2_y + (double)h->ascent_px, x0, content_y0,
                    x1, content_bottom, pal->text_dim, 0);
    }
  }
  if (h->vc.have_result && r->ok && host_vc_body_lines(h) > 0) {
    HostScrollbarGeom gv;
    int body_y0 = content_y0 + row_h;
    int body_y1 = total_rows >= 4 ? content_bottom - 2 * row_h
                                  : content_bottom;

    if (body_y1 > body_y0 &&
        host_sb_v_geom(s, x0, body_y0, x1, body_y1,
                       host_vc_body_lines(h), page_rows, h->vc.scroll_top, 0,
                       0, &gv))
      host_draw_scrollbar(h, b, &gv, HOST_SB_TARGET_VC, "");
  }
}

static uint64_t host_vc_hash_u64(uint64_t h, long long v) {
  const unsigned char *p = (const unsigned char *)&v;
  size_t i;

  for (i = 0; i < sizeof(v); i++) {
    h ^= (uint64_t)p[i];
    h *= 1099511628211ULL;
  }
  return h;
}

static uint64_t host_vc_hash_str(uint64_t h, const char *s) {
  const unsigned char *p = (const unsigned char *)(s ? s : "");
  size_t len = s ? strlen(s) : 0;

  h = host_vc_hash_u64(h, (long long)len);
  for (; *p; p++) {
    h ^= (uint64_t)*p;
    h *= 1099511628211ULL;
  }
  return h;
}

uint64_t host_vc_scene_row_hash(const Host *h, int grid_row, int row_h) {
  const ServiceView *v = NULL;
  const ServicePane *p = NULL;
  const ServiceVcResult *r;
  int s;
  int y0;
  int content_y0;
  int content_rows;
  int content_bottom;
  int py;
  int local;
  uint64_t ph = 1469598103934665603ULL;
  int i;
  char header[512];

  if (!h || !host_vc_active(h) || !h->svc || row_h < 1)
    return 0;
  v = service_client_view(h->svc);
  if (!v || v->n_panes <= 0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  (void)s;
  for (i = 0; i < v->n_panes; i++) {
    const ServicePane *q = &v->panes[i];

    if (q->id && host_special_has_pane(h, q->id)) {
      p = q;
      if (v->active_pane && strcmp(q->id, v->active_pane) == 0)
        break;
    }
  }
  if (!p)
    return 0;
  y0 = h->content_top + p->y * h->line_h;
  content_rows = p->viewport_rows > 0 ? p->viewport_rows : p->rows;
  if (content_rows < 1)
    content_rows = 1;
  content_y0 = y0;
  content_bottom = content_y0 + content_rows * h->line_h;
  if (content_bottom > h->status_top)
    content_bottom = h->status_top;
  py = grid_row * row_h;
  if (py < content_y0 || py >= content_bottom)
    return 0;
  local = (py - content_y0) / row_h;
  r = &h->vc.result;
  host_vc_status_clean(h, header, sizeof(header), 1);
  ph = host_vc_hash_str(ph, header);
  ph = host_vc_hash_str(ph, r->action);
  ph = host_vc_hash_str(ph, r->status);
  ph = host_vc_hash_u64(ph, h->vc.scroll_top);
  ph = host_vc_hash_u64(ph, h->vc.hunk_index);
  ph = host_vc_hash_u64(ph, h->vc.in_flight);
  ph = host_vc_hash_u64(ph, h->vc.have_result);
  ph = host_vc_hash_u64(ph, r->ok);
  ph = host_vc_hash_u64(ph, r->n_lines);
  ph = host_vc_hash_u64(ph, r->n_hunks);
  ph = host_vc_hash_u64(ph, r->n_files);
  ph = host_vc_hash_u64(ph, r->n_commits);
  ph = host_vc_hash_u64(ph, local);
  if (r->ok && strcmp(r->action, "diff") == 0) {
    int li = h->vc.scroll_top + local - 1;

    if (local >= 1 && li >= 0 && li < r->n_lines) {
      ph = host_vc_hash_str(ph, r->lines ? r->lines[li] : "");
      ph = host_vc_hash_str(ph, r->line_kinds ? r->line_kinds[li] : "");
    }
    if (local >= 1 && h->vc.hunk_index >= 0 &&
        h->vc.hunk_index < r->n_hunks)
      ph = host_vc_hash_u64(ph, r->hunks[h->vc.hunk_index].line);
  }
  else if (r->ok && strcmp(r->action, "status") == 0) {
    int li = h->vc.scroll_top + local - 1;

    if (local >= 1 && li >= 0 && li < r->n_files) {
      ph = host_vc_hash_str(ph, r->files[li].path);
      ph = host_vc_hash_str(ph, r->files[li].state);
    }
  }
  else if (r->ok && strcmp(r->action, "log") == 0) {
    int li = h->vc.scroll_top + local - 1;

    if (local >= 1 && li >= 0 && li < r->n_commits) {
      ph = host_vc_hash_str(ph, r->commits[li].hash);
      ph = host_vc_hash_str(ph, r->commits[li].subject);
    }
  }
  return ph ? ph : 1;
}

static int host_vc_pane_geom(Host *h, double lx, double ly,
                             HostVcGeom *g) {
  const ServiceView *v;
  const ServicePane *p = NULL;
  int s;
  int W;
  int content_rows;
  int content_y0;
  int x0, y0, x1, y1;

  if (!h || !g || !host_vc_active(h) || h->line_h <= 0 ||
      h->cell_w <= 0.0)
    return 0;
  s = h->scale > 0 ? h->scale : 1;
  W = h->width * s;
  v = h->svc ? service_client_view(h->svc) : NULL;
  if (v && v->n_panes > 0) {
    p = host_special_pane_at(h, lx, ly, NULL);
    if (!p)
      return 0;
    x0 = h->margin_px + (int)llround((double)p->x * h->cell_w);
    x1 = h->margin_px +
         (int)llround((double)(p->x + p->cols) * h->cell_w);
    y0 = h->content_top + p->y * h->line_h;
    y1 = h->content_top + (p->y + p->rows) * h->line_h;
    content_rows = p->viewport_rows > 0 ? p->viewport_rows : p->rows;
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0;
  }
  else {
    x0 = h->margin_px;
    x1 = W - h->margin_px;
    y0 = h->content_top;
    y1 = h->status_top;
    content_rows = (y1 - y0) / h->line_h;
    if (content_rows < 1)
      content_rows = 1;
    content_y0 = y0;
  }
  if (x0 < 0)
    x0 = 0;
  if (x1 > W)
    x1 = W;
  if (y0 < h->content_top)
    y0 = h->content_top;
  if (y1 > h->status_top)
    y1 = h->status_top;
  if (x1 <= x0 || y1 <= y0)
    return 0;
  if (content_y0 < y0)
    content_y0 = y0;
  memset(g, 0, sizeof(*g));
  g->s = s;
  g->bx = (int)(lx * (double)s);
  g->by = (int)(ly * (double)s);
  g->x0 = x0;
  g->y0 = y0;
  g->x1 = x1;
  g->y1 = y1;
  g->content_y0 = content_y0;
  g->content_bottom = content_y0 + content_rows * h->line_h;
  if (g->content_bottom > y1)
    g->content_bottom = y1;
  g->row_h = h->line_h;
  g->text_x0 = x0 + 6 * s;
  g->total_rows = content_rows;
  g->page_rows = host_vc_page_rows_pane(h, p);
  return 1;
}

static int host_vc_hunk_at_line(const Host *h, int line) {
  const ServiceVcResult *r = &h->vc.result;
  int i;
  int found = -1;

  if (!h->vc.have_result || !r->ok || strcmp(r->action, "diff") != 0)
    return -1;
  for (i = 0; i < r->n_hunks; i++) {
    int start = r->hunks[i].line;
    int end = i + 1 < r->n_hunks ? r->hunks[i + 1].line
                                 : r->n_lines;
    if (line >= start && line < end) {
      found = i;
      break;
    }
  }
  return found;
}

int host_vc_hunk_hit_at(Host *h, double lx, double ly) {
  HostVcGeom g;
  int row;
  int line;

  if (!host_vc_active(h) || !host_vc_pane_geom(h, lx, ly, &g))
    return -1;
  if (g.bx < g.x0 || g.bx >= g.x1 || g.by < g.content_y0 ||
      g.by >= g.content_bottom)
    return -1;
  row = (g.by - g.content_y0) / g.row_h;
  if (row < 1 || row > g.page_rows)
    return -1;
  line = h->vc.scroll_top + row - 1;
  return host_vc_hunk_at_line(h, line);
}

int host_vc_pointer_click(Host *h, double lx, double ly,
                                 const char *source) {
  HostVcGeom g;
  const char *src = source ? source : "pointer";
  int row;
  int line;
  int hunk = -1;

  if (!host_vc_active(h))
    return 0;
  if (!host_vc_pane_geom(h, lx, ly, &g)) {
    printf("info vc_pointer action=noop source=%s region=outside reason=outside "
           "hunk_index=-1 hunk_count=0\n", src);
    fflush(stdout);
    return 1;
  }
  if (g.bx < g.x0 || g.bx >= g.x1 || g.by < g.y0 || g.by >= g.y1) {
    printf("info vc_pointer action=noop source=%s region=outside "
           "reason=outside hunk_index=-1 hunk_count=%d\n", src,
           h->vc.have_result ? h->vc.result.n_hunks : 0);
    fflush(stdout);
    return 1;
  }
  if (g.by < g.content_y0 || g.by >= g.content_bottom) {
    printf("info vc_pointer action=noop source=%s region=pane_chrome "
           "reason=chrome hunk_index=-1 hunk_count=%d\n", src,
           h->vc.have_result ? h->vc.result.n_hunks : 0);
    fflush(stdout);
    return 1;
  }
  row = (g.by - g.content_y0) / g.row_h;
  if (row == 0) {
    printf("info vc_pointer action=noop source=%s region=header "
           "reason=header hunk_index=-1 hunk_count=%d\n", src,
           h->vc.have_result ? h->vc.result.n_hunks : 0);
    fflush(stdout);
    return 1;
  }
  if (g.total_rows >= 4 && row >= g.total_rows - 2) {
    printf("info vc_pointer action=noop source=%s region=%s "
           "reason=footer hunk_index=-1 hunk_count=%d\n", src,
           row == g.total_rows - 2 ? "footer_info" : "footer_keys",
           h->vc.have_result ? h->vc.result.n_hunks : 0);
    fflush(stdout);
    return 1;
  }
  if (row >= 1 && row <= g.page_rows) {
    line = h->vc.scroll_top + row - 1;
    hunk = host_vc_hunk_at_line(h, line);
    if (hunk >= 0) {
      h->vc.hunk_index = hunk;
      printf("info vc_pointer action=select source=%s region=body "
             "hunk_index=%d hunk_count=%d line=%d\n",
             src, hunk, h->vc.result.n_hunks, h->vc.scroll_top);
      fflush(stdout);
      host_vc_note_dirty(h);
      return 1;
    }
    printf("info vc_pointer action=noop source=%s region=body reason=no_hunk "
           "hunk_index=-1 hunk_count=%d\n", src,
           h->vc.have_result ? h->vc.result.n_hunks : 0);
    fflush(stdout);
    return 1;
  }
  printf("info vc_pointer action=noop source=%s region=blank reason=blank "
         "hunk_index=-1 hunk_count=%d\n", src,
         h->vc.have_result ? h->vc.result.n_hunks : 0);
  fflush(stdout);
  return 1;
}

int host_vc_page_key(Host *h, const char *seq, const char *source) {
  if (!host_vc_active(h) || !seq || !seq[0])
    return 0;
  if (strcmp(seq, "C-l") == 0)
    return 1;
  if (strcmp(seq, "C-v") == 0 || strcmp(seq, "Page_Down") == 0 ||
      strcmp(seq, "PageDown") == 0) {
    host_vc_scroll_to(h, h->vc.scroll_top + host_vc_page_rows(h),
                      "page-down", host_vc_page_rows(h),
                      source ? source : "key");
    return 1;
  }
  if (strcmp(seq, "A-v") == 0 || strcmp(seq, "Page_Up") == 0 ||
      strcmp(seq, "PageUp") == 0) {
    host_vc_scroll_to(h, h->vc.scroll_top - host_vc_page_rows(h),
                      "page-up", -host_vc_page_rows(h),
                      source ? source : "key");
    return 1;
  }
  return 0;
}

int host_vc_key(Host *h, const char *seq) {
  if (!h || !host_vc_active(h) || h->host_prompt_active)
    return 0;
  if (!seq)
    return 1;
  if (strcmp(seq, "Escape") == 0 || strcmp(seq, "C-g") == 0) {
    host_vc_cancel_ui(h, "key");
    return 1;
  }
  if (strcmp(seq, "q") == 0) {
    (void)host_service_bury_action(h, "key");
    return 1;
  }
  if (strcmp(seq, "n") == 0 || strcmp(seq, "Tab") == 0 ||
      strcmp(seq, "C-i") == 0) {
    if (host_vc_have_diff(h))
      (void)host_vc_hunk_move(h, 1, "key");
    else
      host_vc_scroll_to(h, h->vc.scroll_top + host_vc_page_rows(h),
                        "page-down", host_vc_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "p") == 0 || strcmp(seq, "Shift-Tab") == 0 ||
      strcmp(seq, "Backtab") == 0 || strcmp(seq, "ISO_Left_Tab") == 0) {
    if (host_vc_have_diff(h))
      (void)host_vc_hunk_move(h, -1, "key");
    else
      host_vc_scroll_to(h, h->vc.scroll_top - host_vc_page_rows(h),
                        "page-up", -host_vc_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "Enter") == 0 || strcmp(seq, "Return") == 0 ||
      strcmp(seq, "o") == 0) {
    (void)host_vc_open_source(h, 0, 0, "key");
    return 1;
  }
  if (strcmp(seq, "Space") == 0 || strcmp(seq, " ") == 0 ||
      strcmp(seq, "Page_Down") == 0 || strcmp(seq, "PageDown") == 0 ||
      strcmp(seq, "C-v") == 0) {
    host_vc_scroll_to(h, h->vc.scroll_top + host_vc_page_rows(h),
                      "page-down", host_vc_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "Backspace") == 0 || strcmp(seq, "Page_Up") == 0 ||
      strcmp(seq, "PageUp") == 0 || strcmp(seq, "A-v") == 0) {
    host_vc_scroll_to(h, h->vc.scroll_top - host_vc_page_rows(h),
                      "page-up", -host_vc_page_rows(h), "key");
    return 1;
  }
  if (strcmp(seq, "Down") == 0 || strcmp(seq, "C-n") == 0 ||
      strcmp(seq, "j") == 0) {
    host_vc_scroll_to(h, h->vc.scroll_top + 1, "line-down", 1, "key");
    return 1;
  }
  if (strcmp(seq, "Up") == 0 || strcmp(seq, "C-p") == 0 ||
      strcmp(seq, "k") == 0) {
    host_vc_scroll_to(h, h->vc.scroll_top - 1, "line-up", -1, "key");
    return 1;
  }
  if (strcmp(seq, "Home") == 0 || strcmp(seq, "A-<") == 0) {
    host_vc_scroll_to(h, 0, "top", 0, "key");
    return 1;
  }
  if (strcmp(seq, "End") == 0 || strcmp(seq, "A->") == 0) {
    host_vc_scroll_to(h, 0x7fffffff, "bottom", 0, "key");
    return 1;
  }
  if (strcmp(seq, "g") == 0) {
    (void)host_vc_refresh(h, "key");
    return 1;
  }
  host_key_empty(h, seq, "key");
  return 1;
}

int host_vc_have_diff(const Host *h) {
  return h && h->vc.have_result && h->vc.result.ok &&
         strcmp(h->vc.result.action, "diff") == 0 &&
         h->vc.result.n_hunks > 0;
}
